# Status contract: Snapshot-safe disk registration

No CRD fields, schema, or conversion rules change. Existing VM conditions report the following states:

| Condition | Status and reason | Meaning |
| --- | --- | --- |
| VirtualMachineDiskPromotionSynced | False / DiskPromotionRunning | Promotion is running, or its successful task completed within the last 30 seconds and the disk backings have not yet been updated. |
| VirtualMachineUnmanagedVolumesRegistered | False / PendingDiskPromotion | Disks that the disk promotion reconciler promotes still need promotion, or a promotion task is running. |
| VirtualMachineUnmanagedVolumesRegistered | False / PendingSnapshotConsolidation | A snapshot-backed disk still needs registration; its current delta backing cannot be registered. The message names the disk and states that deleting the VM's snapshots allows registration. |
| VirtualMachineUnmanagedVolumesRegistered | False / PendingRegistration | Existing registration work is unfinished. |
| VirtualMachineUnmanagedVolumesRegistered | True | All eligible disks are registered; excluded unclaimed disks do not prevent completion. |

An existing bound claim is complete regardless of a live snapshot delta. Pending, lost, and missing referenced claims are incomplete. Snapshot-backed disks without claims are excluded only when promotion is disabled; the FastDeploy feature flag does not affect this. PVC lookup failures are reported as ErrRegistration. No prior condition value is used to decide these states.
