# Research: SR-IOV NIC Support

- **Spec**: [`spec.md`](./spec.md)

R1 to R4 and R8 to R10 come from an analysis of vSphere behavior and the govmomi API documentation on 2026-12-28. R5 comes from a hardware run, which confirms the pinned part of R2 and R3. **The rest was not tested on hardware**; T001 does that.

## R1 — Where the SR-IOV pool comes from

Nobody creates the pool. Each host derives one pool per virtual switch: the uplinks of the switch that have SR-IOV active. It is refreshed when the switch changes on the host. It is visible in the host's `ConfigTarget`, in `sriov[].devicePool`.

So automatic selection works only if the NIC's switch has an uplink with SR-IOV active on that host.

## R2 — What each PF id does

| PF id | At add or edit | At power-on |
|---|---|---|
| `Automatic-<any address>` | Accepted with no check | Any VF whose PF is an uplink of the NIC's switch. **The address after `Automatic-` is not used to select the PF.** |
| `<address>` | Rejected with `InvalidDeviceSpec` on `sriovBacking` if the host has no active PF with that id | Only that PF. The switch is not checked. |
| No backing, on add | Same as `Automatic-0000:00:00.0` | Same as automatic |
| No backing, on edit | Backing is not changed | — |

The address after `Automatic-` only shows the PF that is currently assigned. v18 used it as a "soft preference". It is not one.

This is why existing pinned VMs must not be rewritten to automatic. The VM could move to another PF. If the pinned PF is not an uplink of the NIC's switch, the VM would not power on.

If a host does not publish the switch of a physical NIC, for example for a DPU-backed NIC, automatic selection cannot match it. A pinned PF still can.

## R3 — Backing fields

- PF addresses are lowercase hexadecimal: `ssss:bb:dd.f`.
- The host always stores device ID `0`, vendor ID `0` and system ID `BYPASS` for an SR-IOV card. The PF address alone is enough.
- An edit that includes an SR-IOV backing must include the PF. If the VF is not included, a new VF is selected.

## R4 — SR-IOV and DVX

One card cannot have both backings. vSphere rejects an edit that adds a DVX backing to an SR-IOV card, or the reverse, with `InvalidDeviceBacking`. So a change between them must replace the card.

## R5 — Hardware run on 8.0.3

From the `008-nic-unit-numbers` research branch (experiment E14, 2026-09-30, vCenter and ESXi 8.0.3, one host):

- vSphere ignores an explicit unit number on an SR-IOV card. The cards got units 65 and lower, outside the 7–16 band.
- 10 VMXNet3 cards plus one SR-IOV card were accepted.
- Hot-add was rejected.
- Power-on needs full memory reservation.
- `config.hardware` lists SR-IOV cards in the reverse of the order in which they were created. Position is therefore a weak way to pair cards with interfaces.
- The VF was not reported in `config.hardware` while the VM was powered on.
- Cards pinned to `0000:1a:00.1` were created, added and powered on. vSphere reported the same PF address in the same format before, during and after power-on. The VM configuration file had device ID `0`, vendor ID `0` and system ID `BYPASS`.
- The PF that the program used was an uplink of the NIC's switch.

The run used only one pinned PF. It did not cover automatic selection, a change of the PF on an existing card, a missing PF, DVX, or placement, because all VMs were on one host. It did not set an external ID, so it does not answer R10.

The program is `hack/vcresearch/nic-unit-numbers`. E14 is in `e14_sriov.go`. E20 (external ID), E21 (automatic selection) and E22 (edit between pinned and automatic) are in `e20_sriov_edit.go` and have not been run on hardware. The program can pin a VM to a host (`-host`), find a PF from its device name (`-sriov-pnic`), use automatic selection when no PF is given, and set the memory reservation for power-on.

## R6 — What happens when the vSphere VM is lost

If the VM object exists and the vSphere VM does not, VM Operator creates the VM again from the VM spec and the class. Today, for `type: SRIOV`:

| Class | Result today |
|---|---|
| Has an SR-IOV card at that position | SR-IOV, with the class PF |
| Does not | VMXNet3, with no error |

## R7 — Backfill options considered

| Option for a pinned VM | Result |
|---|---|
| Record `autoSelectPF: true` and rewrite the card (v18) | Rejected. See R2. |
| Record nothing | Rejected. A recreated VM can lose SR-IOV. See R6. |
| Record `autoSelectPF: true`, leave the card pinned | Rejected. The spec would say automatic for a pinned VM, the PF would be lost on recreate, and a user could not move the VM to automatic. |
| **Record `physicalFunctionID`** | Selected. |

## R8 — Number of SR-IOV cards

The host limits PCI passthrough devices for each VM. SR-IOV cards count as PCI passthrough devices and share the limit with DirectPath I/O, vGPU and DVX devices.

| Hardware version | Limit |
|---|---|
| Below 20 | 16 |
| 20 and later | 128 |

ESXi 8.0 first had a limit of 32 for version 20. ESXi 8.0 Update 1 raised it to 128 for the same version. The limit for other network cards is 10, and SR-IOV cards do not count against it (R5).

## R9 — DVX

- The device class must not be empty on add. A class that the host does not have is an error.
- Parameters can be changed, added, removed or cleared by an edit. The new list replaces the old one.
- Changes and hot-add are rejected while the VM is powered on.
- The host reads DVX support for a hardware version from its config options. Version 17 is rejected. The lowest version that works was not found.
- The vSphere tests lock the full memory of each DVX VM. This spec has the same memory rule for DVX and the other modes.

## R10 — External ID of SR-IOV cards

When an SR-IOV card is added or edited with a distributed port group or standard network, the host clears the external ID of the card. It keeps the ID only for an opaque network. VM Operator compares the external ID whenever the network provider supplies one, so such a card would not match its own interface.

It is not known if vCenter changes the network type before the request gets to the host, so the effect on a real VM is not known. Existing SR-IOV VMs could already be affected. T001 (h) checks this.

## Differences from v18 of the design

| v18 | This spec |
|---|---|
| No PF address in spec | `physicalFunctionID` |
| Pinned VMs become `autoSelectPF: true` and are rewritten | Recorded as pinned, not rewritten |
| A mode is required if the class has no SR-IOV card | No mode means automatic |
| Backfill of `type` | Already in `main` |
| Gate `TelcoVMServiceAPI` | `VMServiceClasslessVM`, the current gate |
| DVX type shared with PCI devices | New type; the PCI device API is not in this repository |
| Up to 138 interfaces, with no limit for each type | Up to 138, with 10 for other NICs and 16 or 128 for SR-IOV, by hardware version |
| Memory check on every VM | Only when a user sets or changes a mode on an existing VM |
| Status PF id keeps `Automatic-` | Prefix removed; the spec shows the mode |
| `virtualFunctionID` is an integer | PCI address |
| `advancedProperties` for SR-IOV NICs, with a reserved `sriov*` prefix | Not covered. SR-IOV NICs are still excluded from NIC ExtraConfig. |
