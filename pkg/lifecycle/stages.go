// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package lifecycle

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/util/retry"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/record"
)

const (
	// StagesName is the name of the cluster-scoped LifecycleStages instance
	// VM Operator publishes for VirtualMachine.
	StagesName = "vmoperator-stages"

	// declarationMismatchReason is the reason of the warning event emitted when
	// the published instance differs from what VM Operator declares.
	declarationMismatchReason = "DeclarationMismatch"
)

// publishBackoff bounds the retries of PublishStages so that a failing API
// server never holds up startup for long.
var publishBackoff = wait.Backoff{
	Duration: 100 * time.Millisecond,
	Factor:   2,
	Steps:    4,
}

// desiredStages returns the target and the stages this version of VM Operator
// publishes. The instance may hold more stages, added by a newer version.
func desiredStages() lifecyclev1.LifecycleStagesSpec {
	return lifecyclev1.LifecycleStagesSpec{
		Target: lifecyclev1.LifecycleStagesTarget{
			Group: TargetGroup,
			Kind:  TargetKind,
		},
		Stages: []lifecyclev1.LifecycleStageDefinition{
			{
				Name:          StageCreate,
				Description:   "Before the VM is created in vSphere.",
				Type:          lifecyclev1.LifecycleStageTypeReentrant,
				Blocking:      true,
				EventName:     "CreateSuccess",
				ConditionName: vmopv1.VirtualMachineConditionLifecycleHookReady,
			},
			{
				Name:          StagePowerStateChange,
				Description:   "Before a power operation (on, off, suspend, resume, restart) is applied.",
				Type:          lifecyclev1.LifecycleStageTypeReentrant,
				Blocking:      true,
				EventName:     "UpdateSuccess",
				ConditionName: vmopv1.VirtualMachineConditionLifecycleHookReady,
			},
			{
				Name:          StageDelete,
				Description:   "Before the VM is deleted from vSphere.",
				Type:          lifecyclev1.LifecycleStageTypeReentrant,
				Blocking:      true,
				EventName:     "DeleteSuccess",
				ConditionName: vmopv1.VirtualMachineConditionLifecycleHookReady,
			},
			{
				Name:          StageResourceDelete,
				Description:   "Before the VM's Kubernetes finalizer is removed.",
				Type:          lifecyclev1.LifecycleStageTypeReentrant,
				Blocking:      true,
				ConditionName: vmopv1.VirtualMachineConditionLifecycleHookReady,
			},
		},
	}
}

// +kubebuilder:rbac:groups=lifecycle.vcfa.vmware.com,resources=lifecyclestages,verbs=get;create;patch

// PublishStages applies the vmoperator-stages LifecycleStages instance so the
// Lifecycle Operator can discover VM Operator's stages. It creates the object
// if absent. Otherwise it only adds the missing stages and updates
// descriptions. It keeps any stage it does not know, since a newer version may
// have added it. If the target or one of VM Operator's stages differs in any
// other way, it changes nothing and emits a DeclarationMismatch warning event.
// It does nothing when the capability is off, and never deletes.
//
// Pass a client that does not read through the manager's cache, so that no
// informer is started for LifecycleStages; nothing watches that type.
//
// Failures are retried with a short bounded backoff. The caller logs the
// returned error and continues: a failed publish must never block startup. A
// mismatch is not an error, since a retry cannot resolve it.
func PublishStages(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	recorder record.Recorder) error {

	if !pkgcfg.FromContext(ctx).Features.LifecycleHooks {
		return nil
	}

	if err := retry.OnError(
		publishBackoff,
		func(error) bool { return true },
		func() error { return applyStages(ctx, k8sClient, recorder) }); err != nil {

		return fmt.Errorf(
			"failed to publish LifecycleStages %s: %w", StagesName, err)
	}

	return nil
}

// applyStages makes one attempt to create or update the instance. The patch
// replaces the whole list of stages, so it uses an optimistic lock: a stage that
// another version adds concurrently causes a conflict instead of being lost.
func applyStages(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	recorder record.Recorder) error {

	var (
		logger  = pkglog.FromContextOrDefault(ctx).WithValues("name", StagesName)
		desired = desiredStages()
		stages  lifecyclev1.LifecycleStages
	)

	if err := k8sClient.Get(
		ctx, ctrlclient.ObjectKey{Name: StagesName}, &stages); err != nil {

		if !apierrors.IsNotFound(err) {
			return err
		}
		stages.Name = StagesName
		stages.Spec = desired
		if err := k8sClient.Create(ctx, &stages); err != nil {
			return err
		}
		logger.Info("Created LifecycleStages")
		return nil
	}

	merged, mismatches := mergeStages(stages.Spec.Stages, desired.Stages)
	if stages.Spec.Target != desired.Target {
		mismatches = append(mismatches, "spec.target")
	}
	if len(mismatches) > 0 {
		logger.Info(
			"LifecycleStages differs from what VM Operator declares, not updating it",
			"mismatches", mismatches)
		recorder.Warnf(
			&stages,
			declarationMismatchReason,
			"Not updated because it differs from what VM Operator declares: %s",
			strings.Join(mismatches, ", "))
		return nil
	}

	if slices.Equal(stages.Spec.Stages, merged) {
		return nil
	}

	base := stages.DeepCopy()
	stages.Spec.Stages = merged
	if err := k8sClient.Patch(
		ctx,
		&stages,
		ctrlclient.MergeFromWithOptions(
			base, ctrlclient.MergeFromWithOptimisticLock{})); err != nil {

		return err
	}
	logger.Info("Updated LifecycleStages")
	return nil
}

// mergeStages returns the existing stages with the missing desired ones added
// and the descriptions of the others updated. It also returns the desired
// stages that already exist but differ in another field, which it leaves as
// they are.
func mergeStages(
	existing, desired []lifecyclev1.LifecycleStageDefinition,
) (merged []lifecyclev1.LifecycleStageDefinition, mismatches []string) {

	merged = slices.Clone(existing)
	for _, d := range desired {
		i := slices.IndexFunc(
			merged,
			func(s lifecyclev1.LifecycleStageDefinition) bool {
				return s.Name == d.Name
			})
		if i < 0 {
			merged = append(merged, d)
			continue
		}

		updated := merged[i]
		updated.Description = d.Description
		if updated != d {
			mismatches = append(mismatches, "stage "+d.Name)
			continue
		}
		merged[i] = updated
	}
	return merged, mismatches
}
