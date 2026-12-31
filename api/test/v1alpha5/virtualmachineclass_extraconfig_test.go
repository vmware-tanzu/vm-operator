// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"slices"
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
		// The CRD requires a default next to a non-empty allowed list.
		g.Expect(entry.Value.Default).To(HaveValue(Equal(want[i].Value)))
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

	t.Run("the largest converted class fits in the annotation", func(t *testing.T) {
		g := NewWithT(t)
		kv := make([]common.KeyValuePair, 256)
		for i := range kv {
			kv[i] = common.KeyValuePair{Key: fmt.Sprintf("example.key%d", i), Value: strings.Repeat("v", 1024)}
		}
		hub := upConvertClass(t, legacyClassWithExtraConfig(t, kv...))
		spoke := downConvertClass(t, hub)
		size := 0
		for k, v := range spoke.Annotations {
			size += len(k) + len(v)
		}
		// The policy is rebuilt from the ConfigSpec, so it is not stored.
		g.Expect(size).To(BeNumerically("<", 4*1024))
		got := upConvertClass(t, spoke)
		g.Expect(got.Spec.Advanced).To(Equal(hub.Spec.Advanced))
		g.Expect(got.Spec.ConfigSpec).To(Equal(hub.Spec.ConfigSpec))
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

// TestClassConversionOlderEditMatrix edits classes through v1alpha5, starting
// from each shape of the ExtraConfig and NUMA policies. A policy the writer
// does not touch survives, a policy it changes is fixed to the new values, and
// no item is ever both typed and raw.
func TestClassConversionOlderEditMatrix(t *testing.T) {
	const numaKey = "numa.nodeAffinity"
	var (
		a       = common.KeyValuePair{Key: "example.a", Value: "1"}
		b       = common.KeyValuePair{Key: "example.b", Value: "2"}
		long    = common.KeyValuePair{Key: "example.long", Value: strings.Repeat("v", 1025)}
		escaped = common.KeyValuePair{Key: "example.escaped", Value: strings.Repeat("*", 600)}
		pattern = "example.*"
		secret  = "secret.*"
		two     = int32(2)
	)
	fixed := upConvertClass(t, legacyClassWithExtraConfig(t, a, b,
		common.KeyValuePair{Key: numaKey, Value: "1"})).Spec.Advanced

	policies := map[string]*vmopv1.VirtualMachineClassAdvancedPolicy{
		"unlisted": nil,
		"empty":    {ExtraConfig: &vmopv1.ExtraConfigListPolicy{}, PNUMANodeAffinity: &vmopv1.Int32ListPolicy{}},
		"default only": {
			ExtraConfig:       &vmopv1.ExtraConfigListPolicy{Default: []common.KeyValuePair{a, b}},
			PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Default: &[]int32{1}},
		},
		"fixed": fixed,
		"customised": {
			ExtraConfig: &vmopv1.ExtraConfigListPolicy{
				Default: []common.KeyValuePair{a, b},
				Count:   &vmopv1.CountRange{Min: &two},
				Allowed: &[]vmopv1.ExtraConfigAllowed{{
					ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: &pattern},
					Count:              &vmopv1.CountRange{Min: &two},
				}},
				Denied: []vmopv1.ExtraConfigMatcher{{Key: &secret}},
			},
			PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Default: &[]int32{1}, Allowed: &[]int32{0, 1, 2}},
		},
		"long value": {ExtraConfig: &vmopv1.ExtraConfigListPolicy{
			Default: []common.KeyValuePair{a, long},
			Allowed: &[]vmopv1.ExtraConfigAllowed{{
				ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: &pattern},
				Count:              &vmopv1.CountRange{Min: &two},
			}},
		}},
		"value too long once escaped": {ExtraConfig: &vmopv1.ExtraConfigListPolicy{
			Default: []common.KeyValuePair{a, escaped},
		}},
	}

	// values returns the settings an older writer sees.
	values := func(g Gomega, class *vmopv1a5.VirtualMachineClass) map[string]string {
		var doc struct {
			ExtraConfig []struct {
				Key   string `json:"key"`
				Value any    `json:"value"`
			} `json:"extraConfig"`
		}
		if len(class.Spec.ConfigSpec) > 0 {
			g.Expect(json.Unmarshal(class.Spec.ConfigSpec, &doc)).To(Succeed())
		}
		out := map[string]string{}
		for _, item := range doc.ExtraConfig {
			g.Expect(out).ToNot(HaveKey(item.Key), "the item is in the ConfigSpec twice")
			if m, ok := item.Value.(map[string]any); ok {
				item.Value = m["_value"]
			}
			out[item.Key] = item.Value.(string)
		}
		return out
	}
	// write replaces the extraConfig of a class, keeping the rest of its
	// ConfigSpec.
	write := func(g Gomega, class *vmopv1a5.VirtualMachineClass, kv map[string]string) {
		doc := map[string]any{}
		if len(class.Spec.ConfigSpec) > 0 {
			g.Expect(json.Unmarshal(class.Spec.ConfigSpec, &doc)).To(Succeed())
		}
		items := []map[string]string{}
		for _, k := range slices.Sorted(maps.Keys(kv)) {
			items = append(items, map[string]string{"key": k, "value": kv[k]})
		}
		doc["extraConfig"] = items
		raw, err := json.Marshal(doc)
		g.Expect(err).ToNot(HaveOccurred())
		class.Spec.ConfigSpec = raw
	}
	edits := map[string]func(map[string]string){
		"change a":     func(kv map[string]string) { kv[a.Key] = "9" },
		"add c":        func(kv map[string]string) { kv["example.c"] = "3" },
		"set NUMA":     func(kv map[string]string) { kv[numaKey] = "0" },
		"remove all":   func(kv map[string]string) { clear(kv) },
		"replace long": func(kv map[string]string) { kv[long.Key] = strings.Repeat("n", 1025) },
		"remove long":  func(kv map[string]string) { delete(kv, long.Key) },
	}

	for policyName, policy := range policies {
		for _, unlisted := range []vmopv1.UnlistedFieldPolicy{vmopv1.UnlistedFieldPolicyDeny, vmopv1.UnlistedFieldPolicyAllow} {
			for _, configSpec := range []string{``, `{"annotation":"keep"}`} {
				hub := &vmopv1.VirtualMachineClass{}
				hub.Spec.UnlistedFieldPolicy = unlisted
				hub.Spec.Advanced = policy.DeepCopy()
				if configSpec != "" {
					hub.Spec.ConfigSpec = []byte(configSpec)
				}
				name := fmt.Sprintf("%s/%s/configSpec=%t", policyName, unlisted, configSpec != "")

				t.Run(name+"/description", func(t *testing.T) {
					g := NewWithT(t)
					spoke := downConvertClass(t, hub)
					spoke.Spec.Description = "new"
					got := upConvertClass(t, spoke)
					g.Expect(got.Spec.Advanced).To(Equal(hub.Spec.Advanced))
					g.Expect(got.Spec.UnlistedFieldPolicy).To(Equal(unlisted))
					g.Expect(string(got.Spec.ConfigSpec)).ToNot(ContainSubstring("example."))
				})

				for editName, edit := range edits {
					t.Run(name+"/"+editName, func(t *testing.T) {
						g := NewWithT(t)
						spoke := downConvertClass(t, hub)
						before := values(g, spoke)
						after := maps.Clone(before)
						edit(after)
						if maps.Equal(before, after) {
							t.Skip("the edit does not apply to this class")
						}
						write(g, spoke, after)
						got := upConvertClass(t, spoke)

						// The writer reads back what it wrote.
						g.Expect(values(g, downConvertClass(t, got))).To(Equal(after))
						g.Expect(got.Spec.UnlistedFieldPolicy).To(Equal(unlisted))

						advanced := got.Spec.Advanced
						if advanced == nil {
							advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{}
						}
						was := hub.Spec.Advanced
						if was == nil {
							was = &vmopv1.VirtualMachineClassAdvancedPolicy{}
						}
						switch {
						case before[numaKey] == after[numaKey]:
							g.Expect(advanced.PNUMANodeAffinity).To(Equal(was.PNUMANodeAffinity))
						case after[numaKey] != "":
							g.Expect(advanced.PNUMANodeAffinity).To(Equal(&vmopv1.Int32ListPolicy{
								Default: &[]int32{0}, Allowed: &[]int32{0}}))
						default:
							g.Expect(advanced.PNUMANodeAffinity).To(BeNil())
						}
						delete(before, numaKey)
						delete(after, numaKey)
						if _, had := before[long.Key]; !had {
							// Too long for the policy, so a new item is only raw
							// and the policy is untouched.
							delete(after, long.Key)
						}
						if maps.Equal(before, after) {
							g.Expect(advanced.ExtraConfig).To(Equal(was.ExtraConfig))
						} else if advanced.ExtraConfig != nil {
							expectFixedExtraConfig(g, advanced.ExtraConfig, advanced.ExtraConfig.Default...)
							g.Expect(advanced.ExtraConfig.Count).To(BeNil())
							g.Expect(advanced.ExtraConfig.Denied).To(BeEmpty())
							for _, item := range advanced.ExtraConfig.Default {
								g.Expect(string(got.Spec.ConfigSpec)).ToNot(ContainSubstring(item.Key))
							}
						}
					})
				}
			}
		}
	}
}
