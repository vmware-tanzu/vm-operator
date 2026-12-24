// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

// VirtualMachineClassCPUTopologyPolicy describes permitted guest CPU topology.
// +kubebuilder:validation:XValidation:rule="!has(self.vnumaNodeCount) || !has(self.vnumaNodeCount.default) || self.vnumaNodeCount.default <= 0 || (has(self.coresPerSocket) && has(self.coresPerSocket.default) && self.coresPerSocket.default > 0)",message="a positive vnumaNodeCount default requires positive coresPerSocket default"
type VirtualMachineClassCPUTopologyPolicy struct {
	// CoresPerSocket is the number of cores per virtual socket; zero means auto.
	// The default, minimum and maximum cannot be negative.
	// If unset, the class lists no cores-per-socket policy, so it supplies no
	// default and unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	// +kubebuilder:validation:XValidation:rule="!has(self.min) || self.min >= 0",message="min must be nonnegative"
	// +kubebuilder:validation:XValidation:rule="!has(self.max) || self.max >= 0",message="max must be nonnegative"
	// +kubebuilder:validation:XValidation:rule="!has(self.default) || self.default >= 0",message="default must be nonnegative"
	CoresPerSocket *IntRange `json:"coresPerSocket,omitempty"`
	// VNUMANodeCount is the number of virtual NUMA nodes; zero means auto. The
	// default, minimum and maximum cannot be negative. A default above 0 requires
	// a coresPerSocket default above 0 and a cpu default that it divides evenly,
	// and the resulting vCPUs per node must be a multiple or divisor of the
	// coresPerSocket default.
	// If unset, the class lists no virtual NUMA node count policy, so it
	// supplies no default and unlistedFieldPolicy decides whether a VM may set
	// it.
	// +optional
	// +kubebuilder:validation:XValidation:rule="!has(self.min) || self.min >= 0",message="min must be nonnegative"
	// +kubebuilder:validation:XValidation:rule="!has(self.max) || self.max >= 0",message="max must be nonnegative"
	// +kubebuilder:validation:XValidation:rule="!has(self.default) || self.default >= 0",message="default must be nonnegative"
	VNUMANodeCount *IntRange `json:"vnumaNodeCount,omitempty"`
	// NUMAFixedAutoAffinityEnabled fixes the automatic NUMA affinity of the VM.
	// It has an effect only from hardware version vmx-23.
	// If unset, the class lists no policy for this setting, so it supplies no
	// default and unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	NUMAFixedAutoAffinityEnabled *BoolPolicy `json:"numaFixedAutoAffinityEnabled,omitempty"`
	// ExposeVNUMAOnCPUHotAdd controls whether the VM exposes its virtual NUMA
	// topology when CPU hot add is enabled.
	// If unset, the class lists no policy for this setting, so it supplies no
	// default and unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	ExposeVNUMAOnCPUHotAdd *BoolPolicy `json:"exposeVNUMAOnCPUHotAdd,omitempty"`
}

// VirtualMachineClassCPUAdvancedPolicy describes class cpu presets and policy.
type VirtualMachineClassCPUAdvancedPolicy struct {
	// Topology describes guest CPU topology.
	// If unset, the class lists no CPU topology policy, and
	// unlistedFieldPolicy decides whether a VM may set the topology.
	// +optional
	Topology *VirtualMachineClassCPUTopologyPolicy `json:"topology,omitempty"`
	// LatencySensitivity is the VM's latency sensitivity level. The default and
	// every allowed value must be Normal, High or HighWithHyperthreading. A
	// default of Normal or High is rejected when configSpec sets
	// simultaneousThreads to a value other than 1.
	// If unset, the class lists no latency sensitivity policy, so it supplies
	// no default and unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	// +kubebuilder:validation:XValidation:rule="!has(self.default) || self.default in ['Normal', 'High', 'HighWithHyperthreading']",message="latencySensitivity default must be one of Normal, High, or HighWithHyperthreading"
	// +kubebuilder:validation:XValidation:rule="!has(self.allowed) || size(self.allowed) <= 1 || has(self.default)",message="multiple allowed values require a default"
	LatencySensitivity *EnumPolicy `json:"latencySensitivity,omitempty"`
	// HotAddEnabled allows vCPUs to be added to the VM while it is powered on.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	HotAddEnabled *BoolPolicy `json:"hotAddEnabled,omitempty"`
	// IOMMUEnabled enables Intel VT-d / IOMMU for the VM, which SR-IOV and PCI
	// passthrough workloads require.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	IOMMUEnabled *BoolPolicy `json:"iommuEnabled,omitempty"`
	// NestedHardwareVirtualizationEnabled exposes hardware-assisted
	// virtualization to the guest, allowing it to run its own hypervisor.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	NestedHardwareVirtualizationEnabled *BoolPolicy `json:"nestedHardwareVirtualizationEnabled,omitempty"`
	// PerformanceCountersEnabled exposes virtualized CPU performance counters
	// to the guest, allowing profiling tools in the guest to read them.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	PerformanceCountersEnabled *BoolPolicy `json:"performanceCountersEnabled,omitempty"`
	// ReservationLockedToMax locks the CPU reservation to the maximum the host
	// can provide. It has an effect only from hardware version vmx-23.
	// If unset, the class lists no policy for this setting, so it supplies no
	// default and unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	ReservationLockedToMax *BoolPolicy `json:"reservationLockedToMax,omitempty"`
}

// VirtualMachineClassMemoryAdvancedPolicy describes class memory presets and policy.
type VirtualMachineClassMemoryAdvancedPolicy struct {
	// HotAddEnabled allows memory to be added to the VM while it is powered on.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	HotAddEnabled *BoolPolicy `json:"hotAddEnabled,omitempty"`
	// ReservationLockedToMax pins the host memory reservation to the full
	// guest-visible memory size.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	ReservationLockedToMax *BoolPolicy `json:"reservationLockedToMax,omitempty"`
}
