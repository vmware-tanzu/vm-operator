// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// Intersect returns the policy fields of a narrowed by b, and how the result
// differs from a. The result keeps a's unlistedFieldPolicy. Fields that are
// not policies, such as configSpec, are not set.
//
// A field that one side does not list follows that side's
// unlistedFieldPolicy:
//
//   - a does not list it: under Deny the field is omitted. Under Allow it is
//     treated as {} and narrowed by b. This is also done for each field of a
//     section.
//   - b does not list it: under Allow b sets no limit and a's value is kept.
//     Under Deny the field is closed, so a value from a is not compliant.
//
// The result is Deny when either side is, so a field that b closes stays
// closed.
//
// A field for which a class only supplies a default (hardware.instanceStorage,
// bootOptions and three fields of advanced) keeps a's value. Any other field
// that is not in the result is one that a VM cannot set, or is not compliant.
//
// b's defaults are not used, except that a fixed boolean of b permits only
// its default, and b's device counts are not applied. Fields with no
// intersect rule yet (network.interfaces, the cpuAdvanced fields other than
// the topology ranges, nested hardware virtualization and performance counters,
// memoryAdvanced, reservedProfileName, extraConfig and the advanced booleans)
// are not compliant when both sides list them. A zone and the hardware
// version options never list them, so this only matters for a parent class
// (Milestone 2).
func Intersect(a, b *vmopv1.VirtualMachineClassSpec) (vmopv1.VirtualMachineClassSpec, ComplianceIssues) {
	var (
		out    vmopv1.VirtualMachineClassSpec
		issues ComplianceIssues
		u      = unlisted{
			a:      a.UnlistedFieldPolicy == vmopv1.UnlistedFieldPolicyAllow,
			b:      b.UnlistedFieldPolicy == vmopv1.UnlistedFieldPolicyAllow,
			issues: &issues,
		}
	)

	// A field b closes is omitted from out, so out must close unlisted fields
	// too, or a later check would read the omitted field as open.
	out.UnlistedFieldPolicy = a.UnlistedFieldPolicy
	if u.a && !u.b {
		out.UnlistedFieldPolicy = b.UnlistedFieldPolicy
	}

	out.CPU = intersectField(u, "cpu", a.CPU, b.CPU, IntersectIntRange)
	out.Memory = intersectField(u, "memory", a.Memory, b.Memory, IntersectQuantityRange)

	out.Hardware.Version = intersectField(u, "hardware.version",
		a.Hardware.Version, b.Hardware.Version, IntersectIntRange)
	out.Hardware.VGPUs = intersectField(u, "hardware.vGPUs",
		a.Hardware.VGPUs, b.Hardware.VGPUs, IntersectVGPUs)
	out.Hardware.DynamicDirectPathIODevices = intersectField(u, "hardware.dynamicDirectPathIODevices",
		a.Hardware.DynamicDirectPathIODevices, b.Hardware.DynamicDirectPathIODevices,
		IntersectDirectPathIODevices)
	out.Hardware.InstanceStorage = a.Hardware.InstanceStorage.DeepCopy()

	out.Network.Interfaces = intersectField[vmopv1.NetworkInterfaceListPolicy](u, "network.interfaces",
		a.Network.Interfaces, b.Network.Interfaces, nil)

	ar, br := &a.Resources, &b.Resources
	out.Resources.Requests.CPUFrequency = intersectField(u, "resources.requests.cpuFrequency",
		ar.Requests.CPUFrequency, br.Requests.CPUFrequency, IntersectCPUFrequencyRange)
	out.Resources.Requests.Memory = intersectField(u, "resources.requests.memory",
		ar.Requests.Memory, br.Requests.Memory, IntersectQuantityRange)
	out.Resources.Limits.CPUFrequency = intersectField(u, "resources.limits.cpuFrequency",
		ar.Limits.CPUFrequency, br.Limits.CPUFrequency, IntersectCPUFrequencyRange)
	out.Resources.Limits.Memory = intersectField(u, "resources.limits.memory",
		ar.Limits.Memory, br.Limits.Memory, IntersectQuantityRange)

	out.Advanced = intersectAdvanced(u, a.Advanced, b.Advanced)

	out.CPUAdvanced = intersectCPUAdvanced(u, a.CPUAdvanced, b.CPUAdvanced)
	out.MemoryAdvanced = intersectMemoryAdvanced(u, a.MemoryAdvanced, b.MemoryAdvanced)
	out.BootOptions = a.BootOptions.DeepCopy()
	out.ReservedProfileName = intersectField[vmopv1.EnumPolicy](u, "reservedProfileName",
		a.ReservedProfileName, b.ReservedProfileName, nil)

	return out, issues
}

// openSection returns the two sides of a section of fields so that the fields can
// be intersected one by one. A side that does not list the section and permits
// unlisted fields has an empty one. It returns the sides as they are and false
// when a side does not list the section and closes unlisted fields.
func openSection[T any](u unlisted, a, b *T) (*T, *T, bool) {
	if a == nil && !u.a || b == nil && !u.b {
		return a, b, false
	}
	if a == nil {
		a = new(T)
	}
	if b == nil {
		b = new(T)
	}
	return a, b, true
}

func intersectAdvanced(
	u unlisted,
	a, b *vmopv1.VirtualMachineClassAdvancedPolicy) *vmopv1.VirtualMachineClassAdvancedPolicy {

	if a == nil {
		if !u.a {
			return nil
		}
		a = &vmopv1.VirtualMachineClassAdvancedPolicy{}
	}
	if b == nil {
		b = &vmopv1.VirtualMachineClassAdvancedPolicy{}
	}

	bools := func(name string, a, b *vmopv1.BoolPolicy) *vmopv1.BoolPolicy {
		return intersectField[vmopv1.BoolPolicy](u, "advanced."+name, a, b, nil)
	}

	// A list b does not list still needs a's denied values taken out of its
	// allowed values.
	pnuma := b.PNUMANodeAffinity
	if pnuma == nil && u.b {
		pnuma = &vmopv1.Int32ListPolicy{}
	}

	return &vmopv1.VirtualMachineClassAdvancedPolicy{
		PreferHTEnabled:    bools("preferHtEnabled", a.PreferHTEnabled, b.PreferHTEnabled),
		HugePages1GEnabled: bools("hugePages1GEnabled", a.HugePages1GEnabled, b.HugePages1GEnabled),
		TimeTrackerLowLatencyEnabled: bools("timeTrackerLowLatencyEnabled",
			a.TimeTrackerLowLatencyEnabled, b.TimeTrackerLowLatencyEnabled),
		CPUAffinityExclusiveNoStatsEnabled: bools("cpuAffinityExclusiveNoStatsEnabled",
			a.CPUAffinityExclusiveNoStatsEnabled, b.CPUAffinityExclusiveNoStatsEnabled),
		VMXSwapEnabled: bools("vmxSwapEnabled", a.VMXSwapEnabled, b.VMXSwapEnabled),
		PNUMANodeAffinity: intersectField(u, "advanced.pnumaNodeAffinity",
			a.PNUMANodeAffinity, pnuma, IntersectInt32List),
		ExtraConfig: intersectField[vmopv1.ExtraConfigListPolicy](u, "advanced.extraConfig",
			a.ExtraConfig, b.ExtraConfig, nil),
		ChangeBlockTracking:           a.ChangeBlockTracking.DeepCopy(),
		BootDiskCapacity:              a.BootDiskCapacity.DeepCopy(),
		DefaultVolumeProvisioningMode: a.DefaultVolumeProvisioningMode.DeepCopy(),
	}
}

// unlisted is the unlistedFieldPolicy of each side.
type unlisted struct {
	a, b   bool
	issues *ComplianceIssues
}

// intersectField applies the unlisted field rules of Intersect to one field, and calls
// both when both sides list it. A nil both means the field has no intersect
// rule yet.
func intersectField[T any, P interface {
	*T
	DeepCopy() *T
}](
	u unlisted,
	name string,
	a, b P,
	both func(string, P, P, *ComplianceIssues) P) P {

	if a == nil {
		if !u.a {
			return nil
		}
		a = P(new(T))
		if b == nil {
			if u.b {
				return a
			}
			return nil
		}
	}
	if b == nil {
		if u.b {
			return P(a.DeepCopy())
		}
		u.issues.notCompliantf(name, "is not allowed")
		return nil
	}
	if both == nil {
		u.issues.notCompliantf(name, "cannot be intersected yet")
		return nil
	}
	return both(name, a, b, u.issues)
}
