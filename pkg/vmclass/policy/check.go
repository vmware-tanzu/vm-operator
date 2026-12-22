// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"

	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation/field"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

// Check reports how a VM differs from its class, within bounds. It only
// reports; the caller decides what to do with the result.
//
// bounds are Allow policies that limit the class without changing it, such as
// the zone's hardware (ZonePolicy) and the VM's options (OptionsPolicy). Check
// does not intersect them with the class the way the zone status does: a
// range takes the largest min and the smallest max of the class and every
// bound even when the class range has no default, and a field that does not
// fit a bound is still checked rather than dropped. A device must also be one
// that a bound lists, and a pattern entry's count is shared by every device
// the entry matches.
//
// Every issue is in NotCompliant and names the VM field, for example
// "spec.cpu". An empty VM list counts as omitted, so it is checked against
// the list's count only when the class has no default for the VM to get.
// A field that p does not list follows p's unlistedFieldPolicy:
// under Deny the VM must leave it unset, except that an unlisted
// network.interfaces permits at most one NIC. Defaults are not checked, except
// that a BoolPolicy that cannot be overridden permits only its default.
//
// A nil class means the VM has no class: its class is not found, or a
// privileged account left spec.className empty. Such a VM is not compliant (the day-2
// rule), and the only issue is spec.className.
//
// modified is true when oldVM is nil (create), when the class name changes,
// or when a spec field that a class governs changes. status.hardwareVersion
// is checked against hardware.version when it is set, but it never counts as
// a change.
func Check(
	class *vmopv1.VirtualMachineClassSpec,
	bounds []*vmopv1.VirtualMachineClassSpec,
	vm, oldVM *vmopv1.VirtualMachine) (ComplianceIssues, bool) {

	c := checker{
		missing: class == nil,
		all:     oldVM == nil || oldVM.Spec.ClassName != vm.Spec.ClassName,
	}
	p := &vmopv1.VirtualMachineClassSpec{}
	if class != nil {
		p = withinBounds(class, bounds)
	}
	c.deny = p.UnlistedFieldPolicy != vmopv1.UnlistedFieldPolicyAllow
	zone := zoneDevicesOf(bounds)

	v, o := fieldsOf(vm), fieldsOf(oldVM)
	spec := field.NewPath("spec")

	checkField(&c, spec.Child("minHardwareVersion"), p.Hardware.Version,
		v.minHardwareVersion, o.minHardwareVersion, checkIntRange)
	if hv := vm.Status.HardwareVersion; !c.missing && hv != 0 && p.Hardware.Version != nil {
		if why := checkIntRange(p.Hardware.Version, hv); why != "" {
			c.issues.notCompliantf(field.NewPath("status", "hardwareVersion").String(), "%d %s", hv, why)
		}
	}

	checkField(&c, spec.Child("cpu"), p.CPU, v.cpu, o.cpu, checkIntRangePtr)
	checkField(&c, spec.Child("memory"), p.Memory, v.memory, o.memory, checkQuantityRange)

	req, lim := spec.Child("resources", "requests"), spec.Child("resources", "limits")
	checkField(&c, req.Child("cpuFrequency"), p.Resources.Requests.CPUFrequency,
		v.requests.CPUFrequency, o.requests.CPUFrequency, checkCPUFrequencyRange)
	checkField(&c, req.Child("memory"), p.Resources.Requests.Memory,
		v.requests.Memory, o.requests.Memory, checkQuantityRange)
	checkField(&c, lim.Child("cpuFrequency"), p.Resources.Limits.CPUFrequency,
		v.limits.CPUFrequency, o.limits.CPUFrequency, checkCPUFrequencyRange)
	checkField(&c, lim.Child("memory"), p.Resources.Limits.Memory,
		v.limits.Memory, o.limits.Memory, checkQuantityRange)

	hw := spec.Child("hardware")
	checkList(&c, hw.Child("vGPUs"), p.Hardware.VGPUs, v.vGPUs, o.vGPUs,
		func(path *field.Path, p *vmopv1.VGPUDeviceListPolicy, v []vmopv1.VirtualMachineVGPUDevice, issues *ComplianceIssues) {
			checkVGPUs(path, p, zone.profiles, v, issues)
		})
	checkList(&c, hw.Child("dynamicDirectPathIODevices"), p.Hardware.DynamicDirectPathIODevices,
		v.devices, o.devices,
		func(path *field.Path, p *vmopv1.DynamicDirectPathIODeviceListPolicy,
			v []vmopv1.VirtualMachineDynamicDirectPathIODevice, issues *ComplianceIssues) {
			checkDevices(path, p, zone.devices, v, issues)
		})

	// The mutating webhook adds one default NIC to a VM that has none, so
	// under Deny an unlisted NIC list permits at most that one NIC.
	nicPolicy := p.Network.Interfaces
	if nicPolicy == nil && c.deny {
		nicPolicy = &vmopv1.NetworkInterfaceListPolicy{
			Count: &vmopv1.CountRange{Max: ptr.To[int32](1)},
		}
	}
	checkList(&c, spec.Child("network", "interfaces"), nicPolicy,
		v.interfaces, o.interfaces,
		func(path *field.Path, p *vmopv1.NetworkInterfaceListPolicy, n int, issues *ComplianceIssues) {
			if n > 0 || len(p.Default) == 0 {
				countf(path, p.Count, n, issues)
			}
		})

	checkAdvanced(&c, spec.Child("advanced"), p.Advanced, &v.advanced, &o.advanced)
	checkCPUAdvanced(&c, spec.Child("cpuAdvanced"), p.CPUAdvanced, &v, &o)

	ma := spec.Child("memoryAdvanced")
	mp := ptrOr(p.MemoryAdvanced)
	checkField(&c, ma.Child("hotAddEnabled"), mp.HotAddEnabled,
		v.memoryAdvanced.HotAddEnabled, o.memoryAdvanced.HotAddEnabled, checkBool)
	checkField(&c, ma.Child("reservationLockedToMax"), mp.ReservationLockedToMax,
		v.memoryAdvanced.ReservationLockedToMax, o.memoryAdvanced.ReservationLockedToMax, checkBool)

	checkField(&c, spec.Child("reservedProfileName"), p.ReservedProfileName,
		v.reservedProfileName, o.reservedProfileName, checkEnum)

	if c.missing {
		c.issues = ComplianceIssues{}
		if vm.Spec.ClassName == "" {
			c.issues.notCompliantf(spec.Child("className").String(), "the VM has no class")
		} else {
			c.issues.notCompliantf(spec.Child("className").String(), "class %q is not found", vm.Spec.ClassName)
		}
	}
	return c.issues, c.modified
}

func checkAdvanced(c *checker, path *field.Path, p *vmopv1.VirtualMachineClassAdvancedPolicy, v, o *vmopv1.VirtualMachineAdvancedSpec) {
	ap := ptrOr(p)
	bools := []struct {
		name   string
		policy *vmopv1.BoolPolicy
		v, o   *bool
	}{
		{"preferHtEnabled", ap.PreferHTEnabled, v.PreferHTEnabled, o.PreferHTEnabled},
		{"hugePages1GEnabled", ap.HugePages1GEnabled, v.HugePages1GEnabled, o.HugePages1GEnabled},
		{"timeTrackerLowLatencyEnabled", ap.TimeTrackerLowLatencyEnabled,
			v.TimeTrackerLowLatencyEnabled, o.TimeTrackerLowLatencyEnabled},
		{"cpuAffinityExclusiveNoStatsEnabled", ap.CPUAffinityExclusiveNoStatsEnabled,
			v.CPUAffinityExclusiveNoStatsEnabled, o.CPUAffinityExclusiveNoStatsEnabled},
		{"vmxSwapEnabled", ap.VMXSwapEnabled, v.VMXSwapEnabled, o.VMXSwapEnabled},
	}
	for _, b := range bools {
		checkField(c, path.Child(b.name), b.policy, b.v, b.o, checkBool)
	}
	checkList(c, path.Child("pnumaNodeAffinity"), ap.PNUMANodeAffinity,
		v.PNUMANodeAffinity, o.PNUMANodeAffinity, checkInt32List)
	checkList(c, path.Child("extraConfig"), ap.ExtraConfig, v.ExtraConfig, o.ExtraConfig, checkExtraConfig)
}

func checkCPUAdvanced(c *checker, path *field.Path, p *vmopv1.VirtualMachineClassCPUAdvancedPolicy, v, o *vmFields) {
	cp := ptrOr(p)
	tp := ptrOr(cp.Topology)
	topo := path.Child("topology")
	checkField(c, topo.Child("coresPerSocket"), tp.CoresPerSocket,
		v.topology.CoresPerSocket, o.topology.CoresPerSocket, checkIntRangePtr)
	checkField(c, topo.Child("vnumaNodeCount"), tp.VNUMANodeCount,
		v.topology.VNUMANodeCount, o.topology.VNUMANodeCount, checkIntRangePtr)

	checkField(c, path.Child("latencySensitivity"), cp.LatencySensitivity,
		(*string)(v.cpuAdvanced.LatencySensitivity), (*string)(o.cpuAdvanced.LatencySensitivity), checkEnum)

	bools := []struct {
		name   string
		policy *vmopv1.BoolPolicy
		v, o   *bool
	}{
		{"hotAddEnabled", cp.HotAddEnabled, v.cpuAdvanced.HotAddEnabled, o.cpuAdvanced.HotAddEnabled},
		{"iommuEnabled", cp.IOMMUEnabled, v.cpuAdvanced.IOMMUEnabled, o.cpuAdvanced.IOMMUEnabled},
		{"nestedHardwareVirtualizationEnabled", cp.NestedHardwareVirtualizationEnabled,
			v.cpuAdvanced.NestedHardwareVirtualizationEnabled, o.cpuAdvanced.NestedHardwareVirtualizationEnabled},
		{"performanceCountersEnabled", cp.PerformanceCountersEnabled,
			v.cpuAdvanced.PerformanceCountersEnabled, o.cpuAdvanced.PerformanceCountersEnabled},
	}
	for _, b := range bools {
		checkField(c, path.Child(b.name), b.policy, b.v, b.o, checkBool)
	}
}

// checker holds the state of one Check.
type checker struct {
	// deny is true when an unlisted field must be unset.
	deny bool
	// all is true when every governed field counts as changed.
	all bool
	// missing is true when the class is not found. Only modified is
	// computed.
	missing  bool
	modified bool
	issues   ComplianceIssues
}

// diff sets modified when v and old differ.
func (c *checker) diff(v, old any) {
	if !c.modified && (c.all || !equality.Semantic.DeepEqual(v, old)) {
		c.modified = true
	}
}

// unlisted reports v when p does not list its field and the field must be
// unset. It returns true when p does not list the field.
func (c *checker) unlisted(path *field.Path, listed bool, v any) bool {
	if listed {
		return false
	}
	if c.deny && !isZero(v) {
		c.issues.notCompliantf(path.String(), "is not allowed by the class")
	}
	return true
}

// checkField checks one value against its policy. rule returns why v is not
// compliant, or "" when it is. An unset v is passed to rule, so a rule can
// require a value.
func checkField[P, V any](c *checker, path *field.Path, p *P, v, old V, rule func(*P, V) string) {
	c.diff(v, old)
	if c.missing || c.unlisted(path, p != nil, v) {
		return
	}
	if why := rule(p, v); why != "" {
		if isZero(v) || fmt.Sprint(display(v)) == "" {
			c.issues.notCompliantf(path.String(), "%s", why)
			return
		}
		c.issues.notCompliantf(path.String(), "%v %s", display(v), why)
	}
}

// checkList is checkField for a list, whose rule reports each item itself.
func checkList[P, V any](c *checker, path *field.Path, p *P, v, old V, rule func(*field.Path, *P, V, *ComplianceIssues)) {
	c.diff(v, old)
	if c.missing || c.unlisted(path, p != nil, v) {
		return
	}
	rule(path, p, v, &c.issues)
}

func isZero(v any) bool {
	rv := reflect.ValueOf(v)
	return !rv.IsValid() || rv.IsZero() || (rv.Kind() == reflect.Slice && rv.Len() == 0)
}

// display returns v without its pointer, unless it is a fmt.Stringer.
func display(v any) any {
	if s, ok := v.(fmt.Stringer); ok {
		return s.String()
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Pointer && !rv.IsNil() {
		return rv.Elem().Interface()
	}
	return v
}

func ptrOr[T any](p *T) *T {
	if p == nil {
		return new(T)
	}
	return p
}

// vmFields holds the governed fields of a VM, with unset parents read as
// empty.
type vmFields struct {
	minHardwareVersion  int32
	cpu                 *int32
	memory              *resource.Quantity
	requests, limits    vmopv1.VirtualMachineResourceQuantity
	vGPUs               []vmopv1.VirtualMachineVGPUDevice
	devices             []vmopv1.VirtualMachineDynamicDirectPathIODevice
	interfaces          int
	advanced            vmopv1.VirtualMachineAdvancedSpec
	cpuAdvanced         vmopv1.VirtualMachineCPUAdvancedSpec
	topology            vmopv1.VirtualMachineCPUTopologySpec
	memoryAdvanced      vmopv1.VirtualMachineMemoryAdvancedSpec
	reservedProfileName *string
}

func fieldsOf(vm *vmopv1.VirtualMachine) vmFields {
	var f vmFields
	if vm == nil {
		return f
	}
	s := &vm.Spec
	f.minHardwareVersion = s.MinHardwareVersion
	f.cpu, f.memory = s.CPU, s.Memory
	if s.Resources != nil {
		f.requests = *ptrOr(s.Resources.Requests)
		f.limits = *ptrOr(s.Resources.Limits)
	}
	if s.Hardware != nil {
		f.vGPUs = s.Hardware.VGPUs
		f.devices = s.Hardware.DynamicDirectPathIODevices
	}
	if s.Network != nil {
		f.interfaces = len(s.Network.Interfaces)
	}
	f.advanced = *ptrOr(s.Advanced)
	f.cpuAdvanced = *ptrOr(s.CPUAdvanced)
	f.topology = *ptrOr(f.cpuAdvanced.Topology)
	f.memoryAdvanced = *ptrOr(s.MemoryAdvanced)
	f.reservedProfileName = s.ReservedProfileName
	return f
}

// checkBounds returns why v is outside [lo, hi], or "".
func checkBounds[T any](lo, hi *T, v T, compare func(x, y T) int, str func(T) string) string {
	if lo != nil && compare(v, *lo) < 0 {
		return "is below the minimum " + str(*lo)
	}
	if hi != nil && compare(v, *hi) > 0 {
		return "is above the maximum " + str(*hi)
	}
	return ""
}

func checkIntRange(p *vmopv1.IntRange, v int32) string {
	if v == 0 {
		return ""
	}
	return checkBounds(p.Min, p.Max, v, cmp.Compare[int32], func(x int32) string { return fmt.Sprint(x) })
}

func checkIntRangePtr(p *vmopv1.IntRange, v *int32) string {
	if v == nil {
		return ""
	}
	return checkBounds(p.Min, p.Max, *v, cmp.Compare[int32], func(x int32) string { return fmt.Sprint(x) })
}

func checkQuantityRange(p *vmopv1.ResourceQuantityRange, v *resource.Quantity) string {
	if v == nil {
		return ""
	}
	return checkBounds(p.Min, p.Max, *v,
		func(x, y resource.Quantity) int { return x.Cmp(y) },
		func(x resource.Quantity) string { return x.String() })
}

// checkCPUFrequencyRange compares in MHz. A value that is not a valid
// CPUFrequency is not compared.
func checkCPUFrequencyRange(p *vmopv1.CPUFrequencyRange, v *vmopv1.CPUFrequency) string {
	if v == nil {
		return ""
	}
	return checkBounds(p.Min, p.Max, *v,
		func(x, y vmopv1.CPUFrequency) int {
			xv, xok := x.MHzValue()
			yv, yok := y.MHzValue()
			if !xok || !yok {
				return 0
			}
			return cmp.Compare(xv, yv)
		},
		func(x vmopv1.CPUFrequency) string { return string(x) })
}

// checkBool permits any value unless allowOverride is false, which permits
// only the default.
func checkBool(p *vmopv1.BoolPolicy, v *bool) string {
	if v == nil || p.AllowOverride == nil || *p.AllowOverride || p.Default == nil || *v == *p.Default {
		return ""
	}
	return fmt.Sprintf("is not allowed, the class fixes it to %t", *p.Default)
}

func checkEnum(p *vmopv1.EnumPolicy, v *string) string {
	if v == nil || *v == "" {
		if p.Required != nil && *p.Required {
			return "is required"
		}
		return ""
	}
	if p.Allowed != nil && !slices.Contains(*p.Allowed, *v) {
		return "is not allowed"
	}
	return ""
}

// countf reports a list of n items that is outside c.
func countf(path *field.Path, c *vmopv1.CountRange, n int, issues *ComplianceIssues) {
	if c == nil {
		return
	}
	if c.Min != nil && n < int(*c.Min) {
		issues.notCompliantf(path.String(), "has %d items, below the minimum %d", n, *c.Min)
	}
	if c.Max != nil && n > int(*c.Max) {
		issues.notCompliantf(path.String(), "has %d items, above the maximum %d", n, *c.Max)
	}
}

// entryCounts checks how many items each allowed entry matched.
func entryCounts(path *field.Path, names []string, counts []*vmopv1.CountRange, n []int, issues *ComplianceIssues) {
	for i, c := range counts {
		if c == nil {
			continue
		}
		if c.Min != nil && n[i] < int(*c.Min) {
			issues.notCompliantf(path.String(), "%d items match %s, below the minimum %d", n[i], names[i], *c.Min)
		}
		if c.Max != nil && n[i] > int(*c.Max) {
			issues.notCompliantf(path.String(), "%d items match %s, above the maximum %d", n[i], names[i], *c.Max)
		}
	}
}

func checkInt32List(path *field.Path, p *vmopv1.Int32ListPolicy, v []int32, issues *ComplianceIssues) {
	if len(v) > 0 || len(*ptrOr(p.Default)) == 0 {
		countf(path, p.Count, len(v), issues)
	}
	for i, x := range v {
		switch {
		case slices.Contains(p.Denied, x):
			issues.notCompliantf(path.Index(i).String(), "%d is denied", x)
		case p.Allowed != nil && !slices.Contains(*p.Allowed, x):
			issues.notCompliantf(path.Index(i).String(), "%d is not allowed", x)
		}
	}
}

// checkVGPUs checks the devices of a VM. zone holds the profiles a bound
// lists, or is nil when no bound lists them.
func checkVGPUs(
	path *field.Path,
	p *vmopv1.VGPUDeviceListPolicy,
	zone map[string]struct{},
	v []vmopv1.VirtualMachineVGPUDevice,
	issues *ComplianceIssues) {

	if len(v) > 0 || len(p.Default) == 0 {
		countf(path, p.Count, len(v), issues)
	}
	allowed := ptrOr(p.Allowed)
	n := make([]int, len(*allowed))
	for i, d := range v {
		if slices.ContainsFunc(p.Denied, func(m vmopv1.VGPUDeviceMatcher) bool {
			return matchPattern(m.ProfileName, d.ProfileName)
		}) {
			issues.notCompliantf(path.Index(i).String(), "profile %q is denied", d.ProfileName)
			continue
		}
		j := slices.IndexFunc(*allowed, func(e vmopv1.VGPUDeviceAllowed) bool {
			return matchPattern(e.ProfileName, d.ProfileName)
		})
		if p.Allowed != nil && j < 0 {
			issues.notCompliantf(path.Index(i).String(), "profile %q is not allowed", d.ProfileName)
			continue
		}
		if _, ok := zone[d.ProfileName]; zone != nil && !ok {
			issues.notCompliantf(path.Index(i).String(), "profile %q is not available in the zone", d.ProfileName)
			continue
		}
		if j >= 0 {
			n[j]++
		}
	}
	names := make([]string, len(*allowed))
	counts := make([]*vmopv1.CountRange, len(*allowed))
	for i, e := range *allowed {
		names[i] = "any profile"
		if e.ProfileName != nil {
			names[i] = fmt.Sprintf("%q", *e.ProfileName)
		}
		counts[i] = e.Count
	}
	entryCounts(path, names, counts, n, issues)
}

// checkDevices is checkVGPUs for Dynamic DirectPath I/O devices.
func checkDevices(
	path *field.Path,
	p *vmopv1.DynamicDirectPathIODeviceListPolicy,
	zone map[[2]int64]struct{},
	v []vmopv1.VirtualMachineDynamicDirectPathIODevice,
	issues *ComplianceIssues) {

	if len(v) > 0 || len(p.Default) == 0 {
		countf(path, p.Count, len(v), issues)
	}
	allowed := ptrOr(p.Allowed)
	n := make([]int, len(*allowed))
	for i, d := range v {
		// A device without both IDs cannot be matched. The VM webhook
		// requires them.
		if d.VendorID == nil || d.DeviceID == nil {
			continue
		}
		ven, dev := *d.VendorID, *d.DeviceID
		if slices.ContainsFunc(p.Denied, func(m vmopv1.DynamicDirectPathIODeviceMatcher) bool {
			return deviceMatches(m, ven, dev)
		}) {
			issues.notCompliantf(path.Index(i).String(), "vendor %d, device %d is denied", ven, dev)
			continue
		}
		j := slices.IndexFunc(*allowed, func(e vmopv1.DynamicDirectPathIODeviceAllowed) bool {
			return deviceMatches(e.DynamicDirectPathIODeviceMatcher, ven, dev)
		})
		if p.Allowed != nil && j < 0 {
			issues.notCompliantf(path.Index(i).String(), "vendor %d, device %d is not allowed", ven, dev)
			continue
		}
		if _, ok := zone[[2]int64{ven, dev}]; zone != nil && !ok {
			issues.notCompliantf(path.Index(i).String(), "vendor %d, device %d is not available in the zone", ven, dev)
			continue
		}
		if j >= 0 {
			n[j]++
		}
	}
	names := make([]string, len(*allowed))
	counts := make([]*vmopv1.CountRange, len(*allowed))
	for i, e := range *allowed {
		names[i] = fmt.Sprintf("entry %d", i)
		counts[i] = e.Count
	}
	entryCounts(path, names, counts, n, issues)
}

// checkExtraConfig checks each item by its key. The first allowed entry that
// matches an item applies to it.
func checkExtraConfig(
	path *field.Path,
	p *vmopv1.ExtraConfigListPolicy,
	v []vmopv1common.KeyValuePair,
	issues *ComplianceIssues) {

	if len(v) > 0 || len(p.Default) == 0 {
		countf(path, p.Count, len(v), issues)
	}
	allowed := ptrOr(p.Allowed)
	n := make([]int, len(*allowed))
	for _, kv := range v {
		kp := path.Key(kv.Key)
		if slices.ContainsFunc(p.Denied, func(m vmopv1.ExtraConfigMatcher) bool {
			return matchPattern(m.Key, kv.Key)
		}) {
			issues.notCompliantf(kp.String(), "is denied")
			continue
		}
		if p.Allowed == nil {
			continue
		}
		j := slices.IndexFunc(*allowed, func(e vmopv1.ExtraConfigAllowed) bool {
			return matchPattern(e.Key, kv.Key)
		})
		if j < 0 {
			issues.notCompliantf(kp.String(), "is not allowed")
			continue
		}
		n[j]++
		if why := checkString((*allowed)[j].Value, kv.Value); why != "" {
			issues.notCompliantf(kp.String(), "value %q %s", kv.Value, why)
		}
	}
	names := make([]string, len(*allowed))
	counts := make([]*vmopv1.CountRange, len(*allowed))
	for i, e := range *allowed {
		names[i] = "any key"
		if e.Key != nil {
			names[i] = fmt.Sprintf("%q", *e.Key)
		}
		counts[i] = e.Count
	}
	entryCounts(path, names, counts, n, issues)
}

func checkString(p *vmopv1.StringPolicy, v string) string {
	switch {
	case p == nil:
		return ""
	case v == "":
		if p.Required != nil && *p.Required {
			return "is required"
		}
		return ""
	case slices.Contains(p.Denied, v):
		return "is denied"
	case p.Allowed != nil && !slices.Contains(*p.Allowed, v):
		return "is not allowed"
	}
	return ""
}
