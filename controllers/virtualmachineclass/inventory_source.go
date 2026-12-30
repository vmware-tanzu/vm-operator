// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass

import (
	"context"
	"fmt"
	"slices"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgvmclass "github.com/vmware-tanzu/vm-operator/pkg/vmclass"
)

// inventorySource says which inventories show a class: one for each zone, all
// with the same source and class names.
type inventorySource struct {
	namespace  string
	source     vmopv1.VirtualMachineClassInventorySource
	classNames []string
	zones      []sourceZone
}

// sourceZone is a zone that a class covers.
type sourceZone struct {
	// name is the name of the zone.
	name string

	// inventory is the name of the inventory for the zone.
	inventory string

	// labels are the labels of the inventory.
	labels map[string]string

	// owner is the object that the inventory is deleted with.
	owner client.Object
}

// sourceFor returns the inventories that show the class. This is the only place
// that decides by namespace:
//
//   - A class in the system namespace covers every availability zone. It has an
//     inventory of its own in each one, computed from the hardware.
//   - A class in any other namespace is a copy of a class in the system
//     namespace, and covers the zones of its namespace. Each zone has one
//     inventory for all the classes of the namespace, merged from what was
//     computed for the system classes.
//
// A zone that is being deleted is left out.
func sourceFor(
	ctx context.Context,
	c client.Client,
	class *vmopv1.VirtualMachineClass) (*inventorySource, error) {

	if class.Namespace == pkgcfg.FromContext(ctx).PodNamespace {
		src := &inventorySource{
			namespace:  class.Namespace,
			source:     vmopv1.VirtualMachineClassInventorySourceHardware,
			classNames: []string{class.Name},
		}
		var list topologyv1.AvailabilityZoneList
		if err := c.List(ctx, &list); err != nil {
			return nil, fmt.Errorf("failed to list availability zones: %w", err)
		}
		for i := range list.Items {
			if zone := &list.Items[i]; zone.DeletionTimestamp.IsZero() {
				src.zones = append(src.zones, sourceZone{
					name:      zone.Name,
					inventory: pkgvmclass.StoredInventoryName(class.Name, zone.Name),
					labels:    pkgvmclass.StoredInventoryLabels(class, zone.Name),
					owner:     class,
				})
			}
		}
		return src, nil
	}

	src := &inventorySource{
		namespace: class.Namespace,
		source:    vmopv1.VirtualMachineClassInventorySourceInventory,
	}
	var list topologyv1.ZoneList
	if err := c.List(ctx, &list, client.InNamespace(class.Namespace)); err != nil {
		return nil, fmt.Errorf("failed to list zones in %s: %w", class.Namespace, err)
	}
	for i := range list.Items {
		if zone := &list.Items[i]; zone.DeletionTimestamp.IsZero() {
			src.zones = append(src.zones, sourceZone{name: zone.Name, inventory: zone.Name, owner: zone})
		}
	}
	return src, nil
}

// apply creates or updates the inventory of each zone, and deletes the ones of
// zones that are gone.
func (s *inventorySource) apply(ctx context.Context, c client.Client) error {
	for _, zone := range s.zones {
		if err := pkgvmclass.ApplyInventory(ctx, c,
			client.ObjectKey{Namespace: s.namespace, Name: zone.inventory},
			vmopv1.VirtualMachineClassInventorySpec{
				Source:     s.source,
				Zone:       zone.name,
				ClassNames: s.classNames,
			},
			zone.labels,
			zone.owner); err != nil {
			return err
		}
	}

	var list vmopv1.VirtualMachineClassInventoryList
	if err := c.List(ctx, &list,
		client.InNamespace(s.namespace),
		client.MatchingFields{
			pkgvmclass.InventoryClassIndex: pkgvmclass.InventoryClassKeys(s.classNames)[0],
		}); err != nil {
		return fmt.Errorf("failed to list inventories in %s: %w", s.namespace, err)
	}
	for i := range list.Items {
		inv := &list.Items[i]
		if inv.Spec.Source != s.source ||
			!slices.Equal(inv.Spec.ClassNames, s.classNames) ||
			slices.ContainsFunc(s.zones, func(z sourceZone) bool { return z.name == inv.Spec.Zone }) {

			continue
		}
		if err := c.Delete(ctx, inv); client.IgnoreNotFound(err) != nil {
			return fmt.Errorf("failed to delete VirtualMachineClassInventory %s: %w",
				client.ObjectKeyFromObject(inv), err)
		}
	}
	return nil
}

// getSystemClass returns the class of the system namespace that the class was
// copied from, or the class itself when it is in the system namespace. It
// returns nil when there is none.
func getSystemClass(
	ctx context.Context,
	c client.Client,
	class *vmopv1.VirtualMachineClass) (*vmopv1.VirtualMachineClass, error) {

	key := client.ObjectKey{
		Namespace: pkgcfg.FromContext(ctx).PodNamespace,
		Name:      pkgvmclass.ClassID(class),
	}
	obj := &vmopv1.VirtualMachineClass{}
	if err := c.Get(ctx, key, obj); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get VirtualMachineClass %s: %w", key, err)
	}
	if !obj.DeletionTimestamp.IsZero() {
		return nil, nil
	}
	return obj, nil
}

// storedResult returns what was computed for a class of the system namespace in
// the zone. It returns nil when nothing was computed yet. An inventory that is
// left from a deleted class of the same name does not count.
func storedResult(
	ctx context.Context,
	c client.Client,
	systemClass *vmopv1.VirtualMachineClass,
	zone string) (*vmopv1.VirtualMachineClassInventoryStatus, error) {

	var list vmopv1.VirtualMachineClassInventoryList
	if err := c.List(ctx, &list,
		client.InNamespace(systemClass.Namespace),
		client.MatchingFields{
			pkgvmclass.StoredResultIndex: pkgvmclass.StoredResultKey(systemClass.Name, zone),
		}); err != nil {
		return nil, fmt.Errorf("failed to get the result of class %s in zone %s: %w",
			systemClass.Name, zone, err)
	}
	for i := range list.Items {
		inv := &list.Items[i]
		if metav1.IsControlledBy(inv, systemClass) && len(inv.Status.Conditions) > 0 {
			return &inv.Status, nil
		}
	}
	return nil, nil
}
