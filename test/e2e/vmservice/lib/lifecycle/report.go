// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package lifecycle

import (
	"context"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"

	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
)

// ReportHook reports the hook's result in the VM's LifecycleState status, as
// the executor identity. It waits for the Lifecycle Operator to list the hook
// under the stage, then makes the hook's own status entry InProgress, then
// state (Succeeded or Failed). It never writes HooksReady, spec.stages[] or
// LifecycleSubscribedStages; those are the Lifecycle Operator's.
func (e *Executor) ReportHook(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	vmName, stage, hookName string,
	state lifecyclev1.HookState,
	message string) {

	GinkgoHelper()

	Expect(state).To(BeElementOf(
		lifecyclev1.HookStateSucceeded, lifecyclev1.HookStateFailed),
		"ReportHook reports a terminal state")

	vm, err := utils.GetVirtualMachine(ctx, e.Admin, e.Namespace, vmName)
	Expect(err).ToNot(HaveOccurred(), "get VirtualMachine %s/%s", e.Namespace, vmName)

	e.WaitForStageHook(ctx, config, vm, stage, hookName)

	By(fmt.Sprintf("Reporting hook %s of stage %s on VM %s/%s: %s",
		hookName, stage, e.Namespace, vmName, state))

	// The state machine is Pending -> InProgress -> terminal.
	Expect(e.setHookState(ctx, vm, stage, hookName,
		lifecyclev1.HookStateInProgress, "")).To(Succeed(),
		"set hook %s InProgress", hookName)
	Expect(e.setHookState(ctx, vm, stage, hookName, state, message)).To(Succeed(),
		"set hook %s %s", hookName, state)
}

// setHookState patches only the one hook's status entry, retrying on conflict
// with a fresh read, under the optimistic lock because the Lifecycle Operator
// also writes this list.
func (e *Executor) setHookState(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	stage, hookName string,
	state lifecyclev1.HookState,
	message string) error {

	key := types.NamespacedName{
		Namespace: vm.Namespace,
		Name:      lifecyclev1.LifecycleStateName(TargetKind, vm.UID),
	}

	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		obj := &lifecyclev1.LifecycleState{}
		if err := e.Client.Get(ctx, key, obj); err != nil {
			return err
		}

		hook := findHookStatus(obj, stage, hookName)
		if hook == nil {
			return fmt.Errorf("hook %s not listed under stage %s of %s", hookName, stage, key)
		}

		base := obj.DeepCopy()
		hook.State = state
		hook.Message = message
		hook.LastTransitionTime = metav1.Now()

		return e.Client.Status().Patch(ctx, obj,
			ctrlclient.MergeFromWithOptions(base, ctrlclient.MergeFromWithOptimisticLock{}))
	})
}
