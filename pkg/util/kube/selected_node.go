// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
)

// GetSelectedNodeForWFFCPVC returns the selected node for an unbound PVC
// and whether it is a zone. See [StoragePolicyResolver.SelectedNodeForWFFCPVC].
func GetSelectedNodeForWFFCPVC(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	pvc corev1.PersistentVolumeClaim,
	sc storagev1.StorageClass) (string, bool, error) {

	return newUncachedStoragePolicyResolver(k8sClient).SelectedNodeForWFFCPVC(ctx, vm, &pvc, &sc)
}

// SelectedNodeForWFFCPVC returns the selected node to set on an unbound PVC
// and whether the value is a zone. It returns an empty string if the class
// does not use WaitForFirstConsumer or the PVC is a host-local disk owned
// by the VM itself.
//
// Host-local volumes use the Supervisor Node for the VM's ESXi host.
// Other volumes use the VM's zone and require VMWaitForFirstConsumerPVC.
// If the host or zone is still unknown, the method returns a NoRequeueNoErr
// error so reconciliation resumes when the VM status changes.
func (r *StoragePolicyResolver) SelectedNodeForWFFCPVC(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	pvc *corev1.PersistentVolumeClaim,
	sc *storagev1.StorageClass) (string, bool, error) {

	if mode := sc.VolumeBindingMode; mode == nil ||
		*mode != storagev1.VolumeBindingWaitForFirstConsumer {

		return "", false, nil
	}

	var hostLocal bool
	if pkgcfg.FromContext(ctx).Features.HostLocalStorage {
		var err error
		if hostLocal, err = r.IsHostLocalForPVC(ctx, pvc); err != nil {
			return "", false, err
		}
	}

	if hostLocal {
		if IsVirtualMachineDataSourceRef(pvc, vm.Name) {
			// The PVC describes one of the VM's own disks, which already
			// exists wherever the VM does, so there is no host to hand off.
			return "", false, nil
		}

		node, err := r.getHostLocalSelectedNode(ctx, vm)
		return node, false, err
	}

	if !pkgcfg.FromContext(ctx).Features.VMWaitForFirstConsumerPVC {
		return "", false, errors.New(
			"PVC with WFFC storage class support is not enabled")
	}

	zoneName := vm.Status.Zone
	if zoneName == "" {
		// Fallback to the label value if Status hasn't been updated yet.
		zoneName = vm.Labels[corev1.LabelTopologyZone]
	}
	if zoneName == "" {
		// The VM is reconciled again once its zone is set.
		return "", false, pkgerr.NoRequeueNoErr("VM does not have Zone set")
	}

	return zoneName, true, nil
}

// getHostLocalSelectedNode returns the name of the Supervisor Node of the ESXi
// host the VM runs on.
//
// The host is taken from where the VM actually is, rather than from the host
// placement recommended, so nothing is committed to before the VM exists.
func (r *StoragePolicyResolver) getHostLocalSelectedNode(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) (string, error) {

	var hostID string
	if p := vm.Status.Provider; p != nil {
		hostID = p.HostID
	}
	if hostID == "" {
		// The VM is reconciled again once its status names its host.
		return "", pkgerr.NoRequeueNoErr("VM does not have a host set")
	}

	// All host-local PVCs in a VM's batch share the same host. Avoid listing
	// every Node again for each PVC.
	if hostID == r.hostID {
		return r.nodeName, nil
	}

	nodeName, err := GetNodeNameForESXHostMoID(ctx, r.client, hostID)
	if err != nil {
		return "", fmt.Errorf(
			"failed to resolve node for host %q: %w", hostID, err)
	}

	r.hostID, r.nodeName = hostID, nodeName
	return nodeName, nil
}
