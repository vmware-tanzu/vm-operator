// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/util/validation/field"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

const (
	rangeNeedsDefaultMsg   = "a bounded range requires a default"
	allowedNeedsDefaultMsg = "a non-empty allowed list requires a default"
)

// validateRequiredDefaults checks that each range with a bound, and each enum
// with a non-empty allowed list, has a default. The schema does not have these
// rules, because the status of a VirtualMachineClassInventory uses the same
// types, and a merge of classes with different defaults has none.
//
// A field that is the same in old is not checked, so an update is not rejected
// for a value the class already had. On create, old is an empty spec.
func validateRequiredDefaults(spec, old *vmopv1.VirtualMachineClassSpec) field.ErrorList {
	var (
		errs field.ErrorList
		p    = field.NewPath("spec")
	)

	quantity := func(p *field.Path, r, old *vmopv1.ResourceQuantityRange) {
		if r != nil && !apiequality.Semantic.DeepEqual(r, old) {
			errs = append(errs, requireRangeDefault(p, r.Min, r.Max, r.Default)...)
		}
	}
	frequency := func(p *field.Path, r, old *vmopv1.CPUFrequencyRange) {
		if r != nil && !apiequality.Semantic.DeepEqual(r, old) {
			errs = append(errs, requireRangeDefault(p, r.Min, r.Max, r.Default)...)
		}
	}
	integer := func(p *field.Path, r, old *vmopv1.IntRange) {
		if r != nil && !apiequality.Semantic.DeepEqual(r, old) {
			errs = append(errs, requireRangeDefault(p, r.Min, r.Max, r.Default)...)
		}
	}
	enum := func(p *field.Path, e, old *vmopv1.EnumPolicy) {
		if e != nil && !apiequality.Semantic.DeepEqual(e, old) &&
			e.Allowed != nil && len(*e.Allowed) > 0 && e.Default == nil {

			errs = append(errs, field.Required(p.Child("default"), allowedNeedsDefaultMsg))
		}
	}

	quantity(p.Child("cpu"), spec.CPU, old.CPU)
	quantity(p.Child("memory"), spec.Memory, old.Memory)
	integer(p.Child("hardware", "version"), spec.Hardware.Version, old.Hardware.Version)

	resources := func(p *field.Path, r, old *vmopv1.VirtualMachineClassResourcePolicy) {
		frequency(p.Child("cpuFrequency"), r.CPUFrequency, old.CPUFrequency)
		quantity(p.Child("memory"), r.Memory, old.Memory)
	}
	resources(p.Child("resources", "requests"), &spec.Resources.Requests, &old.Resources.Requests)
	resources(p.Child("resources", "limits"), &spec.Resources.Limits, &old.Resources.Limits)

	if cpu := spec.CPUAdvanced; cpu != nil {
		oldCPU := old.CPUAdvanced
		if oldCPU == nil {
			oldCPU = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{}
		}
		p := p.Child("cpuAdvanced")
		if topology := cpu.Topology; topology != nil {
			oldTopology := oldCPU.Topology
			if oldTopology == nil {
				oldTopology = &vmopv1.VirtualMachineClassCPUTopologyPolicy{}
			}
			p := p.Child("topology")
			integer(p.Child("coresPerSocket"), topology.CoresPerSocket, oldTopology.CoresPerSocket)
			integer(p.Child("vnumaNodeCount"), topology.VNUMANodeCount, oldTopology.VNUMANodeCount)
		}
		enum(p.Child("latencySensitivity"), cpu.LatencySensitivity, oldCPU.LatencySensitivity)
	}

	enum(p.Child("reservedProfileName"), spec.ReservedProfileName, old.ReservedProfileName)

	return errs
}

func requireRangeDefault[T any](p *field.Path, minimum, maximum, def *T) field.ErrorList {
	if (minimum == nil && maximum == nil) || def != nil {
		return nil
	}
	return field.ErrorList{field.Required(p.Child("default"), rangeNeedsDefaultMsg)}
}
