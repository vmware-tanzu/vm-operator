# VirtualMachineGroup

VirtualMachineGroup resources enable coordinated management of multiple VirtualMachines, providing capabilities for grouped power operations, boot sequencing, placement decisions, and affinity rules.

## Overview

A VirtualMachineGroup is a namespace-scoped Kubernetes resource that:

- Groups VMs together for coordinated management
- Controls power states across multiple VMs
- Defines boot order and startup sequences
- Enables affinity/anti-affinity rules for member VMs
- Provides placement recommendations and status tracking
- Supports hierarchical group structures

## Creating a VirtualMachineGroup

### Basic Group

A simple group that manages multiple VMs:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineGroup
metadata:
  name: my-application-group
  namespace: production
spec:
  powerState: PoweredOn
  bootOrder:
  - members:
    - name: my-vm-1
      kind: VirtualMachine
    - name: my-vm-2
      kind: VirtualMachine
```

### Group with Boot Order

Define a startup sequence for multi-tier applications:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineGroup
metadata:
  name: three-tier-app
  namespace: production
spec:
  powerState: PoweredOn
  bootOrder:
  # First: Start the database tier
  - members:
    - name: postgres-primary
      kind: VirtualMachine
    - name: postgres-replica
      kind: VirtualMachine

  # Second: Start the application tier
  - members:
    - name: app-server-1
      kind: VirtualMachine
    - name: app-server-2
      kind: VirtualMachine
    - name: app-server-3
      kind: VirtualMachine
    powerOnDelay: 30s  # Wait 30 seconds after the database tier is powered on
    powerOffDelay: 15s  # When powering off, wait 15 seconds after the web tier is powered off

  # Third: Start the web tier
  - members:
    - name: nginx-1
      kind: VirtualMachine
    - name: nginx-2
      kind: VirtualMachine
    powerOnDelay: 20s  # Wait 20 seconds after the application tier is powered on
    # The web tier powers off first, so powerOffDelay has no effect on it
```

## Joining VMs to a Group

VirtualMachines join a group by setting their `spec.groupName` field:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: app-server-1
  namespace: production
spec:
  groupName: three-tier-app  # Join the group
  className: my-vm-class
  imageName: ubuntu-22.04
  storageClass: fast-ssd
  affinity:
    vmAntiAffinity:
      preferredDuringSchedulingPreferredDuringExecution:
      - labelSelector:
          matchLabels:
            tier: app
        topologyKey: kubernetes.io/hostname
```

## Boot Order Specification

The `bootOrder` field defines how VMs should be started:

### Boot Groups
- VMs are organized into sequential boot groups
- Each group contains one or more members
- All members in a group start simultaneously

### Delays
- Optional delay in each boot group before powering on the members
- Ensures dependencies are ready before proceeding
- Specified as a duration string (e.g., "30s", "1m", "90s")

### Member Types
Boot order members can be:

- **VirtualMachine**: Individual VM instances
- **VirtualMachineGroup**: Nested groups (for hierarchical structures)

Example with mixed member types:

```yaml
bootOrder:
- members:
  - name: infrastructure-group
    kind: VirtualMachineGroup  # Another group
- members:
  - name: database-vm
    kind: VirtualMachine
  - name: cache-vm
    kind: VirtualMachine
  powerOnDelay: 1m  # Wait 1 minute after infrastructure-group is powered on
```

## Power State Management

### Group Power Operations

Setting `spec.powerState` on a group affects all members:

```yaml
spec:
  powerState: PoweredOn   # Powers on all members following boot order
  # or
  powerState: PoweredOff  # Powers off all members following boot order in reverse
  # or
  powerState: Suspended   # Suspends all members immediately
```

### Power State Synchronization

- Members automatically sync to the group's power state
- New members added to a powered-on group will be powered on
- Power on operations process boot groups in order, one at a time: a boot group powers on only after the previous boot group is powered on, and its optional `powerOnDelay` counts from that time (see [Power-On Ordering](vm.md#power-on-ordering))
- Power off operations process boot groups in reverse order, one at a time: a boot group powers off only after the group before it in the power-off sequence is powered off, and its optional `powerOffDelay` counts from that time (see [Power-Off Ordering](vm.md#power-off-ordering))

### Individual VM Power Control

When a VM belongs to a group:

- Group power state takes precedence
- Individual VM power state changes may be overridden
- Best practice: manage power at the group level

## Hierarchical Groups

Groups can belong to other groups, creating hierarchies:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineGroup
metadata:
  name: database-tier
  namespace: production
spec:
  groupName: parent-application-group  # This group belongs to another
  powerState: PoweredOn
  bootOrder:
  - members:
    - name: postgres-primary
      kind: VirtualMachine
  - members:
    - name: postgres-replica-1
      kind: VirtualMachine
    - name: postgres-replica-2
      kind: VirtualMachine
    powerOnDelay: 10s
```

### Parent Group Example

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineGroup
metadata:
  name: parent-application-group
  namespace: production
spec:
  powerState: PoweredOn
  bootOrder:
  - members:
    - name: database-tier
      kind: VirtualMachineGroup  # Child group
  - members:
    - name: application-tier
      kind: VirtualMachineGroup
    powerOnDelay: 1m  # Wait 1 minute after every VM in the database tier is powered on
  - members:
    - name: web-tier
      kind: VirtualMachineGroup
    powerOnDelay: 30s  # Wait 30 seconds after every VM in the application tier is powered on
```

## Affinity and Anti-Affinity

Refer to the [VirtualMachine Affinity](./vm.md#affinity) page for more details.

## Status and Conditions

### Group Status

Monitor the group's operational state:

```yaml
status:
  members:
  - name: database-vm
    kind: VirtualMachine
    conditions:
    - type: GroupLinked
      status: "True"
    - type: PowerStateSynced
      status: "True"
    - type: PlacementReady
      status: "True"
    placement:
      pool: resgroup-77
      zoneID: domain-c36
    powerState: PoweredOn
    uid: fd2aaac9-cd69-4a0b-9822-39125e5a7883
  lastUpdatedPowerStateTime: "2024-01-15T10:30:00Z"
  conditions:
  - type: Ready
    status: "True"
```

### Member Conditions

Each member reports these conditions:

| Condition | Description |
|-----------|-------------|
| `GroupLinked` | Member VM has `spec.groupName` set to this group |
| `PowerStateSynced` | Member's power state matches group's desired state |
| `PlacementReady` | Placement decision is available for the member |

A member's placement respects the zones of its `PersistentVolumeClaims`: the zones a Bound PVC is accessible from, and the zones a pending `WaitForFirstConsumer` PVC requests. A pending PVC with `Immediate` binding must be Bound before the member is placed or created.

A PVC may be added to a member after the group has placed it, but before its VM is created. If the PVC does not allow the placed zone, `PlacementReady` becomes `False` with reason `VolumeNotAccessibleFromZone`, and the group places the member again. If no zone satisfies all of the member's PVCs, the VM is not created, and its own `PlacementReady` condition shows the error.

### Group Conditions

| Condition | Description |
|-----------|-------------|
| `Ready` | All members are in their desired state |

## Use Cases

### 1. Multi-Tier Applications

Manage complex applications with dependencies:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineGroup
metadata:
  name: e-commerce-platform
spec:
  bootOrder:
  - members:
    - name: mysql-primary
    - name: redis-cache
  - members:
    - name: catalog-service
    - name: inventory-service
    - name: payment-service
    powerOnDelay: 30s
  - members:
    - name: api-gateway
    - name: web-frontend
    powerOnDelay: 20s
```

### 2. Development Environments

Quick spin-up/down of complete dev stacks:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineGroup
metadata:
  name: dev-environment
spec:
  powerState: PoweredOff  # Default off to save resources
  bootOrder:
  - members:
    - name: dev-db
    - name: dev-cache
  - members:
    - name: dev-app
    - name: dev-worker
    powerOnDelay: 20s
```

### 3. Disaster Recovery

Coordinate failover scenarios:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineGroup
metadata:
  name: dr-site
spec:
  powerState: PoweredOff  # Standby state
  bootOrder:
  - members:
    - name: dr-database-primary
  - members:
    - name: dr-app-1
    - name: dr-app-2
    powerOnDelay: 30s
  - members:
    - name: dr-load-balancer
    powerOnDelay: 20s
```

## Best Practices

### Design Considerations

1. **Group Size**: Keep groups manageable (10-20 VMs max for optimal performance)
2. **Boot Delays**: Use minimum necessary delays to reduce startup time
3. **Hierarchy Depth**: Limit to 2-3 levels for maintainability
4. **Naming**: Use clear, descriptive names indicating purpose

### Operational Guidelines

1. **Power Management**:
    - Always use group-level power control when possible
    - Monitor member conditions for sync issues
    - Test boot sequences in non-production first

2. **Affinity Rules**:
    - Design rules considering group membership changes
    - Balance between performance and availability

3. **Boot Order**:
    - Group independent services together
    - Account for service initialization time in delays
    - Document dependencies clearly

### Troubleshooting

Common issues and solutions:

| Issue | Cause | Solution |
|-------|-------|----------|
| Boot order not followed | Members not in group | Verify all VMs have correct `groupName` |
| Power state not syncing | Conflicting individual settings | Check member conditions and remove individual power settings |
| Placement not optimal | Missing affinity rules | Add appropriate affinity/anti-affinity rules |

## Migration from Individual VMs

To migrate existing VMs to group management:

1. Create the VirtualMachineGroup resource
2. Update VM specs to include `groupName`
3. Remove individual power state settings
4. Add affinity rules as needed
5. Test boot order in staging
6. Apply power state at group level

## API Reference

For detailed API specifications, see:

- VirtualMachineGroup CRD documentation
- VirtualMachine `spec.groupName` field documentation
- Affinity rules documentation

## Related Resources

- [VirtualMachine](./vm.md) - Core VM resource documentation
- [VirtualMachine Affinity](./vm.md#affinity) - Detailed affinity rules
- [VirtualMachine Power Management](./vm.md#power-management) - Power state details
