// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package vmclass computes the status of a VirtualMachineClass: what a VM of
// the class can get in each zone. The status is display only. Admission and
// placement never read it.
package vmclass

import (
	"cmp"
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
// An unknown value is not listed, so it sets no limit. The device lists are
// always listed, with one exact entry per device, so a zone with no devices
// permits none. The ranges have bounds and no default, so the policy is not
// a valid class spec. It is only used as the right side of policy.Intersect.
//
// The CPU frequency limit depends on the class's vCPU count, so it is not in
// the policy. IntersectZone applies it.
func ZonePolicy(cts []vimv1.ConfigTarget) vmopv1.VirtualMachineClassSpec {
	var (
		maxCPUs, maxMem *resource.Quantity
		maxNuma, maxHW  int32
		vgpus           = map[string]struct{}{}
		devices         = map[[2]int64]struct{}{}
	)

	for i := range cts {
		s := &cts[i].Status

		if v := int64(s.MaxCPUsPerVM); v > 0 {
			if maxCPUs == nil || v < maxCPUs.Value() {
				maxCPUs = resource.NewQuantity(v, resource.DecimalSI)
			}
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
	if maxCPUs != nil {
		spec.CPU = &vmopv1.ResourceQuantityRange{Max: maxCPUs}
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

// IntersectZone returns the class spec narrowed by the zone with the given
// ConfigTargets, and how the result differs from the spec. It is
// policy.Intersect with ZonePolicy, plus the CPU frequency limit: a VM cannot
// reserve more CPU than its vCPUs on the slowest host.
func IntersectZone(
	spec *vmopv1.VirtualMachineClassSpec,
	cts []vimv1.ConfigTarget) (vmopv1.VirtualMachineClassSpec, policy.ComplianceIssues) {

	zp := ZonePolicy(cts)
	out, issues := policy.Intersect(spec, &zp)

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
		hi := out.CPU.Default.Value() * minMHz
		if v, ok := f.Default.MHzValue(); ok && v > hi {
			issues.NotCompliantf(field, "default %s is above %dMHz", *f.Default, hi)
			out.Resources.Requests.CPUFrequency = nil
			return out, issues
		}
	}
	if out.CPU.Max != nil {
		hi := vmopv1.NewCPUFrequencyMHz(out.CPU.Max.Value() * minMHz)
		out.Resources.Requests.CPUFrequency = policy.IntersectCPUFrequencyRange(
			field, f, &vmopv1.CPUFrequencyRange{Max: &hi}, &issues)
	}
	return out, issues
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
// refresh, so a transient vCenter error does not clear the zone status. It
// cannot when it was never populated or its cluster is gone.
func UsableConfigTarget(ct *vimv1.ConfigTarget) bool {
	if pkgcond.IsTrue(ct, vimv1.ReadyConditionType) {
		return true
	}
	if ct.Status.ObservedGeneration == 0 {
		return false
	}
	c := pkgcond.Get(ct, vimv1.ReadyConditionType)
	return c == nil || c.Reason != vimv1.ConfigTargetClusterNotFoundReason
}
