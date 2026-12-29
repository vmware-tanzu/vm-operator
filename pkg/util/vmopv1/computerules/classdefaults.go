// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package computerules

import (
	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// NewVMFromClassDefaults returns the VM a user gets by naming the class and
// overriding nothing, limited to the fields the compute rules in this package
// read: memory size, the CPU and memory requests and limits, the memory reservation lock,
// and the vGPU, Dynamic DirectPath I/O and SR-IOV devices. A field the class
// leaves without a default stays unset, because the VM's author must set it.
//
// It only mirrors class defaults. Defaults that come from elsewhere, such as the
// image or the zone, are inputs the class cannot see and are left out.
//
// TODO(vmop-4331): once the VM mutation webhook fills every class default,
// build the VM with that defaulting code so the two cannot diverge.
func NewVMFromClassDefaults(class *vmopv1.VirtualMachineClass) *vmopv1.VirtualMachine {
	spec := &class.Spec
	vm := &vmopv1.VirtualMachine{}
	vm.Name = class.Name
	vm.Namespace = class.Namespace

	vm.Spec.Memory = vmopv1.ClassResourceDefaultOrNil(spec.Memory)

	vm.Spec.Resources = resourcesOf(
		vmopv1.ClassResourceDefaultOrNil(spec.Resources.Requests.Memory),
		cpuFrequencyDefault(spec.Resources.Requests.CPUFrequency),
		vmopv1.ClassResourceDefaultOrNil(spec.Resources.Limits.Memory),
		cpuFrequencyDefault(spec.Resources.Limits.CPUFrequency))

	if spec.MemoryAdvanced != nil {
		if lock := vmopv1.ClassBoolDefault(spec.MemoryAdvanced.ReservationLockedToMax); lock != nil {
			vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
				ReservationLockedToMax: lock,
			}
		}
	}

	if p := spec.Hardware.VGPUs; p != nil {
		for _, d := range p.Default {
			vm.Spec.Hardware = hardwareOf(vm)
			vm.Spec.Hardware.VGPUs = append(vm.Spec.Hardware.VGPUs,
				vmopv1.VirtualMachineVGPUDevice{Name: d.Name, ProfileName: d.ProfileName})
		}
	}
	if p := spec.Hardware.DynamicDirectPathIODevices; p != nil {
		for _, d := range p.Default {
			vm.Spec.Hardware = hardwareOf(vm)
			vm.Spec.Hardware.DynamicDirectPathIODevices = append(
				vm.Spec.Hardware.DynamicDirectPathIODevices,
				vmopv1.VirtualMachineDynamicDirectPathIODevice{Name: d.Name})
		}
	}

	if p := spec.Network.Interfaces; p != nil {
		for _, t := range p.Default {
			if vm.Spec.Network == nil {
				vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
			}
			vm.Spec.Network.Interfaces = append(vm.Spec.Network.Interfaces,
				vmopv1.VirtualMachineNetworkInterfaceSpec{
					VirtualMachineNetworkInterfaceTemplate: t,
				})
		}
	}

	return vm
}

func hardwareOf(vm *vmopv1.VirtualMachine) *vmopv1.VirtualMachineHardwareSpec {
	if vm.Spec.Hardware == nil {
		vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
	}
	return vm.Spec.Hardware
}

func cpuFrequencyDefault(r *vmopv1.CPUFrequencyRange) *vmopv1.CPUFrequency {
	if r == nil || r.Default == nil {
		return nil
	}
	v := *r.Default
	return &v
}

// resourcesOf returns the VM resources for the given request and limit
// defaults, or nil when the class supplies none.
func resourcesOf(
	reqMem *resource.Quantity, reqCPU *vmopv1.CPUFrequency,
	limMem *resource.Quantity, limCPU *vmopv1.CPUFrequency) *vmopv1.VirtualMachineResourcesSpec {

	var res vmopv1.VirtualMachineResourcesSpec
	if reqMem != nil || reqCPU != nil {
		res.Requests = &vmopv1.VirtualMachineResourceQuantity{Memory: reqMem, CPUFrequency: reqCPU}
	}
	if limMem != nil || limCPU != nil {
		res.Limits = &vmopv1.VirtualMachineResourceQuantity{Memory: limMem, CPUFrequency: limCPU}
	}
	if res.Requests == nil && res.Limits == nil {
		return nil
	}
	return &res
}
