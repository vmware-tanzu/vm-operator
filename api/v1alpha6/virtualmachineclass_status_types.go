// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// VirtualMachineClassConditionReady is the condition type that reports
	// whether the class is available. On a zone it is False when the class is
	// not available in the zone. On the class it is True when the class can
	// be evaluated and is available in every zone it covers. It is False when
	// the class cannot be evaluated, for example when its parent is missing,
	// or when at least one zone does not have the class. The message names
	// the zones. It does not include VirtualMachineClassCompatible.
	VirtualMachineClassConditionReady = "VirtualMachineClassReady"

	// VirtualMachineClassConditionCompatible is the condition type that
	// reports whether what the class asks for is what a VM gets in a zone. It
	// is only set on a zone. It is False when any part of the class cannot be
	// delivered in the zone, within its parent, for any reason, for example a
	// default device the zone lacks, a bound above the zone's hardware, or a
	// bound that exceeds the parent's and is clamped. Its message names each
	// failing field. A section that is clamped still shows the clamped limits.
	// The condition is the latest observation: it turns False when the
	// parent or the zone changes, and True again when the difference goes
	// away.
	VirtualMachineClassConditionCompatible = "VirtualMachineClassCompatible"

	// VirtualMachineClassReasonNotCompliant is the reason for a False
	// VirtualMachineClassCompatible condition on a zone when one or more
	// sections cannot be resolved to a valid policy. Each such section is
	// omitted from the zone status, and the message names it. It takes
	// precedence over VirtualMachineClassReasonNarrowed.
	VirtualMachineClassReasonNotCompliant = "NotCompliant"

	// VirtualMachineClassReasonNarrowed is the reason for a False
	// VirtualMachineClassCompatible condition on a zone when every section is
	// valid but at least one is narrower than the class asks, for example a
	// bound above the zone's hardware or a device the zone lacks. The section
	// shows the narrowed policy, and the message names each narrowed field.
	VirtualMachineClassReasonNarrowed = "Narrowed"

	// VirtualMachineClassReasonNotAvailable is the reason for a False
	// VirtualMachineClassReady condition on a zone that is outside the class
	// or outside the namespace.
	VirtualMachineClassReasonNotAvailable = "NotAvailable"

	// VirtualMachineClassReasonZoneNotReady is the reason for a False
	// VirtualMachineClassReady condition on a zone whose hardware cannot be
	// read yet, for example when it has no ConfigTarget.
	VirtualMachineClassReasonZoneNotReady = "ZoneNotReady"

	// VirtualMachineClassReasonZonesNotReady is the reason for a False
	// VirtualMachineClassReady condition on the class when at least one zone
	// is not ready. The message names the zones.
	VirtualMachineClassReasonZonesNotReady = "ZonesNotReady"

	// VirtualMachineClassReasonEvaluationFailed is the reason for a False
	// VirtualMachineClassReady condition on the class when the class cannot
	// be evaluated, for example on a transient error. The zones keep their
	// earlier value and status.observedGeneration is not changed.
	VirtualMachineClassReasonEvaluationFailed = "EvaluationFailed"
)

// VirtualMachineClassZoneStatus is what a VM of the class can get in one
// zone. Each section has the same form as in the class spec and holds the
// resolved policy: the class spec, inherited from the parent class and
// clamped to the zone's hardware.
//
// A section is omitted when the class does not list it, or when its resolved
// policy is not valid, for example when a parent class bound excludes the
// class default. In the second case the zone's VirtualMachineClassCompatible
// condition is False with the reason NotCompliant. The status never keeps an
// earlier value for an omitted section.
//
// The denied lists are always empty in status, because the resolved allowed
// lists already exclude denied values.
type VirtualMachineClassZoneStatus struct {
	// Name is the name of the zone.
	Name string `json:"name"`

	// Conditions describes the observed conditions of the class in the zone:
	// VirtualMachineClassReady (the class is available in the zone) and
	// VirtualMachineClassCompatible (the class is deliverable in the zone).
	// VirtualMachineClassCompatible is not set when the class is not
	// available in the zone. The conditions are display only.
	// If unset, no conditions have been reported for the zone.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// Hardware describes the resolved virtual hardware policy.
	// If unset, the class does not list this section, or its resolved policy
	// is not valid in the zone.
	// +optional
	Hardware *VirtualMachineClassHardware `json:"hardware,omitempty"`

	// Network describes the resolved network policy.
	// If unset, the class does not list this section, or its resolved policy
	// is not valid in the zone.
	// +optional
	Network *VirtualMachineClassNetwork `json:"network,omitempty"`

	// CPU is the resolved guest-visible vCPU count policy.
	// If unset, the class does not list this section, or its resolved policy
	// is not valid in the zone.
	// +optional
	CPU *IntRange `json:"cpu,omitempty"`

	// Memory is the resolved guest-visible memory policy, in bytes.
	// If unset, the class does not list this section, or its resolved policy
	// is not valid in the zone.
	// +optional
	Memory *ResourceQuantityRange `json:"memory,omitempty"`

	// Resources describes the resolved reservation and limit policy.
	// If unset, the class does not list this section, or its resolved policy
	// is not valid in the zone.
	// +optional
	Resources *VirtualMachineClassResources `json:"resources,omitempty"`

	// Advanced describes the resolved advanced VM configuration policy.
	// If unset, the class does not list this section, or its resolved policy
	// is not valid in the zone.
	// +optional
	Advanced *VirtualMachineClassZoneAdvancedPolicy `json:"advanced,omitempty"`

	// CPUAdvanced describes the resolved advanced CPU policy.
	// If unset, the class does not list this section, or its resolved policy
	// is not valid in the zone.
	// +optional
	CPUAdvanced *VirtualMachineClassCPUAdvancedPolicy `json:"cpuAdvanced,omitempty"`

	// MemoryAdvanced describes the resolved advanced memory policy.
	// If unset, the class does not list this section, or its resolved policy
	// is not valid in the zone.
	// +optional
	MemoryAdvanced *VirtualMachineClassMemoryAdvancedPolicy `json:"memoryAdvanced,omitempty"`

	// ReservedProfileName is the resolved reservation profile policy.
	// If unset, the class does not list this section, or its resolved policy
	// is not valid in the zone.
	// +optional
	ReservedProfileName *EnumPolicy `json:"reservedProfileName,omitempty"`
}

// VirtualMachineClassZoneAdvancedPolicy is the advanced VM configuration
// policy of a class in one zone. It holds the advanced settings that bound a
// VM. A setting for which the class only supplies a default is not reported,
// and neither is extraConfig, whose keys are not a finite list.
type VirtualMachineClassZoneAdvancedPolicy struct {
	// PreferHTEnabled prefers hyperthreads of the same physical core.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	PreferHTEnabled *BoolPolicy `json:"preferHtEnabled,omitempty"`

	// HugePages1GEnabled enables 1 GB huge-page memory backing.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	HugePages1GEnabled *BoolPolicy `json:"hugePages1GEnabled,omitempty"`

	// TimeTrackerLowLatencyEnabled enables low-latency time tracking.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	TimeTrackerLowLatencyEnabled *BoolPolicy `json:"timeTrackerLowLatencyEnabled,omitempty"`

	// CPUAffinityExclusiveNoStatsEnabled disables per-VM CPU accounting.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	CPUAffinityExclusiveNoStatsEnabled *BoolPolicy `json:"cpuAffinityExclusiveNoStatsEnabled,omitempty"`

	// VMXSwapEnabled permits swapping the VMX process's memory.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	VMXSwapEnabled *BoolPolicy `json:"vmxSwapEnabled,omitempty"`

	// PNUMANodeAffinity pins the VM to physical NUMA node IDs.
	// If unset, the class lists no physical NUMA node affinity, so it supplies
	// no default and unlistedFieldPolicy decides whether a VM may set one.
	// +optional
	PNUMANodeAffinity *Int32ListPolicy `json:"pnumaNodeAffinity,omitempty"`
}
