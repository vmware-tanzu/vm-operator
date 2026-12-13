// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vimtypes "github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/pkg/util/blobtemplate"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

func vmDirectBootTests() {
	var (
		vmCtx      pkgctx.VirtualMachineContext
		createArgs *vsphere.VMCreateArgs
	)

	BeforeEach(func() {
		vmCtx = pkgctx.VirtualMachineContext{
			Context: context.Background(),
			VM:      &vmopv1.VirtualMachine{},
		}
		createArgs = &vsphere.VMCreateArgs{}
		createArgs.ImageStatus.Type = "BLOB"
		createArgs.BlobMetadata = &blobtemplate.Metadata{
			Files: []blobtemplate.File{
				{Name: "vmlinuz", Type: blobtemplate.FileTypeKernel, Shared: ptr.To(true)},
				{Name: "initrd.img", Type: blobtemplate.FileTypeInitrd, Shared: ptr.To(true)},
			},
			DirectBoot: blobtemplate.DirectBoot{Cmdline: []string{"console=ttyS0"}},
		}
		createArgs.CachedFileNames = map[string]string{
			"vmlinuz":    "[ds1] vmi/vmlinuz",
			"initrd.img": "[ds1] vmi/initrd.img",
		}
	})

	It("replaces the class DirectBootInfo with the image's for a blob image", func() {
		createArgs.ConfigSpec.DirectBootInfo = &vimtypes.VirtualMachineDirectBootInfo{
			Cmdline: []string{"from-class"},
		}

		Expect(vsphere.VMCreateDirectBoot(vmCtx, createArgs)).To(Succeed())

		info := createArgs.ConfigSpec.DirectBootInfo
		Expect(info).ToNot(BeNil())
		Expect(info.LinuxImage.Path).To(Equal("[ds1] vmi/vmlinuz"))
		Expect(info.Initrds).To(HaveLen(1))
		Expect(info.Initrds[0].Path).To(Equal("[ds1] vmi/initrd.img"))
		Expect(info.Cmdline).To(Equal([]string{"console=ttyS0"}))
	})

	It("marks Created false when a boot file has no cached path", func() {
		delete(createArgs.CachedFileNames, "initrd.img")

		err := vsphere.VMCreateDirectBoot(vmCtx, createArgs)
		Expect(err).To(MatchError(ContainSubstring("initrd.img")))
		Expect(createArgs.ConfigSpec.DirectBootInfo).To(BeNil())

		c := conditions.Get(vmCtx.VM, vmopv1.VirtualMachineConditionCreated)
		Expect(c).ToNot(BeNil())
		Expect(c.Message).To(ContainSubstring("initrd.img"))
	})

	It("leaves the ConfigSpec alone for a non-blob image", func() {
		createArgs.ImageStatus.Type = "OVF"

		Expect(vsphere.VMCreateDirectBoot(vmCtx, createArgs)).To(Succeed())
		Expect(createArgs.ConfigSpec.DirectBootInfo).To(BeNil())
	})
}
