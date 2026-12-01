// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"math"

	vimtypes "github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
)

// adjustClassVNUMA recomputes the class's cores per NUMA node for the VM's own
// CPU count. The class projects coresPerNumaNode from its CPU default and its
// vNUMA node count, but a VM that sets its own CPU size must keep the node
// count, so the cores per node follow the VM's size. If the VM's size does not
// divide by the node count, the class's value is left out, which leaves vNUMA
// to vSphere, rather than sending a node layout the VM cannot have.
//
// A VM that sets its own node count is not touched: the compute overlay
// applies that value over the class's.
func adjustClassVNUMA(
	vmCtx pkgctx.VirtualMachineContext,
	vmClassSpec vmopv1.VirtualMachineClassSpec,
	configSpec *vimtypes.VirtualMachineConfigSpec) {

	if !pkgcfg.FromContext(vmCtx).Features.VMServiceClasslessVM {
		return
	}
	if configSpec.VirtualNuma == nil || configSpec.VirtualNuma.CoresPerNumaNode == nil {
		return
	}

	cpuAdv := vmClassSpec.CPUAdvanced
	if cpuAdv == nil || cpuAdv.Topology == nil {
		return
	}
	nodes := vmopv1.ClassIntDefault(cpuAdv.Topology.VNUMANodeCount)
	if nodes == nil || *nodes <= 0 {
		return
	}

	if vmAdv := vmCtx.VM.Spec.CPUAdvanced; vmAdv != nil &&
		vmAdv.Topology != nil && vmAdv.Topology.VNUMANodeCount != nil {

		return
	}

	cores := int64(*configSpec.VirtualNuma.CoresPerNumaNode)

	// A VM that sets its own CPU size gets cores per node that follow it.
	res := vmCtx.VM.Spec.Resources
	if res != nil && res.Size != nil && res.Size.CPU != nil {
		vmCPU := res.Size.CPU.Value()
		classCPU := vmopv1.ClassResourceDefault(vmClassSpec.CPU)
		if classCPU.Value() != vmCPU {
			if vmCPU <= 0 || vmCPU > math.MaxInt32 || vmCPU%int64(*nodes) != 0 {
				pkglog.FromContextOrDefault(vmCtx).V(4).Info(
					"Leaving vNUMA to vSphere: VM CPU count does not divide by the class node count",
					"cpus", vmCPU, "vnumaNodeCount", *nodes)
				configSpec.VirtualNuma.CoresPerNumaNode = nil
				return
			}
			cores = vmCPU / int64(*nodes)
		}
	}

	// Whatever the cores per node, they must fit the cores per socket in
	// effect: the VM's own value, otherwise the class's.
	if cps := effectiveCoresPerSocket(vmCtx, cpuAdv); cores > 0 && cps > 0 &&
		cores%int64(cps) != 0 && int64(cps)%cores != 0 {

		pkglog.FromContextOrDefault(vmCtx).V(4).Info(
			"Leaving vNUMA to vSphere: cores per NUMA node do not fit cores per socket",
			"coresPerNumaNode", cores, "vnumaNodeCount", *nodes, "coresPerSocket", cps)
		configSpec.VirtualNuma.CoresPerNumaNode = nil
		return
	}

	out := int32(cores) //nolint:gosec // bounded by the class projection and the VM size check
	configSpec.VirtualNuma.CoresPerNumaNode = &out
}

// effectiveCoresPerSocket returns the VM's cores per socket, otherwise the
// class's default, or zero when neither is set.
func effectiveCoresPerSocket(
	vmCtx pkgctx.VirtualMachineContext,
	classCPU *vmopv1.VirtualMachineClassCPUAdvancedSpec) int32 {

	if vmAdv := vmCtx.VM.Spec.CPUAdvanced; vmAdv != nil &&
		vmAdv.Topology != nil && vmAdv.Topology.CoresPerSocket != nil &&
		*vmAdv.Topology.CoresPerSocket > 0 {

		return *vmAdv.Topology.CoresPerSocket
	}
	if v := vmopv1.ClassIntDefault(classCPU.Topology.CoresPerSocket); v != nil {
		return *v
	}
	return 0
}
