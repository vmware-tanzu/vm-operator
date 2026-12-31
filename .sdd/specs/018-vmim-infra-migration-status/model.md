# Model: VirtualMachineInfraMigration Status on VirtualMachine

This feature adds one status condition type and one status field to `v1alpha6`. The condition type needs no schema change because condition types are free-form strings in `status.conditions`. The field changes the `VirtualMachine` CRD schema.

## Status conditions

### `VirtualMachineConditionInfraMigrationReady` (`VirtualMachineInfraMigrationReady`)

Defined in `api/v1alpha6/virtualmachine_types.go`. The `Ready` condition of the `VirtualMachineInfraMigration` with the same namespace and name as the VirtualMachine is mirrored onto the VirtualMachine as this condition, and indicates whether the migration has converged on its target infrastructure. The migration's other conditions (`Validated`, `StorageInSync`, `ComputeInSync`, and any the mobility operator adds) are not mirrored.

| Field | Mirrored value |
|-------|----------------|
| `status` | the migration `Ready` condition's status (`True`, `False`, or `Unknown`) |
| `reason` | the migration `Ready` condition's reason, or the status if it has none |
| `message` | the migration `Ready` condition's message followed by `@ VirtualMachineInfraMigration/<name>`, or only `VirtualMachineInfraMigration/<name>` if it has no message; the migration's message is truncated and ends in `...` when it would not leave room for the reference within the 32768 characters of a condition message |
| `observedGeneration` | not set |
| `lastTransitionTime` | the time the mirrored status, reason, or message last changed on the VirtualMachine |

| State of the migration | VirtualMachine condition |
|------------------------|--------------------------|
| reports `Ready` for its current generation | the mirrored condition is set to the migration condition's current state |
| reports `Ready` for a previous generation (`observedGeneration` less than `metadata.generation`, or unset) | the mirrored condition is removed |
| does not report `Ready` | the mirrored condition is removed |
| no longer exists | the mirrored condition is removed |

Design notes:

- `Ready` is mirrored whatever its status, but only if it describes the migration's current generation: its `observedGeneration` must be at least the migration's `metadata.generation`. A `Ready` condition that is behind describes the previous spec, so it is not mirrored, and the mirrored condition is removed instead of being left on the VirtualMachine as an out-of-date outcome. A `Ready` condition without an `observedGeneration` is never mirrored. `status.volumeAttributesClassName` is not written by the migration controller. The VirtualMachine controller changes it, when it holds another class, only while the mirrored condition is `True`.
- Only `Ready` is mirrored, so the VirtualMachine API has one documented condition type and does not change shape when the mobility operator adds or renames one of its conditions. A user who wants the detail follows the `@ VirtualMachineInfraMigration/<name>` reference to the migration. A failing migration's `Ready` message can already name the failing step, as in `StorageInSync: Task task-419 state is error`.
- `observedGeneration` is not copied, because it refers to the migration's generation and the other VirtualMachine conditions leave it unset.
- The migration's own condition semantics are defined by the mobility operator's API: `Ready=True` means the migration has converged on the target, and a `Ready` condition whose `observedGeneration` is less than `metadata.generation` describes the previous spec.
- The mirrored condition is owned by this controller (`patch.WithOwnedConditions`), so it is written or removed without treating a concurrent change as a conflict, and no other VirtualMachine condition is touched.

### `VirtualMachineEncryptionSynced` while the VirtualMachine is moving

The condition type already exists. While a VirtualMachine under a VolumeAttributesClass is being moved to it, i.e. `status.volumeAttributesClassName` is not the class in `spec.volumeAttributesClassName`, its status and reason come from the `Ready` condition of the `VirtualMachineInfraMigration` instead of the crypto state. The reasons are the mobility operator's own, from `apis/v1alpha4/common_types.go`, and VM Operator defines none of its own.

| State of the migration | `status` | `reason` | `message` |
|------------------------|----------|----------|-----------|
| does not exist | `False` | `ObjectNotFound` | no migration is moving the VirtualMachine |
| `Ready` absent or not current | `False` | `InProgress` | the migration has not yet reported `Ready` |
| `Ready=True` and current, class not yet recorded | `False` | `InProgress` | waiting for `status.volumeAttributesClassName` |
| `Ready=False` or `Ready=Unknown` and current | `False` | the migration's reason | the migration's message |
| `status.volumeAttributesClassName` is the class in the spec | from the crypto state | | |

Design notes:

- A `Ready` condition that does not describe the migration's current generation is treated as absent, as for the mirrored condition, so a reason of the previous spec is never reported.
- `Ready=True` does not make the condition `True`. The class is recorded by the VirtualMachine controller's status reconcile while `VirtualMachineInfraMigrationReady` is `True`, and the crypto state reports once it is.
- An empty `status.volumeAttributesClassName` counts as not being the class in the spec. The status reconcile records the class from vCenter on the first reconcile after create (vmop-4540), so it is empty only briefly or for a VirtualMachine never given a class.
- The migration's reason and message are the ones of its `Ready` condition, carried when `Ready` is `False` or `Unknown`, so the VirtualMachine reports what the migration reports. The migration's controller sets `Ready=False` with a retryable child's reason and a "<child>: <message>" message, or with `NotSupported` or `Infeasible` and a "<child>: <reason>: <message>" message, and never `Unknown`. A `Ready=True` has the reason `True` and no message, which says nothing on a condition that is `False`, so VM Operator's `InProgress` is used instead. The `@ VirtualMachineInfraMigration/<name>` reference that the mirrored `VirtualMachineInfraMigrationReady` condition appends is not added, since this condition is already about that migration. `NotSupported` and `Infeasible` (`ReasonNotSupported`, `ReasonInfeasible`) mean it cannot proceed without a spec change, and any other reason is retried, so a user tells them apart by the reason.
- Nothing is reported for a VirtualMachine that is not encrypted and whose storage policy is not encrypted, since the migration has no encryption to apply.

## Status fields

### `status.volumeAttributesClassName`

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `status.volumeAttributesClassName` | string | No | The observed name of the VolumeAttributesClass (also known as the storage profile name) that the VirtualMachine is configured to. |

Defined in `api/v1alpha6/virtualmachine_types.go` next to `status.storage`. It is the observed counterpart of `spec.volumeAttributesClassName`.

Design notes:

- vCenter has no VolumeAttributesClass name. The value is a VolumeAttributesClass on the cluster whose `parameters["storagePolicyID"]` equals the storage policy that vCenter reports for the VM home directory (a PBM `QueryAssociatedProfile` for the virtual machine). When several VolumeAttributesClasses share the policy, the name is the first that applies: the one in the spec, the one the status already holds, or the only one for the policy.
- Nothing is written when the capability is disabled, when the spec's value is unset, when the status already equals the spec (vCenter is not queried, so later drift is not detected), or when no rule picks a name, for example because no VolumeAttributesClass refers to the policy. That last case is only logged at verbosity 4, and a VirtualMachine controller reconcile that follows any change to the VirtualMachine, or the VolumeAttributesClasses it lists, tries again.
- When the status holds a class other than the spec's, it is written only while the mirrored `VirtualMachineInfraMigrationReady` condition is `True`, because vCenter may report the target policy before the move is complete, and an absent condition means the migration has not reported `Ready` for its current generation. When the status is empty, as after create, it is written unless the condition says the migration is not ready. The mirrored condition follows its own rule: it is mirrored when `Ready` describes the current generation, whether or not the migration is ready.
- It is never cleared, including when the migration is deleted. Only the VirtualMachine controller writes it, and it is the durable record of the outcome, while the migration and the mirrored condition are short-lived.
- Older API versions do not carry it. Each older version's `ConvertTo` restores the whole hub `status` from the conversion annotation, so no per-field restore function is needed, and the generated conversion code only gains a `does not exist in peer-type` warning line.
- The crypto reconciler reads it to tell whether the VirtualMachine's change to `spec.volumeAttributesClassName` is in progress: it is when this field differs from the spec, which includes it being empty, because the class is recorded from vCenter once the VirtualMachine is created or its migration completes, so it is only briefly empty for a VirtualMachine created with a class. The observed counterpart for a PVC is Kubernetes' `status.currentVolumeAttributesClassName`, read the same way except that an empty value counts as in sync, since nothing records one for a PVC that was never moved.

## `spec.crypto` under a VolumeAttributesClass

No field is added. The documentation of `spec.crypto.encryptionClassName` now says that the storage policy that must be encryption-enabled is the one of `spec.volumeAttributesClassName` when it is set, and otherwise the one of `spec.storageClass`. The behavior is described in the spec and the plan.

## Mapping between the two resources

| VirtualMachineInfraMigration | VirtualMachine |
|------------------------------|----------------|
| `metadata.namespace` / `metadata.name` | `metadata.namespace` / `metadata.name` (identical) |
| `status.conditions[type=Ready].status` | `status.conditions[type=VirtualMachineInfraMigrationReady].status` |
| `status.conditions[type=Ready].reason` | `status.conditions[type=VirtualMachineInfraMigrationReady].reason` |
| `status.conditions[type=Ready].message` | `status.conditions[type=VirtualMachineInfraMigrationReady].message`, followed by a reference to the migration |
| _(not mapped by the migration controller)_ | `status.volumeAttributesClassName`, from the storage policy vCenter reports for the VM home, resolved to a VolumeAttributesClass by the VirtualMachine controller |

The `Ready` condition is only mapped while its `observedGeneration` is at least the migration's `metadata.generation`.
