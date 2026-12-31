# Implementation Plan: SR-IOV NIC Support

- **Spec**: [`spec.md`](./spec.md)
- **Epic**: TBD
- **Date**: 2026-12-28

## Summary

Add the `sriov` block, build real SR-IOV cards on the create and update paths, and backfill the mode of existing VMs. This replaces the part of the `008-nic-unit-numbers` stop-gap that builds VMXNet3 cards for `type: SRIOV`. The rule that SR-IOV interfaces are un-numbered stays.

## Technical context

- **API version**: v1alpha6 (not released), conversion for v1alpha5 and older
- **Modules**: `api/`, root module
- **New dependencies**: none. The pinned govmomi has the SR-IOV and DVX types.

## Current state

| Area | Today |
|---|---|
| `type: SRIOV` | In the API. The unit-number backfill and the NIC config backfill record it. |
| Card creation | `network.CreateVirtualEthernetCard` builds VMXNet3 for `SRIOV`. |
| Create | Keeps a class SR-IOV card when the interface type is empty or `SRIOV`, paired by position. |
| Reconcile | Matches by MAC, external ID and network. It does not compare the PF. |
| Memory | The compute reconciler already requires locked memory for SR-IOV devices. |
| Status | No SR-IOV fields. |

## Constitution check

| Rule | Status | Notes |
|---|---|---|
| API compatibility | OK | v1alpha6 is not released. Older versions preserve the field. |
| Conversion is pure | OK | Restore by interface name only. |
| Thin controllers | OK | All logic is in `pkg/`. |
| CEL first | OK | CEL for shape. Go only for the memory rule, which compares old and new objects. |
| E2E in the same PR | Partial | See Complexity tracking. |

## Project structure

```
api/v1alpha6/virtualmachine_network_types.go              # sriov spec and status
api/v1alpha{1..5}/                                        # conversion restore
pkg/crd/crd.go                                            # field and CEL removal when gated off
pkg/util/vmopv1/features.go                               # FeatureVersionSRIOV
pkg/providers/vsphere/network/sriov.go                    # new: build, compare, read back, match
pkg/providers/vsphere/network/devices.go, reconcile.go    # use it
pkg/providers/vsphere/vmprovider_vm.go                    # create path
pkg/providers/vsphere/upgrade/virtualmachine/backfill/    # new: sriov.go
pkg/providers/vsphere/vmlifecycle/update_status.go        # status and condition
webhooks/virtualmachine/validation/                       # memory rule
```

## Design

### 1. One helper package file for the backing

`network/sriov.go` has four functions: spec to backing, "does this card agree with the spec", card to spec, and the SR-IOV matcher (section 3). Create, reconcile, backfill and status all use them, so they cannot disagree about what a live card means. `model.md` has the tables.

### 2. Create

In `vmCreateGenConfigSpecZipNetworkInterfaces`:

- Class SR-IOV card and `type` empty or `SRIOV`: keep the card. If the spec sets a mode, replace its backing. If the spec sets `allowGuestOSMTUChange`, set it.
- Otherwise, for `type: SRIOV`: `CreateVirtualEthernetCard` builds an SR-IOV card.

Recreate uses the same path, so it needs no special case.

### 3. Matching

Cards are claimed in this order. A claimed card is not available to later steps.

| Step | Interfaces | Matched to |
|---|---|---|
| 1 | Numbered, not SR-IOV | The card at `unitNumber` |
| 2 | `type: SRIOV` | An SR-IOV card, by the SR-IOV matcher |
| 3 | `type: SRIOV` with a mode, not matched in step 2, with a `unitNumber` | The non-SR-IOV card at that slot. This is a type change: the card is replaced. |
| 4 | Un-numbered, not SR-IOV | By MAC address, external ID and network, as today |
| 5 | `type: SRIOV` with a mode, still not matched | A non-SR-IOV card, by MAC address, external ID and network. Also a type change. |

Step 1 is first so that an SR-IOV interface cannot take a card that a numbered interface owns. Step 3 uses the raw `spec.unitNumber`, because `NICInterfaceUnitNumber` returns nil for SR-IOV. A `type: SRIOV` interface with no mode that matches nothing in step 2 is matched in step 4, as today, so its VMXNet3 card is left alone. The current adoption of an SR-IOV card by a numbered interface that misses its slot stays.

**The SR-IOV matcher is one function** in `network/sriov.go`. Its input is the SR-IOV interfaces and the unclaimed SR-IOV cards. Its output is the pairs. In this version it matches by MAC address, external ID and network, and prefers the card that agrees with the mode. Without that preference, two SR-IOV interfaces on one network could take each other's cards, and the reconcile would swap their PFs.

These callers use it, and none of them has its own SR-IOV matching:

- `ReconcileNetworkInterfaces`: device changes
- `AssignEthCardMacAddresses`: MAC address after a reconfigure
- `MapEthernetDevicesToSpecIdx`: status names and boot order
- the SR-IOV backfill

**External ID (Q7).** If the live SR-IOV card has no external ID, the matcher must not treat that as a difference. It then matches by MAC address and network. When the MAC address is not known and more than one card is on the network, it uses the mode. This rule is only in the SR-IOV matcher; other NICs keep the strict comparison.

**Later: PCI unit numbers.** SR-IOV cards use the PCI passthrough unit numbers, not 7 to 16. When the API can identify PCI devices by unit number, only this function changes. This version adds no API field for it.

### 3a. Device changes

- An SR-IOV card that matches but does not agree with the mode: edit its SR-IOV backing in place. An edit between pinned and automatic sends the PF backing with no VF backing, so vSphere selects a new VF.
- A change of the DVX device class or parameters: edit the DVX backing in place, with the full parameter list. vSphere replaces the old list.
- A change to or from DVX: remove the card and add a new one, because vSphere rejects that edit.
- A type change to SR-IOV: remove the matched card and add an SR-IOV card in one reconfigure.
- No match: add an SR-IOV card.
- A match that agrees with the mode: no change.

NIC changes are already made only while the VM is powered off. This plan does not change that.

### 4. Backfill

A new step, `SRIOVConfigFromMoVM`, with its own feature-version bit. It runs after the unit-number and NIC config steps, because they record `type: SRIOV`.

- The step needs its own bit. The existing NIC config step runs once, so a VM that already ran it would never get `sriov`.
- Pair each `type: SRIOV` interface that has no mode with an SR-IOV card: first with the SR-IOV matcher, then by position. Emit the event when candidates have different configurations.
- Only write a PF address that matches the API pattern. Otherwise leave the mode unset and log it. An invalid value would block every later update of the VM.
- An SR-IOV interface with no live SR-IOV card gets nothing.
- Snapshot revert clears the upgrade annotations for an imported snapshot, so the backfill runs again and records the mode of the reverted VM.

### 5. Admission

- Go: the interface limits (G22). The hardware version comes from `status.hardwareVersion`, or `spec.minHardwareVersion` if status is empty. For an update, reject only if the update adds a device of the kind that is over the limit, so that an existing VM stays editable. With the gate off, reject more than 10 interfaces in total, as today.
- CEL: one mode, `sriov` needs `type: SRIOV`, PF address pattern.
- Go: the memory rule (G17). It runs on update, only for an interface whose mode is new or changed, and not for VM Operator's own account. On create there is no admission check, because the class can supply the reservation and the VM spec does not show it.
- The current rule that blocks interface changes until the VM is upgraded already covers `sriov`.

**Unit numbers when there are more than 10 interfaces.** Today, 10 interfaces and 10 slots mean that a slot is always free. That is no longer true if an interface that became SR-IOV keeps its old `unitNumber`. So:

- the uniqueness check ignores SR-IOV interfaces
- the mutation webhook gives a new interface a slot that no interface has. If there is none, it uses a slot that only an SR-IOV interface has.

**CEL cost.** The API server estimates the cost of CEL rules from `MaxItems`. The interface rules can go over the budget at 138 items. T023 checks this first. If they do, move the expensive rules to Go.

### 6. Gate

Use the existing `VMServiceClasslessVM` feature (`supports_vm_service_classless_vm`). It is the current form of the gate that v18 named, and it already gates `vmxnet3`, `advancedProperties` and the memory fields that SR-IOV needs. When it is off, `pkg/crd` removes `sriov` from spec and status, and the stop-gap behavior stays.

## Test strategy

- **Unit**: the helper functions and the SR-IOV matcher; backfill for each row in G6, for two cards on one network, and for an invalid PF address; admission; conversion round trip.
- **vcsim**: create with each mode; recreate after the VM is destroyed, with and without the class card; pinned to automatic while off; VMXNet3 to SR-IOV with two cards on one network; reordered interfaces give no device change; no reconfigure when nothing changed; `PowerOffRequired` while on. vcsim does not check PFs or pools, so it cannot test G16.
- **DVX**: unit and vcsim tests cover build, compare, edit and backfill. A real test needs a host with a DVX driver.
- **E2E**: needs a testbed with an SR-IOV NIC. Skip with a clear message when `ConfigTarget` shows no active PF. Use typed objects and `client.Create`.
- **Manual, before merge**: T001 on real hardware.

## Rollout / migration

- Off by default, with the capability.
- **Existing VMs**: spec changes, vSphere does not.
- **Behavior change to put in the release note**: a new `type: SRIOV` interface with no class card gets an SR-IOV card. Before, it got VMXNet3.
- **For VKS**: classes with a pinned PF continue to work with no change. Their VMs show `physicalFunctionID` after the backfill.

## Complexity tracking

| Violation | Why needed | Simpler alternative rejected because |
|---|---|---|
| E2E can be skipped | Nested testbeds have no SR-IOV NIC | A fake device cannot show that the PF selection works |
