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

// SetInventoryStatus sets the status of the inventory of one class to what a
// VM of a class with the given spec can get in each zone. Conditions keep their
// last transition time when their state does not change.
func SetInventoryStatus(
	inv *vmopv1.VirtualMachineClassInventory,
	spec *vmopv1.VirtualMachineClassSpec,
	zones []Zone) {

	old := zoneConditions(inv)
	out := make([]vmopv1.VirtualMachineClassZoneStatus, 0, len(zones))
	for _, zone := range zones {
		out = append(out, zoneStatus(spec, zone, old[zone.Name], inv.Generation))
	}
	setInventoryZones(inv, out)
}

// zoneConditions returns the conditions of each zone of the inventory, by zone.
func zoneConditions(inv *vmopv1.VirtualMachineClassInventory) map[string][]metav1.Condition {
	out := map[string][]metav1.Condition{}
	for _, z := range inv.Status.Zones {
		out[z.Name] = z.Conditions
	}
	return out
}

// setInventoryZones sets the zones, sorted by name, and what follows from them.
func setInventoryZones(
	inv *vmopv1.VirtualMachineClassInventory,
	zones []vmopv1.VirtualMachineClassZoneStatus) {

	slices.SortFunc(zones, func(a, b vmopv1.VirtualMachineClassZoneStatus) int {
		return cmp.Compare(a.Name, b.Name)
	})
	if len(zones) == 0 {
		zones = nil
	}
	inv.Status.Zones = zones
	inv.Status.ObservedGeneration = inv.Generation
	inv.Status.Conditions = setCondition(inv.Status.Conditions, readyCondition(zones), inv.Generation)
}

// readyCondition returns the Ready condition of a class or an inventory from
// its zones. It is False with no zones, because a VM can then run nowhere.
func readyCondition(zones []vmopv1.VirtualMachineClassZoneStatus) *metav1.Condition {
	if len(zones) == 0 {
		return pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonZonesNotReady,
			"there are no zones")
	}

	var notReady []string
	for _, z := range zones {
		if !zoneReady(&z) {
			notReady = append(notReady, z.Name)
		}
	}
	if len(notReady) == 0 {
		return pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionReady)
	}
	slices.Sort(notReady)
	return pkgcond.FalseCondition(
		vmopv1.VirtualMachineClassConditionReady,
		vmopv1.VirtualMachineClassReasonZonesNotReady,
		"the class is not available in zones: %s",
		strings.Join(notReady, ", "))
}

func zoneReady(z *vmopv1.VirtualMachineClassZoneStatus) bool {
	return pkgcond.Conditions(z.Conditions).IsTrue(vmopv1.VirtualMachineClassConditionReady)
}

// SelectZones returns the zones of the system inventory of a class with the
// given names, sorted by name. A name the inventory does not have gives a zone
// that is not ready.
func SelectZones(
	zones []vmopv1.VirtualMachineClassZoneStatus,
	names []string) []vmopv1.VirtualMachineClassZoneStatus {

	names = slices.Clone(names)
	slices.Sort(names)
	names = slices.Compact(names)

	out := make([]vmopv1.VirtualMachineClassZoneStatus, 0, len(names))
	for _, name := range names {
		i := slices.IndexFunc(zones, func(z vmopv1.VirtualMachineClassZoneStatus) bool {
			return z.Name == name
		})
		if i >= 0 {
			out = append(out, *zones[i].DeepCopy())
			continue
		}
		out = append(out, vmopv1.VirtualMachineClassZoneStatus{
			Name: name,
			Conditions: []metav1.Condition{*pkgcond.FalseCondition(
				vmopv1.VirtualMachineClassConditionReady,
				vmopv1.VirtualMachineClassReasonResourcesNotAvailable,
				"the zone's resources are not available yet")},
		})
	}
	return out
}

// SetClassStatus sets the conditions of the class from the zones it covers, and
// sets status.observedGeneration.
func SetClassStatus(
	class *vmopv1.VirtualMachineClass,
	zones []vmopv1.VirtualMachineClassZoneStatus) {

	class.Status.ObservedGeneration = class.Generation
	class.Status.Conditions = setCondition(
		class.Status.Conditions, readyCondition(zones), class.Generation)

	if c := compatibleCondition(zones); c != nil {
		class.Status.Conditions = setCondition(class.Status.Conditions, c, class.Generation)
	} else {
		deleteCompatible(class)
	}
}

// compatibleCondition summarizes the Compatible conditions of the zones that
// are ready. It returns nil when no zone is ready.
func compatibleCondition(zones []vmopv1.VirtualMachineClassZoneStatus) *metav1.Condition {
	var (
		messages []string
		reason   string
		ready    bool
	)
	for i := range zones {
		z := &zones[i]
		if !zoneReady(z) {
			continue
		}
		c := pkgcond.Conditions(z.Conditions).Get(vmopv1.VirtualMachineClassConditionCompatible)
		if c == nil {
			continue
		}
		ready = true
		if c.Status == metav1.ConditionTrue {
			continue
		}
		messages = append(messages, z.Name+": "+c.Message)
		if reason != vmopv1.VirtualMachineClassReasonNotCompliant {
			reason = c.Reason
		}
	}
	switch {
	case !ready:
		return nil
	case len(messages) == 0:
		return pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionCompatible)
	}
	return pkgcond.FalseCondition(
		vmopv1.VirtualMachineClassConditionCompatible, reason,
		"%s", strings.Join(messages, "; "))
}

// SetEvaluationFailed marks the class not ready because it cannot be
// evaluated. The message does not carry the error, which may name the
// infrastructure; the caller logs it. The Compatible condition and
// status.observedGeneration are not changed, so they still describe the
// generation that observedGeneration names.
func SetEvaluationFailed(class *vmopv1.VirtualMachineClass) {
	c := pkgcond.FalseCondition(
		vmopv1.VirtualMachineClassConditionReady,
		vmopv1.VirtualMachineClassReasonEvaluationFailed,
		"the class cannot be evaluated, retrying")
	class.Status.Conditions = setCondition(class.Status.Conditions, c, class.Generation)
}

// ClassID returns the id of a class, which is the name of the class in the
// system namespace that it was copied from. A class with no id was written
// before ids existed, and has the name of the class it was copied from.
func ClassID(class *vmopv1.VirtualMachineClass) string {
	if class.Spec.ExternalID != "" {
		return class.Spec.ExternalID
	}
	return class.Name
}

// SetNotEvaluated marks a class outside the system namespace not ready because
// the class it was copied from has no inventory in the system namespace.
func SetNotEvaluated(class *vmopv1.VirtualMachineClass) {
	c := pkgcond.FalseCondition(
		vmopv1.VirtualMachineClassConditionReady,
		vmopv1.VirtualMachineClassReasonNotEvaluated,
		"the class is not evaluated yet, or it does not exist in the system namespace")
	class.Status.Conditions = setCondition(class.Status.Conditions, c, class.Generation)
	deleteCompatible(class)
}

func deleteCompatible(class *vmopv1.VirtualMachineClass) {
	class.Status.Conditions = pkgcond.Conditions(class.Status.Conditions).
		Delete(vmopv1.VirtualMachineClassConditionCompatible)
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
		if spec.Hardware.Version == nil {
			// The other limits depend on the version, so it is always shown.
			// Otherwise a merge would show those limits next to the versions of
			// another class.
			out.Hardware.Version = unlistedVersion(spec, zone.ConfigTargets)
		}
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
// listed is omitted, and extraConfig is never shown, because its keys are not
// a finite list.
func zoneSections(
	s *vmopv1.VirtualMachineClassSpec,
	zh *vmopv1.VirtualMachineClassHardware) vmopv1.VirtualMachineClassZoneStatus {

	z := vmopv1.VirtualMachineClassZoneStatus{
		CPU:                 s.CPU,
		Memory:              s.Memory,
		CPUAdvanced:         s.CPUAdvanced,
		MemoryAdvanced:      s.MemoryAdvanced,
		BootOptions:         s.BootOptions,
		ReservedProfileName: s.ReservedProfileName,
	}

	// IntersectZone has already reported the issues of the device lists, so
	// they are not reported again.
	var ignored policy.ComplianceIssues
	h := vmopv1.VirtualMachineClassZoneHardware{
		InstanceStorage: s.Hardware.InstanceStorage,
		Version:         s.Hardware.Version,
	}
	if s.Hardware.VGPUs != nil {
		h.VGPUs = policy.ResolveVGPUs("", s.Hardware.VGPUs, zh.VGPUs, &ignored)
	}
	if s.Hardware.DynamicDirectPathIODevices != nil {
		h.DynamicDirectPathIODevices = policy.ResolveDirectPathIODevices("",
			s.Hardware.DynamicDirectPathIODevices, zh.DynamicDirectPathIODevices, &ignored)
	}
	if h.VGPUs != nil || h.DynamicDirectPathIODevices != nil ||
		h.Version != nil || h.InstanceStorage != nil {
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
		a := vmopv1.VirtualMachineClassZoneAdvancedPolicy{
			PreferHTEnabled:                    s.Advanced.PreferHTEnabled,
			HugePages1GEnabled:                 s.Advanced.HugePages1GEnabled,
			TimeTrackerLowLatencyEnabled:       s.Advanced.TimeTrackerLowLatencyEnabled,
			CPUAffinityExclusiveNoStatsEnabled: s.Advanced.CPUAffinityExclusiveNoStatsEnabled,
			VMXSwapEnabled:                     s.Advanced.VMXSwapEnabled,
			PNUMANodeAffinity:                  s.Advanced.PNUMANodeAffinity,
			ChangeBlockTracking:                s.Advanced.ChangeBlockTracking,
			BootDiskCapacity:                   s.Advanced.BootDiskCapacity,
			DefaultVolumeProvisioningMode:      s.Advanced.DefaultVolumeProvisioningMode,
		}
		if a != (vmopv1.VirtualMachineClassZoneAdvancedPolicy{}) {
			z.Advanced = &a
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
		if topo := oc.Topology; topo != nil {
			ct := cc.Topology
			if ct == nil {
				ct = &vmopv1.VirtualMachineClassCPUTopologyPolicy{}
			}
			topo.CoresPerSocket = omitIfOpen(ct.CoresPerSocket, topo.CoresPerSocket)
			topo.VNUMANodeCount = omitIfOpen(ct.VNUMANodeCount, topo.VNUMANodeCount)
			topo.NUMAFixedAutoAffinityEnabled = omitIfOpen(
				ct.NUMAFixedAutoAffinityEnabled, topo.NUMAFixedAutoAffinityEnabled)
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
