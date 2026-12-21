# Feature Specification: Fast Deploy Stale VM Directory Reclaim

- **Feature branch**: `topic/zl018920/fastdeploy-reclaim-stale-vm-dir`
  - **Fork**: `zhangheliu/vm-operator`
  - **PR target**: `vmware-tanzu/vm-operator`
- **Created**: 2026-12-21
- **Status**: Implemented
- **Epic**: vmop-2345

---

## Background

Fast deploy creates a VM in a datastore directory named after the VirtualMachine's UID, so every attempt to create the same VM uses the same directory. An attempt that is interrupted, for example by a VM Operator restart or a lost vCenter session, or whose cleanup fails, leaves the directory behind. Before this change, every later attempt on vSAN failed because the directory already existed, and the VM was never created. On VMFS, a later attempt reused the directory, and the cleanup of a failed attempt then deleted the whole directory, including files that the attempt did not write.

## Goals

- **MUST** create the VM when its directory is left from an earlier attempt that never created the VM and holds no VM configuration file (`.vmx` or `.vmtx`).
- **MUST** keep a directory that holds a VM configuration file and, for a VirtualMachine never created, fail the create with a message that names the file.
- **MUST** keep the directory of a VirtualMachine that VM Operator created before, and fail the create with a message that says so.
- **MUST** start each create in a directory that the same attempt created; an existing directory is never reused.
- **MUST NOT** delete a directory whose files it cannot check; the create fails and is retried.
- **MUST NOT** add vCenter calls to a create whose directory does not exist.

## Non-goals

- No change to the directory's name, to the choice of datastore, or to the cleanup of a failed create.
- No reclaim of a stale directory on a datastore other than the one the attempt uses.
- No detection of a create task from an earlier attempt that still runs in vCenter.
- No reclaim of a vSAN directory whose object is not accessible; the create fails until it is.
- No change to how often a failed create is retried.
- No reclaim of the stale directory of a VirtualMachine that is deleted before another attempt; it stays on the datastore.
- No guard for the snapshot-revert window: until the next reconcile refills the VM's status, a VirtualMachine whose status a revert cleared is treated as never created.

## User stories / acceptance criteria

### DevOps user

- **Given** a VirtualMachine that was never created, and its directory on the chosen datastore from an interrupted attempt with no VM configuration file, **When** VM Operator creates the VM with fast deploy, **Then** the VM is created.
- **Given** the same directory with a `.vmx` or `.vmtx` file, **When** VM Operator creates the VM, **Then** the directory and its files are kept, and the VM's `Created` condition is `False` with a message that names the file.
- **Given** a VirtualMachine created before, whose vSphere VM left vCenter's inventory while its directory stayed, **When** VM Operator creates the VM again, **Then** the directory is kept, and `Created` is `False` with a message that says the VM was created before.
- **Given** a VirtualMachine with no directory on the chosen datastore, **When** VM Operator creates the VM, **Then** it is created as before, with no datastore search in vCenter's tasks.

### CSP admin (the vSphere administrator the error names)

- **Given** a directory that was kept, **When** a CSP admin has checked its files and removed the directory, **Then** the next attempt creates the VM.

## Open questions

- None.
