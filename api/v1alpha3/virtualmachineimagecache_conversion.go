// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha3

import (
	apiconversion "k8s.io/apimachinery/pkg/conversion"
	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"

	"github.com/vmware-tanzu/vm-operator/api/utilconversion"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// ConvertTo converts this VirtualMachineImageCache to the Hub version.
func (src *VirtualMachineImageCache) ConvertTo(dstRaw ctrlconversion.Hub) error {
	dst := dstRaw.(*vmopv1.VirtualMachineImageCache)
	if err := Convert_v1alpha3_VirtualMachineImageCache_To_v1alpha6_VirtualMachineImageCache(src, dst, nil); err != nil {
		return err
	}

	// Manually restore data.
	restored := &vmopv1.VirtualMachineImageCache{}
	if ok, err := utilconversion.UnmarshalData(src, restored); err != nil || !ok {
		return err
	}

	dst.Status = restored.Status

	return nil
}

// ConvertFrom converts the hub version to this VirtualMachineImageCache.
func (dst *VirtualMachineImageCache) ConvertFrom(srcRaw ctrlconversion.Hub) error {
	src := srcRaw.(*vmopv1.VirtualMachineImageCache)
	if err := Convert_v1alpha6_VirtualMachineImageCache_To_v1alpha3_VirtualMachineImageCache(src, dst, nil); err != nil {
		return err
	}

	// ConvertTo restores only the status. The spoke carries the entire spec.
	return utilconversion.MarshalSpecStatus(src.TypeMeta, &vmopv1.VirtualMachineImageCacheSpec{}, &src.Status, dst)
}

// ConvertTo converts this VirtualMachineImageCacheList to the Hub version.
func (src *VirtualMachineImageCacheList) ConvertTo(dstRaw ctrlconversion.Hub) error {
	dst := dstRaw.(*vmopv1.VirtualMachineImageCacheList)
	return Convert_v1alpha3_VirtualMachineImageCacheList_To_v1alpha6_VirtualMachineImageCacheList(src, dst, nil)
}

// ConvertFrom converts the hub version to this VirtualMachineImageCacheList.
func (dst *VirtualMachineImageCacheList) ConvertFrom(srcRaw ctrlconversion.Hub) error {
	src := srcRaw.(*vmopv1.VirtualMachineImageCacheList)
	return Convert_v1alpha6_VirtualMachineImageCacheList_To_v1alpha3_VirtualMachineImageCacheList(src, dst, nil)
}

// Convert_v1alpha6_VirtualMachineImageCacheStatus_To_v1alpha3_VirtualMachineImageCacheStatus drops fields that do not exist in v1alpha3 (Blob).
func Convert_v1alpha6_VirtualMachineImageCacheStatus_To_v1alpha3_VirtualMachineImageCacheStatus(
	in *vmopv1.VirtualMachineImageCacheStatus, out *VirtualMachineImageCacheStatus, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineImageCacheStatus_To_v1alpha3_VirtualMachineImageCacheStatus(in, out, s)
}
