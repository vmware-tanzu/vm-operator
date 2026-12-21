// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5_test

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"

	vmopv1a1 "github.com/vmware-tanzu/vm-operator/api/v1alpha1"
	vmopv1a2 "github.com/vmware-tanzu/vm-operator/api/v1alpha2"
	vmopv1a3 "github.com/vmware-tanzu/vm-operator/api/v1alpha3"
	vmopv1a4 "github.com/vmware-tanzu/vm-operator/api/v1alpha4"
	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

var _ = Describe("VMClass id and name conversion", Label("api"), func() {
	for _, version := range []struct {
		name     string
		newSpoke func() ctrlconversion.Convertible
	}{
		{"v1alpha1", func() ctrlconversion.Convertible { return &vmopv1a1.VirtualMachineClass{} }},
		{"v1alpha2", func() ctrlconversion.Convertible { return &vmopv1a2.VirtualMachineClass{} }},
		{"v1alpha3", func() ctrlconversion.Convertible { return &vmopv1a3.VirtualMachineClass{} }},
		{"v1alpha4", func() ctrlconversion.Convertible { return &vmopv1a4.VirtualMachineClass{} }},
		{"v1alpha5", func() ctrlconversion.Convertible { return &vmopv1a5.VirtualMachineClass{} }},
	} {
		Context(version.name, func() {
			It("sets the id and name of a class it created to metadata.name", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(
					`{"metadata":{"name":"gold","namespace":"ns"},"spec":{"hardware":{"cpus":2,"memory":"1Gi"}}}`,
				), spoke)).To(Succeed())

				hub := &vmopv1.VirtualMachineClass{}
				Expect(spoke.ConvertTo(hub)).To(Succeed())
				Expect(hub.Spec.ExternalID).To(Equal("gold"))
				Expect(hub.Spec.Name).To(Equal("gold"))
			})

			It("keeps the id and name a v1alpha6 writer set across a round trip", func() {
				hub := &vmopv1.VirtualMachineClass{}
				hub.Name, hub.Namespace = "gold", "ns"
				hub.Spec.ExternalID, hub.Spec.Name = "abc123", "gold"

				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())

				restored := &vmopv1.VirtualMachineClass{}
				Expect(spoke.ConvertTo(restored)).To(Succeed())
				Expect(restored.Spec.ExternalID).To(Equal("abc123"))
				Expect(restored.Spec.Name).To(Equal("gold"))
			})
		})
	}

	It("keeps the id and name of an immutable class snapshot across an older version", func() {
		hub := &vmopv1.VirtualMachineClassInstance{}
		hub.Name, hub.Namespace = "gold-abc", "ns"
		hub.Spec.ExternalID, hub.Spec.Name = "abc123", "gold"

		spoke := &vmopv1a5.VirtualMachineClassInstance{}
		Expect(spoke.ConvertFrom(hub)).To(Succeed())

		restored := &vmopv1.VirtualMachineClassInstance{}
		Expect(spoke.ConvertTo(restored)).To(Succeed())
		Expect(restored.Spec.ExternalID).To(Equal("abc123"))
		Expect(restored.Spec.Name).To(Equal("gold"))
	})
})
