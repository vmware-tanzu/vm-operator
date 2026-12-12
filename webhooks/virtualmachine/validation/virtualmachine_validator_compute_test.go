// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	. "github.com/onsi/ginkgo/v2"

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

var _ = Describe(
	"ComputeConfig webhook validation",
	Label(
		testlabels.Update,
		testlabels.API,
		testlabels.Validation,
		testlabels.Webhook,
	),
	func() {
		var ctx *unitValidatingWebhookContext

		// q parses a resource.Quantity string and returns a pointer to the result.
		q := func(s string) *resource.Quantity {
			p := resource.MustParse(s)
			return &p
		}

		// f returns a pointer to a CPUFrequency.
		f := func(s string) *vmopv1.CPUFrequency {
			p := vmopv1.CPUFrequency(s)
			return &p
		}

		BeforeEach(func() {
			ctx = newUnitTestContextForValidatingWebhook(true)
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMServiceClasslessVM = true
			})
			bypassUpgradeCheck(&ctx.Context, ctx.vm, ctx.oldVM)
		})

		doTest := func(args testParams) {
			doTestWithContext(ctx, args)
		}

		// ------------------------------------------------------------------ //
		// Capability gate
		// ------------------------------------------------------------------ //

		Context("capability gate — VMServiceClasslessVM required", func() {
			DescribeTable("fields require the VMServiceClasslessVM supervisor capability",
				doTest,
				Entry("spec.cpu non-nil without capability → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
								c.Features.VMServiceClasslessVM = false
							})
							ctx.vm.Spec.CPU = q("4")
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpu: Forbidden: the VM Compute Config (via VMServiceClasslessVM) feature is not enabled"),
					},
				),
				Entry("spec.memory non-nil without capability → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
								c.Features.VMServiceClasslessVM = false
							})
							ctx.vm.Spec.Memory = q("4Gi")
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.memory: Forbidden: the VM Compute Config (via VMServiceClasslessVM) feature is not enabled"),
					},
				),
				Entry("spec.resources non-nil without capability → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
								c.Features.VMServiceClasslessVM = false
							})
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources: Forbidden: the VM Compute Config (via VMServiceClasslessVM) feature is not enabled"),
					},
				),
				Entry("spec.cpuAdvanced non-nil without capability → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
								c.Features.VMServiceClasslessVM = false
							})
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpuAdvanced: Forbidden: the VM Compute Config (via VMServiceClasslessVM) feature is not enabled"),
					},
				),
				Entry("spec.memoryAdvanced non-nil without capability → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
								c.Features.VMServiceClasslessVM = false
							})
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.memoryAdvanced: Forbidden: the VM Compute Config (via VMServiceClasslessVM) feature is not enabled"),
					},
				),
			)
		})

		// ------------------------------------------------------------------ //
		// spec.cpu and spec.memory validations
		// ------------------------------------------------------------------ //

		Context("spec.cpu and spec.memory validations", func() {
			DescribeTable("spec.cpu and spec.memory must be > 0 when set",
				doTest,
				Entry("spec.cpu = 0 → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.CPU = q("0")
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpu: Invalid value", "must be greater than 0 when set"),
					},
				),
				Entry("spec.memory = 0 → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("0")
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.memory: Invalid value", "must be greater than 0 when set"),
					},
				),
			)

			DescribeTable("spec.cpu must be a whole number of vCPUs",
				doTest,
				Entry("spec.cpu = 1.5 → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.CPU = q("1.5")
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpu: Invalid value", "must be a whole number of vCPUs"),
					},
				),
				Entry("spec.cpu = 0.5 → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.CPU = q("0.5")
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpu: Invalid value", "must be a whole number of vCPUs"),
					},
				),
				Entry("spec.cpu = 1.9999 → rejected (rounds up to 2)",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.CPU = q("1.9999")
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpu: Invalid value", "must be a whole number of vCPUs"),
					},
				),
				Entry("spec.cpu = 1999900u → rejected (rounds up to 2)",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.CPU = q("1999900u")
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpu: Invalid value", "must be a whole number of vCPUs"),
					},
				),
				Entry("spec.cpu = 2 → allowed",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.CPU = q("2")
						},
						expectAllowed: true,
					},
				),
			)

			DescribeTable("spec.cpu must not exceed the int32 range OverwriteSpecComputeConfig converts it into",
				doTest,
				Entry("spec.cpu = math.MaxInt32 → allowed",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.CPU = q("2147483647")
						},
						expectAllowed: true,
					},
				),
				Entry("spec.cpu = math.MaxInt32 + 1 → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.CPU = q("2147483648")
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpu: Invalid value", "must not exceed 2147483647"),
					},
				),
			)
		})

		// ------------------------------------------------------------------ //
		// Limits field validations
		// ------------------------------------------------------------------ //

		Context("limits field validations", func() {
			DescribeTable("limits.{cpu,memory} must be > 0 when set (nil = unlimited)",
				doTest,
				Entry("limits.cpuFrequency = 0MHz → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: f("0MHz")},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources.limits.cpuFrequency: Invalid value", "must be greater than 0 when set"),
					},
				),
				Entry("limits.memory = 0 → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{Memory: q("0")},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources.limits.memory: Invalid value", "must be greater than 0 or -1 (unlimited) when set"),
					},
				),
				Entry("limits.cpuFrequency unset (unlimited) → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{Memory: q("8Gi")},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("limits.memory = -1 (unlimited sentinel) → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{Memory: q("-1")},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("limits.cpuFrequency = -2MHz → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: f("-2MHz")},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources.limits.cpuFrequency: Invalid value", "invalid CPU frequency"),
					},
				),
				Entry("limits.cpuFrequency = bare integer → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: f("2000")},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources.limits.cpuFrequency: Invalid value", "a MHz or GHz unit is required"),
					},
				),
				Entry("limits.cpuFrequency = milli suffix → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: f("2000m")},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources.limits.cpuFrequency: Invalid value", "a MHz or GHz unit is required"),
					},
				),
				Entry("limits.cpuFrequency = decimal GHz → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: f("2.4GHz")},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("limits.memory = -100 (negative, not the -1 sentinel) → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{Memory: q("-100")},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources.limits.memory: Invalid value", "must be greater than 0 or -1 (unlimited) when set"),
					},
				),
			)
		})

		// ------------------------------------------------------------------ //
		// Requests field validations
		// ------------------------------------------------------------------ //

		Context("requests field validations", func() {
			DescribeTable("requests.{cpu,memory} must not be negative when set",
				doTest,
				Entry("requests.cpuFrequency = -1MHz → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: f("-1MHz")},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources.requests.cpuFrequency: Invalid value", "invalid CPU frequency"),
					},
				),
				Entry("requests.memory = -1 → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("-1")},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources.requests.memory: Invalid value", "must not be negative when set"),
					},
				),
				Entry("requests.cpuFrequency = 0MHz → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: f("0MHz")},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("requests.memory = 0 → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("0")},
							}
						},
						expectAllowed: true,
					},
				),
			)
		})

		// ------------------------------------------------------------------ //
		// Ordering validations
		// ------------------------------------------------------------------ //

		Context("ordering validations", func() {
			DescribeTable("requests/size/limits ordering constraints",
				doTest,
				Entry("requests.cpuFrequency > limits.cpuFrequency → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: f("3000MHz")},
								Limits:   &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: f("2000MHz")},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources.requests.cpuFrequency: Invalid value", "must be less than or equal to limits.cpuFrequency"),
					},
				),
				Entry("requests.memory > spec.memory → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("4Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("8Gi")},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources.requests.memory: Invalid value", "must be less than or equal to spec.memory"),
					},
				),
				Entry("requests.memory > limits.memory → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("8Gi")},
								Limits:   &vmopv1.VirtualMachineResourceQuantity{Memory: q("4Gi")},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources.requests.memory: Invalid value", "must be less than or equal to limits.memory"),
					},
				),
				Entry("spec.memory > limits.memory → accepted (size and limits are independent)",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("16Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{Memory: q("8Gi")},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("requests.cpuFrequency > 0 with no limit (unlimited) → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: f("3000MHz")},
								Limits:   &vmopv1.VirtualMachineResourceQuantity{Memory: q("8Gi")},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("requests.memory > 0 with limits.memory = -1 (unlimited) → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("8Gi")},
								Limits:   &vmopv1.VirtualMachineResourceQuantity{Memory: q("-1")},
							}
						},
						expectAllowed: true,
					},
				),
			)
		})

		// ------------------------------------------------------------------ //
		// LatencySensitivity full reservation (CPU + memory)
		// ------------------------------------------------------------------ //

		Context("LatencySensitivity full reservation", func() {
			DescribeTable("High/HighWithHyperthreading requires full CPU and memory reservation",
				doTest,
				Entry("High + requests.memory != spec.memory + no reservationLockedToMax → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("8Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("4Gi")},
							}
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								LatencySensitivity: ptr.To(vmopv1.VirtualMachineLatencySensitivityHigh),
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpuAdvanced.latencySensitivity: Invalid value", "requires full memory reservation"),
					},
				),
				Entry("High + requests.memory == spec.memory + requests.cpuFrequency > 0 → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("8Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{
									Memory:       q("8Gi"),
									CPUFrequency: f("2000MHz"),
								},
							}
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								LatencySensitivity: ptr.To(vmopv1.VirtualMachineLatencySensitivityHigh),
							}
						},
						expectAllowed: true,
					},
				),
				Entry("High + memoryAdvanced.reservationLockedToMax=true + requests.cpuFrequency > 0 → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: f("2000MHz")},
							}
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								LatencySensitivity: ptr.To(vmopv1.VirtualMachineLatencySensitivityHigh),
							}
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								ReservationLockedToMax: ptr.To(true),
							}
						},
						expectAllowed: true,
					},
				),
				Entry("High + requests.memory nil + spec.memory set + no reservationLockedToMax → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("8Gi")
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								LatencySensitivity: ptr.To(vmopv1.VirtualMachineLatencySensitivityHigh),
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpuAdvanced.latencySensitivity: Invalid value", "requires full memory reservation"),
					},
				),
				Entry("HighWithHyperthreading + requests.memory != spec.memory → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("8Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("4Gi")},
							}
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								LatencySensitivity: ptr.To(vmopv1.VirtualMachineLatencySensitivityHighWithHyperthreading),
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpuAdvanced.latencySensitivity: Invalid value", "requires full memory reservation"),
					},
				),
				Entry("High + memory satisfied + no CPU reservation → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("8Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("8Gi")},
							}
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								LatencySensitivity: ptr.To(vmopv1.VirtualMachineLatencySensitivityHigh),
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpuAdvanced.latencySensitivity: Invalid value", "High Latency Sensitivity requires you to set 100% CPU reservation for this VM"),
					},
				),
			)
		})

		// ------------------------------------------------------------------ //
		// reservationLockedToMax constraints
		// ------------------------------------------------------------------ //

		Context("reservationLockedToMax constraints", func() {
			DescribeTable("requests.memory and limits.memory rules",
				doTest,
				// requests.memory is unconditionally forbidden when lock is set.
				Entry("lock=true + requests.memory != spec.memory → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("8Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("4Gi")},
							}
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								ReservationLockedToMax: ptr.To(true),
							}
						},
						expectAllowed: false,
						validate: doValidateWithMsg(
							"spec.resources.requests.memory: Invalid value",
							"must not be set when spec.memoryAdvanced.reservationLockedToMax is true"),
					},
				),
				Entry("lock=true + requests.memory == spec.memory → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("8Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("8Gi")},
							}
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								ReservationLockedToMax: ptr.To(true),
							}
						},
						expectAllowed: false,
						validate: doValidateWithMsg(
							"spec.resources.requests.memory: Invalid value",
							"must not be set when spec.memoryAdvanced.reservationLockedToMax is true"),
					},
				),
				Entry("lock=true + requests.memory set + spec.memory nil → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("4Gi")},
							}
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								ReservationLockedToMax: ptr.To(true),
							}
						},
						expectAllowed: false,
						validate: doValidateWithMsg(
							"spec.resources.requests.memory: Invalid value",
							"must not be set when spec.memoryAdvanced.reservationLockedToMax is true"),
					},
				),
				Entry("lock=true + requests.memory nil → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								ReservationLockedToMax: ptr.To(true),
							}
						},
						expectAllowed: true,
					},
				),
				// limits.memory must be >= spec.memory when lock is set.
				Entry("lock=true + limits.memory < spec.memory → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("16Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{Memory: q("8Gi")},
							}
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								ReservationLockedToMax: ptr.To(true),
							}
						},
						expectAllowed: false,
						validate: doValidateWithMsg(
							"spec.resources.limits.memory: Invalid value",
							"must be greater than or equal to spec.memory when spec.memoryAdvanced.reservationLockedToMax is true"),
					},
				),
				Entry("lock=true + limits.memory == spec.memory → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("16Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{Memory: q("16Gi")},
							}
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								ReservationLockedToMax: ptr.To(true),
							}
						},
						expectAllowed: true,
					},
				),
				Entry("lock=true + limits.memory > spec.memory → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("8Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{Memory: q("16Gi")},
							}
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								ReservationLockedToMax: ptr.To(true),
							}
						},
						expectAllowed: true,
					},
				),
				Entry("lock=true + limits.memory = -1 (unlimited) → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("16Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{Memory: q("-1")},
							}
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								ReservationLockedToMax: ptr.To(true),
							}
						},
						expectAllowed: true,
					},
				),
				Entry("lock=true + limits.memory nil + spec.memory set → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("16Gi")
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								ReservationLockedToMax: ptr.To(true),
							}
						},
						expectAllowed: true,
					},
				),
				Entry("lock=true + limits set + spec.memory nil → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Limits: &vmopv1.VirtualMachineResourceQuantity{Memory: q("8Gi")},
							}
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								ReservationLockedToMax: ptr.To(true),
							}
						},
						expectAllowed: true,
					},
				),
			)
		})

		// ------------------------------------------------------------------ //
		// vNUMA topology validation
		// ------------------------------------------------------------------ //

		Context("vNUMA topology validation", func() {
			DescribeTable("vnumaNodeCount constraints",
				doTest,
				Entry("vnumaNodeCount set without coresPerSocket → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								Topology: &vmopv1.VirtualMachineCPUTopologySpec{
									VNUMANodeCount: ptr.To(int32(4)),
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpuAdvanced.topology.vnumaNodeCount: Invalid value", "requires coresPerSocket to be set to an explicit (non-zero) value"),
					},
				),
				Entry("vnumaNodeCount set with coresPerSocket=0 (auto) → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								Topology: &vmopv1.VirtualMachineCPUTopologySpec{
									CoresPerSocket: ptr.To(int32(0)),
									VNUMANodeCount: ptr.To(int32(4)),
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpuAdvanced.topology.vnumaNodeCount: Invalid value", "requires coresPerSocket to be set to an explicit (non-zero) value"),
					},
				),
				Entry("vnumaNodeCount=0 (auto sentinel) with coresPerSocket=0 (auto) → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								Topology: &vmopv1.VirtualMachineCPUTopologySpec{
									CoresPerSocket: ptr.To(int32(0)),
									VNUMANodeCount: ptr.To(int32(0)),
								},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("spec.cpu % vnumaNodeCount != 0 → rejected (uneven division)",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.CPU = q("7")
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								Topology: &vmopv1.VirtualMachineCPUTopologySpec{
									CoresPerSocket: ptr.To(int32(1)),
									VNUMANodeCount: ptr.To(int32(2)),
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpuAdvanced.topology.vnumaNodeCount: Invalid value", "spec.cpu must be evenly divisible by vnumaNodeCount"),
					},
				),
				Entry("coresPerNumaNode neither multiple nor divisor of coresPerSocket → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							// spec.cpu=8, vnumaNodeCount=4 → coresPerNode=2; coresPerSocket=3: 2%3!=0 and 3%2!=0
							ctx.vm.Spec.CPU = q("8")
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								Topology: &vmopv1.VirtualMachineCPUTopologySpec{
									CoresPerSocket: ptr.To(int32(3)),
									VNUMANodeCount: ptr.To(int32(4)),
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpuAdvanced.topology.vnumaNodeCount: Invalid value", "derived coresPerNumaNode must be a multiple or divisor of coresPerSocket"),
					},
				),
				Entry("coresPerNumaNode is a divisor of coresPerSocket → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							// spec.cpu=8, vnumaNodeCount=4 → coresPerNode=2; coresPerSocket=4: 4%2==0
							ctx.vm.Spec.CPU = q("8")
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								Topology: &vmopv1.VirtualMachineCPUTopologySpec{
									CoresPerSocket: ptr.To(int32(4)),
									VNUMANodeCount: ptr.To(int32(4)),
								},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("coresPerNumaNode is a multiple of coresPerSocket → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							// spec.cpu=8, vnumaNodeCount=2 → coresPerNode=4; coresPerSocket=2: 4%2==0
							ctx.vm.Spec.CPU = q("8")
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								Topology: &vmopv1.VirtualMachineCPUTopologySpec{
									CoresPerSocket: ptr.To(int32(2)),
									VNUMANodeCount: ptr.To(int32(2)),
								},
							}
						},
						expectAllowed: true,
					},
				),
			)

		})

		// ------------------------------------------------------------------ //
		// Classless VM
		// ------------------------------------------------------------------ //

		Context("classless VM", func() {
			It("spec.resources = nil → passes without size check", func() {
				doTest(testParams{
					setup:         func(ctx *unitValidatingWebhookContext) { ctx.vm.Spec.Resources = nil },
					expectAllowed: true,
				})
			})
		})

		// ------------------------------------------------------------------ //
		// UPTv2 memory reservation cross-field validation
		// ------------------------------------------------------------------ //

		Context("UPTv2Enabled requires full memory reservation", func() {
			DescribeTable("uptv2Enabled + memory reservation",
				doTest,
				Entry("uptv2Enabled=true without any memory reservation → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
										VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
											UPTv2Enabled: ptr.To(true),
										},
									},
								},
							}
						},
						expectAllowed: false,
						validate: doValidateWithMsg(
							`spec.network.interfaces[0].vmxnet3.uptv2Enabled: Invalid value: true: ` +
								`requires full guest memory reservation`),
					},
				),
				Entry("uptv2Enabled=true with memoryAdvanced.reservationLockedToMax=true → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								ReservationLockedToMax: ptr.To(true),
							}
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
										VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
											UPTv2Enabled: ptr.To(true),
										},
									},
								},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("uptv2Enabled=true with requests.memory == spec.memory → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Memory = q("4Gi")
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("4Gi")},
							}
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
										VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
											UPTv2Enabled: ptr.To(true),
										},
									},
								},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("uptv2Enabled=false without memory reservation → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
										VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
											UPTv2Enabled: ptr.To(false),
										},
									},
								},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("uptv2Enabled=true on second interface without reservation → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{Name: "eth0", Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3},
									{
										Name: "eth1",
										Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
										VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
											UPTv2Enabled: ptr.To(true),
										},
									},
								},
							}
						},
						expectAllowed: false,
						validate: doValidateWithMsg(
							`spec.network.interfaces[1].vmxnet3.uptv2Enabled: Invalid value: true: ` +
								`requires full guest memory reservation`),
					},
				),
			)
		})

		// ------------------------------------------------------------------ //
		// Freeze guard
		// ------------------------------------------------------------------ //

		Context("freeze guard — compute fields immutable until schema upgrade completes", func() {
			// markNotUpgraded simulates a VM that has not yet been schema-upgraded
			// by clearing the upgrade annotations that bypassUpgradeCheck set.
			markNotUpgraded := func(ctx *unitValidatingWebhookContext) {
				ctx.IsPrivilegedAccount = false
				ctx.vm.Annotations = map[string]string{}
				ctx.oldVM.Annotations = map[string]string{}
			}

			DescribeTable("changes to compute fields are rejected during upgrade window",
				doTest,
				Entry("spec.cpu changed → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							markNotUpgraded(ctx)
							ctx.oldVM.Spec.CPU = nil
							ctx.vm.Spec.CPU = q("4")
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpu: Forbidden: modifying this VM is not allowed until it is upgraded"),
					},
				),
				Entry("spec.memory changed → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							markNotUpgraded(ctx)
							ctx.oldVM.Spec.Memory = nil
							ctx.vm.Spec.Memory = q("4Gi")
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.memory: Forbidden: modifying this VM is not allowed until it is upgraded"),
					},
				),
				Entry("spec.resources changed → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							markNotUpgraded(ctx)
							ctx.oldVM.Spec.Resources = nil
							ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
								Requests: &vmopv1.VirtualMachineResourceQuantity{
									Memory: q("4Gi"),
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.resources: Forbidden: modifying this VM is not allowed until it is upgraded"),
					},
				),
				Entry("spec.cpuAdvanced changed → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							markNotUpgraded(ctx)
							ctx.oldVM.Spec.CPUAdvanced = nil
							ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
								HotAddEnabled: ptr.To(true),
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.cpuAdvanced: Forbidden: modifying this VM is not allowed until it is upgraded"),
					},
				),
				Entry("spec.memoryAdvanced changed → rejected",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							markNotUpgraded(ctx)
							ctx.oldVM.Spec.MemoryAdvanced = nil
							ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
								HotAddEnabled: ptr.To(true),
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.memoryAdvanced: Forbidden: modifying this VM is not allowed until it is upgraded"),
					},
				),
				Entry("compute fields unchanged during upgrade window → accepted",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							markNotUpgraded(ctx)
							ctx.vm.Spec.Resources = nil
							ctx.oldVM.Spec.Resources = nil
							ctx.vm.Spec.CPUAdvanced = nil
							ctx.oldVM.Spec.CPUAdvanced = nil
							ctx.vm.Spec.MemoryAdvanced = nil
							ctx.oldVM.Spec.MemoryAdvanced = nil
						},
						expectAllowed: true,
					},
				),
			)
		})

		// ------------------------------------------------------------------ //
		// Comprehensive acceptance
		// ------------------------------------------------------------------ //

		Context("comprehensive acceptance — full valid compute spec", func() {
			It("accepts all compute fields set to valid values", func() {
				doTest(testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// spec.cpu=16 / spec.memory=32Gi
						// requests < size, requests < limits, limits > requests
						// spec.memory (32Gi) > limits.memory (16Gi) — independent fields
						ctx.vm.Spec.CPU = q("16")
						ctx.vm.Spec.Memory = q("32Gi")
						ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
							Requests: &vmopv1.VirtualMachineResourceQuantity{
								CPUFrequency: f("4000MHz"),
								Memory:       q("8Gi"),
							},
							Limits: &vmopv1.VirtualMachineResourceQuantity{
								CPUFrequency: f("8000MHz"),
								Memory:       q("16Gi"),
							},
						}
						// coresPerSocket=4, vnumaNodeCount=4: coresPerNumaNode = 16/4 = 4, 4%4==0 → valid
						ctx.vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
							LatencySensitivity: ptr.To(vmopv1.VirtualMachineLatencySensitivityNormal),
							Topology: &vmopv1.VirtualMachineCPUTopologySpec{
								CoresPerSocket: ptr.To(int32(4)),
								VNUMANodeCount: ptr.To(int32(4)),
							},
							HotAddEnabled:                       ptr.To(true),
							IOMMUEnabled:                        ptr.To(true),
							NestedHardwareVirtualizationEnabled: ptr.To(true),
							PerformanceCountersEnabled:          ptr.To(true),
						}
						ctx.vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
							HotAddEnabled: ptr.To(true),
						}
					},
					expectAllowed: true,
				})
			})
		})
	},
)
