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

	// VirtualMachineClassReasonResourcesNotAvailable is the reason for a
	// False VirtualMachineClassReady condition on a zone whose resources
	// cannot be read, for example when the zone has no resources or they are
	// not read yet. The message does not name the infrastructure.
	VirtualMachineClassReasonResourcesNotAvailable = "ResourcesNotAvailable"

	// VirtualMachineClassReasonZonesNotReady is the reason for a False
	// VirtualMachineClassReady condition on the class when at least one zone
	// is not ready. The message names the zones.
	VirtualMachineClassReasonZonesNotReady = "ZonesNotReady"

	// VirtualMachineClassReasonEvaluationFailed is the reason for a False
	// VirtualMachineClassReady condition on the class when the class cannot
	// be evaluated, for example on a transient error. The message does not
	// carry the error. The zones keep their earlier value and
	// status.observedGeneration is not changed.
	VirtualMachineClassReasonEvaluationFailed = "EvaluationFailed"

	// VirtualMachineClassReasonParentCycle is the reason for a False
	// VirtualMachineClassReady condition on the class when its chain of parent
	// classes leads back to the class. The message names the chain.
	VirtualMachineClassReasonParentCycle = "ParentCycle"

	// VirtualMachineClassReasonParentNotFound is the reason for a False
	// VirtualMachineClassReady condition on the class when a class in its
	// chain of parent classes does not exist in the system namespace. The
	// message names the parent. The class is not treated as unbounded: new VMs
	// of it are denied.
	VirtualMachineClassReasonParentNotFound = "ParentNotFound"
)

// VirtualMachineClassZoneStatus is what a VM of the class can get in one
// zone. Each section holds the class's policy limited to what the zone
// supports. Settings for which the class only supplies a default are not
// reported. A device list shows the devices of the zone and has no denied
// list.
//
// A section is omitted when the class does not list it and nothing is open to
// a VM, or when the policy cannot be met in the zone. In the second case the
// zone's VirtualMachineClassCompatible condition is False with the reason
// NotCompliant.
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
	Hardware *VirtualMachineClassZoneHardware `json:"hardware,omitempty"`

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

// VirtualMachineClassZoneHardware is the resolved virtual hardware policy of
// a class in a zone. It is VirtualMachineClassHardware with each device list
// resolved to the devices of the zone.
type VirtualMachineClassZoneHardware struct {
	// VGPUs is the resolved vGPU device policy.
	// If unset, a VM may have no vGPU devices in the zone, or the class's vGPU
	// policy cannot be met there.
	// +optional
	VGPUs *VGPUDeviceResolvedListPolicy `json:"vGPUs,omitempty"`

	// DynamicDirectPathIODevices is the resolved Dynamic DirectPath I/O device
	// policy.
	// If unset, a VM may have no Dynamic DirectPath I/O devices in the zone, or
	// the class's policy for them cannot be met there.
	// +optional
	DynamicDirectPathIODevices *DynamicDirectPathIODeviceResolvedListPolicy `json:"dynamicDirectPathIODevices,omitempty"`

	// Version is the resolved virtual hardware version policy.
	// If unset, no hardware version policy applies in the zone, or the class's
	// version policy cannot be met there.
	// +optional
	Version *IntRange `json:"version,omitempty"`
}

// VGPUDeviceResolvedListPolicy is a VGPUDeviceListPolicy resolved to the vGPU
// profiles of a zone. It has no denied list, because the allowed entries
// already exclude denied profiles.
type VGPUDeviceResolvedListPolicy struct {
	// Count bounds how many devices a VM may have.
	// If unset, the class sets no limit on the number of devices.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Default is the list a VM gets when it omits the list.
	// If unset, the class supplies no default devices.
	// +optional
	// +listType=map
	// +listMapKey=name
	Default []VGPUDevice `json:"default,omitempty"`

	// Allowed has one entry for each allowed entry of the class that matches at
	// least one profile of the zone, in the order of the class. A class with no
	// allowed list resolves to one entry with every profile of the zone that the
	// class does not deny.
	// If unset, or when empty, no profile is allowed.
	// +optional
	// +listType=atomic
	Allowed *[]VGPUDeviceResolvedAllowed `json:"allowed,omitempty"`
}

// VGPUDeviceResolvedAllowed is one allowed entry of a class resolved to the
// vGPU profiles of a zone.
type VGPUDeviceResolvedAllowed struct {
	// ProfileNames lists the profiles of the zone this entry applies to. A
	// profile is in the list of the first class entry that matches it only.
	// +listType=atomic
	ProfileNames []string `json:"profileNames"`

	// Count bounds how many devices with any of these profiles a VM may have in
	// total.
	// If unset, the class sets no limit for these profiles.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// EnableUVM is the unified virtual memory policy of the devices with these
	// profiles: the default and whether a VM may change it.
	// If unset, the class sets no unified virtual memory policy for these
	// devices.
	// +optional
	EnableUVM *BoolPolicy `json:"enableUVM,omitempty"`
}

// DynamicDirectPathIODeviceResolvedListPolicy is a
// DynamicDirectPathIODeviceListPolicy resolved to the devices of a zone. It
// has no denied list, because the allowed entries already exclude denied
// devices.
type DynamicDirectPathIODeviceResolvedListPolicy struct {
	// Count bounds how many devices a VM may have.
	// If unset, the class sets no limit on the number of devices.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Default is the list a VM gets when it omits the list.
	// If unset, the class supplies no default devices.
	// +optional
	// +listType=map
	// +listMapKey=name
	Default []DynamicDirectPathIODevice `json:"default,omitempty"`

	// Allowed has one entry for each allowed entry of the class that matches at
	// least one device of the zone, in the order of the class. A class with no
	// allowed list resolves to one entry with every device of the zone that the
	// class does not deny.
	// If unset, or when empty, no device is allowed.
	// +optional
	// +listType=atomic
	Allowed *[]DynamicDirectPathIODeviceResolvedAllowed `json:"allowed,omitempty"`
}

// DynamicDirectPathIODeviceResolvedAllowed is one allowed entry of a class
// resolved to the Dynamic DirectPath I/O devices of a zone.
type DynamicDirectPathIODeviceResolvedAllowed struct {
	// Devices lists the devices of the zone this entry applies to. A device
	// is in the list of the first class entry that matches it only.
	// +listType=atomic
	Devices []DynamicDirectPathIODeviceID `json:"devices"`

	// Count bounds how many of these devices a VM may have in total.
	// If unset, the class sets no limit for these devices.
	// +optional
	Count *CountRange `json:"count,omitempty"`
}

// DynamicDirectPathIODeviceID identifies one Dynamic DirectPath I/O device
// model.
type DynamicDirectPathIODeviceID struct {
	// VendorID identifies the device vendor.
	VendorID int64 `json:"vendorID"`

	// DeviceID identifies the device model.
	DeviceID int64 `json:"deviceID"`
}

// VirtualMachineClassZoneAdvancedPolicy is the advanced VM configuration
// policy of a class in one zone. It holds the advanced settings that bound a
// VM. A setting for which the class only supplies a default is not reported.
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

	// ExtraConfig describes additional key/value configuration items that have
	// no dedicated policy.
	// If unset, the class lists no extra configuration items, so it supplies no
	// default items and unlistedFieldPolicy decides whether a VM may set any.
	// +optional
	ExtraConfig *ExtraConfigListPolicy `json:"extraConfig,omitempty"`
}
