// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmopv1

import (
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// ClassViolation describes a field of a class that is outside what another
// class allows. Field is the path of the field in the class that was checked,
// and Message names only that class's own value, never the other class's
// values.
type ClassViolation struct {
	Field   string
	Message string
}

// ChildClassWithinParent checks the ranges and lists of a child class against
// the evaluated policy of its parent and returns one ClassViolation for each
// field of the child that is outside it. A field the child does not list
// follows the child's unlistedFieldPolicy.
//
// The parent is the parent's evaluated policy: the parent's own policy
// within its own parent's, so a caller resolves the chain first.
//
// This is a stub. The reflection-based evaluator (T200, vmop-4320) is being
// built separately, and this function only fixes the call shape that the
// parent class work (T601, vmop-4340) needs. It admits everything until the
// evaluator replaces the body.
//
// TODO(T200): replace the stub with the evaluator. It currently returns nil.
func ChildClassWithinParent(
	child, parent *vmopv1.VirtualMachineClassSpec) []ClassViolation {

	return nil
}
