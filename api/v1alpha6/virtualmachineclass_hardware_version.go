// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
)

const (
	classConfigSpecVersionKey  = "version"
	classConfigSpecTypeNameKey = "_typeName"
	classConfigSpecTypeName    = "VirtualMachineConfigSpec"
	classHardwareVersionPrefix = "vmx-"
)

// ClassHardwareVersionFromConfigSpec moves the hardware version out of the
// raw configSpec of an older class API. A configSpec "version" of vmx-N
// becomes the range {default: N} and is removed from the returned configSpec;
// no version, or one that is not a valid vmx-N, becomes the range {} and
// leaves the configSpec untouched. It never fails and returns new bytes only
// when it removes the version.
func ClassHardwareVersionFromConfigSpec(
	raw json.RawMessage) (*IntRange, json.RawMessage) {

	if len(raw) == 0 {
		return &IntRange{}, raw
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return &IntRange{}, raw
	}
	data, ok := obj[classConfigSpecVersionKey]
	if !ok {
		return &IntRange{}, raw
	}
	var str string
	if err := json.Unmarshal(data, &str); err != nil {
		return &IntRange{}, raw
	}
	n, ok := parseClassHardwareVersion(str)
	if !ok {
		return &IntRange{}, raw
	}
	delete(obj, classConfigSpecVersionKey)
	out, err := json.Marshal(obj)
	if err != nil {
		return &IntRange{}, raw
	}
	return &IntRange{Default: &n}, out
}

// ClassConfigSpecWithHardwareVersion renders the default of a class's
// hardware version range back into the raw configSpec an older class API
// reads. A range with no default, or one that is not a valid hardware version,
// leaves the configSpec untouched. The input is never modified.
func ClassConfigSpecWithHardwareVersion(
	raw json.RawMessage, version *IntRange) json.RawMessage {

	if version == nil || version.Default == nil || *version.Default < 1 {
		return raw
	}
	obj := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
			return raw
		}
	}
	if len(raw) == 0 {
		// A configSpec that has content keeps exactly the fields it has;
		// only one rendered from nothing needs its type name.
		obj[classConfigSpecTypeNameKey] = json.RawMessage(
			strconv.Quote(classConfigSpecTypeName))
	}
	obj[classConfigSpecVersionKey] = json.RawMessage(
		strconv.Quote(fmt.Sprintf("%s%d", classHardwareVersionPrefix, *version.Default)))
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}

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

// isBareClassConfigSpec returns true when a raw configSpec carries no field
// other than its type name.
func isBareClassConfigSpec(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return false
	}
	for k := range obj {
		if k != classConfigSpecTypeNameKey {
			return false
		}
	}
	return true
}

// restoreClassHardwareVersion restores the hardware version range an older API
// can only see the default of. When the older writer left the projected
// default alone, the preserved range is restored. When it changed or removed
// the default, the writer's default wins: a changed default keeps the
// preserved bounds that still hold, and a removed one leaves {}, since bounds
// need a default.
func restoreClassHardwareVersion(dst, preserved, projected *VirtualMachineClassSpec) {
	if apiequality.Semantic.DeepEqual(dst.Hardware.Version, projected.Hardware.Version) {
		dst.Hardware.Version = copyIntRange(preserved.Hardware.Version)
		// The older API's configSpec carries the version the hub keeps in the
		// range. A configSpec that holds nothing else is the one the version
		// was rendered into, so it goes back to what the hub had.
		if isBareClassConfigSpec(dst.ConfigSpec) {
			dst.ConfigSpec = preserved.ConfigSpec
		}
		return
	}
	if dst.Hardware.Version == nil || dst.Hardware.Version.Default == nil {
		dst.Hardware.Version = &IntRange{}
		return
	}
	restored := copyIntRange(preserved.Hardware.Version)
	if restored == nil {
		restored = &IntRange{}
	}
	def := *dst.Hardware.Version.Default
	restored.Default = &def
	if restored.Min != nil && def < *restored.Min {
		restored.Min = nil
	}
	if restored.Max != nil && def > *restored.Max {
		restored.Max = nil
	}
	dst.Hardware.Version = restored
}

func copyIntRange(in *IntRange) *IntRange {
	if in == nil {
		return nil
	}
	return in.DeepCopy()
}
