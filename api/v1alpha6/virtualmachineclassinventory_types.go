// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// VirtualMachineClassInventoryStatus defines what VMs of the classes of an
// inventory can get.
type VirtualMachineClassInventoryStatus struct {
	// ObservedGeneration is the generation of the inventory the status
	// describes.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// ClassNames lists the names of the VirtualMachineClass objects, in the
	// namespace of the inventory, that zones covers.
	// If unset, the inventory has not been evaluated yet, or its classes are
	// gone.
	// +optional
	// +listType=set
	ClassNames []string `json:"classNames,omitempty"`

	// Conditions describes the observed conditions of the inventory:
	// VirtualMachineClassReady, which is True when there is at least one zone
	// and every zone is ready.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// TODO: Raise MaxItems once the CEL cost of the reused spec types is
	// bounded. The rules of ResourceQuantityRange parse int-or-string values
	// with no maxLength, so the API server prices each parse at the request
	// size limit. With 8 or more zones, the total cost of the CRD's rules
	// exceeds the budget. An option is to add maxLength to the quantity fields
	// after controller-gen runs.

	// Zones describes what a VM of the classes can get in each zone: every zone
	// for an inventory in the system namespace, and the zones of the namespace
	// for any other inventory.
	// +optional
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MaxItems=6
	Zones []VirtualMachineClassZoneStatus `json:"zones,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Namespaced,shortName=vmclassinv
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Classes",type="string",JSONPath=".status.classNames"
// +kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.conditions[?(@.type=='VirtualMachineClassReady')].status"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// VirtualMachineClassInventory shows what VMs can get from one or more
// VirtualMachineClass objects in each zone. VM Operator creates and updates
// inventories; do not edit them. An inventory has no spec, because there is
// nothing for a user to set.
//
// In the system namespace there is one inventory for each class, with the name
// of the class. It holds the policy of the class clamped to the hardware of
// each zone. In any other namespace with classes there is one inventory, with
// the name of the namespace. It merges the system inventories of the classes
// that are in the namespace, for the zones of the namespace. A class of the
// namespace has the inventory with the name in its spec.externalID.
//
// The merged policy of a zone covers what at least one class permits: the
// smallest min and the largest max, the union of the allowed values, and a true
// boolean default when any class has one. Any other default is only set when
// every class that has the field has the same one. A field that a class omits
// does not change the result for the other classes, except that a list then has
// no min count and an enum is not required, because a VM of that class can leave
// the field unset.
//
// An inventory is display only. A merged policy can include values that no
// single class permits, so a VM is always checked against the class it names.
type VirtualMachineClassInventory struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Status VirtualMachineClassInventoryStatus `json:"status,omitempty"`
}

// GetConditions returns the conditions of the inventory.
func (i *VirtualMachineClassInventory) GetConditions() []metav1.Condition {
	return i.Status.Conditions
}

// SetConditions sets the conditions of the inventory.
func (i *VirtualMachineClassInventory) SetConditions(conditions []metav1.Condition) {
	i.Status.Conditions = conditions
}

// +kubebuilder:object:root=true

// VirtualMachineClassInventoryList contains a list of
// VirtualMachineClassInventory.
type VirtualMachineClassInventoryList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []VirtualMachineClassInventory `json:"items"`
}

func init() {
	objectTypes = append(objectTypes, &VirtualMachineClassInventory{}, &VirtualMachineClassInventoryList{})
}
