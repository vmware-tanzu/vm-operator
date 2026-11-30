// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"encoding/json"
	"fmt"
	"math"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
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
			*field.policy = FixedClassBool(value)
			if err := doc.Delete(field.path); err != nil {
				return err
			}
		}
	}
	if err := promoteClassCPUTopology(spec, doc); err != nil {
		return err
	}
	if err := promoteClassLatency(spec, doc); err != nil {
		return err
	}
	return promoteClassMemoryAllocation(spec, doc)
}

// classMemoryAllocationKeys are the fields of a ConfigSpec memory allocation
// that conversion understands. An allocation with any other field stays in
// ConfigSpec, where the provider keeps applying it unchanged.
var classMemoryAllocationKeys = map[string]struct{}{
	"_typeName":             {},
	"reservation":           {},
	"limit":                 {},
	"expandableReservation": {},
	"shares":                {},
}

// promoteClassMemoryAllocation moves a ConfigSpec memory allocation, which is
// in MB, into resources.requests.memory and resources.limits.memory, which are
// in bytes. The provider applies a ConfigSpec allocation only when the typed
// resources do not set memory, so the allocation is promoted only then. An
// allocation that conversion cannot represent without a behavior change, such
// as one with non-default shares, stays in ConfigSpec.
func promoteClassMemoryAllocation(
	spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument) error {

	if spec.Resources.Requests.Memory != nil || spec.Resources.Limits.Memory != nil {
		return nil
	}

	var fields map[string]json.RawMessage
	if ok, err := doc.Get("memoryAllocation", &fields); err != nil || !ok {
		return nil //nolint:nilerr // An unreadable allocation stays raw.
	}
	for key := range fields {
		if _, ok := classMemoryAllocationKeys[key]; !ok {
			return nil
		}
	}

	var allocation struct {
		Reservation           *int64 `json:"reservation"`
		Limit                 *int64 `json:"limit"`
		ExpandableReservation *bool  `json:"expandableReservation"`
		Shares                *struct {
			Level string `json:"level"`
		} `json:"shares"`
	}
	if ok, err := doc.Get("memoryAllocation", &allocation); err != nil || !ok {
		return nil //nolint:nilerr // An unreadable allocation stays raw.
	}
	if allocation.ExpandableReservation != nil && *allocation.ExpandableReservation {
		return nil
	}
	if allocation.Shares != nil && allocation.Shares.Level != "normal" {
		return nil
	}

	const maxMB = math.MaxInt64 >> 20
	reservation, limit := int64(0), int64(-1)
	if allocation.Reservation != nil {
		reservation = *allocation.Reservation
	}
	if allocation.Limit != nil {
		limit = *allocation.Limit
	}
	// A zero limit has no meaning to the provider's unlimited encoding, so
	// leave it for the provider to read as written.
	if reservation < 0 || reservation > maxMB || limit == 0 || limit < -1 || limit > maxMB {
		return nil
	}

	if reservation > 0 {
		spec.Resources.Requests.Memory = FixedClassResource(
			*resource.NewQuantity(reservation<<20, resource.BinarySI))
	}
	if limit > 0 {
		spec.Resources.Limits.Memory = FixedClassResource(
			*resource.NewQuantity(limit<<20, resource.BinarySI))
	}
	return doc.Delete("memoryAllocation")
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
			allowed := []string{selected}
			required := true
			spec.CPUAdvanced.LatencySensitivity = &EnumPolicy{Default: &selected, Allowed: &allowed, Required: &required}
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
			if *value < 0 || !cpuWhole || cpuCount <= 0 || cpuCount > math.MaxInt32 || cpuCount%int64(*value) != 0 {
				return fmt.Errorf("class vnumaNodeCount requires a divisible CPU size default")
			}
			quotient := cpuCount / int64(*value)
			if quotient < 0 || quotient > math.MaxInt32 {
				return fmt.Errorf("class vNUMA cores per node exceeds int32")
			}
			cores = int32(quotient)
			cps := ClassIntDefault(spec.CPUAdvanced.Topology.CoresPerSocket)
			if cps == nil || *cps <= 0 || (cores%*cps != 0 && *cps%cores != 0) {
				return fmt.Errorf("class vnumaNodeCount requires compatible coresPerSocket default")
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
			return fmt.Errorf("unsupported class latencySensitivity %q", *value)
		}
		if VirtualMachineLatencySensitivityLevel(*value) != VirtualMachineLatencySensitivityHighWithHyperthreading {
			var threads int32
			if ok, err := doc.Get("simultaneousThreads", &threads); err != nil {
				return err
			} else if ok && threads != 1 {
				if err := doc.Set("simultaneousThreads", int32(1)); err != nil {
					return err
				}
			}
		}
		if err := doc.Set("latencySensitivity.level", level); err != nil {
			return err
		}
	}
	return nil
}

// classComputeConfigSpecKeys are the top-level ConfigSpec keys that conversion
// promotes to typed fields or rewrites.
var classComputeConfigSpecKeys = []string{
	"cpuHotAddEnabled", "cpuHotRemoveEnabled", "flags", "nestedHVEnabled",
	"vPMCEnabled", "memoryHotAddEnabled", "memoryReservationLockedToMax",
	"numCoresPerSocket", "virtualNuma", "latencySensitivity",
	"simultaneousThreads", "memoryAllocation",
}

// classHasComputeState reports whether conversion rewrites the class's
// ConfigSpec: the class has typed compute policies, or its ConfigSpec holds a
// key that conversion would promote. The residual ConfigSpec must then be
// preserved, so that an unchanged older write restores the class exactly,
// including a promotable key that has no typed policy.
func classHasComputeState(spec *VirtualMachineClassSpec) bool {
	if spec.CPUAdvanced != nil || spec.MemoryAdvanced != nil {
		return true
	}
	if len(spec.ConfigSpec) == 0 {
		return false
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(spec.ConfigSpec, &root); err != nil {
		return false
	}
	for _, key := range classComputeConfigSpecKeys {
		if _, ok := root[key]; ok {
			return true
		}
	}
	return false
}

// preserveClassCompute stores the compute policies an older API cannot
// represent, and the residual ConfigSpec when conversion rewrites it.
func preserveClassCompute(data, in *VirtualMachineClassSpec) {
	data.CPUAdvanced, data.MemoryAdvanced = in.CPUAdvanced, in.MemoryAdvanced
	if classHasComputeState(in) {
		data.ConfigSpec = in.ConfigSpec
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
		restoreUnchangedClassPolicy(dstFields[i].policy, *pFields[i].policy, *jFields[i].policy)
	}
	restoreUnchangedClassPolicy(&dst.CPUAdvanced.LatencySensitivity, p.CPUAdvanced.LatencySensitivity, j.CPUAdvanced.LatencySensitivity)
	restoreUnchangedClassPolicy(&dst.CPUAdvanced.Topology.CoresPerSocket, p.CPUAdvanced.Topology.CoresPerSocket, j.CPUAdvanced.Topology.CoresPerSocket)
	restoreUnchangedClassPolicy(&dst.CPUAdvanced.Topology.VNUMANodeCount, p.CPUAdvanced.Topology.VNUMANodeCount, j.CPUAdvanced.Topology.VNUMANodeCount)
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
	if classHasComputeState(preserved) {
		restoreUnchangedClassPolicy(&dst.ConfigSpec, preserved.ConfigSpec, projected.ConfigSpec)
	}
}
