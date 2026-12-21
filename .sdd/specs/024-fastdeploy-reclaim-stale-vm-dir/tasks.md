# Tasks: Fast Deploy Stale VM Directory Reclaim

- **Spec**: [`spec.md`](./spec.md)
- **Plan**: [`plan.md`](./plan.md)
- **Epic**: vmop-2345

## Phase 1 — Setup

- [x] T001 Add this spec under `.sdd/specs/024-fastdeploy-reclaim-stale-vm-dir/` and its row in `.sdd/INDEX.md`

## Phase 2 — Foundational

- None: the change shares no new infrastructure.

## Phase 3 — DevOps user: reclaim a stale directory

- [x] T002 [vmop-15591] Create the directory so an existing one fails, and reclaim a stale one when it is safe, in `pkg/providers/vsphere/vmlifecycle/create_fastdeploy.go`, with tests in `pkg/providers/vsphere/vmlifecycle/create_fastdeploy_test.go`
- [x] T003 [vmop-15591] Check a stale directory with and without a VM configuration file, and the directory of a VM created before, in `test/e2e/vmservice/vmservice/virtualmachine/vm_fastdeploy_stale_dir.go`, registered in `test/e2e/vmservice/vmservice_test.go`

## Phase Final — Polish

- None: the change adds no documentation outside this spec.
