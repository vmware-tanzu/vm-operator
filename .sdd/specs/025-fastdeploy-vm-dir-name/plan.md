# Implementation Plan: Fast Deploy VM Directory Name

- **Spec**: [`spec.md`](./spec.md)
- **Epic**: vmop-2345
- **Date**: 2026-12-30

## Summary

Add a random suffix to the directory name that fast deploy asks for, and make the directory create fail when the directory already exists, as [`spec.md`](./spec.md) requires.

## Technical context

- **Go version**: as `go.mod`
- **API version(s) touched**: none
- **Modules touched**: root module, and the `test/e2e` module
- **New dependencies**: none

## Constitution check

| Rule | Status | Notes |
|------|--------|-------|
| API compatibility | OK | no API field, schema or conversion change |
| Thin controllers / provider boundary | OK | the change is in the vSphere provider |
| Testing | OK | vcsim tests on both datastore kinds |
| E2E ships with observable behavior | OK | one new spec in the fast deploy suite |
| Feature gating | OK | no flag; see Rollout |

## Project structure

- `pkg/providers/vsphere/`: the directory name.
- `pkg/providers/vsphere/vmlifecycle/`: the directory create.
- `test/e2e/vmservice/vmservice/virtualmachine/`: the E2E spec.

## API / CRD strategy

No change.

## Controller / webhook impact

- **Name**: VM Operator builds the arguments of a create again for each attempt, so a suffix made there is new for each attempt.
- **Directory create**: on a datastore with top-level directories (VMFS, NFS), `MakeDirectory` is called with `createParentDirectories` false, because vCenter otherwise reports success for a directory that already exists. The namespace create on vSAN already fails in that case.

## Test strategy

- vcsim, on a datastore with top-level directories and on a vSAN one: a create succeeds after a failed attempt left its directory, and a create fails and keeps a directory that already exists.
- E2E, `vm_fastdeploy_dir.go`, skipped when fast deploy is off: unregister a VM in vCenter, and check that VM Operator creates it again in a new directory and that the old files stay.
- Not verified: NFS and vVols.

## Rollout / migration

- Feature flag: none. A flag's off path would only keep the failure on vSAN.
- Upgrade: no stored data changes. A VM that exists stays in its directory. A VirtualMachine that is stuck is created on its next attempt.
- Behavior change: each attempt that is cut off can leave a directory on the datastore. Before, a VM left at most one on each datastore.
