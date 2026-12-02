// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmserviceapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/dcli"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/testbed"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/testutils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
	"github.com/vmware-tanzu/vm-operator/test/e2e/wcpframework"
)

// Package specific constants.
const (
	ubuntuImageName = "ubuntu-2004-cloud-init-21.4-kube-v1.20.10"
	vmSSHUsername   = "packer"
	vmSSHPassword   = "packer"

	// packerBuildTimeout bounds each packer build run. It is above the
	// template's watch_source_timeout_sec so Packer can report its own
	// timeout error first, and it keeps a hung build from consuming the
	// suite timeout.
	packerBuildTimeout = 40 * time.Minute
)

// SpecInput is the input for the Packer spec.
type SpecInput struct {
	Config           *e2eConfig.E2EConfig
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	WCPClient        wcp.WorkloadManagementAPI
	ArtifactFolder   string
	SkipCleanup      bool
	WCPNamespaceName string
}

// Spec specific constants.
const (
	packerSpecName = "vmservice-app-packer"
	// Name of the embedded Packer template in the templates directory of this package.
	packerSpecTemplateName = "general-template.pkr.hcl"
	randomSSOUserNameBase  = "packer-plugin-random-user"
	randomSSOUserPassword  = "Password!23"
)

// PackerSpec registers the specs that run the Packer vsphere-supervisor builder
// against a Supervisor cluster.
func PackerSpec(ctx context.Context, inputGetter func() SpecInput) {
	var (
		input            SpecInput
		config           *e2eConfig.E2EConfig
		wcpClient        wcp.WorkloadManagementAPI
		k8sClient        ctrlclient.Client
		clusterResources *e2eConfig.Resources
		kubeconfigPath   string
		vmName           string
		vmiName          string
		gatewayIP        string
		gatewayUsername  string
		gatewayPassword  string
		templateFilePath string
		packerCmdOpts    PackerBuildCmdOpts
	)

	BeforeEach(func() {
		By("Set up infrastructure related configs")

		input = inputGetter()
		Expect(input.Config).NotTo(BeNil(), "Invalid argument. input.Config can't be nil when calling %s spec", packerSpecName)
		Expect(input.Config.InfraConfig).ToNot(BeNil(), "Invalid argument. input.E2EConfig.InfraConfig can't be nil when calling %s spec", packerSpecName)
		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)

		Expect(input.ClusterProxy).NotTo(BeNil(), "Invalid argument. input.ClusterProxy can't be nil when calling %s spec", packerSpecName)
		Expect(input.WCPClient).NotTo(BeNil(), "Invalid argument. input.WCPClient can't be nil when calling %s spec", packerSpecName)
		Expect(input.WCPNamespaceName).NotTo(BeEmpty(), "Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", packerSpecName)
		Expect(os.MkdirAll(input.ArtifactFolder, 0755)).To(Succeed(), "Invalid argument. input.ArtifactFolder can't be created for %s spec", packerSpecName)

		config = input.Config
		wcpClient = input.WCPClient
		k8sClient = input.ClusterProxy.GetClient()
		kubeconfigPath = input.ClusterProxy.GetKubeconfigPath()
		clusterResources = config.InfraConfig.ManagementClusterConfig.Resources

		cancelPodWatches := framework.WatchPodLogsAndEventsInNamespaces(ctx,
			[]string{config.GetVariable("VMOPNamespace")},
			input.ClusterProxy.GetRESTConfig(), filepath.Join(input.ArtifactFolder, packerSpecName))
		DeferCleanup(cancelPodWatches)

		vmName = fmt.Sprintf("source-%s", capiutil.RandomString(4))
		// The runs set keep_input_artifact, so Packer leaves the source objects behind. Delete them here.
		vmoperator.DeferCleanupWithDumpOnFailure(func(ctx context.Context) {
			if input.SkipCleanup {
				return
			}
			Expect(ctrlclient.IgnoreNotFound(k8sClient.Delete(ctx, &vmopv1.VirtualMachineService{
				ObjectMeta: metav1.ObjectMeta{Name: vmName, Namespace: input.WCPNamespaceName},
			}))).To(Succeed(), "failed to delete VirtualMachineService %s", vmName)
			vmoperator.DeleteVirtualMachineAndWait(ctx, config, k8sClient, input.WCPNamespaceName, vmName)
		}, vmoperator.DescribeResource(kubeconfigPath, "vm", input.WCPNamespaceName, vmName))

		vmiObjName := vmoperator.WaitForVirtualMachineImageName(ctx, &config.Config, k8sClient, input.WCPNamespaceName, ubuntuImageName)
		vmiName = vmiObjName
		By("Read the gateway VM settings used as the SSH bastion")

		gatewayIP = os.Getenv("GATEWAY_IP")
		Expect(gatewayIP).NotTo(BeEmpty(), "GATEWAY_IP environment variable is not set")

		gatewayUsername = os.Getenv("GATEWAY_VM_USERNAME")
		Expect(gatewayUsername).NotTo(BeEmpty(), "GATEWAY_VM_USERNAME environment variable is not set")

		gatewayPassword = os.Getenv("GATEWAY_VM_PASSWORD")
		Expect(gatewayPassword).NotTo(BeEmpty(), "GATEWAY_VM_PASSWORD environment variable is not set")

		By("Write the embedded packer template file to a temporary directory")

		templateDir, err := os.MkdirTemp("", "packer-templates-")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(os.RemoveAll, templateDir)
		templateFilePath, err = WriteTemplateToDir(templateDir, packerSpecTemplateName)
		Expect(err).NotTo(HaveOccurred())
		Expect(templateFilePath).NotTo(BeEmpty())
		// Populate all variables to avoid unset errors in running the packer build command.
		packerCmdOpts = PackerBuildCmdOpts{
			TemplateFilePath: templateFilePath,
			Timeout:          packerBuildTimeout,
			TemplateVariables: map[string]string{
				"keep_input_artifact":   "true",
				"kubeconfig_path":       kubeconfigPath,
				"supervisor_namespace":  input.WCPNamespaceName,
				"class_name":            clusterResources.VMClassName,
				"image_name":            vmiName,
				"source_name":           vmName,
				"storage_class":         clusterResources.StorageClassName,
				"ssh_username":          vmSSHUsername,
				"ssh_password":          vmSSHPassword,
				"ssh_bastion_host":      gatewayIP,
				"ssh_bastion_username":  gatewayUsername,
				"ssh_bastion_password":  gatewayPassword,
				"publish_location_name": "",
				"publish_image_name":    "",
			},
		}
	})

	// ensureSSHAccess makes sure Packer can SSH to the source VM through the gateway VM.
	ensureSSHAccess := func() {
		By("Ensure the gateway VM has TCP forwarding enabled to allow SSH access")
		Expect(VerifyTCPForwarding(gatewayIP, gatewayUsername, gatewayPassword)).To(Succeed())

		// Packer dials the bastion directly, so on an isolated testbed it must go through a local forward.
		host, port, cancel, err := BastionEndpoint(gatewayIP)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(cancel)
		packerCmdOpts.TemplateVariables["ssh_bastion_host"] = host
		packerCmdOpts.TemplateVariables["ssh_bastion_port"] = strconv.Itoa(port)
	}

	It("Packer command to build and deploy a VM from a view only access SSO user", func() {
		// Create SSO user and associate to the namespace with view only access.
		randomSSOUserName := fmt.Sprintf("%s-%s", randomSSOUserNameBase, capiutil.RandomString(6))
		sshCommandRunner, supervisorClusterIP := testutils.GetHelpersFromKubeconfig(ctx, kubeconfigPath)
		DeferCleanup(func() { _ = sshCommandRunner.Close() })
		vCenterAdminCreds := dcli.VCenterUserCredentials{Username: testbed.AdminUsername, Password: testbed.AdminPassword}
		nonAdminUser := vcenter.NewUser(randomSSOUserName, randomSSOUserPassword).WithAdminCreds(vCenterAdminCreds).WithSSHCommandRunner(sshCommandRunner)
		kubectlPlugin := testutils.CreateUserAndLogin(nonAdminUser, supervisorClusterIP, "", "")
		testutils.SetUserPermissionsOnNamespace(wcpClient, nonAdminUser, wcp.ViewAccessType, input.WCPNamespaceName)

		DeferCleanup(func() {
			if !input.SkipCleanup {
				vcenter.DeleteUserOrFail(nonAdminUser)
			}
		})

		// Get the SSO user's kubeconfig path and set in the packer command variables.
		kubeconfigAbsPath, err := filepath.Abs(kubectlPlugin.KubeconfigPath())
		Expect(err).ToNot(HaveOccurred())

		packerCmdOpts.TemplateVariables["kubeconfig_path"] = kubeconfigAbsPath
		cmdOut, err := RunPackerBuildCmd(ctx, packerCmdOpts)
		Expect(err).To(HaveOccurred())
		Expect(string(cmdOut)).To(ContainSubstring("cannot create resource"))
	})

	It("Packer command to build and deploy a VM from VMI with valid configs and keep_input_artifact set to true", func() {
		// This spec uses a VMI; the publish spec below uses a CVMI.
		ensureSSHAccess()
		cmdOut, err := RunPackerBuildCmd(ctx, packerCmdOpts)
		Expect(err).ToNot(HaveOccurred(), "failed to run packer build command, output: %s", string(cmdOut))
		Expect(string(cmdOut)).To(ContainSubstring("Build 'vsphere-supervisor' finished successfully"))
		// Expect the provisioners ran in the guest. The marker must not contain the SSH password,
		// which Packer masks in its output.
		Expect(string(cmdOut)).To(ContainSubstring("e2e-provisioners-ok"))
		// Expect the source VM exists after the command completes.
		sourceName := packerCmdOpts.TemplateVariables["source_name"]
		vm, err := utils.GetVirtualMachine(ctx, k8sClient, input.WCPNamespaceName, sourceName)
		Expect(err).ToNot(HaveOccurred(), "failed to get the source VM built from Packer")
		Expect(vm).ToNot(BeNil())
	})

	It("Packer command to build, deploy, and publish a VM from CVMI", func() {
		ensureSSHAccess()

		By("Attaching content library to cluster")

		vmserviceCLID := vmservice.GetContentLibraryUUIDByName(consts.VMServiceCLName, wcpClient)
		clusterMoID := vcenter.GetClusterMoIDFromKubeconfig(ctx, kubeconfigPath)
		err := wcpClient.AssociateContentLibrariesToCluster(clusterMoID, wcp.ClusterContentLibrarySpec{ContentLibrary: vmserviceCLID})
		Expect(err).NotTo(HaveOccurred(), "failed to attach content library %s to cluster", vmserviceCLID)
		cvmiName, err := vmoperator.WaitForClusterVirtualMachineImageName(ctx, &config.Config, k8sClient, ubuntuImageName)
		Expect(err).NotTo(HaveOccurred(), "failed to get the CVMI with display name: %s", ubuntuImageName)

		// We are switching to CVMI here as VMI is already verified in the above test spec.
		packerCmdOpts.TemplateVariables["image_name"] = cvmiName

		// We have multiple packer command runs in this single It to avoid setting up
		// the similar environment (ns, cl, etc.) from calling the BeforeEach every time.
		// Once we upgrade to ginkgo v2, we can consider having multiple Its with BeforeAll.
		By("Publishing to a non-existing content library", func() {
			packerCmdOpts.TemplateVariables["publish_location_name"] = "non-existing-content-library"
			cmdOut, err := RunPackerBuildCmd(ctx, packerCmdOpts)
			Expect(err).To(HaveOccurred())
			Expect(string(cmdOut)).To(ContainSubstring("not found"), "packer build error: %s", err.Error())
		})

		// Create a new content library used for the following packer command runs.
		publishCLName := fmt.Sprintf("%s-%s-%s", packerSpecName, "content-library", capiutil.RandomString(4))
		publishCLID := vmservice.CreateLocalContentLibrary(publishCLName, wcpClient)

		By("Publishing to a non-writable content library", func() {
			Expect(wcpClient.AssociateImageRegistryContentLibrariesToNamespace(input.WCPNamespaceName, wcp.ContentLibrarySpec{
				ContentLibrary: publishCLID,
				Writable:       false,
			})).To(Succeed(), "failed to attach a non-writable content library to namespace, CL ID: %s", publishCLID)

			k8sContentLibraryName, err := vmservice.GetK8sContentLibraryNameByUUID(ctx, config, k8sClient, input.WCPNamespaceName, publishCLID)
			Expect(err).NotTo(HaveOccurred())

			packerCmdOpts.TemplateVariables["publish_location_name"] = k8sContentLibraryName
			cmdOut, err := RunPackerBuildCmd(ctx, packerCmdOpts)
			Expect(err).To(HaveOccurred())
			Expect(string(cmdOut)).To(ContainSubstring("not writable"), "packer build error: %s", err.Error())

			Expect(wcpClient.DisassociateImageRegistryContentLibrariesFromNamespace(input.WCPNamespaceName, publishCLID)).To(Succeed())
		})

		By("Publishing to a writable content library", func() {
			Expect(wcpClient.AssociateImageRegistryContentLibrariesToNamespace(input.WCPNamespaceName, wcp.ContentLibrarySpec{
				ContentLibrary: publishCLID,
				Writable:       true,
			})).To(Succeed(), "failed to attach a writable content library to namespace, CL ID: %s", publishCLID)

			k8sContentLibraryName, err := vmservice.GetK8sContentLibraryNameByUUID(ctx, config, k8sClient, input.WCPNamespaceName, publishCLID)
			Expect(err).NotTo(HaveOccurred())

			packerCmdOpts.TemplateVariables["publish_location_name"] = k8sContentLibraryName
			publishImageDisplayName := fmt.Sprintf("%s-%s-%s", packerSpecName, "publish-image", capiutil.RandomString(4))
			packerCmdOpts.TemplateVariables["publish_image_name"] = publishImageDisplayName
			cmdOut, err := RunPackerBuildCmd(ctx, packerCmdOpts)
			Expect(err).NotTo(HaveOccurred(), "failed to run packer build command, output: %s", string(cmdOut))

			// Ensure the published image is available with expected display name under the namespace.
			publishedImageCRName := vmoperator.WaitForVirtualMachineImageName(ctx, &config.Config, k8sClient, input.WCPNamespaceName, publishImageDisplayName)
			Expect(publishedImageCRName).NotTo(BeEmpty(), "published VM Image resource name is empty")

			Expect(wcpClient.DisassociateImageRegistryContentLibrariesFromNamespace(input.WCPNamespaceName, publishCLID)).To(Succeed())
		})

		Expect(wcpClient.DeleteLocalContentLibrary(publishCLID)).To(Succeed(), "failed to delete the publish content library, CL ID: %s", publishCLID)
	})
}
