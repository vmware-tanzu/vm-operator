// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package contentlibrary

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vapi/library"
	"sigs.k8s.io/yaml"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	"github.com/vmware-tanzu/vm-operator/pkg/util/blobtemplate"
	clsutil "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/library"
)

// ConfigMapContentVersionKey identifies the version of the cached hardware.
const ConfigMapContentVersionKey = "contentVersion"

// configMapItemTypeKey marks a ConfigMap whose YAML null envelope belongs to a
// confirmed ISO item, to tell it from the null that older controllers wrote
// for any non-OVF item.
const configMapItemTypeKey = "itemType"

// CacheItemType is the kind of library item being cached.
type CacheItemType string

const (
	// CacheItemTypeOVF is an OVF library item.
	CacheItemTypeOVF CacheItemType = library.ItemTypeOVF

	// CacheItemTypeISO is an ISO library item.
	CacheItemTypeISO CacheItemType = library.ItemTypeISO

	// CacheItemTypeBlob is an opaque, non-OVF library item.
	CacheItemTypeBlob CacheItemType = ItemTypeBlob
)

// CacheItem holds the library state used by one image cache reconciliation.
type CacheItem struct {
	// Type is the resolved kind of the library item.
	Type CacheItemType

	// HardwareCached indicates that the hardware ConfigMap can be reused
	// for this item type and the requested provider version.
	HardwareCached bool

	// LookupErr records a failed item lookup or version check so file
	// reconciliation can retry without invalidating cached hardware.
	LookupErr error

	provider  Provider
	item      *library.Item
	blobFiles []string
}

// ResolveCacheItem resolves the requested version once for hardware and file
// reconciliation. A metadata-only cache hit needs no library access.
func ResolveCacheItem(
	ctx context.Context,
	p Provider,
	obj *vmopv1.VirtualMachineImageCache,
	data map[string]string) (*CacheItem, error) {

	cached := cachedHardwareType(obj, data)
	kind := cached

	var (
		item      *library.Item
		lookupErr error
	)
	if cached == "" || len(obj.Spec.Locations) > 0 {
		item, lookupErr = getCacheItem(ctx, p, obj.Spec.ProviderID, obj.Spec.ProviderVersion)
		if lookupErr == nil {
			kind = CacheItemType(strings.ToLower(item.Type))
		} else if cached == "" {
			return nil, lookupErr
		}
	}

	switch kind {
	case CacheItemTypeBlob:
		if !pkgcfg.FromContext(ctx).Features.PodVMV2 {
			return nil, pkgerr.NoRequeueError{Message: "blob image caching requires PodVM v2"}
		}
	case CacheItemTypeOVF, CacheItemTypeISO:
	default:
		return nil, pkgerr.NoRequeueErrorf("unsupported library item type %q for %s", kind, obj.Spec.ProviderID)
	}
	return &CacheItem{
		Type:           kind,
		HardwareCached: kind == cached,
		LookupErr:      lookupErr,
		provider:       p,
		item:           item,
	}, nil
}

// cachedHardwareType returns the item type whose hardware the ConfigMap and
// status already hold for the requested version, or an empty type. A status
// entry alone cannot prove a cache hit, because older controllers wrote YAML
// null into the OVF ConfigMap for non-OVF items.
func cachedHardwareType(obj *vmopv1.VirtualMachineImageCache, data map[string]string) CacheItemType {
	version := obj.Spec.ProviderVersion
	if data[ConfigMapContentVersionKey] != version {
		return ""
	}
	value := strings.TrimSpace(data[ConfigMapValueKey])
	if value == "" {
		return ""
	}
	if b := obj.Status.Blob; b != nil && b.ProviderVersion == version && b.ConfigMapName == obj.Name {
		if _, err := blobtemplate.Parse(value); err == nil {
			return CacheItemTypeBlob
		}
		return ""
	}
	if o := obj.Status.OVF; o != nil && o.ProviderVersion == version && o.ConfigMapName == obj.Name {
		if value == "null" {
			if data[configMapItemTypeKey] == string(CacheItemTypeISO) {
				return CacheItemTypeISO
			}
			return ""
		}
		return CacheItemTypeOVF
	}
	return ""
}

func getCacheItem(ctx context.Context, p Provider, id, version string) (*library.Item, error) {
	item, err := p.GetLibraryItemID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get library item: %s: %w", id, err)
	}
	if item == nil {
		return nil, fmt.Errorf("failed to get library item: %s not found", id)
	}
	if item.ContentVersion != version {
		return nil, fmt.Errorf("%w: library item %s has content version %q, expected %q",
			ErrContentVersionMismatch, id, item.ContentVersion, version)
	}
	return item, nil
}

// WriteHardware populates ConfigMap data for a cache miss after validating the download.
func (c *CacheItem) WriteHardware(ctx context.Context, data map[string]string) error {
	value, err := c.Hardware(ctx)
	if err != nil {
		return err
	}
	data[ConfigMapContentVersionKey] = c.item.ContentVersion
	data[ConfigMapValueKey] = value
	// Only confirmed ISOs can reuse a null envelope. Keep the full ConfigMap
	// size budget available for blob metadata and its version.
	if c.Type == CacheItemTypeISO {
		data[configMapItemTypeKey] = string(CacheItemTypeISO)
	} else {
		delete(data, configMapItemTypeKey)
	}
	return nil
}

// Hardware downloads the OVF envelope or validated blob metadata for a cache miss.
func (c *CacheItem) Hardware(ctx context.Context) (string, error) {
	if c.LookupErr != nil {
		return "", c.LookupErr
	}

	if c.Type == CacheItemTypeBlob {
		return c.blobHardware(ctx)
	}

	// An ISO backs the CD-ROM directly. Preserve the existing YAML null
	// envelope only after the library has confirmed the item is an ISO.
	if c.Type == CacheItemTypeISO {
		return "null\n", nil
	}

	env, err := c.provider.RetrieveOvfEnvelopeFromLibraryItem(ctx, c.item)
	if err != nil {
		return "", fmt.Errorf("failed to retrieve ovf envelope for %s: %w", c.item.ID, err)
	}
	data, err := yaml.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("failed to marshal ovf envelope for %s: %w", c.item.ID, err)
	}
	return string(data), nil
}

func (c *CacheItem) blobHardware(ctx context.Context) (string, error) {
	data, err := c.provider.RetrieveBlobMetadataFromLibraryItem(ctx, c.item)
	if err != nil {
		return "", fmt.Errorf("failed to retrieve blob metadata for %s: %w", c.item.ID, err)
	}
	// Both values count toward the ConfigMap size limit.
	if len(data)+len(c.item.ContentVersion) > maxBlobMetadataSize {
		return "", pkgerr.NoRequeueErrorf("metadata.json and content version for %s exceed the ConfigMap size limit", c.item.ID)
	}
	md, err := blobtemplate.Parse(data)
	if err != nil {
		return "", pkgerr.NoRequeueError{Message: err.Error()}
	}
	if err := c.listBlobFiles(ctx); err != nil {
		return "", err
	}
	// File listings are by ID. Check the version again before publishing.
	if _, err := getCacheItem(ctx, c.provider, c.item.ID, c.item.ContentVersion); err != nil {
		return "", err
	}
	if err := md.ValidateItemFiles(c.blobFiles); err != nil {
		return "", pkgerr.NoRequeueError{Message: err.Error()}
	}
	return data, nil
}

func (c *CacheItem) listBlobFiles(ctx context.Context) error {
	if c.blobFiles == nil {
		// The provider error already names the item.
		files, err := c.provider.ListLibraryItemFileNames(ctx, c.item.ID)
		if err != nil {
			return err
		}
		c.blobFiles = files
	}
	return nil
}

// Sync ensures that the subscribed item's files are available locally.
func (c *CacheItem) Sync(ctx context.Context) error {
	if c.LookupErr != nil {
		return c.LookupErr
	}
	if c.item.Cached {
		return nil
	}
	if err := c.provider.SyncLibraryItem(ctx, c.item, true); err != nil {
		return fmt.Errorf("failed to sync library item %s: %w", c.item.ID, err)
	}
	return nil
}

// SourceFiles resolves the datastore paths to copy to each requested location.
func (c *CacheItem) SourceFiles(ctx context.Context, dc *object.Datacenter) ([]clsutil.SourceFile, error) {
	if c.LookupErr != nil {
		return nil, c.LookupErr
	}
	storage, err := c.provider.ListLibraryItemStorage(ctx, c.item.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to list library item storage for %s: %w", c.item.ID, err)
	}
	if err := c.provider.ResolveLibraryItemStorage(ctx, dc, storage); err != nil {
		return nil, fmt.Errorf("failed to resolve library item storage for %s: %w", c.item.ID, err)
	}

	if c.Type == CacheItemTypeBlob {
		if err := c.validateBlobStorage(ctx, storage); err != nil {
			return nil, err
		}
	}

	// Storage and file listings are scoped to the item ID. Verify the
	// version after both listings before copying into a versioned directory.
	if c.Type == CacheItemTypeBlob || c.Type == CacheItemTypeOVF {
		if _, err := getCacheItem(ctx, c.provider, c.item.ID, c.item.ContentVersion); err != nil {
			c.LookupErr = err
			return nil, err
		}
	}

	var files []clsutil.SourceFile
	for _, file := range storage {
		for _, uri := range file.StorageURIs {
			ext := strings.ToLower(path.Ext(uri))
			if c.Type != CacheItemTypeBlob && ext != ".vmdk" && ext != ".nvram" {
				continue
			}
			files = append(files, clsutil.SourceFile{
				OriginalName: file.Name,
				Path:         uri,
				Opaque:       c.Type == CacheItemTypeBlob,
			})
		}
	}
	return files, nil
}

// validateBlobStorage checks that storage exists for every file of a blob
// item. A subscribed library may expose only part of the item while syncing,
// so the logical file list is checked before any datastore copy starts.
func (c *CacheItem) validateBlobStorage(ctx context.Context, storage []library.Storage) error {
	if err := c.listBlobFiles(ctx); err != nil {
		return err
	}

	available := make(map[string]bool, len(storage))
	for _, file := range storage {
		for _, uri := range file.StorageURIs {
			var dsPath object.DatastorePath
			if !dsPath.FromString(uri) || dsPath.Datastore == "" || dsPath.Path == "" {
				return fmt.Errorf("invalid storage path for file %q of library item %s", file.Name, c.item.ID)
			}
			available[file.Name] = true
		}
	}
	if !available[BlobMetadataFileName] {
		return fmt.Errorf("no storage for %s of library item %s", BlobMetadataFileName, c.item.ID)
	}
	for _, name := range c.blobFiles {
		if !available[name] {
			return fmt.Errorf("no storage for file %q of library item %s", name, c.item.ID)
		}
	}
	return nil
}
