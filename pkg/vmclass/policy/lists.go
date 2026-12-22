// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"fmt"
	"path"
	"slices"
	"strings"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// IntersectInt32List returns a narrowed by b, with the denied values folded
// into the allowed list. When neither side has an allowed list, the denied
// values cannot be folded and are kept. The result is nil, and the field is
// reported as not compliant, when a default value of a is not permitted by
// both. An allowed value of a that b does not permit is reported as narrowed.
func IntersectInt32List(
	field string,
	a, b *vmopv1.Int32ListPolicy,
	issues *ComplianceIssues) *vmopv1.Int32ListPolicy {

	permits := func(p *vmopv1.Int32ListPolicy, v int32) bool {
		return !slices.Contains(p.Denied, v) && (p.Allowed == nil || slices.Contains(*p.Allowed, v))
	}

	out := a.DeepCopy()
	if out.Default != nil {
		for _, v := range *out.Default {
			if !permits(a, v) || !permits(b, v) {
				issues.notCompliantf(field, "default value %d is not available", v)
				return nil
			}
		}
	}

	var src []int32
	switch {
	case a.Allowed != nil:
		src = *a.Allowed
	case b.Allowed != nil:
		src = *b.Allowed
	default:
		out.Denied = append(out.Denied, b.Denied...)
		return out
	}

	allowed := make([]int32, 0, len(src))
	var dropped []int32
	for _, v := range src {
		switch {
		case !permits(a, v):
		case !permits(b, v):
			// Only a value a listed is dropped. With no allowed list, a
			// asked for nothing specific.
			if a.Allowed != nil {
				dropped = append(dropped, v)
			}
		default:
			allowed = append(allowed, v)
		}
	}
	if len(dropped) > 0 {
		issues.narrowedf(field, "values %v are not available", dropped)
	}
	out.Allowed = &allowed
	out.Denied = nil
	return out
}

// literal returns the one string a path.Match pattern matches, and false when
// the pattern can match more than one string.
func literal(pattern string) (string, bool) {
	var (
		b       strings.Builder
		escaped bool
	)
	for _, r := range pattern {
		switch {
		case escaped:
			escaped = false
		case r == '\\':
			escaped = true
			continue
		case strings.ContainsRune("*?[", r):
			return "", false
		}
		b.WriteRune(r)
	}
	return b.String(), !escaped
}

func matchPattern(pattern *string, s string) bool {
	if pattern == nil {
		return true
	}
	ok, err := path.Match(*pattern, s)
	return err == nil && ok
}

// vgpuMatch returns the allowed entry of p that permits profile, and false
// when p does not permit it. The entry is nil when p has no allowed list.
func vgpuMatch(p *vmopv1.VGPUDeviceListPolicy, profile string) (*vmopv1.VGPUDeviceAllowed, bool) {
	for _, d := range p.Denied {
		if matchPattern(d.ProfileName, profile) {
			return nil, false
		}
	}
	if p.Allowed == nil {
		return nil, true
	}
	for i := range *p.Allowed {
		if matchPattern((*p.Allowed)[i].ProfileName, profile) {
			return &(*p.Allowed)[i], true
		}
	}
	return nil, false
}

// IntersectVGPUs returns a, or nil when a cannot be resolved against b (see
// ResolveVGPUs). The allowed entries of a are kept as written, because an
// entry's count is shared by every profile the entry matches, and splitting
// the entry by profile would loosen it. When b has no allowed list, a's
// default devices are checked against b's denied entries, which are added to
// a's.
func IntersectVGPUs(
	field string,
	a, b *vmopv1.VGPUDeviceListPolicy,
	issues *ComplianceIssues) *vmopv1.VGPUDeviceListPolicy {

	if b.Allowed == nil {
		for _, d := range a.Default {
			if _, ok := vgpuMatch(b, d.ProfileName); !ok {
				issues.notCompliantf(field, "default device %q has profile %q, which is not available",
					d.Name, d.ProfileName)
				return nil
			}
		}
		out := a.DeepCopy()
		out.Denied = append(out.Denied, b.DeepCopy().Denied...)
		return out
	}
	if ResolveVGPUs(field, a, b, issues) == nil {
		return nil
	}
	return a.DeepCopy()
}

// ResolveVGPUs returns a resolved to the profiles of b, which must have an
// allowed list whose entries each name one profile, as a zone's do. Each
// profile that both a and b permit goes to the first allowed entry of a that
// matches it. The result has one entry, with its count, for each entry of a
// that gets a profile, in the order of a. A class with no allowed list
// resolves to one entry with every such profile. An entry that gets no
// profile is dropped without an issue. The result is nil, and the field is
// reported as not compliant, when b's profiles are not known, when a default
// device's profile is not permitted by both, or when a min count cannot be
// met because no profile is available.
func ResolveVGPUs(
	field string,
	a, b *vmopv1.VGPUDeviceListPolicy,
	issues *ComplianceIssues) *vmopv1.VGPUDeviceResolvedListPolicy {

	if b.Allowed == nil {
		issues.notCompliantf(field, "the available profiles are not known")
		return nil
	}
	names := make([]string, 0, len(*b.Allowed))
	for _, e := range *b.Allowed {
		var name string
		ok := e.ProfileName != nil
		if ok {
			name, ok = literal(*e.ProfileName)
		}
		if !ok {
			issues.notCompliantf(field, "intersecting profile patterns is not supported")
			return nil
		}
		names = append(names, name)
	}

	for _, d := range a.Default {
		if !vgpuPermits(a, d.ProfileName) || !vgpuPermits(b, d.ProfileName) {
			issues.notCompliantf(field, "default device %q has profile %q, which is not available",
				d.Name, d.ProfileName)
			return nil
		}
	}

	groups, ok := resolve(field, "profile", names, a.Count, a.Allowed,
		func(name string) bool { return vgpuDenied(a, name) || vgpuDenied(b, name) },
		func(e vmopv1.VGPUDeviceAllowed, name string) bool { return matchPattern(e.ProfileName, name) },
		func(e vmopv1.VGPUDeviceAllowed) *vmopv1.CountRange { return e.Count },
		func(e vmopv1.VGPUDeviceAllowed) string {
			if e.ProfileName == nil {
				return "any profile"
			}
			return fmt.Sprintf("%q", *e.ProfileName)
		},
		issues)
	if !ok {
		return nil
	}

	allowed := make([]vmopv1.VGPUDeviceResolvedAllowed, len(groups))
	for i, g := range groups {
		allowed[i] = vmopv1.VGPUDeviceResolvedAllowed{ProfileNames: g.keys, Count: g.count.DeepCopy()}
	}
	return &vmopv1.VGPUDeviceResolvedListPolicy{
		Count:   a.Count.DeepCopy(),
		Default: slices.Clone(a.Default),
		Allowed: &allowed,
	}
}

func vgpuDenied(p *vmopv1.VGPUDeviceListPolicy, name string) bool {
	return slices.ContainsFunc(p.Denied, func(m vmopv1.VGPUDeviceMatcher) bool {
		return matchPattern(m.ProfileName, name)
	})
}

func vgpuPermits(p *vmopv1.VGPUDeviceListPolicy, name string) bool {
	_, ok := vgpuMatch(p, name)
	return ok
}

// group is the items of b that one allowed entry of a gets.
type group[K any] struct {
	keys  []K
	count *vmopv1.CountRange
}

// resolve assigns each key that is not denied to the first allowed entry
// that matches it. A nil allowed list is one entry that matches every key.
// It returns the entries that get a key, in order. It reports the field as
// not compliant, and returns false, when an entry with a min count, or the
// list with a min count, gets no key.
func resolve[E, K any](
	field, what string,
	keys []K,
	listCount *vmopv1.CountRange,
	allowed *[]E,
	denied func(K) bool,
	matches func(E, K) bool,
	count func(E) *vmopv1.CountRange,
	name func(E) string,
	issues *ComplianceIssues) ([]group[K], bool) {

	var entries []E
	if allowed == nil {
		entries = []E{*new(E)}
		matches = func(E, K) bool { return true }
		count = func(E) *vmopv1.CountRange { return nil }
	} else {
		entries = *allowed
	}

	assigned := make([][]K, len(entries))
	total := 0
	for _, k := range keys {
		if denied(k) {
			continue
		}
		j := slices.IndexFunc(entries, func(e E) bool { return matches(e, k) })
		if j < 0 {
			continue
		}
		assigned[j] = append(assigned[j], k)
		total++
	}

	if listCount != nil && listCount.Min != nil && *listCount.Min > 0 && total == 0 {
		issues.notCompliantf(field, "requires at least %d devices, but no %s is available", *listCount.Min, what)
		return nil, false
	}

	out := make([]group[K], 0, len(entries))
	for i, e := range entries {
		c := count(e)
		if len(assigned[i]) == 0 {
			if c != nil && c.Min != nil && *c.Min > 0 {
				issues.notCompliantf(field, "entry %s requires at least %d devices, but no %s is available",
					name(e), *c.Min, what)
				return nil, false
			}
			continue
		}
		out = append(out, group[K]{keys: assigned[i], count: c})
	}
	return out, true
}

func deviceMatches(m vmopv1.DynamicDirectPathIODeviceMatcher, vendorID, deviceID int64) bool {
	return (m.VendorID == nil || *m.VendorID == vendorID) &&
		(m.DeviceID == nil || *m.DeviceID == deviceID)
}

// deviceMatch is vgpuMatch for Dynamic DirectPath I/O devices.
func deviceMatch(
	p *vmopv1.DynamicDirectPathIODeviceListPolicy,
	vendorID, deviceID int64) (*vmopv1.DynamicDirectPathIODeviceAllowed, bool) {

	for _, m := range p.Denied {
		if deviceMatches(m, vendorID, deviceID) {
			return nil, false
		}
	}
	if p.Allowed == nil {
		return nil, true
	}
	for i := range *p.Allowed {
		if deviceMatches((*p.Allowed)[i].DynamicDirectPathIODeviceMatcher, vendorID, deviceID) {
			return &(*p.Allowed)[i], true
		}
	}
	return nil, false
}

// IntersectDirectPathIODevices is IntersectVGPUs for Dynamic DirectPath I/O
// devices.
func IntersectDirectPathIODevices(
	field string,
	a, b *vmopv1.DynamicDirectPathIODeviceListPolicy,
	issues *ComplianceIssues) *vmopv1.DynamicDirectPathIODeviceListPolicy {

	if b.Allowed == nil {
		for _, d := range a.Default {
			if _, ok := deviceMatch(b, d.VendorID, d.DeviceID); !ok {
				issues.notCompliantf(field,
					"default device %q (vendor %d, device %d) is not available",
					d.Name, d.VendorID, d.DeviceID)
				return nil
			}
		}
		out := a.DeepCopy()
		out.Denied = append(out.Denied, b.DeepCopy().Denied...)
		return out
	}
	if ResolveDirectPathIODevices(field, a, b, issues) == nil {
		return nil
	}
	return a.DeepCopy()
}

// ResolveDirectPathIODevices is ResolveVGPUs for Dynamic DirectPath I/O
// devices. b's allowed entries must each set both the vendor and the device
// ID.
func ResolveDirectPathIODevices(
	field string,
	a, b *vmopv1.DynamicDirectPathIODeviceListPolicy,
	issues *ComplianceIssues) *vmopv1.DynamicDirectPathIODeviceResolvedListPolicy {

	if b.Allowed == nil {
		issues.notCompliantf(field, "the available devices are not known")
		return nil
	}
	ids := make([]vmopv1.DynamicDirectPathIODeviceID, 0, len(*b.Allowed))
	for _, e := range *b.Allowed {
		if e.VendorID == nil || e.DeviceID == nil {
			issues.notCompliantf(field, "intersecting device patterns is not supported")
			return nil
		}
		ids = append(ids, vmopv1.DynamicDirectPathIODeviceID{VendorID: *e.VendorID, DeviceID: *e.DeviceID})
	}

	permits := func(p *vmopv1.DynamicDirectPathIODeviceListPolicy, vendorID, deviceID int64) bool {
		_, ok := deviceMatch(p, vendorID, deviceID)
		return ok
	}
	for _, d := range a.Default {
		if !permits(a, d.VendorID, d.DeviceID) || !permits(b, d.VendorID, d.DeviceID) {
			issues.notCompliantf(field,
				"default device %q (vendor %d, device %d) is not available",
				d.Name, d.VendorID, d.DeviceID)
			return nil
		}
	}

	denied := func(p *vmopv1.DynamicDirectPathIODeviceListPolicy, id vmopv1.DynamicDirectPathIODeviceID) bool {
		return slices.ContainsFunc(p.Denied, func(m vmopv1.DynamicDirectPathIODeviceMatcher) bool {
			return deviceMatches(m, id.VendorID, id.DeviceID)
		})
	}
	groups, ok := resolve(field, "device", ids, a.Count, a.Allowed,
		func(id vmopv1.DynamicDirectPathIODeviceID) bool { return denied(a, id) || denied(b, id) },
		func(e vmopv1.DynamicDirectPathIODeviceAllowed, id vmopv1.DynamicDirectPathIODeviceID) bool {
			return deviceMatches(e.DynamicDirectPathIODeviceMatcher, id.VendorID, id.DeviceID)
		},
		func(e vmopv1.DynamicDirectPathIODeviceAllowed) *vmopv1.CountRange { return e.Count },
		func(e vmopv1.DynamicDirectPathIODeviceAllowed) string {
			v, d := "any vendor", "any device"
			if e.VendorID != nil {
				v = fmt.Sprintf("vendor %d", *e.VendorID)
			}
			if e.DeviceID != nil {
				d = fmt.Sprintf("device %d", *e.DeviceID)
			}
			return "(" + v + ", " + d + ")"
		},
		issues)
	if !ok {
		return nil
	}

	allowed := make([]vmopv1.DynamicDirectPathIODeviceResolvedAllowed, len(groups))
	for i, g := range groups {
		allowed[i] = vmopv1.DynamicDirectPathIODeviceResolvedAllowed{Devices: g.keys, Count: g.count.DeepCopy()}
	}
	return &vmopv1.DynamicDirectPathIODeviceResolvedListPolicy{
		Count:   a.Count.DeepCopy(),
		Default: slices.Clone(a.Default),
		Allowed: &allowed,
	}
}
