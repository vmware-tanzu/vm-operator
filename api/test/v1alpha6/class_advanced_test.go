// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6_test

import (
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
)

func classExtraConfigItem(key, value string) string {
	return `{"_typeName":"OptionValue","key":"` + key + `","value":{"_typeName":"string","_value":"` + value + `"}}`
}

func TestClassExtraConfigReservedKeys(t *testing.T) {
	g := NewWithT(t)

	for _, key := range []string{
		"disk.enableUUID", "vmx.reboot.powerCycle", "resourcepool.vmResourceProfileId",
		"RUN.container", "vmservice.namespacedName", "tools.deployPkg.fileName",
		"vmware.tools.gosc.ignoretoolscheck", "maintenance.vm.evacuation.poweroff",
		"pciPassthru.use64bitMMIO", "pciPassthru.64bitMMIOSizeGB",
		"vmservice.anything", "guestinfo.anything",
	} {
		g.Expect(vmopv1.IsSystemReservedExtraConfigKey(key)).To(BeTrue(), key)
	}
	g.Expect(vmopv1.IsSystemReservedExtraConfigKey("example.thing")).To(BeFalse())
	g.Expect(vmopv1.IsSystemReservedExtraConfigKey("")).To(BeFalse())

	g.Expect(vmopv1.IsEthernetDeviceKey("ethernet0.ctxPerDev")).To(BeTrue())
	g.Expect(vmopv1.IsEthernetDeviceKey("ethernet12.rssoffload")).To(BeTrue())
	g.Expect(vmopv1.IsEthernetDeviceKey("ethernet.foo")).To(BeFalse())
	g.Expect(vmopv1.IsEthernetDeviceKey("ethernet0")).To(BeFalse())
	g.Expect(vmopv1.IsEthernetDeviceKey("example.thing")).To(BeFalse())
}

// The class names its settings by the vmx tags of the VM spec, so a class
// promotes exactly the keys a VM would set.
func TestClassAdvancedKeysFollowVMSpec(t *testing.T) {
	g := NewWithT(t)

	for key, check := range map[string]func(*vmopv1.VirtualMachineClassAdvancedPolicy) *vmopv1.BoolPolicy{
		"numa.vcpu.preferHT":           func(a *vmopv1.VirtualMachineClassAdvancedPolicy) *vmopv1.BoolPolicy { return a.PreferHTEnabled },
		"sched.mem.lpage.enable1GPage": func(a *vmopv1.VirtualMachineClassAdvancedPolicy) *vmopv1.BoolPolicy { return a.HugePages1GEnabled },
		"timeTracker.lowLatency": func(a *vmopv1.VirtualMachineClassAdvancedPolicy) *vmopv1.BoolPolicy {
			return a.TimeTrackerLowLatencyEnabled
		},
		"sched.cpu.affinity.exclusiveNoStats": func(a *vmopv1.VirtualMachineClassAdvancedPolicy) *vmopv1.BoolPolicy {
			return a.CPUAffinityExclusiveNoStatsEnabled
		},
		"sched.swap.vmxSwapEnabled": func(a *vmopv1.VirtualMachineClassAdvancedPolicy) *vmopv1.BoolPolicy { return a.VMXSwapEnabled },
	} {
		spec := &vmopv1.VirtualMachineClassSpec{
			ConfigSpec: []byte(`{"extraConfig":[` + classExtraConfigItem(key, "TRUE") + `]}`),
		}
		g.Expect(vmopv1.PromoteClassConfigSpec(spec)).To(Succeed())
		g.Expect(spec.Advanced).ToNot(BeNil(), key)
		g.Expect(check(spec.Advanced)).ToNot(BeNil(), key)
		g.Expect(vmopv1.ClassBoolDefault(check(spec.Advanced))).To(HaveValue(BeTrue()), key)
	}

	spec := &vmopv1.VirtualMachineClassSpec{
		ConfigSpec: []byte(`{"extraConfig":[` + classExtraConfigItem("numa.nodeAffinity", "0,1") + `]}`),
	}
	g.Expect(vmopv1.PromoteClassConfigSpec(spec)).To(Succeed())
	g.Expect(spec.Advanced).ToNot(BeNil())
	g.Expect(spec.Advanced.PNUMANodeAffinity).ToNot(BeNil())
	g.Expect(spec.Advanced.PNUMANodeAffinity.Default).To(HaveValue(Equal([]int32{0, 1})))
}

func TestClassExtraConfigNotPromotedWhenReserved(t *testing.T) {
	g := NewWithT(t)

	spec := &vmopv1.VirtualMachineClassSpec{
		ConfigSpec: []byte(`{"extraConfig":[` +
			classExtraConfigItem("disk.enableUUID", "TRUE") + `,` +
			classExtraConfigItem("pciPassthru.use64bitMMIO", "TRUE") + `,` +
			classExtraConfigItem("ethernet0.ctxPerDev", "1") + `,` +
			classExtraConfigItem("example.thing", "x") + `]}`),
	}
	g.Expect(vmopv1.PromoteClassConfigSpec(spec)).To(Succeed())
	g.Expect(spec.Advanced).ToNot(BeNil())
	g.Expect(spec.Advanced.ExtraConfig).ToNot(BeNil())
	g.Expect(spec.Advanced.ExtraConfig.Default).To(HaveLen(1))
	g.Expect(spec.Advanced.ExtraConfig.Default[0].Key).To(Equal("example.thing"))
	g.Expect(string(spec.ConfigSpec)).To(ContainSubstring("disk.enableUUID"))
	g.Expect(string(spec.ConfigSpec)).To(ContainSubstring("pciPassthru.use64bitMMIO"))
	g.Expect(string(spec.ConfigSpec)).To(ContainSubstring("ethernet0.ctxPerDev"))
}

// A null extraConfig is an absent one, so the typed default is written as a new
// list. An extraConfig that is not a list is left alone.
func TestClassExtraConfigProjectsIntoNullButNotIntoAnObject(t *testing.T) {
	advanced := &vmopv1.VirtualMachineClassAdvancedPolicy{PreferHTEnabled: vmopv1.FixedClassBool(true)}

	t.Run("null", func(t *testing.T) {
		g := NewWithT(t)
		out, err := vmopv1.ProjectClassConfigSpec(&vmopv1.VirtualMachineClassSpec{
			ConfigSpec: []byte(`{"extraConfig":null}`),
			Advanced:   advanced,
		})
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(string(out)).To(ContainSubstring("numa.vcpu.preferHT"))
	})
	t.Run("object", func(t *testing.T) {
		g := NewWithT(t)
		out, err := vmopv1.ProjectClassConfigSpec(&vmopv1.VirtualMachineClassSpec{
			ConfigSpec: []byte(`{"extraConfig":{"legacy":true}}`),
			Advanced:   advanced,
		})
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(out).To(MatchJSON(`{"extraConfig":{"legacy":true}}`))
	})
}

func TestClassExtraConfigElevatedKeys(t *testing.T) {
	raw := func(items ...string) []byte {
		out := `{"extraConfig":[`
		for i, item := range items {
			if i > 0 {
				out += ","
			}
			out += item
		}
		return []byte(out + `]}`)
	}

	t.Run("drops the items a typed default supplies", func(t *testing.T) {
		g := NewWithT(t)
		spec := &vmopv1.VirtualMachineClassSpec{
			ConfigSpec: raw(
				classExtraConfigItem("numa.vcpu.preferHT", "FALSE"),
				classExtraConfigItem("numa.nodeAffinity", "3"),
				classExtraConfigItem("example.supplied", "old"),
				classExtraConfigItem("example.keep", "x")),
			Advanced: &vmopv1.VirtualMachineClassAdvancedPolicy{
				PreferHTEnabled:   vmopv1.FixedClassBool(true),
				PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Default: &[]int32{0}},
				ExtraConfig: &vmopv1.ExtraConfigListPolicy{
					Default: []vmopv1common.KeyValuePair{{Key: "example.supplied", Value: "new"}},
				},
			},
		}
		g.Expect(vmopv1.DropElevatedClassExtraConfig(spec)).To(BeTrue())
		g.Expect(string(spec.ConfigSpec)).To(ContainSubstring("example.keep"))
		g.Expect(string(spec.ConfigSpec)).ToNot(ContainSubstring("preferHT"))
		g.Expect(string(spec.ConfigSpec)).ToNot(ContainSubstring("nodeAffinity"))
		g.Expect(string(spec.ConfigSpec)).ToNot(ContainSubstring("example.supplied"))
	})

	t.Run("removes an emptied extraConfig list", func(t *testing.T) {
		g := NewWithT(t)
		spec := &vmopv1.VirtualMachineClassSpec{
			ConfigSpec: raw(classExtraConfigItem("numa.vcpu.preferHT", "FALSE")),
			Advanced:   &vmopv1.VirtualMachineClassAdvancedPolicy{PreferHTEnabled: vmopv1.FixedClassBool(true)},
		}
		g.Expect(vmopv1.DropElevatedClassExtraConfig(spec)).To(BeTrue())
		g.Expect(string(spec.ConfigSpec)).ToNot(ContainSubstring("extraConfig"))
	})

	t.Run("changes nothing without a typed default", func(t *testing.T) {
		g := NewWithT(t)
		spec := &vmopv1.VirtualMachineClassSpec{
			ConfigSpec: raw(classExtraConfigItem("numa.vcpu.preferHT", "FALSE")),
			Advanced:   &vmopv1.VirtualMachineClassAdvancedPolicy{PreferHTEnabled: &vmopv1.BoolPolicy{}},
		}
		g.Expect(vmopv1.DropElevatedClassExtraConfig(spec)).To(BeFalse())
	})

	t.Run("splits expressible from unexpressible values", func(t *testing.T) {
		g := NewWithT(t)
		spec := &vmopv1.VirtualMachineClassSpec{
			ConfigSpec: raw(
				classExtraConfigItem("numa.vcpu.preferHT", "TRUE"),
				classExtraConfigItem("timeTracker.lowLatency", "AUTO"),
				classExtraConfigItem("sched.swap.vmxSwapEnabled", "TRUE"),
				classExtraConfigItem("sched.swap.vmxSwapEnabled", "FALSE"),
				classExtraConfigItem("example.other", "x")),
		}
		g.Expect(vmopv1.ExpressibleClassExtraConfigKeys(spec)).To(ConsistOf("numa.vcpu.preferHT", "example.other"))
		g.Expect(vmopv1.UnexpressibleClassExtraConfigKeys(spec)).To(ConsistOf(
			"timeTracker.lowLatency", "sched.swap.vmxSwapEnabled"))
	})

	t.Run("does not split keys that extraConfig does not accept or has no room for", func(t *testing.T) {
		g := NewWithT(t)
		spec := &vmopv1.VirtualMachineClassSpec{
			ConfigSpec: raw(
				classExtraConfigItem("ethernet0.ctxPerDev", "1"),
				classExtraConfigItem("example.long", strings.Repeat("v", 1025)),
				classExtraConfigItem("example.other", "x")),
			Advanced: &vmopv1.VirtualMachineClassAdvancedPolicy{ExtraConfig: &vmopv1.ExtraConfigListPolicy{
				Default: make([]vmopv1common.KeyValuePair, 256),
			}},
		}
		g.Expect(vmopv1.ExpressibleClassExtraConfigKeys(spec)).To(BeEmpty())
		g.Expect(vmopv1.UnexpressibleClassExtraConfigKeys(spec)).To(ConsistOf("example.long"))
	})

	t.Run("ignores a ConfigSpec that is not an object or has no list", func(t *testing.T) {
		g := NewWithT(t)
		for _, configSpec := range []string{``, `[]`, `{}`, `{"extraConfig":null}`, `{"extraConfig":{"a":1}}`} {
			spec := &vmopv1.VirtualMachineClassSpec{ConfigSpec: []byte(configSpec)}
			g.Expect(vmopv1.ExpressibleClassExtraConfigKeys(spec)).To(BeEmpty(), configSpec)
			g.Expect(vmopv1.UnexpressibleClassExtraConfigKeys(spec)).To(BeEmpty(), configSpec)
			g.Expect(vmopv1.DropElevatedClassExtraConfig(spec)).To(BeFalse(), configSpec)
		}
	})
}
