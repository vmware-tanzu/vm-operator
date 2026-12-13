// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	"github.com/vmware-tanzu/vm-operator/pkg/config/env"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/pkg/util/blobtemplate"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/manifestbuilders"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
	"github.com/vmware-tanzu/vm-operator/test/e2e/wcpframework"
)

const (
	// directBootImageDisplayName is the name of the blob-type content library
	// item that has only boot files. It surfaces as a
	// ClusterVirtualMachineImage. The testbed must provide this item; the suite
	// does not upload it.
	directBootImageDisplayName = "directboot-image"
)

// VMDirectBootSpecInput is the input for the direct boot E2E spec.
type VMDirectBootSpecInput struct {
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	Config           *e2eConfig.E2EConfig
	WCPClient        wcp.WorkloadManagementAPI
	ArtifactFolder   string
	SkipCleanup      bool
	WCPNamespaceName string
}

// VMDirectBootSpec exercises VMs created from blob-type images, and the
// rejection of raw direct boot ExtraConfig keys. The specs that create a VM from
// a blob image assume that the testbed has the items named
// directBootImageDisplayName and directBootWithDisksImageDisplayName, available
// as ClusterVirtualMachineImages.
func VMDirectBootSpec(ctx context.Context, inputGetter func() VMDirectBootSpecInput) {
	const specName = "vm-directboot"

	var (
		input     VMDirectBootSpecInput
		config    *e2eConfig.E2EConfig
		client    ctrlclient.Client
		resources *e2eConfig.Resources
	)

	BeforeEach(func() {
		input = inputGetter()
		Expect(input.Config).ToNot(BeNil(),
			"Invalid argument. input.Config can't be nil when calling %s spec", specName)
		Expect(input.Config.InfraConfig).ToNot(BeNil(),
			"Invalid argument. input.Config.InfraConfig can't be nil when calling %s spec", specName)
		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)

		Expect(input.ClusterProxy).ToNot(BeNil(),
			"Invalid argument. input.ClusterProxy can't be nil when calling %s spec", specName)
		Expect(input.WCPNamespaceName).ToNot(BeEmpty(),
			"Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", specName)

		config = input.Config
		client = input.ClusterProxy.GetClient()
		resources = config.InfraConfig.ManagementClusterConfig.Resources
	})

	// newVM returns a powered off VM with bootstrap disabled.
	newVM := func(image vmopv1.VirtualMachineImageRef) *vmopv1.VirtualMachine {
		return &vmopv1.VirtualMachine{
			Name:      "directboot-" + capiutil.RandomString(5),
			Namespace: input.WCPNamespaceName,
			Spec: vmopv1.VirtualMachineSpec{
				ClassName:    resources.VMClassName,
				Image:        &image,
				StorageClass: resources.StorageClassName,
				PowerState:   vmopv1.VirtualMachinePowerStateOff,
				Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
					Disabled: true,
				},
			},
		}
	}

	// These rules do not depend on the capability or on a blob image.
	It("rejects direct boot ExtraConfig keys on create and update",
		Label("core-functional"), func() {
			const rejection = "keys with the prefix directBoot. are managed by the system"

			image := vmopv1.VirtualMachineImageRef{
				Kind: "VirtualMachineImage",
				Name: vmoperator.WaitForVirtualMachineImageName(
					ctx, &config.Config, client, input.WCPNamespaceName,
					vmservice.GetDefaultImageDisplayName(resources)),
			}

			for _, key := range []string{"directBoot.linux", "DIRECTBOOT.cmdline"} {
				By(fmt.Sprintf("Creating a VM with the key %s", key))
				vm := newVM(image)
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					ExtraConfig: []vmopv1common.KeyValuePair{{Key: key, Value: "x"}},
				}
				// A dry run still calls the webhooks, and leaves nothing to clean
				// up if the VM is admitted.
				Expect(client.Create(ctx, vm, ctrlclient.DryRunAll)).To(
					MatchError(ContainSubstring(rejection)),
					"creating a VM with the key %s should be rejected", key)
			}

			By("Adding a direct boot key to an existing VM")
			vm := newVM(image)
			vmoperator.CreateVirtualMachine(ctx, config, input.ClusterProxy, vm, input.SkipCleanup)
			patched := vm.DeepCopy()
			patched.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
				ExtraConfig: []vmopv1common.KeyValuePair{{Key: "directBoot.linux", Value: "x"}},
			}
			Expect(client.Patch(ctx, patched, ctrlclient.MergeFrom(vm), ctrlclient.DryRunAll)).To(
				MatchError(ContainSubstring(rejection)),
				"adding a direct boot key to VM %s should be rejected", vm.Name)
		})

	Context("with a blob image", func() {
		var (
			vCenterClient *vim25.Client
			propCollector *property.Collector
		)

		BeforeEach(func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(
				config.SupervisorCapabilities, consts.PodVMV2CapabilityName)

			// Blob images are only supported by fast deploy.
			if !utils.IsFssEnabled(ctx, client,
				config.GetVariable("VMOPNamespace"), config.GetVariable("VMOPDeploymentName"),
				config.GetVariable("VMOPManagerCommand"), env.FSSFastDeploy.String()) {
				Skip("Fast Deploy is disabled")
			}

			cancelPodWatches := framework.WatchPodLogsAndEventsInNamespaces(
				ctx,
				[]string{config.GetVariable("VMOPNamespace")},
				input.ClusterProxy.GetRESTConfig(),
				filepath.Join(input.ArtifactFolder, specName),
			)
			DeferCleanup(cancelPodWatches)

			vCenterClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, input.ClusterProxy.GetKubeconfigPath())
			// config.directBootInfo was added in vSphere 9.1, and vCenter rejects
			// it as an invalid property at the client's default VIM version, so
			// use the service's current version. This only changes this spec's
			// client.
			Expect(vCenterClient.Client.UseServiceVersion()).To(Succeed(),
				"failed to set the vCenter client to the service version")
			propCollector = property.DefaultCollector(vCenterClient)
		})

		// blobImage waits for the image with the given display name.
		blobImage := func(displayName string) vmopv1.VirtualMachineImageRef {
			By(fmt.Sprintf("Waiting for cluster image %q", displayName))
			name, err := vmoperator.WaitForClusterVirtualMachineImageName(
				ctx, &config.Config, client, displayName)
			Expect(err).ToNot(HaveOccurred(),
				"failed to find ClusterVirtualMachineImage %q", displayName)
			return vmopv1.VirtualMachineImageRef{
				Kind: "ClusterVirtualMachineImage",
				Name: name,
			}
		}

		// getDisks returns the VM's virtual disks in vCenter.
		getDisks := func(moRef vimtypes.ManagedObjectReference) object.VirtualDeviceList {
			var vmMO mo.VirtualMachine
			Expect(propCollector.RetrieveOne(ctx, moRef, []string{"config.hardware.device"}, &vmMO)).To(Succeed(),
				"failed to retrieve the devices of VM %s", moRef.Value)
			Expect(vmMO.Config).ToNot(BeNil())
			return object.VirtualDeviceList(vmMO.Config.Hardware.Device).SelectByType((*vimtypes.VirtualDisk)(nil))
		}

		// verifyDirectBootInfo compares the VM's direct boot info in vCenter
		// with the cached image metadata.
		verifyDirectBootInfo := func(moRef vimtypes.ManagedObjectReference, cvmiName string) {
			By("Verifying the direct boot info matches the cached image metadata")
			var vmMO mo.VirtualMachine
			Expect(propCollector.RetrieveOne(ctx, moRef, []string{"config.directBootInfo"}, &vmMO)).To(Succeed(),
				"failed to retrieve the direct boot info of VM %s", moRef.Value)
			Expect(vmMO.Config).ToNot(BeNil())
			info := vmMO.Config.DirectBootInfo
			Expect(info).ToNot(BeNil(), "VM %s should have direct boot info", moRef.Value)
			Expect(info.LinuxImage).ToNot(BeNil(), "direct boot info should have a Linux image")

			md, cachedFiles := getCachedBlobImage(ctx, client, config.GetVariable("VMOPNamespace"), cvmiName)
			Expect(path.Base(info.LinuxImage.Path)).To(Equal(cachedFiles[md.Kernel().Name]),
				"the Linux image should be the cached kernel")
			Expect(info.LinuxImage.Shared).To(HaveValue(BeTrue()), "the Linux image should be shared")
			initrds := make([]string, 0, len(info.Initrds))
			for _, initrd := range info.Initrds {
				initrds = append(initrds, path.Base(initrd.Path))
				Expect(initrd.Shared).To(HaveValue(BeTrue()), "initrd %s should be shared", initrd.Path)
			}
			expectedInitrds := make([]string, 0, len(md.Initrds()))
			for _, f := range md.Initrds() {
				expectedInitrds = append(expectedInitrds, cachedFiles[f.Name])
			}
			Expect(initrds).To(Equal(expectedInitrds), "the initrds should be the cached initrds, in metadata order")
			// Join the arguments so that nil and empty lists are equal.
			Expect(strings.Join(info.Cmdline, " ")).To(Equal(strings.Join(md.DirectBoot.Cmdline, " ")))
			Expect(strings.Join(info.Initargs, " ")).To(Equal(strings.Join(md.DirectBoot.InitArgs, " ")))
		}

		// powerOnAndVerify powers on the VM and checks that it stays on.
		powerOnAndVerify := func(vm *vmopv1.VirtualMachine, moRef vimtypes.ManagedObjectReference) {
			By("Powering on the VM")
			vmoperator.PowerOnVirtualMachineAndWait(ctx, config, client, vm.Namespace, vm.Name)

			By("Verifying the VM remains powered on for 30 seconds")
			Consistently(func(g Gomega) {
				var vmMO mo.VirtualMachine
				g.Expect(propCollector.RetrieveOne(ctx, moRef, []string{"runtime.powerState"}, &vmMO)).To(Succeed(),
					"failed to retrieve the power state of VM %s", moRef.Value)
				g.Expect(vmMO.Runtime.PowerState).To(Equal(vimtypes.VirtualMachinePowerStatePoweredOn),
					"VM %s should remain powered on in vCenter", moRef.Value)
			}, 30*time.Second, 2*time.Second).Should(Succeed())
		}

		It("creates a VM from a blob image with the direct boot info configured",
			Label("core-functional", "experimental"), func() {
				image := blobImage(directBootImageDisplayName)

				By("Creating a powered off VM from the blob image")
				vm := newVM(image)
				vmoperator.CreateVirtualMachine(ctx, config, input.ClusterProxy, vm, input.SkipCleanup)
				vmoperator.WaitForVirtualMachineConditionCreated(ctx, config, client, vm.Namespace, vm.Name)
				moRef := vmoperator.WaitForVirtualMachineMoRef(ctx, config, client, vm.Namespace, vm.Name)

				verifyDirectBootInfo(moRef, image.Name)
				Expect(getDisks(moRef)).To(BeEmpty(), "VM %s should have no disks", moRef.Value)
				powerOnAndVerify(vm, moRef)
			})

		// verifyVMWithDataDisk creates a direct boot VM with a PVC of the given
		// storage class, powers it on, and checks that the PVC is its only disk
		// and is not resized. The VM itself keeps the default storage class. It
		// returns the name of the VM and of the PVC.
		verifyVMWithDataDisk := func(storageClassName string) (string, string) {

			const (
				pvcSize          = "1Gi"
				bootDiskCapacity = "2Gi"
			)
			image := blobImage(directBootImageDisplayName)

			vm := newVM(image)
			claimName := vm.Name + "-data"
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{{
				Name: claimName,
				PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
					ClaimName: claimName,
				},
			}}
			// The capacity must be ignored, since the VM has no boot disk.
			vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
				BootDiskCapacity: ptr.To(resource.MustParse(bootDiskCapacity)),
			}

			By(fmt.Sprintf("Creating a PVC with storage class %q", storageClassName))
			// Create the PVC first so that its cleanup runs after the VM's.
			createPVCs(ctx, client, manifestbuilders.PVC{
				Namespace:        input.WCPNamespaceName,
				VolumeName:       claimName,
				ClaimName:        claimName,
				StorageClassName: storageClassName,
				RequestSize:      pvcSize,
			})

			By("Creating a powered off VM with the PVC from the blob image")
			vmoperator.CreateVirtualMachine(ctx, config, input.ClusterProxy, vm, input.SkipCleanup)
			vmoperator.WaitForVirtualMachineConditionCreated(ctx, config, client, vm.Namespace, vm.Name)
			moRef := vmoperator.WaitForVirtualMachineMoRef(ctx, config, client, vm.Namespace, vm.Name)
			vmoperator.WaitForPVCAttachment(ctx, config, client, vm.Namespace, vm.Name, claimName)

			verifyDirectBootInfo(moRef, image.Name)
			powerOnAndVerify(vm, moRef)

			By("Verifying the data disk is the only disk and has the size of its PVC")
			disks := getDisks(moRef)
			Expect(disks).To(HaveLen(1), "VM %s should have only its data disk", moRef.Value)
			size := resource.MustParse(pvcSize)
			Expect(disks[0].(*vimtypes.VirtualDisk).CapacityInBytes).To(Equal(size.Value()),
				"the data disk of VM %s should not be resized", moRef.Value)

			return vm.Name, claimName
		}

		It("powers on a direct boot VM with a data disk and does not resize the disk",
			Label("core-functional", "experimental"), func() {
				verifyVMWithDataDisk(resources.StorageClassName)
			})

		It("refuses to publish a direct boot VM",
			Label("extended-functional", "experimental"), func() {
				Expect(input.WCPClient).ToNot(BeNil(),
					"Invalid argument. input.WCPClient can't be nil when calling %s spec", specName)
				image := blobImage(directBootImageDisplayName)

				By("Attaching a writable content library to the namespace")
				clID := vmservice.CreateLocalContentLibrary(
					specName+"-publish-"+capiutil.RandomString(4), input.WCPClient)
				attached := false
				DeferCleanup(func() {
					if attached {
						Expect(input.WCPClient.DisassociateImageRegistryContentLibrariesFromNamespace(
							input.WCPNamespaceName, clID)).To(Succeed(), "failed to detach content library %s", clID)
						// The library is in use until the namespace is updated.
						wcp.WaitForNamespaceReady(input.WCPClient, input.WCPNamespaceName)
					}
					if err := input.WCPClient.DeleteLocalContentLibrary(clID); err != nil {
						GinkgoWriter.Printf("Warning: failed to delete content library %s: %v\n", clID, err)
					}
				})
				clName := attachTargetLocationCLAsWritable(
					ctx, config, client, input.WCPClient, input.WCPNamespaceName, clID, &attached)

				By("Creating a powered off VM from the blob image")
				vm := newVM(image)
				vmoperator.CreateVirtualMachine(ctx, config, input.ClusterProxy, vm, input.SkipCleanup)
				vmoperator.WaitForVirtualMachineConditionCreated(ctx, config, client, vm.Namespace, vm.Name)

				By("Publishing the VM")
				pubName := vm.Name + "-publish"
				DeferCleanup(func() {
					vmoperator.DeleteVirtualMachinePublishRequest(ctx, client, vm.Namespace, pubName)
					vmoperator.WaitForVirtualMachinePublishRequestToBeDeleted(ctx, config, client, vm.Namespace, pubName)
				})
				createVMPublishRequest(ctx, *config, input.ClusterProxy,
					generateVMPublishRequestBuilder(vm.Namespace, pubName, vm.Name, pubName, clName))
				vmoperator.VerifyVirtualMachinePublishRequestCondition(ctx, config, client, vm.Namespace, pubName,
					metav1.Condition{
						Type:   vmopv1.VirtualMachinePublishRequestConditionSourceValid,
						Status: metav1.ConditionFalse,
						Reason: vmopv1.SourceVirtualMachineDirectBootReason,
					})
			})
	})
}

// getCachedBlobImage returns the cached metadata of a blob-type image, and the
// datastore file name of each cached file keyed by its content library name.
// Only file names are returned since vCenter reports a direct boot file by its
// host path, whose directory may differ from that of the datastore path.
func getCachedBlobImage(
	ctx context.Context,
	client ctrlclient.Client,
	vmopNamespace, cvmiName string) (*blobtemplate.Metadata, map[string]string) {

	var cvmi vmopv1.ClusterVirtualMachineImage
	Expect(client.Get(ctx, ctrlclient.ObjectKey{Name: cvmiName}, &cvmi)).To(Succeed(),
		"failed to get ClusterVirtualMachineImage %s", cvmiName)

	var cache vmopv1.VirtualMachineImageCache
	cacheKey := ctrlclient.ObjectKey{
		Namespace: vmopNamespace,
		Name:      pkgutil.VMIName(cvmi.Status.ProviderItemID),
	}
	Expect(client.Get(ctx, cacheKey, &cache)).To(Succeed(), "failed to get image cache %s", cacheKey)
	Expect(cache.Status.Blob).ToNot(BeNil(), "image cache %s should have a blob status", cacheKey)

	var cm corev1.ConfigMap
	cmKey := ctrlclient.ObjectKey{Namespace: vmopNamespace, Name: cache.Status.Blob.ConfigMapName}
	Expect(client.Get(ctx, cmKey, &cm)).To(Succeed(), "failed to get blob metadata ConfigMap %s", cmKey)
	md, err := blobtemplate.Parse(cm.Data["value"])
	Expect(err).ToNot(HaveOccurred(), "failed to parse blob metadata from ConfigMap %s", cmKey)

	// A file has the same name at every location.
	files := map[string]string{}
	for _, location := range cache.Status.Locations {
		for _, f := range location.Files {
			files[f.Name] = path.Base(f.ID)
		}
	}
	for _, f := range md.BootFiles() {
		Expect(files).To(HaveKey(f.Name), "boot file should be cached")
	}

	return md, files
}
