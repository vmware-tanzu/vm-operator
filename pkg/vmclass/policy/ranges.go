// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"cmp"
	"fmt"

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// bounds is the shape every range type shares.
type bounds[T any] struct {
	Min, Default, Max *T
}

// intersectRange narrows a by b's min and max. It returns false, and reports
// the field as not compliant, when a's default is outside b, or when a and b
// have no value in common. Otherwise a bound of a that is outside b is moved to
// b's and reported as narrowed. An open bound of a gets b's bound without an
// issue, because a asked for nothing specific.
func intersectRange[T any](
	field string,
	a, b bounds[T],
	compare func(x, y T) int,
	str func(T) string,
	issues *ComplianceIssues) (bounds[T], bool) {

	above := func(x, y *T) bool { return x != nil && y != nil && compare(*x, *y) > 0 }

	if !defaultWithin(field, "", a, b, compare, str, issues) {
		return a, false
	}
	if above(a.Min, b.Max) {
		issues.notCompliantf(field, "min %s is above the maximum %s", str(*a.Min), str(*b.Max))
		return a, false
	}
	if above(b.Min, a.Max) {
		issues.notCompliantf(field, "max %s is below the minimum %s", str(*a.Max), str(*b.Min))
		return a, false
	}

	if above(a.Max, b.Max) {
		issues.narrowedf(field, "max %s narrowed to %s", str(*a.Max), str(*b.Max))
	}
	if above(b.Min, a.Min) {
		issues.narrowedf(field, "min %s narrowed to %s", str(*a.Min), str(*b.Min))
	}

	out := a
	out.Min, out.Max = narrowBounds(a.Min, a.Max, b.Min, b.Max, compare)
	return out, true
}

// narrowBounds returns the larger min and the smaller max. A bound that one
// side leaves open takes the other side's bound.
func narrowBounds[T any](lo, hi, blo, bhi *T, compare func(x, y T) int) (*T, *T) {
	if blo != nil && (lo == nil || compare(*blo, *lo) > 0) {
		lo = blo
	}
	if bhi != nil && (hi == nil || compare(*bhi, *hi) < 0) {
		hi = bhi
	}
	return lo, hi
}

// defaultWithin reports whether a's default is within b's min and max, and
// reports the field as not compliant when it is not. where, when not empty,
// is appended to the message, for example "at hardware version 20".
func defaultWithin[T any](
	field, where string,
	a, b bounds[T],
	compare func(x, y T) int,
	str func(T) string,
	issues *ComplianceIssues) bool {

	if where != "" {
		where = " " + where
	}
	if d := a.Default; d != nil {
		if b.Max != nil && compare(*d, *b.Max) > 0 {
			issues.notCompliantf(field, "default %s is above the maximum %s%s", str(*d), str(*b.Max), where)
			return false
		}
		if b.Min != nil && compare(*d, *b.Min) < 0 {
			issues.notCompliantf(field, "default %s is below the minimum %s%s", str(*d), str(*b.Min), where)
			return false
		}
	}
	return true
}

func quantityBounds(r *vmopv1.ResourceQuantityRange) bounds[resource.Quantity] {
	return bounds[resource.Quantity]{r.Min, r.Default, r.Max}
}

func intBounds(r *vmopv1.IntRange) bounds[int32] {
	return bounds[int32]{r.Min, r.Default, r.Max}
}

func compareQuantity(x, y resource.Quantity) int { return x.Cmp(y) }

func quantityString(x resource.Quantity) string { return x.String() }

func intString(x int32) string { return fmt.Sprint(x) }

// IntersectQuantityRange returns a narrowed by b. A nil a gives nil, and a nil b
// gives a copy of a. See intersectRange.
func IntersectQuantityRange(
	field string,
	a, b *vmopv1.ResourceQuantityRange,
	issues *ComplianceIssues) *vmopv1.ResourceQuantityRange {

	if a == nil {
		return nil
	}
	if b == nil {
		return a.DeepCopy()
	}
	a, b = a.DeepCopy(), b.DeepCopy()
	r, ok := intersectRange(field, quantityBounds(a), quantityBounds(b),
		compareQuantity, quantityString, issues)
	if !ok {
		return nil
	}
	return &vmopv1.ResourceQuantityRange{Min: r.Min, Default: r.Default, Max: r.Max}
}

// IntersectIntRange returns a narrowed by b. A nil a gives nil, and a nil b gives
// a copy of a. See intersectRange.
func IntersectIntRange(
	field string,
	a, b *vmopv1.IntRange,
	issues *ComplianceIssues) *vmopv1.IntRange {

	if a == nil {
		return nil
	}
	if b == nil {
		return a.DeepCopy()
	}
	a, b = a.DeepCopy(), b.DeepCopy()
	r, ok := intersectRange(field, intBounds(a), intBounds(b),
		cmp.Compare[int32], intString, issues)
	if !ok {
		return nil
	}
	return &vmopv1.IntRange{Min: r.Min, Default: r.Default, Max: r.Max}
}

// IntersectCPUFrequencyRange returns a narrowed by b, comparing values in
// MHz. A nil a gives nil, and a nil b gives a copy of a. A value that is not a
// valid CPUFrequency is not compared. See intersectRange.
func IntersectCPUFrequencyRange(
	field string,
	a, b *vmopv1.CPUFrequencyRange,
	issues *ComplianceIssues) *vmopv1.CPUFrequencyRange {

	if a == nil {
		return nil
	}
	if b == nil {
		return a.DeepCopy()
	}
	a, b = a.DeepCopy(), b.DeepCopy()
	r, ok := intersectRange(field,
		bounds[vmopv1.CPUFrequency]{a.Min, a.Default, a.Max},
		bounds[vmopv1.CPUFrequency]{b.Min, b.Default, b.Max},
		func(x, y vmopv1.CPUFrequency) int {
			xv, xok := x.MHzValue()
			yv, yok := y.MHzValue()
			if !xok || !yok {
				return 0
			}
			return cmp.Compare(xv, yv)
		},
		func(x vmopv1.CPUFrequency) string { return string(x) },
		issues)
	if !ok {
		return nil
	}
	return &vmopv1.CPUFrequencyRange{Min: r.Min, Default: r.Default, Max: r.Max}
}
