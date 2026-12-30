// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass

import (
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

// mergeResults returns what a VM can get in a zone from at least one of the
// classes. A class that is not available in the zone, or has no result yet, does
// not contribute, and the message of the Ready condition names it. Ready is True
// when one class is available. When none is, it is Unknown while a class has no
// result yet. The message of the Compatible condition names each class that is
// not compatible.
func mergeResults(classes []Result) statusT {
	var (
		available            []*statusT
		unavailable, pending []string
	)
	for i := range classes {
		switch {
		case classes[i].ready():
			available = append(available, classes[i].Status)
		case classes[i].pending():
			pending = append(pending, classes[i].Name)
		default:
			unavailable = append(unavailable, classes[i].Name)
		}
	}

	out := mergeSections(available)
	if len(available) == 0 {
		ready := pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonNoClassAvailable,
			"no class is available in the zone")
		if len(pending) > 0 {
			ready = pkgcond.UnknownCondition(
				vmopv1.VirtualMachineClassConditionReady,
				vmopv1.VirtualMachineClassReasonNotEvaluated,
				"waiting for the result of classes: %s",
				strings.Join(pending, ", "))
		}
		out.Conditions = []metav1.Condition{*ready}
		return out
	}

	ready := pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionReady)
	var messages []string
	if len(unavailable) > 0 {
		messages = append(messages, "classes not available in the zone: "+strings.Join(unavailable, ", "))
	}
	if len(pending) > 0 {
		messages = append(messages, "waiting for the result of classes: "+strings.Join(pending, ", "))
	}
	ready.Message = strings.Join(messages, "; ")
	out.Conditions = []metav1.Condition{*ready}
	if c := compatibleCondition(classes); c != nil {
		out.Conditions = append(out.Conditions, *c)
	}
	return out
}

type (
	statusT   = vmopv1.VirtualMachineClassInventoryStatus
	advancedT = vmopv1.VirtualMachineClassZoneAdvancedPolicy
	cpuT      = vmopv1.VirtualMachineClassCPUAdvancedPolicy
	memoryT   = vmopv1.VirtualMachineClassMemoryAdvancedPolicy
	bootT     = vmopv1.VirtualMachineClassBootOptionsPolicy
)

// mergeSections returns the sections of the policy that covers what at least one
// of the policies permits. The other fields are not set.
func mergeSections(zones []*statusT) statusT {
	return statusT{
		CPU:                 merge(zones, func(z *statusT) *vmopv1.IntRange { return z.CPU }, mergeInt),
		Memory:              merge(zones, func(z *statusT) *vmopv1.ResourceQuantityRange { return z.Memory }, mergeQuantity),
		Hardware:            mergeSection(zones, func(z *statusT) *vmopv1.VirtualMachineClassZoneHardware { return z.Hardware }, mergeHardware),
		Network:             mergeSection(zones, func(z *statusT) *vmopv1.VirtualMachineClassNetwork { return z.Network }, mergeNetwork),
		Resources:           mergeSection(zones, func(z *statusT) *vmopv1.VirtualMachineClassResources { return z.Resources }, mergeResources),
		Advanced:            mergeSection(zones, func(z *statusT) *advancedT { return z.Advanced }, mergeAdvanced),
		CPUAdvanced:         mergeSection(zones, func(z *statusT) *cpuT { return z.CPUAdvanced }, mergeCPUAdvanced),
		MemoryAdvanced:      mergeSection(zones, func(z *statusT) *memoryT { return z.MemoryAdvanced }, mergeMemoryAdvanced),
		BootOptions:         mergeSection(zones, func(z *statusT) *bootT { return z.BootOptions }, mergeBootOptions),
		ReservedProfileName: merge(zones, func(z *statusT) *vmopv1.EnumPolicy { return z.ReservedProfileName }, mergeEnum),
	}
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

// merge merges a field of the policies that have it, with both. A policy that
// omits the field does not add to what a VM can have, and the field is omitted when
// every policy omits it. A single policy is returned as is, so an inventory of one
// class shows the class's own policy.
//
// A VM of a class that omits the field leaves it unset. all tells both whether
// every policy has the field. When one does not, there is no common default, and a
// VM does not have to set the field: the min of a list and the required of an enum
// are dropped.
func merge[S any, T any, P interface {
	*T
	DeepCopy() *T
}](from []*S, get func(*S) P, both func(values []*T, all bool) *T) *T {

	values := collect(from, func(s *S) *T { return get(s) })
	switch {
	case len(values) == 0:
		return nil
	case len(from) == 1:
		return P(values[0]).DeepCopy()
	}
	return both(values, len(values) == len(from))
}

// mergeSection merges a section of fields with fields. A policy that omits the
// section omits each of its fields, so it has an empty one.
func mergeSection[S any, T any, P interface {
	*T
	DeepCopy() *T
}](from []*S, get func(*S) P, fields func([]*T) *T) *T {

	sections := make([]*T, len(from))
	found := false
	for i, s := range from {
		sections[i] = new(T)
		if v := get(s); v != nil {
			sections[i] = v
			found = true
		}
	}
	switch {
	case !found:
		return nil
	case len(from) == 1:
		return P(sections[0]).DeepCopy()
	}
	return fields(sections)
}

// same returns the value every policy has, or nil when one has none or two are
// different. It is also nil when all is false, because a policy that is not in
// from has none.
func same[S, T any](from []*S, all bool, get func(*S) *T) *T {
	values := collect(from, get)
	if !all || len(values) == 0 || len(values) != len(from) {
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

func mergeQuantity(rs []*vmopv1.ResourceQuantityRange, all bool) *vmopv1.ResourceQuantityRange {
	out := vmopv1.ResourceQuantityRange{
		Min: widest(rs, func(r *vmopv1.ResourceQuantityRange) *resource.Quantity { return r.Min },
			func(a, b resource.Quantity) bool { return a.Cmp(b) < 0 }),
		Max: widest(rs, func(r *vmopv1.ResourceQuantityRange) *resource.Quantity { return r.Max },
			func(a, b resource.Quantity) bool { return a.Cmp(b) > 0 }),
		Default: same(rs, all, func(r *vmopv1.ResourceQuantityRange) *resource.Quantity { return r.Default }),
	}
	return out.DeepCopy()
}

func mergeInt(rs []*vmopv1.IntRange, all bool) *vmopv1.IntRange {
	out := vmopv1.IntRange{
		Min:     widest(rs, func(r *vmopv1.IntRange) *int32 { return r.Min }, func(a, b int32) bool { return a < b }),
		Max:     widest(rs, func(r *vmopv1.IntRange) *int32 { return r.Max }, func(a, b int32) bool { return a > b }),
		Default: same(rs, all, func(r *vmopv1.IntRange) *int32 { return r.Default }),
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

// mergeCounts merges the count of each policy. A policy with no count sets no
// limit, so the result is nil when one policy has none. There is no min when all
// is false, see merge.
func mergeCounts[S any](from []*S, all bool, get func(*S) *vmopv1.CountRange) *vmopv1.CountRange {
	counts := collect(from, get)
	if len(counts) != len(from) {
		return nil
	}
	c := mergeCount(counts)
	if !all {
		return withoutMin(c)
	}
	return c
}

// mergeListCount merges the count of a list from the policies that permit an
// item. A policy with an empty allowed list permits none, so its count, or the lack
// of one, says nothing about how many items a VM can have. A VM of that class has
// no items, so there is then no min.
func mergeListCount[S, E any](
	from []*S,
	all bool,
	allowed func(*S) *[]E,
	count func(*S) *vmopv1.CountRange) *vmopv1.CountRange {

	some := make([]*S, 0, len(from))
	for _, p := range from {
		if l := allowed(p); l == nil || len(*l) > 0 {
			some = append(some, p)
		}
	}
	if len(some) == 0 {
		return mergeCounts(from, all, count)
	}
	return mergeCounts(some, all && len(some) == len(from), count)
}

// mergeFrequency compares the frequencies as MHz, so 2GHz and 2000MHz are the
// same.
func mergeFrequency(rs []*vmopv1.CPUFrequencyRange, all bool) *vmopv1.CPUFrequencyRange {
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
	if def := same(rs, all, func(r *vmopv1.CPUFrequencyRange) *int64 {
		if r.Default == nil {
			return nil
		}
		return ptr.To(mhz(*r.Default))
	}); def != nil {
		out.Default = rs[0].Default
	}
	return out.DeepCopy()
}

// mergeBool returns a policy whose value is only fixed when every policy fixes the
// same one.
func mergeBool(ps []*vmopv1.BoolPolicy, all bool) *vmopv1.BoolPolicy {
	out := &vmopv1.BoolPolicy{
		Default: same(ps, all, func(p *vmopv1.BoolPolicy) *bool { return p.Default }),
	}

	overrides := collect(ps, func(p *vmopv1.BoolPolicy) *bool { return p.AllowOverride })
	if len(overrides) == 0 {
		// Unset permits an override.
		return out.DeepCopy()
	}
	fixed := len(overrides) == len(ps) && out.Default != nil &&
		!slices.ContainsFunc(overrides, func(v *bool) bool { return *v })
	out.AllowOverride = ptr.To(!fixed)
	return out.DeepCopy()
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

func mergeEnum(ps []*vmopv1.EnumPolicy, all bool) *vmopv1.EnumPolicy {
	allowed := make([]*[]string, len(ps))
	required := all
	for i, p := range ps {
		allowed[i] = p.Allowed
		required = required && ptr.Deref(p.Required)
	}
	out := vmopv1.EnumPolicy{
		Default: same(ps, all, func(p *vmopv1.EnumPolicy) *string { return p.Default }),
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

	// Instance storage is not a policy, so it is only shown when every class has
	// the same.
	if v := same(hs, true, func(h *T) *vmopv1.InstanceStorage {
		if h.InstanceStorage == nil {
			return nil
		}
		return h.InstanceStorage.Default
	}); v != nil {
		out.InstanceStorage = &vmopv1.InstanceStoragePolicy{Default: v.DeepCopy()}
	}

	if out == (T{}) {
		return nil
	}
	return &out
}

func mergeVGPUs(ps []*vmopv1.VGPUDeviceResolvedListPolicy, all bool) *vmopv1.VGPUDeviceResolvedListPolicy {
	type (
		T = vmopv1.VGPUDeviceResolvedListPolicy
		E = vmopv1.VGPUDeviceResolvedAllowed
	)
	list := func(p *T) *[]E { return p.Allowed }
	allowed := mergeAllowed(ps, all, list,
		func(e *E) []string { return e.ProfileNames },
		func(e *E) *vmopv1.CountRange { return e.Count },
		func(names []string, count *vmopv1.CountRange, entries []*E) E {
			return E{ProfileNames: names, Count: count, EnableUVM: mergeUVM(entries)}
		})
	out := T{
		Count:   mergeListCount(ps, all, list, func(p *T) *vmopv1.CountRange { return p.Count }),
		Allowed: allowed,
	}
	if v := same(ps, all, func(p *T) *[]vmopv1.VGPUDevice { return nonEmpty(p.Default) }); v != nil {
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
	return mergeBool(ps, true)
}

// deviceKey is a DynamicDirectPathIODeviceMatcher that can be compared.
type deviceKey struct {
	vendorID, deviceID int64
}

func mergeDirectPathIODevices(
	ps []*vmopv1.DynamicDirectPathIODeviceResolvedListPolicy,
	all bool) *vmopv1.DynamicDirectPathIODeviceResolvedListPolicy {

	type (
		T = vmopv1.DynamicDirectPathIODeviceResolvedListPolicy
		E = vmopv1.DynamicDirectPathIODeviceResolvedAllowed
		M = vmopv1.DynamicDirectPathIODeviceMatcher
	)
	list := func(p *T) *[]E { return p.Allowed }
	allowed := mergeAllowed(ps, all, list,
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
		Count:   mergeListCount(ps, all, list, func(p *T) *vmopv1.CountRange { return p.Count }),
		Allowed: allowed,
	}
	if v := same(ps, all, func(p *T) *[]vmopv1.DynamicDirectPathIODevice { return nonEmpty(p.Default) }); v != nil {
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
// It returns nil, which permits any device, when one policy has no allowed list,
// or when the result has more entries than the schema permits.
func mergeAllowed[P, E any, K comparable](
	policies []*P,
	all bool,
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
		whole := len(g.entries) == len(policies) &&
			!slices.ContainsFunc(g.entries, func(e *E) bool { return len(keys(e)) != len(g.keys) })
		c := mergeCounts(g.entries, all && whole, count)
		out = append(out, build(g.keys, c, g.entries))
	}
	return &out
}

func mergeNetwork(ns []*vmopv1.VirtualMachineClassNetwork) *vmopv1.VirtualMachineClassNetwork {
	type T = vmopv1.NetworkInterfaceListPolicy

	interfaces := merge(ns, func(n *vmopv1.VirtualMachineClassNetwork) *T { return n.Interfaces },
		func(ps []*T, all bool) *T {
			out := T{Count: mergeCounts(ps, all, func(p *T) *vmopv1.CountRange { return p.Count })}
			if v := same(ps, all, func(p *T) *[]vmopv1.VirtualMachineNetworkInterfaceTemplate {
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
	return &T{
		Requests: section(func(r *T) *vmopv1.VirtualMachineClassResourcePolicy { return &r.Requests }),
		Limits:   section(func(r *T) *vmopv1.VirtualMachineClassResourcePolicy { return &r.Limits }),
	}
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
		}, sameOrEmpty),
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
}](ps []P, all bool) *T {
	if !all || slices.ContainsFunc(ps, func(p P) bool { return !apiequality.Semantic.DeepEqual(p, ps[0]) }) {
		return new(T)
	}
	return ps[0].DeepCopy()
}

func mergeBootOptions(ps []*bootT) *bootT {
	return &bootT{
		Firmware:            merge(ps, func(p *bootT) *vmopv1.FirmwarePolicy { return p.Firmware }, sameOrEmpty),
		NetworkBootProtocol: merge(ps, func(p *bootT) *vmopv1.NetworkBootProtocolPolicy { return p.NetworkBootProtocol }, sameOrEmpty),
		BootDelay:           merge(ps, func(p *bootT) *vmopv1.BootDelayPolicy { return p.BootDelay }, sameOrEmpty),
		BootRetry:           merge(ps, func(p *bootT) *vmopv1.BootRetryPolicy { return p.BootRetry }, sameOrEmpty),
		BootRetryDelay:      merge(ps, func(p *bootT) *vmopv1.BootRetryDelayPolicy { return p.BootRetryDelay }, sameOrEmpty),
		EFISecureBoot:       merge(ps, func(p *bootT) *vmopv1.EFISecureBootPolicy { return p.EFISecureBoot }, sameOrEmpty),
	}
}

// mergeInt32List returns a policy that permits a value when at least one of the
// policies does.
func mergeInt32List(ps []*vmopv1.Int32ListPolicy, all bool) *vmopv1.Int32ListPolicy {
	type T = vmopv1.Int32ListPolicy

	allowed := make([]*[]int32, len(ps))
	for i, p := range ps {
		allowed[i] = p.Allowed
	}
	out := T{
		Count: mergeListCount(ps, all,
			func(p *T) *[]int32 { return p.Allowed },
			func(p *T) *vmopv1.CountRange { return p.Count }),
		Default: same(ps, all, func(p *T) *[]int32 { return p.Default }),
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
		Topology: mergeSection(ps, func(p *cpuT) *topologyT { return p.Topology },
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
