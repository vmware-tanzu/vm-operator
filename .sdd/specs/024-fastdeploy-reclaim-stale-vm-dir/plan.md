# Implementation Plan: Fast Deploy Stale VM Directory Reclaim

- **Spec**: [`spec.md`](./spec.md)
- **Epic**: vmop-2345
- **Date**: 2026-12-21

## Summary

Make fast deploy's directory create fail on an existing directory, and delete a stale directory before creating it again only when it is safe, as [`spec.md`](./spec.md) requires. No API field, CRD schema, condition reason or feature flag changes.

## Technical context

- **Go version**: as `go.mod` (1.27.5)
- **API version(s) touched**: none
- **Modules touched**: root module, and the `test/e2e` module
- **New dependencies**: none

## Constitution check

| Rule | Status | Notes |
|------|--------|-------|
| API compatibility | OK | no API field, schema or conversion change |
| Thin controllers / provider boundary | OK | the change is in the vSphere provider's fast deploy; no controller change |
| Webhooks | N/A | no webhook change |
| Testing | OK | extends the package's existing vcsim tests in `create_fastdeploy_test.go`, external test package, `VCSim` label |
| E2E ships with observable behavior | OK | a new fast deploy spec checks three cases: a stale directory is replaced; a directory with a VM configuration file is kept until it is removed; the directory of a VM created before is kept until it is removed. It ran on a Supervisor, so it carries no `experimental` label |
| SDD | OK | the spec ships `Implemented` with the code in this PR, under epic `vmop-2345` |
| Feature gating | OK | the spec ships `Implemented` in this PR, so no in-progress code needs a flag; see Rollout |
| Tickets and WIKI links | OK | `vmop-2345` and `vmop-15591` only; no internal links |
| Markdown | OK | no hard wrapping |
| Coding style | OK | `.golangci.yml` import aliases and groups; new functions have godocs; `golangci-lint` reports no issues |

## Project structure

- `pkg/providers/vsphere/vmlifecycle/`: the directory create and the stale directory reclaim in fast deploy.
- `test/e2e/vmservice/vmservice/virtualmachine/`: the E2E spec, registered in `test/e2e/vmservice/vmservice_test.go`.

## API / CRD strategy

No API field, CRD schema or conversion change. A failed create keeps the `Created` condition's reason `Error`; only its message is new.

## Controller / webhook impact

- **Directory create**: on a datastore with top-level directories (VMFS, NFS), the directory is made without creating parent directories, so an existing one fails with `FileAlreadyExists`, as the namespace create on vSAN already does.
- **Reclaim**: on `FileAlreadyExists`, only for a VirtualMachine whose status records no vSphere VM, fast deploy searches the directory for `.vmx` and `.vmtx` files. With none, it deletes the directory, and on a datastore without top-level directories its namespace mapping, then creates it again. The second create decides, because a delete's result does not tell whether the directory is gone.
- **Refusals**: a VirtualMachine created before, a UUID path outside the datastore's root, a configuration file, or any failed check (browser read, search, datastore URL, path conversion) keeps the directory and fails the create with the reason.

No reconciler, RBAC or feature flag change.

## Test strategy

- vcsim, in `create_fastdeploy_test.go`, on a datastore with top-level directories and a vSAN-type one: a stale directory is deleted and the VM created; a directory with a `.vmx` or `.vmtx`, or of a VM created before, is kept; a failed or cancelled search, a failed path conversion and a failed first create delete nothing; the directory is deleted before its namespace mapping; a failed delete reports both errors; a delete that reports success while the directory stays fails the second create and keeps the directory; a create without a stale directory makes no search, browser read or path conversion.
- E2E, `vm_fastdeploy_stale_dir.go`: a stale directory on every accessible datastore in the namespace's candidate clusters that the storage class allows, then a VM create succeeds; with a `.vmx` in each, the create fails and the directories are kept, and once they are removed the VM is created; after a created VM is unregistered from vCenter with its files kept, the create fails with "the vm was created before" and its directory is kept, and once it is removed the VM is created again.

## Rollout / migration

- Feature flag: none. The change fixes a create that otherwise fails forever; a flag would only keep the failure on its off path. On VMFS, the off path reuses a directory whose cleanup can delete the disks of the VM created before.
- Upgrade: no stored data changes. A VirtualMachine never created, stuck on a stale directory without a VM configuration file, is created on its next reconcile.
- Release note: state that fast deploy deletes a stale directory left by an interrupted create, and keeps one with a VM configuration file or of a VM created before.
- Behavior change: on VMFS, an existing directory is no longer reused; a VirtualMachine created before whose directory still exists needs a CSP admin to check the directory.
