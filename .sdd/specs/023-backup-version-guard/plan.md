# Implementation Plan: Backup Version Annotation Guard

- **Spec**: [`spec.md`](./spec.md)
- **Epic**: vmop-3392
- **Date**: 2026-12-20

## Summary

Refuse a create by an account that is not privileged that sets `backup-version`, and an update by such an account that adds, changes or removes it, in the validation webhook, as [`spec.md`](./spec.md) requires. No API field, CRD schema or feature flag changes.

## Technical context

- **Go version**: as `go.mod` (1.27.5)
- **API version(s) touched**: none
- **Modules touched**: root module, and the `test/e2e` module
- **New dependencies**: none

## Constitution check

| Rule | Status | Notes |
|------|--------|-------|
| API compatibility | OK | no API field, schema or conversion change |
| Thin controllers / provider boundary | OK | no controller or provider change |
| VM update reconcile order | OK | not touched |
| Webhooks | OK | one Go rule in the existing validator's annotation check, with no new webhook, marker or registration; Go, not CEL, because the rule depends on the requesting account |
| Feature gating | OK | the spec ships `Implemented` in this one PR, so no in-progress code needs a flag; see Rollout |
| Testing | OK | extends the existing `virtualmachine_validator_unit_test.go`; adds no new `_unit_test.go` file, as spec 018 does |
| E2E ships with observable behavior | OK | the DevOps spec checks the refusal of a create and of an update for a DevOps user, and their admission for a privileged account; it keeps `experimental` until it runs on a Supervisor |
| Tickets and WIKI links | OK | `vmop-3392`, `vmop-4454`, `vmop-4582` only; no internal links |
| Markdown | OK | no hard wrapping |
| SDD | OK | spec, plan, tasks and model in this PR; epic vmop-3392; T002 and T003 tagged vmop-4454 |
| Coding style | OK | `.golangci.yml` import aliases and groups; the new helper has a godoc; the new non-test lines fit in 80 columns; `make lint-go-full` reports no issues |

## Project structure

- `webhooks/virtualmachine/validation/`: the `backup-version` guard.
- `test/e2e/vmservice/vmservice/devops/`: the E2E check, on the suite's shared VM, whose name `test/e2e/vmservice/` now passes to the DevOps spec.

## API / CRD strategy

No API field, CRD schema or conversion change. [`model.md`](./model.md) states the annotation's contract.

## Controller / webhook impact

- **Guard** (`webhooks/virtualmachine/validation/virtualmachine_validator.go`): on a create or an update by an account that is not privileged, `validateAnnotation` refuses any add, change or removal of `backup-version` against the old object, an empty value included; a create's old object has none, as for `virtualmachine.vmoperator.vmware.com/first-boot-done`. It compares presence and value with `annotationChanged`, so an empty value is a change too, as Kubernetes' NodeRestriction treats a reserved label.

No reconciler, RBAC or feature flag change.

## Test strategy

- Unit, in `virtualmachine_validator_unit_test.go`: a table where an SSO user adds, changes, clears, removes or sets `backup-version` on an update, with an empty value too (refused), or keeps it unchanged (admitted), and a service user makes each of those writes (admitted); entries in the create table where an SSO user creates a VirtualMachine with it, empty or not (refused), and a service user does the same (admitted); and the admin-only annotation entries now list `backup-version` too.
- Integration (envtest): none. The rule reads only the objects in the request and the requesting account, which the unit tests set directly, and the webhook's registration does not change.
- E2E: `test/e2e/vmservice/vmservice/devops/namespaces.go`, as an SSO user with edit permission on the namespace: the user's create of a VM with a `backup-version`, and the user's patch that changes the shared VM's `backup-version`, are refused with the guard's message, and the same create and patch by a privileged account are admitted. All four writes are server-side dry runs, which leave the shared VM's backups alone and create no VM. The spec keeps the `experimental` label.

## Rollout / migration

- Feature flag: none. VM Operator and WCP Service's registration set the annotation as accounts that the webhook treats as privileged, so the guard leaves their writes alone. A flag would only keep the gap on its off path.
- Upgrade: no stored data changes, and VirtualMachines keep their annotation.
- Partner communication: none beyond the release note; the API already documents the annotation as only for the IaaS control plane and vCenter.
- Release note: state that only a privileged account may write `backup-version`, on a create or an update.
- Behavior change: an account that is not privileged that creates a VirtualMachine with a `backup-version`, as from a manifest copied from a live VM, is refused; the manifest of a VM that has powered on also carries `virtualmachine.vmoperator.vmware.com/first-boot-done`, which VM Operator sets after the first power-on and which is already refused on such a create. An account that is not privileged and sends an older `backup-version`, as a patch built from a stale copy of the VirtualMachine does, is refused. An update with a stale `resourceVersion` is already refused as a conflict, and a read-modify-write of the live object keeps the value.
