# Model: Flex VM Classes (`VirtualMachineClass` v2)

- **Spec**: [`spec.md`](spec.md)
- **Full field list**: WIKI page 3118085467 — "Design: VM Service: Flex VM Classes: Full Schema". This file records the API surface and the rules; the full schema page lists every typed field, its `configSpec` source and the capability data it is checked against.

All types are in `vmoperator.vmware.com/v1alpha6`, which has not shipped and is reshaped in place. v1alpha5 and older convert to it.

---

## Value shapes

Every field a class can bound has one shape. Each shape is a concrete, named Go struct (no generics, so `controller-gen` can build the schema). All sub-fields are optional pointers, so absent is distinct from zero. Each shape has a field set no other shape has, so a client can tell the shape from the CRD schema alone; a schema test checks that every field a class can bound matches exactly one shape.

| Shape | Fields | Rules |
|---|---|---|
| Number (`Range`) | `min`, `max`, `default` | `min` and `max` are inclusive. `default` is required when `min` or `max` is set (checked by the class webhook), and must be within them. An unset bound is open: limited by the hardware, or by a parent class in Milestone 2. A fixed value is `min == max == default`. `{}` allows any value and has no default. Exception (decided 2026-12-09, T021): shares `value` follows `level` (see `resources.shares`). A wholly absent struct follows `unlistedFieldPolicy` ("Unlisted fields"). Go types are concrete per value type: `IntRange` for integers, `ResourceQuantityRange` for resource quantities (`memory` and the memory requests and limits), and `CPUFrequencyRange` for `resources.requests.cpuFrequency` and `resources.limits.cpuFrequency`, whose values carry a MHz or GHz unit ("CPU frequency"). `{}` for `cpu` or `memory` admits any value up to the zone's hardware maximum (`ConfigTarget` per-host limits, not the cluster totals). |
| `CountRange` | `min`, `max` | How many items a list, or an entry of it, may hold. No `default`: the default count is the length of the list's `default`. Every field is optional; an unset `count`, `min` or `max` sets no class limit, and the platform's limits still apply. |
| `EnumPolicy` | `allowed`, `default`, `required` | Unset `allowed` = all values; `[]` = none. A non-empty `allowed` requires an explicit `default` (checked by the class webhook), so a class never supplies a value it doesn't name; one allowed value is not an implicit default. A set `default` must be in `allowed`. A VM that omits the field inherits `default`; `required: true` rejects an empty value after defaulting. An explicit `""` is not a value unless the field defines one; only `reservedProfileName` does (`""` = no profile), and its VM field is a pointer so `""` stays distinct from unset. Every other planned enum has an explicit value for "off" (`Normal`, `Disabled`) or always has a value (shares `level`). |
| `StringPolicy` | `allowed`, `denied`, `default`, `required` | A free-form string. `allowed` and `denied` are lists of string matchers (below); `denied` is checked first. A set `default` must pass both. `default` and `required` behave as in `EnumPolicy`. |
| `BoolPolicy` | `allowOverride`, `default` | `allowOverride: false` fixes the value and needs a `default`. Otherwise an unset `default` leaves the value to vpxd. |
| `ListPolicy` | `count`, `default`, `allowed`, `denied` | See "List policies", including the keyless variant for lists of scalar values. |
| ~~`SetPolicy`~~ | Removed (2026-12-03) | A collection that is one setting is a keyless `ListPolicy` of scalar values ("List policies"). The loss of "approved combinations" is accepted: a list policy can't say "exactly {0,1} or exactly {2,3}". |

**Type names (decided 2026-12-24).** Clients use these Go types, and types generated from them, so a type name is part of the published API, and changing the type of a field breaks clients.

- A field that supports everything in a shared shape uses the shared type (`BoolPolicy`, `EnumPolicy`, `IntRange` and so on). When the shape grows, every field that uses it grows too. Something that only one field needs is a new field next to it, not a new sub-field of the shared type.
- A field for which a class only supplies a default has a type of its own, named `<Setting>Policy` and not `<Setting>Default`, with only `default` in it (`FirmwarePolicy`, `BootRetryPolicy`, `BootDiskCapacityPolicy`). It can gain `allowed` or bounds later by adding fields to that type or embedding a shared one. The type of the field itself never changes.

`{}` is the same for every shape: the field is listed, any value the hardware allows is admitted, and the class supplies no default.

**String matcher.** One string, matched with Go `path.Match` semantics: a string without `*`, `?` or `[` is an exact match, and `\*` matches a literal `*`. No regex: no requirement needs it, alternation is two entries or a character class (`nvidia-a100-[48]0c`), and a regex can't be rendered as a form or checked for overlaps. The class webhook rejects a malformed pattern. None of the key fields a class matches on (vGPU `profileName`, extraConfig and `advancedProperties` keys) normally contain wildcard characters; conversion escapes a vGPU profile name in case one does.

### Unlisted fields

`spec.unlistedFieldPolicy` says what a VM of the class may do with a field the class doesn't list. It applies only to VM fields that have a class policy path (every class policy pairs with one VM field; US9.10); VM fields with no class path (volumes, bootstrap, network names and addresses, storage class and so on) are per-VM inputs and never checked against a class.

| Value | A field the class doesn't list |
|---|---|
| `Deny` (default, set by the mutating webhook; what conversion writes) | The VM must leave it unset; the value comes from the image or vSphere, as today. |
| `Allow` | The VM may set it, within what the zone's environment-browser objects report, and within the parent class's effective policy in Milestone 2. The class supplies no default. |

- A field the class lists always follows its own policy; the flag never changes it.
- An explicit `reservedProfileName: ""` selects no profile. When the class does not list the field, it counts as unset, so a `Deny` class accepts it like an omitted field; any profile name is rejected.
- A child class's `Allow` means its unlisted fields follow its parent's evaluated policy; a child can't open what its parent closes. A child's `Deny` closes them ("Class hierarchy (Milestone 2)").
- A VM must have CPU and memory, so a `Deny` class must list `cpu` and `memory` (`{}` lets the VM choose, up to the zone's hardware maximum); the class webhook rejects one that doesn't, so a `Deny` class never leaves the VM's size unbounded by omission. An `Allow` class that doesn't list them requires every VM of the class to set them.
- NICs are the one exception to `Deny`: the mutating webhook adds one default NIC (`eth0`) to a VM that has none, unless the namespace has no default network, `network.disabled` is true, or the VM has the v1alpha1 no-default-NIC annotation, so a `Deny` class that doesn't list `network.interfaces` permits at most one NIC, whether the webhook added it or the VM set it. `network.interfaces: {}` sets no class limit.
- A section (`advanced`, `cpuAdvanced`, `memoryAdvanced`, `resources`, `network`) is not a policy, and listing it does not list its fields. Each field is listed on its own, even as `{}`. Under `Deny`, a class with `advanced: {}` still rejects a VM that sets `advanced.vmxSwapEnabled`, unless the class lists that field.
- A field added in a later release is closed in every `Deny` class until an admin lists it, and open in every `Allow` class.

### List policies

A `ListPolicy` bounds a VM list of independent items.

- **`default`** has the VM list's own item shape (a `+listType=map` list with the VM list's keys), so it can be copied from a VM. It is filled in only when the VM omits the list; an explicit list is validated as supplied and never merged with the default. Where the VM list can't keep `[]` apart from unset (a non-pointer slice with `omitempty`), an empty list counts as omitted and the field's own opt-out applies; for NICs that is `network.disabled: true`. The default is filled in at create only, so `Check` applies the list's `count` and each entry's `count` to an empty list unless the VM is new or its old list was also empty, and, for NICs, unless the VM asks for no default NIC (`network.disabled: true` or the v1alpha1 `no-default-nic` annotation). A VM that had 2 vGPUs and now has none keeps none, so `count.min: 2` rejects it. A later change to the class's `default` doesn't reach existing VMs.
- **`allowed` and `denied`** hold entries. An entry's matcher is the item's key fields, each optional: an unset key field matches anything, a numeric key field matches exactly, and a string key field is a string matcher. An `allowed` entry also carries an optional `count` and the field policies for the items it matches; a `denied` entry is a matcher only. Entry lists are atomic.
- **Evaluation, per VM item.** `denied` is checked first: a match rejects the item. Then the **first** matching `allowed` entry applies to the item: its field policies apply, and the item counts toward its `count`. Entries are never merged. With `allowed` set, an item no entry matches is rejected (`allowed` only is closed); with `allowed` unset, the item is allowed and has no field policies (`denied` only is open); `allowed: []` allows no item. As in every shape, an unset sub-field adds no restriction and an empty list permits nothing, so `allowed` is a pointer to keep `[]` apart from unset through Go clients. A catch-all is an entry with every key field unset, or `"*"` for a string key.
- **`count`** at the list level bounds the number of items; on an entry, the number of items that entry matches. Every item counts as 1. Required items are expressed only through `count.min`.
- **Where checked.** CEL: `size(default)` within the list-level `count`, and unique keys in `default`. Class webhook (Go), because CEL can't evaluate globs: matcher syntax; every `default` item is not denied, is matched by an `allowed` entry, fits that entry's `count` and its field policies. The webhook also warns when an entry can never match an item because an earlier entry matches everything it matches.

Field policies sit where the matching happens: on `allowed` entries for lists whose items have a key field the class matches on (devices, extraConfig, `advancedProperties`); an extraConfig entry's `value` policy bounds the value of the keys it matches. An empty extraConfig value is a value that makes vCenter reset the key, so the `value` policy applies to it: it is rejected unless `allowed` is unset or lists `""`, and `denied` or `required: true` also reject it. A class that lets a VM reset a key lists `""` in the key's `value.allowed`. NIC field policies are not in this version ("Not in this version").

**Keyless variant (lists of scalar values).** A list whose items are scalar values with no key field (`advanced.pnumaNodeAffinity`, a list of `int32` node IDs) is a `ListPolicy` whose item is the value itself, one concrete Go type per value type (`Int32ListPolicy`). The list is a set (`+listType=set`, unique values). `count` bounds the number of values; `default` is a list of values and fills only an omitted list; `allowed` and `denied` are lists of values, matched exactly (a numeric value) or as a string matcher (a string value), with no per-entry `count` or field policies. `denied` is checked first, then each value must be in `allowed` when `allowed` is set. An unset `allowed` allows any valid value. Example: `{count: {min: 1, max: 2}, default: [0, 1], allowed: [0, 1, 2, 3]}`. A list policy can't express approved combinations (exactly `{0,1}` or exactly `{2,3}`); that loss is accepted.

A collection field's shape follows what its value is. Every collection is a `ListPolicy`: a keyed list for independent items (`advanced.extraConfig`, devices) and a keyless list for scalar values (`advanced.pnumaNodeAffinity`).

| Collection | Shape | Milestone |
|---|---|---|
| `advanced.extraConfig` | `ListPolicy`; key `key`; entry field policies: `value` (`StringPolicy`), so a class can restrict the value of an allowed key | 1 |
| `hardware.vGPUs` | `ListPolicy`; key `profileName`; entry field policies: `enableUVM` (`BoolPolicy`) | 1 |
| `hardware.dynamicDirectPathIODevices` | `ListPolicy`; key `vendorID` + `deviceID`. `customLabel` is passed through to the device backing; it is not a key and not bounded. | 1 |
| `hardware.pciDeviceGroups` | `ListPolicy`; key `vendorGroupName` (not in this version; see model.md, Not in this version) | — (vmop-4485) |
| `network.interfaces` | `count` and `default` only (see "Network interfaces"); typed per-field policies are not in this version (see "Not in this version") | 1 |
| `advanced.pnumaNodeAffinity` | Keyless `Int32ListPolicy` of node IDs, e.g. `{count: {min: 1, max: 2}, default: [0, 1], allowed: [0, 1, 2, 3]}`. Unset `allowed` = any valid node ID; `count.min: 0` (or an unset `count`) permits an explicit `[]` (no pinning). Each node ID is checked against `ConfigTarget.maxHostNumaNodes`. The earlier `SetPolicy` of approved sets is removed; approved combinations can't be expressed (accepted). | 1 |
| `hardware.cpuFeatureMask` | Preset of the top class only (no VM field, so nothing on the VM to bound); checked against config options `cpuFeatureMaskSupported`. No child shape: in Milestone 2 a child class can't set it, as with `configSpec` (decided 2026-12-08). Nice-to-have (P3). | 1 (P3) |

There is no total across device types: no use case needs one.

### Devices

One VM list per device type, each item one device with a required, unique `name`: `hardware.vGPUs[]` and `hardware.dynamicDirectPathIODevices[]`. Vendor device groups (`hardware.pciDeviceGroups[]`, keyed by `vendorGroupName`; vmop-4485) are not built in this release (not in this version; see model.md, Not in this version). An item has no `count`; two GPUs of one profile are two items. Per-device fields (the PCI slot `unitNumber`, `enableUVM`, `advancedProperties`; `deviceGroup` with device groups (not in this version; see model.md, Not in this version)) sit on each item. The class mirrors each list at the same path. The VM lists come from the VM PCI device design (WIKI page 2477879529, vmop-3791), which proposes one `pciDevices` union instead; this spec asks for one list per type (research.md, Finding 8). The per-type lists are merged on main (vmop-3791, decided 2026-12-09) with only `name` required; T108d makes the DirectPath I/O `vendorID` and `deviceID` required. The rest (status lists, `unitNumber` assignment from the slot space shared across the lists, the cross-list 128-device cap) is tracked in T108a. A per-type `default` loses nothing because the mutation webhook assigns `unitNumber`, so the order between types doesn't decide PCI slots.

### Network interfaces

This release bounds NICs with two fields. Everything else is not in this version (see "Not in this version"; research.md, Finding 9): the `type` policy, `vmxnet3` policies, all per-field NIC policies (`vnumaNodeID`, `network.name`, `advancedProperties`, the `vmxnet3.*` fields), `pnicFeatures` and SR-IOV.

`network.interfaces` mirrors the VM's one `network.interfaces[]` list:

| Field | Shape | Bounds |
|---|---|---|
| `count` | `CountRange` | how many NICs the VM's resulting list holds, including the `eth0` default NIC; the VM API caps it at 10 |
| `default` | one ordered list of VM-shaped NIC items (see below) | the VM's NICs when it omits `network.interfaces` |

Rules:

- **Omitted list.** A VM that omits `network.interfaces` gets the class `default` when it is set. Otherwise it gets today's default: one `eth0` on the namespace's default network.
- **Replaces entirely.** A VM-supplied list replaces the class default entirely; the two are never merged, and an explicit `[]` keeps the "omitted" behavior of the VM list (a non-pointer slice), so a VM opts out with `network.disabled: true`.
- **Create only.** The class default applies at create. A class change, a class edit and the same-class resize never add, remove or rewrite NICs.
- **Suppression.** `network.disabled: true` and the v1alpha1 no-default-nic annotation suppress the class default, as they do `eth0`.
- **`count`.** Checked on the VM's resulting list, including the `eth0` default.
- **Order.** `default` is one list, not one per type: it matches the VM's list and the vCenter and VCFA adapter tables and needs no rule to keep names unique across lists. Order matters only for the NIC's virtual PCI slot, which vSphere assigns in creation order, until the VM can pin it (`pciSlotNumber`, vmop-3576). Pairing spec NICs with devices, `ethernetN.*` keys and guest customization don't depend on order when `MutableNetworks` is on (research.md, Finding 9).

**Class default NIC items** use `VirtualMachineNetworkInterfaceTemplate`, a type shared with the VM (decided 2026-12-07). The VM's `VirtualMachineNetworkInterfaceSpec` embeds it inline (`json:",inline"`), so the VM's JSON and CRD schema don't change and a class item copies onto a VM NIC in one assignment. The class schema carries only the fields a class can set, because REST clients build their forms from the schema; a class field that validation always rejects is not acceptable.

- **Contents (decided 2026-12-09):** only `type` and the seven telco `vmxnet3` fields (`uptv2Enabled`, `ctxPerDev`, `rssOffloadEnabled`, `udpRssEnabled`, `pnicFeatures`, `coalescingScheme`, `coalescingParams`), with the VM's enums and validation (corrected 2026-12-09), plus `vnumaNodeID` (added 2026-12-10, P3). `vnumaNodeID` pins a default NIC to a vNUMA node, for a class that also sets `cpuAdvanced.topology.vnumaNodeCount`, such as a wide data-plane VM with one NIC per node; typical telco VMs fit on one physical NUMA node and don't need it, because NSX steers their traffic to the right physical NIC. It depends on other fields, so it follows the cross-field rules ("Cross-field rules"). A VM that sets its own `network.interfaces` replaces the default entirely; nothing is merged. The default values are not bounds: a VM may change them, and the class doesn't bound NIC fields in this version. Fields can be added to the shared type later; that is additive for both the VM and the class.
- **Not on the class:** `name` (the mutation webhook names the class NICs `eth0`, `eth1`, ... in order); `network`, neither name nor kind (a network name only exists in one namespace, and without a name a `kind` either repeats what the webhook fills in or breaks namespaces with another provider, so the VM mutation webhook fills the namespace's default network, `kind` and `apiVersion`, as it does for `eth0` today); the per-VM fields `macAddr`, `addresses`, `gateway4`, `gateway6`, `routes`, `nameservers`, `searchDomains` and `externalRef`; `unitNumber` (the PCI slot, specific to one VM); `mtu`, `dhcp4`, `dhcp6` and `ipamModes`, which depend on the namespace's network; and `guestDeviceName` and NIC `advancedProperties`, kept off to be safe because no requirement asks for them. A VM picks a specific network in its own `spec.network.interfaces`.
- **`vmxnet3` on the class** (corrected 2026-12-09): the class default items carry `vmxnet3` values. What is not in this version is a *policy* that bounds the `vmxnet3` values a VM sets (see "Not in this version").

**Legacy exception.** The v1alpha5 per-position ethernet cards in a class's `configSpec` (T024) stay in `configSpec` as the one named legacy NIC exception, as in the 9.1 release: they apply only to converted classes, at create, and are the only case where a class value fills a VM NIC field.

**Example.** A class with two default NICs:

```yaml
kind: VirtualMachineClass
spec:
  network:
    interfaces:
      count: {min: 1, max: 4}
      default:          # ordered; the VM's NICs when it omits the list
      - type: VMXNet3
        vmxnet3:
          ctxPerDev: PerQueue
          rssOffloadEnabled: true
      - type: VMXNet3
        vmxnet3:
          udpRssEnabled: true
```

A VM that omits `network.interfaces`:

```yaml
kind: VirtualMachine
spec:
  className: two-nic
  network: {}
```

The VM spec after admission, in a VDS namespace (the mutation webhook names the NICs in order and fills the namespace's default network; an empty `name` selects the default network, and a Named provider fills the name from its ConfigMap):

```yaml
spec:
  network:
    interfaces:
    - name: eth0
      type: VMXNet3
      vmxnet3:
        ctxPerDev: PerQueue
        rssOffloadEnabled: true
      network:
        kind: Network
        apiVersion: netoperator.vmware.com/v1alpha1
    - name: eth1
      type: VMXNet3
      vmxnet3:
        udpRssEnabled: true
      network:
        kind: Network
        apiVersion: netoperator.vmware.com/v1alpha1
```

In an NSX-T namespace the network is `kind: VirtualNetwork` (`vmware.com/v1alpha1`), and in a VPC namespace `kind: SubnetSet` (`crd.nsx.vmware.com/v1alpha1`).

The values are copied from the class default items; they are defaults, not bounds, and the VM may change them later. A VM that sets its own list replaces the default entirely (nothing is merged) and is checked against `count` (here 1 to 4):

```yaml
spec:
  network:
    interfaces:
    - name: eth0
      network: {name: workload-a}
```

A VM with `network.disabled: true`, or with the v1alpha1 annotation `vmoperator.vmware.com/no-default-nic`, gets no class default NICs, as it gets no `eth0` today.

**Today's admission defaulting (main).** `AddDefaultNetworkInterface` and `getDefaultNetworkRef` in `webhooks/virtualmachine/mutation/virtualmachine_mutator.go`:

| Provider | Default `eth0` network |
|---|---|
| VDS | `Network` (`netoperator.vmware.com`) |
| NSX-T | `VirtualNetwork` (`vmware.com` NCP) |
| VPC | `SubnetSet` |
| Named | the name from the provider ConfigMap, or the built-in default |

- With the per-namespace network provider capability, the provider comes from the namespace's `NetworkSettings`; a missing `NetworkSettings` is an admission error.
- The default NIC is added only when `interfaces` is empty and neither `network.disabled` nor the no-default-nic annotation is set.
- On create and on update, the network reference is backfilled on interfaces that lack one (`kind` and `apiVersion`, or the name for a Named provider).
- The class `default` is applied before this defaulting; items with no network get the namespace's default network through the backfill.

**Matching names.** An item's key fields have the same names in the environment-browser entry, the class entry and the VM item, so choosing an option copies the entry's key fields. Environment-browser entries may carry extra display fields (`vendorName`, `deviceName`, `customLabel`).

| Item | Environment-browser entry | Class entry key | VM item |
|---|---|---|---|
| Dynamic DirectPath I/O | ConfigTarget `dynamicPassthroughDevices[]`: `vendorID`, `deviceID` (+ `vendorName`, `deviceName`, `customLabel`) | `vendorID`, `deviceID` (both required) | `name`, `vendorID` and `deviceID` (both required), `customLabel`, per-device fields |
| vGPU | ConfigTarget `vgpuProfile[]`: `profileName` (+ display fields) | `profileName` | `name`, `profileName`, `enableUVM`, per-device fields |
| Device group (not in this version; see model.md, Not in this version) | config options `deviceGroupTypes`: `vendorGroupName` | `vendorGroupName` | `name`, `vendorGroupName` |
| pNUMA node | ConfigTarget `maxHostNumaNodes` (IDs 0..n-1; `numNumaNodes` is the total across the cluster's hosts, so it can't bound node IDs) | node ID | `pnumaNodeAffinity []int32` |

`vendorID` and `deviceID` are required on both the class item and the VM item, because vpxd's `VirtualPCIPassthroughAllowedDevice` requires both (T108d, vmop-3791). A vGPU class item carries `type` as the VM item does. The class item's `type` is optional, an enum with the single value `Nvidia` and default `Nvidia`, matching the VM item (decided, implemented in #2194); matchers stay keyed by `profileName`.

**Mapping to VM fields.** Each class policy bounds the VM field at the same path, with one named exception: `hardware.version`, which bounds the VM's actual hardware version rather than its `spec.minHardwareVersion` ("Hardware version"). One evaluator (`policy.Check`, T200) applies every policy, with one typed line per field; a schema test pairs each class policy with exactly one VM field and reserves `count`, `default`, `allowed` and `denied` as policy names. `type` is not reserved: it is a real item field on vGPU items and on NIC default items.

## `VirtualMachineClass.spec`

| Field | Type | Rules |
|---|---|---|
| `description` | string | As today. |
| `externalID` | string | The class's id: the `metadata.name` of the class in `vmware-system-vmop`, carried unchanged on every namespace copy. Immutable once set. See "Identity: id and name". |
| `name` | string | The class's user-facing name: the `metadata.name` of the namespace copy, which is what `VirtualMachine.spec.className` references. Immutable once set. See "Identity: id and name". |
| `zones` | `*[]string` | Availability. Unset = every zone of the namespace, including later ones; `[]` = none; a list = only those. |
| `unlistedFieldPolicy` | enum | `Deny` or `Allow`; the mutating webhook sets `Deny` when unset. See "Unlisted fields". |
| `parentClassRefs` | list of `{name}` | Milestone 2, in this release. Gated by `supports_vm_service_classless_vm` like the rest of this spec; there is no separate Milestone 2 capability (decided 2026-12-09). One entry; the parent is resolved in `vmware-system-vmop`, also for a namespace copy of the child. See "Class hierarchy (Milestone 2)". |
| `cpu`, `memory` | Number | Guest size, at the VM's `spec.cpu` and `spec.memory` paths. CPU is a whole vCPU count of at least 1; memory in bytes, a multiple of 4 MiB and at least 4 MiB, as the VI admin API requires (CEL). The class webhook's other VI admin API parity rules are T301b. Required in a `Deny` class ("Unlisted fields"). With no `default` (`{}`, or an `Allow` class that doesn't list them), a VM of the class that omits `spec.cpu` or `spec.memory` is rejected at create, naming the field; `cpu: {}` admits any count up to the zone's hardware maximum (`ConfigTarget` per-host limits). The Number rule applies unchanged (decided): `default` is required when `min` or `max` is set, so a class can't say "the VM picks CPU in 2..16"; use `{}` for "the VM picks". |
| `resources.{requests,limits}.{cpuFrequency,memory}` | Number | Absolute only; no percentage form. CPU requests and limits are `CPUFrequency` strings with a required `MHz` or `GHz` unit on both the class and the VM ("CPU frequency"), compared as MHz; there is no conversion between class and VM (T000). Memory in bytes. A v1alpha5 class's CPU in cores is converted to MHz once at upgrade (T022, decided). Requests and limits are not negative (CEL for memory, the webhooks for CPU); on the class, an unset limit or `{}` is unlimited; `-1` exists only on the VM, for memory, and an unlimited VM CPU limit is an unset field (decided 2026-12-09). A request `default` is above 0 (CEL for memory; the class webhook for CPU, T103m): for no reservation from the class, leave the request unset, so it has one spelling; a `min` of 0 is valid and lets a VM reserve anything from nothing up to `max`. A limit of 0 is invalid (decided 2026-12-11): vCenter 9.2 rejects a limit of 0 on a VM create or reconfigure (T101h), so the class CEL rejects it (`limits must be greater than 0`, T103n) and the VM validation does too (T108g). Leave a limit unset for unlimited. A request `default` is not above the limit `default` (CEL for memory, the class webhook for CPU; the class webhook also checks memory for older-version writes). An unset limit, or one with no `default` (`{}`), is unlimited (`-1` in vSphere), as today; a limit with no `max` lets a VM choose any limit, including unlimited. So a class with a limit `default` and no `max` gives a new VM that default at create; the VM gets unlimited by clearing the field on a later update, which is allowed because no `max` means any limit, including unlimited. The class has no `-1` value: a `policies.resources` zero limit still converts to an unset limit, because 9.1 treats a zero there as unset, and a `-1` limit converts to `{}`, so each reads back unchanged; a `configSpec` allocation limit of 0 converts to a typed limit of 0 (`"0MHz"` for CPU). The VM keeps `-1` in `spec.resources.limits.memory` as its explicit unlimited value, which is above any class `max`. For CPU, an unlimited limit is an unset field: `CPUFrequency` has no `-1`, and the backfill and resize sync leave the field unset for a live `-1` (decided 2026-12-09; T103m, vmop-4504). Same unit as the VM's `spec.resources`. See "Size, requests and limits". |
| `resources.shares.{cpu,memory}` | `{level: EnumPolicy, value: Number}` | Same path and shape as the VM's `spec.resources.shares`. `level` is `Low`, `Normal`, `High` or `Custom`; `value` is the custom share count, allowed only when `level` can be `Custom` (CEL on the class defaults and on the VM). `value` follows `level` (decided 2026-12-09, T021; an exception to the number rule): `value.default` is allowed, and required, only when `level.default` is `Custom`; `value` `min` and `max` apply only when the VM picks `Custom`; a VM's `value` is required with `Custom` and not allowed otherwise. Milestone 1 checks `value > 0` and leaves the upper bound to vCenter (`ResourcePool.QueryResourceConfigOption`, not in the environment-browser objects). |
| `cpuAdvanced.*`, `memoryAdvanced.*`, `bootOptions.*`, `advanced.*` | per field | Same paths as `VirtualMachine.spec`, for fields the VM spec has. `cpuAdvanced.latencySensitivity` is an `EnumPolicy` over the VM's enum (`Normal`, `High`, `HighWithHyperthreading`; `api/v1alpha6/virtualmachine_compute_types.go`); vSphere's `low` and `medium` levels are valid vSphere API levels (only `custom` is deprecated) that v1alpha6 doesn't expose (decided 2026-12-10); a converted class that sets one keeps it raw in `configSpec` ("Typed or raw, never both"), and main resetting a live VM's `low` or `medium` level is T110b. `bootOptions.firmware`: an image that declares firmware wins over the class default, as today, and must be in `allowed`; a VM value still wins over the image. To keep 9.1's order (VM > image > class) the mutation webhook never writes a class firmware default into the VM spec, because a written default would outrank the image (a UI-created class always carries a firmware value); the provider resolves the order at create only, and the VM webhook checks only an explicit VM value against `allowed` (spec.md, "Boot options and firmware rules"). `bootOptions.networkBootProtocol`: `allowed` only, no class default, because 9.1 always overwrites the class value from the VM and the VM API defaults it to `IP4`. `bootOptions.{efiSecureBoot,bootRetry}`: the VM CRD defaults (`Disabled`) make a class default unreachable once the VM has a `bootOptions` object, so the v1alpha6 VM schema drops these CRD defaults (decided; spec.md, "Boot options and firmware rules"), and class defaults are written at create only. `enterBootSetup` is a one-time request and not a class setting. `cpuAdvanced.topology.exposeVnumaOnCpuHotadd` is not typed in this release (not in this version; see model.md, Not in this version): it stays a `configSpec` pass-through, as today (a named exception, "Typed or raw, never both"). |
| `advanced.extraConfig` | `ListPolicy` | At the VM's path. |
| `hardware.{vGPUs,dynamicDirectPathIODevices}` | `ListPolicy` | At the VM's paths. See "Devices"; device groups are not built in this release (not in this version; see model.md, Not in this version). |
| `network.interfaces` | typed list | At the VM's path. See "Network interfaces". |
| `hardware.*` | per field | Settings that aren't in the VM spec but are exposed or checked. |
| `hardware.version` | Number (`int32`) | See "Hardware version". |
| `hardware.instanceStorage` | `InstanceStoragePolicy` (`{default}`) | A policy like the other hardware entries, with only a `default`: `{storageClass, volumes}`, so the JSON is `hardware.instanceStorage.default.{storageClass,volumes}` (decided 2026-12-17; vmop-4392). The spec calls for no `count`, `allowed` or `denied` for it, so the policy has none. The default is copied to a VM once, at create, as today; it is not checked against a VM afterwards. The doc asks for `storageClass` whenever `volumes` is set; the schema does not enforce it, because a new rule would reject updates to existing classes (the class webhook check is T301b). `storageClass` is the name of a `StorageClass` and is exposed as is by the vAPI v2: wcpsvc does no storage policy ID translation. A v1alpha1 to v1alpha5 class's `hardware.instanceStorage.{storageClass,volumes}` converts to and from `default`; an empty one is no policy, and a policy shape an older version can't express (`{}` or `{default: {}}`) is restored from the conversion annotation. |
| `reservedProfileName` | `EnumPolicy` of profile names | Same path as the VM's `spec.reservedProfileName`. Every name must resolve to a `VirtualMachineReservedProfile` in the namespace. Unset `allowed` is not "all profiles": `allowed` is required when `default` is set. Only `default` is supplied to a VM; another allowed profile is one a VM may choose. `default: ""` supplies no profile while letting a VM choose one of `allowed`. With `required: true` the default must be non-empty and `""` must not be allowed. See "Reserved capacity". |
| `reservedSlots` | int32 | Deprecated. Same name and meaning as today: the namespace's desired slot total across zones. Preserved through conversion and the namespace copy, including zero; never overwritten with observed totals. |
| `configSpec` | `VirtualMachineConfigSpec` | Pass-through settings with no typed field; presets only, never checked against a VM. Typed or raw, never both: it holds no field that has a typed counterpart ("Typed or raw, never both"). Only the top class of a chain may set it. |

Class ownership and version gating between the provider's older and v2 class APIs belong to the provider's class ownership change: it annotates classes `iaas.vmware.com/vmclass-source: v1|v2`, `iaas.vmware.com/vmclass-diverged` and `iaas.vmware.com/vmclass-allow-incompatible`; its ownership webhook flips a class to v2 on an edit the v1 API can show, denies an edit the v1 API can't show unless allow-incompatible is set (the class then becomes v2 and diverged), and the v1 API drops diverged classes. vm-operator neither reads nor writes these labels (decided 2026-12-09). vm-operator has no schema-version label. Writes through older CRD versions are accepted and converted (T025).

### Identity: id and name

A class has two identities. The id is what clients (the provider's class APIs, VCFA) use to address the class across Supervisors and namespaces; the name is what a namespace user sees and what a VM's `spec.className` references. They are stored as spec fields, not as labels or annotations, so that CEL can enforce immutability, the schema and the provider API generation cover them, and an older version, which has no such field, gets them back from the conversion annotation.

| Where | `metadata.name` | `spec.externalID` | `spec.name` |
|---|---|---|---|
| `vmware-system-vmop` | the id | equals `metadata.name` | the name the copies get |
| a namespace copy | the name | the id (copied from the source class) | equals `metadata.name` |

- The writer (the provider, or conversion on upgrade) chooses `metadata.name`. It is never derived from a field after create, because a Kubernetes name is fixed at create time.
- The mutating webhook sets an unset `externalID` and `name` to `metadata.name`, so a client that predates the fields (a v1alpha5 writer, an older provider) still produces a complete class. That is right for the id in the system namespace and the name in a namespace copy; a copy written without its source's id has no better id to use. A create that uses `generateName` reaches the mutating webhook before the name exists, so both are set on the next write; classes in the system namespace are written with explicit names, so this is not expected in practice. The validating webhook rejects a class that breaks the table's equalities.
- Both fields are immutable once set. The CEL rule is on the spec, not on each field, so that it also rejects an update that removes a set field (a rule on the field itself is not evaluated when the field is absent). It allows setting an empty field once and then fixes it, because an older writer may not send them, and its message names the field and its current value. Both must be DNS subdomains, because the name becomes a Kubernetes name in each copy, and the schema limits their length (`MaxLength`): the id to 200 characters (decided 2026-12-23) and the name to 63 (decided 2026-12-24), the limit the v1 vAPI has for a class. A class instance is named `<metadata.name>-<hash>`, where the hash is 16 characters, so the limit of the id keeps that name within the 253 characters Kubernetes allows. It also leaves room for a structured id: a `/` is not valid in a Kubernetes name, so a scoped id uses dots, for example `provider.<provider-id>.tenant.<tenant-id>.<class-name>` (153 characters with UUIDs and a 63-character class name). vm-operator does not interpret the parts. Because each field equals `metadata.name` in one of the table's rows, the limits apply to `metadata.name` too: at most 200 characters in the system namespace and 63 in a namespace copy. A class whose id is longer than 63 characters has to be written with a `name`, because the id that the webhook would use for it is too long. A class written before v1alpha6 gets both fields from its name, so one with a longer name, which only a direct Kubernetes write could have created, is rejected on create and can fail later spec updates. A different name is a different object in the namespace; renaming a class means creating a new one.
- `spec.name` does not have to be unique in `vmware-system-vmop`; that is the point of the separate id, which is unique there because it is `metadata.name`. The name only has to be unique in a namespace, and the namespace copy's `metadata.name` enforces that. Copying two classes with the same name into one namespace fails for the second at the API server (`AlreadyExists`); vm-operator adds no check. [NEEDS CLARIFICATION: how the provider reports a name conflict when it copies a class into a namespace.]
- Neither field shapes a VM: both are excluded from the `ClassInstance` hash.

### Typed or raw, never both

Normative rule: after conversion and on every v1alpha6 write, a class's `configSpec` contains no field that has a typed counterpart. A setting is either a typed class field or a raw `configSpec` field, never both.

- **Older API versions** keep accepting such fields in `configSpec` (v1alpha1 through v1alpha5 have no typed counterpart). Conversion moves each one to the typed field and removes it from `configSpec`, so the stored v1alpha6 class has it only in the typed field.
- **A value that can't be elevated stays raw** (decided 2026-12-10). Conversion elevates a `configSpec` field only when its value passes the typed field's validation. A value that fails it stays in `configSpec`, and the typed field stays unset: an enum value the typed field doesn't have (latency sensitivity `low`, `medium` or `custom`), a number outside the typed field's range or constraints, or a value of the wrong type or shape. The provider applies it at create as in 9.1, as a preset never checked against a VM, so no existing class changes behavior or fails to convert. Setting the typed field in a later write, from any API version, makes the class mutation webhook remove that path from `configSpec`, so the typed value takes over and the setting is still in one place. A write that keeps an unelevated value gets an admission warning naming the path and why it can't be elevated. Down-conversion is unaffected: the value is already in `configSpec`.
- **A v1alpha6 write** may carry an elevated path in `configSpec` only when its value can't be elevated and the typed field is unset, so a get, edit and put of a converted class and a backup restore or GitOps re-create of the stored object are admitted. Any other elevated path in `configSpec` is rejected by the class validating webhook, naming the path, so a value the typed field can hold must use it. Accepted cost: a v1alpha6 author can still write such a value raw, which 9.1 also allows.
- **Down-conversion** renders the typed values back into `configSpec` for older readers (T025). That is a read view for older clients, not "both": the stored v1alpha6 object has each setting once.
- **Exceptions**, enumerated and removed by named tasks:
  - the v1alpha5 per-position ethernet cards (T024), which have no position-keyed typed counterpart;
  - `exposeVnumaOnCpuHotadd`, which the VM does not type (removed from the VM in #1644; the class has no policy for it either, decided 2026-12-28), so it stays a `configSpec` pass-through;
  - the allocation members with no typed counterpart, `expandableReservation` and `overheadLimit` in `cpuAllocation` and `memoryAllocation` (a leaf-path exception, see "Conversion").
- **Test.** A schema test asserts that no JSON path is both a typed class field and a raw `configSpec` path outside the exceptions (T308a).


### Hardware version

`hardware.version: {min, max, default}` is an `int32` number, as the VM's `spec.minHardwareVersion` and `status.hardwareVersion` are; a form shows `vmx-N`. It bounds the VM's actual hardware version, not its minimum, so it is not at the VM's path.

- **At create**, the effective version is max(the VM's `minHardwareVersion`, the class `default`, the device floors: PCI passthrough vmx-17, PVC vmx-15, vTPM vmx-14); it must be ≤ `max`. For converted classes the image counts only through the device floors, as in the 9.1 release (class vmx-17 with a vmx-21 image gives 17). If the result is empty, nothing is sent and vpxd applies its default configuration option (the cluster or datacenter default, else the latest). A VM whose `minHardwareVersion` is above `max` is rejected, like any other value outside a policy. Decided: for classes written through v1alpha6 too, the image's version counts only through the device floors, as `DetermineHardwareVersion` does today when the class sets a version; the design §3.2 image rule isn't implemented.
- **Existing VMs** are checked like any other field: a VM outside `[min, max]` reports `VirtualMachineClassCompatible=False` and keeps running. vm-operator never upgrades a VM on its own. A VM below `min` comes back into compliance when the user raises `spec.minHardwareVersion`, which upgrades it at the next power-off (as today). A VM above a lowered `max` can't: vSphere doesn't downgrade, so it stays non-compliant until it is recreated, and the class webhook warns when a write lowers `max`.
- **Compatibility** per zone compares `max` (and the effective default) with `ConfigTarget`'s `maxHardwareVersion`, parsed with `vimtypes.ParseHardwareVersion`. For validation and display only, a class with no `default` uses the zone's `defaultHardwareVersion` (also in the `ConfigTarget` status) as its effective default, not the zone minimum. Because a bounded range needs a default (the class webhook rejects `min` or `max` without one), this applies only to a class that sets no `hardware.version` bound or default, such as `hardware.version: {}`. Nothing is written to the VM or sent to vpxd from it: at create an empty result still sends nothing, and vpxd applies its own default ("At create" above).
- **Conversion**: a v1alpha5 `configSpec.version: vmx-N` becomes `{default: N}` with no `min` and no `max` (decided), so the class behaves as today (the higher of the class and the VM's minimum) and a VM created before the class version was raised stays compliant and keeps its day-2 edits. A v1alpha5 class with no version becomes `hardware.version: {}`, because a v1alpha5 VM could set `minHardwareVersion` freely.

### Size, requests and limits

`cpu` and `memory` are what the guest sees (vCPU count, memory). `requests` is the host reservation and `limits` the host ceiling. The class and the VM use the same units (CPU as a `CPUFrequency`, normalized to MHz; memory in bytes), so the check compares them directly and the provider writes the MHz value to the `ConfigSpec`. The one conversion is for a legacy class's CPU in cores, fixed once at upgrade (T022, decided).

| Field | Unit | `ConfigSpec` |
|---|---|---|
| `cpu` | whole vCPU count | `NumCPUs` |
| `memory` | bytes | `MemoryMB` |
| `requests.cpuFrequency` | `CPUFrequency`, normalized to MHz | `CpuAllocation.Reservation` (MHz) |
| `limits.cpuFrequency` | `CPUFrequency`, normalized to MHz, greater than 0 (0 is invalid: vpxd rejects it); unset or no `default` = unlimited | `CpuAllocation.Limit` (MHz); unlimited = `-1` |
| `requests.memory` | bytes | `MemoryAllocation.Reservation` (MB) |
| `limits.memory` | bytes, greater than 0 (0 is invalid: vpxd rejects it); unset or no `default` = unlimited | `MemoryAllocation.Limit` (MB); unlimited = `-1` |

**CPU frequency.** `resources.requests.cpuFrequency` and `resources.limits.cpuFrequency`, on the class (`min`, `max`, `default`) and on the VM, are a `CPUFrequency`: a string with a required unit (decided 2026-12-08). `cpu` itself is a vCPU count, an integer: `IntRange` on the class and `*int32` on the VM (decided 2026-12-24; v1alpha6 is unshipped). A count has no unit, so a quantity string added only the need to reject values such as `1500m`. An older class stores the count as 64 bits; a count outside 32 bits converts to the nearest value that fits.

- **Name.** The CPU fields are `resources.requests.cpuFrequency` and `resources.limits.cpuFrequency` on both the class and the VM; memory stays `memory` (decided 2026-12-09, T103m). v1alpha6 is unshipped, so the rename is safe, and the name says the value is a frequency, not a vCPU count or Kubernetes cores.
- **Units.** `MHz` or `GHz`, exactly as written (`"mhz"` is rejected, so CEL can parse the value; corrected 2026-12-10). Schema pattern: `^([0-9]+MHz|[0-9]+(\.[0-9]{1,3})?GHz)$`, with a `maxLength`. Examples: `"200MHz"`, `"2GHz"`, `"2.4GHz"`. GHz may be decimal but must resolve to a whole number of MHz (`"2.4GHz"` = 2400 MHz; `"2.4005GHz"` is rejected).
- **Rejected.** A bare integer; the Kubernetes `m` (milli) suffix and every other quantity suffix (`k`, `M`, `G`, `Ki`, ...), so `"200m"` can't be read as millicores.
- **Where checked** (corrected 2026-12-10). The schema pattern checks the syntax and rules out negative values. CEL compares the values as quantities, `quantity(self.replace('Hz', ''))` (`"2.4GHz"` → `2.4G`, `"800MHz"` → `800M`), as today's class CEL already does for memory: `min ≤ default ≤ max` on each range, and the class's request `default` ≤ limit `default` and request `default` above 0, each guarded by `has()` because every sub-field is optional. The VM's own request ≤ limit is CEL on the VM. Checks that need data CEL doesn't have stay in the webhooks and use the shared rules ("Cross-field rules"): `requests.cpuFrequency ≤ cpu × minimum host MHz`, the VM against its class, and the bounds checks.
- **Conversion.** Decided 2026-12-16 (T022, T106e, vmop-4575): a conversion must be pure, so it never reads the minimum host CPU MHz. Converting a legacy `policies.resources` CPU in cores to v1alpha6 records the cores, and the MHz basis if one is known, in the `vmoperator.vmware.com/class-legacy-cpu` annotation (JSON: requests and limits, each with `cores` and `mhz`) and leaves `cpuFrequency` unset. The class mutating webhook then sets `cpuFrequency` to `ceil(cores × minimum host CPU MHz)` and records the basis MHz in the annotation. The minimum is the lowest non-zero `minHostCPUMHz` across the `ConfigTarget` resources when the classless VM capability is on, and the provider's cached minimum (infra node controller) when it is off; if neither is known, the class stays unset and the webhook leaves the class without the `vmoperator.vmware.com/class-zone-backfill-version` stamp, which it sets to the current version only when every zone-dependent default of the class is resolved. The stamp is general: the webhook runs its zone-dependent defaults as a list of steps, and a future field that needs zone data adds a step and bumps the version, so classes written before it are not ready until written again. The class controller, for a class without the current stamp once zone data is available, sends a patch that changes nothing but the resource version, which the API server still admits as an update, so the webhooks run again. With the classless capability on, zone data is available when a `ConfigTarget` is observed at its generation and the options objects exist; the controller watches the `ConfigTarget`, `VirtualMachineConfigOptions` and `VirtualMachineGuestOptions` objects and does not retry, the next zone event evaluates the class again. With the capability off, it is available when the provider's cached minimum host CPU MHz is known (non-zero); nothing watches that, so the controller requeues the class every 30 seconds until it is, and the class reconcile at manager start nudges the classes that predate the upgrade. Readiness is the current stamp in both modes. The infra node controller is not registered when the capability is on. Down-conversion returns the original cores when `cpuFrequency` is unset or still equals the rounded-up product, and otherwise divides by the recorded MHz. An older writer that sets different cores replaces the recorded cores on that side and unsets that frequency, so the webhook resolves it again. A legacy `-1` limit converts to an empty range (unlimited). The class controller copies the annotation onto the class instance. A `configSpec` allocation is already MHz and converts to `"<n>MHz"`. Down-conversion writes the plain MHz number where the older field is MHz (`configSpec` allocations), and the conversion annotation keeps the v1alpha6 string. The conversion annotation restores the v1alpha6 value on the way up when the older writer did not change the projected value. Memory keeps today's mapping.
- **Stored objects.** v1alpha6 is unshipped (decided 2026-12-09; plan.md, research.md Finding 2: the 9.1 release ends at v1alpha5), so no stored object holds a bare value and no migration is needed. Main's backfill and resize sync write CPU MHz as a `resource.Quantity` (`backfill/compute.go`, `pkg/util/vmopv1/resize_class_sync.go`), which canonicalizes 2000 to `"2k"`; T103m changes them to write `"<n>MHz"`.

Relation rules, checked on the effective values (after defaulting):

- **VM**: `requests.cpuFrequency ≤ limits.cpuFrequency` and `requests.memory ≤ limits.memory` when the limit is set; `requests.memory ≤ memory`. A limit above size is allowed and has no effect. `memoryAdvanced.reservationLockedToMax: true` and an explicit `requests.memory` other than `memory` are rejected together. `cpuAdvanced.reservationLockedToMax: true` (vmx-23) and any `requests.cpuFrequency` are rejected together, including one filled from the class default: vCenter computes the locked CPU reservation from the placed host's core frequency, so a request in MHz can't be checked against it.
- **Class** (the cross-field rules below): the defaults satisfy the VM rules (`requests.default ≤ limits.default`, `requests.memory.default ≤ memory.default`), and the bounds can be met: `requests.min ≤ limits.max` and `requests.memory.min ≤ memory.max`.
- **CPU request against the host**: `requests.cpuFrequency ≤ cpu × the zone's minimum host CPU MHz`. The VM webhook does not enforce it (decided 2026-12-30): vpxd compares the reservation per vCPU with each host's core frequency when the VM powers on, so a VM that only a faster host can take is not rejected here, and the zone status only advertises this limit. A class can't be checked without a zone, so a class whose `requests.cpuFrequency` bound (or default) exceeds `cpu` × that minimum reports the zone's `VirtualMachineClassCompatible=False` instead of being rejected: reason `NotCompliant` when the default exceeds `cpu.default` × that minimum or `min` exceeds `cpu.max` × that minimum, and `ExceedsLimits` when only `max` exceeds `cpu.max` × that minimum (status shows the lowered max). The minimum is published in the `ConfigTarget` status, computed from the hosts' `summary.hardware.cpuMhz` because the environment browser has no CPU speed; the zone's minimum is the lowest across its clusters (proposed field `minHostCPUMHz`, "Per-field reference"; T115a).

### Cross-field rules

Decided 2026-12-10. Many class fields depend on each other: size and requests or limits, a reservation lock and a request, shares `level` and `value`, `vnumaNodeID` and the vNUMA topology, firmware and hardware version. One rule covers all of them, so a class is never rejected for a combination a VM could still make valid, and a class whose defaults can't work is caught when it's written.

- **The class webhook rejects a class only when:**
  1. **Its defaults conflict.** A VM that sets nothing and takes every class default would be rejected. Example: a default NIC `vnumaNodeID: 2` with a `vnumaNodeCount` default of 2 (node IDs start at 0), or with no `vnumaNodeCount` default at all.
  2. **No VM within its bounds can be valid.** Examples: `vnumaNodeID` at or above `vnumaNodeCount.max`; a default NIC `vnumaNodeID` with `bootOptions.firmware.allowed` BIOS only; a hardware-version maximum below 20 with a default `vnumaNodeID`.
- **The class webhook admits** a combination that a VM value within the bounds could break or fix. Example: a default NIC `vnumaNodeID: 1` with a `vnumaNodeCount` default of 2 and `min` 1. A VM that picks one node is rejected at admission, naming the fields, and can set its own NICs or another count.
- **Inputs the class can't see** are left out of the class check and caught later: the image's firmware, which outranks the class default (an image that declares BIOS makes such a VM fail admission), and the zone's hardware (the zone's `VirtualMachineClassCompatible`, as for the CPU request against the host).
- **Shared rules, one implementation** (decided 2026-12-10, T103o). Every cross-field rule is written once, in one package used by the class webhook, the VM webhook, the VM mutation webhook's defaulting, the class-change rewrite (T043) and the Milestone 2 child-against-parent check. Each rule takes the effective values and returns the failing field paths. The class webhook runs check 1 by building the all-defaults VM with the same defaulting code the mutation webhook uses and running the VM rules on it; check 2 runs the same rules on the bounds. No webhook keeps a private copy of a rule, so the class and VM sides can't drift apart and leave a class whose defaults the VM webhook rejects.

## `VirtualMachineClass.status`

| Field | Meaning |
|---|---|
| `observedGeneration` | Set to the generation only after the class is evaluated, including when a zone is not compliant or not ready, because that is a real result for the spec. |
| `conditions` | `VirtualMachineClassReady` and `VirtualMachineClassCompatible` ("Conditions"). Both combine the zones of the class's namespace. Display only: admission and placement never read them. |

The class has no `status.zones` (revised 2026-12-28). What a VM can get in each zone is in the `VirtualMachineClassInventory`.

A class in a user namespace is a copy of a class in the system namespace. `spec.externalID` is the name of that system class ("Identity: id and name"); a class with no `externalID` has the same name. Its conditions come from the inventories of the system class, for the zones of its own namespace. The inventory follows the system class, but a VM is checked against the copy that it names, so the two can briefly differ until the copy is synced. While a result is missing, the condition that needs it is `Unknown` ("Conditions"). A class whose system class does not exist reports `VirtualMachineClassReady=False` with the reason `NotEvaluated`.

**Evaluation errors** (decided 2026-12-16). When the class can't be evaluated, for example after a failure to list its zones or to write an inventory, `Ready` is `False` with the reason `EvaluationFailed` and a generic message (the error is logged, not shown). `Compatible`, `observedGeneration` and the inventories keep their earlier values, so the lag behind `generation` tells clients that they come from an older spec. This differs from a non-compliant section, which is omitted: there the class was evaluated and the section is not valid.

## `VirtualMachineClassInventory`

Decided 2026-12-28, revised 2026-12-29. A namespaced v1alpha6 object, short name `vmclassinv`, that shows what VMs can get from one or more classes in one zone. The CRD is installed with the classless VM capability. VM Operator creates the objects and writes their spec and status. A validating webhook rejects a create, and a change of the `spec`, by any account that is not privileged. It does not limit deletes and metadata updates, which the garbage collector needs; a deleted inventory is created again.

| Namespace | Objects | `source` | `classNames` | Name | Owner, as controller |
|---|---|---|---|---|---|
| System (`vmware-system-vmop`) | One for each class and availability zone | `Hardware` | The class | `<class-id>-<zone>-<hash>` | The class |
| Any other namespace with classes | One for each zone of the namespace | `Inventory` | Unset, which is every class of the namespace | The zone name | The `Zone` |

Only the system classes are compared with the hardware. A namespace can have fewer zones than the system namespace. The inventories of a namespace, and the conditions of its classes, are read from the stored results of the system classes for the same zones.

An inventory of a class in the system namespace:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineClassInventory
metadata:
  name: large-zone-2-5f1d3c0a9b7e2468
  namespace: vmware-system-vmop
  generation: 1
  labels:
    topology.kubernetes.io/zone: zone-2
    large.class.vmoperator.vmware.com/inventory: ""
  ownerReferences:
  - {kind: VirtualMachineClass, name: large, controller: true}
spec:
  source: Hardware
  zone: zone-2
  classNames: [large]
status:
  observedGeneration: 1
  classGeneration: 1
  classNames: [large]
  cpu: {min: 4, default: 4, max: 64}
  conditions:
  - {type: VirtualMachineClassReady, status: "True"}
  - type: VirtualMachineClassCompatible
    status: "False"
    reason: ExceedsLimits
    message: "cpu: max 128 narrowed to 64"
```

The inventory for `zone-2` of a namespace with the classes `large` and `small` (`cpu: {min: 1, default: 2, max: 8}`):

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineClassInventory
metadata:
  name: zone-2
  namespace: team-a
  generation: 1
  labels:
    topology.kubernetes.io/zone: zone-2
    large.class.vmoperator.vmware.com/inventory: ""
    small.class.vmoperator.vmware.com/inventory: ""
  ownerReferences:
  - {kind: Zone, name: zone-2, controller: true}
spec:
  source: Inventory
  zone: zone-2
status:
  observedGeneration: 1
  classNames: [large, small]
  cpu: {min: 1, max: 64}  # the defaults are different, so there is none
  conditions:
  - {type: VirtualMachineClassReady, status: "True"}
  - type: VirtualMachineClassCompatible
    status: "False"
    reason: ExceedsLimits
    message: "large: cpu: max 128 narrowed to 64"
```

**Who writes what** (decided 2026-12-29). Each part has one writer:

- The class controller creates the inventories and writes their `spec`, deletes the ones of zones that are gone, and sets the conditions of the class from the stored results. Only this step depends on the namespace.
- The inventory controller writes the `status` and the labels of every inventory from its `spec`. It gets a result for each class, from the hardware (`source: Hardware`) or from the stored result (`source: Inventory`), and merges the results. It does not depend on the namespace.

An owner reference can't cross namespaces, so the controllers watch the stored results to update the other namespaces.

**Names in the system namespace** (decided 2026-12-29). The hash in the name is made from the class id and the zone. A dash is valid in both, so `gpu` with `large-zone-1` and `gpu-large` with `zone-1` would otherwise have the same name. A name that is too long is cut before the hash.

**Labels** (decided 2026-12-29, changed 2026-12-31). They are for clients other than the controllers, and follow one rule for every inventory: `topology.kubernetes.io/zone` is the zone, and there is one label `<class>.class.vmoperator.vmware.com/inventory`, with an empty value, for each class in `status.classNames`. `<class>` is the `metadata.name` of the class, the same value as in `classNames`. In the system namespace that is the id of the class, so one list with the label for a class's `spec.externalID` returns the inventories that cover it. Add the zone label to get one zone. The class is before the slash because that part of a label key can have 253 characters and the part after it only 63, and an id can have 200. The label does not use `spec.name`, because two system classes can have the same one. An inventory can cover more than one class, so a client reads `status.classNames` and does not assume that the values are for one class.

**Classes that are gone.** The inventories of a system class are deleted with the class. The inventories of a namespace stay when its last class is gone, with an empty status, and the next class uses them again. They are deleted with the `Zone`. A delete with `--cascade=orphan` leaves the inventories of a system class, also with an empty status. A class that is created again with the same name replaces the inventories that are left, and does not take them over (decided 2026-12-30): its generation starts at 1 again, so the old result would look current.

| Field | Meaning |
|---|---|
| `spec.source` | `Hardware`: the limits are computed from the class and the hardware of the zone. `Inventory`: they are read from the inventories that have the computed result of each class. |
| `spec.zone` | The zone. In the system namespace, there is an inventory for every availability zone that the class has. In any other namespace, for every zone of the namespace, including zones added later ("Zones of a class"). |
| `spec.classNames` | The classes, in the namespace of the inventory. Unset is every class of the namespace. A class that does not have the zone is left out. |
| `status.classGeneration` | The generation of the class that the result is computed from. Only set when one class is computed. A class whose generation is higher keeps its conditions until the new result is there. |
| `status.classNames` | The classes that the status covers. It is written together with the limits, so the two always agree. |
| `status.conditions` | `VirtualMachineClassReady` (a class is available in the zone) and `VirtualMachineClassCompatible` (what each class asks for is what a VM gets in the zone, including the parent's bounds). Display only. For a merge, the messages name the classes ("Conditions"). A device `allowed` entry that matches nothing in the zone is not a condition; the resolved limits show that it matches nothing. |
| `status`, resolved policy | **In this release, display only (US7.7, T029, T202).** Admission and placement never read it; they compute zone limits live from the class spec and the environment-browser objects. Decided 2026-12-15: each section reuses the class spec type and sits at the same path as in the class spec: `hardware`, `network`, `cpu`, `memory`, `resources`, `advanced`, `cpuAdvanced`, `memoryAdvanced`, `bootOptions` and `reservedProfileName`. Decided 2026-12-28, replacing the 2026-12-23 decision to report only the fields that bound a VM: fields for which a class only supplies a default are reported too. Without them, a client must traverse the class hierarchy to find the defaults a VM gets. They are `hardware.instanceStorage`, `advanced.changeBlockTracking`, `advanced.bootDiskCapacity`, `advanced.defaultVolumeProvisioningMode` and `bootOptions`. The zone's hardware does not limit them. `advanced.extraConfig` is the exception: its keys are not a finite list, so it is not reported, and `advanced` therefore has its own status type. A section holds the resolved policy for the zone: the class spec, within its parent (Milestone 2), clamped to what the environment browser reports for the zone. It carries `default` (the class's, or the parent's in Milestone 2), the bounds and `allowed`, so a form can show what a VM gets by default and what it may change. The `denied` lists of the reused types are always empty in status, because the resolved `allowed` already excludes denied values. **Device lists (decided 2026-12-21).** `hardware.vGPUs` and `hardware.dynamicDirectPathIODevices` use status-only types instead of the spec types, because an entry's `count` is shared by every device the entry matches, and splitting a wildcard entry into one entry per zone device would turn `nvidia-a100-*` with `count: {max: 1}` into one A100 of each profile. Each class `allowed` entry that matches at least one zone device becomes one status entry, in class order, with `profileNames` (or `devices`, a list of `{vendorID, deviceID}`), the entry's `count` and, for a vGPU, its `enableUVM` policy. A zone device goes only to the first class entry that matches it, so `[{profileName: nvidia-a100-80c, count: {max: 1}}, {profileName: "nvidia-a100-*"}]` resolves to `[{profileNames: [nvidia-a100-80c], count: {max: 1}}, {profileNames: [nvidia-a100-40c]}]`. A class with no `allowed` list resolves to one entry with every zone device it does not deny. An entry that matches no zone device is dropped without a condition, unless its `count.min` is above 0, which no VM can meet in the zone: then, as when the list's `count.min` is above 0 and no device is available, the section is not compliant. The spec matcher may later take a list of names (for example `profileNames`), so that an admin can write a shared count over concrete devices; the status types would then become the spec types. **Every field a VM can set is shown** (decided 2026-12-29, replacing the rule that omitted open fields). A field the class does not list is omitted with `unlistedFieldPolicy: Deny`, because a VM cannot set it. With `Allow` it is shown with the limits of the zone, for example `cpu: {max: 64}`, and as `{}` when the zone has no limit for it. The same is true for each field inside a section, and for a range that the class lists with no bounds. So a missing field always means that a VM cannot set it, or that it is not compliant, and a merge does not need the `unlistedFieldPolicy` of each class. Before, a merge took the limit of the other classes for a field that an `Allow` class leaves open. The cost is a longer status for `Allow` classes. **`hardware.version` is an exception (decided 2026-12-28)**: it is shown even when the class does not list it, because the other limits come from the options of these versions. With `Allow` it is `{default, max}`, the zone's default and maximum versions; with `Deny` it is the zone's default version only (`min`, `default` and `max` are equal). When the zone's versions are not known, it is `{}` with `Allow` and omitted with `Deny`. Without this, a namespace inventory would show the limits of one class next to the versions of another, for example 768 vCPUs with a maximum version of 20. **Non-compliant sections.** When a section cannot be resolved to a valid policy, for example when a parent bound excludes the class default (parent `cpu.max` 5, class `cpu.default` 8), the section is omitted and the inventory's `VirtualMachineClassCompatible` is `False` with the reason `NotCompliant`, naming the section. The status never keeps an earlier value for an omitted section: status is the latest observation, and a kept value would show bounds that no longer apply. **Size limits.** The reused types carry their CEL rules into the status. An inventory has one zone, so these rules are not inside a list of zones and the number of zones has no limit (revised 2026-12-29). The resolved `allowed` lists have `maxItems: 256`, because a rule inside an unbounded list is charged at the largest possible list. The `allowed` list of an enum has the same limit and is a `listType=set`: the API server then rejects duplicates with no CEL rule, whose cost grows with the square of the list size. Never pool totals. The controller skips the write when the computed inventory is unchanged, so one environment-browser event does not rewrite every object. See research.md, Finding 18. |

**Zones of a class** (decided 2026-12-29). A class has the zones in its `spec.zones`, or every zone when that is unset.

- A system class has an inventory only for its zones. The inventory of a zone that leaves the list is deleted.
- The classes of a namespace share its inventories, so there is one for each zone of the namespace, whatever zones a class lists. A class that does not list the zone is left out of the merge, of `status.classNames` and of the labels.
- The class conditions look only at the zones of the class. A zone that the class lists, but that its namespace or its system class does not have, makes the class `Ready=False` with the reason `ZonesNotReady`. A copy that lists no zones has every zone of its namespace, so it is also `Ready=False` when its system class lists fewer.

```yaml
# Classes of a namespace with zone-a and zone-b
small: {zones: [zone-a], cpu: {max: 8}}
large: {cpu: {max: 4}}
# Merged inventories
zone-a: {classNames: [large, small], cpu: {max: 8}}
zone-b: {classNames: [large], cpu: {max: 4}}
```

There are no reasons of their own for a zone outside the namespace or the class. The namespace has no inventory for the first one, and an inventory covers several classes, so one reason cannot describe the second one.

**Counts that cannot be met** (decided 2026-12-28). A list whose `count.min` is higher than what the zone permits is omitted and reported as `NotCompliant`. For `pnumaNodeAffinity`, whose values are unique, the limit is the number of permitted nodes. For the device lists it is the sum of `count.max` of the `allowed` entries that match a device of the zone, and there is none when such an entry has no `max`. `ConfigTarget` lists the kinds of devices in a zone, not how many there are, so the number of devices is not checked.

**Merge rules** for the inventory of a user namespace. A class takes part only when its stored result exists and is ready. The `Ready` message names the others, and the merge runs again when a result changes. The merge of one class has the limits of the class as is.

- **Ranges and counts**: the smallest `min` and the largest `max`. A bound that is unset in one class is unset in the merge.
- **Defaults**: shown only when every class that is available in the zone has the same default, booleans included (decided 2026-12-30, replacing `true` when any class has `true`, and ignoring a class without the field). A class that does not have the field, or has no default for it, counts as different, because a VM of that class does not get the default. A client that needs the default of one of several different classes reads that class.
- **Booleans**: the value is fixed only when every class that is available in the zone fixes the same one. Otherwise `allowOverride` is `true`, or unset when no class sets it.
- **`allowed` lists**: the union. Unset in one class, which permits any value, is unset in the merge. A union with more than 256 items, the schema limit, is also unset.
- **`denied` lists** (`pnumaNodeAffinity`): only what no class permits, because a class denies it or has an `allowed` list without it. When every class has an `allowed` list, such a value is left out of the union and there is no `denied` list.
- **Requirements to set a field**: `count.min` of a list (and of its `allowed` entries) and `required: true` of an enum are kept only when every class available in the zone has the field. A VM of a class whose inventory does not have the field leaves it unset. This is for `vGPUs`, `dynamicDirectPathIODevices`, `network.interfaces`, `pnumaNodeAffinity`, `latencySensitivity` and `reservedProfileName` (decided 2026-12-28). `required` is `true` only when every class requires a value.
- **Devices**: each device is in one `allowed` entry, with a `count` merged as a range from the entries that permit it. An entry keeps `count.min` only when every class has an entry with the same devices. `enableUVM` is merged as a boolean, and an entry with no policy counts as open. A result with more than 256 entries, the schema limit, is unset.
- **Lists that permit nothing**: a class with `allowed: []` in the zone permits no item, the same as a class without the field. Its `count` is left out of the merge, because an unset `max` there does not mean that a VM can have any number of items.
- **Fields that only have a default** (`bootOptions`, three fields of `advanced` and `hardware.instanceStorage`): the rule for defaults above.
- Other than that, a field that is not in the inventory of a class does not change the result for the other classes, because a VM of that class cannot set it. An `Allow` class has every field in its inventory, so its open fields are open in the merge: `cpu: {min: 1, default: 2, max: 8}` and `cpu: {max: 64}` merge to `cpu: {max: 64}`.

The merge can include values that no single class permits. For example, classes with `cpu` 2 to 4 and 8 to 16 merge to 2 to 16, and a VM with 6 CPUs fits neither. The inventory is display only for this reason: a VM is always checked against the class it names.

**The rules that require a default are in the class webhook.** A merged range can have bounds and no `default`, so the CEL rules "a bounded range requires a default" (`ResourceQuantityRange`, `IntRange`, `CPUFrequencyRange`), "a non-empty `allowed` requires a default" (`EnumPolicy`, `latencySensitivity`) and "`vnumaNodeCount` requires `coresPerSocket`" moved from the shared types to the class validating webhook. An update that does not change such a field is admitted. The same rules on `BoolPolicy` and `StringPolicy` stay in CEL, because no merged value can break them. `VirtualMachineClassInstance` has no webhook, so it no longer has the moved rules; the class controller writes it from a class that was validated.

**Known limits.**

- A `ConfigTarget` object exists only for the clusters of zones that at least one namespace uses. What a VM can get in a zone that no namespace uses is not known, so its system inventories report `Ready=Unknown`, and so does the system class (decided 2026-12-30). It stays `Unknown` until a namespace uses the zone. Before, both were `False`, which looks like a failure of the class.
- `Zone.spec.allowedClusterComputeResourceMoIDs` can restrict the clusters of a zone for a namespace. VM Operator does not read it, so the inventory shows the limits of the full zone.
- The class conditions arrive a short time after a change, because the class waits for the inventory controller.

**Hardware version options** (decided 2026-12-21, T201c). A zone's resolved policy is also limited by the `VirtualMachineConfigOptions` object of the hardware versions a VM of the class can get there, read by name (`vmx-N`, with a leading zero below 10, as vSphere writes it: `vmx-09`). Three versions are used, because the options grow with the version:

- The lowest version, the class `hardware.version.min`, sets the range minimums.
- The highest version, the lower of the class `hardware.version.max` and the zone's smallest `maxHardwareVersion`, sets the range maximums and fixes a boolean the version does not support to `false`.
- The default version, the class `hardware.version.default` or else the zone's smallest `defaultHardwareVersion`, is the one a VM that sets nothing gets. The class defaults must fit its options, or the zone is `NotCompliant`, but the ranges are not narrowed by it.

A `Deny` class that does not list `hardware.version` gives a VM no version of its own, so all three are the default version. A version that is unknown, or whose object does not exist, sets no limit. The options bound `cpu`, `memory`, `cpuAdvanced.topology` (only the max, because 0 means auto) and the `cpuAdvanced` nested hardware virtualization and performance counter booleans. Guest options are not used, because the class has no guest ID (T201j); the VM check (T200) applies them with the VM's guest ID and its own hardware version. Example, with vmx-20 allowing 256 vCPUs and vmx-22 allowing 768:

```yaml
spec:
  hardware:
    version: {min: 19, default: 20, max: 22}
  cpu: {min: 1, default: 512, max: 1024}
---
# The inventory of the class in the zone.
status:
  cpu: {min: 1, default: 512, max: 768}  # max from vmx-22
  conditions:
  - type: VirtualMachineClassCompatible
    status: "False"
    reason: NotCompliant
    message: "cpu: default 512 is above the maximum 256 at hardware version 20; cpu: max 1024 narrowed to 768"
```

### Conditions

One error condition and one compatibility condition, with the same keys on the VM and the class (decided 2026-12-09). The class matches `VirtualMachine`: prefixed condition types (the VM has no plain `Ready`; it uses `VirtualMachineClassReady`, `VirtualMachineImageReady` and so on), and the same keys on the objects that report them (revised 2026-12-28: the class reports `VirtualMachineClassCompatible` for all of its zones, and each `VirtualMachineClassInventory` reports it for its zone).

| Object | `VirtualMachineClassReady` | `VirtualMachineClassCompatible` |
|---|---|---|
| VM `status.conditions` | Existing: the class can't be read at reconcile. Its reasons stay as they ship today (`NotFound`, `Forbidden`, `Invalid`, `InternalError`, `GetError`). | Replaces the earlier `ClassCompliant`: whether the VM's spec and applied configuration fit its class. `False` when a field is out of bounds, when the class is deleted, and for a privileged VM without a class. Informational. |
| Class `status.conditions` | `True` when the class can be evaluated and is available in every zone it covers. `False` when the class can't be evaluated (for example its parent is missing, Milestone 2), or when at least one zone does not have the class. The message names the zones. A class with `spec.zones: []` has no zones to report; its `Ready` is `False` with the reason `ZonesNotReady`, as for a class in a namespace with no zones. It does not report whether the class fits a zone. `True` for a top class that is available in every zone. `Unknown` when at least one zone has no result yet and no zone is known to be unavailable (decided 2026-12-30): `False` wins over `Unknown`, because the missing results cannot change it. | `True` when the class is compatible in every zone that is ready (revised 2026-12-28). `False` when it is not in at least one; the message names each such zone with its cause. `NotCompliant` wins over `ExceedsLimits`. Not reported when no zone is ready. |
| `VirtualMachineClassInventory` of one class, `status.conditions` | The class is available in the zone: `False` when the zone is known to have no resources for the class: it has no cluster, or one of its clusters is gone. `Unknown` when a cluster has no `ConfigTarget` or it was never populated, and no cluster is gone (decided 2026-12-30). A populated `ConfigTarget` that fails to refresh keeps being used, so a transient error doesn't clear the zone. When it is `False` or `Unknown`, `VirtualMachineClassCompatible` is not reported for that zone, because there is nothing to check. | What the class asks for is what a VM gets in this zone: everything the class says can be delivered there, within its parent (Milestone 2). `False` when any part can't be, for whatever reason: a `default` device the zone lacks, `hardware.version` above the zone's maximum, a size or reservation default above host capacity (including `requests.cpuFrequency` > `cpu` × the zone's minimum host MHz), or a bound that exceeds the parent's and is clamped (`ExceedsLimits`). Reason `NotCompliant` when a section of the zone's resolved policy is not valid and is omitted ("`VirtualMachineClassInventory`"). |
| Merged `VirtualMachineClassInventory` `status.conditions` | At least one class is available in the zone. The message names the classes that are not, and the ones with no result yet. `Unknown` when no class is available and at least one has no result yet (decided 2026-12-30). | `True` when every class that is available in the zone is compatible there (revised 2026-12-29). `False` when at least one is not; the message names each such class with its cause. `NotCompliant` wins over `ExceedsLimits`. Not reported when no class is available. |

`Compatible` is the latest observation, not a record of admission. The class webhook accepts a class that is valid when it is written. Later changes, such as a narrowed parent or a zone that loses a device, can make the resolved policy differ from the class, and the condition then turns `False`. It turns `True` again when the difference goes away. `Compatible=False` does not mean the zone's sections are invalid: a section clamped to the parent or the zone still shows the clamped limits.

`VirtualMachineClassReady` means availability at both levels, so it is not a summary of `VirtualMachineClassCompatible`: a zone can be `Ready=True` and `Compatible=False`, and the class `Ready` can be `True` while a zone's `Compatible` is `False`. At the class level, `Ready` summarizes the availability of the zones, not their compatibility. A consumer that needs to know where the class is deliverable as written reads the conditions of the inventories, or the message of the class `Compatible` in its own namespace.

`VirtualMachineClassConfigurationSynced` stays on the VM for apply progress. `VirtualMachineClassReady` is the class's Ready condition required by the constitution; there is no separate plain `Ready`. All class conditions are display only: admission and placement never read them.

**Messages do not name the infrastructure.** Tenants read class status, so condition messages carry limits and field paths but never hosts, clusters or `ConfigTarget` objects. The controller logs those details. **Reasons are not an enum.** Reasons and messages are informational and may change; consumers must key off the condition type and status, never the reason or message string. When several causes apply, the condition carries one reason and the message lists every failing field. A zone's `VirtualMachineClassCompatible=False` has one of two reasons (decided 2026-12-16): `NotCompliant` when at least one section can't be resolved to a valid policy and is omitted, and `ExceedsLimits` when every section is valid but at least one is narrower than the class asks, by the zone's hardware or by the parent; `NotCompliant` wins when both apply. Examples:

| Condition | Example reason | Example message |
|---|---|---|
| `VirtualMachineClassReady` (zone) | `ResourcesNotAvailable` | `the zone has no resources`, or `some of the zone's resources do not exist anymore` |
| `VirtualMachineClassReady=Unknown` (zone) | `NotEvaluated` | `there is no hardware data for the zone yet` |
| `VirtualMachineClassReady` (class) | `EvaluationFailed` | `the class cannot be evaluated, retrying` |
| `VirtualMachineClassReady` (class) | `ZonesNotReady` | `the class is not available in zones: zone-c` |
| `VirtualMachineClassReady=Unknown` (class) | `NotEvaluated` | `waiting for the result in zones: zone-b` |
| `VirtualMachineClassReady` (class) | `NotEvaluated` | `the class is not evaluated yet, or it does not exist in the system namespace` |
| `VirtualMachineClassReady=Unknown` (merged inventory) | `NotEvaluated` | `waiting for the result of classes: large` |
| `VirtualMachineClassReady` (merged inventory) | `NoClassAvailable` | `no class is available in the zone` |
| `VirtualMachineClassCompatible` (class) | `ExceedsLimits` | `zone-2: cpu: max 128 narrowed to 64` |
| `VirtualMachineClassCompatible` (merged inventory) | `ExceedsLimits` | `large: cpu: max 128 narrowed to 64` |
| `VirtualMachineClassReady` (class) | `ParentNotFound` | `parent class "gold" not found in vmware-system-vmop` (Milestone 2) |
| `VirtualMachineClassCompatible` (zone) | `NotCompliant` | `hardware.vGPUs: default profile "nvidia-a100-80c" is not available in zone "zone-b"; resources.requests.cpuFrequency: default 40GHz is above 19200MHz` |
| `VirtualMachineClassCompatible` (zone) | `ExceedsLimits` | `hardware.version.max: 23 narrowed to the zone maximum 21; cpu.max: 16 narrowed to the parent's 8` |
| `VirtualMachineClassCompatible` (VM) | `OutOfBounds` | `spec.cpu: 32 is outside 1..16; spec.memory: 128Gi is above 64Gi` |
| `VirtualMachineClassCompatible` (VM) | `ClassNotFound` | `class "large" not found` |
| `VirtualMachineClassCompatible` (VM) | `NoClass` | `the VM has no class` |

## `VirtualMachine`

| Field | Rules |
|---|---|
| `spec.class` | Optional reference to a `VirtualMachineClassInstance`, as today; with the immutable VM classes capability, a same-class resize sets it to the class's new active instance (T122). |
| `conditions[VirtualMachineClassReady]` | As today: `False` with reason `NotFound`, `Forbidden`, `Invalid`, `InternalError` or `GetError` when the reconcile can't read the class; a create with a missing class is admitted and fails here ("Missing class"). |
| `spec.className` | Required, as today; only privileged accounts can create or leave a VM without one (import, restore, failover; `VMImportNewNet`). Changing it is allowed where resize is allowed today and rewrites the resize fields ("Class change"). |
| `spec.cpu`, `spec.memory`, `spec.resources.{requests,limits}` | Same units and relation rules as the class ("Size, requests and limits", "CPU frequency"). `spec.resources.size.{cpu,memory}` moves to `spec.cpu` and `spec.memory`, the class paths (T108f). A limit of 0 is rejected, as on the class (T108g, T101h: vpxd rejects it). `requests.cpuFrequency` and `limits.cpuFrequency` become `CPUFrequency` strings with a required `MHz` or `GHz` unit, replacing main's `resource.Quantity` and its CEL rule against the `m` suffix (T103m); a bare integer is rejected. A VM with no class CPU or memory default must set `spec.cpu` and `spec.memory`; omitting them is rejected at create. |
| `spec.reservedProfileName` | Optional string (`*string` in Go): nil is omitted; a pointer to `""` explicitly selects no profile. Schema: MaxLength 253 and a pattern that accepts a DNS-1123 subdomain or the empty string. The webhook rejects a set value on create and on a changing update with "not supported yet" (removed when implemented) and "requires the VMServiceClasslessVM capability" (permanent). Filled by the mutation webhook from the class's `reservedProfileName.default`, like any other default; explicit `""` = no profile. Must be in `allowed`. Can't change from one set value to another while the VM is powered on; vm-operator may set it from unset (schema upgrade). When set, the VM's CPU count, CPU reservation and limit, memory reservation and limit, and passthrough devices (one item per device, counted by profile name for vGPUs and by vendor and device ID for DirectPath I/O) must equal the profile's; overhead is not compared. vm-operator writes the vCenter profile ID from this field and removes it when the field is empty. |
| `conditions[VirtualMachineClassCompatible]` | `True` when the VM's spec and observed configuration fit its class in its zone; `False` otherwise, naming the fields, including when the class is deleted and for a privileged VM without a class. At admission, a VM whose class is missing on update is treated as non-compliant ("Missing class"). Informational only: nothing is withheld. The condition and its reasons ship with T500 (vmop-4335), not the vmop-4317 API PR. |
| `conditions[VirtualMachineClassConfigurationSynced]` | As today: `False` with `ClassNameChanged` or `SameClassResize` until the rewritten fields are applied. [NEEDS CLARIFICATION: the reason for an edit within bounds (T039).] |
| `spec.resources.shares.{cpu,memory}` | `{level, value}`; `value` only with `level: Custom` (CEL). The provider writes them to `CpuAllocation.Shares` and `MemoryAllocation.Shares`; with no value, `Normal`, as today (replacing the hard-coded `Normal`). |
| `spec.hardware.{vGPUs,dynamicDirectPathIODevices}` | Per-type device lists (device groups (not in this version; see model.md, Not in this version)) (see "Devices"): `+listType=map` keyed by `name`; `name` is required and is a DNS-1123 label (MaxLength 63, `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`); vGPU `profileName` is required (MinLength 1); the other fields are optional and `customLabel` is unconstrained; no `count`. The validating webhook rejects non-empty lists on create and on a changing update with "not supported yet" (removed when implemented) and "requires the VMServiceClasslessVM capability" (permanent). The Go and CRD schema carry `name` plus `type` (optional, enum `Nvidia`, defaulted to `Nvidia` by the API server, matching `status.hardware.vGPUs[].type`), `profileName` and `enableUVM` (vGPU; tagged `pciPassthru%d.cfg.enable_uvm`, power-off) or `vendorID`, `deviceID` and `customLabel` (DirectPath I/O); `unitNumber`, `advancedProperties` (vmop-4503) and the 128-device cap wait for T020. Count limits live only on the class lists. |
| `spec.network.interfaces[]` | Unchanged; bounded by the class's `network.interfaces` (see "Network interfaces"). |
| observed status fields | firmware, change block tracking. The observed DirectPath I/O device list is deferred (T020). CPU `reservationLockedToMax` and NUMA fixed auto-affinity are added with the vmx-23 fields below. |
| `status.hardware.firmware` | Observed `bios` or `efi`; omitted until observed. |
| `status.changeBlockTracking` | Existing optional boolean, reused. |

The VM API foundation (T108) adds schema and conversion support. These definitions are present independently of the capability; runtime behavior remains gated in its implementing stories. vmop-4335 (T500) adds the `VirtualMachineClassCompatible` condition and populates it and the observed status fields. The `hardware.{vGPUs,dynamicDirectPathIODevices}` lists survive the same way. VM fields without an older-version home survive v1alpha1–v1alpha5 round trips in the conversion annotation, including explicit empty profile selections and false observed booleans.

**vmx-23 fields.** CPU `reservationLockedToMax` and NUMA fixed auto-affinity (`cpuAdvanced.numaFixedAutoAffinityEnabled`) are requested for release 9.2 but exist in vSphere only from hardware version vmx-23. Each is a VM spec field, a `BoolPolicy` at the same class path, and an observed status field, available only when the hardware version is vmx-23 or later. Tracked separately (vmop-4428) and not part of the rest of the VM API. The CPU lock path is `cpuAdvanced.reservationLockedToMax`, mirroring `memoryAdvanced.reservationLockedToMax` (decided 2026-12-07). [NEEDS CLARIFICATION: the environment-browser capability names in 9.2.]

### Defaults, edits and checks

- **Create.** The mutation webhook writes the class's defaults into every field the VM leaves unset; then the VM is checked against its class in its zone.
- **Update.** The VM may change a field within its class's bounds. Day-2 rule: the derived allow list (decided 2026-12-09): a change to a non-compliant VM is allowed when every path it changes has no counterpart in the class schema, using the same path pairing that T308's schema test enforces (for example volumes, power state and modes, metadata, bootstrap and the CD-ROM; model.md, "Per-VM inputs the class doesn't bound"); any other spec change requires the whole VM to comply with its class when the change is saved, listing every non-compliant field. This whole-VM check replaces the earlier field groups (T036, dropped 2026-12-08). A non-compliant VM, including one whose class is deleted or missing at admission and a privileged VM without a class, can change only the allow-listed fields. A class change (or setting a class on a VM without one) validates the whole VM against the new class; `VirtualMachineClassCompatible` is reported in status regardless.
- **Missing class.** On create or update with the class present, the VM is validated against it. On create with the class missing (or not yet cached), the VM is admitted and the reconcile fails immediately with `VirtualMachineClassReady=False` (reason `NotFound`; T046). On update with the class missing, the VM is treated as non-compliant: only the allow-listed fields may change. A class change is validated against the new class; if the new class is missing or not yet cached it can't be validated, so the change is rejected and can be retried once the class is available. This differs from create, which stays backward compatible, because a class change has a safe retry (decided 2026-12-09).
- **Class change.** When `spec.className` changes, the VM reconciler writes the new class's values for the resize fields into the VM spec when it applies the resize, as main's `SyncClassSizeAndAllocationToSpec` (`pkg/util/vmopv1/resize_class_sync.go`, #1644) does today (T043, decided 2026-12-07). The resize fields:
  - `cpu` and `memory`: written from the new class's `default` when it has one; when the new class has no default (`{}` or unset), the VM keeps its current value, because both are required on the VM.
  - `resources.{requests,limits,shares}.{cpu,memory}`: written from the new class, and reset to the vSphere default (no reservation, unlimited, `Normal`) when the new class sets none of them for that resource, as in the 9.1 release (research.md, Finding 14). When the new class sets a limit but no request, the VM's reservation is left unchanged, as in 9.1 (`pkg/util/resize/configspec.go` skips a nil member).
  - `memoryAdvanced.reservationLockedToMax`: written from the new class, and reset to `false` when the new class doesn't set it, because the lock is part of the memory reservation. This differs from 9.1, whose CPU and memory resize never writes the lock (approved 2026-12-07; spec.md, "Divergences from 9.1"). The vmx-23 CPU lock, `cpuAdvanced.reservationLockedToMax`, follows the same rule (vmop-4428).
  - The class change wins: a resize field that the same update also changes is overwritten with the new class's value (approved 2026-12-07).

  Admission validates the VM as it will be after the rewrite: a kept `cpu` or `memory` outside the new class's bounds, or a kept reservation above the new class's limit (US1.7), is rejected, naming the field. `spec.reservedProfileName` is not written by a class change (as in 9.1, the profile is set at create); a profile the new class doesn't allow is rejected by the whole-VM check until the user fixes it in the same update. Every other VM field is untouched by the class change; the whole VM spec is validated against the new class, and an incompatible spec is rejected with an error. The new class's other defaults are not added. A class change to a class that is missing or not yet cached at admission is rejected, because the whole-VM check against the new class can't run ("Missing class"; T046).
- **Same-class resize.** As in the 9.1 release, an edit of a class reaches a VM only when the VM has the `vmoperator.vmware.com/same-vm-class-resize` annotation, and the VM then follows every later edit of the class for as long as it has the annotation (`ResizeNeeded`, `pkg/util/vmopv1/resize.go`); the reconciler keeps reading the class to decide the resize (T401). The keep-if-no-default rule of the class change applies: an edit that removes the memory default keeps the VM's memory. With the immutable VM classes capability on, a same-class resize sets `spec.class` to the class's new active instance instead (T122). For an annotated VM, the reconciler writes the resize fields into the VM spec on each class edit, by the class-change rules above (T043, decided 2026-12-07).
- **Who wins between the VM spec and the class** (confirmed 2026-12-10 against main's `ResizeNeeded`). The class overwrites VM spec values only when a resize is triggered: a `className` change, or, with the annotation, adding it and each later class edit (a new class generation). Without the annotation, a class edit never triggers one, so a VM's own edits within its bounds always win and stay. With the annotation, a VM edit between class edits also stays, until the next class edit rewrites the resize fields from the class; fields outside the resize set are never rewritten. A VM that wants to keep its own size removes the annotation.
- **Apply.** The VM spec is the intended state and the status what the platform has applied. vm-operator applies the rewritten fields as it applies a resize today, and reports `VirtualMachineClassConfigurationSynced=False` until then. A controller writes VM spec in two places only, both recorded deviations from "controllers modify status only" (plan.md, "Complexity tracking"): the schema upgrade, and the resize fields on a class change or an annotated class edit (T043).
- **Upgrade.** The schema upgrade fills the new VM fields from vSphere once per VM, as the telco backfill does today (research.md, Finding 12); a VM with a pending class change gets the resize fields from its class instead.

## Reserved capacity

A reserved profile is a platform object that holds one VM shape: vCPU count, CPU reservation and limit (equal), memory reservation and limit (equal), and passthrough device profiles. The platform places slots of a profile on hosts, gives a powered-on VM that names the profile a free slot, and takes it back at power-off. vm-operator never enforces slot counts.

- `VirtualMachineReservedProfile` is not a vm-operator API type. It is published by the provider with each profile's shape and per-zone counts, backfilled for existing allocations before the capability is enabled (spec, "Provider contract"). vm-operator only reads it (read RBAC), as it reads the environment-browser objects. A profile name that doesn't resolve is a clear admission failure, with no fallback.
- A class that lists profiles: the class's default configuration must match its default profile, and every allowed profile must fit within the class's resource and device policy; listing a profile does not fix the class's bounds.
- A VM with a selected profile must match the profile's shape after defaulting, including a privileged VM without a class. A resize past the profile is rejected at admission.
- A VM with a selected profile can't set `cpuAdvanced.reservationLockedToMax: true`, and a class that lists profiles can't default it to `true`: a profile's CPU reservation is an absolute MHz value equal to its limit, while the lock lets vCenter compute the reservation from the host.
- Class edits through v1alpha6 are rejected only when they change an allocated profile's shape or make the class's default VM invalid for it. The provider's older class API keeps today's block on update and delete while capacity is assigned.

## Conversion

Rule: a converted class lets a VM do exactly what it could do before. A value the class sets is fixed to that value, unless a v1alpha5 VM could already set the field; a field a v1alpha5 VM could set while naming a class is listed as open (`{}`), with the class's value as its default when the class has one.

| From v1alpha5 | To v1alpha6 |
|---|---|
| (none) | `unlistedFieldPolicy: Deny` |
| scalar field `v` | `{min: v, max: v, default: v}` |
| `hardware.{cpus,memory}` | `cpu`, `memory` |
| `configSpec.version: vmx-N` | `hardware.version: {default: N}`; no version: `hardware.version: {}` |
| `configSpec` CPU and memory allocation shares | `resources.shares.{cpu,memory}`: `Normal` for a resource that `policies.resources` sets, as today; otherwise the `configSpec` shares (T027) |
| `configSpec.cpuAllocation` and `memoryAllocation` reservation and limit | `resources.requests` and `resources.limits` (CPU as `"<n>MHz"`, memory in bytes), cleared from `configSpec`, with today's precedence: `policies.resources` wins over `configSpec` for a resource it sets (T023, T103f). The precedence details (limit-only classes, zero limits, `expandableReservation`, `overheadLimit`) are decided in "Allocation move rules" below. |
| `policies.resources.{requests,limits}` | `resources.{requests,limits}`, fixed; a zero request or limit converts to unset and a `-1` limit to `{}`. CPU is in cores in v1alpha5 and a `CPUFrequency` in v1alpha6. Decided 2026-12-16 (T022, T106e, vmop-4575): a conversion must be pure, so it never reads the minimum host CPU MHz. Converting a legacy `policies.resources` CPU in cores to v1alpha6 records the cores, and the MHz basis if one is known, in the `vmoperator.vmware.com/class-legacy-cpu` annotation (JSON: requests and limits, each with `cores` and `mhz`) and leaves `cpuFrequency` unset. The class mutating webhook then sets `cpuFrequency` to `ceil(cores × minimum host CPU MHz)` and records the basis MHz in the annotation. The minimum is the lowest non-zero `minHostCPUMHz` across the `ConfigTarget` resources when the classless VM capability is on, and the provider's cached minimum (infra node controller) when it is off; if neither is known, the class stays unset and the webhook leaves it without the zone backfill stamp, which it sets only when every zone-dependent default is resolved; the class controller later writes the class again with a patch that changes nothing but the resource version once zone data is available, in either mode, so the webhook runs again (see spec.md, "A class that isn't ready"). The infra node controller is not registered when the capability is on. Down-conversion returns the original cores when `cpuFrequency` is unset or still equals the rounded-up product, and otherwise divides by the recorded MHz. An older writer that sets different cores replaces the recorded cores on that side and unsets that frequency, so the webhook resolves it again. A legacy `-1` limit converts to an empty range (unlimited). The class controller copies the annotation onto the class instance. A `configSpec` allocation is already MHz and converts directly. |
| `configSpec` path that has a typed field | that typed field, fixed to its value, and removed from `configSpec` ("Typed or raw, never both"); a value that fails the typed field's validation stays raw; the paths that stay raw are the named exceptions, the per-position NIC cards (T024) and `exposeVnumaOnCpuHotadd`, and any value that fails the typed field's validation |
| `hardware.devices` and `configSpec.deviceChange` vGPU and DDPIO entries | the device list's `default`, fixed: `count` min and max are the number of default devices, and `allowed` has one entry per distinct profile name (vGPU, escaped so it matches exactly) or vendorID and deviceID pair (DirectPath I/O; the custom label is not a key), each with `count` fixed to the number of default devices that share it, because the first matching entry applies to a device. No v1alpha5 VM had a device list, so the class was the only source of devices; once VM device lists ship (T108a), a VM of a converted class still cannot add or change them. An empty list has no policy. An older writer that changes the list gets a policy fixed to its new list; a policy someone customized through v1alpha6 keeps its count and `allowed` as before |
| `configSpec.extraConfig` keys | `advanced.extraConfig.default`, with `allowed` entries that fix each key's value |
| a VM field a v1alpha5 VM can set and the class can bound (for example `bootOptions.firmware`, `network.interfaces`, `minHardwareVersion` through `hardware.version`) | `{}`, or `{default: v}` when the class sets `v`. The list is derived by a schema test, not maintained by hand (T035) |
| (none) | `externalID` = `metadata.name`; `name` = `metadata.name`; `zones` unset (a migrated class has the same id and name, because `metadata.name` doesn't change) |
| `reservedProfileID: X` | `reservedProfileName: {default: X, allowed: [X], required: true}` |
| `reservedSlots` | `reservedSlots`, unchanged, including zero |

**Allocation move rules.** Conversion keeps today's wholesale, per-resource precedence (CPU and memory are independent):

- If `policies.resources` sets any non-zero request or limit for a resource, the `configSpec` allocation for that resource is dropped and replaced: shares `Normal`, the reservation (nil if only a limit is set) and the limit (`-1` if none). A mixed case (`policies.resources` request, `configSpec` limit) therefore drops the `configSpec` limit and shares, as 9.1 does; it is not merged field by field.
- Otherwise the `configSpec` allocation is promoted into the typed fields, with nil members filled (reservation 0, limit `-1`, shares `Normal`).
- Cases where the move would change the resulting `ConfigSpec`, each needing a decision:
  - `limit: 0` in `configSpec`: vCenter 9.2 rejects a limit of 0 on a VM create or reconfigure (T101h, tested 2026-12-11; 9.1 was not tested), so a class that carries one could not realize a VM, and a typed 0 is invalid (the class CEL rejects it, T103n). Conversion therefore does not promote a `configSpec` limit of 0 to a typed value; T103r decides whether it drops it or leaves it raw. A `policies.resources` zero limit converts to unset, because 9.1 treats it as unset. The request-not-above-limit rule still applies.
  - `expandableReservation` and `overheadLimit` have no typed counterpart, so they stay raw in `configSpec.cpuAllocation` and `memoryAllocation` (decided). That is not a typed-or-raw conflict, because the rule only covers fields that have a typed counterpart; the schema test and the class webhook check leaf paths inside the allocations, not the whole struct. 9.1 sends them whenever `policies.resources` doesn't set that resource (it fills only the nil members of the `configSpec` allocation), so the provider overlays them on the typed values; when `policies.resources` sets the resource, 9.1 replaces the whole allocation and drops them, so conversion drops them too. govmomi says `expandableReservation` is invalid for VMs and vCenter throws if `overheadLimit` is set; a VM-captured class carries `expandableReservation: false`. The class webhook rejects a set `overheadLimit` on a v1alpha6 write (ratcheted: only when the field changes), because no working 9.1 class has it. How vCenter treats `expandableReservation: true` is unverified.
  - Custom shares (decided): conversion writes `level: Custom` and `value: N` together or neither, and a count that comes with a `normal`, `low` or `high` level (vCenter exports `{shares: 1000, level: normal}`) is dropped. `value` follows `level` (T021, decided 2026-12-09): `value.default` only when `level.default` is `Custom`, and `value` bounds apply only when the VM picks `Custom`.
  - A `configSpec` reservation above its limit, which 9.1 accepted, fails the typed CEL and the class webhook on the class's next write. Request above limit is invalid (decided), as in 9.1: the 9.1 class webhook rejects it for `policies.resources` (`isRequestLimitValid`, create only), and `ResourceAllocationInfo` documents that a configured limit "must be greater than or equal to the reservation", so a legacy `configSpec` allocation with a reservation above its limit was already invalid. Conversion keeps the values as written and never fails; the class rules ratchet, so an existing class is rejected only when a write changes the fields they check.
  - Legacy `policies.resources` CPU in cores is recorded in the `class-legacy-cpu` annotation and resolved to `cpuFrequency` by the class mutating webhook (T022, T106e, decided 2026-12-16); `configSpec` MHz converts directly.
- Down-conversion renders the typed values back into `configSpec` and keeps the 9.1 precedence for older readers (T025).

`reservedProfileID` is removed in v1alpha6 and exists only in v1alpha5 and older. Back to v1alpha5, `reservedProfileID` = `reservedProfileName.default`. Up again, if `reservedProfileID` differs from the default stored in the conversion annotation (an older-API writer changed it), the field is reset to `{default: Y, allowed: [Y], required: true}`; otherwise it is restored from the annotation.

Fields with no v1alpha5 home round-trip through the conversion annotation.

## Class hierarchy (Milestone 2)

In this release, gated by `supports_vm_service_classless_vm` like the rest of this spec; there is no separate Milestone 2 capability (decided 2026-12-09). With the capability off, the class webhook rejects `parentClassRefs`. Carried over from the old Design §8 (WIKI page 3118085463), without `governs` and `existingVMs` (removed 2026-11-25) and without the same-namespace rule, which is replaced by resolving the parent in `vmware-system-vmop`.

**Shape.**

- `spec.parentClassRefs` is a list of `{name}` structs, not strings, so an entry can gain a field later without a breaking change.
- One parent. The cap of one entry is enforced by the class validating webhook, not by the schema, so it can be lifted later with no API change. Two parents that disagree on a field would need a merge rule, which the design rejects.

**Resolution.**

- The parent is resolved in `vmware-system-vmop`, also for a namespace copy of the child, so the parent doesn't have to be copied into the namespace.
- The walk is live and per field, with no depth limit: C → B → A is a chain of single-entry lists. It is never cached in status; a status mirror, if added, is display only, like every other class status.
- The class webhook rejects cycles: walking the chain from the class being written must never revisit it.
- **Evaluated policy.** Each class has an evaluated policy: for a top class, its own policy within what the environment browser reports; for a child, its own policy within its parent's evaluated policy. A child is checked against its parent's evaluated policy in the same way a top class is checked against the environment-browser data.
- **Finite domains.** For fields whose environment-browser domain is a finite list (vGPU profiles, DirectPath I/O devices), the child's globs are matched against the concrete evaluated list of the parent: a child entry is within its parent when every item it matches in that list is allowed by the parent.
- **Keys with no finite list (decided 2026-12-09).** extraConfig keys have no finite list, so there is no full pattern check on a child write. At VM admission the evaluated policy applies: a VM of a child can't get a key the parent denies, even if the child allows it. On a child write, the class webhook warns, and doesn't reject, when a child `allowed` pattern is literally matched by a parent `denied` pattern. The class status does not carry `denied`; the parent's `denied` patterns apply only through the evaluated policy at admission.
- **Unlisted fields.** A field the child doesn't list follows the child's `unlistedFieldPolicy`: with `Deny` the field is closed for VMs of the child; with `Allow` it follows the parent's evaluated policy. A child can't open what its parent closes.
- **VM admission.** A VM is checked against its class's evaluated policy: the chain's narrowing, which applies each ancestor's `unlistedFieldPolicy`, so a non-declaring `Deny` ancestor closes the field even where the VM's own class is `Allow`. After a parent is narrowed below a child (T042), the parent's bound therefore still applies to new VMs and edits.

**Writes.**

- Only the top class of a chain may set `configSpec`. Creating a child with a `configSpec` is rejected, and so is adding a parent to a class that has one. A parent may gain or change its `configSpec` at any time, and VMs of any class in the chain get the top class's `configSpec`. `hardware.cpuFeatureMask` follows the same rule.
- A child that exceeds its parent's evaluated policy is rejected when the child is written. The error names only the author's own out-of-range fields, never the parent's values.
- A parent edit that narrows the parent below a child is accepted (T042, option 2). Each zone of the child reports `VirtualMachineClassCompatible=False`, naming its fields that exceed the parent: reason `ExceedsLimits` when the zone's resolved sections can be clamped to the parent, and `NotCompliant` (which wins) when a parent bound excludes the child's default or min, so that section is omitted; the child's owner narrows the child to clear it. The class `Compatible` condition combines its zones (revised 2026-12-28). VMs of the child that break the child's evaluated policy report `VirtualMachineClassCompatible=False` and fall under the day-2 rule.

**Delete and failure.**

- Deleting a class that another class lists in `parentClassRefs` is rejected by the class validating webhook's delete check. There is no finalizer, so nothing has to be removed after an interrupted delete.
- Namespace deletion still completes: the namespace controller keeps retrying, classes nobody references are deleted first, and their parents succeed on a later pass.
- A rejected platform-driven delete is visible as an event on the class, naming the classes that reference it (the provider reports it on its side, T914); it is not a class condition.
- A missing parent (restore, bypassed webhook, deletion order) fails closed: the child is not treated as unbounded, new VMs of it are denied, existing VMs report `VirtualMachineClassCompatible=False` and fall under the day-2 rule, and the child reports `VirtualMachineClassReady=False` (example reason `ParentNotFound`).

**ClassInstance.** `parentClassRefs` is excluded from the `ClassInstance` hash (T122). A VM-shaping change in a parent changes the VMs of the child only through their own class's fields: the child's instance pins the child's own values, and bounds come from the live chain.

## Priority

- **P1:** every class field that bounds a field in the VM spec, and every field in the telco field reference (the v1alpha6 VM telco fields). These block the release, except the items in "Not in this version" (priority `—`) and the vmx-23 fields, which are gated on vSphere 9.2 and govmomi (vmop-4428).
- **P3 (nice-to-have):** the rest of the `configSpec` worklist with no VM field, such as `hardware.cpuFeatureMask`, `tools`, `flags` and `swapPlacement`. They are in this release but don't block it; until each is typed, it stays in `configSpec` as a pass-through preset.

## Per-field reference

One row per planned class field. The class path is the same as the VM path unless noted. "Floor" is the lowest hardware version or the firmware the field needs; "Power-off" says whether vSphere needs the VM off to change it (from the `vmxmode` struct tags in `api/v1alpha6/virtualmachine_types.go` where they exist, otherwise from the telco field reference's power-off table: `poweroff` = only while off, `powercycle` = written live and applied at the next power cycle, `live` = applied at once). Sources: the telco field reference ("VirtualMachine v1alpha6 — New Schema Fields Reference") and the VM types in `api/v1alpha6`. Where the reference's spelling differs from the code, the code's JSON name is used and the difference is noted.

| Class path | Class policy shape | VM path | vSphere mapping | Floor | Power-off | Priority | Status |
|---|---|---|---|---|---|---|---|
| `cpu` | Number (`IntRange`, vCPUs) | `spec.cpu` (was `spec.resources.size.cpu`; T108f) | `NumCPUs` | — | Yes | P1 | This release |
| `memory` | Number (`ResourceQuantityRange`, bytes) | `spec.memory` (was `spec.resources.size.memory`; T108f) | `MemoryMB` | — | Yes | P1 | This release |
| `resources.requests.cpuFrequency` | Number (`CPUFrequencyRange`) | `spec.resources.requests.cpuFrequency` | `CpuAllocation.Reservation` (MHz) | — | Live | P1 | This release |
| `resources.limits.cpuFrequency` | Number (`CPUFrequencyRange`) | `spec.resources.limits.cpuFrequency` | `CpuAllocation.Limit` (MHz; `-1` unlimited) | — | Live | P1 | This release |
| `resources.requests.memory` | Number (`ResourceQuantityRange`) | `spec.resources.requests.memory` | `MemoryAllocation.Reservation` (MB) | — | Live | P1 | This release |
| `resources.limits.memory` | Number (`ResourceQuantityRange`) | `spec.resources.limits.memory` | `MemoryAllocation.Limit` (MB; `-1` unlimited) | — | Live | P1 | This release |
| `resources.shares.{cpu,memory}` | `{level: EnumPolicy, value: Number}` | `spec.resources.shares.{cpu,memory}` (`{level, value}`; the reference shows a string) | `CpuAllocation.Shares`, `MemoryAllocation.Shares` | — | Live | P1 | This release (vmop-4479) |
| `cpuAdvanced.latencySensitivity` | `EnumPolicy` (`Normal`, `High`, `HighWithHyperthreading`) | `spec.cpuAdvanced.latencySensitivity` (the code's enum has no `Low`, unlike the reference) | `LatencySensitivity.Level`, `SimultaneousThreads` (2 for `HighWithHyperthreading`) | — | Yes | P1 | This release |
| `cpuAdvanced.topology.coresPerSocket` | Number (`IntRange`) | `spec.cpuAdvanced.topology.coresPerSocket` | `NumCoresPerSocket` | — | Yes | P1 | This release |
| `cpuAdvanced.topology.vnumaNodeCount` | Number (`IntRange`) | `spec.cpuAdvanced.topology.vnumaNodeCount` | `VirtualNuma.CoresPerNumaNode` (= `cpu` / count) | vmx-20 | Yes | P1 | This release |
| `cpuAdvanced.hotAddEnabled` | `BoolPolicy` | `spec.cpuAdvanced.hotAddEnabled` | `CpuHotAddEnabled` | vmx-20 | Yes | P1 | This release |
| `cpuAdvanced.iommuEnabled` | `BoolPolicy` | `spec.cpuAdvanced.iommuEnabled` | `Flags.VvtdEnabled` | EFI firmware | Unverified | P1 | This release |
| `cpuAdvanced.reservationLockedToMax` | `BoolPolicy` | `spec.cpuAdvanced.reservationLockedToMax` (the reference says `cpuReservationLockedToMax`) | `CpuReservationLockedToMax` | vmx-23 | Yes | P1 (gated on vSphere 9.2) | Class schema only (T103t); not applied to VMs until vmop-4428 (blocked on vSphere and govmomi) |
| `cpuAdvanced.topology.numaFixedAutoAffinityEnabled` | `BoolPolicy` | `spec.cpuAdvanced.topology.numaFixedAutoAffinityEnabled` | `NumaFixedAutoAffinityEnabled` | vmx-23 | Yes | P1 (gated on vSphere 9.2) | Class schema only (T103t); not applied to VMs until vmop-4428 (blocked on vSphere and govmomi) |
| `cpuAdvanced.nestedHardwareVirtualizationEnabled` | `BoolPolicy` | `spec.cpuAdvanced.nestedHardwareVirtualizationEnabled` | `NestedHVEnabled` | — | Unverified | P1 | This release |
| `cpuAdvanced.performanceCountersEnabled` | `BoolPolicy` | `spec.cpuAdvanced.performanceCountersEnabled` | `VPMCEnabled` | — | Unverified | P1 | This release |
| `memoryAdvanced.hotAddEnabled` | `BoolPolicy` | `spec.memoryAdvanced.hotAddEnabled` | `MemoryHotAddEnabled` | vmx-20 | Yes | P1 | This release |
| `memoryAdvanced.reservationLockedToMax` | `BoolPolicy` | `spec.memoryAdvanced.reservationLockedToMax` | `MemoryReservationLockedToMax` | — | Yes | P1 | This release |
| `advanced.preferHtEnabled` | `BoolPolicy` | `spec.advanced.preferHtEnabled` (the reference says `preferHTEnabled`) | extraConfig `numa.vcpu.preferHT` | — | `powercycle` | P1 | This release |
| `advanced.hugePages1GEnabled` | `BoolPolicy` | `spec.advanced.hugePages1GEnabled` | extraConfig `sched.mem.lpage.enable1GPage` | — | `poweroff` | P1 | This release |
| `advanced.timeTrackerLowLatencyEnabled` | `BoolPolicy` | `spec.advanced.timeTrackerLowLatencyEnabled` | extraConfig `timeTracker.lowLatency` | — | `powercycle` | P1 | This release |
| `advanced.cpuAffinityExclusiveNoStatsEnabled` | `BoolPolicy` | `spec.advanced.cpuAffinityExclusiveNoStatsEnabled` | extraConfig `sched.cpu.affinity.exclusiveNoStats` | — | `powercycle` | P1 | This release |
| `advanced.vmxSwapEnabled` | `BoolPolicy` | `spec.advanced.vmxSwapEnabled` | extraConfig `sched.swap.vmxSwapEnabled` | — | `powercycle` | P1 | This release |
| `advanced.pnumaNodeAffinity` | Keyless `Int32ListPolicy` | `spec.advanced.pnumaNodeAffinity` (the reference says `pNUMANodeAffinity`) | extraConfig `numa.nodeAffinity` | — | `powercycle` | P1 | This release |
| `advanced.extraConfig` | `ListPolicy` keyed by `key`, entry `value` `StringPolicy` | `spec.advanced.extraConfig` | `ExtraConfig` | depends on the key | depends on the key | P1 | This release |
| `advanced.changeBlockTracking` | `{default}` (released-field default) | `spec.advanced.changeBlockTracking` | `ChangeTrackingEnabled` | — | Unverified (needs a stun, not power-off) | — | Class schema only (T103t); not applied to VMs until vmop-4330 |
| `advanced.bootDiskCapacity` | `{default}` (released-field default) | `spec.advanced.bootDiskCapacity` | boot disk capacity | — | Create only | — | Class schema only (T103t); not applied to VMs until vmop-4330 |
| `advanced.defaultVolumeProvisioningMode` | `{default}` (released-field default) | `spec.advanced.defaultVolumeProvisioningMode` | volume provisioning | — | Create only | — | Class schema only (T103t); not applied to VMs until vmop-4330 |
| `bootOptions.firmware` | `{default}` ("Released-field defaults"; decided 2026-12-23, replacing the `EnumPolicy`) | `spec.bootOptions.firmware` | `Firmware` | EFI for `cpuAdvanced.iommuEnabled`, checked on the VM (T103o) | Unverified | P1 | This release |
| `bootOptions.{efiSecureBoot,bootDelay,bootRetry,bootRetryDelay}` | `{default}` (released-field default) | `spec.bootOptions.*` | `BootOptions` | `efiSecureBoot` needs EFI; `bootRetryDelay` needs `bootRetry` Enabled | Unverified | — | Class schema only (T103t); not applied to VMs until vmop-4330 and T108e |
| `bootOptions.networkBootProtocol` | `{default}` ("Released-field defaults"; decided 2026-12-23) | `spec.bootOptions.networkBootProtocol` | `BootOptions` | — | Unverified | — | This release |
| `hardware.version` | Number (`int32`) | the VM's actual version (`spec.minHardwareVersion`, `status.hardwareVersion`); not the same path | `Version` (`vmx-N`) | — | Upgrade at power-off | P1 | This release |
| `hardware.instanceStorage.default` | As today (copied once at create) | — (volumes are created from it) | instance-storage disks | — | Create only | P1 | This release |
| `reservedProfileName` | `EnumPolicy` of profile names | `spec.reservedProfileName` | extraConfig `resourcepool.vmResourceProfileId` | — | Can't change from one set value to another while on | P1 | This release |
| `hardware.vGPUs` | `ListPolicy` keyed by `profileName`; entry `enableUVM` `BoolPolicy` | `spec.hardware.vGPUs` (the reference shows one `pciDevices[].vgpu` union) | `VirtualPCIPassthrough` with `VmiopBackingInfo`; `pciPassthru%d.cfg.enable_uvm` | vmx-17 | `poweroff` | P1 | This release |
| `hardware.dynamicDirectPathIODevices` | `ListPolicy` keyed by `vendorID` + `deviceID` | `spec.hardware.dynamicDirectPathIODevices` | `VirtualPCIPassthrough` with `DynamicBackingInfo` | vmx-17 | Unverified | P1 | This release |
| `network.interfaces.count` | `CountRange` | `spec.network.interfaces` (length) | ethernet cards | — | Unverified | P1 | This release |
| `network.interfaces.default` | List of `VirtualMachineNetworkInterfaceTemplate` (`type`, the seven telco `vmxnet3` fields (`uptv2Enabled`, `ctxPerDev`, `rssOffloadEnabled`, `udpRssEnabled`, `pnicFeatures`, `coalescingScheme`, `coalescingParams`) and `vnumaNodeID` (P3, "Cross-field rules"); values, not bounds) | `spec.network.interfaces` (when omitted) | ethernet cards | — | Create only | P1 | This release |
| `network.interfaces` `type` policy | — | `spec.network.interfaces[].type` | ethernet device type | — | Yes | — | Not in this version |
| `network.interfaces` `vnumaNodeID` policy | — | `spec.network.interfaces[].vnumaNodeID` (the reference says `vNUMANodeID`) | `VirtualDevice.NumaNode` | vmx-20 | Yes | — | Not in this version |
| `network.interfaces` `vmxnet3.*` policies (`uptv2Enabled`, `ctxPerDev`, `rssOffloadEnabled`, `udpRssEnabled`, `coalescingScheme`, `coalescingParams`) | — | `spec.network.interfaces[].vmxnet3.*` (the reference says `udpRSSEnabled`) | `VirtualVmxnet3.Uptv2Enabled`, extraConfig `ethernetN.*` | — | `powercycle` or `live` per tag | — | Not in this version |
| `network.interfaces` `vmxnet3.pnicFeatures` policy | — | `spec.network.interfaces[].vmxnet3.pnicFeatures` | extraConfig `ethernetN.pnicFeatures` | — | `powercycle` | — | Not in this version |
| `network.interfaces` `advancedProperties` policy | — | `spec.network.interfaces[].advancedProperties` | extraConfig `ethernetN.<key>` | — | `powercycle` | — | Not in this version |
| SR-IOV policies (`sriov.autoSelectPF`, `sriov.dvx`, `sriov.allowGuestOSMTUChange`) | — | `spec.network.interfaces[].sriov.*` | `VirtualSriovEthernetCard` | — | Yes | — | Not in this version |
| `hardware.cpuFeatureMask` | Top-class-only preset | — | `CpuFeatureMask` | — | Yes | P3 | This release, nice-to-have |
| `configSpec` worklist fields with no VM field (`tools`, `flags`, `swapPlacement`, ...) | Presets, typed as they are added | — | `ConfigSpec` | per field | per field | P3 | This release, nice-to-have |

### Per-VM inputs the class doesn't bound

Every other `VirtualMachineSpec` field in `api/v1alpha6` (checked 2026-12-09) has no class counterpart. These are per-VM inputs, never checked against a class ("Unlisted fields"), and they are the paths of the derived allow list (T036): `image`, `imageName`, `className`, `class`, `affinity`, `crypto` (`encryptionClassName`, `useDefaultKeyProvider`, `vTPMMode`), `storageClass`, `volumeAttributesClassName`, `bootstrap`, `network.{hostName, domainName, disabled, nameservers, searchDomains, vlans}`, the per-VM NIC fields (`name`, `network`, `externalRef`, `guestDeviceName`, `macAddr`, `addresses`, `dhcp4`, `dhcp6`, `gateway4`, `gateway6`, `mtu`, `nameservers`, `routes`, `searchDomains`, `unitNumber`, `ipamModes`), `powerState`, `powerOffMode`, `suspendMode`, `nextRestartTime`, `restartMode`, `volumes`, `readinessProbe`, `reserved`, `instanceUUID`, `biosUUID`, `guestID`, `promoteDisksMode`, `currentSnapshotName`, `groupName`, `policies`, `hardware.{cdrom, ideControllers, nvmeControllers, sataControllers, scsiControllers}`, `advanced.{bootDiskCapacity, defaultVolumeProvisioningMode, changeBlockTracking}`, `bootOptions.{bootOrder, enterBootSetup, efiSecureBoot, bootDelay, bootRetry, bootRetryDelay, networkBootProtocol}`. The NIC `type`, `vnumaNodeID`, `vmxnet3` and `advancedProperties` fields have rows above; their bounding policies are not in this version, while `type` and `vmxnet3` values can come from a class default item.

Other API surface named by this spec:

| Item | Where | Notes |
|---|---|---|
| `spec.class` | VM | `LocalObjectRef` to a `VirtualMachineClassInstance`; with the immutable VM classes capability a same-class resize sets it to the new active instance (T122). Must refer to the same class as `spec.className`. |
| `VirtualMachineClassReady` | VM condition | `False` when the class can't be read at reconcile, with reason `NotFound` (missing or not yet cached), `Forbidden`, `Invalid`, `InternalError` or `GetError` (`errToConditionReasonAndMessage`, `pkg/providers/vsphere/vmprovider_utils.go`); `True` once read ("Missing class"). |
| `vmoperator.vmware.com/same-vm-class-resize` | VM annotation | The VM follows every later edit of its class (US3.5). |
| `vmoperator.vmware.com/last-resized-vm-class`, `vmoperator.vmware.com/last-resized-vm-class-instance` | VM annotations | The class (and instance) last applied; a pending class change is when they differ from `spec.className` (`pkg/util/vmopv1/resize.go`). |
| `VirtualMachineClassReady`, `VirtualMachineClassCompatible` | Class `status.conditions`, `VirtualMachineClassInventory` `status.conditions`, VM `status.conditions` | One error and one compatibility condition with the same keys on both objects; reasons are examples, not an enum ("Conditions"; T201, T305, T500, T608). Display only on the class. |
| `iaas.vmware.com/vmclass-source`, `iaas.vmware.com/vmclass-diverged`, `iaas.vmware.com/vmclass-allow-incompatible` | Class annotations (provider) | Written and read by the provider's class ownership change; vm-operator neither reads nor writes them (decided 2026-12-09; T304 obsolete). |
| `ClassInstance` hash | Class instance | Covers the fields that shape a VM; excludes `zones`, `unlistedFieldPolicy`, `parentClassRefs`, `description`, `externalID` and `name` (T122, US3.6). |
| Minimum host CPU MHz | `ConfigTarget` status | Proposed `minHostCPUMHz` (int64): the lowest `summary.hardware.cpuMhz` across the cluster's hosts, because the environment browser has no CPU speed. A `ConfigTarget` is per cluster, so a zone's minimum is the lowest across its clusters (T115a). |
| Largest host NUMA node count | `ConfigTarget` status | `maxHostNumaNodes` (int32): the largest `hardware.numaInfo.numNodes` across the cluster's hosts, read with the host inventory on every reconcile. The environment browser's `numNumaNodes` is the total across the hosts when queried on a cluster, so it can't bound node IDs. A `pnumaNodeAffinity` node ID is valid when it is below this value, which matches the vSphere meaning of a cluster limit: what fits on at least one host. A zone's value is the largest across its clusters. Zero means no host reported it (T115c). |

## Not in this version

The items below are genuinely future. For NICs, they are the *policies* that bound what a VM sets; class default NIC items already carry `type`, `vmxnet3` and the other template values in this release ("Network interfaces"). The items: they are not built in this release and no task in `tasks.md` implements them. Every other mention in these files points here.

- **NIC `type` policy.** A class bound on `network.interfaces[].type` (VMXNet3, SR-IOV). In this release a class default NIC item carries a `type` value, but the class can't restrict the VM's NIC types.
- **NIC type keys and `vmxnet3` policies.** Class policies that bound `vmxnet3.uptv2Enabled`, `ctxPerDev`, `rssOffloadEnabled`, `udpRssEnabled`, `coalescingScheme` and `coalescingParams`. (The values themselves are on class default NIC items in this release.)
- **Per-field NIC policies.** Class bounds on `vnumaNodeID`, `network.name` and NIC `advancedProperties`.
- **`pnicFeatures` as a policy.** A class policy on `vmxnet3.pnicFeatures` (the value is on class default NIC items in this release).
- **SR-IOV NICs.** The SR-IOV NIC type end to end, `sriov.autoSelectPF`, `sriov.dvx` (DVX backing and DVX devices) and `sriov.allowGuestOSMTUChange`, and their class policies.

- **`exposeVnumaOnCpuHotadd` on the VM and the class.** The VM no longer has `cpuAdvanced.topology.exposeVNUMAOnCPUHotAdd` (removed in #1644: it is an API-only vSphere field, not exposed in the vSphere UI, to be typed when VM Operator needs it), so the class has no policy for it. It stays a `configSpec` pass-through, as today (decided 2026-12-28 on the review of #2293, restoring the 2026-12-09 decision and dropping the 2026-12-23 one).
- **Released boot options and change block tracking: class policies.** (Replaced by a class default on 2026-12-23; see "Released-field defaults".) Class policies on `advanced.changeBlockTracking` and `bootOptions.{efiSecureBoot, bootDelay, bootRetry, bootRetryDelay, networkBootProtocol}` (decided 2026-12-11). All of them are VM fields in the 9.1 release (v1alpha5) and none is a telco field, so a class bound could reject an existing VM spec, and a field a class doesn't list stays a per-VM input. The values stay in the class's `configSpec` as today (`changeTrackingEnabled`, `bootOptions`), applied as 9.1 does. `bootOptions.firmware` was the one class policy, because telco needs it (vIOMMU needs EFI); on 2026-12-23 it became a class default too, and the vIOMMU-needs-EFI rule moved to the VM webhook, which checks the effective firmware (the VM's, else the image's, else the class default; skipped when none is known), so no class `allowed` list is needed.
- **Device groups.** `hardware.pciDeviceGroups` (vmop-4485), the class `ListPolicy` keyed by `vendorGroupName`, and the per-device `deviceGroup` field (decided 2026-12-09).

## Released-field defaults

A VM field that was already in the v1alpha5 VM API cannot be bounded by a class, because a bound could reject a VM spec that was valid before. For these fields a class supplies only a default, which a VM gets when it leaves the field unset and only when it is created, never on a class change. The value is `{default: v}`, or `{}` to list the field with no default; it has no `allowOverride`, `allowed`, `min` or `max`, so a bound cannot be added by accident. A v1alpha5 conversion lists each field as `{}`, so a converted class lets its VMs do exactly what they could before (the open-fields schema test).

| Class path | Value |
|---|---|
| `advanced.changeBlockTracking` | `{default: bool}` |
| `advanced.bootDiskCapacity` | `{default: quantity}`, greater than zero |
| `advanced.defaultVolumeProvisioningMode` | `{default}`, one of `Thin`, `Thick`, `ThickEagerZero` |
| `bootOptions.efiSecureBoot` | `{default}`, `Enabled` or `Disabled` |
| `bootOptions.bootRetry` | `{default}`, `Enabled` or `Disabled` |
| `bootOptions.firmware` | `{default}`, `bios` or `efi`; the image's firmware outranks it, as the VM > image > class rule says |
| `bootOptions.networkBootProtocol` | `{default}`, `IP4` or `IP6`; needs the VM CRD default dropped (T108e) |
| `bootOptions.bootDelay` | `{default: duration}`, not negative |
| `bootOptions.bootRetryDelay` | `{default: duration}`, not negative; needs a `bootRetry` default of `Enabled` (CEL), because the VM rejects a retry delay without it |

Not in this list: `bootOptions.bootOrder` and `enterBootSetup` (per-VM; `enterBootSetup` is not an API field).

These are stored and validated only. The VM mutating webhook that writes them (vmop-4330) is a later change; `efiSecureBoot` and `bootRetry` also wait for T108e, because the VM CRD defaults (`Disabled`) make a class default unreachable once the VM has a `bootOptions` object.

## Examples

A fixed class after upgrade:

```yaml
spec:
  externalID: best-effort-small
  name: best-effort-small
  unlistedFieldPolicy: Deny
  cpu: {min: 2, max: 2, default: 2}
  memory: {min: 4Gi, max: 4Gi, default: 4Gi}
  hardware:
    version: {}
  bootOptions:
    firmware: {}
  # ...and {} for every other field a v1alpha5 VM could set
```

A ranged class:

```yaml
spec:
  zones: [zone-a]
  cpu: {min: 1, max: 16, default: 2}
  memory: {min: 1Gi, max: 64Gi, default: 4Gi}
  resources:
    requests:
      cpuFrequency: {min: "0MHz", max: "8GHz", default: "500MHz"}
    limits:
      cpuFrequency: {max: "40GHz", default: "2.4GHz"}
  advanced:
    extraConfig:
      allowed: [{key: "guestinfo.*"}]
      denied: [{key: "guestinfo.secret.*"}]
```

A class that exposes the hardware: every unlisted field is open within what the zone reports; CPU and memory get defaults:

```yaml
spec:
  unlistedFieldPolicy: Allow
  cpu: {min: 1, default: 2}
  memory: {min: 1Gi, default: 4Gi}
```

A GPU class: at most four vGPUs, A100 profiles only, at most one 80c, which can't use UVM, and no 10c:

```yaml
spec:
  hardware:
    version: {min: 21, default: 21}
    vGPUs:
      count: {max: 4}
      default:
      - {name: gpu0, profileName: nvidia-a100-40c}
      allowed:                    # first match applies
      - profileName: nvidia-a100-80c
        count: {max: 1}
        enableUVM: {allowOverride: false, default: false}
      - profileName: "nvidia-a100-*"
        enableUVM: {default: true}
      denied:
      - profileName: nvidia-a100-10c
    dynamicDirectPathIODevices:
      allowed:
      - {vendorID: 0x8086, deviceID: 0x1593, count: {max: 1}}
  memoryAdvanced:
    reservationLockedToMax: {allowOverride: false, default: true}
```

A NIC class: one to four NICs, two by default:

```yaml
spec:
  network:
    interfaces:
      count: {min: 1, max: 4}
      default:                  # named eth0 and eth1 on the namespace's
      - {type: VMXNet3}         # default network
      - {type: VMXNet3}
```

A reserved GPU class:

```yaml
spec:
  reservedProfileName:
    default: gpu-large
    allowed: [gpu-large]
    required: true
  cpu: {min: 8, max: 8, default: 8}
  memory: {min: 64Gi, max: 64Gi, default: 64Gi}
  memoryAdvanced:
    reservationLockedToMax: {allowOverride: false, default: true}
```
