// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass

import (
	"context"
	"fmt"
	"maps"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrlutil "sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
)

// StoredInventoryName returns the name of the inventory that holds the computed
// result of a class in a zone. The hash keeps two pairs apart that are the same
// when joined with a dash, such as a-b with c and a with b-c.
func StoredInventoryName(className, zone string) string {
	hash := pkgutil.XXHash64Hex(StoredResultKey(className, zone))
	name := className + "-" + zone
	if n := validation.DNS1123SubdomainMaxLength - len(hash) - 1; len(name) > n {
		// A part of the name cannot end with a dash or a dot.
		name = strings.TrimRight(name[:n], "-.")
	}
	return name + "-" + hash
}

// SetInventoryLabels sets the labels with the zone of the inventory and with each
// of the classes, and removes the labels of other classes. It keeps labels that
// have nothing to do with either. The labels are for other clients. The
// controllers use indexes, because two classes can have the same spec.name.
//
// A name that is not valid in a label is left out. That can be a zone with a name
// that is too long, or a class with no spec.name, whose object name is used
// instead and can be too long.
func SetInventoryLabels(inv *vmopv1.VirtualMachineClassInventory, classes []vmopv1.VirtualMachineClass) {
	labels := map[string]string{}
	for k, v := range inv.Labels {
		if !strings.HasPrefix(k, vmopv1.VirtualMachineClassInventoryClassLabelPrefix) {
			labels[k] = v
		}
	}
	if len(validation.IsValidLabelValue(inv.Spec.Zone)) == 0 {
		labels[corev1.LabelTopologyZone] = inv.Spec.Zone
	}
	for i := range classes {
		name := classes[i].Spec.Name
		if name == "" {
			name = classes[i].Name
		}
		key := vmopv1.VirtualMachineClassInventoryClassLabelPrefix + name
		if len(validation.IsQualifiedName(key)) == 0 {
			labels[key] = ""
		}
	}
	inv.Labels = labels
}

// PatchInventoryLabels sets the labels of the inventory, see SetInventoryLabels,
// and writes them when they changed.
func PatchInventoryLabels(
	ctx context.Context,
	c client.Client,
	inv *vmopv1.VirtualMachineClassInventory,
	classes []vmopv1.VirtualMachineClass) error {

	base := inv.DeepCopy()
	SetInventoryLabels(inv, classes)
	if maps.Equal(base.Labels, inv.Labels) {
		return nil
	}
	if err := c.Patch(ctx, inv, client.MergeFrom(base)); client.IgnoreNotFound(err) != nil {
		return fmt.Errorf("failed to patch labels of VirtualMachineClassInventory %s: %w",
			client.ObjectKeyFromObject(inv), err)
	}
	return nil
}

// ApplyInventory creates the inventory, or sets its spec and owner to the given
// ones. It does not write the labels and the status. The owner is the only one, so
// the inventory is deleted with it.
//
// An inventory with another owner is left from a deleted object of the same name.
// It is replaced and not changed, because its status describes that object: a
// class that is created again has the same generation, so the old result would
// look current.
func ApplyInventory(
	ctx context.Context,
	c client.Client,
	key client.ObjectKey,
	spec vmopv1.VirtualMachineClassInventorySpec,
	owner client.Object) error {

	inv := &vmopv1.VirtualMachineClassInventory{
		ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name},
	}
	mutate := func() error {
		inv.Spec = *spec.DeepCopy()
		inv.OwnerReferences = nil
		return ctrlutil.SetControllerReference(owner, inv, c.Scheme(),
			ctrlutil.WithBlockOwnerDeletion(false))
	}

	var old vmopv1.VirtualMachineClassInventory
	err := c.Get(ctx, key, &old)
	if client.IgnoreNotFound(err) != nil {
		return fmt.Errorf("failed to get VirtualMachineClassInventory %s: %w", key, err)
	}
	if err == nil && !metav1.IsControlledBy(&old, owner) {
		// The cache can be stale, so only delete the object that was read.
		if err := c.Delete(ctx, &old, client.Preconditions{UID: &old.UID}); client.IgnoreNotFound(err) != nil {
			return fmt.Errorf("failed to delete VirtualMachineClassInventory %s: %w", key, err)
		}
		// Do not read it again, because the cache can still have the old one.
		if err := mutate(); err != nil {
			return fmt.Errorf("failed to set the owner of VirtualMachineClassInventory %s: %w", key, err)
		}
		if err := c.Create(ctx, inv); err != nil {
			return fmt.Errorf("failed to create VirtualMachineClassInventory %s: %w", key, err)
		}
		return nil
	}

	if _, err := ctrlutil.CreateOrPatch(ctx, c, inv, mutate); err != nil {
		return fmt.Errorf("failed to create or patch VirtualMachineClassInventory %s: %w", key, err)
	}
	return nil
}

// PatchInventoryStatus sets the status of the inventory with mutate, and writes
// it when it changed.
func PatchInventoryStatus(
	ctx context.Context,
	c client.Client,
	inv *vmopv1.VirtualMachineClassInventory,
	mutate func()) error {

	base := inv.DeepCopy()
	mutate()
	if apiequality.Semantic.DeepEqual(base.Status, inv.Status) {
		return nil
	}
	if err := c.Status().Patch(ctx, inv,
		client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); err != nil {

		// The inventory was deleted while its status was computed.
		if apierrors.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("failed to patch status of VirtualMachineClassInventory %s: %w",
			client.ObjectKeyFromObject(inv), err)
	}
	return nil
}
