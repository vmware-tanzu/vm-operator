// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"cmp"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// CheckDefaults reports the defaults of a that b does not permit, as not
// compliant. It only checks: unlike Intersect, it does not narrow a's min or
// max, so b can be narrower than the bounds a VM can reach, for example the
// options of the hardware version a VM gets by default. where, when not
// empty, is appended to each message.
//
// It checks the cpu and memory defaults and the cpuAdvanced topology defaults
// against b's min and max, and the cpuAdvanced nested hardware virtualization
// and performance counter defaults against a fixed boolean of b. A
// topology default of 0 means auto and is always permitted.
func CheckDefaults(a, b *vmopv1.VirtualMachineClassSpec, where string) ComplianceIssues {
	var issues ComplianceIssues

	if a.CPU != nil && b.CPU != nil {
		defaultWithin("cpu", where, intBounds(a.CPU), intBounds(b.CPU),
			cmp.Compare[int32], intString, &issues)
	}
	if a.Memory != nil && b.Memory != nil {
		defaultWithin("memory", where, quantityBounds(a.Memory), quantityBounds(b.Memory),
			compareQuantity, quantityString, &issues)
	}

	ac, bc := a.CPUAdvanced, b.CPUAdvanced
	if ac == nil || bc == nil {
		return issues
	}

	if at, bt := ac.Topology, bc.Topology; at != nil && bt != nil {
		topology := func(name string, a, b *vmopv1.IntRange) {
			if a != nil && b != nil && (a.Default == nil || *a.Default != 0) {
				defaultWithin("cpuAdvanced.topology."+name, where, intBounds(a), intBounds(b),
					cmp.Compare[int32], intString, &issues)
			}
		}
		topology("coresPerSocket", at.CoresPerSocket, bt.CoresPerSocket)
		topology("vnumaNodeCount", at.VNUMANodeCount, bt.VNUMANodeCount)
	}

	boolean := func(name string, a, b *vmopv1.BoolPolicy) {
		if a != nil && a.Default != nil && fixed(b) && *a.Default != *b.Default {
			msg := "default %t is not supported"
			if where != "" {
				msg += " " + where
			}
			issues.notCompliantf("cpuAdvanced."+name, msg, *a.Default)
		}
	}
	boolean("nestedHardwareVirtualizationEnabled",
		ac.NestedHardwareVirtualizationEnabled, bc.NestedHardwareVirtualizationEnabled)
	boolean("performanceCountersEnabled",
		ac.PerformanceCountersEnabled, bc.PerformanceCountersEnabled)

	return issues
}
