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
	datacenters   map[string]*object.Datacenter
	datastores    map[string]*mo.Datastore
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
	f.datacenters, err = getDatacenters(ctx, vimClient, cache)
	if err != nil {
		return nil, err
	}
	f.datastores, err = getDatastores(ctx, vimClient, cache)
	if err != nil {
		return nil, err
	}
	return f, nil
}

// CacheAt copies the image files to a requested location and reports their
// paths and disk types. Each location has its own storage policy and directory.
func (f *Files) CacheAt(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	loc vmopv1.VirtualMachineImageCacheLocationSpec) ([]vmopv1.VirtualMachineImageCacheFileStatus, error) {

	dstDatacenter := f.datacenters[loc.DatacenterID]
	ds := f.datastores[loc.DatastoreID]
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
	obj *vmopv1.VirtualMachineImageCache) (map[string]*object.Datacenter, error) {

	objMap := map[string]*object.Datacenter{}

	// Get a set of unique datacenters used by the item's storage.
	for i := range obj.Spec.Locations {
		l := obj.Spec.Locations[i]
		if _, ok := objMap[l.DatacenterID]; !ok {
			ref := vimtypes.ManagedObjectReference{
				Type:  "Datacenter",
				Value: l.DatacenterID,
			}

			var err error
			dc := object.NewDatacenter(vimClient, ref)
			// Needed for dcPath param to NewDatastoreURL
			dc.InventoryPath, err = find.InventoryPath(ctx, vimClient, ref)
			if err != nil {
				var f *vimtypes.ManagedObjectNotFound
				if _, ok := fault.As(err, &f); ok {
					return nil, fmt.Errorf("invalid datacenter ID: %s", f.Obj.Value)
				}

				return nil, fmt.Errorf("failed to get datacenter properties: %w", err)
			}

			objMap[l.DatacenterID] = dc
		}
	}

	return objMap, nil
}

func getDatastores(
	ctx context.Context,
	vimClient *vim25.Client,
	obj *vmopv1.VirtualMachineImageCache) (map[string]*mo.Datastore, error) {

	var (
		refList []vimtypes.ManagedObjectReference
		objMap  = map[string]*mo.Datastore{}
	)

	// Get a set of unique datastores used by the item's storage.
	for i := range obj.Spec.Locations {
		l := obj.Spec.Locations[i]
		if _, ok := objMap[l.DatastoreID]; !ok {
			ref := vimtypes.ManagedObjectReference{
				Type:  "Datastore",
				Value: l.DatastoreID,
			}
			objMap[l.DatastoreID] = nil
			refList = append(refList, ref)
		}
	}

	var (
		moList []mo.Datastore
		pc     = property.DefaultCollector(vimClient)
	)

	// Populate the properties of the unique datastores.
	if err := pc.Retrieve(
		ctx,
		refList,
		[]string{"name", "info"},
		&moList); err != nil {

		var f *vimtypes.ManagedObjectNotFound
		if _, ok := fault.As(err, &f); ok {
			return nil, fmt.Errorf("invalid datastore ID: %s", f.Obj.Value)
		}

		return nil, fmt.Errorf("failed to get datastore properties: %w", err)
	}

	for i := range moList {
		objMap[moList[i].Reference().Value] = &moList[i]
	}
	for id, ds := range objMap {
		if ds == nil || ds.Info == nil {
			return nil, fmt.Errorf("missing datastore properties for %s", id)
		}
	}

	return objMap, nil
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
