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

// BoolDefault is a boolean a class supplies to a VM that leaves the field
// unset.
type BoolDefault struct {
	// Default is the value the class supplies.
	// +optional
	Default *bool `json:"default,omitempty"`
}

// QuantityDefault is a quantity a class supplies to a VM that leaves the
// field unset.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || quantity(string(self.default)).compareTo(quantity('0')) > 0",message="default must be greater than zero"
type QuantityDefault struct {
	// Default is the value the class supplies.
	// +optional
	Default *resource.Quantity `json:"default,omitempty"`
}

// DurationDefault is a duration a class supplies to a VM that leaves the
// field unset.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || duration(self.default) >= duration('0s')",message="default must not be negative"
type DurationDefault struct {
	// Default is the value the class supplies.
	// +optional
	Default *metav1.Duration `json:"default,omitempty"`
}

// VolumeProvisioningModeDefault is a provisioning mode a class supplies to a
// VM that leaves the field unset.
type VolumeProvisioningModeDefault struct {
	// Default is the value the class supplies.
	// +optional
	Default VolumeProvisioningMode `json:"default,omitempty"`
}

// BootRetryDefault is a boot retry setting a class supplies to a VM that
// leaves the field unset.
type BootRetryDefault struct {
	// Default is the value the class supplies.
	// +optional
	Default VirtualMachineBootOptionsBootRetry `json:"default,omitempty"`
}

// FirmwareDefault is a firmware type a class supplies to a VM that leaves the
// field unset. The image's firmware outranks it.
type FirmwareDefault struct {
	// Default is the value the class supplies.
	// +optional
	Default VirtualMachineBootOptionsFirmwareType `json:"default,omitempty"`
}

// NetworkBootProtocolDefault is a network boot protocol a class supplies to a
// VM that leaves the field unset.
type NetworkBootProtocolDefault struct {
	// Default is the value the class supplies.
	// +optional
	Default VirtualMachineBootOptionsNetworkBootProtocol `json:"default,omitempty"`
}

// EFISecureBootDefault is an EFI secure boot setting a class supplies to a VM
// that leaves the field unset.
type EFISecureBootDefault struct {
	// Default is the value the class supplies.
	// +optional
	Default VirtualMachineBootOptionsEFISecureBoot `json:"default,omitempty"`
}

// VirtualMachineClassBootOptionsPolicy describes the boot option defaults of a
// class. Each field sits at the same path as the VM's spec.bootOptions. A VM
// gets a default only when it leaves the field unset, and only when it is
// created. Not yet applied to VMs: the class stores and validates its shape,
// and the VM mutating webhook writing it is a later change.
// +kubebuilder:validation:XValidation:rule="!has(self.bootRetryDelay) || !has(self.bootRetryDelay.default) || (has(self.bootRetry) && has(self.bootRetry.default) && self.bootRetry.default == 'Enabled')",message="a bootRetryDelay default requires a bootRetry default of Enabled"
type VirtualMachineClassBootOptionsPolicy struct {
	// Firmware is the firmware a VM gets when it, and its image, name none.
	// +optional
	Firmware *FirmwareDefault `json:"firmware,omitempty"`

	// NetworkBootProtocol is the protocol to attempt during PXE network boot or
	// NetBoot.
	// +optional
	NetworkBootProtocol *NetworkBootProtocolDefault `json:"networkBootProtocol,omitempty"`

	// BootDelay is the delay before starting the boot sequence.
	// +optional
	BootDelay *DurationDefault `json:"bootDelay,omitempty"`

	// BootRetry controls whether a VM that fails to boot tries again.
	// +optional
	BootRetry *BootRetryDefault `json:"bootRetry,omitempty"`

	// BootRetryDelay is the interval between a boot failure and the next
	// attempt. It requires a bootRetry default of Enabled.
	// +optional
	BootRetryDelay *DurationDefault `json:"bootRetryDelay,omitempty"`

	// EFISecureBoot controls whether EFI secure boot checks signatures.
	// +optional
	EFISecureBoot *EFISecureBootDefault `json:"efiSecureBoot,omitempty"`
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
	// Min is the inclusive lower bound.
	// +optional
	Min *int32 `json:"min,omitempty"`

	// Max is the inclusive upper bound.
	// +optional
	Max *int32 `json:"max,omitempty"`

	// Default is the number of shares the class supplies. It is allowed, and
	// required, only when the level default is Custom.
	// +optional
	Default *int32 `json:"default,omitempty"`
}

// SharesLevel names a shares level.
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
	// Default is the level the class supplies.
	// +optional
	Default *SharesLevel `json:"default,omitempty"`

	// Allowed contains the permitted levels. Unset permits every level; an
	// empty list permits none.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=4
	Allowed *[]SharesLevel `json:"allowed,omitempty"`

	// Required disallows an empty level after defaulting.
	// +optional
	Required *bool `json:"required,omitempty"`
}

// VirtualMachineClassSharesPolicy describes the shares of one resource. It is
// the class counterpart of the shares of a VM's spec.resources.shares. Not yet
// enforced against VMs: the class stores and validates its shape, and the VM
// field and the checks against it are later changes.
// +kubebuilder:validation:XValidation:rule="!has(self.value) || !has(self.value.default) || (has(self.level) && has(self.level.default) && self.level.default == 'Custom')",message="a value default requires a level default of Custom"
// +kubebuilder:validation:XValidation:rule="!has(self.level) || !has(self.level.default) || self.level.default != 'Custom' || (has(self.value) && has(self.value.default))",message="a level default of Custom requires a value default"
// +kubebuilder:validation:XValidation:rule="!has(self.value) || !has(self.level) || !has(self.level.allowed) || 'Custom' in self.level.allowed",message="a value requires Custom to be an allowed level"
type VirtualMachineClassSharesPolicy struct {
	// Level selects Low, Normal, High or Custom.
	// +optional
	Level *SharesLevelPolicy `json:"level,omitempty"`

	// Value is the number of shares of the Custom level.
	// +optional
	Value *SharesValueRange `json:"value,omitempty"`
}

// VirtualMachineClassResourceShares describes the CPU and memory shares of a
// class.
type VirtualMachineClassResourceShares struct {
	// CPU describes the CPU shares.
	// +optional
	CPU *VirtualMachineClassSharesPolicy `json:"cpu,omitempty"`

	// Memory describes the memory shares.
	// +optional
	Memory *VirtualMachineClassSharesPolicy `json:"memory,omitempty"`
}
