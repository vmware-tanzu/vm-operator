# Tasks: Host-Local Storage Support for VM Service

- **Spec**: [`spec.md`](./spec.md)
- **Plan**: [`plan.md`](./plan.md)
- **Architecture**: [`architecture.md`](./architecture.md)

Tasks are listed against the design as implemented. `[P]` marks work that could proceed in parallel with its siblings.

All tasks are tracked under the epic vmop-3902. [NEEDS CLARIFICATION: story tickets to be filed under vmop-3902 and tagged on each task.]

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
- [x] T011 [US1] Route host-local placement through `PlaceVm` in `pkg/providers/vsphere/placement/zone_placement.go`. `PlaceVmsXCluster` was measured to return the same host regardless of the ConfigSpec's disks, so it could not honor this constraint before vCenter 9.2. **Superseded by T045**
- [x] T012 [P] [US1] Add placement tests asserting host-local placement uses `PlaceVm` and returns a host, in `pkg/providers/vsphere/placement/zone_placement_test.go`. **Superseded by T050**
- [x] T013 [P] [US1] Add tests for the placement-disk construction — file operation, policy, disk path, and the self-referential-PVC exclusion — in `pkg/providers/vsphere/virtualmachine/configspec_test.go`, plus vcsim coverage in `pkg/providers/vsphere/vmprovider_vm_hostlocal_storage_test.go`

## Phase 4 — User Story 2: a pending `WaitForFirstConsumer` host-local volume is provisioned on the host the VM lands on

With no volume yet, there is no disk path and nothing to constrain. DRS picks the host, and VM Operator publishes that choice to the PVC so CSI provisions there.

- [x] T014 [US2] Add `hostLocalPlacementNeeded` — requests a host recommendation when the VM has an unprovisioned host-local PVC. It only needs to know *that* a host is required, not which one
- [x] T015 [US2] Add `NeedHostLocalPlacement` to `placement.Constraints` and `HostLocalPlacement` to `Result`, and honor them in `doesVMNeedPlacement`
- [x] T016 [US2] Publish the host the VM actually runs on to its unprovisioned host-local PVCs: map it back to its Supervisor node through the Node's `vmware-system-esxi-node-moid` annotation, and stamp `selected-node` plus `selected-node-is-zone=false`. **Moved to the volume reconcilers by T062**
- [x] T017 [US2] Wait for a bind rather than racing it: a PVC already stamped with a `selected-node` but not yet `Bound` makes placement wait (T063), so DRS is not asked to choose a host that could differ from the one CSI is provisioning on
- [x] T018 [US2] Skip the zone stamp for host-local PVCs in `handlePVCWithWFFC` in `controllers/virtualmachine/volume/volume_controller.go`. Without this, a `Pending` host-local PVC is stamped with a zone, and CSI can act on that before the host is stamped — putting the volume on the wrong host. **The host stamp itself moved here in T062**
- [x] T019 [US2] Apply the same guard in `controllers/virtualmachine/volumebatch/volumebatch_controller.go`, so there is exactly one writer of a host-local PVC's selected node
- [x] T020 [P] [US2] Add unit tests for both reconcilers' guard (host-local / not host-local / feature off)
- [x] T021 [P] [US2] Add a per-test `NumClusterHosts` override to `builder.VCSimTestConfig`. Needed because govmomi's simulator indexes `hosts[rand.Intn(len(c.Host))]` in `PlaceVm`. **Removed by T058**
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

- [x] T031 Do not return `false` for an empty profile ID in
      `IsHostLocalStorageProfile`: `false` is the one answer that must never be
      guessed, since misreporting a host-local policy as ordinary storage is the
      misplacement the function exists to prevent. **Revised by T065**: an empty
      ID is returned as an error rather than a panic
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
      already in the ConfigSpec instead of a fixed `-1000`. **Superseded by
      T066**: disks need no device key at all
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
      extrapolating from the single-VM measurement. A real
      `PlaceVmsXCluster` call with three `VmPlacementSpecs` (matching
      `getGroupPlacementRecommendations`'s shape, including
      `HostRecommRequired: true`) and three VMs each carrying a distinct
      already-provisioned host-local volume on a distinct host came back with
      every VM given the *same* substituted host and datastore, unrelated to
      any of their real volumes. Deterministic across three trials. Confirms
      the limitation as measured fact rather than inference from the
      single-VM case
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
      at 11, omitting `Reconcile location`, and `AGENTS.md` hardcoded the
      count. With the host-local step moved out (T062), all three agree on 12. Also
      recorded in `architecture.md` §11.4 why `ControlledRebalancingPolicy`
      (`disable_drs_vmotion`) and the WCP `vm_host_affinity` capability were
      each evaluated and rejected as fixes for the migration race, so the
      next reader does not repeat the investigation

## Phase 9 — Place host-local VMs and groups with `PlaceVmsXCluster`

In vCenter 9.2 and later, `PlaceVmsXCluster` treats a disk whose backing names a full `[ds] path` as an existing disk: it stays on that datastore, and only hosts that can reach it are recommended. vCenter 9.2 also introduces `HostLocalStorageSupport`, so `supports_host_local_storage` remains the only gate. There is no `PlaceVm` fallback for groups.

- [x] T045 [US1] Route single-VM host-local placement through `PlaceVmsXCluster` with `HostRecommRequired=true` in `pkg/providers/vsphere/placement/zone_placement.go`. `PlaceVm` is kept only for instance storage, whose magic disk ID `PlaceVmsXCluster` does not support
- [x] T046 [US1] Resolve each group member's bound volume paths with `pvcDiskPaths` in `vmGroupGetVMPlacementConfigSpec` (`pkg/providers/vsphere/vmprovider_vmgroup.go`) and apply the same "selected node but not Bound" wait via `hostLocalPlacementNeeded` when the capability is on. Disk paths are resolved regardless of the capability (T059)
- [x] T047 [US1] Set `Result.HostLocalPlacement` in `vmCreateDoPlacementByGroup` (`pkg/providers/vsphere/vmprovider_vm.go`), so a group-placed host-local VM whose member placement has no host fails rather than being created anywhere
- [x] T048 [US1] Keep the VM's home on a datastore that complies with the VM's own policy. DRS sets `vmPathName` from the first disk it places itself, in `deviceChange` order; pinned disks come last and `vmProfile` is not used. `CreateConfigSpecForPlacement` now adds its VM-policy placement-only disk whenever the VM has no disks of its own, ahead of the PVC disks, instead of letting PVC disks suppress it
- [x] T049 [P] [US1] Unit tests for T048 in `pkg/providers/vsphere/virtualmachine/configspec_test.go`: the VM-policy disk leads when the VM has no disks of its own, image disks lead otherwise, and `VmProfile` is not set
- [x] T050 [P] [US1] Placement tests in `pkg/providers/vsphere/placement/zone_placement_test.go`: host-local uses `PlaceVmsXCluster` with `HostRecommRequired=true`, an existing disk's path reaches DRS with no file operation, and instance storage still uses `PlaceVm`
- [x] T051 [P] [US1] vcsim tests in `pkg/providers/vsphere/vmprovider_vm_hostlocal_storage_test.go` for group placement (host recommended, selected-node wait) and for creating a member from its group's placement (created on the recommended host, missing host fails, selected-node wait)
- [x] T052 [P] Lock in that existing-disk faults keep their VM, disk, and host details in `PlaceVMsXClusterErrors.ErrorForVM` (`pkg/providers/vsphere/placement/cluster_placement_test.go`)
- [x] T053 E2E: add the `VM-HOSTLOCAL-STORAGE` spec (`test/e2e/vmservice/vmservice/virtualmachine/vm_hostlocal_storage.go`), skipped unless `supports_host_local_storage` is active and `HOST_LOCAL_STORAGE_CLASS` / `HOST_LOCAL_IMMEDIATE_STORAGE_CLASS` are set. Labeled `experimental`
- [x] T054 Validate T053 on a Supervisor running vCenter 9.2. All three scenarios passed. Per review, the specs stay labeled `experimental` to start with
- [ ] T055 Add an E2E case for an ISO VM (no image disks) with a shared storage class and a bound host-local PVC, asserting its home lands on a shared datastore (T048). Covered at the unit level only for now
- [x] T057 Sync `spec.md`, `architecture.md`, `plan.md`, and `docs/concepts/workloads/vm-placement.md` with T045–T048
- [x] T058 Remove the now-unused `NumClusterHosts` override from `builder.VCSimTestConfig` (T021); no test sets it since host-local placement stopped using `PlaceVm`
- [x] T059 [US1] Build the placement ConfigSpec for a VM placed on its own and for a group member with one helper, `vmCreatePlacementConfigSpec` (`pkg/providers/vsphere/vmprovider_vm_pvc_placement.go`), so a group member's provisioned volumes are named by their disk paths regardless of the capability, as for a VM placed on its own. Previously the group path resolved them only with the capability on, contrary to PR review comment `3676269951` (placement disks are for _all_ PVCs in the VM spec). vcsim test in `pkg/providers/vsphere/vmprovider_vm_hostlocal_storage_test.go`
- [x] T060 [US1] Take the VM's home from the datastore DRS recommended for the first disk it placed itself (`recommendedHomeDatastore` in `pkg/providers/vsphere/placement/cluster_placement.go`), falling back to `files.vmPathName` only when every disk is pinned. On a Supervisor running a vCenter 9.2 pre-release build, VMs with a shared storage class and a host-local PVC got their home on the host-local datastore, although DRS placed their image disk on a shared one, since `files.vmPathName` could name any of the VM's datastores. Since every PVC is now in the placement ConfigSpec (T008, T059), this applies to any VM whose PVCs are on another datastore, not only host-local ones. vcsim tests in `pkg/providers/vsphere/placement/zone_placement_test.go`. Superseded by T061
- [x] T061 [US1] In vCenter 9.2 `files.vmPathName` names the datastore of the first disk DRS placed itself. Remove the T060 workaround (`recommendedHomeDatastore`) and its vcsim tests, and take the VM's home from `files.vmPathName` again. T048 stays, since DRS still puts the home on the first disk it places

## Phase 10 — Code review rework, third round

- [x] T062 Move the host handoff out of `updateVirtualMachine`, where it ran ahead of steps such as schema upgrade. The provider records the managed object ID of the host the VM runs on in the new `VirtualMachineStatus.HostID` (`api/v1alpha6`), next to `NodeName`, which is the host's vCenter name rather than its Supervisor node name. `handlePVCWithWFFC` in both volume reconcilers maps it to the Supervisor node with `kubeutil.GetNodeNameForESXHostMoID` and stamps the node on an unbound host-local `WaitForFirstConsumer` PVC, so they are the only writer of a PVC's selected node. Until `status.hostID` is set they return a `NoRequeueError`, since an update to the VM reconciles it again. **Moved to `status.provider.hostID` by T070**
- [x] T063 A host-local PVC that has a selected node but is not Bound makes VM placement return a `NoRequeueError` rather than a timed `RequeueError`, since the VirtualMachine controller watches PVCs. Group placement returns an ordinary error instead, since the VirtualMachineGroup controller does not watch PVCs
- [x] T064 `StoragePolicyStatus.HostLocal` becomes a `*bool` that is unset until the policy has been reconciled, and `StoragePolicyStatus.ObservedGeneration` is added. `IsHostLocalStorageProfile` returns an error while `HostLocal` is unset
- [x] T065 `IsHostLocalStorageProfile` no longer panics on nil arguments, and returns an error for an empty profile ID
- [x] T066 The PVC placement disks no longer carry a device key. Only controllers need one, so that their child devices can name them
- [x] T067 `VirtualMachineImageCache.AddLocation` returns whether it added the location, and `EnsureImageCacheLocation` uses that instead of comparing the specs
- [x] T068 The vcsim test context creates a Supervisor Node for each ESXi host and exposes `NodeNameForHost`, and the host-local provider tests use the shared VM test setup and the StoragePolicy the test context already creates
- [x] T069 The `VM-HOSTLOCAL-STORAGE` E2E specs are labeled `experimental` again

## Phase 11 — Code review rework, fourth round

- [x] T070 Move `HostID` from `VirtualMachineStatus` to `VirtualMachineProviderStatus` (`status.provider.hostID`) in `api/v1alpha6`. It is set in `reconcileStatusPlatform`, which already manages the provider status. v1alpha5 has `VirtualMachineProviderStatus` without the field, so it is dropped by a manual conversion and restored with the rest of the status
- [x] T071 In both volume reconcilers, `handlePVCWithWFFC` checks for host-local before the zonal `WaitForFirstConsumer` handling, so host-local no longer needs the `VMWaitForFirstConsumerPVC` capability. Both paths compute the selected node and fall through to one shared annotate-and-update
- [x] T072 Resolve the VM's host-local PVCs in `vmCreateGetStoragePrereqs` rather than during placement. That lookup reads StoragePolicy objects and can fail for reasons unrelated to the PVCs, which a PVC watch would never retry, so it now fails with an ordinary error. `hostLocalPlacementNeeded` only checks the resolved PVCs, and its one failure, a PVC waiting to bind, stays a `NoRequeueError` in the VirtualMachine controller
- [x] T073 An `Immediate` PVC that is not Bound yet makes placement wait, whatever its storage, in `pvcDiskPaths`, which both single-VM and group placement use. Single-VM placement already failed on this later, in `GetPVCZoneConstraints`; group placement did not, so a host-local volume CSI was still provisioning could end up on a host other than the one DRS chose
- [x] T074 `isVMICacheReady` confirms a location missing from the cached `VirtualMachineImageCache` spec with an uncached read through the manager's API reader before it removes the VM's label and annotation, since the provider adds the location just before labeling the VM and the cache may lag. It then returns not-ready, and the label removal triggers the next reconcile
- [x] T075 `getPlacementRecommendation` takes separate booleans for each kind of placement it needs again, rather than the whole `Result`
- [x] T076 `GetPVCZoneConstraints` skips a PVC whose data source is the VM in its loop, rather than filtering a copy of the list
- [x] T077 Wrap the host-local section of `docs/concepts/workloads/vm-placement.md` like the rest of that file

## Phase 12 — Code review rework, fifth round

- [x] T078 [US1] `pvcDiskPaths` fails with an ordinary error when a Bound host-local PVC has no disk path: no CSI volume handle, no CNS volume, or an empty `BackingDiskPath`. Placing it as a new disk would let DRS pick a host that cannot reach the volume. A shared PVC still falls back to a new disk, which constrains nothing. vcsim test with a test-only CNS endpoint in `pkg/providers/vsphere/vmprovider_vm_hostlocal_storage_test.go`, since the govmomi CNS simulator does not return a backing disk path
- [x] T079 [US2] The content library ISO path without fast deploy (`createVM` in `pkg/providers/vsphere/vmlifecycle/create_contentlibrary.go`) creates the VM on `createArgs.HostMoID`, like fast deploy and OVF deploy. `vmCreatePathName` picks the VM's home only from datastores mounted on that host. Test in `pkg/providers/vsphere/vmlifecycle/create_contentlibrary_test.go`
- [x] T080 Add the PVC placement disks, and resolve their disk paths from CNS, only with the `HostLocalStorage` capability, checked at the call sites in `CreateConfigSpecForPlacement` and `vmCreatePlacementConfigSpec`. Pinning an existing disk by path needs vCenter 9.2, which the capability implies, so placement against an older vCenter is unchanged. With the capability on, every PVC is still included
- [x] T081 Use a PVC's effective storage policy: the VolumeAttributesClass's when `IsPVCUnderVAC` holds, otherwise the StorageClass's (`kubeutil.GetStoragePolicyIDForPVC`). `storage.VMStorageData.PVCToPolicyID` carries it to `addPVCPlacementDisks` and `isHostLocalPVC`
- [x] T082 Replace `HasVirtualMachineDataSourceRef` with `IsVirtualMachineDataSourceRef(pvc, vmName)`, so only a PVC whose data source is this VM is left out of placement, zone constraints, and selected-node stamping
- [x] T083 [US1] Before a group member is created on its recorded host, `vmGroupCheckHostLocalPlacement` checks that the host mounts the datastore of each of its Bound host-local volumes. If not, it sets the member's `PlacementReady` to `False` with reason `HostLocalVolumeNotReachable` in the group's status, with an optimistic lock, and fails the create, so the group places the member again
- [x] T084 Register the StorageClass and StoragePolicy controllers when the `HostLocalStorage` capability is on (`controllers/storage/controllers.go`), since `StoragePolicyStatus.HostLocal` is what classifies a policy
- [x] T085 [US2] Move the selected-node decision for a `WaitForFirstConsumer` PVC into `kubeutil.GetSelectedNodeForWFFCPVC` (`pkg/util/kube/selected_node.go`). Both volume controllers only fetch the PVC and StorageClass, call it, and annotate the PVC. Tests in `pkg/util/kube/selected_node_test.go`
- [x] T086 `isVMICacheReady` returns an ordinary error when the uncached read of the `VirtualMachineImageCache` fails, and keeps the VM's label, so the reconcile is retried with backoff rather than stopped
- [x] T087 [US2] The legacy volume controller does not report the "VM has no host or zone yet" `NoRequeueNoErr` as an error, and still holds back later attachments. The VM update that sets the host or zone reconciles it again
- [x] T088 A failed host-local PVC lookup in `vmCreateGetStoragePrereqs` sets the VM's `StorageReady` condition to `False`, like the adjacent storage data failure
- [x] T089 Record the epic vmop-3902 in `spec.md` and this file
- [x] T090 Add `model.md` for the API fields, PVC annotations, and group member condition this feature uses

## Phase 13 — Check all PVCs of a group member (GitHub issue 2297)

- [x] T091 [vmop-3902] Limit each member to the zones its PVCs allow in group placement: `vmGroupGetVMPlacementArgs` (`pkg/providers/vsphere/vmprovider_vmgroup.go`) passes `GetPVCZoneConstraints` as `VMPlacementInput.AllowedZones`, and `GroupPlacement` (`pkg/providers/vsphere/placement/group_placement.go`) enforces it. Without this, placing a member again could pick the same wrong zone. Tests in `pkg/providers/vsphere/vmprovider_vmgroup_test.go`
- [x] T092 [vmop-3902] Before a group member is created, `vmGroupCheckPVCZones` (`pkg/providers/vsphere/vmprovider_vmgroup.go`) waits for its `Immediate` PVCs to bind and checks the placed zone against its PVCs, regardless of the capability. Tests in `pkg/providers/vsphere/vmprovider_vm_hostlocal_storage_test.go`
- [x] T093 [vmop-3902] E2E spec for a PVC in another zone added after the group was placed, in `test/e2e/vmservice/vmservice/virtualmachine/vm_group.go`
- [ ] T094 [vmop-3902] Run the T093 spec on a stretched Supervisor with at least 2 zones

## Known limitations

- [x] T029 **Resolved by T046 and T047 on vCenter 9.2.** Originally: host-local placement is not honored for VMs placed via a `VirtualMachineGroup`. `vmCreateDoPlacementByGroup` computes a batch, multi-VM, cross-cluster recommendation that has no notion of a per-VM host constraint — confirmed against real DRS in T039, not just inferred. The per-PVC placement disks from T008 *do* apply to group placement, so storage policies are still accounted for; only the host constraint is missing. Documented as unsupported in `spec.md` at the time
- [ ] T030 A host recommendation is requested only when a feature needs one — instance storage or host-local — rather than always. Making it unconditional is not self-contained: `processPlacementResult` copies any recommended host into `createArgs.HostMoID`, and a non-empty `HostMoID` *pins the create*, so an unconditional request would pin every VM in the system to a specific host. It needs "a host was recommended" separated from "the VM must be created there", as its own change with its own testing. A `TODO` at the call site in `zone_placement.go` records this
