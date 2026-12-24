// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"encoding/json"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Documentation convention: the field comments on the VirtualMachineClass types
// become the public vAPI reference docs. Every optional field reachable from
// VirtualMachineClassSpec, except controllerName and reservedSlots, has a
// sentence that starts with "If unset, " and describes what happens when the
// field is omitted. The test in config/crd enforces this against the generated
// CRD.

// InstanceStorage provides information used to configure instance
// storage volumes for a VirtualMachine.
type InstanceStorage struct {
	// StorageClass is the name of the storage class that provides the instance
	// storage volumes, independent of the storage class of the VM's other
	// volumes. Use a storage class that is available in the namespace of the
	// class, and set it whenever volumes is set.
	// If unset, the instance storage volumes cannot be provisioned.
	StorageClass string `json:"storageClass,omitempty"`

	// Volumes describes the instance storage volumes each VM of the class gets
	// when it is created. Later changes to this list do not affect existing VMs.
	// If unset, no instance storage volumes are created.
	Volumes []InstanceStorageVolume `json:"volumes,omitempty"`
}

// InstanceStorageVolume contains information required to create an
// instance storage volume on a VirtualMachine.
type InstanceStorageVolume struct {
	// Size is the capacity of the instance storage volume, as a quantity
	// string such as "256Gi".
	Size resource.Quantity `json:"size"`
}

// VirtualMachineClassHardware describes hardware presets and constraints for a
// class.
type VirtualMachineClassHardware struct {
	// VGPUs describes the vGPU devices a VM gets by default and the vGPU
	// devices a VM may have.
	// If unset, no vGPU devices are added, and unlistedFieldPolicy decides
	// whether a VM may have any.
	// +optional
	VGPUs *VGPUDeviceListPolicy `json:"vGPUs,omitempty"`

	// DynamicDirectPathIODevices describes the Dynamic DirectPath I/O devices a
	// VM gets by default and the devices a VM may have.
	// If unset, no Dynamic DirectPath I/O devices are added, and
	// unlistedFieldPolicy decides whether a VM may have any.
	// +optional
	DynamicDirectPathIODevices *DynamicDirectPathIODeviceListPolicy `json:"dynamicDirectPathIODevices,omitempty"`

	// InstanceStorage describes the instance storage volumes a VM gets by
	// default.
	// If unset, the class configures no instance storage.
	// +optional
	InstanceStorage *InstanceStoragePolicy `json:"instanceStorage,omitempty"`

	// Version bounds the virtual hardware version of a VM of this class. The
	// default is the version the class supplies and the bounds limit the
	// hardware version a VM may request. The default, minimum and maximum are
	// each at least 1. An empty object lists the field and allows any version.
	// If unset, the class lists no hardware version, so it supplies no default
	// and unlistedFieldPolicy decides whether a VM may choose one.
	// +optional
	// +kubebuilder:validation:XValidation:rule="(!has(self.min) || self.min >= 1) && (!has(self.max) || self.max >= 1) && (!has(self.default) || self.default >= 1)",message="hardware version must be at least 1"
	Version *IntRange `json:"version,omitempty"`
}

// VirtualMachineClassNetwork describes network presets and constraints for a
// class.
type VirtualMachineClassNetwork struct {
	// Interfaces describes the network interfaces a VM gets by default and how
	// many a VM may have.
	// If unset, the class supplies no default network interfaces, and
	// unlistedFieldPolicy decides whether a VM may set its own.
	// +optional
	Interfaces *NetworkInterfaceListPolicy `json:"interfaces,omitempty"`
}

// VirtualMachineClassResourceSpec describes CPU frequency and memory value
// ranges for requests or limits.
type VirtualMachineClassResourceSpec struct {
	// CPUFrequency is the host CPU capacity a VM reserves or is limited to; it is
	// not a count of vCPUs. Each value is a whole number of MHz, or a number of
	// GHz with up to three decimal places, for example "200MHz" or "2.4GHz". The
	// unit is required and case-sensitive, and a value has at most 20 characters.
	// If unset, no CPU reservation (under requests) or CPU limit (under
	// limits) comes from the class.
	// +optional
	CPUFrequency *CPUFrequencyRange `json:"cpuFrequency,omitempty"`

	// Memory is the amount of memory a VM reserves or is limited to, as a
	// quantity string measured in bytes, such as "4Gi".
	// If unset, no memory reservation (under requests) or memory limit (under
	// limits) comes from the class.
	// +optional
	Memory *ResourceQuantityRange `json:"memory,omitempty"`
}

// +kubebuilder:validation:XValidation:rule="!has(self.requests) || !has(self.limits) || !has(self.requests.cpuFrequency) || !has(self.limits.cpuFrequency) || !has(self.requests.cpuFrequency.default) || !has(self.limits.cpuFrequency.default) || quantity(self.requests.cpuFrequency.default.replace('Hz', '')).compareTo(quantity(self.limits.cpuFrequency.default.replace('Hz', ''))) <= 0",message="the CPU request default must not exceed the CPU limit default"
// +kubebuilder:validation:XValidation:rule="!self.?requests.?memory.?default.hasValue() || !self.?limits.?memory.?default.hasValue() || quantity(string(self.requests.memory.default)).compareTo(quantity(string(self.limits.memory.default))) <= 0",message="the memory request default must not exceed the memory limit default"

// VirtualMachineClassResources describes reservations and limits.
type VirtualMachineClassResources struct {
	// +kubebuilder:validation:XValidation:rule="[?self.?memory.?min, ?self.?memory.?max, ?self.?memory.?default].all(q, quantity(string(q)).compareTo(quantity('0')) >= 0)",message="requests must not be negative"
	// +kubebuilder:validation:XValidation:rule="[?self.?memory.?default].all(q, quantity(string(q)).compareTo(quantity('0')) > 0)",message="a request default must be greater than 0; leave the request unset for no reservation"
	// +kubebuilder:validation:XValidation:rule="!has(self.cpuFrequency) || !has(self.cpuFrequency.default) || quantity(self.cpuFrequency.default.replace('Hz', '')).compareTo(quantity('0')) > 0",message="a request default must be greater than 0; leave the request unset for no reservation"
	// Requests describes CPU and memory reservations. No value may be negative,
	// and a request default must be greater than 0 and must not exceed the limit
	// default of the same resource; leave a request unset for no reservation from
	// the class. A min of 0 lets a VM reserve anything from nothing up to max.
	// If unset, the class requests no CPU or memory reservation.
	// +optional
	Requests VirtualMachineClassResourceSpec `json:"requests,omitempty"`

	// +kubebuilder:validation:XValidation:rule="[?self.?memory.?min, ?self.?memory.?max, ?self.?memory.?default].all(q, quantity(string(q)).compareTo(quantity('0')) > 0)",message="limits must be greater than 0"
	// +kubebuilder:validation:XValidation:rule="!has(self.cpuFrequency) || ((!has(self.cpuFrequency.min) || quantity(self.cpuFrequency.min.replace('Hz', '')).compareTo(quantity('0')) > 0) && (!has(self.cpuFrequency.max) || quantity(self.cpuFrequency.max.replace('Hz', '')).compareTo(quantity('0')) > 0) && (!has(self.cpuFrequency.default) || quantity(self.cpuFrequency.default.replace('Hz', '')).compareTo(quantity('0')) > 0))",message="limits must be greater than 0"
	// Limits describes CPU and memory limits. Every value must be greater than 0;
	// leave a limit unset for unlimited. A limit without a default is unlimited,
	// and a limit without a max lets a VM choose any limit, including unlimited.
	// If unset, the class sets no CPU or memory limit.
	// +optional
	Limits VirtualMachineClassResourceSpec `json:"limits,omitempty"`

	// Shares describes the CPU and memory shares, which decide how a VM competes
	// for a resource under contention.
	// If unset, the class lists no shares policy, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set shares.
	// +optional
	Shares *VirtualMachineClassResourceShares `json:"shares,omitempty"`
}

// VirtualMachineClassParentReference refers to the parent of a
// VirtualMachineClass.
type VirtualMachineClassParentReference struct {
	// Name is the id of the parent class. The parent is always looked up in the
	// system namespace, also for a copy of the child class in another namespace.
	// It is a DNS subdomain of 1 to 200 characters: lowercase letters, digits,
	// "-" and ".", where each part between dots starts and ends with a letter or
	// digit.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`
	Name string `json:"name"`
}

// VirtualMachineClassSpec defines the desired state of VirtualMachineClass.
// The vNUMA node count must be consistent with the CPU size and the cores per
// socket.
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.externalID) || size(oldSelf.externalID) == 0 || (has(self.externalID) && self.externalID == oldSelf.externalID)",messageExpression="'spec.externalID is immutable once set (current value ' + oldSelf.externalID + ')'"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.name) || size(oldSelf.name) == 0 || (has(self.name) && self.name == oldSelf.name)",messageExpression="'spec.name is immutable once set (current value ' + oldSelf.name + ')'"
type VirtualMachineClassSpec struct {
	// +optional

	// ExternalID is the class's id, which clients use to address it across
	// Supervisors and namespaces. In the system namespace it equals
	// metadata.name; a copy of the class in another namespace carries the id of
	// the class it was copied from. It is a DNS subdomain of at most 200
	// characters: lowercase letters, digits, "-" and ".", where each part
	// between dots starts and ends with a letter or digit. It cannot be changed
	// once set.
	// If unset, it is set to metadata.name.
	// +kubebuilder:validation:MaxLength=200
	// +kubebuilder:validation:Pattern=`^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$`
	ExternalID string `json:"externalID,omitempty"`

	// +optional

	// Name is the class's user-facing name, which a VM uses to reference the
	// class. In a namespace other than the system namespace it is the name the
	// class is created with; in the system namespace it is the name that copies of
	// the class get, and it need not be unique there. It is a DNS subdomain of at
	// most 63 characters: lowercase letters, digits, "-" and ".", where each
	// part between dots starts and ends with a letter or digit. It cannot be
	// changed once set. It must be set when the class's id is longer than 63
	// characters.
	// If unset, it is set to the name the class is created with, which in the
	// system namespace is the class's id.
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*)?$`
	Name string `json:"name,omitempty"`

	// +optional

	// Zones lists the names of the zones in which the class is available. The
	// list holds at most 64 unique names. Each name is a DNS subdomain of at
	// most 253 characters: lowercase letters, digits, "-" and ".", where each
	// part between dots starts and ends with a letter or digit.
	// If unset, the class is available in every zone of its namespace,
	// including zones that are added later. An empty list makes the class
	// available in no zone.
	// +listType=set
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=253
	// +kubebuilder:validation:items:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`
	Zones *[]string `json:"zones,omitempty"`

	// +optional

	// ControllerName describes the name of the controller responsible for
	// reconciling VirtualMachine resources that are realized from this
	// VirtualMachineClass.
	//
	// When omitted, controllers reconciling VirtualMachine resources determine
	// the default controller name from the environment variable
	// DEFAULT_VM_CLASS_CONTROLLER_NAME. If this environment variable is not
	// defined or empty, it defaults to vmoperator.vmware.com/vsphere.
	//
	// Once a non-empty value is assigned to this field, attempts to set this
	// field to an empty value will be silently ignored.
	ControllerName string `json:"controllerName,omitempty"`

	// +optional

	// UnlistedFieldPolicy describes what a VM of this class may do with a
	// field the class does not list. Deny requires the VM to leave such a
	// field unset, and Allow lets the VM set it within the bounds of what the
	// zone's vSphere environment reports as supported. If unset, Deny is
	// used.
	UnlistedFieldPolicy UnlistedFieldPolicy `json:"unlistedFieldPolicy,omitempty"`

	// +optional

	// ParentClassRefs refers to the parent class that this class narrows. It
	// holds at most one entry, a chain of parent classes must not lead back to
	// this class, and a class with a parent must not set configSpec.
	// If unset, the class has no parent.
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=1
	ParentClassRefs []VirtualMachineClassParentReference `json:"parentClassRefs,omitempty"`

	// +optional

	// Hardware describes the virtual hardware presets and constraints of the
	// class.
	// If unset, the class lists no hardware presets or constraints, and
	// unlistedFieldPolicy decides which hardware settings a VM may set.
	Hardware VirtualMachineClassHardware `json:"hardware,omitempty"`

	// +optional

	// Network describes the network presets and constraints of the class.
	// If unset, the class lists no network presets or constraints, and
	// unlistedFieldPolicy decides which network settings a VM may set.
	Network VirtualMachineClassNetwork `json:"network,omitempty"`

	// +optional
	// +kubebuilder:validation:XValidation:rule="[?self.?min, ?self.?max, ?self.?default].all(q, quantity(string(q)).isInteger() && quantity(string(q)).asInteger() >= 1 && quantity(string(q)).asInteger() <= 2147483647)",message="CPU must be a whole number of vCPUs between 1 and 2147483647"

	// CPU is the guest-visible vCPU count. The default, minimum and maximum are
	// quantity strings holding a whole number from 1 to 2147483647, such as "4".
	// If unset, the class supplies no default vCPU count, and
	// unlistedFieldPolicy decides whether a VM may set one.
	CPU *ResourceQuantityRange `json:"cpu,omitempty"`

	// +optional
	// +kubebuilder:validation:XValidation:rule="[?self.?min, ?self.?max, ?self.?default].all(q, quantity(string(q)).isInteger() && quantity(string(q)).asInteger() >= 4194304 && quantity(string(q)).asInteger() % 4194304 == 0)",message="memory must be a multiple of 4Mi and at least 4Mi"

	// Memory is the guest-visible memory, in bytes. The default, minimum and
	// maximum are quantity strings such as "4Gi", and each must be at least 4 MiB
	// and a multiple of 4 MiB.
	// If unset, the class supplies no default memory size, and
	// unlistedFieldPolicy decides whether a VM may set one.
	Memory *ResourceQuantityRange `json:"memory,omitempty"`

	// +optional

	// Resources describes reservations and limits.
	// If unset, the class requests no CPU or memory reservation and sets no
	// CPU or memory limit.
	Resources VirtualMachineClassResources `json:"resources,omitempty"`

	// Advanced describes advanced VM configuration policies.
	// If unset, the class lists no advanced configuration policies, and
	// unlistedFieldPolicy decides which advanced settings a VM may set.
	// +optional
	Advanced *VirtualMachineClassAdvancedPolicy `json:"advanced,omitempty"`

	// CPUAdvanced describes advanced CPU presets and policies.
	// If unset, the class lists no advanced CPU policies, and
	// unlistedFieldPolicy decides which advanced CPU settings a VM may set.
	// +optional
	CPUAdvanced *VirtualMachineClassCPUAdvancedPolicy `json:"cpuAdvanced,omitempty"`
	// MemoryAdvanced describes advanced memory presets and policies.
	// If unset, the class lists no advanced memory policies, and
	// unlistedFieldPolicy decides which advanced memory settings a VM may set.
	// +optional
	MemoryAdvanced *VirtualMachineClassMemoryAdvancedPolicy `json:"memoryAdvanced,omitempty"`

	// BootOptions describes the boot option defaults of the class. A
	// bootRetryDelay default requires a bootRetry default of Enabled.
	// If unset, the class supplies no boot option defaults.
	// +optional
	BootOptions *VirtualMachineClassBootOptionsPolicy `json:"bootOptions,omitempty"`

	// +optional

	// Description is a free-form description of the class.
	// If unset, the class has no description.
	Description string `json:"description,omitempty"`

	// +optional
	// +kubebuilder:validation:Schemaless
	// +kubebuilder:validation:Type=object
	// +kubebuilder:pruning:PreserveUnknownFields

	// ConfigSpec describes additional configuration information for a
	// VirtualMachine. Its contents are a JSON object in the form of the
	// vSphere VirtualMachineConfigSpec data object, marshaled to JSON using the
	// discriminator field "_typeName" to preserve type information. Use it
	// only for settings that have no typed field in this class. A value that a
	// typed field of cpuAdvanced, memoryAdvanced or advanced can express must be
	// set in that field: here it is rejected, or removed when the typed field has
	// a default.
	// If unset, no additional configuration is applied from the class.
	ConfigSpec json.RawMessage `json:"configSpec,omitempty"`

	// +optional

	// ReservedProfileName selects the reservation profile for the class.
	// A default requires an explicit list of allowed profile names. When required
	// is true, default must be set to a non-empty value, and allowed must not be
	// empty or contain an empty string.
	// If unset, the class supplies no reserved profile, and
	// unlistedFieldPolicy decides whether a VM may choose one.
	// +kubebuilder:validation:XValidation:rule="!has(self.default) || has(self.allowed)",message="a reserved profile default requires allowed profiles"
	// +kubebuilder:validation:XValidation:rule="!has(self.required) || !self.required || !has(self.allowed) || size(self.allowed) > 0",message="a required reserved profile cannot have an empty allowed list"
	// +kubebuilder:validation:XValidation:rule="!has(self.required) || !self.required || (has(self.default) && self.default != '')",message="a required reserved profile needs a non-empty default"
	// +kubebuilder:validation:XValidation:rule="!has(self.required) || !self.required || !has(self.allowed) || !('' in self.allowed)",message="a required reserved profile cannot allow an empty profile"
	ReservedProfileName *EnumPolicy `json:"reservedProfileName,omitempty"`

	// +optional
	// +kubebuilder:validation:Minimum=0

	// ReservedSlots describes the number of slots reserved for VMs that use
	// this VirtualMachineClass.
	// This field is only valid in conjunction with reservedProfileName.
	//
	// Deprecated: retained for compatibility with older namespace writers.
	ReservedSlots int32 `json:"reservedSlots,omitempty"`
}

// VirtualMachineClassStatus defines the observed state of VirtualMachineClass.
type VirtualMachineClassStatus struct {
	// ObservedGeneration is the generation of the class the status describes.
	// If unset, no status has been reported for the class yet.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions describes the observed conditions of the class:
	// VirtualMachineClassReady. It is True when the class can be evaluated
	// and is available in every zone it covers. It does not include
	// VirtualMachineClassCompatible, which is reported per zone in zones. A
	// consumer that needs per-zone detail reads zones[].conditions. The
	// condition is display only.
	// If unset, no conditions have been reported for the class yet.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// TODO: Raise MaxItems once the CEL cost of the reused spec types is
	// bounded. The quantity rules of ResourceQuantityRange (default within
	// min and max, request within limit) parse int-or-string values with no
	// maxLength, so the API server prices each parse at the request size
	// limit. With 5 or more zones, the total cost of the CRD's rules exceeds
	// the budget. A namespace can use at most 3 zones today. Options: add
	// maxLength to the quantity fields after controller-gen runs, or move
	// the type-level rules to the spec fields.

	// Zones describes, for each zone the class covers, what a VM of the class
	// can get there. It holds at most 4 zones.
	// If unset, no zone status has been reported for the class yet.
	// +optional
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MaxItems=4
	Zones []VirtualMachineClassZoneStatus `json:"zones,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Namespaced,shortName=vmclass
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="CPU",type="string",JSONPath=".spec.cpu.default"
// +kubebuilder:printcolumn:name="Memory",type="string",JSONPath=".spec.memory.default"
// +kubebuilder:printcolumn:name="Capabilities",type="string",priority=1,JSONPath=".status.capabilities"

// VirtualMachineClass is the schema for the virtualmachineclasses API and
// represents the desired state and observed status of a virtualmachineclasses
// resource.
type VirtualMachineClass struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   VirtualMachineClassSpec   `json:"spec,omitempty"`
	Status VirtualMachineClassStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// VirtualMachineClassList contains a list of VirtualMachineClass.
type VirtualMachineClassList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []VirtualMachineClass `json:"items"`
}

func init() {
	objectTypes = append(objectTypes, &VirtualMachineClass{}, &VirtualMachineClassList{})
}
