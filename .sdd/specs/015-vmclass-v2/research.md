# Research: Flex VM Classes (`VirtualMachineClass` v2)

- **Spec**: [`spec.md`](spec.md)

The design and its evidence live in the wiki. This file points at each page and keeps the findings that shaped decisions in [`spec.md`](spec.md) and [`plan.md`](plan.md).

---

## Design pages

| Page | What it holds |
|---|---|
| WIKI page 3119061398 — "One Pager: VM Service: Flex VM Classes" | Problem, goals, the class and VM behavior, vCenter and upgrade summary, dependencies |
| WIKI page 3118085463 — "Design: VM Service: Flex VM Classes" | The authoritative Kubernetes-side design: schema rules, defaults and bounds, zones, compatibility, migration, Milestone 2 hierarchy, key decisions (§9) |
| WIKI page 3118085467 — "…: Full Schema" | Every typed field, its `configSpec` source and capability data; what stays in `configSpec` |
| WIKI page 3118091426 — "…: vAPI" | The class APIs, the namespace association, how the class API is generated from the CRD, the CRD writers, open items (provider-side) |
| WIKI page 3118085468 — "…: Reserved Capacity" | How reserved profiles and slots work, and the proposal for flex classes |
| WIKI page 3119061412 — "…: Supervisor 1.0 vs 1.5/2.0" | Why v2 is built on the Supervisor 1.5 model |
| WIKI page 3118573642 — "…: Supervisor 1.0 Fallback" | The vcdb-based design, used only if the 1.5 model is rolled back |
| WIKI page 3118085471 — "…: Supervisor Effort" | Work outside vm-operator, tracked in the provider's spec |
| WIKI page 3118573641 — "Research: VM Service: Flex VM Classes" | Evidence, alternatives considered (including a separate policy kind), design history |

---

## Finding 1: one kind instead of a class plus a policy

`VirtualMachineConfigPolicy`'s enforcement controller and webhook never reached main; only the `Zone` fan-out that creates the object exists. Zone-specific hardware has to be handled on the class anyway, and a fixed class is a ranged class with `min == max`. Folding the bounds into `VirtualMachineClass` removes almost no shipped behavior and gives users one object. (The class first also governed classless VMs; that was removed on 2026-11-25, Finding 13.) Alternatives are compared on WIKI page 3118573641 §4 and Appendix A.

## Finding 2: v1alpha6 can be reshaped in place

The 9.1 release ends at v1alpha5; v1alpha6 exists only on main. The class type is changed in place and v1alpha5 and older convert to it. The repository already has a round-trip annotation mechanism; it only needs wiring into the class conversion functions, which must land before any lossy field.

## Finding 3: the environment-browser data is cluster-scoped

There is one `ConfigTarget` per cluster. The cluster-level config target reports CPU, core and NUMA counts as cluster totals, and per-host limits and the maximum hardware version as "at least one host"; device lists are aggregated. The config options answer for one host (the lowest product version). This is why compatibility is reported per zone, asynchronously, and why a class is never rejected for hardware. The three CRDs reveal hardware a namespace user may not have access to, so they are restricted to admins and vm-operator, which also replaces the demand gate spec 001 planned (vmop-3983).

## Finding 4: reserved capacity

Behavior that shaped the design; the platform and provider details, with their evidence, are on WIKI page 3118085468:

- **Profile.** A reserved profile holds one VM shape: vCPU count, CPU reservation and limit, memory reservation and limit, and passthrough device profiles, plus an overhead the platform computes. It can't be edited, only replaced, and can't be removed while slots exist. Reservation must equal the limit for CPU and memory. Memory size isn't part of the shape.
- **How profiles are created.** The provider creates a profile for a class when an admin assigns zone capacity to it, from the class's configuration; today the profile's name is the class name. For a flex class it uses the class's resolved defaults, so a fixed class gets the same profile as today.
- **Slots.** Zone capacity reserves slots on the zone; namespace reservations move some of them to the namespace. The platform places each slot on a host.
- **Matching.** When a VM that names a profile is placed or powered on, the platform matches it against the profile's shape (overhead excluded); a mismatch fails with no fallback to an unreserved placement. Power-off releases the slot; power-on without a free slot fails. There is no check on reconfigure.
- **Why profile name equals class name today.** Clients outside vm-operator read profile names as class names; later designs can relax this.
- **What vm-operator has today.** `VirtualMachineClass.spec.reservedProfileID` and `reservedSlots`, written by the provider only for a class with zone capacity. `reservedSlots` is the namespace's desired count summed across zones and is read by nothing in vm-operator. vm-operator copies the profile ID into the VM's extraConfig (`resourcepool.vmResourceProfileId`) from the class, so a VM moved to an unreserved class keeps a stale key. `VirtualMachineReservedProfile` is defined in v1alpha6 but has no writer.

Decision for Milestone 1 (spec US10): the class carries `reservedProfileName {default, allowed, required}`, the VM carries `spec.reservedProfileName`, mutation fills it like any default, and the VM webhook checks the VM against the profile's shape. `VirtualMachineReservedProfile` leaves vm-operator's API; the provider publishes it and vm-operator only reads it (spec, "Provider contract"). Platform and provider questions still open are tracked in the provider's spec (WIKI page 3118085468 §5).

## Finding 5: passthrough devices need full memory reservation

A VM with a vGPU or DirectPath I/O device must reserve all its memory to power on. Today this is checked only by the older class API, only on its `devices` field and not in `configSpec`, and not on every update. A ranged class has no single size and a VM can now set its own devices, so the check moves to VM admission (spec US8); fixed classes written through the older class API keep the class check.

## Finding 6: the class API definition comes from the CRD

The provider generates its v2 class API definition from the v1alpha6 class's OpenAPI schema plus mapping markers on vm-operator's Go types. vm-operator owns the markers and a check that every field is mapped or explicitly excluded (vmop-4326); the generator, its drift check (vmop-4392) and the vpxd config field drift check (vmop-4393) are the provider's (WIKI page 3118091426 §7).

## Finding 7: list policies

- **One string matcher, no regex.** A glob with no wildcard is an exact match (Go `path.Match`). The earlier `{fixed, glob, regex}` matcher had no requirement for regex, and a regex can't be rendered as a form or checked for overlaps.
- **First match, not every match.** With every matching entry applied, two overlapping entries with different defaults made the class invalid, and an item's policy depended on all entries at once. With `denied` first and then the first matching `allowed` entry, each item has one applying entry and nothing is merged. The cost: an earlier, more specific entry must repeat any policy it shares with a later catch-all; the class webhook warns when an entry is shadowed.
- **Counts.** `count` is a `CountRange {min, max}` without `default`, because the number rule (T002) would otherwise require a default count that is really the length of `default`. Each item counts 1. There is no total across device types: no use case asks for one. The NIC total stays (telco "Number of vNICs").
- **Defaults.** A list's `default` fills only an omitted list, as the Full Schema page already says; an explicit list is validated as supplied.
- **Scalar lists, no sets (2026-12-03).** `SetPolicy` was removed: a list of scalar values (`pnumaNodeAffinity`) is a keyless `ListPolicy` with `count`, `default` and `allowed`/`denied` values. The loss of "approved combinations" is accepted (Finding 15).
- **Where field policies sit.** On `allowed` entries when items have a key field the class matches on (a vGPU's UVM support depends on its profile); on a type key when they don't (NICs; superseded 2026-12-08: NIC field policies and type keys are not built in this release; not in this version; see model.md, Not in this version). Per-network NIC field policies (different VMXNET3 settings per network) were considered and dropped because no requirement asks for them. Network names in a class (`network.name`, `default` items) only work where the namespaces the class is copied into use the same network names (superseded 2026-12-07: default items carry no network).

## Finding 8: one VM list per device type

The VM had no device spec field. The `{profileName, count}` items came from this spec. The VM PCI device design (WIKI page 2477879529, vmop-3791) needs one entry per device with a stable `name`: a fixed PCI slot (`unitNumber`), device-group membership, per-device UVM and advanced properties, and status per device. It does not need one union list:

- Every per-device field fits on a per-type item.
- Group members point at the group (`deviceGroup` → `pciDeviceGroups[].name`), so groups already span lists.
- Unit-number uniqueness and the 128-device cap must be checked across lists anyway, because SR-IOV NICs in `network.interfaces` share the same slot space.
- The mutation webhook assigns `unitNumber`, so the order between device types decides nothing, and per-type defaults lose nothing.

Per-type lists remove the type-key level from the class, show a type's fields in its own struct instead of a CEL rule pairing `type` with a sub-struct, and follow the per-type controller lists. Rule for splitting VM lists: one list per identity and numbering space. Controllers are per type because each has its own bus numbers; NICs stay one list because the VM already has one. Names are required: a mutating webhook can't infer them, because `kubectl apply` and server-side apply merge keyed lists before webhooks run. Dynamic DirectPath I/O `vendorID` and `deviceID` are both required on the class item and the VM item, because vpxd's `VirtualPCIPassthroughAllowedDevice` requires both (T108d). Merged on main (vmop-3791; decided 2026-12-09, T020).

## Finding 9: NICs

- **Shape (phase 1, 2026-12-03).** The class has `network.interfaces.count` and `network.interfaces.default` only. The VM's typed telco NIC fields (`type`, `vnumaNodeID`, `vmxnet3.*`, `advancedProperties`) are not bounded by the class in phase 1 (2026-12-09: class default items may still carry their values, as defaults rather than bounds); the `type` policy, type keys and per-field NIC policies are not built in this release (not in this version; see model.md, Not in this version) (Finding 17).
- **Why one `default`.** With `MutableNetworks` on, spec NICs pair with devices by identity (`pkg/providers/vsphere/network/devices.go`), per-NIC `ethernetN.*` keys use the matched device's own index (`pkg/vmconfig/networkextraconfig/nic_matcher.go`), and guest customization maps NICs by MAC (`pkg/providers/vsphere/network/gosc.go`). Only the NIC's virtual PCI slot still follows creation order, which matters to guests that name NICs by PCI order and to DPDK workloads bound to a PCI address. `pciSlotNumber` (vmop-3576) removes that. Even then one list is better: it is the VM's own shape, matches the vCenter and VCFA adapter tables, needs no cross-list name or interleaving rule, and can't change shape after it ships.
- **SR-IOV, plan only.** Not built in this release, with the other typed NIC policies (not in this version; see model.md, Not in this version); a class can only bound NIC count and supply a default list.

## Finding 10: hardware version and shares

- **Hardware version as a number.** The VM's `minHardwareVersion`, `status.hardwareVersion` and the image's hardware version are `int32`; public docs say `vmx-N`, which a form renders. `ConfigTarget` reports strings, parsed with `vimtypes.ParseHardwareVersion`. Raising `minHardwareVersion` upgrades a VM at power-off today (`ReconcileMinHardwareVersion`, `pkg/providers/vsphere/session/session_vm_update.go`), which is the way back into compliance below `min`.
- **Shares.** The provider writes `Normal` shares whenever a class sets requests or limits (`pkg/providers/vsphere/virtualmachine/configspec.go`). The valid custom range comes from `ResourcePool.QueryResourceConfigOption`, which isn't in the environment-browser objects, so Milestone 1 checks only `value > 0` (vmop-4479).

## Finding 11: telco requirement coverage

Against the telco gap analysis and the v1alpha6 telco field reference:

| Requirement | Covered by |
|---|---|
| Hardware version | `hardware.version` |
| Number of vNICs | `network.interfaces.count` |
| NIC to network | Not on the class (decided 2026-12-07): default items carry no network, so a VM gets the namespace's default network unless it names one |
| pnicFeatures, ctxPerDev, RSS offload, UDP RSS, coalescing, UPTv2 | Not built in this release (not in this version; see model.md, Not in this version): typed NIC policies |
| NIC vNUMA affinity | Not built in this release (not in this version; see model.md, Not in this version) |
| VMXNET3 and SR-IOV NIC types | Not built in this release (not in this version; see model.md, Not in this version): a `network.interfaces.type` policy |
| vGPU count and UVM | `hardware.vGPUs` counts and `enableUVM` |
| Latency sensitivity `HighWithHyperthreading` | The VM enum already has it |
| Shares | `resources.shares` (vmop-4479) |
| `pciSlotNumber` | A VM field (vmop-3576); not bounded |
| C-states | Out of scope in the field reference; set through `advanced.extraConfig` |
| Percentage reservations and limits | Not covered: decided against (T000); CPU is in MHz |
| Number and size of disks | Not covered: open with product management |
| ISO | Not a class setting: the VM's `cdrom` |

## Finding 12: upgrade paths

- **What shipped.** The 9.1 release ends at v1alpha5. Its VM has none of the telco fields and no extraConfig field; every telco setting comes from the class: `configSpec.extraConfig`, `configSpec.deviceChange`, typed `configSpec` fields, or `hardware.devices`. v1alpha6, the VM typed fields, the VM backfill and the capability exist only on main.
- **VM fields: the telco pattern.** `ReconcileSchemaUpgrade` (`pkg/providers/vsphere/upgrade/virtualmachine/vm_schema_upgrade.go`) runs a backfill once per VM per feature-version bit (`FeatureVersionTelcoVMServiceAPI` for the `supports_vm_service_classless_vm` capability), from the live vSphere config, filling only unset fields. It ends the reconcile (`ErrUpgradeObject`) so the backfill is saved before any config change, and the VM webhook blocks user edits until the VM is upgraded. New VMs go through it too. Every new VM field needs one: the reconcilers treat an unset field as the vSphere default and enforce it (`desiredCPUAllocation` gives reservation 0 and limit -1; unset first-class typed extraConfig keys are cleared when nil or zero, and bag keys the reconciler previously managed are cleared when they leave the spec, while out-of-band keys survive as in 9.1), so a field without a backfill resets existing VMs.
- **Class fields: conversion only.** The class has no schema-upgrade reconciler. v1alpha6 is the storage version, and stored v1alpha5 objects convert on read. Conversion never calls vSphere and can't fail. A legacy cores-based CPU converts with the minimum host frequency the manager has cached and published to the conversion helpers (decided 2026-12-11); T106e moves that source to the `ConfigTarget`. Decisions: T023 to T027 keep v1alpha5 behavior for allocation, per-NIC settings and shares, render defaults back for older readers, and treat every field the class sets as class-supplied; `configSpec` allocations move to the typed fields (T023); T022 (converting a legacy class's cores to MHz) stays open. The `api` module has no govmomi dependency, so it reads `configSpec` with local JSON types.
- **Gaps found.** The backfill writes the live CPU reservation and limit in MHz (`backfill/compute.go`), as does the resize sync (`pkg/util/vmopv1/resize_class_sync.go`); both stay in MHz (T000, T108b is obsolete). Superseded 2026-12-08: they write `"<n>MHz"` `CPUFrequency` strings (T103m). Shares (T120) and device lists (T108a) have no backfill yet. The NIC backfill matches NICs to devices by position, so a NIC added outside vm-operator can shift settings onto the wrong interface. The conversion table has no row for `hardware.devices`.

- **Upgrade parity note (2026-12-07).** Treating an unset VM field as the vSphere default is main's compute reconciliation (#1644, #1622) and this spec does not change it. What this spec fixes is what a class change or an annotated class edit writes: only the 9.1 resize set (spec.md, "What an update writes"). A live `low` or `medium` latency level is reset to `Normal` because the backfill can't represent those levels; the fix is outside this spec (T110b).

## Finding 13: VMs name a class; no classless VMs for DevOps users (2026-11-25)

The first design let a class govern a zone (`spec.governs`): its constraints were the ceiling for every VM in the zone, and a zone with a governing class accepted classless VMs, which took the governing class's defaults. A later proposal dropped `governs` and admitted a classless VM when it fit at least one class available in its namespace and zone. Both were dropped:

- **Which class, and which defaults.** A classless VM needs a class to take defaults from and to be checked against. With several classes, choosing one is either a rule users must learn (newest, narrowest, first match) or a merge of classes, which the design rejects. (Finding 19 merges classes for display only.) A VM that names its class has neither problem.
- **Upgrade.** Converted fixed classes would have become ceilings for classless VMs, so every field they don't mention would have had to be closed or open for VMs they never sized.
- **What admins asked for is covered by ranges.** "Let users size their own VMs within a range" is a ranged class the VM names; "a starter GPU configuration" is a class's defaults; "enforce a setting in a namespace" is that setting fixed in every class assigned to the namespace.
- **Cost.** Governance needed a zone mirror, one-governing-class-per-zone checks that concurrent writes can't guarantee (old T028), class-vs-class bounds, an `existingVMs` mode with a power-on block, and a zone rule for VMs without a zone.

What remains: privileged accounts can create VMs without a class, as the 9.1 release allows for import, restore and failover (`VMImportNewNet` in `webhooks/virtualmachine/validation/virtualmachine_validator.go`). They aren't checked against a class.

**Unlisted fields.** Under `governs`, a field a class didn't mention was open ("A wholly absent struct leaves the value to vpxd"). With VMs able to set devices and other hardware in v1alpha6, that would let a VM of a converted t-shirt class add a vGPU, which the 9.1 release never allowed. So an unlisted field is closed by default (`unlistedFieldPolicy: Deny`), and conversion opens only what v1alpha5 VMs could already set. `Allow` exists for the class an admin creates when they don't want to customize anything: it opens every unlisted field within the hardware. Kubernetes precedents: an enum `...Policy` field instead of a boolean (API conventions; `imagePullPolicy`, `unhealthyPodEvictionPolicy`); `{}` meaning "any" as in an empty `NetworkPolicy` rule or label selector; and CRD validation ratcheting for VMs that no longer fit (T036).

## Finding 14: what a class change does in the 9.1 release

Read from the `release/vc-9.1.0` branch, which matches main for this code. The 9.1 release has `WCP_VMService_Resize_CPU_Memory` enabled and full resize (`WCP_VMService_Resize`) disabled.

- **When.** `spec.className` can change in any power state; the mutation webhook only sets the last-resized annotations (`SetLastResizeAnnotations`, `webhooks/virtualmachine/mutation/virtualmachine_mutator.go`). The reconciler resizes only while the VM is powered off (`resizeVMWhenPoweredStateOff`, `pkg/providers/vsphere/session/session_vm_update.go`), including just before a requested power-on; while it is powered on, the resize waits and `VirtualMachineClassConfigurationSynced` is `False` with `ClassNameChanged`.
- **What.** CPU count, memory, and CPU and memory reservation, limit and shares (`CreateResizeCPUMemoryConfigSpec`, `pkg/util/resize/configspec.go`). Devices, NICs, extraConfig, firmware and hardware version aren't touched.
- **Unset in the new class means reset (requests, limits and shares).** The new class's config spec comes from `virtualmachine.CreateConfigSpec` (`pkg/providers/vsphere/vmprovider_vm.go`); when the class's `policies.resources` doesn't set a resource, `initResourceAllocation` (`pkg/providers/vsphere/virtualmachine/configspec.go`) fills reservation 0, limit -1 and `Normal` shares, and the resize compares the live allocation with that and resets it. Test: "Resize back to initial class removes reservations" (`pkg/providers/vsphere/vmprovider_vm_resize_test.go`), run under both resize flags. v1alpha6 keeps this for requests, limits and shares. It doesn't apply to CPU count and memory, which every 9.1 class set: a v1alpha6 class can leave them unset (`{}`), and then the VM keeps its value (Finding 15). The reset is per resource and applies only when the new class sets neither a request nor a limit for it: a limit-only class leaves the VM's reservation unchanged, because the nil member is skipped (`pkg/util/resize/configspec.go`). That is 9.1 behavior, not a bug, and the stated intent of the resize commit was "unspecified resets" (the defaults parity report). A reservation above the limit is invalid (decided): a kept reservation that exceeds the new class's limit makes the VM invalid (US1.7), so the class change is rejected at admission, naming the fields. The 9.1 class webhook already calls it invalid (`isRequestLimitValid`) and govmomi documents "If the limit is configured, it must be greater than or equal to the reservation" on `ResourceAllocationInfo`.
- **Class edits.** A VM follows an edit of its class only with the `vmoperator.vmware.com/same-vm-class-resize` annotation (`ResizeNeeded`, `pkg/util/vmopv1/resize.go`), and then follows every later edit.


v1alpha6 keeps what and the reset for requests, limits and shares, and the reconciler writes the values into the VM spec when it applies the resize, as main does (T032, T043). The same-class annotation keeps the 9.1 behavior (T033): a VM with it follows every class edit, and the reconciler keeps reading the class to decide the resize (T401). The reconciler writes an annotated VM's spec on each class edit (T043).


## Finding 15: design-review decisions (2026-12-03)

- **Network, phase 1.** The class holds only `count` and one ordered `default` list; typed NIC policies are deferred. A class default has the same effect as `eth0` today (create only, replaced by any VM list, suppressed by `network.disabled` and the no-default-nic annotation), and `count` is checked on the resulting list. Superseded 2026-12-07 (Finding 16): default items carry no network.
- **No sets.** `SetPolicy` was removed. `pnumaNodeAffinity` is a keyless list of scalar values. The cost, accepted: a list policy can't say "exactly {0,1} or exactly {2,3}".
- **Class change.** CPU and memory are written from the new class's default and kept when it has none, because a VM must have both; requests, limits and shares follow 9.1. Everything else is untouched and the whole spec is validated against the new class.
- **Same-class edits.** The 9.1 behavior is kept (`ResizeNeeded`): an annotated VM follows every later edit. Superseded 2026-12-07 (Finding 16): the reconciler writes the spec.
- **CPU is MHz.** Facts behind T000 and T022: vm-operator caches one minimum host frequency across all zones' clusters (`pkg/providers/vsphere/vmprovider.go`, `getOrComputeCPUMinFrequency`; computed from host `summary.hardware.cpuMhz` in `pkg/providers/vsphere/vcenter/cluster.go`); `QueryConfigTarget` does not expose CPU frequency; the vAPI's deprecated `cpu_reservation` is a percentage that wcpsvc turns into millicores, and newer vAPI classes put MHz in `configSpec`. Converting a v1alpha5 class's cores to MHz is decided; the mechanism, decided 2026-12-16, is to record the cores in an annotation in the pure conversion and resolve MHz in the class mutating webhook (vmop-4575). T115a publishes a per-zone minimum in the `ConfigTarget` status.
- **Typed or raw, never both.** A class's `configSpec` holds no field with a typed counterpart after conversion and on every v1alpha6 write; the exceptions are the per-position NIC cards (T024) and `exposeVnumaOnCpuHotadd`. Down-conversion render-back is a read view.
- **Admission reads the class.** Today the VM webhooks never read the class; it is read lazily at reconcile. With the capability on, a missing or uncached class is still admitted (backward compatible) and the reconcile fails the VM with the class condition; the class checks apply when the class is found (spec.md, "Behavior changes"). ExceedsLimits 2026-12-08: only on create; on update a missing class limits the VM to the allow list.
- **Devices.** Converted classes get a fixed list: `default` is the class's devices, `count` is exactly their number and `allowed` matches exactly them, because no v1alpha5 VM had a device list and the class was the only source of devices, so a VM of a converted class cannot change them once the VM device lists ship (decided 2026-12-10, T048).
- **Deferred.** Typed NIC policies, class status resolved limits, VM-against-class validation stories still to be built, and Milestone 2 go to a follow-up spec. Superseded 2026-12-08 (Finding 17): all but the typed NIC policies are in this release.

## Finding 16: design-review decisions (2026-12-07)

- **Class default NICs.** Items use `VirtualMachineNetworkInterfaceTemplate`, a type the VM NIC type embeds inline, so the VM's JSON doesn't change. REST clients build forms from the CRD schema, so the class must not show fields a class can't set. A field belongs on the class only if it is generic: not unique to one VM and not specific to one namespace or subnet. Phase 1 holds only `type`. Corrected 2026-12-09: the template holds only (`type` and the seven telco `vmxnet3` fields (`uptv2Enabled`, `ctxPerDev`, `rssOffloadEnabled`, `udpRssEnabled`, `pnicFeatures`, `coalescingScheme`, `coalescingParams`)); "no `vmxnet3` on the class" meant no policies bounding a VM's values. Not on the class: `name` (generated `eth0`, `eth1`, ...), `network` (a name exists in one namespace; without a name, a `kind` either repeats what the webhook fills in from the namespace's provider (`setDefaultNetworkInterfaceNetwork`, `webhooks/virtualmachine/mutation/virtualmachine_mutator.go`) or is rejected in a namespace with another provider; the only real choice, VPC `Subnet` versus `SubnetSet`, needs a name), and `vmxnet3` tuning, not built in this release (not in this version; see model.md, Not in this version).
- **Who writes the resize fields.** A class edit is not a VM admission request, so a webhook can't propagate it to an annotated VM; the VM reconciler writes the resize fields into the spec when it applies the resize, as main's `SyncClassSizeAndAllocationToSpec` (#1644) does. Its stated requirement: "class-based resize continues to be authoritative: when a resize is triggered the class overrides all affected spec fields". The class change wins over a value the same update sets.
- **Memory lock.** 9.1 never writes the lock on a class change (`CreateResizeCPUMemoryConfigSpec`, `release/vc-9.1.0`; the lock compare from vmop-1959 is only in the full resize behind the disabled `WCP_VMService_Resize`). Requests are reset when the new class doesn't set them (`initResourceAllocation`), so the lock follows the same rule: written from the new class, reset to `false` when unset. Main copies it only when the class sets it. The VM field is new in v1alpha6; the behavior on a class change is a divergence (approved).
- **CPU lock path.** `cpuAdvanced.reservationLockedToMax`, mirroring the memory lock (vmop-4428).

## Finding 17: one spec, one release (2026-12-08)

- **Milestone 2 rules.** Carried over from Design §8 without `governs`, the same-namespace rule and `existingVMs` (model.md, "Class hierarchy (Milestone 2)"). Two changes: a child is checked against its parent's *evaluated* policy, like a top class against the environment browser, and T042 is decided as option 2, so a VM is checked against its class's evaluated policy (the chain's narrowing, applying each ancestor's `unlistedFieldPolicy`) rather than only the nearest declaring class (§8.3's "sole authority" rule no longer holds).

- **Scope.** Class status resolved limits, VM-against-class validation with the day-2 rule (T200, T403, T404, T407, T407a) and Milestone 2 (US13, now P2; T600–T603, T606–T608; `parentClassRefs` gated by `supports_vm_service_classless_vm`; no separate capability, decided 2026-12-09) are in this release. Earlier "Deferred (follow-up spec)" wording in Findings 9, 11 and 15 is superseded. Genuinely future items (NIC `type` policy, `vmxnet3` policies, per-field NIC policies, `pnicFeatures`, SR-IOV) are listed in model.md, "Not in this version".
- **Other decisions.** A missing class is admitted on create (the reconcile fails with `VirtualMachineClassReady=False`) and limits an update to the allow list; field groups (T036) are dropped for the day-2 rule's whole-VM check; CPU requests and limits are `CPUFrequency` strings with a required MHz or GHz unit; a limit of 0 is open until tested on vCenter (T101h).
- **Class default NICs (2026-12-09).** Default items carry `type` and the seven telco `vmxnet3` fields (`uptv2Enabled`, `ctxPerDev`, `rssOffloadEnabled`, `udpRssEnabled`, `pnicFeatures`, `coalescingScheme`, `coalescingParams`); they are defaults, not bounds. Only the NIC policies and SR-IOV are not in this version.
- **Round 3 (2026-12-09).** Unlimited CPU is an unset field; nothing shipped with v1alpha6, so no migration; a limit of 0 was assumed supported as today (T101h stays a test; reversed 2026-12-11, when T101h showed vpxd 9.2 rejects a limit of 0); CPU down-conversion writes MHz into `configSpec.cpuAllocation` and leaves `policies.resources` CPU unset; Milestone 2 has no separate capability; extraConfig in the chain warns rather than rejects; the class label is `vmoperator.vmware.com/updated-at-schema-version`; device groups are not in this version.
- **Conditions (2026-12-09, corrected).** One error condition and one compatibility condition with the same keys on the VM and the class: `VirtualMachineClassReady` and `VirtualMachineClassCompatible` (which replaces `ClassCompliant`), `VirtualMachineClassReady` on the class `status.conditions` (revised 2026-12-16: true when the class is available in every zone and can be evaluated; the class-level `Compatible` was dropped then and added again on 2026-12-28, Finding 19) and both for each zone. Reasons are examples, not an enum. An earlier single-`Ready` model and `HardwareCompatible`, `DevicePolicyResolved`, `ParentCompliant` and `ZoneAvailable` are dropped.
- **Status is display only.** Admission and placement compute zone limits live from the class spec and the environment-browser objects; they never read class status. A cached status would lag the class and the hardware by several cache hops (the old Design §8.3 argument).

## Finding 18: class status size and write rate (2026-12-08)

`hack/class-status-size` builds a draft per-zone status and compares its size with the etcd request limit (1.5 MiB), the apiserver body limit (3 MiB), a proposed per-class budget (100 KiB) and a proposed total budget (500 MiB). Scale: 1,000 namespaces × 20 classes × 3 zones = 20,000 classes, 5% `Allow` classes, 5 listed entries per list. The draft used `{min, max, default}` ranges, `{allowed, default}` enums, `{count, allowed}` device lists with key fields only and per-zone conditions. The settled status is smaller: `{min, max}` ranges, plain value sets, `{count, devices}` lists and no `default`, so the figures slightly overstate it.

| Zone size | `Allow` class | `Deny` class | Total | All `Deny` | All `Allow` |
|---|---|---|---|---|---|
| low | 8.3 KiB | 7.8 KiB | 153 MiB | 153 MiB | 163 MiB |
| typical | 37.7 KiB | 9.5 KiB | 213 MiB | 185 MiB | 737 MiB |
| high | 201.8 KiB | 14.6 KiB | 467 MiB | 285 MiB | 3.85 GiB |

- **Per object.** The largest class (high-size `Allow`) is 13% of the etcd limit. No class is near a per-object limit.
- **Total.** Volume is the risk. All-`Allow` breaks the 500 MiB budget at typical and high size; at typical size the budget holds up to 57% `Allow` classes, at high size up to 6%.
- **Where the bytes are.** Device lists are 80 to 95% of an `Allow` class.
- **Write rate.** One environment-browser event rewrites all 20,000 classes unless unchanged writes are skipped.
- **Limits of the estimate.** Zone size presets, DirectPath, SR-IOV, range, enum and extraConfig counts are assumptions; only vGPU profile names come from a real dump. The budgets and the 5% `Allow` share are proposals.
- **Decision.** Keep resolved limits in the class status; device entries carry key fields only; skip unchanged writes. How to bound `Allow` classes stays open (spec.md).
- **Update (2026-12-15): re-estimate with the reused spec types.** The status now reuses the class spec types, with `default`, bounds and `allowed` (model.md, `VirtualMachineClass.status`). A short program built the `status` JSON with the real v1alpha6 types, at the same scale (20,000 classes, 3 zones each) and the same zone-size presets. A `Deny` class lists 5 devices of each type; an `Allow` class lists every zone device in `allowed`, as matchers (`profileName`, or `vendorID` and `deviceID`). Each zone has 2 conditions. The status has no SR-IOV list and no `extraConfig` entries, so it is smaller than the draft above even with `default` on every field.

| Zone size | `Deny` class | `Allow` class | Total, 5% `Allow` | All `Deny` | All `Allow` |
|---|---|---|---|---|---|
| low (5 vGPU, 10 DirectPath) | 7.0 KiB | 7.5 KiB | 137 MiB | 136 MiB | 146 MiB |
| typical (30 vGPU, 100 DirectPath) | 7.0 KiB | 18.9 KiB | 148 MiB | 136 MiB | 369 MiB |
| high (100 vGPU, 500 DirectPath) | 7.0 KiB | 65.7 KiB | 193 MiB | 136 MiB | 1,284 MiB |

- **Result.** The expected mix fits the 500 MiB budget at every zone size, and the largest class (66 KiB) fits the 100 KiB per-class budget. Only all-`Allow` at high zone size breaks the total budget. A cap on the number of classes in `vmware-system-vmop` does not bound the total, because each namespace copy carries its own status; the volume depends on the `Allow` share and the zone size. `zones` had `maxItems: 4` because of the CEL cost of the reused types. Superseded 2026-12-28: the resolved limits are in a separate object (Finding 19).

## Finding 19: resolved limits in `VirtualMachineClassInventory` (2026-12-28)

- **Problem.** Finding 18 kept the resolved limits in the status of every class. Each namespace copy was evaluated again and carried the same data, and a namespace user had to read every class to see what a VM can get.
- **Decision.** Compare only the system classes with the hardware, and store the result in a separate object: one `VirtualMachineClassInventory` for each system class, and one merged inventory for each namespace. The class keeps its conditions, and `Compatible` is reported on the class again, so a user sees a class that does not fit without reading another object.
- **Size.** A namespace holds one merged inventory instead of one status for each class. In the scale of Finding 18 that is 1,000 namespace inventories and one system inventory for each class, instead of 20,000 class statuses. The new sizes are not measured.
- **Why a merge does not contradict Finding 13.** Finding 13 rejected a merge that chooses a VM's defaults or limits: the result can permit a VM that no class permits. This merge does not decide anything. Admission, defaulting and placement use the class that the VM names, and never read the inventory. The cost is that a form must check a value against the chosen class, not only against the merge.
- **CEL budget.** With the status in its own CRD and six fewer rules, the API server accepted `maxItems: 6` on `zones` and rejected 7. The fields that only have a default, added later the same day, went over the budget by 1.4% at 6 zones. A limit of 256 entries on the resolved `allowed` lists brought it back: the API server now accepts 7 and rejects 8 by 0.7% (Kubernetes 1.34.1). On 2026-12-28 the `allowed` list of an enum went from 64 to 256 items, so every `allowed` list in the inventory has the same limit. With 256 items, the CEL rule that rejected duplicates was over the budget by 4.2x, so `listType=set` replaced it. The limit on `zones` did not change. Superseded 2026-12-29: an inventory has one zone, so there is no limit on the number of zones (Finding 20).

## Finding 20: one inventory for each zone, with a spec (2026-12-29)

- **Problem.** The inventory of Finding 19 had every zone in one status. The CEL budget limited it to 6 zones, a change of one zone wrote all of them, and two controllers wrote the status of the same kind. What an inventory covered depended on its namespace and name, so this check was in several places.
- **Decision.** An inventory covers one zone, and its `spec` says what it covers and where the limits come from: `source`, `zone` and `classNames`. The class controller creates the inventories, and one inventory controller writes every status. Only the class controller looks at the namespace.
- **`source` is needed.** `classNames` can't tell the two kinds apart: a merge can be for one class, and a computed inventory can be for more than one.
- **Rejected: compute the merge from the hardware in each namespace.** It repeats the same work for each copy of a class. A stored result for each class and zone is needed in any case, for the class conditions.
- **Rejected: an empty `zone` for all zones.** It brings back a list of zones in the status.
- **Queries.** The controllers find a stored result by class and zone with a field index. Other clients can't use an index of the controllers, so each inventory has a label for its zone and one for each of its classes. The key is `<metadata.name of the class>.class.vmoperator.vmware.com/inventory`. In the system namespace that name is the id of the class, which is unique. It is before the slash because that part of a key can have 253 characters and the part after it only 63, and an id can have 200. Rejected (2026-12-31): the `spec.name` in the label, because it is a display name that two system classes can share, so a client had to compare the id as well. Rejected: one label with the class name as its value, because it can't describe an inventory with several classes. Rejected: the id after the slash, cut or hashed when it is too long, because every client would have to repeat the rule. Rejected: a selectable field, because it can't be a list.
- **Events.** A change of a `ConfigTarget` computes one inventory for each class in its zones. A stored result wakes the class, its copies and the merged inventories of the same zone, and only when its status changes. A merged inventory wakes nothing when its status changes.
- **Size.** In the scale of Finding 18, with 3 zones, that is 3,000 small merged inventories, and 3 for each system class. This is not measured.
