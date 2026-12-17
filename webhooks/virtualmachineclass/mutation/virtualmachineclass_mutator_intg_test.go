// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mutation_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func intgTests() {
	Describe(
		"Mutate",
		Label(
			testlabels.Create,
			testlabels.Update,
			testlabels.Delete,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Mutation,
			testlabels.Webhook,
		),
		intgTestsMutating,
	)
}

type intgMutatingWebhookContext struct {
	builder.IntegrationTestContext
	vmClass *vmopv1.VirtualMachineClass
}

func newIntgMutatingWebhookContext() *intgMutatingWebhookContext {
	ctx := &intgMutatingWebhookContext{
		IntegrationTestContext: *suite.NewIntegrationTestContext(),
	}

	ctx.vmClass = builder.DummyVirtualMachineClassGenName()
	ctx.vmClass.Namespace = ctx.Namespace

	return ctx
}

func intgTestsMutating() {
	var (
		ctx     *intgMutatingWebhookContext
		vmClass *vmopv1.VirtualMachineClass
	)

	BeforeEach(func() {
		ctx = newIntgMutatingWebhookContext()
		vmClass = ctx.vmClass.DeepCopy()
	})
	AfterEach(func() {
		ctx = nil
	})

	Describe("mutate", func() {
		Context("placeholder", func() {
			BeforeEach(func() {
			})

			It("should work", func() {
				err := ctx.Client.Create(ctx, vmClass)
				Expect(err).ToNot(HaveOccurred())
			})
		})

		Context("class defaults", func() {
			get := func() *vmopv1.VirtualMachineClass {
				out := &vmopv1.VirtualMachineClass{}
				ExpectWithOffset(1, ctx.Client.Get(ctx, client.ObjectKeyFromObject(vmClass), out)).To(Succeed())
				return out
			}

			BeforeEach(func() {
				vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
					Default: []vmopv1.VGPUDevice{{Name: "gpu", ProfileName: "grid_p100-8q"}},
				}
			})
			AfterEach(func() {
				pkgcfg.SetContext(suite, func(config *pkgcfg.Config) {
					config.Features.VMServiceClasslessVM = false
				})
			})

			When("the capability is enabled", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(suite, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = true
					})
				})

				It("persists Deny and the memory lock on create", func() {
					Expect(ctx.Client.Create(ctx, vmClass)).To(Succeed())
					out := get()
					Expect(out.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))
					Expect(out.Spec.MemoryAdvanced).ToNot(BeNil())
					Expect(out.Spec.MemoryAdvanced.ReservationLockedToMax).To(Equal(vmopv1.FixedClassBool(true)))
				})

				It("keeps a class written with Allow", func() {
					vmClass.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
					Expect(ctx.Client.Create(ctx, vmClass)).To(Succeed())
					Expect(get().Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyAllow))
				})
			})

			When("the capability is disabled", func() {
				It("leaves the class as written", func() {
					Expect(ctx.Client.Create(ctx, vmClass)).To(Succeed())
					out := get()
					Expect(out.Spec.UnlistedFieldPolicy).To(BeEmpty())
					Expect(out.Spec.MemoryAdvanced).To(BeNil())
				})
			})
		})
	})
}
