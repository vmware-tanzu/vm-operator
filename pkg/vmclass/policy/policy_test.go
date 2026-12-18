// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/pkg/vmclass/policy"
)

func qty(s string) *resource.Quantity {
	q := resource.MustParse(s)
	return &q
}

func mhz(s string) *vmopv1.CPUFrequency {
	f := vmopv1.CPUFrequency(s)
	return &f
}

func qrange(lo, def, hi string) *vmopv1.ResourceQuantityRange {
	r := &vmopv1.ResourceQuantityRange{}
	if lo != "" {
		r.Min = qty(lo)
	}
	if def != "" {
		r.Default = qty(def)
	}
	if hi != "" {
		r.Max = qty(hi)
	}
	return r
}

func vgpu(name string) vmopv1.VGPUDeviceAllowed {
	return vmopv1.VGPUDeviceAllowed{VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To(name)}}
}

func device(vendorID, deviceID int64) vmopv1.DynamicDirectPathIODeviceAllowed {
	return vmopv1.DynamicDirectPathIODeviceAllowed{
		DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{
			VendorID: ptr.To(vendorID), DeviceID: ptr.To(deviceID),
		},
	}
}

var _ = Describe("Intersect helpers", Label(testlabels.API), func() {
	var issues policy.ComplianceIssues

	BeforeEach(func() {
		issues = policy.ComplianceIssues{}
	})

	Context("IntersectQuantityRange", func() {
		hi := qrange("", "", "64")

		It("keeps a range within b", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("1", "2", "8"), hi, &issues)
			Expect(out).To(Equal(qrange("1", "2", "8")))
			Expect(issues.Empty()).To(BeTrue())
		})

		It("narrows a max above b's max", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("1", "2", "128"), hi, &issues)
			Expect(out.Max.Value()).To(Equal(int64(64)))
			Expect(issues.Narrowed).To(ConsistOf("cpu: max 128 narrowed to 64"))
			Expect(issues.NotCompliant).To(BeEmpty())
		})

		It("narrows a min below b's min", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("1", "4", "8"), qrange("2", "", ""), &issues)
			Expect(out.Min.Value()).To(Equal(int64(2)))
			Expect(issues.Narrowed).To(HaveLen(1))
		})

		It("adds b's max to an open range with a default, without an issue", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("", "2", ""), hi, &issues)
			Expect(out.Max.Value()).To(Equal(int64(64)))
			Expect(issues.Empty()).To(BeTrue())
		})

		It("adds no max to a range without a default", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("", "", ""), hi, &issues)
			Expect(out.Max).To(BeNil())
		})

		It("omits a range whose default is above b's max", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("1", "96", "128"), hi, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(ConsistOf(ContainSubstring("cpu: default 96")))
		})

		It("omits a range whose min is above b's max", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("80", "", ""), hi, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})

		It("omits a range whose default is below b's min", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("", "1", ""), qrange("2", "", ""), &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})

		It("does not change a range when b is {}", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("1", "2", ""), qrange("", "", ""), &issues)
			Expect(out).To(Equal(qrange("1", "2", "")))
		})
	})

	Context("IntersectIntRange", func() {
		hi := &vmopv1.IntRange{Max: ptr.To[int32](21)}

		It("narrows a max above b's max", func() {
			out := policy.IntersectIntRange("hardware.version",
				&vmopv1.IntRange{Default: ptr.To[int32](20), Max: ptr.To[int32](23)}, hi, &issues)
			Expect(*out.Max).To(Equal(int32(21)))
			Expect(issues.Narrowed).To(HaveLen(1))
		})

		It("omits a range whose default is above b's max", func() {
			out := policy.IntersectIntRange("hardware.version",
				&vmopv1.IntRange{Default: ptr.To[int32](22)}, hi, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})
	})

	Context("IntersectCPUFrequencyRange", func() {
		It("compares values in MHz and keeps the original units", func() {
			out := policy.IntersectCPUFrequencyRange("f",
				&vmopv1.CPUFrequencyRange{Default: mhz("1GHz"), Max: mhz("40GHz")},
				&vmopv1.CPUFrequencyRange{Max: mhz("19200MHz")}, &issues)
			Expect(*out.Default).To(Equal(vmopv1.CPUFrequency("1GHz")))
			Expect(*out.Max).To(Equal(vmopv1.CPUFrequency("19200MHz")))
			Expect(issues.Narrowed).To(HaveLen(1))
		})
	})

	Context("IntersectInt32List", func() {
		zero2 := &vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1, 2}}

		It("lists b's values without a's denied values when a has no allowed list", func() {
			out := policy.IntersectInt32List("p", &vmopv1.Int32ListPolicy{Denied: []int32{1}}, zero2, &issues)
			Expect(*out.Allowed).To(Equal([]int32{0, 2}))
			Expect(out.Denied).To(BeNil())
			Expect(issues.Empty()).To(BeTrue())
		})

		It("narrows allowed values that b does not permit", func() {
			out := policy.IntersectInt32List("p", &vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1, 5}}, zero2, &issues)
			Expect(*out.Allowed).To(Equal([]int32{0, 1}))
			Expect(issues.Narrowed).To(HaveLen(1))
		})

		It("omits a policy whose default value b does not permit", func() {
			out := policy.IntersectInt32List("p", &vmopv1.Int32ListPolicy{Default: &[]int32{3}}, zero2, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})

		It("keeps the denied values of both when neither has an allowed list", func() {
			out := policy.IntersectInt32List("p",
				&vmopv1.Int32ListPolicy{Denied: []int32{1}},
				&vmopv1.Int32ListPolicy{Denied: []int32{2}}, &issues)
			Expect(out.Allowed).To(BeNil())
			Expect(out.Denied).To(Equal([]int32{1, 2}))
		})

		It("does not report b's denied values as narrowed when a has no allowed list", func() {
			out := policy.IntersectInt32List("p", &vmopv1.Int32ListPolicy{},
				&vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1}, Denied: []int32{1}}, &issues)
			Expect(*out.Allowed).To(Equal([]int32{0}))
			Expect(issues.Empty()).To(BeTrue())
		})
	})

	Context("IntersectVGPUs", func() {
		zone := &vmopv1.VGPUDeviceListPolicy{Allowed: &[]vmopv1.VGPUDeviceAllowed{
			vgpu("grid_a100-4c"), vgpu("grid_a100-8c"), vgpu("grid_h100-4c"),
		}}

		It("lists b's profiles that a allows, with a's count", func() {
			out := policy.IntersectVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{{
					VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid_a100-*")},
					Count:             &vmopv1.CountRange{Max: ptr.To[int32](2)},
				}},
				Denied: []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To("grid_a100-8c")}},
			}, zone, &issues)
			Expect(*out.Allowed).To(HaveLen(1))
			Expect(*(*out.Allowed)[0].ProfileName).To(Equal("grid_a100-4c"))
			Expect(*(*out.Allowed)[0].Count.Max).To(Equal(int32(2)))
			Expect(out.Denied).To(BeNil())
			Expect(issues.Empty()).To(BeTrue())
		})

		It("lists every profile of b when a has no allowed list", func() {
			out := policy.IntersectVGPUs("v", &vmopv1.VGPUDeviceListPolicy{}, zone, &issues)
			Expect(*out.Allowed).To(HaveLen(3))
		})

		It("returns an empty allowed list when b allows none", func() {
			out := policy.IntersectVGPUs("v", &vmopv1.VGPUDeviceListPolicy{},
				&vmopv1.VGPUDeviceListPolicy{Allowed: &[]vmopv1.VGPUDeviceAllowed{}}, &issues)
			Expect(*out.Allowed).To(BeEmpty())
			Expect(issues.Empty()).To(BeTrue())
		})

		It("matches an escaped entry of b as its literal name", func() {
			out := policy.IntersectVGPUs("v",
				&vmopv1.VGPUDeviceListPolicy{Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpu("a*")}},
				&vmopv1.VGPUDeviceListPolicy{Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpu(`a\*b`)}}, &issues)
			Expect(*out.Allowed).To(HaveLen(1))
			Expect(*(*out.Allowed)[0].ProfileName).To(Equal(`a\*b`))
		})

		It("omits the policy when a default profile is not in b", func() {
			out := policy.IntersectVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "grid_l40-4c"}},
			}, zone, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})

		It("does not intersect two patterns", func() {
			out := policy.IntersectVGPUs("v", &vmopv1.VGPUDeviceListPolicy{},
				&vmopv1.VGPUDeviceListPolicy{Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpu("grid_*")}}, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(ConsistOf(ContainSubstring("not supported")))
		})

		It("omits the policy when b denies a default profile and has no allowed list", func() {
			out := policy.IntersectVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "grid_a100-4c"}},
			}, &vmopv1.VGPUDeviceListPolicy{
				Denied: []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To("grid_a100-*")}},
			}, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})
	})

	Context("IntersectDirectPathIODevices", func() {
		zone := &vmopv1.DynamicDirectPathIODeviceListPolicy{
			Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{device(1, 2), device(1, 3)},
		}

		It("lists b's devices that a allows", func() {
			out := policy.IntersectDirectPathIODevices("d", &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{{
					DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{DeviceID: ptr.To[int64](3)},
				}},
			}, zone, &issues)
			Expect(*out.Allowed).To(HaveLen(1))
			Expect(*(*out.Allowed)[0].DeviceID).To(Equal(int64(3)))
		})

		It("omits the policy when a default device is not in b", func() {
			out := policy.IntersectDirectPathIODevices("d", &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Default: []vmopv1.DynamicDirectPathIODevice{{Name: "d0", VendorID: 9, DeviceID: 9}},
			}, zone, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})

		It("omits the policy when b denies a default device and has no allowed list", func() {
			out := policy.IntersectDirectPathIODevices("d", &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Default: []vmopv1.DynamicDirectPathIODevice{{Name: "d0", VendorID: 1, DeviceID: 2}},
			}, &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Denied: []vmopv1.DynamicDirectPathIODeviceMatcher{{VendorID: ptr.To[int64](1)}},
			}, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})
	})
})

var _ = Describe("Intersect", Label(testlabels.API), func() {
	var a, b vmopv1.VirtualMachineClassSpec

	BeforeEach(func() {
		a = vmopv1.VirtualMachineClassSpec{UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyDeny}
		b = vmopv1.VirtualMachineClassSpec{UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow}
	})

	It("keeps a's unlistedFieldPolicy", func() {
		out, _ := policy.Intersect(&a, &b)
		Expect(out.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))
	})

	It("omits a field a does not list under Deny, even when b lists it", func() {
		b.CPU = qrange("", "", "64")
		out, issues := policy.Intersect(&a, &b)
		Expect(out.CPU).To(BeNil())
		Expect(issues.Empty()).To(BeTrue())
	})

	It("narrows {} by b for a field a does not list under Allow", func() {
		a.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
		b.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
			PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1}},
		}
		out, issues := policy.Intersect(&a, &b)
		Expect(out.CPU).To(Equal(&vmopv1.ResourceQuantityRange{}))
		Expect(out.CPUAdvanced).To(Equal(&vmopv1.VirtualMachineClassCPUAdvancedPolicy{}))
		Expect(*out.Advanced.PNUMANodeAffinity.Allowed).To(Equal([]int32{0, 1}))
		Expect(issues.Empty()).To(BeTrue())
	})

	It("keeps a's value when b does not list the field under Allow", func() {
		a.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			HotAddEnabled: &vmopv1.BoolPolicy{Default: ptr.To(true)},
		}
		out, issues := policy.Intersect(&a, &b)
		Expect(out.CPUAdvanced).To(Equal(a.CPUAdvanced))
		Expect(issues.Empty()).To(BeTrue())
	})

	It("reports a value of a that b closes under Deny", func() {
		b.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
		a.CPU = qrange("", "2", "")
		out, issues := policy.Intersect(&a, &b)
		Expect(out.CPU).To(BeNil())
		Expect(issues.NotCompliant).To(ConsistOf("cpu: is not allowed"))
	})

	It("reports a field with no intersect rule when both list it", func() {
		a.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To("gold")}
		b.ReservedProfileName = &vmopv1.EnumPolicy{}
		out, issues := policy.Intersect(&a, &b)
		Expect(out.ReservedProfileName).To(BeNil())
		Expect(issues.NotCompliant).To(ConsistOf(ContainSubstring("reservedProfileName")))
	})

	It("does not change a", func() {
		a.CPU = qrange("1", "2", "128")
		b.CPU = qrange("", "", "64")
		_, _ = policy.Intersect(&a, &b)
		Expect(a.CPU).To(Equal(qrange("1", "2", "128")))
	})
})
