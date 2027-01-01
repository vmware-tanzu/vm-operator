// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy_test

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	vmopv1a1 "github.com/vmware-tanzu/vm-operator/api/v1alpha1"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/pkg/vmclass/policy"
)

// issueStrings returns each issue as "path: message".
func issueStrings(issues []policy.Issue) []string {
	out := make([]string, len(issues))
	for i := range issues {
		out[i] = issues[i].String()
	}
	return out
}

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
			Expect(issueStrings(issues.ExceedsLimits)).To(ConsistOf("cpu: max 128 narrowed to 64"))
			Expect(issueStrings(issues.NotCompliant)).To(BeEmpty())
		})

		It("narrows a min below b's min", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("1", "4", "8"), qrange("2", "", ""), &issues)
			Expect(out.Min.Value()).To(Equal(int64(2)))
			Expect(issueStrings(issues.ExceedsLimits)).To(HaveLen(1))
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
			Expect(issueStrings(issues.NotCompliant)).To(ConsistOf(ContainSubstring("cpu: default 96")))
		})

		It("omits a range whose min is above b's max", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("80", "", ""), hi, &issues)
			Expect(out).To(BeNil())
			Expect(issueStrings(issues.NotCompliant)).To(HaveLen(1))
		})

		It("omits a range whose default is below b's min", func() {
			out := policy.IntersectQuantityRange("cpu", qrange("", "1", ""), qrange("2", "", ""), &issues)
			Expect(out).To(BeNil())
			Expect(issueStrings(issues.NotCompliant)).To(HaveLen(1))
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
			Expect(issueStrings(issues.ExceedsLimits)).To(HaveLen(1))
		})

		It("omits a range whose default is above b's max", func() {
			out := policy.IntersectIntRange("hardware.version",
				&vmopv1.IntRange{Default: ptr.To[int32](22)}, hi, &issues)
			Expect(out).To(BeNil())
			Expect(issueStrings(issues.NotCompliant)).To(HaveLen(1))
		})
	})

	Context("IntersectCPUFrequencyRange", func() {
		It("compares values in MHz and keeps the original units", func() {
			out := policy.IntersectCPUFrequencyRange("f",
				&vmopv1.CPUFrequencyRange{Default: mhz("1GHz"), Max: mhz("40GHz")},
				&vmopv1.CPUFrequencyRange{Max: mhz("19200MHz")}, &issues)
			Expect(*out.Default).To(Equal(vmopv1.CPUFrequency("1GHz")))
			Expect(*out.Max).To(Equal(vmopv1.CPUFrequency("19200MHz")))
			Expect(issueStrings(issues.ExceedsLimits)).To(HaveLen(1))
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
			Expect(issueStrings(issues.ExceedsLimits)).To(HaveLen(1))
		})

		It("omits a policy whose default value b does not permit", func() {
			out := policy.IntersectInt32List("p", &vmopv1.Int32ListPolicy{Default: &[]int32{3}}, zero2, &issues)
			Expect(out).To(BeNil())
			Expect(issueStrings(issues.NotCompliant)).To(HaveLen(1))
		})

		DescribeTable("omits a policy that needs more values than there are", func(a vmopv1.Int32ListPolicy) {
			a.Count = &vmopv1.CountRange{Min: ptr.To[int32](4)}
			Expect(policy.IntersectInt32List("p", &a, zero2, &issues)).To(BeNil())
			Expect(issueStrings(issues.NotCompliant)).To(Equal([]string{"p: requires at least 4 values, but only 3 are available"}))
			Expect(issueStrings(issues.ExceedsLimits)).To(BeEmpty())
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
			Expect(issueStrings(issues.NotCompliant)).To(HaveLen(1))
		})

		It("does not intersect two patterns", func() {
			out := policy.IntersectVGPUs("v", &vmopv1.VGPUDeviceListPolicy{},
				&vmopv1.VGPUDeviceListPolicy{Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpu("grid_*")}}, &issues)
			Expect(out).To(BeNil())
			Expect(issueStrings(issues.NotCompliant)).To(ConsistOf(ContainSubstring("not supported")))
		})

		It("omits the policy when b denies a default profile and has no allowed list", func() {
			out := policy.IntersectVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "grid_a100-4c"}},
			}, &vmopv1.VGPUDeviceListPolicy{
				Denied: []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To("grid_a100-*")}},
			}, &issues)
			Expect(out).To(BeNil())
			Expect(issueStrings(issues.NotCompliant)).To(HaveLen(1))
		})

		It("omits the policy when an entry with a min matches no profile of b", func() {
			out := policy.IntersectVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{{
					VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid_l40-*")},
					Count:             &vmopv1.CountRange{Min: ptr.To[int32](1)},
				}},
			}, zone, &issues)
			Expect(out).To(BeNil())
			Expect(issueStrings(issues.NotCompliant)).To(ConsistOf(`v: entry "grid_l40-*" requires at least 1 devices, but no profile is available`))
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
			Expect(issueStrings(issues.NotCompliant)).To(HaveLen(1))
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
					Expect(issueStrings(issues.NotCompliant)).To(Equal(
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
			Expect(issueStrings(issues.NotCompliant)).To(ConsistOf("v: requires at least 1 devices, but no profile is available"))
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
			Expect(issueStrings(issues.NotCompliant)).To(HaveLen(1))
		})

		It("omits the policy when b denies a default device and has no allowed list", func() {
			out := policy.IntersectDirectPathIODevices("d", &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Default: []vmopv1.DynamicDirectPathIODevice{{Name: "d0", VendorID: 1, DeviceID: 2}},
			}, &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Denied: []vmopv1.DynamicDirectPathIODeviceMatcher{{VendorID: ptr.To[int64](1)}},
			}, &issues)
			Expect(out).To(BeNil())
			Expect(issueStrings(issues.NotCompliant)).To(HaveLen(1))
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
			Expect(issueStrings(issues.NotCompliant)).To(HaveLen(1))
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

	Context("cpuAdvanced", func() {
		// irange returns {1, def, hi}.
		irange := func(def, hi int32) *vmopv1.IntRange {
			return &vmopv1.IntRange{Min: ptr.To[int32](1), Default: ptr.To(def), Max: ptr.To(hi)}
		}

		BeforeEach(func() {
			a.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
					CoresPerSocket: irange(2, 8),
					VNUMANodeCount: irange(1, 2),
				},
				HotAddEnabled: &vmopv1.BoolPolicy{Default: ptr.To(true)},
			}
		})

		It("narrows the topology and keeps a's other policies", func() {
			b.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
					CoresPerSocket: &vmopv1.IntRange{Max: ptr.To[int32](4)},
				},
			}
			out, issues := policy.Intersect(&a, &b)
			Expect(out.CPUAdvanced.Topology.CoresPerSocket).To(Equal(irange(2, 4)))
			Expect(out.CPUAdvanced.Topology.VNUMANodeCount).To(Equal(irange(1, 2)))
			Expect(out.CPUAdvanced.HotAddEnabled).To(Equal(a.CPUAdvanced.HotAddEnabled))
			Expect(issueStrings(issues.NotCompliant)).To(BeEmpty())
			Expect(issueStrings(issues.ExceedsLimits)).To(ConsistOf("cpuAdvanced.topology.coresPerSocket: max 8 narrowed to 4"))
		})

		It("reports a boolean both sides list", func() {
			b.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				HotAddEnabled: &vmopv1.BoolPolicy{Default: ptr.To(false)},
			}
			out, issues := policy.Intersect(&a, &b)
			Expect(out.CPUAdvanced.HotAddEnabled).To(BeNil())
			Expect(out.CPUAdvanced.Topology).To(Equal(a.CPUAdvanced.Topology))
			Expect(issueStrings(issues.NotCompliant)).To(ConsistOf("cpuAdvanced.hotAddEnabled: cannot be intersected yet"))
		})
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
		Expect(issueStrings(issues.NotCompliant)).To(ConsistOf("cpu: is not allowed"))
	})

	It("reports a field with no intersect rule when both list it", func() {
		a.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To("gold")}
		b.ReservedProfileName = &vmopv1.EnumPolicy{}
		out, issues := policy.Intersect(&a, &b)
		Expect(out.ReservedProfileName).To(BeNil())
		Expect(issueStrings(issues.NotCompliant)).To(ConsistOf(ContainSubstring("reservedProfileName")))
	})

	It("does not change a", func() {
		a.CPU = irange("1", "2", "128")
		b.CPU = irange("", "", "64")
		_, _ = policy.Intersect(&a, &b)
		Expect(a.CPU).To(Equal(irange("1", "2", "128")))
	})
})

var _ = Describe("Check", Label(testlabels.API), func() {
	var (
		p      *vmopv1.VirtualMachineClassSpec
		bounds []*vmopv1.VirtualMachineClassSpec
		vm     *vmopv1.VirtualMachine
		oldVM  *vmopv1.VirtualMachine
	)

	BeforeEach(func() {
		bounds = nil
		p = &vmopv1.VirtualMachineClassSpec{
			UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow,
		}
		vm = &vmopv1.VirtualMachine{}
		vm.Spec.ClassName = "small"
		oldVM = vm.DeepCopy()
	})

	check := func() ([]string, bool) {
		issues, modified := policy.Check(p, bounds, vm, oldVM)
		Expect(issueStrings(issues.ExceedsLimits)).To(BeEmpty())
		return issueStrings(issues.NotCompliant), modified
	}

	When("nothing changes", func() {
		It("is not modified and reports existing issues", func() {
			p.CPU = irange("1", "2", "4")
			vm.Spec.CPU = ptr.To[int32](8)
			oldVM = vm.DeepCopy()
			issues, modified := check()
			Expect(modified).To(BeFalse())
			Expect(issues).To(ConsistOf("spec.cpu: 8 is above the maximum 4"))
		})
	})

	When("the VM is created", func() {
		It("is modified", func() {
			_, modified := policy.Check(p, nil, vm, nil)
			Expect(modified).To(BeTrue())
		})
	})

	When("the class changes", func() {
		It("is modified", func() {
			vm.Spec.ClassName = "large"
			_, modified := check()
			Expect(modified).To(BeTrue())
		})
	})

	When("a field without a class counterpart changes", func() {
		It("is not modified", func() {
			vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
			_, modified := check()
			Expect(modified).To(BeFalse())
		})
	})

	When("a governed field changes", func() {
		It("is modified and reports every field", func() {
			p.CPU = irange("1", "2", "4")
			p.Memory = qrange("1Gi", "2Gi", "4Gi")
			vm.Spec.Memory = qty("8Gi")
			oldVM = vm.DeepCopy()
			vm.Spec.CPU = ptr.To[int32](2)
			issues, modified := check()
			Expect(modified).To(BeTrue())
			Expect(issues).To(ConsistOf("spec.memory: 8Gi is above the maximum 4Gi"))
		})
	})

	When("the class is missing", func() {
		It("reports the class and computes modified", func() {
			vm.Spec.CPU = ptr.To[int32](2)
			issues, modified := policy.Check(nil, nil, vm, oldVM)
			Expect(modified).To(BeTrue())
			Expect(issueStrings(issues.NotCompliant)).To(ConsistOf(`spec.className: class "small" is not found`))
		})
		It("reports a VM without a class", func() {
			vm.Spec.ClassName = ""
			oldVM.Spec.ClassName = ""
			issues, modified := policy.Check(nil, nil, vm, oldVM)
			Expect(modified).To(BeFalse())
			Expect(issueStrings(issues.NotCompliant)).To(ConsistOf("spec.className: the VM has no class"))
		})
	})

	Context("bounds", func() {
		var zone *vmopv1.VirtualMachineClassSpec

		BeforeEach(func() {
			zone = &vmopv1.VirtualMachineClassSpec{
				UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow,
				CPU:                 irange("", "", "64"),
			}
			zone.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpu("nvidia-a100-40c"), vgpu("nvidia-a100-80c")},
			}
			zone.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{device(1, 2), device(1, 3)},
			}
			bounds = []*vmopv1.VirtualMachineClassSpec{zone}
		})

		When("the class range has no default", func() {
			It("applies the zone max to a listed {}", func() {
				p.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
				p.CPU = &vmopv1.IntRange{}
				vm.Spec.CPU = ptr.To[int32](100)
				issues, _ := check()
				Expect(issues).To(ConsistOf("spec.cpu: 100 is above the maximum 64"))
			})
			It("applies the zone max to an unlisted field under Allow", func() {
				vm.Spec.CPU = ptr.To[int32](100)
				issues, _ := check()
				Expect(issues).To(ConsistOf("spec.cpu: 100 is above the maximum 64"))
			})
			It("applies the smallest max of every bound", func() {
				bounds = append(bounds, &vmopv1.VirtualMachineClassSpec{
					UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow,
					CPU:                 irange("", "", "32"),
				})
				vm.Spec.CPU = ptr.To[int32](40)
				issues, _ := check()
				Expect(issues).To(ConsistOf("spec.cpu: 40 is above the maximum 32"))
			})
		})

		When("a bound fixes a boolean", func() {
			BeforeEach(func() {
				bounds = append(bounds, &vmopv1.VirtualMachineClassSpec{
					UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow,
					CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
						NestedHardwareVirtualizationEnabled: vmopv1.FixedClassBool(false),
					},
				})
				p.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
					NestedHardwareVirtualizationEnabled: &vmopv1.BoolPolicy{AllowOverride: ptr.To(true)},
				}
				vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
					NestedHardwareVirtualizationEnabled: ptr.To(true),
				}
			})
			It("rejects the other value even when the class permits it", func() {
				issues, _ := check()
				Expect(issues).To(ConsistOf(
					"spec.cpuAdvanced.nestedHardwareVirtualizationEnabled: true is not allowed, only false is permitted"))
			})
			It("accepts the bound's value", func() {
				vm.Spec.CPUAdvanced.NestedHardwareVirtualizationEnabled = ptr.To(false)
				issues, _ := check()
				Expect(issues).To(BeEmpty())
			})
			It("applies to an unlisted boolean under Allow", func() {
				p.CPUAdvanced = nil
				issues, _ := check()
				Expect(issues).To(HaveLen(1))
			})
		})

		When("the class does not fit the zone", func() {
			BeforeEach(func() {
				zone.CPU = irange("", "", "4")
				p.CPU = irange("1", "8", "16")
			})
			It("still checks the field against the class and the zone", func() {
				vm.Spec.CPU = ptr.To[int32](100)
				issues, _ := check()
				Expect(issues).To(ConsistOf("spec.cpu: 100 is above the maximum 4"))
			})
			It("accepts a value within both under Deny", func() {
				p.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
				vm.Spec.CPU = ptr.To[int32](2)
				issues, _ := check()
				Expect(issues).To(BeEmpty())
			})
		})

		Context("devices", func() {
			gpus := func(names ...string) {
				vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
				for i, n := range names {
					vm.Spec.Hardware.VGPUs = append(vm.Spec.Hardware.VGPUs,
						vmopv1.VirtualMachineVGPUDevice{Name: fmt.Sprintf("gpu%d", i), ProfileName: n})
				}
			}

			BeforeEach(func() {
				p.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
					Allowed: &[]vmopv1.VGPUDeviceAllowed{{
						VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("nvidia-a100-*")},
						Count:             &vmopv1.CountRange{Max: ptr.To[int32](1)},
					}},
				}
			})

			It("shares a pattern entry's count across the zone profiles it matches", func() {
				gpus("nvidia-a100-40c", "nvidia-a100-80c")
				issues, _ := check()
				Expect(issues).To(ConsistOf(`spec.hardware.vGPUs: 2 items match "nvidia-a100-*", above the maximum 1`))
			})
			It("rejects a profile the class allows but the zone does not have", func() {
				gpus("nvidia-a100-20c")
				issues, _ := check()
				Expect(issues).To(ConsistOf(`spec.hardware.vGPUs[0]: profile "nvidia-a100-20c" is not available in the zone`))
			})
			It("rejects a profile the zone does not have under Allow when the class does not list vGPUs", func() {
				p.Hardware.VGPUs = nil
				gpus("nvidia-a100-20c")
				issues, _ := check()
				Expect(issues).To(ConsistOf(`spec.hardware.vGPUs[0]: profile "nvidia-a100-20c" is not available in the zone`))
			})
			It("rejects a DirectPath I/O device the zone does not have", func() {
				vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
					DynamicDirectPathIODevices: []vmopv1.VirtualMachineDynamicDirectPathIODevice{
						{Name: "d0", VendorID: ptr.To[int64](1), DeviceID: ptr.To[int64](9)},
					},
				}
				issues, _ := check()
				Expect(issues).To(ConsistOf("spec.hardware.dynamicDirectPathIODevices[0]: vendor 1, device 9 is not available in the zone"))
			})
		})
	})

	Context("unlistedFieldPolicy", func() {
		BeforeEach(func() {
			vm.Spec.CPU = ptr.To[int32](64)
		})
		It("allows any value of an unlisted field under Allow", func() {
			issues, _ := check()
			Expect(issues).To(BeEmpty())
		})
		It("rejects a value of an unlisted field under Deny", func() {
			p.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
			issues, _ := check()
			Expect(issues).To(ConsistOf("spec.cpu: is not allowed by the class"))
		})
		It("allows an unset unlisted field under Deny", func() {
			p.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
			vm.Spec.CPU = nil
			issues, _ := check()
			Expect(issues).To(BeEmpty())
		})

		Context("network interfaces", func() {
			nics := func(names ...string) {
				vm.Spec.CPU = nil
				vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
				for _, n := range names {
					vm.Spec.Network.Interfaces = append(vm.Spec.Network.Interfaces,
						vmopv1.VirtualMachineNetworkInterfaceSpec{Name: n})
				}
			}

			When("the class does not list them under Deny", func() {
				BeforeEach(func() {
					p.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
				})
				It("allows no interfaces", func() {
					nics()
					issues, _ := check()
					Expect(issues).To(BeEmpty())
				})
				It("allows the one default interface", func() {
					nics("eth0")
					issues, _ := check()
					Expect(issues).To(BeEmpty())
				})
				It("allows one interface the VM sets", func() {
					nics("eth1")
					issues, _ := check()
					Expect(issues).To(BeEmpty())
				})
				It("rejects more than one interface", func() {
					nics("eth0", "eth1")
					issues, _ := check()
					Expect(issues).To(ConsistOf("spec.network.interfaces: has 2 items, above the maximum 1"))
				})
			})

			When("the class lists them with no count under Deny", func() {
				It("allows any number", func() {
					p.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
					p.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{}
					nics("eth0", "eth1", "eth2", "eth3", "eth4")
					issues, _ := check()
					Expect(issues).To(BeEmpty())
				})
			})

			When("the class does not list them under Allow", func() {
				It("allows any number", func() {
					nics("eth0", "eth1", "eth2", "eth3", "eth4")
					issues, _ := check()
					Expect(issues).To(BeEmpty())
				})
			})
		})
	})

	Context("ranges", func() {
		It("checks the quantity bounds", func() {
			p.Memory = qrange("2Gi", "2Gi", "4Gi")
			vm.Spec.Memory = qty("1Gi")
			issues, _ := check()
			Expect(issues).To(ConsistOf("spec.memory: 1Gi is below the minimum 2Gi"))
		})
		It("ignores the default", func() {
			p.CPU = irange("1", "2", "4")
			vm.Spec.CPU = ptr.To[int32](3)
			issues, _ := check()
			Expect(issues).To(BeEmpty())
		})
		It("checks the CPU frequency in MHz", func() {
			p.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{
				Min: mhz("500MHz"), Default: mhz("1GHz"), Max: mhz("2GHz"),
			}
			p.Resources.Limits.Memory = qrange("", "1Gi", "2Gi")
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Requests: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: mhz("3GHz")},
				Limits:   &vmopv1.VirtualMachineResourceQuantity{Memory: qty("3Gi")},
			}
			issues, _ := check()
			Expect(issues).To(ConsistOf(
				"spec.resources.requests.cpuFrequency: 3GHz is above the maximum 2GHz",
				"spec.resources.limits.memory: 3Gi is above the maximum 2Gi"))
		})
		It("reports a CPU frequency that is not valid", func() {
			p.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{Max: mhz("2GHz")}
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Requests: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: mhz("fast")},
			}
			issues, _ := check()
			Expect(issues).To(ConsistOf(
				"spec.resources.requests.cpuFrequency: fast is not a valid CPU frequency"))
		})
		It("reports a class CPU frequency bound that is not valid", func() {
			p.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{Min: mhz("1GHz"), Max: mhz("2 GHz")}
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Requests: &vmopv1.VirtualMachineResourceQuantity{CPUFrequency: mhz("1GHz")},
			}
			issues, _ := check()
			Expect(issues).To(ConsistOf(
				`spec.resources.requests.cpuFrequency: 1GHz cannot be compared: the class's maximum "2 GHz" is not a valid CPU frequency`))
		})
		It("checks the CPU topology", func() {
			p.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
					CoresPerSocket: &vmopv1.IntRange{Min: ptr.To[int32](1), Default: ptr.To[int32](1), Max: ptr.To[int32](2)},
				},
			}
			vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
				Topology: &vmopv1.VirtualMachineCPUTopologySpec{CoresPerSocket: ptr.To[int32](4)},
			}
			issues, _ := check()
			Expect(issues).To(ConsistOf("spec.cpuAdvanced.topology.coresPerSocket: 4 is above the maximum 2"))
		})
	})

	Context("hardware version", func() {
		BeforeEach(func() {
			p.Hardware.Version = &vmopv1.IntRange{
				Min: ptr.To[int32](19), Default: ptr.To[int32](20), Max: ptr.To[int32](21),
			}
		})
		DescribeTable("spec.minHardwareVersion",
			func(v int32, want []string) {
				vm.Spec.MinHardwareVersion = v
				issues, _ := check()
				Expect(issues).To(ConsistOf(want))
			},
			Entry("unset", int32(0), []string{}),
			Entry("below the min", int32(17), []string{"spec.minHardwareVersion: 17 is below the minimum 19"}),
			Entry("within", int32(20), []string{}),
			Entry("above the max", int32(22), []string{"spec.minHardwareVersion: 22 is above the maximum 21"}),
		)
		It("checks the observed version and does not count it as a change", func() {
			vm.Status.HardwareVersion = 22
			issues, modified := check()
			Expect(modified).To(BeFalse())
			Expect(issues).To(ConsistOf("status.hardwareVersion: 22 is above the maximum 21"))
		})
		It("does not check the observed version of an unlisted field", func() {
			p.Hardware.Version = nil
			p.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
			vm.Status.HardwareVersion = 22
			issues, _ := check()
			Expect(issues).To(BeEmpty())
		})
	})

	Context("booleans", func() {
		BeforeEach(func() {
			p.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
				HotAddEnabled: &vmopv1.BoolPolicy{Default: ptr.To(false), AllowOverride: ptr.To(false)},
			}
			p.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				VMXSwapEnabled: &vmopv1.BoolPolicy{Default: ptr.To(false)},
			}
		})
		It("rejects a value other than a fixed default", func() {
			vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{HotAddEnabled: ptr.To(true)}
			issues, _ := check()
			Expect(issues).To(ConsistOf("spec.memoryAdvanced.hotAddEnabled: true is not allowed, only false is permitted"))
		})
		It("allows the fixed default", func() {
			vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{HotAddEnabled: ptr.To(false)}
			issues, _ := check()
			Expect(issues).To(BeEmpty())
		})
		It("allows any value when the default can be overridden", func() {
			vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{VMXSwapEnabled: ptr.To(true)}
			issues, _ := check()
			Expect(issues).To(BeEmpty())
		})
	})

	Context("enums", func() {
		BeforeEach(func() {
			p.ReservedProfileName = &vmopv1.EnumPolicy{
				Default: ptr.To("gold"), Allowed: &[]string{"gold", "silver"}, Required: ptr.To(true),
			}
			p.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				LatencySensitivity: &vmopv1.EnumPolicy{Default: ptr.To("Normal"), Allowed: &[]string{"Normal"}},
			}
		})
		It("rejects a value that is not allowed", func() {
			vm.Spec.ReservedProfileName = ptr.To("gold")
			vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
				LatencySensitivity: ptr.To(vmopv1.VirtualMachineLatencySensitivityHigh),
			}
			issues, _ := check()
			Expect(issues).To(ConsistOf("spec.cpuAdvanced.latencySensitivity: High is not allowed"))
		})
		It("rejects an unset required value", func() {
			issues, _ := check()
			Expect(issues).To(ConsistOf("spec.reservedProfileName: is required"))
		})
		It("accepts an empty profile name that the class does not list, and rejects a name", func() {
			p.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
			p.ReservedProfileName = nil
			vm.Spec.ReservedProfileName = ptr.To("")
			issues, _ := check()
			Expect(issues).To(BeEmpty())

			vm.Spec.ReservedProfileName = ptr.To("gold")
			issues, _ = check()
			Expect(issues).To(ConsistOf("spec.reservedProfileName: is not allowed by the class"))
		})
		It("rejects an empty required value without a leading space", func() {
			vm.Spec.ReservedProfileName = ptr.To("")
			issues, _ := check()
			Expect(issues).To(ConsistOf("spec.reservedProfileName: is required"))
		})
	})

	Context("lists", func() {
		Context("an empty VM list", func() {
			BeforeEach(func() {
				p.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{Count: &vmopv1.CountRange{Min: ptr.To[int32](1)}}
			})
			It("is checked against count.min when the class has no default", func() {
				issues, _ := check()
				Expect(issues).To(ConsistOf("spec.hardware.vGPUs: has 0 items, below the minimum 1"))
			})
			It("is not checked when the class has a default, which the VM gets", func() {
				p.Hardware.VGPUs.Default = []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "p"}}
				issues, _ := check()
				Expect(issues).To(BeEmpty())
			})
			It("is checked for every list type", func() {
				p.Hardware.VGPUs = nil
				one := &vmopv1.CountRange{Min: ptr.To[int32](1)}
				p.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{Count: one}
				p.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{Count: one}
				p.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
					PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Count: one},
					ExtraConfig:       &vmopv1.ExtraConfigListPolicy{Count: one},
				}
				issues, _ := check()
				Expect(issues).To(ConsistOf(
					"spec.hardware.dynamicDirectPathIODevices: has 0 items, below the minimum 1",
					"spec.network.interfaces: has 0 items, below the minimum 1",
					"spec.advanced.pnumaNodeAffinity: has 0 items, below the minimum 1",
					"spec.advanced.extraConfig: has 0 items, below the minimum 1",
				))
			})
		})

		Context("a VM that had items and now has none", func() {
			two := &vmopv1.CountRange{Min: ptr.To[int32](2), Max: ptr.To[int32](2)}

			// withDefaults gives each list a default and a minimum, as a
			// converted class does.
			withDefaults := func() {
				p.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
					Count:   two,
					Default: []vmopv1.VGPUDevice{{Name: "a", ProfileName: "p"}, {Name: "b", ProfileName: "p"}},
				}
				p.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
					Count:   two,
					Default: []vmopv1.DynamicDirectPathIODevice{{Name: "a", VendorID: 1, DeviceID: 2}, {Name: "b", VendorID: 1, DeviceID: 2}},
				}
				p.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
					Count:   two,
					Default: []vmopv1.VirtualMachineNetworkInterfaceTemplate{{}, {}},
				}
				p.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
					PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Count: two, Default: &[]int32{0, 1}},
					ExtraConfig: &vmopv1.ExtraConfigListPolicy{
						Count:   two,
						Default: []vmopv1common.KeyValuePair{{Key: "a", Value: "1"}, {Key: "b", Value: "1"}},
					},
				}
			}
			// hadItems gives oldVM two items in each list.
			hadItems := func() {
				oldVM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
					VGPUs: []vmopv1.VirtualMachineVGPUDevice{{Name: "a"}, {Name: "b"}},
					DynamicDirectPathIODevices: []vmopv1.VirtualMachineDynamicDirectPathIODevice{
						{Name: "a", VendorID: ptr.To[int64](1), DeviceID: ptr.To[int64](2)},
						{Name: "b", VendorID: ptr.To[int64](1), DeviceID: ptr.To[int64](2)},
					},
				}
				oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
					Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{{Name: "a"}, {Name: "b"}},
				}
				oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					PNUMANodeAffinity: []int32{0, 1},
					ExtraConfig:       []vmopv1common.KeyValuePair{{Key: "a", Value: "1"}, {Key: "b", Value: "1"}},
				}
			}

			It("is checked against count.min for every list type", func() {
				withDefaults()
				hadItems()
				issues, _ := check()
				Expect(issues).To(ConsistOf(
					"spec.hardware.vGPUs: has 0 items, below the minimum 2",
					"spec.hardware.dynamicDirectPathIODevices: has 0 items, below the minimum 2",
					"spec.network.interfaces: has 0 items, below the minimum 2",
					"spec.advanced.pnumaNodeAffinity: has 0 items, below the minimum 2",
					"spec.advanced.extraConfig: has 0 items, below the minimum 2",
				))
			})
			It("is checked against the count of an entry", func() {
				withDefaults()
				p.Hardware.VGPUs.Allowed = &[]vmopv1.VGPUDeviceAllowed{{
					VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("p")},
					Count:             &vmopv1.CountRange{Min: ptr.To[int32](2)},
				}}
				hadItems()
				issues, _ := check()
				Expect(issues).To(ContainElement(ContainSubstring("0 items match \"p\", below the minimum 2")))
			})
			It("is not checked when the VM and its old self both have none", func() {
				withDefaults()
				issues, _ := check()
				Expect(issues).To(BeEmpty())
			})
			It("is not checked on create", func() {
				withDefaults()
				oldVM = nil
				issues, _ := check()
				Expect(issues).To(BeEmpty())
			})
		})

		Context("a VM that asks for no default NIC", func() {
			BeforeEach(func() {
				p.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
					Count: &vmopv1.CountRange{Min: ptr.To[int32](1)},
				}
			})
			disable := func() {
				vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{Disabled: true}
			}
			annotate := func() {
				vm.Annotations = map[string]string{vmopv1a1.NoDefaultNicAnnotation: "true"}
			}
			for name, ask := range map[string]func(){"network.disabled": disable, "the no-default-nic annotation": annotate} {
				It("is rejected with "+name+" and a class default", func() {
					p.Network.Interfaces.Default = []vmopv1.VirtualMachineNetworkInterfaceTemplate{{}}
					ask()
					issues, _ := check()
					Expect(issues).To(ConsistOf("spec.network.interfaces: has 0 items, below the minimum 1"))
				})
				It("is rejected with "+name+" and no class default", func() {
					ask()
					issues, _ := check()
					Expect(issues).To(ConsistOf("spec.network.interfaces: has 0 items, below the minimum 1"))
				})
			}
			It("is not rejected when a default NIC will be added", func() {
				p.Network.Interfaces.Default = []vmopv1.VirtualMachineNetworkInterfaceTemplate{{}}
				issues, _ := check()
				Expect(issues).To(BeEmpty())
			})
		})
		It("checks the network interface count", func() {
			p.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
				Count: &vmopv1.CountRange{Max: ptr.To[int32](1)},
			}
			vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
				Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{{Name: "eth0"}, {Name: "eth1"}},
			}
			issues, _ := check()
			Expect(issues).To(ConsistOf("spec.network.interfaces: has 2 items, above the maximum 1"))
		})
		It("checks the pNUMA node affinity", func() {
			p.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1}, Denied: []int32{1}},
			}
			vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{PNUMANodeAffinity: []int32{0, 1, 2}}
			issues, _ := check()
			Expect(issues).To(ConsistOf(
				"spec.advanced.pnumaNodeAffinity[1]: 1 is denied",
				"spec.advanced.pnumaNodeAffinity[2]: 2 is not allowed"))
		})
		It("checks vGPU profiles and counts", func() {
			a := vgpu("grid-*")
			a.Count = &vmopv1.CountRange{Max: ptr.To[int32](1)}
			p.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{a},
				Denied:  []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To("grid-bad")}},
			}
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				VGPUs: []vmopv1.VirtualMachineVGPUDevice{
					{Name: "a", ProfileName: "grid-1"},
					{Name: "b", ProfileName: "grid-2"},
					{Name: "c", ProfileName: "grid-bad"},
					{Name: "d", ProfileName: "other"},
				},
			}
			issues, _ := check()
			Expect(issues).To(ConsistOf(
				`spec.hardware.vGPUs[2]: profile "grid-bad" is denied`,
				`spec.hardware.vGPUs[3]: profile "other" is not allowed`,
				`spec.hardware.vGPUs: 2 items match "grid-*", above the maximum 1`))
		})
		It("treats an empty device list as omitted when the class has a default", func() {
			entry := vmopv1.VGPUDeviceAllowed{
				VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid-*")},
				Count:             &vmopv1.CountRange{Min: ptr.To[int32](1)},
			}
			p.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "a", ProfileName: "grid-1"}},
				Allowed: &[]vmopv1.VGPUDeviceAllowed{entry},
			}
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{VGPUs: []vmopv1.VirtualMachineVGPUDevice{}}
			issues, _ := check()
			Expect(issues).To(BeEmpty())

			p.Hardware.VGPUs.Default = nil
			issues, _ = check()
			Expect(issues).To(ContainElement(ContainSubstring("0 items match")))
		})
		It("checks Dynamic DirectPath I/O devices", func() {
			p.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Count:   &vmopv1.CountRange{Max: ptr.To[int32](1)},
				Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{device(1, 2)},
			}
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				DynamicDirectPathIODevices: []vmopv1.VirtualMachineDynamicDirectPathIODevice{
					{Name: "a", VendorID: ptr.To[int64](1), DeviceID: ptr.To[int64](2)},
					{Name: "b", VendorID: ptr.To[int64](1), DeviceID: ptr.To[int64](3)},
				},
			}
			issues, _ := check()
			Expect(issues).To(ConsistOf(
				"spec.hardware.dynamicDirectPathIODevices: has 2 items, above the maximum 1",
				"spec.hardware.dynamicDirectPathIODevices[1]: vendor 1, device 3 is not allowed"))
		})
		It("does not allow a NIC when the class lists the NICs with a maximum of 0", func() {
			p.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
			p.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
				Count: &vmopv1.CountRange{Max: ptr.To[int32](0)},
			}
			vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
				Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{{Name: "eth0"}},
			}
			issues, _ := check()
			Expect(issues).To(ConsistOf(
				"spec.network.interfaces: has 1 items, above the maximum 0"))

			p.Network.Interfaces = nil
			issues, _ = check()
			Expect(issues).To(BeEmpty())
		})
		It("fails closed on a DirectPath I/O device without both IDs", func() {
			p.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{}
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				DynamicDirectPathIODevices: []vmopv1.VirtualMachineDynamicDirectPathIODevice{
					{Name: "a", VendorID: ptr.To[int64](1)},
					{Name: "b", DeviceID: ptr.To[int64](2)},
					{Name: "c"},
				},
			}
			issues, _ := check()
			Expect(issues).To(ConsistOf(
				"spec.hardware.dynamicDirectPathIODevices[0]: needs a vendorID and a deviceID to be checked against the class",
				"spec.hardware.dynamicDirectPathIODevices[1]: needs a vendorID and a deviceID to be checked against the class",
				"spec.hardware.dynamicDirectPathIODevices[2]: needs a vendorID and a deviceID to be checked against the class"))
		})
		It("checks an empty extraConfig value against allowed and denied", func() {
			p.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				ExtraConfig: &vmopv1.ExtraConfigListPolicy{
					Allowed: &[]vmopv1.ExtraConfigAllowed{{
						ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: ptr.To("k*")},
						Value:              &vmopv1.StringPolicy{Allowed: &[]string{"a"}},
					}},
				},
			}
			vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
				ExtraConfig: []vmopv1common.KeyValuePair{{Key: "k1", Value: ""}},
			}
			issues, _ := check()
			Expect(issues).To(ConsistOf(`spec.advanced.extraConfig[k1]: value "" is not allowed`))

			p.Advanced.ExtraConfig.Allowed = &[]vmopv1.ExtraConfigAllowed{{
				ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: ptr.To("k*")},
				Value:              &vmopv1.StringPolicy{Allowed: &[]string{"", "a"}},
			}}
			issues, _ = check()
			Expect(issues).To(BeEmpty())

			(*p.Advanced.ExtraConfig.Allowed)[0].Value.Denied = []string{""}
			issues, _ = check()
			Expect(issues).To(ConsistOf(`spec.advanced.extraConfig[k1]: value "" is denied`))
		})
		It("checks extraConfig keys and values", func() {
			p.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				ExtraConfig: &vmopv1.ExtraConfigListPolicy{
					Allowed: &[]vmopv1.ExtraConfigAllowed{{
						ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: ptr.To("guestinfo.*")},
						Value:              &vmopv1.StringPolicy{Denied: []string{"bad"}},
					}},
					Denied: []vmopv1.ExtraConfigMatcher{{Key: ptr.To("guestinfo.secret")}},
				},
			}
			vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
				ExtraConfig: []vmopv1common.KeyValuePair{
					{Key: "guestinfo.a", Value: "ok"},
					{Key: "guestinfo.b", Value: "bad"},
					{Key: "guestinfo.secret", Value: "x"},
					{Key: "other", Value: "x"},
				},
			}
			issues, _ := check()
			Expect(issues).To(ConsistOf(
				`spec.advanced.extraConfig[guestinfo.b]: value "bad" is denied`,
				`spec.advanced.extraConfig[guestinfo.secret]: is denied`,
				`spec.advanced.extraConfig[other]: is not allowed`))
		})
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
		Expect(issueStrings(issues.NotCompliant)).To(ConsistOf("f: default true is not supported"))
	})

	It("narrows an overridable a to b's value", func() {
		a := &vmopv1.BoolPolicy{Default: ptr.To(false), AllowOverride: ptr.To(true)}
		Expect(policy.IntersectBool("f", a, vmopv1.FixedClassBool(false), &issues)).To(Equal(vmopv1.FixedClassBool(false)))
		Expect(issueStrings(issues.ExceedsLimits)).To(ConsistOf("f: narrowed to false only"))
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
		Expect(issueStrings(issues.NotCompliant)).To(BeEmpty())
		Expect(issueStrings(issues.ExceedsLimits)).To(ConsistOf(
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
		Expect(issueStrings(issues.NotCompliant)).To(ConsistOf(
			"cpu: default 512 is above the maximum 256 at hardware version 20",
			"cpuAdvanced.topology.coresPerSocket: default 64 is above the maximum 32 at hardware version 20",
			"cpuAdvanced.nestedHardwareVirtualizationEnabled: default true is not allowed, only false is permitted at hardware version 20"))
		Expect(issueStrings(issues.ExceedsLimits)).To(BeEmpty())
		Expect(a.CPU).To(Equal(irange("1", "512", "1024")))
	})

	It("keeps the path of an extraConfig key that contains a colon and a space", func() {
		a.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
			ExtraConfig: &vmopv1.ExtraConfigListPolicy{
				Default: []vmopv1common.KeyValuePair{{Key: "a: b", Value: "x"}},
			},
		}
		b.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
			ExtraConfig: &vmopv1.ExtraConfigListPolicy{
				Denied: []vmopv1.ExtraConfigMatcher{{Key: ptr.To("a*")}},
			},
		}
		issues := policy.CheckDefaults(&a, &b, "")
		Expect(issues.NotCompliant).To(Equal([]policy.Issue{
			{Path: "advanced.extraConfig[a: b]", Message: "default is denied"},
		}))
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

// classPolicyLeaves returns the JSON path of every policy field of a class
// spec: a struct with a Default field, such as IntRange or BoolPolicy.
func classPolicyLeaves(t reflect.Type, prefix []string) [][]string {
	var out [][]string
	for i := range t.NumField() {
		f := t.Field(i)
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		ft := f.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if name == "" || ft.Kind() != reflect.Struct {
			continue
		}
		path := append(slices.Clone(prefix), name)
		if _, ok := ft.FieldByName("Default"); ok {
			out = append(out, path)
			continue
		}
		out = append(out, classPolicyLeaves(ft, path)...)
	}
	return out
}

// jsonFields returns the fields of a struct by JSON name, with the fields of
// an inline struct at the level of its parent.
func jsonFields(t reflect.Type) map[string]reflect.StructField {
	out := map[string]reflect.StructField{}
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if strings.Contains(tag, ",inline") {
			for k, v := range jsonFields(f.Type) {
				out[k] = v
			}
			continue
		}
		if name := strings.Split(tag, ",")[0]; name != "" {
			out[name] = f
		}
	}
	return out
}

// valueAt returns the value at the JSON path, and false if there is no such
// field. A list ends the path.
func valueAt(v reflect.Value, path []string) (reflect.Value, bool) {
	for _, name := range path {
		for v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return reflect.Value{}, true
			}
			v = v.Elem()
		}
		f, ok := jsonFields(v.Type())[name]
		if !ok {
			return reflect.Value{}, false
		}
		v = v.FieldByIndex(f.Index)
	}
	return v, true
}

// fillValue sets v to a value that is not zero.
func fillValue(v reflect.Value) {
	switch v.Type() {
	case reflect.TypeOf(resource.Quantity{}):
		v.Set(reflect.ValueOf(resource.MustParse("1Gi")))
		return
	case reflect.TypeOf(metav1.Duration{}):
		v.Set(reflect.ValueOf(metav1.Duration{Duration: time.Second}))
		return
	}
	//nolint:exhaustive // The other kinds do not occur in the class types.
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fillValue(v.Elem())
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fillValue(v.Index(0))
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fillValue(v.Field(i))
			}
		}
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	}
}

// fillDefaults sets the Default field of every policy field of v.
func fillDefaults(v reflect.Value) {
	for i := range v.NumField() {
		f := v.Field(i)
		ft := f.Type()
		isPtr := ft.Kind() == reflect.Pointer
		if isPtr {
			ft = ft.Elem()
		}
		if ft.Kind() != reflect.Struct || !v.Type().Field(i).IsExported() {
			continue
		}
		if isPtr {
			f.Set(reflect.New(ft))
			f = f.Elem()
		}
		if d := f.FieldByName("Default"); d.IsValid() {
			fillValue(d)
			continue
		}
		fillDefaults(f)
	}
}

var _ = Describe("DefaultsOf", Label(testlabels.API), func() {
	// noVMField lists the class policy fields that the VM has no field for.
	noVMField := map[string]string{
		"hardware.instanceStorage":                          "its volumes are created from the default",
		"cpuAdvanced.reservationLockedToMax":                "the VM has no such field yet (vmx-23)",
		"cpuAdvanced.topology.numaFixedAutoAffinityEnabled": "the VM has no such field yet (vmx-23)",
	}

	// vmPath returns the VM path of a class path. They are the same, except
	// that hardware.version is spec.minHardwareVersion.
	vmPath := func(path []string) []string {
		if strings.Join(path, ".") == "hardware.version" {
			return []string{"minHardwareVersion"}
		}
		return path
	}

	leaves := classPolicyLeaves(reflect.TypeOf(vmopv1.VirtualMachineClassSpec{}), nil)

	It("finds the policy fields of the class", func() {
		Expect(len(leaves)).To(BeNumerically(">", 30))
	})

	It("has a VM field at the same path as each class policy field", func() {
		for _, path := range leaves {
			if _, ok := noVMField[strings.Join(path, ".")]; ok {
				continue
			}
			_, ok := valueAt(reflect.ValueOf(vmopv1.VirtualMachineSpec{}), vmPath(path))
			Expect(ok).To(BeTrue(), "spec.%s of the VM, for the class field %s",
				strings.Join(vmPath(path), "."), strings.Join(path, "."))
		}
	})

	It("sets the VM field of each class policy field that has a default", func() {
		var class vmopv1.VirtualMachineClassSpec
		fillDefaults(reflect.ValueOf(&class).Elem())

		vm := policy.DefaultsOf(&class)
		for _, path := range leaves {
			if _, ok := noVMField[strings.Join(path, ".")]; ok {
				continue
			}
			v, ok := valueAt(reflect.ValueOf(vm), vmPath(path))
			Expect(ok).To(BeTrue())
			Expect(v.IsValid() && !v.IsZero()).To(BeTrue(),
				"DefaultsOf did not set spec.%s", strings.Join(vmPath(path), "."))
		}
	})

	It("sets nothing for a class without defaults", func() {
		Expect(policy.DefaultsOf(&vmopv1.VirtualMachineClassSpec{})).To(Equal(vmopv1.VirtualMachineSpec{}))
		Expect(policy.DefaultsOf(nil)).To(Equal(vmopv1.VirtualMachineSpec{}))
	})

	It("names the default NICs in order", func() {
		class := vmopv1.VirtualMachineClassSpec{}
		class.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
			Default: []vmopv1.VirtualMachineNetworkInterfaceTemplate{{}, {Type: "VMXNet3"}},
		}
		vm := policy.DefaultsOf(&class)
		Expect(vm.Network.Interfaces).To(HaveLen(2))
		Expect(vm.Network.Interfaces[0].Name).To(Equal("eth0"))
		Expect(vm.Network.Interfaces[1].Name).To(Equal("eth1"))
		Expect(string(vm.Network.Interfaces[1].Type)).To(Equal("VMXNet3"))
	})
})

// setAt sets the field at the JSON path to a value that is not zero, and
// creates the pointers on the way.
func setAt(v reflect.Value, path []string) {
	for _, name := range path {
		for v.Kind() == reflect.Pointer {
			if v.IsNil() {
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.FieldByIndex(jsonFields(v.Type())[name].Index)
	}
	fillValue(v)
}

var _ = Describe("Check, a class that lists nothing", Label(testlabels.API), func() {
	noVMField := map[string]bool{
		"hardware.instanceStorage":                          true,
		"cpuAdvanced.reservationLockedToMax":                true,
		"cpuAdvanced.topology.numaFixedAutoAffinityEnabled": true,
	}

	It("reports a VM that sets any field that has a class policy", func() {
		var missing []string
		leaves := classPolicyLeaves(reflect.TypeOf(vmopv1.VirtualMachineClassSpec{}), nil)
		for _, path := range leaves {
			name := strings.Join(path, ".")
			if noVMField[name] {
				continue
			}
			vmPath := path
			if name == "hardware.version" {
				vmPath = []string{"minHardwareVersion"}
			}

			var vm vmopv1.VirtualMachine
			setAt(reflect.ValueOf(&vm.Spec).Elem(), vmPath)
			if name == "network.interfaces" {
				// A class that does not list the NICs permits one.
				vm.Spec.Network.Interfaces = append(
					vm.Spec.Network.Interfaces, vm.Spec.Network.Interfaces...)
			}

			class := &vmopv1.VirtualMachineClassSpec{UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyDeny}
			issues, _ := policy.Check(class, nil, &vm, nil)
			prefix := "spec." + strings.Join(vmPath, ".")
			if !slices.ContainsFunc(issueStrings(issues.NotCompliant), func(s string) bool {
				return strings.HasPrefix(s, prefix)
			}) {
				missing = append(missing, name)
			}
		}
		Expect(missing).To(BeEmpty(), "Check has no line for these class fields")
	})

	// A section such as advanced is not a policy. Each field of it is listed
	// on its own, so listing the section does not list its fields.
	It("does not list the fields of a section that the class lists", func() {
		class := &vmopv1.VirtualMachineClassSpec{
			UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyDeny,
			CPU:                 &vmopv1.IntRange{},
			Memory:              &vmopv1.ResourceQuantityRange{},
			Advanced:            &vmopv1.VirtualMachineClassAdvancedPolicy{},
		}
		vm := &vmopv1.VirtualMachine{Spec: vmopv1.VirtualMachineSpec{
			Advanced: &vmopv1.VirtualMachineAdvancedSpec{VMXSwapEnabled: ptr.To(true)},
		}}
		issues, _ := policy.Check(class, nil, vm, nil)
		Expect(issueStrings(issues.NotCompliant)).To(ContainElement(
			"spec.advanced.vmxSwapEnabled: is not allowed by the class"))

		class.Advanced.VMXSwapEnabled = &vmopv1.BoolPolicy{}
		issues, _ = policy.Check(class, nil, vm, nil)
		Expect(issueStrings(issues.NotCompliant)).ToNot(ContainElement(HavePrefix("spec.advanced.vmxSwapEnabled")))
	})
})
