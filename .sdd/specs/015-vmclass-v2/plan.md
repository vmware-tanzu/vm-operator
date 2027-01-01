# Implementation Plan: Flex VM Classes (`VirtualMachineClass` v2)

- **Spec**: [`spec.md`](spec.md)
- **Epic**: vmop-4034 (design); implementation epics below
- **Date**: 2026-10-21; amended 2026-11-25 (no classless VMs for DevOps users, `governs` removed) and 2026-12-03 (design-review decisions, research.md Finding 15) and 2026-12-08 (one spec, one release, research.md Finding 17)

The technical design is WIKI page 3118085463 and its child pages (full schema, vAPI, reserved capacity, Supervisor models); [`research.md`](research.md) points at each. This plan records the constitution check, the code areas, the epic split and the order of work. The task list is in [`tasks.md`](tasks.md); the API surface is in [`model.md`](model.md).

---

## Summary

Reshape the unreleased `VirtualMachineClass` v1alpha6 with typed value shapes, `unlistedFieldPolicy`, zones, `externalID`, `name` and reserved profiles; fill VM defaults from the VM's class and check every VM write against that class in the VM webhooks; rewrite the resize fields on a class change as the 9.1 release does; report compatibility and compliance from the class and VM controllers; filter placement by the VM's class; add the mapping markers the provider's class API is generated from; remove `VirtualMachineConfigPolicy`. The provider's work is listed under "Provider work". All of it is behind the `supports_vm_service_classless_vm` capability until the enablement story. Milestone 2 adds `parentClassRefs` behind the same capability.

## Incremental delivery and verification

Start from spec PR #2067 with the resource migration PR (A1) that reshapes existing typed resources. Device policy (A2) and class reserved-profile policy (A3) independently target A1. CPU/memory, boot/advanced, inline VM devices, VM reserved-profile selection and remaining settled hardware presets follow as category PRs targeting the foundation. Actual code dependencies determine any further serial ordering. Keep conversions, consumers, generated artifacts and tests with each change. Before opening each PR, run the applicable tests and review its diff against the constitution and acceptance criteria; fix findings and retest affected behavior.

Class defaults are authoritative. CPU requests and limits are `CPUFrequency` strings with a required `MHz` or `GHz` unit on both the class and the VM (T103m), so the provider writes the MHz value without converting between them; the only conversion is a legacy class's `policies.resources` CPU in cores, converted to MHz in the conversion with the minimum host frequency the manager has cached, and back by dividing by it (T022; decided 2026-12-11, and T106e later sources the frequency from the `ConfigTarget`). Conversion moves `configSpec.cpuAllocation` and `memoryAllocation` reservation and limit into the typed `resources.requests/limits` and clears them from `configSpec`, with today's precedence (`policies.resources` wins over `configSpec`; T023, T103f). A v1alpha6 request default of 0 is rejected, and an older version's zero converts to unset. A1 (T103c) does not backfill VM resources at admission: the VM mutation webhook is unchanged, and the provider reads the class `spec.resources` at create, update and resize. The admission backfill lands with T400: it writes the fields the class sets a default for, and never clears a VM field the class doesn't default (a class change keeps a VM's CPU and memory when the new class has no default, T032); until then ordinary updates do not refresh VMs merely because a class changed. Requests, limits and shares written by a class change follow the 9.1 behavior. Checking VM edits against the class remains with the validation story (T403, in this release). Existing VM fields continue using the `Features.VMServiceClasslessVM` gate (T100) during this incremental stack; further Flex capability wiring remains separate. A v1alpha5 or older class whose request or limit is zero or empty converts to an unset v1alpha6 range, meaning no reservation or limit, and an unset range projects back to a zero value, so the provider and webhooks treat unset like today's zero.

Class conversion annotation preservation and metadata isolation use shared hub helpers; each spoke retains explicit generated conversion hooks and scalar field mappings. Shared projection/restore logic preserves older-writer per-field precedence for classes and immutable class instances. Resource spec conversion composes the allocation and CPU/memory-pair converters; shared pair helpers preserve fixed-range deep copies and default-only projection. Allocation-only conversion leaves guest size untouched.

Push field/version/value combinations, nil/zero/empty handling, conversion round trips and older-writer edits into unit tests. Use envtest for storage/pruning/CEL/admission and conversion-webhook behavior, and vcsim/provider tests for configuration translation. E2E proves representative complete workflows: a new-shape class produces the expected VM spec and realized configuration; legacy classes and healthy workloads survive a real baseline-to-candidate upgrade and remain usable afterward. Old-version API writes to the candidate alone are not upgrade coverage. Each PR records what lower layers prove and the remaining E2E responsibilities. Test results must distinguish executed checks from unavailable testbed coverage.

### Class reserved-profile migration (A3)

A3 adds `reservedProfileName` policy conversion and class/provider consumers on top of A1, preserving `reservedSlots` including zero. It does not add a VM profile field. Unit tests cover every older API and older-writer edits; schema integration tests validate enum membership; provider tests check the emitted profile ID. E2E reads the installed class schema (a class cannot be written by the E2E user, and the VI admin API cannot author a reserved profile): the v1alpha6 class (and class instance, with immutable classes) has `reservedProfileName` with `default`, `allowed` and `required` and no `reservedProfileID`, and v1alpha5 keeps `reservedProfileID`; conversion and upgrade behavior stay in unit and envtest coverage. This workflow does not allocate capacity, exercise the provider namespace-copy API, or claim reserved-VM realization coverage; those require a reservation-capable testbed. E2E execution remains deferred.

Profile conversion uses the shared class and class-instance annotation/projection workflow from A1, with `FixedClassProfile` and `ClassProfileDefault` retaining the profile-specific selection rules. Per-version tests preserve omitted policies and empty allowed lists, check that a non-empty allowed list carries an explicit default (one allowed profile is not an implicit default), and verify that an older writer can clear a profile without discarding resource ranges.

## Technical context

| Field | Value |
|---|---|
| Language | Go (repo toolchain) |
| API | `vmoperator.vmware.com/v1alpha6` (hub, reshaped in place: it exists only on main, and the 9.1 release ends at v1alpha5); conversion from v1alpha1–v1alpha5 |
| Inputs | `ConfigTarget`, `VirtualMachineConfigOptions`, `VirtualMachineGuestOptions` from spec 001 |
| Testing | Ginkgo/Gomega; envtest for CRD, CEL and conversion behavior; vcsim; E2E on a Supervisor in the quarantined capability pipeline |
| Feature gate | `supports_vm_service_classless_vm`, read as `pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM` (vmop-4313), replaces both previous capability keys and feature flags; the name is kept although DevOps users can't create classless VMs; Milestone 2 uses the same capability (no separate key, decided 2026-12-09) |
| Provider | Class and namespace APIs, class API generation and drift checks, reserved profile publication, capability advertisement, Supervisor integration and which classes reach which namespaces; tracked in the provider's spec (tasks.md T910–T916) |

## Constitution check

- [ ] **API compatibility.** v1alpha6 has not shipped, so its class type is changed in place; v1alpha5 and older convert to it, and no field is removed from a shipped version. The round-trip annotation wiring lands first. A converted class lets a VM do exactly what it could do before (model.md, "Conversion").
- [ ] **Unset vs `[]`.** `*[]string` for every zone list, a deliberate exception to Kubernetes list conventions, recorded on the vAPI page §5.1.
- [ ] **CRDs.** Root, groupversion and deepcopy markers; `make generate-go generate-manifests`; manifests checked in.
- [ ] **Controllers are thin.** The class check is one exported package in `pkg/`, called by the VM webhook, the VM reconciler, the class controller and placement.
- [ ] **No direct vSphere calls in controllers.** Compatibility reads only `ConfigTarget` and the options objects.
- [ ] **Webhooks.** CEL for structural rules (value shapes), except the rules that require a default, which are in Go because the inventory status shares the types ("Complexity tracking"); Go for cross-object rules (VM against its class, class against its parent in Milestone 2, reserved profiles). A Go webhook lets only privileged accounts create a `VirtualMachineClassInventory` or change its spec.
- [ ] **Controllers modify only status (deviation).** The class controller writes the spec of the `VirtualMachineClassInventory` objects, which it creates and owns. A controller writes VM spec in two places, both recorded in "Complexity tracking": the schema upgrade, as today (`pkg/providers/vsphere/upgrade/virtualmachine/vm_schema_upgrade.go`), and the resize fields on a class change or an annotated VM's class edit, written by the VM reconciler when it applies the resize, as main does today (T043, decided 2026-12-07).
- [ ] **Status.** `observedGeneration` on the class; `VirtualMachineClassReady` on the class, `VirtualMachineClassCompatible` on the class, and both on each `VirtualMachineClassInventory`, which covers one zone (decided 2026-12-09; revised 2026-12-29). The constitution's "set a `Ready` condition" rule is satisfied by `VirtualMachineClassReady`, the class's Ready condition, prefixed the way `VirtualMachine` prefixes its conditions (`VirtualMachineClassReady`, `VirtualMachineImageReady`); no constitution amendment is needed. Status size and write rate are measured before the resolved-limits story (T029).
- [ ] **Feature flags.** Every new behavior checks `pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM`. v1alpha6 `VirtualMachineClass` objects always use the new shape, whether or not the capability is enabled. The capability gates webhook behavior (defaults from ranged classes, edits within bounds, the class-change rewrite, the new VM and class rules) and controller reconciliation (compatibility, compliance, placement); toggling it takes effect without a restart.
- [ ] **E2E.** Every user-visible behavior ships with E2E coverage in the same story, in the quarantined capability pipeline until enablement. Every story pairs new-behavior tests with tests that v1alpha5 clients and converted classes behave as before.
- [ ] **Public repo.** No internal links or ticket IDs other than `vmop-NNN` and `WIKI page NNN`.

## Code areas

| Area | Paths |
|---|---|
| Class API | `api/v1alpha6/virtualmachineclass_types.go`, value types in `api/v1alpha6/`, conversion in `api/v1alpha5` and older, `api/utilconversion` |
| VM API | `api/v1alpha6/virtualmachine_types.go`: `spec.cpu`, `spec.memory`, `spec.reservedProfileName`, observed fields (the `VirtualMachineClassCompatible` condition ships with vmop-4335); `spec.resources.shares`; per-type device lists in `virtualmachine_hardware_types.go` with vmop-3791 |
| vmx-23 CPU fields | CPU `reservationLockedToMax` and NUMA fixed auto-affinity on the VM, the class and VM status; a separate story (vmop-4428), blocked on vSphere and govmomi with vmx-23 |
| Capability | `pkg/config/capabilities`, `pkg/config` |
| Class check | new package under `pkg/`: compare a VM, or a child class in Milestone 2, with a class, applying `unlistedFieldPolicy` and the environment-browser bounds |
| Class webhooks | `webhooks/virtualmachineclass/{mutation,validation}` |
| VM webhooks | `webhooks/virtualmachine/{mutation,validation}` (the class-change rewrite and the one-shot same-class resize replace `SetLastResizeAnnotations`-only handling in `virtualmachine_mutator.go`) |
| Class controller | `controllers/virtualmachineclass` (moving the `ReservedProfileID` reader in `virtualmachineclass_controller.go` to `reservedProfileName`) |
| VM reconciler | `pkg/providers/vsphere` (compliance step before power state; reservation from the VM field in `virtualmachine/configspec.go`; applying spec resize fields), `pkg/providers/vsphere/upgrade/virtualmachine/vm_schema_upgrade.go` and `backfill/` (shares, device lists, `spec.reservedProfileName`, pending class changes), `pkg/util/vmopv1/resize.go`, `controllers/virtualmachine` |
| Reserved profiles | remove `VirtualMachineReservedProfile` from `api/v1alpha6`; read RBAC in `config/rbac`; the writer is the provider |
| Provider API mapping markers | `api/v1alpha6/virtualmachineclass_types.go` and the value types; field-coverage check under `api/` |
| Placement | `pkg/providers/vsphere/placement` |
| Environment browser | `controllers/vim/*`, `controllers/virtualmachineconfigoptions`, `config/rbac` |
| Removal | `external/vim/api/v1alpha1/virtualmachine_config_policy_types.go`, `config/crd/external-crds`, `controllers/infra/zone`, `config/rbac`, `test/e2e/vmservice/vmservice/configpolicy` |
| E2E | `test/e2e/vmservice/` suites, labeled for the quarantined capability pipeline |
| Docs | `docs/` |

## API strategy

- **Class.** Every configuration field the class bounds is a typed value: number `{min, max, default}` (`default` required when `min` or `max` is set; an unset bound is open, limited by hardware or a parent class), enum `{allowed, default, required}`, string `{allowed, denied, default, required}`, boolean `{allowOverride, default}`, list `{count, default, allowed, denied}` (model.md, "List policies": glob matchers, `denied` first, the first matching `allowed` entry applies to an item and carries its `count` and field policies, `default` fills only an omitted list; a keyless variant for scalar values such as `pnumaNodeAffinity`), with no set policy (`SetPolicy` is removed). `{}` lists a field with no bound and no default. A field the class doesn't list follows `unlistedFieldPolicy` (`Deny` by default; `Allow` opens it within the hardware). Devices are one list per type at the VM's paths (agreed with vmop-3791, T020); NICs are `network.interfaces.{count, default}` with one ordered `default` (the `type` policy, `vmxnet3` policies and per-field NIC policies are not built in this release (not in this version; see model.md, Not in this version)); `hardware.version` is an `int32` range over the actual version; shares are `resources.shares.{cpu,memory}` (vmop-4479). One evaluator (`policy.Check`, T200) applies every policy with one typed line per field, and a schema test pairs each policy with one VM field. `configSpec` keeps only pass-through fields with no typed counterpart (typed or raw, never both; exceptions: the T024 NIC cards and `exposeVnumaOnCpuHotadd`); an elevated path in it is moved and removed for older writers and rejected for writers on v1alpha6.
- **Reserved capacity.** `reservedProfileName` is an `EnumPolicy` `{default, allowed, required}` of profile names, at the same path as the VM's `spec.reservedProfileName`; `EnumPolicy` was chosen over `ListPolicy` because the VM value is one name and list add/remove/match semantics don't fit a single reservation. Names must resolve to a `VirtualMachineReservedProfile` in the namespace, and `allowed` is required when `default` is set; a non-empty `allowed` requires a `default`, only the default is supplied to a VM, and `default: ""` supplies no profile. v1alpha5 `reservedProfileID: X` converts to `{default: X, allowed: [X], required: true}`; down, `reservedProfileID` = `default`; up, a `reservedProfileID` that differs from the annotation's default (an older-API writer changed it) resets the field to `{default: Y, allowed: [Y], required: true}`, otherwise the annotation is restored. `reservedProfileID` is removed from v1alpha6 and exists only in v1alpha5 and older; the class controller reader and the extraConfig write move to `reservedProfileName`. The provider may keep writing `reservedProfileID` through older versions. `reservedSlots` stays an `int32` with the same name and meaning, deprecated, preserved through conversion and the namespace copy (including zero), never overwritten with observed totals.
- **Reserved profiles.** `VirtualMachineReservedProfile` leaves vm-operator's v1alpha6 (unshipped, so this is safe) and is published by the provider with each profile's shape and per-zone counts (spec, "Provider contract"). vm-operator only reads it. The provider's backfill must be complete before VM admission relies on it; an unknown profile is a clear failure with no fallback.
- **VM.** A VM names a class, as today. Defaults are written into the VM spec at admission; the VM may change any field within its class's bounds; values stay on the spec with no record of who set them. A class change rewrites only the resize fields (written by the reconciler, T043; the class change wins over a value set in the same update, and `reservedProfileName` is not written), keeping a VM's CPU and memory when the new class has no default (model.md, "Defaults, edits and checks"); a class edit reaches a VM only through the same-class resize annotation, as in 9.1. `spec.reservedProfileName` is filled by the mutation webhook from the class default, like any other default. Existing VMs get the new fields from vSphere during schema upgrade; that unset-to-set write is exempt from the powered-on lock.
- **Upgrade.** Only conversion fills ranges (`min == max == default`); `unlistedFieldPolicy: Deny`, with `{}` for every field a v1alpha5 VM could already set; `spec.zones` stays unset (all zones); `externalID` and `name` = `metadata.name` in every namespace, because the class's source id is not known for a copy that was written before the field existed.

## Controller and webhook impact

- **Class mutating webhook**: `unlistedFieldPolicy: Deny` when unset. It does not set the memory reservation lock: a device class's full reservation is a validation (T301b, T405) because `requests.memory` equal to the size is an equally valid way to meet it (decided 2026-12-17).
- **Class validating webhook**: value-shape rules not expressible in CEL, a `default` for a range with a bound and for a non-empty `allowed`, `cpu` and `memory` listed in a `Deny` class, elevated `configSpec` paths, `externalID` and `name` set-once-then-immutable (a type-level CEL rule, because a rule on the field itself does not run when an update removes it) and a DNS-subdomain pattern of at most 200 characters for `externalID` and 63 for `name`, their equalities with `metadata.name` (model.md, "Identity: id and name"), `parentClassRefs` rejected while `supports_vm_service_classless_vm` is off (Milestone 2 rules in model.md, "Class hierarchy (Milestone 2)"), reserved profiles resolve to a `VirtualMachineReservedProfile`, the class's default configuration must match its default profile, and every allowed profile must fit within the class's resource and device policy; listing a profile does not fix the class's bounds, and on edit only changes that alter an allocated profile's shape or invalidate the class's default VM are rejected (the provider's older class API keeps today's block on update and delete while capacity is assigned).
- **VM mutating webhook**: fill unset fields from the VM's class; fill `reservedProfileName`; fill an omitted `network.interfaces` from the class default at create only; on a class change (allowed where resize is allowed today), only record the previous class, as today. The VM reconciler, not this webhook, writes the resize fields when it applies the resize (T043): the new class's `default` into CPU and memory when it has one (otherwise the VM keeps its value), and requests, limits, shares and the memory lock from the new class. The class change wins over a resize field the same update sets, and a class change does not write `reservedProfileName`. A VM with the same-class resize annotation follows every later edit of the class, as in 9.1 (the reconciler keeps reading the class to decide the resize, T401).
- **VM validating webhook**, on create and on every spec update: the VM against its class in its zone (including `unlistedFieldPolicy`), with the day-2 rule for VMs that don't fit (T036); the whole spec on a class change (an incompatible spec is rejected with an error); on create, a missing or uncached class admitted without the class checks and failed at reconcile with `VirtualMachineClassReady=False`; on update, a missing current class treated as non-compliant, so only the allow-listed fields may change; a class change is validated against the new class and rejected, retryable, when the new class is missing or not yet cached (proposed; spec.md, "Behavior changes"), and a VM that omits `spec.cpu` or `spec.memory` on a class with no default rejected; `className` required except for privileged accounts, as today; zone fit, computed live from the class spec and the zone's environment-browser objects (never from the class status); device memory reservation; reserved-profile match (after defaulting; overhead excluded; a resize past the profile rejected); the powered-on lock on changing one set profile to another; class change of a reserved VM only while powered off. In this release (T403). Cost per request: the check runs on create and on spec changes, not on metadata-, status- or finalizer-only updates (US8). It reads from the informer cache only (the VM's class and, in Milestone 2, its ancestors in `vmware-system-vmop`; the reserved profile; the zone's environment-browser objects, which the existing hardware validation already reads), with no API-server or vCenter calls, and compares each field the class bounds: one pass over the class's policies, plus matching list items against `allowed` and `denied` entries. A VM with no zone is checked once per candidate zone (Design §3.1b).
- **Class controller**: `VirtualMachineClassReady` and `VirtualMachineClassCompatible` on the class, combined from its zones (and Milestone 2 cases), and on each `VirtualMachineClassInventory`, with example reasons rather than an enum (model.md, "Conditions"), and resolved limits, all display only (the resolved-limits shape is set after T029); watches `AvailabilityZone`, `Zone` and the inventories. It creates the inventories and writes only their spec.
- **Inventory controller** (same package): the only writer of the `VirtualMachineClassInventory` status and labels. It computes a class from `AvailabilityZone`, `ConfigTarget` and `VirtualMachineConfigOptions`, or reads the stored results, as `spec.source` says, and merges when there is more than one class. Both controllers use the field indexes in `pkg/vmclass/index.go`.
- **VM reconciler**: `VirtualMachineClassCompatible`, `VirtualMachineClassConfigurationSynced`, applying the spec's resize fields as a resize today, observed fields, the reservation from the VM field (written or removed), the schema-upgrade backfill. It keeps reading the class to decide the resize for a VM with the same-class resize annotation (T401). It writes VM spec only in the schema upgrade and for the resize fields when it applies a resize (T043), and never withholds power-on.
- **Placement**: only zones where the VM's class is available and the VM fits, computed live from the class spec and the zone's environment-browser objects through the class check package; placement never reads class status.
- **Environment browser**: maximum hardware version; RBAC restricted to admins and vm-operator; no vCenter re-query on resync when the cluster is unchanged.
- **RBAC**: remove `virtualmachineconfigpolicies`; restrict the three environment-browser CRDs; read-only access to `virtualmachinereservedprofiles`.

## Policy package design (`pkg/vmclass/policy`)

Decided 2026-12-30. One set of policy shapes (range, bool, enum, string, list) and four operations on it:

- `Fits(shape, value)` checks one value against one policy shape and returns a reason. It takes no path.
- `Intersect(a, b)` limits class policy `a` by `b` (the zone's hardware now, a parent class's evaluated policy in Milestone 2). Its issues are `ExceedsLimits` or `NotCompliant` and name class paths. Only classes use it.
- `DefaultsOf(class)` returns the VM spec that the class gives a VM that sets nothing: only the fields with a class `default`. The VM mutating webhook applies it at create, and the class default check builds on it. This is the one place that maps a class field to a VM field.
- `Check(vm, class, bounds)` runs `Fits` on every governed VM field. Its issues name VM paths.

The class default check is `Check(DefaultsOf(class), evaluated policy)`, reported at class paths. It replaces `CheckDefaults` and the default part of `defaultWithin`. Because the default VM is a real VM, the VM relation rules (requests against limits, `reservationLockedToMax`) apply to it, and a new class field needs one line in `DefaultsOf` and one in `Check`.

**Files.** `bounds.go`: `Fits` per shape and `matchPattern`. `ranges.go`: `intersectRange` and `narrowBounds`. `intersect.go`: `Intersect`. `defaults.go`: `DefaultsOf` and `CheckDefaults`. `check.go`: `Check`, the checker and `withinBounds`. `issues.go`: `ComplianceIssues`.

**Paths.** A class path is the VM path (constitution, "VirtualMachineClass CRDs"), except `hardware.version`, which bounds `spec.minHardwareVersion` and `status.hardwareVersion`. The checker takes a path mapping: the VM check reports `spec.cpu`, and the class default check reports `cpu` with "default" in the message, so today's wording does not change. One test checks that every class policy field has a VM field at the same path, that `DefaultsOf` sets it and that `Check` names it. It also fails when a policy field has no line in `Check`.

**Order of work.** (1) Move the code, with no behavior change. (2) Make `defaultWithin` and the list helpers call `Fits`. (3) Add `DefaultsOf` and the mirror test. (4) Add the path mapping and rebuild `CheckDefaults` on `Check`, which also checks the defaults the old function missed. (5) Later, in the webhook story, the VM mutating webhook uses `DefaultsOf`. A Milestone 2 parent is not a bound for `Check` (see "Parent classes" below).

**Parent classes (Milestone 2).** Two terms. The *evaluated policy* is the class narrowed by its ancestors, with each ancestor's `unlistedFieldPolicy` applied (model.md, "Class hierarchy"). The *bounds* are the hardware limits of the zone. A parent is part of the evaluated policy, not a bound: `Check` takes only hardware limits from a bound (ranges, two booleans, pNUMA nodes, device names) and ignores its `unlistedFieldPolicy`, enums, other booleans, extraConfig and list counts.

```
parent ─┐
        ├─ Intersect ─> evaluated policy ─┐
child  ─┘                                 ├─ Check(vm, oldVM)
                       zone hardware ─────┘   (bounds)
```

`Intersect` drops a field that has no valid intersection, and a dropped field must not become open for VMs, so T601 requires that the evaluated policy keeps it closed (see T601). Nothing is built for this in the current release.

## Epics and order

Milestone 1 enables ranged classes for providers; Milestone 2 adds tenant classes.

| Epic | Scope | Depends on |
|---|---|---|
| vmop-4038 — API, upgrade and capability | capability, quarantined pipeline, v1alpha6 schema (including `unlistedFieldPolicy` and removing `VirtualMachineReservedProfile`), conversion, VM API fields and backfill, shares (vmop-4479), policy removal, environment-browser completion | the VM device lists from vmop-3791 (T020) |
| vmop-4039 — Class check and class compatibility | the class check package, the class `VirtualMachineClassReady` and the per-zone `VirtualMachineClassReady` and `VirtualMachineClassCompatible` conditions, resolved limits (after the status analysis, T029) | the schema (vmop-4315) |
| vmop-4201 — Class webhooks and provider API markers | class mutating and validating webhooks (vmop-4324, vmop-4325), provider API mapping markers (vmop-4326) | the schema |
| vmop-4040 — VM create and edit | VM defaults, edits within bounds, the class change and same-class resize, device memory reservation, zone rule, reserved capacity | the class check package; the VM API fields; the provider's reserved profile publication (T910) for reserved capacity |
| vmop-4041 — Compliance, placement and enablement | `VirtualMachineClassCompatible`, placement filter, enablement, docs | the VM webhooks; the provider's capability advertisement (T911) for enablement |
| vmop-4312 — Tenant VM Classes (Milestone 2) | `parentClassRefs`, v2 vAPI round-trip, enablement | all of Milestone 1 |

**Sequential**: the schema → the class check package → the VM webhooks → compliance and placement → enablement.

**Parallel**:

- Within vmop-4038: the capability and pipeline, policy removal and environment-browser completion run beside the schema.
- vmop-4039's class status stories run beside vmop-4201's class webhooks once the class check package lands.
- Provider work (T910–T916) runs beside the vm-operator epics; it needs the schema (vmop-4315) and, for the class API, the markers (vmop-4326).
- Docs run beside vmop-4041.

## Timeline

Dates are TBD. The earlier dates predate the 2026-11-25 amendment and the 2026-12-03 decisions and are no longer valid; the schedule is re-planned for the one release that holds Milestone 1 and Milestone 2.

| Epic | Three engineers | Two engineers |
|---|---|---|
| vmop-4038 | TBD | TBD |
| vmop-4039 | TBD | TBD |
| vmop-4201 | TBD | TBD |
| vmop-4040 | TBD | TBD |
| vmop-4041 | TBD | TBD |
| vmop-4312 | TBD | TBD |

## Release scope

One spec, one release (decided 2026-12-08; spec.md, "Release scope"). Class status resolved limits (display only, shape after T029), VM-against-class validation (T200, T403, T404, T407, T407a) and Milestone 2 (vmop-4312) are in this release. Genuinely future items are listed in model.md, "Not in this version".

## Provider work

Tracked in the provider's spec and listed in tasks.md as dependency tasks T910–T916 with their vmop keys: reserved profile publication and backfill (T910), capability advertisement (T911), the v2 class API (T912, vmop-4327), the older class API and the namespace API (T913, vmop-4328), Supervisor and namespace-copy integration (T914, vmop-4329), class API generation and drift checks (T915, vmop-4392), and the vpxd config field drift check (T916, vmop-4393). vm-operator work that consumes them: vmop-4334 needs T910; vmop-4337 needs T911; T912 and T915 need vmop-4315 and vmop-4326.

## Test strategy

The [TDS](tds.md) defines integration and E2E scenarios F01–F75. The [test execution plan](test-plan.md) maps them to suites, fixtures, delivery stories and enablement evidence.

- Unit tests with `testlabels` category labels for every webhook rule and the class check package; envtest for every CEL rule and for conversion, including the three-state zone round trip and the conversion open-field list (T035).
- vcsim for the class controller, the VM reconciler, placement and the environment-browser re-query rule (call counts on the fake provider).
- A status size and write-rate measurement at scale before the resolved-limits story (T029).
- The Phase 0 spike (T049): sanitized real-world class `configSpec` fixtures run through convert up and down (lossless), rendered `ConfigSpec` equal to the 9.1 output, no path both typed and raw (T308a), and the class check passing for every field a v1alpha5 VM could set. Defaults parity (spec.md, "Defaults parity") is verified by test against 9.1 and vcsim.
- E2E ships inside each story, in the quarantined capability pipeline (vmop-4314); the enablement story (vmop-4337) takes it out of quarantine after a full sweep. Upgrade E2E covers a VKS-style client creating VMs on converted classes.

## Rollout

- Existing classes convert with no manual step to `Deny` classes that open exactly the fields v1alpha5 VMs could set, so behavior doesn't change on upgrade.
- The capability stays off until vmop-4337. vm-operator turns flex behavior on only when the provider advertises the capability, which it does once its contract is met (spec, "Provider contract"); the Supervisor model choice is on WIKI page 3119061412.
- The policy is removed in the same release; its enforcement never shipped.
- Release notes: v1alpha6 class fields and `unlistedFieldPolicy`, VM edits within class bounds, `VirtualMachineClassCompatible`, `spec.reservedProfileName`, and that, with the capability on, VM admission checks the named class when it exists: a create with a missing class is still admitted and fails at reconcile with `VirtualMachineClassReady=False`, while an update of a VM whose class is missing can change only the allow-listed fields (the same-class resize annotation keeps its 9.1 behavior).

## Complexity tracking

| Deviation | Why | Simpler alternative rejected |
|---|---|---|
| `*[]string` zone lists distinguish unset from `[]` | "No zones" and "all zones" must not collapse | A plain list: dropping `[]` would make a class available everywhere |
| Structural rules in Go: a `default` is required for a bounded range and a non-empty `allowed` | The `VirtualMachineClassInventory` status uses the same types, and a merge of classes with different defaults has bounds and no default | Separate status types: every value type and section type would exist twice. Rules on each spec field: CEL markers on fields of nested types that both objects share would still apply to the status |
| The VM schema upgrade writes VM spec | New VM fields must hold the live values so the reconciler doesn't reset existing VMs; precedent `vm_schema_upgrade.go`. The other controller write is the resize fields on a class change or annotated class edit (T043): a class edit is not a VM admission request, so no webhook can write them. Every other VM spec write is in the mutation webhook | No backfill: unset fields are treated as the vSphere default and reset existing VMs (research.md, Finding 12). This is main's compute reconciliation (#1644, #1622), unchanged by this spec; the VM API documents an unset latency sensitivity as reverting to the vSphere default. A class change or edit writes only the 9.1 resize set (spec.md, "What an update writes") |

## VM API foundation (vmop-4317)

T108 lands on the specification branch independently of the class reshape: optional VM profile selection, per-type device lists (`hardware.vGPUs`, `hardware.dynamicDirectPathIODevices`; item `name` plus the identity fields, no count), observed status fields. The `VirtualMachineClassCompatible` condition belongs to the VM compliance story (vmop-4335, T500). Device Go types are VM-specific so this change does not reshape existing class device lists. The schema is available without the capability; the later webhook and controller stories gate runtime behavior. T110 follows vmop-4313 and the vmop-4315 profile schema, retaining the planned class-default backfill rather than adding an interim reader of `reservedProfileID`.

Validation covers v1alpha1–v1alpha5 conversion round trips (including omitted versus explicit empty selection and false versus unknown booleans), deep-copy isolation, API-server persistence and rejection of invalid device lists (missing or duplicate item names, out-of-range PCI IDs), and an experimental E2E check of the installed VM schema. The VM validating webhook rejects the new device lists and `spec.reservedProfileName` until the provider implements them ("not supported yet", removed with T108a, T110 and the vmop stories) and, permanently, while the VMServiceClasslessVM capability is off.

### CPU and memory category (B)

Typed `cpuAdvanced` and `memoryAdvanced` presets sit at the VM's own paths; node count uses the existing VM path `cpuAdvanced.topology.vnumaNodeCount`. Shared raw JSON projection and promotion (`ProjectClassConfigSpec`, `PromoteClassConfigSpec`) edit only the moved paths, so unknown fields, number formats and unsupported legacy latency or NUMA values survive; supported presets become concrete policies, and every older API version converts through the same functions. The v1alpha6 to older direction renders typed defaults back into `configSpec`; the conversion annotation additionally stores the compute policies (and the residual `configSpec` only when conversion changes its bytes) so an unchanged older write restores them and an edited value wins.

A `configSpec` memory allocation (MB) is not promoted to `resources` in this PR, and neither is a CPU allocation (MHz). The class instance hash covers the `configSpec` but not `resources`, so moving an allocation would change the hash of every existing class that has one and give it a new instance. The move is a separate story that follows the hash migration (T122, vmop-4494), and the CPU half also follows the `cpuFrequency` rename (T103m) and shares T120 (T103r tracks it). Until then both stay raw in `configSpec`. Presets that only the raw `configSpec` held are promoted as fixed policies (`allowOverride: false`, `min = max = default`, `allowed = [v]`): a v1alpha5 VM had none of these fields, so the class was the only source and a VM of the upgraded class must not change it. A v1alpha6 writer relaxes a policy by editing the typed field.

VM admission defaulting of the class CPU and memory presets is not part of PR B; it moves to T400. Until then a VM gets the class presets in vSphere through the provider (create, update and resize build the `ConfigSpec` from the projection below), but not in its `spec.cpuAdvanced` and `spec.memoryAdvanced`. When T400 adds it, the defaults must never make a VM invalid (High latency needs the full reservations the VM validation requires, the reservation lock excludes an explicit memory request, topology must fit the VM's CPU count), update only after the schema upgrade, and let a VM value stand unless the policy fixes the field or the value is outside it.

The class webhook rejects a Normal or High latency default next to a raw `simultaneousThreads` other than 1, and conversion, the hash and the provider never rewrite a raw `simultaneousThreads` except to set it for `HighWithHyperthreading`.

Conversion promotes every raw key a typed field can express, on every up-conversion, including a no-op older write; a value a typed field cannot express (`low`, `medium` or `custom` latency, a wrong type, a NUMA node size that does not divide the CPU count) stays raw. Restore of an older write is a per-field choice: a policy the writer did not change comes back as stored; a changed value keeps the preserved governance when the new default is within the preserved bounds, and otherwise takes the fixed policy promotion built from the writer's value. A raw key shadowed by a typed default is dropped. Down-conversion for older versions never fails: a preset the older view cannot express is left out of it and stays in the conversion annotation. The provider and the class hash use strict projection and report a preset or ConfigSpec they cannot render as an error, like any other ConfigSpec error. A ConfigSpec object left with only its type name after promotion is treated as empty. Classes are stored at v1alpha6 on main, so promotion happens on the first write through an older version, not on a plain read.

The class validating webhook rejects a v1alpha6 write whose raw `configSpec` holds a key a typed field can express while the typed field has no default, naming the path, so users move to the typed field; a value the typed field cannot express stays raw and the write gets an admission warning naming the path. The class mutating webhook removes a raw key once a typed default supplies it, so the two never disagree. Older API versions are never rejected: conversion promotes their keys first.

Create takes class `hardware.devices` when the class has no raw `configSpec`, with typed presets applied on top; a class with a raw `configSpec` uses the projection alone, as on main. Update and resize use the projection alone, as on main. One edge case differs from main: a legacy class whose raw `configSpec` held only promotable keys, with `hardware.devices` set, has an empty raw `configSpec` once an older write promotes the keys, so create now adds its devices where main ignored them. That is acceptable: on main those devices were silently dropped, and classes wcpsvc creates carry their devices in `configSpec` `deviceChange`, so their raw `configSpec` is never emptied. A unit test pins it. The class webhook rejects typed presets that strict projection cannot render (for example a raw `"flags": 1` with `iommuEnabled`), because every VM of such a class would fail. Code that reads a class's raw `configSpec` (the storage quota webhook, the vTPM check) treats an empty one as an empty spec, since promotion can leave none.

Known limitation: down-conversion renders typed presets into the raw `configSpec` through a JSON map, which reorders its keys. That affects only classes a v1alpha6 writer gave typed presets; legacy classes stay byte-stable.

Enforcement of a typed policy is not part of PR B. A policy with `allowOverride: false` (or a fixed or bounded range) is not enforced against a VM value: `OverwriteSpecComputeConfig` always applies the VM's own value over the class's. Enforcement belongs to admission defaulting and the VM validation pair, tracked by T400 and its validation task.

The CRD declares `configSpec` as an object in every version, so the API server rejects a non-object and prunes `null`; the in-process handling of a ConfigSpec that is not an object or that a mapping cannot edit (it is left as it is and nothing is promoted) is defensive, for objects that did not come through the API server. The conversion annotation stores a marker string, which no ConfigSpec can be, when conversion created a ConfigSpec the class did not have, so a real `{}` round-trips. The class webhook reports an unreadable ConfigSpec when any typed compute preset is set, and a mistyped `simultaneousThreads` only when a typed latency default is set.

The provider builds the create, update and resize `ConfigSpec` from the same projection, and recomputes the class's cores per NUMA node for a VM that sets its own CPU size (the class node count is kept; if the VM size does not divide by it, or the resulting cores per node do not fit the cores per socket in effect, the class value is left out and vNUMA is left to vSphere; a VM that sets its own node count wins), so a preset that conversion moved out of the raw `configSpec` still reaches vSphere. The class instance hash covers the projected `configSpec`: a class without typed presets hashes its raw `configSpec` exactly as before and keeps its hash, a class whose raw keys were promoted keeps the hash it had before promotion, and a v1alpha5 edit of a promoted key changes the hash.

CPU hot remove has no typed class or VM spec field (decided 2026-12-10): the VM does not report it in status either, and a `cpuHotRemoveEnabled` key in a class `configSpec` stays raw. Whether the VM API needs it, and whether the guest supports it (`GuestOsDescriptor.supportsCpuHotRemove` in the environment browser), is open (T103s). T103m and T103n defer the NUMA fixed affinity and CPU reservation lock wire mappings; no empty `cpuAdvanced.vnuma` container is introduced; typed vNUMA exposure on CPU hot-add is deferred (T103p) and the raw path is unchanged. The staged upgrade fixture gains a compute-preset class created through the VI admin API; live execution stays open in T103q.
