// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	capiutil "sigs.k8s.io/cluster-api/util"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/wcpframework"
)

const (
	// directBootImageDisplayName is the name of the blob-type content library
	// item in the consts.VMServiceCLName content library. It surfaces as a
	// ClusterVirtualMachineImage.
	directBootImageDisplayName = "directboot-template"
)

// VMDirectBootSpecInput is the input for the direct boot E2E spec.
type VMDirectBootSpecInput struct {
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	Config           *e2eConfig.E2EConfig
	ArtifactFolder   string
	SkipCleanup      bool
	WCPNamespaceName string
}

// VMDirectBootSpec exercises creating a VM from a blob-type image. It assumes
// that the content library consts.VMServiceCLName contains an item named
// directBootImageDisplayName and is available as a ClusterVirtualMachineImage.
func VMDirectBootSpec(ctx context.Context, inputGetter func() VMDirectBootSpecInput) {
	const specName = "vm-directboot"

	var (
		input         VMDirectBootSpecInput
		propCollector *property.Collector
		cvmiName      string
	)

	BeforeEach(func() {
		input = inputGetter()
		Expect(input.Config).ToNot(BeNil(),
			"Invalid argument. input.Config can't be nil when calling %s spec", specName)
		Expect(input.Config.InfraConfig).ToNot(BeNil(),
			"Invalid argument. input.Config.InfraConfig can't be nil when calling %s spec", specName)
		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)

		Expect(input.ClusterProxy).ToNot(BeNil(),
			"Invalid argument. input.ClusterProxy can't be nil when calling %s spec", specName)
		Expect(input.WCPNamespaceName).ToNot(BeEmpty(),
			"Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", specName)

		skipper.SkipUnlessSupervisorCapabilityEnabled(
			input.Config.SupervisorCapabilities, consts.PodVMV2CapabilityName)

		config := input.Config

		cancelPodWatches := framework.WatchPodLogsAndEventsInNamespaces(
			ctx,
			[]string{config.GetVariable("VMOPNamespace")},
			input.ClusterProxy.GetRESTConfig(),
			filepath.Join(input.ArtifactFolder, specName),
		)
		DeferCleanup(cancelPodWatches)

		vCenterClient := vcenter.NewVimClientFromKubeconfigWithLogout(ctx, input.ClusterProxy.GetKubeconfigPath())
		// config.directBootInfo was added in vSphere 9.1, and vCenter rejects
		// it as an invalid property at the client's default VIM version, so
		// use the service's current version. This only changes this spec's
		// client.
		Expect(vCenterClient.Client.UseServiceVersion()).To(Succeed(),
			"failed to set the vCenter client to the service version")
		propCollector = property.DefaultCollector(vCenterClient)

		By(fmt.Sprintf("Waiting for cluster image %q from content library %q",
			directBootImageDisplayName, consts.VMServiceCLName))
		var err error
		cvmiName, err = vmoperator.WaitForClusterVirtualMachineImageName(
			ctx, &config.Config, input.ClusterProxy.GetClient(), directBootImageDisplayName)
		Expect(err).ToNot(HaveOccurred(),
			"failed to find ClusterVirtualMachineImage %q", directBootImageDisplayName)
	})

	It("creates a VM from a blob image with the direct boot info configured",
		Label("core-functional", "experimental"), func() {
			config := input.Config
			client := input.ClusterProxy.GetClient()
			resources := config.InfraConfig.ManagementClusterConfig.Resources

			By("Creating a powered off VM from the blob image")
			vm := &vmopv1.VirtualMachine{
				Name:      "directboot-" + capiutil.RandomString(5),
				Namespace: input.WCPNamespaceName,
				Spec: vmopv1.VirtualMachineSpec{
					ClassName: resources.VMClassName,
					Image: &vmopv1.VirtualMachineImageRef{
						Kind: "ClusterVirtualMachineImage",
						Name: cvmiName,
					},
					StorageClass: resources.StorageClassName,
					PowerState:   vmopv1.VirtualMachinePowerStateOff,
					Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
						Disabled: true,
					},
				},
			}
			vmoperator.CreateVirtualMachine(ctx, config, input.ClusterProxy, vm, input.SkipCleanup)

			vmoperator.WaitForVirtualMachineConditionCreated(ctx, config, client, vm.Namespace, vm.Name)
			moID := vmoperator.WaitForVirtualMachineMOID(ctx, config, client, vm.Namespace, vm.Name)
			moRef := vimtypes.ManagedObjectReference{Type: "VirtualMachine", Value: moID}

			By("Verifying the VM has the direct boot info in vCenter")
			var vmMO mo.VirtualMachine
			Expect(propCollector.RetrieveOne(ctx, moRef, []string{"config.directBootInfo"}, &vmMO)).To(Succeed(),
				"failed to retrieve the direct boot info of VM %s", moID)
			Expect(vmMO.Config).ToNot(BeNil())
			info := vmMO.Config.DirectBootInfo
			Expect(info).ToNot(BeNil(), "VM %s should have direct boot info", moID)
			Expect(info.LinuxImage).ToNot(BeNil(), "direct boot info should have a Linux image")
			Expect(info.LinuxImage.Path).ToNot(BeEmpty(), "the Linux image should have a path")

			By("Powering on the VM")
			Expect(vmoperator.PatchVirtualMachineWithRetry(ctx, client, vm.Namespace, vm.Name,
				func(vm *vmopv1.VirtualMachine) error {
					vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					return nil
				})).To(Succeed(), "failed to power on VM %s/%s", vm.Namespace, vm.Name)
			vmoperator.WaitForVirtualMachinePowerState(
				ctx, config, client, vm.Namespace, vm.Name, vmopv1.VirtualMachinePowerStateOn)

			By("Verifying the VM remains powered on for 30 seconds")
			Consistently(func(g Gomega) {
				current, err := utils.GetVirtualMachine(ctx, client, vm.Namespace, vm.Name)
				g.Expect(err).ToNot(HaveOccurred(), "failed to get VM %s/%s", vm.Namespace, vm.Name)
				g.Expect(current.Status.PowerState).To(Equal(vmopv1.VirtualMachinePowerStateOn),
					"VM %s/%s should remain powered on", vm.Namespace, vm.Name)

				var vmMO mo.VirtualMachine
				g.Expect(propCollector.RetrieveOne(ctx, moRef, []string{"runtime.powerState"}, &vmMO)).To(Succeed(),
					"failed to retrieve the power state of VM %s", moID)
				g.Expect(vmMO.Runtime.PowerState).To(Equal(vimtypes.VirtualMachinePowerStatePoweredOn),
					"VM %s should remain powered on in vCenter", moID)
			}, 30*time.Second, 2*time.Second).Should(Succeed())
		})
}
