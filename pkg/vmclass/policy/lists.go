// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy

import (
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

// IntersectVGPUs returns a narrowed by b. b's allowed entries must each name
// one profile, as a zone's do. The result's allowed list has b's entries that
// a permits, with a's count, and no denied list. When b has no allowed list,
// b's denied entries are added to a's. a's default devices are always
// checked against both. The result is nil, and the field is
// reported as not compliant, when a default device's profile is not permitted
// by both, or b has an entry that can match more than one profile (Milestone
// 2). An allowed entry of a that matches nothing in b is not reported.
func IntersectVGPUs(
	field string,
	a, b *vmopv1.VGPUDeviceListPolicy,
	issues *ComplianceIssues) *vmopv1.VGPUDeviceListPolicy {

	permits := func(name string) (*vmopv1.VGPUDeviceAllowed, bool) {
		if _, ok := vgpuMatch(b, name); !ok {
			return nil, false
		}
		return vgpuMatch(a, name)
	}

	for _, d := range a.Default {
		if _, ok := permits(d.ProfileName); !ok {
			issues.notCompliantf(field, "default device %q has profile %q, which is not available",
				d.Name, d.ProfileName)
			return nil
		}
	}

	if b.Allowed == nil {
		out := a.DeepCopy()
		out.Denied = append(out.Denied, b.DeepCopy().Denied...)
		return out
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

	out := &vmopv1.VGPUDeviceListPolicy{
		Count:   a.Count.DeepCopy(),
		Default: slices.Clone(a.Default),
	}
	allowed := []vmopv1.VGPUDeviceAllowed{}
	for i, name := range names {
		entry, ok := permits(name)
		if !ok {
			continue
		}
		e := vmopv1.VGPUDeviceAllowed{
			VGPUDeviceMatcher: *(*b.Allowed)[i].VGPUDeviceMatcher.DeepCopy(),
		}
		if entry != nil {
			e.Count = entry.Count.DeepCopy()
		}
		allowed = append(allowed, e)
	}
	out.Allowed = &allowed
	return out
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
// devices. b's allowed entries must each set both the vendor and the device
// ID.
func IntersectDirectPathIODevices(
	field string,
	a, b *vmopv1.DynamicDirectPathIODeviceListPolicy,
	issues *ComplianceIssues) *vmopv1.DynamicDirectPathIODeviceListPolicy {

	permits := func(vendorID, deviceID int64) (*vmopv1.DynamicDirectPathIODeviceAllowed, bool) {
		if _, ok := deviceMatch(b, vendorID, deviceID); !ok {
			return nil, false
		}
		return deviceMatch(a, vendorID, deviceID)
	}

	for _, d := range a.Default {
		if _, ok := permits(d.VendorID, d.DeviceID); !ok {
			issues.notCompliantf(field,
				"default device %q (vendor %d, device %d) is not available",
				d.Name, d.VendorID, d.DeviceID)
			return nil
		}
	}

	if b.Allowed == nil {
		out := a.DeepCopy()
		out.Denied = append(out.Denied, b.DeepCopy().Denied...)
		return out
	}
	for _, e := range *b.Allowed {
		if e.VendorID == nil || e.DeviceID == nil {
			issues.notCompliantf(field, "intersecting device patterns is not supported")
			return nil
		}
	}

	out := &vmopv1.DynamicDirectPathIODeviceListPolicy{
		Count:   a.Count.DeepCopy(),
		Default: slices.Clone(a.Default),
	}
	allowed := []vmopv1.DynamicDirectPathIODeviceAllowed{}
	for _, be := range *b.Allowed {
		entry, ok := permits(*be.VendorID, *be.DeviceID)
		if !ok {
			continue
		}
		e := vmopv1.DynamicDirectPathIODeviceAllowed{
			DynamicDirectPathIODeviceMatcher: *be.DynamicDirectPathIODeviceMatcher.DeepCopy(),
		}
		if entry != nil {
			e.Count = entry.Count.DeepCopy()
		}
		allowed = append(allowed, e)
	}
	out.Allowed = &allowed
	return out
}
