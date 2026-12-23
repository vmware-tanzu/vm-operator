// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmlifecycle_test

import (
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vmlifecycle"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("deployFromContentLibrary", func() {

	var (
		ctx   *builder.TestContextForVCSim
		vmCtx pkgctx.VirtualMachineContext
	)

	BeforeEach(func() {
		ctx = suite.NewTestContextForVCSim(builder.VCSimTestConfig{
			WithContentLibrary: true,
		})

		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.Features.FastDeploy = false
		})

		vm := builder.DummyVirtualMachine()
		vm.Name = "iso-host-test"
		vm.Namespace = pkgcfg.FromContext(ctx).PodNamespace

		vmCtx = pkgctx.VirtualMachineContext{
			Context: ctx,
			Logger:  suite.GetLogger().WithValues("vmName", vm.Name),
			VM:      vm,
		}
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
	})

	// Without Fast Deploy, an ISO VM is created with CreateVM. For host-local
	// storage, placement chooses the only host that can reach the VM's
	// volumes, so the VM must be created on that host.
	When("deploying an ISO without Fast Deploy and placement chose a host", func() {
		It("creates the VM on that host", func() {
			cluster := ctx.GetFirstClusterFromFirstZone()
			hosts, err := cluster.Hosts(ctx)
			Expect(err).ToNot(HaveOccurred())
			Expect(len(hosts)).To(BeNumerically(">", 1))

			host := hosts[len(hosts)-1]

			pool, err := cluster.ResourcePool(ctx)
			Expect(err).ToNot(HaveOccurred())
			folder, err := ctx.Finder.DefaultFolder(ctx)
			Expect(err).ToNot(HaveOccurred())

			// vcsim puts a VM created without a host on a random host of the
			// cluster, so create several to rule out landing on the chosen
			// host by chance.
			for i := range 8 {
				vmCtx.VM.Name = fmt.Sprintf("iso-host-test-%d", i)

				moRef, err := vmlifecycle.CreateVirtualMachine(
					vmCtx,
					ctx.Client,
					ctx.RestClient,
					ctx.VCClient.Client,
					ctx.Finder,
					&vmlifecycle.CreateArgs{
						UseContentLibrary: true,
						ProviderItemID:    ctx.ContentLibraryIsoItemID,
						ConfigSpec: vimtypes.VirtualMachineConfigSpec{
							Name: vmCtx.VM.Name,
							Files: &vimtypes.VirtualMachineFileInfo{
								VmPathName: "[" + ctx.Datastore.Name() + "]",
							},
						},
						FolderMoID:       folder.Reference().Value,
						ResourcePoolMoID: pool.Reference().Value,
						HostMoID:         host.Reference().Value,
					})
				Expect(err).ToNot(HaveOccurred())
				Expect(moRef).ToNot(BeNil())

				var moVM mo.VirtualMachine
				Expect(object.NewVirtualMachine(ctx.VCClient.Client, *moRef).Properties(
					ctx, *moRef, []string{"runtime.host"}, &moVM)).To(Succeed())
				Expect(moVM.Runtime.Host).ToNot(BeNil())
				Expect(moVM.Runtime.Host.Value).To(Equal(host.Reference().Value))
			}
		})
	})
})
