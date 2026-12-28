// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmopv1_test

import (
	"context"
	"errors"
	"fmt"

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

var _ = Describe("ResolveParentClassChain", Label(testlabels.API), func() {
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
		existing ...client.Object) error {

		return vmopv1util.ResolveParentClassChain(
			context.Background(),
			builder.NewFakeClient(existing...),
			systemNS,
			class)
	}

	cycle := func(parent string) error {
		return vmopv1util.ParentCycleError{Parent: parent}
	}
	missing := func(name string) error {
		return vmopv1util.MissingParentError{Name: name, Namespace: systemNS}
	}

	DescribeTable("chains",
		func(
			class *vmopv1.VirtualMachineClass,
			existing []client.Object,
			expected error) {

			err := find(class, existing...)
			if expected == nil {
				Expect(err).ToNot(HaveOccurred())
			} else {
				Expect(err).To(Equal(expected))
			}
		},
		Entry("no parent",
			newClass(systemNS, "a"), nil, nil),
		Entry("a parent that does not exist",
			newClass(systemNS, "a", "missing"), nil, missing("missing")),
		Entry("a grandparent that does not exist",
			newClass(systemNS, "c", "b"),
			[]client.Object{newClass(systemNS, "b", "a")},
			missing("a")),
		Entry("a chain that ends",
			newClass(systemNS, "c", "b"),
			[]client.Object{newClass(systemNS, "b", "a"), newClass(systemNS, "a")},
			nil),
		Entry("its own parent",
			newClass(systemNS, "a", "a"), nil, cycle("a")),
		Entry("a cycle through two classes",
			newClass(systemNS, "a", "b"),
			[]client.Object{newClass(systemNS, "b", "a")},
			cycle("b")),
		Entry("a cycle through three classes",
			newClass(systemNS, "a", "c"),
			[]client.Object{newClass(systemNS, "c", "b"), newClass(systemNS, "b", "a")},
			cycle("c")),
		Entry("a cycle in the second entry, after a missing parent in the first",
			newClass(systemNS, "a", "x", "b"),
			[]client.Object{newClass(systemNS, "b", "a")},
			cycle("b")),
		Entry("a parent in a cycle that excludes the class",
			newClass(systemNS, "d", "b"),
			[]client.Object{newClass(systemNS, "b", "c"), newClass(systemNS, "c", "b")},
			nil),
		Entry("a copy whose parent chain returns to a class with its name",
			newClass("ns", "a", "b"),
			[]client.Object{newClass(systemNS, "b", "a"), newClass(systemNS, "a")},
			nil),
		Entry("a copy whose parent does not exist in the system namespace",
			newClass("ns", "a", "b"), nil, missing("b")),
	)

	It("resolves parents in the system namespace, not the class's namespace", func() {
		Expect(find(
			newClass("ns", "a", "b"),
			newClass("ns", "b"))).To(Equal(missing("b")))
	})

	It("finds nothing without a system namespace", func() {
		Expect(vmopv1util.ResolveParentClassChain(
			context.Background(),
			builder.NewFakeClient(),
			"",
			newClass("", "a", "a"))).To(Succeed())
	})

	It("names the parent in the error text", func() {
		Expect(cycle("b")).To(MatchError(`parent class "b" creates a cycle`))
		Expect(missing("gone")).To(MatchError(`parent class "gone" not found in vmware-system-vmop`))
	})

	It("can be told apart with errors.Is, whatever the chain or name", func() {
		wrapped := fmt.Errorf("wrapped: %w", cycle("a"))
		Expect(errors.Is(wrapped, vmopv1util.ParentCycleError{})).To(BeTrue())
		Expect(errors.Is(wrapped, vmopv1util.MissingParentError{})).To(BeFalse())

		wrapped = fmt.Errorf("wrapped: %w", missing("x"))
		Expect(errors.Is(wrapped, vmopv1util.MissingParentError{})).To(BeTrue())
		Expect(errors.Is(wrapped, vmopv1util.ParentCycleError{})).To(BeFalse())
	})

	It("gives the parent that leads into the cycle with errors.As", func() {
		var c vmopv1util.ParentCycleError
		Expect(errors.As(fmt.Errorf("wrapped: %w", cycle("b")), &c)).To(BeTrue())
		Expect(c.Parent).To(Equal("b"))
	})

	It("returns an error that is not NotFound", func() {
		c := builder.NewFakeClientWithInterceptors(interceptor.Funcs{
			Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
				return errors.New("boom")
			},
		})

		err := vmopv1util.ResolveParentClassChain(
			context.Background(), c, systemNS, newClass(systemNS, "a", "b"))
		Expect(err).To(MatchError(ContainSubstring("boom")))

		Expect(errors.Is(err, vmopv1util.ParentCycleError{})).To(BeFalse())
		Expect(errors.Is(err, vmopv1util.MissingParentError{})).To(BeFalse())
	})
})
