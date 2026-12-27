// Copyright (c) 2023-2025 Broadcom. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vapi/tags"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/clientcmd"
	e2eframework "k8s.io/kubernetes/test/e2e/framework"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	imgregv1a2 "github.com/vmware-tanzu/vm-operator/external/image-registry-operator/api/v1alpha2"
	"github.com/vmware-tanzu/vm-operator/pkg/config/capabilities"

	vmopv1a2 "github.com/vmware-tanzu/vm-operator/api/v1alpha2"
	vmopv1a2common "github.com/vmware-tanzu/vm-operator/api/v1alpha2/common"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/testbed"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/manifestbuilders"
	"github.com/vmware-tanzu/vm-operator/test/e2e/testutils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
	"github.com/vmware-tanzu/vm-operator/test/e2e/wcpframework"
)

const (
	vmPubSpecName             = "vm-publish"
	vmPubTargetItemNamePrefix = "vm-publish-request-target-item-name"
)

type VMPublishRequestSpecInput struct {
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	Config           *e2eConfig.E2EConfig
	WCPClient        wcp.WorkloadManagementAPI
	ArtifactFolder   string
	SkipCleanup      bool
	LinuxVMName      string
	WCPNamespaceName string
}

func VMPublishRequestSpec(ctx context.Context, inputGetter func() VMPublishRequestSpecInput) {
	Context("VirtualMachinePublishRequest", Ordered, func() {
		var (
			input            VMPublishRequestSpecInput
			wcpClient        wcp.WorkloadManagementAPI
			config           *e2eConfig.E2EConfig
			clusterProxy     framework.ClusterProxyInterface
			svClusterClient  ctrlclient.Client
			clusterResources *e2eConfig.Resources
			vimClient        *vim25.Client

			targetContentLibraryName string
			vmPublishRequestName     string
			targetItemName           string
		)

		BeforeAll(func() {
			input = inputGetter()
			Expect(input.Config).ToNot(BeNil(), "Invalid argument. input.E2EConfig can't be nil when calling %s spec", vmPubSpecName)
			Expect(input.Config.InfraConfig).ToNot(BeNil(), "Invalid argument. input.E2EConfig.InfraConfig can't be nil when calling %s spec", vmPubSpecName)
			skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)

			Expect(input.ClusterProxy).ToNot(BeNil(), "Invalid argument. input.SVClusterProxy can't be nil when calling %s spec", vmPubSpecName)
			Expect(input.WCPNamespaceName).ToNot(BeEmpty(), "Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", vmPubSpecName)
			Expect(input.LinuxVMName).ToNot(BeEmpty(), "Invalid argument. input.LinuxVMName can't be empty when calling %s spec", vmPubSpecName)
			Expect(os.MkdirAll(input.ArtifactFolder, 0755)).To(Succeed(), "Invalid argument. input.ArtifactFolder can't be created for %s spec", vmPubSpecName)

			wcpClient = input.WCPClient
			config = input.Config
			clusterProxy = input.ClusterProxy
			svClusterConfig := config.InfraConfig.ManagementClusterConfig
			clusterResources = svClusterConfig.Resources

			// Skip testing if WCP_VM_Image_Registry FSS is not enabled.
			svClusterClient = clusterProxy.GetClient()

			cancelPodWatches := framework.WatchPodLogsAndEventsInNamespaces(ctx, []string{config.GetVariable("VMOPNamespace")}, input.ClusterProxy.GetRESTConfig(), filepath.Join(input.ArtifactFolder, vmPubSpecName))
			DeferCleanup(cancelPodWatches)
		})

		BeforeEach(func() {
			targetContentLibraryName = fmt.Sprintf("%s-%s-%s", vmPubSpecName, "content-library", capiutil.RandomString(4))
			vmPublishRequestName = fmt.Sprintf("%s-%s", vmPubSpecName, capiutil.RandomString(4))
			// Generate a unique target item name per spec. Items published by
			// earlier specs remain in the namespace, so a shared name would let
			// images from different specs collide on their display name.
			targetItemName = fmt.Sprintf("%s-%s", vmPubTargetItemNamePrefix, capiutil.RandomString(4))
			vmoperator.DeferCleanupWithDumpOnFailure(nil,
				vmoperator.DescribeResource(clusterProxy.GetKubeconfigPath(), "vm", input.WCPNamespaceName, input.LinuxVMName))
		})

		Context("CLS Content Library", Ordered, func() {
			var (
				targetLocationCLID           string
				tarLocationCLIsAttached      bool
				keepTargetLocationCLAttached bool
			)

			BeforeEach(func() {
				DeferCleanup(func() {
					if !keepTargetLocationCLAttached {
						// Detach the content library from the namespace if attached and not keeping it attached.
						if tarLocationCLIsAttached {
							err := wcpClient.DisassociateImageRegistryContentLibrariesFromNamespace(input.WCPNamespaceName, targetLocationCLID)
							Expect(err).ToNot(HaveOccurred(), "failed to detach content library '%s' from namespace '%s'", targetLocationCLID, input.WCPNamespaceName)
							// Wait for the namespace update to fully propagate before deleting the CL.
							// The dcli namespace update is asynchronous — vCenter marks the CL "in use"
							// until the namespace config_status returns to RUNNING.
							wcp.WaitForNamespaceReady(wcpClient, input.WCPNamespaceName)

							tarLocationCLIsAttached = false
						}

						// Delete the content library if exists and not keeping it attached to the namespace.
						if targetLocationCLID != "" {
							if err := wcpClient.DeleteLocalContentLibrary(targetLocationCLID); err != nil {
								// Log but don't fail — the CL may be temporarily in use by a parallel
								// runner (NotAllowedInCurrentState) or already deleted (NotFound).
								GinkgoWriter.Printf("Warning: failed to delete publish content library %s: %v\n", targetLocationCLID, err)
							}
							targetLocationCLID = ""
						}
					}

					vmoperator.DeleteVirtualMachinePublishRequest(ctx, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
					vmoperator.WaitForVirtualMachinePublishRequestToBeDeleted(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
				})

				if targetLocationCLID == "" {
					targetLocationCLID = vmservice.CreateLocalContentLibrary(targetContentLibraryName, wcpClient)
				}
			})

			It("should set default values for source VM name and target item", func() {
				vmPubReqBuilder := generateVMPublishRequestBuilder(input.WCPNamespaceName, vmPublishRequestName, "", "", "fake-cl")
				createVMPublishRequest(ctx, *config, clusterProxy, vmPubReqBuilder)

				Expect(vmoperator.GetVirtualMachinePublishRequestSourceName(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)).To(Equal(vmPublishRequestName))
				Expect(vmoperator.GetVirtualMachinePublishRequestTargetItemName(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)).To(Equal(vmPublishRequestName + "-image"))
			})

			It("should have expected condition when the source VM doesn't exist", func() {
				// This will attach the content library to the namespace without affecting the existing ones.
				// The deferred cleanup detaches it from the namespace.
				Expect(wcpClient.AssociateImageRegistryContentLibrariesToNamespace(input.WCPNamespaceName, wcp.ContentLibrarySpec{
					ContentLibrary: targetLocationCLID,
					Writable:       true,
				})).To(Succeed(), "failed to attach content library '%s' to namespace '%s'", targetLocationCLID, input.WCPNamespaceName)

				tarLocationCLIsAttached = true

				targetLocationK8sCLName, err := vmservice.GetK8sContentLibraryNameByUUID(ctx, config, svClusterClient, input.WCPNamespaceName, targetLocationCLID)
				Expect(err).NotTo(HaveOccurred(), "failed to get the CL that is attached to the namespace")

				vmPubReqBuilder := generateVMPublishRequestBuilder(input.WCPNamespaceName, vmPublishRequestName, "fake-vm", targetItemName, targetLocationK8sCLName)
				createVMPublishRequest(ctx, *config, clusterProxy, vmPubReqBuilder)

				vmPubCondition := metav1.Condition{
					Type:   vmopv1.VirtualMachinePublishRequestConditionSourceValid,
					Status: metav1.ConditionFalse,
					Reason: vmopv1.SourceVirtualMachineNotExistReason,
				}
				vmoperator.VerifyVirtualMachinePublishRequestCondition(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName, vmPubCondition)
			})

			It("should have expected condition when target location content library does not exist", func() {
				vmPubReqBuilder := generateVMPublishRequestBuilder(input.WCPNamespaceName, vmPublishRequestName, input.LinuxVMName, targetItemName, "non-existing-content-library")
				createVMPublishRequest(ctx, *config, clusterProxy, vmPubReqBuilder)

				vmPubCondition := metav1.Condition{
					Type:   vmopv1.VirtualMachinePublishRequestConditionTargetValid,
					Status: metav1.ConditionFalse,
					Reason: vmopv1.TargetContentLibraryNotExistReason,
				}
				vmoperator.VerifyVirtualMachinePublishRequestCondition(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName, vmPubCondition)
			})

			It("should have expected condition when target location content library exists but not writable", func() {
				// This will attach the content library to the namespace without affecting the existing ones.
				// The deferred cleanup detaches it from the namespace.
				Expect(wcpClient.AssociateImageRegistryContentLibrariesToNamespace(input.WCPNamespaceName, wcp.ContentLibrarySpec{
					ContentLibrary: targetLocationCLID,
					Writable:       false,
				})).To(Succeed(), "failed to attach content library '%s' to namespace '%s'", targetLocationCLID, input.WCPNamespaceName)

				tarLocationCLIsAttached = true

				targetLocationK8sCLName, err := vmservice.GetK8sContentLibraryNameByUUID(ctx, config, svClusterClient, input.WCPNamespaceName, targetLocationCLID)
				Expect(err).NotTo(HaveOccurred(), "failed to get the CL that is attached to the namespace")

				vmPubReqBuilder := generateVMPublishRequestBuilder(input.WCPNamespaceName, vmPublishRequestName, input.LinuxVMName, targetItemName, targetLocationK8sCLName)
				createVMPublishRequest(ctx, *config, clusterProxy, vmPubReqBuilder)

				vmPubCondition := metav1.Condition{
					Type:   vmopv1.VirtualMachinePublishRequestConditionTargetValid,
					Status: metav1.ConditionFalse,
					Reason: vmopv1.TargetContentLibraryNotWritableReason,
				}
				vmoperator.VerifyVirtualMachinePublishRequestCondition(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName, vmPubCondition)
			})

			It("should publish the VM when all conditions meet and successfully deploy from the published VM", Label("smoke"), func() {
				By("Attaching the target content library to the namespace as writable")
				Expect(wcpClient.AssociateImageRegistryContentLibrariesToNamespace(input.WCPNamespaceName, wcp.ContentLibrarySpec{
					ContentLibrary: targetLocationCLID,
					Writable:       true,
				})).To(Succeed(), "failed to attach content library '%s' to namespace '%s'", targetLocationCLID, input.WCPNamespaceName)

				tarLocationCLIsAttached = true

				targetLocationK8sCLName, err := vmservice.GetK8sContentLibraryNameByUUID(ctx, config, svClusterClient, input.WCPNamespaceName, targetLocationCLID)
				Expect(err).NotTo(HaveOccurred(), "failed to get the CL that is attached to the namespace")

				By("Publishing the VM to the target content library")
				vmPubReqBuilder := generateVMPublishRequestBuilder(input.WCPNamespaceName, vmPublishRequestName, input.LinuxVMName, targetItemName, targetLocationK8sCLName)
				createVMPublishRequest(ctx, *config, clusterProxy, vmPubReqBuilder)

				By("Waiting for the publish request to report Complete=True")
				vmPubCondition := metav1.Condition{
					Type:   vmopv1.VirtualMachinePublishRequestConditionComplete,
					Status: metav1.ConditionTrue,
				}
				vmoperator.WaitForVirtualMachinePublishRequestUploaded(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
				vmoperator.VerifyVirtualMachinePublishRequestCondition(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName, vmPubCondition)

				By("Duplicate TargetName should result in TargetItemAlreadyExistsReason condition", func() {
					By("Publishing the VM again with the same target item name to trigger duplicate detection")
					dupPublishRequestName := fmt.Sprintf("%s-dup", vmPublishRequestName)

					dupPubReqBuilder := generateVMPublishRequestBuilder(input.WCPNamespaceName, dupPublishRequestName, input.LinuxVMName, targetItemName, targetLocationK8sCLName)
					createVMPublishRequest(ctx, *config, clusterProxy, dupPubReqBuilder)

					DeferCleanup(func() {
						vmoperator.DeleteVirtualMachinePublishRequest(ctx, svClusterClient, input.WCPNamespaceName, dupPublishRequestName)
						vmoperator.WaitForVirtualMachinePublishRequestToBeDeleted(ctx, config, svClusterClient, input.WCPNamespaceName, dupPublishRequestName)
					})

					By("Verifying the second publish request reports TargetValid=False with reason TargetItemAlreadyExists")
					dupVMPubCondition := metav1.Condition{
						Type:   vmopv1.VirtualMachinePublishRequestConditionTargetValid,
						Status: metav1.ConditionFalse,
						Reason: vmopv1.TargetItemAlreadyExistsReason,
					}
					vmoperator.VerifyVirtualMachinePublishRequestCondition(ctx, config, svClusterClient, input.WCPNamespaceName, dupPublishRequestName, dupVMPubCondition)
				})

				By("Verifying the published VirtualMachineImage is available and ready")
				publishedImageCRName := vmoperator.GetVirtualMachinePublishRequestImageName(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
				expectPublishedImageType(ctx, svClusterClient, input.WCPNamespaceName, publishedImageCRName, imgregv1a2.ContentLibraryItemTypeOvf)
				vmoperator.WaitForOVFVirtualMachineImageReady(ctx, &config.Config, svClusterClient, input.WCPNamespaceName, publishedImageCRName)

				// Keep the published image attached to the namespace for the next test case.
				keepTargetLocationCLAttached = true

				By("Deploying a new VM from the published image")
				// Use the published the vmi to deploy a new VM should succeed with VM powered on and IP assigned.
				newVmName := fmt.Sprintf("%s-%s", vmPubSpecName+"-vm", capiutil.RandomString(4))
				vmoperator.CreateVirtualMachine(ctx, config, clusterProxy, buildVMWithPromotionDisabled(input.WCPNamespaceName, newVmName, publishedImageCRName, *clusterResources, nil), false)
				vmoperator.WaitForVirtualMachineCreation(ctx, config, svClusterClient, input.WCPNamespaceName, newVmName)
			})

			It("should preserve vAppConfig properties on a VM deployed from the published image", Label("extended-functional"), func() {
				By("Attaching the target content library to the namespace as writable")
				targetLocationK8sCLName := attachTargetLocationCLAsWritable(ctx, config, svClusterClient, wcpClient, input.WCPNamespaceName, targetLocationCLID, &tarLocationCLIsAttached)

				By("Creating a source VM with an explicit vAppConfig property")
				sourceImageName := vmoperator.WaitForVirtualMachineImageName(ctx, &config.Config, svClusterClient, input.WCPNamespaceName, vmservice.GetDefaultImageDisplayName(clusterResources))

				expectedVAppProperties := []vmopv1a2common.KeyValueOrSecretKeySelectorPair{
					{
						Key: "prop-1",
						Value: vmopv1a2common.ValueOrSecretKeySelector{
							Value: new("my-val-1"),
						},
					},
				}

				sourceVAppProperties := make(
					[]vmopv1common.KeyValueOrSecretKeySelectorPair,
					0,
					len(expectedVAppProperties))
				for _, p := range expectedVAppProperties {
					sourceVAppProperties = append(sourceVAppProperties, vAppProp(p.Key, *p.Value.Value))
				}

				sourceVMName := fmt.Sprintf("%s-%s", vmPubSpecName+"-vapp-src", capiutil.RandomString(4))
				sourceBootstrapSpec := &vmopv1.VirtualMachineBootstrapSpec{
					// LinuxPrep is needed here for the VM to get a valid IP address.
					LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
					VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{
						Properties: sourceVAppProperties,
					},
				}
				vmoperator.CreateVirtualMachine(ctx, config, clusterProxy, buildVMWithPromotionDisabled(input.WCPNamespaceName, sourceVMName, sourceImageName, *clusterResources, sourceBootstrapSpec), false)
				vmoperator.WaitForVirtualMachineCreation(ctx, config, svClusterClient, input.WCPNamespaceName, sourceVMName)

				By("Publishing the source VM to the target content library")
				vAppPubReqName := fmt.Sprintf("%s-vapp", vmPublishRequestName)
				vAppTargetItemName := fmt.Sprintf("%s-vapp-item", targetItemName)
				vmPubReqBuilder := generateVMPublishRequestBuilder(input.WCPNamespaceName, vAppPubReqName, sourceVMName, vAppTargetItemName, targetLocationK8sCLName)
				createVMPublishRequest(ctx, *config, clusterProxy, vmPubReqBuilder)
				DeferCleanup(func() {
					vmoperator.DeleteVirtualMachinePublishRequest(ctx, svClusterClient, input.WCPNamespaceName, vAppPubReqName)
					vmoperator.WaitForVirtualMachinePublishRequestToBeDeleted(ctx, config, svClusterClient, input.WCPNamespaceName, vAppPubReqName)
				})

				publishedImageCRName := publishRequestCompletedWithReadyImage(ctx, config, svClusterClient, input.WCPNamespaceName, vAppPubReqName)

				By("Deploying a new VM from the published image without bootstrap overrides")
				// Without bootstrap overrides, the deployed VM's vApp properties come purely
				// from the defaults captured during publish.
				deployedVMName := fmt.Sprintf("%s-%s", vmPubSpecName+"-vapp-vm", capiutil.RandomString(4))
				vmToCreate := &vmopv1a2.VirtualMachine{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: input.WCPNamespaceName,
						Name:      deployedVMName,
					},
					Spec: vmopv1a2.VirtualMachineSpec{
						ImageName:    publishedImageCRName,
						ClassName:    clusterResources.VMClassName,
						StorageClass: clusterResources.StorageClassName,
						PowerState:   vmopv1a2.VirtualMachinePowerStateOn,
					},
				}
				vmoperator.CreateVirtualMachine(ctx, config, clusterProxy, vmToCreate, false)
				vmoperator.WaitForVirtualMachineCreation(ctx, config, svClusterClient, input.WCPNamespaceName, deployedVMName)

				By("Verifying the deployed VM inherited the vAppConfig property from the published image")
				vmmoid := vmoperator.GetVirtualMachineMOID(ctx, svClusterClient, input.WCPNamespaceName, deployedVMName)
				vCenterClient := vcenter.NewVimClientFromKubeconfigWithLogout(ctx, clusterProxy.GetKubeconfigPath())
				verifyVAppConfigs(ctx, vCenterClient, vmmoid, expectedVAppProperties)
			})
		})

		Context("Inventory Content Library", Ordered, func() {
			var (
				inventoryCL    *imgregv1a2.ContentLibrary
				nonAdminClient ctrlclient.Client
			)

			BeforeAll(func() {
				skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, capabilities.CapabilityKeyInventoryContentLibrary)

				kubeConfig := clusterProxy.GetKubeconfigPath()
				svClusterClient = clusterProxy.GetClient()

				var err error

				vCenterHostname := vcenter.GetVCPNIDFromKubeconfig(ctx, kubeConfig)
				vimClient, err = vcenter.NewVimClientWithLogout(
					vCenterHostname,
					testbed.AdminUsername,
					testbed.AdminPassword,
				)
				Expect(err).NotTo(HaveOccurred())

				var user *vcenter.User
				user, nonAdminClient = setupNonAdminUserForTests(ctx, vimClient, clusterProxy)
				DeferCleanup(func() {
					By("Deleting non admin user")
					vcenter.DeleteUserOrFail(user)
				})
			})

			BeforeEach(func() {
				var inventoryFolder *object.Folder

				DeferCleanup(func() {
					if inventoryFolder != nil {
						vcenter.DeleteFolder(ctx, inventoryFolder)

						targetContentLibraryName = ""
						inventoryCL = nil
					}

					vmoperator.DeleteVirtualMachinePublishRequest(ctx, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
					vmoperator.WaitForVirtualMachinePublishRequestToBeDeleted(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
				})

				inventoryFolderName := fmt.Sprintf("%s-%s-%s", vmPubSpecName, "folder", capiutil.RandomString(4))

				By("Creating library folder")
				finder := find.NewFinder(vimClient, false)
				_, inventoryFolder = createLibraryFolder(ctx, finder, inventoryFolderName)

				if inventoryCL == nil {
					By("Creating an inventory content library", func() {
						inventoryCL = createInventoryContentLibraryCR(ctx, nonAdminClient, imgregv1a2.ResourceNamingStrategyPreferItemSourceID, input.WCPNamespaceName, targetContentLibraryName, inventoryFolder.Reference().Value, true, true)
						// Validate CL itself exists and reconciled.
						validateContentLibraryV2(ctx, nonAdminClient, inventoryCL, inventoryFolder, targetContentLibraryName, input.WCPNamespaceName, "")
					})
				}
			})

			It("should publish the VM to an inventory library, deploy from the published image, and reject a duplicate publish", Label("smoke"), func() {
				// Publish the VM to the inventory library.

				vmPubReqBuilder := generateVMPublishRequestBuilder(input.WCPNamespaceName, vmPublishRequestName, input.LinuxVMName, targetItemName, inventoryCL.Name)
				createVMPublishRequest(ctx, *config, clusterProxy, vmPubReqBuilder)

				// Publishing to an Inventory library clones the source VM as a
				// template via vSphere's CloneVM_Task, which can take far longer
				// than publishing to a Content Library (an OVF export). Wait for
				// that clone on its own generous budget before waiting on Complete,
				// which follows quickly once Uploaded=True.
				vmoperator.WaitForVirtualMachinePublishRequestUploaded(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
				vmoperator.VerifyVirtualMachinePublishRequestCondition(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName, metav1.Condition{
					Type:   vmopv1.VirtualMachinePublishRequestConditionComplete,
					Status: metav1.ConditionTrue,
				})

				// Resolve the image realized from the inventory item and ensure it
				// is VM-backed, so the deploy below exercises the VM-backed
				// fast-deploy path rather than an OVF image that shares the
				// target item name.
				publishedImageCRName := vmoperator.GetVirtualMachinePublishRequestImageName(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
				expectPublishedImageType(ctx, svClusterClient, input.WCPNamespaceName, publishedImageCRName, imgregv1a2.ContentLibraryItemTypeVM)
				vmoperator.WaitForVirtualMachineImageStatusDisks(ctx, &config.Config, svClusterClient, input.WCPNamespaceName, publishedImageCRName)

				// Deploy a new VM from the published image and verify it powers on with an IP.
				newVmName := fmt.Sprintf("%s-%s", vmPubSpecName+"-vm", capiutil.RandomString(4))
				vmoperator.CreateVirtualMachine(ctx, config, clusterProxy, buildVMWithPromotionDisabled(input.WCPNamespaceName, newVmName, publishedImageCRName, *clusterResources, nil), false)
				// Wait for the image cache on its own generous budget before
				// waiting on the rest of VM creation, rather than sharing one
				// 5-minute window across both: caching the just-published
				// item onto a datastore can take several minutes, and
				// placement recommending a different datastore mid-flight
				// forces a second, equally slow cache copy.
				vmoperator.WaitForVirtualMachineToExist(ctx, config, svClusterClient, input.WCPNamespaceName, newVmName)
				vmoperator.WaitForVirtualMachineImageCacheReady(ctx, config, svClusterClient, input.WCPNamespaceName, newVmName)
				vmoperator.WaitForVirtualMachineConditionCreated(ctx, config, svClusterClient, input.WCPNamespaceName, newVmName)
				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, input.WCPNamespaceName, newVmName, vmopv1.VirtualMachinePowerStateOn)
				vmoperator.WaitForVirtualMachineIP(ctx, config, svClusterClient, input.WCPNamespaceName, newVmName)

				// Clean up the first publish request; the published item remains in the inventory library.
				vmoperator.DeleteVirtualMachinePublishRequest(ctx, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
				vmoperator.WaitForVirtualMachinePublishRequestToBeDeleted(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)

				// Publishing again to the same target item name must fail with TargetItemAlreadyExists.
				// Register cleanup for the duplicate publish request.
				dupPublishRequestName := fmt.Sprintf("%s-%s", vmPubSpecName, capiutil.RandomString(4))

				dupPubReqBuilder := generateVMPublishRequestBuilder(input.WCPNamespaceName, dupPublishRequestName, input.LinuxVMName, targetItemName, inventoryCL.Name)
				createVMPublishRequest(ctx, *config, clusterProxy, dupPubReqBuilder)

				DeferCleanup(func() {
					vmoperator.DeleteVirtualMachinePublishRequest(ctx, svClusterClient, input.WCPNamespaceName, dupPublishRequestName)
					vmoperator.WaitForVirtualMachinePublishRequestToBeDeleted(ctx, config, svClusterClient, input.WCPNamespaceName, dupPublishRequestName)
				})
				vmoperator.VerifyVirtualMachinePublishRequestCondition(ctx, config, svClusterClient, input.WCPNamespaceName, dupPublishRequestName, metav1.Condition{
					Type:   vmopv1.VirtualMachinePublishRequestConditionTargetValid,
					Status: metav1.ConditionFalse,
					Reason: vmopv1.TargetItemAlreadyExistsReason,
				})
			})

			// Regression test for placement being pinned to the source disk. The placement ConfigSpec for a
			// VM-backed image used to carry the file name of the source VM's
			// disk. DRS treats a file name as an existing disk that must stay
			// on its datastore, so placement failed when the VM's storage
			// policy was not compatible with that datastore. The published
			// VM, and so the source disk, lives on a shared datastore. Deploy
			// with a policy compatible only with a host-local datastore to
			// ensure placement is not pinned to the source disk's datastore.
			It("should deploy from the published image using a storage policy that only matches a host-local datastore", Label("core-functional"), func() {
				By("Finding a host-local datastore in a cluster the namespace can place VMs on")
				workloadDomainIsolation := utils.IsFssEnabled(ctx, svClusterClient,
					config.GetVariable("VMOPNamespace"),
					config.GetVariable("VMOPDeploymentName"),
					config.GetVariable("VMOPManagerCommand"),
					config.GetVariable("EnvWorkloadIsolation"))
				clusterMoIDs, err := utils.GetNamespaceCandidateClusterMoIDs(
					ctx, svClusterClient, vimClient, input.WCPNamespaceName, workloadDomainIsolation)
				Expect(err).ToNot(HaveOccurred(), "failed to get the namespace's candidate clusters")
				e2eframework.Logf("Namespace %s candidate clusters: %v", input.WCPNamespaceName, clusterMoIDs)

				localDS, err := vcenter.FindHostLocalDatastore(ctx, vimClient, clusterMoIDs)
				Expect(err).ToNot(HaveOccurred(), "failed to look for a host-local datastore")
				if localDS == nil {
					Skip(fmt.Sprintf("no host-local datastore is available in the namespace's clusters %v", clusterMoIDs))
				}
				e2eframework.Logf("Using host-local datastore %s (%s)", localDS.Name, localDS.Reference().Value)

				suffix := capiutil.RandomString(4)
				categoryName := fmt.Sprintf("vmsvc-e2e-local-ds-cat-%s", suffix)
				tagName := fmt.Sprintf("vmsvc-e2e-local-ds-tag-%s", suffix)
				policyName := fmt.Sprintf("vmsvc-e2e-local-ds-%s", suffix)

				By("Tagging only the host-local datastore")
				restClient, err := vcenter.NewRestClient(ctx, vimClient, testbed.AdminUsername, testbed.AdminPassword)
				Expect(err).ToNot(HaveOccurred(), "failed to create rest client")
				tagManager := tags.NewManager(restClient)

				categoryID, err := tagManager.CreateCategory(ctx, &tags.Category{
					Name:            categoryName,
					Cardinality:     "MULTIPLE",
					AssociableTypes: []string{"Datastore"},
				})
				Expect(err).ToNot(HaveOccurred(), "failed to create tag category")
				DeferCleanup(func() {
					Expect(tagManager.DeleteCategory(ctx, &tags.Category{ID: categoryID})).To(Succeed(), "failed to delete tag category")
				})

				tagID, err := tagManager.CreateTag(ctx, &tags.Tag{Name: tagName, CategoryID: categoryID})
				Expect(err).ToNot(HaveOccurred(), "failed to create tag")
				DeferCleanup(func() {
					// Deleting the tag also detaches it from the datastore.
					Expect(tagManager.DeleteTag(ctx, &tags.Tag{ID: tagID})).To(Succeed(), "failed to delete tag")
				})

				Expect(tagManager.AttachTag(ctx, tagID, localDS.Reference())).To(Succeed(), "failed to attach tag to the host-local datastore")

				By("Creating a storage policy that only matches the tagged datastore")
				policyID, err := vcenter.GetOrCreateTagStoragePolicy(ctx, vimClient, policyName, categoryName, tagName)
				Expect(err).ToNot(HaveOccurred(), "failed to create storage policy")
				Expect(policyID).ToNot(BeEmpty())
				DeferCleanup(func() {
					Expect(vcenter.DeleteStoragePolicy(ctx, vimClient, policyID)).To(Succeed(), "failed to delete storage policy")
				})

				By("Adding the storage policy to the namespace")
				Expect(utils.EnsureStoragePolicyInNamespace(
					ctx, wcpClient, svClusterClient, *config,
					input.WCPNamespaceName, policyID, policyName,
				)).To(Succeed(), "failed to add storage policy to namespace")
				DeferCleanup(func() {
					Expect(utils.RemoveStoragePolicyFromNamespace(
						wcpClient, input.WCPNamespaceName, policyID,
					)).To(Succeed(), "failed to remove storage policy from namespace")
				})

				By("Publishing the VM to the inventory library")
				vmPubReqBuilder := generateVMPublishRequestBuilder(input.WCPNamespaceName, vmPublishRequestName, input.LinuxVMName, targetItemName, inventoryCL.Name)
				createVMPublishRequest(ctx, *config, clusterProxy, vmPubReqBuilder)
				vmoperator.WaitForVirtualMachinePublishRequestUploaded(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
				vmoperator.VerifyVirtualMachinePublishRequestCondition(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName, metav1.Condition{
					Type:   vmopv1.VirtualMachinePublishRequestConditionComplete,
					Status: metav1.ConditionTrue,
				})

				publishedImageCRName := vmoperator.GetVirtualMachinePublishRequestImageName(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
				expectPublishedImageType(ctx, svClusterClient, input.WCPNamespaceName, publishedImageCRName, imgregv1a2.ContentLibraryItemTypeVM)
				vmoperator.WaitForVirtualMachineImageStatusDisks(ctx, &config.Config, svClusterClient, input.WCPNamespaceName, publishedImageCRName)

				By("Deploying from the published image with the host-local storage policy")
				newVmName := fmt.Sprintf("%s-%s", vmPubSpecName+"-local-ds-vm", capiutil.RandomString(4))
				vm := buildVMWithPromotionDisabled(input.WCPNamespaceName, newVmName, publishedImageCRName, *clusterResources, nil)
				vm.Spec.StorageClass = policyName
				vmoperator.CreateVirtualMachine(ctx, config, clusterProxy, vm, false)
				// The VM must be deleted before the policy is removed from
				// the namespace, and cleanups run in reverse order.
				DeferCleanup(func() {
					vmoperator.DeleteVirtualMachineAndWait(ctx, config, svClusterClient, input.WCPNamespaceName, newVmName)
				})

				vmoperator.WaitForVirtualMachineToExist(ctx, config, svClusterClient, input.WCPNamespaceName, newVmName)
				vmoperator.WaitForVirtualMachineImageCacheReady(ctx, config, svClusterClient, input.WCPNamespaceName, newVmName)
				vmoperator.WaitForVirtualMachineConditionCreated(ctx, config, svClusterClient, input.WCPNamespaceName, newVmName)
				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, input.WCPNamespaceName, newVmName, vmopv1.VirtualMachinePowerStateOn)

				By("Verifying the VM was placed on the host-local datastore")
				moID := vmoperator.WaitForVirtualMachineMOID(ctx, config, svClusterClient, input.WCPNamespaceName, newVmName)
				var moVM mo.VirtualMachine
				Expect(property.DefaultCollector(vimClient).RetrieveOne(
					ctx,
					vimtypes.ManagedObjectReference{Type: "VirtualMachine", Value: moID},
					[]string{"datastore"},
					&moVM,
				)).To(Succeed(), "failed to retrieve the VM's datastores")
				Expect(moVM.Datastore).To(ConsistOf(localDS.Reference()))
			})
		})

		// This context creates its own Inventory-type ContentLibrary with the admin
		// client instead of reusing the "Inventory Content Library" context's setup.
		// The requestedCapacity computation only reads the VM's layout as admin, so it
		// doesn't need that context's non-admin user and SSO (kubectl-vsphere) login.
		Context("Requested Capacity Estimation", Ordered, func() {
			var (
				inventoryFolder *object.Folder
				inventoryCL     *imgregv1a2.ContentLibrary
			)

			BeforeAll(func() {
				skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, capabilities.CapabilityKeyInventoryContentLibrary)

				kubeConfig := clusterProxy.GetKubeconfigPath()
				svClusterClient = clusterProxy.GetClient()

				var err error

				vCenterHostname := vcenter.GetVCPNIDFromKubeconfig(ctx, kubeConfig)
				vimClient, err = vcenter.NewVimClientWithLogout(
					vCenterHostname,
					testbed.AdminUsername,
					testbed.AdminPassword,
				)
				Expect(err).NotTo(HaveOccurred())

				By("Creating library folder")
				inventoryFolderName := fmt.Sprintf("%s-%s-%s", vmPubSpecName, "quota-folder", capiutil.RandomString(4))
				finder := find.NewFinder(vimClient, false)
				_, inventoryFolder = createLibraryFolder(ctx, finder, inventoryFolderName)

				By("Creating an inventory content library", func() {
					inventoryCLName := fmt.Sprintf("%s-%s-%s", vmPubSpecName, "quota-cl", capiutil.RandomString(4))
					inventoryCL = createInventoryContentLibraryCR(ctx, svClusterClient, imgregv1a2.ResourceNamingStrategyPreferItemSourceID, input.WCPNamespaceName, inventoryCLName, inventoryFolder.Reference().Value, true, true)
					// Validate CL itself exists and reconciled.
					validateContentLibraryV2(ctx, svClusterClient, inventoryCL, inventoryFolder, inventoryCLName, input.WCPNamespaceName, "")
				})
			})

			AfterAll(func() {
				if inventoryFolder != nil {
					vcenter.DeleteFolder(ctx, inventoryFolder)
					inventoryFolder = nil
					inventoryCL = nil
				}
			})

			It("should compute the requestedCapacity annotation from the VM's actual used storage, not its provisioned disk size", Label("extended-functional"), func() {
				// Labeling the target ContentLibrary opts the publish request into the async
				// storage-quota check, normally driven by an external VCFA component. This lets
				// us exercise the controller's capacity estimation (see checkContentLibraryQuota)
				// without that dependency. Since the component isn't present to clear the check,
				// the request never reaches Complete — so we only assert on the annotation.
				By("Labeling the content library to opt into the async storage-quota check")
				Eventually(func(g Gomega) {
					var cl imgregv1a2.ContentLibrary
					g.Expect(svClusterClient.Get(ctx, ctrlclient.ObjectKey{Namespace: input.WCPNamespaceName, Name: inventoryCL.Name}, &cl)).To(Succeed())

					if cl.Labels == nil {
						cl.Labels = map[string]string{}
					}
					cl.Labels[pkgconst.AsyncQuotaPerformCheckAnnotationKey] = "true"

					g.Expect(svClusterClient.Update(ctx, &cl)).To(Succeed())
				}).Should(Succeed(), "failed to label content library %q for async quota validation", inventoryCL.Name)

				By("Issuing a publish request against the inventory content library")

				vmPubReqBuilder := generateVMPublishRequestBuilder(input.WCPNamespaceName, vmPublishRequestName, input.LinuxVMName, targetItemName, inventoryCL.Name)
				createVMPublishRequest(ctx, *config, clusterProxy, vmPubReqBuilder)

				DeferCleanup(func() {
					vmoperator.DeleteVirtualMachinePublishRequest(ctx, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
					vmoperator.WaitForVirtualMachinePublishRequestToBeDeleted(ctx, config, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
				})

				By("Computing the VM's actual used storage from vCenter's file layout")
				// Mirror the controller's own calculation (see checkContentLibraryQuota)
				// so the expected requestedCapacity is built the same way the controller does.
				vmmoid := vmoperator.WaitForVirtualMachineMOID(ctx, config, svClusterClient, input.WCPNamespaceName, input.LinuxVMName)
				vmMoRef := vimtypes.ManagedObjectReference{
					Type:  string(vimtypes.ManagedObjectTypeVirtualMachine),
					Value: vmmoid,
				}

				var vmMO mo.VirtualMachine
				propCollector := property.DefaultCollector(vimClient)
				Expect(propCollector.RetrieveOne(ctx, vmMoRef, []string{"layoutEx", "config.hardware"}, &vmMO)).To(Succeed(), "failed to retrieve VM layout and hardware from vCenter")
				Expect(vmMO.LayoutEx).ToNot(BeNil(), "VM should have a layoutEx")
				Expect(vmMO.Config).ToNot(BeNil(), "VM should have a config")

				var actualUsedBytes int64
				for _, f := range vmMO.LayoutEx.File {
					switch vimtypes.VirtualMachineFileLayoutExFileType(f.Type) {
					case vimtypes.VirtualMachineFileLayoutExFileTypeConfig,
						vimtypes.VirtualMachineFileLayoutExFileTypeNvram,
						vimtypes.VirtualMachineFileLayoutExFileTypeDiskDescriptor,
						vimtypes.VirtualMachineFileLayoutExFileTypeDiskExtent:
						actualUsedBytes += f.Size
					default:
						// Other file types do not count toward the used bytes.
					}
				}
				requestedCapacity := resource.NewQuantity(actualUsedBytes, resource.BinarySI)

				// Provisioned disk capacity is only computed for visibility in the failure
				// message below — it is not itself asserted on.
				var provisionedBytes int64
				for _, device := range vmMO.Config.Hardware.Device {
					if disk, ok := device.(*vimtypes.VirtualDisk); ok {
						provisionedBytes += disk.CapacityInBytes
					}
				}
				Expect(provisionedBytes).To(BeNumerically(">", 0), "expected the source VM to report a non-zero provisioned disk capacity")
				GinkgoWriter.Printf("expected requestedCapacity: %s, provisioned disk capacity: %d bytes\n", requestedCapacity.String(), provisionedBytes)

				By("Verifying the requestedCapacity annotation equals the VM's actual used storage")
				Eventually(func(g Gomega) {
					vmPub, err := utils.GetVirtualMachinePublishRequest(ctx, svClusterClient, input.WCPNamespaceName, vmPublishRequestName)
					g.Expect(err).NotTo(HaveOccurred())

					g.Expect(vmPub.Annotations).To(HaveKeyWithValue(
						pkgconst.AsyncQuotaCheckRequestedCapacityAnnotationKey, requestedCapacity.String()),
						"requestedCapacity annotation should equal the VM's actual used storage, not its provisioned disk capacity (%d bytes)", provisionedBytes)
				}, config.GetIntervals("default", "wait-virtual-machine-publish-request-condition")...).Should(Succeed(),
					"Timed out waiting for the requestedCapacity annotation to be set on VirtualMachinePublishRequest %s", vmPublishRequestName)
			})
		})
	})
}

// buildVMWithPromotionDisabled builds a VirtualMachine with no online disk promotion.
//
// The VM is built as a typed struct rather than rendered YAML because
// PromoteDisksMode does not exist before v1alpha4, so the v1alpha2 fixture
// used elsewhere in this spec cannot set it -- the API server prunes fields
// absent from the requested version's schema.
//
// Nothing in these specs cares where a VM's disks came from, and leaving
// promotion running risks a background PromoteDisks task colliding with a
// deployed VM's first boot, or with a soon-to-be-published source VM's OVF
// capture, on a loaded testbed.
func buildVMWithPromotionDisabled(
	namespace, name, imageName string,
	clusterResources e2eConfig.Resources,
	bootstrap *vmopv1.VirtualMachineBootstrapSpec) *vmopv1.VirtualMachine {
	vm := &vmopv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: namespace,
			Name:      name,
		},
		Spec: vmopv1.VirtualMachineSpec{
			ClassName:        clusterResources.VMClassName,
			ImageName:        imageName,
			StorageClass:     clusterResources.StorageClassName,
			PowerState:       vmopv1.VirtualMachinePowerStateOn,
			PromoteDisksMode: vmopv1.VirtualMachinePromoteDisksModeDisabled,
			Bootstrap:        bootstrap,
		},
	}
	return vm
}

func generateVMPublishRequestBuilder(
	namespace,
	vmpubName,
	sourceName,
	targetItemName,
	targetLocationName string) manifestbuilders.VirtualMachinePublishRequestYaml {
	return manifestbuilders.VirtualMachinePublishRequestYaml{
		Namespace: namespace,
		Name:      vmpubName,
		Source: manifestbuilders.VirtualMachinePublishRequestSource{
			Name: sourceName,
		},
		Target: manifestbuilders.VirtualMachinePublishRequestTarget{
			Item: manifestbuilders.VirtualMachinePublishRequestTargetItem{
				Name:        targetItemName, // if empty, will be set to default vmPubReqName + "-image"
				Description: "Test VM publish request target item description",
			},
			Location: manifestbuilders.VirtualMachinePublishRequestTargetLocation{
				Name: targetLocationName,
			},
		},
	}
}

func createVMPublishRequest(
	ctx context.Context,
	config e2eConfig.E2EConfig,
	clusterProxy framework.ClusterProxyInterface,
	vmPubReqBuilder manifestbuilders.VirtualMachinePublishRequestYaml) {
	client := clusterProxy.GetClient()
	vmPubReq := manifestbuilders.VirtualMachinePublishRequestA2(vmPubReqBuilder)
	Expect(client.Create(ctx, vmPubReq)).NotTo(HaveOccurred(), "failed to create VirtualMachinePublishRequest")

	namespace, name := vmPubReqBuilder.Namespace, vmPubReqBuilder.Name
	Eventually(func() bool {
		vmPub, err := utils.GetVirtualMachinePublishRequest(ctx, client, namespace, name)
		if err != nil {
			e2eframework.Logf("retry due to: %v", err)
			return false
		}

		return vmPub != nil
	}, config.GetIntervals("default", "wait-virtual-machine-publish-request-creation")...).Should(BeTrue(), "Timed out waiting for VirtualMachinePublishRequest %s to be created", name)
}

// publishRequestCompletedWithReadyImage waits for the named publish request to
// reach the Complete condition and for its published VirtualMachineImage to be
// ready, returning the published image CR name.
func publishRequestCompletedWithReadyImage(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	svClusterClient ctrlclient.Client,
	namespace, pubReqName string) string {

	vmoperator.VerifyVirtualMachinePublishRequestCondition(ctx, config, svClusterClient, namespace, pubReqName, metav1.Condition{
		Type:   vmopv1.VirtualMachinePublishRequestConditionComplete,
		Status: metav1.ConditionTrue,
	})

	publishedImageCRName := vmoperator.GetVirtualMachinePublishRequestImageName(ctx, config, svClusterClient, namespace, pubReqName)
	expectPublishedImageType(ctx, svClusterClient, namespace, publishedImageCRName, imgregv1a2.ContentLibraryItemTypeOvf)
	vmoperator.WaitForOVFVirtualMachineImageReady(ctx, &config.Config, svClusterClient, namespace, publishedImageCRName)

	return publishedImageCRName
}

// expectPublishedImageType asserts the published VirtualMachineImage is of the
// expected content library item type. A VM-backed image must also reference a
// VM managed object as its provider item.
func expectPublishedImageType(
	ctx context.Context,
	svClusterClient ctrlclient.Client,
	namespace, imageName string,
	itemType imgregv1a2.ContentLibraryItemType) {

	vmi := &vmopv1.VirtualMachineImage{}
	Expect(svClusterClient.Get(ctx, ctrlclient.ObjectKey{Namespace: namespace, Name: imageName}, vmi)).To(Succeed())
	Expect(vmi.Status.Type).To(Equal(string(itemType)), "published image %s has unexpected type", imageName)
	if itemType == imgregv1a2.ContentLibraryItemTypeVM {
		Expect(vmi.Status.ProviderItemID).To(HavePrefix("vm-"), "published image %s is not backed by a VM", imageName)
	}
}

// attachTargetLocationCLAsWritable attaches the target-location content
// library to the namespace as writable, unless attached already indicates
// this has been done, then returns the content library's corresponding
// Kubernetes resource name.
func attachTargetLocationCLAsWritable(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	svClusterClient ctrlclient.Client,
	wcpClient wcp.WorkloadManagementAPI,
	namespace, clID string,
	attached *bool) string {

	if !*attached {
		Expect(wcpClient.AssociateImageRegistryContentLibrariesToNamespace(namespace, wcp.ContentLibrarySpec{
			ContentLibrary: clID,
			Writable:       true,
		})).To(Succeed(), "failed to attach content library '%s' to namespace '%s'", clID, namespace)
		*attached = true
	}

	targetLocationK8sCLName, err := vmservice.GetK8sContentLibraryNameByUUID(ctx, config, svClusterClient, namespace, clID)
	Expect(err).NotTo(HaveOccurred(), "failed to get the CL that is attached to the namespace")

	return targetLocationK8sCLName
}

func createLibraryFolder(ctx context.Context, finder *find.Finder, libFolder string) (*object.DatacenterFolders, *object.Folder) {
	dc, err := finder.DatacenterList(ctx, "*")
	Expect(err).NotTo(HaveOccurred())
	finder.SetDatacenter(dc[0])
	rootFolder, err := dc[0].Folders(ctx)
	Expect(err).NotTo(HaveOccurred())
	folderObj, err := rootFolder.VmFolder.CreateFolder(ctx, libFolder)
	Expect(err).NotTo(HaveOccurred())

	return rootFolder, folderObj
}

func createInventoryContentLibraryCR(ctx context.Context, c ctrlclient.Client, resourceNamingStrategy imgregv1a2.ResourceNamingStrategy, namespace, clName, clID string, allowPublish, allowDelete bool) *imgregv1a2.ContentLibrary {
	cl := &imgregv1a2.ContentLibrary{
		ObjectMeta: metav1.ObjectMeta{
			Name:      clName,
			Namespace: namespace,
		},
		Spec: imgregv1a2.ContentLibrarySpec{
			BaseContentLibrarySpec: imgregv1a2.BaseContentLibrarySpec{
				ID:                     clID,
				Type:                   imgregv1a2.LibraryTypeInventory,
				ResourceNamingStrategy: resourceNamingStrategy,
			},
			AllowPublish: allowPublish,
			AllowDelete:  allowDelete,
		},
	}

	err := c.Create(ctx, cl)
	Expect(err).ToNot(HaveOccurred())

	return cl
}

func validateContentLibraryV2(ctx context.Context, svClusterClient ctrlclient.Client, cl *imgregv1a2.ContentLibrary, folder *object.Folder, clName, clNs, clDescription string) {
	var foundCL imgregv1a2.ContentLibrary

	Eventually(func(g Gomega) {
		g.Expect(svClusterClient.Get(ctx, ctrlclient.ObjectKey{
			Namespace: clNs,
			Name:      cl.Name,
		}, &foundCL)).To(Succeed())

		g.Expect(foundCL.Spec.ID).To(Equal(folder.Reference().Value))
		g.Expect(foundCL.Spec.AllowImport).To(BeFalse())

		folderName, err := folder.ObjectName(ctx)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(foundCL.Status.Name).To(Equal(folderName))
		g.Expect(foundCL.ObjectMeta.Name).To(Equal(clName))

		if clDescription != "" {
			g.Expect(foundCL.Status.Description).To(Equal(clDescription))
		}
	}).WithTimeout(5 * time.Minute).Should(Succeed())
}

func setupNonAdminUserForTests(
	ctx context.Context,
	vimClient *vim25.Client,
	svClusterProxy framework.ClusterProxyInterface) (*vcenter.User, ctrlclient.Client) {

	By("Creating non-admin user and assign it to SupervisorProviderAdministrators group")
	sshCommandRunner, supervisorClusterIP := testutils.GetHelpersFromKubeconfig(ctx, svClusterProxy.GetKubeconfigPath())
	DeferCleanup(func() { _ = sshCommandRunner.Close() })

	username := "gce2e-test-user-" + capiutil.RandomString(4)
	user, err := vcenter.CreateUserAndAssignToGrp(ctx, vimClient, sshCommandRunner, username, "Admin!23Admin", "SupervisorProviderAdministrators")
	Expect(err).ToNot(HaveOccurred())

	By("Logging in as non-admin user in supervisor")
	kubectlPlugin := testutils.LoginWithUserWithRetry(user, supervisorClusterIP, "", "")

	By("Creating a k8s client from the non-admin user kubeconfig")
	restCfg, err := clientcmd.BuildConfigFromFlags("", kubectlPlugin.KubeconfigPath())
	Expect(err).NotTo(HaveOccurred())

	rawNonAdminClient, err := ctrlclient.New(restCfg, ctrlclient.Options{Scheme: svClusterProxy.GetScheme()})
	Expect(err).NotTo(HaveOccurred())
	nonAdminClient := framework.NewRetryableClient(rawNonAdminClient)

	By("Checking if non-admin user kubeconfig is able to do basic operations")

	// SupervisorProviderAdministrators group membership propagates into a
	// Kubernetes RBAC binding on the Supervisor cluster asynchronously, so
	// retry until that propagation completes instead of failing on the
	// first attempt.
	Eventually(func(g Gomega) {
		pods := &corev1.PodList{}
		g.Expect(nonAdminClient.List(ctx, pods)).To(Succeed())
	}).WithTimeout(5 * time.Minute).Should(Succeed())

	return user, nonAdminClient
}
