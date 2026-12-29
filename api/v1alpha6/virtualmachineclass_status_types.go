// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// VirtualMachineClassConditionReady is the condition type that reports
	// whether a class is available. On a zone of an inventory it is False when
	// no class of the inventory is available in the zone. On a class it is True
	// when the class can be evaluated and is available in every zone it covers,
	// and on an inventory when every zone is ready. It is False when there are no
	// zones. When it is False because of zones, the message names them. It does
	// not include VirtualMachineClassCompatible.
	VirtualMachineClassConditionReady = "VirtualMachineClassReady"

	// VirtualMachineClassConditionCompatible is the condition type that
	// reports whether what the class asks for is what a VM gets. It is False
	// when any part of the class cannot be delivered in a zone, within its
	// parent, for any reason, for example a default device the zone lacks, a
	// bound above the zone's hardware, or a bound that exceeds the parent's and
	// is clamped. A section that is clamped still shows the clamped limits.
	//
	// It is set on a class, where it covers every zone in which the class is
	// available and its message names each zone and failing field, and on a zone
	// of an inventory of one class in the system namespace. It is not set on an
	// inventory that merges the classes of a namespace, because it would not
	// say which class fails.
	//
	// The condition is the latest observation: it turns False when the parent
	// or the zone changes, and True again when the difference goes away.
	VirtualMachineClassConditionCompatible = "VirtualMachineClassCompatible"

	// VirtualMachineClassReasonNotCompliant is the reason for a False
	// VirtualMachineClassCompatible condition when one or more sections cannot
	// be resolved to a valid policy in a zone. Each such section is omitted
	// from the zone status, and the message names it. It takes precedence over
	// VirtualMachineClassReasonNarrowed.
	VirtualMachineClassReasonNotCompliant = "NotCompliant"

	// VirtualMachineClassReasonNarrowed is the reason for a False
	// VirtualMachineClassCompatible condition when every section is valid in
	// every zone but at least one is narrower than the class asks, for example a
	// bound above the zone's hardware or a device the zone lacks. The section
	// shows the narrowed policy, and the message names each narrowed field.
	VirtualMachineClassReasonNarrowed = "Narrowed"

	// VirtualMachineClassReasonResourcesNotAvailable is the reason for a
	// False VirtualMachineClassReady condition on a zone whose resources
	// cannot be read, for example when the zone has no resources or they are
	// not read yet. The message does not name the infrastructure.
	VirtualMachineClassReasonResourcesNotAvailable = "ResourcesNotAvailable"

	// VirtualMachineClassReasonNoClassAvailable is the reason for a False
	// VirtualMachineClassReady condition on a zone of an inventory that merges
	// the classes of a namespace, when none of them is available in the zone.
	VirtualMachineClassReasonNoClassAvailable = "NoClassAvailable"

	// VirtualMachineClassReasonZonesNotReady is the reason for a False
	// VirtualMachineClassReady condition on a class or an inventory when it
	// has no zones, or when at least one zone is not ready. The message names
	// the zones that are not ready.
	VirtualMachineClassReasonZonesNotReady = "ZonesNotReady"

	// VirtualMachineClassReasonEvaluationFailed is the reason for a False
	// VirtualMachineClassReady condition on the class when the class cannot
	// be evaluated, for example on a transient error. The message does not
	// carry the error. The inventory of the class keeps its earlier value and
	// the class's status.observedGeneration is not changed.
	VirtualMachineClassReasonEvaluationFailed = "EvaluationFailed"

	// VirtualMachineClassReasonNotEvaluated is the reason for a False
	// VirtualMachineClassReady condition on a class outside the system
	// namespace when the class it was copied from has no inventory in the
	// system namespace, because it does not exist or is not evaluated yet.
	VirtualMachineClassReasonNotEvaluated = "NotEvaluated"
)

// VirtualMachineClassZoneStatus is what a VM can get in one zone from the
// classes of an inventory. Each section has the same form as in the class spec,
// except the device lists (see VirtualMachineClassZoneHardware), and holds the
// resolved policy: the class spec, inherited from the parent class and clamped
// to the zone's hardware. An inventory of several classes holds the merged
// policy of the classes (see VirtualMachineClassInventory).
//
// A section is omitted when the class does not list it, or when its resolved
// policy is not valid, for example when a parent class bound excludes the
// class default. In the second case the zone's VirtualMachineClassCompatible
// condition is False with the reason NotCompliant. The status never keeps an
// earlier value for an omitted section.
//
// An allowed list never has a denied value, so a denied list is empty in status
// when there is an allowed list. Only advanced.pnumaNodeAffinity can have a denied
// list: when the zone's NUMA nodes are not known and a class has no allowed list,
// there is nothing to take the denied values out of.
type VirtualMachineClassZoneStatus struct {
	// Name is the name of the zone.
	Name string `json:"name"`

	// Conditions describes the observed conditions of the classes in the zone:
	// VirtualMachineClassReady (at least one class is available in the zone;
	// the message names the classes that are not) and, on an inventory in the
	// system namespace, VirtualMachineClassCompatible (the class is deliverable
	// in the zone). VirtualMachineClassCompatible is not set when the class is
	// not available in the zone. The conditions are display only.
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

	// BootOptions describes the boot option defaults.
	// If unset, no class supplies boot option defaults.
	// +optional
	BootOptions *VirtualMachineClassBootOptionsPolicy `json:"bootOptions,omitempty"`

	// ReservedProfileName is the resolved reservation profile policy.
	// If unset, the class does not list this section, or its resolved policy
	// is not valid in the zone.
	// +optional
	ReservedProfileName *EnumPolicy `json:"reservedProfileName,omitempty"`
}

// VirtualMachineClassZoneAdvancedPolicy is the advanced VM configuration
// policy of a class in one zone. It has every advanced setting of the class
// except extraConfig, whose keys are not a finite list.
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

	// ChangeBlockTracking is the default for change block tracking.
	// If unset, no class supplies a default for change block tracking.
	// +optional
	ChangeBlockTracking *ChangeBlockTrackingPolicy `json:"changeBlockTracking,omitempty"`

	// BootDiskCapacity is the default capacity of the boot disk.
	// If unset, no class supplies a default boot disk capacity.
	// +optional
	BootDiskCapacity *BootDiskCapacityPolicy `json:"bootDiskCapacity,omitempty"`

	// DefaultVolumeProvisioningMode is the default provisioning mode of a VM's
	// volumes.
	// If unset, no class supplies a default provisioning mode.
	// +optional
	DefaultVolumeProvisioningMode *VolumeProvisioningModePolicy `json:"defaultVolumeProvisioningMode,omitempty"`
}

// TODO: Replace VirtualMachineClassZoneHardware and the resolved device types
// below with VirtualMachineClassHardware once an allowed entry of the class spec
// matches a list of devices (profileNames, or devices with vendorID and
// deviceID) that share one count. Today a spec entry matches one pattern, so a
// resolved entry with several devices cannot be written with the spec types. The
// other fields are the same, except that the status has no denied list.

// VirtualMachineClassZoneHardware is the resolved virtual hardware policy of
// a class in a zone. It is VirtualMachineClassHardware with each device list
// resolved to the devices of the zone.
type VirtualMachineClassZoneHardware struct {
	// VGPUs is the resolved vGPU device policy.
	// If unset, no class lists a vGPU policy, or its policy cannot be met in the
	// zone.
	// +optional
	VGPUs *VGPUDeviceResolvedListPolicy `json:"vGPUs,omitempty"`

	// DynamicDirectPathIODevices is the resolved Dynamic DirectPath I/O
	// device policy.
	// If unset, no class lists a policy for these devices, or its policy cannot
	// be met in the zone.
	// +optional
	DynamicDirectPathIODevices *DynamicDirectPathIODeviceResolvedListPolicy `json:"dynamicDirectPathIODevices,omitempty"`

	// InstanceStorage describes the instance storage volumes a VM gets by
	// default.
	// If unset, a VM gets no instance storage by default, or the classes of the
	// inventory have different instance storage.
	// +optional
	InstanceStorage *InstanceStoragePolicy `json:"instanceStorage,omitempty"`

	// Version is the resolved virtual hardware version policy. It is shown even
	// when the class does not list it, because other limits depend on it. It then
	// has the zone's default version, and with an unlistedFieldPolicy of Allow the
	// zone's maximum version.
	// If unset, the hardware versions of the zone are not known.
	// +optional
	Version *IntRange `json:"version,omitempty"`
}

// VGPUDeviceResolvedListPolicy is a VGPUDeviceListPolicy resolved to the vGPU
// profiles of a zone. It has no denied list, because the allowed entries
// already exclude denied profiles.
type VGPUDeviceResolvedListPolicy struct {
	// Count bounds how many devices a VM may have.
	// If unset, the number of devices has no limit.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Default is the list a VM gets when it omits the list.
	// If unset, there are no default devices, or the classes of the inventory
	// have different ones.
	// +optional
	// +listType=map
	// +listMapKey=name
	Default []VGPUDevice `json:"default,omitempty"`

	// Allowed has one entry for each allowed entry of the class that matches
	// at least one profile of the zone, in the order of the class. A class with
	// no allowed list resolves to one entry with every profile of the zone
	// that the class does not deny. When empty, no profile is allowed. It has at
	// most 256 entries.
	// If unset, the classes of the inventory need more entries than that.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=256
	Allowed *[]VGPUDeviceResolvedAllowed `json:"allowed,omitempty"`
}

// VGPUDeviceResolvedAllowed is one allowed entry of a class resolved to the
// vGPU profiles of a zone.
type VGPUDeviceResolvedAllowed struct {
	// ProfileNames lists the profiles of the zone this entry applies to. A
	// profile is in the list of the first class entry that matches it only.
	// +listType=atomic
	ProfileNames []string `json:"profileNames"`

	// Count bounds how many devices with any of these profiles a VM may have
	// in total.
	// If unset, the number of devices with these profiles has no limit.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// EnableUVM is the unified virtual memory policy of the devices with these
	// profiles.
	// If unset, no class sets a unified virtual memory policy for these devices.
	// +optional
	EnableUVM *BoolPolicy `json:"enableUVM,omitempty"`
}

// DynamicDirectPathIODeviceResolvedListPolicy is a
// DynamicDirectPathIODeviceListPolicy resolved to the devices of a zone. It
// has no denied list, because the allowed entries already exclude denied
// devices.
type DynamicDirectPathIODeviceResolvedListPolicy struct {
	// Count bounds how many devices a VM may have.
	// If unset, the number of devices has no limit.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Default is the list a VM gets when it omits the list.
	// If unset, there are no default devices, or the classes of the inventory
	// have different ones.
	// +optional
	// +listType=map
	// +listMapKey=name
	Default []DynamicDirectPathIODevice `json:"default,omitempty"`

	// Allowed has one entry for each allowed entry of the class that matches
	// at least one device of the zone, in the order of the class. A class with
	// no allowed list resolves to one entry with every device of the zone
	// that the class does not deny. When empty, no device is allowed. It has at
	// most 256 entries.
	// If unset, the classes of the inventory need more entries than that.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=256
	Allowed *[]DynamicDirectPathIODeviceResolvedAllowed `json:"allowed,omitempty"`
}

// DynamicDirectPathIODeviceResolvedAllowed is one allowed entry of a class
// resolved to the Dynamic DirectPath I/O devices of a zone.
type DynamicDirectPathIODeviceResolvedAllowed struct {
	// Devices lists the devices of the zone this entry applies to. A device
	// is in the list of the first class entry that matches it only. Each item is
	// one device model, with both vendorID and deviceID set.
	// +listType=atomic
	Devices []DynamicDirectPathIODeviceMatcher `json:"devices"`

	// Count bounds how many of these devices a VM may have in total.
	// If unset, the number of these devices has no limit.
	// +optional
	Count *CountRange `json:"count,omitempty"`
}
