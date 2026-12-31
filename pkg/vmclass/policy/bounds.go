// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"cmp"
	"fmt"
	"path"
	"slices"

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// The check functions report whether a value fits a policy. When it does not,
// they also return why, for example "is above the maximum 4". An unset value
// fits, unless the policy requires one.

// checkBounds reports whether v is within [lo, hi].
func checkBounds[T any](lo, hi *T, v T, compare func(x, y T) int, str func(T) string) (bool, string) {
	if lo != nil && compare(v, *lo) < 0 {
		return false, "is below the minimum " + str(*lo)
	}
	if hi != nil && compare(v, *hi) > 0 {
		return false, "is above the maximum " + str(*hi)
	}
	return true, ""
}

// checkInt32 reports whether a policy for a list of integers permits v.
func checkInt32(p *vmopv1.Int32ListPolicy, v int32) (bool, string) {
	switch {
	case slices.Contains(p.Denied, v):
		return false, "is denied"
	case p.Allowed != nil && !slices.Contains(*p.Allowed, v):
		return false, "is not allowed"
	}
	return true, ""
}

func checkIntRange(p *vmopv1.IntRange, v int32) (bool, string) {
	if v == 0 {
		return true, ""
	}
	return checkBounds(p.Min, p.Max, v, cmp.Compare[int32], func(x int32) string { return fmt.Sprint(x) })
}

func checkIntRangePtr(p *vmopv1.IntRange, v *int32) (bool, string) {
	if v == nil {
		return true, ""
	}
	return checkBounds(p.Min, p.Max, *v, cmp.Compare[int32], func(x int32) string { return fmt.Sprint(x) })
}

// checkTopologyRange is checkIntRangePtr for a topology value, where 0 means
// auto and is always permitted.
func checkTopologyRange(p *vmopv1.IntRange, v *int32) (bool, string) {
	if v != nil && *v == 0 {
		return true, ""
	}
	return checkIntRangePtr(p, v)
}

func checkQuantityRange(p *vmopv1.ResourceQuantityRange, v *resource.Quantity) (bool, string) {
	if v == nil {
		return true, ""
	}
	return checkBounds(p.Min, p.Max, *v,
		func(x, y resource.Quantity) int { return x.Cmp(y) },
		func(x resource.Quantity) string { return x.String() })
}

// checkCPUFrequencyRange compares in MHz. It fails closed: a value, or a
// bound of the class, that is not a valid CPUFrequency is not compliant,
// because it cannot be compared. The CRD pattern keeps such a value out of an
// object that went through the API server.
func checkCPUFrequencyRange(p *vmopv1.CPUFrequencyRange, v *vmopv1.CPUFrequency) (bool, string) {
	if v == nil {
		return true, ""
	}
	if _, ok := v.MHzValue(); !ok {
		return false, "is not a valid CPU frequency"
	}
	for _, b := range []struct {
		name string
		f    *vmopv1.CPUFrequency
	}{{"minimum", p.Min}, {"maximum", p.Max}} {
		if _, ok := b.f.MHzValue(); b.f != nil && !ok {
			return false, fmt.Sprintf("cannot be compared: the class's %s %q is not a valid CPU frequency", b.name, *b.f)
		}
	}
	return checkBounds(p.Min, p.Max, *v,
		func(x, y vmopv1.CPUFrequency) int {
			xv, _ := x.MHzValue()
			yv, _ := y.MHzValue()
			return cmp.Compare(xv, yv)
		},
		func(x vmopv1.CPUFrequency) string { return string(x) })
}

// checkBool permits any value unless allowOverride is false, which permits
// only the default.
func checkBool(p *vmopv1.BoolPolicy, v *bool) (bool, string) {
	if v == nil || p.AllowOverride == nil || *p.AllowOverride || p.Default == nil || *v == *p.Default {
		return true, ""
	}
	return false, fmt.Sprintf("is not allowed, only %t is permitted", *p.Default)
}

// checkEnum checks an optional value. Only nil is unset. A pointer to "" is a
// value: for reservedProfileName it selects no profile, so allowed must list it
// for a VM to select it. required rejects both nil and "".
func checkEnum(p *vmopv1.EnumPolicy, v *string) (bool, string) {
	if p.Required != nil && *p.Required && (v == nil || *v == "") {
		return false, "is required"
	}
	if v != nil && p.Allowed != nil && !slices.Contains(*p.Allowed, *v) {
		return false, "is not allowed"
	}
	return true, ""
}

// checkString checks a value that is present, such as an extraConfig value, so
// "" is a value: denied and allowed apply to it, and required rejects it.
func checkString(p *vmopv1.StringPolicy, v string) (bool, string) {
	switch {
	case p == nil:
		return true, ""
	case v == "" && p.Required != nil && *p.Required:
		return false, "is required"
	case slices.Contains(p.Denied, v):
		return false, "is denied"
	case p.Allowed != nil && !slices.Contains(*p.Allowed, v):
		return false, "is not allowed"
	}
	return true, ""
}

func matchPattern(pattern *string, s string) bool {
	if pattern == nil {
		return true
	}
	ok, err := path.Match(*pattern, s)
	return err == nil && ok
}
