# Feature Specification: Fast Deploy VM Directory Name

- **Feature branch**: `topic/zl018920/fastdeploy-reclaim-stale-vm-dir`
  - **Fork**: `zhangheliu/vm-operator`
  - **PR target**: `vmware-tanzu/vm-operator`
- **Created**: 2026-12-21
- **Status**: Implemented
- **Epic**: vmop-2345

---

## Background

Fast deploy creates a VM in a datastore directory of its own. Before this change, the directory was named after the VirtualMachine's UID, so every attempt to create the VM asked for the same directory. An attempt that is cut off, for example by a VM Operator restart, leaves its directory behind. On vSAN, every later attempt then failed because the directory already existed, and the VM was never created. On VMFS, a later attempt reused the directory, and the cleanup of a failed attempt could delete files that it did not write.

## Goals

- **MUST** ask for a new directory, named `<UID>-<8 random hex digits>`, on each attempt to create a VM.
- **MUST** fail an attempt whose directory already exists, and leave that directory unchanged.

## Non-goals

- No cleanup of the directories that attempts leave behind; vmop-4590 tracks it. Cleanup cannot replace this change: a directory that cannot be proven safe to delete would still block the VM.
- No change to the directory of a VM that already exists.

## User stories / acceptance criteria

### DevOps user

- **Given** a VirtualMachine whose earlier create attempt left its directory behind, **When** VM Operator tries again, **Then** the VM is created in a new directory.

### CSP admin

- **Given** a VM that a CSP admin unregistered in vCenter, **When** VM Operator creates the VM again, **Then** the new VM is in a new directory, and the old VM's files are unchanged.

## Open questions

- None.
