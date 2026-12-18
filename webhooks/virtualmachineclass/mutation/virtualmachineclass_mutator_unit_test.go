// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mutation_test

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	admissionv1 "k8s.io/api/admission/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/test/builder"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachineclass/mutation"
)

func uniTests() {
	Describe(
		"Mutate",
		Label(
			testlabels.Create,
			testlabels.Update,
			testlabels.Delete,
			testlabels.API,
			testlabels.Mutation,
			testlabels.Webhook,
		),
		unitTestsMutating,
	)
}

type unitMutationWebhookContext struct {
	builder.UnitTestContextForMutatingWebhook
	vmClass *vmopv1.VirtualMachineClass
}

func newUnitTestContextForMutatingWebhook() *unitMutationWebhookContext {
	vmClass := builder.DummyVirtualMachineClassGenName()
	obj, err := builder.ToUnstructured(vmClass)
	Expect(err).ToNot(HaveOccurred())

	return &unitMutationWebhookContext{
		UnitTestContextForMutatingWebhook: *suite.NewUnitTestContextForMutatingWebhook(obj),
		vmClass:                           vmClass,
	}
}

func unitTestsMutating() {
	var (
		ctx *unitMutationWebhookContext
	)

	BeforeEach(func() {
		ctx = newUnitTestContextForMutatingWebhook()
	})
	AfterEach(func() {
		ctx = nil
	})

	Describe("VirtualMachineClassMutator should admit updates when object is under deletion", func() {
		Context("when update request comes in while deletion in progress ", func() {
			It("should admit update operation", func() {
				t := metav1.Now()
				ctx.WebhookRequestContext.Obj.SetDeletionTimestamp(&t)
				response := ctx.Mutate(&ctx.WebhookRequestContext)
				Expect(response.Allowed).To(BeTrue())
			})
		})
	})

	Describe("raw ConfigSpec keys a typed default supplies", func() {
		mutate := func(op admissionv1.Operation) {
			ctx.vmClass.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				IOMMUEnabled: vmopv1.FixedClassBool(true),
			}
			ctx.vmClass.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","flags":{"vvtdEnabled":false},"annotation":"x"}`)
			obj, err := builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj = obj
			ctx.WebhookRequestContext.OldObj = obj.DeepCopyObject().(*unstructured.Unstructured)
			ctx.WebhookRequestContext.Op = op
			ctx.WebhookRequestContext.RawObj, err = json.Marshal(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())

			response := ctx.Mutate(&ctx.WebhookRequestContext)
			Expect(response.Allowed).To(BeTrue())
			Expect(response.Patches).ToNot(BeEmpty())
			patched, err := json.Marshal(response.Patches)
			Expect(err).ToNot(HaveOccurred())
			Expect(string(patched)).To(ContainSubstring(`"remove","path":"/spec/configSpec/flags"`))
			Expect(string(patched)).ToNot(ContainSubstring("annotation"))
		}
		for _, op := range []admissionv1.Operation{admissionv1.Create, admissionv1.Update} {
			It("removes the shadowed raw key on "+string(op), func() {
				mutate(op)
			})
		}
	})

	Describe("raw extraConfig items a typed advanced default supplies", func() {
		item := func(key, value string) string {
			return `{"_typeName":"OptionValue","key":"` + key + `","value":{"_typeName":"string","_value":"` + value + `"}}`
		}
		for _, op := range []admissionv1.Operation{admissionv1.Create, admissionv1.Update} {
			It("removes the shadowed item and keeps others on "+string(op), func() {
				ctx.vmClass.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
					PreferHTEnabled: vmopv1.FixedClassBool(true),
				}
				ctx.vmClass.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","extraConfig":[` +
					item("numa.vcpu.preferHT", "FALSE") + `,` + item("example.keep", "x") + `]}`)
				obj, err := builder.ToUnstructured(ctx.vmClass)
				Expect(err).ToNot(HaveOccurred())
				ctx.WebhookRequestContext.Obj = obj
				ctx.WebhookRequestContext.OldObj = obj.DeepCopyObject().(*unstructured.Unstructured)
				ctx.WebhookRequestContext.Op = op
				ctx.WebhookRequestContext.RawObj, err = json.Marshal(ctx.vmClass)
				Expect(err).ToNot(HaveOccurred())

				response := ctx.Mutate(&ctx.WebhookRequestContext)
				Expect(response.Allowed).To(BeTrue())
				Expect(response.Patches).ToNot(BeEmpty())
				patched, err := json.Marshal(response.Patches)
				Expect(err).ToNot(HaveOccurred())
				Expect(string(patched)).To(ContainSubstring("example.keep"))
				Expect(string(patched)).ToNot(ContainSubstring("preferHT"))
			})
		}
	})

	Describe("SetControllerName", func() {
		When("an update attempts to set an empty spec.controllerName field to empty", func() {
			It("should not indicate anything was mutated", func() {
				oldObj, newObj := ctx.vmClass.DeepCopy(), ctx.vmClass.DeepCopy()
				oldObj.Spec.ControllerName = ""
				newObj.Spec.ControllerName = ""
				Expect(mutation.SetControllerName(newObj, oldObj)).To(BeFalse())
				Expect(newObj.Spec.ControllerName).To(BeEmpty())
			})
		})
		When("an update attempts to set a non-empty spec.controllerName field to empty", func() {
			It("should preserve the original value", func() {
				oldObj, newObj := ctx.vmClass.DeepCopy(), ctx.vmClass.DeepCopy()
				oldObj.Spec.ControllerName = "hello"
				newObj.Spec.ControllerName = ""
				Expect(mutation.SetControllerName(newObj, oldObj)).To(BeTrue())
				Expect(newObj.Spec.ControllerName).To(Equal("hello"))
			})
		})
		When("an update attempts to set a non-empty spec.controllerName field to a new, non-empty value", func() {
			It("should not mutate the request", func() {
				oldObj, newObj := ctx.vmClass.DeepCopy(), ctx.vmClass.DeepCopy()
				oldObj.Spec.ControllerName = "hello"
				newObj.Spec.ControllerName = "world"
				Expect(mutation.SetControllerName(newObj, oldObj)).To(BeFalse())
				Expect(newObj.Spec.ControllerName).To(Equal("world"))
			})
		})
	})
}

var _ = Describe("SetIdentity", Label(testlabels.Create, testlabels.Update, testlabels.API, testlabels.Mutation, testlabels.Webhook), func() {
	var class *vmopv1.VirtualMachineClass

	BeforeEach(func() {
		class = &vmopv1.VirtualMachineClass{ObjectMeta: metav1.ObjectMeta{Name: "gold", Namespace: "ns"}}
	})

	When("spec.externalID and spec.name are empty", func() {
		It("sets both to metadata.name", func() {
			Expect(mutation.SetIdentity(class)).To(BeTrue())
			Expect(class.Spec.ExternalID).To(Equal("gold"))
			Expect(class.Spec.Name).To(Equal("gold"))
		})
	})

	When("a namespace copy carries the id of its source", func() {
		It("keeps the id and sets only the name", func() {
			class.Spec.ExternalID = "abc123"
			Expect(mutation.SetIdentity(class)).To(BeTrue())
			Expect(class.Spec.ExternalID).To(Equal("abc123"))
			Expect(class.Spec.Name).To(Equal("gold"))
		})
	})

	When("metadata.name is not chosen yet, as with generateName", func() {
		It("changes nothing", func() {
			class.Name, class.GenerateName = "", "test-"
			Expect(mutation.SetIdentity(class)).To(BeFalse())
			Expect(class.Spec.ExternalID).To(BeEmpty())
			Expect(class.Spec.Name).To(BeEmpty())
		})
	})

	When("both are set", func() {
		It("changes nothing", func() {
			class.Spec.ExternalID, class.Spec.Name = "abc123", "silver"
			Expect(mutation.SetIdentity(class)).To(BeFalse())
			Expect(class.Spec.ExternalID).To(Equal("abc123"))
			Expect(class.Spec.Name).To(Equal("silver"))
		})
	})
})
