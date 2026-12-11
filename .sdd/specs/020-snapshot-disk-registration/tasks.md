# Tasks: Snapshot-safe disk registration

- **Spec**: [spec.md](./spec.md)
- **Plan**: [plan.md](./plan.md)

- [x] T001 [vmop-4398] Distinguish excluded, registered, and pending snapshot disks in `pkg/vmconfig/volumes/unmanaged/register/unmanagedvolumes_register.go`.
- [x] T002 [vmop-4398] Add regression and transition tests in `pkg/vmconfig/volumes/unmanaged/register/unmanagedvolumes_register_test.go` and `pkg/vmconfig/diskpromo/diskpromo_reconciler_test.go`.
- [x] T003 [vmop-4398] Add an experimental linked-clone snapshot lifecycle scenario in `test/e2e/vmservice/vmservice/virtualmachine/vm_snapshot.go`.
- [x] T004 [vmop-4398] Run package tests and compile the E2E suite; record results here.
- [x] T006 [vmop-4258] Extend `test/e2e/vmservice/vmservice/virtualmachine/vm_snapshot.go` to cover queued snapshots with Online and Offline promotion and bound claims after snapshot deletion.
- [x] T007 [vmop-4258] Cover inherited multi-level backings in `pkg/vmconfig/diskpromo/diskpromo_reconciler_test.go` and document the API contract in `research.md`.
- [x] T008 [vmop-4398] Address review findings: share `diskpromo.GetChildDisks` with registration, block unclaimed snapshot-backed disks unless promotion is disabled, add an actionable `PendingSnapshotConsolidation` message, and stop a stale successful promotion task from blocking resubmission, let a later successful promotion task supersede an older errored one, treat a disk with an empty `VDiskId` as a non-FCD in disk promotion, defer snapshot-disk PVC reads until after the registration early returns, and skip the E2E scenario when the VM is not deployed as a linked clone.
- [x] T009 [vmop-4398] Address PR review: resubmit promotion immediately when a successful task leaves child disks instead of waiting 30 seconds, so no operator time is compared with vCenter task times; compute pending promotion only where the registration condition is set; reflow the snapshot wait comment.
- [ ] T005 [vmop-4398] Validate on WCP, remove the scenario's experimental label, and resolve the owning epic in `spec.md` and `plan.md` before merge.

## Validation results (2026-10-30)

- `go test ./pkg/vmconfig/diskpromo ./pkg/vmconfig/volumes/unmanaged/register`: passed, including disabled-promotion snapshot lifecycle, existing PVC states, lookup errors, and promotion-to-registration transition coverage.
- From `test/e2e`: `go test ./vmservice -v -ginkgo.dry-run -ginkgo.focus='snapshot disk registration lifecycle' -ginkgo.no-color`: passed, selecting all three promotion modes. This compiles the suite and verifies test registration; it does not exercise a cluster.
- `git diff --check`: passed. Changed imports formatted with the repository's goimports local prefixes.
- Lint unavailable: installed golangci-lint was built with Go 1.24 and refuses the repository's Go 1.26.8 target. CI or a compatible linter must run it.
- WCP validation has not been run; the new E2E scenario remains experimental.
- Live vCenter API promotion checks passed for a three-level inherited chain online and a four-level chain with a target-owned snapshot offline. Snapshot identities were preserved; see `research.md` for evidence and limitations.

## Validation results (2026-11-18)

- `make lint-go`: 0 issues.
- `go test ./pkg/providers/vsphere/... ./pkg/vmconfig/... ./pkg/util/volumes/... ./controllers/virtualmachine/...`: passed.
- `go test ./controllers/virtualmachinesnapshot/`: one resourceVersion conflict in the nested snapshot deletion test's own status update on the first run; passed on rerun.
- From `test/e2e`: `go vet ./vmservice/vmservice/virtualmachine/`: passed. WCP validation has not been run; the scenario remains experimental.

## Validation results (2026-11-28, after rebasing on upstream/main)

- `GOTOOLCHAIN=auto make lint-go`: 0 issues. Upstream now targets Go 1.27.4, so the local golangci-lint was rebuilt.
- `go test ./pkg/providers/vsphere/... ./pkg/vmconfig/... ./pkg/util/volumes/... ./controllers/virtualmachine/... ./controllers/virtualmachinesnapshot/...`: all 36 packages passed.
- The superseded-error cases fail when the fix is disabled, so they cover the regression.
- From `test/e2e`: `go vet ./vmservice/vmservice/virtualmachine/`: passed. The E2E scenario has not been re-run since these changes.

## Validation results (2026-12-03, PR review fixes)

- `GOTOOLCHAIN=auto make lint-go`: 0 issues.
- `go test ./pkg/providers/vsphere/... ./pkg/vmconfig/... ./pkg/util/volumes/... ./controllers/virtualmachine/... ./controllers/virtualmachinesnapshot/...`: all 36 packages passed.
- The E2E scenario has not been re-run since these changes.

## Follow-up

- vmop-4512: share one promotable-disk definition between disk promotion and unmanaged volume registration, computed once in the volume utilities. Not part of this change.
