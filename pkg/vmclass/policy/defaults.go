// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

// CheckDefaults reports the defaults of a that b does not permit, as not
// compliant. It only checks: unlike Intersect, it does not narrow a's min or
// max, so b can be narrower than the bounds a VM can reach, for example the
// options of the hardware version a VM gets by default. where, when not
// empty, is appended to each message.
//
// It checks the cpu and memory defaults and the cpuAdvanced topology defaults
// against b's min and max, and the cpuAdvanced nested hardware virtualization
// and performance counter defaults against a fixed boolean of b. A
// topology default of 0 means auto and is always permitted.
func CheckDefaults(a, b *vmopv1.VirtualMachineClassSpec, where string) ComplianceIssues {
	var issues ComplianceIssues

	if a.CPU != nil && b.CPU != nil {
		defaultWithin("cpu", where, intBounds(a.CPU), intBounds(b.CPU),
			cmp.Compare[int32], intString, &issues)
	}
	if a.Memory != nil && b.Memory != nil {
		defaultWithin("memory", where, quantityBounds(a.Memory), quantityBounds(b.Memory),
			compareQuantity, quantityString, &issues)
	}

	ac, bc := a.CPUAdvanced, b.CPUAdvanced
	if ac == nil || bc == nil {
		return issues
	}

	if at, bt := ac.Topology, bc.Topology; at != nil && bt != nil {
		topology := func(name string, a, b *vmopv1.IntRange) {
			if a != nil && b != nil && (a.Default == nil || *a.Default != 0) {
				defaultWithin("cpuAdvanced.topology."+name, where, intBounds(a), intBounds(b),
					cmp.Compare[int32], intString, &issues)
			}
		}
		topology("coresPerSocket", at.CoresPerSocket, bt.CoresPerSocket)
		topology("vnumaNodeCount", at.VNUMANodeCount, bt.VNUMANodeCount)
	}

	boolean := func(name string, a, b *vmopv1.BoolPolicy) {
		if a != nil && a.Default != nil && fixed(b) && *a.Default != *b.Default {
			msg := "default %t is not supported"
			if where != "" {
				msg += " " + where
			}
			issues.notCompliantf("cpuAdvanced."+name, msg, *a.Default)
		}
	}
	boolean("nestedHardwareVirtualizationEnabled",
		ac.NestedHardwareVirtualizationEnabled, bc.NestedHardwareVirtualizationEnabled)
	boolean("performanceCountersEnabled",
		ac.PerformanceCountersEnabled, bc.PerformanceCountersEnabled)

	return issues
}

// DefaultsOf returns the VM spec that class gives a VM that sets nothing: the
// field of the VM at the path of each class policy that has a default, and no
// other field. A class field and its VM field have the same path, except that
// hardware.version is spec.minHardwareVersion. A class default NIC has no
// name, so the NICs are named eth0, eth1 and so on, in order.
//
// It leaves out the class fields that the VM has no field for:
// hardware.instanceStorage, whose volumes are created from the default, and
// the vmx-23 booleans cpuAdvanced.reservationLockedToMax and
// cpuAdvanced.topology.numaFixedAutoAffinityEnabled.
func DefaultsOf(class *vmopv1.VirtualMachineClassSpec) vmopv1.VirtualMachineSpec {
	var s vmopv1.VirtualMachineSpec
	if class == nil {
		return s
	}

	s.CPU = copyOf(intDefault(class.CPU))
	s.Memory = quantityOf(class.Memory)
	s.MinHardwareVersion = *ptrOr(intDefault(class.Hardware.Version))
	s.ReservedProfileName = copyOf(enumDefault(class.ReservedProfileName))

	var res vmopv1.VirtualMachineResourcesSpec
	res.Requests = resourcesOf(class.Resources.Requests)
	res.Limits = resourcesOf(class.Resources.Limits)
	setIfSet(&s.Resources, res)

	var hw vmopv1.VirtualMachineHardwareSpec
	if p := class.Hardware.VGPUs; p != nil {
		for _, d := range p.Default {
			hw.VGPUs = append(hw.VGPUs, vmopv1.VirtualMachineVGPUDevice{
				Name:        d.Name,
				ProfileName: d.ProfileName,
				Type:        d.Type,
				EnableUVM:   copyOf(d.EnableUVM),
			})
		}
	}
	if p := class.Hardware.DynamicDirectPathIODevices; p != nil {
		for _, d := range p.Default {
			hw.DynamicDirectPathIODevices = append(hw.DynamicDirectPathIODevices,
				vmopv1.VirtualMachineDynamicDirectPathIODevice{
					Name:        d.Name,
					VendorID:    ptr.To(d.VendorID),
					DeviceID:    ptr.To(d.DeviceID),
					CustomLabel: d.CustomLabel,
				})
		}
	}
	setIfSet(&s.Hardware, hw)

	var net vmopv1.VirtualMachineNetworkSpec
	if p := class.Network.Interfaces; p != nil {
		for i, t := range p.Default {
			net.Interfaces = append(net.Interfaces, vmopv1.VirtualMachineNetworkInterfaceSpec{
				Name:                                   fmt.Sprintf("eth%d", i),
				VirtualMachineNetworkInterfaceTemplate: *t.DeepCopy(),
			})
		}
	}
	setIfSet(&s.Network, net)

	setIfSet(&s.Advanced, advancedDefaultsOf(class.Advanced))
	setIfSet(&s.CPUAdvanced, cpuAdvancedDefaultsOf(class.CPUAdvanced))

	var mem vmopv1.VirtualMachineMemoryAdvancedSpec
	if p := class.MemoryAdvanced; p != nil {
		mem.HotAddEnabled = boolDefault(p.HotAddEnabled)
		mem.ReservationLockedToMax = boolDefault(p.ReservationLockedToMax)
	}
	setIfSet(&s.MemoryAdvanced, mem)

	var boot vmopv1.VirtualMachineBootOptions
	if p := class.BootOptions; p != nil {
		if p.Firmware != nil {
			boot.Firmware = p.Firmware.Default
		}
		if p.NetworkBootProtocol != nil {
			boot.NetworkBootProtocol = p.NetworkBootProtocol.Default
		}
		if p.BootDelay != nil {
			boot.BootDelay = p.BootDelay.Default.DeepCopy()
		}
		if p.BootRetry != nil {
			boot.BootRetry = p.BootRetry.Default
		}
		if p.BootRetryDelay != nil {
			boot.BootRetryDelay = p.BootRetryDelay.Default.DeepCopy()
		}
		if p.EFISecureBoot != nil {
			boot.EFISecureBoot = p.EFISecureBoot.Default
		}
	}
	setIfSet(&s.BootOptions, boot)

	return s
}

func advancedDefaultsOf(p *vmopv1.VirtualMachineClassAdvancedPolicy) vmopv1.VirtualMachineAdvancedSpec {
	var a vmopv1.VirtualMachineAdvancedSpec
	if p == nil {
		return a
	}
	a.PreferHTEnabled = boolDefault(p.PreferHTEnabled)
	a.HugePages1GEnabled = boolDefault(p.HugePages1GEnabled)
	a.TimeTrackerLowLatencyEnabled = boolDefault(p.TimeTrackerLowLatencyEnabled)
	a.CPUAffinityExclusiveNoStatsEnabled = boolDefault(p.CPUAffinityExclusiveNoStatsEnabled)
	a.VMXSwapEnabled = boolDefault(p.VMXSwapEnabled)
	if l := p.PNUMANodeAffinity; l != nil && l.Default != nil {
		a.PNUMANodeAffinity = slices.Clone(*l.Default)
	}
	if l := p.ExtraConfig; l != nil {
		a.ExtraConfig = slices.Clone(l.Default)
	}
	if l := p.ChangeBlockTracking; l != nil {
		a.ChangeBlockTracking = copyOf(l.Default)
	}
	if l := p.BootDiskCapacity; l != nil && l.Default != nil {
		a.BootDiskCapacity = ptr.To(l.Default.DeepCopy())
	}
	if l := p.DefaultVolumeProvisioningMode; l != nil {
		a.DefaultVolumeProvisioningMode = l.Default
	}
	return a
}

func cpuAdvancedDefaultsOf(p *vmopv1.VirtualMachineClassCPUAdvancedPolicy) vmopv1.VirtualMachineCPUAdvancedSpec {
	var a vmopv1.VirtualMachineCPUAdvancedSpec
	if p == nil {
		return a
	}
	if d := enumDefault(p.LatencySensitivity); d != nil {
		a.LatencySensitivity = ptr.To(vmopv1.VirtualMachineLatencySensitivityLevel(*d))
	}
	a.HotAddEnabled = boolDefault(p.HotAddEnabled)
	a.IOMMUEnabled = boolDefault(p.IOMMUEnabled)
	a.NestedHardwareVirtualizationEnabled = boolDefault(p.NestedHardwareVirtualizationEnabled)
	a.PerformanceCountersEnabled = boolDefault(p.PerformanceCountersEnabled)
	if t := p.Topology; t != nil {
		var topology vmopv1.VirtualMachineCPUTopologySpec
		topology.CoresPerSocket = copyOf(intDefault(t.CoresPerSocket))
		topology.VNUMANodeCount = copyOf(intDefault(t.VNUMANodeCount))
		setIfSet(&a.Topology, topology)
	}
	return a
}

func resourcesOf(p vmopv1.VirtualMachineClassResourcePolicy) *vmopv1.VirtualMachineResourceQuantity {
	var r vmopv1.VirtualMachineResourceQuantity
	if p.CPUFrequency != nil {
		r.CPUFrequency = copyOf(p.CPUFrequency.Default)
	}
	r.Memory = quantityOf(p.Memory)
	if reflect.ValueOf(r).IsZero() {
		return nil
	}
	return &r
}

func quantityOf(p *vmopv1.ResourceQuantityRange) *resource.Quantity {
	if p == nil || p.Default == nil {
		return nil
	}
	return ptr.To(p.Default.DeepCopy())
}

func intDefault(p *vmopv1.IntRange) *int32 {
	if p == nil {
		return nil
	}
	return p.Default
}

func boolDefault(p *vmopv1.BoolPolicy) *bool {
	if p == nil {
		return nil
	}
	return copyOf(p.Default)
}

func enumDefault(p *vmopv1.EnumPolicy) *string {
	if p == nil {
		return nil
	}
	return p.Default
}

// copyOf returns a pointer to a copy of what p points to, or nil.
func copyOf[T any](p *T) *T {
	if p == nil {
		return nil
	}
	return ptr.To(*p)
}

// setIfSet sets *dst to a pointer to v unless v is the zero value.
func setIfSet[T any](dst **T, v T) {
	if !reflect.ValueOf(v).IsZero() {
		*dst = &v
	}
}
