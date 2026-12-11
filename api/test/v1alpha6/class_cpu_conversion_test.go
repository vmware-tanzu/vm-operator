// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6_test

import (
	"testing"

	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// These tests set the package-level host frequency, so they must not run in
// parallel with each other or use t.Parallel.
func TestClassCPUConversion(t *testing.T) {
	cores := func(s string) resource.Quantity { return resource.MustParse(s) }
	mhz := func(s string) *vmopv1.CPUFrequencyRange {
		f := vmopv1.CPUFrequency(s)
		a, b, c := f, f, f
		return &vmopv1.CPUFrequencyRange{Min: &a, Max: &b, Default: &c}
	}

	t.Run("converts cores with the host frequency and back", func(t *testing.T) {
		g := NewWithT(t)
		vmopv1.SetClassCPUHostFrequencyMHz(2400)
		t.Cleanup(func() { vmopv1.SetClassCPUHostFrequencyMHz(0) })

		g.Expect(vmopv1.LegacyClassCPUAllocation(cores("2"))).To(Equal(mhz("4800MHz")))
		g.Expect(vmopv1.LegacyClassCPULimit(cores("4"))).To(Equal(mhz("9600MHz")))

		back := vmopv1.ClassCPUDefault(mhz("4800MHz"))
		g.Expect(back.Cmp(cores("2"))).To(BeZero())
		limit := vmopv1.ClassCPULimitDefault(mhz("9600MHz"))
		g.Expect(limit.Cmp(cores("4"))).To(BeZero())
	})

	t.Run("converts fractional cores to whole MHz, rounding up", func(t *testing.T) {
		g := NewWithT(t)
		vmopv1.SetClassCPUHostFrequencyMHz(2001)
		t.Cleanup(func() { vmopv1.SetClassCPUHostFrequencyMHz(0) })

		// 500m of 2001 MHz is 1000.5, which rounds up to 1001.
		g.Expect(vmopv1.LegacyClassCPUAllocation(cores("500m"))).To(Equal(mhz("1001MHz")))
	})

	t.Run("treats zero, empty and negative requests as unset", func(t *testing.T) {
		g := NewWithT(t)
		vmopv1.SetClassCPUHostFrequencyMHz(2000)
		t.Cleanup(func() { vmopv1.SetClassCPUHostFrequencyMHz(0) })

		g.Expect(vmopv1.LegacyClassCPUAllocation(resource.Quantity{})).To(BeNil())
		g.Expect(vmopv1.LegacyClassCPUAllocation(cores("0"))).To(BeNil())
		g.Expect(vmopv1.LegacyClassCPUAllocation(cores("-1"))).To(BeNil())
		g.Expect(vmopv1.LegacyClassCPULimit(cores("0"))).To(BeNil())
	})

	t.Run("converts a legacy -1 limit to unlimited without the host frequency", func(t *testing.T) {
		g := NewWithT(t)
		vmopv1.SetClassCPUHostFrequencyMHz(0)

		g.Expect(vmopv1.LegacyClassCPULimit(cores("-1"))).To(Equal(&vmopv1.CPUFrequencyRange{}))
		unlimited := vmopv1.ClassCPULimitDefault(&vmopv1.CPUFrequencyRange{})
		g.Expect(unlimited.Cmp(cores("-1"))).To(BeZero())
	})

	t.Run("leaves the CPU unset until the host frequency is known", func(t *testing.T) {
		g := NewWithT(t)
		vmopv1.SetClassCPUHostFrequencyMHz(0)

		g.Expect(vmopv1.LegacyClassCPUAllocation(cores("2"))).To(BeNil())
		g.Expect(vmopv1.LegacyClassCPULimit(cores("2"))).To(BeNil())
		zero := vmopv1.ClassCPUDefault(mhz("4800MHz"))
		g.Expect(zero.IsZero()).To(BeTrue())
	})

	t.Run("projects an unset range to zero cores", func(t *testing.T) {
		g := NewWithT(t)
		vmopv1.SetClassCPUHostFrequencyMHz(2000)
		t.Cleanup(func() { vmopv1.SetClassCPUHostFrequencyMHz(0) })

		unset := vmopv1.ClassCPUDefault(nil)
		g.Expect(unset.IsZero()).To(BeTrue())
		unsetLimit := vmopv1.ClassCPULimitDefault(nil)
		g.Expect(unsetLimit.IsZero()).To(BeTrue())
	})
}
