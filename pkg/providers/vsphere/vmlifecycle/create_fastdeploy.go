// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmlifecycle

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/go-logr/logr"
	"github.com/vmware/govmomi/fault"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/internal"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

func fastDeploy(
	vmCtx pkgctx.VirtualMachineContext,
	vimClient *vim25.Client,
	createArgs *CreateArgs) (vmRef *vimtypes.ManagedObjectReference, retErr error) {

	logger := vmCtx.Logger.WithName("fastDeploy")

	if len(createArgs.Datastores) == 0 {
		return nil, errors.New("no compatible datastores")
	}

	vmDir := path.Dir(createArgs.ConfigSpec.Files.VmPathName)
	logger.Info("Got vm dir", "vmDir", vmDir)

	var dp object.DatastorePath
	if !dp.FromString(vmDir) {
		return nil, fmt.Errorf("invalid datastore path: %s", vmDir)
	}

	srcFilePaths := createArgs.FilePaths
	logger.Info("Got source file paths", "srcFilePaths", srcFilePaths)

	dstDiskFormat := pkgutil.GetPreferredDiskFormat(
		createArgs.Datastores[0].DiskFormats...)
	logger.Info("Got destination disk format", "dstDiskFormat", dstDiskFormat)

	datacenter := object.NewDatacenter(
		vimClient,
		vimtypes.ManagedObjectReference{
			Type:  string(vimtypes.ManagedObjectTypeDatacenter),
			Value: createArgs.DatacenterMoID,
		})
	logger.Info("Got datacenter", "datacenter", datacenter.Reference())

	// Create the directory where the VM will be created.
	var (
		nm = object.NewDatastoreNamespaceManager(vimClient)
		fm = object.NewFileManager(vimClient)
		ds = object.NewDatastore(vimClient, createArgs.Datastores[0].MoRef)
	)

	vmDirPath, vmDirUUIDPath, err := fastDeployCreateDirectory(
		vmCtx,
		logger,
		datacenter,
		ds,
		fm,
		nm,
		createArgs.Datastores[0],
		dp,
		vmCtx.VM.Status.UniqueID != "")
	if err != nil {
		return nil, err
	}

	createArgs.ConfigSpec.Files.VmPathName = path.Join(
		vmDirPath, path.Base(createArgs.ConfigSpec.Files.VmPathName))

	logger.Info("Updated vm dir paths",
		"vmDirPath", vmDirPath,
		"vmDirUUIDPath", vmDirUUIDPath,
		"vmPathName", createArgs.ConfigSpec.Files.VmPathName)

	// Register cleanup defer immediately after directory creation.
	defer func() {
		if retErr == nil {
			// Do not delete the VM directory if this function succeeded.
			return
		}

		// Use a context that is not cancelled when the parent is, so cleanup
		// runs even if the request is cancelled. Preserves the VC opID so
		// cleanup is correlated with the failed create in VC logs.
		ctx := context.WithoutCancel(vmCtx.Context)

		if err := fastDeployDeleteDirectory(
			ctx,
			datacenter,
			fm,
			nm,
			vmDirPath,
			vmDirUUIDPath); err != nil {

			retErr = fmt.Errorf("%w,%w", err, retErr)
		}
	}()

	var (
		disks                      []*vimtypes.VirtualDisk
		diskSpecs                  []*vimtypes.VirtualDeviceConfigSpec
		srcDiskPaths               []string
		dstDiskPaths               []string
		dstDiskPathToSrcDiskPath   = map[string]string{}
		dstDiskPathToDiskSpecIndex = map[string]int{}
	)

	for i := range createArgs.ConfigSpec.DeviceChange {
		dc := createArgs.ConfigSpec.DeviceChange[i].GetVirtualDeviceConfigSpec()
		if d, ok := dc.Device.(*vimtypes.VirtualDisk); ok {
			if bfb, ok := d.Backing.(vimtypes.BaseVirtualDeviceFileBackingInfo); ok {
				if d.VDiskId == nil {

					d.VirtualDiskFormat = string(dstDiskFormat)
					fb := bfb.GetVirtualDeviceFileBackingInfo()
					fb.Datastore = &createArgs.Datastores[0].MoRef

					disks = append(disks, d)
					diskSpecs = append(diskSpecs, dc)

					if fileName := fb.FileName; fileName != "" {
						// If the disk already has a file name associated with
						// it, then use that file name to check the map of
						// cached file names to find the disk's cached path.
						cachedFilePath := createArgs.CachedFileNames[fileName]
						if cachedFilePath == "" {
							return nil, fmt.Errorf(
								"failed to find cached file for %q", fileName)
						}

						// The srcDiskPaths list is only made up of disks
						// that are to be deployed with the VM. There may
						// be a cached disk that is not actually used in the
						// VM, but we do not care about that disk.
						srcDiskPaths = append(srcDiskPaths, cachedFilePath)

						// Construct the destination disk path for this disk
						// that derives from a cached disk.
						dstDiskPath := fmt.Sprintf(
							"%s/disk-%d.vmdk",
							vmDirPath,
							len(dstDiskPaths))
						dstDiskPaths = append(dstDiskPaths, dstDiskPath)
						dstDiskPathToDiskSpecIndex[dstDiskPath] = len(diskSpecs) - 1

						// Make it possible for subsequent functions to
						// query the path of the cached disk from the
						// newly constructed dstDiskPath.
						dstDiskPathToSrcDiskPath[dstDiskPath] = cachedFilePath

						// Update the disk's file path to use the newly
						// constructed dstDiskPath.
						fb.FileName = dstDiskPath
					}
				}
			}
		}
	}

	logger.Info("Got disks", "disks", disks)
	logger.Info("Got disk specs", "diskSpecs", diskSpecs)
	logger.Info("Got source disk paths", "srcDiskPaths", srcDiskPaths)
	logger.Info("Got destination disk paths", "dstDiskPaths", dstDiskPaths)
	logger.Info("Got destination disk paths to source disk paths map",
		"dstDiskPathToSrcDiskPath", dstDiskPathToSrcDiskPath)

	dstFilePaths := make([]string, len(srcFilePaths))
	for i := 0; i < len(dstFilePaths); i++ {
		// Rename file using vm name + same extension
		ext := path.Ext(srcFilePaths[i])
		name := createArgs.ConfigSpec.Name + ext

		dstFilePaths[i] = path.Join(vmDirPath, name)
	}
	logger.Info("Got destination file paths", "dstFilePaths", dstFilePaths)

	// Copy any non-disk files to the target directory.
	for i := range dstFilePaths {
		task, err := fm.CopyDatastoreFile(
			vmCtx,
			srcFilePaths[i],
			datacenter,
			dstFilePaths[i],
			datacenter, false)
		if err != nil {
			return nil, err
		}
		if err = task.Wait(vmCtx); err != nil {
			return nil, err
		}
	}

	// Update the config spec to know about a potential NVRAM file.
	for i := range createArgs.ConfigSpec.ExtraConfig {
		ov := createArgs.ConfigSpec.ExtraConfig[i].GetOptionValue()

		if ov != nil && ov.Key == "nvram" {

			if v, ok := ov.Value.(string); ok {

				oldNvramPath := v

				for j := range dstFilePaths {
					if strings.EqualFold(".nvram", path.Ext(dstFilePaths[j])) {
						newNvramPath := path.Base(dstFilePaths[j])
						logger.Info("Updated NVRAM in ExtraConfig",
							"oldValue", oldNvramPath,
							"newValue", newNvramPath)
						createArgs.ConfigSpec.ExtraConfig[i] = &vimtypes.OptionValue{
							Key:   ov.Key,
							Value: newNvramPath,
						}
					}
				}
			}
		}
	}

	folder := object.NewFolder(vimClient, vimtypes.ManagedObjectReference{
		Type:  "Folder",
		Value: createArgs.FolderMoID,
	})
	logger.Info("Got folder", "folder", folder.Reference())

	pool := object.NewResourcePool(vimClient, vimtypes.ManagedObjectReference{
		Type:  "ResourcePool",
		Value: createArgs.ResourcePoolMoID,
	})
	logger.Info("Got pool", "pool", pool.Reference())

	var host *object.HostSystem
	if createArgs.HostMoID != "" {
		host = object.NewHostSystem(vimClient, vimtypes.ManagedObjectReference{
			Type:  "HostSystem",
			Value: createArgs.HostMoID,
		})
		logger.Info("Got host", "host", host.Reference())
	}

	// Determine the type of fast deploy operation.
	var (
		fastDeployMode       string
		fastDeployModeReason string
	)

	switch {
	case createArgs.IsEncryptedStorageProfile:
		fastDeployMode = pkgconst.FastDeployModeDirect
		fastDeployModeReason = "encrypted storage profile"
	case !pkgutil.IsOnlinePromoteDisksSupported(createArgs.ConfigSpec):
		fastDeployMode = pkgconst.FastDeployModeDirect
		fastDeployModeReason = "online promote disks not supported"
	case isBootDiskExtended(vmCtx.VM, disks):
		// vSphere cannot extend a disk that has a parent, so a linked clone's
		// boot disk cannot be resized before power on.
		fastDeployMode = pkgconst.FastDeployModeDirect
		fastDeployModeReason = "boot disk capacity larger than image"
	default:
		fastDeployMode = vmCtx.VM.Annotations[pkgconst.FastDeployAnnotationKey]
		if fastDeployMode == "" {
			fastDeployMode = pkgcfg.FromContext(vmCtx).FastDeployMode
			fastDeployModeReason = "global default"
		} else {
			fastDeployModeReason = "from annotation"
		}
	}

	logger.Info(
		"Deploying VM with Fast Deploy",
		"mode", fastDeployMode,
		"reason", fastDeployModeReason,
		"k8sVMCreateTimestamp", vmCtx.VM.CreationTimestamp.Format(time.RFC3339))

	if strings.EqualFold(fastDeployMode, pkgconst.FastDeployModeLinked) {
		return fastDeployLinked(
			vmCtx,
			folder,
			pool,
			host,
			createArgs.ConfigSpec,
			createArgs.Datastores[0].MoRef,
			disks,
			diskSpecs,
			srcDiskPaths,
			dstDiskPathToSrcDiskPath,
			dstDiskPathToDiskSpecIndex)
	}

	return fastDeployDirect(
		vmCtx,
		datacenter,
		folder,
		pool,
		host,
		createArgs.ConfigSpec,
		diskSpecs,
		dstDiskFormat,
		dstDiskPaths,
		srcDiskPaths)
}

func fastDeployLinked(
	ctx context.Context,
	folder *object.Folder,
	pool *object.ResourcePool,
	host *object.HostSystem,
	configSpec vimtypes.VirtualMachineConfigSpec,
	datastoreRef vimtypes.ManagedObjectReference,
	disks []*vimtypes.VirtualDisk,
	diskSpecs []*vimtypes.VirtualDeviceConfigSpec,
	srcDiskPaths []string,
	dstDiskPathToSrcDiskPath map[string]string,
	dstDiskPathToDiskSpecIndex map[string]int) (*vimtypes.ManagedObjectReference, error) {

	logger := pkglog.FromContextOrDefault(ctx).WithName("fastDeployLinked")

	if len(srcDiskPaths) > 0 {
		// Ensure all the parent disks are added to the ExtraConfig as the
		// special vmprov.keepDisks value to prevent the parent disk from being
		// deleted with the VM when it is deleted and/or promoted.
		srcDiskNames := make([]string, len(srcDiskPaths))
		for i := range srcDiskPaths {
			srcDiskNames[i] = path.Base(srcDiskPaths[i])
		}
		exConfigKeyVal := &vimtypes.OptionValue{
			Key:   pkgconst.VMProvKeepDisksExtraConfigKey,
			Value: strings.Join(srcDiskNames, ","),
		}
		configSpec.ExtraConfig = append(configSpec.ExtraConfig, exConfigKeyVal)
		logger.Info(
			"Preserving linked parents on delete/promote via extraConfig",
			"extraConfigKey", exConfigKeyVal.Key,
			"extraConfigValue", exConfigKeyVal.Value)
	}

	logger.Info("Preparing to range over disks",
		"disks", disks,
		"len(disks)", len(disks),
		"diskSpecs", diskSpecs,
		"len(diskSpecs)", len(diskSpecs))

	for i := range disks {
		if bfb, ok := disks[i].Backing.(vimtypes.BaseVirtualDeviceFileBackingInfo); ok {
			fb := bfb.GetVirtualDeviceFileBackingInfo()

			// Point the disk to its parent.
			srcDiskPath := dstDiskPathToSrcDiskPath[fb.FileName]
			if srcDiskPath != "" {
				if diskSpecIndex, ok := dstDiskPathToDiskSpecIndex[fb.FileName]; ok {
					if b := diskSpecs[diskSpecIndex].Backing; b != nil {
						// Linked clones do not fully support encryption, so remove
						// the possible crypto information from this child disk.
						b.Crypto = nil
					}
				}

				switch tBack := disks[i].Backing.(type) {
				case *vimtypes.VirtualDiskFlatVer2BackingInfo:
					tBack.Parent = &vimtypes.VirtualDiskFlatVer2BackingInfo{
						VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
							Datastore: &datastoreRef,
							FileName:  srcDiskPath,
						},
						DiskMode:        string(vimtypes.VirtualDiskModePersistent),
						ThinProvisioned: ptr.To(true),
					}
				case *vimtypes.VirtualDiskSeSparseBackingInfo:
					tBack.Parent = &vimtypes.VirtualDiskSeSparseBackingInfo{
						VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
							Datastore: &datastoreRef,
							FileName:  srcDiskPath,
						},
						DiskMode: string(vimtypes.VirtualDiskModePersistent),
					}
				case *vimtypes.VirtualDiskSparseVer2BackingInfo:
					tBack.Parent = &vimtypes.VirtualDiskSparseVer2BackingInfo{
						VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
							Datastore: &datastoreRef,
							FileName:  srcDiskPath,
						},
						DiskMode: string(vimtypes.VirtualDiskModePersistent),
					}
				}
			}
		}
	}

	return fastDeployCreateVM(ctx, logger, folder, pool, host, configSpec)
}

func fastDeployDirect(
	ctx context.Context,
	datacenter *object.Datacenter,
	folder *object.Folder,
	pool *object.ResourcePool,
	host *object.HostSystem,
	configSpec vimtypes.VirtualMachineConfigSpec,
	diskSpecs []*vimtypes.VirtualDeviceConfigSpec,
	diskFormat vimtypes.DatastoreSectorFormat,
	dstDiskPaths,
	srcDiskPaths []string) (*vimtypes.ManagedObjectReference, error) {

	logger := pkglog.FromContextOrDefault(ctx).WithName("fastDeployDirect")

	for i := range diskSpecs {
		if d, ok := diskSpecs[i].Device.(*vimtypes.VirtualDisk); ok {
			if d.VDiskId == nil {
				if bfb, ok := d.Backing.(vimtypes.BaseVirtualDeviceFileBackingInfo); ok {
					fb := bfb.GetVirtualDeviceFileBackingInfo()
					if fb.FileName == "" {
						diskSpecs[i].FileOperation = vimtypes.VirtualDeviceConfigSpecFileOperationCreate
					} else {
						diskSpecs[i].FileOperation = ""
					}
				}
			}
		}
	}

	// Copy each disk into the VM directory.
	if err := fastDeployDirectCopyDisks(
		ctx,
		logger,
		datacenter,
		configSpec,
		srcDiskPaths,
		dstDiskPaths,
		diskFormat); err != nil {

		return nil, err
	}

	return fastDeployCreateVM(ctx, logger, folder, pool, host, configSpec)
}

func fastDeployCreateVM(
	ctx context.Context,
	logger logr.Logger,
	folder *object.Folder,
	pool *object.ResourcePool,
	host *object.HostSystem,
	configSpec vimtypes.VirtualMachineConfigSpec) (*vimtypes.ManagedObjectReference, error) {

	internal.LogSanitized(ctx, logger, "Creating VM", "configSpec", configSpec, pkgutil.SanitizeConfigSpec)

	createTask, err := folder.CreateVM(
		ctx,
		configSpec,
		pool,
		host)
	if err != nil {
		return nil, fmt.Errorf("failed to call create task: %w", err)
	}

	createTaskInfo, err := createTask.WaitForResult(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to wait for create task: %w", err)
	}

	vmRefVal, ok := createTaskInfo.Result.(vimtypes.ManagedObjectReference)
	if !ok {
		return nil, fmt.Errorf(
			"failed to assert create task result is ref: %[1]T %+[1]v",
			createTaskInfo.Result)
	}

	return &vmRefVal, nil
}

func fastDeployDirectCopyDisks(
	ctx context.Context,
	logger logr.Logger,
	datacenter *object.Datacenter,
	configSpec vimtypes.VirtualMachineConfigSpec,
	srcDiskPaths,
	dstDiskPaths []string,
	diskFormat vimtypes.DatastoreSectorFormat) error {

	var (
		wg            sync.WaitGroup
		copyDiskTasks = make([]*object.Task, len(srcDiskPaths))
		copyDiskErrs  = make(chan error, len(srcDiskPaths))
		copyDiskSpec  = vimtypes.FileBackedVirtualDiskSpec{
			VirtualDiskSpec: vimtypes.VirtualDiskSpec{
				AdapterType: string(vimtypes.VirtualDiskAdapterTypeLsiLogic),
				DiskType:    string(vimtypes.VirtualDiskTypeThin),
			},
			SectorFormat: string(diskFormat),
			Profile:      configSpec.VmProfile,
			Crypto:       configSpec.Crypto,
		}
		diskManager = object.NewVirtualDiskManager(datacenter.Client())
	)

	for i := range srcDiskPaths {
		s := srcDiskPaths[i]
		d := dstDiskPaths[i]

		logger.Info(
			"Copying disk",
			"dstDiskPath", d,
			"srcDiskPath", s,
			"copyDiskSpec", copyDiskSpec)

		t, err := diskManager.CopyVirtualDisk(
			ctx,
			s,
			datacenter,
			d,
			datacenter,
			&copyDiskSpec,
			false)
		if err != nil {
			logger.Error(err, "failed to copy disk, cancelling other tasks")

			// Cancel any other outstanding disk copies.
			for _, t := range copyDiskTasks {
				if t != nil {
					// Cancel the task using a background context to ensure it
					// goes through.
					_ = t.Cancel(context.Background())
				}
			}

			logger.Info("waiting on other copy tasks to complete")
			// Wait on any other outstanding disk copies to complete before
			// returning to ensure the parent folder can be cleaned up.
			wg.Wait()
			logger.Info("waited on other copy tasks to complete")

			return fmt.Errorf("failed to call copy disk %q to %q: %w", s, d, err)
		}

		wg.Add(1)
		copyDiskTasks[i] = t

		// Background is used so the copy always runs to completion even if
		// the parent is canceled.
		go func() { //nolint:gosec
			defer wg.Done()
			if err := t.Wait(context.Background()); err != nil {
				copyDiskErrs <- fmt.Errorf(
					"failed to copy disk %q to %q: %w", s, d, err)
			}
		}()
	}

	// Wait on all the disk copies to complete before proceeding.
	go func() {
		wg.Wait()
		close(copyDiskErrs)
	}()
	var copyDiskErr error
	for err := range copyDiskErrs {
		if err != nil {
			if copyDiskErr == nil {
				copyDiskErr = err
			} else {
				copyDiskErr = fmt.Errorf("%w,%w", copyDiskErr, err)
			}
		}
	}

	return copyDiskErr
}

// isBootDiskExtended returns true if the VM requests a boot disk capacity that
// is larger than the capacity of the image's boot disk. Like the resize in
// updateVirtualDiskDeviceChanges(), it assumes the first disk is the boot disk.
func isBootDiskExtended(
	vm *vmopv1.VirtualMachine,
	disks []*vimtypes.VirtualDisk) bool {

	if len(disks) == 0 || vm.Spec.Advanced == nil {
		return false
	}

	capacity := vm.Spec.Advanced.BootDiskCapacity
	if capacity == nil || capacity.IsZero() {
		return false
	}

	imageCapacity := disks[0].CapacityInBytes
	if imageCapacity == 0 {
		imageCapacity = disks[0].CapacityInKB * 1024
	}

	return capacity.Value() > imageCapacity
}

// fastDeployCreateDirectory creates the VM directory and, if one exists and
// deleting it is safe, deletes it and creates it again.
func fastDeployCreateDirectory(
	ctx context.Context,
	logger logr.Logger,
	datacenter *object.Datacenter,
	ds *object.Datastore,
	fm *object.FileManager,
	nm *object.DatastoreNamespaceManager,
	dsRef DatastoreRef,
	vmDir object.DatastorePath,
	vmCreated bool) (string, string, error) {

	vmDirPath, vmDirUUIDPath, err := fastDeployMakeDirectory(
		ctx, datacenter, ds, fm, nm, dsRef, vmDir)
	if err == nil {
		return vmDirPath, vmDirUUIDPath, nil
	}
	if !fault.Is(err, &vimtypes.FileAlreadyExists{}) {
		return "", "", fmt.Errorf(
			"failed to create vm dir %q: %w", vmDir.String(), err)
	}

	logger.Info("Found existing VM directory", "vmDir", vmDir.String())

	if vmCreated {
		return "", "", fmt.Errorf(
			"failed to reclaim existing vm dir %q: "+
				"the directory is kept "+
				"because the vm was created before "+
				"and the directory may hold its data; "+
				"a vSphere administrator must check the directory's files "+
				"before the vm can be created", vmDir.String())
	}

	staleDirPath, staleDirUUIDPath, err := fastDeployStaleDirectoryPaths(
		ctx, datacenter, ds, nm, dsRef, vmDir)
	if err != nil {
		return "", "", fmt.Errorf(
			"failed to reclaim existing vm dir %q: %w", vmDir.String(), err)
	}

	logger.Info("Deleting stale VM directory",
		"vmDirPath", staleDirPath, "vmDirUUIDPath", staleDirUUIDPath)
	deleteErr := fastDeployDeleteDirectory(
		ctx, datacenter, fm, nm, staleDirPath, staleDirUUIDPath)

	// A delete can report success while the directory stays, or an error
	// after it is gone, so the second create decides.
	vmDirPath, vmDirUUIDPath, err = fastDeployMakeDirectory(
		ctx, datacenter, ds, fm, nm, dsRef, vmDir)
	if err != nil {
		if deleteErr != nil {
			err = fmt.Errorf("%w,%w", err, deleteErr)
		}
		return "", "", fmt.Errorf(
			"failed to create vm dir %q again: %w", vmDir.String(), err)
	}

	if deleteErr != nil {
		logger.Info("Created VM directory, "+
			"although deleting the stale one reported an error",
			"vmDir", vmDir.String(), "error", deleteErr.Error())
	}

	return vmDirPath, vmDirUUIDPath, nil
}

// fastDeployMakeDirectory creates the VM directory, failing with
// FileAlreadyExists if it exists, and returns its path and, on a datastore
// without top-level directories, its UUID path.
func fastDeployMakeDirectory(
	ctx context.Context,
	datacenter *object.Datacenter,
	ds *object.Datastore,
	fm *object.FileManager,
	nm *object.DatastoreNamespaceManager,
	dsRef DatastoreRef,
	vmDir object.DatastorePath) (string, string, error) {

	if dsRef.TopLevelDirectoryCreateSupported {
		//
		// The datastore supports TLD creation, so just use file manager.
		// Without createParentDirectories, vCenter fails with
		// FileAlreadyExists for an existing directory; with it, it does not.
		//
		if err := fm.MakeDirectory(
			ctx,
			vmDir.String(),
			datacenter,
			false); err != nil {

			return "", "", fmt.Errorf("failed to make directory: %w", err)
		}

		return vmDir.String(), "", nil
	}

	//
	// The datastore does NOT support TLD creation, so use the datastore
	// namespace manager to create the new directory.
	//
	vmDirUUIDPath, err := nm.CreateDirectory(ctx, ds, vmDir.Path, "")
	if err != nil {
		return "", "", fmt.Errorf("failed to create namespace: %w", err)
	}

	// The vmDirUUIDPath value will look something like the following:
	//
	//     /vmfs/volumes/vsan:a5982d36bd6d11f0-9fd50050569d3d0d/dfc05687-5880-431c-9924-a3a34837443e
	//
	// The VM directory path uses the name of the newly created directory. If
	// the original path was:
	//
	//     [vsanDatastore-1] bdefaf58-234d-49c0-a152-55a592f37e34
	//
	// Then using the above example, the new path would be:
	//
	//     [vsanDatastore-1] dfc05687-5880-431c-9924-a3a34837443e
	//
	// The original path also exists, but as a symlink to the real one.
	vmDirPath := fastDeployUUIDDirPath(vmDir.Datastore, vmDirUUIDPath)

	return vmDirPath, vmDirUUIDPath, nil
}

// fastDeployUUIDDirPath returns the datastore path of the directory with the
// given UUID path.
func fastDeployUUIDDirPath(datastore, uuidPath string) string {
	p := object.DatastorePath{
		Datastore: datastore,
		Path:      path.Base(uuidPath),
	}
	return p.String()
}

// fastDeployStaleDirectoryPaths returns the paths to delete of a stale VM
// directory, or an error that says why the directory is kept.
func fastDeployStaleDirectoryPaths(
	ctx context.Context,
	datacenter *object.Datacenter,
	ds *object.Datastore,
	nm *object.DatastoreNamespaceManager,
	dsRef DatastoreRef,
	vmDir object.DatastorePath) (string, string, error) {

	var (
		vmDirPath     string
		vmDirUUIDPath string
	)

	if dsRef.TopLevelDirectoryCreateSupported {
		vmDirPath = vmDir.String()
	} else {
		uuidPath, err := fastDeployNamespaceUUIDPath(
			ctx, datacenter, nm, dsRef.URL, vmDir.Path)
		if err != nil {
			return "", "", err
		}

		vmDirPath = fastDeployUUIDDirPath(vmDir.Datastore, uuidPath)
		vmDirUUIDPath = uuidPath
	}

	vmxPath, err := fastDeployFindVMX(ctx, ds, vmDirPath)
	switch {
	case err != nil:
		return "", "", fmt.Errorf(
			"failed to check for a vm configuration file in %q: %w",
			vmDirPath, err)
	case vmxPath != "":
		return "", "", fmt.Errorf(
			"the directory is kept "+
				"because it has vm configuration file %q of a vm "+
				"that may not be in vCenter's inventory; "+
				"a vSphere administrator must check the directory's files "+
				"before the vm can be created", vmxPath)
	}

	return vmDirPath, vmDirUUIDPath, nil
}

// fastDeployNamespaceUUIDPath returns the UUID path of the namespace with the
// given name on a datastore that does not support top-level directories.
func fastDeployNamespaceUUIDPath(
	ctx context.Context,
	datacenter *object.Datacenter,
	nm *object.DatastoreNamespaceManager,
	datastoreURL string,
	name string) (string, error) {

	dsURL, err := url.Parse(datastoreURL)
	if err != nil {
		return "", fmt.Errorf(
			"failed to parse datastore URL %q: %w", datastoreURL, err)
	}
	dsPath := path.Clean(dsURL.Path)

	// The namespace path is the datastore URL's path joined with the name,
	// ex.
	//
	//     /vmfs/volumes/vsan:a5982d36bd6d11f0-9fd50050569d3d0d/bdefaf58-234d-49c0-a152-55a592f37e34
	namespacePath := path.Join(dsPath, name)
	uuidPath, err := nm.ConvertNamespacePathToUuidPath(
		ctx, datacenter, namespacePath)
	if err != nil {
		return "", fmt.Errorf(
			"failed to get uuid path of namespace %q: %w", namespacePath, err)
	}

	// A namespace's UUID path is a directory in the datastore's root.
	uuidPath = path.Clean(uuidPath)
	if path.Dir(uuidPath) != dsPath {
		return "", fmt.Errorf(
			"invalid UUID path %q for namespace %q", uuidPath, namespacePath)
	}

	return uuidPath, nil
}

// fastDeployFindVMX returns the path of a VM configuration file in the given
// directory, or an empty string if there is none.
func fastDeployFindVMX(
	ctx context.Context,
	ds *object.Datastore,
	dirPath string) (string, error) {

	browser, err := ds.Browser(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to get datastore browser: %w", err)
	}

	searchTask, err := browser.SearchDatastore(
		ctx,
		dirPath,
		&vimtypes.HostDatastoreBrowserSearchSpec{
			MatchPattern: []string{"*.vmx", "*.vmtx"},
		})
	if err != nil {
		return "", fmt.Errorf("failed to call search datastore task: %w", err)
	}

	info, err := waitForTask(ctx, searchTask)
	if err != nil {
		return "", fmt.Errorf(
			"failed to wait for search datastore task: %w", err)
	}

	res, ok := info.Result.(vimtypes.HostDatastoreBrowserSearchResults)
	if !ok {
		return "", fmt.Errorf(
			"failed to assert search task result: %[1]T %+[1]v", info.Result)
	}
	if len(res.File) == 0 {
		return "", nil
	}

	return path.Join(dirPath, res.File[0].GetFileInfo().Path), nil
}

// fastDeployDeleteDirectory deletes the VM directory and its contents and, if
// vmDirUUIDPath is not empty, its namespace mapping.
func fastDeployDeleteDirectory(
	ctx context.Context,
	datacenter *object.Datacenter,
	fm *object.FileManager,
	nm *object.DatastoreNamespaceManager,
	vmDirPath string,
	vmDirUUIDPath string) error {

	// Delete the VM directory and its contents.
	// Always use FileManager.DeleteDatastoreFile() first as it can delete
	// non-empty directories recursively. Note that DeleteDirectory() on a
	// non-empty directory will return an error, which is why we delete the
	// directory contents first using DeleteDatastoreFile().
	deleteTask, err := fm.DeleteDatastoreFile(ctx, vmDirPath, datacenter)
	if err != nil {
		return fmt.Errorf(
			"failed to call delete api for vm dir %q: %w", vmDirPath, err)
	}

	var dirErr error
	if _, err := waitForTask(ctx, deleteTask); err != nil &&
		!fault.Is(err, &vimtypes.FileNotFound{}) {

		dirErr = fmt.Errorf("failed to delete vm dir %q: %w", vmDirPath, err)
	}

	if vmDirUUIDPath == "" {
		return dirErr
	}

	// For non-TLD datastores, also clean up the namespace mapping.
	if err := nm.DeleteDirectory(ctx, datacenter, vmDirUUIDPath); err != nil &&
		!fault.Is(err, &vimtypes.FileNotFound{}) {

		mappingErr := fmt.Errorf(
			"failed to delete vm dir namespace mapping %q: %w",
			vmDirUUIDPath, err)
		if dirErr != nil {
			return fmt.Errorf("%w,%w", mappingErr, dirErr)
		}
		return mappingErr
	}

	return dirErr
}

// waitForTask returns the info of the task once it succeeds, or an error if
// the task or the wait for it fails.
func waitForTask(
	ctx context.Context,
	t *object.Task) (*vimtypes.TaskInfo, error) {

	info, err := t.WaitForResult(ctx)
	if err != nil {
		return nil, err
	}
	if info == nil || info.State != vimtypes.TaskInfoStateSuccess {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("task did not complete: %w", err)
		}
		return nil, errors.New("task did not complete")
	}
	return info, nil
}
