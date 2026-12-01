// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package diskpromo

import (
	"context"
	"fmt"
	"time"

	"github.com/vmware/govmomi/fault"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig"
)

var ErrPromoteDisks = pkgerr.NoRequeueNoErr("promoting disks")

type reconciler struct{}

var _ vmconfig.Reconciler = reconciler{}

const (
	ReasonTaskError          = "DiskPromotionTaskError"
	ReasonTaskTransientError = "DiskPromotionTaskTransientError"
	ReasonPending            = "DiskPromotionPending"
	ReasonRunning            = "DiskPromotionRunning"

	PromoteDisksTaskKey = "VirtualMachine.promoteDisks"

	// staleBackingsWindow is how long after a successful promotion task the
	// VM's disk backings may still predate the promotion.
	staleBackingsWindow = 30 * time.Second
)

// New returns a new Reconciler for a VM's disk promotion state.
func New() vmconfig.Reconciler {
	return reconciler{}
}

// Name returns the unique name used to identify the reconciler.
func (r reconciler) Name() string {
	return "diskpromo"
}

func (r reconciler) OnResult(
	_ context.Context,
	_ *vmopv1.VirtualMachine,
	_ mo.VirtualMachine,
	_ error) error {

	return nil
}

// Reconcile configures the VM's disk promotion settings.
func Reconcile(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vimClient *vim25.Client,
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	_ *vimtypes.VirtualMachineConfigSpec) error {

	return New().Reconcile(ctx, k8sClient, vimClient, vm, moVM, nil)
}

// Reconcile performs an online promotion of any of a VM's linked-clone disks to
// full clones. This reconciler is a no-op for VMs that do not yet exists and/or
// are not powered on.
func (r reconciler) Reconcile(
	ctx context.Context,
	_ ctrlclient.Client,
	vimClient *vim25.Client,
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	_ *vimtypes.VirtualMachineConfigSpec) error {

	if ctx == nil {
		panic("context is nil")
	}
	if vimClient == nil {
		panic("vimClient is nil")
	}
	if vm == nil {
		panic("vm is nil")
	}

	if moVM.Config == nil {
		// Skip VMs that are not yet created.
		return nil
	}

	var (
		runningTaskInfo []vimtypes.TaskInfo
		logger          = pkglog.FromContextOrDefault(ctx)
	)

	recentTasks := pkgctx.GetVMRecentTasks(ctx)

	// Check if the VM has any outstanding tasks.
	for _, t := range recentTasks {

		// If there is a task that is already running then do not promote the
		// disks right now.
		if t.State == vimtypes.TaskInfoStateRunning {
			if t.DescriptionId == PromoteDisksTaskKey {
				pkgcond.MarkFalse(
					vm,
					vmopv1.VirtualMachineDiskPromotionSynced,
					ReasonRunning,
					"%s",
					"Promotion is running")
				return nil
			}

			runningTaskInfo = append(runningTaskInfo, t)
		} else if t.DescriptionId == PromoteDisksTaskKey {

			// If the task is an online promote disk task, then check if it is
			// completed or in error.
			switch t.State {

			case vimtypes.TaskInfoStateError:
				if handleErroredPromotion(vm, recentTasks, t) {
					return nil
				}
				continue

			case vimtypes.TaskInfoStateSuccess:
				if handleSucceededPromotion(vm, moVM, t) {
					return nil
				}
				// The task completed a while ago and child disks remain, e.g.
				// a disk was added after the task ran. Keep checking the other
				// tasks, then fall through so the remaining disks are promoted
				// or, if promotion is disabled, the condition is removed.
				continue
			default:
				// Other task states require no handling here.
			}
		}
	}

	logger = logger.WithValues("mode", vm.Spec.PromoteDisksMode)

	logger.V(4).Info("Finding candidates for disk promotion")

	if vm.Spec.PromoteDisksMode == vmopv1.VirtualMachinePromoteDisksModeDisabled {
		// Skip VMs that do not request promotion.
		pkgcond.Delete(vm, vmopv1.VirtualMachineDiskPromotionSynced)
		return nil
	}

	allDisks, childDisks := getChildDisks(moVM)

	logger = logger.WithValues(
		"totalDisks", len(allDisks),
		"childDisks", len(childDisks))

	if len(childDisks) == 0 {
		if c := pkgcond.Get(
			vm,
			vmopv1.VirtualMachineDiskPromotionSynced); c != nil {

			if c.Reason == ReasonRunning {

				// If the VM has the VirtualMachineDiskPromotionSynced
				// condition with a Reason=Running, and the VM no longer has
				// any child disks that are candidates for promotion, it means
				// promotion completed successfully. However, for some reason
				// the code up above that marks the condition as True did not
				// execute. This is because the disk promo Task went out of
				// scope and was not found by the time the VM was reconciled
				// again.
				//
				// Ensure the promotion is marked completed.
				pkgcond.MarkTrue(
					vm,
					vmopv1.VirtualMachineDiskPromotionSynced)
			}
		} else {
			logger.V(4).Info(
				"Skipping disk promotion for VM with no disks to promote")
			// Mark the condition as True so that downstream consumers
			// (e.g. snapshot reconciliation) are not blocked waiting for
			// promotion that will never occur.
			pkgcond.MarkTrue(
				vm,
				vmopv1.VirtualMachineDiskPromotionSynced)
		}
		return nil
	}

	logger.V(4).Info("Checking if disks can be promoted")

	if len(runningTaskInfo) > 0 {
		for _, t := range runningTaskInfo {
			logger.V(4).Info("Skipping disk promotion for VM with running task",
				"taskRef", t.Task.Value,
				"taskDescriptionID", t.DescriptionId)
		}
		pkgcond.MarkFalse(
			vm,
			vmopv1.VirtualMachineDiskPromotionSynced,
			ReasonPending,
			"Cannot promote disks when VM has a running task")
		return nil
	}

	switch vm.Spec.PromoteDisksMode {
	case vmopv1.VirtualMachinePromoteDisksModeOnline:
		if moVM.Snapshot != nil && moVM.Snapshot.CurrentSnapshot != nil {
			// Skip VMs that have snapshots.
			pkgcond.MarkFalse(
				vm,
				vmopv1.VirtualMachineDiskPromotionSynced,
				ReasonPending,
				"Cannot online promote disks when VM has a snapshot")
			logger.V(4).Info(
				"Skipping online disk promotion for VM with snapshot(s)")
			return nil
		}

		if moVM.Runtime.PowerState != vimtypes.VirtualMachinePowerStatePoweredOn {
			pkgcond.MarkFalse(
				vm,
				vmopv1.VirtualMachineDiskPromotionSynced,
				ReasonPending,
				"Pending VM powered on")
			logger.V(4).Info(
				"Skipping online disk promotion until VM powered on")
			return nil
		}

		if moVM.Guest != nil &&
			moVM.Guest.CustomizationInfo != nil {

			custStatus := vimtypes.GuestInfoCustomizationStatus(
				moVM.Guest.CustomizationInfo.CustomizationStatus)

			switch custStatus {
			case vimtypes.GuestInfoCustomizationStatusTOOLSDEPLOYPKG_PENDING,
				vimtypes.GuestInfoCustomizationStatusTOOLSDEPLOYPKG_RUNNING:

				pkgcond.MarkFalse(
					vm,
					vmopv1.VirtualMachineDiskPromotionSynced,
					ReasonPending,
					"Pending guest customization")
				logger.V(4).Info(
					"Skipping online disk promotion for guest customization")
				return nil
			default:
				// Other customization states do not block promotion.
			}
		}

	case vmopv1.VirtualMachinePromoteDisksModeOffline:
		if moVM.Runtime.PowerState != vimtypes.VirtualMachinePowerStatePoweredOff {
			// Skip VMs that are not powered off.
			pkgcond.MarkFalse(
				vm,
				vmopv1.VirtualMachineDiskPromotionSynced,
				ReasonPending,
				"Pending VM powered off")
			logger.V(4).Info(
				"Skipping offline disk promotion until VM is powered off")
			return nil
		}
	case vmopv1.VirtualMachinePromoteDisksModeDisabled:
		// Disabled mode is handled above.
	}

	logger.Info("Promoting disks")

	obj := object.NewVirtualMachine(vimClient, moVM.Self)
	task, err := obj.PromoteDisks(ctx, true, childDisks)
	if err != nil {
		return fmt.Errorf("failed to call promote disks task: %w", err)
	}

	logger.Info("Disk promotion task created",
		"taskRef", task.Reference().Value)

	// Indicate that promotion has started.
	pkgcond.MarkTrue(
		vm,
		vmopv1.VirtualMachineDiskPromotionStarted)

	pkgcond.MarkFalse(
		vm,
		vmopv1.VirtualMachineDiskPromotionSynced,
		ReasonRunning,
		"%s",
		"Promotion is running")

	return ErrPromoteDisks
}

// handleSucceededPromotion updates the VM's promotion condition for a
// successful promotion task. It returns true if the condition reflects the
// task, or false if child disks remain that the task does not account for.
func handleSucceededPromotion(
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	t vimtypes.TaskInfo) bool {

	// Only report the promotion as synced once the backings show no remaining
	// child disks. Otherwise downstream consumers (e.g. unmanaged disk
	// registration and snapshot creation) may act on a VM whose promoted
	// disks they have not yet observed.
	if len(GetChildDisks(moVM)) == 0 {
		pkgcond.MarkTrue(
			vm,
			vmopv1.VirtualMachineDiskPromotionSynced)
		return true
	}

	// The VM's properties and its recent tasks are fetched with separate
	// calls, so a task that only just completed may report success while the
	// disk backings in moVM still predate the promotion. Wait for the updated
	// backings, unless promotion is no longer requested.
	if vm.Spec.PromoteDisksMode != vmopv1.VirtualMachinePromoteDisksModeDisabled &&
		t.CompleteTime != nil &&
		time.Since(*t.CompleteTime) < staleBackingsWindow {

		pkgcond.MarkFalse(
			vm,
			vmopv1.VirtualMachineDiskPromotionSynced,
			ReasonRunning,
			"%s",
			"Promotion completed, pending updated disk backings")
		return true
	}

	return false
}

// handleErroredPromotion updates the VM's promotion condition for a failed
// promotion task. It returns true if the error is terminal for this
// reconcile, or false if promotion may be attempted again.
func handleErroredPromotion(
	vm *vmopv1.VirtualMachine,
	recentTasks []vimtypes.TaskInfo,
	t vimtypes.TaskInfo) bool {

	// A transient fault (e.g. ConcurrentAccess) means a competing vSphere
	// operation was in flight when this task was attempted. The fault is
	// self-resolving once that operation finishes — no operator action is
	// required.
	//
	// Continuing the loop instead of returning allows the next reconcile to
	// issue a fresh PromoteDisks task without waiting for the errored task to
	// expire from RecentTask (~10 minutes). Two invariants ensure this does
	// not create duplicate tasks:
	//
	//   1. If a PromoteDisks task is still running, the loop returns early
	//      before reaching obj.PromoteDisks.
	//   2. If the competing operation is still running, the runningTaskInfo
	//      guard blocks obj.PromoteDisks until it completes.
	//
	// Ordering in RecentTask is also not a concern. All transient-errored
	// tasks are skipped regardless of how many exist or where they appear.
	// Any running PromoteDisks task encountered anywhere in the loop still
	// returns early and takes precedence.
	if fault.IsTransientError(t.Error) {
		pkgcond.MarkFalse(
			vm,
			vmopv1.VirtualMachineDiskPromotionSynced,
			ReasonTaskTransientError,
			"%s",
			t.Error.LocalizedMessage)
		return false
	}

	// A later successful PromoteDisks task supersedes this error, regardless
	// of where either task appears in RecentTask. Otherwise an old error
	// could block promotion of any disks that remain after that success until
	// the error expires.
	if hasLaterSuccessfulPromotion(recentTasks, t) {
		return false
	}

	pkgcond.MarkFalse(
		vm,
		vmopv1.VirtualMachineDiskPromotionSynced,
		ReasonTaskError,
		"%s",
		t.Error.LocalizedMessage)
	return true
}

// hasLaterSuccessfulPromotion returns true if tasks contains a successful
// PromoteDisks task that completed after errTask. A task with no completion
// time is not treated as later.
func hasLaterSuccessfulPromotion(
	tasks []vimtypes.TaskInfo,
	errTask vimtypes.TaskInfo) bool {

	if errTask.CompleteTime == nil {
		return false
	}
	for _, t := range tasks {
		if t.DescriptionId == PromoteDisksTaskKey &&
			t.State == vimtypes.TaskInfoStateSuccess &&
			t.CompleteTime != nil &&
			t.CompleteTime.After(*errTask.CompleteTime) {

			return true
		}
	}
	return false
}

// GetChildDisks returns the VM's classic, file-based disks that have parent
// backings and are not participating in snapshots, i.e. the disks this
// reconciler promotes when promotion is enabled.
func GetChildDisks(moVM mo.VirtualMachine) []vimtypes.VirtualDisk {
	_, childDisks := getChildDisks(moVM)
	return childDisks
}

// getChildDisks returns all of the VM's disks and the subset of classic,
// file-based disks that have parent backings and are not participating in
// snapshots, i.e. the candidates for promotion.
func getChildDisks(
	moVM mo.VirtualMachine) (
	allDisks object.VirtualDeviceList,
	childDisks []vimtypes.VirtualDisk) {

	if moVM.Config == nil {
		return nil, nil
	}

	var (
		devices          = object.VirtualDeviceList(moVM.Config.Hardware.Device)
		snapshotDiskKeys = map[int32]struct{}{}
	)

	allDisks = devices.SelectByType(&vimtypes.VirtualDisk{})

	// Find all of the disks that are participating in snapshots.
	if moVM.LayoutEx != nil {
		for _, snap := range moVM.LayoutEx.Snapshot {
			for _, disk := range snap.Disk {
				snapshotDiskKeys[disk.Key] = struct{}{}
			}
		}
	}

	// Find any classic, file-based disks that have parent backings that are
	// not participating in snapshots.
	for i := range allDisks {
		d := allDisks[i].(*vimtypes.VirtualDisk)

		// Skip FCDs. This matches pkgvol.GetVolumeInfo, so the unmanaged
		// volume registration reconciler agrees on which disks are FCDs.
		if d.VDiskId == nil || d.VDiskId.Id == "" {

			if _, ok := snapshotDiskKeys[d.Key]; !ok { // Skip snapshots.

				switch tBack := d.Backing.(type) {
				case *vimtypes.VirtualDiskFlatVer2BackingInfo:
					if tBack.Parent != nil {
						childDisks = append(childDisks, *d)
					}
				case *vimtypes.VirtualDiskSeSparseBackingInfo:
					if tBack.Parent != nil {
						childDisks = append(childDisks, *d)
					}
					// TODO(akutz) It does not appear SparseVer2 is supported on
					//             ESX any longer. Verify this before removing
					//             this commented block.
					//
					// case *vimtypes.VirtualDiskSparseVer2BackingInfo:
					// 	if tBack.Parent != nil {
					// 		childDisks = append(childDisks, *d)
					// 	}
				}
			}
		}
	}

	return allDisks, childDisks
}
