// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmopv1_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

var _ = Describe("EffectiveClassComputeSpec", Label(testlabels.API), func() {
	It("copies only the raw default into a typed policy that has none", func() {
		allowed := []string{"Normal", "High"}
		spec := &vmopv1.VirtualMachineClassSpec{
			ConfigSpec: []byte(`{"_typeName":"VirtualMachineConfigSpec","cpuHotAddEnabled":false,"latencySensitivity":{"level":"high"}}`),
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedSpec{
				HotAddEnabled:      &vmopv1.BoolPolicy{AllowOverride: ptr.To(true)},
				LatencySensitivity: &vmopv1.EnumPolicy{Allowed: &allowed},
			},
		}

		effective, err := vmopv1util.EffectiveClassComputeSpec(spec)
		Expect(err).ToNot(HaveOccurred())

		Expect(effective.CPUAdvanced.HotAddEnabled.AllowOverride).To(HaveValue(BeTrue()))
		Expect(effective.CPUAdvanced.HotAddEnabled.Default).To(HaveValue(BeFalse()))
		Expect(effective.CPUAdvanced.LatencySensitivity.Allowed).To(HaveValue(Equal(allowed)))
		Expect(effective.CPUAdvanced.LatencySensitivity.Default).To(HaveValue(Equal("High")))

		// The input is not modified.
		Expect(spec.CPUAdvanced.HotAddEnabled.Default).To(BeNil())
		Expect(spec.CPUAdvanced.LatencySensitivity.Default).To(BeNil())
	})

	It("keeps a typed default over a raw preset", func() {
		spec := &vmopv1.VirtualMachineClassSpec{
			ConfigSpec:  []byte(`{"_typeName":"VirtualMachineConfigSpec","cpuHotAddEnabled":true}`),
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedSpec{HotAddEnabled: vmopv1.FixedClassBool(false)},
		}
		effective, err := vmopv1util.EffectiveClassComputeSpec(spec)
		Expect(err).ToNot(HaveOccurred())
		Expect(effective.CPUAdvanced.HotAddEnabled).To(Equal(vmopv1.FixedClassBool(false)))
	})
})
