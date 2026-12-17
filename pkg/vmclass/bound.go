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

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
)

// Bound is the hardware limit of one zone. A zero or nil field is unknown and
// sets no limit. A class is narrowed by it the same way a child class is
// narrowed by its parent.
type Bound struct {
	// MaxCPUs is the largest vCPU count a VM can have.
	MaxCPUs *resource.Quantity

	// MaxMemory is the largest memory a VM can have.
	MaxMemory *resource.Quantity

	// MinHostCPUMHz is the speed of the slowest host CPU, in MHz.
	MinHostCPUMHz int64

	// MaxHostNumaNodes is the NUMA node count of the largest host.
	MaxHostNumaNodes int32

	// MaxHardwareVersion is the largest virtual hardware version.
	MaxHardwareVersion int32

	// VGPUProfiles are the vGPU profile names the zone has, sorted.
	VGPUProfiles []string

	// DirectPathIODevices are the Dynamic DirectPath I/O devices the zone
	// has, sorted. Only VendorID and DeviceID are set, because they are the
	// key a class matches on.
	DirectPathIODevices []vmopv1.DynamicDirectPathIODevice
}

// BoundFromConfigTargets returns the bound of a zone from the ConfigTarget of
// each of its clusters. A VM can be placed on any cluster of the zone, so a
// size or version takes the smallest value of all clusters, and a device list
// takes the devices of every cluster. The host NUMA node count takes the
// largest value, because a node ID is valid if any host has that node.
func BoundFromConfigTargets(cts []vimv1.ConfigTarget) Bound {
	var b Bound

	vgpus := map[string]struct{}{}
	devices := map[vmopv1.DynamicDirectPathIODevice]struct{}{}

	for i := range cts {
		s := &cts[i].Status

		if v := int64(s.MaxCPUsPerVM); v > 0 {
			if b.MaxCPUs == nil || v < b.MaxCPUs.Value() {
				b.MaxCPUs = resource.NewQuantity(v, resource.DecimalSI)
			}
		}
		if q := s.SupportedMaxMem; q != nil && q.Sign() > 0 {
			if b.MaxMemory == nil || q.Cmp(*b.MaxMemory) < 0 {
				c := q.DeepCopy()
				b.MaxMemory = &c
			}
		}
		if v := s.MinHostCPUMHz; v > 0 {
			if b.MinHostCPUMHz == 0 || v < b.MinHostCPUMHz {
				b.MinHostCPUMHz = v
			}
		}
		if v := s.MaxHostNumaNodes; v > b.MaxHostNumaNodes {
			b.MaxHostNumaNodes = v
		}
		if v := s.MaxHardwareVersion; v > 0 {
			if b.MaxHardwareVersion == 0 || v < b.MaxHardwareVersion {
				b.MaxHardwareVersion = v
			}
		}
		for _, p := range s.VGPUProfile {
			vgpus[p.ProfileName] = struct{}{}
		}
		for _, d := range s.DynamicPassthroughDevices {
			devices[vmopv1.DynamicDirectPathIODevice{
				VendorID: int64(d.VendorID),
				DeviceID: int64(d.DeviceID),
			}] = struct{}{}
		}
	}

	for p := range vgpus {
		b.VGPUProfiles = append(b.VGPUProfiles, p)
	}
	slices.Sort(b.VGPUProfiles)

	for d := range devices {
		b.DirectPathIODevices = append(b.DirectPathIODevices, d)
	}
	slices.SortFunc(b.DirectPathIODevices, func(a, b vmopv1.DynamicDirectPathIODevice) int {
		return cmp.Or(
			cmp.Compare(a.VendorID, b.VendorID),
			cmp.Compare(a.DeviceID, b.DeviceID))
	})

	return b
}
