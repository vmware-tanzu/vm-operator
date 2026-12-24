// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/go-cmp/cmp"
	corev1 "k8s.io/api/core/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	capv1 "github.com/vmware-tanzu/vm-operator/external/capabilities/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
)

const (
	// ConfigMapName is the name of the capabilities ConfigMap.
	ConfigMapName = "wcp-cluster-capabilities"

	// ConfigMapNamespace is the namespace of the capabilities ConfigMap.
	ConfigMapNamespace = "kube-system"

	// CapabilitiesName is the name of the cluster-scoped Capabilities resource
	// used to discover Supervisor capabilities.
	CapabilitiesName = "supervisor-capabilities"

	// CapabilityKeyBringYourOwnKeyProvider is the name of capability key
	// defined in the capabilities ConfigMap and/or CRD.
	CapabilityKeyBringYourOwnKeyProvider = "supports_BYOK_encryption"

	// CapabilityKeyTKGMultipleContentLibraries is the name of capability key
	// defined in the capabilities ConfigMap and/or CRD.
	CapabilityKeyTKGMultipleContentLibraries = "MultipleCL_For_TKG_Supported"

	// CapabilityKeyWorkloadIsolation is the name of capability key
	// defined in the capabilities ConfigMap and/or CRD.
	CapabilityKeyWorkloadIsolation = "Workload_Domain_Isolation_Supported"

	// CapabilityKeyMutableNetworks is the name of capability key
	// defined in the capabilities ConfigMap and/or CRD.
	CapabilityKeyMutableNetworks = "supports_VM_service_mutable_networks"

	// CapabilityKeyVMGroups is the name of capability key defined in the
	// Supervisor capabilities CRD.
	CapabilityKeyVMGroups = "supports_VM_service_VM_groups"

	// CapabilityKeyImmutableClasses is the name of capability key defined in the
	// Supervisor capabilities CRD.
	CapabilityKeyImmutableClasses = "supports_VM_service_immutable_VM_classes"

	// CapabilityKeyVMSnapshots is the name of the capability key
	// defined in the Supervisor capabilities CRD for the VM snapshots
	// capability.
	CapabilityKeyVMSnapshots = "supports_VM_service_VM_snapshots"

	// CapabilityKeyInventoryContentLibrary is the name of the key defined in the
	// Supervisor capabilities CRD.
	CapabilityKeyInventoryContentLibrary = "supports_inventory_content_library"

	// CapabilityKeyVMPlacementPolicies is the name of the capability key
	// defined in the Supervisor capabilities CRD for the VM placement policy
	// capability.
	CapabilityKeyVMPlacementPolicies = "supports_VM_service_VM_placement_policies"

	// CapabilityKeyVMWaitForFirstConsumerPVC is the name of the capability key
	// defined in the Supervisor capabilities CRD for the VM WFFC PVC
	// capability.
	CapabilityKeyVMWaitForFirstConsumerPVC = "supports_VM_service_WFFC_PVC"

	// CapabilityKeySharedDisks is the name of the capability key
	// defined in the Supervisor capabilities CRD for the VM Service's support
	// for shared disks. This capability is introduced as a part of Oracle RAC
	// and Microsoft WSFC workloads support.
	CapabilityKeySharedDisks = "supports_shared_disks_with_VM_service_VMs"

	// CapabilityKeyGuestCustomizationVCDParity is the name of the capability key
	// defined in the Supervisor capabilities CRD for guest customization VCD parity.
	CapabilityKeyGuestCustomizationVCDParity = "supports_guest_customization_vcd_parity"

	// CapabilityKeyVSpherePolicies is the name of the capability key
	// defined in the Supervisor capabilities CRD for IaaS Policies and Placement.
	CapabilityKeyVSpherePolicies = "supports_iaas_compute_policies"

	// CapabilityKeyAllDisksArePVCs is the name of the capability key defined in
	// the Supervisor capabilities CRD for enabling all disks as PVCs in VM Op.
	CapabilityKeyAllDisksArePVCs = "supports_vm_service_all_disks_are_pvcs"

	// CapabilityKeyVMAffinityDuringExecution is the name of the capability key defined in
	// the Supervisor capabilities CRD for enabling affinity/anti-affinity rules
	// for VM Placement during execution.
	CapabilityKeyVMAffinityDuringExecution = "supports_VM_service_VM_affinity_during_execution"

	// CapabilityKeyStoragePolicyMutability is the name of the capability key
	// defined in the Supervisor capabilities CRD for the VM Service's support
	// for mutability of Storage Policy via Volume Attributes Class (VAC).
	CapabilityKeyStoragePolicyMutability = "supports_VM_PVC_storage_policy_mutability"

	// CapabilityKeyVlanSubinterface is the name of capability key defined in the
	// Supervisor capabilities CRD for the VM service supports VLAN Sub-Interfaces.
	CapabilityKeyVlanSubinterface = "supports_vm_service_vlan_subinterface"

	// CapabilityKeyPodVMV2 is the name of the capability key defined in the
	// Supervisor capabilities CRD for PodVM v2. It gates the support of
	// blob-type content library items.
	CapabilityKeyPodVMV2 = "supports_podvm_v2"

	// CapabilityKeyVMServiceClasslessVM is the Supervisor capability for
	// classless VMs. It jointly gates the Telco VM Service APIs and the
	// environment-browser pipeline.
	CapabilityKeyVMServiceClasslessVM = "supports_vm_service_classless_vm"

	// CapabilityKeyPerNamespaceNetworkProvider is the name of the capability key
	// defined in the Supervisor capabilities CRD for enabling different network
	// providers in different namespaces.
	CapabilityKeyPerNamespaceNetworkProvider = "supports_per_namespace_network_provider"

	// CapabilityKeyWorkloadIPv6 is the name of the capability key defined in
	// the Supervisor capabilities CRD for IPv6 support for VM service workloads.
	CapabilityKeyWorkloadIPv6 = "supports_workload_ipv6"

	// CapabilityKeyWorkloadNetworkConfiguration is the name of the capability
	// key defined in the Supervisor capabilities CRD for enabling the
	// cluster-scoped WorkloadNetworkConfiguration singleton, which declares
	// the network providers available on the cluster.
	CapabilityKeyWorkloadNetworkConfiguration = "supports_workload_network_configuration"

	// CapabilityKeyLifecycleHooks is the name of the capability key defined in
	// the Supervisor capabilities CRD for the VM Service's support for blocking
	// lifecycle hooks. It gates every lifecycle stage checkpoint and the
	// LifecycleState integration.
	CapabilityKeyLifecycleHooks = "supports_vm_service_lifecycle_hooks"

	// CapabilityKeyExtensionCompatConstraint is the name of the capability key
	// defined in the Supervisor capabilities CRD for the vpxd Safety Rails
	// extension compatibility constraint mechanism. It gates VM Operator
	// registering INVARIANT constraints on VMs it creates.
	CapabilityKeyExtensionCompatConstraint = "supports_extension_compat_constraint"

	// CapabilityKeyVMEviction is the name of the capability key defined in
	// the Supervisor capabilities CRD for VM eviction compute
	// policies. It gates the AutomaticVMEvictionPolicy and
	// BestEffortRestartPolicy CRDs as well as the VirtualMachinePowerStateSynced
	// condition's InfraInMaintenance reason.
	CapabilityKeyVMEviction = "supports_infrapolicy_vm_evacuation"

	// CapabilityKeyControlledRebalancingPolicy is the name of the capability
	// key defined in the Supervisor capabilities CRD for the
	// ControlledRebalancingPolicy CRD, which excludes matching workloads from
	// DRS evacuation during cluster load balancing.
	CapabilityKeyControlledRebalancingPolicy = "supports_infrapolicy_controlled_rebalancing"

	// CapabilityKeyVMServiceNetworkInterfaceUnitNumbers is the name of the capability key
	// defined in the Supervisor capabilities CRD for the VM Service's support
	// for VM network interface unit numbers.
	CapabilityKeyVMServiceNetworkInterfaceUnitNumbers = "supports_vm_service_network_interface_unit_numbers"

	// CapabilityKeyK8sWorkloadMgmtAPI is the name of the capability key
	// defined in the Supervisor capabilities CRD for the VirtualMachineReplicaSet
	// controller, webhooks, and CRD.
	CapabilityKeyK8sWorkloadMgmtAPI = "supports_vm_service_k8s_workload_mgmt_api"

	// CapabilityKeyVMHardAffinityDuringExecution is the name of the
	// capability key defined in the Supervisor capabilities CRD. It gates
	// the VMHardAffinityDuringExecution and TaggingAPI features, i.e. the
	// per-VM zone placement and the Tag CRD, controller, and webhook.
	CapabilityKeyVMHardAffinityDuringExecution = "supports_vm_service_vm_hard_affinity_during_execution"

	// CapabilityKeyCSIBackupAPI is the name of the capability key defined in
	// the Supervisor capabilities CRD for exposing disk lists in VM snapshots.
	CapabilityKeyCSIBackupAPI = "supports_CSI_Backup_API"

	// CapabilityKeyBringYourOwnNetworkInterface enables externally owned interfaces.
	CapabilityKeyBringYourOwnNetworkInterface = "supports_vm_service_byo_network_interface"

	// CapabilityKeyMultiwriterDiskVMotion is the name of the capability key
	// defined in the Supervisor capabilities CRD for moving and importing
	// groups of VMs that share multi-writer disks.
	CapabilityKeyMultiwriterDiskVMotion = "supports_multiwriter_disk_vmotion"

	// CapabilityKeyHostLocalStorage is the name of the capability key defined
	// in the Supervisor capabilities CRD for host-local storage support: VM
	// placement pinned to the specific ESXi host that owns a host-local
	// (direct attached VMFS, single-host) datastore. This capability
	// is activated on vCenter's side by the FSS HostLocalStorageSupport; VM
	// Operator only ever observes the resulting Supervisor capability state.
	CapabilityKeyHostLocalStorage = "supports_host_local_storage"
)

var (
	// CapabilitiesKey is the ObjectKey for the cluster-scoped Capabilities
	// resource.
	CapabilitiesKey = ctrlclient.ObjectKey{Name: CapabilitiesName}

	// ConfigMapKey is the ObjectKey for the capabilities ConfigMap.
	ConfigMapKey = ctrlclient.ObjectKey{
		Name:      ConfigMapName,
		Namespace: ConfigMapNamespace,
	}
)

// UpdateCapabilities updates the capabilities in the context from either the
// capabilities ConfigMap or cluster-scoped CRD resource.
func UpdateCapabilities(
	ctx context.Context,
	k8sClient ctrlclient.Client) (bool, error) {

	if pkgcfg.FromContext(ctx).Features.SVAsyncUpgrade {
		var obj capv1.Capabilities
		if err := k8sClient.Get(ctx, CapabilitiesKey, &obj); err != nil {
			return false, err
		}
		_, ok := UpdateCapabilitiesFeatures(ctx, obj)
		return ok, nil
	}

	var obj corev1.ConfigMap
	if err := k8sClient.Get(ctx, ConfigMapKey, &obj); err != nil {
		return false, err
	}
	_, ok := UpdateCapabilitiesFeatures(ctx, obj)
	return ok, nil
}

type updateCapTypes interface {
	map[string]string | corev1.ConfigMap | capv1.Capabilities
}

// UpdateCapabilitiesFeatures updates the features in the context config.
//
// Please note, this call impacts the configuration available to contexts
// throughout the process, not just *this* context or its children.
// Please refer to the pkg/config package for more information on SetContext
// and its behavior.
//
// The return value indicates if any of the features changed.
func UpdateCapabilitiesFeatures[T updateCapTypes](
	ctx context.Context,
	obj T) (string, bool) {

	return updateCapabilitiesFeatures(ctx, obj, false)
}

// WouldUpdateCapabilitiesFeatures is like UpdateCapabilitiesFeatures but does
// not actually cause a change to the capabilities.
func WouldUpdateCapabilitiesFeatures[T updateCapTypes](
	ctx context.Context,
	obj T) (string, bool) {

	return updateCapabilitiesFeatures(ctx, obj, true)
}

func updateCapabilitiesFeatures[T updateCapTypes](
	ctx context.Context,
	obj T,
	dryRun bool) (string, bool) {

	var (
		newFeat pkgcfg.FeatureStates
		logger  = pkglog.FromContextOrDefault(ctx).WithValues("dryRun", dryRun)
		oldFeat = pkgcfg.FromContext(ctx).Features
	)

	logger.Info(
		"Checking if capabilities would update features",
		"oldFeat", oldFeat)

	switch tObj := (any)(obj).(type) {
	case map[string]string:
		newFeat = updateCapabilitiesFeaturesFromMap(tObj, oldFeat)
	case corev1.ConfigMap:
		newFeat = updateCapabilitiesFeaturesFromMap(tObj.Data, oldFeat)
	case capv1.Capabilities:
		newFeat = updateCapabilitiesFeaturesFromCRD(tObj, oldFeat)
	}

	if oldFeat != newFeat {
		if !dryRun {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features = newFeat
			})
		}

		// Use a custom diff reporter to get a sanitized version of the
		// differences between the old and new features.
		r := &diffReporter{}
		_ = cmp.Equal(oldFeat, newFeat, cmp.Reporter(r))
		diff := r.String()

		logger.Info("Updated features from capabilities", "diff", diff)
		return diff, true
	}

	logger.Info("Features not updated from capabilities")
	return "", false
}

func updateCapabilitiesFeaturesFromMap(
	data map[string]string,
	fs pkgcfg.FeatureStates) pkgcfg.FeatureStates {

	// TKGMultipleCL is unique in that it is a capability but it predates
	// SVAsyncUpgrade.
	fs.TKGMultipleCL = isEnabled(data[CapabilityKeyTKGMultipleContentLibraries])

	if fs.SVAsyncUpgrade {
		// All other capabilities are gated by SVAsyncUpgrade.
		fs.WorkloadDomainIsolation = isEnabled(data[CapabilityKeyWorkloadIsolation])
	}

	return fs
}

//nolint:gocyclo
func updateCapabilitiesFeaturesFromCRD(
	obj capv1.Capabilities,
	fs pkgcfg.FeatureStates) pkgcfg.FeatureStates {

	for capName, capStatus := range obj.Status.Supervisor {
		switch capName {
		case CapabilityKeyBringYourOwnKeyProvider:
			fs.BringYourOwnEncryptionKey = capStatus.Activated
		case CapabilityKeyTKGMultipleContentLibraries:
			fs.TKGMultipleCL = capStatus.Activated
		case CapabilityKeyWorkloadIsolation:
			fs.WorkloadDomainIsolation = capStatus.Activated
		case CapabilityKeyMutableNetworks:
			fs.MutableNetworks = capStatus.Activated
		case CapabilityKeyVMGroups:
			fs.VMGroups = capStatus.Activated
		case CapabilityKeyImmutableClasses:
			fs.ImmutableClasses = capStatus.Activated
		case CapabilityKeyVMSnapshots:
			fs.VMSnapshots = capStatus.Activated
		case CapabilityKeyInventoryContentLibrary:
			fs.InventoryContentLibrary = capStatus.Activated
		case CapabilityKeyVMPlacementPolicies:
			fs.VMPlacementPolicies = capStatus.Activated
		case CapabilityKeyVMWaitForFirstConsumerPVC:
			fs.VMWaitForFirstConsumerPVC = capStatus.Activated
		case CapabilityKeySharedDisks:
			fs.VMSharedDisks = capStatus.Activated
		case CapabilityKeyGuestCustomizationVCDParity:
			fs.GuestCustomizationVCDParity = capStatus.Activated
		case CapabilityKeyVSpherePolicies:
			fs.VSpherePolicies = capStatus.Activated
		case CapabilityKeyAllDisksArePVCs:
			fs.AllDisksArePVCs = capStatus.Activated
		case CapabilityKeyVMAffinityDuringExecution:
			fs.VMAffinityDuringExecution = capStatus.Activated
		case CapabilityKeyStoragePolicyMutability:
			fs.StoragePolicyMutability = capStatus.Activated
		case CapabilityKeyVlanSubinterface:
			fs.VMVlanSubinterface = capStatus.Activated
		case CapabilityKeyVMServiceClasslessVM:
			fs.VMServiceClasslessVM = capStatus.Activated
		case CapabilityKeyPerNamespaceNetworkProvider:
			fs.PerNamespaceNetworkProvider = capStatus.Activated
		case CapabilityKeyWorkloadIPv6:
			fs.WorkloadIPv6 = capStatus.Activated
		case CapabilityKeyWorkloadNetworkConfiguration:
			fs.WorkloadNetworkConfiguration = capStatus.Activated
		case CapabilityKeyExtensionCompatConstraint:
			fs.ExtensionCompatConstraint = capStatus.Activated
		case CapabilityKeyVMEviction:
			fs.VMEviction = capStatus.Activated
		case CapabilityKeyControlledRebalancingPolicy:
			fs.ControlledRebalancingPolicy = capStatus.Activated
		case CapabilityKeyVMServiceNetworkInterfaceUnitNumbers:
			fs.VMNetworkUnitNumbers = capStatus.Activated
		case CapabilityKeyK8sWorkloadMgmtAPI:
			fs.K8sWorkloadMgmtAPI = capStatus.Activated
		case CapabilityKeyVMHardAffinityDuringExecution:
			fs.TaggingAPI = capStatus.Activated
			fs.VMHardAffinityDuringExecution = capStatus.Activated
		case CapabilityKeyCSIBackupAPI:
			fs.CSIBackupAPI = capStatus.Activated
		case CapabilityKeyBringYourOwnNetworkInterface:
			fs.BringYourOwnNetworkInterface = capStatus.Activated
		case CapabilityKeyMultiwriterDiskVMotion:
			fs.MultiwriterDiskVMotion = capStatus.Activated
		case CapabilityKeyLifecycleHooks:
			fs.LifecycleHooks = capStatus.Activated
		case CapabilityKeyHostLocalStorage:
			fs.HostLocalStorage = capStatus.Activated
		case CapabilityKeyPodVMV2:
			fs.PodVMV2 = capStatus.Activated
		}
	}
	return fs
}

func isEnabled(v string) bool {
	ok, _ := strconv.ParseBool(v)
	return ok
}

// diffReporter is a custom reporter for comparing config.Features structs
// that lists only the features that have changed using a single line of
// comma-separated values.
type diffReporter struct {
	path  cmp.Path
	diffs []string
}

func (r *diffReporter) PushStep(ps cmp.PathStep) {
	r.path = append(r.path, ps)
}

func (r *diffReporter) Report(rs cmp.Result) {
	if !rs.Equal() {
		capName := strings.TrimPrefix(r.path.Last().String(), ".")
		_, newVal := r.path.Last().Values()
		r.diffs = append(r.diffs, fmt.Sprintf("%s=%v", capName, newVal))
	}
}

func (r *diffReporter) PopStep() {
	r.path = r.path[:len(r.path)-1]
}

func (r *diffReporter) String() string {
	slices.Sort(r.diffs)
	return strings.Join(r.diffs, ",")
}
