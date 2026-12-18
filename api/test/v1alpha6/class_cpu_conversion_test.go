// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6_test

import (
	"testing"

	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

func TestClassCPUConversion(t *testing.T) {
	cores := resource.MustParse
	fixed := vmopv1.FixedClassCPUFrequency
	spec := func(requests, limits *vmopv1.CPUFrequencyRange) *vmopv1.VirtualMachineClassSpec {
		s := &vmopv1.VirtualMachineClassSpec{}
		s.Resources.Requests.CPUFrequency = requests
		s.Resources.Limits.CPUFrequency = limits
		return s
	}
	annotated := func(legacy vmopv1.ClassLegacyCPU) map[string]string {
		meta := metav1.ObjectMeta{}
		vmopv1.SetClassLegacyCPU(&meta, legacy)
		return meta.Annotations
	}

	t.Run("converts cores to whole MHz, rounding up", func(t *testing.T) {
		g := NewWithT(t)
		// 500m of 2001 MHz is 1000.5, which rounds up to 1001.
		g.Expect(vmopv1.ClassCPUCoresToFrequency(cores("500m"), 2001)).To(Equal(int64(1001)))
		g.Expect(vmopv1.ClassCPUCoresToFrequency(cores("2"), 2400)).To(Equal(int64(4800)))
	})

	t.Run("converts a frequency back to cores", func(t *testing.T) {
		g := NewWithT(t)
		back := vmopv1.ClassCPUFrequencyToCores(4800, 2400)
		g.Expect(back.Cmp(cores("2"))).To(BeZero())
	})

	t.Run("converts a legacy -1 limit to unlimited and nothing else", func(t *testing.T) {
		g := NewWithT(t)
		g.Expect(vmopv1.LegacyClassCPULimit(cores("-1"))).To(Equal(&vmopv1.CPUFrequencyRange{}))
		g.Expect(vmopv1.LegacyClassCPULimit(cores("4"))).To(BeNil())
		g.Expect(vmopv1.LegacyClassCPULimit(cores("0"))).To(BeNil())
		g.Expect(vmopv1.LegacyClassCPULimit(resource.Quantity{})).To(BeNil())
		unlimited := vmopv1.ClassCPULimitDefault(&vmopv1.CPUFrequencyRange{})
		g.Expect(unlimited.Cmp(cores("-1"))).To(BeZero())
	})

	t.Run("round trips the legacy CPU annotation", func(t *testing.T) {
		g := NewWithT(t)
		legacy := vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "2", MHz: 2400},
			Limits:   vmopv1.ClassLegacyCPUValue{Cores: "4"},
		}
		g.Expect(vmopv1.ParseClassLegacyCPU(annotated(legacy))).To(Equal(legacy))

		meta := metav1.ObjectMeta{}
		vmopv1.SetClassLegacyCPU(&meta, legacy)
		vmopv1.SetClassLegacyCPU(&meta, vmopv1.ClassLegacyCPU{})
		g.Expect(meta.Annotations).To(BeNil())
		g.Expect(vmopv1.ParseClassLegacyCPU(map[string]string{vmopv1.ClassLegacyCPUAnnotationKey: "{"})).
			To(Equal(vmopv1.ClassLegacyCPU{}))
	})

	t.Run("projects the cores a class recorded while the frequency is unset", func(t *testing.T) {
		g := NewWithT(t)
		annotations := annotated(vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "2"},
			Limits:   vmopv1.ClassLegacyCPUValue{Cores: "4"},
		})
		requests, limits := vmopv1.ProjectClassCPUCores(spec(nil, nil), annotations)
		g.Expect(requests.Cmp(cores("2"))).To(BeZero())
		g.Expect(limits.Cmp(cores("4"))).To(BeZero())
	})

	t.Run("projects the original cores when the frequency is the one they converted to", func(t *testing.T) {
		g := NewWithT(t)
		annotations := annotated(vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "500m", MHz: 2001},
		})
		requests, _ := vmopv1.ProjectClassCPUCores(spec(fixed(1001), nil), annotations)
		g.Expect(requests.Cmp(cores("500m"))).To(BeZero())
	})

	t.Run("projects cores from the recorded frequency when it changed", func(t *testing.T) {
		g := NewWithT(t)
		annotations := annotated(vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "2", MHz: 2400},
		})
		requests, _ := vmopv1.ProjectClassCPUCores(spec(fixed(7200), nil), annotations)
		g.Expect(requests.Cmp(cores("3"))).To(BeZero())
	})

	t.Run("projects no cores for a frequency without a recorded minimum", func(t *testing.T) {
		g := NewWithT(t)
		requests, limits := vmopv1.ProjectClassCPUCores(spec(fixed(4800), fixed(9600)), nil)
		g.Expect(requests.IsZero()).To(BeTrue())
		g.Expect(limits.IsZero()).To(BeTrue())
	})

	t.Run("projects a limit with no default to -1 and an unset range to zero", func(t *testing.T) {
		g := NewWithT(t)
		requests, limits := vmopv1.ProjectClassCPUCores(spec(nil, &vmopv1.CPUFrequencyRange{}), nil)
		g.Expect(requests.IsZero()).To(BeTrue())
		g.Expect(limits.Cmp(cores("-1"))).To(BeZero())

		requests, limits = vmopv1.ProjectClassCPUCores(spec(nil, nil), nil)
		g.Expect(requests.IsZero()).To(BeTrue())
		g.Expect(limits.IsZero()).To(BeTrue())
	})

	t.Run("applies cores an older writer set by recording them and unsetting the frequency", func(t *testing.T) {
		g := NewWithT(t)
		s := spec(fixed(4800), nil)
		meta := metav1.ObjectMeta{Annotations: annotated(vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "2", MHz: 2400},
		})}

		// The writer left the request as it read it.
		vmopv1.ApplyClassCPUCores(s, &meta, cores("2"), resource.Quantity{})
		g.Expect(s.Resources.Requests.CPUFrequency).To(Equal(fixed(4800)))
		g.Expect(vmopv1.ParseClassLegacyCPU(meta.Annotations).Requests.MHz).To(Equal(int64(2400)))

		// The writer changed the request.
		vmopv1.ApplyClassCPUCores(s, &meta, cores("3"), resource.Quantity{})
		g.Expect(s.Resources.Requests.CPUFrequency).To(BeNil())
		g.Expect(vmopv1.ParseClassLegacyCPU(meta.Annotations).Requests).
			To(Equal(vmopv1.ClassLegacyCPUValue{Cores: "3"}))
	})

	t.Run("applies a legacy -1 limit as unlimited without an annotation", func(t *testing.T) {
		g := NewWithT(t)
		s := spec(nil, nil)
		meta := metav1.ObjectMeta{}
		vmopv1.ApplyClassCPUCores(s, &meta, resource.Quantity{}, cores("-1"))
		g.Expect(s.Resources.Limits.CPUFrequency).To(Equal(&vmopv1.CPUFrequencyRange{}))
		g.Expect(meta.Annotations).To(BeNil())
	})

	t.Run("applies legacy limit cores by recording them", func(t *testing.T) {
		g := NewWithT(t)
		s := spec(nil, nil)
		meta := metav1.ObjectMeta{}
		vmopv1.ApplyClassCPUCores(s, &meta, resource.Quantity{}, cores("4"))
		g.Expect(s.Resources.Limits.CPUFrequency).To(BeNil())
		g.Expect(vmopv1.ParseClassLegacyCPU(meta.Annotations).Limits).
			To(Equal(vmopv1.ClassLegacyCPUValue{Cores: "4"}))
	})

	t.Run("a class is pending while its cores or frequency are not resolved", func(t *testing.T) {
		g := NewWithT(t)
		// Cores with no frequency wait, until the webhook records the basis.
		g.Expect(vmopv1.ClassLegacyCPUPending(spec(nil, nil), annotated(vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "2"},
		}))).To(BeTrue())
		g.Expect(vmopv1.ClassLegacyCPUPending(spec(nil, nil), annotated(vmopv1.ClassLegacyCPU{
			Limits: vmopv1.ClassLegacyCPUValue{Cores: "4"},
		}))).To(BeTrue())
		// A frequency a v1alpha6 writer set has no basis yet.
		g.Expect(vmopv1.ClassLegacyCPUPending(spec(fixed(4000), nil), nil)).To(BeTrue())
		// Resolved: the basis is recorded.
		g.Expect(vmopv1.ClassLegacyCPUPending(spec(fixed(4000), nil), annotated(vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "2", MHz: 2000},
		}))).To(BeFalse())
		// Nothing to resolve.
		g.Expect(vmopv1.ClassLegacyCPUPending(spec(nil, nil), nil)).To(BeFalse())
		// An unlimited limit has no default and needs no basis.
		g.Expect(vmopv1.ClassLegacyCPUPending(spec(nil, &vmopv1.CPUFrequencyRange{}), nil)).To(BeFalse())
		// Cores that are not a positive quantity never resolve, so never wait.
		g.Expect(vmopv1.ClassLegacyCPUPending(spec(nil, nil), annotated(vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "0"},
			Limits:   vmopv1.ClassLegacyCPUValue{Cores: "garbage"},
		}))).To(BeFalse())
	})

	t.Run("a class is unresolved only when cores have no frequency", func(t *testing.T) {
		g := NewWithT(t)
		unresolved := func(sp *vmopv1.VirtualMachineClassSpec, a map[string]string) bool {
			return vmopv1.ClassLegacyCPUUnresolved(sp, a)
		}
		// No CPU request or limit: an unset frequency is empty, not unknown.
		g.Expect(unresolved(spec(nil, nil), nil)).To(BeFalse())
		g.Expect(unresolved(spec(nil, nil), annotated(vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "0"},
		}))).To(BeFalse())
		// Unlimited limit.
		g.Expect(unresolved(spec(nil, &vmopv1.CPUFrequencyRange{}), nil)).To(BeFalse())
		// A frequency a v1alpha6 writer set is known, though it has no basis.
		g.Expect(unresolved(spec(fixed(4000), nil), nil)).To(BeFalse())
		// Cores recorded and the frequency resolved.
		g.Expect(unresolved(spec(fixed(4000), nil), annotated(vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "2", MHz: 2000},
		}))).To(BeFalse())
		// Cores recorded and no frequency: unknown, on either side.
		g.Expect(unresolved(spec(nil, nil), annotated(vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "2"},
		}))).To(BeTrue())
		g.Expect(unresolved(spec(nil, nil), annotated(vmopv1.ClassLegacyCPU{
			Limits: vmopv1.ClassLegacyCPUValue{Cores: "4"},
		}))).To(BeTrue())
	})
}
