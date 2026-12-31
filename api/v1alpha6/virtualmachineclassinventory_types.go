// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// VirtualMachineClassInventoryClassLabelPrefix is the prefix of the labels that
// name the classes that an inventory covers. There is one label for each class,
// with the name of the class object after the prefix and an empty value. Use
// VirtualMachineClassInventoryClassLabel to get the key, because a long name is
// shortened. An inventory also has the label topology.kubernetes.io/zone.
const VirtualMachineClassInventoryClassLabelPrefix = "class." + GroupName + "/"

// VirtualMachineClassInventorySource is where the values of an inventory come
// from.
// +kubebuilder:validation:Enum=Hardware;Inventory
type VirtualMachineClassInventorySource string

const (
	// VirtualMachineClassInventorySourceHardware computes the inventory from
	// the classes and the hardware of the zone.
	VirtualMachineClassInventorySourceHardware VirtualMachineClassInventorySource = "Hardware"

	// VirtualMachineClassInventorySourceInventory reads what was already
	// computed for each class, from the inventories in the system namespace.
	VirtualMachineClassInventorySourceInventory VirtualMachineClassInventorySource = "Inventory"
)

// VirtualMachineClassInventorySpec says which classes and which zone an
// inventory covers. Only VM Operator sets it.
type VirtualMachineClassInventorySpec struct {
	// Source is where the values of the inventory come from: Hardware or
	// Inventory.
	// +required
	Source VirtualMachineClassInventorySource `json:"source"`

	// Zone is the name of the zone that the inventory covers. It has 1 to 253
	// characters.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Zone string `json:"zone"`

	// ClassNames lists the names of the VirtualMachineClass objects, in the
	// namespace of the inventory, that the inventory covers. The list holds at
	// most 256 unique names. The policies of more than one class are merged. A
	// class whose spec.zones does not have the zone is left out.
	// If unset, the inventory covers every class in its namespace, including
	// classes that are added later.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=256
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=253
	ClassNames []string `json:"classNames,omitempty"`
}

// VirtualMachineClassInventoryStatus is what a VM of the classes of an inventory
// can get in the zone of the inventory. Each section has the same form as in
// the class spec, except the device lists (see VirtualMachineClassZoneHardware),
// and holds the resolved policy: the class spec clamped to the zone's hardware. An
// inventory of several classes holds the merged policy of the classes (see
// VirtualMachineClassInventory).
//
// The status has every field that a VM can set, with the limits of the class and
// the zone. A field with no limit is empty ({}). This includes the fields that a
// class does not list when its unlistedFieldPolicy is Allow. The exceptions are
// advanced.extraConfig, which is never shown, and a field that only has a default,
// which is shown when the class sets the default.
//
// A field is omitted when the class does not list it and its unlistedFieldPolicy
// is Deny, so a VM cannot set it. It is also omitted when its resolved policy is
// not valid, for example when the zone's hardware excludes the class default. In
// that case the VirtualMachineClassCompatible condition is False with the reason
// NotCompliant. The status never keeps an earlier value for an omitted field.
// hardware.version is shown even when the class does not list it, because a VM
// always has one.
//
// An allowed list never has a denied value, so a denied list is empty in status
// when there is an allowed list. Only advanced.pnumaNodeAffinity can have a denied
// list: when the zone's NUMA nodes are not known and a class has no allowed list,
// there is nothing to take the denied values out of.
type VirtualMachineClassInventoryStatus struct {
	// ObservedGeneration is the generation of the inventory the status
	// describes.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// ClassGeneration is the generation of the class that the status describes.
	// It is lower than the generation of the class until a change of the class
	// is evaluated.
	// If unset, the inventory has not been evaluated yet, its class is gone, or it
	// does not compute a single class from the hardware.
	// +optional
	ClassGeneration int64 `json:"classGeneration,omitempty"`

	// ClassNames lists the names of the VirtualMachineClass objects that the
	// status describes. It includes a class that has the zone but is not
	// available there. The message of the VirtualMachineClassReady condition
	// names that class.
	// If unset, the inventory has not been evaluated yet, or its classes are
	// gone.
	// +optional
	// +listType=set
	ClassNames []string `json:"classNames,omitempty"`

	// Conditions describes the observed conditions of the classes in the zone:
	// VirtualMachineClassReady (at least one class is available in the zone) and
	// VirtualMachineClassCompatible (a VM gets what each available class asks
	// for). VirtualMachineClassCompatible is not set when no class is available
	// in the zone. The conditions are display only.
	// If unset, the inventory has not been evaluated yet, or its classes are
	// gone.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// Hardware describes the resolved virtual hardware policy.
	// If unset, a VM cannot set this section, or its resolved policy is not
	// valid in the zone.
	// +optional
	Hardware *VirtualMachineClassZoneHardware `json:"hardware,omitempty"`

	// Network describes the resolved network policy.
	// If unset, a VM cannot set this section, or its resolved policy is not
	// valid in the zone.
	// +optional
	Network *VirtualMachineClassNetwork `json:"network,omitempty"`

	// CPU is the resolved guest-visible vCPU count policy.
	// If unset, a VM cannot set this section, or its resolved policy is not
	// valid in the zone.
	// +optional
	CPU *IntRange `json:"cpu,omitempty"`

	// Memory is the resolved guest-visible memory policy, in bytes.
	// If unset, a VM cannot set this section, or its resolved policy is not
	// valid in the zone.
	// +optional
	Memory *ResourceQuantityRange `json:"memory,omitempty"`

	// Resources describes the resolved reservation and limit policy.
	// If unset, a VM cannot set this section, or its resolved policy is not
	// valid in the zone.
	// +optional
	Resources *VirtualMachineClassResources `json:"resources,omitempty"`

	// Advanced describes the resolved advanced VM configuration policy.
	// If unset, a VM cannot set this section, or its resolved policy is not
	// valid in the zone.
	// +optional
	Advanced *VirtualMachineClassZoneAdvancedPolicy `json:"advanced,omitempty"`

	// CPUAdvanced describes the resolved advanced CPU policy.
	// If unset, a VM cannot set this section, or its resolved policy is not
	// valid in the zone.
	// +optional
	CPUAdvanced *VirtualMachineClassCPUAdvancedPolicy `json:"cpuAdvanced,omitempty"`

	// MemoryAdvanced describes the resolved advanced memory policy.
	// If unset, a VM cannot set this section, or its resolved policy is not
	// valid in the zone.
	// +optional
	MemoryAdvanced *VirtualMachineClassMemoryAdvancedPolicy `json:"memoryAdvanced,omitempty"`

	// BootOptions describes the boot option defaults.
	// If unset, no class supplies boot option defaults.
	// +optional
	BootOptions *VirtualMachineClassBootOptionsPolicy `json:"bootOptions,omitempty"`

	// ReservedProfileName is the resolved reservation profile policy.
	// If unset, a VM cannot set this section, or its resolved policy is not
	// valid in the zone.
	// +optional
	ReservedProfileName *EnumPolicy `json:"reservedProfileName,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Namespaced,shortName=vmclassinv
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Zone",type="string",JSONPath=".spec.zone"
// +kubebuilder:printcolumn:name="Classes",type="string",JSONPath=".status.classNames"
// +kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.conditions[?(@.type=='VirtualMachineClassReady')].status"
// +kubebuilder:printcolumn:name="Compatible",type="string",JSONPath=".status.conditions[?(@.type=='VirtualMachineClassCompatible')].status"
// +kubebuilder:printcolumn:name="Source",type="string",priority=1,JSONPath=".spec.source"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// VirtualMachineClassInventory shows what VMs can get from one or more
// VirtualMachineClass objects in one zone. VM Operator creates and updates
// inventories; do not edit them.
//
// In the system namespace there is one inventory for each class in each of its
// zones. It holds the policy of the class clamped to the hardware of the zone. In
// any other namespace with classes there is one inventory for each zone of the
// namespace, with the name of the zone. It merges what the system inventories
// have for the classes of the namespace that have the zone. A class of the
// namespace is a copy of the system class with the name in its spec.externalID. A
// class has the zones in its spec.zones, or every zone when that is unset.
//
// Each inventory has the label topology.kubernetes.io/zone, and one label for each
// class that it covers: class.vmoperator.vmware.com/ followed by the
// metadata.name of the class, with an empty value. In the system namespace that
// name is the id of the class, so the system inventories of a class are the ones
// with the label for its spec.externalID. From a name with more than 63 characters
// only the first 46 are used, without any "-" or "." at their end, and then a "-"
// and the first 16 hexadecimal digits of the SHA-256 hash of the full name.
//
// The merged policy covers what at least one class permits: the smallest min, the
// largest max, and the union of the allowed values. A default is only set when
// every class that is available in the zone has the same one. A class whose VMs
// cannot set a field does not change what the other classes permit. The field then
// has no default, a list has no min count, and an enum is not required, because a
// VM of that class leaves the field unset.
//
// An inventory is display only. A merged policy can include values that no
// single class permits, so a VM is always checked against the class it names.
type VirtualMachineClassInventory struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   VirtualMachineClassInventorySpec   `json:"spec,omitempty"`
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
