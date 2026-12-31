// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmopv1

import (
	"slices"

	"k8s.io/apimachinery/pkg/api/resource"

	vimtypes "github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

// minVMHardwareVersion is the lowest value the VM schema accepts for
// spec.minHardwareVersion.
const minVMHardwareVersion = 13

// ApplyClassDefaults writes the class's defaults into the fields the VM leaves
// unset. It never overwrites a value the VM has.
//
// A default that would make the VM invalid next to the values the VM already
// has is skipped, which leaves the VM as it would be without this function.
// It never rejects a VM: admission does that.
//
// The vGPU, Dynamic DirectPath I/O and reserved profile defaults are applied
// by ApplyClassDeferredDefaults. Boot options and network interfaces are not
// applied.
func ApplyClassDefaults(
	vm *vmopv1.VirtualMachine,
	class *vmopv1.VirtualMachineClassSpec) {

	applyClassSizeDefaults(vm, class)
	applyClassMemoryAdvancedDefaults(vm, class.MemoryAdvanced)
	applyClassMemoryResourceDefaults(vm, class.Resources)
	applyClassCPUResourceDefaults(vm, class.Resources)
	// Latency sensitivity depends on the reservations applied above.
	applyClassCPUAdvancedDefaults(vm, class.CPUAdvanced)
	applyClassAdvancedDefaults(vm, class.Advanced)
	applyClassHardwareVersionDefault(vm, class)
}

// ApplyClassDeferredDefaults writes the class's vGPU, Dynamic DirectPath I/O
// and reserved profile defaults into the fields the VM leaves unset.
//
// The mutation webhook must not call this until the validation webhook accepts
// these VM fields and the provider honors them. Until then the validator
// rejects any new value in them.
func ApplyClassDeferredDefaults(
	vm *vmopv1.VirtualMachine,
	class *vmopv1.VirtualMachineClassSpec) {

	applyClassVGPUDefaults(vm, class.Hardware.VGPUs)
	applyClassDirectPathDefaults(vm, class.Hardware.DynamicDirectPathIODevices)

	if vm.Spec.ReservedProfileName == nil {
		if name := vmopv1.ClassProfileDefault(class.ReservedProfileName); name != "" {
			vm.Spec.ReservedProfileName = &name
		}
	}
}

func applyClassSizeDefaults(
	vm *vmopv1.VirtualMachine,
	class *vmopv1.VirtualMachineClassSpec) {

	if vm.Spec.CPU == nil {
		if cpu := vmopv1.ClassIntDefault(class.CPU); cpu != nil && *cpu > 0 {
			vm.Spec.CPU = cpu
		}
	}
	if vm.Spec.Memory == nil {
		if mem := vmopv1.ClassResourceNonZeroDefault(class.Memory); mem != nil && mem.Sign() > 0 {
			vm.Spec.Memory = mem
		}
	}
}

func applyClassMemoryAdvancedDefaults(
	vm *vmopv1.VirtualMachine,
	class *vmopv1.VirtualMachineClassMemoryAdvancedPolicy) {

	if class == nil {
		return
	}

	current := ptr.Deref(vm.Spec.MemoryAdvanced)

	if current.HotAddEnabled == nil {
		if v := vmopv1.ClassBoolDefault(class.HotAddEnabled); v != nil {
			memoryAdvanced(vm).HotAddEnabled = v
		}
	}

	if current.ReservationLockedToMax == nil {
		v := vmopv1.ClassBoolDefault(class.ReservationLockedToMax)
		if v != nil && (!*v || canLockMemoryReservation(vm)) {
			memoryAdvanced(vm).ReservationLockedToMax = v
		}
	}
}

// canLockMemoryReservation returns false when the VM has a memory request, or
// a memory limit below its size, either of which is invalid with the lock.
func canLockMemoryReservation(vm *vmopv1.VirtualMachine) bool {
	if memoryRequest(vm) != nil {
		return false
	}
	limit := memoryLimit(vm)
	return limit == nil || vm.Spec.Memory == nil || limit.Cmp(*vm.Spec.Memory) >= 0
}

func applyClassMemoryResourceDefaults(
	vm *vmopv1.VirtualMachine,
	class vmopv1.VirtualMachineClassResources) {

	locked := ptr.Deref(ptr.Deref(vm.Spec.MemoryAdvanced).ReservationLockedToMax)

	// The limit goes first so that a request default is checked against it.
	if memoryLimit(vm) == nil {
		limit := vmopv1.ClassResourceNonZeroDefault(class.Limits.Memory)
		request := memoryRequest(vm)
		switch {
		case limit == nil || limit.Sign() < 0:
		case request != nil && request.Cmp(*limit) > 0:
		case locked && vm.Spec.Memory != nil && vm.Spec.Memory.Cmp(*limit) > 0:
		default:
			limits(vm).Memory = limit
		}
	}

	if memoryRequest(vm) == nil && !locked {
		request := vmopv1.ClassResourceNonZeroDefault(class.Requests.Memory)
		limit := memoryLimit(vm)
		switch {
		case request == nil || request.Sign() < 0:
		case vm.Spec.Memory != nil && request.Cmp(*vm.Spec.Memory) > 0:
		case limit != nil && request.Cmp(*limit) > 0:
		default:
			requests(vm).Memory = request
		}
	}
}

// memoryRequest returns the VM's memory request, or nil when unset.
func memoryRequest(vm *vmopv1.VirtualMachine) *resource.Quantity {
	return ptr.Deref(ptr.Deref(vm.Spec.Resources).Requests).Memory
}

// memoryLimit returns the VM's memory limit, or nil when it is unset or the -1
// unlimited value.
func memoryLimit(vm *vmopv1.VirtualMachine) *resource.Quantity {
	limit := ptr.Deref(ptr.Deref(vm.Spec.Resources).Limits).Memory
	if limit != nil && limit.Sign() < 0 {
		return nil
	}
	return limit
}

func applyClassCPUResourceDefaults(
	vm *vmopv1.VirtualMachine,
	class vmopv1.VirtualMachineClassResources) {

	if ptr.Deref(ptr.Deref(vm.Spec.Resources).Limits).CPUFrequency == nil {
		if r := class.Limits.CPUFrequency; r != nil {
			limit, ok := r.Default.MHzValue()
			request, hasRequest := cpuRequestMHz(vm)
			if ok && limit > 0 && (!hasRequest || request <= limit) {
				limits(vm).CPUFrequency = ptr.To(*r.Default)
			}
		}
	}

	if ptr.Deref(ptr.Deref(vm.Spec.Resources).Requests).CPUFrequency == nil {
		if r := class.Requests.CPUFrequency; r != nil {
			request, ok := r.Default.MHzValue()
			limit, hasLimit := ptr.Deref(ptr.Deref(vm.Spec.Resources).Limits).CPUFrequency.MHzValue()
			if ok && (!hasLimit || request <= limit) {
				requests(vm).CPUFrequency = ptr.To(*r.Default)
			}
		}
	}
}

func cpuRequestMHz(vm *vmopv1.VirtualMachine) (int64, bool) {
	return ptr.Deref(ptr.Deref(vm.Spec.Resources).Requests).CPUFrequency.MHzValue()
}

func applyClassCPUAdvancedDefaults(
	vm *vmopv1.VirtualMachine,
	class *vmopv1.VirtualMachineClassCPUAdvancedPolicy) {

	if class == nil {
		return
	}

	current := ptr.Deref(vm.Spec.CPUAdvanced)

	for _, f := range []struct {
		current *bool
		policy  *vmopv1.BoolPolicy
		set     func(*vmopv1.VirtualMachineCPUAdvancedSpec, *bool)
	}{
		{current.HotAddEnabled, class.HotAddEnabled,
			func(s *vmopv1.VirtualMachineCPUAdvancedSpec, v *bool) { s.HotAddEnabled = v }},
		{current.NestedHardwareVirtualizationEnabled, class.NestedHardwareVirtualizationEnabled,
			func(s *vmopv1.VirtualMachineCPUAdvancedSpec, v *bool) { s.NestedHardwareVirtualizationEnabled = v }},
		{current.PerformanceCountersEnabled, class.PerformanceCountersEnabled,
			func(s *vmopv1.VirtualMachineCPUAdvancedSpec, v *bool) { s.PerformanceCountersEnabled = v }},
	} {
		if f.current == nil {
			if v := vmopv1.ClassBoolDefault(f.policy); v != nil {
				f.set(cpuAdvanced(vm), v)
			}
		}
	}

	// vIOMMU requires EFI firmware.
	if current.IOMMUEnabled == nil {
		v := vmopv1.ClassBoolDefault(class.IOMMUEnabled)
		bios := ptr.Deref(vm.Spec.BootOptions).Firmware == vmopv1.VirtualMachineBootOptionsFirmwareTypeBIOS
		if v != nil && (!*v || !bios) {
			cpuAdvanced(vm).IOMMUEnabled = v
		}
	}

	applyClassTopologyDefaults(vm, class.Topology)

	if current.LatencySensitivity == nil {
		if v := vmopv1.ClassEnumDefault(class.LatencySensitivity); v != nil {
			level := vmopv1.VirtualMachineLatencySensitivityLevel(*v)
			if level == vmopv1.VirtualMachineLatencySensitivityNormal || hasFullReservation(vm) {
				cpuAdvanced(vm).LatencySensitivity = &level
			}
		}
	}
}

// hasFullReservation returns true when the VM meets the reservations that high
// latency sensitivity requires.
func hasFullReservation(vm *vmopv1.VirtualMachine) bool {
	mhz, ok := cpuRequestMHz(vm)
	return ok && mhz > 0 && FullMemReservationSpecMet(vm)
}

func applyClassTopologyDefaults(
	vm *vmopv1.VirtualMachine,
	class *vmopv1.VirtualMachineClassCPUTopologyPolicy) {

	if class == nil {
		return
	}

	current := ptr.Deref(ptr.Deref(vm.Spec.CPUAdvanced).Topology)
	cpu := ptr.Deref(vm.Spec.CPU)

	// A default of 0 means auto, which is what an unset field already means.
	coresPerSocket := ptr.Deref(current.CoresPerSocket)
	if current.CoresPerSocket == nil {
		v := vmopv1.ClassIntDefault(class.CoresPerSocket)
		if v != nil && *v > 0 && cpu%*v == 0 {
			topology(vm).CoresPerSocket = v
			coresPerSocket = *v
		}
	}

	if current.VNUMANodeCount == nil && coresPerSocket > 0 {
		v := vmopv1.ClassIntDefault(class.VNUMANodeCount)
		if v != nil && *v > 0 && cpu%*v == 0 {
			perNode := cpu / *v
			if cpu == 0 || perNode%coresPerSocket == 0 || coresPerSocket%perNode == 0 {
				topology(vm).VNUMANodeCount = v
			}
		}
	}
}

func applyClassAdvancedDefaults(
	vm *vmopv1.VirtualMachine,
	class *vmopv1.VirtualMachineClassAdvancedPolicy) {

	if class == nil {
		return
	}

	current := ptr.Deref(vm.Spec.Advanced)

	for _, f := range []struct {
		current *bool
		policy  *vmopv1.BoolPolicy
		set     func(*vmopv1.VirtualMachineAdvancedSpec, *bool)
	}{
		{current.PreferHTEnabled, class.PreferHTEnabled,
			func(s *vmopv1.VirtualMachineAdvancedSpec, v *bool) { s.PreferHTEnabled = v }},
		{current.HugePages1GEnabled, class.HugePages1GEnabled,
			func(s *vmopv1.VirtualMachineAdvancedSpec, v *bool) { s.HugePages1GEnabled = v }},
		{current.TimeTrackerLowLatencyEnabled, class.TimeTrackerLowLatencyEnabled,
			func(s *vmopv1.VirtualMachineAdvancedSpec, v *bool) { s.TimeTrackerLowLatencyEnabled = v }},
		{current.CPUAffinityExclusiveNoStatsEnabled, class.CPUAffinityExclusiveNoStatsEnabled,
			func(s *vmopv1.VirtualMachineAdvancedSpec, v *bool) { s.CPUAffinityExclusiveNoStatsEnabled = v }},
		{current.VMXSwapEnabled, class.VMXSwapEnabled,
			func(s *vmopv1.VirtualMachineAdvancedSpec, v *bool) { s.VMXSwapEnabled = v }},
	} {
		if f.current == nil {
			if v := vmopv1.ClassBoolDefault(f.policy); v != nil {
				f.set(advanced(vm), v)
			}
		}
	}

	if p := class.ChangeBlockTracking; p != nil && p.Default != nil &&
		current.ChangeBlockTracking == nil {

		advanced(vm).ChangeBlockTracking = ptr.To(*p.Default)
	}

	if p := class.BootDiskCapacity; p != nil && p.Default != nil &&
		current.BootDiskCapacity == nil &&
		p.Default.Sign() > 0 && p.Default.Value()%(1024*1024) == 0 {

		advanced(vm).BootDiskCapacity = ptr.To(p.Default.DeepCopy())
	}

	if p := class.DefaultVolumeProvisioningMode; p != nil && p.Default != "" &&
		current.DefaultVolumeProvisioningMode == "" {

		advanced(vm).DefaultVolumeProvisioningMode = p.Default
	}

	if p := class.PNUMANodeAffinity; p != nil && p.Default != nil &&
		current.PNUMANodeAffinity == nil {

		advanced(vm).PNUMANodeAffinity = slices.Clone(*p.Default)
	}

	// An explicit list, even an empty one, is never merged into.
	if p := class.ExtraConfig; p != nil && current.ExtraConfig == nil {
		if values := classExtraConfigForVM(p.Default); len(values) > 0 {
			advanced(vm).ExtraConfig = values
		}
	}
}

// classExtraConfigForVM returns the class's default extraConfig without the
// keys a VM may not set in spec.advanced.extraConfig.
func classExtraConfigForVM(in []vmopv1common.KeyValuePair) []vmopv1common.KeyValuePair {
	var out []vmopv1common.KeyValuePair
	firstClass := AdvancedVMXKeyMap()
	for _, kv := range in {
		if _, ok := firstClass[kv.Key]; ok ||
			IsSystemReservedExtraConfigKey(kv.Key) ||
			IsEthernetDeviceKey(kv.Key) {

			continue
		}
		out = append(out, kv)
	}
	return out
}

func applyClassHardwareVersionDefault(
	vm *vmopv1.VirtualMachine,
	class *vmopv1.VirtualMachineClassSpec) {

	v := vmopv1.ClassHardwareVersionDefault(class)
	if vm.Spec.MinHardwareVersion == 0 &&
		v >= minVMHardwareVersion &&
		v <= int32(vimtypes.MaxValidHardwareVersion) {

		vm.Spec.MinHardwareVersion = v
	}
}

func applyClassVGPUDefaults(
	vm *vmopv1.VirtualMachine,
	class *vmopv1.VGPUDeviceListPolicy) {

	if class == nil || len(class.Default) == 0 ||
		ptr.Deref(vm.Spec.Hardware).VGPUs != nil {

		return
	}

	hw := hardware(vm)
	for _, d := range class.Default {
		var enableUVM *bool
		if d.EnableUVM != nil {
			enableUVM = ptr.To(*d.EnableUVM)
		}
		hw.VGPUs = append(hw.VGPUs, vmopv1.VirtualMachineVGPUDevice{
			Name:        d.Name,
			ProfileName: d.ProfileName,
			Type:        d.Type,
			EnableUVM:   enableUVM,
		})
	}
}

func applyClassDirectPathDefaults(
	vm *vmopv1.VirtualMachine,
	class *vmopv1.DynamicDirectPathIODeviceListPolicy) {

	if class == nil || len(class.Default) == 0 ||
		ptr.Deref(vm.Spec.Hardware).DynamicDirectPathIODevices != nil {

		return
	}

	hw := hardware(vm)
	for _, d := range class.Default {
		hw.DynamicDirectPathIODevices = append(hw.DynamicDirectPathIODevices,
			vmopv1.VirtualMachineDynamicDirectPathIODevice{
				Name:        d.Name,
				VendorID:    ptr.To(d.VendorID),
				DeviceID:    ptr.To(d.DeviceID),
				CustomLabel: d.CustomLabel,
			})
	}
}

// The helpers below return a section of the VM spec, creating it on first use,
// so that a section without a default stays unset.

func resources(vm *vmopv1.VirtualMachine) *vmopv1.VirtualMachineResourcesSpec {
	if vm.Spec.Resources == nil {
		vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{}
	}
	return vm.Spec.Resources
}

func requests(vm *vmopv1.VirtualMachine) *vmopv1.VirtualMachineResourceQuantity {
	r := resources(vm)
	if r.Requests == nil {
		r.Requests = &vmopv1.VirtualMachineResourceQuantity{}
	}
	return r.Requests
}

func limits(vm *vmopv1.VirtualMachine) *vmopv1.VirtualMachineResourceQuantity {
	r := resources(vm)
	if r.Limits == nil {
		r.Limits = &vmopv1.VirtualMachineResourceQuantity{}
	}
	return r.Limits
}

func memoryAdvanced(vm *vmopv1.VirtualMachine) *vmopv1.VirtualMachineMemoryAdvancedSpec {
	if vm.Spec.MemoryAdvanced == nil {
		vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{}
	}
	return vm.Spec.MemoryAdvanced
}

func cpuAdvanced(vm *vmopv1.VirtualMachine) *vmopv1.VirtualMachineCPUAdvancedSpec {
	if vm.Spec.CPUAdvanced == nil {
		vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{}
	}
	return vm.Spec.CPUAdvanced
}

func topology(vm *vmopv1.VirtualMachine) *vmopv1.VirtualMachineCPUTopologySpec {
	c := cpuAdvanced(vm)
	if c.Topology == nil {
		c.Topology = &vmopv1.VirtualMachineCPUTopologySpec{}
	}
	return c.Topology
}

func advanced(vm *vmopv1.VirtualMachine) *vmopv1.VirtualMachineAdvancedSpec {
	if vm.Spec.Advanced == nil {
		vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{}
	}
	return vm.Spec.Advanced
}

func hardware(vm *vmopv1.VirtualMachine) *vmopv1.VirtualMachineHardwareSpec {
	if vm.Spec.Hardware == nil {
		vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
	}
	return vm.Spec.Hardware
}
