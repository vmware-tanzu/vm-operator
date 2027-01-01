// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass_test

import (
	"context"
	"errors"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/event"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"

	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachineclass"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	pkgvmclass "github.com/vmware-tanzu/vm-operator/pkg/vmclass"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func unitTests() {
	Describe(
		"Reconcile",
		Label(
			testlabels.Controller,
		),
		unitTestsReconcile,
	)
	Describe(
		"zone backfill",
		Label(
			testlabels.Controller,
		),
		unitTestsZoneBackfill,
	)
	Describe(
		"Reconcile inventory",
		Label(
			testlabels.Controller,
		),
		inventoryUnitTests,
	)
}

// failInventoryCreate fails each create of an inventory.
func failInventoryCreate(err error) interceptor.Funcs {
	return interceptor.Funcs{
		Create: func(
			ctx context.Context,
			c client.WithWatch,
			obj client.Object,
			opts ...client.CreateOption) error {

			if _, ok := obj.(*vmopv1.VirtualMachineClassInventory); ok {
				return err
			}
			return c.Create(ctx, obj, opts...)
		},
	}
}

func unitTestsReconcile() {
	var (
		initObjects []client.Object
		ctx         *builder.UnitTestContextForController

		reconciler *virtualmachineclass.Reconciler
		vmClass    *vmopv1.VirtualMachineClass
		vmClassCtx *pkgctx.VirtualMachineClassContext
	)

	BeforeEach(func() {
		vmClass = &vmopv1.VirtualMachineClass{
			ObjectMeta: metav1.ObjectMeta{
				Name:        "dummy-vmclass",
				Namespace:   "dummy-ns",
				Labels:      make(map[string]string),
				Annotations: make(map[string]string),
			},
			Spec: vmopv1.VirtualMachineClassSpec{
				ReservedProfileName: vmopv1.FixedClassProfile("dummy-profile"),
			},
		}
		setConfigSpec(vmClass)

		vmClassCtx = &pkgctx.VirtualMachineClassContext{
			Context: pkgcfg.NewContextWithDefaultConfig(),
			Logger:  suite.GetLogger().WithValues("vmClassName", vmClass.Name),
			VMClass: vmClass,
		}
	})

	JustBeforeEach(func() {
		ctx = suite.NewUnitTestContextForController(initObjects...)
		reconciler = virtualmachineclass.NewReconciler(
			ctx,
			ctx.Client,
			ctx.Logger,
			ctx.Recorder,
		)
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
		initObjects = nil
		vmClassCtx = nil
		reconciler = nil
	})

	Context("ReconcileNormal", func() {
		BeforeEach(func() {
			initObjects = append(initObjects, vmClass)
		})

		Context("zone status", func() {
			var (
				inventories *virtualmachineclass.InventoryReconciler
				enabled     bool
			)

			setConfig := func(ctx context.Context) {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMServiceClasslessVM = enabled
					config.PodNamespace = systemNamespace()
				})
			}
			reconcileClass := func(class *vmopv1.VirtualMachineClass) {
				GinkgoHelper()
				Expect(reconciler.ReconcileNormal(&pkgctx.VirtualMachineClassContext{
					Context: vmClassCtx.Context,
					Logger:  vmClassCtx.Logger,
					VMClass: class,
				})).To(Succeed())
			}
			list := func(opts ...client.ListOption) []vmopv1.VirtualMachineClassInventory {
				GinkgoHelper()
				var l vmopv1.VirtualMachineClassInventoryList
				Expect(ctx.Client.List(ctx, &l, opts...)).To(Succeed())
				return l.Items
			}
			// settle runs the two reconcilers in the order the watches cause.
			settle := func(class *vmopv1.VirtualMachineClass) {
				GinkgoHelper()
				reconcileClass(class)
				for _, inv := range list() {
					_, err := inventories.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&inv)})
					Expect(err).ToNot(HaveOccurred())
				}
				reconcileClass(class)
			}
			inventory := func(zone string) *vmopv1.VirtualMachineClassInventory {
				GinkgoHelper()
				inv := &vmopv1.VirtualMachineClassInventory{}
				Expect(ctx.Client.Get(ctx, client.ObjectKey{
					Namespace: vmClass.Namespace,
					Name:      pkgvmclass.StoredInventoryName(vmClass.Name, zone),
				}, inv)).To(Succeed())
				return inv
			}
			classCond := func(t string) *metav1.Condition {
				return pkgcond.Conditions(vmClass.Status.Conditions).Get(t)
			}

			BeforeEach(func() {
				enabled = true
				vmClass.Namespace = systemNamespace()
				vmClass.UID = "class-uid"
				vmClass.Generation = 2
				vmClass.Spec.CPU = &vmopv1.IntRange{Default: ptr.To[int32](2)}
				initObjects = append(initObjects,
					newAvailabilityZone("zone-b", "domain-c2"),
					newAvailabilityZone("zone-a", "domain-c1"),
					newConfigTarget("domain-c1", 64),
				)
			})

			JustBeforeEach(func() {
				setConfig(vmClassCtx)
				setConfig(ctx)
				inventories = virtualmachineclass.NewInventoryReconciler(ctx, ctx.Client, ctx.Logger)
			})

			When("the feature is disabled", func() {
				BeforeEach(func() {
					enabled = false
				})
				It("writes no status and no inventory", func() {
					reconcileClass(vmClass)
					Expect(vmClass.Status).To(BeZero())
					Expect(list()).To(BeEmpty())
				})
			})

			It("creates one inventory for each zone, and waits for the results", func() {
				reconcileClass(vmClass)
				Expect(list()).To(HaveLen(2))
				for _, zone := range []string{"zone-a", "zone-b"} {
					inv := inventory(zone)
					Expect(inv.Spec).To(Equal(vmopv1.VirtualMachineClassInventorySpec{
						Source:     vmopv1.VirtualMachineClassInventorySourceHardware,
						Zone:       zone,
						ClassNames: []string{vmClass.Name},
					}))
					Expect(metav1.IsControlledBy(inv, vmClass)).To(BeTrue())
					Expect(inv.Status).To(BeZero())
				}
				ready := classCond(vmopv1.VirtualMachineClassConditionReady)
				Expect(ready.Status).To(Equal(metav1.ConditionUnknown))
				Expect(ready.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNotEvaluated))
				Expect(ready.Message).To(Equal("waiting for the result in zones: zone-a, zone-b"))
				Expect(classCond(vmopv1.VirtualMachineClassConditionCompatible)).To(BeNil())
			})

			It("sets the conditions of the class from the result in each zone", func() {
				settle(vmClass)
				Expect(vmClass.Status.ObservedGeneration).To(Equal(int64(2)))
				Expect(classCond(vmopv1.VirtualMachineClassConditionCompatible).Status).To(Equal(metav1.ConditionTrue))
				// zone-b has no ConfigTarget.
				ready := classCond(vmopv1.VirtualMachineClassConditionReady)
				Expect(ready.Status).To(Equal(metav1.ConditionUnknown))
				Expect(ready.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNotEvaluated))
				Expect(ready.Message).To(Equal("waiting for the result in zones: zone-b"))

				By("reporting Ready when every zone is ready")
				Expect(ctx.Client.Create(ctx, newConfigTarget("domain-c2", 32))).To(Succeed())
				settle(vmClass)
				Expect(classCond(vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionTrue))

				By("writing nothing when nothing changed")
				status, before := vmClass.Status.DeepCopy(), list()
				settle(vmClass)
				Expect(vmClass.Status).To(Equal(*status))
				Expect(list()).To(Equal(before))
			})

			It("names the zone that narrows the class", func() {
				vmClass.Spec.CPU = cpuRange(1, 2, 128)
				Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())
				settle(vmClass)
				c := classCond(vmopv1.VirtualMachineClassConditionCompatible)
				Expect(c.Status).To(Equal(metav1.ConditionFalse))
				Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonExceedsLimits))
				Expect(c.Message).To(HavePrefix("zone-a: "))
			})

			It("keeps its status while a result is of an older spec", func() {
				settle(vmClass)
				status := vmClass.Status.DeepCopy()

				vmClass.Generation = 3
				vmClass.Spec.CPU = cpuRange(1, 2, 128)
				// Update a copy, because the update returns the stored status.
				Expect(ctx.Client.Update(ctx, vmClass.DeepCopy())).To(Succeed())
				reconcileClass(vmClass)
				Expect(vmClass.Status).To(Equal(*status))

				settle(vmClass)
				Expect(vmClass.Status.ObservedGeneration).To(Equal(int64(3)))
				Expect(classCond(vmopv1.VirtualMachineClassConditionCompatible).Reason).To(
					Equal(vmopv1.VirtualMachineClassReasonExceedsLimits))
			})

			It("deletes the inventory of a zone that is gone, and no other", func() {
				other := vmClass.DeepCopy()
				other.Name, other.UID, other.ResourceVersion = "other", "other-uid", ""
				Expect(ctx.Client.Create(ctx, other)).To(Succeed())
				settle(other)
				settle(vmClass)
				Expect(list()).To(HaveLen(4))

				Expect(ctx.Client.Delete(ctx, newAvailabilityZone("zone-b"))).To(Succeed())
				settle(vmClass)
				Expect(list()).To(HaveLen(3))
				inventory("zone-a")
				Expect(classCond(vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionTrue))
			})

			It("has an inventory only for the zones that the class lists", func() {
				settle(vmClass)
				Expect(list()).To(HaveLen(2))

				vmClass.Spec.Zones = &[]string{"zone-a"}
				settle(vmClass)
				Expect(list()).To(HaveLen(1))
				inventory("zone-a")
				// zone-b is not ready, but the class does not have it.
				Expect(classCond(vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionTrue))

				By("naming a zone that does not exist")
				vmClass.Spec.Zones = &[]string{"zone-a", "zone-x"}
				settle(vmClass)
				Expect(list()).To(HaveLen(1))
				ready := classCond(vmopv1.VirtualMachineClassConditionReady)
				Expect(ready.Reason).To(Equal(vmopv1.VirtualMachineClassReasonZonesNotReady))
				Expect(ready.Message).To(Equal("the class is not available in zones: zone-x"))

				By("having none for an empty list")
				vmClass.Spec.Zones = &[]string{}
				settle(vmClass)
				Expect(list()).To(BeEmpty())
				ready = classCond(vmopv1.VirtualMachineClassConditionReady)
				Expect(ready.Reason).To(Equal(vmopv1.VirtualMachineClassReasonZonesNotReady))
				Expect(ready.Message).To(Equal("there are no zones"))
			})

			It("creates a deleted inventory again", func() {
				settle(vmClass)
				Expect(ctx.Client.Delete(ctx, inventory("zone-a"))).To(Succeed())
				settle(vmClass)
				Expect(inventory("zone-a").Status.CPU.Max).To(HaveValue(Equal(int32(64))))
			})

			It("repairs an inventory that was edited or is left from a deleted class", func() {
				settle(vmClass)
				inv := inventory("zone-a")
				inv.OwnerReferences[0].UID = "deleted-uid"
				inv.Spec.Source = vmopv1.VirtualMachineClassInventorySourceInventory
				Expect(ctx.Client.Update(ctx, inv)).To(Succeed())

				settle(vmClass)
				inv = inventory("zone-a")
				Expect(inv.Spec.Source).To(Equal(vmopv1.VirtualMachineClassInventorySourceHardware))
				Expect(inv.OwnerReferences).To(HaveLen(1))
				Expect(metav1.IsControlledBy(inv, vmClass)).To(BeTrue())
			})

			DescribeTable("replaces an inventory that is left from a deleted class of the same name",
				func(leave func(*vmopv1.VirtualMachineClassInventory)) {
					settle(vmClass)
					Expect(classCond(vmopv1.VirtualMachineClassConditionCompatible)).ToNot(BeNil())
					inv := inventory("zone-a")
					Expect(inv.Status.ClassGeneration).To(Equal(vmClass.Generation))
					leave(inv)
					Expect(ctx.Client.Update(ctx, inv)).To(Succeed())

					// Only the class is reconciled, so the inventory has no new result.
					reconcileClass(vmClass)
					inv = inventory("zone-a")
					Expect(metav1.IsControlledBy(inv, vmClass)).To(BeTrue())
					Expect(inv.Status).To(BeZero())
					ready := classCond(vmopv1.VirtualMachineClassConditionReady)
					Expect(ready.Status).To(Equal(metav1.ConditionUnknown))
					Expect(ready.Message).To(ContainSubstring("zone-a"))

					settle(vmClass)
					Expect(inventory("zone-a").Status.CPU).ToNot(BeNil())
				},
				Entry("with the old class as its owner", func(inv *vmopv1.VirtualMachineClassInventory) {
					inv.OwnerReferences[0].UID = "deleted-uid"
				}),
				Entry("with no owner, after a delete that orphans it", func(inv *vmopv1.VirtualMachineClassInventory) {
					inv.OwnerReferences = nil
				}),
			)

			DescribeTable("a failed write of an inventory",
				func(writeErr error, changed bool) {
					Expect(ctx.Client.Create(ctx, newConfigTarget("domain-c2", 32))).To(Succeed())
					settle(vmClass)
					Expect(classCond(vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionTrue))
					before := vmClass.Status.DeepCopy()
					Expect(ctx.Client.Delete(ctx, inventory("zone-a"))).To(Succeed())

					c, ok := ctx.Client.(client.WithWatch)
					Expect(ok).To(BeTrue())
					failing := virtualmachineclass.NewReconciler(
						ctx, interceptor.NewClient(c, failInventoryCreate(writeErr)), ctx.Logger, ctx.Recorder)
					Expect(failing.ReconcileNormal(vmClassCtx)).To(MatchError(ContainSubstring(writeErr.Error())))
					if changed {
						Expect(classCond(vmopv1.VirtualMachineClassConditionReady).Reason).To(
							Equal(vmopv1.VirtualMachineClassReasonEvaluationFailed))
					} else {
						Expect(vmClass.Status).To(Equal(*before))
					}

					By("recovering on the retry")
					settle(vmClass)
					Expect(classCond(vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionTrue))
				},
				Entry("does not change the class on a conflict",
					apierrors.NewConflict(schema.GroupResource{Resource: "inventories"}, "x", errors.New("stale")), false),
				Entry("does not change the class when the inventory exists already",
					apierrors.NewAlreadyExists(schema.GroupResource{Resource: "inventories"}, "x"), false),
				Entry("marks the class not ready on another error",
					errors.New("boom"), true),
			)

			Context("a class in another namespace", func() {
				const ns = "user-ns"

				var classCopy *vmopv1.VirtualMachineClass

				BeforeEach(func() {
					vmClass.Spec.CPU = cpuRange(1, 2, 128)
					classCopy = vmClass.DeepCopy()
					classCopy.Namespace, classCopy.UID, classCopy.Generation = ns, "copy-uid", 7
					// A copy has its own name, and the id of the system class.
					classCopy.Name, classCopy.Spec.ExternalID = "copy", vmClass.Name
					zone := newNamespaceZone(ns, "zone-a")
					zone.UID = "zone-uid"
					// zone-b is not in the namespace, so it must not be seen.
					initObjects = append(initObjects, classCopy, zone)
				})

				It("creates one inventory for each zone of the namespace", func() {
					reconcileClass(classCopy)
					inv := list(client.InNamespace(ns))
					Expect(inv).To(HaveLen(1))
					Expect(inv[0].Name).To(Equal("zone-a"))
					Expect(inv[0].Spec).To(Equal(vmopv1.VirtualMachineClassInventorySpec{
						Source: vmopv1.VirtualMachineClassInventorySourceInventory,
						Zone:   "zone-a",
					}))
					// A class can leave the namespace, and the inventory stays.
					Expect(inv[0].OwnerReferences).To(HaveLen(1))
					Expect(inv[0].OwnerReferences[0].Kind).To(Equal("Zone"))
					Expect(inv[0].OwnerReferences[0].UID).To(BeEquivalentTo("zone-uid"))
				})

				It("has the conditions of the system class for the zones of its namespace", func() {
					settle(vmClass)
					// There is no hardware data for zone-b.
					Expect(classCond(vmopv1.VirtualMachineClassConditionReady).Status).To(Equal(metav1.ConditionUnknown))
					reconcileClass(classCopy)

					Expect(classCopy.Status.ObservedGeneration).To(Equal(int64(7)))
					conds := pkgcond.Conditions(classCopy.Status.Conditions)
					Expect(conds.IsTrue(vmopv1.VirtualMachineClassConditionReady)).To(BeTrue())
					Expect(conds.GetReason(vmopv1.VirtualMachineClassConditionCompatible)).To(
						Equal(vmopv1.VirtualMachineClassReasonExceedsLimits))
				})

				It("deletes the inventory of a zone that leaves the namespace", func() {
					Expect(ctx.Client.Create(ctx, newNamespaceZone(ns, "zone-b"))).To(Succeed())
					reconcileClass(classCopy)
					Expect(list(client.InNamespace(ns))).To(HaveLen(2))
					Expect(ctx.Client.Delete(ctx, newNamespaceZone(ns, "zone-b"))).To(Succeed())
					reconcileClass(classCopy)
					Expect(list(client.InNamespace(ns))).To(HaveLen(1))
				})

				It("keeps the inventories of the namespace, whatever zones a class lists", func() {
					Expect(ctx.Client.Create(ctx, newNamespaceZone(ns, "zone-b"))).To(Succeed())
					for _, zones := range []*[]string{{"zone-a"}, {}, nil} {
						classCopy.Spec.Zones = zones
						reconcileClass(classCopy)
						Expect(list(client.InNamespace(ns))).To(HaveLen(2))
					}
				})

				DescribeTable("only looks at the zones that the class lists",
					func(systemZones, copyZones *[]string, message string) {
						Expect(ctx.Client.Create(ctx, newNamespaceZone(ns, "zone-b"))).To(Succeed())
						Expect(ctx.Client.Create(ctx, newConfigTarget("domain-c2", 32))).To(Succeed())
						vmClass.Spec.Zones = systemZones
						Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())
						settle(vmClass)
						classCopy.Spec.Zones = copyZones
						reconcileClass(classCopy)

						c := pkgcond.Conditions(classCopy.Status.Conditions).Get(vmopv1.VirtualMachineClassConditionReady)
						Expect(c).ToNot(BeNil())
						Expect(c.Message).To(Equal(message))
						if message == "" {
							Expect(c.Status).To(Equal(metav1.ConditionTrue))
						} else {
							Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonZonesNotReady))
						}
					},
					Entry("every zone when unset", nil, nil, ""),
					Entry("a zone that both have", &[]string{"zone-a"}, &[]string{"zone-a"}, ""),
					Entry("a zone that the namespace does not have", nil, &[]string{"zone-a", "zone-c"},
						"the class is not available in zones: zone-c"),
					Entry("only a zone that the namespace does not have", nil, &[]string{"zone-c"},
						"the class is not available in zones: zone-c"),
					Entry("a zone that the system class does not have", &[]string{"zone-a"}, &[]string{"zone-a", "zone-b"},
						"the class is not available in zones: zone-b"),
					Entry("every zone of the namespace when only the system class lists zones", &[]string{"zone-a"}, nil,
						"the class is not available in zones: zone-b"),
				)

				It("is unknown while the system class has no result, and not ready when it is gone", func() {
					expectReady := func(status metav1.ConditionStatus, reason string) {
						GinkgoHelper()
						conds := pkgcond.Conditions(classCopy.Status.Conditions)
						c := conds.Get(vmopv1.VirtualMachineClassConditionReady)
						Expect(c).ToNot(BeNil())
						Expect(c.Status).To(Equal(status))
						Expect(c.Reason).To(Equal(reason))
						Expect(conds.Has(vmopv1.VirtualMachineClassConditionCompatible)).To(BeFalse())
					}
					reconcileClass(classCopy)
					expectReady(metav1.ConditionUnknown, vmopv1.VirtualMachineClassReasonNotEvaluated)

					settle(vmClass)
					reconcileClass(classCopy)
					Expect(pkgcond.Conditions(classCopy.Status.Conditions).
						IsTrue(vmopv1.VirtualMachineClassConditionReady)).To(BeTrue())

					Expect(ctx.Client.Delete(ctx, vmClass)).To(Succeed())
					reconcileClass(classCopy)
					expectReady(metav1.ConditionFalse, vmopv1.VirtualMachineClassReasonNotEvaluated)
				})
			})
		})

		Context("when ImmutableClasses feature is disabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(vmClassCtx, func(config *pkgcfg.Config) {
					config.Features.ImmutableClasses = false
				})
			})

			It("should succeed without creating VirtualMachineClassInstances", func() {
				Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

				// Verify no VirtualMachineClassInstances were created
				list := &vmopv1.VirtualMachineClassInstanceList{}
				Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())
				Expect(list.Items).To(BeEmpty())
			})
		})

		Context("when ImmutableClasses feature is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(vmClassCtx, func(config *pkgcfg.Config) {
					config.Features.ImmutableClasses = true
				})
			})

			It("should succeed and call reconcileInstance", func() {
				Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

				// Verify a VirtualMachineClassInstance was created
				list := &vmopv1.VirtualMachineClassInstanceList{}
				Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())
				Expect(list.Items).To(HaveLen(1))

				instance := list.Items[0]
				// Verify annotation and label on the object
				Expect(instance.Annotations).To(HaveKey(pkgconst.VirtualMachineClassHashAnnotationKey))
				Expect(instance.Labels).To(HaveKey(vmopv1.VMClassInstanceActiveLabelKey))
			})

			Context("legacy CPU annotation", func() {
				listInstances := func() []vmopv1.VirtualMachineClassInstance {
					list := &vmopv1.VirtualMachineClassInstanceList{}
					ExpectWithOffset(1, ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())
					return list.Items
				}

				It("copies the annotation onto the instance", func() {
					const val = `{"requests":{"cores":"2","mhz":2000}}`
					vmClassCtx.VMClass.Annotations = map[string]string{
						vmopv1.ClassLegacyCPUAnnotationKey: val,
					}
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					items := listInstances()
					Expect(items).To(HaveLen(1))
					Expect(items[0].Annotations).To(HaveKeyWithValue(
						vmopv1.ClassLegacyCPUAnnotationKey, val))
				})

				It("does not set the annotation when the class has none", func() {
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					items := listInstances()
					Expect(items).To(HaveLen(1))
					Expect(items[0].Annotations).ToNot(HaveKey(
						vmopv1.ClassLegacyCPUAnnotationKey))
				})
			})

			Context("class hash and promoted CPU and memory presets", func() {
				hashOf := func(class *vmopv1.VirtualMachineClass) string {
					GinkgoHelper()
					class.Namespace = vmClass.Namespace
					vmClassCtx.VMClass = class
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					list := &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(class.Namespace))).To(Succeed())
					for _, instance := range list.Items {
						if _, ok := instance.Labels[vmopv1.VMClassInstanceActiveLabelKey]; !ok {
							continue
						}
						for _, owner := range instance.OwnerReferences {
							if owner.Name == class.Name {
								return instance.Annotations[pkgconst.VirtualMachineClassHashAnnotationKey]
							}
						}
					}
					Fail("no active instance for " + class.Name)
					return ""
				}

				// legacyClass builds the class the way an older API stores it,
				// then converts it to the hub, which promotes the presets.
				legacyClass := func(name, configSpec string) *vmopv1.VirtualMachineClass {
					GinkgoHelper()
					old := &vmopv1a5.VirtualMachineClass{
						ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: vmClass.Namespace},
						Spec: vmopv1a5.VirtualMachineClassSpec{
							Hardware:   vmopv1a5.VirtualMachineClassHardware{Cpus: 2, Memory: resource.MustParse("2Gi")},
							ConfigSpec: []byte(configSpec),
						},
					}
					hub := &vmopv1.VirtualMachineClass{}
					Expect(old.ConvertTo(hub)).To(Succeed())
					return hub
				}

				const withPresets = `{"_typeName":"VirtualMachineConfigSpec","cpuHotAddEnabled":true,"numCoresPerSocket":2}`

				It("keeps the hash of a class without typed presets", func() {
					plain := vmClass.DeepCopy()
					plain.Name = "plain"
					legacy := legacyClass("legacy", `{"_typeName":"VirtualMachineConfigSpec","numCPUs":2}`)
					Expect(legacy.Spec.CPUAdvanced).To(BeNil())
					Expect(legacy.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":2}`))
					plain.Spec.ConfigSpec = legacy.Spec.ConfigSpec
					plain.Spec.ReservedProfileName = nil
					legacy.Spec.ReservedProfileName = nil
					Expect(hashOf(plain)).To(Equal(hashOf(legacy)))
				})

				It("keeps the hash when conversion promotes presets out of the configSpec", func() {
					promoted := legacyClass("promoted", withPresets)
					Expect(promoted.Spec.CPUAdvanced).NotTo(BeNil())
					Expect(promoted.Spec.ConfigSpec).NotTo(ContainSubstring("cpuHotAddEnabled"))

					raw := legacyClass("raw", withPresets)
					raw.Spec.CPUAdvanced = nil
					raw.Spec.ConfigSpec = []byte(withPresets)

					Expect(hashOf(promoted)).To(Equal(hashOf(raw)))
				})

				It("keeps the hash of a class with a raw memory allocation after a v1alpha5 round trip", func() {
					const withMemory = `{"_typeName":"VirtualMachineConfigSpec","memoryAllocation":{"limit":2048,"reservation":1024}}`
					converted := legacyClass("memory", withMemory)
					Expect(converted.Spec.ConfigSpec).To(MatchJSON(withMemory))
					Expect(converted.Spec.Resources.Requests.Memory).To(BeNil())

					older := &vmopv1a5.VirtualMachineClass{}
					Expect(older.ConvertFrom(converted)).To(Succeed())
					roundTripped := &vmopv1.VirtualMachineClass{}
					Expect(older.ConvertTo(roundTripped)).To(Succeed())
					roundTripped.Name = "memory-round-trip"

					raw := converted.DeepCopy()
					raw.Name = "memory-raw"

					Expect(hashOf(roundTripped)).To(Equal(hashOf(raw)))
				})

				It("changes the hash when an older client edits a promoted key", func() {
					before := hashOf(legacyClass("before", withPresets))
					after := hashOf(legacyClass("after", `{"_typeName":"VirtualMachineConfigSpec","cpuHotAddEnabled":false,"numCoresPerSocket":2}`))
					Expect(after).NotTo(Equal(before))
				})
			})

			Context("when called multiple times", func() {
				It("should be idempotent", func() {
					// First reconcile
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					// Verify a VirtualMachineClassInstance was created
					list := &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())
					Expect(list.Items).To(HaveLen(1))

					// Second reconcile should also succeed
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())
					// No new instances should be created.
					list = &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())
					Expect(list.Items).To(HaveLen(1))
				})
			})

			Context("when VirtualMachineClass config changes", func() {
				It("should succeed with different config", func() {
					// First reconcile with original config
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					// Verify a VirtualMachineClassInstance was created
					list := &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())
					Expect(list.Items).To(HaveLen(1))

					// Verify the instance has the correct annotations and labels
					instance := list.Items[0]
					Expect(instance.Annotations).To(HaveKey(pkgconst.VirtualMachineClassHashAnnotationKey))
					Expect(instance.Labels).To(HaveKey(vmopv1.VMClassInstanceActiveLabelKey))

					// Modify the VM class config
					vmClass.Spec.CPU = vmopv1.FixedClassInt(8)
					setConfigSpec(vmClass)
					Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())

					// Pass in the new class to the context during reconcile
					vmClassCtx.VMClass = vmClass

					// Second reconcile with new config should succeed
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					// Verify that there's only one active instance.
					// Since the inactive instances may still be
					// around if there are VMs referencing it, only
					// validate that there's on active instance.
					list = &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClassCtx.VMClass.Namespace))).To(Succeed())

					active := 0
					for _, instance := range list.Items {
						if _, ok := instance.Labels[vmopv1.VMClassInstanceActiveLabelKey]; ok {
							active++
						}
					}
					Expect(active).To(Equal(1))
				})
			})

			Context("when the hardware version moves from the configSpec to hardware.version", func() {
				It("should keep the same instance", func() {
					vmClass.Spec.Hardware.Version = &vmopv1.IntRange{Default: ptr.To[int32](19)}
					Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())
					vmClassCtx.VMClass = vmClass
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					list := &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClass.Namespace))).To(Succeed())
					Expect(list.Items).To(HaveLen(1))
					hash := list.Items[0].Annotations[pkgconst.VirtualMachineClassHashAnnotationKey]
					Expect(hash).ToNot(BeEmpty())

					// Store the version in the configSpec instead, as a class
					// that was not converted has it.
					vmClass.Spec.Hardware.Version = &vmopv1.IntRange{}
					spec, err := pkgutil.UnmarshalConfigSpecFromJSON(vmClass.Spec.ConfigSpec)
					Expect(err).ToNot(HaveOccurred())
					spec.Version = "vmx-19"
					vmClass.Spec.ConfigSpec, err = pkgutil.MarshalConfigSpecToJSON(spec)
					Expect(err).ToNot(HaveOccurred())
					Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())
					vmClassCtx.VMClass = vmClass
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					list = &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClass.Namespace))).To(Succeed())
					Expect(list.Items).To(HaveLen(1))
					Expect(list.Items[0].Annotations).To(HaveKeyWithValue(
						pkgconst.VirtualMachineClassHashAnnotationKey, hash))
				})
			})

			Context("when only the zones change", func() {
				It("should keep the same instance", func() {
					Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

					list := &vmopv1.VirtualMachineClassInstanceList{}
					Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClass.Namespace))).To(Succeed())
					Expect(list.Items).To(HaveLen(1))
					name := list.Items[0].Name

					for _, zones := range []*[]string{{"zone-a"}, {}, nil} {
						vmClassCtx.VMClass.Spec.Zones = zones
						Expect(reconciler.ReconcileNormal(vmClassCtx)).To(Succeed())

						list = &vmopv1.VirtualMachineClassInstanceList{}
						Expect(ctx.Client.List(ctx, list, client.InNamespace(vmClass.Namespace))).To(Succeed())
						Expect(list.Items).To(HaveLen(1))
						Expect(list.Items[0].Name).To(Equal(name))
						Expect(list.Items[0].Labels).To(HaveKey(vmopv1.VMClassInstanceActiveLabelKey))
					}
				})
			})

			Context("when VirtualMachineClass has invalid config", func() {
				BeforeEach(func() {
					vmClass.Spec.ConfigSpec = nil
				})

				It("should return an error in generating the hash", func() {
					// In unit tests, we primarily test that the method doesn't panic
					// Error handling validation is better tested in integration tests
					Expect(reconciler.ReconcileNormal(vmClassCtx)).NotTo(Succeed())
				})
			})
		})
	})
}

func unitTestsZoneBackfill() {
	const (
		namespace = "dummy-ns"
		name      = "dummy-vmclass"
	)

	var (
		patches    []string
		patchErr   error
		reconciler *virtualmachineclass.Reconciler
		ctx        context.Context
		c          client.Client
		class      *vmopv1.VirtualMachineClass
		initObjs   []client.Object

		// stamps is whether the class mutation webhook that serves a patch
		// stamps the class, which the fake client does not run.
		stamps bool

		// minMHz is the minimum host CPU frequency of the VM provider, which
		// decides if zone data is available without the classless capability.
		minMHz func() uint64
	)

	zoneData := func(generation, observed int64) []client.Object {
		target := &vimv1.ConfigTarget{}
		target.Name = "domain-c1"
		target.Generation = generation
		target.Status.ObservedGeneration = observed
		configOptions := &vimv1.VirtualMachineConfigOptions{}
		configOptions.Name = "vmx-21"
		guestOptions := &vimv1.VirtualMachineGuestOptions{}
		guestOptions.Name = "vmx-21"
		return []client.Object{target, configOptions, guestOptions}
	}

	stamp := func(class *vmopv1.VirtualMachineClass) {
		class.Annotations = map[string]string{
			pkgconst.ClassZoneBackfillVersionAnnotationKey: pkgconst.ClassZoneBackfillVersion,
		}
	}

	reconcile := func() (ctrl.Result, error) {
		return reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: client.ObjectKey{Namespace: namespace, Name: name},
		})
	}

	BeforeEach(func() {
		ctx = pkgcfg.UpdateContext(
			pkgcfg.NewContextWithDefaultConfig(),
			func(config *pkgcfg.Config) {
				config.Features.VMServiceClasslessVM = true
			})
		patches = nil
		patchErr = nil
		stamps = false
		minMHz = nil
		initObjs = zoneData(1, 1)

		class = &vmopv1.VirtualMachineClass{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		}
		setConfigSpec(class)
		vmopv1.SetClassLegacyCPU(&class.ObjectMeta, vmopv1.ClassLegacyCPU{
			Requests: vmopv1.ClassLegacyCPUValue{Cores: "2"},
		})
	})

	JustBeforeEach(func() {
		c = builder.NewFakeClientWithInterceptors(interceptor.Funcs{
			Patch: func(
				ctx context.Context,
				c client.WithWatch,
				obj client.Object,
				patch client.Patch,
				opts ...client.PatchOption) error {

				if _, ok := obj.(*vmopv1.VirtualMachineClass); !ok {
					return c.Patch(ctx, obj, patch, opts...)
				}

				data, err := patch.Data(obj)
				Expect(err).ToNot(HaveOccurred())
				patches = append(patches, string(data))
				if patchErr != nil {
					return patchErr
				}
				if err := c.Patch(ctx, obj, patch, opts...); err != nil {
					return err
				}
				if stamps {
					stamp(obj.(*vmopv1.VirtualMachineClass))
				}
				return nil
			},
		}, append([]client.Object{class}, initObjs...)...)
		reconciler = virtualmachineclass.NewReconcilerWithMinCPUFrequency(
			ctx, c, suite.GetLogger(), nil, minMHz)
	})

	When("the class lacks the stamp and zone data is available", func() {
		It("sends a patch that changes nothing but the resource version", func() {
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(HaveLen(1))
			Expect(patches[0]).To(MatchJSON(`{"metadata":{"resourceVersion":"999"}}`))
		})

		When("the patch stamps the class", func() {
			BeforeEach(func() { stamps = true })

			It("stops there, leaving the rest to the event the write causes", func() {
				Expect(reconcile()).To(Equal(ctrl.Result{}))
				Expect(patches).To(HaveLen(1))
			})
		})

		It("goes on with the class if the patch changed nothing", func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.ImmutableClasses = true
			})
			Expect(reconcile()).To(Equal(ctrl.Result{}))

			var list vmopv1.VirtualMachineClassInstanceList
			Expect(c.List(ctx, &list)).To(Succeed())
			Expect(list.Items).To(HaveLen(1))
		})

		It("does not retry or fail on a conflict", func() {
			patchErr = apierrors.NewConflict(
				schema.GroupResource{Resource: "virtualmachineclasses"}, name, errors.New("stale"))
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(HaveLen(1))
		})

		It("returns other errors", func() {
			patchErr = errors.New("boom")
			_, err := reconcile()
			Expect(err).To(MatchError(ContainSubstring("boom")))
		})
	})

	When("zone data is not available", func() {
		expectNoNudge := func() {
			_, err := reconcile()
			ExpectWithOffset(1, err).ToNot(HaveOccurred())
			ExpectWithOffset(1, patches).To(BeEmpty())
		}

		When("there is none", func() {
			BeforeEach(func() { initObjs = nil })
			It("does not nudge", expectNoNudge)
		})

		When("a ConfigTarget is not observed at its generation", func() {
			BeforeEach(func() { initObjs = zoneData(2, 1) })
			It("does not nudge", expectNoNudge)
		})

		When("there are no options", func() {
			BeforeEach(func() { initObjs = zoneData(1, 1)[:1] })
			It("does not nudge", expectNoNudge)
		})
	})

	When("the class has the current stamp", func() {
		BeforeEach(func() { stamp(class) })

		It("does not nudge", func() {
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(BeEmpty())
		})
	})

	When("the class has an older stamp", func() {
		BeforeEach(func() {
			class.Annotations = map[string]string{
				pkgconst.ClassZoneBackfillVersionAnnotationKey: "0",
			}
		})

		It("nudges", func() {
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(HaveLen(1))
		})
	})

	When("the classless VM capability is disabled", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMServiceClasslessVM = false
			})
			// The zone objects do not matter without the capability.
			initObjs = nil
		})

		When("the minimum host CPU frequency is known", func() {
			BeforeEach(func() { minMHz = func() uint64 { return 2400 } })

			It("nudges a class that lacks the stamp", func() {
				Expect(reconcile()).To(Equal(ctrl.Result{}))
				Expect(patches).To(HaveLen(1))
				Expect(patches[0]).To(MatchJSON(`{"metadata":{"resourceVersion":"999"}}`))
			})

			When("the patch stamps the class", func() {
				BeforeEach(func() { stamps = true })

				It("stops there, leaving the rest to the event the write causes", func() {
					Expect(reconcile()).To(Equal(ctrl.Result{}))
					Expect(patches).To(HaveLen(1))
				})
			})

			When("the class has the current stamp", func() {
				BeforeEach(func() { stamp(class) })

				It("does not nudge", func() {
					Expect(reconcile()).To(Equal(ctrl.Result{}))
					Expect(patches).To(BeEmpty())
				})
			})

			When("the class is being deleted", func() {
				BeforeEach(func() {
					class.Finalizers = []string{"test"}
					class.DeletionTimestamp = &metav1.Time{Time: time.Now()}
				})

				It("does not nudge", func() {
					Expect(reconcile()).To(Equal(ctrl.Result{}))
					Expect(patches).To(BeEmpty())
				})
			})
		})

		When("the minimum host CPU frequency is not known yet", func() {
			BeforeEach(func() { minMHz = func() uint64 { return 0 } })

			It("does not nudge and requeues", func() {
				Expect(reconcile()).To(Equal(ctrl.Result{RequeueAfter: 30 * time.Second}))
				Expect(patches).To(BeEmpty())
			})

			When("the class has the current stamp", func() {
				BeforeEach(func() { stamp(class) })

				It("does not requeue", func() {
					Expect(reconcile()).To(Equal(ctrl.Result{}))
					Expect(patches).To(BeEmpty())
				})
			})

			It("still reconciles the class instances", func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.ImmutableClasses = true
				})
				Expect(reconcile()).To(Equal(ctrl.Result{RequeueAfter: 30 * time.Second}))

				var list vmopv1.VirtualMachineClassInstanceList
				Expect(c.List(ctx, &list)).To(Succeed())
				Expect(list.Items).To(HaveLen(1))
			})
		})

		When("there is no provider", func() {
			It("does not nudge and requeues", func() {
				Expect(reconcile()).To(Equal(ctrl.Result{RequeueAfter: 30 * time.Second}))
				Expect(patches).To(BeEmpty())
			})
		})
	})

	When("the classless VM capability is enabled and the provider frequency is not known", func() {
		BeforeEach(func() { minMHz = func() uint64 { return 0 } })

		It("nudges from the zone objects and does not requeue", func() {
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(HaveLen(1))
		})
	})

	When("the classless VM capability is enabled and zone data is not available", func() {
		BeforeEach(func() {
			initObjs = nil
			minMHz = func() uint64 { return 2400 }
		})

		It("does not nudge and does not requeue, since the watches report the data", func() {
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(BeEmpty())
		})
	})

	When("the class is being deleted", func() {
		BeforeEach(func() {
			class.Finalizers = []string{"test"}
			class.DeletionTimestamp = &metav1.Time{Time: time.Now()}
		})

		It("does not nudge", func() {
			Expect(reconcile()).To(Equal(ctrl.Result{}))
			Expect(patches).To(BeEmpty())
		})
	})

	Describe("the zone data mapper", func() {
		It("enqueues every class", func() {
			other := class.DeepCopy()
			other.Name = "other"
			other.ResourceVersion = ""
			Expect(c.Create(ctx, other)).To(Succeed())

			requests := virtualmachineclass.ZoneDataMapper(c)(ctx, initObjs[0])
			Expect(requests).To(ConsistOf(
				ctrl.Request{NamespacedName: client.ObjectKey{Namespace: namespace, Name: name}},
				ctrl.Request{NamespacedName: client.ObjectKey{Namespace: namespace, Name: "other"}},
			))
		})

		It("enqueues nothing if the classes cannot be listed", func() {
			failing := builder.NewFakeClientWithInterceptors(interceptor.Funcs{
				List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
					return errors.New("boom")
				},
			})
			Expect(virtualmachineclass.ZoneDataMapper(failing)(ctx, initObjs[0])).To(BeEmpty())
		})
	})

	Describe("the zone data predicate", func() {
		p := virtualmachineclass.ZoneDataPredicate()

		target := func(generation, observed int64) *vimv1.ConfigTarget {
			t := &vimv1.ConfigTarget{}
			t.Generation = generation
			t.Status.ObservedGeneration = observed
			return t
		}

		It("passes an object that appears", func() {
			Expect(p.Create(event.CreateEvent{Object: target(1, 0)})).To(BeTrue())
		})

		It("passes a change of the generation or the status", func() {
			Expect(p.Update(event.UpdateEvent{
				ObjectOld: target(1, 0), ObjectNew: target(1, 1)})).To(BeTrue())
			Expect(p.Update(event.UpdateEvent{
				ObjectOld: target(1, 1), ObjectNew: target(2, 1)})).To(BeTrue())
		})

		It("ignores an update that changes neither", func() {
			Expect(p.Update(event.UpdateEvent{
				ObjectOld: target(1, 1), ObjectNew: target(1, 1)})).To(BeFalse())
		})

		It("compares the status of the options", func() {
			old := &vimv1.VirtualMachineConfigOptions{}
			changed := old.DeepCopy()
			changed.Status.ObservedGeneration = 1
			Expect(p.Update(event.UpdateEvent{ObjectOld: old, ObjectNew: old.DeepCopy()})).To(BeFalse())
			Expect(p.Update(event.UpdateEvent{ObjectOld: old, ObjectNew: changed})).To(BeTrue())

			oldGuest := &vimv1.VirtualMachineGuestOptions{}
			changedGuest := oldGuest.DeepCopy()
			changedGuest.Status.HardwareVersions = []vimv1.VirtualMachineGuestOptionsHardwareVersionStatus{{}}
			Expect(p.Update(event.UpdateEvent{
				ObjectOld: oldGuest, ObjectNew: oldGuest.DeepCopy()})).To(BeFalse())
			Expect(p.Update(event.UpdateEvent{
				ObjectOld: oldGuest, ObjectNew: changedGuest})).To(BeTrue())
		})

		It("ignores deletes and generic events", func() {
			Expect(p.Delete(event.DeleteEvent{Object: target(1, 1)})).To(BeFalse())
			Expect(p.Generic(event.GenericEvent{Object: target(1, 1)})).To(BeFalse())
		})
	})
}
