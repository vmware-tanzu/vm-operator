// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// intersectCPUAdvanced narrows a by b. The topology ranges and the nested
// hardware virtualization and performance counter booleans have intersect
// rules. The other fields only follow the unlisted field rules of Intersect,
// and are not compliant when both sides list them.
func intersectCPUAdvanced(
	u unlisted,
	a, b *vmopv1.VirtualMachineClassCPUAdvancedPolicy) *vmopv1.VirtualMachineClassCPUAdvancedPolicy {

	const name = "cpuAdvanced"
	a, b, ok := openSection(u, a, b)
	if !ok {
		return intersectField[vmopv1.VirtualMachineClassCPUAdvancedPolicy](u, name, a, b, nil)
	}

	return &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
		Topology: intersectTopology(u, a.Topology, b.Topology),
		LatencySensitivity: intersectField[vmopv1.EnumPolicy](u, name+".latencySensitivity",
			a.LatencySensitivity, b.LatencySensitivity, nil),
		HotAddEnabled: intersectField[vmopv1.BoolPolicy](u, name+".hotAddEnabled",
			a.HotAddEnabled, b.HotAddEnabled, nil),
		IOMMUEnabled: intersectField[vmopv1.BoolPolicy](u, name+".iommuEnabled",
			a.IOMMUEnabled, b.IOMMUEnabled, nil),
		NestedHardwareVirtualizationEnabled: intersectField(u, name+".nestedHardwareVirtualizationEnabled",
			a.NestedHardwareVirtualizationEnabled, b.NestedHardwareVirtualizationEnabled, IntersectBool),
		PerformanceCountersEnabled: intersectField(u, name+".performanceCountersEnabled",
			a.PerformanceCountersEnabled, b.PerformanceCountersEnabled, IntersectBool),
		ReservationLockedToMax: intersectField[vmopv1.BoolPolicy](u, name+".reservationLockedToMax",
			a.ReservationLockedToMax, b.ReservationLockedToMax, nil),
	}
}

func intersectTopology(
	u unlisted,
	a, b *vmopv1.VirtualMachineClassCPUTopologyPolicy) *vmopv1.VirtualMachineClassCPUTopologyPolicy {

	const name = "cpuAdvanced.topology"
	a, b, ok := openSection(u, a, b)
	if !ok {
		return intersectField[vmopv1.VirtualMachineClassCPUTopologyPolicy](u, name, a, b, nil)
	}

	return &vmopv1.VirtualMachineClassCPUTopologyPolicy{
		CoresPerSocket: intersectField(u, name+".coresPerSocket",
			a.CoresPerSocket, b.CoresPerSocket, IntersectIntRange),
		VNUMANodeCount: intersectField(u, name+".vnumaNodeCount",
			a.VNUMANodeCount, b.VNUMANodeCount, IntersectIntRange),
		NUMAFixedAutoAffinityEnabled: intersectField[vmopv1.BoolPolicy](u, name+".numaFixedAutoAffinityEnabled",
			a.NUMAFixedAutoAffinityEnabled, b.NUMAFixedAutoAffinityEnabled, nil),
	}
}

// intersectMemoryAdvanced applies the unlisted field rules of Intersect to each
// field. The fields have no intersect rule yet, so one that both sides list is
// not compliant.
func intersectMemoryAdvanced(
	u unlisted,
	a, b *vmopv1.VirtualMachineClassMemoryAdvancedPolicy) *vmopv1.VirtualMachineClassMemoryAdvancedPolicy {

	const name = "memoryAdvanced"
	a, b, ok := openSection(u, a, b)
	if !ok {
		return intersectField[vmopv1.VirtualMachineClassMemoryAdvancedPolicy](u, name, a, b, nil)
	}

	return &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
		HotAddEnabled: intersectField[vmopv1.BoolPolicy](u, name+".hotAddEnabled",
			a.HotAddEnabled, b.HotAddEnabled, nil),
		ReservationLockedToMax: intersectField[vmopv1.BoolPolicy](u, name+".reservationLockedToMax",
			a.ReservationLockedToMax, b.ReservationLockedToMax, nil),
	}
}

// IntersectBool returns a narrowed by b. Only a fixed b, one that cannot be
// overridden, sets a limit: it permits only its default. A default of a that
// differs is not compliant. Otherwise the result is fixed to b's default. This
// is reported as narrowed when a permitted the other value, but not when a is
// empty, because a asked for nothing specific. A nil a gives nil, and a nil b
// gives a copy of a.
func IntersectBool(
	field string,
	a, b *vmopv1.BoolPolicy,
	issues *ComplianceIssues) *vmopv1.BoolPolicy {

	if a == nil {
		return nil
	}
	if !fixed(b) {
		return a.DeepCopy()
	}
	if a.Default != nil && *a.Default != *b.Default {
		issues.notCompliantf(field, "default %t is not supported", *a.Default)
		return nil
	}
	if !fixed(a) && *a != (vmopv1.BoolPolicy{}) {
		issues.exceedsLimitsf(field, "narrowed to %t only", *b.Default)
	}
	return b.DeepCopy()
}

// fixed reports whether p permits only its default.
func fixed(p *vmopv1.BoolPolicy) bool {
	return p != nil && p.Default != nil && p.AllowOverride != nil && !*p.AllowOverride
}
