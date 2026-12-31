// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ConfigTargetSpec defines the desired state of a ConfigTarget.
type ConfigTargetSpec struct {
	// +required

	// ID is the managed object ID of the vSphere cluster.
	ID ManagedObjectID `json:"id"`
}

// ConfigTargetStatus defines the observed state of a ConfigTarget.
type ConfigTargetStatus struct {
	// +optional

	// ObservedGeneration describes the observed state of the
	// metadata.generation field at the time this object was last
	// reconciled by its primary controller.
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// +optional

	// Conditions describes the observed state of any conditions
	// associated with this object.
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// +optional

	// NumCPUs describes the number of logical CPUs available to run
	// virtual machines.
	NumCPUs int32 `json:"numCPUs,omitempty"`

	// +optional

	// NumCPUCores describes the number of physical CPU cores available.
	NumCPUCores int32 `json:"numCPUCores,omitempty"`

	// +optional

	// NumNumaNodes describes the total number of NUMA nodes available.
	NumNumaNodes int32 `json:"numNumaNodes,omitempty"`

	// +optional

	// MaxCPUsPerVM describes the maximum number of CPUs a single VM may
	// be assigned.
	MaxCPUsPerVM int32 `json:"maxCPUsPerVM,omitempty"`

	// +optional

	// MaxSimultaneousThreads describes the maximum SMT threads available.
	MaxSimultaneousThreads int32 `json:"maxSimultaneousThreads,omitempty"`

	// +optional

	// MaxMemOptimalPerf describes the maximum recommended memory size.
	MaxMemOptimalPerf *resource.Quantity `json:"maxMemOptimalPerf,omitempty"`

	// +optional

	// SupportedMaxMem describes the maximum supported memory size for
	// creating a new VM.
	SupportedMaxMem *resource.Quantity `json:"supportedMaxMem,omitempty"`

	// +optional

	// SMCPresent describes the presence of the System Management
	// Controller (Apple hardware).
	SMCPresent bool `json:"smcPresent,omitempty"`

	// +optional

	// SEVSupported describes whether AMD SEV is supported.
	SEVSupported bool `json:"sevSupported,omitempty"`

	// +optional

	// SEVSNPSupported describes whether AMD SEV-SNP is supported.
	SEVSNPSupported bool `json:"sevSnpSupported,omitempty"`

	// +optional

	// TDXSupported describes whether Intel TDX is supported.
	TDXSupported bool `json:"tdxSupported,omitempty"`

	// +optional

	// MaxHardwareVersion describes the maximum hardware version supported by
	// the config target as a number, ex. 21 for vmx-21. Zero means unknown.
	MaxHardwareVersion int32 `json:"maxHardwareVersion,omitempty"`

	// +optional

	// DefaultHardwareVersion describes the default hardware version supported
	// by the config target as a number, ex. 21 for vmx-21. Zero means unknown.
	DefaultHardwareVersion int32 `json:"defaultHardwareVersion,omitempty"`

	// +optional

	// MinHostCPUMHz describes the lowest CPU frequency, in MHz, across the
	// hosts of the compute resource. Clients use it to convert a number of
	// cores to MHz, since QueryConfigTarget does not report CPU frequency.
	MinHostCPUMHz int64 `json:"minHostCPUMHz,omitempty"`

	// +optional

	// MaxHostNumaNodes describes the largest number of NUMA nodes on a single
	// host of the compute resource. Zero means unknown. Unlike NumNumaNodes,
	// which is the total across the hosts, it bounds the NUMA node IDs a VM
	// may use: 0 through MaxHostNumaNodes-1.
	MaxHostNumaNodes int32 `json:"maxHostNumaNodes,omitempty"`

	// +optional

	// AvailablePersistentMemoryReservation describes the maximum available
	// persistent memory reservation on a compute resource.
	AvailablePersistentMemoryReservation *resource.Quantity `json:"availablePersistentMemoryReservation,omitempty"`

	// +optional

	// VMotionBandwidth describes the set of unique vMotion bandwidths
	// (Mbps) configured on the compute resource.
	VMotionBandwidth []int64 `json:"vMotionBandwidth,omitempty"`

	ConfigTargetDevices `json:",inline"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:storageversion:true
// +kubebuilder:subresource:status

// ConfigTarget is the schema for the ConfigTarget API and represents the
// desired state and observed status of a ConfigTarget resource.
type ConfigTarget struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ConfigTargetSpec   `json:"spec,omitempty"`
	Status ConfigTargetStatus `json:"status,omitempty"`
}

// GetConditions returns the status conditions for the
// ConfigTarget.
func (p ConfigTarget) GetConditions() []metav1.Condition {
	return p.Status.Conditions
}

// SetConditions sets the status conditions for the
// ConfigTarget.
func (p *ConfigTarget) SetConditions(conditions []metav1.Condition) {
	p.Status.Conditions = conditions
}

// +kubebuilder:object:root=true

// ConfigTargetList contains a list of
// ConfigTarget objects.
type ConfigTargetList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ConfigTarget `json:"items"`
}

func init() {
	objectTypes = append(
		objectTypes,
		&ConfigTarget{},
		&ConfigTargetList{})
}
