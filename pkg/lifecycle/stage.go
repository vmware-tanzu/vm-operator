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
	"github.com/vmware-tanzu/vm-operator/pkg/record"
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

// ErrHooksConflict is returned when the LifecycleState changed after it was read,
// so VM Operator's write was rejected. It wraps ErrHooksBlocked, since the stage is
// held until a retry evaluates it again, but unlike it also requeues: the watch
// does not pass every change that can cause a conflict.
var ErrHooksConflict = fmt.Errorf("%w: %w",
	ErrHooksBlocked,
	pkgerr.RequeueError{Message: "LifecycleState changed"})

// IsHooksBlocked returns true if err is, or wraps, ErrHooksBlocked. That includes
// ErrHooksConflict.
func IsHooksBlocked(err error) bool {
	return errors.Is(err, ErrHooksBlocked)
}

// AdoptLifecycleState adds VM Operator's finalizer to the VM's LifecycleState if
// it has one without it, so that namespace deletion cannot remove the object
// before the Delete and ResourceDelete hooks run. It never creates a
// LifecycleState: only ReconcileStage does, when a checkpoint is reached. It is a
// no-op if the capability is off.
//
// The design contradicts itself on when VM Operator creates a LifecycleState. This
// is distilled from it: create only when there is an operation to hold, otherwise
// just adopt what the Lifecycle Operator created.
//
// The LifecycleHookReady condition is not written, since no stage is evaluated. A
// conflict is not an error: StatusChangedPredicate passes every update of an
// object without the finalizer, so the write that caused the conflict reconciles
// the VM again.
func AdoptLifecycleState(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine) error {

	if !pkgcfg.FromContext(ctx).Features.LifecycleHooks {
		return nil
	}

	state, err := getState(ctx, k8sClient, vm)
	if err != nil || state == nil {
		return err
	}
	if err := adoptState(ctx, k8sClient, state); !errors.Is(err, ErrHooksConflict) {
		return err
	}
	return nil
}

// adoptState adds VM Operator's finalizer to the state if it is missing.
func adoptState(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	state *lifecyclev1.LifecycleState) error {

	if controllerutil.ContainsFinalizer(state, lifecycleStateFinalizer) ||
		!state.DeletionTimestamp.IsZero() {
		// Already adopted, or being deleted, when a finalizer cannot be added.
		return nil
	}

	base := state.DeepCopy()
	controllerutil.AddFinalizer(state, lifecycleStateFinalizer)
	if err := patchState(ctx, k8sClient, state, base); err != nil {
		return fmt.Errorf(
			"failed to add finalizer to LifecycleState %s/%s: %w",
			state.Namespace, state.Name, err)
	}
	return nil
}

// getOrCreateState returns the VM's LifecycleState, adopting it if it lacks VM
// Operator's finalizer. If the VM has none and LifecycleSubscribedStages lists at
// least one stage for VirtualMachine, it creates one with every listed stage at
// (false, false). It returns nil if no stage is hooked.
func getOrCreateState(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine) (*lifecyclev1.LifecycleState, error) {

	state, err := getState(ctx, k8sClient, vm)
	if err != nil {
		return nil, err
	}

	if state != nil {
		if err := adoptState(ctx, k8sClient, state); err != nil {
			return nil, err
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
			// "no hook": hold until the watch sees the object, which
			// reconciles the VM again.
			return nil, ErrHooksBlocked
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
// When it releases a hold because a hook failed, it emits a <Stage>HookFailed
// warning event on the VM with the recorder from the context, which must have one.
//
// Any other stage still paused is released in the same write, since its action
// will no longer run. If this stage has no hook, the condition is set to True for
// the released stage.
//
// Passing StageResourceDelete also removes VM Operator's finalizer from the
// LifecycleState, whether or not the stage has a hook, since that is the last
// checkpoint in the VM's life.
//
// Of the VM, only vm.Status.Conditions is mutated; the caller persists it.
// Writes to the LifecycleState are optimistic-lock patches, and a conflict is
// returned as ErrHooksConflict, which requeues the VM.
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
		markUnknown(vm, stageName, err)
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

	if state == nil {
		return nil
	}

	base := state.DeepCopy()
	// Reaching this checkpoint means the action of any other stage still paused
	// will no longer run, such as a power change when the VM is deleted.
	abandoned := releaseOtherStages(state, stageName)

	idx := stageIndex(state, stageName)
	if idx < 0 {
		// The stage has no hook.
		if stageName == StageResourceDelete {
			controllerutil.RemoveFinalizer(state, lifecycleStateFinalizer)
		}
		if err := patchState(ctx, k8sClient, state, base); err != nil {
			return fmt.Errorf(
				"failed to release LifecycleState %s/%s: %w",
				state.Namespace, state.Name, err)
		}
		if abandoned != "" {
			markAbandoned(vm, abandoned)
		}
		return nil
	}

	var (
		stage  = &state.Spec.Stages[idx]
		status = findStageStatus(state, stageName)
		ready  *metav1.Condition
	)

	if status != nil {
		ready = apimeta.FindStatusCondition(
			status.Conditions, HooksReadyConditionType)
	}

	var (
		failed  = isHookFailedDone(ready)
		proceed bool
	)

	switch {
	case !stage.WorkflowPaused && status == nil:
		// Ready to hold.
		stage.WorkflowPaused = true
		stage.WorkflowResumed = false

	case !stage.WorkflowPaused:
		// The previous hold is still being cleared; pausing now would reuse its
		// results. Wait for the Lifecycle Operator to remove the stale results
		// from the status, which triggers a reconcile of this VM. Until then
		// only a failure is worth reporting.
		if !failed {
			ready = nil
		}

	case ready != nil && ready.Status == metav1.ConditionTrue:
		releaseStage(stage)
		proceed = !failed
		if proceed && stageName == StageResourceDelete {
			// Remove the finalizer in the same write: a separate patch would
			// conflict with the Lifecycle Operator removing the status entry in
			// response to this one.
			controllerutil.RemoveFinalizer(state, lifecycleStateFinalizer)
		}

	default:
		// HooksReady absent or not True means the Lifecycle Operator has not
		// resolved the stage yet, so there is nothing to act on: wait. VM
		// Operator adds no timeout; a hook that must not block forever declares
		// a timeout policy, which the Lifecycle Operator resolves into
		// HooksReady.
	}

	if err := patchState(ctx, k8sClient, state, base); err != nil {
		return fmt.Errorf("failed to update stage %s: %w", stageName, err)
	}

	switch {
	case ready == nil:
		markWaiting(vm, stageName, nil)
	case proceed:
		conditions.Set(vm, &metav1.Condition{
			Type:    conditionType,
			Status:  metav1.ConditionTrue,
			Reason:  stageName + "Stage",
			Message: ready.Message,
		})
		return nil
	case failed:
		markFailed(vm, stageName, ready)
		if base.Spec.Stages[idx].WorkflowPaused {
			// This pass released the failed hold, so the event is emitted once
			// for each hold. The next hold overwrites the condition, which
			// leaves the event as the only lasting record of the failure.
			record.FromContext(ctx).Warnf(
				vm,
				stageName+"HookFailed",
				"%s hook failed%s",
				stageName, suffix(ready.Message))
		}
	default:
		markWaiting(vm, stageName, ready)
	}
	return ErrHooksBlocked
}

// AbandonStage releases the stage if it is paused, whatever HooksReady says, and
// sets the condition to True. Its action will no longer run. Use it when no
// checkpoint is reached, since ReconcileStage releases every other paused stage
// itself. It never creates the LifecycleState. It is a no-op if the capability is
// off, the VM has no LifecycleState, or the stage is not paused.
func AbandonStage(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	stageName string) error {

	if !pkgcfg.FromContext(ctx).Features.LifecycleHooks {
		return nil
	}

	state, err := getState(ctx, k8sClient, vm)
	if err != nil || state == nil {
		return err
	}

	idx := stageIndex(state, stageName)
	if idx < 0 || !state.Spec.Stages[idx].WorkflowPaused {
		return nil
	}

	base := state.DeepCopy()
	releaseStage(&state.Spec.Stages[idx])
	if err := patchState(ctx, k8sClient, state, base); err != nil {
		return fmt.Errorf("failed to abandon stage %s: %w", stageName, err)
	}

	markAbandoned(vm, stageName)
	return nil
}

// markUnknown records that hooks could not be evaluated.
func markUnknown(vm *vmopv1.VirtualMachine, stageName string, err error) {
	conditions.Set(vm, &metav1.Condition{
		Type:    conditionType,
		Status:  metav1.ConditionUnknown,
		Reason:  stageName + "Stage",
		Message: fmt.Sprintf("Could not evaluate %s hooks: %v", stageName, err),
	})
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

// releaseStage ends the stage's hold.
func releaseStage(stage *lifecyclev1.StageSpec) {
	stage.WorkflowPaused = false
	stage.WorkflowResumed = true
}

// releaseOtherStages releases every paused stage except stageName. It returns
// the name of a stage it released, or an empty string if there was none. At most
// one is expected, since every checkpoint releases the others.
func releaseOtherStages(
	state *lifecyclev1.LifecycleState,
	stageName string) string {

	var released string
	for i := range state.Spec.Stages {
		stage := &state.Spec.Stages[i]
		if stage.WorkflowPaused && stage.Name != stageName {
			releaseStage(stage)
			released = stage.Name
		}
	}
	return released
}

// patchState writes the changes made to state since base with an optimistic
// lock. It writes nothing if there are none, and returns ErrHooksConflict if the
// object changed since it was read.
func patchState(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	state, base *lifecyclev1.LifecycleState) error {

	if apiequality.Semantic.DeepEqual(state, base) {
		return nil
	}

	err := k8sClient.Patch(
		ctx,
		state,
		ctrlclient.MergeFromWithOptions(
			base, ctrlclient.MergeFromWithOptimisticLock{}))
	if apierrors.IsConflict(err) {
		return ErrHooksConflict
	}
	return err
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

// markAbandoned records that the stage was released because its action will no
// longer run.
func markAbandoned(vm *vmopv1.VirtualMachine, stageName string) {
	conditions.Set(vm, &metav1.Condition{
		Type:   conditionType,
		Status: metav1.ConditionTrue,
		Reason: stageName + "Stage",
	})
}

func suffix(msg string) string {
	if msg == "" {
		return ""
	}
	return ": " + msg
}

// StatusChangedPredicate filters LifecycleState events down to the ones that VM
// Operator may have to act on: creates; deletes; changes to status; and updates
// that leave the object without VM Operator's finalizer, for adoption. It drops
// VM Operator's own spec writes.
//
// Creates include VM Operator's own, since a checkpoint that finds the object
// missing from the cache waits for it to appear.
type StatusChangedPredicate struct {
	predicate.TypedFuncs[ctrlclient.Object]
}

// Create implements predicate.Predicate.
func (StatusChangedPredicate) Create(
	event.TypedCreateEvent[ctrlclient.Object]) bool {

	return true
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
	return !controllerutil.ContainsFinalizer(newState, lifecycleStateFinalizer) ||
		!apiequality.Semantic.DeepEqual(oldState.Status, newState.Status)
}
