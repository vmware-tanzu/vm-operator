# Feature Specification: Snapshot-safe disk registration

- **Created**: 2026-10-30
- **Status**: Draft
- **Epic**: TBD
- **Bugs**: vmop-4398, vmop-4258

## Problem and goals

Taking a snapshot of a Fast Deploy linked clone with promotion disabled must not register its temporary delta backing as a PVC. Deleting that snapshot removes the delta file and would leave registration permanently pending. Snapshot creation and deletion must continue to work without requiring promotion.

With promotion enabled, a queued snapshot must wait for both promotion and registration. Promotion completing alone does not imply that the boot-disk PVC is bound. Both bugs can otherwise register a temporary snapshot delta and fail after its deletion.

## Acceptance criteria

1. With AllDisksArePVCs enabled, a powered-off linked clone with promotion disabled can create two snapshots and delete both without acquiring a boot-disk PVC or CnsRegisterVolume.
2. Snapshot delta files are never submitted for registration. A snapshot-backed disk with an existing bound PVC remains registered. An existing unbound or missing claim still reports pending registration, even if promotion is disabled.
3. Unclaimed snapshot-backed disks do not block registration when promotion is explicitly disabled, because they may be linked clones whose ancestry the snapshot hides. In every other case, including full clones with FastDeploy disabled, unregistered snapshot-backed disks report `PendingSnapshotConsolidation` with a message naming the disk and stating that deleting the VM's snapshots allows registration.
4. A successful promotion task does not report promotion synced while the VM's disk backings still show child disks. Promotion is submitted again instead, which completes without work if the backings were only stale; if promotion has since been disabled, the promotion condition is removed. No comparison is made between the operator's clock and vCenter task times. Once updated backings are observed, registration proceeds through PVC creation and binding before reporting complete.
5. Registration waits for promotion only for the disks the disk promotion reconciler promotes (file-based FlatVer2 and SeSparse disks with a parent that are not in a snapshot), regardless of the FastDeploy feature flag. Linked clones with other backing types never block registration.
6. Pending registration objects continue to prevent premature completion. Read errors are surfaced rather than interpreted as completed registration.
7. For both online and offline promotion, a snapshot queued while online promotion is blocked by the VM being powered off remains uncreated. After enabling the appropriate power state/mode, it becomes ready only with promoted disks and bound PVCs. A second snapshot and deletion of both preserve bound PVCs.
8. An inherited multi-level backing chain remains a promotion candidate when the deployed VM has no snapshots of its own. An immediate parent is sufficient to detect this dependency; walking ancestor filenames is not required. Simulator tests validate selection and stale-backing handling, not ESXi consolidation or source-image snapshot preservation.

## Non-goals

Repairing PVCs or CNS objects already created against deleted delta files; changing the VM reconcile order; inferring linked-clone ancestry from datastore directory names; changing public API fields.

## Open questions

- [NEEDS CLARIFICATION: vmop-4398 has no Epic Link in the retrieved issue. Supply the owning epic before moving this draft to merge-ready status.]
- The ticket also reports a snapshot deletion delay with an unknown cause. The E2E test must verify deletion; this change does not claim to diagnose an unrelated finalizer issue.
