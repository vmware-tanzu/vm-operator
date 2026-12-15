// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vpcv1alpha1 "github.com/vmware-tanzu/nsx-operator/pkg/apis/vpc/v1alpha1"
	vmopv1a2 "github.com/vmware-tanzu/vm-operator/api/v1alpha2"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/manifestbuilders"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
	"github.com/vmware-tanzu/vm-operator/test/e2e/wcpframework"
)

const (
	// nicUnitNumberFirst and nicUnitNumberLast bound the PCI units that
	// Ethernet cards occupy on a virtual machine.
	nicUnitNumberFirst int32 = 7
	nicUnitNumberLast  int32 = 16

	// nicUnitNumberNudgeAnnotation is patched to trigger a reconcile.
	nicUnitNumberNudgeAnnotation = "e2e.vmoperator.vmware.com/nic-unit-numbers-nudge"
)

// VMNICUnitNumbersSpecInput is the input for the NIC unit number E2E spec.
type VMNICUnitNumbersSpecInput struct {
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	Config           *e2eConfig.E2EConfig
	ArtifactFolder   string
	SkipCleanup      bool
	WCPNamespaceName string
}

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

// createPoweredOffVMWithUnits creates a powered off VM with one interface per
// entry in units. A non-nil entry is set as that interface's explicit unit
// number, and a nil entry leaves it unset for the backfill.
func (e *nicUnitNumbersEnv) createPoweredOffVMWithUnits(
	ctx context.Context,
	prefix string,
	units []*int32) (types.NamespacedName, vimtypes.ManagedObjectReference) {

	GinkgoHelper()

	numNICs := len(units)

	config := e.input.Config
	resources := config.InfraConfig.ManagementClusterConfig.Resources
	vmName := prefix + capiutil.RandomString(5)
	vm := &vmopv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{
			Name:      vmName,
			Namespace: e.input.WCPNamespaceName,
		},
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
			Network: &vmopv1.VirtualMachineNetworkSpec{},
		},
	}
	for i := range numNICs {
		// The network is left unset so that the default network is applied
		// to every interface at admission.
		vm.Spec.Network.Interfaces = append(
			vm.Spec.Network.Interfaces,
			vmopv1.VirtualMachineNetworkInterfaceSpec{
				Name:       fmt.Sprintf("eth%d", i),
				Type:       vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
				UnitNumber: units[i],
			})
	}
	vmoperator.CreateVirtualMachine(ctx, config, e.input.ClusterProxy, vm, e.input.SkipCleanup)

	// Create populates vm with the admitted object, so this checks admission
	// directly without racing a reconcile.
	By("Verifying admission neither assigns nor drops unit numbers on create")
	Expect(vm.Spec.Network).ToNot(BeNil())
	Expect(vm.Spec.Network.Interfaces).To(HaveLen(numNICs))
	for i, iface := range vm.Spec.Network.Interfaces {
		Expect(iface.UnitNumber).To(Equal(units[i]),
			"interface %s should keep exactly the unit number it was created with", iface.Name)
	}

	vmoperator.WaitForVirtualMachineConditionCreated(ctx, config, e.client, vm.Namespace, vm.Name)
	moID := vmoperator.WaitForVirtualMachineMOID(ctx, config, e.client, vm.Namespace, vm.Name)

	key := ctrlclient.ObjectKeyFromObject(vm)
	return key, vimtypes.ManagedObjectReference{Type: "VirtualMachine", Value: moID}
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
		var err error
		vm, err = utils.GetVirtualMachine(ctx, e.client, key.Namespace, key.Name)
		g.Expect(err).ToNot(HaveOccurred())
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
			Key: card.Key, MAC: strings.ToLower(card.MacAddress), Unit: *card.UnitNumber,
			AddressType: card.AddressType, ExternalID: card.ExternalId,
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

	Consistently(func(g Gomega) {
		g.Expect(e.hardwareNICs(ctx, g, moRef)).To(Equal(baseline),
			"Ethernet cards of VM %s changed identity", key)
		current, err := utils.GetVirtualMachine(ctx, e.client, key.Namespace, key.Name)
		g.Expect(err).ToNot(HaveOccurred(), "failed to get VM %s", key)
		for _, name := range absentFromStatus {
			g.Expect(current.Status.Network).ToNot(BeNil())
			g.Expect(statusNICInterface(current, name)).To(BeNil(), "unexpected status for %s", name)
		}
		g.Expect(specUnitNumbers(g, current)).To(Equal(units),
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

// mutateInterfaces applies mutate to the interface list of the VM with a raw
// patch, and returns the VM as admitted, which carries the effect of the
// mutation webhook.
func (e *nicUnitNumbersEnv) mutateInterfaces(
	ctx context.Context,
	key types.NamespacedName,
	mutate func(ifaces []vmopv1.VirtualMachineNetworkInterfaceSpec) []vmopv1.VirtualMachineNetworkInterfaceSpec) *vmopv1.VirtualMachine {

	GinkgoHelper()

	vm, err := utils.GetVirtualMachine(ctx, e.client, key.Namespace, key.Name)
	Expect(err).ToNot(HaveOccurred())
	patch := ctrlclient.MergeFrom(vm.DeepCopy())
	vm.Spec.Network.Interfaces = mutate(slices.Clone(vm.Spec.Network.Interfaces))
	Expect(e.client.Patch(ctx, vm, patch)).To(Succeed(),
		"failed to change the interfaces of VM %s", key)

	return vm
}

// appendUnnumberedNIC reuses the first interface's network but leaves identity to admission.
func appendUnnumberedNIC(ifaces []vmopv1.VirtualMachineNetworkInterfaceSpec) []vmopv1.VirtualMachineNetworkInterfaceSpec {
	return append(ifaces, vmopv1.VirtualMachineNetworkInterfaceSpec{
		Name:    "ethadded",
		Type:    vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
		Network: ifaces[0].Network,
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

// baselineNICs waits until the cards of the VM sit at exactly units and
// returns them.
func (e *nicUnitNumbersEnv) baselineNICs(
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
func nicAt(nics []nicHardware, unit int32) nicHardware {
	GinkgoHelper()

	i := slices.IndexFunc(nics, func(n nicHardware) bool { return n.Unit == unit })
	Expect(i).To(BeNumerically(">=", 0), "no Ethernet card at unit number %d in %v", unit, nics)

	return nics[i]
}

// hasNICKey returns whether a card with the key exists.
func hasNICKey(nics []nicHardware, key int32) bool {
	return slices.ContainsFunc(nics, func(n nicHardware) bool { return n.Key == key })
}

// specUnitsByName maps each interface name to its spec unit number.
func specUnitsByName(g Gomega, vm *vmopv1.VirtualMachine) map[string]int32 {
	GinkgoHelper()

	m := map[string]int32{}
	for _, iface := range vm.Spec.Network.Interfaces {
		g.Expect(iface.UnitNumber).ToNot(BeNil(), "interface %s has no unit number", iface.Name)
		m[iface.Name] = *iface.UnitNumber
	}

	return m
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
		vm, err := utils.GetVirtualMachine(ctx, e.client, key.Namespace, key.Name)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(vm.Status.Network).ToNot(BeNil())
		g.Expect(vm.Status.Network.Interfaces).ToNot(BeEmpty())

		nics := e.hardwareNICs(ctx, g, moRef)
		specUnits := specUnitsByName(g, vm)
		reported := map[string]int32{}
		for _, st := range vm.Status.Network.Interfaces {
			g.Expect(specUnits).To(HaveKey(st.Name), "unexpected status interface at key %d", st.DeviceKey)
			i := slices.IndexFunc(nics, func(n nicHardware) bool { return n.Key == st.DeviceKey })
			g.Expect(i).To(BeNumerically(">=", 0), "no card for status interface %q", st.Name)
			g.Expect(st.UnitNumber).To(Equal(&nics[i].Unit), "hardware unit for %s", st.Name)
			g.Expect(nics[i].Unit).To(Equal(specUnits[st.Name]), "spec unit for %s", st.Name)
			g.Expect(st.IP).ToNot(BeNil(), "missing guest IP information for %s", st.Name)
			g.Expect(strings.ToLower(st.IP.MACAddr)).To(Equal(nics[i].MAC), "guest MAC for %s", st.Name)
			reported[st.Name] = st.DeviceKey
		}
		g.Expect(reported).ToNot(BeEmpty())
		for _, name := range required {
			g.Expect(reported).To(HaveKey(name), "waiting for Tools to report %s", name)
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
		g.Expect(e.propCollector.RetrieveOne(ctx, moRef, []string{"config.extraConfig"}, &vmMO)).To(Succeed())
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

// specUnitNumbers returns the sorted unit numbers of the spec interfaces.
func specUnitNumbers(g Gomega, vm *vmopv1.VirtualMachine) []int32 {
	GinkgoHelper()

	var units []int32
	for _, iface := range vm.Spec.Network.Interfaces {
		g.Expect(iface.UnitNumber).ToNot(BeNil(), "interface %s has no unit number", iface.Name)
		units = append(units, *iface.UnitNumber)
	}
	slices.Sort(units)

	return units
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

// VMNICUnitNumbersSpec exercises spec.network.interfaces[].unitNumber across
// VM creation, the schema-upgrade backfill that runs after the VM is created,
// and the admission-time assignment for interfaces added afterwards.
//
// It also covers reconcile matching devices by unit number only (reorder,
// removal, renumbering, explicit values), status reporting, and updates from
// older API versions.
//
// Out of scope: admission validation (unit tests), SR-IOV (no testbed), and the
// upgrade-brownfield backfill (the capability cannot flip mid-run).
func VMNICUnitNumbersSpec(ctx context.Context, inputGetter func() VMNICUnitNumbersSpecInput) {
	const specName = "vm-nic-unit-numbers"

	var (
		input VMNICUnitNumbersSpecInput
		env   *nicUnitNumbersEnv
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
			input.Config.SupervisorCapabilities,
			consts.VMNetworkInterfaceUnitNumbersCapabilityName)

		config := input.Config
		svClusterClient := input.ClusterProxy.GetClient()

		cancelPodWatches := framework.WatchPodLogsAndEventsInNamespaces(
			ctx,
			[]string{config.GetVariable("VMOPNamespace")},
			input.ClusterProxy.GetRESTConfig(),
			filepath.Join(input.ArtifactFolder, specName),
		)
		DeferCleanup(cancelPodWatches)

		vCenterClient := vcenter.NewVimClientFromKubeconfigWithLogout(ctx, input.ClusterProxy.GetKubeconfigPath())

		linuxImageDisplayName := vmservice.GetDefaultImageDisplayName(
			config.InfraConfig.ManagementClusterConfig.Resources)

		env = &nicUnitNumbersEnv{
			input:         input,
			client:        svClusterClient,
			propCollector: property.DefaultCollector(vCenterClient),
			vmiName: vmoperator.WaitForVirtualMachineImageName(
				ctx, &config.Config, svClusterClient, input.WCPNamespaceName, linuxImageDisplayName),
		}
	})

	It("backfills the unit number of the only interface from the device after the VM is created",
		Label("core-functional", "experimental"), func() {
			key, moRef := env.createPoweredOffVM(ctx, "nic-un-one-", 1)
			units := specUnitNumbers(Default, env.waitForBackfill(ctx, key, 1))
			expectValidUnitNumbers(units)

			By("Verifying the backfilled value is the unit number of the Ethernet card")
			env.baselineNICs(ctx, moRef, units)
		})

	It("backfills unique unit numbers that match the devices for a VM with multiple interfaces",
		Label("core-functional", "experimental"), func() {
			key, moRef := env.createPoweredOffVM(ctx, "nic-un-multi-", 3)
			units := specUnitNumbers(Default, env.waitForBackfill(ctx, key, 3))
			expectValidUnitNumbers(units)

			By("Verifying the set of backfilled values matches the Ethernet cards")
			env.baselineNICs(ctx, moRef, units)
		})

	It("assigns the next free unit number to an interface added after the backfill",
		Label("core-functional", "experimental"), func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(
				input.Config.SupervisorCapabilities, consts.MutableNetworksCapabilityName)

			key, moRef := env.createPoweredOffVM(ctx, "nic-un-add-", 2)

			// The backfill must have completed first: until then, changes to
			// spec.network.interfaces are rejected.
			vm := env.waitForBackfill(ctx, key, 2)
			before := specUnitNumbers(Default, vm)
			original := specUnitsByName(Default, vm)
			expectValidUnitNumbers(before)

			By("Appending an interface without a unit number")
			vm = env.mutateInterfaces(ctx, key, appendUnnumberedNIC)

			By("Verifying admission assigned the lowest free unit number")
			wantNext := lowestFreeNICUnitNumber(before)
			Expect(vm.Spec.Network.Interfaces).To(HaveLen(3))
			Expect(vm.Spec.Network.Interfaces[2].UnitNumber).To(Equal(new(wantNext)))

			By("Verifying the existing interfaces kept their unit numbers")
			current, err := utils.GetVirtualMachine(ctx, env.client, key.Namespace, key.Name)
			Expect(err).ToNot(HaveOccurred())
			original["ethadded"] = wantNext
			Expect(specUnitsByName(Default, current)).To(Equal(original))

			By("Waiting for the new Ethernet card at the assigned unit")
			env.baselineNICs(ctx, moRef, specUnitNumbers(Default, current))
		})

	It("keeps unit numbers and devices stable across reconciles and a power cycle",
		Label("extended-functional", "experimental"), func() {
			key, moRef := env.createPoweredOffVM(ctx, "nic-un-stable-", 2)
			units := specUnitNumbers(Default, env.waitForBackfill(ctx, key, 2))
			expectValidUnitNumbers(units)

			baseline := env.baselineNICs(ctx, moRef, units)

			By("Verifying nothing changes across reconciles of the powered off VM")
			env.expectStable(ctx, key, moRef, baseline, units)

			By("Powering on the VM")
			vmoperator.PowerOnVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)
			env.expectStable(ctx, key, moRef, baseline, units)
			env.expectStatusUnitNumbers(ctx, key, moRef)

			By("Power cycling the VM")
			powerCycleVM(ctx, env.client, input.Config, key)

			By("Verifying nothing changes after the power cycle")
			env.expectStable(ctx, key, moRef, baseline, units)
			env.expectStatusUnitNumbers(ctx, key, moRef)

			By("Verifying the interface type is still in the spec")
			vm, err := utils.GetVirtualMachine(ctx, env.client, key.Namespace, key.Name)
			Expect(err).ToNot(HaveOccurred())
			for _, iface := range vm.Spec.Network.Interfaces {
				Expect(iface.Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3),
					"interface %s lost its type", iface.Name)
			}
		})

	It("keeps each interface on its own device and ExtraConfig when the interfaces are reordered",
		Label("core-functional", "experimental"), func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(
				input.Config.SupervisorCapabilities, consts.VMServiceClasslessVMCapabilityName)

			resources := input.Config.InfraConfig.ManagementClusterConfig.Resources
			vmName := "nic-un-reorder-" + capiutil.RandomString(5)
			vm := buildNICExtraConfigVM(nicExtraConfigVMOptions{
				Name:         vmName,
				Namespace:    input.WCPNamespaceName,
				ClassName:    resources.VMClassName,
				ImageName:    env.vmiName,
				StorageClass: resources.StorageClassName,
				PowerState:   vmopv1.VirtualMachinePowerStateOff,
				VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
					CoalescingScheme: ptr.To(vmopv1.CoalescingSchemeAdapt),
				},
			})
			// buildNICExtraConfigVM disables bootstrap, so the VM would never
			// get an address. LinuxPrep applies the addresses from the network
			// interface CRs, as for the other specs in this suite.
			vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
				LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
			}
			params32 := "32"
			vm.Spec.Network.Interfaces = append(vm.Spec.Network.Interfaces,
				vmopv1.VirtualMachineNetworkInterfaceSpec{
					Name: "eth1",
					Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
					VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
						CoalescingScheme: ptr.To(vmopv1.CoalescingSchemeDisabled),
					},
				},
				vmopv1.VirtualMachineNetworkInterfaceSpec{
					Name: "eth2",
					Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
					VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
						CoalescingScheme: ptr.To(vmopv1.CoalescingSchemeStatic),
						CoalescingParams: &params32,
					},
				})
			vmoperator.CreateVirtualMachine(ctx, input.Config, input.ClusterProxy, vm, input.SkipCleanup)
			vmoperator.WaitForVirtualMachineConditionCreated(ctx, input.Config, env.client, vm.Namespace, vm.Name)
			moID := vmoperator.WaitForVirtualMachineMOID(ctx, input.Config, env.client, vm.Namespace, vm.Name)
			moRef := vimtypes.ManagedObjectReference{Type: "VirtualMachine", Value: moID}
			key := ctrlclient.ObjectKeyFromObject(vm)

			backfilled := env.waitForBackfill(ctx, key, 3)
			byName := specUnitsByName(Default, backfilled)
			units := specUnitNumbers(Default, backfilled)
			baseline := env.baselineNICs(ctx, moRef, units)

			By("Waiting for the per-NIC ExtraConfig to be applied to the powered off VM")
			want := map[string]string{}
			for name, scheme := range map[string]string{"eth0": "adapt", "eth1": "disabled", "eth2": "static"} {
				index := nicAt(baseline, byName[name]).Key - vmopv1util.EthernetDeviceKeyBase
				want[fmt.Sprintf("ethernet%d.coalescingScheme", index)] = scheme
			}
			staticIndex := nicAt(baseline, byName["eth2"]).Key - vmopv1util.EthernetDeviceKeyBase
			paramsKey := fmt.Sprintf("ethernet%d.coalescingParams", staticIndex)
			want[paramsKey] = params32
			env.expectCoalescing(ctx, moRef, want)

			By("Swapping eth1 and eth2 in the interface list")
			admitted := env.mutateInterfaces(ctx, key,
				func(ifaces []vmopv1.VirtualMachineNetworkInterfaceSpec) []vmopv1.VirtualMachineNetworkInterfaceSpec {
					Expect(ifaces[1].Name).To(Equal("eth1"))
					Expect(ifaces[2].Name).To(Equal("eth2"))
					ifaces[1], ifaces[2] = ifaces[2], ifaces[1]
					return ifaces
				})
			Expect(admitted.Spec.Network.Interfaces[1].Name).To(Equal("eth2"))
			Expect(specUnitsByName(Default, admitted)).To(Equal(byName),
				"unit numbers must move with their interfaces")

			By("Verifying no device is replaced and no ExtraConfig moves")
			env.expectStable(ctx, key, moRef, baseline, units)
			env.expectCoalescing(ctx, moRef, want)

			By("Changing eth2 after the swap and waiting for its original card to reflect the change")
			env.mutateInterfaces(ctx, key,
				func(ifaces []vmopv1.VirtualMachineNetworkInterfaceSpec) []vmopv1.VirtualMachineNetworkInterfaceSpec {
					Expect(ifaces[1].Name).To(Equal("eth2"))
					ifaces[1].VMXNet3.CoalescingParams = new("16")
					return ifaces
				})
			want[paramsKey] = "16"
			env.expectCoalescing(ctx, moRef, want)

			By("Powering on and verifying status still names the same devices")
			vmoperator.PowerOnVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)
			env.expectStatusUnitNumbers(ctx, key, moRef, "eth0", "eth1", "eth2")
			Expect(env.hardwareNICs(ctx, Default, moRef)).To(Equal(baseline))
		})

	It("keeps the remaining interfaces on their devices when the first interface is removed",
		Label("core-functional", "experimental"), func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(
				input.Config.SupervisorCapabilities, consts.MutableNetworksCapabilityName)

			key, moRef := env.createPoweredOffVM(ctx, "nic-un-remove-", 3)
			backfilled := env.waitForBackfill(ctx, key, 3)
			byName := specUnitsByName(Default, backfilled)
			units := specUnitNumbers(Default, backfilled)
			baseline := env.baselineNICs(ctx, moRef, units)

			// Removing the first interface, not the last, is what tells unit
			// number matching from positional matching: by position, eth1 and
			// eth2 would shift onto the cards of eth0 and eth1.
			By("Removing eth0 from the spec")
			removed := nicAt(baseline, byName["eth0"])
			admitted := env.mutateInterfaces(ctx, key,
				func(ifaces []vmopv1.VirtualMachineNetworkInterfaceSpec) []vmopv1.VirtualMachineNetworkInterfaceSpec {
					Expect(ifaces[0].Name).To(Equal("eth0"))
					return ifaces[1:]
				})
			Expect(admitted.Spec.Network.Interfaces).To(HaveLen(2))

			By("Waiting for the card of eth0 to be removed")
			remaining := []int32{byName["eth1"], byName["eth2"]}
			slices.Sort(remaining)
			after := env.waitForNICs(ctx, moRef, func(g Gomega, nics []nicHardware) {
				g.Expect(nics).To(HaveLen(2))
				g.Expect(hasNICKey(nics, removed.Key)).To(BeFalse(), "the card of eth0 is still there")
			})

			By("Verifying eth1 and eth2 kept their devices and unit numbers")
			Expect(hardwareUnitNumbers(after)).To(Equal(remaining))
			for _, name := range []string{"eth1", "eth2"} {
				Expect(nicAt(after, byName[name])).To(Equal(nicAt(baseline, byName[name])),
					"interface %s changed device", name)
			}
			current, err := utils.GetVirtualMachine(ctx, env.client, key.Namespace, key.Name)
			Expect(err).ToNot(HaveOccurred())
			Expect(specUnitsByName(Default, current)).To(Equal(
				map[string]int32{"eth1": byName["eth1"], "eth2": byName["eth2"]}))
			env.expectStable(ctx, key, moRef, after, remaining)

			By("Verifying the next interface uses the lowest free slot")
			wantNext := lowestFreeNICUnitNumber(remaining)
			admitted = env.mutateInterfaces(ctx, key, appendUnnumberedNIC)
			Expect(admitted.Spec.Network.Interfaces).To(HaveLen(3))
			Expect(admitted.Spec.Network.Interfaces[2].UnitNumber).To(Equal(&wantNext))
			env.waitForNICs(ctx, moRef, func(g Gomega, nics []nicHardware) {
				g.Expect(nics).To(HaveLen(3))
				g.Expect(hasNICKey(nics, nicAt(after, byName["eth1"]).Key)).To(BeTrue())
				g.Expect(hasNICKey(nics, nicAt(after, byName["eth2"]).Key)).To(BeTrue())
				g.Expect(hardwareUnitNumbers(nics)).To(ConsistOf(append(slices.Clone(remaining), wantNext)))
			})

			By("Powering on and verifying status")
			vmoperator.PowerOnVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)
			env.expectStatusUnitNumbers(ctx, key, moRef, "eth1", "eth2")
		})

	It("honors explicit unit numbers on create and backfills the interface without one",
		Label("core-functional", "experimental"), func() {
			// 16 is not where vSphere would place the first card by default, so
			// a create path that dropped the value would be caught.
			key, moRef := env.createPoweredOffVMWithUnits(ctx, "nic-un-explicit-",
				[]*int32{new(int32(16)), nil, new(int32(9))})
			vm := env.waitForBackfill(ctx, key, 3)

			byName := specUnitsByName(Default, vm)
			Expect(byName["eth0"]).To(Equal(int32(16)))
			Expect(byName["eth2"]).To(Equal(int32(9)))
			units := specUnitNumbers(Default, vm)
			expectValidUnitNumbers(units)

			By("Verifying the cards sit at the spec unit numbers")
			baseline := env.baselineNICs(ctx, moRef, units)

			By("Verifying nothing is replaced by later reconciles")
			// A dropped explicit value would show up as a Remove plus Add with a
			// new generated MAC.
			env.expectStable(ctx, key, moRef, baseline, units)

			By("Verifying the guest reports the correct hardware identity for each named interface")
			vmoperator.PowerOnVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)
			env.expectStatusUnitNumbers(ctx, key, moRef, "eth0", "eth1", "eth2")
			if framework.NetworkTopologyIs(input.Config.InfraConfig.NetworkingTopology, consts.VDS) {
				// LinuxPrep binds these static addresses to the generated MACs. This
				// catches a positional MAC swap even if status names follow the spec.
				By("Verifying each VDS interface received its own configured address")
				Eventually(func(g Gomega) {
					current, err := utils.GetVirtualMachine(ctx, env.client, key.Namespace, key.Name)
					g.Expect(err).ToNot(HaveOccurred(), "read VM %s", key)
					g.Expect(current.Status.Network).ToNot(BeNil())
					g.Expect(current.Status.Network.Config).ToNot(BeNil())
					configured := current.Status.Network.Config.Interfaces
					g.Expect(configured).To(HaveLen(len(byName)))
					for name := range byName {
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
				}, input.Config.GetIntervals("default", "wait-virtual-machine-resize")...).Should(Succeed())
			}
		})

	It("places interfaces added later at their explicit and assigned unit numbers",
		Label("core-functional", "experimental"), func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(
				input.Config.SupervisorCapabilities, consts.MutableNetworksCapabilityName)

			key, moRef := env.createPoweredOffVM(ctx, "nic-un-add2-", 2)
			before := specUnitNumbers(Default, env.waitForBackfill(ctx, key, 2))
			baseline := env.baselineNICs(ctx, moRef, before)

			const explicit int32 = 14
			Expect(before).ToNot(ContainElement(explicit))
			wantAssigned := lowestFreeNICUnitNumber(before)

			By("Appending one interface with an explicit unit number and one without")
			admitted := env.mutateInterfaces(ctx, key,
				func(ifaces []vmopv1.VirtualMachineNetworkInterfaceSpec) []vmopv1.VirtualMachineNetworkInterfaceSpec {
					for i, u := range []*int32{new(explicit), nil} {
						added := ifaces[0].DeepCopy()
						added.Name = fmt.Sprintf("ethadded%d", i)
						added.UnitNumber = u
						added.MACAddr = ""
						ifaces = append(ifaces, *added)
					}
					return ifaces
				})
			Expect(admitted.Spec.Network.Interfaces).To(HaveLen(4))
			Expect(admitted.Spec.Network.Interfaces[2].UnitNumber).To(Equal(new(explicit)))
			Expect(admitted.Spec.Network.Interfaces[3].UnitNumber).To(Equal(new(wantAssigned)))

			By("Waiting for the new cards at exactly those unit numbers")
			want := append(slices.Clone(before), explicit, wantAssigned)
			slices.Sort(want)
			after := env.baselineNICs(ctx, moRef, want)

			By("Verifying the original cards were not touched")
			for _, n := range baseline {
				Expect(nicAt(after, n.Unit)).To(Equal(n))
			}
			env.expectStable(ctx, key, moRef, after, want)
		})

	It("replaces the device when the unit number of an interface changes",
		Label("extended-functional", "experimental"), func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(
				input.Config.SupervisorCapabilities, consts.MutableNetworksCapabilityName)

			key, moRef := env.createPoweredOffVM(ctx, "nic-un-renumber-", 2)
			backfilled := env.waitForBackfill(ctx, key, 2)
			byName := specUnitsByName(Default, backfilled)
			units := specUnitNumbers(Default, backfilled)
			baseline := env.baselineNICs(ctx, moRef, units)
			target := nicAt(baseline, byName["eth0"])
			other := nicAt(baseline, byName["eth1"])

			newUnit := highestFreeNICUnitNumber(units)
			By(fmt.Sprintf("Changing the unit number of eth0 from %d to %d", target.Unit, newUnit))
			env.mutateInterfaces(ctx, key,
				func(ifaces []vmopv1.VirtualMachineNetworkInterfaceSpec) []vmopv1.VirtualMachineNetworkInterfaceSpec {
					Expect(ifaces[0].Name).To(Equal("eth0"))
					ifaces[0].UnitNumber = new(newUnit)
					return ifaces
				})

			By("Waiting for the old card to be replaced by one at the new unit number")
			newUnits := []int32{byName["eth1"], newUnit}
			slices.Sort(newUnits)
			after := env.waitForNICs(ctx, moRef, func(g Gomega, nics []nicHardware) {
				g.Expect(hardwareUnitNumbers(nics)).To(Equal(newUnits))
				g.Expect(hasNICKey(nics, target.Key)).To(BeFalse(), "the old card is still there")
			})
			replacement := nicAt(after, newUnit)
			Expect(replacement.Key).ToNot(Equal(target.Key))
			Expect(replacement.AddressType).To(Equal(target.AddressType))
			if target.AddressType == string(vimtypes.VirtualEthernetCardMacTypeManual) {
				Expect(replacement.MAC).To(Equal(target.MAC), "replacement must retain its pinned MAC")
			} else {
				// A new Key alone does not prove a new device, since an Edit that
				// only changed the unit number would also get one. A new generated
				// MAC does. NSX-T and VPC pin the MAC, so it cannot tell there.
				Expect(replacement.MAC).ToNot(Equal(target.MAC),
					"the card was edited in place rather than replaced")
			}
			Expect(nicAt(after, other.Unit)).To(Equal(other), "the other card must not be touched")

			current, err := utils.GetVirtualMachine(ctx, env.client, key.Namespace, key.Name)
			Expect(err).ToNot(HaveOccurred())
			Expect(specUnitsByName(Default, current)).To(Equal(
				map[string]int32{"eth0": newUnit, "eth1": byName["eth1"]}))
			env.expectStable(ctx, key, moRef, after, newUnits)

			By("Powering on and verifying status reports the new unit number")
			vmoperator.PowerOnVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)
			env.expectStatusUnitNumbers(ctx, key, moRef, "eth0")

			By("Verifying a unit number cannot be changed while the VM is powered on")
			another := highestFreeNICUnitNumber(newUnits)
			vm, err := utils.GetVirtualMachine(ctx, env.client, key.Namespace, key.Name)
			Expect(err).ToNot(HaveOccurred())
			patch := ctrlclient.MergeFrom(vm.DeepCopy())
			vm.Spec.Network.Interfaces[0].UnitNumber = new(another)
			err = env.client.Patch(ctx, vm, patch)
			Expect(err).To(HaveOccurred())
			Expect(apierrors.IsInvalid(err) || apierrors.IsForbidden(err)).To(BeTrue(),
				"expected an admission rejection, got: %v", err)
			Expect(err.Error()).To(ContainSubstring("unitNumber"))
		})

	It("keeps pinned MACs and external IDs with their interfaces when occupied units are exchanged",
		Label("extended-functional", "experimental"), func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.MutableNetworksCapabilityName)
			if framework.NetworkTopologyIs(input.Config.InfraConfig.NetworkingTopology, consts.VDS) {
				Skip("Exchanging occupied slots requires distinguishable provider-pinned NIC identities")
			}

			key, moRef := env.createPoweredOffVM(ctx, "nic-un-swap-", 2)
			vm := env.waitForBackfill(ctx, key, 2)
			byName := specUnitsByName(Default, vm)
			units := specUnitNumbers(Default, vm)
			baseline := env.baselineNICs(ctx, moRef, units)
			for _, card := range baseline {
				Expect(card.AddressType).To(Equal(string(vimtypes.VirtualEthernetCardMacTypeManual)))
				Expect(card.ExternalID).ToNot(BeEmpty())
			}
			Expect(baseline[0].MAC).ToNot(Equal(baseline[1].MAC))
			Expect(baseline[0].ExternalID).ToNot(Equal(baseline[1].ExternalID))

			By("Exchanging both unit numbers in one update")
			admitted := env.mutateInterfaces(ctx, key,
				func(ifaces []vmopv1.VirtualMachineNetworkInterfaceSpec) []vmopv1.VirtualMachineNetworkInterfaceSpec {
					ifaces[0].UnitNumber, ifaces[1].UnitNumber = ifaces[1].UnitNumber, ifaces[0].UnitNumber
					return ifaces
				})
			swapped := map[string]int32{"eth0": byName["eth1"], "eth1": byName["eth0"]}
			Expect(specUnitsByName(Default, admitted)).To(Equal(swapped))
			after := env.waitForNICs(ctx, moRef, func(g Gomega, nics []nicHardware) {
				g.Expect(hardwareUnitNumbers(nics)).To(Equal(units))
				for name, unit := range swapped {
					before := nicAt(baseline, byName[name])
					now := nicAt(nics, unit)
					g.Expect(now.MAC).To(Equal(before.MAC), "MAC for %s", name)
					g.Expect(now.ExternalID).To(Equal(before.ExternalID), "external ID for %s", name)
				}
			})
			env.expectStable(ctx, key, moRef, after, units)
		})

	It("keeps unit numbers when the VM is updated through an older API version",
		Label("core-functional", "experimental"), func() {
			// The values are explicit and not the lowest free ones (7, 8). If the
			// v1alpha2 update lost them, the update mutator would reassign the
			// lowest free values, which would otherwise look like preserved
			// ones.
			key, moRef := env.createPoweredOffVMWithUnits(ctx, "nic-un-legacy-",
				[]*int32{new(int32(16)), new(int32(12))})
			backfilled := env.waitForBackfill(ctx, key, 2)
			byName := specUnitsByName(Default, backfilled)
			units := specUnitNumbers(Default, backfilled)
			baseline := env.baselineNICs(ctx, moRef, units)

			By("Updating an unrelated field as a v1alpha2 client")
			// A full Update, not a Patch: only a PUT of the older object sends the
			// whole spec through the conversion chain and could drop unitNumber.
			const label = "e2e.vmoperator.vmware.com/legacy-client"
			Eventually(func(g Gomega) {
				old := &vmopv1a2.VirtualMachine{}
				g.Expect(env.client.Get(ctx, key, old)).To(Succeed())
				if old.Labels == nil {
					old.Labels = map[string]string{}
				}
				old.Labels[label] = "true"
				g.Expect(env.client.Update(ctx, old)).To(Succeed())
			}, input.Config.GetIntervals("default", "wait-virtual-machine-resize")...).Should(Succeed())

			By("Reading the VM back as v1alpha6")
			current, err := utils.GetVirtualMachine(ctx, env.client, key.Namespace, key.Name)
			Expect(err).ToNot(HaveOccurred())
			Expect(current.Labels).To(HaveKeyWithValue(label, "true"))
			Expect(specUnitsByName(Default, current)).To(Equal(
				map[string]int32{"eth0": 16, "eth1": 12}))
			Expect(specUnitsByName(Default, current)).To(Equal(byName))
			env.expectStable(ctx, key, moRef, baseline, units)
		})

	It("adds an interface to a powered on VM only after the next power cycle",
		Label("extended-functional", "experimental"), func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(
				input.Config.SupervisorCapabilities, consts.MutableNetworksCapabilityName)

			key, moRef := env.createPoweredOffVM(ctx, "nic-un-hotadd-", 2)
			before := specUnitNumbers(Default, env.waitForBackfill(ctx, key, 2))
			baseline := env.baselineNICs(ctx, moRef, before)
			vmoperator.PowerOnVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)

			env.expectStatusUnitNumbers(ctx, key, moRef, "eth0", "eth1")

			By("Appending an interface without a unit number to the powered on VM")
			wantAssigned := lowestFreeNICUnitNumber(before)
			admitted := env.mutateInterfaces(ctx, key, appendUnnumberedNIC)
			Expect(admitted.Spec.Network.Interfaces).To(HaveLen(3))
			Expect(admitted.Spec.Network.Interfaces[2].UnitNumber).To(Equal(new(wantAssigned)))

			By("Verifying the card is not created while the VM is powered on")
			withAssigned := append(slices.Clone(before), wantAssigned)
			slices.Sort(withAssigned)
			env.expectStable(ctx, key, moRef, baseline, withAssigned, "ethadded")

			By("Power cycling the VM")
			powerCycleVM(ctx, env.client, input.Config, key)

			By("Verifying the card now exists at the assigned unit number")
			after := env.baselineNICs(ctx, moRef, withAssigned)
			for _, n := range baseline {
				Expect(nicAt(after, n.Unit)).To(Equal(n), "an original card changed")
			}
			env.expectStatusUnitNumbers(ctx, key, moRef, "eth0", "eth1", "ethadded")
		})

	It("keeps the interface type through admission and the backfill with unit numbers enabled",
		Label("core-functional", "experimental"), func() {
			// Verify type retention even on clusters where Classless is disabled.
			key, _ := env.createPoweredOffVM(ctx, "nic-un-type-", 2)

			By("Verifying the type is present after creation")
			vm, err := utils.GetVirtualMachine(ctx, env.client, key.Namespace, key.Name)
			Expect(err).ToNot(HaveOccurred())
			Expect(vm.Spec.Network.Interfaces).To(HaveLen(2))
			for _, iface := range vm.Spec.Network.Interfaces {
				Expect(iface.Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3),
					"type of %s was pruned or changed on create", iface.Name)
			}

			By("Verifying the type survived the backfill patch")
			vm = env.waitForBackfill(ctx, key, 2)
			for _, iface := range vm.Spec.Network.Interfaces {
				Expect(iface.Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3),
					"type of %s was pruned or changed by the backfill", iface.Name)
			}
		})

	It("reconfigures the card at the same unit number when the network of a powered off VM changes",
		Label("extended-functional", "experimental"), func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(
				input.Config.SupervisorCapabilities, consts.MutableNetworksCapabilityName)
			// Only VPC has a second network that a test can create from the
			// namespace (a SubnetSet). VDS would need a pre-provisioned one.
			if !vmoperator.IsNetworkNsxtVPC(ctx, env.client, input.Config) {
				Skip("Test requires VPC networking to create a second network")
			}

			subnetSetName := "nic-un-" + capiutil.RandomString(5)
			By("Creating a second SubnetSet")
			Eventually(func(g Gomega) {
				subnetSet, err := manifestbuilders.DHCPSubnetOrSubnetSet(manifestbuilders.SubnetOrSubnetSet{
					Kind:      utils.SubnetSetKind,
					Name:      subnetSetName,
					Namespace: input.WCPNamespaceName,
				}, true)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(env.client.Create(ctx, subnetSet)).To(Succeed())
			}, input.Config.GetIntervals("default", "wait-subnet-creation")...).Should(Succeed())
			// Register before creating the VM so LIFO cleanup removes its ports first.
			if !input.SkipCleanup {
				DeferCleanup(vmoperator.DeleteSubnetOrSubnetSetAndWait, ctx, input.Config, env.client,
					input.WCPNamespaceName, subnetSetName, utils.SubnetSetKind)
			}
			vmservice.VerifySubnetOrSubnetSetCreation(
				ctx, input.Config, env.client, input.WCPNamespaceName, subnetSetName, utils.SubnetSetKind)

			key, moRef := env.createPoweredOffVM(ctx, "nic-un-net-", 2)

			backfilled := env.waitForBackfill(ctx, key, 2)
			byName := specUnitsByName(Default, backfilled)
			units := specUnitNumbers(Default, backfilled)
			baseline := env.baselineNICs(ctx, moRef, units)
			target := nicAt(baseline, byName["eth0"])
			other := nicAt(baseline, byName["eth1"])

			By("Moving eth0 to the second SubnetSet")
			env.mutateInterfaces(ctx, key,
				func(ifaces []vmopv1.VirtualMachineNetworkInterfaceSpec) []vmopv1.VirtualMachineNetworkInterfaceSpec {
					Expect(ifaces[0].Name).To(Equal("eth0"))
					ifaces[0].Network = &vmopv1common.PartialObjectRef{
						TypeMeta: metav1.TypeMeta{
							Kind:       utils.SubnetSetKind,
							APIVersion: "crd.nsx.vmware.com/v1alpha1",
						},
						Name: subnetSetName,
					}
					return ifaces
				})

			By("Checking the hardware against the new SubnetPort and its logical switch")
			after := env.waitForNICs(ctx, moRef, func(g Gomega, nics []nicHardware) {
				g.Expect(hardwareUnitNumbers(nics)).To(Equal(units))
				var ports vpcv1alpha1.SubnetPortList
				g.Expect(env.client.List(ctx, &ports, ctrlclient.InNamespace(key.Namespace))).To(Succeed())
				i := slices.IndexFunc(ports.Items, func(port vpcv1alpha1.SubnetPort) bool {
					return port.Spec.SubnetSet == subnetSetName && metav1.IsControlledBy(&port, backfilled)
				})
				g.Expect(i).To(BeNumerically(">=", 0), "waiting for a port on %s", subnetSetName)
				port := &ports.Items[i]
				want := port.Status.NetworkInterfaceConfig.LogicalSwitchUUID
				g.Expect(want).ToNot(BeEmpty())
				g.Expect(port.Status.Attachment.ID).ToNot(BeEmpty())
				moved := nicAt(nics, target.Unit)
				g.Expect(moved.ExternalID).To(Equal(port.Status.Attachment.ID))
				g.Expect(moved.MAC).To(Equal(networkInterfaceMAC(port)))
				g.Expect(env.logicalSwitchID(ctx, g, moved)).To(Equal(want))
			})
			Expect(nicAt(after, other.Unit)).To(Equal(other), "the other card must not be touched")

			By("Verifying the spec unit numbers are unchanged and stable")
			current, err := utils.GetVirtualMachine(ctx, env.client, key.Namespace, key.Name)
			Expect(err).ToNot(HaveOccurred())
			Expect(specUnitsByName(Default, current)).To(Equal(byName))
			env.expectStable(ctx, key, moRef, after, units)

			By("Powering on and verifying status reports the unit numbers")
			vmoperator.PowerOnVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)
			env.expectStatusUnitNumbers(ctx, key, moRef, "eth0")
		})
}
