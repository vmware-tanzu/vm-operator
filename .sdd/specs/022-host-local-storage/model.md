# Data Model: Host-Local Storage Support for VM Service

- **Spec**: [`spec.md`](./spec.md)
- **Architecture**: [`architecture.md`](./architecture.md)

This feature adds two API fields and reuses two existing PVC annotations. It adds no CRD and no field to a spec: the host a VM's volumes need is derived by DRS from the volumes themselves and is only ever observed, never requested.

## API changes — `api/v1alpha6/virtualmachine_types.go`

### `VirtualMachineProviderStatus` — new field (additive)

```go
// +optional

// HostID describes the observed managed object ID of the ESXi host on
// which the VirtualMachine is scheduled, ex. host-42.
//
// Unlike status.nodeName, which is the host's name in vCenter, this is the
// host's vSphere managed object ID.
HostID string `json:"hostID,omitempty"`
```

- **Writer:** the vSphere provider, in `reconcileStatusPlatform` (`pkg/providers/vsphere/vmlifecycle/update_status.go`), from the VM's `runtime.host`. It is cleared when vCenter reports no host.
- **Readers:** the `volume` and `volumebatch` controllers, via `kubeutil.GetSelectedNodeForWFFCPVC`. They map the host to its Supervisor Node with `kubeutil.GetNodeNameForESXHostMoID`, which matches the Node's `vmware-system-esxi-node-moid` annotation.
- **Why a managed object ID:** `status.nodeName` is the host's vCenter name, which is not the Supervisor Node's name, so it cannot be used to pick a Node.
- **Why under `status.provider`:** it is provider-observed infrastructure state, like `creationTimestamp` beside it.

### Conversion

v1alpha5 has `VirtualMachineProviderStatus` without `HostID`. `Convert_v1alpha6_VirtualMachineProviderStatus_To_v1alpha5_VirtualMachineProviderStatus` (`api/v1alpha5/virtualmachine_conversion.go`) drops it, and `ConvertTo` restores it from the conversion annotation with the rest of the status (`dst.Status = restored.Status`). No other version is affected.

## API changes — `external/infra/api/v1alpha1/storagepolicy_types.go`

### `StoragePolicyStatus` — new fields (additive)

```go
// +optional

// HostLocal is the observed status of host-local storage support for the
// storage policy. It is true when the policy requires that a volume be
// placed on storage attached to, and mounted on, a single ESXi host, which
// means a virtual machine using the volume can only run on that host.
//
// It is unset until the storage policy has been reconciled, so callers can
// tell "not host-local" apart from "not observed yet".
HostLocal *bool `json:"hostLocal,omitempty"`

// +optional

// ObservedGeneration is the generation of the StoragePolicy that the status
// was last computed from.
ObservedGeneration int64 `json:"observedGeneration,omitempty"`
```

- **Writer:** the StoragePolicy controller (`controllers/storage/storagepolicy`), from the SPBM `com.vmware.storage.volumeallocation/StorageLocality` capability (`IsHostLocalStorageCapabilityPolicy` in `pkg/util/vsphere/storage/storage_policy.go`). StoragePolicy objects are created by the StorageClass and VolumeAttributesClass controllers. With the `supports_host_local_storage` capability on, the StorageClass and StoragePolicy controllers are registered even when no other storage feature is enabled.
- **Readers:** `kubeutil.IsHostLocalStorageProfile`, which returns an error while `HostLocal` is unset. A PVC's policy is its *effective* policy: the VolumeAttributesClass's policy when `kubeutil.IsPVCUnderVAC` holds, otherwise the StorageClass's (`kubeutil.GetStoragePolicyIDForPVC`).
- The CRD manifest `config/crd/external-crds/infra.vmware.com_storagepolicies.yaml` is regenerated.

## PVC annotations

The `volume` and `volumebatch` controllers stamp an unbound `WaitForFirstConsumer` PVC attached to a VM with two existing annotations. They are the only writers.

| Annotation | Host-local PVC | Zonal PVC (pre-existing) |
|------------|----------------|--------------------------|
| `volume.kubernetes.io/selected-node` | Name of the Supervisor Node for `status.provider.hostID` | The VM's zone |
| `cns.vmware.com/selected-node-is-zone` | `"false"` | `"true"` |

A PVC whose `dataSourceRef` names this VM is never stamped: its disk is one of the VM's own image disks and is already on the VM.

## `VirtualMachineGroup` member condition

When a group member's recorded placement names a host that cannot reach one of its Bound host-local volumes, the provider sets the member's `PlacementReady` condition in `VirtualMachineGroup.Status.Members` to `False`:

| Field | Value |
|-------|-------|
| `type` | `PlacementReady` |
| `status` | `False` |
| `reason` | `HostLocalVolumeNotReachable` |
| `message` | `group placement host "<host>" cannot reach host-local PVC "<pvc>"` |

When the zone of the recorded placement is not one that the member's PVCs allow, host-local or not, the condition is instead:

| Field | Value |
|-------|-------|
| `type` | `PlacementReady` |
| `status` | `False` |
| `reason` | `VolumeNotAccessibleFromZone` |
| `message` | `group placement zone "<zone>" is not one of the zones the VM's PVCs allow: <zones>` |

The write uses an optimistic lock, since members are a shared list. The VirtualMachineGroup controller then places that member again.

## Internal types

### `storage.VMStorageData` — `pkg/providers/vsphere/storage/storage.go`

| Field | Meaning |
|-------|---------|
| `PVCToPolicyID map[string]string` | Each PVC's effective storage policy ID, keyed by PVC name. Filled by `GetVMStorageData`, read by `addPVCPlacementDisks` and `isHostLocalPVC`. |

### `placement.Constraints` / `placement.Result` — `pkg/providers/vsphere/placement`

| Field | Meaning |
|-------|---------|
| `Constraints.NeedHostLocalPlacement` | The VM has a host-local PVC that has no datastore yet, so placement must recommend a host. |
| `Result.HostLocalPlacement` | The placement was done for host-local storage, so the VM is created on `Result.HostMoRef`. |

## Example YAML

### US1 — a VM using a Bound host-local PVC

```yaml
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: data
  namespace: ns-1
spec:
  storageClassName: hostlocal-policy
  accessModes: [ReadWriteOnce]
  resources:
    requests:
      storage: 10Gi
status:
  phase: Bound
---
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: vm-1
  namespace: ns-1
spec:
  className: best-effort-small
  imageName: vmi-0123456789abcdef
  storageClass: zonal-policy
  volumes:
  - name: data
    persistentVolumeClaim:
      claimName: data
status:
  nodeName: esx-01.example.com
  provider:
    hostID: host-42   # the only host that can reach the volume
```

### US2 — a VM using a pending `WaitForFirstConsumer` host-local PVC

After the VM is created on the host DRS picked, the volume controller stamps the PVC:

```yaml
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: data
  namespace: ns-1
  annotations:
    volume.kubernetes.io/selected-node: esx-01.example.com
    cns.vmware.com/selected-node-is-zone: "false"
spec:
  storageClassName: hostlocal-policy-latebinding
  accessModes: [ReadWriteOnce]
  resources:
    requests:
      storage: 10Gi
```

### A VM group whose member has a host-local PVC

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineGroup
metadata:
  name: group-1
  namespace: ns-1
status:
  members:
  - kind: VirtualMachine
    name: vm-1
    placement:
      zoneID: zone-a
      node: host-42   # the recommended host's managed object ID
    conditions:
    - type: PlacementReady
      status: "True"
```

If `vm-1`'s volume is later found on a datastore that `host-42` does not mount, `PlacementReady` becomes `False` with reason `HostLocalVolumeNotReachable`, and the group is placed again.

## Feature gate

| Capability | `FeatureStates` field | Effect |
|------------|-----------------------|--------|
| `supports_host_local_storage` | `HostLocalStorage` | Enables everything above. It implies vCenter 9.2, the first release where `PlaceVmsXCluster` pins an existing disk named by path. Without it, placement is unchanged: no PVC placement disks are added and no host is required. |
