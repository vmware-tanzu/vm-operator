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
	return withHash(className+"-"+zone, StoredResultKey(className, zone), validation.DNS1123SubdomainMaxLength)
}

// StoredInventoryLabels returns the labels of the inventory that holds the
// computed result of a class in a zone. Other clients use them to find it. The
// controllers use StoredResultIndex, because a label value can be cut.
func StoredInventoryLabels(className, zone string) map[string]string {
	return map[string]string{
		vmopv1.VirtualMachineClassInventoryClassIDLabel: labelValue(className),
		corev1.LabelTopologyZone:                        labelValue(zone),
	}
}

// labelValue returns the name, or a cut name with a hash when it is too long for
// a label.
func labelValue(name string) string {
	if len(name) <= validation.LabelValueMaxLength {
		return name
	}
	return withHash(name, name, validation.LabelValueMaxLength)
}

// withHash returns s with a hash of key at the end. It cuts s so that the result
// has at most maxLen characters.
func withHash(s, key string, maxLen int) string {
	hash := pkgutil.XXHash64Hex(key)
	if n := maxLen - len(hash) - 1; len(s) > n {
		// A part of a name cannot end with a dash or a dot.
		s = strings.TrimRight(s[:n], "-.")
	}
	return s + "-" + hash
}

// ApplyInventory creates the inventory, or sets its spec and owner to the given
// ones, and the labels of an inventory that holds the computed result of a class.
// It does not write the status. The owner controls the inventory, so the
// inventory is deleted with it.
func ApplyInventory(
	ctx context.Context,
	c client.Client,
	key client.ObjectKey,
	spec vmopv1.VirtualMachineClassInventorySpec,
	owner client.Object) error {

	inv := &vmopv1.VirtualMachineClassInventory{
		ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name},
	}
	if _, err := ctrlutil.CreateOrPatch(ctx, c, inv, func() error {
		inv.Spec = *spec.DeepCopy()
		if IsStored(inv) {
			if inv.Labels == nil {
				inv.Labels = map[string]string{}
			}
			maps.Copy(inv.Labels, StoredInventoryLabels(spec.ClassNames[0], spec.Zone))
		}
		// The inventory can be left from a deleted owner of the same name.
		inv.OwnerReferences = nil
		return ctrlutil.SetControllerReference(owner, inv, c.Scheme(),
			ctrlutil.WithBlockOwnerDeletion(false))
	}); err != nil {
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
