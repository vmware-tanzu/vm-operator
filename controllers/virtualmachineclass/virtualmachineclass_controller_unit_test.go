// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass_test

import (
	"context"
	"errors"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/event"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/controllers/configtarget"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"

	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachineclass"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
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
	Describe(
		"zone backfill",
		Label(
			testlabels.Controller,
		),
		unitTestsZoneBackfill,
	)
	Describe(
		"Reconcile inventory",
		Label(
			testlabels.Controller,
		),
		inventoryUnitTests,
	)
}

// failInventoryStatus fails each write of the status of an inventory.
func failInventoryStatus(err error) interceptor.Funcs {
	return interceptor.Funcs{
		SubResourcePatch: func(
			ctx context.Context,
			c client.Client,
			subResource string,
			obj client.Object,
			patch client.Patch,
			opts ...client.SubResourcePatchOption) error {

			if _, ok := obj.(*vmopv1.VirtualMachineClassInventory); ok {
				return err
			}
			return c.SubResource(subResource).Patch(ctx, obj, patch, opts...)
		},
	}
}

// failInventoryCreate fails each create of an inventory.
func failInventoryCreate(err error) interceptor.Funcs {
	return interceptor.Funcs{
		Create: func(
			ctx context.Context,
			c client.WithWatch,
			obj client.Object,
			opts ...client.CreateOption) error {

			if _, ok := obj.(*vmopv1.VirtualMachineClassInventory); ok {
				return err
			}
			return c.Create(ctx, obj, opts...)
		},
	}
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

		Context("zone status", func() {
			inventory := func() *vmopv1.VirtualMachineClassInventory {
				GinkgoHelper()
				inv := &vmopv1.VirtualMachineClassInventory{}
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vmClass), inv)).To(Succeed())
				return inv
			}
			classCond := func(t string) *metav1.Condition {
				return pkgcond.Conditions(vmClass.Status.Conditions).Get(t)
			}
			zoneCond := func(z vmopv1.VirtualMachineClassZoneStatus, t string) *metav1.Condition {
				return pkgcond.Conditions(z.Conditions).Get(t)
			}

			BeforeEach(func() {
				vmClass.Namespace = pkgcfg.FromContext(vmClassCtx).PodNamespace
				vmClass.UID = "class-uid"
				vmClass.Generation = 2
				vmClass.Spec.CPU = &vmopv1.ResourceQuantityRange{Default: resource.NewQuantity(2, resource.DecimalSI)}
				initObjects = append(initObjects,
					newAvailabilityZone("zone-b", "domain-c2"),
					newAvailabilityZone("zone-a", "domain-c1"),
					newConfigTarget("domain-c1", 64),
				)
			})

			When("the feature is disabled", func() {
				It("writes no status and no inventory", func() {
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					Expect(vmClass.Status).To(BeZero())
					var list vmopv1.VirtualMachineClassInventoryList
					Expect(ctx.Client.List(ctx, &list)).To(Succeed())
					Expect(list.Items).To(BeEmpty())
				})
			})

			When("the feature is enabled", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(vmClassCtx, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = true
					})
				})

				It("writes an inventory with every zone, and the conditions of the class", func() {
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					Expect(vmClass.Status.ObservedGeneration).To(Equal(int64(2)))
					Expect(classCond(vmopv1.VirtualMachineClassConditionCompatible).Status).To(Equal(metav1.ConditionTrue))
					ready := classCond(vmopv1.VirtualMachineClassConditionReady)
					Expect(ready.Status).To(Equal(metav1.ConditionFalse))
					Expect(ready.Reason).To(Equal(vmopv1.VirtualMachineClassReasonZonesNotReady))
					Expect(ready.Message).To(ContainSubstring("zone-b"))

					inv := inventory()
					Expect(inv.Status.ClassNames).To(Equal([]string{vmClass.Name}))
					Expect(metav1.IsControlledBy(inv, vmClass)).To(BeTrue())
					Expect(inv.Status.Zones).To(HaveLen(2))

					a := inv.Status.Zones[0]
					Expect(a.Name).To(Equal("zone-a"))
					Expect(a.CPU.Max.String()).To(Equal("64"))
					Expect(zoneCond(a, vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionTrue))
					Expect(zoneCond(a, vmopv1.VirtualMachineClassConditionCompatible).Status).To(Equal(metav1.ConditionTrue))

					// zone-b has no ConfigTarget.
					b := inv.Status.Zones[1]
					Expect(b.Name).To(Equal("zone-b"))
					Expect(b.CPU).To(BeNil())
					Expect(zoneCond(b, vmopv1.VirtualMachineClassConditionReady).Reason).To(
						Equal(vmopv1.VirtualMachineClassReasonResourcesNotAvailable))
					Expect(zoneCond(b, vmopv1.VirtualMachineClassConditionCompatible)).To(BeNil())
				})

				It("treats a ConfigTarget that was never populated as missing", func() {
					ct := &vimv1.ConfigTarget{}
					Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: "domain-c1"}, ct)).To(Succeed())
					ct.Status.Conditions[0].Status = metav1.ConditionFalse
					Expect(ctx.Client.Status().Update(ctx, ct)).To(Succeed())

					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					Expect(inventory().Status.Zones[0].CPU).To(BeNil())
					Expect(zoneCond(inventory().Status.Zones[0], vmopv1.VirtualMachineClassConditionReady).Reason).To(
						Equal(vmopv1.VirtualMachineClassReasonResourcesNotAvailable))
				})

				It("uses a populated ConfigTarget that failed to refresh", func() {
					ct := &vimv1.ConfigTarget{}
					Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: "domain-c1"}, ct)).To(Succeed())
					ct.Status.ObservedGeneration = 1
					ct.Status.Conditions[0].Status = metav1.ConditionFalse
					ct.Status.Conditions[0].Reason = configtarget.ClusterInventoryFailedReason
					Expect(ctx.Client.Status().Update(ctx, ct)).To(Succeed())

					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					Expect(inventory().Status.Zones[0].CPU).ToNot(BeNil())
					Expect(zoneCond(inventory().Status.Zones[0], vmopv1.VirtualMachineClassConditionReady).Status).To(
						Equal(metav1.ConditionTrue))
				})

				It("treats a populated ConfigTarget whose cluster is gone as missing", func() {
					ct := &vimv1.ConfigTarget{}
					Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: "domain-c1"}, ct)).To(Succeed())
					ct.Status.ObservedGeneration = 1
					ct.Status.Conditions[0].Status = metav1.ConditionFalse
					ct.Status.Conditions[0].Reason = configtarget.ClusterNotFoundReason
					Expect(ctx.Client.Status().Update(ctx, ct)).To(Succeed())

					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					Expect(inventory().Status.Zones[0].CPU).To(BeNil())
					Expect(zoneCond(inventory().Status.Zones[0], vmopv1.VirtualMachineClassConditionReady).Reason).To(
						Equal(vmopv1.VirtualMachineClassReasonResourcesNotAvailable))
				})

				It("reports Ready when every zone is ready", func() {
					Expect(ctx.Client.Create(ctx, newConfigTarget("domain-c2", 32))).To(Succeed())
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					Expect(classCond(vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionTrue))
					Expect(inventory().Status.Zones[1].CPU.Max.String()).To(Equal("32"))
				})

				It("keeps the status when nothing changed", func() {
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					first, firstInv := vmClass.DeepCopy(), inventory()
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					Expect(vmClass.Status).To(Equal(first.Status))
					Expect(inventory().ResourceVersion).To(Equal(firstInv.ResourceVersion))
				})

				It("reports a class that is narrowed on the class and its zone", func() {
					vmClass.Spec.CPU.Min = resource.NewQuantity(1, resource.DecimalSI)
					vmClass.Spec.CPU.Max = resource.NewQuantity(128, resource.DecimalSI)
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					Expect(inventory().Status.Zones[0].CPU.Max.String()).To(Equal("64"))
					c := classCond(vmopv1.VirtualMachineClassConditionCompatible)
					Expect(c.Status).To(Equal(metav1.ConditionFalse))
					Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNarrowed))
					Expect(c.Message).To(HavePrefix("zone-a: "))
				})

				It("uses the single cluster of an availability zone that has no list", func() {
					az := &topologyv1.AvailabilityZone{}
					Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: "zone-a"}, az)).To(Succeed())
					az.Spec.ClusterComputeResourceMoIDs = nil
					az.Spec.ClusterComputeResourceMoId = "domain-c1"
					Expect(ctx.Client.Update(ctx, az)).To(Succeed())
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					Expect(inventory().Status.Zones[0].CPU.Max.String()).To(Equal("64"))
				})

				It("repairs an inventory that was edited or is left from a deleted class", func() {
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					inv := inventory()
					inv.OwnerReferences[0].UID = "deleted-uid"
					Expect(ctx.Client.Update(ctx, inv)).To(Succeed())
					inv.Status.ClassNames = []string{"other"}
					inv.Status.Zones = nil
					Expect(ctx.Client.Status().Update(ctx, inv)).To(Succeed())

					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					inv = inventory()
					Expect(inv.Status.ClassNames).To(Equal([]string{vmClass.Name}))
					Expect(inv.OwnerReferences).To(HaveLen(1))
					Expect(metav1.IsControlledBy(inv, vmClass)).To(BeTrue())
					Expect(inv.Status.Zones).To(HaveLen(2))
				})

				DescribeTable("a failed write of the inventory",
					func(writeErr error, funcs func(error) interceptor.Funcs, changed bool) {
						Expect(ctx.Client.Create(ctx, newConfigTarget("domain-c2", 32))).To(Succeed())
						Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
						Expect(classCond(vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionTrue))
						before := vmClass.Status.DeepCopy()
						Expect(ctx.Client.Delete(ctx, inventory())).To(Succeed())

						c, ok := ctx.Client.(client.WithWatch)
						Expect(ok).To(BeTrue())
						failing := virtualmachineclass.NewReconciler(
							ctx, interceptor.NewClient(c, funcs(writeErr)), ctx.Logger, ctx.Recorder)
						Expect(failing.ReconcileNormal(vmClassCtx)).To(MatchError(ContainSubstring(writeErr.Error())))
						if changed {
							Expect(classCond(vmopv1.VirtualMachineClassConditionReady).Reason).To(
								Equal(vmopv1.VirtualMachineClassReasonEvaluationFailed))
						} else {
							Expect(vmClass.Status).To(Equal(*before))
						}

						By("recovering on the retry")
						Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
						Expect(classCond(vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionTrue))
						Expect(inventory().Status.Zones).To(HaveLen(2))
					},
					Entry("does not change the class on a status conflict",
						apierrors.NewConflict(schema.GroupResource{Resource: "inventories"}, "x", errors.New("stale")),
						failInventoryStatus, false),
					Entry("does not change the class when the inventory exists already",
						apierrors.NewAlreadyExists(schema.GroupResource{Resource: "inventories"}, "x"),
						failInventoryCreate, false),
					Entry("marks the class not ready on another error",
						errors.New("boom"), failInventoryStatus, true),
				)

				It("clears the inventory of a class that is gone", func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = true
						config.PodNamespace = vmClass.Namespace
					})
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					owners := inventory().OwnerReferences
					Expect(ctx.Client.Delete(ctx, vmClass)).To(Succeed())

					_, err := reconciler.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(vmClass)})
					Expect(err).ToNot(HaveOccurred())
					Expect(inventory().Status).To(BeZero())
					Expect(inventory().OwnerReferences).To(Equal(owners))
				})

				Context("a class in another namespace", func() {
					const ns = "user-ns"

					BeforeEach(func() {
						// zone-b is not in the namespace, so it must not be seen.
						initObjects = append(initObjects, newNamespaceZone(ns, "zone-a"))
					})

					copyOfClass := func() *vmopv1.VirtualMachineClass {
						GinkgoHelper()
						class := vmClass.DeepCopy()
						class.Namespace, class.UID, class.ResourceVersion = ns, "copy-uid", ""
						// A copy has its own name, and the id of the system class.
						class.Name, class.Spec.ExternalID = "copy", vmClass.Name
						class.Status = vmopv1.VirtualMachineClassStatus{}
						Expect(reconciler.ReconcileNormal(&pkgctx.VirtualMachineClassContext{
							Context: vmClassCtx.Context,
							Logger:  vmClassCtx.Logger,
							VMClass: class,
						})).To(Succeed())
						return class
					}

					It("has the conditions of the system class for its own zones", func() {
						vmClass.Spec.CPU.Min = resource.NewQuantity(1, resource.DecimalSI)
						vmClass.Spec.CPU.Max = resource.NewQuantity(128, resource.DecimalSI)
						Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
						Expect(classCond(vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionFalse))

						conds := pkgcond.Conditions(copyOfClass().Status.Conditions)
						Expect(conds.IsTrue(vmopv1.VirtualMachineClassConditionReady)).To(BeTrue())
						Expect(conds.GetReason(vmopv1.VirtualMachineClassConditionCompatible)).To(
							Equal(vmopv1.VirtualMachineClassReasonNarrowed))

						// The class reconciler writes no inventory here.
						var list vmopv1.VirtualMachineClassInventoryList
						Expect(ctx.Client.List(ctx, &list, client.InNamespace(ns))).To(Succeed())
						Expect(list.Items).To(BeEmpty())
					})

					It("is not evaluated when the system class has no inventory", func() {
						conds := pkgcond.Conditions(copyOfClass().Status.Conditions)
						Expect(conds.GetReason(vmopv1.VirtualMachineClassConditionReady)).To(
							Equal(vmopv1.VirtualMachineClassReasonNotEvaluated))
						Expect(conds.Has(vmopv1.VirtualMachineClassConditionCompatible)).To(BeFalse())
					})
				})
			})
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
					vmClass.Spec.CPU = vmopv1.FixedClassInt(8)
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

			Context("when only the zones change", func() {
				It("should keep the same instance", func() {
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					list := &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClass.Namespace))).To(Succeed())
					Expect(list.Items).To(HaveLen(1))
					name := list.Items[0].Name

					for _, zones := range []*[]string{{"zone-a"}, {}, nil} {
						vmClassCtx.VMClass.Spec.Zones = zones
						Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

						list = &vmopv1.VirtualMachineClassInstanceList{}
						Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClass.Namespace))).To(Succeed())
						Expect(list.Items).To(HaveLen(1))
						Expect(list.Items[0].Name).To(Equal(name))
						Expect(list.Items[0].Labels).To(HaveKey(vmopv1.VMClassInstanceActiveLabelKey))
					}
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

func unitTestsZoneBackfill() {
	const (
		namespace = "dummy-ns"
		name      = "dummy-vmclass"
	)

	var (
		patches    []string
		patchErr   error
		reconciler *virtualmachineclass.Reconciler
		ctx        context.Context
		c          client.Client
		class      *vmopv1.VirtualMachineClass
		initObjs   []client.Object

		// stamps is whether the class mutation webhook that serves a patch
		// stamps the class, which the fake client does not run.
		stamps bool

		// minMHz is the minimum host CPU frequency of the VM provider, which
		// decides if zone data is available without the classless capability.
		minMHz func() uint64
	)

	zoneData := func(generation, observed int64) []client.Object {
		target := &vimv1.ConfigTarget{}
		target.Name = "domain-c1"
		target.Generation = generation
		target.Status.ObservedGeneration = observed
		configOptions := &vimv1.VirtualMachineConfigOptions{}
		configOptions.Name = "vmx-21"
		guestOptions := &vimv1.VirtualMachineGuestOptions{}
		guestOptions.Name = "vmx-21"
		return []client.Object{target, configOptions, guestOptions}
	}

	stamp := func(class *vmopv1.VirtualMachineClass) {
		class.Annotations = map[string]string{
			pkgconst.ClassZoneBackfillVersionAnnotationKey: pkgconst.ClassZoneBackfillVersion,
		}
	}

	reconcile := func() (ctrl.Result, error) {
		return reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: client.ObjectKey{Namespace: namespace, Name: name},
		})
	}

	BeforeEach(func() {
		ctx = pkgcfg.UpdateContext(
			pkgcfg.NewContextWithDefaultConfig(),
			func(config *pkgcfg.Config) {
				config.Features.VMServiceClasslessVM = true
			})
		patches = nil
		patchErr = nil
		stamps = false
		minMHz = nil
		initObjs = zoneData(1, 1)

		class = &vmopv1.VirtualMachineClass{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		}
		setConfigSpec(class)
		vmopv1.SetClassLegacyCPU(&class.ObjectMeta, vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "2"},
		})
	})

	JustBeforeEach(func() {
		c = builder.NewFakeClientWithInterceptors(interceptor.Funcs{
			Patch: func(
				ctx context.Context,
				c client.WithWatch,
				obj client.Object,
				patch client.Patch,
				opts ...client.PatchOption) error {

				if _, ok := obj.(*vmopv1.VirtualMachineClass); !ok {
					return c.Patch(ctx, obj, patch, opts...)
				}

				data, err := patch.Data(obj)
				Expect(err).ToNot(HaveOccurred())
				patches = append(patches, string(data))
				if patchErr != nil {
					return patchErr
				}
				if err := c.Patch(ctx, obj, patch, opts...); err != nil {
					return err
				}
				if stamps {
					stamp(obj.(*vmopv1.VirtualMachineClass))
				}
				return nil
			},
		}, append([]client.Object{class}, initObjs...)...)
		reconciler = virtualmachineclass.NewReconcilerWithMinCPUFrequency(
			ctx, c, suite.GetLogger(), nil, minMHz)
	})

	When("the class lacks the stamp and zone data is available", func() {
		It("sends a patch that changes nothing but the resource version", func() {
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(HaveLen(1))
			Expect(patches[0]).To(MatchJSON(`{"metadata":{"resourceVersion":"999"}}`))
		})

		When("the patch stamps the class", func() {
			BeforeEach(func() { stamps = true })

			It("stops there, leaving the rest to the event the write causes", func() {
				Expect(reconcile()).To(Equal(ctrl.Result{}))
				Expect(patches).To(HaveLen(1))
			})
		})

		It("goes on with the class if the patch changed nothing", func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.ImmutableClasses = true
			})
			Expect(reconcile()).To(Equal(ctrl.Result{}))

			var list vmopv1.VirtualMachineClassInstanceList
			Expect(c.List(ctx, &list)).To(Succeed())
			Expect(list.Items).To(HaveLen(1))
		})

		It("does not retry or fail on a conflict", func() {
			patchErr = apierrors.NewConflict(
				schema.GroupResource{Resource: "virtualmachineclasses"}, name, errors.New("stale"))
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(HaveLen(1))
		})

		It("returns other errors", func() {
			patchErr = errors.New("boom")
			_, err := reconcile()
			Expect(err).To(MatchError(ContainSubstring("boom")))
		})
	})

	When("zone data is not available", func() {
		expectNoNudge := func() {
			_, err := reconcile()
			ExpectWithOffset(1, err).ToNot(HaveOccurred())
			ExpectWithOffset(1, patches).To(BeEmpty())
		}

		When("there is none", func() {
			BeforeEach(func() { initObjs = nil })
			It("does not nudge", expectNoNudge)
		})

		When("a ConfigTarget is not observed at its generation", func() {
			BeforeEach(func() { initObjs = zoneData(2, 1) })
			It("does not nudge", expectNoNudge)
		})

		When("there are no options", func() {
			BeforeEach(func() { initObjs = zoneData(1, 1)[:1] })
			It("does not nudge", expectNoNudge)
		})
	})

	When("the class has the current stamp", func() {
		BeforeEach(func() { stamp(class) })

		It("does not nudge", func() {
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(BeEmpty())
		})
	})

	When("the class has an older stamp", func() {
		BeforeEach(func() {
			class.Annotations = map[string]string{
				pkgconst.ClassZoneBackfillVersionAnnotationKey: "0",
			}
		})

		It("nudges", func() {
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(HaveLen(1))
		})
	})

	When("the classless VM capability is disabled", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMServiceClasslessVM = false
			})
			// The zone objects do not matter without the capability.
			initObjs = nil
		})

		When("the minimum host CPU frequency is known", func() {
			BeforeEach(func() { minMHz = func() uint64 { return 2400 } })

			It("nudges a class that lacks the stamp", func() {
				Expect(reconcile()).To(Equal(ctrl.Result{}))
				Expect(patches).To(HaveLen(1))
				Expect(patches[0]).To(MatchJSON(`{"metadata":{"resourceVersion":"999"}}`))
			})

			When("the patch stamps the class", func() {
				BeforeEach(func() { stamps = true })

				It("stops there, leaving the rest to the event the write causes", func() {
					Expect(reconcile()).To(Equal(ctrl.Result{}))
					Expect(patches).To(HaveLen(1))
				})
			})

			When("the class has the current stamp", func() {
				BeforeEach(func() { stamp(class) })

				It("does not nudge", func() {
					Expect(reconcile()).To(Equal(ctrl.Result{}))
					Expect(patches).To(BeEmpty())
				})
			})

			When("the class is being deleted", func() {
				BeforeEach(func() {
					class.Finalizers = []string{"test"}
					class.DeletionTimestamp = &metav1.Time{Time: time.Now()}
				})

				It("does not nudge", func() {
					Expect(reconcile()).To(Equal(ctrl.Result{}))
					Expect(patches).To(BeEmpty())
				})
			})
		})

		When("the minimum host CPU frequency is not known yet", func() {
			BeforeEach(func() { minMHz = func() uint64 { return 0 } })

			It("does not nudge and requeues", func() {
				Expect(reconcile()).To(Equal(ctrl.Result{RequeueAfter: 30 * time.Second}))
				Expect(patches).To(BeEmpty())
			})

			When("the class has the current stamp", func() {
				BeforeEach(func() { stamp(class) })

				It("does not requeue", func() {
					Expect(reconcile()).To(Equal(ctrl.Result{}))
					Expect(patches).To(BeEmpty())
				})
			})

			It("still reconciles the class instances", func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.ImmutableClasses = true
				})
				Expect(reconcile()).To(Equal(ctrl.Result{RequeueAfter: 30 * time.Second}))

				var list vmopv1.VirtualMachineClassInstanceList
				Expect(c.List(ctx, &list)).To(Succeed())
				Expect(list.Items).To(HaveLen(1))
			})
		})

		When("there is no provider", func() {
			It("does not nudge and requeues", func() {
				Expect(reconcile()).To(Equal(ctrl.Result{RequeueAfter: 30 * time.Second}))
				Expect(patches).To(BeEmpty())
			})
		})
	})

	When("the classless VM capability is enabled and the provider frequency is not known", func() {
		BeforeEach(func() { minMHz = func() uint64 { return 0 } })

		It("nudges from the zone objects and does not requeue", func() {
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(HaveLen(1))
		})
	})

	When("the classless VM capability is enabled and zone data is not available", func() {
		BeforeEach(func() {
			initObjs = nil
			minMHz = func() uint64 { return 2400 }
		})

		It("does not nudge and does not requeue, since the watches report the data", func() {
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(BeEmpty())
		})
	})

	When("the class is being deleted", func() {
		BeforeEach(func() {
			class.Finalizers = []string{"test"}
			class.DeletionTimestamp = &metav1.Time{Time: time.Now()}
		})

		It("does not nudge", func() {
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(BeEmpty())
		})
	})

	Describe("the zone data mapper", func() {
		It("enqueues every class", func() {
			other := class.DeepCopy()
			other.Name = "other"
			other.ResourceVersion = ""
			Expect(c.Create(ctx, other)).To(Succeed())

			requests := virtualmachineclass.ZoneDataMapper(c)(ctx, initObjs[0])
			Expect(requests).To(ConsistOf(
				ctrl.Request{NamespacedName: client.ObjectKey{Namespace: namespace, Name: name}},
				ctrl.Request{NamespacedName: client.ObjectKey{Namespace: namespace, Name: "other"}},
			))
		})

		It("enqueues nothing if the classes cannot be listed", func() {
			failing := builder.NewFakeClientWithInterceptors(interceptor.Funcs{
				List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
					return errors.New("boom")
				},
			})
			Expect(virtualmachineclass.ZoneDataMapper(failing)(ctx, initObjs[0])).To(BeEmpty())
		})
	})

	Describe("the zone data predicate", func() {
		p := virtualmachineclass.ZoneDataPredicate()

		target := func(generation, observed int64) *vimv1.ConfigTarget {
			t := &vimv1.ConfigTarget{}
			t.Generation = generation
			t.Status.ObservedGeneration = observed
			return t
		}

		It("passes an object that appears", func() {
			Expect(p.Create(event.CreateEvent{Object: target(1, 0)})).To(BeTrue())
		})

		It("passes a change of the generation or the status", func() {
			Expect(p.Update(event.UpdateEvent{
				ObjectOld: target(1, 0), ObjectNew: target(1, 1)})).To(BeTrue())
			Expect(p.Update(event.UpdateEvent{
				ObjectOld: target(1, 1), ObjectNew: target(2, 1)})).To(BeTrue())
		})

		It("ignores an update that changes neither", func() {
			Expect(p.Update(event.UpdateEvent{
				ObjectOld: target(1, 1), ObjectNew: target(1, 1)})).To(BeFalse())
		})

		It("compares the status of the options", func() {
			old := &vimv1.VirtualMachineConfigOptions{}
			changed := old.DeepCopy()
			changed.Status.ObservedGeneration = 1
			Expect(p.Update(event.UpdateEvent{ObjectOld: old, ObjectNew: old.DeepCopy()})).To(BeFalse())
			Expect(p.Update(event.UpdateEvent{ObjectOld: old, ObjectNew: changed})).To(BeTrue())

			oldGuest := &vimv1.VirtualMachineGuestOptions{}
			changedGuest := oldGuest.DeepCopy()
			changedGuest.Status.HardwareVersions = []vimv1.VirtualMachineGuestOptionsHardwareVersionStatus{{}}
			Expect(p.Update(event.UpdateEvent{
				ObjectOld: oldGuest, ObjectNew: oldGuest.DeepCopy()})).To(BeFalse())
			Expect(p.Update(event.UpdateEvent{
				ObjectOld: oldGuest, ObjectNew: changedGuest})).To(BeTrue())
		})

		It("ignores deletes and generic events", func() {
			Expect(p.Delete(event.DeleteEvent{Object: target(1, 1)})).To(BeFalse())
			Expect(p.Generic(event.GenericEvent{Object: target(1, 1)})).To(BeFalse())
		})
	})
}
