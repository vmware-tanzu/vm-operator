// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmopv1_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

func quantity(s string) *resource.Quantity {
	return ptr.To(resource.MustParse(s))
}

func quantityDefault(s string) *vmopv1.ResourceQuantityRange {
	return &vmopv1.ResourceQuantityRange{Default: quantity(s)}
}

func boolDefault(v bool) *vmopv1.BoolPolicy {
	return &vmopv1.BoolPolicy{Default: &v}
}

func intDefault(v int32) *vmopv1.IntRange {
	return &vmopv1.IntRange{Default: &v}
}

func mhzDefault(mhz int64) *vmopv1.CPUFrequencyRange {
	return &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.NewCPUFrequencyMHz(mhz))}
}

var _ = Describe("ApplyClassDefaults", func() {
	var (
		vm    *vmopv1.VirtualMachine
		class *vmopv1.VirtualMachineClassSpec
	)

	BeforeEach(func() {
		vm = &vmopv1.VirtualMachine{}
		class = &vmopv1.VirtualMachineClassSpec{}
	})

	JustBeforeEach(func() {
		vmopv1util.ApplyClassDefaults(vm, class)
	})

	When("the class has no defaults", func() {
		BeforeEach(func() {
			class.CPU = &vmopv1.IntRange{Max: ptr.To[int32](8)}
			class.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{}
			class.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{}
			class.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{}
		})
		It("leaves the VM spec unchanged", func() {
			Expect(vm.Spec).To(Equal(vmopv1.VirtualMachineSpec{}))
		})
	})

	When("the class has a default for every field", func() {
		BeforeEach(func() {
			class.CPU = intDefault(4)
			class.Memory = quantityDefault("8Gi")
			class.Hardware.Version = intDefault(21)
			class.Resources.Requests = vmopv1.VirtualMachineClassResourcePolicy{
				CPUFrequency: mhzDefault(1000),
				Memory:       quantityDefault("2Gi"),
			}
			class.Resources.Limits = vmopv1.VirtualMachineClassResourcePolicy{
				CPUFrequency: mhzDefault(2000),
				Memory:       quantityDefault("8Gi"),
			}
			class.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
				HotAddEnabled: boolDefault(true),
			}
			class.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				HotAddEnabled:                       boolDefault(true),
				IOMMUEnabled:                        boolDefault(true),
				NestedHardwareVirtualizationEnabled: boolDefault(false),
				PerformanceCountersEnabled:          boolDefault(true),
				Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
					CoresPerSocket: intDefault(2),
					VNUMANodeCount: intDefault(2),
				},
			}
			class.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				PreferHTEnabled:               boolDefault(true),
				ChangeBlockTracking:           &vmopv1.ChangeBlockTrackingPolicy{Default: ptr.To(true)},
				BootDiskCapacity:              &vmopv1.BootDiskCapacityPolicy{Default: quantity("40Gi")},
				DefaultVolumeProvisioningMode: &vmopv1.VolumeProvisioningModePolicy{Default: vmopv1.VolumeProvisioningModeThin},
				PNUMANodeAffinity:             &vmopv1.Int32ListPolicy{Default: &[]int32{0}},
				ExtraConfig: &vmopv1.ExtraConfigListPolicy{Default: []vmopv1common.KeyValuePair{
					{Key: "my.key", Value: "1"},
					{Key: "numa.nodeAffinity", Value: "0"},
					{Key: "ethernet0.ctxPerDev", Value: "1"},
					{Key: "vmservice.reserved", Value: "1"},
				}},
			}
		})

		It("writes them", func() {
			Expect(vm.Spec.CPU).To(Equal(ptr.To[int32](4)))
			Expect(vm.Spec.Memory.String()).To(Equal("8Gi"))
			Expect(vm.Spec.MinHardwareVersion).To(Equal(int32(21)))
			Expect(vm.Spec.Resources.Requests.Memory.String()).To(Equal("2Gi"))
			Expect(vm.Spec.Resources.Limits.Memory.String()).To(Equal("8Gi"))
			Expect(vm.Spec.Resources.Requests.CPUFrequency).To(Equal(ptr.To(vmopv1.NewCPUFrequencyMHz(1000))))
			Expect(vm.Spec.Resources.Limits.CPUFrequency).To(Equal(ptr.To(vmopv1.NewCPUFrequencyMHz(2000))))
			Expect(vm.Spec.MemoryAdvanced.HotAddEnabled).To(Equal(ptr.To(true)))
			Expect(vm.Spec.CPUAdvanced.HotAddEnabled).To(Equal(ptr.To(true)))
			Expect(vm.Spec.CPUAdvanced.IOMMUEnabled).To(Equal(ptr.To(true)))
			Expect(vm.Spec.CPUAdvanced.NestedHardwareVirtualizationEnabled).To(Equal(ptr.To(false)))
			Expect(vm.Spec.CPUAdvanced.PerformanceCountersEnabled).To(Equal(ptr.To(true)))
			Expect(vm.Spec.CPUAdvanced.Topology.CoresPerSocket).To(Equal(ptr.To[int32](2)))
			Expect(vm.Spec.CPUAdvanced.Topology.VNUMANodeCount).To(Equal(ptr.To[int32](2)))
			Expect(vm.Spec.Advanced.PreferHTEnabled).To(Equal(ptr.To(true)))
			Expect(vm.Spec.Advanced.ChangeBlockTracking).To(Equal(ptr.To(true)))
			Expect(vm.Spec.Advanced.BootDiskCapacity.String()).To(Equal("40Gi"))
			Expect(vm.Spec.Advanced.DefaultVolumeProvisioningMode).To(Equal(vmopv1.VolumeProvisioningModeThin))
			Expect(vm.Spec.Advanced.PNUMANodeAffinity).To(Equal([]int32{0}))
			Expect(vm.Spec.Advanced.ExtraConfig).To(Equal(
				[]vmopv1common.KeyValuePair{{Key: "my.key", Value: "1"}}))
			Expect(vm.Spec.BootOptions).To(BeNil())
		})

		When("the VM already sets the fields", func() {
			var before *vmopv1.VirtualMachine

			BeforeEach(func() {
				vmopv1util.ApplyClassDefaults(vm, class)
				vm.Spec.CPU = ptr.To[int32](8)
				vm.Spec.Advanced.PreferHTEnabled = ptr.To(false)
				vm.Spec.Advanced.ExtraConfig = []vmopv1common.KeyValuePair{}
				before = vm.DeepCopy()
			})

			It("keeps them", func() {
				Expect(vm).To(Equal(before))
			})
		})
	})

	Context("defaults that would make the VM invalid", func() {
		BeforeEach(func() {
			vm.Spec.CPU = ptr.To[int32](3)
			vm.Spec.Memory = quantity("4Gi")
		})

		When("the class locks memory and the VM requests memory", func() {
			BeforeEach(func() {
				class.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
					ReservationLockedToMax: boolDefault(true),
				}
				vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
					Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: quantity("1Gi")},
				}
			})
			It("does not add the lock", func() {
				Expect(vm.Spec.MemoryAdvanced).To(BeNil())
			})
		})

		When("the class locks memory and also has a memory request", func() {
			BeforeEach(func() {
				class.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
					ReservationLockedToMax: boolDefault(true),
				}
				class.Resources.Requests.Memory = quantityDefault("1Gi")
			})
			It("adds the lock and no request", func() {
				Expect(vm.Spec.MemoryAdvanced.ReservationLockedToMax).To(Equal(ptr.To(true)))
				Expect(vm.Spec.Resources).To(BeNil())
			})
		})

		When("the class requests and limits are outside the VM's values", func() {
			BeforeEach(func() {
				class.Resources.Requests.Memory = quantityDefault("8Gi")
				class.Resources.Requests.CPUFrequency = mhzDefault(3000)
				class.Resources.Limits.CPUFrequency = mhzDefault(500)
				vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
					Requests: &vmopv1.VirtualMachineResourceQuantity{
						CPUFrequency: ptr.To(vmopv1.NewCPUFrequencyMHz(1000)),
					},
					Limits: &vmopv1.VirtualMachineResourceQuantity{
						CPUFrequency: ptr.To(vmopv1.NewCPUFrequencyMHz(2000)),
					},
				}
			})
			It("skips the memory request above the VM's size", func() {
				Expect(vm.Spec.Resources.Requests.Memory).To(BeNil())
			})
		})

		When("the CPU count does not divide by the class cores per socket", func() {
			BeforeEach(func() {
				class.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
					Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
						CoresPerSocket: intDefault(2),
						VNUMANodeCount: intDefault(3),
					},
				}
			})
			It("skips the topology", func() {
				Expect(vm.Spec.CPUAdvanced).To(BeNil())
			})
		})

		When("the VM uses BIOS and the class enables vIOMMU", func() {
			BeforeEach(func() {
				class.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
					IOMMUEnabled: boolDefault(true),
				}
				vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
					Firmware: vmopv1.VirtualMachineBootOptionsFirmwareTypeBIOS,
				}
			})
			It("skips vIOMMU", func() {
				Expect(vm.Spec.CPUAdvanced).To(BeNil())
			})
		})

		DescribeTableSubtree("high latency sensitivity",
			func(request *vmopv1.CPUFrequencyRange, lock bool, expected bool) {
				BeforeEach(func() {
					class.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
						LatencySensitivity: &vmopv1.EnumPolicy{Default: ptr.To("High")},
					}
					class.Resources.Requests.CPUFrequency = request
					class.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
						ReservationLockedToMax: boolDefault(lock),
					}
				})
				It("applies only with full reservations", func() {
					applied := vm.Spec.CPUAdvanced != nil && vm.Spec.CPUAdvanced.LatencySensitivity != nil
					Expect(applied).To(Equal(expected))
				})
			},
			Entry("no CPU reservation", nil, true, false),
			Entry("no memory reservation", mhzDefault(1000), false, false),
			Entry("both", mhzDefault(1000), true, true),
		)

		When("the class hardware version is below the VM schema's minimum", func() {
			BeforeEach(func() {
				class.Hardware.Version = intDefault(11)
			})
			It("skips it", func() {
				Expect(vm.Spec.MinHardwareVersion).To(BeZero())
			})
		})
	})
})

var _ = Describe("ApplyClassDeferredDefaults", func() {
	var (
		vm    *vmopv1.VirtualMachine
		class *vmopv1.VirtualMachineClassSpec
	)

	BeforeEach(func() {
		vm = &vmopv1.VirtualMachine{}
		class = &vmopv1.VirtualMachineClassSpec{
			ReservedProfileName: &vmopv1.EnumPolicy{Default: ptr.To("gold")},
		}
		class.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
			Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "grid_a100-4c"}},
		}
		class.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
			Default: []vmopv1.DynamicDirectPathIODevice{{Name: "nic0", VendorID: 1, DeviceID: 2}},
		}
	})

	JustBeforeEach(func() {
		vmopv1util.ApplyClassDeferredDefaults(vm, class)
	})

	It("fills the devices and the reserved profile", func() {
		Expect(vm.Spec.Hardware.VGPUs).To(Equal([]vmopv1.VirtualMachineVGPUDevice{
			{Name: "gpu0", ProfileName: "grid_a100-4c"},
		}))
		Expect(vm.Spec.Hardware.DynamicDirectPathIODevices).To(Equal(
			[]vmopv1.VirtualMachineDynamicDirectPathIODevice{
				{Name: "nic0", VendorID: ptr.To[int64](1), DeviceID: ptr.To[int64](2)},
			}))
		Expect(vm.Spec.ReservedProfileName).To(Equal(ptr.To("gold")))
	})

	When("the VM sets an empty list and no profile", func() {
		BeforeEach(func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				VGPUs: []vmopv1.VirtualMachineVGPUDevice{},
			}
			vm.Spec.ReservedProfileName = ptr.To("")
		})
		It("keeps them", func() {
			Expect(vm.Spec.Hardware.VGPUs).To(BeEmpty())
			Expect(vm.Spec.ReservedProfileName).To(Equal(ptr.To("")))
		})
	})
})
