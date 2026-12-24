// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mutation_test

import (
	"encoding/json"
	"net/http"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	admissionv1 "k8s.io/api/admission/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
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

	Describe("a class that cannot be decoded", func() {
		for _, op := range []admissionv1.Operation{admissionv1.Create, admissionv1.Update} {
			It("is rejected as a bad request on "+string(op), func() {
				ctx.WebhookRequestContext.Op = op
				ctx.WebhookRequestContext.OldObj = ctx.WebhookRequestContext.Obj.DeepCopy()
				Expect(unstructured.SetNestedField(
					ctx.WebhookRequestContext.Obj.Object,
					"lots", "spec", "cpu", "min")).To(Succeed())

				response := ctx.Mutate(&ctx.WebhookRequestContext)
				Expect(response.Allowed).To(BeFalse())
				Expect(response.Result.Code).To(Equal(int32(http.StatusBadRequest)))
			})
		}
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

	Describe("raw allocation leaves a typed resource default supplies", func() {
		It("removes the leaf and keeps the allocation, even when empty", func() {
			ctx.vmClass.Spec.Resources.Requests.Memory = vmopv1.FixedClassResource(resource.MustParse("1Gi"))
			ctx.vmClass.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","memoryAllocation":{"reservation":0}}`)
			obj, err := builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj = obj
			ctx.WebhookRequestContext.OldObj = obj.DeepCopyObject().(*unstructured.Unstructured)
			ctx.WebhookRequestContext.Op = admissionv1.Update
			ctx.WebhookRequestContext.RawObj, err = json.Marshal(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())

			response := ctx.Mutate(&ctx.WebhookRequestContext)
			Expect(response.Allowed).To(BeTrue())
			patched, err := json.Marshal(response.Patches)
			Expect(err).ToNot(HaveOccurred())
			Expect(string(patched)).To(ContainSubstring(
				`"remove","path":"/spec/configSpec/memoryAllocation/reservation"`))
			Expect(string(patched)).ToNot(ContainSubstring(
				`"remove","path":"/spec/configSpec/memoryAllocation"}`))
		})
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

	Describe("legacy CPU", func() {
		var (
			classless bool
			targets   []client.Object
			cached    func() uint64
		)

		BeforeEach(func() {
			classless = true
			targets = nil
			cached = nil
		})

		// mutate runs the mutator for the class and returns the class the
		// patches produce.
		mutate := func(op admissionv1.Operation, class *vmopv1.VirtualMachineClass) (*vmopv1.VirtualMachineClass, admission.Response) {
			obj, err := builder.ToUnstructured(class)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj = obj
			ctx.WebhookRequestContext.OldObj = obj.DeepCopyObject().(*unstructured.Unstructured)
			ctx.WebhookRequestContext.Op = op
			ctx.WebhookRequestContext.RawObj, err = json.Marshal(class)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.WebhookContext.Context = pkgcfg.UpdateContext(
				pkgcfg.NewContext(),
				func(config *pkgcfg.Config) { config.Features.VMServiceClasslessVM = classless })

			m := mutation.NewMutatorWithMinCPUFrequency(builder.NewFakeClient(targets...), cached)
			response := m.Mutate(&ctx.WebhookRequestContext)
			Expect(response.Allowed).To(BeTrue())

			var doc map[string]any
			Expect(json.Unmarshal(ctx.WebhookRequestContext.RawObj, &doc)).To(Succeed())
			for _, patch := range response.Patches {
				applyPatch(doc, patch.Operation, patch.Path, patch.Value)
			}
			raw, err := json.Marshal(doc)
			Expect(err).ToNot(HaveOccurred())
			result := &vmopv1.VirtualMachineClass{}
			Expect(json.Unmarshal(raw, result)).To(Succeed())
			return result, response
		}

		// baseClass is the dummy class without CPU or memory resources.
		baseClass := func() *vmopv1.VirtualMachineClass {
			class := ctx.vmClass.DeepCopy()
			// A class as a writer sends it, before the webhook stamps it.
			delete(class.Annotations, pkgconst.ClassZoneBackfillVersionAnnotationKey)
			class.Spec.Resources.Requests = vmopv1.VirtualMachineClassResourceSpec{}
			class.Spec.Resources.Limits = vmopv1.VirtualMachineClassResourceSpec{}
			// Keep the unlistedFieldPolicy default out of these cases, which
			// are about the legacy CPU.
			class.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
			return class
		}

		withCores := func(requests, limits string) *vmopv1.VirtualMachineClass {
			class := baseClass()
			vmopv1.SetClassLegacyCPU(&class.ObjectMeta, vmopv1.ClassLegacyCPU{
				Requests: vmopv1.ClassLegacyCPUValue{Cores: requests},
				Limits:   vmopv1.ClassLegacyCPUValue{Cores: limits},
			})
			return class
		}

		expectStamped := func(class *vmopv1.VirtualMachineClass) {
			ExpectWithOffset(1, class.Annotations).To(HaveKeyWithValue(
				pkgconst.ClassZoneBackfillVersionAnnotationKey,
				pkgconst.ClassZoneBackfillVersion))
		}

		expectNotStamped := func(class *vmopv1.VirtualMachineClass) {
			ExpectWithOffset(1, class.Annotations).ToNot(
				HaveKey(pkgconst.ClassZoneBackfillVersionAnnotationKey))
		}

		configTarget := func(name string, mhz int64) *vimv1.ConfigTarget {
			target := &vimv1.ConfigTarget{}
			target.Name = name
			target.Status.MinHostCPUMHz = mhz
			return target
		}

		for _, op := range []admissionv1.Operation{admissionv1.Create, admissionv1.Update} {
			Context("on "+string(op), func() {
				When("the classless VM capability is enabled", func() {
					It("sets the frequency from the lowest ConfigTarget minimum and records it", func() {
						targets = []client.Object{
							configTarget("domain-c1", 2400),
							configTarget("domain-c2", 2000),
							configTarget("domain-c3", 0),
						}
						result, response := mutate(op, withCores("2", "4"))
						Expect(response.Patches).ToNot(BeEmpty())
						expectStamped(result)
						Expect(result.Spec.Resources.Requests.CPUFrequency).To(Equal(vmopv1.FixedClassCPUFrequency(4000)))
						Expect(result.Spec.Resources.Limits.CPUFrequency).To(Equal(vmopv1.FixedClassCPUFrequency(8000)))
						Expect(vmopv1.ParseClassLegacyCPU(result.Annotations)).To(Equal(vmopv1.ClassLegacyCPU{
							Requests: vmopv1.ClassLegacyCPUValue{Cores: "2", MHz: 2000},
							Limits:   vmopv1.ClassLegacyCPUValue{Cores: "4", MHz: 2000},
						}))
					})

					It("ignores the provider's cached frequency", func() {
						targets = []client.Object{configTarget("domain-c1", 2000)}
						cached = func() uint64 { return 3000 }
						result, _ := mutate(op, withCores("2", ""))
						Expect(result.Spec.Resources.Requests.CPUFrequency).To(Equal(vmopv1.FixedClassCPUFrequency(4000)))
					})

					It("leaves the class unchanged until a ConfigTarget publishes a minimum", func() {
						targets = []client.Object{configTarget("domain-c1", 0)}
						class := withCores("2", "4")
						result, response := mutate(op, class)
						Expect(response.Patches).To(BeEmpty())
						expectNotStamped(result)
						Expect(result.Spec.Resources.Requests.CPUFrequency).To(BeNil())
						Expect(vmopv1.ParseClassLegacyCPU(result.Annotations)).To(Equal(vmopv1.ParseClassLegacyCPU(class.Annotations)))
					})
				})

				When("the classless VM capability is disabled", func() {
					BeforeEach(func() { classless = false })

					It("sets the frequency from the provider's cached minimum", func() {
						targets = []client.Object{configTarget("domain-c1", 2400)}
						cached = func() uint64 { return 3000 }
						result, _ := mutate(op, withCores("2", "4"))
						expectStamped(result)
						Expect(result.Spec.Resources.Requests.CPUFrequency).To(Equal(vmopv1.FixedClassCPUFrequency(6000)))
						Expect(result.Spec.Resources.Limits.CPUFrequency).To(Equal(vmopv1.FixedClassCPUFrequency(12000)))
						Expect(vmopv1.ParseClassLegacyCPU(result.Annotations).Requests.MHz).To(Equal(int64(3000)))
					})

					It("rounds fractional cores up to a whole MHz", func() {
						cached = func() uint64 { return 2001 }
						result, _ := mutate(op, withCores("500m", ""))
						Expect(result.Spec.Resources.Requests.CPUFrequency).To(Equal(vmopv1.FixedClassCPUFrequency(1001)))
					})

					It("leaves the class unchanged until the provider has a minimum", func() {
						cached = func() uint64 { return 0 }
						result, response := mutate(op, withCores("2", "4"))
						Expect(response.Patches).To(BeEmpty())
						expectNotStamped(result)
					})

					It("leaves the class unchanged without a provider", func() {
						result, response := mutate(op, withCores("2", "4"))
						Expect(response.Patches).To(BeEmpty())
						expectNotStamped(result)
					})
				})

				It("keeps the recorded frequency and the frequency of a class it already resolved", func() {
					targets = []client.Object{configTarget("domain-c1", 1000)}
					class := withCores("2", "")
					class.Spec.Resources.Requests.CPUFrequency = vmopv1.FixedClassCPUFrequency(4800)
					vmopv1.SetClassLegacyCPU(&class.ObjectMeta, vmopv1.ClassLegacyCPU{
						Requests: vmopv1.ClassLegacyCPUValue{Cores: "2", MHz: 2400},
					})
					result, _ := mutate(op, class)
					Expect(result.Spec.Resources.Requests.CPUFrequency).To(Equal(vmopv1.FixedClassCPUFrequency(4800)))
					Expect(vmopv1.ParseClassLegacyCPU(result.Annotations).Requests.MHz).To(Equal(int64(2400)))
					expectStamped(result)
				})

				It("records the minimum for a frequency a v1alpha6 writer set", func() {
					targets = []client.Object{configTarget("domain-c1", 2400)}
					class := baseClass()
					class.Spec.Resources.Requests.CPUFrequency = vmopv1.FixedClassCPUFrequency(4800)
					result, _ := mutate(op, class)
					Expect(result.Spec.Resources.Requests.CPUFrequency).To(Equal(vmopv1.FixedClassCPUFrequency(4800)))
					Expect(vmopv1.ParseClassLegacyCPU(result.Annotations)).To(Equal(vmopv1.ClassLegacyCPU{
						Requests: vmopv1.ClassLegacyCPUValue{MHz: 2400},
					}))
				})

				It("does not record a minimum for an unlimited limit", func() {
					targets = []client.Object{configTarget("domain-c1", 2400)}
					class := baseClass()
					class.Spec.Resources.Limits.CPUFrequency = &vmopv1.CPUFrequencyRange{}
					result, _ := mutate(op, class)
					Expect(result.Annotations).ToNot(HaveKey(vmopv1.ClassLegacyCPUAnnotationKey))
					expectStamped(result)
				})

				It("drops the record of a frequency a v1alpha6 writer cleared", func() {
					targets = []client.Object{configTarget("domain-c1", 2400)}
					class := baseClass()
					vmopv1.SetClassLegacyCPU(&class.ObjectMeta, vmopv1.ClassLegacyCPU{
						Requests: vmopv1.ClassLegacyCPUValue{Cores: "2", MHz: 2400},
						Limits:   vmopv1.ClassLegacyCPUValue{Cores: "4", MHz: 2400},
					})
					class.Spec.Resources.Limits.CPUFrequency = &vmopv1.CPUFrequencyRange{}
					result, _ := mutate(op, class)
					Expect(result.Spec.Resources.Requests.CPUFrequency).To(BeNil())
					Expect(result.Spec.Resources.Limits.CPUFrequency).To(Equal(&vmopv1.CPUFrequencyRange{}))
					Expect(result.Annotations).ToNot(HaveKey(vmopv1.ClassLegacyCPUAnnotationKey))
				})

				It("does nothing for a class with no CPU frequency and no legacy CPU", func() {
					targets = []client.Object{configTarget("domain-c1", 2400)}
					result, _ := mutate(op, baseClass())
					Expect(result.Annotations).ToNot(HaveKey(vmopv1.ClassLegacyCPUAnnotationKey))
					expectStamped(result)
				})
			})
		}

		Context("the zone backfill stamp", func() {
			BeforeEach(func() {
				classless = true
				targets = []client.Object{configTarget("domain-c1", 2400)}
			})

			It("is set when the cores resolve", func() {
				result, _ := mutate(admissionv1.Create, withCores("2", "4"))
				expectStamped(result)
			})

			It("is set on a native v1alpha6 class with nothing zone-dependent", func() {
				targets = nil
				result, response := mutate(admissionv1.Create, baseClass())
				expectStamped(result)
				Expect(response.Patches).ToNot(BeEmpty())
			})

			It("is set on a native class that carries a frequency", func() {
				targets = nil
				class := baseClass()
				class.Spec.Resources.Requests.CPUFrequency = vmopv1.FixedClassCPUFrequency(4800)
				result, _ := mutate(admissionv1.Update, class)
				expectStamped(result)
			})

			It("is not set when the minimum host frequency is not known", func() {
				targets = []client.Object{configTarget("domain-c1", 0)}
				result, _ := mutate(admissionv1.Create, withCores("2", ""))
				expectNotStamped(result)
			})

			It("is not set without ConfigTargets", func() {
				targets = nil
				result, _ := mutate(admissionv1.Update, withCores("2", ""))
				expectNotStamped(result)
			})

			It("is not set when only the limit's cores are unresolved", func() {
				targets = []client.Object{configTarget("domain-c1", 0)}
				result, _ := mutate(admissionv1.Update, withCores("", "4"))
				expectNotStamped(result)
			})

			It("is removed when the cores are unresolved", func() {
				targets = nil
				class := withCores("2", "")
				class.Annotations[pkgconst.ClassZoneBackfillVersionAnnotationKey] = pkgconst.ClassZoneBackfillVersion
				result, response := mutate(admissionv1.Update, class)
				Expect(response.Patches).ToNot(BeEmpty())
				expectNotStamped(result)
			})

			It("is replaced when it is an older version", func() {
				class := baseClass()
				class.Annotations[pkgconst.ClassZoneBackfillVersionAnnotationKey] = "0"
				result, _ := mutate(admissionv1.Update, class)
				expectStamped(result)
			})

			It("is left alone when it is current and everything resolved", func() {
				class := baseClass()
				class.Annotations[pkgconst.ClassZoneBackfillVersionAnnotationKey] = pkgconst.ClassZoneBackfillVersion
				_, response := mutate(admissionv1.Update, class)
				Expect(response.Patches).To(BeEmpty())
			})

			It("is not set on delete", func() {
				result, response := mutate(admissionv1.Delete, baseClass())
				Expect(response.Patches).To(BeEmpty())
				expectNotStamped(result)
			})
		})

		It("does not resolve on delete", func() {
			targets = []client.Object{configTarget("domain-c1", 2400)}
			_, response := mutate(admissionv1.Delete, withCores("2", "4"))
			Expect(response.Patches).To(BeEmpty())
		})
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

				It("never sets the memory lock, even for a class that attaches devices", func() {
					withDevice()
					ctx.vmClass.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
						Default: []vmopv1.DynamicDirectPathIODevice{{Name: "ddpio"}},
					}
					out, paths := mutate(op)
					Expect(out.Spec.MemoryAdvanced).To(BeNil())
					for _, p := range paths {
						Expect(p).ToNot(ContainSubstring("memoryAdvanced"))
					}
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

// applyPatch applies one JSON patch operation, on an object member, to the
// document.
func applyPatch(doc map[string]any, op, path string, value any) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i := range parts {
		parts[i] = strings.NewReplacer("~1", "/", "~0", "~").Replace(parts[i])
	}
	parent := doc
	for _, part := range parts[:len(parts)-1] {
		next, ok := parent[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			parent[part] = next
		}
		parent = next
	}
	last := parts[len(parts)-1]
	if op == "remove" {
		delete(parent, last)
		return
	}
	parent[last] = value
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
