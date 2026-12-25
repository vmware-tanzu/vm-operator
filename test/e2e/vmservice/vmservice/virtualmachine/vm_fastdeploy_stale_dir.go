// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/fault"
	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/pbm"
	pbmtypes "github.com/vmware/govmomi/pbm/types"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/soap"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	e2eframework "k8s.io/kubernetes/test/e2e/framework"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"

	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
	"github.com/vmware-tanzu/vm-operator/test/e2e/wcpframework"
)

// VMFastDeployStaleDirSpecInput is the input for the fast deploy stale
// directory spec.
type VMFastDeployStaleDirSpecInput struct {
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	Config           *e2eConfig.E2EConfig
	ArtifactFolder   string
	SkipCleanup      bool
	WCPNamespaceName string
}

// fastDeployStaleDirNudgeAnnotation is patched to trigger a reconcile.
const fastDeployStaleDirNudgeAnnotation = "e2e.vmoperator.vmware.com/fastdeploy-stale-dir-nudge"

// staleVMDir is a VM directory that the spec deletes unless a VM is
// registered in it.
type staleVMDir struct {
	datacenter *object.Datacenter
	datastore  *object.Datastore

	vmName string

	// name is the directory's name in the datastore: the VM's UID, or on a
	// datastore without top-level directories, its namespace's UUID.
	name string

	// uuidPath is the namespace's UUID path on a datastore without
	// top-level directories.
	uuidPath string
}

// VMFastDeployStaleDirSpec validates that fast deploy replaces a VM directory
// that an earlier attempt to create the VM left behind, but keeps one that
// holds a VM configuration file, or of a VM created before, until it is
// removed.
func VMFastDeployStaleDirSpec(ctx context.Context, inputGetter func() VMFastDeployStaleDirSpecInput) {
	const (
		specName         = "vm-fastdeploy-stale-dir"
		staleDirFileName = "stale.txt"
	)

	var (
		input           VMFastDeployStaleDirSpecInput
		config          *e2eConfig.E2EConfig
		clusterProxy    *common.VMServiceClusterProxy
		svClusterClient ctrlclient.Client
		vCenterClient   *vim25.Client
		vmClassName     string
		storageClass    string
		imageName       string

		// workloadIsolation is whether the namespace's zones decide where
		// its VMs are placed.
		workloadIsolation bool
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

		config = input.Config
		clusterProxy = input.ClusterProxy.(*common.VMServiceClusterProxy)
		svClusterClient = clusterProxy.GetClient()

		cancelPodWatches := framework.WatchPodLogsAndEventsInNamespaces(
			ctx,
			[]string{config.GetVariable("VMOPNamespace")},
			clusterProxy.GetRESTConfig(),
			filepath.Join(input.ArtifactFolder, specName),
		)
		DeferCleanup(cancelPodWatches)

		vCenterClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, clusterProxy.GetKubeconfigPath())

		clusterResources := config.InfraConfig.ManagementClusterConfig.Resources
		vmClassName = clusterResources.VMClassName
		storageClass = clusterResources.StorageClassName

		workloadIsolation = utils.IsFssEnabled(ctx, svClusterClient,
			config.GetVariable("VMOPNamespace"),
			config.GetVariable("VMOPDeploymentName"),
			config.GetVariable("VMOPManagerCommand"),
			config.GetVariable("EnvWorkloadIsolation"))

		imageName = vmoperator.WaitForVirtualMachineImageName(
			ctx, &config.Config, svClusterClient,
			input.WCPNamespaceName, vmservice.GetDefaultImageDisplayName(clusterResources))
	})

	It("replaces a VM directory that an earlier create attempt left behind",
		Label("extended-functional"), func() {

			// Registered before the VM, so it runs after the VM is deleted
			// and never deletes the directory of the VM it created. Each
			// directory is added to dirs as soon as it is created.
			var dirs []staleVMDir
			if !input.SkipCleanup {
				DeferCleanup(func(ctx context.Context) {
					deleteStaleDirs(ctx, vCenterClient, dirs)
				})
			}

			vm := pausedVirtualMachine(specName, input.WCPNamespaceName, vmClassName, imageName, storageClass)
			vmoperator.CreateVirtualMachine(ctx, config, clusterProxy, vm, input.SkipCleanup)

			By("Creating the VM's directory, with a file in it, before the VM is created")
			createStaleDirs(ctx, vCenterClient, svClusterClient,
				workloadIsolation, storageClass, vm, &dirs, staleDirFileName)

			unpauseVirtualMachine(ctx, svClusterClient, vm)

			By("Waiting for the image cache to be ready, which only happens when fast deploy is used")
			vmoperator.WaitForVirtualMachineImageCacheReady(
				ctx, config, svClusterClient, vm.Namespace, vm.Name)
			vmoperator.WaitForVirtualMachineConditionCreated(
				ctx, config, svClusterClient, vm.Namespace, vm.Name)

			By("Checking the VM's directory no longer has the stale file")
			vmDir := vmDirectory(ctx, vCenterClient, svClusterClient, vm)
			var checked bool
			for _, dir := range dirs {
				if dir.datastore.Name() != vmDir.Datastore {
					continue
				}
				Expect(datastoreFileExists(ctx, dir.datastore, path.Join(dir.name, staleDirFileName))).
					To(BeFalse(), "the stale directory should be deleted")
				checked = true
			}
			Expect(checked).To(BeTrue(),
				"the VM was created on datastore %q, which has no stale directory", vmDir.Datastore)
		})

	It("keeps a VM directory that holds a VM configuration file until an administrator removes it",
		Label("extended-functional"), func() {

			var dirs []staleVMDir
			if !input.SkipCleanup {
				DeferCleanup(func(ctx context.Context) {
					deleteStaleDirs(ctx, vCenterClient, dirs)
				})
			}

			vm := pausedVirtualMachine(specName, input.WCPNamespaceName, vmClassName, imageName, storageClass)
			vmoperator.CreateVirtualMachine(ctx, config, clusterProxy, vm, input.SkipCleanup)

			By("Creating the VM's directory, with a VM configuration file, before the VM is created")
			createStaleDirs(ctx, vCenterClient, svClusterClient,
				workloadIsolation, storageClass, vm, &dirs, staleDirFileName, vm.Name+".vmx")

			unpauseVirtualMachine(ctx, svClusterClient, vm)

			By("Waiting for the image cache to be ready, which only happens when fast deploy is used")
			vmoperator.WaitForVirtualMachineImageCacheReady(
				ctx, config, svClusterClient, vm.Namespace, vm.Name)

			By("Waiting for the create to fail because of the VM configuration file")
			Eventually(func(g Gomega) {
				got, err := utils.GetVirtualMachine(ctx, svClusterClient, vm.Namespace, vm.Name)
				g.Expect(err).NotTo(HaveOccurred(), "failed to get VM %s", vm.Name)

				c := meta.FindStatusCondition(got.GetConditions(), vmopv1.VirtualMachineConditionCreated)
				g.Expect(c).NotTo(BeNil(), "VM %s has no Created condition", vm.Name)
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse), "VM %s should not be created", vm.Name)
				g.Expect(c.Message).To(ContainSubstring(vm.Name+".vmx"),
					"the Created condition should name the VM configuration file")
			}, config.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed(),
				"VM %s should fail to create because of a VM configuration file", vm.Name)

			By("Checking every stale directory still has its files")
			for _, dir := range dirs {
				Expect(datastoreFileExists(ctx, dir.datastore, path.Join(dir.name, staleDirFileName))).
					To(BeTrue(), "the directory on %s should be kept", dir.datastore.Name())
			}

			By("Removing the stale directories, as a vSphere administrator does after checking their files")
			for len(dirs) > 0 {
				Expect(deleteStaleDir(ctx, vCenterClient, dirs[0])).To(Succeed(),
					"failed to remove the stale directory on %s", dirs[0].datastore.Name())
				dirs = dirs[1:]
			}

			vmoperator.WaitForVirtualMachineConditionCreated(
				ctx, config, svClusterClient, vm.Namespace, vm.Name)
		})

	It("refuses the directory of a VM created before until an administrator removes it",
		Label("extended-functional"), func() {

			// Registered before the VM, so it runs after the VM is deleted. It
			// deletes each directory in which no VM is registered, so a failure
			// after the unregister below leaves no files behind.
			var dirs []staleVMDir
			if !input.SkipCleanup {
				DeferCleanup(func(ctx context.Context) {
					deleteStaleDirs(ctx, vCenterClient, dirs)
				})
			}

			vm := poweredOffVirtualMachine(specName, input.WCPNamespaceName, vmClassName, imageName, storageClass)
			vmoperator.CreateVirtualMachine(ctx, config, clusterProxy, vm, input.SkipCleanup)

			By("Waiting for the image cache to be ready, which only happens when fast deploy is used")
			vmoperator.WaitForVirtualMachineImageCacheReady(
				ctx, config, svClusterClient, vm.Namespace, vm.Name)
			vmoperator.WaitForVirtualMachineConditionCreated(
				ctx, config, svClusterClient, vm.Namespace, vm.Name)

			By("Creating the VM's directory, empty, on the other datastores the VM can be placed on")
			vmDir := addVMDirs(ctx, vCenterClient, svClusterClient,
				workloadIsolation, storageClass, vm, &dirs)

			By("Unregistering the powered-off vSphere VM, which keeps its files")
			unregisterVirtualMachine(ctx, vCenterClient, svClusterClient, vm)
			nudgeVirtualMachine(ctx, svClusterClient, vm)

			By("Waiting for the create to fail because the VM was created before")
			Eventually(func(g Gomega) {
				got, err := utils.GetVirtualMachine(ctx, svClusterClient, vm.Namespace, vm.Name)
				g.Expect(err).NotTo(HaveOccurred(), "failed to get VM %s", vm.Name)

				c := meta.FindStatusCondition(got.GetConditions(), vmopv1.VirtualMachineConditionCreated)
				g.Expect(c).NotTo(BeNil(), "VM %s has no Created condition", vm.Name)
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse), "VM %s should not be created", vm.Name)
				g.Expect(c.Message).To(ContainSubstring("the vm was created before"),
					"the Created condition should say the VM was created before")
			}, config.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed(),
				"VM %s should fail to create because it was created before", vm.Name)

			By("Checking the VM's directory still has its configuration file")
			Expect(datastoreFileExists(ctx, vmDir.datastore, path.Join(vmDir.name, vm.Name+".vmx"))).
				To(BeTrue(), "the directory %s should be kept", vmDir.datastore.Path(vmDir.name))

			By("Removing the VM's directories, as a vSphere administrator does after checking their files")
			for len(dirs) > 0 {
				Expect(deleteStaleDir(ctx, vCenterClient, dirs[0])).To(Succeed(),
					"failed to remove the directory on %s", dirs[0].datastore.Name())
				dirs = dirs[1:]
			}

			vmoperator.WaitForVirtualMachineConditionCreated(
				ctx, config, svClusterClient, vm.Namespace, vm.Name)
		})
}

// pausedVirtualMachine returns a VM that VM Operator does not create until its
// pause annotation is removed.
func pausedVirtualMachine(namePrefix, namespace, className, imageName, storageClass string) *vmopv1.VirtualMachine {
	vm := poweredOffVirtualMachine(namePrefix, namespace, className, imageName, storageClass)
	vm.Annotations = map[string]string{
		vmopv1.PauseAnnotation: "true",
	}
	return vm
}

// poweredOffVirtualMachine returns a VM that VM Operator creates powered off.
func poweredOffVirtualMachine(
	namePrefix, namespace, className, imageName, storageClass string) *vmopv1.VirtualMachine {

	return &vmopv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fmt.Sprintf("%s-%s", namePrefix, capiutil.RandomString(4)),
			Namespace: namespace,
		},
		Spec: vmopv1.VirtualMachineSpec{
			ClassName:    className,
			ImageName:    imageName,
			StorageClass: storageClass,
			PowerState:   vmopv1.VirtualMachinePowerStateOff,
			Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
				Disabled: true,
			},
		},
	}
}

// unpauseVirtualMachine removes the VM's pause annotation, so VM Operator
// creates it.
func unpauseVirtualMachine(ctx context.Context, client ctrlclient.Client, vm *vmopv1.VirtualMachine) {
	GinkgoHelper()

	Expect(vmoperator.PatchVirtualMachineWithRetry(ctx, client, vm.Namespace, vm.Name,
		func(vm *vmopv1.VirtualMachine) error {
			delete(vm.Annotations, vmopv1.PauseAnnotation)
			return nil
		},
		ctrlclient.MergeFromWithOptimisticLock{})).To(Succeed(),
		"failed to remove the pause annotation from VM %s", vm.Name)
}

// createStaleDirs creates the VM's directory with the given files on each
// accessible datastore in the namespace's candidate clusters that the storage
// class allows, so the directory exists on the datastore that placement
// picks, and adds each directory to dirs as soon as it is created.
func createStaleDirs(
	ctx context.Context,
	vimClient *vim25.Client,
	k8sClient ctrlclient.Client,
	workloadIsolation bool,
	storageClassName string,
	vm *vmopv1.VirtualMachine,
	dirs *[]staleVMDir,
	fileNames ...string) {

	GinkgoHelper()

	datastores := compatibleDatastores(ctx, vimClient, k8sClient, vm.Namespace, workloadIsolation, storageClassName)
	Expect(datastores).NotTo(BeEmpty(),
		"no accessible datastore in the namespace's clusters is compatible with storage class %s", storageClassName)
	for _, ds := range datastores {
		createStaleDir(ctx, vimClient, ds, vm, dirs, fileNames...)
	}
}

// addVMDirs adds the created VM's directory to dirs and creates the VM's
// directory, empty, on each other accessible datastore in the namespace's
// candidate clusters that the storage class allows, so a create on any of them
// finds an existing directory, and returns the VM's directory.
func addVMDirs(
	ctx context.Context,
	vimClient *vim25.Client,
	k8sClient ctrlclient.Client,
	workloadIsolation bool,
	storageClassName string,
	vm *vmopv1.VirtualMachine,
	dirs *[]staleVMDir) staleVMDir {

	GinkgoHelper()

	vmDirPath := vmDirectory(ctx, vimClient, k8sClient, vm)
	var (
		vmDir staleVMDir
		found bool
	)
	for _, ds := range compatibleDatastores(ctx, vimClient, k8sClient, vm.Namespace, workloadIsolation,
		storageClassName) {

		if ds.Name() != vmDirPath.Datastore {
			createStaleDir(ctx, vimClient, ds, vm, dirs)
			continue
		}
		dc, tld, urlPath := datastoreInfo(ctx, vimClient, ds)
		vmDir = staleVMDir{datacenter: dc, datastore: ds, vmName: vm.Name, name: vmDirPath.Path}
		if !tld {
			vmDir.uuidPath = path.Join(urlPath, vmDirPath.Path)
		}
		*dirs = append(*dirs, vmDir)
		found = true
	}
	Expect(found).To(BeTrue(), "the VM's datastore %s is not one that the storage class %s allows",
		vmDirPath.Datastore, storageClassName)
	return vmDir
}

// datastoreInfo returns the datastore's datacenter, whether the datastore
// supports top-level directories, and the path of its URL.
func datastoreInfo(
	ctx context.Context,
	vimClient *vim25.Client,
	ds *object.Datastore) (*object.Datacenter, bool, string) {

	GinkgoHelper()

	var moDS mo.Datastore
	Expect(ds.Properties(ctx, ds.Reference(), []string{"capability", "summary.url"}, &moDS)).To(Succeed(),
		"failed to get the capability and URL of datastore %s", ds.Name())
	dc, err := find.NewFinder(vimClient).Datacenter(ctx, ds.DatacenterPath)
	Expect(err).NotTo(HaveOccurred(), "failed to find the datacenter of datastore %s", ds.Name())
	dsURL, err := url.Parse(moDS.Summary.Url)
	Expect(err).NotTo(HaveOccurred(), "failed to parse the URL %q of datastore %s", moDS.Summary.Url, ds.Name())

	tld := moDS.Capability.TopLevelDirectoryCreateSupported
	return dc, tld != nil && *tld, dsURL.Path
}

// unregisterVirtualMachine removes the VM's vSphere VM from vCenter's
// inventory and keeps its files.
func unregisterVirtualMachine(
	ctx context.Context,
	vimClient *vim25.Client,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine) {

	GinkgoHelper()

	moID := vmoperator.GetVirtualMachineMOID(ctx, k8sClient, vm.Namespace, vm.Name)
	vcVM := object.NewVirtualMachine(vimClient, vimtypes.ManagedObjectReference{
		Type:  string(vimtypes.ManagedObjectTypeVirtualMachine),
		Value: moID,
	})
	Eventually(func() error {
		return vcVM.Unregister(ctx)
	}, "2m", "10s").Should(Succeed(), "failed to unregister vSphere VM %s of VM %s", moID, vm.Name)
}

// nudgeVirtualMachine patches an annotation of the VM so that VM Operator
// reconciles it.
func nudgeVirtualMachine(ctx context.Context, client ctrlclient.Client, vm *vmopv1.VirtualMachine) {
	GinkgoHelper()

	Expect(vmoperator.PatchVirtualMachineWithRetry(ctx, client, vm.Namespace, vm.Name,
		func(vm *vmopv1.VirtualMachine) error {
			if vm.Annotations == nil {
				vm.Annotations = map[string]string{}
			}
			vm.Annotations[fastDeployStaleDirNudgeAnnotation] = time.Now().Format(time.RFC3339Nano)
			return nil
		},
		ctrlclient.MergeFromWithOptimisticLock{})).To(Succeed(), "failed to nudge reconcile of VM %s", vm.Name)
}

// deleteStaleDirs deletes the directories in dirs, and logs each one it does
// not delete.
func deleteStaleDirs(ctx context.Context, vimClient *vim25.Client, dirs []staleVMDir) {
	for _, dir := range dirs {
		if err := deleteStaleDir(ctx, vimClient, dir); err != nil {
			e2eframework.Logf("Not deleting stale directory: %v", err)
		}
	}
}

// compatibleDatastores returns the accessible datastores of the clusters that
// the namespace's VMs can be placed on that the storage class's policy allows.
func compatibleDatastores(
	ctx context.Context,
	vimClient *vim25.Client,
	k8sClient ctrlclient.Client,
	namespace string,
	workloadIsolation bool,
	storageClassName string) []*object.Datastore {

	GinkgoHelper()

	var sc storagev1.StorageClass
	Expect(k8sClient.Get(ctx, ctrlclient.ObjectKey{Name: storageClassName}, &sc)).To(Succeed(),
		"failed to get storage class %s", storageClassName)
	policyID := sc.Parameters["storagePolicyID"]
	Expect(policyID).NotTo(BeEmpty(), "storage class %s has no storagePolicyID", storageClassName)

	clusterMoIDs, err := utils.GetNamespaceCandidateClusterMoIDs(ctx, k8sClient, vimClient, namespace,
		workloadIsolation)
	Expect(err).NotTo(HaveOccurred(), "failed to get the candidate clusters of namespace %s", namespace)

	var (
		hubs []pbmtypes.PbmPlacementHub
		seen = map[string]bool{}
	)
	for _, clusterMoID := range clusterMoIDs {
		clusterRef := vimtypes.ManagedObjectReference{
			Type:  string(vimtypes.ManagedObjectTypeClusterComputeResource),
			Value: clusterMoID,
		}
		var cluster mo.ClusterComputeResource
		Expect(property.DefaultCollector(vimClient).RetrieveOne(ctx, clusterRef, []string{"datastore"}, &cluster)).
			To(Succeed(), "failed to get the datastores of cluster %s", clusterMoID)
		for _, ref := range cluster.Datastore {
			if !seen[ref.Value] {
				seen[ref.Value] = true
				hubs = append(hubs, pbmtypes.PbmPlacementHub{HubType: ref.Type, HubId: ref.Value})
			}
		}
	}

	pc, err := pbm.NewClient(ctx, vimClient)
	Expect(err).NotTo(HaveOccurred(), "failed to create a PBM client")
	res, err := pc.CheckRequirements(ctx, hubs, nil, []pbmtypes.BasePbmPlacementRequirement{
		&pbmtypes.PbmPlacementCapabilityProfileRequirement{
			ProfileId: pbmtypes.PbmProfileId{UniqueId: policyID},
		},
	})
	Expect(err).NotTo(HaveOccurred(), "failed to check the datastores against storage policy %s", policyID)

	var compatible []*object.Datastore
	for _, hub := range res.CompatibleDatastores() {
		ds := object.NewDatastore(vimClient, vimtypes.ManagedObjectReference{Type: hub.HubType, Value: hub.HubId})
		var moDS mo.Datastore
		Expect(ds.Properties(ctx, ds.Reference(), []string{"summary.accessible"}, &moDS)).To(Succeed(),
			"failed to get the summary of datastore %s", hub.HubId)
		if !moDS.Summary.Accessible {
			continue
		}
		Expect(ds.FindInventoryPath(ctx)).To(Succeed(), "failed to find datastore %s", hub.HubId)
		compatible = append(compatible, ds)
	}
	return compatible
}

// createStaleDir creates the VM's directory with the given files on the
// datastore, the way fast deploy creates it, and adds the directory to dirs
// before it creates the files.
func createStaleDir(
	ctx context.Context,
	vimClient *vim25.Client,
	ds *object.Datastore,
	vm *vmopv1.VirtualMachine,
	dirs *[]staleVMDir,
	fileNames ...string) {

	GinkgoHelper()

	name := string(vm.UID)
	dc, tld, _ := datastoreInfo(ctx, vimClient, ds)

	dir := staleVMDir{datacenter: dc, datastore: ds, vmName: vm.Name, name: name}
	if tld {
		Expect(object.NewFileManager(vimClient).MakeDirectory(ctx, ds.Path(name), dc, false)).
			To(Succeed(), "failed to create directory %s", ds.Path(name))
	} else {
		uuidPath, err := object.NewDatastoreNamespaceManager(vimClient).CreateDirectory(ctx, ds, name, "")
		Expect(err).NotTo(HaveOccurred(), "failed to create namespace %s on %s", name, ds.Name())
		dir.name = path.Base(uuidPath)
		dir.uuidPath = uuidPath
	}
	*dirs = append(*dirs, dir)

	for _, fileName := range fileNames {
		Expect(ds.Upload(ctx, strings.NewReader(fileName), path.Join(dir.name, fileName), &soap.DefaultUpload)).
			To(Succeed(), "failed to upload %s to %s", fileName, ds.Path(dir.name))
	}
}

// deleteStaleDir deletes the directory, and its namespace mapping, unless a VM
// is registered in it.
func deleteStaleDir(ctx context.Context, vimClient *vim25.Client, dir staleVMDir) error {
	dirPath := dir.datastore.Path(dir.name)
	vmxPath := dir.datastore.Path(path.Join(dir.name, dir.vmName+".vmx"))
	vm, err := object.NewSearchIndex(vimClient).FindByDatastorePath(ctx, dir.datacenter, vmxPath)
	if err != nil {
		return fmt.Errorf("failed to look for a VM registered in %s: %w", dirPath, err)
	}
	if vm != nil {
		return fmt.Errorf("VM %s is registered in %s", vm.Reference().Value, dirPath)
	}

	var errs []error
	t, err := object.NewFileManager(vimClient).DeleteDatastoreFile(ctx, dirPath, dir.datacenter)
	if err == nil {
		err = t.Wait(ctx)
	}
	if err != nil && !fault.Is(err, &vimtypes.FileNotFound{}) {
		errs = append(errs, fmt.Errorf("failed to delete %s: %w", dirPath, err))
	}
	if dir.uuidPath != "" {
		err := object.NewDatastoreNamespaceManager(vimClient).DeleteDirectory(ctx, dir.datacenter, dir.uuidPath)
		if err != nil && !fault.Is(err, &vimtypes.FileNotFound{}) {
			errs = append(errs, fmt.Errorf("failed to delete namespace %s: %w", dir.uuidPath, err))
		}
	}
	return errors.Join(errs...)
}

// vmDirectory returns the datastore path of the VM's directory.
func vmDirectory(
	ctx context.Context,
	vimClient *vim25.Client,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine) object.DatastorePath {

	GinkgoHelper()

	moID := vmoperator.GetVirtualMachineMOID(ctx, k8sClient, vm.Namespace, vm.Name)
	var moVM mo.VirtualMachine
	Expect(property.DefaultCollector(vimClient).RetrieveOne(
		ctx,
		vimtypes.ManagedObjectReference{Type: "VirtualMachine", Value: moID},
		[]string{"config.files.vmPathName"},
		&moVM)).To(Succeed(), "failed to get the path of VM %s", moID)
	Expect(moVM.Config).NotTo(BeNil(), "VM %s has no config", moID)

	var vmxPath object.DatastorePath
	Expect(vmxPath.FromString(moVM.Config.Files.VmPathName)).To(BeTrue(),
		"failed to parse the VM's path %q", moVM.Config.Files.VmPathName)
	return object.DatastorePath{Datastore: vmxPath.Datastore, Path: path.Dir(vmxPath.Path)}
}

// datastoreFileExists returns whether the file exists on the datastore.
func datastoreFileExists(ctx context.Context, ds *object.Datastore, name string) bool {
	GinkgoHelper()

	_, err := ds.Stat(ctx, name)
	if errors.As(err, &object.DatastoreNoSuchFileError{}) ||
		errors.As(err, &object.DatastoreNoSuchDirectoryError{}) {
		return false
	}
	Expect(err).NotTo(HaveOccurred(), "failed to check for %s on %s", name, ds.Name())
	return true
}
