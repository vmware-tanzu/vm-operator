// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package flexvmclasses

import (
	"context"
	"fmt"
	"slices"
	"time"

	ginkgo "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
)

// ClassStatusSpec verifies the per-zone status the class controller writes
// for the classes of the test namespace. It only reads: classes cannot be
// written by the E2E user, so envtest covers the narrowing cases. It needs
// the classless VM capability, because only then are ConfigTargets created.
func ClassStatusSpec(ctx context.Context, inputGetter func() SpecInput) {
	var (
		client    ctrlclient.Client
		namespace string
	)

	ginkgo.BeforeEach(func() {
		if phase := StagedUpgradePhase(); phase != "" {
			ginkgo.Skip(fmt.Sprintf("%s=%s selects the staged upgrade specs only", UpgradePhaseEnv, phase))
		}
		input := inputGetter()
		Expect(input.Config).NotTo(BeNil())
		Expect(input.ClusterProxy).NotTo(BeNil())
		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)
		skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.VMServiceClasslessVMCapabilityName)
		client = input.ClusterProxy.(*common.VMServiceClusterProxy).GetClient()
		namespace = input.WCPNamespaceName
	})

	// New behavior: each class reports, for each zone of the namespace, what a
	// VM of the class can get there, never more than the class or the zone's
	// hardware allows.
	ginkgo.It("reports resolved limits per zone within the class and the zone's hardware", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		var classes vmopv1.VirtualMachineClassList
		Expect(client.List(ctx, &classes, ctrlclient.InNamespace(namespace))).To(Succeed())
		if len(classes.Items) == 0 {
			ginkgo.Skip(fmt.Sprintf("namespace %s has no VM classes", namespace))
		}

		zones, err := wcp.ListZonesByNamespace(ctx, client, namespace)
		Expect(err).NotTo(HaveOccurred())
		var zoneNames []string
		for _, z := range zones.Items {
			if z.DeletionTimestamp.IsZero() {
				zoneNames = append(zoneNames, z.Name)
			}
		}

		for i := range classes.Items {
			key := ctrlclient.ObjectKeyFromObject(&classes.Items[i])
			Eventually(func(g Gomega) {
				var class vmopv1.VirtualMachineClass
				g.Expect(client.Get(ctx, key, &class)).To(Succeed())
				expectClassStatus(ctx, g, client, &class, zoneNames)
			}).WithTimeout(5*time.Minute).WithPolling(10*time.Second).Should(Succeed(), "class %s", key)
		}
	})

	// Existing behavior: the classes still read through v1alpha5, which has
	// no zone status.
	ginkgo.It("still serves the classes through v1alpha5", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		var classes vmopv1a5.VirtualMachineClassList
		Expect(client.List(ctx, &classes, ctrlclient.InNamespace(namespace))).To(Succeed())
	})
}

func expectClassStatus(
	ctx context.Context,
	g Gomega,
	client ctrlclient.Client,
	class *vmopv1.VirtualMachineClass,
	zoneNames []string) {

	g.Expect(class.Status.ObservedGeneration).To(Equal(class.Generation))
	g.Expect(apimeta.FindStatusCondition(class.Status.Conditions,
		vmopv1.VirtualMachineClassConditionCompatible)).To(BeNil(),
		"Compatible is reported per zone only")
	g.Expect(apimeta.FindStatusCondition(class.Status.Conditions,
		vmopv1.VirtualMachineClassConditionReady)).NotTo(BeNil())

	var names []string
	for _, z := range class.Status.Zones {
		names = append(names, z.Name)
	}
	g.Expect(names).To(ConsistOf(zoneNames))

	var zones = map[string][]string{}
	list, err := wcp.ListZonesByNamespace(ctx, client, class.Namespace)
	g.Expect(err).NotTo(HaveOccurred())
	for _, z := range list.Items {
		zones[z.Name] = z.Spec.ManagedVMs.ClusterMoIDs
	}

	for _, z := range class.Status.Zones {
		ready := apimeta.FindStatusCondition(z.Conditions, vmopv1.VirtualMachineClassConditionReady)
		g.Expect(ready).NotTo(BeNil(), "zone %s", z.Name)
		compatible := apimeta.FindStatusCondition(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		if ready.Status != metav1.ConditionTrue {
			g.Expect(compatible).To(BeNil(), "zone %s is not ready", z.Name)
			continue
		}
		g.Expect(compatible).NotTo(BeNil(), "zone %s", z.Name)

		if class.Spec.UnlistedFieldPolicy == vmopv1.UnlistedFieldPolicyDeny {
			expectUnlistedOmitted(g, &class.Spec, &z)
		}

		var (
			maxCPUs  int64
			profiles []string
		)
		for _, moID := range zones[z.Name] {
			var ct vimv1.ConfigTarget
			g.Expect(client.Get(ctx, ctrlclient.ObjectKey{Name: moID}, &ct)).To(Succeed())
			if v := int64(ct.Status.MaxCPUsPerVM); v > 0 && (maxCPUs == 0 || v < maxCPUs) {
				maxCPUs = v
			}
			for _, p := range ct.Status.VGPUProfile {
				profiles = append(profiles, p.ProfileName)
			}
		}

		if z.CPU != nil && z.CPU.Max != nil {
			if maxCPUs > 0 {
				g.Expect(z.CPU.Max.Value()).To(BeNumerically("<=", maxCPUs), "zone %s cpu", z.Name)
			}
			if c := class.Spec.CPU; c != nil && c.Max != nil {
				g.Expect(z.CPU.Max.Cmp(*c.Max)).To(BeNumerically("<=", 0), "zone %s cpu", z.Name)
			}
		}

		if h := z.Hardware; h != nil && h.VGPUs != nil {
			g.Expect(h.VGPUs.Denied).To(BeEmpty(), "zone %s", z.Name)
			if h.VGPUs.Allowed != nil {
				for _, a := range *h.VGPUs.Allowed {
					g.Expect(a.ProfileName).NotTo(BeNil(), "zone %s", z.Name)
					g.Expect(slices.Contains(profiles, *a.ProfileName)).To(BeTrue(),
						"zone %s lists vGPU profile %s, which it does not have", z.Name, *a.ProfileName)
				}
			}
		}

		if z.Advanced != nil {
			g.Expect(z.Advanced.ExtraConfig).To(BeNil(), "zone %s", z.Name)
		}
	}
}

// expectUnlistedOmitted asserts that a zone of a Deny class has no section
// for a field the class does not list.
func expectUnlistedOmitted(
	g Gomega,
	spec *vmopv1.VirtualMachineClassSpec,
	z *vmopv1.VirtualMachineClassZoneStatus) {

	omitted := func(listed, shown bool, field string) {
		if !listed {
			g.Expect(shown).To(BeFalse(), "zone %s shows %s, which the class does not list", z.Name, field)
		}
	}

	omitted(spec.CPU != nil, z.CPU != nil, "cpu")
	omitted(spec.Memory != nil, z.Memory != nil, "memory")
	omitted(spec.CPUAdvanced != nil, z.CPUAdvanced != nil, "cpuAdvanced")
	omitted(spec.MemoryAdvanced != nil, z.MemoryAdvanced != nil, "memoryAdvanced")
	omitted(spec.ReservedProfileName != nil, z.ReservedProfileName != nil, "reservedProfileName")
	omitted(spec.Network.Interfaces != nil, z.Network != nil, "network")
	omitted(spec.Advanced != nil, z.Advanced != nil, "advanced")

	r := &spec.Resources
	omitted(r.Requests.CPUFrequency != nil || r.Requests.Memory != nil ||
		r.Limits.CPUFrequency != nil || r.Limits.Memory != nil,
		z.Resources != nil, "resources")

	if h := z.Hardware; h != nil {
		omitted(spec.Hardware.VGPUs != nil, h.VGPUs != nil, "hardware.vGPUs")
		omitted(spec.Hardware.DynamicDirectPathIODevices != nil,
			h.DynamicDirectPathIODevices != nil, "hardware.dynamicDirectPathIODevices")
		omitted(spec.Hardware.Version != nil, h.Version != nil, "hardware.version")
	}
}
