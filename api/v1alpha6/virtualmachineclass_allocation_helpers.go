// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// This file moves the reservation and limit of a class ConfigSpec's
// cpuAllocation and memoryAllocation into the typed class resources, and back.
//
// An allocation object that stays in the ConfigSpec, even an empty one, means
// that the typed values of that resource extend the ConfigSpec allocation: the
// provider overlays them on it, and an older API reads them in the ConfigSpec.
// With no allocation object the typed values are a policies.resources
// allocation, which replaces the whole allocation. A conversion therefore keeps
// the object when it moves the leaves, and removes it when policies.resources
// sets the resource.

package v1alpha6

import (
	"encoding/json"
	"math"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ClassAllocationAnnotationKey is the annotation that records what an older
// API version wrote about a class's allocation that the typed resources and the
// ConfigSpec of this version cannot hold: a ConfigSpec allocation that
// policies.resources replaced, and a policies.resources limit of -1 next to a
// ConfigSpec allocation. The value is a JSON encoded classAllocationRecords.
const ClassAllocationAnnotationKey = "vmoperator.vmware.com/class-configspec-allocation"

// ClassLegacyAllocation is the policies.resources request and limit of one
// resource, as an older API version holds them.
//
// +kubebuilder:object:generate=false
type ClassLegacyAllocation struct {
	Request *resource.Quantity
	Limit   *resource.Quantity
}

type classAllocationRecord struct {
	// Dropped is the ConfigSpec allocation that policies.resources replaced.
	Dropped json.RawMessage `json:"dropped,omitempty"`
	// Unlimited records a policies.resources limit of -1 next to a ConfigSpec
	// allocation, which does not replace that allocation.
	Unlimited bool `json:"unlimited,omitempty"`
	// NoLimitLeaf records that the ConfigSpec allocation next to such a limit
	// had no limit of its own.
	NoLimitLeaf bool `json:"noLimitLeaf,omitempty"`
}

func (r classAllocationRecord) isZero() bool {
	return len(r.Dropped) == 0 && !r.Unlimited && !r.NoLimitLeaf
}

type classAllocationRecords struct {
	CPU    classAllocationRecord `json:"cpu,omitempty"`
	Memory classAllocationRecord `json:"memory,omitempty"`
}

const (
	classCPUAllocationKey    = "cpuAllocation"
	classMemoryAllocationKey = "memoryAllocation"
	classReservationLeaf     = "reservation"
	classLimitLeaf           = "limit"
	classUnlimitedLeafValue  = -1

	// The largest MiB that fits in an int64 number of bytes, and a CPU
	// frequency that fits the length of a CPUFrequency.
	classMaxMemoryMB = math.MaxInt64 >> 20
	classMaxCPUMHz   = 1_000_000_000_000
)

// allocation returns the named allocation object, or nil when the ConfigSpec
// has none, or when it is not an object.
func (d *ClassConfigSpecDocument) allocation(key string) map[string]json.RawMessage {
	raw, ok := d.root[key]
	if !ok {
		return nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil
	}
	return object
}

// setAllocation writes an allocation object, keeping it even when it is empty.
func (d *ClassConfigSpecDocument) setAllocation(key string, object map[string]json.RawMessage) error {
	raw, err := json.Marshal(object)
	if err != nil {
		return err
	}
	d.root[key] = raw
	d.dirty = true
	return nil
}

// dropAllocation removes an allocation object. The ConfigSpec stays, even when
// nothing else is left in it, because a class with a ConfigSpec gets its
// devices from that ConfigSpec alone.
func (d *ClassConfigSpecDocument) dropAllocation(key string) {
	if _, ok := d.root[key]; !ok {
		return
	}
	delete(d.root, key)
	if _, ok := d.root["_typeName"]; !ok {
		d.root["_typeName"] = json.RawMessage(`"VirtualMachineConfigSpec"`)
	}
	d.dirty, d.keep = true, true
}

func classAllocationLeaf(object map[string]json.RawMessage, leaf string) (int64, bool) {
	raw, ok := object[leaf]
	if !ok {
		return 0, false
	}
	var value *int64
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return 0, false
	}
	return *value, true
}

// classConfigSpecAllocations reports which allocation objects a raw ConfigSpec
// holds.
func classConfigSpecAllocations(raw json.RawMessage) (cpu, memory bool) {
	doc, err := ParseClassConfigSpec(raw)
	if err != nil {
		return false, false
	}
	return doc.allocation(classCPUAllocationKey) != nil,
		doc.allocation(classMemoryAllocationKey) != nil
}

// ClassCPUAllocationInConfigSpec reports whether the CPU allocation of a class
// is a ConfigSpec allocation, so that its typed CPU frequency is not one that
// an older API version reads in cores.
func ClassCPUAllocationInConfigSpec(spec *VirtualMachineClassSpec, legacy ClassLegacyCPU) bool {
	if legacy.Requests.Cores != "" || legacy.Limits.Cores != "" {
		return false
	}
	cpu, _ := classConfigSpecAllocations(spec.ConfigSpec)
	return cpu
}

// ClearClassPolicyMemory clears the policies.resources memory that an older API
// version would read, for a class whose memory allocation it reads in the
// ConfigSpec instead.
func ClearClassPolicyMemory(spec *VirtualMachineClassSpec, request, limit *resource.Quantity) {
	if _, memory := classConfigSpecAllocations(spec.ConfigSpec); memory {
		*request, *limit = resource.Quantity{}, resource.Quantity{}
	}
}

// classResourceAllocation adapts one resource of the class to the ConfigSpec
// allocation object that holds it.
//
// +k8s:openapi-gen=false
type classResourceAllocation struct {
	key string
	// unlimited reports whether the typed limit is set with no default.
	unlimited func() bool
	// values returns the typed defaults in ConfigSpec units. A default of zero
	// is nil, as an unset one is: it replaces nothing in the ConfigSpec.
	values func() (request, limit *int64)
	// setRequest and setLimit set a typed field fixed to a ConfigSpec value.
	setRequest, setLimit func(int64)
	// max is the largest value the typed field can hold.
	max int64
}

func classResourceAllocations(spec *VirtualMachineClassSpec) []classResourceAllocation {
	req, lim := &spec.Resources.Requests, &spec.Resources.Limits

	mhz := func(r *CPUFrequencyRange) *int64 {
		if v, ok := r.MHzDefault(); ok && v != 0 {
			return &v
		}
		return nil
	}
	mb := func(r *ResourceQuantityRange) *int64 {
		if r == nil || r.Default == nil || r.Default.IsZero() {
			return nil
		}
		v := int64(math.Ceil(float64(r.Default.Value()) / float64(1<<20)))
		return &v
	}
	bytes := func(v int64) *ResourceQuantityRange {
		return FixedClassResource(*resource.NewQuantity(v<<20, resource.BinarySI))
	}

	return []classResourceAllocation{
		{
			key:        classCPUAllocationKey,
			unlimited:  func() bool { return lim.CPUFrequency != nil && lim.CPUFrequency.Default == nil },
			values:     func() (*int64, *int64) { return mhz(req.CPUFrequency), mhz(lim.CPUFrequency) },
			setRequest: func(v int64) { req.CPUFrequency = FixedClassCPUFrequency(v) },
			setLimit: func(v int64) {
				if v == classUnlimitedLeafValue {
					lim.CPUFrequency = &CPUFrequencyRange{}
					return
				}
				lim.CPUFrequency = FixedClassCPUFrequency(v)
			},
			max: classMaxCPUMHz,
		},
		{
			key:        classMemoryAllocationKey,
			unlimited:  func() bool { return lim.Memory != nil && lim.Memory.Default == nil },
			values:     func() (*int64, *int64) { return mb(req.Memory), mb(lim.Memory) },
			setRequest: func(v int64) { req.Memory = bytes(v) },
			setLimit: func(v int64) {
				if v == classUnlimitedLeafValue {
					lim.Memory = &ResourceQuantityRange{}
					return
				}
				lim.Memory = bytes(v)
			},
			max: classMaxMemoryMB,
		},
	}
}

// promoteClassAllocations moves the reservation and limit of each ConfigSpec
// allocation into the typed resources, or removes the allocation when
// policies.resources sets the resource. cpuPolicy reports that
// policies.resources sets the CPU, which the typed resources do not show yet
// because it is in cores.
//
// Only a value that the typed field accepts is moved. A reservation or limit of
// 0, a negative one other than a limit of -1, a value of the wrong type, and a
// reservation above its limit stay in the ConfigSpec.
func promoteClassAllocations(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument, cpuPolicy bool) error {
	policy := map[string]bool{
		classCPUAllocationKey: cpuPolicy || classTypedCPUSet(spec),
		classMemoryAllocationKey: ClassResourceNonZeroDefault(spec.Resources.Requests.Memory) != nil ||
			ClassResourceNonZeroDefault(spec.Resources.Limits.Memory) != nil,
	}
	for _, r := range classResourceAllocations(spec) {
		if policy[r.key] {
			doc.dropAllocation(r.key)
			continue
		}
		object := doc.allocation(r.key)
		if object == nil {
			continue
		}
		reservation, hasReservation := classAllocationLeaf(object, classReservationLeaf)
		limit, hasLimit := classAllocationLeaf(object, classLimitLeaf)
		if hasReservation && hasLimit && limit > 0 && reservation > limit {
			continue
		}
		changed := false
		if hasReservation && reservation > 0 && reservation <= r.max {
			r.setRequest(reservation)
			delete(object, classReservationLeaf)
			changed = true
		}
		if hasLimit && (limit == classUnlimitedLeafValue || (limit > 0 && limit <= r.max)) {
			r.setLimit(limit)
			delete(object, classLimitLeaf)
			changed = true
		}
		if changed {
			if err := doc.setAllocation(r.key, object); err != nil {
				return err
			}
		}
	}
	return nil
}

// classTypedCPUSet reports whether the typed resources have a non-zero
// CPU request or limit default.
func classTypedCPUSet(spec *VirtualMachineClassSpec) bool {
	request, _ := spec.Resources.Requests.CPUFrequency.MHzDefault()
	limit, _ := spec.Resources.Limits.CPUFrequency.MHzDefault()
	return request != 0 || limit != 0
}

// projectClassAllocations renders the typed values into the allocation objects
// that the ConfigSpec holds. A class with no allocation object is left alone.
func projectClassAllocations(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument) error {
	for _, r := range classResourceAllocations(spec) {
		object := doc.allocation(r.key)
		if object == nil {
			continue
		}
		request, limit := r.values()
		if _, ok := object[classLimitLeaf]; !ok && limit == nil && r.unlimited() {
			unlimited := int64(classUnlimitedLeafValue)
			limit = &unlimited
		}
		changed := false
		for leaf, value := range map[string]*int64{classReservationLeaf: request, classLimitLeaf: limit} {
			if value == nil {
				continue
			}
			raw, err := json.Marshal(*value)
			if err != nil {
				return err
			}
			object[leaf] = raw
			changed = true
		}
		if changed {
			if err := doc.setAllocation(r.key, object); err != nil {
				return err
			}
		}
	}
	return nil
}

// elevatedClassAllocationKeys returns the raw ConfigSpec paths that a non-zero
// typed resource default supplies.
func elevatedClassAllocationKeys(spec *VirtualMachineClassSpec) []string {
	var keys []string
	for _, r := range classResourceAllocations(spec) {
		request, limit := r.values()
		if request != nil {
			keys = append(keys, r.key+"."+classReservationLeaf)
		}
		if limit != nil {
			keys = append(keys, r.key+"."+classLimitLeaf)
		}
	}
	return keys
}

// classAllocationLeafPaths lists the ConfigSpec paths that have a typed
// resource.
func classAllocationLeafPaths() []string {
	return []string{
		classCPUAllocationKey + "." + classReservationLeaf,
		classCPUAllocationKey + "." + classLimitLeaf,
		classMemoryAllocationKey + "." + classReservationLeaf,
		classMemoryAllocationKey + "." + classLimitLeaf,
	}
}

func parseClassAllocationRecords(annotations map[string]string) classAllocationRecords {
	var records classAllocationRecords
	if raw, ok := annotations[ClassAllocationAnnotationKey]; ok {
		if err := json.Unmarshal([]byte(raw), &records); err != nil {
			return classAllocationRecords{}
		}
	}
	return records
}

// ApplyClassAllocations records, on a class converted up from an older API, the
// parts of the older writer's allocation that the converted spec no longer
// holds. configSpec is the older object's ConfigSpec, and cpu and memory are
// its policies.resources.
func ApplyClassAllocations(
	spec *VirtualMachineClassSpec,
	meta *metav1.ObjectMeta,
	configSpec json.RawMessage,
	cpu, memory ClassLegacyAllocation) {

	var records classAllocationRecords
	old, oldErr := ParseClassConfigSpec(configSpec)
	doc, err := ParseClassConfigSpec(spec.ConfigSpec)
	if oldErr == nil && err == nil {
		unlimited := func(v *resource.Quantity) bool { return v.Cmp(legacyUnlimited) == 0 }
		set := func(v *resource.Quantity) bool { return !v.IsZero() && !unlimited(v) }
		record := func(key string, policy ClassLegacyAllocation, replaces bool) classAllocationRecord {
			var r classAllocationRecord
			object := old.allocation(key)
			if object == nil {
				return r
			}
			kept := doc.allocation(key) != nil
			switch {
			case replaces && !kept:
				r.Dropped = append(json.RawMessage(nil), old.root[key]...)
			case !replaces && kept && unlimited(policy.Limit):
				r.Unlimited = true
				_, hasLimit := object[classLimitLeaf]
				r.NoLimitLeaf = !hasLimit
			}
			return r
		}
		records.CPU = record(classCPUAllocationKey, cpu,
			cpu.Request.Sign() > 0 || cpu.Limit.Sign() > 0)
		records.Memory = record(classMemoryAllocationKey, memory,
			set(memory.Request) || set(memory.Limit))
	}

	if records.CPU.isZero() && records.Memory.isZero() {
		delete(meta.Annotations, ClassAllocationAnnotationKey)
		if len(meta.Annotations) == 0 {
			meta.Annotations = nil
		}
		return
	}
	// The records hold booleans and JSON that was just parsed.
	raw, err := json.Marshal(records)
	if err != nil {
		return
	}
	if meta.Annotations == nil {
		meta.Annotations = map[string]string{}
	}
	meta.Annotations[ClassAllocationAnnotationKey] = string(raw)
}

// ProjectClassDroppedAllocations puts back into a projected ConfigSpec the
// allocations that policies.resources replaced, for as long as the class still
// sets those resources. An older API reads the ConfigSpec it wrote, and the
// class instance hash stays what it was. A ConfigSpec that cannot be edited is
// returned as it is.
func ProjectClassDroppedAllocations(
	spec *VirtualMachineClassSpec,
	annotations map[string]string,
	configSpec json.RawMessage) json.RawMessage {

	records := parseClassAllocationRecords(annotations)
	doc, err := ParseClassConfigSpec(configSpec)
	if err != nil {
		return configSpec
	}
	legacy := ParseClassLegacyCPU(annotations)
	restore := func(key string, record classAllocationRecord, stillSet bool) {
		if _, ok := doc.root[key]; ok || !stillSet || len(record.Dropped) == 0 {
			return
		}
		doc.root[key] = record.Dropped
		doc.dirty = true
	}
	restore(classCPUAllocationKey, records.CPU,
		classTypedCPUSet(spec) || legacy.Requests.Cores != "" || legacy.Limits.Cores != "")
	restore(classMemoryAllocationKey, records.Memory,
		ClassResourceNonZeroDefault(spec.Resources.Requests.Memory) != nil ||
			ClassResourceNonZeroDefault(spec.Resources.Limits.Memory) != nil)
	out, err := doc.Marshal()
	if err != nil {
		return configSpec
	}
	return out
}

// ProjectClassAllocations applies, to a class converted down to an older API,
// what ApplyClassAllocations recorded. configSpec and the limits are the older
// object's.
func ProjectClassAllocations(
	spec *VirtualMachineClassSpec,
	annotations map[string]string,
	configSpec *json.RawMessage,
	cpu, memory ClassLegacyAllocation) {

	*configSpec = ProjectClassDroppedAllocations(spec, annotations, *configSpec)

	records := parseClassAllocationRecords(annotations)
	doc, err := ParseClassConfigSpec(*configSpec)
	if err != nil {
		return
	}
	apply := func(key string, record classAllocationRecord, limit *resource.Quantity) {
		object := doc.allocation(key)
		if object == nil || !record.Unlimited {
			return
		}
		*limit = legacyUnlimited.DeepCopy()
		if v, ok := classAllocationLeaf(object, classLimitLeaf); record.NoLimitLeaf && ok && v == classUnlimitedLeafValue {
			delete(object, classLimitLeaf)
			_ = doc.setAllocation(key, object)
		}
	}
	apply(classCPUAllocationKey, records.CPU, cpu.Limit)
	apply(classMemoryAllocationKey, records.Memory, memory.Limit)
	if out, err := doc.Marshal(); err == nil {
		*configSpec = out
	}
}
