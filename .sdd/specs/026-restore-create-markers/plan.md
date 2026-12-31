# Implementation Plan: Restore and Failover Markers Limited to One Request

- **Spec**: [`spec.md`](./spec.md)
- **Epic**: vmop-3392
- **Date**: 2026-10-28

## Summary

Compare the three markers by presence in the validation webhook, skip the CD-ROM image name in the create mutator, remove `restored-vm` and `failed-over-vm` in the vSphere provider's VM update, and trim them from backups, as [`spec.md`](./spec.md) requires. No API field, CRD schema or feature flag changes.

## Technical context

- **Go version**: as `go.mod` (1.27.5)
- **API version(s) touched**: `v1alpha6`, documentation of two existing annotation constants only
- **Modules touched**: root module, `api/` (comments only), and the `test/e2e` module
- **New dependencies**: none

## Constitution check

| Rule | Status | Notes |
|------|--------|-------|
| API compatibility | OK | no schema change; `make generate-manifests` has nothing to regenerate |
| Thin controllers / provider boundary | OK | the removal and the trim live in `pkg/providers/vsphere/`; the controller's deferred patch persists the removal |
| VM update reconcile order | OK | no step is added or moved. The removal runs in the config step, at the start of the session update, before its power-state switch. A reconcile that writes a backup returns at the backup step, before the config step, so the removal waits for the next reconcile; the backup's trim keeps the backup step from writing a new backup for a VM that still carries a marker, or for its removal |
| Webhooks | OK | the guard and the image-name skip change Go rules in the existing validator and mutator, with no new webhook, marker or registration; Go, not CEL, because the guard compares the old and new object and depends on the requesting account |
| Feature gating | OK | the spec ships `Implemented` in this one PR, so no in-progress code needs a flag; see Rollout |
| Testing | OK | extends the existing test files (`virtualmachine_validator_unit_test.go`, `virtualmachine_mutator_unit_test.go`, `session_vm_update_test.go`, `backup_test.go`); adds no new `_unit_test.go` file, as spec 018 does |
| E2E ships with observable behavior | OK | the DevOps spec checks the presence guard; the VM lifecycle suite checks the removal after a create and the image-name skip; the Veeam suite checks the removal after a restore's create and update; all keep `experimental` |
| Tickets and WIKI links | OK | `vmop-3392`, `vmop-4454`, `vmop-4582` only; no internal links |
| Markdown | OK | no hard wrapping in the spec files or the guide |
| SDD | OK | spec, plan, tasks and model in this PR; epic vmop-3392; T002 to T008 tagged vmop-4454 |
| Coding style | OK | `.golangci.yml` import aliases and groups; the new helpers have a godoc; the new production Go lines fit in 80 columns; `make lint-go-full` reports no issues |

## Project structure

- `webhooks/virtualmachine/validation/`: the presence guard for the three markers.
- `webhooks/virtualmachine/mutation/`: the image-name skip on a marked create.
- `pkg/providers/vsphere/session/`: the removal of `restored-vm` and `failed-over-vm` in the VM update.
- `pkg/providers/vsphere/virtualmachine/`: the backup trim of the same two markers.
- `api/v1alpha6/`: the documentation of `RestoredVMAnnotation` and `FailedOverVMAnnotation` states WCP Service's RegisterVM update that sets each, its removal and its absence from backups.
- `docs/guides/backup-restore/`: the backup and restore guide states the same.
- `test/e2e/vmservice/vmservice/devops/`: the DevOps spec for the presence guard.
- `test/e2e/vmservice/vmservice/virtualmachine/`: the VM lifecycle specs for the removal and the image-name skip.
- `test/e2e/vmservice/vmservice/backuprestore/`: the Veeam specs expect `restored-vm` to be gone.

## API / CRD strategy

No API field, CRD schema or conversion change. Only the documentation of two existing annotation constants in `api/v1alpha6` changes, so `make generate-manifests` has nothing to regenerate. [`model.md`](./model.md) lists who sets each marker, who may change it, its lifetime and whether a backup includes it.

## Controller / webhook impact

- **Guard** (`webhooks/virtualmachine/validation/virtualmachine_validator.go`): `validateAnnotation` compares `restored-vm`, `failed-over-vm` and `imported-vm` with `annotationChanged` (presence and value) on a create and an update, for an account that is not privileged.
- **CD-ROM image name** (`webhooks/virtualmachine/mutation/virtualmachine_mutator.go`): `SetImageNameFromCdrom` returns when the VM carries one of the three markers, the same three that the create check (`validateImageOnCreate`) reads.
- **Removal** (`pkg/providers/vsphere/session/session_vm_update.go`): `UpdateVirtualMachine` calls `removeRestoreAndFailoverMarkers` before its power-state switch, so every branch (suspended, running task, paused by an admin, powered on or off) removes `restored-vm` and `failed-over-vm`.
- **Backup trim** (`pkg/providers/vsphere/virtualmachine/backup.go`): `trimBackupFields` deletes `restored-vm` and `failed-over-vm`; `isVMBackupUpToDate` applies the same trim to the VM it compares with the backup, so their removal writes no new backup.

No reconciler, RBAC or feature flag change.

## Test strategy

- Unit: tables for the guard in `virtualmachine_validator_unit_test.go` (each marker with an empty value added, removed and kept, by an SSO user and a service user); `virtualmachine_mutator_unit_test.go` (`SetImageNameFromCdrom` with each marker, with an empty value and with a value, and a CD-ROM entry that is not connected, and a create whose only annotation is not a marker, which still gets the image name from the CD-ROM).
- Integration (vcsim): `session_vm_update_test.go` (a VM that is powered on, powered off, suspended, paused by an admin or has a running task loses an empty `restored-vm` and a `failed-over-vm` with a value, and keeps other annotations; a VM with the values swapped loses both too; a VM keeps `imported-vm`); `backup_test.go` (both backup variants: the backup YAML lacks an empty `restored-vm` and a `failed-over-vm` with a value, or the values swapped, a second backup with them still on the VM writes nothing, and a backup after their removal is a no-op; the backup YAML keeps `imported-vm`).
- E2E, `test/e2e/vmservice/vmservice/devops/namespaces.go`: an SSO user with edit permission on the namespace may create a VM, but not one with an empty `restored-vm` (server-side dry run).
- E2E, `test/e2e/vmservice/vmservice/virtualmachine/virtualmachinelcm.go`, in a `Create markers` context:
  - a privileged account creates an image-based VM with an empty `restored-vm`, the create's response carries it, and VM Operator removes it when it next reconciles the VirtualMachine's configuration;
  - where VM Operator admits imageless creates, a privileged create with a connected CD-ROM and no image gets `spec.imageName` from the CD-ROM without a marker, and keeps it empty with `restored-vm` (server-side dry run).
- E2E, `test/e2e/vmservice/vmservice/backuprestore/veeam.go`: the restore of a lost VM as a new VM checks that `restored-vm` is gone when VM Operator next reconciles the VirtualMachine's configuration; the in-place restore checks the same after the RegisterVM update.
- All these E2E specs keep the `experimental` label.

## Rollout / migration

- Feature flag: none. WCP Service's RegisterVM and the mobility operator's import write the markers as privileged accounts, so the guard leaves their writes alone. The other changes apply to every VirtualMachine alike. A flag would only keep the defects on its off path.
- Upgrade: a VirtualMachine that carries `restored-vm` or `failed-over-vm` from an earlier release loses it as [`model.md`](./model.md) states, and its next backup leaves it out. A VirtualMachine whose last backup carries one of them gets one new backup.
- Behavior change: once `failed-over-vm` is removed, later updates of the VirtualMachine get the rules of any other VirtualMachine. With `MutableNetworks` off, a change of a network interface's name, network, external reference or MAC address is refused. With the incremental restore feature enabled, a privileged account's clear of the image needs the marker again. [`model.md`](./model.md#known-limitations) states both.
- Partner communication: tell backup and disaster recovery vendors that `restored-vm` and `failed-over-vm` no longer stay on a VirtualMachine after its restore or failover. VM Operator's backups no longer carry them either.
- Release note: state the removal of the two markers and their absence from backups. Also state the presence compare of the three markers, and the network interface rule after `failed-over-vm` is removed.
