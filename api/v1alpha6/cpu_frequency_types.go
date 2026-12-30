// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	cpuFrequencySuffixMHz = "MHz"
	cpuFrequencySuffixGHz = "GHz"
)

// CPUFrequency is a CPU frequency with a required unit, either MHz or GHz,
// for example "200MHz" or "2.4GHz". The unit is case-sensitive. A GHz value
// may have up to three decimal places, so it always resolves to a whole number
// of MHz ("2.4GHz" is 2400 MHz). A bare integer, the Kubernetes "m" (milli)
// suffix and every other quantity suffix are rejected.
//
// +kubebuilder:validation:MaxLength=20
// +kubebuilder:validation:Pattern=`^([0-9]+MHz|[0-9]+(\.[0-9]{1,3})?GHz)$`
type CPUFrequency string

// NewCPUFrequencyMHz returns the CPUFrequency for a number of MHz, for
// example "2400MHz" for 2400.
func NewCPUFrequencyMHz(mhz int64) CPUFrequency {
	return CPUFrequency(strconv.FormatInt(mhz, 10) + cpuFrequencySuffixMHz)
}

// String returns the frequency as written.
func (f CPUFrequency) String() string {
	return string(f)
}

// MHz returns the frequency as a whole number of MHz. It returns an error
// if the value does not have the syntax described on CPUFrequency or does
// not fit in an int64.
func (f CPUFrequency) MHz() (int64, error) {
	s := string(f)

	if v, ok := strings.CutSuffix(s, cpuFrequencySuffixMHz); ok {
		if !isDigits(v) {
			return 0, fmt.Errorf("invalid CPU frequency %q", s)
		}
		mhz, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid CPU frequency %q: %w", s, err)
		}
		return mhz, nil
	}

	v, ok := strings.CutSuffix(s, cpuFrequencySuffixGHz)
	if !ok {
		return 0, fmt.Errorf(
			"invalid CPU frequency %q: a %s or %s unit is required",
			s, cpuFrequencySuffixMHz, cpuFrequencySuffixGHz)
	}

	whole, fraction, hasFraction := strings.Cut(v, ".")
	if !isDigits(whole) || (hasFraction && (!isDigits(fraction) || len(fraction) > 3)) {
		return 0, fmt.Errorf("invalid CPU frequency %q", s)
	}
	// Scale the fraction to thousandths, which is MHz.
	fraction += strings.Repeat("0", 3-len(fraction))
	ghz, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid CPU frequency %q: %w", s, err)
	}
	milli, err := strconv.ParseInt(fraction, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid CPU frequency %q: %w", s, err)
	}
	if ghz > (math.MaxInt64-milli)/1000 {
		return 0, fmt.Errorf("invalid CPU frequency %q: out of range", s)
	}
	return ghz*1000 + milli, nil
}

// MHzValue returns the frequency a pointer holds as a whole number of MHz. The
// boolean is false if the pointer is nil or the value is not a valid
// CPUFrequency.
func (f *CPUFrequency) MHzValue() (int64, bool) {
	if f == nil {
		return 0, false
	}
	mhz, err := f.MHz()
	if err != nil {
		return 0, false
	}
	return mhz, true
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// +kubebuilder:validation:XValidation:rule="!has(self.min) || !has(self.default) || quantity(self.default.replace('Hz', '')).compareTo(quantity(self.min.replace('Hz', ''))) >= 0",message="default must not be below min"
// +kubebuilder:validation:XValidation:rule="!has(self.max) || !has(self.default) || quantity(self.default.replace('Hz', '')).compareTo(quantity(self.max.replace('Hz', ''))) <= 0",message="default must not exceed max"

// CPUFrequencyRange describes a CPU frequency default with optional inclusive
// bounds. An omitted bound is open. Bounds do not supply an implicit default.
// In a class spec, a range with a bound must have a default. The class webhook
// checks this instead of the schema, because a status that merges classes with
// different defaults has bounds and no default.
type CPUFrequencyRange struct {
	// Min is the inclusive lower bound, for example "200MHz" or "2GHz".
	// If unset, the range has no lower bound.
	// +optional
	Min *CPUFrequency `json:"min,omitempty"`
	// Max is the inclusive upper bound, for example "3GHz".
	// If unset, the range has no upper bound.
	// +optional
	Max *CPUFrequency `json:"max,omitempty"`
	// Default is the value supplied by this class, for example "2.4GHz". It must
	// be within min and max. In a class spec, it must be set when min or max is
	// set.
	// If unset, the class supplies no default value.
	// +optional
	Default *CPUFrequency `json:"default,omitempty"`
}

// MHzDefault returns the range's default as a whole number of MHz. The
// boolean is false if the range or its default is unset, or the default is not
// a valid CPUFrequency.
func (r *CPUFrequencyRange) MHzDefault() (int64, bool) {
	if r == nil {
		return 0, false
	}
	return r.Default.MHzValue()
}
