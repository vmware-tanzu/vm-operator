// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	apiequality "k8s.io/apimachinery/pkg/api/equality"

	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
)

// classVMXKey returns the ConfigSpec extraConfig key of a class advanced
// field. The key is the vmx tag of the VM spec's field of the same name, so a
// class and a VM always name the same setting.
func classVMXKey(fieldName string) string {
	f, ok := reflect.TypeOf(VirtualMachineAdvancedSpec{}).FieldByName(fieldName)
	if !ok || f.Tag.Get("vmx") == "" {
		panic(fmt.Sprintf("VirtualMachineAdvancedSpec has no vmx field %q", fieldName))
	}
	return f.Tag.Get("vmx")
}

var classPNUMANodeAffinityKey = classVMXKey("PNUMANodeAffinity")

type classAdvancedBoolField struct {
	key    string
	policy **BoolPolicy
}

func classAdvancedBoolFields(a *VirtualMachineClassAdvancedPolicy) []classAdvancedBoolField {
	return []classAdvancedBoolField{
		{classVMXKey("PreferHTEnabled"), &a.PreferHTEnabled},
		{classVMXKey("HugePages1GEnabled"), &a.HugePages1GEnabled},
		{classVMXKey("TimeTrackerLowLatencyEnabled"), &a.TimeTrackerLowLatencyEnabled},
		{classVMXKey("CPUAffinityExclusiveNoStatsEnabled"), &a.CPUAffinityExclusiveNoStatsEnabled},
		{classVMXKey("VMXSwapEnabled"), &a.VMXSwapEnabled},
	}
}

func promoteClassAdvanced(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument) error {
	spec.Advanced = nil
	a := &VirtualMachineClassAdvancedPolicy{}
	var entries []json.RawMessage
	// Unsupported legacy shapes remain in the residual document.
	if _, err := doc.Get("extraConfig", &entries); err != nil {
		entries = nil
	}
	counts := map[string]int{}
	for _, raw := range entries {
		var item struct {
			Key *string `json:"key"`
		}
		if json.Unmarshal(raw, &item) == nil && item.Key != nil {
			counts[*item.Key]++
		}
	}
	var residual []json.RawMessage
	var defaults []vmopv1common.KeyValuePair
	for _, raw := range entries {

		item, err := classExtraConfigStringItem(raw)
		if err != nil || item == nil || counts[item.Key] != 1 {
			residual = append(residual, raw)
			continue
		}
		key, value := item.Key, item.Value
		supported := true

		promoted := false
		for _, f := range classAdvancedBoolFields(a) {
			if key != f.key {
				continue
			}
			// Only the spellings that projection writes round trip.
			switch strings.ToLower(value) {
			case "true":
				*f.policy = FixedClassBool(true)
				promoted = true
			case "false":
				*f.policy = FixedClassBool(false)
				promoted = true
			}
			supported = false
			break
		}
		if key == classPNUMANodeAffinityKey {

			if members := classNUMAMembers(value); members != nil {
				a.PNUMANodeAffinity = fixedClassNUMAPolicy(members)
				promoted = true
			}

			supported = false
		}
		if promoted {
			continue
		}
		if !supported {
			residual = append(residual, raw)
			continue
		}
		// Keys the VM API reserves, items a fixed policy can't hold, and lists
		// longer than the CRD allows stay in the raw ConfigSpec as they were.
		if classExtraConfigKeyStaysRaw(key) || !classExtraConfigCanBeFixed(key, value) ||
			len(defaults) >= classExtraConfigMaxDefaults {
			residual = append(residual, raw)
			continue
		}
		defaults = append(defaults, vmopv1common.KeyValuePair{Key: key, Value: value})
	}
	if len(defaults) > 0 {
		a.ExtraConfig = fixedClassExtraConfigPolicy(defaults)
	}
	if len(residual) > 0 {
		if err := doc.Set("extraConfig", residual); err != nil {
			return err
		}
	} else if len(entries) > 0 {
		if err := doc.Delete("extraConfig"); err != nil {
			return err
		}
	}
	if a.PNUMANodeAffinity != nil || a.ExtraConfig != nil {
		spec.Advanced = a
	}
	for _, f := range classAdvancedBoolFields(a) {
		if *f.policy != nil {
			spec.Advanced = a
			break
		}
	}
	return nil
}

func projectClassAdvanced(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument) error {
	a := spec.Advanced
	if a == nil {
		return nil
	}
	values := []vmopv1common.KeyValuePair{}
	if a.ExtraConfig != nil {
		values = append(values, a.ExtraConfig.Default...)
	}
	for _, f := range classAdvancedBoolFields(a) {
		if *f.policy != nil && (*f.policy).Default != nil {
			values = append(values, vmopv1common.KeyValuePair{Key: f.key, Value: strings.ToUpper(strconv.FormatBool(*(*f.policy).Default))})
		}
	}
	if a.PNUMANodeAffinity != nil && a.PNUMANodeAffinity.Default != nil {
		parts := []string{}
		for _, n := range *a.PNUMANodeAffinity.Default {
			parts = append(parts, strconv.FormatInt(int64(n), 10))
		}
		values = append(values, vmopv1common.KeyValuePair{Key: classPNUMANodeAffinityKey, Value: strings.Join(parts, ",")})
	}

	if len(values) == 0 {
		return nil
	}
	entries, ok := classExtraConfigEntries(doc)
	if !ok {
		// An older writer may have stored an unsupported bag shape. Keep it
		// intact instead of fabricating a valid replacement; the conversion
		// annotation retains policies that cannot be projected into this bag.
		return nil
	}
	entries, err := overlayClassExtraConfig(entries, values)
	if err != nil {
		return err
	}

	if len(entries) > 0 {
		return doc.Set("extraConfig", entries)
	}
	return nil
}

func restoreClassAdvanced(dst, preserved, projected *VirtualMachineClassSpec) {
	if preserved.Advanced == nil {
		return
	}
	wasAbsent := dst.Advanced == nil
	if dst.Advanced == nil {
		dst.Advanced = &VirtualMachineClassAdvancedPolicy{}
	}
	p := projected.Advanced
	if p == nil {
		p = &VirtualMachineClassAdvancedPolicy{}
	}
	d, a := dst.Advanced, preserved.Advanced
	ds, as, ps := classAdvancedBoolFields(d), classAdvancedBoolFields(a), classAdvancedBoolFields(p)
	for i := range ds {
		restoreUnchangedClassPolicy(ds[i].policy, *as[i].policy, *ps[i].policy)
	}
	restoreUnchangedClassPolicy(&d.PNUMANodeAffinity, a.PNUMANodeAffinity, p.PNUMANodeAffinity)
	// A policy whose settings an older writer changed keeps the fixed shape that
	// promotion gave it, as for the class's size and devices.
	if !rawExtraConfigDefaultChanged(a.ExtraConfig, dst, projected) {
		restoreUnchangedClassPolicy(&d.ExtraConfig, a.ExtraConfig, p.ExtraConfig)
	}
	if wasAbsent && apiequality.Semantic.DeepEqual(d, &VirtualMachineClassAdvancedPolicy{}) && !apiequality.Semantic.DeepEqual(a, &VirtualMachineClassAdvancedPolicy{}) {
		dst.Advanced = nil
	}
}

// rawExtraConfigDefaultChanged reports whether an older writer changed or
// removed a default item of the preserved policy that conversion leaves in the
// raw ConfigSpec, because it is too long for a fixed policy. Such an edit does
// not show up as a change to the typed policy.
func rawExtraConfigDefaultChanged(
	preserved *ExtraConfigListPolicy,
	written, projected *VirtualMachineClassSpec) bool {

	if preserved == nil {
		return false
	}
	var writtenValues, projectedValues map[string]string
	for _, item := range preserved.Default {
		if !classExtraConfigKeyStaysRaw(item.Key) && classExtraConfigCanBeFixed(item.Key, item.Value) {
			continue
		}
		if writtenValues == nil {
			writtenValues, projectedValues = classRawExtraConfigValues(written), classRawExtraConfigValues(projected)
		}
		writtenValue, isWritten := writtenValues[item.Key]
		projectedValue, isProjected := projectedValues[item.Key]
		if writtenValue != projectedValue || isWritten != isProjected {
			return true
		}
	}
	return false
}

// withoutRebuildableExtraConfig returns the advanced policies to store in the
// conversion annotation. An ExtraConfig policy that promotion rebuilds from the
// rendered ConfigSpec is left out: it would repeat every key and value of the
// class, and an annotation over the API server's size limit makes the class
// unreadable through the older API versions.
func withoutRebuildableExtraConfig(in *VirtualMachineClassSpec) *VirtualMachineClassAdvancedPolicy {
	a := in.Advanced
	if a == nil || a.ExtraConfig == nil || len(a.ExtraConfig.Default) == 0 ||
		!apiequality.Semantic.DeepEqual(a.ExtraConfig, fixedClassExtraConfigPolicy(a.ExtraConfig.Default)) {
		return a
	}
	doc, err := ParseClassConfigSpec(in.ConfigSpec)
	if err != nil || projectClassAdvanced(in, doc) != nil {
		return a
	}
	rebuilt := &VirtualMachineClassSpec{}
	if promoteClassAdvanced(rebuilt, doc) != nil || rebuilt.Advanced == nil ||
		!apiequality.Semantic.DeepEqual(rebuilt.Advanced.ExtraConfig, a.ExtraConfig) {
		return a
	}
	stored := *a
	stored.ExtraConfig = nil
	if apiequality.Semantic.DeepEqual(stored, VirtualMachineClassAdvancedPolicy{}) {
		return nil
	}
	return &stored
}

// withRebuiltExtraConfig is the inverse of withoutRebuildableExtraConfig: a
// preserved spec with no ExtraConfig policy takes the one that promotion built
// from the older object. When the class had no policy and an older writer added
// items, the result is the same, because those items are fixed too.
func withRebuiltExtraConfig(preserved, promoted *VirtualMachineClassSpec) *VirtualMachineClassSpec {
	if promoted.Advanced == nil || promoted.Advanced.ExtraConfig == nil ||
		(preserved.Advanced != nil && preserved.Advanced.ExtraConfig != nil) {
		return preserved
	}
	out := preserved.DeepCopy()
	if out.Advanced == nil {
		out.Advanced = &VirtualMachineClassAdvancedPolicy{}
	}
	out.Advanced.ExtraConfig = promoted.Advanced.ExtraConfig.DeepCopy()
	return out
}

// classRawExtraConfigValues returns the string values of the extraConfig items
// in the raw ConfigSpec of a class, by key.
func classRawExtraConfigValues(spec *VirtualMachineClassSpec) map[string]string {
	values := map[string]string{}
	if len(spec.ConfigSpec) == 0 {
		return values
	}
	doc, err := ParseClassConfigSpec(spec.ConfigSpec)
	if err != nil {
		return values
	}
	entries, ok := classExtraConfigEntries(doc)
	if !ok {
		return values
	}
	for _, raw := range entries {
		if item, err := classExtraConfigStringItem(raw); err == nil && item != nil {
			values[item.Key] = item.Value
		}
	}
	return values
}

// fixedClassExtraConfigPolicy returns the policy of a converted class: the
// given items, each allowed with its own value only. A v1alpha5 VM had no
// ExtraConfig list, so the class was the only source of these items.
func fixedClassExtraConfigPolicy(items []vmopv1common.KeyValuePair) *ExtraConfigListPolicy {
	allowed := make([]ExtraConfigAllowed, len(items))
	for i, item := range items {
		key := escapeMatchPattern(item.Key)
		value, values := item.Value, []string{escapeMatchPattern(item.Value)}
		allowed[i] = ExtraConfigAllowed{
			ExtraConfigMatcher: ExtraConfigMatcher{Key: &key},
			Value:              &StringPolicy{Default: &value, Allowed: &values},
		}
	}
	return &ExtraConfigListPolicy{Default: items, Allowed: &allowed}
}

// fixedClassNUMAPolicy returns the NUMA affinity policy of a converted class,
// which allows only the nodes the class supplies.
func fixedClassNUMAPolicy(members *[]int32) *Int32ListPolicy {
	if members == nil {
		return &Int32ListPolicy{}
	}
	allowed := slices.Clone(*members)
	return &Int32ListPolicy{Default: members, Allowed: &allowed}
}

// classExtraConfigCanBeFixed reports whether an item fits in an allowed entry:
// the key is not empty, and neither pattern is longer than the CRD allows.
func classExtraConfigCanBeFixed(key, value string) bool {
	return key != "" &&
		utf8.RuneCountInString(escapeMatchPattern(key)) <= classExtraConfigMaxKeyPattern &&
		utf8.RuneCountInString(escapeMatchPattern(value)) <= classExtraConfigMaxValuePattern
}

func decodeClassExtraConfigString(raw json.RawMessage, value *string) bool {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return false
	}
	if json.Unmarshal(raw, value) == nil {
		return true
	}
	var typed map[string]json.RawMessage
	if json.Unmarshal(raw, &typed) != nil || len(typed) != 2 {
		return false
	}
	var name string
	return json.Unmarshal(typed["_typeName"], &name) == nil && name == "string" && !bytes.Equal(bytes.TrimSpace(typed["_value"]), []byte("null")) && json.Unmarshal(typed["_value"], value) == nil
}

// overlayClassExtraConfig decodes each raw entry once. Targeted duplicates
// contribute unknown sibling fields to one replacement; untouched duplicates
// and unsupported entries retain their original order and JSON. Typed keys use
// their last value and appear in last-occurrence order, matching repeated overlay.
func overlayClassExtraConfig(entries []json.RawMessage, values []vmopv1common.KeyValuePair) ([]json.RawMessage, error) {
	last := make(map[string]int, len(values))
	for i, value := range values {
		last[value.Key] = i
	}
	items := make(map[string]map[string]json.RawMessage, len(last))
	result := make([]json.RawMessage, 0, len(entries)+len(last))
	for _, raw := range entries {
		var candidate map[string]json.RawMessage
		var key string
		if json.Unmarshal(raw, &candidate) != nil || bytes.Equal(bytes.TrimSpace(candidate["key"]), []byte("null")) || json.Unmarshal(candidate["key"], &key) != nil {
			result = append(result, raw)
			continue
		}
		if _, targeted := last[key]; !targeted {
			result = append(result, raw)
			continue
		}
		item := items[key]
		if item == nil {
			item = map[string]json.RawMessage{}
			items[key] = item
		}
		for name, field := range candidate {
			item[name] = field
		}
	}
	for i, value := range values {
		if last[value.Key] != i {
			continue
		}
		item := items[value.Key]
		if item == nil {
			item = map[string]json.RawMessage{}
		}
		if _, ok := item["_typeName"]; !ok {
			item["_typeName"] = json.RawMessage(`"OptionValue"`)
		}
		key, err := json.Marshal(value.Key)
		if err != nil {
			return nil, fmt.Errorf("encode class ExtraConfig key %q: %w", value.Key, err)
		}
		item["key"] = key
		encodedValue, err := json.Marshal(map[string]string{"_typeName": "string", "_value": value.Value})
		if err != nil {
			return nil, fmt.Errorf("encode class ExtraConfig value of key %q: %w", value.Key, err)
		}
		item["value"] = encodedValue
		raw, err := json.Marshal(item)
		if err != nil {
			return nil, fmt.Errorf("encode class ExtraConfig item %q: %w", value.Key, err)
		}
		result = append(result, raw)
	}
	return result, nil
}

func classExtraConfigStringItem(raw json.RawMessage) (*vmopv1common.KeyValuePair, error) {
	var item map[string]json.RawMessage
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, fmt.Errorf("decode class ExtraConfig item: %w", err)
	}
	return classExtraConfigStringFields(item), nil
}

// classExtraConfigStringFields returns nil for options with unsupported value
// types or unknown metadata, so their original JSON remains in ConfigSpec.
func classExtraConfigStringFields(item map[string]json.RawMessage) *vmopv1common.KeyValuePair {
	var result vmopv1common.KeyValuePair
	if bytes.Equal(bytes.TrimSpace(item["key"]), []byte("null")) || json.Unmarshal(item["key"], &result.Key) != nil || !decodeClassExtraConfigString(item["value"], &result.Value) {
		return nil
	}
	if rawType, ok := item["_typeName"]; ok {
		var name string
		if json.Unmarshal(rawType, &name) != nil || name != "OptionValue" {
			return nil
		}
	}
	for name := range item {
		if name != "key" && name != "value" && name != "_typeName" {
			return nil
		}
	}
	return &result
}

func classNUMAMembers(value string) *[]int32 {
	members := []int32{}
	if value == "" {
		return &members
	}
	seen := map[int32]bool{}
	for _, part := range strings.Split(value, ",") {
		n, err := strconv.ParseInt(strings.TrimSpace(part), 10, 32)
		if err != nil || n < 0 || seen[int32(n)] {
			return nil
		}
		members = append(members, int32(n))
		seen[int32(n)] = true
	}
	return &members
}

// classExtraConfigEntries returns the raw extraConfig list of a ConfigSpec
// document. A missing or null extraConfig is an empty list. It reports false
// when extraConfig is present but is not a list, such as an object, which typed
// defaults cannot be written into.
func classExtraConfigEntries(doc *ClassConfigSpecDocument) ([]json.RawMessage, bool) {
	var entries []json.RawMessage
	if _, err := doc.Get("extraConfig", &entries); err != nil {
		return nil, false
	}
	return entries, true
}

// classExtraConfigUnprojectable reports whether the raw ConfigSpec has an
// extraConfig that typed advanced defaults cannot be written into, because the
// ConfigSpec is unreadable or extraConfig is not a list. Conversion keeps such a
// ConfigSpec with the preserved policies, so restore can tell which of them an
// older writer left alone.
func classExtraConfigUnprojectable(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	doc, err := ParseClassConfigSpec(raw)
	if err != nil {
		return true
	}
	_, ok := classExtraConfigEntries(doc)
	return !ok
}

// classExtraConfigMaxDefaults is the MaxItems of ExtraConfigListPolicy.Default.
const classExtraConfigMaxDefaults = 256

// The MaxLength of ExtraConfigMatcher.Key and of the items of
// StringPolicy.Allowed.
const (
	classExtraConfigMaxKeyPattern   = 512
	classExtraConfigMaxValuePattern = 1024
)

// classExtraConfigKeyStaysRaw reports whether a key is one the VM's
// spec.advanced.extraConfig does not accept, so it is not promoted into a class
// default: a key the system reserves, or one in the per-NIC namespace. The rules
// are the VM webhook's own.
func classExtraConfigKeyStaysRaw(key string) bool {
	return IsSystemReservedExtraConfigKey(key) || IsEthernetDeviceKey(key)
}

// classAdvancedSuppliedKeys returns the extraConfig keys that a typed default in
// spec.advanced supplies, so a raw copy of the same key is stale.
func classAdvancedSuppliedKeys(a *VirtualMachineClassAdvancedPolicy) []string {
	if a == nil {
		return nil
	}
	var keys []string
	for _, f := range classAdvancedBoolFields(a) {
		if ClassBoolDefault(*f.policy) != nil {
			keys = append(keys, f.key)
		}
	}
	if a.PNUMANodeAffinity != nil && a.PNUMANodeAffinity.Default != nil {
		keys = append(keys, classPNUMANodeAffinityKey)
	}
	if a.ExtraConfig != nil {
		for _, item := range a.ExtraConfig.Default {
			keys = append(keys, item.Key)
		}
	}
	return keys
}

// DropElevatedClassExtraConfig removes from the class's raw ConfigSpec every
// extraConfig item whose key a typed default in spec.advanced supplies, and
// reports whether it removed any. A ConfigSpec that cannot be edited is left as
// it is.
func DropElevatedClassExtraConfig(spec *VirtualMachineClassSpec) bool {
	supplied := classAdvancedSuppliedKeys(spec.Advanced)
	if len(supplied) == 0 || len(spec.ConfigSpec) == 0 {
		return false
	}
	doc, err := ParseClassConfigSpec(spec.ConfigSpec)
	if err != nil {
		return false
	}
	entries, ok := classExtraConfigEntries(doc)
	if !ok || len(entries) == 0 {
		return false
	}
	kept := make([]json.RawMessage, 0, len(entries))
	for _, raw := range entries {
		var item struct {
			Key *string `json:"key"`
		}
		if json.Unmarshal(raw, &item) == nil && item.Key != nil && slices.Contains(supplied, *item.Key) {
			continue
		}
		kept = append(kept, raw)
	}
	if len(kept) == len(entries) {
		return false
	}
	if len(kept) > 0 {
		err = doc.Set("extraConfig", kept)
	} else {
		err = doc.Delete("extraConfig")
	}
	if err != nil {
		return false
	}
	out, err := doc.Marshal()
	if err != nil {
		return false
	}
	spec.ConfigSpec = out
	return true
}

// classAdvancedRawKeys splits the raw extraConfig keys that a typed field in
// spec.advanced covers: the ones whose value the typed field can express, and
// the ones it cannot, such as a duplicated key or a value of "AUTO".
func classAdvancedRawKeys(spec *VirtualMachineClassSpec) (expressible, unexpressible []string) {
	if len(spec.ConfigSpec) == 0 {
		return nil, nil
	}
	doc, err := ParseClassConfigSpec(spec.ConfigSpec)
	if err != nil {
		return nil, nil
	}
	entries, ok := classExtraConfigEntries(doc)
	if !ok || len(entries) == 0 {
		return nil, nil
	}
	typed := []string{classPNUMANodeAffinityKey}
	for _, f := range classAdvancedBoolFields(&VirtualMachineClassAdvancedPolicy{}) {
		typed = append(typed, f.key)
	}
	probe := &VirtualMachineClassSpec{ConfigSpec: spec.ConfigSpec}
	probeDoc, err := ParseClassConfigSpec(probe.ConfigSpec)
	if err != nil {
		return nil, nil
	}
	if err := promoteClassAdvanced(probe, probeDoc); err != nil {
		return nil, nil
	}
	supplied := classAdvancedSuppliedKeys(spec.Advanced)
	promoted := classAdvancedSuppliedKeys(probe.Advanced)
	for _, key := range typed {
		if slices.Contains(supplied, key) {
			continue
		}
		present := false
		for _, raw := range entries {
			var item struct {
				Key *string `json:"key"`
			}
			if json.Unmarshal(raw, &item) == nil && item.Key != nil && *item.Key == key {
				present = true
				break
			}
		}
		switch {
		case !present:
		case slices.Contains(promoted, key):
			expressible = append(expressible, key)
		default:
			unexpressible = append(unexpressible, key)
		}
	}

	// Any other key belongs in spec.advanced.extraConfig, unless it is one that
	// field does not accept.
	room := classExtraConfigMaxDefaults
	if spec.Advanced != nil && spec.Advanced.ExtraConfig != nil {
		room -= len(spec.Advanced.ExtraConfig.Default)
	}
	seen := map[string]bool{}
	for _, raw := range entries {
		item, err := classExtraConfigStringItem(raw)
		if err != nil || item == nil || item.Key == "" || seen[item.Key] ||
			slices.Contains(typed, item.Key) || classExtraConfigKeyStaysRaw(item.Key) ||
			slices.Contains(supplied, item.Key) {
			continue
		}
		seen[item.Key] = true
		switch {
		case !classExtraConfigCanBeFixed(item.Key, item.Value):
			unexpressible = append(unexpressible, item.Key)
		case slices.Contains(promoted, item.Key) && room > 0:
			expressible = append(expressible, item.Key)
			room--
		}
	}
	return expressible, unexpressible
}

// ExpressibleClassExtraConfigKeys returns the raw extraConfig keys that hold a
// value a typed field in spec.advanced can express. A v1alpha6 write must use
// the typed field for these. Call it after DropElevatedClassExtraConfig to see
// only the keys the typed fields do not already supply.
func ExpressibleClassExtraConfigKeys(spec *VirtualMachineClassSpec) []string {
	expressible, _ := classAdvancedRawKeys(spec)
	return expressible
}

// UnexpressibleClassExtraConfigKeys returns the raw extraConfig keys that a
// typed field in spec.advanced covers, but whose value in the class is one the
// typed field cannot express. They stay raw, so a write that keeps them gets a
// warning that names the key.
func UnexpressibleClassExtraConfigKeys(spec *VirtualMachineClassSpec) []string {
	_, unexpressible := classAdvancedRawKeys(spec)
	return unexpressible
}

// ClassConfigSpecHoldsOnlyLongExtraConfig reports whether a raw ConfigSpec has
// nothing but extraConfig items that conversion left there because they are too
// long for spec.advanced.extraConfig. Conversion elevates a shorter item and
// removes the emptied ConfigSpec, so such a ConfigSpec says no more about the
// class's other settings than having none.
func ClassConfigSpecHoldsOnlyLongExtraConfig(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	doc, err := ParseClassConfigSpec(raw)
	if err != nil {
		return false
	}
	for name := range doc.root {
		if name != "_typeName" && name != "extraConfig" {
			return false
		}
	}
	entries, ok := classExtraConfigEntries(doc)
	if !ok || len(entries) == 0 {
		return false
	}
	for _, entry := range entries {
		item, err := classExtraConfigStringItem(entry)
		if err != nil || item == nil || item.Key == "" ||
			classExtraConfigKeyStaysRaw(item.Key) || classExtraConfigCanBeFixed(item.Key, item.Value) {
			return false
		}
	}
	return true
}
