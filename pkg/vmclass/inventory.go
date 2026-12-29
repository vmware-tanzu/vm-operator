// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass

import (
	"context"
	"fmt"
	"slices"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrlutil "sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// ApplySystemInventory creates or updates the inventory of a class in the
// system namespace, and returns it. The class controls the inventory, so the
// inventory is deleted with the class.
func ApplySystemInventory(
	ctx context.Context,
	c client.Client,
	class *vmopv1.VirtualMachineClass,
	zones []Zone) (*vmopv1.VirtualMachineClassInventory, error) {

	inv := &vmopv1.VirtualMachineClassInventory{
		ObjectMeta: metav1.ObjectMeta{Namespace: class.Namespace, Name: class.Name},
	}
	err := applyInventory(ctx, c, inv,
		func() error {
			// The inventory can be left from a deleted class of the same name.
			inv.OwnerReferences = nil
			return ctrlutil.SetControllerReference(class, inv, c.Scheme())
		},
		func() {
			inv.Status.ClassNames = []string{class.Name}
			SetInventoryStatus(inv, &class.Spec, zones)
		})
	return inv, err
}

// ApplyNamespaceInventory creates or updates the inventory that merges the
// classes of a namespace, and returns it. Every class owns the inventory, so it
// is deleted with the last one. systemZones holds the zones of the system
// inventory of each class, by class name.
func ApplyNamespaceInventory(
	ctx context.Context,
	c client.Client,
	namespace string,
	classes []vmopv1.VirtualMachineClass,
	systemZones map[string][]vmopv1.VirtualMachineClassZoneStatus,
	zoneNames []string) (*vmopv1.VirtualMachineClassInventory, error) {

	inv := &vmopv1.VirtualMachineClassInventory{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: namespace},
	}

	names := make([]string, len(classes))
	classZones := make([]ClassZones, len(classes))
	byName := make(map[string]*vmopv1.VirtualMachineClass, len(classes))
	for i := range classes {
		name := classes[i].Name
		names[i] = name
		classZones[i] = ClassZones{Name: name, Zones: systemZones[name]}
		byName[name] = &classes[i]
	}
	// The order of a list is not stable, and must not cause a write.
	slices.Sort(names)

	err := applyInventory(ctx, c, inv,
		func() error {
			// Drop the classes that are gone, or were created again.
			inv.OwnerReferences = nil
			for _, name := range names {
				if err := ctrlutil.SetOwnerReference(byName[name], inv, c.Scheme()); err != nil {
					return err
				}
			}
			return nil
		},
		func() {
			inv.Status.ClassNames = names
			SetMergedInventoryStatus(inv, classZones, zoneNames)
		})
	return inv, err
}

// ClearInventory removes the status of the inventory with the given key, if there
// is one, because its classes are gone. The next class of the inventory uses it
// again. The owner references are not changed, because the garbage collector
// needs them to delete the inventory with its last class.
func ClearInventory(ctx context.Context, c client.Client, key client.ObjectKey) error {
	inv := &vmopv1.VirtualMachineClassInventory{}
	if err := c.Get(ctx, key, inv); err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("failed to get VirtualMachineClassInventory %s: %w", key, err)
	}

	empty := vmopv1.VirtualMachineClassInventoryStatus{}
	if !inv.DeletionTimestamp.IsZero() || apiequality.Semantic.DeepEqual(inv.Status, empty) {
		return nil
	}

	base := inv.DeepCopy()
	inv.Status = empty
	if err := c.Status().Patch(ctx, inv,
		client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); err != nil {

		if apierrors.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("failed to clear status of VirtualMachineClassInventory %s: %w", key, err)
	}
	return nil
}

// applyInventory creates or patches the inventory, and then its status, which
// is a subresource. It writes only what changed.
func applyInventory(
	ctx context.Context,
	c client.Client,
	inv *vmopv1.VirtualMachineClassInventory,
	setOwners func() error,
	setStatus func()) error {

	if _, err := ctrlutil.CreateOrPatch(ctx, c, inv, setOwners); err != nil {
		return fmt.Errorf("failed to create or patch VirtualMachineClassInventory %s/%s: %w",
			inv.Namespace, inv.Name, err)
	}

	base := inv.DeepCopy()
	setStatus()
	if apiequality.Semantic.DeepEqual(base.Status, inv.Status) {
		return nil
	}
	if err := c.Status().Patch(ctx, inv,
		client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); err != nil {

		return fmt.Errorf("failed to patch status of VirtualMachineClassInventory %s/%s: %w",
			inv.Namespace, inv.Name, err)
	}
	return nil
}
