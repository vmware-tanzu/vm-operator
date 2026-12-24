// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	apiconversion "k8s.io/apimachinery/pkg/conversion"
	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"

	"github.com/vmware-tanzu/vm-operator/api/utilconversion"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

func Convert_v1alpha6_VirtualMachineNetworkSpec_To_v1alpha5_VirtualMachineNetworkSpec(
	in *vmopv1.VirtualMachineNetworkSpec, out *VirtualMachineNetworkSpec, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineNetworkSpec_To_v1alpha5_VirtualMachineNetworkSpec(in, out, s)
}

// Convert_v1alpha6_VirtualMachineStatus_To_v1alpha5_VirtualMachineStatus drops fields that do
// not exist in v1alpha5; they are fully restored via dst.Status = restored.Status in ConvertTo.
func Convert_v1alpha6_VirtualMachineStatus_To_v1alpha5_VirtualMachineStatus(
	in *vmopv1.VirtualMachineStatus, out *VirtualMachineStatus, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineStatus_To_v1alpha5_VirtualMachineStatus(in, out, s)
}

// Convert_v1alpha6_VirtualMachineProviderStatus_To_v1alpha5_VirtualMachineProviderStatus drops
// HostID, which does not exist in v1alpha5. It is restored with the rest of
// the status via dst.Status = restored.Status in ConvertTo.
func Convert_v1alpha6_VirtualMachineProviderStatus_To_v1alpha5_VirtualMachineProviderStatus(
	in *vmopv1.VirtualMachineProviderStatus, out *VirtualMachineProviderStatus, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineProviderStatus_To_v1alpha5_VirtualMachineProviderStatus(in, out, s)
}

// Convert_v1alpha6_VirtualMachineNetworkInterfaceStatus_To_v1alpha5_VirtualMachineNetworkInterfaceStatus drops
// fields that do not exist in v1alpha5 (VNUMANodeID, VMXNet3).
func Convert_v1alpha6_VirtualMachineNetworkInterfaceStatus_To_v1alpha5_VirtualMachineNetworkInterfaceStatus(
	in *vmopv1.VirtualMachineNetworkInterfaceStatus, out *VirtualMachineNetworkInterfaceStatus, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineNetworkInterfaceStatus_To_v1alpha5_VirtualMachineNetworkInterfaceStatus(in, out, s)
}

// Convert_v1alpha6_VirtualMachineVolumeStatus_To_v1alpha5_VirtualMachineVolumeStatus drops
// ProvisioningMode, which does not exist in v1alpha5.
func Convert_v1alpha6_VirtualMachineVolumeStatus_To_v1alpha5_VirtualMachineVolumeStatus(
	in *vmopv1.VirtualMachineVolumeStatus, out *VirtualMachineVolumeStatus, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineVolumeStatus_To_v1alpha5_VirtualMachineVolumeStatus(in, out, s)
}

// Convert_v1alpha6_VMAffinitySpec_To_v1alpha5_VMAffinitySpec drops fields
// that do not exist in v1alpha5; they are preserved via MarshalSpecStatus on
// ConvertFrom.
func Convert_v1alpha6_VMAffinitySpec_To_v1alpha5_VMAffinitySpec(
	in *vmopv1.VMAffinitySpec, out *VMAffinitySpec, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VMAffinitySpec_To_v1alpha5_VMAffinitySpec(in, out, s)
}

// Convert_v1alpha6_VMAntiAffinitySpec_To_v1alpha5_VMAntiAffinitySpec drops
// fields that do not exist in v1alpha5; they are preserved via MarshalSpecStatus on
// ConvertFrom.
func Convert_v1alpha6_VMAntiAffinitySpec_To_v1alpha5_VMAntiAffinitySpec(
	in *vmopv1.VMAntiAffinitySpec, out *VMAntiAffinitySpec, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VMAntiAffinitySpec_To_v1alpha5_VMAntiAffinitySpec(in, out, s)
}

// Convert_v1alpha6_VirtualMachineAdvancedSpec_To_v1alpha5_VirtualMachineAdvancedSpec drops
// fields that do not exist in v1alpha5; they are preserved via MarshalSpecStatus on ConvertFrom.
func Convert_v1alpha6_VirtualMachineAdvancedSpec_To_v1alpha5_VirtualMachineAdvancedSpec(
	in *vmopv1.VirtualMachineAdvancedSpec, out *VirtualMachineAdvancedSpec, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineAdvancedSpec_To_v1alpha5_VirtualMachineAdvancedSpec(in, out, s)
}

// Convert_v1alpha6_VirtualMachineNetworkInterfaceSpec_To_v1alpha5_VirtualMachineNetworkInterfaceSpec drops
// fields that do not exist in v1alpha5; they are preserved via MarshalSpecStatus on ConvertFrom.
func Convert_v1alpha6_VirtualMachineNetworkInterfaceSpec_To_v1alpha5_VirtualMachineNetworkInterfaceSpec(
	in *vmopv1.VirtualMachineNetworkInterfaceSpec, out *VirtualMachineNetworkInterfaceSpec, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineNetworkInterfaceSpec_To_v1alpha5_VirtualMachineNetworkInterfaceSpec(in, out, s)
}

// Convert_v1alpha5_VirtualMachineNetworkInterfaceSpec_To_v1alpha6_VirtualMachineNetworkInterfaceSpec converts
// the spoke type to the hub. The auto-generated conversion maps spoke false to hub &false via
// Convert_bool_To_Pointer_bool; we override to map false→nil so that a spoke user who never set
// DHCP4/6 round-trips back to hub nil rather than &false.
func Convert_v1alpha5_VirtualMachineNetworkInterfaceSpec_To_v1alpha6_VirtualMachineNetworkInterfaceSpec(
	in *VirtualMachineNetworkInterfaceSpec, out *vmopv1.VirtualMachineNetworkInterfaceSpec, s apiconversion.Scope) error {

	if err := autoConvert_v1alpha5_VirtualMachineNetworkInterfaceSpec_To_v1alpha6_VirtualMachineNetworkInterfaceSpec(in, out, s); err != nil {
		return err
	}
	// autoConvert maps false → &false; remap to nil so old-version false ≡ hub nil.
	if out.DHCP4 != nil && !*out.DHCP4 {
		out.DHCP4 = nil
	}
	if out.DHCP6 != nil && !*out.DHCP6 {
		out.DHCP6 = nil
	}
	return nil
}

func restore_v1alpha6_VirtualMachineAdvanced(dst, src *vmopv1.VirtualMachine) {
	adv := src.Spec.Advanced
	if adv == nil {
		return
	}

	if dst.Spec.Advanced == nil {
		dst.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{}
	}
	dst.Spec.Advanced.PreferHTEnabled = adv.PreferHTEnabled
	dst.Spec.Advanced.HugePages1GEnabled = adv.HugePages1GEnabled
	dst.Spec.Advanced.TimeTrackerLowLatencyEnabled = adv.TimeTrackerLowLatencyEnabled
	dst.Spec.Advanced.CPUAffinityExclusiveNoStatsEnabled = adv.CPUAffinityExclusiveNoStatsEnabled
	dst.Spec.Advanced.VMXSwapEnabled = adv.VMXSwapEnabled
	dst.Spec.Advanced.PNUMANodeAffinity = adv.PNUMANodeAffinity
	dst.Spec.Advanced.ExtraConfig = adv.ExtraConfig
}

func restore_v1alpha6_VirtualMachineNetworkInterfaces(dst, src *vmopv1.VirtualMachine) {
	if src.Spec.Network == nil || len(src.Spec.Network.Interfaces) == 0 {
		return
	}
	if dst.Spec.Network == nil || len(dst.Spec.Network.Interfaces) == 0 {
		return
	}
	srcByName := make(map[string]*vmopv1.VirtualMachineNetworkInterfaceSpec, len(src.Spec.Network.Interfaces))
	for i := range src.Spec.Network.Interfaces {
		srcByName[src.Spec.Network.Interfaces[i].Name] = &src.Spec.Network.Interfaces[i]
	}
	for i := range dst.Spec.Network.Interfaces {
		srcIface, ok := srcByName[dst.Spec.Network.Interfaces[i].Name]
		if !ok {
			continue
		}
		dstIface := &dst.Spec.Network.Interfaces[i]
		dstIface.ExternalRef = srcIface.ExternalRef
		dstIface.PortSettingName = srcIface.PortSettingName
		dstIface.IPAMModes = append([]corev1.IPFamily(nil), srcIface.IPAMModes...)
		dstIface.Type = srcIface.Type
		dstIface.VNUMANodeID = srcIface.VNUMANodeID
		// UnitNumber is restored by Name only: the hub being restored into was
		// built from a spoke that cannot carry this hub-only field, so its
		// value is always nil here and it must never join the match key.
		dstIface.UnitNumber = srcIface.UnitNumber
		dstIface.VMXNet3 = srcIface.VMXNet3
		dstIface.AdvancedProperties = srcIface.AdvancedProperties
		// DHCP4/DHCP6 ptr.To(false) is lost on down-conversion (bool false ≡ nil).
		// Restore it only when the basic conversion gave nil (spoke had zero value)
		// and the annotation recorded an explicit &false. If the spoke explicitly set
		// true (dst = &true), we keep the spoke's intent and do not overwrite.
		if dstIface.DHCP4 == nil && srcIface.DHCP4 != nil && !*srcIface.DHCP4 {
			dstIface.DHCP4 = srcIface.DHCP4
		}
		if dstIface.DHCP6 == nil && srcIface.DHCP6 != nil && !*srcIface.DHCP6 {
			dstIface.DHCP6 = srcIface.DHCP6
		}
	}
}

// Convert_v1alpha6_VirtualMachineCPUAllocationStatus_To_v1alpha5_VirtualMachineCPUAllocationStatus drops
// v1alpha6 fields that do not exist in v1alpha5; they are preserved via MarshalSpecStatus on ConvertFrom.
func Convert_v1alpha6_VirtualMachineCPUAllocationStatus_To_v1alpha5_VirtualMachineCPUAllocationStatus(
	in *vmopv1.VirtualMachineCPUAllocationStatus, out *VirtualMachineCPUAllocationStatus, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineCPUAllocationStatus_To_v1alpha5_VirtualMachineCPUAllocationStatus(in, out, s)
}

// Convert_v1alpha6_VirtualMachineMemoryAllocationStatus_To_v1alpha5_VirtualMachineMemoryAllocationStatus drops
// v1alpha6 fields that do not exist in v1alpha5; they are preserved via MarshalSpecStatus on ConvertFrom.
func Convert_v1alpha6_VirtualMachineMemoryAllocationStatus_To_v1alpha5_VirtualMachineMemoryAllocationStatus(
	in *vmopv1.VirtualMachineMemoryAllocationStatus, out *VirtualMachineMemoryAllocationStatus, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineMemoryAllocationStatus_To_v1alpha5_VirtualMachineMemoryAllocationStatus(in, out, s)
}

func Convert_v1alpha6_VirtualMachineBootstrapSpec_To_v1alpha5_VirtualMachineBootstrapSpec(
	in *vmopv1.VirtualMachineBootstrapSpec, out *VirtualMachineBootstrapSpec, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineBootstrapSpec_To_v1alpha5_VirtualMachineBootstrapSpec(in, out, s)
}

func Convert_v1alpha6_VirtualMachineSpec_To_v1alpha5_VirtualMachineSpec(
	in *vmopv1.VirtualMachineSpec, out *VirtualMachineSpec, s apiconversion.Scope) error {

	return autoConvert_v1alpha6_VirtualMachineSpec_To_v1alpha5_VirtualMachineSpec(in, out, s)
}

func restore_v1alpha6_VirtualMachineBootstrapDisabled(dst, src *vmopv1.VirtualMachine) {
	if bs := src.Spec.Bootstrap; bs != nil {
		if bs.Disabled {
			if dst.Spec.Bootstrap == nil {
				dst.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{}
			}
			dst.Spec.Bootstrap.Disabled = true
		}
	}
}

func restore_v1alpha6_VirtualMachineVolumeAttributesClassName(dst, src *vmopv1.VirtualMachine) {
	if src.Spec.VolumeAttributesClassName != "" {
		dst.Spec.VolumeAttributesClassName = src.Spec.VolumeAttributesClassName
	}
}

func restore_v1alpha6_VirtualMachineNetworkVLANs(dst, src *vmopv1.VirtualMachine) {
	if src.Spec.Network == nil || len(src.Spec.Network.VLANs) == 0 {
		return
	}

	if dst.Spec.Network == nil {
		dst.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
	}
	dst.Spec.Network.VLANs = src.Spec.Network.VLANs
}

func restore_v1alpha6_VirtualMachineHardwareDevices(dst, src *vmopv1.VirtualMachine) {
	if src.Spec.Hardware == nil {
		return
	}
	if len(src.Spec.Hardware.VGPUs) == 0 &&
		len(src.Spec.Hardware.DynamicDirectPathIODevices) == 0 {

		return
	}
	hw := src.Spec.Hardware.DeepCopy()
	if dst.Spec.Hardware == nil {
		dst.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
	}
	dst.Spec.Hardware.VGPUs = hw.VGPUs
	dst.Spec.Hardware.DynamicDirectPathIODevices = hw.DynamicDirectPathIODevices
}

func restore_v1alpha6_VirtualMachineResources(dst, src *vmopv1.VirtualMachine) {
	dst.Spec.CPU = src.Spec.CPU
	dst.Spec.Memory = src.Spec.Memory
	dst.Spec.Resources = src.Spec.Resources
}

func restore_v1alpha6_VirtualMachineCPUAdvanced(dst, src *vmopv1.VirtualMachine) {
	dst.Spec.CPUAdvanced = src.Spec.CPUAdvanced
}

func restore_v1alpha6_VirtualMachineMemoryAdvanced(dst, src *vmopv1.VirtualMachine) {
	dst.Spec.MemoryAdvanced = src.Spec.MemoryAdvanced
}

// restore_v1alpha6_VirtualMachineAffinityRequiredDuringExecution restores the
// RequiredDuringSchedulingRequiredDuringExecution field on VMAffinity and
// VMAntiAffinity, which does not exist in v1alpha5.
func restore_v1alpha6_VirtualMachineAffinityRequiredDuringExecution(dst, src *vmopv1.VirtualMachine) {
	if src.Spec.Affinity == nil {
		return
	}

	if a := src.Spec.Affinity.VMAffinity; a != nil && len(a.RequiredDuringSchedulingRequiredDuringExecution) > 0 {
		if dst.Spec.Affinity == nil {
			dst.Spec.Affinity = &vmopv1.AffinitySpec{}
		}
		if dst.Spec.Affinity.VMAffinity == nil {
			dst.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{}
		}
		dst.Spec.Affinity.VMAffinity.RequiredDuringSchedulingRequiredDuringExecution =
			a.RequiredDuringSchedulingRequiredDuringExecution
	}

	if a := src.Spec.Affinity.VMAntiAffinity; a != nil && len(a.RequiredDuringSchedulingRequiredDuringExecution) > 0 {
		if dst.Spec.Affinity == nil {
			dst.Spec.Affinity = &vmopv1.AffinitySpec{}
		}
		if dst.Spec.Affinity.VMAntiAffinity == nil {
			dst.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{}
		}
		dst.Spec.Affinity.VMAntiAffinity.RequiredDuringSchedulingRequiredDuringExecution =
			a.RequiredDuringSchedulingRequiredDuringExecution
	}
}

// ConvertTo converts this VirtualMachine to the Hub version.
func (src *VirtualMachine) ConvertTo(dstRaw ctrlconversion.Hub) error {
	dst := dstRaw.(*vmopv1.VirtualMachine)
	if err := Convert_v1alpha5_VirtualMachine_To_v1alpha6_VirtualMachine(src, dst, nil); err != nil {
		return err
	}

	// Manually restore data.
	restored := &vmopv1.VirtualMachine{}
	if ok, err := utilconversion.UnmarshalData(src, restored); err != nil || !ok {
		return err
	}

	// BEGIN RESTORE

	dst.Spec.ReservedProfileName = restored.Spec.ReservedProfileName

	restore_v1alpha6_VirtualMachineBootstrapDisabled(dst, restored)
	restore_v1alpha6_VirtualMachineVolumeAttributesClassName(dst, restored)
	restore_v1alpha6_VirtualMachineNetworkVLANs(dst, restored)
	restore_v1alpha6_VirtualMachineAdvanced(dst, restored)
	restore_v1alpha6_VirtualMachineNetworkInterfaces(dst, restored)
	restore_v1alpha6_VirtualMachineResources(dst, restored)
	restore_v1alpha6_VirtualMachineCPUAdvanced(dst, restored)
	restore_v1alpha6_VirtualMachineMemoryAdvanced(dst, restored)
	restore_v1alpha6_VirtualMachineAffinityRequiredDuringExecution(dst, restored)

	restore_v1alpha6_VirtualMachineHardwareDevices(dst, restored)

	// END RESTORE

	dst.Status = restored.Status

	return nil
}

// These fields use the hub's JSON names so that older readers can restore
// the annotation. Keep this projection in sync with ConvertTo above.
type preservedVMSpec struct {
	ReservedProfileName       *string                                  `json:"reservedProfileName,omitempty"`
	Affinity                  *vmopv1.AffinitySpec                     `json:"affinity,omitempty"`
	VolumeAttributesClassName string                                   `json:"volumeAttributesClassName,omitempty"`
	Bootstrap                 *vmopv1.VirtualMachineBootstrapSpec      `json:"bootstrap,omitempty"`
	Network                   *vmopv1.VirtualMachineNetworkSpec        `json:"network,omitempty"`
	Advanced                  *vmopv1.VirtualMachineAdvancedSpec       `json:"advanced,omitempty"`
	Hardware                  *vmopv1.VirtualMachineHardwareSpec       `json:"hardware,omitempty"`
	CPU                       *resource.Quantity                       `json:"cpu,omitempty"`
	Memory                    *resource.Quantity                       `json:"memory,omitempty"`
	Resources                 *vmopv1.VirtualMachineResourcesSpec      `json:"resources,omitempty"`
	CPUAdvanced               *vmopv1.VirtualMachineCPUAdvancedSpec    `json:"cpuAdvanced,omitempty"`
	MemoryAdvanced            *vmopv1.VirtualMachineMemoryAdvancedSpec `json:"memoryAdvanced,omitempty"`
}

func preserveVMSpec(src *vmopv1.VirtualMachine) *preservedVMSpec {
	// Reuse the restore logic to select nested fields shared with v1alpha5.
	var saved vmopv1.VirtualMachine
	restore_v1alpha6_VirtualMachineAdvanced(&saved, src)
	restore_v1alpha6_VirtualMachineAffinityRequiredDuringExecution(&saved, src)
	restore_v1alpha6_VirtualMachineBootstrapDisabled(&saved, src)
	s := &src.Spec
	spec := &preservedVMSpec{
		ReservedProfileName:       s.ReservedProfileName,
		Affinity:                  saved.Spec.Affinity,
		VolumeAttributesClassName: s.VolumeAttributesClassName,
		Bootstrap:                 saved.Spec.Bootstrap,
		Network:                   s.Network,
		Advanced:                  saved.Spec.Advanced,
		CPU:                       s.CPU,
		Memory:                    s.Memory,
		Resources:                 s.Resources,
		CPUAdvanced:               s.CPUAdvanced,
		MemoryAdvanced:            s.MemoryAdvanced,
	}
	if hw := s.Hardware; hw != nil && (len(hw.VGPUs) > 0 || len(hw.DynamicDirectPathIODevices) > 0) {
		spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
			VGPUs:                      hw.VGPUs,
			DynamicDirectPathIODevices: hw.DynamicDirectPathIODevices,
		}
	}
	return spec
}

// ConvertFrom converts the hub version to this VirtualMachine.
func (dst *VirtualMachine) ConvertFrom(srcRaw ctrlconversion.Hub) error {
	src := srcRaw.(*vmopv1.VirtualMachine)
	if err := Convert_v1alpha6_VirtualMachine_To_v1alpha5_VirtualMachine(src, dst, nil); err != nil {
		return err
	}

	// ConvertTo replaces the entire status but restores only selected spec fields.
	return utilconversion.MarshalSpecStatus(src.TypeMeta, preserveVMSpec(src), &src.Status, dst)
}

// ConvertTo converts this VirtualMachineList to the Hub version.
func (src *VirtualMachineList) ConvertTo(dstRaw ctrlconversion.Hub) error {
	dst := dstRaw.(*vmopv1.VirtualMachineList)
	return Convert_v1alpha5_VirtualMachineList_To_v1alpha6_VirtualMachineList(src, dst, nil)
}

// ConvertFrom converts the hub version to this VirtualMachineList.
func (dst *VirtualMachineList) ConvertFrom(srcRaw ctrlconversion.Hub) error {
	src := srcRaw.(*vmopv1.VirtualMachineList)
	return Convert_v1alpha6_VirtualMachineList_To_v1alpha5_VirtualMachineList(src, dst, nil)
}

// Convert_v1alpha6_VirtualMachineHardwareSpec_To_v1alpha5_VirtualMachineHardwareSpec drops
// hub-only fields, which ConvertTo restores from the conversion annotation.
func Convert_v1alpha6_VirtualMachineHardwareSpec_To_v1alpha5_VirtualMachineHardwareSpec(
	in *vmopv1.VirtualMachineHardwareSpec, out *VirtualMachineHardwareSpec, s apiconversion.Scope) error {
	return autoConvert_v1alpha6_VirtualMachineHardwareSpec_To_v1alpha5_VirtualMachineHardwareSpec(in, out, s)
}

// Convert_v1alpha6_VirtualMachineHardwareStatus_To_v1alpha5_VirtualMachineHardwareStatus drops
// hub-only fields, which ConvertTo restores from the conversion annotation.
func Convert_v1alpha6_VirtualMachineHardwareStatus_To_v1alpha5_VirtualMachineHardwareStatus(
	in *vmopv1.VirtualMachineHardwareStatus, out *VirtualMachineHardwareStatus, s apiconversion.Scope) error {
	return autoConvert_v1alpha6_VirtualMachineHardwareStatus_To_v1alpha5_VirtualMachineHardwareStatus(in, out, s)
}
