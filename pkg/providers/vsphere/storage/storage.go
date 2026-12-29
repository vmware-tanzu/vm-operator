// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
)

// VMStorageData holds the storage inputs for one VM create or placement.
type VMStorageData struct {
	Resolver *kubeutil.StoragePolicyResolver
	PVCs     []corev1.PersistentVolumeClaim
}

// GetVMStorageData fetches the VM's PVCs in spec order and resolves their
// classes and policies up front so placement reuses the same objects.
func GetVMStorageData(
	vmCtx pkgctx.VirtualMachineContext,
	client ctrlclient.Client) (VMStorageData, error) {

	vm := vmCtx.VM
	resolver := kubeutil.NewStoragePolicyResolver(client)
	data := VMStorageData{Resolver: resolver}

	if name := vm.Spec.StorageClass; name != "" {
		if _, err := resolver.PolicyIDForStorageClass(vmCtx, name); err != nil {
			return VMStorageData{},
				fmt.Errorf("failed to resolve VM StorageClass %q: %w", name, err)
		}
	}

	for _, vol := range vm.Spec.Volumes {
		claim := vol.PersistentVolumeClaim
		if claim == nil {
			continue
		}

		if instance := claim.InstanceVolumeClaim; instance != nil {
			// Instance PVCs do not exist until after placement.
			if _, err := resolver.PolicyIDForStorageClass(vmCtx, instance.StorageClass); err != nil {
				return VMStorageData{}, fmt.Errorf(
					"failed to resolve StorageClass %q for instance volume %q: %w",
					instance.StorageClass, vol.Name, err)
			}
			continue
		}

		var pvc corev1.PersistentVolumeClaim
		key := ctrlclient.ObjectKey{Namespace: vm.Namespace, Name: claim.ClaimName}
		if err := client.Get(vmCtx, key, &pvc); err != nil {
			return VMStorageData{}, fmt.Errorf("failed to get PVC %s for volume %q: %w", key, vol.Name, err)
		}

		_, source, err := resolver.PolicyIDAndSourceForPVC(vmCtx, &pvc)
		if err != nil {
			return VMStorageData{}, fmt.Errorf("failed to resolve storage policy for PVC %s: %w", key, err)
		}

		// Even when a VolumeAttributesClass supplies the policy, the
		// StorageClass still determines the binding mode.
		if source.IsVolumeAttributesClass() {
			if name := pvc.Spec.StorageClassName; name != nil && *name != "" {
				if _, err := resolver.PolicyIDForStorageClass(vmCtx, *name); err != nil {
					return VMStorageData{}, fmt.Errorf(
						"failed to resolve StorageClass %q for PVC %s: %w", *name, key, err)
				}
			}
		}
		data.PVCs = append(data.PVCs, pvc)
	}

	return data, nil
}
