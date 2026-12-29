// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass_test

import (
	"slices"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrlutil "sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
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
	Describe(
		"Reconcile inventory",
		Label(
			testlabels.Controller,
			testlabels.EnvTest,
			testlabels.API,
		),
		inventoryIntgTests,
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
				CPU:    &vmopv1.IntRange{Default: ptr.To[int32](4)},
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

		Context("zone status", func() {
			var (
				zone        *topologyv1.AvailabilityZone
				ct          *vimv1.ConfigTarget
				systemClass *vmopv1.VirtualMachineClass
			)

			setMaxCPUs := func(n int32) {
				GinkgoHelper()
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(ct), ct)).To(Succeed())
				ct.Status.MaxCPUsPerVM = n
				ct.Status.Conditions = []metav1.Condition{{
					Type:               vimv1.ReadyConditionType,
					Status:             metav1.ConditionTrue,
					Reason:             "Ready",
					LastTransitionTime: metav1.Now(),
				}}
				Expect(ctx.Client.Status().Update(ctx, ct)).To(Succeed())
			}

			getInventory := func(g Gomega) *vmopv1.VirtualMachineClassInventory {
				var inv vmopv1.VirtualMachineClassInventory
				g.Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(systemClass), &inv)).To(Succeed())
				return &inv
			}

			// The suite creates another availability zone, so find the zone by
			// name.
			getZone := func(g Gomega) vmopv1.VirtualMachineClassZoneStatus {
				zones := getInventory(g).Status.Zones
				i := slices.IndexFunc(zones, func(z vmopv1.VirtualMachineClassZoneStatus) bool {
					return z.Name == zone.Name
				})
				g.Expect(i).To(BeNumerically(">=", 0))
				return zones[i]
			}

			maxCPUs := func(g Gomega) string {
				z := getZone(g)
				g.Expect(z.CPU).ToNot(BeNil())
				g.Expect(z.CPU.Max).ToNot(BeNil())
				return z.CPU.Max.String()
			}

			BeforeEach(func() {
				zone = newAvailabilityZone("zone-a", "domain-c1")
				ct = &vimv1.ConfigTarget{
					ObjectMeta: metav1.ObjectMeta{Name: "domain-c1"},
					Spec:       vimv1.ConfigTargetSpec{ID: vimv1.ManagedObjectID{ID: "domain-c1"}},
				}
				Expect(ctx.Client.Create(ctx, zone)).To(Succeed())
				Expect(ctx.Client.Create(ctx, ct)).To(Succeed())

				systemClass = &vmopv1.VirtualMachineClass{
					ObjectMeta: metav1.ObjectMeta{
						Name:      vmClass.Name,
						Namespace: createSystemNamespace(ctx, ctx.Client),
					},
					Spec: *vmClass.Spec.DeepCopy(),
				}
				Expect(ctx.Client.Create(ctx, systemClass)).To(Succeed())
			})

			AfterEach(func() {
				Expect(ctx.Client.Delete(ctx, systemClass)).To(Succeed())
				// envtest has no garbage collector.
				Expect(client.IgnoreNotFound(ctx.Client.Delete(ctx, &vmopv1.VirtualMachineClassInventory{
					ObjectMeta: metav1.ObjectMeta{Name: systemClass.Name, Namespace: systemClass.Namespace},
				}))).To(Succeed())
				Expect(ctx.Client.Delete(ctx, zone)).To(Succeed())
				Expect(ctx.Client.Delete(ctx, ct)).To(Succeed())
			})

			It("follows the options of the zone's hardware version", func() {
				// The class does not list hardware.version, so a VM gets the
				// zone's default version.
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(ct), ct)).To(Succeed())
				ct.Status.MaxHardwareVersion = 22
				ct.Status.DefaultHardwareVersion = 21
				Expect(ctx.Client.Status().Update(ctx, ct)).To(Succeed())
				setMaxCPUs(64)
				Eventually(maxCPUs).Should(Equal("64"))

				By("narrowing the max once the options object of the version exists")
				co := &vimv1.VirtualMachineConfigOptions{
					ObjectMeta: metav1.ObjectMeta{Name: "vmx-21"},
					Spec:       vimv1.VirtualMachineConfigOptionsSpec{HardwareVersion: "vmx-21"},
				}
				Expect(ctrlutil.SetOwnerReference(ct, co, ctx.Client.Scheme())).To(Succeed())
				Expect(ctx.Client.Create(ctx, co)).To(Succeed())
				DeferCleanup(func() {
					Expect(ctx.Client.Delete(ctx, co)).To(Succeed())
				})
				co.Status.HardwareOptions = &vimv1.VirtualHardwareOption{
					HardwareVersion: "vmx-21",
					NumCPU:          []int32{1, 16},
				}
				Expect(ctx.Client.Status().Update(ctx, co)).To(Succeed())
				Eventually(maxCPUs).Should(Equal("16"))
			})

			It("follows the ConfigTarget of the zone", func() {
				By("reporting the zone as not ready until the ConfigTarget is ready")
				Eventually(func(g Gomega) {
					inv := getInventory(g)
					g.Expect(inv.Status.ObservedGeneration).To(Equal(inv.Generation))
					conds := pkgcond.Conditions(getZone(g).Conditions)
					g.Expect(conds.GetReason(vmopv1.VirtualMachineClassConditionReady)).To(
						Equal(vmopv1.VirtualMachineClassReasonResourcesNotAvailable))
					g.Expect(conds.Has(vmopv1.VirtualMachineClassConditionCompatible)).To(BeFalse())
				}).Should(Succeed())

				By("reporting the hardware limit once the ConfigTarget is ready")
				setMaxCPUs(64)
				Eventually(maxCPUs).Should(Equal("64"))

				By("reporting Narrowed when the hardware is below the class max")
				Eventually(func(g Gomega) {
					g.Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(systemClass), systemClass)).To(Succeed())
					systemClass.Spec.CPU.Min = ptr.To(resource.MustParse("1"))
					systemClass.Spec.CPU.Max = ptr.To(resource.MustParse("48"))
					g.Expect(ctx.Client.Update(ctx, systemClass)).To(Succeed())
				}).Should(Succeed())
				setMaxCPUs(32)
				Eventually(func(g Gomega) {
					g.Expect(maxCPUs(g)).To(Equal("32"))
					conds := pkgcond.Conditions(getZone(g).Conditions)
					g.Expect(conds.GetReason(vmopv1.VirtualMachineClassConditionCompatible)).To(
						Equal(vmopv1.VirtualMachineClassReasonNarrowed))
				}).Should(Succeed())
			})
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
				// The controller writes the status, so read the class again
				// until the update does not conflict.
				Eventually(func(g Gomega) {
					g.Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vmClass), vmClass)).To(Succeed())
					vmClass.Spec.CPU.Default = ptr.To[int32](3)
					setConfigSpec(vmClass)
					g.Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())
				}).Should(Succeed())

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
				Eventually(func(g Gomega) {
					g.Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vmClass), vmClass)).To(Succeed())
					vmClass.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
						PreferHTEnabled: &vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(true)},
					}
					g.Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())
				}).Should(Succeed())

				Eventually(func(g Gomega) {
					g.Expect(owned(g)).To(Equal(2))
				}).Should(Succeed())
			})
		})
	})

	When("the status of an inventory is written", func() {
		var (
			inv  *vmopv1.VirtualMachineClassInventory
			zone vmopv1.VirtualMachineClassZoneStatus
		)

		BeforeEach(func() {
			// The name is not the name of the namespace or a class, so the
			// controllers do not write this inventory.
			inv = &vmopv1.VirtualMachineClassInventory{
				ObjectMeta: metav1.ObjectMeta{Name: "by-hand", Namespace: ctx.Namespace},
			}
			Expect(ctx.Client.Create(ctx, inv)).To(Succeed())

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
				Hardware: &vmopv1.VirtualMachineClassZoneHardware{
					VGPUs: &vmopv1.VGPUDeviceResolvedListPolicy{
						Count:   &vmopv1.CountRange{Min: ptr.To[int32](0), Max: ptr.To[int32](4)},
						Default: []vmopv1.VGPUDevice{{Name: "gpu-0", ProfileName: "profile-a"}},
						Allowed: &[]vmopv1.VGPUDeviceResolvedAllowed{{
							ProfileNames: []string{"profile-a", "profile-b"},
							Count:        &vmopv1.CountRange{Max: ptr.To[int32](1)},
						}},
					},
					DynamicDirectPathIODevices: &vmopv1.DynamicDirectPathIODeviceResolvedListPolicy{
						Default: []vmopv1.DynamicDirectPathIODevice{
							{Name: "dev-0", VendorID: 4318, DeviceID: 8000, CustomLabel: "gpu-0"},
						},
						Allowed: &[]vmopv1.DynamicDirectPathIODeviceResolvedAllowed{{
							Devices: []vmopv1.DynamicDirectPathIODeviceMatcher{{VendorID: ptr.To[int64](4318), DeviceID: ptr.To[int64](8000)}},
						}},
					},
				},
				Network: &vmopv1.VirtualMachineClassNetwork{
					Interfaces: &vmopv1.NetworkInterfaceListPolicy{
						Count: &vmopv1.CountRange{Min: ptr.To[int32](1), Max: ptr.To[int32](2)},
					},
				},
				Advanced: &vmopv1.VirtualMachineClassZoneAdvancedPolicy{
					PreferHTEnabled:               &vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(true)},
					ChangeBlockTracking:           &vmopv1.ChangeBlockTrackingPolicy{Default: ptr.To(true)},
					BootDiskCapacity:              &vmopv1.BootDiskCapacityPolicy{Default: ptr.To(resource.MustParse("20Gi"))},
					DefaultVolumeProvisioningMode: &vmopv1.VolumeProvisioningModePolicy{},
				},
				BootOptions: &vmopv1.VirtualMachineClassBootOptionsPolicy{
					BootRetry:      &vmopv1.BootRetryPolicy{Default: vmopv1.VirtualMachineBootOptionsBootRetryEnabled},
					BootRetryDelay: &vmopv1.BootRetryDelayPolicy{Default: &metav1.Duration{Duration: 10 * time.Second}},
				},
			}
		})

		updateStatus := func() error {
			inv.Status.Zones = []vmopv1.VirtualMachineClassZoneStatus{zone}
			return ctx.Client.Status().Update(ctx, inv)
		}

		It("Should persist the zones", func() {
			Expect(updateStatus()).To(Succeed())

			obj := &vmopv1.VirtualMachineClassInventory{}
			Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(inv), obj)).To(Succeed())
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
			Expect(z.Advanced.ChangeBlockTracking.Default).To(HaveValue(BeTrue()))
			Expect(z.Advanced.BootDiskCapacity.Default.Equal(resource.MustParse("20Gi"))).To(BeTrue())
			Expect(z.Advanced.DefaultVolumeProvisioningMode).ToNot(BeNil())
			Expect(z.BootOptions.BootRetryDelay.Default.Duration).To(Equal(10 * time.Second))
		})

		It("Should accept bounds and allowed values with no default", func() {
			zone.CPU.Default = nil
			zone.CPUAdvanced.LatencySensitivity.Default = nil
			zone.CPUAdvanced.Topology.CoresPerSocket.Default = nil
			zone.CPUAdvanced.Topology.VNUMANodeCount = vmopv1.FixedClassInt(2)
			zone.Resources.Requests.CPUFrequency.Default = nil
			zone.ReservedProfileName.Default = nil
			Expect(updateStatus()).To(Succeed())
		})

		It("Should reject a default outside the bounds", func() {
			zone.CPU.Default = ptr.To(resource.MustParse("8"))
			Expect(updateStatus()).To(MatchError(ContainSubstring("default must not exceed max")))
		})

		It("Should reject a default that is not allowed", func() {
			zone.ReservedProfileName.Default = ptr.To("bronze")
			Expect(updateStatus()).To(MatchError(ContainSubstring("default must be allowed")))
		})

		It("Should reject an allowed value that is listed twice", func() {
			zone.ReservedProfileName.Allowed = &[]string{"gold", "silver", "gold"}
			Expect(updateStatus()).To(MatchError(ContainSubstring("Duplicate value")))
		})
	})
}
