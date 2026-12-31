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

// ComplianceIssues collects how an intersected policy differs from what the left
// policy asks for, or how a VM differs from its policy (Check fills only
// NotCompliant). A limit on a field or bound that the left policy leaves open is
// not an issue.
type ComplianceIssues struct {
	// NotCompliant names the fields that have no valid intersection, which
	// Intersect omits from the result, and the fields whose default
	// CheckDefaults rejects, which stay in it.
	NotCompliant []string

	// ExceedsLimits names the fields whose intersection is valid but narrower
	// than the left policy.
	ExceedsLimits []string
}

func (i *ComplianceIssues) notCompliantf(field, format string, args ...any) {
	i.NotCompliant = append(i.NotCompliant, field+": "+fmt.Sprintf(format, args...))
}

func (i *ComplianceIssues) exceedsLimitsf(field, format string, args ...any) {
	i.ExceedsLimits = append(i.ExceedsLimits, field+": "+fmt.Sprintf(format, args...))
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
	return strings.Join(append(slices.Clone(i.NotCompliant), i.ExceedsLimits...), "; ")
}
