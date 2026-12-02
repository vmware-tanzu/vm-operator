# VM VolumeAttributesClass storage usage reporting

- **Feature branch**: `topic/brito-rafa/storage-mutability-spu`
- **Created**: 2026-11-30
- **Status**: Draft
- **Epic**: vmop-3432
- **Task**: vmop-4429
- **Design**: WIKI page 3144875461 — "VM VolumeAttributesClass Storage Quota", step 2

## Background

A VM can take its storage policy from a VolumeAttributesClass instead of its StorageClass when the StoragePolicyMutability capability is enabled. The storage quota framework charges the policy that owns a resource, so VM Operator must report a VM's reserved and used capacity against the same policy source that the quota webhook resolves for it. Today VM usage is only reported per StorageClass, so a VM that has a VolumeAttributesClass is reported against the wrong policy, and a reservation made against the VolumeAttributesClass's policy is never released from it.

## Goals

- When the StoragePolicyMutability capability is enabled, the capacity of a VM MUST be reported to the usage record of its actual policy source: the VolumeAttributesClass's record if the VM has a VolumeAttributesClass, otherwise the StorageClass's record. A VM MUST NOT be reported to both.
- When the capability is enabled, every StoragePolicyQuota MUST have a VM usage record for each VolumeAttributesClass backed by the quota's storage policy, keyed by the VolumeAttributesClass and not by a StorageClass.
- A VolumeAttributesClass created after a StoragePolicyQuota MUST also get its usage record, without waiting for another change to the quota.
- A VM that gains a VolumeAttributesClass or moves to another one MUST drop out of the totals of the record it no longer belongs to, without depending on any other event for that record.
- When the capability is disabled, behavior MUST be unchanged: no VolumeAttributesClass usage records are created or reported, and every VM is reported by its StorageClass.
- VM Operator MUST consume the `v1alpha3` version of the storage policy quota API, which adds the VolumeAttributesClass name to the usage record.

## Non-goals

- VM snapshots on a VolumeAttributesClass. See Known limitations.
- Enforcement of quota by the quota webhook in the storage policy quota service, and the webhook that handles a VolumeAttributesClass change on a VM (steps 3 and 4 of the design).
- Removing usage records of deleted VolumeAttributesClasses. StorageClass records are not removed today either.
- Usage of PersistentVolumeClaims, which the CSI driver reports.

## Known limitations

- **VM snapshots on a VolumeAttributesClass are not yet supported.** A VM that has a VolumeAttributesClass can still be snapshotted, and nothing blocks it, but the capacity of its snapshots is requested and reported against the storage policy of the VM's StorageClass, not the one of its VolumeAttributesClass. No VolumeAttributesClass usage record exists for snapshots. When the two policies differ, the space of a snapshot is charged to a different policy than the one the VM's own disks are charged to. Supporting this changes the snapshot status API, the requested capacity calculation, and the snapshot quota webhook, so it is delivered separately.

## Acceptance criteria

- With the capability enabled, a VM with a VolumeAttributesClass is counted in exactly one usage record: the one keyed by its VolumeAttributesClass. The record keyed by its StorageClass no longer includes it.
- With the capability enabled, creating a StoragePolicyQuota for a policy results in a VM usage record per StorageClass and per VolumeAttributesClass backed by that policy. A VolumeAttributesClass of another policy results in none.
- With the capability enabled, creating a VolumeAttributesClass for the policy of an existing StoragePolicyQuota results in its VM usage record.
- With the capability enabled, changing a VM from one VolumeAttributesClass to another reduces the first record by the VM's capacity and increases the second by it, with no further events.
- With the capability disabled, the set of usage records and their reported totals are identical to those before this change, even if VolumeAttributesClasses exist.
- Snapshot usage records and totals are identical to those before this change, with the capability enabled or not.

