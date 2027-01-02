# Tasks: Fast Deploy VM Directory Name

- **Spec**: [`spec.md`](./spec.md)
- **Plan**: [`plan.md`](./plan.md)
- **Epic**: vmop-2345

## Phase 1 — Setup

- [x] T001 Add this spec under `.sdd/specs/025-fastdeploy-vm-dir-name/` and its row in `.sdd/INDEX.md`

## Phase 2 — Foundational

- None.

## Phase 3 — Create the VM in a new directory

- [x] T002 [vmop-15591] Add the suffix in `pkg/providers/vsphere/vmprovider_vm.go` and make the directory create fail on an existing directory in `pkg/providers/vsphere/vmlifecycle/create_fastdeploy.go`, with tests in `pkg/providers/vsphere/vmprovider_vm_iso_test.go` and `pkg/providers/vsphere/vmlifecycle/create_fastdeploy_test.go`
- [x] T003 [vmop-15591] Check the flow in `test/e2e/vmservice/vmservice/virtualmachine/vm_fastdeploy_dir.go`, registered in `test/e2e/vmservice/vmservice_test.go`

## Phase Final — Polish

- None.
