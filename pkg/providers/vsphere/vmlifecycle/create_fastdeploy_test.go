// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmlifecycle_test

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/go-logr/logr/funcr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25/methods"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/soap"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	"k8s.io/apimachinery/pkg/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vmlifecycle"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("createFastDeploy", Label(testlabels.VCSim, testlabels.Create), func() {

	const (
		// noSuchFileOrDirectory is the reason of the SystemError vSphere may
		// return for a path that does not exist.
		noSuchFileOrDirectory = "No such file or directory"

		// deviceOrResourceBusy is the reason of a SystemError for a path
		// that is in use.
		deviceOrResourceBusy = "Device or resource busy"
	)

	var (
		ctx        *builder.TestContextForVCSim
		vm         *vmopv1.VirtualMachine
		ds         *object.Datastore
		vmCtx      pkgctx.VirtualMachineContext
		vmDirName  string
		vmDirPath  string
		createArgs *vmlifecycle.CreateArgs

		// mu protects the fields below, which change how vcsim handles the
		// calls that fast deploy makes, and record those calls.
		mu sync.Mutex

		// deleteFault fails the first task to delete a directory.
		deleteFault vimtypes.BaseMethodFault

		deletedFiles []string
		deletedDirs  []string
		logs         []string
	)

	// recorded returns copies of the recorded calls.
	recorded := func() ([]string, []string) {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(deletedFiles), slices.Clone(deletedDirs)
	}

	recordedLogs := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(logs)
	}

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
		Expect(ds.FindInventoryPath(ctx)).To(Succeed(),
			"failed to set InventoryPath and DatacenterPath for datastore object")

		vmCtx = pkgctx.VirtualMachineContext{
			Context: ctx,
			Logger: funcr.New(func(prefix, args string) {
				GinkgoWriter.Println(prefix, args)
				mu.Lock()
				defer mu.Unlock()
				logs = append(logs, args)
			}, funcr.Options{}).WithValues("vmName", vm.Name),
			VM: vm,
		}

		vmDirName = string(vm.UID)
		vmDirPath = fmt.Sprintf("[%s] %s", ctx.Datastore.Name(), vmDirName)

		mu.Lock()
		deleteFault = nil
		deletedFiles, deletedDirs, logs = nil, nil, nil
		mu.Unlock()
	})

	AfterEach(func() {
		ctx.SimulatorContext().Map.Handler = nil
		ctx.AfterEach()
		ctx = nil
		vm = nil
		ds = nil
		createArgs = nil
	})

	JustBeforeEach(func() {
		createArgs = &vmlifecycle.CreateArgs{
			ConfigSpec: vimtypes.VirtualMachineConfigSpec{
				Name: vm.Name,
				Files: &vimtypes.VirtualMachineFileInfo{
					VmPathName: fmt.Sprintf("%s/%s.vmx", vmDirPath, vm.Name),
				},
			},
			UseContentLibrary: true,
			Datastores: []vmlifecycle.DatastoreRef{
				{
					MoRef:                            ctx.Datastore.Reference(),
					TopLevelDirectoryCreateSupported: true,
				},
			},
			DatacenterMoID: ctx.Datacenter.Reference().Value,
			DiskPaths:      []string{ctx.ContentLibraryItem1Disk1Path}, // Only 1 disk.
			FilePaths:      []string{ctx.ContentLibraryItem1NVRAMPath},
			ProviderItemID: ctx.ContentLibraryItem1ID,
		}

		ctx.SimulatorContext().Map.Handler = func(
			sctx *simulator.Context,
			m *simulator.Method) (mo.Reference, vimtypes.BaseMethodFault) {

			mu.Lock()
			defer mu.Unlock()

			switch req := m.Body.(type) {
			case *vimtypes.DeleteDatastoreFile_Task:
				deletedFiles = append(deletedFiles, req.Name)
				if deleteFault != nil {
					// vcsim looks up the objects of a session's calls in the
					// session's registry first.
					sctx.Session.Put(&failingFileManager{
						FileManager: sctx.Map.Get(m.This).(*simulator.FileManager),
						fault:       deleteFault,
					})
					deleteFault = nil
				}
			case *vimtypes.DeleteDirectory:
				deletedDirs = append(deletedDirs, req.DatastorePath)
			}
			return nil, nil
		}
	})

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

	// failDelete fails the task to delete the VM directory with the given
	// fault.
	failDelete := func(f vimtypes.BaseMethodFault) {
		mu.Lock()
		defer mu.Unlock()
		deleteFault = f
	}

	// useMismatchedDisks sets disks that are not in the image's cached files,
	// which fails the VM creation after the VM directory is created.
	useMismatchedDisks := func() {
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
	}

	// assertDirExists asserts whether the datastore has the path.
	assertDirExists := func(p string, exists bool) {
		_, err := ds.Stat(ctx, p)
		if exists {
			ExpectWithOffset(1, err).ToNot(HaveOccurred(), "%q should exist", p)
		} else {
			ExpectWithOffset(1, errors.As(err, &object.DatastoreNoSuchFileError{})).To(
				BeTrue(), "%q should not exist", p)
		}
	}

	When("creating the vm fails after its directory is created", func() {
		JustBeforeEach(useMismatchedDisks)

		It("should cleanup the newly created vm directory", func() {
			By("verify no directory exists initially")
			assertDirExists(vmDirName, false)

			By("create a VM with mismatched disks")
			Expect(createVM()).To(MatchError(ContainSubstring("failed to find cached file")))

			By("verify no directory exists after")
			assertDirExists(vmDirName, false)
		})

		DescribeTable("deleting the directory reports it does not exist",
			func(f vimtypes.BaseMethodFault) {
				failDelete(f)
				err := createVM()
				Expect(err).To(MatchError(ContainSubstring("failed to find cached file")))
				Expect(err).ToNot(MatchError(ContainSubstring("vm dir")))
				files, _ := recorded()
				Expect(files).To(ConsistOf(vmDirPath))
				Expect(recordedLogs()).To(ContainElement(And(
					ContainSubstring("Ignored a not-found error while deleting VM directory"),
					ContainSubstring(vmDirPath),
					ContainSubstring(fmt.Sprintf(`"error"="%T"`, f)))), "the fault should be logged")
			},
			Entry("should return only the vm creation error for FileNotFound",
				&vimtypes.FileNotFound{}),
			Entry("should return only the vm creation error for a 'No such file or directory' SystemError",
				&vimtypes.SystemError{Reason: noSuchFileOrDirectory}),
		)

		When("deleting the directory fails", func() {
			JustBeforeEach(func() {
				failDelete(&vimtypes.SystemError{Reason: deviceOrResourceBusy})
			})

			It("should return the vm creation and the delete errors", func() {
				err := createVM()
				Expect(err).To(MatchError(ContainSubstring("failed to find cached file")))
				Expect(err).To(MatchError(ContainSubstring(
					fmt.Sprintf("failed to delete vm dir %q", vmDirPath))))
				files, _ := recorded()
				Expect(files).To(ConsistOf(vmDirPath))
				assertDirExists(vmDirName, true)
			})
		})
	})

	When("the datastore does not support top-level directories", func() {
		BeforeEach(func() {
			// vcsim's namespace manager accepts only vSAN datastores.
			sctx := ctx.SimulatorContext()
			sctx.WithLock(ctx.Datastore.Reference(), func() {
				simDS := sctx.Map.Get(
					ctx.Datastore.Reference()).(*simulator.Datastore)
				simDS.Summary.Type = string(vimtypes.HostFileSystemVolumeFileSystemTypeVsan)
			})
		})

		JustBeforeEach(func() {
			createArgs.Datastores[0].TopLevelDirectoryCreateSupported = false
		})

		When("creating the vm fails after its directory is created", func() {
			JustBeforeEach(useMismatchedDisks)

			When("deleting the directory reports it does not exist as a SystemError", func() {
				JustBeforeEach(func() {
					failDelete(&vimtypes.SystemError{Reason: noSuchFileOrDirectory})
				})

				It("should still delete the namespace mapping, and return only the vm creation error", func() {
					err := createVM()
					Expect(err).To(MatchError(ContainSubstring("failed to find cached file")))
					Expect(err).ToNot(MatchError(ContainSubstring("vm dir")))
					Expect(recordedLogs()).To(ContainElement(And(
						ContainSubstring("Ignored a not-found error while deleting VM directory"),
						ContainSubstring(`"error"="*types.SystemError"`))), "the fault should be logged")

					files, dirs := recorded()
					Expect(files).To(HaveLen(1), "the directory delete should be called")
					Expect(dirs).To(HaveLen(1), "the namespace mapping delete should be called")
					Expect(files[0]).To(HaveSuffix(" "+path.Base(dirs[0])),
						"the mapping should be the deleted directory's")
				})
			})

			When("deleting the directory fails", func() {
				JustBeforeEach(func() {
					failDelete(&vimtypes.SystemError{Reason: deviceOrResourceBusy})
				})

				It("should still delete the namespace mapping, and return the vm creation and the delete errors", func() {
					err := createVM()
					Expect(err).To(MatchError(ContainSubstring("failed to find cached file")))
					Expect(err).To(MatchError(ContainSubstring("failed to delete vm dir \"")))
					Expect(err).ToNot(MatchError(ContainSubstring("namespace mapping")))
					files, dirs := recorded()
					Expect(files).To(HaveLen(1), "the directory delete should be called")
					Expect(dirs).To(HaveLen(1), "the namespace mapping delete should be called")
					Expect(files[0]).To(HaveSuffix(" "+path.Base(dirs[0])),
						"the mapping should be the deleted directory's")
				})
			})
		})
	})
})

// failingFileManager is a vcsim file manager whose first task to delete a
// file fails with the given fault.
type failingFileManager struct {
	*simulator.FileManager
	fault vimtypes.BaseMethodFault
	done  atomic.Bool
}

func (m *failingFileManager) DeleteDatastoreFileTask(
	ctx *simulator.Context,
	req *vimtypes.DeleteDatastoreFile_Task) soap.HasFault {

	if m.done.Swap(true) {
		return m.FileManager.DeleteDatastoreFileTask(ctx, req)
	}

	task := simulator.CreateTask(
		m.FileManager,
		"deleteDatastoreFile",
		func(*simulator.Task) (vimtypes.AnyType, vimtypes.BaseMethodFault) {
			return nil, m.fault
		})

	return &methods.DeleteDatastoreFile_TaskBody{
		Res: &vimtypes.DeleteDatastoreFile_TaskResponse{
			Returnval: task.Run(ctx),
		},
	}
}
