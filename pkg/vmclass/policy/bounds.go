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

// checkCPUFrequencyRange compares in MHz. A value that is not a valid
// CPUFrequency is not compared.
func checkCPUFrequencyRange(p *vmopv1.CPUFrequencyRange, v *vmopv1.CPUFrequency) (bool, string) {
	if v == nil {
		return true, ""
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
func checkBool(p *vmopv1.BoolPolicy, v *bool) (bool, string) {
	if v == nil || p.AllowOverride == nil || *p.AllowOverride || p.Default == nil || *v == *p.Default {
		return true, ""
	}
	return false, fmt.Sprintf("is not allowed, only %t is permitted", *p.Default)
}

func checkEnum(p *vmopv1.EnumPolicy, v *string) (bool, string) {
	if v == nil || *v == "" {
		if p.Required != nil && *p.Required {
			return false, "is required"
		}
		return true, ""
	}
	if p.Allowed != nil && !slices.Contains(*p.Allowed, *v) {
		return false, "is not allowed"
	}
	return true, ""
}

func checkString(p *vmopv1.StringPolicy, v string) (bool, string) {
	switch {
	case p == nil:
		return true, ""
	case v == "":
		if p.Required != nil && *p.Required {
			return false, "is required"
		}
		return true, ""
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
