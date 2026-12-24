// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5

import (
	"k8s.io/apimachinery/pkg/api/resource"
	apiconversion "k8s.io/apimachinery/pkg/conversion"

	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// ConvertTo converts this VirtualMachineClass to the Hub version.
func (src *VirtualMachineClass) ConvertTo(dstRaw ctrlconversion.Hub) error {
	dst := dstRaw.(*vmopv1.VirtualMachineClass)
	return Convert_v1alpha5_VirtualMachineClass_To_v1alpha6_VirtualMachineClass(src, dst, nil)
}

// ConvertFrom converts the hub version to this VirtualMachineClass.
func (dst *VirtualMachineClass) ConvertFrom(srcRaw ctrlconversion.Hub) error {
	src := srcRaw.(*vmopv1.VirtualMachineClass)
	return Convert_v1alpha6_VirtualMachineClass_To_v1alpha5_VirtualMachineClass(src, dst, nil)
}

// ConvertTo converts this VirtualMachineClassList to the Hub version.
func (src *VirtualMachineClassList) ConvertTo(dstRaw ctrlconversion.Hub) error {
	dst := dstRaw.(*vmopv1.VirtualMachineClassList)
	return Convert_v1alpha5_VirtualMachineClassList_To_v1alpha6_VirtualMachineClassList(src, dst, nil)
}

// ConvertFrom converts the hub version to this VirtualMachineClassList.
func (dst *VirtualMachineClassList) ConvertFrom(srcRaw ctrlconversion.Hub) error {
	src := srcRaw.(*vmopv1.VirtualMachineClassList)
	return Convert_v1alpha6_VirtualMachineClassList_To_v1alpha5_VirtualMachineClassList(src, dst, nil)
}

// Convert_v1alpha5_VirtualMachineClass_To_v1alpha6_VirtualMachineClass converts a class and restores preserved policies.
func Convert_v1alpha5_VirtualMachineClass_To_v1alpha6_VirtualMachineClass(in *VirtualMachineClass, out *vmopv1.VirtualMachineClass, s apiconversion.Scope) error {
	if err := autoConvert_v1alpha5_VirtualMachineClass_To_v1alpha6_VirtualMachineClass(in, out, s); err != nil {
		return err
	}
	if err := vmopv1.RestoreClassConversionData(&in.ObjectMeta, out,
		Convert_v1alpha6_VirtualMachineClassSpec_To_v1alpha5_VirtualMachineClassSpec,
		Convert_v1alpha5_VirtualMachineClassSpec_To_v1alpha6_VirtualMachineClassSpec, s); err != nil {
		return err
	}
	vmopv1.ApplyClassCPUCores(&out.Spec, &out.ObjectMeta,
		in.Spec.Policies.Resources.Requests.Cpu, in.Spec.Policies.Resources.Limits.Cpu)
	requests, limits := in.Spec.Policies.Resources.Requests, in.Spec.Policies.Resources.Limits
	vmopv1.ApplyClassAllocations(&out.Spec, &out.ObjectMeta, in.Spec.ConfigSpec,
		vmopv1.ClassLegacyAllocation{Request: &requests.Cpu, Limit: &limits.Cpu},
		vmopv1.ClassLegacyAllocation{Request: &requests.Memory, Limit: &limits.Memory})
	return nil
}

// Convert_v1alpha6_VirtualMachineClass_To_v1alpha5_VirtualMachineClass preserves policies that this API cannot express.
func Convert_v1alpha6_VirtualMachineClass_To_v1alpha5_VirtualMachineClass(in *vmopv1.VirtualMachineClass, out *VirtualMachineClass, s apiconversion.Scope) error {
	if err := autoConvert_v1alpha6_VirtualMachineClass_To_v1alpha5_VirtualMachineClass(in, out, s); err != nil {
		return err
	}
	out.Spec.Policies.Resources.Requests.Cpu, out.Spec.Policies.Resources.Limits.Cpu = vmopv1.ProjectClassCPUCores(&in.Spec, in.Annotations)
	requests, limits := &out.Spec.Policies.Resources.Requests, &out.Spec.Policies.Resources.Limits
	vmopv1.ProjectClassAllocations(&in.Spec, in.Annotations, &out.Spec.ConfigSpec,
		vmopv1.ClassLegacyAllocation{Request: &requests.Cpu, Limit: &limits.Cpu},
		vmopv1.ClassLegacyAllocation{Request: &requests.Memory, Limit: &limits.Memory})
	return vmopv1.PreserveClassConversionData(in, &out.ObjectMeta)
}

// Convert_v1alpha5_VirtualMachineClassSpec_To_v1alpha6_VirtualMachineClassSpec converts legacy scalar presets to fixed policies.
func Convert_v1alpha5_VirtualMachineClassSpec_To_v1alpha6_VirtualMachineClassSpec(in *VirtualMachineClassSpec, out *vmopv1.VirtualMachineClassSpec, s apiconversion.Scope) error {
	if err := autoConvert_v1alpha5_VirtualMachineClassSpec_To_v1alpha6_VirtualMachineClassSpec(in, out, s); err != nil {
		return err
	}
	out.CPU = vmopv1.FixedClassResource(*resource.NewQuantity(in.Hardware.Cpus, resource.DecimalSI))
	out.Memory = vmopv1.FixedClassResource(in.Hardware.Memory)
	out.ReservedProfileName = vmopv1.FixedClassProfile(in.ReservedProfileID)
	if err := Convert_v1alpha5_VirtualMachineClassResources_To_v1alpha6_VirtualMachineClassResources(&in.Policies.Resources, &out.Resources, s); err != nil {
		return err
	}
	out.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
	// A v1alpha5 VM could set its own network interfaces, so a converted class
	// lists them with no bounds.
	out.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{}
	legacy := vmopv1.NewLegacyClassResourcesSet(
		in.Policies.Resources.Requests.Cpu, in.Policies.Resources.Limits.Cpu,
		in.Policies.Resources.Requests.Memory, in.Policies.Resources.Limits.Memory)
	if err := vmopv1.PromoteLegacyClassConfigSpec(out, legacy); err != nil {
		return err
	}
	// Promotion rebuilds the advanced presets from the ConfigSpec, so the
	// fields a v1alpha5 VM could set are listed after it.
	vmopv1.OpenReleasedClassFields(out)
	return nil
}

// Convert_v1alpha6_VirtualMachineClassSpec_To_v1alpha5_VirtualMachineClassSpec projects class defaults into legacy fields.
func Convert_v1alpha6_VirtualMachineClassSpec_To_v1alpha5_VirtualMachineClassSpec(in *vmopv1.VirtualMachineClassSpec, out *VirtualMachineClassSpec, s apiconversion.Scope) error {
	if err := autoConvert_v1alpha6_VirtualMachineClassSpec_To_v1alpha5_VirtualMachineClassSpec(in, out, s); err != nil {
		return err
	}
	cpu, memory := vmopv1.ClassResourceDefault(in.CPU), vmopv1.ClassResourceDefault(in.Memory)
	out.Hardware.Cpus = cpu.Value()
	out.Hardware.Memory = memory
	out.ReservedProfileID = vmopv1.ClassProfileDefault(in.ReservedProfileName)
	if err := Convert_v1alpha6_VirtualMachineClassResources_To_v1alpha5_VirtualMachineClassResources(&in.Resources, &out.Policies.Resources, s); err != nil {
		return err
	}
	out.ConfigSpec = vmopv1.ProjectClassConfigSpecForOlderAPI(in)
	vmopv1.ClearClassPolicyMemory(in, &out.Policies.Resources.Requests.Memory, &out.Policies.Resources.Limits.Memory)
	return nil
}

// Convert_v1alpha5_VirtualMachineClassHardware_To_v1alpha6_VirtualMachineClassHardware converts hardware presets; resources are moved by the spec conversion, the legacy device lists become the default of the device policies, and the instance storage becomes the default of the instance storage policy.
func Convert_v1alpha5_VirtualMachineClassHardware_To_v1alpha6_VirtualMachineClassHardware(in *VirtualMachineClassHardware, out *vmopv1.VirtualMachineClassHardware, s apiconversion.Scope) error {
	if err := autoConvert_v1alpha5_VirtualMachineClassHardware_To_v1alpha6_VirtualMachineClassHardware(in, out, s); err != nil {
		return err
	}
	vgpus, err := vmopv1.ConvertClassDevices(in.Devices.VGPUDevices, s, Convert_v1alpha5_VGPUDevice_To_v1alpha6_VGPUDevice)
	if err != nil {
		return err
	}
	out.VGPUs = vmopv1.ClassVGPUPolicy(vgpus)
	ddpio, err := vmopv1.ConvertClassDevices(in.Devices.DynamicDirectPathIODevices, s, Convert_v1alpha5_DynamicDirectPathIODevice_To_v1alpha6_DynamicDirectPathIODevice)
	if err != nil {
		return err
	}
	out.DynamicDirectPathIODevices = vmopv1.ClassDynamicDirectPathIOPolicy(ddpio)
	var is vmopv1.InstanceStorage
	if err := Convert_v1alpha5_InstanceStorage_To_v1alpha6_InstanceStorage(&in.InstanceStorage, &is, s); err != nil {
		return err
	}
	out.InstanceStorage = vmopv1.ClassInstanceStoragePolicy(is)
	return nil
}

// Convert_v1alpha6_VirtualMachineClassHardware_To_v1alpha5_VirtualMachineClassHardware converts hardware presets; resources are restored by the spec conversion, the default of the device policies becomes the legacy device lists, and the default of the instance storage policy becomes the instance storage.
func Convert_v1alpha6_VirtualMachineClassHardware_To_v1alpha5_VirtualMachineClassHardware(in *vmopv1.VirtualMachineClassHardware, out *VirtualMachineClassHardware, s apiconversion.Scope) error {
	if err := autoConvert_v1alpha6_VirtualMachineClassHardware_To_v1alpha5_VirtualMachineClassHardware(in, out, s); err != nil {
		return err
	}
	var err error
	if out.Devices.VGPUDevices, err = vmopv1.ConvertClassDevices(in.VGPUs.GetDefault(), s, Convert_v1alpha6_VGPUDevice_To_v1alpha5_VGPUDevice); err != nil {
		return err
	}
	out.Devices.DynamicDirectPathIODevices, err = vmopv1.ConvertClassDevices(in.DynamicDirectPathIODevices.GetDefault(), s, Convert_v1alpha6_DynamicDirectPathIODevice_To_v1alpha5_DynamicDirectPathIODevice)
	if err != nil {
		return err
	}
	is := in.InstanceStorage.GetDefault()
	return Convert_v1alpha6_InstanceStorage_To_v1alpha5_InstanceStorage(&is, &out.InstanceStorage, s)
}

// Convert_v1alpha6_VGPUDevice_To_v1alpha5_VGPUDevice drops the device name, which this API cannot express.
func Convert_v1alpha6_VGPUDevice_To_v1alpha5_VGPUDevice(in *vmopv1.VGPUDevice, out *VGPUDevice, s apiconversion.Scope) error {
	return autoConvert_v1alpha6_VGPUDevice_To_v1alpha5_VGPUDevice(in, out, s)
}

// Convert_v1alpha6_DynamicDirectPathIODevice_To_v1alpha5_DynamicDirectPathIODevice drops the device name, which this API cannot express.
func Convert_v1alpha6_DynamicDirectPathIODevice_To_v1alpha5_DynamicDirectPathIODevice(in *vmopv1.DynamicDirectPathIODevice, out *DynamicDirectPathIODevice, s apiconversion.Scope) error {
	return autoConvert_v1alpha6_DynamicDirectPathIODevice_To_v1alpha5_DynamicDirectPathIODevice(in, out, s)
}

// Convert_v1alpha5_VirtualMachineClassResources_To_v1alpha6_VirtualMachineClassResources converts legacy allocation quantities.
func Convert_v1alpha5_VirtualMachineClassResources_To_v1alpha6_VirtualMachineClassResources(in *VirtualMachineClassResources, out *vmopv1.VirtualMachineClassResources, s apiconversion.Scope) error {
	if err := Convert_v1alpha5_VirtualMachineResourceSpec_To_v1alpha6_VirtualMachineClassResourceSpec(&in.Requests, &out.Requests, s); err != nil {
		return err
	}
	out.Limits = vmopv1.VirtualMachineClassResourceSpec{
		CPUFrequency: vmopv1.LegacyClassCPULimit(in.Limits.Cpu),
		Memory:       vmopv1.LegacyClassLimit(in.Limits.Memory),
	}
	return nil
}

// Convert_v1alpha6_VirtualMachineClassResources_To_v1alpha5_VirtualMachineClassResources projects allocation defaults.
func Convert_v1alpha6_VirtualMachineClassResources_To_v1alpha5_VirtualMachineClassResources(in *vmopv1.VirtualMachineClassResources, out *VirtualMachineClassResources, s apiconversion.Scope) error {
	if err := Convert_v1alpha6_VirtualMachineClassResourceSpec_To_v1alpha5_VirtualMachineResourceSpec(&in.Requests, &out.Requests, s); err != nil {
		return err
	}
	out.Limits.Cpu = vmopv1.ClassCPULimitDefault(in.Limits.CPUFrequency)
	out.Limits.Memory = vmopv1.ClassLimitDefault(in.Limits.Memory)
	return nil
}

// Convert_v1alpha5_VirtualMachineResourceSpec_To_v1alpha6_VirtualMachineClassResourceSpec converts legacy allocations to fixed ranges, leaving zero or empty values unset.
func Convert_v1alpha5_VirtualMachineResourceSpec_To_v1alpha6_VirtualMachineClassResourceSpec(in *VirtualMachineResourceSpec, out *vmopv1.VirtualMachineClassResourceSpec, _ apiconversion.Scope) error {
	*out = vmopv1.VirtualMachineClassResourceSpec{
		Memory: vmopv1.LegacyClassAllocation(in.Memory),
	}
	return nil
}

// Convert_v1alpha6_VirtualMachineClassResourceSpec_To_v1alpha5_VirtualMachineResourceSpec projects allocation defaults.
func Convert_v1alpha6_VirtualMachineClassResourceSpec_To_v1alpha5_VirtualMachineResourceSpec(in *vmopv1.VirtualMachineClassResourceSpec, out *VirtualMachineResourceSpec, _ apiconversion.Scope) error {
	out.Memory = vmopv1.ClassResourceDefault(in.Memory)
	return nil
}

// Convert_v1alpha6_VirtualMachineClassStatus_To_v1alpha5_VirtualMachineClassStatus drops the status, since this version has no status fields.
func Convert_v1alpha6_VirtualMachineClassStatus_To_v1alpha5_VirtualMachineClassStatus(in *vmopv1.VirtualMachineClassStatus, out *VirtualMachineClassStatus, s apiconversion.Scope) error {
	return autoConvert_v1alpha6_VirtualMachineClassStatus_To_v1alpha5_VirtualMachineClassStatus(in, out, s)
}
