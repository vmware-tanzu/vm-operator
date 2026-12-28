// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha6

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	apiconversion "k8s.io/apimachinery/pkg/conversion"

	"github.com/vmware-tanzu/vm-operator/api/utilconversion"
)

// FixedClassResource converts a legacy scalar into a fixed class range.
func FixedClassResource(value resource.Quantity) *ResourceQuantityRange {
	minimum, maximum, def := value.DeepCopy(), value.DeepCopy(), value.DeepCopy()
	return &ResourceQuantityRange{Min: &minimum, Max: &maximum, Default: &def}
}

// LegacyClassAllocation converts a legacy request or limit into a fixed class
// range. A zero or empty legacy value means no reservation or limit, so it
// converts to an unset range rather than a range fixed at zero.
func LegacyClassAllocation(value resource.Quantity) *ResourceQuantityRange {
	if value.IsZero() {
		return nil
	}
	return FixedClassResource(value)
}

// LegacyClassLimit converts a legacy limit into a fixed class range. A zero or
// empty legacy limit means no limit, so it converts to an unset range. A -1
// legacy limit also means no limit; it converts to an empty range, which has
// no default and so is unlimited, so that ClassLimitDefault reads it back as -1.
func LegacyClassLimit(value resource.Quantity) *ResourceQuantityRange {
	if value.Cmp(legacyUnlimited) == 0 {
		return &ResourceQuantityRange{}
	}
	return LegacyClassAllocation(value)
}

var legacyUnlimited = resource.MustParse("-1")

// ClassLimitDefault projects a class limit into a legacy limit. An unset limit
// projects to zero and a limit without a default, which is unlimited, projects
// to -1, so a legacy -1 or zero limit reads back unchanged.
func ClassLimitDefault(value *ResourceQuantityRange) resource.Quantity {
	if value != nil && value.Default == nil {
		return legacyUnlimited.DeepCopy()
	}
	return ClassResourceDefault(value)
}

// ClassResourceDefault returns a class range's default for an older API.
func ClassResourceDefault(value *ResourceQuantityRange) resource.Quantity {
	if value == nil || value.Default == nil {
		return resource.Quantity{}
	}
	return value.Default.DeepCopy()
}

// ClassResourceDefaultOrNil returns a pointer to a copy of a class range's
// default, or nil when the range or its default is unset.
func ClassResourceDefaultOrNil(value *ResourceQuantityRange) *resource.Quantity {
	if value == nil || value.Default == nil {
		return nil
	}
	q := value.Default.DeepCopy()
	return &q
}

// ClassResourceNonZeroDefault returns a pointer to a copy of a class range's
// default, or nil when the range or its default is unset or zero.
func ClassResourceNonZeroDefault(value *ResourceQuantityRange) *resource.Quantity {
	if q := ClassResourceDefaultOrNil(value); q != nil && !q.IsZero() {
		return q
	}
	return nil
}

// FixedClassProfile converts a legacy reserved profile ID to a policy.
func FixedClassProfile(value string) *EnumPolicy {
	if value == "" {
		return nil
	}
	allowed, required := []string{value}, true
	return &EnumPolicy{Default: &value, Allowed: &allowed, Required: &required}
}

// ClassProfileDefault returns the reserved profile a class supplies to its
// VMs: the policy's default, or "" when it has none. An allowed profile that
// is not the default is never supplied; it is only a profile a VM may choose.
func ClassProfileDefault(value *EnumPolicy) string {
	if value == nil || value.Default == nil {
		return ""
	}
	return *value.Default
}

// FixedClassBool converts a legacy preset into a fixed boolean policy. An
// upgraded class keeps supplying what it supplied before, and a VM, which had
// no such field in the older API, cannot change it.
func FixedClassBool(value bool) *BoolPolicy {
	allowOverride := false
	return &BoolPolicy{Default: &value, AllowOverride: &allowOverride}
}

// ClassBoolDefault returns an isolated boolean default, preserving omission.
func ClassBoolDefault(policy *BoolPolicy) *bool {
	if policy == nil {
		return nil
	}
	return classScalarCopy(policy.Default)
}

// FixedClassInt converts a legacy 32-bit preset into a fixed range.
func FixedClassInt(value int32) *IntRange {
	minimum, maximum, def := value, value, value
	return &IntRange{Min: &minimum, Max: &maximum, Default: &def}
}

// FixedClassCPU converts a legacy vCPU count into a fixed class range. An older
// API stores the count as 64 bits without an upper bound, so a count that does
// not fit in 32 bits, which no VM can have, converts to the nearest one that
// does.
func FixedClassCPU(value int64) *IntRange {
	return FixedClassInt(int32(min(max(value, math.MinInt32), math.MaxInt32)))
}

// ClassCPUDefault returns a class's default vCPU count for an older API, or
// zero when the class has none.
func ClassCPUDefault(policy *IntRange) int64 {
	if policy == nil || policy.Default == nil {
		return 0
	}
	return int64(*policy.Default)
}

// ClassIntDefault returns an isolated integer default, preserving omission.
func ClassIntDefault(policy *IntRange) *int32 {
	if policy == nil {
		return nil
	}
	return classScalarCopy(policy.Default)
}

// FixedClassEnum converts a legacy preset into a fixed enum policy: the one
// allowed value is the default.
func FixedClassEnum(value string) *EnumPolicy {
	allowed := []string{value}
	return &EnumPolicy{Default: &value, Allowed: &allowed}
}

// ClassEnumDefault returns the explicit or sole allowed scalar default.
func ClassEnumDefault(policy *EnumPolicy) *string {
	if policy == nil {
		return nil
	}
	if policy.Default != nil {
		return classScalarCopy(policy.Default)
	}
	if policy.Allowed != nil && len(*policy.Allowed) == 1 {
		return classScalarCopy(&(*policy.Allowed)[0])
	}
	return nil
}

func classScalarCopy[T ~bool | ~int32 | ~int64 | ~string](value *T) *T {
	if value == nil {
		return nil
	}
	result := *value
	return &result
}

// RestoreClassPolicies restores fields an older API cannot represent unless
// that API's writer changed their projected value. Projected is the preserved
// class converted down and back up without its conversion annotation.
func RestoreClassPolicies(dst, preserved, projected *VirtualMachineClassSpec) {
	restoreClassAdvanced(dst, preserved, projected)
	// An older API cannot see the class's id or name, so the preserved ones win.
	dst.ExternalID = preserved.ExternalID
	dst.Name = preserved.Name
	// The same holds for the zones: unset, empty and a list stay distinct.
	dst.Zones = preserved.Zones
	// An older API cannot see or edit the parent references, so the
	// preserved ones win.
	dst.ParentClassRefs = slices.Clone(preserved.ParentClassRefs)
	// An older API cannot see or edit the unlisted-field policy, so the
	// preserved one wins. An unset policy restores as Deny.
	dst.UnlistedFieldPolicy = preserved.UnlistedFieldPolicy
	if dst.UnlistedFieldPolicy == "" {
		dst.UnlistedFieldPolicy = UnlistedFieldPolicyDeny
	}
	restoreIntRange(&dst.Hardware.Version, preserved.Hardware.Version, projected.Hardware.Version)
	restoreClassDevices(&dst.Hardware, &preserved.Hardware, &projected.Hardware)
	restoreUnchangedClassPolicy(&dst.Hardware.InstanceStorage, preserved.Hardware.InstanceStorage, projected.Hardware.InstanceStorage)
	restoreUnchangedClassPolicy(&dst.CPU, preserved.CPU, projected.CPU)
	restoreUnchangedClassPolicy(&dst.Memory, preserved.Memory, projected.Memory)
	for _, group := range []struct {
		dst, preserved, projected *VirtualMachineClassResourcePolicy
	}{
		{&dst.Resources.Requests, &preserved.Resources.Requests, &projected.Resources.Requests},
		{&dst.Resources.Limits, &preserved.Resources.Limits, &projected.Resources.Limits},
	} {
		restoreUnchangedClassPolicy(&group.dst.CPUFrequency, group.preserved.CPUFrequency, group.projected.CPUFrequency)
		restoreUnchangedClassPolicy(&group.dst.Memory, group.preserved.Memory, group.projected.Memory)
	}
	restoreClassCompute(dst, preserved, projected)
	restoreClassNewFields(dst, preserved, projected)
	restoreUnchangedClassPolicy(&dst.ReservedProfileName, preserved.ReservedProfileName, projected.ReservedProfileName)
	restoreUnchangedClassPolicy(&dst.Network, preserved.Network, projected.Network)
}

func restoreUnchangedClassPolicy[T any](dst *T, preserved, projected T) {
	if apiequality.Semantic.DeepEqual(*dst, projected) {
		*dst = preserved
	}
}

// RestoreClassConversionData restores class policies preserved by an older API.
// The version-specific converters project each policy into that API's fields so
// an older writer's edits take precedence over the preserved policy.
func RestoreClassConversionData[S any](
	inMeta *metav1.ObjectMeta,
	out *VirtualMachineClass,
	down func(*VirtualMachineClassSpec, *S, apiconversion.Scope) error,
	up func(*S, *VirtualMachineClassSpec, apiconversion.Scope) error,
	s apiconversion.Scope,
) error {
	// An older API has no zones, so clear what a reused destination holds.
	out.Spec.Zones = nil
	var preserved VirtualMachineClass
	allocations, _, err := stringFromConversionData(inMeta, allocationsDataKey)
	if err != nil {
		return fmt.Errorf("restore VMClass conversion data: %w", err)
	}
	ok, err := restoreClassData(inMeta, &out.ObjectMeta, &preserved, "VMClass")
	if err != nil {
		return err
	}
	if ok {
		return restoreClassSpec(&out.Spec, &preserved.Spec, allocations, down, up, s)
	}
	// A class that only an older API has written has no id or name, so both
	// are its name. A class v1alpha6 wrote keeps what it had; the mutating
	// webhook fills an empty one on the next write.
	out.Spec.ExternalID, out.Spec.Name = out.Name, out.Name
	return nil
}

// RestoreClassInstanceConversionData restores the class policies in an older
// API's immutable class snapshot, honoring edits to its projected fields.
func RestoreClassInstanceConversionData[S any](
	inMeta *metav1.ObjectMeta,
	out *VirtualMachineClassInstance,
	down func(*VirtualMachineClassSpec, *S, apiconversion.Scope) error,
	up func(*S, *VirtualMachineClassSpec, apiconversion.Scope) error,
	s apiconversion.Scope,
) error {
	// An older API has no zones, so clear what a reused destination holds.
	out.Spec.Zones = nil
	var preserved VirtualMachineClassInstance
	allocations, _, err := stringFromConversionData(inMeta, allocationsDataKey)
	if err != nil {
		return fmt.Errorf("restore VMClassInstance conversion data: %w", err)
	}
	ok, err := restoreClassData(inMeta, &out.ObjectMeta, &preserved, "VMClassInstance")
	if err != nil || !ok {
		return err
	}
	return restoreClassSpec(&out.Spec.VirtualMachineClassSpec, &preserved.Spec.VirtualMachineClassSpec, allocations, down, up, s)
}

// PreserveClassConversionData preserves policies missing from an older API and
// copies metadata before adding the conversion annotation. Only the resources
// and device policies that restore reads are stored, which keeps the
// annotation small.
func PreserveClassConversionData(in *VirtualMachineClass, outMeta *metav1.ObjectMeta) error {
	data := &VirtualMachineClass{}
	data.Spec.ExternalID, data.Spec.Name = in.Spec.ExternalID, in.Spec.Name
	data.Spec.Zones = in.Spec.Zones
	data.Spec.CPU, data.Spec.Memory = in.Spec.CPU, in.Spec.Memory
	data.Spec.Resources = in.Spec.Resources
	data.Spec.ReservedProfileName = in.Spec.ReservedProfileName
	data.Spec.Network = in.Spec.Network
	data.Spec.BootOptions = in.Spec.BootOptions
	data.Spec.Hardware.VGPUs = in.Spec.Hardware.VGPUs
	data.Spec.Hardware.DynamicDirectPathIODevices = in.Spec.Hardware.DynamicDirectPathIODevices
	data.Spec.UnlistedFieldPolicy = in.Spec.UnlistedFieldPolicy
	data.Spec.ParentClassRefs = in.Spec.ParentClassRefs
	data.Spec.Hardware.Version = in.Spec.Hardware.Version
	data.Spec.Hardware.InstanceStorage = in.Spec.Hardware.InstanceStorage
	preserveClassCompute(&data.Spec, &in.Spec)
	return preserveClassData(data, &in.ObjectMeta, outMeta, in.Spec.ConfigSpec, "VMClass")
}

// PreserveClassInstanceConversionData preserves the resources and device
// policies of the immutable class snapshot for an older API without modifying the source metadata.
func PreserveClassInstanceConversionData(in *VirtualMachineClassInstance, outMeta *metav1.ObjectMeta) error {
	data := &VirtualMachineClassInstance{}
	data.Spec.ExternalID, data.Spec.Name = in.Spec.ExternalID, in.Spec.Name
	data.Spec.Zones = in.Spec.Zones
	data.Spec.CPU, data.Spec.Memory = in.Spec.CPU, in.Spec.Memory
	data.Spec.Resources = in.Spec.Resources
	data.Spec.ReservedProfileName = in.Spec.ReservedProfileName
	data.Spec.Network = in.Spec.Network
	data.Spec.BootOptions = in.Spec.BootOptions
	data.Spec.Hardware.VGPUs = in.Spec.Hardware.VGPUs
	data.Spec.Hardware.DynamicDirectPathIODevices = in.Spec.Hardware.DynamicDirectPathIODevices
	data.Spec.UnlistedFieldPolicy = in.Spec.UnlistedFieldPolicy
	data.Spec.ParentClassRefs = in.Spec.ParentClassRefs
	data.Spec.Hardware.Version = in.Spec.Hardware.Version
	data.Spec.Hardware.InstanceStorage = in.Spec.Hardware.InstanceStorage
	preserveClassCompute(&data.Spec.VirtualMachineClassSpec, &in.Spec.VirtualMachineClassSpec)
	return preserveClassData(data, &in.ObjectMeta, outMeta, in.Spec.ConfigSpec, "VMClassInstance")
}

func preserveClassData(
	in metav1.Object,
	inMeta, outMeta *metav1.ObjectMeta,
	configSpec json.RawMessage,
	kind string) error {

	*outMeta = *inMeta.DeepCopy()
	if err := utilconversion.MarshalData(in, outMeta); err != nil {
		return fmt.Errorf("preserve %s conversion data: %w", kind, err)
	}
	// The legacy CPU annotation holds the older API's cores, which that API
	// reads from its own fields, so it is kept in the conversion data and not
	// shown on the older object.
	if legacy, ok := inMeta.Annotations[ClassLegacyCPUAnnotationKey]; ok {
		delete(outMeta.Annotations, ClassLegacyCPUAnnotationKey)
		if err := setInConversionData(outMeta, legacyCPUDataKey, legacy); err != nil {
			return fmt.Errorf("preserve %s conversion data: %w", kind, err)
		}
	}
	// The older API reads what the allocation annotation records in its own
	// fields.
	delete(outMeta.Annotations, ClassAllocationAnnotationKey)
	// Restore needs to know which allocations the ConfigSpec held, to tell
	// what an older writer changed.
	if allocations := classAllocationObjects(configSpec); allocations != "" {
		if err := setInConversionData(outMeta, allocationsDataKey, allocations); err != nil {
			return fmt.Errorf("preserve %s conversion data: %w", kind, err)
		}
	}
	return nil
}

func restoreClassData(inMeta, outMeta *metav1.ObjectMeta, preserved any, kind string) (bool, error) {
	*outMeta = *inMeta.DeepCopy()
	// The legacy CPU annotation is never shown on an older object, so one
	// there is not a real one.
	delete(outMeta.Annotations, ClassLegacyCPUAnnotationKey)
	// ApplyClassAllocations records it again from the older object.
	delete(outMeta.Annotations, ClassAllocationAnnotationKey)
	legacy, hasLegacy, err := stringFromConversionData(outMeta, legacyCPUDataKey)
	if err != nil {
		return false, fmt.Errorf("restore %s conversion data: %w", kind, err)
	}
	ok, err := utilconversion.UnmarshalData(outMeta, preserved)
	if ok && hasLegacy {
		if outMeta.Annotations == nil {
			outMeta.Annotations = map[string]string{}
		}
		outMeta.Annotations[ClassLegacyCPUAnnotationKey] = legacy
	}
	if len(outMeta.Annotations) == 0 {
		outMeta.Annotations = nil
	}
	if err != nil {
		return false, fmt.Errorf("restore %s conversion data: %w", kind, err)
	}
	return ok, nil
}

// The keys in the conversion data of the legacy CPU annotation's value and of
// the ConfigSpec allocations.
const (
	legacyCPUDataKey   = "legacyCPU"
	allocationsDataKey = "configSpecAllocations"
)

// classAllocationObjects returns a ConfigSpec that holds only the allocations
// of the given one, or "" when it has none.
func classAllocationObjects(raw json.RawMessage) string {
	doc, err := ParseClassConfigSpec(raw)
	if err != nil {
		return ""
	}
	allocations := map[string]json.RawMessage{}
	for _, key := range []string{classCPUAllocationKey, classMemoryAllocationKey} {
		if doc.allocation(key) != nil {
			allocations[key] = doc.root[key]
		}
	}
	if len(allocations) == 0 {
		return ""
	}
	out, err := json.Marshal(allocations)
	if err != nil {
		return ""
	}
	return string(out)
}

func setInConversionData(meta *metav1.ObjectMeta, key, value string) error {
	// Keep the other entries as raw JSON so that a large integer in the
	// preserved spec survives without a decode and encode through float64.
	var data map[string]json.RawMessage
	if err := json.Unmarshal([]byte(meta.Annotations[utilconversion.AnnotationKey]), &data); err != nil {
		return err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	data[key] = encoded
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	meta.Annotations[utilconversion.AnnotationKey] = string(raw)
	return nil
}

func stringFromConversionData(meta *metav1.ObjectMeta, key string) (string, bool, error) {
	raw, ok := meta.Annotations[utilconversion.AnnotationKey]
	if !ok {
		return "", false, nil
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return "", false, err
	}
	var value *string
	if encoded, ok := data[key]; ok {
		if err := json.Unmarshal(encoded, &value); err != nil {
			return "", false, err
		}
	}
	if value == nil {
		return "", false, nil
	}
	return *value, true, nil
}

func restoreClassSpec[S any](
	out, preserved *VirtualMachineClassSpec,
	allocations string,
	down func(*VirtualMachineClassSpec, *S, apiconversion.Scope) error,
	up func(*S, *VirtualMachineClassSpec, apiconversion.Scope) error,
	s apiconversion.Scope,
) error {
	// The marker for a ConfigSpec that conversion created is not a ConfigSpec, so
	// the baseline starts from none, as the class did before conversion.
	base := preserved
	if string(preserved.ConfigSpec) == classConfigSpecCreated {
		base = preserved.DeepCopy()
		base.ConfigSpec = nil
	}
	if len(base.ConfigSpec) == 0 && allocations != "" {
		base = base.DeepCopy()
		base.ConfigSpec = json.RawMessage(allocations)
	}
	var spoke S
	if err := down(base, &spoke, s); err != nil {
		return err
	}
	var projected VirtualMachineClassSpec
	if err := up(&spoke, &projected, s); err != nil {
		return err
	}
	// What the older writer's own values promoted to, before the restore.
	written := out.Resources.Shares.DeepCopy()
	RestoreClassPolicies(out, preserved, &projected)
	return keepRawClassShares(out, preserved, base, written, projected.Resources.Shares)
}

// ClassVGPUPolicy returns a fixed vGPU list policy for the given legacy
// devices. Its default is a copy of the devices, each named by its position
// ("vgpu-0", "vgpu-1", ...); names are derived from the position so that
// converting the same legacy list twice yields the same names.
//
// An older API version has no device list on a VM, so the class is the only
// source of devices and a VM cannot change what it supplies. The policy keeps
// that true once VMs can list devices: count is exactly the number of devices,
// and allowed has one entry per distinct profile, counting the devices that
// use it. An empty list has no policy: an absent policy leaves the field to the
// class's unlisted-field policy, whereas an empty policy would list it with no
// bounds.
func ClassVGPUPolicy(devices []VGPUDevice) *VGPUDeviceListPolicy {
	if len(devices) == 0 {
		return nil
	}
	devices = slices.Clone(devices)
	for i := range devices {
		devices[i].Name = fmt.Sprintf("vgpu-%d", i)
	}
	return fixedVGPUPolicy(devices)
}

// fixedVGPUPolicy returns the fixed policy for devices that already have their
// names, or nil for an empty list. Devices of one profile share an allowed
// entry because the first matching entry applies to a device.
func fixedVGPUPolicy(devices []VGPUDevice) *VGPUDeviceListPolicy {
	if len(devices) == 0 {
		return nil
	}
	var (
		allowed = []VGPUDeviceAllowed{}
		index   = map[string]int{}
	)
	for _, d := range devices {
		i, ok := index[d.ProfileName]
		if !ok {
			i = len(allowed)
			index[d.ProfileName] = i
			allowed = append(allowed, VGPUDeviceAllowed{
				VGPUDeviceMatcher: VGPUDeviceMatcher{ProfileName: ptrTo(escapeMatchPattern(d.ProfileName))},
				Count:             fixedCount(0),
			})
		}
		*allowed[i].Count.Min++
		*allowed[i].Count.Max++
	}
	return &VGPUDeviceListPolicy{
		Count:   fixedCount(int32(len(devices))), //nolint:gosec // Device lists are small.
		Default: devices,
		Allowed: &allowed,
	}
}

// ClassDynamicDirectPathIOPolicy returns a fixed Dynamic DirectPath I/O list
// policy for the given legacy devices, each named by its position ("ddpio-0",
// "ddpio-1", ...). Allowed has one entry per distinct vendorID and deviceID
// pair, counting the devices that use it; the custom label is not a key. See
// ClassVGPUPolicy.
func ClassDynamicDirectPathIOPolicy(devices []DynamicDirectPathIODevice) *DynamicDirectPathIODeviceListPolicy {
	if len(devices) == 0 {
		return nil
	}
	devices = slices.Clone(devices)
	for i := range devices {
		devices[i].Name = fmt.Sprintf("ddpio-%d", i)
	}
	return fixedDynamicDirectPathIOPolicy(devices)
}

// fixedDynamicDirectPathIOPolicy returns the fixed policy for devices that
// already have their names, or nil for an empty list.
func fixedDynamicDirectPathIOPolicy(devices []DynamicDirectPathIODevice) *DynamicDirectPathIODeviceListPolicy {
	if len(devices) == 0 {
		return nil
	}
	var (
		allowed = []DynamicDirectPathIODeviceAllowed{}
		index   = map[[2]int64]int{}
	)
	for _, d := range devices {
		key := [2]int64{d.VendorID, d.DeviceID}
		i, ok := index[key]
		if !ok {
			i = len(allowed)
			index[key] = i
			allowed = append(allowed, DynamicDirectPathIODeviceAllowed{
				DynamicDirectPathIODeviceMatcher: DynamicDirectPathIODeviceMatcher{
					VendorID: ptrTo(d.VendorID),
					DeviceID: ptrTo(d.DeviceID),
				},
				Count: fixedCount(0),
			})
		}
		*allowed[i].Count.Min++
		*allowed[i].Count.Max++
	}
	return &DynamicDirectPathIODeviceListPolicy{
		Count:   fixedCount(int32(len(devices))), //nolint:gosec // Device lists are small.
		Default: devices,
		Allowed: &allowed,
	}
}

func fixedCount(n int32) *CountRange {
	return &CountRange{Min: ptrTo(n), Max: ptrTo(n)}
}

func ptrTo[T any](v T) *T { return &v }

// escapeMatchPattern escapes the characters of a profile name that a
// path.Match pattern treats as special, so the pattern matches only that name.
func escapeMatchPattern(name string) string {
	var b strings.Builder
	for _, r := range name {
		if strings.ContainsRune(`\*?[`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// GetDefault returns the default vGPU devices, or nil when the policy or its
// default is unset.
func (p *VGPUDeviceListPolicy) GetDefault() []VGPUDevice {
	if p == nil {
		return nil
	}
	return p.Default
}

// GetAllowed returns the allowed vGPU entries, or nil when the policy or its
// allowed list is unset. It does not tell an unset list from an empty one; use
// the Allowed field for that.
func (p *VGPUDeviceListPolicy) GetAllowed() []VGPUDeviceAllowed {
	if p == nil || p.Allowed == nil {
		return nil
	}
	return *p.Allowed
}

// GetAllowed returns the allowed Dynamic DirectPath I/O entries, or nil when
// the policy or its allowed list is unset. See VGPUDeviceListPolicy.GetAllowed.
func (p *DynamicDirectPathIODeviceListPolicy) GetAllowed() []DynamicDirectPathIODeviceAllowed {
	if p == nil || p.Allowed == nil {
		return nil
	}
	return *p.Allowed
}

// GetDefault returns the default Dynamic DirectPath I/O devices, or nil when
// the policy or its default is unset.
func (p *DynamicDirectPathIODeviceListPolicy) GetDefault() []DynamicDirectPathIODevice {
	if p == nil {
		return nil
	}
	return p.Default
}

// ClassInstanceStoragePolicy returns an instance storage policy whose default
// is a copy of the given legacy instance storage. Empty instance storage has no
// policy, because an older API cannot tell it from unset.
func ClassInstanceStoragePolicy(is InstanceStorage) *InstanceStoragePolicy {
	if is.StorageClass == "" && len(is.Volumes) == 0 {
		return nil
	}
	return &InstanceStoragePolicy{Default: is.DeepCopy()}
}

// GetDefault returns a copy of the default instance storage, or empty instance
// storage when the policy or its default is unset.
func (p *InstanceStoragePolicy) GetDefault() InstanceStorage {
	if p == nil || p.Default == nil {
		return InstanceStorage{}
	}
	return *p.Default.DeepCopy()
}

// ConvertClassDevices converts a list of legacy devices one item at a time. A
// nil list converts to nil and an empty list to an empty list.
func ConvertClassDevices[S, D any](
	in []S,
	s apiconversion.Scope,
	convert func(*S, *D, apiconversion.Scope) error) ([]D, error) {

	if in == nil {
		return nil, nil
	}
	out := make([]D, len(in))
	for i := range in {
		if err := convert(&in[i], &out[i], s); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// restoreClassDevices restores the device policies an older API cannot
// represent. An older API holds only the default devices, so an older writer
// can change nothing else: count, allowed and denied are restored, except that
// a count the writer's changed default doesn't satisfy is dropped (the writer's
// list wins). The default is restored too, unless the older writer changed it;
// the writer's devices then replace it. A preserved policy that has the fixed
// shape of a converted class is rebuilt for the writer's devices instead, so it
// stays fixed to the new list rather than to the old one. Projected is the
// preserved hardware converted down and back up without its conversion
// annotation.
func restoreClassDevices(dst, preserved, projected *VirtualMachineClassHardware) {
	if p := preserved.VGPUs; p != nil {
		restored := p.DeepCopy()
		if !apiequality.Semantic.DeepEqual(dst.VGPUs.GetDefault(), projected.VGPUs.GetDefault()) {
			restored.Default = keepDeviceNames(
				dst.VGPUs.GetDefault(), p.Default, "vgpu",
				[]func(VGPUDevice) any{func(d VGPUDevice) any { return d.ProfileName }},
				func(d *VGPUDevice) *string { return &d.Name })
			if apiequality.Semantic.DeepEqual(p, fixedVGPUPolicy(p.Default)) {
				// A converted class stays fixed, now to the writer's list.
				restored = fixedVGPUPolicy(restored.Default)
			} else {
				dropCountOutside(&restored.Count, len(restored.Default))
				// An older writer that clears the devices of a policy with
				// nothing else in it removes the policy rather than leaving {}:
				// {} lists the field with no bounds, which opens it in a class
				// whose unlisted-field policy would otherwise close it. A {}
				// written through v1alpha6 is left as is.
				if restored.Count == nil && len(restored.Default) == 0 &&
					restored.Allowed == nil && len(restored.Denied) == 0 {
					restored = nil
				}
			}
		}
		dst.VGPUs = restored
	}
	if p := preserved.DynamicDirectPathIODevices; p != nil {
		restored := p.DeepCopy()
		if !apiequality.Semantic.DeepEqual(
			dst.DynamicDirectPathIODevices.GetDefault(),
			projected.DynamicDirectPathIODevices.GetDefault()) {

			restored.Default = keepDeviceNames(
				dst.DynamicDirectPathIODevices.GetDefault(), p.Default, "ddpio",
				[]func(DynamicDirectPathIODevice) any{
					func(d DynamicDirectPathIODevice) any { return [3]any{d.VendorID, d.DeviceID, d.CustomLabel} },
					func(d DynamicDirectPathIODevice) any { return [2]any{d.VendorID, d.DeviceID} },
				},
				func(d *DynamicDirectPathIODevice) *string { return &d.Name })
			if apiequality.Semantic.DeepEqual(p, fixedDynamicDirectPathIOPolicy(p.Default)) {
				restored = fixedDynamicDirectPathIOPolicy(restored.Default)
			} else {
				dropCountOutside(&restored.Count, len(restored.Default))
				if restored.Count == nil && len(restored.Default) == 0 &&
					restored.Allowed == nil && len(restored.Denied) == 0 {
					restored = nil
				}
			}
		}
		dst.DynamicDirectPathIODevices = restored
	}
}

// keepDeviceNames gives each device an older writer put in the default the name
// of the preserved device with the same identity. The identities are tried in
// order, from the full identity to a looser one, so a change to a field that is
// only in the full identity keeps the name. A preserved device is matched at
// most once, in order. A device with no match keeps its positional name
// unless a kept name already uses it, in which case it takes the next free
// positional name.
func keepDeviceNames[D any](
	devices, preserved []D,
	prefix string,
	identities []func(D) any,
	name func(*D) *string) []D {

	if devices == nil {
		return nil
	}

	var (
		out     = make([]D, len(devices))
		matched = make([]bool, len(devices))
		taken   = map[string]struct{}{}
		used    = make([]bool, len(preserved))
	)
	copy(out, devices)

	for _, identity := range identities {
		for i := range out {
			if matched[i] {
				continue
			}
			for j := range preserved {
				if used[j] || identity(preserved[j]) != identity(out[i]) {
					continue
				}
				used[j], matched[i] = true, true
				*name(&out[i]) = *name(&preserved[j])
				taken[*name(&out[i])] = struct{}{}
				break
			}
		}
	}

	next := 0
	for i := range out {
		if matched[i] {
			continue
		}
		candidate := *name(&out[i])
		for _, collides := taken[candidate]; collides; _, collides = taken[candidate] {
			candidate = fmt.Sprintf("%s-%d", prefix, next)
			next++
		}
		*name(&out[i]) = candidate
		taken[candidate] = struct{}{}
	}

	return out
}

// dropCountOutside drops a preserved count that the default an older writer
// chose doesn't satisfy. An older API version can't see the count, so it can't
// have chosen the default with it in mind, and the class webhook rejects a
// default outside the count: keeping the count would lock the writer, and later
// writers of the class, out of every write.
func dropCountOutside(count **CountRange, n int) {
	c := *count
	if c == nil {
		return
	}
	if (c.Min != nil && int64(n) < int64(*c.Min)) || (c.Max != nil && int64(n) > int64(*c.Max)) {
		*count = nil
	}
}
