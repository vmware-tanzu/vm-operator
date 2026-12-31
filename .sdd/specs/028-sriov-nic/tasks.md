# Tasks: SR-IOV NIC Support

- **Spec**: [`spec.md`](./spec.md)
- **Plan**: [`plan.md`](./plan.md)
- **Epic**: TBD

> Tasks with `[vmop-TBD]` need a real story before an implementation PR closes them.

## Phase 1 — Research and sign-off

- [ ] T001 Run the cases below with `hack/vcresearch/nic-unit-numbers` on a host with an SR-IOV NIC, and record results in `research.md`. Pinned create and power-on are already confirmed (research R5). The program has experiments for (h) as E20, (a) as E21 and (b) as E22, in `e20_sriov_edit.go`; they have not been run on hardware. Add the other cases from E23. Cases: (a) create and power on automatic cards, and record the PF id that is reported before and after; (b) edit pinned to automatic and back while powered off, and compare MAC address and key (Q3); (c) pin to a missing PF and record the fault; (d) power on automatic with no SR-IOV uplink and record the fault; (e) placement of a pinned VM on a cluster where only one host has the PF (Q1); (f) where the VF of a powered-on VM is reported; (g) add 17 SR-IOV cards at hardware version 19 and at 20, and record the fault; (h) set an external ID on an SR-IOV card on a distributed port group, at create and by edit, and record what vCenter reports; repeat with a VMXNet3 card (Q7); (i) on a host with a DVX driver: create, edit the parameters, edit the device class, and record the lowest hardware version that works
- [ ] T002 Get the answer for Q4 and update `spec.md`

## Phase 2 — API and foundation

- [ ] T003 [vmop-TBD] Add the `sriov` spec and status types and CEL rules in `api/v1alpha6/virtualmachine_network_types.go`; regenerate. Blocked by Q4
- [ ] T023 [vmop-TBD] Raise `MaxItems` to 138 for `interfaces` in `api/v1alpha6/virtualmachine_network_types.go`, and for the same list in the older versions; confirm in envtest that the API server accepts the CRD with all CEL rules
- [ ] T004 [vmop-TBD] Restore `sriov` in `api/v1alpha{1,2,3,4,5}/virtualmachine_conversion.go`, with round-trip tests in `api/test/`
- [ ] T005 [P] [vmop-TBD] Remove `sriov` fields and rules when gated off in `pkg/crd/crd.go`, with tests
- [ ] T006 [P] [vmop-TBD] Add `FeatureVersionSRIOV` in `pkg/util/vmopv1/features.go`, with tests
- [ ] T007 [vmop-TBD] Add the build, compare and read-back helpers and the SR-IOV matcher in `pkg/providers/vsphere/network/sriov.go`, with table tests, including two interfaces on one network with different PFs

## Phase 3 — Existing VMs (AC 9, 10, 12)

- [ ] T008 [vmop-TBD] Add `SRIOVConfigFromMoVM` in `pkg/providers/vsphere/upgrade/virtualmachine/backfill/sriov.go`, with tests for each G6 row, spec wins, ambiguous cards and an invalid PF address
- [ ] T009 [vmop-TBD] Call it from `pkg/providers/vsphere/upgrade/virtualmachine/vm_schema_upgrade.go` after the NIC config step, with tests that it runs once and causes no reconfigure

## Phase 4 — Create and recreate (AC 1, 2, 3, 6, 11)

- [ ] T010 [vmop-TBD] Build SR-IOV cards in `CreateVirtualEthernetCard` in `pkg/providers/vsphere/network/devices.go`; replace the test that expects VMXNet3
- [ ] T011 [vmop-TBD] Apply the spec mode to a class SR-IOV card in `pkg/providers/vsphere/vmprovider_vm.go`
- [ ] T012 [vmop-TBD] vcsim tests in `pkg/providers/vsphere/` for create with each mode and for recreate with and without the class card

T010 MUST NOT merge before T009. Without the backfill, a recreated pinned VM would become automatic.

## Phase 5 — Changes, admission and status (AC 4, 5, 7, 8, 14 to 17)

- [ ] T013 [vmop-TBD] Use the claim order of plan section 3 and the SR-IOV matcher in `ReconcileNetworkInterfaces` and `AssignEthCardMacAddresses` in `pkg/providers/vsphere/network/reconcile.go`
- [ ] T014 [vmop-TBD] Edit the SR-IOV backing in place in the same file. Blocked by Q3
- [ ] T015 [vmop-TBD] Add the memory rule in `webhooks/virtualmachine/validation/virtualmachine_validator_compute.go`, with tests that unrelated updates pass
- [ ] T024 [vmop-TBD] Add the interface limits in `webhooks/virtualmachine/validation/virtualmachine_validator_network_interfaces.go`, and the condition for a hardware version that allows fewer devices (AC 16, 17)
- [ ] T025 [vmop-TBD] Ignore SR-IOV interfaces in the unit number uniqueness check in the same file, and in slot assignment in `webhooks/virtualmachine/mutation/virtualmachine_mutator_network_unit_numbers.go`; test 10 VMXNet3 interfaces plus one that became SR-IOV
- [ ] T016 [vmop-TBD] Write `sriov` status and the `PowerOffRequired` condition in `pkg/providers/vsphere/vmlifecycle/update_status.go`
- [ ] T017 [vmop-TBD] Replace the card at the interface's unit number when the type changes to SR-IOV with a mode, in `pkg/providers/vsphere/network/reconcile.go`; amend the `008-nic-unit-numbers` non-goal. Test with two cards on one network, and with a leftover unit number after the change (AC 14)
- [ ] T022 [vmop-TBD] Use the SR-IOV matcher in `MapEthernetDevicesToSpecIdx` in `pkg/providers/vsphere/network/devices.go`; add tests that a new interface order gives no device change and keeps status names (AC 15)

## Phase 6 — DVX, in the first release (AC 18, 19, 20)

- [ ] T018 [vmop-TBD] Build and compare DVX cards in `pkg/providers/vsphere/network/sriov.go`, with table tests, including parameters in a different order
- [ ] T026 [vmop-TBD] Edit the DVX backing in place, and replace the card on a change to or from DVX, in `pkg/providers/vsphere/network/reconcile.go`; vcsim tests for each

The DVX backfill is part of T008.

## Phase 7 — E2E and docs

- [ ] T019 [vmop-TBD] Add E2E in `test/e2e/vmservice/vmservice/virtualmachine/vm_sriov.go` for AC 1, 2, 5 and 11. Skip when no host has an active PF
- [ ] T020 [P] [vmop-TBD] Update `docs/concepts/workloads/vm.md` and the release note
- [ ] T021 [P] Update the SR-IOV text in `.sdd/specs/008-nic-unit-numbers/spec.md` and the "Not in this version" rows in `.sdd/specs/015-vmclass-v2/model.md`
