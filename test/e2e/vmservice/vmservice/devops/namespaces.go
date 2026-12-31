// Copyright (c) 2023 Broadcom. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package devops

import (
	"context"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/dcli"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/kubectl"
	libssh "github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/ssh"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/testbed"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/testutils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
	"github.com/vmware-tanzu/vm-operator/test/e2e/wcpframework"
)

type DevOpsSpecInput struct {
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	Config           *e2eConfig.E2EConfig
	WCPClient        wcp.WorkloadManagementAPI
	WCPNamespaceName string
	LinuxVMName      string
}

const (
	devopsSpecName        = "devops-namespaces"
	randomSSOUserNameBase = "devops-sso-user"
	randomSSOUserPassword = "Password!23"
)

func DevOpsSpec(ctx context.Context, inputGetter func() DevOpsSpecInput) {
	var (
		input               DevOpsSpecInput
		wcpClient           wcp.WorkloadManagementAPI
		kubeconfigPath      string
		namespace           string
		sshCommandRunner    libssh.SSHCommandRunner
		supervisorClusterIP string
		vCenterAdminCreds   dcli.VCenterUserCredentials
		user                *vcenter.User
		userKubeconfigPath  string
	)

	BeforeEach(func() {
		By("Set up infrastructure related configs")

		input = inputGetter()
		Expect(input.Config).NotTo(BeNil(), "Invalid argument. input.Config can't be nil when calling %s spec", devopsSpecName)
		Expect(input.Config.InfraConfig).ToNot(BeNil(), "Invalid argument. input.E2EConfig.InfraConfig can't be nil when calling %s spec", devopsSpecName)

		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)
		Expect(input.ClusterProxy).NotTo(BeNil(), "Invalid argument. input.ClusterProxy can't be nil when calling %s spec", devopsSpecName)
		Expect(input.WCPClient).NotTo(BeNil(), "Invalid argument. input.WCPClient can't be nil when calling %s spec", devopsSpecName)
		Expect(input.WCPNamespaceName).ToNot(BeEmpty(), "Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", devopsSpecName)
		Expect(input.LinuxVMName).ToNot(BeEmpty(), "Invalid argument. input.LinuxVMName can't be empty when calling %s spec", devopsSpecName)
		wcpClient = input.WCPClient
		namespace = input.WCPNamespaceName
		kubeconfigPath = input.ClusterProxy.GetKubeconfigPath()
		vCenterAdminCreds = dcli.VCenterUserCredentials{Username: testbed.AdminUsername, Password: testbed.AdminPassword}
		// Create SSO user
		randomSSOUserName := fmt.Sprintf("%s-%s", randomSSOUserNameBase, capiutil.RandomString(6))
		sshCommandRunner, supervisorClusterIP = testutils.GetHelpersFromKubeconfig(ctx, kubeconfigPath)
		DeferCleanup(func() { _ = sshCommandRunner.Close() })
		user = vcenter.NewUser(randomSSOUserName, randomSSOUserPassword).WithAdminCreds(vCenterAdminCreds).WithSSHCommandRunner(sshCommandRunner)
		kubectlPlugin := testutils.CreateUserAndLogin(user, supervisorClusterIP, "", "")
		userKubeconfigPath = kubectlPlugin.KubeconfigPath()
	})

	Context("When Devops have view permission to namespace", func() {
		BeforeEach(func() {
			// Grant SSO user with view only access to the supervisor namespace.
			testutils.SetUserPermissionsOnNamespace(wcpClient, user, wcp.ViewAccessType, namespace)
		})

		AfterEach(func() {
			// Remove the user's permissions on the namespace.
			err := wcpClient.RemoveNamespacePermissions(wcp.Principal{Type: wcp.UserSubjectType, Name: user.Credentials.Username, Domain: "vsphere.local"}, namespace)
			Expect(err).NotTo(HaveOccurred())
			// Delete the SSO user.
			vcenter.DeleteUserOrFail(user)
		})

		It("Should have correct view permission", Label("smoke"), func() {
			By("able to get resources within assigned namespace")
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "get", "virtualmachineclass", "-n", namespace)
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "get", "clustervirtualmachineimage")
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "get", "virtualmachineimage", "-n", namespace)
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "get", "virtualmachine", "-n", namespace)
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "get", "virtualmachineservices", "-n", namespace)
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "get", "virtualmachinepublishrequests", "-n", namespace)
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "get", "webconsolerequests", "-n", namespace)

			By("not able to get resources outside assigned namespace")
			kubectl.AssertKubectlUserCannot(ctx, userKubeconfigPath, "get", "virtualmachineclass", "-A")
			kubectl.AssertKubectlUserCannot(ctx, userKubeconfigPath, "get", "virtualmachineimage", "-A")
			kubectl.AssertKubectlUserCannot(ctx, userKubeconfigPath, "get", "virtualmachine", "-A")
			kubectl.AssertKubectlUserCannot(ctx, userKubeconfigPath, "get", "virtualmachineservices", "-A")
			kubectl.AssertKubectlUserCannot(ctx, userKubeconfigPath, "get", "virtualmachinepublishrequests", "-A")
			kubectl.AssertKubectlUserCannot(ctx, userKubeconfigPath, "get", "webconsolerequests", "-A")
		})
	})

	Context("When Devops have edit permission to namespace", func() {
		BeforeEach(func() {
			// Grant SSO user with edit access to the supervisor namespace.
			testutils.SetUserPermissionsOnNamespace(wcpClient, user, wcp.EditAccessType, namespace)
		})

		AfterEach(func() {
			// Remove the user's permissions on the namespace.
			err := wcpClient.RemoveNamespacePermissions(wcp.Principal{Type: wcp.UserSubjectType, Name: user.Credentials.Username, Domain: "vsphere.local"}, namespace)
			Expect(err).NotTo(HaveOccurred())
			// Delete the SSO user.
			vcenter.DeleteUserOrFail(user)
		})

		It("Should have correct edit permission ", func() {
			By("able to create within assigned namespace")
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "create", "virtualmachine", "-n", namespace)
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "create", "virtualmachineservices", "-n", namespace)
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "create", "virtualmachinepublishrequests", "-n", namespace)
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "create", "webconsolerequests", "-n", namespace)

			By("not able to create outside assigned namespace")
			kubectl.AssertKubectlUserCannot(ctx, userKubeconfigPath, "create", "virtualmachine", "-A")
			kubectl.AssertKubectlUserCannot(ctx, userKubeconfigPath, "create", "virtualmachineservices", "-A")
			kubectl.AssertKubectlUserCannot(ctx, userKubeconfigPath, "create", "virtualmachinepublishrequests", "-A")
			kubectl.AssertKubectlUserCannot(ctx, userKubeconfigPath, "create", "webconsolerequests", "-A")
		})

		It("Should let only a privileged account set the backup version annotation of a VM", Label("experimental"), func() {
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "create", "virtualmachine", "-n", namespace)
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "patch", "virtualmachine", "-n", namespace)

			adminProxy, err := input.ClusterProxy.(*common.VMServiceClusterProxy).NewAdminClusterProxy(ctx)
			Expect(err).ToNot(HaveOccurred(), "failed to create the admin cluster proxy")
			DeferCleanup(adminProxy.Dispose)
			adminClient, err := adminProxy.GetAdminClient()
			Expect(err).ToNot(HaveOccurred(), "failed to get the admin client")

			vm, err := utils.GetVirtualMachine(ctx, adminClient, namespace, input.LinuxVMName)
			Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine %s", input.LinuxVMName)
			newVersion := vm.Annotations[vmopv1.VirtualMachineBackupVersionAnnotation] + "1"
			changedVM := vm.DeepCopy()
			metav1.SetMetaDataAnnotation(&changedVM.ObjectMeta, vmopv1.VirtualMachineBackupVersionAnnotation, newVersion)
			newVM := &vmopv1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Namespace:   namespace,
					Name:        fmt.Sprintf("backup-version-%s", capiutil.RandomString(4)),
					Annotations: map[string]string{vmopv1.VirtualMachineBackupVersionAnnotation: newVersion},
				},
				Spec: vmopv1.VirtualMachineSpec{
					ClassName:    vm.Spec.ClassName,
					ImageName:    vm.Spec.ImageName,
					StorageClass: vm.Spec.StorageClass,
					PowerState:   vmopv1.VirtualMachinePowerStateOff,
				},
			}
			refusal := field.Forbidden(field.NewPath("metadata", "annotations").Key(vmopv1.VirtualMachineBackupVersionAnnotation),
				"modifying this annotation is not allowed for non-admin users").Error()

			// Every write is a server-side dry run: the VM webhooks declare
			// sideEffects None, so they still run, the shared VM keeps the backup
			// version that VM Operator compares with its backups, and no VM is
			// created.
			devopsClient := framework.NewClusterProxy("devops-user", userKubeconfigPath, input.ClusterProxy.GetScheme()).GetClient()

			By("A DevOps user's create with the annotation is refused")
			Expect(devopsClient.Create(ctx, newVM.DeepCopy(), ctrlclient.DryRunAll)).To(MatchError(ContainSubstring(refusal)),
				"the webhook must refuse the DevOps user's create with a backup version")

			By("A DevOps user's write of the backup version on an update is refused")
			Expect(devopsClient.Patch(ctx, changedVM.DeepCopy(), ctrlclient.MergeFrom(vm), ctrlclient.DryRunAll)).To(MatchError(ContainSubstring(refusal)),
				"the webhook must refuse the DevOps user's write of the backup version")

			By("A privileged account's same create is admitted")
			Expect(adminClient.Create(ctx, newVM, ctrlclient.DryRunAll)).To(Succeed(),
				"failed to create a VM with a backup version as a privileged account in a dry run")

			By("A privileged account's same write is admitted")
			Expect(adminClient.Patch(ctx, changedVM, ctrlclient.MergeFrom(vm), ctrlclient.DryRunAll)).To(Succeed(),
				"failed to write the backup version as a privileged account in a dry run")
			Expect(changedVM.Annotations).To(HaveKeyWithValue(vmopv1.VirtualMachineBackupVersionAnnotation, newVersion),
				"the dry run must return the written backup version")
		})

		It("Should not be able to create a VM with a create marker that has an empty value", Label("experimental"), func() {
			kubectl.AssertKubectlUserCan(ctx, userKubeconfigPath, "create", "virtualmachine", "-n", namespace)

			resources := input.Config.InfraConfig.ManagementClusterConfig.Resources
			unmarkedVM := &vmopv1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: namespace,
					Name:      fmt.Sprintf("devops-marker-%s", capiutil.RandomString(4)),
				},
				Spec: vmopv1.VirtualMachineSpec{
					ClassName:    resources.VMClassName,
					ImageName:    vmoperator.WaitForVirtualMachineImageName(ctx, &input.Config.Config, input.ClusterProxy.GetClient(), namespace, vmservice.GetDefaultImageDisplayName(resources)),
					StorageClass: resources.StorageClassName,
					PowerState:   vmopv1.VirtualMachinePowerStateOff,
				},
			}
			markedVM := unmarkedVM.DeepCopy()
			markedVM.Annotations = map[string]string{vmopv1.RestoredVMAnnotation: ""}
			devopsClient := framework.NewClusterProxy("devops-user", userKubeconfigPath, input.ClusterProxy.GetScheme()).GetClient()

			// The VM webhooks declare sideEffects None, so a server-side dry run
			// exercises them without creating a VM.
			By("A DevOps user's create without a marker is admitted")
			Expect(devopsClient.Create(ctx, unmarkedVM, ctrlclient.DryRunAll)).To(Succeed(), "failed to create a VirtualMachine in a dry run")

			By("A DevOps user's create with a restored VM annotation that has an empty value is refused")
			Expect(devopsClient.Create(ctx, markedVM, ctrlclient.DryRunAll)).To(MatchError(ContainSubstring(
				field.Forbidden(field.NewPath("metadata", "annotations").Key(vmopv1.RestoredVMAnnotation),
					"modifying this annotation is not allowed for non-admin users").Error())),
				"the webhook must refuse the DevOps user's create with an empty restored VM annotation")
		})
	})
}
