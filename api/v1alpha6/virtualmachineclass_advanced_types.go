// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"

// StringPolicy describes a free-form string. The allowed and denied values are
// glob patterns: a string without any of the characters *, ?, [ and \ matches
// exactly, a * matches any sequence of characters other than /, a ? matches
// any single character other than /, [ ] matches one character from a set or
// range, and \ escapes the next character, so \* matches a literal asterisk. A
// pattern that ends in a lone \ is invalid. Denied is checked first.
// +kubebuilder:validation:XValidation:rule="!has(self.allowed) || size(self.allowed) == 0 || has(self.default)",message="a non-empty allowed list requires a default"
type StringPolicy struct {
	// Default is the value supplied by this class, at most 1024 characters. It
	// must be set when allowed is not empty, must not match a denied pattern, and
	// must match an allowed pattern when allowed is set.
	// If unset, the class supplies no default value.
	// +optional
	// +kubebuilder:validation:MaxLength=1024
	Default *string `json:"default,omitempty"`

	// Allowed contains glob patterns for the permitted values, at most 64 of at
	// most 1024 characters each. An empty list permits none. A pattern without any of the characters
	// *, ?, [ and \ matches exactly. A * matches any sequence of characters other
	// than /, a ? matches any single character other than /, [ ] matches one
	// character from a set or range, and \ escapes the next character, so \*
	// matches a literal asterisk. A pattern with invalid syntax is rejected.
	// If unset, any value that is not denied is permitted.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MaxLength=1024
	Allowed *[]string `json:"allowed,omitempty"`

	// Denied contains glob patterns for the prohibited values, at most 64 of at
	// most 1024 characters each. It is checked before allowed. A pattern without any of the characters
	// *, ?, [ and \ matches exactly. A * matches any sequence of characters other
	// than /, a ? matches any single character other than /, [ ] matches one
	// character from a set or range, and \ escapes the next character, so \*
	// matches a literal asterisk. A pattern with invalid syntax is rejected.
	// If unset, no value is denied.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MaxLength=1024
	Denied []string `json:"denied,omitempty"`

	// Required disallows an empty value after defaulting.
	// If unset, an empty value is permitted.
	// +optional
	Required *bool `json:"required,omitempty"`
}

// Int32ListPolicy describes a list of unique, non-negative 32-bit integer
// values, such as a list of node IDs. Each item is the value itself, so there
// is no per-entry count.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.min) || size(self.default) >= self.count.min",message="the default list must have at least count.min values"
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.max) || size(self.default) <= self.count.max",message="the default list must have at most count.max values"
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.allowed) || self.default.all(x, x in self.allowed)",message="every default value must be allowed"
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.denied) || self.default.all(x, !(x in self.denied))",message="no default value may be denied"
type Int32ListPolicy struct {
	// Count bounds how many values a VM may have.
	// If unset, the class sets no limit on the number of values.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Default is the list of values a VM of this class gets when the VM does
	// not specify its own list. A list the VM specifies replaces it and is
	// never merged with it. It holds at most 64 unique values, each 0 or greater,
	// that allowed and denied permit, and their number must be within count.
	// If unset, a VM gets no values by default.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:Minimum=0
	// +kubebuilder:validation:items:Maximum=2147483647
	Default *[]int32 `json:"default,omitempty"`

	// Allowed lists the values a VM may have, at most 64 unique values, each 0 or
	// greater. When set, a value that is not listed is not permitted, and when
	// empty, no value is permitted.
	// If unset, any valid value is allowed.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:Minimum=0
	// +kubebuilder:validation:items:Maximum=2147483647
	Allowed *[]int32 `json:"allowed,omitempty"`

	// Denied lists the values a VM may not have, at most 64 unique values, each 0
	// or greater. It is checked before allowed.
	// If unset, no value is denied.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:Minimum=0
	// +kubebuilder:validation:items:Maximum=2147483647
	Denied []int32 `json:"denied,omitempty"`
}

// ExtraConfigMatcher matches ExtraConfig items by their key field. An unset
// key field matches any item.
type ExtraConfigMatcher struct {
	// Key is a glob pattern of 1 to 512 characters. A key without any of the characters *, ?, [ and \
	// matches exactly. A * matches any sequence of characters other than /, a ?
	// matches any single character other than /, [ ] matches one character from
	// a set or range, and \ escapes the next character, so \* matches a
	// literal asterisk. A pattern that ends in a lone \ is invalid.
	// If unset, the entry matches an item with any key.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	Key *string `json:"key,omitempty"`
}

// ExtraConfigAllowed permits the ExtraConfig items its key field matches.
type ExtraConfigAllowed struct {
	// +optional
	ExtraConfigMatcher `json:",inline"`

	// Count bounds how many items this entry matches.
	// If unset, the class sets no limit on how many items the entry matches.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Value bounds the value of the items this entry matches.
	// If unset, the class does not restrict the value of the items the entry
	// matches.
	// +optional
	Value *StringPolicy `json:"value,omitempty"`
}

// ExtraConfigListPolicy describes the ExtraConfig of a class. Entries match
// items by key.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.min) || size(self.default) >= self.count.min",message="the default list must have at least count.min items"
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.count) || !has(self.count.max) || size(self.default) <= self.count.max",message="the default list must have at most count.max items"
type ExtraConfigListPolicy struct {
	// Count bounds how many items a VM may have.
	// If unset, the class sets no limit on the number of items.
	// +optional
	Count *CountRange `json:"count,omitempty"`

	// Default is the list of items a VM of this class gets when the VM does not
	// specify its own list. A list the VM specifies replaces it and is never
	// merged with it. It holds at most 256 items with unique, non-empty keys. Each
	// item must be permitted by denied and by the allowed entry that applies to
	// it, and the number of items must be within count and within the count of
	// each allowed entry. A key that a typed field of advanced covers, a key
	// reserved for the system, a network device key and a key with the prefix
	// "directBoot.", in any case, are not permitted.
	// If unset, a VM gets no items by default.
	// +optional
	// +listType=map
	// +listMapKey=key
	// +kubebuilder:validation:MaxItems=256
	Default []vmopv1common.KeyValuePair `json:"default,omitempty"`

	// Allowed lists the items a VM may have, in at most 256 entries. The first
	// entry that matches an item applies to it. When set, an item that no entry
	// matches is not permitted, and when empty, no item is permitted.
	// If unset, any item is allowed.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=256
	Allowed *[]ExtraConfigAllowed `json:"allowed,omitempty"`

	// Denied lists the items a VM may not have, in at most 256 entries. It is
	// checked before allowed.
	// If unset, no item is denied.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=256
	Denied []ExtraConfigMatcher `json:"denied,omitempty"`
}

// VirtualMachineClassAdvancedPolicy describes advanced VM configuration
// policies, one for each advanced VM setting.
type VirtualMachineClassAdvancedPolicy struct {
	// PreferHTEnabled prefers hyperthreads of the same physical core.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	PreferHTEnabled *BoolPolicy `json:"preferHtEnabled,omitempty"`

	// HugePages1GEnabled enables 1 GB huge-page memory backing.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	HugePages1GEnabled *BoolPolicy `json:"hugePages1GEnabled,omitempty"`

	// TimeTrackerLowLatencyEnabled enables low-latency time tracking.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	TimeTrackerLowLatencyEnabled *BoolPolicy `json:"timeTrackerLowLatencyEnabled,omitempty"`

	// CPUAffinityExclusiveNoStatsEnabled disables per-VM CPU accounting.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	CPUAffinityExclusiveNoStatsEnabled *BoolPolicy `json:"cpuAffinityExclusiveNoStatsEnabled,omitempty"`

	// VMXSwapEnabled permits swapping the VMX process's memory.
	// If unset, the class lists no policy for this setting, so it supplies no default and
	// unlistedFieldPolicy decides whether a VM may set it.
	// +optional
	VMXSwapEnabled *BoolPolicy `json:"vmxSwapEnabled,omitempty"`

	// PNUMANodeAffinity pins the VM to physical NUMA node IDs.
	// If unset, the class lists no physical NUMA node affinity, so it supplies
	// no default and unlistedFieldPolicy decides whether a VM may set one.
	// +optional
	PNUMANodeAffinity *Int32ListPolicy `json:"pnumaNodeAffinity,omitempty"`

	// ExtraConfig describes additional key/value configuration items that have
	// no dedicated policy.
	// If unset, the class lists no extra configuration items, so it supplies no
	// default items and unlistedFieldPolicy decides whether a VM may set any.
	// +optional
	ExtraConfig *ExtraConfigListPolicy `json:"extraConfig,omitempty"`

	// ChangeBlockTracking is the default for change block tracking.
	// If unset, the class supplies no default for change block tracking.
	// +optional
	ChangeBlockTracking *ChangeBlockTrackingPolicy `json:"changeBlockTracking,omitempty"`

	// BootDiskCapacity is the default capacity of the boot disk, as a quantity
	// string such as "100Gi". It must be greater than zero.
	// If unset, the class supplies no default boot disk capacity.
	// +optional
	BootDiskCapacity *BootDiskCapacityPolicy `json:"bootDiskCapacity,omitempty"`

	// DefaultVolumeProvisioningMode is the default provisioning mode of a VM's
	// volumes.
	// If unset, the class supplies no default provisioning mode.
	// +optional
	DefaultVolumeProvisioningMode *VolumeProvisioningModePolicy `json:"defaultVolumeProvisioningMode,omitempty"`
}
