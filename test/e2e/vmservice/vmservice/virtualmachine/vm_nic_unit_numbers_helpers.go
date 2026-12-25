// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	"k8s.io/apimachinery/pkg/types"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
)

const (
	// nicUnitNumberFirst and nicUnitNumberLast bound the PCI units that
	// Ethernet cards occupy on a virtual machine.
	nicUnitNumberFirst int32 = 7
	nicUnitNumberLast  int32 = 16

	// nicUnitNumberNudgeAnnotation is patched to trigger a reconcile.
	nicUnitNumberNudgeAnnotation = "e2e.vmoperator.vmware.com/nic-unit-numbers-nudge"
)

// nicHardware is the identity of an Ethernet card as observed in vCenter.
type nicHardware struct {
	Key           int32
	MAC           string
	Unit          int32
	AddressType   string
	ExternalID    string
	Portgroup     string
	OpaqueNetwork string
}

// nicUnitNumbersEnv bundles what the NIC unit number helpers need.
type nicUnitNumbersEnv struct {
	input         VMNICUnitNumbersSpecInput
	client        ctrlclient.Client
	propCollector *property.Collector
	vmiName       string
}

// createPoweredOffVM creates a powered off VM with numNICs interfaces, none of
// which carry a unit number, and returns its key and vSphere MoRef.
func (e *nicUnitNumbersEnv) createPoweredOffVM(
	ctx context.Context,
	prefix string,
	numNICs int) (types.NamespacedName, vimtypes.ManagedObjectReference) {

	GinkgoHelper()

	return e.createPoweredOffVMWithUnits(ctx, prefix, make([]*int32, numNICs))
}

// createPoweredOffVMWithUnits creates a powered off VM with one VMXNet3
// interface per entry in units. A non-nil entry is set as that interface's
// explicit unit number, and a nil entry leaves it unset for the backfill.
func (e *nicUnitNumbersEnv) createPoweredOffVMWithUnits(
	ctx context.Context,
	prefix string,
	units []*int32) (types.NamespacedName, vimtypes.ManagedObjectReference) {

	GinkgoHelper()

	ifaces := make([]vmopv1.VirtualMachineNetworkInterfaceSpec, len(units))
	for i := range units {
		ifaces[i] = vmopv1.VirtualMachineNetworkInterfaceSpec{
			Name:       fmt.Sprintf("eth%d", i),
			Type:       vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
			UnitNumber: units[i],
		}
	}
	return e.createPoweredOffVMWithInterfaces(ctx, prefix, ifaces)
}

// createPoweredOffVMWithInterfaces creates a powered off VM with the given
// interfaces. The network of each interface is left unset so that the
// default network is applied at admission.
func (e *nicUnitNumbersEnv) createPoweredOffVMWithInterfaces(
	ctx context.Context,
	prefix string,
	ifaces []vmopv1.VirtualMachineNetworkInterfaceSpec) (types.NamespacedName, vimtypes.ManagedObjectReference) {

	GinkgoHelper()

	numNICs := len(ifaces)

	config := e.input.Config
	resources := config.InfraConfig.ManagementClusterConfig.Resources
	vmName := prefix + capiutil.RandomString(5)
	vm := &vmopv1.VirtualMachine{
		Name:      vmName,
		Namespace: e.input.WCPNamespaceName,
		Spec: vmopv1.VirtualMachineSpec{
			ClassName:    resources.VMClassName,
			ImageName:    e.vmiName,
			StorageClass: resources.StorageClassName,
			PowerState:   vmopv1.VirtualMachinePowerStateOff,
			// LinuxPrep applies the addresses from the network interface CRs
			// (the interfaces do not request DHCP), so a VM that reaches an
			// IP also shows the network customization still works.
			Bootstrap: &vmopv1.VirtualMachineBootstrapSpec{
				LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
			},
			Network: &vmopv1.VirtualMachineNetworkSpec{
				Interfaces: slices.Clone(ifaces),
			},
		},
	}

	vmoperator.CreateVirtualMachine(ctx, config, e.input.ClusterProxy, vm, false)

	// Create populates vm with the admitted object, so this checks admission
	// directly without racing a reconcile.
	By("Verifying admission preserves NIC types and leaves unit numbers unchanged")
	Expect(vm.Spec.Network).ToNot(BeNil())
	Expect(vm.Spec.Network.Interfaces).To(HaveLen(numNICs))
	for i, iface := range vm.Spec.Network.Interfaces {
		Expect(iface.Type).To(Equal(ifaces[i].Type),
			"type of %s was pruned or changed on create", iface.Name)
		if ifaces[i].UnitNumber == nil {
			Expect(iface.UnitNumber).To(BeNil(), "admission assigned a unit number to %s", iface.Name)
		} else {
			Expect(iface.UnitNumber).To(HaveValue(Equal(*ifaces[i].UnitNumber)), "unit number for %s", iface.Name)
		}
	}

	vmoperator.WaitForVirtualMachineConditionCreated(ctx, config, e.client, vm.Namespace, vm.Name)

	key := ctrlclient.ObjectKeyFromObject(vm)
	return key, vmoperator.WaitForVirtualMachineMoRef(ctx, config, e.client, vm.Namespace, vm.Name)
}

// waitForBackfill waits until each of the numNICs interfaces has a unit number
// and returns the VM.
func (e *nicUnitNumbersEnv) waitForBackfill(
	ctx context.Context,
	key types.NamespacedName,
	numNICs int) *vmopv1.VirtualMachine {

	GinkgoHelper()

	By("Waiting for the schema upgrade to backfill the unit numbers")
	var vm *vmopv1.VirtualMachine
	Eventually(func(g Gomega) {
		vm = e.getVM(ctx, g, key)

		// The webhooks gate on the upgrade annotation, so wait for it too.
		g.Expect(vm.Annotations).To(HaveKey(pkgconst.UpgradedToFeatureVersionAnnotationKey),
			"VM %s has not been upgraded yet", key)

		g.Expect(vm.Spec.Network).ToNot(BeNil())
		g.Expect(vm.Spec.Network.Interfaces).To(HaveLen(numNICs))
		for _, iface := range vm.Spec.Network.Interfaces {
			g.Expect(iface.UnitNumber).ToNot(BeNil(),
				"interface %s has no unit number yet", iface.Name)
		}
	}, e.input.Config.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed(),
		"Timed out waiting for unit numbers to be backfilled on VM %s", key)

	return vm
}

// hardwareNICs returns the Ethernet cards of the VM as seen by vCenter, sorted
// by unit number.
func (e *nicUnitNumbersEnv) hardwareNICs(
	ctx context.Context,
	g Gomega,
	moRef vimtypes.ManagedObjectReference) []nicHardware {

	GinkgoHelper()

	cards, err := getEthCards(ctx, e.propCollector, moRef)
	g.Expect(err).ToNot(HaveOccurred(), "read NICs of VM %s", moRef.Value)

	nics := make([]nicHardware, 0, len(cards))
	for _, device := range cards {
		card := device.GetVirtualEthernetCard()
		g.Expect(card.UnitNumber).ToNot(BeNil(), "Ethernet card %d has no unit number", card.Key)
		g.Expect(card.MacAddress).ToNot(BeEmpty(), "Ethernet card %d has no MAC", card.Key)

		nic := nicHardware{
			Key:         card.Key,
			MAC:         strings.ToLower(card.MacAddress),
			Unit:        *card.UnitNumber,
			AddressType: card.AddressType,
			ExternalID:  card.ExternalId,
		}

		// A power cycle can change the allocated port within the same network.
		switch b := card.Backing.(type) {
		case *vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo:
			nic.Portgroup = b.Port.PortgroupKey
		case *vimtypes.VirtualEthernetCardOpaqueNetworkBackingInfo:
			nic.OpaqueNetwork = b.OpaqueNetworkId
		}
		nics = append(nics, nic)
	}

	slices.SortFunc(nics, func(a, b nicHardware) int { return int(a.Unit - b.Unit) })
	return nics
}

// expectStable asserts that the Ethernet cards still equal baseline and the
// spec unit numbers still equal units for the whole stability window.
//
// The MAC is part of the baseline because a NIC that is removed and re-added
// at the same unit number can get the same key back, but not the same
// generated MAC. That only holds when the MAC is generated, as with VDS
// networking. Providers that pin the MAC through the network interface CR
// (NSX-T, VPC) re-add the same MAC, so there the baseline cannot tell a
// replaced NIC from an untouched one and this check is a weak guard against
// churn.
func (e *nicUnitNumbersEnv) expectStable(
	ctx context.Context,
	key types.NamespacedName,
	moRef vimtypes.ManagedObjectReference,
	baseline []nicHardware,
	units []int32,
	absentFromStatus ...string) {

	GinkgoHelper()

	e.nudgeReconcile(ctx, key)

	// status.network is only written by a reconcile that gets past the
	// schema upgrade, which can lag the spec backfill by a few seconds, so
	// wait for it before the stability window instead of asserting it on the
	// first poll.
	Eventually(func(g Gomega) {
		g.Expect(e.getVM(ctx, g, key).Status.Network).ToNot(BeNil(),
			"status.network of VM %s is not populated yet", key)
	}, e.input.Config.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed())

	Consistently(func(g Gomega) {
		g.Expect(e.hardwareNICs(ctx, g, moRef)).To(Equal(baseline),
			"Ethernet cards of VM %s changed identity", key)

		current := e.getVM(ctx, g, key)
		g.Expect(current.Status.Network).ToNot(BeNil())
		for _, name := range absentFromStatus {
			g.Expect(statusNICInterface(current, name)).To(BeNil(), "unexpected status for %s", name)
		}
		g.Expect(sortedUnitNumbers(specUnitNumbersByName(g, current))).To(Equal(units),
			"spec unit numbers of VM %s changed", key)
	}, e.input.Config.GetIntervals("default", "consistent-vm-nic-unit-numbers")...).Should(Succeed())
}

// nudgeReconcile touches a throwaway annotation so that the VM is reconciled
// now instead of sitting idle.
//
// The VM status has no observedGeneration, so there is no positive signal that
// a reconcile has seen a spec change. Callers that assert "nothing changed"
// after a spec change must therefore either wait for a visible effect of the
// change first, or accept that the stability window that follows is the only
// evidence, and that it can only catch a regression that acts within it.
func (e *nicUnitNumbersEnv) nudgeReconcile(ctx context.Context, key types.NamespacedName) {
	GinkgoHelper()

	// A merge patch merges annotations key by key, so this cannot drop an
	// annotation a controller added concurrently. The retry helper covers
	// conflicts from the controller's status writes.
	Expect(vmoperator.PatchVirtualMachineWithRetry(ctx, e.client, key.Namespace, key.Name,
		func(vm *vmopv1.VirtualMachine) error {
			if vm.Annotations == nil {
				vm.Annotations = map[string]string{}
			}
			vm.Annotations[nicUnitNumberNudgeAnnotation] = time.Now().Format(time.RFC3339Nano)
			return nil
		})).To(Succeed(), "failed to nudge reconcile of VM %s", key)
}

func (e *nicUnitNumbersEnv) getVM(ctx context.Context, g Gomega, key types.NamespacedName) *vmopv1.VirtualMachine {
	GinkgoHelper()

	vm, err := utils.GetVirtualMachine(ctx, e.client, key.Namespace, key.Name)
	g.Expect(err).ToNot(HaveOccurred(), "get VM %s", key)
	return vm
}

// patchNetwork returns the admission response so callers can check webhook defaults.
func (e *nicUnitNumbersEnv) patchNetwork(
	ctx context.Context,
	key types.NamespacedName,
	mutate func(network *vmopv1.VirtualMachineNetworkSpec)) *vmopv1.VirtualMachine {

	GinkgoHelper()

	var admitted *vmopv1.VirtualMachine
	Expect(vmoperator.PatchVirtualMachineWithRetry(ctx, e.client, key.Namespace, key.Name,
		func(vm *vmopv1.VirtualMachine) error {
			// Patch populates this same object with the admission response.
			admitted = vm
			mutate(vm.Spec.Network)
			return nil
		}, ctrlclient.MergeFromWithOptimisticLock{})).To(Succeed(),
		"failed to change the interfaces of VM %s", key)

	return admitted
}

// appendUnnumberedNIC reuses the first interface's network but leaves identity to admission.
func appendUnnumberedNIC(network *vmopv1.VirtualMachineNetworkSpec) {
	if slices.ContainsFunc(network.Interfaces, func(iface vmopv1.VirtualMachineNetworkInterfaceSpec) bool {
		return iface.Name == "ethadded"
	}) {
		return
	}
	network.Interfaces = append(network.Interfaces, vmopv1.VirtualMachineNetworkInterfaceSpec{
		Name:    "ethadded",
		Type:    vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
		Network: network.Interfaces[0].Network,
	})
}

// waitForNICs waits until check passes on the cards of the VM and returns the
// cards that passed.
func (e *nicUnitNumbersEnv) waitForNICs(
	ctx context.Context,
	moRef vimtypes.ManagedObjectReference,
	check func(g Gomega, nics []nicHardware)) []nicHardware {

	GinkgoHelper()

	var nics []nicHardware
	Eventually(func(g Gomega) {
		nics = e.hardwareNICs(ctx, g, moRef)
		check(g, nics)
	}, e.input.Config.GetIntervals("default", "wait-virtual-machine-resize")...).Should(Succeed())

	return nics
}

// waitForNICsAtUnits waits until the cards of the VM sit at exactly units and returns them.
func (e *nicUnitNumbersEnv) waitForNICsAtUnits(
	ctx context.Context,
	moRef vimtypes.ManagedObjectReference,
	units []int32) []nicHardware {

	GinkgoHelper()

	return e.waitForNICs(ctx, moRef, func(g Gomega, nics []nicHardware) {
		g.Expect(hardwareUnitNumbers(nics)).To(Equal(units))
	})
}

// logicalSwitchID resolves the actual VPC backing, including a DVPG on a stretched Supervisor.
func (e *nicUnitNumbersEnv) logicalSwitchID(ctx context.Context, g Gomega, nic nicHardware) string {
	GinkgoHelper()

	if nic.OpaqueNetwork != "" {
		return nic.OpaqueNetwork
	}

	g.Expect(nic.Portgroup).ToNot(BeEmpty(), "missing network backing at unit %d", nic.Unit)
	ref := vimtypes.ManagedObjectReference{Type: "DistributedVirtualPortgroup", Value: nic.Portgroup}
	var pg mo.DistributedVirtualPortgroup
	g.Expect(e.propCollector.RetrieveOne(ctx, ref, []string{"config.logicalSwitchUuid"}, &pg)).To(Succeed(),
		"read logical switch for portgroup %s", nic.Portgroup)
	return pg.Config.LogicalSwitchUuid
}

// nicAt returns the card at unit, failing if there is none.
func nicAt(g Gomega, nics []nicHardware, unit int32) nicHardware {
	GinkgoHelper()

	i := slices.IndexFunc(nics, func(n nicHardware) bool { return n.Unit == unit })
	g.Expect(i).To(BeNumerically(">=", 0), "no Ethernet card at unit number %d in %v", unit, nics)

	return nics[i]
}

// hasNICKey returns whether a card with the key exists.
func hasNICKey(nics []nicHardware, key int32) bool {
	return slices.ContainsFunc(nics, func(n nicHardware) bool { return n.Key == key })
}

// specUnitNumbersByName maps each interface name to its spec unit number.
func specUnitNumbersByName(g Gomega, vm *vmopv1.VirtualMachine) map[string]int32 {
	GinkgoHelper()

	m := make(map[string]int32, len(vm.Spec.Network.Interfaces))
	for _, iface := range vm.Spec.Network.Interfaces {
		g.Expect(iface.UnitNumber).ToNot(BeNil(), "interface %s has no unit number", iface.Name)
		m[iface.Name] = *iface.UnitNumber
	}

	return m
}

// sortedUnitNumbers returns the interface unit numbers in hardware order.
func sortedUnitNumbers(byName map[string]int32) []int32 {
	return slices.Sorted(maps.Values(byName))
}

// expectStatusUnitNumbers waits for the VM to report an IP and then asserts
// that every status.network.interfaces entry carries the unit number of the
// card it names by device key, and of the spec interface it names by name.
//
// Tools can report a subset of the NICs. Require the specific interfaces being
// exercised and validate every other reported hardware interface as well.
func (e *nicUnitNumbersEnv) expectStatusUnitNumbers(
	ctx context.Context,
	key types.NamespacedName,
	moRef vimtypes.ManagedObjectReference,
	required ...string) {

	GinkgoHelper()

	vmoperator.WaitForVirtualMachineIP(ctx, e.input.Config, e.client, key.Namespace, key.Name)

	By("Verifying status.network.interfaces reports the observed unit numbers")
	Eventually(func(g Gomega) {
		vm := e.getVM(ctx, g, key)
		g.Expect(vm.Status.Network).ToNot(BeNil())
		g.Expect(vm.Status.Network.Interfaces).ToNot(BeEmpty())

		nics := e.hardwareNICs(ctx, g, moRef)
		specUnits := specUnitNumbersByName(g, vm)

		reported := map[string]int32{}
		for _, st := range vm.Status.Network.Interfaces {
			g.Expect(specUnits).To(HaveKey(st.Name), "unexpected status interface at key %d", st.DeviceKey)

			i := slices.IndexFunc(nics, func(n nicHardware) bool { return n.Key == st.DeviceKey })
			g.Expect(i).To(BeNumerically(">=", 0), "no card for status interface %q", st.Name)
			g.Expect(st.UnitNumber).To(HaveValue(Equal(nics[i].Unit)), "hardware unit for %s", st.Name)
			g.Expect(nics[i].Unit).To(Equal(specUnits[st.Name]), "spec unit for %s", st.Name)
			g.Expect(st.IP).ToNot(BeNil(), "missing guest IP information for %s", st.Name)
			g.Expect(strings.ToLower(st.IP.MACAddr)).To(Equal(nics[i].MAC), "guest MAC for %s", st.Name)
			reported[st.Name] = st.DeviceKey
		}

		for _, name := range required {
			g.Expect(reported).To(HaveKey(name), "waiting for Tools to report %s", name)
		}
	}, e.input.Config.GetIntervals("default", "wait-virtual-machine-resize")...).Should(Succeed())
}

// expectGuestAddresses verifies LinuxPrep applied each interface's configured addresses.
func (e *nicUnitNumbersEnv) expectGuestAddresses(
	ctx context.Context,
	key types.NamespacedName,
	units map[string]int32) {

	GinkgoHelper()

	Eventually(func(g Gomega) {
		current := e.getVM(ctx, g, key)
		g.Expect(current.Status.Network).ToNot(BeNil())
		g.Expect(current.Status.Network.Config).ToNot(BeNil())

		configured := current.Status.Network.Config.Interfaces
		g.Expect(configured).To(HaveLen(len(units)))

		for name := range units {
			i := slices.IndexFunc(configured, func(c vmopv1.VirtualMachineNetworkConfigInterfaceStatus) bool {
				return c.Name == name
			})
			g.Expect(i).To(BeNumerically(">=", 0), "no configured addresses for %s", name)
			g.Expect(configured[i].IP).ToNot(BeNil())
			g.Expect(configured[i].IP.Addresses).ToNot(BeEmpty())

			guest := statusNICInterface(current, name)
			g.Expect(guest).ToNot(BeNil())
			g.Expect(guest.IP).ToNot(BeNil())
			for _, cidr := range configured[i].IP.Addresses {
				addr, _, _ := strings.Cut(cidr, "/")
				g.Expect(guest.IP.Addresses).To(ContainElement(HaveField("Address", addr)),
					"guest interface %s did not receive %s", name, addr)
			}
		}
	}, e.input.Config.GetIntervals("default", "wait-virtual-machine-resize")...).Should(Succeed())
}

// expectCoalescing checks the exact per-device settings, including absent params.
func (e *nicUnitNumbersEnv) expectCoalescing(
	ctx context.Context,
	moRef vimtypes.ManagedObjectReference,
	want map[string]string) {

	GinkgoHelper()

	Eventually(func(g Gomega) {
		var vmMO mo.VirtualMachine
		g.Expect(e.propCollector.RetrieveOne(ctx, moRef, []string{"config.extraConfig"}, &vmMO)).To(Succeed(),
			"read ExtraConfig for VM %s", moRef.Value)
		g.Expect(vmMO.Config).ToNot(BeNil())

		got := map[string]string{}
		for _, ov := range vmMO.Config.ExtraConfig {
			o := ov.GetOptionValue()
			if strings.HasPrefix(o.Key, "ethernet") &&
				(strings.HasSuffix(o.Key, ".coalescingScheme") || strings.HasSuffix(o.Key, ".coalescingParams")) {
				got[o.Key] = fmt.Sprint(o.Value)
			}
		}
		g.Expect(got).To(Equal(want))
	}, e.input.Config.GetIntervals("default", "wait-vm-nic-extra-config-synced")...).Should(Succeed())
}

// highestFreeNICUnitNumber returns the highest unit number in the Ethernet
// card band that is not in use.
func highestFreeNICUnitNumber(used []int32) int32 {
	u := nicUnitNumberLast
	for slices.Contains(used, u) {
		u--
	}
	return u
}

// expectValidUnitNumbers asserts the sorted unit numbers are in the Ethernet
// card band and unique.
func expectValidUnitNumbers(units []int32) {
	GinkgoHelper()

	for _, u := range units {
		Expect(u).To(BeNumerically(">=", nicUnitNumberFirst))
		Expect(u).To(BeNumerically("<=", nicUnitNumberLast))
	}
	Expect(slices.Compact(slices.Clone(units))).To(Equal(units),
		"unit numbers must be unique: %v", units)
}

// hardwareUnitNumbers returns the sorted unit numbers of the cards.
func hardwareUnitNumbers(nics []nicHardware) []int32 {
	units := make([]int32, 0, len(nics))
	for _, n := range nics {
		units = append(units, n.Unit)
	}
	slices.Sort(units)

	return units
}

// lowestFreeNICUnitNumber returns the lowest unit number in the Ethernet card
// band that is not in use.
func lowestFreeNICUnitNumber(used []int32) int32 {
	u := nicUnitNumberFirst
	for slices.Contains(used, u) {
		u++
	}
	return u
}
