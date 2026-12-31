// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmclass

import (
	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

const (
	// ClassIDIndex indexes VirtualMachineClass objects by ClassID, to find the
	// class of the system namespace with an ID and its copies in every other
	// namespace.
	ClassIDIndex = "spec.externalID"

	// InventoryClassIndex indexes VirtualMachineClassInventory objects by the
	// names in spec.classNames, or by AnyValue when it is unset. Use it with a
	// namespace, because the names are of classes in the namespace.
	InventoryClassIndex = "spec.classNames"

	// InventoryZoneIndex indexes the inventories that are computed from the
	// hardware by spec.zone and by AnyValue.
	InventoryZoneIndex = "spec.zone"

	// StoredResultIndex indexes the inventories that hold the computed result of
	// one class by StoredResultKey.
	StoredResultIndex = "storedResult"

	// AnyValue is not a valid name, so it does not match a class or a zone.
	AnyValue = "*"
)

// Index is an index that the class and inventory controllers need.
type Index struct {
	Object client.Object
	Field  string
	Values client.IndexerFunc
}

// Indexes returns the indexes that the class and inventory controllers need.
func Indexes() []Index {
	inv := &vmopv1.VirtualMachineClassInventory{}
	return []Index{
		{&vmopv1.VirtualMachineClass{}, ClassIDIndex, func(o client.Object) []string {
			return []string{ClassID(o.(*vmopv1.VirtualMachineClass))}
		}},
		{inv, InventoryClassIndex, func(o client.Object) []string {
			return InventoryClassKeys(o.(*vmopv1.VirtualMachineClassInventory).Spec.ClassNames)
		}},
		{inv, InventoryZoneIndex, func(o client.Object) []string {
			spec := &o.(*vmopv1.VirtualMachineClassInventory).Spec
			if spec.Source != vmopv1.VirtualMachineClassInventorySourceHardware {
				return nil
			}
			return []string{spec.Zone, AnyValue}
		}},
		{inv, StoredResultIndex, func(o client.Object) []string {
			inv := o.(*vmopv1.VirtualMachineClassInventory)
			if !IsStored(inv) {
				return nil
			}
			return []string{StoredResultKey(inv.Spec.ClassNames[0], inv.Spec.Zone)}
		}},
	}
}

// InventoryClassKeys returns the values of InventoryClassIndex for the class
// names of an inventory.
func InventoryClassKeys(classNames []string) []string {
	if len(classNames) == 0 {
		return []string{AnyValue}
	}
	return classNames
}

// IsStored reports whether the inventory holds the computed result of one class,
// which other inventories and the class status read.
func IsStored(inv *vmopv1.VirtualMachineClassInventory) bool {
	return inv.Spec.Source == vmopv1.VirtualMachineClassInventorySourceHardware &&
		len(inv.Spec.ClassNames) == 1
}

// StoredResultKey returns the value of StoredResultIndex for a class and a zone.
// A name has no slash, so two different pairs never have the same key.
func StoredResultKey(className, zone string) string {
	return className + "/" + zone
}
