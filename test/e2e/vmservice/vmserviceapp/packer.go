// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmserviceapp

import (
	"context"
	"fmt"
	"maps"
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
	vmSSHUsername = "packer"
	vmSSHPassword = "packer"

	// packerSSHTimeout is how long Packer waits for SSH on the source VM. It
	// must cover slow testbeds, where the default 5 minutes was exceeded.
	packerSSHTimeout = "10m"

	// packerBuildTimeout bounds each packer build run. It must exceed the
	// source readiness wait (watch_source_timeout_sec), packerSSHTimeout, and
	// the publish wait, so Packer can report its own timeout error first. It
	// also keeps a hung build from consuming the suite timeout.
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
		input          SpecInput
		config         *e2eConfig.E2EConfig
		wcpClient      wcp.WorkloadManagementAPI
		k8sClient      ctrlclient.Client
		kubeconfigPath string
		vmName         string
		// imageDisplayName is the display name of the default Linux image the source VM is deployed from.
		imageDisplayName string
		// baseTemplateVars and templatePath are built once; each spec gets its own copy in packerCmdOpts.
		baseTemplateVars map[string]string
		templatePath     string
		packerCmdOpts    PackerBuildCmdOpts
	)

	// The setup that does not differ between specs runs once. Each spec gets its own source VM.
	BeforeAll(func() {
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
		clusterResources := config.InfraConfig.ManagementClusterConfig.Resources

		cancelPodWatches := framework.WatchPodLogsAndEventsInNamespaces(ctx,
			[]string{config.GetVariable("VMOPNamespace")},
			input.ClusterProxy.GetRESTConfig(), filepath.Join(input.ArtifactFolder, packerSpecName))
		DeferCleanup(cancelPodWatches)

		imageDisplayName = vmservice.GetDefaultImageDisplayName(clusterResources)
		vmiName := vmoperator.WaitForVirtualMachineImageName(ctx, &config.Config, k8sClient, input.WCPNamespaceName, imageDisplayName)

		By("Write the embedded packer template file to a temporary directory")

		templateDir, err := os.MkdirTemp("", "packer-templates-")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(os.RemoveAll, templateDir)
		templatePath, err = WriteTemplateToDir(templateDir, packerSpecTemplateName)
		Expect(err).NotTo(HaveOccurred())
		Expect(templatePath).NotTo(BeEmpty())

		gatewayIP := os.Getenv("GATEWAY_IP")
		Expect(gatewayIP).NotTo(BeEmpty(), "GATEWAY_IP environment variable is not set")

		gatewayUsername := os.Getenv("GATEWAY_VM_USERNAME")
		Expect(gatewayUsername).NotTo(BeEmpty(), "GATEWAY_VM_USERNAME environment variable is not set")

		gatewayPassword := os.Getenv("GATEWAY_VM_PASSWORD")
		Expect(gatewayPassword).NotTo(BeEmpty(), "GATEWAY_VM_PASSWORD environment variable is not set")

		// Packer dials the bastion directly, so on an isolated testbed it must go through a local forward.
		bastionHost, bastionPort, cancelBastion, err := BastionEndpoint(gatewayIP)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(cancelBastion)

		// Populate all variables to avoid unset errors in running the packer build command.
		baseTemplateVars = map[string]string{
			"keep_input_artifact":   "true",
			"kubeconfig_path":       kubeconfigPath,
			"supervisor_namespace":  input.WCPNamespaceName,
			"class_name":            clusterResources.VMClassName,
			"image_name":            vmiName,
			"storage_class":         clusterResources.StorageClassName,
			"ssh_username":          vmSSHUsername,
			"ssh_password":          vmSSHPassword,
			"ssh_bastion_host":      bastionHost,
			"ssh_bastion_port":      strconv.Itoa(bastionPort),
			"ssh_bastion_username":  gatewayUsername,
			"ssh_bastion_password":  gatewayPassword,
			"ssh_timeout":           packerSSHTimeout,
			"publish_location_name": "",
			"publish_image_name":    "",
		}
	})

	BeforeEach(func() {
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
		},
			vmoperator.DescribeResource(kubeconfigPath, "vm", input.WCPNamespaceName, vmName),
			// Packer reaches the source VM over SSH through this service's ingress IP.
			vmoperator.DescribeResource(kubeconfigPath, "virtualmachineservice", input.WCPNamespaceName, vmName),
			// The VirtualMachineService is realized as a Service and Endpoints of the same name.
			vmoperator.DescribeResource(kubeconfigPath, "service", input.WCPNamespaceName, vmName),
			vmoperator.DescribeResource(kubeconfigPath, "endpoints", input.WCPNamespaceName, vmName))

		// Copy the shared variables so a spec can change them without affecting the others.
		templateVars := maps.Clone(baseTemplateVars)
		templateVars["source_name"] = vmName
		packerCmdOpts = PackerBuildCmdOpts{
			TemplateFilePath:  templatePath,
			Timeout:           packerBuildTimeout,
			TemplateVariables: templateVars,
		}
	})

	It("Packer command to build and deploy a VM from a view only access SSO user", func() {
		// Create SSO user and associate to the namespace with view only access.
		randomSSOUserName := fmt.Sprintf("%s-%s", randomSSOUserNameBase, capiutil.RandomString(6))
		sshCommandRunner, supervisorClusterIP := testutils.GetHelpersFromKubeconfig(ctx, kubeconfigPath)
		DeferCleanup(func() { _ = sshCommandRunner.Close() })
		vCenterAdminCreds := dcli.VCenterUserCredentials{Username: testbed.AdminUsername, Password: testbed.AdminPassword}
		nonAdminUser := vcenter.NewUser(randomSSOUserName, randomSSOUserPassword).WithAdminCreds(vCenterAdminCreds).WithSSHCommandRunner(sshCommandRunner)
		kubectlPlugin := testutils.CreateUserAndLogin(nonAdminUser, supervisorClusterIP, "", "")

		// Register the cleanups right after the user is created so a later failure does not leak them.
		kubeconfigAbsPath, err := filepath.Abs(kubectlPlugin.KubeconfigPath())
		Expect(err).ToNot(HaveOccurred())
		DeferCleanup(func() {
			// Logging in writes the kubeconfig to the working directory.
			_ = os.Remove(kubeconfigAbsPath)
		})
		DeferCleanup(func() {
			if !input.SkipCleanup {
				vcenter.DeleteUserOrFail(nonAdminUser)
			}
		})

		testutils.SetUserPermissionsOnNamespace(wcpClient, nonAdminUser, wcp.ViewAccessType, input.WCPNamespaceName)

		packerCmdOpts.TemplateVariables["kubeconfig_path"] = kubeconfigAbsPath
		cmdOut, err := RunPackerBuildCmd(ctx, packerCmdOpts)
		Expect(err).To(HaveOccurred())
		Expect(string(cmdOut)).To(ContainSubstring("cannot create resource"))
	})

	It("Packer command to build and deploy a VM from VMI with valid configs and keep_input_artifact set to true", func() {
		// This spec uses a VMI; the publish spec below uses a CVMI.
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
		By("Attaching content library to cluster")

		vmserviceCLID := vmservice.GetContentLibraryUUIDByName(consts.VMServiceCLName, wcpClient)
		clusterMoID := vcenter.GetClusterMoIDFromKubeconfig(ctx, kubeconfigPath)
		err := wcpClient.AssociateContentLibrariesToCluster(clusterMoID, wcp.ClusterContentLibrarySpec{ContentLibrary: vmserviceCLID})
		Expect(err).NotTo(HaveOccurred(), "failed to attach content library %s to cluster", vmserviceCLID)
		cvmiName, err := vmoperator.WaitForClusterVirtualMachineImageName(ctx, &config.Config, k8sClient, imageDisplayName)
		Expect(err).NotTo(HaveOccurred(), "failed to get the CVMI with display name: %s", imageDisplayName)

		// We are switching to CVMI here as VMI is already verified in the above test spec.
		packerCmdOpts.TemplateVariables["image_name"] = cvmiName

		// The publish scenarios run in this single It to share the CVMI lookup and the publish content
		// library, and to avoid repeating the setup for each one.
		By("Publishing to a non-existing content library", func() {
			packerCmdOpts.TemplateVariables["publish_location_name"] = "non-existing-content-library"
			cmdOut, err := RunPackerBuildCmd(ctx, packerCmdOpts)
			Expect(err).To(HaveOccurred())
			Expect(string(cmdOut)).To(ContainSubstring("not found"), "packer build error: %s", err.Error())
		})

		// Create a new content library used for the following packer command runs.
		publishCLName := fmt.Sprintf("%s-%s-%s", packerSpecName, "content-library", capiutil.RandomString(4))
		publishCLID := vmservice.CreateLocalContentLibrary(publishCLName, wcpClient)
		// Registered before the attach cleanups below, so it runs after they detach the library.
		DeferCleanup(func() {
			// Detaching the library from the namespace is applied asynchronously, so the library can
			// still be reported as in use for a short while after the detach call returns.
			Eventually(func() error {
				return wcpClient.DeleteLocalContentLibrary(publishCLID)
			}, 20*time.Second, time.Second).Should(Succeed(), "failed to delete the publish content library, CL ID: %s", publishCLID)
		})

		By("Publishing to a non-writable content library", func() {
			detach := attachContentLibraryToNamespace(wcpClient, input.WCPNamespaceName, publishCLID, false)

			k8sContentLibraryName, err := vmservice.GetK8sContentLibraryNameByUUID(ctx, config, k8sClient, input.WCPNamespaceName, publishCLID)
			Expect(err).NotTo(HaveOccurred())

			packerCmdOpts.TemplateVariables["publish_location_name"] = k8sContentLibraryName
			cmdOut, err := RunPackerBuildCmd(ctx, packerCmdOpts)
			Expect(err).To(HaveOccurred())
			Expect(string(cmdOut)).To(ContainSubstring("not writable"), "packer build error: %s", err.Error())

			detach()
		})

		By("Publishing to a writable content library", func() {
			attachContentLibraryToNamespace(wcpClient, input.WCPNamespaceName, publishCLID, true)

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
		})
	})
}
