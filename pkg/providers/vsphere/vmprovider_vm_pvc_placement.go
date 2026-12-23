// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere

import (
	"context"
	"fmt"

	"github.com/vmware/govmomi/cns"
	cnstypes "github.com/vmware/govmomi/cns/types"
	"github.com/vmware/govmomi/vim25"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	vcclient "github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/client"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/storage"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
)

// vmCreatePlacementConfigSpec returns the ConfigSpec used to place the VM,
// whether it is placed on its own or as a member of a VirtualMachineGroup.
//
// When host-local storage is supported, it includes a placement-only disk for
// every PVC in the VM's spec, and names each provisioned volume's disk by its
// real datastore path. This is done for all of the VM's volumes, not only
// host-local ones: it lets DRS account for all of the VM's storage, and a path
// on host-local storage is what lets DRS work out the host, so no host or
// datastore has to be passed to placement.
//
// Without host-local storage support, which also means a vCenter older than
// 9.2, the ConfigSpec has no PVC disks, as before this was added. See
// CreateConfigSpecForPlacement.
func (vs *vSphereVMProvider) vmCreatePlacementConfigSpec(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	createArgs *VMCreateArgs) (vimtypes.VirtualMachineConfigSpec, error) {

	var diskPaths map[string]string
	if pkgcfg.FromContext(vmCtx).Features.HostLocalStorage {
		var err error
		diskPaths, err = pvcDiskPaths(
			vmCtx,
			vcClient.VimClient(),
			vs.k8sClient,
			vmCtx.VM.Name,
			createArgs.Storage,
			createArgs.HostLocalPVCs)
		if err != nil {
			return vimtypes.VirtualMachineConfigSpec{}, err
		}
	}

	return virtualmachine.CreateConfigSpecForPlacement(
		vmCtx,
		createArgs.ConfigSpec,
		createArgs.Storage,
		diskPaths,
		vs.labelDerivedTags(vmCtx))
}

// pvcDiskPaths returns the datastore path of each Bound PVC's volume, keyed by
// PVC name. WaitForFirstConsumer PVCs that are not Bound are skipped, since
// nothing is provisioned for them yet: they wait for the VM to be placed.
//
// An Immediate PVC that is not Bound yet is different. CSI is provisioning its
// volume on a datastore of its own choosing, so placing the VM now, with the
// disk treated as a new one, could pick a host that cannot reach where the
// volume ends up. That matters for host-local storage, where the volume can
// only be reached from one host. An error is returned instead, so placement
// waits for the PVC to bind, as GetPVCZoneConstraints already does for a VM
// placed on its own. PVCs whose data source is the VM itself are exempt, since
// they are the VM's own disks.
//
// Resolving a path does not care whether a volume is host-local. A path on
// shared storage names a datastore every host can reach and so constrains
// nothing, while a path on host-local storage names one only a single host can
// reach. Handing DRS the true location of every existing disk is what lets it
// work the host out, with no need to classify the volumes first.
//
// A Bound PVC whose path cannot be resolved is placed as a new disk instead,
// which is harmless for shared storage. It is not for host-local storage: the
// disk would carry no constraint, and DRS could pick a host that cannot reach
// the volume. So an error is returned if any of hostLocalPVCs is Bound but has
// no path, and placement is retried.
//
// The path is not recorded on any Kubernetes object: the PV's volume attributes
// and the CnsVolumeInfo both omit it. The PV's volumeHandle is the FCD ID
// though, and CNS answers for that, so the path is resolved by querying CNS.
func pvcDiskPaths(
	ctx context.Context,
	vimClient *vim25.Client,
	k8sClient ctrlclient.Client,
	vmName string,
	storageData storage.VMStorageData,
	hostLocalPVCs []corev1.PersistentVolumeClaim) (map[string]string, error) {

	volumeIDToPVC := map[string]string{}

	for _, pvc := range storageData.PVCs {
		if isPendingImmediatePVC(pvc, vmName, storageData.StorageClasses) {
			return nil, fmt.Errorf("PVC %s is not bound", pvc.Name)
		}

		if pvc.Status.Phase == corev1.ClaimBound && pvc.Spec.VolumeName != "" {
			var pv corev1.PersistentVolume
			if err := k8sClient.Get(
				ctx,
				ctrlclient.ObjectKey{Name: pvc.Spec.VolumeName},
				&pv); err != nil {

				return nil, fmt.Errorf("failed to get PV %s for PVC %s: %w",
					pvc.Spec.VolumeName, pvc.Name, err)
			}

			if pv.Spec.CSI != nil && pv.Spec.CSI.VolumeHandle != "" {
				volumeIDToPVC[pv.Spec.CSI.VolumeHandle] = pvc.Name
			}
		}
	}

	if len(volumeIDToPVC) == 0 {
		return nil, checkHostLocalDiskPaths(hostLocalPVCs, nil)
	}

	cnsClient, err := cns.NewClient(ctx, vimClient)
	if err != nil {
		return nil, fmt.Errorf("failed to create CNS client: %w", err)
	}

	volumeIDs := make([]cnstypes.CnsVolumeId, 0, len(volumeIDToPVC))
	for id := range volumeIDToPVC {
		volumeIDs = append(volumeIDs, cnstypes.CnsVolumeId{Id: id})
	}

	res, err := cnsClient.QueryVolume(ctx, &cnstypes.CnsQueryFilter{
		VolumeIds: volumeIDs,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to query CNS for volumes %v: %w",
			volumeIDs, err)
	}

	paths := map[string]string{}

	for _, vol := range res.Volumes {
		details, ok := vol.BackingObjectDetails.(*cnstypes.CnsBlockBackingDetails)
		if ok && details.BackingDiskPath != "" {
			if pvcName := volumeIDToPVC[vol.VolumeId.Id]; pvcName != "" {
				paths[pvcName] = details.BackingDiskPath
			}
		}
	}

	if err := checkHostLocalDiskPaths(hostLocalPVCs, paths); err != nil {
		return nil, err
	}

	return paths, nil
}

// checkHostLocalDiskPaths returns an error if any of the given host-local PVCs
// is Bound but has no path in paths. That happens when its PV has no CSI
// volume handle, CNS does not return its volume, or CNS returns no backing
// disk path for it.
func checkHostLocalDiskPaths(
	hostLocalPVCs []corev1.PersistentVolumeClaim,
	paths map[string]string) error {

	for _, pvc := range hostLocalPVCs {
		if pvc.Status.Phase == corev1.ClaimBound && paths[pvc.Name] == "" {
			return fmt.Errorf(
				"failed to find the disk path of host-local PVC %q", pvc.Name)
		}
	}

	return nil
}

// isPendingImmediatePVC returns true if the PVC is Pending, its StorageClass
// binds volumes immediately, and its data source is not the VM itself, named
// vmName. A
// StorageClass without a binding mode binds immediately, which is the
// Kubernetes default. This is the same rule GetPVCZoneConstraints applies.
func isPendingImmediatePVC(
	pvc corev1.PersistentVolumeClaim,
	vmName string,
	storageClasses map[string]storagev1.StorageClass) bool {

	if pvc.Status.Phase != corev1.ClaimPending ||
		kubeutil.IsVirtualMachineDataSourceRef(pvc, vmName) {

		return false
	}

	scName := pvc.Spec.StorageClassName
	if scName == nil || *scName == "" {
		return false
	}

	sc, ok := storageClasses[*scName]
	if !ok {
		return false
	}

	return sc.VolumeBindingMode == nil ||
		*sc.VolumeBindingMode == storagev1.VolumeBindingImmediate
}
