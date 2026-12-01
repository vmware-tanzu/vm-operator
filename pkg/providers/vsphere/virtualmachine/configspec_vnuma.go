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

	res := vmCtx.VM.Spec.Resources
	if res == nil || res.Size == nil || res.Size.CPU == nil {
		return
	}
	vmCPU := res.Size.CPU.Value()
	classCPU := vmopv1.ClassResourceDefault(vmClassSpec.CPU)
	if classCPU.Value() == vmCPU {
		return
	}

	if vmCPU <= 0 || vmCPU > math.MaxInt32 || vmCPU%int64(*nodes) != 0 {
		pkglog.FromContextOrDefault(vmCtx).V(4).Info(
			"Leaving vNUMA to vSphere: VM CPU count does not divide by the class node count",
			"cpus", vmCPU, "vnumaNodeCount", *nodes)
		configSpec.VirtualNuma.CoresPerNumaNode = nil
		return
	}

	cores := int32(vmCPU / int64(*nodes)) //nolint:gosec // bounded by the check above
	configSpec.VirtualNuma.CoresPerNumaNode = &cores
}
