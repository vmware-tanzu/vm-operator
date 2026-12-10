# Implementation plan: VM VolumeAttributesClass storage usage reporting

- **Spec**: [spec.md](spec.md)
- **Epic**: vmop-3432
- **Date**: 2026-11-30

## Summary

Move the vendored storage policy quota API to `v1alpha3`, have the quota controller create VolumeAttributesClass-keyed VM usage records, and have the usage controller report each VM to the record of its actual policy source. All new behavior is gated by `Features.StoragePolicyMutability`.

## Technical context

- Root Go module; controller-runtime v0.25.
- `external/storage-policy-quota` gains `api/v1alpha3`. The copy that came from the service's own repository was cleaned to match this repository: the conversion hub files and the test that imports an internal module were removed, the `doc.go` that duplicated package markers was removed, license headers were normalized, and `//nolint:kubeapilinter` directives were dropped (that linter only runs against `api/v1alpha6`, and `nolintlint` rejects unused directives).
- Modified: `controllers/storage/storagepolicyquota/`, `controllers/virtualmachine/storagepolicyusage/`, `controllers/virtualmachine/virtualmachine/`, `pkg/util/kube/spq/`, `pkg/util/vmopv1/`, `pkg/manager/`, `test/builder/`, and `config/crd/external-crds/` (generated).
- The E2E suite stays on `v1alpha1`, which the API server keeps serving.

## Constitution check

| Rule | Result |
|------|--------|
| API and CRD compatibility | External API only. `v1alpha3` is the storage version in the generated test CRDs, and `v1alpha2` no longer carries the storage marker. Nothing in `api/` changes. |
| Thin controllers / provider boundary | Controllers orchestrate. Naming, lookup, key encoding, mappers and the VM watch handler live in `pkg/util/kube/spq`. No vSphere calls. |
| Fan-out | Usage records are written with `CreateOrPatch` and a controller reference to the quota, as for StorageClass records. Status is written with a merge patch per record; each record has a single writer. |
| Feature gates | Read from the context at reconcile or send time. The VAC watches are registered only when the capability is enabled at startup; a capability change restarts the pod. |
| Reconcile semantics | Level-triggered: each reconcile recomputes a record from the current VMs. |
| Tests and E2E | See below. E2E is deferred, with the reason recorded below. |
| Copyright, errors, references | Current headers, contextual errors, no internal links (the design is cited as a wiki page ID). |

## Design

### Records and keys

- StorageClass record names are unchanged: `<sc>-vm-usage` and `<sc>-vmsnapshot-usage`.
- VolumeAttributesClass VM record: `vac-<vac>-vm-usage`, with `storageClassName` empty, `volumeAttributesClassName` set, and the policy ID of the quota. The `vac-` prefix follows the CSI driver's naming for PersistentVolumeClaims.
- All records for a quota keep the same extension name, since the quota framework consolidates by extension name.

### Event and request

The usage controller is driven by events on a channel. A `reconcile.Request` can only identify an object by namespace and name, and `EnqueueRequestForObject` discards everything else on the event. That is not enough here, because a StorageClass and a VolumeAttributesClass are different objects that can share a name.

The event therefore carries the kind of its storage policy source as the kind of the event object (`StorageClass` or `VolumeAttributesClass`, set as the object's TypeMeta and read with `GetObjectKind`). A map function turns the event into a typed request that holds the namespace, the kind and the name, and the usage controller is a typed controller (`controller.NewTyped`) that reconciles that request. The kind is an explicit field end to end, so nothing is encoded into a name and a StorageClass and a VolumeAttributesClass with the same name are different requests. The VM watch below produces the same request type.

This changes the reconcile and `ReconcileNormal` signatures of the usage controller, and the tests that call them.

### Sender

`SyncStorageUsageForVM` replaces the VM controller's direct call. It always syncs the VM's StorageClass, as before, since that sync also covers VM deletion and snapshots. When the capability is enabled and the VM has a VolumeAttributesClass it also syncs the VolumeAttributesClass. `SyncStorageUsageForStorageClass` is for callers that only know a StorageClass name, which is the VirtualMachineSnapshot controller: it reports snapshot usage per StorageClass, including the StorageClass of a PersistentVolumeClaim, and has no VM to pass.

### Draining the old record

`spec.storageClass` is immutable, but `spec.volumeAttributesClassName` is not, and the VM only knows its current value. When the capability is enabled, the usage controller also watches VMs with a handler that acts only on updates that change `spec.volumeAttributesClassName`. The update event carries the old and the new object, so the handler enqueues the old class, the new class, and the VM's StorageClass. This needs no status field, annotation, or fan-out to all records, and it does not depend on the VM controller running again.

### Reporting

- A request for a StorageClass lists VMs by `spec.storageClass`. With the capability enabled, VMs that have a VolumeAttributesClass are skipped when summing the VM record, because they are reported against their VolumeAttributesClass. The snapshot record still receives the unfiltered VM list, so snapshot behavior is unchanged.
- A request for a VolumeAttributesClass lists VMs by a new `spec.volumeAttributesClassName` index and reports them to the VolumeAttributesClass record. It is ignored when the capability is disabled. A missing record is an error and is retried, as for StorageClasses.
- The index is registered only when the capability is enabled, like the VM watch and the quota controller's VolumeAttributesClass watch, and only indexes VMs that have a VolumeAttributesClass.
- The sync request knows the name of its record and whether a record is keyed by it (`SyncRequest.VMUsageName` and `IsKeyOf`), and the usage controller returns an error instead of reporting to a record that is not keyed by the request. The name of a StorageClass's record (`<sc>-vm-usage`) and of a VolumeAttributesClass's (`vac-<vac>-vm-usage`) collide when a StorageClass is named `vac-<name>` and a VolumeAttributesClass `<name>`. Whichever record exists first stays: the quota controller's `CreateOrPatch` of the other one is rejected, by the owner check when another quota owns the record and by the immutable `storageClassName` when the same quota does, which is a rule of the CRD and not of this operator. Nothing stops the usage controller from fetching that record by name, though, so this check keeps the usage of the other one's VMs from being written to it. A name that cannot collide, using a suffix the StorageClass side never produces, was rejected to keep the `vac-` naming convention of the design, which follows the CSI driver's.

### Quota controller

When the capability is enabled, after the StorageClass records, the controller lists VolumeAttributesClasses whose policy ID matches the quota and creates the VM record for each. A watch on VolumeAttributesClass creation maps the class to every quota with the same policy ID, across namespaces, so a class created later gets its records. Updates and deletes are ignored: the parameters of a VolumeAttributesClass, where the policy ID lives, are immutable, and records are not removed on deletion.

## Test strategy

- Unit (`testlabels.Controller`): quota controller records with the capability off and on (including the snapshot carve-out and patching an existing record without losing its status); usage controller totals for StorageClass and VolumeAttributesClass requests, the drained record, a missing record, and the capability off; shared utilities for naming, lookup, the event to request mapping, and the VM watch handler; the sender with the capability off and on.
- Integration (`testlabels.EnvTest`): a VolumeAttributesClass created after the quota produces its record; a VM moving between classes moves its capacity with no explicit signal for the old class. The suites enable the capability so that the real watches are registered. The capability-off path is covered by the unit tests, since a suite registers its controller once.
- Mutation checks were run on the two properties that matter most: skipping VMs that have a VolumeAttributesClass, and enqueuing the old class.
- E2E: deferred. The effect users observe is quota being charged to the right policy, which also needs the quota webhook change (step 3) and the VolumeAttributesClass change handler (step 4). The design assigns E2E coverage to step 4. This follow-up is called out in the PR.

## Rollout and risks

- The capability defaults to off, so behavior is unchanged until it is enabled.
- VM Operator now reads and writes the quota API at `v1alpha3`, regardless of the capability. The storage policy quota CRDs on the Supervisor must serve `v1alpha3` before this ships. Compiled against `v1alpha2` this was not a concern.
- The reservation held by the webhook (against the StorageClass policy today) and the one reported here (against the VolumeAttributesClass policy) differ until step 3 ships, so the capability should stay off until then (see the open question in the spec).
- VM snapshots on a VolumeAttributesClass are not yet supported. Their capacity is still requested and reported against the StorageClass's policy, so it can be charged to a different policy than the VM's disks, and nothing blocks the snapshot.
- Records of deleted VolumeAttributesClasses remain.
