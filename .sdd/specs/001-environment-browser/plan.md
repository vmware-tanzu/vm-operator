# Implementation Plan: Environment Browser

- **Branch**: [`feature/vm-config-options-api`](https://github.com/akutz/vm-operator/tree/feature/vm-config-options-api/)
  - **Fork**: `akutz/vm-operator`
  - **PR target**: `vmware-tanzu/vm-operator`
- **Date**: 2026-05-13
- **Spec**: [`./sdd/specs/001-environment-browser/spec.md`](spec.md)
- **Epic**: vmop-3331
- **Scope update (vmop-4318)**: `VirtualMachineConfigPolicy` and its admission enforcement are superseded by Flex VM Classes (`VirtualMachineClass` v2, vmop-4034; specification proposed in PR #2067). This spec covers environment-browser discovery and hardware feasibility; the class spec owns governance, ranges, ExtraConfig rules, and create/update/power-on enforcement. Policy removal (vmop-4318) is independent of the class spec and environment-browser completion (vmop-4319).

---

## Summary

Implement the three-CRD environment-browser pipeline within the `github.com/vmware-tanzu/vm-operator` codebase, developed on branch `feature/vm-config-options-api` of the `akutz/vm-operator` fork. The `Zone` controller fans out to `ConfigTarget`; the `ConfigTarget` controller fans out to `VirtualMachineConfigOptions` (per HW version), walks the cluster's ESX hosts in-place to aggregate per-host data onto `ConfigTarget.status`, and garbage-collects stale `VirtualMachineConfigOptions`. The `VirtualMachineConfigOptions` controller fans out to `VirtualMachineGuestOptions`. The VM admission webhook reads `ConfigTarget.status.maxHardwareVersion` / `status.sriov` for hardware-version and SR-IOV feasibility checks.

---

## Technical context

| Field | Value |
|-------|-------|
| **Language** | Go 1.22+ |
| **Primary dependencies** | `controller-runtime` v0.17, `govmomi` v0.36, `kubebuilder` v3 |
| **API server** | Kubernetes 1.30+ (vSphere Supervisor) |
| **Testing** | Ginkgo v2 + Gomega; `vcsim` for integration; real WCP Supervisor for E2E |
| **Code generation** | `controller-gen` (deepcopy, CRD manifests, RBAC markers) |
| **Target platform** | VMware vSphere Supervisor (WCP); namespace-isolated multi-tenancy |

---

## Constitution check

- [x] New CRDs use `+kubebuilder:object:root=true` and companion deepcopy generation.
- [x] `spec.id` fields are immutable (webhook enforcement).
- [x] Controllers are thin; vSphere calls go through the provider abstraction.
- [x] `status.observedGeneration` and `Ready` condition on every new CRD controller.
- [x] All observable changes have E2E coverage per `e2e-sync-with-changes.mdc`.
- [x] Acceptance Criteria in `customfield_10100`; Epic Link set post-create.

---

## Repository layout (this feature)

### Documentation (specs/)

```
specs/001-environment-browser/
├── spec.md       — this feature's functional spec (what & why)
├── plan.md       — this file (how)
├── tasks.md      — ordered task checklist
└── research.md   — research findings (EB API limitations, GC design, label contract)
```

### Source

```
external/vim/api/v1alpha1/
├── config_target_types.go               MODIFY — add status.maxHardwareVersion
├── config_target_devices_types.go       MODIFY — extend VirtualMachineSriovInfo with
│                                                  hostMoID, active, maxVFs, numVFs,
│                                                  dvxClass{,CheckpointSupported,SwDmaTracingSupported}
├── virtualmachine_config_options_*.go   EXISTS — no changes to types
├── virtualmachine_guest_options_types.go EXISTS — no changes to types
└── zz_generated.deepcopy.go            REGEN — pick up the ConfigTarget extensions

config/crd/external-crds/
└── vim.vmware.com_configtargets.yaml    REGEN — pick up the ConfigTarget extensions

external/vim/doc/
└── integration-guide.md                NEW — partner-facing engineering doc (S2)

controllers/
├── infra/zone/
│   └── zone_controller.go              MODIFY — fan out ConfigTarget
├── configtarget/
│   ├── configtarget_controller.go      NEW — cluster-scope + per-host iteration
│   └── gc.go                           NEW — GC stale VirtualMachineConfigOptions
├── virtualmachineconfigoptions/
│   └── vmconfigoptions_controller.go   NEW
└── controllers.go                      MODIFY — register new controllers

webhooks/
├── configtarget/
│   ├── webhooks.go                      NEW
│   └── validation/
│       └── configtarget_validator.go   NEW — immutable spec.id; valid cluster MoID format for metadata.name
├── virtualmachineconfigoptions/
│   └── validation_webhook.go           NEW
└── virtualmachine/
    └── validation_webhook.go           MODIFY — add ConfigTarget capability checks

pkg/
├── config/capabilities/
│   └── capabilities.go                 MODIFY — add CapabilityKeyVMServiceClasslessVM
└── providers/vsphere/
│   └── environment_browser.go          NEW — QueryConfigTarget, QueryConfigOptionDescriptor,
│                                              QueryConfigOptionEx, per-host PropertyCollector

config/rbac/
└── role.yaml                           MODIFY — add new resources

test/
├── unit/
│   ├── configtarget/                   NEW
│   └── virtualmachineconfigoptions/    NEW
└── intg/
    ├── configtarget/                   NEW
    └── virtualmachineconfigoptions/    NEW

test/e2e/vmservice/
└── environmentbrowser/
    └── environmentbrowser.go            NEW
```

There is no `hostsystem_types.go`, no `controllers/hostsystem/`, no `webhooks/hostsystem/`, no `config/rbac/hostsystem_*.yaml`, no `config/crd/external-crds/vim.vmware.com_hostsystems.yaml`, and no `test/intg/hostsystem/`. The earlier draft of this plan included those files; they were removed when the `HostSystem` CRD was consolidated into the `ConfigTarget` controller (see `research.md` Finding 7).

---

## Implementation phases

### Phase 0 — Architecture (wiki; no code)

Before any code begins, the following wiki documents must be updated or created and approved. Code reviews will reference these documents.

| Story | Target | Action |
|-------|--------|--------|
| A1 (vmop-3733) | Wiki page ID: 2453059721 | Apply Appendix A from `vim-api-jira.md` |
| A2 (vmop-3734) | Wiki pages ID: 2453059723, 2453060275 | Add SR-IOV EB limitation + `ConfigTarget.status` aggregation pattern (`maxHardwareVersion`, enriched `sriov`) |
| A3 (vmop-3735) | New child of 2453059710 | Update environment-browser design; governance moves to the Flex VM Classes spec |
| A4 (vmop-3736) | New child of 2453059710 | Update environment-browser TDS; omit retired policy controller/webhooks |
| A5 (vmop-3737) | Pages under 2453059710 | Stakeholder sign-off; move to Approved folder |

### Phase 1 — Foundations (code)

#### F1. Capability + feature gate (Story S1 / vmop-3738)

- Use `CapabilityKeyVMServiceClasslessVM` (`supports_vm_service_classless_vm`) with `pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM` for both Telco VM APIs and the environment-browser pipeline (vmop-4313). The Supervisor catalog and manifest retemplate use the same key, disabled by default.
- Wire a feature gate in `pkg/config/capabilities/` that controls controller registration and webhook short-circuit.
- Install the three `vim.vmware.com` CRDs (`ConfigTarget`, `VirtualMachineConfigOptions`, `VirtualMachineGuestOptions`) via the Supervisor chart install hook and `config/crd/external-crds/`. No `HostSystem` CRD exists.

**Key contracts**:
```go
// pkg/config/capabilities/capabilities.go
const CapabilityKeyVMServiceClasslessVM = "supports_vm_service_classless_vm"
```

```go
// controllers/controllers.go — gated registration
if pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
    must(controllers.AddConfigTargetController(mgr))
    must(controllers.AddVirtualMachineConfigOptionsController(mgr))
    // ...
}
```

#### F2. Partner integration doc (Story S2 / vmop-3739)

Authored at `external/vim/doc/integration-guide.md`. Covers:
- Reconcile pipeline diagram (reuse mermaid from `controller-workflows.md`).
- Role of each CRD (scope, name conventions, owner).
- `ConfigTarget.status` capability surface: `maxHardwareVersion`, `sriov` (per-host entries with `hostMoID`, DVX class fields), and how the admission webhook reads it.
- Per-host iteration inside the `ConfigTarget` controller (PropertyCollector RPC strategy, partial-failure handling).
- Worked example: inspecting hardware and guest options; governance is specified by Flex VM Classes.

### Phase 2 — Implementation (code; may proceed in parallel once Phase 1 is merged)

#### I1. ConfigTarget API extensions for per-cluster aggregation (Sub-task / vmop-3797)

The only API change for this consolidation is additive on `ConfigTarget`:

**Modify** `external/vim/api/v1alpha1/config_target_types.go` — add a new field on `ConfigTargetStatus`:

```go
// MaxHardwareVersion is the highest virtual hardware version creatable
// on at least one host in this cluster, computed from the
// CreateSupported descriptors returned by the cluster's
// EnvironmentBrowser.QueryConfigOptionDescriptor. A VM whose effective
// hardware version is <= MaxHardwareVersion can be created on at least
// one host in the cluster. The VM admission webhook uses this field to
// reject hardware-version-infeasible VMs without needing to read
// per-host objects or labels.

// +optional
MaxHardwareVersion string `json:"maxHardwareVersion,omitempty"`
```

`HostConfigInfo` has no `defaultHardwareVersion`-equivalent property. `MaxHardwareVersion` is computed from `QueryConfigOptionDescriptor`'s `CreateSupported`/`Key` fields, which the `ConfigTarget` controller already fetches for the `VirtualMachineConfigOptions` fan-out; no per-host PropertyCollector call is needed for this field. See I3 for the full computation.

**No new CRD, no new controller, no new webhook, no new RBAC.** The `VirtualMachineSriovInfo` type extension originally scoped here is covered by I8.

#### I2. Zone controller fan-out (Story S3 / vmop-3740)

Modify `controllers/infra/zone/zone_controller.go`:

1. Derive unique cluster MoIDs from `zone.spec.namespace.poolMoIDs`.
2. For each cluster MoID: `CreateOrPatch` a `ConfigTarget` with `metadata.name = clusterMoID`.
3. Do **not** delete `ConfigTarget` when a pool is removed from `spec.namespace.poolMoIDs` (deletion is deferred to a follow-up).

#### I3. ConfigTarget controller (Story S5 / vmop-3742)

New controller `controllers/configtarget/configtarget_controller.go`:

**Cluster-scope path** (S5.b):
1. Resolve `spec.id` to a cluster via `pkg/providers/vsphere`.
2. Call `EnvironmentBrowser.QueryConfigTarget` → populate `status.*`.
3. Call `EnvironmentBrowser.QueryConfigOptionDescriptor` → enumerate HW version keys.
4. For each HW version key: `CreateOrPatch` a `VirtualMachineConfigOptions`.

**Non-SR-IOV device mapping** (S5.b):
`QueryConfigTarget`'s cluster-scope result already carries every `ConfigTargetDevices` category except SR-IOV (CD-ROM, floppy, serial, parallel, sound, USB, PCI passthrough, dynamic passthrough, vGPU device/profile, shared GPU passthrough, SGX, precision clock, vendor device group, DVX class, IDE/SCSI disks, SCSI passthrough, vFlash module). `controllers/configtarget/convert.go` maps these directly from the already-fetched result — no per-host query needed. SR-IOV entries (both `ct.Sriov` and any `VirtualMachineSriovInfo` found inside the `PciPassthrough` union) are excluded; see below.

**MaxHardwareVersion aggregation** (S5.c, vmop-3759):
`HostConfigInfo` has no `defaultHardwareVersion`-equivalent property, so this is not computed per host. Instead: `EnvironmentBrowser.QueryConfigOptionDescriptor` — already called by the cluster-scope path for the `VirtualMachineConfigOptions` fan-out — returns one descriptor per hardware-version `Key` with a `CreateSupported` flag meaning "usable for VM creation on a given host or cluster." This is exactly how vSphere derives the highest creatable hardware version for a cluster: it computes each host's hardware version from its ESXi build, takes the max across the cluster's hosts, and marks every descriptor up to that max as `CreateSupported`. `ConfigTarget.status.maxHardwareVersion` is therefore `max(Key)` among `CreateSupported == true` descriptors — no host enumeration, no `PropertyCollector` RPCs, and no bounded-concurrency helper are needed. This value is scoped to a single cluster only; cross-cluster aggregation for namespace/zone-wide VM admission is tracked separately (vmop-3746) and is not part of this controller.

SR-IOV per-host enrichment is covered by I8; it does not create a per-host CRD or a second controller — the per-host data is owned entirely by `ConfigTarget.status`.

**Garbage collection**: Each `VirtualMachineConfigOptions` object carries an owner reference pointing back to the `ConfigTarget` that created it. When a hardware version is no longer returned by `QueryConfigOptionDescriptor` for a given cluster, the `ConfigTarget` reconciler removes its owner reference from the corresponding `VirtualMachineConfigOptions` object. Kubernetes garbage-collects the object only once it has no remaining owner references, which naturally handles the case where multiple `ConfigTarget` objects (e.g. from different clusters that share the same hardware-version key) co-own the same `VirtualMachineConfigOptions`. This prevents a race where a manual delete could conflict with another `ConfigTarget` that still depends on the object.

The ownership invariant is maintained as follows:

- On each successful reconcile of `QueryConfigOptionDescriptor`, the reconciler calls `EnsureOwnerRef` to add its owner reference to every `VirtualMachineConfigOptions` it currently manages.
- If a hardware-version key disappears from the live set, the reconciler removes its owner reference from the corresponding object. If that removal leaves the object with no remaining owner references, the reconciler deletes it. If other `ConfigTarget` objects still own it, it is left untouched.
- This GC path runs only when both `QueryConfigTarget` and `QueryConfigOptionDescriptor` succeed; per-host RPC failures do not affect it (per-host data lives inline on `ConfigTarget.status` and is overwritten on each reconcile, so it produces no stale Kubernetes objects).

#### I4. VirtualMachineConfigOptions controller (Story S6 / vmop-3743)

New controller `controllers/virtualmachineconfigoptions/`:

1. Call `EnvironmentBrowser.QueryConfigOptionEx` for `spec.hardwareVersion`.
2. Map `vim.vm.ConfigOption` → `VirtualMachineConfigOptionsStatus`.
3. For each guest OS descriptor: `CreateOrPatch` a `VirtualMachineGuestOptions` with `spec.id = guestOsID`, `metadata.name = dnsSafe(guestOsID)`.
4. Update `VirtualMachineGuestOptions.status.hardwareVersions` listMap (keyed by `hardwareVersion`) with this HW version's guest OS data.

#### I5. VirtualMachineGuestOptions plumbing (Story S7 / vmop-3744)

No standalone controller; reconciled by the `VirtualMachineConfigOptions` controller. Deliverables:
- Validation webhook: immutable `spec.id`; DNS-safe `metadata.name`.
- RBAC, manifest registration.
- Integration + E2E tests for the listMap merge.

#### I6. Historical policy design (superseded by vmop-4318)

Earlier drafts introduced `VirtualMachineConfigPolicy` to govern VM configuration. That API and its enforcement never shipped; its types, CRD, Zone fan-out, and RBAC are removed because governance belongs to the Flex VM Classes specification (vmop-4034, PR #2067). No upgrade cleanup or migration is required.

The environment-browser pipeline shares `Features.VMServiceClasslessVM` and `CapabilityKeyVMServiceClasslessVM` with the classless VM APIs. The external capability string is `supports_vm_service_classless_vm` (vmop-4313).

#### I6.a. Admin-only discovery access (vmop-4319)

Restrict get/list/watch on all three discovery APIs to platform administrators and required service accounts. Audit ClusterRole aggregation and Supervisor authorization so namespace administrators and tenant users do not inherit access. Validate both allowed administrator access and forbidden tenant access in E2E tests while preserving controller and webhook access.

#### I7. VM admission hardware feasibility (Story S9 / vmop-3746)

Modify `webhooks/virtualmachine/validation_webhook.go`:

Resolve the VM's zone to a cluster MoID, read that cluster's `ConfigTarget`, and reject an effective hardware version above `status.maxHardwareVersion`. This remaining feasibility work is separate from vmop-4318. Governance and ExtraConfig enforcement belong to the Flex VM Classes spec.

**Key API flow** (S9.c):
```go
var ct vim1a1.ConfigTarget
clusterMoID := zoneToClusterMoID(vm.Namespace, vm.Spec.Zone)
if err := client.Get(ctx, client.ObjectKey{Name: clusterMoID}, &ct); err != nil {
    return admission.Errored(http.StatusInternalServerError, err)
}
if vmHardwareVersion(vm) > ct.Status.MaxHardwareVersion {
    return admission.Denied(fmt.Sprintf(
        "hardware version %s exceeds cluster maximum %s",
        vmHardwareVersion(vm), ct.Status.MaxHardwareVersion))
}
```

Single informer-cached `Get`. No list across per-host objects, no label selector match.

#### I8. ConfigTarget SR-IOV per-host enrichment (Story S10 / vmop-3926)

**Modify** `external/vim/api/v1alpha1/config_target_devices_types.go` — extend `VirtualMachineSriovInfo` so the cluster-aggregated list still attributes each NIC to a specific host and exposes the same DVX-related capabilities the dropped `HostSRIOVNIC` type carried:

```go
// HostMoID is the ManagedObjectID of the ESX host whose
// HostConfigInfo.pciPassthruInfo contributed this entry. The same SR-IOV
// NIC observed on multiple hosts produces multiple entries that differ
// in HostMoID.

// +required
HostMoID string `json:"hostMoID"`

// Active indicates SR-IOV is both enabled and in effect on this NIC,
// meaning the host has been rebooted since SR-IOV was enabled
// (HostSriovInfo.sriovActive).

// +optional
Active bool `json:"active,omitempty"`

// MaxVFs is the maximum number of Virtual Functions this NIC can expose,
// as reported by HostSriovInfo.maxVirtualFunctionSupported.

// +optional
MaxVFs int32 `json:"maxVFs,omitempty"`

// NumVFs is the number of Virtual Functions currently present on this
// NIC, as reported by HostSriovInfo.numVirtualFunction.

// +optional
NumVFs int32 `json:"numVFs,omitempty"`

// DVXClass is the Device Virtualization Extensions class name for this
// NIC, populated when the NIC's device class appears in
// HostHardwareInfo.dvxClasses with sriovNic=true (vSphere 8.0.0.1+).
// Empty when this NIC does not belong to any DVX class.

// +optional
DVXClass string `json:"dvxClass,omitempty"`

// DVXCheckpointSupported indicates whether live migration with
// checkpoint is supported for VMs using this NIC via DVX
// (HostDvxClass.checkpointSupported). Only meaningful when DVXClass is set.

// +optional
DVXCheckpointSupported bool `json:"dvxCheckpointSupported,omitempty"`

// DVXSWDMATracingSupported indicates whether software DMA tracing is
// supported for this NIC via DVX (HostDvxClass.swDMATracingSupported).
// Only meaningful when DVXClass is set.

// +optional
DVXSWDMATracingSupported bool `json:"dvxSwDmaTracingSupported,omitempty"`
```

`ConfigTarget.status.sriov` gains `+listType=map` with `+listMapKey=hostMoID` plus `+listMapKey=id` so that the same physical NIC on different hosts is patchable as distinct entries.

Regenerate `zz_generated.deepcopy.go` and the `vim.vmware.com_configtargets.yaml` CRD manifest via `make generate manifests`.

**Modify** `controllers/configtarget/configtarget_controller.go` with a per-host enrichment path, additive to the cluster-scope path in I3:

1. Enumerate cluster hosts via `ClusterComputeResource.host`.
2. For each host, issue a single `PropertyCollector` RPC fetching:
   - `config.pciPassthruInfo` (filtered for `HostSriovInfo` entries where `sriovCapable == true`)
   - `hardware.dvxClasses` (entries where `sriovNic == true`)
3. Build per-host `VirtualMachineSriovInfo` entries from the SR-IOV / DVX data and write them to `ConfigTarget.status.sriov`. Each entry carries `hostMoID` for attribution.
4. Per-host RPC failures are logged + emitted as warning events; they are not fatal. The reconcile is requeued so the absent host's data lands on a later pass. The successful hosts' data is still written.

No per-host CRD is created; the per-host data is owned entirely by `ConfigTarget.status`. There is no second controller and no watch wiring between `ConfigTarget` and any per-host kind.

---

## vSphere API mapping

| Action | vSphere API call | Notes |
|--------|-----------------|-------|
| Cluster capacity + security flags | `EnvironmentBrowser.QueryConfigTarget` | Cluster-scope; SR-IOV not returned |
| Supported HW version keys | `EnvironmentBrowser.QueryConfigOptionDescriptor` | Returns `[]VirtualMachineConfigOptionDescriptor` |
| Per-HW-version config | `EnvironmentBrowser.QueryConfigOptionEx` | One call per HW version key |
| Per-host SR-IOV + DVX + default HW version | `PropertyCollector` on `vim.HostSystem` (MoR): `config.pciPassthruInfo`, `hardware.dvxClasses`, `config.defaultHardwareVersion`, `capability.supportedHardwareVersions` | Per-host iteration inside the `ConfigTarget` controller |

---

## RBAC (ClusterRole additions)

| Resource | Verbs |
|----------|-------|
| `configtargets` | get, list, watch, create, update, patch, delete |
| `virtualmachineconfigoptions` | get, list, watch, create, update, patch, delete |
| `virtualmachineguestoptions` | get, list, watch, create, update, patch, delete |
| `zones` | get, list, watch |

---

## Testing strategy

| Layer | Mechanism | Location |
|-------|-----------|----------|
| Unit | `*_test.go` beside source | beside each controller/webhook/pkg package |
| Integration | `*_intg_test.go` + `vcsim` | `test/intg/` |
| E2E | Ginkgo, real Supervisor | `test/e2e/vmservice/vmservice/environmentbrowser/` |

**GC must be tested at all three layers** (see `spec.md` US4 scenarios).

---

## Risk and rollback

| Risk | Mitigation |
|------|-----------|
| GC deletes live objects after transient error | GC is gated on successful cluster-scope queries only; per-host failures never trigger GC |
| Per-host RPC fails on older hosts | Per-host error is logged + recorded as an event; that host's SR-IOV entries are omitted this pass; reconcile is requeued so missing data lands later |
| Capability disabled mid-deployment | Controllers deregister cleanly; webhook short-circuits |
| CRD schema break | `spec.id` immutability enforced at webhook, not only at API server level |

**Disable path**: Deactivate `supports_vm_service_classless_vm` in the Supervisor capabilities CRD. Controllers stop reconciling. CRDs remain installed (safe to list); existing objects are preserved. Re-enabling resumes reconciliation from current state.

## Completion implementation (vmop-4319)

- `pkg/providers/vsphere/environment_browser_inventory.go` observes cluster configuration/membership and host config, hardware, capabilities and connection/maintenance state using PropertyCollector. The inventory hash includes the vCenter identity/version and inherited datacenter hardware-version policy. Host and managed-object lists are ordered before hashing. Runtime utilization and VM membership are excluded.
- `pkg/providers.VirtualMachineProviderInterface.GetEnvironmentBrowserInventory` and its fake expose a revision, minimum host version/build and lowest host CPU frequency (`summary.hardware.cpuMhz`, from the same batched host retrieval). The ConfigTarget reconciler publishes the frequency as `status.minHostCPUMHz` from the inventory on every reconcile, bypassing the discovery cache. Query functions keep their existing contracts.
- Both discovery reconcilers cache successful raw EnvironmentBrowser results in memory by inventory revision, replaying status/fan-out/GC on every reconcile. Cache misses/errors query again. Five-minute polling bounds inventory detection; no Ready condition controls execution. Deletion evicts cache entries. The cache is keyed per object, so a slow vCenter query for one object does not block others. Revisions are opaque content hashes compared for equality, so a differing revision is always a miss. The options cache includes all owners and the requested hardware version so owner/selection changes invalidate it.
- `pkg/util/vsphere/configoptions` maps hardware ranges, capabilities, storage restrictions, property relations and guest options with MB/KB-to-byte conversion and API enum normalization. The only API schema additions are `ConfigTarget.status.minHostCPUMHz` and `VirtualMachineConfigOptions.status.sourceClusterID`; both are optional status fields.
- RBAC manifests already satisfy the repository-side contract. `config/rbac/rbac_test.go` prevents accidental tenant grants or aggregation; the existing capability-gated experimental E2E suite checks platform-admin reads and namespace-user 403s. Production Supervisor roles must also pass this E2E check; Kubernetes RBAC has no deny rule that can override an externally supplied wildcard grant.
- Tests cover fake-provider call counts, error retries, child repair, deterministic software-version selection, simulator inventory observation and actual query execution. E2E remains experimental until validated on a capability-enabled Supervisor.

### Flex field coverage (WIKI page 3118085467 §3.2)

| Flex fields | Discovery data |
|---|---|
| CPU/memory size, NUMA topology/affinity, SMT | ConfigTarget CPU/memory/NUMA/thread limits; guest CPU/memory bounds; hardware cores-per-socket |
| Hardware version | Highest valid create-supported descriptor; default descriptor tracked separately |
| CPU/memory hot-add and CPU hot-remove | Guest support flags |
| IOMMU, nested virtualization, performance counters | Guest `vvtdSupported`; config `nestedHVSupported` and `vpmcSupported` |
| Memory reservation lock, boot retry, CBT | Config capability flags |
| Firmware and secure boot | Guest firmware choices and secure-boot flag; config secure-boot capability |
| vGPU and Dynamic DirectPath I/O | Existing ConfigTarget profile/device entries, preserving profileName and vendorID/deviceID/customLabel |
| SMC, SEV, SEV-SNP, TDX | Existing ConfigTarget security flags and guest SMC requirement |
| SGX and device groups | Guest SGX support; hardware EPC memory bounds and device-group types |
| Tools, disk UUID, CPU masks, swap, guest auto-lock | Config capabilities and guest disk UUID support |
| Persistent memory | Guest persistent-memory limits/support; ConfigTarget reservation; config failover support |
| Allocation requests/limits, other ExtraConfig policies | No environment-browser capability check in the Flex schema; governance owns these constraints |
