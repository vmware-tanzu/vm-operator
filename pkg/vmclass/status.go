// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass

import (
	"cmp"
	"slices"
	"strings"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	"github.com/vmware-tanzu/vm-operator/pkg/vmclass/policy"
)

// Zone is what is known about one zone the class covers.
type Zone struct {
	// Name is the name of the zone.
	Name string

	// NotReady explains to the tenant why the zone's resources cannot be
	// read. It must not name hosts, clusters or ConfigTargets. Empty when
	// they can.
	NotReady string

	// ConfigTargets are the ConfigTarget objects of the zone's clusters.
	ConfigTargets []vimv1.ConfigTarget

	// ConfigOptions holds the status of the VirtualMachineConfigOptions
	// object of each hardware version that HardwareVersions returns for the
	// class and zone, by version. A version with no object is left out and
	// sets no limit.
	ConfigOptions map[int32]*vimv1.VirtualMachineConfigOptionsStatus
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
	class.Status.Conditions = setCondition(class.Status.Conditions, c, class.Generation)
}

// SetEvaluationFailed marks the class not ready because it cannot be
// evaluated. The message does not carry the error, which may name the
// infrastructure; the caller logs it. The zones and status.observedGeneration are not changed, so the
// zones still describe the generation that observedGeneration names.
func SetEvaluationFailed(class *vmopv1.VirtualMachineClass) {
	c := pkgcond.FalseCondition(
		vmopv1.VirtualMachineClassConditionReady,
		vmopv1.VirtualMachineClassReasonEvaluationFailed,
		"the class cannot be evaluated, retrying")
	class.Status.Conditions = setCondition(class.Status.Conditions, c, class.Generation)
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
		conds = setCondition(conds, c, generation)
	}

	if zone.NotReady != "" {
		set(pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonResourcesNotAvailable,
			"%s", zone.NotReady))
		conds = conds.Delete(vmopv1.VirtualMachineClassConditionCompatible)
	} else {
		out, issues := IntersectZone(spec, zone.ConfigTargets, zone.ConfigOptions)
		omitOpen(spec, &out)
		zp := ZonePolicy(zone.ConfigTargets)
		z = zoneSections(&out, &zp.Hardware)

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

// zoneSections returns the status sections of an intersected spec, with the
// device lists resolved to the zone's devices in zh. A section with nothing
// listed is omitted, and extraConfig is never shown, because its keys are
// not a finite list.
func zoneSections(
	s *vmopv1.VirtualMachineClassSpec,
	zh *vmopv1.VirtualMachineClassHardware) vmopv1.VirtualMachineClassZoneStatus {

	z := vmopv1.VirtualMachineClassZoneStatus{
		CPU:                 s.CPU,
		Memory:              s.Memory,
		CPUAdvanced:         s.CPUAdvanced,
		MemoryAdvanced:      s.MemoryAdvanced,
		ReservedProfileName: s.ReservedProfileName,
	}

	// IntersectZone has already reported the issues of the device lists, so
	// they are not reported again.
	var ignored policy.ComplianceIssues
	h := vmopv1.VirtualMachineClassZoneHardware{
		Version: s.Hardware.Version,
	}
	if s.Hardware.VGPUs != nil {
		h.VGPUs = policy.ResolveVGPUs("", s.Hardware.VGPUs, zh.VGPUs, &ignored)
	}
	if s.Hardware.DynamicDirectPathIODevices != nil {
		h.DynamicDirectPathIODevices = policy.ResolveDirectPathIODevices("",
			s.Hardware.DynamicDirectPathIODevices, zh.DynamicDirectPathIODevices, &ignored)
	}
	if h.VGPUs != nil || h.DynamicDirectPathIODevices != nil || h.Version != nil {
		z.Hardware = &h
	}
	if s.Network.Interfaces != nil {
		n := s.Network
		z.Network = &n
	}
	if r := s.Resources; r.Requests.CPUFrequency != nil || r.Requests.Memory != nil ||
		r.Limits.CPUFrequency != nil || r.Limits.Memory != nil || r.Shares != nil {
		z.Resources = &r
	}
	if a := s.Advanced; a != nil {
		za := vmopv1.VirtualMachineClassZoneAdvancedPolicy{
			PreferHTEnabled:                    a.PreferHTEnabled,
			HugePages1GEnabled:                 a.HugePages1GEnabled,
			TimeTrackerLowLatencyEnabled:       a.TimeTrackerLowLatencyEnabled,
			CPUAffinityExclusiveNoStatsEnabled: a.CPUAffinityExclusiveNoStatsEnabled,
			VMXSwapEnabled:                     a.VMXSwapEnabled,
			PNUMANodeAffinity:                  a.PNUMANodeAffinity,
		}
		if za != (vmopv1.VirtualMachineClassZoneAdvancedPolicy{}) {
			z.Advanced = &za
		}
	}
	return z
}

// omitOpen removes from out each field that the class does not list and the
// zone does not narrow, so it is {}. Under Allow such a field is open up to
// the hardware, which a missing field already says.
func omitOpen(class, out *vmopv1.VirtualMachineClassSpec) {
	out.CPU = omitIfOpen(class.CPU, out.CPU)
	out.Memory = omitIfOpen(class.Memory, out.Memory)

	ch, oh := &class.Hardware, &out.Hardware
	// The device lists are not omitted: resolved to the zone, an open list
	// lists the zone's devices.
	oh.Version = omitIfOpen(ch.Version, oh.Version)

	out.Network.Interfaces = omitIfOpen(class.Network.Interfaces, out.Network.Interfaces)

	cr, or := &class.Resources, &out.Resources
	or.Requests.CPUFrequency = omitIfOpen(cr.Requests.CPUFrequency, or.Requests.CPUFrequency)
	or.Requests.Memory = omitIfOpen(cr.Requests.Memory, or.Requests.Memory)
	or.Limits.CPUFrequency = omitIfOpen(cr.Limits.CPUFrequency, or.Limits.CPUFrequency)
	or.Limits.Memory = omitIfOpen(cr.Limits.Memory, or.Limits.Memory)
	or.Shares = omitIfOpen(cr.Shares, or.Shares)

	if oa := out.Advanced; oa != nil {
		ca := class.Advanced
		if ca == nil {
			ca = &vmopv1.VirtualMachineClassAdvancedPolicy{}
		}
		oa.PreferHTEnabled = omitIfOpen(ca.PreferHTEnabled, oa.PreferHTEnabled)
		oa.HugePages1GEnabled = omitIfOpen(ca.HugePages1GEnabled, oa.HugePages1GEnabled)
		oa.TimeTrackerLowLatencyEnabled = omitIfOpen(ca.TimeTrackerLowLatencyEnabled, oa.TimeTrackerLowLatencyEnabled)
		oa.CPUAffinityExclusiveNoStatsEnabled = omitIfOpen(
			ca.CPUAffinityExclusiveNoStatsEnabled, oa.CPUAffinityExclusiveNoStatsEnabled)
		oa.VMXSwapEnabled = omitIfOpen(ca.VMXSwapEnabled, oa.VMXSwapEnabled)
		oa.PNUMANodeAffinity = omitIfOpen(ca.PNUMANodeAffinity, oa.PNUMANodeAffinity)
	}

	if oc := out.CPUAdvanced; oc != nil {
		cc := class.CPUAdvanced
		if cc == nil {
			cc = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{}
		}
		if outTopology := oc.Topology; outTopology != nil {
			classTopology := cc.Topology
			if classTopology == nil {
				classTopology = &vmopv1.VirtualMachineClassCPUTopologyPolicy{}
			}
			outTopology.CoresPerSocket = omitIfOpen(classTopology.CoresPerSocket, outTopology.CoresPerSocket)
			outTopology.VNUMANodeCount = omitIfOpen(classTopology.VNUMANodeCount, outTopology.VNUMANodeCount)
			outTopology.NUMAFixedAutoAffinityEnabled = omitIfOpen(
				classTopology.NUMAFixedAutoAffinityEnabled, outTopology.NUMAFixedAutoAffinityEnabled)
			outTopology.ExposeVNUMAOnCPUHotAdd = omitIfOpen(classTopology.ExposeVNUMAOnCPUHotAdd, outTopology.ExposeVNUMAOnCPUHotAdd)
		}
		oc.Topology = omitIfOpen(cc.Topology, oc.Topology)
		oc.LatencySensitivity = omitIfOpen(cc.LatencySensitivity, oc.LatencySensitivity)
		oc.HotAddEnabled = omitIfOpen(cc.HotAddEnabled, oc.HotAddEnabled)
		oc.IOMMUEnabled = omitIfOpen(cc.IOMMUEnabled, oc.IOMMUEnabled)
		oc.NestedHardwareVirtualizationEnabled = omitIfOpen(
			cc.NestedHardwareVirtualizationEnabled, oc.NestedHardwareVirtualizationEnabled)
		oc.PerformanceCountersEnabled = omitIfOpen(
			cc.PerformanceCountersEnabled, oc.PerformanceCountersEnabled)
		oc.ReservationLockedToMax = omitIfOpen(cc.ReservationLockedToMax, oc.ReservationLockedToMax)
	}
	out.CPUAdvanced = omitIfOpen(class.CPUAdvanced, out.CPUAdvanced)
	out.MemoryAdvanced = omitIfOpen(class.MemoryAdvanced, out.MemoryAdvanced)
	out.ReservedProfileName = omitIfOpen(class.ReservedProfileName, out.ReservedProfileName)
}

func omitIfOpen[T any](listed, v *T) *T {
	if listed == nil && v != nil && apiequality.Semantic.DeepEqual(*v, *new(T)) {
		return nil
	}
	return v
}

// setCondition sets c with the given observedGeneration. pkgcond's Set keeps
// an existing condition with the same state as is, which would leave its
// observedGeneration behind after a spec change, so it is updated here.
func setCondition(
	conds []metav1.Condition,
	c *metav1.Condition,
	generation int64) pkgcond.Conditions {

	c.ObservedGeneration = generation
	out := pkgcond.Conditions(conds).Set(c)
	for i := range out {
		if out[i].Type == c.Type {
			out[i].ObservedGeneration = generation
		}
	}
	return out
}
