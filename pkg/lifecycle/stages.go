// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package lifecycle

import (
	"context"
	"fmt"
	"time"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/util/wait"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
)

const (
	// StagesName is the name of the cluster-scoped LifecycleStages instance
	// VM Operator publishes for VirtualMachine.
	StagesName = "vmoperator-stages"
)

// publishBackoff bounds the retries of PublishStages so that a failing API
// server never holds up startup for long.
var publishBackoff = wait.Backoff{
	Duration: 100 * time.Millisecond,
	Factor:   2,
	Steps:    4,
}

// desiredStages returns the spec VM Operator publishes. VM Operator owns the
// whole instance, so this is the only definition of it.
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
				Description:   "Before a power operation (on, off, suspend, restart) is applied.",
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
// if absent and otherwise overwrites its spec, and does not write an unchanged
// object. It does nothing when the capability is off, and never deletes.
//
// The existing object is read through apiReader, not the manager's cache, so
// that no informer is started for LifecycleStages; nothing watches that type.
//
// Failures are retried with a short bounded backoff. The caller logs the
// returned error and continues: a failed publish must never block startup.
func PublishStages(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	apiReader ctrlclient.Reader) error {

	if !pkgcfg.FromContext(ctx).Features.LifecycleHooks {
		return nil
	}

	var lastErr error
	err := wait.ExponentialBackoffWithContext(
		ctx,
		publishBackoff,
		func(ctx context.Context) (bool, error) {
			if err := publishStages(ctx, k8sClient, apiReader); err != nil {
				lastErr = err
				pkglog.FromContextOrDefault(ctx).V(4).Info(
					"Failed to publish LifecycleStages, will retry",
					"name", StagesName, "error", err.Error())
				return false, nil
			}
			return true, nil
		})
	if err != nil {
		if lastErr != nil {
			err = lastErr
		}
		return fmt.Errorf("failed to publish LifecycleStages %s: %w", StagesName, err)
	}
	return nil
}

// publishStages creates or updates the LifecycleStages instance to match
// desiredStages. It writes nothing when the spec already matches.
func publishStages(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	apiReader ctrlclient.Reader) error {

	desired := desiredStages()
	logger := pkglog.FromContextOrDefault(ctx)

	stages := &lifecyclev1.LifecycleStages{}
	err := apiReader.Get(ctx, ctrlclient.ObjectKey{Name: StagesName}, stages)
	switch {
	case apierrors.IsNotFound(err):
		stages.Name = StagesName
		stages.Spec = desired
		if err := k8sClient.Create(ctx, stages); err != nil {
			return fmt.Errorf("failed to create LifecycleStages: %w", err)
		}
		logger.V(4).Info("Created LifecycleStages", "name", StagesName)
		return nil
	case err != nil:
		return fmt.Errorf("failed to get LifecycleStages: %w", err)
	}

	if apiequality.Semantic.DeepEqual(stages.Spec, desired) {
		logger.V(4).Info("LifecycleStages is up to date", "name", StagesName)
		return nil
	}

	base := stages.DeepCopy()
	stages.Spec = desired
	if err := k8sClient.Patch(
		ctx, stages, ctrlclient.MergeFrom(base)); err != nil {

		return fmt.Errorf("failed to patch LifecycleStages: %w", err)
	}
	logger.V(4).Info("Updated LifecycleStages", "name", StagesName)
	return nil
}
