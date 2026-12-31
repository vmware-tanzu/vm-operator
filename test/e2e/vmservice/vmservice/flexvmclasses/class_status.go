// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package flexvmclasses

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	ginkgo "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
)

// ClassStatusSpec verifies the conditions the class controller writes on the
// classes of the test namespace, and the VirtualMachineClassInventory objects
// with what a VM can get in each zone. Classes cannot be written by the E2E user,
// so envtest covers the narrowing cases and the cleanup. It needs the classless VM
// capability, because only then are ConfigTargets created.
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
	ginkgo.It("reports the class conditions from the system inventories", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		for _, c := range listClasses() {
			key := ctrlclient.ObjectKeyFromObject(&c)
			Eventually(func(g Gomega) {
				var class vmopv1.VirtualMachineClass
				g.Expect(client.Get(ctx, key, &class)).To(Succeed())
				g.Expect(class.Status.ObservedGeneration).To(Equal(class.Generation))

				system := storedResults(ctx, g, client, systemNamespace, classID(&class))
				zones := namespaceZones(ctx, g, client, namespace)
				expectClassConditions(g, &class, system, zones)
			}).WithTimeout(timeout).WithPolling(polling).Should(Succeed(), "class %s", key)
		}
	})

	// New behavior: the system namespace has one inventory for each class and
	// zone, with what a VM of the class can get there, never more than the class or
	// the zone's hardware allows.
	ginkgo.It("has an inventory for each system class and zone within the class and the hardware", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		for _, c := range listClasses() {
			key := ctrlclient.ObjectKey{Namespace: systemNamespace, Name: classID(&c)}
			Eventually(func(g Gomega) {
				var class vmopv1.VirtualMachineClass
				g.Expect(client.Get(ctx, key, &class)).To(Succeed())
				results := storedResults(ctx, g, client, key.Namespace, key.Name)
				for zone, inv := range results {
					g.Expect(metav1.IsControlledBy(inv, &class)).To(BeTrue(), "zone %s: the class must own the inventory", zone)
					// A client finds the inventory with the name of the copy.
					g.Expect(inv.Labels).To(HaveKeyWithValue(vmopv1.VirtualMachineClassInventoryClassLabelPrefix+c.Name, ""), "zone %s", zone)
					g.Expect(inv.Labels).To(HaveKeyWithValue(corev1.LabelTopologyZone, zone), "zone %s", zone)
					g.Expect(inv.Status.ClassNames).To(Equal([]string{class.Name}), "zone %s", zone)
					g.Expect(inv.Status.ObservedGeneration).To(Equal(inv.Generation), "zone %s", zone)
					g.Expect(inv.Status.ClassGeneration).To(Equal(class.Generation), "zone %s", zone)
				}
				expectWithinHardware(ctx, g, client, &class, results)
			}).WithTimeout(timeout).WithPolling(polling).Should(Succeed(), "class %s", key)
		}
	})

	// New behavior: a namespace has one inventory for each of its zones, which
	// merges its classes.
	ginkgo.It("has one inventory for each zone that merges the classes of the namespace", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		listClasses()
		Eventually(func(g Gomega) {
			var (
				zones     = namespaceZones(ctx, g, client, namespace)
				merged    vmopv1.VirtualMachineClassInventoryList
				classes   vmopv1.VirtualMachineClassList
				zoneNames []string
				system    = map[string]resultByZone{}
			)
			g.Expect(client.List(ctx, &merged, ctrlclient.InNamespace(namespace))).To(Succeed())
			g.Expect(client.List(ctx, &classes, ctrlclient.InNamespace(namespace))).To(Succeed())
			for i := range classes.Items {
				class := &classes.Items[i]
				system[class.Name] = storedResults(ctx, g, client, systemNamespace, classID(class))
			}

			for i := range merged.Items {
				inv := &merged.Items[i]
				zoneNames = append(zoneNames, inv.Spec.Zone)
				g.Expect(inv.Name).To(Equal(inv.Spec.Zone))
				g.Expect(inv.Spec.Source).To(Equal(vmopv1.VirtualMachineClassInventorySourceInventory))
				g.Expect(inv.Spec.ClassNames).To(BeEmpty())
				g.Expect(inv.Labels).To(HaveKeyWithValue(corev1.LabelTopologyZone, inv.Spec.Zone))
				// A class that does not list the zone is left out.
				names := []string{}
				inZone := map[string]resultByZone{}
				for i := range classes.Items {
					class := &classes.Items[i]
					label := vmopv1.VirtualMachineClassInventoryClassLabelPrefix + class.Name
					if !hasZone(class, inv.Spec.Zone) {
						g.Expect(inv.Labels).NotTo(HaveKey(label))
						continue
					}
					g.Expect(inv.Labels).To(HaveKeyWithValue(label, ""))
					names = append(names, class.Name)
					inZone[class.Name] = system[class.Name]
				}
				g.Expect(inv.Status.ClassNames).To(ConsistOf(names))
				if len(names) > 0 {
					g.Expect(inv.Status.ObservedGeneration).To(Equal(inv.Generation))
				}

				zone, ok := zones[inv.Spec.Zone]
				g.Expect(ok).To(BeTrue(), "zone %s is not in the namespace", inv.Spec.Zone)
				g.Expect(metav1.IsControlledBy(inv, zone)).To(BeTrue(), "zone %s must own its inventory", inv.Spec.Zone)
				expectCoversClasses(g, inv, inZone)
			}
			g.Expect(zoneNames).To(ConsistOf(slices.Collect(maps.Keys(zones))))
		}).WithTimeout(timeout).WithPolling(polling).Should(Succeed(), "namespace %s", namespace)
	})

	// New behavior: a deleted inventory comes back, because the classes depend on
	// it. A user can delete it, but the next reconcile creates it again.
	ginkgo.It("creates a deleted inventory again", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		listClasses()
		var inv vmopv1.VirtualMachineClassInventory
		Eventually(func(g Gomega) {
			var merged vmopv1.VirtualMachineClassInventoryList
			g.Expect(client.List(ctx, &merged, ctrlclient.InNamespace(namespace))).To(Succeed())
			i := slices.IndexFunc(merged.Items, func(i vmopv1.VirtualMachineClassInventory) bool {
				return len(i.Status.ClassNames) > 0
			})
			g.Expect(i).NotTo(Equal(-1), "no inventory has a class")
			inv = merged.Items[i]
		}).WithTimeout(timeout).WithPolling(polling).Should(Succeed())

		if err := client.Delete(ctx, &inv); apierrors.IsForbidden(err) {
			ginkgo.Skip("the E2E user cannot delete inventories")
		} else {
			Expect(err).NotTo(HaveOccurred())
		}
		Eventually(func(g Gomega) {
			var again vmopv1.VirtualMachineClassInventory
			g.Expect(client.Get(ctx, ctrlclient.ObjectKeyFromObject(&inv), &again)).To(Succeed())
			g.Expect(again.UID).NotTo(Equal(inv.UID))
			g.Expect(again.Status.ClassNames).NotTo(BeEmpty())
		}).WithTimeout(timeout).WithPolling(polling).Should(Succeed())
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

// hasZone reports whether the class has the zone: it lists it, or lists no zones.
func hasZone(class *vmopv1.VirtualMachineClass, zone string) bool {
	return class.Spec.Zones == nil || slices.Contains(*class.Spec.Zones, zone)
}

// resultByZone holds the inventories of one system class by zone.
type resultByZone map[string]*vmopv1.VirtualMachineClassInventory

// storedResults returns the inventories of the system class with the name.
func storedResults(
	ctx context.Context,
	g Gomega,
	client ctrlclient.Client,
	namespace, className string) resultByZone {

	var list vmopv1.VirtualMachineClassInventoryList
	g.Expect(client.List(ctx, &list, ctrlclient.InNamespace(namespace))).To(Succeed())
	results := resultByZone{}
	for i := range list.Items {
		inv := &list.Items[i]
		if inv.Spec.Source == vmopv1.VirtualMachineClassInventorySourceHardware &&
			slices.Equal(inv.Spec.ClassNames, []string{className}) {

			g.Expect(results).NotTo(HaveKey(inv.Spec.Zone), "class %s has two inventories for the zone", className)
			results[inv.Spec.Zone] = inv
		}
	}
	return results
}

func namespaceZones(
	ctx context.Context,
	g Gomega,
	client ctrlclient.Client,
	namespace string) map[string]*topologyv1.Zone {

	list, err := wcp.ListZonesByNamespace(ctx, client, namespace)
	g.Expect(err).NotTo(HaveOccurred())
	zones := map[string]*topologyv1.Zone{}
	for i := range list.Items {
		if z := &list.Items[i]; z.DeletionTimestamp.IsZero() {
			zones[z.Name] = z
		}
	}
	return zones
}

func isReady(inv *vmopv1.VirtualMachineClassInventory) bool {
	return inv != nil && apimeta.IsStatusConditionTrue(inv.Status.Conditions, vmopv1.VirtualMachineClassConditionReady)
}

// isUnknown reports whether the zone of the inventory has no hardware data yet.
func isUnknown(inv *vmopv1.VirtualMachineClassInventory) bool {
	if inv == nil {
		return false
	}
	c := apimeta.FindStatusCondition(inv.Status.Conditions, vmopv1.VirtualMachineClassConditionReady)
	return c != nil && c.Status == metav1.ConditionUnknown
}

func isCompatible(inv *vmopv1.VirtualMachineClassInventory) bool {
	return apimeta.IsStatusConditionTrue(inv.Status.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
}

// expectClassConditions asserts that the class conditions combine the
// conditions of the inventories of the system class for the zones that the class
// lists, or else for the given zones of its namespace.
func expectClassConditions(
	g Gomega,
	class *vmopv1.VirtualMachineClass,
	system resultByZone,
	zones map[string]*topologyv1.Zone) {

	names := slices.Collect(maps.Keys(zones))
	if class.Spec.Zones != nil {
		names = *class.Spec.Zones
	}
	var ready, unknown, compatible int
	for _, name := range names {
		inv := system[name]
		if zones[name] != nil && isUnknown(inv) {
			unknown++
		}
		if zones[name] == nil || !isReady(inv) {
			continue
		}
		ready++
		if isCompatible(inv) {
			compatible++
		}
	}

	c := apimeta.FindStatusCondition(class.Status.Conditions, vmopv1.VirtualMachineClassConditionReady)
	g.Expect(c).NotTo(BeNil())
	// A class with no zones is not ready. A zone in which the class is known to be
	// not available wins over one with no hardware data yet.
	want := statusOf(ready > 0 && ready == len(names))
	if unknown > 0 && ready+unknown == len(names) {
		want = metav1.ConditionUnknown
	}
	g.Expect(c.Status).To(Equal(want), "Ready is %s: %s", c.Status, c.Message)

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

// zoneStatus returns the Ready status that the inventories of a zone with the
// clusters must have. It returns an empty status when a ConfigTarget exists and is
// not ready, because it can then have earlier data that is still used.
func zoneStatus(
	ctx context.Context,
	g Gomega,
	client ctrlclient.Client,
	clusters []string) metav1.ConditionStatus {

	if len(clusters) == 0 {
		return metav1.ConditionFalse
	}
	var missing, notReady bool
	for _, moID := range clusters {
		var ct vimv1.ConfigTarget
		if err := client.Get(ctx, ctrlclient.ObjectKey{Name: moID}, &ct); err != nil {
			g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), "ConfigTarget %s: %v", moID, err)
			missing = true
			continue
		}
		c := apimeta.FindStatusCondition(ct.Status.Conditions, vimv1.ReadyConditionType)
		switch {
		case c != nil && c.Reason == vimv1.ConfigTargetClusterNotFoundReason:
			return metav1.ConditionFalse
		case c == nil || c.Status != metav1.ConditionTrue:
			notReady = true
		}
	}
	switch {
	case missing:
		return metav1.ConditionUnknown
	case notReady:
		return ""
	}
	return metav1.ConditionTrue
}

// expectWithinHardware asserts that a system class has an inventory for each of
// its availability zones, which is ready when the hardware of the zone is known, and
// shows no more than the class or the zone allows.
func expectWithinHardware(
	ctx context.Context,
	g Gomega,
	client ctrlclient.Client,
	class *vmopv1.VirtualMachineClass,
	results resultByZone) {

	azs, err := utils.ListAvailabilityZones(ctx, client)
	g.Expect(err).NotTo(HaveOccurred())
	clusters := map[string][]string{}
	for _, az := range azs.Items {
		if !az.DeletionTimestamp.IsZero() || !hasZone(class, az.Name) {
			continue
		}
		clusters[az.Name] = az.Spec.ClusterComputeResourceMoIDs
		if len(clusters[az.Name]) == 0 && az.Spec.ClusterComputeResourceMoId != "" {
			clusters[az.Name] = []string{az.Spec.ClusterComputeResourceMoId}
		}
	}
	g.Expect(slices.Collect(maps.Keys(results))).To(ConsistOf(slices.Collect(maps.Keys(clusters))))

	for zone, inv := range results {
		z := &inv.Status
		ready := apimeta.FindStatusCondition(z.Conditions, vmopv1.VirtualMachineClassConditionReady)
		g.Expect(ready).NotTo(BeNil(), "zone %s", zone)
		if want := zoneStatus(ctx, g, client, clusters[zone]); want != "" {
			g.Expect(ready.Status).To(Equal(want), "zone %s: Ready is %s: %s", zone, ready.Status, ready.Message)
		}
		compatible := apimeta.FindStatusCondition(z.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
		if ready.Status != metav1.ConditionTrue {
			g.Expect(compatible).To(BeNil(), "zone %s is not ready", zone)
			continue
		}
		g.Expect(compatible).NotTo(BeNil(), "zone %s", zone)

		if class.Spec.UnlistedFieldPolicy == vmopv1.UnlistedFieldPolicyDeny {
			expectUnlistedOmitted(g, &class.Spec, inv)
		}

		var (
			maxCPUs  int64
			profiles []string
		)
		for _, moID := range clusters[zone] {
			var ct vimv1.ConfigTarget
			g.Expect(client.Get(ctx, ctrlclient.ObjectKey{Name: moID}, &ct)).To(Succeed())
			if v := int64(ct.Status.MaxCPUsPerVM); v > 0 && (maxCPUs == 0 || v < maxCPUs) {
				maxCPUs = v
			}
			for _, p := range ct.Status.VGPUProfile {
				profiles = append(profiles, p.ProfileName)
			}
		}

		// A field that a VM can set is shown, even when the class does not list it.
		if class.Spec.UnlistedFieldPolicy == vmopv1.UnlistedFieldPolicyAllow {
			if class.Spec.CPU == nil {
				g.Expect(z.CPU).NotTo(BeNil(), "zone %s cpu", zone)
				if maxCPUs > 0 {
					g.Expect(z.CPU.Max).NotTo(BeNil(), "zone %s cpu", zone)
				}
			}
			if class.Spec.Memory == nil {
				g.Expect(z.Memory).NotTo(BeNil(), "zone %s memory", zone)
			}
		}

		if z.CPU != nil && z.CPU.Max != nil {
			if maxCPUs > 0 {
				g.Expect(int64(*z.CPU.Max)).To(BeNumerically("<=", maxCPUs), "zone %s cpu", zone)
			}
			if c := class.Spec.CPU; c != nil && c.Max != nil {
				g.Expect(*z.CPU.Max).To(BeNumerically("<=", *c.Max), "zone %s cpu", zone)
			}
		}

		if h := z.Hardware; h != nil && h.VGPUs != nil && h.VGPUs.Allowed != nil {
			for _, a := range *h.VGPUs.Allowed {
				g.Expect(a.ProfileNames).NotTo(BeEmpty(), "zone %s", zone)
				for _, p := range a.ProfileNames {
					g.Expect(slices.Contains(profiles, p)).To(BeTrue(),
						"zone %s lists vGPU profile %s, which it does not have", zone, p)
				}
			}
		}

		// The hardware does not limit a field that only has a default.
		g.Expect(apiequality.Semantic.DeepEqual(z.BootOptions, class.Spec.BootOptions)).To(BeTrue(),
			"zone %s bootOptions", zone)
		if s := class.Spec.Hardware.InstanceStorage; s != nil {
			g.Expect(z.Hardware).NotTo(BeNil(), "zone %s hardware", zone)
			g.Expect(apiequality.Semantic.DeepEqual(z.Hardware.InstanceStorage, s)).To(BeTrue(),
				"zone %s hardware.instanceStorage", zone)
		}
	}
}

// expectCoversClasses asserts that the merged inventory covers the CPU range of
// every class that is available in its zone, requires no device or interface that
// one of these classes does not have, and combines their conditions.
func expectCoversClasses(
	g Gomega,
	inv *vmopv1.VirtualMachineClassInventory,
	system map[string]resultByZone) {

	var (
		zone                  = inv.Spec.Zone
		available, compatible int
		unknown               bool
		cpu                   = inv.Status.CPU
		c                     = apimeta.FindStatusCondition(inv.Status.Conditions, vmopv1.VirtualMachineClassConditionCompatible)
	)
	for name, results := range system {
		one := results[zone]
		if !isReady(one) {
			unknown = unknown || isUnknown(one)
			continue
		}
		available++
		if isCompatible(one) {
			compatible++
		} else {
			g.Expect(c).NotTo(BeNil(), "zone %s", zone)
			g.Expect(c.Message).To(ContainSubstring(name+": "), "zone %s", zone)
		}
		expectNotRequired(g, inv, one, name)

		oneCPU := one.Status.CPU
		if oneCPU == nil {
			if cpu != nil {
				g.Expect(cpu.Default).To(BeNil(), "zone %s cpu default, class %s does not have the field", zone, name)
			}
			continue
		}
		g.Expect(cpu).NotTo(BeNil(), "zone %s cpu, class %s", zone, name)
		// A bound that is not set in the merge is open, so it covers the class.
		if cpu.Min != nil {
			g.Expect(oneCPU.Min).NotTo(BeNil(), "zone %s cpu min, class %s", zone, name)
			g.Expect(*cpu.Min).To(BeNumerically("<=", *oneCPU.Min), "zone %s cpu min, class %s", zone, name)
		}
		if cpu.Max != nil {
			g.Expect(oneCPU.Max).NotTo(BeNil(), "zone %s cpu max, class %s", zone, name)
			g.Expect(*cpu.Max).To(BeNumerically(">=", *oneCPU.Max), "zone %s cpu max, class %s", zone, name)
		}
		if cpu.Default != nil {
			g.Expect(oneCPU.Default).NotTo(BeNil(), "zone %s cpu default, class %s", zone, name)
			g.Expect(*cpu.Default).To(Equal(*oneCPU.Default), "zone %s cpu default, class %s", zone, name)
		}
	}

	g.Expect(isReady(inv)).To(Equal(available > 0), "zone %s", zone)
	if available == 0 {
		g.Expect(isUnknown(inv)).To(Equal(unknown), "zone %s", zone)
		g.Expect(c).To(BeNil(), "zone %s: no class is available", zone)
		return
	}
	g.Expect(c).NotTo(BeNil(), "zone %s", zone)
	g.Expect(c.Status).To(Equal(statusOf(compatible == available)), "zone %s: Compatible is %s: %s", zone, c.Status, c.Message)
}

// expectNotRequired asserts that the merged inventory has no min count and no
// default for a list that the inventory of one class omits, because a VM of that
// class has no items.
func expectNotRequired(g Gomega, merged, class *vmopv1.VirtualMachineClassInventory, name string) {
	noMin := func(c *vmopv1.CountRange, field string) {
		if c != nil {
			g.Expect(c.Min).To(BeNil(), "zone %s %s count min, class %s does not have the field", merged.Spec.Zone, field, name)
		}
	}

	if h := merged.Status.Hardware; h != nil {
		if h.VGPUs != nil && (class.Status.Hardware == nil || class.Status.Hardware.VGPUs == nil) {
			noMin(h.VGPUs.Count, "hardware.vGPUs")
			g.Expect(h.VGPUs.Default).To(BeEmpty(), "zone %s, class %s", merged.Spec.Zone, name)
		}
		if h.DynamicDirectPathIODevices != nil &&
			(class.Status.Hardware == nil || class.Status.Hardware.DynamicDirectPathIODevices == nil) {

			noMin(h.DynamicDirectPathIODevices.Count, "hardware.dynamicDirectPathIODevices")
			g.Expect(h.DynamicDirectPathIODevices.Default).To(BeEmpty(), "zone %s, class %s", merged.Spec.Zone, name)
		}
	}
	if n := merged.Status.Network; n != nil && n.Interfaces != nil && (class.Status.Network == nil || class.Status.Network.Interfaces == nil) {
		noMin(n.Interfaces.Count, "network.interfaces")
		g.Expect(n.Interfaces.Default).To(BeEmpty(), "zone %s, class %s", merged.Spec.Zone, name)
	}
}

// expectUnlistedOmitted asserts that the inventory of a Deny class has no section
// for a field the class does not list.
func expectUnlistedOmitted(
	g Gomega,
	spec *vmopv1.VirtualMachineClassSpec,
	inv *vmopv1.VirtualMachineClassInventory) {

	zone, z := inv.Spec.Zone, &inv.Status

	omitted := func(listed, shown bool, field string) {
		if !listed {
			g.Expect(shown).To(BeFalse(), "zone %s shows %s, which the class does not list", zone, field)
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
			g.Expect(v.Default).NotTo(BeNil(), "zone %s hardware.version", zone)
			g.Expect(v.Min).To(Equal(v.Default), "zone %s hardware.version", zone)
			g.Expect(v.Max).To(Equal(v.Default), "zone %s hardware.version", zone)
		}
	}
}
