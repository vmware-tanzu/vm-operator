// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mutation_test

import (
	"encoding/json"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	admissionv1 "k8s.io/api/admission/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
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

	Describe("class defaults", func() {
		var (
			oldClass *vmopv1.VirtualMachineClass
		)

		BeforeEach(func() {
			// Give the old class a different spec so an update changes it.
			oldClass = ctx.vmClass.DeepCopy()
			oldClass.Spec.Hardware.Version = &vmopv1.IntRange{Default: ptr.To[int32](1)}
		})

		setCapability := func(enabled bool) {
			pkgcfg.SetContext(ctx.Context, func(config *pkgcfg.Config) {
				config.Features.VMServiceClasslessVM = enabled
			})
		}

		// mutate sends ctx.vmClass through the webhook and returns the class
		// the API server would store after applying the patches.
		mutate := func(op admissionv1.Operation) (*vmopv1.VirtualMachineClass, []string) {
			obj, err := builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			oldObj, err := builder.ToUnstructured(oldClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj = obj
			ctx.WebhookRequestContext.OldObj = oldObj
			ctx.WebhookRequestContext.Op = op
			ctx.WebhookRequestContext.RawObj, err = json.Marshal(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())

			response := ctx.Mutate(&ctx.WebhookRequestContext)
			Expect(response.Allowed).To(BeTrue())

			var paths []string
			for _, patch := range response.Patches {
				paths = append(paths, patch.Path)
			}
			if len(response.Patches) == 0 {
				return ctx.vmClass.DeepCopy(), paths
			}

			doc := map[string]any{}
			Expect(json.Unmarshal(ctx.WebhookRequestContext.RawObj, &doc)).To(Succeed())
			for _, patch := range response.Patches {
				applyObjectPatch(doc, patch.Operation, patch.Path, patch.Value)
			}
			patched, err := json.Marshal(doc)
			Expect(err).ToNot(HaveOccurred())
			out := &vmopv1.VirtualMachineClass{}
			Expect(json.Unmarshal(patched, out)).To(Succeed())
			return out, paths
		}

		withDevice := func() {
			ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "gpu"}},
			}
		}

		for _, op := range []admissionv1.Operation{admissionv1.Create, admissionv1.Update} {
			When("the capability is enabled on "+string(op), func() {
				BeforeEach(func() {
					setCapability(true)
				})

				It("sets Deny when unlistedFieldPolicy is unset", func() {
					out, _ := mutate(op)
					Expect(out.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))
				})

				It("keeps an explicit Allow", func() {
					ctx.vmClass.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
					out, paths := mutate(op)
					Expect(out.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyAllow))
					Expect(paths).To(BeEmpty())
				})

				It("does not lock memory for a class without devices", func() {
					out, _ := mutate(op)
					Expect(out.Spec.MemoryAdvanced).To(BeNil())
				})

				It("fixes the memory lock on a class whose defaults attach a vGPU", func() {
					withDevice()
					out, _ := mutate(op)
					Expect(out.Spec.MemoryAdvanced).ToNot(BeNil())
					Expect(out.Spec.MemoryAdvanced.ReservationLockedToMax).To(Equal(vmopv1.FixedClassBool(true)))
				})

				It("fixes the memory lock on a class whose defaults attach a DirectPath I/O device", func() {
					ctx.vmClass.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
						Default: []vmopv1.DynamicDirectPathIODevice{{Name: "ddpio"}},
					}
					out, _ := mutate(op)
					Expect(out.Spec.MemoryAdvanced.ReservationLockedToMax).To(Equal(vmopv1.FixedClassBool(true)))
				})

				It("does not lock memory when a device is only allowed, not defaulted", func() {
					ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
						Allowed: &[]vmopv1.VGPUDeviceAllowed{{}},
					}
					out, _ := mutate(op)
					Expect(out.Spec.MemoryAdvanced).To(BeNil())
				})

				It("keeps an explicit lock default of false for the validator to judge", func() {
					withDevice()
					ctx.vmClass.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
						ReservationLockedToMax: &vmopv1.BoolPolicy{Default: ptr.To(false)},
					}
					out, _ := mutate(op)
					Expect(*out.Spec.MemoryAdvanced.ReservationLockedToMax.Default).To(BeFalse())
				})

				It("fills only the default of a lock policy that lists none", func() {
					withDevice()
					ctx.vmClass.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
						ReservationLockedToMax: &vmopv1.BoolPolicy{},
					}
					out, _ := mutate(op)
					Expect(out.Spec.MemoryAdvanced.ReservationLockedToMax).To(Equal(vmopv1.FixedClassBool(true)))
				})

				It("does not complete number ranges", func() {
					withDevice()
					ctx.vmClass.Spec.CPU = &vmopv1.ResourceQuantityRange{
						Min:     ptr.To(resource.MustParse("1")),
						Max:     ptr.To(resource.MustParse("8")),
						Default: ptr.To(resource.MustParse("2")),
					}
					ctx.vmClass.Spec.Memory = &vmopv1.ResourceQuantityRange{
						Max: ptr.To(resource.MustParse("8Gi")),
					}
					want := ctx.vmClass.Spec.DeepCopy()
					out, paths := mutate(op)
					Expect(out.Spec.CPU).To(Equal(want.CPU))
					Expect(out.Spec.Memory).To(Equal(want.Memory))
					Expect(out.Spec.Hardware.VGPUs).To(Equal(want.Hardware.VGPUs))
					for _, p := range paths {
						Expect(p).ToNot(ContainSubstring("/spec/cpu"))
						Expect(p).ToNot(ContainSubstring("/spec/memory/"))
					}
				})

				It("is idempotent", func() {
					withDevice()
					out, _ := mutate(op)
					ctx.vmClass = out
					oldClass = out.DeepCopy()
					_, paths := mutate(op)
					Expect(paths).To(BeEmpty())
				})
			})

			When("the capability is disabled on "+string(op), func() {
				BeforeEach(func() {
					setCapability(false)
				})

				It("leaves the class unchanged", func() {
					withDevice()
					out, paths := mutate(op)
					Expect(paths).To(BeEmpty())
					Expect(out.Spec.UnlistedFieldPolicy).To(BeEmpty())
					Expect(out.Spec.MemoryAdvanced).To(BeNil())
				})

				It("still removes a shadowed raw key", func() {
					ctx.vmClass.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
						IOMMUEnabled: vmopv1.FixedClassBool(true),
					}
					ctx.vmClass.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","flags":{"vvtdEnabled":false}}`)
					_, paths := mutate(op)
					Expect(paths).To(ContainElement("/spec/configSpec"))
					Expect(paths).ToNot(ContainElement("/spec/unlistedFieldPolicy"))
				})
			})
		}

		When("the capability is enabled", func() {
			BeforeEach(func() {
				setCapability(true)
			})

			It("leaves a metadata-only update alone", func() {
				withDevice()
				oldClass = ctx.vmClass.DeepCopy()
				ctx.vmClass.Finalizers = []string{"example.com/test"}
				out, paths := mutate(admissionv1.Update)
				Expect(paths).To(BeEmpty())
				Expect(out.Spec.UnlistedFieldPolicy).To(BeEmpty())
			})

			It("defaults an update that changes the spec", func() {
				oldClass = ctx.vmClass.DeepCopy()
				withDevice()
				out, _ := mutate(admissionv1.Update)
				Expect(out.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))
				Expect(out.Spec.MemoryAdvanced.ReservationLockedToMax).To(Equal(vmopv1.FixedClassBool(true)))
			})

			It("does not default a class under deletion", func() {
				now := metav1.Now()
				ctx.vmClass.DeletionTimestamp = &now
				_, paths := mutate(admissionv1.Create)
				Expect(paths).To(BeEmpty())
			})
		})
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

// applyObjectPatch applies one add, replace or remove JSON patch operation
// whose path walks only JSON objects, which is all this webhook emits for
// the fields under test.
func applyObjectPatch(doc map[string]any, op, path string, value any) {
	keys := strings.Split(strings.TrimPrefix(path, "/"), "/")
	cur := doc
	for _, k := range keys[:len(keys)-1] {
		next, ok := cur[k].(map[string]any)
		Expect(ok).To(BeTrue(), "patch path %q is not an object path", path)
		cur = next
	}
	last := keys[len(keys)-1]
	switch op {
	case "add", "replace":
		cur[last] = value
	case "remove":
		delete(cur, last)
	default:
		Fail("unexpected patch op " + op)
	}
}
