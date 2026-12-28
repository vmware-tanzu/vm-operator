// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass_test

import (
	"encoding/json"
	"reflect"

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

func irange(lo, def, hi int32) *vmopv1.IntRange {
	r := &vmopv1.IntRange{}
	if lo != 0 {
		r.Min = &lo
	}
	if def != 0 {
		r.Default = &def
	}
	if hi != 0 {
		r.Max = &hi
	}
	return r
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
		spec.CPU = irange(1, 2, 4)
		spec.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: mhz("5GHz")}
		out, issues := pkgvmclass.IntersectZone(&spec, cts, nil)
		Expect(out.Resources.Requests.CPUFrequency).To(BeNil())
		Expect(issues.NotCompliant).To(ConsistOf(ContainSubstring("resources.requests.cpuFrequency")))
	})

	It("narrows a CPU request max to the max vCPUs on the slowest host", func() {
		spec.CPU = irange(1, 2, 8)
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
		spec.CPU = irange(1, 8, 1024)
		spec.Memory = qrange("4Mi", "4Gi", "32Ti")
		out, issues := pkgvmclass.IntersectZone(&spec, cts, options)
		Expect(out.CPU).To(Equal(irange(1, 8, 768)))
		Expect(rangeString(out.Memory)).To(Equal("8Mi/4Gi/24Ti"))
		Expect(issues.NotCompliant).To(BeEmpty())
		Expect(issues.Narrowed).To(ConsistOf(
			"cpu: max 1024 narrowed to 768",
			"memory: max 32Ti narrowed to 24Ti",
			"memory: min 4Mi narrowed to 8Mi"))
	})

	It("reports a default the default version does not permit without narrowing", func() {
		spec.CPU = irange(1, 512, 1024)
		out, issues := pkgvmclass.IntersectZone(&spec, cts, options)
		Expect(out.CPU).To(Equal(irange(1, 512, 768)))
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
		spec.CPU = irange(1, 512, 2048)
		out, issues := pkgvmclass.IntersectZone(&spec, cts, options)
		Expect(out.CPU).To(Equal(irange(1, 512, 1024)))
		Expect(issues.NotCompliant).To(BeEmpty())
	})
})

var _ = Describe("EffectiveHardwareVersion", Label(testlabels.API), func() {
	var (
		vm    *vmopv1.VirtualMachine
		class *vmopv1.VirtualMachineClassSpec
		cts   []vimv1.ConfigTarget
	)

	BeforeEach(func() {
		vm = &vmopv1.VirtualMachine{}
		class = &vmopv1.VirtualMachineClassSpec{}
		ct := vimv1.ConfigTarget{}
		ct.Status.DefaultHardwareVersion = 20
		cts = []vimv1.ConfigTarget{ct}
	})

	version := func() int32 {
		return pkgvmclass.EffectiveHardwareVersion(vm, class, 21, cts)
	}

	It("uses the actual version of an existing VM, or a higher minimum", func() {
		vm.Status.HardwareVersion = 19
		Expect(version()).To(Equal(int32(19)))
		vm.Spec.MinHardwareVersion = 21
		Expect(version()).To(Equal(int32(21)))
	})

	It("uses the class default over a lower minimum at create", func() {
		class.Hardware.Version = &vmopv1.IntRange{Default: ptr.To[int32](21)}
		vm.Spec.MinHardwareVersion = 19
		Expect(version()).To(Equal(int32(21)))
		vm.Spec.MinHardwareVersion = 22
		Expect(version()).To(Equal(int32(22)))
	})

	It("raises a device floor to the image version", func() {
		vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
			VGPUs: []vmopv1.VirtualMachineVGPUDevice{{Name: "gpu"}},
		}
		Expect(version()).To(Equal(int32(21)))
	})

	It("uses the minimum without a class default or device", func() {
		vm.Spec.MinHardwareVersion = 19
		Expect(version()).To(Equal(int32(19)))
	})

	It("uses the zone default when nothing else sets a version", func() {
		Expect(version()).To(Equal(int32(20)))
		cts = nil
		Expect(version()).To(BeZero())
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

	It("reports shares when the class sets no reservation or limit", func() {
		class.Spec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
			CPU: &vmopv1.VirtualMachineClassSharesPolicy{},
		}
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		Expect(class.Status.Zones[0].Resources).ToNot(BeNil())
		Expect(class.Status.Zones[0].Resources.Shares).To(Equal(class.Spec.Resources.Shares))
	})

	It("does not report what the class only supplies a default for", func() {
		class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
			ChangeBlockTracking: &vmopv1.ChangeBlockTrackingPolicy{Default: ptr.To(true)},
		}
		class.Spec.Hardware.InstanceStorage = &vmopv1.InstanceStoragePolicy{}
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		Expect(class.Status.Zones[0].Advanced).To(BeNil())
		Expect(class.Status.Zones[0].Hardware).To(BeNil())
	})

	It("reports a compatible zone and a ready class", func() {
		class.Spec.CPU = irange(1, 2, 8)
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})

		Expect(class.Status.ObservedGeneration).To(Equal(int64(3)))
		Expect(pkgcond.Conditions(class.Status.Conditions).IsTrue(vmopv1.VirtualMachineClassConditionReady)).To(BeTrue())
		Expect(class.Status.Zones).To(HaveLen(1))
		z := class.Status.Zones[0]
		Expect(z.CPU).To(Equal(irange(1, 2, 8)))
		Expect(cond(z.Conditions, vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionTrue))
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		Expect(c.Status).To(Equal(metav1.ConditionTrue))
		Expect(c.ObservedGeneration).To(Equal(int64(3)))
	})

	It("shows the zone's max for a range with only a default", func() {
		class.Spec.CPU = irange(0, 4, 0)
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		z := class.Status.Zones[0]
		Expect(z.CPU.Min).To(BeNil())
		Expect(z.CPU.Default).To(HaveValue(Equal(int32(4))))
		Expect(z.CPU.Max).To(HaveValue(Equal(int32(64))))
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		Expect(c.Status).To(Equal(metav1.ConditionTrue))
	})

	It("reports Narrowed for a clamped section", func() {
		class.Spec.CPU = irange(1, 2, 128)
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{
			{Name: "zone-a", ConfigTargets: []vimv1.ConfigTarget{ready()}},
		})
		z := class.Status.Zones[0]
		Expect(z.CPU.Max).To(HaveValue(Equal(int32(64))))
		c := cond(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		Expect(c.Status).To(Equal(metav1.ConditionFalse))
		Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNarrowed))
		Expect(c.Message).To(ContainSubstring("cpu: max 128 narrowed to 64"))
	})

	It("reports NotCompliant over Narrowed and omits the section", func() {
		class.Spec.CPU = irange(1, 2, 128)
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
		class.Spec.CPU = irange(1, 2, 8)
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
		pkgvmclass.SetStatus(class, []pkgvmclass.Zone{{
			Name:          "zone-a",
			ConfigTargets: []vimv1.ConfigTarget{ct},
			ConfigOptions: map[int32]*vimv1.VirtualMachineConfigOptionsStatus{22: co},
		}})
		By("omitting the open topology and showing the fixed boolean")
		Expect(class.Status.Zones[0].CPUAdvanced).To(Equal(&vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			PerformanceCountersEnabled: vmopv1.FixedClassBool(false),
		}))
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
		class.Spec.CPU = irange(1, 2, 8)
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
		class.Spec.CPU = irange(1, 2, 8)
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

// fill sets every exported field below v, with one element in each list.
func fill(v reflect.Value) {
	switch v.Kind() { //nolint:exhaustive // The class spec has no other kinds.
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Field(i).CanSet() {
				fill(v.Field(i))
			}
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0))
	case reflect.String:
		v.SetString("x")
	case reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Bool:
		v.SetBool(true)
	}
}

// jsonPaths returns the path of every field of obj's JSON form.
func jsonPaths(obj any) []string {
	data, err := json.Marshal(obj)
	Expect(err).ToNot(HaveOccurred())
	var doc any
	Expect(json.Unmarshal(data, &doc)).To(Succeed())

	var paths []string
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, e := range t {
				paths = append(paths, prefix+k)
				walk(prefix+k+".", e)
			}
		case []any:
			for _, e := range t {
				walk(prefix, e)
			}
		}
	}
	walk("", doc)
	return paths
}

var _ = Describe("zone status fields", Label(testlabels.API), func() {
	It("carries every governing field of the class spec", func() {
		var spec vmopv1.VirtualMachineClassSpec
		fill(reflect.ValueOf(&spec).Elem())

		// What is not a governing policy. A new field belongs here only when
		// the class cannot bound a VM with it.
		spec.ExternalID, spec.Name, spec.ControllerName, spec.Description = "", "", "", ""
		spec.Zones, spec.ParentClassRefs, spec.ConfigSpec = nil, nil, nil
		spec.ReservedSlots = 0 //nolint:staticcheck // Deprecated, but still in the schema.
		spec.BootOptions = nil
		spec.Hardware.InstanceStorage = nil
		spec.Advanced.ChangeBlockTracking = nil
		spec.Advanced.BootDiskCapacity = nil
		spec.Advanced.DefaultVolumeProvisioningMode = nil
		// The keys of extraConfig are not a finite list.
		spec.Advanced.ExtraConfig = nil
		// The resolved lists have no denied entries.
		spec.Hardware.VGPUs.Denied = nil
		spec.Hardware.DynamicDirectPathIODevices.Denied = nil
		spec.CPUAdvanced.Topology.CoresPerSocket = &vmopv1.IntRange{}
		spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny

		// A zone that lists every section and limits nothing, so that each
		// section is rebuilt field by field.
		open := vmopv1.VirtualMachineClassSpec{
			UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow,
			Advanced:            &vmopv1.VirtualMachineClassAdvancedPolicy{},
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{},
			},
		}
		out, issues := policy.Intersect(&spec, &open)
		Expect(issues.NotCompliant).To(BeEmpty())

		zone := &vmopv1.VirtualMachineClassHardware{
			VGPUs: &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{{
					VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("x")},
				}},
			},
			DynamicDirectPathIODevices: &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{{
					DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{
						VendorID: ptr.To[int64](1),
						DeviceID: ptr.To[int64](1),
					},
				}},
			},
		}
		status := pkgvmclass.ZoneSections(&out, zone)

		// The resolved device lists name what an entry matches differently.
		renamed := map[string]string{
			"hardware.vGPUs.allowed.profileName": "hardware.vGPUs.allowed.profileNames",
			"hardware.dynamicDirectPathIODevices.allowed.vendorID": "" +
				"hardware.dynamicDirectPathIODevices.allowed.devices.vendorID",
			"hardware.dynamicDirectPathIODevices.allowed.deviceID": "" +
				"hardware.dynamicDirectPathIODevices.allowed.devices.deviceID",
		}
		got := jsonPaths(status)
		for _, p := range jsonPaths(spec) {
			if p == "unlistedFieldPolicy" {
				continue
			}
			if r, ok := renamed[p]; ok {
				p = r
			}
			Expect(got).To(ContainElement(p))
		}
	})
})
