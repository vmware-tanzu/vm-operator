# Feature Specification: Restore and Failover Markers Limited to One Request

- **Feature branch**: `topic/zl018920/restore-create-markers`
  - **Fork**: `zhangheliu/vm-operator`
  - **PR target**: `vmware-tanzu/vm-operator`
- **Created**: 2026-10-28
- **Status**: Implemented
- **Epic**: vmop-3392

---

## Background

The `vmoperator.vmware.com/restored-vm`, `vmoperator.vmware.com/failed-over-vm` and `vmoperator.vmware.com/imported-vm` annotations mark the write of a VirtualMachine by a restore, a failover or an import, and VM Operator's webhooks read them on that request. WCP Service's registration through the RegisterVM API sets `restored-vm` or `failed-over-vm` on the create of a VirtualMachine and on the update with which it restores or fails over an existing one. The mobility operator's import sets `imported-vm` on the create. Before this change, `restored-vm` and `failed-over-vm` stayed on the VirtualMachine for its lifetime, so the update rules that read `failed-over-vm` kept applying, and every later backup carried them. The annotation guard compared the three markers by value only, so an account that is not privileged could add one with an empty value. On a create that carries a marker, the mutation webhook also filled an empty `spec.imageName` from a CD-ROM entry and resolved it into `spec.image`. A failover's create, which clears the image, then failed when that image did not resolve, or gave the VirtualMachine an image it never had.

## Goals

- **MUST** compare the three markers by presence as well as by value when an account that is not privileged creates or updates a VirtualMachine.
- **MUST NOT** fill `spec.imageName` from a CD-ROM entry on a create that carries one of the three markers.
- **MUST** remove `restored-vm` and `failed-over-vm` from a VirtualMachine after the request that sets them, at the time [`model.md`](./model.md) states, and keep every other annotation, `imported-vm` included.
- **MUST** leave `restored-vm` and `failed-over-vm` out of VM Operator's backup of a VirtualMachine, so that their removal writes no new backup.
- **MUST** state the lifetime of `restored-vm` and `failed-over-vm` in the API documentation and in the backup and restore guide.

## Non-goals

- No new feature flag: each change applies alike to every writer of the markers it covers.
- No change to `imported-vm`'s lifetime, which [`model.md`](./model.md) states.
- No change to how the webhooks use a marker on the request that sets it, nor to which accounts are privileged.
- No presence compare for the other annotations that only a privileged account may change.
- No removal from a VirtualMachine that VM Operator does not reconcile, such as one paused by annotation.
- No exception that keeps the `failed-over-vm` rules after the marker is removed: later updates of the VirtualMachine's network interfaces and image get the rules of any other VirtualMachine.
- No check of VirtualMachineReplicaSet templates, which can carry the markers onto the VirtualMachines that VM Operator creates. The fix belongs in the ReplicaSet webhook; vmop-4582 tracks it.

[`model.md`](./model.md#known-limitations) states the effect of the last three as known limitations.

## User stories / acceptance criteria

### DevOps user

- **Given** a DevOps user, **When** they create a VirtualMachine with a marker whose value is empty, add such a marker on an update, or remove a marker whose value is empty, **Then** the request is rejected with "modifying this annotation is not allowed for non-admin users".

### CSP admin

- **Given** a Supervisor where VM Operator admits imageless creates (its incremental restore or import feature is enabled) and an imageless create with a CD-ROM entry that carries a marker, **When** a privileged account submits it, **Then** the VirtualMachine is admitted without a `spec.imageName` filled from the CD-ROM entry.
- **Given** a VirtualMachine created, restored or failed over with `restored-vm` or `failed-over-vm`, **When** VM Operator next reconciles the VirtualMachine's configuration, **Then** `kubectl get vm -o yaml` shows neither and every other annotation kept.
- **Given** a VirtualMachine that carries `restored-vm` or `failed-over-vm`, **When** VM Operator writes its backup, **Then** the VM resource in the backup does not carry it, and its removal from the VirtualMachine changes no backup version.
- **Given** a VirtualMachine created by an import with `imported-vm`, **When** VM Operator reconciles it and writes its backup, **Then** the VirtualMachine and the VM resource in the backup keep `imported-vm`.

## Open questions

- None.
