// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package register

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/vmware/govmomi/pbm"
	pbmtypes "github.com/vmware/govmomi/pbm/types"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	cnsv1alpha1 "github.com/vmware-tanzu/vm-operator/external/vsphere-csi-driver/api/v1alpha1"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	pkgvol "github.com/vmware-tanzu/vm-operator/pkg/util/volumes"
	pkgdatastore "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/datastore"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig/diskpromo"
)

const (
	// Condition is the name of the condition that stores the result.
	Condition = "VirtualMachineUnmanagedVolumesRegistered"

	// DiskBackingAnnotation is the type of the backing disk.
	// It is added on the PVC during static volume provisioning
	// and is used to specify the `CnsBackingType` during volume attachment.
	// The values correspond to the CnsVolumeBackingType enum.
	DiskBackingAnnotation = "cns.vmware.com.protected/disk-backing"

	// ReasonPendingDiskPromotion is the condition reason used when the VM
	// has linked-clone disks that are expected to be promoted and then
	// registered.
	ReasonPendingDiskPromotion = "PendingDiskPromotion"

	// ReasonPendingSnapshotConsolidation is the condition reason used when
	// the VM has unmanaged disks whose current backing is a snapshot delta.
	// These disks cannot be registered until the snapshot is removed.
	ReasonPendingSnapshotConsolidation = "PendingSnapshotConsolidation"
)

// ErrPendingRegister is returned from Reconcile to indicate to exit the VM
// reconcile workflow early.
var ErrPendingRegister = pkgerr.NoRequeueNoErr(
	"has unmanaged volumes pending registration")

type reconciler struct{}

var _ vmconfig.Reconciler = reconciler{}

// New returns a new Reconciler for registering a VM's unmanaged volumes as
// PVCs.
func New() vmconfig.Reconciler {
	return reconciler{}
}

// Name returns the unique name used to identify the reconciler.
func (r reconciler) Name() string {
	return "unmanagedvolumes-register"
}

func (r reconciler) OnResult(
	_ context.Context,
	_ *vmopv1.VirtualMachine,
	_ mo.VirtualMachine,
	_ error) error {

	return nil
}

// +kubebuilder:rbac:groups=cns.vmware.com,resources=cnsregistervolumes,verbs=create;update;patch;get;list;watch;delete;deletecollection
// +kubebuilder:rbac:groups="",resources=persistentvolumeclaims,verbs=create;delete;get;list;watch;patch;update

// Reconcile ensures all non-PVC disks become PVCs.
func Reconcile(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vimClient *vim25.Client,
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	return New().Reconcile(ctx, k8sClient, vimClient, vm, moVM, configSpec)
}

// Reconcile ensures all non-PVC disks become PVCs.
func (r reconciler) Reconcile(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vimClient *vim25.Client,
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	if ctx == nil {
		panic("context is nil")
	}
	if k8sClient == nil {
		panic("k8sClient is nil")
	}
	if vimClient == nil {
		panic("vimClient is nil")
	}
	if vm == nil {
		panic("vm is nil")
	}

	logger := pkglog.FromContextOrDefault(ctx)

	if _, ok := vm.Annotations[pkgconst.NoUnmanagedVolumesRegisterAnnotationKey]; ok {
		logger.Info("Skipping register unmanaged volumes because of annotation")
		pkgcond.MarkFalse(
			vm,
			Condition,
			"NoUnmanagedVolumesRegisterAnnotation",
			"")
		return nil
	}

	// Check if the VM is in the middle of promoting linked cloned disks.
	for _, t := range pkgctx.GetVMRecentTasks(ctx) {
		// If so, then return early.
		if t.State == vimtypes.TaskInfoStateRunning {
			if t.DescriptionId == diskpromo.PromoteDisksTaskKey {
				logger.V(4).Info("Cannot register unmanaged volumes during disk promotion")
				pkgcond.MarkFalse(
					vm,
					Condition,
					ReasonPendingDiskPromotion,
					"")
				return nil
			}
		}
	}

	info, ok := pkgvol.FromContext(ctx)
	if !ok {
		info = pkgvol.GetVolumeInfoFromVM(vm, moVM)
	}

	// Filter any linked clones / FCDs from registration.
	info.Disks = pkgvol.FilterOutFCDs(info.Disks...)

	// Linked clones are not registered, but if they are going to be promoted
	// then they will need to be registered once promotion completes. Until
	// then the condition must not report True, otherwise operations gated on
	// it (e.g. snapshot creation) may run before the promoted disks are
	// registered.
	// The same disks the disk promotion reconciler promotes are used here, so
	// the condition cannot wait on a disk that will never be promoted.
	pendingPromotion := hasDisksPendingPromotion(vm, moVM)

	info.Disks = pkgvol.FilterOutLinkedClones(info.Disks...)
	info.Disks = pkgvol.FilterOutEmptyUUIDOrFilename(info.Disks...)

	// Any remaining disk with a parent backing is one whose current backing
	// is a snapshot delta. Registering such a disk would point CNS at the
	// delta file, which is removed when the snapshot is consolidated. Skip
	// these disks until the snapshot is removed. Whether they are still
	// pending registration is checked once the other registration work is
	// done.
	snapshotInfo := pkgvol.VolumeInfo{Volumes: info.Volumes}
	info.Disks = slices.DeleteFunc(
		info.Disks,
		func(d pkgvol.VirtualDiskInfo) bool {
			if d.HasParent {
				logger.Info("Skipping registration of disk backed by snapshot delta",
					"diskUUID", d.UUID,
					"fileName", d.FileName)
				snapshotInfo.Disks = append(snapshotInfo.Disks, d)
				return true
			}
			return false
		})

	// A disk registered with a CnsRegisterVolume gets a PV with the disk's
	// current capacity, and a PVC that requests more than the PV is never
	// bound. If the disk is about to be extended, ex. by
	// spec.advanced.bootDiskCapacity, wait for the extend and register the disk
	// on a later reconcile.
	if hasPendingDiskExtend(info, configSpec) {
		logger.Info("Skipping register unmanaged volumes until disk extend is applied")
		pkgcond.MarkFalse(
			vm,
			Condition,
			"PendingConfigUpdates",
			"")
		return nil
	}

	hasConfigSpecChanges, err := ensureUnmanagedDisksConfigsAreUpdated(
		ctx,
		k8sClient,
		vimClient,
		vm,
		configSpec,
		&info)
	if err != nil {
		pkgcond.MarkError(
			vm,
			Condition,
			"ErrConfigUpdate",
			err)
		return err
	}
	if hasConfigSpecChanges {
		pkgcond.MarkFalse(
			vm,
			Condition,
			"PendingConfigUpdates",
			"")
		return nil
	}

	hasPendingVolumes, err := registerUnmanagedDisks(
		ctx,
		k8sClient,
		vimClient,
		vm,
		info)
	if err != nil {
		pkgcond.MarkError(
			vm,
			Condition,
			"ErrRegistration",
			err)
		return err
	}
	if hasPendingVolumes {
		pkgcond.MarkFalse(
			vm,
			Condition,
			"PendingRegistration",
			"")
		return ErrPendingRegister
	}

	// Clean up CnsRegisterVolume objects that are complete (PVC is bound).
	hasPendingCRVs, err := cleanupCompletedCnsRegisterVolumesForVM(
		ctx,
		k8sClient,
		vm)
	if err != nil {
		pkgcond.MarkError(
			vm,
			Condition,
			"ErrCleanup",
			err)
		return err
	}

	// If CRVs exist but are not yet registered (e.g. the disk was filtered out
	// of info.Disks after a snapshot converted its backing to a delta chain),
	// the PVC-based pending check above would have returned false while the CRV
	// is still waiting for CNS to process it. Hold the condition False so that
	// operations that gate on it (e.g. snapshot creation) continue to wait.
	// We do NOT return ErrPendingRegister here — that would block the entire VM
	// reconcile (including power state). The condition being False is sufficient
	// to guard individual operations that care about registration state.
	if hasPendingCRVs {
		pkgcond.MarkFalse(
			vm,
			Condition,
			"PendingRegistration",
			"")
		return nil
	}

	snapshotDeltaMsg, err := getSnapshotDiskPendingRegistration(
		ctx, k8sClient, vm, snapshotInfo)
	if err != nil {
		pkgcond.MarkError(vm, Condition, "ErrRegistration", err)
		return err
	}

	// Clean up the VM status.
	cleanupVolumeStatus(vm)

	switch {
	case pendingPromotion:
		pkgcond.MarkFalse(
			vm,
			Condition,
			ReasonPendingDiskPromotion,
			"")
	case snapshotDeltaMsg != "":
		pkgcond.MarkFalse(
			vm,
			Condition,
			ReasonPendingSnapshotConsolidation,
			"%s",
			snapshotDeltaMsg)
	default:
		pkgcond.MarkTrue(vm, Condition)
	}
	return nil
}

// hasPendingDiskExtend returns true if the configSpec has a pending edit that
// increases the capacity of one of the disks to be registered.
func hasPendingDiskExtend(
	info pkgvol.VolumeInfo,
	configSpec *vimtypes.VirtualMachineConfigSpec) bool {

	if configSpec == nil {
		return false
	}

	for _, bdc := range configSpec.DeviceChange {
		dc := bdc.GetVirtualDeviceConfigSpec()
		if dc.Operation != vimtypes.VirtualDeviceConfigSpecOperationEdit {
			continue
		}
		vd, ok := dc.Device.(*vimtypes.VirtualDisk)
		if !ok {
			continue
		}
		for _, di := range info.Disks {
			if di.DeviceKey == vd.Key && vd.CapacityInBytes > di.CapacityInBytes {
				return true
			}
		}
	}

	return false
}

// getSnapshotDiskPendingRegistration checks registration independently of the
// live snapshot backing. It returns a non-empty message describing the first
// disk whose current backing is a snapshot delta and that is not yet
// registered, i.e. whose claim does not exist or is not bound.
//
// A bound PVC remains registered. An unclaimed disk is pending unless
// promotion is disabled, because a disk with promotion disabled may be a
// linked clone whose ancestry is hidden by the snapshot, and linked clones are
// never registered.
func getSnapshotDiskPendingRegistration(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	info pkgvol.VolumeInfo) (string, error) {

	const unblock = "delete the VM's snapshots to allow registration"

	for _, disk := range info.Disks {
		if !disk.HasParent {
			continue
		}

		volume := info.Volumes[disk.Target.String()]
		if volume == nil || volume.PersistentVolumeClaim == nil ||
			volume.PersistentVolumeClaim.ClaimName == "" {
			if vm.Spec.PromoteDisksMode == vmopv1.VirtualMachinePromoteDisksModeDisabled {
				continue
			}
			return fmt.Sprintf(
				"disk %q is backed by a snapshot delta and has no claim; %s",
				disk.FileName, unblock), nil
		}

		key := ctrlclient.ObjectKey{
			Namespace: vm.Namespace,
			Name:      volume.PersistentVolumeClaim.ClaimName,
		}
		var pvc corev1.PersistentVolumeClaim
		if err := k8sClient.Get(ctx, key, &pvc); err != nil {
			if apierrors.IsNotFound(err) {
				return fmt.Sprintf(
					"disk %q is backed by a snapshot delta and its claim %q "+
						"does not exist; %s",
					disk.FileName, key.Name, unblock), nil
			}
			return "", fmt.Errorf("failed to get pvc %s for snapshot disk: %w", key, err)
		}
		if pvc.Status.Phase != corev1.ClaimBound {
			return fmt.Sprintf(
				"disk %q is backed by a snapshot delta and its claim %q is "+
					"not bound; %s",
				disk.FileName, key.Name, unblock), nil
		}
	}
	return "", nil
}

// hasDisksPendingPromotion returns true if the VM has disks that the disk
// promotion reconciler is expected to promote.
func hasDisksPendingPromotion(
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine) bool {

	if vm.Spec.PromoteDisksMode == vmopv1.VirtualMachinePromoteDisksModeDisabled {
		return false
	}
	return len(diskpromo.GetChildDisks(moVM)) > 0
}

func ensureUnmanagedDisksConfigsAreUpdated(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vimClient *vim25.Client,
	vm *vmopv1.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec,
	info *pkgvol.VolumeInfo) (bool, error) {

	logger := pkglog.FromContextOrDefault(ctx).
		WithName("ensureUnmanagedDisksConfigsAreUpdated")
	logger.V(4).Info(
		"Ensuring unmanaged disks have storage policies and new capacities",
		"disks", info.Disks,
		"volumes", info.Volumes)

	var hasConfigSpecChanges bool

	sc2pol, pol2sc, err := ensureUnmanagedDisksHaveStoragePolicies(
		ctx,
		k8sClient,
		vimClient,
		vm,
		info)
	if err != nil {

		return false, err
	}

	if err := ensureUnmanagedDisksHaveUpdatedCapacity(
		ctx,
		k8sClient,
		vimClient,
		vm,
		info); err != nil {

		return false, err
	}

	// Update the disks with their intended policy ID / storage capacity.
	for i := range info.Disks {
		for _, pid := range info.Disks[i].ProfileIDs {
			if className := pol2sc[pid]; className != "" {
				info.Disks[i].StoragePolicyID = pid
				break
			}
		}

		newCapacity := info.Disks[i].NewCapacityInBytes

		if info.Disks[i].StoragePolicyID == "" || newCapacity > 0 {
			hasConfigSpecChanges = true

			var pid string
			if info.Disks[i].StoragePolicyID == "" {
				pid = sc2pol[info.Disks[i].StorageClass]
				info.Disks[i].StoragePolicyID = pid
			}

			alreadyChanged := false
			for j := range configSpec.DeviceChange {
				dc := configSpec.DeviceChange[j].GetVirtualDeviceConfigSpec()
				if info.Disks[i].DeviceKey == dc.Device.GetVirtualDevice().Key {
					if pid != "" {
						dc.Profile = append(
							dc.Profile,
							&vimtypes.VirtualMachineDefinedProfileSpec{
								ProfileId: pid,
							})
					}
					if b := newCapacity; b > 0 {
						dc.Device.(*vimtypes.VirtualDisk).CapacityInBytes = b
					}
					alreadyChanged = true
				}
			}
			if !alreadyChanged {
				dc := &vimtypes.VirtualDeviceConfigSpec{
					Operation: vimtypes.VirtualDeviceConfigSpecOperationEdit,
					Device:    info.Disks[i].Device,
				}
				if pid != "" {
					dc.Profile = append(
						dc.Profile,
						&vimtypes.VirtualMachineDefinedProfileSpec{
							ProfileId: pid,
						})
				}
				if b := newCapacity; b > 0 {
					dc.Device.(*vimtypes.VirtualDisk).CapacityInBytes = b
				}
				configSpec.DeviceChange = append(configSpec.DeviceChange, dc)
			}
		}
	}

	return hasConfigSpecChanges, nil
}

func ensureUnmanagedDisksHaveStoragePolicies(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vimClient *vim25.Client,
	vm *vmopv1.VirtualMachine,
	info *pkgvol.VolumeInfo) (
	map[string]string,
	map[string]string,
	error) {

	logger := pkglog.FromContextOrDefault(ctx).
		WithName("ensureUnmanagedDisksHaveStoragePolicies")

	// For information on lookup up the profile ID for a disk, see the doc
	// https://developer.broadcom.com/xapis/vmware-storage-policy-api/latest/pbm.ServerObjectRef.html.
	pbmClient, err := pbm.NewClient(ctx, vimClient)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get pbm client: %w", err)
	}

	var (
		pbmRefToDeviceKey = map[string]int32{}
		pbmRefs           = make([]pbmtypes.PbmServerObjectRef, len(info.Disks))
		// Track disk indices that need their storage class determined from
		// their actual storage profile (i.e., disks without an existing PVC).
		disksNeedingStorageClassFromProfile = map[int]struct{}{}
	)

	// Get the storage profile IDs used by the VM and disks (if any).
	for i, di := range info.Disks {
		// Get the PVC for this unmanaged disk if it already exists.
		var (
			obj = &corev1.PersistentVolumeClaim{}
			key = ctrlclient.ObjectKey{
				Namespace: vm.Namespace,
			}
		)
		if vol, ok := info.Volumes[di.Target.String()]; ok {
			if pvc := vol.PersistentVolumeClaim; pvc != nil {
				key.Name = pvc.ClaimName
			}
		}
		if key.Name == "" {
			// No PVC exists for this disk. We'll determine the storage class
			// from the disk's actual storage profile after querying it.
			disksNeedingStorageClassFromProfile[i] = struct{}{}
		} else {
			if err := k8sClient.Get(ctx, key, obj); err != nil {
				return nil, nil, fmt.Errorf(
					"failed to get pvc for unmanaged volumes: %w", err)
			}

			if scn := obj.Spec.StorageClassName; scn != nil && *scn != "" {
				// The unmanaged disk points to a PVC that has a defined storage
				// class, so use it.
				info.Disks[i].StorageClass = *scn
			} else {
				// Could not find a PVC with an existing storage class for the
				// unmanaged disk, so we'll determine it from the disk's actual
				// storage profile.
				disksNeedingStorageClassFromProfile[i] = struct{}{}
			}
		}

		// Add the disk to the list of PBM object references to query.
		pbmRefs[i] = pbmtypes.PbmServerObjectRef{
			ObjectType: "virtualDiskId",
			Key: fmt.Sprintf(
				"%s:%d",
				vm.Status.UniqueID,
				info.Disks[i].DeviceKey,
			),
		}
		pbmRefToDeviceKey[pbmRefs[i].Key] = info.Disks[i].DeviceKey
	}

	if len(pbmRefs) > 0 {
		logger.V(4).Info("Querying associated profiles", "pbmObjectRefs", pbmRefs)

		pbmResults, err := pbmClient.QueryAssociatedProfiles(ctx, pbmRefs)
		if err != nil {
			return nil, nil, fmt.Errorf(
				"failed to query associated profiles: %w", err)
		}

		logger.V(4).Info("Queried associated profiles", "result", pbmResults)
		for _, r := range pbmResults {
			if lp := len(r.ProfileId); lp > 0 {
				for i := range info.Disks {
					k := pbmRefToDeviceKey[r.Object.Key]
					if k == info.Disks[i].DeviceKey {
						for _, p := range r.ProfileId {
							if p.UniqueId != "" {
								info.Disks[i].ProfileIDs = append(
									info.Disks[i].ProfileIDs, p.UniqueId)
							}
						}
					}
				}
			}
		}
	}

	var (
		objList                storagev1.StorageClassList
		storageClassToPolicyID = map[string]string{}
		policyIDToStorageClass = map[string]string{}
	)

	// Collect the list of StorageClass/StoragePolicy mappings.
	if err := k8sClient.List(ctx, &objList); err != nil {
		return nil, nil, fmt.Errorf("failed to list storage classes: %w", err)
	}
	for _, i := range objList.Items {
		if !strings.HasSuffix(i.Name, "latebinding") {
			pid := i.Parameters["storagePolicyID"]
			storageClassToPolicyID[i.Name] = pid
			policyIDToStorageClass[pid] = i.Name
		}
	}

	// For disks that need their storage class determined from their actual
	// storage profile (i.e., disks without an existing PVC or with a PVC that
	// has no storage class), set the storage class based on the disk's profile.
	for i := range disksNeedingStorageClassFromProfile {
		storageClassSet := false
		for _, pid := range info.Disks[i].ProfileIDs {
			if className := policyIDToStorageClass[pid]; className != "" {
				info.Disks[i].StorageClass = className
				storageClassSet = true
				break
			}
		}
		// Only fall back to VM's storage class if the disk has no profile or
		// no matching storage class was found.
		if !storageClassSet {
			info.Disks[i].StorageClass = vm.Spec.StorageClass
		}
	}

	return storageClassToPolicyID, policyIDToStorageClass, nil
}

func ensureUnmanagedDisksHaveUpdatedCapacity(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	_ *vim25.Client,
	vm *vmopv1.VirtualMachine,
	info *pkgvol.VolumeInfo) error {

	// Get the requested capacity used by the disks.
	for i, di := range info.Disks {
		// Get the PVC for this unmanaged disk if it already exists.
		var (
			obj = &corev1.PersistentVolumeClaim{}
			key = ctrlclient.ObjectKey{
				Namespace: vm.Namespace,
			}
		)
		if vol, ok := info.Volumes[di.Target.String()]; ok {
			if pvc := vol.PersistentVolumeClaim; pvc != nil {
				key.Name = pvc.ClaimName
			}
		}
		if key.Name != "" {
			if err := k8sClient.Get(ctx, key, obj); err != nil {
				return fmt.Errorf(
					"failed to get pvc for unmanaged volumes: %w", err)
			}

			if r, ok := obj.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
				if d, ok := r.AsInt64(); ok {
					if d > di.CapacityInBytes {
						info.Disks[i].NewCapacityInBytes = d
					}
				}
			}
		}
	}

	return nil
}

// registerUnmanagedDisks uses a two-phase flow:
//  1. Ensure every unmanaged classic disk has a PVC and claimName on the VM
//     spec, then return pending so the volume batch controller can add unbound
//     PVCs (dataSourceRef → VM) to CnsNodeVMBatchAttachment.
//  2. On a later reconcile, wait until batch status shows the CSI volume-ID
//     cache miss text, then ensure CnsRegisterVolume for pending PVCs.
func registerUnmanagedDisks(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vimClient *vim25.Client,
	vm *vmopv1.VirtualMachine,
	info pkgvol.VolumeInfo) (bool, error) {

	logger := pkglog.FromContextOrDefault(ctx).WithName("registerUnmanagedDisks")
	logger.V(4).Info(
		"Registering unmanaged disks",
		"disks", info.Disks,
		"volumes", info.Volumes)

	var wroteClaims bool

	for _, di := range info.Disks {
		volume, ok := info.Volumes[di.Target.String()]
		if !ok {
			continue
		}

		pvcName := volume.Name
		if pvc := volume.PersistentVolumeClaim; pvc != nil {
			if pvc.ClaimName != "" {
				pvcName = pvc.ClaimName
			}
		}

		logger.V(4).Info("Phase 1: ensure PVC and claim for unmanaged disk",
			"disk", di, "volume", volume, "isFCD", di.FCD)

		pvc, err := ensurePVCForUnmanagedDisk(ctx, k8sClient, vm, pvcName, di)
		if err != nil {
			return false, fmt.Errorf(
				"failed to ensure pvc %s for disk %s: %w",
				pvcName, di.UUID, err)
		}

		if volume.PersistentVolumeClaim == nil ||
			volume.PersistentVolumeClaim.ClaimName != pvc.Name {
			wroteClaims = true
		}
		if volume.PersistentVolumeClaim == nil {
			volume.PersistentVolumeClaim = &vmopv1.PersistentVolumeClaimVolumeSource{}
		}
		volume.PersistentVolumeClaim.ClaimName = pvc.Name
	}

	if wroteClaims {
		return true, nil
	}

	batchShowsPVCVolumeIDCacheMiss, err := batchAttachReportsMissingPVCVolumeIDInCache(
		ctx, k8sClient, vm)
	if err != nil {
		return false, err
	}

	var hasPending bool

	for _, di := range info.Disks {
		volume, ok := info.Volumes[di.Target.String()]
		if !ok {
			continue
		}

		pvcName := volume.Name
		if pvc := volume.PersistentVolumeClaim; pvc != nil {
			if pvc.ClaimName != "" {
				pvcName = pvc.ClaimName
			}
		}

		pvcObj := &corev1.PersistentVolumeClaim{}
		key := ctrlclient.ObjectKey{Namespace: vm.Namespace, Name: pvcName}
		if err := k8sClient.Get(ctx, key, pvcObj); err != nil {
			return false, fmt.Errorf("failed to get pvc %s for registration phase: %w", key, err)
		}

		pending := pvcObj.Status.Phase == "" || pvcObj.Status.Phase == corev1.ClaimPending
		if !pending {
			continue
		}

		if !batchShowsPVCVolumeIDCacheMiss {
			hasPending = true
			continue
		}

		logger.V(4).Info("Phase 2: PVC pending, batch status shows volume ID cache miss; ensuring CnsRegisterVolume",
			"pvc", pvcObj.Name,
			"isFCD", di.FCD)

		if _, err := ensureCnsRegisterVolumeForDisk(
			ctx,
			k8sClient,
			vimClient,
			vm,
			pvcObj,
			di); err != nil {
			return false, fmt.Errorf(
				"failed to ensure CnsRegisterVolume %s: %w",
				pvcObj.Name, err)
		}
		hasPending = true
	}

	return hasPending, nil
}

// ensurePVCForUnmanagedDisk ensures a PVC exists for an unmanaged disk.
func ensurePVCForUnmanagedDisk(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	pvcName string,
	diskInfo pkgvol.VirtualDiskInfo) (*corev1.PersistentVolumeClaim, error) {

	const virtualMachine = "VirtualMachine"

	var (
		obj = &corev1.PersistentVolumeClaim{}
		key = ctrlclient.ObjectKey{
			Namespace: vm.Namespace,
			Name:      pvcName,
		}

		expDSRef = corev1.TypedObjectReference{
			APIGroup: &vmopv1.GroupVersion.Group,
			Kind:     virtualMachine,
			Name:     vm.Name,
		}

		expOwnerRef = metav1.OwnerReference{
			APIVersion: vmopv1.GroupVersion.String(),
			Kind:       virtualMachine,
			Name:       vm.Name,
			UID:        vm.UID,
		}
	)

	if err := k8sClient.Get(ctx, key, obj); err != nil {

		if !apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("failed to get pvc %s: %w", key, err)
		}

		//
		// The PVC is not found, create a new one.
		//

		// Set the object metadata.
		obj.Name = pvcName
		obj.Namespace = vm.Namespace

		// Set an OwnerRef on the PVC pointing back to the VM.
		obj.OwnerReferences = []metav1.OwnerReference{expOwnerRef}

		// Assign the storage class to the PVC.
		obj.Spec.StorageClassName = &diskInfo.StorageClass

		// Assign the disk backing type.
		obj.Annotations = map[string]string{
			DiskBackingAnnotation: string(diskInfo.BackingType),
		}

		// BMV: Make the registration of the disk match that of the VM's. This is a
		// workaround for when the VM encryption class's provider  is not the same
		// type as the default provider.
		// Ultimately though, similar to the processing that is done in
		// vmCreateGenConfigSpecImagePVCDataSourceRefs(), the crypto reconciler
		// on create, should check if there is a placeholder PVC for an image's disk
		// and use that - not the VM's - encryption class for the disk's crypto. This
		// isn't ideal since we'll always use the VM's class here, but for the
		// short term after registration the PVC's encryption class can be updated.
		if c := vm.Spec.Crypto; c != nil && c.EncryptionClassName != "" {
			obj.Annotations[pkgconst.PVCEncryptionClassNameAnnotation] = c.EncryptionClassName
		}

		// Any disks already attached to the VM should be assumed as Block if
		// RAC is enabled.
		volumeMode := corev1.PersistentVolumeBlock
		if !pkgcfg.FromContext(ctx).Features.VMSharedDisks {
			volumeMode = corev1.PersistentVolumeFilesystem
		}
		obj.Spec.VolumeMode = new(volumeMode)

		// Set dataSourceRef to point to this VM.
		obj.Spec.DataSourceRef = &expDSRef

		// Set the PVC's AccessModes to ReadWriteMany if the existing,
		// underlying disk has a sharing mode set to MultiWriter. Otherwise init
		// the PVC's AccessModes to ReadWriteOnce.
		if diskInfo.Sharing == vimtypes.VirtualDiskSharingSharingMultiWriter {
			obj.Spec.AccessModes = []corev1.PersistentVolumeAccessMode{
				corev1.ReadWriteMany,
			}
		} else {
			obj.Spec.AccessModes = []corev1.PersistentVolumeAccessMode{
				corev1.ReadWriteOnce,
			}
		}

		// Initialize the requested size of the PVC to the current capacity of
		// the existing disk.
		obj.Spec.Resources.Requests = corev1.ResourceList{
			corev1.ResourceStorage: ptr.Deref(
				kubeutil.BytesToResource(diskInfo.CapacityInBytes)),
		}

		// Create the PVC.
		if err := k8sClient.Create(ctx, obj); err != nil {
			return nil, fmt.Errorf("failed to create pvc %s: %w", key, err)
		}

		return obj, nil
	}

	var (
		hasDSRef       bool
		hasOwnerRef    bool
		hasBackingType bool
	)

	// Check to see if the PVC already has the expected OwnerRef.
	for _, r := range obj.OwnerReferences {
		if r.APIVersion == expOwnerRef.APIVersion &&
			r.Kind == expOwnerRef.Kind &&
			r.Name == expOwnerRef.Name &&
			r.UID == expOwnerRef.UID {

			hasOwnerRef = true
			break
		}
	}

	// Check to see if the PVC already has the expected DataSourceRef.
	if dsRef := obj.Spec.DataSourceRef; dsRef != nil {
		if dsRef.APIGroup != nil &&
			*dsRef.APIGroup == *expDSRef.APIGroup &&
			dsRef.Kind == expDSRef.Kind &&
			dsRef.Name == expDSRef.Name {

			hasDSRef = true
		}
	}

	// Check to see if the PVC already has the backing type.
	if obj.Annotations[DiskBackingAnnotation] == string(diskInfo.BackingType) {
		hasBackingType = true
	}

	if hasOwnerRef && hasDSRef && hasBackingType {
		return obj, nil
	}

	objPatch := ctrlclient.MergeFrom(obj.DeepCopy())

	// Ensure the PVC's dataSourceRef to point to this VM.
	obj.Spec.DataSourceRef = &expDSRef

	// And the OwnerReference to the PVC that points back to the VM.
	if !hasOwnerRef {
		obj.OwnerReferences = append(obj.OwnerReferences, expOwnerRef)
	}

	// Add the backing type.
	if !hasBackingType {
		if obj.Annotations == nil {
			obj.Annotations = map[string]string{}
		}
		obj.Annotations[DiskBackingAnnotation] = string(diskInfo.BackingType)
	}

	if err := k8sClient.Patch(ctx, obj, objPatch); err != nil {
		return nil, fmt.Errorf("failed to patch pvc %s: %w", key, err)
	}

	return obj, nil
}

// ensureCnsRegisterVolumeForDisk ensures a CnsRegisterVolume exists for an
// unmanaged disk.
func ensureCnsRegisterVolumeForDisk(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	_ *vim25.Client,
	vm *vmopv1.VirtualMachine,
	pvc *corev1.PersistentVolumeClaim,
	diskInfo pkgvol.VirtualDiskInfo) (*cnsv1alpha1.CnsRegisterVolume, error) {

	var (
		obj = &cnsv1alpha1.CnsRegisterVolume{}
		key = ctrlclient.ObjectKey{
			Namespace: vm.Namespace,
			Name:      pvc.Name,
		}
	)

	if err := k8sClient.Get(ctx, key, obj); err != nil {
		if !apierrors.IsNotFound(err) {
			return nil, fmt.Errorf(
				"failed to get CnsRegisterVolume %s: %w", key, err)
		}
	} else if metav1.IsControlledBy(obj, vm) {
		// The CRV already exists and belongs to this VM instance.
		return obj, nil
	} else {
		// A CnsRegisterVolume with this name exists but is not owned by
		// this VM (e.g. an orphan left behind when its owning VM's
		// controller owner reference was removed out-of-band before the
		// VM was deleted). Trusting its Status.Registered would silently
		// skip real registration for the current VM's disk, so delete the
		// stale object and fall through to create a fresh one.
		if err := k8sClient.Delete(ctx, obj); err != nil && !apierrors.IsNotFound(err) {
			return nil, fmt.Errorf(
				"failed to delete stale CnsRegisterVolume %s: %w", key, err)
		}
		*obj = cnsv1alpha1.CnsRegisterVolume{}
	}

	// Create a new CRV: either none existed, or the existing one was a
	// stale, foreign object that was just deleted above.
	//
	// Set the object metadata.
	obj.Name = pvc.Name
	obj.Namespace = vm.Namespace

	// Set a ControllerOwnerRef on the CRV pointing back to the VM. This
	// owner ref, not a label, is what associates the CRV with the VM --
	// VM names may exceed the 63-character limit for label values.
	obj.OwnerReferences = []metav1.OwnerReference{
		{
			APIVersion:         vmopv1.GroupVersion.String(),
			BlockOwnerDeletion: new(true),
			Controller:         new(true),
			Kind:               "VirtualMachine",
			Name:               vm.Name,
			UID:                vm.UID,
		},
	}

	// Get the datastore URL for the provided file name.
	finder := pkgctx.GetFinder(ctx)
	if finder == nil {
		return nil, errors.New("failed to get finder from context")
	}
	datastoreURL, err := pkgdatastore.GetDatastoreURLFromDatastorePath(
		ctx,
		finder,
		diskInfo.FileName)
	if err != nil {
		return nil, fmt.Errorf(
			"failed to get datastore url for %q: %w",
			diskInfo.FileName, err)
	}

	var (
		volumeMode    corev1.PersistentVolumeMode
		vmSharedDisks = pkgcfg.FromContext(ctx).Features.VMSharedDisks
	)

	switch {
	case pvc.Spec.VolumeMode != nil:
		volumeMode = *pvc.Spec.VolumeMode

		if !vmSharedDisks &&
			volumeMode != corev1.PersistentVolumeFilesystem {
			return nil, fmt.Errorf(
				"volume mode %s not supported unless VMSharedDisks is enabled",
				volumeMode)
		}

	case !vmSharedDisks:
		volumeMode = corev1.PersistentVolumeFilesystem
	default:
		volumeMode = corev1.PersistentVolumeBlock
	}

	obj.Spec = cnsv1alpha1.CnsRegisterVolumeSpec{
		PvcName:     pvc.Name,
		DiskURLPath: datastoreURL,
		VolumeMode:  volumeMode,
	}

	// Set the AccessMode to ReadWriteMany if the existing,
	// underlying disk has a sharing mode set to MultiWriter. Otherwise init
	// the AccessMode to ReadWriteOnce.
	if diskInfo.Sharing == vimtypes.VirtualDiskSharingSharingMultiWriter {
		obj.Spec.AccessMode = corev1.ReadWriteMany
	} else {
		obj.Spec.AccessMode = corev1.ReadWriteOnce
	}

	// Set the disk backing type.
	obj.Spec.BackingType = string(diskInfo.BackingType)

	// Create the CRV.
	if err := k8sClient.Create(ctx, obj); err != nil {
		return nil, fmt.Errorf("failed to create crv %s: %w", key, err)
	}

	return obj, nil
}

// cleanupCompletedCnsRegisterVolumesForVM cleans up CnsRegisterVolume objects
// for a VM where the CnsRegisterVolume has been successfully registered.
// It returns true if any CRVs for the VM still have Status.Registered=false,
// indicating that CNS has not yet completed processing them.
func cleanupCompletedCnsRegisterVolumesForVM(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine) (bool, error) {

	// List all CnsRegisterVolume objects in the VM's namespace and filter to
	// those owned by this VM.
	crvList := &cnsv1alpha1.CnsRegisterVolumeList{}
	if err := k8sClient.List(
		ctx,
		crvList,
		ctrlclient.InNamespace(vm.Namespace)); err != nil {

		return false, fmt.Errorf(
			"failed to list CnsRegisterVolume objects for VM %s: %w",
			vm.NamespacedName(), err)
	}
	crvList.Items = slices.DeleteFunc(crvList.Items,
		func(crv cnsv1alpha1.CnsRegisterVolume) bool {
			return !metav1.IsControlledBy(&crv, vm)
		})

	logger := pkglog.FromContextOrDefault(ctx).
		WithName("cleanupCompletedCnsRegisterVolumesForVM")

	// Only delete CnsRegisterVolume objects where Status.Registered is true.
	// The CRV controller in CSI sets Status.Registered = true once the PVC is
	// bound and the registration is complete.

	// Note: there is one more case where we would end up leaking
	// CNSRegisterVolumes when somehow there is another
	// CnsRegisterVolume resource with a different PVC name. In that
	// case, CSI marks the status as error with "duplicate request".
	// In that case, the CRV never gets to registered, and we will
	// never clean that up. However, that is an extremely rare case
	// for which we would want the reconcile to fail.
	var (
		errs       []error
		hasPending bool
	)
	for _, crv := range crvList.Items {
		if !crv.Status.Registered {
			if crv.Status.Error != "" {
				// The CRV has a permanent error (e.g. CNS rejected it with
				// vmodl.fault.InvalidArgument after a snapshot race). It will
				// not self-resolve; manual intervention is required.
				logger.Error(nil, "CnsRegisterVolume has a permanent error",
					"crv", crv.Name,
					"error", crv.Status.Error)
			} else {
				logger.V(4).Info(
					"Skipping deletion of CnsRegisterVolume - not yet registered",
					"crv", crv.Name)
			}
			hasPending = true
			continue
		}

		logger.V(4).Info("Deleting completed CnsRegisterVolume",
			"crv", crv.Name)

		if err := k8sClient.Delete(ctx, &crv); err != nil {
			if !apierrors.IsNotFound(err) {
				errs = append(errs, fmt.Errorf(
					"failed to delete CnsRegisterVolume %s: %w",
					crv.Name, err))
			}
		}
	}

	return hasPending, errors.Join(errs...)
}

// cleanupVolumeStatus remove any status entries for classic disks that have
// been promoted to PVCs.
func cleanupVolumeStatus(vm *vmopv1.VirtualMachine) {
	ev := map[string]struct{}{}
	for _, v := range vm.Status.Volumes {
		if v.DiskUUID != "" && v.Type == vmopv1.VolumeTypeManaged {
			ev[v.DiskUUID] = struct{}{}
		}
	}
	vm.Status.Volumes = slices.DeleteFunc(vm.Status.Volumes,
		func(e vmopv1.VirtualMachineVolumeStatus) bool {
			switch e.Type {
			case vmopv1.VolumeTypeClassic:
				_, shouldDelete := ev[e.DiskUUID]
				return shouldDelete
			default:
				return false
			}
		})
}

// batchAttachReportsMissingPVCVolumeIDInCache returns true when the
// CnsNodeVMBatchAttachment status conditions include the CSI driver's volume-ID
// cache miss text (GetVolumeIDFromPVCName). CSI does not surface this per PVC
// on the object; the reconciler treats any condition message containing
// csiErrFailedToFindVolumeIDForPVCPrefix as the signal that it is safe to
// ensure CnsRegisterVolume for pending placeholder PVCs.
func batchAttachReportsMissingPVCVolumeIDInCache(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
) (bool, error) {

	ba := &cnsv1alpha1.CnsNodeVMBatchAttachment{}
	key := ctrlclient.ObjectKey{
		Namespace: vm.Namespace,
		Name:      pkgutil.CNSBatchAttachmentNameForVM(vm.Name),
	}
	if err := k8sClient.Get(ctx, key, ba); err != nil {
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}

	if vmopv1util.CnsNodeVMBatchAttachmentReportsCacheMiss(ba) {
		return true, nil
	}

	return false, nil
}
