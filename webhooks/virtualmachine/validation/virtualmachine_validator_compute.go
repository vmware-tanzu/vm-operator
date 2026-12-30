// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"fmt"
	"strings"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation/field"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/builder"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

// unlimitedSentinel is the -1 quantity used as the "unlimited" sentinel for
// limits.memory.
var unlimitedSentinel = resource.MustParse("-1")

// isUnlimitedSentinel reports whether q is exactly the -1 unlimited sentinel.
// Quantity.Value() rounds fractional values away from zero, so a value like
// "-500m" (-0.5) would incorrectly round to -1 and be treated as unlimited;
// Cmp compares the exact value and avoids that.
func isUnlimitedSentinel(q *resource.Quantity) bool {
	return q.Cmp(unlimitedSentinel) == 0
}

// validateComputeConfig validates spec.cpu, spec.memory, spec.resources,
// spec.cpuAdvanced, and spec.memoryAdvanced. Called from both ValidateCreate and ValidateUpdate.
func (v validator) validateComputeConfig(
	ctx *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList
	specPath := field.NewPath("spec")

	if !pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		notEnabled := fmt.Sprintf(featureNotEnabled, "VM Compute Config (via VMServiceClasslessVM)")
		if vm.Spec.CPU != nil {
			allErrs = append(allErrs, field.Forbidden(
				specPath.Child("cpu"), notEnabled))
		}
		if vm.Spec.Memory != nil {
			allErrs = append(allErrs, field.Forbidden(
				specPath.Child("memory"), notEnabled))
		}
		if vm.Spec.Resources != nil {
			allErrs = append(allErrs, field.Forbidden(
				specPath.Child("resources"), notEnabled))
		}
		if vm.Spec.CPUAdvanced != nil {
			allErrs = append(allErrs, field.Forbidden(
				specPath.Child("cpuAdvanced"), notEnabled))
		}
		if vm.Spec.MemoryAdvanced != nil {
			allErrs = append(allErrs, field.Forbidden(
				specPath.Child("memoryAdvanced"), notEnabled))
		}
		return allErrs
	}

	allErrs = append(allErrs, validateComputeSize(specPath, vm)...)
	allErrs = append(allErrs, validateComputeResourceFields(specPath, vm)...)
	allErrs = append(allErrs, validateComputeLatencySensitivity(specPath, vm)...)
	allErrs = append(allErrs, validateComputeReservationLockedToMax(specPath, vm)...)
	allErrs = append(allErrs, validateComputeTopology(specPath, vm)...)
	allErrs = append(allErrs, validateUPTv2MemoryReservation(specPath, vm)...)

	return allErrs
}

// validateComputeConfigBackfilledFieldsNotChanged checks that spec.cpu,
// spec.memory, spec.resources, spec.cpuAdvanced, and spec.memoryAdvanced are unchanged during the schema
// upgrade window.
//
// Returns one field.Forbidden error per changed top-level field.
func validateComputeConfigBackfilledFieldsNotChanged(
	specPath *field.Path,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	if !apiequality.Semantic.DeepEqual(vm.Spec.CPU, oldVM.Spec.CPU) {
		allErrs = append(allErrs, field.Forbidden(
			specPath.Child("cpu"), notUpgraded))
	}
	if !apiequality.Semantic.DeepEqual(vm.Spec.Memory, oldVM.Spec.Memory) {
		allErrs = append(allErrs, field.Forbidden(
			specPath.Child("memory"), notUpgraded))
	}
	if !apiequality.Semantic.DeepEqual(vm.Spec.Resources, oldVM.Spec.Resources) {
		allErrs = append(allErrs, field.Forbidden(
			specPath.Child("resources"), notUpgraded))
	}
	if !apiequality.Semantic.DeepEqual(vm.Spec.CPUAdvanced, oldVM.Spec.CPUAdvanced) {
		allErrs = append(allErrs, field.Forbidden(
			specPath.Child("cpuAdvanced"), notUpgraded))
	}
	if !apiequality.Semantic.DeepEqual(vm.Spec.MemoryAdvanced, oldVM.Spec.MemoryAdvanced) {
		allErrs = append(allErrs, field.Forbidden(
			specPath.Child("memoryAdvanced"), notUpgraded))
	}

	return allErrs
}

// validateComputeResourceFields validates the spec.resources sub-fields:
// zero/negative checks on requests/limits, and ordering constraints between
// requests, spec.memory, and limits.
func validateComputeResourceFields(specPath *field.Path, vm *vmopv1.VirtualMachine) field.ErrorList {
	resources := vm.Spec.Resources
	if resources == nil {
		return nil
	}

	resPath := specPath.Child("resources")

	var allErrs field.ErrorList
	allErrs = append(allErrs, validateComputeLimits(resPath.Child("limits"), resources.Limits)...)
	allErrs = append(allErrs, validateComputeRequests(resPath.Child("requests"), resources.Requests)...)
	allErrs = append(allErrs, validateComputeRequestBounds(specPath, vm)...)

	return allErrs
}

// validateComputeSize checks that spec.cpu and spec.memory are greater than 0
// when set.
func validateComputeSize(specPath *field.Path, vm *vmopv1.VirtualMachine) field.ErrorList {
	var allErrs field.ErrorList
	if cpu := vm.Spec.CPU; cpu != nil && *cpu <= 0 {
		allErrs = append(allErrs, field.Invalid(
			specPath.Child("cpu"), *cpu,
			"must be greater than 0 when set"))
	}
	if mem := vm.Spec.Memory; mem != nil && (mem.IsZero() || mem.Value() < 0) {
		allErrs = append(allErrs, field.Invalid(
			specPath.Child("memory"), mem.String(),
			"must be greater than 0 when set"))
	}
	return allErrs
}

// validateComputeLimits checks that limits.cpuFrequency is a valid frequency
// greater than 0 when set, and that limits.memory is greater than 0 or the -1
// unlimited sentinel when set (nil also means unlimited).
func validateComputeLimits(limPath *field.Path, lim *vmopv1.VirtualMachineResourceQuantity) field.ErrorList {
	if lim == nil {
		return nil
	}

	var allErrs field.ErrorList
	if lim.CPUFrequency != nil {
		if mhz, err := lim.CPUFrequency.MHz(); err != nil {
			allErrs = append(allErrs, field.Invalid(
				limPath.Child("cpuFrequency"), lim.CPUFrequency.String(),
				err.Error()))
		} else if mhz <= 0 {
			allErrs = append(allErrs, field.Invalid(
				limPath.Child("cpuFrequency"), lim.CPUFrequency.String(),
				"must be greater than 0 when set (nil = unlimited)"))
		}
	}
	if lim.Memory != nil && !isUnlimitedSentinel(lim.Memory) && lim.Memory.Value() <= 0 {
		allErrs = append(allErrs, field.Invalid(
			limPath.Child("memory"), lim.Memory.String(),
			"must be greater than 0 or -1 (unlimited) when set (nil = unlimited)"))
	}
	return allErrs
}

// validateComputeRequests checks that requests.cpuFrequency is a valid
// frequency and that requests.memory is not negative when set (0 is a valid
// explicit reservation, unlike size).
func validateComputeRequests(reqPath *field.Path, req *vmopv1.VirtualMachineResourceQuantity) field.ErrorList {
	if req == nil {
		return nil
	}

	var allErrs field.ErrorList
	if req.CPUFrequency != nil {
		if _, err := req.CPUFrequency.MHz(); err != nil {
			allErrs = append(allErrs, field.Invalid(
				reqPath.Child("cpuFrequency"), req.CPUFrequency.String(),
				err.Error()))
		}
	}
	if req.Memory != nil && req.Memory.Value() < 0 {
		allErrs = append(allErrs, field.Invalid(
			reqPath.Child("memory"), req.Memory.String(),
			"must not be negative when set"))
	}
	return allErrs
}

// validateComputeRequestBounds checks requests.cpuFrequency <=
// limits.cpuFrequency,
// requests.memory <= spec.memory, and requests.memory <= limits.memory.
// A limits comparison is skipped when the limit is the -1 unlimited sentinel.
func validateComputeRequestBounds(specPath *field.Path, vm *vmopv1.VirtualMachine) field.ErrorList {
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
		req.Memory != nil && lim.Memory != nil && !isUnlimitedSentinel(lim.Memory) &&
		req.Memory.Cmp(*lim.Memory) > 0 {
		allErrs = append(allErrs, field.Invalid(
			reqPath.Child("memory"), req.Memory.String(),
			"must be less than or equal to limits.memory"))
	}

	return allErrs
}

// validateComputeLatencySensitivity enforces full CPU and memory reservation
// when latencySensitivity is High or HighWithHyperthreading.
//
// Memory reservation invariant is satisfied when either:
//   - requests.memory != nil AND spec.memory != nil AND requests.memory == spec.memory
//   - OR memoryAdvanced.reservationLockedToMax == true
//
// CPU reservation invariant is satisfied when requests.cpuFrequency is set
// and > 0.
// The webhook cannot verify that the value equals 100% of vCPU capacity
// (which depends on the host CPU speed), so it only checks that a non-zero
// reservation is explicitly provided.
//
// Any other combination (including partial nil) is rejected because the
// full-reservation invariant cannot be verified with incomplete information.
func validateComputeLatencySensitivity(specPath *field.Path, vm *vmopv1.VirtualMachine) field.ErrorList {
	cpuAdv := vm.Spec.CPUAdvanced
	if cpuAdv == nil || cpuAdv.LatencySensitivity == nil {
		return nil
	}

	ls := *cpuAdv.LatencySensitivity
	if ls != vmopv1.VirtualMachineLatencySensitivityHigh &&
		ls != vmopv1.VirtualMachineLatencySensitivityHighWithHyperthreading {
		return nil
	}

	var (
		allErrs   field.ErrorList
		resources = vm.Spec.Resources
		lsPath    = specPath.Child("cpuAdvanced").Child("latencySensitivity")
	)

	if !vmopv1util.FullMemReservationSpecMet(vm) {
		allErrs = append(allErrs, field.Invalid(lsPath, string(ls),
			"requires full memory reservation: "+
				"spec.resources.requests.memory must equal spec.memory, "+
				"or spec.memoryAdvanced.reservationLockedToMax must be true"))
	}

	// Full CPU reservation: requests.cpuFrequency must be explicitly set to > 0.
	// The webhook cannot verify the exact MHz value equals 100% of vCPU
	// capacity (which depends on host CPU speed at placement time), so it
	// only checks that a non-zero reservation is explicitly provided.
	cpuReservationMet := false
	if resources != nil && resources.Requests != nil {
		mhz, ok := resources.Requests.CPUFrequency.MHzValue()
		cpuReservationMet = ok && mhz > 0
	}
	if !cpuReservationMet {
		allErrs = append(allErrs, field.Invalid(lsPath, string(ls),
			"High Latency Sensitivity requires you to set 100% CPU reservation for this VM"))
	}

	return allErrs
}

// validateComputeReservationLockedToMax validates mutual exclusion and ordering
// rules when memoryAdvanced.reservationLockedToMax is true:
//   - requests.memory must not be set: vSphere locks the reservation to the full
//     guest size and overrides any explicit value in the first reconcile; in
//     subsequent reconciles the reservation-only ConfigSpec is validated by
//     vSphere, causing an InvalidArgument error if the value differs from the
//     locked size.
//   - limits.memory, when set, must be >= spec.memory: vSphere requires
//     Limit >= Reservation, and the lock pins the effective Reservation to
//     spec.memory.
func validateComputeReservationLockedToMax(specPath *field.Path, vm *vmopv1.VirtualMachine) field.ErrorList {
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
		!isUnlimitedSentinel(resources.Limits.Memory) {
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

// validateUPTv2MemoryReservation rejects any interface spec that sets
// vmxnet3.uptv2Enabled=true without ensuring full guest memory reservation.
// vSphere requires full memory reservation when UPTv2 is enabled.
//
// Full reservation is satisfied when either:
//   - spec.memoryAdvanced.reservationLockedToMax == true
//   - spec.resources.requests.memory equals spec.memory
func validateUPTv2MemoryReservation(specPath *field.Path, vm *vmopv1.VirtualMachine) field.ErrorList {
	if vmopv1util.FullMemReservationSpecMet(vm) {
		return nil
	}
	if vm.Spec.Network == nil {
		return nil
	}

	const msg = "requires full guest memory reservation: " +
		"set spec.memoryAdvanced.reservationLockedToMax=true, " +
		"or set spec.resources.requests.memory equal to spec.memory"

	var allErrs field.ErrorList
	ifacesPath := specPath.Child("network", "interfaces")
	for i, iface := range vm.Spec.Network.Interfaces {
		if iface.VMXNet3 != nil && ptr.Deref(iface.VMXNet3.UPTv2Enabled) {
			allErrs = append(allErrs, field.Invalid(
				ifacesPath.Index(i).Child("vmxnet3", "uptv2Enabled"), true, msg))
		}
	}
	return allErrs
}

// validateComputeTopology validates spec.cpuAdvanced.topology constraints:
//   - vnumaNodeCount > 0 requires coresPerSocket > 0 (auto/zero coresPerSocket
//     is not allowed when vnumaNodeCount is explicit).
//   - When vnumaNodeCount > 0 and coresPerSocket > 0 and spec.cpu is set:
//     spec.cpu must be evenly divisible by vnumaNodeCount; the derived
//     coresPerNumaNode (spec.cpu / vnumaNodeCount) must be a multiple or
//     divisor of coresPerSocket.
func validateComputeTopology(specPath *field.Path, vm *vmopv1.VirtualMachine) field.ErrorList {
	cpuAdv := vm.Spec.CPUAdvanced
	if cpuAdv == nil || cpuAdv.Topology == nil {
		return nil
	}

	var allErrs field.ErrorList
	t := cpuAdv.Topology
	topoPath := specPath.Child("cpuAdvanced").Child("topology")

	if t.VNUMANodeCount != nil && *t.VNUMANodeCount > 0 &&
		(t.CoresPerSocket == nil || *t.CoresPerSocket == 0) {
		allErrs = append(allErrs, field.Invalid(
			topoPath.Child("vnumaNodeCount"), *t.VNUMANodeCount,
			"requires coresPerSocket to be set to an explicit (non-zero) value"))
	}

	if t.VNUMANodeCount != nil && *t.VNUMANodeCount > 0 &&
		t.CoresPerSocket != nil && *t.CoresPerSocket > 0 {
		if vm.Spec.CPU != nil {
			numCPU := int64(*vm.Spec.CPU)
			vnumaNodes := int64(*t.VNUMANodeCount)
			coresPerSocket := int64(*t.CoresPerSocket)

			if numCPU%vnumaNodes != 0 {
				allErrs = append(allErrs, field.Invalid(
					topoPath.Child("vnumaNodeCount"), *t.VNUMANodeCount,
					"spec.cpu must be evenly divisible by vnumaNodeCount"))
			} else {
				coresPerNode := numCPU / vnumaNodes
				if coresPerNode%coresPerSocket != 0 && coresPerSocket%coresPerNode != 0 {
					allErrs = append(allErrs, field.Invalid(
						topoPath.Child("vnumaNodeCount"), *t.VNUMANodeCount,
						"derived coresPerNumaNode must be a multiple or divisor of coresPerSocket"))
				}
			}
		}
	}

	return allErrs
}

// validateIOMMUFirmware rejects a VM that enables vIOMMU when its effective
// firmware is BIOS, because vIOMMU requires EFI firmware. The check is skipped
// when no firmware is known, which leaves the decision to vCenter.
//
// On update, the check only runs when the request turns on
// spec.cpuAdvanced.iommuEnabled or changes spec.bootOptions.firmware, so that a
// VM that already has the combination can still be updated.
func (v validator) validateIOMMUFirmware(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) (field.ErrorList, error) {

	if !pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		// The validateComputeConfig function rejects spec.cpuAdvanced.
		return nil, nil
	}

	if !iommuEnabled(vm) {
		return nil, nil
	}

	if oldVM != nil {
		if iommuEnabled(oldVM) && specFirmware(vm) == specFirmware(oldVM) {
			return nil, nil
		}

		// The schema upgrade records the observed vIOMMU setting of an existing
		// VM in its spec. Rejecting that would block the VM's reconciliation.
		if builder.IsVMOperatorServiceAccount(ctx.WebhookContext, ctx.UserInfo) {
			return nil, nil
		}
	}

	firmware, source, err := v.effectiveFirmware(ctx, vm)
	if err != nil {
		return nil, err
	}

	if firmware != vmopv1.VirtualMachineBootOptionsFirmwareTypeBIOS {
		return nil, nil
	}

	return field.ErrorList{
		field.Invalid(
			field.NewPath("spec", "cpuAdvanced", "iommuEnabled"),
			true,
			fmt.Sprintf("requires EFI firmware, but %s specifies BIOS", source)),
	}, nil
}

// effectiveFirmware returns the firmware a VM is created with, and a
// description of where it comes from: spec.bootOptions.firmware, else the
// image's firmware, else the default of the class. It returns an empty firmware
// when none is known.
func (v validator) effectiveFirmware(
	ctx *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine) (vmopv1.VirtualMachineBootOptionsFirmwareType, string, error) {

	if firmware := specFirmware(vm); firmware != "" {
		return firmware, "spec.bootOptions.firmware", nil
	}

	if ref := vm.Spec.Image; ref != nil && ref.Name != "" {
		switch ref.Kind {
		case vmiKind, cvmiKind, "":
			// An existing VM from an older API version may have no kind.
		default:
			// The image reference is invalid, which is reported elsewhere.
			return "", "", nil
		}

		img, err := vmopv1util.GetImage(ctx, v.client, *ref, vm.Namespace)
		if err != nil {
			if apierrors.IsNotFound(err) {
				// The image's firmware outranks the class default, so the
				// default says nothing while the image is missing.
				return "", "", nil
			}
			return "", "", fmt.Errorf(
				"failed to get image %q to determine the VM firmware: %w",
				ref.Name, err)
		}
		if img.Status.Firmware != "" {
			// The image's firmware is free-form text from its OVF descriptor.
			return vmopv1.VirtualMachineBootOptionsFirmwareType(
					strings.ToLower(img.Status.Firmware)),
				fmt.Sprintf("image %q", ref.Name),
				nil
		}
	}

	if vm.Spec.ClassName == "" {
		return "", "", nil
	}

	var class vmopv1.VirtualMachineClass
	if err := v.client.Get(
		ctx,
		ctrlclient.ObjectKey{Namespace: vm.Namespace, Name: vm.Spec.ClassName},
		&class); err != nil {

		if apierrors.IsNotFound(err) {
			return "", "", nil
		}
		return "", "", fmt.Errorf(
			"failed to get class %q to determine the VM firmware: %w",
			vm.Spec.ClassName, err)
	}
	if bo := class.Spec.BootOptions; bo != nil && bo.Firmware != nil {
		return bo.Firmware.Default, fmt.Sprintf("class %q", class.Name), nil
	}

	return "", "", nil
}

// iommuEnabled returns true if spec.cpuAdvanced.iommuEnabled is true.
func iommuEnabled(vm *vmopv1.VirtualMachine) bool {
	return vm.Spec.CPUAdvanced != nil && ptr.Deref(vm.Spec.CPUAdvanced.IOMMUEnabled)
}

// specFirmware returns spec.bootOptions.firmware, or an empty value if unset.
func specFirmware(vm *vmopv1.VirtualMachine) vmopv1.VirtualMachineBootOptionsFirmwareType {
	if vm.Spec.BootOptions == nil {
		return ""
	}
	return vm.Spec.BootOptions.Firmware
}
