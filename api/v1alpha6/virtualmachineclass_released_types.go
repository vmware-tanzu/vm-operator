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
