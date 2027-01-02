// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass_test

import (
	"context"
	"strconv"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/controllers/configtarget"
	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachineclass"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	pkgvmclass "github.com/vmware-tanzu/vm-operator/pkg/vmclass"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func newAvailabilityZone(name string, moIDs ...string) *topologyv1.AvailabilityZone {
	return &topologyv1.AvailabilityZone{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec:       topologyv1.AvailabilityZoneSpec{ClusterComputeResourceMoIDs: moIDs},
	}
}

func newNamespaceZone(namespace, name string) *topologyv1.Zone {
	return &topologyv1.Zone{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}}
}

// newConfigTarget returns a ready ConfigTarget.
func newConfigTarget(moID string, maxCPUs int32) *vimv1.ConfigTarget {
	ct := &vimv1.ConfigTarget{ObjectMeta: metav1.ObjectMeta{Name: moID}}
	ct.Spec.ID.ID = moID
	ct.Status.MaxCPUsPerVM = maxCPUs
	ct.Status.Conditions = []metav1.Condition{{
		Type:               vimv1.ReadyConditionType,
		Status:             metav1.ConditionTrue,
		Reason:             "Test",
		LastTransitionTime: metav1.Now(),
	}}
	return ct
}

// createSystemNamespace creates the system namespace, which envtest does not
// have, when it does not exist yet.
func createSystemNamespace(ctx context.Context, c client.Client) string {
	GinkgoHelper()
	name := pkgcfg.FromContext(suite).PodNamespace
	err := c.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}})
	Expect(client.IgnoreAlreadyExists(err)).To(Succeed())
	return name
}

// cpuRange returns a range with the given values. Zero leaves a value unset.
func cpuRange(lo, def, hi int32) *vmopv1.IntRange {
	n := func(n int32) *int32 {
		if n == 0 {
			return nil
		}
		return &n
	}
	return &vmopv1.IntRange{Min: n(lo), Default: n(def), Max: n(hi)}
}

// systemNamespace returns the name of the system namespace.
func systemNamespace() string {
	return pkgcfg.FromContext(pkgcfg.NewContextWithDefaultConfig()).PodNamespace
}

func inventoryUnitTests() {
	const ns = "user-ns"

	var (
		ctx         *builder.UnitTestContextForController
		initObjects []client.Object
		reconciler  *virtualmachineclass.InventoryReconciler
		enabled     bool
	)

	newClass := func(namespace, name string, cpu *vmopv1.IntRange) *vmopv1.VirtualMachineClass {
		return &vmopv1.VirtualMachineClass{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: namespace, Name: name, UID: types.UID(namespace + name), Generation: 4},
			Spec: vmopv1.VirtualMachineClassSpec{CPU: cpu},
		}
	}
	newInventory := func(
		namespace, name string,
		source vmopv1.VirtualMachineClassInventorySource,
		classNames ...string) *vmopv1.VirtualMachineClassInventory {

		return &vmopv1.VirtualMachineClassInventory{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, Generation: 3},
			Spec: vmopv1.VirtualMachineClassInventorySpec{
				Source: source, Zone: "zone-a", ClassNames: classNames,
			},
		}
	}
	reconcile := func(name string) *vmopv1.VirtualMachineClassInventory {
		GinkgoHelper()
		key := client.ObjectKey{Namespace: ns, Name: name}
		_, err := reconciler.Reconcile(ctx, ctrl.Request{NamespacedName: key})
		Expect(err).ToNot(HaveOccurred())
		inv := &vmopv1.VirtualMachineClassInventory{}
		Expect(ctx.Client.Get(ctx, key, inv)).To(Succeed())
		return inv
	}
	ready := func(inv *vmopv1.VirtualMachineClassInventory) *metav1.Condition {
		GinkgoHelper()
		c := pkgcond.Conditions(inv.Status.Conditions).Get(vmopv1.VirtualMachineClassConditionReady)
		Expect(c).ToNot(BeNil())
		return c
	}

	BeforeEach(func() {
		enabled = true
		initObjects = []client.Object{
			newAvailabilityZone("zone-a", "domain-c1"),
			newConfigTarget("domain-c1", 64),
		}
	})

	JustBeforeEach(func() {
		ctx = suite.NewUnitTestContextForController(initObjects...)
		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.Features.VMServiceClasslessVM = enabled
			config.PodNamespace = systemNamespace()
		})
		reconciler = virtualmachineclass.NewInventoryReconciler(ctx, ctx.Client, ctx.Logger)
	})

	AfterEach(func() {
		ctx.AfterEach()
	})

	It("does nothing for an inventory that is gone", func() {
		_, err := reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: ns, Name: "zone-a"}})
		Expect(err).ToNot(HaveOccurred())
	})

	Context("source Hardware", func() {
		const hardware = vmopv1.VirtualMachineClassInventorySourceHardware

		updateConfigTarget := func(mutate func(*vimv1.ConfigTarget)) {
			GinkgoHelper()
			ct := &vimv1.ConfigTarget{}
			Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: "domain-c1"}, ct)).To(Succeed())
			mutate(ct)
			Expect(ctx.Client.Status().Update(ctx, ct)).To(Succeed())
		}
		expectNotAvailable := func(inv *vmopv1.VirtualMachineClassInventory) {
			GinkgoHelper()
			Expect(inv.Status.CPU).To(BeNil())
			Expect(ready(inv).Status).To(Equal(metav1.ConditionFalse))
			Expect(ready(inv).Reason).To(Equal(vmopv1.VirtualMachineClassReasonResourcesNotAvailable))
			Expect(pkgcond.Conditions(inv.Status.Conditions).
				Has(vmopv1.VirtualMachineClassConditionCompatible)).To(BeFalse())
		}

		expectNoData := func(inv *vmopv1.VirtualMachineClassInventory) {
			GinkgoHelper()
			Expect(inv.Status.CPU).To(BeNil())
			Expect(ready(inv).Status).To(Equal(metav1.ConditionUnknown))
			Expect(ready(inv).Reason).To(Equal(vmopv1.VirtualMachineClassReasonNotEvaluated))
			Expect(ready(inv).Message).To(Equal("there is no hardware data for the zone yet"))
			Expect(pkgcond.Conditions(inv.Status.Conditions).
				Has(vmopv1.VirtualMachineClassConditionCompatible)).To(BeFalse())
		}

		BeforeEach(func() {
			initObjects = append(initObjects,
				newClass(ns, "small", cpuRange(1, 2, 128)),
				newClass(ns, "tiny", cpuRange(0, 1, 1)),
				newInventory(ns, "inv", hardware, "small"))
		})

		It("computes the class from the hardware of the zone, in any namespace", func() {
			inv := reconcile("inv")
			Expect(inv.Status.CPU.Max).To(HaveValue(Equal(int32(64))))
			Expect(inv.Status.ClassNames).To(Equal([]string{"small"}))
			Expect(inv.Status.ClassGeneration).To(Equal(int64(4)))
			Expect(inv.Status.ObservedGeneration).To(Equal(int64(3)))
			Expect(inv.Labels).To(Equal(map[string]string{
				"topology.kubernetes.io/zone":                 "zone-a",
				"small.class.vmoperator.vmware.com/inventory": "",
			}))
			Expect(ready(inv).Status).To(Equal(metav1.ConditionTrue))
			Expect(pkgcond.Conditions(inv.Status.Conditions).
				GetReason(vmopv1.VirtualMachineClassConditionCompatible)).
				To(Equal(vmopv1.VirtualMachineClassReasonExceedsLimits))

			By("writing nothing when nothing changed")
			Expect(reconcile("inv").ResourceVersion).To(Equal(inv.ResourceVersion))
		})

		It("merges what it computes when it has more than one class", func() {
			Expect(ctx.Client.Create(ctx, newInventory(ns, "two", hardware, "small", "tiny", "gone"))).To(Succeed())
			inv := reconcile("two")
			Expect(inv.Status.ClassNames).To(Equal([]string{"small", "tiny"}))
			Expect(inv.Labels).To(Equal(map[string]string{
				"topology.kubernetes.io/zone":                 "zone-a",
				"small.class.vmoperator.vmware.com/inventory": "",
				"tiny.class.vmoperator.vmware.com/inventory":  "",
			}))
			Expect(inv.Status.CPU.Max).To(HaveValue(Equal(int32(64))))
			Expect(inv.Status.CPU.Default).To(BeNil())
			Expect(inv.Status.ClassGeneration).To(BeZero())
		})

		It("is unknown when a cluster has no ConfigTarget, and not available when the zone is gone", func() {
			Expect(ctx.Client.Delete(ctx, newConfigTarget("domain-c1", 64))).To(Succeed())
			expectNoData(reconcile("inv"))
			Expect(ctx.Client.Delete(ctx, newAvailabilityZone("zone-a"))).To(Succeed())
			inv := reconcile("inv")
			expectNotAvailable(inv)
			Expect(ready(inv).Message).To(Equal("the zone has no resources"))
		})

		It("treats a ConfigTarget that was never populated as missing", func() {
			updateConfigTarget(func(ct *vimv1.ConfigTarget) {
				ct.Status.Conditions[0].Status = metav1.ConditionFalse
			})
			expectNoData(reconcile("inv"))
		})

		It("uses a populated ConfigTarget that failed to refresh", func() {
			updateConfigTarget(func(ct *vimv1.ConfigTarget) {
				ct.Status.ObservedGeneration = 1
				ct.Status.Conditions[0].Status = metav1.ConditionFalse
				ct.Status.Conditions[0].Reason = configtarget.ClusterInventoryFailedReason
			})
			Expect(ready(reconcile("inv")).Status).To(Equal(metav1.ConditionTrue))
		})

		It("is not available when a cluster is gone, whatever the other clusters have", func() {
			updateConfigTarget(func(ct *vimv1.ConfigTarget) {
				ct.Status.ObservedGeneration = 1
				ct.Status.Conditions[0].Status = metav1.ConditionFalse
				ct.Status.Conditions[0].Reason = configtarget.ClusterNotFoundReason
			})
			expectNotAvailable(reconcile("inv"))

			By("adding a cluster with no ConfigTarget before and after it")
			az := &topologyv1.AvailabilityZone{}
			Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: "zone-a"}, az)).To(Succeed())
			az.Spec.ClusterComputeResourceMoIDs = []string{"domain-c8", "domain-c1", "domain-c9"}
			Expect(ctx.Client.Update(ctx, az)).To(Succeed())
			inv := reconcile("inv")
			expectNotAvailable(inv)
			Expect(ready(inv).Message).To(Equal("some of the zone's resources do not exist anymore"))
		})

		It("is unknown when only one of its clusters has data", func() {
			az := &topologyv1.AvailabilityZone{}
			Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: "zone-a"}, az)).To(Succeed())
			az.Spec.ClusterComputeResourceMoIDs = []string{"domain-c1", "domain-c9"}
			Expect(ctx.Client.Update(ctx, az)).To(Succeed())
			expectNoData(reconcile("inv"))
		})

		It("uses the single cluster of an availability zone that has no list", func() {
			az := &topologyv1.AvailabilityZone{}
			Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: "zone-a"}, az)).To(Succeed())
			az.Spec.ClusterComputeResourceMoIDs = nil
			az.Spec.ClusterComputeResourceMoId = "domain-c1"
			Expect(ctx.Client.Update(ctx, az)).To(Succeed())
			Expect(reconcile("inv").Status.CPU.Max).To(HaveValue(Equal(int32(64))))
		})

		When("the feature is disabled", func() {
			BeforeEach(func() {
				enabled = false
			})
			It("writes no status", func() {
				Expect(reconcile("inv").Status).To(BeZero())
			})
		})
	})

	Context("source Inventory", func() {
		const source = vmopv1.VirtualMachineClassInventorySourceInventory

		// newStored returns the inventory with the computed result of a class.
		newStored := func(class string, cpu *vmopv1.IntRange) *vmopv1.VirtualMachineClassInventory {
			inv := newInventory(systemNamespace(), class+"-stored",
				vmopv1.VirtualMachineClassInventorySourceHardware, class)
			inv.OwnerReferences = []metav1.OwnerReference{{
				APIVersion: vmopv1.GroupVersion.String(), Kind: "VirtualMachineClass",
				Name: class, UID: types.UID(systemNamespace() + class), Controller: ptr.To(true),
			}}
			inv.Status.CPU = cpu
			inv.Status.Conditions = []metav1.Condition{
				*pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionReady),
				*pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionCompatible),
			}
			return inv
		}

		BeforeEach(func() {
			otherZone := newStored("cl1", cpuRange(1, 2, 512))
			otherZone.Name, otherZone.Spec.Zone = "cl1-other", "zone-b"
			initObjects = append(initObjects,
				newClass(systemNamespace(), "cl1", nil), newClass(systemNamespace(), "cl2", nil),
				newClass(ns, "cl1", nil), newClass(ns, "cl2", nil),
				newStored("cl1", cpuRange(1, 2, 8)), newStored("cl2", cpuRange(2, 2, 16)), otherZone,
				newInventory(ns, "zone-a", source))
		})

		It("merges the stored results of all the classes of the namespace", func() {
			inv := reconcile("zone-a")
			Expect(inv.Status.ClassNames).To(Equal([]string{"cl1", "cl2"}))
			Expect(inv.Status.CPU).To(Equal(cpuRange(1, 2, 16)))
			Expect(pkgcond.Conditions(inv.Status.Conditions).
				IsTrue(vmopv1.VirtualMachineClassConditionCompatible)).To(BeTrue())

			By("writing nothing when nothing changed")
			Expect(reconcile("zone-a").ResourceVersion).To(Equal(inv.ResourceVersion))
		})

		It("merges only the classes that it names", func() {
			Expect(ctx.Client.Create(ctx, newInventory(ns, "one", source, "cl1"))).To(Succeed())
			inv := reconcile("one")
			Expect(inv.Status.ClassNames).To(Equal([]string{"cl1"}))
			Expect(inv.Status.CPU).To(Equal(cpuRange(1, 2, 8)))
		})

		It("drops a class that is deleted, and is cleared with the last one", func() {
			reconcile("zone-a")
			Expect(ctx.Client.Delete(ctx, newClass(ns, "cl2", nil))).To(Succeed())
			inv := reconcile("zone-a")
			Expect(inv.Status.ClassNames).To(Equal([]string{"cl1"}))
			Expect(inv.Status.CPU).To(Equal(cpuRange(1, 2, 8)))

			Expect(ctx.Client.Delete(ctx, newClass(ns, "cl1", nil))).To(Succeed())
			cleared := reconcile("zone-a")
			Expect(cleared.Status).To(BeZero())
			Expect(cleared.Labels).To(Equal(map[string]string{"topology.kubernetes.io/zone": "zone-a"}))
			Expect(reconcile("zone-a").ResourceVersion).To(Equal(cleared.ResourceVersion))

			By("using it again for the next class")
			Expect(ctx.Client.Create(ctx, newClass(ns, "cl2", nil))).To(Succeed())
			Expect(reconcile("zone-a").Status.CPU).To(Equal(cpuRange(2, 2, 16)))
		})

		It("finds the result by the id of a class with another name", func() {
			class := newClass(ns, "copy", nil)
			class.Spec.ExternalID = "cl3"
			Expect(ctx.Client.Create(ctx, class)).To(Succeed())
			Expect(ctx.Client.Create(ctx, newClass(systemNamespace(), "cl3", nil))).To(Succeed())
			Expect(ctx.Client.Create(ctx, newStored("cl3", cpuRange(2, 2, 32)))).To(Succeed())
			inv := reconcile("zone-a")
			Expect(inv.Status.ClassNames).To(Equal([]string{"cl1", "cl2", "copy"}))
			Expect(inv.Status.CPU).To(Equal(cpuRange(1, 2, 32)))
		})

		It("names a class that has no result yet, and is unknown when none has", func() {
			Expect(ctx.Client.Delete(ctx, newStored("cl2", nil))).To(Succeed())
			inv := reconcile("zone-a")
			Expect(inv.Status.ClassNames).To(Equal([]string{"cl1", "cl2"}))
			Expect(ready(inv).Status).To(Equal(metav1.ConditionTrue))
			Expect(ready(inv).Message).To(Equal("waiting for the result of classes: cl2"))

			Expect(ctx.Client.Delete(ctx, newStored("cl1", nil))).To(Succeed())
			inv = reconcile("zone-a")
			Expect(ready(inv).Status).To(Equal(metav1.ConditionUnknown))
			Expect(ready(inv).Message).To(Equal("waiting for the result of classes: cl1, cl2"))
		})

		It("is not ready when no system class exists, because there is no result to wait for", func() {
			for _, name := range []string{"cl1", "cl2"} {
				Expect(ctx.Client.Delete(ctx, newClass(systemNamespace(), name, nil))).To(Succeed())
			}
			inv := reconcile("zone-a")
			Expect(ready(inv).Status).To(Equal(metav1.ConditionFalse))
			Expect(ready(inv).Reason).To(Equal(vmopv1.VirtualMachineClassReasonNoClassAvailable))
		})

		setZones := func(namespace, name string, zones ...string) {
			GinkgoHelper()
			class := &vmopv1.VirtualMachineClass{}
			Expect(ctx.Client.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, class)).To(Succeed())
			// A nil slice is null in JSON, which is unset and not empty.
			list := append([]string{}, zones...)
			class.Spec.Zones = &list
			Expect(ctx.Client.Update(ctx, class)).To(Succeed())
		}

		It("leaves out a class that does not list the zone", func() {
			setZones(ns, "cl2", "zone-b")
			inv := reconcile("zone-a")
			Expect(inv.Status.ClassNames).To(Equal([]string{"cl1"}))
			Expect(inv.Status.CPU).To(Equal(cpuRange(1, 2, 8)))
			Expect(ready(inv).Message).To(BeEmpty())
			Expect(inv.Labels).ToNot(HaveKey("cl2.class.vmoperator.vmware.com/inventory"))

			By("clearing it when no class lists the zone")
			setZones(ns, "cl1")
			Expect(reconcile("zone-a").Status).To(BeZero())

			By("using a class again that lists the zone")
			setZones(ns, "cl2", "zone-a", "zone-b")
			Expect(reconcile("zone-a").Status.ClassNames).To(Equal([]string{"cl2"}))
		})

		It("names a class whose system class does not list the zone", func() {
			// The result of the zone is still there.
			setZones(systemNamespace(), "cl2", "zone-b")
			inv := reconcile("zone-a")
			Expect(inv.Status.ClassNames).To(Equal([]string{"cl1", "cl2"}))
			Expect(inv.Status.CPU).To(Equal(cpuRange(1, 2, 8)))
			Expect(ready(inv).Status).To(Equal(metav1.ConditionTrue))
			Expect(ready(inv).Message).To(Equal("classes not available in the zone: cl2"))
		})

		It("does not use the result of a deleted class with the same name", func() {
			Expect(ctx.Client.Delete(ctx, newClass(systemNamespace(), "cl2", nil))).To(Succeed())
			again := newClass(systemNamespace(), "cl2", nil)
			again.UID = "again"
			Expect(ctx.Client.Create(ctx, again)).To(Succeed())
			Expect(ready(reconcile("zone-a")).Message).To(ContainSubstring("cl2"))
		})
	})

	Context("InventoryPredicate", func() {
		update := func(source vmopv1.VirtualMachineClassInventorySource,
			mutate func(*vmopv1.VirtualMachineClassInventory)) bool {

			before := newInventory(ns, "inv", source, "small")
			after := before.DeepCopy()
			mutate(after)
			return virtualmachineclass.InventoryPredicate().Update(
				event.UpdateEvent{ObjectOld: before, ObjectNew: after})
		}
		const (
			hardware  = vmopv1.VirtualMachineClassInventorySourceHardware
			inventory = vmopv1.VirtualMachineClassInventorySourceInventory
		)

		It("passes creates and deletes", func() {
			inv := newInventory(ns, "inv", inventory)
			p := virtualmachineclass.InventoryPredicate()
			Expect(p.Create(event.CreateEvent{Object: inv})).To(BeTrue())
			Expect(p.Delete(event.DeleteEvent{Object: inv})).To(BeTrue())
		})

		DescribeTable("filters updates",
			func(source vmopv1.VirtualMachineClassInventorySource,
				mutate func(*vmopv1.VirtualMachineClassInventory), want bool) {

				Expect(update(source, mutate)).To(Equal(want))
			},
			Entry("passes a change of the spec", inventory,
				func(i *vmopv1.VirtualMachineClassInventory) { i.Generation++ }, true),
			Entry("passes a change of the owners", inventory,
				func(i *vmopv1.VirtualMachineClassInventory) {
					i.OwnerReferences = []metav1.OwnerReference{{Name: "x"}}
				}, true),
			Entry("passes a change of a stored result", hardware,
				func(i *vmopv1.VirtualMachineClassInventory) { i.Status.CPU = cpuRange(1, 0, 0) }, true),
			Entry("ignores a change of a merged result, which nothing reads", inventory,
				func(i *vmopv1.VirtualMachineClassInventory) { i.Status.CPU = cpuRange(1, 0, 0) }, false),
			Entry("ignores a change of the labels", hardware,
				func(i *vmopv1.VirtualMachineClassInventory) { i.Labels = map[string]string{"a": "b"} }, false),
		)
	})
}

func inventoryIntgTests() {
	var (
		ctx      *builder.IntegrationTestContext
		systemNS string
	)

	newClass := func(namespace, name string, cpu *vmopv1.IntRange) *vmopv1.VirtualMachineClass {
		class := &vmopv1.VirtualMachineClass{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name},
			Spec: vmopv1.VirtualMachineClassSpec{
				CPU:    cpu,
				Memory: vmopv1.FixedClassResource(resource.MustParse("1Gi")),
			},
		}
		setConfigSpec(class)
		return class
	}
	create := func(obj client.Object) {
		GinkgoHelper()
		Expect(ctx.Client.Create(ctx, obj)).To(Succeed())
		DeferCleanup(func() {
			Expect(client.IgnoreNotFound(ctx.Client.Delete(ctx, obj))).To(Succeed())
		})
	}
	createWithStatus := func(ct *vimv1.ConfigTarget) {
		GinkgoHelper()
		status := ct.Status
		create(ct)
		ct.Status = status
		Expect(ctx.Client.Status().Update(ctx, ct)).To(Succeed())
	}
	get := func(g Gomega, namespace, name string) *vmopv1.VirtualMachineClassInventory {
		inv := &vmopv1.VirtualMachineClassInventory{}
		g.Expect(ctx.Client.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, inv)).To(Succeed())
		return inv
	}
	// systemInventory returns the name of the inventory of a system class.
	systemInventory := pkgvmclass.StoredInventoryName
	expectCPU := func(namespace, name, lo, def, hi string) {
		GinkgoHelper()
		str := func(n *int32) string {
			if n == nil {
				return ""
			}
			return strconv.Itoa(int(*n))
		}
		Eventually(func(g Gomega) {
			cpu := get(g, namespace, name).Status.CPU
			g.Expect(cpu).ToNot(BeNil())
			g.Expect([]string{str(cpu.Min), str(cpu.Default), str(cpu.Max)}).To(Equal([]string{lo, def, hi}))
		}).Should(Succeed())
	}

	BeforeEach(func() {
		ctx = suite.NewIntegrationTestContext()
		systemNS = createSystemNamespace(ctx, ctx.Client)

		// Cleanups run last to first. envtest has no garbage collector, so
		// delete the inventories here, after the classes are gone.
		DeferCleanup(func() {
			Expect(ctx.Client.DeleteAllOf(ctx, &vmopv1.VirtualMachineClassInventory{},
				client.InNamespace(systemNS))).To(Succeed())
			Expect(ctx.Client.DeleteAllOf(ctx, &vmopv1.VirtualMachineClassInventory{},
				client.InNamespace(ctx.Namespace))).To(Succeed())
			ctx.AfterEach()
		})
	})

	It("keeps the inventories and class conditions up to date", func() {
		create(newAvailabilityZone("zone-a", "domain-c1"))
		create(newAvailabilityZone("zone-b", "domain-c2"))
		createWithStatus(newConfigTarget("domain-c1", 64))
		createWithStatus(newConfigTarget("domain-c2", 32))
		zoneA := newNamespaceZone(ctx.Namespace, "zone-a")
		create(zoneA)

		small, large := cpuRange(1, 2, 8), cpuRange(4, 4, 128)
		create(newClass(systemNS, "small", small))
		// The copies get the name of a class. The class in the system namespace
		// has its id as its name.
		// This id has the maximum length.
		largeID := "large-" + strings.Repeat("x", 194)
		largeSystem := newClass(systemNS, largeID, large)
		largeSystem.Spec.Name = "large"
		create(largeSystem)
		smallCopy, largeCopy := newClass(ctx.Namespace, "small", small), newClass(ctx.Namespace, "large", large)
		largeCopy.Spec.ExternalID = largeID
		create(smallCopy)
		create(largeCopy)

		By("having one inventory for each class and zone in the system namespace")
		expectCPU(systemNS, systemInventory("small", "zone-a"), "1", "2", "8")
		expectCPU(systemNS, systemInventory(largeID, "zone-a"), "4", "4", "64")
		expectCPU(systemNS, systemInventory(largeID, "zone-b"), "4", "4", "32")

		By("finding the inventory of a class in a zone with the id of the class")
		var found vmopv1.VirtualMachineClassInventoryList
		Expect(ctx.Client.List(ctx, &found, client.InNamespace(systemNS), client.MatchingLabels{
			vmopv1.VirtualMachineClassInventoryClassLabel(largeCopy.Spec.ExternalID): "",
			corev1.LabelTopologyZone: "zone-b",
		})).To(Succeed())
		Expect(found.Items).To(HaveLen(1))
		Expect(found.Items[0].Spec.ClassNames).To(Equal([]string{largeCopy.Spec.ExternalID}))

		By("having one merged inventory for each zone of another namespace")
		// The classes have different defaults, so the merged range has none.
		// This also checks that the schema permits a bounded range like that.
		expectCPU(ctx.Namespace, "zone-a", "1", "", "64")
		Eventually(func(g Gomega) {
			var list vmopv1.VirtualMachineClassInventoryList
			g.Expect(ctx.Client.List(ctx, &list, client.InNamespace(ctx.Namespace))).To(Succeed())
			g.Expect(list.Items).To(HaveLen(1))
			inv := &list.Items[0]
			g.Expect(inv.Labels).To(Equal(map[string]string{
				"topology.kubernetes.io/zone":                 "zone-a",
				"large.class.vmoperator.vmware.com/inventory": "",
				"small.class.vmoperator.vmware.com/inventory": "",
			}))
			g.Expect(inv.Status.ClassNames).To(Equal([]string{"large", "small"}))
			g.Expect(metav1.IsControlledBy(inv, zoneA)).To(BeTrue())
			c := pkgcond.Conditions(inv.Status.Conditions).Get(vmopv1.VirtualMachineClassConditionCompatible)
			g.Expect(c).ToNot(BeNil())
			g.Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonExceedsLimits))
			g.Expect(c.Message).To(HavePrefix("large: "))
		}).Should(Succeed())

		By("copying the conditions of the system class to the class in the namespace")
		Eventually(func(g Gomega) {
			class := &vmopv1.VirtualMachineClass{}
			g.Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(largeCopy), class)).To(Succeed())
			conds := pkgcond.Conditions(class.Status.Conditions)
			g.Expect(conds.IsTrue(vmopv1.VirtualMachineClassConditionReady)).To(BeTrue())
			c := conds.Get(vmopv1.VirtualMachineClassConditionCompatible)
			g.Expect(c).ToNot(BeNil())
			g.Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonExceedsLimits))
			g.Expect(c.Message).To(ContainSubstring("zone-a"))
			g.Expect(c.Message).ToNot(ContainSubstring("zone-b"))
		}).Should(Succeed())

		By("adding a zone that is added to the namespace")
		zoneB := newNamespaceZone(ctx.Namespace, "zone-b")
		create(zoneB)
		expectCPU(ctx.Namespace, "zone-b", "1", "", "32")

		By("following the zones of a class")
		setZones := func(namespace, name string, zones *[]string) {
			GinkgoHelper()
			Eventually(func(g Gomega) {
				class := &vmopv1.VirtualMachineClass{}
				g.Expect(ctx.Client.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, class)).To(Succeed())
				class.Spec.Zones = zones
				g.Expect(ctx.Client.Update(ctx, class)).To(Succeed())
			}).Should(Succeed())
		}
		expectClasses := func(zone, unavailable string, names ...string) {
			GinkgoHelper()
			Eventually(func(g Gomega) {
				inv := get(g, ctx.Namespace, zone)
				g.Expect(inv.Status.ClassNames).To(Equal(names))
				c := pkgcond.Conditions(inv.Status.Conditions).Get(vmopv1.VirtualMachineClassConditionReady)
				g.Expect(c).ToNot(BeNil())
				g.Expect(c.Message).To(Equal(unavailable))
			}).Should(Succeed())
		}
		expectReadyMessage := func(message string) {
			GinkgoHelper()
			Eventually(func(g Gomega) {
				class := &vmopv1.VirtualMachineClass{}
				g.Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(largeCopy), class)).To(Succeed())
				c := pkgcond.Conditions(class.Status.Conditions).Get(vmopv1.VirtualMachineClassConditionReady)
				g.Expect(c).ToNot(BeNil())
				g.Expect(c.Message).To(Equal(message))
			}).Should(Succeed())
		}
		setZones(systemNS, largeID, &[]string{"zone-a"})
		Eventually(func(g Gomega) {
			err := ctx.Client.Get(ctx, client.ObjectKey{
				Namespace: systemNS, Name: systemInventory(largeID, "zone-b"),
			}, &vmopv1.VirtualMachineClassInventory{})
			g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
		}).Should(Succeed())
		expectClasses("zone-b", "classes not available in the zone: large", "large", "small")
		expectReadyMessage("the class is not available in zones: zone-b")

		setZones(ctx.Namespace, "large", &[]string{"zone-a"})
		expectClasses("zone-a", "", "large", "small")
		expectClasses("zone-b", "", "small")
		expectReadyMessage("")

		setZones(ctx.Namespace, "large", nil)
		setZones(systemNS, largeID, nil)
		expectCPU(systemNS, systemInventory(largeID, "zone-b"), "4", "4", "32")
		expectClasses("zone-b", "", "large", "small")
		expectReadyMessage("")

		By("showing the hardware limits of a class that permits every field")
		// This also checks that the schema permits the open fields.
		openClass := func(namespace string) *vmopv1.VirtualMachineClass {
			class := newClass(namespace, "open", nil)
			class.Spec.Memory = nil
			class.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
			return class
		}
		create(openClass(systemNS))
		openCopy := openClass(ctx.Namespace)
		create(openCopy)
		expectCPU(systemNS, systemInventory("open", "zone-a"), "", "", "64")
		expectCPU(ctx.Namespace, "zone-a", "", "", "64")
		Eventually(func(g Gomega) {
			status := get(g, ctx.Namespace, "zone-a").Status
			g.Expect(status.Memory).To(Equal(&vmopv1.ResourceQuantityRange{}))
			g.Expect(status.CPUAdvanced).ToNot(BeNil())
			g.Expect(status.CPUAdvanced.HotAddEnabled).To(Equal(&vmopv1.BoolPolicy{}))
		}).Should(Succeed())
		Expect(ctx.Client.Delete(ctx, openCopy)).To(Succeed())
		expectCPU(ctx.Namespace, "zone-a", "1", "", "64")

		By("following the hardware of a zone")
		Eventually(func(g Gomega) {
			ct := &vimv1.ConfigTarget{}
			g.Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: "domain-c1"}, ct)).To(Succeed())
			ct.Status.MaxCPUsPerVM = 48
			g.Expect(ctx.Client.Status().Update(ctx, ct)).To(Succeed())
		}).Should(Succeed())
		expectCPU(systemNS, systemInventory(largeID, "zone-a"), "4", "4", "48")
		expectCPU(ctx.Namespace, "zone-a", "1", "", "48")

		By("creating a deleted inventory again")
		Expect(ctx.Client.Delete(ctx, &vmopv1.VirtualMachineClassInventory{
			ObjectMeta: metav1.ObjectMeta{Namespace: ctx.Namespace, Name: "zone-a"}})).To(Succeed())
		expectCPU(ctx.Namespace, "zone-a", "1", "", "48")

		By("dropping a class that is deleted from the namespace")
		Expect(ctx.Client.Delete(ctx, largeCopy)).To(Succeed())
		expectCPU(ctx.Namespace, "zone-a", "1", "2", "8")
		Eventually(func(g Gomega) {
			g.Expect(get(g, ctx.Namespace, "zone-a").Status.ClassNames).To(Equal([]string{"small"}))
		}).Should(Succeed())

		By("deleting the inventory of a zone that leaves the namespace")
		Expect(ctx.Client.Delete(ctx, zoneB)).To(Succeed())
		Eventually(func(g Gomega) {
			err := ctx.Client.Get(ctx, client.ObjectKeyFromObject(zoneB), &vmopv1.VirtualMachineClassInventory{})
			g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
		}).Should(Succeed())

		By("following the spec of a class")
		Eventually(func(g Gomega) {
			class := &vmopv1.VirtualMachineClass{}
			g.Expect(ctx.Client.Get(ctx, client.ObjectKey{Namespace: systemNS, Name: "small"}, class)).To(Succeed())
			class.Spec.CPU = cpuRange(1, 2, 6)
			setConfigSpec(class)
			g.Expect(ctx.Client.Update(ctx, class)).To(Succeed())
		}).Should(Succeed())
		expectCPU(systemNS, systemInventory("small", "zone-a"), "1", "2", "6")
		expectCPU(ctx.Namespace, "zone-a", "1", "2", "6")

		// envtest has no garbage collector, so this is the same as a delete that
		// leaves the dependents of a class.
		By("clearing the inventory of a class that is deleted from the system namespace")
		Expect(ctx.Client.Delete(ctx, newClass(systemNS, "small", small))).To(Succeed())
		Eventually(func(g Gomega) {
			g.Expect(get(g, systemNS, systemInventory("small", "zone-a")).Status).To(BeZero())
			class := &vmopv1.VirtualMachineClass{}
			g.Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(smallCopy), class)).To(Succeed())
			c := pkgcond.Conditions(class.Status.Conditions).Get(vmopv1.VirtualMachineClassConditionReady)
			g.Expect(c).ToNot(BeNil())
			g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
			g.Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNotEvaluated))
		}).Should(Succeed())

		By("clearing the inventory of the namespace with its last class")
		Expect(ctx.Client.Delete(ctx, smallCopy)).To(Succeed())
		Eventually(func(g Gomega) {
			g.Expect(get(g, ctx.Namespace, "zone-a").Status).To(BeZero())
		}).Should(Succeed())
	})

	It("stops writing when nothing changes", func() {
		create(newAvailabilityZone("zone-a", "domain-c1"))
		createWithStatus(newConfigTarget("domain-c1", 64))
		create(newNamespaceZone(ctx.Namespace, "zone-a"))

		// The two copies share the inventory of the zone.
		for _, namespace := range []string{systemNS, ctx.Namespace} {
			create(newClass(namespace, "small", cpuRange(1, 2, 8)))
			create(newClass(namespace, "large", cpuRange(4, 4, 128)))
		}
		expectCPU(ctx.Namespace, "zone-a", "1", "", "64")

		// versions returns the resource version of each class and inventory. It
		// changes with each write that changes the object, so a loop between the
		// controllers keeps changing it.
		versions := func(g Gomega) map[string]string {
			out := map[string]string{}
			for _, namespace := range []string{systemNS, ctx.Namespace} {
				var classes vmopv1.VirtualMachineClassList
				g.Expect(ctx.Client.List(ctx, &classes, client.InNamespace(namespace))).To(Succeed())
				for _, class := range classes.Items {
					g.Expect(class.Status.Conditions).ToNot(BeEmpty())
					out["class/"+namespace+"/"+class.Name] = class.ResourceVersion
				}
				var inventories vmopv1.VirtualMachineClassInventoryList
				g.Expect(ctx.Client.List(ctx, &inventories, client.InNamespace(namespace))).To(Succeed())
				for _, inv := range inventories.Items {
					g.Expect(inv.Status.Conditions).ToNot(BeEmpty())
					out["inventory/"+namespace+"/"+inv.Name] = inv.ResourceVersion
				}
			}
			return out
		}
		// The last writes can still be on their way, so try again until there is
		// a quiet period. With a loop there is none.
		Eventually(func(g Gomega) {
			before := versions(g)
			g.Consistently(versions, "2s", "100ms").Should(Equal(before))
		}).Should(Succeed())
	})
}
