// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	classConfigSpecVersionKey  = "version"
	classHardwareVersionPrefix = "vmx-"
)

// ClassHardwareVersionDefault returns the hardware version a class supplies
// to its VMs, or 0 when it supplies none.
func ClassHardwareVersionDefault(spec *VirtualMachineClassSpec) int32 {
	if spec == nil || spec.Hardware.Version == nil ||
		spec.Hardware.Version.Default == nil || *spec.Hardware.Version.Default < 1 {

		return 0
	}
	return *spec.Hardware.Version.Default
}

// ClassHardwareVersionString returns the vmx-N form of the hardware version a
// class supplies to its VMs, or "" when it supplies none.
func ClassHardwareVersionString(spec *VirtualMachineClassSpec) string {
	v := ClassHardwareVersionDefault(spec)
	if v == 0 {
		return ""
	}
	return fmt.Sprintf("%s%d", classHardwareVersionPrefix, v)
}

// promoteClassHardwareVersion moves a ConfigSpec version of vmx-N into the
// class's hardware version range as its default and removes it from the
// document. No version, or one that is not a valid vmx-N, gives the range {}
// and leaves the document alone: conversion never fails on it.
func promoteClassHardwareVersion(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument) error {
	// Generated converters do not clear fields absent from the old API when
	// the destination is reused. Start from the old wire's values.
	spec.Hardware.Version = &IntRange{}
	var version string
	if ok, err := doc.Get(classConfigSpecVersionKey, &version); err == nil && ok {
		if n, valid := parseClassHardwareVersion(version); valid {
			spec.Hardware.Version.Default = &n
			return doc.Delete(classConfigSpecVersionKey)
		}
	}
	return nil
}

// projectHardwareVersion renders the default of the class's hardware
// version range into the ConfigSpec document as vmx-N. A range without a
// default renders nothing.
func (p classProjection) projectHardwareVersion(spec *VirtualMachineClassSpec) error {
	if version := ClassHardwareVersionString(spec); version != "" {
		return p.set(classConfigSpecVersionKey, version)
	}
	return nil
}

func parseClassHardwareVersion(s string) (int32, bool) {
	if !strings.HasPrefix(s, classHardwareVersionPrefix) {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimPrefix(s, classHardwareVersionPrefix), 10, 32)
	if err != nil || n < 1 || n > math.MaxInt32 {
		return 0, false
	}
	return int32(n), true
}
