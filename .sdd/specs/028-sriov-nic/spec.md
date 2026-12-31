# Feature Specification: SR-IOV NIC Support

- **Feature branch**: `feature/sriov-nic`
  - **PR target**: `vmware-tanzu/vm-operator`
- **Created**: 2026-12-28
- **Status**: Draft
- **Epic**: TBD (design story: vmop-3706)
- **Design docs**: WIKI page 2474410394 — "Design: SR-IOV NIC Support" (v18; this spec replaces it where they differ, see `research.md`)

---

## Summary

A user can already set `type: SRIOV` on a network interface, but cannot say which physical function (PF) backs it. VM Operator also cannot build an SR-IOV card: when the VM class does not supply one, the interface gets a VMXNet3 card with no error.

This feature adds `spec.network.interfaces[].sriov`. It selects the PF, records the choice that existing VMs already have, and makes the VM spec sufficient to build the same NIC again.

## Terminology

| Term | Meaning |
|---|---|
| **PF** | Physical function: the SR-IOV capable physical NIC on the host, identified by its PCI address, for example `0000:31:00.2`. |
| **VF** | Virtual function: the slice of a PF that one VM NIC uses. vSphere selects it at power-on. |
| **Pinned** | The card names one PF. |
| **Automatic** | vSphere selects the PF at power-on, from the uplinks of the NIC's switch that have SR-IOV active. |
| **DVX** | Device Virtualization Extensions. The card names a device class instead of a PF. |
| **Mode** | One of `physicalFunctionID`, `autoSelectPF: true` or `dvx`. |

---

## Goals

### API

- **G1 (MUST)** — An SR-IOV interface MUST support three modes: `sriov.physicalFunctionID`, `sriov.autoSelectPF: true` and `sriov.dvx`. At most one can be set. `sriov` MUST be rejected when `type` is not `SRIOV`.
- **G2 (MUST)** — `physicalFunctionID` MUST name exactly one PF. Each interface has its own value.
- **G3 (MUST)** — Any user who can edit the VM MUST be able to set, change or remove `physicalFunctionID`. There is no privileged-account restriction.
- **G4 (MUST)** — `sriov.allowGuestOSMTUChange` MUST control whether the guest can change the MTU of the NIC. It is independent of the mode.
- **G5 (MUST)** — Older API versions MUST preserve `sriov` when a client updates the VM through them.

- **G22 (MUST)** — SR-IOV interfaces MUST NOT count against the limit of 10 other network interfaces. The limits are:

  | Interfaces | Limit for each VM |
  |---|---|
  | Not SR-IOV | 10 |
  | SR-IOV, together with all other PCI passthrough devices of the VM | 16 below hardware version 20, 128 from hardware version 20 |

  A VM over a limit that is known at admission MUST be rejected. If the hardware version is not known at admission, the limit of 128 applies there, and the VM MUST report a condition if its real hardware version allows fewer.

### Existing VMs

- **G6 (MUST)** — A one-time backfill MUST record the live SR-IOV configuration of each VM into its spec:

  | Live card | Recorded in spec |
  |---|---|
  | Pinned to a PF | `physicalFunctionID: <PF address>` |
  | Automatic, with or without an assigned PF | `autoSelectPF: true` |
  | DVX | `dvx`, with the device class and parameters |
  | Guest MTU change allowed | also `allowGuestOSMTUChange: true` |

- **G7 (MUST)** — The backfill MUST NOT change the vSphere VM. A pinned VM stays pinned to the same PF.
- **G8 (MUST)** — A mode that is already in the spec wins over the live value.
- **G9 (MUST)** — If more than one live card can match an interface and their configurations differ, the backfill MUST emit a `Warning` event that names the interface.

### Create and recreate

- **G10 (MUST)** — When the spec sets a mode, the new card MUST use it, also when the class supplies a different SR-IOV configuration.
- **G11 (MUST)** — When the spec sets no mode, the new card MUST use the SR-IOV card from the class if there is one, and automatic selection if there is not.
- **G12 (MUST)** — A new card for a `type: SRIOV` interface MUST NOT be built as VMXNet3.

  Together, G6, G10 and G12 mean that if the vSphere VM is lost and VM Operator creates it again, the NIC comes back as SR-IOV with the same mode, even if the class has changed.

### Changes to an existing NIC

- **G13 (MUST)** — A user MUST be able to change the mode on an existing SR-IOV interface, for example from `physicalFunctionID` to `autoSelectPF: true`. A change between those two MUST keep the NIC and its MAC address. A change to or from `dvx` replaces the NIC.
- **G14 (MUST)** — The change MUST be applied only while the VM is powered off. While it waits, `VirtualMachineNetworkConfigSynced` MUST be `False` with reason `PowerOffRequired`.
- **G15 (MUST)** — A VM whose live card already agrees with its spec MUST NOT be reconfigured.

- **G20 (MUST)** — When a user changes an existing interface from another NIC type to `type: SRIOV` and sets a mode, VM Operator MUST replace that interface's card with an SR-IOV card at the next power-off. The card to replace MUST be the one at the interface's `unitNumber`. If the interface has no `unitNumber`, it is found by MAC address, external ID and network. Cards of other interfaces MUST NOT change. Without a mode, the card is left alone.
- **G21 (MUST)** — A change to the order of `spec.network.interfaces` MUST NOT change any card. Numbered interfaces that are not SR-IOV are matched first, by `unitNumber`. SR-IOV interfaces are matched next, by MAC address, external ID and network, and then by mode. List position MUST NOT select a card to edit, replace or remove.

- **G23 (MUST)** — A user MUST be able to change the `dvx` parameters and device class of an existing DVX interface. The change is applied to the same card at the next power-off. The parameters in the spec are the full list: a parameter that is not in the spec is removed from the card.

### Errors and status

- **G16 (MUST)** — If vSphere rejects the PF, or cannot power on the VM because no VF is available, the VM MUST report the failure in a condition. VM Operator MUST NOT select another mode or NIC type by itself.
- **G17 (MUST)** — Setting a mode on an existing VM without full memory reservation MUST be rejected at admission. The rule MUST NOT block updates that do not change `sriov`, nor the backfill.
- **G18 (MUST)** — `status.network.interfaces[].sriov` MUST show the PF address, PF device name and VF address that vSphere reports.

### Delivery

- **G19 (MUST)** — `sriov` in spec and status, and all behavior in this spec, MUST be gated. With the gate off, behavior is the same as today.

---

## Non-goals

- **A list of allowed PFs.** A vSphere card holds one PF. VM Operator would have to pick from the list before the host is known.
- **Host selection from a PF address.** VM Operator does not search for a host that has the PF.
- **VF selection.** vSphere selects the VF.
- **Unit numbers for SR-IOV NICs.** Deferred. SR-IOV cards use the PCI passthrough unit numbers, not the 7–16 range of other NICs. They need their own design, together with other PCI devices. Until then, an SR-IOV interface is not identified by a unit number.
- **Automatic hardware version upgrade.** VM Operator does not upgrade a VM so that it can have more SR-IOV interfaces.
- **Hot-add and hot-remove.** vSphere rejects hot-add of SR-IOV cards.
- **Class policies for SR-IOV.** `015-vmclass-v2` lists them as not in its version.
- **SR-IOV host setup.** The administrator enables SR-IOV on the uplinks.

---

## User stories / acceptance criteria

### DevOps user

1. **Given** a new VM with `type: SRIOV` and `physicalFunctionID: "0000:31:00.2"`, **When** it is created on a host where that PF has SR-IOV active, **Then** its card is pinned to that PF. *(G1, G10)*
2. **Given** a new VM with `type: SRIOV` and `autoSelectPF: true`, **When** it is powered on, **Then** vSphere assigns a PF and status shows its address. *(G1, G18)*
3. **Given** a new VM with `type: SRIOV`, no mode, and a class with no SR-IOV card, **When** it is created, **Then** it has an SR-IOV card with automatic selection, not a VMXNet3 card. *(G11, G12)*
4. **Given** an interface with two modes, or with `sriov` and `type: VMXNet3`, **When** it is submitted, **Then** it is rejected with an error on the field. *(G1)*
5. **Given** a powered-on VM pinned to a PF, **When** a user replaces `physicalFunctionID` with `autoSelectPF: true`, **Then** the update is accepted, the condition shows `PowerOffRequired`, and after a power-off the card is automatic with the same MAC address. *(G3, G13, G14)*
6. **Given** a `physicalFunctionID` that does not exist on the host, **When** the VM is created or reconfigured, **Then** it reports the vSphere error in a condition and does not get another NIC type. *(G16)*
7. **Given** an existing VM without full memory reservation, **When** a user sets a mode, **Then** the update is rejected; **and When** a user changes a label, **Then** it is accepted. *(G17)*
8. **Given** a VM with `sriov` set, **When** a client updates it through v1alpha5, **Then** `sriov` is unchanged. *(G5)*

14. **Given** a VM with `eth0` at unit 7 and `eth1` at unit 8, both VMXNet3 on the same network, **When** a user changes `eth1` to `type: SRIOV` with `autoSelectPF: true` and powers the VM off, **Then** the card at unit 8 is replaced with an SR-IOV card, and the card at unit 7 keeps its key and MAC address. *(G20)*
15. **Given** a powered-off VM with VMXNet3 and SR-IOV interfaces, **When** a user only changes the order of the interfaces in the spec, **Then** vSphere receives no NIC change. *(G15, G21)*

16. **Given** a VM at hardware version 20 or later, **When** a user sets 10 VMXNet3 and 20 SR-IOV interfaces, **Then** it is accepted. **When** a user sets 11 VMXNet3 interfaces, **Then** it is rejected. *(G22)*
17. **Given** a VM at hardware version 19, **When** a user sets 17 SR-IOV interfaces, **Then** it is rejected with an error that names the limit and the hardware version. *(G22)*

18. **Given** a new VM with `sriov.dvx.deviceClass` set to a class that the host has, **When** it is created, **Then** its card has a DVX backing with that class and the parameters from the spec. *(G1, G10)*
19. **Given** a DVX interface, **When** a user changes one parameter and powers the VM off, **Then** the same card has the new parameters. *(G23)*
20. **Given** a device class that does not exist, or a hardware version that does not support DVX, **When** the VM is created or reconfigured, **Then** the VM reports the vSphere error in a condition. *(G16)*

### Platform engineer and VKS

9. **Given** an existing VM whose card is pinned to `0000:31:00.2` and allows guest MTU changes, **When** the backfill runs, **Then** its spec has `physicalFunctionID: "0000:31:00.2"` and `allowGuestOSMTUChange: true`, and vSphere receives no NIC change. *(G6, G7, G15)*
10. **Given** an existing VM whose card is automatic, **When** the backfill runs, **Then** its spec has `autoSelectPF: true`. *(G6)*
11. **Given** a backfilled pinned VM whose class no longer has an SR-IOV card, **When** its vSphere VM is deleted and VM Operator creates it again, **Then** the new card is SR-IOV and is pinned to the same PF. *(G10, G12)*
12. **Given** a new VM from a class with a pinned SR-IOV card and no `sriov` in the VM spec, **When** it is created, **Then** it uses the class PF, and the backfill records that PF in the spec. *(G6, G11)*
13. **Given** the gate is off, **When** a VM with `type: SRIOV` is reconciled, **Then** behavior is the same as before this feature. *(G19)*

---

## Decisions

- **`physicalFunctionID` is in the spec.** The design review of 2026-05-05 removed it because pinning limits VM mobility. This spec adds it back for three reasons. First, existing pinned VMs already have that limit, and the field only records it. Second, without the field, the spec cannot describe a pinned VM, so a recreated VM can lose its PF. Third, v18 expected `Automatic-<PF address>` to prefer that PF, but the host ignores the address (`research.md`, R2). **This reversal needs reviewer sign-off.**
- **`physicalFunctionID` is open to all users.** Decided 2026-12-28.
- **`autoSelectPF: true` means automatic.** A pinned card does not satisfy it. This is safe because the backfill records pinned VMs as pinned.
- **An SR-IOV interface with no mode is valid.** vSphere also uses automatic selection when an added card has no PF. This avoids a class lookup at admission, and does not make stored VMs invalid.

- **A type change to SR-IOV replaces the card.** Decided 2026-12-28. This narrows the "no device type convergence" non-goal of `008-nic-unit-numbers`: it applies only to `type: SRIOV` with a mode.
- **The other direction is not converged.** If the spec says `VMXNet3` and the live card is SR-IOV, the card is left alone, as today. An older VM can have a wrong `type: VMXNet3` recorded for an SR-IOV card, and a replacement would remove SR-IOV from a working VM. To go back to VMXNet3, the user removes the interface and adds a new one.
- **A `unitNumber` on an interface that becomes SR-IOV stays in the spec but has no effect.** It is used once, to find the card to replace. vSphere does not honor unit numbers for SR-IOV cards.

## Known limits

- For DVX, the vendor driver on the host defines the device class and its parameters. VM Operator does not check them at admission. The user can find the device classes in the `ConfigTarget` API, but it does not list the parameters today; they come from the vendor.
- A PF address is specific to a host. A pinned VM can be created or powered on only on a host that has an active PF at that address.
- Automatic selection needs an uplink with SR-IOV active on the NIC's switch. vSphere checks this only at power-on. A pinned card does not have this check.

---

## Open questions

- **Q1** — [NEEDS CLARIFICATION: does vSphere placement choose a host that has the pinned PF? If not, a pinned create can fail on some clusters. Owner: testbed research, T001.]
- **Q2** — ANSWERED 2026-12-28: yes, replace the card. See G20.
- **Q3** — [NEEDS CLARIFICATION: does an edit between pinned and automatic keep the MAC address and device key on a real host? Owner: testbed research, T001. Blocks T014.]
- **Q4** — [NEEDS CLARIFICATION: reviewer sign-off on `physicalFunctionID`, see Decisions. Owner: design reviewers. Blocks T003.]
- **Q5** — ANSWERED 2026-12-28: yes, raise the limit. SR-IOV has its own limit, which depends on the hardware version. See G22.
- **Q6** — ANSWERED 2026-12-28: DVX is in the first release. See G23.
- **Q7** — [NEEDS CLARIFICATION: does vSphere keep the external ID of an SR-IOV card on a distributed port group? The host is expected to clear it for every network type except opaque networks. If the live card has no external ID, the current matching never matches it, and a powered-off reconcile would remove and add the NIC again. See `research.md`, R10. Owner: testbed research, T001. Blocks T007.]
