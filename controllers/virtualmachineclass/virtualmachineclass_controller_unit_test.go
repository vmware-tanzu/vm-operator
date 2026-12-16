// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"

	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachineclass"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func unitTests() {
	Describe(
		"Reconcile",
		Label(
			testlabels.Controller,
		),
		unitTestsReconcile,
	)
}

func unitTestsReconcile() {
	var (
		initObjects []client.Object
		ctx         *builder.UnitTestContextForController

		reconciler *virtualmachineclass.Reconciler
		vmClass    *vmopv1.VirtualMachineClass
		vmClassCtx *pkgctx.VirtualMachineClassContext
	)

	BeforeEach(func() {
		vmClass = &vmopv1.VirtualMachineClass{
			ObjectMeta: metav1.ObjectMeta{
				Name:        "dummy-vmclass",
				Namespace:   "dummy-ns",
				Labels:      make(map[string]string),
				Annotations: make(map[string]string),
			},
			Spec: vmopv1.VirtualMachineClassSpec{
				ReservedProfileName: vmopv1.FixedClassProfile("dummy-profile"),
			},
		}
		setConfigSpec(vmClass)

		vmClassCtx = &pkgctx.VirtualMachineClassContext{
			Context: pkgcfg.NewContextWithDefaultConfig(),
			Logger:  suite.GetLogger().WithValues("vmClassName", vmClass.Name),
			VMClass: vmClass,
		}
	})

	JustBeforeEach(func() {
		ctx = suite.NewUnitTestContextForController(initObjects...)
		reconciler = virtualmachineclass.NewReconciler(
			ctx,
			ctx.Client,
			ctx.Logger,
			ctx.Recorder,
		)
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
		initObjects = nil
		vmClassCtx = nil
		reconciler = nil
	})

	Context("ReconcileNormal", func() {
		BeforeEach(func() {
			initObjects = append(initObjects, vmClass)
		})

		Context("when ImmutableClasses feature is disabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(vmClassCtx, func(config *pkgcfg.Config) {
					config.Features.ImmutableClasses = false
				})
			})

			It("should succeed without creating VirtualMachineClassInstances", func() {
				Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

				// Verify no VirtualMachineClassInstances were created
				list := &vmopv1.VirtualMachineClassInstanceList{}
				Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())
				Expect(list.Items).To(BeEmpty())
			})
		})

		Context("when ImmutableClasses feature is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(vmClassCtx, func(config *pkgcfg.Config) {
					config.Features.ImmutableClasses = true
				})
			})

			It("should succeed and call reconcileInstance", func() {
				Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

				// Verify a VirtualMachineClassInstance was created
				list := &vmopv1.VirtualMachineClassInstanceList{}
				Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())
				Expect(list.Items).To(HaveLen(1))

				instance := list.Items[0]
				// Verify annotation and label on the object
				Expect(instance.Annotations).To(HaveKey(pkgconst.VirtualMachineClassHashAnnotationKey))
				Expect(instance.Labels).To(HaveKey(vmopv1.VMClassInstanceActiveLabelKey))
			})

			Context("legacy CPU annotation", func() {
				listInstances := func() []vmopv1.VirtualMachineClassInstance {
					list := &vmopv1.VirtualMachineClassInstanceList{}
					ExpectWithOffset(1, ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())
					return list.Items
				}

				It("copies the annotation onto the instance", func() {
					const val = `{"requests":{"cores":"2","mhz":2000}}`
					vmClassCtx.VMClass.Annotations = map[string]string{
						vmopv1.ClassLegacyCPUAnnotationKey: val,
					}
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					items := listInstances()
					Expect(items).To(HaveLen(1))
					Expect(items[0].Annotations).To(HaveKeyWithValue(
						vmopv1.ClassLegacyCPUAnnotationKey, val))
				})

				It("does not set the annotation when the class has none", func() {
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					items := listInstances()
					Expect(items).To(HaveLen(1))
					Expect(items[0].Annotations).ToNot(HaveKey(
						vmopv1.ClassLegacyCPUAnnotationKey))
				})
			})

			Context("class hash and promoted CPU and memory presets", func() {
				hashOf := func(class *vmopv1.VirtualMachineClass) string {
					GinkgoHelper()
					class.Namespace = vmClass.Namespace
					vmClassCtx.VMClass = class
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					list := &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(class.Namespace))).To(Succeed())
					for _, instance := range list.Items {
						if _, ok := instance.Labels[vmopv1.VMClassInstanceActiveLabelKey]; !ok {
							continue
						}
						for _, owner := range instance.OwnerReferences {
							if owner.Name == class.Name {
								return instance.Annotations[pkgconst.VirtualMachineClassHashAnnotationKey]
							}
						}
					}
					Fail("no active instance for " + class.Name)
					return ""
				}

				// legacyClass builds the class the way an older API stores it,
				// then converts it to the hub, which promotes the presets.
				legacyClass := func(name, configSpec string) *vmopv1.VirtualMachineClass {
					GinkgoHelper()
					old := &vmopv1a5.VirtualMachineClass{
						ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: vmClass.Namespace},
						Spec: vmopv1a5.VirtualMachineClassSpec{
							Hardware:   vmopv1a5.VirtualMachineClassHardware{Cpus: 2, Memory: resource.MustParse("2Gi")},
							ConfigSpec: []byte(configSpec),
						},
					}
					hub := &vmopv1.VirtualMachineClass{}
					Expect(old.ConvertTo(hub)).To(Succeed())
					return hub
				}

				const withPresets = `{"_typeName":"VirtualMachineConfigSpec","cpuHotAddEnabled":true,"numCoresPerSocket":2}`

				It("keeps the hash of a class without typed presets", func() {
					plain := vmClass.DeepCopy()
					plain.Name = "plain"
					legacy := legacyClass("legacy", `{"_typeName":"VirtualMachineConfigSpec","numCPUs":2}`)
					Expect(legacy.Spec.CPUAdvanced).To(BeNil())
					Expect(legacy.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":2}`))
					plain.Spec.ConfigSpec = legacy.Spec.ConfigSpec
					plain.Spec.ReservedProfileName = nil
					legacy.Spec.ReservedProfileName = nil
					Expect(hashOf(plain)).To(Equal(hashOf(legacy)))
				})

				It("keeps the hash when conversion promotes presets out of the configSpec", func() {
					promoted := legacyClass("promoted", withPresets)
					Expect(promoted.Spec.CPUAdvanced).NotTo(BeNil())
					Expect(promoted.Spec.ConfigSpec).NotTo(ContainSubstring("cpuHotAddEnabled"))

					raw := legacyClass("raw", withPresets)
					raw.Spec.CPUAdvanced = nil
					raw.Spec.ConfigSpec = []byte(withPresets)

					Expect(hashOf(promoted)).To(Equal(hashOf(raw)))
				})

				It("keeps the hash of a class with a raw memory allocation after a v1alpha5 round trip", func() {
					const withMemory = `{"_typeName":"VirtualMachineConfigSpec","memoryAllocation":{"limit":2048,"reservation":1024}}`
					converted := legacyClass("memory", withMemory)
					Expect(converted.Spec.ConfigSpec).To(MatchJSON(withMemory))
					Expect(converted.Spec.Resources.Requests.Memory).To(BeNil())

					older := &vmopv1a5.VirtualMachineClass{}
					Expect(older.ConvertFrom(converted)).To(Succeed())
					roundTripped := &vmopv1.VirtualMachineClass{}
					Expect(older.ConvertTo(roundTripped)).To(Succeed())
					roundTripped.Name = "memory-round-trip"

					raw := converted.DeepCopy()
					raw.Name = "memory-raw"

					Expect(hashOf(roundTripped)).To(Equal(hashOf(raw)))
				})

				It("changes the hash when an older client edits a promoted key", func() {
					before := hashOf(legacyClass("before", withPresets))
					after := hashOf(legacyClass("after", `{"_typeName":"VirtualMachineConfigSpec","cpuHotAddEnabled":false,"numCoresPerSocket":2}`))
					Expect(after).NotTo(Equal(before))
				})
			})

			Context("when called multiple times", func() {
				It("should be idempotent", func() {
					// First reconcile
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					// Verify a VirtualMachineClassInstance was created
					list := &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())
					Expect(list.Items).To(HaveLen(1))

					// Second reconcile should also succeed
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					// No new instances should be created.
					list = &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())
					Expect(list.Items).To(HaveLen(1))
				})
			})

			Context("when VirtualMachineClass config changes", func() {
				It("should succeed with different config", func() {
					// First reconcile with original config
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					// Verify a VirtualMachineClassInstance was created
					list := &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())
					Expect(list.Items).To(HaveLen(1))

					// Verify the instance has the correct annotations and labels
					instance := list.Items[0]
					Expect(instance.Annotations).To(HaveKey(pkgconst.VirtualMachineClassHashAnnotationKey))
					Expect(instance.Labels).To(HaveKey(vmopv1.VMClassInstanceActiveLabelKey))

					// Modify the VM class config
					vmClass.Spec.CPU = vmopv1.FixedClassResource(resource.MustParse("8"))
					setConfigSpec(vmClass)
					Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())

					// Pass in the new class to the context during reconcile
					vmClassCtx.VMClass = vmClass

					// Second reconcile with new config should succeed
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					// Verify that there's only one active instance.
					// Since the inactive instances may still be
					// around if there are VMs referencing it, only
					// validate that there's on active instance.
					list = &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())

					active := 0
					for _, instance := range list.Items {
						if _, ok := instance.Labels[vmopv1.VMClassInstanceActiveLabelKey]; ok {
							active++
						}
					}
					Expect(active).To(Equal(1))
				})
			})

			Context("when the hardware version moves from the configSpec to hardware.version", func() {
				It("should keep the same instance", func() {
					vmClass.Spec.Hardware.Version = &vmopv1.IntRange{Default: ptr.To[int32](19)}
					Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())
					vmClassCtx.VMClass = vmClass
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					list := &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClass.Namespace))).To(Succeed())
					Expect(list.Items).To(HaveLen(1))
					hash := list.Items[0].Annotations[pkgconst.VirtualMachineClassHashAnnotationKey]
					Expect(hash).ToNot(BeEmpty())

					// Store the version in the configSpec instead, as a class
					// that was not converted has it.
					vmClass.Spec.Hardware.Version = &vmopv1.IntRange{}
					spec, err := pkgutil.UnmarshalConfigSpecFromJSON(vmClass.Spec.ConfigSpec)
					Expect(err).ToNot(HaveOccurred())
					spec.Version = "vmx-19"
					vmClass.Spec.ConfigSpec, err = pkgutil.MarshalConfigSpecToJSON(spec)
					Expect(err).ToNot(HaveOccurred())
					Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())
					vmClassCtx.VMClass = vmClass
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					list = &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClass.Namespace))).To(Succeed())
					Expect(list.Items).To(HaveLen(1))
					Expect(list.Items[0].Annotations).To(HaveKeyWithValue(
						pkgconst.VirtualMachineClassHashAnnotationKey, hash))
				})
			})

			Context("when VirtualMachineClass has invalid config", func() {
				BeforeEach(func() {
					vmClass.Spec.ConfigSpec = nil
				})

				It("should return an error in generating the hash", func() {
					// In unit tests, we primarily test that the method doesn't panic
					// Error handling validation is better tested in integration tests
					Expect(reconciler.ReconcileNormal(vmClassCtx)).NotTo(Succeed())
				})
			})
		})
	})
}
