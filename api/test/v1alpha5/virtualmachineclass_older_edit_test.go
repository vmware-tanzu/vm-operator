// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	. "github.com/onsi/gomega"
	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"

	vmopv1a1 "github.com/vmware-tanzu/vm-operator/api/v1alpha1"
	vmopv1a2 "github.com/vmware-tanzu/vm-operator/api/v1alpha2"
	vmopv1a3 "github.com/vmware-tanzu/vm-operator/api/v1alpha3"
	vmopv1a4 "github.com/vmware-tanzu/vm-operator/api/v1alpha4"
	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// lookup returns the value at a dotted path of a decoded JSON object.
func lookup(obj map[string]any, path string) any {
	var value any = obj
	for part := range strings.SplitSeq(path, ".") {
		m, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = m[part]
	}
	return value
}

// assign sets the value at a dotted path, or removes it when value is nil.
func assign(obj map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
	for _, part := range parts[:len(parts)-1] {
		child, ok := obj[part].(map[string]any)
		if !ok {
			child = map[string]any{}
			obj[part] = child
		}
		obj = child
	}
	if value == nil {
		delete(obj, parts[len(parts)-1])
		return
	}
	obj[parts[len(parts)-1]] = value
}

// TestClassPresetsFollowOlderEdits edits the CPU, memory and hardware version
// settings of a class written through v1alpha6 with each older API version. An
// older writer cannot see the v1alpha6 policies, so its class must mean what it
// would mean had only that version ever written it: a changed setting converts
// as in such a class, and an untouched one keeps its policy.
func TestClassPresetsFollowOlderEdits(t *testing.T) {
	versions := map[string]func() ctrlconversion.Convertible{
		"v1alpha1": func() ctrlconversion.Convertible { return &vmopv1a1.VirtualMachineClass{} },
		"v1alpha2": func() ctrlconversion.Convertible { return &vmopv1a2.VirtualMachineClass{} },
		"v1alpha3": func() ctrlconversion.Convertible { return &vmopv1a3.VirtualMachineClass{} },
		"v1alpha4": func() ctrlconversion.Convertible { return &vmopv1a4.VirtualMachineClass{} },
		"v1alpha5": func() ctrlconversion.Convertible { return &vmopv1a5.VirtualMachineClass{} },
	}

	const (
		boolOpen, boolDefault = `{"allowOverride":true}`, `{"default":true,"allowOverride":true}`
		boolFixed             = `{"default":false,"allowOverride":false}`
	)
	fields := []struct {
		typed, raw string // Paths in the v1alpha6 spec and in the ConfigSpec.
		policies   []string
		writes     []any
		want       []string // The policy each write gives.
	}{
		{"cpuAdvanced.hotAddEnabled", "cpuHotAddEnabled", []string{`{}`, boolOpen, boolDefault}, []any{false}, []string{boolFixed}},
		{"cpuAdvanced.iommuEnabled", "flags.vvtdEnabled", []string{`{}`, boolOpen, boolDefault}, []any{false}, []string{boolFixed}},
		{"cpuAdvanced.nestedHardwareVirtualizationEnabled", "nestedHVEnabled", []string{`{}`, boolOpen, boolDefault}, []any{false}, []string{boolFixed}},
		{"cpuAdvanced.performanceCountersEnabled", "vPMCEnabled", []string{`{}`, boolOpen, boolDefault}, []any{false}, []string{boolFixed}},
		{"memoryAdvanced.hotAddEnabled", "memoryHotAddEnabled", []string{`{}`, boolOpen, boolDefault}, []any{false}, []string{boolFixed}},
		{"memoryAdvanced.reservationLockedToMax", "memoryReservationLockedToMax", []string{`{}`, boolOpen, boolDefault}, []any{false}, []string{boolFixed}},
		{"cpuAdvanced.latencySensitivity", "latencySensitivity.level",
			[]string{`{}`, `{"default":"Normal"}`, `{"default":"Normal","allowed":["Normal","High"]}`, `{"default":"Normal","allowed":["Normal"]}`},
			[]any{"high"}, []string{`{"default":"High","allowed":["High"]}`}},
		{"cpuAdvanced.topology.coresPerSocket", "numCoresPerSocket",
			[]string{`{}`, `{"default":2}`, `{"min":1,"max":8,"default":2}`},
			[]any{4, 16}, []string{`{"min":4,"max":4,"default":4}`, `{"min":16,"max":16,"default":16}`}},
		// A v1alpha5 VM could set its own minimum version, so the class value
		// was never a bound.
		{"hardware.version", "version",
			[]string{`{}`, `{"default":19}`, `{"min":17,"max":21,"default":19}`},
			[]any{"vmx-20", "vmx-22"}, []string{`{"default":20}`, `{"default":22}`}},
	}

	for versionName, newSpoke := range versions {
		for _, field := range fields {
			for _, policy := range field.policies {
				t.Run(fmt.Sprintf("%s/%s/%s", versionName, field.typed, policy), func(t *testing.T) {
					g := NewWithT(t)

					// The neighbor stands for every setting the writer does not
					// change.
					neighbor, neighborPolicy := "memoryAdvanced.hotAddEnabled", map[string]any{"default": true, "allowOverride": true}
					if field.typed == neighbor {
						neighbor = "cpuAdvanced.hotAddEnabled"
					}
					spec := map[string]any{"unlistedFieldPolicy": "Allow"}
					assign(spec, neighbor, neighborPolicy)
					assign(spec, field.typed, json.RawMessage(policy))
					data, err := json.Marshal(map[string]any{"spec": spec})
					g.Expect(err).ToNot(HaveOccurred())
					hub := &vmopv1.VirtualMachineClass{}
					g.Expect(json.Unmarshal(data, hub)).To(Succeed())

					// edit changes the class through the older version. It
					// returns the class that results, and the one that the same
					// object gives when only the older version wrote it.
					edit := func(change func(spec map[string]any)) (got, plain map[string]any) {
						spoke := newSpoke()
						g.Expect(spoke.ConvertFrom(hub.DeepCopy())).To(Succeed())
						obj := decode(g, spoke)
						change(obj["spec"].(map[string]any))
						convert := func() *vmopv1.VirtualMachineClass {
							data, err := json.Marshal(obj)
							g.Expect(err).ToNot(HaveOccurred())
							in, out := newSpoke(), &vmopv1.VirtualMachineClass{}
							g.Expect(json.Unmarshal(data, in)).To(Succeed())
							g.Expect(in.ConvertTo(out)).To(Succeed())
							return out
						}
						class := convert()
						obj = decode(g, obj) // As decoded numbers, to compare below.

						// The older client reads back what it wrote.
						back := newSpoke()
						g.Expect(back.ConvertFrom(class.DeepCopy())).To(Succeed())
						expectSame(g, decode(g, back), obj, "spec.configSpec."+field.raw)

						delete(obj["metadata"].(map[string]any), "annotations")
						return decode(g, class), decode(g, convert())
					}

					got, _ := edit(func(spec map[string]any) { spec["description"] = "new" })
					expectSame(g, got, decode(g, hub), "spec."+field.typed)

					for i, value := range field.writes {
						got, plain := edit(func(spec map[string]any) {
							assign(spec, "configSpec._typeName", "VirtualMachineConfigSpec")
							assign(spec, "configSpec."+field.raw, value)
						})
						policy, err := json.Marshal(lookup(got, "spec."+field.typed))
						g.Expect(err).ToNot(HaveOccurred())
						g.Expect(policy).To(MatchJSON(field.want[i]), "write %v", value)
						expectSame(g, got, plain, "spec."+field.typed)
						g.Expect(lookup(got, "spec."+neighbor)).To(Equal(neighborPolicy))
						g.Expect(lookup(got, "spec.configSpec."+field.raw)).To(BeNil(), "the setting is also raw")
						g.Expect(lookup(got, "spec.unlistedFieldPolicy")).To(Equal("Allow"))
					}

					if strings.Contains(policy, "default") {
						got, plain := edit(func(spec map[string]any) { assign(spec, "configSpec."+field.raw, nil) })
						expectSame(g, got, plain, "spec."+field.typed)
						g.Expect(lookup(got, "spec."+neighbor)).To(Equal(neighborPolicy))
					}
				})
			}
		}
	}
}

// TestClassVNUMAFollowsOlderEdits covers the vNUMA node count, which an older
// writer sees as the cores of each node.
func TestClassVNUMAFollowsOlderEdits(t *testing.T) {
	newHub := func() *vmopv1.VirtualMachineClass {
		hub := &vmopv1.VirtualMachineClass{}
		hub.Spec.CPU = vmopv1.FixedClassInt(8)
		minimum, maximum, nodes := int32(1), int32(8), int32(2)
		hub.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
				CoresPerSocket: vmopv1.FixedClassInt(1),
				VNUMANodeCount: &vmopv1.IntRange{Min: &minimum, Max: &maximum, Default: &nodes},
			},
		}
		return hub
	}
	for name, cores := range map[string]int32{"unchanged": 4, "changed": 2} {
		t.Run(name, func(t *testing.T) {
			g := NewWithT(t)
			hub, spoke := newHub(), &vmopv1a5.VirtualMachineClass{}
			g.Expect(spoke.ConvertFrom(hub.DeepCopy())).To(Succeed())
			doc := map[string]any{}
			g.Expect(json.Unmarshal(spoke.Spec.ConfigSpec, &doc)).To(Succeed())
			g.Expect(lookup(doc, "virtualNuma.coresPerNumaNode")).To(BeEquivalentTo(4))
			assign(doc, "virtualNuma.coresPerNumaNode", cores)
			raw, err := json.Marshal(doc)
			g.Expect(err).ToNot(HaveOccurred())
			spoke.Spec.ConfigSpec = raw

			got := &vmopv1.VirtualMachineClass{}
			g.Expect(spoke.ConvertTo(got)).To(Succeed())
			want := hub.Spec.CPUAdvanced.Topology.VNUMANodeCount
			if cores != 4 {
				want = vmopv1.FixedClassInt(8 / cores)
			}
			g.Expect(got.Spec.CPUAdvanced.Topology.VNUMANodeCount).To(Equal(want))
			g.Expect(got.Spec.CPUAdvanced.Topology.CoresPerSocket).To(Equal(hub.Spec.CPUAdvanced.Topology.CoresPerSocket))
		})
	}
}

// expectSame asserts that two objects have the same value, or none, at a path.
func expectSame(g Gomega, got, want map[string]any, path string) {
	// Wrapped, because Equal refuses to compare nil with nil.
	g.ExpectWithOffset(1, []any{lookup(got, path)}).To(Equal([]any{lookup(want, path)}), path)
}

func decode(g Gomega, obj any) map[string]any {
	data, err := json.Marshal(obj)
	g.Expect(err).ToNot(HaveOccurred())
	out := map[string]any{}
	g.Expect(json.Unmarshal(data, &out)).To(Succeed())
	return out
}
