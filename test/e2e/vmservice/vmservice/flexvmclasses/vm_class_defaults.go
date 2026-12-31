// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package flexvmclasses

import (
	"context"
	"fmt"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
)

// VMClassDefaultsSpec verifies that a new VM gets the defaults of its class
// written into its spec. It uses a server-side dry run, which runs the mutating
// webhook without creating a VM. The class comes from the VI admin API, which
// fixes its values, so a VM that overrides them is covered by unit tests only.
func VMClassDefaultsSpec(ctx context.Context, inputGetter func() SpecInput) {
	var (
		input        SpecInput
		client       ctrlclient.Client
		namespace    string
		className    string
		imageName    string
		storageClass string
		class        *vmopv1.VirtualMachineClass
	)

	ginkgo.BeforeEach(func() {
		input = inputGetter()
		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)
		skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.VMServiceClasslessVMCapabilityName)
		if phase := StagedUpgradePhase(); phase != "" {
			ginkgo.Skip(fmt.Sprintf("%s=%s selects the staged upgrade specs only", UpgradePhaseEnv, phase))
		}

		client = input.ClusterProxy.GetClient()
		namespace = input.WCPNamespaceName
		resources := input.Config.InfraConfig.ManagementClusterConfig.Resources
		storageClass = resources.StorageClassName
		imageName = vmoperator.WaitForVirtualMachineImageName(ctx, &input.Config.Config, client, namespace, vmservice.GetDefaultImageDisplayName(resources))

		className = "flex-defaults-" + capiutil.RandomString(6)
		cpu, memoryMB, memoryReservationPercent := 2, 2048, 50
		Expect(input.WCPClient.CreateVMClass(wcp.VMClassSpec{
			ID: className, CPUCount: &cpu, MemoryMB: &memoryMB, MemoryReservation: &memoryReservationPercent,
		})).To(Succeed(), "failed to create VM class %s", className)
		ginkgo.DeferCleanup(func() { vmservice.VerifyVMClassDeletion(input.WCPClient, className) })
		Expect(vmservice.EnsureNamespaceHasAccess(input.WCPClient, className, namespace)).To(Succeed())

		class = &vmopv1.VirtualMachineClass{}
		Eventually(func(g Gomega) {
			g.Expect(client.Get(ctx, ctrlclient.ObjectKey{Namespace: namespace, Name: className}, class)).To(Succeed())
			g.Expect(class.Spec.CPU).NotTo(BeNil())
			g.Expect(class.Spec.Memory).NotTo(BeNil())
			g.Expect(class.Spec.Resources.Requests.Memory).NotTo(BeNil())
		}, 5*time.Minute, 5*time.Second).Should(Succeed())
	})

	newVM := func() *vmopv1.VirtualMachine {
		return &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "flex-defaults-" + capiutil.RandomString(4),
				Namespace: namespace,
			},
			Spec: vmopv1.VirtualMachineSpec{
				ClassName:    className,
				ImageName:    imageName,
				StorageClass: storageClass,
				PowerState:   vmopv1.VirtualMachinePowerStateOff,
			},
		}
	}

	ginkgo.It("writes the class defaults into a new VM",
		ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
			vm := newVM()
			Expect(client.Create(ctx, vm, ctrlclient.DryRunAll)).To(Succeed())

			Expect(vm.Spec.CPU).To(Equal(class.Spec.CPU.Default))
			Expect(vm.Spec.Memory).NotTo(BeNil())
			Expect(vm.Spec.Memory.Cmp(*class.Spec.Memory.Default)).To(BeZero())
			Expect(vm.Spec.Resources).NotTo(BeNil())
			Expect(vm.Spec.Resources.Requests).NotTo(BeNil())
			Expect(vm.Spec.Resources.Requests.Memory).NotTo(BeNil())
			Expect(vm.Spec.Resources.Requests.Memory.Cmp(*class.Spec.Resources.Requests.Memory.Default)).To(BeZero())
		})
}
