// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

// VirtualMachineClassCPUTopologySpec describes permitted guest CPU topology.
// +kubebuilder:validation:XValidation:rule="!has(self.vnumaNodeCount) || !has(self.vnumaNodeCount.default) || self.vnumaNodeCount.default <= 0 || (has(self.coresPerSocket) && has(self.coresPerSocket.default) && self.coresPerSocket.default > 0)",message="a positive vnumaNodeCount default requires positive coresPerSocket default"
type VirtualMachineClassCPUTopologySpec struct {
	// CoresPerSocket is the number of cores per virtual socket; zero means auto.
	// If unset, the class lists no cores-per-socket policy, so it supplies no
	// default and unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	// +kubebuilder:validation:XValidation:rule="!has(self.min) || self.min >= 0",message="min must be nonnegative"
	// +kubebuilder:validation:XValidation:rule="!has(self.max) || self.max >= 0",message="max must be nonnegative"
	// +kubebuilder:validation:XValidation:rule="!has(self.default) || self.default >= 0",message="default must be nonnegative"
	CoresPerSocket *IntRange `json:"coresPerSocket,omitempty"`
	// VNUMANodeCount is the number of virtual NUMA nodes; zero means auto.
	// If unset, the class lists no virtual NUMA node count policy, so it
	// supplies no default and unlistedFieldPolicy decides whether a VM may set
	// it.
	// +optional
	// +kubebuilder:validation:XValidation:rule="!has(self.min) || self.min >= 0",message="min must be nonnegative"
	// +kubebuilder:validation:XValidation:rule="!has(self.max) || self.max >= 0",message="max must be nonnegative"
	// +kubebuilder:validation:XValidation:rule="!has(self.default) || self.default >= 0",message="default must be nonnegative"
	VNUMANodeCount *IntRange `json:"vnumaNodeCount,omitempty"`
}

// VirtualMachineClassCPUAdvancedPolicy describes class cpu presets and policy.
type VirtualMachineClassCPUAdvancedPolicy struct {
	// Topology describes guest CPU topology.
	// If unset, the class lists no CPU topology policy, and
	// unlistedFieldPolicy decides whether a VM may set the topology.
	// +optional
	Topology *VirtualMachineClassCPUTopologySpec `json:"topology,omitempty"`
	// LatencySensitivity is the VM's latency sensitivity level: Normal, High or
	// HighWithHyperthreading.
	// If unset, the class lists no latency sensitivity policy, so it supplies
	// no default and unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	// +kubebuilder:validation:XValidation:rule="!has(self.default) || self.default in ['Normal', 'High', 'HighWithHyperthreading']",message="latencySensitivity default must be one of Normal, High, or HighWithHyperthreading"
	// +kubebuilder:validation:XValidation:rule="!has(self.allowed) || size(self.allowed) <= 1 || has(self.default)",message="multiple allowed values require a default"
	LatencySensitivity *EnumPolicy `json:"latencySensitivity,omitempty"`
	// HotAddEnabled controls whether vCPUs can be added while the VM is
	// powered on (the cpuHotAddEnabled setting).
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	HotAddEnabled *BoolPolicy `json:"hotAddEnabled,omitempty"`
	// IOMMUEnabled controls whether Intel VT-d / IOMMU is enabled for the VM,
	// which SR-IOV and PCI passthrough workloads require (the flags.vvtdEnabled
	// setting).
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	IOMMUEnabled *BoolPolicy `json:"iommuEnabled,omitempty"`
	// NestedHardwareVirtualizationEnabled controls whether hardware
	// virtualization is exposed to the guest (the nestedHVEnabled setting).
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	NestedHardwareVirtualizationEnabled *BoolPolicy `json:"nestedHardwareVirtualizationEnabled,omitempty"`
	// PerformanceCountersEnabled controls whether virtualized CPU performance
	// counters (vPMC) are exposed to the guest (the vPMCEnabled setting).
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	PerformanceCountersEnabled *BoolPolicy `json:"performanceCountersEnabled,omitempty"`
}

// VirtualMachineClassMemoryAdvancedPolicy describes class memory presets and policy.
type VirtualMachineClassMemoryAdvancedPolicy struct {
	// HotAddEnabled controls whether memory can be added while the VM is
	// powered on (the memoryHotAddEnabled setting).
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	HotAddEnabled *BoolPolicy `json:"hotAddEnabled,omitempty"`
	// ReservationLockedToMax controls whether the host memory reservation is
	// pinned to the full guest-visible memory size (the
	// memoryReservationLockedToMax setting).
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	ReservationLockedToMax *BoolPolicy `json:"reservationLockedToMax,omitempty"`
}
