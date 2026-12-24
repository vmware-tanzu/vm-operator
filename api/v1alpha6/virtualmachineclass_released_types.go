// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// The types in this file describe class values for VM fields that were
// already in the VM API when v1alpha5 shipped. A class cannot bound them,
// because a bound could reject a VM spec that was valid before. A class only
// supplies a default, which a VM gets when it leaves the field unset. A field
// whose value is {} is listed with no default.
//
// Each field has a type of its own, named for the setting and not for the
// default, so that it can gain bounds later without changing its type.

// ChangeBlockTrackingPolicy is the change block tracking setting a class
// supplies to a VM that leaves the field unset.
type ChangeBlockTrackingPolicy struct {
	// Default is the default value: true or false.
	// If unset, the class supplies no default value.
	// +optional
	Default *bool `json:"default,omitempty"`
}

// BootDiskCapacityPolicy is the boot disk capacity a class supplies to a VM
// that leaves the field unset.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || quantity(string(self.default)).compareTo(quantity('0')) > 0",message="default must be greater than zero"
type BootDiskCapacityPolicy struct {
	// Default is the default capacity, as a quantity string such as "100Gi". It
	// must be greater than zero.
	// If unset, the class supplies no default capacity.
	// +optional
	Default *resource.Quantity `json:"default,omitempty"`
}

// BootDelayPolicy is the boot delay a class supplies to a VM that leaves the
// field unset.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || duration(self.default) >= duration('0s')",message="default must not be negative"
type BootDelayPolicy struct {
	// Default is the default duration, as a duration string such as "10s" or
	// "1m30s". It must not be negative.
	// If unset, the class supplies no default duration.
	// +optional
	Default *metav1.Duration `json:"default,omitempty"`
}

// BootRetryDelayPolicy is the boot retry delay a class supplies to a VM that
// leaves the field unset.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || duration(self.default) >= duration('0s')",message="default must not be negative"
type BootRetryDelayPolicy struct {
	// Default is the default duration, as a duration string such as "10s" or
	// "1m30s". It must not be negative.
	// If unset, the class supplies no default duration.
	// +optional
	Default *metav1.Duration `json:"default,omitempty"`
}

// VolumeProvisioningModePolicy is a provisioning mode a class supplies to a
// VM that leaves the field unset.
type VolumeProvisioningModePolicy struct {
	// Default is the default provisioning mode: Thin, Thick or ThickEagerZero.
	// If unset, the class supplies no default provisioning mode.
	// +optional
	Default VolumeProvisioningMode `json:"default,omitempty"`
}

// BootRetryPolicy is a boot retry setting a class supplies to a VM that
// leaves the field unset.
type BootRetryPolicy struct {
	// Default is Enabled or Disabled.
	// If unset, the class supplies no default.
	// +optional
	// +kubebuilder:validation:Enum=Enabled;Disabled
	Default VirtualMachineBootOptionsBootRetry `json:"default,omitempty"`
}

// FirmwarePolicy is a firmware type a class supplies to a VM that leaves the
// field unset. The image's firmware outranks it.
type FirmwarePolicy struct {
	// Default is the default firmware type: bios or efi.
	// If unset, the class supplies no default firmware type.
	// +optional
	Default VirtualMachineBootOptionsFirmwareType `json:"default,omitempty"`
}

// NetworkBootProtocolPolicy is a network boot protocol a class supplies to a
// VM that leaves the field unset.
type NetworkBootProtocolPolicy struct {
	// Default is the default protocol: IP4 or IP6.
	// If unset, the class supplies no default protocol.
	// +optional
	Default VirtualMachineBootOptionsNetworkBootProtocol `json:"default,omitempty"`
}

// EFISecureBootPolicy is an EFI secure boot setting a class supplies to a VM
// that leaves the field unset.
type EFISecureBootPolicy struct {
	// Default is Enabled or Disabled.
	// If unset, the class supplies no default.
	// +optional
	Default VirtualMachineBootOptionsEFISecureBoot `json:"default,omitempty"`
}

// VirtualMachineClassBootOptionsPolicy describes the boot option defaults of a
// class. Each field has the same path as in the VM's spec.bootOptions.
// +kubebuilder:validation:XValidation:rule="!has(self.bootRetryDelay) || !has(self.bootRetryDelay.default) || (has(self.bootRetry) && has(self.bootRetry.default) && self.bootRetry.default == 'Enabled')",message="a bootRetryDelay default requires a bootRetry default of Enabled"
type VirtualMachineClassBootOptionsPolicy struct {
	// Firmware is the default firmware type. A firmware type set on the VM or by
	// its image takes precedence.
	// If unset, the class supplies no default firmware type.
	// +optional
	Firmware *FirmwarePolicy `json:"firmware,omitempty"`

	// NetworkBootProtocol is the default protocol to attempt during PXE network
	// boot or NetBoot.
	// If unset, the class supplies no default protocol.
	// +optional
	NetworkBootProtocol *NetworkBootProtocolPolicy `json:"networkBootProtocol,omitempty"`

	// BootDelay is the default delay before the boot sequence starts.
	// If unset, the class supplies no default boot delay.
	// +optional
	BootDelay *BootDelayPolicy `json:"bootDelay,omitempty"`

	// BootRetry is the default for whether a VM that fails to boot tries again.
	// If unset, the class supplies no default.
	// +optional
	BootRetry *BootRetryPolicy `json:"bootRetry,omitempty"`

	// BootRetryDelay is the default interval between a boot failure and the next
	// attempt. A default requires a bootRetry default of Enabled.
	// If unset, the class supplies no default interval.
	// +optional
	BootRetryDelay *BootRetryDelayPolicy `json:"bootRetryDelay,omitempty"`

	// EFISecureBoot is the default for whether EFI secure boot checks the
	// signatures of images loaded at startup.
	// If unset, the class supplies no default.
	// +optional
	EFISecureBoot *EFISecureBootPolicy `json:"efiSecureBoot,omitempty"`
}

// SharesValueRange describes the number of shares of the Custom level. Unlike
// IntRange, a default is not required for a bound: the value follows the
// level, so the default is allowed, and required, only when the level default
// is Custom, and the bounds apply only to a VM that chooses Custom.
// +kubebuilder:validation:XValidation:rule="!has(self.min) || self.min >= 1",message="min must be positive"
// +kubebuilder:validation:XValidation:rule="!has(self.max) || self.max >= 1",message="max must be positive"
// +kubebuilder:validation:XValidation:rule="!has(self.default) || self.default >= 1",message="default must be positive"
// +kubebuilder:validation:XValidation:rule="!has(self.min) || !has(self.max) || self.min <= self.max",message="min must not exceed max"
// +kubebuilder:validation:XValidation:rule="!has(self.min) || !has(self.default) || self.default >= self.min",message="default must not be below min"
// +kubebuilder:validation:XValidation:rule="!has(self.max) || !has(self.default) || self.default <= self.max",message="default must not exceed max"
type SharesValueRange struct {
	// Min is the inclusive lower bound, at least 1 and at most max.
	// If unset, there is no lower bound.
	// +optional
	Min *int32 `json:"min,omitempty"`

	// Max is the inclusive upper bound, at least 1 and at least min.
	// If unset, there is no upper bound.
	// +optional
	Max *int32 `json:"max,omitempty"`

	// Default is the number of shares the class supplies. It is at least 1,
	// within min and max, and set only when the level default is Custom, which
	// requires it.
	// If unset, the class supplies no number of shares.
	// +optional
	Default *int32 `json:"default,omitempty"`
}

// SharesLevel names a shares level.
// +enum
//
// Its values are relative priority levels.
// +kubebuilder:validation:Enum=Low;Normal;High;Custom
type SharesLevel string

const (
	// SharesLevelLow is the low shares level.
	SharesLevelLow SharesLevel = "Low"

	// SharesLevelNormal is the normal shares level.
	SharesLevelNormal SharesLevel = "Normal"

	// SharesLevelHigh is the high shares level.
	SharesLevelHigh SharesLevel = "High"

	// SharesLevelCustom uses an explicit number of shares.
	SharesLevelCustom SharesLevel = "Custom"
)

// SharesLevelPolicy describes a default shares level and the permitted levels.
// It has the shape of EnumPolicy, over the four levels. An unset allowed list
// permits every level and an empty one permits none. A non-empty allowed list
// requires an explicit default, so no level is supplied to VMs unless the
// class names it.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.allowed) || self.default in self.allowed",message="default must be allowed"
// +kubebuilder:validation:XValidation:rule="!has(self.allowed) || size(self.allowed) == 0 || has(self.default)",message="a non-empty allowed list requires a default"
type SharesLevelPolicy struct {
	// Default is the level the class supplies: Low, Normal, High or Custom. It
	// must be in allowed when allowed is set, and Custom requires value.default.
	// If unset, the class supplies no default level.
	// +optional
	Default *SharesLevel `json:"default,omitempty"`

	// Allowed contains the permitted levels, at most four unique values of Low,
	// Normal, High and Custom. An empty list permits none. A non-empty list
	// requires default, and must include Custom when value is set.
	// If unset, every level is permitted.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=4
	Allowed *[]SharesLevel `json:"allowed,omitempty"`

	// Required disallows an empty level after defaulting.
	// If unset, an empty level is permitted.
	// +optional
	Required *bool `json:"required,omitempty"`
}

// VirtualMachineClassSharesPolicy describes the shares of one resource. It is
// the class counterpart of the shares of a VM's spec.resources.shares.
// +kubebuilder:validation:XValidation:rule="!has(self.value) || !has(self.value.default) || (has(self.level) && has(self.level.default) && self.level.default == 'Custom')",message="a value default requires a level default of Custom"
// +kubebuilder:validation:XValidation:rule="!has(self.level) || !has(self.level.default) || self.level.default != 'Custom' || (has(self.value) && has(self.value.default))",message="a level default of Custom requires a value default"
// +kubebuilder:validation:XValidation:rule="!has(self.value) || !has(self.level) || !has(self.level.allowed) || 'Custom' in self.level.allowed",message="a value requires Custom to be an allowed level"
type VirtualMachineClassSharesPolicy struct {
	// Level is the shares level policy: the default level and the permitted
	// levels, each Low, Normal, High or Custom.
	// If unset, the class supplies no default level.
	// +optional
	Level *SharesLevelPolicy `json:"level,omitempty"`

	// Value is the number of shares of the Custom level. A value default
	// requires a level default of Custom, a level default of Custom requires a
	// value default, and value requires Custom to be permitted by level.allowed.
	// If unset, the class sets no bounds on the number of shares.
	// +optional
	Value *SharesValueRange `json:"value,omitempty"`
}

// VirtualMachineClassResourceShares describes the CPU and memory shares of a
// class.
type VirtualMachineClassResourceShares struct {
	// CPU describes the CPU shares.
	// If unset, the class lists no CPU shares policy, so it supplies no default
	// and unlistedFieldPolicy decides whether a VM may set them.
	// +optional
	CPU *VirtualMachineClassSharesPolicy `json:"cpu,omitempty"`

	// Memory describes the memory shares.
	// If unset, the class lists no memory shares policy, so it supplies no
	// default and unlistedFieldPolicy decides whether a VM may set them.
	// +optional
	Memory *VirtualMachineClassSharesPolicy `json:"memory,omitempty"`
}
