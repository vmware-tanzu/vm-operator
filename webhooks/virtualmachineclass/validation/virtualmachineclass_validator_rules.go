// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	vimtypes "github.com/vmware/govmomi/vim25/types"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/util/validation/field"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1/computerules"
)

// The rules in this file are the class-level checks of the Flex VM Classes
// capability. Each one is a ratchet: it runs on create, and on update only when
// one of the fields it reads changes (see the *Changed helpers), so a vCenter
// re-sync of a class that predates a rule is not rejected. A rule that reads
// several fields runs whole when any of them changes, because the fields
// depend on each other; it can then report a problem in a field the update left
// alone, which is the point of re-checking the combination.

// defaultsVMContext prefixes an error found on the VM a class's defaults
// produce, so the class author knows the VM is the cause and not a field they
// can see at that path alone.
const defaultsVMContext = "the VM a user gets from this class's defaults is invalid: "

// validateUnlistedFieldPolicy rejects a Deny class that does not list cpu and
// memory: a VM must have CPU and memory, and a Deny class would not let the VM
// set them. Listing them as {} lets the VM choose. An unset policy is Deny.
func validateUnlistedFieldPolicy(class *vmopv1.VirtualMachineClass) field.ErrorList {
	policy := class.Spec.UnlistedFieldPolicy
	if policy != "" && policy != vmopv1.UnlistedFieldPolicyDeny {
		return nil
	}

	var allErrs field.ErrorList
	if class.Spec.CPU == nil {
		allErrs = append(allErrs, field.Required(
			field.NewPath("spec", "cpu"),
			"a class with unlistedFieldPolicy Deny must list cpu; use {} to let the VM choose it"))
	}
	if class.Spec.Memory == nil {
		allErrs = append(allErrs, field.Required(
			field.NewPath("spec", "memory"),
			"a class with unlistedFieldPolicy Deny must list memory; use {} to let the VM choose it"))
	}
	return allErrs
}

func unlistedFieldPolicyChanged(class, old *vmopv1.VirtualMachineClass) bool {
	return class.Spec.UnlistedFieldPolicy != old.Spec.UnlistedFieldPolicy ||
		!apiequality.Semantic.DeepEqual(class.Spec.CPU, old.Spec.CPU) ||
		!apiequality.Semantic.DeepEqual(class.Spec.Memory, old.Spec.Memory)
}

// validateDefaultsVM runs the compute rules the VM validating webhook also
// runs on the VM a user gets by naming the class and overriding nothing, so a
// class whose defaults could never be admitted is caught when it is written.
// A device that is only in an allowed list is not attached by default, so it
// does not require the lock here; the VM webhook checks it when a VM adds it.
func validateDefaultsVM(class *vmopv1.VirtualMachineClass) field.ErrorList {
	var (
		vm       = computerules.NewVMFromClassDefaults(class)
		specPath = field.NewPath("spec")
		allErrs  field.ErrorList
	)

	allErrs = append(allErrs, computerules.RequestBounds(specPath, vm)...)
	allErrs = append(allErrs, computerules.ReservationLockedToMax(specPath, vm)...)
	allErrs = append(allErrs, computerules.DeviceMemoryReservation(specPath, vm)...)

	// A device the raw configSpec adds also needs the lock. The typed device
	// lists are on the VM above, which already reported it when it has one.
	if cs, err := decodeConfigSpec(class); err == nil &&
		!computerules.HasMemoryLockDevice(vm) &&
		pkgutil.RequiresMemoryReservationLock(nil, cs.DeviceChange) {

		allErrs = append(allErrs, computerules.FullMemoryReservation(specPath, vm)...)
	}

	return withDefaultsContext(allErrs)
}

func withDefaultsContext(in field.ErrorList) field.ErrorList {
	out := make(field.ErrorList, 0, len(in))
	for _, e := range in {
		out = append(out, field.Invalid(
			field.NewPath(e.Field), e.BadValue, defaultsVMContext+e.Detail))
	}
	return out
}

func defaultsVMInputsChanged(class, old *vmopv1.VirtualMachineClass) bool {
	return !apiequality.Semantic.DeepEqual(class.Spec.Memory, old.Spec.Memory) ||
		!apiequality.Semantic.DeepEqual(class.Spec.Resources, old.Spec.Resources) ||
		!apiequality.Semantic.DeepEqual(class.Spec.MemoryAdvanced, old.Spec.MemoryAdvanced) ||
		!apiequality.Semantic.DeepEqual(class.Spec.Hardware.VGPUs, old.Spec.Hardware.VGPUs) ||
		!apiequality.Semantic.DeepEqual(
			class.Spec.Hardware.DynamicDirectPathIODevices,
			old.Spec.Hardware.DynamicDirectPathIODevices) ||
		!apiequality.Semantic.DeepEqual(class.Spec.Network, old.Spec.Network) ||
		!apiequality.Semantic.DeepEqual(class.Spec.ConfigSpec, old.Spec.ConfigSpec)
}

// decodeConfigSpec decodes the class's raw configSpec. An empty configSpec
// decodes to an empty one.
func decodeConfigSpec(class *vmopv1.VirtualMachineClass) (vimtypes.VirtualMachineConfigSpec, error) {
	if len(class.Spec.ConfigSpec) == 0 {
		return vimtypes.VirtualMachineConfigSpec{}, nil
	}
	return pkgutil.UnmarshalConfigSpecFromJSON(class.Spec.ConfigSpec)
}

// validateDeviceChangeOperations requires every configSpec.deviceChange
// operation to be add, as the VI admin API does: a class preset describes
// devices to attach to a new VM, not changes to an existing one.
func validateDeviceChangeOperations(class *vmopv1.VirtualMachineClass) field.ErrorList {
	cs, err := decodeConfigSpec(class)
	if err != nil {
		// Whether the raw configSpec parses is not this rule's concern.
		return nil
	}

	var allErrs field.ErrorList
	for i, change := range cs.DeviceChange {
		spec := change.GetVirtualDeviceConfigSpec()
		if spec == nil || spec.Operation == vimtypes.VirtualDeviceConfigSpecOperationAdd {
			continue
		}
		allErrs = append(allErrs, field.Invalid(
			field.NewPath("spec", "configSpec", "deviceChange").Index(i).Child("operation"),
			string(spec.Operation), "must be add"))
	}
	return allErrs
}

// validateInstanceStorage checks the default instance storage names a storage
// class and at least one volume, and that every volume has a positive size.
func validateInstanceStorage(class *vmopv1.VirtualMachineClass) field.ErrorList {
	policy := class.Spec.Hardware.InstanceStorage
	if policy == nil || policy.Default == nil {
		return nil
	}

	var (
		allErrs field.ErrorList
		p       = field.NewPath("spec", "hardware", "instanceStorage", "default")
		d       = policy.Default
	)
	if d.StorageClass == "" {
		allErrs = append(allErrs, field.Required(
			p.Child("storageClass"), "instance storage needs a storage class"))
	}
	if len(d.Volumes) == 0 {
		allErrs = append(allErrs, field.Required(
			p.Child("volumes"), "instance storage needs at least one volume"))
	}
	for i := range d.Volumes {
		if d.Volumes[i].Size.Sign() <= 0 {
			allErrs = append(allErrs, field.Invalid(
				p.Child("volumes").Index(i).Child("size"), d.Volumes[i].Size.String(),
				"must be greater than 0"))
		}
	}
	return allErrs
}

func deviceInputsChanged(class, old *vmopv1.VirtualMachineClass) bool {
	return !apiequality.Semantic.DeepEqual(class.Spec.ConfigSpec, old.Spec.ConfigSpec) ||
		!apiequality.Semantic.DeepEqual(
			class.Spec.Hardware.InstanceStorage, old.Spec.Hardware.InstanceStorage)
}
