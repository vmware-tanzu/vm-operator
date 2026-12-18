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
	// omitted from the zone status, and the message names it.
	VirtualMachineClassReasonNotCompliant = "NotCompliant"
)

// VirtualMachineClassZoneStatus is what a VM of the class can get in one
// zone. Each section uses the same type as the class spec and holds the
// resolved policy: the class spec, inherited from the parent class and
// clamped to the zone's hardware.
//
// A section is omitted when the class does not list it, or when its resolved
// policy is not valid, for example when a parent class bound excludes the
// class default. In the second case the zone's VirtualMachineClassCompatible
// condition is False with the reason NotCompliant. The status never keeps an
// earlier value for an omitted section.
//
// The denied lists of the reused types are always empty in status, because
// the resolved allowed lists already exclude denied values.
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
	CPU *ResourceQuantityRange `json:"cpu,omitempty"`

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
	Advanced *VirtualMachineClassAdvancedPolicy `json:"advanced,omitempty"`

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
