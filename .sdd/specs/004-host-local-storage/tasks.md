# Tasks: Host-Local Storage Support for VM Service

- **Spec**: [`spec.md`](./spec.md)
- **Plan**: [`plan.md`](./plan.md)
- **Architecture**: [`architecture.md`](./architecture.md)

Tasks are listed against the design as implemented. `[P]` marks work that could proceed in parallel with its siblings.

## Phase 1 — Feature gate

- [x] T001 Add `CapabilityKeyHostLocalStorage` and its `updateCapabilitiesFeaturesFromCRD` mapping in `pkg/config/capabilities/capabilities.go`
- [x] T002 [P] Add `FeatureStates.HostLocalStorage` in `pkg/config/config.go`
- [x] T003 [P] Add capability unit tests in `pkg/config/capabilities/capabilities_test.go`

## Phase 2 — Detect a host-local storage policy from SPBM

A policy is host-local when SPBM reports the `StorageLocality` capability for it. Nothing about the StorageClass itself identifies host-local storage, so detection reads the policy.

- [x] T004 Add `IsHostLocalStorageCapabilityPolicy` in `pkg/util/vsphere/storage/storage_policy.go`, and set `StoragePolicyStatus.HostLocal` when building the policy status
- [x] T005 Add the `HostLocal` field to `StoragePolicyStatus` in `external/infra/api/v1alpha1/storagepolicy_types.go`, and regenerate `config/crd/external-crds/infra.vmware.com_storagepolicies.yaml`
- [x] T006 Add `IsHostLocalStorageProfile` in `pkg/util/kube/storage.go`, which resolves a policy ID to its `StoragePolicy` CR and reads that status
- [x] T007 [P] Add unit tests for both in `pkg/util/kube/storage_test.go` and the storage-policy suite

## Phase 3 — User Story 1: a VM using an already-provisioned host-local volume runs on that volume's host

DRS derives the host itself. Each `Bound` PVC's real datastore path is put in the placement `ConfigSpec`, and DRS returns the only host that can reach it. VM Operator never computes, passes, or stores a host.

- [x] T008 [US1] Add `addPVCPlacementDisks` in `pkg/providers/vsphere/virtualmachine/configspec.go` — one placement-only disk per PVC carrying that PVC's storage policy, called from `CreateConfigSpecForPlacement` and closing that function's pre-existing `TODO: PVC volumes`. PVCs whose data source is the VM itself are skipped, since `vmCreateGenConfigSpecImagePVCDataSourceRefs` already put those disks in the ConfigSpec with their policy and size; counting them again would double-count the same storage. The shared predicate `kubeutil.HasVirtualMachineDataSourceRef` states that rule once, replacing the inline check in `GetPVCZoneConstraints`
- [x] T009 [US1] Add `pvcDiskPaths` in `pkg/providers/vsphere/vmprovider_vm_pvc_placement.go` to resolve each `Bound` PVC's real datastore path — the PV's `volumeHandle` is the FCD ID, and `CnsQueryVolume` returns the backing disk path — and set it as the `FileName` of that PVC's placement disk. Applied to **every** bound PVC, host-local or shared: a shared volume's path constrains nothing, so there is no reason to branch
- [x] T010 [US1] Resolve the disk paths in `vmCreateDoPlacement` (`pkg/providers/vsphere/vmprovider_vm.go`) and pass them into `CreateConfigSpecForPlacement`. This is done for every PVC regardless of the capability, per PR review; only the host-local check (`hostLocalPlacementNeeded`) is behind the capability, checked at the call site per the project pattern
- [x] T011 [US1] Route host-local placement through `PlaceVm` in `pkg/providers/vsphere/placement/zone_placement.go`. `PlaceVmsXCluster` was measured to return the same host regardless of the ConfigSpec's disks, so it cannot honor this constraint. **Superseded by T045** once `CRM-4964` was fixed
- [x] T012 [P] [US1] Add placement tests asserting host-local placement uses `PlaceVm` and returns a host, in `pkg/providers/vsphere/placement/zone_placement_test.go`. **Superseded by T050**
- [x] T013 [P] [US1] Add tests for the placement-disk construction — file operation, policy, disk path, device keys, and the self-referential-PVC exclusion — in `pkg/providers/vsphere/virtualmachine/configspec_test.go`, plus vcsim coverage in `pkg/providers/vsphere/vmprovider_vm_hostlocal_storage_test.go`

## Phase 4 — User Story 2: a pending `WaitForFirstConsumer` host-local volume is provisioned on the host the VM lands on

With no volume yet, there is no disk path and nothing to constrain. DRS picks the host, and VM Operator publishes that choice to the PVC so CSI provisions there.

- [x] T014 [US2] Add `hostLocalPlacementNeeded` — requests a host recommendation when the VM has an unprovisioned host-local PVC. It only needs to know *that* a host is required, not which one
- [x] T015 [US2] Add `NeedHostLocalPlacement` to `placement.Constraints` and `HostLocalPlacement` to `Result`, and honor them in `doesVMNeedPlacement`
- [x] T016 [US2] Add the `reconcileHostLocalStorage` update step: map the host the VM actually runs on back to its Supervisor node via `getNodeNameForESXHostMoID`, and stamp `selected-node` plus `selected-node-is-zone=false` on the VM's unprovisioned host-local PVCs. It runs every reconcile, which makes it self-correcting. The reverse lookup reads the same Node annotation as the placement side, so it is guaranteed to agree with `kubernetes.io/hostname`
- [x] T017 [US2] Wait for a bind rather than racing it: a PVC already stamped with a `selected-node` but not yet `Bound` returns `pkgerr.RequeueError`, so DRS is not asked to choose a host that could differ from the one CSI is provisioning on
- [x] T018 [US2] Skip the zone stamp for host-local PVCs in `handlePVCWithWFFC` in `controllers/virtualmachine/volume/volume_controller.go`. Without this, a `Pending` host-local PVC is stamped with a zone, and CSI can act on that before the provider stamps the host — putting the volume on the wrong host
- [x] T019 [US2] Apply the same guard in `controllers/virtualmachine/volumebatch/volumebatch_controller.go`, so there is exactly one writer of a host-local PVC's selected node
- [x] T020 [P] [US2] Add unit tests for both reconcilers' guard (host-local / not host-local / feature off)
- [x] T021 [P] [US2] Add a per-test `NumClusterHosts` override to `builder.VCSimTestConfig`. Needed because govmomi's simulator indexes `hosts[rand.Intn(len(c.Host))]` in `PlaceVm`. File the simulator bug upstream and drop the override on the next govmomi bump
- [ ] T022 [P] [US2] Add a vcsim test covering the create flow end to end — pending WFFC PVC → DRS-chosen host → PVC stamped. The mechanism is covered at the unit level (T015, T016) and verified on a real cluster (T024), but no automated test exercises the two together

## Phase 5 — RBAC

- [x] T023 Grant `get;list;watch` on `persistentvolumes` to the manager, and regenerate `config/rbac/role.yaml`. Required by `pvcDiskPaths`, which reads a `PersistentVolume` to resolve a PVC's CNS volume ID — a type nothing in this repository read before. Found by the failure it caused, not by review: the cached client's watch failed `Forbidden` and retried indefinitely, so every VM with a bound PVC, host-local or not, silently stalled on `PlacementReady`

## Phase 6 — Verification

- [x] T024 Real-cluster verification on a Supervisor backed by real DRS, since vcsim cannot answer whether DRS honors a disk path:
      - A VM referencing an already-`Bound` host-local PVC landed on exactly the ESXi host that mounts that PVC's datastore. No host and no datastore was passed anywhere in the placement call; DRS derived it purely from the volume's disk path in the ConfigSpec
      - A VM with **two** `WaitForFirstConsumer` host-local PVCs: both were stamped with the same node's `selected-node` (`selected-node-is-zone=false`), CSI provisioned both volumes there (`ProvisioningSucceeded` for each), and the VM was created on that host — so the multi-volume co-location guarantee holds under this design, not only under the annotation-derived one it replaced
      - Both VMs reached `PoweredOn` with no host-local-related reconcile errors. The one transient failure was an ordinary async CNS-attach race that resolved on retry
      - This run is also what surfaced the missing RBAC grant (T023)

## Phase 7 — Polish

- [x] T025 Add a "Host-Local Storage" section to `docs/concepts/workloads/vm-placement.md`
- [ ] T026 Add E2E coverage in `test/e2e/vmservice/vmservice/virtualmachine/vm_hostlocal_storage.go`, registered from the vmservice E2E suite entrypoint, skipped unless `supports_host_local_storage` is active
- [ ] T027 Add release notes (per `pull-request-standards.md`)
- [ ] T028 Flip `spec.md` status to `Implemented` once every acceptance criterion is covered

## Phase 8 — Code review rework

Addresses the second round of code-owner review on the ConfigSpec-driven design.

- [x] T031 Panic on invalid arguments in `IsHostLocalStorageProfile` rather than
      returning `false` for an empty profile ID. Every caller already resolves a
      non-empty ID, so the branch was unreachable — and `false` is the one
      answer that must never be guessed, since misreporting a host-local policy
      as ordinary storage is the misplacement the function exists to prevent.
      Matches `GetStoragePolicyStatus` in the same package family
- [x] T032 Correct the error strings: lead with `failed to`, and quote the
      profile ID with `%q`
- [x] T033 Correct the `HasVirtualMachineDataSourceRef` doc comment, which
      claimed the data source is *the* VirtualMachine when only the API group
      and kind are compared. No behavior change: `main`'s inline check was
      kind-only too, and callers pass a single VM's own PVCs
- [x] T034 Extract `capabilityIsHostLocalStorage` so
      `IsHostLocalStorageCapabilityPolicy` needs no `continue`, and simplify
      `storageLocalityValueIsHostLocal` by recursing on the discrete-set
      pointer. Added the unit tests the package was missing entirely
- [x] T035 Derive the placement disks' starting device key from the lowest key
      already in the ConfigSpec instead of a fixed `-1000`, mirroring
      `EnsureDisksHaveControllers`. No fixed range is safe: the ConfigSpec
      carries devices from the VM class, whose keys come from outside this
      repository, and `CreateConfigSpecForPlacement` itself already assigns PCI
      keys from `-28200` downward
- [x] T036 Move `addPVCPlacementDisks` into `CreateConfigSpecForPlacement`,
      which already ends with the `EnsureDisksHaveControllers` call it needed,
      and resolve that function's `TODO: PVC volumes`. Adding the disks before
      the dummy-disk check also stops a PVC-only VM from getting a spurious
      1 MiB placeholder disk. `pvcDiskPaths` moves to
      `vmprovider_vm_pvc_placement.go`, leaving
      `vmprovider_vm_hostlocal_storage.go` host-local-only
- [x] T037 Group the file's constants into a single block, and explain why
      `Create` is the *default* file operation — it applies to volumes that do
      not exist yet, where placement must account for the space the disk will
      need. The prior comment documented only the override
- [x] T038 State the VM-mobility guarantee per configuration in `spec.md` and
      `architecture.md`: a VM provisioned with a host-local storage class has
      its home and disks on that datastore and cannot move, while a VM on a
      shared zonal policy requesting a host-local WFFC volume has no such
      guarantee and is unsupported
- [x] T039 Verify the group-placement limitation against real DRS with the
      actual multi-VM batch call `GroupPlacement` sends, rather than
      extrapolating from the single-VM measurement in T065. A real
      `PlaceVmsXCluster` call with three `VmPlacementSpecs` (matching
      `getGroupPlacementRecommendations`'s shape, including
      `HostRecommRequired: true`) and three VMs each carrying a distinct
      already-provisioned host-local volume on a distinct host came back with
      every VM given the *same* substituted host and datastore, unrelated to
      any of their real volumes. Deterministic across three trials. Confirms
      the limitation as measured fact rather than inference from the
      single-VM case
- [x] T040 File the DRS RFE for `PlaceVmsXCluster` honoring ConfigSpec disk
      backings (or accepting a per-VM host constraint). Filed as `CRM-4964`
      against the DRS team's own tracker — not this repo's `vmop` project, so
      referenced by its real ID rather than the usual prefix substitution.
      Substituted for the `vmop-NNNN` placeholders in `zone_placement.go`,
      `vmprovider_vmgroup.go`, `architecture.md` §11.2, and `spec.md`. The
      group-placement limitation is an observed property
      of that API, not a statement from the DRS team
- [x] T042 Strengthen the DRS ticket's evidence before filing: run `PlaceVm`
      against the identical `ConfigSpec`s used for the `PlaceVmsXCluster`
      batch call, as a control. Every volume got its correct host, datastore,
      and disk path back — proving the defect is specific to
      `PlaceVmsXCluster`, not an ambiguity in what a disk backing means to
      either API. Also re-ran the batch test against three fresh, real PVCs
      created directly in the namespace under review rather than only
      independently-created FCDs, including one volume whose real host
      happened to be the same host `PlaceVmsXCluster` always substitutes —
      its disk backing was *still* rewritten to a different datastore,
      showing the substitution is unconditional rather than coincidentally
      correct for that one volume
- [x] T041 Correct T038's "is not supported" wording after it read as a
      blanket rejection rather than the narrow migration race it actually
      describes. Two real VMs on the deployed build (`vm-9n8y`,
      `vm-bdf9`) — a shared zonal storage class with WaitForFirstConsumer
      host-local PVCs — created, provisioned, and powered on normally,
      surfacing that the prior phrasing overstated the gap. Reworded
      `spec.md` and `architecture.md` §11.4 to state plainly that this
      configuration works by the same mechanism as a host-local storage
      class, and that the only unguaranteed case is a DRS migration landing
      after CNS has already committed the volume
- [x] T043 Rebase onto `main`. Three files conflicted —
      `pkg/config/capabilities/capabilities.go`, its test, and
      `pkg/config/config.go` — all of them additive collisions where `main`
      appended new capability keys and feature states at the same point this
      branch did. No host-local behavior changed; the branch's net diff is
      byte-identical afterwards apart from a trailing-whitespace fix `main`
      had already made in `pkg/util/kube/storage.go`. The one resolution
      needing judgement was the golden feature-diff assertion in
      `capabilities_test.go`, which both sides edited: it was rebuilt as a
      sorted union, placing `HostLocalStorage=true` between
      `GuestCustomizationVCDParity` and `ImmutableClasses`
- [x] T044 Resync the VM update reconcile order documentation. Adding the
      host-local step to the body of `updateVirtualMachine` left the godoc
      above it listing 12 steps with everything after step 1 off by one;
      `.sdd/memory/operator-best-practices.md` was separately already stale
      at 11, omitting both this step and `Reconcile location`, and
      `AGENTS.md` hardcoded the count. All three now agree on 13. Also
      recorded in `architecture.md` §11.4 why `ControlledRebalancingPolicy`
      (`disable_drs_vmotion`) and the WCP `vm_host_affinity` capability were
      each evaluated and rejected as fixes for the migration race, so the
      next reader does not repeat the investigation

## Phase 7 — Adopt the `CRM-4964` `PlaceVmsXCluster` fix

DRS fixed `PlaceVmsXCluster` to treat a disk whose backing names a full `[ds] path` as an existing disk: it stays on that datastore, and only hosts that can reach it are recommended (tera `2511688511ad` for `createAndPowerOn`, `f638c10f4d6f` for `reconfigure` and `relocate`). The fix ships in vCenter 9.2 alongside `HostLocalStorageSupport`, so `supports_host_local_storage` remains the only gate. Review comments on the DRS one-pager (WIKI page 3064688364) set two further constraints: `PlaceVm` may serve single-VM host-local placement only for an interim that does not cross a release, and there must be no `PlaceVm` fallback for groups.

- [x] T045 [US1] Route single-VM host-local placement through `PlaceVmsXCluster` with `HostRecommRequired=true` in `pkg/providers/vsphere/placement/zone_placement.go`. `PlaceVm` is kept only for instance storage, whose magic disk ID `PlaceVmsXCluster` does not support
- [x] T046 [US1] Resolve each group member's bound volume paths with `pvcDiskPaths` in `vmGroupGetVMPlacementConfigSpec` (`pkg/providers/vsphere/vmprovider_vmgroup.go`) and apply the same "selected node but not Bound" wait via `hostLocalPlacementNeeded` when the capability is on. Disk paths are resolved regardless of the capability (T059)
- [x] T047 [US1] Set `Result.HostLocalPlacement` in `vmCreateDoPlacementByGroup` (`pkg/providers/vsphere/vmprovider_vm.go`), so a group-placed host-local VM whose member placement has no host fails rather than being created anywhere
- [x] T048 [US1] Keep the VM's home on a datastore that complies with the VM's own policy. Reading the tera `main` code (`FillConfigSpecWithSdrsResult`, `GetPrimaryDatastoreName`, `AddPlacementRecommendations`) shows DRS sets `vmPathName` from the first disk it places itself, in `deviceChange` order; pinned disks come last and `vmProfile` is not used, contrary to the DRS reply on the one-pager. `CreateConfigSpecForPlacement` now adds its VM-policy placement-only disk whenever the VM has no disks of its own, ahead of the PVC disks, instead of letting PVC disks suppress it
- [x] T049 [P] [US1] Unit tests for T048 in `pkg/providers/vsphere/virtualmachine/configspec_test.go`: the VM-policy disk leads when the VM has no disks of its own, image disks lead otherwise, and `VmProfile` is not set
- [x] T050 [P] [US1] Placement tests in `pkg/providers/vsphere/placement/zone_placement_test.go`: host-local uses `PlaceVmsXCluster` with `HostRecommRequired=true`, an existing disk's path reaches DRS with no file operation, and instance storage still uses `PlaceVm`
- [x] T051 [P] [US1] vcsim tests in `pkg/providers/vsphere/vmprovider_vm_hostlocal_storage_test.go` for group placement (host recommended, selected-node wait) and for creating a member from its group's placement (created on the recommended host, missing host fails, selected-node wait)
- [x] T052 [P] Lock in that existing-disk faults keep their VM, disk, and host details in `PlaceVMsXClusterErrors.ErrorForVM` (`pkg/providers/vsphere/placement/cluster_placement_test.go`)
- [x] T053 E2E: add the `VM-HOSTLOCAL-STORAGE` spec (`test/e2e/vmservice/vmservice/virtualmachine/vm_hostlocal_storage.go`), skipped unless `supports_host_local_storage` is active and `HOST_LOCAL_STORAGE_CLASS` / `HOST_LOCAL_IMMEDIATE_STORAGE_CLASS` are set. Labeled `experimental` until validated on hardware; now labeled `extended-functional` (T054)
- [x] T054 Validate T053 on a Supervisor and drop the `experimental` label. All three scenarios passed on a Supervisor whose vCenter has the `CRM-5309` fix, which is the one that matters here: VM Operator only uses `createAndPowerOn`, and the `CRM-5310` fix covers reconfigure and relocate. The specs are now labeled `extended-functional`
- [ ] T055 Add an E2E case for an ISO VM (no image disks) with a shared storage class and a bound host-local PVC, asserting its home lands on a shared datastore (T048). Covered at the unit level only for now
- [ ] T056 Follow up with DRS on the one-pager thread: their reply says the VM's home is checked against `vmProfile`, but the merged code uses the first placed disk. T048 stays until DRS places the home by `vmProfile`. The arbitrary `files.vmPathName` when the VM's disks span several datastores (T060) was reported and fixed as `CRM-5357` (T061)
- [x] T057 Sync `spec.md`, `architecture.md`, `plan.md`, and `docs/concepts/workloads/vm-placement.md` with T045–T048
- [ ] T058 Remove the now-unused `NumClusterHosts` override from `builder.VCSimTestConfig` (T021); no test sets it since host-local placement stopped using `PlaceVm`
- [x] T059 [US1] Build the placement ConfigSpec for a VM placed on its own and for a group member with one helper, `vmCreatePlacementConfigSpec` (`pkg/providers/vsphere/vmprovider_vm_pvc_placement.go`), so a group member's provisioned volumes are named by their disk paths regardless of the capability, as for a VM placed on its own. Previously the group path resolved them only with the capability on, contrary to PR review comment `3676269951` (placement disks are for _all_ PVCs in the VM spec). vcsim test in `pkg/providers/vsphere/vmprovider_vm_hostlocal_storage_test.go`
- [x] T060 [US1] Take the VM's home from the datastore DRS recommended for the first disk it placed itself (`recommendedHomeDatastore` in `pkg/providers/vsphere/placement/cluster_placement.go`), falling back to `files.vmPathName` only when every disk is pinned. On a Supervisor (vCenter changeset `db77ff448c75`), VMs with a shared storage class and a host-local PVC got their home on the host-local datastore, although DRS placed their image disk on a shared one: `CaptureXdrsClusterPlacementResult` regroups the recommendation by `DatastoreMo*` before `FillConfigSpecWithSdrsResult` reads its first entry. Since every PVC is now in the placement ConfigSpec (T008, T059), this applies to any VM whose PVCs are on another datastore, not only host-local ones. vcsim tests in `pkg/providers/vsphere/placement/zone_placement_test.go`. Superseded by T061 once `CRM-5357` was fixed
- [x] T061 [US1] `CRM-5357` (tera `7357d0ed3579`, vCenter 9.2) makes `CaptureXdrsClusterPlacementResult` keep the recommendation's order, so `files.vmPathName` names the datastore of the first disk DRS placed itself. Remove the T060 workaround (`recommendedHomeDatastore`) and its vcsim tests, and take the VM's home from `files.vmPathName` again. T048 stays, since DRS still puts the home on the first disk it places

## Known limitations

- [x] T029 **Resolved by T046 and T047 after `CRM-4964`.** Originally: host-local placement is not honored for VMs placed via a `VirtualMachineGroup`. `vmCreateDoPlacementByGroup` computes a batch, multi-VM, cross-cluster recommendation that has no notion of a per-VM host constraint — confirmed against real DRS in T039, not just inferred. The per-PVC placement disks from T008 *do* apply to group placement, so storage policies are still accounted for; only the host constraint is missing. Documented as unsupported in `spec.md`, with an RFE tracked in T040
- [ ] T030 A host recommendation is requested only when a feature needs one — instance storage or host-local — rather than always. Making it unconditional is not self-contained: `processPlacementResult` copies any recommended host into `createArgs.HostMoID`, and a non-empty `HostMoID` *pins the create*, so an unconditional request would pin every VM in the system to a specific host. It needs "a host was recommended" separated from "the VM must be created there", as its own change with its own testing. A `TODO` at the call site in `zone_placement.go` records this
