// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package policy combines two VirtualMachineClass policies into the narrower
// one, and checks a VM against the result. The same rules narrow a class by a
// zone's hardware and, in Milestone 2, a child class by its parent.
package policy

import (
	"fmt"
	"slices"
	"strings"
)

// ComplianceIssues collects how an intersected policy differs from the left
// policy, or how a VM differs from its policy (Check fills only
// NotCompliant).
type ComplianceIssues struct {
	// NotCompliant names the fields that have no valid intersection. Each
	// such field is omitted from the result.
	NotCompliant []string

	// Narrowed names the fields whose intersection is valid but narrower
	// than the left policy.
	Narrowed []string
}

func (i *ComplianceIssues) notCompliantf(field, format string, args ...any) {
	i.NotCompliant = append(i.NotCompliant, field+": "+fmt.Sprintf(format, args...))
}

func (i *ComplianceIssues) narrowedf(field, format string, args ...any) {
	i.Narrowed = append(i.Narrowed, field+": "+fmt.Sprintf(format, args...))
}

// NotCompliantf records a field that has no valid intersection.
func (i *ComplianceIssues) NotCompliantf(field, format string, args ...any) {
	i.notCompliantf(field, format, args...)
}

// Empty returns true when the intersection is the left policy.
func (i *ComplianceIssues) Empty() bool {
	return len(i.NotCompliant) == 0 && len(i.Narrowed) == 0
}

// Message lists every field, not compliant ones first.
func (i *ComplianceIssues) Message() string {
	return strings.Join(append(slices.Clone(i.NotCompliant), i.Narrowed...), "; ")
}
