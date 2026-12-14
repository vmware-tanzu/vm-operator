// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"math"
	"sync/atomic"

	"k8s.io/apimachinery/pkg/api/resource"
)

// classCPUHostMHz is the cluster minimum host CPU frequency in MHz that
// converts a legacy class CPU, which is in cores, to and from a CPUFrequency.
var classCPUHostMHz atomic.Uint64

// SetClassCPUHostFrequencyMHz sets the host CPU frequency, in MHz, that the
// class conversions use to turn the CPU of a v1alpha5 and older class, which
// is in cores, into a frequency and back. The VM Operator manager sets it from
// the minimum host frequency it has already read from vCenter, so a
// conversion never reads vCenter. Zero means the frequency is not known yet.
//
// This is temporary: the frequency is to come from the ConfigTarget instead.
func SetClassCPUHostFrequencyMHz(mhz uint64) {
	classCPUHostMHz.Store(mhz)
}

// LegacyClassCPUAllocation converts a legacy class CPU request, in cores, into
// a fixed frequency range. A zero, empty or negative request, or an
// unknown host frequency, converts to an unset range.
func LegacyClassCPUAllocation(cores resource.Quantity) *CPUFrequencyRange {
	mhz := classCPUHostMHz.Load()
	if cores.Sign() <= 0 || mhz == 0 {
		return nil
	}
	freq := NewCPUFrequencyMHz(int64(math.Ceil(float64(cores.MilliValue()) * float64(mhz) / 1000)))
	minimum, maximum, def := freq, freq, freq
	return &CPUFrequencyRange{Min: &minimum, Max: &maximum, Default: &def}
}

// LegacyClassCPULimit converts a legacy class CPU limit, in cores, into a
// range. A -1 limit means no limit and converts to an empty range, which does
// not need the host frequency. Otherwise see LegacyClassCPUAllocation.
func LegacyClassCPULimit(cores resource.Quantity) *CPUFrequencyRange {
	if cores.Cmp(legacyUnlimited) == 0 {
		return &CPUFrequencyRange{}
	}
	return LegacyClassCPUAllocation(cores)
}

// ClassCPUDefault projects a class CPU range's default into legacy cores. An
// unset default, or an unknown host frequency, projects to zero.
func ClassCPUDefault(value *CPUFrequencyRange) resource.Quantity {
	mhz := classCPUHostMHz.Load()
	def, ok := value.MHzDefault()
	if !ok || mhz == 0 {
		return resource.Quantity{}
	}
	milli := int64(math.Round(float64(def) * 1000 / float64(mhz)))
	return *resource.NewMilliQuantity(milli, resource.DecimalSI)
}

// ClassCPULimitDefault projects a class CPU limit into a legacy limit. An
// unset limit projects to zero and a limit without a default, which is
// unlimited, projects to -1. See ClassLimitDefault.
func ClassCPULimitDefault(value *CPUFrequencyRange) resource.Quantity {
	if value != nil && value.Default == nil {
		return legacyUnlimited.DeepCopy()
	}
	return ClassCPUDefault(value)
}
