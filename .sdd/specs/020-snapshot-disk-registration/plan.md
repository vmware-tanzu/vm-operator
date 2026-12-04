# Implementation Plan: Snapshot-safe disk registration

- **Spec**: [spec.md](./spec.md)
- **Epic**: TBD (see the spec's open question)
- **Bugs**: vmop-4398, vmop-4258

## Approach

Retain the backing-state check after promotion task success. If child disks remain, fall through so they are promoted again, or the condition is removed when promotion is disabled. A promotion with no work completes successfully, so resubmitting after stale backings costs at most one no-op task. This keeps a stale task from blocking promotion until it ages out of the recent task list, without comparing the operator's clock to vCenter task times.

In the unmanaged volume registration reconciler, decide whether promotion is pending with the disk promotion reconciler's own child-disk selection (`diskpromo.GetChildDisks`), so both reconcilers agree on which disks will be promoted. Exclude snapshot deltas from registration but compute their pending state separately: existing claims must be bound; unclaimed disks block unless promotion is disabled. The pending condition message names the disk and states that deleting the VM's snapshots allows registration. Inspect PVC state directly, not a prior VM condition. Continue checking outstanding CnsRegisterVolumes before reporting registration complete.

## Constitution check

| Rule | Treatment |
| --- | --- |
| API compatibility and generated manifests | No API or schema changes. |
| Controller boundaries and reconcile order | Business logic remains in existing vmconfig packages; no order change. |
| Feature flags | Existing FastDeploy and AllDisksArePVCs gates remain in the provider; no new flag. |
| Conditions | New decisions use disk properties, configuration, and PVC state; conditions report the result. Existing snapshot consumers are unchanged. |
| Tests | Extend external-package reconciler tests and the existing snapshot E2E suite. |
| E2E validation | New scenario carries experimental until validated on a WCP cluster. |
| Traceability | Shipping tasks reference vmop-4398. Owning epic is unresolved, so the spec remains Draft. |

## Validation

Run the diskpromo and unmanaged volume registration suites. Cover disabled promotion with and without snapshots, bound/pending/missing PVCs, API read failures, and the stale-to-promoted-to-registered transition. Compile the E2E suite and run the experimental linked-clone snapshot regression on a cluster with FastDeploy and AllDisksArePVCs enabled. Verify the linked-clone precondition so a full clone cannot produce a false pass.

The E2E table covers Disabled, Online, and Offline. Enabled cases start powered off in Online mode, queue a snapshot and verify it stays uncreated, then power on or switch to Offline. When a created snapshot is first observed, assert promotion synced, registration complete, and all claims bound without retrying away a prerequisite failure. Create a second snapshot and delete both, checking the claims remain bound. The powered-off, memory-less snapshots use the existing snapshot status helpers; online mode likewise uses memory-less snapshots.

See [research.md](./research.md) for the distinction between an inherited backing chain and snapshots owned by the target VM. No expansion of VM Operator's existing promotion policy for target-owned snapshots is included.

## Rollout and limitations

No migration or default change. Existing broken registrations require separate recovery. With AllDisksArePVCs enabled, a VM with promotion enabled whose unmanaged disks are backed by snapshots taken outside VM Operator now blocks new VM Operator snapshots until those snapshots are deleted; previously such disks were silently skipped and reported as registered. Keep the E2E test experimental until hardware validation succeeds. No new dependencies.
