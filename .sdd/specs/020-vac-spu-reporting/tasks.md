# Tasks: VM VolumeAttributesClass storage usage reporting

- **Spec**: [spec.md](spec.md)
- **Plan**: [plan.md](plan.md)
- **Epic**: vmop-3432
- **Shipping task ticket**: vmop-4429

## Phase 1 — Setup

- [x] T001 [vmop-4429] Clean the copied `v1alpha3` API: remove the conversion hub files, the conversion test that imports an internal module, and `doc.go`; normalize headers; drop `//nolint:kubeapilinter` directives (`external/storage-policy-quota/api/v1alpha3/`).
- [x] T002 [vmop-4429] Make `v1alpha3` the only storage version by removing the storage marker from `v1alpha2` (`external/storage-policy-quota/api/v1alpha2/`), then regenerate deepcopy and the external CRDs (`external/storage-policy-quota/api/v1alpha3/zz_generated.deepcopy.go`, `config/crd/external-crds/cns.vmware.com_storagepolicyquotas.yaml`, `config/crd/external-crds/cns.vmware.com_storagepolicyusages.yaml`).
- [x] T003 [vmop-4429] Switch consumers to `v1alpha3` (`pkg/manager/manager.go`, `pkg/util/kube/spq/spq.go`, `controllers/storage/storagepolicyquota/`, `controllers/virtualmachine/storagepolicyusage/`, `test/builder/`).

## Phase 2 — Foundational

- [x] T004 [vmop-4429] Add the VolumeAttributesClass record name, the class lookup for a quota, the class-to-quota mapper, the sync event, the typed sync request and the event-to-request mapper, and the VM watch handler (`pkg/util/kube/spq/spq.go`, `pkg/util/kube/spq/spq_context.go`).
- [x] T005 [vmop-4429] Add `SyncStorageUsageForVM`, gated by the capability, and call it from the VM controller (`pkg/util/vmopv1/vm.go`, `controllers/virtualmachine/virtualmachine/virtualmachine_controller.go`).

## Phase 3 — Report usage by actual policy source

- [x] T006 [vmop-4429] Create the VolumeAttributesClass-keyed VM records and watch class creation when the capability is enabled (`controllers/storage/storagepolicyquota/storagepolicyquota_controller.go`).
- [x] T007 [vmop-4429] Make the usage controller a typed controller on the sync request, report VMs to the record of their policy source, skip VMs with a class in the StorageClass record, add the index, and watch VM class changes to drain the old record (`controllers/virtualmachine/storagepolicyusage/storagepolicyusage_controller.go`).
- [x] T008 [vmop-4429] Unit and integration tests for T004 through T007, and enable the capability in both controller suites (`pkg/util/kube/spq/spq_test.go`, `pkg/util/kube/spq/spq_context_test.go`, `pkg/util/vmopv1/vm_test.go`, `controllers/storage/storagepolicyquota/`, `controllers/virtualmachine/storagepolicyusage/`).

## Phase Final — Follow-ups

- [ ] T009 Resolve the open questions in `spec.md` and assign tickets to T010 and T011.
- [ ] T010 E2E coverage that VM create, boot disk growth, and a class change are charged to the class's policy, together with the quota webhook change. Blocked on steps 3 and 4 of the design (`test/e2e/`).
- [ ] T011 Support VM snapshots on a VolumeAttributesClass, which are not yet supported: requested capacity calculation, the snapshot status API, the snapshot quota webhook, and the `vac-<vac>-vmsnapshot-usage` records. Needs its own spec because it changes `api/v1alpha6`.
