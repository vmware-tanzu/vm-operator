# Feature Specification: VirtualMachineInfraMigration Status on VirtualMachine

- **Feature branch**: `topic/brito-rafa/vmim-status-on-vm`
  - **PR target**: `vmware-tanzu/vm-operator`
- **Created**: 2026-10-30
- **Status**: Draft
- **Epic**: vmop-3432

---

## Summary

The mobility operator migrates a VirtualMachine to target infrastructure (a resource pool and/or storage policies for the VM home and its volumes) through a `VirtualMachineInfraMigration` resource. The migration resource has the same namespace and name as the VirtualMachine it migrates, and reports its overall outcome in a `Ready` condition on its own status.

A DevOps user looking at a VirtualMachine has no way to tell that such a migration has converged without also finding and reading the migration resource. This feature surfaces that outcome on the VirtualMachine itself: VM Operator mirrors the migration's `Ready` condition, when it describes the migration's current generation, onto the VirtualMachine's status as a `VirtualMachineInfraMigrationReady` condition, and, only when the migration is ready, records the VolumeAttributesClass the VirtualMachine is now configured to in a new `status.volumeAttributesClassName` field. The migration reports the storage policy of the VirtualMachine's home directory rather than a VolumeAttributesClass name, so the field is the VolumeAttributesClass on the cluster that refers to that policy, and it must also be the one named in the VirtualMachine's `spec.volumeAttributesClassName`.

A change to a VirtualMachine's `spec.volumeAttributesClassName` is turned into a `VirtualMachineInfraMigration` by the mobility operator, which watches the VirtualMachine objects, and the migration starts the storage migration right away. The migration could be short-lived and might be eventually deleted: the `VirtualMachineInfraMigrationReady` condition describes it while it exists and is removed when it is gone, while `status.volumeAttributesClassName`, which only VM Operator writes, is the durable record and is kept.

```mermaid
sequenceDiagram
    autonumber
    actor Dev as DevOps user
    participant VMOp as VM Operator
    participant VMIM as VMIM controller

    Dev->>VMOp: edit spec.volumeAttributesClassName on the VM
    VMOp-->>VMIM: VM change (watched)
    VMIM->>VMIM: create the VMIM and start the storage migration
    VMIM-->>VMOp: Ready condition (watched)
    VMOp->>VMOp: mirror it as VirtualMachineInfraMigrationReady
    VMOp->>VMOp: Ready=True, so record status.volumeAttributesClassName
    Note over VMOp,VMIM: the VMIM is eventually deleted
    VMOp->>VMOp: remove VirtualMachineInfraMigrationReady, keep the field status.volumeAttributesClassName
```

The migration also applies the encryption that its target storage policy requires, with the key VM Operator resolves, for the VM home and for each attached PVC that specifies `spec.volumeAttributesClassName`. A detached PVC has its own migration resource and is handled by CSI. So, for an existing VirtualMachine that specifies `spec.volumeAttributesClassName`, VM Operator no longer encrypts it, or writes a storage policy on its disks, because that storage policy is encrypted: the migration does both for the VM home and PVC-backed disks, and repeating them would duplicate its work and could race with it. A disk with no PVC, such as a fast-deploy disk, is not covered by the migration, so it is left as it is. VM Operator still encrypts for a vTPM, still takes whether the VirtualMachine is encrypted from the VolumeAttributesClass's storage policy, and re-keys the VM home and attached PVC disks to the key it resolves once the migration is complete, since a migration to another datastore keeps the current key.

The behavior is inert unless the `StoragePolicyMutability` capability is enabled for the Supervisor.

The `VirtualMachineInfraMigration` `v1alpha4` CRD is guaranteed to be installed when the `StoragePolicyMutability` capability is enabled.

---

## Goals

- When the capability is enabled, VM Operator MUST watch `VirtualMachineInfraMigration` resources.
- When a VirtualMachine with the same namespace and name as a `VirtualMachineInfraMigration` exists and is not being deleted, VM Operator MUST mirror the migration's `Ready` condition onto that VirtualMachine's status as the `VirtualMachineInfraMigrationReady` condition, whatever the condition's status (`True`, `False`, or `Unknown`), provided it describes the migration's current generation (the condition's `observedGeneration` has caught up to the migration's `metadata.generation`). The migration's other conditions (`Validated`, `StorageInSync`, `ComputeInSync`, and any the mobility operator adds) are not mirrored, so the VirtualMachine API does not depend on the mobility operator's condition vocabulary.
- The `VirtualMachineInfraMigrationReady` condition MUST be removed from the VirtualMachine when the migration stops reporting a `Ready` condition, or when its `Ready` condition no longer describes the migration's current generation, so that the VirtualMachine does not keep reporting an outcome of the migration's previous spec.
- Only when a `VirtualMachineInfraMigration` has a `Ready` condition with status `True` that describes its current generation (the `Ready` condition's `observedGeneration` has caught up to the migration's `metadata.generation`), and a VirtualMachine with the same namespace and name exists and is not being deleted, VM Operator MUST set the VirtualMachine's `status.volumeAttributesClassName` to the name of the VolumeAttributesClass whose storage policy ID (`parameters["storagePolicyID"]`) is the migration's `spec.targetStorage.homeStoragePolicyID`, provided that VolumeAttributesClass is also the one in the VirtualMachine's `spec.volumeAttributesClassName`. When several VolumeAttributesClasses refer to the same policy, the one in the VirtualMachine's spec decides.
- VM Operator MUST NOT write `status.volumeAttributesClassName` when the migration has no `spec.targetStorage.homeStoragePolicyID`, when no VolumeAttributesClass refers to that policy, or when the VirtualMachine's `spec.volumeAttributesClassName` is unset or is not one of the VolumeAttributesClasses that refer to it. The last two cases most likely mean that the spec was edited again and the mobility operator has not picked it up yet, so VM Operator MUST NOT treat them as an error: it MUST still mirror the `Ready` condition, and it writes nothing until the VirtualMachine's spec, the migration, or the VolumeAttributesClasses change.
- VM Operator does not pause the reconciliation of a VirtualMachine while a `VirtualMachineInfraMigration` for it exists and is not ready (for example its `Ready` condition is `False`), and does not add a validation that rejects a change to the VirtualMachine's `spec.volumeAttributesClassName` while the migration is running. Neither is needed: VM Operator already skips reconciling a VirtualMachine's spec while a task is running on it in vSphere (including DRS activity), which is enough to avoid concurrent operations on the VirtualMachine.
- The mirrored condition's status, reason, and message MUST be copied from the migration's `Ready` condition (from VMIM .status.conditions to VM .status.conditions) so that a user can read the outcome from the VirtualMachine alone. The mirrored message MUST be followed by a reference to the migration, in the form `<message> @ VirtualMachineInfraMigration/<name>`, so that a user can tell which resource the condition came from. A `Ready` condition without a message is mirrored with only the reference as its message. A `Ready` condition without a reason is mirrored with the status as its reason, because a condition's reason must not be empty. If the message followed by the reference would be longer than a condition message can be (32768 characters), the migration's message MUST be truncated so that the reference is always present. The migration condition's `observedGeneration` MUST NOT be copied, since it refers to the migration's generation rather than the VirtualMachine's.
- Mirroring MUST NOT overwrite or drop any condition on the VirtualMachine other than the mirrored `Ready` condition, including conditions written concurrently by the VirtualMachine controller.
- Re-reconciling a migration whose `Ready` condition is unchanged MUST NOT change the VirtualMachine (in particular, the mirrored condition's last transition time MUST NOT move).
- VM Operator SHOULD log at Info level only when the status of the mirrored condition changes (including it being added or removed) or `status.volumeAttributesClassName` is newly recorded, so that reconciling an unchanged migration, or one whose `Ready` condition only changed its reason or message, does not write to the log at the default verbosity.
- If the VirtualMachine is created after the migration's `Ready` condition was set, the condition MUST still be mirrored once the VirtualMachine exists.
- When the `VirtualMachineInfraMigration` is deleted, VM Operator MUST remove the `VirtualMachineInfraMigrationReady` condition from the VirtualMachine, because it would otherwise describe a resource that no longer exists, and this includes a migration that was deleted while VM Operator was not running. It MUST NOT clear `status.volumeAttributesClassName` in any case, because that field describes what the VirtualMachine is configured to, not the migration.
- When the capability is disabled, VM Operator MUST NOT start the controller and MUST NOT require the `VirtualMachineInfraMigration` API to be present.
- For an existing VirtualMachine that specifies `spec.volumeAttributesClassName`, and for the disk of an attached PVC that specifies it, VM Operator MUST NOT encrypt the VirtualMachine or the disk because the storage policy of the VolumeAttributesClass is encrypted, and MUST NOT write a storage policy on its disks, since the migration does both for the VM home and PVC-backed disks. A disk with no PVC is not covered by the migration, and is left as it is. It MUST still encrypt a VirtualMachine for a vTPM, as under a StorageClass. A VirtualMachine that is being created is not affected, and is encrypted from its storage policy as before.
- Whether a VirtualMachine or an attached PVC is encrypted MUST be taken from the storage policy of its VolumeAttributesClass when it specifies one and the capability is enabled, and otherwise from its StorageClass, so that a VirtualMachine the migration encrypted is not reported as invalid for lacking an encrypted StorageClass or a vTPM. `spec.crypto.encryptionClassName` MUST be validated against that storage policy. An error resolving the VolumeAttributesClass MUST be returned, not ignored.
- VM Operator MUST re-key an encrypted VM home, and the disk of an encrypted attached PVC, whose key differs from the one VM Operator resolves, and MUST NOT write a storage policy when it does. The key is resolved as without a VolumeAttributesClass: for the VM home, the EncryptionClass in `spec.crypto.encryptionClassName`, else the default key provider when `spec.crypto.useDefaultKeyProvider` is true; for a PVC, the EncryptionClass in its `csi.vsphere.encryption-class` annotation, else the default key provider. The VirtualMachine's EncryptionClass does not apply to its PVCs.
- VM Operator MUST NOT re-key the VM home or a PVC disk while its change to its VolumeAttributesClass is in progress, that is while the class it is observed to have (`status.volumeAttributesClassName` for the VirtualMachine, `status.currentVolumeAttributesClassName` for the PVC) is not the one in its spec. For the VirtualMachine an empty `status.volumeAttributesClassName` counts as a change in progress, since only a completed migration records it, so a VirtualMachine that was created with a class is not re-keyed until it is recorded. For a PVC an empty `status.currentVolumeAttributesClassName` counts as in sync, since nothing records one for a PVC that was never moved, so the first migration of a PVC to a class is not held. Each object waits for its own change, and is re-keyed once its observed class is recorded.
- While a VirtualMachine that is under a VolumeAttributesClass is being moved to it, that is while `status.volumeAttributesClassName` is not the class in `spec.volumeAttributesClassName`, VM Operator MUST report `VirtualMachineEncryptionSynced` from the `Ready` condition of the VirtualMachine's `VirtualMachineInfraMigration`, and not from the crypto state, because the migration applies the encryption and the VirtualMachine does not have the new storage policy until it is done. Only the migration's `Ready` condition is read. The condition is `False`: with `ObjectNotFound` when there is no migration; with `InProgress` when `Ready` is absent or does not describe the migration's current generation, or when it is `True` but `status.volumeAttributesClassName` is not yet recorded; and with the migration's own reason and message, as the migration's `metav1.Condition` reports them, when it is `False` or `Unknown`, whether the migration retries it or it is `NotSupported` or `Infeasible`, which need a change to its spec. The reason of a `Ready=True` (`True`, with no message) is not carried, since it says nothing on a condition that is `False`. These reasons are the mobility operator's (`ObjectNotFound`, `InProgress`, and the migration's own), and VM Operator defines none of its own. Once `status.volumeAttributesClassName` is the class in the spec the condition reports from the crypto state, whatever the migration says. This applies only to a VirtualMachine that is encrypted or whose storage policy is encrypted, since otherwise the migration has no encryption to apply. It also applies while a task runs on the VirtualMachine, which the migration's own task is. An empty `status.volumeAttributesClassName` counts as not being the class in the spec, so it is reported from the migration too, which relies on VM Operator recording the class when it creates a VirtualMachine with one (vmop-4540). A VirtualMachine created with a class before that has an empty value and no migration, so it reports `ObjectNotFound` until a migration records it. `status.volumeAttributesClassName` is written only from a `Ready` condition that is `True` for the migration's current generation, as above.
- The check that refuses to share an encrypted PVC, as a MultiWriter volume or on a shared controller, MUST take whether the PVC is encrypted from the storage policy of its VolumeAttributesClass when it specifies one and the capability is enabled, and otherwise from its StorageClass. A failure to resolve the storage policy is logged and the PVC is treated as not encrypted, as before.

## Non-goals

- Creating, updating, or deleting `VirtualMachineInfraMigration` resources. The mobility operator owns them.
- Updating the VirtualMachine's storage policy usage (quota) after a migration. The mobility operator's design lists it as a separate VM Operator step.
- Performing any migration or calling vSphere. This controller only reads the migration resource and writes VirtualMachine status.
- Surfacing the migration's other conditions (`Validated`, `StorageInSync`, `ComputeInSync`) or its other status (for example the observed resource pool) on the VirtualMachine.
- Updating `status.volumes[].conditions[]`. The migration has no per-volume status, so there is nothing to mirror.
- Patching the VirtualMachine's spec, including `spec.volumeAttributesClassName`.
- Any VirtualMachine API surface beyond the mirrored `Ready` condition and `status.volumeAttributesClassName`.
- Recording `status.volumeAttributesClassName` when VM Operator creates a VirtualMachine with a VolumeAttributesClass. Until it does, a VirtualMachine created with a class has an empty value, which counts as a change in progress, so it is not re-keyed until a migration records the class. This is tracked by vmop-4540 and will be addressed in a different change.
- Encrypting or re-keying a detached PVC. CSI does it, from the PVC's own migration resource.
- Encrypting a disk that has no PVC, such as a fast-deploy disk, for a VirtualMachine under a VolumeAttributesClass. The migration does not cover it either, and the mobility operator's design lists that as a limitation, so it is left as it is.
- Assigning the namespace's default EncryptionClass to a VirtualMachine created with an encrypted VolumeAttributesClass on a StorageClass that is not encrypted. The mobility operator's design applies the default class only to objects created on an encrypted StorageClass.
- Checks on a PVC's VolumeAttributesClass in the VirtualMachine webhooks, other than whether the PVC is encrypted in the shared volumes and controllers check.
- E2E coverage. It will be added after all the components are ready, and is tracked by vmop-4499.

---

## User stories and acceptance criteria

### DevOps user: seeing that a migration has converged

As a DevOps user, I want the VirtualMachine to tell me the state of its infrastructure migration, so that I do not have to look up a second resource.

1. Given a VirtualMachine `ns/vm` and a `VirtualMachineInfraMigration` `ns/vm` whose `Ready` condition is `True` for the migration's current generation, `kubectl get vm vm -o jsonpath='{.status.conditions[?(@.type=="VirtualMachineInfraMigrationReady")].status}'` returns `True`. If the `Ready` condition is `False` or `Unknown`, the same command returns `False` or `Unknown`.
2. The mirrored condition has the same status and reason as the migration's `Ready` condition, and its message followed by `@ VirtualMachineInfraMigration/<name>`. The migration's other conditions (for example `Validated`) are not mirrored, and the `observedGeneration` is not copied.
3. Given a migration whose `Ready` condition is `False`, `Unknown`, absent, or whose `observedGeneration` is less than the migration's `metadata.generation`, `status.volumeAttributesClassName` is not set by this feature.
4. Given a migration for a VirtualMachine that does not exist yet, creating the VirtualMachine results in the condition being mirrored without any further change to the migration.
5. All other conditions on the VirtualMachine are unchanged by the feature. When the migration stops reporting its `Ready` condition, the mirrored condition is removed from the VirtualMachine.
6. Given a ready migration whose `spec.targetStorage.homeStoragePolicyID` is the storage policy of VolumeAttributesClass `vac-a`, and a VirtualMachine whose `spec.volumeAttributesClassName` is `vac-a`, `kubectl get vm vm -o jsonpath='{.status.volumeAttributesClassName}'` returns `vac-a`.
7. Given a ready migration with a `homeStoragePolicyID`, but a VirtualMachine whose `spec.volumeAttributesClassName` is unset or refers to a different storage policy, or no VolumeAttributesClass for the policy, `status.volumeAttributesClassName` is not changed and the `VirtualMachineInfraMigrationReady` condition is still set.
8. Given a ready migration with no `homeStoragePolicyID`, `status.volumeAttributesClassName` is not changed.
9. Given the migration is then deleted, the VirtualMachine no longer has the `VirtualMachineInfraMigrationReady` condition, and `status.volumeAttributesClassName` keeps its value.
10. The mirrored condition is copied only when the `Ready` condition's `observedGeneration` has caught up to the migration's `metadata.generation`. When the migration's spec changes and its generation advances, the VirtualMachine's mirrored condition is removed until the migration reports `Ready` for the new generation. This avoids a stale condition, such as the VirtualMachine briefly reporting `True` for a migration that describes its previous spec.

### CSP admin: rollout safety

1. With the capability disabled, VM Operator starts and runs on a Supervisor that has no `VirtualMachineInfraMigration` CRD installed.
2. For a VirtualMachine or a PVC that does not specify a VolumeAttributesClass, encryption and re-keying are unchanged and follow the StorageClass. While the capability is disabled, the `spec.volumeAttributesClassName` of a VirtualMachine or a PVC is ignored for encryption and re-keying, so a VirtualMachine that kept one after the capability was disabled can still be updated and reconciled.

### DevOps user: encryption under a VolumeAttributesClass

As a DevOps user, I want a VirtualMachine that specifies `spec.volumeAttributesClassName` to stay encrypted with the key I chose, without VM Operator repeating what the migration does.

1. Given an encrypted VirtualMachine with no vTPM, on a StorageClass that is not encrypted, whose `spec.volumeAttributesClassName` names a class with an encrypted storage policy, `kubectl get vm vm -o jsonpath='{.status.conditions[?(@.type=="VirtualMachineEncryptionSynced")].status}'` returns `True`, not `False` with the reason `InvalidState`.
2. Given an existing VirtualMachine with no vTPM that is not encrypted, with such a `spec.volumeAttributesClassName`, VM Operator does not encrypt it or write a storage policy on its disks. The same holds for an unencrypted disk of an attached PVC that specifies such a class.
3. Given the same VirtualMachine with a vTPM, or one that adds a vTPM, VM Operator encrypts it as it does under a StorageClass.
4. Given a new VirtualMachine created with such a `spec.volumeAttributesClassName`, it is encrypted at creation as before.
5. Given an encrypted VirtualMachine whose key differs from the one VM Operator resolves, for example after the migration moved it to another datastore and kept its key, or after the DevOps user changed `spec.crypto.encryptionClassName`, and whose `status.volumeAttributesClassName` is the class in its spec, VM Operator re-keys it, and its disks, to the resolved key and writes no storage policy. The same holds for the disk of an encrypted attached PVC, from its `status.currentVolumeAttributesClassName`.
6. Given a `status.volumeAttributesClassName` that is another class than the one in the spec, VM Operator does not re-key the VirtualMachine until the migration completes and the class is recorded. The same holds for an attached PVC.
7. Given a `spec.crypto.encryptionClassName` and a `spec.volumeAttributesClassName` whose storage policy is not encrypted, the request is rejected with `requires spec.volumeAttributesClassName specify an encryption storage policy`. Without a `spec.volumeAttributesClassName`, the message for a StorageClass that is not encrypted is unchanged.
8. Given a VirtualMachine with no vTPM that is encrypted, or that is not encrypted and specifies a `spec.crypto.encryptionClassName`, whose `spec.volumeAttributesClassName` names a class with a storage policy that is not encrypted, `VirtualMachineEncryptionSynced` is `False` with the reason `InvalidState`, and its message says to use an encryption storage policy in `spec.volumeAttributesClassName` or have a vTPM, not an encryption StorageClass. The migration does not encrypt a VirtualMachine under such a class, so VM Operator does not wait for it. Without a `spec.volumeAttributesClassName`, the message is unchanged.
9. Given an encrypted VirtualMachine, or one whose class has an encrypted storage policy, whose `status.volumeAttributesClassName` is not the class in `spec.volumeAttributesClassName`, `kubectl get vm vm -o jsonpath='{.status.conditions[?(@.type=="VirtualMachineEncryptionSynced")]}'` is `False` with the reason `ObjectNotFound` when it has no `VirtualMachineInfraMigration`, `InProgress` when the migration's `Ready` is absent, not current, or `True` with the class not yet recorded, and the migration's own reason and message when its `Ready` is `False` or `Unknown`. Once `status.volumeAttributesClassName` is the class in the spec it is `True` when the VirtualMachine is in sync, as for a VirtualMachine that is not moving.

---
