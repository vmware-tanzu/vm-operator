// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmopv1

import (
	"slices"

	apiequality "k8s.io/apimachinery/pkg/api/equality"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// EffectiveClassComputeSpec returns a copy of the class spec whose typed CPU
// and memory policies cover every default the class supplies, whether the
// class holds it as a typed policy or as a native ConfigSpec preset. A typed
// policy with a default keeps its policy, including whether it can be
// overridden; a preset that only the raw ConfigSpec holds becomes a fixed
// policy. The input is not modified.
func EffectiveClassComputeSpec(
	spec *vmopv1.VirtualMachineClassSpec) (*vmopv1.VirtualMachineClassSpec, error) {

	effective := spec.DeepCopy()
	promoted := spec.DeepCopy()
	if err := vmopv1.PromoteClassConfigSpec(promoted); err != nil {
		return nil, err
	}
	if promoted.CPUAdvanced == nil && promoted.MemoryAdvanced == nil {
		return effective, nil
	}

	if effective.CPUAdvanced == nil {
		effective.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{}
	}
	if effective.MemoryAdvanced == nil {
		effective.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedSpec{}
	}
	pCPU, pMem := classCPUAdvanced(promoted), classMemoryAdvanced(promoted)
	eCPU, eMem := effective.CPUAdvanced, effective.MemoryAdvanced

	fillBool(&eCPU.HotAddEnabled, pCPU.HotAddEnabled)
	fillBool(&eCPU.HotRemoveEnabled, pCPU.HotRemoveEnabled)
	fillBool(&eCPU.IOMMUEnabled, pCPU.IOMMUEnabled)
	fillBool(&eCPU.NestedHardwareVirtualizationEnabled, pCPU.NestedHardwareVirtualizationEnabled)
	fillBool(&eCPU.PerformanceCountersEnabled, pCPU.PerformanceCountersEnabled)
	fillBool(&eMem.HotAddEnabled, pMem.HotAddEnabled)
	fillBool(&eMem.ReservationLockedToMax, pMem.ReservationLockedToMax)
	if vmopv1.ClassEnumDefault(eCPU.LatencySensitivity) == nil {
		if p := pCPU.LatencySensitivity; p != nil && p.Default != nil {
			if eCPU.LatencySensitivity == nil {
				eCPU.LatencySensitivity = p
			} else {
				eCPU.LatencySensitivity.Default = p.Default
			}
		}
	}
	if pTop := pCPU.Topology; pTop != nil {
		if eCPU.Topology == nil {
			eCPU.Topology = &vmopv1.VirtualMachineClassCPUTopologySpec{}
		}
		fillInt(&eCPU.Topology.CoresPerSocket, pTop.CoresPerSocket)
		fillInt(&eCPU.Topology.VNUMANodeCount, pTop.VNUMANodeCount)
	}
	return effective, nil
}

// fillBool supplies the promoted default when the typed policy has none. A
// typed policy keeps its own override setting, and a preset that only the raw
// ConfigSpec held is a legacy policy, which a VM's own value overrides.
func fillBool(dst **vmopv1.BoolPolicy, promoted *vmopv1.BoolPolicy) {
	if vmopv1.ClassBoolDefault(*dst) != nil || promoted == nil || promoted.Default == nil {
		return
	}
	if *dst == nil {
		*dst = promoted
		return
	}
	(*dst).Default = promoted.Default
}

// fillInt is fillBool for integer ranges; the typed bounds are kept.
func fillInt(dst **vmopv1.IntRange, promoted *vmopv1.IntRange) {
	if vmopv1.ClassIntDefault(*dst) != nil || promoted == nil || promoted.Default == nil {
		return
	}
	if *dst == nil {
		*dst = promoted
		return
	}
	(*dst).Default = promoted.Default
}

// ApplyClassComputeDefaults copies the CPU and memory defaults of the VM's
// class to the VM, following the same rules as every class default:
//
//   - A field the VM leaves unset takes the class default.
//   - A value the VM sets is kept, unless the class policy fixes the field or
//     the value is outside the policy, in which case the class default
//     replaces it.
//
// On a class change, oldSpec is the previous class. A VM value equal to a
// default the previous class supplied is class-supplied, not the user's, so it
// is treated as unset. If the new class does not supply the field, the
// class-supplied value is re-defaulted: it is written as vSphere's own default
// where omission would leave the old value in place (false, Normal), and
// cleared where omission already means automatic (topology). A field the
// previous class did not supply is kept.
//
// Both specs should come from EffectiveClassComputeSpec. oldSpec is nil when
// the VM is created or the previous class cannot be resolved. It returns true
// if the VM changed.
func ApplyClassComputeDefaults(
	vm *vmopv1.VirtualMachine,
	newSpec, oldSpec *vmopv1.VirtualMachineClassSpec) bool {

	before := vm.Spec.DeepCopy()

	newCPU, oldCPU := classCPUAdvanced(newSpec), classCPUAdvanced(oldSpec)
	newMem, oldMem := classMemoryAdvanced(newSpec), classMemoryAdvanced(oldSpec)

	if vm.Spec.CPUAdvanced == nil {
		vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{}
	}
	if vm.Spec.MemoryAdvanced == nil {
		vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{}
	}
	cpu, mem := vm.Spec.CPUAdvanced, vm.Spec.MemoryAdvanced

	for _, f := range []struct {
		dst     **bool
		nw, old *vmopv1.BoolPolicy
	}{
		{dst: &cpu.HotAddEnabled, nw: newCPU.HotAddEnabled, old: oldCPU.HotAddEnabled},
		{dst: &cpu.HotRemoveEnabled, nw: newCPU.HotRemoveEnabled, old: oldCPU.HotRemoveEnabled},
		{dst: &cpu.IOMMUEnabled, nw: newCPU.IOMMUEnabled, old: oldCPU.IOMMUEnabled},
		{dst: &cpu.NestedHardwareVirtualizationEnabled, nw: newCPU.NestedHardwareVirtualizationEnabled, old: oldCPU.NestedHardwareVirtualizationEnabled},
		{dst: &cpu.PerformanceCountersEnabled, nw: newCPU.PerformanceCountersEnabled, old: oldCPU.PerformanceCountersEnabled},
		{dst: &mem.HotAddEnabled, nw: newMem.HotAddEnabled, old: oldMem.HotAddEnabled},
		{dst: &mem.ReservationLockedToMax, nw: newMem.ReservationLockedToMax, old: oldMem.ReservationLockedToMax},
	} {
		off := false
		applyClassDefault(f.dst,
			vmopv1.ClassBoolDefault(f.nw), vmopv1.ClassBoolDefault(f.old), oldSpec != nil,
			f.nw != nil && f.nw.AllowOverride != nil && !*f.nw.AllowOverride,
			func(bool) bool { return false },
			&off)
	}

	// Latency sensitivity.
	{
		var current *string
		if cpu.LatencySensitivity != nil {
			v := string(*cpu.LatencySensitivity)
			current = &v
		}
		normal := string(vmopv1.VirtualMachineLatencySensitivityNormal)
		policy := newCPU.LatencySensitivity
		applyClassDefault(&current,
			vmopv1.ClassEnumDefault(policy), vmopv1.ClassEnumDefault(oldCPU.LatencySensitivity), oldSpec != nil,
			policy != nil && policy.Allowed != nil && len(*policy.Allowed) == 1,
			func(v string) bool {
				return policy != nil && policy.Allowed != nil && !slices.Contains(*policy.Allowed, v)
			},
			&normal)
		if current == nil {
			cpu.LatencySensitivity = nil
		} else {
			level := vmopv1.VirtualMachineLatencySensitivityLevel(*current)
			cpu.LatencySensitivity = &level
		}
	}

	// Topology. An unset or zero value already means automatic, so a
	// class-supplied value that is no longer supplied is cleared.
	newTop, oldTop := classTopology(newCPU), classTopology(oldCPU)
	if cpu.Topology == nil {
		cpu.Topology = &vmopv1.VirtualMachineCPUTopologySpec{}
	}
	applyClassDefault(&cpu.Topology.CoresPerSocket,
		vmopv1.ClassIntDefault(newTop.CoresPerSocket), vmopv1.ClassIntDefault(oldTop.CoresPerSocket), oldSpec != nil,
		fixedClassInt(newTop.CoresPerSocket),
		func(v int32) bool { return outsideClassInt(newTop.CoresPerSocket, v) },
		nil)
	applyClassDefault(&cpu.Topology.VNUMANodeCount,
		vmopv1.ClassIntDefault(newTop.VNUMANodeCount), vmopv1.ClassIntDefault(oldTop.VNUMANodeCount), oldSpec != nil,
		fixedClassInt(newTop.VNUMANodeCount),
		func(v int32) bool { return outsideClassInt(newTop.VNUMANodeCount, v) },
		nil)
	if cpu.Topology.CoresPerSocket == nil && cpu.Topology.VNUMANodeCount == nil {
		cpu.Topology = nil
	}

	// Drop the containers this function created if they stayed empty.
	if *vm.Spec.CPUAdvanced == (vmopv1.VirtualMachineCPUAdvancedSpec{}) {
		vm.Spec.CPUAdvanced = nil
	}
	if *vm.Spec.MemoryAdvanced == (vmopv1.VirtualMachineMemoryAdvancedSpec{}) {
		vm.Spec.MemoryAdvanced = nil
	}

	return !apiequality.Semantic.DeepEqual(before, &vm.Spec)
}

// applyClassDefault applies one class default to one VM field.
//
// nv and ov are the new and previous class defaults, hasOld is whether a
// previous class was resolved, fixed is whether the new policy fixes the
// field, outside reports whether a value is outside the new policy, and reset
// is the value to write when the previous class supplied the field and the new
// one does not (nil clears it).
func applyClassDefault[T comparable](
	dst **T,
	nv, ov *T,
	hasOld, fixed bool,
	outside func(T) bool,
	reset *T) {

	current := *dst
	classSupplied := hasOld && current != nil && ov != nil && *current == *ov
	if classSupplied {
		current = nil
	}

	switch {
	case nv != nil:
		if current == nil || fixed || outside(*current) {
			v := *nv
			*dst = &v
		}
	case classSupplied:
		if reset == nil {
			*dst = nil
		} else {
			v := *reset
			*dst = &v
		}
	}
}

func classCPUAdvanced(spec *vmopv1.VirtualMachineClassSpec) *vmopv1.VirtualMachineClassCPUAdvancedSpec {
	if spec == nil || spec.CPUAdvanced == nil {
		return &vmopv1.VirtualMachineClassCPUAdvancedSpec{}
	}
	return spec.CPUAdvanced
}

func classMemoryAdvanced(spec *vmopv1.VirtualMachineClassSpec) *vmopv1.VirtualMachineClassMemoryAdvancedSpec {
	if spec == nil || spec.MemoryAdvanced == nil {
		return &vmopv1.VirtualMachineClassMemoryAdvancedSpec{}
	}
	return spec.MemoryAdvanced
}

func classTopology(cpu *vmopv1.VirtualMachineClassCPUAdvancedSpec) *vmopv1.VirtualMachineClassCPUTopologySpec {
	if cpu.Topology == nil {
		return &vmopv1.VirtualMachineClassCPUTopologySpec{}
	}
	return cpu.Topology
}

// fixedClassInt reports whether the range allows only its default.
func fixedClassInt(r *vmopv1.IntRange) bool {
	return r != nil && r.Min != nil && r.Max != nil && *r.Min == *r.Max
}

// outsideClassInt reports whether v is outside the range's bounds.
func outsideClassInt(r *vmopv1.IntRange, v int32) bool {
	if r == nil {
		return false
	}
	return (r.Min != nil && v < *r.Min) || (r.Max != nil && v > *r.Max)
}
