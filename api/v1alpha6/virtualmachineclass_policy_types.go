// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import "k8s.io/apimachinery/pkg/api/resource"

// ResourceQuantityRange describes a default with optional inclusive bounds.
// An omitted bound is open. Bounds do not supply an implicit default.
// +kubebuilder:validation:XValidation:rule="(!has(self.min) && !has(self.max)) || has(self.default)",message="a bounded range requires a default"
// +kubebuilder:validation:XValidation:rule="!has(self.min) || !has(self.default) || quantity(string(self.default)).compareTo(quantity(string(self.min))) >= 0",message="default must not be below min"
// +kubebuilder:validation:XValidation:rule="!has(self.max) || !has(self.default) || quantity(string(self.default)).compareTo(quantity(string(self.max))) <= 0",message="default must not exceed max"
type ResourceQuantityRange struct {
	// Min is the inclusive lower bound, as a Kubernetes quantity string, for
	// example "2" for a vCPU count or "4Gi" for memory.
	// If unset, the range has no lower bound.
	// +optional
	Min *resource.Quantity `json:"min,omitempty"`
	// Max is the inclusive upper bound, as a Kubernetes quantity string, for
	// example "16" for a vCPU count or "64Gi" for memory.
	// If unset, the range has no upper bound.
	// +optional
	Max *resource.Quantity `json:"max,omitempty"`
	// Default is the value supplied by this class, as a Kubernetes quantity
	// string, for example "4" for a vCPU count or "8Gi" for memory.
	// If unset, the class supplies no default value.
	// +optional
	Default *resource.Quantity `json:"default,omitempty"`
}

// BoolPolicy describes a boolean default and whether it can be overridden.
// +kubebuilder:validation:XValidation:rule="!has(self.allowOverride) || self.allowOverride || has(self.default)",message="a fixed boolean requires a default"
type BoolPolicy struct {
	// Default is the value supplied by the class.
	// If unset, the class supplies no value and vSphere decides.
	// +optional
	Default *bool `json:"default,omitempty"`
	// AllowOverride permits a VM of this class to set a different value. When
	// false, the default is fixed and a VM may not change it.
	// If unset, a VM may set a different value.
	// +optional
	AllowOverride *bool `json:"allowOverride,omitempty"`
}

// IntRange describes a 32-bit integer default and optional inclusive bounds.
// +kubebuilder:validation:XValidation:rule="(!has(self.min) && !has(self.max)) || has(self.default)",message="a bounded range requires a default"
// +kubebuilder:validation:XValidation:rule="!has(self.min) || !has(self.default) || self.default >= self.min",message="default must not be below min"
// +kubebuilder:validation:XValidation:rule="!has(self.max) || !has(self.default) || self.default <= self.max",message="default must not exceed max"
type IntRange struct {
	// Min is the inclusive lower bound.
	// If unset, the range has no lower bound.
	// +optional
	Min *int32 `json:"min,omitempty"`
	// Max is the inclusive upper bound.
	// If unset, the range has no upper bound.
	// +optional
	Max *int32 `json:"max,omitempty"`
	// Default is the value supplied by the class.
	// If unset, the class supplies no default value.
	// +optional
	Default *int32 `json:"default,omitempty"`
}

// UnlistedFieldPolicy describes what a VM of a class may do with a field the
// class does not list.
// +kubebuilder:validation:Enum=Deny;Allow
type UnlistedFieldPolicy string

const (
	// UnlistedFieldPolicyDeny requires a VM to leave a field the class does
	// not list unset.
	UnlistedFieldPolicyDeny UnlistedFieldPolicy = "Deny"

	// UnlistedFieldPolicyAllow lets a VM set a field the class does not list
	// within the bounds of the zone's environment browser.
	UnlistedFieldPolicyAllow UnlistedFieldPolicy = "Allow"
)

// LongRange describes a 64-bit integer default and optional inclusive bounds.
// +kubebuilder:validation:XValidation:rule="(!has(self.min) && !has(self.max)) || has(self.default)",message="a bounded range requires a default"
// +kubebuilder:validation:XValidation:rule="!has(self.min) || !has(self.default) || self.default >= self.min",message="default must not be below min"
// +kubebuilder:validation:XValidation:rule="!has(self.max) || !has(self.default) || self.default <= self.max",message="default must not exceed max"
type LongRange struct {
	// Min is the inclusive lower bound.
	// +optional
	Min *int64 `json:"min,omitempty"`
	// Max is the inclusive upper bound.
	// +optional
	Max *int64 `json:"max,omitempty"`
	// Default is the value supplied by the class.
	// +optional
	Default *int64 `json:"default,omitempty"`
}

// EnumPolicy describes a default and the permitted scalar values. An unset
// allowed list permits any value and an empty one permits none. A non-empty
// allowed list requires an explicit default, so no value is supplied to VMs
// unless the class names it.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.allowed) || self.default in self.allowed",message="default must be allowed"
// +kubebuilder:validation:XValidation:rule="!has(self.allowed) || size(self.allowed) == 0 || has(self.default)",message="a non-empty allowed list requires a default"
// +kubebuilder:validation:XValidation:rule="!has(self.allowed) || self.allowed.all(x, self.allowed.exists_one(y, y == x))",message="allowed values must be unique"
type EnumPolicy struct {
	// Default is the value supplied by this class.
	// If unset, the class supplies no default value.
	// +optional
	// +kubebuilder:validation:MaxLength=253
	Default *string `json:"default,omitempty"`
	// Allowed contains the permitted values. An empty list permits none. The
	// list holds at most 64 values of at most 253 characters each, which covers
	// the name of any namespaced object.
	// If unset, any value is permitted.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MaxLength=253
	Allowed *[]string `json:"allowed,omitempty"`
	// Required disallows an empty value after defaulting.
	// If unset, an empty value is permitted.
	// +optional
	Required *bool `json:"required,omitempty"`
}

// CountRange bounds how many items a list, or an entry of a list, may hold.
// It has no default: the default count is the length of the list's default.
// An unset bound sets no class limit.
// +kubebuilder:validation:XValidation:rule="!has(self.min) || !has(self.max) || self.min <= self.max",message="min must not exceed max"
type CountRange struct {
	// Min is the inclusive lower bound.
	// If unset, the class sets no minimum count.
	// +optional
	// +kubebuilder:validation:Minimum=0
	Min *int32 `json:"min,omitempty"`

	// Max is the inclusive upper bound.
	// If unset, the class sets no maximum count.
	// +optional
	// +kubebuilder:validation:Minimum=0
	Max *int32 `json:"max,omitempty"`
}

// VGPUDevice is one vGPU device a class supplies to a VM.
type VGPUDevice struct {
	// Name identifies the device. It is unique among the devices of this
	// list.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Name string `json:"name"`

	// ProfileName identifies the vGPU profile.
	// +required
	// +kubebuilder:validation:MinLength=1
	ProfileName string `json:"profileName"`

	// Type identifies the vGPU vendor plugin. Only Nvidia is supported. It
	// matches the type of the vGPU devices of a VM.
	// If unset, Nvidia is used.
	// +optional
	// +kubebuilder:default=Nvidia
	// +kubebuilder:validation:Enum=Nvidia
	Type VirtualMachineVGPUType `json:"type,omitempty"`
}

// DynamicDirectPathIODevice is one Dynamic DirectPath I/O device a class
// supplies to a VM.
type DynamicDirectPathIODevice struct {
	// Name identifies the device. It is unique among the devices of this
	// list.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Name string `json:"name"`

	// VendorID identifies the device vendor.
	// +required
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	VendorID int64 `json:"vendorID"`

	// DeviceID identifies the device model.
	// +required
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	DeviceID int64 `json:"deviceID"`

	// CustomLabel selects a device backing. It is passed through to the
	// device and is neither a key nor bounded by the class.
	// If unset, no custom label is passed to the device.
	// +optional
	CustomLabel string `json:"customLabel,omitempty"`
}

// VGPUDeviceMatcher matches vGPU devices by their key field. An unset key
// field matches any device.
type VGPUDeviceMatcher struct {
	// ProfileName is a glob pattern. A name without any of the characters *,
	// ?, [ and \ matches exactly. A * matches any sequence of characters other
	// than /, a ? matches any single character other than /, [ ] matches one
	// character from a set or range, and \ escapes the next character, so \*
	// matches a literal asterisk.
	// If unset, the entry matches a device with any profile name.
	// +optional
	// +kubebuilder:validation:MinLength=1
	ProfileName *string `json:"profileName,omitempty"`
}

// VGPUDeviceAllowed permits the vGPU devices its key fields match.
type VGPUDeviceAllowed struct {
	// +optional
	VGPUDeviceMatcher `json:",inline"`

	// Count bounds how many devices this entry matches. Not yet enforced: the
	// class stores and validates its shape, and VM device lists and the checks
	// against them are later changes.
	// If unset, the class sets no limit on how many devices the entry matches.
	// +optional
	Count *CountRange `json:"count,omitempty"`
}

// DynamicDirectPathIODeviceMatcher matches Dynamic DirectPath I/O devices by
// their key fields. An unset key field matches any device.
type DynamicDirectPathIODeviceMatcher struct {
	// VendorID matches the vendor exactly.
	// If unset, the entry matches a device from any vendor.
	// +optional
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	VendorID *int64 `json:"vendorID,omitempty"`

	// DeviceID matches the device model exactly.
	// If unset, the entry matches any device model.
	// +optional
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	DeviceID *int64 `json:"deviceID,omitempty"`
}

// DynamicDirectPathIODeviceAllowed permits the Dynamic DirectPath I/O devices
// its key fields match.
type DynamicDirectPathIODeviceAllowed struct {
	// +optional
	DynamicDirectPathIODeviceMatcher `json:",inline"`

	// Count bounds how many devices this entry matches. Not yet enforced: the
	// class stores and validates its shape, and VM device lists and the checks
	// against them are later changes.
	// If unset, the class sets no limit on how many devices the entry matches.
	// +optional
	Count *CountRange `json:"count,omitempty"`
}

// VGPUDeviceListPolicy describes the vGPU devices of a class. Entries match
// devices by profileName.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.min) || size(self.default) >= self.count.min",message="the default list must have at least count.min devices"
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.max) || size(self.default) <= self.count.max",message="the default list must have at most count.max devices"
type VGPUDeviceListPolicy struct {
	// Count bounds how many devices a VM may have. Not yet enforced against
	// VMs: the class stores and validates its shape, and VM device lists and the
	// checks against them are later changes.
	// If unset, the class sets no limit on the number of devices.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Default is the list a VM gets when it omits the list. An explicit list
	// is never merged with it.
	// If unset, a VM gets no devices by default.
	// +optional
	// +listType=map
	// +listMapKey=name
	Default []VGPUDevice `json:"default,omitempty"`

	// Allowed lists the devices a VM may have. The first entry that matches a
	// device applies to it. When set, a device that no entry matches is
	// rejected, and when empty, no device is allowed. Not yet enforced against
	// VMs: the class stores and validates its shape, and VM device lists and
	// the checks against them are later changes.
	// If unset, any device is allowed.
	// +optional
	// +listType=atomic
	Allowed *[]VGPUDeviceAllowed `json:"allowed,omitempty"`

	// Denied lists the devices a VM may not have. It is checked before
	// allowed. Not yet enforced against VMs: the class stores and validates its
	// shape, and VM device lists and the checks against them are later changes.
	// If unset, no device is denied.
	// +optional
	// +listType=atomic
	Denied []VGPUDeviceMatcher `json:"denied,omitempty"`
}

// DynamicDirectPathIODeviceListPolicy describes the Dynamic DirectPath I/O
// devices of a class. Entries match devices by vendorID and deviceID.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.min) || size(self.default) >= self.count.min",message="the default list must have at least count.min devices"
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.max) || size(self.default) <= self.count.max",message="the default list must have at most count.max devices"
type DynamicDirectPathIODeviceListPolicy struct {
	// Count bounds how many devices a VM may have. Not yet enforced against
	// VMs: the class stores and validates its shape, and VM device lists and the
	// checks against them are later changes.
	// If unset, the class sets no limit on the number of devices.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Default is the list a VM gets when it omits the list. An explicit list
	// is never merged with it.
	// If unset, a VM gets no devices by default.
	// +optional
	// +listType=map
	// +listMapKey=name
	Default []DynamicDirectPathIODevice `json:"default,omitempty"`

	// Allowed lists the devices a VM may have. The first entry that matches a
	// device applies to it. When set, a device that no entry matches is
	// rejected, and when empty, no device is allowed. Not yet enforced against
	// VMs: the class stores and validates its shape, and VM device lists and
	// the checks against them are later changes.
	// If unset, any device is allowed.
	// +optional
	// +listType=atomic
	Allowed *[]DynamicDirectPathIODeviceAllowed `json:"allowed,omitempty"`

	// Denied lists the devices a VM may not have. It is checked before
	// allowed. Not yet enforced against VMs: the class stores and validates its
	// shape, and VM device lists and the checks against them are later changes.
	// If unset, no device is denied.
	// +optional
	// +listType=atomic
	Denied []DynamicDirectPathIODeviceMatcher `json:"denied,omitempty"`
}

// NetworkInterfaceListPolicy describes the network interfaces of a class. It
// mirrors the VM's one network.interfaces list.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.min) || size(self.default) >= self.count.min",message="the default list must have at least count.min interfaces"
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.max) || size(self.default) <= self.count.max",message="the default list must have at most count.max interfaces"
type NetworkInterfaceListPolicy struct {
	// Count bounds how many interfaces a VM may have, including the default
	// interface the VM gets when it sets none. The VM API allows at most 10.
	// Not yet enforced against VMs: the class stores and validates its shape,
	// and the checks against VMs are a later change.
	// If unset, the class sets no limit beyond the maximum of 10.
	// +optional
	// +kubebuilder:validation:XValidation:rule="(!has(self.min) || self.min <= 10) && (!has(self.max) || self.max <= 10)",message="a VM can have at most 10 network interfaces"
	Count *CountRange `json:"count,omitempty"`

	// Default is the ordered list of interfaces a VM gets when it omits
	// network.interfaces. An explicit list is never merged with it. The VM
	// mutation webhook names the interfaces eth0, eth1, and so on, and attaches
	// each to the namespace's default network, so neither a name nor a network
	// is set here.
	// If unset, the class supplies no default list of interfaces.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=10
	Default []VirtualMachineNetworkInterfaceTemplate `json:"default,omitempty"`
}
