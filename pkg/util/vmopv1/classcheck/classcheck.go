// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package classcheck compares a class's policy with another policy.
//
// This is a stub. The reflection-based evaluator (T200, vmop-4320) is being
// built separately, and the functions here only fix the call shape that the
// parent class work (T601, vmop-4340) needs. Every function admits
// everything until the evaluator replaces the bodies.
package classcheck

import (
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// Violation describes a field of a class that is outside what another class
// allows. Field is the path of the field in the class that was checked, and
// Message names only that class's own value, never the other class's values.
type Violation struct {
	Field   string
	Message string
}

// ChildWithinParent checks the ranges and lists of a child class against the
// evaluated policy of its parent and returns one Violation for each field of
// the child that is outside it. A field the child does not list follows the
// child's unlistedFieldPolicy.
//
// The parent is the parent's evaluated policy: the parent's own policy
// within its own parent's, so a caller resolves the chain first.
//
// TODO(T200): replace the stub with the evaluator. It currently returns nil.
func ChildWithinParent(
	child, parent *vmopv1.VirtualMachineClassSpec) []Violation {

	return nil
}
