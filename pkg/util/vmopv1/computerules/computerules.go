// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package computerules holds the rules between a VM's compute fields that the
// VM validating webhook and the class validating webhook both enforce. Each
// rule takes a VirtualMachine and returns the failing field paths, so the class
// webhook can run it on the VM a user gets by naming the class and overriding
// nothing, and the two webhooks cannot drift apart.
package computerules

import (
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation/field"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

// unlimitedSentinel is the -1 quantity used as the "unlimited" sentinel for
// limits.memory.
var unlimitedSentinel = resource.MustParse("-1")

// IsUnlimitedSentinel reports whether q is exactly the -1 unlimited sentinel.
// Cmp compares the exact value, so "-500m" is not mistaken for -1.
func IsUnlimitedSentinel(q *resource.Quantity) bool {
	return q.Cmp(unlimitedSentinel) == 0
}

// ReservationLockedToMax validates mutual exclusion and ordering rules when
// memoryAdvanced.reservationLockedToMax is true:
//   - requests.memory must not be set: vSphere locks the reservation to the full
//     guest size and overrides any explicit value in the first reconcile; in
//     subsequent reconciles the reservation-only ConfigSpec is validated by
//     vSphere, causing an InvalidArgument error if the value differs from the
//     locked size.
//   - limits.memory, when set, must be >= spec.memory: vSphere requires
//     Limit >= Reservation, and the lock pins the effective Reservation to
//     spec.memory.
func ReservationLockedToMax(
	specPath *field.Path,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var (
		allErrs   field.ErrorList
		resources = vm.Spec.Resources
		memAdv    = vm.Spec.MemoryAdvanced
	)

	if memAdv == nil || !ptr.Deref(memAdv.ReservationLockedToMax) {
		return nil
	}

	if resources != nil && resources.Requests != nil && resources.Requests.Memory != nil {
		allErrs = append(allErrs, field.Invalid(
			specPath.Child("resources").Child("requests").Child("memory"),
			resources.Requests.Memory.String(),
			"must not be set when spec.memoryAdvanced.reservationLockedToMax is true: "+
				"vSphere owns the memory reservation when the lock is active"))
	}

	if resources != nil &&
		resources.Limits != nil && resources.Limits.Memory != nil &&
		vm.Spec.Memory != nil &&
		!IsUnlimitedSentinel(resources.Limits.Memory) {

		if resources.Limits.Memory.Cmp(*vm.Spec.Memory) < 0 {
			allErrs = append(allErrs, field.Invalid(
				specPath.Child("resources").Child("limits").Child("memory"),
				resources.Limits.Memory.String(),
				"must be greater than or equal to spec.memory when "+
					"spec.memoryAdvanced.reservationLockedToMax is true: "+
					"vSphere pins the reservation to spec.memory and requires Limit >= Reservation"))
		}
	}

	return allErrs
}

// HasMemoryLockDevice returns true when the VM has a device that needs its
// memory fully reserved: a vGPU, a Dynamic DirectPath I/O device (both PCI
// passthrough) or an SR-IOV network interface.
func HasMemoryLockDevice(vm *vmopv1.VirtualMachine) bool {
	if hw := vm.Spec.Hardware; hw != nil &&
		(len(hw.VGPUs) > 0 || len(hw.DynamicDirectPathIODevices) > 0) {

		return true
	}
	if nw := vm.Spec.Network; nw != nil {
		for i := range nw.Interfaces {
			if nw.Interfaces[i].Type == vmopv1.VirtualMachineNetworkInterfaceTypeSRIOV {
				return true
			}
		}
	}
	return false
}

// DeviceMemoryReservation requires full memory reservation when the VM has a
// vGPU, a Dynamic DirectPath I/O device or an SR-IOV interface. See
// FullMemoryReservation for what satisfies it.
func DeviceMemoryReservation(
	specPath *field.Path,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	if !HasMemoryLockDevice(vm) {
		return nil
	}
	return FullMemoryReservation(specPath, vm)
}

// FullMemoryReservation requires the VM's memory to be fully reserved. The
// reservation is full when spec.memoryAdvanced.reservationLockedToMax is true
// or spec.resources.requests.memory equals spec.memory; either satisfies it,
// and the error names both fixes. Use DeviceMemoryReservation to apply it only
// to a VM with a device that needs it.
func FullMemoryReservation(
	specPath *field.Path,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	if vmopv1util.FullMemReservationSpecMet(vm) {
		return nil
	}

	var locked bool
	if vm.Spec.MemoryAdvanced != nil {
		locked = ptr.Deref(vm.Spec.MemoryAdvanced.ReservationLockedToMax)
	}
	return field.ErrorList{field.Invalid(
		specPath.Child("memoryAdvanced").Child("reservationLockedToMax"),
		locked,
		"a vGPU, Dynamic DirectPath I/O or SR-IOV device requires full memory "+
			"reservation: set spec.memoryAdvanced.reservationLockedToMax to true, "+
			"or set spec.resources.requests.memory equal to spec.memory")}
}

// RequestBounds checks requests.cpuFrequency <= limits.cpuFrequency,
// requests.memory <= spec.memory, and requests.memory <= limits.memory.
// A limits comparison is skipped when the limit is the -1 unlimited sentinel.
func RequestBounds(
	specPath *field.Path,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	if vm.Spec.Resources == nil {
		return nil
	}

	var (
		allErrs field.ErrorList
		reqPath = specPath.Child("resources", "requests")
		mem     = vm.Spec.Memory
		req     = vm.Spec.Resources.Requests
		lim     = vm.Spec.Resources.Limits
	)

	if req != nil && lim != nil {
		reqMHz, reqOK := req.CPUFrequency.MHzValue()
		limMHz, limOK := lim.CPUFrequency.MHzValue()
		if reqOK && limOK && reqMHz > limMHz {
			allErrs = append(allErrs, field.Invalid(
				reqPath.Child("cpuFrequency"), req.CPUFrequency.String(),
				"must be less than or equal to limits.cpuFrequency"))
		}
	}

	if req != nil && mem != nil &&
		req.Memory != nil &&
		req.Memory.Cmp(*mem) > 0 {

		allErrs = append(allErrs, field.Invalid(
			reqPath.Child("memory"), req.Memory.String(),
			"must be less than or equal to spec.memory"))
	}

	if req != nil && lim != nil &&
		req.Memory != nil && lim.Memory != nil && !IsUnlimitedSentinel(lim.Memory) &&
		req.Memory.Cmp(*lim.Memory) > 0 {

		allErrs = append(allErrs, field.Invalid(
			reqPath.Child("memory"), req.Memory.String(),
			"must be less than or equal to limits.memory"))
	}

	return allErrs
}
