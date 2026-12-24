// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"encoding/json"
	"fmt"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
)

// A legacy class states its shares in the ConfigSpec allocations, as
// cpuAllocation.shares and memoryAllocation.shares: a level and, for the custom
// level, a count. Promotion moves a shares setting that a typed policy can
// express into resources.shares as a fixed policy, and projection writes the
// typed default back, as for the other elevated ConfigSpec paths.

const (
	classCPUSharesKey    = "cpuAllocation.shares"
	classMemorySharesKey = "memoryAllocation.shares"
)

// LegacyClassResourcesSet says, for each resource, whether a legacy class sets
// a request or a limit in policies.resources. A legacy class that does is
// converted to Normal shares by the provider whatever its ConfigSpec says
// (spec 015, T027), so its ConfigSpec shares are not promoted and stay raw.
type LegacyClassResourcesSet struct {
	CPU    bool
	Memory bool
}

// SharesLevelFromConfigSpec returns the class level a vSphere level names.
func sharesLevelFromConfigSpec(level string) (SharesLevel, bool) {
	switch level {
	case "low":
		return SharesLevelLow, true
	case "normal":
		return SharesLevelNormal, true
	case "high":
		return SharesLevelHigh, true
	case "custom":
		return SharesLevelCustom, true
	}
	return "", false
}

func sharesLevelToConfigSpec(level SharesLevel) (string, bool) {
	switch level {
	case SharesLevelLow:
		return "low", true
	case SharesLevelNormal:
		return "normal", true
	case SharesLevelHigh:
		return "high", true
	case SharesLevelCustom:
		return "custom", true
	}
	return "", false
}

type classSharesField struct {
	key    string
	policy **VirtualMachineClassSharesPolicy
}

func classSharesFields(spec *VirtualMachineClassSpec) []classSharesField {
	if spec.Resources.Shares == nil {
		return nil
	}
	return []classSharesField{
		{classCPUSharesKey, &spec.Resources.Shares.CPU},
		{classMemorySharesKey, &spec.Resources.Shares.Memory},
	}
}

// fixedClassShares is a policy that fixes the level, and the count of the
// custom level.
func fixedClassShares(level SharesLevel, count *int32) *VirtualMachineClassSharesPolicy {
	policy := &VirtualMachineClassSharesPolicy{
		Level: &SharesLevelPolicy{Default: &level, Allowed: &[]SharesLevel{level}},
	}
	if count != nil {
		n := *count
		policy.Value = &SharesValueRange{Min: &n, Max: &n, Default: &n}
	}
	return policy
}

// classSharesDefault returns the level and count a policy supplies. It reports
// false for a policy that supplies no level, or a custom level with no count.
func classSharesDefault(policy *VirtualMachineClassSharesPolicy) (SharesLevel, int32, bool) {
	if policy == nil || policy.Level == nil || policy.Level.Default == nil {
		return "", 0, false
	}
	level := *policy.Level.Default
	if level != SharesLevelCustom {
		return level, 0, true
	}
	if policy.Value == nil || policy.Value.Default == nil {
		return "", 0, false
	}
	return level, *policy.Value.Default, true
}

// promoteClassShares moves the ConfigSpec shares into resources.shares. A
// resource a legacy class sets in policies.resources, and a level or count a
// policy cannot express, stay raw.
func promoteClassShares(spec *VirtualMachineClassSpec, doc *ClassConfigSpecDocument, legacy LegacyClassResourcesSet) error {
	// Generated converters do not clear fields absent from the old API when the
	// destination is reused.
	spec.Resources.Shares = nil
	for _, resource := range []struct {
		key    string
		set    bool
		assign func(*VirtualMachineClassSharesPolicy)
	}{
		{classCPUSharesKey, legacy.CPU, func(p *VirtualMachineClassSharesPolicy) {
			ensureClassShares(spec).CPU = p
		}},
		{classMemorySharesKey, legacy.Memory, func(p *VirtualMachineClassSharesPolicy) {
			ensureClassShares(spec).Memory = p
		}},
	} {
		if resource.set {
			continue
		}
		var raw string
		if ok, err := doc.Get(resource.key+".level", &raw); err != nil || !ok {
			continue
		}
		level, ok := sharesLevelFromConfigSpec(raw)
		if !ok {
			continue
		}
		var count *int32
		if level == SharesLevelCustom {
			var n int32
			if ok, err := doc.Get(resource.key+".shares", &n); err != nil || !ok || n < 1 {
				continue
			}
			count = &n
		}
		// A count that comes with a preset level, which vCenter exports as
		// {level: normal, shares: 1000}, is dropped with the rest.
		resource.assign(fixedClassShares(level, count))
		if err := doc.Delete(resource.key); err != nil {
			return err
		}
	}
	return nil
}

func ensureClassShares(spec *VirtualMachineClassSpec) *VirtualMachineClassResourceShares {
	if spec.Resources.Shares == nil {
		spec.Resources.Shares = &VirtualMachineClassResourceShares{}
	}
	return spec.Resources.Shares
}

// projectClassShares writes the shares defaults into the ConfigSpec. A level
// the ConfigSpec cannot express, or a custom level with no count, is left out.
func (p classProjection) projectShares(spec *VirtualMachineClassSpec) error {
	for _, field := range classSharesFields(spec) {
		level, count, ok := classSharesDefault(*field.policy)
		if !ok {
			continue
		}
		name, ok := sharesLevelToConfigSpec(level)
		if !ok {
			if err := p.skip("unsupported class shares level %q", level); err != nil {
				return err
			}
			continue
		}
		if err := p.set(field.key+".level", name); err != nil {
			return err
		}
		if level == SharesLevelCustom {
			if err := p.set(field.key+".shares", count); err != nil {
				return err
			}
		}
	}
	return nil
}

// elevatedClassSharesKeys returns the ConfigSpec shares keys a typed default
// supplies.
func elevatedClassSharesKeys(spec *VirtualMachineClassSpec) []string {
	var keys []string
	for _, field := range classSharesFields(spec) {
		if _, _, ok := classSharesDefault(*field.policy); ok {
			keys = append(keys, field.key)
		}
	}
	return keys
}

// keepRawClassShares puts back the shares that the preserved class held in its
// ConfigSpec, which a v1alpha6 write may do. Promotion moved them into
// resources.shares and the restore then dropped them from there, so without
// this an older API loses them. base holds the preserved ConfigSpec
// allocations. written is what the older writer's values promoted to, and
// projected what the preserved class promotes to: they differ when the writer
// changed the shares, and then the writer's value stays.
func keepRawClassShares(
	dst, preserved, base *VirtualMachineClassSpec,
	written, projected *VirtualMachineClassResourceShares) error {

	raw, err := ParseClassConfigSpec(base.ConfigSpec)
	if err != nil {
		return nil //nolint:nilerr // Nothing to keep in a ConfigSpec that cannot be read.
	}
	doc, err := ParseClassConfigSpec(dst.ConfigSpec)
	if err != nil {
		return nil //nolint:nilerr // Nothing to keep in a ConfigSpec that cannot be read.
	}
	of := func(s *VirtualMachineClassResourceShares, key string) *VirtualMachineClassSharesPolicy {
		switch {
		case s == nil:
			return nil
		case key == classCPUSharesKey:
			return s.CPU
		default:
			return s.Memory
		}
	}
	for _, key := range []string{classCPUSharesKey, classMemorySharesKey} {
		var value json.RawMessage
		if ok, err := raw.Get(key, &value); err != nil || !ok {
			continue
		}
		// A typed default supplies the setting, so a raw copy next to one is
		// stale.
		if _, _, ok := classSharesDefault(of(preserved.Resources.Shares, key)); ok {
			continue
		}
		if of(projected, key) == nil ||
			!apiequality.Semantic.DeepEqual(of(written, key), of(projected, key)) {
			continue
		}
		if err := doc.Set(key, value); err != nil {
			return fmt.Errorf("restore class %s: %w", key, err)
		}
	}
	out, err := doc.Marshal()
	if err != nil {
		return fmt.Errorf("restore class shares: %w", err)
	}
	dst.ConfigSpec = out
	return nil
}

// NewLegacyClassResourcesSet reports, from the legacy CPU and memory requests
// and limits, which resources the class sets. A zero or empty quantity is no
// setting, and neither is a limit of -1, which does not replace the ConfigSpec
// allocation.
func NewLegacyClassResourcesSet(requestCPU, limitCPU, requestMemory, limitMemory resource.Quantity) LegacyClassResourcesSet {
	return LegacyClassResourcesSet{
		CPU:    requestCPU.Sign() > 0 || limitCPU.Sign() > 0,
		Memory: requestMemory.Sign() > 0 || limitMemory.Sign() > 0,
	}
}
