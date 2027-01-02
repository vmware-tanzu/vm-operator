// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"encoding/json"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/util/sets"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

const (
	csiRequestedTopologyAnnotation  = "csi.vsphere.volume-requested-topology"
	csiAccessibleTopologyAnnotation = "csi.vsphere.volume-accessible-topology"
)

func getPVCZones(pvc *corev1.PersistentVolumeClaim, key string) sets.Set[string] {
	v, ok := pvc.Annotations[key]
	if !ok {
		return nil
	}

	zones := sets.Set[string]{}

	var topology []map[string]string
	if json.Unmarshal([]byte(v), &topology) == nil {
		for i := range topology {
			if z := topology[i]["topology.kubernetes.io/zone"]; z != "" {
				zones.Insert(z)
			}
		}
	}

	return zones
}

func getPVCRequestedZones(pvc *corev1.PersistentVolumeClaim) sets.Set[string] {
	return getPVCZones(pvc, csiRequestedTopologyAnnotation)
}

func getPVCAccessibleZones(pvc *corev1.PersistentVolumeClaim) sets.Set[string] {
	return getPVCZones(pvc, csiAccessibleTopologyAnnotation)
}

// IsVirtualMachineDataSourceRef returns true if the given PVC's data source is
// the VirtualMachine with the given name, i.e. the volume is one of that VM's
// own disks. Such disks are already in the VM's placement ConfigSpec and must
// not be counted twice.
//
// The name is compared as well as the API group and kind. A PVC that was
// registered from one VM's disk keeps that VM as its data source even after it
// is detached and attached to another VM, and to the other VM it is an ordinary
// volume.
func IsVirtualMachineDataSourceRef(
	pvc *corev1.PersistentVolumeClaim,
	vmName string) bool {

	dsRef := pvc.Spec.DataSourceRef
	if dsRef == nil || dsRef.APIGroup == nil {
		return false
	}

	return *dsRef.APIGroup == vmopv1.GroupVersion.Group &&
		dsRef.Kind == "VirtualMachine" &&
		dsRef.Name == vmName
}

// CheckPVCBinding returns an error while a pending Immediate PVC is waiting
// for CSI to select its datastore. The VM's own image disks do not need to bind
// before placement. A class with no binding mode defaults to Immediate.
func CheckPVCBinding(
	ctx context.Context,
	resolver *StoragePolicyResolver,
	pvc *corev1.PersistentVolumeClaim,
	vmName string) error {

	if pvc.Status.Phase != corev1.ClaimPending || IsVirtualMachineDataSourceRef(pvc, vmName) {
		return nil
	}
	name := ptr.Deref(pvc.Spec.StorageClassName)
	if name == "" {
		return nil
	}
	sc, err := resolver.StorageClass(ctx, name)
	if err != nil {
		return fmt.Errorf("failed to get StorageClass %q for PVC %q: %w", name, pvc.Name, err)
	}
	if sc.VolumeBindingMode == nil || *sc.VolumeBindingMode == storagev1.VolumeBindingImmediate {
		return fmt.Errorf("PVC %s is not bound", pvc.Name)
	}
	return nil
}

// GetPVCZoneConstraints returns the zones that can satisfy all of the VM's PVCs.
func GetPVCZoneConstraints(
	ctx context.Context,
	resolver *StoragePolicyResolver,
	pvcs []corev1.PersistentVolumeClaim,
	vmName string) (sets.Set[string], error) {

	var zones sets.Set[string]

	for i := range pvcs {
		pvc := &pvcs[i]
		if IsVirtualMachineDataSourceRef(pvc, vmName) {
			// Skip the zonal constraint check for PVCs with us as the DataSourceRef since
			// those disks are in the placement ConfigSpec. Note that the reference may
			// point to another object type such as VolumeSnapshot.
			continue
		}

		var z sets.Set[string]

		// We don't expect anything else but check since we check CSI specific annotations below.
		if v, ok := pvc.Annotations["volume.kubernetes.io/storage-provisioner"]; ok && v != "csi.vsphere.vmware.com" {
			continue
		}

		switch pvc.Status.Phase {
		case corev1.ClaimBound:
			z = getPVCAccessibleZones(pvc)
			if z.Len() > 1 {
				if reqZones := getPVCRequestedZones(pvc); reqZones.Len() > 0 {
					// A PVC's accessible zones are all the zones that the PV datastore is accessible on,
					// which may include zones that were not requested. Constrain our candidates to the
					// accessible zones which were also requested.
					z = z.Intersection(reqZones)
				}
			}

		case corev1.ClaimPending:
			if err := CheckPVCBinding(ctx, resolver, pvc, vmName); err != nil {
				return nil, err
			}
			z = getPVCRequestedZones(pvc)

		default: // corev1.ClaimLost
			// TBD: For now preserve our prior behavior: don't explicitly fail here, and create the
			// VM and wait for the volume to be attached prior to powering on the VM.
			continue
		}

		if z.Len() > 0 {
			if zones == nil {
				zones = z
			} else {
				t := zones.Intersection(z)
				if t.Len() == 0 {
					return nil, fmt.Errorf("no allowed zones remaining after applying PVC zone constraints")
				}

				zones = t
			}
		}
	}

	return zones, nil
}
