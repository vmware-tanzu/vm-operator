# Tasks: Backup Version Annotation Guard

- **Spec**: [`spec.md`](./spec.md)
- **Plan**: [`plan.md`](./plan.md)
- **Epic**: vmop-3392

## Phase 1 — Setup

- [x] T001 Add this spec, with its model, under `.sdd/specs/023-backup-version-guard/` and its row in `.sdd/INDEX.md`

## Phase 2 — Foundational

- None: the change shares no new infrastructure.

## Phase 3 — DevOps user: the guard

- [x] T002 [vmop-4454] Refuse a create that sets `backup-version`, and an add, change or remove of it on an update, an empty value included, by an account that is not privileged in `webhooks/virtualmachine/validation/virtualmachine_validator.go`, with tests in `webhooks/virtualmachine/validation/virtualmachine_validator_unit_test.go`
- [x] T003 [vmop-4454] Check the refusal of a create and of an update for a DevOps user, and their admission for a privileged account, in `test/e2e/vmservice/vmservice/devops/namespaces.go`, with the shared VM's name passed in `test/e2e/vmservice/vmservice_test.go`

## Phase Final — Polish

- None: the change adds no documentation outside this spec.
