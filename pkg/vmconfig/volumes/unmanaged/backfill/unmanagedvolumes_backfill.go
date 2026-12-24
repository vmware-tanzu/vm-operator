// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package backfill

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	pkgvol "github.com/vmware-tanzu/vm-operator/pkg/util/volumes"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig"
)

// Condition is the name of the condition that stores the result.
const Condition = "VirtualMachineUnmanagedVolumesBackfilled"

// ErrPendingBackfill is returned from Reconcile to indicate to exit the VM
// reconcile workflow early.
var ErrPendingBackfill = pkgerr.NoRequeueNoErr(
	"has unmanaged volumes pending backfill")

type reconciler struct{}

var _ vmconfig.Reconciler = reconciler{}

// New returns a new Reconciler for backfilling a VM's unmanaged volumes into
// the VM spec.
func New() vmconfig.Reconciler {
	return reconciler{}
}

// Name returns the unique name used to identify the reconciler.
func (r reconciler) Name() string {
	return "unmanagedvolumes-backfill"
}

func (r reconciler) OnResult(
	_ context.Context,
	_ *vmopv1.VirtualMachine,
	_ mo.VirtualMachine,
	_ error) error {

	return nil
}

// Reconcile ensures all unmanaged volumes are backfilled into the VM spec.
func Reconcile(
	ctx context.Context,
	_ ctrlclient.Client,
	_ *vim25.Client,
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	_ *vimtypes.VirtualMachineConfigSpec) error {

	return New().Reconcile(ctx, nil, nil, vm, moVM, nil)
}

// Reconcile ensures all unmanaged volumes are backfilled into the VM spec.
func (r reconciler) Reconcile(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	_ *vim25.Client,
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	if ctx == nil {
		panic("context is nil")
	}
	if vm == nil {
		panic("vm is nil")
	}

	if pkgcond.IsTrue(vm, Condition) {
		return nil
	}

	info, ok := pkgvol.FromContext(ctx)
	if !ok {
		info = pkgvol.GetVolumeInfoFromVM(vm, moVM)
	}

	// Filter out any FCDs.
	info.Disks = pkgvol.FilterOutFCDs(info.Disks...)
	info.Disks = pkgvol.FilterOutEmptyUUIDOrFilename(info.Disks...)

	// Process each unmanaged disk.
	updatedSpec, err := updateSpecWithUnmanagedDisks(
		ctx,
		vm,
		info)

	if err != nil {
		pkgcond.MarkError(
			vm,
			Condition,
			"Failed",
			err)
		return err
	}

	if updatedSpec {
		pkgcond.MarkFalse(
			vm,
			Condition,
			"Pending",
			"")
		return ErrPendingBackfill
	}

	pkgcond.MarkTrue(vm, Condition)
	return nil
}

// unmanagedDiskVolumeName returns the name of the volume, and so of the PVC,
// backfilled for an unmanaged disk. When MultiwriterDiskVMotion is enabled, a
// multi-writer disk can be shared by several imported VMs, so its name is
// derived from the disk UUID, which is the same on every VM that has the disk:
// each of those VMs then resolves the disk to the same PVC instead of creating
// its own. Any other disk gets a random name scoped to the VM.
func unmanagedDiskVolumeName(
	ctx context.Context,
	vmName string,
	di pkgvol.VirtualDiskInfo) string {

	if pkgcfg.FromContext(ctx).Features.MultiwriterDiskVMotion &&
		di.Sharing == vimtypes.VirtualDiskSharingSharingMultiWriter {
		return strings.ToLower(
			strings.NewReplacer("-", "", " ", "").Replace(di.UUID))
	}
	return pkgutil.GeneratePVCName(vmName, uuid.NewString())
}

func updateSpecWithUnmanagedDisks(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	info pkgvol.VolumeInfo) (bool, error) {

	var (
		errors     []string
		logger     = pkglog.FromContextOrDefault(ctx)
		newVolumes []vmopv1.VirtualMachineVolume
	)

	logger.V(4).Info("Get unmanaged volume info",
		"vm.spec.volumes", vm.Spec.Volumes, "info", info)

	for _, di := range info.Disks {
		// Step 1: Look for existing volume entry with the disk target ID.
		if _, exists := info.Volumes[di.Target.String()]; !exists {
			var errMessages []string
			diskName := unmanagedDiskVolumeName(ctx, vm.Name, di)

			// Convert vSphere disk mode to VM Operator disk mode
			diskMode, err := pkgutil.GetVolumeDiskModeFromDiskMode(di.DiskMode)
			if err != nil {
				errMessages = append(errMessages,
					fmt.Sprintf("%s for volume: %s", err.Error(), diskName))
			}

			// Convert vSphere sharing mode to VM Operator sharing mode
			sharingMode, err := pkgutil.GetVolumeSharingModeFromDiskSharing(di.Sharing)
			if err != nil {
				errMessages = append(errMessages,
					fmt.Sprintf("%s for volume: %s", err.Error(), diskName))
			}

			if len(errMessages) > 0 {
				errors = append(errors, errMessages...)
				continue
			}

			// Step 2: If no such entry exists, prepare to add one.
			newVolSpec := vmopv1.VirtualMachineVolume{
				Name:                diskName,
				ControllerBusNumber: ptr.To(info.Controllers[di.ControllerKey].Bus),
				ControllerType:      info.Controllers[di.ControllerKey].Type,
				UnitNumber:          di.UnitNumber,
				Removable:           ptr.To(false),
				DiskMode:            diskMode,
				SharingMode:         sharingMode,
			}

			newVolumes = append(newVolumes, newVolSpec)
			logger.Info("Backfilled unmanaged volume to spec",
				"volume", newVolSpec)
		}
	}

	if len(errors) > 0 {
		return false, fmt.Errorf("failed to backfill unmanaged volumes: %s",
			strings.Join(errors, ". "))
	}

	if len(newVolumes) > 0 {
		vm.Spec.Volumes = append(vm.Spec.Volumes, newVolumes...)
		return true, nil
	}

	return false, nil
}
