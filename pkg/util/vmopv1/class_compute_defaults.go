// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmopv1

import (
	apiequality "k8s.io/apimachinery/pkg/api/equality"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// EffectiveClassComputeSpec returns a copy of the class spec whose typed CPU
// and memory presets reflect every default the class supplies, whether the
// class holds it as a typed policy or as a native ConfigSpec preset. Typed
// defaults take precedence. The input is not modified.
func EffectiveClassComputeSpec(
	spec *vmopv1.VirtualMachineClassSpec) (*vmopv1.VirtualMachineClassSpec, error) {

	effective := spec.DeepCopy()
	raw, err := vmopv1.ProjectClassConfigSpec(spec)
	if err != nil {
		return nil, err
	}
	effective.ConfigSpec = raw
	if err := vmopv1.PromoteClassConfigSpec(effective); err != nil {
		return nil, err
	}
	return effective, nil
}

// ApplyClassComputeDefaults copies the CPU and memory defaults of a class spec
// to the VM. A default the class does not supply leaves the VM field alone,
// unless reset is true, which clears the fields so a class change does not
// carry over the previous class's defaults. The spec should come from
// EffectiveClassComputeSpec. It returns true if the VM changed.
func ApplyClassComputeDefaults(
	vm *vmopv1.VirtualMachine,
	spec *vmopv1.VirtualMachineClassSpec,
	reset bool) bool {

	before := vm.Spec.DeepCopy()

	cpu := spec.CPUAdvanced
	if cpu == nil {
		cpu = &vmopv1.VirtualMachineClassCPUAdvancedSpec{}
	}
	memory := spec.MemoryAdvanced
	if memory == nil {
		memory = &vmopv1.VirtualMachineClassMemoryAdvancedSpec{}
	}
	if vm.Spec.CPUAdvanced == nil {
		vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{}
	}
	if vm.Spec.MemoryAdvanced == nil {
		vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{}
	}

	applyBoolDefault(&vm.Spec.CPUAdvanced.HotAddEnabled, cpu.HotAddEnabled, reset)
	applyBoolDefault(&vm.Spec.CPUAdvanced.HotRemoveEnabled, cpu.HotRemoveEnabled, reset)
	// Omitting the policy on a new class leaves an existing VM's flag alone
	// when the VM is created, but a class change re-defaults it to disabled
	// instead of carrying over the previous class's value.
	if reset && vmopv1.ClassBoolDefault(cpu.HotRemoveEnabled) == nil {
		vm.Spec.CPUAdvanced.HotRemoveEnabled = new(bool)
	}
	applyBoolDefault(&vm.Spec.CPUAdvanced.IOMMUEnabled, cpu.IOMMUEnabled, reset)
	applyBoolDefault(&vm.Spec.CPUAdvanced.NestedHardwareVirtualizationEnabled, cpu.NestedHardwareVirtualizationEnabled, reset)
	applyBoolDefault(&vm.Spec.CPUAdvanced.PerformanceCountersEnabled, cpu.PerformanceCountersEnabled, reset)
	applyBoolDefault(&vm.Spec.MemoryAdvanced.HotAddEnabled, memory.HotAddEnabled, reset)
	applyBoolDefault(&vm.Spec.MemoryAdvanced.ReservationLockedToMax, memory.ReservationLockedToMax, reset)

	if value := vmopv1.ClassEnumDefault(cpu.LatencySensitivity); value != nil {
		level := vmopv1.VirtualMachineLatencySensitivityLevel(*value)
		vm.Spec.CPUAdvanced.LatencySensitivity = &level
	} else if reset {
		vm.Spec.CPUAdvanced.LatencySensitivity = nil
	}

	topology := cpu.Topology
	if topology == nil {
		topology = &vmopv1.VirtualMachineClassCPUTopologySpec{}
	}
	if vm.Spec.CPUAdvanced.Topology == nil {
		vm.Spec.CPUAdvanced.Topology = &vmopv1.VirtualMachineCPUTopologySpec{}
	}
	if value := vmopv1.ClassIntDefault(topology.CoresPerSocket); value != nil || reset {
		vm.Spec.CPUAdvanced.Topology.CoresPerSocket = value
	}
	if value := vmopv1.ClassIntDefault(topology.VNUMANodeCount); value != nil || reset {
		vm.Spec.CPUAdvanced.Topology.VNUMANodeCount = value
	}
	if vm.Spec.CPUAdvanced.Topology.CoresPerSocket == nil &&
		vm.Spec.CPUAdvanced.Topology.VNUMANodeCount == nil {

		vm.Spec.CPUAdvanced.Topology = nil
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

func applyBoolDefault(dst **bool, policy *vmopv1.BoolPolicy, reset bool) {
	if value := vmopv1.ClassBoolDefault(policy); value != nil || reset {
		*dst = value
	}
}
