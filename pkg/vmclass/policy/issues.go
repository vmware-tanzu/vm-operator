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

// Issue is one field that is not compliant or exceeds a limit. Path is the
// field's path and Message says why, without the path.
type Issue struct {
	Path    string
	Message string
}

// String returns the path and the message, for example
// "spec.cpu: 8 is above the maximum 4".
func (i Issue) String() string {
	return i.Path + ": " + i.Message
}

// ComplianceIssues collects how an intersected policy differs from what the left
// policy asks for, or how a VM differs from its policy (Check fills only
// NotCompliant). A limit on a field or bound that the left policy leaves open is
// not an issue.
type ComplianceIssues struct {
	// NotCompliant names the fields that have no valid intersection, which
	// Intersect omits from the result, and the fields whose default
	// CheckDefaults rejects, which stay in it.
	NotCompliant []Issue

	// ExceedsLimits names the fields whose intersection is valid but narrower
	// than the left policy.
	ExceedsLimits []Issue
}

func (i *ComplianceIssues) notCompliantf(field, format string, args ...any) {
	i.NotCompliant = append(i.NotCompliant, Issue{Path: field, Message: fmt.Sprintf(format, args...)})
}

func (i *ComplianceIssues) exceedsLimitsf(field, format string, args ...any) {
	i.ExceedsLimits = append(i.ExceedsLimits, Issue{Path: field, Message: fmt.Sprintf(format, args...)})
}

// NotCompliantf records a field that is not compliant.
func (i *ComplianceIssues) NotCompliantf(field, format string, args ...any) {
	i.notCompliantf(field, format, args...)
}

// Empty returns true when there are no issues.
func (i *ComplianceIssues) Empty() bool {
	return len(i.NotCompliant) == 0 && len(i.ExceedsLimits) == 0
}

// Message lists every field, not compliant ones first.
func (i *ComplianceIssues) Message() string {
	all := make([]string, 0, len(i.NotCompliant)+len(i.ExceedsLimits))
	for _, is := range slices.Concat(i.NotCompliant, i.ExceedsLimits) {
		all = append(all, is.String())
	}
	return strings.Join(all, "; ")
}
