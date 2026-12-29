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
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
)

// ClassStatusSpec verifies the conditions the class controller writes on the
// classes of the test namespace, and the VirtualMachineClassInventory objects
// with what a VM can get in each zone. It only reads: classes cannot be written
// by the E2E user, so envtest covers the narrowing cases and the cleanup. It
// needs the classless VM capability, because only then are ConfigTargets
// created.
func ClassStatusSpec(ctx context.Context, inputGetter func() SpecInput) {
	const (
		timeout = 5 * time.Minute
		polling = 10 * time.Second
	)

	var (
		client          ctrlclient.Client
		namespace       string
		systemNamespace string
	)

	// listClasses returns the classes of the test namespace, and skips the spec
	// when there are none.
	listClasses := func() []vmopv1.VirtualMachineClass {
		ginkgo.GinkgoHelper()
		var classes vmopv1.VirtualMachineClassList
		Expect(client.List(ctx, &classes, ctrlclient.InNamespace(namespace))).To(Succeed())
		if len(classes.Items) == 0 {
			ginkgo.Skip(fmt.Sprintf("namespace %s has no VM classes", namespace))
		}
		return classes.Items
	}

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
		systemNamespace = input.Config.GetVariable("VMOPNamespace")
	})

	// New behavior: a class reports whether it is available in the zones of its
	// namespace, and whether a VM gets there what the class asks for.
	ginkgo.It("reports the class conditions from the system inventory", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		for _, c := range listClasses() {
			key := ctrlclient.ObjectKeyFromObject(&c)
			Eventually(func(g Gomega) {
				var class vmopv1.VirtualMachineClass
				g.Expect(client.Get(ctx, key, &class)).To(Succeed())
				g.Expect(class.Status.ObservedGeneration).To(Equal(class.Generation))

				system := getInventory(ctx, g, client, systemNamespace, classID(&class))
				zoneNames := namespaceZoneNames(ctx, g, client, namespace)
				expectClassConditions(g, &class, system, zoneNames)
			}).WithTimeout(timeout).WithPolling(polling).Should(Succeed(), "class %s", key)
		}
	})

	// New behavior: the system namespace has one inventory for each class, with
	// what a VM of the class can get in every zone, never more than the class or
	// the zone's hardware allows.
	ginkgo.It("has an inventory for each system class within the class and the hardware", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		for _, c := range listClasses() {
			key := ctrlclient.ObjectKey{Namespace: systemNamespace, Name: classID(&c)}
			Eventually(func(g Gomega) {
				var class vmopv1.VirtualMachineClass
				g.Expect(client.Get(ctx, key, &class)).To(Succeed())
				inv := getInventory(ctx, g, client, key.Namespace, key.Name)
				g.Expect(inv.Status.ClassNames).To(Equal([]string{class.Name}))
				g.Expect(metav1.IsControlledBy(inv, &class)).To(BeTrue(), "the class must own its inventory")
				g.Expect(inv.Status.ObservedGeneration).To(Equal(inv.Generation))
				expectSystemZones(ctx, g, client, &class, inv)
			}).WithTimeout(timeout).WithPolling(polling).Should(Succeed(), "class %s", key)
		}
	})

	// New behavior: a namespace has one inventory that merges its classes, for
	// its own zones.
	ginkgo.It("has one inventory that merges the classes of the namespace", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		listClasses()
		Eventually(func(g Gomega) {
			var inventories vmopv1.VirtualMachineClassInventoryList
			g.Expect(client.List(ctx, &inventories, ctrlclient.InNamespace(namespace))).To(Succeed())
			g.Expect(inventories.Items).To(HaveLen(1))
			inv := &inventories.Items[0]
			g.Expect(inv.Name).To(Equal(namespace))
			g.Expect(inv.Status.ObservedGeneration).To(Equal(inv.Generation))

			var classes vmopv1.VirtualMachineClassList
			g.Expect(client.List(ctx, &classes, ctrlclient.InNamespace(namespace))).To(Succeed())
			var (
				names  []string
				owners []types.UID
				uids   []types.UID
				system []*vmopv1.VirtualMachineClassInventory
			)
			for i := range classes.Items {
				class := &classes.Items[i]
				names = append(names, class.Name)
				uids = append(uids, class.UID)
				system = append(system, getInventory(ctx, g, client, systemNamespace, classID(class)))
			}
			for _, ref := range inv.OwnerReferences {
				owners = append(owners, ref.UID)
			}
			g.Expect(inv.Status.ClassNames).To(ConsistOf(names))
			g.Expect(owners).To(ConsistOf(uids), "every class must own the inventory")
			expectMergedZones(g, inv, system, namespaceZoneNames(ctx, g, client, namespace))
		}).WithTimeout(timeout).WithPolling(polling).Should(Succeed(), "namespace %s", namespace)
	})

	// Existing behavior: the classes still read through v1alpha5, which has
	// no class status.
	ginkgo.It("still serves the classes through v1alpha5", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		var classes vmopv1a5.VirtualMachineClassList
		Expect(client.List(ctx, &classes, ctrlclient.InNamespace(namespace))).To(Succeed())
	})
}

// classID returns the name of the system class that a class was copied from.
func classID(class *vmopv1.VirtualMachineClass) string {
	if class.Spec.ExternalID != "" {
		return class.Spec.ExternalID
	}
	return class.Name
}

func getInventory(
	ctx context.Context,
	g Gomega,
	client ctrlclient.Client,
	namespace, name string) *vmopv1.VirtualMachineClassInventory {

	inv := &vmopv1.VirtualMachineClassInventory{}
	g.Expect(client.Get(ctx, ctrlclient.ObjectKey{Namespace: namespace, Name: name}, inv)).To(Succeed())
	return inv
}

func namespaceZoneNames(
	ctx context.Context,
	g Gomega,
	client ctrlclient.Client,
	namespace string) []string {

	zones, err := wcp.ListZonesByNamespace(ctx, client, namespace)
	g.Expect(err).NotTo(HaveOccurred())
	var names []string
	for _, z := range zones.Items {
		if z.DeletionTimestamp.IsZero() {
			names = append(names, z.Name)
		}
	}
	return names
}

func zoneByName(
	inv *vmopv1.VirtualMachineClassInventory,
	name string) *vmopv1.VirtualMachineClassZoneStatus {

	for i := range inv.Status.Zones {
		if inv.Status.Zones[i].Name == name {
			return &inv.Status.Zones[i]
		}
	}
	return nil
}

func zoneReady(z *vmopv1.VirtualMachineClassZoneStatus) bool {
	return z != nil && apimeta.IsStatusConditionTrue(z.Conditions, vmopv1.VirtualMachineClassConditionReady)
}

// expectClassConditions asserts that the class conditions combine the
// conditions of the named zones in the system inventory of the class.
func expectClassConditions(
	g Gomega,
	class *vmopv1.VirtualMachineClass,
	system *vmopv1.VirtualMachineClassInventory,
	zoneNames []string) {

	var ready, compatible int
	for _, name := range zoneNames {
		z := zoneByName(system, name)
		if !zoneReady(z) {
			continue
		}
		ready++
		if apimeta.IsStatusConditionTrue(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible) {
			compatible++
		}
	}

	c := apimeta.FindStatusCondition(class.Status.Conditions, vmopv1.VirtualMachineClassConditionReady)
	g.Expect(c).NotTo(BeNil())
	// A class with no zones is not ready.
	g.Expect(c.Status).To(Equal(statusOf(ready > 0 && ready == len(zoneNames))), "Ready is %s: %s", c.Status, c.Message)

	c = apimeta.FindStatusCondition(class.Status.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
	if ready == 0 {
		g.Expect(c).To(BeNil(), "no zone is ready")
		return
	}
	g.Expect(c).NotTo(BeNil())
	g.Expect(c.Status).To(Equal(statusOf(compatible == ready)), "Compatible is %s: %s", c.Status, c.Message)
}

// statusOf returns the condition status for v.
func statusOf(v bool) metav1.ConditionStatus {
	if v {
		return metav1.ConditionTrue
	}
	return metav1.ConditionFalse
}

// expectSystemZones asserts that the inventory of a system class has every
// availability zone, and shows no more than the class or the zone allows.
func expectSystemZones(
	ctx context.Context,
	g Gomega,
	client ctrlclient.Client,
	class *vmopv1.VirtualMachineClass,
	inv *vmopv1.VirtualMachineClassInventory) {

	azs, err := utils.ListAvailabilityZones(ctx, client)
	g.Expect(err).NotTo(HaveOccurred())
	clusters := map[string][]string{}
	var azNames []string
	for _, az := range azs.Items {
		if !az.DeletionTimestamp.IsZero() {
			continue
		}
		azNames = append(azNames, az.Name)
		clusters[az.Name] = az.Spec.ClusterComputeResourceMoIDs
		if len(clusters[az.Name]) == 0 && az.Spec.ClusterComputeResourceMoId != "" {
			clusters[az.Name] = []string{az.Spec.ClusterComputeResourceMoId}
		}
	}
	var names []string
	for _, z := range inv.Status.Zones {
		names = append(names, z.Name)
	}
	g.Expect(names).To(ConsistOf(azNames))

	for _, z := range inv.Status.Zones {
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
		for _, moID := range clusters[z.Name] {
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

		if h := z.Hardware; h != nil && h.VGPUs != nil && h.VGPUs.Allowed != nil {
			for _, a := range *h.VGPUs.Allowed {
				g.Expect(a.ProfileNames).NotTo(BeEmpty(), "zone %s", z.Name)
				for _, p := range a.ProfileNames {
					g.Expect(slices.Contains(profiles, p)).To(BeTrue(),
						"zone %s lists vGPU profile %s, which it does not have", z.Name, p)
				}
			}
		}

		// The hardware does not limit a field that only has a default.
		g.Expect(apiequality.Semantic.DeepEqual(z.BootOptions, class.Spec.BootOptions)).To(BeTrue(),
			"zone %s bootOptions", z.Name)
		if s := class.Spec.Hardware.InstanceStorage; s != nil {
			g.Expect(z.Hardware).NotTo(BeNil(), "zone %s hardware", z.Name)
			g.Expect(apiequality.Semantic.DeepEqual(z.Hardware.InstanceStorage, s)).To(BeTrue(),
				"zone %s hardware.instanceStorage", z.Name)
		}
	}
}

// expectMergedZones asserts that the inventory of a namespace has only the zones
// of the namespace, and that each one covers the CPU range of every class that
// is available there, and requires no device or interface that one of these
// classes does not have.
func expectMergedZones(
	g Gomega,
	inv *vmopv1.VirtualMachineClassInventory,
	system []*vmopv1.VirtualMachineClassInventory,
	zoneNames []string) {

	var names []string
	for _, z := range inv.Status.Zones {
		names = append(names, z.Name)
	}
	g.Expect(names).To(ConsistOf(zoneNames))

	for i := range inv.Status.Zones {
		z := &inv.Status.Zones[i]
		g.Expect(apimeta.FindStatusCondition(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)).To(BeNil(),
			"zone %s: Compatible is reported for a single class only", z.Name)

		var available int
		for _, s := range system {
			sz := zoneByName(s, z.Name)
			if !zoneReady(sz) {
				continue
			}
			available++
			expectNotRequired(g, z, sz, s.Name)
			if sz.CPU == nil {
				continue
			}
			g.Expect(z.CPU).NotTo(BeNil(), "zone %s cpu, class %s", z.Name, s.Name)
			// A bound that is not set in the merge is open, so it covers the class.
			if z.CPU.Min != nil {
				g.Expect(sz.CPU.Min).NotTo(BeNil(), "zone %s cpu min, class %s", z.Name, s.Name)
				g.Expect(z.CPU.Min.Cmp(*sz.CPU.Min)).To(BeNumerically("<=", 0), "zone %s cpu min, class %s", z.Name, s.Name)
			}
			if z.CPU.Max != nil {
				g.Expect(sz.CPU.Max).NotTo(BeNil(), "zone %s cpu max, class %s", z.Name, s.Name)
				g.Expect(z.CPU.Max.Cmp(*sz.CPU.Max)).To(BeNumerically(">=", 0), "zone %s cpu max, class %s", z.Name, s.Name)
			}
			if z.CPU.Default != nil {
				g.Expect(sz.CPU.Default).NotTo(BeNil(), "zone %s cpu default, class %s", z.Name, s.Name)
				g.Expect(z.CPU.Default.Cmp(*sz.CPU.Default)).To(BeZero(), "zone %s cpu default, class %s", z.Name, s.Name)
			}
		}
		g.Expect(zoneReady(z)).To(Equal(available > 0), "zone %s", z.Name)
	}
}

// expectNotRequired asserts that the merged zone has no min count for a list that
// the zone of one class omits, because a VM of that class can have no items.
func expectNotRequired(g Gomega, merged, class *vmopv1.VirtualMachineClassZoneStatus, name string) {
	noMin := func(c *vmopv1.CountRange, field string) {
		if c != nil {
			g.Expect(c.Min).To(BeNil(), "zone %s %s count min, class %s does not have the field", merged.Name, field, name)
		}
	}

	if h := merged.Hardware; h != nil {
		if h.VGPUs != nil && (class.Hardware == nil || class.Hardware.VGPUs == nil) {
			noMin(h.VGPUs.Count, "hardware.vGPUs")
		}
		if h.DynamicDirectPathIODevices != nil &&
			(class.Hardware == nil || class.Hardware.DynamicDirectPathIODevices == nil) {

			noMin(h.DynamicDirectPathIODevices.Count, "hardware.dynamicDirectPathIODevices")
		}
	}
	if n := merged.Network; n != nil && n.Interfaces != nil && (class.Network == nil || class.Network.Interfaces == nil) {
		noMin(n.Interfaces.Count, "network.interfaces")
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
		// The version is shown even when the class does not list it. A VM of a
		// Deny class then always gets the same version.
		if v := h.Version; spec.Hardware.Version == nil && v != nil {
			g.Expect(v.Default).NotTo(BeNil(), "zone %s hardware.version", z.Name)
			g.Expect(v.Min).To(Equal(v.Default), "zone %s hardware.version", z.Name)
			g.Expect(v.Max).To(Equal(v.Default), "zone %s hardware.version", z.Name)
		}
	}
}
