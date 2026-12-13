// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package directboot_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/blobtemplate"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig/directboot"
)

var _ = Describe("Info", Label(testlabels.API), func() {
	var (
		md          *blobtemplate.Metadata
		cachedPaths map[string]string
	)

	BeforeEach(func() {
		md = &blobtemplate.Metadata{
			Files: []blobtemplate.File{
				{Name: "initrd-b", Type: blobtemplate.FileTypeInitrd, Order: 2, Shared: ptr.To(true)},
				{Name: "vmlinuz", Type: blobtemplate.FileTypeKernel, Shared: ptr.To(true)},
				{Name: "initrd-a", Type: blobtemplate.FileTypeInitrd, Order: 1, Shared: ptr.To(true)},
				{Name: "readme", Type: "other"},
			},
			DirectBoot: blobtemplate.DirectBoot{
				Cmdline:  []string{"console=ttyS0", "quiet"},
				InitArgs: []string{"-v"},
			},
		}
		cachedPaths = map[string]string{
			"vmlinuz":  "[ds1] vmi-1/k",
			"initrd-a": "[ds1] vmi-1/a",
			"initrd-b": "[ds1] vmi-1/b",
			"readme":   "[ds1] vmi-1/r",
		}
	})

	It("orders initrds, passes args through, and marks images shared as the metadata says", func() {
		info, err := directboot.Info(md, cachedPaths)
		Expect(err).ToNot(HaveOccurred())
		Expect(info.LinuxImage.Path).To(Equal("[ds1] vmi-1/k"))
		Expect(*info.LinuxImage.Shared).To(BeTrue())
		Expect(info.Initrds).To(HaveLen(2))
		Expect(info.Initrds[0].Path).To(Equal("[ds1] vmi-1/a"))
		Expect(info.Initrds[1].Path).To(Equal("[ds1] vmi-1/b"))
		for _, i := range info.Initrds {
			Expect(*i.Shared).To(BeTrue())
		}
		Expect(info.Cmdline).To(Equal([]string{"console=ttyS0", "quiet"}))
		Expect(info.Initargs).To(Equal([]string{"-v"}))
		Expect(info.InitrdPagesShared).To(BeNil())
	})

	It("has no initrds when the image has none", func() {
		md.Files = []blobtemplate.File{{Name: "vmlinuz", Type: blobtemplate.FileTypeKernel, Shared: ptr.To(true)}}
		info, err := directboot.Info(md, cachedPaths)
		Expect(err).ToNot(HaveOccurred())
		Expect(info.Initrds).To(BeEmpty())
	})

	It("errors naming every boot file without a cached path", func() {
		delete(cachedPaths, "vmlinuz")
		cachedPaths["initrd-b"] = ""
		info, err := directboot.Info(md, cachedPaths)
		Expect(info).To(BeNil())
		Expect(err).To(MatchError(ContainSubstring("vmlinuz, initrd-b")))
	})

	It("ignores a missing cached path for a non-boot file", func() {
		delete(cachedPaths, "readme")
		_, err := directboot.Info(md, cachedPaths)
		Expect(err).ToNot(HaveOccurred())
	})

	DescribeTable("errors naming a boot file without a shared flag",
		func(name string) {
			for i := range md.Files {
				if md.Files[i].Name == name {
					md.Files[i].Shared = nil
				}
			}
			info, err := directboot.Info(md, cachedPaths)
			Expect(info).To(BeNil())
			Expect(err).To(MatchError(ContainSubstring("%q has no shared flag", name)))
		},
		Entry("kernel", "vmlinuz"),
		Entry("initrd", "initrd-b"),
	)

	It("errors on nil metadata", func() {
		_, err := directboot.Info(nil, cachedPaths)
		Expect(err).To(MatchError(ContainSubstring("blob metadata is nil")))
	})
})
