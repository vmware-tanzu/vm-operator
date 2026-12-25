// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/vmware-tanzu/vm-operator/api/utilconversion"
)

// Hub marks VirtualMachineGroup as a conversion hub.
func (*VirtualMachineGroup) Hub() {}

// Hub marks VirtualMachineGroupList as a conversion hub.
func (*VirtualMachineGroupList) Hub() {}

// PreserveGroupConversionData saves the fields missing from v1alpha2 through v1alpha5.
func PreserveGroupConversionData(src *VirtualMachineGroup, dst metav1.Object) error {
	var saved VirtualMachineGroup
	// Delays are positional. Keep a slot even when a group has no delay.
	saved.Spec.BootOrder = make([]VirtualMachineGroupBootOrderGroup, len(src.Spec.BootOrder))
	copyGroupConversionData(&saved, src)
	return utilconversion.MarshalSpecStatus(src.TypeMeta, &saved.Spec, &saved.Status, dst)
}

// RestoreGroupConversionData restores hub fields from full or compact annotations.
func RestoreGroupConversionData(src metav1.Object, dst *VirtualMachineGroup) error {
	var saved VirtualMachineGroup
	if ok, err := utilconversion.UnmarshalData(src, &saved); err != nil || !ok {
		return err
	}
	copyGroupConversionData(dst, &saved)
	return nil
}

func copyGroupConversionData(dst, src *VirtualMachineGroup) {
	for i := range min(len(dst.Spec.BootOrder), len(src.Spec.BootOrder)) {
		dst.Spec.BootOrder[i].PowerOffDelay = src.Spec.BootOrder[i].PowerOffDelay
	}
}
