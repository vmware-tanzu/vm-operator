// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package vmclass computes what a VM of a VirtualMachineClass can get in each
// zone, for the status of the class and of its VirtualMachineClassInventory
// objects. The status is display only. Admission and placement never read it.
package vmclass

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	"github.com/vmware-tanzu/vm-operator/pkg/vmclass/policy"
)

// ZonePolicy returns what a zone's hardware permits, as an Allow class policy,
// from the ConfigTarget of each of its clusters. A VM can be placed on any
// cluster of the zone, so a size or version takes the smallest value of all
// clusters, and a device list takes the devices of every cluster. The NUMA
// node IDs take the largest host's count, because a node ID is valid if any
// host has that node.
//
// An unknown value is not listed, so it sets no limit. When only some clusters
// report a value, their values set the limit. For the NUMA node IDs, this lists
// only nodes that are known to exist, so a class that names a node of a cluster
// with an unknown count can be shown as not compliant. The device lists are
// always listed, with one exact entry per device, so a zone with no devices
// permits none. The ranges have bounds and no default, so the policy is not
// a valid class spec. It is only used as the right side of policy.Intersect.
//
// The CPU frequency limit depends on the class's vCPU count, so it is not in
// the policy. IntersectZone applies it.
func ZonePolicy(cts []vimv1.ConfigTarget) vmopv1.VirtualMachineClassSpec {
	var (
		maxMem                  *resource.Quantity
		maxCPUs, maxNuma, maxHW int32
		vgpus                   = map[string]struct{}{}
		devices                 = map[[2]int64]struct{}{}
	)

	for i := range cts {
		s := &cts[i].Status

		if v := s.MaxCPUsPerVM; v > 0 && (maxCPUs == 0 || v < maxCPUs) {
			maxCPUs = v
		}
		if q := s.SupportedMaxMem; q != nil && q.Sign() > 0 {
			if maxMem == nil || q.Cmp(*maxMem) < 0 {
				c := q.DeepCopy()
				maxMem = &c
			}
		}
		if v := s.MaxHostNumaNodes; v > maxNuma {
			maxNuma = v
		}
		if v := s.MaxHardwareVersion; v > 0 && (maxHW == 0 || v < maxHW) {
			maxHW = v
		}
		for _, p := range s.VGPUProfile {
			vgpus[p.ProfileName] = struct{}{}
		}
		for _, d := range s.DynamicPassthroughDevices {
			devices[[2]int64{int64(d.VendorID), int64(d.DeviceID)}] = struct{}{}
		}
	}

	spec := vmopv1.VirtualMachineClassSpec{
		UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow,
	}
	if maxCPUs > 0 {
		spec.CPU = &vmopv1.IntRange{Max: &maxCPUs}
	}
	if maxMem != nil {
		spec.Memory = &vmopv1.ResourceQuantityRange{Max: maxMem}
	}
	if maxHW > 0 {
		spec.Hardware.Version = &vmopv1.IntRange{Max: &maxHW}
	}
	if maxNuma > 0 {
		ids := make([]int32, maxNuma)
		for i := range ids {
			ids[i] = int32(i)
		}
		spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
			PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Allowed: &ids},
		}
	}

	profiles := make([]string, 0, len(vgpus))
	for p := range vgpus {
		profiles = append(profiles, p)
	}
	slices.Sort(profiles)
	vgpuAllowed := make([]vmopv1.VGPUDeviceAllowed, len(profiles))
	for i, p := range profiles {
		name := escapeMatch(p)
		vgpuAllowed[i].ProfileName = &name
	}
	spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{Allowed: &vgpuAllowed}

	keys := make([][2]int64, 0, len(devices))
	for k := range devices {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b [2]int64) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
	})
	devAllowed := make([]vmopv1.DynamicDirectPathIODeviceAllowed, len(keys))
	for i, k := range keys {
		devAllowed[i].VendorID = &k[0]
		devAllowed[i].DeviceID = &k[1]
	}
	spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
		Allowed: &devAllowed,
	}

	return spec
}

// OptionsPolicy returns what a hardware version and guest OS permit, as an
// Allow class policy: the vCPU, memory, cores per socket and vNUMA node limits
// of the hardware version's options, narrowed by the guest options entry for
// the same version, and nested hardware virtualization and performance
// counters fixed to false when the version does not support them. A nil or
// unknown value sets no limit. A cores per socket or vNUMA node count of 0
// means auto, so only their max is listed. Like ZonePolicy, the policy is only
// used as the right side of policy.Intersect or policy.CheckDefaults.
func OptionsPolicy(
	co *vimv1.VirtualMachineConfigOptionsStatus,
	guest *vimv1.VirtualMachineGuestOptionsStatus) vmopv1.VirtualMachineClassSpec {

	spec := vmopv1.VirtualMachineClassSpec{
		UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow,
	}
	if co == nil {
		return spec
	}

	var cpuAdv vmopv1.VirtualMachineClassCPUAdvancedPolicy
	if c := co.Capabilities; c != nil {
		if !c.NestedHVSupported {
			cpuAdv.NestedHardwareVirtualizationEnabled = vmopv1.FixedClassBool(false)
		}
		if !c.VPMCSupported {
			cpuAdv.PerformanceCountersEnabled = vmopv1.FixedClassBool(false)
		}
	}

	if hw := co.HardwareOptions; hw != nil {
		var (
			maxCPUs        int32
			minMem, maxMem *resource.Quantity
			maxCPS         int32
			maxNuma        int32
		)
		if len(hw.NumCPU) > 0 {
			maxCPUs = slices.Max(hw.NumCPU)
		}
		if o := hw.NumCoresPerSocket; o != nil {
			maxCPS = o.Max
		}
		if o := hw.NumNumaNodes; o != nil {
			maxNuma = o.Max
		}
		if m := hw.Memory; m != nil {
			minMem = nonZero(&m.Min)
			maxMem = nonZero(&m.Max)
		}

		if g := guestVersion(guest, hw.HardwareVersion); g != nil {
			if v := g.SupportedMaxCPUs; v > 0 && (maxCPUs == 0 || v < maxCPUs) {
				maxCPUs = v
			}
			if v := g.NumSupportedCoresPerSocket; v > 0 && (maxCPS == 0 || v < maxCPS) {
				maxCPS = v
			}
			if q := nonZero(g.SupportedMinMem); q != nil && (minMem == nil || q.Cmp(*minMem) > 0) {
				minMem = q
			}
			if q := nonZero(g.SupportedMaxMem); q != nil && (maxMem == nil || q.Cmp(*maxMem) < 0) {
				maxMem = q
			}
		}

		if maxCPUs > 0 {
			spec.CPU = &vmopv1.IntRange{Max: &maxCPUs}
		}
		if minMem != nil || maxMem != nil {
			spec.Memory = &vmopv1.ResourceQuantityRange{Min: minMem, Max: maxMem}
		}

		var topo vmopv1.VirtualMachineClassCPUTopologyPolicy
		if maxCPS > 0 {
			topo.CoresPerSocket = &vmopv1.IntRange{Max: &maxCPS}
		}
		if maxNuma > 0 {
			topo.VNUMANodeCount = &vmopv1.IntRange{Max: &maxNuma}
		}
		if topo != (vmopv1.VirtualMachineClassCPUTopologyPolicy{}) {
			cpuAdv.Topology = &topo
		}
	}

	if cpuAdv != (vmopv1.VirtualMachineClassCPUAdvancedPolicy{}) {
		spec.CPUAdvanced = &cpuAdv
	}
	return spec
}

// guestVersion returns the guest options entry for a hardware version, or
// nil.
func guestVersion(
	guest *vimv1.VirtualMachineGuestOptionsStatus,
	version string) *vimv1.VirtualMachineGuestOptionsHardwareVersionStatus {

	if guest == nil {
		return nil
	}
	for i := range guest.HardwareVersions {
		if guest.HardwareVersions[i].HardwareVersion == version {
			return &guest.HardwareVersions[i]
		}
	}
	return nil
}

// nonZero returns a copy of q, or nil when q is nil or not positive.
func nonZero(q *resource.Quantity) *resource.Quantity {
	if q == nil || q.Sign() <= 0 {
		return nil
	}
	c := q.DeepCopy()
	return &c
}

// ConfigOptionsName returns the name of the VirtualMachineConfigOptions
// object of a hardware version, for example vmx-21. vSphere writes a version
// below 10 with a leading zero, for example vmx-09.
func ConfigOptionsName(version int32) string {
	return fmt.Sprintf("vmx-%02d", version)
}

// HardwareVersions returns the hardware versions whose options limit a class
// in a zone with the given ConfigTargets. 0 means unknown, so that version's
// options set no limit.
//
//   - lo is the lowest version a VM of the class can get, which sets the
//     range minimums: the class's hardware.version.min.
//   - def is the version a VM gets when it sets none, whose options the class
//     defaults must fit: the class's hardware.version.default, or else the
//     smallest defaultHardwareVersion of the zone's clusters.
//   - hi is the highest version a VM can get, which sets the range maximums:
//     the class's hardware.version.max, or else the smallest
//     maxHardwareVersion of the zone's clusters, whichever is lower.
//
// None is above hi. A Deny class that does not list hardware.version permits a
// VM no version of its own, so all three are def.
func HardwareVersions(
	spec *vmopv1.VirtualMachineClassSpec,
	cts []vimv1.ConfigTarget) (lo, def, hi int32) {

	var zoneMax, zoneDef int32
	for i := range cts {
		s := &cts[i].Status
		if v := s.MaxHardwareVersion; v > 0 && (zoneMax == 0 || v < zoneMax) {
			zoneMax = v
		}
		if v := s.DefaultHardwareVersion; v > 0 && (zoneDef == 0 || v < zoneDef) {
			zoneDef = v
		}
	}

	hi = zoneMax
	def = zoneDef
	v := spec.Hardware.Version
	if v != nil {
		if v.Max != nil && (hi == 0 || *v.Max < hi) {
			hi = *v.Max
		}
		if v.Default != nil {
			def = *v.Default
		}
		if v.Min != nil {
			lo = *v.Min
		}
	}

	// Lower def first, because hi can become def below. The smallest default
	// can be above the smallest maximum when a cluster's default is unknown.
	if hi > 0 {
		lo, def = min(lo, hi), min(def, hi)
	}
	if v == nil && spec.UnlistedFieldPolicy != vmopv1.UnlistedFieldPolicyAllow {
		lo, hi = def, def
	}
	return lo, def, hi
}

// unlistedVersion returns the hardware versions a VM can get in a zone from a
// class that does not list hardware.version. Under Allow a VM gets the zone's
// default version and can use any version up to the zone's maximum, and a version
// that is not known sets no limit. Under Deny it always gets the default version,
// and the result is nil when that is not known.
func unlistedVersion(
	spec *vmopv1.VirtualMachineClassSpec,
	cts []vimv1.ConfigTarget) *vmopv1.IntRange {

	lo, def, hi := HardwareVersions(spec, cts)
	var r vmopv1.IntRange
	if lo > 0 {
		r.Min = &lo
	}
	if def > 0 {
		r.Default = &def
	}
	if hi > 0 {
		r.Max = &hi
	}
	if r == (vmopv1.IntRange{}) && spec.UnlistedFieldPolicy != vmopv1.UnlistedFieldPolicyAllow {
		return nil
	}
	return &r
}

// IntersectZone returns the class spec narrowed by the zone with the given
// ConfigTargets and hardware version options, and how the result differs
// from the spec. options holds the status of the VirtualMachineConfigOptions
// object of each hardware version, by version; a missing version sets no
// limit.
//
// The class is narrowed by ZonePolicy, with the memory minimum narrowed by the
// options of the lowest version, and the maximums and booleans by the options of
// the highest version (HardwareVersions), plus the CPU frequency limit: a VM
// cannot reserve more CPU than its vCPUs on the slowest host. The defaults
// must also fit the options of the default version; a default that does not
// is not compliant, but the ranges are not narrowed by that version.
func IntersectZone(
	spec *vmopv1.VirtualMachineClassSpec,
	cts []vimv1.ConfigTarget,
	options map[int32]*vimv1.VirtualMachineConfigOptionsStatus) (vmopv1.VirtualMachineClassSpec, policy.ComplianceIssues) {

	lo, def, hi := HardwareVersions(spec, cts)
	zp := ZonePolicy(cts)
	withOptions(&zp, OptionsPolicy(options[lo], nil), OptionsPolicy(options[hi], nil))
	out, issues := policy.Intersect(spec, &zp)

	if def > 0 {
		dp := OptionsPolicy(options[def], nil)
		d := policy.CheckDefaults(&out, &dp, fmt.Sprintf("at hardware version %d", def))
		issues.NotCompliant = append(issues.NotCompliant, d.NotCompliant...)
	}

	var minMHz int64
	for i := range cts {
		if v := cts[i].Status.MinHostCPUMHz; v > 0 && (minMHz == 0 || v < minMHz) {
			minMHz = v
		}
	}

	const field = "resources.requests.cpuFrequency"
	f := out.Resources.Requests.CPUFrequency
	if minMHz == 0 || out.CPU == nil || f == nil {
		return out, issues
	}
	if out.CPU.Default != nil {
		hi := int64(*out.CPU.Default) * minMHz
		if v, ok := f.Default.MHzValue(); ok && v > hi {
			issues.NotCompliantf(field, "default %s is above %dMHz", *f.Default, hi)
			out.Resources.Requests.CPUFrequency = nil
			return out, issues
		}
	}
	if out.CPU.Max != nil {
		hi := vmopv1.NewCPUFrequencyMHz(int64(*out.CPU.Max) * minMHz)
		out.Resources.Requests.CPUFrequency = policy.IntersectCPUFrequencyRange(
			field, f, &vmopv1.CPUFrequencyRange{Max: &hi}, &issues)
	}
	return out, issues
}

// withOptions narrows zp by the range minimums of lo and the range maximums
// and fixed booleans of hi, the options policies of the lowest and highest
// hardware versions.
func withOptions(zp *vmopv1.VirtualMachineClassSpec, lo, hi vmopv1.VirtualMachineClassSpec) {
	// No options policy has a CPU minimum.
	if o := hi.CPU; o != nil && (zp.CPU == nil || *o.Max < *zp.CPU.Max) {
		zp.CPU = o
	}
	zp.Memory = tighter(zp.Memory, minOf(lo.Memory), maxOf(hi.Memory))
	zp.CPUAdvanced = hi.CPUAdvanced
}

func minOf(r *vmopv1.ResourceQuantityRange) *resource.Quantity {
	if r == nil {
		return nil
	}
	return r.Min
}

func maxOf(r *vmopv1.ResourceQuantityRange) *resource.Quantity {
	if r == nil {
		return nil
	}
	return r.Max
}

// tighter returns r with its min raised to lo and its max lowered to hi. A
// nil value sets no limit.
func tighter(r *vmopv1.ResourceQuantityRange, lo, hi *resource.Quantity) *vmopv1.ResourceQuantityRange {
	if lo == nil && hi == nil {
		return r
	}
	out := &vmopv1.ResourceQuantityRange{}
	if r != nil {
		out = r.DeepCopy()
	}
	if lo != nil && (out.Min == nil || lo.Cmp(*out.Min) > 0) {
		out.Min = lo
	}
	if hi != nil && (out.Max == nil || hi.Cmp(*out.Max) < 0) {
		out.Max = hi
	}
	return out
}

// escapeMatch returns s as a path.Match pattern that matches only s.
func escapeMatch(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`*?[\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// UsableConfigTarget reports whether a ConfigTarget's status can be used. It
// can when it is ready, or when it was populated before and only failed to
// refresh, so a transient vCenter error does not clear the inventories. It
// cannot when it was never populated or its cluster is gone.
func UsableConfigTarget(ct *vimv1.ConfigTarget) bool {
	if pkgcond.IsTrue(ct, vimv1.ReadyConditionType) {
		return true
	}
	if ct.Status.ObservedGeneration == 0 {
		return false
	}
	return !ClusterGone(ct)
}

// ClusterGone reports whether the cluster of the ConfigTarget is known to not
// exist anymore.
func ClusterGone(ct *vimv1.ConfigTarget) bool {
	c := pkgcond.Get(ct, vimv1.ReadyConditionType)
	return c != nil && c.Reason == vimv1.ConfigTargetClusterNotFoundReason
}
