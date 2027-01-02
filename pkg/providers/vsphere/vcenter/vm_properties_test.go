// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vcenter_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware/govmomi/object"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func vmPropertiesTests() {
	var (
		ctx         *builder.TestContextForVCSim
		nsInfo      builder.WorkloadNamespaceInfo
		vcVM        *object.VirtualMachine
		childRP     *object.ResourcePool
		childFolder *object.Folder
		vmProps     []string
	)

	BeforeEach(func() {
		ctx = suite.NewTestContextForVCSim(builder.VCSimTestConfig{})
		nsInfo = ctx.CreateWorkloadNamespace()
		vmProps = []string{"config", "parent", "resourcePool"}

		policy, folder := ctx.CreateVirtualMachineSetResourcePolicy("child", nsInfo)
		childFolder = folder
		childRP = ctx.GetResourcePoolForNamespace(
			nsInfo.Namespace, "", policy.Spec.ResourcePool.Name)

		var err error
		vcVM, err = ctx.Finder.VirtualMachine(ctx, "DC0_C0_RP0_VM0")
		Expect(err).ToNot(HaveOccurred())

		task, err := vcVM.Relocate(ctx, vimtypes.VirtualMachineRelocateSpec{
			Folder: new(childFolder.Reference()),
			Pool:   new(childRP.Reference()),
		}, vimtypes.VirtualMachineMovePriorityDefaultPriority)
		Expect(err).ToNot(HaveOccurred())
		Expect(task.Wait(ctx)).To(Succeed())
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
	})

	It("returns the VM, ResourcePool, Folder, and Host", func() {
		props, err := vcenter.GetVirtualMachineProperties(
			ctx, ctx.VCClient.Client, vcVM.Reference(), vmProps)
		Expect(err).ToNot(HaveOccurred())

		moVM, moRP, moFolder := props.VM, props.ResourcePool, props.Folder

		Expect(moVM.Self).To(Equal(vcVM.Reference()))
		Expect(moVM.Config).ToNot(BeNil())
		Expect(moVM.ResourcePool).To(HaveValue(Equal(childRP.Reference())))
		Expect(moVM.Parent).To(HaveValue(Equal(childFolder.Reference())))

		nsRP := ctx.GetResourcePoolForNamespace(nsInfo.Namespace, "", "")
		Expect(moRP).ToNot(BeNil())
		Expect(moRP.Self).To(Equal(childRP.Reference()))
		Expect(moRP.Owner).To(Equal(ctx.GetFirstClusterFromFirstZone().Reference()))
		Expect(moRP.Parent).To(HaveValue(Equal(nsRP.Reference())))

		Expect(moFolder).ToNot(BeNil())
		Expect(moFolder.Self).To(Equal(childFolder.Reference()))
		Expect(moFolder.Parent).To(HaveValue(Equal(nsInfo.Folder.Reference())))

		host, err := vcVM.HostSystem(ctx)
		Expect(err).ToNot(HaveOccurred())
		hostName, err := host.ObjectName(ctx)
		Expect(err).ToNot(HaveOccurred())
		Expect(props.Host).ToNot(BeNil())
		Expect(props.Host.Self).To(Equal(host.Reference()))
		Expect(props.Host.Name).To(Equal(hostName))
	})

	It("returns nil for a ResourcePool, Folder, and Host that are not returned", func() {
		host, err := vcVM.HostSystem(ctx)
		Expect(err).ToNot(HaveOccurred())

		simCtx := ctx.SimulatorContext()
		simCtx.Map.Remove(simCtx, childRP.Reference())
		simCtx.Map.Remove(simCtx, childFolder.Reference())
		simCtx.Map.Remove(simCtx, host.Reference())

		props, err := vcenter.GetVirtualMachineProperties(
			ctx, ctx.VCClient.Client, vcVM.Reference(), vmProps)
		Expect(err).ToNot(HaveOccurred())
		Expect(props.VM.Config).ToNot(BeNil())
		Expect(props.ResourcePool).To(BeNil())
		Expect(props.Folder).To(BeNil())
		Expect(props.Host).To(BeNil())
	})

	It("returns an error when the VM does not exist", func() {
		_, err := vcenter.GetVirtualMachineProperties(
			ctx,
			ctx.VCClient.Client,
			vimtypes.ManagedObjectReference{
				Type:  string(vimtypes.ManagedObjectTypeVirtualMachine),
				Value: "bogus",
			},
			vmProps)
		Expect(err).To(HaveOccurred())
	})
}
