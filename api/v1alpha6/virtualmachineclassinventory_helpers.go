// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

// VirtualMachineClassInventoryClassLabel returns the key of the label that an
// inventory has when it covers the class with the given object name. In the system
// namespace that name is the id of the class.
func VirtualMachineClassInventoryClassLabel(className string) string {
	return className + VirtualMachineClassInventoryClassLabelSuffix
}
