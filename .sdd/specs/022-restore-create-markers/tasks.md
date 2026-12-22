# Tasks: Restore and Failover Markers Limited to One Request

- **Spec**: [`spec.md`](./spec.md)
- **Plan**: [`plan.md`](./plan.md)
- **Epic**: vmop-3392

## Phase 1 — Setup

- [x] T001 Add this spec, with its model, under `.sdd/specs/022-restore-create-markers/` and its row in `.sdd/INDEX.md`

## Phase 2 — Foundational

- None: the changes share no new infrastructure.

## Phase 3 — DevOps user: the presence guard

- [x] T002 [vmop-4454] Compare the three markers by presence in `webhooks/virtualmachine/validation/virtualmachine_validator.go`, with tests in `webhooks/virtualmachine/validation/virtualmachine_validator_unit_test.go`
- [x] T003 [vmop-4454] Check the guard for a DevOps user in `test/e2e/vmservice/vmservice/devops/namespaces.go`

## Phase 4 — CSP admin: the image-name skip, the removal and the backup trim

- [x] T004 [P] [vmop-4454] Fill no `spec.imageName` from a CD-ROM entry on a create with a marker in `webhooks/virtualmachine/mutation/virtualmachine_mutator.go`, with tests in `webhooks/virtualmachine/mutation/virtualmachine_mutator_unit_test.go`
- [x] T005 [P] [vmop-4454] Remove `restored-vm` and `failed-over-vm`, and keep `imported-vm`, in the VM update in `pkg/providers/vsphere/session/session_vm_update.go`, with tests in `pkg/providers/vsphere/session/session_vm_update_test.go`
- [x] T006 [P] [vmop-4454] Leave `restored-vm` and `failed-over-vm` out of backups, and keep `imported-vm` in them, in `pkg/providers/vsphere/virtualmachine/backup.go`, with tests in `pkg/providers/vsphere/virtualmachine/backup_test.go`
- [x] T007 [vmop-4454] Check the removal after a create and the image-name skip in `test/e2e/vmservice/vmservice/virtualmachine/virtualmachinelcm.go`, and the removal after a RegisterVM create and update in `test/e2e/vmservice/vmservice/backuprestore/veeam.go` and `.sdd/specs/010-veeam-e2e-backup-restore/plan.md`

## Phase Final — Polish

- [x] T008 [vmop-4454] Document the lifetime of `restored-vm` and `failed-over-vm` in `api/v1alpha6/virtualmachine_types.go` and `docs/guides/backup-restore/README.md`
