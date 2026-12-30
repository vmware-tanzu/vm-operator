// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

var _ = Describe(
	"Device memory reservation webhook validation",
	Label(
		testlabels.Create,
		testlabels.Update,
		testlabels.API,
		testlabels.Validation,
		testlabels.Webhook,
	),
	func() {
		const (
			memPath = "spec.resources.requests.memory: Forbidden: " +
				"a VM with a vGPU or DirectPath I/O device requires full"
		)

		withVGPU := func(vm *vmopv1.VirtualMachine) {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				VGPUs: []vmopv1.VirtualMachineVGPUDevice{
					{Name: "gpu-0", ProfileName: "a"},
				},
			}
		}
		withDirectPath := func(vm *vmopv1.VirtualMachine) {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				DynamicDirectPathIODevices: []vmopv1.VirtualMachineDynamicDirectPathIODevice{
					{Name: "pci-0", CustomLabel: "a"},
				},
			}
		}
		withLock := func(vm *vmopv1.VirtualMachine) {
			vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
				ReservationLockedToMax: ptr.To(true),
			}
		}
		withFullRequest := func(vm *vmopv1.VirtualMachine) {
			vm.Spec.Memory = ptr.To(resource.MustParse("8Gi"))
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Requests: &vmopv1.VirtualMachineResourceQuantity{
					Memory: ptr.To(resource.MustParse("8Gi")),
				},
			}
		}
		withPartialRequest := func(vm *vmopv1.VirtualMachine) {
			vm.Spec.Memory = ptr.To(resource.MustParse("8Gi"))
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Requests: &vmopv1.VirtualMachineResourceQuantity{
					Memory: ptr.To(resource.MustParse("4Gi")),
				},
			}
		}
		setCap := func(ctx *unitValidatingWebhookContext) {
			pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
				c.Features.VMServiceClasslessVM = true
			})
		}

		expectRejected := func(r admission.Response) {
			Expect(string(r.Result.Reason)).To(ContainSubstring(memPath))
		}
		expectNotChecked := func(r admission.Response) {
			Expect(string(r.Result.Reason)).ToNot(ContainSubstring(memPath))
		}

		Context("create", func() {
			var ctx *unitValidatingWebhookContext

			BeforeEach(func() {
				ctx = newUnitTestContextForValidatingWebhook(false)
				setCap(ctx)
			})

			DescribeTable("a device VM without full reservation is rejected",
				func(device, reserve func(*vmopv1.VirtualMachine)) {
					doTestWithContext(ctx, testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							device(ctx.vm)
							if reserve != nil {
								reserve(ctx.vm)
							}
						},
						expectAllowed: false,
						validate:      expectRejected,
					})
				},
				Entry("vGPU, no reservation", withVGPU, nil),
				Entry("DirectPath I/O, no reservation", withDirectPath, nil),
				Entry("vGPU, partial request", withVGPU, withPartialRequest),
			)

			DescribeTable("a device VM with full reservation is not rejected for memory",
				func(device, reserve func(*vmopv1.VirtualMachine)) {
					doTestWithContext(ctx, testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							device(ctx.vm)
							reserve(ctx.vm)
						},
						// Devices are still gated by the Flex field check.
						expectAllowed: false,
						validate:      expectNotChecked,
					})
				},
				Entry("vGPU, lock", withVGPU, withLock),
				Entry("DirectPath I/O, lock", withDirectPath, withLock),
				Entry("vGPU, request equals memory", withVGPU, withFullRequest),
			)

			It("does not check a VM without a device", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						withPartialRequest(ctx.vm)
					},
					expectAllowed: true,
				})
			})

			It("does not check VM Operator writes", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsVMOperatorAccount = true
						withVGPU(ctx.vm)
					},
					expectAllowed: false,
					validate:      expectNotChecked,
				})
			})
		})

		Context("update", func() {
			var ctx *unitValidatingWebhookContext

			BeforeEach(func() {
				ctx = newUnitTestContextForValidatingWebhook(true)
				setCap(ctx)
				// Edits to compute fields are only allowed after the schema
				// upgrade, and a powered-on VM restricts other hardware edits.
				bypassUpgradeCheck(&ctx.Context, ctx.vm, ctx.oldVM)
				ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
				ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
			})

			It("rejects a memory change while a device is attached", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						withVGPU(ctx.oldVM)
						withVGPU(ctx.vm)
						ctx.vm.Spec.Memory = ptr.To(resource.MustParse("16Gi"))
					},
					expectAllowed: false,
					validate:      expectRejected,
				})
			})

			It("rejects adding a device without a reservation", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						withVGPU(ctx.vm)
					},
					expectAllowed: false,
					validate:      expectRejected,
				})
			})

			It("does not check a power state change of an unreserved device VM", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						withVGPU(ctx.oldVM)
						withVGPU(ctx.vm)
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					expectAllowed: true,
				})
			})

			It("rejects removing the reservation while a device is attached", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						withVGPU(ctx.oldVM)
						withVGPU(ctx.vm)
						withLock(ctx.oldVM)
					},
					expectAllowed: false,
					validate:      expectRejected,
				})
			})

			It("rejects lowering the memory request while a device is attached", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						withVGPU(ctx.oldVM)
						withVGPU(ctx.vm)
						withFullRequest(ctx.oldVM)
						withFullRequest(ctx.vm)
						ctx.vm.Spec.Resources.Requests.Memory =
							ptr.To(resource.MustParse("4Gi"))
					},
					expectAllowed: false,
					validate:      expectRejected,
				})
			})

			It("does not check a change to the memory limit of an unreserved device VM", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						withVGPU(ctx.oldVM)
						withVGPU(ctx.vm)
						ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
							Limits: &vmopv1.VirtualMachineResourceQuantity{
								Memory: ptr.To(resource.MustParse("16Gi")),
							},
						}
					},
					expectAllowed: true,
				})
			})

			It("allows a spec change with full reservation", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						withVGPU(ctx.oldVM)
						withVGPU(ctx.vm)
						withLock(ctx.oldVM)
						withLock(ctx.vm)
						ctx.vm.Spec.Memory = ptr.To(resource.MustParse("16Gi"))
					},
					expectAllowed: true,
				})
			})

			It("allows removing the device without a reservation", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						withVGPU(ctx.oldVM)
					},
					expectAllowed: true,
				})
			})

			It("does not check a metadata-only change", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						withVGPU(ctx.oldVM)
						withVGPU(ctx.vm)
						ctx.vm.Labels = map[string]string{"a": "b"}
					},
					expectAllowed: true,
				})
			})

			It("does not check a status-only change", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						withVGPU(ctx.oldVM)
						withVGPU(ctx.vm)
						ctx.vm.Status.Hardware = &vmopv1.VirtualMachineHardwareStatus{
							VGPUs: []vmopv1.VirtualMachineHardwareVGPUStatus{{}},
						}
					},
					expectAllowed: true,
				})
			})

			It("does not check a VM of a fixed class whose devices are only in status", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						status := &vmopv1.VirtualMachineHardwareStatus{
							VGPUs: []vmopv1.VirtualMachineHardwareVGPUStatus{{}},
						}
						ctx.oldVM.Status.Hardware = status
						ctx.vm.Status.Hardware = status
						ctx.vm.Spec.Memory = ptr.To(resource.MustParse("16Gi"))
					},
					expectAllowed: true,
				})
			})

			It("does not check VM Operator writes", func() {
				doTestWithContext(ctx, testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsVMOperatorAccount = true
						withVGPU(ctx.oldVM)
						withVGPU(ctx.vm)
						ctx.vm.Spec.Memory = ptr.To(resource.MustParse("16Gi"))
					},
					expectAllowed: true,
				})
			})
		})
	})
