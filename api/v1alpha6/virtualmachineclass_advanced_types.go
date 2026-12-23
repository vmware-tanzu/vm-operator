// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"

// StringPolicy describes a free-form string. Allowed and denied are string
// matchers with path.Match semantics: a string without any of the characters
// *, ?, [ and \ matches exactly, and \* matches a literal asterisk. A * or ?
// does not match a /, and a pattern that ends in a lone \ is invalid. Denied is
// checked first.
// +kubebuilder:validation:XValidation:rule="!has(self.allowed) || size(self.allowed) == 0 || has(self.default)",message="a non-empty allowed list requires a default"
type StringPolicy struct {
	// Default is the value supplied by this class.
	// +optional
	// +kubebuilder:validation:MaxLength=1024
	Default *string `json:"default,omitempty"`

	// Allowed contains the permitted values. Unset permits any value that is
	// not denied; an empty list permits none.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MaxLength=1024
	Allowed *[]string `json:"allowed,omitempty"`

	// Denied contains the prohibited values. It is checked before Allowed.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MaxLength=1024
	Denied []string `json:"denied,omitempty"`

	// Required disallows an empty value after defaulting.
	// +optional
	Required *bool `json:"required,omitempty"`
}

// Int32ListPolicy describes a list of unique, non-negative 32-bit integer
// values, such as a list of node IDs. It is the keyless variant of a list
// policy: the item is the value itself, so there is no per-entry count or field
// policy.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.min) || size(self.default) >= self.count.min",message="the default list must have at least count.min values"
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.max) || size(self.default) <= self.count.max",message="the default list must have at most count.max values"
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.allowed) || self.default.all(x, x in self.allowed)",message="every default value must be allowed"
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.denied) || self.default.all(x, !(x in self.denied))",message="no default value may be denied"
type Int32ListPolicy struct {
	// Count bounds how many values a VM may have.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Default is the list a VM gets when it omits the list. An explicit list is
	// never merged with it.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:Minimum=0
	Default *[]int32 `json:"default,omitempty"`

	// Allowed lists the values a VM may have. When set, a value that is not
	// listed is rejected; when unset, any valid value is allowed; when empty, no
	// value is allowed.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:Minimum=0
	Allowed *[]int32 `json:"allowed,omitempty"`

	// Denied lists the values a VM may not have. It is checked before Allowed.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:Minimum=0
	Denied []int32 `json:"denied,omitempty"`
}

// ExtraConfigMatcher matches ExtraConfig items by their key field. An unset
// key field matches any item.
type ExtraConfigMatcher struct {
	// Key is a pattern with path.Match semantics. A key without any of the
	// characters *, ?, [ and \ matches exactly, and \* matches a literal
	// asterisk. A * or ? does not match a /, and a pattern that ends in a lone \
	// is invalid.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	Key *string `json:"key,omitempty"`
}

// ExtraConfigAllowed permits the ExtraConfig items its key field matches.
type ExtraConfigAllowed struct {
	// +optional
	ExtraConfigMatcher `json:",inline"`

	// Count bounds how many items this entry matches. Not yet enforced against
	// VMs: the class stores and validates its shape, and the checks against
	// VMs are a later change.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Value bounds the value of the items this entry matches. Not yet enforced
	// against VMs: the class stores and validates its shape, and the checks
	// against VMs are a later change.
	// +optional
	Value *StringPolicy `json:"value,omitempty"`
}

// ExtraConfigListPolicy describes the ExtraConfig of a class. Entries match
// items by key.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.min) || size(self.default) >= self.count.min",message="the default list must have at least count.min items"
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.max) || size(self.default) <= self.count.max",message="the default list must have at most count.max items"
type ExtraConfigListPolicy struct {
	// Count bounds how many items a VM may have. Not yet enforced against VMs:
	// the class stores and validates its shape, and the checks against VMs are a
	// later change.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Default is the list a VM gets when it omits the list. An explicit list is
	// never merged with it.
	// +optional
	// +listType=map
	// +listMapKey=key
	// +kubebuilder:validation:MaxItems=256
	Default []vmopv1common.KeyValuePair `json:"default,omitempty"`

	// Allowed lists the items a VM may have. The first entry that matches an
	// item applies to it. When set, an item that no entry matches is rejected;
	// when unset, any item is allowed; when empty, no item is allowed. Not yet
	// enforced against VMs: the class stores and validates its shape, and the
	// checks against VMs are a later change.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=256
	Allowed *[]ExtraConfigAllowed `json:"allowed,omitempty"`

	// Denied lists the items a VM may not have. It is checked before Allowed.
	// Not yet enforced against VMs: the class stores and validates its shape,
	// and the checks against VMs are a later change.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=256
	Denied []ExtraConfigMatcher `json:"denied,omitempty"`
}

// VirtualMachineClassAdvancedPolicy describes advanced VM configuration
// policies. Each field sits at the same path as the VM's spec.advanced.
type VirtualMachineClassAdvancedPolicy struct {
	// PreferHTEnabled prefers hyperthreads of the same physical core.
	// +optional
	PreferHTEnabled *BoolPolicy `json:"preferHtEnabled,omitempty"`

	// HugePages1GEnabled enables 1 GB huge-page memory backing.
	// +optional
	HugePages1GEnabled *BoolPolicy `json:"hugePages1GEnabled,omitempty"`

	// TimeTrackerLowLatencyEnabled enables low-latency time tracking.
	// +optional
	TimeTrackerLowLatencyEnabled *BoolPolicy `json:"timeTrackerLowLatencyEnabled,omitempty"`

	// CPUAffinityExclusiveNoStatsEnabled disables per-VM CPU accounting.
	// +optional
	CPUAffinityExclusiveNoStatsEnabled *BoolPolicy `json:"cpuAffinityExclusiveNoStatsEnabled,omitempty"`

	// VMXSwapEnabled permits swapping the VMX process's memory.
	// +optional
	VMXSwapEnabled *BoolPolicy `json:"vmxSwapEnabled,omitempty"`

	// PNUMANodeAffinity pins the VM to physical NUMA node IDs.
	// +optional
	PNUMANodeAffinity *Int32ListPolicy `json:"pnumaNodeAffinity,omitempty"`

	// ExtraConfig describes VMX properties without a typed policy.
	// +optional
	ExtraConfig *ExtraConfigListPolicy `json:"extraConfig,omitempty"`

	// ChangeBlockTracking is the change block tracking a VM gets when it
	// leaves the field unset. The field was in the VM API before this class
	// API, so the class supplies a default and cannot bound it. Not yet
	// applied to VMs.
	// +optional
	ChangeBlockTracking *BoolDefault `json:"changeBlockTracking,omitempty"`

	// BootDiskCapacity is the boot disk capacity a VM gets when it leaves the
	// field unset. The class supplies a default and cannot bound it. Not yet
	// applied to VMs.
	// +optional
	BootDiskCapacity *QuantityDefault `json:"bootDiskCapacity,omitempty"`

	// DefaultVolumeProvisioningMode is the provisioning mode of the volumes a
	// VM gets when it leaves the field unset. The class supplies a default
	// and cannot bound it. Not yet applied to VMs.
	// +optional
	DefaultVolumeProvisioningMode *VolumeProvisioningModeDefault `json:"defaultVolumeProvisioningMode,omitempty"`
}
