// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	apiequality "k8s.io/apimachinery/pkg/api/equality"
)

// OpenReleasedClassFields lists, with no default, every class field whose VM
// field a v1alpha5 VM could set. A converted class lets its VMs do exactly
// what they could before, and a field a class does not list is closed.
func OpenReleasedClassFields(spec *VirtualMachineClassSpec) {
	if spec.Advanced == nil {
		spec.Advanced = &VirtualMachineClassAdvancedPolicy{}
	}
	if spec.Advanced.ChangeBlockTracking == nil {
		spec.Advanced.ChangeBlockTracking = &ChangeBlockTrackingPolicy{}
	}
	if spec.Advanced.BootDiskCapacity == nil {
		spec.Advanced.BootDiskCapacity = &BootDiskCapacityPolicy{}
	}
	if spec.Advanced.DefaultVolumeProvisioningMode == nil {
		spec.Advanced.DefaultVolumeProvisioningMode = &VolumeProvisioningModePolicy{}
	}
	if spec.BootOptions == nil {
		spec.BootOptions = &VirtualMachineClassBootOptionsPolicy{}
	}
	if spec.BootOptions.Firmware == nil {
		spec.BootOptions.Firmware = &FirmwarePolicy{}
	}
	if spec.BootOptions.NetworkBootProtocol == nil {
		spec.BootOptions.NetworkBootProtocol = &NetworkBootProtocolPolicy{}
	}
	if spec.BootOptions.BootDelay == nil {
		spec.BootOptions.BootDelay = &BootDelayPolicy{}
	}
	if spec.BootOptions.BootRetry == nil {
		spec.BootOptions.BootRetry = &BootRetryPolicy{}
	}
	if spec.BootOptions.BootRetryDelay == nil {
		spec.BootOptions.BootRetryDelay = &BootRetryDelayPolicy{}
	}
	if spec.BootOptions.EFISecureBoot == nil {
		spec.BootOptions.EFISecureBoot = &EFISecureBootPolicy{}
	}
}

// initClassNewFields allocates the containers of the fields an older API has
// no counterpart for, so a field can be reached through each.
func initClassNewFields(spec *VirtualMachineClassSpec) {
	if spec.Advanced == nil {
		spec.Advanced = &VirtualMachineClassAdvancedPolicy{}
	}
	if spec.CPUAdvanced == nil {
		spec.CPUAdvanced = &VirtualMachineClassCPUAdvancedPolicy{}
	}
	if spec.CPUAdvanced.Topology == nil {
		spec.CPUAdvanced.Topology = &VirtualMachineClassCPUTopologyPolicy{}
	}
	if spec.BootOptions == nil {
		spec.BootOptions = &VirtualMachineClassBootOptionsPolicy{}
	}
}

// restoreClassNewFields restores the fields no older API can represent unless
// that API's writer changed their projected value. It runs after the compute
// restore, which restores whole containers an older writer did not touch.
func restoreClassNewFields(dst, preserved, projected *VirtualMachineClassSpec) {
	p, j := preserved.DeepCopy(), projected.DeepCopy()
	initClassNewFields(dst)
	initClassNewFields(p)
	initClassNewFields(j)

	restoreUnchangedClassPolicy(&dst.Resources.Shares, p.Resources.Shares, j.Resources.Shares)
	restoreUnchangedClassPolicy(&dst.CPUAdvanced.ReservationLockedToMax, p.CPUAdvanced.ReservationLockedToMax, j.CPUAdvanced.ReservationLockedToMax)
	restoreUnchangedClassPolicy(&dst.CPUAdvanced.Topology.NUMAFixedAutoAffinityEnabled, p.CPUAdvanced.Topology.NUMAFixedAutoAffinityEnabled, j.CPUAdvanced.Topology.NUMAFixedAutoAffinityEnabled)
	restoreUnchangedClassPolicy(&dst.CPUAdvanced.Topology.ExposeVNUMAOnCPUHotAdd, p.CPUAdvanced.Topology.ExposeVNUMAOnCPUHotAdd, j.CPUAdvanced.Topology.ExposeVNUMAOnCPUHotAdd)
	restoreUnchangedClassPolicy(&dst.Advanced.ChangeBlockTracking, p.Advanced.ChangeBlockTracking, j.Advanced.ChangeBlockTracking)
	restoreUnchangedClassPolicy(&dst.Advanced.BootDiskCapacity, p.Advanced.BootDiskCapacity, j.Advanced.BootDiskCapacity)
	restoreUnchangedClassPolicy(&dst.Advanced.DefaultVolumeProvisioningMode, p.Advanced.DefaultVolumeProvisioningMode, j.Advanced.DefaultVolumeProvisioningMode)
	restoreUnchangedClassPolicy(&dst.BootOptions.Firmware, p.BootOptions.Firmware, j.BootOptions.Firmware)
	restoreUnchangedClassPolicy(&dst.BootOptions.NetworkBootProtocol, p.BootOptions.NetworkBootProtocol, j.BootOptions.NetworkBootProtocol)
	restoreUnchangedClassPolicy(&dst.BootOptions.BootDelay, p.BootOptions.BootDelay, j.BootOptions.BootDelay)
	restoreUnchangedClassPolicy(&dst.BootOptions.BootRetry, p.BootOptions.BootRetry, j.BootOptions.BootRetry)
	restoreUnchangedClassPolicy(&dst.BootOptions.BootRetryDelay, p.BootOptions.BootRetryDelay, j.BootOptions.BootRetryDelay)
	restoreUnchangedClassPolicy(&dst.BootOptions.EFISecureBoot, p.BootOptions.EFISecureBoot, j.BootOptions.EFISecureBoot)

	trimClassNewFields(dst, preserved)
}

// trimClassNewFields drops the containers restore allocated and left empty. An
// empty container survives only when the preserved class had one.
func trimClassNewFields(dst, preserved *VirtualMachineClassSpec) {
	if dst.CPUAdvanced.Topology != nil && isEmptyClassPolicy(dst.CPUAdvanced.Topology) &&
		(preserved.CPUAdvanced == nil || preserved.CPUAdvanced.Topology == nil) {
		dst.CPUAdvanced.Topology = nil
	}
	if isEmptyClassPolicy(dst.CPUAdvanced) && preserved.CPUAdvanced == nil {
		dst.CPUAdvanced = nil
	}
	if isEmptyClassPolicy(dst.Advanced) && preserved.Advanced == nil {
		dst.Advanced = nil
	}
	if isEmptyClassPolicy(dst.BootOptions) && preserved.BootOptions == nil {
		dst.BootOptions = nil
	}
}

func isEmptyClassPolicy[T any](policy *T) bool {
	var empty T
	return policy != nil && apiequality.Semantic.DeepEqual(*policy, empty)
}
