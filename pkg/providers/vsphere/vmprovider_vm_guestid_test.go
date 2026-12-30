// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vimtypes "github.com/vmware/govmomi/vim25/types"

	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
)

func vmGuestIDTests() {
	const (
		otherGuest   = vimtypes.VirtualMachineGuestOsIdentifierOtherGuest
		otherGuest64 = vimtypes.VirtualMachineGuestOsIdentifierOtherGuest64
		ubuntu64     = "ubuntu64Guest"
		otherLinux64 = string(vimtypes.VirtualMachineGuestOsIdentifierOtherLinux64Guest)
	)

	DescribeTable("DefaultGuestIDIfEmpty",
		func(
			defaultGuestID vimtypes.VirtualMachineGuestOsIdentifier,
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
				vmSpecGuestID, imgGuestID, defaultGuestID, &configSpec)
			Expect(got).To(Equal(wantChanged))
			Expect(configSpec.GuestId).To(Equal(wantGuestID))
		},
		Entry("defaults to otherGuest when all are empty (standard VM class)",
			otherGuest, "", "", "",
			true, string(otherGuest),
		),
		Entry("defaults to otherGuest when class has otherGuest64 (UI-created VM class)",
			otherGuest, "", string(otherGuest64), "",
			true, string(otherGuest),
		),
		Entry("no change when VM spec has GuestID",
			otherGuest, ubuntu64, "", "",
			false, "",
		),
		Entry("no change when configSpec has explicit GuestId",
			otherGuest, "", otherLinux64, "",
			false, otherLinux64,
		),
		Entry("no change when image has GuestId",
			otherGuest, "", "", otherLinux64,
			false, "",
		),
		Entry("no change when all are set",
			otherGuest, ubuntu64, ubuntu64, ubuntu64,
			false, ubuntu64,
		),
		Entry("defaults to otherGuest64 when all are empty (blob image)",
			otherGuest64, "", "", "",
			true, string(otherGuest64),
		),
		Entry("no change when class already has the otherGuest64 default (blob image)",
			otherGuest64, "", string(otherGuest64), "",
			false, string(otherGuest64),
		),
	)

	DescribeTable("BlobHardwareVersion",
		func(
			configSpecVersion string,
			imageMinVersion int32,
			want string,
		) {
			got, err := vsphere.BlobHardwareVersion(
				configSpecVersion, imageMinVersion)
			Expect(err).ToNot(HaveOccurred())
			Expect(got).To(Equal(want))
		},
		Entry("image 23, class vmx-21", "vmx-21", int32(23), "vmx-23"),
		Entry("image 21, no class version", "", int32(21), "vmx-21"),
		Entry("image 23, class vmx-25", "vmx-25", int32(23), "vmx-25"),
		Entry("no image version, class vmx-21", "vmx-21", int32(0), "vmx-21"),
		Entry("no image version, no class version", "", int32(0), ""),
	)

	It("BlobHardwareVersion rejects an image version that would overflow", func() {
		_, err := vsphere.BlobHardwareVersion("vmx-21", 300)
		Expect(err).To(MatchError(ContainSubstring("300")))
	})
}
