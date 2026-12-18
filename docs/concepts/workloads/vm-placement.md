# VirtualMachine Placement

VirtualMachine placement determines where and how virtual machines are scheduled across the underlying infrastructure. The placement system evaluates resource availability, constraints, and policies to select optimal locations for VM workloads.

## Overview

The VM placement subsystem coordinates with vSphere to determine the best location for a VirtualMachine based on:

- **Zone Requirements**: Availability zone assignment and distribution
- **Resource Availability**: CPU, memory, and storage capacity across hosts and clusters
- **Storage Placement**: Datastore selection for VM disks and configuration files
- **Host Selection**: Specific host assignment for instance storage or performance requirements
- **Placement Policies**: Administrator-defined rules and constraints

## Placement Requirements

VirtualMachine placement requirements are determined by analyzing the VM's current state and configuration:

### Zone Placement

Zone placement ensures VMs are properly distributed across availability zones for fault tolerance:

- **Required when**: VM lacks a zone label (`topology.kubernetes.io/zone`)
- **Evaluates**: Available resource pools across zones
- **Result**: Assigns VM to optimal zone based on capacity and constraints

### Host Placement

Host placement assigns VMs to specific ESXi hosts when needed:

- **Required when**: VM has instance storage volumes
- **Evaluates**: Host capacity, compatibility, and storage availability
- **Result**: Binds VM to specific host for storage locality

### Datastore Placement

Datastore placement optimizes storage location for VM files:

- **Required when**: FastDeploy feature is enabled
- **Evaluates**: Datastore capacity, performance tiers, and policies
- **Result**: Selects optimal datastore for VM configuration and disks

## Placement Strategies

The placement system employs different strategies based on VM requirements and available candidates:

### Single Cluster Placement (PlaceVm API)

Used for fine-grained placement decisions within a single cluster:

```yaml
# Scenarios using PlaceVm API:
- Non-zonal placement (VM already has zone assigned)
- Single candidate with special requirements (instance storage or FastDeploy)
- Fallback when cross-cluster placement cannot satisfy requirements
```

**Characteristics**:
- Evaluates each cluster individually
- Provides detailed host and datastore recommendations
- Supports all placement requirements including instance storage

### Multi-Cluster Placement (PlaceVmsXCluster API)

Used for zone-level placement across multiple clusters:

```yaml
# Scenarios using PlaceVmsXCluster API:
- Zone placement required with multiple candidates
- Host-local storage (host recommendation required)
- VirtualMachineGroup placement
- No instance storage requirements
- Optimal for comparing options across clusters
```

**Characteristics**:
- Evaluates multiple clusters simultaneously
- Selects best placement across all candidates
- More efficient for zone-level decisions
- Currently limited support for instance storage

### Implied Placement

Used when placement decision is deterministic:

```yaml
# Scenarios using implied placement:
- Single resource pool candidate
- No special placement requirements (no instance storage, FastDeploy disabled)
- VM already fully placed (zone, host, and datastore assigned)
```

**Characteristics**:
- No remote API calls required
- Most efficient placement path
- Direct assignment to single available option

## Placement Process

The placement workflow follows these steps:

### 1. Evaluate Placement Needs

```go
// Determines what types of placement are required
needZonePlacement     = (VM lacks zone label)
needHostPlacement     = (VM has instance storage or host-local storage)
needDatastorePlacement = (FastDeploy enabled)
```

### 2. Identify Candidates

The system discovers available resource pools based on:
- Namespace permissions
- Zone availability
- Resource capacity
- Policy compatibility

### 3. Select Placement Strategy

```mermaid
graph TD
    A[Start Placement] --> B{Placement Needed?}
    B -->|No| C[Return Early]
    B -->|Yes| D{Zone Placement?}
    D -->|No| E[Use PlaceVm API]
    D -->|Yes| F{Multiple Candidates?}
    F -->|No| G{Special Requirements?}
    G -->|No| H[Implied Placement]
    G -->|Yes| E
    F -->|Yes| I[Use PlaceVmsXCluster API]
```

### 4. Apply Recommendations

The selected placement recommendation provides:
- **Resource Pool**: Target resource pool for VM
- **Host** (optional): Specific ESXi host for instance storage
- **Datastore** (optional): Storage location for VM files

## Configuration

### Zone Selection

VMs can influence zone placement through labels:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
  labels:
    topology.kubernetes.io/zone: zone-a  # Request specific zone
spec:
  # VM specification
```

Once set, the zone label is immutable to ensure placement stability.

### Storage Classes

Storage class selection affects placement decisions:

```yaml
spec:
  storageClass: performance-ssd  # Influences datastore selection
```

### Instance Storage

Instance storage volumes require host-level placement:

```yaml
spec:
  hardware:
    instanceStorage:
      volumes:
      - size: 100Gi
```

### Host-Local Storage

When the `supports_host_local_storage` Supervisor capability is enabled, a VM
backed by a `PersistentVolumeClaim` on a host-local `StorageClass` — one backed
by a direct attached VMFS datastore mounted on a single ESXi host — is placed on
the host that can reach the volume, rather than only onto a zone.

Nothing about the host is recorded on the `VirtualMachine`. For a volume that is
already provisioned, its datastore is what determines the host, and only one
host can reach a host-local datastore. For a volume that is not provisioned yet,
DRS chooses a host whose storage satisfies the `StorageClass`'s policy, and once
the VM has been created there, VM Operator stamps that host onto the PVC's
`volume.kubernetes.io/selected-node` so CSI provisions the volume on it. The
host is taken from the VM's `status.provider.hostID`, the managed object ID of
the ESXi host the VM runs on, and mapped to the Supervisor node for that host.

Placement goes through the `PlaceVmsXCluster` API with a host recommendation
required, for a VM placed on its own and for the members of a
`VirtualMachineGroup` alike. Each provisioned volume is sent by its real
datastore path, which DRS keeps in place, recommending only hosts that can reach
it. This requires vCenter 9.2 or later, the release that introduces host-local
storage support; without the capability, placement does not include the VM's
volumes at all. A PVC's storage policy is its `VolumeAttributesClass`'s when it
has one, and its `StorageClass`'s otherwise. Before a group member is created on
the host its group placement recorded, VM Operator checks that the host can
still reach the member's host-local volumes, and has the group place that member
again if it cannot. VMs linked by a VM-VM affinity policy are placed together, so
affine group members whose host-local volumes are on different hosts cannot be
placed; likewise for anti-affine members whose volumes are on the same
host-local datastore.

A host-local PVC's `csi.vsphere.volume-requested-topology` annotation must
therefore either be **omitted** — letting CSI choose the host — or name a
`kubernetes.io/hostname`. Naming only a zone cannot be satisfied for host-local
storage and leaves the volume unprovisioned.

#### Attaching more than one host-local volume

A VM with more than one host-local volume **must** use a
`WaitForFirstConsumer` host-local `StorageClass` — by convention the
`-latebinding` variant of the `Immediate` one, sharing its storage policy. Only
then does VM Operator select the host and stamp it on every host-local PVC, so
all of the volumes land together.

With an `Immediate` class each volume is provisioned independently, and CSI may
place them on different hosts. No host can then reach all of the VM's disks, so
the VM is rejected rather than mis-placed — and because a provisioned
host-local volume cannot be moved, the VM never becomes creatable. A single
host-local volume is unaffected, since one volume cannot disagree with itself.

For a VKS cluster, name the late-binding class on each entry of the `volumes`
variable, including any worker-pool `overrides`:

```yaml
    variables:
      - name: storageClass
        value: host-local-vmfs          # the VM's own files; not a PVC
      - name: volumes
        value:
          - name: vol-1
            mountPath: /var/lib/containerd-1
            storageClass: host-local-vmfs-latebinding
            capacity: 20Gi
          - name: vol-2
            mountPath: /var/lib/containerd-2
            storageClass: host-local-vmfs-latebinding
            capacity: 20Gi
```

The top-level `storageClass` variable selects where the VM's own files go and is
resolved by placement rather than by a PVC, so its binding mode is irrelevant.

## Status and Conditions

Placement results are reflected in the VM's status:

### Zone Assignment

```yaml
status:
  zone: zone-a  # Assigned availability zone
```

### Host Assignment

```yaml
metadata:
  annotations:
    vmoperator.vmware.com/host-moref: host-123  # Assigned host
```

### Placement Conditions

The `VirtualMachineConditionPlacementReady` condition indicates placement status:

```yaml
status:
  conditions:
  - type: VirtualMachineConditionPlacementReady
    status: True
    reason: PlacementSatisfied
```

Common condition reasons:
- `PlacementSatisfied`: VM successfully placed
- `NoAvailableHosts`: No hosts meet requirements
- `InsufficientResources`: Resource constraints prevent placement
- `PlacementError`: Error during placement operation

## Best Practices

### Zone Distribution

- Deploy VMs across multiple zones for high availability
- Use VM affinity rules to control zone placement relationships
- Monitor zone capacity to ensure balanced distribution

### Resource Planning

- Ensure adequate resources across placement targets
- Consider resource reservations in placement decisions
- Monitor placement success rates and adjust capacity

### Performance Optimization

- Use instance storage for I/O intensive workloads requiring storage locality
- Enable FastDeploy for improved deployment performance
- Consider network topology in placement decisions

## Troubleshooting

### Common Issues

**VM stuck in pending state**:
- Check zone resource availability
- Verify storage class compatibility
- Review placement conditions for specific errors

**Placement failures**:
- Examine VM events for detailed error messages
- Verify namespace resource quotas
- Check infrastructure capacity and health

**Suboptimal placement**:
- Review affinity/anti-affinity rules
- Verify resource pool configuration
- Check for placement constraint conflicts

### Debugging Commands

```shell
# Check VM placement status
kubectl describe vm -n <namespace> <vm-name>

# View placement-related events
kubectl get events -n <namespace> --field-selector involvedObject.name=<vm-name>

# Check available zones
kubectl get nodes -L topology.kubernetes.io/zone

# View resource pool capacity
kubectl get resourcequota -n <namespace>
```

## Advanced Topics

### Custom Placement Policies

Administrators can define placement policies through:
- Resource pool configuration
- DRS rules and groups
- Storage policies
- Network policies

### Placement Constraints

Various constraints influence placement:
- Hardware requirements (GPU, vTPM)
- License restrictions
- Compliance policies
- Performance SLAs

### Integration with vSphere

The placement system leverages vSphere capabilities:
- Distributed Resource Scheduler (DRS)
- Storage DRS
- vSphere zones and clusters
- Host profiles and compliance

For detailed implementation specifics and API references, see the [placement implementation documentation](https://github.com/vmware-tanzu/vm-operator/blob/main/pkg/providers/vsphere/placement/).