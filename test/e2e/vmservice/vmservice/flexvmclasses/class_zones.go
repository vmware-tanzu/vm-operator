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

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
)

// ClassZonesSpec verifies the class zone availability and governance schema.
// Classes cannot be written by the E2E user, so this reads the installed
// schema and a legacy class created through the VI admin API; envtest covers
// admission, storage and conversion of the unset, empty and list states.
func ClassZonesSpec(ctx context.Context, inputGetter func() SpecInput) {
	const specName = "flex-vm-classes-class-zones"

	var (
		input  SpecInput
		client ctrlclient.Client
	)

	ginkgo.BeforeEach(func() {
		input = inputGetter()
		Expect(input.Config).NotTo(BeNil(), "Invalid argument. input.Config can't be nil when calling %s spec", specName)
		Expect(input.ClusterProxy).NotTo(BeNil(), "Invalid argument. input.ClusterProxy can't be nil when calling %s spec", specName)
		Expect(input.WCPClient).NotTo(BeNil(), "Invalid argument. input.WCPClient can't be nil when calling %s spec", specName)
		Expect(input.WCPNamespaceName).NotTo(BeEmpty(), "Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", specName)

		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)
		skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.VMServiceClasslessVMCapabilityName)
		if phase := stagedUpgradePhase(); phase != "" {
			ginkgo.Skip(fmt.Sprintf("%s=%s selects the staged upgrade specs only", upgradePhaseEnv, phase))
		}

		client = input.ClusterProxy.(*common.VMServiceClusterProxy).GetClient()
	})

	// New behavior: the installed class CRDs carry the zone and governance
	// fields and the subset rule.
	ginkgo.It("publishes the v1alpha6 class zone and governance schema", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		names := []string{"virtualmachineclasses"}
		// The class instance CRD is installed only with immutable classes.
		if input.Config.SupervisorCapabilities[consts.VMServiceImmutableClassesCapabilityName] {
			names = append(names, "virtualmachineclassinstances")
		}
		for _, name := range names {
			version := classCRDVersion(ctx, client, name+".vmoperator.vmware.com", "v1alpha6")
			spec := []string{"schema", "openAPIV3Schema", "properties", "spec"}
			props := append(append([]string{}, spec...), "properties")

			for _, field := range []string{"zones", "governs"} {
				_, found, err := unstructured.NestedMap(version, append(append([]string{}, props...), field)...)
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeTrue(), "%s has no spec.%s", name, field)
			}

			zonesKind, found, err := unstructured.NestedString(version, append(append([]string{}, props...), "zones", "x-kubernetes-list-type")...)
			Expect(err).NotTo(HaveOccurred())
			Expect(found).To(BeTrue(), "%s has no spec.zones x-kubernetes-list-type", name)
			Expect(zonesKind).To(Equal("set"), "%s spec.zones", name)

			governsZonesKind, found, err := unstructured.NestedString(version, append(append([]string{}, props...), "governs", "properties", "zones", "x-kubernetes-list-type")...)
			Expect(err).NotTo(HaveOccurred())
			Expect(found).To(BeTrue(), "%s has no spec.governs.zones x-kubernetes-list-type", name)
			Expect(governsZonesKind).To(Equal("set"), "%s spec.governs.zones", name)

			governs := append(append([]string{}, props...), "governs", "properties")
			enforcement, _, err := unstructured.NestedStringSlice(version, append(append([]string{}, governs...), "enforcement", "enum")...)
			Expect(err).NotTo(HaveOccurred())
			Expect(enforcement).To(ConsistOf(string(vmopv1.VirtualMachineClassEnforcementDeny)), name)
			existing, _, err := unstructured.NestedStringSlice(version, append(append([]string{}, governs...), "existingVMs", "enum")...)
			Expect(err).NotTo(HaveOccurred())
			Expect(existing).To(ConsistOf(
				string(vmopv1.VirtualMachineClassExistingVMsAllowOnViolation),
				string(vmopv1.VirtualMachineClassExistingVMsDenyPowerOn)), name)

			rules, _, err := unstructured.NestedSlice(version, append(append([]string{}, spec...), "x-kubernetes-validations")...)
			Expect(err).NotTo(HaveOccurred())
			Expect(rules).To(ContainElement(HaveKeyWithValue("message", "governs.zones must be a subset of zones")), name)
		}
	})

	// Existing behavior: a class created through the VI admin API has no zone
	// restriction and governs nothing.
	ginkgo.It("reads a legacy VI admin class through v1alpha6 without zones or governance", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		className := "flex-zones-" + capiutil.RandomString(6)
		cpu, mem := 2, 2048
		Expect(input.WCPClient.CreateVMClass(wcp.VMClassSpec{
			ID: className, CPUCount: &cpu, MemoryMB: &mem,
		})).To(Succeed(), "failed to create legacy VM class %s", className)
		ginkgo.DeferCleanup(func() { vmservice.VerifyVMClassDeletion(input.WCPClient, className) })
		Expect(vmservice.EnsureNamespaceHasAccess(input.WCPClient, className, input.WCPNamespaceName)).To(Succeed())

		a6 := &vmopv1.VirtualMachineClass{}
		Eventually(func(g Gomega) {
			g.Expect(client.Get(ctx, ctrlclient.ObjectKey{Namespace: input.WCPNamespaceName, Name: className}, a6)).To(Succeed())
		}, 5*time.Minute, 5*time.Second).Should(Succeed())
		Expect(a6.Spec.Zones).To(BeNil())
		Expect(a6.Spec.Governs).To(BeNil())
	})
}
