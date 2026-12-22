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

// GetSelectedNodeForWFFCPVC returns the selected node that the volume
// controllers set on the given unbound PVC, so CSI provisions the PVC's volume
// where the given VM can reach it. It also returns whether that node is a zone
// rather than a Supervisor Node.
//
// It returns "" when the PVC does not need a selected node from VM Operator:
// its StorageClass does not wait for the first consumer, or the PVC is one of
// the VM's own disks on host-local storage.
//
// A PVC whose storage policy is host-local can only be reached from a single
// host, so it is given the Supervisor Node of the ESXi host the VM runs on.
// This is just another flavor of WaitForFirstConsumer, so it does not depend
// on the VMWaitForFirstConsumerPVC capability. Any other WaitForFirstConsumer
// PVC is given the VM's zone, which requires that capability.
//
// The storage policy is the PVC's effective one, see GetStoragePolicyIDForPVC.
//
// While the VM's host or zone is not known yet, a NoRequeueNoErr error is
// returned: the VM is reconciled again once its status names them.
func GetSelectedNodeForWFFCPVC(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	pvc corev1.PersistentVolumeClaim,
	sc storagev1.StorageClass) (string, bool, error) {

	if mode := sc.VolumeBindingMode; mode == nil ||
		*mode != storagev1.VolumeBindingWaitForFirstConsumer {

		return "", false, nil
	}

	var hostLocal bool
	if pkgcfg.FromContext(ctx).Features.HostLocalStorage {
		var err error
		if hostLocal, err = isHostLocalPVC(ctx, k8sClient, pvc); err != nil {
			return "", false, err
		}
	}

	if hostLocal {
		if IsVirtualMachineDataSourceRef(pvc, vm.Name) {
			// The PVC describes one of the VM's own disks, which already
			// exists wherever the VM does, so there is no host to hand off.
			return "", false, nil
		}

		node, err := getHostLocalSelectedNode(ctx, k8sClient, vm)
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

// isHostLocalPVC returns true if the PVC's effective storage policy requires
// host-local storage.
//
// Callers are responsible for checking the HostLocalStorage capability before
// calling this.
func isHostLocalPVC(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	pvc corev1.PersistentVolumeClaim) (bool, error) {

	policyID, err := GetStoragePolicyIDForPVC(ctx, k8sClient, pvc)
	if err != nil {
		return false, err
	}
	if policyID == "" {
		return false, nil
	}

	return IsHostLocalStorageProfile(ctx, k8sClient, policyID)
}

// getHostLocalSelectedNode returns the name of the Supervisor Node of the ESXi
// host the VM runs on.
//
// The host is taken from where the VM actually is, rather than from the host
// placement recommended, so nothing is committed to before the VM exists.
func getHostLocalSelectedNode(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine) (string, error) {

	var hostID string
	if p := vm.Status.Provider; p != nil {
		hostID = p.HostID
	}
	if hostID == "" {
		// The VM is reconciled again once its status names its host.
		return "", pkgerr.NoRequeueNoErr("VM does not have a host set")
	}

	nodeName, err := GetNodeNameForESXHostMoID(ctx, k8sClient, hostID)
	if err != nil {
		return "", fmt.Errorf(
			"failed to resolve node for host %q: %w", hostID, err)
	}

	return nodeName, nil
}
