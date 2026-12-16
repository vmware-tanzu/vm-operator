// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// VirtualMachineClassConditionReady is the condition type that reports
	// whether the class, or the class in a zone, can be evaluated. On a zone
	// it is False when the class is not available in the zone.
	VirtualMachineClassConditionReady = "VirtualMachineClassReady"

	// VirtualMachineClassConditionCompatible is the condition type that
	// reports whether the class fits. On a zone it is False when the class does
	// not fit the zone's hardware, and its message names each failing field.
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
	// VirtualMachineClassReady and VirtualMachineClassCompatible. They are
	// display only.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// Hardware describes the resolved virtual hardware policy.
	// +optional
	Hardware *VirtualMachineClassHardware `json:"hardware,omitempty"`

	// Network describes the resolved network policy.
	// +optional
	Network *VirtualMachineClassNetwork `json:"network,omitempty"`

	// CPU is the resolved guest-visible vCPU count policy.
	// +optional
	CPU *ResourceQuantityRange `json:"cpu,omitempty"`

	// Memory is the resolved guest-visible memory policy, in bytes.
	// +optional
	Memory *ResourceQuantityRange `json:"memory,omitempty"`

	// Resources describes the resolved reservation and limit policy.
	// +optional
	Resources *VirtualMachineClassResources `json:"resources,omitempty"`

	// Advanced describes the resolved advanced VM configuration policy.
	// +optional
	Advanced *VirtualMachineClassAdvancedSpec `json:"advanced,omitempty"`

	// CPUAdvanced describes the resolved advanced CPU policy.
	// +optional
	CPUAdvanced *VirtualMachineClassCPUAdvancedSpec `json:"cpuAdvanced,omitempty"`

	// MemoryAdvanced describes the resolved advanced memory policy.
	// +optional
	MemoryAdvanced *VirtualMachineClassMemoryAdvancedSpec `json:"memoryAdvanced,omitempty"`

	// ReservedProfileName is the resolved reservation profile policy.
	// +optional
	ReservedProfileName *EnumPolicy `json:"reservedProfileName,omitempty"`
}
