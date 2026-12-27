// Copyright (c) 2023-2025 Broadcom. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package consts

const (
	NSX = "nsx"
	VDS = "vds"

	NSXNetworkType = "nsx-t"
	VDSNetworkType = "vsphere-distributed"
	VPCNetworkType = "nsx-t-vpc"

	DefaultVDSNetworkName = "primary"

	WCP = "wcp"

	VMServiceCLName = "vmservice"

	HTTPProxyEnv      = "HTTP_PROXY"
	GatewayIPEnv      = "GATEWAY_IP"
	DefaultVMUserName = "vmware"
	DefaultVMPassword = "Admin!23"
	SshPort           = 22

	JumpboxPodName = "jumpbox"

	// WindowsSysprepLabel decorates the Windows guest-customization specs
	// (see vm_guestcustomization.go's "Sysprep" Context) so the suite setup
	// can preview the filtered spec tree and only precreate the Windows VM
	// when a spec carrying this label will actually run.
	WindowsSysprepLabel = "windows-sysprep"

	// HardAffinityDuringExecutionLabel decorates the VM-GROUP specs that need
	// capabilities.CapabilityKeyVMHardAffinityDuringExecution. The VM-GROUP suite checks
	// the capability for these specs before creating and zone-binding a
	// temporary namespace, so a Supervisor without it skips them in seconds
	// instead of minutes.
	HardAffinityDuringExecutionLabel = "hard-affinity-during-execution"

	// ClasslessVMLabel decorates the VM-GROUP specs that need
	// capabilities.CapabilityKeyVMServiceClasslessVM, ex. the specs that set powerOffDelay,
	// which the webhook rejects without it. The VM-GROUP suite checks the
	// capability for these specs before creating and zone-binding a temporary
	// namespace.
	ClasslessVMLabel = "classless-vm"

	// VM condition type strings used when waiting on backfill/registration lifecycle.
	VMUnmanagedVolumesBackfilledCondition = "VirtualMachineUnmanagedVolumesBackfilled"
	VMUnmanagedVolumesRegisteredCondition = "VirtualMachineUnmanagedVolumesRegistered"
)
