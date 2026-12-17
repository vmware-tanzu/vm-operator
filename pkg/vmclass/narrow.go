// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// ComplianceIssues collects how a resolved policy differs from what the class asks.
type ComplianceIssues struct {
	// NotCompliant names the fields that cannot be resolved to a valid
	// policy. Each such field is omitted from the status.
	NotCompliant []string

	// Narrowed names the fields whose resolved policy is valid but narrower
	// than the class asks.
	Narrowed []string
}

func (i *ComplianceIssues) notCompliantf(field, format string, args ...any) {
	i.NotCompliant = append(i.NotCompliant, field+": "+fmt.Sprintf(format, args...))
}

func (i *ComplianceIssues) narrowedf(field, format string, args ...any) {
	i.Narrowed = append(i.Narrowed, field+": "+fmt.Sprintf(format, args...))
}

// Empty returns true when the resolved policy is what the class asks.
func (i *ComplianceIssues) Empty() bool {
	return len(i.NotCompliant) == 0 && len(i.Narrowed) == 0
}

// Message lists every field, not compliant ones first.
func (i *ComplianceIssues) Message() string {
	return strings.Join(append(slices.Clone(i.NotCompliant), i.Narrowed...), "; ")
}

// NarrowQuantityRange returns r with its max no larger than hi. A nil hi sets
// no limit. The result is nil, and the field is reported as not compliant,
// when the default or the min is above hi. A max above hi is lowered to hi and
// reported as narrowed. A range with no default gets no max, because a bounded
// range requires a default.
func NarrowQuantityRange(
	field string,
	r *vmopv1.ResourceQuantityRange,
	hi *resource.Quantity,
	issues *ComplianceIssues) *vmopv1.ResourceQuantityRange {

	if r == nil {
		return nil
	}
	out := r.DeepCopy()
	if hi == nil {
		return out
	}

	if out.Default != nil && out.Default.Cmp(*hi) > 0 {
		issues.notCompliantf(field, "default %s is above the maximum %s", out.Default, hi)
		return nil
	}
	if out.Min != nil && out.Min.Cmp(*hi) > 0 {
		issues.notCompliantf(field, "min %s is above the maximum %s", out.Min, hi)
		return nil
	}

	switch {
	case out.Max != nil && out.Max.Cmp(*hi) > 0:
		issues.narrowedf(field, "max %s narrowed to %s", out.Max, hi)
		c := hi.DeepCopy()
		out.Max = &c
	case out.Max == nil && out.Default != nil:
		c := hi.DeepCopy()
		out.Max = &c
	}

	return out
}

// NarrowIntRange is NarrowQuantityRange for an IntRange. A zero hi sets no
// limit.
func NarrowIntRange(
	field string,
	r *vmopv1.IntRange,
	hi int32,
	issues *ComplianceIssues) *vmopv1.IntRange {

	if r == nil {
		return nil
	}
	out := r.DeepCopy()
	if hi <= 0 {
		return out
	}

	if out.Default != nil && *out.Default > hi {
		issues.notCompliantf(field, "default %d is above the maximum %d", *out.Default, hi)
		return nil
	}
	if out.Min != nil && *out.Min > hi {
		issues.notCompliantf(field, "min %d is above the maximum %d", *out.Min, hi)
		return nil
	}

	switch {
	case out.Max != nil && *out.Max > hi:
		issues.narrowedf(field, "max %d narrowed to %d", *out.Max, hi)
		out.Max = &hi
	case out.Max == nil && out.Default != nil:
		out.Max = &hi
	}

	return out
}

// NarrowCPUFrequencyRange is NarrowQuantityRange for a CPU frequency range,
// with the limits in MHz. A zero hiMHz sets no limit, and a zero defaultHiMHz
// does not check the default.
func NarrowCPUFrequencyRange(
	field string,
	r *vmopv1.CPUFrequencyRange,
	hiMHz, defaultHiMHz int64,
	issues *ComplianceIssues) *vmopv1.CPUFrequencyRange {

	if r == nil {
		return nil
	}
	out := r.DeepCopy()

	if def, ok := out.Default.MHzValue(); ok {
		if defaultHiMHz > 0 && def > defaultHiMHz {
			issues.notCompliantf(field, "default %s is above %dMHz", *out.Default, defaultHiMHz)
			return nil
		}
		if hiMHz > 0 && def > hiMHz {
			issues.notCompliantf(field, "default %s is above %dMHz", *out.Default, hiMHz)
			return nil
		}
	}
	if hiMHz <= 0 {
		return out
	}
	if v, ok := out.Min.MHzValue(); ok && v > hiMHz {
		issues.notCompliantf(field, "min %s is above %dMHz", *out.Min, hiMHz)
		return nil
	}

	hi := vmopv1.NewCPUFrequencyMHz(hiMHz)
	v, ok := out.Max.MHzValue()
	switch {
	case ok && v > hiMHz:
		issues.narrowedf(field, "max %s narrowed to %s", *out.Max, hi)
		out.Max = &hi
	case out.Max == nil && out.Default != nil:
		out.Max = &hi
	}

	return out
}

// NarrowInt32List returns p with its values below n. A zero n sets no limit.
// The denied values are removed from the allowed list. An unset allowed list
// becomes 0..n-1, so the status names every value. The result is nil, and the
// field is reported as not compliant, when a default value is not allowed. An
// allowed value that is dropped because it is n or more is reported as
// narrowed.
func NarrowInt32List(
	field string,
	p *vmopv1.Int32ListPolicy,
	n int32,
	issues *ComplianceIssues) *vmopv1.Int32ListPolicy {

	if p == nil {
		return nil
	}
	out := p.DeepCopy()

	ok := func(v int32) bool {
		return (n <= 0 || v < n) && !slices.Contains(p.Denied, v)
	}

	if out.Default != nil {
		for _, v := range *out.Default {
			if !ok(v) {
				issues.notCompliantf(field, "default value %d is not available", v)
				return nil
			}
		}
	}

	switch {
	case out.Allowed != nil:
		allowed := make([]int32, 0, len(*out.Allowed))
		var dropped []int32
		for _, v := range *out.Allowed {
			switch {
			case slices.Contains(p.Denied, v):
			case n > 0 && v >= n:
				dropped = append(dropped, v)
			default:
				allowed = append(allowed, v)
			}
		}
		if len(dropped) > 0 {
			issues.narrowedf(field, "values %v are not below %d", dropped, n)
		}
		out.Allowed = &allowed
		out.Denied = nil
	case n > 0:
		allowed := make([]int32, 0, n)
		for v := range n {
			if ok(v) {
				allowed = append(allowed, v)
			}
		}
		out.Allowed = &allowed
		out.Denied = nil
	}

	// With no limit and no allowed list, the denied values cannot be folded
	// into an allowed list, so they are kept.
	return out
}

// escapeMatch returns s as a path.Match pattern that matches only s.
func escapeMatch(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`*?[\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func matchPattern(pattern *string, s string) bool {
	if pattern == nil {
		return true
	}
	ok, err := path.Match(*pattern, s)
	return err == nil && ok
}

// NarrowVGPUs returns p with its allowed list replaced by the zone's profiles
// it permits, one exact entry per profile, and no denied list. A nil profiles
// list means the zone has no vGPU. The result is nil, and the field is
// reported as not compliant, when a default device's profile is not in the
// zone or is not permitted. An allowed entry that matches nothing in the zone
// is not reported.
func NarrowVGPUs(
	field string,
	p *vmopv1.VGPUDeviceListPolicy,
	profiles []string,
	issues *ComplianceIssues) *vmopv1.VGPUDeviceListPolicy {

	if p == nil {
		return nil
	}

	match := func(profile string) (*vmopv1.VGPUDeviceAllowed, bool) {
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

	for _, d := range p.Default {
		if _, ok := match(d.ProfileName); !ok || !slices.Contains(profiles, d.ProfileName) {
			issues.notCompliantf(field, "default device %q has profile %q, which is not available",
				d.Name, d.ProfileName)
			return nil
		}
	}

	out := &vmopv1.VGPUDeviceListPolicy{
		Count:   p.Count.DeepCopy(),
		Default: slices.Clone(p.Default),
	}
	allowed := []vmopv1.VGPUDeviceAllowed{}
	for _, profile := range profiles {
		entry, ok := match(profile)
		if !ok {
			continue
		}
		name := escapeMatch(profile)
		a := vmopv1.VGPUDeviceAllowed{
			VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: &name},
		}
		if entry != nil {
			a.Count = entry.Count.DeepCopy()
		}
		allowed = append(allowed, a)
	}
	out.Allowed = &allowed

	return out
}

// NarrowDirectPathIODevices is NarrowVGPUs for Dynamic DirectPath I/O
// devices.
func NarrowDirectPathIODevices(
	field string,
	p *vmopv1.DynamicDirectPathIODeviceListPolicy,
	devices []vmopv1.DynamicDirectPathIODevice,
	issues *ComplianceIssues) *vmopv1.DynamicDirectPathIODeviceListPolicy {

	if p == nil {
		return nil
	}

	matches := func(m vmopv1.DynamicDirectPathIODeviceMatcher, d vmopv1.DynamicDirectPathIODevice) bool {
		return (m.VendorID == nil || *m.VendorID == d.VendorID) &&
			(m.DeviceID == nil || *m.DeviceID == d.DeviceID)
	}
	match := func(d vmopv1.DynamicDirectPathIODevice) (*vmopv1.DynamicDirectPathIODeviceAllowed, bool) {
		for _, m := range p.Denied {
			if matches(m, d) {
				return nil, false
			}
		}
		if p.Allowed == nil {
			return nil, true
		}
		for i := range *p.Allowed {
			if matches((*p.Allowed)[i].DynamicDirectPathIODeviceMatcher, d) {
				return &(*p.Allowed)[i], true
			}
		}
		return nil, false
	}

	for _, d := range p.Default {
		key := vmopv1.DynamicDirectPathIODevice{VendorID: d.VendorID, DeviceID: d.DeviceID}
		if _, ok := match(key); !ok || !slices.Contains(devices, key) {
			issues.notCompliantf(field,
				"default device %q (vendor %d, device %d) is not available",
				d.Name, d.VendorID, d.DeviceID)
			return nil
		}
	}

	out := &vmopv1.DynamicDirectPathIODeviceListPolicy{
		Count:   p.Count.DeepCopy(),
		Default: slices.Clone(p.Default),
	}
	allowed := []vmopv1.DynamicDirectPathIODeviceAllowed{}
	for _, d := range devices {
		entry, ok := match(d)
		if !ok {
			continue
		}
		a := vmopv1.DynamicDirectPathIODeviceAllowed{
			DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{
				VendorID: &d.VendorID,
				DeviceID: &d.DeviceID,
			},
		}
		if entry != nil {
			a.Count = entry.Count.DeepCopy()
		}
		allowed = append(allowed, a)
	}
	out.Allowed = &allowed

	return out
}
