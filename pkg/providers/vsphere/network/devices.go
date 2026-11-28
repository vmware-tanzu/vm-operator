// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package network

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	netopv1alpha1 "github.com/vmware-tanzu/net-operator-api/api/v1alpha1"
	vpcv1alpha1 "github.com/vmware-tanzu/nsx-operator/pkg/apis/vpc/v1alpha1"

	ncpv1alpha1 "github.com/vmware-tanzu/vm-operator/external/ncp/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

// CreateVirtualEthernetCard creates a new VirtualEthernetCard based on the Device
// and the InterfaceSpec.
func CreateVirtualEthernetCard(
	ctx context.Context,
	dev Device,
	interfaceSpec vmopv1.VirtualMachineNetworkInterfaceSpec) (vimtypes.BaseVirtualDevice, error) {

	backing, err := dev.Backing.EthernetCardBackingInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to get Ethernet card backing info for network ID %s (%s): %w",
			dev.NetworkID, dev.Backing.Reference().Value, err)
	}

	// Build the card type the interface asks for. The names are the govmomi
	// EthernetCardTypes names. An unset or unrecognized type falls back to
	// vmxnet3, the CRD default.
	//
	// SRIOV is the exception: an SR-IOV card needs a physical function backing
	// that the interface spec cannot express, so it keeps the vmxnet3 fallback
	// until SR-IOV support lands (the SR-IOV follow-on scope in spec.md for
	// 008-nic-unit-numbers).
	var cardType string
	switch interfaceSpec.Type {
	case vmopv1.VirtualMachineNetworkInterfaceTypeE1000:
		cardType = "e1000"
	case vmopv1.VirtualMachineNetworkInterfaceTypeE1000e:
		cardType = "e1000e"
	case vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet2:
		cardType = "vmxnet2"
	case vmopv1.VirtualMachineNetworkInterfaceTypePCNet32:
		cardType = "pcnet32"
	default:
		// VMXNet3, SRIOV (see above), unset, or unrecognized.
		cardType = "vmxnet3"
	}

	ethDev, err := object.EthernetCardTypes().CreateEthernetCard(cardType, backing)
	if err != nil {
		return nil, fmt.Errorf("unable to create Ethernet card for backing %s: %w",
			dev.Backing.Reference().Value, err)
	}

	ethCard := ethDev.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard()
	ethCard.ExternalId = dev.ExternalID
	if dev.MacAddress != "" {
		ethCard.MacAddress = dev.MacAddress
		ethCard.AddressType = string(vimtypes.VirtualEthernetCardMacTypeManual)
	} else {
		ethCard.AddressType = string(vimtypes.VirtualEthernetCardMacTypeGenerated)
	}

	// TODO: interfaceSpec.VNUMANodeID, VMXNet3. We need to sort out how to deal
	// with the NetworkExtraConfig reconciler. First, during VM create, it is being
	// called before vmCreateGenConfigSpecZipNetworkInterfaces, so it won't see these
	// devices, and second it look like it depends on the DeviceKey being set, which
	// it won't be until after the device is added to the VM. For VM create, my pref
	// is to create the VM as-is instead of fixup after create. Similarly, when a NIC
	// is added to a VM, the all this should land in the same Reconfigure.

	return ethDev, nil
}

// UpdateVMClassEthCardFromDevice applies a Device to an existing Ethernet card
// from the class ConfigSpec. This is used only during VM create. The Device's
// explicit unit number, when set, wins over any class-ConfigSpec-provided
// unit number; when unset, a class-provided value is preserved as-is (the
// observed slot is recorded post-create by the schema upgrade).
func UpdateVMClassEthCardFromDevice(
	ctx context.Context,
	dev Device,
	ethCard *vimtypes.VirtualEthernetCard) error {

	backing, err := dev.Backing.EthernetCardBackingInfo(ctx)
	if err != nil {
		return fmt.Errorf("unable to get Ethernet card backing info for network ID %s (%s): %w",
			dev.NetworkID, dev.Backing.Reference().Value, err)
	}

	ethCard.Backing = backing
	ethCard.SubnetId = ""
	ethCard.ExternalId = dev.ExternalID

	if dev.MacAddress != "" {
		ethCard.MacAddress = dev.MacAddress
		ethCard.AddressType = string(vimtypes.VirtualEthernetCardMacTypeManual)
	} else { //nolint:staticcheck,revive
		// BMV: IMO this must be Generated/TypeAssigned to avoid major foot gun, but we have tests assuming
		// this is left as-is.
		// ethCard.MacAddress = ""
		// ethCard.AddressType = string(vimtypes.VirtualEthernetCardMacTypeGenerated)
	}

	// Device.UnitNumber carries the spec interface's explicit unit number and
	// is populated only when VMNetworkUnitNumbers is enabled, so this stamps
	// nothing when the feature is off.
	if dev.UnitNumber != nil {
		ethCard.GetVirtualDevice().UnitNumber = new(*dev.UnitNumber)
	}

	return nil
}

// MapEthernetDevicesToSpecIdx maps the VM's ethernet devices to the
// corresponding entry in the VM's Spec. It returns two maps:
//
//   - The first (authoritative) map is the exact-only mapping: an interface
//     carrying a unit number (when VMNetworkUnitNumbers is enabled) resolves
//     only to the device at its declared slot, and gets NO entry on a miss.
//     Anything that moves hardware or selects boot devices must use this map
//     exclusively (the boot-options reconciler does).
//
//   - The second (name-resolution) map is the authoritative map plus entries
//     for numbered interfaces that missed their exact slot, resolved through
//     the ordinary CR-based/zip fallback against leftover devices. It exists
//     only so the status path can keep labeling a Tools-reported interface
//     entry with its spec name (and keep the vnumaNodeID/vmxnet3 status
//     joins via that name; the networkextraconfig status path matches with
//     its own DefaultNICMatcher and is unaffected). A wrong entry here can
//     mislabel a status entry but can never move hardware, which is why the
//     relaxed fallback is acceptable for this map only (spec.md G13, I15).
func MapEthernetDevicesToSpecIdx(
	vmCtx pkgctx.VirtualMachineContext,
	client ctrlclient.Client,
	vmMO mo.VirtualMachine) (map[int32]int, map[int32]int) {

	if vmCtx.VM.Spec.Network == nil || vmMO.Config == nil || vmMO.Config.Hardware.Device == nil {
		return nil, nil
	}

	var (
		devices         = object.VirtualDeviceList(vmMO.Config.Hardware.Device)
		ethCards        = devices.SelectByType((*vimtypes.VirtualEthernetCard)(nil))
		interfaces      = vmCtx.VM.Spec.Network.Interfaces
		devKeyToSpecIdx = make(map[int32]int)
	)

	unitNumbersEnabled := pkgcfg.FromContext(vmCtx.Context).Features.VMNetworkUnitNumbers
	claimed := make([]bool, len(ethCards))

	// Track which spec interfaces the authoritative pass failed to map, so
	// the name-resolution pass can run the fallback for exactly those. Only
	// meaningful when unitNumbersEnabled; with the flag off both maps are
	// identical.
	authoritativeMiss := make([]bool, len(interfaces))

	// unitNumberOf is the interface's identifying unit number, or nil when it
	// is matched as un-numbered (feature off, no unit number, or an SR-IOV
	// interface, whose card is outside the unit-number band).
	unitNumberOf := func(i int) *int32 {
		return vmopv1util.NICInterfaceUnitNumber(&interfaces[i], unitNumbersEnabled)
	}

	// Pass 1: exact unit-number claim for numbered interfaces. A declared
	// unit number is the interface's identity for its device (spec.md G11):
	// on a hit the card is claimed so the fallback passes cannot reuse it;
	// on a miss the interface gets NO entry at all — it must not fall
	// through to CR-based/positional matching, because a wrong match here
	// feeds boot-order device selection (bootoptions reconciler) and could
	// point network boot at the wrong physical NIC. The miss is not
	// transient (G13): an interface added to a powered-on VM is admitted
	// with a unit number but gets no device until the next power-off, and
	// an untyped numbered interface backed by an SR-IOV card never hits, so
	// callers tolerate the absence rather than this mapping relaxing. An
	// SRIOV-typed interface is matched as un-numbered (unitNumberOf).
	if unitNumbersEnabled {
		unitToIdx := make(map[int32]int, len(ethCards))
		for i, dev := range ethCards {
			if u := dev.GetVirtualDevice().UnitNumber; u != nil {
				unitToIdx[*u] = i
			}
		}

		for i := range interfaces {
			u := unitNumberOf(i)
			if u == nil {
				continue
			}
			if j, ok := unitToIdx[*u]; ok && !claimed[j] {
				claimed[j] = true
				devKeyToSpecIdx[ethCards[j].GetVirtualDevice().Key] = i
			} else {
				authoritativeMiss[i] = true
			}
		}
	}

	if !pkgcfg.FromContext(vmCtx.Context).Features.MutableNetworks {
		if !unitNumbersEnabled {
			// For immutable, just zip these lists together. This assumes that the
			// devices are in the same order as the VM Spec.Network.Interfaces.
			for i := range min(len(ethCards), len(interfaces)) {
				devKeyToSpecIdx[ethCards[i].GetVirtualDevice().Key] = i
			}
			return devKeyToSpecIdx, devKeyToSpecIdx
		}

		// Zip the un-numbered interfaces against the remaining unclaimed
		// devices, in device order, preferring a card that matches the
		// interface's type, so an SRIOV-typed interface does not take a
		// vmxnet3 card (for example, one a numbered interface that missed
		// its slot still owns) while an SR-IOV card is available. Numbered
		// interfaces are skipped: they resolve exclusively by their declared
		// unit number above.
		zipUnclaimedEthCards(ethCards, claimed, interfaces,
			func(i int) bool { return unitNumberOf(i) == nil },
			devKeyToSpecIdx)

		// Name-resolution fallback: numbered misses zip against whatever the
		// authoritative passes left unclaimed. Labels status entries only.
		devKeyToSpecIdxForNaming := maps.Clone(devKeyToSpecIdx)
		zipUnclaimedEthCards(ethCards, claimed, interfaces,
			func(i int) bool { return authoritativeMiss[i] },
			devKeyToSpecIdxForNaming)
		return devKeyToSpecIdx, devKeyToSpecIdxForNaming
	}

	// Mutable: per-interface provider-dispatched matching for the un-numbered
	// interfaces only, consuming each matched card (numbered interfaces'
	// claims are already carved out below so the matcher cannot reuse them).
	if unitNumbersEnabled {
		remaining := make(object.VirtualDeviceList, 0, len(ethCards))
		for i, dev := range ethCards {
			if !claimed[i] {
				remaining = append(remaining, dev)
			}
		}
		ethCards = remaining
	}

	for i, interfaceSpec := range interfaces {
		if unitNumberOf(i) != nil {
			// Exact-only: claimed above, or deliberately unmapped on a miss —
			// never eligible for CR-based matching.
			continue
		}
		matchingIdx := FindMatchingEthCardForInterfaceSpec(vmCtx, client, interfaceSpec, ethCards)
		if matchingIdx >= 0 {
			devKeyToSpecIdx[ethCards[matchingIdx].GetVirtualDevice().Key] = i
			ethCards = slices.Delete(ethCards, matchingIdx, matchingIdx+1)
		}
	}

	if !unitNumbersEnabled {
		return devKeyToSpecIdx, devKeyToSpecIdx
	}

	// Name-resolution fallback: numbered misses CR-match against the devices
	// the authoritative pass left unclaimed. Labels status entries only.
	devKeyToSpecIdxForNaming := maps.Clone(devKeyToSpecIdx)
	for i, interfaceSpec := range interfaces {
		if !authoritativeMiss[i] {
			continue
		}
		matchingIdx := FindMatchingEthCardForInterfaceSpec(vmCtx, client, interfaceSpec, ethCards)
		if matchingIdx >= 0 {
			devKeyToSpecIdxForNaming[ethCards[matchingIdx].GetVirtualDevice().Key] = i
			ethCards = slices.Delete(ethCards, matchingIdx, matchingIdx+1)
		}
	}

	return devKeyToSpecIdx, devKeyToSpecIdxForNaming
}

// zipUnclaimedEthCards pairs each spec interface for which include returns
// true, in spec order, with the first unclaimed card in ethCards that its
// type prefers (see EthCardPreferredForInterfaceType), or failing that with
// the first unclaimed card of any type. Each pairing is recorded in out
// (device key to spec index) and the card is marked claimed. For untyped
// interfaces this is the plain positional zip over the unclaimed cards.
func zipUnclaimedEthCards(
	ethCards object.VirtualDeviceList,
	claimed []bool,
	interfaces []vmopv1.VirtualMachineNetworkInterfaceSpec,
	include func(specIdx int) bool,
	out map[int32]int) {

	for i := range interfaces {
		if !include(i) {
			continue
		}
		pick := -1
		for j := range ethCards {
			if claimed[j] {
				continue
			}
			if EthCardPreferredForInterfaceType(ethCards[j], interfaces[i].Type) {
				pick = j
				break
			}
			if pick < 0 {
				// First unclaimed card of any type: the fallback.
				pick = j
			}
		}
		if pick < 0 {
			break
		}
		out[ethCards[pick].GetVirtualDevice().Key] = i
		claimed[pick] = true
	}
}

// EthCardPreferredForInterfaceType reports whether a positional zip should
// prefer pairing a card with an interface of type t: an SRIOV-typed
// interface prefers an SR-IOV card, any other explicit type prefers a
// non-SR-IOV card, and an untyped interface has no preference. A preference
// only, because the type does not guarantee the card: an SRIOV-typed
// interface still gets a vmxnet3 card when no SR-IOV card is available, since
// CreateVirtualEthernetCard cannot build an SR-IOV card yet. The NIC
// unit-number backfill's zip uses the same preference, so it pairs
// interfaces with devices the way reconcile-time matching does.
func EthCardPreferredForInterfaceType(
	dev vimtypes.BaseVirtualDevice,
	t vmopv1.VirtualMachineNetworkInterfaceType) bool {

	if t == "" {
		return true
	}
	_, isSRIOV := dev.(*vimtypes.VirtualSriovEthernetCard)
	return isSRIOV == (t == vmopv1.VirtualMachineNetworkInterfaceTypeSRIOV)
}

// FindMatchingEthCardForInterfaceSpec resolves a spec interface to the index
// of its matching ethernet device in ethCards via provider-dispatched
// MAC/ExternalID/backing matching, returning -1 when no device satisfies the
// network provider's criteria. It dispatches on the configured
// NetworkProviderType: VDS, NSXT, VPC, or Named. The matcher compares the MAC
// only when the interface specifies one, the ExternalID only when non-empty,
// and the backing per provider — mirroring FindMatchingEthCard's predicate.
// Shared by the reconcile-time matching and the schema-upgrade backfill.
func FindMatchingEthCardForInterfaceSpec(
	vmCtx pkgctx.VirtualMachineContext,
	client ctrlclient.Client,
	interfaceSpec vmopv1.VirtualMachineNetworkInterfaceSpec,
	ethCards object.VirtualDeviceList) int {

	if cfg := pkgcfg.FromContext(vmCtx.Context); !cfg.Features.PerNamespaceNetworkProvider {
		if cfg.NetworkProviderType == pkgcfg.NetworkProviderTypeNamed {
			return findMatchingEthCardNamed(vmCtx, client, interfaceSpec, ethCards)
		}
	}

	if interfaceSpec.ExternalRef != nil {
		return findMatchingEthCardExternal(vmCtx, client, interfaceSpec, ethCards)
	}

	matchingIdx := -1

	// For this interface spec, try to find the Ethernet card that it most likely
	// maps to. For an added/removed/changed interface, the device might not have
	// been added yet so we have to use something derived from the interface spec
	// to match it with a present device.
	if group, err := getNetworkInterfaceAPIGroup(interfaceSpec); err == nil {
		switch group {
		case netopv1alpha1.SchemeGroupVersion.Group:
			matchingIdx = findMatchingEthCardVDS(vmCtx, client, interfaceSpec, ethCards)
		case ncpv1alpha1.SchemeGroupVersion.Group:
			matchingIdx = findMatchingEthCardNSXT(vmCtx, client, interfaceSpec, ethCards)
		case vpcv1alpha1.GroupVersion.Group:
			matchingIdx = findMatchingEthCardVPC(vmCtx, client, interfaceSpec, ethCards)
		}
	}

	return matchingIdx
}

func findMatchingEthCardVDS(
	vmCtx pkgctx.VirtualMachineContext,
	client ctrlclient.Client,
	interfaceSpec vmopv1.VirtualMachineNetworkInterfaceSpec,
	ethCards object.VirtualDeviceList) int {

	networkName := interfaceSpec.Network.Name

	netIf := &netopv1alpha1.NetworkInterface{}
	netIfKey := types.NamespacedName{
		Namespace: vmCtx.VM.Namespace,
		Name:      NetOPCRName(vmCtx.VM.Name, networkName, interfaceSpec.Name, true),
	}

	// Check if a networkIf object exists with the older (v1a1) naming convention.
	if err := client.Get(vmCtx, netIfKey, netIf); err != nil {
		if !apierrors.IsNotFound(err) {
			return -1
		}

		// If NotFound set the netIf to the new v1a2 naming convention.
		netIf.ObjectMeta = metav1.ObjectMeta{
			Name:      NetOPCRName(vmCtx.VM.Name, networkName, interfaceSpec.Name, false),
			Namespace: vmCtx.VM.Namespace,
		}

		if err := client.Get(vmCtx, ctrlclient.ObjectKeyFromObject(netIf), netIf); err != nil {
			return -1
		}
	}

	// The NetworkInterface does not have a Spec field for a MAC address, but if our
	// interface spec has one, then we would have used that to create the EthCard so
	// match on that too.
	macAddress := interfaceSpec.MACAddr

	return findMatchingEthCardNetOpNetIf(netIf, ethCards, macAddress)
}

func findMatchingEthCardExternal(
	vmCtx pkgctx.VirtualMachineContext,
	client ctrlclient.Client,
	interfaceSpec vmopv1.VirtualMachineNetworkInterfaceSpec,
	ethCards object.VirtualDeviceList) int {

	group, err := getNetworkInterfaceAPIGroup(interfaceSpec)
	if err != nil {
		return -1
	}

	obj, err := newExternalNetworkInterfaceObject(group)
	if err != nil {
		return -1
	}

	key := ctrlclient.ObjectKey{Namespace: vmCtx.VM.Namespace, Name: interfaceSpec.ExternalRef.Name}
	if err := client.Get(vmCtx, key, obj); err != nil {
		return -1
	}

	switch netIf := obj.(type) {
	case *netopv1alpha1.NetworkInterface:
		return findMatchingEthCardNetOpNetIf(netIf, ethCards, interfaceSpec.MACAddr)
	case *ncpv1alpha1.VirtualNetworkInterface:
		return findMatchingEthCardNCPNetIf(netIf, ethCards)
	case *vpcv1alpha1.SubnetPort:
		return findMatchingEthCardVPCSubnetPort(netIf, ethCards)
	}

	return -1
}

func findMatchingEthCardNetOpNetIf(
	netIf *netopv1alpha1.NetworkInterface,
	ethCards object.VirtualDeviceList,
	macAddress string) int {

	for i, dev := range ethCards {
		bEthCard, ok := dev.(vimtypes.BaseVirtualEthernetCard)
		if !ok {
			continue
		}

		// TODO: For network migration when the NetworkID is a LogicalSwitchUUID,
		// we'll need to match this like we do for NSXT/VPC.

		ethCard := bEthCard.GetVirtualEthernetCard()
		if id := netIf.Status.ExternalID; id != "" {
			if ethCard.ExternalId != id {
				continue
			}
		} else if ethCard.ExternalId != "" {
			// This Ethernet card has an external ID but the network interface CR does
			// not. In VDS, the external ID is only set on newly created interface CRs so
			// don't continue trying to match.
			continue
		}

		if macAddress != "" {
			if !strings.EqualFold(macAddress, ethCard.MacAddress) {
				continue
			}
		}

		switch b := ethCard.Backing.(type) {
		case *vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo:
			if b.Port.PortgroupKey == netIf.Status.NetworkID {
				return i
			}
		case *vimtypes.VirtualEthernetCardNetworkBackingInfo:
			// The server resolves and reports back the Network MoRef for a
			// standard portgroup backing even though it is not required
			// when configuring the device.
			if b.Network != nil && b.Network.Value == netIf.Status.NetworkID {
				return i
			}
		}
	}

	return -1
}

func findMatchingEthCardNSXT(
	vmCtx pkgctx.VirtualMachineContext,
	client ctrlclient.Client,
	interfaceSpec vmopv1.VirtualMachineNetworkInterfaceSpec,
	ethCards object.VirtualDeviceList) int {

	networkName := interfaceSpec.Network.Name

	vnetIf := &ncpv1alpha1.VirtualNetworkInterface{}
	vnetIfKey := types.NamespacedName{
		Namespace: vmCtx.VM.Namespace,
		Name:      NCPCRName(vmCtx.VM.Name, networkName, interfaceSpec.Name, true),
	}

	// Check if a networkIf object exists with the older (v1a1) naming convention.
	if err := client.Get(vmCtx, vnetIfKey, vnetIf); err != nil {
		if !apierrors.IsNotFound(err) {
			return -1
		}

		// If NotFound set the vnetIf to use the new v1a2 naming convention.
		vnetIf.ObjectMeta = metav1.ObjectMeta{
			Name:      NCPCRName(vmCtx.VM.Name, networkName, interfaceSpec.Name, false),
			Namespace: vmCtx.VM.Namespace,
		}

		if err := client.Get(vmCtx, ctrlclient.ObjectKeyFromObject(vnetIf), vnetIf); err != nil {
			return -1
		}
	}

	return findMatchingEthCardNCPNetIf(vnetIf, ethCards)
}

func findMatchingEthCardNCPNetIf(
	netIf *ncpv1alpha1.VirtualNetworkInterface,
	ethCards object.VirtualDeviceList) int {

	for i, dev := range ethCards {
		bEthCard, ok := dev.(vimtypes.BaseVirtualEthernetCard)
		if !ok {
			continue
		}

		ethCard := bEthCard.GetVirtualEthernetCard()
		if ethCard.ExternalId == netIf.Status.InterfaceID &&
			strings.EqualFold(ethCard.MacAddress, netIf.Status.MacAddress) {
			return i
		}
	}

	return -1
}

func findMatchingEthCardVPC(
	vmCtx pkgctx.VirtualMachineContext,
	client ctrlclient.Client,
	interfaceSpec vmopv1.VirtualMachineNetworkInterfaceSpec,
	ethCards object.VirtualDeviceList) int {

	subnetPort := &vpcv1alpha1.SubnetPort{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: vmCtx.VM.Namespace,
			Name:      VPCCRName(vmCtx.VM.Name, interfaceSpec.Network.Name, interfaceSpec.Name),
		},
	}

	if err := client.Get(vmCtx, ctrlclient.ObjectKeyFromObject(subnetPort), subnetPort); err != nil {
		return -1
	}

	return findMatchingEthCardVPCSubnetPort(subnetPort, ethCards)
}

func findMatchingEthCardVPCSubnetPort(
	subnetPort *vpcv1alpha1.SubnetPort,
	ethCards object.VirtualDeviceList) int {

	for i, dev := range ethCards {
		bEthCard, ok := dev.(vimtypes.BaseVirtualEthernetCard)
		if !ok {
			continue
		}

		ethCard := bEthCard.GetVirtualEthernetCard()

		macAddress := subnetPort.Status.NetworkInterfaceConfig.MACAddress
		if macAddress == vpcIgnoreMacAddr {
			macAddress = ""
		}

		if macAddress != "" {
			if !strings.EqualFold(macAddress, ethCard.MacAddress) {
				continue
			}
		}

		// TODO: Relax this to check during VPC backup/restore.
		if ethCard.ExternalId == subnetPort.Status.Attachment.ID {
			return i
		}
	}

	return -1
}

func findMatchingEthCardNamed(
	_ pkgctx.VirtualMachineContext,
	_ ctrlclient.Client,
	interfaceSpec vmopv1.VirtualMachineNetworkInterfaceSpec,
	ethCards object.VirtualDeviceList) int {

	if interfaceSpec.Network == nil || interfaceSpec.Network.Name == "" {
		return -1
	}

	for i, dev := range ethCards {
		bEthCard, ok := dev.(vimtypes.BaseVirtualEthernetCard)
		if !ok {
			continue
		}

		if mac := interfaceSpec.MACAddr; mac != "" {
			if !strings.EqualFold(mac, bEthCard.GetVirtualEthernetCard().MacAddress) {
				continue
			}
		}

		network, ok := dev.GetVirtualDevice().Backing.(*vimtypes.VirtualEthernetCardNetworkBackingInfo)
		if ok && network.DeviceName == interfaceSpec.Network.Name {
			return i
		}
	}

	return -1
}
