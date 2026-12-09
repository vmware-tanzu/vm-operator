// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
)

type classComputeBoolField struct {
	path   string
	policy **BoolPolicy
}

func initClassCompute(spec *VirtualMachineClassSpec) {
	if spec.CPUAdvanced == nil {
		spec.CPUAdvanced = &VirtualMachineClassCPUAdvancedSpec{}
	}
	if spec.MemoryAdvanced == nil {
		spec.MemoryAdvanced = &VirtualMachineClassMemoryAdvancedSpec{}
	}
	if spec.CPUAdvanced.Topology == nil {
		spec.CPUAdvanced.Topology = &VirtualMachineClassCPUTopologySpec{}
	}
}

func trimClassCompute(spec *VirtualMachineClassSpec) {
	if spec.CPUAdvanced != nil {
		if spec.CPUAdvanced.Topology != nil && apiequality.Semantic.DeepEqual(*spec.CPUAdvanced.Topology, VirtualMachineClassCPUTopologySpec{}) {
			spec.CPUAdvanced.Topology = nil
		}
		if apiequality.Semantic.DeepEqual(*spec.CPUAdvanced, VirtualMachineClassCPUAdvancedSpec{}) {
			spec.CPUAdvanced = nil
		}
	}
	if spec.MemoryAdvanced != nil && apiequality.Semantic.DeepEqual(*spec.MemoryAdvanced, VirtualMachineClassMemoryAdvancedSpec{}) {
		spec.MemoryAdvanced = nil
	}
}

func classComputeBoolFields(spec *VirtualMachineClassSpec) []classComputeBoolField {
	return []classComputeBoolField{
		{"cpuHotAddEnabled", &spec.CPUAdvanced.HotAddEnabled},
		{"cpuHotRemoveEnabled", &spec.CPUAdvanced.HotRemoveEnabled},
		{"flags.vvtdEnabled", &spec.CPUAdvanced.IOMMUEnabled},
		{"nestedHVEnabled", &spec.CPUAdvanced.NestedHardwareVirtualizationEnabled},
		{"vPMCEnabled", &spec.CPUAdvanced.PerformanceCountersEnabled},
		{"memoryHotAddEnabled", &spec.MemoryAdvanced.HotAddEnabled},
		{"memoryReservationLockedToMax", &spec.MemoryAdvanced.ReservationLockedToMax},
	}
}

func promoteClassCompute(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument) error {
	// Generated converters do not clear fields absent from the old API when
	// the destination is reused. Start this category from its old-wire values.
	spec.CPUAdvanced, spec.MemoryAdvanced = nil, nil
	initClassCompute(spec)
	defer trimClassCompute(spec)
	for _, field := range classComputeBoolFields(spec) {
		var value bool
		if ok, err := doc.Get(field.path, &value); err == nil && ok {
			*field.policy = LegacyClassBool(value)
			if err := doc.Delete(field.path); err != nil {
				return err
			}
		}
	}
	if err := promoteClassCPUTopology(spec, doc); err != nil {
		return err
	}
	return promoteClassLatency(spec, doc)
}

func promoteClassCPUTopology(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument) error {
	var cores int32
	if ok, err := doc.Get("numCoresPerSocket", &cores); err == nil && ok && cores >= 0 {
		spec.CPUAdvanced.Topology.CoresPerSocket = LegacyClassInt(cores)
		if err := doc.Delete("numCoresPerSocket"); err != nil {
			return err
		}
	}
	var coresPerNode int32
	if ok, err := doc.Get("virtualNuma.coresPerNumaNode", &coresPerNode); err == nil && ok {
		cpu := ClassResourceDefault(spec.CPU)
		cpuCount, cpuWhole := cpu.AsInt64()
		var count *int32
		if coresPerNode == 0 {
			zero := int32(0)
			count = &zero
		} else if coresPerNode > 0 && cpuWhole && cpuCount > 0 && cpuCount <= math.MaxInt32 && cpuCount%int64(coresPerNode) == 0 && cores > 0 && (coresPerNode%cores == 0 || cores%coresPerNode == 0) {
			quotient := cpuCount / int64(coresPerNode)
			if quotient > 0 && quotient <= math.MaxInt32 {
				n := int32(quotient)
				count = &n
			}
		}
		if count != nil {
			spec.CPUAdvanced.Topology.VNUMANodeCount = LegacyClassInt(*count)
			if err := doc.Delete("virtualNuma.coresPerNumaNode"); err != nil {
				return err
			}
		}
	}
	return nil
}

func promoteClassLatency(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument) error {
	var level string
	if ok, err := doc.Get("latencySensitivity.level", &level); err == nil && ok {
		var selected string
		var threads int32
		threadsSet, err := doc.Get("simultaneousThreads", &threads)
		// Invalid raw leaf types are not representable presets; keep them raw.
		//
		// A raw simultaneousThreads of 1 is left in the raw ConfigSpec rather
		// than deleted: projecting Normal or High does not render it, so
		// leaving it keeps the ConfigSpec sent to vSphere equal to what main
		// sent for the same class. Only a value of 2, which HighWithHyperthreading
		// renders, is owned by the typed policy.
		switch {
		case err == nil && level == "normal" && (!threadsSet || threads == 1):
			selected = string(VirtualMachineLatencySensitivityNormal)
		case err == nil && level == "high" && (!threadsSet || threads == 1):
			selected = string(VirtualMachineLatencySensitivityHigh)
		case err == nil && level == "high" && threadsSet && threads == 2:
			selected = string(VirtualMachineLatencySensitivityHighWithHyperthreading)
			if err := doc.Delete("simultaneousThreads"); err != nil {
				return err
			}
		}

		if selected != "" {
			spec.CPUAdvanced.LatencySensitivity = &EnumPolicy{Default: &selected}
			if err := doc.Delete("latencySensitivity.level"); err != nil {
				return err
			}
		}
	}
	return nil
}

// classProjection renders typed compute defaults into a ConfigSpec document.
// Strict projection reports a preset it cannot render, which the provider and
// the class hash treat as a ConfigSpec error. Lenient projection, used for
// down-conversion, leaves such a preset out and carries on, so a class stays
// readable through older API versions; the conversion annotation keeps it.
type classProjection struct {
	doc     *ClassConfigSpecDocument
	lenient bool
}

func (p classProjection) set(path string, value any) error {
	if err := p.doc.Set(path, value); err != nil && !p.lenient {
		return err
	}
	return nil
}

// skip reports an unrepresentable preset: an error when strict, otherwise nil.
func (p classProjection) skip(format string, args ...any) error {
	if p.lenient {
		return nil
	}
	return fmt.Errorf(format, args...)
}

func projectClassCompute(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument, lenient bool) error {
	p := classProjection{doc: doc, lenient: lenient}
	projected := spec.DeepCopy()
	initClassCompute(projected)
	for _, field := range classComputeBoolFields(projected) {
		if value := ClassBoolDefault(*field.policy); value != nil {
			if err := p.set(field.path, *value); err != nil {
				return err
			}
		}
	}
	if err := p.projectCPUTopology(projected); err != nil {
		return err
	}
	return p.projectLatency(projected)
}

func (p classProjection) projectCPUTopology(spec *VirtualMachineClassSpec) error {
	if value := ClassIntDefault(spec.CPUAdvanced.Topology.CoresPerSocket); value != nil {
		if err := p.set("numCoresPerSocket", *value); err != nil {
			return err
		}
	}
	value := ClassIntDefault(spec.CPUAdvanced.Topology.VNUMANodeCount)
	if value == nil {
		return nil
	}
	var cores int32
	if *value != 0 {
		cpu := ClassResourceDefault(spec.CPU)
		cpuCount, cpuWhole := cpu.AsInt64()
		if *value < 0 || !cpuWhole || cpuCount <= 0 || cpuCount > math.MaxInt32 || cpuCount%int64(*value) != 0 {
			return p.skip("class vnumaNodeCount requires a divisible CPU size default")
		}
		quotient := cpuCount / int64(*value)
		if quotient < 0 || quotient > math.MaxInt32 {
			return p.skip("class vNUMA cores per node exceeds int32")
		}
		cores = int32(quotient)
		cps := ClassIntDefault(spec.CPUAdvanced.Topology.CoresPerSocket)
		if cps == nil || *cps <= 0 || (cores%*cps != 0 && *cps%cores != 0) {
			return p.skip("class vnumaNodeCount requires compatible coresPerSocket default")
		}
	}
	return p.set("virtualNuma.coresPerNumaNode", cores)
}

func (p classProjection) projectLatency(spec *VirtualMachineClassSpec) error {
	value := ClassEnumDefault(spec.CPUAdvanced.LatencySensitivity)
	if value == nil {
		return nil
	}
	var (
		level   string
		threads bool
	)
	switch VirtualMachineLatencySensitivityLevel(*value) {
	case VirtualMachineLatencySensitivityNormal:
		level = "normal"
	case VirtualMachineLatencySensitivityHigh:
		level = "high"
	case VirtualMachineLatencySensitivityHighWithHyperthreading:
		level, threads = "high", true
	default:
		return p.skip("unsupported class latencySensitivity %q", *value)
	}
	// The level goes first. When it cannot be rendered, for example because the
	// raw latencySensitivity is not an object, lenient projection leaves the
	// whole preset out rather than an orphaned simultaneousThreads.
	if err := p.doc.Set("latencySensitivity.level", level); err != nil {
		if p.lenient {
			return nil
		}
		return err
	}
	if threads {
		return p.set("simultaneousThreads", int32(2))
	}
	return nil
}

// classConfigSpecCreated is stored in the conversion annotation in place of a
// ConfigSpec when a class had none but conversion created one, so that restore
// can tell it from a ConfigSpec that was never stored. A JSON string cannot be
// a ConfigSpec, which is an object, so it cannot collide with a real `{}`.
const classConfigSpecCreated = `"vmoperator.vmware.com/class-configspec-created"`

// conversionRewritesConfigSpec reports whether converting the class to an older
// API and back would change its ConfigSpec bytes: typed presets render into it
// and promotion moves them out again, or it holds a promotable key. Only then
// does the residual ConfigSpec need to be preserved for an unchanged older
// write to restore it exactly.
func conversionRewritesConfigSpec(spec *VirtualMachineClassSpec) bool {
	if len(spec.ConfigSpec) == 0 && spec.CPUAdvanced == nil && spec.MemoryAdvanced == nil {
		return false
	}
	out := spec.DeepCopy()
	out.ConfigSpec = ProjectClassConfigSpecForOlderAPI(spec)
	if err := PromoteClassConfigSpec(out); err != nil {
		return false
	}
	return !bytes.Equal(out.ConfigSpec, spec.ConfigSpec)
}

// preserveClassCompute stores the compute policies an older API cannot
// represent, and the residual ConfigSpec when conversion rewrites it.
func preserveClassCompute(data, in *VirtualMachineClassSpec) {
	data.CPUAdvanced, data.MemoryAdvanced = in.CPUAdvanced, in.MemoryAdvanced
	if conversionRewritesConfigSpec(in) {
		data.ConfigSpec = in.ConfigSpec
		if len(data.ConfigSpec) == 0 {
			data.ConfigSpec = json.RawMessage(classConfigSpecCreated)
		}
	}
}

// computeRestore tracks how an older write is restored across the typed
// compute policies and the raw ConfigSpec, which hold the same settings.
//
// A setting must be in exactly one of them: a promoted policy and the raw key it
// came from must not both survive, and neither must both be dropped. The
// preserved raw ConfigSpec and the preserved nil policies therefore go back
// together, as a unit, and only when the older writer left the rest of the raw
// ConfigSpec alone. Otherwise the policies that promotion produced stay, and the
// raw ConfigSpec stays as the writer wrote it.
type computeRestore struct {
	// keepPromoted is set when the preserved raw ConfigSpec is not restored, so
	// a preserved nil policy must not replace a policy promoted from the raw
	// value the writer sent.
	keepPromoted bool
	// dropKeys are raw keys the writer changed or removed. They must not come
	// back with the preserved raw ConfigSpec.
	dropKeys []string
}

// A key the older writer changed or removed must not come back with the
// preserved raw ConfigSpec, whether the preserved policy is nil or only governs
// (has no default of its own) next to a raw key. A preserved policy that has a
// default renders over the raw key, so the raw key is stale then too.
func (r *computeRestore) boolPolicy(path string, dst **BoolPolicy, preserved, projected *BoolPolicy) {
	if !apiequality.Semantic.DeepEqual(*dst, projected) {
		r.dropKeys = append(r.dropKeys, path)
	}
	restoreBoolPolicy(dst, preserved, projected, r.keepPromoted)
}

func (r *computeRestore) intRange(path string, dst **IntRange, preserved, projected *IntRange) {
	if !apiequality.Semantic.DeepEqual(*dst, projected) {
		r.dropKeys = append(r.dropKeys, path)
	}
	restoreIntRange(dst, preserved, projected, r.keepPromoted)
}

func (r *computeRestore) enumPolicy(paths []string, dst **EnumPolicy, preserved, projected *EnumPolicy) {
	if !apiequality.Semantic.DeepEqual(*dst, projected) {
		r.dropKeys = append(r.dropKeys, paths...)
	}
	restoreEnumPolicy(dst, preserved, projected, r.keepPromoted)
}

func restoreClassCompute(dst, preserved, projected *VirtualMachineClassSpec) {
	rawStored := len(preserved.ConfigSpec) > 0
	// The raw ConfigSpec is restored only when the writer left it as projected.
	unit := rawStored && apiequality.Semantic.DeepEqual(dst.ConfigSpec, projected.ConfigSpec)
	r := &computeRestore{keepPromoted: rawStored && !unit}

	// Container-level comparisons use dst as the older API's write produced
	// it, before any field below is restored.
	dstCPU, dstMemory := dst.CPUAdvanced.DeepCopy(), dst.MemoryAdvanced.DeepCopy()
	var dstTopology, pTopology, jTopology *VirtualMachineClassCPUTopologySpec
	if dstCPU != nil {
		dstTopology = dstCPU.Topology
	}
	if preserved.CPUAdvanced != nil {
		pTopology = preserved.CPUAdvanced.Topology
	}
	if projected.CPUAdvanced != nil {
		jTopology = projected.CPUAdvanced.Topology
	}

	initClassCompute(dst)
	// Promotion produced this cores per socket from the raw numCoresPerSocket.
	promotedCoresPerSocket := dst.CPUAdvanced.Topology.CoresPerSocket.DeepCopy()
	p, j := preserved.DeepCopy(), projected.DeepCopy()
	initClassCompute(p)
	initClassCompute(j)
	dstFields, pFields, jFields := classComputeBoolFields(dst), classComputeBoolFields(p), classComputeBoolFields(j)
	for i := range dstFields {
		r.boolPolicy(dstFields[i].path, dstFields[i].policy, *pFields[i].policy, *jFields[i].policy)
	}
	r.enumPolicy([]string{"latencySensitivity.level", "simultaneousThreads"},
		&dst.CPUAdvanced.LatencySensitivity, p.CPUAdvanced.LatencySensitivity, j.CPUAdvanced.LatencySensitivity)
	r.intRange("numCoresPerSocket",
		&dst.CPUAdvanced.Topology.CoresPerSocket, p.CPUAdvanced.Topology.CoresPerSocket, j.CPUAdvanced.Topology.CoresPerSocket)
	// An older writer sees and writes coresPerNumaNode, so the node count it
	// means is the one derived from that value and the new CPU count, which
	// promotion already put in dst. The usual rule then applies to it.
	r.intRange("virtualNuma.coresPerNumaNode",
		&dst.CPUAdvanced.Topology.VNUMANodeCount, p.CPUAdvanced.Topology.VNUMANodeCount, j.CPUAdvanced.Topology.VNUMANodeCount)

	// A typed node count is derived from the typed cores per socket, and the
	// class is not valid without it. When the node count stays typed because
	// the writer changed it, or the CPU count it follows, cores per socket stays
	// typed too, even though the writer left numCoresPerSocket itself alone and
	// the preserved nil policy would otherwise move it back to the raw
	// ConfigSpec.
	topology := dst.CPUAdvanced.Topology
	if nodes := ClassIntDefault(topology.VNUMANodeCount); nodes != nil && *nodes > 0 &&
		ClassIntDefault(topology.CoresPerSocket) == nil && promotedCoresPerSocket != nil {
		topology.CoresPerSocket = promotedCoresPerSocket
		r.dropKeys = append(r.dropKeys, "numCoresPerSocket")
	}
	trimClassCompute(dst)

	// An empty container survives only when nothing inside it changed. When the
	// preserved raw ConfigSpec is not restored, the per-field restores above
	// already merged the preserved typed policies with the promoted ones, and a
	// container-level restore would drop the promoted ones.
	if !r.keepPromoted && apiequality.Semantic.DeepEqual(dstTopology, jTopology) && pTopology != nil {
		if dst.CPUAdvanced == nil {
			dst.CPUAdvanced = &VirtualMachineClassCPUAdvancedSpec{}
		}
		dst.CPUAdvanced.Topology = pTopology.DeepCopy()
	}
	if !r.keepPromoted && apiequality.Semantic.DeepEqual(dstCPU, projected.CPUAdvanced) {
		dst.CPUAdvanced = preserved.CPUAdvanced.DeepCopy()
	}
	if !r.keepPromoted && apiequality.Semantic.DeepEqual(dstMemory, projected.MemoryAdvanced) {
		dst.MemoryAdvanced = preserved.MemoryAdvanced.DeepCopy()
	}

	if unit {
		want := preserved.ConfigSpec
		if string(want) == classConfigSpecCreated {
			want = nil
		}
		dst.ConfigSpec = dropClassConfigSpecKeys(want, r.dropKeys)
	}
}

// dropClassConfigSpecKeys removes keys from a raw ConfigSpec. It returns the
// ConfigSpec untouched when there is nothing to remove or it cannot be edited.
func dropClassConfigSpecKeys(raw json.RawMessage, keys []string) json.RawMessage {
	if len(keys) == 0 || len(raw) == 0 {
		return raw
	}
	doc, err := ParseClassConfigSpec(raw)
	if err != nil {
		return raw
	}
	for _, key := range keys {
		// A raw simultaneousThreads of 1 is not owned by the latency policy.
		if key == "simultaneousThreads" {
			var threads int32
			if ok, err := doc.Get(key, &threads); err == nil && ok && threads == 1 {
				continue
			}
		}
		if err := doc.Delete(key); err != nil {
			return raw
		}
	}
	out, err := doc.Marshal()
	if err != nil {
		return raw
	}
	return out
}

// restoreBoolPolicy restores the preserved policy when an older writer left the
// projected default alone. When the writer changed the default, the preserved
// governance (allowOverride) stays and only the default is taken.
func restoreBoolPolicy(dst **BoolPolicy, preserved, projected *BoolPolicy, keepPromoted bool) {
	// A preserved policy that only governs (no default) sits next to a raw key
	// promotion turned into the default in dst. When the preserved raw
	// ConfigSpec is not restored, that default must be merged into the preserved
	// policy, not replaced by it, or the setting is lost from both places.
	takesPromoted := keepPromoted && preserved != nil && preserved.Default == nil &&
		*dst != nil && (*dst).Default != nil
	if apiequality.Semantic.DeepEqual(*dst, projected) && !takesPromoted {
		if !keepPromoted || preserved != nil {
			*dst = preserved.DeepCopy()
		}
		return
	}
	if preserved != nil && *dst != nil && (*dst).Default != nil {
		c := preserved.DeepCopy()
		v := *(*dst).Default
		c.Default = &v
		*dst = c
	}
}

// restoreIntRange is restoreBoolPolicy for integer ranges. A new default
// outside the preserved bounds replaces the policy with the older writer's
// value, as an edited resource does.
func restoreIntRange(dst **IntRange, preserved, projected *IntRange, keepPromoted bool) {
	// A preserved policy that only governs (no default) sits next to a raw key
	// promotion turned into the default in dst. When the preserved raw
	// ConfigSpec is not restored, that default must be merged into the preserved
	// policy, not replaced by it, or the setting is lost from both places.
	takesPromoted := keepPromoted && preserved != nil && preserved.Default == nil &&
		*dst != nil && (*dst).Default != nil
	if apiequality.Semantic.DeepEqual(*dst, projected) && !takesPromoted {
		if !keepPromoted || preserved != nil {
			*dst = preserved.DeepCopy()
		}
		return
	}
	if preserved != nil && *dst != nil && (*dst).Default != nil {
		v := *(*dst).Default
		if (preserved.Min == nil || v >= *preserved.Min) && (preserved.Max == nil || v <= *preserved.Max) {
			c := preserved.DeepCopy()
			c.Default = &v
			*dst = c
		}
	}
}

// restoreEnumPolicy is restoreBoolPolicy for enums. A new default outside the
// preserved allowed values replaces the policy with the older writer's value.
func restoreEnumPolicy(dst **EnumPolicy, preserved, projected *EnumPolicy, keepPromoted bool) {
	// A preserved policy that only governs (no default) sits next to a raw key
	// promotion turned into the default in dst. When the preserved raw
	// ConfigSpec is not restored, that default must be merged into the preserved
	// policy, not replaced by it, or the setting is lost from both places.
	takesPromoted := keepPromoted && preserved != nil && preserved.Default == nil &&
		*dst != nil && (*dst).Default != nil
	if apiequality.Semantic.DeepEqual(*dst, projected) && !takesPromoted {
		if !keepPromoted || preserved != nil {
			*dst = preserved.DeepCopy()
		}
		return
	}
	if preserved != nil && *dst != nil && (*dst).Default != nil {
		v := *(*dst).Default
		if preserved.Allowed == nil || slices.Contains(*preserved.Allowed, v) {
			c := preserved.DeepCopy()
			c.Default = &v
			*dst = c
		}
	}
}
