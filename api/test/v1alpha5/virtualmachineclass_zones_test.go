// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5_test

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"

	vmopv1a1 "github.com/vmware-tanzu/vm-operator/api/v1alpha1"
	vmopv1a2 "github.com/vmware-tanzu/vm-operator/api/v1alpha2"
	vmopv1a3 "github.com/vmware-tanzu/vm-operator/api/v1alpha3"
	vmopv1a4 "github.com/vmware-tanzu/vm-operator/api/v1alpha4"
	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

var _ = Describe("VMClass zones conversion", Label("api"), func() {
	newClass := func() (ctrlconversion.Hub, *vmopv1.VirtualMachineClassSpec) {
		hub := &vmopv1.VirtualMachineClass{ObjectMeta: metav1.ObjectMeta{Name: "gold", Namespace: "ns"}}
		return hub, &hub.Spec
	}
	newInstance := func() (ctrlconversion.Hub, *vmopv1.VirtualMachineClassSpec) {
		hub := &vmopv1.VirtualMachineClassInstance{ObjectMeta: metav1.ObjectMeta{Name: "gold-abc", Namespace: "ns"}}
		return hub, &hub.Spec.VirtualMachineClassSpec
	}

	for _, version := range []struct {
		name     string
		newHub   func() (ctrlconversion.Hub, *vmopv1.VirtualMachineClassSpec)
		newSpoke func() ctrlconversion.Convertible
	}{
		{"v1alpha1 class", newClass, func() ctrlconversion.Convertible { return &vmopv1a1.VirtualMachineClass{} }},
		{"v1alpha2 class", newClass, func() ctrlconversion.Convertible { return &vmopv1a2.VirtualMachineClass{} }},
		{"v1alpha3 class", newClass, func() ctrlconversion.Convertible { return &vmopv1a3.VirtualMachineClass{} }},
		{"v1alpha4 class", newClass, func() ctrlconversion.Convertible { return &vmopv1a4.VirtualMachineClass{} }},
		{"v1alpha5 class", newClass, func() ctrlconversion.Convertible { return &vmopv1a5.VirtualMachineClass{} }},
		{"v1alpha4 class instance", newInstance, func() ctrlconversion.Convertible { return &vmopv1a4.VirtualMachineClassInstance{} }},
		{"v1alpha5 class instance", newInstance, func() ctrlconversion.Convertible { return &vmopv1a5.VirtualMachineClassInstance{} }},
	} {
		Context(version.name, func() {
			DescribeTable("keeps the zones across an edit by an older writer",
				func(zones *[]string) {
					hub, hubSpec := version.newHub()
					hubSpec.Zones = zones

					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub)).To(Succeed())
					Expect(json.Unmarshal(
						[]byte(`{"spec":{"description":"edited","hardware":{"cpus":4}}}`), spoke)).To(Succeed())

					// Store and read the older object, as a client does.
					data, err := json.Marshal(spoke)
					Expect(err).ToNot(HaveOccurred())
					stored := version.newSpoke()
					Expect(json.Unmarshal(data, stored)).To(Succeed())

					restored, restoredSpec := version.newHub()
					Expect(stored.ConvertTo(restored)).To(Succeed())
					Expect(restoredSpec.Zones).To(Equal(zones))
					Expect(restoredSpec.Description).To(Equal("edited"))
					Expect(restoredSpec.CPU.Default).To(HaveValue(Equal(int32(4))))
				},
				Entry("unset", nil),
				Entry("empty", &[]string{}),
				Entry("a list", &[]string{"zone-b", "zone-a"}),
			)

			It("leaves the zones of a legacy object unset, also in a reused destination", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(
					`{"metadata":{"name":"gold","namespace":"ns"},"spec":{"hardware":{"cpus":2,"memory":"1Gi"}}}`,
				), spoke)).To(Succeed())

				hub, hubSpec := version.newHub()
				hubSpec.Zones = &[]string{"zone-a"}
				Expect(spoke.ConvertTo(hub)).To(Succeed())
				Expect(hubSpec.Zones).To(BeNil())
				Expect(hubSpec.CPU.Default).To(HaveValue(Equal(int32(2))))
			})
		})
	}
})
