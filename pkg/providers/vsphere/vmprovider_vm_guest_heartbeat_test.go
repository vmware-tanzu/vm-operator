// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/vmware/govmomi/simulator"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func vmGuestHeartbeatTests() {
	var (
		parentCtx   context.Context
		initObjects []client.Object
		testConfig  builder.VCSimTestConfig
		ctx         *builder.TestContextForVCSim
		vmProvider  providers.VirtualMachineProviderInterface

		vm      *vmopv1.VirtualMachine
		vmClass *vmopv1.VirtualMachineClass
	)

	BeforeEach(func() {
		parentCtx = newVMTestParentContext()
		testConfig = newVMTestConfig()

		vmClass, vm = newVMTestObjects("test-vm")
	})

	JustBeforeEach(func() {
		ctx, vmProvider, _ = setupVMTest(
			parentCtx, testConfig, vmClass, vm, initObjects...)
	})

	AfterEach(func() {
		vmTestAfterEach(ctx, vm)

		vmClass = nil
		vm = nil

		ctx = nil
		initObjects = nil
		vmProvider = nil
	})

	JustBeforeEach(func() {
		Expect(createOrUpdateVM(ctx, vmProvider, vm)).To(Succeed())
	})

	It("return guest heartbeat", func() {
		heartbeat, err := vmProvider.GetVirtualMachineGuestHeartbeat(ctx, vm)
		Expect(err).ToNot(HaveOccurred())
		// Just testing for property query: field not set in vcsim.
		Expect(heartbeat).To(BeEmpty())
	})

	When("async signal is enabled and the VM has a heartbeat probe", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(parentCtx, func(config *pkgcfg.Config) {
				config.AsyncSignalEnabled = true
			})
			vm.Spec.ReadinessProbe = &vmopv1.VirtualMachineReadinessProbeSpec{
				GuestHeartbeat: &vmopv1.GuestHeartbeatAction{
					ThresholdStatus: vmopv1.GreenHeartbeatStatus,
				},
			}
		})

		It("marks the VM ready from the heartbeat in vCenter", func() {
			vcVM := ctx.GetVMFromMoID(vm.Status.UniqueID)
			sctx := ctx.SimulatorContext()
			sctx.WithLock(
				vcVM.Reference(),
				func() {
					simVM := sctx.Map.Get(vcVM.Reference()).(*simulator.VirtualMachine)
					simVM.GuestHeartbeatStatus = vimtypes.ManagedEntityStatusGreen
				})

			Expect(createOrUpdateVM(ctx, vmProvider, vm)).To(Succeed())

			c := conditions.Get(vm, vmopv1.ReadyConditionType)
			Expect(c).ToNot(BeNil())
			Expect(c.Status).To(Equal(metav1.ConditionTrue))
		})
	})
}
