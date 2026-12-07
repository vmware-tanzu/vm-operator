// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package lifecycle

import (
	"context"
	"slices"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"

	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
)

// The VirtualMachine target and stage names VM Operator exposes.
const (
	TargetGroup = "vmoperator.vmware.com"
	TargetKind  = "VirtualMachine"

	StageCreate           = "Create"
	StagePowerStateChange = "PowerStateChange"
	StageDelete           = "Delete"
	StageResourceDelete   = "ResourceDelete"

	// StagesObjectName is the cluster-scoped LifecycleStages VM Operator
	// publishes on startup.
	StagesObjectName = "vmoperator-stages"

	// StateFinalizer is the finalizer VM Operator keeps on a VM's
	// LifecycleState until the VM is gone.
	StateFinalizer = "vmoperator.vmware.com/lifecyclestate"
)

// AllStages lists the stages VM Operator exposes.
var AllStages = []string{
	StageCreate,
	StagePowerStateChange,
	StageDelete,
	StageResourceDelete,
}

// SubscribedStagesName is the name of the namespace's
// LifecycleSubscribedStages for VirtualMachines.
func SubscribedStagesName() string {
	return lifecyclev1.SubscribedStagesName(TargetGroup, TargetKind)
}

// RegisterHook creates a LifecycleHook on the VirtualMachine stage as the
// executor identity, then waits, read-only, for the Lifecycle Operator to list
// the stage in the namespace's LifecycleSubscribedStages. The hook is deleted
// with DeferCleanup. It returns the hook's name.
func (e *Executor) RegisterHook(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	stage string,
	skipCleanup bool) string {

	GinkgoHelper()

	name := "e2e-" + strings.ToLower(stage) + "-" + capiutil.RandomString(5)

	hook := &lifecyclev1.LifecycleHook{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: e.Namespace},
		Spec: lifecyclev1.LifecycleHookSpec{
			Target: lifecyclev1.LifecycleHookTarget{Group: TargetGroup, Kind: TargetKind},
			Stage:  stage,
		},
	}
	Expect(e.Client.Create(ctx, hook)).To(Succeed(),
		"create LifecycleHook %s/%s for stage %s", e.Namespace, name, stage)

	if !skipCleanup {
		DeferCleanup(func(ctx context.Context) {
			Expect(ctrlclient.IgnoreNotFound(e.Client.Delete(ctx, hook))).To(Succeed(),
				"delete LifecycleHook %s/%s", e.Namespace, name)
			Eventually(func(g Gomega) {
				err := e.Client.Get(ctx, ctrlclient.ObjectKeyFromObject(hook), &lifecyclev1.LifecycleHook{})
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), "LifecycleHook %s still exists", name)
			}, config.GetIntervals("default", "wait-lifecycle-hook-registered")...).
				WithContext(ctx).Should(Succeed())
		})
	}

	e.WaitForSubscribedStage(ctx, config, stage)

	return name
}

// WaitForSubscribedStage waits until the namespace's LifecycleSubscribedStages
// lists the stage.
func (e *Executor) WaitForSubscribedStage(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	stage string) {

	GinkgoHelper()

	Eventually(func(g Gomega) {
		g.Expect(e.subscribedStages(ctx)).To(ContainElement(stage))
	}, config.GetIntervals("default", "wait-lifecycle-hook-registered")...).
		WithContext(ctx).Should(Succeed(),
		"timed out waiting for stage %s in LifecycleSubscribedStages in %s", stage, e.Namespace)
}

// WaitForNoSubscribedStages waits until the namespace has no
// LifecycleSubscribedStages, the Lifecycle Operator's way of saying no stage
// has a hook.
func (e *Executor) WaitForNoSubscribedStages(
	ctx context.Context,
	config *e2eConfig.E2EConfig) {

	GinkgoHelper()

	Eventually(func(g Gomega) {
		g.Expect(e.subscribedStages(ctx)).To(BeEmpty())
	}, config.GetIntervals("default", "wait-lifecycle-hook-registered")...).
		WithContext(ctx).Should(Succeed(),
		"timed out waiting for LifecycleSubscribedStages to be empty in %s", e.Namespace)
}

func (e *Executor) subscribedStages(ctx context.Context) ([]string, error) {
	lss := &lifecyclev1.LifecycleSubscribedStages{}
	key := types.NamespacedName{Namespace: e.Namespace, Name: SubscribedStagesName()}
	if err := e.Admin.Get(ctx, key, lss); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}

		return nil, err
	}

	return lss.Spec.Stages, nil
}

// GetLifecycleState returns the VM's LifecycleState, by its canonical name.
func (e *Executor) GetLifecycleState(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) (*lifecyclev1.LifecycleState, error) {

	state := &lifecyclev1.LifecycleState{}
	key := types.NamespacedName{
		Namespace: vm.Namespace,
		Name:      lifecyclev1.LifecycleStateName(TargetKind, vm.UID),
	}
	if err := e.Admin.Get(ctx, key, state); err != nil {
		return nil, err
	}

	return state, nil
}

// WaitForStageHook waits until the Lifecycle Operator lists the hook, not yet
// in a terminal state, under the stage in the VM's LifecycleState status. A
// terminal entry left from a previous hold is not a match, so this also waits
// for that hold to be cleared.
func (e *Executor) WaitForStageHook(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	vm *vmopv1.VirtualMachine,
	stage, hookName string) {

	GinkgoHelper()

	Eventually(func(g Gomega) {
		state, err := e.GetLifecycleState(ctx, vm)
		g.Expect(err).ToNot(HaveOccurred())

		hook := findHookStatus(state, stage, hookName)
		g.Expect(hook).ToNot(BeNil(), "hook %s not listed under stage %s", hookName, stage)
		g.Expect(hook.State).To(BeElementOf(
			lifecyclev1.HookStatePending, lifecyclev1.HookStateInProgress))
	}, config.GetIntervals("default", "wait-lifecycle-stage-blocked")...).
		WithContext(ctx).Should(Succeed(),
		"timed out waiting for hook %s under stage %s of VM %s/%s",
		hookName, stage, vm.Namespace, vm.Name)
}

// WaitForLifecycleHookReady waits for the VM's LifecycleHookReady condition to
// have the status and reason, and a message containing messageSubstr.
func WaitForLifecycleHookReady(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	client ctrlclient.Client,
	ns, vmName string,
	status metav1.ConditionStatus,
	reason, messageSubstr string) {

	GinkgoHelper()

	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).ToNot(HaveOccurred())

		cond := meta.FindStatusCondition(
			vm.GetConditions(), vmopv1.VirtualMachineConditionLifecycleHookReady)
		g.Expect(cond).ToNot(BeNil())
		g.Expect(cond.Status).To(Equal(status))
		g.Expect(cond.Reason).To(Equal(reason))
		g.Expect(cond.Message).To(ContainSubstring(messageSubstr))
	}, config.GetIntervals("default", "wait-lifecycle-stage-blocked")...).
		WithContext(ctx).Should(Succeed(),
		"timed out waiting for LifecycleHookReady %s/%s on VM %s/%s",
		status, reason, ns, vmName)
}

func findHookStatus(
	state *lifecyclev1.LifecycleState,
	stage, hookName string) *lifecyclev1.HookStatus {

	i := slices.IndexFunc(state.Status.Stages, func(s lifecyclev1.StageStatus) bool {
		return s.Name == stage
	})
	if i < 0 {
		return nil
	}

	stageStatus := &state.Status.Stages[i]
	j := slices.IndexFunc(stageStatus.Hooks, func(h lifecyclev1.HookStatus) bool {
		return h.LifecycleHookRef == hookName
	})
	if j < 0 {
		return nil
	}

	return &stageStatus.Hooks[j]
}
