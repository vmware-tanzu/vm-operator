// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	storagehelpers "k8s.io/component-helpers/storage/volume"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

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

// hostLocalPVCsForVM returns the VM's PVCs whose storage policy requires
// host-local storage.
//
// Callers are responsible for checking the HostLocalStorage capability before
// calling this.
func hostLocalPVCsForVM(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	storageData storage.VMStorageData) ([]corev1.PersistentVolumeClaim, error) {

	pvcs := make([]corev1.PersistentVolumeClaim, 0, len(storageData.PVCs))

	for _, pvc := range storageData.PVCs {
		// A PVC whose data source is the VM itself describes one of the VM's
		// own disks, which already exists wherever the VM does. It does not
		// constrain where the VM may go. This is the same exclusion that
		// placement and zone-constraint derivation make. Check it first, since
		// it avoids a lookup.
		if !kubeutil.HasVirtualMachineDataSourceRef(pvc) {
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

// isHostLocalPVC returns true if the given PVC's storage policy requires
// host-local storage, determined from the policy's observed SPBM capability
// rather than from any annotation on the StorageClass.
func isHostLocalPVC(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	pvc corev1.PersistentVolumeClaim,
	storageData storage.VMStorageData) (bool, error) {

	scName := pvc.Spec.StorageClassName
	if scName == nil {
		return false, nil
	}

	policyID, ok := storageData.StorageClassToPolicyID[*scName]
	if !ok || policyID == "" {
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
