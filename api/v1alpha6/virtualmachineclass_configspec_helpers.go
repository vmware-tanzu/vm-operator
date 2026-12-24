// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// ClassConfigSpecDocument edits individual ConfigSpec fields without decoding
// unrelated values into vSphere types or losing their JSON representation.
type ClassConfigSpecDocument struct {
	original json.RawMessage
	root     map[string]json.RawMessage
	dirty    bool
	// keep keeps a ConfigSpec that holds no setting.
	keep bool
}

// ParseClassConfigSpec parses a class ConfigSpec while preserving unknown fields.
func ParseClassConfigSpec(raw json.RawMessage) (*ClassConfigSpecDocument, error) {
	doc := &ClassConfigSpecDocument{original: append(json.RawMessage(nil), raw...)}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &doc.root); err != nil {
			return nil, fmt.Errorf("decode class ConfigSpec: %w", err)
		}
	}
	if doc.root == nil {
		doc.root = map[string]json.RawMessage{}
	}
	return doc, nil
}

// Get decodes a dot-separated field path, reporting whether the field exists.
// It does not remove the field; unsupported values can remain in ConfigSpec.
func (d *ClassConfigSpecDocument) Get(path string, out any) (bool, error) {
	parts := strings.Split(path, ".")
	object := d.root
	for i, part := range parts {
		raw, ok := object[part]
		if !ok {
			return false, nil
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return false, nil
		}
		if i == len(parts)-1 {
			if err := json.Unmarshal(raw, out); err != nil {
				return false, fmt.Errorf("decode class ConfigSpec %s: %w", path, err)
			}
			return true, nil
		}
		var child map[string]json.RawMessage
		if err := json.Unmarshal(raw, &child); err != nil {
			return false, fmt.Errorf("decode class ConfigSpec parent of %s: %w", path, err)
		}
		object = child
	}
	return false, nil
}

// Set replaces a field while preserving unrelated fields and sibling values.
func (d *ClassConfigSpecDocument) Set(path string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode class ConfigSpec %s: %w", path, err)
	}
	if _, err := d.edit(strings.Split(path, "."), raw, false); err != nil {
		return err
	}
	if _, ok := d.root["_typeName"]; !ok {
		d.root["_typeName"] = json.RawMessage(`"VirtualMachineConfigSpec"`)
	}
	d.dirty = true
	return nil
}

// Delete removes one field and any parent object left wholly empty. Deleting a
// field that is not there changes nothing, so the document keeps its original
// bytes: an untouched document is never rewritten, reordered or pruned. A CPU
// or memory allocation is kept when it is left empty, because it says how the
// typed resources apply.
func (d *ClassConfigSpecDocument) Delete(path string) error {
	parts := strings.Split(path, ".")
	if len(parts) == 2 && (parts[0] == classCPUAllocationKey || parts[0] == classMemoryAllocationKey) {
		object := d.allocation(parts[0])
		if _, ok := object[parts[1]]; !ok {
			return nil
		}
		delete(object, parts[1])
		return d.setAllocation(parts[0], object)
	}
	changed, err := d.edit(parts, nil, true)
	if err != nil {
		return err
	}
	if changed {
		d.dirty = true
	}
	return nil
}

func (d *ClassConfigSpecDocument) edit(path []string, value json.RawMessage, remove bool) (bool, error) {
	return editClassConfigSpecField(d.root, path, value, remove)
}

// editClassConfigSpecField sets or removes one field, reporting whether the
// object changed. Removing a field that does not exist, or that sits under a
// parent that is absent or null, changes nothing.
func editClassConfigSpecField(object map[string]json.RawMessage, path []string, value json.RawMessage, remove bool) (bool, error) {
	if len(path) == 1 {
		if remove {
			_, ok := object[path[0]]
			delete(object, path[0])
			return ok, nil
		}
		object[path[0]] = value
		return true, nil
	}
	child := map[string]json.RawMessage{}
	if raw, ok := object[path[0]]; ok {
		if remove && bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return false, nil
		}
		if err := json.Unmarshal(raw, &child); err != nil {
			return false, fmt.Errorf("decode class ConfigSpec object %s: %w", path[0], err)
		}
	} else if remove {
		return false, nil
	}
	if child == nil {
		child = map[string]json.RawMessage{}
	}
	changed, err := editClassConfigSpecField(child, path[1:], value, remove)
	if err != nil || !changed {
		return false, err
	}
	if remove && classConfigSpecObjectEmpty(child) {
		delete(object, path[0])
		return true, nil
	}
	raw, err := json.Marshal(child)
	if err != nil {
		return false, fmt.Errorf("encode class ConfigSpec object %s: %w", path[0], err)
	}
	object[path[0]] = raw
	return true, nil
}

// Marshal returns an isolated representation, preserving untouched documents
// byte for byte and omission when no residual fields remain.
func (d *ClassConfigSpecDocument) Marshal() (json.RawMessage, error) {
	if !d.dirty {
		return append(json.RawMessage(nil), d.original...), nil
	}
	if classConfigSpecObjectEmpty(d.root) && !d.keep {
		return nil, nil
	}
	raw, err := json.Marshal(d.root)
	if err != nil {
		return nil, fmt.Errorf("encode class ConfigSpec: %w", err)
	}
	return raw, nil
}

// PromoteClassConfigSpec moves supported legacy ConfigSpec presets into typed
// policies. Each category adds one explicit mapping in this dispatcher.
//
// Up-conversion must accept whatever an older API accepts, so a ConfigSpec that
// is not a JSON object, or that a mapping cannot edit, is left as it is and
// nothing is promoted. It never returns an error.
//
// The CPU and memory allocations are moved into spec.Resources, or removed for
// a resource that spec.Resources already sets.
func PromoteClassConfigSpec(spec *VirtualMachineClassSpec) error {
	return PromoteLegacyClassConfigSpec(spec, LegacyClassResourcesSet{})
}

// PromoteLegacyClassConfigSpec is PromoteClassConfigSpec for a legacy class,
// which says for which resources policies.resources sets a request or limit.
func PromoteLegacyClassConfigSpec(spec *VirtualMachineClassSpec, legacy LegacyClassResourcesSet) error {
	original := spec.ConfigSpec
	var resources VirtualMachineClassResources
	spec.Resources.DeepCopyInto(&resources)
	leaveUnpromoted := func() error {
		// Start from the old wire's values, as a successful promotion does.
		spec.ConfigSpec = original
		spec.Resources = resources
		spec.Advanced, spec.CPUAdvanced, spec.MemoryAdvanced = nil, nil, nil
		spec.Hardware.Version = &IntRange{}
		spec.Resources.Shares = nil
		return nil
	}

	doc, err := ParseClassConfigSpec(original)
	if err != nil {
		return leaveUnpromoted()
	}
	if err := promoteClassAdvanced(spec, doc); err != nil {
		return leaveUnpromoted()
	}
	if err := promoteClassCompute(spec, doc); err != nil {
		return leaveUnpromoted()
	}
	if err := promoteClassHardwareVersion(spec, doc); err != nil {
		return leaveUnpromoted()
	}
	if err := promoteClassShares(spec, doc, legacy); err != nil {
		return leaveUnpromoted()
	}
	if err := promoteClassAllocations(spec, doc, legacy.CPUInCores); err != nil {
		return leaveUnpromoted()
	}
	raw, err := doc.Marshal()
	if err != nil {
		return leaveUnpromoted()
	}
	spec.ConfigSpec = raw
	return nil
}

// ProjectClassConfigSpec writes typed defaults into a ConfigSpec. It returns an
// error for a ConfigSpec it cannot read or a preset it cannot render, which the
// provider and the class hash report like any other ConfigSpec error.
func ProjectClassConfigSpec(spec *VirtualMachineClassSpec) (json.RawMessage, error) {
	doc, err := ParseClassConfigSpec(spec.ConfigSpec)
	if err != nil {
		return nil, err
	}
	if err := projectClassAdvanced(spec, doc); err != nil {
		return nil, err
	}
	if err := projectClassCompute(spec, doc, false); err != nil {
		return nil, err
	}
	if err := (classProjection{doc: doc}).projectHardwareVersion(spec); err != nil {
		return nil, err
	}
	if err := projectClassAllocations(spec, doc); err != nil {
		return nil, err
	}
	if err := (classProjection{doc: doc}).projectShares(spec); err != nil {
		return nil, err
	}
	return doc.Marshal()
}

// ProjectClassConfigSpecForOlderAPI is ProjectClassConfigSpec for
// down-conversion, which must not fail: a preset that cannot be rendered is
// left out and an unreadable ConfigSpec is returned as it is. The conversion
// annotation keeps what the older view cannot show.
func ProjectClassConfigSpecForOlderAPI(spec *VirtualMachineClassSpec) json.RawMessage {
	doc, err := ParseClassConfigSpec(spec.ConfigSpec)
	if err != nil {
		return append(json.RawMessage(nil), spec.ConfigSpec...)
	}
	_ = projectClassAdvanced(spec, doc)
	_ = projectClassCompute(spec, doc, true)
	_ = (classProjection{doc: doc, lenient: true}).projectHardwareVersion(spec)
	_ = projectClassAllocations(spec, doc)
	_ = (classProjection{doc: doc, lenient: true}).projectShares(spec)
	raw, err := doc.Marshal()
	if err != nil {
		return append(json.RawMessage(nil), spec.ConfigSpec...)
	}
	return raw
}

// classConfigSpecObjectEmpty reports whether an object holds nothing but its
// _typeName discriminator, which carries no setting.
func classConfigSpecObjectEmpty(object map[string]json.RawMessage) bool {
	for key := range object {
		if key != "_typeName" {
			return false
		}
	}
	return true
}
