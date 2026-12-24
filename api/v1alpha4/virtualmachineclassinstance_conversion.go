// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha4

import (
	apiconversion "k8s.io/apimachinery/pkg/conversion"

	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// ConvertTo converts this VirtualMachineClassInstance to the Hub version.
func (src *VirtualMachineClassInstance) ConvertTo(dstRaw ctrlconversion.Hub) error {
	dst := dstRaw.(*vmopv1.VirtualMachineClassInstance)
	return Convert_v1alpha4_VirtualMachineClassInstance_To_v1alpha6_VirtualMachineClassInstance(src, dst, nil)
}

// ConvertFrom converts the hub version to this VirtualMachineClassInstance.
func (dst *VirtualMachineClassInstance) ConvertFrom(srcRaw ctrlconversion.Hub) error {
	src := srcRaw.(*vmopv1.VirtualMachineClassInstance)
	return Convert_v1alpha6_VirtualMachineClassInstance_To_v1alpha4_VirtualMachineClassInstance(src, dst, nil)
}

// Convert_v1alpha4_VirtualMachineClassInstance_To_v1alpha6_VirtualMachineClassInstance restores the immutable class snapshot.
func Convert_v1alpha4_VirtualMachineClassInstance_To_v1alpha6_VirtualMachineClassInstance(in *VirtualMachineClassInstance, out *vmopv1.VirtualMachineClassInstance, s apiconversion.Scope) error {
	if err := autoConvert_v1alpha4_VirtualMachineClassInstance_To_v1alpha6_VirtualMachineClassInstance(in, out, s); err != nil {
		return err
	}
	if err := vmopv1.RestoreClassInstanceConversionData(&in.ObjectMeta, out,
		Convert_v1alpha6_VirtualMachineClassSpec_To_v1alpha4_VirtualMachineClassSpec,
		Convert_v1alpha4_VirtualMachineClassSpec_To_v1alpha6_VirtualMachineClassSpec, s); err != nil {
		return err
	}
	vmopv1.ApplyClassCPUCores(&out.Spec.VirtualMachineClassSpec, &out.ObjectMeta,
		in.Spec.VirtualMachineClassSpec.Policies.Resources.Requests.Cpu, in.Spec.VirtualMachineClassSpec.Policies.Resources.Limits.Cpu)
	requests, limits := in.Spec.VirtualMachineClassSpec.Policies.Resources.Requests, in.Spec.VirtualMachineClassSpec.Policies.Resources.Limits
	vmopv1.ApplyClassAllocations(&out.Spec.VirtualMachineClassSpec, &out.ObjectMeta, in.Spec.ConfigSpec,
		vmopv1.ClassLegacyAllocation{Request: &requests.Cpu, Limit: &limits.Cpu},
		vmopv1.ClassLegacyAllocation{Request: &requests.Memory, Limit: &limits.Memory})
	return nil
}

// Convert_v1alpha6_VirtualMachineClassInstance_To_v1alpha4_VirtualMachineClassInstance preserves the immutable class snapshot.
func Convert_v1alpha6_VirtualMachineClassInstance_To_v1alpha4_VirtualMachineClassInstance(in *vmopv1.VirtualMachineClassInstance, out *VirtualMachineClassInstance, s apiconversion.Scope) error {
	if err := autoConvert_v1alpha6_VirtualMachineClassInstance_To_v1alpha4_VirtualMachineClassInstance(in, out, s); err != nil {
		return err
	}
	out.Spec.VirtualMachineClassSpec.Policies.Resources.Requests.Cpu, out.Spec.VirtualMachineClassSpec.Policies.Resources.Limits.Cpu = vmopv1.ProjectClassCPUCores(&in.Spec.VirtualMachineClassSpec, in.Annotations)
	requests, limits := &out.Spec.VirtualMachineClassSpec.Policies.Resources.Requests, &out.Spec.VirtualMachineClassSpec.Policies.Resources.Limits
	vmopv1.ProjectClassAllocations(&in.Spec.VirtualMachineClassSpec, in.Annotations, &out.Spec.ConfigSpec,
		vmopv1.ClassLegacyAllocation{Request: &requests.Cpu, Limit: &limits.Cpu},
		vmopv1.ClassLegacyAllocation{Request: &requests.Memory, Limit: &limits.Memory})
	return vmopv1.PreserveClassInstanceConversionData(in, &out.ObjectMeta)
}
