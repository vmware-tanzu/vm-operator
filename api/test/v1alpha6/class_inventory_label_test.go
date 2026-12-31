// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6_test

import (
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/util/validation"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

func TestVirtualMachineClassInventoryClassLabel(t *testing.T) {
	t.Parallel()

	// Clients that are not written in Go build the same keys, so the hashes are
	// literals and must never change.
	for _, tc := range []struct {
		name  string
		class string
		want  string
	}{
		{name: "short name", class: "small", want: "small"},
		{name: "name with dots", class: "small.v2", want: "small.v2"},
		{name: "longest name that fits", class: strings.Repeat("c", 63), want: strings.Repeat("c", 63)},
		{name: "first name that does not fit", class: strings.Repeat("c", 64),
			want: strings.Repeat("c", 46) + "-52b6419d27bd7f54"},
		{name: "longest id", class: strings.Repeat("c", 200),
			want: strings.Repeat("c", 46) + "-5e39abe881f543e1"},
		{name: "cut after a dash and a dot", class: strings.Repeat("a", 44) + "-." + strings.Repeat("b", 30),
			want: strings.Repeat("a", 44) + "-da2daa7153709e16"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := NewWithT(t)

			got := vmopv1.VirtualMachineClassInventoryClassLabel(tc.class)
			g.Expect(got).To(Equal("class.vmoperator.vmware.com/" + tc.want))
			g.Expect(validation.IsQualifiedName(got)).To(BeEmpty())
		})
	}
}
