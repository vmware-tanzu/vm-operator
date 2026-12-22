// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass_test

import (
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

var _ = Describe("ZonePolicy", Label(testlabels.API), func() {
	It("takes the smallest size, the largest NUMA count and every device", func() {
		a := vimv1.ConfigTarget{}
		a.Status.MaxCPUsPerVM = 64
		a.Status.SupportedMaxMem = qty("1Ti")
		a.Status.MaxHostNumaNodes = 2
		a.Status.MaxHardwareVersion = 22
		a.Status.VGPUProfile = []vimv1.VirtualMachineVgpuProfileInfo{{ProfileName: "b"}}
		a.Status.DynamicPassthroughDevices = []vimv1.VirtualMachineDynamicPassthroughInfo{
			{VendorID: 2, DeviceID: 1},
		}

		b := vimv1.ConfigTarget{}
		b.Status.MaxCPUsPerVM = 32
		b.Status.SupportedMaxMem = qty("2Ti")
		b.Status.MaxHostNumaNodes = 3
		b.Status.MaxHardwareVersion = 21
		b.Status.VGPUProfile = []vimv1.VirtualMachineVgpuProfileInfo{{ProfileName: "a*"}, {ProfileName: "b"}}
		b.Status.DynamicPassthroughDevices = []vimv1.VirtualMachineDynamicPassthroughInfo{
			{VendorID: 1, DeviceID: 9},
		}

		p := pkgvmclass.ZonePolicy([]vimv1.ConfigTarget{a, b})
		Expect(p.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyAllow))
		Expect(p.CPU.Max.Value()).To(Equal(int64(32)))
		Expect(p.Memory.Max.String()).To(Equal("1Ti"))
		Expect(*p.Hardware.Version.Max).To(Equal(int32(21)))
		Expect(*p.Advanced.PNUMANodeAffinity.Allowed).To(Equal([]int32{0, 1, 2}))

		var profiles []string
		for _, e := range *p.Hardware.VGPUs.Allowed {
			profiles = append(profiles, *e.ProfileName)
		}
		Expect(profiles).To(Equal([]string{`a\*`, "b"}))

		devices := *p.Hardware.DynamicDirectPathIODevices.Allowed
		Expect(devices).To(HaveLen(2))
		Expect(*devices[0].VendorID).To(Equal(int64(1)))
		Expect(*devices[0].DeviceID).To(Equal(int64(9)))
		Expect(*devices[1].VendorID).To(Equal(int64(2)))
	})

	It("lists no limit for unknown values, and empty device lists", func() {
		p := pkgvmclass.ZonePolicy([]vimv1.ConfigTarget{{}})
		Expect(p.CPU).To(BeNil())
		Expect(p.Memory).To(BeNil())
		Expect(p.Hardware.Version).To(BeNil())
		Expect(p.Advanced).To(BeNil())
		Expect(*p.Hardware.VGPUs.Allowed).To(BeEmpty())
		Expect(*p.Hardware.DynamicDirectPathIODevices.Allowed).To(BeEmpty())
	})
})

var _ = Describe("IntersectZone", Label(testlabels.API), func() {
	var (
		spec vmopv1.VirtualMachineClassSpec
		cts  []vimv1.ConfigTarget
	)

	BeforeEach(func() {
		spec = vmopv1.VirtualMachineClassSpec{UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyDeny}
		ct := vimv1.ConfigTarget{}
		ct.Status.MaxCPUsPerVM = 4
		ct.Status.MinHostCPUMHz = 2000
		cts = []vimv1.ConfigTarget{ct}
	})

	It("omits a CPU request default above the default vCPUs on the slowest host", func() {
		spec.CPU = qrange("1", "2", "4")
		spec.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: mhz("5GHz")}
		out, issues := pkgvmclass.IntersectZone(&spec, cts)
		Expect(out.Resources.Requests.CPUFrequency).To(BeNil())
		Expect(issues.NotCompliant).To(ConsistOf(ContainSubstring("resources.requests.cpuFrequency")))
	})

	It("narrows a CPU request max to the max vCPUs on the slowest host", func() {
		spec.CPU = qrange("1", "2", "8")
		spec.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{
			Default: mhz("1GHz"), Max: mhz("40GHz"),
		}
		out, issues := pkgvmclass.IntersectZone(&spec, cts)
		Expect(*out.Resources.Requests.CPUFrequency.Max).To(Equal(vmopv1.CPUFrequency("8000MHz")))
		Expect(issues.Narrowed).To(ConsistOf(
			"cpu: max 8 narrowed to 4",
			"resources.requests.cpuFrequency: max 40GHz narrowed to 8000MHz"))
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

	It("shows the zone's max for a range with only a default", func() {
		class.Spec.CPU = qrange("", "4", "")
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		z := class.Status.Zones[0]
		Expect(z.CPU.Min).To(BeNil())
		Expect(z.CPU.Default.Value()).To(Equal(int64(4)))
		Expect(z.CPU.Max.Value()).To(Equal(int64(64)))
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		Expect(c.Status).To(Equal(metav1.ConditionTrue))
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
			{Name: "zone-b", NotReady: "the zone's resources are not available yet"},
		})

		Expect(class.Status.Zones).To(HaveLen(2))
		z := class.Status.Zones[1]
		Expect(z.Name).To(Equal("zone-b"))
		Expect(z.CPU).To(BeNil())
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionReady)
		Expect(c.Status).To(Equal(metav1.ConditionFalse))
		Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonResourcesNotAvailable))
		Expect(cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)).To(BeNil())

		Expect(pkgcond.Conditions(class.Status.Conditions).GetReason(vmopv1.VirtualMachineClassConditionReady)).
			To(Equal(vmopv1.VirtualMachineClassReasonZonesNotReady))
		Expect(pkgcond.Conditions(class.Status.Conditions).GetMessage(vmopv1.VirtualMachineClassConditionReady)).
			To(ContainSubstring("zone-b"))
	})

	It("omits every unlisted section under Deny", func() {
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		z := class.Status.Zones[0]
		z.Conditions = nil
		Expect(z).To(Equal(vmopv1.VirtualMachineClassZoneStatus{Name: "zone-a"}))
	})

	Context("device lists", func() {
		var ct vimv1.ConfigTarget

		BeforeEach(func() {
			ct = ready()
			ct.Status.VGPUProfile = []vimv1.VirtualMachineVgpuProfileInfo{
				{ProfileName: "nvidia-a100-40c"}, {ProfileName: "nvidia-a100-80c"}, {ProfileName: "nvidia-h100-80c"},
			}
		})

		It("resolves each class entry to its zone profiles with one shared count", func() {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Count: &vmopv1.CountRange{Max: ptr.To[int32](3)},
				Allowed: &[]vmopv1.VGPUDeviceAllowed{
					{
						VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("nvidia-a100-*")},
						Count:             &vmopv1.CountRange{Max: ptr.To[int32](1)},
					},
					{
						VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("nvidia-h100-*")},
						Count:             &vmopv1.CountRange{Max: ptr.To[int32](2)},
					},
				},
			}
			pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
				{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ct}},
			})
			z := class.Status.Zones[0]
			Expect(z.Hardware.VGPUs).To(Equal(&vmopv1.VGPUDeviceResolvedListPolicy{
				Count: &vmopv1.CountRange{Max: ptr.To[int32](3)},
				Allowed: &[]vmopv1.VGPUDeviceResolvedAllowed{
					{
						ProfileNames: []string{"nvidia-a100-40c", "nvidia-a100-80c"},
						Count:        &vmopv1.CountRange{Max: ptr.To[int32](1)},
					},
					{
						ProfileNames: []string{"nvidia-h100-80c"},
						Count:        &vmopv1.CountRange{Max: ptr.To[int32](2)},
					},
				},
			}))
			Expect(cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible).Status).
				To(Equal(metav1.ConditionTrue))
		})

		It("is not compliant when an entry with a min matches no zone profile", func() {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{{
					VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("nvidia-l40-*")},
					Count:             &vmopv1.CountRange{Min: ptr.To[int32](1)},
				}},
			}
			pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
				{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ct}},
			})
			z := class.Status.Zones[0]
			Expect(z.Hardware).To(BeNil())
			c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
			Expect(c.Status).To(Equal(metav1.ConditionFalse))
			Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNotCompliant))
			Expect(c.Message).To(ContainSubstring(`entry "nvidia-l40-*" requires at least 1 devices`))
		})
	})

	It("shows only the unlisted fields the zone narrows under Allow", func() {
		class.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
		class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
			VMXSwapEnabled: &vmopv1.BoolPolicy{},
		}
		ct := ready()
		ct.Status.MaxHostNumaNodes = 2
		ct.Status.VGPUProfile = []vimv1.VirtualMachineVgpuProfileInfo{{ProfileName: "p1"}}
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ct}},
		})
		z := class.Status.Zones[0]
		Expect(z.CPU).To(BeNil())
		Expect(z.Memory).To(BeNil())
		Expect(z.CPUAdvanced).To(BeNil())
		Expect(z.MemoryAdvanced).To(BeNil())
		Expect(z.ReservedProfileName).To(BeNil())
		Expect(z.Network).To(BeNil())
		Expect(z.Resources).To(BeNil())
		Expect(z.Hardware.Version).To(BeNil())
		Expect(*z.Hardware.VGPUs.Allowed).To(HaveLen(1))
		Expect(*z.Hardware.DynamicDirectPathIODevices.Allowed).To(BeEmpty())
		Expect(*z.Advanced.PNUMANodeAffinity.Allowed).To(Equal([]int32{0, 1}))
		Expect(z.Advanced.PreferHTEnabled).To(BeNil())
		By("keeping a listed {}")
		Expect(z.Advanced.VMXSwapEnabled).To(Equal(&vmopv1.BoolPolicy{}))
		Expect(cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible).Status).
			To(Equal(metav1.ConditionTrue))
	})

	It("never shows extraConfig", func() {
		class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
			ExtraConfig: &vmopv1.ExtraConfigListPolicy{},
		}
		zones := []pkgvmclass.Zone{{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}}}
		pkgvmclass.SetStatus(class, zones)
		Expect(class.Status.Zones[0].Advanced).To(BeNil())

		class.Spec.Advanced.VMXSwapEnabled = &vmopv1.BoolPolicy{Default: ptr.To(true)}
		pkgvmclass.SetStatus(class, zones)
		Expect(class.Status.Zones[0].Advanced.ExtraConfig).To(BeNil())
		Expect(class.Status.Zones[0].Advanced.VMXSwapEnabled).ToNot(BeNil())
	})

	It("copies sections with no zone limit", func() {
		class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			HotAddEnabled: &vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(false)},
		}
		class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To("gold"), Allowed: &[]string{"gold"}}
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		z := class.Status.Zones[0]
		Expect(z.CPUAdvanced).To(Equal(class.Spec.CPUAdvanced))
		Expect(z.ReservedProfileName).To(Equal(class.Spec.ReservedProfileName))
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

	It("moves an unchanged condition to the new generation", func() {
		class.Spec.CPU = qrange("1", "2", "8")
		zones := []pkgvmclass.Zone{{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}}}
		pkgvmclass.SetStatus(class, zones)

		class.Generation = 4
		pkgvmclass.SetStatus(class, zones)
		Expect(class.Status.ObservedGeneration).To(Equal(int64(4)))
		for _, c := range class.Status.Conditions {
			Expect(c.ObservedGeneration).To(Equal(int64(4)), c.Type)
		}
		for _, c := range class.Status.Zones[0].Conditions {
			Expect(c.ObservedGeneration).To(Equal(int64(4)), c.Type)
		}

		pkgvmclass.SetEvaluationFailed(class)
		class.Generation = 5
		pkgvmclass.SetEvaluationFailed(class)
		c := pkgcond.Conditions(class.Status.Conditions).Get(vmopv1.VirtualMachineClassConditionReady)
		Expect(c.ObservedGeneration).To(Equal(int64(5)))
	})

	Context("SetEvaluationFailed", func() {
		It("keeps the zones and observedGeneration", func() {
			class.Status.ObservedGeneration = 2
			class.Status.Zones = []vmopv1.VirtualMachineClassZoneStatus{{Name: "zone-a"}}
			pkgvmclass.SetEvaluationFailed(class)

			Expect(class.Status.ObservedGeneration).To(Equal(int64(2)))
			Expect(class.Status.Zones).To(HaveLen(1))
			c := pkgcond.Conditions(class.Status.Conditions).Get(vmopv1.VirtualMachineClassConditionReady)
			Expect(c.Status).To(Equal(metav1.ConditionFalse))
			Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonEvaluationFailed))
			Expect(c.Message).To(Equal("the class cannot be evaluated, retrying"))
			Expect(c.ObservedGeneration).To(Equal(int64(3)))
		})
	})
})
