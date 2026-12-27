// Copyright (c) 2025 Broadcom. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package wcp

type ComputePolicyCapability string

const (
	ComputePolicyCapabilityVMVMAffinity             ComputePolicyCapability = "com.vmware.vcenter.compute.policies.capabilities.vm_vm_affinity_v2"
	ComputePolicyCapabilityVMToVMGroupsAntiAffinity ComputePolicyCapability = "com.vmware.vcenter.compute.policies.capabilities.vm.placement.vm_to_vm_groups_anti_affinity"
	ComputePolicyCapabilityVMHostAffinity           ComputePolicyCapability = "com.vmware.vcenter.compute.policies.capabilities.vm_host_affinity"
	ComputePolicyCapabilityVMHostAntiAffinity       ComputePolicyCapability = "com.vmware.vcenter.compute.policies.capabilities.vm_host_anti_affinity"
	AutomaticVMEvictionCapability                   ComputePolicyCapability = "com.vmware.vcenter.compute.policies.capabilities.host.evacuation.automatic_vm_eviction"
	BestEffortRestartCapability                     ComputePolicyCapability = "com.vmware.vcenter.compute.policies.capabilities.vm.evacuation.best_effort_restart"
	// ControlledRebalancingCapability backs the ControlledRebalancingPolicy
	// CRD. It is gated behind the vCenter FSS LatencySensitiveVmsResourceMgmt,
	// same as the Supervisor capability that mirrors the CR down
	// (capabilities.CapabilityKeyControlledRebalancingPolicy).
	ControlledRebalancingCapability ComputePolicyCapability = "com.vmware.vcenter.compute.policies.capabilities.disable_drs_vmotion"
)

type ComputePolicySpec struct {
	Name        string
	Description string
	// HostTagID is optional: capabilities that don't act on a specific host
	// (e.g. AutomaticVMEvictionCapability, BestEffortRestartCapability) can
	// omit it.
	HostTagID  string
	VMTagID    string
	Capability ComputePolicyCapability
}

type InfraPolicyEnforcementMode string

const (
	InfraPolicyEnforcementModeMandatory InfraPolicyEnforcementMode = "MANDATORY"
	InfraPolicyEnforcementModeOptional  InfraPolicyEnforcementMode = "OPTIONAL"
)

type InfraPolicySpec struct {
	Name               string
	Description        string
	ComputePolicyID    string
	MatchGuestIDValue  string
	MatchWorkloadLabel map[string]string
	EnforcementMode    InfraPolicyEnforcementMode
}

// TagUsageEntry is a single entry from the compute policies tag-usage list.
type TagUsageEntry struct {
	Capability        string `json:"capability"`
	CategoryName      string `json:"category_name"`
	TagType           string `json:"tag_type"`
	TagName           string `json:"tag_name"`
	PolicyDescription string `json:"policy_description"`
	PolicyName        string `json:"policy_name"`
	Tag               string `json:"tag"`
	Policy            string `json:"policy"`
}

// VMPolicyComplianceStatus is the compliance result for a VM against a compute policy.
type VMPolicyComplianceStatus struct {
	Status string `json:"status"`
}

// ComputePolicyStrictness describes enforcement during placement and execution.
type ComputePolicyStrictness string

const (
	ComputePolicyStrictnessPreferredDuringPlacementPreferredDuringExecution ComputePolicyStrictness = "PREFERRED_DURING_PLACEMENT_PREFERRED_DURING_EXECUTION"
	ComputePolicyStrictnessRequiredDuringPlacementPreferredDuringExecution  ComputePolicyStrictness = "REQUIRED_DURING_PLACEMENT_PREFERRED_DURING_EXECUTION"
)

// ComputePolicyInfo contains the backend policy fields used to verify affinity.
type ComputePolicyInfo struct {
	Capability ComputePolicyCapability `json:"capability"`
	Strictness ComputePolicyStrictness `json:"strictness"`
	// Topology is a VMODL enum represented as a dynamic structure by the API.
	Topology struct {
		Value string `json:"@enum"`
	} `json:"topology"`
	VMSelector struct {
		Tag struct {
			ID string `json:"tag_id"`
		} `json:"tag"`
	} `json:"vm_selector"`
}
