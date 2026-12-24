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
