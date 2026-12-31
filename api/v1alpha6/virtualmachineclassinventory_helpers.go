// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	// labelNameMaxLength is the maximum length of the part of a label key after
	// the slash.
	labelNameMaxLength = 63

	// classLabelHashLength is the number of hexadecimal digits of the hash in the
	// label of a class whose name is too long.
	classLabelHashLength = 16
)

// VirtualMachineClassInventoryClassLabel returns the key of the label that an
// inventory has when it covers the class with the given object name. In the system
// namespace that name is the id of the class.
//
// The name is used as it is when it has at most 63 characters. From a longer name
// only the first 46 characters are used, without any "-" or "." at their end, and
// then a "-" and the first 16 hexadecimal digits of the SHA-256 hash of the full
// name.
func VirtualMachineClassInventoryClassLabel(className string) string {
	if len(className) > labelNameMaxLength {
		hash := sha256.Sum256([]byte(className))
		prefix := className[:labelNameMaxLength-classLabelHashLength-1]
		className = strings.TrimRight(prefix, "-.") + "-" +
			hex.EncodeToString(hash[:])[:classLabelHashLength]
	}
	return VirtualMachineClassInventoryClassLabelPrefix + className
}
