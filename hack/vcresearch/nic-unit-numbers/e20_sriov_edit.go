// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/vmware/govmomi/object"
	vimtypes "github.com/vmware/govmomi/vim25/types"
)

// E20, E21, and E22 answer open questions of .sdd/specs/028-sriov-nic, not of
// 008-nic-unit-numbers. They share E14's flags and helpers.

// automaticPF asks vSphere to select the physical function.
const automaticPF = "Automatic-0000:00:00.0"

// sriovNetworkFor resolves -sriov-network.
func (r *runner) sriovNetworkFor(ctx context.Context) (object.NetworkReference, error) {
	net, err := r.finder.Network(ctx, r.cfg.sriovNetwork)
	if err != nil {
		return nil, fmt.Errorf("failed to find SR-IOV network %q: %w", r.cfg.sriovNetwork, err)
	}

	return net, nil
}

// createSriovVM creates a VM with the given cards and records the step. It
// returns nil when the create failed; the failure is already recorded.
func (r *runner) createSriovVM(
	ctx context.Context,
	res *result,
	name string,
	cards ...vimtypes.BaseVirtualDevice) (*object.VirtualMachine, []deviceInfo) {

	spec := r.sriovConfigSpec(r.vmName(res.ID, ""))
	spec.DeviceChange = addSpec(cards...)

	s := step{Name: name, Requested: requestedFrom(spec.DeviceChange)}

	vm, err := r.createVM(ctx, spec)
	if err != nil {
		s.Err = err.Error()
		s.Faults = captureFaults(err)
		res.Steps = append(res.Steps, s)
		res.findf("%s FAILED: %v — `%s`.", name, faultTypes(s), err)

		return nil, nil
	}

	r.observeSriovStep(ctx, vm, &s)
	res.Steps = append(res.Steps, s)

	return vm, s.Observed
}

// sriovPower changes the power state and records the step. It reports whether
// the change succeeded.
func (r *runner) sriovPower(
	ctx context.Context,
	res *result,
	vm *object.VirtualMachine,
	on bool,
	name string) ([]deviceInfo, bool) {

	s := step{Name: name}

	err := r.powerState(ctx, vm, on)
	if err != nil {
		s.Err = err.Error()
		s.Faults = captureFaults(err)
	}

	r.observeSriovStep(ctx, vm, &s)
	res.Steps = append(res.Steps, s)

	if err != nil {
		res.findf("%s FAILED: %v — `%s`.", name, faultTypes(s), err)

		return s.Observed, false
	}

	return s.Observed, true
}

// editEthCards re-reads the VM's ethernet cards, applies mutate to each one,
// and sends an Edit for each card for which mutate returns true. Editing the
// live device is what the operator does.
func (r *runner) editEthCards(
	ctx context.Context,
	res *result,
	vm *object.VirtualMachine,
	name string,
	mutate func(vimtypes.BaseVirtualDevice) bool) ([]deviceInfo, bool) {

	devices, err := r.hardware(ctx, vm)
	if err != nil {
		res.findf("%s: failed to read the live cards: %v", name, err)

		return nil, false
	}

	var changes []vimtypes.BaseVirtualDeviceConfigSpec

	for _, d := range devices.SelectByType((*vimtypes.VirtualEthernetCard)(nil)) {
		if mutate(d) {
			changes = append(changes, &vimtypes.VirtualDeviceConfigSpec{
				Operation: vimtypes.VirtualDeviceConfigSpecOperationEdit,
				Device:    d,
			})
		}
	}

	if len(changes) == 0 {
		res.findf("%s: no card to edit.", name)

		return nil, false
	}

	s := r.sriovReconfigure(ctx, vm, name, changes)
	res.Steps = append(res.Steps, s)

	if s.Err != "" {
		res.findf("%s: REJECTED %v — `%s`.", name, faultTypes(s), s.Err)

		return s.Observed, false
	}

	return s.Observed, true
}

// setPF points an SR-IOV card at pf. The VF is dropped so that vSphere selects
// a new one. It returns false for any other card.
func setPF(dev vimtypes.BaseVirtualDevice, pf vimtypes.VirtualPCIPassthroughDeviceBackingInfo) bool {
	card, ok := dev.(*vimtypes.VirtualSriovEthernetCard)
	if !ok {
		return false
	}

	card.SriovBacking = &vimtypes.VirtualSriovEthernetCardSriovBackingInfo{
		PhysicalFunctionBacking: &pf,
	}

	return true
}

// runE20 asks whether vSphere keeps the external ID of an SR-IOV card. The
// operator matches a live card to an interface by external ID, so if vSphere
// clears it, the operator sees a difference on every powered-off reconcile. A
// vmxnet3 card on the same network is the control: a result is specific to
// SR-IOV only when the control keeps its ID.
//
// The outcome can depend on the network type, so run it once per type.
func (r *runner) runE20(ctx context.Context) *result {
	res := &result{
		ID:        e20SRIOVExternalID,
		Title:     "SR-IOV ethernet cards: is the external ID kept?",
		Questions: []string{"028-sriov-nic Q7"},
		Status:    statusRecorded,
	}

	if r.cfg.sriovNetwork == "" {
		return res.skip("no -sriov-network supplied")
	}

	net, err := r.sriovNetworkFor(ctx)
	if err != nil {
		return res.fail(err)
	}

	backing, note, _, err := r.sriovBacking(ctx)
	if err != nil {
		return res.fail(err)
	}

	res.findf("%s", note)

	sc := &sriovCtx{net: net, backing: backing}

	control, err := r.newEthCard(ctx, net, nil)
	if err != nil {
		return res.fail(err)
	}

	control.GetVirtualDevice().Key = sc.key()

	sriov, err := r.newSriovCard(ctx, sc, nil)
	if err != nil {
		return res.fail(err)
	}

	want := map[bool]string{}

	// assign gives a card a new external ID and remembers it by card kind.
	assign := func(dev vimtypes.BaseVirtualDevice) bool {
		card, ok := dev.(vimtypes.BaseVirtualEthernetCard)
		if !ok {
			return false
		}

		id := uuid.NewString()
		card.GetVirtualEthernetCard().ExternalId = id
		want[typeName(dev) == sriovKind] = id

		return true
	}

	assign(control)
	assign(sriov)

	vm, observed := r.createSriovVM(ctx, res,
		"CreateVM with an external ID on a vmxnet3 and an SR-IOV card", control, sriov)
	if vm == nil {
		return res
	}

	res.judgeExternalIDs("After CreateVM", want, observed)

	observed, ok := r.editEthCards(ctx, res, vm, "Edit both cards to a new external ID", assign)
	if ok {
		res.judgeExternalIDs("After the edit", want, observed)
	} else {
		// The IDs in want were not applied, so a later comparison would
		// report a false difference.
		return res
	}

	observed, ok = r.sriovPower(ctx, res, vm, true, "Power on")
	if !ok {
		return res
	}

	res.judgeExternalIDs("Powered on", want, observed)

	observed, ok = r.sriovPower(ctx, res, vm, false, "Power off")
	if ok {
		res.judgeExternalIDs("Powered off again", want, observed)
	}

	return res
}

// judgeExternalIDs compares each ethernet card's external ID with the
// requested one. want is keyed by whether the card is SR-IOV.
func (r *result) judgeExternalIDs(label string, want map[bool]string, observed []deviceInfo) {
	kept := map[bool]bool{}

	for _, d := range observed {
		if !isEthKind(d.Kind) {
			continue
		}

		isSriov := d.Kind == sriovKind

		switch d.ExternalID {
		case want[isSriov]:
			kept[isSriov] = true

			r.findf("%s: %s external ID KEPT.", label, d.Kind)
		case "":
			r.findf("%s: %s external ID CLEARED (requested %q).", label, d.Kind, want[isSriov])
		default:
			r.findf("%s: %s external ID CHANGED (requested %q, observed %q).",
				label, d.Kind, want[isSriov], d.ExternalID)
		}
	}

	if !kept[true] && !kept[false] {
		r.findf("%s: neither card kept its external ID, so this is NOT specific to SR-IOV.", label)
	}
}

// runE21 records what vSphere reports for a card with automatic physical
// function selection, before, during, and after power-on. The backfill and the
// status read-back both have to tell an automatic card from a pinned one.
func (r *runner) runE21(ctx context.Context) *result {
	res := &result{
		ID:        e21SRIOVAutomatic,
		Title:     "SR-IOV ethernet cards: automatic physical function selection",
		Questions: []string{"028-sriov-nic T001 (a)"},
		Status:    statusRecorded,
	}

	if r.cfg.sriovNetwork == "" {
		return res.skip("no -sriov-network supplied")
	}

	net, err := r.sriovNetworkFor(ctx)
	if err != nil {
		return res.fail(err)
	}

	// Always automatic, even when a physical function was named for E14.
	sc := &sriovCtx{
		net:     net,
		backing: &vimtypes.VirtualPCIPassthroughDeviceBackingInfo{Id: automaticPF},
	}

	first, err := r.newSriovCard(ctx, sc, nil)
	if err != nil {
		return res.fail(err)
	}

	second, err := r.newSriovCard(ctx, sc, nil)
	if err != nil {
		return res.fail(err)
	}

	vm, observed := r.createSriovVM(ctx, res, "CreateVM with an automatic SR-IOV card", first)
	if vm == nil {
		return res
	}

	res.recordPFs("After CreateVM", observed)

	add := r.sriovReconfigure(ctx, vm, "Add a second automatic SR-IOV card", addSpec(second))
	res.Steps = append(res.Steps, add)

	if add.Err != "" {
		res.findf("%s: REJECTED %v — `%s`.", add.Name, faultTypes(add), add.Err)
	} else {
		res.recordPFs("After the add", add.Observed)
	}

	observed, ok := r.sriovPower(ctx, res, vm, true, "Power on")
	if !ok {
		return res
	}

	res.recordPFs("Powered on", observed)

	observed, ok = r.sriovPower(ctx, res, vm, false, "Power off")
	if ok {
		res.recordPFs("Powered off again", observed)
	}

	return res
}

// recordPFs records the physical function each SR-IOV card reports.
func (r *result) recordPFs(label string, observed []deviceInfo) {
	cards := sriovOf(observed)
	if len(cards) == 0 {
		r.findf("%s: no SR-IOV card observed.", label)
	}

	for _, d := range cards {
		how := "a concrete physical function"

		switch {
		case d.SriovPF == "":
			how = "no physical function"
		case strings.HasPrefix(d.SriovPF, "Automatic"):
			how = "the automatic form"
		}

		r.findf("%s: SR-IOV card key=%d reports %s: PF %q, VF %q.", label, d.Key, how, d.SriovPF, d.SriovVF)
	}
}

// runE22 edits one SR-IOV card from a pinned physical function to automatic
// and back while the VM is powered off, and compares the card's identity after
// each edit. If the MAC address or the key changes, the operator cannot treat
// the change as an in-place edit.
func (r *runner) runE22(ctx context.Context) *result {
	res := &result{
		ID:        e22SRIOVPinnedToAuto,
		Title:     "SR-IOV ethernet cards: edit between pinned and automatic",
		Questions: []string{"028-sriov-nic Q3"},
		Status:    statusRecorded,
	}

	if r.cfg.sriovNetwork == "" {
		return res.skip("no -sriov-network supplied")
	}

	if r.cfg.sriovPNIC == "" && r.cfg.sriovPhysicalFunction == "" {
		return res.skip("no -sriov-pnic or -sriov-physical-function supplied; this experiment " +
			"starts from a pinned card")
	}

	net, err := r.sriovNetworkFor(ctx)
	if err != nil {
		return res.fail(err)
	}

	pinned, note, _, err := r.sriovBacking(ctx)
	if err != nil {
		return res.fail(err)
	}

	res.findf("%s", note)

	card, err := r.newSriovCard(ctx, &sriovCtx{net: net, backing: pinned}, nil)
	if err != nil {
		return res.fail(err)
	}

	vm, observed := r.createSriovVM(ctx, res, "CreateVM with a pinned SR-IOV card", card)
	if vm == nil {
		return res
	}

	cards := sriovOf(observed)
	if len(cards) != 1 {
		return res.fail(errors.New("the new VM does not have exactly one SR-IOV card"))
	}

	original := cards[0]

	for _, e := range []struct {
		name string
		pf   vimtypes.VirtualPCIPassthroughDeviceBackingInfo
	}{
		{"pinned to automatic", vimtypes.VirtualPCIPassthroughDeviceBackingInfo{Id: automaticPF}},
		{"automatic to pinned", *pinned},
	} {
		observed, ok := r.editEthCards(ctx, res, vm, "Edit "+e.name,
			func(d vimtypes.BaseVirtualDevice) bool { return setPF(d, e.pf) })
		if !ok {
			return res
		}

		res.judgeSameCard("After the edit "+e.name, original, observed)
		res.judgePF("After the edit "+e.name, e.pf.Id, observed)

		// A config edit can be accepted and still not power on.
		observed, ok = r.sriovPower(ctx, res, vm, true, "Power on after the edit "+e.name)
		if !ok {
			continue
		}

		res.recordPFs("Powered on after the edit "+e.name, observed)

		observed, ok = r.sriovPower(ctx, res, vm, false, "Power off after the edit "+e.name)
		if !ok {
			return res
		}

		res.judgeSameCard("Powered off after the edit "+e.name, original, observed)
		res.recordPFs("Powered off after the edit "+e.name, observed)
	}

	return res
}

// judgeSameCard compares the VM's one SR-IOV card with the original card.
func (r *result) judgeSameCard(label string, original deviceInfo, observed []deviceInfo) {
	cards := sriovOf(observed)
	if len(cards) != 1 {
		r.findf("%s: expected 1 SR-IOV card, observed %d.", label, len(cards))

		return
	}

	got := cards[0]

	var diffs []string

	if got.Key != original.Key {
		diffs = append(diffs, fmt.Sprintf("key %d -> %d", original.Key, got.Key))
	}

	if got.MACAddress != original.MACAddress {
		diffs = append(diffs, fmt.Sprintf("MAC %s -> %s", original.MACAddress, got.MACAddress))
	}

	if !int32PtrEqual(got.UnitNumber, original.UnitNumber) {
		diffs = append(diffs, fmt.Sprintf("unit %s -> %s", original.unit(), got.unit()))
	}

	if got.Backing != original.Backing {
		diffs = append(diffs, fmt.Sprintf("backing %s -> %s", original.Backing, got.Backing))
	}

	if len(diffs) == 0 {
		r.findf("%s: SAME card (key, MAC address, unit number, and network backing are unchanged).", label)

		return
	}

	r.findf("%s: card CHANGED: %s.", label, strings.Join(diffs, "; "))
}

// judgePF compares the reported physical function with the requested one, so
// that an accepted edit that had no effect is not read as a success.
func (r *result) judgePF(label, want string, observed []deviceInfo) {
	for _, d := range sriovOf(observed) {
		if d.SriovPF == want {
			r.findf("%s: the card reports the requested PF %q.", label, want)
		} else {
			r.findf("%s: the card reports PF %q, NOT the requested %q.", label, d.SriovPF, want)
		}
	}
}
