// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vimtypes "github.com/vmware/govmomi/vim25/types"

	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

func vmGuestIDTests() {
	const (
		otherGuest   = string(vimtypes.VirtualMachineGuestOsIdentifierOtherGuest)
		otherGuest64 = string(vimtypes.VirtualMachineGuestOsIdentifierOtherGuest64)
		ubuntu64     = "ubuntu64Guest"
		otherLinux64 = string(vimtypes.VirtualMachineGuestOsIdentifierOtherLinux64Guest)
	)

	DescribeTable("DefaultGuestIDIfEmpty",
		func(
			vmSpecGuestID string,
			createGuestID string,
			imgGuestID string,
			wantChanged bool,
			wantGuestID string,
		) {
			configSpec := vimtypes.VirtualMachineConfigSpec{
				GuestId: createGuestID,
			}

			got := vsphere.DefaultGuestIDIfEmpty(
				vmSpecGuestID, imgGuestID, &configSpec)
			Expect(got).To(Equal(wantChanged))
			Expect(configSpec.GuestId).To(Equal(wantGuestID))
		},
		Entry("defaults to otherGuest when all are empty (standard VM class)",
			"", "", "",
			true, otherGuest,
		),
		Entry("defaults to otherGuest when class has otherGuest64 (UI-created VM class)",
			"", otherGuest64, "",
			true, otherGuest,
		),
		Entry("no change when VM spec has GuestID",
			ubuntu64, "", "",
			false, "",
		),
		Entry("no change when configSpec has explicit GuestId",
			"", otherLinux64, "",
			false, otherLinux64,
		),
		Entry("no change when image has GuestId",
			"", "", otherLinux64,
			false, "",
		),
		Entry("no change when all are set",
			ubuntu64, ubuntu64, ubuntu64,
			false, ubuntu64,
		),
	)

	DescribeTable("DefaultGuestIDIfEmptyTo otherGuest64 (blob image)",
		func(
			vmSpecGuestID string,
			createGuestID string,
			imgGuestID string,
			wantChanged bool,
			wantGuestID string,
		) {
			configSpec := vimtypes.VirtualMachineConfigSpec{
				GuestId: createGuestID,
			}

			got := vsphere.DefaultGuestIDIfEmptyTo(
				vmSpecGuestID,
				imgGuestID,
				vimtypes.VirtualMachineGuestOsIdentifierOtherGuest64,
				&configSpec)
			Expect(got).To(Equal(wantChanged))
			Expect(configSpec.GuestId).To(Equal(wantGuestID))
		},
		Entry("defaults to otherGuest64 when all are empty",
			"", "", "",
			true, otherGuest64,
		),
		Entry("defaults to otherGuest64 when the class has otherGuest64",
			"", otherGuest64, "",
			true, otherGuest64,
		),
		Entry("no change when the class has a specific guest ID",
			"", string(vimtypes.VirtualMachineGuestOsIdentifierUbuntu64Guest), "",
			false, string(vimtypes.VirtualMachineGuestOsIdentifierUbuntu64Guest),
		),
	)

	DescribeTable("BlobHardwareVersion",
		func(
			configSpecVersion string,
			imageVersion *int32,
			want string,
		) {
			Expect(vsphere.BlobHardwareVersion(
				configSpecVersion, imageVersion)).To(Equal(want))
		},
		Entry("image 23, class vmx-21", "vmx-21", ptr.To(int32(23)), "vmx-23"),
		Entry("image 21, no class version", "", ptr.To(int32(21)), "vmx-21"),
		Entry("image 23, class vmx-25", "vmx-25", ptr.To(int32(23)), "vmx-25"),
		Entry("no image version, class vmx-21", "vmx-21", nil, "vmx-21"),
		Entry("no image version, no class version", "", nil, ""),
	)
}
