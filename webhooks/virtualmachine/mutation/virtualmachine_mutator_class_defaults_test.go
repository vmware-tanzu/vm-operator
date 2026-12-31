// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mutation_test

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	admissionv1 "k8s.io/api/admission/v1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachine/mutation"
)

func unitTestsClassDefaults() {
	const namespace = "class-defaults-ns"

	var ctx *unitMutationWebhookContext

	classSpec := func(cpu int32) vmopv1.VirtualMachineClassSpec {
		return vmopv1.VirtualMachineClassSpec{CPU: &vmopv1.IntRange{Default: &cpu}}
	}

	BeforeEach(func() {
		ctx = newUnitTestContextForMutatingWebhook()

		class := &vmopv1.VirtualMachineClass{Spec: classSpec(4)}
		class.Name, class.Namespace = "my-class", namespace
		instance := &vmopv1.VirtualMachineClassInstance{
			Spec: vmopv1.VirtualMachineClassInstanceSpec{VirtualMachineClassSpec: classSpec(2)},
		}
		instance.Name, instance.Namespace = "my-instance", namespace
		Expect(ctx.Client.Create(ctx, class)).To(Succeed())
		Expect(ctx.Client.Create(ctx, instance)).To(Succeed())

		ctx.vm.Namespace = namespace
		ctx.vm.Annotations = nil
		ctx.vm.Spec.ClassName = "my-class"
		ctx.vm.Spec.Class = nil
		ctx.vm.Spec.CPU = nil
	})

	apply := func() {
		ExpectWithOffset(1, mutation.SetClassDefaultsOnCreate(
			&ctx.WebhookRequestContext, ctx.Client, ctx.vm)).To(Succeed())
	}

	It("writes the class defaults", func() {
		apply()
		Expect(ctx.vm.Spec.CPU).To(Equal(ptr.To[int32](4)))
	})

	It("reads the pinned class instance", func() {
		ctx.vm.Spec.Class = &vmopv1common.LocalObjectRef{Name: "my-instance"}
		apply()
		Expect(ctx.vm.Spec.CPU).To(Equal(ptr.To[int32](2)))
	})

	It("leaves a VM with a missing class unchanged", func() {
		ctx.vm.Spec.ClassName = "no-such-class"
		apply()
		Expect(ctx.vm.Spec.CPU).To(BeNil())
	})

	It("leaves a VM without a class unchanged", func() {
		ctx.vm.Spec.ClassName = ""
		apply()
		Expect(ctx.vm.Spec.CPU).To(BeNil())
	})

	DescribeTable("leaves an existing vSphere VM unchanged",
		func(annotation string) {
			ctx.vm.Annotations = map[string]string{annotation: ""}
			apply()
			Expect(ctx.vm.Spec.CPU).To(BeNil())
		},
		Entry("imported", vmopv1.ImportedVMAnnotation),
		Entry("restored", vmopv1.RestoredVMAnnotation),
		Entry("failed over", vmopv1.FailedOverVMAnnotation),
	)

	DescribeTable("writes the defaults on create only with the capability",
		func(enabled, expectDefaults bool) {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMServiceClasslessVM = enabled
			})
			ctx.Op = admissionv1.Create
			// Image resolution needs a field index the fake client lacks.
			ctx.vm.Spec.Image, ctx.vm.Spec.ImageName = nil, ""
			ctx.vm.Spec.Hardware = nil

			var err error
			ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
			Expect(err).ToNot(HaveOccurred())

			ctx.RawObj, err = json.Marshal(ctx.vm)
			Expect(err).ToNot(HaveOccurred())

			response := ctx.Mutate(&ctx.WebhookRequestContext)
			Expect(response.Allowed).To(BeTrue(), "%v", response.Result)

			matchCPU := ContainElement(HaveField("Path", "/spec/cpu"))
			if expectDefaults {
				Expect(response.Patches).To(matchCPU)
			} else {
				Expect(response.Patches).ToNot(matchCPU)
			}
		},
		Entry("enabled", true, true),
		Entry("disabled", false, false),
	)
}
