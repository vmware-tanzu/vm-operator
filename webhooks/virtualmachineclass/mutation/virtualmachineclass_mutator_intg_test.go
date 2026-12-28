// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mutation_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"sigs.k8s.io/controller-runtime/pkg/client"

	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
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
				// Restore what the suite enables for every test.
				pkgcfg.SetContext(suite, func(config *pkgcfg.Config) {
					config.Features.VMServiceClasslessVM = true
				})
			})

			When("the capability is enabled", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(suite, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = true
					})
				})

				It("persists Deny and leaves the memory lock to validation on create", func() {
					Expect(ctx.Client.Create(ctx, vmClass)).To(Succeed())
					out := get()
					Expect(out.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))
					Expect(out.Spec.MemoryAdvanced).To(BeNil())
				})

				It("keeps a class written with Allow", func() {
					vmClass.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
					Expect(ctx.Client.Create(ctx, vmClass)).To(Succeed())
					Expect(get().Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyAllow))
				})

				It("persists Deny on an update that changes the spec", func() {
					// Write the class before the capability is enabled so that
					// it has no policy, as a class written by an older
					// release does.
					pkgcfg.SetContext(suite, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = false
					})
					Expect(ctx.Client.Create(ctx, vmClass)).To(Succeed())
					Expect(get().Spec.UnlistedFieldPolicy).To(BeEmpty())

					pkgcfg.SetContext(suite, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = true
					})

					// A metadata-only write is not defaulted.
					obj := get()
					patch := client.MergeFrom(obj.DeepCopy())
					obj.Labels = map[string]string{"test": "metadata"}
					Expect(ctx.Client.Patch(ctx, obj, patch)).To(Succeed())
					Expect(get().Spec.UnlistedFieldPolicy).To(BeEmpty())

					// A write that changes the spec is.
					obj = get()
					patch = client.MergeFrom(obj.DeepCopy())
					obj.Spec.Hardware.Version = &vmopv1.IntRange{
						Default: ptr.To[int32](21),
					}
					Expect(ctx.Client.Patch(ctx, obj, patch)).To(Succeed())
					out := get()
					Expect(out.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))
					Expect(out.Spec.MemoryAdvanced).To(BeNil())
				})
			})

			When("the capability is disabled", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(suite, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = false
					})
				})

				It("leaves the class as written", func() {
					Expect(ctx.Client.Create(ctx, vmClass)).To(Succeed())
					out := get()
					Expect(out.Spec.UnlistedFieldPolicy).To(BeEmpty())
					Expect(out.Spec.MemoryAdvanced).To(BeNil())
				})
			})
		})

		Context("legacy CPU that waits for a minimum host CPU frequency", func() {
			It("resolves when a patch that changes nothing finds the frequency", func() {
				vmClass.Spec.Resources.Requests.CPUFrequency = nil
				vmClass.Spec.Resources.Limits.CPUFrequency = nil
				vmopv1.SetClassLegacyCPU(&vmClass.ObjectMeta, vmopv1.ClassLegacyCPU{
					Requests: vmopv1.ClassLegacyCPUValue{Cores: "2"},
				})
				// No ConfigTarget publishes a frequency, so the class waits.
				Expect(ctx.Client.Create(ctx, vmClass)).To(Succeed())
				obj := &vmopv1.VirtualMachineClass{}
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vmClass), obj)).To(Succeed())
				Expect(obj.Spec.Resources.Requests.CPUFrequency).To(BeNil())
				Expect(vmopv1.ClassLegacyCPUPending(&obj.Spec, obj.Annotations)).To(BeTrue())
				// It is not stamped, so a VM cannot use it yet.
				Expect(obj.Annotations).ToNot(HaveKey(pkgconst.ClassZoneBackfillVersionAnnotationKey))

				target := &vimv1.ConfigTarget{}
				target.Name = "domain-c-heal-" + ctx.Namespace
				Expect(ctx.Client.Create(ctx, target)).To(Succeed())
				// The shared context is cleared before the cleanup runs.
				testCtx := ctx
				DeferCleanup(func() {
					Expect(client.IgnoreNotFound(testCtx.Client.Delete(testCtx, target))).To(Succeed())
					Eventually(func(g Gomega) {
						var list vimv1.ConfigTargetList
						g.Expect(testCtx.Client.List(testCtx, &list)).To(Succeed())
						g.Expect(list.Items).To(BeEmpty())
					}).Should(Succeed())
				})
				target.Status.MinHostCPUMHz = 2000
				Expect(ctx.Client.Status().Update(ctx, target)).To(Succeed())

				// The webhook reads the ConfigTarget from the manager's cache.
				// A patch with only the resource version, as the class
				// controller sends to heal the class, still reaches the
				// webhook as an update, which resolves the class.
				Eventually(func(g Gomega) {
					g.Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vmClass), obj)).To(Succeed())
					healed := obj.DeepCopy()
					g.Expect(ctx.Client.Patch(ctx, healed,
						client.MergeFromWithOptions(obj, client.MergeFromWithOptimisticLock{}))).To(Succeed())
					g.Expect(healed.Spec.Resources.Requests.CPUFrequency).To(Equal(vmopv1.FixedClassCPUFrequency(4000)))
					g.Expect(vmopv1.ParseClassLegacyCPU(healed.Annotations).Requests).
						To(Equal(vmopv1.ClassLegacyCPUValue{Cores: "2", MHz: 2000}))
					g.Expect(vmopv1.ClassLegacyCPUPending(&healed.Spec, healed.Annotations)).To(BeFalse())
					g.Expect(healed.Annotations).To(HaveKeyWithValue(
						pkgconst.ClassZoneBackfillVersionAnnotationKey,
						pkgconst.ClassZoneBackfillVersion))
				}).Should(Succeed())
			})
		})

		Context("legacy CPU", func() {
			var target *vimv1.ConfigTarget

			BeforeEach(func() {
				target = &vimv1.ConfigTarget{}
				target.Name = "domain-c-" + ctx.Namespace
				Expect(ctx.Client.Create(ctx, target)).To(Succeed())
				target.Status.MinHostCPUMHz = 2000
				Expect(ctx.Client.Status().Update(ctx, target)).To(Succeed())

				// The webhook reads the ConfigTarget from the manager's
				// cache, so wait for it to see the minimum.
				Eventually(func(g Gomega) {
					var got vimv1.ConfigTarget
					g.Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(target), &got)).To(Succeed())
					g.Expect(got.Status.MinHostCPUMHz).To(BeNumerically("==", 2000))
				}).Should(Succeed())
			})
			AfterEach(func() {
				Expect(client.IgnoreNotFound(ctx.Client.Delete(ctx, target))).To(Succeed())
				Eventually(func(g Gomega) {
					var list vimv1.ConfigTargetList
					g.Expect(ctx.Client.List(ctx, &list)).To(Succeed())
					g.Expect(list.Items).To(BeEmpty())
				}).Should(Succeed())
			})

			It("sets the frequency of cores an older API version wrote", func() {
				vmClass.Spec.Resources.Requests.CPUFrequency = nil
				vmClass.Spec.Resources.Limits.CPUFrequency = nil
				vmopv1.SetClassLegacyCPU(&vmClass.ObjectMeta, vmopv1.ClassLegacyCPU{
					Requests: vmopv1.ClassLegacyCPUValue{Cores: "2"},
				})
				Expect(ctx.Client.Create(ctx, vmClass)).To(Succeed())

				Eventually(func(g Gomega) {
					obj := &vmopv1.VirtualMachineClass{}
					g.Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vmClass), obj)).To(Succeed())
					g.Expect(obj.Spec.Resources.Requests.CPUFrequency).To(Equal(vmopv1.FixedClassCPUFrequency(4000)))
					g.Expect(vmopv1.ParseClassLegacyCPU(obj.Annotations).Requests).
						To(Equal(vmopv1.ClassLegacyCPUValue{Cores: "2", MHz: 2000}))
					g.Expect(obj.Annotations).To(HaveKeyWithValue(
						pkgconst.ClassZoneBackfillVersionAnnotationKey,
						pkgconst.ClassZoneBackfillVersion))
				}).Should(Succeed())
			})
		})
	})
}
