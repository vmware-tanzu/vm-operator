// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmopv1_test

import (
	"context"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"

	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("FindParentCycle", Label(testlabels.API), func() {
	const systemNS = "vmware-system-vmop"

	newClass := func(namespace, name string, parents ...string) *vmopv1.VirtualMachineClass {
		c := &vmopv1.VirtualMachineClass{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name},
		}
		for _, p := range parents {
			c.Spec.ParentClassRefs = append(c.Spec.ParentClassRefs,
				vmopv1.VirtualMachineClassParentReference{Name: p})
		}
		return c
	}

	find := func(
		class *vmopv1.VirtualMachineClass,
		existing ...client.Object) ([]string, error) {

		return vmopv1util.FindParentCycle(
			context.Background(),
			builder.NewFakeClient(existing...),
			systemNS,
			class)
	}

	DescribeTable("chains",
		func(class *vmopv1.VirtualMachineClass, existing []client.Object, expected []string) {
			chain, err := find(class, existing...)
			Expect(err).ToNot(HaveOccurred())
			Expect(chain).To(Equal(expected))
		},
		Entry("no parent",
			newClass(systemNS, "a"), nil, nil),
		Entry("a parent that does not exist",
			newClass(systemNS, "a", "missing"), nil, nil),
		Entry("a chain that ends",
			newClass(systemNS, "c", "b"),
			[]client.Object{newClass(systemNS, "b", "a"), newClass(systemNS, "a")},
			nil),
		Entry("its own parent",
			newClass(systemNS, "a", "a"), nil,
			[]string{"a", "a"}),
		Entry("a cycle through two classes",
			newClass(systemNS, "a", "b"),
			[]client.Object{newClass(systemNS, "b", "a")},
			[]string{"a", "b", "a"}),
		Entry("a cycle through three classes",
			newClass(systemNS, "a", "c"),
			[]client.Object{newClass(systemNS, "c", "b"), newClass(systemNS, "b", "a")},
			[]string{"a", "c", "b", "a"}),
		Entry("a cycle in the second entry",
			newClass(systemNS, "a", "x", "b"),
			[]client.Object{newClass(systemNS, "b", "a")},
			[]string{"a", "b", "a"}),
		Entry("a parent in a cycle that excludes the class",
			newClass(systemNS, "d", "b"),
			[]client.Object{newClass(systemNS, "b", "c"), newClass(systemNS, "c", "b")},
			nil),
		Entry("a copy in another namespace",
			newClass("ns", "a", "b"),
			[]client.Object{newClass(systemNS, "b", "a"), newClass(systemNS, "a")},
			nil),
	)

	It("resolves parents in the system namespace, not the class's namespace", func() {
		chain, err := find(
			newClass("ns", "a", "b"),
			newClass("ns", "b", "a"))
		Expect(err).ToNot(HaveOccurred())
		Expect(chain).To(BeNil())
	})

	It("returns nil without a system namespace", func() {
		chain, err := vmopv1util.FindParentCycle(
			context.Background(),
			builder.NewFakeClient(),
			"",
			newClass("", "a", "a"))
		Expect(err).ToNot(HaveOccurred())
		Expect(chain).To(BeNil())
	})

	It("returns an error that is not NotFound", func() {
		c := builder.NewFakeClientWithInterceptors(interceptor.Funcs{
			Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
				return errors.New("boom")
			},
		})

		_, err := vmopv1util.FindParentCycle(
			context.Background(), c, systemNS, newClass(systemNS, "a", "b"))
		Expect(err).To(MatchError(ContainSubstring("boom")))
	})
})
