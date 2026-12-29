// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass_test

import (
	"context"
	"slices"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachineclass"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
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
func cpuRange(lo, def, hi int64) *vmopv1.ResourceQuantityRange {
	q := func(n int64) *resource.Quantity {
		if n == 0 {
			return nil
		}
		return ptr.To(resource.MustParse(resource.NewQuantity(n, resource.DecimalSI).String()))
	}
	return &vmopv1.ResourceQuantityRange{Min: q(lo), Default: q(def), Max: q(hi)}
}

func inventoryUnitTests() {
	const ns = "user-ns"

	var (
		ctx         *builder.UnitTestContextForController
		initObjects []client.Object
		reconciler  *virtualmachineclass.InventoryReconciler
		systemNS    string
		enabled     bool
	)

	newClass := func(name string) *vmopv1.VirtualMachineClass {
		return &vmopv1.VirtualMachineClass{
			ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, UID: types.UID(name + "-uid")},
		}
	}
	newSystemInventory := func(class string, zones ...vmopv1.VirtualMachineClassZoneStatus) *vmopv1.VirtualMachineClassInventory {
		return &vmopv1.VirtualMachineClassInventory{
			ObjectMeta: metav1.ObjectMeta{Namespace: systemNS, Name: class},
			Status: vmopv1.VirtualMachineClassInventoryStatus{
				ClassNames: []string{class},
				Conditions: []metav1.Condition{*pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionReady)},
				Zones:      zones,
			},
		}
	}
	readyZone := func(name string, cpu *vmopv1.ResourceQuantityRange) vmopv1.VirtualMachineClassZoneStatus {
		return vmopv1.VirtualMachineClassZoneStatus{
			Name:       name,
			CPU:        cpu,
			Conditions: []metav1.Condition{*pkgcond.TrueCondition(vmopv1.VirtualMachineClassConditionReady)},
		}
	}
	reconcile := func(namespace, name string) {
		GinkgoHelper()
		_, err := reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: namespace, Name: name}})
		Expect(err).ToNot(HaveOccurred())
	}
	get := func() (*vmopv1.VirtualMachineClassInventory, error) {
		inv := &vmopv1.VirtualMachineClassInventory{}
		return inv, ctx.Client.Get(ctx, client.ObjectKey{Namespace: ns, Name: ns}, inv)
	}
	expectNone := func() {
		GinkgoHelper()
		_, err := get()
		Expect(apierrors.IsNotFound(err)).To(BeTrue())
	}

	BeforeEach(func() {
		systemNS = pkgcfg.FromContext(pkgcfg.NewContextWithDefaultConfig()).PodNamespace
		enabled = true
		initObjects = []client.Object{
			newNamespaceZone(ns, "zone-a"),
			newClass("cl2"),
			newClass("cl1"),
			newSystemInventory("cl1",
				readyZone("zone-a", cpuRange(1, 2, 8)), readyZone("zone-b", cpuRange(1, 2, 512))),
			newSystemInventory("cl2", readyZone("zone-a", cpuRange(2, 2, 16))),
		}
	})

	JustBeforeEach(func() {
		ctx = suite.NewUnitTestContextForController(initObjects...)
		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.Features.VMServiceClasslessVM = enabled
			config.PodNamespace = systemNS
		})
		reconciler = virtualmachineclass.NewInventoryReconciler(ctx, ctx.Client, ctx.Logger)
	})

	It("merges the system inventories for the zones of the namespace", func() {
		reconcile(ns, ns)
		inv, err := get()
		Expect(err).ToNot(HaveOccurred())
		Expect(inv.Status.ClassNames).To(Equal([]string{"cl1", "cl2"}))
		Expect(inv.OwnerReferences).To(HaveLen(2))
		for i, name := range []string{"cl1", "cl2"} {
			Expect(inv.OwnerReferences[i].Name).To(Equal(name))
			Expect(inv.OwnerReferences[i].UID).To(Equal(types.UID(name + "-uid")))
			Expect(inv.OwnerReferences[i].Controller).To(BeNil())
		}
		Expect(inv.Status.Zones).To(HaveLen(1))
		Expect(inv.Status.Zones[0].Name).To(Equal("zone-a"))
		cpu := inv.Status.Zones[0].CPU
		Expect(cpu.Min.String()).To(Equal("1"))
		Expect(cpu.Default.String()).To(Equal("2"))
		Expect(cpu.Max.String()).To(Equal("16"))

		By("writing nothing when nothing changed")
		reconcile(ns, ns)
		again, err := get()
		Expect(err).ToNot(HaveOccurred())
		Expect(again.ResourceVersion).To(Equal(inv.ResourceVersion))
	})

	It("drops a class that is deleted, and keeps the others", func() {
		reconcile(ns, ns)
		Expect(ctx.Client.Delete(ctx, newClass("cl2"))).To(Succeed())
		reconcile(ns, ns)
		inv, err := get()
		Expect(err).ToNot(HaveOccurred())
		Expect(inv.Status.ClassNames).To(Equal([]string{"cl1"}))
		Expect(inv.OwnerReferences).To(HaveLen(1))
		Expect(inv.OwnerReferences[0].Name).To(Equal("cl1"))
		Expect(inv.Status.Zones[0].CPU.Max.String()).To(Equal("8"))
	})

	It("clears the inventory when the last class is gone, and uses it again", func() {
		reconcile(ns, ns)
		first, err := get()
		Expect(err).ToNot(HaveOccurred())

		Expect(ctx.Client.Delete(ctx, newClass("cl1"))).To(Succeed())
		Expect(ctx.Client.Delete(ctx, newClass("cl2"))).To(Succeed())
		reconcile(ns, ns)
		cleared, err := get()
		Expect(err).ToNot(HaveOccurred())
		Expect(cleared.Status).To(BeZero())
		// The garbage collector needs the owners to delete the inventory.
		Expect(cleared.OwnerReferences).To(Equal(first.OwnerReferences))

		By("writing nothing when it is already clear")
		reconcile(ns, ns)
		again, err := get()
		Expect(err).ToNot(HaveOccurred())
		Expect(again.ResourceVersion).To(Equal(cleared.ResourceVersion))

		By("using it for the next class")
		Expect(ctx.Client.Create(ctx, newClass("cl2"))).To(Succeed())
		reconcile(ns, ns)
		used, err := get()
		Expect(err).ToNot(HaveOccurred())
		Expect(used.UID).To(Equal(first.UID))
		Expect(used.Status.ClassNames).To(Equal([]string{"cl2"}))
		Expect(used.OwnerReferences).To(HaveLen(1))
		Expect(used.Status.Zones[0].CPU.Max.String()).To(Equal("16"))
	})

	It("finds the system inventory by the id of a class with another name", func() {
		class := &vmopv1.VirtualMachineClass{}
		Expect(ctx.Client.Get(ctx, client.ObjectKey{Namespace: ns, Name: "cl2"}, class)).To(Succeed())
		class.Spec.ExternalID = "cl2-id"
		Expect(ctx.Client.Update(ctx, class)).To(Succeed())
		system := newSystemInventory("cl2-id", readyZone("zone-a", cpuRange(2, 2, 32)))
		Expect(ctx.Client.Create(ctx, system)).To(Succeed())

		reconcile(ns, ns)
		inv, err := get()
		Expect(err).ToNot(HaveOccurred())
		Expect(inv.Status.ClassNames).To(Equal([]string{"cl1", "cl2"}))
		Expect(inv.Status.Zones[0].CPU.Max.String()).To(Equal("32"))
	})

	It("names a class that has no system inventory", func() {
		Expect(ctx.Client.Delete(ctx, newSystemInventory("cl2"))).To(Succeed())
		reconcile(ns, ns)
		inv, err := get()
		Expect(err).ToNot(HaveOccurred())
		Expect(inv.Status.ClassNames).To(Equal([]string{"cl1", "cl2"}))
		ready := pkgcond.Conditions(inv.Status.Zones[0].Conditions).Get(vmopv1.VirtualMachineClassConditionReady)
		Expect(ready.Status).To(Equal(metav1.ConditionTrue))
		Expect(ready.Message).To(ContainSubstring("cl2"))
	})

	It("writes nothing for the system namespace or another name", func() {
		reconcile(systemNS, systemNS)
		reconcile(ns, "cl1")
		var list vmopv1.VirtualMachineClassInventoryList
		Expect(ctx.Client.List(ctx, &list)).To(Succeed())
		Expect(list.Items).To(HaveLen(2))
		expectNone()
	})

	When("the namespace has no classes", func() {
		BeforeEach(func() {
			initObjects = []client.Object{newNamespaceZone(ns, "zone-a")}
		})
		It("writes no inventory", func() {
			reconcile(ns, ns)
			expectNone()
		})
	})

	When("the feature is disabled", func() {
		BeforeEach(func() {
			enabled = false
		})
		It("writes no inventory", func() {
			reconcile(ns, ns)
			expectNone()
		})
	})
}

func inventoryIntgTests() {
	var (
		ctx      *builder.IntegrationTestContext
		systemNS string
	)

	newClass := func(namespace, name string, cpu *vmopv1.ResourceQuantityRange) *vmopv1.VirtualMachineClass {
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
	expectCPU := func(namespace, name, zone, lo, def, hi string) {
		GinkgoHelper()
		str := func(q *resource.Quantity) string {
			if q == nil {
				return ""
			}
			return q.String()
		}
		Eventually(func(g Gomega) {
			zones := get(g, namespace, name).Status.Zones
			i := slices.IndexFunc(zones, func(z vmopv1.VirtualMachineClassZoneStatus) bool { return z.Name == zone })
			g.Expect(i).To(BeNumerically(">=", 0), "zone %s not found", zone)
			cpu := zones[i].CPU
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
		create(newNamespaceZone(ctx.Namespace, "zone-a"))

		small, large := cpuRange(1, 2, 8), cpuRange(4, 4, 128)
		create(newClass(systemNS, "small", small))
		// The copies get the name of a class. The class in the system namespace
		// has its id as its name.
		create(newClass(systemNS, "large-id", large))
		smallCopy, largeCopy := newClass(ctx.Namespace, "small", small), newClass(ctx.Namespace, "large", large)
		largeCopy.Spec.ExternalID = "large-id"
		create(smallCopy)
		create(largeCopy)

		By("having one inventory for each class in the system namespace")
		expectCPU(systemNS, "small", "zone-a", "1", "2", "8")
		expectCPU(systemNS, "large-id", "zone-a", "4", "4", "64")
		expectCPU(systemNS, "large-id", "zone-b", "4", "4", "32")

		By("having one merged inventory, for the zones of the namespace, in another namespace")
		// The classes have different defaults, so the merged range has none.
		// This also checks that the schema permits a bounded range like that.
		expectCPU(ctx.Namespace, ctx.Namespace, "zone-a", "1", "", "64")
		Eventually(func(g Gomega) {
			var list vmopv1.VirtualMachineClassInventoryList
			g.Expect(ctx.Client.List(ctx, &list, client.InNamespace(ctx.Namespace))).To(Succeed())
			g.Expect(list.Items).To(HaveLen(1))
			g.Expect(list.Items[0].Status.ClassNames).To(Equal([]string{"large", "small"}))
			g.Expect(list.Items[0].OwnerReferences).To(HaveLen(2))
			g.Expect(list.Items[0].Status.Zones).To(HaveLen(1))
		}).Should(Succeed())

		By("copying the conditions of the system class to the class in the namespace")
		Eventually(func(g Gomega) {
			class := &vmopv1.VirtualMachineClass{}
			g.Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(largeCopy), class)).To(Succeed())
			conds := pkgcond.Conditions(class.Status.Conditions)
			g.Expect(conds.IsTrue(vmopv1.VirtualMachineClassConditionReady)).To(BeTrue())
			c := conds.Get(vmopv1.VirtualMachineClassConditionCompatible)
			g.Expect(c).ToNot(BeNil())
			g.Expect(c.Reason).To(Equal(vmopv1.VirtualMachineClassReasonNarrowed))
			g.Expect(c.Message).To(ContainSubstring("zone-a"))
			g.Expect(c.Message).ToNot(ContainSubstring("zone-b"))
		}).Should(Succeed())

		By("adding a zone that is added to the namespace")
		create(newNamespaceZone(ctx.Namespace, "zone-b"))
		expectCPU(ctx.Namespace, ctx.Namespace, "zone-b", "1", "", "32")

		By("following the hardware of a zone")
		Eventually(func(g Gomega) {
			ct := &vimv1.ConfigTarget{}
			g.Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: "domain-c1"}, ct)).To(Succeed())
			ct.Status.MaxCPUsPerVM = 48
			g.Expect(ctx.Client.Status().Update(ctx, ct)).To(Succeed())
		}).Should(Succeed())
		expectCPU(systemNS, "large-id", "zone-a", "4", "4", "48")
		expectCPU(ctx.Namespace, ctx.Namespace, "zone-a", "1", "", "48")

		By("creating a deleted inventory again")
		Expect(ctx.Client.Delete(ctx, &vmopv1.VirtualMachineClassInventory{
			ObjectMeta: metav1.ObjectMeta{Namespace: ctx.Namespace, Name: ctx.Namespace}})).To(Succeed())
		expectCPU(ctx.Namespace, ctx.Namespace, "zone-a", "1", "", "48")

		By("dropping a class that is deleted from the namespace")
		Expect(ctx.Client.Delete(ctx, largeCopy)).To(Succeed())
		expectCPU(ctx.Namespace, ctx.Namespace, "zone-a", "1", "2", "8")
		Eventually(func(g Gomega) {
			inv := get(g, ctx.Namespace, ctx.Namespace)
			g.Expect(inv.Status.ClassNames).To(Equal([]string{"small"}))
			g.Expect(inv.OwnerReferences).To(HaveLen(1))
			g.Expect(inv.OwnerReferences[0].UID).To(Equal(smallCopy.UID))
		}).Should(Succeed())

		// envtest has no garbage collector, so this is the same as a delete that
		// leaves the dependents of a class.
		By("clearing the inventory of a class that is deleted from the system namespace")
		Expect(ctx.Client.Delete(ctx, newClass(systemNS, "small", small))).To(Succeed())
		Eventually(func(g Gomega) {
			g.Expect(get(g, systemNS, "small").Status).To(BeZero())
			class := &vmopv1.VirtualMachineClass{}
			g.Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(smallCopy), class)).To(Succeed())
			g.Expect(pkgcond.Conditions(class.Status.Conditions).GetReason(vmopv1.VirtualMachineClassConditionReady)).
				To(Equal(vmopv1.VirtualMachineClassReasonNotEvaluated))
		}).Should(Succeed())

		By("clearing the inventory of the namespace with its last class")
		Expect(ctx.Client.Delete(ctx, smallCopy)).To(Succeed())
		Eventually(func(g Gomega) {
			g.Expect(get(g, ctx.Namespace, ctx.Namespace).Status).To(BeZero())
		}).Should(Succeed())
	})
}
