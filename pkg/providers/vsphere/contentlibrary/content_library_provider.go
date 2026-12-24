// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package contentlibrary

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/ovf"
	"github.com/vmware/govmomi/vapi/library"
	"github.com/vmware/govmomi/vapi/library/finder"
	"github.com/vmware/govmomi/vapi/rest"
	"github.com/vmware/govmomi/vim25/soap"
	apierrorsutil "k8s.io/apimachinery/pkg/util/errors"
	"k8s.io/apimachinery/pkg/util/wait"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/util"
)

// ErrContentVersionMismatch indicates that a library lookup or download
// session returned a different item version than requested.
var ErrContentVersionMismatch = errors.New("library item content version mismatch")

type Provider interface {
	GetLibraryItems(ctx context.Context, clUUID string) ([]library.Item, error)
	GetLibraryItem(ctx context.Context, libraryUUID, itemName string,
		notFoundReturnErr bool) (*library.Item, error)
	GetLibraryItemID(ctx context.Context, itemUUID string) (*library.Item, error)
	ListLibraryItems(ctx context.Context, libraryUUID string) ([]string, error)
	UpdateLibraryItem(ctx context.Context, itemID, newName string, newDescription *string) error
	RetrieveOvfEnvelopeFromLibraryItem(ctx context.Context, item *library.Item) (*ovf.Envelope, error)
	RetrieveOvfEnvelopeByLibraryItemID(ctx context.Context, itemID string) (*ovf.Envelope, error)
	RetrieveBlobMetadataFromLibraryItem(ctx context.Context, item *library.Item) (string, error)
	SyncLibraryItem(ctx context.Context, item *library.Item, force bool) error
	ListLibraryItemFileNames(ctx context.Context, itemID string) ([]string, error)
	ListLibraryItemStorage(ctx context.Context, itemID string) ([]library.Storage, error)
	ResolveLibraryItemStorage(ctx context.Context, datacenter *object.Datacenter, storage []library.Storage) error

	// TODO: Testing only. Remove these from this file.
	CreateLibraryItem(ctx context.Context, libraryItem library.Item, path string) error
}

type provider struct {
	libMgr        *library.Manager
	retryInterval time.Duration
}

const (
	DefaultContentLibAPIWaitSecs = 5

	// ItemTypeBlob is the content library item type for opaque, non-OVF items.
	ItemTypeBlob = "blob"

	// BlobMetadataFileName is the name of the file in a blob-type library item
	// that describes the item's other files.
	BlobMetadataFileName = "metadata.json"

	// ConfigMapValueKey is the key of the ConfigMap entry that holds the
	// cached OVF envelope or blob metadata of a VirtualMachineImageCache.
	ConfigMapValueKey = "value"

	// maxBlobMetadataSize is the maximum combined size in bytes of a
	// metadata.json file and its content version. Both are stored in a
	// ConfigMap, which is limited to 1 MiB in total for all keys and values, so
	// 1 KiB is reserved for the key names.
	maxBlobMetadataSize = 1024*1024 - 1024
)

func IsSupportedDeployType(t string) bool {
	switch t {
	case library.ItemTypeVMTX, library.ItemTypeOVF:
		// Keep in sync with what cloneVMFromContentLibrary() handles.
		return true
	default:
		return false
	}
}

func NewProvider(ctx context.Context, restClient *rest.Client) Provider {
	var waitSeconds int
	if w := pkgcfg.FromContext(ctx).ContentAPIWait; w > 0 {
		waitSeconds = int(w.Seconds())
	} else {
		waitSeconds = DefaultContentLibAPIWaitSecs
	}

	return NewProviderWithWaitSec(restClient, waitSeconds)
}

func NewProviderWithWaitSec(restClient *rest.Client, waitSeconds int) Provider {
	return &provider{
		libMgr:        library.NewManager(restClient),
		retryInterval: time.Duration(waitSeconds) * time.Second,
	}
}

func (cs *provider) ListLibraryItems(ctx context.Context, libraryUUID string) ([]string, error) {
	logger := pkglog.FromContextOrDefault(ctx).WithValues("libraryUUID", libraryUUID)
	itemList, err := cs.libMgr.ListLibraryItems(ctx, libraryUUID)
	if err != nil {
		if util.IsNotFoundError(err) {
			logger.Error(err, "cannot list items from content library that does not exist")
			return nil, nil
		}
		return nil, err
	}
	return itemList, err
}

func (cs *provider) GetLibraryItems(ctx context.Context, libraryUUID string) ([]library.Item, error) {
	logger := pkglog.FromContextOrDefault(ctx).WithValues("libraryUUID", libraryUUID)
	itemList, err := cs.libMgr.ListLibraryItems(ctx, libraryUUID)
	if err != nil {
		if util.IsNotFoundError(err) {
			logger.Error(err, "cannot list items from content library that does not exist")
			return nil, nil
		}
		return nil, err
	}

	// best effort to get content library items.
	resErrs := make([]error, 0)
	items := make([]library.Item, 0)
	for _, itemID := range itemList {
		item, err := cs.libMgr.GetLibraryItem(ctx, itemID)
		if err != nil {
			resErrs = append(resErrs, err)
			logger.Error(err, "get library item failed", "itemID", itemID)
			continue
		}
		items = append(items, *item)
	}

	return items, apierrorsutil.NewAggregate(resErrs)
}

func (cs *provider) GetLibraryItem(ctx context.Context, libraryUUID, itemName string,
	notFoundReturnErr bool) (*library.Item, error) {
	itemIDs, err := cs.libMgr.FindLibraryItems(ctx, library.FindItem{LibraryID: libraryUUID, Name: itemName})
	if err != nil {
		return nil, fmt.Errorf("failed to find image: %s: %w", itemName, err)
	}

	if len(itemIDs) == 0 {
		if notFoundReturnErr {
			return nil, fmt.Errorf("no library item named: %s", itemName)
		}
		return nil, nil
	}
	if len(itemIDs) != 1 {
		return nil, fmt.Errorf("multiple library items named: %s", itemName)
	}

	item, err := cs.libMgr.GetLibraryItem(ctx, itemIDs[0])
	if err != nil {
		return nil, fmt.Errorf("failed to get library item: %s: %w", itemName, err)
	}

	return item, nil
}

func (cs *provider) GetLibraryItemID(ctx context.Context, itemUUID string) (*library.Item, error) {
	item, err := cs.libMgr.GetLibraryItem(ctx, itemUUID)
	if err != nil {
		return nil, fmt.Errorf("failed to find image: %s: %w", itemUUID, err)
	}

	return item, nil
}

// RetrieveOvfEnvelopeByLibraryItemID retrieves the OVF Envelope by the given library item ID.
func (cs *provider) RetrieveOvfEnvelopeByLibraryItemID(ctx context.Context, itemID string) (*ovf.Envelope, error) {
	libItem, err := cs.libMgr.GetLibraryItem(ctx, itemID)
	if err != nil {
		return nil, err
	}

	if libItem == nil || libItem.Type != library.ItemTypeOVF {
		pkglog.FromContextOrDefault(ctx).Error(nil, "empty or non OVF library item type, skipping", "itemID", itemID)
		// No need to return the error here to avoid unnecessary reconciliation.
		return nil, nil
	}

	return cs.RetrieveOvfEnvelopeFromLibraryItem(ctx, libItem)
}

func readerFromURL(ctx context.Context, c *rest.Client, u *url.URL) (io.ReadCloser, error) {
	p := soap.DefaultDownload
	readerStream, _, err := c.Download(ctx, u, &p)
	if err != nil {
		// Log message used by VMC LINT. Refer to before making changes
		logger := pkglog.FromContextOrDefault(ctx)
		if pkgcfg.FromContext(ctx).LogSensitiveData {
			logger.Error(err, "Error occurred when downloading file", "url", u)
			return nil, err
		}

		// The download URL and the error text derived from it identify the
		// download session, so neither the log nor the returned error, which
		// the caller logs, may carry them. Keep only the host and the
		// underlying error.
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = fmt.Errorf("download from host %s: %w", u.Host, urlErr.Err)
		}
		logger.Error(err, "Error occurred when downloading file", "host", u.Host)
		return nil, err
	}

	return readerStream, nil
}

// RetrieveOvfEnvelopeFromLibraryItem downloads the supported file from content library.
// parses the downloaded ovf and returns the OVF Envelope descriptor for consumption.
func (cs *provider) RetrieveOvfEnvelopeFromLibraryItem(ctx context.Context, item *library.Item) (*ovf.Envelope, error) {
	var envelope *ovf.Envelope
	if err := cs.downloadLibraryItemFile(ctx, item, "", func(ctx context.Context, r io.Reader) error {
		// OVF file is validated during upload, err here can be internet error.
		var err error
		if envelope, err = ovf.Unmarshal(r); err != nil {
			pkglog.FromContextOrDefault(ctx).Error(err, "error parsing the OVF envelope")
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return envelope, nil
}

// RetrieveBlobMetadataFromLibraryItem downloads metadata.json from a resolved blob item.
func (cs *provider) RetrieveBlobMetadataFromLibraryItem(
	ctx context.Context,
	item *library.Item) (string, error) {

	if !strings.EqualFold(item.Type, ItemTypeBlob) {
		return "", fmt.Errorf("library item %s is not a blob", item.ID)
	}

	var data []byte
	err := cs.downloadLibraryItemFile(ctx, item, BlobMetadataFileName, func(_ context.Context, r io.Reader) error {
		var err error
		data, err = io.ReadAll(io.LimitReader(r, maxBlobMetadataSize+1))
		if err != nil {
			return fmt.Errorf("failed to read %s for %s: %w", BlobMetadataFileName, item.ID, err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(data) > maxBlobMetadataSize {
		return "", pkgerr.NoRequeueErrorf("%s for %s exceeds the maximum size of %d bytes",
			BlobMetadataFileName, item.ID, maxBlobMetadataSize)
	}
	return string(data), nil
}

// downloadLibraryItemFile downloads a file of the library item and passes its
// content to fn, along with a context whose logger carries the download session
// and item values. If fileName is empty, the first file with a supported deploy
// type is downloaded, otherwise the file with the exact name is downloaded. The
// content is only valid for the duration of fn because the download session is
// deleted when this function returns.
func (cs *provider) downloadLibraryItemFile(
	ctx context.Context,
	item *library.Item,
	fileName string,
	fn func(context.Context, io.Reader) error) error {

	// Create a download session for the file referred to by item id.
	sessionID, err := cs.libMgr.CreateLibraryItemDownloadSession(ctx, library.Session{LibraryItemID: item.ID})
	if err != nil {
		return fmt.Errorf("failed to create download session for %s: %w", item.ID, err)
	}

	logger := pkglog.FromContextOrDefault(ctx).WithValues("itemID", item.ID, "itemName", item.Name)
	if pkgcfg.FromContext(ctx).LogSensitiveData {
		// The session ID identifies the download session, so it is logged
		// only when sensitive data logging is enabled.
		logger = logger.WithValues("sessionID", sessionID)
	}
	ctx = logr.NewContext(ctx, logger)
	logger.V(4).Info("download session for item created")

	defer func() {
		if err := cs.libMgr.DeleteLibraryItemDownloadSession(ctx, sessionID); err != nil {
			logger.Error(err, "Error deleting download session")
		}
	}()

	// Download the file from the library item.
	fileURL, err := cs.generateDownloadURLForLibraryItem(ctx, sessionID, item, fileName)
	if err != nil {
		return fmt.Errorf("failed to prepare download for %s: %w", item.ID, err)
	}

	downloadedFileContent, err := readerFromURL(ctx, cs.libMgr.Client, fileURL)
	if err != nil {
		logger.Error(err, "error downloading file from library item")
		return fmt.Errorf("failed to download file for %s: %w", item.ID, err)
	}

	logger.V(4).Info("downloaded library item")
	defer func() {
		_ = downloadedFileContent.Close()
	}()

	return fn(ctx, downloadedFileContent)
}

// UpdateLibraryItem updates the content library item's name and description.
func (cs *provider) UpdateLibraryItem(ctx context.Context, itemID, newName string, newDescription *string) error {
	logger := pkglog.FromContextOrDefault(ctx)
	logger.Info("Updating Library Item", "itemID", itemID,
		"newName", newName, "newDescription", newDescription)

	item, err := cs.libMgr.GetLibraryItem(ctx, itemID)
	if err != nil {
		logger.Error(err, "error getting library item")
		return err
	}

	if newName != "" {
		item.Name = newName
	}
	if newDescription != nil {
		item.Description = newDescription
	}

	return cs.libMgr.UpdateLibraryItem(ctx, item)
}

// SyncLibraryItem issues a sync call against a subscribed library item,
// fetching its latest OVF and disks.
func (cs *provider) SyncLibraryItem(
	ctx context.Context,
	item *library.Item,
	force bool) error {

	return cs.libMgr.SyncLibraryItem(ctx, item, force)
}

// Only used in testing.
func (cs *provider) CreateLibraryItem(ctx context.Context, libraryItem library.Item, path string) error {
	pkglog.FromContextOrDefault(ctx).Info("Creating Library Item", "item", libraryItem, "path", path)

	itemID, err := cs.libMgr.CreateLibraryItem(ctx, libraryItem)
	if err != nil {
		return err
	}

	sessionID, err := cs.libMgr.CreateLibraryItemUpdateSession(ctx, library.Session{LibraryItemID: itemID})
	if err != nil {
		return err
	}

	// Update Library item with library file "ovf"
	uploadFunc := func(c *rest.Client, path string) error {
		f, err := os.Open(filepath.Clean(path))
		if err != nil {
			return err
		}
		defer func() {
			_ = f.Close()
		}()

		fi, err := f.Stat()
		if err != nil {
			return err
		}

		info := library.UpdateFile{
			Name:       filepath.Base(path),
			SourceType: "PUSH",
			Size:       fi.Size(),
		}

		update, err := cs.libMgr.AddLibraryItemFile(ctx, sessionID, info)
		if err != nil {
			return err
		}

		u, err := url.Parse(update.UploadEndpoint.URI)
		if err != nil {
			return err
		}

		p := soap.DefaultUpload
		p.ContentLength = info.Size

		return c.Upload(ctx, f, u, &p)
	}

	if err = uploadFunc(cs.libMgr.Client, path); err != nil {
		return err
	}

	return cs.libMgr.CompleteLibraryItemUpdateSession(ctx, sessionID)
}

// generateDownloadURLForLibraryItem downloads the file from content library in 3 steps:
//  1. list the available files and select the file with the given name, or if
//     the name is empty, the first file with a supported deploy type suffix
//  2. prepare the download session and fetch the url to be used for download
//  3. download the file.
func (cs *provider) generateDownloadURLForLibraryItem(
	ctx context.Context,
	sessionID string,
	item *library.Item,
	fileName string) (*url.URL, error) {

	logger := pkglog.FromContextOrDefault(ctx)

	// List the files available for download in the library item.
	files, err := cs.libMgr.ListLibraryItemDownloadSessionFile(ctx, sessionID)
	if err != nil {
		return nil, err
	}

	var fileToDownload string
	for _, file := range files {
		logger.V(4).Info("Library Item file", "fileName", file.Name)
		if fileName != "" {
			if file.Name == fileName {
				fileToDownload = file.Name
				break
			}
		} else if ext := filepath.Ext(file.Name); ext != "" && IsSupportedDeployType(ext[1:]) {
			fileToDownload = file.Name
			break
		}
	}
	if fileToDownload == "" {
		if fileName != "" {
			return nil, pkgerr.NoRequeueErrorf("file %q is not available for download for %s", fileName, item.ID)
		}
		return nil, fmt.Errorf("no files with supported deploy type are available for download for %s", item.ID)
	}

	_, err = cs.libMgr.PrepareLibraryItemDownloadSessionFile(ctx, sessionID, fileToDownload)
	if err != nil {
		return nil, err
	}

	logger.V(4).Info("request posted to prepare file", "fileToDownload", fileToDownload)

	// Content library api to prepare a file for download guarantees eventual end state of either
	// ERROR or PREPARED in order to avoid posting too many requests to the api.
	var fileURL string
	err = wait.PollUntilContextCancel(ctx, cs.retryInterval, true, func(_ context.Context) (bool, error) {
		downloadSessResp, err := cs.libMgr.GetLibraryItemDownloadSession(ctx, sessionID)
		if err != nil {
			return false, err
		}

		if downloadSessResp.ErrorMessage != nil {
			return false, downloadSessResp.ErrorMessage
		}

		if v := downloadSessResp.LibraryItemContentVersion; v != "" && item.ContentVersion != "" && v != item.ContentVersion {
			return false, fmt.Errorf("%w: download session for %s has version %q, expected %q",
				ErrContentVersionMismatch, item.ID, v, item.ContentVersion)
		}

		info, err := cs.libMgr.GetLibraryItemDownloadSessionFile(ctx, sessionID, fileToDownload)
		if err != nil {
			return false, err
		}

		if info.Status == "ERROR" {
			// Log message used by VMC LINT. Refer to before making changes
			return false, fmt.Errorf("error occurred preparing file for download %w", info.ErrorMessage)
		}

		if info.Status != "PREPARED" {
			return false, nil
		}

		if info.DownloadEndpoint == nil {
			return false, fmt.Errorf("prepared file for download does not have endpoint")
		}

		fileURL = info.DownloadEndpoint.URI
		logger.V(4).Info("Downloaded file", "fileURL", fileURL)
		return true, nil
	})

	if err != nil {
		return nil, err
	}

	return url.Parse(fileURL)
}

// ListLibraryItemFileNames returns the names of the files in the library item.
// Unlike ListLibraryItemStorage, it does not require the item to be cached.
func (cs *provider) ListLibraryItemFileNames(
	ctx context.Context,
	itemID string) ([]string, error) {

	files, err := cs.libMgr.ListLibraryItemFiles(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf(
			"failed to list files of library item %s: %w", itemID, err)
	}

	names := make([]string, len(files))
	for i := range files {
		names[i] = files[i].Name
	}

	return names, nil
}

func (cs *provider) ListLibraryItemStorage(
	ctx context.Context,
	itemID string) ([]library.Storage, error) {

	return cs.libMgr.ListLibraryItemStorage(ctx, itemID)
}

func (cs *provider) ResolveLibraryItemStorage(
	ctx context.Context,
	datacenter *object.Datacenter,
	storage []library.Storage) error {

	if err := finder.NewPathFinder(
		cs.libMgr,
		datacenter.Client()).ResolveLibraryItemStorage(
		ctx,
		datacenter,
		nil,
		storage); err != nil {

		return fmt.Errorf("failed to resolve library item storage URIs: %w", err)
	}

	return nil
}
