// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package flexvmclasses

import (
	"context"
	"fmt"
	"time"

	ginkgo "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
)

// LegacyClientSpec verifies that a client of an older API, as a VKS cluster
// is, works with converted classes as it did before Flex VM Classes.
func LegacyClientSpec(ctx context.Context, inputGetter func() SpecInput) {
	const specName = "flex-vm-classes-legacy-client"

	var (
		input     SpecInput
		proxy     *common.VMServiceClusterProxy
		client    ctrlclient.Client
		vimClient *vim25.Client
		imageName string
		storage   string
	)

	ginkgo.BeforeEach(func() {
		input = inputGetter()
		Expect(input.Config).NotTo(BeNil(), "Invalid argument. input.Config can't be nil when calling %s spec", specName)
		Expect(input.ClusterProxy).NotTo(BeNil(), "Invalid argument. input.ClusterProxy can't be nil when calling %s spec", specName)
		Expect(input.WCPClient).NotTo(BeNil(), "Invalid argument. input.WCPClient can't be nil when calling %s spec", specName)
		Expect(input.WCPNamespaceName).NotTo(BeEmpty(), "Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", specName)

		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)
		skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.VMServiceClasslessVMCapabilityName)
		if phase := StagedUpgradePhase(); phase != "" {
			ginkgo.Skip(fmt.Sprintf("%s=%s selects the staged upgrade specs only", UpgradePhaseEnv, phase))
		}

		proxy = input.ClusterProxy.(*common.VMServiceClusterProxy)
		client = proxy.GetClient()
		resources := input.Config.InfraConfig.ManagementClusterConfig.Resources
		storage = resources.StorageClassName
		imageName = vmoperator.WaitForVirtualMachineImageName(ctx, &input.Config.Config, client, input.WCPNamespaceName, vmservice.GetDefaultImageDisplayName(resources))
		vimClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, proxy.GetKubeconfigPath())
	})

	newVM := func(name, className string) *vmopv1a5.VirtualMachine {
		return &vmopv1a5.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{Namespace: input.WCPNamespaceName, Name: name},
			Spec: vmopv1a5.VirtualMachineSpec{
				ClassName:    className,
				ImageName:    imageName,
				StorageClass: storage,
				PowerState:   vmopv1a5.VirtualMachinePowerStateOff,
			},
		}
	}

	// Existing behavior: a converted class denies unlisted fields, so the
	// fields an older client could always set must be listed.
	ginkgo.It("lets a v1alpha5 client set network interfaces, minHardwareVersion and boot options on a converted class", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		const (
			hardwareVersion = 19
			bootDelay       = 3 * time.Second
			updatedDelay    = 5 * time.Second
		)
		className := "flex-client-" + capiutil.RandomString(6)
		cpu, mem := 2, 2048
		Expect(input.WCPClient.CreateVMClass(wcp.VMClassSpec{ID: className, CPUCount: &cpu, MemoryMB: &mem})).
			To(Succeed(), "failed to create legacy VM class %s", className)
		ginkgo.DeferCleanup(func() { vmservice.VerifyVMClassDeletion(input.WCPClient, className) })
		Expect(vmservice.EnsureNamespaceHasAccess(input.WCPClient, className, input.WCPNamespaceName)).To(Succeed())

		vm := newVM("flex-client-vm-"+capiutil.RandomString(6), className)
		vm.Spec.Network = &vmopv1a5.VirtualMachineNetworkSpec{
			Interfaces: []vmopv1a5.VirtualMachineNetworkInterfaceSpec{{Name: "eth0"}},
		}
		vm.Spec.MinHardwareVersion = hardwareVersion
		vm.Spec.BootOptions = &vmopv1a5.VirtualMachineBootOptions{BootDelay: &metav1.Duration{Duration: bootDelay}}

		ginkgo.By("creating the VM with the fields set")
		// The namespace's class binding can lag behind the VI admin API.
		Eventually(func() error { return client.Create(ctx, vm.DeepCopy()) }, 5*time.Minute, 5*time.Second).Should(Succeed())
		key := ctrlclient.ObjectKeyFromObject(vm)
		ginkgo.DeferCleanup(func() {
			Expect(ctrlclient.IgnoreNotFound(client.Delete(ctx, vm))).To(Succeed())
		})
		moID := vmoperator.WaitForVirtualMachineMOID(ctx, input.Config, client, input.WCPNamespaceName, vm.Name)

		expectRealized := func(delay time.Duration) {
			ginkgo.GinkgoHelper()
			Eventually(func(g Gomega) {
				var got mo.VirtualMachine
				ref := vimtypes.ManagedObjectReference{Type: "VirtualMachine", Value: moID}
				g.Expect(property.DefaultCollector(vimClient).RetrieveOne(ctx, ref, []string{"config.version", "config.bootOptions"}, &got)).To(Succeed())
				g.Expect(got.Config).ToNot(BeNil())
				g.Expect(got.Config.Version).To(Equal(vimtypes.HardwareVersion(hardwareVersion).String()))
				g.Expect(got.Config.BootOptions).ToNot(BeNil())
				g.Expect(got.Config.BootOptions.BootDelay).To(Equal(delay.Milliseconds()))
			}, 5*time.Minute, 10*time.Second).Should(Succeed())
		}
		expectRealized(bootDelay)

		ginkgo.By("changing the boot delay and powering the VM on")
		Eventually(func(g Gomega) {
			got := &vmopv1a5.VirtualMachine{}
			g.Expect(client.Get(ctx, key, got)).To(Succeed())
			g.Expect(got.Spec.BootOptions).ToNot(BeNil())
			got.Spec.BootOptions.BootDelay = &metav1.Duration{Duration: updatedDelay}
			got.Spec.PowerState = vmopv1a5.VirtualMachinePowerStateOn
			g.Expect(client.Update(ctx, got)).To(Succeed())
		}, time.Minute, 5*time.Second).Should(Succeed())
		Eventually(func(g Gomega) {
			got := &vmopv1a5.VirtualMachine{}
			g.Expect(client.Get(ctx, key, got)).To(Succeed())
			g.Expect(got.Status.PowerState).To(Equal(vmopv1a5.VirtualMachinePowerStateOn))
		}, 10*time.Minute, 10*time.Second).Should(Succeed())
		expectRealized(updatedDelay)
	})

	// Existing behavior: a VM may be created before its class exists, and
	// reports that on its class condition.
	ginkgo.It("admits a v1alpha5 VM of a class that does not exist and reports it on the class condition", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		vm := newVM("flex-noclass-vm-"+capiutil.RandomString(6), "flex-missing-"+capiutil.RandomString(6))
		Expect(client.Create(ctx, vm)).To(Succeed())
		ginkgo.DeferCleanup(func() {
			Expect(ctrlclient.IgnoreNotFound(client.Delete(ctx, vm))).To(Succeed())
		})

		vmoperator.WaitOnVirtualMachineCondition(ctx, input.Config, client, input.WCPNamespaceName, vm.Name,
			metav1.Condition{Type: vmopv1a5.VirtualMachineConditionClassReady, Status: metav1.ConditionFalse})
	})
}
