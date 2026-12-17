// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass_test

import (
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	pkgvmclass "github.com/vmware-tanzu/vm-operator/pkg/vmclass"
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

func cond(conds []metav1.Condition, t string) *metav1.Condition {
	return pkgcond.Conditions(conds).Get(t)
}

var _ = Describe("BoundFromConfigTargets", Label(testlabels.API), func() {
	It("takes the smallest size, the largest NUMA count and every device", func() {
		a := vimv1.ConfigTarget{}
		a.Status.MaxCPUsPerVM = 64
		a.Status.SupportedMaxMem = qty("1Ti")
		a.Status.MinHostCPUMHz = 2400
		a.Status.MaxHostNumaNodes = 2
		a.Status.MaxHardwareVersion = 22
		a.Status.VGPUProfile = []vimv1.VirtualMachineVgpuProfileInfo{{ProfileName: "b"}}
		a.Status.DynamicPassthroughDevices = []vimv1.VirtualMachineDynamicPassthroughInfo{
			{VendorID: 2, DeviceID: 1},
		}

		b := vimv1.ConfigTarget{}
		b.Status.MaxCPUsPerVM = 32
		b.Status.SupportedMaxMem = qty("2Ti")
		b.Status.MinHostCPUMHz = 2000
		b.Status.MaxHostNumaNodes = 4
		b.Status.MaxHardwareVersion = 21
		b.Status.VGPUProfile = []vimv1.VirtualMachineVgpuProfileInfo{{ProfileName: "a"}, {ProfileName: "b"}}
		b.Status.DynamicPassthroughDevices = []vimv1.VirtualMachineDynamicPassthroughInfo{
			{VendorID: 1, DeviceID: 9},
		}

		bound := pkgvmclass.BoundFromConfigTargets([]vimv1.ConfigTarget{a, b})
		Expect(bound.MaxCPUs.Value()).To(Equal(int64(32)))
		Expect(bound.MaxMemory.String()).To(Equal("1Ti"))
		Expect(bound.MinHostCPUMHz).To(Equal(int64(2000)))
		Expect(bound.MaxHostNumaNodes).To(Equal(int32(4)))
		Expect(bound.MaxHardwareVersion).To(Equal(int32(21)))
		Expect(bound.VGPUProfiles).To(Equal([]string{"a", "b"}))
		Expect(bound.DirectPathIODevices).To(Equal([]vmopv1.DynamicDirectPathIODevice{
			{VendorID: 1, DeviceID: 9}, {VendorID: 2, DeviceID: 1},
		}))
	})

	It("sets no limit for unknown values", func() {
		bound := pkgvmclass.BoundFromConfigTargets([]vimv1.ConfigTarget{{}})
		Expect(bound.MaxCPUs).To(BeNil())
		Expect(bound.MaxMemory).To(BeNil())
		Expect(bound.MinHostCPUMHz).To(BeZero())
		Expect(bound.MaxHardwareVersion).To(BeZero())
	})
})

var _ = Describe("Narrow", Label(testlabels.API), func() {
	var issues pkgvmclass.ComplianceIssues

	BeforeEach(func() {
		issues = pkgvmclass.ComplianceIssues{}
	})

	Context("NarrowQuantityRange", func() {
		It("keeps a range within the limit", func() {
			out := pkgvmclass.NarrowQuantityRange("cpu", qrange("1", "2", "8"), qty("64"), &issues)
			Expect(out).To(Equal(qrange("1", "2", "8")))
			Expect(issues.Empty()).To(BeTrue())
		})

		It("narrows a max above the limit", func() {
			out := pkgvmclass.NarrowQuantityRange("cpu", qrange("1", "2", "128"), qty("64"), &issues)
			Expect(out.Max.Value()).To(Equal(int64(64)))
			Expect(issues.Narrowed).To(HaveLen(1))
			Expect(issues.NotCompliant).To(BeEmpty())
		})

		It("adds the limit as max to an open range with a default, without an issue", func() {
			out := pkgvmclass.NarrowQuantityRange("cpu", qrange("", "2", ""), qty("64"), &issues)
			Expect(out.Max.Value()).To(Equal(int64(64)))
			Expect(issues.Empty()).To(BeTrue())
		})

		It("adds no max to a range without a default", func() {
			out := pkgvmclass.NarrowQuantityRange("cpu", qrange("", "", ""), qty("64"), &issues)
			Expect(out.Max).To(BeNil())
		})

		It("omits a range whose default is above the limit", func() {
			out := pkgvmclass.NarrowQuantityRange("cpu", qrange("1", "96", "128"), qty("64"), &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(ConsistOf(ContainSubstring("cpu: default 96")))
		})

		It("omits a range whose min is above the limit", func() {
			out := pkgvmclass.NarrowQuantityRange("cpu", &vmopv1.ResourceQuantityRange{Min: qty("80")}, qty("64"), &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})

		It("does not change a range with no limit", func() {
			out := pkgvmclass.NarrowQuantityRange("cpu", qrange("1", "2", ""), nil, &issues)
			Expect(out).To(Equal(qrange("1", "2", "")))
		})
	})

	Context("NarrowIntRange", func() {
		It("narrows a max above the limit", func() {
			out := pkgvmclass.NarrowIntRange("hardware.version",
				&vmopv1.IntRange{Default: ptr.To[int32](20), Max: ptr.To[int32](23)}, 21, &issues)
			Expect(*out.Max).To(Equal(int32(21)))
			Expect(issues.Narrowed).To(HaveLen(1))
		})

		It("omits a range whose default is above the limit", func() {
			out := pkgvmclass.NarrowIntRange("hardware.version",
				&vmopv1.IntRange{Default: ptr.To[int32](22)}, 21, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})
	})

	Context("NarrowCPUFrequencyRange", func() {
		It("narrows a max above the limit", func() {
			out := pkgvmclass.NarrowCPUFrequencyRange("f",
				&vmopv1.CPUFrequencyRange{Default: mhz("1GHz"), Max: mhz("40GHz")}, 19200, 4800, &issues)
			Expect(*out.Max).To(Equal(vmopv1.CPUFrequency("19200MHz")))
			Expect(issues.Narrowed).To(HaveLen(1))
		})

		It("omits a range whose default is above the default limit", func() {
			out := pkgvmclass.NarrowCPUFrequencyRange("f",
				&vmopv1.CPUFrequencyRange{Default: mhz("5GHz")}, 19200, 4800, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})
	})

	Context("NarrowInt32List", func() {
		It("lists 0..n-1 without denied values for an unset allowed list", func() {
			out := pkgvmclass.NarrowInt32List("p",
				&vmopv1.Int32ListPolicy{Denied: []int32{1}}, 3, &issues)
			Expect(*out.Allowed).To(Equal([]int32{0, 2}))
			Expect(out.Denied).To(BeNil())
			Expect(issues.Empty()).To(BeTrue())
		})

		It("narrows allowed values that are n or more", func() {
			out := pkgvmclass.NarrowInt32List("p",
				&vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1, 5}}, 2, &issues)
			Expect(*out.Allowed).To(Equal([]int32{0, 1}))
			Expect(issues.Narrowed).To(HaveLen(1))
		})

		It("omits a policy whose default value is n or more", func() {
			out := pkgvmclass.NarrowInt32List("p",
				&vmopv1.Int32ListPolicy{Default: &[]int32{3}}, 2, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})
	})

	Context("NarrowVGPUs", func() {
		profiles := []string{"grid_a100-4c", "grid_a100-8c", "grid_h100-4c"}

		It("lists the zone's profiles the class allows, as exact entries", func() {
			out := pkgvmclass.NarrowVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{{
					VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("grid_a100-*")},
					Count:             &vmopv1.CountRange{Max: ptr.To[int32](2)},
				}},
				Denied: []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To("grid_a100-8c")}},
			}, profiles, &issues)
			Expect(*out.Allowed).To(HaveLen(1))
			Expect(*(*out.Allowed)[0].ProfileName).To(Equal("grid_a100-4c"))
			Expect(*(*out.Allowed)[0].Count.Max).To(Equal(int32(2)))
			Expect(out.Denied).To(BeNil())
			Expect(issues.Empty()).To(BeTrue())
		})

		It("lists every zone profile for an unset allowed list", func() {
			out := pkgvmclass.NarrowVGPUs("v", &vmopv1.VGPUDeviceListPolicy{}, profiles, &issues)
			Expect(*out.Allowed).To(HaveLen(3))
		})

		It("returns an empty allowed list for a zone with no vGPU", func() {
			out := pkgvmclass.NarrowVGPUs("v", &vmopv1.VGPUDeviceListPolicy{}, nil, &issues)
			Expect(*out.Allowed).To(BeEmpty())
			Expect(issues.Empty()).To(BeTrue())
		})

		It("escapes pattern characters in a profile name", func() {
			out := pkgvmclass.NarrowVGPUs("v", &vmopv1.VGPUDeviceListPolicy{}, []string{"a*b"}, &issues)
			Expect(*(*out.Allowed)[0].ProfileName).To(Equal(`a\*b`))
		})

		It("omits the policy when a default profile is not in the zone", func() {
			out := pkgvmclass.NarrowVGPUs("v", &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "grid_l40-4c"}},
			}, profiles, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})
	})

	Context("NarrowDirectPathIODevices", func() {
		devices := []vmopv1.DynamicDirectPathIODevice{{VendorID: 1, DeviceID: 2}, {VendorID: 1, DeviceID: 3}}

		It("lists the zone's devices the class allows", func() {
			out := pkgvmclass.NarrowDirectPathIODevices("d", &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{{
					DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{DeviceID: ptr.To[int64](3)},
				}},
			}, devices, &issues)
			Expect(*out.Allowed).To(HaveLen(1))
			Expect(*(*out.Allowed)[0].DeviceID).To(Equal(int64(3)))
		})

		It("omits the policy when a default device is not in the zone", func() {
			out := pkgvmclass.NarrowDirectPathIODevices("d", &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Default: []vmopv1.DynamicDirectPathIODevice{{Name: "d0", VendorID: 9, DeviceID: 9}},
			}, devices, &issues)
			Expect(out).To(BeNil())
			Expect(issues.NotCompliant).To(HaveLen(1))
		})
	})
})

var _ = Describe("Resolve", Label(testlabels.API), func() {
	var (
		spec  vmopv1.VirtualMachineClassSpec
		bound pkgvmclass.Bound
	)

	BeforeEach(func() {
		spec = vmopv1.VirtualMachineClassSpec{UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyDeny}
		bound = pkgvmclass.Bound{
			MaxCPUs:          qty("64"),
			MaxMemory:        qty("1Ti"),
			MinHostCPUMHz:    2000,
			MaxHostNumaNodes: 2,
			VGPUProfiles:     []string{"p1"},
		}
	})

	It("omits every unlisted section under Deny", func() {
		z, issues := pkgvmclass.Resolve(&spec, bound)
		Expect(z).To(Equal(vmopv1.VirtualMachineClassZoneStatus{}))
		Expect(issues.Empty()).To(BeTrue())
	})

	It("shows unlisted sections under Allow, with the zone's lists", func() {
		spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
		z, issues := pkgvmclass.Resolve(&spec, bound)
		Expect(issues.Empty()).To(BeTrue())
		Expect(z.CPU).To(Equal(&vmopv1.ResourceQuantityRange{}))
		Expect(z.Memory).To(Equal(&vmopv1.ResourceQuantityRange{}))
		Expect(z.CPUAdvanced).ToNot(BeNil())
		Expect(z.MemoryAdvanced).ToNot(BeNil())
		Expect(z.ReservedProfileName).ToNot(BeNil())
		Expect(z.Network).ToNot(BeNil())
		Expect(z.Resources).ToNot(BeNil())
		Expect(*z.Hardware.VGPUs.Allowed).To(HaveLen(1))
		Expect(*z.Hardware.DynamicDirectPathIODevices.Allowed).To(BeEmpty())
		Expect(*z.Advanced.PNUMANodeAffinity.Allowed).To(Equal([]int32{0, 1}))
	})

	It("never shows extraConfig", func() {
		spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
			ExtraConfig: &vmopv1.ExtraConfigListPolicy{},
		}
		z, _ := pkgvmclass.Resolve(&spec, bound)
		Expect(z.Advanced).To(BeNil())

		spec.Advanced.VMXSwapEnabled = &vmopv1.BoolPolicy{Default: ptr.To(true)}
		z, _ = pkgvmclass.Resolve(&spec, bound)
		Expect(z.Advanced.ExtraConfig).To(BeNil())
		Expect(z.Advanced.VMXSwapEnabled).ToNot(BeNil())
	})

	It("bounds the CPU request by the vCPUs on the slowest host", func() {
		spec.CPU = qrange("1", "2", "4")
		spec.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{
			Default: mhz("5GHz"),
		}
		z, issues := pkgvmclass.Resolve(&spec, bound)
		Expect(z.Resources).To(BeNil())
		Expect(issues.NotCompliant).To(ConsistOf(ContainSubstring("resources.requests.cpuFrequency")))
	})

	It("copies sections with no zone limit", func() {
		spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			HotAddEnabled: &vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(false)},
		}
		spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To("gold"), Allowed: &[]string{"gold"}}
		z, issues := pkgvmclass.Resolve(&spec, bound)
		Expect(z.CPUAdvanced).To(Equal(spec.CPUAdvanced))
		Expect(z.ReservedProfileName).To(Equal(spec.ReservedProfileName))
		Expect(issues.Empty()).To(BeTrue())
	})
})

var _ = Describe("SetStatus", Label(testlabels.API), func() {
	var class *vmopv1.VirtualMachineClass

	ready := func() vimv1.ConfigTarget {
		ct := vimv1.ConfigTarget{}
		ct.Status.MaxCPUsPerVM = 64
		return ct
	}

	BeforeEach(func() {
		class = &vmopv1.VirtualMachineClass{}
		class.Generation = 3
		class.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
	})

	It("reports a compatible zone and a ready class", func() {
		class.Spec.CPU = qrange("1", "2", "8")
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})

		Expect(class.Status.ObservedGeneration).To(Equal(int64(3)))
		Expect(pkgcond.Conditions(class.Status.Conditions).IsTrue(vmopv1.VirtualMachineClassConditionReady)).To(BeTrue())
		Expect(class.Status.Zones).To(HaveLen(1))
		z := class.Status.Zones[0]
		Expect(z.CPU).To(Equal(qrange("1", "2", "8")))
		Expect(cond(z.Conditions, vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionTrue))
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		Expect(c.Status).To(Equal(metav1.ConditionTrue))
		Expect(c.ObservedGeneration).To(Equal(int64(3)))
	})

	It("reports Narrowed for a clamped section", func() {
		class.Spec.CPU = qrange("1", "2", "128")
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		z := class.Status.Zones[0]
		Expect(z.CPU.Max.Value()).To(Equal(int64(64)))
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		Expect(c.Status).To(Equal(metav1.ConditionFalse))
		Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNarrowed))
		Expect(c.Message).To(ContainSubstring("cpu: max 128 narrowed to 64"))
	})

	It("reports NotCompliant over Narrowed and omits the section", func() {
		class.Spec.CPU = qrange("1", "2", "128")
		class.Spec.Memory = qrange("", "2Ti", "")
		ct := ready()
		ct.Status.SupportedMaxMem = qty("1Ti")
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ct}},
		})
		z := class.Status.Zones[0]
		Expect(z.Memory).To(BeNil())
		Expect(z.CPU).ToNot(BeNil())
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNotCompliant))
		Expect(c.Message).To(ContainSubstring("memory: default 2Ti"))
		Expect(c.Message).To(ContainSubstring("cpu: max 128"))
	})

	It("reports a zone that is not ready, with no Compatible and no sections", func() {
		class.Spec.CPU = qrange("1", "2", "8")
		class.Status.Zones = []vmopv1.VirtualMachineClassZoneStatus{{
			Name: "zone-b",
			Conditions: []metav1.Condition{{
				Type:   vmopv1.VirtualMachineClassConditionCompatible,
				Status: metav1.ConditionTrue,
				Reason: "True",
			}},
		}}
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
			{Name: "zone-b", NotReady: "no ready ConfigTarget for clusters: c1"},
		})

		Expect(class.Status.Zones).To(HaveLen(2))
		z := class.Status.Zones[1]
		Expect(z.Name).To(Equal("zone-b"))
		Expect(z.CPU).To(BeNil())
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionReady)
		Expect(c.Status).To(Equal(metav1.ConditionFalse))
		Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonZoneNotReady))
		Expect(cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)).To(BeNil())

		Expect(pkgcond.Conditions(class.Status.Conditions).GetReason(vmopv1.VirtualMachineClassConditionReady)).
			To(Equal(vmopv1.VirtualMachineClassReasonZonesNotReady))
		Expect(pkgcond.Conditions(class.Status.Conditions).GetMessage(vmopv1.VirtualMachineClassConditionReady)).
			To(ContainSubstring("zone-b"))
	})

	It("drops a zone that is gone", func() {
		class.Status.Zones = []vmopv1.VirtualMachineClassZoneStatus{{Name: "old"}}
		pkgvmclass.SetStatus(class, nil)
		Expect(class.Status.Zones).To(BeNil())
		Expect(pkgcond.Conditions(class.Status.Conditions).IsTrue(vmopv1.VirtualMachineClassConditionReady)).To(BeTrue())
	})

	It("keeps the transition time of an unchanged condition", func() {
		class.Spec.CPU = qrange("1", "2", "8")
		zones := []pkgvmclass.Zone{{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}}}
		pkgvmclass.SetStatus(class, zones)

		old := metav1.NewTime(metav1.Now().Add(-3600e9))
		for i := range class.Status.Zones[0].Conditions {
			class.Status.Zones[0].Conditions[i].LastTransitionTime = old
		}
		pkgvmclass.SetStatus(class, zones)
		for _, c := range class.Status.Zones[0].Conditions {
			Expect(c.LastTransitionTime).To(Equal(old))
		}
	})

	Context("SetEvaluationFailed", func() {
		It("keeps the zones and observedGeneration", func() {
			class.Status.ObservedGeneration = 2
			class.Status.Zones = []vmopv1.VirtualMachineClassZoneStatus{{Name: "zone-a"}}
			pkgvmclass.SetEvaluationFailed(class, errors.New("boom"))

			Expect(class.Status.ObservedGeneration).To(Equal(int64(2)))
			Expect(class.Status.Zones).To(HaveLen(1))
			c := pkgcond.Conditions(class.Status.Conditions).Get(vmopv1.VirtualMachineClassConditionReady)
			Expect(c.Status).To(Equal(metav1.ConditionFalse))
			Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonEvaluationFailed))
			Expect(c.ObservedGeneration).To(Equal(int64(3)))
		})
	})
})
