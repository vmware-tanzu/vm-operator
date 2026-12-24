// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package flexvmclasses

import (
	"context"
	"fmt"

	ginkgo "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
)

// parentClassBlockedMsg is why the parent class specs are skipped. Remove the
// skip, and the helper assumption below, as each blocker lands.
const parentClassBlockedMsg = "blocked: T606 (writing a class with parentClassRefs through the v2 vAPI), " +
	"T200 (the policy evaluator behind child-versus-parent validation) and " +
	"T403 (the VM check against the class's evaluated policy); see T603"

// ClassParentSpec verifies parent class references (T603, vmop-4340): a child
// class can only narrow its parent, a parent that another class refers to
// cannot be deleted, and a VM is checked against its class within the parent
// even when only the child is copied into the namespace. Each new behavior is
// paired with a check that a class without a parent behaves as before.
//
// The specs are skipped until the class write path and the validation they
// exercise exist. The helpers below assume the E2E user can write classes in
// the system namespace through the Supervisor client; replace them with the
// v2 vAPI helper (T606) when it lands.
func ClassParentSpec(ctx context.Context, inputGetter func() SpecInput) {
	const specName = "flex-vm-classes-class-parent"

	var (
		input     SpecInput
		client    ctrlclient.Client
		namespace string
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
		ginkgo.Skip(parentClassBlockedMsg)

		client = input.ClusterProxy.(*common.VMServiceClusterProxy).GetClient()
		namespace = input.WCPNamespaceName
	})

	// newClass returns a class in the system namespace whose cpu is bounded by
	// max, with parent as its parent when it is not empty.
	newClass := func(prefix, parent string, maxCPU int) *vmopv1.VirtualMachineClass {
		class := &vmopv1.VirtualMachineClass{
			ObjectMeta: metav1.ObjectMeta{
				Name:      fmt.Sprintf("%s-%s", prefix, capiutil.RandomString(6)),
				Namespace: consts.VMOperatorSystemNamespace,
			},
			Spec: vmopv1.VirtualMachineClassSpec{
				CPU: &vmopv1.ResourceQuantityRange{
					Min:     new(resource.MustParse("1")),
					Max:     new(resource.MustParse(fmt.Sprint(maxCPU))),
					Default: new(resource.MustParse("1")),
				},
				Memory: &vmopv1.ResourceQuantityRange{
					Default: new(resource.MustParse("1Gi")),
				},
			},
		}
		if parent != "" {
			class.Spec.ParentClassRefs = []vmopv1.VirtualMachineClassParentReference{{Name: parent}}
		}
		return class
	}

	// createClass writes the class and removes it when the spec ends. Cleanups
	// run last-in first-out, so a child registered after its parent is deleted
	// first, which the parent's delete check requires.
	createClass := func(class *vmopv1.VirtualMachineClass) {
		ginkgo.GinkgoHelper()
		Expect(client.Create(ctx, class)).To(Succeed(), "failed to create class %s", class.Name)
		ginkgo.DeferCleanup(func() {
			Expect(ctrlclient.IgnoreNotFound(client.Delete(ctx, class))).To(Succeed())
		})
	}

	// New behavior: a child that exceeds its parent is rejected, and the error
	// names only the child's own field.
	ginkgo.It("rejects a child class outside its parent",
		ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
			parent := newClass("flex-parent", "", 8)
			createClass(parent)

			child := newClass("flex-child", parent.Name, 16)
			err := client.Create(ctx, child)
			Expect(err).To(HaveOccurred(), "a child with cpu.max 16 under a parent with cpu.max 8 must be rejected")
			Expect(err.Error()).To(ContainSubstring("spec.cpu"))
			Expect(err.Error()).NotTo(ContainSubstring("8"), "the error must not reveal the parent's values")

			// Existing behavior: a child within its parent, and a class with
			// no parent, are admitted.
			createClass(newClass("flex-child", parent.Name, 4))
			createClass(newClass("flex-top", "", 16))
		})

	// New behavior: a referenced parent cannot be deleted.
	ginkgo.It("does not delete a class that another class lists as its parent",
		ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
			parent := newClass("flex-parent", "", 8)
			createClass(parent)
			child := newClass("flex-child", parent.Name, 4)
			createClass(child)

			err := client.Delete(ctx, parent)
			Expect(err).To(HaveOccurred(), "deleting a referenced parent must be rejected")
			Expect(err.Error()).To(ContainSubstring(child.Name), "the error must name the referring class")
			Expect(client.Get(ctx, ctrlclient.ObjectKeyFromObject(parent), &vmopv1.VirtualMachineClass{})).To(Succeed())

			ginkgo.By("deleting the child first, then the parent")
			Expect(client.Delete(ctx, child)).To(Succeed())
			Eventually(func() error {
				return client.Delete(ctx, parent)
			}).Should(Succeed(), "the parent must be deletable once nothing refers to it")

			// Existing behavior: a class with no parent is deletable as
			// before.
			top := newClass("flex-top", "", 8)
			createClass(top)
			Expect(client.Delete(ctx, top)).To(Succeed())
		})

	// New behavior: with only the child copied into the namespace, a VM is
	// checked against the child within its parent. The parent is resolved in
	// the system namespace, so it need not be copied.
	ginkgo.It("checks a VM against a copied child class within its parent",
		ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
			parent := newClass("flex-parent", "", 4)
			createClass(parent)
			child := newClass("flex-child", parent.Name, 4)
			createClass(child)

			// Copy only the child. The class name a VM uses is the child's
			// name, which a copy keeps.
			Expect(vmservice.EnsureNamespaceHasAccess(input.WCPClient, child.Spec.ExternalID, namespace)).To(Succeed())
			Expect(client.Get(ctx, ctrlclient.ObjectKey{Namespace: namespace, Name: child.Name},
				&vmopv1.VirtualMachineClass{})).To(Succeed(), "the child must be copied into the namespace")
			Expect(client.Get(ctx, ctrlclient.ObjectKey{Namespace: namespace, Name: parent.Name},
				&vmopv1.VirtualMachineClass{})).NotTo(Succeed(), "the parent must not be copied")

			resources := input.Config.InfraConfig.ManagementClusterConfig.Resources
			imageName := vmoperator.WaitForVirtualMachineImageName(
				ctx, &input.Config.Config, client, namespace,
				vmservice.GetDefaultImageDisplayName(resources))

			newVM := func(cpu string) *vmopv1.VirtualMachine {
				return &vmopv1.VirtualMachine{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "flex-parent-vm-" + capiutil.RandomString(4),
						Namespace: namespace,
					},
					Spec: vmopv1.VirtualMachineSpec{
						ClassName:    child.Name,
						ImageName:    imageName,
						StorageClass: resources.StorageClassName,
						PowerState:   vmopv1.VirtualMachinePowerStateOff,
						CPU:          new(resource.MustParse(cpu)),
					},
				}
			}

			// The webhook declares sideEffects None, so a dry run exercises it
			// without creating a VM.
			Expect(client.Create(ctx, newVM("2"), ctrlclient.DryRunAll)).To(Succeed(),
				"a VM within the child and its parent must be admitted")
			err := client.Create(ctx, newVM("8"), ctrlclient.DryRunAll)
			Expect(err).To(HaveOccurred(), "a VM beyond the child's cpu.max must be rejected")
			Expect(err.Error()).To(ContainSubstring("cpu"))
		})
}
