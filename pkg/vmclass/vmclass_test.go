// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass_test

import (
	"fmt"
	"math/rand"
	"slices"
	"strconv"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/format"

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

// rangeString returns min/default/max, with "-" for a value that is not set.
func rangeString(r *vmopv1.ResourceQuantityRange) string {
	str := func(q *resource.Quantity) string {
		if q == nil {
			return "-"
		}
		return q.String()
	}
	return str(r.Min) + "/" + str(r.Default) + "/" + str(r.Max)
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

// intRangeString returns min/default/max, with "-" for a value that is not set.
func intRangeString(r *vmopv1.IntRange) string {
	str := func(n *int32) string {
		if n == nil {
			return "-"
		}
		return strconv.Itoa(int(*n))
	}
	return str(r.Min) + "/" + str(r.Default) + "/" + str(r.Max)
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
		Expect(p.CPU.Max).To(HaveValue(Equal(int32(32))))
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
		spec.CPU = irange("1", "2", "4")
		spec.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: mhz("5GHz")}
		out, issues := pkgvmclass.IntersectZone(&spec, cts, nil)
		Expect(out.Resources.Requests.CPUFrequency).To(BeNil())
		Expect(issues.NotCompliant).To(ConsistOf(ContainSubstring("resources.requests.cpuFrequency")))
	})

	It("narrows a CPU request max to the max vCPUs on the slowest host", func() {
		spec.CPU = irange("1", "2", "8")
		spec.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{
			Default: mhz("1GHz"), Max: mhz("40GHz"),
		}
		out, issues := pkgvmclass.IntersectZone(&spec, cts, nil)
		Expect(*out.Resources.Requests.CPUFrequency.Max).To(Equal(vmopv1.CPUFrequency("8000MHz")))
		Expect(issues.Narrowed).To(ConsistOf(
			"cpu: max 8 narrowed to 4",
			"resources.requests.cpuFrequency: max 40GHz narrowed to 8000MHz"))
	})
})

var _ = Describe("OptionsPolicy", Label(testlabels.API), func() {
	var (
		co    *vimv1.VirtualMachineConfigOptionsStatus
		guest *vimv1.VirtualMachineGuestOptionsStatus
	)

	BeforeEach(func() {
		co = &vimv1.VirtualMachineConfigOptionsStatus{
			HardwareOptions: &vimv1.VirtualHardwareOption{
				HardwareVersion: "vmx-21",
				NumCPU:          []int32{1, 2, 4, 128},
				NumCoresPerSocket: &vimv1.IntOption{
					IntRange: vimv1.IntRange{Min: 1, Max: 64},
				},
				NumNumaNodes: &vimv1.IntOption{
					IntRange: vimv1.IntRange{Min: 0, Max: 8},
				},
				Memory: &vimv1.ResourceQuantityOption{
					ResourceQuantityRange: vimv1.ResourceQuantityRange{
						Min: resource.MustParse("4Mi"), Max: resource.MustParse("24Ti"),
					},
				},
			},
			Capabilities: &vimv1.VirtualMachineConfigCapability{
				NestedHVSupported: true,
				VPMCSupported:     true,
			},
		}
		guest = &vimv1.VirtualMachineGuestOptionsStatus{
			HardwareVersions: []vimv1.VirtualMachineGuestOptionsHardwareVersionStatus{
				{HardwareVersion: "vmx-20", SupportedMaxCPUs: 8},
				{
					HardwareVersion:  "vmx-21",
					SupportedMaxCPUs: 64,

					NumSupportedCoresPerSocket: 32,
					SupportedMinMem:            qty("1Gi"),
					SupportedMaxMem:            qty("6Ti"),
				},
			},
		}
	})

	It("takes the narrower limit of the hardware version and the guest", func() {
		p := pkgvmclass.OptionsPolicy(co, guest)
		Expect(p.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyAllow))
		Expect(p.CPU.Min).To(BeNil())
		Expect(p.CPU.Max).To(HaveValue(Equal(int32(64))))
		Expect(p.Memory.Min.String()).To(Equal("1Gi"))
		Expect(p.Memory.Max.String()).To(Equal("6Ti"))
		By("listing no topology minimum, because 0 means auto")
		Expect(p.CPUAdvanced.Topology.CoresPerSocket).To(Equal(&vmopv1.IntRange{Max: ptr.To[int32](32)}))
		Expect(p.CPUAdvanced.Topology.VNUMANodeCount).To(Equal(&vmopv1.IntRange{Max: ptr.To[int32](8)}))
		Expect(p.CPUAdvanced.NestedHardwareVirtualizationEnabled).To(BeNil())
		Expect(p.CPUAdvanced.PerformanceCountersEnabled).To(BeNil())
	})

	It("uses the hardware version alone without guest options", func() {
		p := pkgvmclass.OptionsPolicy(co, nil)
		Expect(p.CPU.Max).To(HaveValue(Equal(int32(128))))
		Expect(p.Memory.Min.String()).To(Equal("4Mi"))
		Expect(p.Memory.Max.String()).To(Equal("24Ti"))
	})

	It("ignores guest options for another hardware version", func() {
		guest.HardwareVersions = guest.HardwareVersions[:1]
		p := pkgvmclass.OptionsPolicy(co, guest)
		Expect(p.CPU.Max).To(HaveValue(Equal(int32(128))))
	})

	It("fixes the booleans the hardware version does not support to false", func() {
		co.Capabilities = &vimv1.VirtualMachineConfigCapability{}
		p := pkgvmclass.OptionsPolicy(co, nil)
		Expect(p.CPUAdvanced.NestedHardwareVirtualizationEnabled).To(Equal(vmopv1.FixedClassBool(false)))
		Expect(p.CPUAdvanced.PerformanceCountersEnabled).To(Equal(vmopv1.FixedClassBool(false)))
	})

	It("lists no limit without options", func() {
		p := pkgvmclass.OptionsPolicy(nil, nil)
		Expect(p.CPU).To(BeNil())
		Expect(p.Memory).To(BeNil())
		Expect(p.CPUAdvanced).To(BeNil())
	})
})

var _ = Describe("HardwareVersions", Label(testlabels.API), func() {
	var (
		spec vmopv1.VirtualMachineClassSpec
		cts  []vimv1.ConfigTarget
	)

	BeforeEach(func() {
		spec = vmopv1.VirtualMachineClassSpec{UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow}
		a, b := vimv1.ConfigTarget{}, vimv1.ConfigTarget{}
		a.Status.MaxHardwareVersion, a.Status.DefaultHardwareVersion = 22, 21
		b.Status.MaxHardwareVersion, b.Status.DefaultHardwareVersion = 23, 20
		cts = []vimv1.ConfigTarget{a, b}
	})

	versions := func() []int32 {
		lo, def, hi := pkgvmclass.HardwareVersions(&spec, cts)
		return []int32{lo, def, hi}
	}

	It("uses the class's versions within the zone maximum", func() {
		spec.Hardware.Version = &vmopv1.IntRange{
			Min: ptr.To[int32](5), Default: ptr.To[int32](20), Max: ptr.To[int32](23),
		}
		Expect(versions()).To(Equal([]int32{5, 20, 22}))
	})

	It("uses the zone's smallest versions when the class does not list them", func() {
		Expect(versions()).To(Equal([]int32{0, 20, 22}))
	})

	It("uses the default version only for a Deny class that does not list the version", func() {
		spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
		Expect(versions()).To(Equal([]int32{20, 20, 20}))
	})

	It("keeps no version above the highest", func() {
		spec.Hardware.Version = &vmopv1.IntRange{Default: ptr.To[int32](23)}
		Expect(versions()).To(Equal([]int32{0, 22, 22}))
	})

	It("names the options object as vSphere does", func() {
		Expect(pkgvmclass.ConfigOptionsName(9)).To(Equal("vmx-09"))
		Expect(pkgvmclass.ConfigOptionsName(10)).To(Equal("vmx-10"))
	})

	It("returns 0 for versions nothing reports", func() {
		cts = nil
		Expect(versions()).To(Equal([]int32{0, 0, 0}))
	})
})

var _ = Describe("IntersectZone with hardware version options", Label(testlabels.API), func() {
	var (
		spec    vmopv1.VirtualMachineClassSpec
		cts     []vimv1.ConfigTarget
		options map[int32]*vimv1.VirtualMachineConfigOptionsStatus
	)

	opts := func(cpus int32, minMem, maxMem string, nested bool) *vimv1.VirtualMachineConfigOptionsStatus {
		return &vimv1.VirtualMachineConfigOptionsStatus{
			HardwareOptions: &vimv1.VirtualHardwareOption{
				NumCPU: []int32{1, cpus},
				Memory: &vimv1.ResourceQuantityOption{
					ResourceQuantityRange: vimv1.ResourceQuantityRange{
						Min: resource.MustParse(minMem), Max: resource.MustParse(maxMem),
					},
				},
			},
			Capabilities: &vimv1.VirtualMachineConfigCapability{
				NestedHVSupported: nested,
				VPMCSupported:     true,
			},
		}
	}

	BeforeEach(func() {
		spec = vmopv1.VirtualMachineClassSpec{UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyDeny}
		spec.Hardware.Version = &vmopv1.IntRange{
			Min: ptr.To[int32](19), Default: ptr.To[int32](20), Max: ptr.To[int32](22),
		}
		ct := vimv1.ConfigTarget{}
		ct.Status.MaxCPUsPerVM = 1024
		ct.Status.MaxHardwareVersion = 22
		cts = []vimv1.ConfigTarget{ct}
		options = map[int32]*vimv1.VirtualMachineConfigOptionsStatus{
			19: opts(128, "8Mi", "6Ti", false),
			20: opts(256, "4Mi", "12Ti", false),
			22: opts(768, "4Mi", "24Ti", true),
		}
	})

	It("narrows the min by the lowest version and the max by the highest", func() {
		spec.CPU = irange("1", "8", "1024")
		spec.Memory = qrange("4Mi", "4Gi", "32Ti")
		out, issues := pkgvmclass.IntersectZone(&spec, cts, options)
		Expect(intRangeString(out.CPU)).To(Equal("1/8/768"))
		Expect(rangeString(out.Memory)).To(Equal("8Mi/4Gi/24Ti"))
		Expect(issues.NotCompliant).To(BeEmpty())
		Expect(issues.Narrowed).To(ConsistOf(
			"cpu: max 1024 narrowed to 768",
			"memory: max 32Ti narrowed to 24Ti",
			"memory: min 4Mi narrowed to 8Mi"))
	})

	It("reports a default the default version does not permit without narrowing", func() {
		spec.CPU = irange("1", "512", "1024")
		out, issues := pkgvmclass.IntersectZone(&spec, cts, options)
		Expect(intRangeString(out.CPU)).To(Equal("1/512/768"))
		Expect(issues.NotCompliant).To(ConsistOf(
			"cpu: default 512 is above the maximum 256 at hardware version 20"))
	})

	It("permits a boolean only the highest version supports, but not as the default", func() {
		spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			NestedHardwareVirtualizationEnabled: &vmopv1.BoolPolicy{Default: ptr.To(false)},
		}
		out, issues := pkgvmclass.IntersectZone(&spec, cts, options)
		Expect(out.CPUAdvanced.NestedHardwareVirtualizationEnabled).To(Equal(spec.CPUAdvanced.NestedHardwareVirtualizationEnabled))
		Expect(issues.Empty()).To(BeTrue())

		spec.CPUAdvanced.NestedHardwareVirtualizationEnabled.Default = ptr.To(true)
		_, issues = pkgvmclass.IntersectZone(&spec, cts, options)
		Expect(issues.NotCompliant).To(ConsistOf(
			"cpuAdvanced.nestedHardwareVirtualizationEnabled: default true is not supported at hardware version 20"))
	})

	It("fixes a boolean the highest version does not support", func() {
		delete(options, 22)
		options[22] = opts(768, "4Mi", "24Ti", false)
		spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			NestedHardwareVirtualizationEnabled: &vmopv1.BoolPolicy{Default: ptr.To(false), AllowOverride: ptr.To(true)},
		}
		out, issues := pkgvmclass.IntersectZone(&spec, cts, options)
		Expect(out.CPUAdvanced.NestedHardwareVirtualizationEnabled).To(Equal(vmopv1.FixedClassBool(false)))
		Expect(issues.Narrowed).To(ConsistOf(
			"cpuAdvanced.nestedHardwareVirtualizationEnabled: narrowed to false only"))
	})

	It("sets no limit for a version with no options", func() {
		options = nil
		spec.CPU = irange("1", "512", "2048")
		out, issues := pkgvmclass.IntersectZone(&spec, cts, options)
		Expect(intRangeString(out.CPU)).To(Equal("1/512/1024"))
		Expect(issues.NotCompliant).To(BeEmpty())
	})
})

var _ = Describe("SetInventoryStatus", Label(testlabels.API), func() {
	var (
		class *vmopv1.VirtualMachineClass
		inv   *vmopv1.VirtualMachineClassInventory
	)

	ready := func() vimv1.ConfigTarget {
		ct := vimv1.ConfigTarget{}
		ct.Status.MaxCPUsPerVM = 64
		return ct
	}

	BeforeEach(func() {
		class = &vmopv1.VirtualMachineClass{}
		class.Generation = 3
		inv = &vmopv1.VirtualMachineClassInventory{}
		inv.Generation = 3
		class.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
	})

	It("reports a compatible zone and a ready class", func() {
		class.Spec.CPU = irange("1", "2", "8")
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})

		Expect(inv.Status.ObservedGeneration).To(Equal(int64(3)))
		Expect(pkgcond.Conditions(inv.Status.Conditions).IsTrue(vmopv1.VirtualMachineClassConditionReady)).To(BeTrue())
		Expect(inv.Status.Zones).To(HaveLen(1))
		z := inv.Status.Zones[0]
		Expect(z.CPU).To(Equal(irange("1", "2", "8")))
		Expect(cond(z.Conditions, vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionTrue))
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		Expect(c.Status).To(Equal(metav1.ConditionTrue))
		Expect(c.ObservedGeneration).To(Equal(int64(3)))
	})

	It("shows the zone's max for a range with only a default", func() {
		class.Spec.CPU = irange("", "4", "")
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		z := inv.Status.Zones[0]
		Expect(z.CPU.Min).To(BeNil())
		Expect(z.CPU.Default).To(HaveValue(Equal(int32(4))))
		Expect(z.CPU.Max).To(HaveValue(Equal(int32(64))))
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		Expect(c.Status).To(Equal(metav1.ConditionTrue))
	})

	It("reports Narrowed for a clamped section", func() {
		class.Spec.CPU = irange("1", "2", "128")
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		z := inv.Status.Zones[0]
		Expect(z.CPU.Max).To(HaveValue(Equal(int32(64))))
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		Expect(c.Status).To(Equal(metav1.ConditionFalse))
		Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNarrowed))
		Expect(c.Message).To(ContainSubstring("cpu: max 128 narrowed to 64"))
	})

	It("reports NotCompliant over Narrowed and omits the section", func() {
		class.Spec.CPU = irange("1", "2", "128")
		class.Spec.Memory = qrange("", "2Ti", "")
		ct := ready()
		ct.Status.SupportedMaxMem = qty("1Ti")
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ct}},
		})
		z := inv.Status.Zones[0]
		Expect(z.Memory).To(BeNil())
		Expect(z.CPU).ToNot(BeNil())
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNotCompliant))
		Expect(c.Message).To(ContainSubstring("memory: default 2Ti"))
		Expect(c.Message).To(ContainSubstring("cpu: max 128"))
	})

	It("reports a zone that is not ready, with no Compatible and no sections", func() {
		class.Spec.CPU = irange("1", "2", "8")
		inv.Status.Zones = []vmopv1.VirtualMachineClassZoneStatus{{
			Name: "zone-b",
			Conditions: []metav1.Condition{{
				Type:   vmopv1.VirtualMachineClassConditionCompatible,
				Status: metav1.ConditionTrue,
				Reason: "True",
			}},
		}}
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
			{Name: "zone-b", NotReady: "the zone's resources are not available yet"},
		})

		Expect(inv.Status.Zones).To(HaveLen(2))
		z := inv.Status.Zones[1]
		Expect(z.Name).To(Equal("zone-b"))
		Expect(z.CPU).To(BeNil())
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionReady)
		Expect(c.Status).To(Equal(metav1.ConditionFalse))
		Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonResourcesNotAvailable))
		Expect(cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)).To(BeNil())

		Expect(pkgcond.Conditions(inv.Status.Conditions).GetReason(vmopv1.VirtualMachineClassConditionReady)).
			To(Equal(vmopv1.VirtualMachineClassReasonZonesNotReady))
		Expect(pkgcond.Conditions(inv.Status.Conditions).GetMessage(vmopv1.VirtualMachineClassConditionReady)).
			To(ContainSubstring("zone-b"))
	})

	It("omits every unlisted section under Deny", func() {
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		z := inv.Status.Zones[0]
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
			pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{
				{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ct}},
			})
			z := inv.Status.Zones[0]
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
			pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{
				{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ct}},
			})
			z := inv.Status.Zones[0]
			Expect(z.Hardware).To(BeNil())
			c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
			Expect(c.Status).To(Equal(metav1.ConditionFalse))
			Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNotCompliant))
			Expect(c.Message).To(ContainSubstring(`entry "nvidia-l40-*" requires at least 1 devices`))
		})

		It("is not compliant when the zone has too few profiles for the min of the list", func() {
			one := &vmopv1.CountRange{Max: ptr.To[int32](1)}
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Count: &vmopv1.CountRange{Min: ptr.To[int32](2)},
				Allowed: &[]vmopv1.VGPUDeviceAllowed{
					{VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("nvidia-h100-*")}, Count: one},
					{VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("nvidia-l40-*")}, Count: one},
				},
			}
			pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{
				{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ct}},
			})
			z := inv.Status.Zones[0]
			Expect(z.Hardware).To(BeNil())
			c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
			Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNotCompliant))
			Expect(c.Message).To(Equal("hardware.vGPUs: requires at least 2 devices, but at most 1 can be used"))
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
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ct}},
		})
		z := inv.Status.Zones[0]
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

	It("shows the hardware version limits of an unlisted cpuAdvanced under Allow", func() {
		class.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
		ct := ready()
		ct.Status.MaxHardwareVersion = 22
		co := &vimv1.VirtualMachineConfigOptionsStatus{
			HardwareOptions: &vimv1.VirtualHardwareOption{
				NumNumaNodes: &vimv1.IntOption{IntRange: vimv1.IntRange{Max: 8}},
			},
			Capabilities: &vimv1.VirtualMachineConfigCapability{NestedHVSupported: true},
		}
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{{
			Name:          "zone-a",
			ConfigTargets: []vimv1.ConfigTarget{ct},
			ConfigOptions: map[int32]*vimv1.VirtualMachineConfigOptionsStatus{22: co},
		}})
		By("omitting the open topology and showing the fixed boolean")
		Expect(inv.Status.Zones[0].CPUAdvanced).To(Equal(&vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			PerformanceCountersEnabled: vmopv1.FixedClassBool(false),
		}))
	})

	Context("a class that does not list hardware.version", func() {
		version := func(lo, def, hi int32) *vmopv1.IntRange {
			r := &vmopv1.IntRange{}
			for _, f := range []struct {
				p **int32
				v int32
			}{{&r.Min, lo}, {&r.Default, def}, {&r.Max, hi}} {
				if f.v > 0 {
					*f.p = ptr.To(f.v)
				}
			}
			return r
		}
		options := func(cpus int32) *vimv1.VirtualMachineConfigOptionsStatus {
			return &vimv1.VirtualMachineConfigOptionsStatus{
				HardwareOptions: &vimv1.VirtualHardwareOption{NumCPU: []int32{1, cpus}},
			}
		}
		status := func(policy vmopv1.UnlistedFieldPolicy, v *vmopv1.IntRange, zoneDef, zoneMax int32) vmopv1.VirtualMachineClassZoneStatus {
			GinkgoHelper()
			ct := ready()
			ct.Status.MaxCPUsPerVM = 1024
			ct.Status.DefaultHardwareVersion = zoneDef
			ct.Status.MaxHardwareVersion = zoneMax
			spec := vmopv1.VirtualMachineClassSpec{UnlistedFieldPolicy: policy, CPU: irange("1", "4", "1024")}
			spec.Hardware.Version = v
			inv := &vmopv1.VirtualMachineClassInventory{}
			pkgvmclass.SetInventoryStatus(inv, &spec, []pkgvmclass.Zone{{
				Name:          "zone-a",
				ConfigTargets: []vimv1.ConfigTarget{ct},
				ConfigOptions: map[int32]*vimv1.VirtualMachineConfigOptionsStatus{20: options(256), 22: options(768)},
			}})
			Expect(inv.Status.Zones).To(HaveLen(1))
			return inv.Status.Zones[0]
		}

		DescribeTable("shows the versions a VM can get",
			func(policy vmopv1.UnlistedFieldPolicy, zoneDef, zoneMax int32, want *vmopv1.IntRange, cpu string) {
				z := status(policy, nil, zoneDef, zoneMax)
				Expect(z.Hardware.Version).To(Equal(want))
				Expect(intRangeString(z.CPU)).To(Equal(cpu))
			},
			Entry("up to the zone maximum under Allow", vmopv1.UnlistedFieldPolicyAllow,
				int32(20), int32(22), version(0, 20, 22), "1/4/768"),
			Entry("only the zone default under Deny", vmopv1.UnlistedFieldPolicyDeny,
				int32(20), int32(22), version(20, 20, 20), "1/4/256"),
			Entry("with no maximum when the zone maximum is not known", vmopv1.UnlistedFieldPolicyAllow,
				int32(20), int32(0), version(0, 20, 0), "1/4/1024"),
		)

		It("shows no version when the zone versions are not known", func() {
			Expect(status(vmopv1.UnlistedFieldPolicyDeny, nil, 0, 0).Hardware).To(BeNil())
		})

		DescribeTable("merges its version with the version of another class",
			func(policy vmopv1.UnlistedFieldPolicy, listed, want *vmopv1.IntRange, cpu string) {
				a := status(vmopv1.UnlistedFieldPolicyDeny, listed, 20, 22)
				b := status(policy, nil, 20, 22)
				merged := &vmopv1.VirtualMachineClassInventory{}
				pkgvmclass.SetMergedInventoryStatus(merged, []pkgvmclass.ClassZones{
					{Name: "a", Zones: []vmopv1.VirtualMachineClassZoneStatus{a}},
					{Name: "b", Zones: []vmopv1.VirtualMachineClassZoneStatus{b}},
				}, []string{"zone-a"})
				z := merged.Status.Zones[0]
				Expect(z.Hardware.Version).To(Equal(want))
				Expect(intRangeString(z.CPU)).To(Equal(cpu))
			},
			Entry("under Allow", vmopv1.UnlistedFieldPolicyAllow, version(20, 20, 20), version(0, 20, 22), "1/4/768"),
			Entry("under Deny", vmopv1.UnlistedFieldPolicyDeny, version(22, 22, 22), version(20, 0, 22), "1/4/768"),
		)
	})

	It("never shows extraConfig", func() {
		class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
			ExtraConfig: &vmopv1.ExtraConfigListPolicy{},
		}
		zones := []pkgvmclass.Zone{{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}}}
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, zones)
		Expect(inv.Status.Zones[0].Advanced).To(BeNil())

		class.Spec.Advanced.VMXSwapEnabled = &vmopv1.BoolPolicy{Default: ptr.To(true)}
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, zones)
		Expect(inv.Status.Zones[0].Advanced).To(Equal(&vmopv1.VirtualMachineClassZoneAdvancedPolicy{
			VMXSwapEnabled: &vmopv1.BoolPolicy{Default: ptr.To(true)},
		}))
	})

	DescribeTable("shows the fields that only have a default", func(policy vmopv1.UnlistedFieldPolicy) {
		class.Spec.UnlistedFieldPolicy = policy
		class.Spec.Hardware.InstanceStorage = &vmopv1.InstanceStoragePolicy{
			Default: &vmopv1.InstanceStorage{StorageClass: "local"},
		}
		class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
			ChangeBlockTracking:           &vmopv1.ChangeBlockTrackingPolicy{Default: ptr.To(true)},
			BootDiskCapacity:              &vmopv1.BootDiskCapacityPolicy{Default: ptr.To(resource.MustParse("20Gi"))},
			DefaultVolumeProvisioningMode: &vmopv1.VolumeProvisioningModePolicy{Default: vmopv1.VolumeProvisioningModeThin},
		}
		class.Spec.BootOptions = &vmopv1.VirtualMachineClassBootOptionsPolicy{
			Firmware:  &vmopv1.FirmwarePolicy{Default: vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI},
			BootRetry: &vmopv1.BootRetryPolicy{},
		}
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		z := inv.Status.Zones[0]
		Expect(z.Hardware.InstanceStorage).To(Equal(class.Spec.Hardware.InstanceStorage))
		Expect(z.Advanced.ChangeBlockTracking).To(Equal(class.Spec.Advanced.ChangeBlockTracking))
		Expect(z.Advanced.BootDiskCapacity).To(Equal(class.Spec.Advanced.BootDiskCapacity))
		Expect(z.Advanced.DefaultVolumeProvisioningMode).To(Equal(class.Spec.Advanced.DefaultVolumeProvisioningMode))
		Expect(z.BootOptions).To(Equal(class.Spec.BootOptions))
		Expect(cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible).Status).
			To(Equal(metav1.ConditionTrue))
	},
		Entry("under Deny", vmopv1.UnlistedFieldPolicyDeny),
		Entry("under Allow", vmopv1.UnlistedFieldPolicyAllow),
	)

	It("copies sections with no zone limit", func() {
		class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			HotAddEnabled:          &vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(false)},
			ReservationLockedToMax: &vmopv1.BoolPolicy{Default: ptr.To(true)},
			Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
				NUMAFixedAutoAffinityEnabled: vmopv1.FixedClassBool(true),
			},
		}
		class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To("gold"), Allowed: &[]string{"gold"}}
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		z := inv.Status.Zones[0]
		Expect(z.CPUAdvanced).To(Equal(class.Spec.CPUAdvanced))
		Expect(z.ReservedProfileName).To(Equal(class.Spec.ReservedProfileName))
	})

	It("drops a zone that is gone", func() {
		inv.Status.Zones = []vmopv1.VirtualMachineClassZoneStatus{{Name: "old"}}
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, nil)
		Expect(inv.Status.Zones).To(BeNil())
		Expect(cond(inv.Status.Conditions, vmopv1.VirtualMachineClassConditionReady).Reason).
			To(Equal(vmopv1.VirtualMachineClassReasonZonesNotReady))
	})

	It("keeps the transition time of an unchanged condition", func() {
		class.Spec.CPU = irange("1", "2", "8")
		zones := []pkgvmclass.Zone{{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}}}
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, zones)

		old := metav1.NewTime(metav1.Now().Add(-3600e9))
		for i := range inv.Status.Zones[0].Conditions {
			inv.Status.Zones[0].Conditions[i].LastTransitionTime = old
		}
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, zones)
		for _, c := range inv.Status.Zones[0].Conditions {
			Expect(c.LastTransitionTime).To(Equal(old))
		}
	})

	It("moves an unchanged condition to the new generation", func() {
		class.Spec.CPU = irange("1", "2", "8")
		zones := []pkgvmclass.Zone{{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}}}
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, zones)

		inv.Generation = 4
		pkgvmclass.SetInventoryStatus(inv, &class.Spec, zones)
		Expect(inv.Status.ObservedGeneration).To(Equal(int64(4)))
		for _, c := range inv.Status.Conditions {
			Expect(c.ObservedGeneration).To(Equal(int64(4)), c.Type)
		}
		for _, c := range inv.Status.Zones[0].Conditions {
			Expect(c.ObservedGeneration).To(Equal(int64(4)), c.Type)
		}
	})
})

// zoneResult is a zone of an inventory with a Ready condition, and a Compatible
// one when reason or compatible is set.
func zoneResult(name string, ready, compatible bool, reason, message string) vmopv1.VirtualMachineClassZoneStatus {
	z := vmopv1.VirtualMachineClassZoneStatus{Name: name}
	if !ready {
		z.Conditions = []metav1.Condition{*pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionReady,
			vmopv1.VirtualMachineClassReasonResourcesNotAvailable, "not available")}
		return z
	}
	z.Conditions = []metav1.Condition{*pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionReady)}
	if compatible {
		z.Conditions = append(z.Conditions, *pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionCompatible))
	} else {
		z.Conditions = append(z.Conditions, *pkgcond.FalseCondition(
			vmopv1.VirtualMachineClassConditionCompatible, reason, "%s", message))
	}
	return z
}

var _ = Describe("Class status", Label(testlabels.API), func() {
	const (
		readyType      = vmopv1.VirtualMachineClassConditionReady
		compatibleType = vmopv1.VirtualMachineClassConditionCompatible
		narrowed       = vmopv1.VirtualMachineClassReasonNarrowed
		notCompliant   = vmopv1.VirtualMachineClassReasonNotCompliant
	)

	type zoneStatus = vmopv1.VirtualMachineClassZoneStatus

	var class *vmopv1.VirtualMachineClass

	BeforeEach(func() {
		class = &vmopv1.VirtualMachineClass{}
		class.Generation = 3
	})

	Context("SetClassStatus", func() {
		It("is compatible when every zone is", func() {
			pkgvmclass.SetClassStatus(class, []zoneStatus{
				zoneResult("zone-a", true, true, "", ""), zoneResult("zone-b", true, true, "", ""),
			})
			Expect(class.Status.ObservedGeneration).To(Equal(int64(3)))
			Expect(cond(class.Status.Conditions, readyType).Status).To(Equal(metav1.ConditionTrue))
			c := cond(class.Status.Conditions, compatibleType)
			Expect(c.Status).To(Equal(metav1.ConditionTrue))
			Expect(c.ObservedGeneration).To(Equal(int64(3)))
		})

		It("names each zone that is not compatible", func() {
			pkgvmclass.SetClassStatus(class, []zoneStatus{
				zoneResult("zone-a", true, true, "", ""),
				zoneResult("zone-b", true, false, narrowed, "cpu: max 128 narrowed to 64"),
			})
			Expect(cond(class.Status.Conditions, readyType).Status).To(Equal(metav1.ConditionTrue))
			c := cond(class.Status.Conditions, compatibleType)
			Expect(c.Status).To(Equal(metav1.ConditionFalse))
			Expect(c.Reason).To(Equal(narrowed))
			Expect(c.Message).To(Equal("zone-b: cpu: max 128 narrowed to 64"))
		})

		DescribeTable("prefers NotCompliant over Narrowed", func(first, second string) {
			pkgvmclass.SetClassStatus(class, []zoneStatus{
				zoneResult("zone-a", true, false, first, "x"),
				zoneResult("zone-b", true, false, second, "y"),
			})
			c := cond(class.Status.Conditions, compatibleType)
			Expect(c.Reason).To(Equal(notCompliant))
			Expect(c.Message).To(Equal("zone-a: x; zone-b: y"))
		},
			Entry("when it is first", notCompliant, narrowed),
			Entry("when it is last", narrowed, notCompliant),
		)

		It("ignores the compatibility of a zone that is not ready", func() {
			pkgvmclass.SetClassStatus(class, []zoneStatus{
				zoneResult("zone-a", true, true, "", ""), zoneResult("zone-b", false, false, "", ""),
			})
			c := cond(class.Status.Conditions, readyType)
			Expect(c.Status).To(Equal(metav1.ConditionFalse))
			Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonZonesNotReady))
			Expect(c.Message).To(ContainSubstring("zone-b"))
			Expect(c.Message).ToNot(ContainSubstring("zone-a"))
			Expect(cond(class.Status.Conditions, compatibleType).Status).To(Equal(metav1.ConditionTrue))
		})

		It("is not ready when it has no zones", func() {
			pkgvmclass.SetClassStatus(class, []zoneStatus{zoneResult("zone-a", true, true, "", "")})
			pkgvmclass.SetClassStatus(class, nil)
			c := cond(class.Status.Conditions, readyType)
			Expect(c.Status).To(Equal(metav1.ConditionFalse))
			Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonZonesNotReady))
			Expect(c.Message).To(Equal("there are no zones"))
			Expect(cond(class.Status.Conditions, compatibleType)).To(BeNil())
		})

		It("removes Compatible when no zone is ready", func() {
			pkgvmclass.SetClassStatus(class, []zoneStatus{zoneResult("zone-a", true, true, "", "")})
			pkgvmclass.SetClassStatus(class, []zoneStatus{zoneResult("zone-a", false, false, "", "")})
			Expect(cond(class.Status.Conditions, compatibleType)).To(BeNil())
		})
	})

	It("SetEvaluationFailed keeps Compatible and observedGeneration", func() {
		pkgvmclass.SetClassStatus(class, []zoneStatus{zoneResult("zone-a", true, true, "", "")})
		class.Generation = 4
		pkgvmclass.SetEvaluationFailed(class)
		Expect(class.Status.ObservedGeneration).To(Equal(int64(3)))
		c := cond(class.Status.Conditions, readyType)
		Expect(c.Status).To(Equal(metav1.ConditionFalse))
		Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonEvaluationFailed))
		Expect(c.Message).To(Equal("the class cannot be evaluated, retrying"))
		Expect(c.ObservedGeneration).To(Equal(int64(4)))
		Expect(cond(class.Status.Conditions, compatibleType).ObservedGeneration).To(Equal(int64(3)))
	})

	It("ClassID returns the id, or the name of a class with no id", func() {
		class.Name = "small"
		Expect(pkgvmclass.ClassID(class)).To(Equal("small"))
		class.Spec.ExternalID = "small-id"
		Expect(pkgvmclass.ClassID(class)).To(Equal("small-id"))
	})

	It("SetNotEvaluated removes Compatible", func() {
		pkgvmclass.SetClassStatus(class, []zoneStatus{zoneResult("zone-a", true, true, "", "")})
		pkgvmclass.SetNotEvaluated(class)
		Expect(cond(class.Status.Conditions, readyType).Reason).To(Equal(vmopv1.VirtualMachineClassReasonNotEvaluated))
		Expect(cond(class.Status.Conditions, compatibleType)).To(BeNil())
	})

	It("SelectZones returns the named zones, and one that is not ready for a missing zone", func() {
		out := pkgvmclass.SelectZones([]zoneStatus{
			zoneResult("zone-a", true, true, "", ""), zoneResult("zone-b", true, true, "", ""),
		}, []string{"zone-c", "zone-b", "zone-b"})
		Expect(out).To(HaveLen(2))
		Expect(out[0].Name).To(Equal("zone-b"))
		Expect(cond(out[0].Conditions, readyType).Status).To(Equal(metav1.ConditionTrue))
		Expect(out[1].Name).To(Equal("zone-c"))
		Expect(cond(out[1].Conditions, readyType).Status).To(Equal(metav1.ConditionFalse))
	})
})

var _ = Describe("SetMergedInventoryStatus", Label(testlabels.API), func() {
	type (
		zoneStatus = vmopv1.VirtualMachineClassZoneStatus
		resolvedT  = vmopv1.VGPUDeviceResolvedAllowed
	)

	count := func(lo, hi int32) *vmopv1.CountRange {
		c := &vmopv1.CountRange{}
		if lo >= 0 {
			c.Min = &lo
		}
		if hi >= 0 {
			c.Max = &hi
		}
		return c
	}

	// merged merges one zone of each class, and checks that the order of the
	// classes does not change the result.
	merged := func(sections ...zoneStatus) zoneStatus {
		GinkgoHelper()
		classes := make([]pkgvmclass.ClassZones, len(sections))
		for i, s := range sections {
			z := zoneResult("zone-a", true, true, "", "")
			s.Name, s.Conditions = z.Name, z.Conditions
			classes[i] = pkgvmclass.ClassZones{Name: string(rune('a' + i)), Zones: []zoneStatus{s}}
		}
		inv := &vmopv1.VirtualMachineClassInventory{}
		pkgvmclass.SetMergedInventoryStatus(inv, classes, []string{"zone-a"})

		reversed := &vmopv1.VirtualMachineClassInventory{}
		for i, j := 0, len(classes)-1; i < j; i, j = i+1, j-1 {
			classes[i], classes[j] = classes[j], classes[i]
		}
		pkgvmclass.SetMergedInventoryStatus(reversed, classes, []string{"zone-a"})

		Expect(inv.Status.Zones).To(HaveLen(1))
		out, rev := inv.Status.Zones[0], reversed.Status.Zones[0]
		Expect(cond(out.Conditions, vmopv1.VirtualMachineClassConditionCompatible)).To(BeNil())
		out.Name, out.Conditions, rev.Name, rev.Conditions = "", nil, "", nil
		Expect(rev).To(Equal(out))
		return out
	}

	DescribeTable("ranges", func(a, b *vmopv1.ResourceQuantityRange, want string) {
		out := merged(zoneStatus{Memory: a}, zoneStatus{Memory: b})
		Expect(rangeString(out.Memory)).To(Equal(want))
	},
		Entry("take the smallest min and the largest max", qrange("2", "4", "8"), qrange("4", "4", "16"), "2/4/16"),
		Entry("have no default when the defaults are different", qrange("2", "4", "8"), qrange("4", "8", "16"), "2/-/16"),
		Entry("have no default when a class has none", qrange("2", "4", "8"), qrange("", "", ""), "-/-/-"),
		Entry("are open where a class is", qrange("2", "4", ""), qrange("", "4", "16"), "-/4/-"),
		Entry("cover the gap between classes", qrange("2", "2", "4"), qrange("8", "8", "16"), "2/-/16"),
		Entry("compare values, not text", qrange("1Gi", "2Gi", "4Gi"), qrange("1024Mi", "2048Mi", "4096Mi"), "1Gi/2Gi/4Gi"),
		Entry("ignore a class that omits the field", qrange("2", "4", "8"), nil, "2/4/8"),
	)

	It("omits what every class omits", func() {
		Expect(merged(zoneStatus{}, zoneStatus{})).To(Equal(zoneStatus{}))
	})

	It("shows the policy of a single class as is", func() {
		in := zoneStatus{
			CPU:         irange("1", "2", "4"),
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: &vmopv1.BoolPolicy{}},
			ReservedProfileName: &vmopv1.EnumPolicy{
				Default: ptr.To("gold"), Allowed: &[]string{"gold"}, Required: ptr.To(true),
			},
		}
		Expect(merged(in)).To(Equal(in))
	})

	DescribeTable("booleans", func(a, b, want vmopv1.BoolPolicy) {
		out := merged(
			zoneStatus{CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: &a}},
			zoneStatus{CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: &b}})
		Expect(*out.CPUAdvanced.HotAddEnabled).To(Equal(want))
	},
		Entry("are true and open when the fixed values are different",
			*vmopv1.FixedClassBool(true), *vmopv1.FixedClassBool(false),
			vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(true)}),
		Entry("stay fixed when every class fixes the same value",
			*vmopv1.FixedClassBool(false), *vmopv1.FixedClassBool(false), *vmopv1.FixedClassBool(false)),
		Entry("are open when one class permits an override",
			*vmopv1.FixedClassBool(true), vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(true)},
			vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(true)}),
		Entry("are open when override is not set, which permits it",
			*vmopv1.FixedClassBool(false), vmopv1.BoolPolicy{},
			vmopv1.BoolPolicy{AllowOverride: ptr.To(true)}),
		Entry("are true when one class has true and the other has no default",
			vmopv1.BoolPolicy{Default: ptr.To(true)}, vmopv1.BoolPolicy{},
			vmopv1.BoolPolicy{Default: ptr.To(true)}),
	)

	DescribeTable("enums", func(a, b, want vmopv1.EnumPolicy) {
		out := merged(zoneStatus{ReservedProfileName: &a}, zoneStatus{ReservedProfileName: &b})
		Expect(out.ReservedProfileName.Default).To(Equal(want.Default))
		Expect(out.ReservedProfileName.Required).To(Equal(want.Required))
		if want.Allowed == nil {
			Expect(out.ReservedProfileName.Allowed).To(BeNil())
		} else {
			Expect(*out.ReservedProfileName.Allowed).To(ConsistOf(*want.Allowed))
		}
	},
		Entry("take every allowed value once",
			vmopv1.EnumPolicy{Default: ptr.To("x"), Allowed: &[]string{"x", "y"}},
			vmopv1.EnumPolicy{Default: ptr.To("x"), Allowed: &[]string{"x", "z"}},
			vmopv1.EnumPolicy{Default: ptr.To("x"), Allowed: &[]string{"x", "y", "z"}}),
		Entry("have no default when the defaults are different",
			vmopv1.EnumPolicy{Default: ptr.To("x"), Allowed: &[]string{"x"}},
			vmopv1.EnumPolicy{Default: ptr.To("y"), Allowed: &[]string{"y"}},
			vmopv1.EnumPolicy{Allowed: &[]string{"x", "y"}}),
		Entry("permit any value when a class does",
			vmopv1.EnumPolicy{Allowed: &[]string{}}, vmopv1.EnumPolicy{}, vmopv1.EnumPolicy{}),
		Entry("are required only when every class requires a value",
			vmopv1.EnumPolicy{Required: ptr.To(true)}, vmopv1.EnumPolicy{Required: ptr.To(true)},
			vmopv1.EnumPolicy{Required: ptr.To(true)}),
		Entry("are not required when one class does not require a value",
			vmopv1.EnumPolicy{Required: ptr.To(true)}, vmopv1.EnumPolicy{}, vmopv1.EnumPolicy{}),
	)

	Context("a class that omits a field another class requires", func() {
		const none = -1
		required := func() *vmopv1.EnumPolicy {
			return &vmopv1.EnumPolicy{Default: ptr.To("a"), Allowed: &[]string{"a"}, Required: ptr.To(true)}
		}
		optional := &vmopv1.EnumPolicy{Default: ptr.To("a"), Allowed: &[]string{"a"}}

		DescribeTable("drops the requirement and keeps the rest", func(in, want zoneStatus) {
			Expect(merged(in, zoneStatus{})).To(Equal(want))
			By("keeping it when every class has it")
			Expect(merged(in, in)).To(Equal(in))
		},
			Entry("reservedProfileName",
				zoneStatus{ReservedProfileName: required()}, zoneStatus{ReservedProfileName: optional}),
			Entry("latencySensitivity",
				zoneStatus{CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{LatencySensitivity: required()}},
				zoneStatus{CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{LatencySensitivity: optional}}),
			Entry("vGPUs",
				zoneStatus{Hardware: &vmopv1.VirtualMachineClassZoneHardware{VGPUs: &vmopv1.VGPUDeviceResolvedListPolicy{
					Count: count(1, 1), Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "a"}},
					Allowed: &[]resolvedT{{ProfileNames: []string{"a"}, Count: count(1, 1)}},
				}}},
				zoneStatus{Hardware: &vmopv1.VirtualMachineClassZoneHardware{VGPUs: &vmopv1.VGPUDeviceResolvedListPolicy{
					Count: count(none, 1), Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "a"}},
					Allowed: &[]resolvedT{{ProfileNames: []string{"a"}, Count: count(none, 1)}},
				}}}),
			Entry("dynamicDirectPathIODevices",
				zoneStatus{Hardware: &vmopv1.VirtualMachineClassZoneHardware{
					DynamicDirectPathIODevices: &vmopv1.DynamicDirectPathIODeviceResolvedListPolicy{
						Count: count(1, none),
						Allowed: &[]vmopv1.DynamicDirectPathIODeviceResolvedAllowed{{
							Devices: []vmopv1.DynamicDirectPathIODeviceMatcher{{VendorID: ptr.To[int64](1), DeviceID: ptr.To[int64](2)}},
							Count:   count(1, 2),
						}},
					}}},
				zoneStatus{Hardware: &vmopv1.VirtualMachineClassZoneHardware{
					DynamicDirectPathIODevices: &vmopv1.DynamicDirectPathIODeviceResolvedListPolicy{
						Allowed: &[]vmopv1.DynamicDirectPathIODeviceResolvedAllowed{{
							Devices: []vmopv1.DynamicDirectPathIODeviceMatcher{{VendorID: ptr.To[int64](1), DeviceID: ptr.To[int64](2)}},
							Count:   count(none, 2),
						}},
					}}}),
			Entry("network.interfaces",
				zoneStatus{Network: &vmopv1.VirtualMachineClassNetwork{
					Interfaces: &vmopv1.NetworkInterfaceListPolicy{Count: count(2, 4)}}},
				zoneStatus{Network: &vmopv1.VirtualMachineClassNetwork{
					Interfaces: &vmopv1.NetworkInterfaceListPolicy{Count: count(none, 4)}}}),
			Entry("pnumaNodeAffinity",
				zoneStatus{Advanced: &vmopv1.VirtualMachineClassZoneAdvancedPolicy{
					PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Count: count(1, none), Allowed: &[]int32{0, 1}}}},
				zoneStatus{Advanced: &vmopv1.VirtualMachineClassZoneAdvancedPolicy{
					PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1}}}}),
		)

		It("counts a class that has the section but not the field", func() {
			out := merged(
				zoneStatus{CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{LatencySensitivity: required()}},
				zoneStatus{CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: &vmopv1.BoolPolicy{}}})
			Expect(out.CPUAdvanced.LatencySensitivity).To(Equal(optional))
		})
	})

	It("permits any value when the union has more items than the schema permits", func() {
		list := func(prefix string, n int) zoneStatus {
			allowed := make([]string, n)
			for i := range allowed {
				allowed[i] = fmt.Sprintf("%s-%d", prefix, i)
			}
			return zoneStatus{ReservedProfileName: &vmopv1.EnumPolicy{Default: &allowed[0], Allowed: &allowed}}
		}
		Expect(*merged(list("x", 128), list("y", 128)).ReservedProfileName.Allowed).To(HaveLen(256))
		Expect(merged(list("x", 128), list("y", 129)).ReservedProfileName.Allowed).To(BeNil())
	})

	Context("resources", func() {
		freq := func(def string) *vmopv1.CPUFrequencyRange {
			return &vmopv1.CPUFrequencyRange{Default: mhz(def)}
		}

		It("compares CPU frequencies in MHz", func() {
			in := func(lo, def, hi string) zoneStatus {
				return zoneStatus{Resources: &vmopv1.VirtualMachineClassResources{
					Requests: vmopv1.VirtualMachineClassResourcePolicy{
						CPUFrequency: &vmopv1.CPUFrequencyRange{Min: mhz(lo), Default: mhz(def), Max: mhz(hi)},
					}}}
			}
			out := merged(in("900MHz", "2GHz", "3GHz"), in("1GHz", "2GHz", "10GHz")).Resources.Requests.CPUFrequency
			Expect(out).To(Equal(&vmopv1.CPUFrequencyRange{Min: mhz("900MHz"), Default: mhz("2GHz"), Max: mhz("10GHz")}))
		})

		It("drops request and limit defaults of different classes that conflict", func() {
			out := merged(
				zoneStatus{Resources: &vmopv1.VirtualMachineClassResources{
					Requests: vmopv1.VirtualMachineClassResourcePolicy{CPUFrequency: freq("4GHz"), Memory: qrange("", "8Gi", "")},
				}},
				zoneStatus{Resources: &vmopv1.VirtualMachineClassResources{
					Limits: vmopv1.VirtualMachineClassResourcePolicy{CPUFrequency: freq("2GHz"), Memory: qrange("", "4Gi", "")},
				}}).Resources
			Expect(out.Requests.CPUFrequency.Default).To(BeNil())
			Expect(out.Limits.CPUFrequency.Default).To(BeNil())
			Expect(out.Requests.Memory.Default).To(BeNil())
			Expect(out.Limits.Memory.Default).To(BeNil())
		})
	})

	It("can have a vNUMA default with no cores per socket default", func() {
		in := func(cores int32) zoneStatus {
			return zoneStatus{CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
					CoresPerSocket: vmopv1.FixedClassInt(cores), VNUMANodeCount: vmopv1.FixedClassInt(2),
				}}}
		}
		out := merged(in(2), in(4)).CPUAdvanced.Topology
		Expect(out.VNUMANodeCount).To(Equal(vmopv1.FixedClassInt(2)))
		Expect(out.CoresPerSocket).To(Equal(&vmopv1.IntRange{Min: ptr.To[int32](2), Max: ptr.To[int32](4)}))
	})

	DescribeTable("integer lists permit a value when a class does", func(a, b, want vmopv1.Int32ListPolicy) {
		in := func(p vmopv1.Int32ListPolicy) zoneStatus {
			return zoneStatus{Advanced: &vmopv1.VirtualMachineClassZoneAdvancedPolicy{PNUMANodeAffinity: &p}}
		}
		out := *merged(in(a), in(b)).Advanced.PNUMANodeAffinity
		if out.Allowed != nil {
			slices.Sort(*out.Allowed)
		}
		Expect(out).To(Equal(want))
	},
		Entry("with the same count and default",
			vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1}, Count: count(1, 2), Default: &[]int32{0}},
			vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 2}, Count: count(1, 2), Default: &[]int32{0}},
			vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1, 2}, Count: count(1, 2), Default: &[]int32{0}}),
		Entry("without an allowed value that no class permits",
			vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1, 2}, Denied: []int32{2}},
			vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1}},
			vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1}}),
		Entry("and deny a value that one class denies and the other does not allow",
			vmopv1.Int32ListPolicy{Denied: []int32{3, 2, 1}},
			vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1}},
			vmopv1.Int32ListPolicy{Denied: []int32{2, 3}}),
		Entry("and deny a value that both deny",
			vmopv1.Int32ListPolicy{Denied: []int32{7, 8}},
			vmopv1.Int32ListPolicy{Denied: []int32{8, 9}},
			vmopv1.Int32ListPolicy{Denied: []int32{8}}),
	)

	It("merges the network interface count and keeps an equal default", func() {
		in := func(c *vmopv1.CountRange) zoneStatus {
			return zoneStatus{Network: &vmopv1.VirtualMachineClassNetwork{
				Interfaces: &vmopv1.NetworkInterfaceListPolicy{
					Count:   c,
					Default: []vmopv1.VirtualMachineNetworkInterfaceTemplate{{Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3}},
				}}}
		}
		out := merged(in(count(1, 2)), in(count(0, 4))).Network.Interfaces
		Expect(out.Count).To(Equal(count(0, 4)))
		Expect(out.Default).To(HaveLen(1))
		Expect(merged(in(count(1, 2)), in(nil)).Network.Interfaces.Count).To(BeNil())
	})

	It("merges the CPU reservation lock and the NUMA affinity booleans", func() {
		in := func(v bool) zoneStatus {
			return zoneStatus{CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				ReservationLockedToMax: vmopv1.FixedClassBool(v),
				Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
					NUMAFixedAutoAffinityEnabled: vmopv1.FixedClassBool(v),
				}}}
		}
		open := &vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(true)}
		out := merged(in(true), in(false)).CPUAdvanced
		Expect(out.ReservationLockedToMax).To(Equal(open))
		Expect(out.Topology.NUMAFixedAutoAffinityEnabled).To(Equal(open))
	})

	Context("fields that only have a default", func() {
		advanced := func(cbt *bool, capacity string, mode vmopv1.VolumeProvisioningMode) zoneStatus {
			return zoneStatus{Advanced: &vmopv1.VirtualMachineClassZoneAdvancedPolicy{
				ChangeBlockTracking:           &vmopv1.ChangeBlockTrackingPolicy{Default: cbt},
				BootDiskCapacity:              &vmopv1.BootDiskCapacityPolicy{Default: ptr.To(resource.MustParse(capacity))},
				DefaultVolumeProvisioningMode: &vmopv1.VolumeProvisioningModePolicy{Default: mode},
			}}
		}
		boot := func(retry vmopv1.VirtualMachineBootOptionsBootRetry, delay time.Duration) zoneStatus {
			b := &vmopv1.VirtualMachineClassBootOptionsPolicy{
				Firmware:  &vmopv1.FirmwarePolicy{Default: vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI},
				BootRetry: &vmopv1.BootRetryPolicy{Default: retry},
			}
			if delay > 0 {
				b.BootRetryDelay = &vmopv1.BootRetryDelayPolicy{Default: &metav1.Duration{Duration: delay}}
			}
			return zoneStatus{BootOptions: b}
		}

		It("keeps equal defaults, compared by value", func() {
			out := merged(
				advanced(ptr.To(false), "1Gi", vmopv1.VolumeProvisioningModeThin),
				advanced(ptr.To(false), "1024Mi", vmopv1.VolumeProvisioningModeThin)).Advanced
			Expect(out.ChangeBlockTracking.Default).To(HaveValue(BeFalse()))
			Expect(out.BootDiskCapacity.Default.Cmp(resource.MustParse("1Gi"))).To(BeZero())
			Expect(out.DefaultVolumeProvisioningMode.Default).To(Equal(vmopv1.VolumeProvisioningModeThin))
		})

		It("has no default where the defaults are different, except true for a boolean", func() {
			out := merged(
				advanced(ptr.To(true), "1Gi", vmopv1.VolumeProvisioningModeThin),
				advanced(ptr.To(false), "2Gi", vmopv1.VolumeProvisioningModeThick)).Advanced
			Expect(out.ChangeBlockTracking.Default).To(HaveValue(BeTrue()))
			Expect(out.BootDiskCapacity).To(Equal(&vmopv1.BootDiskCapacityPolicy{}))
			Expect(out.DefaultVolumeProvisioningMode).To(Equal(&vmopv1.VolumeProvisioningModePolicy{}))
		})

		It("keeps the retry delay only with a retry default of Enabled", func() {
			const (
				enabled  = vmopv1.VirtualMachineBootOptionsBootRetryEnabled
				disabled = vmopv1.VirtualMachineBootOptionsBootRetryDisabled
			)
			out := merged(boot(enabled, 10*time.Second), boot(enabled, 0)).BootOptions
			Expect(out.Firmware.Default).To(Equal(vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI))
			Expect(out.BootRetry.Default).To(Equal(enabled))
			Expect(out.BootRetryDelay.Default.Duration).To(Equal(10 * time.Second))

			out = merged(boot(enabled, 10*time.Second), boot(disabled, 0)).BootOptions
			Expect(out.BootRetry).To(Equal(&vmopv1.BootRetryPolicy{}))
			Expect(out.BootRetryDelay).To(Equal(&vmopv1.BootRetryDelayPolicy{}))
		})
	})

	It("shows instance storage only when it is the same", func() {
		in := func(class string) zoneStatus {
			return zoneStatus{Hardware: &vmopv1.VirtualMachineClassZoneHardware{
				InstanceStorage: &vmopv1.InstanceStoragePolicy{
					Default: &vmopv1.InstanceStorage{StorageClass: class},
				},
			}}
		}
		Expect(merged(in("x"), in("x")).Hardware.InstanceStorage.Default.StorageClass).To(Equal("x"))
		Expect(merged(in("x"), in("y")).Hardware).To(BeNil())
	})

	Context("device lists", func() {
		vgpus := func(c *vmopv1.CountRange, def []vmopv1.VGPUDevice, allowed ...resolvedT) zoneStatus {
			return zoneStatus{Hardware: &vmopv1.VirtualMachineClassZoneHardware{
				VGPUs: &vmopv1.VGPUDeviceResolvedListPolicy{Count: c, Default: def, Allowed: &allowed},
			}}
		}
		entry := func(c *vmopv1.CountRange, names ...string) resolvedT {
			return resolvedT{ProfileNames: names, Count: c}
		}

		It("has each profile in one entry, with the count of the classes that permit it", func() {
			out := merged(
				vgpus(count(-1, 2), nil, entry(count(1, 1), "a", "b")),
				vgpus(count(-1, 4), nil, entry(count(1, 3), "b", "c")),
			).Hardware.VGPUs
			Expect(out.Count).To(Equal(count(-1, 4)))
			Expect(*out.Allowed).To(ConsistOf(
				entry(count(-1, 1), "a"), entry(count(-1, 3), "b"), entry(count(-1, 3), "c")))
		})

		It("keeps the min when every class has the same entry", func() {
			out := merged(
				vgpus(nil, nil, entry(count(1, 1), "a", "b")),
				vgpus(nil, nil, entry(count(2, 3), "a", "b")),
			).Hardware.VGPUs
			Expect(*out.Allowed).To(Equal([]resolvedT{entry(count(1, 3), "a", "b")}))
		})

		It("has no count for an entry that is open in one class", func() {
			out := merged(
				vgpus(nil, nil, entry(count(1, 1), "a")), vgpus(nil, nil, entry(nil, "a")),
			).Hardware.VGPUs
			Expect(*out.Allowed).To(Equal([]resolvedT{entry(nil, "a")}))
		})

		It("fixes unified virtual memory only when every class fixes the same value", func() {
			uvm := func(p *vmopv1.BoolPolicy) zoneStatus {
				return vgpus(nil, nil, resolvedT{ProfileNames: []string{"a"}, EnableUVM: p})
			}
			get := func(a, b *vmopv1.BoolPolicy) *vmopv1.BoolPolicy {
				GinkgoHelper()
				allowed := *merged(uvm(a), uvm(b)).Hardware.VGPUs.Allowed
				Expect(allowed).To(HaveLen(1))
				return allowed[0].EnableUVM
			}
			fixed := vmopv1.FixedClassBool(true)
			Expect(get(nil, nil)).To(BeNil())
			Expect(get(fixed, fixed)).To(Equal(fixed))
			By("treating an entry with no policy as open")
			Expect(get(fixed, nil)).To(Equal(&vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(true)}))
		})

		It("has no allowed list when it has more entries than the schema permits", func() {
			in := func(prefix string) zoneStatus {
				entries := make([]resolvedT, 129)
				for i := range entries {
					entries[i] = entry(nil, fmt.Sprintf("%s-%d", prefix, i))
				}
				return vgpus(nil, nil, entries...)
			}
			Expect(*merged(in("a"), in("a")).Hardware.VGPUs.Allowed).To(HaveLen(129))
			Expect(merged(in("a"), in("b")).Hardware.VGPUs.Allowed).To(BeNil())
		})

		It("keeps the default only when it is the same", func() {
			def := func(p string) []vmopv1.VGPUDevice { return []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: p}} }
			a := entry(nil, "a", "b")
			Expect(merged(vgpus(nil, def("a"), a), vgpus(nil, def("a"), a)).Hardware.VGPUs.Default).To(Equal(def("a")))
			Expect(merged(vgpus(nil, def("a"), a), vgpus(nil, def("b"), a)).Hardware.VGPUs.Default).To(BeEmpty())
			Expect(merged(vgpus(nil, def("a"), a), vgpus(nil, nil, a)).Hardware.VGPUs.Default).To(BeEmpty())
		})

		It("merges DirectPath I/O devices the same way", func() {
			in := func(ids ...int64) zoneStatus {
				var devices []vmopv1.DynamicDirectPathIODeviceMatcher
				for _, id := range ids {
					devices = append(devices, vmopv1.DynamicDirectPathIODeviceMatcher{VendorID: ptr.To[int64](1), DeviceID: ptr.To(id)})
				}
				return zoneStatus{Hardware: &vmopv1.VirtualMachineClassZoneHardware{
					DynamicDirectPathIODevices: &vmopv1.DynamicDirectPathIODeviceResolvedListPolicy{
						Allowed: &[]vmopv1.DynamicDirectPathIODeviceResolvedAllowed{{Devices: devices}},
					}}}
			}
			var ids []int64
			for _, e := range *merged(in(1, 2), in(2, 3)).Hardware.DynamicDirectPathIODevices.Allowed {
				for _, d := range e.Devices {
					ids = append(ids, *d.DeviceID)
				}
			}
			Expect(ids).To(ConsistOf(int64(1), int64(2), int64(3)))
		})
	})

	Context("zones", func() {
		var inv *vmopv1.VirtualMachineClassInventory

		BeforeEach(func() {
			inv = &vmopv1.VirtualMachineClassInventory{}
			inv.Generation = 2
		})

		It("has only the named zones, and names the classes a zone does not have", func() {
			a, b := zoneResult("zone-a", true, true, "", ""), zoneResult("zone-b", true, true, "", "")
			a.CPU, b.CPU = irange("1", "2", "4"), irange("1", "2", "8")
			pkgvmclass.SetMergedInventoryStatus(inv, []pkgvmclass.ClassZones{
				{Name: "cl1", Zones: []zoneStatus{a, b, zoneResult("zone-z", true, true, "", "")}},
				{Name: "cl2"},
			}, []string{"zone-b", "zone-a"})

			Expect(inv.Status.ObservedGeneration).To(Equal(int64(2)))
			Expect(pkgcond.Conditions(inv.Status.Conditions).IsTrue(vmopv1.VirtualMachineClassConditionReady)).To(BeTrue())
			Expect(inv.Status.Zones).To(HaveLen(2))
			Expect(inv.Status.Zones[0].Name).To(Equal("zone-a"))
			Expect(intRangeString(inv.Status.Zones[0].CPU)).To(Equal("1/2/4"))
			Expect(intRangeString(inv.Status.Zones[1].CPU)).To(Equal("1/2/8"))
			c := cond(inv.Status.Zones[0].Conditions, vmopv1.VirtualMachineClassConditionReady)
			Expect(c.Status).To(Equal(metav1.ConditionTrue))
			Expect(c.Message).To(Equal("classes not available in the zone: cl2"))
		})

		It("is not ready when no class is available in a zone", func() {
			pkgvmclass.SetMergedInventoryStatus(inv, []pkgvmclass.ClassZones{
				{Name: "cl1", Zones: []zoneStatus{zoneResult("zone-a", false, false, "", "")}},
			}, []string{"zone-a"})
			Expect(cond(inv.Status.Zones[0].Conditions, vmopv1.VirtualMachineClassConditionReady).Reason).
				To(Equal(vmopv1.VirtualMachineClassReasonNoClassAvailable))
			Expect(cond(inv.Status.Conditions, vmopv1.VirtualMachineClassConditionReady).Reason).
				To(Equal(vmopv1.VirtualMachineClassReasonZonesNotReady))
		})

		It("is not ready when there are no zones", func() {
			pkgvmclass.SetMergedInventoryStatus(inv, []pkgvmclass.ClassZones{{Name: "cl1"}}, nil)
			c := cond(inv.Status.Conditions, vmopv1.VirtualMachineClassConditionReady)
			Expect(c.Status).To(Equal(metav1.ConditionFalse))
			Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonZonesNotReady))
			Expect(c.Message).To(Equal("there are no zones"))
		})

		It("does not change when nothing changed", func() {
			classes := []pkgvmclass.ClassZones{{Name: "cl1", Zones: []zoneStatus{zoneResult("zone-a", true, true, "", "")}}}
			pkgvmclass.SetMergedInventoryStatus(inv, classes, []string{"zone-a"})
			first := inv.DeepCopy()
			pkgvmclass.SetMergedInventoryStatus(inv, classes, []string{"zone-a"})
			Expect(inv).To(Equal(first))
		})
	})
})

// This checks the main property of the merge on random classes: a VM that one
// of the classes permits is permitted by the merge. For a single value, the
// opposite is also true: the merge permits no value that every class rejects.
var _ = Describe("SetMergedInventoryStatus with random classes", Label(testlabels.API), func() {
	type zoneStatus = vmopv1.VirtualMachineClassZoneStatus

	var r *rand.Rand

	chance := func() bool { return r.Intn(2) == 0 }
	randomCount := func() *vmopv1.CountRange {
		if chance() {
			return nil
		}
		c := &vmopv1.CountRange{}
		lo := int32(r.Intn(3))
		if chance() {
			c.Min = &lo
		}
		if chance() {
			c.Max = ptr.To(lo + int32(r.Intn(3)))
		}
		return c
	}
	randomValues := func() []int32 {
		return slices.DeleteFunc([]int32{0, 1, 2}, func(int32) bool { return chance() })
	}
	randomEnum := func() *vmopv1.EnumPolicy {
		p := &vmopv1.EnumPolicy{}
		if chance() {
			p.Allowed = &[]string{}
			for _, v := range randomValues() {
				*p.Allowed = append(*p.Allowed, fmt.Sprintf("p%d", v))
			}
		}
		if chance() {
			p.Required = ptr.To(true)
		}
		return p
	}
	randomClass := func() *vmopv1.VirtualMachineClassSpec {
		spec := &vmopv1.VirtualMachineClassSpec{UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyDeny}
		if chance() {
			p := &vmopv1.VGPUDeviceListPolicy{Count: randomCount()}
			if chance() {
				p.Allowed = &[]vmopv1.VGPUDeviceAllowed{}
				for range r.Intn(3) {
					pattern := []string{"p0", "p1", "p2", "p[01]", "p[12]", "p*"}[r.Intn(6)]
					*p.Allowed = append(*p.Allowed, vmopv1.VGPUDeviceAllowed{
						VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: &pattern}, Count: randomCount()})
				}
			}
			for _, v := range randomValues() {
				p.Denied = append(p.Denied, vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To(fmt.Sprintf("p%d", v))})
			}
			spec.Hardware.VGPUs = p
		}
		if chance() {
			p := &vmopv1.DynamicDirectPathIODeviceListPolicy{Count: randomCount()}
			if chance() {
				p.Allowed = &[]vmopv1.DynamicDirectPathIODeviceAllowed{}
				for _, v := range randomValues() {
					*p.Allowed = append(*p.Allowed, vmopv1.DynamicDirectPathIODeviceAllowed{
						DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{
							VendorID: ptr.To[int64](1), DeviceID: ptr.To(int64(v))},
						Count: randomCount()})
				}
			}
			spec.Hardware.DynamicDirectPathIODevices = p
		}
		if chance() {
			p := &vmopv1.Int32ListPolicy{Count: randomCount(), Denied: randomValues()}
			if chance() {
				p.Allowed = ptr.To(randomValues())
			}
			spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{PNUMANodeAffinity: p}
		}
		if chance() {
			spec.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{Count: randomCount()}
		}
		if chance() {
			spec.ReservedProfileName = randomEnum()
		}
		if chance() {
			spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{}
			if chance() {
				spec.CPUAdvanced.LatencySensitivity = randomEnum()
			}
		}
		return spec
	}

	fits := func(c *vmopv1.CountRange, n int) bool {
		return c == nil || (c.Min == nil || n >= int(*c.Min)) && (c.Max == nil || n <= int(*c.Max))
	}
	// listPermits checks the devices of a VM against a resolved policy. The
	// values and counts of an allowed entry have the same index.
	listPermits := func(count *vmopv1.CountRange, values [][]string, counts []*vmopv1.CountRange, vm []string) bool {
		used := make([]int, len(values))
		for _, d := range vm {
			i := slices.IndexFunc(values, func(names []string) bool { return slices.Contains(names, d) })
			if i < 0 {
				return false
			}
			used[i]++
		}
		for i, c := range counts {
			if !fits(c, used[i]) {
				return false
			}
		}
		return fits(count, len(vm))
	}
	enumPermits := func(p *vmopv1.EnumPolicy, v string) bool {
		if p == nil || v == "" {
			return v == "" && (p == nil || !ptr.Deref(p.Required))
		}
		return p.Allowed == nil || slices.Contains(*p.Allowed, v)
	}

	vgpus := func(z *zoneStatus, vm []string) bool {
		if z.Hardware == nil || z.Hardware.VGPUs == nil {
			return len(vm) == 0
		}
		var (
			names  [][]string
			counts []*vmopv1.CountRange
		)
		for _, e := range *z.Hardware.VGPUs.Allowed {
			names, counts = append(names, e.ProfileNames), append(counts, e.Count)
		}
		return listPermits(z.Hardware.VGPUs.Count, names, counts, vm)
	}
	directPath := func(z *zoneStatus, vm []string) bool {
		if z.Hardware == nil || z.Hardware.DynamicDirectPathIODevices == nil {
			return len(vm) == 0
		}
		var (
			names  [][]string
			counts []*vmopv1.CountRange
		)
		for _, e := range *z.Hardware.DynamicDirectPathIODevices.Allowed {
			var ids []string
			for _, d := range e.Devices {
				ids = append(ids, fmt.Sprintf("p%d", *d.DeviceID))
			}
			names, counts = append(names, ids), append(counts, e.Count)
		}
		return listPermits(z.Hardware.DynamicDirectPathIODevices.Count, names, counts, vm)
	}
	nodes := func(z *zoneStatus, vm []int32, counted bool) bool {
		if z.Advanced == nil || z.Advanced.PNUMANodeAffinity == nil {
			return len(vm) == 0
		}
		p := z.Advanced.PNUMANodeAffinity
		return (!counted || fits(p.Count, len(vm))) && !slices.ContainsFunc(vm, func(v int32) bool {
			return slices.Contains(p.Denied, v) || p.Allowed != nil && !slices.Contains(*p.Allowed, v)
		})
	}
	interfaces := func(z *zoneStatus, n int) bool {
		if z.Network == nil || z.Network.Interfaces == nil {
			return n == 0
		}
		return fits(z.Network.Interfaces.Count, n)
	}

	DescribeTable("permits what a class permits", func(maxHostNumaNodes int32) {
		r = rand.New(rand.NewSource(1))

		var ct vimv1.ConfigTarget
		ct.Status.MaxHostNumaNodes = maxHostNumaNodes
		for i := range int32(3) {
			ct.Status.VGPUProfile = append(ct.Status.VGPUProfile,
				vimv1.VirtualMachineVgpuProfileInfo{ProfileName: fmt.Sprintf("p%d", i)})
			ct.Status.DynamicPassthroughDevices = append(ct.Status.DynamicPassthroughDevices,
				vimv1.VirtualMachineDynamicPassthroughInfo{VendorID: 1, DeviceID: i})
		}

		devices := [][]string{
			nil, {"p0"}, {"p1"}, {"p2"}, {"p0", "p0"}, {"p0", "p1"}, {"p1", "p2"}, {"p0", "p1", "p2"}, {"p1", "p1", "p2"},
		}
		nodeLists := [][]int32{nil, {0}, {1}, {2}, {0, 1}, {0, 2}, {1, 2}, {0, 1, 2}}

		for range 3000 {
			var (
				zones   []*zoneStatus
				classes []pkgvmclass.ClassZones
				inv     vmopv1.VirtualMachineClassInventory
			)
			for _, name := range []string{"a", "b", "c"}[:2+r.Intn(2)] {
				var one vmopv1.VirtualMachineClassInventory
				pkgvmclass.SetInventoryStatus(&one, randomClass(), []pkgvmclass.Zone{
					{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ct}}})
				zones = append(zones, &one.Status.Zones[0])
				classes = append(classes, pkgvmclass.ClassZones{Name: name, Zones: one.Status.Zones})
			}
			pkgvmclass.SetMergedInventoryStatus(&inv, classes, []string{"zone-a"})
			out := &inv.Status.Zones[0]

			// check fails the test when a class permits vm and the merge does
			// not. When exact is set, it also fails in the opposite case.
			check := func(field string, vm any, exact bool, permits func(*zoneStatus) bool) {
				GinkgoHelper()
				want, got := slices.ContainsFunc(zones, permits), permits(out)
				if want && !got || exact && got && !want {
					Fail(fmt.Sprintf("%s: VM %v: permitted by a class: %t, by the merge: %t\nclasses: %s\nmerge: %s",
						field, vm, want, got, format.Object(zones, 1), format.Object(out, 1)))
				}
			}
			for _, vm := range devices {
				check("vGPUs", vm, false, func(z *zoneStatus) bool { return vgpus(z, vm) })
				check("dynamicDirectPathIODevices", vm, false, func(z *zoneStatus) bool { return directPath(z, vm) })
			}
			for _, vm := range nodeLists {
				check("pnumaNodeAffinity", vm, false, func(z *zoneStatus) bool { return nodes(z, vm, true) })
				if len(vm) == 1 {
					check("pnumaNodeAffinity value", vm, true, func(z *zoneStatus) bool { return nodes(z, vm, false) })
				}
			}
			for n := range 5 {
				check("network.interfaces", n, false, func(z *zoneStatus) bool { return interfaces(z, n) })
			}
			for _, v := range []string{"", "p0", "p1", "p2"} {
				check("reservedProfileName", v, true, func(z *zoneStatus) bool { return enumPermits(z.ReservedProfileName, v) })
				check("latencySensitivity", v, true, func(z *zoneStatus) bool {
					if z.CPUAdvanced == nil {
						return v == ""
					}
					return enumPermits(z.CPUAdvanced.LatencySensitivity, v)
				})
			}
		}
	},
		Entry("in a zone with 3 NUMA nodes", int32(3)),
		Entry("in a zone whose NUMA nodes are not known", int32(0)),
	)
})
