// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"strconv"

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

// irange returns an integer range with the given values. An empty string leaves
// a value unset.
func irange(lo, def, hi string) *vmopv1.IntRange {
	parse := func(s string) *int32 {
		if s == "" {
			return nil
		}
		n, err := strconv.ParseInt(s, 10, 32)
		ExpectWithOffset(2, err).ToNot(HaveOccurred())
		return ptr.To(int32(n))
	}
	return &vmopv1.IntRange{Min: parse(lo), Default: parse(def), Max: parse(hi)}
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

		It("adds b's bounds to a range without a default, without an issue", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("", "", ""), qrange("2", "", "64"), &issues)
			Expect(out).To(Equal(qrange("2", "", "64")))
			Expect(issues.Empty()).To(BeTrue())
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

		DescribeTable("omits a policy that needs more values than there are", func(a vmopv1.Int32ListPolicy) {
			a.Count = &vmopv1.CountRange{Min: ptr.To[int32](4)}
			Expect(policy.IntersectInt32List("p", &a, zero2, &issues)).To(BeNil())
			Expect(issues.NotCompliant).To(Equal([]string{"p: requires at least 4 values, but only 3 are available"}))
			Expect(issues.Narrowed).To(BeEmpty())
		},
			Entry("with no allowed list", vmopv1.Int32ListPolicy{}),
			Entry("with an allowed list", vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1, 2, 3}}),
		)

		It("keeps a min count that the values can meet, or when they are not known", func() {
			count := &vmopv1.CountRange{Min: ptr.To[int32](3)}
			out := policy.IntersectInt32List("p", &vmopv1.Int32ListPolicy{Count: count}, zero2, &issues)
			Expect(out.Count).To(Equal(count))
			out = policy.IntersectInt32List("p", &vmopv1.Int32ListPolicy{Count: count}, &vmopv1.Int32ListPolicy{}, &issues)
			Expect(out).To(Equal(&vmopv1.Int32ListPolicy{Count: count}))
			Expect(issues.Empty()).To(BeTrue())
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

	Context("nil ranges", func() {
		It("returns nil for a nil a and a copy of a for a nil b", func() {
			Expect(policy.IntersectQuantityRange("r", nil, qrange("", "", "4"), &issues)).To(BeNil())
			Expect(policy.IntersectQuantityRange("r", qrange("1", "", ""), nil, &issues)).
				To(Equal(qrange("1", "", "")))
			Expect(policy.IntersectIntRange("r", nil, &vmopv1.IntRange{}, &issues)).To(BeNil())
			Expect(policy.IntersectIntRange("r", &vmopv1.IntRange{Max: ptr.To[int32](2)}, nil, &issues)).
				To(Equal(&vmopv1.IntRange{Max: ptr.To[int32](2)}))
			Expect(policy.IntersectCPUFrequencyRange("r", nil, &vmopv1.CPUFrequencyRange{}, &issues)).To(BeNil())
			Expect(policy.IntersectCPUFrequencyRange("r", &vmopv1.CPUFrequencyRange{Max: mhz("1GHz")}, nil, &issues)).
				To(Equal(&vmopv1.CPUFrequencyRange{Max: mhz("1GHz")}))
			Expect(issues.Empty()).To(BeTrue())
		})
	})

	Context("IntersectVGPUs", func() {
		zone := &vmopv1.VGPUDeviceListPolicy{Allowed: &[]vmopv1.VGPUDeviceAllowed{
			vgpu("grid_a100-4c"), vgpu("grid_a100-8c"), vgpu("grid_h100-4c"),
		}}

		It("keeps a's entries as written, with their shared count", func() {
			a := &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{{
					VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid_a100-*")},
					Count:             &vmopv1.CountRange{Max: ptr.To[int32](1)},
				}},
			}
			out := policy.IntersectVGPUs("v", a, zone, &issues)
			Expect(out).To(Equal(a))
			Expect(issues.Empty()).To(BeTrue())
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

		It("omits the policy when an entry with a min matches no profile of b", func() {
			out := policy.IntersectVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{{
					VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid_l40-*")},
					Count:             &vmopv1.CountRange{Min: ptr.To[int32](1)},
				}},
			}, zone, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(ConsistOf(`v: entry "grid_l40-*" requires at least 1 devices, but no profile is available`))
		})
	})

	Context("ResolveVGPUs", func() {
		zone := &vmopv1.VGPUDeviceListPolicy{Allowed: &[]vmopv1.VGPUDeviceAllowed{
			vgpu("grid_a100-4c"), vgpu("grid_a100-8c"), vgpu("grid_h100-4c"),
		}}
		entry := func(count *vmopv1.CountRange, names ...string) vmopv1.VGPUDeviceResolvedAllowed {
			return vmopv1.VGPUDeviceResolvedAllowed{ProfileNames: names, Count: count}
		}
		maxN := func(n int32) *vmopv1.CountRange { return &vmopv1.CountRange{Max: ptr.To(n)} }

		It("resolves a pattern to every profile it matches, with one shared count", func() {
			out := policy.ResolveVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Count: maxN(3),
				Allowed: &[]vmopv1.VGPUDeviceAllowed{
					{VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid_a100-*")}, Count: maxN(1)},
					{VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid_h100-*")}, Count: maxN(2)},
				},
			}, zone, &issues)
			Expect(out.Count).To(Equal(maxN(3)))
			Expect(*out.Allowed).To(Equal([]vmopv1.VGPUDeviceResolvedAllowed{
				entry(maxN(1), "grid_a100-4c", "grid_a100-8c"),
				entry(maxN(2), "grid_h100-4c"),
			}))
			Expect(issues.Empty()).To(BeTrue())
		})

		It("gives a profile only to the first entry that matches it", func() {
			out := policy.ResolveVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{
					{VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid_a100-8c")}, Count: maxN(1)},
					vgpu("grid_a100-*"),
				},
			}, zone, &issues)
			Expect(*out.Allowed).To(Equal([]vmopv1.VGPUDeviceResolvedAllowed{
				entry(maxN(1), "grid_a100-8c"),
				entry(nil, "grid_a100-4c"),
			}))
		})

		It("leaves out denied profiles", func() {
			out := policy.ResolveVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpu("grid_a100-*")},
				Denied:  []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To("grid_a100-8c")}},
			}, zone, &issues)
			Expect(*out.Allowed).To(Equal([]vmopv1.VGPUDeviceResolvedAllowed{entry(nil, "grid_a100-4c")}))
		})

		It("resolves a class with no allowed list to one entry with every profile it does not deny", func() {
			out := policy.ResolveVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Denied: []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To("grid_h100-*")}},
			}, zone, &issues)
			Expect(*out.Allowed).To(Equal([]vmopv1.VGPUDeviceResolvedAllowed{
				entry(nil, "grid_a100-4c", "grid_a100-8c"),
			}))
		})

		It("drops an entry that matches no profile without an issue", func() {
			out := policy.ResolveVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpu("grid_l40-*"), vgpu("grid_h100-4c")},
			}, zone, &issues)
			Expect(*out.Allowed).To(Equal([]vmopv1.VGPUDeviceResolvedAllowed{entry(nil, "grid_h100-4c")}))
			Expect(issues.Empty()).To(BeTrue())
		})

		It("returns an empty allowed list when b allows none", func() {
			out := policy.ResolveVGPUs("v", &vmopv1.VGPUDeviceListPolicy{},
				&vmopv1.VGPUDeviceListPolicy{Allowed: &[]vmopv1.VGPUDeviceAllowed{}}, &issues)
			Expect(*out.Allowed).To(BeEmpty())
			Expect(issues.Empty()).To(BeTrue())
		})

		It("resolves an escaped entry of b to its literal name", func() {
			out := policy.ResolveVGPUs("v",
				&vmopv1.VGPUDeviceListPolicy{Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpu("a*")}},
				&vmopv1.VGPUDeviceListPolicy{Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpu(`a\*b`)}}, &issues)
			Expect(*out.Allowed).To(Equal([]vmopv1.VGPUDeviceResolvedAllowed{entry(nil, "a*b")}))
		})

		It("returns nil when an entry with a min matches no profile", func() {
			out := policy.ResolveVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{{
					VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid_l40-*")},
					Count:             &vmopv1.CountRange{Min: ptr.To[int32](1)},
				}},
			}, zone, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})

		DescribeTable("compares the min of the list with the max of its entries",
			func(second *vmopv1.CountRange, ok bool) {
				out := policy.ResolveVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
					Count: &vmopv1.CountRange{Min: ptr.To[int32](3)},
					Allowed: &[]vmopv1.VGPUDeviceAllowed{
						{VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid_a100-*")}, Count: maxN(1)},
						{VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid_h100-*")}, Count: second},
						// No profile matches it, so its max does not count.
						{VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid_l40-*")}, Count: maxN(9)},
					},
				}, zone, &issues)
				Expect(out != nil).To(Equal(ok))
				if ok {
					Expect(issues.Empty()).To(BeTrue())
				} else {
					Expect(issues.NotCompliant).To(Equal(
						[]string{"v: requires at least 3 devices, but at most 2 can be used"}))
				}
			},
			Entry("too low", maxN(1), false),
			Entry("enough", maxN(2), true),
			Entry("an entry with no max", nil, true),
		)

		It("returns nil when the list has a min and no profile is allowed", func() {
			out := policy.ResolveVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Count:   &vmopv1.CountRange{Min: ptr.To[int32](1)},
				Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpu("grid_l40-*")},
			}, zone, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(ConsistOf("v: requires at least 1 devices, but no profile is available"))
		})
	})

	Context("IntersectDirectPathIODevices", func() {
		zone := &vmopv1.DynamicDirectPathIODeviceListPolicy{
			Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{device(1, 2), device(1, 3)},
		}

		It("keeps a's entries as written", func() {
			a := &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{{
					DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{VendorID: ptr.To[int64](1)},
					Count:                            &vmopv1.CountRange{Max: ptr.To[int32](1)},
				}},
			}
			out := policy.IntersectDirectPathIODevices("d", a, zone, &issues)
			Expect(out).To(Equal(a))
			Expect(issues.Empty()).To(BeTrue())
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

	Context("ResolveDirectPathIODevices", func() {
		zone := &vmopv1.DynamicDirectPathIODeviceListPolicy{
			Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{device(1, 2), device(1, 3), device(4, 5)},
		}
		id := func(v, d int64) vmopv1.DynamicDirectPathIODeviceMatcher {
			return vmopv1.DynamicDirectPathIODeviceMatcher{VendorID: &v, DeviceID: &d}
		}

		It("resolves a vendor-only entry to every device of the vendor, with one shared count", func() {
			out := policy.ResolveDirectPathIODevices("d", &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{{
					DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{VendorID: ptr.To[int64](1)},
					Count:                            &vmopv1.CountRange{Max: ptr.To[int32](1)},
				}},
			}, zone, &issues)
			Expect(*out.Allowed).To(Equal([]vmopv1.DynamicDirectPathIODeviceResolvedAllowed{{
				Devices: []vmopv1.DynamicDirectPathIODeviceMatcher{id(1, 2), id(1, 3)},
				Count:   &vmopv1.CountRange{Max: ptr.To[int32](1)},
			}}))
			Expect(issues.Empty()).To(BeTrue())
		})

		It("resolves a class with no allowed list to one entry with every device it does not deny", func() {
			out := policy.ResolveDirectPathIODevices("d", &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Denied: []vmopv1.DynamicDirectPathIODeviceMatcher{{VendorID: ptr.To[int64](1)}},
			}, zone, &issues)
			Expect(*out.Allowed).To(Equal([]vmopv1.DynamicDirectPathIODeviceResolvedAllowed{{
				Devices: []vmopv1.DynamicDirectPathIODeviceMatcher{id(4, 5)},
			}}))
		})

		It("returns nil when an entry with a min matches no device", func() {
			out := policy.ResolveDirectPathIODevices("d", &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{{
					DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{VendorID: ptr.To[int64](9)},
					Count:                            &vmopv1.CountRange{Min: ptr.To[int32](1)},
				}},
			}, zone, &issues)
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

	It("takes b's Deny when a is Allow, so a field b closes stays closed", func() {
		a.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
		b.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
		out, _ := policy.Intersect(&a, &b)
		Expect(out.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))
		Expect(out.CPU).To(BeNil())
	})

	It("omits a field a does not list under Deny, even when b lists it", func() {
		b.CPU = irange("", "", "64")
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
		Expect(out.CPU).To(Equal(&vmopv1.IntRange{}))
		Expect(*out.Advanced.PNUMANodeAffinity.Allowed).To(Equal([]int32{0, 1}))
		Expect(issues.Empty()).To(BeTrue())
	})

	It("lists each field of a section that a does not list under Allow", func() {
		open := &vmopv1.BoolPolicy{}
		topology := &vmopv1.VirtualMachineClassCPUTopologyPolicy{
			CoresPerSocket: &vmopv1.IntRange{}, VNUMANodeCount: &vmopv1.IntRange{}, NUMAFixedAutoAffinityEnabled: open,
		}
		a.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
		for _, listed := range []bool{false, true} {
			want := &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				Topology: topology, LatencySensitivity: &vmopv1.EnumPolicy{}, HotAddEnabled: open, IOMMUEnabled: open,
				NestedHardwareVirtualizationEnabled: open, PerformanceCountersEnabled: open, ReservationLockedToMax: open,
			}
			if listed {
				fixed := vmopv1.FixedClassBool(true)
				a.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: fixed}
				want.HotAddEnabled = fixed
			}
			out, issues := policy.Intersect(&a, &b)
			Expect(out.CPUAdvanced).To(Equal(want))
			Expect(out.MemoryAdvanced).To(Equal(&vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
				HotAddEnabled: open, ReservationLockedToMax: open,
			}))
			Expect(issues.Empty()).To(BeTrue())
		}
	})

	It("omits a section that a does not list and b closes, without an issue", func() {
		a.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
		b.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
		out, issues := policy.Intersect(&a, &b)
		Expect(out.CPUAdvanced).To(BeNil())
		Expect(out.MemoryAdvanced).To(BeNil())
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

	It("takes denied values out of allowed values when b does not list the field", func() {
		a.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
			PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1, 2}, Denied: []int32{2}},
		}
		out, issues := policy.Intersect(&a, &b)
		Expect(out.Advanced.PNUMANodeAffinity).To(Equal(&vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1}}))
		Expect(issues.Empty()).To(BeTrue())
	})

	It("reports a value of a that b closes under Deny", func() {
		b.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
		a.CPU = irange("", "2", "")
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
		a.CPU = irange("1", "2", "128")
		b.CPU = irange("", "", "64")
		_, _ = policy.Intersect(&a, &b)
		Expect(a.CPU).To(Equal(irange("1", "2", "128")))
	})
})

var _ = Describe("IntersectBool", Label(testlabels.API), func() {
	var issues policy.ComplianceIssues

	BeforeEach(func() {
		issues = policy.ComplianceIssues{}
	})

	It("keeps a when b is not fixed", func() {
		a := &vmopv1.BoolPolicy{Default: ptr.To(true)}
		Expect(policy.IntersectBool("f", a, &vmopv1.BoolPolicy{}, &issues)).To(Equal(a))
		Expect(issues.Empty()).To(BeTrue())
	})

	It("reports a default b does not permit", func() {
		a := &vmopv1.BoolPolicy{Default: ptr.To(true)}
		Expect(policy.IntersectBool("f", a, vmopv1.FixedClassBool(false), &issues)).To(BeNil())
		Expect(issues.NotCompliant).To(ConsistOf("f: default true is not supported"))
	})

	It("narrows an overridable a to b's value", func() {
		a := &vmopv1.BoolPolicy{Default: ptr.To(false), AllowOverride: ptr.To(true)}
		Expect(policy.IntersectBool("f", a, vmopv1.FixedClassBool(false), &issues)).To(Equal(vmopv1.FixedClassBool(false)))
		Expect(issues.Narrowed).To(ConsistOf("f: narrowed to false only"))
	})

	It("fixes an empty a without an issue", func() {
		Expect(policy.IntersectBool("f", &vmopv1.BoolPolicy{}, vmopv1.FixedClassBool(false), &issues)).To(Equal(vmopv1.FixedClassBool(false)))
		Expect(issues.Empty()).To(BeTrue())
	})

	It("keeps a fixed a with the same value without an issue", func() {
		Expect(policy.IntersectBool("f", vmopv1.FixedClassBool(false), vmopv1.FixedClassBool(false), &issues)).To(Equal(vmopv1.FixedClassBool(false)))
		Expect(issues.Empty()).To(BeTrue())
	})
})

var _ = Describe("Intersect cpuAdvanced", Label(testlabels.API), func() {
	var a, b vmopv1.VirtualMachineClassSpec

	BeforeEach(func() {
		a = vmopv1.VirtualMachineClassSpec{UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyDeny}
		b = vmopv1.VirtualMachineClassSpec{UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow}
		b.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
				VNUMANodeCount: &vmopv1.IntRange{Max: ptr.To[int32](8)},
			},
			PerformanceCountersEnabled: vmopv1.FixedClassBool(false),
		}
	})

	It("narrows the topology and booleans and keeps the other fields", func() {
		a.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
				VNUMANodeCount: &vmopv1.IntRange{Default: ptr.To[int32](2), Max: ptr.To[int32](16)},
			},
			LatencySensitivity:         &vmopv1.EnumPolicy{Default: ptr.To("Normal")},
			PerformanceCountersEnabled: &vmopv1.BoolPolicy{Default: ptr.To(false)},
		}
		out, issues := policy.Intersect(&a, &b)
		Expect(out.CPUAdvanced).To(Equal(&vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
				VNUMANodeCount: &vmopv1.IntRange{Default: ptr.To[int32](2), Max: ptr.To[int32](8)},
			},
			LatencySensitivity:         &vmopv1.EnumPolicy{Default: ptr.To("Normal")},
			PerformanceCountersEnabled: vmopv1.FixedClassBool(false),
		}))
		Expect(issues.NotCompliant).To(BeEmpty())
		Expect(issues.Narrowed).To(ConsistOf(
			"cpuAdvanced.topology.vnumaNodeCount: max 16 narrowed to 8",
			"cpuAdvanced.performanceCountersEnabled: narrowed to false only"))
	})

	It("omits cpuAdvanced that a Deny a does not list", func() {
		out, issues := policy.Intersect(&a, &b)
		Expect(out.CPUAdvanced).To(BeNil())
		Expect(issues.Empty()).To(BeTrue())
	})
})

var _ = Describe("CheckDefaults", Label(testlabels.API), func() {
	var a, b vmopv1.VirtualMachineClassSpec

	BeforeEach(func() {
		a = vmopv1.VirtualMachineClassSpec{}
		b = vmopv1.VirtualMachineClassSpec{
			CPU: irange("", "", "256"),
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
					CoresPerSocket: &vmopv1.IntRange{Min: ptr.To[int32](1), Max: ptr.To[int32](32)},
				},
				NestedHardwareVirtualizationEnabled: vmopv1.FixedClassBool(false),
			},
		}
	})

	It("reports defaults outside b without changing a", func() {
		a.CPU = irange("1", "512", "1024")
		a.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
				CoresPerSocket: &vmopv1.IntRange{Default: ptr.To[int32](64)},
			},
			NestedHardwareVirtualizationEnabled: &vmopv1.BoolPolicy{Default: ptr.To(true)},
		}
		issues := policy.CheckDefaults(&a, &b, "at hardware version 20")
		Expect(issues.NotCompliant).To(ConsistOf(
			"cpu: default 512 is above the maximum 256 at hardware version 20",
			"cpuAdvanced.topology.coresPerSocket: default 64 is above the maximum 32 at hardware version 20",
			"cpuAdvanced.nestedHardwareVirtualizationEnabled: default true is not supported at hardware version 20"))
		Expect(issues.Narrowed).To(BeEmpty())
		Expect(a.CPU).To(Equal(irange("1", "512", "1024")))
	})

	It("permits defaults within b and a topology default of auto", func() {
		a.CPU = irange("1", "8", "1024")
		a.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
				CoresPerSocket: &vmopv1.IntRange{Default: ptr.To[int32](0)},
			},
			NestedHardwareVirtualizationEnabled: &vmopv1.BoolPolicy{Default: ptr.To(false)},
		}
		issues := policy.CheckDefaults(&a, &b, "")
		Expect(issues.Empty()).To(BeTrue())
	})
})
