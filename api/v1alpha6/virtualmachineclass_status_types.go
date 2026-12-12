// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"k8s.io/apimachinery/pkg/api/resource"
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
)

// TODO: QuantityLimits, IntLimits and CPUFrequencyLimits repeat the min and
// max of ResourceQuantityRange, IntRange and CPUFrequencyRange, which cannot
// be used here because they carry a default and CEL rules that require one
// when a bound is set. Move the bounds into base types that the class ranges
// embed inline, and use the base types here. This changes the Go literals of
// the class ranges but not the CRD schema, so do it in a separate change.

// QuantityLimits is the inclusive range of quantities a VM can have. It holds
// resolved values, not policy: it has no default.
type QuantityLimits struct {
	// Min is the inclusive lower limit.
	// +optional
	Min *resource.Quantity `json:"min,omitempty"`

	// Max is the inclusive upper limit.
	// +optional
	Max *resource.Quantity `json:"max,omitempty"`
}

// IntLimits is the inclusive range of integers a VM can have. It holds
// resolved values, not policy: it has no default.
type IntLimits struct {
	// Min is the inclusive lower limit.
	// +optional
	Min *int32 `json:"min,omitempty"`

	// Max is the inclusive upper limit.
	// +optional
	Max *int32 `json:"max,omitempty"`
}

// CPUFrequencyLimits is the inclusive range of CPU frequencies a VM can
// have. A value is a number with a required MHz or GHz unit, for example
// "200MHz" or "2.4GHz". It holds resolved values, not policy: it has no
// default.
type CPUFrequencyLimits struct {
	// Min is the inclusive lower limit.
	// +optional
	Min *CPUFrequency `json:"min,omitempty"`

	// Max is the inclusive upper limit.
	// +optional
	Max *CPUFrequency `json:"max,omitempty"`
}

// VirtualMachineClassZoneVGPUDevice is a vGPU device a VM of the class can
// get in a zone.
type VirtualMachineClassZoneVGPUDevice struct {
	// ProfileName identifies the vGPU profile.
	ProfileName string `json:"profileName"`
}

// VirtualMachineClassZoneDirectPathIODevice is a Dynamic DirectPath I/O device
// a VM of the class can get in a zone.
type VirtualMachineClassZoneDirectPathIODevice struct {
	// VendorID identifies the device vendor.
	VendorID int64 `json:"vendorID"`

	// DeviceID identifies the device model.
	DeviceID int64 `json:"deviceID"`

	// CustomLabel is the device backing label.
	// +optional
	CustomLabel string `json:"customLabel,omitempty"`
}

// VirtualMachineClassZoneVGPUs describes the vGPU limits in a zone.
type VirtualMachineClassZoneVGPUs struct {
	// Count is how many devices a VM can have. It is the class's CountRange,
	// as is: the status adds no default.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Devices are the devices a VM of the class can get in the zone: the zone's
	// devices, filtered by the class and its parent.
	// +optional
	// +listType=atomic
	Devices []VirtualMachineClassZoneVGPUDevice `json:"devices,omitempty"`
}

// VirtualMachineClassZoneDirectPathIODevices describes the Dynamic DirectPath
// I/O limits in a zone.
type VirtualMachineClassZoneDirectPathIODevices struct {
	// Count is how many devices a VM can have. It is the class's CountRange,
	// as is: the status adds no default.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Devices are the devices a VM of the class can get in the zone: the zone's
	// devices, filtered by the class and its parent.
	// +optional
	// +listType=atomic
	Devices []VirtualMachineClassZoneDirectPathIODevice `json:"devices,omitempty"`
}

// VirtualMachineClassZoneHardware describes the hardware limits in a zone.
type VirtualMachineClassZoneHardware struct {
	// Version is the virtual hardware version range.
	// +optional
	Version *IntLimits `json:"version,omitempty"`

	// VGPUs describes the vGPU limits.
	// +optional
	VGPUs *VirtualMachineClassZoneVGPUs `json:"vGPUs,omitempty"`

	// DynamicDirectPathIODevices describes the Dynamic DirectPath I/O limits.
	// +optional
	DynamicDirectPathIODevices *VirtualMachineClassZoneDirectPathIODevices `json:"dynamicDirectPathIODevices,omitempty"`
}

// VirtualMachineClassZoneResourceLimits describes CPU frequency and memory
// limits.
type VirtualMachineClassZoneResourceLimits struct {
	// CPUFrequency is the CPU frequency, not a count of vCPUs.
	// +optional
	CPUFrequency *CPUFrequencyLimits `json:"cpuFrequency,omitempty"`

	// Memory is measured in bytes.
	// +optional
	Memory *QuantityLimits `json:"memory,omitempty"`
}

// VirtualMachineClassZoneResources describes the reservation and limit a VM
// can have.
type VirtualMachineClassZoneResources struct {
	// Requests describes the reservations a VM can have.
	// +optional
	Requests *VirtualMachineClassZoneResourceLimits `json:"requests,omitempty"`

	// Limits describes the limits a VM can have.
	// +optional
	Limits *VirtualMachineClassZoneResourceLimits `json:"limits,omitempty"`

}

// VirtualMachineClassZoneCPUTopology describes the CPU topology limits.
type VirtualMachineClassZoneCPUTopology struct {
	// CoresPerSocket is the range of cores per socket. Zero means automatic.
	// +optional
	CoresPerSocket *IntLimits `json:"coresPerSocket,omitempty"`

	// VNUMANodeCount is the range of virtual NUMA nodes. Zero means automatic.
	// +optional
	VNUMANodeCount *IntLimits `json:"vnumaNodeCount,omitempty"`
}

// VirtualMachineClassZoneCPUAdvanced describes the advanced CPU options a VM
// can have. Each list holds the values a VM can set.
type VirtualMachineClassZoneCPUAdvanced struct {
	// +optional
	// +listType=set
	HotAddEnabled []bool `json:"hotAddEnabled,omitempty"`

	// +optional
	// +listType=set
	IOMMUEnabled []bool `json:"iommuEnabled,omitempty"`

	// +optional
	// +listType=set
	LatencySensitivity []string `json:"latencySensitivity,omitempty"`

	// +optional
	// +listType=set
	NestedHardwareVirtualizationEnabled []bool `json:"nestedHardwareVirtualizationEnabled,omitempty"`

	// +optional
	// +listType=set
	PerformanceCountersEnabled []bool `json:"performanceCountersEnabled,omitempty"`

	// Topology describes the CPU topology limits.
	// +optional
	Topology *VirtualMachineClassZoneCPUTopology `json:"topology,omitempty"`
}

// VirtualMachineClassZoneMemoryAdvanced describes the advanced memory options
// a VM can have. Each list holds the values a VM can set.
type VirtualMachineClassZoneMemoryAdvanced struct {
	// +optional
	// +listType=set
	HotAddEnabled []bool `json:"hotAddEnabled,omitempty"`

	// +optional
	// +listType=set
	ReservationLockedToMax []bool `json:"reservationLockedToMax,omitempty"`
}

// VirtualMachineClassZoneStatus is what a VM of the class can get in one
// zone: the zone's hardware, filtered and intersected with the class and its
// parent. A field the class doesn't allow is omitted. It never holds pool
// totals.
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

	// CPU is the range of vCPUs.
	// +optional
	CPU *QuantityLimits `json:"cpu,omitempty"`

	// Memory is the range of memory, in bytes.
	// +optional
	Memory *QuantityLimits `json:"memory,omitempty"`

	// Resources describes the reservations, limits and shares.
	// +optional
	Resources *VirtualMachineClassZoneResources `json:"resources,omitempty"`

	// ReservedProfileNames lists the reserved profile names a VM can have.
	// +optional
	// +listType=set
	ReservedProfileNames []string `json:"reservedProfileNames,omitempty"`

	// CPUAdvanced describes the advanced CPU options.
	// +optional
	CPUAdvanced *VirtualMachineClassZoneCPUAdvanced `json:"cpuAdvanced,omitempty"`

	// MemoryAdvanced describes the advanced memory options.
	// +optional
	MemoryAdvanced *VirtualMachineClassZoneMemoryAdvanced `json:"memoryAdvanced,omitempty"`

	// Hardware describes the hardware limits.
	// +optional
	Hardware *VirtualMachineClassZoneHardware `json:"hardware,omitempty"`
}
