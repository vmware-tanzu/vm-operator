// Copyright (c) 2025 Broadcom. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	e2eframework "k8s.io/kubernetes/test/e2e/framework"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	mopv1a2 "github.com/vmware-tanzu/vm-operator/external/mobility-operator/api/v1alpha2"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/testbed"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/manifestbuilders"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/csi"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
	"github.com/vmware-tanzu/vm-operator/test/e2e/wcpframework"
)

// VMHardwareSpecInput is the input for the VM Hardware test spec.
type VMHardwareSpecInput struct {
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	Config           *e2eConfig.E2EConfig
	WCPClient        wcp.WorkloadManagementAPI
	ArtifactFolder   string
	WCPNamespaceName string
	SkipCleanup      bool
}

func createPvcsFromSpec(
	input VMHardwareSpecInput,
	prefix string,
	spec manifestbuilders.PVC,
	count int,
) []manifestbuilders.PVC {
	pvcs := []manifestbuilders.PVC{}

	for i := range count {
		volumePrefix := fmt.Sprintf("%s-pvc-%s-%d",
			strings.ToLower(prefix), capiutil.RandomString(4), i)
		pvcs = append(pvcs, manifestbuilders.PVC{
			Namespace:           input.WCPNamespaceName,
			VolumeName:          fmt.Sprintf("%s-volume", volumePrefix),
			ClaimName:           fmt.Sprintf("%s-claim", volumePrefix),
			StorageClassName:    spec.StorageClassName,
			RequestSize:         "1Mi",
			ControllerType:      spec.ControllerType,
			ControllerBusNumber: spec.ControllerBusNumber,
			SharingMode:         spec.SharingMode,
			AccessModes:         spec.AccessModes,
			VolumeMode:          spec.VolumeMode,
			ApplicationType:     spec.ApplicationType,
			UnitNumber:          spec.UnitNumber,
		})
	}

	return pvcs
}

// hardwareSpecDir is the directory the vm-hardware spec saves its artifacts in,
// such as vm-support bundles. It is set once in the spec's BeforeAll.
var hardwareSpecDir string

type testSpec struct {
	pvcs     []manifestbuilders.PVC
	hardware vmopv1.VirtualMachineHardwareSpec

	// precreatePVCs, when true, creates the PVCs before the VirtualMachine
	// instead of creating the VM first. Otherwise admission would see the
	// referenced PVC as not-yet-existing and skip PVC-dependent validation
	// (e.g. ReadWriteMany sharing checks).
	precreatePVCs bool
}

// createHardwareVMWithPVCs preserves the fixture's admission ordering: some
// hardware tests require PVCs to exist before the VM, while others create the
// VM first. Deferred cleanup deletes the VM before its PVCs in either case.
func createHardwareVMWithPVCs(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	clusterProxy framework.ClusterProxyInterface,
	params manifestbuilders.VirtualMachineParams,
	precreatePVCs bool) {

	GinkgoHelper()

	client := clusterProxy.GetClient()
	vm := manifestbuilders.VirtualMachineA5(params)
	claims, err := manifestbuilders.PersistentVolumeClaims(params.PVCs)
	Expect(err).NotTo(HaveOccurred(), "failed to build PVCs")

	// Register this before the VM cleanup so the VM is deleted first.
	deferCleanupPVCs(clusterProxy, claims...)
	// Register diagnostics before either create so partial fixture failures
	// still dump the VM, its batch attachment, and its claims. The claims are
	// dumped here rather than in deferCleanupPVCs so each is dumped once.
	vmoperator.DeferCleanupVirtualMachine(config, client, clusterProxy.GetKubeconfigPath(),
		params.Namespace, params.Name, false,
		append(hardwareVMDumps(clusterProxy, params.Namespace, params.Name, pvcNames(claims)...),
			pvcDumps(clusterProxy, claims...)...)...)

	if precreatePVCs {
		By("Pre-creating the PVCs so admission can resolve them when the VM is created")
		for _, claim := range claims {
			Expect(client.Create(ctx, claim)).To(Succeed(), "failed to create PVC %s", claim.Name)
		}
	}

	Expect(client.Create(ctx, vm)).To(Succeed(), "failed to create VirtualMachine %s/%s", vm.Namespace, vm.Name)

	if !precreatePVCs {
		for _, claim := range claims {
			Expect(client.Create(ctx, claim)).To(Succeed(), "failed to create PVC %s", claim.Name)
		}
	}
}

// deferCleanupPVCs registers a DeferCleanup node that deletes the claims.
// Diagnostics for the claims are not registered here; the node that creates
// them dumps them via pvcDumps. The VM cleanup is registered later, so it runs
// first.
func deferCleanupPVCs(
	clusterProxy framework.ClusterProxyInterface,
	claims ...*corev1.PersistentVolumeClaim) {

	client := clusterProxy.GetClient()
	DeferCleanup(func(ctx context.Context) {
		for _, claim := range claims {
			_ = client.Delete(ctx, claim)
		}
	})
}

// hardwareVMDumps returns the diagnostics for a VM with hardware attachments
// that DeferCleanupVirtualMachine does not already cover. The VM describe is
// registered by DeferCleanupVirtualMachine, so the batch attachment and the
// claims VM Operator creates for the VM are added here. Pass the result as
// extraDumps so each dump runs once, on failure, before the VM is deleted.
//
// dumpedClaims are claims whose describe is registered by the caller, such as
// pvcDumps, so they are skipped here.
func hardwareVMDumps(
	clusterProxy framework.ClusterProxyInterface,
	ns, vmName string,
	dumpedClaims ...string) []vmoperator.DumpFunc {

	return append([]vmoperator.DumpFunc{
		vmoperator.DescribeResource(clusterProxy.GetKubeconfigPath(), "batchattach", ns, vmName),
		vmoperator.CollectVMSupportBundle(clusterProxy, hardwareSpecDir, ns, vmName),
	}, vmClaimDumps(clusterProxy, ns, vmName, dumpedClaims...)...)
}

// vmClaimDumps returns a dump that describes the PVC-backed volumes of the VM
// as they are when the dump runs, except the skipped claims. VM Operator creates
// some claims after the VM exists, such as the backfilled claims for unmanaged
// disks and the claims for brownfield imports, so their names are not known
// when the VM is created.
func vmClaimDumps(
	clusterProxy framework.ClusterProxyInterface,
	ns, vmName string,
	skip ...string) []vmoperator.DumpFunc {

	return []vmoperator.DumpFunc{
		func(ctx context.Context) {
			vm := &vmopv1.VirtualMachine{}
			key := ctrlclient.ObjectKey{Namespace: ns, Name: vmName}
			if err := clusterProxy.GetClient().Get(ctx, key, vm); err != nil {
				e2eframework.Logf("failed to get VirtualMachine %s/%s for claim dumps: %v", ns, vmName, err)
				return
			}

			var claims []string
			for _, vol := range vm.Spec.Volumes {
				if vol.PersistentVolumeClaim == nil {
					continue
				}
				if name := vol.PersistentVolumeClaim.ClaimName; !slices.Contains(skip, name) {
					claims = append(claims, name)
				}
			}
			vmoperator.DescribeResources(clusterProxy.GetKubeconfigPath(), "pvc", ns, claims...)(ctx)
		},
	}
}

// pvcNames returns the names of the claims.
func pvcNames(claims []*corev1.PersistentVolumeClaim) []string {
	names := make([]string, 0, len(claims))
	for _, claim := range claims {
		names = append(names, claim.Name)
	}
	return names
}

// pvcDumps returns a single dump that describes all the claims in one kubectl
// call. Register these once, with the node that creates the claims, not with
// every VM that mounts them, so each claim is dumped once. The claims must
// share a namespace.
func pvcDumps(
	clusterProxy framework.ClusterProxyInterface,
	claims ...*corev1.PersistentVolumeClaim) []vmoperator.DumpFunc {

	if len(claims) == 0 {
		return nil
	}
	names := make([]string, 0, len(claims))
	for _, claim := range claims {
		names = append(names, claim.Name)
	}
	return []vmoperator.DumpFunc{
		vmoperator.DescribeResources(clusterProxy.GetKubeconfigPath(), "pvc", claims[0].Namespace, names...),
	}
}

// claimDumpIfUnreferenced returns a DumpFunc that describes the claim only
// when the VM does not reference it. vmClaimDumps already describes every
// claim the VM references when the dump runs, so this avoids describing a claim
// twice, while still covering a claim the VM no longer references, such as the
// original boot disk claim after it is replaced. If the VM cannot be read, the
// claim is described so it is not missed.
func claimDumpIfUnreferenced(
	clusterProxy framework.ClusterProxyInterface,
	ns, vmName, claimName string) vmoperator.DumpFunc {

	return func(ctx context.Context) {
		vm := &vmopv1.VirtualMachine{}
		key := ctrlclient.ObjectKey{Namespace: ns, Name: vmName}
		if err := clusterProxy.GetClient().Get(ctx, key, vm); err == nil {
			for _, vol := range vm.Spec.Volumes {
				if vol.PersistentVolumeClaim != nil && vol.PersistentVolumeClaim.ClaimName == claimName {
					return
				}
			}
		}
		vmoperator.DescribeResources(clusterProxy.GetKubeconfigPath(), "pvc", ns, claimName)(ctx)
	}
}

func waitForVMAndBatchAttach(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	svClusterClient ctrlclient.Client,
	vmSvcNamespace,
	vmPrefix string,
	expectedVolumes []string,
) *vmopv1.VirtualMachine {
	By("Waiting for the Virtual Machine to be created")
	vmoperator.WaitForVirtualMachineToExist(ctx, config, svClusterClient, vmSvcNamespace, vmPrefix)

	By("Waiting for the batch attachment volumes to be attached")
	csi.WaitForBatchAttachVolumesToBeAttached(ctx, config, svClusterClient, vmSvcNamespace, vmPrefix, expectedVolumes)

	By("Waiting for Virtual Machine to Power On")
	vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, vmPrefix, vmopv1.VirtualMachinePowerStateOn)

	vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmPrefix)
	Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")
	Expect(vm).ToNot(BeNil(), "VirtualMachine is nil")

	return vm
}

// getBackfilledVolumes returns a list of backfilled volume names when the "all disks are PVCs"
// capability is enabled. If the capability is not enabled, it returns an empty list.
func getBackfilledVolumes(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	svClusterClient ctrlclient.Client,
	vmSvcNamespace,
	vmName string,
	allDisksArePVCapabilityEnabled bool,
) []string {
	if !allDisksArePVCapabilityEnabled {
		return []string{}
	}

	// Wait for volume backfill, disk promotion, and registration to complete.
	conditions := []metav1.Condition{
		{
			Type:   consts.VMUnmanagedVolumesBackfilledCondition,
			Status: metav1.ConditionTrue,
		},
		{
			Type:   string(vmopv1.VirtualMachineDiskPromotionSynced),
			Status: metav1.ConditionTrue,
		},
		{
			Type:   consts.VMUnmanagedVolumesRegisteredCondition,
			Status: metav1.ConditionTrue,
		},
	}
	for _, condition := range conditions {
		vmoperator.WaitOnVirtualMachineCondition(ctx, config, svClusterClient, vmSvcNamespace, vmName, condition)
	}

	// Get the VM and extract backfilled volumes
	var backfilledVolumes []string

	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
		g.Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")

		backfilledVolumes = []string{}

		for _, vol := range vm.Spec.Volumes {
			// When VirtualMachineUnmanagedVolumesRegistered is true, all volumes should have PVC references
			g.Expect(vol.PersistentVolumeClaim).ToNot(BeNil(),
				"Volume %s should have PersistentVolumeClaim when VirtualMachineUnmanagedVolumesRegistered is true", vol.Name)

			// Backfilled volumes have removable: false
			// Removable defaults to true, so we only include volumes where it's explicitly false
			if vol.Removable != nil && !*vol.Removable {
				backfilledVolumes = append(backfilledVolumes, vol.Name)
			}
		}

		// Verify all backfilled volumes are in vm.Status.Volumes with type Managed
		for _, backfilledVolName := range backfilledVolumes {
			found := false

			for _, volStatus := range vm.Status.Volumes {
				if volStatus.Name == backfilledVolName {
					g.Expect(volStatus.Type).To(Equal(vmopv1.VolumeTypeManaged),
						"Expected backfilled volume %s to have type Managed", backfilledVolName)

					found = true

					break
				}
			}

			g.Expect(found).To(BeTrue(), "Expected backfilled volume %s to be found in vm.Status.Volumes", backfilledVolName)
		}
	}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
		Should(Succeed(), "Timed out waiting to get VirtualMachine %s and extract backfilled volumes", vmName)

	return backfilledVolumes
}

func verifyCreatedControllersCount(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	svClusterClient ctrlclient.Client,
	vmSvcNamespace,
	vmName string,
	expectedControllersCount map[vmopv1.VirtualControllerType]int,
) {
	Eventually(func(g Gomega) bool {
		vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
		if err != nil {
			e2eframework.Logf("retry due to: %v", err)
			return false
		}

		createdControllersCount := make(map[vmopv1.VirtualControllerType]int)
		for _, controller := range vm.Status.Hardware.Controllers {
			createdControllersCount[controller.Type]++
		}

		pass := true

		for controllerType, expectedCount := range expectedControllersCount {
			actualCount, ok := createdControllersCount[controllerType]
			if !ok {
				actualCount = 0
			}

			if actualCount != expectedCount {
				pass = false

				e2eframework.Logf("unexpected number of %s controllers: expected %d, got %d",
					controllerType, expectedCount, actualCount)
			}
		}

		return pass
	}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
		Should(BeTrue(), "Timed out waiting for VirtualMachines %s to be updated", vmName)
}

// addSharedMultiWriterDisk cold-adds a ParaVirtual SCSI controller with
// physical bus sharing (bus 1) and a 10 MB multi-writer shared disk backed by
// storagePolicyID to vm. The VM must be powered off; multi-writer shared disks
// require a cold reconfigure to avoid "Incompatible device backing" errors.
func addSharedMultiWriterDisk(ctx context.Context, vm *object.VirtualMachine, storagePolicyID string) error {
	var moVM mo.VirtualMachine
	if err := vm.Properties(ctx, vm.Reference(), []string{"config.hardware.device", "datastore"}, &moVM); err != nil {
		return err
	}

	Expect(moVM.Datastore).ToNot(BeEmpty(), "VM has no datastores")
	datastoreRef := moVM.Datastore[0]

	sharedScsiController := &vimtypes.ParaVirtualSCSIController{
		VirtualSCSIController: vimtypes.VirtualSCSIController{
			SharedBus: vimtypes.VirtualSCSISharingPhysicalSharing,
			VirtualController: vimtypes.VirtualController{
				BusNumber: 1,
				VirtualDevice: vimtypes.VirtualDevice{
					Key: -1,
				},
			},
		},
	}

	sharedDisk := &vimtypes.VirtualDisk{
		VirtualDevice: vimtypes.VirtualDevice{
			Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
				DiskMode: string(vimtypes.VirtualDiskModePersistent),
				Sharing:  string(vimtypes.VirtualDiskSharingSharingMultiWriter),
				VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
					Datastore: &datastoreRef,
				},
			},
			ControllerKey: sharedScsiController.Key,
			UnitNumber:    vimtypes.NewInt32(0),
		},
		CapacityInBytes: 10 * 1024 * 1024,
	}

	configSpec := vimtypes.VirtualMachineConfigSpec{
		DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
			&vimtypes.VirtualDeviceConfigSpec{
				Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
				Device:    sharedScsiController,
			},
			// EZT (Eager Zeroed Thick) allocation avoids "Incompatible device backing"
			// errors that occur with thin provisioning on multi-writer shared disks.
			&vimtypes.VirtualDeviceConfigSpec{
				Operation:     vimtypes.VirtualDeviceConfigSpecOperationAdd,
				FileOperation: vimtypes.VirtualDeviceConfigSpecFileOperationCreate,
				Device:        sharedDisk,
				Profile: []vimtypes.BaseVirtualMachineProfileSpec{
					&vimtypes.VirtualMachineDefinedProfileSpec{
						ProfileId: storagePolicyID,
					},
				},
			},
		},
		ExtraConfig: []vimtypes.BaseOptionValue{
			&vimtypes.OptionValue{
				Key:   "test.shared.disk.import",
				Value: "true",
			},
		},
	}

	task, err := vm.Reconfigure(ctx, configSpec)
	if err != nil {
		return err
	}
	return task.Wait(ctx)
}

// imageBootDiskCapacity returns the capacity of the boot disk of the image.
func imageBootDiskCapacity(
	ctx context.Context,
	client ctrlclient.Client,
	ns, imageName string) resource.Quantity {

	GinkgoHelper()

	vmi := &vmopv1.VirtualMachineImage{}
	Expect(client.Get(ctx, ctrlclient.ObjectKey{Namespace: ns, Name: imageName}, vmi)).To(Succeed())
	Expect(vmi.Status.Disks).ToNot(BeEmpty(), "image %s has no disks", imageName)

	limit := vmi.Status.Disks[0].Limit
	Expect(limit).ToNot(BeNil(), "image %s boot disk has no limit", imageName)

	return limit.DeepCopy()
}

// extendedBootDiskCapacity returns a capacity 1Gi larger than the boot disk of
// the image.
func extendedBootDiskCapacity(
	ctx context.Context,
	client ctrlclient.Client,
	ns, imageName string) resource.Quantity {

	GinkgoHelper()

	capacity := imageBootDiskCapacity(ctx, client, ns, imageName)
	capacity.Add(resource.MustParse("1Gi"))
	return capacity
}

// isLinkedClone returns true if the disk has a parent.
func isLinkedClone(disk *vimtypes.VirtualDisk) bool {
	b, ok := disk.Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo)
	return ok && b.Parent != nil
}

// bootDiskCapacityVM is a VM used to test spec.advanced.bootDiskCapacity.
type bootDiskCapacityVM struct {
	config           *e2eConfig.E2EConfig
	client           ctrlclient.Client
	vimClient        *vim25.Client
	clusterResources *e2eConfig.Resources
	clusterProxy     framework.ClusterProxyInterface
	namespace        string
	name             string
	imageName        string
	className        string
	skipCleanup      bool

	// imageCapacity is the capacity of the boot disk of the image.
	imageCapacity resource.Quantity

	// desiredCapacity is the image capacity plus 1Gi.
	desiredCapacity resource.Quantity
}

// createPoweredOnVM creates a powered on VM from the image with
// spec.advanced.bootDiskCapacity set to the desired capacity.
func (b *bootDiskCapacityVM) createPoweredOnVM(ctx context.Context) {
	GinkgoHelper()

	vm := &vmopv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{Name: b.name, Namespace: b.namespace},
		Spec: vmopv1.VirtualMachineSpec{
			ClassName:    b.className,
			ImageName:    b.imageName,
			StorageClass: b.clusterResources.StorageClassName,
			PowerState:   vmopv1.VirtualMachinePowerStateOn,
			Advanced: &vmopv1.VirtualMachineAdvancedSpec{
				BootDiskCapacity: &b.desiredCapacity,
			},
		},
	}

	By("Creating the Virtual Machine")
	vmoperator.DeferCleanupVirtualMachine(b.config, b.client, b.clusterProxy.GetKubeconfigPath(), b.namespace, b.name, b.skipCleanup,
		vmoperator.CollectVMSupportBundle(b.clusterProxy, hardwareSpecDir, b.namespace, b.name))
	Expect(b.client.Create(ctx, vm)).To(Succeed(), "failed to create VM %s", b.name)
}

// createPoweredOffVM creates a powered off VM from the image without
// spec.advanced.bootDiskCapacity and waits for it to be created.
func (b *bootDiskCapacityVM) createPoweredOffVM(
	ctx context.Context,
	mode vmopv1.VirtualMachinePromoteDisksMode) {

	GinkgoHelper()

	vm := &vmopv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{Name: b.name, Namespace: b.namespace},
		Spec: vmopv1.VirtualMachineSpec{
			ClassName:    b.className,
			ImageName:    b.imageName,
			StorageClass: b.clusterResources.StorageClassName,
			PowerState:   vmopv1.VirtualMachinePowerStateOff,

			PromoteDisksMode: mode,
		},
	}

	By("Creating the powered off Virtual Machine without spec.advanced.bootDiskCapacity")
	vmoperator.DeferCleanupVirtualMachine(b.config, b.client, b.clusterProxy.GetKubeconfigPath(), b.namespace, b.name, b.skipCleanup,
		vmoperator.CollectVMSupportBundle(b.clusterProxy, hardwareSpecDir, b.namespace, b.name))
	Expect(b.client.Create(ctx, vm)).To(Succeed(), "failed to create VM %s", b.name)
	vmoperator.WaitForVirtualMachineToExist(ctx, b.config, b.client, b.namespace, b.name)
	vmoperator.WaitForVirtualMachineConditionCreated(ctx, b.config, b.client, b.namespace, b.name)
	vmoperator.WaitForVirtualMachinePowerState(ctx, b.config, b.client, b.namespace, b.name, vmopv1.VirtualMachinePowerStateOff)
}

// createPoweredOffVMWithCapacity creates a powered off VM from the image with
// spec.advanced.bootDiskCapacity set to the desired capacity and waits for it
// to be created.
func (b *bootDiskCapacityVM) createPoweredOffVMWithCapacity(ctx context.Context) {
	GinkgoHelper()

	vm := &vmopv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{Name: b.name, Namespace: b.namespace},
		Spec: vmopv1.VirtualMachineSpec{
			ClassName:    b.className,
			ImageName:    b.imageName,
			StorageClass: b.clusterResources.StorageClassName,
			PowerState:   vmopv1.VirtualMachinePowerStateOff,
			Advanced: &vmopv1.VirtualMachineAdvancedSpec{
				BootDiskCapacity: &b.desiredCapacity,
			},
		},
	}

	By("Creating the powered off Virtual Machine with spec.advanced.bootDiskCapacity")
	vmoperator.DeferCleanupVirtualMachine(b.config, b.client, b.clusterProxy.GetKubeconfigPath(), b.namespace, b.name, b.skipCleanup,
		vmoperator.CollectVMSupportBundle(b.clusterProxy, hardwareSpecDir, b.namespace, b.name))
	Expect(b.client.Create(ctx, vm)).To(Succeed(), "failed to create VM %s", b.name)
	vmoperator.WaitForVirtualMachineToExist(ctx, b.config, b.client, b.namespace, b.name)
	vmoperator.WaitForVirtualMachineConditionCreated(ctx, b.config, b.client, b.namespace, b.name)
	vmoperator.WaitForVirtualMachinePowerState(ctx, b.config, b.client, b.namespace, b.name, vmopv1.VirtualMachinePowerStateOff)
}

// setDesiredCapacity sets spec.advanced.bootDiskCapacity on the VM to the
// desired capacity.
func (b *bootDiskCapacityVM) setDesiredCapacity(ctx context.Context) {
	GinkgoHelper()

	By("Setting spec.advanced.bootDiskCapacity")
	// Only set the scalar field in place. Replacing spec.advanced wholesale
	// would make the merge patch delete sibling fields such as
	// spec.advanced.extraConfig, which the schema-upgrade backfill populates.
	// A scalar-only patch needs no optimistic lock.
	Expect(vmoperator.PatchVirtualMachineWithRetry(ctx, b.client, b.namespace, b.name, func(vm *vmopv1.VirtualMachine) error {
		if vm.Spec.Advanced == nil {
			vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{}
		}
		vm.Spec.Advanced.BootDiskCapacity = &b.desiredCapacity
		return nil
	})).To(Succeed())
}

// powerOnWithPromoteDisksMode sets the disk promotion mode and powers on the
// VM.
func (b *bootDiskCapacityVM) powerOnWithPromoteDisksMode(
	ctx context.Context,
	mode vmopv1.VirtualMachinePromoteDisksMode) {

	GinkgoHelper()

	By("Powering on the Virtual Machine with promoteDisksMode " + string(mode))
	Expect(vmoperator.PatchVirtualMachineWithRetry(ctx, b.client, b.namespace, b.name, func(vm *vmopv1.VirtualMachine) error {
		vm.Spec.PromoteDisksMode = mode
		vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
		return nil
	})).To(Succeed())
}

// vCenterBootDisk returns the first disk of the VM in vCenter.
func (b *bootDiskCapacityVM) vCenterBootDisk(
	g Gomega,
	ctx context.Context,
	vm *vmopv1.VirtualMachine) *vimtypes.VirtualDisk {

	GinkgoHelper()

	g.Expect(vm.Status.UniqueID).ToNot(BeEmpty())

	var moVM mo.VirtualMachine
	vcVM := object.NewVirtualMachine(b.vimClient, vimtypes.ManagedObjectReference{
		Type:  "VirtualMachine",
		Value: vm.Status.UniqueID,
	})
	g.Expect(vcVM.Properties(ctx, vcVM.Reference(), []string{"config.hardware.device"}, &moVM)).To(Succeed())
	g.Expect(moVM.Config).ToNot(BeNil())

	for _, d := range moVM.Config.Hardware.Device {
		if disk, ok := d.(*vimtypes.VirtualDisk); ok {
			return disk
		}
	}

	g.Expect(false).To(BeTrue(), "VM has no disks in vCenter")
	return nil
}

// createVMWithCapacitySetDuringSnapshot creates a powered off linked-clone VM
// with a snapshot, and sets spec.advanced.bootDiskCapacity while the VM has the
// snapshot. To do this it creates the VM with disk promotion disabled and no
// capacity, takes a snapshot, and sets the capacity. The snapshot is kept. The
// spec is skipped if the boot disk is not a linked clone, ie. Fast Deploy is
// not used.
//
// NOTE: The snapshot is not deleted because vmop-4398 must be fixed first. A
// snapshot of a linked clone makes the snapshot delta disk register as a PVC
// that stays Pending, and the deleted snapshot then stays on the CSI finalizer
// cns.vmware.com/syncvolume. Once vmop-4398 is fixed, use deleteSnapshot to
// cover the scenario where the snapshot is removed before power on.
func (b *bootDiskCapacityVM) createVMWithCapacitySetDuringSnapshot(ctx context.Context) {
	GinkgoHelper()

	b.createPoweredOffVM(ctx, vmopv1.VirtualMachinePromoteDisksModeDisabled)

	vm, err := utils.GetVirtualMachine(ctx, b.client, b.namespace, b.name)
	Expect(err).NotTo(HaveOccurred())
	if !isLinkedClone(b.vCenterBootDisk(Default, ctx, vm)) {
		Skip("the boot disk is not a linked clone, Fast Deploy is not used")
	}

	By("Taking a snapshot of the Virtual Machine")
	snapshotName := b.name + "-snap"
	snapshot := &vmopv1.VirtualMachineSnapshot{
		ObjectMeta: metav1.ObjectMeta{Name: snapshotName, Namespace: b.namespace},
		Spec:       vmopv1.VirtualMachineSnapshotSpec{VMName: b.name},
	}
	Expect(b.client.Create(ctx, snapshot)).To(Succeed(), "failed to create snapshot %s", snapshotName)
	DeferCleanup(func() {
		if !b.skipCleanup {
			Expect(ctrlclient.IgnoreNotFound(utils.DeleteVirtualMachineSnapshot(ctx, b.client, b.namespace, snapshotName))).To(Succeed())
		}
	})
	vmoperator.VerifyVirtualMachineSnapshotCondition(ctx, b.config, b.client, b.namespace, snapshotName,
		vmopv1.VirtualMachinePowerStateOff, false, []vmopv1.VirtualMachineSnapshotReference{})

	b.setDesiredCapacity(ctx)

	By("Verifying the boot disk does not change while the VM has a snapshot")
	Consistently(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, b.client, b.namespace, b.name)
		g.Expect(err).NotTo(HaveOccurred())

		g.Expect(vm.Status.PowerState).To(Equal(vmopv1.VirtualMachinePowerStateOff))
		g.Expect(b.vCenterBootDisk(g, ctx, vm).CapacityInBytes).To(Equal(b.imageCapacity.Value()))
	}, b.config.GetIntervals("default", "consistent-virtual-machine-condition")...).Should(Succeed())

}

// deleteSnapshot deletes the snapshot taken by
// createVMWithCapacitySetDuringSnapshot and waits until it is gone.
//
// NOTE: This is only used by the pending specs. It cannot pass until vmop-4398
// is fixed, since the snapshot stays on the CSI finalizer
// cns.vmware.com/syncvolume.
func (b *bootDiskCapacityVM) deleteSnapshot(ctx context.Context) {
	GinkgoHelper()

	snapshotName := b.name + "-snap"

	By("Deleting the snapshot")
	Expect(utils.DeleteVirtualMachineSnapshot(ctx, b.client, b.namespace, snapshotName)).To(Succeed())
	Eventually(func(g Gomega) {
		_, err := utils.GetVirtualMachineSnapshot(ctx, b.client, b.namespace, snapshotName)
		g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
	}, b.config.GetIntervals("default", "wait-virtual-machine-snapshot-deletion")...).Should(Succeed())
}

// verifyLinkedCloneAtImageSize verifies the boot disk stays a linked clone at
// the image size, and that no volume has a PVC.
func (b *bootDiskCapacityVM) verifyLinkedCloneAtImageSize(ctx context.Context) {
	GinkgoHelper()

	By("Verifying the boot disk is still a linked clone at the image size, without a PVC")
	Consistently(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, b.client, b.namespace, b.name)
		g.Expect(err).NotTo(HaveOccurred())

		disk := b.vCenterBootDisk(g, ctx, vm)
		g.Expect(isLinkedClone(disk)).To(BeTrue())
		g.Expect(disk.CapacityInBytes).To(Equal(b.imageCapacity.Value()))

		for _, v := range vm.Spec.Volumes {
			g.Expect(v.PersistentVolumeClaim).To(BeNil(), "volume %s has a PVC", v.Name)
		}
	}, b.config.GetIntervals("default", "consistent-virtual-machine-condition")...).Should(Succeed())
}

// findMultiDiskImage returns the name of an image in the namespace that has
// more than one disk. The spec is skipped if there is no such image.
func findMultiDiskImage(
	ctx context.Context,
	client ctrlclient.Client,
	ns string) string {

	GinkgoHelper()

	images, err := utils.ListVirtualMachineImagesWithOptions(ctx, client, []ctrlclient.ListOption{ctrlclient.InNamespace(ns)})
	Expect(err).NotTo(HaveOccurred())

	for _, img := range images.Items {
		if len(img.Status.Disks) > 1 {
			return img.Name
		}
	}

	Skip("no VirtualMachineImage with more than one disk in the namespace")
	return ""
}

// isClassicVolume returns true if the volume is classic, ie. not a PVC.
func isClassicVolume(v vmopv1.VirtualMachineVolumeStatus) bool {
	return v.Type == vmopv1.VolumeTypeClassic
}

// expectBootTraceExtraConfig fails the spec unless the VirtualMachine's vSphere
// VM has each key of vmservice.BootTraceExtraConfig with its value.
func expectBootTraceExtraConfig(
	ctx context.Context,
	vimClient *vim25.Client,
	k8sClient ctrlclient.Client,
	namespace, name string) {

	GinkgoHelper()

	vcVM := vcVMForVM(ctx, k8sClient, vimClient, namespace, name)
	var moVM mo.VirtualMachine
	Expect(vcVM.Properties(ctx, vcVM.Reference(),
		[]string{"config.extraConfig"}, &moVM)).
		To(Succeed(), "failed to get the extraConfig of VM %s", name)
	Expect(moVM.Config).ToNot(BeNil(), "VM %s has no config", name)

	extraConfig := object.OptionValueList(moVM.Config.ExtraConfig).StringMap()
	for key, value := range vmservice.BootTraceExtraConfig {
		Expect(extraConfig).To(HaveKeyWithValue(key, value),
			"VM %s lacks a boot trace key", name)
	}
}

func VMHardwareSpec(ctx context.Context, inputGetter func() VMHardwareSpecInput) {
	const (
		specName              = "vm-hardware"
		eztStorageProfileName = "vmservice-ezt-storage-profile"
		isoImageDisplayName   = "ubuntu-24.04-live-server-amd64"
	)

	var (
		input                          VMHardwareSpecInput
		vmSvcNamespace                 string
		config                         *e2eConfig.E2EConfig
		clusterProxy                   *common.VMServiceClusterProxy
		svClusterClient                ctrlclient.Client
		clusterResources               *e2eConfig.Resources
		vCenterClient                  *vim25.Client
		wcpClient                      wcp.WorkloadManagementAPI
		vmName                         string
		isoSupportFSSEnabled           bool
		allDisksArePVCapabilityEnabled bool
		linuxVMIName                   string
		eztStoragePolicyID             string
		bootTraceClassName             string
	)

	Context("VMs with attached hardware", Ordered, func() {
		BeforeAll(func() {
			input = inputGetter()
			Expect(input.Config).ToNot(BeNil(),
				"Invalid argument. input.E2EConfig can't be nil when calling %s spec", specName)
			Expect(input.Config.InfraConfig).ToNot(BeNil(),
				"Invalid argument. input.E2EConfig.InfraConfig can't be nil when calling %s spec", specName)
			Expect(input.Config.InfraConfig.ManagementClusterConfig).ToNot(BeNil(),
				"Invalid argument. input.E2EConfig.InfraConfig.ManagementClusterConfig can't be nil when calling %s spec",
				specName)
			clusterResources = input.Config.InfraConfig.ManagementClusterConfig.Resources

			Expect(os.MkdirAll(input.ArtifactFolder, 0755)).To(Succeed(),
				"Invalid argument. input.ArtifactFolder can't be created for %s spec", specName)
			hardwareSpecDir = filepath.Join(input.ArtifactFolder, specName)

			Expect(input.ClusterProxy).ToNot(BeNil(),
				"Invalid argument. input.SVClusterProxy can't be nil when calling %s spec", specName)

			Expect(input.WCPNamespaceName).ToNot(BeEmpty(),
				"Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", specName)
			vmSvcNamespace = input.WCPNamespaceName

			config = input.Config

			wcpClient = input.WCPClient
			kubeconfigPath := input.ClusterProxy.GetKubeconfigPath()

			clusterProxy = input.ClusterProxy.(*common.VMServiceClusterProxy)
			svClusterClient = clusterProxy.GetClient()

			cancelPodWatches := framework.WatchPodLogsAndEventsInNamespaces(ctx, []string{config.GetVariable("VMOPNamespace")}, clusterProxy.GetRESTConfig(), hardwareSpecDir)
			DeferCleanup(cancelPodWatches)

			linuxImageDisplayName := vmservice.GetDefaultImageDisplayName(clusterResources)

			linuxVMIName = vmoperator.WaitForVirtualMachineImageName(ctx, &config.Config, svClusterClient, vmSvcNamespace, linuxImageDisplayName)

			isoSupportFSSEnabled = utils.IsFssEnabled(ctx,
				svClusterClient,
				config.GetVariable("VMOPNamespace"),
				config.GetVariable("VMOPDeploymentName"),
				config.GetVariable("VMOPManagerCommand"),
				config.GetVariable("EnvFSSIsoSupport"),
			)

			allDisksArePVCapabilityEnabled = config.SupervisorCapabilities[consts.AllDisksArePVCapabilityName]

			// vCenterClient is shared with the specs in this container, and several of
			// them reassign it with their own client. This client is only used in this
			// BeforeAll. Its logout is registered with the client value captured here,
			// so it still logs out correctly after the variable is overwritten, but the
			// session stays open until the container finishes rather than ending here.
			vCenterClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, kubeconfigPath)

			By("Creating EZT storage policy for multi-writer PVCs")
			// Get the base WCP storage class to extract its policy ID.
			storageClass := storagev1.StorageClass{}
			Expect(svClusterClient.Get(ctx, ctrlclient.ObjectKey{Name: clusterResources.StorageClassName}, &storageClass)).
				To(Succeed(), "Failed to get storage class %s", clusterResources.StorageClassName)

			basePolicyID := storageClass.Parameters["storagePolicyID"]
			Expect(basePolicyID).NotTo(BeEmpty(), "Storage class %s does not have storagePolicyID parameter",
				clusterResources.StorageClassName)

			// Create or get the EZT storage policy.
			var err error
			eztStoragePolicyID, err = vcenter.GetOrCreateEZTStoragePolicy(ctx, vCenterClient, eztStorageProfileName,
				basePolicyID)
			Expect(err).ShouldNot(HaveOccurred(), "Failed to create EZT storage policy")
			Expect(eztStoragePolicyID).ShouldNot(BeEmpty(), "EZT storage policy ID is empty")
			e2eframework.Logf("EZT storage policy created/found with ID: %s", eztStoragePolicyID)

			By("Configure namespace with EZT storage policy")

			details, err := wcpClient.GetNamespace(vmSvcNamespace)
			Expect(err).NotTo(HaveOccurred(), "Failed to get namespace %s", vmSvcNamespace)

			// Check if EZT policy is already in the namespace
			policyExists := slices.ContainsFunc(details.VMStorageSpec, func(spec wcp.StorageSpec) bool {
				return spec.Policy == eztStoragePolicyID
			})

			if !policyExists {
				details.VMStorageSpec = append(details.VMStorageSpec, wcp.StorageSpec{Policy: eztStoragePolicyID})
				Expect(wcpClient.SetNamespaceStorageSpecs(vmSvcNamespace, details.VMStorageSpec)).
					Should(Succeed(), "Failed to set storage specs for namespace %s", vmSvcNamespace)
				wcp.WaitForNamespaceReady(wcpClient, vmSvcNamespace)
				e2eframework.Logf("EZT storage policy added to namespace %s", vmSvcNamespace)
			} else {
				e2eframework.Logf("EZT storage policy already exists in namespace %s", vmSvcNamespace)
			}

			By("Ensure EZT storage class is available in namespace")

			podVMOnStretchedSupervisorEnabled := utils.IsFssEnabled(ctx, svClusterClient,
				config.GetVariable("VMOPNamespace"),
				config.GetVariable("VMOPDeploymentName"),
				config.GetVariable("VMOPManagerCommand"),
				config.GetVariable("EnvFSSPodVMOnStretchedSupervisor"))
			utils.EnsureStorageClassInNamespace(ctx, svClusterClient, vmSvcNamespace,
				eztStorageProfileName, podVMOnStretchedSupervisorEnabled, *config)
			e2eframework.Logf(
				"EZT storage class %s is available in namespace %s",
				eztStorageProfileName, vmSvcNamespace,
			)

			skipper.SkipUnlessInfraIs(config.InfraConfig.InfraName, consts.WCP)
			skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.SharedDisksCapabilityName)

			By("Creating the VM class that turns on the boot trace")
			bootTraceClassName = "e2etest-vmclass-config-boottrace-" +
				capiutil.RandomString(4)
			Expect(wcpClient.CreateVMClass(
				vmservice.CreateSpecE2eVMClassBootTrace(bootTraceClassName))).
				To(Succeed(),
					"failed to create VM class %s", bootTraceClassName)
			DeferCleanup(vmservice.VerifyVMClassDeletion,
				wcpClient, bootTraceClassName)
			Expect(vmservice.EnsureNamespaceHasAccess(wcpClient,
				bootTraceClassName, vmSvcNamespace)).
				To(Succeed(),
					"failed to give namespace %s access to VM class %s",
					vmSvcNamespace, bootTraceClassName)
		})

		BeforeEach(func() {
			vmName = fmt.Sprintf("%s-%s", specName, capiutil.RandomString(4))
		})

		DescribeTable("Virtual Machine with PVCs Power On",
			func(specGetter func() testSpec) {
				spec := specGetter()

				createHardwareVMWithPVCs(ctx, config, clusterProxy, manifestbuilders.VirtualMachineParams{
					Namespace:        vmSvcNamespace,
					Name:             vmName,
					ImageName:        linuxVMIName,
					VMClassName:      bootTraceClassName,
					StorageClassName: clusterResources.StorageClassName,
					PVCs:             spec.pvcs,
					Hardware:         &spec.hardware,
				}, spec.precreatePVCs)

				By("Waiting for the VirtualMachine to be created")

				volumeNames := make([]string, len(spec.pvcs))
				for i, pvc := range spec.pvcs {
					volumeNames[i] = pvc.VolumeName
				}
				// Get backfilled volumes and add them to volumeNames
				backfilledVolumes := getBackfilledVolumes(ctx, config, svClusterClient, vmSvcNamespace, vmName, allDisksArePVCapabilityEnabled)
				volumeNames = append(volumeNames, backfilledVolumes...)
				vm := waitForVMAndBatchAttach(ctx, config, svClusterClient, vmSvcNamespace, vmName, volumeNames)

				By("Waiting on virtual machine conditions to become true")

				conditions := []metav1.Condition{
					{
						Type:   "VirtualMachineHardwareControllersVerified",
						Status: metav1.ConditionTrue,
					},
					{
						Type:   "VirtualMachineHardwareDeviceConfigVerified",
						Status: metav1.ConditionTrue,
					},
					{
						Type:   "VirtualMachineHardwareVolumesVerified",
						Status: metav1.ConditionTrue,
					},
				}

				for _, condition := range conditions {
					vmoperator.WaitOnVirtualMachineCondition(ctx, config, svClusterClient, vmSvcNamespace, vmName, condition)
				}

				statusControllerDevices := make(map[vmopv1.VirtualControllerType]map[int32]int)
				for _, controller := range vm.Status.Hardware.Controllers {
					if _, ok := statusControllerDevices[controller.Type]; !ok {
						statusControllerDevices[controller.Type] = make(map[int32]int)
					}

					statusControllerDevices[controller.Type][controller.BusNumber] = len(controller.Devices)
				}

				By("verifying 2 IDE controllers")
				// The mutation webhook always creates 2 IDE controllers.
				Expect(statusControllerDevices[vmopv1.VirtualControllerTypeIDE]).To(HaveLen(2), "Expected 2 IDE controllers")

				By("verifying explicit controllers")

				expectedScsiControllerDevicesCount := 0
				expectedDeviceCount := make(map[vmopv1.VirtualControllerType]map[int32]int)

				for _, pvc := range spec.pvcs {
					if pvc.ControllerType == nil || pvc.ControllerBusNumber == nil {
						// Unassigned PVCs are attached to SCSI controllers.
						expectedScsiControllerDevicesCount++
						continue
					}

					if *pvc.ControllerType == vmopv1.VirtualControllerTypeSCSI {
						expectedScsiControllerDevicesCount++
					}

					if _, ok := expectedDeviceCount[*pvc.ControllerType]; !ok {
						expectedDeviceCount[*pvc.ControllerType] = make(map[int32]int)
					}

					expectedDeviceCount[*pvc.ControllerType][*pvc.ControllerBusNumber]++
				}

				for controllerType, busNumberToDeviceCount := range expectedDeviceCount {
					for busNumber, deviceCount := range busNumberToDeviceCount {
						devices, ok := statusControllerDevices[controllerType][busNumber]
						Expect(ok).To(BeTrue(), "Expected controller %s:%d to be found in status",
							controllerType, busNumber)
						Expect(devices).To(BeNumerically(">=", deviceCount),
							"Expected at least %d devices for controller %s:%d in status, got %d",
							deviceCount, controllerType, busNumber, devices)
					}
				}

				totalStatusScsiControllerDevicesCount := 0

				for _, controller := range vm.Status.Hardware.Controllers {
					if controller.Type == vmopv1.VirtualControllerTypeSCSI {
						totalStatusScsiControllerDevicesCount += len(controller.Devices)
					}
				}

				By("verifying implicit PVCs are attached to the SCSI controller")
				// We check for greater than or equal because the image may have additional devices.
				Expect(totalStatusScsiControllerDevicesCount).To(BeNumerically(">=", expectedScsiControllerDevicesCount),
					"Expected at least %d devices for SCSI controller in status, got %d",
					expectedScsiControllerDevicesCount, totalStatusScsiControllerDevicesCount)

				By("verifying the volume fields")

				expectedVolumes := make(map[string]manifestbuilders.PVC)
				for _, pvc := range spec.pvcs {
					expectedVolumes[pvc.VolumeName] = pvc
				}

				Eventually(func(g Gomega) {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
					g.Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")

					bootDiskFound := false

					for _, pvc := range vm.Status.Volumes {
						g.Expect(pvc.DiskUUID).To(Not(BeEmpty()), "Expected volume %s to have a disk UUID", pvc.Name)
						g.Expect(pvc.Name).To(Not(BeEmpty()), "Expected volume name to be not empty")
						g.Expect(pvc.Attached).To(BeTrue(), "Expected volume %s to be attached", pvc.Name)
						g.Expect(pvc.ControllerType).To(Not(BeEmpty()), "Expected volume %s to have a controller type", pvc.Name)
						g.Expect(pvc.ControllerBusNumber).To(Not(BeNil()), "Expected volume %s to have a controller bus number", pvc.Name)
						g.Expect(pvc.UnitNumber).To(Not(BeNil()), "Expected volume %s to have a unit number", pvc.Name)

						g.Expect(pvc.Limit).To(Not(BeNil()), "Expected volume %s to have a limit", pvc.Name)
						_, ok := pvc.Limit.AsInt64()
						g.Expect(ok).To(BeTrue(), "Expected volume %s to have a limit", pvc.Name)

						g.Expect(pvc.Requested).To(Not(BeNil()), "Expected volume %s to have a requested", pvc.Name)
						_, ok = pvc.Requested.AsInt64()
						g.Expect(ok).To(BeTrue(), "Expected volume %s to have a requested", pvc.Name)

						g.Expect(pvc.Used).To(Not(BeNil()), "Expected volume %s to have a used", pvc.Name)
						_, ok = pvc.Used.AsInt64()
						g.Expect(ok).To(BeTrue(), "Expected volume %s to have a used", pvc.Name)

						expectedPvc, ok := expectedVolumes[pvc.Name]

						if *pvc.ControllerBusNumber == 0 && *pvc.UnitNumber == 0 {
							bootDiskFound = true

							if allDisksArePVCapabilityEnabled {
								g.Expect(pvc.Type).To(Equal(vmopv1.VolumeTypeManaged),
									"Expected volume %s to have a type of %s", pvc.Name, vmopv1.VolumeTypeManaged)
							} else {
								// boot disk is not expect going to be in the manifest.
								g.Expect(pvc.Type).To(Equal(vmopv1.VolumeTypeClassic),
									"Expected volume %s to have a type of %s", pvc.Name, vmopv1.VolumeTypeClassic)
							}
						} else {
							g.Expect(ok).To(BeTrue(), "Expected volume %s to be found in expected volumes", pvc.Name)
							g.Expect(pvc.Type).To(Equal(vmopv1.VolumeTypeManaged),
								"Expected volume %s to have a type of %s", pvc.Name, vmopv1.VolumeTypeManaged)

							if expectedPvc.ControllerType != nil {
								g.Expect(pvc.ControllerType).To(Equal(*expectedPvc.ControllerType),
									"Expected volume %s to have a controller type of %s", pvc.Name, *expectedPvc.ControllerType)
							}

							if expectedPvc.ControllerBusNumber != nil {
								g.Expect(pvc.ControllerBusNumber).To(Equal(expectedPvc.ControllerBusNumber),
									"Expected volume %s to have a controller bus number of %d", pvc.Name, *expectedPvc.ControllerBusNumber)
							}

							if expectedPvc.UnitNumber != nil {
								g.Expect(pvc.UnitNumber).To(Equal(expectedPvc.UnitNumber),
									"Expected volume %s to have a unit number of %d", pvc.Name, *expectedPvc.UnitNumber)
							}
						}
					}

					g.Expect(bootDiskFound).To(BeTrue(), "Expected boot disk to be found")
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed(), "Timed out waiting for the volume fields to be updated")
			},
			Entry("create a virtual machine with a single PVC", Label("smoke"), func() testSpec {
				return testSpec{
					pvcs: createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
						StorageClassName: clusterResources.StorageClassName,
					}, 1),
				}
			}),
			Entry("create a virtual machine with a combination of placements, controller types, and sharing modes", func() testSpec {
				pvcs := []manifestbuilders.PVC{}

				// We are adding 5 PVCs without explicit assignment.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
				}, 5)...)

				// We are adding a PVC with a persistent disk mode.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
					DiskMode:         ptr.To(string(vmopv1.VolumeDiskModePersistent)),
				}, 1)...)

				// We are adding a PVC with a independent persistent disk mode.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
					DiskMode:         ptr.To(string(vmopv1.VolumeDiskModeIndependentPersistent)),
				}, 1)...)

				// We are adding a PVC with a independent non persistent disk mode.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
					DiskMode:         ptr.To(string(vmopv1.VolumeDiskModeIndependentNonPersistent)),
				}, 1)...)

				// We are adding a PVC with a non persistent disk mode.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
					DiskMode:         ptr.To(string(vmopv1.VolumeDiskModeNonPersistent)),
				}, 1)...)

				// We are adding a PVC explicitly assigned to a SCSI:1:1.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName:    clusterResources.StorageClassName,
					ControllerType:      ptr.To(vmopv1.VirtualControllerTypeSCSI),
					ControllerBusNumber: ptr.To(int32(1)),
					UnitNumber:          ptr.To(int32(1)),
				}, 1)...)

				// We are adding a PVC explicitly assigned to SCSI:1 and without a unit number.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName:    clusterResources.StorageClassName,
					ControllerType:      ptr.To(vmopv1.VirtualControllerTypeSCSI),
					ControllerBusNumber: ptr.To(int32(1)),
				}, 1)...)

				// TODO(Faisal A): Enable this after fixing the issues with the NVME controller status.
				// We are adding a PVC explicitly assigned to NVME:1 and without a unit number.
				// pvcs = append(pvcs, createPvcsFromSpec(input, vmPrefix, manifestbuilders.PVC{
				// 	StorageClassName:    clusterResources.StorageClassName,
				// 	ControllerType:      ptr.To(vmopv1.VirtualControllerTypeNVME),
				// 	ControllerBusNumber: ptr.To(int32(1)),
				// }, 1)...)

				// // We are adding a PVC explicitly assigned to SATA:1 and without a unit number.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName:    clusterResources.StorageClassName,
					ControllerType:      ptr.To(vmopv1.VirtualControllerTypeSATA),
					ControllerBusNumber: ptr.To(int32(1)),
				}, 1)...)

				return testSpec{
					pvcs: pvcs,
					hardware: vmopv1.VirtualMachineHardwareSpec{
						SCSIControllers: []vmopv1.SCSIControllerSpec{
							{
								BusNumber: 1,
								Type:      vmopv1.SCSIControllerTypeParaVirtualSCSI,
							},
							{
								BusNumber: 2,
								Type:      vmopv1.SCSIControllerTypeParaVirtualSCSI,
							},
							{
								BusNumber:   3,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModePhysical,
							},
						},
						NVMEControllers: []vmopv1.NVMEControllerSpec{
							{
								BusNumber: 1,
							},
						},
						SATAControllers: []vmopv1.SATAControllerSpec{
							{
								BusNumber: 1,
							},
						},
					},
				}
			}),
			Entry("create a virtual machine with a combination of placements, controller types, and sharing modes with ezt", func() testSpec {
				// PVCs must exist before the VM is created, otherwise the
				// validation webhook skips PVC-dependent checks (e.g. the
				// ReadWriteMany/MultiWriter sharing-mode combinations and the
				// OracleRAC/MicrosoftWSFC application-type checks below).
				vCenterClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, clusterProxy.GetKubeconfigPath())

				isVSANEnabled, err := vcenter.IsVSANEnabledCluster(ctx, vCenterClient, clusterProxy.GetKubeconfigPath())
				Expect(err).ToNot(HaveOccurred())
				isVSANDEnabled, err := vcenter.IsVSANDEnabledCluster(ctx, vCenterClient, clusterProxy.GetKubeconfigPath())
				Expect(err).ToNot(HaveOccurred())

				if isVSANDEnabled || isVSANEnabled {
					Skip("Skipping EZT storage profile tests as VSAN Datastore is present")
				}

				pvcs := []manifestbuilders.PVC{}

				// We are adding 5 PVCs without explicit assignment.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
				}, 5)...)

				// We are adding a PVC with a persistent disk mode.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
					DiskMode:         ptr.To(string(vmopv1.VolumeDiskModePersistent)),
				}, 1)...)

				// We are adding a PVC with a independent persistent disk mode.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
					DiskMode:         ptr.To(string(vmopv1.VolumeDiskModeIndependentPersistent)),
				}, 1)...)

				// We are adding a PVC with a independent non persistent disk mode.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
					DiskMode:         ptr.To(string(vmopv1.VolumeDiskModeIndependentNonPersistent)),
				}, 1)...)

				// We are adding a PVC with a non persistent disk mode.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
					DiskMode:         ptr.To(string(vmopv1.VolumeDiskModeNonPersistent)),
				}, 1)...)

				// We are adding a PVC explicitly assigned to a SCSI:1:1.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName:    clusterResources.StorageClassName,
					ControllerType:      ptr.To(vmopv1.VirtualControllerTypeSCSI),
					ControllerBusNumber: ptr.To(int32(1)),
					UnitNumber:          ptr.To(int32(1)),
				}, 1)...)

				// We are adding a PVC explicitly assigned to a SCSI:2:2 with a multi-writer sharing mode.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName:    eztStorageProfileName,
					ControllerType:      ptr.To(vmopv1.VirtualControllerTypeSCSI),
					ControllerBusNumber: ptr.To(int32(2)),
					UnitNumber:          ptr.To(int32(2)),
					SharingMode:         ptr.To(string(vmopv1.VolumeSharingModeMultiWriter)),
					AccessModes:         []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
					VolumeMode:          ptr.To(corev1.PersistentVolumeBlock),
				}, 1)...)

				// We are adding a PVC explicitly assigned to SCSI:1 and without a unit number.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName:    clusterResources.StorageClassName,
					ControllerType:      ptr.To(vmopv1.VirtualControllerTypeSCSI),
					ControllerBusNumber: ptr.To(int32(1)),
				}, 1)...)

				// We are adding a PVC explicitly assigned to SCSI:3:0 with a SCSI controller
				// that has physical sharing mode defined in the VM below.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName:    eztStorageProfileName,
					ControllerType:      ptr.To(vmopv1.VirtualControllerTypeSCSI),
					ControllerBusNumber: ptr.To(int32(3)),
					UnitNumber:          ptr.To(int32(0)),
					AccessModes:         []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
					VolumeMode:          ptr.To(corev1.PersistentVolumeBlock),
				}, 1)...)

				// We are adding a PVC with only application type set to OracleRAC.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: eztStorageProfileName,
					AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
					VolumeMode:       ptr.To(corev1.PersistentVolumeBlock),
					ApplicationType:  vmopv1.VolumeApplicationTypeOracleRAC,
				}, 1)...)

				// We are adding a PVC with only application type set to MicrosoftWSFC.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName:    eztStorageProfileName,
					AccessModes:         []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
					VolumeMode:          ptr.To(corev1.PersistentVolumeBlock),
					ApplicationType:     vmopv1.VolumeApplicationTypeMicrosoftWSFC,
					ControllerType:      ptr.To(vmopv1.VirtualControllerTypeSCSI),
					ControllerBusNumber: ptr.To(int32(3)),
				}, 1)...)

				// TODO(Faisal A): Enable this after fixing the issues with the NVME controller status.
				// We are adding a PVC explicitly assigned to NVME:1 and without a unit number.
				// pvcs = append(pvcs, createPvcsFromSpec(input, vmPrefix, manifestbuilders.PVC{
				// 	StorageClassName:    clusterResources.StorageClassName,
				// 	ControllerType:      ptr.To(vmopv1.VirtualControllerTypeNVME),
				// 	ControllerBusNumber: ptr.To(int32(1)),
				// }, 1)...)

				// // We are adding a PVC explicitly assigned to SATA:1 and without a unit number.
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName:    clusterResources.StorageClassName,
					ControllerType:      ptr.To(vmopv1.VirtualControllerTypeSATA),
					ControllerBusNumber: ptr.To(int32(1)),
				}, 1)...)

				return testSpec{
					precreatePVCs: true,
					pvcs:          pvcs,
					hardware: vmopv1.VirtualMachineHardwareSpec{
						SCSIControllers: []vmopv1.SCSIControllerSpec{
							{
								BusNumber: 1,
								Type:      vmopv1.SCSIControllerTypeParaVirtualSCSI,
							},
							{
								BusNumber: 2,
								Type:      vmopv1.SCSIControllerTypeParaVirtualSCSI,
							},
							{
								BusNumber:   3,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModePhysical,
							},
						},
						NVMEControllers: []vmopv1.NVMEControllerSpec{
							{
								BusNumber: 1,
							},
						},
						SATAControllers: []vmopv1.SATAControllerSpec{
							{
								BusNumber: 1,
							},
						},
					},
				}
			}),
			Entry("creating multiple implicit PVCs", func() testSpec {
				pvcs := createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
				}, 64+1) // Full bus number slots plus one.

				return testSpec{
					pvcs: pvcs,
				}
			}),
			Entry("create a virtual machine with a MicrosoftWSFC volume and no explicit controller",
				func() testSpec {
					// Create a volume with WSFC application mode and validate
					// that a valid slot is assigned to the volume.
					// Note that PVC must exist before we create the VM otherwise the
					// validation webhook simply skips the validation.
					vCenterClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, clusterProxy.GetKubeconfigPath())

					isVSANEnabled, err := vcenter.IsVSANEnabledCluster(ctx, vCenterClient, clusterProxy.GetKubeconfigPath())
					Expect(err).ToNot(HaveOccurred())
					isVSANDEnabled, err := vcenter.IsVSANDEnabledCluster(ctx, vCenterClient, clusterProxy.GetKubeconfigPath())
					Expect(err).ToNot(HaveOccurred())

					if isVSANDEnabled || isVSANEnabled {
						Skip("Skipping EZT storage profile tests as VSAN Datastore is present")
					}

					return testSpec{
						precreatePVCs: true,
						pvcs: createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
							StorageClassName: eztStorageProfileName,
							AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
							VolumeMode:       ptr.To(corev1.PersistentVolumeBlock),
							ApplicationType:  vmopv1.VolumeApplicationTypeMicrosoftWSFC,
						}, 1),
					}
				}),
		)

		Describe("Controller lifecycle", func() {
			DescribeTable("Adding/Deleting controllers",
				func(vmPowerState vmopv1.VirtualMachinePowerState) {
					hardware := vmopv1.VirtualMachineHardwareSpec{
						SCSIControllers: []vmopv1.SCSIControllerSpec{
							{
								BusNumber: 0,
							},
							{
								BusNumber: 1,
								Type:      vmopv1.SCSIControllerTypeParaVirtualSCSI,
							},
							{
								BusNumber: 2,
								Type:      vmopv1.SCSIControllerTypeLsiLogic,
							},
						},
						NVMEControllers: []vmopv1.NVMEControllerSpec{
							{
								BusNumber: 1,
							},
							{
								BusNumber:   2,
								SharingMode: vmopv1.VirtualControllerSharingModePhysical,
							},
						},
						SATAControllers: []vmopv1.SATAControllerSpec{
							{
								BusNumber: 1,
							},
						},
						// We do not create IDE controllers because they are created by default.
					}

					By("Create and wait for VM to power on")
					createHardwareVMWithPVCs(ctx, config, clusterProxy, manifestbuilders.VirtualMachineParams{
						Namespace:        vmSvcNamespace,
						Name:             vmName,
						ImageName:        linuxVMIName,
						VMClassName:      bootTraceClassName,
						StorageClassName: clusterResources.StorageClassName,
						PowerState:       string(vmPowerState),
						Hardware:         &hardware,
					}, false)
					vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, vmName, vmPowerState)

					By("Verifying the controllers are created")
					verifyCreatedControllersCount(ctx, config, svClusterClient, vmSvcNamespace, vmName,
						map[vmopv1.VirtualControllerType]int{
							vmopv1.VirtualControllerTypeSCSI: len(hardware.SCSIControllers),
							vmopv1.VirtualControllerTypeSATA: len(hardware.SATAControllers),
							vmopv1.VirtualControllerTypeNVME: len(hardware.NVMEControllers),
							vmopv1.VirtualControllerTypeIDE:  2,
						},
					)

					By("Deleting controller from each type")

					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
					Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")
					Expect(vm).ToNot(BeNil(), "VirtualMachine is nil")
					vmPatch := vm.DeepCopy()
					vmPatch.Spec.Hardware.SCSIControllers = vmPatch.Spec.Hardware.SCSIControllers[:len(vmPatch.Spec.Hardware.SCSIControllers)-1]
					vmPatch.Spec.Hardware.SATAControllers = vmPatch.Spec.Hardware.SATAControllers[:len(vmPatch.Spec.Hardware.SATAControllers)-1]
					vmPatch.Spec.Hardware.NVMEControllers = vmPatch.Spec.Hardware.NVMEControllers[:len(vmPatch.Spec.Hardware.NVMEControllers)-1]

					Expect(clusterProxy.GetClient().Patch(ctx, vmPatch, ctrlclient.MergeFrom(vm))).
						To(Succeed(), "failed to patch virtualmachine")
					verifyCreatedControllersCount(ctx, config, svClusterClient, vmSvcNamespace, vmName,
						map[vmopv1.VirtualControllerType]int{
							vmopv1.VirtualControllerTypeSCSI: len(vmPatch.Spec.Hardware.SCSIControllers),
							vmopv1.VirtualControllerTypeSATA: len(vmPatch.Spec.Hardware.SATAControllers),
							vmopv1.VirtualControllerTypeNVME: len(vmPatch.Spec.Hardware.NVMEControllers),
							vmopv1.VirtualControllerTypeIDE:  2,
						})

					By("Creating new controller for each type")

					vm, err = utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
					Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")
					Expect(vm).ToNot(BeNil(), "VirtualMachine is nil")
					vmPatch = vm.DeepCopy()
					vmPatch.Spec.Hardware.SCSIControllers = append(vmPatch.Spec.Hardware.SCSIControllers, hardware.SCSIControllers[len(hardware.SCSIControllers)-1])
					vmPatch.Spec.Hardware.SATAControllers = append(vmPatch.Spec.Hardware.SATAControllers, hardware.SATAControllers[len(hardware.SATAControllers)-1])
					vmPatch.Spec.Hardware.NVMEControllers = append(vmPatch.Spec.Hardware.NVMEControllers, hardware.NVMEControllers[len(hardware.NVMEControllers)-1])

					Expect(clusterProxy.GetClient().Patch(ctx, vmPatch, ctrlclient.MergeFrom(vm))).
						To(Succeed(), "failed to patch virtualmachine")
					verifyCreatedControllersCount(ctx, config, svClusterClient, vmSvcNamespace, vmName,
						map[vmopv1.VirtualControllerType]int{
							vmopv1.VirtualControllerTypeSCSI: len(vmPatch.Spec.Hardware.SCSIControllers),
							vmopv1.VirtualControllerTypeSATA: len(vmPatch.Spec.Hardware.SATAControllers),
							vmopv1.VirtualControllerTypeNVME: len(vmPatch.Spec.Hardware.NVMEControllers),
							vmopv1.VirtualControllerTypeIDE:  2,
						})
				},
				Entry("while VM is powered on", vmopv1.VirtualMachinePowerStateOn),
				Entry("while VM is powered off", vmopv1.VirtualMachinePowerStateOff),
			)

			It("Updating controller while VM is powered off should succeed", func() {
				hardware := vmopv1.VirtualMachineHardwareSpec{
					SCSIControllers: []vmopv1.SCSIControllerSpec{
						{
							BusNumber: 0,
						},
					},
					NVMEControllers: []vmopv1.NVMEControllerSpec{
						{
							BusNumber: 1,
						},
					},
				}

				createHardwareVMWithPVCs(ctx, config, clusterProxy, manifestbuilders.VirtualMachineParams{
					Namespace:        vmSvcNamespace,
					Name:             vmName,
					ImageName:        linuxVMIName,
					VMClassName:      bootTraceClassName,
					StorageClassName: clusterResources.StorageClassName,
					PowerState:       string(vmopv1.VirtualMachinePowerStateOff),
					Hardware:         &hardware,
				}, false)

				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, vmName, vmopv1.VirtualMachinePowerStateOff)

				By("Verifying the controllers are created")
				verifyCreatedControllersCount(ctx, config, svClusterClient, vmSvcNamespace, vmName,
					map[vmopv1.VirtualControllerType]int{
						vmopv1.VirtualControllerTypeSCSI: len(hardware.SCSIControllers),
						vmopv1.VirtualControllerTypeNVME: len(hardware.NVMEControllers),
					})

				By("Updating the controllers")

				vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
				Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")
				Expect(vm).ToNot(BeNil(), "VirtualMachine is nil")
				vmPatch := vm.DeepCopy()
				vmPatch.Spec.Hardware.SCSIControllers[0].SharingMode = vmopv1.VirtualControllerSharingModePhysical
				vmPatch.Spec.Hardware.SCSIControllers[0].Type = vmopv1.SCSIControllerTypeLsiLogic

				vmPatch.Spec.Hardware.NVMEControllers[0].SharingMode = vmopv1.VirtualControllerSharingModePhysical

				Expect(clusterProxy.GetClient().Patch(ctx, vmPatch, ctrlclient.MergeFrom(vm))).
					To(Succeed(), "failed to patch virtualmachine")

				vmoperator.WaitOnVirtualMachineCondition(ctx, config, svClusterClient, vmSvcNamespace, vmName,
					metav1.Condition{
						Type:   "VirtualMachineHardwareControllersVerified",
						Status: metav1.ConditionTrue,
					},
				)
			})

			It("Updating controller while VM is powered on should fail", func() {
				hardware := vmopv1.VirtualMachineHardwareSpec{
					SCSIControllers: []vmopv1.SCSIControllerSpec{
						{
							BusNumber: 0,
						},
					},
				}

				createHardwareVMWithPVCs(ctx, config, clusterProxy, manifestbuilders.VirtualMachineParams{
					Namespace:        vmSvcNamespace,
					Name:             vmName,
					ImageName:        linuxVMIName,
					VMClassName:      bootTraceClassName,
					StorageClassName: clusterResources.StorageClassName,
					PowerState:       string(vmopv1.VirtualMachinePowerStateOn),
					Hardware:         &hardware,
				}, false)

				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, vmName, vmopv1.VirtualMachinePowerStateOn)

				By("Verifying the controllers are created")
				verifyCreatedControllersCount(ctx, config, svClusterClient, vmSvcNamespace, vmName,
					map[vmopv1.VirtualControllerType]int{
						vmopv1.VirtualControllerTypeSCSI: len(hardware.SCSIControllers),
					})

				By("Updating the controllers")

				vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
				Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")
				Expect(vm).ToNot(BeNil(), "VirtualMachine is nil")
				vmPatch := vm.DeepCopy()
				vmPatch.Spec.Hardware.SCSIControllers[0].SharingMode = vmopv1.VirtualControllerSharingModePhysical

				Expect(clusterProxy.GetClient().Patch(ctx, vmPatch, ctrlclient.MergeFrom(vm))).
					To(MatchError(ContainSubstring("spec.hardware.scsiControllers[0].sharingMode: Forbidden")),
						"expected error when updating controller while VM is powered on")
			})
		})

		Describe("Multiple VMs sharing MultiWriter PVCs", func() {
			numberOfVMs := 3

			It("VMs should power on successfully", func() {
				vCenterClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, clusterProxy.GetKubeconfigPath())

				isVSANEnabled, err := vcenter.IsVSANEnabledCluster(ctx, vCenterClient, clusterProxy.GetKubeconfigPath())
				Expect(err).ToNot(HaveOccurred())
				isVSANDEnabled, err := vcenter.IsVSANDEnabledCluster(ctx, vCenterClient, clusterProxy.GetKubeconfigPath())
				Expect(err).ToNot(HaveOccurred())

				if isVSANDEnabled || isVSANEnabled {
					Skip("Skipping EZT storage profile tests as VSAN Datastore is present")
				}

				pvcs := createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: eztStorageProfileName,
					SharingMode:      ptr.To(string(vmopv1.VolumeSharingModeMultiWriter)),
					AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
					VolumeMode:       ptr.To(corev1.PersistentVolumeBlock),
				}, 3)
				pvcs = append(pvcs, createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: eztStorageProfileName,
					AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
					VolumeMode:       ptr.To(corev1.PersistentVolumeBlock),
					ApplicationType:  vmopv1.VolumeApplicationTypeOracleRAC,
				}, 1)...)

				var vms []string
				for i := range numberOfVMs {
					vms = append(vms, fmt.Sprintf("%s-%d", vmName, i))
				}

				for i, vmName := range vms {
					By("Creating Virtual Machine: " + vmName)
					params := manifestbuilders.VirtualMachineParams{
						Namespace:        vmSvcNamespace,
						Name:             vmName,
						ImageName:        linuxVMIName,
						VMClassName:      bootTraceClassName,
						StorageClassName: clusterResources.StorageClassName,
						PVCs:             pvcs,
					}
					if i == 0 {
						// The VMs share the PVCs, so only the first VM creates them.
						createHardwareVMWithPVCs(ctx, config, clusterProxy, params, false)
						continue
					}
					// The shared claims are dumped by the first VM, so skip them here.
					sharedClaims := make([]string, 0, len(pvcs))
					for _, pvc := range pvcs {
						sharedClaims = append(sharedClaims, pvc.ClaimName)
					}
					vmoperator.CreateVirtualMachine(ctx, config, clusterProxy, manifestbuilders.VirtualMachineA5(params), false,
						hardwareVMDumps(clusterProxy, vmSvcNamespace, vmName, sharedClaims...)...)
				}

				for _, vmName := range vms {
					By("Waiting for the Virtual Machine to be created: " + vmName)
					vmoperator.WaitForVirtualMachineToExist(ctx, config, svClusterClient, vmSvcNamespace, vmName)

					By("Waiting for the batch attachment volumes to be attached: " + vmName)

					volumeNames := make([]string, len(pvcs))
					for i, pvc := range pvcs {
						volumeNames[i] = pvc.VolumeName
					}
					// Get backfilled volumes and add them to volumeNames
					backfilledVolumes := getBackfilledVolumes(ctx, config, svClusterClient, vmSvcNamespace, vmName, allDisksArePVCapabilityEnabled)
					volumeNames = append(volumeNames, backfilledVolumes...)
					csi.WaitForBatchAttachVolumesToBeAttached(ctx, config, svClusterClient, vmSvcNamespace, vmName,
						volumeNames)

					By("Waiting for Virtual Machine to Power On: " + vmName)
					vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, vmName,
						vmopv1.VirtualMachinePowerStateOn)

					By("Checking the boot trace keys on VM: " + vmName)
					expectBootTraceExtraConfig(ctx, vCenterClient,
						svClusterClient, vmSvcNamespace, vmName)
				}
			})
		})

		Describe("VM with volumes day two actions", func() {
			It("Hot attach and detaching PVs should succeed", func() {
				pvcs := createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
				}, 3)

				createHardwareVMWithPVCs(ctx, config, clusterProxy, manifestbuilders.VirtualMachineParams{
					Namespace:        vmSvcNamespace,
					Name:             vmName,
					ImageName:        linuxVMIName,
					VMClassName:      bootTraceClassName,
					StorageClassName: clusterResources.StorageClassName,
					PVCs:             pvcs,
				}, false)

				volumeNames := make([]string, len(pvcs))
				for i, pvc := range pvcs {
					volumeNames[i] = pvc.VolumeName
				}
				// Get backfilled volumes and add them to volumeNames
				backfilledVolumes := getBackfilledVolumes(ctx, config, svClusterClient, vmSvcNamespace, vmName, allDisksArePVCapabilityEnabled)
				volumeNames = append(volumeNames, backfilledVolumes...)
				vm := waitForVMAndBatchAttach(ctx, config, svClusterClient, vmSvcNamespace, vmName, volumeNames)

				By("Detaching one of the PVCs from the Virtual Machine")

				volumeNameToDetach := pvcs[len(pvcs)-1].VolumeName
				volumesAfterDetach := make(map[string]bool)

				for _, vol := range pvcs {
					// Exclude the volume being detached
					if vol.VolumeName != volumeNameToDetach {
						volumesAfterDetach[vol.VolumeName] = true
					}
				}
				// Include backfilled volumes as they should remain attached
				for _, backfilledVol := range backfilledVolumes {
					volumesAfterDetach[backfilledVol] = true
				}

				e2eframework.Logf("Detaching volume %s from VM %s",
					volumeNameToDetach, vmName)

				vmPatch := vm.DeepCopy()
				vmPatch.Spec.Volumes = []vmopv1.VirtualMachineVolume{}

				var detachedVol vmopv1.VirtualMachineVolume

				for _, vol := range vm.Spec.Volumes {
					if vol.Name == volumeNameToDetach {
						detachedVol = vol
					} else {
						vmPatch.Spec.Volumes = append(vmPatch.Spec.Volumes, vol)
					}
				}

				Expect(clusterProxy.GetClient().Patch(ctx, vmPatch, ctrlclient.MergeFrom(vm))).
					To(Succeed(), "failed to patch virtualmachine")

				// Convert map to sorted slice
				volumeNamesList := make([]string, 0, len(volumesAfterDetach))
				for volumeName := range volumesAfterDetach {
					volumeNamesList = append(volumeNamesList, volumeName)
				}

				vm = waitForVMAndBatchAttach(ctx, config, svClusterClient, vmSvcNamespace, vmName,
					volumeNamesList)

				By("Attaching the PVC back to the Virtual Machine")

				vmPatch = vm.DeepCopy()
				vmPatch.Spec.Volumes = append(vmPatch.Spec.Volumes, detachedVol)

				Expect(clusterProxy.GetClient().Patch(ctx, vmPatch, ctrlclient.MergeFrom(vm))).
					To(Succeed(), "failed to patch virtualmachine")

				By("Waiting for the batch attachment volumes to be attached")
				waitForVMAndBatchAttach(ctx, config, svClusterClient, vmSvcNamespace, vmName,
					volumeNames)
			})

			It("PVC resize should succeed", func() {
				pvcs := createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
				}, 1)

				By("Creating the Virtual Machine")
				createHardwareVMWithPVCs(ctx, config, clusterProxy, manifestbuilders.VirtualMachineParams{
					Namespace:        vmSvcNamespace,
					Name:             vmName,
					ImageName:        linuxVMIName,
					VMClassName:      bootTraceClassName,
					StorageClassName: clusterResources.StorageClassName,
					PVCs:             pvcs,
				}, false)

				By("Waiting for the Virtual Machine to be created")

				volumeNames := make([]string, len(pvcs))
				for i, pvc := range pvcs {
					volumeNames[i] = pvc.VolumeName
				}
				// Get backfilled volumes and add them to volumeNames
				backfilledVolumes := getBackfilledVolumes(ctx, config, svClusterClient, vmSvcNamespace, vmName, allDisksArePVCapabilityEnabled)
				volumeNames = append(volumeNames, backfilledVolumes...)
				vm := waitForVMAndBatchAttach(ctx, config, svClusterClient, vmSvcNamespace, vmName, volumeNames)

				By("Verify persistent volume capacity is 1MB")

				found := false

				for _, volStatus := range vm.Status.Volumes {
					if volStatus.Name == pvcs[0].VolumeName {
						Expect(volStatus.Limit.String()).To(Equal("1Mi"))

						found = true

						break
					}
				}

				Expect(found).To(BeTrue(), "Expected volume %s to be found in the VirtualMachine status volumes: %v",
					pvcs[0].VolumeName, vm.Status.Volumes)

				By("Resizing the PVC: " + pvcs[0].ClaimName)

				pvc := &corev1.PersistentVolumeClaim{}
				key := types.NamespacedName{
					Namespace: vmSvcNamespace,
					Name:      pvcs[0].ClaimName,
				}
				err := svClusterClient.Get(ctx, key, pvc)
				Expect(err).ToNot(HaveOccurred(), "failed to get PVC")
				Expect(pvc).ToNot(BeNil(), "PVC is nil")

				pvcPatch := pvc.DeepCopy()
				pvcPatch.Spec.Resources.Requests[corev1.ResourceStorage] = resource.MustParse("5Mi")

				Expect(clusterProxy.GetClient().Patch(ctx, pvcPatch, ctrlclient.MergeFrom(pvc))).
					To(Succeed(), "failed to update PVC")

				By("Waiting for the Virtual Machine to be resized")
				Eventually(func(g Gomega) bool {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
					if err != nil {
						e2eframework.Logf("retry due to: %v", err)
						return false
					}

					for _, volStatus := range vm.Status.Volumes {
						if volStatus.Name == pvcs[0].VolumeName {
							return g.Expect(volStatus.Limit.String()).To(Equal("5Mi"))
						}
					}

					return false
				}, config.GetIntervals("default", "wait-virtual-machine-resize")...).
					Should(BeTrue(), "Timed out waiting for VirtualMachines %s to be resized to 5MB", vmName)
			})

			It("Updating attached volume claim should succeed", func() {
				pvcs := createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
				}, 2)
				// Updating the request sizes to test swapping the claims.
				pvcs[0].RequestSize = "1Mi"
				pvcs[1].RequestSize = "2Mi"

				createHardwareVMWithPVCs(ctx, config, clusterProxy, manifestbuilders.VirtualMachineParams{
					Namespace:        vmSvcNamespace,
					Name:             vmName,
					ImageName:        linuxVMIName,
					VMClassName:      bootTraceClassName,
					StorageClassName: clusterResources.StorageClassName,
					PVCs:             pvcs,
				}, false)

				By("Waiting for the Virtual Machine to be created")

				volumeNames := make([]string, len(pvcs))
				for i, pvc := range pvcs {
					volumeNames[i] = pvc.VolumeName
				}
				// Get backfilled volumes and add them to volumeNames
				backfilledVolumes := getBackfilledVolumes(ctx, config, svClusterClient, vmSvcNamespace, vmName, allDisksArePVCapabilityEnabled)
				volumeNames = append(volumeNames, backfilledVolumes...)
				vm := waitForVMAndBatchAttach(ctx, config, svClusterClient, vmSvcNamespace, vmName, volumeNames)

				By("Swapping the persistent volume claim order")

				vmPatch := vm.DeepCopy()
				firstClaimName := pvcs[0].ClaimName
				secondClaimName := pvcs[1].ClaimName
				swapped := 0
				// We have to find and swap by name because order is not guaranteed in the spec.
				for i, vol := range vmPatch.Spec.Volumes {
					switch vol.Name {
					case pvcs[0].VolumeName:
						vmPatch.Spec.Volumes[i].PersistentVolumeClaim.ClaimName = secondClaimName
						swapped++
					case pvcs[1].VolumeName:
						vmPatch.Spec.Volumes[i].PersistentVolumeClaim.ClaimName = firstClaimName
						swapped++
					}
				}

				Expect(swapped).To(Equal(2), "Expected to swap 2 volumes, got %d", swapped)

				Expect(clusterProxy.GetClient().Patch(ctx, vmPatch, ctrlclient.MergeFrom(vm))).
					To(Succeed(), "failed to patch virtualmachine")

				By("Waiting for the batch attachment volumes to be updated")
				waitForVMAndBatchAttach(ctx, config, svClusterClient, vmSvcNamespace, vmName,
					volumeNames)

				By("Verify persistent volume claim order is swapped")
				Eventually(func(g Gomega) {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
					if err != nil {
						e2eframework.Logf("retry due to: %v", err)
						g.Expect(err).ToNot(HaveOccurred())
					}

					foundCount := 0

					for _, vol := range vm.Status.Volumes {
						switch vol.Name {
						case pvcs[0].VolumeName:
							g.Expect(vol.Requested.String()).To(Equal("2Mi"))

							foundCount++
						case pvcs[1].VolumeName:
							foundCount++

							g.Expect(vol.Requested.String()).To(Equal("1Mi"))
						}
					}

					g.Expect(foundCount).
						To(Equal(2), "Expected to find 2 volumes in the VirtualMachine status, got %d", foundCount)
				}, config.GetIntervals("default", "wait-virtual-machine-resize")...).
					Should(Succeed(),
						"Timed out waiting for VirtualMachines %s to have the persistent volume claim order swapped",
						vmName)
			})

			It("Powering VM on/off and deleting VM should succeed", func() {
				pvcs := createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
				}, 1)

				createHardwareVMWithPVCs(ctx, config, clusterProxy, manifestbuilders.VirtualMachineParams{
					Namespace:        vmSvcNamespace,
					Name:             vmName,
					ImageName:        linuxVMIName,
					VMClassName:      bootTraceClassName,
					StorageClassName: clusterResources.StorageClassName,
					PVCs:             pvcs,
				}, false)

				By("Waiting for the Virtual Machine to be created and powered on")

				volumeNames := make([]string, len(pvcs))
				for i, pvc := range pvcs {
					volumeNames[i] = pvc.VolumeName
				}
				// Get backfilled volumes and add them to volumeNames
				backfilledVolumes := getBackfilledVolumes(ctx, config, svClusterClient, vmSvcNamespace, vmName, allDisksArePVCapabilityEnabled)
				volumeNames = append(volumeNames, backfilledVolumes...)
				waitForVMAndBatchAttach(ctx, config, svClusterClient, vmSvcNamespace, vmName, volumeNames)

				By("Powering off the Virtual Machine")

				vmoperator.PowerOffVirtualMachineAndWait(ctx, config, svClusterClient, vmSvcNamespace, vmName)

				vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
				Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")
				Expect(vm).ToNot(BeNil(), "VirtualMachine is nil")

				By("Powering on the Virtual Machine")

				vmoperator.PowerOnVirtualMachineAndWait(ctx, config, svClusterClient, vmSvcNamespace, vmName)

				By("Deleting the Virtual Machine")
				Expect(svClusterClient.Delete(ctx, vm)).To(Succeed(), "failed to delete virtualmachine")
				vmoperator.WaitForVirtualMachineToBeDeleted(ctx, config, svClusterClient, vmSvcNamespace, vmName)

				By("Verifying the CnsNodeVMBatchAttachment is deleted")
				csi.WaitForCnsNodeVMBatchAttachmentToBeDeleted(ctx, config, svClusterClient, vmSvcNamespace, vmName)
			})

			It("Detaching and reattaching all disks", func() {
				pvcs := createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: clusterResources.StorageClassName,
				}, 3)

				createHardwareVMWithPVCs(ctx, config, clusterProxy, manifestbuilders.VirtualMachineParams{
					Namespace:        vmSvcNamespace,
					Name:             vmName,
					ImageName:        linuxVMIName,
					VMClassName:      bootTraceClassName,
					StorageClassName: clusterResources.StorageClassName,
					PVCs:             pvcs,
				}, false)

				volumeNames := make([]string, len(pvcs))
				for i, pvc := range pvcs {
					volumeNames[i] = pvc.VolumeName
				}
				// Get backfilled volumes and add them to volumeNames
				backfilledVolumes := getBackfilledVolumes(ctx, config, svClusterClient, vmSvcNamespace, vmName, allDisksArePVCapabilityEnabled)
				volumeNames = append(volumeNames, backfilledVolumes...)
				waitForVMAndBatchAttach(ctx, config, svClusterClient, vmSvcNamespace, vmName, volumeNames)

				By("Waiting on virtual machine conditions to become true")

				conditions := []metav1.Condition{
					{
						Type:   "VirtualMachineHardwareVolumesVerified",
						Status: metav1.ConditionTrue,
					},
				}
				for _, condition := range conditions {
					vmoperator.WaitOnVirtualMachineCondition(ctx, config, svClusterClient, vmSvcNamespace, vmName, condition)
				}

				By("Storing the initial volume spec and status")
				// Re-fetch to get the latest resource version before patching.
				vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
				Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")
				Expect(vm).ToNot(BeNil(), "VirtualMachine is nil")

				savedSpecVolumes := make([]vmopv1.VirtualMachineVolume, len(vm.Spec.Volumes))
				copy(savedSpecVolumes, vm.Spec.Volumes)

				savedStatusVolumes := make([]vmopv1.VirtualMachineVolumeStatus, len(vm.Status.Volumes))
				copy(savedStatusVolumes, vm.Status.Volumes)
				vmopv1.SortVirtualMachineVolumeStatuses(savedStatusVolumes)

				// Build a lookup from DiskUUID -> saved status for field-by-field comparison.
				savedStatusByDiskUUID := make(map[string]vmopv1.VirtualMachineVolumeStatus, len(savedStatusVolumes))
				for _, vol := range savedStatusVolumes {
					savedStatusByDiskUUID[vol.DiskUUID] = vol
				}

				By("Powering off the VM and setting all volumes to removable")

				vm, err = utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
				Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")

				vmPatch := vm.DeepCopy()

				vmPatch.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
				for i := range vmPatch.Spec.Volumes {
					vmPatch.Spec.Volumes[i].Removable = ptr.To(true)
				}

				Expect(clusterProxy.GetClient().Patch(ctx, vmPatch, ctrlclient.MergeFrom(vm))).
					To(Succeed(), "failed to patch virtualmachine removable fields")
				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, vmName, vmopv1.VirtualMachinePowerStateOff)

				By("Detaching all volumes")

				vm, err = utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
				Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")

				vmPatch = vm.DeepCopy()
				vmPatch.Spec.Volumes = []vmopv1.VirtualMachineVolume{}
				Expect(clusterProxy.GetClient().Patch(ctx, vmPatch, ctrlclient.MergeFrom(vm))).
					To(Succeed(), "failed to patch virtualmachine to detach all volumes")

				By("Waiting for status.volumes to be empty after detach")
				Eventually(func(g Gomega) {
					vm, err = utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
					g.Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")
					g.Expect(vm.Status.Volumes).To(BeEmpty(),
						"Expected status.volumes to be empty after detaching all volumes")
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed(), "Timed out waiting for status.volumes to be empty after detach")

				By("Waiting on virtual machine conditions to become true after detach")

				for _, condition := range conditions {
					vmoperator.WaitOnVirtualMachineCondition(ctx, config, svClusterClient, vmSvcNamespace, vmName, condition)
				}

				By("Reattaching all previously detached volumes")

				vm, err = utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
				Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")

				vmPatch = vm.DeepCopy()
				vmPatch.Spec.Volumes = savedSpecVolumes
				Expect(clusterProxy.GetClient().Patch(ctx, vmPatch, ctrlclient.MergeFrom(vm))).
					To(Succeed(), "failed to patch virtualmachine to reattach volumes")

				By("Waiting for the batch attachment volumes to be attached")
				csi.WaitForBatchAttachVolumesToBeAttached(ctx, config, svClusterClient, vmSvcNamespace, vmName, volumeNames)

				By("Waiting on virtual machine conditions to become true after reattach")

				for _, condition := range conditions {
					vmoperator.WaitOnVirtualMachineCondition(ctx, config, svClusterClient, vmSvcNamespace, vmName, condition)
				}

				By("Powering on the Virtual Machine after reattaching volumes")

				vm, err = utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
				Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")

				vmoperator.PowerOnVirtualMachineAndWait(ctx, config, svClusterClient, vmSvcNamespace, vmName)

				By("Verifying status.volumes matches the originally recorded state")
				Eventually(func(g Gomega) {
					vm, err = utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
					g.Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")

					actualStatusVolumes := make([]vmopv1.VirtualMachineVolumeStatus, len(vm.Status.Volumes))
					copy(actualStatusVolumes, vm.Status.Volumes)
					vmopv1.SortVirtualMachineVolumeStatuses(actualStatusVolumes)

					g.Expect(actualStatusVolumes).To(HaveLen(len(savedStatusVolumes)),
						"Expected %d volumes in status, got %d", len(savedStatusVolumes), len(actualStatusVolumes))

					for _, cur := range actualStatusVolumes {
						saved, ok := savedStatusByDiskUUID[cur.DiskUUID]
						g.Expect(ok).To(BeTrue(), "volume with DiskUUID %q not found in saved status", cur.DiskUUID)

						g.Expect(cur.Name).To(Equal(saved.Name), "volume %q: Name mismatch", cur.DiskUUID)
						g.Expect(cur.Type).To(Equal(saved.Type), "volume %q: Type mismatch", cur.DiskUUID)
						g.Expect(cur.Attached).To(Equal(saved.Attached), "volume %q: Attached mismatch", cur.DiskUUID)
						g.Expect(cur.ControllerType).To(Equal(saved.ControllerType), "volume %q: ControllerType mismatch", cur.DiskUUID)
						g.Expect(cur.ControllerBusNumber).To(Equal(saved.ControllerBusNumber), "volume %q: ControllerBusNumber mismatch", cur.DiskUUID)
						g.Expect(&cur.UnitNumber).To(Equal(&saved.UnitNumber), "volume %q: UnitNumber mismatch", cur.DiskUUID)
						g.Expect(cur.DiskMode).To(Equal(saved.DiskMode), "volume %q: DiskMode mismatch", cur.DiskUUID)
						g.Expect(cur.SharingMode).To(Equal(saved.SharingMode), "volume %q: SharingMode mismatch", cur.DiskUUID)
						g.Expect(&cur.Limit).To(Equal(&saved.Limit), "volume %q: Limit mismatch", cur.DiskUUID)
						g.Expect(&cur.Requested).To(Equal(&saved.Requested), "volume %q: Requested mismatch", cur.DiskUUID)
						g.Expect(&cur.Crypto).To(Equal(&saved.Crypto), "volume %q: Crypto mismatch", cur.DiskUUID)
						g.Expect(&cur.Error).To(Equal(&saved.Error), "volume %q: Error mismatch", cur.DiskUUID)

						// Used represents bytes-on-disk and may differ between attach cycles;
						// just verify it is still populated if it was originally.
						if saved.Used != nil {
							g.Expect(cur.Used).ToNot(BeNil(), "volume %q: Used should still be populated after reattach", cur.Name)
						}
					}
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed(), "Timed out waiting for status.volumes to match the original state after reattach")
			})
		})

		DescribeTable("VM with CD-ROM",
			func(cdrom vmopv1.VirtualMachineCdromSpec) {
				if !isoSupportFSSEnabled {
					Skip("ISO Support FSS is not enabled")
					return
				}

				By("Get the ISO-type image CR name")

				isoImageName := vmoperator.WaitForVirtualMachineImageName(ctx, &config.Config, svClusterClient, vmSvcNamespace, isoImageDisplayName)

				cdrom.Image = vmopv1.VirtualMachineImageRef{
					Kind: "VirtualMachineImage",
					Name: isoImageName,
				}

				By("Creating the Virtual Machine")
				createHardwareVMWithPVCs(ctx, config, clusterProxy, manifestbuilders.VirtualMachineParams{
					Namespace:        vmSvcNamespace,
					Name:             vmName,
					ImageName:        linuxVMIName,
					VMClassName:      bootTraceClassName,
					GuestID:          "ubuntu64Guest",
					StorageClassName: clusterResources.StorageClassName,
					Hardware: &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							cdrom,
						},
					},
				}, false)

				By("Waiting for the Virtual Machine to be created and power on")
				vmoperator.WaitForVirtualMachineToExist(ctx, config, svClusterClient, vmSvcNamespace, vmName)
				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, vmName, vmopv1.VirtualMachinePowerStateOn)

				By("Verifying the CD-ROMs are attached to the first IDE controller")

				vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
				Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")
				Expect(vm).ToNot(BeNil(), "VirtualMachine is nil")

				found := false

				for _, controller := range vm.Status.Hardware.Controllers {
					if controller.Type == vmopv1.VirtualControllerTypeIDE && controller.BusNumber == 0 {
						Expect(controller.Devices).To(HaveLen(1), "Expected 1 device on the controller")
						Expect(controller.Devices[0].Type).To(Equal(vmopv1.VirtualDeviceTypeCDROM), "Expected device type to be CDROM")

						if cdrom.UnitNumber != nil {
							Expect(controller.Devices[0].UnitNumber).To(Equal(*cdrom.UnitNumber), "Expected device unit number to be %d", *cdrom.UnitNumber)
						} else {
							Expect(controller.Devices[0].UnitNumber).To(BeNumerically(">=", 0), "Expected device unit number to be >= 0")
						}

						found = true

						break
					}
				}

				Expect(found).To(BeTrue(), "Expected to find the first IDE controller")
			},
			Entry("VM with implicit CD-ROM placement", vmopv1.VirtualMachineCdromSpec{
				Name:              "cdrom1",
				Connected:         ptr.To(true),
				AllowGuestControl: ptr.To(true),
			}),
			Entry("VM with explicit CD-ROM placement", vmopv1.VirtualMachineCdromSpec{
				Name:                "cdrom1",
				Connected:           ptr.To(true),
				AllowGuestControl:   ptr.To(true),
				ControllerBusNumber: ptr.To(int32(0)),
				ControllerType:      vmopv1.VirtualControllerTypeIDE,
				UnitNumber:          ptr.To(int32(0)),
			}),
		)

		Describe("VM with boot disk as PVC", func() {
			BeforeEach(func() {
				skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.AllDisksArePVCapabilityName)
			})

			// The requested boot disk size must be larger than the image's boot
			// disk. With Fast Deploy the VM is deployed in direct mode in this
			// case, since vSphere cannot extend a linked clone. The boot disk
			// PVC must request the extended size (vmop-4249).
			var bootDiskVM *bootDiskCapacityVM

			BeforeEach(func() {
				vmoperator.WaitForVirtualMachineImageStatusDisks(ctx, &config.Config, svClusterClient, vmSvcNamespace, linuxVMIName)

				vCenterClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, clusterProxy.GetKubeconfigPath())

				bootDiskVM = &bootDiskCapacityVM{
					config:           config,
					client:           svClusterClient,
					vimClient:        vCenterClient,
					clusterResources: clusterResources,
					clusterProxy:     clusterProxy,
					namespace:        vmSvcNamespace,
					name:             vmName,
					imageName:        linuxVMIName,
					className:        bootTraceClassName,
					skipCleanup:      input.SkipCleanup,
					imageCapacity:    imageBootDiskCapacity(ctx, svClusterClient, vmSvcNamespace, linuxVMIName),
					desiredCapacity:  extendedBootDiskCapacity(ctx, svClusterClient, vmSvcNamespace, linuxVMIName),
				}
			})

			It("Should power on a VM whose spec.advanced.bootDiskCapacity is larger than the image", Label("boot-disk-capacity"), func() {
				bootDiskVM.createPoweredOnVM(ctx)
				vmoperator.WaitForVirtualMachineCreation(ctx, config, svClusterClient, vmSvcNamespace, vmName)
				vmoperator.WaitForBootDiskPVC(ctx, config, svClusterClient, vmSvcNamespace, vmName, nil)
				By("Verifying the vCenter disk, the PVC request and the PV capacity are all the requested size")
				vmoperator.EventuallyBootDiskCapacityMatches(ctx, config, vCenterClient, svClusterClient, vmSvcNamespace, vmName, bootDiskVM.desiredCapacity)
			})

			// The VM never powers on, so the capacity cannot be applied by the
			// power on reconcile. The boot disk must still be extended before it
			// is registered as a PVC.
			It("Should extend the boot disk of a VM deployed powered off", Label("boot-disk-capacity"), func() {
				bootDiskVM.createPoweredOffVMWithCapacity(ctx)
				vmoperator.WaitForBootDiskPVC(ctx, config, svClusterClient, vmSvcNamespace, vmName, nil)
				By("Verifying the vCenter disk, the PVC request and the PV capacity are all the requested size")
				vmoperator.EventuallyBootDiskCapacityMatches(ctx, config, vCenterClient, svClusterClient, vmSvcNamespace, vmName, bootDiskVM.desiredCapacity)

				By("Verifying the Virtual Machine is still powered off")
				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, vmName, vmopv1.VirtualMachinePowerStateOff)
			})

			// Only the boot disk is extended. The other disks keep the size of
			// the image and, like the boot disk, end up as PVCs.
			It("Should extend only the boot disk of a multi-disk image", Label("boot-disk-capacity"), func() {
				bootDiskVM.imageName = findMultiDiskImage(ctx, svClusterClient, vmSvcNamespace)
				vmoperator.WaitForOVFVirtualMachineImageReady(ctx, &config.Config, svClusterClient, vmSvcNamespace, bootDiskVM.imageName)
				bootDiskVM.imageCapacity = imageBootDiskCapacity(ctx, svClusterClient, vmSvcNamespace, bootDiskVM.imageName)
				bootDiskVM.desiredCapacity = extendedBootDiskCapacity(ctx, svClusterClient, vmSvcNamespace, bootDiskVM.imageName)

				bootDiskVM.createPoweredOnVM(ctx)
				// The image may not have VMware Tools, so the VM may never get
				// an IP address. Do not wait for one.
				vmoperator.WaitForVirtualMachineToExist(ctx, config, svClusterClient, vmSvcNamespace, vmName)
				vmoperator.WaitForVirtualMachineConditionCreated(ctx, config, svClusterClient, vmSvcNamespace, vmName)
				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, vmName, vmopv1.VirtualMachinePowerStateOn)
				vmoperator.WaitForBootDiskPVC(ctx, config, svClusterClient, vmSvcNamespace, vmName, nil)
				By("Verifying the vCenter disk, the PVC request and the PV capacity are all the requested size")
				vmoperator.EventuallyBootDiskCapacityMatches(ctx, config, vCenterClient, svClusterClient, vmSvcNamespace, vmName, bootDiskVM.desiredCapacity)

				By("Verifying all the disks are PVCs")
				vmi := &vmopv1.VirtualMachineImage{}
				Expect(svClusterClient.Get(ctx, ctrlclient.ObjectKey{Namespace: vmSvcNamespace, Name: bootDiskVM.imageName}, vmi)).To(Succeed())
				Eventually(func(g Gomega) {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
					g.Expect(err).NotTo(HaveOccurred())

					g.Expect(slices.ContainsFunc(vm.Status.Volumes, isClassicVolume)).To(BeFalse())
					g.Expect(vm.Status.Volumes).To(HaveLen(len(vmi.Status.Disks)))
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).Should(Succeed())
			})

			// Once the boot disk has a PVC, the PVC is the source of truth for
			// its size, so a later change to the field is ignored.
			It("Should ignore a raised spec.advanced.bootDiskCapacity once the boot disk has a PVC", Label("boot-disk-capacity"), func() {
				bootDiskVM.createPoweredOnVM(ctx)
				vmoperator.WaitForVirtualMachineCreation(ctx, config, svClusterClient, vmSvcNamespace, vmName)
				bootVolName, _ := vmoperator.WaitForBootDiskPVC(ctx, config, svClusterClient, vmSvcNamespace, vmName, nil)
				By("Verifying the vCenter disk, the PVC request and the PV capacity are all the requested size")
				vmoperator.EventuallyBootDiskCapacityMatches(ctx, config, vCenterClient, svClusterClient, vmSvcNamespace, vmName, bootDiskVM.desiredCapacity)

				By("Raising spec.advanced.bootDiskCapacity")
				raised := bootDiskVM.desiredCapacity.DeepCopy()
				raised.Add(resource.MustParse("1Gi"))
				Expect(vmoperator.PatchVirtualMachineWithRetry(ctx, svClusterClient, vmSvcNamespace, vmName, func(vm *vmopv1.VirtualMachine) error {
					vm.Spec.Advanced.BootDiskCapacity = &raised
					return nil
				})).To(Succeed())

				By("Verifying the boot disk PVC request does not change")
				Consistently(func(g Gomega) {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
					g.Expect(err).NotTo(HaveOccurred())

					var claimName string
					for _, v := range vm.Spec.Volumes {
						if v.Name == bootVolName && v.PersistentVolumeClaim != nil {
							claimName = v.PersistentVolumeClaim.ClaimName
						}
					}
					g.Expect(claimName).NotTo(BeEmpty())

					var pvc corev1.PersistentVolumeClaim
					g.Expect(svClusterClient.Get(ctx, ctrlclient.ObjectKey{Namespace: vmSvcNamespace, Name: claimName}, &pvc)).To(Succeed())
					requested := pvc.Spec.Resources.Requests[corev1.ResourceStorage]
					g.Expect(requested.Cmp(bootDiskVM.desiredCapacity)).To(BeZero(),
						"boot disk PVC requests %s, expected %s", requested.String(), bootDiskVM.desiredCapacity.String())
				}, config.GetIntervals("default", "consistent-virtual-machine-condition")...).Should(Succeed())

				// The update path only builds a disk resize when the VM goes
				// from off to on, so power cycle the VM to exercise it.
				By("Powering off the Virtual Machine")
				vmoperator.PowerOffVirtualMachineAndWait(ctx, config, svClusterClient, vmSvcNamespace, vmName)

				By("Powering on the Virtual Machine")
				vmoperator.PowerOnVirtualMachineAndWait(ctx, config, svClusterClient, vmSvcNamespace, vmName)

				By("Verifying the vCenter disk, the PVC request and the PV capacity are all the original size")
				vmoperator.EventuallyBootDiskCapacityMatches(ctx, config, vCenterClient, svClusterClient, vmSvcNamespace, vmName, bootDiskVM.desiredCapacity)
			})

			// The field is not set at deploy time, so the boot disk keeps the
			// size of the image and the PVC is created with that size. A linked
			// clone is required, since a full clone can be registered as a PVC
			// before or after the field is set, which races with the capacity.
			It("Should ignore spec.advanced.bootDiskCapacity set after the VM is created", Label("boot-disk-capacity"), func() {
				bootDiskVM.createPoweredOffVM(ctx, "")

				vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
				Expect(err).NotTo(HaveOccurred())
				if !isLinkedClone(bootDiskVM.vCenterBootDisk(Default, ctx, vm)) {
					Skip("the boot disk is not a linked clone, Fast Deploy is not used")
				}

				bootDiskVM.setDesiredCapacity(ctx)

				By("Powering on the Virtual Machine")
				vmoperator.PowerOnVirtualMachineAndWait(ctx, config, svClusterClient, vmSvcNamespace, vmName)
				vmoperator.WaitForBootDiskPVC(ctx, config, svClusterClient, vmSvcNamespace, vmName, nil)

				By("Verifying the vCenter disk, the PVC request and the PV capacity are all the image size")
				vmoperator.EventuallyBootDiskCapacityMatches(ctx, config, vCenterClient, svClusterClient, vmSvcNamespace, vmName, bootDiskVM.imageCapacity)
			})

			// The disk is never promoted when promotion is disabled, so it stays
			// a linked clone without a PVC and the capacity is not applied.
			It("Should ignore spec.advanced.bootDiskCapacity set after the VM is created when disk promotion is disabled", Label("boot-disk-capacity"), func() {
				bootDiskVM.createPoweredOffVM(ctx, vmopv1.VirtualMachinePromoteDisksModeDisabled)

				vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
				Expect(err).NotTo(HaveOccurred())
				if !isLinkedClone(bootDiskVM.vCenterBootDisk(Default, ctx, vm)) {
					Skip("the boot disk is not a linked clone, Fast Deploy is not used")
				}

				bootDiskVM.setDesiredCapacity(ctx)

				By("Powering on the Virtual Machine")
				vmoperator.PowerOnVirtualMachineAndWait(ctx, config, svClusterClient, vmSvcNamespace, vmName)

				bootDiskVM.verifyLinkedCloneAtImageSize(ctx)
			})

			// Offline promotion runs while the VM is powered off. The field is
			// set after the boot disk has a PVC, so it is ignored.
			//
			// NOTE: The final size depends on when the PVC is created. If the
			// field is set after promotion but before the PVC exists, and the
			// VM is then powered on, the disk is extended before the PVC is
			// created and the final size is the new capacity. This spec waits
			// for the PVC first, so it always sees the image size.
			It("Should ignore spec.advanced.bootDiskCapacity set after the boot disk has a PVC when the disk is promoted offline", Label("boot-disk-capacity"), func() {
				bootDiskVM.createPoweredOffVM(ctx, vmopv1.VirtualMachinePromoteDisksModeOffline)
				vmoperator.WaitOnVirtualMachineCondition(ctx, config, svClusterClient, vmSvcNamespace, vmName, metav1.Condition{
					Type:   vmopv1.VirtualMachineDiskPromotionSynced,
					Status: metav1.ConditionTrue,
				})
				vmoperator.WaitForBootDiskPVC(ctx, config, svClusterClient, vmSvcNamespace, vmName, nil)

				bootDiskVM.setDesiredCapacity(ctx)

				By("Powering on the Virtual Machine")
				vmoperator.PowerOnVirtualMachineAndWait(ctx, config, svClusterClient, vmSvcNamespace, vmName)

				By("Verifying the vCenter disk, the PVC request and the PV capacity are all the image size")
				vmoperator.EventuallyBootDiskCapacityMatches(ctx, config, vCenterClient, svClusterClient, vmSvcNamespace, vmName, bootDiskVM.imageCapacity)
			})

			// The VM has a snapshot, so the boot disk has a snapshot and the
			// capacity is not applied. The helper asserts the VM stays powered
			// off and the boot disk stays at the image size.
			//
			// NOTE: The VM is not powered on. A VM with a snapshot has its boot
			// disk registered as a PVC that stays Pending, and the VM does not
			// power on while the registration is pending. The snapshot is also
			// not deleted. Both need vmop-4398 to be fixed. The pending specs
			// below cover the scenarios that power on and delete the snapshot.
			It("Should ignore spec.advanced.bootDiskCapacity set while the VM has a snapshot", Label("boot-disk-capacity"), func() {
				bootDiskVM.createVMWithCapacitySetDuringSnapshot(ctx)
			})

			// The snapshot is deleted before power on, so the disk is a linked
			// clone again. The capacity is not applied, the disk is promoted
			// online, and the PVC is created with the size of the image.
			//
			// NOTE: Pending until vmop-4398 is fixed. The deleted snapshot stays
			// on the CSI finalizer cns.vmware.com/syncvolume. The disk promotion
			// of a VM with a snapshot is also wrong until vmop-4399 is fixed.
			PIt("Should ignore spec.advanced.bootDiskCapacity set while the VM had a snapshot when the disk is promoted online", Label("boot-disk-capacity"), func() {
				bootDiskVM.createVMWithCapacitySetDuringSnapshot(ctx)
				bootDiskVM.deleteSnapshot(ctx)
				bootDiskVM.powerOnWithPromoteDisksMode(ctx, vmopv1.VirtualMachinePromoteDisksModeOnline)
				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, vmName, vmopv1.VirtualMachinePowerStateOn)
				vmoperator.WaitForBootDiskPVC(ctx, config, svClusterClient, vmSvcNamespace, vmName, nil)

				By("Verifying the vCenter disk, the PVC request and the PV capacity are all the image size")
				vmoperator.EventuallyBootDiskCapacityMatches(ctx, config, vCenterClient, svClusterClient, vmSvcNamespace, vmName, bootDiskVM.imageCapacity)
			})

			// Offline promotion waits until the VM is powered off, so the disk
			// stays a linked clone without a PVC, and the capacity is not
			// applied. Once the disk is promoted it is a full clone, and the
			// capacity is applied before the disk is registered as a PVC.
			//
			// NOTE: Pending until vmop-4398 is fixed. See the spec above.
			PIt("Should apply spec.advanced.bootDiskCapacity set while the VM had a snapshot once the disk is promoted offline", Label("boot-disk-capacity"), func() {
				bootDiskVM.createVMWithCapacitySetDuringSnapshot(ctx)
				bootDiskVM.deleteSnapshot(ctx)
				bootDiskVM.powerOnWithPromoteDisksMode(ctx, vmopv1.VirtualMachinePromoteDisksModeOffline)
				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, vmName, vmopv1.VirtualMachinePowerStateOn)

				bootDiskVM.verifyLinkedCloneAtImageSize(ctx)

				// Offline promotion runs once the VM is powered off. The disk is
				// then a full clone without a PVC, so the capacity is applied
				// before the PVC is created.
				By("Powering off the Virtual Machine")
				vmoperator.PowerOffVirtualMachineAndWait(ctx, config, svClusterClient, vmSvcNamespace, vmName)
				vmoperator.WaitOnVirtualMachineCondition(ctx, config, svClusterClient, vmSvcNamespace, vmName, metav1.Condition{
					Type:   vmopv1.VirtualMachineDiskPromotionSynced,
					Status: metav1.ConditionTrue,
				})

				By("Powering on the Virtual Machine")
				vmoperator.PowerOnVirtualMachineAndWait(ctx, config, svClusterClient, vmSvcNamespace, vmName)
				vmoperator.WaitForBootDiskPVC(ctx, config, svClusterClient, vmSvcNamespace, vmName, nil)

				// NOTE: The capacity is applied here even though the field was not
				// set at deploy time. The field is honored until the boot disk is
				// registered as a PVC, which happens after the disk is promoted.
				By("Verifying the vCenter disk, the PVC request and the PV capacity are all the new capacity")
				vmoperator.EventuallyBootDiskCapacityMatches(ctx, config, vCenterClient, svClusterClient, vmSvcNamespace, vmName, bootDiskVM.desiredCapacity)
			})

			// The snapshot is deleted before power on and promotion stays
			// disabled, so the disk stays a linked clone without a PVC and the
			// capacity is not applied.
			//
			// NOTE: Pending until vmop-4398 is fixed. See the spec above.
			PIt("Should ignore spec.advanced.bootDiskCapacity set while the VM had a snapshot when disk promotion stays disabled", Label("boot-disk-capacity"), func() {
				bootDiskVM.createVMWithCapacitySetDuringSnapshot(ctx)
				bootDiskVM.deleteSnapshot(ctx)

				By("Powering on the Virtual Machine")
				vmoperator.PowerOnVirtualMachineAndWait(ctx, config, svClusterClient, vmSvcNamespace, vmName)

				bootDiskVM.verifyLinkedCloneAtImageSize(ctx)
			})

			It("Boot disk PVC lifecycle operations should succeed", func() {
				params := manifestbuilders.VirtualMachineParams{
					Namespace:        vmSvcNamespace,
					Name:             vmName,
					ImageName:        linuxVMIName,
					VMClassName:      bootTraceClassName,
					StorageClassName: clusterResources.StorageClassName,
				}

				By("Creating the Virtual Machine")
				e2eframework.Logf("Creating the Virtual Machine with yaml: %s",
					manifestbuilders.ToYAML(manifestbuilders.VirtualMachineA5(params)))
				createHardwareVMWithPVCs(ctx, config, clusterProxy, params, false)

				waitForVMAndBatchAttach(ctx, config, svClusterClient, vmSvcNamespace, vmName, []string{})

				bootDiskVolName, currentVM := vmoperator.WaitForBootDiskPVC(ctx, config, svClusterClient, vmSvcNamespace, vmName, nil)
				var bootDiskClaimName string
				for _, vol := range currentVM.Spec.Volumes {
					if vol.Name == bootDiskVolName && vol.PersistentVolumeClaim != nil {
						bootDiskClaimName = vol.PersistentVolumeClaim.ClaimName
					}
				}
				Expect(bootDiskClaimName).ToNot(BeEmpty(), "boot disk volume %q has no PVC claim", bootDiskVolName)
				// VM Operator creates the boot disk PVC, so it is not in params above.
				vmoperator.DeferCleanupWithDumpOnFailure(nil,
					claimDumpIfUnreferenced(clusterProxy, vmSvcNamespace, vmName, bootDiskClaimName))
				volumeNames := make([]string, 0, len(currentVM.Spec.Volumes))
				for _, vol := range currentVM.Spec.Volumes {
					volumeNames = append(volumeNames, vol.Name)
				}

				By("Verify volumes in batch attachment CRD")
				csi.WaitForBatchAttachVolumesToBeAttached(ctx, config, svClusterClient, vmSvcNamespace, vmName, volumeNames)

				By("Verifying the boot disk PVC exists")

				bootDiskPVC := &corev1.PersistentVolumeClaim{}
				bootDiskPVCKey := types.NamespacedName{
					Namespace: vmSvcNamespace,
					Name:      bootDiskVolName,
				}

				Eventually(func(g Gomega) {
					err := svClusterClient.Get(ctx, bootDiskPVCKey, bootDiskPVC)
					g.Expect(err).ToNot(HaveOccurred(), "failed to get boot disk PVC")
					g.Expect(bootDiskPVC).ToNot(BeNil(), "boot disk PVC is nil")
					g.Expect(bootDiskPVC.Status.Phase).To(Equal(corev1.ClaimBound),
						"Expected boot disk PVC to be bound")
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed(), "Timed out waiting for boot disk PVC to be found in status")

				By("Verifying the boot disk becomes managed PVC")
				Eventually(func(g Gomega) {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
					g.Expect(err).ToNot(HaveOccurred())

					var bootDiskVolume *vmopv1.VirtualMachineVolumeStatus

					for i, volStatus := range vm.Status.Volumes {
						if volStatus.Name == bootDiskVolName {
							bootDiskVolume = &vm.Status.Volumes[i]
							break
						}
					}

					g.Expect(bootDiskVolume).ToNot(BeNil(), "Expected to find boot disk volume in status")
					g.Expect(bootDiskVolume.Type).To(Equal(vmopv1.VolumeTypeManaged),
						"Expected boot disk to be of type Managed (PVC)")
					g.Expect(bootDiskVolume.Name).ToNot(BeEmpty(), "Expected boot disk volume to have a name")
					g.Expect(bootDiskVolume.Attached).To(BeTrue(), "Expected boot disk to be attached")
					g.Expect(bootDiskVolume.DiskUUID).ToNot(BeEmpty(), "Expected boot disk to have a disk UUID")

					g.Expect(bootDiskVolume.Limit).ToNot(BeNil(), "Expected volume %s to have a limit", bootDiskVolume.Name)
					_, ok := bootDiskVolume.Limit.AsInt64()
					g.Expect(ok).To(BeTrue(), "Expected volume %s limit to be convertible to int64", bootDiskVolume.Name)

					g.Expect(bootDiskVolume.Requested).ToNot(BeNil(), "Expected volume %s to have a requested", bootDiskVolume.Name)
					_, ok = bootDiskVolume.Requested.AsInt64()
					g.Expect(ok).To(BeTrue(), "Expected volume %s requested to be convertible to int64", bootDiskVolume.Name)

					g.Expect(bootDiskVolume.Used).ToNot(BeNil(), "Expected volume %s to have a used", bootDiskVolume.Name)
					_, ok = bootDiskVolume.Used.AsInt64()
					g.Expect(ok).To(BeTrue(), "Expected volume %s used to be convertible to int64", bootDiskVolume.Name)
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed(), "Timed out waiting for boot disk to become managed PVC")

				By("Creating a new PVC with a different storage class and larger size")
				vCenterClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, clusterProxy.GetKubeconfigPath())

				isVSANEnabled, err := vcenter.IsVSANEnabledCluster(ctx, vCenterClient, clusterProxy.GetKubeconfigPath())
				Expect(err).ToNot(HaveOccurred())
				isVSANDEnabled, err := vcenter.IsVSANDEnabledCluster(ctx, vCenterClient, clusterProxy.GetKubeconfigPath())
				Expect(err).ToNot(HaveOccurred())

				if isVSANDEnabled || isVSANEnabled {
					Skip("Skipping boot disk storage class replacement: EZT storage profile requires non-VSAN datastore")
				}

				// Create a new PVC with a different storage class and larger size.
				newBootDiskPVCName := fmt.Sprintf("%s-new-boot-disk", vmName)
				newBootDiskPVCSize := bootDiskPVC.Spec.Resources.Requests[corev1.ResourceStorage]
				newBootDiskPVCSize.Add(resource.MustParse("1Gi"))
				newBootDiskPVC := &corev1.PersistentVolumeClaim{
					ObjectMeta: metav1.ObjectMeta{
						Name:      newBootDiskPVCName,
						Namespace: vmSvcNamespace,
					},
					Spec: corev1.PersistentVolumeClaimSpec{
						AccessModes: []corev1.PersistentVolumeAccessMode{
							corev1.ReadWriteOnce,
						},
						Resources: corev1.VolumeResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceStorage: newBootDiskPVCSize,
							},
						},
						StorageClassName: ptr.To(eztStorageProfileName),
					},
				}
				vmoperator.DeferCleanupWithDumpOnFailure(nil,
					claimDumpIfUnreferenced(clusterProxy, vmSvcNamespace, vmName, newBootDiskPVCName))
				Expect(svClusterClient.Create(ctx, newBootDiskPVC)).
					To(Succeed(), "failed to create new boot disk PVC with different storage class")

				By("Updating the VM to use the new PVC with different storage class")

				vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
				Expect(err).ToNot(HaveOccurred(), "failed to get VM")

				vmPatch := vm.DeepCopy()
				for i, vol := range vmPatch.Spec.Volumes {
					if vol.PersistentVolumeClaim != nil && vol.PersistentVolumeClaim.ClaimName == bootDiskVolName {
						vmPatch.Spec.Volumes[i].PersistentVolumeClaim.ClaimName = newBootDiskPVCName
						break
					}
				}

				Expect(clusterProxy.GetClient().Patch(ctx, vmPatch, ctrlclient.MergeFrom(vm))).
					To(Succeed(), "failed to update VM with new PVC")

				By("Waiting for the new PVC to be attached and reflected in VM status")
				Eventually(func(g Gomega) {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, vmName)
					g.Expect(err).ToNot(HaveOccurred())

					verifiedInStatus := false

					for _, volStatus := range vm.Status.Volumes {
						if volStatus.Name == bootDiskVolName {
							verifiedInStatus = true

							g.Expect(volStatus.Attached).To(BeTrue())
							g.Expect(volStatus.Limit.Cmp(newBootDiskPVCSize)).To(BeNumerically(">=", 0))
						}
					}

					g.Expect(verifiedInStatus).To(BeTrue(), "Expected to find the new boot disk in status")
				}, config.GetIntervals("default", "wait-virtual-machine-resize")...).
					Should(Succeed(), "Timed out waiting for new PVC to be attached")
			})
		})

		Describe("Brownfield VM Import", func() {
			var (
				vCenterAdminClient *vim25.Client
				clusterMoID        string
				brownfieldVMName   string
				brownfieldVMMoID   string
				importOperation    *mopv1a2.ImportOperation
			)

			BeforeEach(func() {
				// Get vCenter client with admin credentials.
				kubeconfigPath := clusterProxy.GetKubeconfigPath()
				vCenterHostname := vcenter.GetVCPNIDFromKubeconfigFile(ctx, kubeconfigPath)

				var err error

				vCenterAdminClient, err = vcenter.NewVimClient(vCenterHostname, testbed.AdminUsername, testbed.AdminPassword)
				Expect(err).ToNot(HaveOccurred(), "Failed to create vCenter client")

				clusterMoID = GetClusterMoIDForNamespace(ctx, svClusterClient, vmSvcNamespace)
				brownfieldVMName = fmt.Sprintf("brownfield-vm-hardware-%s", capiutil.RandomString(4))
			})

			AfterEach(func() {
				CleanupBrownfieldVM(ctx, BrownfieldVMCleanupInput{
					VCenterAdminClient: vCenterAdminClient,
					BrownfieldVMName:   brownfieldVMName,
					BrownfieldVMMoID:   brownfieldVMMoID,
					ImportOperation:    importOperation,
					SVClusterClient:    svClusterClient,
				})
				vcenter.LogoutVimClient(vCenterAdminClient)
			})

			It("Import brownfield VM with hardware should succeed", func() {
				By("Creating a brownfield VM by deploying from content library template using govmomi")

				result := ImportBrownfieldVM(ImportBrownfieldVMInput{
					Ctx:                ctx,
					Config:             config,
					VCenterAdminClient: vCenterAdminClient,
					SVClusterClient:    svClusterClient,
					Namespace:          vmSvcNamespace,
					ClusterMoID:        clusterMoID,
					BrownfieldVMName:   brownfieldVMName,
					StorageClassName:   clusterResources.StorageClassName,
					VMClassName:        clusterResources.VMClassName,
					ImportOpName:       fmt.Sprintf("import-%s", vmName),
					BeforePowerOn: func(ctx context.Context, brownfieldVM *object.VirtualMachine) error {
						By("Adding additional hardware to the brownfield VM before power-on and import")

						var moVM mo.VirtualMachine
						if err := brownfieldVM.Properties(ctx, brownfieldVM.Reference(),
							[]string{"config.hardware.device", "datastore"}, &moVM); err != nil {
							return fmt.Errorf("failed to get VM properties: %w", err)
						}

						var deviceChanges []vimtypes.BaseVirtualDeviceConfigSpec

						// Add a ParaVirtual SCSI controller (bus 1).
						pvscsiController := &vimtypes.ParaVirtualSCSIController{
							VirtualSCSIController: vimtypes.VirtualSCSIController{
								SharedBus: vimtypes.VirtualSCSISharingNoSharing,
								VirtualController: vimtypes.VirtualController{
									BusNumber: 1,
									VirtualDevice: vimtypes.VirtualDevice{
										Key: -1,
									},
								},
							},
						}
						deviceChanges = append(deviceChanges, &vimtypes.VirtualDeviceConfigSpec{
							Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
							Device:    pvscsiController,
						})
						e2eframework.Logf("Adding ParaVirtual SCSI controller (bus 1)")

						// Add a SATA controller (bus 0).
						sataController := &vimtypes.VirtualAHCIController{
							VirtualSATAController: vimtypes.VirtualSATAController{
								VirtualController: vimtypes.VirtualController{
									BusNumber: 0,
									VirtualDevice: vimtypes.VirtualDevice{
										Key: -2,
									},
								},
							},
						}
						deviceChanges = append(deviceChanges, &vimtypes.VirtualDeviceConfigSpec{
							Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
							Device:    sataController,
						})
						e2eframework.Logf("Adding SATA controller (bus 0)")

						// Add a 5MB disk attached to the new SCSI controller.
						if len(moVM.Datastore) == 0 {
							return fmt.Errorf("VM has no datastores")
						}
						datastoreRef := moVM.Datastore[0]
						disk := &vimtypes.VirtualDisk{
							VirtualDevice: vimtypes.VirtualDevice{
								Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
									DiskMode:        string(vimtypes.VirtualDiskModePersistent),
									ThinProvisioned: new(true),
									VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
										Datastore: &datastoreRef,
									},
								},
								ControllerKey: pvscsiController.Key,
								UnitNumber:    vimtypes.NewInt32(0),
							},
							CapacityInBytes: 5 * 1024 * 1024, // 5MB
						}
						deviceChanges = append(deviceChanges, &vimtypes.VirtualDeviceConfigSpec{
							Operation:     vimtypes.VirtualDeviceConfigSpecOperationAdd,
							FileOperation: vimtypes.VirtualDeviceConfigSpecFileOperationCreate,
							Device:        disk,
						})
						e2eframework.Logf("Adding 5MB disk on new SCSI controller")

						configSpec := vimtypes.VirtualMachineConfigSpec{
							DeviceChange: deviceChanges,
							ExtraConfig: []vimtypes.BaseOptionValue{
								&vimtypes.OptionValue{
									Key:   "test.brownfield.import",
									Value: "true",
								},
							},
						}
						reconfigTask, err := brownfieldVM.Reconfigure(ctx, configSpec)
						if err != nil {
							return fmt.Errorf("failed to reconfigure VM with new hardware: %w", err)
						}
						if err := reconfigTask.Wait(ctx); err != nil {
							return fmt.Errorf("failed to wait for VM reconfiguration: %w", err)
						}
						e2eframework.Logf("Successfully added hardware to brownfield VM")
						return nil
					},
				})
				brownfieldVMMoID = result.BrownfieldVMMoID
				importedVMName := result.ImportedVMName

				// Retrieve the ImportOperation CR for cleanup.
				importOperation = &mopv1a2.ImportOperation{}
				_ = svClusterClient.Get(ctx, ctrlclient.ObjectKey{
					Namespace: vmSvcNamespace,
					Name:      fmt.Sprintf("import-%s", vmName),
				}, importOperation)

				vmoperator.DeferCleanupVirtualMachine(config, svClusterClient, clusterProxy.GetKubeconfigPath(),
					vmSvcNamespace, importedVMName, false,
					hardwareVMDumps(clusterProxy, vmSvcNamespace, importedVMName)...)

				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, importedVMName, vmopv1.VirtualMachinePowerStateOn)

				By("Verifying controllers in status")
				verifyCreatedControllersCount(ctx, config, svClusterClient, vmSvcNamespace, importedVMName, map[vmopv1.VirtualControllerType]int{
					vmopv1.VirtualControllerTypeIDE:  2,
					vmopv1.VirtualControllerTypeSCSI: 2,
					vmopv1.VirtualControllerTypeSATA: 1,
				})

				By("Waiting on virtual machine conditions to become true")

				conditions := []metav1.Condition{
					{
						Type:   consts.VMUnmanagedVolumesBackfilledCondition,
						Status: metav1.ConditionTrue,
					},
					{
						Type:   string(vmopv1.VirtualMachineDiskPromotionSynced),
						Status: metav1.ConditionTrue,
					},
					{
						Type:   consts.VMUnmanagedVolumesRegisteredCondition,
						Status: metav1.ConditionTrue,
					},
				}
				for _, condition := range conditions {
					vmoperator.WaitOnVirtualMachineCondition(ctx, config, svClusterClient, vmSvcNamespace, importedVMName, condition)
				}

				By("Verifying volumes in VM status")

				volumeNames := make([]string, 0)

				Eventually(func(g Gomega) {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, importedVMName)
					g.Expect(err).ToNot(HaveOccurred())

					volumeNames = make([]string, 0)

					for i, vol := range vm.Status.Volumes {
						volName := vol.Name
						volumeNames = append(volumeNames, volName)
						g.Expect(volName).ToNot(BeEmpty(), "Expected volume, volumes[%d] to have a name", i)
						g.Expect(vol).ToNot(BeNil(), "Expected to find volume %s in status", volName)
						g.Expect(vol.Type).To(Equal(vmopv1.VolumeTypeManaged),
							"Expected volume to be of type Managed (PVC)")
						g.Expect(vol.Attached).To(BeTrue(), "Expected volume %s to be attached", volName)
						g.Expect(vol.DiskUUID).ToNot(BeEmpty(), "Expected volume %s to have a disk UUID", volName)

						g.Expect(vol.Limit).ToNot(BeNil(), "Expected volume %s to have a limit", volName)
						_, ok := vol.Limit.AsInt64()
						g.Expect(ok).To(BeTrue(), "Expected volume %s to have a limit", volName)

						g.Expect(vol.Requested).ToNot(BeNil(), "Expected volume %s to have a requested", volName)
						_, ok = vol.Requested.AsInt64()
						g.Expect(ok).To(BeTrue(), "Expected volume %s to have a requested", volName)

						g.Expect(vol.Used).ToNot(BeNil(), "Expected volume %s to have a used", volName)
						_, ok = vol.Used.AsInt64()
						g.Expect(ok).To(BeTrue(), "Expected volume %s to have a used", volName)
					}
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed(), "Timed out waiting for volumes to be found in status")

				if allDisksArePVCapabilityEnabled {
					By("Verify volumes in batch attachment CRD")
					csi.WaitForBatchAttachVolumesToBeAttached(ctx, config, svClusterClient, vmSvcNamespace, importedVMName, volumeNames)

					By("Verifying volumes have a PVC")

					for _, volName := range volumeNames {
						pvc := &corev1.PersistentVolumeClaim{}
						pvcKey := ctrlclient.ObjectKey{
							Namespace: vmSvcNamespace,
							Name:      volName,
						}
						err := svClusterClient.Get(ctx, pvcKey, pvc)
						Expect(err).ToNot(HaveOccurred(), "Failed to get PVC %s", volName)
						Expect(pvc.Status.Phase).To(Equal(corev1.ClaimBound),
							"Expected PVC %s to be bound", volName)
					}
				}
			})

			It("Detaching an unmanaged disk before VM deletion preserves its PVC", func() {
				if !allDisksArePVCapabilityEnabled {
					Skip("AllDisksArePVCs capability is not enabled")
				}

				const (
					removedDiskCapacity = 5 * 1024 * 1024 // 5MB, OwnerRef expected to be removed
					keptDiskCapacity    = 6 * 1024 * 1024 // 6MB, OwnerRef expected to be kept via annotation
				)

				addUnmanagedDisk := func(
					ctx context.Context,
					brownfieldVM *object.VirtualMachine,
					scsiControllerKey int32,
					datastoreRef vimtypes.ManagedObjectReference,
					unitNumber int32,
					capacity int64,
				) error {
					disk := &vimtypes.VirtualDisk{
						VirtualDevice: vimtypes.VirtualDevice{
							Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
								DiskMode:        string(vimtypes.VirtualDiskModePersistent),
								ThinProvisioned: new(true),
								VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
									Datastore: &datastoreRef,
								},
							},
							ControllerKey: scsiControllerKey,
							UnitNumber:    vimtypes.NewInt32(unitNumber),
						},
						CapacityInBytes: capacity,
					}

					reconfigTask, err := brownfieldVM.Reconfigure(ctx, vimtypes.VirtualMachineConfigSpec{
						DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
							&vimtypes.VirtualDeviceConfigSpec{
								Operation:     vimtypes.VirtualDeviceConfigSpecOperationAdd,
								FileOperation: vimtypes.VirtualDeviceConfigSpecFileOperationCreate,
								Device:        disk,
							},
						},
					})
					if err != nil {
						return fmt.Errorf("failed to reconfigure VM with new disk: %w", err)
					}
					if err := reconfigTask.Wait(ctx); err != nil {
						return fmt.Errorf("failed to wait for VM reconfiguration: %w", err)
					}
					return nil
				}

				By("Creating a brownfield VM by deploying from content library template using govmomi")

				result := ImportBrownfieldVM(ImportBrownfieldVMInput{
					Ctx:                ctx,
					Config:             config,
					VCenterAdminClient: vCenterAdminClient,
					SVClusterClient:    svClusterClient,
					Namespace:          vmSvcNamespace,
					ClusterMoID:        clusterMoID,
					BrownfieldVMName:   brownfieldVMName,
					StorageClassName:   clusterResources.StorageClassName,
					VMClassName:        clusterResources.VMClassName,
					ImportOpName:       fmt.Sprintf("import-%s", vmName),
					BeforePowerOn: func(ctx context.Context, brownfieldVM *object.VirtualMachine) error {
						By("Adding two extra unmanaged disks to the brownfield VM before power-on and import")

						var moVM mo.VirtualMachine
						if err := brownfieldVM.Properties(ctx, brownfieldVM.Reference(),
							[]string{"config.hardware.device", "datastore"}, &moVM); err != nil {
							return fmt.Errorf("failed to get VM properties: %w", err)
						}

						if len(moVM.Datastore) == 0 {
							return fmt.Errorf("VM has no datastores")
						}
						datastoreRef := moVM.Datastore[0]

						var scsiControllerKey int32
						for _, dev := range moVM.Config.Hardware.Device {
							if scsi, ok := dev.(vimtypes.BaseVirtualSCSIController); ok {
								scsiControllerKey = scsi.GetVirtualSCSIController().Key
								break
							}
						}
						if scsiControllerKey == 0 {
							return fmt.Errorf("VM has no SCSI controller")
						}

						if err := addUnmanagedDisk(ctx, brownfieldVM, scsiControllerKey, datastoreRef, 1, removedDiskCapacity); err != nil {
							return err
						}
						if err := addUnmanagedDisk(ctx, brownfieldVM, scsiControllerKey, datastoreRef, 2, keptDiskCapacity); err != nil {
							return err
						}
						e2eframework.Logf("Successfully added two unmanaged disks to brownfield VM")
						return nil
					},
				})
				brownfieldVMMoID = result.BrownfieldVMMoID
				importedVMName := result.ImportedVMName

				importOperation = &mopv1a2.ImportOperation{}
				_ = svClusterClient.Get(ctx, ctrlclient.ObjectKey{
					Namespace: vmSvcNamespace,
					Name:      fmt.Sprintf("import-%s", vmName),
				}, importOperation)

				vmoperator.DeferCleanupVirtualMachine(config, svClusterClient, clusterProxy.GetKubeconfigPath(),
					vmSvcNamespace, importedVMName, false,
					hardwareVMDumps(clusterProxy, vmSvcNamespace, importedVMName)...)

				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, importedVMName, vmopv1.VirtualMachinePowerStateOn)

				By("Waiting for the unmanaged disks to be backfilled and registered as PVCs")

				conditions := []metav1.Condition{
					{Type: "VirtualMachineUnmanagedVolumesBackfilled", Status: metav1.ConditionTrue},
					{Type: "VirtualMachineUnmanagedVolumesRegistered", Status: metav1.ConditionTrue},
				}
				for _, condition := range conditions {
					vmoperator.WaitOnVirtualMachineCondition(ctx, config, svClusterClient, vmSvcNamespace, importedVMName, condition)
				}

				By("Finding the PVCs that back the two added disks")

				var (
					removedPVCName string
					keptPVCName    string
					vmUID          types.UID
				)

				findVolumeByCapacity := func(vm *vmopv1.VirtualMachine, capacity int64) string {
					for _, vol := range vm.Status.Volumes {
						if vol.Limit == nil {
							continue
						}
						if limit, ok := vol.Limit.AsInt64(); ok && limit == capacity {
							return vol.Name
						}
					}
					return ""
				}

				Eventually(func(g Gomega) {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, importedVMName)
					g.Expect(err).ToNot(HaveOccurred())
					vmUID = vm.UID

					removedPVCName = findVolumeByCapacity(vm, removedDiskCapacity)
					keptPVCName = findVolumeByCapacity(vm, keptDiskCapacity)
					g.Expect(removedPVCName).ToNot(BeEmpty(), "Expected to find the 5MB disk among registered volumes")
					g.Expect(keptPVCName).ToNot(BeEmpty(), "Expected to find the 6MB disk among registered volumes")
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed(), "Timed out waiting for the added disks to be registered as PVCs")

				getPVC := func(name string) *corev1.PersistentVolumeClaim {
					pvc := &corev1.PersistentVolumeClaim{}
					Expect(svClusterClient.Get(ctx, ctrlclient.ObjectKey{
						Namespace: vmSvcNamespace,
						Name:      name,
					}, pvc)).To(Succeed(), "Failed to get registered PVC %s", name)
					return pvc
				}

				hasVMOwnerRef := func(pvc *corev1.PersistentVolumeClaim) bool {
					for _, ref := range pvc.OwnerReferences {
						if ref.Kind == "VirtualMachine" && ref.UID == vmUID {
							return true
						}
					}
					return false
				}

				removedPVC := getPVC(removedPVCName)
				Expect(hasVMOwnerRef(removedPVC)).To(BeTrue(), "Expected PVC %s to have an OwnerRef to VM %s", removedPVCName, importedVMName)

				DeferCleanup(func() {
					By("Cleaning up the orphaned PVC")
					_ = svClusterClient.Delete(ctx, removedPVC)
				})

				keptPVC := getPVC(keptPVCName)
				Expect(hasVMOwnerRef(keptPVC)).To(BeTrue(), "Expected PVC %s to have an OwnerRef to VM %s", keptPVCName, importedVMName)

				By("Annotating one of the PVCs with vmoperator.vmware.com/keep-owner-ref")

				keptPVCPatch := keptPVC.DeepCopy()
				if keptPVCPatch.Annotations == nil {
					keptPVCPatch.Annotations = map[string]string{}
				}
				keptPVCPatch.Annotations[pkgconst.KeepOwnerRefAnnotationKey] = ""
				Expect(svClusterClient.Patch(ctx, keptPVCPatch, ctrlclient.MergeFrom(keptPVC))).
					To(Succeed(), "Failed to annotate PVC %s", keptPVCName)

				By("Marking the two backfilled volumes as removable")

				vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, importedVMName)
				Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")

				removablePatch := vm.DeepCopy()
				for i, vol := range removablePatch.Spec.Volumes {
					if vol.Name == removedPVCName || vol.Name == keptPVCName {
						removablePatch.Spec.Volumes[i].Removable = ptr.To(true)
					}
				}

				Expect(clusterProxy.GetClient().Patch(ctx, removablePatch, ctrlclient.MergeFrom(vm))).
					To(Succeed(), "failed to mark the two disks as removable")

				By("Detaching both disks via the VirtualMachine spec, keeping the underlying files (simulating a user detach)")

				vm, err = utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, importedVMName)
				Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine")

				vmPatch := vm.DeepCopy()
				vmPatch.Spec.Volumes = nil
				for _, vol := range vm.Spec.Volumes {
					if vol.Name != removedPVCName && vol.Name != keptPVCName {
						vmPatch.Spec.Volumes = append(vmPatch.Spec.Volumes, vol)
					}
				}

				Expect(clusterProxy.GetClient().Patch(ctx, vmPatch, ctrlclient.MergeFrom(vm))).
					To(Succeed(), "failed to patch virtualmachine to detach the two disks")

				By("Waiting for the VirtualMachine to no longer report the detached disks as attached")

				Eventually(func(g Gomega) {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, importedVMName)
					g.Expect(err).ToNot(HaveOccurred())

					for _, vol := range vm.Status.Volumes {
						g.Expect(vol.Name).ToNot(Equal(removedPVCName),
							"Expected disk %s to no longer be attached to the VM", removedPVCName)
						g.Expect(vol.Name).ToNot(Equal(keptPVCName),
							"Expected disk %s to no longer be attached to the VM", keptPVCName)
					}
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed(), "Timed out waiting for the VM to drop the detached disks from status.volumes")

				By("Deleting the VirtualMachine")
				Expect(svClusterClient.Delete(ctx, &vmopv1.VirtualMachine{
					ObjectMeta: metav1.ObjectMeta{Namespace: vmSvcNamespace, Name: importedVMName},
				})).To(Succeed(), "failed to delete virtualmachine")

				Eventually(func(g Gomega) {
					_, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, importedVMName)
					g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
				}, config.GetIntervals("default", "wait-virtual-machine-creation")...).
					Should(Succeed(), "Timed out waiting for the VirtualMachine to be deleted")

				By("Verifying the non-annotated detached PVC survives with its OwnerRef removed")

				Eventually(func(g Gomega) {
					got := getPVC(removedPVCName)
					g.Expect(hasVMOwnerRef(got)).To(BeFalse(), "Expected VM OwnerRef to be removed from PVC %s", removedPVCName)
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed())

				By("Verifying the annotated detached PVC keeps its OwnerRef and is garbage collected")

				Eventually(func(g Gomega) {
					got := &corev1.PersistentVolumeClaim{}
					err := svClusterClient.Get(ctx, ctrlclient.ObjectKey{
						Namespace: vmSvcNamespace,
						Name:      keptPVCName,
					}, got)
					g.Expect(apierrors.IsNotFound(err)).To(BeTrue(),
						"Expected annotated PVC %s to be garbage collected once its owning VM was deleted", keptPVCName)
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed())
			})

			It("Import brownfield VM with shared SCSI controller and shared disk should succeed", Label("experimental"), func() {
				skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.MultiWriterDiskVMotionCapabilityName)

				vCenterClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, clusterProxy.GetKubeconfigPath())

				isVSANEnabled, err := vcenter.IsVSANEnabledCluster(ctx, vCenterClient, clusterProxy.GetKubeconfigPath())
				Expect(err).ToNot(HaveOccurred())
				isVSANDEnabled, err := vcenter.IsVSANDEnabledCluster(ctx, vCenterClient, clusterProxy.GetKubeconfigPath())
				Expect(err).ToNot(HaveOccurred())

				if isVSANDEnabled || isVSANEnabled {
					Skip("Skipping EZT storage profile tests as VSAN Datastore is present")
				}

				importOpName := fmt.Sprintf("import-shared-disk-%s", capiutil.RandomString(4))

				result := ImportBrownfieldVM(ImportBrownfieldVMInput{
					Ctx:                ctx,
					Config:             config,
					VCenterAdminClient: vCenterAdminClient,
					SVClusterClient:    svClusterClient,
					Namespace:          vmSvcNamespace,
					ClusterMoID:        clusterMoID,
					BrownfieldVMName:   brownfieldVMName,
					StorageClassName:   eztStorageProfileName,
					ImportOpName:       importOpName,
					BeforePowerOn: func(ctx context.Context, vm *object.VirtualMachine) error {
						By("Adding shared SCSI controller with physical sharing mode and shared disk")
						if err := addSharedMultiWriterDisk(ctx, vm, eztStoragePolicyID); err != nil {
							return err
						}
						e2eframework.Logf("Successfully added shared SCSI controller and shared disk to brownfield VM")
						return nil
					},
				})

				brownfieldVMMoID = result.BrownfieldVMMoID
				importedVMName := result.ImportedVMName

				// Retrieve the ImportOperation CR so AfterEach can clean it up.
				importOperation = &mopv1a2.ImportOperation{}
				_ = svClusterClient.Get(ctx, ctrlclient.ObjectKey{
					Namespace: vmSvcNamespace,
					Name:      importOpName,
				}, importOperation)

				vmoperator.DeferCleanupVirtualMachine(config, svClusterClient, clusterProxy.GetKubeconfigPath(),
					vmSvcNamespace, importedVMName, false,
					hardwareVMDumps(clusterProxy, vmSvcNamespace, importedVMName)...)

				By("Verifying VM is imported and powered on")
				vmoperator.WaitForVirtualMachinePowerState(ctx, config, svClusterClient, vmSvcNamespace, importedVMName, vmopv1.VirtualMachinePowerStateOn)
				e2eframework.Logf("Imported VM %s is powered on", importedVMName)

				By("Verifying shared SCSI controller in VM status")
				verifyCreatedControllersCount(ctx, config, svClusterClient, vmSvcNamespace, importedVMName, map[vmopv1.VirtualControllerType]int{
					vmopv1.VirtualControllerTypeIDE:  2,
					vmopv1.VirtualControllerTypeSCSI: 2,
				})

				Eventually(func(g Gomega) {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, importedVMName)
					g.Expect(err).ToNot(HaveOccurred())

					idx := slices.IndexFunc(vm.Spec.Hardware.SCSIControllers, func(c vmopv1.SCSIControllerSpec) bool {
						return c.BusNumber == 1 && c.SharingMode == vmopv1.VirtualControllerSharingModePhysical
					})
					g.Expect(idx).To(BeNumerically(">=", 0), "Expected to find shared SCSI controller with physical sharing mode")
					if idx >= 0 {
						c := vm.Spec.Hardware.SCSIControllers[idx]
						e2eframework.Logf("Found shared SCSI controller: bus=%d, sharingMode=%s", c.BusNumber, c.SharingMode)
					}
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed(), "Timed out waiting for shared controller verification")

				conditions := []metav1.Condition{
					{
						Type:   consts.VMUnmanagedVolumesBackfilledCondition,
						Status: metav1.ConditionTrue,
					},
					{
						Type:   consts.VMUnmanagedVolumesRegisteredCondition,
						Status: metav1.ConditionTrue,
					},
				}
				for _, condition := range conditions {
					vmoperator.WaitOnVirtualMachineCondition(ctx, config, svClusterClient, vmSvcNamespace, importedVMName, condition)
				}

				By("Verifying shared disk volume has MultiWriter sharing mode")
				Eventually(func(g Gomega) {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, importedVMName)
					g.Expect(err).ToNot(HaveOccurred())

					idx := slices.IndexFunc(vm.Status.Volumes, func(v vmopv1.VirtualMachineVolumeStatus) bool {
						return v.ControllerType == vmopv1.VirtualControllerTypeSCSI &&
							*v.ControllerBusNumber == 1 &&
							*v.UnitNumber == 0
					})
					g.Expect(idx).To(BeNumerically(">=", 0), "Expected to find shared disk on SCSI bus 1 unit 0")
					if idx >= 0 {
						vol := vm.Status.Volumes[idx]
						e2eframework.Logf("Found shared disk volume: name=%s, sharingMode=%s, controllerBus=%d, unit=%d",
							vol.Name, vol.SharingMode, *vol.ControllerBusNumber, *vol.UnitNumber)
						g.Expect(vol.SharingMode).To(Equal(vmopv1.VolumeSharingModeMultiWriter),
							"Expected shared disk to have sharingMode=MultiWriter")
					}
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed(), "Timed out waiting for shared disk volume verification")

				By("Verifying PVC for shared disk is created and bound")
				Eventually(func(g Gomega) {
					vm, err := utils.GetVirtualMachine(ctx, svClusterClient, vmSvcNamespace, importedVMName)
					g.Expect(err).ToNot(HaveOccurred())

					idx := slices.IndexFunc(vm.Status.Volumes, func(v vmopv1.VirtualMachineVolumeStatus) bool {
						return v.ControllerType == vmopv1.VirtualControllerTypeSCSI &&
							*v.ControllerBusNumber == 1 &&
							*v.UnitNumber == 0
					})
					g.Expect(idx).To(BeNumerically(">=", 0), "Expected to find shared disk volume for PVC verification")
					if idx >= 0 {
						vol := vm.Status.Volumes[idx]
						pvc := &corev1.PersistentVolumeClaim{}
						g.Expect(svClusterClient.Get(ctx, ctrlclient.ObjectKey{
							Namespace: vmSvcNamespace,
							Name:      vol.Name,
						}, pvc)).To(Succeed(), "Failed to get PVC %s", vol.Name)

						e2eframework.Logf("PVC %s annotations: %v", vol.Name, pvc.Annotations)
						e2eframework.Logf("PVC %s spec: storageClass=%s, volumeMode=%v, accessModes=%v",
							vol.Name, *pvc.Spec.StorageClassName, *pvc.Spec.VolumeMode, pvc.Spec.AccessModes)

						g.Expect(pvc.Status.Phase).To(Equal(corev1.ClaimBound),
							"Expected PVC %s to be bound", vol.Name)
					}
				}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).
					Should(Succeed(), "Timed out waiting for PVC verification")

				e2eframework.Logf("Successfully verified shared disk import with MultiWriter sharing mode")
			})
		})

		Describe("Multi-Writer and Encryption Validation Webhook", Label("extended-functional"), func() {
			BeforeAll(func() {
				By("Ensuring encryption storage policy and class in test namespace (shared with VMEncryptionSpec)")
				vCenterClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, clusterProxy.GetKubeconfigPath())

				Expect(utils.EnsureE2EEncryptionStorageInNamespace(ctx, vCenterClient, wcpClient,
					svClusterClient, *config,
					vmSvcNamespace, clusterResources.StorageClassName)).To(Succeed(),
					"failed to ensure encryption storage in namespace %s", vmSvcNamespace)
			})

			It("should reject a VM whose encrypted PVC uses MultiWriter sharing mode", func() {
				pvcs := createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName: utils.E2EEncryptionStorageClassName,
					AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
					VolumeMode:       ptr.To(corev1.PersistentVolumeBlock),
				}, 1)
				pvcSpec := pvcs[0]

				By("Creating the encrypted PVC before the VM")
				pvc, pvcErr := manifestbuilders.PersistentVolumeClaim(pvcSpec)
				Expect(pvcErr).ToNot(HaveOccurred(), "failed to build encrypted PVC %s", pvcSpec.ClaimName)
				Expect(svClusterClient.Create(ctx, pvc)).To(Succeed(), "failed to create encrypted PVC %s", pvcSpec.ClaimName)
				DeferCleanup(func() {
					_ = svClusterClient.Delete(ctx, &corev1.PersistentVolumeClaim{
						ObjectMeta: metav1.ObjectMeta{
							Name:      pvcSpec.ClaimName,
							Namespace: vmSvcNamespace,
						},
					})
				})

				By("Attempting to create VM with encrypted PVC in MultiWriter mode (should be webhook-rejected)")
				vm := &vmopv1.VirtualMachine{
					ObjectMeta: metav1.ObjectMeta{
						Name:      vmName,
						Namespace: vmSvcNamespace,
					},
					Spec: vmopv1.VirtualMachineSpec{
						ClassName:    clusterResources.VMClassName,
						ImageName:    linuxVMIName,
						StorageClass: clusterResources.StorageClassName,
						Volumes: []vmopv1.VirtualMachineVolume{
							{
								Name: pvcSpec.VolumeName,
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: pvcSpec.ClaimName,
										},
									},
								},
								SharingMode: vmopv1.VolumeSharingModeMultiWriter,
							},
						},
					},
				}

				err := svClusterClient.Create(ctx, vm)
				Expect(err).To(HaveOccurred(),
					"expected webhook to reject VM with encrypted PVC in MultiWriter sharing mode")
				Expect(err.Error()).To(ContainSubstring("MultiWriter disk sharing is not supported for encrypted volumes"),
					"expected webhook rejection message about encrypted MultiWriter disks")
			})

			It("should reject a VM whose encrypted PVC is on a physical-sharing SCSI controller", func() {
				pvcs := createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName:    utils.E2EEncryptionStorageClassName,
					ControllerType:      ptr.To(vmopv1.VirtualControllerTypeSCSI),
					ControllerBusNumber: ptr.To(int32(1)),
					AccessModes:         []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
					VolumeMode:          ptr.To(corev1.PersistentVolumeBlock),
				}, 1)
				pvcSpec := pvcs[0]

				By("Creating the encrypted PVC before the VM")
				pvc, pvcErr := manifestbuilders.PersistentVolumeClaim(pvcSpec)
				Expect(pvcErr).ToNot(HaveOccurred(), "failed to build encrypted PVC %s", pvcSpec.ClaimName)
				Expect(svClusterClient.Create(ctx, pvc)).To(Succeed(), "failed to create encrypted PVC %s", pvcSpec.ClaimName)
				DeferCleanup(func() {
					_ = svClusterClient.Delete(ctx, &corev1.PersistentVolumeClaim{
						ObjectMeta: metav1.ObjectMeta{
							Name:      pvcSpec.ClaimName,
							Namespace: vmSvcNamespace,
						},
					})
				})

				vm := &vmopv1.VirtualMachine{
					ObjectMeta: metav1.ObjectMeta{
						Name:      vmName,
						Namespace: vmSvcNamespace,
					},
					Spec: vmopv1.VirtualMachineSpec{
						ClassName:    clusterResources.VMClassName,
						ImageName:    linuxVMIName,
						StorageClass: clusterResources.StorageClassName,
						Hardware: &vmopv1.VirtualMachineHardwareSpec{
							SCSIControllers: []vmopv1.SCSIControllerSpec{
								{
									BusNumber:   1,
									Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
									SharingMode: vmopv1.VirtualControllerSharingModePhysical,
								},
							},
						},
						Volumes: []vmopv1.VirtualMachineVolume{
							{
								Name: pvcSpec.VolumeName,
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: pvcSpec.ClaimName,
										},
									},
								},
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(1)),
							},
						},
					},
				}

				By("Attempting to create VM with encrypted PVC on physical-sharing controller (should be webhook-rejected)")
				err := svClusterClient.Create(ctx, vm)
				Expect(err).To(HaveOccurred(),
					"expected webhook to reject VM with encrypted PVC on physical-sharing SCSI controller")
				Expect(err.Error()).To(ContainSubstring("not supported for encrypted volumes"),
					"expected webhook rejection message about encrypted volumes and controller sharing")
			})

			It("should allow a non-encrypted VM with a physical-sharing SCSI controller", func() {
				vCenterClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, clusterProxy.GetKubeconfigPath())

				isVSANEnabled, err := vcenter.IsVSANEnabledCluster(ctx, vCenterClient, clusterProxy.GetKubeconfigPath())
				Expect(err).ToNot(HaveOccurred())
				isVSANDEnabled, err := vcenter.IsVSANDEnabledCluster(ctx, vCenterClient, clusterProxy.GetKubeconfigPath())
				Expect(err).ToNot(HaveOccurred())

				if isVSANDEnabled || isVSANEnabled {
					Skip("Skipping EZT storage profile tests as VSAN Datastore is present")
				}

				pvcs := createPvcsFromSpec(input, vmName, manifestbuilders.PVC{
					StorageClassName:    eztStorageProfileName,
					ControllerType:      ptr.To(vmopv1.VirtualControllerTypeSCSI),
					ControllerBusNumber: ptr.To(int32(1)),
					UnitNumber:          ptr.To(int32(0)),
					AccessModes:         []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
					VolumeMode:          ptr.To(corev1.PersistentVolumeBlock),
				}, 1)

				hardware := vmopv1.VirtualMachineHardwareSpec{
					SCSIControllers: []vmopv1.SCSIControllerSpec{
						{
							BusNumber:   1,
							Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
							SharingMode: vmopv1.VirtualControllerSharingModePhysical,
						},
					},
				}

				By("Creating non-encrypted VM with physical-sharing SCSI controller")
				createHardwareVMWithPVCs(ctx, config, clusterProxy, manifestbuilders.VirtualMachineParams{
					Namespace:        vmSvcNamespace,
					Name:             vmName,
					ImageName:        linuxVMIName,
					VMClassName:      bootTraceClassName,
					StorageClassName: clusterResources.StorageClassName,
					PVCs:             pvcs,
					Hardware:         &hardware,
				}, false)

				By("Waiting for the VM to power on with shared PVCs attached")
				volumeNames := make([]string, len(pvcs))
				for i, pvc := range pvcs {
					volumeNames[i] = pvc.VolumeName
				}

				backfilledVolumes := getBackfilledVolumes(ctx, config, svClusterClient, vmSvcNamespace, vmName, allDisksArePVCapabilityEnabled)
				volumeNames = append(volumeNames, backfilledVolumes...)
				waitForVMAndBatchAttach(ctx, config, svClusterClient, vmSvcNamespace, vmName, volumeNames)

				By("Verifying the physical-sharing controller is reflected in VM status")
				verifyCreatedControllersCount(ctx, config, svClusterClient, vmSvcNamespace, vmName,
					map[vmopv1.VirtualControllerType]int{
						vmopv1.VirtualControllerTypeSCSI: 2,
						vmopv1.VirtualControllerTypeIDE:  2,
					},
				)
			})
		})

		Describe("VM with late-binding PVC powers on", Label("core-functional"), func() {
			const wffcSpecName = "wffc-poweron"

			var (
				wffcPVC    manifestbuilders.PVC
				wffcVMName string
				wffcSCName string
			)

			BeforeAll(func() {
				skipper.SkipUnlessInfraIs(config.InfraConfig.InfraName, consts.WCP)

				wffcSCName = clusterResources.StorageClassName + "-latebinding"

				By("Verifying the late-binding storage class exists and uses WaitForFirstConsumer mode")
				sc := &storagev1.StorageClass{}
				err := svClusterClient.Get(ctx, ctrlclient.ObjectKey{Name: wffcSCName}, sc)
				if err != nil {
					Skip(fmt.Sprintf("storage class %q not found — skipping WFFC late-binding test: %v",
						wffcSCName, err))
				}
				if sc.VolumeBindingMode == nil ||
					*sc.VolumeBindingMode != storagev1.VolumeBindingWaitForFirstConsumer {
					Skip(fmt.Sprintf(
						"storage class %q has binding mode %v (not WaitForFirstConsumer) — skipping WFFC test",
						wffcSCName, sc.VolumeBindingMode))
				}

				By("Ensuring the WFFC storage class is associated with the test namespace")
				podVMOnStretchedSupervisorEnabled := utils.IsFssEnabled(ctx, svClusterClient,
					config.GetVariable("VMOPNamespace"),
					config.GetVariable("VMOPDeploymentName"),
					config.GetVariable("VMOPManagerCommand"),
					config.GetVariable("EnvFSSPodVMOnStretchedSupervisor"))
				utils.EnsureStorageClassInNamespace(ctx, svClusterClient, vmSvcNamespace,
					wffcSCName, podVMOnStretchedSupervisorEnabled, *config)
			})

			BeforeEach(func() {
				wffcVMName = fmt.Sprintf("%s-%s", wffcSpecName, capiutil.RandomString(4))

				volumePrefix := fmt.Sprintf("%s-pvc-%s", wffcVMName, capiutil.RandomString(4))
				wffcPVC = manifestbuilders.PVC{
					Namespace:        vmSvcNamespace,
					VolumeName:       fmt.Sprintf("%s-volume", volumePrefix),
					ClaimName:        fmt.Sprintf("%s-claim", volumePrefix),
					StorageClassName: wffcSCName,
					RequestSize:      "1Mi",
				}
			})

			It("should bind the PVC and power on the VM within a reasonable timeout", func() {
				By("Pre-creating a standalone PVC backed by the WFFC storage class")
				claim, err := manifestbuilders.PersistentVolumeClaim(wffcPVC)
				Expect(err).ToNot(HaveOccurred(), "failed to build WFFC PVC")
				deferCleanupPVCs(clusterProxy, claim)
				// Dump the PVC even if the VM is never created, since the
				// Consistently below may fail before the VM exists.
				vmoperator.DeferCleanupWithDumpOnFailure(nil, pvcDumps(clusterProxy, claim)...)
				Expect(svClusterClient.Create(ctx, claim)).To(Succeed(),
					"failed to pre-create WFFC PVC %q", wffcPVC.ClaimName)

				By("Verifying the PVC remains Pending before any consumer is created")
				Consistently(func(g Gomega) {
					pvc := &corev1.PersistentVolumeClaim{}
					g.Expect(svClusterClient.Get(ctx, types.NamespacedName{
						Namespace: vmSvcNamespace,
						Name:      wffcPVC.ClaimName,
					}, pvc)).To(Succeed(), "failed to get PVC %q", wffcPVC.ClaimName)
					g.Expect(pvc.Status.Phase).To(Equal(corev1.ClaimPending),
						"WFFC PVC %q should remain Pending until a consumer is created, but got phase: %s",
						wffcPVC.ClaimName, pvc.Status.Phase)
				}, config.GetIntervals("default", "consistent-virtual-machine-condition")...).
					Should(Succeed(), "WFFC PVC %q unexpectedly bound before VM was created", wffcPVC.ClaimName)

				By("Creating a VirtualMachine that references the WFFC PVC")
				// The PVC already exists, so create only the VirtualMachine.
				wffcVM := manifestbuilders.VirtualMachineA5(manifestbuilders.VirtualMachineParams{
					Namespace:        vmSvcNamespace,
					Name:             wffcVMName,
					ImageName:        linuxVMIName,
					VMClassName:      bootTraceClassName,
					StorageClassName: clusterResources.StorageClassName,
					PVCs:             []manifestbuilders.PVC{wffcPVC},
				})
				vmoperator.CreateVirtualMachine(ctx, config, clusterProxy, wffcVM, false,
					hardwareVMDumps(clusterProxy, vmSvcNamespace, wffcVMName, wffcPVC.ClaimName)...)

				backfilledVolumes := getBackfilledVolumes(ctx, config,
					svClusterClient, vmSvcNamespace, wffcVMName,
					allDisksArePVCapabilityEnabled)
				expectedVolumes := append([]string{wffcPVC.VolumeName}, backfilledVolumes...)
				waitForVMAndBatchAttach(ctx, config, svClusterClient, vmSvcNamespace, wffcVMName, expectedVolumes)

				By("Verifying the WFFC PVC is bound after the VM powers on")
				pvc := &corev1.PersistentVolumeClaim{}
				err = svClusterClient.Get(ctx, types.NamespacedName{
					Namespace: vmSvcNamespace,
					Name:      wffcPVC.ClaimName,
				}, pvc)
				Expect(err).ToNot(HaveOccurred(), "failed to get PVC %q", wffcPVC.ClaimName)
				// This assertion should not fail if the VM has powered on with late-binding PVCs.
				Expect(pvc.Status.Phase).To(Equal(corev1.ClaimBound),
					"expected PVC %q to be bound, but got phase: %s",
					wffcPVC.ClaimName, pvc.Status.Phase)
			})
		})
	})
}
