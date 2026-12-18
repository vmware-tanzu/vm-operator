// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass

import (
	"cmp"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
)

// Zone is what is known about one zone the class covers.
type Zone struct {
	// Name is the name of the zone.
	Name string

	// NotReady explains why the zone's hardware cannot be read yet, for
	// example a cluster with no ready ConfigTarget. Empty when it can.
	NotReady string

	// ConfigTargets are the ConfigTarget objects of the zone's clusters.
	ConfigTargets []vimv1.ConfigTarget
}

// SetStatus sets the zones and the Ready condition of the class from the
// zones it covers, and sets status.observedGeneration. Conditions keep their
// last transition time when their state does not change.
func SetStatus(class *vmopv1.VirtualMachineClass, zones []Zone) {
	old := map[string][]metav1.Condition{}
	for _, z := range class.Status.Zones {
		old[z.Name] = z.Conditions
	}

	var (
		out      = make([]vmopv1.VirtualMachineClassZoneStatus, 0, len(zones))
		notReady []string
	)
	for _, zone := range zones {
		z := zoneStatus(&class.Spec, zone, old[zone.Name], class.Generation)
		if zone.NotReady != "" {
			notReady = append(notReady, zone.Name)
		}
		out = append(out, z)
	}
	slices.SortFunc(out, func(a, b vmopv1.VirtualMachineClassZoneStatus) int {
		return cmp.Compare(a.Name, b.Name)
	})
	slices.Sort(notReady)

	if len(out) == 0 {
		out = nil
	}
	class.Status.Zones = out
	class.Status.ObservedGeneration = class.Generation

	var c *metav1.Condition
	if len(notReady) > 0 {
		c = pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonZonesNotReady,
			"the class is not available in zones: %s",
			strings.Join(notReady, ", "))
	} else {
		c = pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionReady)
	}
	c.ObservedGeneration = class.Generation
	class.Status.Conditions = pkgcond.Conditions(class.Status.Conditions).Set(c)
}

// SetEvaluationFailed marks the class not ready because it cannot be
// evaluated. The zones and status.observedGeneration are not changed, so the
// zones still describe the generation that observedGeneration names.
func SetEvaluationFailed(class *vmopv1.VirtualMachineClass, err error) {
	c := pkgcond.FalseCondition(
		vmopv1.VirtualMachineClassConditionReady,
		vmopv1.VirtualMachineClassReasonEvaluationFailed,
		"%s", err.Error())
	c.ObservedGeneration = class.Generation
	class.Status.Conditions = pkgcond.Conditions(class.Status.Conditions).Set(c)
}

func zoneStatus(
	spec *vmopv1.VirtualMachineClassSpec,
	zone Zone,
	oldConditions []metav1.Condition,
	generation int64) vmopv1.VirtualMachineClassZoneStatus {

	var (
		z     vmopv1.VirtualMachineClassZoneStatus
		conds = pkgcond.Conditions(slices.Clone(oldConditions))
	)

	set := func(c *metav1.Condition) {
		c.ObservedGeneration = generation
		conds = conds.Set(c)
	}

	if zone.NotReady != "" {
		set(pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonZoneNotReady,
			"%s", zone.NotReady))
		conds = conds.Delete(vmopv1.VirtualMachineClassConditionCompatible)
	} else {
		out, issues := IntersectZone(spec, zone.ConfigTargets)
		z = zoneSections(&out)

		set(pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionReady))
		switch {
		case len(issues.NotCompliant) > 0:
			set(pkgcond.FalseCondition(
				vmopv1.VirtualMachineClassConditionCompatible,
				vmopv1.VirtualMachineClassReasonNotCompliant,
				"%s", issues.Message()))
		case len(issues.Narrowed) > 0:
			set(pkgcond.FalseCondition(
				vmopv1.VirtualMachineClassConditionCompatible,
				vmopv1.VirtualMachineClassReasonNarrowed,
				"%s", issues.Message()))
		default:
			set(pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionCompatible))
		}
	}

	z.Name = zone.Name
	if len(conds) > 0 {
		z.Conditions = conds
	}
	return z
}

// zoneSections returns the status sections of an intersected spec. A section
// with nothing listed is omitted, and extraConfig is never shown, because its
// keys are not a finite list.
func zoneSections(s *vmopv1.VirtualMachineClassSpec) vmopv1.VirtualMachineClassZoneStatus {
	z := vmopv1.VirtualMachineClassZoneStatus{
		CPU:                 s.CPU,
		Memory:              s.Memory,
		CPUAdvanced:         s.CPUAdvanced,
		MemoryAdvanced:      s.MemoryAdvanced,
		ReservedProfileName: s.ReservedProfileName,
	}

	if h := s.Hardware; h.VGPUs != nil || h.DynamicDirectPathIODevices != nil ||
		h.Version != nil || h.InstanceStorage.StorageClass != "" ||
		len(h.InstanceStorage.Volumes) > 0 {
		z.Hardware = &h
	}
	if s.Network.Interfaces != nil {
		n := s.Network
		z.Network = &n
	}
	if r := s.Resources; r.Requests.CPUFrequency != nil || r.Requests.Memory != nil ||
		r.Limits.CPUFrequency != nil || r.Limits.Memory != nil {
		z.Resources = &r
	}
	if s.Advanced != nil {
		a := *s.Advanced
		a.ExtraConfig = nil
		if a != (vmopv1.VirtualMachineClassAdvancedPolicy{}) {
			z.Advanced = &a
		}
	}
	return z
}
