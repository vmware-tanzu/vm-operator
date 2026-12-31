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
		if why := checkInt32(p, x); why != "" {
			issues.notCompliantf(path.Index(i).String(), "%d %s", x, why)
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
		if vgpuDenied(p, d.ProfileName) {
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
		if deviceDenied(p, ven, dev) {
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

// withinBounds returns the policy Check uses: class with the min and max of
// every range narrowed by each bound, and the pNUMA node IDs limited to what
// each bound allows. Unlike Intersect, it keeps a range's default, bounds a
// range that has no default, and never drops a field that does not fit,
// because Check does not check defaults and must still check the field.
// Under Allow, a field the class does not list gets the bound's limits. A
// boolean a bound fixes, such as nested hardware virtualization on a
// hardware version that does not support it, permits only the bound's
// value.
func withinBounds(
	class *vmopv1.VirtualMachineClassSpec,
	bounds []*vmopv1.VirtualMachineClassSpec) *vmopv1.VirtualMachineClassSpec {

	p := class.DeepCopy()
	allow := p.UnlistedFieldPolicy == vmopv1.UnlistedFieldPolicyAllow

	for _, b := range bounds {
		if b == nil {
			continue
		}
		p.CPU = boundInt(allow, p.CPU, b.CPU)
		p.Memory = boundQuantity(allow, p.Memory, b.Memory)
		p.Hardware.Version = boundInt(allow, p.Hardware.Version, b.Hardware.Version)

		r, br := &p.Resources, &b.Resources
		r.Requests.CPUFrequency = boundCPUFrequency(allow, r.Requests.CPUFrequency, br.Requests.CPUFrequency)
		r.Requests.Memory = boundQuantity(allow, r.Requests.Memory, br.Requests.Memory)
		r.Limits.CPUFrequency = boundCPUFrequency(allow, r.Limits.CPUFrequency, br.Limits.CPUFrequency)
		r.Limits.Memory = boundQuantity(allow, r.Limits.Memory, br.Limits.Memory)

		if b.CPUAdvanced != nil && b.CPUAdvanced.Topology != nil {
			bt := b.CPUAdvanced.Topology
			if p.CPUAdvanced == nil {
				p.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{}
			}
			if p.CPUAdvanced.Topology == nil {
				p.CPUAdvanced.Topology = &vmopv1.VirtualMachineClassCPUTopologyPolicy{}
			}
			t := p.CPUAdvanced.Topology
			t.CoresPerSocket = boundInt(allow, t.CoresPerSocket, bt.CoresPerSocket)
			t.VNUMANodeCount = boundInt(allow, t.VNUMANodeCount, bt.VNUMANodeCount)
		}

		if bc := b.CPUAdvanced; bc != nil {
			nested := boundBool(allow, cpuAdvancedOf(p).NestedHardwareVirtualizationEnabled,
				bc.NestedHardwareVirtualizationEnabled)
			counters := boundBool(allow, cpuAdvancedOf(p).PerformanceCountersEnabled,
				bc.PerformanceCountersEnabled)
			if nested != nil || counters != nil {
				if p.CPUAdvanced == nil {
					p.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{}
				}
				p.CPUAdvanced.NestedHardwareVirtualizationEnabled = nested
				p.CPUAdvanced.PerformanceCountersEnabled = counters
			}
		}

		if b.Advanced != nil && b.Advanced.PNUMANodeAffinity != nil {
			if p.Advanced == nil {
				p.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{}
			}
			p.Advanced.PNUMANodeAffinity = boundInt32List(allow, p.Advanced.PNUMANodeAffinity, b.Advanced.PNUMANodeAffinity)
		}

		// Under Allow, a device list the class does not list is still
		// limited to the devices of the zone, so it must be checked.
		if allow && p.Hardware.VGPUs == nil && b.Hardware.VGPUs != nil {
			p.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{}
		}
		if allow && p.Hardware.DynamicDirectPathIODevices == nil && b.Hardware.DynamicDirectPathIODevices != nil {
			p.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{}
		}
	}
	return p
}

// cpuAdvancedOf returns p's cpuAdvanced, or an empty one.
func cpuAdvancedOf(p *vmopv1.VirtualMachineClassSpec) *vmopv1.VirtualMachineClassCPUAdvancedPolicy {
	if p.CPUAdvanced == nil {
		return &vmopv1.VirtualMachineClassCPUAdvancedPolicy{}
	}
	return p.CPUAdvanced
}

// boundBool returns a fixed b, which permits only its default, in place of
// a, so a VM value other than b's default is not compliant. A b that is not
// fixed sets no limit. Under Deny, a boolean the class does not list stays
// unlisted, because a VM must leave it unset anyway.
func boundBool(allow bool, a, b *vmopv1.BoolPolicy) *vmopv1.BoolPolicy {
	if !fixed(b) || (a == nil && !allow) {
		return a
	}
	return b.DeepCopy()
}

func boundQuantity(allow bool, a, b *vmopv1.ResourceQuantityRange) *vmopv1.ResourceQuantityRange {
	if b == nil || (a == nil && !allow) {
		return a
	}
	if a == nil {
		a = &vmopv1.ResourceQuantityRange{}
	}
	a.Min, a.Max = narrowBounds(a.Min, a.Max, b.Min, b.Max,
		func(x, y resource.Quantity) int { return x.Cmp(y) })
	return a
}

func boundInt(allow bool, a, b *vmopv1.IntRange) *vmopv1.IntRange {
	if b == nil || (a == nil && !allow) {
		return a
	}
	if a == nil {
		a = &vmopv1.IntRange{}
	}
	a.Min, a.Max = narrowBounds(a.Min, a.Max, b.Min, b.Max, cmp.Compare[int32])
	return a
}

func boundCPUFrequency(allow bool, a, b *vmopv1.CPUFrequencyRange) *vmopv1.CPUFrequencyRange {
	if b == nil || (a == nil && !allow) {
		return a
	}
	if a == nil {
		a = &vmopv1.CPUFrequencyRange{}
	}
	a.Min, a.Max = narrowBounds(a.Min, a.Max, b.Min, b.Max,
		func(x, y vmopv1.CPUFrequency) int {
			xv, xok := x.MHzValue()
			yv, yok := y.MHzValue()
			if !xok || !yok {
				return 0
			}
			return cmp.Compare(xv, yv)
		})
	return a
}

// boundInt32List limits a's allowed values to b's. a's default is kept and
// not checked.
func boundInt32List(allow bool, a, b *vmopv1.Int32ListPolicy) *vmopv1.Int32ListPolicy {
	if a == nil {
		if !allow {
			return nil
		}
		return b.DeepCopy()
	}
	def := a.Default
	a.Default = nil
	var ignored ComplianceIssues
	out := IntersectInt32List("", a, b, &ignored)
	out.Default = def
	return out
}

// zoneDevices holds the devices the bounds list. A nil set means no bound
// lists that device type, so it is not checked.
type zoneDevices struct {
	profiles map[string]struct{}
	devices  map[[2]int64]struct{}
}

func zoneDevicesOf(bounds []*vmopv1.VirtualMachineClassSpec) zoneDevices {
	var z zoneDevices
	for _, b := range bounds {
		if b == nil {
			continue
		}
		if l := b.Hardware.VGPUs; l != nil && l.Allowed != nil {
			if z.profiles == nil {
				z.profiles = map[string]struct{}{}
			}
			for _, e := range *l.Allowed {
				if e.ProfileName == nil {
					continue
				}
				if name, ok := literal(*e.ProfileName); ok {
					z.profiles[name] = struct{}{}
				}
			}
		}
		if l := b.Hardware.DynamicDirectPathIODevices; l != nil && l.Allowed != nil {
			if z.devices == nil {
				z.devices = map[[2]int64]struct{}{}
			}
			for _, e := range *l.Allowed {
				if e.VendorID != nil && e.DeviceID != nil {
					z.devices[[2]int64{*e.VendorID, *e.DeviceID}] = struct{}{}
				}
			}
		}
	}
	return z
}

// CheckDefaults reports the defaults of a that b does not permit, as not
// compliant. It only checks: unlike Intersect, it does not narrow a's min or
// max, so b can be narrower than the bounds a VM can reach, for example the
// options of the hardware version a VM gets by default. where, when not
// empty, is appended to each message.
//
// It checks the cpu and memory defaults and the cpuAdvanced topology defaults
// against b's min and max, and the cpuAdvanced nested hardware virtualization
// and performance counter defaults against a fixed boolean of b. A
// topology default of 0 means auto and is always permitted.
func CheckDefaults(a, b *vmopv1.VirtualMachineClassSpec, where string) ComplianceIssues {
	var issues ComplianceIssues

	if a.CPU != nil && b.CPU != nil {
		defaultWithin("cpu", where, intBounds(a.CPU), intBounds(b.CPU),
			cmp.Compare[int32], intString, &issues)
	}
	if a.Memory != nil && b.Memory != nil {
		defaultWithin("memory", where, quantityBounds(a.Memory), quantityBounds(b.Memory),
			compareQuantity, quantityString, &issues)
	}

	ac, bc := a.CPUAdvanced, b.CPUAdvanced
	if ac == nil || bc == nil {
		return issues
	}

	if at, bt := ac.Topology, bc.Topology; at != nil && bt != nil {
		topology := func(name string, a, b *vmopv1.IntRange) {
			if a != nil && b != nil && (a.Default == nil || *a.Default != 0) {
				defaultWithin("cpuAdvanced.topology."+name, where, intBounds(a), intBounds(b),
					cmp.Compare[int32], intString, &issues)
			}
		}
		topology("coresPerSocket", at.CoresPerSocket, bt.CoresPerSocket)
		topology("vnumaNodeCount", at.VNUMANodeCount, bt.VNUMANodeCount)
	}

	boolean := func(name string, a, b *vmopv1.BoolPolicy) {
		if a != nil && a.Default != nil && fixed(b) && *a.Default != *b.Default {
			msg := "default %t is not supported"
			if where != "" {
				msg += " " + where
			}
			issues.notCompliantf("cpuAdvanced."+name, msg, *a.Default)
		}
	}
	boolean("nestedHardwareVirtualizationEnabled",
		ac.NestedHardwareVirtualizationEnabled, bc.NestedHardwareVirtualizationEnabled)
	boolean("performanceCountersEnabled",
		ac.PerformanceCountersEnabled, bc.PerformanceCountersEnabled)

	return issues
}

// DefaultsOf returns the VM spec that class gives a VM that sets nothing: the
// field of the VM at the path of each class policy that has a default, and no
// other field. A class field and its VM field have the same path, except that
// hardware.version is spec.minHardwareVersion. A class default NIC has no
// name, so the NICs are named eth0, eth1 and so on, in order.
//
// It leaves out the class fields that the VM has no field for:
// hardware.instanceStorage, whose volumes are created from the default, and
// the vmx-23 booleans cpuAdvanced.reservationLockedToMax and
// cpuAdvanced.topology.numaFixedAutoAffinityEnabled.
func DefaultsOf(class *vmopv1.VirtualMachineClassSpec) vmopv1.VirtualMachineSpec {
	var s vmopv1.VirtualMachineSpec
	if class == nil {
		return s
	}

	s.CPU = copyOf(intDefault(class.CPU))
	s.Memory = quantityOf(class.Memory)
	s.MinHardwareVersion = *ptrOr(intDefault(class.Hardware.Version))
	s.ReservedProfileName = copyOf(enumDefault(class.ReservedProfileName))

	var res vmopv1.VirtualMachineResourcesSpec
	res.Requests = resourcesOf(class.Resources.Requests)
	res.Limits = resourcesOf(class.Resources.Limits)
	setIfSet(&s.Resources, res)

	var hw vmopv1.VirtualMachineHardwareSpec
	if p := class.Hardware.VGPUs; p != nil {
		for _, d := range p.Default {
			hw.VGPUs = append(hw.VGPUs, vmopv1.VirtualMachineVGPUDevice{
				Name:        d.Name,
				ProfileName: d.ProfileName,
				Type:        d.Type,
				EnableUVM:   copyOf(d.EnableUVM),
			})
		}
	}
	if p := class.Hardware.DynamicDirectPathIODevices; p != nil {
		for _, d := range p.Default {
			hw.DynamicDirectPathIODevices = append(hw.DynamicDirectPathIODevices,
				vmopv1.VirtualMachineDynamicDirectPathIODevice{
					Name:        d.Name,
					VendorID:    ptr.To(d.VendorID),
					DeviceID:    ptr.To(d.DeviceID),
					CustomLabel: d.CustomLabel,
				})
		}
	}
	setIfSet(&s.Hardware, hw)

	var net vmopv1.VirtualMachineNetworkSpec
	if p := class.Network.Interfaces; p != nil {
		for i, t := range p.Default {
			net.Interfaces = append(net.Interfaces, vmopv1.VirtualMachineNetworkInterfaceSpec{
				Name:                                   fmt.Sprintf("eth%d", i),
				VirtualMachineNetworkInterfaceTemplate: *t.DeepCopy(),
			})
		}
	}
	setIfSet(&s.Network, net)

	setIfSet(&s.Advanced, advancedDefaultsOf(class.Advanced))
	setIfSet(&s.CPUAdvanced, cpuAdvancedDefaultsOf(class.CPUAdvanced))

	var mem vmopv1.VirtualMachineMemoryAdvancedSpec
	if p := class.MemoryAdvanced; p != nil {
		mem.HotAddEnabled = boolDefault(p.HotAddEnabled)
		mem.ReservationLockedToMax = boolDefault(p.ReservationLockedToMax)
	}
	setIfSet(&s.MemoryAdvanced, mem)

	var boot vmopv1.VirtualMachineBootOptions
	if p := class.BootOptions; p != nil {
		if p.Firmware != nil {
			boot.Firmware = p.Firmware.Default
		}
		if p.NetworkBootProtocol != nil {
			boot.NetworkBootProtocol = p.NetworkBootProtocol.Default
		}
		if p.BootDelay != nil {
			boot.BootDelay = p.BootDelay.Default.DeepCopy()
		}
		if p.BootRetry != nil {
			boot.BootRetry = p.BootRetry.Default
		}
		if p.BootRetryDelay != nil {
			boot.BootRetryDelay = p.BootRetryDelay.Default.DeepCopy()
		}
		if p.EFISecureBoot != nil {
			boot.EFISecureBoot = p.EFISecureBoot.Default
		}
	}
	setIfSet(&s.BootOptions, boot)

	return s
}

func advancedDefaultsOf(p *vmopv1.VirtualMachineClassAdvancedPolicy) vmopv1.VirtualMachineAdvancedSpec {
	var a vmopv1.VirtualMachineAdvancedSpec
	if p == nil {
		return a
	}
	a.PreferHTEnabled = boolDefault(p.PreferHTEnabled)
	a.HugePages1GEnabled = boolDefault(p.HugePages1GEnabled)
	a.TimeTrackerLowLatencyEnabled = boolDefault(p.TimeTrackerLowLatencyEnabled)
	a.CPUAffinityExclusiveNoStatsEnabled = boolDefault(p.CPUAffinityExclusiveNoStatsEnabled)
	a.VMXSwapEnabled = boolDefault(p.VMXSwapEnabled)
	if l := p.PNUMANodeAffinity; l != nil && l.Default != nil {
		a.PNUMANodeAffinity = slices.Clone(*l.Default)
	}
	if l := p.ExtraConfig; l != nil {
		a.ExtraConfig = slices.Clone(l.Default)
	}
	if l := p.ChangeBlockTracking; l != nil {
		a.ChangeBlockTracking = copyOf(l.Default)
	}
	if l := p.BootDiskCapacity; l != nil && l.Default != nil {
		a.BootDiskCapacity = ptr.To(l.Default.DeepCopy())
	}
	if l := p.DefaultVolumeProvisioningMode; l != nil {
		a.DefaultVolumeProvisioningMode = l.Default
	}
	return a
}

func cpuAdvancedDefaultsOf(p *vmopv1.VirtualMachineClassCPUAdvancedPolicy) vmopv1.VirtualMachineCPUAdvancedSpec {
	var a vmopv1.VirtualMachineCPUAdvancedSpec
	if p == nil {
		return a
	}
	if d := enumDefault(p.LatencySensitivity); d != nil {
		a.LatencySensitivity = ptr.To(vmopv1.VirtualMachineLatencySensitivityLevel(*d))
	}
	a.HotAddEnabled = boolDefault(p.HotAddEnabled)
	a.IOMMUEnabled = boolDefault(p.IOMMUEnabled)
	a.NestedHardwareVirtualizationEnabled = boolDefault(p.NestedHardwareVirtualizationEnabled)
	a.PerformanceCountersEnabled = boolDefault(p.PerformanceCountersEnabled)
	if t := p.Topology; t != nil {
		var topology vmopv1.VirtualMachineCPUTopologySpec
		topology.CoresPerSocket = copyOf(intDefault(t.CoresPerSocket))
		topology.VNUMANodeCount = copyOf(intDefault(t.VNUMANodeCount))
		setIfSet(&a.Topology, topology)
	}
	return a
}

func resourcesOf(p vmopv1.VirtualMachineClassResourcePolicy) *vmopv1.VirtualMachineResourceQuantity {
	var r vmopv1.VirtualMachineResourceQuantity
	if p.CPUFrequency != nil {
		r.CPUFrequency = copyOf(p.CPUFrequency.Default)
	}
	r.Memory = quantityOf(p.Memory)
	if reflect.ValueOf(r).IsZero() {
		return nil
	}
	return &r
}

func quantityOf(p *vmopv1.ResourceQuantityRange) *resource.Quantity {
	if p == nil || p.Default == nil {
		return nil
	}
	return ptr.To(p.Default.DeepCopy())
}

func intDefault(p *vmopv1.IntRange) *int32 {
	if p == nil {
		return nil
	}
	return p.Default
}

func boolDefault(p *vmopv1.BoolPolicy) *bool {
	if p == nil {
		return nil
	}
	return copyOf(p.Default)
}

func enumDefault(p *vmopv1.EnumPolicy) *string {
	if p == nil {
		return nil
	}
	return p.Default
}

// copyOf returns a pointer to a copy of what p points to, or nil.
func copyOf[T any](p *T) *T {
	if p == nil {
		return nil
	}
	return ptr.To(*p)
}

// setIfSet sets *dst to a pointer to v unless v is the zero value.
func setIfSet[T any](dst **T, v T) {
	if !reflect.ValueOf(v).IsZero() {
		*dst = &v
	}
}
