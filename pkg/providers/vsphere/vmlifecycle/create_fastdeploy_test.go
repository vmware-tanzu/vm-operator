// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmlifecycle_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/go-logr/logr/funcr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware/govmomi/fault"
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
		// staleFileName is a file left in a stale VM directory.
		staleFileName = "stale.nvram"

		// deviceOrResourceBusy is the reason of a SystemError for a path
		// that is in use.
		deviceOrResourceBusy = "Device or resource busy"
	)

	var (
		ctx        *builder.TestContextForVCSim
		fm         *object.FileManager
		vm         *vmopv1.VirtualMachine
		ds         *object.Datastore
		vmCtx      pkgctx.VirtualMachineContext
		cancel     context.CancelFunc
		vmDirName  string
		vmDirPath  string
		configSpec vimtypes.VirtualMachineConfigSpec
		createArgs *vmlifecycle.CreateArgs

		// canceler cancels a wait for updates on the client.
		canceler *cancelingRoundTripper

		// mu protects the fields below, which change how vcsim handles the
		// calls that fast deploy makes, and record those calls.
		mu sync.Mutex

		// deleteTask, if not nil, replaces vcsim's first task to delete a file.
		deleteTask *fakeDeleteFileManager

		// deleteCallFault fails the call to delete the VM directory.
		deleteCallFault vimtypes.BaseMethodFault

		// deleteDirFault fails the call to delete a namespace mapping.
		deleteDirFault vimtypes.BaseMethodFault

		// makeDirFault fails the first call to create a directory.
		makeDirFault vimtypes.BaseMethodFault

		// searchFault fails searching the datastore.
		searchFault vimtypes.BaseMethodFault

		// namespaceManager converts namespace paths, if not nil.
		namespaceManager *stubNamespaceManager

		calls recordedCalls
		logs  []string
	)

	recorded := func() recordedCalls {
		mu.Lock()
		defer mu.Unlock()
		c := calls
		c.deletes = slices.Clone(calls.deletes)
		return c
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

		fm = object.NewFileManager(ctx.VCClient.Client)
		ds = object.NewDatastore(ctx.VCClient.Client, ctx.Datastore.Reference())
		Expect(ds.FindInventoryPath(ctx)).To(Succeed(),
			"failed to set InventoryPath and DatacenterPath for datastore object")

		var cancelCtx context.Context
		cancelCtx, cancel = context.WithCancel(ctx)
		vmCtx = pkgctx.VirtualMachineContext{
			Context: cancelCtx,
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
		deleteTask, deleteCallFault, deleteDirFault = nil, nil, nil
		makeDirFault, searchFault = nil, nil
		namespaceManager, calls, logs = nil, recordedCalls{}, nil
		mu.Unlock()
	})

	AfterEach(func() {
		cancel()
		ctx.SimulatorContext().Map.Handler = nil
		ctx.AfterEach()
		ctx = nil
		fm = nil
		vm = nil
		ds = nil
		createArgs = nil
	})

	JustBeforeEach(func() {
		configSpec = vimtypes.VirtualMachineConfigSpec{
			Name: vm.Name,
			Files: &vimtypes.VirtualMachineFileInfo{
				VmPathName: fmt.Sprintf("%s/%s.vmx", vmDirPath, vm.Name),
			},
		}

		dcFolders, err := ctx.Datacenter.Folders(ctx)
		Expect(err).ToNot(HaveOccurred(), "failed to fetch datacenter folder properties")
		pools, err := ctx.Finder.ResourcePoolList(ctx, "*")
		Expect(err).ToNot(HaveOccurred(), "failed to list resource pools")
		Expect(pools).ToNot(BeEmpty(), "no resource pools found in the test environment")
		defaultPool := pools[0]

		createArgs = &vmlifecycle.CreateArgs{
			ConfigSpec:        configSpec,
			UseContentLibrary: true,
			Datastores: []vmlifecycle.DatastoreRef{
				{
					MoRef:                            ctx.Datastore.Reference(),
					TopLevelDirectoryCreateSupported: true,
				},
			},
			DatacenterMoID:   ctx.Datacenter.Reference().Value,
			DiskPaths:        []string{ctx.ContentLibraryItem1Disk1Path}, // Only 1 disk
			FilePaths:        []string{ctx.ContentLibraryItem1NVRAMPath},
			ProviderItemID:   ctx.ContentLibraryItem1ID,
			FolderMoID:       dcFolders.VmFolder.Reference().Value,
			ResourcePoolMoID: defaultPool.Reference().Value,
		}

		canceler = &cancelingRoundTripper{
			RoundTripper: ctx.VCClient.Client.RoundTripper,
		}
		ctx.VCClient.Client.RoundTripper = canceler

		ctx.SimulatorContext().Map.Handler = func(
			sctx *simulator.Context,
			m *simulator.Method) (mo.Reference, vimtypes.BaseMethodFault) {

			mu.Lock()
			defer mu.Unlock()

			switch req := m.Body.(type) {
			case *vimtypes.DeleteDatastoreFile_Task:
				calls.deletes = append(calls.deletes, req.Name)
				if f := deleteCallFault; f != nil {
					deleteCallFault = nil
					return nil, f
				}
				if t := deleteTask; t != nil {
					t.FileManager = sctx.Map.Get(m.This).(*simulator.FileManager)
					sctx.Session.Put(t)
					deleteTask = nil
				}
			case *vimtypes.DeleteDirectory:
				calls.deletes = append(calls.deletes, req.DatastorePath)
				if f := deleteDirFault; f != nil {
					return nil, f
				}
			case *vimtypes.MakeDirectory, *vimtypes.CreateDirectory:
				if f := makeDirFault; f != nil {
					makeDirFault = nil
					return nil, f
				}
			case *vimtypes.RetrievePropertiesEx:
				for _, spec := range req.SpecSet {
					for _, ps := range spec.PropSet {
						if slices.Contains(ps.PathSet, "browser") {
							calls.browserReads++
						}
					}
				}
			case *vimtypes.SearchDatastore_Task:
				calls.searches++
				if f := searchFault; f != nil {
					searchFault = nil
					return nil, f
				}
			case *vimtypes.ConvertNamespacePathToUuidPath:
				calls.conversions++
				if namespaceManager != nil &&
					namespaceManager.DatastoreNamespaceManager == nil {

					namespaceManager.DatastoreNamespaceManager =
						sctx.Map.Get(m.This).(*simulator.DatastoreNamespaceManager)
					sctx.Session.Put(namespaceManager)
				}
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

	// copyFile copies the image's NVRAM file to the given datastore path.
	copyFile := func(dst string) {
		copyTask, err := fm.CopyDatastoreFile(
			ctx,
			ctx.ContentLibraryItem1NVRAMPath,
			ctx.Datacenter,
			dst,
			ctx.Datacenter,
			false)
		Expect(err).ToNot(HaveOccurred())
		Expect(copyTask.Wait(ctx)).To(Succeed(), "copying %q failed", dst)
	}

	// fakeDelete makes the first task to delete a file end with the given
	// fault, or with success if it is nil, after it removes the VM directory
	// if removeVMDir is true; otherwise the task deletes nothing.
	fakeDelete := func(f vimtypes.BaseMethodFault, removeVMDir bool) {
		t := &fakeDeleteFileManager{fault: f}
		if removeVMDir {
			simDS := ctx.SimulatorContext().Map.Get(
				ctx.Datastore.Reference()).(*simulator.Datastore)
			t.removeDir = path.Join(simDS.Path(), vmDirName)
		}
		mu.Lock()
		defer mu.Unlock()
		deleteTask = t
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

	// assertNoReclaimCalls asserts fast deploy made none of the calls that
	// reclaim a stale directory.
	assertNoReclaimCalls := func() {
		c := recorded()
		Expect(c.searches).To(BeZero(), "the datastore should not be searched")
		Expect(c.browserReads).To(BeZero(), "the datastore's browser should not be read")
		Expect(c.conversions).To(BeZero(), "no namespace path should be converted")
		Expect(c.deletes).To(BeEmpty(), "nothing should be deleted")
	}

	When("there is no stale directory", func() {
		It("should create the vm without the calls to reclaim a directory", func() {
			Expect(createVM()).To(Succeed(), "failed to create a new VM")

			assertNoReclaimCalls()
			assertDirExists(vmDirName, true)
		})
	})

	When("creating the vm directory fails", func() {
		JustBeforeEach(func() {
			mu.Lock()
			defer mu.Unlock()
			makeDirFault = &vimtypes.CannotCreateFile{
				FileFault: vimtypes.FileFault{File: vmDirPath},
			}
		})

		It("should not search or delete anything", func() {
			err := createVM()
			Expect(fault.Is(err, &vimtypes.CannotCreateFile{})).To(BeTrue(),
				"unexpected error: %v", err)
			Expect(err).To(MatchError(ContainSubstring(
				fmt.Sprintf("failed to create vm dir %q: ", vmDirPath))))

			c := recorded()
			Expect(c.searches).To(BeZero(), "the datastore should not be searched")
			Expect(c.deletes).To(BeEmpty(), "nothing should be deleted")
		})
	})

	When("there is a stale vm directory", func() {
		var staleFilePath string

		JustBeforeEach(func() {
			staleFilePath = path.Join(vmDirName, staleFileName)

			By("create a directory with a file in it")
			Expect(fm.MakeDirectory(ctx, vmDirPath, ctx.Datacenter, true)).To(
				Succeed(), "creating a new directory failed")
			copyFile(path.Join(vmDirPath, staleFileName))
			assertDirExists(staleFilePath, true)
		})

		// assertStaleDirReplaced asserts the VM is created after the stale
		// directory is deleted.
		assertStaleDirReplaced := func() {
			Expect(createVM()).To(Succeed(), "should be able to create a new VM")
			assertDirExists(vmDirName, true)
			assertDirExists(staleFilePath, false)
		}

		// assertStaleDirKept asserts the VM is neither created in, nor
		// deletes, the existing directory.
		assertStaleDirKept := func(reason string) {
			Expect(createVM()).To(MatchError(ContainSubstring(reason)))
			assertDirExists(staleFilePath, true)
		}

		When("the directory is a top-level directory", func() {
			It("should delete the stale directory and then succeed", func() {
				assertStaleDirReplaced()
			})
		})

		When("the vm was created before", func() {
			BeforeEach(func() {
				// The VM was deleted from vCenter, and its directory, which
				// may hold its data, is left behind.
				vm.Status.UniqueID = "vm-1"
			})

			It("should not delete the directory", func() {
				searchesBefore := recorded().searches
				Expect(createVM()).To(MatchError(
					ContainSubstring("the vm was created before")))

				c := recorded()
				Expect(c.searches).To(Equal(searchesBefore), "the datastore should not be searched")
				Expect(c.deletes).To(BeEmpty(), "nothing should be deleted")
				assertDirExists(staleFilePath, true)
			})
		})

		When("the directory has a vm configuration file", func() {
			JustBeforeEach(func() {
				// The directory holds a VM that is not in vCenter's
				// inventory, ex. the VM was unregistered.
				copyFile(path.Join(vmDirPath, vm.Name+".vmx"))
			})

			It("should not delete the directory", func() {
				assertStaleDirKept(path.Join(vmDirPath, vm.Name+".vmx"))

				Expect(recorded().deletes).To(BeEmpty(), "nothing should be deleted")
			})
		})

		When("the directory has a vm template configuration file", func() {
			JustBeforeEach(func() {
				copyFile(path.Join(vmDirPath, vm.Name+".vmtx"))
			})

			It("should not delete the directory", func() {
				assertStaleDirKept(path.Join(vmDirPath, vm.Name+".vmtx"))

				Expect(recorded().deletes).To(BeEmpty(), "nothing should be deleted")
			})
		})

		When("deleting the directory fails", func() {
			JustBeforeEach(func() {
				fakeDelete(&vimtypes.SystemError{Reason: deviceOrResourceBusy}, false)
			})

			It("should fail to create the vm with both errors", func() {
				err := createVM()
				Expect(fault.Is(err, &vimtypes.FileAlreadyExists{})).To(BeTrue(),
					"unexpected error: %v", err)
				Expect(err).To(MatchError(ContainSubstring(
					fmt.Sprintf("failed to create vm dir %q again", vmDirPath))))
				Expect(err).To(MatchError(ContainSubstring("failed to delete vm dir")))
				assertDirExists(staleFilePath, true)
			})
		})

		When("deleting the directory reports an error, but deletes it", func() {
			JustBeforeEach(func() {
				fakeDelete(&vimtypes.SystemError{Reason: deviceOrResourceBusy}, true)
			})

			It("should delete the stale directory, succeed, and log the delete error", func() {
				assertStaleDirReplaced()
				Expect(recordedLogs()).To(ContainElement(And(
					ContainSubstring("deleting the stale one reported an error"),
					ContainSubstring("failed to delete vm dir"))))
			})
		})

		When("deleting the directory reports success, but the directory stays", func() {
			JustBeforeEach(func() {
				fakeDelete(nil, false)
			})

			It("should fail to create the vm again, and keep the directory", func() {
				err := createVM()
				Expect(fault.Is(err, &vimtypes.FileAlreadyExists{})).To(BeTrue(),
					"unexpected error: %v", err)
				Expect(err).To(MatchError(ContainSubstring(
					fmt.Sprintf("failed to create vm dir %q again", vmDirPath))))
				Expect(err).ToNot(MatchError(ContainSubstring("failed to delete")))
				assertDirExists(staleFilePath, true)
			})
		})

		When("the call to delete the directory fails", func() {
			JustBeforeEach(func() {
				mu.Lock()
				defer mu.Unlock()
				deleteCallFault = &vimtypes.SystemError{Reason: deviceOrResourceBusy}
			})

			It("should fail to create the vm with both errors", func() {
				err := createVM()
				Expect(fault.Is(err, &vimtypes.FileAlreadyExists{})).To(BeTrue(),
					"unexpected error: %v", err)
				Expect(err).To(MatchError(ContainSubstring("failed to call delete api")))
				assertDirExists(staleFilePath, true)
			})
		})

		When("waiting to check the directory for a vm configuration file is cancelled", func() {
			JustBeforeEach(func() {
				canceler.cancelWait(cancel)
			})

			It("should not delete the directory", func() {
				err := createVM()
				Expect(err).To(MatchError(
					ContainSubstring("failed to check for a vm configuration file")))
				Expect(err).To(MatchError(ContainSubstring("task did not complete")))
				Expect(errors.Is(err, context.Canceled)).To(BeTrue(), "unexpected error: %v", err)

				Expect(canceler.sentDeletes()).To(BeEmpty(), "no delete should be sent")
				assertDirExists(staleFilePath, true)
			})
		})

		When("checking the directory for a vm configuration file fails", func() {
			JustBeforeEach(func() {
				mu.Lock()
				defer mu.Unlock()
				searchFault = &vimtypes.SystemError{Reason: deviceOrResourceBusy}
			})

			It("should not delete the directory", func() {
				Expect(createVM()).To(MatchError(
					ContainSubstring("failed to check for a vm configuration file")))

				Expect(recorded().deletes).To(BeEmpty(), "nothing should be deleted")
				assertDirExists(staleFilePath, true)
			})
		})
	})

	When("creating the vm fails after its directory is created", func() {
		JustBeforeEach(useMismatchedDisks)

		It("should cleanup the newly created vm directory", func() {
			By("verify no directory exists initially")
			assertDirExists(vmDirName, false)

			By("create a VM with mismatch disks")
			Expect(createVM()).To(MatchError(ContainSubstring("failed to find cached file")))

			By("verify no directory exists after")
			assertDirExists(vmDirName, false)
		})

		When("deleting the directory reports it does not exist", func() {
			JustBeforeEach(func() {
				fakeDelete(&vimtypes.FileNotFound{}, false)
			})

			It("should return only the vm creation error", func() {
				err := createVM()
				Expect(err).To(MatchError(ContainSubstring("failed to find cached file")))
				Expect(err).ToNot(MatchError(ContainSubstring("vm dir")))
			})
		})
	})

	When("the datastore does not support top-level directories", func() {
		// uuidDirs returns the datastore's root directories that are named
		// with a UUID, which is how vcsim names the directories that the
		// datastore namespace manager creates.
		uuidDirs := func() []string {
			b, err := ds.Browser(ctx)
			Expect(err).ToNot(HaveOccurred())
			t, err := b.SearchDatastore(ctx, ds.Path(""),
				&vimtypes.HostDatastoreBrowserSearchSpec{
					MatchPattern: []string{"????????-????-????-????-????????????"},
				})
			Expect(err).ToNot(HaveOccurred())
			info, err := t.WaitForResult(ctx, nil)
			Expect(err).ToNot(HaveOccurred())
			var names []string
			res := info.Result.(vimtypes.HostDatastoreBrowserSearchResults)
			for _, f := range res.File {
				names = append(names, f.GetFileInfo().Path)
			}
			return names
		}

		// writeFile writes a file in the given vcsim directory. vcsim cannot
		// copy the content library's files once the datastore is vSAN.
		writeFile := func(dir, name string) {
			Expect(os.WriteFile(path.Join(dir, name), []byte(name), 0o600)).To(Succeed())
		}

		BeforeEach(func() {
			// On a vSAN datastore, vcsim creates the directory with the
			// datastore namespace manager and names it with a UUID.
			sctx := ctx.SimulatorContext()
			sctx.WithLock(ctx.Datastore.Reference(), func() {
				simDS := sctx.Map.Get(
					ctx.Datastore.Reference()).(*simulator.Datastore)
				simDS.Summary.Type = string(vimtypes.HostFileSystemVolumeFileSystemTypeVsan)
			})
		})

		JustBeforeEach(func() {
			createArgs.Datastores[0].TopLevelDirectoryCreateSupported = false

			// vcsim's namespace paths start with the datastore's local path.
			simDS := ctx.SimulatorContext().Map.Get(
				ctx.Datastore.Reference()).(*simulator.Datastore)
			createArgs.Datastores[0].URL = simDS.Path()
		})

		When("there is no stale directory", func() {
			JustBeforeEach(func() {
				// vcsim cannot resolve the content library's files once the
				// datastore is vSAN, so do not copy them.
				createArgs.FilePaths = nil
			})

			It("should create the vm in a namespace directory without the calls to reclaim a directory", func() {
				vmRef, err := vmlifecycle.CreateVirtualMachine(
					vmCtx,
					ctx.Client,
					ctx.RestClient,
					ctx.VCClient.Client,
					ctx.Finder,
					createArgs)
				Expect(err).ToNot(HaveOccurred(), "failed to create a new VM")

				assertNoReclaimCalls()
				names := uuidDirs()
				Expect(names).To(HaveLen(1), "the directory should exist")

				By("verify the vm's configuration file is in the namespace directory")
				var moVM mo.VirtualMachine
				Expect(object.NewVirtualMachine(ctx.VCClient.Client, *vmRef).Properties(
					ctx, *vmRef, []string{"config.files"}, &moVM)).To(Succeed())
				Expect(moVM.Config.Files.VmPathName).To(Equal(fmt.Sprintf(
					"[%s] %s/%s.vmx", ctx.Datastore.Name(), names[0], vm.Name)))
			})
		})

		When("creating the vm fails after its directory is created", func() {
			JustBeforeEach(useMismatchedDisks)

			It("should cleanup the vm directory and its namespace mapping", func() {
				err := createVM()
				Expect(err).To(MatchError(ContainSubstring("failed to find cached file")))
				Expect(err).ToNot(MatchError(ContainSubstring("vm dir")))

				deletes := recorded().deletes
				Expect(deletes).To(HaveLen(2), "the directory and its namespace mapping should be deleted")
				uuidPath := deletes[1]
				Expect(uuidPath).To(HavePrefix(createArgs.Datastores[0].URL+"/"),
					"the namespace mapping should be deleted last, by its UUID path")

				By("verify the directory was deleted by its UUID name, and then its namespace mapping")
				Expect(deletes).To(Equal([]string{
					fmt.Sprintf("[%s] %s", ctx.Datastore.Name(), path.Base(uuidPath)),
					uuidPath,
				}))
				Expect(uuidDirs()).To(BeEmpty(),
					"the directory should not exist after cleanup")
			})

			When("deleting the directory and its namespace mapping fails", func() {
				JustBeforeEach(func() {
					fakeDelete(&vimtypes.SystemError{Reason: deviceOrResourceBusy}, false)
					mu.Lock()
					defer mu.Unlock()
					deleteDirFault = &vimtypes.SystemError{Reason: deviceOrResourceBusy}
				})

				It("should return the vm creation and both delete errors", func() {
					err := createVM()
					Expect(err).To(MatchError(ContainSubstring("failed to find cached file")))
					Expect(err).To(MatchError(ContainSubstring("failed to delete vm dir \"")))
					Expect(err).To(MatchError(ContainSubstring("failed to delete vm dir namespace mapping")))
				})
			})

			When("deleting the directory fails", func() {
				JustBeforeEach(func() {
					fakeDelete(&vimtypes.SystemError{Reason: deviceOrResourceBusy}, false)
				})

				It("should still delete the namespace mapping", func() {
					err := createVM()
					Expect(err).To(MatchError(ContainSubstring("failed to find cached file")))
					Expect(err).To(MatchError(ContainSubstring("failed to delete vm dir")))

					Expect(recorded().deletes).To(HaveLen(2), "the namespace mapping should be deleted")
				})
			})
		})

		When("there is a stale vm namespace", func() {
			var (
				staleUUIDPath string
				staleDirPath  string
			)

			JustBeforeEach(func() {
				createArgs.FilePaths = nil

				By("create a namespace with a file in it")
				nm := object.NewDatastoreNamespaceManager(ctx.VCClient.Client)
				p, err := nm.CreateDirectory(ctx, ds, vmDirName, "")
				Expect(err).ToNot(HaveOccurred())
				staleUUIDPath = p
				staleDirPath = fmt.Sprintf("[%s] %s",
					ctx.Datastore.Name(), path.Base(staleUUIDPath))
				writeFile(staleUUIDPath, staleFileName)
				Expect(uuidDirs()).To(ConsistOf(path.Base(staleUUIDPath)))

				mu.Lock()
				defer mu.Unlock()
				namespaceManager = &stubNamespaceManager{uuidPath: staleUUIDPath}
			})

			It("should delete the stale namespace and then succeed", func() {
				Expect(createVM()).To(Succeed(), "should be able to create a new VM")

				By("verify the namespace path is the datastore URL's path and the name")
				Expect(namespaceManager.namespaceURL.Load()).To(Equal(
					path.Join(createArgs.Datastores[0].URL, vmDirName)))
				Expect(namespaceManager.datacenter.Load()).To(Equal(ctx.Datacenter.Reference()))

				By("verify the directory was deleted, and then its namespace mapping")
				Expect(recorded().deletes).To(Equal([]string{staleDirPath, staleUUIDPath}))

				names := uuidDirs()
				Expect(names).To(HaveLen(1), "the new directory should exist")
				Expect(names).ToNot(ContainElement(path.Base(staleUUIDPath)),
					"the stale directory should not exist")
			})

			When("the vm was created before", func() {
				BeforeEach(func() {
					vm.Status.UniqueID = "vm-1"
				})

				It("should not search or delete anything", func() {
					searchesBefore := recorded().searches
					Expect(createVM()).To(MatchError(
						ContainSubstring("the vm was created before")))

					c := recorded()
					Expect(c.searches).To(Equal(searchesBefore), "the datastore should not be searched")
					Expect(c.conversions).To(BeZero(), "no namespace path should be converted")
					Expect(c.deletes).To(BeEmpty(), "nothing should be deleted")
					Expect(uuidDirs()).To(ConsistOf(path.Base(staleUUIDPath)))
				})
			})

			When("the namespace has a vm configuration file", func() {
				JustBeforeEach(func() {
					writeFile(staleUUIDPath, vm.Name+".vmx")
				})

				It("should not delete the namespace", func() {
					Expect(createVM()).To(MatchError(
						ContainSubstring(path.Join(staleDirPath, vm.Name+".vmx"))))

					Expect(recorded().deletes).To(BeEmpty(), "nothing should be deleted")
					Expect(uuidDirs()).To(ConsistOf(path.Base(staleUUIDPath)))
				})
			})

			When("the namespace's UUID path is the datastore's root", func() {
				JustBeforeEach(func() {
					mu.Lock()
					defer mu.Unlock()
					namespaceManager.uuidPath = path.Dir(staleUUIDPath)
				})

				It("should not delete anything", func() {
					Expect(createVM()).To(MatchError(
						ContainSubstring("invalid UUID path")))

					Expect(recorded().deletes).To(BeEmpty(), "nothing should be deleted")
				})
			})

			When("the namespace's UUID path ends with a slash", func() {
				JustBeforeEach(func() {
					mu.Lock()
					defer mu.Unlock()
					namespaceManager.uuidPath = staleUUIDPath + "/"
				})

				It("should delete the stale namespace by its clean path and then succeed", func() {
					Expect(createVM()).To(Succeed(), "should be able to create a new VM")
					Expect(recorded().deletes).To(Equal([]string{staleDirPath, staleUUIDPath}))
				})
			})

			When("converting the namespace path fails", func() {
				JustBeforeEach(func() {
					mu.Lock()
					defer mu.Unlock()
					namespaceManager.fault = &vimtypes.InvalidDatastorePath{}
				})

				It("should not delete anything", func() {
					err := createVM()
					Expect(err).To(MatchError(ContainSubstring("failed to get uuid path")))
					Expect(fault.Is(err, &vimtypes.InvalidDatastorePath{})).To(BeTrue(),
						"unexpected error: %v", err)

					Expect(recorded().deletes).To(BeEmpty(), "nothing should be deleted")
				})
			})

			When("the datastore URL has vCenter's form", func() {
				const dsURLPath = "/vmfs/volumes/vsan:52a389ef91023900-569608edb88147ea"

				JustBeforeEach(func() {
					createArgs.Datastores[0].URL = "ds://" + dsURLPath + "/"
					mu.Lock()
					defer mu.Unlock()
					namespaceManager.uuidPath = path.Join(dsURLPath, path.Base(staleUUIDPath))
				})

				It("should convert the vSphere namespace path and delete the namespace", func() {
					// vcsim cannot delete a mapping by this path, but the
					// directory delete already removed it, so the create
					// succeeds.
					Expect(createVM()).To(Succeed(), "should be able to create a new VM")

					Expect(namespaceManager.namespaceURL.Load()).To(Equal(
						path.Join(dsURLPath, vmDirName)))

					Expect(recorded().deletes).To(Equal([]string{
						staleDirPath, path.Join(dsURLPath, path.Base(staleUUIDPath)),
					}))
				})
			})
		})
	})
})

// recordedCalls are the calls of fast deploy that the specs record.
type recordedCalls struct {
	searches     int
	conversions  int
	browserReads int

	// deletes are the paths of the directory deletes and the namespace
	// mapping deletes, in order.
	deletes []string
}

// cancelingRoundTripper is a client round tripper that cancels the first
// wait for updates after a search of a datastore, instead of sending it, as a
// cancel does before vCenter answers, and records the deletes that the client
// tries to send, even on a cancelled context.
type cancelingRoundTripper struct {
	soap.RoundTripper

	mu       sync.Mutex
	cancel   context.CancelFunc
	searched bool
	deletes  []string
}

// sentDeletes returns the paths of the directory and namespace mapping
// deletes that the client tried to send, in order.
func (r *cancelingRoundTripper) sentDeletes() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.deletes)
}

// cancelWait makes r cancel the first wait for updates after the next search
// of a datastore.
func (r *cancelingRoundTripper) cancelWait(cancel context.CancelFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancel, r.searched = cancel, false
}

func (r *cancelingRoundTripper) RoundTrip(
	ctx context.Context,
	req, res soap.HasFault) error {

	if r.cancels(req) {
		return ctx.Err()
	}
	return r.RoundTripper.RoundTrip(ctx, req, res)
}

// cancels records req if it is a delete, and returns whether req is the wait
// to cancel, after it cancels it.
func (r *cancelingRoundTripper) cancels(req soap.HasFault) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	switch req := req.(type) {
	case *methods.DeleteDatastoreFile_TaskBody:
		r.deletes = append(r.deletes, req.Req.Name)
	case *methods.DeleteDirectoryBody:
		r.deletes = append(r.deletes, req.Req.DatastorePath)
	case *methods.SearchDatastore_TaskBody:
		r.searched = true
	case *methods.WaitForUpdatesExBody:
		if r.cancel != nil && r.searched {
			r.cancel()
			r.cancel = nil
			return true
		}
	}
	return false
}

// The test types below replace a vcsim object for a single session, with the
// session's registry. vcsim looks up the objects of a session's calls in that
// registry first, but uses the global registry for its own work.

// fakeDeleteFileManager is a vcsim file manager whose first task to delete a
// file ends with the given fault, or with success if it is nil, after it
// removes the local directory removeDir if that is not empty; it deletes
// nothing else.
type fakeDeleteFileManager struct {
	*simulator.FileManager
	fault     vimtypes.BaseMethodFault
	removeDir string
	done      atomic.Bool
}

func (m *fakeDeleteFileManager) DeleteDatastoreFileTask(
	ctx *simulator.Context,
	req *vimtypes.DeleteDatastoreFile_Task) soap.HasFault {

	if m.done.Swap(true) {
		return m.FileManager.DeleteDatastoreFileTask(ctx, req)
	}

	task := simulator.CreateTask(
		m.FileManager,
		"deleteDatastoreFile",
		func(*simulator.Task) (vimtypes.AnyType, vimtypes.BaseMethodFault) {
			if m.removeDir != "" {
				_ = os.RemoveAll(m.removeDir)
			}
			return nil, m.fault
		})

	return &methods.DeleteDatastoreFile_TaskBody{
		Res: &vimtypes.DeleteDatastoreFile_TaskResponse{
			Returnval: task.Run(ctx),
		},
	}
}

// stubNamespaceManager is a vcsim datastore namespace manager that converts
// any namespace path to the given UUID path, or fails with the given fault.
// vcsim does not convert a namespace path to its UUID path the way vCenter
// does.
type stubNamespaceManager struct {
	*simulator.DatastoreNamespaceManager
	uuidPath string
	fault    vimtypes.BaseMethodFault

	// namespaceURL and datacenter are the arguments of the last conversion.
	namespaceURL atomic.Value
	datacenter   atomic.Value
}

//nolint:revive // vcsim calls the method by its name in the vSphere API.
func (m *stubNamespaceManager) ConvertNamespacePathToUuidPath(
	_ *simulator.Context,
	req *vimtypes.ConvertNamespacePathToUuidPath) soap.HasFault {

	m.namespaceURL.Store(req.NamespaceUrl)
	if req.Datacenter != nil {
		m.datacenter.Store(*req.Datacenter)
	}

	body := new(methods.ConvertNamespacePathToUuidPathBody)
	if m.fault != nil {
		body.Fault_ = simulator.Fault("", m.fault)
		return body
	}
	body.Res = &vimtypes.ConvertNamespacePathToUuidPathResponse{
		Returnval: m.uuidPath,
	}
	return body
}
