// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmlifecycle_test

import (
	"errors"
	"fmt"
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vapi/library"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vmlifecycle"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("createFastDeploy", func() {

	var (
		ctx   *builder.TestContextForVCSim
		vmCtx pkgctx.VirtualMachineContext
		vm    *vmopv1.VirtualMachine
	)

	BeforeEach(func() {
		ctx = suite.NewTestContextForVCSim(builder.VCSimTestConfig{
			WithContentLibrary: true,
		})

		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.Features.FastDeploy = true
		})

		vm = builder.DummyVirtualMachine()
		vm.Name = "fastdeploy-cleanup-test"
		vm.UID = types.UID("cleanup-test-uid-12345")
		vm.Namespace = pkgcfg.FromContext(ctx).PodNamespace

		vmCtx = pkgctx.VirtualMachineContext{
			Context: ctx,
			Logger:  suite.GetLogger().WithValues("vmName", vm.Name),
			VM:      vm,
		}
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
	})

	Context("when directory is created successfully", func() {
		// Note: We only test TLD-supported datastores here. Testing non-TLD datastores
		// (vSAN) is limited because vcsim may not enforce the "non-empty directory"
		// restriction that real vSphere/vSAN does, so we cannot validate the two-step
		// cleanup approach (DeleteDatastoreFile + DeleteDirectory) in the simulator.
		Context("with TLD-supported datastore (using FileManager.MakeDirectory)", func() {
			It("should cleanup directory when error occurs after directory creation", func() {
				// Similar test but for TLD-supported datastores
				// This uses FileManager.MakeDirectory instead of CreateDirectory

				vmicName := pkgutil.VMIName(ctx.ContentLibraryItem1ID)
				vmic := vmopv1.VirtualMachineImageCache{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: pkgcfg.FromContext(ctx).PodNamespace,
						Name:      vmicName,
					},
					Status: vmopv1.VirtualMachineImageCacheStatus{
						OVF: &vmopv1.VirtualMachineImageCacheOVFStatus{
							ConfigMapName:   vmicName,
							ProviderVersion: ctx.ContentLibraryItem1Version,
						},
						Conditions: []metav1.Condition{
							{
								Type:   vmopv1.VirtualMachineImageCacheConditionHardwareReady,
								Status: metav1.ConditionTrue,
							},
							{
								Type:   vmopv1.VirtualMachineImageCacheConditionFilesReady,
								Status: metav1.ConditionTrue,
							},
						},
						Locations: []vmopv1.VirtualMachineImageCacheLocationStatus{
							{
								DatacenterID: ctx.Datacenter.Reference().Value,
								DatastoreID:  ctx.Datastore.Reference().Value,
								ProfileID:    ctx.StorageProfileID,
								Files: []vmopv1.VirtualMachineImageCacheFileStatus{
									{
										ID:       ctx.ContentLibraryItem1Disk1Path,
										Type:     vmopv1.VirtualMachineImageCacheFileTypeDisk,
										DiskType: vmopv1.VolumeTypeClassic,
									},
									{
										ID:   ctx.ContentLibraryItem1NVRAMPath,
										Type: vmopv1.VirtualMachineImageCacheFileTypeOther,
									},
								},
								Conditions: []metav1.Condition{
									{
										Type:   vmopv1.ReadyConditionType,
										Status: metav1.ConditionTrue,
									},
								},
							},
						},
					},
				}

				vmicm := corev1.ConfigMap{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: vmic.Namespace,
						Name:      vmic.Name,
					},
					Data: map[string]string{
						"value": `<?xml version="1.0" encoding="UTF-8"?>
<Envelope xmlns="http://schemas.dmtf.org/ovf/envelope/1">
  <References>
    <File ovf:href="disk.vmdk" ovf:id="file1"/>
  </References>
  <DiskSection>
    <Info>Virtual disk information</Info>
    <Disk ovf:capacity="1024" ovf:diskId="vmdisk1" ovf:fileRef="file1"/>
  </DiskSection>
  <VirtualSystem>
    <Name>test-vm</Name>
    <VirtualHardwareSection>
      <System>
        <vssd:ElementName>Virtual Hardware Family</vssd:ElementName>
        <vssd:InstanceID>0</vssd:InstanceID>
        <vssd:VirtualSystemIdentifier>test-vm</vssd:VirtualSystemIdentifier>
        <vssd:VirtualSystemType>vmx-11</vssd:VirtualSystemType>
      </System>
    </VirtualHardwareSection>
  </VirtualSystem>
</Envelope>`,
					},
				}

				Expect(ctx.Client.Create(ctx, &vmic)).To(Succeed())
				Expect(ctx.Client.Create(ctx, &vmicm)).To(Succeed())
				Expect(ctx.Client.Status().Update(ctx, &vmic)).To(Succeed())

				vmDirName := string(vm.UID)
				vmDirPath := fmt.Sprintf("[%s] %s", ctx.Datastore.Name(), vmDirName)

				// Verify directory doesn't exist initially
				// DatastoreFileExists returns nil when file exists, os.ErrNotExist when it doesn't
				err := pkgutil.DatastoreFileExists(ctx, ctx.VCClient.Client, vmDirPath, ctx.Datacenter)
				Expect(errors.Is(err, os.ErrNotExist)).To(BeTrue(), "Directory should not exist before creation")

				// Create ConfigSpec with 2 disks (mismatch)
				configSpec := vimtypes.VirtualMachineConfigSpec{
					Name: vm.Name,
					Files: &vimtypes.VirtualMachineFileInfo{
						VmPathName: fmt.Sprintf("[%s] %s/%s.vmx", ctx.Datastore.Name(), vmDirName, vm.Name),
					},
					DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
						&vimtypes.VirtualDeviceConfigSpec{
							Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
							Device: &vimtypes.VirtualDisk{
								VirtualDevice: vimtypes.VirtualDevice{
									Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
										VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
											FileName: fmt.Sprintf("[%s] %s/disk-0.vmdk", ctx.Datastore.Name(), vmDirName),
										},
									},
								},
								CapacityInKB: 1024,
							},
						},
						&vimtypes.VirtualDeviceConfigSpec{
							Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
							Device: &vimtypes.VirtualDisk{
								VirtualDevice: vimtypes.VirtualDevice{
									Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
										VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
											FileName: fmt.Sprintf("[%s] %s/disk-1.vmdk", ctx.Datastore.Name(), vmDirName),
										},
									},
								},
								CapacityInKB: 1024,
							},
						},
					},
				}

				createArgs := &vmlifecycle.CreateArgs{
					ConfigSpec:        configSpec,
					UseContentLibrary: true,
					Datastores: []vmlifecycle.DatastoreRef{
						{
							MoRef:                            ctx.Datastore.Reference(),
							TopLevelDirectoryCreateSupported: true, // TLD-supported
						},
					},
					DatacenterMoID: ctx.Datacenter.Reference().Value,
					DiskPaths:      []string{ctx.ContentLibraryItem1Disk1Path}, // Only 1 disk
					FilePaths:      []string{ctx.ContentLibraryItem1NVRAMPath},
					ProviderItemID: ctx.ContentLibraryItem1ID,
				}

				// Attempt creation - should fail with "failed to find cached"
				_, err = vmlifecycle.CreateVirtualMachine(
					vmCtx,
					ctx.Client,
					ctx.RestClient,
					ctx.VCClient.Client,
					ctx.Finder,
					createArgs)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("failed to find cached"))

				// Verify directory was cleaned up
				// DatastoreFileExists returns nil when file exists, os.ErrNotExist when it doesn't
				err = pkgutil.DatastoreFileExists(ctx, ctx.VCClient.Client, vmDirPath, ctx.Datacenter)
				Expect(errors.Is(err, os.ErrNotExist)).To(BeTrue(), "Directory should be cleaned up after error (should not exist)")
			})
		})
	})

	Context("direct boot", func() {
		const blobItemName = "blob-item"

		var (
			libMgr     *library.Manager
			createArgs *vmlifecycle.CreateArgs
			directBoot *vimtypes.VirtualMachineDirectBootInfo
			imageType  string
			itemType   string
		)

		BeforeEach(func() {
			libMgr = library.NewManager(ctx.RestClient)
			imageType = "BLOB"
			itemType = "BLOB"
			directBoot = &vimtypes.VirtualMachineDirectBootInfo{
				LinuxImage: &vimtypes.VirtualMachineDirectBootInfoImageSpec{
					Path:   "[ds] dir/vmlinuz",
					Shared: ptr.To(true),
				},
			}
		})

		JustBeforeEach(func() {
			blobItemID, err := libMgr.CreateLibraryItem(ctx, library.Item{
				LibraryID: ctx.LocalContentLibraryID,
				Name:      blobItemName,
				Type:      itemType,
			})
			Expect(err).ToNot(HaveOccurred())

			vmDirName := string(vm.UID)

			folder, err := ctx.Finder.DefaultFolder(ctx)
			Expect(err).ToNot(HaveOccurred())
			ccr := ctx.GetFirstClusterFromFirstZone()
			pool, err := ccr.ResourcePool(ctx)
			Expect(err).ToNot(HaveOccurred())

			createArgs = &vmlifecycle.CreateArgs{
				UseContentLibrary: true,
				ProviderItemID:    blobItemID,
				ImageType:         imageType,
				ConfigSpec: vimtypes.VirtualMachineConfigSpec{
					Name:    vm.Name,
					GuestId: string(vimtypes.VirtualMachineGuestOsIdentifierOtherGuest64),
					Files: &vimtypes.VirtualMachineFileInfo{
						VmPathName: fmt.Sprintf("[%s] %s/%s.vmx",
							ctx.Datastore.Name(), vmDirName, vm.Name),
					},
					DirectBootInfo: directBoot,
				},
				Datastores: []vmlifecycle.DatastoreRef{
					{
						MoRef:                            ctx.Datastore.Reference(),
						TopLevelDirectoryCreateSupported: true,
					},
				},
				DatacenterMoID:   ctx.Datacenter.Reference().Value,
				FolderMoID:       folder.Reference().Value,
				ResourcePoolMoID: pool.Reference().Value,
			}
		})

		create := func() error {
			_, err := vmlifecycle.CreateVirtualMachine(
				vmCtx,
				ctx.Client,
				ctx.RestClient,
				ctx.VCClient.Client,
				ctx.Finder,
				createArgs)
			return err
		}

		// The pinned simulator does not store the direct boot info, so these
		// cases only assert that a VM with no disks is created for each mode.
		DescribeTable("deploys a blob item as a VM with no image disks",
			func(mode string) {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.FastDeployMode = mode
				})
				Expect(create()).To(Succeed())

				vms := ctx.SimulatorContext().Map.All(
					string(vimtypes.ManagedObjectTypeVirtualMachine))
				var found bool
				for _, obj := range vms {
					if sim, ok := obj.(*simulator.VirtualMachine); ok &&
						sim.Name == vm.Name {

						found = true

						devices := object.VirtualDeviceList(
							sim.Config.Hardware.Device)
						Expect(devices.SelectByType(
							(*vimtypes.VirtualDisk)(nil))).To(BeEmpty())
					}
				}
				Expect(found).To(BeTrue())
			},
			Entry("direct", pkgconst.FastDeployModeDirect),
			Entry("linked", pkgconst.FastDeployModeLinked),
		)

		When("the image type is not BLOB", func() {
			BeforeEach(func() {
				imageType = "OVF"
			})

			It("refuses to deploy and names both types", func() {
				err := create()
				Expect(err).To(MatchError(ContainSubstring("vCenter type BLOB")))
				Expect(err).To(MatchError(ContainSubstring(`image type "OVF"`)))
			})
		})

		When("the direct boot info is not set", func() {
			BeforeEach(func() {
				directBoot = nil
			})

			It("refuses to deploy", func() {
				err := create()
				Expect(err).To(MatchError(ContainSubstring("direct boot info")))
			})
		})

		When("the image is VM-backed but has direct boot info", func() {
			BeforeEach(func() {
				imageType = "VM"
			})

			It("refuses to deploy", func() {
				createArgs.ProviderItemID = "vm-123"
				err := create()
				Expect(err).To(MatchError(ContainSubstring(
					"VM-backed image vm-123 cannot be deployed with the direct boot info set by the VM class")))
			})
		})

		When("the item is not a blob item but has direct boot info", func() {
			BeforeEach(func() {
				itemType = library.ItemTypeOVF
				imageType = "OVF"
			})

			It("refuses to deploy", func() {
				err := create()
				Expect(err).To(MatchError(ContainSubstring("cannot be deployed with the direct boot info set by the VM class")))
			})
		})
	})
})
