# Implementation plan for [blob image caching](spec.md)

**Epic**: TBD

## Summary and technical context

Use one owned ConfigMap for either OVF or blob hardware. The root module uses Go 1.27, controller-runtime and govmomi. The API module supplies v1alpha6 and the E2E module exercises Supervisor. No new dependencies.

## Constitution check and project structure

- [Architecture](../../memory/architectural-standards.md) — `pkg/providers/vsphere/contentlibrary` resolves the item, validates version and metadata, and selects source files. `pkg/providers/vsphere/imagecache/files.go` resolves the VM and destination inventory once per reconcile, then applies each location’s storage profile. `pkg/util/vsphere/library` chooses the copy operation.
- [Controller and webhook impact](../../memory/operator-best-practices.md) — `controllers/virtualmachineimagecache` owns the ConfigMap, conditions and location orchestration. Preserve the deferred patch, avoid condition-driven control flow and return terminal content errors separately from transient lookup failures. No new RBAC or webhook.
- [API compatibility](../../memory/constitution.md) — add the optional v1alpha6 [`status.blob`](model.md). v1alpha3–v1alpha5 preserve it through the conversion annotation. The CRD, deepcopy, conversion and API reference files are regenerated. No spec fields or validation rules are added.

On a hardware cache hit, defer a failed library lookup to the provider stage. Mark confirmed ISO entries in the ConfigMap so unmarked null envelopes still require a lookup. Treat a download session version mismatch as a retryable error that blocks file work. Aggregate location conditions before returning copy errors for any image type, because a repeated failure would otherwise wait for the next periodic resync. Return a terminal error only when every failed location names a missing datacenter or datastore, so an invalid location cannot suppress the retry of a transient failure.

## Test strategy

Use [envtest and vcsim](../../memory/testing-standards.md) for cache hits, upgrades, transitions, blocked work and VM/OVF regressions. Repeat the controller suite with the race detector. Exercise invalid and valid metadata and read back files on a [Supervisor](../../memory/e2e-sync-with-changes.md).

## Rollout and migration

Fast Deploy registers the controller. PodVM v2 defaults off and follows the Supervisor capability. Retain the check while older Supervisors are supported. Reconcile legacy null entries on demand. The blob image reader compares the ConfigMap and status versions before using metadata. The OVF readers compare only the status version. Document blob requirements for image publishers.
