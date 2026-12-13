// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package contentlibrary_test

import (
	"context"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vapi/library"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/contentlibrary"
)

// cacheItemFakeProvider implements only the methods used by CacheItem.
type cacheItemFakeProvider struct {
	contentlibrary.Provider

	item    *library.Item
	itemErr error

	fileNames []string
	storage   []library.Storage

	idLookups int
}

func (f *cacheItemFakeProvider) GetLibraryItemID(
	_ context.Context, _ string) (*library.Item, error) {

	f.idLookups++
	return f.item, f.itemErr
}

func (f *cacheItemFakeProvider) ListLibraryItemFileNames(
	_ context.Context, _ string) ([]string, error) {

	return f.fileNames, nil
}

func (f *cacheItemFakeProvider) ListLibraryItemStorage(
	_ context.Context, _ string) ([]library.Storage, error) {

	return f.storage, nil
}

func (f *cacheItemFakeProvider) ResolveLibraryItemStorage(
	_ context.Context, _ *object.Datacenter, _ []library.Storage) error {

	return nil
}

var _ = Describe("CacheItem", func() {

	const (
		itemID       = "item-id"
		version      = "v1"
		blobMetadata = `{"files":[{"name":"vmlinuz","type":"kernel"}]}`
		ovfEnvelope  = "diskSection: {}\n"
	)

	var (
		ctx      context.Context
		provider *cacheItemFakeProvider
		obj      *vmopv1.VirtualMachineImageCache
		data     map[string]string
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContextWithDefaultConfig()
		pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
			c.Features.PodVMV2 = true
		})

		provider = &cacheItemFakeProvider{
			item: &library.Item{ID: itemID, Type: "blob", ContentVersion: version},
		}
		obj = &vmopv1.VirtualMachineImageCache{
			ObjectMeta: metav1.ObjectMeta{Name: "vmic-1"},
			Spec: vmopv1.VirtualMachineImageCacheSpec{
				ProviderID:      itemID,
				ProviderVersion: version,
			},
		}
		data = nil
	})

	Describe("ResolveCacheItem", func() {

		withBlobStatus := func(name, v string) {
			obj.Status.Blob = &vmopv1.VirtualMachineImageCacheBlobStatus{
				ConfigMapName:   name,
				ProviderVersion: v,
			}
		}
		withOVFStatus := func(name, v string) {
			obj.Status.OVF = &vmopv1.VirtualMachineImageCacheOVFStatus{
				ConfigMapName:   name,
				ProviderVersion: v,
			}
		}

		When("the ConfigMap holds valid blob metadata for the requested version", func() {
			BeforeEach(func() {
				withBlobStatus(obj.Name, version)
				data = map[string]string{
					contentlibrary.ConfigMapContentVersionKey: version,
					contentlibrary.ConfigMapValueKey:          blobMetadata,
				}
			})

			It("reuses the hardware without a library lookup", func() {
				ci, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, data)
				Expect(err).ToNot(HaveOccurred())
				Expect(ci.Type).To(Equal(contentlibrary.CacheItemTypeBlob))
				Expect(ci.HardwareCached).To(BeTrue())
				Expect(provider.idLookups).To(BeZero())
			})

			It("returns a terminal error when PodVM v2 is disabled", func() {
				pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
					c.Features.PodVMV2 = false
				})
				ci, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, data)
				Expect(ci).To(BeNil())
				Expect(pkgerr.IsNoRequeueError(err)).To(BeTrue())
				Expect(err).To(MatchError(ContainSubstring("requires PodVM v2")))
			})

			It("looks the item up when the cache has locations", func() {
				obj.Spec.Locations = []vmopv1.VirtualMachineImageCacheLocationSpec{{}}
				ci, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, data)
				Expect(err).ToNot(HaveOccurred())
				Expect(ci.HardwareCached).To(BeTrue())
				Expect(ci.LookupErr).ToNot(HaveOccurred())
				Expect(provider.idLookups).To(Equal(1))
			})

			It("defers a lookup failure on a cache hit", func() {
				obj.Spec.Locations = []vmopv1.VirtualMachineImageCacheLocationSpec{{}}
				provider.item = nil
				provider.itemErr = errors.New("boom")
				ci, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, data)
				Expect(err).ToNot(HaveOccurred())
				Expect(ci.HardwareCached).To(BeTrue())
				Expect(ci.LookupErr).To(MatchError(ContainSubstring("boom")))
			})
		})

		DescribeTable("treats the hardware as not cached",
			func(setup func()) {
				setup()
				// The lookup resolves the item, so a stale entry is replaced
				// rather than reused.
				ci, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, data)
				Expect(err).ToNot(HaveOccurred())
				Expect(ci.HardwareCached).To(BeFalse())
				Expect(provider.idLookups).To(Equal(1))
			},
			Entry("the ConfigMap content version differs", func() {
				withBlobStatus(obj.Name, version)
				data = map[string]string{
					contentlibrary.ConfigMapContentVersionKey: "other",
					contentlibrary.ConfigMapValueKey:          blobMetadata,
				}
			}),
			Entry("the ConfigMap value is empty", func() {
				withBlobStatus(obj.Name, version)
				data = map[string]string{
					contentlibrary.ConfigMapContentVersionKey: version,
					contentlibrary.ConfigMapValueKey:          "  ",
				}
			}),
			Entry("the blob status names another ConfigMap", func() {
				withBlobStatus("other", version)
				data = map[string]string{
					contentlibrary.ConfigMapContentVersionKey: version,
					contentlibrary.ConfigMapValueKey:          blobMetadata,
				}
			}),
			Entry("the blob status has another version", func() {
				withBlobStatus(obj.Name, "other")
				data = map[string]string{
					contentlibrary.ConfigMapContentVersionKey: version,
					contentlibrary.ConfigMapValueKey:          blobMetadata,
				}
			}),
			Entry("the blob metadata in the ConfigMap cannot be parsed", func() {
				withBlobStatus(obj.Name, version)
				data = map[string]string{
					contentlibrary.ConfigMapContentVersionKey: version,
					contentlibrary.ConfigMapValueKey:          "{",
				}
			}),
			Entry("a legacy null OVF envelope has no ISO marker", func() {
				provider.item.Type = "iso"
				withOVFStatus(obj.Name, version)
				data = map[string]string{
					contentlibrary.ConfigMapContentVersionKey: version,
					contentlibrary.ConfigMapValueKey:          "null\n",
				}
			}),
			Entry("the OVF status names another ConfigMap", func() {
				provider.item.Type = "ovf"
				withOVFStatus("other", version)
				data = map[string]string{
					contentlibrary.ConfigMapContentVersionKey: version,
					contentlibrary.ConfigMapValueKey:          ovfEnvelope,
				}
			}),
			Entry("the ConfigMap is empty", func() {}),
		)

		It("reuses a cached OVF envelope without a library lookup", func() {
			withOVFStatus(obj.Name, version)
			data = map[string]string{
				contentlibrary.ConfigMapContentVersionKey: version,
				contentlibrary.ConfigMapValueKey:          ovfEnvelope,
			}
			ci, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, data)
			Expect(err).ToNot(HaveOccurred())
			Expect(ci.Type).To(Equal(contentlibrary.CacheItemTypeOVF))
			Expect(ci.HardwareCached).To(BeTrue())
			Expect(provider.idLookups).To(BeZero())
		})

		It("reuses a null envelope for an ISO the ConfigMap marks as confirmed", func() {
			withOVFStatus(obj.Name, version)
			data = map[string]string{
				contentlibrary.ConfigMapContentVersionKey: version,
				contentlibrary.ConfigMapValueKey:          "null\n",
				"itemType":                                "iso",
			}
			ci, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, data)
			Expect(err).ToNot(HaveOccurred())
			Expect(ci.Type).To(Equal(contentlibrary.CacheItemTypeISO))
			Expect(ci.HardwareCached).To(BeTrue())
			Expect(provider.idLookups).To(BeZero())
		})

		It("marks an ISO ConfigMap when writing its hardware", func() {
			provider.item.Type = "iso"
			ci, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, nil)
			Expect(err).ToNot(HaveOccurred())

			out := map[string]string{"itemType": "stale"}
			Expect(ci.WriteHardware(ctx, out)).To(Succeed())
			Expect(out).To(HaveKeyWithValue("itemType", "iso"))
			Expect(out).To(HaveKeyWithValue(contentlibrary.ConfigMapValueKey, "null\n"))
			Expect(out).To(HaveKeyWithValue(contentlibrary.ConfigMapContentVersionKey, version))
		})

		It("returns the lookup error when nothing is cached", func() {
			provider.item = nil
			provider.itemErr = errors.New("boom")
			ci, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, nil)
			Expect(ci).To(BeNil())
			Expect(err).To(MatchError(ContainSubstring("failed to get library item: item-id")))
		})

		It("returns an error when the item is not found", func() {
			provider.item = nil
			_, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, nil)
			Expect(err).To(MatchError(ContainSubstring("not found")))
		})

		It("returns an error when the item has another content version", func() {
			provider.item.ContentVersion = "v2"
			_, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, nil)
			Expect(err).To(MatchError(ContainSubstring(`has content version "v2", expected "v1"`)))
		})

		It("rejects an unsupported item type", func() {
			provider.item.Type = "vm-template"
			ci, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, nil)
			Expect(ci).To(BeNil())
			Expect(pkgerr.IsNoRequeueError(err)).To(BeTrue())
			Expect(err).To(MatchError(ContainSubstring("unsupported library item type")))
		})

		It("requires PodVM v2 for a blob item", func() {
			pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
				c.Features.PodVMV2 = false
			})
			_, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, nil)
			Expect(err).To(MatchError(ContainSubstring("requires PodVM v2")))
			Expect(pkgerr.IsNoRequeueError(err)).To(BeTrue())
		})

		It("matches the item type case-insensitively", func() {
			provider.item.Type = "BLOB"
			ci, err := contentlibrary.ResolveCacheItem(ctx, provider, obj, nil)
			Expect(err).ToNot(HaveOccurred())
			Expect(ci.Type).To(Equal(contentlibrary.CacheItemTypeBlob))
		})
	})

	Describe("SourceFiles", func() {

		var ci *contentlibrary.CacheItem

		storageOf := func(name string, uris ...string) library.Storage {
			return library.Storage{Name: name, StorageURIs: uris}
		}

		JustBeforeEach(func() {
			var err error
			ci, err = contentlibrary.ResolveCacheItem(ctx, provider, obj, nil)
			Expect(err).ToNot(HaveOccurred())
		})

		When("the item is a blob", func() {
			BeforeEach(func() {
				provider.fileNames = []string{"metadata.json", "vmlinuz", "disk.vmdk"}
				provider.storage = []library.Storage{
					storageOf("metadata.json", "[ds1] lib/metadata.json"),
					storageOf("vmlinuz", "[ds1] lib/vmlinuz"),
					storageOf("disk.vmdk", "[ds1] lib/disk.vmdk"),
				}
			})

			It("returns every file as opaque, including .vmdk files", func() {
				files, err := ci.SourceFiles(ctx, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(files).To(HaveLen(3))
				for _, f := range files {
					Expect(f.Opaque).To(BeTrue())
					Expect(f.IsDisk()).To(BeFalse())
				}
			})

			Context("a storage path is invalid", func() {
				BeforeEach(func() {
					provider.storage[1] = storageOf("vmlinuz", "not-a-datastore-path")
				})
				It("returns an error before any copy", func() {
					files, err := ci.SourceFiles(ctx, nil)
					Expect(files).To(BeNil())
					Expect(err).To(MatchError(ContainSubstring(`invalid storage path for file "vmlinuz"`)))
				})
			})

			Context("metadata.json has no storage", func() {
				BeforeEach(func() {
					provider.storage = provider.storage[1:]
				})
				It("returns an error", func() {
					_, err := ci.SourceFiles(ctx, nil)
					Expect(err).To(MatchError(ContainSubstring("no storage for metadata.json")))
				})
			})

			Context("a listed file has no storage", func() {
				BeforeEach(func() {
					provider.storage = provider.storage[:2]
				})
				It("returns an error", func() {
					_, err := ci.SourceFiles(ctx, nil)
					Expect(err).To(MatchError(ContainSubstring(`no storage for file "disk.vmdk"`)))
				})
			})

			Context("the library version changes during the listings", func() {
				It("returns an error", func() {
					provider.item = &library.Item{ID: itemID, Type: "blob", ContentVersion: "v2"}
					_, err := ci.SourceFiles(ctx, nil)
					Expect(err).To(MatchError(ContainSubstring("has content version")))
				})
			})
		})

		When("the item is an OVF", func() {
			BeforeEach(func() {
				provider.item.Type = "ovf"
				provider.storage = []library.Storage{
					storageOf("a.ovf", "[ds1] lib/a.ovf"),
					storageOf("a.vmdk", "[ds1] lib/a-1.vmdk"),
					storageOf("a.nvram", "[ds1] lib/a.nvram"),
					storageOf("a.mf", "[ds1] lib/a.mf"),
				}
			})

			It("returns only non-opaque disk and nvram files", func() {
				files, err := ci.SourceFiles(ctx, nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(files).To(HaveLen(2))
				for _, f := range files {
					Expect(f.Opaque).To(BeFalse())
				}
				Expect(files[0].IsDisk()).To(BeTrue())
				Expect(files[1].IsDisk()).To(BeFalse())
			})
		})
	})
})
