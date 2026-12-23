// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"encoding/json"
	"math"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ClassLegacyCPUAnnotationKey is the annotation that records the CPU of a
// class, in cores, as an older API version wrote it.
//
// A v1alpha5 and older class states its CPU allocation in cores
// (policies.resources), but v1alpha6 states it as a frequency, and converting
// cores to a frequency needs the minimum host CPU frequency, which only
// vSphere knows. A conversion must be quick and cannot read a cluster or
// vCenter, so it stores the cores in this annotation and leaves the frequency
// unset. The class mutation webhook, which can read the minimum host
// frequency, then turns the cores into the frequency and records the frequency
// it used. The value is a JSON encoded ClassLegacyCPU.
const ClassLegacyCPUAnnotationKey = "vmoperator.vmware.com/class-legacy-cpu"

// ClassLegacyCPU is the value of the ClassLegacyCPUAnnotationKey annotation.
type ClassLegacyCPU struct {
	// Requests is the legacy CPU request.
	// +optional
	Requests ClassLegacyCPUValue `json:"requests,omitempty"`

	// Limits is the legacy CPU limit.
	// +optional
	Limits ClassLegacyCPUValue `json:"limits,omitempty"`
}

// ClassLegacyCPUValue is one legacy CPU request or limit.
type ClassLegacyCPUValue struct {
	// Cores is the CPU in cores as an older API version wrote it, in the
	// notation of a resource quantity. It is empty if the older API did not
	// set it. A limit of -1 means no limit and is never stored here: it
	// converts to an empty frequency range instead.
	// +optional
	Cores string `json:"cores,omitempty"`

	// MHz is the minimum host CPU frequency, in MHz, that converts between
	// the cores and the frequency of this value. It is zero until the class
	// mutation webhook records it, and it is fixed from then on, so a later
	// change in the cluster does not move a class.
	// +optional
	MHz int64 `json:"mhz,omitempty"`
}

// IsZero reports whether the value holds nothing.
func (v ClassLegacyCPUValue) IsZero() bool {
	return v.Cores == "" && v.MHz == 0
}

// ParseClassLegacyCPU returns the legacy CPU an object's annotations record.
// A missing or malformed annotation is the zero value.
func ParseClassLegacyCPU(annotations map[string]string) ClassLegacyCPU {
	var legacy ClassLegacyCPU
	if raw, ok := annotations[ClassLegacyCPUAnnotationKey]; ok {
		if err := json.Unmarshal([]byte(raw), &legacy); err != nil {
			return ClassLegacyCPU{}
		}
	}
	return legacy
}

// SetClassLegacyCPU records the legacy CPU in an object's annotations, or
// removes the annotation if it holds nothing.
func SetClassLegacyCPU(meta *metav1.ObjectMeta, legacy ClassLegacyCPU) {
	if legacy.Requests.IsZero() && legacy.Limits.IsZero() {
		delete(meta.Annotations, ClassLegacyCPUAnnotationKey)
		if len(meta.Annotations) == 0 {
			meta.Annotations = nil
		}
		return
	}
	// Marshaling a struct of strings and integers cannot fail.
	raw, _ := json.Marshal(legacy) //nolint:errchkjson // Strings and integers cannot fail.
	if meta.Annotations == nil {
		meta.Annotations = map[string]string{}
	}
	meta.Annotations[ClassLegacyCPUAnnotationKey] = string(raw)
}

// LegacyClassCPULimit converts a legacy class CPU limit, in cores, into a
// range. Only a -1 limit, which means no limit, converts here, to an empty
// range. Any other limit is recorded in the legacy CPU annotation instead, see
// ApplyClassCPUCores, and converts to an unset range.
func LegacyClassCPULimit(cores resource.Quantity) *CPUFrequencyRange {
	if cores.Cmp(legacyUnlimited) == 0 {
		return &CPUFrequencyRange{}
	}
	return nil
}

// ClassCPUCoresToFrequency returns the frequency, in MHz, of a number of cores
// at the given minimum host CPU frequency, rounded up to a whole MHz.
func ClassCPUCoresToFrequency(cores resource.Quantity, mhz int64) int64 {
	return int64(math.Ceil(float64(cores.MilliValue()) * float64(mhz) / 1000))
}

// ClassCPUFrequencyToCores returns the cores of a frequency, in MHz, at the
// given minimum host CPU frequency, rounded to a whole milli-core.
func ClassCPUFrequencyToCores(freq, mhz int64) resource.Quantity {
	if mhz <= 0 {
		return resource.Quantity{}
	}
	return *resource.NewMilliQuantity(int64(math.Round(float64(freq)*1000/float64(mhz))), resource.DecimalSI)
}

// FixedClassCPUFrequency returns a range fixed at a frequency in MHz.
func FixedClassCPUFrequency(mhz int64) *CPUFrequencyRange {
	minimum, maximum, def := NewCPUFrequencyMHz(mhz), NewCPUFrequencyMHz(mhz), NewCPUFrequencyMHz(mhz)
	return &CPUFrequencyRange{Min: &minimum, Max: &maximum, Default: &def}
}

// NeedsMinHostMHz reports whether the value still needs the minimum host CPU
// frequency to be resolved: valid cores recorded with no frequency, or a
// frequency with no recorded minimum host frequency. The frequency is the
// class's range for the value, which is nil when it is unset. Cores that are
// not a positive quantity never resolve, so they do not need the minimum.
func (v ClassLegacyCPUValue) NeedsMinHostMHz(freq *CPUFrequencyRange) bool {
	if v.MHz > 0 {
		return false
	}
	if freq == nil {
		cores := parseCores(v.Cores)
		return cores.Sign() > 0
	}
	return freq.Default != nil
}

// ClassLegacyCPUPending reports whether a class has CPU that is waiting for
// the minimum host CPU frequency, see ClassLegacyCPUValue.NeedsMinHostMHz. The
// class mutation webhook resolves it as soon as the frequency is known.
func ClassLegacyCPUPending(spec *VirtualMachineClassSpec, annotations map[string]string) bool {
	legacy := ParseClassLegacyCPU(annotations)
	if ClassCPUAllocationInConfigSpec(spec, legacy) {
		return false
	}
	return legacy.Requests.NeedsMinHostMHz(spec.Resources.Requests.CPUFrequency) ||
		legacy.Limits.NeedsMinHostMHz(spec.Resources.Limits.CPUFrequency)
}

// ClassLegacyCPUUnresolved reports whether a class has a legacy CPU value that
// has no frequency, so the class does not yet say what CPU a VM gets. That is
// when cores are recorded for a side and its frequency is unset. An unset
// frequency alone is not unresolved: it is what a class with no CPU request or
// limit has. A frequency that has no recorded basis is also not unresolved, since
// its value is known, see ClassLegacyCPUPending. This is the check that decides
// whether a VM may use the class; it reads only the class, never a condition.
func ClassLegacyCPUUnresolved(spec *VirtualMachineClassSpec, annotations map[string]string) bool {
	legacy := ParseClassLegacyCPU(annotations)
	requests, limits := parseCores(legacy.Requests.Cores), parseCores(legacy.Limits.Cores)
	return (spec.Resources.Requests.CPUFrequency == nil && requests.Sign() > 0) ||
		(spec.Resources.Limits.CPUFrequency == nil && limits.Sign() > 0)
}

func parseCores(s string) resource.Quantity {
	if s == "" {
		return resource.Quantity{}
	}
	q, err := resource.ParseQuantity(s)
	if err != nil {
		return resource.Quantity{}
	}
	return q
}

// projectClassCPUValue returns the cores an older API reads for one legacy CPU
// value. The frequency is the class's range for it, which is nil when it is
// unset. For a limit an empty range, which has no default, means no limit.
func projectClassCPUValue(freq *CPUFrequencyRange, value ClassLegacyCPUValue, limit bool) resource.Quantity {
	if limit && freq != nil && freq.Default == nil {
		return legacyUnlimited.DeepCopy()
	}
	def, ok := freq.MHzDefault()
	if !ok {
		// The frequency is not set, perhaps because the webhook has not
		// resolved the cores yet, so the cores are what the class holds.
		return parseCores(value.Cores)
	}
	if value.MHz <= 0 {
		return resource.Quantity{}
	}
	if cores := parseCores(value.Cores); cores.Sign() > 0 && ClassCPUCoresToFrequency(cores, value.MHz) == def {
		// The frequency is the one the cores converted to, so the cores are
		// exactly what the older writer wrote.
		return cores
	}
	return ClassCPUFrequencyToCores(def, value.MHz)
}

// ProjectClassCPUCores returns the legacy CPU request and limit, in cores,
// that an older API version reads for a class. It uses the legacy CPU
// annotation to convert the frequency back, since it cannot read the cluster.
// A frequency with no recorded minimum host frequency projects to no cores.
func ProjectClassCPUCores(spec *VirtualMachineClassSpec, annotations map[string]string) (requests, limits resource.Quantity) {
	legacy := ParseClassLegacyCPU(annotations)
	// An older API reads a ConfigSpec allocation in the ConfigSpec.
	if ClassCPUAllocationInConfigSpec(spec, legacy) {
		return resource.Quantity{}, resource.Quantity{}
	}
	return projectClassCPUValue(spec.Resources.Requests.CPUFrequency, legacy.Requests, false),
		projectClassCPUValue(spec.Resources.Limits.CPUFrequency, legacy.Limits, true)
}

// ApplyClassCPUCores applies the legacy CPU an older API version wrote to a
// class that was converted up. A value that is what the class already projects
// to is unchanged and keeps the class's frequency, which restoring conversion
// data may have put back. A value the writer changed is recorded as cores in
// the legacy CPU annotation, and the frequency is unset so that the class
// mutation webhook computes it again.
func ApplyClassCPUCores(spec *VirtualMachineClassSpec, meta *metav1.ObjectMeta, requests, limits resource.Quantity) {
	legacy := ParseClassLegacyCPU(meta.Annotations)

	// The older writer set no cores, and the allocation is in the ConfigSpec,
	// so the frequencies that conversion moved out of it stay. A -1 limit does
	// not replace a ConfigSpec limit.
	if cpu, _ := classConfigSpecAllocations(spec.ConfigSpec); cpu && requests.Sign() <= 0 && limits.Sign() <= 0 {
		if limits.Cmp(legacyUnlimited) == 0 &&
			(spec.Resources.Limits.CPUFrequency == nil || spec.Resources.Limits.CPUFrequency.Default == nil) {

			spec.Resources.Limits.CPUFrequency = &CPUFrequencyRange{}
		}
		SetClassLegacyCPU(meta, ClassLegacyCPU{})
		return
	}

	projectedRequests, projectedLimits := ProjectClassCPUCores(spec, meta.Annotations)

	if requests.Cmp(projectedRequests) != 0 {
		spec.Resources.Requests.CPUFrequency = nil
		legacy.Requests = ClassLegacyCPUValue{Cores: coresString(requests)}
	}
	if limits.Cmp(projectedLimits) != 0 {
		spec.Resources.Limits.CPUFrequency = LegacyClassCPULimit(limits)
		legacy.Limits = ClassLegacyCPUValue{}
		if spec.Resources.Limits.CPUFrequency == nil {
			legacy.Limits.Cores = coresString(limits)
		}
	}
	SetClassLegacyCPU(meta, legacy)
}

// coresString returns the cores as a string, or "" if there are none.
func coresString(cores resource.Quantity) string {
	if cores.IsZero() {
		return ""
	}
	return cores.String()
}

// ClassCPULimitDefault projects a class CPU limit into the legacy limit that
// needs no annotation: a limit without a default, which is unlimited,
// projects to -1, and any other limit projects to zero. ProjectClassCPUCores
// reads the cores of the rest.
func ClassCPULimitDefault(value *CPUFrequencyRange) resource.Quantity {
	if value != nil && value.Default == nil {
		return legacyUnlimited.DeepCopy()
	}
	return resource.Quantity{}
}
