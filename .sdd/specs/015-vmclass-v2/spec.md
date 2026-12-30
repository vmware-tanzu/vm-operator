# Feature Specification: Flex VM Classes (`VirtualMachineClass` v2)

- **Feature branch**: `faisal/vmop-4034-flex-vm-classes-spec`; amended by `faisal/vmop-4034-vmclass-v2-no-classless`
- **Created**: 2026-10-08
- **Amended**: 2026-11-25 — VMs must name a class (no classless VMs for DevOps users) and `governs` is removed; a VM edits its fields within its class's bounds; fields a class doesn't list are closed unless the class allows them (research.md, Finding 13)
- **Amended**: 2026-12-03 — design-review decisions: network is `count` plus one `default` list in phase 1; `SetPolicy` is removed; a class change keeps a VM's CPU and memory when the new class has no default; same-class edits keep the 9.1 behavior; CPU requests and limits are in MHz; a class `configSpec` never holds a field that has a typed counterpart; VM admission reads the class; deferred items move to a follow-up spec (research.md, Finding 15)
- **Amended**: 2026-12-08 — one spec, one release: class status resolved limits (display only), VM-against-class validation with the day-2 rule, and Milestone 2 are in this release; only genuinely future items are listed in model.md, "Not in this version"; admission and placement compute zone fit live and never read class status; a missing class is admitted on create and limits an update to the allow list; field groups are dropped; CPU requests and limits require a MHz or GHz unit; a limit of 0 is open (research.md, Finding 17). Round 3 (2026-12-09): unlimited CPU is an unset field, a limit of 0 is a hard cap as today, Milestone 2 uses the same capability, the class and its zones carry `VirtualMachineClassReady` and `VirtualMachineClassCompatible`, the same keys as the VM, which replace `ClassCompliant`, and device groups are not in this version
- **Status**: In Progress (Milestone 1 and Milestone 2 specified, both in this release)
- **Epic**: vmop-4034 (design). Implementation epics: vmop-4038, vmop-4039, vmop-4201, vmop-4040, vmop-4041 (Milestone 1) and vmop-4312 (Milestone 2). The epic split and order are in [`plan.md`](plan.md).
- **Design**: WIKI page 3119061398 — "One Pager: VM Service: Flex VM Classes"; WIKI page 3118085463 — "Design: VM Service: Flex VM Classes" (Kubernetes side, authoritative), with its child pages for the full schema, the vAPI, reserved capacity and the Supervisor models. Summaries and pointers are in [`research.md`](research.md); the API surface is in [`model.md`](model.md).
- **Plan**: [`plan.md`](plan.md)
- **Tasks**: [`tasks.md`](tasks.md)
- **Supersedes**: the `VirtualMachineConfigPolicy` work formerly in spec 001 (Stories S8, S9.a, S9.b and S11); spec [`001-environment-browser`](../001-environment-browser/) now covers environment-browser discovery only

---

## Summary

`VirtualMachineClass` stays the object a VM names, and its fields become ranges instead of fixed values:

1. Every configuration field a class can bound has a typed value shape: number (`min`, `max`, `default`), enum, boolean or list. A fixed size is `min == max == default`, so one class can offer one size or a range. CPU requests and limits carry a required `MHz` or `GHz` unit (`"200MHz"`, `"2GHz"`) on both the class and the VM and are compared as MHz. A list policy bounds how many items a VM list holds and which ones, and the first matching entry applies to an item; each device type has its own list, and NICs have a `count` and one `default` list (typed per-field NIC policies are not built in this release (not in this version; see model.md, Not in this version)).
2. A VM names a class, as today. It inherits the class's defaults at admission and may set or change any field within the class's bounds. Only privileged accounts can create a VM without a class, as today (import, restore, failover).
3. A field a class doesn't list is closed: a VM that names the class can't set it. `spec.unlistedFieldPolicy: Allow` opens every unlisted field, bounded by the hardware (or by a parent class in Milestone 2), for a class that exposes the hardware without listing each field.
4. A class change writes the new class's `default` into the VM's CPU count and memory when it has one (otherwise the VM keeps its value), writes requests, limits and shares from the new class as in the 9.1 release, and writes the memory lock from the new class (a change from 9.1), and keeps the rest of the VM spec, which must fit the new class. A class edit changes an existing VM only when the VM has the same-class resize annotation, as in the 9.1 release; a VM that no longer fits reports it and keeps running.
5. Classes are zonal: `spec.zones` says where a class is available.
6. A class has an id and a name, both in `spec`: `spec.externalID` is the client's identity for the class and is the object's `metadata.name` in `vmware-system-vmop`; `spec.name` is the name VMs reference and is the object's `metadata.name` in a namespace copy.
7. `configSpec` keeps only pass-through fields that have no typed field: a setting is typed or raw, never both.
8. Classes live in each Supervisor's `vmware-system-vmop` namespace and are copied into namespaces; they are written through the provider's class APIs, and vm-operator's webhooks validate every write.
9. Reserved capacity follows the VM: a class offers reserved profiles as a bounded field, the VM carries the profile it uses and must match its shape, and the profiles themselves are read from `VirtualMachineReservedProfile` objects that the provider publishes.
10. `VirtualMachineConfigPolicy` is removed.

Milestone 1 (provider classes) ships all of the above behind the `supports_vm_service_classless_vm` Supervisor capability. Milestone 2 (tenant classes) adds `parentClassRefs`, so a tenant can define a class that narrows another class.

---

## Goals

- Existing classes and their clients, including v1alpha5 clients such as VKS, **MUST** keep working unchanged after upgrade, with no manual step. A converted class **MUST NOT** let a VM set anything a VM of that class couldn't set before the upgrade.
- A VM **MUST** name a class; only privileged accounts can create a VM without one, as today.
- A VM **MUST** get its unset fields from its class's defaults at admission, and **MAY** set or change any field within its class's bounds. A VM is checked against the one class it names; classes are never merged.
- A field a class doesn't list **MUST** be closed to the VM unless the class sets `unlistedFieldPolicy: Allow`.
- A class edit **MUST NOT** change an existing VM unless the VM has the `vmoperator.vmware.com/same-vm-class-resize` annotation, as in the 9.1 release. A VM that no longer fits its class **MUST** report it and keep running.
- Defaults, and the output of conversion, **MUST** keep 9.1 behavior: a converted class gives a VM the values it gets in the 9.1 release, and every default this spec introduces equals the default the same field has in vCenter. Verified by test (see "Defaults parity" and the Phase 0 spike, T049).
- After conversion and on every v1alpha6 write, a class's `configSpec` **MUST NOT** contain a field that has a typed counterpart; a setting is typed or raw, never both. A value that fails the typed field's validation stays raw, with the typed field unset, until a write sets the typed field. The remaining exceptions are enumerated in model.md, "Typed or raw, never both".
- The VM spec **MUST** be the intended state and the VM status what the platform has applied; `VirtualMachineClassConfigurationSynced` reports the gap until vm-operator applies the spec. This matters more as `configSpec` settings move into typed VM fields.
- Hardware compatibility **MUST** be reported per zone on the class, asynchronously; a class **MUST NOT** be rejected for hardware.
- A namespace user **MUST NOT** be able to read more about hardware or other classes than they could obtain.
- A VM that holds reserved capacity **MUST** match its reserved profile's shape.
- The Milestone 1 schema **MUST** allow Milestone 2 without a breaking change.
- Flex behavior, Telco VM APIs, and the configuration-policy/environment-browser pipeline **MUST** share the disabled-by-default `supports_vm_service_classless_vm` Supervisor capability (vmop-4313), which replaces the Telco and configuration-policy capabilities. Enablement is tracked by vmop-4337. The key keeps its name although DevOps users can't create classless VMs.

## Non-goals

- VMs without a class for DevOps users.
- A zone- or namespace-wide policy that bounds every VM. An admin who doesn't want a field set restricts it in every class assigned to the namespace.
- Creating or editing classes through the Kubernetes API by namespace users; classes are written by platform components only.
- Redesigning placement; placement only receives a narrower zone list.
- Bringing VCFA's provider and tenant concepts into vm-operator. Which classes are copied into which namespaces is the provider's choice.
- Moving the vCenter UI to the v2 API (a later milestone).
- Implementing the class and namespace APIs, publishing reserved profiles, or advertising the capability; these are the provider's (see "Provider contract").
- Enforcing reserved slot counts; the platform owns slots.
- Typed NIC policies beyond `count` and `default`, and the other genuinely future items (not in this version; see model.md, Not in this version). Class status resolved limits, VM-against-class validation and Milestone 2 are in this release.

---

## User stories

Personas are those in [`constitution.md`](../../memory/constitution.md). Everything below is Milestone 1 unless marked; Milestone 1 and Milestone 2 are both in this release.

### US1 — CSP admin: a class offers a range of sizes (P1)

**Acceptance scenarios**:

1. **Given** a class with `cpu: {min: 2, max: 16, default: 4}`, **when** a VM names it without setting CPU, **then** the VM spec gets 4 CPUs at admission.
2. **Given** a class that sets `min` or `max` for a number field, **when** it is written without `default`, **then** it is rejected because `default` is required. This applies to `cpu` and `memory` too (decided): a class can't say "the VM picks CPU between 2 and 16"; a class with no bounds and no default (`{}`) is how a class makes the VM choose the value (US2.9).
3. **Given** a class that sets only `min` and `default`, **when** it is stored, **then** `max` stays unset and is bounded only by the hardware (or by a parent class in Milestone 2).
4. **Given** a fixed size, **when** it is written, **then** it is expressed as `min == max == default`; the class mutating webhook does not fill missing bounds.
5. **Given** an existing v1alpha5 class, **when** it is read as v1alpha6, **then** each scalar field is `{min: v, max: v, default: v}` and the class behaves exactly as before (US17).
6. **Given** a class or a VM, **when** CPU requests or limits are written, **then** they carry a required `MHz` or `GHz` unit on both (for example `"200MHz"`, `"2.4GHz"`; the unit is case-sensitive; a bare integer, `"200m"` and other quantity suffixes are rejected), are compared as MHz in the webhooks, an unset limit means unlimited, and there is no percentage form and no conversion between class and VM; **given** `requests.cpuFrequency` above `cpu` × the zone's minimum host MHz, **then** the VM is rejected, naming the fields (model.md, "Size, requests and limits"). A v1alpha5 class's CPU in cores is converted to MHz once at upgrade with the minimum host frequency (US17.5, T022, decided).
7. **Given** a VM whose effective requests exceed its limits, or whose memory request exceeds its memory size, **when** it is written, **then** it is rejected, naming the fields; **given** a class whose defaults break those rules or whose bounds can't be met (`requests.min` above `limits.max`), **then** the class is rejected.
8. **Given** an existing class with `hardware.instanceStorage`, **when** it is read as v1alpha6, **then** instance storage is kept as the `default` of the `hardware.instanceStorage` policy (`hardware.instanceStorage.default.{storageClass,volumes}`) and VMs that name the class get it as today.
9. **Given** a class whose fields depend on each other, **when** it is written, **then** it is rejected only if a VM that sets nothing and takes every class default would be rejected, or no VM within its bounds can be valid; a combination that a VM value within the bounds could break is admitted and checked at VM admission. The class and VM webhooks run the same shared rule code (model.md, "Cross-field rules").

### US2 — CSP admin: a class bounds what a VM that names it can set (P1)

**Acceptance scenarios**:

1. **Given** a class `flex` with `cpu: {min: 1, max: 16, default: 2}`, **when** a VM that names `flex` requests 32 CPUs, **then** it is rejected, naming the field and the bounds.
2. **Given** a class with `advanced.extraConfig.denied: [{key: "guestinfo.*"}]`, **when** a VM of that class sets `guestinfo.foo`, **then** it is rejected; **given** an `allowed` entry `{key: "sched.cpu.affinity", value: {allowed: ["0-3"]}}`, **when** the VM sets that key to another value, **then** it is rejected.
3. **Given** a class with `unlistedFieldPolicy: Deny` that doesn't list `cpuAdvanced.latencySensitivity`, **when** a VM of that class sets it, **then** it is rejected, naming the field; **given** the class lists it as `{}`, **then** any value is admitted and the class supplies no default.
4. **Given** a class with `unlistedFieldPolicy: Allow`, **when** a VM of that class sets a field the class doesn't list, **then** it is admitted if the value is within what the zone's hardware reports (and within the parent class in Milestone 2); fields the class lists are still checked against their policies.
5. **Given** a class written without `unlistedFieldPolicy`, **when** it is stored, **then** it is `Deny`.
6. **Given** a class with `unlistedFieldPolicy: Deny` that doesn't list `cpu` or `memory`, **when** it is written, **then** it is rejected: a VM must have CPU and memory and couldn't set them; **given** `{}` for them, **then** a VM of the class must set them. **Given** a class with `unlistedFieldPolicy: Allow` that doesn't list them, **then** it is accepted and a VM of the class must set them.
7. **Given** a DevOps user, **when** they create a VM without `spec.className`, **then** it is rejected, as today; **given** a privileged account creating an imported, restored or failed-over VM without a class, **then** it is admitted as today, is not checked against a class, and reports `VirtualMachineClassCompatible=False`; like any VM that doesn't fit a class, it can't change anything outside the allow list of US6.2 until it complies, here by setting a class that its whole spec fits.
8. **Given** an admin who doesn't want a field set in a namespace, **when** they configure it, **then** they restrict the field in every class assigned to the namespace; there is no policy above the classes.
9. **Given** a class with no CPU or memory `default` (`{}`, or an `Allow` class that doesn't list them), **when** a VM of the class omits `spec.cpu` or `spec.memory`, **then** it is rejected at create, naming the field.
10. **Given** a class with `cpu: {}`, **when** a VM of the class sets any CPU count up to the zone's hardware maximum (`ConfigTarget` per-host limits, not the cluster totals), **then** it is admitted; a larger count is rejected, naming the field.

### US3 — DevOps user: a VM inherits its class's defaults and edits within its bounds (P1)

**Acceptance scenarios**:

1. **Given** a VM created with `spec.className: large`, **when** it is admitted, **then** every default `large` sets is written into the VM spec for fields the VM leaves unset; fields the VM sets are kept and checked against `large`.
2. **Given** that VM, **when** an update changes a field within `large`'s bounds, **then** it is admitted once the whole VM then fits `large` (the day-2 rule, T036); vm-operator applies it as it applies a resize today, and `VirtualMachineClassConfigurationSynced` is `False` until it is applied. [NEEDS CLARIFICATION: the condition's reason for an edit that isn't a class change (T039).]
3. **Given** that VM, **when** an update sets a value outside `large`'s bounds, **then** it is rejected, naming the field and the bounds.
4. **Given** `large` is edited, **when** VMs of `large` reconcile, **then** their specs are unchanged unless a VM has the same-class resize annotation (scenario 5), so a VM without the annotation keeps every value it set within `large`'s bounds; a VM that no longer fits reports `VirtualMachineClassCompatible=False` (US6).
5. **Given** a VM of `large` with the `vmoperator.vmware.com/same-vm-class-resize` annotation, **when** `large` is edited or the annotation is added or changed, **then** the VM gets the resize fields (US4.1) from `large`'s current values, and follows every later edit of `large` for as long as it has the annotation, as in the 9.1 release (`ResizeNeeded`, `pkg/util/vmopv1/resize.go`); the reconciler keeps reading the class to decide the resize (T401). The keep-if-no-default rule of US4.1 applies: an edit that removes `large`'s memory default keeps the VM's memory. The reconciler writes the resize fields into the VM spec when it applies the resize, as for a class change (T043, decided 2026-12-07). A resize field the user edits between class edits stays until the next class edit, which rewrites it from `large`.
6. **Given** a class edit that changes a typed field that shapes a VM, **when** the class controller reconciles, **then** the class's `ClassInstance` hash changes. The hash covers the typed fields that shape a VM and excludes availability, bounds and hierarchy (`zones`, `unlistedFieldPolicy`, `parentClassRefs`) and metadata (`description`, `externalID`, `name`) (T122).
7. **Given** the immutable VM classes capability is on, **when** a VM is resized within the same class, **then** it is done by setting `spec.class` to the new active instance; with the capability off, the same-class resize annotation (scenario 5) applies (T122).
8. **Given** a DevOps user, **when** an update removes `spec.className`, **then** it is rejected, as today.

### US4 — DevOps user: a VM changes its class (P1)

**Acceptance scenarios**:

1. **Given** a VM of class `A`, **when** `spec.className` changes to `B` (allowed where resize is allowed today), **then** the VM reconciler, when it applies the resize, writes `B`'s `default` into `spec.cpu` and `spec.memory` when `B` has one (T043); when `B` has no default for one of them (`{}` or unset), the VM keeps its current value, because both are required on a VM. A kept value must fit `B`'s bounds, otherwise the change is rejected, naming the field. Requests, limits and shares follow the 9.1 release: written from `B`, and reset to the vSphere default (no reservation, unlimited, `Normal` shares) only when `B` sets neither a request nor a limit for that resource; when `B` sets a limit but no request, the VM's reservation is left unchanged, as in 9.1 (research.md, Finding 14; "Defaults parity"). A reservation above the limit is invalid (decided): a kept reservation that exceeds the new class's limit makes the VM invalid (US1.7), so the class change is rejected at admission, naming the fields. `spec.memoryAdvanced.reservationLockedToMax` is written from `B` and reset to `false` when `B` doesn't set it (a change from 9.1, approved; "Divergences from 9.1").
2. **Given** that change, **when** it is validated, **then** every other field of the VM spec is untouched, `B`'s other defaults (for example a default vGPU) are not added, and the whole VM spec is validated against `B`; an incompatible spec is rejected with an error naming the field (for example a vGPU `B` doesn't allow), and the user fixes it in the same update.
3. **Given** the same update also changes a field `B`'s values would rewrite (for example CPU), **when** the resize is applied, **then** the class change wins and the field gets `B`'s value (approved 2026-12-07).
4. **Given** a powered-on VM, **when** its class changes, **then** the change is admitted at once, and the reconciler writes the resize fields into the spec and applies them at the next power-off, as a resize today; `VirtualMachineClassConfigurationSynced` is `False` with reason `ClassNameChanged` until then.
5. **Given** `B` isn't available in the VM's zone, or the VM wouldn't fit `B` there as computed live from `B`'s spec and the zone's environment-browser objects, **when** the class changes, **then** it is rejected, naming the zone's reason. Admission never reads `B`'s status.
6. **Given** a VM with a reserved profile, **when** its class changes, **then** US10.9 and US10.10 apply.
7. **Given** a VM with `cpu: 4` of class `A`, **when** its class changes to `B` with `cpu: {}`, **then** the VM keeps 4, checked against the hardware maximum; **given** `B` with `cpu: {default: 8}`, **then** the VM gets 8; **given** `B` with `cpu: {min: 8, max: 16, default: 8}`, **then** the VM gets 8.

### US5 — DevOps user: a VM without a zone is placed where its class fits (P1)

**Acceptance scenarios**:

1. **Given** a VM without `spec.zone`, **when** it is created, **then** it is admitted with its class's defaults; they are the same in every zone.
2. **Given** a VM without `spec.zone`, **when** it is placed, **then** placement receives only the zones where its class is available and where the VM fits, computed live from the class spec and the zone's environment-browser objects. Placement never reads the class status; the resolved limits (US7.7) and the zone conditions are display only.
3. **Given** a VM placed in `zone-a`, **when** it is later updated, **then** it is validated against `zone-a` only; it is never moved to another zone.

### US6 — CSP admin: VMs that no longer fit their class (P1)

**Acceptance scenarios**:

1. **Given** a VM that falls outside its class after the class is narrowed, **when** the VM reconciles, **then** it reports `VirtualMachineClassCompatible=False`, naming the fields, and keeps running; a power cycle succeeds, and vm-operator changes neither its spec nor its power state.
2. **Given** a VM that reports `VirtualMachineClassCompatible=False`, **when** an update changes only paths on the derived allow list (decided 2026-12-09): a change to a non-compliant VM is allowed when every path it changes has no counterpart in the class schema, using the same path pairing that T308's schema test enforces (for example volumes, power state and modes, metadata, bootstrap and the CD-ROM; model.md, "Per-VM inputs the class doesn't bound"), **then** it is admitted. Any other spec change requires the whole VM to comply with its class when the change is saved, and the error lists every non-compliant field, because the rules depend on other fields. A `className` change (or, for an imported VM without a class, setting a class) validates the whole VM against the new class. `VirtualMachineClassCompatible` is reported in status regardless. A VM whose class is missing at admission (deleted, or not yet cached) and a privileged VM without a class are treated as non-compliant for this rule. This whole-VM check replaces the earlier field groups (T036, dropped). The VM becomes compliant when its out-of-range fields are fixed, when it changes to a class its whole spec fits, or when an admin widens the class.
3. **Given** a VM's class is deleted, **when** the VM reconciles, **then** it keeps its values and running, and reports `VirtualMachineClassCompatible=False`, as for any VM that doesn't fit its class; its updates are limited to the allow list (scenario 2) until it names a class that exists and that the whole VM fits.
4. **Given** an existing VM after upgrade, **when** the schema upgrade fills its spec from vSphere (US17.4), **then** a value that doesn't fit its class makes it report `VirtualMachineClassCompatible=False`; it keeps running, as an imported VM does.
5. **Given** a VM, **when** it reconciles, **then** its status reports the observed firmware, change block tracking and DirectPath I/O devices, so compliance can be read from the VM.

### US7 — CSP admin: hardware compatibility is reported, not enforced on the class (P1)

**Acceptance scenarios**:

1. **Given** a class requesting a vGPU profile that exists only in `zone-a`, **when** it is created in `vmware-system-vmop` or copied into a namespace, **then** the write is accepted.
2. **Given** that class, **when** the class controller reconciles, **then** `status.zones` reports `VirtualMachineClassCompatible=True` for `zone-a` and `VirtualMachineClassCompatible=False` (example reason `DeviceNotAvailable`) for the other zones, and re-checks as hardware changes.
3. **Given** that class, **when** a VM that names it is created in a zone where it is not compatible, **then** the VM is rejected with that zone's reason. The webhook computes this live from the class spec and the zone's environment-browser objects; it never reads the class's zone `VirtualMachineClassCompatible` condition, which is display only.
4. **Given** a namespace user, **when** they read the class status or a rejection message, **then** they see per-VM limits and what the class permits, never pool totals or devices the class doesn't allow.
5. **Given** a DevOps user, **when** they read `ConfigTarget`, `VirtualMachineConfigOptions` or `VirtualMachineGuestOptions`, **then** the request is forbidden; only admins and vm-operator can read them.
6. **Given** a resync with no cluster change, **when** the environment-browser controllers reconcile, **then** vCenter is not queried again; a cluster change triggers a new query.
7. **In this release; display only.** **Given** a class, **when** the class controller reconciles, **then** `status.zones[]` lists, for every field a VM of the class can set, the values a VM can get in that zone: what the environment browser reports, within the class (and the parent in Milestone 2). Device entries carry key fields only. With `unlistedFieldPolicy: Allow`, an unlisted field is limited by the environment browser alone; with `Deny`, it is not listed. A form renders its options from this status, or, for a new class with nothing above it, from the environment-browser objects an admin can read; it never combines restrictions itself. Admission and placement never read this status; they compute the same limits live from the class spec and the environment-browser objects. The status is stored per class, and unchanged status is not rewritten (T029, research.md Finding 18).

### US8 — Admin: a VM with a passthrough device has its memory fully reserved (P1)

**Acceptance scenarios**:

1. **Given** a VM whose effective configuration has a vGPU or DirectPath I/O device, **when** its memory is not fully reserved, **then** it is rejected at create, and on spec changes while the device is attached, naming the fix.
2. **Given** such a VM, **when** only metadata, finalizers or status change, or vm-operator writes it, **then** the write is not rejected.
3. **Given** a class whose defaults attach a device, **when** it is written, **then** the class validating webhook rejects it unless the class's all-defaults VM is fully reserved (`requests.memory` equal to `memory`, or the memory reservation lock), by the same rule that rejects a device VM with less than full reservation at VM admission. The class mutating webhook does not set the lock (decided 2026-12-17): the author chooses between the lock and a full request.
4. **Given** a fixed class written through the existing class API, **when** it attaches a device, **then** the class itself still requires full memory reservation, as today.

### US9 — Admin and automation: classes keep their shape across API versions (P1)

**Acceptance scenarios**:

1. **Given** a class created or last updated through the v1alpha6 CRD version, **when** a client writes it through an older CRD version, **then** the write is accepted and converted (T025): a rendered value the writer changed replaces the default, and the rest is restored from the conversion annotation. **When** an admin edits it through the provider's older class API, **then** the provider's class ownership change decides: an edit the v1 API can show is allowed and flips the class to v2, and an edit it can't show is denied unless allow-incompatible is set (spec.md, "Provider contract"); vm-operator doesn't take part.
2. **Given** a class in `vmware-system-vmop`, **when** the provider copies it into a namespace through v1alpha6, **then** every v1alpha6 field reaches the namespace copy.
3. **Given** an association entry with `zones` unset, `[]` or a list, **when** the namespace copy is written, **then** the three states stay distinct through every layer.
4. **Given** an existing class, **when** it is migrated, **then** its `metadata.name` is unchanged and `spec.externalID` and `spec.name` both equal it.
5. **Given** a class in `vmware-system-vmop` named `abc123` with `spec.name: gold`, **when** the provider copies it into a namespace, **then** the copy's `metadata.name` is `gold`, its `spec.name` is `gold`, and its `spec.externalID` is `abc123`; a VM there names the class `gold`.
6. **Given** a class with `externalID` or `name` set, **when** an update changes either through any served version, **then** the write is rejected, naming the field and its current value; setting an unset one is allowed.
7. **Given** two classes in `vmware-system-vmop` with different ids and the same `spec.name`, **when** they are written, **then** both are accepted; **when** the provider copies both into one namespace, **then** the second copy fails because `metadata.name` is already taken there.
8. **Given** a class written without `externalID` or `name` (for example by a v1alpha5 client), **when** it is admitted, **then** the mutating webhook fills them as in model.md, "Identity: id and name"; a class whose `externalID` or `name` breaks those rules, is not a DNS subdomain, or is too long (200 characters for `externalID`, 63 for `name`), is rejected, naming the field and the rule.
9. **Given** a change to the v1alpha6 class types, **when** a field has neither a provider API mapping marker nor an explicit exclusion, **then** the field-coverage check fails.
10. **Given** the v1alpha6 class CRD schema, **when** the schema test runs, **then** every field a class can bound matches exactly one value shape by its field set, every class policy pairs with exactly one VM field (`hardware.version` by its named mapping), and every device list is a map list keyed by `name` whose class entries use the same key fields as its environment-browser entry.

### US10 — CSP admin: reserved capacity works with flex classes (P1)

**Acceptance scenarios**:

1. **Given** an existing class with `reservedProfileID: X`, **when** it is read as v1alpha6, **then** it has `reservedProfileName: {default: X, allowed: [X], required: true}` and no `reservedProfileID` (removed in v1alpha6), and VMs that name it keep using the reservation.
2. **Given** a v1alpha6 class whose `reservedProfileName` has several allowed names, **when** it is read through v1alpha5 (where `reservedProfileID` = `default`) and written back unchanged, **then** the v1alpha6 value is restored; **when** an older-API writer changes `reservedProfileID` to `Y`, **then** the class becomes `{default: Y, allowed: [Y], required: true}`.
3. **Given** a class whose `reservedProfileName` has a default, **when** a VM that names it is created without `spec.reservedProfileName`, **then** the mutation webhook fills the default; an explicit `""` selects no profile, and is rejected when `required: true`.
4. **Given** a class whose `reservedProfileName` sets `default` without `allowed`, or names a profile with no `VirtualMachineReservedProfile` in the namespace, or whose default configuration doesn't match its default profile, or lists a profile that doesn't fit within its resource and device policy, **when** it is written, **then** it is rejected. Listing a profile does not fix the class's bounds; VMs are validated against the selected profile's shape (scenario 6).
5. **Given** a VM that sets `spec.reservedProfileName`, **when** the name is not in its class's `allowed` list, **then** it is rejected.
6. **Given** a VM with a selected profile after defaulting, including a privileged VM without a class, **when** its CPU count, CPU reservation or limit, memory reservation or limit, or device identities (with how many devices have each) differ from the profile, **then** it is rejected, naming the field and the profile. Overhead is not compared. A resize past the profile is rejected the same way.
7. **Given** a powered-off VM, **when** an update changes `spec.reservedProfileName` to another name its class allows, **then** it is admitted if the VM matches the new profile's shape.
8. **Given** a powered-on VM with `spec.reservedProfileName` set, **when** an update changes it to another set value, **then** it is rejected; vm-operator setting it from unset (schema upgrade) is allowed.
9. **Given** a powered-on VM with a reserved profile, **when** its class changes, **then** it is rejected; the class can change only while the VM is powered off. [NEEDS CLARIFICATION: whether the platform honors a changed or removed profile on a VM without a restart of its management service; until it does, this stays powered-off only. Tracked in the provider's spec.]
10. **Given** a VM whose class changes, **when** the change is admitted, **then** the class change does not write `spec.reservedProfileName`, as in the 9.1 release, where the profile is set at create only; the whole-VM check still applies (US6.2), so a VM with a profile that the new class doesn't allow is rejected, naming `spec.reservedProfileName`, until the user fixes the profile in the same update; vm-operator writes or removes the profile ID in the VM's extraConfig from `spec.reservedProfileName`. A class with no profile converts to nil, so the unlisted-field rule applies, and a converted (`Deny`) class doesn't allow a profile.
11. **Given** an existing VM with a live `resourcepool.vmResourceProfileId`, **when** it is upgraded, **then** the schema upgrade fills `spec.reservedProfileName` from that live ID (resolved to a profile name through `VirtualMachineReservedProfile`), not from its class: the 9.1 release sets the profile at create only, and a class change or class edit never updates it, so the live value can differ from the VM's current class. Such a VM reports `VirtualMachineClassCompatible=False` (US6.4) and keeps running. A VM with no live key stays unset, and an ID that resolves to no profile leaves the field unset and the key untouched. vm-operator sets the VM's reservation from the VM field only.
12. **Given** a class with VMs holding an allocated profile, **when** it is edited through v1alpha6, **then** only changes that alter the profile's shape or make the class's default VM invalid for it are rejected. (The provider's older class API keeps today's block on update and delete while capacity is assigned; see "Provider contract".)
13. **Given** a class with `reservedSlots`, **when** it is converted or copied into a namespace, **then** the value, including zero, is kept and never replaced with observed totals.
14. **Given** a class whose `reservedProfileName` has `required: true`, **when** it is written, **then** it is rejected unless it has a non-empty `default`; otherwise a VM of the class could never select a profile. One allowed profile is not an implicit default (`EnumPolicy`).
15. **Given** a class whose `reservedProfileName.allowed` has more than 64 items, or an item longer than 253 characters, **when** it is written, **then** it is rejected; the bounds keep the CEL cost bounded, and profile names are DNS subdomains (reserved profile policy, PR #2193).
16. **Given** a VM with profile `P` whose `spec.className` changes to a class that doesn't allow `P` (a converted class, or a class with no profile), **when** the update is admitted, **then** it is rejected, naming `spec.reservedProfileName`; **when** the same update also sets `spec.reservedProfileName` to a name the new class allows (or `""` where it is not required) and the whole VM then fits the new class, **then** it is admitted, and vm-operator updates the profile key in the VM's extraConfig.

### US11 — Platform engineer: `VirtualMachineConfigPolicy` is removed (P2)

**Acceptance scenarios**:

1. **Given** a Supervisor upgraded to this release, **when** a `Zone` reconciles, **then** no `VirtualMachineConfigPolicy` is created, and the CRD is not installed.
2. **Given** the environment-browser pipeline from spec 001, **when** the policy is removed, **then** `ConfigTarget`, `VirtualMachineConfigOptions` and `VirtualMachineGuestOptions` keep working unchanged.

### US12 — Platform engineer: flex behavior is gated by `supports_vm_service_classless_vm` (P1)

**Acceptance scenarios**:

1. **Given** a Supervisor without the `supports_vm_service_classless_vm` capability, **when** a class or VM is written, **then** VMs behave as with v1alpha5 classes today: a converted class gives a VM the same values it gets in the 9.1 release, and the class write is not rejected for using ranges or `unlistedFieldPolicy`. v1alpha6 `VirtualMachineClass` objects always use the new shape, whether or not the capability is enabled. The capability gates webhook behavior (defaults from ranged classes, edits within bounds, the class-change rewrite, the new VM and class rules) and controller reconciliation (compatibility, compliance, placement).
2. **Given** the capability is enabled or disabled, **when** the capability is read by vm-operator, **then** the new webhook rules and the class controller turn on or off without a restart.
3. **Given** the quarantined E2E pipeline, **when** it runs, **then** it runs the Flex VM Classes suites with the capability enabled, separately from the main pipeline.

### US13 — Tenant admin: a class that narrows another class (Milestone 2, P2)

A class lists one parent in `spec.parentClassRefs`; it can only narrow its parent: a child that exceeds its parent is rejected, fields it doesn't list follow the child's `unlistedFieldPolicy` (`Deny` closes them, and `Allow` follows the parent's evaluated policy), and a referenced parent can't be deleted. A child's `unlistedFieldPolicy: Allow` opens its unlisted fields only as far as the parent allows them. Only the top class of a chain may set `configSpec`. Parent and child live in `vmware-system-vmop`, and vm-operator resolves the parent there, so a namespace copy of a child works whether or not its parent is copied into the namespace. Which classes reach a namespace is the provider's choice; a child narrows what a DevOps user can do only when its parent isn't also copied into the namespace. A parent edit that narrows the parent below a child is accepted; the child reports `VirtualMachineClassCompatible=False` (example reason `ExceedsParent`) and its VMs that break the parent report `VirtualMachineClassCompatible=False` (decided, T042 option 2). A child is checked against its parent's evaluated policy. In this release, gated by `supports_vm_service_classless_vm` like the rest (no separate capability). The rules are in model.md, "Class hierarchy (Milestone 2)".

**Acceptance scenarios**:

1. **Given** a parent with `cpu: {min: 1, max: 8, default: 2}`, **when** a child with `cpu: {min: 1, max: 16, default: 4}` is written, **then** it is rejected, naming only the child's `cpu`.
2. **Given** a child that doesn't list `memory`, **when** its `unlistedFieldPolicy` is `Deny`, **then** a VM of the child can't set `memory`; **when** it is `Allow`, **then** the VM's `memory` is checked against the parent's evaluated policy.
3. **Given** a parent narrowed below its child, **when** the edit is written, **then** it is accepted, each zone of the child reports `VirtualMachineClassCompatible=False` (example reason `ExceedsParent`) with the limits clamped to the parent, and VMs of the child that break the parent report `VirtualMachineClassCompatible=False`; a new VM of the child is checked against its class's evaluated policy: the chain's narrowing, which applies each ancestor's `unlistedFieldPolicy`, so a non-declaring `Deny` ancestor closes the field.
4. **Given** a parent with `hardware.vGPUs.allowed: [{profileName: "nvidia-a100-*"}]` in a zone that has `nvidia-a100-40c` and `nvidia-a100-80c`, **when** a child allows `nvidia-a100-40c`, **then** it is accepted; **when** a child allows `"nvidia-*"`, **then** it is rejected if it matches a profile in the parent's evaluated list that the parent doesn't allow.
5. **Given** a referenced parent, **when** it is deleted, **then** the delete is rejected; **given** a parent that disappears anyway, **then** new VMs of the child are denied and the child reports `VirtualMachineClassReady=False` (example reason `ParentNotFound`).
6. **Given** a child with `configSpec`, or a class with `configSpec` that gains a parent, **when** it is written, **then** it is rejected.
7. **Given** a namespace that has only the child copied, **when** a VM of the child is admitted, **then** the parent is resolved in `vmware-system-vmop`.

### US14 — CSP admin: a class bounds device and NIC lists (P1)

**Acceptance scenarios**:

1. **Given** a class with `hardware.vGPUs.allowed: [{profileName: nvidia-a100-80c, count: {max: 1}}, {profileName: "nvidia-a100-*"}]`, **when** a VM asks for two `nvidia-a100-80c` vGPUs, **then** it is rejected, naming the entry's count; one 80c and two 40c are admitted.
2. **Given** the same class, **when** a VM asks for an `nvidia-h100-80c` vGPU, **then** it is rejected because no `allowed` entry matches; **given** `denied: [{profileName: nvidia-a100-10c}]`, **when** a VM asks for a 10c, **then** it is rejected even though `nvidia-a100-*` matches it.
3. **Given** entries that both match an item, **when** the VM is validated, **then** only the first applies to it: its field policies apply (for example `enableUVM: {allowOverride: false, default: false}` on the 80c entry) and the later entry's do not.
4. **Given** a class `hardware.vGPUs.default` and a VM that omits `hardware.vGPUs`, **when** it is admitted, **then** the default items are filled in; **given** a VM that sets the list, including `[]`, **then** its list is validated as supplied and nothing is merged.
5. **Given** a class whose `default` exceeds its `count`, **when** it is written, **then** it is rejected by CEL; **given** a `default` item that is denied, matched by no `allowed` entry, or exceeds its entry's `count`, **then** the class webhook rejects it; **given** a malformed glob, **then** it is rejected.
6. **Given** `count` unset at the list or entry level, **when** VMs are validated, **then** the class sets no count limit and only the platform's limits apply.
7. **Given** a class with `network.interfaces: {count: {min: 1, max: 4}}`, **when** a VM has five NICs, **then** it is rejected, naming `network.interfaces`; `count` is checked on the VM's resulting list, including the `eth0` default NIC. Typed per-field NIC policies (`type`, `vmxnet3` policies, `pnicFeatures`) are not built in this release (not in this version; see model.md, Not in this version).
8. **Given** a class with an ordered `network.interfaces.default`, **when** a VM omits `network.interfaces`, **then** it gets those NICs in that order, at create only; **given** a class without a `default`, **then** the VM gets today's default, one `eth0` on the namespace's default network (model.md, "Network interfaces").
9. **Given** a device `allowed` entry that matches nothing a zone has, **when** the class controller reconciles, **then** no condition is set and nothing is rejected; the zone's resolved limits show that the entry matches nothing.
10. **Given** a VM that sets `network.interfaces`, **when** it is admitted, **then** its list replaces the class default entirely and nothing is merged; **given** `network.disabled: true` or the v1alpha1 no-default-nic annotation, **then** the class default is not applied, as `eth0` isn't.
11. **Given** a class default NIC list, **when** a VM gets it, **then** the mutation webhook names the NICs `eth0`, `eth1`, ... in order and fills in the namespace's default network, `kind` and `apiVersion`, as it does for `eth0` today, whatever the namespace's provider.
12. **Given** the class schema, **when** a client reads `network.interfaces.default`, **then** its items have the fields of the shared `VirtualMachineNetworkInterfaceTemplate`: `type` and the seven telco `vmxnet3` fields (`uptv2Enabled`, `ctxPerDev`, `rssOffloadEnabled`, `udpRssEnabled`, `pnicFeatures`, `coalescingScheme`, `coalescingParams`) (corrected 2026-12-09) and `vnumaNodeID` (added 2026-12-10); a name, a network, `unitNumber`, `mtu`, `dhcp4`, `dhcp6`, `ipamModes`, `guestDeviceName`, `advancedProperties` and the per-VM fields aren't in the class schema. The values are defaults, not bounds; a VM may change them, and a VM list replaces the default entirely (model.md, "Network interfaces").
13. **Given** a class edit or a class change, **when** it is applied to a VM, **then** it never adds, removes or rewrites the VM's NICs.
14. **Given** a class whose default NIC sets `vnumaNodeID`, **when** the class is written, **then** it is rejected only if a VM taking every class default would be rejected or no VM within the bounds can be valid (model.md, "Cross-field rules"); **when** a VM picks a `vnumaNodeCount`, firmware or hardware version that the default NIC doesn't fit, or its image declares BIOS, **then** VM admission rejects it, naming the fields.

### US15 — CSP admin: a class bounds the hardware version (P1)

**Acceptance scenarios**:

1. **Given** a class with `hardware.version: {min: 20, max: 22, default: 21}`, **when** a VM that sets no minimum is created, **then** it gets vmx-21; **when** a VM sets `minHardwareVersion: 23`, **then** it is rejected.
2. **Given** a device that needs a higher version than the class default, **when** the VM is created, **then** it gets that version if it is ≤ `max`, and is rejected otherwise, naming the device's version. The image's version counts only through the device floors, for v1alpha6 classes as for converted ones (decided, as in 9.1; "Hardware version").
3. **Given** an existing VM below a raised `min`, **when** it reconciles, **then** it reports `VirtualMachineClassCompatible=False` and is not upgraded; **when** the user raises its `minHardwareVersion`, **then** it is upgraded at the next power-off and becomes compliant.
4. **Given** a class write that lowers `max` below a version some VMs already have, **when** it is written, **then** it is accepted with a warning, and those VMs report `VirtualMachineClassCompatible=False`.
5. **Given** a v1alpha5 class with `configSpec.version: vmx-21`, **when** it is read as v1alpha6, **then** it has `hardware.version: {default: 21}`, with no `min` and no `max`: a VM created before the class version was raised must not become non-compliant, and its day-2 edits stay allowed. The effective version is unchanged, because the version is already the higher of the class default and the VM's minimum.
6. **Given** a zone whose maximum hardware version is below the class's `max` or default, **when** the class controller reconciles, **then** that zone reports `VirtualMachineClassCompatible=False` (example reason `HardwareVersionNotSupported`).

### US16 — CSP admin: CPU and memory shares (P1)

**Acceptance scenarios**:

1. **Given** a VM with `resources.shares.cpu: {level: Custom, value: 4000}`, **when** it is created, **then** vCenter shows custom CPU shares of 4000; **given** a `value` with any other level, or `value` ≤ 0, **then** it is rejected.
2. **Given** a class with `resources.shares.cpu.level: {allowed: [Normal, High], default: High}`, **when** a VM omits shares, **then** it gets `High`; **when** it sets `Custom`, **then** it is rejected.
3. **Given** a VM with no shares and a class that sets none, **when** it is created, **then** it gets `Normal`, as today.
4. **Given** a v1alpha5 class whose `configSpec` sets CPU or memory allocation shares, **when** it is read as v1alpha6, **then** they are in `resources.shares`.

### US17 — Admin and automation: upgrade changes nothing a client can see (P1)

**Acceptance scenarios**:

1. **Given** an existing v1alpha5 class, **when** it is read as v1alpha6, **then** it has `unlistedFieldPolicy: Deny`; every value the class sets is fixed to that value, unless a v1alpha5 VM could already set the field; and every field a v1alpha5 VM could set while naming a class is listed as open, with the class's value as its default when it has one (model.md, "Conversion").
2. **Given** a v1alpha5 client such as VKS, **when** it creates or updates a VM that names a converted class, setting the fields it sets today (for example network interfaces, `minHardwareVersion` or boot options), **then** the VM is admitted as in the 9.1 release.
3. **Given** a converted class whose `configSpec` attaches a vGPU, **when** it is read as v1alpha6, **then** the device list is fixed: `default` holds the class's devices, `count` min and max are the number of default devices, and `allowed` has one entry per distinct device identity that matches exactly those devices. Once VM device lists ship (T108a), a VM of a converted class cannot add or change devices, as no v1alpha5 VM could (model.md, "Conversion").
4. **Given** an existing VM, **when** it first reconciles after upgrade, **then** the schema upgrade fills its CPU count, memory, CPU and memory requests and limits, shares and device lists from vSphere, as the telco backfill does today; **given** its class changed and the resize hasn't been applied yet (the last-resized annotation differs from `spec.className`), **then** the resize fields are filled from the class instead, so the pending resize isn't lost.
5. **Given** a v1alpha5 class whose `configSpec.cpuAllocation` or `memoryAllocation` sets a reservation or limit, **when** it is read as v1alpha6, **then** the values are in `resources.requests` and `resources.limits` (CPU in MHz, memory in bytes) and are cleared from `configSpec`, with today's precedence: `policies.resources` wins over `configSpec` for a resource it sets (T023). Decided 2026-12-16 (T022, T106e, vmop-4575): a conversion must be pure, so it never reads the minimum host CPU MHz. Converting a legacy `policies.resources` CPU in cores to v1alpha6 records the cores, and the MHz basis if one is known, in the `vmoperator.vmware.com/class-legacy-cpu` annotation (JSON: requests and limits, each with `cores` and `mhz`) and leaves `cpuFrequency` unset. The class mutating webhook then sets `cpuFrequency` to `ceil(cores × minimum host CPU MHz)` and records the basis MHz in the annotation. The minimum is the lowest non-zero `minHostCPUMHz` across the `ConfigTarget` resources when the classless VM capability is on, and the provider's cached minimum (infra node controller) when it is off; if neither is known, the class stays unset and the webhook leaves it without the zone backfill stamp; the class controller later writes the class again with a patch that changes nothing but the resource version once zone data is available, so the webhook runs again (see "A class that isn't ready"). The infra node controller is not registered when the capability is on. Down-conversion returns the original cores when `cpuFrequency` is unset or still equals the rounded-up product, and otherwise divides by the recorded MHz. An older writer that sets different cores replaces the recorded cores on that side and unsets that frequency, so the webhook resolves it again. A legacy `-1` limit converts to an empty range (unlimited). The class controller copies the annotation onto the class instance. A `configSpec` allocation is already MHz and converts directly.

---

## Scope of work

**vm-operator**:

- The v1alpha6 `VirtualMachineClass` schema (reshaped in place; v1alpha6 has not shipped), value types, `unlistedFieldPolicy`, conversion from v1alpha5 and older, and round-trip annotations.
- The VM API fields: observed status fields, `spec.reservedProfileName`, `spec.resources.shares` (the `VirtualMachineClassCompatible` condition ships with VM compliance, vmop-4335); the per-type device lists with vmop-3791.
- The class's list policies (devices, NICs, extraConfig), `hardware.version` and `resources.shares`, applied by one evaluator.
- Class mutating and validating webhooks.
- VM mutating and validating webhooks: defaults at admission, the check against the VM's class, the class-change rewrite, the one-shot same-class resize, ratcheting, device memory reservation, reserved profiles.
- The `VirtualMachineClass` controller: class and per-zone `VirtualMachineClassReady` and `VirtualMachineClassCompatible` conditions and resolved limits, all display only.
- The VM reconciler: compliance, observed status, the schema-upgrade backfill, and the reservation from the VM field.
- Moving `VirtualMachineReservedProfile` out of the vm-operator API; vm-operator only reads it.
- Placement: the zone filter for single VMs and groups.
- The environment-browser completion from spec 001: maximum hardware version, admin-only access, no re-query on resync.
- The provider API mapping markers on the v1alpha6 class Go types, which the provider's API generation reads, and a check that every field has a mapping or an explicit exclusion.
- The capability, the quarantined pipeline, enablement and docs.
- Removing `VirtualMachineConfigPolicy`.

**Provider (tracked in the provider's spec)**: the v2 class API and the older class API, the namespace API with per-class zones, generating the class API definition from the CRD and its drift checks, publishing `VirtualMachineReservedProfile` and building reserved profiles from class defaults, advertising the capability, and the Supervisor and namespace-copy integration, including which classes are copied into which namespaces (plan.md, "Provider work"; tasks.md T910–T916).

**Other teams**: the Supervisor team (the 1.5 capability, the class migrator), VCFA (move to the v2 API; whether region quota reads class sizes; which classes it copies into namespaces), VKS (classes without a CPU or memory default), the vCenter UI (hide edit actions for classes written through v1alpha6).

---

## Provider contract

vm-operator runs on a Supervisor whose provider supplies the pieces below. vm-operator states what it assumes, not how the provider does it; the provider's spec tracks the implementation (plan.md, "Provider work").

- **Reserved profiles are published.** The provider publishes a namespaced `VirtualMachineReservedProfile` for every profile a namespace can use, with the profile's shape (CPU count, CPU reservation and limit, memory reservation and limit, device identities and quantities) and per-zone counts. vm-operator only reads it.
- **Backfilled before the capability.** Objects exist for every existing allocation before the `supports_vm_service_classless_vm` capability is enabled. A profile name that doesn't resolve is a clear admission failure in vm-operator, with no fallback.
- **Older writers keep working.** The provider may keep writing `reservedProfileID` and `reservedSlots` through older API versions; vm-operator converts them (US10.1, US10.2, US10.13).
- **Capability.** The provider advertises the `supports_vm_service_classless_vm` capability; vm-operator only reads it (US12).
- **Platform enforcement.** The platform rejects, at power-on, a VM whose configuration doesn't match its named profile. vm-operator rejects the same mismatch earlier, at admission.
- **Class and namespace APIs.** The v2 class API, the older class API (including its block on editing a class with assigned capacity) and the namespace API with per-class zones are the provider's. Every class they write lands in `vmware-system-vmop` and is validated by vm-operator's webhooks; the provider copies classes into namespaces through v1alpha6, keeping unset and `[]` zone lists apart. The v2 class API exposes `unlistedFieldPolicy`.
- **Class ownership.** Which API owns a class, and which edits the older class API may make, belong to the provider's class ownership change: it annotates classes `iaas.vmware.com/vmclass-source: v1|v2`, `iaas.vmware.com/vmclass-diverged` and `iaas.vmware.com/vmclass-allow-incompatible`; its ownership webhook flips a class to v2 on an edit the v1 API can show, denies an edit the v1 API can't show unless allow-incompatible is set (the class then becomes v2 and diverged), and the v1 API drops diverged classes. vm-operator neither reads nor writes these labels (decided 2026-12-09).
- **Which classes reach a namespace.** The provider decides which classes it copies into each namespace. vm-operator only checks a VM against the class it names; in Milestone 2 it resolves a child's parent in `vmware-system-vmop`, so the parent doesn't have to be copied.

---

## Behavior changes

- **VM admission reads the class.** With the capability on, VM create and spec updates read the named class at admission. Today the VM webhooks never read the class object (they resolve `spec.className` only to set annotations), and the reconciler reads it lazily. Rules (decided 2026-12-08):
  - **Class present, create or update:** the VM is validated against it (the day-2 rule applies on update, US6.2).
  - **Class missing on create:** the VM is admitted, as today, so create stays backward compatible. The reconcile then fails the VM immediately with `VirtualMachineClassReady=False` (reason `NotFound`, or `Forbidden`, `Invalid`, `InternalError` or `GetError`, from `errToConditionReasonAndMessage` in `pkg/providers/vsphere/vmprovider_utils.go`; a missing class gives `NotFound`) and a message naming the class.
  - **Class missing on update:** the VM is treated as non-compliant, even if it complied before, so only the allow-listed fields (US6.2) may change. A class change is validated against the new class; if the new class is missing or not yet cached it can't be validated, so the change is rejected and can be retried once the class is available. This differs from create, which stays backward compatible, because a class change has a safe retry (decided 2026-12-09).
- **Capability off.** Unchanged: VMs behave as with v1alpha5 classes today (US12.1).
- **Privileged accounts.** Imports, restores and failovers without a class are admitted as today (US2.7); a privileged VM that names a class that doesn't exist is admitted at create like any other VM and fails at reconcile with the class condition. A privileged VM without a class is non-compliant, so its updates are limited to the allow list until it sets a class its whole spec fits.
- **Cache misses (decided).** The check reads from the informer cache only. A class that exists but isn't cached yet is treated like a missing class: a create is admitted without the class checks and the reconcile fails it with the class condition until the class is available and then proceeds; an update is limited to the allow list.
- **A class that isn't ready (decided 2026-12-17, reworked 2026-12-18).** A class that exists but can't be used yet is not a missing class and is not a class without a default. Not ready means either the class lacks the zone backfill stamp (vmop-4575) or, with `VMServiceClasslessVM` on, the zone's `ConfigTarget` is not known (not `Ready`, behind its `observedGeneration`, or `numHosts` unset; T400, T200, T201). The stamp is the annotation `vmoperator.vmware.com/class-zone-backfill-version` at the current version. The class mutating webhook sets it, after it ran every default that needs zone data (today the CPU frequency from the cores and the minimum host CPU MHz), only if none was left unresolved because zone data was missing, and otherwise removes it. A new zone-dependent default is a new step in the webhook plus a bump of the version, so classes written earlier are not ready until written again. The check reads the class and the cached `ConfigTarget`, never a condition, so it cannot lag. It is told apart from `VirtualMachineClassCompatible=False`, which means the zone is known and the class does not fit it. **Create:** the webhook admits the VM without the class checks and without the T047 rejection (a not-ready class has no default yet, which is not the same as a ready class with none, which rejects), marks it with a marker annotation that the mutator alone sets, and the reconcile sets `VirtualMachineClassReady=False` with reason `ClassNotReady` and a generic message that the class waits for zone data, then stops quietly: no error and no poll. A resize skips a not-ready class like a missing one. **Recovery:** the VM controller's class watch re-enqueues the VM when the class is written, which is how a stamp reaches it. The class controller, for a class without the current stamp once zone data is available, sends one patch with only the resource version, which the API server still admits as an update so the webhooks run again and stamp the class if they can resolve everything. What zone data is available means depends on the capability. With `VMServiceClasslessVM` on it is a `ConfigTarget` observed at its generation and the options objects existing, the controller watches `ConfigTarget`, `VirtualMachineConfigOptions` and `VirtualMachineGuestOptions` (ignoring events that change no status or generation), and it does not retry: the next zone event evaluates the class again. With the capability off it is the VM provider's cached minimum host CPU MHz being known (non-zero), the same value the webhook reads; nothing watches it (the node controller that caches it does not signal the class controller, and the `ConfigTarget` controller is not started), so while the stamp is missing and the value is not known the class controller requeues the class every 30 seconds. Every class is reconciled once when the manager starts, so a class that predates the upgrade is nudged then, and readiness stays "the stamp is current" in both modes. When the VM has the marker and the class is ready, the reconciler sends one metadata-only patch with the resourceVersion, which runs the mutator and validator. On that update the mutator backfills unset fields only (never overwrites) and removes the marker; while the class is still not ready it keeps the marker, and puts it back if a full-object write dropped it. The marker can't be added by an update and a user can't set it on create (it is a restricted annotation). What the validator does with a VM that carries the marker is left to the validator and mutator stories (vmop-4324, vmop-4325); the reconcile reports what is still unmet. The class-fit check is one function in `pkg/` that the validator and the reconciler share. Updates stay limited to the allow list, and delete and power operations are never blocked. Implemented with T400, T200 and T201; until then the provider holds a create against a class that lacks the stamp (vmop-4575).
- **VMs whose class was deleted, or is missing on update.** Updates to the allow-listed fields (US6.2) are admitted; any other spec change is rejected until the VM names a class that exists and that the whole VM fits (US6.2, US6.3).
- **Release notes and docs.** A doc task (T506) says that VM admission checks the class when it is found, that a create with a missing class is admitted and fails the reconcile with the class condition, as before, and that an update of a VM whose class is missing can change only the allow-listed fields.

## Defaults parity

Defaults and conversion output keep 9.1 behavior, verified by test (Goals; T049 spike; T101a; the upgrade scenarios F53 to F71 in the test design).

"9.1" is `release/vc-9.1.0`; "main" is the code on main with the capability on. v1alpha6 has not shipped, so the v1alpha6 VM and class schemas can still change, while the v1alpha5 schemas (and their CRD defaults) are fixed. A class that exists before the upgrade is a stored v1alpha5 object converted on every read until something writes it, and it may reach the provider promoted (typed fields) or raw (a `configSpec` conversion could not edit); both forms **MUST** render the same ConfigSpec as 9.1.

### Upgrade table

The rule behind every row: a class that exists before the upgrade, and the VMs created from it before and after, behave exactly as today. "Same" means the same ConfigSpec is sent to vCenter and the same VM state is observed, and an existing VM sees no reconfigure at its first reconciles that 9.1 would not have sent. Columns: what conversion writes for the upgraded class; what a VM created after the upgrade gets, compared with the same VM before; what an existing VM gets on its first reconcile after the upgrade; the verdict (Same, or the regression and its fix); the default of a new v1alpha6 class when the field is unset. Code evidence is in the defaults parity report.

| Field | Conversion writes | New VM vs before | Existing VM, first reconcile | Verdict | New class, unset |
|---|---|---|---|---|---|
| `zones` | Nothing: `spec.zones` unset = every zone of the namespace, including later ones (v1alpha5 has no zone field) | Placement gets all zones, as today | No effect | Same | Unset = all zones; `[]` = none |
| `cpu`, `memory` | `{min:v,max:v,default:v}`; zero or absent size converts to `{}` | The default is written at admission; the provider sends the same `NumCPUs` and `MemoryMB` | The schema upgrade fills them from vSphere, or from the class when a class resize is pending; no reconfigure | Same. A zero-size class: 9.1 sends 0 and vpxd decides (unverified, probably unusable); v1alpha6 rejects the VM at admission (US2.9), a divergence to confirm | `{}`: the VM must set it |
| `requests.cpuFrequency`, `limits.cpuFrequency` | `configSpec` CPU allocation to `"<n>MHz"`; legacy cores × the minimum host MHz, fixed once when the class is written (T022; cached value now, `ConfigTarget` under T106e) | Same ConfigSpec, for cores only while the cluster's minimum host frequency equals the one used at conversion | VM values backfilled from vSphere; no reconfigure | Same for `configSpec` MHz; for cores it differs if the minimum later changes, accepted as low impact (decided, T022) | Unset request = no reservation; unset limit = unlimited |
| `requests.memory`, `limits.memory` | Bytes, fixed; zero converts to unset, `-1` limit to `{}` | Same `MemoryAllocation` | No reconfigure | Same. A limit-only class change keeps the VM's reservation, as 9.1 does; a kept reservation above the new limit is rejected (decided) | Unset = reset on class change |
| `configSpec.{cpu,memory}Allocation` reservation and limit | Promoted per resource with today's precedence: a non-zero `policies.resources` value for the resource drops the whole `configSpec` allocation, otherwise the values are promoted with nil members filled (0, -1, `Normal`) | Same ConfigSpec in both the promoted and the raw form | No reconfigure | Same. `limit: 0` is not promoted: vCenter rejects a limit of 0 (T101h), so it is invalid typed and the class rejects it (decided 2026-12-11); request not above limit still applies | Unset members: no reservation, unlimited |
| `expandableReservation`, `overheadLimit` | Stay raw in `configSpec` (no typed counterpart); dropped only when `policies.resources` sets the resource, as 9.1 does | Sent whenever 9.1 sends them: the provider overlays them on the typed values | No effect | Same | Raw only; a set `overheadLimit` is rejected on a v1alpha6 write |
| `resources.shares` | `Normal` for a resource `policies.resources` sets, else the `configSpec` shares; a count that comes with a `normal`, `low` or `high` level is dropped | Same shares | Backfilled from live shares before the provider writes shares, so `High` and `Custom` VMs aren't reset (T120) | Same, if that backfill ships first | VM unset = `Normal` |
| `reservedProfileName`, `reservedSlots` | `{default:X, allowed:[X], required:true}`; slots kept, including zero | The profile key is written from the VM field; same value | T110 fills the field from the live profile key, not the class; a VM whose class was edited or moved since creation keeps its live key and reports `VirtualMachineClassCompatible=False` | Same (decided) | No profile |
| `hardware.version` | `vmx-N` to `{default:N}` (no `min`, no `max`); none to `{}` | Same: max(VM minimum, class, device floors), image only through the floors, empty sends nothing | Never upgraded by vm-operator | Same. With no `min`, a VM created before the class version was raised stays compliant and keeps its day-2 edits (decided; US15.5, T011) | Zone default; nothing sent |
| `bootOptions.firmware` | Class default from `configSpec.firmware`; field open | VM `bios`/`efi` > image > class, at create (rules below) | Not applied after create | Same, under the firmware rule below | None: image, else vpxd |
| `bootOptions.{efiSecureBoot,bootRetry,bootRetryDelay,bootDelay}` | Class defaults from `configSpec.bootOptions`; fields open | A VM with a `bootOptions` object always has the CRD defaults (`bootRetry` and `efiSecureBoot` `Disabled`), which override the class at create; with no object the class values survive | Reconciled against the live values; no new reconfigure | Same as 9.1 (rules below). A class default would be unreachable once the object exists, so the v1alpha6 VM schema drops these CRD defaults and class defaults are written at create only (decided, T108e) | None: vpxd decides |
| `bootOptions.networkBootProtocol` | Open; class `{default}` (decided 2026-12-23) | 9.1 discarded the class value at create and used `IP4` from the VM CRD default; v1alpha6 applies the class default when the VM leaves it unset (needs T108e), empty when neither sets one | Same as 9.1 | Same; with the v1alpha6 CRD default dropped, the ConfigSpec is unchanged ("" when the VM sets none) | `allowed` only |
| Hot add, nested virtualization, performance counters, IOMMU, memory hot add, `reservationLockedToMax` | Fixed policy `{default:v, allowOverride:false}`, so a VM cannot change what the class supplied (a v1alpha5 VM had no such field); the key leaves `configSpec` | Same ConfigSpec | Main's compute reconciliation (`compute_overwrite.go`, #1644 and #1622; outside this spec) treats an unset VM field as the vSphere default after a once-per-VM backfill of the live `true` values; a class change or edit never writes these fields, except `reservationLockedToMax`, which a class change writes from the new class ("What an update writes") | Same for new VMs; a class change writes the memory lock (a divergence, below); the existing reconciliation's handling of out-of-band edits is main's | vCenter default (`false`) |
| `cpuAdvanced.latencySensitivity` | Level and threads promoted as a fixed policy (`allowed: [v]`, `default: v`); `low`, `medium` and `custom` are not supported and stay raw | Same | The VM API documents an unset latency sensitivity as reverting to the vSphere default, and main's compute reconciliation (#1644, #1622) resets a live `low` or `medium` level to `Normal` because the backfill can't represent those levels. The gap is in that reconciliation and its backfill, not in this spec (T110b) | Same for new VMs; gap for `low` or `medium` VMs, fixed outside this spec | `Normal` |
| `cpuAdvanced.topology.{coresPerSocket,vnumaNodeCount}` | `numCoresPerSocket` promoted as a fixed value (`min = max = default`); `coresPerNumaNode` promoted to a fixed node count only when it divides the CPU count, else raw | Same | Backfilled; main's compute reconciliation writes auto for an unset value; a class change or edit never writes it | Same | Auto (`0`) |
| `hardware.{vGPUs,dynamicDirectPathIODevices}` | `hardware.devices` and `configSpec.deviceChange` entries to the list `default`, keeping 9.1's "`deviceChange` wins, `hardware.devices` only without `configSpec`"; `count` and `allowed` fixed to those devices | Same devices, version floor vmx-17 and memory lock | Named by the backfill; no reconfigure | Same at create; a VM of a converted class cannot add or change devices once VM lists ship (T048) | No devices |
| `hardware.instanceStorage` | Kept as the `default` of a policy (`hardware.instanceStorage.default`) | Same volumes | None | Same | No volumes |
| `network.interfaces` | The class ethernet cards and `ethernetN.*` keys stay raw in `configSpec`, the one named legacy NIC exception (T024) | The VM decides the count; default `eth0`; class cards by position | Not re-applied | Same for VMXNET3 and count; unknown for non-VMXNET3 cards (no test yet) | `count`, `default` |
| `advanced.extraConfig`, typed `advanced.*` keys | Keys to `default` with `allowed` entries; undecodable values stay raw | Class values beat global keys | Out-of-band keys survive; main clears first-class typed keys that are nil in the spec | Same for class keys; main differs from 9.1 for an out-of-band first-class key | None |
| `advanced.changeBlockTracking` | Open, or `{default:v}` | VM > class > vpxd | Reapplied only when the VM sets it | Same; unset never resets | Optional default |
| Other `configSpec` fields | Stay raw | Same | None | Same | Typed presets later |
| Class change, class edit | n/a | Resize set is size and allocations only, at power-off; the same-class annotation follows every edit (US3.5, US4.1) | A pending resize is filled from the class (T110a) | Same by spec, plus the memory lock; the reconciler writes the resize fields into the VM spec (T043) | n/a |
| Class defaults on update | n/a | n/a | On create the VM gets every class default. On update (a `className` change or an annotated same-class edit) only the resize set is written (see "What an update writes"); every other field keeps its live vSphere value | Same (decided) | n/a |
| Day-2 edits of a VM that no longer fits | n/a | A v1alpha5 client edits freely | Reports `VirtualMachineClassCompatible=False` | Decided rule (US6.2, T036): a change whose paths all have no class counterpart is always allowed (the derived allow list, decided 2026-12-09); any other spec change requires the whole VM to comply when saved, with every non-compliant field listed; a `className` change validates the whole VM. A v1alpha5 client's day-2 edit of an existing VM that no longer fits is therefore rejected until it complies, a deliberate change from 9.1 that `VirtualMachineClassCompatible` reports in advance. With the capability on, an update of a VM whose class is missing (deleted or not yet cached) is limited the same way, and a `className` change to a missing class is rejected and can be retried (proposed 2026-12-08, T046) | n/a |

### What an update writes

On create, the VM gets every class default. On update, which means a `className` change or an annotated same-class edit, only the fields 9.1 updates on resize are written: 9.1 ships `WCP_VMService_Resize_CPU_Memory` enabled and `WCP_VMService_Resize` disabled, so it runs `CreateResizeCPUMemoryConfigSpec` (`pkg/util/resize/configspec.go:58`, `release/vc-9.1.0`), which writes the CPU count (`NumCPUs`), the memory size (`MemoryMB`), and the CPU and memory allocations (reservation, limit and shares: each written from the new class when it sets it, and reset to the vSphere default when the new class sets neither a request nor a limit for that resource, while a limit-only class leaves the reservation unchanged; in every case only when the value differs from the live value). v1alpha6 adds one field to that set: `spec.memoryAdvanced.reservationLockedToMax` is written from the new class and reset to `false` when the new class doesn't set it, because the lock is part of the memory reservation and a reset reservation means nothing while the lock holds it at the full memory size. 9.1 doesn't write it (its CPU and memory resize doesn't compare it; the full resize that does is disabled), so this is a divergence (approved 2026-12-07, below). The vmx-23 CPU lock follows the same rule (vmop-4428). The VM reconciler writes the set into the VM spec when it applies the resize (T043). `spec.reservedProfileName` is not written (US10.10). Every other field (hot add, nested virtualization, performance counters, IOMMU, topology, vNUMA, latency sensitivity, devices, extraConfig, boot options, and so on) is never written by a class change or an annotated class edit, as in 9.1. This spec doesn't change main's existing compute reconciliation (`pkg/util/vmopv1/compute_overwrite.go`, #1644 and #1622), which treats an unset VM field as the vSphere default; the VM API documents unset latency sensitivity as reverting to the vSphere default. The one gap it exposes for upgrade parity is that the backfill can't represent a live `low` or `medium` latency level, so the first reconcile resets it to `Normal`; that fix is outside this spec (T110b).

### Boot options and firmware rules

- **Where 9.1 applies boot options.** On create with the create ConfigSpec and on every update (`vmprovider_vm.go:2472`, `session_vm_update.go:1235`; main `vmprovider_vm.go:2736`). The reconciler starts from the class's `configSpec.bootOptions`, overlays the VM's `bootDelay`, `bootRetry`, `bootRetryDelay` and `efiSecureBoot` only when set, and always overwrites `networkBootProtocol` from the VM (`bootoptions_reconciler.go:88-133`). Main is identical.
- **CRD defaults.** The VM's `bootOptions` is a pointer. When the object exists, `bootRetry`, `efiSecureBoot` and `networkBootProtocol` default to `Disabled`, `Disabled` and `IP4` (v1alpha5 `virtualmachine_types.go:638,670,686`; main v1alpha6 `:770-818`). So a VM that sets only `bootOptions.firmware` carries `efiSecureBoot: Disabled`, which **does** override a class `configSpec.bootOptions.efiSecureBootEnabled: true` at create; a VM with no `bootOptions` keeps the class value.
- **Design gap.** The API server defaults before the mutating webhook runs, so once the object exists these fields are never unset, a class default can't apply, and a webhook that creates the object makes the other defaults appear and be enforced. No upgraded class regresses by itself, because v1alpha5 keeps its defaults. **Decided:** the three CRD defaults are dropped from the unreleased v1alpha6 VM schema, so an unset field means "the class default the webhook wrote, else leave to vCenter", and class defaults are written at create only. The v1alpha5 schema keeps its shipped defaults, so v1alpha5 writers behave as in 9.1. For a v1alpha6 class with typed boot defaults and a VM that omits `spec.bootOptions`, the mutation webhook creates `spec.bootOptions` at create and writes the class defaults like any other class default, but never a firmware default, and `efiSecureBoot` only when the resolved firmware is EFI or unresolved; it creates no `bootOptions` object on a v1alpha5 VM or for a converted class, whose raw `configSpec` boot values the provider applies as in 9.1.
- **Firmware.** The order stays VM > image > class default, at create only. The mutation webhook **MUST NOT** write a class firmware default into the VM spec (at minimum, not when the image declares firmware): a class created in the vSphere UI always carries a firmware value, so a written default would outrank the image and fail boots. The provider resolves the order at create and the status reports the observed firmware; the VM webhook checks only an explicit VM value against `allowed`; nothing applies firmware to an existing VM.
- **vIOMMU needs EFI.** The VM webhook rejects `spec.cpuAdvanced.iommuEnabled: true` when the effective firmware is BIOS: `spec.bootOptions.firmware`, else the image's `status.firmware`, else the class's `bootOptions.firmware.default`. When none is known, or the image doesn't exist, the check is skipped and vCenter decides. A raw class `configSpec.firmware` is not consulted. On update the check runs only when the request turns on `iommuEnabled` or changes `spec.bootOptions.firmware`, so a VM that already has the combination can still be updated; the VM Operator service account is exempt on update, so the schema upgrade can record the observed setting of an existing VM.

Unverified: the shipped values of the resize flags in 9.1; vpxd defaults (cores per socket, nested virtualization, hot add), the zero-size class outcome and `expandableReservation: true`; how vCenter treats a memory lock with reservation 0; whether vCenter itself rejects a CPU or memory reservation above its limit on a VM reconfigure (the request-above-limit rule is decided regardless; vcsim doesn't check it).

### Limit-only class

When the new class sets a limit but no request for a resource, a resize leaves the VM's reservation unchanged (9.1 skips a nil member, `pkg/util/resize/configspec.go`). This is 9.1 behavior, not a bug, and v1alpha6 keeps it: the "reset to the vSphere default" rule of US4.1 applies per resource only when the new class sets neither request nor limit for it. A request above a limit is invalid (decided), as in 9.1: the 9.1 class webhook rejects it (`isRequestLimitValid`, on create and for `policies.resources` only) and v1alpha6 rejects it too (CEL for memory; the class webhook for CPU); govmomi documents that a configured limit "must be greater than or equal to the reservation", so a legacy `configSpec` allocation with a reservation above its limit was already invalid. Consequence: a limit-only class that would leave a reservation above its limit is rejected at admission (US4.1). The new rules ratchet: an existing class or VM is rejected only when a write changes the fields they check, and conversion never fails.

### Hardware version

- Today, on both the 9.1 release and main, `DetermineHardwareVersion` sends no version when the class, the VM and the device floors are all absent, and vpxd then uses its default configuration option (the cluster or datacenter default, else the latest). The device floors are PCI passthrough vmx-17, PVC vmx-15 and vTPM vmx-14; the image counts only through those floors.
- **Rule.** The effective version at create is max(VM `minHardwareVersion`, class `default`, device floors). For converted classes the image counts only through the device floors, as in 9.1. If the result is empty, nothing is sent and vpxd decides. Decided: for v1alpha6 classes too the image counts only through the device floors, as for converted classes, so nothing tells the two apart (the design §3.2 image rule isn't implemented).
- **Conversion (decided).** `vmx-N` becomes `{default: N}`, with no `min` (US15.5). A `min` would make a VM created before the class version was raised non-compliant and block its day-2 edits; the effective version is unchanged without it.
- For a v1alpha6 class with no `default` version, validation and display use the zone's default hardware version, not the zone minimum: `ConfigTarget` status has `defaultHardwareVersion` and `maxHardwareVersion` (`external/vim/api/v1alpha1/config_target_types.go`). The minimum is only the bottom of the valid range for validating `min`.

## Divergences from 9.1

Only deliberate, signed-off divergences are listed here; anything else is a bug against the Goals.

| Divergence | 9.1 | This spec | Decision |
|---|---|---|---|
| A class change with no default for CPU or memory | The class always had a value | The VM keeps its value, checked against the new class's bounds | US4.1 |
| Memory lock on a class change | Never written; a VM moved off a locked class stays fully reserved | Written from the new class, reset to `false` when the new class doesn't set it; the vmx-23 CPU lock follows the same rule | Approved 2026-12-07; US4.1, "What an update writes" |
| Who writes the resize fields | The reconciler reads the class and reconfigures the VM; the v1alpha5 VM spec has no size or allocation fields | The reconciler writes the resize fields into the VM spec when it applies the resize, and the class change wins over a value the same update sets | Approved 2026-12-07; US4.3, T043 |
| Day-2 edit of a VM that no longer fits its class | Accepted | Rejected until the VM complies, except changes to paths with no class counterpart (the derived allow list) | Decided 2026-12-03; US6.2, T036 |
| `bootOptions` CRD defaults | `bootRetry`, `efiSecureBoot` `Disabled` and `networkBootProtocol` `IP4` whenever the object exists | Dropped from the v1alpha6 VM schema; v1alpha5 keeps them | Decided; T108e |
| Update of a VM whose class is missing (deleted, or not yet cached) | Admitted | Only the allow-listed fields may change until the VM names a class that exists and that it fits; a transient cache miss on update (for example after a vm-operator restart) limits the VM the same way, an accepted consequence | Decided 2026-12-08; spec.md "Behavior changes", T046 |
| `className` change to a class that doesn't exist | Admitted; the reconcile fails with `VirtualMachineClassReady=False` | Rejected at admission, because it can't be validated against the new class; the change can be retried once the class exists | Signed off 2026-12-09; T046 |
| Legacy CPU reservation in cores | Resolved to MHz at each create and resize | Converted once at upgrade with the minimum host MHz; differs if the cluster minimum later changes (accepted, low impact) | Decided 2026-12-09; T022, T106e |

Every row ships only after sign-off, and is documented for users as a change from v1alpha5 (T051a).

## Release scope

One spec, one release (decided 2026-12-08). Everything in this spec ships in this release, including class status resolved limits (display only; final shape after T029), VM-against-class validation with the day-2 rule (T200, T403, T404, T407, T407a) and Milestone 2 (US13, T600–T603, T606–T607, T608 and later). Items that are genuinely future are listed once, in model.md, "Not in this version".

---

## Edge cases

- A client that drops `[]` turns "no zones" into "all zones"; for availability this fails open. Mitigated by pointer types, a three-state round-trip test and an E2E test.
- A class edit between admission and placement can leave a VM in a zone where it no longer fits; it reports `VirtualMachineClassCompatible=False` like any VM that no longer fits.
- An elevated field arriving in `configSpec` from an older writer is moved to the typed field and removed from `configSpec`, unless its value fails the typed field's validation, in which case it stays raw until a write sets the typed field; from a v1alpha6 writer, it is rejected unless it is such an unelevated value (model.md, "Typed or raw, never both").
- The platform checks a VM against its reserved profile only when it is placed and powered on, and rejects a mismatch with no fallback. The VM webhook enforces the profile's shape so the same failure surfaces at admission instead. [NEEDS CLARIFICATION: what happens to a powered-on VM's slot after a resize; tracked in the provider's spec.]
- A VM moved to an unreserved class must lose its extraConfig profile ID; vm-operator writes or removes it from `spec.reservedProfileName`.
- A VM whose class changed in the 9.1 release while powered on still has its resize pending at upgrade; the schema upgrade fills the resize fields from the class, not from vSphere (US17.4).
- A converted v1alpha5 VM whose device came from its old class's `configSpec` has the device in its spec after the backfill; a class change to a class that doesn't allow it is rejected, naming the device (US4.2).
- A VM that sets the same-class resize annotation through a v1alpha5 client gets the 9.1 behavior: it follows every later edit of its class for as long as it has the annotation (US3.5).
- A class whose `unlistedFieldPolicy` changes from `Allow` to `Deny` leaves VMs that set unlisted fields non-compliant; they keep running (US6.1).

---

## Open questions

- An association zone outside the namespace or the class is reported per zone in `status.zones[]` (`ZoneNotInNamespace`, `ZoneNotInClass`), not rejected, because a zone can leave the namespace or the class after the association is written (T010). [NEEDS CLARIFICATION: implementation: whether the provider's namespace API also rejects such a zone up front.]
- [NEEDS CLARIFICATION: Confirmation from its owners that the zone's unreserved-DirectPath setting applies to VMs of non-reserved classes with devices and to privileged VMs without a class.] Working assumption: it does.
- [NEEDS CLARIFICATION: Reserved capacity: RP3 profiles not tied to a class and how VCFA discovers them; RP8 read access to reservations for a later per-zone status.] Findings in WIKI page 3118085468.
- Provider-side open items (platform behavior on a changed profile or a resize, profile naming across Supervisors, external readers of `reservedSlots`, the class API generator, namespace-copy sign-off, default classes, the vpxd config field drift check) are tracked in the provider's spec; vm-operator tasks that depend on them say so.
- [NEEDS CLARIFICATION: the environment-browser capability names for the vmx-23 fields in 9.2 (model.md, "vmx-23 fields"; T119).]
- [NEEDS CLARIFICATION: the `VirtualMachineClassConfigurationSynced` reason for an edit within bounds (T039).]
- [NEEDS CLARIFICATION: how to bound `unlistedFieldPolicy: Allow` classes at typical and high zone sizes, where all-`Allow` totals break the 500 MiB budget (T029, research.md Finding 18).]

---

## Review & acceptance checklist

- [ ] Every user story has Given/When/Then scenarios that can be tested independently.
- [ ] Upgrade with no manual step, and no behavior change for v1alpha5 clients, is specified (US1.5, US9.4, US10.1, US10.11, US11, US17).
- [ ] Defaults, edits within bounds and the unlisted-field rule are specified (US2, US3).
- [ ] The class change and the same-class resize are specified, matching the 9.1 release, including the keep-if-no-default rule (US3.5, US4).
- [ ] Compliance without enforcement is specified (US6).
- [ ] The zone rule for VMs without a zone is specified (US5).
- [ ] Hardware compatibility is asynchronous and never rejects a class (US7).
- [ ] Visibility limits are specified (US7.4, US7.5).
- [ ] List policies (counts, first match, defaults only for an omitted list), hardware version and shares are specified (US14–US16).
- [ ] Every open question is mirrored as a blocked task in `tasks.md`.
- [ ] Defaults parity, divergences from 9.1 and the typed-or-raw rule are specified and tested (Goals, T049).
