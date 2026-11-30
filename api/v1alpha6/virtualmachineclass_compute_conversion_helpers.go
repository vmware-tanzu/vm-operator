// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"bytes"
	"encoding/json"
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

func projectClassCompute(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument) error {
	projected := spec.DeepCopy()
	initClassCompute(projected)
	for _, field := range classComputeBoolFields(projected) {
		if value := ClassBoolDefault(*field.policy); value != nil {
			if err := doc.Set(field.path, *value); err != nil {
				return err
			}
		}
	}
	if err := projectClassCPUTopology(projected, doc); err != nil {
		return err
	}
	return projectClassLatency(projected, doc)
}

func projectClassCPUTopology(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument) error {
	if value := ClassIntDefault(spec.CPUAdvanced.Topology.CoresPerSocket); value != nil {
		if err := doc.Set("numCoresPerSocket", *value); err != nil {
			return err
		}
	}
	if value := ClassIntDefault(spec.CPUAdvanced.Topology.VNUMANodeCount); value != nil {
		var cores int32
		if *value == 0 {
			cores = 0
		} else {
			cpu := ClassResourceDefault(spec.CPU)
			cpuCount, cpuWhole := cpu.AsInt64()
			// A node count that cannot be derived from the CPU size is left
			// out of the older view rather than failing the conversion; the
			// conversion annotation still keeps the policy.
			if *value < 0 || !cpuWhole || cpuCount <= 0 || cpuCount > math.MaxInt32 || cpuCount%int64(*value) != 0 {
				return nil
			}
			quotient := cpuCount / int64(*value)
			if quotient < 0 || quotient > math.MaxInt32 {
				return nil
			}
			cores = int32(quotient)
			cps := ClassIntDefault(spec.CPUAdvanced.Topology.CoresPerSocket)
			if cps == nil || *cps <= 0 || (cores%*cps != 0 && *cps%cores != 0) {
				return nil
			}
		}
		if err := doc.Set("virtualNuma.coresPerNumaNode", cores); err != nil {
			return err
		}
	}
	return nil
}

func projectClassLatency(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument) error {
	if value := ClassEnumDefault(spec.CPUAdvanced.LatencySensitivity); value != nil {
		var level string
		switch VirtualMachineLatencySensitivityLevel(*value) {
		case VirtualMachineLatencySensitivityNormal:
			level = "normal"
		case VirtualMachineLatencySensitivityHigh:
			level = "high"
		case VirtualMachineLatencySensitivityHighWithHyperthreading:
			level = "high"
			if err := doc.Set("simultaneousThreads", int32(2)); err != nil {
				return err
			}
		default:
			// An unsupported level is left out of the older view.
			return nil
		}
		if err := doc.Set("latencySensitivity.level", level); err != nil {
			return err
		}
	}
	return nil
}

// classConfigSpecEmpty is stored in the conversion annotation when a class had
// no ConfigSpec but conversion created one, so that restore can tell it from a
// ConfigSpec that was never stored.
const classConfigSpecEmpty = "{}"

// conversionRewritesConfigSpec reports whether converting the class to an older
// API and back would change its ConfigSpec bytes: typed presets render into it
// and promotion moves them out again, or it holds a promotable key. Only then
// does the residual ConfigSpec need to be preserved for an unchanged older
// write to restore it exactly.
func conversionRewritesConfigSpec(spec *VirtualMachineClassSpec) bool {
	if len(spec.ConfigSpec) == 0 && spec.CPUAdvanced == nil && spec.MemoryAdvanced == nil {
		return false
	}
	raw, err := ProjectClassConfigSpec(spec)
	if err != nil {
		return false
	}
	out := spec.DeepCopy()
	out.ConfigSpec = raw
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
			data.ConfigSpec = json.RawMessage(classConfigSpecEmpty)
		}
	}
}

func restoreClassCompute(dst, preserved, projected *VirtualMachineClassSpec) {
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
	p, j := preserved.DeepCopy(), projected.DeepCopy()
	initClassCompute(p)
	initClassCompute(j)
	dstFields, pFields, jFields := classComputeBoolFields(dst), classComputeBoolFields(p), classComputeBoolFields(j)
	for i := range dstFields {
		restoreBoolPolicy(dstFields[i].policy, *pFields[i].policy, *jFields[i].policy)
	}
	restoreEnumPolicy(&dst.CPUAdvanced.LatencySensitivity, p.CPUAdvanced.LatencySensitivity, j.CPUAdvanced.LatencySensitivity)
	restoreIntRange(&dst.CPUAdvanced.Topology.CoresPerSocket, p.CPUAdvanced.Topology.CoresPerSocket, j.CPUAdvanced.Topology.CoresPerSocket)
	dstNodes := dst.CPUAdvanced.Topology.VNUMANodeCount
	restoreIntRange(&dst.CPUAdvanced.Topology.VNUMANodeCount, p.CPUAdvanced.Topology.VNUMANodeCount, j.CPUAdvanced.Topology.VNUMANodeCount)
	// An older writer that changes only the CPU count leaves the raw cores per
	// NUMA node as projected, which moves the derived node count. The writer
	// did not touch the node count, so keep the preserved one.
	if !apiequality.Semantic.DeepEqual(dstNodes, j.CPUAdvanced.Topology.VNUMANodeCount) &&
		p.CPUAdvanced.Topology.VNUMANodeCount != nil &&
		coresPerNode(dst.CPU, dstNodes) != 0 &&
		coresPerNode(dst.CPU, dstNodes) == coresPerNode(projected.CPU, j.CPUAdvanced.Topology.VNUMANodeCount) {

		dst.CPUAdvanced.Topology.VNUMANodeCount = p.CPUAdvanced.Topology.VNUMANodeCount.DeepCopy()
	}
	trimClassCompute(dst)

	// An empty container survives only when nothing inside it changed.
	if apiequality.Semantic.DeepEqual(dstTopology, jTopology) && pTopology != nil {
		if dst.CPUAdvanced == nil {
			dst.CPUAdvanced = &VirtualMachineClassCPUAdvancedSpec{}
		}
		dst.CPUAdvanced.Topology = pTopology.DeepCopy()
	}
	if apiequality.Semantic.DeepEqual(dstCPU, projected.CPUAdvanced) {
		dst.CPUAdvanced = preserved.CPUAdvanced.DeepCopy()
	}
	if apiequality.Semantic.DeepEqual(dstMemory, projected.MemoryAdvanced) {
		dst.MemoryAdvanced = preserved.MemoryAdvanced.DeepCopy()
	}
	if len(preserved.ConfigSpec) > 0 {
		want := preserved.ConfigSpec
		if string(want) == classConfigSpecEmpty {
			want = nil
		}
		restoreUnchangedClassPolicy(&dst.ConfigSpec, want, projected.ConfigSpec)
	}
}

// coresPerNode returns the CPU default divided by the node count default, or
// zero when either is missing or not whole.
func coresPerNode(cpu *ResourceQuantityRange, nodes *IntRange) int64 {
	q := ClassResourceDefault(cpu)
	count, whole := q.AsInt64()
	n := ClassIntDefault(nodes)
	if !whole || n == nil || *n <= 0 || count <= 0 || count%int64(*n) != 0 {
		return 0
	}
	return count / int64(*n)
}

// restoreBoolPolicy restores the preserved policy when an older writer left the
// projected default alone. When the writer changed the default, the preserved
// governance (allowOverride) stays and only the default is taken.
func restoreBoolPolicy(dst **BoolPolicy, preserved, projected *BoolPolicy) {
	if apiequality.Semantic.DeepEqual(*dst, projected) {
		*dst = preserved.DeepCopy()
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
func restoreIntRange(dst **IntRange, preserved, projected *IntRange) {
	if apiequality.Semantic.DeepEqual(*dst, projected) {
		*dst = preserved.DeepCopy()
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
func restoreEnumPolicy(dst **EnumPolicy, preserved, projected *EnumPolicy) {
	if apiequality.Semantic.DeepEqual(*dst, projected) {
		*dst = preserved.DeepCopy()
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
