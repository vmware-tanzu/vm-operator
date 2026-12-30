// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package contentlibrary_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware/govmomi/vapi/library"
	"sigs.k8s.io/controller-runtime/pkg/client"

	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/contentlibrary"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func clTests() {
	Describe("Content Library", func() {

		var (
			initObjects []client.Object
			ctx         *builder.TestContextForVCSim
			testConfig  builder.VCSimTestConfig

			clProvider contentlibrary.Provider
		)

		BeforeEach(func() {
			testConfig = builder.VCSimTestConfig{WithContentLibrary: true}
		})

		JustBeforeEach(func() {
			ctx = suite.NewTestContextForVCSim(testConfig, initObjects...)
			clProvider = contentlibrary.NewProvider(ctx, ctx.RestClient)
		})

		AfterEach(func() {
			ctx.AfterEach()
			ctx = nil
			initObjects = nil
		})

		Context("when items are present in library", func() {

			It("List items id in library", func() {
				items, err := clProvider.GetLibraryItems(ctx, ctx.ContentLibraryID)
				Expect(err).ToNot(HaveOccurred())
				Expect(items).ToNot(BeEmpty())
			})

			It("Does not return error when library does not exist", func() {
				items, err := clProvider.GetLibraryItems(ctx, "dummy-cl")
				Expect(err).ToNot(HaveOccurred())
				Expect(items).To(BeEmpty())
			})

			It("Does not return error when item name is invalid when notFoundReturnErr is set to false", func() {
				item, err := clProvider.GetLibraryItem(ctx, ctx.ContentLibraryID, "dummy-name", true)
				Expect(err).To(HaveOccurred())
				Expect(item).To(BeNil())

				item, err = clProvider.GetLibraryItem(ctx, ctx.ContentLibraryID, "dummy-name", false)
				Expect(err).NotTo(HaveOccurred())
				Expect(item).To(BeNil())
			})

			It("Gets items and returns OVF", func() {
				item, err := clProvider.GetLibraryItem(ctx, ctx.ContentLibraryID, ctx.ContentLibraryItem1Name, true)
				Expect(err).ToNot(HaveOccurred())
				Expect(item).ToNot(BeNil())

				ovfEnvelope, err := clProvider.RetrieveOvfEnvelopeFromLibraryItem(ctx, item)
				Expect(err).ToNot(HaveOccurred())
				Expect(ovfEnvelope).ToNot(BeNil())
			})
		})

		Context("ListLibraryItemFileNames", func() {

			It("returns the names of the item's files", func() {
				item, err := clProvider.GetLibraryItem(ctx, ctx.ContentLibraryID, ctx.ContentLibraryItem1Name, true)
				Expect(err).ToNot(HaveOccurred())
				Expect(item).ToNot(BeNil())

				names, err := clProvider.ListLibraryItemFileNames(ctx, item.ID)
				Expect(err).ToNot(HaveOccurred())
				Expect(names).To(ContainElement(HaveSuffix(".ovf")))
			})

			It("returns an error for an unknown item", func() {
				names, err := clProvider.ListLibraryItemFileNames(ctx, "dummy-item-id")
				Expect(err).To(MatchError(ContainSubstring("failed to list files of library item dummy-item-id")))
				Expect(names).To(BeNil())
			})
		})

		Context("RetrieveBlobMetadataFromLibraryItem", func() {

			// createBlobItem creates a blob-type item that contains a single
			// file with the given name and content, and returns the item.
			createBlobItem := func(fileName, content string) *library.Item {
				dir := GinkgoT().TempDir()
				filePath := filepath.Join(dir, fileName)
				Expect(os.WriteFile(filePath, []byte(content), 0o600)).To(Succeed())

				itemName := strings.ReplaceAll(fileName, ".", "-") + "-item"
				Expect(clProvider.CreateLibraryItem(
					ctx,
					library.Item{
						Name:      itemName,
						Type:      contentlibrary.ItemTypeBlob,
						LibraryID: ctx.LocalContentLibraryID,
					},
					filePath)).To(Succeed())

				item, err := clProvider.GetLibraryItem(
					ctx, ctx.LocalContentLibraryID, itemName, true)
				Expect(err).ToNot(HaveOccurred())
				Expect(item).ToNot(BeNil())
				return item
			}

			It("returns the content of metadata.json", func() {
				const content = `{"files":[{"name":"vmlinuz","type":"kernel","shared":true}]}`
				item := createBlobItem(contentlibrary.BlobMetadataFileName, content)

				data, err := clProvider.RetrieveBlobMetadataFromLibraryItem(ctx, item)
				Expect(err).ToNot(HaveOccurred())
				Expect(data).To(Equal(content))
			})

			It("returns an error when metadata.json is larger than 1 MiB", func() {
				item := createBlobItem(
					contentlibrary.BlobMetadataFileName,
					strings.Repeat("a", 1024*1024+1))

				data, err := clProvider.RetrieveBlobMetadataFromLibraryItem(ctx, item)
				Expect(pkgerr.IsNoRequeueError(err)).To(BeTrue())
				Expect(err).To(MatchError(ContainSubstring("exceeds the maximum size")))
				Expect(data).To(BeEmpty())
			})

			It("returns an error when the item has no metadata.json", func() {
				item := createBlobItem("vmlinuz", "kernel")

				data, err := clProvider.RetrieveBlobMetadataFromLibraryItem(ctx, item)
				Expect(pkgerr.IsNoRequeueError(err)).To(BeTrue())
				Expect(err).To(MatchError(ContainSubstring(
					`file "metadata.json" is not available for download for ` + item.ID)))
				Expect(data).To(BeEmpty())
			})

			It("returns an error when the item is not a blob", func() {
				item, err := clProvider.GetLibraryItem(ctx, ctx.ContentLibraryID, ctx.ContentLibraryItem1Name, true)
				Expect(err).ToNot(HaveOccurred())
				Expect(item).ToNot(BeNil())

				data, err := clProvider.RetrieveBlobMetadataFromLibraryItem(ctx, item)
				Expect(err).To(MatchError(ContainSubstring("is not a blob")))
				Expect(data).To(BeEmpty())
			})

			It("returns ErrContentVersionMismatch when the download session serves a different version", func() {
				item := createBlobItem(
					contentlibrary.BlobMetadataFileName,
					`{"files":[{"name":"vmlinuz","type":"kernel"}]}`)
				stale := *item
				stale.ContentVersion = "stale-version"

				data, err := clProvider.RetrieveBlobMetadataFromLibraryItem(ctx, &stale)
				Expect(errors.Is(err, contentlibrary.ErrContentVersionMismatch)).To(BeTrue(), "%v", err)
				Expect(data).To(BeEmpty())
			})

			It("returns an error for an unknown item", func() {
				data, err := clProvider.RetrieveBlobMetadataFromLibraryItem(ctx, &library.Item{
					ID: "dummy-item-id", Type: contentlibrary.ItemTypeBlob,
				})
				Expect(pkgerr.IsNoRequeueError(err)).To(BeFalse())
				Expect(err).To(MatchError(ContainSubstring("failed to create download session for dummy-item-id")))
				Expect(err).To(MatchError(ContainSubstring("404 Not Found")))
				Expect(data).To(BeEmpty())
			})
		})

		Context("when items are not present in library", func() {

			Context("when invalid item id is passed", func() {

				It("returns an error creating a download session", func() {
					libItem := &library.Item{
						Name:      "fakeItem",
						Type:      "ovf",
						LibraryID: "fakeID",
					}

					ovf, err := clProvider.RetrieveOvfEnvelopeFromLibraryItem(ctx, libItem)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("404 Not Found"))
					Expect(ovf).To(BeNil())
				})
			})
		})

		Context("called with an OVF that is invalid because of network connectivity issue", func() {
			var ovfPath string

			AfterEach(func() {
				if ovfPath != "" {
					Expect(os.Remove(ovfPath)).To(Succeed())
				}
			})

			It("returns error", func() {
				ovf, err := os.CreateTemp("", "fake-*.ovf")
				Expect(err).NotTo(HaveOccurred())
				ovfPath = ovf.Name()

				ovfInfo, err := ovf.Stat()
				Expect(err).NotTo(HaveOccurred())

				libItemName := strings.Split(ovfInfo.Name(), ".ovf")[0]
				libItem := library.Item{
					Name:      libItemName,
					Type:      "ovf",
					LibraryID: ctx.LocalContentLibraryID,
				}

				err = clProvider.CreateLibraryItem(ctx, libItem, ovfPath)
				Expect(err).NotTo(HaveOccurred())

				libItem2, err := clProvider.GetLibraryItem(ctx, ctx.LocalContentLibraryID, libItemName, true)
				Expect(err).ToNot(HaveOccurred())
				Expect(libItem2).ToNot(BeNil())
				Expect(libItem2.Name).To(Equal(libItem.Name))

				ovfEnvelope, err := clProvider.RetrieveOvfEnvelopeFromLibraryItem(ctx, libItem2)
				Expect(err).To(HaveOccurred())
				Expect(ovfEnvelope).To(BeNil())
			})
		})
	})
}
