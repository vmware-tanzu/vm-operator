// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere

import (
	"context"
	"fmt"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	storagehelpers "k8s.io/component-helpers/storage/volume"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/storage"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
)

// hostLocalPlacementNeeded reports whether the VM has any host-local PVC, in
// which case placement must return a host: for a provisioned volume so the
// host matches the disk path in the ConfigSpec, and for an unprovisioned one so
// the chosen host can be published back to the PVC.
//
// hostLocalPVCs are the VM's host-local PVCs, as resolved by
// vmCreateGetStoragePrereqs. Resolving them reads the StoragePolicy objects,
// which can fail for reasons unrelated to the PVCs themselves, so that is done
// there, where a failure is returned as an ordinary error.
//
// Nothing about the host is derived or recorded here. It is DRS's decision, and
// it is only published to the PVC, by the volume controllers, once the VM
// actually exists on it, so a VM whose create fails is free to be placed
// elsewhere next time.
//
// It returns an error while a host-local PVC has been given a host but is not
// Bound yet. That is the only error it returns, and it clears only when the PVC
// changes. The caller decides how to wait: the VirtualMachine controller
// watches PVCs, so it does not need to requeue, but the VirtualMachineGroup
// controller does not.
//
// Callers are responsible for checking the HostLocalStorage capability before
// calling this.
func hostLocalPlacementNeeded(
	hostLocalPVCs []corev1.PersistentVolumeClaim) (bool, error) {

	if len(hostLocalPVCs) == 0 {
		return false, nil
	}

	// A PVC that has already been told which host to provision on, but is not
	// Bound yet, has no datastore for placement to name in the ConfigSpec. DRS
	// would then be free to pick a different host than the one CSI was given,
	// leaving the VM unable to reach its volume. Wait for CSI to finish
	// provisioning instead: the host it was given is already recorded on the
	// PVC, so binding proceeds without any further help from placement.
	for _, pvc := range hostLocalPVCs {
		if pvc.Status.Phase != corev1.ClaimBound &&
			pvcSelectedHost(pvc) != "" {

			return false, fmt.Errorf(
				"host-local PVC %s has a selected node but is not bound yet",
				pvc.Name)
		}
	}

	return true, nil
}

// hostLocalPVCsForVM returns the PVCs of the VM named vmName whose effective
// storage policy requires host-local storage.
//
// Callers are responsible for checking the HostLocalStorage capability before
// calling this.
func hostLocalPVCsForVM(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vmName string,
	storageData storage.VMStorageData) ([]corev1.PersistentVolumeClaim, error) {

	pvcs := make([]corev1.PersistentVolumeClaim, 0, len(storageData.PVCs))

	for _, pvc := range storageData.PVCs {
		// A PVC whose data source is the VM itself describes one of the VM's
		// own disks, which already exists wherever the VM does. It does not
		// constrain where the VM may go. This is the same exclusion that
		// placement and zone-constraint derivation make. Check it first, since
		// it avoids a lookup.
		if !kubeutil.IsVirtualMachineDataSourceRef(pvc, vmName) {
			hostLocal, err := isHostLocalPVC(ctx, k8sClient, pvc, storageData)
			if err != nil {
				return nil, err
			}
			if hostLocal {
				pvcs = append(pvcs, pvc)
			}
		}
	}

	return pvcs, nil
}

// isHostLocalPVC returns true if the given PVC's effective storage policy
// requires host-local storage, determined from the policy's observed SPBM
// capability rather than from any annotation on the StorageClass. The
// effective policy is the policy of the PVC's VolumeAttributesClass when one
// applies, and otherwise the policy of its StorageClass.
func isHostLocalPVC(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	pvc corev1.PersistentVolumeClaim,
	storageData storage.VMStorageData) (bool, error) {

	policyID := storageData.PVCToPolicyID[pvc.Name]
	if policyID == "" {
		return false, nil
	}

	return kubeutil.IsHostLocalStorageProfile(ctx, k8sClient, policyID)
}

// pvcSelectedHost returns the node a PVC has already been told to provision
// on, or "" if it has not been told one. A zone-valued selected node does not
// count: that is the ordinary zonal handoff, not a host.
func pvcSelectedHost(pvc corev1.PersistentVolumeClaim) string {
	if pvc.Annotations[constants.CNSSelectedNodeIsZoneAnnotationKey] == "true" {
		return ""
	}

	return pvc.Annotations[storagehelpers.AnnSelectedNode]
}

// vmGroupCheckHostLocalPlacement returns an error if the host that the VM's
// group placement chose, hostMoID, cannot reach every one of the VM's Bound
// host-local volumes.
//
// A group member's placement is computed once and kept in the group's status
// until the member is created. The member may wait for its image to be cached
// or for another create prerequisite in between, and its volumes can change
// meanwhile, for example to a volume that is already Bound on another host.
// The group controller does not place a member again while its placement is
// ready, so the stale host would be used.
//
// When the host cannot reach a volume, the member's PlacementReady condition
// in the group's status is set to false, so the group controller places it
// again, and an error is returned so the VM is retried. The status is patched
// with an optimistic lock, since the group controller also writes the members
// list. If a concurrent write drops the change, the next reconcile of the VM
// finds the same mismatch and clears the condition again.
//
// Callers are responsible for checking the HostLocalStorage capability before
// calling this.
func (vs *vSphereVMProvider) vmGroupCheckHostLocalPlacement(
	vmCtx pkgctx.VirtualMachineContext,
	vimClient *vim25.Client,
	createArgs *VMCreateArgs,
	vmg *vmopv1.VirtualMachineGroup,
	hostMoID string) error {

	var bound []corev1.PersistentVolumeClaim
	for _, pvc := range createArgs.HostLocalPVCs {
		if pvc.Status.Phase == corev1.ClaimBound {
			bound = append(bound, pvc)
		}
	}
	if len(bound) == 0 {
		return nil
	}

	paths, err := pvcDiskPaths(
		vmCtx,
		vimClient,
		vs.k8sClient,
		vmCtx.VM.Name,
		storage.VMStorageData{PVCs: bound},
		bound)
	if err != nil {
		return err
	}

	hostDatastores, err := hostDatastoreNames(vmCtx, vimClient, hostMoID)
	if err != nil {
		return err
	}

	var unreachable string
	for _, pvc := range bound {
		var dsPath object.DatastorePath
		if !dsPath.FromString(paths[pvc.Name]) ||
			!hostDatastores.Has(dsPath.Datastore) {

			unreachable = pvc.Name
			break
		}
	}
	if unreachable == "" {
		return nil
	}

	msg := fmt.Sprintf(
		"group placement host %q cannot reach host-local PVC %q",
		hostMoID, unreachable)

	if err := vs.invalidateGroupMemberPlacement(vmCtx, vmg, msg); err != nil {
		return fmt.Errorf(
			"%s, and failed to request a new group placement: %w", msg, err)
	}

	return fmt.Errorf("%s, requested a new group placement", msg)
}

// invalidateGroupMemberPlacement sets the VM's PlacementReady condition in the
// given group's status to false, so the group controller places the VM again.
func (vs *vSphereVMProvider) invalidateGroupMemberPlacement(
	vmCtx pkgctx.VirtualMachineContext,
	vmg *vmopv1.VirtualMachineGroup,
	msg string) error {

	base := vmg.DeepCopy()

	for i := range vmg.Status.Members {
		m := &vmg.Status.Members[i]
		if m.Kind == vmCtx.VM.Kind &&
			m.Name == vmCtx.VM.Name &&
			m.UID == vmCtx.VM.UID {

			pkgcond.MarkFalse(
				m,
				vmopv1.VirtualMachineGroupMemberConditionPlacementReady,
				hostLocalVolumeNotReachableReason,
				"%s",
				msg)
		}
	}

	return vs.k8sClient.Status().Patch(
		vmCtx,
		vmg,
		ctrlclient.MergeFromWithOptions(
			base,
			ctrlclient.MergeFromWithOptimisticLock{}))
}

// hostLocalVolumeNotReachableReason is the reason of a group member's
// PlacementReady condition when the host its group placement chose cannot
// reach one of its host-local volumes.
const hostLocalVolumeNotReachableReason = "HostLocalVolumeNotReachable"

// hostDatastoreNames returns the names of the datastores mounted on the host
// with the given managed object ID.
func hostDatastoreNames(
	ctx context.Context,
	vimClient *vim25.Client,
	hostMoID string) (sets.Set[string], error) {

	hostRef := vimtypes.ManagedObjectReference{
		Type:  string(vimtypes.ManagedObjectTypeHostSystem),
		Value: hostMoID,
	}

	pc := property.DefaultCollector(vimClient)

	var host mo.HostSystem
	if err := pc.RetrieveOne(
		ctx, hostRef, []string{"datastore"}, &host); err != nil {

		return nil, fmt.Errorf(
			"failed to get the datastores of host %q: %w", hostMoID, err)
	}

	names := sets.New[string]()
	if len(host.Datastore) == 0 {
		return names, nil
	}

	var datastores []mo.Datastore
	if err := pc.Retrieve(
		ctx, host.Datastore, []string{"name"}, &datastores); err != nil {

		return nil, fmt.Errorf(
			"failed to get the names of the datastores of host %q: %w",
			hostMoID, err)
	}

	for _, ds := range datastores {
		names.Insert(ds.Name)
	}

	return names, nil
}
