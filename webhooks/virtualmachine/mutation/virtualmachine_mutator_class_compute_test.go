// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mutation_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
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

		onUpdate := func(oldVM *vmopv1.VirtualMachine) (bool, error) {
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

			It("maps a supported latency default", func() {
				level := string(vmopv1.VirtualMachineLatencySensitivityHigh)
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					LatencySensitivity: &vmopv1.EnumPolicy{Default: &level},
				}
				createClass()

				_, err := onCreate()
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.LatencySensitivity).To(HaveValue(Equal(vmopv1.VirtualMachineLatencySensitivityHigh)))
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

			It("re-defaults fields on a class change", func() {
				class.Name = "large"
				class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					HotAddEnabled: vmopv1.FixedClassBool(true),
				}
				createClass()
				oldVM := vm.DeepCopy()
				vm.Spec.ClassName = "large"
				yes := true
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
					IOMMUEnabled: &yes,
				}

				mutated, err := onUpdate(oldVM)
				Expect(err).ToNot(HaveOccurred())
				Expect(mutated).To(BeTrue())
				Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(HaveValue(BeTrue()))
				// The previous class's value does not carry over.
				Expect(vm.Spec.CPUAdvanced.IOMMUEnabled).To(BeNil())
			})

			It("disables hot-remove when the new class omits the preset", func() {
				class.Name = "large"
				createClass()
				oldVM := vm.DeepCopy()
				vm.Spec.ClassName = "large"
				yes := true
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{HotRemoveEnabled: &yes}

				_, err := onUpdate(oldVM)
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.CPUAdvanced.HotRemoveEnabled).To(HaveValue(BeFalse()))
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
