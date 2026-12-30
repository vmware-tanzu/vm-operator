# Tasks: Direct Boot VMs from Blob Images

- **Spec**: [`spec.md`](./spec.md)
- **Plan**: [`plan.md`](./plan.md)
- **Epic**: vmop-4224

Story tickets are not assigned yet, so tasks carry no ticket tag. T014 assigns them before merge.

## Phase 1 — Setup

- [x] T001 Pin govmomi with the direct boot bindings in `go.mod`, `go.sum`, `test/e2e/go.mod` and `test/e2e/go.sum`.

## Phase 2 — Foundational

- [x] T002 [P] [US1] Map metadata and cached paths to `DirectBootInfo` in `pkg/vmconfig/directboot/directboot.go`, and require `shared: true` in `pkg/util/blobtemplate/blobtemplate.go`, with tests in each package.
- [x] T003 [P] [US2] Add the direct boot key helper in `api/v1alpha6/virtualmachine_extraconfig_keys.go` and the filter in `pkg/util/option_values.go`, with tests in `pkg/util/option_values_test.go`.

## Phase 3 — Create path (US1, US3)

- [x] T004 [US1] [US3] Look up the blob cache and metadata in `pkg/providers/vsphere/vmprovider_utils.go`. Add the gates, hardware version, guest ID, boot file version check and `DirectBootInfo` in `pkg/providers/vsphere/vmprovider_vm.go`. Test in `pkg/providers/vsphere/vmprovider_utils_test.go`, `vmprovider_vm_fast_deploy_test.go`, `vmprovider_vm_directboot_test.go` and `vmprovider_vm_guestid_test.go`.
- [x] T005 [US1] [US3] Route blob items to fast deploy and refuse class direct boot configurations for other images in `pkg/providers/vsphere/vmlifecycle/create.go` and `create_contentlibrary.go`, with tests in `create_fastdeploy_test.go`.

## Phase 4 — ExtraConfig keys and existing VMs (US2, US3)

- [x] T006 [US2] Reject the keys on VMs in `webhooks/virtualmachine/validation/virtualmachine_validator.go`, with tests in `virtualmachine_validator_unit_test.go`.
- [x] T007 [US3] Reject new class defaults in `webhooks/virtualmachineclass/validation/virtualmachineclass_validator_advanced.go`, and keep the keys raw in `api/v1alpha6/virtualmachineclass_advanced_helpers.go`, with tests in `virtualmachineclass_validator_unit_test.go` and `api/test/v1alpha6/class_advanced_test.go`.
- [x] T008 [US2] Never write or clear the keys, in `pkg/providers/vsphere/vmprovider_vm.go`, `pkg/providers/vsphere/session/session_vm_update.go` and `pkg/providers/vsphere/virtualmachine/extraconfig/managed.go`. Skip the boot disk resize in `pkg/providers/vsphere/session/session_vm.go`. Test in `vmprovider_vm_configspec_test.go`, `session_vm_update_test.go` and `managed_test.go`.
- [x] T009 [US2] Drop the keys on snapshot revert in `pkg/providers/vsphere/vmprovider_vmsnapshot.go`, with a test in `pkg/providers/vsphere/vmprovider_vm_snapshot_test.go`.

- [x] T017 [US2] Refuse to publish direct boot VMs in `controllers/virtualmachinepublishrequest/virtualmachinepublishrequest_controller.go`, and clear direct boot keys from published templates in `pkg/providers/vsphere/virtualmachine/extraconfig.go`, with tests in each package.
- [x] T018 [US1] Admit a blob image that is not ready in `webhooks/unifiedstoragequota/validation/unifiedstoragequota_validator.go`, with a test in `unifiedstoragequota_validator_unit_test.go`.
- [x] T019 [US2] Detect a direct boot VM by its image type in `pkg/util/vmopv1/image.go` and use it for the resize skip in `pkg/providers/vsphere/session/session_vm.go`, with tests in each package.

## Phase 5 — E2E and testbed checks

- [x] T010 [US1] Add the direct boot scenario in `test/e2e/vmservice/vmservice/virtualmachine/vm_directboot.go`, registered in `test/e2e/vmservice/vmservice_test.go`, with the fixtures described in `test/e2e/README.md`: `directboot-template`, and `directboot-with-disks` for a VM with a data disk. Cover the key rejection without a fixture.
- [ ] T011 [US1] Before merge, check that a diskless VM with guest ID `otherGuest64` boots on ESX 9.2. If not, change the default in `pkg/providers/vsphere/vmprovider_vm.go`.
- [ ] T012 [US1] Before merge, check datastore paths on vSAN. If vCenter does not translate them, convert the path in `vmCreateDirectBoot` in `pkg/providers/vsphere/vmprovider_vm.go`.
- [ ] T013 [US1] Run the E2E scenarios on a testbed that provides the blob items, confirm that `config.directBootInfo` reads back, and record the result in `research.md`. VM Operator falls back to the image type when it does not. Remove the `experimental` label once a CI testbed provides the items.

## Phase Final — Polish

- [ ] T014 Assign story tickets under vmop-4224 and add their tags to these tasks.
- [ ] T015 [P] Document blob images, the `metadata.json` contract and the bootstrap limitation in `docs/concepts/workloads/vm-controller.md`, and that `bootDiskCapacity` is ignored in `docs/concepts/workloads/vm.md` and `api/v1alpha6/virtualmachine_types.go`.
- [ ] T016 [P] [US2] Report existing direct boot keys in `status.extraConfig` in `pkg/providers/vsphere/vmlifecycle/update_status.go`, or keep the limitation in `spec.md`.
