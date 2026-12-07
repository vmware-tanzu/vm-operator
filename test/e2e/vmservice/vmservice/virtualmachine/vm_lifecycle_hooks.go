// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"

	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/lifecycle"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
	"github.com/vmware-tanzu/vm-operator/test/e2e/wcpframework"
)

const lifecycleHookCRDName = "lifecyclehooks." + lifecyclev1.GroupName

// VMLifecycleHooksSpecInput is the input for the lifecycle hooks test spec.
type VMLifecycleHooksSpecInput struct {
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	WCPClient        wcp.WorkloadManagementAPI
	Config           *e2eConfig.E2EConfig
	ArtifactFolder   string
	SkipCleanup      bool
	WCPNamespaceName string
}

// lifecycleEnv holds what each lifecycle hooks spec needs.
type lifecycleEnv struct {
	ctx          context.Context
	config       *e2eConfig.E2EConfig
	clusterProxy framework.ClusterProxyInterface
	client       ctrlclient.Client
	executor     *lifecycle.Executor
	wcpClient    wcp.WorkloadManagementAPI
	ns           string
	vmClassName  string
	storageClass string
	imageName    string
	artifacts    string
	skipCleanup  bool
}

// VMLifecycleHooksSpec validates blocking lifecycle hooks end-to-end on a live
// WCP cluster with the Lifecycle Operator installed.
//
// The Lifecycle Operator does the fan-out and computes HooksReady. The specs
// only play the end user's hook: they register a LifecycleHook and report its
// result in the VM's LifecycleState status as a temporary identity.
//
// The specs are Serial because a hook applies to every VM in the namespace.
func VMLifecycleHooksSpec(ctx context.Context, inputGetter func() VMLifecycleHooksSpecInput) {
	const specName = "vm-lifecycle-hooks"

	var (
		input VMLifecycleHooksSpecInput
		env   *lifecycleEnv
	)

	BeforeEach(func() {
		input = inputGetter()

		Expect(input.Config).NotTo(BeNil(),
			"Invalid argument. input.Config can't be nil when calling %s spec", specName)
		Expect(input.Config.InfraConfig).NotTo(BeNil(),
			"Invalid argument. input.Config.InfraConfig can't be nil when calling %s spec", specName)
		Expect(input.ClusterProxy).NotTo(BeNil(),
			"Invalid argument. input.ClusterProxy can't be nil when calling %s spec", specName)
		Expect(input.WCPNamespaceName).NotTo(BeEmpty(),
			"Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", specName)
		Expect(os.MkdirAll(input.ArtifactFolder, 0o755)).To(Succeed(),
			"Invalid argument. input.ArtifactFolder can't be created for %s spec", specName)

		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)

		config := input.Config
		clusterProxy := input.ClusterProxy
		svClusterClient := clusterProxy.GetClient()

		// The Lifecycle Operator ships with the Event Service Supervisor
		// Service. Enable it first; the capability can be on while it is not
		// installed, and off while it is. Both need its CRDs.
		lifecycle.EnableEventService(ctx, config, input.WCPClient, svClusterClient)
		skipUnlessLifecycleCRDsInstalled(ctx, svClusterClient)

		cancelPodWatches := framework.WatchPodLogsAndEventsInNamespaces(
			ctx,
			[]string{config.GetVariable("VMOPNamespace")},
			clusterProxy.GetRESTConfig(),
			filepath.Join(input.ArtifactFolder, specName),
		)
		DeferCleanup(cancelPodWatches)

		clusterResources := config.InfraConfig.ManagementClusterConfig.Resources

		env = &lifecycleEnv{
			ctx:          ctx,
			config:       config,
			clusterProxy: clusterProxy,
			client:       svClusterClient,
			wcpClient:    input.WCPClient,
			artifacts:    input.ArtifactFolder,
			ns:           input.WCPNamespaceName,
			vmClassName:  clusterResources.VMClassName,
			storageClass: clusterResources.StorageClassName,
			skipCleanup:  input.SkipCleanup,
			imageName: vmoperator.WaitForVirtualMachineImageName(
				ctx, &config.Config, svClusterClient,
				input.WCPNamespaceName, vmservice.GetDefaultImageDisplayName(clusterResources)),
		}
	})

	Context("with the capability enabled", func() {
		BeforeEach(func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(
				input.Config.SupervisorCapabilities, consts.LifecycleHooksCapabilityName)

			env.executor = lifecycle.NewExecutor(
				ctx, env.clusterProxy.(*common.VMServiceClusterProxy), env.ns, env.skipCleanup)
		})

		// T111: the stage catalog is published at startup and restored.
		It("publishes the VirtualMachine stages and restores them after deletion and a restart",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				env.expectStagesPublished()

				By("Deleting the LifecycleStages")
				stages := &lifecyclev1.LifecycleStages{
					ObjectMeta: metav1.ObjectMeta{Name: lifecycle.StagesObjectName},
				}
				Expect(ctrlclient.IgnoreNotFound(env.executor.ClusterAdmin.Delete(ctx, stages))).To(Succeed(),
					"delete LifecycleStages %s", lifecycle.StagesObjectName)

				lifecycle.RestartVMOperator(ctx, env.config, env.client)

				env.expectStagesPublished()
			})

		// T113: no hooks means no behavior change.
		It("does not change VM create, power cycle and delete when no hook is registered",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				env.executor.WaitForNoSubscribedStages(ctx, env.config)

				vm := env.createVM(vmopv1.VirtualMachinePowerStateOn)
				env.waitCreated(vm.Name)

				vmoperator.PowerOffVirtualMachineAndWait(ctx, env.config, env.client, env.ns, vm.Name)
				vmoperator.PowerOnVirtualMachineAndWait(ctx, env.config, env.client, env.ns, vm.Name)

				created, err := utils.GetVirtualMachine(ctx, env.client, env.ns, vm.Name)
				Expect(err).ToNot(HaveOccurred(), "get VM")
				Expect(meta.FindStatusCondition(
					created.GetConditions(), vmopv1.VirtualMachineConditionLifecycleHookReady)).To(BeNil(),
					"LifecycleHookReady must be absent without hooks")

				_, err = env.executor.GetLifecycleState(ctx, created)
				Expect(apierrors.IsNotFound(err)).To(BeTrue(),
					"no LifecycleState is created without hooks, got: %v", err)

				Expect(env.client.Delete(ctx, created)).To(Succeed(), "delete VM")
				vmoperator.WaitForVirtualMachineToBeDeleted(ctx, env.config, env.client, env.ns, vm.Name)
			})

		// T114: Create stage.
		It("holds the VM create until the Create hook succeeds",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				hook := env.executor.RegisterHook(ctx, env.config, lifecycle.StageCreate, env.skipCleanup)

				vm := env.createVM(vmopv1.VirtualMachinePowerStateOn)

				By("Waiting for the Create stage to block")
				lifecycle.WaitForLifecycleHookReady(ctx, env.config, env.client, env.ns, vm.Name,
					metav1.ConditionFalse,
					vmopv1.VirtualMachineLifecycleHookReadyCreateStageReason,
					"Waiting for Create hooks")
				env.expectNotCreated(vm.Name)

				env.executor.ReportHook(ctx, env.config, vm.Name, lifecycle.StageCreate, hook,
					lifecyclev1.HookStateSucceeded, "")

				By("Waiting for the stage to release and the VM to be created")
				lifecycle.WaitForLifecycleHookReady(ctx, env.config, env.client, env.ns, vm.Name,
					metav1.ConditionTrue,
					vmopv1.VirtualMachineLifecycleHookReadyCreateStageReason, "")
				env.waitCreated(vm.Name)
			})

		// T115: PowerStateChange stage, each direction.
		It("holds each power state change until the PowerStateChange hook succeeds",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				hook := env.executor.RegisterHook(ctx, env.config, lifecycle.StagePowerStateChange, env.skipCleanup)

				// Creating a powered-off VM is not a power state change.
				vm := env.createVM(vmopv1.VirtualMachinePowerStateOff)
				env.waitCreated(vm.Name)

				from := vmopv1.VirtualMachinePowerStateOff
				for _, to := range []vmopv1.VirtualMachinePowerState{
					vmopv1.VirtualMachinePowerStateOn,
					vmopv1.VirtualMachinePowerStateSuspended,
					vmopv1.VirtualMachinePowerStateOn,
					vmopv1.VirtualMachinePowerStateOff,
				} {
					env.holdPowerStateChange(vm.Name, hook, from, to)
					from = to
				}
			})

		It("holds a restart until the PowerStateChange hook succeeds",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				hook := env.executor.RegisterHook(ctx, env.config, lifecycle.StagePowerStateChange, env.skipCleanup)

				// The hook holds the initial power-on too.
				vm := env.createVM(vmopv1.VirtualMachinePowerStateOn)
				lifecycle.WaitForLifecycleHookReady(ctx, env.config, env.client, env.ns, vm.Name,
					metav1.ConditionFalse,
					vmopv1.VirtualMachineLifecycleHookReadyPowerStateChangeStageReason,
					"Waiting for PowerStateChange hooks")
				env.executor.ReportHook(ctx, env.config, vm.Name, lifecycle.StagePowerStateChange, hook,
					lifecyclev1.HookStateSucceeded, "")
				env.waitCreated(vm.Name)
				vmoperator.WaitForVirtualMachinePowerState(ctx, env.config, env.client, env.ns, vm.Name,
					vmopv1.VirtualMachinePowerStateOn)

				By("Requesting a restart")
				Expect(vmoperator.PatchVirtualMachine(ctx, env.client, env.ns, vm.Name,
					func(vm *vmopv1.VirtualMachine) error {
						vm.Spec.NextRestartTime = "now"
						return nil
					})).To(Succeed(), "request restart")

				// The restart is only observable through the condition: the
				// hold is released with the VM still powered on.
				env.waitHeldThenReport(vm.Name, hook, lifecycle.StagePowerStateChange,
					vmopv1.VirtualMachineLifecycleHookReadyPowerStateChangeStageReason)
				vmoperator.WaitForVirtualMachinePowerState(ctx, env.config, env.client, env.ns, vm.Name,
					vmopv1.VirtualMachinePowerStateOn)
			})

		// T116: Delete and ResourceDelete stages.
		DescribeTable("holds the VM delete until the Delete and ResourceDelete hooks succeed",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"),
			func(stages []string) {
				hooks := map[string]string{}
				for _, stage := range stages {
					hooks[stage] = env.executor.RegisterHook(ctx, env.config, stage, env.skipCleanup)
				}

				vm := env.createVM(vmopv1.VirtualMachinePowerStateOn)
				env.waitCreated(vm.Name)

				created, err := utils.GetVirtualMachine(ctx, env.client, env.ns, vm.Name)
				Expect(err).ToNot(HaveOccurred(), "get VM")

				By("Deleting the VM")
				Expect(env.client.Delete(ctx, created)).To(Succeed(), "delete VM")

				if hook, ok := hooks[lifecycle.StageDelete]; ok {
					env.waitHeldThenReport(vm.Name, hook, lifecycle.StageDelete,
						vmopv1.VirtualMachineLifecycleHookReadyDeleteStageReason)
				}
				if hook, ok := hooks[lifecycle.StageResourceDelete]; ok {
					env.waitHeldThenReport(vm.Name, hook, lifecycle.StageResourceDelete,
						vmopv1.VirtualMachineLifecycleHookReadyResourceDeleteStageReason)
				}

				vmoperator.WaitForVirtualMachineToBeDeleted(ctx, env.config, env.client, env.ns, vm.Name)

				By("Waiting for the LifecycleState to be removed with the VM")
				Eventually(func(g Gomega) {
					_, err := env.executor.GetLifecycleState(ctx, created)
					g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), "LifecycleState still exists: %v", err)
				}, env.config.GetIntervals("default", "wait-lifecycle-stage-released")...).
					WithContext(ctx).Should(Succeed())
			},
			Entry("both stages hooked", []string{lifecycle.StageDelete, lifecycle.StageResourceDelete}),
			Entry("only Delete hooked", []string{lifecycle.StageDelete}),
			Entry("only ResourceDelete hooked", []string{lifecycle.StageResourceDelete}),
		)

		// T117: a failed hook releases the hold, but the action does not run.
		It("does not run the power change when every PowerStateChange hook fails",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				hook := env.executor.RegisterHook(ctx, env.config, lifecycle.StagePowerStateChange, env.skipCleanup)
				vm, rec := env.holdPowerOn()

				env.executor.ReportHook(ctx, env.config, vm.Name, lifecycle.StagePowerStateChange, hook,
					lifecyclev1.HookStateFailed, "failed on purpose")

				By("Waiting for the hold to be released with a hook-failed message")
				rec.expect("hook-failed message", func(c recordedCondition) bool {
					return c.status == metav1.ConditionFalse &&
						strings.HasPrefix(c.message, "PowerStateChange hook failed")
				})
				env.expectPowerState(vm.Name, vmopv1.VirtualMachinePowerStateOff)

				By("Waiting for the stage to pause again once the Lifecycle Operator clears the entry")
				lifecycle.WaitForLifecycleHookReady(ctx, env.config, env.client, env.ns, vm.Name,
					metav1.ConditionFalse,
					vmopv1.VirtualMachineLifecycleHookReadyPowerStateChangeStageReason,
					"Waiting for PowerStateChange hooks")
			})

		It("keeps the stage held while another hook is pending after one fails",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				failing := env.executor.RegisterHook(ctx, env.config, lifecycle.StagePowerStateChange, env.skipCleanup)
				passing := env.executor.RegisterHook(ctx, env.config, lifecycle.StagePowerStateChange, env.skipCleanup)
				vm, rec := env.holdPowerOn()

				env.executor.ReportHook(ctx, env.config, vm.Name, lifecycle.StagePowerStateChange, failing,
					lifecyclev1.HookStateFailed, "first hook failed")

				By("Waiting for the hook-failed-waiting message")
				lifecycle.WaitForLifecycleHookReady(ctx, env.config, env.client, env.ns, vm.Name,
					metav1.ConditionFalse,
					vmopv1.VirtualMachineLifecycleHookReadyPowerStateChangeStageReason,
					"PowerStateChange hook failed, waiting for remaining hooks")
				env.expectPowerState(vm.Name, vmopv1.VirtualMachinePowerStateOff)

				By("Finishing the other hook, which releases the hold without the action")
				env.executor.ReportHook(ctx, env.config, vm.Name, lifecycle.StagePowerStateChange, passing,
					lifecyclev1.HookStateSucceeded, "")
				rec.expect("hook-failed message", isHookFailedProceeded)
				env.expectPowerState(vm.Name, vmopv1.VirtualMachinePowerStateOff)
			})

		// T118: a hook registered after the VM is running.
		It("holds the delete on a Delete hook registered after the Create hook resolved",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				createHook := env.executor.RegisterHook(ctx, env.config, lifecycle.StageCreate, env.skipCleanup)
				vm := env.createVM(vmopv1.VirtualMachinePowerStateOn)
				env.waitHeldThenReport(vm.Name, createHook, lifecycle.StageCreate,
					vmopv1.VirtualMachineLifecycleHookReadyCreateStageReason)
				env.waitCreated(vm.Name)

				deleteHook := env.executor.RegisterHook(ctx, env.config, lifecycle.StageDelete, env.skipCleanup)

				created, err := utils.GetVirtualMachine(ctx, env.client, env.ns, vm.Name)
				Expect(err).ToNot(HaveOccurred(), "get VM")

				By("Waiting for the Lifecycle Operator to add the Delete stage to the LifecycleState")
				Eventually(func(g Gomega) {
					state, err := env.executor.GetLifecycleState(ctx, created)
					g.Expect(err).ToNot(HaveOccurred())
					g.Expect(state.Spec.Stages).To(ContainElement(
						HaveField("Name", lifecycle.StageDelete)))
				}, env.config.GetIntervals("default", "wait-lifecycle-stage-blocked")...).
					WithContext(ctx).Should(Succeed())

				Expect(env.client.Delete(ctx, created)).To(Succeed(), "delete VM")

				By("Waiting for the Delete stage to block")
				lifecycle.WaitForLifecycleHookReady(ctx, env.config, env.client, env.ns, vm.Name,
					metav1.ConditionFalse,
					vmopv1.VirtualMachineLifecycleHookReadyDeleteStageReason,
					"Waiting for Delete hooks")

				state, err := env.executor.GetLifecycleState(ctx, created)
				Expect(err).ToNot(HaveOccurred(), "get LifecycleState")
				Expect(state.Finalizers).To(ContainElement(lifecycle.StateFinalizer),
					"VM Operator must hold the LifecycleState with its finalizer")

				env.executor.ReportHook(ctx, env.config, vm.Name, lifecycle.StageDelete, deleteHook,
					lifecyclev1.HookStateSucceeded, "")
				vmoperator.WaitForVirtualMachineToBeDeleted(ctx, env.config, env.client, env.ns, vm.Name)
			})

		// T119: namespace deletion does not bypass a Delete hook (SC-007).
		DescribeTable("holds a delete in a terminating namespace until the Delete hook succeeds",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"),
			func(deleteNamespace bool) {
				nsEnv := env.newNamespaceEnv()

				hook := nsEnv.executor.RegisterHook(ctx, env.config, lifecycle.StageDelete, env.skipCleanup)
				vm := nsEnv.createVM(vmopv1.VirtualMachinePowerStateOn)
				nsEnv.waitCreated(vm.Name)

				created, err := utils.GetVirtualMachine(ctx, nsEnv.client, nsEnv.ns, vm.Name)
				Expect(err).ToNot(HaveOccurred(), "get VM")

				if deleteNamespace {
					By("Deleting the namespace")
					Expect(env.wcpClient.DeleteNamespace(nsEnv.ns)).To(Succeed(), "delete namespace %s", nsEnv.ns)
				} else {
					By("Deleting the VM")
					Expect(nsEnv.client.Delete(ctx, created)).To(Succeed(), "delete VM")
				}

				By("Waiting for the Delete stage to block")
				lifecycle.WaitForLifecycleHookReady(ctx, env.config, nsEnv.client, nsEnv.ns, vm.Name,
					metav1.ConditionFalse,
					vmopv1.VirtualMachineLifecycleHookReadyDeleteStageReason,
					"Waiting for Delete hooks")

				if deleteNamespace {
					By("Checking the namespace, VM and LifecycleState are retained")
					Consistently(func(g Gomega) {
						ns, err := wcp.GetCorev1Namespace(ctx, nsEnv.client, nsEnv.ns)
						g.Expect(err).ToNot(HaveOccurred(), "namespace was removed while the hook is pending")
						g.Expect(ns.DeletionTimestamp.IsZero()).To(BeFalse(), "namespace is not terminating")

						_, err = utils.GetVirtualMachine(ctx, nsEnv.client, nsEnv.ns, vm.Name)
						g.Expect(err).ToNot(HaveOccurred(), "VM was removed while the hook is pending")

						_, err = nsEnv.executor.GetLifecycleState(ctx, created)
						g.Expect(err).ToNot(HaveOccurred(), "LifecycleState was removed while the hook is pending")
					}, 30*time.Second, 3*time.Second).WithContext(ctx).Should(Succeed())
				}

				nsEnv.executor.ReportHook(ctx, env.config, vm.Name, lifecycle.StageDelete, hook,
					lifecyclev1.HookStateSucceeded, "")

				vmoperator.WaitForVirtualMachineToBeDeleted(ctx, env.config, nsEnv.client, nsEnv.ns, vm.Name)
				Eventually(func(g Gomega) {
					_, err := nsEnv.executor.GetLifecycleState(ctx, created)
					g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), "LifecycleState still exists: %v", err)
				}, env.config.GetIntervals("default", "wait-lifecycle-stage-released")...).
					WithContext(ctx).Should(Succeed())

				if deleteNamespace {
					wcp.WaitForNamespaceDeleted(env.wcpClient, nsEnv.ns)
				}
			},
			Entry("namespace deletion", true),
			Entry("single VM deletion", false),
		)

		// T120: a hold whose action is no longer wanted is released without a
		// hook result.
		It("releases a held power-off when the power state is reverted",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				vm := env.createVM(vmopv1.VirtualMachinePowerStateOn)
				env.waitCreated(vm.Name)

				env.executor.RegisterHook(ctx, env.config, lifecycle.StagePowerStateChange, env.skipCleanup)

				By("Requesting a power-off, which the hook holds")
				env.patchPowerState(vm.Name, vmopv1.VirtualMachinePowerStateOff)
				lifecycle.WaitForLifecycleHookReady(ctx, env.config, env.client, env.ns, vm.Name,
					metav1.ConditionFalse,
					vmopv1.VirtualMachineLifecycleHookReadyPowerStateChangeStageReason,
					"Waiting for PowerStateChange hooks")

				By("Reverting the power state without reporting the hook")
				env.patchPowerState(vm.Name, vmopv1.VirtualMachinePowerStateOn)
				lifecycle.WaitForLifecycleHookReady(ctx, env.config, env.client, env.ns, vm.Name,
					metav1.ConditionTrue,
					vmopv1.VirtualMachineLifecycleHookReadyPowerStateChangeStageReason, "")

				env.expectStageEntryRemoved(vm.Name, lifecycle.StagePowerStateChange)
				env.expectPowerState(vm.Name, vmopv1.VirtualMachinePowerStateOn)
			})

		It("releases a held Create when the VM is deleted",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				env.executor.RegisterHook(ctx, env.config, lifecycle.StageCreate, env.skipCleanup)

				vm := env.createVM(vmopv1.VirtualMachinePowerStateOn)
				lifecycle.WaitForLifecycleHookReady(ctx, env.config, env.client, env.ns, vm.Name,
					metav1.ConditionFalse,
					vmopv1.VirtualMachineLifecycleHookReadyCreateStageReason,
					"Waiting for Create hooks")

				created, err := utils.GetVirtualMachine(ctx, env.client, env.ns, vm.Name)
				Expect(err).ToNot(HaveOccurred(), "get VM")

				By("Deleting the VM without reporting the hook")
				Expect(env.client.Delete(ctx, created)).To(Succeed(), "delete VM")
				vmoperator.WaitForVirtualMachineToBeDeleted(ctx, env.config, env.client, env.ns, vm.Name)

				Eventually(func(g Gomega) {
					_, err := env.executor.GetLifecycleState(ctx, created)
					g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), "LifecycleState still exists: %v", err)
				}, env.config.GetIntervals("default", "wait-lifecycle-stage-released")...).
					WithContext(ctx).Should(Succeed())
			})

		// T121: the Lifecycle Operator decides what a deleted hook means for
		// HooksReady, so this checks only that the VM is not stranded.
		It("does not strand a VM when its hook is deleted while the stage is paused",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				hook := env.executor.RegisterHook(ctx, env.config, lifecycle.StagePowerStateChange, env.skipCleanup)
				vm, _ := env.holdPowerOn()

				By("Deleting the hook while the stage is paused")
				Expect(env.executor.Client.Delete(ctx, &lifecyclev1.LifecycleHook{
					ObjectMeta: metav1.ObjectMeta{Name: hook, Namespace: env.ns},
				})).To(Succeed(), "delete hook %s", hook)
				env.executor.WaitForNoSubscribedStages(ctx, env.config)

				By("Waiting for the power-on to run")
				vmoperator.WaitForVirtualMachinePowerState(ctx, env.config, env.client, env.ns, vm.Name,
					vmopv1.VirtualMachinePowerStateOn)

				current, err := utils.GetVirtualMachine(ctx, env.client, env.ns, vm.Name)
				Expect(err).ToNot(HaveOccurred(), "get VM")
				GinkgoWriter.Printf("LifecycleHookReady after the hook was deleted: %+v\n",
					meta.FindStatusCondition(current.GetConditions(),
						vmopv1.VirtualMachineConditionLifecycleHookReady))

				By("Deleting the VM, which must not wait on the removed hook")
				Expect(env.client.Delete(ctx, current)).To(Succeed(), "delete VM")
				vmoperator.WaitForVirtualMachineToBeDeleted(ctx, env.config, env.client, env.ns, vm.Name)
				Eventually(func(g Gomega) {
					_, err := env.executor.GetLifecycleState(ctx, current)
					g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), "LifecycleState still exists: %v", err)
				}, env.config.GetIntervals("default", "wait-lifecycle-stage-released")...).
					WithContext(ctx).Should(Succeed())
			})

		// T122: the condition tells waiting, failed and succeeded hooks apart.
		It("reports waiting, failed and succeeded hooks in the LifecycleHookReady condition",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				By("Checking a VM in a namespace without hooks has no condition")
				env.executor.WaitForNoSubscribedStages(ctx, env.config)
				vm := env.createVM(vmopv1.VirtualMachinePowerStateOff)
				env.waitCreated(vm.Name)
				current, err := utils.GetVirtualMachine(ctx, env.client, env.ns, vm.Name)
				Expect(err).ToNot(HaveOccurred(), "get VM")
				Expect(meta.FindStatusCondition(current.GetConditions(),
					vmopv1.VirtualMachineConditionLifecycleHookReady)).To(BeNil(),
					"LifecycleHookReady must be absent without hooks")

				first := env.executor.RegisterHook(ctx, env.config, lifecycle.StagePowerStateChange, env.skipCleanup)
				second := env.executor.RegisterHook(ctx, env.config, lifecycle.StagePowerStateChange, env.skipCleanup)

				rec := env.recordHookReady(vm.Name)
				env.patchPowerState(vm.Name, vmopv1.VirtualMachinePowerStateOn)

				By("Waiting: both hooks pending")
				rec.expect("waiting message", func(c recordedCondition) bool {
					return c.status == metav1.ConditionFalse &&
						strings.HasPrefix(c.message, "Waiting for PowerStateChange hooks")
				})

				By("Hook failed, waiting for the remaining hook")
				env.executor.ReportHook(ctx, env.config, vm.Name, lifecycle.StagePowerStateChange, first,
					lifecyclev1.HookStateFailed, "first failed")
				rec.expect("hook-failed-waiting message", func(c recordedCondition) bool {
					return c.status == metav1.ConditionFalse &&
						strings.HasPrefix(c.message, "PowerStateChange hook failed, waiting for remaining hooks")
				})

				By("Hook failed, stage released without the action")
				env.executor.ReportHook(ctx, env.config, vm.Name, lifecycle.StagePowerStateChange, second,
					lifecyclev1.HookStateFailed, "second failed")
				rec.expect("hook-failed message", isHookFailedProceeded)

				By("Both hooks succeeded on the next hold")
				lifecycle.WaitForLifecycleHookReady(ctx, env.config, env.client, env.ns, vm.Name,
					metav1.ConditionFalse,
					vmopv1.VirtualMachineLifecycleHookReadyPowerStateChangeStageReason,
					"Waiting for PowerStateChange hooks")
				env.executor.ReportHook(ctx, env.config, vm.Name, lifecycle.StagePowerStateChange, first,
					lifecyclev1.HookStateSucceeded, "")
				env.executor.ReportHook(ctx, env.config, vm.Name, lifecycle.StagePowerStateChange, second,
					lifecyclev1.HookStateSucceeded, "")
				lifecycle.WaitForLifecycleHookReady(ctx, env.config, env.client, env.ns, vm.Name,
					metav1.ConditionTrue,
					vmopv1.VirtualMachineLifecycleHookReadyPowerStateChangeStageReason, "")
				vmoperator.WaitForVirtualMachinePowerState(ctx, env.config, env.client, env.ns, vm.Name,
					vmopv1.VirtualMachinePowerStateOn)
			})
	})

	Context("with the capability disabled", func() {
		BeforeEach(func() {
			skipper.SkipUnlessSupervisorCapabilityDisabled(
				input.Config.SupervisorCapabilities, consts.LifecycleHooksCapabilityName)

			env.executor = lifecycle.NewExecutor(
				ctx, env.clusterProxy.(*common.VMServiceClusterProxy), env.ns, env.skipCleanup)
		})

		// T112: the feature is off, so registered hooks change nothing. The
		// suite cannot toggle the capability, so this runs only on a
		// Supervisor where it is off.
		It("ignores registered hooks",
			Serial, Label(consts.LifecycleHooksLabel, "core-functional", "experimental"), func() {
				for _, stage := range lifecycle.AllStages {
					env.executor.RegisterHook(ctx, env.config, stage, env.skipCleanup)
				}

				vm := env.createVM(vmopv1.VirtualMachinePowerStateOn)
				env.waitCreated(vm.Name)
				vmoperator.PowerOffVirtualMachineAndWait(ctx, env.config, env.client, env.ns, vm.Name)
				vmoperator.PowerOnVirtualMachineAndWait(ctx, env.config, env.client, env.ns, vm.Name)

				created, err := utils.GetVirtualMachine(ctx, env.client, env.ns, vm.Name)
				Expect(err).ToNot(HaveOccurred(), "get VM")
				Expect(meta.FindStatusCondition(
					created.GetConditions(), vmopv1.VirtualMachineConditionLifecycleHookReady)).To(BeNil(),
					"LifecycleHookReady must be absent with the capability off")

				_, err = env.executor.GetLifecycleState(ctx, created)
				Expect(apierrors.IsNotFound(err)).To(BeTrue(),
					"VM Operator must not create a LifecycleState with the capability off, got: %v", err)

				Expect(env.client.Delete(ctx, created)).To(Succeed(), "delete VM")
				vmoperator.WaitForVirtualMachineToBeDeleted(ctx, env.config, env.client, env.ns, vm.Name)
			})
	})
}

// skipUnlessLifecycleCRDsInstalled skips the spec when the Lifecycle
// Operator's CRDs are not on the Supervisor.
func skipUnlessLifecycleCRDsInstalled(ctx context.Context, client ctrlclient.Client) {
	GinkgoHelper()

	err := client.Get(ctx, types.NamespacedName{Name: lifecycleHookCRDName},
		&apiextensionsv1.CustomResourceDefinition{})
	if apierrors.IsNotFound(err) {
		Skip(fmt.Sprintf("skip the test because the CRD %s is not installed", lifecycleHookCRDName))
	}
	Expect(err).ToNot(HaveOccurred(), "get CRD %s", lifecycleHookCRDName)
}

// newVM builds a VM that boots without bootstrap, so it needs no network.
func (e *lifecycleEnv) newVM(powerState vmopv1.VirtualMachinePowerState) *vmopv1.VirtualMachine {
	return &vmopv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "vm-lifecycle-hooks-" + capiutil.RandomString(5),
			Namespace: e.ns,
			Labels: map[string]string{
				"e2e.vmoperator.vmware.com/lifecycle-hooks-test": "true",
			},
		},
		Spec: vmopv1.VirtualMachineSpec{
			ClassName:        e.vmClassName,
			ImageName:        e.imageName,
			StorageClass:     e.storageClass,
			PowerState:       powerState,
			PromoteDisksMode: vmopv1.VirtualMachinePromoteDisksModeDisabled, // TODO: For now, should be removed later
			Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
				Disabled: true,
			},
		},
	}
}

// createVM creates a VM and registers its cleanup.
func (e *lifecycleEnv) createVM(powerState vmopv1.VirtualMachinePowerState) *vmopv1.VirtualMachine {
	GinkgoHelper()

	vm := e.newVM(powerState)
	vmoperator.CreateVirtualMachine(e.ctx, e.config, e.clusterProxy, vm, e.skipCleanup)

	return vm
}

// waitCreated waits for the VM to be created in vSphere.
func (e *lifecycleEnv) waitCreated(vmName string) {
	GinkgoHelper()

	vmoperator.WaitForVirtualMachineConditionCreated(e.ctx, e.config, e.client, e.ns, vmName)
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(e.ctx, e.client, e.ns, vmName)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(vm.Status.UniqueID).ToNot(BeEmpty())
	}, e.config.GetIntervals("default", "wait-lifecycle-stage-released")...).
		WithContext(e.ctx).Should(Succeed(), "timed out waiting for VM %s to have a UniqueID", vmName)
}

// expectNotCreated asserts the VM stays absent from vSphere for a while.
func (e *lifecycleEnv) expectNotCreated(vmName string) {
	GinkgoHelper()

	Consistently(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(e.ctx, e.client, e.ns, vmName)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(vm.Status.UniqueID).To(BeEmpty(), "VM was created while Create is held")
	}, 30*time.Second, 3*time.Second).WithContext(e.ctx).Should(Succeed())
}

// holdPowerStateChange requests the power state, asserts it is held, reports
// the hook, and waits for the power state to change.
func (e *lifecycleEnv) holdPowerStateChange(
	vmName, hook string,
	from, to vmopv1.VirtualMachinePowerState) {

	GinkgoHelper()

	By(fmt.Sprintf("Requesting power state %s -> %s", from, to))
	Expect(vmoperator.PatchVirtualMachine(e.ctx, e.client, e.ns, vmName,
		func(vm *vmopv1.VirtualMachine) error {
			vm.Spec.PowerState = to
			return nil
		})).To(Succeed(), "request power state %s", to)

	lifecycle.WaitForLifecycleHookReady(e.ctx, e.config, e.client, e.ns, vmName,
		metav1.ConditionFalse,
		vmopv1.VirtualMachineLifecycleHookReadyPowerStateChangeStageReason,
		"Waiting for PowerStateChange hooks")

	Consistently(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(e.ctx, e.client, e.ns, vmName)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(vm.Status.PowerState).To(Equal(from), "power state changed while held")
	}, 20*time.Second, 3*time.Second).WithContext(e.ctx).Should(Succeed())

	e.executor.ReportHook(e.ctx, e.config, vmName, lifecycle.StagePowerStateChange, hook,
		lifecyclev1.HookStateSucceeded, "")

	lifecycle.WaitForLifecycleHookReady(e.ctx, e.config, e.client, e.ns, vmName,
		metav1.ConditionTrue,
		vmopv1.VirtualMachineLifecycleHookReadyPowerStateChangeStageReason, "")
	vmoperator.WaitForVirtualMachinePowerState(e.ctx, e.config, e.client, e.ns, vmName, to)
}

// waitHeldThenReport waits for the stage to block, then reports the hook
// succeeded and waits for the stage to release.
func (e *lifecycleEnv) waitHeldThenReport(vmName, hook, stage, reason string) {
	GinkgoHelper()

	By(fmt.Sprintf("Waiting for the %s stage to block", stage))
	lifecycle.WaitForLifecycleHookReady(e.ctx, e.config, e.client, e.ns, vmName,
		metav1.ConditionFalse, reason, "Waiting for "+stage+" hooks")

	e.executor.ReportHook(e.ctx, e.config, vmName, stage, hook,
		lifecyclev1.HookStateSucceeded, "")

	By(fmt.Sprintf("Waiting for the %s stage to release", stage))
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(e.ctx, e.client, e.ns, vmName)
		if apierrors.IsNotFound(err) {
			return // A released ResourceDelete removes the VM.
		}
		g.Expect(err).ToNot(HaveOccurred())

		cond := meta.FindStatusCondition(
			vm.GetConditions(), vmopv1.VirtualMachineConditionLifecycleHookReady)
		g.Expect(cond).ToNot(BeNil())

		// LifecycleHookReady is one condition for every stage. A released
		// stage either turns it True, or, when a later stage is hooked too,
		// hands it straight to that stage's reason, so True never shows for
		// the earlier one.
		g.Expect(cond.Status == metav1.ConditionTrue || cond.Reason != reason).To(BeTrue(),
			"stage %s not yet released: %s/%s", stage, cond.Status, cond.Reason)
	}, e.config.GetIntervals("default", "wait-lifecycle-stage-released")...).
		WithContext(e.ctx).Should(Succeed())
}

// expectStagesPublished waits for VM Operator's LifecycleStages to list
// exactly the four VirtualMachine stages.
func (e *lifecycleEnv) expectStagesPublished() {
	GinkgoHelper()

	Eventually(func(g Gomega) {
		stages, err := lifecycle.GetLifecycleStages(e.ctx, e.client)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(stages.Spec.Target.Group).To(Equal(lifecycle.TargetGroup))
		g.Expect(stages.Spec.Target.Kind).To(Equal(lifecycle.TargetKind))

		names := make([]string, 0, len(stages.Spec.Stages))
		for _, s := range stages.Spec.Stages {
			names = append(names, s.Name)
		}
		g.Expect(names).To(ConsistOf(lifecycle.AllStages))
	}, e.config.GetIntervals("default", "wait-vmop-restart")...).
		WithContext(e.ctx).Should(Succeed(), "timed out waiting for LifecycleStages")
}

// patchPowerState requests a power state.
func (e *lifecycleEnv) patchPowerState(vmName string, to vmopv1.VirtualMachinePowerState) {
	GinkgoHelper()

	Expect(vmoperator.PatchVirtualMachine(e.ctx, e.client, e.ns, vmName,
		func(vm *vmopv1.VirtualMachine) error {
			vm.Spec.PowerState = to
			return nil
		})).To(Succeed(), "request power state %s", to)
}

// expectPowerState asserts the VM's observed power state stays as given for a
// while.
func (e *lifecycleEnv) expectPowerState(vmName string, state vmopv1.VirtualMachinePowerState) {
	GinkgoHelper()

	Consistently(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(e.ctx, e.client, e.ns, vmName)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(vm.Status.PowerState).To(Equal(state), "power state changed")
	}, 20*time.Second, 3*time.Second).WithContext(e.ctx).Should(Succeed())
}

// holdPowerOn creates a powered-off VM, requests a power-on and waits for the
// PowerStateChange stage to hold it. The recorder sees every condition the VM
// goes through from before the request.
func (e *lifecycleEnv) holdPowerOn() (*vmopv1.VirtualMachine, *conditionRecorder) {
	GinkgoHelper()

	vm := e.createVM(vmopv1.VirtualMachinePowerStateOff)
	e.waitCreated(vm.Name)

	rec := e.recordHookReady(vm.Name)
	e.patchPowerState(vm.Name, vmopv1.VirtualMachinePowerStateOn)

	lifecycle.WaitForLifecycleHookReady(e.ctx, e.config, e.client, e.ns, vm.Name,
		metav1.ConditionFalse,
		vmopv1.VirtualMachineLifecycleHookReadyPowerStateChangeStageReason,
		"Waiting for PowerStateChange hooks")

	return vm, rec
}

// expectStageEntryRemoved waits for the stage to be gone from the VM's
// LifecycleState status and no longer paused in its spec.
func (e *lifecycleEnv) expectStageEntryRemoved(vmName, stage string) {
	GinkgoHelper()

	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(e.ctx, e.client, e.ns, vmName)
		g.Expect(err).ToNot(HaveOccurred())

		state, err := e.executor.GetLifecycleState(e.ctx, vm)
		g.Expect(err).ToNot(HaveOccurred())

		for _, s := range state.Status.Stages {
			g.Expect(s.Name).ToNot(Equal(stage), "stage %s is still in status", stage)
		}
		for _, s := range state.Spec.Stages {
			if s.Name == stage {
				g.Expect(s.WorkflowPaused).To(BeFalse(), "stage %s is still paused", stage)
			}
		}
	}, e.config.GetIntervals("default", "wait-lifecycle-stage-released")...).
		WithContext(e.ctx).Should(Succeed())
}

// newNamespaceEnv creates a temporary namespace and returns a copy of the env
// bound to it, with its own hook executor.
//
// The executor reports as kubernetes-admin: the namespace controller removes a
// ServiceAccount and its Role when the namespace is deleted, which would end a
// ServiceAccount executor's access while a delete is still held.
func (e *lifecycleEnv) newNamespaceEnv() *lifecycleEnv {
	GinkgoHelper()

	proxy, ok := e.clusterProxy.(*common.VMServiceClusterProxy)
	Expect(ok).To(BeTrue(), "cluster proxy is not a VMServiceClusterProxy")

	name := fmt.Sprintf("%s-lh-%s", e.ns, capiutil.RandomString(5))
	clID := vmservice.GetContentLibraryUUIDByName(consts.VMServiceCLName, e.wcpClient)
	vmsvcSpecs := wcp.NewVMServiceSpecDetails([]string{e.vmClassName}, []string{clID})

	By("Creating a temporary namespace " + name)
	nsCtx, err := proxy.CreateWCPNamespace(e.ctx, e.config, vmsvcSpecs, e.storageClass, name, e.artifacts)
	Expect(err).ToNot(HaveOccurred(), "create namespace %s", name)
	DeferCleanup(func() {
		if cancel := nsCtx.GetCancelNsWatches(); cancel != nil {
			cancel()
		}
		// A spec that deleted the namespace has nothing left to delete.
		_ = e.wcpClient.DeleteNamespace(name)
	})
	wcp.WaitForNamespaceReady(e.wcpClient, name)

	clusterResources := e.config.InfraConfig.ManagementClusterConfig.Resources
	ne := *e
	ne.ns = name
	ne.imageName = vmoperator.WaitForVirtualMachineImageName(
		e.ctx, &e.config.Config, e.client, name, vmservice.GetDefaultImageDisplayName(clusterResources))
	ne.executor = lifecycle.NewExecutor(e.ctx, proxy, name, e.skipCleanup)
	ne.executor.Client = ne.executor.ClusterAdmin

	return &ne
}

// recordedCondition is one LifecycleHookReady value a VM went through.
type recordedCondition struct {
	status  metav1.ConditionStatus
	reason  string
	message string
}

// conditionRecorder records every distinct LifecycleHookReady value of a VM.
// A failed hold is released and re-paused within moments, so polling can miss
// the failed message that a watch does not.
type conditionRecorder struct {
	env  *lifecycleEnv
	mu   sync.Mutex
	seen []recordedCondition
}

func (r *conditionRecorder) add(c recordedCondition) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if n := len(r.seen); n == 0 || r.seen[n-1] != c {
		r.seen = append(r.seen, c)
	}
}

func (r *conditionRecorder) snapshot() []recordedCondition {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]recordedCondition(nil), r.seen...)
}

// expect waits until a recorded condition satisfies match.
func (r *conditionRecorder) expect(desc string, match func(recordedCondition) bool) {
	GinkgoHelper()

	Eventually(func() bool {
		for _, c := range r.snapshot() {
			if match(c) {
				return true
			}
		}

		return false
	}, r.env.config.GetIntervals("default", "wait-lifecycle-stage-blocked")...).
		WithContext(r.env.ctx).Should(BeTrue(), func() string {
		return fmt.Sprintf("timed out waiting for the %s; saw %+v", desc, r.snapshot())
	})
}

// recordHookReady watches the VM and records its LifecycleHookReady values.
func (e *lifecycleEnv) recordHookReady(vmName string) *conditionRecorder {
	GinkgoHelper()

	proxy, ok := e.clusterProxy.(*common.VMServiceClusterProxy)
	Expect(ok).To(BeTrue(), "cluster proxy is not a VMServiceClusterProxy")

	wc, err := ctrlclient.NewWithWatch(proxy.GetRESTConfig(), ctrlclient.Options{Scheme: proxy.GetScheme()})
	Expect(err).ToNot(HaveOccurred(), "create watch client")

	w, err := wc.Watch(e.ctx, &vmopv1.VirtualMachineList{},
		ctrlclient.InNamespace(e.ns),
		ctrlclient.MatchingFields{"metadata.name": vmName})
	Expect(err).ToNot(HaveOccurred(), "watch VM %s/%s", e.ns, vmName)
	DeferCleanup(w.Stop)

	rec := &conditionRecorder{env: e}
	go func() {
		for ev := range w.ResultChan() {
			vm, ok := ev.Object.(*vmopv1.VirtualMachine)
			if !ok {
				continue
			}

			cond := meta.FindStatusCondition(
				vm.GetConditions(), vmopv1.VirtualMachineConditionLifecycleHookReady)
			if cond == nil {
				continue
			}

			rec.add(recordedCondition{
				status:  cond.Status,
				reason:  cond.Reason,
				message: cond.Message,
			})
		}
	}()

	return rec
}

// isHookFailedProceeded matches the message of a stage released after its
// hooks finished and at least one failed.
func isHookFailedProceeded(c recordedCondition) bool {
	return c.status == metav1.ConditionFalse &&
		strings.HasPrefix(c.message, "PowerStateChange hook failed") &&
		!strings.Contains(c.message, "waiting for remaining hooks")
}
