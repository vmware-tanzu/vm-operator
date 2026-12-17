// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass

import (
	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// Resolve returns the sections of the zone status of a class with the given
// spec in a zone with the given bound, and how they differ from the spec.
// Name and Conditions are not set.
//
// A field the class does not list is omitted when the class's unlisted field
// policy is Deny. When it is Allow, the field is limited by the zone alone:
// a section with no zone limit is shown as {}, and the device lists and the
// NUMA node IDs list what the zone has.
//
// extraConfig is never shown, because its keys are not a finite list.
//
// To narrow by a parent class (Milestone 2), resolve the parent first and
// narrow the class by the parent's sections the same way it is narrowed by
// the zone.
func Resolve(
	spec *vmopv1.VirtualMachineClassSpec,
	b Bound) (vmopv1.VirtualMachineClassZoneStatus, ComplianceIssues) {

	var (
		z      vmopv1.VirtualMachineClassZoneStatus
		issues ComplianceIssues
		allow  = spec.UnlistedFieldPolicy == vmopv1.UnlistedFieldPolicyAllow
	)

	z.CPU = resolveQuantity("cpu", spec.CPU, b.MaxCPUs, allow, &issues)
	z.Memory = resolveQuantity("memory", spec.Memory, b.MaxMemory, allow, &issues)
	z.Hardware = resolveHardware(&spec.Hardware, b, allow, &issues)
	z.Network = resolveNetwork(&spec.Network, allow)
	z.Resources = resolveResources(&spec.Resources, z.CPU, b, allow, &issues)
	z.Advanced = resolveAdvanced(spec.Advanced, b, allow, &issues)
	z.CPUAdvanced = spec.CPUAdvanced.DeepCopy()
	z.MemoryAdvanced = spec.MemoryAdvanced.DeepCopy()
	z.ReservedProfileName = spec.ReservedProfileName.DeepCopy()

	if allow {
		if z.CPUAdvanced == nil {
			z.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{}
		}
		if z.MemoryAdvanced == nil {
			z.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{}
		}
		if z.ReservedProfileName == nil {
			z.ReservedProfileName = &vmopv1.EnumPolicy{}
		}
	}

	return z, issues
}

// resolveQuantity narrows a listed range by hi. An unlisted range under Allow
// is shown as {}, because a range with a max and no default is not valid.
func resolveQuantity(
	field string,
	r *vmopv1.ResourceQuantityRange,
	hi *resource.Quantity,
	allow bool,
	issues *ComplianceIssues) *vmopv1.ResourceQuantityRange {

	if r == nil {
		if allow {
			return &vmopv1.ResourceQuantityRange{}
		}
		return nil
	}
	return NarrowQuantityRange(field, r, hi, issues)
}

func resolveHardware(
	h *vmopv1.VirtualMachineClassHardware,
	b Bound,
	allow bool,
	issues *ComplianceIssues) *vmopv1.VirtualMachineClassHardware {

	out := &vmopv1.VirtualMachineClassHardware{
		InstanceStorage: *h.InstanceStorage.DeepCopy(),
	}

	vgpus := h.VGPUs
	if vgpus == nil && allow {
		vgpus = &vmopv1.VGPUDeviceListPolicy{}
	}
	out.VGPUs = NarrowVGPUs("hardware.vGPUs", vgpus, b.VGPUProfiles, issues)

	devices := h.DynamicDirectPathIODevices
	if devices == nil && allow {
		devices = &vmopv1.DynamicDirectPathIODeviceListPolicy{}
	}
	out.DynamicDirectPathIODevices = NarrowDirectPathIODevices(
		"hardware.dynamicDirectPathIODevices", devices, b.DirectPathIODevices, issues)

	switch {
	case h.Version != nil:
		out.Version = NarrowIntRange("hardware.version", h.Version, b.MaxHardwareVersion, issues)
	case allow:
		out.Version = &vmopv1.IntRange{}
	}

	if !allow && out.VGPUs == nil && out.DynamicDirectPathIODevices == nil &&
		out.Version == nil && len(out.InstanceStorage.Volumes) == 0 &&
		out.InstanceStorage.StorageClass == "" {
		return nil
	}
	return out
}

func resolveNetwork(
	n *vmopv1.VirtualMachineClassNetwork,
	allow bool) *vmopv1.VirtualMachineClassNetwork {

	if n.Interfaces == nil && !allow {
		return nil
	}
	return n.DeepCopy()
}

func resolveResources(
	r *vmopv1.VirtualMachineClassResources,
	cpu *vmopv1.ResourceQuantityRange,
	b Bound,
	allow bool,
	issues *ComplianceIssues) *vmopv1.VirtualMachineClassResources {

	out := &vmopv1.VirtualMachineClassResources{
		Limits: *r.Limits.DeepCopy(),
	}
	out.Requests.Memory = r.Requests.Memory.DeepCopy()

	// A VM cannot reserve more CPU than its vCPUs on the slowest host.
	var hiMHz, defaultHiMHz int64
	if b.MinHostCPUMHz > 0 && cpu != nil {
		if cpu.Max != nil {
			hiMHz = cpu.Max.Value() * b.MinHostCPUMHz
		}
		if cpu.Default != nil {
			defaultHiMHz = cpu.Default.Value() * b.MinHostCPUMHz
		}
	}
	out.Requests.CPUFrequency = NarrowCPUFrequencyRange(
		"resources.requests.cpuFrequency", r.Requests.CPUFrequency,
		hiMHz, defaultHiMHz, issues)

	if !allow && out.Requests.CPUFrequency == nil && out.Requests.Memory == nil &&
		out.Limits.CPUFrequency == nil && out.Limits.Memory == nil {
		return nil
	}
	return out
}

func resolveAdvanced(
	a *vmopv1.VirtualMachineClassAdvancedPolicy,
	b Bound,
	allow bool,
	issues *ComplianceIssues) *vmopv1.VirtualMachineClassAdvancedPolicy {

	if a == nil {
		if !allow {
			return nil
		}
		a = &vmopv1.VirtualMachineClassAdvancedPolicy{}
	}

	out := a.DeepCopy()
	out.ExtraConfig = nil

	pnuma := a.PNUMANodeAffinity
	if pnuma == nil && allow {
		pnuma = &vmopv1.Int32ListPolicy{}
	}
	out.PNUMANodeAffinity = NarrowInt32List(
		"advanced.pnumaNodeAffinity", pnuma, b.MaxHostNumaNodes, issues)

	// A section that only listed extraConfig is not listed for the status.
	if !allow && *out == (vmopv1.VirtualMachineClassAdvancedPolicy{}) {
		return nil
	}
	return out
}
