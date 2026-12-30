// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

const (
	// VirtualMachineClassConditionReady is the condition type that reports
	// whether a class is available. On an inventory it is True when at least one
	// of its classes is available in the zone, and the message names the classes
	// that are not. On a class it is True when the class can be evaluated and is
	// available in every zone it covers. It is False when there are no zones.
	// When it is False because of zones, the message names them. It is Unknown
	// while a result that decides it is missing. It does not include
	// VirtualMachineClassCompatible.
	VirtualMachineClassConditionReady = "VirtualMachineClassReady"

	// VirtualMachineClassConditionCompatible is the condition type that
	// reports whether what the class asks for is what a VM gets. It is False
	// when any part of the class cannot be delivered in a zone, for any reason,
	// for example a default device the zone lacks, or a bound above the zone's
	// hardware. A bound that is clamped still shows the clamped limit.
	//
	// On a class it covers every zone in which the class is available, and its
	// message names each zone and failing field. On an inventory it covers every
	// class that is available in the zone, and when the inventory merges
	// classes, its message names each class and failing field. It is not set
	// when no zone or class is available, because there is nothing to compare.
	//
	// The condition is the latest observation: it can turn False when the class or
	// the zone changes, and turns True again when the difference goes away.
	VirtualMachineClassConditionCompatible = "VirtualMachineClassCompatible"

	// VirtualMachineClassReasonNotCompliant is the reason for a False
	// VirtualMachineClassCompatible condition when one or more fields cannot be
	// resolved to a valid policy in a zone. The message names each such field, and
	// the inventory of the class omits it. A field is still shown when only its
	// default is not valid, at the hardware version that a VM gets by default. This
	// reason takes precedence over VirtualMachineClassReasonNarrowed.
	VirtualMachineClassReasonNotCompliant = "NotCompliant"

	// VirtualMachineClassReasonNarrowed is the reason for a False
	// VirtualMachineClassCompatible condition when every section is valid in
	// every zone but at least one is narrower than the class asks, for example a
	// bound above the zone's hardware or a device the zone lacks. The section
	// shows the narrowed policy, and the message names each narrowed field.
	VirtualMachineClassReasonNarrowed = "Narrowed"

	// VirtualMachineClassReasonResourcesNotAvailable is the reason for a
	// False VirtualMachineClassReady condition on an inventory of one class when
	// the zone is known to have no resources, or some of them do not exist
	// anymore. The message does not name the infrastructure.
	VirtualMachineClassReasonResourcesNotAvailable = "ResourcesNotAvailable"

	// VirtualMachineClassReasonNoClassAvailable is the reason for a False
	// VirtualMachineClassReady condition on an inventory that merges classes,
	// when none of them is available in the zone.
	VirtualMachineClassReasonNoClassAvailable = "NoClassAvailable"

	// VirtualMachineClassReasonZonesNotReady is the reason for a False
	// VirtualMachineClassReady condition on a class when it has no zones, or
	// when it is not available in at least one of its zones. This includes a zone
	// that the class lists but its namespace, or the class it was copied from,
	// does not have. The message names these zones.
	VirtualMachineClassReasonZonesNotReady = "ZonesNotReady"

	// VirtualMachineClassReasonEvaluationFailed is the reason for a False
	// VirtualMachineClassReady condition on the class when the class cannot
	// be evaluated, for example on a transient error. The message does not
	// carry the error, and the class's status.observedGeneration is not changed.
	VirtualMachineClassReasonEvaluationFailed = "EvaluationFailed"

	// VirtualMachineClassReasonNotEvaluated is the reason for an Unknown
	// VirtualMachineClassReady condition. On an inventory of one class, there is no
	// hardware data for the zone yet, for example because no namespace uses the
	// zone. On a class, at least one of its zones has no result yet, and the class
	// is not known to be unavailable in another zone.
	// On an inventory that merges classes, at least one class has no result yet,
	// and no other class is available in the zone. The message names these zones or
	// classes.
	VirtualMachineClassReasonNotEvaluated = "NotEvaluated"

	// VirtualMachineClassReasonSystemClassNotFound is the reason for a False
	// VirtualMachineClassReady condition on a class outside the system namespace
	// when the class it was copied from does not exist.
	VirtualMachineClassReasonSystemClassNotFound = "SystemClassNotFound"
)

// VirtualMachineClassZoneAdvancedPolicy is the advanced VM configuration
// policy of a class in one zone. It has every advanced setting of the class
// except extraConfig, whose keys are not a finite list.
type VirtualMachineClassZoneAdvancedPolicy struct {
	// PreferHTEnabled prefers hyperthreads of the same physical core.
	// If unset, a VM cannot set this field, or its resolved policy is not valid in
	// the zone.
	// +optional
	PreferHTEnabled *BoolPolicy `json:"preferHtEnabled,omitempty"`

	// HugePages1GEnabled enables 1 GB huge-page memory backing.
	// If unset, a VM cannot set this field, or its resolved policy is not valid in
	// the zone.
	// +optional
	HugePages1GEnabled *BoolPolicy `json:"hugePages1GEnabled,omitempty"`

	// TimeTrackerLowLatencyEnabled enables low-latency time tracking.
	// If unset, a VM cannot set this field, or its resolved policy is not valid in
	// the zone.
	// +optional
	TimeTrackerLowLatencyEnabled *BoolPolicy `json:"timeTrackerLowLatencyEnabled,omitempty"`

	// CPUAffinityExclusiveNoStatsEnabled disables per-VM CPU accounting.
	// If unset, a VM cannot set this field, or its resolved policy is not valid in
	// the zone.
	// +optional
	CPUAffinityExclusiveNoStatsEnabled *BoolPolicy `json:"cpuAffinityExclusiveNoStatsEnabled,omitempty"`

	// VMXSwapEnabled permits swapping the VMX process's memory.
	// If unset, a VM cannot set this field, or its resolved policy is not valid in
	// the zone.
	// +optional
	VMXSwapEnabled *BoolPolicy `json:"vmxSwapEnabled,omitempty"`

	// PNUMANodeAffinity pins the VM to physical NUMA node IDs.
	// If unset, a VM cannot set this field, or its resolved policy is not valid in
	// the zone.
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
	// If unset, a VM cannot have a vGPU, or the policy cannot be met in the zone.
	// +optional
	VGPUs *VGPUDeviceResolvedListPolicy `json:"vGPUs,omitempty"`

	// DynamicDirectPathIODevices is the resolved Dynamic DirectPath I/O
	// device policy.
	// If unset, a VM cannot have these devices, or the policy cannot be met in
	// the zone.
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
	// If unset, the version policy of the class is not valid in the zone, or the
	// class permits only the zone's default version and that is not known.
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
