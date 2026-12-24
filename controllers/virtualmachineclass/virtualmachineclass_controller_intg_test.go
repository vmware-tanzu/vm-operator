// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func intgTests() {
	Describe(
		"Reconcile",
		Label(
			testlabels.Controller,
			testlabels.EnvTest,
			testlabels.API,
		),
		intgTestsReconcile,
	)
}

func intgTestsReconcile() {
	var (
		ctx     *builder.IntegrationTestContext
		vmClass *vmopv1.VirtualMachineClass
	)

	BeforeEach(func() {
		ctx = suite.NewIntegrationTestContext()

		vmClass = &vmopv1.VirtualMachineClass{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "small",
				Namespace: "default",
			},
			Spec: vmopv1.VirtualMachineClassSpec{
				CPU:    &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("4"))},
				Memory: &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("1Gi"))},
				Resources: vmopv1.VirtualMachineClassResources{
					Requests: vmopv1.VirtualMachineClassResourcePolicy{
						CPUFrequency: &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("1000MHz"))},
						Memory:       &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("100Mi"))},
					},
					Limits: vmopv1.VirtualMachineClassResourcePolicy{
						CPUFrequency: &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("2000MHz"))},
						Memory:       &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("200Mi"))},
					},
				},
			},
		}

		setConfigSpec(vmClass)

		pkgcfg.SetContext(suite, func(config *pkgcfg.Config) {
			config.Features.ImmutableClasses = true
		})
	})

	AfterEach(func() {
		ctx.AfterEach()
	})

	Context("Reconcile", func() {
		BeforeEach(func() {
			Expect(ctx.Client.Create(ctx, vmClass)).To(Succeed())
		})

		AfterEach(func() {
			err := ctx.Client.Delete(ctx, vmClass)
			Expect(err == nil || apierrors.IsNotFound(err)).To(BeTrue())
		})

		It("Should reconcile VirtualMachineClassInstance", func() {
			By("validating that the instance was created")
			Eventually(func(g Gomega) {
				var list vmopv1.VirtualMachineClassInstanceList
				g.Expect(ctx.Client.List(ctx, &list, client.InNamespace(vmClass.Namespace))).To(Succeed())
				g.Expect(list.Items).To(HaveLen(1))

				instance := list.Items[0]

				g.Expect(instance.Annotations).ToNot(BeEmpty())
				g.Expect(instance.Annotations[pkgconst.VirtualMachineClassHashAnnotationKey]).ToNot(BeEmpty())

				g.Expect(instance.Labels).ToNot(BeEmpty())
				g.Expect(instance.Labels[vmopv1.VMClassInstanceActiveLabelKey]).To(Equal(""))

				// Ensure owner reference is set
				g.Expect(instance.OwnerReferences).To(HaveLen(1))
				g.Expect(instance.OwnerReferences[0].Name).To(Equal(vmClass.Name))
			}).Should(Succeed())
		})

		When("class config is updated", func() {
			It("Should create new VirtualMachineClassInstance", func() {
				Eventually(func(g Gomega) {
					var list vmopv1.VirtualMachineClassInstanceList
					g.Expect(ctx.Client.List(ctx, &list, client.InNamespace(vmClass.Namespace))).To(Succeed())
					g.Expect(list.Items).To(HaveLen(1))
				}).Should(Succeed())

				By("Modify the class config")
				vmClass.Spec.CPU.Default = ptr.To(resource.MustParse("3"))
				setConfigSpec(vmClass)

				Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())

				By("Validating that only one instance is active")
				Eventually(func(g Gomega) {
					var list vmopv1.VirtualMachineClassInstanceList
					g.Expect(ctx.Client.List(ctx, &list, client.InNamespace(vmClass.Namespace))).To(Succeed())
					g.Expect(list.Items).To(HaveLen(2))

					activeCount := 0
					inactiveCount := 0
					for _, item := range list.Items {
						if _, hasActiveLabel := item.Labels[vmopv1.VMClassInstanceActiveLabelKey]; hasActiveLabel {
							activeCount++
						} else {
							inactiveCount++
						}
					}

					g.Expect(activeCount).To(Equal(1))
					g.Expect(inactiveCount).To(Equal(1))
				}).Should(Succeed())
			})

			It("creates a new instance for an advanced policy-only edit", func() {
				// Instances of a deleted class from an earlier test can remain,
				// since envtest has no garbage collector, so count only the ones
				// this class instance owns.
				owned := func(g Gomega) int {
					var list vmopv1.VirtualMachineClassInstanceList
					g.Expect(ctx.Client.List(ctx, &list, client.InNamespace(vmClass.Namespace))).To(Succeed())
					n := 0
					for _, item := range list.Items {
						for _, ref := range item.OwnerReferences {
							if ref.UID == vmClass.UID {
								n++
							}
						}
					}
					return n
				}
				Eventually(func(g Gomega) {
					g.Expect(owned(g)).To(Equal(1))
				}).Should(Succeed())

				By("Modify only the advanced policies")
				vmClass.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
					PreferHTEnabled: &vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(true)},
				}
				Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())

				Eventually(func(g Gomega) {
					g.Expect(owned(g)).To(Equal(2))
				}).Should(Succeed())
			})
		})

		When("the status is written", func() {
			var zone vmopv1.VirtualMachineClassZoneStatus

			BeforeEach(func() {
				zone = vmopv1.VirtualMachineClassZoneStatus{
					Name: "zone-a",
					CPU: &vmopv1.ResourceQuantityRange{
						Min:     ptr.To(resource.MustParse("1")),
						Max:     ptr.To(resource.MustParse("6")),
						Default: ptr.To(resource.MustParse("2")),
					},
					CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
						IOMMUEnabled: &vmopv1.BoolPolicy{Default: ptr.To(false), AllowOverride: ptr.To(true)},
						LatencySensitivity: &vmopv1.EnumPolicy{
							Default: ptr.To("Normal"),
							Allowed: &[]string{"Normal", "High"},
						},
						Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
							CoresPerSocket: &vmopv1.IntRange{Min: ptr.To[int32](1), Max: ptr.To[int32](6), Default: ptr.To[int32](1)},
						},
					},
					Conditions: []metav1.Condition{{
						Type:               vmopv1.VirtualMachineClassConditionCompatible,
						Status:             metav1.ConditionFalse,
						Reason:             vmopv1.VirtualMachineClassReasonNotCompliant,
						Message:            "memory: default 8Gi exceeds max 4Gi",
						LastTransitionTime: metav1.Now(),
					}},
					Resources: &vmopv1.VirtualMachineClassResources{
						Requests: vmopv1.VirtualMachineClassResourcePolicy{
							CPUFrequency: &vmopv1.CPUFrequencyRange{
								Min:     ptr.To(vmopv1.CPUFrequency("200MHz")),
								Max:     ptr.To(vmopv1.CPUFrequency("2.4GHz")),
								Default: ptr.To(vmopv1.CPUFrequency("1GHz")),
							},
						},
					},
					ReservedProfileName: &vmopv1.EnumPolicy{
						Default: ptr.To("gold"),
						Allowed: &[]string{"gold", "silver"},
					},
					Hardware: &vmopv1.VirtualMachineClassHardware{
						VGPUs: &vmopv1.VGPUDeviceListPolicy{
							Count:   &vmopv1.CountRange{Min: ptr.To[int32](0), Max: ptr.To[int32](4)},
							Default: []vmopv1.VGPUDevice{{Name: "gpu-0", ProfileName: "profile-a"}},
						},
						DynamicDirectPathIODevices: &vmopv1.DynamicDirectPathIODeviceListPolicy{
							Default: []vmopv1.DynamicDirectPathIODevice{
								{Name: "dev-0", VendorID: 4318, DeviceID: 8000, CustomLabel: "gpu-0"},
							},
						},
					},
					Network: &vmopv1.VirtualMachineClassNetwork{
						Interfaces: &vmopv1.NetworkInterfaceListPolicy{
							Count: &vmopv1.CountRange{Min: ptr.To[int32](1), Max: ptr.To[int32](2)},
						},
					},
					Advanced: &vmopv1.VirtualMachineClassZoneAdvancedPolicy{
						PreferHTEnabled: &vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(true)},
					},
				}
			})

			updateStatus := func() error {
				obj := &vmopv1.VirtualMachineClass{}
				if err := ctx.Client.Get(ctx, client.ObjectKeyFromObject(vmClass), obj); err != nil {
					return err
				}
				obj.Status.ObservedGeneration = obj.Generation
				obj.Status.Zones = []vmopv1.VirtualMachineClassZoneStatus{zone}
				return ctx.Client.Status().Update(ctx, obj)
			}

			It("Should persist the zones", func() {
				Expect(updateStatus()).To(Succeed())

				obj := &vmopv1.VirtualMachineClass{}
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vmClass), obj)).To(Succeed())
				Expect(obj.Status.Zones).To(HaveLen(1))
				z := obj.Status.Zones[0]
				Expect(z.Memory).To(BeNil())
				Expect(z.CPU.Default.Equal(resource.MustParse("2"))).To(BeTrue())
				Expect(z.CPUAdvanced.IOMMUEnabled.Default).To(HaveValue(BeFalse()))
				Expect(z.Conditions).To(HaveLen(1))
				Expect(z.Resources.Requests.CPUFrequency.Max).To(HaveValue(Equal(vmopv1.CPUFrequency("2.4GHz"))))
				Expect(z.ReservedProfileName.Allowed).To(HaveValue(ConsistOf("gold", "silver")))
				Expect(z.Hardware.VGPUs.Default).To(HaveLen(1))
				Expect(z.Hardware.DynamicDirectPathIODevices.Default[0].CustomLabel).To(Equal("gpu-0"))
				Expect(z.Network.Interfaces.Count.Max).To(HaveValue(Equal(int32(2))))
				Expect(z.Advanced.PreferHTEnabled.Default).To(HaveValue(BeTrue()))
			})

			It("Should reject a default outside the bounds", func() {
				zone.CPU.Default = ptr.To(resource.MustParse("8"))
				Expect(updateStatus()).To(MatchError(ContainSubstring("default must not exceed max")))
			})

			It("Should reject a default that is not allowed", func() {
				zone.ReservedProfileName.Default = ptr.To("bronze")
				Expect(updateStatus()).To(MatchError(ContainSubstring("default must be allowed")))
			})
		})
	})
}
