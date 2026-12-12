// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package configtarget_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/configtarget"
)

var _ = Describe("PopulateStatus hardware versions", Label(testlabels.API), func() {
	descriptor := func(key string, create, isDefault bool) vimtypes.VirtualMachineConfigOptionDescriptor {
		return vimtypes.VirtualMachineConfigOptionDescriptor{
			Key:                 key,
			CreateSupported:     create,
			DefaultConfigOption: isDefault,
		}
	}

	populate := func(descriptors ...vimtypes.VirtualMachineConfigOptionDescriptor) vimv1.ConfigTargetStatus {
		var obj vimv1.ConfigTarget
		configtarget.PopulateStatus(&obj, nil, descriptors)
		return obj.Status
	}

	It("reports the maximum create-supported version", func() {
		status := populate(
			descriptor("vmx-20", true, false),
			descriptor("vmx-23", true, true),
			descriptor("vmx-24", false, false),
		)
		Expect(status.MaxHardwareVersion).To(Equal("vmx-23"))
	})

	It("reports the single default version", func() {
		status := populate(
			descriptor("vmx-21", true, false),
			descriptor("vmx-22", true, true),
			descriptor("vmx-23", true, false),
		)
		Expect(status.DefaultHardwareVersion).To(Equal("vmx-22"))
	})

	It("clears the default when no descriptor is flagged", func() {
		var obj vimv1.ConfigTarget
		obj.Status.DefaultHardwareVersion = "vmx-19"
		configtarget.PopulateStatus(&obj, nil, []vimtypes.VirtualMachineConfigOptionDescriptor{
			descriptor("vmx-22", true, false),
		})
		Expect(obj.Status.DefaultHardwareVersion).To(BeEmpty())
	})

	It("picks the lowest flagged version when more than one is flagged", func() {
		a := populate(
			descriptor("vmx-22", true, true),
			descriptor("vmx-20", true, true),
			descriptor("vmx-23", true, false),
		)
		b := populate(
			descriptor("vmx-20", true, true),
			descriptor("vmx-23", true, false),
			descriptor("vmx-22", true, true),
		)
		Expect(a.DefaultHardwareVersion).To(Equal("vmx-20"))
		Expect(b.DefaultHardwareVersion).To(Equal("vmx-20"))
	})

	It("compares flagged versions numerically", func() {
		status := populate(
			descriptor("vmx-9", true, true),
			descriptor("vmx-13", true, true),
		)
		Expect(status.DefaultHardwareVersion).To(Equal("vmx-9"))
	})

	It("ignores a flagged descriptor with an invalid key", func() {
		status := populate(
			descriptor("garbage", true, true),
			descriptor("vmx-21", true, true),
		)
		Expect(status.DefaultHardwareVersion).To(Equal("vmx-21"))
	})
})
