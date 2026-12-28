// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6_test

import (
	"math"
	"testing"

	. "github.com/onsi/gomega"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

func TestClassCPUCountConversion(t *testing.T) {
	for _, tc := range []struct {
		name string
		cpus int64
		hub  int32
	}{
		{"a count", 4, 4},
		{"an unset count", 0, 0},
		{"the largest count that fits", math.MaxInt32, math.MaxInt32},
		{"a count above 32 bits", math.MaxInt32 + 1, math.MaxInt32},
		{"a count below 32 bits", math.MinInt32 - 1, math.MinInt32},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := NewWithT(t)

			var old vmopv1a5.VirtualMachineClass
			old.Spec.Hardware.Cpus = tc.cpus

			var hub vmopv1.VirtualMachineClass
			g.Expect(old.ConvertTo(&hub)).To(Succeed())
			g.Expect(hub.Spec.CPU).To(Equal(vmopv1.FixedClassInt(tc.hub)))

			var down vmopv1a5.VirtualMachineClass
			g.Expect(down.ConvertFrom(&hub)).To(Succeed())
			g.Expect(down.Spec.Hardware.Cpus).To(Equal(int64(tc.hub)))
		})
	}

	t.Run("a class with no CPU size", func(t *testing.T) {
		g := NewWithT(t)

		var down vmopv1a5.VirtualMachineClass
		g.Expect(down.ConvertFrom(&vmopv1.VirtualMachineClass{})).To(Succeed())
		g.Expect(down.Spec.Hardware.Cpus).To(BeZero())
	})
}
