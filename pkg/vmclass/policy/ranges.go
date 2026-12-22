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
// the field as not compliant, when a's default or bounds fall outside b. A
// bound of a outside b is moved to b's and reported as narrowed. A range with
// a default and an open bound gets b's bound without an issue. A range with no
// default gets no bound, because a bounded range requires a default.
func intersectRange[T any](
	field string,
	a, b bounds[T],
	compare func(x, y T) int,
	str func(T) string,
	issues *ComplianceIssues) (bounds[T], bool) {

	above := func(x, y *T) bool { return x != nil && y != nil && compare(*x, *y) > 0 }

	if above(a.Default, b.Max) {
		issues.notCompliantf(field, "default %s is above the maximum %s", str(*a.Default), str(*b.Max))
		return a, false
	}
	if above(a.Min, b.Max) {
		issues.notCompliantf(field, "min %s is above the maximum %s", str(*a.Min), str(*b.Max))
		return a, false
	}
	if above(b.Min, a.Default) {
		issues.notCompliantf(field, "default %s is below the minimum %s", str(*a.Default), str(*b.Min))
		return a, false
	}
	if above(b.Min, a.Max) {
		issues.notCompliantf(field, "max %s is below the minimum %s", str(*a.Max), str(*b.Min))
		return a, false
	}

	out := a
	switch {
	case above(a.Max, b.Max):
		issues.narrowedf(field, "max %s narrowed to %s", str(*a.Max), str(*b.Max))
		out.Max = b.Max
	case a.Max == nil && a.Default != nil:
		out.Max = b.Max
	}
	switch {
	case above(b.Min, a.Min):
		issues.narrowedf(field, "min %s narrowed to %s", str(*a.Min), str(*b.Min))
		out.Min = b.Min
	case a.Min == nil && a.Default != nil:
		out.Min = b.Min
	}
	return out, true
}

// IntersectQuantityRange returns a narrowed by b. A nil a gives nil, and a nil b gives a copy of a. See intersectRange.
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
	r, ok := intersectRange(field,
		bounds[resource.Quantity]{a.Min, a.Default, a.Max},
		bounds[resource.Quantity]{b.Min, b.Default, b.Max},
		func(x, y resource.Quantity) int { return x.Cmp(y) },
		func(x resource.Quantity) string { return x.String() },
		issues)
	if !ok {
		return nil
	}
	return &vmopv1.ResourceQuantityRange{Min: r.Min, Default: r.Default, Max: r.Max}
}

// IntersectIntRange returns a narrowed by b. A nil a gives nil, and a nil b gives a copy of a. See intersectRange.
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
	r, ok := intersectRange(field,
		bounds[int32]{a.Min, a.Default, a.Max},
		bounds[int32]{b.Min, b.Default, b.Max},
		cmp.Compare[int32],
		func(x int32) string { return fmt.Sprint(x) },
		issues)
	if !ok {
		return nil
	}
	return &vmopv1.IntRange{Min: r.Min, Default: r.Default, Max: r.Max}
}

// IntersectCPUFrequencyRange returns a narrowed by b, comparing values in
// MHz. A nil a gives nil, and a nil b gives a copy of a. A value that is not a valid CPUFrequency is not compared. See
// intersectRange.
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
