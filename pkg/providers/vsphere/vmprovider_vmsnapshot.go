// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"

	"github.com/go-logr/logr"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/serializer/yaml"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	k8syaml "sigs.k8s.io/yaml"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	backupapi "github.com/vmware-tanzu/vm-operator/pkg/backup/api"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vmlifecycle"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	taskutil "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/task"
	vmconfunmanagedvolsfil "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/volumes/unmanaged/backfill"
	vmconfunmanagedvolsreg "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/volumes/unmanaged/register"
)

// DeleteSnapshot deletes the snapshot from the VM.
// The boolean indicating if the VM associated is deleted.
func (vs *vSphereVMProvider) DeleteSnapshot(
	ctx context.Context,
	vmSnapshot *vmopv1.VirtualMachineSnapshot,
	vm *vmopv1.VirtualMachine,
	removeChildren bool,
	consolidate *bool) (bool, error) {

	vmCtx := pkgctx.NewVirtualMachineContext(
		pkgctx.WithVCOpID(ctx, vm, "deleteSnapshot"),
		vm,
	)
	ctx = vmCtx.Context

	client, err := vs.getVcClient(ctx)
	if err != nil {
		return false, err
	}

	vcVM, err := vs.getVM(vmCtx, client, false)
	if err != nil {
		return false, fmt.Errorf("failed to get VirtualMachine %q: %w", vmCtx.VM.Name, err)
	} else if vcVM == nil {
		return true, nil
	}

	if err := virtualmachine.DeleteSnapshot(virtualmachine.SnapshotArgs{
		VMSnapshot:     *vmSnapshot,
		VcVM:           vcVM,
		VMCtx:          vmCtx,
		RemoveChildren: removeChildren,
		Consolidate:    consolidate,
	}); err != nil {
		if errors.Is(err, virtualmachine.ErrSnapshotNotFound) {
			vmCtx.Logger.V(5).Info("snapshot not found")
			return false, nil
		}
		return false, err
	}

	return false, nil
}

// GetSnapshotSize gets the size of the snapshot from the VM.
func (vs *vSphereVMProvider) GetSnapshotSize(
	ctx context.Context,
	vmSnapshotName string,
	vm *vmopv1.VirtualMachine) (int64, error) {

	vmCtx := pkgctx.NewVirtualMachineContext(
		pkgctx.WithVCOpID(ctx, vm, "getSnapshotSize"),
		vm,
	)
	ctx = vmCtx.Context

	client, err := vs.getVcClient(ctx)
	if err != nil {
		return 0, err
	}

	vcVM, err := vs.getVM(vmCtx, client, true)
	if err != nil {
		return 0, fmt.Errorf("failed to get VirtualMachine %q: %w", vmCtx.VM.Name, err)
	}

	moVM := mo.VirtualMachine{}
	if err := vcVM.Properties(
		ctx, vcVM.Reference(),
		[]string{"snapshot", "layoutEx", "config.hardware.device"},
		&moVM); err != nil {
		return 0, err
	}

	vmSnapshot, err := virtualmachine.FindSnapshot(moVM, vmSnapshotName)
	if err != nil {
		return 0, fmt.Errorf("failed to find snapshot %q: %w", vmSnapshotName, err)
	}

	total, _, err := virtualmachine.GetSnapshotSize(vmCtx, moVM, &vmSnapshot.Snapshot)
	return total, err
}

// SyncVMSnapshotTreeStatus syncs the VM's current and root snapshots status.
func (vs *vSphereVMProvider) SyncVMSnapshotTreeStatus(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) error {

	vmCtx := pkgctx.NewVirtualMachineContext(
		pkgctx.WithVCOpID(ctx, vm, "syncVMSnapshotTreeStatus"),
		vm,
	)
	ctx = vmCtx.Context

	client, err := vs.getVcClient(ctx)
	if err != nil {
		return err
	}

	vcVM, err := vs.getVM(vmCtx, client, true)
	if err != nil {
		return fmt.Errorf("failed to get VirtualMachine %q: %w", vmCtx.VM.Name, err)
	}

	err = vcVM.Properties(vmCtx, vcVM.Reference(), []string{"snapshot"}, &vmCtx.MoVM)
	if err != nil {
		return fmt.Errorf("failed to get snapshot: %w", err)
	}

	// Sync current and root snapshots status of the VM
	return vmlifecycle.SyncVMSnapshotTreeStatus(vmCtx, vs.k8sClient)
}

// markSnapshotInProgress marks a snapshot as currently being processed.
func markSnapshotInProgress(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client,
	vmSnapshot *vmopv1.VirtualMachineSnapshot) error {
	// Create a patch to set the InProgress condition
	patch := ctrlclient.MergeFrom(vmSnapshot.DeepCopy())

	// Set the InProgress condition to prevent concurrent operations
	pkgcond.MarkFalse(
		vmSnapshot,
		vmopv1.VirtualMachineSnapshotCreatedCondition,
		vmopv1.VirtualMachineSnapshotCreationInProgressReason,
		"snapshot in progress")

	// Use Patch instead of Update to avoid conflicts with snapshot controller
	if err := k8sClient.Status().Patch(vmCtx, vmSnapshot, patch); err != nil {
		return fmt.Errorf("failed to mark snapshot as in progress: %w", err)
	}

	vmCtx.Logger.V(4).Info("Marked snapshot as in progress", "snapshotName", vmSnapshot.Name)
	return nil
}

// markSnapshotFailed marks a snapshot as failed and clears the in-progress status.
func markSnapshotFailed(vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client,
	vmSnapshot *vmopv1.VirtualMachineSnapshot, err error) error {
	// Create a patch to update the snapshot status.
	patch := ctrlclient.MergeFrom(vmSnapshot.DeepCopy())

	// Mark the snapshot as failed.
	pkgcond.MarkError(
		vmSnapshot,
		vmopv1.VirtualMachineSnapshotCreatedCondition,
		vmopv1.VirtualMachineSnapshotCreationFailedReason,
		err)

	// Use Patch instead of Update to avoid conflicts with snapshot controller (best effort)
	if updateErr := k8sClient.Status().Patch(vmCtx, vmSnapshot, patch); updateErr != nil {
		return fmt.Errorf("failed to update snapshot status after failure: %w", updateErr)
	}

	vmCtx.Logger.V(4).Info("Marked snapshot as failed", "snapshotName", vmSnapshot.Name, "error", err.Error())
	return nil
}

// markSnapshotWaitingForDiskRegistration sets a condition on a snapshot to
// indicate it is blocked waiting for unmanaged disk CnsRegisterVolume objects
// to complete registration before the snapshot can be triggered.
func markSnapshotWaitingForDiskRegistration(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client,
	vmSnapshot *vmopv1.VirtualMachineSnapshot) error {

	if pkgcond.GetReason(vmSnapshot, vmopv1.VirtualMachineSnapshotCreatedCondition) ==
		vmopv1.VirtualMachineSnapshotWaitingForDiskRegistrationReason {
		return nil
	}

	patch := ctrlclient.MergeFrom(vmSnapshot.DeepCopy())
	pkgcond.MarkFalse(
		vmSnapshot,
		vmopv1.VirtualMachineSnapshotCreatedCondition,
		vmopv1.VirtualMachineSnapshotWaitingForDiskRegistrationReason,
		"Snapshot cannot be created until all unmanaged disk registrations complete")
	if err := k8sClient.Status().Patch(vmCtx, vmSnapshot, patch); err != nil {
		return fmt.Errorf("failed to patch snapshot status: %w", err)
	}
	vmCtx.Logger.V(4).Info("Marked snapshot as waiting for disk registration",
		"snapshotName", vmSnapshot.Name)
	return nil
}

// getVirtualMachineSnapshotsForVM returns all VirtualMachineSnapshot objects
// for this VM. The lookup is indexed so it scales with matching snapshots,
// not with every snapshot in the namespace.
func getVirtualMachineSnapshotsForVM(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client) ([]vmopv1.VirtualMachineSnapshot, error) {

	var snapshotList vmopv1.VirtualMachineSnapshotList
	if err := k8sClient.List(
		vmCtx,
		&snapshotList,
		ctrlclient.InNamespace(vmCtx.VM.Namespace),
		ctrlclient.MatchingFields{kubeutil.VMSnapshotVMNameFieldIndex: vmCtx.VM.Name},
	); err != nil {
		return nil, fmt.Errorf("failed to list VirtualMachineSnapshot objects: %w", err)
	}

	vmCtx.Logger.V(4).Info("Current count of VirtualMachineSnapshot objects for VM",
		"count", len(snapshotList.Items))

	return snapshotList.Items, nil
}

func (vs *vSphereVMProvider) reconcileSnapshotRevert(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine) error {

	if err := vs.reconcileSnapshotRevertCheckTask(vmCtx, vcVM); err != nil {
		return err
	}

	return vs.reconcileSnapshotRevertDoTask(vmCtx, vcVM)
}

func (vs *vSphereVMProvider) reconcileSnapshotRevertCheckTask(
	vmCtx pkgctx.VirtualMachineContext,
	_ *object.VirtualMachine) error {

	logger := pkglog.FromContextOrDefault(vmCtx)
	logger.V(4).Info("Reconciling snapshot task")

	//
	// Check if there are any running snapshot-related tasks and skip
	// reconciliation if so. This includes create snapshot, delete snapshot,
	// and revert snapshot operations.
	//
	if pkgctx.HasVMRunningSnapshotTask(vmCtx) {
		return pkgerr.NoRequeueNoErr("snapshot operation in progress")
	}

	//
	// Check if a snapshot revert annotation is present but no corresponding
	// vSphere task is running. This handles the case where the vSphere
	// revert task completed but there was an issue with the VM spec
	// restoration or annotation cleanup.
	//
	_, ok := vmCtx.VM.Annotations[pkgconst.VirtualMachineSnapshotRevertInProgressAnnotationKey]
	if ok {
		return pkgerr.NoRequeueNoErr("snapshot revert in progress")
	}

	return nil
}

func (vs *vSphereVMProvider) reconcileSnapshotRevertDoTask(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine) error {

	logger := pkglog.FromContextOrDefault(vmCtx)
	logger.V(4).Info("Reconciling snapshot revert")

	// If no spec.currentSnapshot is specified, nothing to revert to.
	if vmCtx.VM.Spec.CurrentSnapshotName == "" {
		logger.V(4).Info("Skipping revert for empty spec.currentSnapshot")

		// Clear any existing snapshot revert condition.
		// This handles the case where a previous revert
		// failed and the user removed spec.currentSnapshot
		// to abort the revert.
		pkgcond.Delete(vmCtx.VM, vmopv1.VirtualMachineSnapshotRevertSucceeded)

		return nil
	}

	desiredSnapshotName := vmCtx.VM.Spec.CurrentSnapshotName
	logger = logger.WithValues(
		"desiredSnapshotName",
		vmCtx.VM.Spec.CurrentSnapshotName)
	vmCtx.Context = logr.NewContext(vmCtx.Context, logger)

	// Skip snapshot revert processing for VKS/TKG nodes.
	if kubeutil.HasCAPILabels(vmCtx.VM.Labels) {
		message := "Skipping snapshot revert for VKS node"

		pkgcond.MarkFalse(vmCtx.VM,
			vmopv1.VirtualMachineSnapshotRevertSucceeded,
			vmopv1.VirtualMachineSnapshotRevertSkippedReason,
			"%s",
			message,
		)

		logger.V(4).Info(message)
		return nil
	}

	// Check if the snapshot exists.
	obj := &vmopv1.VirtualMachineSnapshot{}
	if err := vs.k8sClient.Get(
		vmCtx,
		ctrlclient.ObjectKey{
			Name:      desiredSnapshotName,
			Namespace: vmCtx.VM.Namespace,
		},
		obj); err != nil {

		err := fmt.Errorf(
			"failed to get snapshot object %q: %w", desiredSnapshotName, err)

		pkgcond.MarkError(vmCtx.VM,
			vmopv1.VirtualMachineSnapshotRevertSucceeded,
			vmopv1.VirtualMachineSnapshotRevertFailedReason,
			err,
		)

		return err
	}

	// Check if the snapshot is ready. This is to ensure that the snapshot
	// as reconciled by VM operator and is not an out-of-band, or in-progress
	// snapshot.
	if !pkgcond.IsTrue(obj, vmopv1.VirtualMachineSnapshotReadyCondition) {
		err := fmt.Errorf(
			"skipping revert for not-ready snapshot %q",
			desiredSnapshotName)

		pkgcond.MarkError(vmCtx.VM,
			vmopv1.VirtualMachineSnapshotRevertSucceeded,
			vmopv1.VirtualMachineSnapshotRevertSkippedReason,
			err,
		)

		return err
	}

	// Check if the VM has a snapshot by the desired name.
	snapNode, err := virtualmachine.FindSnapshot(vmCtx.MoVM, desiredSnapshotName)
	if err != nil || snapNode == nil {
		err := fmt.Errorf("failed to find vSphere snapshot %q: %w",
			desiredSnapshotName, err)

		pkgcond.MarkError(vmCtx.VM,
			vmopv1.VirtualMachineSnapshotRevertSucceeded,
			vmopv1.VirtualMachineSnapshotRevertFailedReason,
			err,
		)

		return err
	}

	ref := &snapNode.Snapshot

	logger = logger.WithValues("desiredSnapshotRef", ref.Value)
	vmCtx.Context = logr.NewContext(vmCtx.Context, logger)
	logger.V(4).Info("Found vSphere snapshot")

	var currentRef vimtypes.ManagedObjectReference
	if s := vmCtx.MoVM.Snapshot; s != nil {
		if c := s.CurrentSnapshot; c != nil {
			currentRef = c.Reference()
			logger = logger.WithValues("currentSnapshot", currentRef.Value)
		}
	}
	isCurrent := currentRef == *ref
	logger = logger.WithValues("isCurrent", isCurrent)
	vmCtx.Context = logr.NewContext(vmCtx.Context, logger)

	logger.Info("Starting snapshot revert operation")

	// Set the revert in progress annotation.
	logger.V(4).Info("Setting revert in progress annotation")
	vmCtx.VM.SetAnnotation(
		pkgconst.VirtualMachineSnapshotRevertInProgressAnnotationKey, "")

	// Set the VM snapshot revert in progress condition.
	// This condition will be cleared once the revert is successful,
	// since the Status is wiped out after a revert.
	pkgcond.MarkFalse(vmCtx.VM,
		vmopv1.VirtualMachineSnapshotRevertSucceeded,
		vmopv1.VirtualMachineSnapshotRevertInProgressReason,
		"%s",
		"snapshot revert in progress",
	)

	if isCurrent {
		// Already on the desired snapshot; nothing to revert on vSphere.
		logger.V(4).Info(
			"Skipping vSphere snapshot revert operation, VM is already on desired snapshot")
	} else {
		logger.V(4).Info("Starting vSphere snapshot revert operation")
		if err := vs.performSnapshotRevert(
			vmCtx, vcVM, ref, desiredSnapshotName); err != nil {

			// The revert itself failed, so clear the annotation to let
			// the next retry attempt it again.
			delete(vmCtx.VM.Annotations,
				pkgconst.VirtualMachineSnapshotRevertInProgressAnnotationKey)

			return fmt.Errorf("failed to revert vSphere snapshot %q: %w",
				desiredSnapshotName, err)
		}
	}

	// TODO (AKP): We will modify the snapshot workflow to always skip the
	// automatic registration.  Once we do that, we will have to remove that
	// ExtraConfig key.

	// TODO (AKP): Move the parsing VM spec code above this section so we can
	// bail out if it's not a VM that we can restore.

	// Restore VM spec and metadata from the snapshot.
	logger.Info("Starting VM spec and metadata restoration from snapshot",
		"beforeRestoreAnnotations", vmCtx.VM.Annotations,
		"beforeRestoreLabels", vmCtx.VM.Labels,
		"beforeRestoreSpecCurrentSnapshot", vmCtx.VM.Spec.CurrentSnapshotName)

	if err := vs.restoreVMSpecFromSnapshot(
		vmCtx, vcVM, obj, snapNode); err != nil {

		// The vSphere revert already succeeded (isCurrent will be true on the
		// next reconcile, so it won't be re-attempted), but the spec
		// restoration failed. Clear the annotation so reconcileSnapshotRevertCheckTask
		// does not permanently block retries of the restoration step.
		delete(vmCtx.VM.Annotations,
			pkgconst.VirtualMachineSnapshotRevertInProgressAnnotationKey)

		err := fmt.Errorf(
			"failed to restore vm spec and metadata from snapshot: %w", err)

		pkgcond.MarkError(vmCtx.VM,
			vmopv1.VirtualMachineSnapshotRevertSucceeded,
			vmopv1.VirtualMachineSnapshotRevertFailedInvalidVMManifestReason,
			err,
		)

		return err
	}

	logger.V(4).Info("VM spec restoration completed",
		"afterRestoreAnnotations", vmCtx.VM.Annotations,
		"afterRestoreLabels", vmCtx.VM.Labels,
		"afterRestoreSpecCurrentSnapshot", vmCtx.VM.Spec.CurrentSnapshotName)

	logger.Info("Successfully completed reverted snapshot")

	// Return a NoRequeue error so the updateVirtualMachine func exit
	// immediately. A successful revert and spec restoration
	// to will trigger another reconcile right after this one.
	// This ensures the next reconcile operates on
	// the updated VM spec, labels, and annotations. The VM status
	// will be updated in the subsequent reconcile loop.
	return ErrSnapshotRevert
}

// performSnapshotRevert executes the actual snapshot revert operation.
func (vs *vSphereVMProvider) performSnapshotRevert(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	snapObj *vimtypes.ManagedObjectReference,
	snapshotName string) error {

	logger := pkglog.FromContextOrDefault(vmCtx)

	// TODO (AKP): Add support for suppresspoweron option.
	task, err := vcVM.RevertToSnapshot(vmCtx, snapObj.Value, false)
	if err != nil {
		return fmt.Errorf("failed to call revert snapshot %q: %w",
			snapshotName, err)
	}

	// Wait for the revert task to complete
	taskInfo, err := task.WaitForResult(vmCtx)
	if err != nil {
		var conditionMessage string

		// taskInfo.Error is of the format:
		//
		// {
		// 	"fault": {
		//   "faultMessage": [
		//     {
		//       "key":"msg.snapshot.vigor.revert.error",
		//       "arg":[
		//         {
		//           "key":"1",
		//           "value":"msg.snapshot.error-NOTREVERTABLE"
		//         }
		//       ],
		//       "message":"An error occurred while reverting to a
		// 			snapshot: The specified snapshot is not revertable."
		//     },
		//     {
		//       "key":"msg.snapshot.vigor.revert.errorFcd",
		//       "message":"The virtual machine cannot be reverted when
		// 			crossing an Improved-Virtual-Disk snapshot."
		//      }
		//   ]
		// }
		//
		// Note: A risk is that if the key strings change in future
		// vSphere versions, the error parsing will break. However,
		// this is unlikely to happen without notice.
		revertErrorMessage := errorMessageFromTaskInfoWithKey(
			taskInfo, "msg.snapshot.vigor.revert.error",
		)
		if revertErrorMessage != "" {
			conditionMessage += revertErrorMessage
		}

		// We don't use the fcdErrorMessage directly since it has references
		// to Improved-Virtual-Disk which may not be clear to users.
		fcdErrorMessage := errorMessageFromTaskInfoWithKey(
			taskInfo, "msg.snapshot.vigor.revert.errorFcd",
		)
		if fcdErrorMessage != "" {
			conditionMessage += " The virtual machine cannot be reverted " +
				"when crossing a CSI VolumeSnapshot. " +
				"VolumeSnapshots should be deleted before retrying the revert."
		}

		// The condition reason and message are based on the error
		// encountered. It would be cleared once the revert is successful.
		pkgcond.MarkFalse(vmCtx.VM,
			vmopv1.VirtualMachineSnapshotRevertSucceeded,
			vmopv1.VirtualMachineSnapshotRevertTaskFailedReason,
			"%s",
			conditionMessage,
		)

		return fmt.Errorf("failed to revert snapshot %q, taskInfo=%s: %w",
			snapshotName, taskutil.SafeTaskInfoString(taskInfo), err)
	}

	logger.Info("Successfully reverted VM to snapshot")
	return nil
}

// restoreVMSpecFromSnapshot extracts and applies the VM spec from the snapshot.
func (vs *vSphereVMProvider) restoreVMSpecFromSnapshot(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	snapCR *vmopv1.VirtualMachineSnapshot,
	snapNode *vimtypes.VirtualMachineSnapshotTree) error {
	if snapNode == nil {
		return fmt.Errorf("snapshot node is nil")
	}

	vmYAML, err := vs.getVMYamlFromSnapshot(vmCtx, vcVM, snapCR, snapNode.Snapshot)
	if err != nil {
		return fmt.Errorf("failed to parse VM spec from snapshot: %w", err)
	}

	// Handle cases where the snapshot doesn't contain any VM spec and metadata.
	if vmYAML == "" {
		return fmt.Errorf("no VM YAML in snapshot config")
	}

	vmCtx.Logger.V(5).Info("Restoring VM spec from snapshot", "vmYAML", vmYAML)
	// Unmarshal and convert VM from yaml in snapshot based on API version
	vm, err := vs.unmarshalAndConvertVMFromYAML(vmYAML)
	if err != nil {
		return fmt.Errorf("failed to unmarshal and convert VM from snapshot: %w", err)
	}

	// Swap the spec, annotations and labels. We don't need to worry
	// about pruning fields here since the backup process already
	// handles that.
	vmCtx.VM.Spec = *(&vm.Spec).DeepCopy()

	// Drop any direct boot keys. The webhook rejects adding them to a VM, which
	// would block the restored spec from being saved, and they are never written
	// to the VM.
	if advanced := vmCtx.VM.Spec.Advanced; advanced != nil {
		advanced.ExtraConfig = slices.DeleteFunc(
			advanced.ExtraConfig,
			func(kv vmopv1common.KeyValuePair) bool {
				return pkgutil.IsDirectBootExtraConfigKey(kv.Key)
			})
	}

	// VM spec should never have spec.currentSnapshot set because the
	// currentSnapshot is only set during a revert operation. However,
	// in the off-chance that a snapshot was taken _during_ a revert,
	// clear it out.
	vmCtx.VM.Spec.CurrentSnapshotName = ""

	// TODO: AKP: We need to merge (and skip) some labels so that we
	// are not simply reverting to the previous labels. Otherwise, we
	// risk the VM being impacted after a snapshot revert.
	vmCtx.VM.Labels = maps.Clone(vm.Labels)
	vmCtx.VM.Annotations = maps.Clone(vm.Annotations)
	// Empty out the status.
	vmCtx.VM.Status = vmopv1.VirtualMachineStatus{}

	// Reconcile the power state of the VM post revert.
	// vpxd sets the power state of the snapshot to Off if a VM which is On
	// is snapshotted without the memory state. We don't need to separately
	// handle that case here.
	vmCtx.VM.Spec.PowerState = vmopv1util.ConvertPowerState(vmCtx.Logger, snapNode.State)

	// Note that since we swapped out the annotations from the
	// snapshot, it will implicitly remove the "restore-in-progress"
	// annotation. But go ahead and clean it up again in case the
	// snapshot somehow contained this annotation.
	delete(
		vmCtx.VM.Annotations,
		pkgconst.VirtualMachineSnapshotRevertInProgressAnnotationKey)

	return nil
}

// getVMYamlFromSnapshot extracts the VM YAML from snapshot's ExtraConfig.
func (vs *vSphereVMProvider) getVMYamlFromSnapshot(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	snap *vmopv1.VirtualMachineSnapshot,
	snapRef vimtypes.ManagedObjectReference) (string, error) {

	var (
		moSnap mo.VirtualMachineSnapshot
		logger = pkglog.FromContextOrDefault(vmCtx)
	)

	// Fetch the config stored with the snapshot.
	if err := vcVM.Properties(
		vmCtx, snapRef, []string{"config"}, &moSnap); err != nil {

		return "", fmt.Errorf("failed to fetch snapshot config: %w", err)
	}

	logger.V(4).Info("Successfully fetched snapshot properties")

	ecList := object.OptionValueList(moSnap.Config.ExtraConfig)
	raw, _ := ecList.GetString(backupapi.VMResourceYAMLExtraConfigKey)
	if raw == "" {
		// If the Snapshot has ImportedSnapshotAnnotation, then approximate the
		// VM spec.
		return getVMYamlFromSnapshotFromSynthesizedSpec(
			vmCtx, snap, moSnap)
	}

	logger.V(4).Info("Found backup data in snapshot config",
		"key", backupapi.VMResourceYAMLExtraConfigKey,
		"dataLength", len(raw))

	// Uncompress and decode the data.
	data, err := pkgutil.TryToDecodeBase64Gzip([]byte(raw))
	if err != nil {
		return "", fmt.Errorf("failed to decode payload from snapshot: %w", err)
	}

	return data, nil
}

func getVMYamlFromSnapshotFromSynthesizedSpec(
	vmCtx pkgctx.VirtualMachineContext,
	snapCR *vmopv1.VirtualMachineSnapshot,
	moSnap mo.VirtualMachineSnapshot) (string, error) {

	logger := pkglog.FromContextOrDefault(vmCtx)

	if _, ok := snapCR.Annotations[vmopv1.ImportedSnapshotAnnotation]; !ok {
		logger.Info("Unsupported revert attempted for snapshot "+
			"sans ExtraConfig and annotation",
			"annotationKey", vmopv1.ImportedSnapshotAnnotation)
		return "", nil
	}

	logger.Info(
		"Approximating VM spec when reverting snapshot sans ExtraConfig",
		"extraConfigKey", backupapi.VMResourceYAMLExtraConfigKey)

	// For VMs that are imported, we do not have the
	// ExtraConfig set in the snapshot. In this case, we
	// will approximate the spec from the VirtualMachineConfigInfo.
	// This is a best-effort attempt to restore the VM spec
	// and metadata from the snapshot.

	vm := vmopv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{
			Name:      vmCtx.VM.Name,
			Namespace: vmCtx.VM.Namespace,
		},
		// This section is not necessary but
		// to workaround the issue in the test.
		TypeMeta: metav1.TypeMeta{
			Kind:       "VirtualMachine",
			APIVersion: vmopv1.GroupVersion.String(),
		},
		Spec: synthesizeVMSpecForSnapshot(*vmCtx.VM, vmCtx.MoVM, moSnap),
	}

	// Number of elements in the spec.network.interfaces list must be same
	// as number of VM's NICs from ConfigInfo.
	// Details of each interface (which network does it connect to) is
	// ignored.
	// Networking can be fixed after revert and it is not possible to map
	// the vSphere network to Supervisor networks.
	devices := object.VirtualDeviceList(moSnap.Config.Hardware.Device)
	vNICs := devices.SelectByType((*vimtypes.VirtualEthernetCard)(nil))
	if len(vNICs) == 0 {
		// If no vNICs are defined, then disable network
		vm.Spec.Network.Disabled = true
	} else {
		interfaces := make(
			[]vmopv1.VirtualMachineNetworkInterfaceSpec,
			len(vNICs))

		for i := range vNICs {
			iface := vmopv1.VirtualMachineNetworkInterfaceSpec{
				Name: fmt.Sprintf("eth%d", i),
			}

			// Record the observed PCI unit number so the reverted VM's spec
			// matches its hardware immediately (I29). Leaving it nil would let
			// the mutation webhook invent a slot for the interface on the next
			// admission, and under the unit-number identity model an invented
			// slot can cost the interface its device. Like every other
			// unitNumber write path, this is gated on the feature flag so the
			// field does not appear while the feature is disabled.
			// An SR-IOV card's unit number sits outside the range the webhook
			// admits, so instead of a unit number the interface is typed
			// SRIOV: the webhook does not assign a unit number to an
			// SRIOV-typed interface, and every matcher treats it as
			// un-numbered, as the schema-upgrade backfill does. A unit number
			// outside the ethernet band is likewise not recorded (defensive:
			// the CRD would reject it and fail the revert).
			if pkgcfg.FromContext(vmCtx).Features.VMNetworkUnitNumbers {
				if _, isSRIOV := vNICs[i].(*vimtypes.VirtualSriovEthernetCard); isSRIOV {
					iface.Type = vmopv1.VirtualMachineNetworkInterfaceTypeSRIOV
				} else if u := vNICs[i].GetVirtualDevice().UnitNumber; u != nil &&
					*u >= vmopv1util.NICUnitNumberFirst && *u <= vmopv1util.NICUnitNumberMax {
					iface.UnitNumber = ptr.To(*u)
				}
			}

			interfaces[i] = iface
		}
		vm.Spec.Network.Interfaces = interfaces
	}

	// MinHardwareVersion is set to the current hardware version of the VM.
	chv, err := strconv.ParseInt(moSnap.Config.Version, 10, 32)
	if err != nil {
		logger.V(4).Info("Unable to approximate minimum hardware version",
			"hwVersionFromSnapshot", moSnap.Config.Version)
	} else {
		vm.Spec.MinHardwareVersion = int32(chv)
	}

	// TODO (APK): Labels and Annotations are skipped for now as design
	// discussions are on storing Labels and Annotations in VC are in
	// progress.
	vm.Labels = map[string]string{}
	vm.Annotations = map[string]string{}

	vmYAML, err := k8syaml.Marshal(vm)
	if err != nil {
		return "", fmt.Errorf(
			"failed to marshal VM %s/%s into YAML: %w",
			vm.Namespace, vm.Name, err)
	}

	return string(vmYAML), nil
}

func synthesizeVMSpecForSnapshot(
	vm vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	moSnap mo.VirtualMachineSnapshot) vmopv1.VirtualMachineSpec {

	hostName := ""
	if moVM.Guest != nil {
		hostName = moVM.Guest.HostName
	}

	return vmopv1.VirtualMachineSpec{
		InstanceUUID: moSnap.Config.InstanceUuid,
		BiosUUID:     moSnap.Config.Uuid,
		GuestID:      moSnap.Config.GuestId,

		// Classless and Imageless VMs
		ClassName: "",
		ImageName: "",
		Image:     nil,

		// We only support VM snapshots and affinity policies are not part
		// of VMs.
		Affinity: nil,

		// It's not possible to construct the crypto spec looking at the VM.
		Crypto: nil,

		// No PVCs for imported VMs. For day 2, users can convert disks in
		// PVCs using just-in-time PVCs.
		Volumes: []vmopv1.VirtualMachineVolume{},

		// This is used for slot reservation starting VCF 9.0.  The reverted
		// VM will continue to use the reserved profile but it won't be part
		// of the spec since the plumbing from VM class to VCFA won't exist
		// (VCFA expects slots of a class to be reserved if this is set).
		Reserved: nil,

		// The VM will continue to have the same boot options from the
		// snapshot state. If user wants to change that, they can specify a
		// custom boot option (boot order).
		BootOptions: nil,

		// PowerOffMode is set to the reasonable default of TrySoft.
		// User can change it post-revert if needed.
		// If after the revert, the VM switches from being On to Off,
		// PowerOffMode is required to be set. Otherwise, switching
		// power state will fail since between restoring the VM spec
		// and the next power operation, there is no defaulting operation
		// to set the default.
		PowerOffMode: vmopv1.VirtualMachinePowerOpModeTrySoft,

		// Used to trigger a revert, so must be empty.
		CurrentSnapshotName: "",

		// Group name is overridden to the VM's current group.
		// We can't know (or guess) what the group the VM was when the
		// snapshot was taken.
		GroupName: vm.Spec.GroupName,

		// When Snapshot is taken with Policy A and then VM is updated to
		// use Policy B, after a revert to Snapshot with Policy A is
		// performed, VM continues to have Policy A. So, we just simplify by
		// setting the StorageClass to same as the VM's current
		// StorageClass.
		StorageClass: vm.Spec.StorageClass,

		Advanced: &vmopv1.VirtualMachineAdvancedSpec{
			ChangeBlockTracking: moSnap.Config.ChangeTrackingEnabled,
		},

		Network: &vmopv1.VirtualMachineNetworkSpec{
			HostName: hostName,
		},
	}
}

// ReconcileSnapshotWaitForCRVCondition sets the WaitingForDiskRegistration
// condition on every pending snapshot for the VM. It is called from the VM
// reconcile loop when reconcileConfig exits early due to pending
// CnsRegisterVolume objects, so that snapshots do not appear stuck with empty
// conditions.
func ReconcileSnapshotWaitForCRVCondition(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client) error {

	vmSnapshots, err := getVirtualMachineSnapshotsForVM(vmCtx, k8sClient)
	if err != nil {
		return err
	}

	for i := range vmSnapshots {
		snapshot := &vmSnapshots[i]
		if pkgcond.IsTrue(snapshot, vmopv1.VirtualMachineSnapshotCreatedCondition) {
			continue
		}
		if err := markSnapshotWaitingForDiskRegistration(vmCtx, k8sClient, snapshot); err != nil {
			return err
		}
	}
	return nil
}

// getDisksFromSnapshot retrieves the hardware configuration of the snapshot and extracts the disks.
func getDisksFromSnapshot(vmCtx pkgctx.VirtualMachineContext, vcVM *object.VirtualMachine, snapRef vimtypes.ManagedObjectReference) ([]vmopv1.VirtualMachineSnapshotDiskStatus, error) {
	logger := pkglog.FromContextOrDefault(vmCtx)

	var moSnap mo.VirtualMachineSnapshot
	ctx := pkgctx.WithVCOpID(vmCtx, vmCtx.VM, "getDisksFromSnapshot")
	if err := vcVM.Properties(ctx, snapRef, []string{"config.hardware.device"}, &moSnap); err != nil {
		return nil, fmt.Errorf("failed to fetch snapshot hardware configuration: %w", err)
	}

	var disks []vmopv1.VirtualMachineSnapshotDiskStatus
	for _, dev := range moSnap.Config.Hardware.Device {
		if disk, ok := dev.(*vimtypes.VirtualDisk); ok {
			var uuid, changeID string
			switch backing := disk.Backing.(type) {
			case *vimtypes.VirtualDiskFlatVer2BackingInfo:
				uuid = backing.Uuid
				changeID = backing.ChangeId
			case *vimtypes.VirtualDiskSeSparseBackingInfo:
				uuid = backing.Uuid
				changeID = backing.ChangeId
			case *vimtypes.VirtualDiskSparseVer2BackingInfo:
				uuid = backing.Uuid
				changeID = backing.ChangeId
			case *vimtypes.VirtualDiskRawDiskMappingVer1BackingInfo:
				uuid = backing.Uuid
				changeID = backing.ChangeId
			default:
				logger.V(4).Info("Skipping disk backing type", "type", fmt.Sprintf("%T", backing))
			}

			if uuid != "" {
				disks = append(disks, vmopv1.VirtualMachineSnapshotDiskStatus{
					ID:                     uuid,
					ChangedBlockTrackingID: changeID,
				})
			}
		}
	}

	return disks, nil
}

// ReconcileCurrentSnapshot reconciles the current snapshot owned by the VM.
func ReconcileCurrentSnapshot(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client,
	vcVM *object.VirtualMachine) error {

	logger := pkglog.FromContextOrDefault(vmCtx)

	// Find all VirtualMachineSnapshot objects that reference this VM
	vmSnapshots, err := getVirtualMachineSnapshotsForVM(vmCtx, k8sClient)
	if err != nil {
		return err
	}

	// If no snapshots found, nothing to do
	if len(vmSnapshots) == 0 {
		return nil
	}

	// Skip snapshot processing for VKS/TKG nodes
	if kubeutil.HasCAPILabels(vmCtx.VM.Labels) {
		logger.V(4).Info("Skipping snapshot for VKS node")
		return nil
	}

	// When FastDeploy is enabled, wait for disk promotion sync to be ready.
	// This is prerequisite for the VM disk registration checked in next step.
	if pkgcfg.FromContext(vmCtx).Features.FastDeploy {

		if vmCtx.VM.Spec.PromoteDisksMode != vmopv1.VirtualMachinePromoteDisksModeDisabled &&
			!pkgcond.IsTrue(vmCtx.VM, vmopv1.VirtualMachineDiskPromotionSynced) {
			logger.Info("Skipping snapshot as required condition is not ready",
				"condition", vmopv1.VirtualMachineDiskPromotionSynced)
			return nil
		}
	}

	// When AllDisksArePVCs is enabled, wait for VM's disks to be backfilled.
	// This is because vSphere cannot register disks as PVCs if there's disk
	// delta caused by snapshot creation.
	if pkgcfg.FromContext(vmCtx).Features.AllDisksArePVCs {

		if !pkgcond.IsTrue(vmCtx.VM, vmconfunmanagedvolsfil.Condition) {
			logger.Info("Skipping snapshot as required condition is not ready",
				"condition", vmconfunmanagedvolsfil.Condition)
			return nil
		}
	}

	// Sort snapshots by creation timestamp to ensure consistent ordering
	sort.Slice(vmSnapshots, func(i, j int) bool {
		return vmSnapshots[i].CreationTimestamp.Before(
			&vmSnapshots[j].CreationTimestamp)
	})

	// Find the first (oldest) snapshot that is not created
	// We process snapshots in chronological order, one at a time
	// Also calculate the total pending snapshots so we can requeue the
	// request to continue processing other snapshots.
	var snapshotToProcess *vmopv1.VirtualMachineSnapshot
	totalPendingSnapshots := 0
	for _, snapshot := range vmSnapshots {

		// Skip snapshots that are already created.
		if pkgcond.IsTrue(
			&snapshot,
			vmopv1.VirtualMachineSnapshotCreatedCondition) {

			logger.V(4).Info("Skipping snapshot that is already created",
				"snapshotName", snapshot.Name)
			continue
		}

		if snapshot.DeletionTimestamp.IsZero() {
			totalPendingSnapshots++
		}

		// Found the first snapshot that needs processing
		if snapshotToProcess == nil {
			snapshotToProcess = &snapshot
		}
	}

	// If no snapshot needs processing, we're done
	if snapshotToProcess == nil {
		logger.Info("All snapshots are ready or being deleted")
		return nil
	}

	logger = logger.WithValues("snapshotName", snapshotToProcess.Name)

	// If the oldest snapshot is being deleted, wait for it to finish.
	if !snapshotToProcess.DeletionTimestamp.IsZero() {
		logger.V(4).Info("Snapshot is being deleted, waiting for completion")
		return nil
	}

	// If the oldest snapshot is not owned by this VM, wait for the
	// owner reference to be added.  The owner ref will requeue a reconcile.
	owner, err := controllerutil.HasOwnerReference(
		snapshotToProcess.OwnerReferences,
		vmCtx.VM,
		k8sClient.Scheme())
	if err != nil {
		return fmt.Errorf("failed to check if snapshot %q is owned by vm: %w",
			snapshotToProcess.Name, err)
	}

	if !owner {
		logger.V(4).Info(
			"Snapshot is not owned by the VM, waiting for OwnerRef update")
		return nil
	}

	// If the oldest snapshot is in progress, wait for it to complete
	if pkgcond.GetReason(
		snapshotToProcess,
		vmopv1.VirtualMachineSnapshotReadyCondition) ==
		vmopv1.VirtualMachineSnapshotCreationInProgressReason {

		logger.V(4).Info("Snapshot is in progress, waiting for completion")
		return nil
	}

	// When AllDisksArePVCs is enabled, wait for all unmanaged disk registrations
	// to complete before triggering the snapshot. Taking a snapshot while a
	// CnsRegisterVolume is in-flight races with CNS: vSphere converts the disk
	// to a read-only snapshot base, causing CNS to reject the CRV with
	// vmodl.fault.InvalidArgument and leaving the snapshot permanently stuck.
	//
	// We rely solely on the condition here. The register reconciler (step 10)
	// always runs before this function (step 12) in the same reconcile cycle,
	// so the condition on vmCtx.VM is already up-to-date. The hasPendingCRVs
	// check in the register reconciler keeps the condition False when a CRV
	// exists but its disk has been filtered out by FilterOutLinkedClones (e.g.
	// after a snapshot converted the backing to a delta chain). Checking
	// VolumeTypeClassic entries directly would block snapshots permanently on
	// VMs where promoteDiskMode is disabled, because those disks are always
	// linked clones and their Classic status entries are never cleaned up.
	if pkgcfg.FromContext(vmCtx).Features.AllDisksArePVCs {
		if !pkgcond.IsTrue(vmCtx.VM, vmconfunmanagedvolsreg.Condition) {
			logger.Info("Waiting for disk registration before creating snapshot",
				"vmCondition", vmconfunmanagedvolsreg.Condition,
				"vmConditionReason", pkgcond.GetReason(vmCtx.VM, vmconfunmanagedvolsreg.Condition))

			if err := markSnapshotWaitingForDiskRegistration(
				vmCtx, k8sClient, snapshotToProcess); err != nil {
				return fmt.Errorf("failed to mark snapshot %q waiting for disk registration: %w",
					snapshotToProcess.Name, err)
			}
			return nil
		}
	}

	// Mark the snapshot as in progress before starting the operation to
	// prevent concurrent snapshots.
	if err := markSnapshotInProgress(vmCtx, k8sClient, snapshotToProcess); err != nil {
		return fmt.Errorf("failed to mark snapshot %q in progress: %w",
			snapshotToProcess.Name, err)
	}

	snapArgs := virtualmachine.SnapshotArgs{
		VMCtx:      vmCtx,
		VcVM:       vcVM,
		VMSnapshot: *snapshotToProcess,
	}

	logger.Info("Creating snapshot on vSphere")
	snapNode, err := virtualmachine.SnapshotVirtualMachine(snapArgs)
	if err != nil {
		// Mark the snapshot as failed and clear in-progress status
		// TODO: we wait for in-progress snapshots to complete when
		// taking a snapshot. So, if we are unable to clear the
		// in-progress condition because status patching fails, we
		// will forever be waiting.
		if err := markSnapshotFailed(vmCtx, k8sClient, snapshotToProcess, err); err != nil {
			return fmt.Errorf("failed to mark snapshot as failed: %w", err)
		}
		return fmt.Errorf("failed to create snapshot %q: %w",
			snapshotToProcess.Name, err)
	}

	var disks []vmopv1.VirtualMachineSnapshotDiskStatus
	if pkgcfg.FromContext(vmCtx).Features.CSIBackupAPI {
		disks, err = getDisksFromSnapshot(vmCtx, vcVM, snapNode.Snapshot)
		if err != nil {
			if markErr := markSnapshotFailed(vmCtx, k8sClient, snapshotToProcess, err); markErr != nil {
				return fmt.Errorf("failed to mark snapshot as failed: %w", markErr)
			}
			return fmt.Errorf("failed to get disks for snapshot %q: %w",
				snapshotToProcess.Name, err)
		}
	}

	// Update the snapshot status with the successful result
	if err = kubeutil.PatchSnapshotSuccessStatus(
		vmCtx,
		logger,
		k8sClient,
		snapshotToProcess,
		snapNode,
		vmCtx.VM.Spec.PowerState,
		disks); err != nil {

		return fmt.Errorf("failed to update snapshot %q status: %w",
			snapshotToProcess.Name, err)
	}

	// Successfully processed one snapshot
	// Check if there are more snapshots to process after this one
	totalPendingSnapshots--
	logger.Info("Successfully completed snapshot operation",
		"remainingSnapshots", totalPendingSnapshots)

	// If there are more pending snapshots, requeue to process the next one.
	if totalPendingSnapshots > 0 {
		return pkgerr.RequeueError{
			Message: fmt.Sprintf(
				"requeuing to process %d remaining snapshots",
				totalPendingSnapshots),
		}
	}

	return nil
}

// unmarshalAndConvertVMFromYAML unmarshals VM YAML from snapshot and converts it
// to the latest version of VirtualMachine.
func (vs *vSphereVMProvider) unmarshalAndConvertVMFromYAML(
	vmYAML string) (*vmopv1.VirtualMachine, error) {

	decUnstructured := yaml.NewDecodingSerializer(unstructured.UnstructuredJSONScheme)

	unstructuredObj := &unstructured.Unstructured{}
	if _, _, err := decUnstructured.Decode([]byte(vmYAML), nil, unstructuredObj); err != nil {
		return nil, fmt.Errorf("failed to decode VM YAML in to Unstructured object: %w", err)
	}

	// Convert it to newest version of VirtualMachine.
	vm := &vmopv1.VirtualMachine{}
	if err := vs.k8sClient.Scheme().Convert(unstructuredObj, vm, nil); err != nil {
		return nil, fmt.Errorf("failed to convert VM YAML to VirtualMachine: %w. "+
			"currentAPIVersion: %s, desiredAPIVersion: %s",
			err, unstructuredObj.GetAPIVersion(), vmopv1.GroupVersion.String())
	}

	return vm, nil
}
