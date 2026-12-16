// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
)

type VMStorageData struct {
	StorageClasses         map[string]storagev1.StorageClass
	StorageClassToPolicyID map[string]string
	PVCs                   []corev1.PersistentVolumeClaim

	// PVCToPolicyID maps the name of each of the VM's PVCs to the PVC's
	// effective storage policy ID. That is the policy of the PVC's
	// VolumeAttributesClass when one applies, and otherwise the policy of its
	// StorageClass. See kubeutil.GetStoragePolicyIDForPVC.
	PVCToPolicyID map[string]string
}

func getStorageClassAndPolicyID(
	ctx context.Context,
	client ctrlclient.Client,
	storageClassName string) (*storagev1.StorageClass, string, error) {

	sc := storagev1.StorageClass{}
	if err := client.Get(ctx, ctrlclient.ObjectKey{Name: storageClassName}, &sc); err != nil {
		pkglog.FromContextOrDefault(ctx).Error(err, "Failed to get StorageClass", "storageClass", storageClassName)
		return nil, "", err
	}
	policyID, err := kubeutil.GetStoragePolicyIDFromStorageClass(sc)
	return &sc, policyID, err
}

func GetVMStorageData(
	vmCtx pkgctx.VirtualMachineContext,
	client ctrlclient.Client) (VMStorageData, error) {

	storageClassNames, pvcs, err := getVMStorageClassNamesAndPVCs(vmCtx, vmCtx.VM, client)
	if err != nil {
		return VMStorageData{}, err
	}

	data := VMStorageData{
		StorageClasses:         map[string]storagev1.StorageClass{},
		StorageClassToPolicyID: map[string]string{},
		PVCs:                   pvcs,
		PVCToPolicyID:          map[string]string{},
	}

	for _, name := range storageClassNames {
		if _, ok := data.StorageClassToPolicyID[name]; !ok {
			storageClass, policyID, err := getStorageClassAndPolicyID(vmCtx, client, name)
			if err != nil {
				return VMStorageData{}, err
			}

			data.StorageClasses[name] = *storageClass
			data.StorageClassToPolicyID[name] = policyID
		}
	}

	for _, pvc := range pvcs {
		policyID, err := kubeutil.GetStoragePolicyIDForPVC(vmCtx, client, pvc)
		if err != nil {
			return VMStorageData{}, err
		}
		data.PVCToPolicyID[pvc.Name] = policyID
	}

	return data, nil
}

func getVMStorageClassNamesAndPVCs(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	client ctrlclient.Client) ([]string, []corev1.PersistentVolumeClaim, error) {

	var scNames []string
	var pvcs []corev1.PersistentVolumeClaim

	if vm.Spec.StorageClass != "" {
		scNames = append(scNames, vm.Spec.StorageClass)
	}

	for _, vol := range vm.Spec.Volumes {
		claim := vol.PersistentVolumeClaim
		if claim == nil {
			continue
		}

		var storageClass string
		if isClaim := claim.InstanceVolumeClaim; isClaim != nil {
			storageClass = isClaim.StorageClass
		} else {
			pvc := &corev1.PersistentVolumeClaim{}
			pvcKey := ctrlclient.ObjectKey{Name: claim.ClaimName, Namespace: vm.Namespace}
			if err := client.Get(ctx, pvcKey, pvc); err != nil {
				// TODO: If later we won't actually do placement, IMO this shouldn't be fatal. Need
				// to rework the code a bit so this isn't as clunky.
				return nil, nil, err
			}

			if n := pvc.Spec.StorageClassName; n != nil {
				storageClass = *n
			}
			pvcs = append(pvcs, *pvc)
		}

		if storageClass != "" {
			scNames = append(scNames, storageClass)
		}
	}

	return scNames, pvcs, nil
}
