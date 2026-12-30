# Feature Specification: Backup Version Annotation Guard

- **Feature branch**: `topic/zl018920/backup-version-guard`
  - **Fork**: `zhangheliu/vm-operator`
  - **PR target**: `vmware-tanzu/vm-operator`
- **Created**: 2026-12-20
- **Status**: Implemented
- **Epic**: vmop-3392

---

## Background

With VM Operator's incremental restore feature enabled, VM Operator sets the `vmoperator.vmware.com/backup-version` annotation on a VirtualMachine each time it writes a backup of the VM. Before its next backup, it compares the annotation with the backup version in the vSphere VM's ExtraConfig. An annotation newer than the ExtraConfig means that a backup vendor restored the VM, and VM Operator stops backing up the VM until the restored VM is registered. WCP Service's registration through the RegisterVM API compares the same two values to choose between a restore to the existing VirtualMachine and a disk-only restore, and its restore sets the annotation from the backup. Before this change, no rule kept an account that is not privileged from setting, changing or removing the annotation, so such an account could make VM Operator detect a restore that did not happen, or miss one that did, and make the registration choose the wrong kind of restore or fail.

## Goals

- **MUST** let only a privileged account set `vmoperator.vmware.com/backup-version` on the create of a VirtualMachine, or add, change or remove it on an update, an empty value included.

## Non-goals

- No change to how VM Operator sets or reads the annotation, nor to which accounts are privileged.
- No check of VirtualMachineReplicaSet templates. With the `K8sWorkloadMgmtAPI` feature on, a VirtualMachineReplicaSet copies its template's annotations, `backup-version` included, onto each VirtualMachine it creates as VM Operator, which the guard admits, and the ReplicaSet webhook does not check them. For `backup-version` the effect is small, because VM Operator's first backup of the new VM replaces the value; users should keep VM Operator's annotations out of templates, and the fix belongs in the ReplicaSet webhook; vmop-4582 tracks it.
- No new feature flag.

## User stories / acceptance criteria

### DevOps user

- **Given** a DevOps user, **When** they create a VirtualMachine with a `backup-version` annotation, with any value, an empty one included, **Then** the create is rejected with "modifying this annotation is not allowed for non-admin users".
- **Given** a VirtualMachine, **When** a DevOps user adds, changes or removes its `backup-version` annotation on an update, an empty value included, **Then** the update is rejected with the same message.
- **Given** a VirtualMachine, **When** a DevOps user updates it and keeps its `backup-version` annotation unchanged, **Then** the update is admitted.

### Privileged account

- **Given** a privileged account, such as VM Operator's service account, an account in its privileged-users list (WCP Service's among them) or the control plane's kubernetes-admin, **When** it creates a VirtualMachine with a `backup-version` annotation, or changes or removes the annotation of a VirtualMachine, **Then** the request is admitted.

## Open questions

- None.
