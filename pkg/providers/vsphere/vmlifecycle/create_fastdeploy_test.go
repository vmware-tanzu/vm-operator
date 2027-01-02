// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmlifecycle_test

import (
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/go-logr/logr/funcr"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25/methods"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/soap"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vmlifecycle"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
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
				_, err := vmlifecycle.CreateVirtualMachine(
					vmCtx,
					ctx.Client,
					ctx.RestClient,
					ctx.VCClient.Client,
					ctx.Finder,
					createArgs)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("failed to find cached"))

				// Verify directory was cleaned up
				Expect(object.NewFileManager(ctx.VCClient.Client).MakeDirectory(ctx, vmDirPath, ctx.Datacenter, false)).
					To(Succeed(), "Directory should be cleaned up after error (should not exist)")
			})
		})
	})

	DescribeTable("when the create fails and its cleanup fails too",
		func(vsan bool, failedMethod, expectedLog string) {
			if vsan {
				ctx.SimulatorContext().Map.Get(ctx.Datastore.Reference()).(*simulator.Datastore).Summary.Type =
					string(vimtypes.HostFileSystemVolumeFileSystemTypeVsan)
			}
			var mappingDeleted bool
			ctx.SimulatorContext().Map.Handler = func(
				sctx *simulator.Context,
				m *simulator.Method) (mo.Reference, vimtypes.BaseMethodFault) {

				switch m.Body.(type) {
				case *vimtypes.DeleteDatastoreFile_Task:
					if failedMethod == "" {
						sctx.Session.Put(&failingFileManager{
							FileManager: sctx.Map.Get(m.This).(*simulator.FileManager),
						})
					}
				case *vimtypes.DeleteDirectory:
					mappingDeleted = true
				}
				if m.Name == failedMethod {
					return nil, &vimtypes.SystemError{}
				}
				return nil, nil
			}
			var logs []string
			vmCtx.Logger = funcr.New(func(_, args string) { logs = append(logs, args) }, funcr.Options{})
			vmDir := fmt.Sprintf("[%s] %s", ctx.Datastore.Name(), vm.UID)

			_, err := vmlifecycle.CreateVirtualMachine(
				vmCtx,
				ctx.Client,
				ctx.RestClient,
				ctx.VCClient.Client,
				ctx.Finder,
				&vmlifecycle.CreateArgs{
					ConfigSpec: vimtypes.VirtualMachineConfigSpec{
						Files: &vimtypes.VirtualMachineFileInfo{
							VmPathName: vmDir + "/vm.vmx",
						},
					},
					Datastores: []vmlifecycle.DatastoreRef{
						{
							MoRef:                            ctx.Datastore.Reference(),
							TopLevelDirectoryCreateSupported: !vsan,
						},
					},
					DatacenterMoID: ctx.Datacenter.Reference().Value,
					ProviderItemID: "vm-1",
				})
			Expect(err).To(MatchError(HavePrefix("failed to call create task")))
			Expect(err).NotTo(MatchError(ContainSubstring("vm dir")), "the cleanup error should not be returned")
			Expect(logs).To(ContainElement(ContainSubstring(expectedLog)))
			Expect(mappingDeleted).To(Equal(vsan))
		},
		Entry("should return only the create error when the delete call fails",
			false, "DeleteDatastoreFile_Task", `"Failed to call delete api for vm dir" "error"="ServerFaultCode: SystemError" "vmDirPath"="[`),
		Entry("should return only the create error when the delete task fails",
			false, "", `"Failed to delete vm dir" "error"="*types.SystemError" "vmDirPath"="[`),
		Entry("should also delete the namespace mapping when the delete task fails on vSAN",
			true, "", `"Failed to delete vm dir" "error"="*types.SystemError" "vmDirPath"="[`),
		Entry("should return only the create error when the namespace mapping delete fails",
			true, "DeleteDirectory", `"Failed to delete vm dir namespace mapping" "error"="ServerFaultCode: SystemError" "vmDirUUIDPath"="`),
	)
})

// failingFileManager is a vcsim file manager whose delete-file task fails.
type failingFileManager struct {
	*simulator.FileManager
}

// DeleteDatastoreFileTask starts a task that fails with a SystemError.
func (m *failingFileManager) DeleteDatastoreFileTask(
	ctx *simulator.Context,
	_ *vimtypes.DeleteDatastoreFile_Task) soap.HasFault {

	return &methods.DeleteDatastoreFile_TaskBody{
		Res: &vimtypes.DeleteDatastoreFile_TaskResponse{
			Returnval: simulator.CreateTask(m.FileManager, "deleteDatastoreFile",
				func(*simulator.Task) (vimtypes.AnyType, vimtypes.BaseMethodFault) {
					return nil, &vimtypes.SystemError{}
				}).Run(ctx),
		},
	}
}
