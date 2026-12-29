// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/pkg/vmclass/policy"
)

// maxAllowedItems is the most items the schema permits in the allowed list of
// an enum, an integer list or a resolved device policy.
const maxAllowedItems = 256

// ClassZones is the zones of the system inventory of one class.
type ClassZones struct {
	// Name is the name of the class.
	Name string

	// Zones is empty when the class has no system inventory.
	Zones []vmopv1.VirtualMachineClassZoneStatus
}

// SetMergedInventoryStatus sets the status of an inventory that covers several
// classes to what a VM can get from at least one of them in each named zone.
// The result does not depend on the order of the classes.
//
// A class that is not available in a zone does not contribute to the zone, and
// the message of the zone's Ready condition names it.
func SetMergedInventoryStatus(
	inv *vmopv1.VirtualMachineClassInventory,
	classes []ClassZones,
	zoneNames []string) {

	classes = slices.Clone(classes)
	slices.SortFunc(classes, func(a, b ClassZones) int { return cmp.Compare(a.Name, b.Name) })

	selected := make([][]vmopv1.VirtualMachineClassZoneStatus, len(classes))
	for i := range classes {
		selected[i] = SelectZones(classes[i].Zones, zoneNames)
	}

	old := zoneConditions(inv)
	// Every element of selected has the same zones in the same order.
	names := SelectZones(nil, zoneNames)
	out := make([]vmopv1.VirtualMachineClassZoneStatus, 0, len(names))
	for i := range names {
		var (
			available   []*vmopv1.VirtualMachineClassZoneStatus
			unavailable []string
		)
		for j := range classes {
			if z := &selected[j][i]; zoneReady(z) {
				available = append(available, z)
			} else {
				unavailable = append(unavailable, classes[j].Name)
			}
		}

		var c *metav1.Condition
		if len(available) > 0 {
			c = pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionReady)
			if len(unavailable) > 0 {
				c.Message = "classes not available in the zone: " + strings.Join(unavailable, ", ")
			}
		} else {
			c = pkgcond.FalseCondition(
				vmopv1.VirtualMachineClassConditionReady,
				vmopv1.VirtualMachineClassReasonNoClassAvailable,
				"no class is available in the zone")
		}

		z := mergeZones(available)
		z.Name = names[i].Name
		z.Conditions = setCondition(slices.Clone(old[z.Name]), c, inv.Generation)
		out = append(out, z)
	}
	setInventoryZones(inv, out)
}

type (
	zoneStatusT = vmopv1.VirtualMachineClassZoneStatus
	advancedT   = vmopv1.VirtualMachineClassZoneAdvancedPolicy
	cpuT        = vmopv1.VirtualMachineClassCPUAdvancedPolicy
	memoryT     = vmopv1.VirtualMachineClassMemoryAdvancedPolicy
	bootT       = vmopv1.VirtualMachineClassBootOptionsPolicy
)

// mergeZones returns the sections of the policy that covers what at least one
// of the zone policies permits. Name and Conditions are not set.
func mergeZones(zones []*zoneStatusT) zoneStatusT {
	out := zoneStatusT{
		CPU:                 merge(zones, func(z *zoneStatusT) *vmopv1.ResourceQuantityRange { return z.CPU }, mergeQuantity),
		Memory:              merge(zones, func(z *zoneStatusT) *vmopv1.ResourceQuantityRange { return z.Memory }, mergeQuantity),
		Hardware:            merge(zones, func(z *zoneStatusT) *vmopv1.VirtualMachineClassZoneHardware { return z.Hardware }, mergeHardware),
		Network:             merge(zones, func(z *zoneStatusT) *vmopv1.VirtualMachineClassNetwork { return z.Network }, mergeNetwork),
		Resources:           merge(zones, func(z *zoneStatusT) *vmopv1.VirtualMachineClassResources { return z.Resources }, mergeResources),
		Advanced:            merge(zones, func(z *zoneStatusT) *advancedT { return z.Advanced }, mergeAdvanced),
		CPUAdvanced:         merge(zones, func(z *zoneStatusT) *cpuT { return z.CPUAdvanced }, mergeCPUAdvanced),
		MemoryAdvanced:      merge(zones, func(z *zoneStatusT) *memoryT { return z.MemoryAdvanced }, mergeMemoryAdvanced),
		BootOptions:         merge(zones, func(z *zoneStatusT) *bootT { return z.BootOptions }, mergeBootOptions),
		ReservedProfileName: merge(zones, reservedProfileName, mergeEnum),
	}
	dropRequirements(&out, zones)
	return out
}

func vgpus(z *zoneStatusT) *vmopv1.VGPUDeviceResolvedListPolicy {
	if z.Hardware == nil {
		return nil
	}
	return z.Hardware.VGPUs
}

func directPathIODevices(z *zoneStatusT) *vmopv1.DynamicDirectPathIODeviceResolvedListPolicy {
	if z.Hardware == nil {
		return nil
	}
	return z.Hardware.DynamicDirectPathIODevices
}

func networkInterfaces(z *zoneStatusT) *vmopv1.NetworkInterfaceListPolicy {
	if z.Network == nil {
		return nil
	}
	return z.Network.Interfaces
}

func pnumaNodeAffinity(z *zoneStatusT) *vmopv1.Int32ListPolicy {
	if z.Advanced == nil {
		return nil
	}
	return z.Advanced.PNUMANodeAffinity
}

func latencySensitivity(z *zoneStatusT) *vmopv1.EnumPolicy {
	if z.CPUAdvanced == nil {
		return nil
	}
	return z.CPUAdvanced.LatencySensitivity
}

func reservedProfileName(z *zoneStatusT) *vmopv1.EnumPolicy {
	return z.ReservedProfileName
}

// dropRequirements removes from out, the merge of zones, each requirement to
// set a field that not every zone policy has: the min of a list and the
// required of an enum. A VM of a class that omits the field can leave it unset.
func dropRequirements(out *zoneStatusT, zones []*zoneStatusT) {
	if p := omittedByOne(out, zones, vgpus); p != nil {
		p.Count = withoutMin(p.Count)
		if p.Allowed != nil {
			for i := range *p.Allowed {
				e := &(*p.Allowed)[i]
				e.Count = withoutMin(e.Count)
			}
		}
	}
	if p := omittedByOne(out, zones, directPathIODevices); p != nil {
		p.Count = withoutMin(p.Count)
		if p.Allowed != nil {
			for i := range *p.Allowed {
				e := &(*p.Allowed)[i]
				e.Count = withoutMin(e.Count)
			}
		}
	}
	if p := omittedByOne(out, zones, networkInterfaces); p != nil {
		p.Count = withoutMin(p.Count)
	}
	if p := omittedByOne(out, zones, pnumaNodeAffinity); p != nil {
		p.Count = withoutMin(p.Count)
	}
	if p := omittedByOne(out, zones, latencySensitivity); p != nil {
		p.Required = nil
	}
	if p := omittedByOne(out, zones, reservedProfileName); p != nil {
		p.Required = nil
	}
}

// omittedByOne returns the field of out when at least one of the zone policies
// omits it, and nil otherwise.
func omittedByOne[T any](out *zoneStatusT, zones []*zoneStatusT, get func(*zoneStatusT) *T) *T {
	if len(collect(zones, get)) == len(zones) {
		return nil
	}
	return get(out)
}

// withoutMin returns the count with no min, or nil when nothing is left.
func withoutMin(c *vmopv1.CountRange) *vmopv1.CountRange {
	if c == nil || c.Max == nil {
		return nil
	}
	return &vmopv1.CountRange{Max: c.Max}
}

// collect returns the values of a field for the policies that have it.
func collect[S, T any](from []*S, get func(*S) *T) []*T {
	var out []*T
	for _, s := range from {
		if v := get(s); v != nil {
			out = append(out, v)
		}
	}
	return out
}

// merge merges a field of the policies that have it. A policy that omits the
// field does not contribute, and the field is omitted when every policy omits
// it. A single value is returned as is, so an inventory of one class shows the
// class's own policy.
func merge[S any, T any, P interface {
	*T
	DeepCopy() *T
}](from []*S, get func(*S) P, both func([]*T) *T) *T {

	values := collect(from, func(s *S) *T { return get(s) })
	switch len(values) {
	case 0:
		return nil
	case 1:
		return P(values[0]).DeepCopy()
	}
	return both(values)
}

// same returns the value every policy has, or nil when one has none or two are
// different.
func same[S, T any](from []*S, get func(*S) *T) *T {
	values := collect(from, get)
	if len(values) == 0 || len(values) != len(from) {
		return nil
	}
	for _, v := range values[1:] {
		if !apiequality.Semantic.DeepEqual(v, values[0]) {
			return nil
		}
	}
	return values[0]
}

// widest returns the bound that no other bound is outside of, or nil when one
// policy has no bound. outside reports whether a is outside of b.
func widest[S, T any](from []*S, get func(*S) *T, outside func(a, b T) bool) *T {
	var out *T
	for _, s := range from {
		v := get(s)
		if v == nil {
			return nil
		}
		if out == nil || outside(*v, *out) {
			out = v
		}
	}
	return out
}

func mergeQuantity(rs []*vmopv1.ResourceQuantityRange) *vmopv1.ResourceQuantityRange {
	out := vmopv1.ResourceQuantityRange{
		Min: widest(rs, func(r *vmopv1.ResourceQuantityRange) *resource.Quantity { return r.Min },
			func(a, b resource.Quantity) bool { return a.Cmp(b) < 0 }),
		Max: widest(rs, func(r *vmopv1.ResourceQuantityRange) *resource.Quantity { return r.Max },
			func(a, b resource.Quantity) bool { return a.Cmp(b) > 0 }),
		Default: same(rs, func(r *vmopv1.ResourceQuantityRange) *resource.Quantity { return r.Default }),
	}
	return out.DeepCopy()
}

func mergeInt(rs []*vmopv1.IntRange) *vmopv1.IntRange {
	out := vmopv1.IntRange{
		Min:     widest(rs, func(r *vmopv1.IntRange) *int32 { return r.Min }, func(a, b int32) bool { return a < b }),
		Max:     widest(rs, func(r *vmopv1.IntRange) *int32 { return r.Max }, func(a, b int32) bool { return a > b }),
		Default: same(rs, func(r *vmopv1.IntRange) *int32 { return r.Default }),
	}
	return out.DeepCopy()
}

func mergeCount(rs []*vmopv1.CountRange) *vmopv1.CountRange {
	out := vmopv1.CountRange{
		Min: widest(rs, func(r *vmopv1.CountRange) *int32 { return r.Min }, func(a, b int32) bool { return a < b }),
		Max: widest(rs, func(r *vmopv1.CountRange) *int32 { return r.Max }, func(a, b int32) bool { return a > b }),
	}
	if out.Min == nil && out.Max == nil {
		return nil
	}
	return out.DeepCopy()
}

// mergeCounts merges the count of each policy. No count is open, so the result
// is nil when one policy has none.
func mergeCounts[S any](from []*S, get func(*S) *vmopv1.CountRange) *vmopv1.CountRange {
	counts := collect(from, get)
	if len(counts) != len(from) {
		return nil
	}
	return mergeCount(counts)
}

// mergeFrequency compares the frequencies as MHz, so 2GHz and 2000MHz are the
// same.
func mergeFrequency(rs []*vmopv1.CPUFrequencyRange) *vmopv1.CPUFrequencyRange {
	mhz := func(f vmopv1.CPUFrequency) int64 {
		v, _ := f.MHzValue()
		return v
	}
	out := vmopv1.CPUFrequencyRange{
		Min: widest(rs, func(r *vmopv1.CPUFrequencyRange) *vmopv1.CPUFrequency { return r.Min },
			func(a, b vmopv1.CPUFrequency) bool { return mhz(a) < mhz(b) }),
		Max: widest(rs, func(r *vmopv1.CPUFrequencyRange) *vmopv1.CPUFrequency { return r.Max },
			func(a, b vmopv1.CPUFrequency) bool { return mhz(a) > mhz(b) }),
	}
	if def := same(rs, func(r *vmopv1.CPUFrequencyRange) *int64 {
		if r.Default == nil {
			return nil
		}
		return ptr.To(mhz(*r.Default))
	}); def != nil {
		out.Default = rs[0].Default
	}
	return out.DeepCopy()
}

// mergeBool returns a policy whose default is true when one policy's is. The
// value is only fixed when every policy fixes the same one.
func mergeBool(ps []*vmopv1.BoolPolicy) *vmopv1.BoolPolicy {
	def := func(p *vmopv1.BoolPolicy) *bool { return p.Default }

	out := &vmopv1.BoolPolicy{Default: mergeBoolDefault(ps, def)}

	overrides := collect(ps, func(p *vmopv1.BoolPolicy) *bool { return p.AllowOverride })
	if len(overrides) == 0 {
		// Unset permits an override.
		return out
	}
	fixed := len(overrides) == len(ps) && same(ps, def) != nil &&
		!slices.ContainsFunc(overrides, func(v *bool) bool { return *v })
	out.AllowOverride = ptr.To(!fixed)
	return out
}

// mergeBoolDefault returns the default every policy has, or else true when one
// policy has true.
func mergeBoolDefault[T any](ps []*T, def func(*T) *bool) *bool {
	if v := same(ps, def); v != nil {
		return ptr.To(*v)
	}
	if slices.ContainsFunc(ps, func(p *T) bool { return ptr.Deref(def(p)) }) {
		return ptr.To(true)
	}
	return nil
}

// union returns every item of the lists once, in the order they first appear.
// It returns nil, which permits any value, when one list is nil, or when the
// result has more items than the schema permits.
func union[T comparable](lists []*[]T) *[]T {
	out := []T{}
	for _, l := range lists {
		if l == nil {
			return nil
		}
		for _, v := range *l {
			if !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	if len(out) > maxAllowedItems {
		return nil
	}
	return &out
}

func mergeEnum(ps []*vmopv1.EnumPolicy) *vmopv1.EnumPolicy {
	allowed := make([]*[]string, len(ps))
	required := true
	for i, p := range ps {
		allowed[i] = p.Allowed
		required = required && ptr.Deref(p.Required)
	}
	out := vmopv1.EnumPolicy{
		Default: same(ps, func(p *vmopv1.EnumPolicy) *string { return p.Default }),
		Allowed: union(allowed),
	}
	if required {
		out.Required = ptr.To(true)
	}
	return out.DeepCopy()
}

func mergeHardware(hs []*vmopv1.VirtualMachineClassZoneHardware) *vmopv1.VirtualMachineClassZoneHardware {
	type T = vmopv1.VirtualMachineClassZoneHardware

	out := T{
		VGPUs: merge(hs, func(h *T) *vmopv1.VGPUDeviceResolvedListPolicy { return h.VGPUs }, mergeVGPUs),
		DynamicDirectPathIODevices: merge(hs, func(h *T) *vmopv1.DynamicDirectPathIODeviceResolvedListPolicy {
			return h.DynamicDirectPathIODevices
		}, mergeDirectPathIODevices),
		Version: merge(hs, func(h *T) *vmopv1.IntRange { return h.Version }, mergeInt),
	}

	// Instance storage is not a policy, so it is only shown when the classes
	// that have it have the same.
	storage := collect(hs, func(h *T) *vmopv1.InstanceStorage {
		if h.InstanceStorage == nil {
			return nil
		}
		return h.InstanceStorage.Default
	})
	if v := same(storage, func(s *vmopv1.InstanceStorage) *vmopv1.InstanceStorage { return s }); v != nil {
		out.InstanceStorage = &vmopv1.InstanceStoragePolicy{Default: v.DeepCopy()}
	}

	if out == (T{}) {
		return nil
	}
	return &out
}

func mergeVGPUs(ps []*vmopv1.VGPUDeviceResolvedListPolicy) *vmopv1.VGPUDeviceResolvedListPolicy {
	type (
		T = vmopv1.VGPUDeviceResolvedListPolicy
		E = vmopv1.VGPUDeviceResolvedAllowed
	)
	allowed := mergeAllowed(ps,
		func(p *T) *[]E { return p.Allowed },
		func(e *E) []string { return e.ProfileNames },
		func(e *E) *vmopv1.CountRange { return e.Count },
		func(names []string, count *vmopv1.CountRange, entries []*E) E {
			return E{ProfileNames: names, Count: count, EnableUVM: mergeUVM(entries)}
		})
	out := T{
		Count:   mergeCounts(ps, func(p *T) *vmopv1.CountRange { return p.Count }),
		Allowed: allowed,
	}
	if v := same(ps, func(p *T) *[]vmopv1.VGPUDevice { return nonEmpty(p.Default) }); v != nil {
		out.Default = *v
	}
	return out.DeepCopy()
}

// mergeUVM merges the unified virtual memory policy of the entries that permit
// the same devices. An entry with no policy permits any value, so the merged
// value is then not fixed.
func mergeUVM(entries []*vmopv1.VGPUDeviceResolvedAllowed) *vmopv1.BoolPolicy {
	ps := make([]*vmopv1.BoolPolicy, len(entries))
	listed := false
	for i, e := range entries {
		ps[i] = &vmopv1.BoolPolicy{}
		if e.EnableUVM != nil {
			ps[i] = e.EnableUVM
			listed = true
		}
	}
	if !listed {
		return nil
	}
	return mergeBool(ps)
}

// deviceKey is a DynamicDirectPathIODeviceMatcher that can be compared.
type deviceKey struct {
	vendorID, deviceID int64
}

func mergeDirectPathIODevices(
	ps []*vmopv1.DynamicDirectPathIODeviceResolvedListPolicy) *vmopv1.DynamicDirectPathIODeviceResolvedListPolicy {

	type (
		T = vmopv1.DynamicDirectPathIODeviceResolvedListPolicy
		E = vmopv1.DynamicDirectPathIODeviceResolvedAllowed
		M = vmopv1.DynamicDirectPathIODeviceMatcher
	)
	allowed := mergeAllowed(ps,
		func(p *T) *[]E { return p.Allowed },
		func(e *E) []deviceKey {
			keys := make([]deviceKey, len(e.Devices))
			for i, d := range e.Devices {
				keys[i] = deviceKey{vendorID: ptr.Deref(d.VendorID), deviceID: ptr.Deref(d.DeviceID)}
			}
			return keys
		},
		func(e *E) *vmopv1.CountRange { return e.Count },
		func(keys []deviceKey, count *vmopv1.CountRange, _ []*E) E {
			devices := make([]M, len(keys))
			for i, k := range keys {
				devices[i] = M{VendorID: ptr.To(k.vendorID), DeviceID: ptr.To(k.deviceID)}
			}
			return E{Devices: devices, Count: count}
		})
	out := T{
		Count:   mergeCounts(ps, func(p *T) *vmopv1.CountRange { return p.Count }),
		Allowed: allowed,
	}
	if v := same(ps, func(p *T) *[]vmopv1.DynamicDirectPathIODevice { return nonEmpty(p.Default) }); v != nil {
		out.Default = *v
	}
	return out.DeepCopy()
}

func nonEmpty[T any](s []T) *[]T {
	if len(s) == 0 {
		return nil
	}
	return &s
}

// mergeAllowed merges the allowed entries of device policies, so each device is
// in one entry, as in the policy of one class. The devices that the same
// entries of the policies permit stay together, and their count is the merged
// count of those entries.
//
// The count of an entry is shared by its devices, so a min is only kept when
// every policy has an entry with exactly these devices. Otherwise a VM can meet
// the min with another device, or can be of a class that has no min.
//
// It returns nil when the result has more entries than the schema permits.
func mergeAllowed[P, E any, K comparable](
	policies []*P,
	allowed func(*P) *[]E,
	keys func(*E) []K,
	count func(*E) *vmopv1.CountRange,
	build func([]K, *vmopv1.CountRange, []*E) E) *[]E {

	type group struct {
		keys    []K
		entries []*E
	}
	var (
		order   []K
		entries = map[K][]*E{}
		ids     = map[K]string{}
	)
	for i, p := range policies {
		list := allowed(p)
		if list == nil {
			return nil
		}
		for j := range *list {
			e := &(*list)[j]
			for _, k := range keys(e) {
				if _, ok := entries[k]; !ok {
					order = append(order, k)
				}
				entries[k] = append(entries[k], e)
				ids[k] += strconv.Itoa(i) + "/" + strconv.Itoa(j) + ","
			}
		}
	}

	var (
		groups []*group
		byID   = map[string]*group{}
	)
	for _, k := range order {
		g := byID[ids[k]]
		if g == nil {
			g = &group{entries: entries[k]}
			byID[ids[k]] = g
			groups = append(groups, g)
		}
		g.keys = append(g.keys, k)
	}

	if len(groups) > maxAllowedItems {
		return nil
	}

	out := make([]E, 0, len(groups))
	for _, g := range groups {
		c := mergeCounts(g.entries, count)
		whole := len(g.entries) == len(policies) &&
			!slices.ContainsFunc(g.entries, func(e *E) bool { return len(keys(e)) != len(g.keys) })
		if !whole {
			c = withoutMin(c)
		}
		out = append(out, build(g.keys, c, g.entries))
	}
	return &out
}

func mergeNetwork(ns []*vmopv1.VirtualMachineClassNetwork) *vmopv1.VirtualMachineClassNetwork {
	type T = vmopv1.NetworkInterfaceListPolicy

	interfaces := merge(ns, func(n *vmopv1.VirtualMachineClassNetwork) *T { return n.Interfaces },
		func(ps []*T) *T {
			out := T{Count: mergeCounts(ps, func(p *T) *vmopv1.CountRange { return p.Count })}
			if v := same(ps, func(p *T) *[]vmopv1.VirtualMachineNetworkInterfaceTemplate {
				return nonEmpty(p.Default)
			}); v != nil {
				out.Default = *v
			}
			return out.DeepCopy()
		})
	if interfaces == nil {
		return nil
	}
	return &vmopv1.VirtualMachineClassNetwork{Interfaces: interfaces}
}

func mergeResources(rs []*vmopv1.VirtualMachineClassResources) *vmopv1.VirtualMachineClassResources {
	type T = vmopv1.VirtualMachineClassResources

	section := func(get func(*T) *vmopv1.VirtualMachineClassResourcePolicy) vmopv1.VirtualMachineClassResourcePolicy {
		return vmopv1.VirtualMachineClassResourcePolicy{
			CPUFrequency: merge(rs, func(r *T) *vmopv1.CPUFrequencyRange { return get(r).CPUFrequency }, mergeFrequency),
			Memory:       merge(rs, func(r *T) *vmopv1.ResourceQuantityRange { return get(r).Memory }, mergeQuantity),
		}
	}
	out := &T{
		Requests: section(func(r *T) *vmopv1.VirtualMachineClassResourcePolicy { return &r.Requests }),
		Limits:   section(func(r *T) *vmopv1.VirtualMachineClassResourcePolicy { return &r.Limits }),
	}

	// The defaults can come from different classes, when one omits the request
	// and another omits the limit. A request default above the limit default is
	// then not a default of any class, and the schema rejects it.
	req, reqOK := out.Requests.CPUFrequency.MHzDefault()
	limit, limitOK := out.Limits.CPUFrequency.MHzDefault()
	if reqOK && limitOK && req > limit {
		out.Requests.CPUFrequency.Default = nil
		out.Limits.CPUFrequency.Default = nil
	}
	if r, l := out.Requests.Memory, out.Limits.Memory; r != nil && l != nil &&
		r.Default != nil && l.Default != nil && r.Default.Cmp(*l.Default) > 0 {

		r.Default = nil
		l.Default = nil
	}
	return out
}

func mergeAdvanced(ps []*advancedT) *advancedT {
	b := func(get func(*advancedT) *vmopv1.BoolPolicy) *vmopv1.BoolPolicy {
		return merge(ps, get, mergeBool)
	}
	return &advancedT{
		PreferHTEnabled:                    b(func(p *advancedT) *vmopv1.BoolPolicy { return p.PreferHTEnabled }),
		HugePages1GEnabled:                 b(func(p *advancedT) *vmopv1.BoolPolicy { return p.HugePages1GEnabled }),
		TimeTrackerLowLatencyEnabled:       b(func(p *advancedT) *vmopv1.BoolPolicy { return p.TimeTrackerLowLatencyEnabled }),
		CPUAffinityExclusiveNoStatsEnabled: b(func(p *advancedT) *vmopv1.BoolPolicy { return p.CPUAffinityExclusiveNoStatsEnabled }),
		VMXSwapEnabled:                     b(func(p *advancedT) *vmopv1.BoolPolicy { return p.VMXSwapEnabled }),
		PNUMANodeAffinity: merge(ps, func(p *advancedT) *vmopv1.Int32ListPolicy {
			return p.PNUMANodeAffinity
		}, mergeInt32List),
		ChangeBlockTracking: merge(ps, func(p *advancedT) *vmopv1.ChangeBlockTrackingPolicy {
			return p.ChangeBlockTracking
		}, func(ps []*vmopv1.ChangeBlockTrackingPolicy) *vmopv1.ChangeBlockTrackingPolicy {
			return &vmopv1.ChangeBlockTrackingPolicy{
				Default: mergeBoolDefault(ps, func(p *vmopv1.ChangeBlockTrackingPolicy) *bool { return p.Default }),
			}
		}),
		BootDiskCapacity: merge(ps, func(p *advancedT) *vmopv1.BootDiskCapacityPolicy {
			return p.BootDiskCapacity
		}, sameOrEmpty),
		DefaultVolumeProvisioningMode: merge(ps, func(p *advancedT) *vmopv1.VolumeProvisioningModePolicy {
			return p.DefaultVolumeProvisioningMode
		}, sameOrEmpty),
	}
}

// sameOrEmpty merges a setting that only has a default. The default is kept
// when every policy has the same one.
func sameOrEmpty[T any, P interface {
	*T
	DeepCopy() *T
}](ps []P) *T {
	first := ps[0]
	for _, p := range ps[1:] {
		if !apiequality.Semantic.DeepEqual(p, first) {
			return new(T)
		}
	}
	return first.DeepCopy()
}

func mergeBootOptions(ps []*bootT) *bootT {
	out := &bootT{
		Firmware:            merge(ps, func(p *bootT) *vmopv1.FirmwarePolicy { return p.Firmware }, sameOrEmpty),
		NetworkBootProtocol: merge(ps, func(p *bootT) *vmopv1.NetworkBootProtocolPolicy { return p.NetworkBootProtocol }, sameOrEmpty),
		BootDelay:           merge(ps, func(p *bootT) *vmopv1.BootDelayPolicy { return p.BootDelay }, sameOrEmpty),
		BootRetry:           merge(ps, func(p *bootT) *vmopv1.BootRetryPolicy { return p.BootRetry }, sameOrEmpty),
		BootRetryDelay:      merge(ps, func(p *bootT) *vmopv1.BootRetryDelayPolicy { return p.BootRetryDelay }, sameOrEmpty),
		EFISecureBoot:       merge(ps, func(p *bootT) *vmopv1.EFISecureBootPolicy { return p.EFISecureBoot }, sameOrEmpty),
	}
	// The schema rejects a retry delay default with no retry default of
	// Enabled, which the merge can have when the retry defaults are different.
	if out.BootRetryDelay != nil &&
		(out.BootRetry == nil || out.BootRetry.Default != vmopv1.VirtualMachineBootOptionsBootRetryEnabled) {
		out.BootRetryDelay.Default = nil
	}
	return out
}

// mergeInt32List returns a policy that permits a value when at least one of the
// policies does.
func mergeInt32List(ps []*vmopv1.Int32ListPolicy) *vmopv1.Int32ListPolicy {
	type T = vmopv1.Int32ListPolicy

	allowed := make([]*[]int32, len(ps))
	for i, p := range ps {
		allowed[i] = p.Allowed
	}
	out := T{
		Count:   mergeCounts(ps, func(p *T) *vmopv1.CountRange { return p.Count }),
		Default: same(ps, func(p *T) *[]int32 { return p.Default }),
		Allowed: union(allowed),
	}

	denied := func(v int32) bool {
		return !slices.ContainsFunc(ps, func(p *T) bool { return policy.PermitsInt32(p, v) })
	}
	if out.Allowed != nil {
		*out.Allowed = slices.DeleteFunc(*out.Allowed, denied)
		return out.DeepCopy()
	}

	// A policy with no allowed list permits every value it does not deny, so a
	// value that no policy permits is in one of the denied lists.
	for _, p := range ps {
		for _, v := range p.Denied {
			if denied(v) && !slices.Contains(out.Denied, v) {
				out.Denied = append(out.Denied, v)
			}
		}
	}
	slices.Sort(out.Denied)
	return out.DeepCopy()
}

func mergeCPUAdvanced(ps []*cpuT) *cpuT {
	type topologyT = vmopv1.VirtualMachineClassCPUTopologyPolicy

	b := func(get func(*cpuT) *vmopv1.BoolPolicy) *vmopv1.BoolPolicy {
		return merge(ps, get, mergeBool)
	}
	return &cpuT{
		Topology: merge(ps, func(p *cpuT) *topologyT { return p.Topology },
			func(ts []*topologyT) *topologyT {
				return &topologyT{
					CoresPerSocket: merge(ts, func(t *topologyT) *vmopv1.IntRange { return t.CoresPerSocket }, mergeInt),
					VNUMANodeCount: merge(ts, func(t *topologyT) *vmopv1.IntRange { return t.VNUMANodeCount }, mergeInt),
					NUMAFixedAutoAffinityEnabled: merge(ts, func(t *topologyT) *vmopv1.BoolPolicy {
						return t.NUMAFixedAutoAffinityEnabled
					}, mergeBool),
				}
			}),
		LatencySensitivity:                  merge(ps, func(p *cpuT) *vmopv1.EnumPolicy { return p.LatencySensitivity }, mergeEnum),
		HotAddEnabled:                       b(func(p *cpuT) *vmopv1.BoolPolicy { return p.HotAddEnabled }),
		IOMMUEnabled:                        b(func(p *cpuT) *vmopv1.BoolPolicy { return p.IOMMUEnabled }),
		NestedHardwareVirtualizationEnabled: b(func(p *cpuT) *vmopv1.BoolPolicy { return p.NestedHardwareVirtualizationEnabled }),
		PerformanceCountersEnabled:          b(func(p *cpuT) *vmopv1.BoolPolicy { return p.PerformanceCountersEnabled }),
		ReservationLockedToMax:              b(func(p *cpuT) *vmopv1.BoolPolicy { return p.ReservationLockedToMax }),
	}
}

func mergeMemoryAdvanced(ps []*memoryT) *memoryT {
	return &memoryT{
		HotAddEnabled:          merge(ps, func(p *memoryT) *vmopv1.BoolPolicy { return p.HotAddEnabled }, mergeBool),
		ReservationLockedToMax: merge(ps, func(p *memoryT) *vmopv1.BoolPolicy { return p.ReservationLockedToMax }, mergeBool),
	}
}
