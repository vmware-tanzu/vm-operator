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

// checkInt32 returns why a policy for a list of integers does not permit v,
// or "".
func checkInt32(p *vmopv1.Int32ListPolicy, v int32) string {
	switch {
	case slices.Contains(p.Denied, v):
		return "is denied"
	case p.Allowed != nil && !slices.Contains(*p.Allowed, v):
		return "is not allowed"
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

// checkTopologyRange is checkIntRangePtr for a topology value, where 0 means
// auto and is always permitted.
func checkTopologyRange(p *vmopv1.IntRange, v *int32) string {
	if v != nil && *v == 0 {
		return ""
	}
	return checkIntRangePtr(p, v)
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
	return fmt.Sprintf("is not allowed, only %t is permitted", *p.Default)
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

func matchPattern(pattern *string, s string) bool {
	if pattern == nil {
		return true
	}
	ok, err := path.Match(*pattern, s)
	return err == nil && ok
}
