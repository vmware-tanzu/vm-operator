// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package blobtemplate_test

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware-tanzu/vm-operator/pkg/util/blobtemplate"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

const validMetadata = `{
  "schemaVersion": "1.0",
  "version": "1.0.0",
  "arch": "amd64",
  "compatibility": {"supervisorReleases": ["x"], "minHardwareVersion": 23},
  "files": [
    {"name": "initrd-b", "type": "initrd", "shared": true, "order": 1, "sizeBytes": "20"},
    {"name": "vmlinuz", "type": "kernel", "shared": true, "order": 7, "sha256": "abc",
     "sizeBytes": 10},
    {"name": "initrd-a", "type": "initrd", "shared": true, "order": 0},
    {"name": "notes.txt", "type": "doc"}
  ],
  "directBoot": {"cmdline": ["quiet"], "initargs": ["crxrun=/bin/x"]},
  "memoryFootprintMiB": "160",
  "somethingNew": {"a": 1}
}`

var _ = Describe("Parse", func() {
	It("should decode a valid document and ignore unknown fields", func() {
		m, err := blobtemplate.Parse(validMetadata)
		Expect(err).ToNot(HaveOccurred())
		Expect(m.Compatibility.MinHardwareVersion).To(Equal(int32(23)))
		Expect(m.DirectBoot.Cmdline).To(Equal([]string{"quiet"}))
		Expect(m.DirectBoot.InitArgs).To(Equal([]string{"crxrun=/bin/x"}))
		Expect(m.Files).To(HaveLen(4))
	})

	It("should accept a kernel with no initrds", func() {
		m, err := blobtemplate.Parse(
			`{"files":[{"name":"k","type":"kernel","shared":true}]}`)
		Expect(err).ToNot(HaveOccurred())
		Expect(m.Initrds()).To(BeEmpty())
		Expect(m.BootFiles()).To(Equal([]blobtemplate.File{
			{Name: "k", Type: "kernel", Shared: ptr.To(true)},
		}))
	})

	DescribeTable("errors",
		func(data string, substr string) {
			m, err := blobtemplate.Parse(data)
			Expect(m).To(BeNil())
			Expect(err).To(MatchError(ContainSubstring(substr)))
		},
		Entry("malformed JSON", `{"files":[`, "failed to parse blob metadata"),
		Entry("no kernel",
			`{"files":[{"name":"i","type":"initrd"}]}`, "found 0"),
		Entry("two kernels",
			`{"files":[{"name":"a","type":"kernel"},`+
				`{"name":"b","type":"kernel"}]}`, "found 2"),
		Entry("kernel with empty name",
			`{"files":[{"name":"","type":"kernel"}]}`,
			"kernel file has an empty name"),
		Entry("initrd with empty name",
			`{"files":[{"name":"k","type":"kernel"},`+
				`{"name":"","type":"initrd"}]}`,
			"initrd file has an empty name"),
		Entry("kernel that is not shared",
			`{"files":[{"name":"k","type":"kernel","shared":false}]}`,
			`kernel file "k" must set shared to true`),
		Entry("kernel without a shared flag",
			`{"files":[{"name":"k","type":"kernel"}]}`,
			`kernel file "k" must set shared to true`),
		Entry("initrd that is not shared",
			`{"files":[{"name":"k","type":"kernel","shared":true},`+
				`{"name":"i","type":"initrd","shared":false}]}`,
			`initrd file "i" must set shared to true`),
	)

	It("should bound an oversized name in the unshared file error", func() {
		_, err := blobtemplate.Parse(
			`{"files":[{"name":"` + strings.Repeat("a", 32768) + `","type":"kernel"}]}`)
		Expect(err).To(MatchError(ContainSubstring("must set shared to true")))
		Expect(len(err.Error())).To(BeNumerically("<", 1024))
	})

	It("should ignore an empty name on a file of another type", func() {
		_, err := blobtemplate.Parse(
			`{"files":[{"name":"k","type":"kernel","shared":true},{"name":"","type":"doc"}]}`)
		Expect(err).ToNot(HaveOccurred())
	})
})

var _ = Describe("Metadata", func() {
	var m *blobtemplate.Metadata

	BeforeEach(func() {
		var err error
		m, err = blobtemplate.Parse(validMetadata)
		Expect(err).ToNot(HaveOccurred())
	})

	It("Initrds should keep array order for equal orders", func() {
		m, err := blobtemplate.Parse(`{"files":[
			{"name":"k","type":"kernel","shared":true},
			{"name":"c","type":"initrd","shared":true,"order":1},
			{"name":"a","type":"initrd","shared":true,"order":0},
			{"name":"b","type":"initrd","shared":true,"order":1},
			{"name":"d","type":"initrd","shared":true,"order":0}]}`)
		Expect(err).ToNot(HaveOccurred())
		var names []string
		for _, f := range m.Initrds() {
			names = append(names, f.Name)
		}
		Expect(names).To(Equal([]string{"a", "d", "c", "b"}))
	})

	It("BootFiles should return the kernel then the sorted initrds", func() {
		var names []string
		for _, f := range m.BootFiles() {
			names = append(names, f.Name)
		}
		Expect(names).To(Equal([]string{"vmlinuz", "initrd-a", "initrd-b"}))
	})

	Describe("ValidateItemFiles", func() {
		It("should succeed when all boot files are present", func() {
			Expect(m.ValidateItemFiles(
				[]string{"vmlinuz", "initrd-a", "initrd-b", "metadata.json"},
			)).To(Succeed())
		})

		It("should not require files of another type", func() {
			// notes.txt is in the metadata but not in the item.
			Expect(m.ValidateItemFiles(
				[]string{"vmlinuz", "initrd-a", "initrd-b"})).To(Succeed())
		})

		It("should name every missing boot file", func() {
			err := m.ValidateItemFiles([]string{"initrd-a"})
			Expect(err).To(MatchError(ContainSubstring("vmlinuz, initrd-b")))
			Expect(err).ToNot(MatchError(ContainSubstring("initrd-a")))
		})

		It("should bound oversized and numerous missing names in condition messages", func() {
			m.Files = []blobtemplate.File{{Type: "kernel", Name: strings.Repeat("a", 32768)}}
			for range 12 {
				m.Files = append(m.Files, blobtemplate.File{Type: "initrd", Name: "missing"})
			}
			err := m.ValidateItemFiles(nil)
			Expect(err).To(MatchError(ContainSubstring("(3 more omitted)")))
			Expect(len(err.Error())).To(BeNumerically("<", 32768))
		})

		It("should compare names case-sensitively", func() {
			err := m.ValidateItemFiles(
				[]string{"VMLINUZ", "initrd-a", "initrd-b"})
			Expect(err).To(MatchError(ContainSubstring("vmlinuz")))
		})

		It("should fail for an empty item", func() {
			Expect(m.ValidateItemFiles(nil)).ToNot(Succeed())
		})
	})
})
