// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import "k8s.io/apimachinery/pkg/api/resource"

// VirtualMachineResourceQuantity holds a pair of CPU frequency and memory
// resource quantities. It is used for spec.resources.requests and
// spec.resources.limits.
type VirtualMachineResourceQuantity struct {
	// +optional

	// CPUFrequency is a host-level CPU frequency allocation with a required
	// MHz or GHz unit (e.g. "2000MHz" or "2GHz"). It is not a count of vCPUs;
	// spec.cpu is the vCPU count.
	//
	// For spec.resources.requests and spec.resources.limits, it maps to
	// CpuAllocation.Reservation and CpuAllocation.Limit respectively, in MHz.
	// An unset limit means unlimited.
	CPUFrequency *CPUFrequency `json:"cpuFrequency,omitempty"`

	// +optional

	// Memory is a memory resource quantity in bytes (e.g. "8Gi").
	//
	// For spec.resources.requests and spec.resources.limits, maps to
	// MemoryAllocation.Reservation and MemoryAllocation.Limit respectively.
	Memory *resource.Quantity `json:"memory,omitempty"`
}

// +kubebuilder:validation:XValidation:rule="!has(self.requests) || !has(self.limits) || !has(self.requests.cpuFrequency) || !has(self.limits.cpuFrequency) || quantity(self.requests.cpuFrequency.replace('Hz', '')).compareTo(quantity(self.limits.cpuFrequency.replace('Hz', ''))) <= 0",message="spec.resources.requests.cpuFrequency must be less than or equal to spec.resources.limits.cpuFrequency"

// VirtualMachineResourcesSpec describes the desired compute resource
// allocation for a VirtualMachine. All sub-fields are optional; a nil
// sub-field defers to the VirtualMachineClass value via field-level merge.
type VirtualMachineResourcesSpec struct {
	// +optional

	// Requests is the host-level resource reservation (host guarantee).
	// requests.cpuFrequency is a frequency with a MHz or GHz unit
	// (e.g. "2000MHz"); requests.memory is in bytes (e.g. "8Gi").
	// Maps to CpuAllocation.Reservation and MemoryAllocation.Reservation.
	// Can be reconfigured while the VM is powered on.
	Requests *VirtualMachineResourceQuantity `json:"requests,omitempty"`

	// +optional

	// Limits is the host-level resource allocation ceiling.
	// limits.cpuFrequency is a frequency with a MHz or GHz unit
	// (e.g. "2000MHz"); limits.memory is in bytes (e.g. "8Gi").
	// A memory limit must be either greater than 0, or -1 to explicitly
	// request no ceiling; a nil value also means unlimited, deferring to the
	// VM Class or vSphere default. No other negative value is valid. A CPU
	// frequency limit has no -1; leave it unset for unlimited.
	// Maps to CpuAllocation.Limit and MemoryAllocation.Limit.
	// Can be reconfigured while the VM is powered on.
	Limits *VirtualMachineResourceQuantity `json:"limits,omitempty"`

	// +optional

	// Shares decides how the VM competes for CPU and memory with other VMs
	// under contention. A nil value defers to the VM Class; when neither sets
	// shares, vSphere's Normal level applies.
	// Can be reconfigured while the VM is powered on.
	Shares *VirtualMachineResourceShares `json:"shares,omitempty"`
}

// VirtualMachineResourceShares describes the CPU and memory shares of a
// VirtualMachine.
type VirtualMachineResourceShares struct {
	// +optional

	// CPU describes the CPU shares.
	// Maps to CpuAllocation.Shares.
	CPU *VirtualMachineSharesSpec `json:"cpu,omitempty"`

	// +optional

	// Memory describes the memory shares.
	// Maps to MemoryAllocation.Shares.
	Memory *VirtualMachineSharesSpec `json:"memory,omitempty"`
}

// +kubebuilder:validation:XValidation:rule="self.level == 'Custom' ? has(self.value) : !has(self.value)",message="value is required with level Custom and is not allowed with any other level"
// +kubebuilder:validation:XValidation:rule="!has(self.value) || self.value >= 1",message="value must be positive"

// VirtualMachineSharesSpec is the shares of one resource: a level, and the
// number of shares when the level is Custom.
type VirtualMachineSharesSpec struct {
	// Level is Low, Normal, High or Custom. Custom uses value.
	Level SharesLevel `json:"level"`

	// +optional

	// Value is the number of shares. It is required with level Custom, and
	// not allowed with any other level.
	// +kubebuilder:validation:Maximum=2147483647
	Value *int32 `json:"value,omitempty"`
}

// +kubebuilder:validation:Enum=Normal;High;HighWithHyperthreading

// VirtualMachineLatencySensitivityLevel defines the vSphere CPU scheduler
// latency sensitivity level for a VirtualMachine.
type VirtualMachineLatencySensitivityLevel string

const (
	// VirtualMachineLatencySensitivityNormal is the default scheduling mode.
	VirtualMachineLatencySensitivityNormal VirtualMachineLatencySensitivityLevel = "Normal"

	// VirtualMachineLatencySensitivityHigh minimizes scheduling latency at
	// the cost of throughput. Requires full CPU and memory reservation:
	// spec.resources.requests.cpuFrequency must be set to the full capacity of the
	// vCPUs in MHz, and spec.resources.requests.memory must equal
	// spec.memory unless spec.memoryAdvanced.reservationLockedToMax is true.
	// Recommended for latency-sensitive Telco VNF workloads.
	VirtualMachineLatencySensitivityHigh VirtualMachineLatencySensitivityLevel = "High"

	// VirtualMachineLatencySensitivityHighWithHyperthreading combines High
	// latency sensitivity with simultaneous multi-threading (HT). Sets
	// ConfigSpec.LatencySensitivity.Level=High and
	// ConfigSpec.SimultaneousThreads=2. Requires full CPU and memory
	// reservation: spec.resources.requests.cpuFrequency must be set to the full
	// capacity of the vCPUs in MHz, and spec.resources.requests.memory must
	// equal spec.memory unless spec.memoryAdvanced.reservationLockedToMax is
	// true.
	VirtualMachineLatencySensitivityHighWithHyperthreading VirtualMachineLatencySensitivityLevel = "HighWithHyperthreading"
)

// VirtualMachineCPUTopologySpec describes the guest CPU topology.
//
// +kubebuilder:validation:XValidation:rule="!has(self.vnumaNodeCount) || self.vnumaNodeCount == 0 || (has(self.coresPerSocket) && self.coresPerSocket > 0)",message="vnumaNodeCount requires coresPerSocket to be set to an explicit (non-zero) value"
type VirtualMachineCPUTopologySpec struct {
	// +optional
	// +kubebuilder:validation:Minimum=0

	// CoresPerSocket controls the number of cores per virtual socket.
	// When unset or 0, any explicit cores-per-socket configuration is cleared,
	// reverting to the vSphere default (auto sizing). 0 is a sentinel for
	// "auto" and is equivalent to leaving the field unset.
	// Maps to ConfigSpec.NumCoresPerSocket.
	// Requires power-off to apply.
	CoresPerSocket *int32 `json:"coresPerSocket,omitempty"`

	// +optional
	// +kubebuilder:validation:Minimum=0

	// VNUMANodeCount sets the number of virtual NUMA nodes. vSphere derives
	// coresPerNumaNode as total vCPU count / VNUMANodeCount; the vCPU count
	// should be evenly divisible by VNUMANodeCount for a balanced topology.
	// The derived coresPerNumaNode must be a multiple or divisor of
	// CoresPerSocket; the VM will fail to power on if this constraint is
	// violated.
	// When unset or 0, any manual vNUMA configuration is cleared, enabling
	// automatic vNUMA sizing. 0 is a sentinel for "auto" and is equivalent to
	// leaving the field unset.
	// When set to a value > 0, must be set together with CoresPerSocket.
	// Maps to ConfigSpec.VirtualNuma.CoresPerNumaNode.
	// Requires hardware version vmx-20 or later.
	// Requires power-off to apply.
	VNUMANodeCount *int32 `json:"vnumaNodeCount,omitempty"`
}

// VirtualMachineCPUAdvancedSpec describes advanced CPU scheduling and topology
// configuration for a VirtualMachine.
type VirtualMachineCPUAdvancedSpec struct {
	// +optional

	// LatencySensitivity sets the vSphere CPU scheduler latency sensitivity
	// level. Maps to ConfigSpec.LatencySensitivity.Level and
	// ConfigSpec.SimultaneousThreads (for HighWithHyperthreading).
	// Requires full CPU and memory reservation when set to High or
	// HighWithHyperthreading: spec.resources.requests.cpuFrequency must be set to the
	// full capacity of the vCPUs in MHz, and spec.resources.requests.memory
	// must equal spec.memory unless spec.memoryAdvanced.reservationLockedToMax
	// is true.
	// When unset, the setting is cleared, reverting to the vSphere default.
	// Can be reconfigured while the VM is powered on.
	LatencySensitivity *VirtualMachineLatencySensitivityLevel `json:"latencySensitivity,omitempty"`

	// +optional

	// Topology describes CPU topology configuration (cores per socket
	// and the number of virtual NUMA nodes). All sub-fields are
	// optional and used together to define the guest CPU layout.
	Topology *VirtualMachineCPUTopologySpec `json:"topology,omitempty"`

	// +optional

	// HotAddEnabled allows vCPUs to be added to the VM while it is powered
	// on (CPU hot-add). Maps to ConfigSpec.CpuHotAddEnabled.
	// Requires hardware version vmx-11 or later.
	// Requires power-off to apply.
	HotAddEnabled *bool `json:"hotAddEnabled,omitempty"`

	// +optional

	// IOMMUEnabled enables Intel Virtualization Technology for Directed I/O
	// (VT-d / IOMMU) for this VM. Required for SR-IOV and PCI passthrough
	// workloads. Maps to ConfigSpec.Flags.VvtdEnabled.
	// Minimum hardware version depends on CPU vendor:
	// vmx-14 or later on Intel CPUs; vmx-18 or later on AMD CPUs.
	// Requires power-off to apply.
	IOMMUEnabled *bool `json:"iommuEnabled,omitempty"`

	// +optional

	// NestedHardwareVirtualizationEnabled exposes hardware-assisted
	// virtualization to the guest OS, enabling the guest to run its own
	// hypervisor or use hardware VMX instructions. Required for nested
	// virtualization workloads.
	// Maps to ConfigSpec.NestedHVEnabled.
	// Requires hardware version vmx-9 or later.
	// Requires power-off to apply.
	NestedHardwareVirtualizationEnabled *bool `json:"nestedHardwareVirtualizationEnabled,omitempty"`

	// +optional

	// PerformanceCountersEnabled enables virtualized CPU performance
	// counters (vPMC), allowing profiling tools inside the guest OS to
	// access hardware performance counter data.
	// Maps to ConfigSpec.VPMCEnabled.
	// Requires hardware version vmx-9 or later.
	// Requires power-off to apply.
	PerformanceCountersEnabled *bool `json:"performanceCountersEnabled,omitempty"`
}

// VirtualMachineMemoryAdvancedSpec describes advanced memory configuration
// for a VirtualMachine.
type VirtualMachineMemoryAdvancedSpec struct {
	// +optional

	// HotAddEnabled allows memory to be added to the VM while it is powered
	// on (memory hot-add). Maps to ConfigSpec.MemoryHotAddEnabled.
	// Requires hardware version vmx-7 or later.
	// Requires power-off to apply.
	HotAddEnabled *bool `json:"hotAddEnabled,omitempty"`

	// +optional

	// ReservationLockedToMax pins the host memory reservation to the full
	// guest-visible memory size. Required for SR-IOV workloads, which need
	// full guest RAM pinned on the host.
	// Maps to ConfigSpec.MemoryReservationLockedToMax.
	// Can be reconfigured while the VM is powered on.
	ReservationLockedToMax *bool `json:"reservationLockedToMax,omitempty"`
}
