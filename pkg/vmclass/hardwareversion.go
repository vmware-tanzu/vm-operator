// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass

import (
	"math"

	vimtypes "github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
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
	v := resolveHardwareVersion(
		hwVersion(minVersion),
		hwVersion(classVersion),
		hwVersion(imageVersion),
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

// hwVersion converts a version to the type that ResolveHardwareVersion takes.
// That type is one byte, so a value above 255 would wrap to a small version and
// be read as another one. Such a value is clamped instead; no hardware version
// of that size exists.
func hwVersion(v int32) vimtypes.HardwareVersion {
	return vimtypes.HardwareVersion(min(max(v, 0), math.MaxUint8))
}

// resolveHardwareVersion returns the hardware version that a new VM gets, from
// plain inputs. It follows the order of DetermineHardwareVersion, which the
// create path uses; a test compares the two.
//
// TODO: Move this function to pkg/util/vmopv1 and make DetermineHardwareVersion
// call it, so the create path and the VM check have one copy of the order. It
// cannot stay here, because pkg/util/vmopv1 cannot import pkg/vmclass. That
// change touches the VM create path, so it is left for its own change.
//
//   - When classVersion is valid, the larger of vmMin and classVersion. The
//     device floors do not apply, because a class that sets a version is
//     expected to set one that its devices need.
//   - Otherwise the larger of vmMin and the floor of the devices, raised to
//     imageVersion: VMs with PCI pass-through devices require a minimum
//     version, as do VMs with PVCs and vTPMs. The version that pass-through
//     devices need is higher than the one that PVCs need, so the first device
//     kind that is present decides.
//
// It returns 0 when nothing sets a version, and the platform then picks the
// default.
func resolveHardwareVersion(
	vmMin, classVersion, imageVersion vimtypes.HardwareVersion,
	passthrough, pvc, vtpm bool) vimtypes.HardwareVersion {

	if classVersion.IsValid() {
		return max(vmMin, classVersion)
	}

	var floor vimtypes.HardwareVersion
	switch {
	case passthrough:
		floor = max(imageVersion, pkgconst.MinSupportedHWVersionForPCIPassthruDevices)
	case pvc:
		floor = max(imageVersion, pkgconst.MinSupportedHWVersionForPVC)
	case vtpm:
		floor = max(imageVersion, pkgconst.MinSupportedHWVersionForVTPM)
	}
	return max(vmMin, floor)
}
