// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/property"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vpcv1alpha1 "github.com/vmware-tanzu/nsx-operator/pkg/apis/vpc/v1alpha1"

	vmopv1a2 "github.com/vmware-tanzu/vm-operator/api/v1alpha2"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	"github.com/vmware-tanzu/vm-operator/pkg/config/capabilities"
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

// VMNICUnitNumbersSpecInput is the input for the NIC unit number E2E spec.
type VMNICUnitNumbersSpecInput struct {
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	Config           *e2eConfig.E2EConfig
	ArtifactFolder   string
	WCPNamespaceName string
}

// VMNICUnitNumbersSpec exercises spec.network.interfaces[].unitNumber across
// VM creation, the schema-upgrade backfill that runs after the VM is created,
// and the admission-time assignment for interfaces added afterwards.
//
// It also covers reconcile matching devices by unit number only (reorder,
// removal, renumbering, explicit values), status reporting, and updates from
// older API versions.
//
// The ExtraConfig reorder case also requires support for classless VMs.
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
			capabilities.CapabilityKeyVMServiceNetworkInterfaceUnitNumbers)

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
			vm := env.waitForBackfill(ctx, key, 1)
			units := sortedUnitNumbers(specUnitNumbersByName(Default, vm))
			expectValidUnitNumbers(units)

			By("Verifying the backfilled value is the unit number of the Ethernet card")
			env.waitForNICsAtUnits(ctx, moRef, units)
		})

	It("backfills unique unit numbers that match the devices for a VM with multiple interfaces",
		Label("core-functional", "experimental"), func() {
			key, moRef := env.createPoweredOffVM(ctx, "nic-un-multi-", 3)
			vm := env.waitForBackfill(ctx, key, 3)
			units := sortedUnitNumbers(specUnitNumbersByName(Default, vm))
			expectValidUnitNumbers(units)

			By("Verifying the set of backfilled values matches the Ethernet cards")
			env.waitForNICsAtUnits(ctx, moRef, units)
		})

	It("assigns the next free unit number to an interface added after the backfill",
		Label("core-functional", "experimental"), func() {
			key, moRef := env.createPoweredOffVM(ctx, "nic-un-add-", 2)

			// The backfill must have completed first: until then, changes to
			// spec.network.interfaces are rejected.
			vm := env.waitForBackfill(ctx, key, 2)
			wantByName := specUnitNumbersByName(Default, vm)
			before := sortedUnitNumbers(wantByName)
			expectValidUnitNumbers(before)

			By("Appending an interface without a unit number")
			vm = env.patchNetwork(ctx, key, appendUnnumberedNIC)

			By("Verifying admission assigned the lowest free unit number")
			wantNext := lowestFreeNICUnitNumber(before)
			Expect(vm.Spec.Network.Interfaces).To(HaveLen(3))
			Expect(vm.Spec.Network.Interfaces[2].UnitNumber).To(HaveValue(Equal(wantNext)))

			By("Verifying the existing interfaces kept their unit numbers")
			current := env.getVM(ctx, Default, key)
			wantByName["ethadded"] = wantNext
			Expect(specUnitNumbersByName(Default, current)).To(Equal(wantByName))

			By("Waiting for the new Ethernet card at the assigned unit")
			env.waitForNICsAtUnits(ctx, moRef, sortedUnitNumbers(wantByName))
		})

	It("keeps unit numbers and devices stable across reconciles and a power cycle",
		Label("extended-functional", "experimental"), func() {
			key, moRef := env.createPoweredOffVM(ctx, "nic-un-stable-", 2)
			vm := env.waitForBackfill(ctx, key, 2)
			units := sortedUnitNumbers(specUnitNumbersByName(Default, vm))
			expectValidUnitNumbers(units)

			baseline := env.waitForNICsAtUnits(ctx, moRef, units)

			By("Verifying nothing changes across reconciles of the powered off VM")
			env.expectStable(ctx, key, moRef, baseline, units)

			By("Powering on the VM")
			vmoperator.PowerOnVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)
			env.expectStable(ctx, key, moRef, baseline, units)
			env.expectStatusUnitNumbers(ctx, key, moRef)

			By("Power cycling the VM")
			vmoperator.PowerCycleVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)

			By("Verifying nothing changes after the power cycle")
			env.expectStable(ctx, key, moRef, baseline, units)
			env.expectStatusUnitNumbers(ctx, key, moRef)

			By("Verifying the interface type is still in the spec")
			vm = env.getVM(ctx, Default, key)
			for _, iface := range vm.Spec.Network.Interfaces {
				Expect(iface.Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3),
					"interface %s lost its type", iface.Name)
			}
		})

	It("keeps each interface on its own device and ExtraConfig when the interfaces are reordered",
		Label("core-functional", "experimental"), func() {
			skipper.SkipUnlessSupervisorCapabilityEnabled(
				input.Config.SupervisorCapabilities, capabilities.CapabilityKeyVMServiceClasslessVM)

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
					CoalescingScheme: new(vmopv1.CoalescingSchemeAdapt),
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
						CoalescingScheme: new(vmopv1.CoalescingSchemeDisabled),
					},
				},
				vmopv1.VirtualMachineNetworkInterfaceSpec{
					Name: "eth2",
					Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
					VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
						CoalescingScheme: new(vmopv1.CoalescingSchemeStatic),
						CoalescingParams: new(params32),
					},
				})
			vmoperator.CreateVirtualMachine(ctx, input.Config, input.ClusterProxy, vm, false)
			vmoperator.WaitForVirtualMachineConditionCreated(ctx, input.Config, env.client, vm.Namespace, vm.Name)
			moRef := vmoperator.WaitForVirtualMachineMoRef(ctx, input.Config, env.client, vm.Namespace, vm.Name)
			key := ctrlclient.ObjectKeyFromObject(vm)

			backfilled := env.waitForBackfill(ctx, key, 3)
			byName := specUnitNumbersByName(Default, backfilled)
			units := sortedUnitNumbers(byName)
			baseline := env.waitForNICsAtUnits(ctx, moRef, units)

			By("Waiting for the per-NIC ExtraConfig to be applied to the powered off VM")
			want := map[string]string{}
			for name, scheme := range map[string]string{"eth0": "adapt", "eth1": "disabled", "eth2": "static"} {
				index := nicAt(Default, baseline, byName[name]).Key - vmopv1util.EthernetDeviceKeyBase
				want[fmt.Sprintf("ethernet%d.coalescingScheme", index)] = scheme
			}
			staticIndex := nicAt(Default, baseline, byName["eth2"]).Key - vmopv1util.EthernetDeviceKeyBase
			paramsKey := fmt.Sprintf("ethernet%d.coalescingParams", staticIndex)
			want[paramsKey] = params32
			env.expectCoalescing(ctx, moRef, want)

			By("Swapping eth1 and eth2 in the interface list")
			admitted := env.patchNetwork(ctx, key, func(network *vmopv1.VirtualMachineNetworkSpec) {
				ifaces := network.Interfaces
				if ifaces[1].Name == "eth2" {
					return
				}
				Expect(ifaces[1].Name).To(Equal("eth1"))
				Expect(ifaces[2].Name).To(Equal("eth2"))
				ifaces[1], ifaces[2] = ifaces[2], ifaces[1]
			})
			Expect(admitted.Spec.Network.Interfaces[1].Name).To(Equal("eth2"))
			Expect(specUnitNumbersByName(Default, admitted)).To(Equal(byName),
				"unit numbers must move with their interfaces")

			By("Verifying no device is replaced and no ExtraConfig moves")
			env.expectStable(ctx, key, moRef, baseline, units)
			env.expectCoalescing(ctx, moRef, want)

			By("Changing eth2 after the swap and waiting for its original card to reflect the change")
			env.patchNetwork(ctx, key, func(network *vmopv1.VirtualMachineNetworkSpec) {
				ifaces := network.Interfaces
				Expect(ifaces[1].Name).To(Equal("eth2"))
				ifaces[1].VMXNet3.CoalescingParams = new("16")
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
			key, moRef := env.createPoweredOffVM(ctx, "nic-un-remove-", 3)
			backfilled := env.waitForBackfill(ctx, key, 3)
			byName := specUnitNumbersByName(Default, backfilled)
			units := sortedUnitNumbers(byName)
			baseline := env.waitForNICsAtUnits(ctx, moRef, units)

			// Removing the first interface, not the last, is what tells unit
			// number matching from positional matching: by position, eth1 and
			// eth2 would shift onto the cards of eth0 and eth1.
			By("Removing eth0 from the spec")
			removed := nicAt(Default, baseline, byName["eth0"])
			admitted := env.patchNetwork(ctx, key, func(network *vmopv1.VirtualMachineNetworkSpec) {
				ifaces := network.Interfaces
				if ifaces[0].Name == "eth0" {
					network.Interfaces = ifaces[1:]
				}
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
				Expect(nicAt(Default, after, byName[name])).To(Equal(nicAt(Default, baseline, byName[name])),
					"interface %s changed device", name)
			}
			current := env.getVM(ctx, Default, key)
			Expect(specUnitNumbersByName(Default, current)).To(Equal(
				map[string]int32{"eth1": byName["eth1"], "eth2": byName["eth2"]}))
			env.expectStable(ctx, key, moRef, after, remaining)

			By("Verifying the next interface uses the lowest free slot")
			wantNext := lowestFreeNICUnitNumber(remaining)
			admitted = env.patchNetwork(ctx, key, appendUnnumberedNIC)
			Expect(admitted.Spec.Network.Interfaces).To(HaveLen(3))
			Expect(admitted.Spec.Network.Interfaces[2].UnitNumber).To(HaveValue(Equal(wantNext)))
			env.waitForNICs(ctx, moRef, func(g Gomega, nics []nicHardware) {
				g.Expect(nics).To(HaveLen(3))
				for _, survivor := range after {
					g.Expect(nics).To(ContainElement(survivor), "surviving NIC at unit %d changed", survivor.Unit)
				}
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

			byName := specUnitNumbersByName(Default, vm)
			Expect(byName["eth0"]).To(Equal(int32(16)))
			Expect(byName["eth2"]).To(Equal(int32(9)))
			units := sortedUnitNumbers(byName)
			expectValidUnitNumbers(units)

			By("Verifying the cards sit at the spec unit numbers")
			baseline := env.waitForNICsAtUnits(ctx, moRef, units)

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
				env.expectGuestAddresses(ctx, key, byName)
			}
		})

	It("places interfaces added later at their explicit and assigned unit numbers",
		Label("core-functional", "experimental"), func() {
			key, moRef := env.createPoweredOffVM(ctx, "nic-un-add2-", 2)
			vm := env.waitForBackfill(ctx, key, 2)
			before := sortedUnitNumbers(specUnitNumbersByName(Default, vm))
			baseline := env.waitForNICsAtUnits(ctx, moRef, before)

			const explicit int32 = 14
			Expect(before).ToNot(ContainElement(explicit))
			wantAssigned := lowestFreeNICUnitNumber(before)

			By("Appending one interface with an explicit unit number and one without")
			admitted := env.patchNetwork(ctx, key, func(network *vmopv1.VirtualMachineNetworkSpec) {
				ifaces := network.Interfaces
				if len(ifaces) == 4 {
					return
				}
				for i, u := range []*int32{new(explicit), nil} {
					added := ifaces[0].DeepCopy()
					added.Name = fmt.Sprintf("ethadded%d", i)
					added.UnitNumber = u
					added.MACAddr = ""
					network.Interfaces = append(network.Interfaces, *added)
				}
			})
			Expect(admitted.Spec.Network.Interfaces).To(HaveLen(4))
			Expect(admitted.Spec.Network.Interfaces[2].UnitNumber).To(HaveValue(Equal(explicit)))
			Expect(admitted.Spec.Network.Interfaces[3].UnitNumber).To(HaveValue(Equal(wantAssigned)))

			By("Waiting for the new cards at exactly those unit numbers")
			want := append(slices.Clone(before), explicit, wantAssigned)
			slices.Sort(want)
			after := env.waitForNICsAtUnits(ctx, moRef, want)

			By("Verifying the original cards were not touched")
			for _, n := range baseline {
				Expect(nicAt(Default, after, n.Unit)).To(Equal(n))
			}
			env.expectStable(ctx, key, moRef, after, want)
		})

	It("replaces the device when the unit number of an interface changes",
		Label("extended-functional", "experimental"), func() {
			key, moRef := env.createPoweredOffVM(ctx, "nic-un-renumber-", 2)
			backfilled := env.waitForBackfill(ctx, key, 2)
			byName := specUnitNumbersByName(Default, backfilled)
			units := sortedUnitNumbers(byName)
			baseline := env.waitForNICsAtUnits(ctx, moRef, units)
			target := nicAt(Default, baseline, byName["eth0"])
			other := nicAt(Default, baseline, byName["eth1"])

			newUnit := highestFreeNICUnitNumber(units)
			By(fmt.Sprintf("Changing the unit number of eth0 from %d to %d", target.Unit, newUnit))
			env.patchNetwork(ctx, key, func(network *vmopv1.VirtualMachineNetworkSpec) {
				ifaces := network.Interfaces
				Expect(ifaces[0].Name).To(Equal("eth0"))
				ifaces[0].UnitNumber = new(newUnit)
			})

			By("Waiting for the old card to be replaced by one at the new unit number")
			newUnits := []int32{byName["eth1"], newUnit}
			slices.Sort(newUnits)
			after := env.waitForNICs(ctx, moRef, func(g Gomega, nics []nicHardware) {
				g.Expect(hardwareUnitNumbers(nics)).To(Equal(newUnits))
				g.Expect(hasNICKey(nics, target.Key)).To(BeFalse(), "the old card is still there")
			})
			replacement := nicAt(Default, after, newUnit)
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
			Expect(nicAt(Default, after, other.Unit)).To(Equal(other), "the other card must not be touched")

			current := env.getVM(ctx, Default, key)
			Expect(specUnitNumbersByName(Default, current)).To(Equal(
				map[string]int32{"eth0": newUnit, "eth1": byName["eth1"]}))
			env.expectStable(ctx, key, moRef, after, newUnits)

			By("Powering on and verifying status reports the new unit number")
			vmoperator.PowerOnVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)
			env.expectStatusUnitNumbers(ctx, key, moRef, "eth0")

			By("Verifying a unit number cannot be changed while the VM is powered on")
			another := highestFreeNICUnitNumber(newUnits)
			err := vmoperator.PatchVirtualMachineWithRetry(ctx, env.client, key.Namespace, key.Name,
				func(vm *vmopv1.VirtualMachine) error {
					vm.Spec.Network.Interfaces[0].UnitNumber = new(another)
					return nil
				}, ctrlclient.MergeFromWithOptimisticLock{})
			Expect(err).To(HaveOccurred())
			Expect(apierrors.IsInvalid(err) || apierrors.IsForbidden(err)).To(BeTrue(),
				"expected an admission rejection, got: %v", err)
			Expect(err.Error()).To(ContainSubstring("unitNumber"))
		})

	It("keeps pinned MACs and external IDs with their interfaces when occupied units are exchanged",
		Label("extended-functional", "experimental"), func() {
			if framework.NetworkTopologyIs(input.Config.InfraConfig.NetworkingTopology, consts.VDS) {
				Skip("Exchanging occupied slots requires distinguishable provider-pinned NIC identities")
			}

			key, moRef := env.createPoweredOffVM(ctx, "nic-un-swap-", 2)
			vm := env.waitForBackfill(ctx, key, 2)
			byName := specUnitNumbersByName(Default, vm)
			units := sortedUnitNumbers(byName)
			baseline := env.waitForNICsAtUnits(ctx, moRef, units)
			for _, card := range baseline {
				Expect(card.AddressType).To(Equal(string(vimtypes.VirtualEthernetCardMacTypeManual)))
				Expect(card.ExternalID).ToNot(BeEmpty())
			}
			Expect(baseline[0].MAC).ToNot(Equal(baseline[1].MAC))
			Expect(baseline[0].ExternalID).ToNot(Equal(baseline[1].ExternalID))

			By("Exchanging both unit numbers in one update")
			admitted := env.patchNetwork(ctx, key, func(network *vmopv1.VirtualMachineNetworkSpec) {
				ifaces := network.Interfaces
				ifaces[0].UnitNumber = new(byName["eth1"])
				ifaces[1].UnitNumber = new(byName["eth0"])
			})
			swapped := map[string]int32{"eth0": byName["eth1"], "eth1": byName["eth0"]}
			Expect(specUnitNumbersByName(Default, admitted)).To(Equal(swapped))
			after := env.waitForNICs(ctx, moRef, func(g Gomega, nics []nicHardware) {
				g.Expect(hardwareUnitNumbers(nics)).To(Equal(units))
				for name, unit := range swapped {
					before := nicAt(Default, baseline, byName[name])
					now := nicAt(g, nics, unit)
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
			byName := specUnitNumbersByName(Default, backfilled)
			units := sortedUnitNumbers(byName)
			baseline := env.waitForNICsAtUnits(ctx, moRef, units)

			By("Updating an unrelated field as a v1alpha2 client")
			// A full Update, not a Patch: only a PUT of the older object sends the
			// whole spec through the conversion chain and could drop unitNumber.
			const label = "e2e.vmoperator.vmware.com/legacy-client"
			Eventually(func(g Gomega) {
				old := &vmopv1a2.VirtualMachine{}
				g.Expect(env.client.Get(ctx, key, old)).To(Succeed(), "get v1alpha2 VM %s", key)
				if old.Labels == nil {
					old.Labels = map[string]string{}
				}
				old.Labels[label] = "true"
				g.Expect(env.client.Update(ctx, old)).To(Succeed(), "update v1alpha2 VM %s", key)
			}, input.Config.GetIntervals("default", "wait-virtual-machine-resize")...).Should(Succeed())

			By("Reading the VM back as v1alpha6")
			current := env.getVM(ctx, Default, key)
			Expect(current.Labels).To(HaveKeyWithValue(label, "true"))
			Expect(byName).To(Equal(map[string]int32{"eth0": 16, "eth1": 12}))
			Expect(specUnitNumbersByName(Default, current)).To(Equal(byName))
			env.expectStable(ctx, key, moRef, baseline, units)
		})

	It("adds an interface to a powered on VM only after the next power cycle",
		Label("extended-functional", "experimental"), func() {
			key, moRef := env.createPoweredOffVM(ctx, "nic-un-hotadd-", 2)
			vm := env.waitForBackfill(ctx, key, 2)
			before := sortedUnitNumbers(specUnitNumbersByName(Default, vm))
			baseline := env.waitForNICsAtUnits(ctx, moRef, before)
			vmoperator.PowerOnVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)

			env.expectStatusUnitNumbers(ctx, key, moRef, "eth0", "eth1")

			By("Appending an interface without a unit number to the powered on VM")
			wantAssigned := lowestFreeNICUnitNumber(before)
			admitted := env.patchNetwork(ctx, key, appendUnnumberedNIC)
			Expect(admitted.Spec.Network.Interfaces).To(HaveLen(3))
			Expect(admitted.Spec.Network.Interfaces[2].UnitNumber).To(HaveValue(Equal(wantAssigned)))

			By("Verifying the card is not created while the VM is powered on")
			withAssigned := append(slices.Clone(before), wantAssigned)
			slices.Sort(withAssigned)
			env.expectStable(ctx, key, moRef, baseline, withAssigned, "ethadded")

			By("Power cycling the VM")
			vmoperator.PowerCycleVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)

			By("Verifying the card now exists at the assigned unit number")
			after := env.waitForNICsAtUnits(ctx, moRef, withAssigned)
			for _, n := range baseline {
				Expect(nicAt(Default, after, n.Unit)).To(Equal(n), "an original card changed")
			}
			env.expectStatusUnitNumbers(ctx, key, moRef, "eth0", "eth1", "ethadded")
		})

	It("keeps a set interface type and backfills a missing one with unit numbers enabled",
		Label("core-functional", "experimental"), func() {
			// Runs with Classless on or off: the unit-number backfill records
			// the type of each untyped interface's card on its own.
			key, _ := env.createPoweredOffVMWithInterfaces(ctx, "nic-un-type-",
				[]vmopv1.VirtualMachineNetworkInterfaceSpec{
					{Name: "eth0", Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3},
					{Name: "eth1"},
				})

			By("Verifying eth0 kept its type and eth1 got the type of its card")
			vm := env.waitForBackfill(ctx, key, 2)
			for _, iface := range vm.Spec.Network.Interfaces {
				Expect(iface.Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3),
					"type of %s was pruned, changed or not backfilled", iface.Name)
			}
		})

	It("reconfigures the card at the same unit number when the network of a powered off VM changes",
		Label("extended-functional", "experimental"), func() {
			// Only VPC has a second network that a test can create from the
			// namespace (a SubnetSet). VDS would need a pre-provisioned one.
			if !framework.NetworkTopologyIs(input.Config.InfraConfig.NetworkingTopology, consts.NSX) {
				Skip("Test requires VPC networking to create a second network")
			}
			skipper.SkipUnlessNetworkingIsVPC(ctx, env.client, input.Config)

			subnetSetName := "nic-un-" + capiutil.RandomString(5)
			By("Creating a second SubnetSet")
			Eventually(func(g Gomega) {
				subnetSet, err := manifestbuilders.DHCPSubnetOrSubnetSet(manifestbuilders.SubnetOrSubnetSet{
					Kind:      utils.SubnetSetKind,
					Name:      subnetSetName,
					Namespace: input.WCPNamespaceName,
				}, true)
				g.Expect(err).ToNot(HaveOccurred(), "build SubnetSet %s", subnetSetName)
				g.Expect(env.client.Create(ctx, subnetSet)).To(Succeed(), "create SubnetSet %s", subnetSetName)
			}, input.Config.GetIntervals("default", "wait-subnet-creation")...).Should(Succeed())
			// Register before creating the VM so LIFO cleanup removes its ports first.
			DeferCleanup(vmoperator.DeleteSubnetOrSubnetSetAndWait, ctx, input.Config, env.client,
				input.WCPNamespaceName, subnetSetName, utils.SubnetSetKind)
			vmservice.VerifySubnetOrSubnetSetCreation(
				ctx, input.Config, env.client, input.WCPNamespaceName, subnetSetName, utils.SubnetSetKind)

			key, moRef := env.createPoweredOffVM(ctx, "nic-un-net-", 2)

			backfilled := env.waitForBackfill(ctx, key, 2)
			byName := specUnitNumbersByName(Default, backfilled)
			units := sortedUnitNumbers(byName)
			baseline := env.waitForNICsAtUnits(ctx, moRef, units)
			target := nicAt(Default, baseline, byName["eth0"])
			other := nicAt(Default, baseline, byName["eth1"])

			By("Moving eth0 to the second SubnetSet")
			env.patchNetwork(ctx, key, func(network *vmopv1.VirtualMachineNetworkSpec) {
				ifaces := network.Interfaces
				Expect(ifaces[0].Name).To(Equal("eth0"))
				ifaces[0].Network = &vmopv1common.PartialObjectRef{
					TypeMeta: metav1.TypeMeta{
						Kind:       utils.SubnetSetKind,
						APIVersion: "crd.nsx.vmware.com/v1alpha1",
					},
					Name: subnetSetName,
				}
			})

			By("Checking the hardware against the new SubnetPort and its logical switch")
			after := env.waitForNICs(ctx, moRef, func(g Gomega, nics []nicHardware) {
				g.Expect(hardwareUnitNumbers(nics)).To(Equal(units))
				var ports vpcv1alpha1.SubnetPortList
				g.Expect(env.client.List(ctx, &ports, ctrlclient.InNamespace(key.Namespace))).To(Succeed(),
					"list SubnetPorts for VM %s", key)
				i := slices.IndexFunc(ports.Items, func(port vpcv1alpha1.SubnetPort) bool {
					return port.Spec.SubnetSet == subnetSetName && metav1.IsControlledBy(&port, backfilled)
				})
				g.Expect(i).To(BeNumerically(">=", 0), "waiting for a port on %s", subnetSetName)
				port := &ports.Items[i]
				want := port.Status.NetworkInterfaceConfig.LogicalSwitchUUID
				g.Expect(want).ToNot(BeEmpty())
				g.Expect(port.Status.Attachment.ID).ToNot(BeEmpty())
				moved := nicAt(g, nics, target.Unit)
				g.Expect(moved.ExternalID).To(Equal(port.Status.Attachment.ID))
				g.Expect(moved.MAC).To(Equal(networkInterfaceMAC(port)))
				g.Expect(env.logicalSwitchID(ctx, g, moved)).To(Equal(want))
			})
			Expect(nicAt(Default, after, other.Unit)).To(Equal(other), "the other card must not be touched")

			By("Verifying the spec unit numbers are unchanged and stable")
			current := env.getVM(ctx, Default, key)
			Expect(specUnitNumbersByName(Default, current)).To(Equal(byName))
			env.expectStable(ctx, key, moRef, after, units)

			By("Powering on and verifying status reports the unit numbers")
			vmoperator.PowerOnVirtualMachineAndWait(ctx, input.Config, env.client, key.Namespace, key.Name)
			env.expectStatusUnitNumbers(ctx, key, moRef, "eth0")
		})
}
