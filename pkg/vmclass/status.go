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
	"github.com/vmware-tanzu/vm-operator/pkg/vmclass/policy"
)

// Zone is what is known about the hardware of a zone for one class.
type Zone struct {
	// NotReady explains to the tenant why the zone is known to have no
	// resources for a VM. It must not name hosts, clusters or ConfigTargets.
	// Empty when that is not known.
	NotReady string

	// NoData is true when there is no hardware data for at least one cluster of
	// the zone yet, so it is not known what a VM can get there.
	NoData bool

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
	// when there is none.
	Status *vmopv1.VirtualMachineClassInventoryStatus

	// NotAvailable is true when the class cannot be evaluated in the zone, because
	// its namespace or the system class that it was copied from does not have the
	// zone, or the system class does not exist. Status is then nil, and there is no
	// result to wait for.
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

// pending reports whether it is not known yet if the class is available in the
// zone: it was not evaluated there, or there is no hardware data for the zone.
func (r *Result) pending() bool {
	if r.Status == nil {
		return !r.NotAvailable
	}
	return pkgcond.Conditions(r.Status.Conditions).IsUnknown(vmopv1.VirtualMachineClassConditionReady)
}

// Compute returns what a VM of the class can get in the zone.
func Compute(class *vmopv1.VirtualMachineClass, zone Zone) *vmopv1.VirtualMachineClassInventoryStatus {
	out := &vmopv1.VirtualMachineClassInventoryStatus{ClassGeneration: class.Generation}
	switch {
	case zone.NotReady != "":
		out.Conditions = []metav1.Condition{*pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonResourcesNotAvailable,
			"%s", zone.NotReady)}
		return out
	case zone.NoData:
		out.Conditions = []metav1.Condition{*pkgcond.UnknownCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonNotEvaluated,
			"there is no hardware data for the zone yet")}
		return out
	}

	spec, issues := IntersectZone(&class.Spec, zone.ConfigTargets, zone.ConfigOptions)
	if class.Spec.Hardware.Version == nil {
		// The other limits depend on the version, so it is shown when known.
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
	case len(issues.ExceedsLimits) > 0:
		reason = vmopv1.VirtualMachineClassReasonExceedsLimits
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
// The others have the merged results, see mergeResults. It does not depend on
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
// False when the class is known to be not available in a zone, even when other
// zones have no result yet, because their results cannot change that. It is
// Unknown when only results are missing. It is False with no zones, because a VM
// can then run nowhere.
func readyCondition(zones []Result) *metav1.Condition {
	if len(zones) == 0 {
		return pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonZonesNotReady,
			"there are no zones")
	}

	var notReady, pending []string
	for i := range zones {
		switch {
		case zones[i].pending():
			pending = append(pending, zones[i].Name)
		case !zones[i].ready():
			notReady = append(notReady, zones[i].Name)
		}
	}
	switch {
	case len(notReady) > 0:
		return pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonZonesNotReady,
			"the class is not available in zones: %s",
			strings.Join(notReady, ", "))
	case len(pending) > 0:
		return pkgcond.UnknownCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonNotEvaluated,
			"waiting for the result in zones: %s",
			strings.Join(pending, ", "))
	}
	return pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionReady)
}

// SetClassStatus sets the conditions of the class from its result in each zone
// it covers, and sets status.observedGeneration.
func SetClassStatus(class *vmopv1.VirtualMachineClass, zones []Result) {
	zones = slices.Clone(zones)
	slices.SortFunc(zones, func(a, b Result) int { return cmp.Compare(a.Name, b.Name) })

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

// SetNotEvaluated marks a class not ready because the class it was copied from
// does not exist.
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
// device lists resolved to the zone's devices in zh. A field that is missing is
// one that a VM cannot set or that is not compliant, and an empty one has no
// limit. A merge depends on this difference. A field that only has a default is
// missing when the class sets none. extraConfig is never shown, because its keys
// are not a finite list.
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
