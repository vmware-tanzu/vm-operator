# Feature Specification: Host-Local Storage Support for VM Service

- **Feature branch**: `add-support-for-hostlocalstorage`
- **Created**: 2026-07-25
- **Status**: Draft
- **Epic**: vmop-3902
- **Architecture**: [`architecture.md`](architecture.md)

---

## Summary

VM Service VMs are today always placed onto a *zone/cluster*: `pkg/providers/
vsphere/placement` resolves a namespace/zone to candidate ResourcePools and
lets DRS pick any host within the chosen cluster. This breaks for
**host-local storage** — a direct attached VMFS datastore mounted on a single
ESXi host in the cluster (not a cluster-wide/shared datastore), identified by
the `StorageLocality` capability on its SPBM storage policy. A
VM's disk can only live on the one ESXi host that owns that local datastore,
but VM Operator's placement has no concept of "this specific host." Today, a
VM backed by a host-local PVC can be scheduled onto a host with no access at
all to the datastore the PVC lives on.

This feature adds host-level placement, keyed off the PVC's own CSI/CNS
topology annotations. [`architecture.md`](architecture.md) groups the cases
below into two modes: **host-derived** (case 1, where the host is already known
and the VM follows it) and **operator-selected** (case 2, where no host exists
yet and the volume follows the VM).

1. A PVC whose PV is already `Bound` — the PV's location is fixed, so the VM
   must be pinned to the exact host it lives on.
2. A `Pending` PVC on a `WaitForFirstConsumer` host-local `StorageClass` with
   no host hint yet available anywhere — VM Operator must itself pick a host
   (and, implicitly, a compliant local datastore) the same way it already
   picks a zone, then hand that host to CNS by stamping
   `volume.kubernetes.io/selected-node` on the PVC.
Because a host belongs to exactly one vSphere cluster and one zone, resolving
the host also determines the cluster and zone; no cluster is treated as
"active" or preferred. See `architecture.md` §2.1 and §5.3.

This entire surface remains inert unless the new Supervisor capability
`supports_host_local_storage` (backed by VC FSS `HostLocalStorageSupport`,
wired outside this repository) is activated for the Supervisor.

---

## Reconcile pipeline (big picture)

```
VirtualMachine + PersistentVolumeClaim(s) on a host-local StorageClass
  │
  ├─vmCreateGetStoragePrereqs─▶ hostLocalPVCsForVM   (reads StoragePolicy; failure = ordinary error)
  │
  └─vmCreateDoPlacement / group placement─▶ hostLocalPlacementNeeded  (capability checked by caller)
        │
        ├─ A Bound PVC ────────────────────────────────────────▶ its real disk path goes in the ConfigSpec;
        │                                                        DRS returns the one host that can reach it
        ├─ A Pending PVC already told a host ──────────────────▶ no datastore yet, so wait for it to bind
        ├─ A Pending Immediate PVC (any storage) ──────────────▶ CSI is choosing its datastore, so wait for it to bind
        └─ A Pending/WFFC PVC has no host anywhere ────────────▶ Constraints.NeedHostLocalPlacement = true
                                                                      │
                                                                      ▼
                                          addPVCPlacementDisks adds a policy-tagged
                                          placement-only disk per PVC (excluding the
                                          VM's own disks, i.e. dataSourceRef → VM),
                                          after a disk carrying the VM's own policy
                                                                      │
                                                                      ▼
                                          placement.Placement forces PlaceVmsXCluster
                                          (HostRecommRequired=true) → Result.HostMoRef
                                                                      │
                                                                      ▼
                                          the VM is created on that host; nothing is
                                          recorded about the host on the VM
                                                                      │
                                                                      ▼
                              the provider records the VM's host in status.provider.hostID; the
                              volume controllers map it back to its Supervisor node and stamp
                              PVC.selected-node = node, selected-node-is-zone = "false"
```

---

## User stories

### US1 — DevOps user: VM with an already-bound host-local PVC lands on the right host (Priority: P0)

A DevOps user creates a `VirtualMachine` that references an existing,
`Bound` PVC backed by a host-local `StorageClass`. VM Operator creates the
VM on the exact ESXi host the PV's datastore is mounted on.

**Why P0**: This is the concrete bug being fixed — today the VM can land on
a host with no access to the datastore at all, and VM creation/attachment
fails or the VM cannot see its data.

**Independent test**: Create a host-local `StorageClass`, a PV/PVC pair
bound to a specific host's local datastore, and a VM referencing that PVC.
Assert (via govmomi) the VM's actual ESXi host is the single host that mounts
the datastore the volume lives on.

**Acceptance scenarios**:

1. **Given** `supports_host_local_storage` is enabled and a VM references a
   `Bound` PVC on a host-local `StorageClass` whose volume lives on a datastore
   mounted only by host `H`, **when** the VM is created, **then** it is created
   on `H`, and nothing about the host is recorded on the VM — the volume's disk
   path is re-resolved on every reconcile.
2. **Given** two host-local PVCs on the same VM whose volumes live on
   datastores owned by two different hosts, **when** the VM is created,
   **then** placement yields no recommendation and the VM is not created on a
   host that cannot reach both.
3. **Given** `supports_host_local_storage` is disabled, **when** the same VM
   is created, **then** none of the host-local behavior applies: placement
   does not require a host recommendation, the VM is not required to be
   created on a placement-recommended host, and no host is published to the
   PVC. Placement is exactly as it was before this feature: the VM's PVCs are
   not added to the placement ConfigSpec. Pinning an existing disk by its path
   needs vCenter 9.2, which the capability implies, so an older vCenter is
   never sent a ConfigSpec it does not support.

---

### US2 — DevOps user: VM with a pending, WaitForFirstConsumer host-local PVC gets a compliant host picked automatically (Priority: P0)

A DevOps user creates a `VirtualMachine` referencing a `Pending` PVC on a
`WaitForFirstConsumer` host-local `StorageClass`, with no host hint anywhere
yet. VM Operator selects a host with a datastore compliant with that
`StorageClass`'s storage policy, creates the VM there, and stamps the PVC so
CNS provisions the volume on that same host.

**Why P0**: Without this, VM Operator has no way to satisfy a genuinely
"pick a host for me" WFFC host-local request at all — the PVC's own
annotations carry no host at this point in its lifecycle.

**Independent test**: Create a host-local `WaitForFirstConsumer`
`StorageClass`, a `Pending` PVC on it, and a VM referencing that PVC.
Assert the resulting VM's host has an accessible datastore compliant with
the `StorageClass`'s storage policy, and that the PVC ends up with
`volume.kubernetes.io/selected-node` set to that host's Supervisor node name
and `cns.vmware.com/selected-node-is-zone: "false"`.

**Acceptance scenarios**:

1. **Given** `supports_host_local_storage` is enabled and a VM references a
   `Pending` PVC on a WFFC host-local `StorageClass` with no requested-
   topology hint, **when** the VM is created, **then** VM Operator injects a
   placement-only disk carrying the `StorageClass`'s SPBM policy ID and asks
   `PlaceVmsXCluster` for a host recommendation (`HostRecommRequired=true`),
   so the host DRS returns is one with a compliant datastore.
2. **Given** the VM has been created on a host, **when** the provider next
   reconciles it, **then** it maps that host back to its Supervisor node and
   sets the PVC's `selected-node` to that node with `selected-node-is-zone`
   `"false"` — never `"true"`.
3. **Given** the VM does not yet exist on a host, **when** the same reconcile
   runs, **then** nothing is published to the PVC: the host is not committed
   to anywhere until the VM is actually created on it.
4. **Given** the PVC is on an `Immediate` class, or its data source is the VM
   itself, **when** the provider reconciles, **then** it is left alone — CNS
   needs no node for the former, and the latter is one of the VM's own disks.

---

## Sentinel value semantics

| Annotation | Absent | Set by caller | Set by VM Operator |
|------------|--------|----------------|----------------------|
| `volume.kubernetes.io/selected-node` (on the PVC) | No host published yet | An explicit host for that volume | The host the VM was created on, published once the VM exists; also how a later reconcile recovers the decision |
| `cns.vmware.com/selected-node-is-zone` (on the PVC) | n/a (existing annotation) | n/a — VM Operator only | `"false"` for host-local StorageClasses (vs. the pre-existing `"true"` for zone-based WFFC) |

---

## Edge cases

- A VM with volumes on **both** a host-local `StorageClass` and an ordinary
  zone-based `StorageClass` is unaffected for the zone-based volume. With the
  capability on, every volume's disk path goes into the placement ConfigSpec;
  only the host-local one narrows the result to a single host.
- A PVC's storage policy is its *effective* policy: the
  `VolumeAttributesClass`'s policy when the PVC is under one, otherwise the
  `StorageClass`'s. A PVC is host-local, and its placement disk carries a
  policy, according to that effective policy.
- Only a PVC whose `dataSourceRef` names *this* VM is left out of placement and
  never given a selected node, since its disk is one of the VM's own image
  disks. A PVC whose data source is another VM is treated like any other PVC.
- A Bound host-local PVC whose disk path cannot be resolved from CNS fails
  placement with an ordinary error and is retried, rather than being placed as
  a new disk that DRS could put on any host.
- A group member is created on the host its group placement recorded. Before
  that, the provider checks that the host mounts the datastore of each of the
  member's Bound host-local volumes. If it does not, for example because a
  volume was swapped after the group was placed, the member's `PlacementReady`
  condition in the group's status becomes `False` with reason
  `HostLocalVolumeNotReachable`, the VM's create fails, and the group places
  that member again.
- A group member's PVCs limit its zones as they do for a VM placed on its own, whatever their storage and whether or not the capability is enabled (GitHub issue 2297). This is checked twice, since a PVC can be added after the group was placed:
  - Group placement limits each member to the zones its PVCs allow. If DRS cannot be told about them and recommends another zone, placement is tried once more in the zones that all of the limited members allow, and otherwise fails.
  - Before the member is created, an `Immediate` PVC that is not Bound makes the create wait. If the PVCs do not allow the placed zone, the member's `PlacementReady` condition becomes `False` with reason `VolumeNotAccessibleFromZone`, and the group places it again. The placement is kept, and only the error reported, when a new one could not help: no zone satisfies all of the PVCs, or the VM's zone label is not a zone they allow.
- Multiple host-local volumes on one VM that already live on different hosts
  leave DRS no host that can reach all of them, so placement fails rather than
  creating a VM that cannot attach its disks — see US1 scenario 2.
- A `Pending` PVC on an **Immediate**-binding-mode host-local `StorageClass`
  does not fail — it **waits**. `GetPVCZoneConstraints`' existing "PVC is not
  bound" error blocks placement and is retried, while CNS provisions the
  volume without needing a consumer and picks the host itself. Once the PVC is
  `Bound`, the next reconcile puts its real disk path in the placement
  ConfigSpec, so DRS lands the VM on whichever host CNS chose. This is the path
  VKS/CAPI node volumes take.
  - Consequently, a requested-topology annotation naming a **zone but no
    hostname** deadlocks: CNS cannot satisfy it for host-local storage, and
    placement is meanwhile waiting for the bind that will never happen. Such
    a PVC must either omit the annotation, letting CNS choose, or name a
    hostname.
  - **More than one host-local volume on a VM requires a
    `WaitForFirstConsumer` StorageClass.** Under `Immediate` with no
    requested topology, each volume is provisioned independently and may land
    on a different host — leaving no host that can reach them all, and the
    bound volumes cannot afterwards be moved. Verified on a Supervisor with
    four candidate hosts: a VKS cluster requesting three additional node disks
    on an `Immediate` host-local class had one machine's volumes co-locate and
    the other machine's land on three different hosts, from the same spec.
    This is **not new to host-local storage**: it is the existing behavior of
    `Immediate`-bound zonal volumes applied at host granularity, where
    `GetPVCZoneConstraints` already rejects PVCs whose zone sets do not
    intersect. Host-local storage only makes the case more likely to be
    reached, since a cluster has many hosts whereas most namespaces have a
    single zone.
- **DRS resolves the host; VM Operator does not.** For a volume that already
  exists, its real datastore path is put on that volume's placement-only disk
  in the ConfigSpec, and DRS returns the one host that can reach it. No host
  and no datastore is passed to placement, and nothing about the host is
  derived, recorded, or made immutable — a VM whose create fails is free to be
  placed elsewhere on the next attempt. Host-local placement is issued through
  `PlaceVmsXCluster` with `HostRecommRequired=true`. In vCenter 9.2 and later, it treats a disk whose backing names a full `[ds] path` as an existing disk: the disk stays on that datastore, and only hosts that can reach it are recommended. `PlaceVm` is now used only for instance storage, whose magic disk ID `PlaceVmsXCluster` does not support. vCenter 9.2 is also the release that introduces `HostLocalStorageSupport`, so the `supports_host_local_storage` capability is the only gate.
- **The VM's home stays on a datastore that complies with the VM's own policy.** DRS puts the VM's home on the datastore of the first disk in the ConfigSpec's `deviceChange` that it places itself, and returns it in `files.vmPathName`; a pinned (existing) disk does not count unless every disk is pinned, and `ConfigSpec.vmProfile` plays no part. Before vCenter 9.2, `files.vmPathName` could name any of the VM's datastores when its disks spanned several. A VM with image disks already leads with them. A VM without any (an ISO VM, for example) gets a small placement-only disk carrying the VM's storage class policy ahead of its PVC disks, so a VM with a shared storage class does not end up with its home on a host-local datastore.
- **Every PVC contributes a placement disk, not only host-local ones.** A
  placement-only disk carrying the PVC's storage policy is added for each of
  the VM's PVCs, so the recommendation accounts for all of the VM's storage
  rather than only the VM's own files. A path on shared storage names a
  datastore every host can reach and so constrains nothing, which is why the
  volumes need not be classified first.
- A VM with **both** instance storage volumes and a host-local PVC is not
  supported: instance storage needs placement to choose a host freely, while a
  host-local volume admits only one.
- **VM mobility after create** depends on how the VM itself is provisioned. A
  VM provisioned with a host-local storage class has its home and its disks on
  the host-local datastore and cannot move to another host, since that would
  require a storage vMotion. A VM provisioned with a shared zonal policy that
  also requests a host-local `WaitForFirstConsumer` volume creates and powers
  on normally — DRS picks a host, that host is stamped onto the PVC, and CSI
  provisions there, the same mechanism a host-local storage class uses. **The
  gap is narrower than "unsupported":** nothing pins the VM to that host
  afterward, so if DRS migrates it — for load balancing or host maintenance —
  after its host has been stamped onto the PVC and before the volume is
  attached, the VM can end up unable to reach the volume. The selected node is
  stamped only once, since CSI does not support changing it, and nothing in
  this feature detects or guards against that race.
- **VM Groups** are supported. Group placement sends each member's ConfigSpec, with its bound volumes named by their real paths, in one `PlaceVmsXCluster` call, so each member is limited to the hosts that can reach its own volumes. A member whose host-local PVC was already given a host but is not Bound yet holds up the group's placement until the PVC binds, the same as for a VM placed on its own.
- **VM-VM affinity limits group placement.** DRS places VMs linked by a VM-VM policy together, all or nothing. Members with a VM-VM affinity policy whose host-local volumes are on different hosts cannot be placed, and neither can members with a VM-VM anti-affinity policy whose existing disks are on the same single-host datastore. Both fail with `NoCompatibleHost`. Members without a VM-VM policy are placed independently.
- **Placement faults are all or nothing.** `PlaceVmsXCluster` stops at the first VM it cannot place and returns only that VM's faults, which name the VM, the disk and its datastore (for example `ExistingDiskProfileMismatch`, or `NoCompatibleHost` with `ExistingDiskDatastoreNotAccessible`). The failing member's `PlacementReady` condition shows them, and the other members report that another member could not be placed.
- `VirtualMachineStatus.NodeName` (`api/v1alpha6`) already exists but is the
  host's name in vCenter, not the Supervisor node's name, so it is not reused by
  this feature. `VirtualMachineProviderStatus.HostID` (`status.provider.hostID`)
  is added instead: the observed managed object ID of the host the VM runs on.
  The volume controllers map it to the Supervisor node through the node's
  `vmware-system-esxi-node-moid` annotation and publish that node to the
  pending PVC. No annotation is written on the VirtualMachine.
- Host-local is treated as another flavor of `WaitForFirstConsumer`. The
  volume controllers check for it before the zonal `WaitForFirstConsumer`
  handling, so stamping a host on a host-local PVC does not require the
  `VMWaitForFirstConsumerPVC` capability.
- An `Immediate` PVC that is not Bound yet holds up placement, for a VM placed
  on its own and for a group member alike, whatever its storage. CSI is
  provisioning its volume on a datastore of its own choosing, so placing the VM
  before it binds could pick a host that cannot reach the volume.

---

## Review & acceptance checklist

- [ ] All user stories have at least two Given/When/Then scenarios.
- [ ] Each scenario is independently testable.
- [ ] `supports_host_local_storage` opt-in behavior is specified for every
      user story.
- [ ] Conflicting host-local requirements across volumes on one VM are
      specified as a hard error.
- [ ] The migration race is stated as a narrow, specific gap (a DRS migration
      landing after CNS commits the volume), not as a blanket "unsupported"
      for the shared-zonal-home-plus-host-local-WFFC configuration, which
      creates and provisions normally in the common case.
- [ ] Out-of-scope items (instance storage) are listed.
