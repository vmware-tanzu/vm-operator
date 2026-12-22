// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"cmp"

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// withinBounds returns the policy Check uses: class with the min and max of
// every range narrowed by each bound, and the pNUMA node IDs limited to what
// each bound allows. Unlike Intersect, it keeps a range's default, bounds a
// range that has no default, and never drops a field that does not fit,
// because Check does not check defaults and must still check the field.
// Under Allow, a field the class does not list gets the bound's limits. A
// boolean a bound fixes, such as nested hardware virtualization on a
// hardware version that does not support it, permits only the bound's
// value.
func withinBounds(
	class *vmopv1.VirtualMachineClassSpec,
	bounds []*vmopv1.VirtualMachineClassSpec) *vmopv1.VirtualMachineClassSpec {

	p := class.DeepCopy()
	allow := p.UnlistedFieldPolicy == vmopv1.UnlistedFieldPolicyAllow

	for _, b := range bounds {
		if b == nil {
			continue
		}
		p.CPU = boundQuantity(allow, p.CPU, b.CPU)
		p.Memory = boundQuantity(allow, p.Memory, b.Memory)
		p.Hardware.Version = boundInt(allow, p.Hardware.Version, b.Hardware.Version)

		r, br := &p.Resources, &b.Resources
		r.Requests.CPUFrequency = boundCPUFrequency(allow, r.Requests.CPUFrequency, br.Requests.CPUFrequency)
		r.Requests.Memory = boundQuantity(allow, r.Requests.Memory, br.Requests.Memory)
		r.Limits.CPUFrequency = boundCPUFrequency(allow, r.Limits.CPUFrequency, br.Limits.CPUFrequency)
		r.Limits.Memory = boundQuantity(allow, r.Limits.Memory, br.Limits.Memory)

		if b.CPUAdvanced != nil && b.CPUAdvanced.Topology != nil {
			bt := b.CPUAdvanced.Topology
			if p.CPUAdvanced == nil {
				p.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{}
			}
			if p.CPUAdvanced.Topology == nil {
				p.CPUAdvanced.Topology = &vmopv1.VirtualMachineClassCPUTopologySpec{}
			}
			t := p.CPUAdvanced.Topology
			t.CoresPerSocket = boundInt(allow, t.CoresPerSocket, bt.CoresPerSocket)
			t.VNUMANodeCount = boundInt(allow, t.VNUMANodeCount, bt.VNUMANodeCount)
		}

		if bc := b.CPUAdvanced; bc != nil {
			nested := boundBool(allow, cpuAdvancedOf(p).NestedHardwareVirtualizationEnabled,
				bc.NestedHardwareVirtualizationEnabled)
			counters := boundBool(allow, cpuAdvancedOf(p).PerformanceCountersEnabled,
				bc.PerformanceCountersEnabled)
			if nested != nil || counters != nil {
				if p.CPUAdvanced == nil {
					p.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{}
				}
				p.CPUAdvanced.NestedHardwareVirtualizationEnabled = nested
				p.CPUAdvanced.PerformanceCountersEnabled = counters
			}
		}

		if b.Advanced != nil && b.Advanced.PNUMANodeAffinity != nil {
			if p.Advanced == nil {
				p.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{}
			}
			p.Advanced.PNUMANodeAffinity = boundInt32List(allow, p.Advanced.PNUMANodeAffinity, b.Advanced.PNUMANodeAffinity)
		}

		// Under Allow, a device list the class does not list is still
		// limited to the devices of the zone, so it must be checked.
		if allow && p.Hardware.VGPUs == nil && b.Hardware.VGPUs != nil {
			p.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{}
		}
		if allow && p.Hardware.DynamicDirectPathIODevices == nil && b.Hardware.DynamicDirectPathIODevices != nil {
			p.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{}
		}
	}
	return p
}

// cpuAdvancedOf returns p's cpuAdvanced, or an empty one.
func cpuAdvancedOf(p *vmopv1.VirtualMachineClassSpec) *vmopv1.VirtualMachineClassCPUAdvancedPolicy {
	if p.CPUAdvanced == nil {
		return &vmopv1.VirtualMachineClassCPUAdvancedPolicy{}
	}
	return p.CPUAdvanced
}

// boundBool returns a fixed b, which permits only its default, in place of
// a, so a VM value other than b's default is not compliant. A b that is not
// fixed sets no limit. Under Deny, a boolean the class does not list stays
// unlisted, because a VM must leave it unset anyway.
func boundBool(allow bool, a, b *vmopv1.BoolPolicy) *vmopv1.BoolPolicy {
	if !fixed(b) || (a == nil && !allow) {
		return a
	}
	return b.DeepCopy()
}

// narrowBounds returns the larger min and the smaller max.
func narrowBounds[T any](lo, hi, blo, bhi *T, compare func(x, y T) int) (*T, *T) {
	if blo != nil && (lo == nil || compare(*blo, *lo) > 0) {
		lo = blo
	}
	if bhi != nil && (hi == nil || compare(*bhi, *hi) < 0) {
		hi = bhi
	}
	return lo, hi
}

func boundQuantity(allow bool, a, b *vmopv1.ResourceQuantityRange) *vmopv1.ResourceQuantityRange {
	if b == nil || (a == nil && !allow) {
		return a
	}
	if a == nil {
		a = &vmopv1.ResourceQuantityRange{}
	}
	a.Min, a.Max = narrowBounds(a.Min, a.Max, b.Min, b.Max,
		func(x, y resource.Quantity) int { return x.Cmp(y) })
	return a
}

func boundInt(allow bool, a, b *vmopv1.IntRange) *vmopv1.IntRange {
	if b == nil || (a == nil && !allow) {
		return a
	}
	if a == nil {
		a = &vmopv1.IntRange{}
	}
	a.Min, a.Max = narrowBounds(a.Min, a.Max, b.Min, b.Max, cmp.Compare[int32])
	return a
}

func boundCPUFrequency(allow bool, a, b *vmopv1.CPUFrequencyRange) *vmopv1.CPUFrequencyRange {
	if b == nil || (a == nil && !allow) {
		return a
	}
	if a == nil {
		a = &vmopv1.CPUFrequencyRange{}
	}
	a.Min, a.Max = narrowBounds(a.Min, a.Max, b.Min, b.Max,
		func(x, y vmopv1.CPUFrequency) int {
			xv, xok := x.MHzValue()
			yv, yok := y.MHzValue()
			if !xok || !yok {
				return 0
			}
			return cmp.Compare(xv, yv)
		})
	return a
}

// boundInt32List limits a's allowed values to b's. a's default is kept and
// not checked.
func boundInt32List(allow bool, a, b *vmopv1.Int32ListPolicy) *vmopv1.Int32ListPolicy {
	if a == nil {
		if !allow {
			return nil
		}
		return b.DeepCopy()
	}
	def := a.Default
	a.Default = nil
	var ignored ComplianceIssues
	out := IntersectInt32List("", a, b, &ignored)
	out.Default = def
	return out
}

// zoneDevices holds the devices the bounds list. A nil set means no bound
// lists that device type, so it is not checked.
type zoneDevices struct {
	profiles map[string]struct{}
	devices  map[[2]int64]struct{}
}

func zoneDevicesOf(bounds []*vmopv1.VirtualMachineClassSpec) zoneDevices {
	var z zoneDevices
	for _, b := range bounds {
		if b == nil {
			continue
		}
		if l := b.Hardware.VGPUs; l != nil && l.Allowed != nil {
			if z.profiles == nil {
				z.profiles = map[string]struct{}{}
			}
			for _, e := range *l.Allowed {
				if e.ProfileName == nil {
					continue
				}
				if name, ok := literal(*e.ProfileName); ok {
					z.profiles[name] = struct{}{}
				}
			}
		}
		if l := b.Hardware.DynamicDirectPathIODevices; l != nil && l.Allowed != nil {
			if z.devices == nil {
				z.devices = map[[2]int64]struct{}{}
			}
			for _, e := range *l.Allowed {
				if e.VendorID != nil && e.DeviceID != nil {
					z.devices[[2]int64{*e.VendorID, *e.DeviceID}] = struct{}{}
				}
			}
		}
	}
	return z
}
