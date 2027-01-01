// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5

import (
	"fmt"

	apiconversion "k8s.io/apimachinery/pkg/conversion"
	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"

	"github.com/vmware-tanzu/vm-operator/api/utilconversion"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// ConvertTo converts this VirtualMachineImageCache to the Hub version.
func (src *VirtualMachineImageCache) ConvertTo(dstRaw ctrlconversion.Hub) error {
	dst := dstRaw.(*vmopv1.VirtualMachineImageCache)
	if err := Convert_v1alpha5_VirtualMachineImageCache_To_v1alpha6_VirtualMachineImageCache(src, dst, nil); err != nil {
		return fmt.Errorf("failed to convert v1alpha5 VirtualMachineImageCache to v1alpha6: %w", err)
	}

	// Manually restore data.
	restored := &vmopv1.VirtualMachineImageCache{}
	ok, err := utilconversion.UnmarshalData(src, restored)
	if err != nil {
		return fmt.Errorf("failed to restore v1alpha6 VirtualMachineImageCache data: %w", err)
	}
	if !ok {
		return nil
	}

	dst.Status.Blob = restored.Status.Blob

	return nil
}

// ConvertFrom converts the hub version to this VirtualMachineImageCache.
func (dst *VirtualMachineImageCache) ConvertFrom(srcRaw ctrlconversion.Hub) error {
	src := srcRaw.(*vmopv1.VirtualMachineImageCache)
	if err := Convert_v1alpha6_VirtualMachineImageCache_To_v1alpha5_VirtualMachineImageCache(src, dst, nil); err != nil {
		return fmt.Errorf("failed to convert v1alpha6 VirtualMachineImageCache to v1alpha5: %w", err)
	}

	// ConvertTo restores only the blob status. The spoke carries all other fields.
	status := vmopv1.VirtualMachineImageCacheStatus{Blob: src.Status.Blob}
	if err := utilconversion.MarshalSpecStatus(src.TypeMeta, &vmopv1.VirtualMachineImageCacheSpec{}, &status, dst); err != nil {
		return fmt.Errorf("failed to preserve v1alpha6 VirtualMachineImageCache data: %w", err)
	}

	return nil
}

// ConvertTo converts this VirtualMachineImageCacheList to the Hub version.
func (src *VirtualMachineImageCacheList) ConvertTo(dstRaw ctrlconversion.Hub) error {
	dst := dstRaw.(*vmopv1.VirtualMachineImageCacheList)
	return Convert_v1alpha5_VirtualMachineImageCacheList_To_v1alpha6_VirtualMachineImageCacheList(src, dst, nil)
}

// ConvertFrom converts the hub version to this VirtualMachineImageCacheList.
func (dst *VirtualMachineImageCacheList) ConvertFrom(srcRaw ctrlconversion.Hub) error {
	src := srcRaw.(*vmopv1.VirtualMachineImageCacheList)
	return Convert_v1alpha6_VirtualMachineImageCacheList_To_v1alpha5_VirtualMachineImageCacheList(src, dst, nil)
}

// Convert_v1alpha6_VirtualMachineImageCacheStatus_To_v1alpha5_VirtualMachineImageCacheStatus drops fields that do not exist in v1alpha5 (Blob).
func Convert_v1alpha6_VirtualMachineImageCacheStatus_To_v1alpha5_VirtualMachineImageCacheStatus(
	in *vmopv1.VirtualMachineImageCacheStatus, out *VirtualMachineImageCacheStatus, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineImageCacheStatus_To_v1alpha5_VirtualMachineImageCacheStatus(in, out, s)
}
