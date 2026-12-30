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

// Zone is what is known about the hardware of a zone for one class.
type Zone struct {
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

// Result is what is known about one class in one zone.
type Result struct {
	// Name is the name of the class when the results of several classes are
	// combined, and the name of the zone when the results of several zones are.
	Name string

	// Status is the status of the inventory of the class in the zone, or nil
	// when the class was not evaluated there yet.
	Status *vmopv1.VirtualMachineClassInventoryStatus

	// NotAvailable is true when the class cannot be evaluated in the zone,
	// because the class or its namespace does not have the zone. Status is then
	// nil, and there is no result to wait for.
	NotAvailable bool
}

// HasZone reports whether the zones of the class include the zone. A class that
// does not list its zones has every zone.
func HasZone(class *vmopv1.VirtualMachineClass, zone string) bool {
	return class.Spec.Zones == nil || slices.Contains(*class.Spec.Zones, zone)
}

// ready reports whether the class is available in the zone.
func (r *Result) ready() bool {
	return r.Status != nil &&
		pkgcond.Conditions(r.Status.Conditions).IsTrue(vmopv1.VirtualMachineClassConditionReady)
}

// Compute returns what a VM of the class can get in the zone.
func Compute(class *vmopv1.VirtualMachineClass, zone Zone) *vmopv1.VirtualMachineClassInventoryStatus {
	out := &vmopv1.VirtualMachineClassInventoryStatus{}
	if zone.NotReady != "" {
		out.Conditions = []metav1.Condition{*pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonResourcesNotAvailable,
			"%s", zone.NotReady)}
		out.ClassGeneration = class.Generation
		return out
	}

	spec, issues := IntersectZone(&class.Spec, zone.ConfigTargets, zone.ConfigOptions)
	omitOpen(&class.Spec, &spec)
	if class.Spec.Hardware.Version == nil {
		// The other limits depend on the version, so it is always shown.
		// Otherwise a merge would show those limits next to the versions of
		// another class.
		spec.Hardware.Version = unlistedVersion(&class.Spec, zone.ConfigTargets)
	}
	zp := ZonePolicy(zone.ConfigTargets)
	*out = zoneSections(&spec, &zp.Hardware)
	out.ClassGeneration = class.Generation

	compatible := pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionCompatible)
	reason := ""
	switch {
	case len(issues.NotCompliant) > 0:
		reason = vmopv1.VirtualMachineClassReasonNotCompliant
	case len(issues.Narrowed) > 0:
		reason = vmopv1.VirtualMachineClassReasonNarrowed
	}
	if reason != "" {
		compatible = pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionCompatible, reason, "%s", issues.Message())
	}
	out.Conditions = []metav1.Condition{
		*pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionReady),
		*compatible,
	}
	return out
}

// SetInventoryStatus sets the status of the inventory from the result of each
// of its classes. An inventory that computes one class has the result as is.
// The others have the merged results, see merge. The result does not depend on
// the order of the classes, and conditions keep their last transition time when
// their state does not change.
func SetInventoryStatus(inv *vmopv1.VirtualMachineClassInventory, classes []Result) {
	classes = slices.Clone(classes)
	slices.SortFunc(classes, func(a, b Result) int { return cmp.Compare(a.Name, b.Name) })

	var status vmopv1.VirtualMachineClassInventoryStatus
	if IsStored(inv) && len(classes) == 1 && classes[0].Status != nil {
		status = *classes[0].Status.DeepCopy()
	} else {
		status = mergeResults(classes)
	}

	conds := pkgcond.Conditions(slices.Clone(inv.Status.Conditions))
	for i := range status.Conditions {
		conds = setCondition(conds, &status.Conditions[i], inv.Generation)
	}
	conds = slices.DeleteFunc(conds, func(c metav1.Condition) bool {
		return !pkgcond.Conditions(status.Conditions).Has(c.Type)
	})

	status.ObservedGeneration = inv.Generation
	status.Conditions = conds
	status.ClassNames = make([]string, len(classes))
	for i := range classes {
		status.ClassNames[i] = classes[i].Name
	}
	inv.Status = status
}

// readyCondition returns the Ready condition of a class from its zones. It is
// False with no zones, because a VM can then run nowhere.
func readyCondition(zones []Result) *metav1.Condition {
	if len(zones) == 0 {
		return pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonZonesNotReady,
			"there are no zones")
	}

	var notReady []string
	for i := range zones {
		if !zones[i].ready() {
			notReady = append(notReady, zones[i].Name)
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

// SetClassStatus sets the conditions of the class from its result in each zone
// it covers, and sets status.observedGeneration. A class that was not evaluated
// in any of its zones is marked as not evaluated instead.
func SetClassStatus(class *vmopv1.VirtualMachineClass, zones []Result) {
	zones = slices.Clone(zones)
	slices.SortFunc(zones, func(a, b Result) int { return cmp.Compare(a.Name, b.Name) })

	if len(zones) > 0 && !slices.ContainsFunc(zones, func(r Result) bool {
		return r.Status != nil || r.NotAvailable
	}) {
		SetNotEvaluated(class)
		return
	}

	class.Status.ObservedGeneration = class.Generation
	class.Status.Conditions = setCondition(
		class.Status.Conditions, readyCondition(zones), class.Generation)

	if c := compatibleCondition(zones); c != nil {
		class.Status.Conditions = setCondition(class.Status.Conditions, c, class.Generation)
	} else {
		deleteCompatible(class)
	}
}

// compatibleCondition combines the Compatible conditions of the results that
// are ready, and names each one that is not compatible. It returns nil when none
// is ready.
func compatibleCondition(results []Result) *metav1.Condition {
	var (
		messages []string
		reason   string
		ready    bool
	)
	for i := range results {
		r := &results[i]
		if !r.ready() {
			continue
		}
		c := pkgcond.Conditions(r.Status.Conditions).Get(vmopv1.VirtualMachineClassConditionCompatible)
		if c == nil {
			continue
		}
		ready = true
		if c.Status == metav1.ConditionTrue {
			continue
		}
		messages = append(messages, r.Name+": "+c.Message)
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

// SetNotEvaluated marks a class not ready because it was not evaluated in any
// zone yet, or because the class it was copied from does not exist.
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

// zoneSections returns the status sections of an intersected spec, with the
// device lists resolved to the zone's devices in zh. A section with nothing
// listed is omitted, and extraConfig is never shown, because its keys are not
// a finite list.
func zoneSections(
	s *vmopv1.VirtualMachineClassSpec,
	zh *vmopv1.VirtualMachineClassHardware) vmopv1.VirtualMachineClassInventoryStatus {

	z := vmopv1.VirtualMachineClassInventoryStatus{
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
	c.Message = truncateMessage(c.Message)
	out := pkgcond.Conditions(conds).Set(c)
	for i := range out {
		if out[i].Type == c.Type {
			out[i].ObservedGeneration = generation
		}
	}
	return out
}

// maxMessageLength is the most characters the schema permits in the message of a
// condition.
const maxMessageLength = 32768

// truncateMessage shortens a message that the API server would reject, which can
// happen when a namespace has many classes that are not compatible.
func truncateMessage(s string) string {
	const suffix = "..."
	if len(s) <= maxMessageLength {
		return s
	}
	return strings.ToValidUTF8(s[:maxMessageLength-len(suffix)], "") + suffix
}
