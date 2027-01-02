// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere_test

import (
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/watcher"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("VirtualMachine", Label(testlabels.VCSim), func() {
	Describe("ChangeBlockTracking", vmCBTTests)
	Describe("CNS", vmCNSTests)
	Describe("Cleanup", vmCleanupTests)
	Describe("ConfigSpec", vmConfigSpecTests)
	Describe("ConnectionState", vmConnectionStateTests)
	Describe("Create", Label(testlabels.Create), vmCreateTests)
	Describe("ExtraConfig", vmExtraConfigTests)
	Describe("Crypto", Label(testlabels.Crypto), vmCryptoTests)
	Describe("Delete", Label(testlabels.Delete), vmDeleteTests)
	Describe("Disks", vmDisksTests)
	Describe("Group", Label(testlabels.Group), vmGroupTests)
	Describe("GuestHeartbeat", vmGuestHeartbeatTests)
	Describe("GuestID", vmGuestIDTests)
	Describe("HardwareVersion", vmHardwareVersionTests)
	Describe("HostLocalStorage", vmHostLocalStorageTests)
	Describe("ISO", vmISOTests)
	Describe("InstanceStorage", vmInstanceStorageTests)
	Describe("Metadata", vmMetadataTests)
	Describe("Misc", vmMiscTests)
	Describe("Network", vmNetworkTests)
	Describe("NPE", vmNPETests)
	Describe("PCI", vmPCITests)
	Describe("Policy", vmPolicyTests)
	Describe("Power", vmPowerStateTests)
	Describe("RecentTasks", vmRecentTasksTests)
	Describe("Resize", vmResizeTests)
	Describe("SetResourcePolicy", vmSetResourcePolicyTests)
	Describe("Snapshot", Label(testlabels.Snapshot), vmSnapshotTests)
	Describe("Storage", vmStorageTests)
	Describe("UnmanagedVolumes", vmUnmanagedVolumesTests)
	Describe("Upgrade", vmUpgradeTests)
	Describe("VKS", Label(testlabels.VKS), vmVKSTests)
	Describe("WebConsole", vmWebConsoleTests)
	Describe("Zone", vmZoneTests)
	Describe("Location", vmLocationTests)
})

var _ = Describe("GetVMUpdateProperties", Label(testlabels.VCSim), func() {
	var (
		ctx   *builder.TestContextForVCSim
		vcVM  *object.VirtualMachine
		vmCtx pkgctx.VirtualMachineContext
	)

	BeforeEach(func() {
		ctx = suite.NewTestContextForVCSim(builder.VCSimTestConfig{})

		var err error
		vcVM, err = ctx.Finder.VirtualMachine(ctx, "DC0_C0_RP0_VM0")
		Expect(err).ToNot(HaveOccurred())

		vmCtx = pkgctx.VirtualMachineContext{
			Context: ctx,
			Logger:  suite.GetLogger(),
			VM:      builder.DummyVirtualMachine(),
		}
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
	})

	It("populates the VM, ResourcePool, Folder, and Host", func() {
		Expect(vsphere.GetVMUpdateProperties(&vmCtx, vcVM)).To(Succeed())

		Expect(vmCtx.MoVM.Self).To(Equal(vcVM.Reference()))
		Expect(vmCtx.MoVM.Config).ToNot(BeNil())
		Expect(vmCtx.MoResourcePool).ToNot(BeNil())
		Expect(vmCtx.MoFolder).ToNot(BeNil())
		Expect(vmCtx.MoHost).ToNot(BeNil())
	})

	DescribeTable("requests computePolicies only when the affinity status gate is on",
		func(gateOn bool) {
			vmCtx.Context = pkgcfg.UpdateContext(
				vmCtx.Context,
				func(config *pkgcfg.Config) {
					config.Features.TaggingAPI = gateOn
					config.Features.VMHardAffinityDuringExecution = gateOn
				})

			var requested []string
			ctx.SimulatorContext().Map.Handler = func(
				_ *simulator.Context,
				m *simulator.Method) (mo.Reference, vimtypes.BaseMethodFault) {

				if req, ok := m.Body.(*vimtypes.RetrievePropertiesEx); ok {
					for _, spec := range req.SpecSet {
						for _, ps := range spec.PropSet {
							if ps.Type == string(vimtypes.ManagedObjectTypeVirtualMachine) {
								requested = append(requested, ps.PathSet...)
							}
						}
					}
				}
				return nil, nil
			}
			defer func() { ctx.SimulatorContext().Map.Handler = nil }()

			// The result is not asserted, since vcsim may not support
			// computePolicies; only what is requested matters here.
			_ = vsphere.GetVMUpdateProperties(&vmCtx, vcVM)

			Expect(requested).To(ContainElements("config", "runtime", "summary"))
			if gateOn {
				Expect(requested).To(ContainElement(watcher.ComputePoliciesPropertyPath))
			} else {
				Expect(requested).ToNot(ContainElement(watcher.ComputePoliciesPropertyPath))
			}
		},
		Entry("gate on", true),
		Entry("gate off", false),
	)
})

// getVMHomeDisk gets the VM's "home" disk, i.e. disk-0.vmdk in the VM's own
// directory on the datastore.
//
// The directory is read from the VM's VMX path rather than built from the VM's
// name, because the two deploy paths name it differently: the content library
// deploy names the directory after the VM, whereas Fast Deploy names it after
// the VM's UID. See vmCreatePathNameFromDatastoreRecommendation in
// pkg/providers/vsphere/vmprovider_vm.go.
func getVMHomeDisk(
	o mo.VirtualMachine) (*vimtypes.VirtualDisk, *vimtypes.VirtualDiskFlatVer2BackingInfo) {

	ExpectWithOffset(1, o.Config).ToNot(BeNil())
	ExpectWithOffset(1, o.Config.Files).ToNot(BeNil())
	ExpectWithOffset(1, o.Config.Files.VmPathName).ToNot(BeEmpty())

	devList := object.VirtualDeviceList(o.Config.Hardware.Device)
	l := devList.SelectByBackingInfo(&vimtypes.VirtualDiskFlatVer2BackingInfo{
		VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
			FileName: path.Join(
				path.Dir(o.Config.Files.VmPathName), "disk-0.vmdk"),
		},
	})
	ExpectWithOffset(1, l).To(HaveLen(1))

	disk := l[0].(*vimtypes.VirtualDisk)
	backing := disk.Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo)

	return disk, backing
}

//nolint:unparam
func getDVPG(
	ctx *builder.TestContextForVCSim,
	path string) (object.NetworkReference, *object.DistributedVirtualPortgroup) {

	network, err := ctx.Finder.Network(ctx, path)
	ExpectWithOffset(1, err).ToNot(HaveOccurred())
	dvpg, ok := network.(*object.DistributedVirtualPortgroup)
	ExpectWithOffset(1, ok).To(BeTrue())

	return network, dvpg
}
