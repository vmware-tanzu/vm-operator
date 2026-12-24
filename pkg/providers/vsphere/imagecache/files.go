// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package imagecache resolves and caches files from VMs and content library items.
package imagecache

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/vmware/govmomi/fault"
	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/contentlibrary"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	vsclient "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/client"
	clsutil "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/library"
)

// Files holds the source files and destination inventory shared by
// all locations during one VirtualMachineImageCache reconciliation.
type Files struct {
	cache         *vmopv1.VirtualMachineImageCache
	copyClient    clsutil.CacheStorageURIsClient
	srcDatacenter *object.Datacenter
	sources       []clsutil.SourceFile
	datacenters   map[string]inventoryResult[object.Datacenter]
	datastores    map[string]inventoryResult[mo.Datastore]
}

// Locations that share an inventory object also share its lookup result.
type inventoryResult[T any] struct {
	value *T
	err   error
}

// ResolveFiles resolves the source files and all requested targets
// before any copies begin. A nil library item denotes a VM-backed image.
func ResolveFiles(
	ctx context.Context,
	vc *vsclient.Client,
	cache *vmopv1.VirtualMachineImageCache,
	item *contentlibrary.CacheItem,
	copyClient clsutil.CacheStorageURIsClient) (*Files, error) {

	vimClient := vc.VimClient()
	if copyClient == nil {
		copyClient = newCacheStorageURIsClient(vimClient)
	}
	f := &Files{
		cache:         cache,
		copyClient:    copyClient,
		srcDatacenter: vc.Datacenter(),
	}
	var err error
	if item == nil {
		f.sources, err = getSourceFilePathsForVM(ctx, vimClient, cache.Spec.ProviderID)
	} else {
		f.sources, err = item.SourceFiles(ctx, f.srcDatacenter)
	}
	if err != nil {
		return nil, err
	}
	f.datacenters = getDatacenters(ctx, vimClient, cache)
	f.datastores, err = getDatastores(ctx, vimClient, cache)
	if err != nil {
		return nil, err
	}
	return f, nil
}

// CacheAt copies the image files to a requested location and reports their
// paths and disk types. Each location has its own storage policy and directory.
// It returns a NoRequeueError if the datacenter or datastore does not exist.
// Managed object IDs are not reused, so only a spec change can fix the location.
func (f *Files) CacheAt(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	loc vmopv1.VirtualMachineImageCacheLocationSpec) ([]vmopv1.VirtualMachineImageCacheFileStatus, error) {

	datacenter := f.datacenters[loc.DatacenterID]
	if datacenter.err != nil {
		return nil, datacenter.err
	}
	if datacenter.value == nil {
		return nil, pkgerr.NoRequeueErrorf("invalid datacenter ID: %s", loc.DatacenterID)
	}
	datastore := f.datastores[loc.DatastoreID]
	if datastore.err != nil {
		return nil, datastore.err
	}
	if datastore.value == nil {
		return nil, pkgerr.NoRequeueErrorf("invalid datastore ID: %s", loc.DatastoreID)
	}
	dstDatacenter, ds := datacenter.value, datastore.value
	encrypted, err := kubeutil.IsEncryptedStorageProfile(ctx, k8sClient, loc.ProfileID)
	if err != nil {
		return nil, fmt.Errorf("failed to check encryption for profile %s: %w", loc.ProfileID, err)
	}
	dir := clsutil.GetCacheDirectory(ds.Name, f.cache.Name, loc.ProfileID, f.cache.Spec.ProviderVersion)
	format := pkgutil.GetPreferredDiskFormat(ds.Info.GetDatastoreInfo().SupportedVDiskFormats...)
	srcFiles := slices.Clone(f.sources)
	for i := range srcFiles {
		srcFiles[i].DstDir = dir
		srcFiles[i].DstProfileID = loc.ProfileID
		srcFiles[i].DstDiskFormat = format
		srcFiles[i].IsDstProfileEncrypted = encrypted
	}

	logger := pkglog.FromContextOrDefault(ctx)
	logger.V(4).Info("Caching files",
		"dstDatacenter", dstDatacenter.Reference().Value,
		"srcDatacenter", f.srcDatacenter.Reference().Value,
		"srcFiles", srcFiles)

	cachedFiles, err := clsutil.CacheStorageURIs(
		ctx,
		f.copyClient,
		dstDatacenter,
		f.srcDatacenter,
		srcFiles...)
	if err != nil {
		return nil, fmt.Errorf("failed to cache storage items: %w", err)
	}

	statuses := make([]vmopv1.VirtualMachineImageCacheFileStatus, len(cachedFiles))
	for i, file := range cachedFiles {
		s := &statuses[i]
		s.Name = file.OriginalName
		s.ID = file.Path
		switch {
		case file.Path == "":
			s.ID = file.VDiskID
			s.Type = vmopv1.VirtualMachineImageCacheFileTypeDisk
			s.DiskType = vmopv1.VolumeTypeManaged
		case srcFiles[i].IsDisk():
			s.Type = vmopv1.VirtualMachineImageCacheFileTypeDisk
			s.DiskType = vmopv1.VolumeTypeClassic
		default:
			s.Type = vmopv1.VirtualMachineImageCacheFileTypeOther
		}
	}
	return statuses, nil
}

func getSourceFilePathsForVM(
	ctx context.Context,
	c *vim25.Client,
	itemID string) ([]clsutil.SourceFile, error) {

	vm := object.NewVirtualMachine(c, vimtypes.ManagedObjectReference{
		Type:  string(vimtypes.ManagedObjectTypeVirtualMachine),
		Value: itemID,
	})

	var moVM mo.VirtualMachine
	if err := vm.Properties(
		ctx,
		vm.Reference(),
		[]string{"config.hardware.device", "layoutEx"},
		&moVM); err != nil {

		return nil, fmt.Errorf(
			"failed to get props for vm while getting source file paths: %w",
			err)
	}

	if moVM.Config == nil {
		return nil, fmt.Errorf("failed to get vm property %q", "config")
	}
	if moVM.LayoutEx == nil {
		return nil, fmt.Errorf("failed to get vm property %q", "layoutEx")
	}

	var srcFiles []clsutil.SourceFile

	// Get the cacheable disks.
	for _, bd := range moVM.Config.Hardware.Device {
		if disk, ok := bd.(*vimtypes.VirtualDisk); ok {
			var sf clsutil.SourceFile

			if disk.VDiskId != nil {
				sf.VDiskID = disk.VDiskId.Id
			}

			if bfb, ok := disk.Backing.(vimtypes.BaseVirtualDeviceFileBackingInfo); ok {
				fb := bfb.GetVirtualDeviceFileBackingInfo()
				sf.Path = fb.FileName
				sf.OriginalName = fb.FileName
			}

			if sf.Path != "" {
				srcFiles = append(srcFiles, sf)
			}
		}
	}

	// Get the NVRAM file.
	for i := range moVM.LayoutEx.File {
		f := moVM.LayoutEx.File[i]
		if strings.EqualFold(path.Ext(f.Name), ".nvram") {
			srcFiles = append(srcFiles, clsutil.SourceFile{
				Path:         f.Name,
				OriginalName: f.Name,
			})
		}
	}

	return srcFiles, nil
}

func getDatacenters(
	ctx context.Context,
	vimClient *vim25.Client,
	obj *vmopv1.VirtualMachineImageCache) map[string]inventoryResult[object.Datacenter] {

	results := make(map[string]inventoryResult[object.Datacenter])
	for _, loc := range obj.Spec.Locations {
		id := loc.DatacenterID
		if _, ok := results[id]; ok {
			continue
		}

		ref := vimtypes.ManagedObjectReference{Type: "Datacenter", Value: id}
		dc := object.NewDatacenter(vimClient, ref)
		// NewDatastoreURL needs the inventory path for its dcPath parameter.
		var err error
		dc.InventoryPath, err = find.InventoryPath(ctx, vimClient, ref)
		if err != nil {
			if fault.Is(err, &vimtypes.ManagedObjectNotFound{}) {
				err = pkgerr.NoRequeueErrorf("invalid datacenter ID: %s", id)
			} else {
				err = fmt.Errorf("failed to get datacenter properties for %s: %w", id, err)
			}
		}
		results[id] = inventoryResult[object.Datacenter]{value: dc, err: err}
	}
	return results
}

func getDatastores(
	ctx context.Context,
	vimClient *vim25.Client,
	obj *vmopv1.VirtualMachineImageCache) (map[string]inventoryResult[mo.Datastore], error) {

	results := make(map[string]inventoryResult[mo.Datastore])
	var objects []vimtypes.ObjectSpec
	for _, loc := range obj.Spec.Locations {
		id := loc.DatastoreID
		if _, ok := results[id]; ok {
			continue
		}
		results[id] = inventoryResult[mo.Datastore]{}
		objects = append(objects, vimtypes.ObjectSpec{
			Obj: vimtypes.ManagedObjectReference{Type: "Datastore", Value: id},
		})
	}

	// Omit deleted datastores from the response instead of failing the batch.
	// CacheAt reports missing results only for locations that use them.
	pc := property.DefaultCollector(vimClient)
	res, err := pc.RetrieveProperties(ctx, vimtypes.RetrieveProperties{
		SpecSet: []vimtypes.PropertyFilterSpec{{
			PropSet: []vimtypes.PropertySpec{{
				Type:    "Datastore",
				PathSet: []string{"name", "info"},
			}},
			ObjectSet:                     objects,
			ReportMissingObjectsInResults: new(true),
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get datastore properties: %w", err)
	}

	for _, content := range res.Returnval {
		id := content.Obj.Value
		var ds mo.Datastore
		err := mo.LoadObjectContent([]vimtypes.ObjectContent{content}, &ds)
		if err != nil {
			err = fmt.Errorf("failed to get datastore properties for %s: %w", id, err)
		} else if ds.Name == "" || ds.Info == nil {
			err = fmt.Errorf("missing datastore properties for %s", id)
		}
		results[id] = inventoryResult[mo.Datastore]{value: &ds, err: err}
	}
	return results, nil
}

func newCacheStorageURIsClient(c *vim25.Client) clsutil.CacheStorageURIsClient {
	return &cacheStorageURIsClient{
		FileManager:        object.NewFileManager(c),
		VirtualDiskManager: object.NewVirtualDiskManager(c),
	}
}

type cacheStorageURIsClient struct {
	*object.FileManager
	*object.VirtualDiskManager
}

func (c *cacheStorageURIsClient) DatastoreFileExists(
	ctx context.Context,
	name string,
	datacenter *object.Datacenter) error {

	vc := c.FileManager.Client()

	return pkgutil.DatastoreFileExists(ctx, vc, name, datacenter)
}

func (c *cacheStorageURIsClient) WaitForTask(
	ctx context.Context, task *object.Task) error {

	// Concurrent reconciles must use independent property collectors.
	return task.Wait(ctx)
}
