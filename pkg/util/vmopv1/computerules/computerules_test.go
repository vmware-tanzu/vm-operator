// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package computerules_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation/field"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1/computerules"
)

func q(s string) *resource.Quantity {
	v := resource.MustParse(s)
	return &v
}

func freq(s string) *vmopv1.CPUFrequency {
	v := vmopv1.CPUFrequency(s)
	return &v
}

var specPath = field.NewPath("spec")

var _ = Describe("ReservationLockedToMax",
	Label(testlabels.API, testlabels.Validation), func() {
		var vm *vmopv1.VirtualMachine

		BeforeEach(func() {
			vm = &vmopv1.VirtualMachine{}
			vm.Spec.Memory = q("4Gi")
			vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
				ReservationLockedToMax: ptr.To(true),
			}
		})

		It("accepts the lock with no request", func() {
			Expect(computerules.ReservationLockedToMax(specPath, vm)).To(BeEmpty())
		})
		It("ignores a request when the lock is off", func() {
			vm.Spec.MemoryAdvanced.ReservationLockedToMax = ptr.To(false)
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("2Gi")},
			}
			Expect(computerules.ReservationLockedToMax(specPath, vm)).To(BeEmpty())
		})
		It("rejects a memory request with the lock", func() {
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("4Gi")},
			}
			errs := computerules.ReservationLockedToMax(specPath, vm)
			Expect(errs).To(HaveLen(1))
			Expect(errs[0].Field).To(Equal("spec.resources.requests.memory"))
		})
		It("rejects a limit below the size with the lock", func() {
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Limits: &vmopv1.VirtualMachineResourceQuantity{Memory: q("2Gi")},
			}
			errs := computerules.ReservationLockedToMax(specPath, vm)
			Expect(errs).To(HaveLen(1))
			Expect(errs[0].Field).To(Equal("spec.resources.limits.memory"))
		})
		It("accepts the unlimited sentinel as a limit", func() {
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Limits: &vmopv1.VirtualMachineResourceQuantity{Memory: q("-1")},
			}
			Expect(computerules.ReservationLockedToMax(specPath, vm)).To(BeEmpty())
		})
	})

var _ = Describe("RequestBounds",
	Label(testlabels.API, testlabels.Validation), func() {
		var vm *vmopv1.VirtualMachine

		BeforeEach(func() {
			vm = &vmopv1.VirtualMachine{}
			vm.Spec.Memory = q("4Gi")
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("2Gi"), CPUFrequency: freq("1GHz")},
				Limits:   &vmopv1.VirtualMachineResourceQuantity{Memory: q("4Gi"), CPUFrequency: freq("2GHz")},
			}
		})

		It("accepts requests within the limits and the size", func() {
			Expect(computerules.RequestBounds(specPath, vm)).To(BeEmpty())
		})
		It("accepts a VM with no resources", func() {
			vm.Spec.Resources = nil
			Expect(computerules.RequestBounds(specPath, vm)).To(BeEmpty())
		})
		It("rejects a memory request above the size", func() {
			vm.Spec.Memory = q("1Gi")
			vm.Spec.Resources.Limits = nil
			Expect(computerules.RequestBounds(specPath, vm)).To(HaveLen(1))
		})
		It("rejects a memory request above the limit", func() {
			vm.Spec.Resources.Limits.Memory = q("1Gi")
			Expect(computerules.RequestBounds(specPath, vm)).To(HaveLen(1))
		})
		It("does not compare with an unlimited limit", func() {
			vm.Spec.Resources.Limits.Memory = q("-1")
			Expect(computerules.RequestBounds(specPath, vm)).To(BeEmpty())
		})
		It("rejects a CPU request above the limit", func() {
			vm.Spec.Resources.Requests.CPUFrequency = freq("3GHz")
			Expect(computerules.RequestBounds(specPath, vm)).To(HaveLen(1))
		})
	})

var _ = Describe("DeviceMemoryReservation",
	Label(testlabels.API, testlabels.Validation), func() {
		var vm *vmopv1.VirtualMachine

		BeforeEach(func() {
			vm = &vmopv1.VirtualMachine{}
			vm.Spec.Memory = q("4Gi")
		})

		withVGPU := func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				VGPUs: []vmopv1.VirtualMachineVGPUDevice{{Name: "g", ProfileName: "p"}},
			}
		}

		It("accepts a VM with no device and no reservation", func() {
			Expect(computerules.DeviceMemoryReservation(specPath, vm)).To(BeEmpty())
		})

		DescribeTable("a device without full reservation",
			func(set func()) {
				set()
				errs := computerules.DeviceMemoryReservation(specPath, vm)
				Expect(errs).To(HaveLen(1))
				Expect(errs[0].Field).To(Equal("spec.memoryAdvanced.reservationLockedToMax"))
				Expect(errs[0].Detail).To(ContainSubstring("spec.resources.requests.memory"))
			},
			Entry("a vGPU", withVGPU),
			Entry("a DirectPath I/O device", func() {
				vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
					DynamicDirectPathIODevices: []vmopv1.VirtualMachineDynamicDirectPathIODevice{{Name: "d"}},
				}
			}),
			Entry("an SR-IOV interface", func() {
				vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
					Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{{
						Name: "eth0",
						VirtualMachineNetworkInterfaceTemplate: vmopv1.VirtualMachineNetworkInterfaceTemplate{
							Type: vmopv1.VirtualMachineNetworkInterfaceTypeSRIOV,
						},
					}},
				}
			}),
			Entry("a vGPU with a partial reservation", func() {
				withVGPU()
				vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
					Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("2Gi")},
				}
			}),
			Entry("a vGPU with the lock explicitly false", func() {
				withVGPU()
				vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
					ReservationLockedToMax: ptr.To(false),
				}
			}),
		)

		It("accepts a device with the lock", func() {
			withVGPU()
			vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
				ReservationLockedToMax: ptr.To(true),
			}
			Expect(computerules.DeviceMemoryReservation(specPath, vm)).To(BeEmpty())
		})
		It("accepts a device with the request equal to the size", func() {
			withVGPU()
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: q("4Gi")},
			}
			Expect(computerules.DeviceMemoryReservation(specPath, vm)).To(BeEmpty())
		})
	})

var _ = Describe("NewVMFromClassDefaults",
	Label(testlabels.API, testlabels.Validation), func() {
		It("takes the class defaults and leaves a field without a default unset", func() {
			class := &vmopv1.VirtualMachineClass{}
			class.Name, class.Namespace = "c", "ns"
			class.Spec.Memory = &vmopv1.ResourceQuantityRange{Default: q("8Gi")}
			class.Spec.CPU = &vmopv1.ResourceQuantityRange{} // listed with no default
			class.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{Default: q("8Gi")}
			class.Spec.Resources.Limits.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: freq("2GHz")}
			class.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
				ReservationLockedToMax: &vmopv1.BoolPolicy{Default: ptr.To(false)},
			}
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "g", ProfileName: "p"}},
			}

			vm := computerules.NewVMFromClassDefaults(class)

			Expect(vm.Spec.Memory.Cmp(*q("8Gi"))).To(BeZero())
			Expect(vm.Spec.CPU).To(BeNil())
			Expect(vm.Spec.Resources.Requests.Memory.Cmp(*q("8Gi"))).To(BeZero())
			Expect(vm.Spec.Resources.Requests.CPUFrequency).To(BeNil())
			Expect(*vm.Spec.Resources.Limits.CPUFrequency).To(Equal(vmopv1.CPUFrequency("2GHz")))
			Expect(*vm.Spec.MemoryAdvanced.ReservationLockedToMax).To(BeFalse())
			Expect(vm.Spec.Hardware.VGPUs).To(HaveLen(1))
			Expect(vm.Spec.Hardware.VGPUs[0].ProfileName).To(Equal("p"))
		})
		It("does not take a device that is only allowed", func() {
			class := &vmopv1.VirtualMachineClass{}
			allowed := []vmopv1.VGPUDeviceAllowed{{ProfileName: ptr.To("p")}}
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{Allowed: &allowed}
			Expect(computerules.HasMemoryLockDevice(computerules.NewVMFromClassDefaults(class))).To(BeFalse())
		})
		It("returns an empty VM for an empty class", func() {
			vm := computerules.NewVMFromClassDefaults(&vmopv1.VirtualMachineClass{})
			Expect(vm.Spec.Memory).To(BeNil())
			Expect(vm.Spec.Resources).To(BeNil())
			Expect(vm.Spec.Hardware).To(BeNil())
		})
	})
