// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation/field"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

const deviceMemoryReservationMsg = "a VM with a vGPU or DirectPath I/O " +
	"device requires full guest memory reservation: set " +
	"spec.memoryAdvanced.reservationLockedToMax to true, or set " +
	"spec.resources.requests.memory equal to spec.memory"

// validateDeviceMemoryReservation requires full guest memory reservation when
// the VM spec has a vGPU or DirectPath I/O device.
//
// The check runs on create and on updates that change the devices or the
// memory reservation inputs (memory, the memory request, memoryAdvanced).
// Other updates, such as a power state change, metadata-only and status-only
// updates, and writes by VM Operator itself, are not checked, so a VM that was
// admitted earlier without a full reservation can still be edited, powered on
// and off, and reconciled. An update that removes the last device is not
// checked either, so a VM can always be fixed by detaching its devices.
//
// Devices that a fixed class attaches through its raw configSpec are neither
// in the VM spec nor checked here: the class keeps its own full-reservation
// check, and the VM's status is not used because it would reject every edit of
// such a VM.
func (v validator) validateDeviceMemoryReservation(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	if ctx.IsVMOperatorAccount {
		return nil
	}
	if oldVM != nil && !deviceMemoryInputsChanged(vm, oldVM) {
		return nil
	}
	if !hasPassthroughDevice(vm) || vmopv1util.FullMemReservationSpecMet(vm) {
		return nil
	}

	return field.ErrorList{field.Forbidden(
		field.NewPath("spec", "resources", "requests", "memory"),
		deviceMemoryReservationMsg)}
}

// hasPassthroughDevice returns true when the VM spec has a vGPU or DirectPath
// I/O device.
func hasPassthroughDevice(vm *vmopv1.VirtualMachine) bool {
	hw := vm.Spec.Hardware
	return hw != nil &&
		(len(hw.VGPUs) > 0 || len(hw.DynamicDirectPathIODevices) > 0)
}

// deviceMemoryInputsChanged returns true when the update changes a vGPU or
// DirectPath I/O device or an input of the full memory reservation check.
func deviceMemoryInputsChanged(vm, oldVM *vmopv1.VirtualMachine) bool {
	var newHW, oldHW vmopv1.VirtualMachineHardwareSpec
	if vm.Spec.Hardware != nil {
		newHW = *vm.Spec.Hardware
	}
	if oldVM.Spec.Hardware != nil {
		oldHW = *oldVM.Spec.Hardware
	}

	return !apiequality.Semantic.DeepEqual(newHW.VGPUs, oldHW.VGPUs) ||
		!apiequality.Semantic.DeepEqual(
			newHW.DynamicDirectPathIODevices,
			oldHW.DynamicDirectPathIODevices) ||
		!apiequality.Semantic.DeepEqual(vm.Spec.Memory, oldVM.Spec.Memory) ||
		!apiequality.Semantic.DeepEqual(
			vm.Spec.MemoryAdvanced, oldVM.Spec.MemoryAdvanced) ||
		!apiequality.Semantic.DeepEqual(
			requestedMemory(vm), requestedMemory(oldVM))
}

func requestedMemory(vm *vmopv1.VirtualMachine) *resource.Quantity {
	if r := vm.Spec.Resources; r != nil && r.Requests != nil {
		return r.Requests.Memory
	}
	return nil
}
