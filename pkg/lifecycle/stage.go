// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package lifecycle implements the VM Operator side of the blocking lifecycle
// hooks contract with the Lifecycle Operator. It is a leaf package so that both
// the VirtualMachine controller and the vSphere provider can call it without
// importing each other.
package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
)

const (
	// StageCreate is the stage reached before a VM is created in vSphere.
	StageCreate = "Create"

	// StagePowerStateChange is the stage reached before a power operation is
	// applied.
	StagePowerStateChange = "PowerStateChange"

	// StageDelete is the stage reached before a VM is deleted from vSphere.
	StageDelete = "Delete"

	// StageResourceDelete is the stage reached before the VM's Kubernetes
	// finalizer is removed.
	StageResourceDelete = "ResourceDelete"

	// TargetGroup is the API group of VM Operator's lifecycle target.
	TargetGroup = vmopv1.GroupName

	// TargetKind is the kind of VM Operator's lifecycle target.
	TargetKind = "VirtualMachine"

	// TargetGroupLabel identifies a lifecycle object's target API group.
	TargetGroupLabel = "lifecycle.vcfa.vmware.com/target-group"

	// TargetKindLabel identifies a lifecycle object's target kind.
	TargetKindLabel = "lifecycle.vcfa.vmware.com/target-kind"

	// HooksReadyConditionType is the condition type the Lifecycle Operator sets
	// on a stage's status entry once every hook for that stage is done.
	HooksReadyConditionType = "HooksReady"

	// HooksReadyReasonHookFailed is the HooksReady reason the Lifecycle
	// Operator sets when at least one hook failed.
	HooksReadyReasonHookFailed = "HookFailed"

	// lifecycleStateFinalizer is VM Operator's finalizer on a LifecycleState. It
	// is removed only after the ResourceDelete stage resolves.
	lifecycleStateFinalizer = "vmoperator.vmware.com/lifecyclestate"

	conditionType = vmopv1.VirtualMachineConditionLifecycleHookReady
)

// ErrHooksBlocked is returned by ReconcileStage while a stage is held on hooks.
// It is not an error condition and does not requeue: the LifecycleState watch
// reconciles the VM again when the hooks resolve.
var ErrHooksBlocked = pkgerr.NoRequeueNoErr("waiting for lifecycle hooks")

// IsHooksBlocked returns true if err is, or wraps, ErrHooksBlocked.
func IsHooksBlocked(err error) bool {
	return errors.Is(err, ErrHooksBlocked)
}

// GetOrCreateLifecycleState returns the VM's LifecycleState. If the VM has none
// and LifecycleSubscribedStages lists at least one stage for VirtualMachine, it
// creates one with every listed stage at (false, false). It returns nil if no
// stage is hooked or the capability is off.
//
// A found LifecycleState that lacks VM Operator's finalizer is adopted by
// adding it. A failure is recorded on the LifecycleHookReady condition.
func GetOrCreateLifecycleState(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine) (*lifecyclev1.LifecycleState, error) {

	if !pkgcfg.FromContext(ctx).Features.LifecycleHooks {
		return nil, nil
	}

	state, err := getOrCreateState(ctx, k8sClient, vm)
	if err != nil {
		// No stage is known here, so the failure has its own reason.
		markUnknown(
			vm,
			vmopv1.VirtualMachineLifecycleHookReadyEvaluationFailedReason,
			"lifecycle",
			err)
		return nil, err
	}
	clearEvaluationFailed(vm)
	return state, nil
}

// getOrCreateState implements GetOrCreateLifecycleState without the capability
// check and without writing the condition.
func getOrCreateState(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine) (*lifecyclev1.LifecycleState, error) {

	state, err := getState(ctx, k8sClient, vm)
	if err != nil {
		return nil, err
	}

	if state != nil {
		if state.DeletionTimestamp.IsZero() &&
			!controllerutil.ContainsFinalizer(state, lifecycleStateFinalizer) {

			base := state.DeepCopy()
			controllerutil.AddFinalizer(state, lifecycleStateFinalizer)
			if err := patchState(ctx, k8sClient, state, base); err != nil {
				return nil, fmt.Errorf(
					"failed to add finalizer to LifecycleState %s/%s: %w",
					state.Namespace, state.Name, err)
			}
		}
		return state, nil
	}

	var subscribed lifecyclev1.LifecycleSubscribedStages
	subscribedKey := ctrlclient.ObjectKey{
		Namespace: vm.Namespace,
		Name:      lifecyclev1.SubscribedStagesName(TargetGroup, TargetKind),
	}
	if err := k8sClient.Get(ctx, subscribedKey, &subscribed); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf(
			"failed to get LifecycleSubscribedStages %s: %w",
			subscribedKey, err)
	}

	if len(subscribed.Spec.Stages) == 0 {
		return nil, nil
	}

	stages := make([]lifecyclev1.StageSpec, 0, len(subscribed.Spec.Stages))
	for _, name := range subscribed.Spec.Stages {
		stages = append(stages, lifecyclev1.StageSpec{Name: name})
	}

	state = &lifecyclev1.LifecycleState{
		Namespace: vm.Namespace,
		Name:      lifecyclev1.LifecycleStateName(TargetKind, vm.UID),
		Labels: map[string]string{
			TargetGroupLabel: TargetGroup,
			TargetKindLabel:  TargetKind,
		},
		Finalizers: []string{lifecycleStateFinalizer},
		Spec: lifecyclev1.LifecycleStateSpec{
			Stages: stages,
		},
	}
	if err := controllerutil.SetControllerReference(
		vm,
		state,
		k8sClient.Scheme(),
		controllerutil.WithBlockOwnerDeletion(false)); err != nil {

		return nil, fmt.Errorf(
			"failed to set owner reference on LifecycleState %s/%s: %w",
			state.Namespace, state.Name, err)
	}

	if err := k8sClient.Create(ctx, state); err != nil {
		switch {
		case apierrors.IsAlreadyExists(err):
			// Another creator won or the cache is behind. Never treat this as
			// "no hook".
			return nil, pkgerr.RequeueError{
				After:   time.Second,
				Message: "LifecycleState exists but is not yet cached",
			}
		case apierrors.HasStatusCause(err, corev1.NamespaceTerminatingCause):
			// Accepted race: the namespace is already being deleted.
			return nil, nil
		}
		return nil, fmt.Errorf(
			"failed to create LifecycleState %s/%s: %w",
			state.Namespace, state.Name, err)
	}

	return state, nil
}

// ReconcileStage evaluates one stage checkpoint for the VM. It returns nil if
// the guarded step may run, and ErrHooksBlocked while the stage is held on its
// hooks. Any other error means the hooks could not be evaluated: it is recorded
// on the LifecycleHookReady condition, and the step stays held until a retry
// succeeds. It is a no-op if the capability is off.
//
// Passing StageResourceDelete also removes VM Operator's finalizer from the
// LifecycleState, whether or not the stage has a hook, since that is the last
// checkpoint in the VM's life.
//
// Of the VM, only vm.Status.Conditions is mutated; the caller persists it.
// Writes to the LifecycleState are optimistic-lock patches, and a conflict is
// returned for the caller's requeue to retry.
func ReconcileStage(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	stageName string) error {

	if !pkgcfg.FromContext(ctx).Features.LifecycleHooks {
		return nil
	}

	err := reconcileStage(ctx, k8sClient, vm, stageName)
	if err != nil && !IsHooksBlocked(err) {
		markUnknown(vm, stageName+"Stage", stageName, err)
	}
	return err
}

func reconcileStage(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	stageName string) error {

	state, err := getOrCreateState(ctx, k8sClient, vm)
	if err != nil {
		return err
	}

	clearEvaluationFailed(vm)
	if state == nil {
		return nil
	}

	idx := stageIndex(state, stageName)
	if idx < 0 {
		// The stage has no hook.
		if stageName != StageResourceDelete {
			return nil
		}
		base := state.DeepCopy()
		finalizeState(state)
		if err := patchState(ctx, k8sClient, state, base); err != nil {
			return fmt.Errorf(
				"failed to release LifecycleState %s/%s: %w",
				state.Namespace, state.Name, err)
		}
		return nil
	}

	var (
		status = findStageStatus(state, stageName)
		ready  *metav1.Condition
	)

	if status != nil {
		ready = apimeta.FindStatusCondition(
			status.Conditions, HooksReadyConditionType)
	}

	if !state.Spec.Stages[idx].WorkflowPaused {
		if status == nil {
			// Ready to hold.
			base := state.DeepCopy()
			state.Spec.Stages[idx].WorkflowPaused = true
			state.Spec.Stages[idx].WorkflowResumed = false
			if err := patchState(ctx, k8sClient, state, base); err != nil {
				return fmt.Errorf("failed to pause stage %s: %w", stageName, err)
			}
			markWaiting(vm, stageName, nil)
			return ErrHooksBlocked
		}

		// The previous hold is still being cleared; pausing now would reuse its
		// results. Wait for the Lifecycle Operator to remove the stale results
		// from the status, which triggers a reconcile of this VM.
		if isHookFailedDone(ready) {
			markFailed(vm, stageName, ready)
		} else {
			markWaiting(vm, stageName, nil)
		}
		return ErrHooksBlocked
	}

	// HooksReady absent or not True means the Lifecycle Operator has not
	// resolved the stage yet, so there is nothing to act on: wait. VM Operator
	// adds no timeout; a hook that must not block forever declares a timeout
	// policy, which the Lifecycle Operator resolves into HooksReady.
	if ready == nil || ready.Status != metav1.ConditionTrue {
		markWaiting(vm, stageName, ready)
		return ErrHooksBlocked
	}

	failed := isHookFailedDone(ready)

	base := state.DeepCopy()
	state.Spec.Stages[idx].WorkflowPaused = false
	state.Spec.Stages[idx].WorkflowResumed = true
	if !failed && stageName == StageResourceDelete {
		// Finalize in the same write: a separate patch would conflict with the
		// Lifecycle Operator removing the status entry in response to this one.
		finalizeState(state)
	}
	if err := patchState(ctx, k8sClient, state, base); err != nil {
		return fmt.Errorf("failed to release stage %s: %w", stageName, err)
	}

	if failed {
		markFailed(vm, stageName, ready)
		return ErrHooksBlocked
	}

	conditions.Set(vm, &metav1.Condition{
		Type:    conditionType,
		Status:  metav1.ConditionTrue,
		Reason:  stageName + "Stage",
		Message: ready.Message,
	})
	return nil
}

// AbandonStages releases each named stage that is paused, whatever HooksReady
// says, and sets the condition to True. Its action will no longer run. It reads
// the VM's existing LifecycleState once, without creating it, and releases the
// stages in a single write. It is a no-op if the capability is off, the VM has
// no LifecycleState, or no named stage is paused.
func AbandonStages(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	stageNames ...string) error {

	if !pkgcfg.FromContext(ctx).Features.LifecycleHooks {
		return nil
	}

	state, err := getState(ctx, k8sClient, vm)
	if err != nil || state == nil {
		return err
	}

	base := state.DeepCopy()
	var abandoned []string
	// Two stages are never paused at once; this loop is defensive, and only the
	// last abandoned stage's reason is kept.
	for _, stageName := range stageNames {
		idx := stageIndex(state, stageName)
		if idx < 0 || !state.Spec.Stages[idx].WorkflowPaused {
			continue
		}
		state.Spec.Stages[idx].WorkflowPaused = false
		state.Spec.Stages[idx].WorkflowResumed = true
		abandoned = append(abandoned, stageName)
	}
	if len(abandoned) == 0 {
		return nil
	}

	if err := patchState(ctx, k8sClient, state, base); err != nil {
		return fmt.Errorf(
			"failed to abandon stages %s: %w", strings.Join(abandoned, ", "), err)
	}

	// The condition is shared by every stage, so only the last abandoned
	// stage's reason is kept.
	conditions.Set(vm, &metav1.Condition{
		Type:   conditionType,
		Status: metav1.ConditionTrue,
		Reason: abandoned[len(abandoned)-1] + "Stage",
	})
	return nil
}

// markUnknown records that hooks could not be evaluated. Nothing is written for
// a conflict, which the caller's requeue retries.
func markUnknown(vm *vmopv1.VirtualMachine, reason, hooks string, err error) {
	if apierrors.IsConflict(err) {
		return
	}
	conditions.Set(vm, &metav1.Condition{
		Type:    conditionType,
		Status:  metav1.ConditionUnknown,
		Reason:  reason,
		Message: fmt.Sprintf("Could not evaluate %s hooks: %v", hooks, err),
	})
}

// clearEvaluationFailed removes the condition if GetOrCreateLifecycleState set
// it. A condition written for a stage is left untouched.
func clearEvaluationFailed(vm *vmopv1.VirtualMachine) {
	c := conditions.Get(vm, conditionType)
	if c != nil &&
		c.Reason == vmopv1.VirtualMachineLifecycleHookReadyEvaluationFailedReason {

		conditions.Delete(vm, conditionType)
	}
}

// getState returns the VM's LifecycleState, or nil if it does not exist. A
// found object that is not bound to this VM, or that is terminating without VM
// Operator's finalizer, results in an error so that its stages are never read
// and the VM is retried until the garbage collector removes it.
func getState(
	ctx context.Context,
	reader ctrlclient.Reader,
	vm *vmopv1.VirtualMachine) (*lifecyclev1.LifecycleState, error) {

	var (
		state lifecyclev1.LifecycleState
		key   = ctrlclient.ObjectKey{
			Namespace: vm.Namespace,
			Name:      lifecyclev1.LifecycleStateName(TargetKind, vm.UID),
		}
	)
	if err := reader.Get(ctx, key, &state); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get LifecycleState %s: %w", key, err)
	}

	if !isBoundTo(&state, vm) {
		return nil, fmt.Errorf(
			"LifecycleState %s is not bound to VirtualMachine %s/%s (uid %s)",
			key, vm.Namespace, vm.Name, vm.UID)
	}
	if !state.DeletionTimestamp.IsZero() &&
		!controllerutil.ContainsFinalizer(&state, lifecycleStateFinalizer) {

		return nil, fmt.Errorf(
			"LifecycleState %s is terminating without finalizer %s",
			key, lifecycleStateFinalizer)
	}
	return &state, nil
}

// isBoundTo returns true if the state carries the VM's target labels and the VM
// is its controller owner. The owner is matched by UID, which is unique.
func isBoundTo(
	state *lifecyclev1.LifecycleState,
	vm *vmopv1.VirtualMachine) bool {

	return state.Labels[TargetGroupLabel] == TargetGroup &&
		state.Labels[TargetKindLabel] == TargetKind &&
		metav1.IsControlledBy(state, vm)
}

// finalizeState removes VM Operator's finalizer and releases every stage still
// paused, such as Delete when the vSphere VM disappeared out of band.
func finalizeState(state *lifecyclev1.LifecycleState) {
	for i := range state.Spec.Stages {
		if state.Spec.Stages[i].WorkflowPaused {
			state.Spec.Stages[i].WorkflowPaused = false
			state.Spec.Stages[i].WorkflowResumed = true
		}
	}
	controllerutil.RemoveFinalizer(state, lifecycleStateFinalizer)
}

func patchState(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	state, base *lifecyclev1.LifecycleState) error {

	return k8sClient.Patch(
		ctx,
		state,
		ctrlclient.MergeFromWithOptions(
			base, ctrlclient.MergeFromWithOptimisticLock{}))
}

func stageIndex(state *lifecyclev1.LifecycleState, stageName string) int {
	return slices.IndexFunc(
		state.Spec.Stages,
		func(s lifecyclev1.StageSpec) bool { return s.Name == stageName })
}

func findStageStatus(
	state *lifecyclev1.LifecycleState,
	stageName string) *lifecyclev1.StageStatus {

	for i := range state.Status.Stages {
		if state.Status.Stages[i].Name == stageName {
			return &state.Status.Stages[i]
		}
	}
	return nil
}

// isHookFailedDone returns true if HooksReady is True with reason HookFailed:
// every hook finished and at least one failed.
func isHookFailedDone(ready *metav1.Condition) bool {
	return ready != nil &&
		ready.Status == metav1.ConditionTrue &&
		ready.Reason == HooksReadyReasonHookFailed
}

func markWaiting(
	vm *vmopv1.VirtualMachine,
	stageName string,
	ready *metav1.Condition) {

	var msg string
	switch {
	case ready == nil:
		msg = fmt.Sprintf("Waiting for %s hooks", stageName)
	case ready.Reason == HooksReadyReasonHookFailed:
		msg = fmt.Sprintf(
			"%s hook failed, waiting for remaining hooks%s",
			stageName, suffix(ready.Message))
	default:
		msg = fmt.Sprintf("Waiting for %s hooks%s", stageName, suffix(ready.Message))
	}
	conditions.Set(vm, &metav1.Condition{
		Type:    conditionType,
		Status:  metav1.ConditionFalse,
		Reason:  stageName + "Stage",
		Message: msg,
	})
}

func markFailed(
	vm *vmopv1.VirtualMachine,
	stageName string,
	ready *metav1.Condition) {

	conditions.Set(vm, &metav1.Condition{
		Type:   conditionType,
		Status: metav1.ConditionFalse,
		Reason: stageName + "Stage",
		Message: fmt.Sprintf(
			"%s hook failed%s", stageName, suffix(ready.Message)),
	})
}

func suffix(msg string) string {
	if msg == "" {
		return ""
	}
	return ": " + msg
}

// StatusChangedPredicate filters LifecycleState events down to the ones that
// carry information VM Operator lacks: creates by the Lifecycle Operator (those
// without VM Operator's finalizer, for adoption), deletes, and changes to
// status. It drops VM Operator's own creates and spec writes.
type StatusChangedPredicate struct {
	predicate.TypedFuncs[ctrlclient.Object]
}

// Create implements predicate.Predicate.
func (StatusChangedPredicate) Create(
	e event.TypedCreateEvent[ctrlclient.Object]) bool {

	state, ok := e.Object.(*lifecyclev1.LifecycleState)
	if !ok {
		return false
	}
	return !controllerutil.ContainsFinalizer(state, lifecycleStateFinalizer)
}

// Generic implements predicate.Predicate.
func (StatusChangedPredicate) Generic(
	event.TypedGenericEvent[ctrlclient.Object]) bool {

	return false
}

// Delete implements predicate.Predicate.
func (StatusChangedPredicate) Delete(
	event.TypedDeleteEvent[ctrlclient.Object]) bool {

	return true
}

// Update implements predicate.Predicate.
func (StatusChangedPredicate) Update(
	e event.TypedUpdateEvent[ctrlclient.Object]) bool {

	oldState, ok := e.ObjectOld.(*lifecyclev1.LifecycleState)
	if !ok {
		return false
	}
	newState, ok := e.ObjectNew.(*lifecyclev1.LifecycleState)
	if !ok {
		return false
	}
	return !apiequality.Semantic.DeepEqual(oldState.Status, newState.Status)
}
