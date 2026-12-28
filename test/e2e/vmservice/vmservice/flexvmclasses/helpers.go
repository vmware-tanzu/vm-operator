// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package flexvmclasses

import (
	"context"

	ginkgo "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

const mib = 1024 * 1024

// computeSnapshot is the CPU and memory configuration a VM realized in
// vSphere. Unset reservations are recorded as zero and unset limits as -1,
// which is how vSphere reports an unlimited allocation.
type computeSnapshot struct {
	NumCPU            int32 `json:"numCPU"`
	MemoryMB          int32 `json:"memoryMB"`
	CPUReservation    int64 `json:"cpuReservation"`
	CPULimit          int64 `json:"cpuLimit"`
	MemoryReservation int64 `json:"memoryReservation"`
	MemoryLimit       int64 `json:"memoryLimit"`

	CoresPerSocket int32 `json:"coresPerSocket"`
	CPUHotAdd      bool  `json:"cpuHotAdd"`
	// CPUHotRemove has no typed class or VM field. It is the legacy class's raw
	// cpuHotRemoveEnabled key as vSphere reports it, so the upgrade specs can
	// check that a key with no typed counterpart still reaches the VM.
	CPUHotRemove bool `json:"cpuHotRemove"`
	MemoryHotAdd bool `json:"memoryHotAdd"`
}

// getComputeSnapshot reads the VM's hardware and allocations through the
// property collector.
func getComputeSnapshot(ctx context.Context, vimClient *vim25.Client, moID string) computeSnapshot {
	ginkgo.GinkgoHelper()

	var vmMO mo.VirtualMachine
	ref := vimtypes.ManagedObjectReference{Type: "VirtualMachine", Value: moID}
	Expect(property.DefaultCollector(vimClient).RetrieveOne(ctx, ref, []string{"config"}, &vmMO)).To(Succeed(), "failed to retrieve config of VM %s", moID)
	Expect(vmMO.Config).NotTo(BeNil(), "VM %s has no config", moID)

	alloc := func(a *vimtypes.ResourceAllocationInfo) (reservation, limit int64) {
		limit = -1
		if a == nil {
			return
		}
		if a.Reservation != nil {
			reservation = *a.Reservation
		}
		if a.Limit != nil {
			limit = *a.Limit
		}
		return
	}

	s := computeSnapshot{
		NumCPU:         vmMO.Config.Hardware.NumCPU,
		MemoryMB:       vmMO.Config.Hardware.MemoryMB,
		CoresPerSocket: ptr.DerefWithDefault(vmMO.Config.Hardware.NumCoresPerSocket, 0),
		CPUHotAdd:      ptr.DerefWithDefault(vmMO.Config.CpuHotAddEnabled, false),
		CPUHotRemove:   ptr.DerefWithDefault(vmMO.Config.CpuHotRemoveEnabled, false),
		MemoryHotAdd:   ptr.DerefWithDefault(vmMO.Config.MemoryHotAddEnabled, false),
	}
	s.CPUReservation, s.CPULimit = alloc(vmMO.Config.CpuAllocation)
	s.MemoryReservation, s.MemoryLimit = alloc(vmMO.Config.MemoryAllocation)
	return s
}

// expectFixedRange asserts that the range is fixed at the given value, which
// is how a legacy scalar is represented in v1alpha6.
func expectFixedRange(r *vmopv1.ResourceQuantityRange, want resource.Quantity, what string) {
	ginkgo.GinkgoHelper()

	Expect(r).NotTo(BeNil(), "%s range is unset", what)
	Expect(r.Min).NotTo(BeNil(), "%s min is unset", what)
	Expect(r.Max).NotTo(BeNil(), "%s max is unset", what)
	Expect(r.Default).NotTo(BeNil(), "%s default is unset", what)
	Expect(r.Min.Cmp(want)).To(BeZero(), "%s min is %s, want %s", what, r.Min, &want)
	Expect(r.Max.Cmp(want)).To(BeZero(), "%s max is %s, want %s", what, r.Max, &want)
	Expect(r.Default.Cmp(want)).To(BeZero(), "%s default is %s, want %s", what, r.Default, &want)
}

// expectFixedCPU asserts that the vCPU range is fixed at the given count, which
// is how a legacy count is represented in v1alpha6.
func expectFixedCPU(r *vmopv1.IntRange, want int64, what string) {
	ginkgo.GinkgoHelper()

	Expect(r).NotTo(BeNil(), "%s range is unset", what)
	Expect(r.Min).To(HaveValue(BeEquivalentTo(want)), "%s min", what)
	Expect(r.Max).To(HaveValue(BeEquivalentTo(want)), "%s max", what)
	Expect(r.Default).To(HaveValue(BeEquivalentTo(want)), "%s default", what)
}

// expectLegacyAllocation asserts how a legacy request or limit appears in
// v1alpha6: a zero legacy value is an unset range and anything else a fixed
// range.
func expectLegacyAllocation(r *vmopv1.ResourceQuantityRange, legacy resource.Quantity, what string) {
	ginkgo.GinkgoHelper()

	if legacy.IsZero() {
		Expect(r).To(BeNil(), "%s should be unset for a zero legacy value", what)
		return
	}
	expectFixedRange(r, legacy, what)
}
