// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6_test

import (
	"math"
	"strconv"
	"testing"

	. "github.com/onsi/gomega"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

func TestCPUFrequencyMHz(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		value   vmopv1.CPUFrequency
		want    int64
		wantErr bool
	}{
		{name: "MHz", value: "200MHz", want: 200},
		{name: "zero MHz", value: "0MHz", want: 0},
		{name: "whole GHz", value: "2GHz", want: 2000},
		{name: "decimal GHz", value: "2.4GHz", want: 2400},
		{name: "three decimal GHz", value: "2.405GHz", want: 2405},
		{name: "small decimal GHz", value: "0.001GHz", want: 1},
		{name: "bare integer", value: "200", wantErr: true},
		{name: "milli suffix", value: "200m", wantErr: true},
		{name: "mega suffix", value: "200M", wantErr: true},
		{name: "giga suffix", value: "2G", wantErr: true},
		{name: "lower case unit", value: "200mhz", wantErr: true},
		{name: "lower case GHz", value: "2ghz", wantErr: true},
		{name: "negative", value: "-200MHz", wantErr: true},
		{name: "decimal MHz", value: "1.5MHz", wantErr: true},
		{name: "four decimal GHz", value: "2.4005GHz", wantErr: true},
		{name: "empty fraction", value: "2.GHz", wantErr: true},
		{name: "no number", value: "MHz", wantErr: true},
		{name: "empty", value: "", wantErr: true},
		{name: "MHz overflow", value: "99999999999999999999MHz", wantErr: true},
		{name: "GHz overflow", value: vmopv1.CPUFrequency(strconv.FormatInt(math.MaxInt64, 10) + "GHz"), wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)

			got, err := tc.value.MHz()
			if tc.wantErr {
				g.Expect(err).To(HaveOccurred())
				_, ok := (&tc.value).MHzValue()
				g.Expect(ok).To(BeFalse())
				return
			}
			g.Expect(err).ToNot(HaveOccurred())
			g.Expect(got).To(Equal(tc.want))
			gotValue, ok := (&tc.value).MHzValue()
			g.Expect(ok).To(BeTrue())
			g.Expect(gotValue).To(Equal(tc.want))
		})
	}
}

func TestNewCPUFrequencyMHz(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	f := vmopv1.NewCPUFrequencyMHz(2400)
	g.Expect(f).To(Equal(vmopv1.CPUFrequency("2400MHz")))
	g.Expect(f.String()).To(Equal("2400MHz"))
	mhz, err := f.MHz()
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(mhz).To(Equal(int64(2400)))
}

func TestCPUFrequencyMHzValueNil(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	var f *vmopv1.CPUFrequency
	_, ok := f.MHzValue()
	g.Expect(ok).To(BeFalse())
}

func TestCPUFrequencyRangeMHzDefault(t *testing.T) {
	t.Parallel()
	g := NewWithT(t)

	var nilRange *vmopv1.CPUFrequencyRange
	_, ok := nilRange.MHzDefault()
	g.Expect(ok).To(BeFalse())

	_, ok = (&vmopv1.CPUFrequencyRange{}).MHzDefault()
	g.Expect(ok).To(BeFalse())

	invalid := vmopv1.CPUFrequency("2000")
	_, ok = (&vmopv1.CPUFrequencyRange{Default: &invalid}).MHzDefault()
	g.Expect(ok).To(BeFalse())

	def := vmopv1.CPUFrequency("2.4GHz")
	mhz, ok := (&vmopv1.CPUFrequencyRange{Default: &def}).MHzDefault()
	g.Expect(ok).To(BeTrue())
	g.Expect(mhz).To(Equal(int64(2400)))
}
