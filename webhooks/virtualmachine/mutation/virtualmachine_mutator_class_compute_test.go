// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mutation_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	"github.com/vmware-tanzu/vm-operator/test/builder"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachine/mutation"
)

var _ = Describe(
	"SetClassComputeDefaults",
	Label(
		testlabels.API,
		testlabels.Create,
		testlabels.Update,
		testlabels.Mutation,
		testlabels.Webhook,
	),
	func() {

		var (
			ctx   *builder.UnitTestContextForMutatingWebhook
			vm    *vmopv1.VirtualMachine
			class *vmopv1.VirtualMachineClass
		)

		BeforeEach(func() {
			vm = builder.DummyVirtualMachine()
			vm.Spec.ClassName = "small"
			obj, err := builder.ToUnstructured(vm)
			Expect(err).ToNot(HaveOccurred())
			ctx = suite.NewUnitTestContextForMutatingWebhook(obj)
			pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
				c.Features.VMServiceClasslessVM = true
				c.Features.VMResizeCPUMemory = true
			})

			class = &vmopv1.VirtualMachineClass{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "small",
					Namespace: vm.Namespace,
				},
			}
		})

		createClass := func() {
			GinkgoHelper()
			Expect(ctx.Client.Create(ctx, class)).To(Succeed())
		}

		onCreate := func() (bool, error) {
			return mutation.SetClassComputeDefaultsOnCreate(
				&ctx.WebhookRequestContext, ctx.Client, vm)
		}

		// stampUpgraded marks the VM as schema upgraded, as the schema upgrade
		// does, because the update path waits for it.
		stampUpgraded := func() {
			pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
				c.BuildVersion = testBuildVersion
			})
			if vm.Annotations == nil {
				vm.Annotations = map[string]string{}
			}
			vm.Annotations[pkgconst.UpgradedToBuildVersionAnnotationKey] = pkgcfg.FromContext(ctx).BuildVersion
			vm.Annotations[pkgconst.UpgradedToSchemaVersionAnnotationKey] = vmopv1.GroupVersion.Version
			vm.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey] = vmopv1util.ActivatedFeatureVersion(ctx).String()
		}

		onUpdate := func(oldVM *vmopv1.VirtualMachine) (bool, error) {
			stampUpgraded()
			return mutation.SetClassComputeDefaultsOnUpdate(
				&ctx.WebhookRequestContext, ctx.Client, vm, oldVM)
		}

		When("the capability is disabled", func() {
			It("does not mutate", func() {
				pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
					c.Features.VMServiceClasslessVM = false
				})
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(true),
				}
				createClass()
				mutated, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeFalse())
				Expect(vm.Spec.CPUAdvanced).To(BeNil())
			})
		})

		When("the VM has no class", func() {
			It("does not mutate", func() {
				vm.Spec.ClassName = ""
				mutated, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeFalse())
			})
		})

		When("the class does not exist yet", func() {
			It("admits the VM unchanged", func() {
				mutated, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeFalse())
				Expect(vm.Spec.CPUAdvanced).To(BeNil())
			})
		})

		When("the VM is created", func() {
			It("copies typed defaults and replaces conflicting values", func() {
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(true),
					Topology: &vmopv1.VirtualMachineClassCPUTopologySpec{
						CoresPerSocket: vmopv1.FixedClassInt(2),
					},
				}
				class.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(false),
				}
				createClass()
				no := false
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{HotAddEnabled: &no}

				mutated, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeTrue())
				Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(HaveValue(BeTrue()))
				Expect(vm.Spec.CPUAdvanced.Topology.CoresPerSocket).To(HaveValue(BeEquivalentTo(2)))
				Expect(vm.Spec.MemoryAdvanced.HotAddEnabled).To(HaveValue(BeFalse()))
			})

			It("keeps VM fields the class does not set", func() {
				class.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(true),
				}
				createClass()
				yes := true
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{HotRemoveEnabled: &yes}

				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.HotRemoveEnabled).To(HaveValue(BeTrue()))
				Expect(vm.Spec.MemoryAdvanced.HotAddEnabled).To(HaveValue(BeTrue()))
			})

			It("materializes native raw presets while typed defaults win", func() {
				class.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","cpuHotAddEnabled":true,"nestedHVEnabled":true}`)
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(false),
				}
				createClass()

				mutated, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeTrue())
				Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(HaveValue(BeFalse()))
				Expect(vm.Spec.CPUAdvanced.NestedHardwareVirtualizationEnabled).To(HaveValue(BeTrue()))

				// The class itself is not modified.
				var actual vmopv1.VirtualMachineClass
				Expect(ctx.Client.Get(ctx, ctrlclient.ObjectKeyFromObject(class), &actual)).To(Succeed())
				Expect(actual.Spec.ConfigSpec).To(MatchJSON(class.Spec.ConfigSpec))
			})

			It("never replaces a VM value with a preset only the raw configSpec holds", func() {
				class.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","nestedHVEnabled":false,"numCoresPerSocket":2}`)
				createClass()
				yes := true
				cores := int32(8)
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
					NestedHardwareVirtualizationEnabled: &yes,
					Topology:                            &vmopv1.VirtualMachineCPUTopologySpec{CoresPerSocket: &cores},
				}

				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.NestedHardwareVirtualizationEnabled).To(HaveValue(BeTrue()))
				Expect(vm.Spec.CPUAdvanced.Topology.CoresPerSocket).To(HaveValue(BeEquivalentTo(8)))

				// An unset field still takes the raw preset.
				vm.Spec.CPUAdvanced = nil
				_, err = onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.NestedHardwareVirtualizationEnabled).To(HaveValue(BeFalse()))
				Expect(vm.Spec.CPUAdvanced.Topology.CoresPerSocket).To(HaveValue(BeEquivalentTo(2)))
			})

			It("keeps the typed override setting when the typed policy has no default", func() {
				yes := true
				class.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","cpuHotAddEnabled":false}`)
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: &vmopv1.BoolPolicy{AllowOverride: &yes},
				}
				createClass()
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{HotAddEnabled: &yes}

				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(HaveValue(BeTrue()))

				vm.Spec.CPUAdvanced = nil
				_, err = onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(HaveValue(BeFalse()))
			})

			It("maps a supported latency default", func() {
				level := string(vmopv1.VirtualMachineLatencySensitivityNormal)
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					LatencySensitivity: &vmopv1.EnumPolicy{Default: &level},
				}
				createClass()

				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.LatencySensitivity).To(HaveValue(Equal(vmopv1.VirtualMachineLatencySensitivityNormal)))
			})

			It("fills only unset fields when the policy allows an override", func() {
				yes, no := true, false
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled:    &vmopv1.BoolPolicy{Default: &yes, AllowOverride: &yes},
					HotRemoveEnabled: &vmopv1.BoolPolicy{Default: &yes},
				}
				createClass()
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{HotAddEnabled: &no}

				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(HaveValue(BeFalse()))
				Expect(vm.Spec.CPUAdvanced.HotRemoveEnabled).To(HaveValue(BeTrue()))
			})

			It("replaces a user value outside the policy and keeps one inside it", func() {
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					Topology: &vmopv1.VirtualMachineClassCPUTopologySpec{
						CoresPerSocket: &vmopv1.IntRange{
							Min:     ptr.To(int32(2)),
							Max:     ptr.To(int32(8)),
							Default: ptr.To(int32(4)),
						},
					},
				}
				createClass()

				inside := int32(8)
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
					Topology: &vmopv1.VirtualMachineCPUTopologySpec{CoresPerSocket: &inside},
				}
				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.Topology.CoresPerSocket).To(HaveValue(BeEquivalentTo(8)))

				outside := int32(16)
				vm.Spec.CPUAdvanced.Topology.CoresPerSocket = &outside
				_, err = onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.Topology.CoresPerSocket).To(HaveValue(BeEquivalentTo(4)))
			})

			It("replaces a latency level outside the allowed levels", func() {
				allowed := []string{"Normal", "High"}
				def := "Normal"
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					LatencySensitivity: &vmopv1.EnumPolicy{Default: &def, Allowed: &allowed},
				}
				createClass()

				level := vmopv1.VirtualMachineLatencySensitivityHigh
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{LatencySensitivity: &level}
				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.LatencySensitivity).To(HaveValue(Equal(vmopv1.VirtualMachineLatencySensitivityHigh)))

				level = vmopv1.VirtualMachineLatencySensitivityHighWithHyperthreading
				vm.Spec.CPUAdvanced.LatencySensitivity = &level
				_, err = onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.LatencySensitivity).To(HaveValue(Equal(vmopv1.VirtualMachineLatencySensitivityNormal)))
			})

			It("does not copy High latency to a VM without full reservations", func() {
				class.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","latencySensitivity":{"level":"high"}}`)
				createClass()

				mutated, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeFalse())
				Expect(vm.Spec.CPUAdvanced).To(BeNil())
			})

			It("copies High latency to a VM with full reservations", func() {
				class.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","latencySensitivity":{"level":"high"}}`)
				createClass()
				size := resource.MustParse("4Gi")
				vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
					Size:     &vmopv1.VirtualMachineResourceQuantity{Memory: &size},
					Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: &size, CPU: ptr.To(resource.MustParse("2"))},
				}

				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.LatencySensitivity).To(HaveValue(Equal(vmopv1.VirtualMachineLatencySensitivityHigh)))
			})

			It("does not copy the memory reservation lock next to an explicit memory request", func() {
				class.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedSpec{
					ReservationLockedToMax: vmopv1.FixedClassBool(true),
				}
				createClass()
				request := resource.MustParse("1Gi")
				vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
					Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: &request},
				}

				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.MemoryAdvanced).To(BeNil())

				// Without the request the lock is copied.
				vm.Spec.Resources = nil
				_, err = onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.MemoryAdvanced.ReservationLockedToMax).To(HaveValue(BeTrue()))
			})

			It("copies a topology only when it fits the VM's CPU count", func() {
				class.Spec.CPU = vmopv1.FixedClassResource(resource.MustParse("4"))
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					Topology: &vmopv1.VirtualMachineClassCPUTopologySpec{
						CoresPerSocket: vmopv1.FixedClassInt(2),
						VNUMANodeCount: vmopv1.FixedClassInt(2),
					},
				}
				createClass()

				// The VM's own size of 6 is not divisible into two nodes of a
				// compatible size with two cores per socket.
				six := resource.MustParse("6")
				vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
					Size: &vmopv1.VirtualMachineResourceQuantity{CPU: &six},
				}
				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced).To(BeNil())

				// A size of 4 fits.
				four := resource.MustParse("4")
				vm.Spec.Resources.Size.CPU = &four
				_, err = onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.Topology.CoresPerSocket).To(HaveValue(BeEquivalentTo(2)))
				Expect(vm.Spec.CPUAdvanced.Topology.VNUMANodeCount).To(HaveValue(BeEquivalentTo(2)))
			})

			It("uses the class CPU default when the VM sets no size", func() {
				class.Spec.CPU = vmopv1.FixedClassResource(resource.MustParse("6"))
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					Topology: &vmopv1.VirtualMachineClassCPUTopologySpec{
						CoresPerSocket: vmopv1.FixedClassInt(4),
						VNUMANodeCount: vmopv1.FixedClassInt(4),
					},
				}
				createClass()
				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced).To(BeNil())
			})

			It("does not mutate a VM for a class with no compute presets", func() {
				createClass()
				mutated, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeFalse())
				Expect(vm.Spec.CPUAdvanced).To(BeNil())
				Expect(vm.Spec.MemoryAdvanced).To(BeNil())
			})
		})

		When("the VM is updated", func() {
			It("does not consult the class on an ordinary update", func() {
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(true),
				}
				createClass()
				mutated, err := onUpdate(vm.DeepCopy())
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeFalse())
				Expect(vm.Spec.CPUAdvanced).To(BeNil())
			})

			It("waits for the schema upgrade before changing a VM on update", func() {
				class.Name = "large"
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(true),
				}
				class.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(true),
				}
				createClass()
				oldVM := vm.DeepCopy()
				vm.Spec.ClassName = "large"

				// The VM is not stamped as upgraded.
				mutated, err := mutation.SetClassComputeDefaultsOnUpdate(
					&ctx.WebhookRequestContext, ctx.Client, vm, oldVM)
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeFalse())
				Expect(vm.Spec.CPUAdvanced).To(BeNil())
				Expect(vm.Spec.MemoryAdvanced).To(BeNil())

				mutated, err = onUpdate(oldVM)
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeTrue())
				Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(HaveValue(BeTrue()))
			})

			It("retains values when the class is removed", func() {
				oldVM := vm.DeepCopy()
				yes := true
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{HotAddEnabled: &yes}
				vm.Spec.ClassName = ""
				mutated, err := onUpdate(oldVM)
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeFalse())
				Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(HaveValue(BeTrue()))
			})

			It("replaces class-supplied values and clears ones the new class omits", func() {
				// The previous class supplied IOMMU and hot-remove; the new one
				// supplies hot-add only.
				old := class.DeepCopy()
				old.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					IOMMUEnabled:     vmopv1.FixedClassBool(true),
					HotRemoveEnabled: vmopv1.FixedClassBool(true),
					HotAddEnabled:    vmopv1.FixedClassBool(false),
					Topology: &vmopv1.VirtualMachineClassCPUTopologySpec{
						CoresPerSocket: vmopv1.FixedClassInt(4),
					},
				}
				Expect(ctx.Client.Create(ctx, old)).To(Succeed())
				class.Name = "large"
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(true),
				}
				createClass()

				oldVM := vm.DeepCopy()
				vm.Spec.ClassName = "large"
				yes, no := true, false
				cores := int32(4)
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
					IOMMUEnabled:     &yes,
					HotRemoveEnabled: &yes,
					HotAddEnabled:    &no,
					Topology:         &vmopv1.VirtualMachineCPUTopologySpec{CoresPerSocket: &cores},
				}

				mutated, err := onUpdate(oldVM)
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeTrue())
				Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(HaveValue(BeTrue()))
				// The previous class's values are re-defaulted explicitly, so
				// the old value does not stay in place.
				Expect(vm.Spec.CPUAdvanced.IOMMUEnabled).To(HaveValue(BeFalse()))
				Expect(vm.Spec.CPUAdvanced.HotRemoveEnabled).To(HaveValue(BeFalse()))
				// Omission already means automatic topology, so it is cleared.
				Expect(vm.Spec.CPUAdvanced.Topology).To(BeNil())
			})

			It("keeps values neither class supplied", func() {
				old := class.DeepCopy()
				Expect(ctx.Client.Create(ctx, old)).To(Succeed())
				class.Name = "large"
				createClass()
				oldVM := vm.DeepCopy()
				vm.Spec.ClassName = "large"
				yes := true
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{HotRemoveEnabled: &yes}

				mutated, err := onUpdate(oldVM)
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeFalse())
				Expect(vm.Spec.CPUAdvanced.HotRemoveEnabled).To(HaveValue(BeTrue()))
			})

			It("keeps values when the previous class cannot be resolved", func() {
				class.Name = "large"
				createClass()
				oldVM := vm.DeepCopy()
				oldVM.Spec.ClassName = "gone"
				vm.Spec.ClassName = "large"
				yes := true
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{HotRemoveEnabled: &yes}

				_, err := onUpdate(oldVM)
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.HotRemoveEnabled).To(HaveValue(BeTrue()))
			})

			It("does nothing on a class change when resize is disabled", func() {
				pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
					c.Features.VMResizeCPUMemory = false
				})
				class.Name = "large"
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(true),
				}
				createClass()
				oldVM := vm.DeepCopy()
				vm.Spec.ClassName = "large"
				mutated, err := onUpdate(oldVM)
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeFalse())
				Expect(vm.Spec.CPUAdvanced).To(BeNil())
			})
		})

		When("immutable classes are enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
					c.Features.ImmutableClasses = true
				})
			})

			It("reads the selected class instance instead of the live class", func() {
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(false),
				}
				createClass()
				instance := &vmopv1.VirtualMachineClassInstance{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "small-snapshot",
						Namespace: vm.Namespace,
					},
				}
				instance.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(true),
				}
				Expect(ctx.Client.Create(ctx, instance)).To(Succeed())
				vm.Spec.Class = &common.LocalObjectRef{Name: instance.Name}

				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(HaveValue(BeTrue()))
			})

			It("does not re-default a VM whose spec.class is only backfilled on a label edit", func() {
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(true),
				}
				createClass()
				instance := &vmopv1.VirtualMachineClassInstance{
					ObjectMeta: metav1.ObjectMeta{Name: "small-snapshot", Namespace: vm.Namespace},
				}
				instance.Spec.CPUAdvanced = class.Spec.CPUAdvanced.DeepCopy()
				Expect(ctx.Client.Create(ctx, instance)).To(Succeed())

				// A VM created before immutable classes has no spec.class, and
				// the user's own value differs from the class default.
				no := false
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{HotAddEnabled: &no}
				oldVM := vm.DeepCopy()
				// ResolveClassAndClassName backfills spec.class on the update.
				vm.Spec.Class = &common.LocalObjectRef{Name: instance.Name}
				vm.Labels = map[string]string{"edited": "true"}

				mutated, err := onUpdate(oldVM)
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeFalse())
				Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(HaveValue(BeFalse()))
			})

			It("admits a VM whose class instance does not exist", func() {
				createClass()
				vm.Spec.Class = &common.LocalObjectRef{Name: "missing-snapshot"}

				mutated, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeFalse())
				Expect(vm.Spec.CPUAdvanced).To(BeNil())
			})

			It("does not read the previous class instance after className changes", func() {
				class.Name = "large"
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(true),
				}
				createClass()
				vm.Spec.Class = &common.LocalObjectRef{Name: "previous-snapshot"}
				oldVM := vm.DeepCopy()
				oldVM.Spec.ClassName = "previous"
				vm.Spec.ClassName = "large"

				_, err := onUpdate(oldVM)
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(HaveValue(BeTrue()))
			})
		})
	})
