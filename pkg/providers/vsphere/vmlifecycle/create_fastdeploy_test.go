// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmlifecycle_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware/govmomi/fault"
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
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vmlifecycle"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("createFastDeploy", Label(testlabels.VCSim, testlabels.Create), func() {

	const vmMayExist = "the vm may have been created"

	var (
		ctx   *builder.TestContextForVCSim
		vmCtx pkgctx.VirtualMachineContext
		vm    *vmopv1.VirtualMachine

		ds         *object.Datastore
		cancel     context.CancelFunc
		vmDirName  string
		vmDirPath  string
		createArgs *vmlifecycle.CreateArgs

		// mu protects the fields below, which change how vcsim handles the
		// calls that fast deploy makes, and record those calls.
		mu                       sync.Mutex
		createVMFault            vimtypes.BaseMethodFault
		createVMCallFault        vimtypes.BaseMethodFault
		waitAfterCreateVMFault   vimtypes.BaseMethodFault
		onWaitAfterCreateVM      func()
		onWaitAfterCreateVMIndex int
		waitsAfterCreateVM       int
		createVMSent             bool
		createVMBlock            chan struct{}

		// onResponse is called with the request of each call that the vim
		// client gets a response to, and replaces the response with the
		// error it returns, if any.
		onResponse func(req soap.HasFault) error

		deletedFiles []string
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

		ds = object.NewDatastore(ctx.VCClient.Client, ctx.Datastore.Reference())
		Expect(ds.FindInventoryPath(ctx)).To(Succeed())

		var cancelCtx context.Context
		cancelCtx, cancel = context.WithCancel(ctx)
		vmCtx = pkgctx.VirtualMachineContext{
			Context: cancelCtx,
			Logger:  suite.GetLogger().WithValues("vmName", vm.Name),
			VM:      vm,
		}

		vmDirName = string(vm.UID)
		vmDirPath = fmt.Sprintf("[%s] %s", ctx.Datastore.Name(), vmDirName)

		dcFolders, err := ctx.Datacenter.Folders(ctx)
		Expect(err).ToNot(HaveOccurred())
		pools, err := ctx.Finder.ResourcePoolList(ctx, "*")
		Expect(err).ToNot(HaveOccurred())
		Expect(pools).ToNot(BeEmpty())

		createArgs = &vmlifecycle.CreateArgs{
			ConfigSpec: vimtypes.VirtualMachineConfigSpec{
				Name: vm.Name,
				Files: &vimtypes.VirtualMachineFileInfo{
					VmPathName: fmt.Sprintf("[%s] %s/%s.vmx", ctx.Datastore.Name(), vmDirName, vm.Name),
				},
			},
			UseContentLibrary: true,
			Datastores: []vmlifecycle.DatastoreRef{
				{
					MoRef:                            ctx.Datastore.Reference(),
					TopLevelDirectoryCreateSupported: true, // TLD-supported
				},
			},
			DatacenterMoID:   ctx.Datacenter.Reference().Value,
			DiskPaths:        []string{ctx.ContentLibraryItem1Disk1Path}, // Only 1 disk
			FilePaths:        []string{ctx.ContentLibraryItem1NVRAMPath},
			ProviderItemID:   ctx.ContentLibraryItem1ID,
			FolderMoID:       dcFolders.VmFolder.Reference().Value,
			ResourcePoolMoID: pools[0].Reference().Value,
		}

		mu.Lock()
		createVMFault, createVMCallFault = nil, nil
		waitAfterCreateVMFault = nil
		onWaitAfterCreateVM, createVMSent = nil, false
		onWaitAfterCreateVMIndex, waitsAfterCreateVM = 1, 0
		createVMBlock = nil
		onResponse = nil
		deletedFiles = nil
		mu.Unlock()
	})

	AfterEach(func() {
		cancel()
		ctx.AfterEach()
		ctx = nil
	})

	JustBeforeEach(func() {
		ctx.SimulatorContext().Map.Handler = func(
			sctx *simulator.Context,
			m *simulator.Method) (mo.Reference, vimtypes.BaseMethodFault) {

			mu.Lock()
			defer mu.Unlock()

			switch req := m.Body.(type) {
			case *vimtypes.DeleteDatastoreFile_Task:
				deletedFiles = append(deletedFiles, req.Name)
			case *vimtypes.DeleteDirectory:
				deletedFiles = append(deletedFiles, req.DatastorePath)
			case *vimtypes.WaitForUpdatesEx:
				if createVMSent {
					waitsAfterCreateVM++
					if f := waitAfterCreateVMFault; f != nil {
						waitAfterCreateVMFault = nil
						return nil, f
					}
					if onWaitAfterCreateVM != nil &&
						waitsAfterCreateVM == onWaitAfterCreateVMIndex {

						onWaitAfterCreateVM()
						onWaitAfterCreateVM = nil
					}
				}
			case *vimtypes.CreateVM_Task:
				if f := createVMCallFault; f != nil {
					createVMCallFault = nil
					return nil, f
				}
				if createVMFault != nil || createVMBlock != nil {
					// Replace the folder for this session only: vcsim looks
					// up the objects of a session's calls in the session's
					// registry first, but uses the global registry for its
					// own work.
					sctx.Session.Put(&failingFolder{
						Folder: sctx.Map.Get(m.This).(*simulator.Folder),
						fault:  createVMFault,
						block:  createVMBlock,
					})
					createVMFault = nil
				}
			}
			return nil, nil
		}

		vimClient := ctx.VCClient.Client
		vimClient.RoundTripper = &interceptingRoundTripper{
			RoundTripper: vimClient.RoundTripper,
			sending: func(req soap.HasFault) {
				mu.Lock()
				defer mu.Unlock()
				if isCall[*methods.CreateVM_TaskBody](req) {
					createVMSent = true
				}
			},
			intercept: func(req soap.HasFault) error {
				mu.Lock()
				defer mu.Unlock()
				if onResponse == nil {
					return nil
				}
				return onResponse(req)
			},
		}
	})

	recordedDeletes := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(deletedFiles)
	}

	sentCreateVM := func() bool {
		mu.Lock()
		defer mu.Unlock()
		return createVMSent
	}

	// onFirstResponse calls fn when the vim client gets its first response to
	// a call that matches, after the call to create the VM if afterCreateVM
	// is set, and replaces the response with the error fn returns, if any.
	onFirstResponse := func(
		matches func(soap.HasFault) bool,
		afterCreateVM bool,
		fn func() error) {

		mu.Lock()
		defer mu.Unlock()
		createVMSeen := !afterCreateVM
		onResponse = func(req soap.HasFault) error {
			if !createVMSeen {
				createVMSeen = isCall[*methods.CreateVM_TaskBody](req)
				return nil
			}
			if !matches(req) {
				return nil
			}
			onResponse = nil
			return fn()
		}
	}

	// cancelCreate cancels the create, and returns the error the client gets
	// when a call is cancelled.
	cancelCreate := func() error {
		cancel()
		return context.Canceled
	}

	createVM := func() error {
		_, err := vmlifecycle.CreateVirtualMachine(
			vmCtx,
			ctx.Client,
			ctx.RestClient,
			ctx.VCClient.Client,
			ctx.Finder,
			createArgs)
		return err
	}

	assertDirExists := func(exists bool) {
		_, err := ds.Stat(ctx, vmDirName)
		if exists {
			ExpectWithOffset(1, err).ToNot(HaveOccurred(), "%q should exist", vmDirName)
		} else {
			ExpectWithOffset(1, errors.As(err, &object.DatastoreNoSuchFileError{})).To(
				BeTrue(), "%q should not exist", vmDirName)
		}
	}

	// assertVMDirKept asserts the create failed with err for the given
	// reasons, but the VM is still created in its directory, which is not
	// deleted.
	assertVMDirKept := func(err error, reasons ...string) {
		ExpectWithOffset(1, err).To(MatchError(ContainSubstring(vmMayExist)))
		for _, reason := range reasons {
			ExpectWithOffset(1, err).To(MatchError(ContainSubstring(reason)))
		}

		By("verify the task still creates the VM in its directory")
		EventuallyWithOffset(1, func(g Gomega) {
			vcVM, err := ctx.Finder.VirtualMachine(ctx, vm.Name)
			g.Expect(err).ToNot(HaveOccurred())
			var moVM mo.VirtualMachine
			g.Expect(vcVM.Properties(ctx, vcVM.Reference(), []string{"config.files.vmPathName"}, &moVM)).To(Succeed())
			g.Expect(moVM.Config).ToNot(BeNil())
			g.Expect(moVM.Config.Files.VmPathName).To(Equal(createArgs.ConfigSpec.Files.VmPathName))
		}, "10s").Should(Succeed())
		assertDirExists(true)
		ExpectWithOffset(1, recordedDeletes()).To(BeEmpty(), "nothing should be deleted")
	}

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

				// Verify directory doesn't exist initially
				// DatastoreFileExists returns nil when file exists, os.ErrNotExist when it doesn't
				err := pkgutil.DatastoreFileExists(ctx, ctx.VCClient.Client, vmDirPath, ctx.Datacenter)
				Expect(errors.Is(err, os.ErrNotExist)).To(BeTrue(), "Directory should not exist before creation")

				// Create ConfigSpec with 2 disks (mismatch)
				createArgs.ConfigSpec.DeviceChange = []vimtypes.BaseVirtualDeviceConfigSpec{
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
				Expect(recordedDeletes()).To(ConsistOf(vmDirPath))
			})
		})
	})

	When("the task to create the vm fails", func() {
		JustBeforeEach(func() {
			mu.Lock()
			defer mu.Unlock()
			createVMFault = &vimtypes.DuplicateName{Name: vm.Name}
		})

		It("should cleanup the newly created vm directory", func() {
			err := createVM()
			Expect(fault.Is(err, &vimtypes.DuplicateName{})).To(BeTrue(),
				"unexpected error: %v", err)
			Expect(err).ToNot(MatchError(ContainSubstring(vmMayExist)))
			assertDirExists(false)
			Expect(recordedDeletes()).To(ConsistOf(vmDirPath))
		})
	})

	When("the call to create the vm fails with a fault", func() {
		JustBeforeEach(func() {
			mu.Lock()
			defer mu.Unlock()
			createVMCallFault = &vimtypes.InvalidRequest{}
		})

		It("should cleanup the newly created vm directory", func() {
			err := createVM()
			Expect(err).To(MatchError(ContainSubstring("failed to call create task")))
			Expect(fault.Is(err, &vimtypes.InvalidRequest{})).To(BeTrue(), "unexpected error: %v", err)
			Expect(err).ToNot(MatchError(ContainSubstring(vmMayExist)))
			assertDirExists(false)
			Expect(recordedDeletes()).To(ConsistOf(vmDirPath))
		})
	})

	When("the response to the create call is lost", func() {
		JustBeforeEach(func() {
			onFirstResponse(isCall[*methods.CreateVM_TaskBody], false, func() error {
				return io.ErrUnexpectedEOF
			})
		})

		It("should not delete the vm directory", func() {
			err := createVM()
			assertVMDirKept(err, "failed to call create task")
			Expect(errors.Is(err, io.ErrUnexpectedEOF)).To(BeTrue(), "unexpected error: %v", err)
		})

		When("the datastore does not support top-level directories", func() {
			JustBeforeEach(func() {
				createArgs.Datastores[0].TopLevelDirectoryCreateSupported = false
				// On vSAN, vcsim reads the image's directory name as a
				// namespace, which has none of the image's files.
				createArgs.FilePaths = nil
				sctx := ctx.SimulatorContext()
				sctx.WithLock(ctx.Datastore.Reference(), func() {
					simDS := sctx.Map.Get(ctx.Datastore.Reference()).(*simulator.Datastore)
					simDS.Summary.Type = string(vimtypes.HostFileSystemVolumeFileSystemTypeVsan)
				})
			})

			It("should not delete the vm directory", func() {
				err := createVM()
				Expect(err).To(MatchError(ContainSubstring(vmMayExist)))
				Expect(recordedDeletes()).To(BeEmpty(), "nothing should be deleted")
			})
		})
	})

	When("waiting for the task to create the vm is cancelled", func() {
		JustBeforeEach(func() {
			onFirstResponse(isCall[*methods.WaitForUpdatesExBody], true, cancelCreate)
		})

		It("should not delete the vm directory", func() {
			err := createVM()
			assertVMDirKept(err, "failed to wait for create task", "task did not complete")
			Expect(errors.Is(err, context.Canceled)).To(BeTrue(), "unexpected error: %v", err)
		})
	})

	When("waiting for the task to create the vm fails", func() {
		JustBeforeEach(func() {
			mu.Lock()
			defer mu.Unlock()
			waitAfterCreateVMFault = &vimtypes.NotAuthenticated{}
		})

		It("should not delete the vm directory", func() {
			err := createVM()
			assertVMDirKept(err, "failed to wait for create task")
			Expect(fault.Is(err, &vimtypes.NotAuthenticated{})).To(BeTrue(), "unexpected error: %v", err)
		})
	})

	When("the create is cancelled while the vm's disks are copied", func() {
		JustBeforeEach(func() {
			// The disk copies are waited for with their own context, so
			// fast deploy goes on to create the VM after they complete.
			vm.Annotations = map[string]string{
				pkgconst.FastDeployAnnotationKey: pkgconst.FastDeployModeDirect,
			}
			srcDir := fmt.Sprintf("[%s] src-disk", ctx.Datastore.Name())
			srcDisk := srcDir + "/disk.vmdk"
			Expect(object.NewFileManager(ctx.VCClient.Client).MakeDirectory(
				ctx, srcDir, ctx.Datacenter, true)).To(Succeed())
			createDiskTask, err := object.NewVirtualDiskManager(ctx.VCClient.Client).CreateVirtualDisk(
				ctx,
				srcDisk,
				ctx.Datacenter,
				&vimtypes.FileBackedVirtualDiskSpec{
					VirtualDiskSpec: vimtypes.VirtualDiskSpec{
						AdapterType: string(vimtypes.VirtualDiskAdapterTypeLsiLogic),
						DiskType:    string(vimtypes.VirtualDiskTypeThin),
					},
					CapacityKb: 1024,
				})
			Expect(err).ToNot(HaveOccurred())
			Expect(createDiskTask.Wait(ctx)).To(Succeed())

			createArgs.FilePaths = nil
			createArgs.CachedFileNames = map[string]string{
				"disk1.vmdk": srcDisk,
			}
			createArgs.ConfigSpec.DeviceChange = []vimtypes.BaseVirtualDeviceConfigSpec{
				&vimtypes.VirtualDeviceConfigSpec{
					Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
					Device: &vimtypes.VirtualDisk{
						VirtualDevice: vimtypes.VirtualDevice{
							Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
								VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
									FileName: "disk1.vmdk",
								},
							},
						},
						CapacityInKB: 1024,
					},
				},
			}

			onFirstResponse(isCall[*methods.WaitForUpdatesExBody], false, func() error {
				cancel()
				return nil
			})
		})

		It("should not send the call to create the vm, and should delete the vm directory", func() {
			err := createVM()
			Expect(sentCreateVM()).To(BeFalse(), "the call to create the vm should not be sent")
			Expect(err).To(MatchError(ContainSubstring("did not start create task")))
			Expect(err).ToNot(MatchError(ContainSubstring(vmMayExist)))
			assertDirExists(false)
			Expect(recordedDeletes()).To(ConsistOf(vmDirPath))
		})
	})

	When("waiting for the task to create the vm is cancelled while it runs", func() {
		var block chan struct{}

		JustBeforeEach(func() {
			block = make(chan struct{})
			mu.Lock()
			defer mu.Unlock()
			createVMBlock = block
			// The first wait returns the running task, and the second is
			// cancelled.
			onWaitAfterCreateVM, onWaitAfterCreateVMIndex = cancel, 2
		})

		AfterEach(func() {
			if block != nil {
				close(block)
				block = nil
			}
		})

		It("should not delete the vm directory", func(_ SpecContext) {
			err := createVM()
			Expect(err).To(MatchError(ContainSubstring(vmMayExist)))
			Expect(errors.Is(err, context.Canceled)).To(BeTrue(), "unexpected error: %v", err)
			assertDirExists(true)
			Expect(recordedDeletes()).To(BeEmpty(), "nothing should be deleted")
		}, SpecTimeout(time.Minute))
	})
})

// failingFolder is a vcsim folder whose task to create a VM waits for block,
// if set, then ends with the given fault.
type failingFolder struct {
	*simulator.Folder
	fault vimtypes.BaseMethodFault
	block chan struct{}
}

func (f *failingFolder) CreateVMTask(
	ctx *simulator.Context,
	req *vimtypes.CreateVM_Task) soap.HasFault {

	task := simulator.CreateTask(
		f.Folder,
		"createVm",
		func(*simulator.Task) (vimtypes.AnyType, vimtypes.BaseMethodFault) {
			if f.block != nil {
				<-f.block
			}
			return nil, f.fault
		})

	return &methods.CreateVM_TaskBody{
		Res: &vimtypes.CreateVM_TaskResponse{
			Returnval: task.Run(ctx),
		},
	}
}

// interceptingRoundTripper is a soap.RoundTripper that calls sending with each
// request before it sends the call, then replaces the response with the error
// that intercept returns for the request, if any.
type interceptingRoundTripper struct {
	soap.RoundTripper
	sending   func(req soap.HasFault)
	intercept func(req soap.HasFault) error
}

func (r *interceptingRoundTripper) RoundTrip(
	ctx context.Context,
	req, res soap.HasFault) error {

	r.sending(req)
	if err := r.RoundTripper.RoundTrip(ctx, req, res); err != nil {
		return err
	}
	return r.intercept(req)
}

// isCall reports whether req is a request of type T.
func isCall[T soap.HasFault](req soap.HasFault) bool {
	_, ok := req.(T)
	return ok
}
