// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
)

type classComputeBoolField struct {
	path   string
	policy **BoolPolicy
}

func initClassCompute(spec *VirtualMachineClassSpec) {
	if spec.CPUAdvanced == nil {
		spec.CPUAdvanced = &VirtualMachineClassCPUAdvancedPolicy{}
	}
	if spec.MemoryAdvanced == nil {
		spec.MemoryAdvanced = &VirtualMachineClassMemoryAdvancedPolicy{}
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
		if apiequality.Semantic.DeepEqual(*spec.CPUAdvanced, VirtualMachineClassCPUAdvancedPolicy{}) {
			spec.CPUAdvanced = nil
		}
	}
	if spec.MemoryAdvanced != nil && apiequality.Semantic.DeepEqual(*spec.MemoryAdvanced, VirtualMachineClassMemoryAdvancedPolicy{}) {
		spec.MemoryAdvanced = nil
	}
}

func classComputeBoolFields(spec *VirtualMachineClassSpec) []classComputeBoolField {
	return []classComputeBoolField{
		{"cpuHotAddEnabled", &spec.CPUAdvanced.HotAddEnabled},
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
			*field.policy = FixedClassBool(value)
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
		spec.CPUAdvanced.Topology.CoresPerSocket = FixedClassInt(cores)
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
			spec.CPUAdvanced.Topology.VNUMANodeCount = FixedClassInt(*count)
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
			spec.CPUAdvanced.LatencySensitivity = FixedClassEnum(selected)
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

// preserveClassCompute stores the compute policies an older API cannot
// represent. Conversion renders the presets into the ConfigSpec and promotion
// takes them out again, which leaves nothing but a type name behind, and an
// emptied ConfigSpec is omitted. A class with no ConfigSpec, or one that holds
// no setting, is stored so that restore can put it back as it was: a marker
// when there was none.
func preserveClassCompute(data, in *VirtualMachineClassSpec) {
	data.Advanced, data.CPUAdvanced, data.MemoryAdvanced = in.Advanced, in.CPUAdvanced, in.MemoryAdvanced
	// The hardware version is rendered into the ConfigSpec too, so a class
	// that has a default needs its ConfigSpec stored like one with presets.
	if in.Advanced == nil && in.CPUAdvanced == nil && in.MemoryAdvanced == nil &&
		ClassHardwareVersionDefault(in) == 0 && len(elevatedClassSharesKeys(in)) == 0 {
		return
	}
	switch {
	case in.Advanced != nil && classExtraConfigUnprojectable(in.ConfigSpec):
		data.ConfigSpec = in.ConfigSpec
	case len(in.ConfigSpec) == 0:
		data.ConfigSpec = json.RawMessage(classConfigSpecCreated)
	case classConfigSpecHoldsNothing(in.ConfigSpec):
		data.ConfigSpec = in.ConfigSpec
	}
}

// classConfigSpecHoldsNothing reports whether a ConfigSpec is an object with no
// setting, such as `{}` or one with only its type name.
func classConfigSpecHoldsNothing(raw json.RawMessage) bool {
	doc, err := ParseClassConfigSpec(raw)
	return err == nil && classConfigSpecObjectEmpty(doc.root)
}

// restoreClassCompute restores the typed compute policies an older writer did
// not change. A setting is in exactly one of the typed policy and the raw
// ConfigSpec: up-conversion always promotes a raw key the typed field can
// express, so the restore only has to decide, per policy, between the preserved
// policy and the one promotion produced from the older writer's value.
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
	// An older writer sees and writes coresPerNumaNode, so the node count it
	// means is the one derived from that value and the new CPU count, which
	// promotion already put in dst. The usual rule then applies to it.
	restoreIntRange(&dst.CPUAdvanced.Topology.VNUMANodeCount, p.CPUAdvanced.Topology.VNUMANodeCount, j.CPUAdvanced.Topology.VNUMANodeCount)
	trimClassCompute(dst)

	// An empty container survives only when nothing inside it changed.
	if apiequality.Semantic.DeepEqual(dstTopology, jTopology) && pTopology != nil {
		if dst.CPUAdvanced == nil {
			dst.CPUAdvanced = &VirtualMachineClassCPUAdvancedPolicy{}
		}
		dst.CPUAdvanced.Topology = pTopology.DeepCopy()
	}
	if apiequality.Semantic.DeepEqual(dstCPU, projected.CPUAdvanced) {
		dst.CPUAdvanced = preserved.CPUAdvanced.DeepCopy()
	}
	if apiequality.Semantic.DeepEqual(dstMemory, projected.MemoryAdvanced) {
		dst.MemoryAdvanced = preserved.MemoryAdvanced.DeepCopy()
	}

	// A ConfigSpec that held nothing, or that conversion created for the
	// rendered presets, goes back as it was when the writer left the rest of it
	// alone.
	if len(preserved.ConfigSpec) > 0 && apiequality.Semantic.DeepEqual(dst.ConfigSpec, projected.ConfigSpec) {
		dst.ConfigSpec = preserved.ConfigSpec
		if string(dst.ConfigSpec) == classConfigSpecCreated {
			dst.ConfigSpec = nil
		}
	}

	// A typed default supplies its setting, so a raw copy that promotion left
	// behind because it could not express the value is stale.
	DropElevatedClassConfigSpecKeys(dst)
}

// restoreBoolPolicy restores the preserved policy when an older writer left the
// projected default alone. When the writer changed the default, the preserved
// governance (allowOverride) stays and only the default is taken; promotion
// already produced a fixed policy from the writer's value when there is none.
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
// outside the preserved bounds keeps the fixed policy promotion produced from
// the older writer's value, as an edited resource does.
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
// preserved allowed values keeps the fixed policy promotion produced from the
// older writer's value.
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

// ElevatedClassConfigSpecKeys returns the raw ConfigSpec paths that a typed
// default in the class supplies, so a raw copy is stale. A typed policy without
// a default supplies nothing, and a raw simultaneousThreads is owned by the
// typed latency only for HighWithHyperthreading, as in projection.
func ElevatedClassConfigSpecKeys(spec *VirtualMachineClassSpec) []string {
	keys := append(elevatedClassSharesKeys(spec), elevatedClassAllocationKeys(spec)...)
	if spec.CPUAdvanced == nil && spec.MemoryAdvanced == nil {
		return appendClassHardwareVersionKey(keys, spec)
	}
	probe := spec.DeepCopy()
	initClassCompute(probe)
	for _, field := range classComputeBoolFields(probe) {
		if ClassBoolDefault(*field.policy) != nil {
			keys = append(keys, field.path)
		}
	}
	if ClassIntDefault(probe.CPUAdvanced.Topology.CoresPerSocket) != nil {
		keys = append(keys, "numCoresPerSocket")
	}
	if ClassIntDefault(probe.CPUAdvanced.Topology.VNUMANodeCount) != nil {
		keys = append(keys, "virtualNuma.coresPerNumaNode")
	}
	if level := ClassEnumDefault(probe.CPUAdvanced.LatencySensitivity); level != nil {
		keys = append(keys, "latencySensitivity.level")
		if VirtualMachineLatencySensitivityLevel(*level) == VirtualMachineLatencySensitivityHighWithHyperthreading {
			keys = append(keys, "simultaneousThreads")
		}
	}
	return appendClassHardwareVersionKey(keys, spec)
}

// appendClassHardwareVersionKey adds the ConfigSpec version when the class's
// hardware version default supplies it.
func appendClassHardwareVersionKey(keys []string, spec *VirtualMachineClassSpec) []string {
	if ClassHardwareVersionDefault(spec) != 0 {
		keys = append(keys, classConfigSpecVersionKey)
	}
	return keys
}

// DropElevatedClassConfigSpecKeys removes from the class's raw ConfigSpec every
// key a typed default supplies, and reports whether it removed any. A
// ConfigSpec that cannot be edited is left as it is.
func DropElevatedClassConfigSpecKeys(spec *VirtualMachineClassSpec) bool {
	keys := ElevatedClassConfigSpecKeys(spec)
	if len(keys) == 0 || len(spec.ConfigSpec) == 0 {
		return false
	}
	doc, err := ParseClassConfigSpec(spec.ConfigSpec)
	if err != nil {
		return false
	}
	changed := false
	for _, key := range keys {
		var raw json.RawMessage
		if ok, err := doc.Get(key, &raw); err != nil || !ok {
			continue
		}
		if err := doc.Delete(key); err != nil {
			return false
		}
		changed = true
	}
	if !changed {
		return false
	}
	out, err := doc.Marshal()
	if err != nil {
		return false
	}
	spec.ConfigSpec = out
	return true
}

// ExpressibleClassConfigSpecKeys returns the raw ConfigSpec paths that hold a
// value a typed field can express, such as numCoresPerSocket or a boolean. A
// v1alpha6 write must use the typed field for these. A value a typed field
// cannot express, such as a latency level of low, stays raw and is not listed.
// The typed fields in the class are ignored, so call it after
// DropElevatedClassConfigSpecKeys to see only the keys the typed fields do not
// already supply.
func ExpressibleClassConfigSpecKeys(spec *VirtualMachineClassSpec) []string {
	if len(spec.ConfigSpec) == 0 {
		return nil
	}
	probe := spec.DeepCopy()
	probe.Advanced, probe.CPUAdvanced, probe.MemoryAdvanced = nil, nil, nil
	probe.Resources = VirtualMachineClassResources{}
	if err := PromoteClassConfigSpec(probe); err != nil {
		return nil
	}
	doc, err := ParseClassConfigSpec(spec.ConfigSpec)
	if err != nil {
		return nil
	}
	var keys []string
	for _, key := range ElevatedClassConfigSpecKeys(probe) {
		// A v1alpha6 write may keep the shares in the ConfigSpec.
		if key == classCPUSharesKey || key == classMemorySharesKey {
			continue
		}
		var raw json.RawMessage
		if ok, err := doc.Get(key, &raw); err == nil && ok && !slices.Contains(classAllocationLeafPaths(), key) {
			keys = append(keys, key)
		}
	}
	// An allocation value is expressible when promotion moves it.
	promoted, err := ParseClassConfigSpec(probe.ConfigSpec)
	if err != nil {
		return keys
	}
	for _, key := range classAllocationLeafPaths() {
		var raw json.RawMessage
		if ok, err := doc.Get(key, &raw); err != nil || !ok {
			continue
		}
		if ok, err := promoted.Get(key, &raw); err == nil && !ok {
			keys = append(keys, key)
		}
	}
	return keys
}

// UnexpressibleClassConfigSpecKeys returns the raw ConfigSpec paths that a
// typed field covers, but whose value in the class is one the typed field
// cannot express, such as a latency level of low or a NUMA node size that does
// not fit the CPU count. They are left raw, so a write that keeps them gets a
// warning that names the path.
func UnexpressibleClassConfigSpecKeys(spec *VirtualMachineClassSpec) []string {
	if len(spec.ConfigSpec) == 0 {
		return nil
	}
	doc, err := ParseClassConfigSpec(spec.ConfigSpec)
	if err != nil {
		return nil
	}
	all := spec.DeepCopy()
	initClassCompute(all)
	for _, field := range classComputeBoolFields(all) {
		*field.policy = FixedClassBool(true)
	}
	all.CPUAdvanced.Topology.CoresPerSocket = FixedClassInt(1)
	all.CPUAdvanced.Topology.VNUMANodeCount = FixedClassInt(1)
	all.CPUAdvanced.LatencySensitivity = FixedClassEnum(string(VirtualMachineLatencySensitivityHighWithHyperthreading))
	one := int32(1)
	all.Hardware.Version = &IntRange{Default: &one}
	frequency, quantity := FixedClassCPUFrequency(1), FixedClassResource(*resource.NewQuantity(1, resource.BinarySI))
	all.Resources = VirtualMachineClassResources{
		Requests: VirtualMachineClassResourceSpec{CPUFrequency: frequency, Memory: quantity},
		Limits:   VirtualMachineClassResourceSpec{CPUFrequency: frequency, Memory: quantity},
	}

	expressible := map[string]bool{}
	for _, key := range ExpressibleClassConfigSpecKeys(spec) {
		expressible[key] = true
	}
	var keys []string
	for _, key := range ElevatedClassConfigSpecKeys(all) {
		var raw json.RawMessage
		if ok, err := doc.Get(key, &raw); err == nil && ok && !expressible[key] {
			keys = append(keys, key)
		}
	}
	return keys
}
