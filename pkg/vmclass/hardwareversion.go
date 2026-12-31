// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass

import (
	vimtypes "github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

// EffectiveHardwareVersion returns the hardware version a VM has or will
// get, whose options bound the VM in Check. spec.minHardwareVersion is only
// a minimum, so it is not used alone. 0 means unknown.
//
//   - An existing VM has status.hardwareVersion. A higher
//     spec.minHardwareVersion upgrades it at the next power-off, so the
//     larger of the two is returned.
//   - At create, as DetermineHardwareVersion does: the larger of
//     spec.minHardwareVersion and the class's hardware.version.default when
//     the class sets one. Otherwise the larger of spec.minHardwareVersion
//     and a device floor, raised to imageVersion: vmx-17 for a vGPU or
//     DirectPath I/O device, else vmx-15 for a PVC. When that is 0, vSphere
//     uses the cluster default, the smallest defaultHardwareVersion of the
//     zone's clusters.
//
// A vTPM in the class's raw configSpec also raises the version to vmx-14 at
// create. It is not read here; a class that adds one is expected to set a
// version.
func EffectiveHardwareVersion(
	vm *vmopv1.VirtualMachine,
	class *vmopv1.VirtualMachineClassSpec,
	imageVersion int32,
	cts []vimv1.ConfigTarget) int32 {

	minVersion := vm.Spec.MinHardwareVersion
	if hv := vm.Status.HardwareVersion; hv > 0 {
		return max(hv, minVersion)
	}

	var classVersion int32
	if class != nil && class.Hardware.Version != nil && class.Hardware.Version.Default != nil {
		classVersion = *class.Hardware.Version.Default
	}

	// A vTPM in the class's raw configSpec is not read, so vtpm is false.
	v := vmopv1util.ResolveHardwareVersion(
		vimtypes.HardwareVersion(minVersion), //nolint:gosec // disable G115
		vimtypes.HardwareVersion(classVersion),
		vimtypes.HardwareVersion(imageVersion), //nolint:gosec // disable G115
		hasPassthroughDevices(vm),
		vmopv1util.HasPVC(*vm),
		false)
	if v > 0 {
		return int32(v)
	}

	var def int32
	for i := range cts {
		if v := cts[i].Status.DefaultHardwareVersion; v > 0 && (def == 0 || v < def) {
			def = v
		}
	}
	return def
}

func hasPassthroughDevices(vm *vmopv1.VirtualMachine) bool {
	h := vm.Spec.Hardware
	return h != nil && (len(h.VGPUs) > 0 || len(h.DynamicDirectPathIODevices) > 0)
}
