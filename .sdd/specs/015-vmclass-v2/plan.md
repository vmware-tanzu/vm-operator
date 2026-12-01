# Implementation Plan: Flex VM Classes (`VirtualMachineClass` v2)

- **Spec**: [`spec.md`](spec.md)
- **Epic**: vmop-4034 (design); implementation epics below
- **Date**: 2026-10-21

The technical design is WIKI page 3118085463 and its child pages (full schema, vAPI, reserved capacity, Supervisor models); [`research.md`](research.md) points at each. This plan records the constitution check, the code areas, the epic split and the order of work. The task list is in [`tasks.md`](tasks.md); the API surface is in [`model.md`](model.md).

---

## Summary

Reshape the unreleased `VirtualMachineClass` v1alpha6 with typed value shapes, `governs`, zones, `externalID` and reserved profiles; enforce governance in the class and VM webhooks; report compatibility and compliance from the class and VM controllers; filter placement by governance; add the mapping markers the provider's class API is generated from; remove `VirtualMachineConfigPolicy`. The provider's work is listed under "Provider work". All of it is behind the `supports_vm_service_classless_vm` capability until the enablement story. Milestone 2 adds `parentClassRefs` behind a second capability.

## Incremental delivery and verification

Start from spec PR #2067 with the resource migration PR (A1) that reshapes existing typed resources. Device policy (A2) and class reserved-profile policy (A3) independently target A1. CPU/memory, boot/advanced, inline VM devices, VM reserved-profile selection and remaining settled hardware presets follow as category PRs targeting the foundation. Actual code dependencies determine any further serial ordering. Keep conversions, consumers, generated artifacts and tests with each change. Before opening each PR, run the applicable tests and review its diff against the constitution and acceptance criteria; fix findings and retest affected behavior.

Class-supplied fields are authoritative. Resource allocation defaults retain legacy precedence: unset requests and limits leave raw ConfigSpec reservations and limits intact (a v1alpha6 request default of 0 is rejected, and an older version's zero converts to unset). Promoting raw allocation values into typed defaults is deferred. A1 (T103c) does not backfill VM resources at admission: the VM mutation webhook is unchanged, and the provider reads the class `spec.resources` at create, update and resize. The admission backfill, which copies only the fields the class supplies, never clears a VM field the class doesn't set, and has no vCenter dependency at admission, lands with the VM CPU cores change in T108b (vmop-4481); until then ordinary updates do not refresh VMs merely because a class changed. Conflicting-edit rejection remains with the validation story. Existing VM fields continue using the `Features.VMServiceClasslessVM` gate (T100) during this incremental stack; further Flex capability wiring remains separate. Preserve the existing Supervisor-wide minimum-frequency conversion of class vCPUs into VM MHz; selecting a cluster-specific frequency is an unresolved follow-up. A1 deliberately keeps this conversion for class CPU requests and limits, and VM requests and limits stay in MHz, until T022 and vmop-4481 are resolved; the cores-based unit change in model.md lands with them. A v1alpha5 or older class whose request or limit is zero or empty converts to an unset v1alpha6 range, meaning no reservation or limit, and an unset range projects back to a zero value, so the provider and webhooks treat unset like today's zero.

Class conversion annotation preservation and metadata isolation use shared hub helpers; each spoke retains explicit generated conversion hooks and scalar field mappings. Shared projection/restore logic preserves older-writer per-field precedence for classes and immutable class instances. Resource spec conversion composes the allocation and CPU/memory-pair converters; shared pair helpers preserve fixed-range deep copies and default-only projection. Allocation-only conversion leaves guest size untouched.

Push field/version/value combinations, nil/zero/empty handling, conversion round trips and older-writer edits into unit tests. Use envtest for storage/pruning/CEL/admission and conversion-webhook behavior, and vcsim/provider tests for configuration translation. E2E proves representative complete workflows: a new-shape class produces the expected VM spec and realized configuration; legacy classes and healthy workloads survive a real baseline-to-candidate upgrade and remain usable afterward. Old-version API writes to the candidate alone are not upgrade coverage. Each PR records what lower layers prove and the remaining E2E responsibilities. Test results must distinguish executed checks from unavailable testbed coverage.

## Technical context

| Field | Value |
|---|---|
| Language | Go (repo toolchain) |
| API | `vmoperator.vmware.com/v1alpha6` (hub, reshaped in place: it exists only on main, and the 9.1 release ends at v1alpha5); conversion from v1alpha1–v1alpha5 |
| Inputs | `ConfigTarget`, `VirtualMachineConfigOptions`, `VirtualMachineGuestOptions` from spec 001 |
| Testing | Ginkgo/Gomega; envtest for CRD, CEL and conversion behavior; vcsim; E2E on a Supervisor in the quarantined capability pipeline |
| Feature gate | `supports_vm_service_classless_vm`, read as `pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM` (vmop-4313), replaces both previous capability keys and feature flags; Milestone 2 adds the Tenant VM Classes capability (vmop-4339), which depends on it |
| Provider | Class and namespace APIs, class API generation and drift checks, reserved profile publication, capability advertisement, Supervisor integration; tracked in the provider's spec (tasks.md T910–T916) |

## Constitution check

- [ ] **API compatibility.** v1alpha6 has not shipped, so its class type is changed in place; v1alpha5 and older convert to it, and no field is removed from a shipped version. The round-trip annotation wiring lands first.
- [ ] **Unset vs `[]`.** `*[]string` for every zone list, a deliberate exception to Kubernetes list conventions, recorded on the vAPI page §5.1.
- [ ] **CRDs.** Root, groupversion and deepcopy markers; `make generate-go generate-manifests`; manifests checked in.
- [ ] **Controllers are thin.** The governance check is one exported package in `pkg/`, called by the VM webhook, the VM reconciler and placement.
- [ ] **No direct vSphere calls in controllers.** Compatibility reads only `ConfigTarget` and the options objects.
- [ ] **Webhooks.** CEL for structural rules (value shapes, `governs.zones` within `spec.zones`); Go for cross-object rules (one governing class per zone, class-vs-class bounds, VM governance, reserved profiles).
- [ ] **Controllers modify only status (deviation).** The VM reconciler writes VM spec in three places: the same-class resize rewrite, schema upgrade, and the re-default after a class change. Precedent: `pkg/providers/vsphere/upgrade/virtualmachine/vm_schema_upgrade.go`. The spec patch is a separate write with an optimistic lock, not part of the deferred patch helper, so a concurrent user edit fails with a conflict and is retried. Recorded in "Complexity tracking".
- [ ] **Status.** `observedGeneration` and `Ready` on the class; per-zone conditions in `status.zones`.
- [ ] **Fan-in writes.** `Zone.status.governingClasses` is written by one controller from many classes: patch with an optimistic lock and skip unchanged writes.
- [ ] **Feature flags.** Every new behavior checks `pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM`. v1alpha6 `VirtualMachineClass` objects always use the new shape, whether or not the `supports_vm_service_classless_vm` capability is enabled. The capability gates webhook behavior (governance, defaulting from governing classes, the new VM and class rules) and controller reconciliation (compatibility, compliance, placement); toggling it takes effect without a restart.
- [ ] **E2E.** Every user-visible behavior ships with E2E coverage in the same story, in the quarantined capability pipeline until enablement.
- [ ] **Public repo.** No internal links or ticket IDs other than `vmop-NNN` and `WIKI page NNN`.

## Code areas

| Area | Paths |
|---|---|
| Class API | `api/v1alpha6/virtualmachineclass_types.go`, value types in `api/v1alpha6/`, conversion in `api/v1alpha5` and older, `api/utilconversion` |
| VM API | `api/v1alpha6/virtualmachine_types.go`: `spec.reservedProfileName`, `status.governingClassNames`, conditions, observed fields; `spec.resources.shares`; per-type device lists in `virtualmachine_hardware_types.go` with vmop-3791 |
| vmx-23 CPU fields | CPU `reservationLockedToMax` and NUMA fixed auto-affinity on the VM, the class and VM status; a separate story (vmop-4428), blocked on vSphere and govmomi with vmx-23 |
| Zone mirror | `external/tanzu-topology/api/v1alpha1/zone.go`: `status.governingClasses` |
| Capability | `pkg/config/capabilities`, `pkg/config` |
| Governance | new package under `pkg/`: resolve the governing class, compare a VM or a class with it |
| Class webhooks | `webhooks/virtualmachineclass/{mutation,validation}` |
| VM webhooks | `webhooks/virtualmachine/{mutation,validation}` |
| Class controller | `controllers/virtualmachineclass` (moving the `ReservedProfileID` reader in `virtualmachineclass_controller.go` to `reservedProfileName`) |
| VM reconciler | `pkg/providers/vsphere` (compliance step before power state; reservation from the VM field in `virtualmachine/configspec.go`), `pkg/providers/vsphere/upgrade/virtualmachine/vm_schema_upgrade.go` (backfill of `spec.reservedProfileName`), `controllers/virtualmachine` |
| Reserved profiles | remove `VirtualMachineReservedProfile` from `api/v1alpha6`; read RBAC in `config/rbac`; the writer is the provider |
| Provider API mapping markers | `api/v1alpha6/virtualmachineclass_types.go` and the value types; field-coverage check under `api/` |
| Placement | `pkg/providers/vsphere/placement` |
| Zone mirror controller | `controllers/infra/zone` |
| Environment browser | `controllers/vim/*`, `controllers/virtualmachineconfigoptions`, `config/rbac` |
| Removal | `external/vim/api/v1alpha1/virtualmachine_config_policy_types.go`, `config/crd/external-crds`, `controllers/infra/zone`, `config/rbac`, `test/e2e/vmservice/vmservice/configpolicy` |
| E2E | `test/e2e/vmservice/` suites, labeled for the quarantined capability pipeline |
| Docs | `docs/` |

## API strategy

- **Class.** Every configuration field the class bounds is a typed value: number `{min, max, default}` (`default` required when `min` or `max` is set; an unset bound is open, limited by hardware or a parent class), enum `{allowed, default, required}`, string `{allowed, denied, default, required}`, boolean `{allowOverride, default}`, list `{count, default, allowed, denied}` (model.md, "List policies": glob matchers, `denied` first, the first matching `allowed` entry governs an item and carries its `count` and field policies, `default` fills only an omitted list), set `{default, allowed, required}`. Devices are one list per type at the VM's paths (agreed with vmop-3791, T020); NICs are `network.interfaces.{count, type, default, vmxnet3}` with one ordered `default`; `hardware.version` is an `int32` range over the actual version; shares are `resources.shares.{cpu,memory}` (vmop-4479). One reflection-based evaluator applies every policy, and a schema test pairs each policy with one VM field. `configSpec` keeps only pass-through fields; an elevated path in it is moved for older writers and rejected for writers on v1alpha6.
- **Reserved capacity.** `reservedProfileName` is an `EnumPolicy` `{default, allowed, required}` of profile names, at the same path as the VM's `spec.reservedProfileName`; `EnumPolicy` was chosen over `ListPolicy` because the VM value is one name and list add/remove/match semantics don't fit a single reservation. Names must resolve to a `VirtualMachineReservedProfile` in the namespace, and `allowed` is required when `default` is set. v1alpha5 `reservedProfileID: X` converts to `{default: X, allowed: [X], required: true}`; down, `reservedProfileID` = `default`; up, a `reservedProfileID` that differs from the annotation's default (an older-API writer changed it) resets the field to `{default: Y, allowed: [Y], required: true}`, otherwise the annotation is restored. `reservedProfileID` is removed from v1alpha6 and exists only in v1alpha5 and older; the class controller reader and the extraConfig write move to `reservedProfileName`. The provider may keep writing `reservedProfileID` through older versions. `reservedSlots` stays an `int32` with the same name and meaning, deprecated, preserved through conversion and the namespace copy (including zero), never overwritten with observed totals.
- **Reserved profiles.** `VirtualMachineReservedProfile` leaves vm-operator's v1alpha6 (unshipped, so this is safe) and is published by the provider with each profile's shape and per-zone counts (spec, "Provider contract"). vm-operator only reads it. The provider's backfill must be complete before VM admission relies on it; an unknown profile is a clear failure with no fallback.
- **VM.** `spec.reservedProfileName` is filled by the mutation webhook from the class default, like any other default; omission inherits the default, explicit `""` selects no profile, and `required: true` rejects an empty value after defaulting. The extraConfig profile ID is written from the VM field, falling back to the class while the field is unset, and removed when the field is empty. Existing VMs get the field from their class during schema upgrade; that unset-to-set write is exempt from the powered-on lock.
- **Upgrade.** Only conversion fills ranges (`min == max == default`); `spec.zones` stays unset (all zones); `externalID` = name; no class governs until an admin adds `governs`.

## Controller and webhook impact

- **Class mutating webhook**: `governs.enforcement: Deny`, the memory lock on a preset class that attaches devices.
- **Class validating webhook**: value-shape rules not expressible in CEL, elevated `configSpec` paths, `externalID` immutable, `existingVMs` required on a governing class with no parent, one governing class per zone, class-vs-class bounds, the schema-version label, `parentClassRefs` rejected until Milestone 2, reserved profiles resolve to a `VirtualMachineReservedProfile`, the class's default configuration must match its default profile, and every allowed profile must fit within the class's resource and device policy; listing a profile does not fix the class's bounds, and on edit only changes that alter an allocated profile's shape or invalidate the class's default VM are rejected (the provider's older class API keeps today's block on update and delete while capacity is assigned). `governs.zones` within `spec.zones` is a CEL rule on the type.
- **VM mutating webhook**: fill unset fields from the class, from the image, or from the governing class; fill `reservedProfileName`; on a class change (allowed where resize is allowed today, with no annotation), replace every class-supplied field from the new class and clear and re-default the fields it doesn't set.
- **VM validating webhook**: governance, inline-edit rule while `className` is set (including `reservedProfileName`), the zone rule, hardware compatibility per zone, device memory reservation, reserved-profile match (after defaulting, for class-backed and classless VMs; overhead excluded; a resize past the profile rejected), the powered-on lock on changing one set profile to another, class change of a reserved VM only while powered off. The `DenyPowerOn` power-on rejection ships with compliance (vmop-4041). Cost per request: governance runs on create and on spec changes, not on metadata-, status- or finalizer-only updates (US8). It reads from the informer cache only (the VM's class and, in Milestone 2, its ancestors; the zone's governing classes through an index; the reserved profile; the zone's environment-browser objects, which the existing hardware validation already reads), with no API-server or vCenter calls, and compares each field the class governs: one pass over the class's policies, plus matching list items against `allowed` and `denied` entries. A VM with no zone is checked once per candidate zone (Design §3.1b).
- **Class controller**: per-zone `HardwareCompatible`, `WithinGovernance`, `Governing`, resolved limits; watches `ConfigTarget` and `Zone`.
- **VM reconciler**: `GovernanceCompliant`, `status.governingClassNames`, withheld power-on for `DenyPowerOn`, same-class resize rewrite, observed fields, the reservation from the VM field (written or removed).
- **Placement**: only zones that admit the VM and are compatible.
- **Environment browser**: maximum hardware version; RBAC restricted to admins and vm-operator; no vCenter re-query on resync when the cluster is unchanged.
- **RBAC**: remove `virtualmachineconfigpolicies`; restrict the three environment-browser CRDs; read-only access to `virtualmachinereservedprofiles`.

## Epics and order

Milestone 1 enables governing classes for providers; Milestone 2 adds tenant classes.

| Epic | Scope | Depends on |
|---|---|---|
| vmop-4038 — API, upgrade and capability | capability, quarantined pipeline, v1alpha6 schema (including removing `VirtualMachineReservedProfile`), conversion, VM and Zone API fields, shares (vmop-4479), policy removal, environment-browser completion | the VM device lists from vmop-3791 (T020) |
| vmop-4039 — Governance engine and class compatibility | governance package, class `HardwareCompatible`, resolved limits, governance status and Zone mirror | the schema (vmop-4315) |
| vmop-4201 — Class webhooks and provider API markers | class mutating and validating webhooks (vmop-4324, vmop-4325), provider API mapping markers (vmop-4326) | the schema; the governance package for class-vs-class bounds |
| vmop-4040 — VM create and edit | VM defaults, VM governance validation, device memory reservation, zone rule, reserved capacity | the governance package; the VM API fields; the provider's reserved profile publication (T910) for reserved capacity |
| vmop-4041 — Compliance, placement and enablement | `GovernanceCompliant`, the `DenyPowerOn` power-on rejection, placement filter, enablement, docs | the VM webhooks; the provider's capability advertisement (T911) for enablement |
| vmop-4312 — Tenant VM Classes (Milestone 2) | second capability, `parentClassRefs`, class families, v2 vAPI round-trip, enablement | all of Milestone 1 |

**Sequential**: the schema → the governance package → the VM webhooks → compliance and placement → enablement.

**Parallel**:

- Within vmop-4038: the capability and pipeline, policy removal and environment-browser completion run beside the schema.
- vmop-4039's class status stories run beside vmop-4201's class webhooks once the governance package lands.
- Provider work (T910–T916) runs beside the vm-operator epics; it needs the schema (vmop-4315) and, for the class API, the markers (vmop-4326).
- Docs run beside vmop-4041.

## Timeline

Two-week sprints from 2026-10-20; the sprint covering 2026-12-15 to 2027-01-11 includes the holidays.

| Epic | Three engineers | Two engineers |
|---|---|---|
| vmop-4038 | 2026-10-20 → 2026-11-16 | 2026-10-20 → 2026-11-16 |
| vmop-4039 | 2026-11-03 → 2026-11-30 | 2026-11-03 → 2026-11-30 |
| vmop-4201 | 2026-11-17 → 2026-12-14 | 2026-11-17 → 2026-12-28 |
| vmop-4040 | 2026-12-01 → 2027-01-11 | 2026-12-01 → 2027-01-25 |
| vmop-4041 | 2026-12-15 → 2027-01-25 | 2026-12-15 → 2027-02-08 |
| vmop-4312 | 2027-01-26 → 2027-03-08 | 2027-01-26 → 2027-03-22 |

## Provider work

Tracked in the provider's spec and listed in tasks.md as dependency tasks T910–T916 with their vmop keys: reserved profile publication and backfill (T910), capability advertisement (T911), the v2 class API (T912, vmop-4327), the older class API and the namespace API (T913, vmop-4328), Supervisor and namespace-copy integration (T914, vmop-4329), class API generation and drift checks (T915, vmop-4392), and the vpxd config field drift check (T916, vmop-4393). vm-operator work that consumes them: vmop-4334 needs T910; vmop-4337 needs T911; T912 and T915 need vmop-4315 and vmop-4326.

## Test strategy

- Unit tests with `testlabels` category labels for every webhook rule and the governance package; envtest for every CEL rule and for conversion, including the three-state zone round trip.
- vcsim for the class controller, the VM reconciler, placement and the environment-browser re-query rule (call counts on the fake provider).
- E2E ships inside each story, in the quarantined capability pipeline (vmop-4314); the enablement story (vmop-4337) takes it out of quarantine after a full sweep.

## Rollout

- Existing classes convert with no manual step; no class governs until an admin adds `governs`, so behavior doesn't change on upgrade.
- The capability stays off until vmop-4337. vm-operator turns flex behavior on only when the provider advertises the capability, which it does once its contract is met (spec, "Provider contract"); the Supervisor model choice is on WIKI page 3119061412.
- The policy is removed in the same release; its enforcement never shipped.
- Release notes: v1alpha6 class fields, classless VMs in governed zones, `GovernanceCompliant`, `spec.reservedProfileName`.

## Complexity tracking

| Deviation | Why | Simpler alternative rejected |
|---|---|---|
| `*[]string` zone lists distinguish unset from `[]` | "No zones" and "all zones" must not collapse | A plain list: dropping `[]` would make a class available everywhere |
| The VM reconciler writes VM spec (same-class resize, schema upgrade, class change re-default) | These values come from the class and must follow it; precedent `vm_schema_upgrade.go`. A separate spec patch with an optimistic lock, apart from the deferred status patch | Asking users to re-apply the class: drift between the class and its VMs, and no backfill on upgrade |

### Class reserved-profile migration (A3)

A3 adds `reservedProfileName` policy conversion and class/provider consumers on top of A1, preserving `reservedSlots` including zero. It does not add a VM profile field or governance. Unit tests cover every older API and older-writer edits; schema integration tests validate enum membership; provider tests check the emitted profile ID. E2E reads the installed class schema (a class cannot be written by the E2E user, and the VI admin API cannot author a reserved profile): the v1alpha6 class (and class instance, with immutable classes) has `reservedProfileName` with `default`, `allowed` and `required` and no `reservedProfileID`, and v1alpha5 keeps `reservedProfileID`; conversion and upgrade behavior stay in unit and envtest coverage. This workflow does not allocate capacity, exercise the provider namespace-copy API, or claim reserved-VM realization coverage; those require a reservation-capable testbed. E2E execution remains deferred.

Profile conversion uses the shared class and class-instance annotation/projection workflow from A1, with `FixedClassProfile` and `ClassProfileDefault` retaining the profile-specific selection rules. Per-version tests preserve omitted policies, empty allowed lists and implicit single-profile defaults, and verify that an older writer can clear a profile without discarding resource ranges.

### CPU and memory category (B)

Typed `cpuAdvanced` and `memoryAdvanced` presets sit at the VM's own paths; node count uses the existing VM path `cpuAdvanced.topology.vnumaNodeCount`. Shared raw JSON projection and promotion (`ProjectClassConfigSpec`, `PromoteClassConfigSpec`) edit only the moved paths, so unknown fields, number formats and unsupported legacy latency or NUMA values survive; supported presets become concrete policies, and every older API version converts through the same functions. The v1alpha6 to older direction renders typed defaults back into `configSpec`; the conversion annotation additionally stores the compute policies (and the residual `configSpec` only when conversion changes its bytes) so an unchanged older write restores them and an edited value wins.

A `configSpec` memory allocation (MB) is not promoted to `resources` in this PR. The class instance hash covers the `configSpec` but not `resources`, so moving the allocation would change the hash of every existing class that has one and give it a new instance (T122 migrates the hash, then T103r converts the allocation). CPU allocation in MHz stays in `configSpec` (T023). Presets that only the raw `configSpec` held are promoted as policies a VM value can override (`allowOverride: true`, a default and no bounds), because the VM's own spec has always taken precedence over the class `configSpec`; only a typed policy that a v1alpha6 writer marks fixed replaces a VM value.

VM admission defaulting of the class CPU and memory presets is not part of PR B; it moves to T400. Until then a VM gets the class presets in vSphere through the provider (create, update and resize build the `ConfigSpec` from the projection below), but not in its `spec.cpuAdvanced` and `spec.memoryAdvanced`. When T400 adds it, the defaults must never make a VM invalid (High latency needs the full reservations the VM validation requires, the reservation lock excludes an explicit memory request, topology must fit the VM's CPU count), update only after the schema upgrade, and let a VM value stand unless the policy fixes the field or the value is outside it.

The class webhook rejects a Normal or High latency default next to a raw `simultaneousThreads` other than 1, and conversion, the hash and the provider never rewrite a raw `simultaneousThreads` except to set it for `HighWithHyperthreading`.

An older writer that changes a promoted value keeps the preserved governance (`allowOverride`, bounds, allowed values) and takes only the new default; a default outside the preserved bounds or allowed values replaces the policy with the older writer's overridable value, as an edited resource range is replaced. The vNUMA node count is derived from the older writer's raw cores per NUMA node and the new CPU count, then restored by the same rule. Down-conversion for older versions never fails: a preset the older view cannot express is left out of it and stays in the conversion annotation. The provider and the class hash use strict projection and report a preset or ConfigSpec they cannot render as an error, like any other ConfigSpec error. A ConfigSpec object left with only its type name after promotion is treated as empty. Classes are stored at v1alpha6 on main, so promotion happens on the first write through an older version, not on a plain read.

Restoring an older write keeps each compute setting in exactly one place, the typed policy or the raw `configSpec` key, never both and never neither. The preserved raw `configSpec` and the preserved nil policies go back together, as a unit, and only when the writer left the rest of the raw `configSpec` as projected; the writer's edit of a promoted value or removal of its key is never undone by the restored raw. Otherwise the policies that promotion produced stay and the raw `configSpec` stays as written. So a no-op write restores a raw-only class as stored, and a write that changes anything else in the `configSpec` (the CPU count in `numCPUs`, an unrelated key) promotes the presets.

Create takes class `hardware.devices` when the class has no raw `configSpec`, with typed presets applied on top; a class with a raw `configSpec` uses the projection alone, as on main. Update and resize use the projection alone, as on main. One edge case differs from main: a legacy class whose raw `configSpec` held only promotable keys, with `hardware.devices` set, has an empty raw `configSpec` once an older write promotes the keys, so create now adds its devices where main ignored them. That is acceptable: on main those devices were silently dropped, and classes wcpsvc creates carry their devices in `configSpec` `deviceChange`, so their raw `configSpec` is never emptied. A unit test pins it. The class webhook rejects typed presets that strict projection cannot render (for example a raw `"flags": 1` with `iommuEnabled`), because every VM of such a class would fail. Code that reads a class's raw `configSpec` (the storage quota webhook, the vTPM check) treats an empty one as an empty spec, since promotion can leave none.

Known limitation: down-conversion renders typed presets into the raw `configSpec` through a JSON map, which reorders its keys. That affects only classes a v1alpha6 writer gave typed presets; legacy classes stay byte-stable.

Enforcement of a typed policy is not part of PR B. A policy with `allowOverride: false` (or a fixed or bounded range) is not enforced against a VM value: `OverwriteSpecComputeConfig` always applies the VM's own value over the class's. Enforcement belongs to admission defaulting and the VM validation pair, tracked by T400 and its validation task.

Up-conversion accepts whatever an older API accepts: a ConfigSpec that is not a JSON object, or that a mapping cannot edit, is left as it is and nothing is promoted. The conversion annotation stores a marker string, which no ConfigSpec can be, when conversion created a ConfigSpec the class did not have, so a real `{}` round-trips. The class webhook reports an unreadable ConfigSpec or a mistyped `simultaneousThreads` only when a typed latency default is set.

The provider builds the create, update and resize `ConfigSpec` from the same projection, and recomputes the class's cores per NUMA node for a VM that sets its own CPU size (the class node count is kept; if the VM size does not divide by it, or the resulting cores per node do not fit the cores per socket in effect, the class value is left out and vNUMA is left to vSphere; a VM that sets its own node count wins), so a preset that conversion moved out of the raw `configSpec` still reaches vSphere. The class instance hash covers the projected `configSpec`: a class without typed presets hashes its raw `configSpec` exactly as before and keeps its hash, a class whose raw keys were promoted keeps the hash it had before promotion, and a v1alpha5 edit of a promoted key changes the hash.

The VM gets a `hotRemoveEnabled` flag, reconciled, reported in status and backfilled; omission leaves existing configuration alone. T103m and T103n defer the NUMA fixed affinity and CPU reservation lock wire mappings; no empty `cpuAdvanced.vnuma` container is introduced; typed vNUMA exposure on CPU hot-add is deferred (T103p) and the raw path is unchanged. The staged upgrade fixture gains a compute-preset class created through the VI admin API; live execution stays open in T103q.
