// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5_test

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
)

func legacyClassWithExtraConfig(t *testing.T, kv ...common.KeyValuePair) *vmopv1a5.VirtualMachineClass {
	t.Helper()
	g := NewWithT(t)

	entries := make([]map[string]string, len(kv))
	for i := range kv {
		entries[i] = map[string]string{"key": kv[i].Key, "value": kv[i].Value}
	}
	raw, err := json.Marshal(map[string]any{"extraConfig": entries})
	g.Expect(err).ToNot(HaveOccurred())

	class := &vmopv1a5.VirtualMachineClass{}
	class.Spec.ConfigSpec = raw
	return class
}

func upConvertClass(t *testing.T, in *vmopv1a5.VirtualMachineClass) *vmopv1.VirtualMachineClass {
	t.Helper()
	out := &vmopv1.VirtualMachineClass{}
	NewWithT(t).Expect(in.ConvertTo(out)).To(Succeed())
	return out
}

func downConvertClass(t *testing.T, in *vmopv1.VirtualMachineClass) *vmopv1a5.VirtualMachineClass {
	t.Helper()
	out := &vmopv1a5.VirtualMachineClass{}
	NewWithT(t).Expect(out.ConvertFrom(in)).To(Succeed())
	return out
}

// expectFixedExtraConfig asserts that the policy has one allowed entry per
// default item, each matching only that item's key and value.
func expectFixedExtraConfig(g Gomega, policy *vmopv1.ExtraConfigListPolicy, want ...common.KeyValuePair) {
	g.Expect(policy).ToNot(BeNil())
	g.Expect(policy.Default).To(Equal(want))
	g.Expect(policy.Allowed).ToNot(BeNil())
	g.Expect(*policy.Allowed).To(HaveLen(len(want)))
	for i, entry := range *policy.Allowed {
		g.Expect(entry.Key).ToNot(BeNil())
		g.Expect(entry.Value).ToNot(BeNil())
		g.Expect(entry.Value.Allowed).ToNot(BeNil())
		g.Expect(*entry.Value.Allowed).To(HaveLen(1))
		g.Expect(path.Match(*entry.Key, want[i].Key)).To(BeTrue(), want[i].Key)
		g.Expect(path.Match((*entry.Value.Allowed)[0], want[i].Value)).To(BeTrue(), want[i].Value)
	}
}

func TestClassConversionFixesExtraConfig(t *testing.T) {
	t.Run("plain keys, including an empty value", func(t *testing.T) {
		g := NewWithT(t)
		want := []common.KeyValuePair{{Key: "example.a", Value: "1"}, {Key: "example.empty"}}
		hub := upConvertClass(t, legacyClassWithExtraConfig(t, want...))
		expectFixedExtraConfig(g, hub.Spec.Advanced.ExtraConfig, want...)
		g.Expect(upConvertClass(t, legacyClassWithExtraConfig(t, want...))).To(Equal(hub))
	})

	t.Run("pattern characters match only themselves", func(t *testing.T) {
		g := NewWithT(t)
		want := common.KeyValuePair{Key: `example.[a]*?`, Value: `C:\x\*[0-9]?`}
		hub := upConvertClass(t, legacyClassWithExtraConfig(t, want))
		expectFixedExtraConfig(g, hub.Spec.Advanced.ExtraConfig, want)
		entry := (*hub.Spec.Advanced.ExtraConfig.Allowed)[0]
		g.Expect(path.Match(*entry.Key, "example.a")).To(BeFalse())
		g.Expect(path.Match((*entry.Value.Allowed)[0], `C:x*[0-9]?`)).To(BeFalse())
	})

	t.Run("entries too long for the policy stay raw", func(t *testing.T) {
		g := NewWithT(t)
		ok := common.KeyValuePair{Key: "example.ok", Value: strings.Repeat("v", 1024)}
		longValue := common.KeyValuePair{Key: "example.longValue", Value: strings.Repeat("*", 513)}
		longKey := common.KeyValuePair{Key: strings.Repeat("k", 513), Value: "v"}
		hub := upConvertClass(t, legacyClassWithExtraConfig(t, ok, longValue, longKey, common.KeyValuePair{Value: "no-key"}))
		expectFixedExtraConfig(g, hub.Spec.Advanced.ExtraConfig, ok)
		g.Expect(string(hub.Spec.ConfigSpec)).To(And(
			ContainSubstring("example.longValue"),
			ContainSubstring(longKey.Key),
			ContainSubstring("no-key")))
	})

	t.Run("NUMA affinity is fixed to its nodes", func(t *testing.T) {
		g := NewWithT(t)
		hub := upConvertClass(t, legacyClassWithExtraConfig(t, common.KeyValuePair{Key: "numa.nodeAffinity", Value: "0,2"}))
		g.Expect(hub.Spec.Advanced.PNUMANodeAffinity.Default).To(HaveValue(Equal([]int32{0, 2})))
		g.Expect(hub.Spec.Advanced.PNUMANodeAffinity.Allowed).To(HaveValue(Equal([]int32{0, 2})))
	})

	t.Run("an older writer's change, addition and removal are re-fixed", func(t *testing.T) {
		g := NewWithT(t)
		spoke := downConvertClass(t, upConvertClass(t, legacyClassWithExtraConfig(t,
			common.KeyValuePair{Key: "example.a", Value: "1"},
			common.KeyValuePair{Key: "example.b", Value: "2"})))
		spoke.Spec.ConfigSpec = legacyClassWithExtraConfig(t,
			common.KeyValuePair{Key: "example.a", Value: "9"},
			common.KeyValuePair{Key: "example.c", Value: "3"}).Spec.ConfigSpec
		expectFixedExtraConfig(g, upConvertClass(t, spoke).Spec.Advanced.ExtraConfig,
			common.KeyValuePair{Key: "example.a", Value: "9"},
			common.KeyValuePair{Key: "example.c", Value: "3"})
	})

	for name, policy := range map[string]*vmopv1.ExtraConfigListPolicy{
		"default only": {Default: []common.KeyValuePair{{Key: "example.a", Value: "1"}}},
		"wider allowed": {
			Default: []common.KeyValuePair{{Key: "example.a", Value: "1"}},
			Allowed: &[]vmopv1.ExtraConfigAllowed{{}},
		},
	} {
		t.Run("a v1alpha6 policy with "+name+" is not fixed", func(t *testing.T) {
			g := NewWithT(t)
			hub := &vmopv1.VirtualMachineClass{}
			hub.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				ExtraConfig:       policy.DeepCopy(),
				PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Default: &[]int32{0}},
			}
			spoke := downConvertClass(t, hub)
			g.Expect(upConvertClass(t, spoke.DeepCopy()).Spec.Advanced).To(Equal(hub.Spec.Advanced))

			spoke.Spec.ConfigSpec = legacyClassWithExtraConfig(t,
				common.KeyValuePair{Key: "example.a", Value: "9"},
				common.KeyValuePair{Key: "numa.nodeAffinity", Value: "1"}).Spec.ConfigSpec
			got := upConvertClass(t, spoke).Spec.Advanced
			g.Expect(got.ExtraConfig.Default).To(Equal([]common.KeyValuePair{{Key: "example.a", Value: "9"}}))
			g.Expect(got.ExtraConfig.Allowed).To(BeNil())
			g.Expect(got.PNUMANodeAffinity.Default).To(HaveValue(Equal([]int32{1})))
			g.Expect(got.PNUMANodeAffinity.Allowed).To(BeNil())
		})
	}

	t.Run("a full list still fits in the annotation", func(t *testing.T) {
		g := NewWithT(t)
		kv := make([]common.KeyValuePair, 256)
		for i := range kv {
			kv[i] = common.KeyValuePair{Key: fmt.Sprintf("example.key%d", i), Value: strings.Repeat("v", 128)}
		}
		hub := upConvertClass(t, legacyClassWithExtraConfig(t, kv...))
		spoke := downConvertClass(t, hub)
		size := 0
		for k, v := range spoke.Annotations {
			size += len(k) + len(v)
		}
		t.Logf("annotations: %d bytes", size)
		g.Expect(size).To(BeNumerically("<", 256*1024))
		got := upConvertClass(t, spoke)
		g.Expect(got.Spec.Advanced).To(Equal(hub.Spec.Advanced))
		g.Expect(got.Spec.ConfigSpec).To(MatchJSON(hub.Spec.ConfigSpec))
	})
}

// An item too long for an allowed entry stays raw on the way up, so the
// restored policy must not bring back the value an older writer replaced.
func TestClassConversionKeepsOlderEditsOfLongExtraConfig(t *testing.T) {
	short := common.KeyValuePair{Key: "example.short", Value: "1"}
	for name, long := range map[string]common.KeyValuePair{
		"value": {Key: "example.long", Value: strings.Repeat("v", 1025)},
		"key":   {Key: strings.Repeat("k", 513), Value: "old"},
	} {
		hub := &vmopv1.VirtualMachineClass{}
		hub.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
			ExtraConfig: &vmopv1.ExtraConfigListPolicy{Default: []common.KeyValuePair{short, long}},
		}

		t.Run("long "+name+" left alone", func(t *testing.T) {
			g := NewWithT(t)
			got := upConvertClass(t, downConvertClass(t, hub))
			g.Expect(got.Spec.Advanced).To(Equal(hub.Spec.Advanced))
		})

		t.Run("long "+name+" changed", func(t *testing.T) {
			g := NewWithT(t)
			changed := common.KeyValuePair{Key: long.Key, Value: strings.Repeat("n", 1025)}
			spoke := downConvertClass(t, hub)
			spoke.Spec.ConfigSpec = legacyClassWithExtraConfig(t, short, changed).Spec.ConfigSpec
			got := upConvertClass(t, spoke)
			g.Expect(string(downConvertClass(t, got).Spec.ConfigSpec)).To(And(
				ContainSubstring(changed.Value),
				Not(ContainSubstring(long.Value))))
		})

		t.Run("long "+name+" removed", func(t *testing.T) {
			g := NewWithT(t)
			spoke := downConvertClass(t, hub)
			spoke.Spec.ConfigSpec = legacyClassWithExtraConfig(t, short).Spec.ConfigSpec
			got := upConvertClass(t, spoke)
			g.Expect(string(downConvertClass(t, got).Spec.ConfigSpec)).ToNot(ContainSubstring(long.Key))
		})
	}
}
