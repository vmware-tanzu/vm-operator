// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25/mo"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	capiutil "sigs.k8s.io/cluster-api/util"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/config/env"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
)

// VMFastDeployDirSpec checks that a VM directory that already exists does not
// block fast deploy.
func VMFastDeployDirSpec(ctx context.Context, inputGetter func() VMSpecInput) {
	It("creates an unregistered VM again in a new directory", Label("extended-functional"), func() {
		input := inputGetter()
		cfg := input.Config
		skipper.SkipUnlessInfraIs(cfg.InfraConfig.InfraName, consts.WCP)
		client := input.ClusterProxy.GetClient()
		if !utils.IsFssEnabled(ctx, client, cfg.GetVariable("VMOPNamespace"), cfg.GetVariable("VMOPDeploymentName"),
			cfg.GetVariable("VMOPManagerCommand"), env.FSSFastDeploy.String()) {
			Skip("Fast Deploy is disabled")
		}

		vc := vcenter.NewVimClientFromKubeconfigWithLogout(ctx, input.ClusterProxy.GetKubeconfigPath())
		finder := find.NewFinder(vc)
		dc, err := finder.DefaultDatacenter(ctx)
		Expect(err).NotTo(HaveOccurred(), "failed to get the datacenter")
		finder.SetDatacenter(dc)

		resources := cfg.InfraConfig.ManagementClusterConfig.Resources
		vm := &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "vm-fastdeploy-dir-" + capiutil.RandomString(4),
				Namespace: input.WCPNamespaceName,
			},
			Spec: vmopv1.VirtualMachineSpec{
				ClassName: resources.VMClassName,
				ImageName: vmoperator.WaitForVirtualMachineImageName(ctx, &cfg.Config, client,
					input.WCPNamespaceName, vmservice.GetDefaultImageDisplayName(resources)),
				StorageClass: resources.StorageClassName,
				PowerState:   vmopv1.VirtualMachinePowerStateOff,
				Bootstrap:    &vmopv1.VirtualMachineBootstrapSpec{Disabled: true},
			},
		}

		var (
			oldDS  *object.Datastore
			oldVMX object.DatastorePath
		)
		if !input.SkipCleanup {
			// Registered before the VM's own cleanup, so that it runs after it.
			DeferCleanup(func(ctx context.Context) {
				if oldDS != nil {
					Expect(oldDS.NewFileManager(dc, false).DeleteFile(ctx, path.Dir(oldVMX.Path))).To(Succeed(),
						"failed to delete the old directory of %s", oldVMX.Path)
				}
			})
		}

		vmoperator.CreateVirtualMachine(ctx, cfg, input.ClusterProxy, vm, input.SkipCleanup)
		By("Waiting for the image cache to be ready, which only happens when fast deploy is used")
		vmoperator.WaitForVirtualMachineImageCacheReady(ctx, cfg, client, vm.Namespace, vm.Name)
		oldRef := vmoperator.WaitForVirtualMachineMoRef(ctx, cfg, client, vm.Namespace, vm.Name)

		By("Unregistering the VM in vCenter, which keeps the VM's directory")
		oldVM := object.NewVirtualMachine(vc, oldRef)
		oldVMX = getVMXPath(ctx, oldVM)
		oldDS, err = finder.Datastore(ctx, oldVMX.Datastore)
		Expect(err).NotTo(HaveOccurred(), "failed to find datastore %s", oldVMX.Datastore)
		// UnregisterVM can fail with TaskInProgress, because VM Operator reconfigures
		// a new VM right after the create.
		Eventually(oldVM.Unregister, cfg.GetIntervals("default", "wait-virtual-machine-creation")...).
			WithContext(ctx).Should(Succeed(), "failed to unregister VM %s", oldRef.Value)

		By("Powering on the VM, which makes VM Operator create it again")
		vmoperator.UpdateVirtualMachinePowerState(ctx, cfg, client, vm.Namespace, vm.Name, vmopv1.VirtualMachinePowerStateOn)
		newRef := oldRef
		Eventually(func(g Gomega) {
			current, err := utils.GetVirtualMachine(ctx, client, vm.Namespace, vm.Name)
			g.Expect(err).NotTo(HaveOccurred())
			newRef.Value = current.Status.UniqueID
			g.Expect(newRef.Value).NotTo(Equal(oldRef.Value))
		}, cfg.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed(),
			"timed out waiting for VM %s to be created again", vm.Name)

		By("Checking the new VM's directory and the old VM's files")
		newVMX := getVMXPath(ctx, object.NewVirtualMachine(vc, newRef))
		Expect(path.Dir(newVMX.Path)).NotTo(Equal(path.Dir(oldVMX.Path)), "the VM should be in a new directory")
		_, err = oldDS.Stat(ctx, oldVMX.Path)
		Expect(err).NotTo(HaveOccurred(), "the old VM's files should be kept")
	})
}

// getVMXPath returns the datastore path of a vSphere VM's .vmx file.
func getVMXPath(ctx context.Context, vm *object.VirtualMachine) object.DatastorePath {
	GinkgoHelper()
	var moVM mo.VirtualMachine
	Expect(vm.Properties(ctx, vm.Reference(), []string{"config.files"}, &moVM)).To(Succeed(),
		"failed to get the files of VM %s", vm.Reference().Value)
	var p object.DatastorePath
	Expect(p.FromString(moVM.Config.Files.VmPathName)).To(BeTrue(), "invalid path %q", moVM.Config.Files.VmPathName)
	return p
}
