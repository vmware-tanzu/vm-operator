// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"fmt"
	"path"
	"unicode/utf8"

	"k8s.io/apimachinery/pkg/util/validation/field"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

// maxExtraConfigValueLength is the longest value a class may supply in
// spec.advanced.extraConfig. It is the longest value a policy can name in
// allowed, so a longer one could not be fixed.
const maxExtraConfigValueLength = 1024

// validateAdvancedPolicies checks the relationships between the fields of
// spec.advanced that CEL cannot evaluate: string patterns use path.Match, and
// every default must satisfy the policy that surrounds it.
func validateAdvancedPolicies(class, old *vmopv1.VirtualMachineClass) field.ErrorList {
	advanced := class.Spec.Advanced
	if advanced == nil {
		return nil
	}

	p := field.NewPath("spec", "advanced")
	var errs field.ErrorList
	errs = append(errs, validatePNUMANodeAffinity(p.Child("pnumaNodeAffinity"), advanced.PNUMANodeAffinity)...)
	errs = append(errs, validateExtraConfig(p.Child("extraConfig"), advanced.ExtraConfig, oldExtraConfigKeys(old))...)
	return errs
}

func validatePNUMANodeAffinity(p *field.Path, policy *vmopv1.Int32ListPolicy) field.ErrorList {
	if policy == nil || policy.Default == nil {
		return nil
	}
	errs := validateDefaultCount(p, policy.Count, len(*policy.Default), "values")
	for i, value := range *policy.Default {
		ip := p.Child("default").Index(i)
		if containsInt32(policy.Denied, value) {
			errs = append(errs, field.Invalid(ip, value, "default value is denied"))
		}
		if policy.Allowed != nil && !containsInt32(*policy.Allowed, value) {
			errs = append(errs, field.Invalid(ip, value, "default value is not allowed"))
		}
	}
	return errs
}

func containsInt32(values []int32, value int32) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}

// oldExtraConfigKeys returns the default keys already stored on a class, which
// an update does not hold to the key ownership rules again: conversion can have
// promoted them, and an edit elsewhere must not be refused for them.
func oldExtraConfigKeys(old *vmopv1.VirtualMachineClass) map[string]bool {
	keys := map[string]bool{}
	if old != nil && old.Spec.Advanced != nil && old.Spec.Advanced.ExtraConfig != nil {
		for _, item := range old.Spec.Advanced.ExtraConfig.Default {
			keys[item.Key] = true
		}
	}
	return keys
}

func validateExtraConfig(p *field.Path, policy *vmopv1.ExtraConfigListPolicy, stored map[string]bool) field.ErrorList {
	if policy == nil {
		return nil
	}

	var errs field.ErrorList
	allowed := policy.Allowed
	for i, entry := range policyAllowed(allowed) {
		ep := p.Child("allowed").Index(i)
		errs = append(errs, validateProfileNamePattern(ep.Child("key"), entry.Key)...)
		errs = append(errs, validateStringPolicy(ep.Child("value"), entry.Value)...)
	}
	for i, entry := range policy.Denied {
		errs = append(errs, validateProfileNamePattern(p.Child("denied").Index(i).Child("key"), entry.Key)...)
	}
	if len(policy.Default) > 0 {
		errs = append(errs, validateDefaultCount(p, policy.Count, len(policy.Default), "items")...)
	}

	errs = append(errs, validateAllowedCounts(p, policy)...)

	typedKeys := vmopv1util.AdvancedVMXKeyMap()
	seenKeys := map[string]bool{}
	for i, item := range policy.Default {
		ip := p.Child("default").Index(i)
		if item.Key == "" || seenKeys[item.Key] {
			errs = append(errs, field.Invalid(ip.Child("key"), item.Key, "default keys must be non-empty and unique"))
			continue
		}
		seenKeys[item.Key] = true
		if n := utf8.RuneCountInString(item.Value); n > maxExtraConfigValueLength {
			// Not Invalid, which would repeat the value in the message.
			errs = append(errs, field.Forbidden(ip.Child("value"), fmt.Sprintf(
				"the value of key %q has %d characters, more than the limit of %d; set it in spec.configSpec.extraConfig instead",
				item.Key, n, maxExtraConfigValueLength)))
			continue
		}
		if stored[item.Key] {
			// Already on the class; only the policy relations below apply.
			errs = append(errs, validateExtraConfigDefault(ip, policy, allowed, item)...)
			continue
		}
		// A VM cannot set these through extraConfig, so a class cannot default
		// them there either: a typed field, or the system, owns the key.
		if _, typed := typedKeys[item.Key]; typed {
			errs = append(errs, field.Invalid(ip.Child("key"), item.Key,
				"set this value with the typed field in spec.advanced instead"))
			continue
		}
		if vmopv1.IsSystemReservedExtraConfigKey(item.Key) || vmopv1.IsEthernetDeviceKey(item.Key) {
			errs = append(errs, field.Invalid(ip.Child("key"), item.Key, "key is reserved"))
			continue
		}
		errs = append(errs, validateExtraConfigDefault(ip, policy, allowed, item)...)
	}
	return errs
}

// validateAllowedCounts checks the count of each allowed entry against the
// default items it applies to. The first entry that matches an item applies to
// it, as for the item's value. Like the list's own count, it applies only when
// the class supplies a default list.
func validateAllowedCounts(p *field.Path, policy *vmopv1.ExtraConfigListPolicy) field.ErrorList {
	if len(policy.Default) == 0 || policy.Allowed == nil {
		return nil
	}
	matched := make([]int, len(*policy.Allowed))
	for _, item := range policy.Default {
		for i := range *policy.Allowed {
			if matchesKey((*policy.Allowed)[i].Key, item.Key) {
				matched[i]++
				break
			}
		}
	}
	var errs field.ErrorList
	for i, entry := range *policy.Allowed {
		count := entry.Count
		if count == nil {
			continue
		}
		cp := p.Child("allowed").Index(i).Child("count")
		if count.Min != nil && int64(matched[i]) < int64(*count.Min) {
			errs = append(errs, field.Invalid(cp.Child("min"), *count.Min,
				fmt.Sprintf("the default list has %d matching items, fewer than count.min", matched[i])))
		}
		if count.Max != nil && int64(matched[i]) > int64(*count.Max) {
			errs = append(errs, field.Invalid(cp.Child("max"), *count.Max,
				fmt.Sprintf("the default list has %d matching items, more than count.max", matched[i])))
		}
	}
	return errs
}

// validateExtraConfigDefault checks one default item against the denied
// matchers, the first matching allowed entry and that entry's value policy.
func validateExtraConfigDefault(
	ip *field.Path,
	policy *vmopv1.ExtraConfigListPolicy,
	allowed *[]vmopv1.ExtraConfigAllowed,
	item vmopv1common.KeyValuePair) field.ErrorList {

	if matchesAnyExtraConfig(policy.Denied, item.Key) {
		return field.ErrorList{field.Invalid(ip.Child("key"), item.Key, "default key is denied")}
	}
	if allowed == nil {
		return nil
	}
	entry := firstExtraConfigEntry(*allowed, item.Key)
	if entry == nil {
		return field.ErrorList{field.Invalid(ip.Child("key"), item.Key, "default key is not allowed")}
	}
	return validateValueAgainstPolicy(ip.Child("value"), entry.Value, item.Value)
}

func policyAllowed(allowed *[]vmopv1.ExtraConfigAllowed) []vmopv1.ExtraConfigAllowed {
	if allowed == nil {
		return nil
	}
	return *allowed
}

// matchesKey reports whether an unset pattern, or one that matches key, applies.
// A malformed pattern never matches; the pattern check reports it.
func matchesKey(pattern *string, key string) bool {
	if pattern == nil {
		return true
	}
	ok, err := path.Match(*pattern, key)
	return err == nil && ok
}

func matchesAnyExtraConfig(matchers []vmopv1.ExtraConfigMatcher, key string) bool {
	for _, m := range matchers {
		if matchesKey(m.Key, key) {
			return true
		}
	}
	return false
}

func firstExtraConfigEntry(entries []vmopv1.ExtraConfigAllowed, key string) *vmopv1.ExtraConfigAllowed {
	for i := range entries {
		if matchesKey(entries[i].Key, key) {
			return &entries[i]
		}
	}
	return nil
}

// validateStringPolicy checks the patterns of a string policy and that its
// default passes them.
func validateStringPolicy(p *field.Path, policy *vmopv1.StringPolicy) field.ErrorList {
	if policy == nil {
		return nil
	}
	var errs field.ErrorList
	if policy.Allowed != nil {
		for i, pattern := range *policy.Allowed {
			errs = append(errs, validateProfileNamePattern(p.Child("allowed").Index(i), &pattern)...)
		}
	}
	for i, pattern := range policy.Denied {
		errs = append(errs, validateProfileNamePattern(p.Child("denied").Index(i), &pattern)...)
	}
	if len(errs) == 0 && policy.Default != nil {
		errs = append(errs, validateValueAgainstPolicy(p.Child("default"), policy, *policy.Default)...)
	}
	return errs
}

// validateValueAgainstPolicy checks a value against the denied and allowed
// patterns of a string policy. Denied is checked first.
func validateValueAgainstPolicy(p *field.Path, policy *vmopv1.StringPolicy, value string) field.ErrorList {
	if policy == nil {
		return nil
	}
	for _, pattern := range policy.Denied {
		if matchesKey(&pattern, value) {
			return field.ErrorList{field.Invalid(p, value, fmt.Sprintf("value matches denied pattern %q", pattern))}
		}
	}
	if policy.Allowed != nil {
		for _, pattern := range *policy.Allowed {
			if matchesKey(&pattern, value) {
				return nil
			}
		}
		return field.ErrorList{field.Invalid(p, value, "value matches no allowed pattern")}
	}
	return nil
}
