// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

// unitTestsValidateClassDefaults checks that the validator accepts a new VM
// carrying the values the mutator takes from a class.
func unitTestsValidateClassDefaults() {
	var ctx *unitValidatingWebhookContext

	quantity := func(s string) *vmopv1.ResourceQuantityRange {
		return &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse(s))}
	}
	boolean := func(v bool) *vmopv1.BoolPolicy {
		return &vmopv1.BoolPolicy{Default: &v}
	}
	integer := func(v int32) *vmopv1.IntRange {
		return &vmopv1.IntRange{Default: &v}
	}
	frequency := func(mhz int64) *vmopv1.CPUFrequencyRange {
		return &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.NewCPUFrequencyMHz(mhz))}
	}

	BeforeEach(func() {
		ctx = newUnitTestContextForValidatingWebhook(false)
		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.Features.VMServiceClasslessVM = true
		})
	})

	It("accepts a VM filled from a class that sets every default", func() {
		class := &vmopv1.VirtualMachineClassSpec{
			CPU:    integer(4),
			Memory: quantity("8Gi"),
			Resources: vmopv1.VirtualMachineClassResources{
				Requests: vmopv1.VirtualMachineClassResourcePolicy{
					CPUFrequency: frequency(1000),
					Memory:       quantity("8Gi"),
				},
				Limits: vmopv1.VirtualMachineClassResourcePolicy{
					CPUFrequency: frequency(2000),
					Memory:       quantity("8Gi"),
				},
			},
			MemoryAdvanced: &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
				HotAddEnabled: boolean(false),
			},
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				HotAddEnabled:                       boolean(false),
				IOMMUEnabled:                        boolean(false),
				NestedHardwareVirtualizationEnabled: boolean(false),
				PerformanceCountersEnabled:          boolean(false),
				Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
					CoresPerSocket: integer(2),
					VNUMANodeCount: integer(2),
				},
			},
			Advanced: &vmopv1.VirtualMachineClassAdvancedPolicy{
				PreferHTEnabled:               boolean(true),
				ChangeBlockTracking:           &vmopv1.ChangeBlockTrackingPolicy{Default: ptr.To(true)},
				BootDiskCapacity:              &vmopv1.BootDiskCapacityPolicy{Default: ptr.To(resource.MustParse("40Gi"))},
				DefaultVolumeProvisioningMode: &vmopv1.VolumeProvisioningModePolicy{Default: vmopv1.VolumeProvisioningModeThin},
				PNUMANodeAffinity:             &vmopv1.Int32ListPolicy{Default: &[]int32{0}},
				ExtraConfig: &vmopv1.ExtraConfigListPolicy{
					Default: []vmopv1common.KeyValuePair{{Key: "my.key", Value: "1"}},
				},
			},
		}
		class.Hardware.Version = integer(21)

		ctx.vm.Spec.CPU = nil
		ctx.vm.Spec.Memory = nil
		ctx.vm.Spec.Resources = nil
		ctx.vm.Spec.MemoryAdvanced = nil
		ctx.vm.Spec.CPUAdvanced = nil
		ctx.vm.Spec.Advanced = nil
		ctx.vm.Spec.MinHardwareVersion = 0
		vmopv1util.ApplyClassDefaults(ctx.vm, class)

		var err error
		ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
		Expect(err).ToNot(HaveOccurred())

		response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
		Expect(response.Allowed).To(BeTrue(), "%v", response.Result)
	})
}
