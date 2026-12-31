// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass

import (
	"context"
	"fmt"
	"slices"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	ctrlbuilder "sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	pkgvmclass "github.com/vmware-tanzu/vm-operator/pkg/vmclass"
)

// indexFields adds the indexes that the class and inventory controllers use.
func indexFields(ctx context.Context, mgr manager.Manager) error {
	for _, i := range pkgvmclass.Indexes() {
		if err := mgr.GetFieldIndexer().IndexField(ctx, i.Object, i.Field, i.Values); err != nil {
			return fmt.Errorf("failed to index %T by %s: %w", i.Object, i.Field, err)
		}
	}
	return nil
}

// watchForClassStatus adds what the inventories and the conditions of a class
// depend on.
func watchForClassStatus(
	ctx context.Context,
	c client.Client,
	b *ctrlbuilder.Builder) *ctrlbuilder.Builder {

	return b.
		Watches(
			&topologyv1.AvailabilityZone{},
			handler.EnqueueRequestsFromMapFunc(toClassesIn(c, func(client.Object) string {
				return pkgcfg.FromContext(ctx).PodNamespace
			})),
			ctrlbuilder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(
			&topologyv1.Zone{},
			handler.EnqueueRequestsFromMapFunc(toClassesIn(c, client.Object.GetNamespace)),
			ctrlbuilder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(
			&vmopv1.VirtualMachineClassInventory{},
			handler.EnqueueRequestsFromMapFunc(inventoryToClasses(c)),
			ctrlbuilder.WithPredicates(InventoryPredicate()))
}

// watchForInventories adds what the status of an inventory depends on.
func watchForInventories(c client.Client, b *ctrlbuilder.Builder) *ctrlbuilder.Builder {
	return b.
		Watches(
			&vmopv1.VirtualMachineClass{},
			handler.EnqueueRequestsFromMapFunc(classToInventories(c)),
			ctrlbuilder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(
			&vmopv1.VirtualMachineClassInventory{},
			handler.EnqueueRequestsFromMapFunc(storedResultToInventories(c)),
			ctrlbuilder.WithPredicates(InventoryPredicate())).
		Watches(
			&topologyv1.AvailabilityZone{},
			handler.EnqueueRequestsFromMapFunc(availabilityZoneToInventories(c)),
			ctrlbuilder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(
			&vimv1.ConfigTarget{},
			handler.EnqueueRequestsFromMapFunc(configTargetToInventories(c)),
			ctrlbuilder.WithPredicates(zoneDataOrDelete())).
		Watches(
			&vimv1.VirtualMachineConfigOptions{},
			handler.EnqueueRequestsFromMapFunc(configOptionsToInventories(c)),
			ctrlbuilder.WithPredicates(zoneDataOrDelete()))
}

// InventoryPredicate passes the events of an inventory that something else can
// depend on: an inventory that appears or is gone, a change of its spec or
// owners, and a change of the status when it holds the computed result of a
// class. Nothing reads the status of the other inventories.
func InventoryPredicate() predicate.Predicate {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			before, ok := e.ObjectOld.(*vmopv1.VirtualMachineClassInventory)
			if !ok {
				return false
			}
			after, ok := e.ObjectNew.(*vmopv1.VirtualMachineClassInventory)
			if !ok {
				return false
			}
			return before.Generation != after.Generation ||
				!apiequality.Semantic.DeepEqual(before.OwnerReferences, after.OwnerReferences) ||
				pkgvmclass.IsStored(after) &&
					!apiequality.Semantic.DeepEqual(before.Status, after.Status)
		},
	}
}

// zoneDataOrDelete passes the events of ZoneDataPredicate, and deletes, because
// the data is then not available anymore.
func zoneDataOrDelete() predicate.Predicate {
	return predicate.Or(ZoneDataPredicate(), predicate.Funcs{
		CreateFunc:  func(event.CreateEvent) bool { return false },
		UpdateFunc:  func(event.UpdateEvent) bool { return false },
		GenericFunc: func(event.GenericEvent) bool { return false },
	})
}

// toClassesIn maps an object to the classes of the namespace that namespace
// returns for it.
func toClassesIn(c client.Client, namespace func(client.Object) string) handler.MapFunc {
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		return classRequests(ctx, c, client.InNamespace(namespace(o)))
	}
}

// inventoryToClasses maps the inventory with the computed result of a class to
// that class and its copies, because the result decides their conditions. It
// maps any other inventory to the classes of its namespace, so that they create
// it again or repair it.
func inventoryToClasses(c client.Client) handler.MapFunc {
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		inv, ok := o.(*vmopv1.VirtualMachineClassInventory)
		if !ok {
			return nil
		}
		if pkgvmclass.IsStored(inv) {
			return classRequests(ctx, c,
				client.MatchingFields{pkgvmclass.ClassIDIndex: inv.Spec.ClassNames[0]})
		}
		return classRequests(ctx, c, client.InNamespace(inv.Namespace))
	}
}

// classToInventories maps a class to the inventories of its namespace that cover
// it.
func classToInventories(c client.Client) handler.MapFunc {
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		return toRequests(inventoriesOfClass(ctx, c, client.ObjectKeyFromObject(o)))
	}
}

// storedResultToInventories maps the inventory with the computed result of a
// class to the inventories that read it: the ones for the same zone that cover a
// copy of the class.
func storedResultToInventories(c client.Client) handler.MapFunc {
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		inv, ok := o.(*vmopv1.VirtualMachineClassInventory)
		if !ok || !pkgvmclass.IsStored(inv) {
			return nil
		}
		var out []vmopv1.VirtualMachineClassInventory
		for _, class := range classRequests(ctx, c,
			client.MatchingFields{pkgvmclass.ClassIDIndex: inv.Spec.ClassNames[0]}) {

			for _, i := range inventoriesOfClass(ctx, c, class.NamespacedName) {
				if i.Spec.Source == vmopv1.VirtualMachineClassInventorySourceInventory &&
					i.Spec.Zone == inv.Spec.Zone {

					out = append(out, i)
				}
			}
		}
		return toRequests(out)
	}
}

// availabilityZoneToInventories maps a zone to the inventories that are computed
// from its hardware.
func availabilityZoneToInventories(c client.Client) handler.MapFunc {
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		return toRequests(inventoriesOfZone(ctx, c, o.GetName()))
	}
}

// configTargetToInventories maps the ConfigTarget of a cluster to the inventories
// that are computed from the hardware of its zones.
func configTargetToInventories(c client.Client) handler.MapFunc {
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		var zones topologyv1.AvailabilityZoneList
		if err := c.List(ctx, &zones); err != nil {
			pkglog.FromContextOrDefault(ctx).Error(err, "failed to list availability zones")
			return nil
		}
		var out []vmopv1.VirtualMachineClassInventory
		for i := range zones.Items {
			if slices.Contains(clusterMoIDs(&zones.Items[i]), o.GetName()) {
				out = append(out, inventoriesOfZone(ctx, c, zones.Items[i].Name)...)
			}
		}
		return toRequests(out)
	}
}

// configOptionsToInventories maps the options of a hardware version to every
// inventory that is computed from the hardware, because each zone and class can
// use any version.
func configOptionsToInventories(c client.Client) handler.MapFunc {
	return func(ctx context.Context, _ client.Object) []reconcile.Request {
		return toRequests(inventoriesOfZone(ctx, c, pkgvmclass.AnyValue))
	}
}

// inventoriesOfClass returns the inventories that cover the class.
func inventoriesOfClass(
	ctx context.Context,
	c client.Client,
	class client.ObjectKey) []vmopv1.VirtualMachineClassInventory {

	list := func(value string) []vmopv1.VirtualMachineClassInventory {
		return listInventories(ctx, c,
			client.InNamespace(class.Namespace),
			client.MatchingFields{pkgvmclass.InventoryClassIndex: value})
	}
	return append(list(class.Name), list(pkgvmclass.AnyValue)...)
}

// inventoriesOfZone returns the inventories that are computed from the hardware
// of the zone, or of any zone for AnyValue.
func inventoriesOfZone(
	ctx context.Context,
	c client.Client,
	zone string) []vmopv1.VirtualMachineClassInventory {

	return listInventories(ctx, c, client.MatchingFields{pkgvmclass.InventoryZoneIndex: zone})
}

func listInventories(
	ctx context.Context,
	c client.Client,
	opts ...client.ListOption) []vmopv1.VirtualMachineClassInventory {

	var list vmopv1.VirtualMachineClassInventoryList
	if err := c.List(ctx, &list, opts...); err != nil {
		pkglog.FromContextOrDefault(ctx).Error(err, "failed to list VirtualMachineClassInventories")
		return nil
	}
	return list.Items
}

func toRequests(inventories []vmopv1.VirtualMachineClassInventory) []reconcile.Request {
	requests := make([]reconcile.Request, len(inventories))
	for i := range inventories {
		requests[i] = reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&inventories[i])}
	}
	return requests
}

func classRequests(
	ctx context.Context,
	c client.Client,
	opts ...client.ListOption) []reconcile.Request {

	var list vmopv1.VirtualMachineClassList
	if err := c.List(ctx, &list, opts...); err != nil {
		pkglog.FromContextOrDefault(ctx).Error(err, "failed to list VirtualMachineClasses")
		return nil
	}
	requests := make([]reconcile.Request, len(list.Items))
	for i := range list.Items {
		requests[i] = reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&list.Items[i])}
	}
	return requests
}
