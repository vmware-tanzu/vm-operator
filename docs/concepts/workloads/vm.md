# VirtualMachine

_VirtualMachines_ (VM) represent a collection of virtual hardware combined with one or more virtual disk images that can be managed using a Kubernetes cluster, such as vSphere Supervisor, and are scheduled on a VMware hypervisor, such as vSphere.

## What is a VM?

VMware [defines](https://www.vmware.com/topics/glossary/content/virtual-machine.html) a VM as:

> a compute resource that uses software instead of a physical computer to run programs and deploy apps. One or more virtual “guest” machines run on a physical “host” machine. Each virtual machine runs its own operating system and functions separately from the other VMs, even when they are all running on the same host.

The VM Operator `VirtualMachine` API enables the lifecycle-management of a VM on an underlying hypervisor. A VM resource's virtual hardware is derived from a [`VirtualMachineClass`](./vm-class.md) (VM Class) and a [`VirtualMachineImage`](../images/vm-image.md) (VM Image) supplies the VM's disk(s).

## Using VMs

The following is an example of a `VirtualMachine` resource that bootstraps a Photon OS image using [Cloud-Init](https://cloudinit.readthedocs.io/):

```yaml title="vm-example.yaml"
--8<-- "./docs/concepts/workloads/vm-example.yaml"
```

!!! note "Customizing a Guest"

    Please see [this section](./guest.md) for more information on the available bootstrap providers that may be used to bootstrap a guest's host name, network, and further customize the operating system.

To create the VM shown above, run the following command (replacing `<NAMESPACE>` with the name of the [`Namespace`](https://kubernetes.io/docs/concepts/overview/working-with-objects/namespaces/) in which to create the VM):

```shell
kubectl apply -n <NAMESPACE> -f ${{ config.repo_url_raw }}/main/docs/concepts/workloads/vm-example.yaml
```

## Working with VMs

VMs are scheduled to run on a [`Node`](https://kubernetes.io/docs/concepts/architecture/nodes/) in the cluster. Regardless where VM Operator is running, the `Node` represents an underlying hypervisor. For example, on vSphere Supervisor a `Node` represents an ESXi host.

The VM remains on that `Node` until the VM resource is deleted or, if supported by the underlying platform, the VM is rescheduled on another `Node` via live-migration (ex. vMotion). There may also be situations where a VM cannot be rescheduled with live-migration due to some hardware dependency. In these instances, depending on how the infrastructure administrator has configured the platform, the VM may be automatically or manually powered off and then powered on again on a compatible `Node` if one is available. If no other `Nodes` can support the VM, its controller will continue to try powering on the VM until such time a compatible `Node` becomes available.

The name of a VM must be a valid [DNS subdomain](https://kubernetes.io/docs/concepts/overview/working-with-objects/names#dns-subdomain-names) value, but this can produce unexpected results for the VM's host name. For best compatibility, the name should follow the more restrictive rules for a [DNS label](https://kubernetes.io/docs/concepts/overview/working-with-objects/names#dns-label-names).

### VM Placement

When a VM is created, the placement system determines the optimal location for the workload based on available resources, policies, and constraints. The placement process considers:

* **Zone placement** for availability zone assignment
* **Host placement** for instance storage requirements
* **Datastore placement** for storage optimization

The placement system uses different strategies depending on requirements:
* Single-cluster placement for detailed host and datastore selection
* Multi-cluster placement for zone-level decisions across clusters
* Implied placement when only one viable option exists

For detailed information about VM placement, including configuration options, troubleshooting, and advanced topics, see [VirtualMachine Placement](./vm-placement.md).

### VM Image

The `VirtualMachineImage` is a namespace-scoped resource from which a VM's disk image(s) is/are derived. This is why the name of a `VirtualMachineImage` resource must be specified when creating a new VM from OVF. It is also possible to deploy a new VM with the cluster-scoped `ClusterVirtualMachineImage` resource. The following commands may be used to discover the available images:

=== "Get images for a namespace"

    ```shell
    kubectl get -n <NAMESPACE> vmimage
    ```

=== "Get images for a cluster"

    ```shell
    kubectl get clustervmimage
    ```

For more information on `VirtualMachineImage` and `ClusterVirtualMachineImage` resources, please see the documentation for [`VirtualMachineImage`](../images/vm-image.md).

### VM Class

A `VirtualMachineClass` is a namespace-scoped resource from which a VM's virtual hardware is derived. This is why the name of a `VirtualMachineClass` is required when creating a VM. The `VirtualMachineClass` resources available in a given namespace may be discovered with:

```shell
kubectl get -n <NAMESPACE> vmclass
```

For more information on `VirtualMachineClass` resources, please see the documentation for [`VirtualMachineClass`](./vm-class.md).

### Storage Class

A `StorageClass` is a cluster-scoped resource that defines a VM's storage policy and is required to create a new VM. The following command may be used to discover a cluster's available `StorageClass` resources:

```shell
kubectl get storageclass
```

For more information on `StorageClass` resources, please see the documentation for [`StorageClass`](https://kubernetes.io/docs/concepts/storage/storage-classes/).

### Encryption Class

An `EncryptionClass`  is a namespace-scoped resource that defines the key provider and key used to encrypt a VM. The following command may be used to discover a namespace's available `EncryptionClass` resources:

```shell
kubectl get -n <NAMESPACE> encryptionclass
```

For more information on `EncryptionClass` resources, please see the [Encryption](#encryption) section below.

### vSphere Policies

A `ComputePolicy` is a namespace-scoped resource from the `vsphere.policy.vmware.com/v1alpha1` API group that defines vSphere compute policies that can be applied to VMs. These policies control various aspects of VM placement, resource allocation, and operational behavior. The following command may be used to discover a namespace's available `ComputePolicy` resources:

```shell
kubectl get -n <NAMESPACE> computepolicy
```

For more information on vSphere policies and how to apply them to VMs, please see the [vSphere Policies](#vsphere-policies-1) section below.

## Hardware

### Configuration

Virtual machines deployed and managed by VM Operator support _all_ the same hardware and configuration options as any other VM on vSphere. The only difference is from where the hardware/configuration information is derived:

* **Disks** come from an admin or DevOps curated [VM image](#vm-image).
* **Hardware** comes from an admin-curated [VM class](#vm-class) as well as the DevOps-provided VM specification.

As long as they are specified in the VM class, features such as virtual GPUs, device groups, and SR-IOV NICs are all supported.

### Controllers

A `VirtualMachine` supports multiple types of storage controllers, each with specific capabilities and limitations. Controllers can be explicitly configured in the `spec.hardware` section or automatically provisioned when attaching volumes and CD-ROMs.

#### Controller Types

The following controller types are supported:

| Type | Max Controllers | Max Slots per Controller | Reserved Unit | Notes |
|------|:---------------:|:------------------------:|:-------------:|-------|
| IDE | 2 | 2 | N/A | Typically used for CD-ROM devices |
| NVME | 4 | 64 | N/A | High-performance storage option |
| SATA | 4 | 30 | N/A | Also used for CD-ROM devices |
| SCSI | 4 | Varies by type | 7 | See SCSI Controller Types below |

#### SCSI Controller Types

SCSI controllers support different adapter types, each with varying capacity:

| SCSI Type | Max Slots | Available Slots |
|-----------|:---------:|:---------------:|
| ParaVirtual | 65 | 64 |
| BusLogic | 16 | 15 |
| LsiLogic | 16 | 15 |
| LsiLogicSAS | 16 | 15 |

!!! note
    SCSI controllers occupy unit number 7 on their own bus, reducing the available slots by one.

#### Controller Sharing Modes

Controllers support different controller sharing modes for specialized workloads:

| Controller Sharing Mode | Supported Controllers | Description |
|-------------------------|----------------------|-------------|
| None | SCSI, NVME | No sharing (default for most controllers) |
| Physical | SCSI, NVME | Physical bus sharing for cluster workloads (e.g., Microsoft WSFC) |
| Virtual | SCSI | Virtual bus sharing for multi-writer scenarios |

#### Configuring Controllers

Controllers can be explicitly configured in the `spec.hardware` section:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
spec:
  hardware:
    scsiControllers:
    - busNumber: 0
      sharingMode: None
      type: ParaVirtual
    - busNumber: 1
      sharingMode: Physical
      type: ParaVirtual
    sataControllers:
    - busNumber: 0
    nvmeControllers:
    - busNumber: 0
      sharingMode: None
```

When controllers are not explicitly specified, they are automatically created as needed when volumes or CD-ROMs are attached. For example, when adding a volume without specifying a controller, a ParaVirtual SCSI controller with `sharingMode: None` will be created if no SCSI controller with available slots exists (and the maximum of 4 SCSI controllers has not been reached).

The mutation webhook applies the following logic when creating controllers automatically:

* **Default volumes**: Creates a ParaVirtual SCSI controller with `sharingMode: None`
* **OracleRAC volumes**: Creates a ParaVirtual SCSI controller with `sharingMode: None` (note: the volume itself has `sharingMode: MultiWriter`)
* **MicrosoftWSFC volumes**: Creates a ParaVirtual SCSI controller with `sharingMode: Physical`

### Status

Information about the hardware being used (ex. CPU, memory, vGPUs, controllers, etc.) can be gleamed from the VM's status, ex.:

```yaml
status:
  hardware:
    cpu:
      reservation: 1000
      total: 4
    memory:
      reservation: 1024M
      total: 2048M
    vGPUs:
    - migrationType: None
      profile: grid_p40-1q
      type: Nvidia
    - migrationType: Enhanced
      profile: grid_p40-2q
      type: Nvidia
    controllers:
    - busNumber: 0
      deviceKey: 1000
      type: SCSI
      devices:
      - type: Disk
        unitNumber: 0
      - type: Disk
        unitNumber: 1
    - busNumber: 1
      deviceKey: 1001
      type: IDE
      devices:
      - type: CDROM
        unitNumber: 0
```

The `status.hardware.controllers` field provides visibility into the actual controller configuration on the VM, including:

* The controller's bus number and type
* The vSphere device key for the controller
* A list of devices (disks and CD-ROMs) attached to each controller with their unit numbers

Examples of other hardware (ex. storage, vTPMs, etc.) in the status are illustrated throughout this page.

## Schema Upgrades

When VM Operator is upgraded with new capabilities, existing VMs are automatically upgraded to support new features through a schema upgrade process. This process ensures that VMs created with older versions of VM Operator can take advantage of new functionality.

### Upgrade Annotations

The system tracks schema upgrades using annotations on the VM:

- `vmoperator.vmware.com/upgraded-to-build-version`: The VM Operator build version the VM has been upgraded to
- `vmoperator.vmware.com/upgraded-to-schema-version`: The API schema version the VM has been upgraded to
- `vmoperator.vmware.com/upgraded-to-feature-version`: A bitmask indicating which feature-specific upgrades have been applied

### Storage-Related Upgrades

When storage management capabilities are enhanced, existing VMs undergo automatic upgrades:

#### Unmanaged Disk Discovery

For VMs deployed before enhanced storage APIs were available:

1. The system scans the VM's hardware configuration to discover any disks not currently represented in `spec.volumes`
2. A disk is considered "unmanaged" if there's no `spec.volumes` entry with matching `controllerType`, `controllerBusNumber`, and `unitNumber`
3. Each discovered disk is added to `spec.volumes` with:
    - A generated name (e.g., `disk-<uuid>`)
    - The current controller placement (`controllerType`, `controllerBusNumber`, `unitNumber`)
    - The disk's current configuration (disk mode, volume sharing mode)
4. PVCs are automatically created for these disks through the [registration process](#automatic-pvc-creation-for-image-disks)

This upgrade is tracked with the `VirtualMachineUnmanagedVolumesBackfilled` condition in `vm.status.conditions`.

#### Linked Clone Promotion

For VMs deployed as linked clones (common with instant clone deployments or when deploying from Content Library templates):

1. The system detects linked clone relationships by examining disk backing information
2. Linked clone disks can be promoted to independent disks, breaking the dependency on the parent
3. This promotion happens automatically during the registration process for environments where independent disk management is preferred

### Monitoring Upgrades

To check if a VM has been upgraded:

```bash
kubectl get vm <vm-name> -n <namespace> -o jsonpath='{.metadata.annotations}' | jq
```

Look for the upgrade-related annotations to see the current upgrade status.

### Upgrade Conditions

The following conditions indicate the status of storage-related upgrades:

| Condition | Meaning |
|-----------|---------|
| `VirtualMachineUnmanagedVolumesBackfilled` | Indicates whether unmanaged disks have been added to `spec.volumes` |
| `VirtualMachineUnmanagedVolumesRegistered` | Indicates whether PVCs have been created for all unmanaged disks |

Check these conditions to monitor the progress of automatic disk registration:

```bash
kubectl get vm <vm-name> -n <namespace> -o jsonpath='{.status.conditions[?(@.type=="VirtualMachineUnmanagedVolumesBackfilled")]}' | jq
kubectl get vm <vm-name> -n <namespace> -o jsonpath='{.status.conditions[?(@.type=="VirtualMachineUnmanagedVolumesRegistered")]}' | jq
```

## Updating a VM

It is possible to update parts of an existing `VirtualMachine` resource. Some fields are completely immutable while some _can_ be modified depending on the VM's power state and whether or not the field has already been set to a non-empty value. The following table highlights what fields may or may not be updated and under what conditions:

| Update | Description | While Powered On | While Powered Off | Not Already Set |
|--------|-------------|:----------------:|:-----------------:|:---------------:|
| `spec.imageName` | The name of the `VirtualMachineImage` that supplies the VM's disk(s) | ✗ | ✗ | _NA_ |
| `spec.className` | The name of the `VirtualMachineClass` that supplies the VM's virtual hardware | ✓ | ✓ | _NA_ |
| `spec.powerState` | The VM's desired power state | ✓ | ✓ | _NA_ |
| `spec.policies` | The list of vSphere policies to apply to the VM | ✓ | ✓ | _NA_ |
| `metadata.labels.topology.kubernetes.io/zone` | The desired availability zone in which to schedule the VM | x | x | ✓ |
| `spec.hardware.cdrom[].name` | The name of the CD-ROM device to mount ISO in the VM | x | ✓ | _NA_ |
| `spec.hardware.cdrom[].image` | The reference to an ISO type `VirtualMachineImage` or `ClusterVirtualMachineImage` to mount in the VM | x | ✓ | _NA_ |
| `spec.hardware.cdrom[].connected` | The desired connection state of the CD-ROM device | ✓ | ✓ | _NA_ |
| `spec.hardware.cdrom[].allowGuestControl` | Whether the guest OS is allowed to connect/disconnect the CD-ROM device | ✓ | ✓ | _NA_ |

Some of a VM's hardware resources are derived from the policies defined by your infrastructure administrator, others may be influenced directly by a user.

## Deleting a VM

### Delete Check

The annotation `delete.check.vmoperator.vmware.com/<COMPONENT>: <REASON>` may be applied to new or existing VMs in order to prevent the VM from being deleted until the annotation is removed.

This allows external components to participate in a VM's delete event. For example, there may be an external service that watches all `VirtualMachine` objects and deletes Computer objects in Active Directory for VMs being deleted, and needs to ensure the VM is not removed on the underlying hypervisor until its Computer object is deleted. This service can use a mutation webhook to apply the annotation to new VMs, only removing it once the Computer object is deleted in Active Directory.

There may be multiple instances of the annotation on a VM, hence its format:

```yaml
delete.check.vmoperator.vmware.com/<COMPONENT>: <REASON>
```

For example:

```yaml
annotations:
  delete.check.vmoperator.vmware.com/ad: "waiting on computer object"
  delete.check.vmoperator.vmware.com/net: "waiting on net auth"
  delete.check.vmoperator.vmware.com/app1: "waiting on app auth"
```

All check annotations must be removed before a VM can be deleted.

This annotation may only be added, modified, or removed by privileged users. This is to prevent a non-privileged from creating a situation where the VM cannot be deleted.

Non-privileged users cannot remove the annotation is because it is designed to be used by external services that want to _ensure_ the underlying VM is not deleted until some external condition is met. If a non-privileged user could bypass this, it would defeat the purpose of the annotation.

## CPU and Memory

### Configuration

CPU and memory of a VM are derived from the `VirtualMachineClass` resource used to deploy the VM. Specifically, the `spec.configSpec.numCPUs` and `spec.configSpec.memoryMB` properties in the `VirtualMachineClass` resource dictate the number of CPUs and amount of memory allocated to the VM.

Additionally, an administrator might also define certain policies in a `VirtualMachineClass` resource in the form of resource [reservations](https://docs.vmware.com/en/VMware-vSphere/7.0/com.vmware.vsphere.resmgmt.doc/GUID-8B88D3D8-E9D9-4C05-A065-B3DE1FFFB401.html) or [limits](https://docs.vmware.com/en/VMware-vSphere/7.0/com.vmware.vsphere.resmgmt.doc/GUID-117972E3-F5D3-4641-9EAC-F9DD2B0761C3.html). These are vSphere constructs reserve or set a ceiling on resources consumed by a VM. Users may view these policies by inspecting the `spec.configSpec.cpuAllocation` and `spec.configSpec.memoryAllocation` fields of a `VirtualMachineClass` resource.

For an example, consider the following VM Class:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineClass
metadata:
  name: my-vm-class
spec:
  configSpec:
    _typeName: VirtualMachineConfigSpec
    cpuAllocation:
      _typeName: ResourceAllocationInfo
      limit: 400
      reservation: 200
    memoryAllocation:
      _typeName: ResourceAllocationInfo
      limit: 2048
      reservation: 1024
  hardware:
    cpus: 2
    memory: 4Gi
```

A VM created with this VM class will have 2 CPUs and 4 GiB of memory. Additionally, the VM will be created with a guaranteed CPU bandwidth of 200MHz and 1024 MB of memory. The CPU bandwidth of the VM will never be allowed to exceed 400MHz and the memory will not exceed 2GB.

!!! note "Units for CPU reservations/limits are in MHz"

    Please note that the units for CPU are different in hardware and reservations/limits. Virtual hardware is specified in units of vCPUs, whereas CPU reservations/limits are in MHz. Memory can be specified in MiB, GiB, whereas memory reservations/limits are always in MB.

### Status

The configured CPU and memory may be gleamed from the VM's status as well:

```yaml
status:
  hardware:
    cpu:
      reservation: 1000
      total: 4
    memory:
      reservation: 1024M
      total: 2048M
```

### Resizing

The VM's `spec.ClassName` field can be edited to point to a different class, causing the VM's virtual hardware configuration to be updated to the new class.

!!! note "CPU/Memory Resize Only"

   Currently, only CPU and Memory, and their associated limits and reservations, are updated during a resize. This may change in the future, but at this time, other fields from the class ConfigSpec are not updated during a resize.

The VM must either be powered off or transitioning from powered off to powered on to be resized.

By default, the VM will be resized once to reflect the new class. That is, if the `VirtualMachineClass` itself is later updated, the VM will not be resized again. The `vmoperator.vmware.com/same-vm-class-resize` annotation can be added to a VM to resize the VM as the class itself changes.

#### ClassConfigurationSynced Condition

The condition `VirtualMachineClassConfigurationSynced` is used to report whether or not the VM's configuration was synchronized to the class.
If the configuration it, then the condition will be:

```yaml
status:
  conditions:
  - type: VirtualMachineClassConfigurationSynced
    status: True
```
When `VirtualMachineClassConfigurationSynced` has `status: False`, the `reason` field may be set to one of the following values:

| Reason             | Description                                                                                                                                  |
|--------------------|----------------------------------------------------------------------------------------------------------------------------------------------|
| `ClassNotFound`    | The resource specified with the `spec.className` field cannot be found.                                                                      |
| `ClassNameChanged` | The resource specified with the `spec.className` field has been changed, and a resize will be performed at the next appropriate power state. |
| `SameClassResize`  | The resource pointed to by the `spec.className` field has been updated, and a resize will be performed at the next appropriate power state.   |

If the condition is ever false, please refer first to the condition's `reason` field and then `message` for more information.

### Compute Reconfiguration

Several optional fields are available for workloads that require fine-grained, direct control over compute resources: `spec.cpu`, `spec.memory`, `spec.resources`, `spec.cpuAdvanced`, and `spec.memoryAdvanced`. These fields allow the guest size, compute allocation, and advanced CPU/memory settings to be specified directly on the VM, independent of the `VirtualMachineClass`.

When a VM is [resized](#resizing) onto a new `VirtualMachineClass`, the new class's compute values are written into these same fields, taking precedence over whatever was previously set. This keeps the class authoritative for a resize operation.

#### spec.cpu and spec.memory

`spec.cpu` and `spec.memory` control the guest-visible size of the VM.

| Field | Description |
|-------|-------------|
| `spec.cpu` | Guest-visible vCPU count (an integer of at least 1, e.g. `4`). Maps to `ConfigSpec.NumCPUs`. Overrides the corresponding `VirtualMachineClass` hardware value when set. |
| `spec.memory` | Guest-visible memory (e.g. `"8Gi"`). Maps to `ConfigSpec.MemoryMB`. Overrides the corresponding `VirtualMachineClass` hardware value when set. |

#### spec.resources

`spec.resources` controls the reservations and limits of the VM. It has two sub-fields:

| Sub-field | Description |
|-----------|-------------|
| `spec.resources.requests` | VM resource reservation (guaranteed). `cpuFrequency` is a frequency with a required `MHz` or `GHz` unit (e.g. `"2000MHz"` or `"2GHz"`); `memory` is in bytes (e.g. `"4Gi"`). Maps to `CpuAllocation.Reservation` and `MemoryAllocation.Reservation`. Can be reconfigured while the VM is powered on. |
| `spec.resources.limits` | VM resource limits. `cpuFrequency` is a frequency with a required `MHz` or `GHz` unit (`nil` = unlimited); `memory` is in bytes (`nil` or `-1` = unlimited). Maps to `CpuAllocation.Limit` and `MemoryAllocation.Limit`. Can be reconfigured while the VM is powered on. |

!!! note "CPU units differ between `spec.cpu` and `requests`/`limits`"

    `spec.cpu` is a **vCPU count** (an integer, e.g. `4`; the string `"4"` is rejected). `spec.resources.requests.cpuFrequency` and `spec.resources.limits.cpuFrequency` are **frequencies** with a required `MHz` or `GHz` unit (e.g. `"2000MHz"` or `"2.4GHz"`; the unit is case-sensitive). A bare integer, the `m` (milli) suffix and other quantity suffixes are not supported for CPU frequencies.

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-telco-vm
spec:
  cpu: 8
  memory: 16Gi
  resources:
    requests:
      cpuFrequency: 8000MHz
      memory: 16Gi
    limits:
      cpuFrequency: 8000MHz
      memory: 16Gi
```

#### spec.cpuAdvanced

`spec.cpuAdvanced` provides advanced CPU scheduling and topology control. All sub-fields are optional.

| Sub-field | Description | Hot-reconfigurable |
|-----------|-------------|--------------------|
| `latencySensitivity` | vSphere CPU scheduler latency sensitivity. One of `Normal`, `High`, or `HighWithHyperthreading`. `High` and `HighWithHyperthreading` require full CPU reservation (`spec.resources.requests.cpuFrequency` set to 100% of the VM's vCPU capacity in MHz) and full memory reservation (`spec.resources.requests.memory == spec.memory`, or `spec.memoryAdvanced.reservationLockedToMax: true`). `HighWithHyperthreading` also sets `ConfigSpec.SimultaneousThreads=2`. | Yes |
| `topology.coresPerSocket` | Number of cores per virtual socket. Maps to `ConfigSpec.NumCoresPerSocket`. `0` is a sentinel for "auto" (equivalent to leaving the field unset). | No — requires power-off |
| `topology.vnumaNodeCount` | Sets the number of virtual NUMA nodes. When set to a value > 0, `topology.coresPerSocket` must also be set to a non-zero value. The vCPU count should be evenly divisible by this value. `0` is a sentinel for "auto" (equivalent to leaving the field unset). Requires hardware version 20 or later. | No — requires power-off |
| `hotAddEnabled` | Enables CPU hot-add (adding vCPUs while the VM is powered on). Maps to `ConfigSpec.CpuHotAddEnabled`. Requires hardware version 11 or later. | No — requires power-off |
| `iommuEnabled` | Enables Intel VT-d / IOMMU. Required for SR-IOV and PCI passthrough workloads. Requires hardware version 14 or later (Intel) / 18 or later (AMD) and EFI firmware. A VM is rejected if this is `true` and its firmware is BIOS, where the firmware comes from `spec.bootOptions.firmware`, else the image, else the class default. | No — requires power-off |
| `nestedHardwareVirtualizationEnabled` | Exposes hardware-assisted virtualization to the guest OS, enabling nested hypervisors. Requires hardware version 9 or later. | No — requires power-off |
| `performanceCountersEnabled` | Enables virtualized CPU performance counters (vPMC) for guest profiling tools. Requires hardware version 9 or later. | No — requires power-off |

```yaml
spec:
  cpuAdvanced:
    topology:
      coresPerSocket: 4
      vnumaNodeCount: 2
    hotAddEnabled: true
    iommuEnabled: false
```

!!! note "High latency sensitivity requires full reservation"

    ```yaml
    spec:
      cpu: 8
      memory: 16Gi
      resources:
        requests:
          cpuFrequency: 16GHz  # 100% of 8 vCPUs at 2GHz/core, illustrative
          memory: 16Gi     # equals spec.memory
      cpuAdvanced:
        latencySensitivity: HighWithHyperthreading
    ```

#### spec.memoryAdvanced

`spec.memoryAdvanced` provides advanced memory configuration. All sub-fields are optional.

| Sub-field | Description | Hot-reconfigurable |
|-----------|-------------|--------------------|
| `hotAddEnabled` | Enables memory hot-add (adding RAM while the VM is powered on). Maps to `ConfigSpec.MemoryHotAddEnabled`. Requires hardware version 7 or later. | No — requires power-off |
| `reservationLockedToMax` | Pins the host memory reservation to the full guest-visible memory size. Required for SR-IOV workloads. Maps to `ConfigSpec.MemoryReservationLockedToMax`. | Yes |

```yaml
spec:
  memoryAdvanced:
    hotAddEnabled: true
    reservationLockedToMax: true
```

#### ComputeConfigSynced Condition

The condition `VirtualMachineComputeConfigSynced` reports whether `spec.resources`, `spec.cpuAdvanced`, and `spec.memoryAdvanced` are fully applied to the VM's live vSphere configuration. When every field is converged, the condition is:

```yaml
status:
  conditions:
  - type: VirtualMachineComputeConfigSynced
    status: "True"
```

When `status` is `"False"`, `reason` is one of the following, in order of precedence — if fields fall into more than one category, only the highest-precedence reason is reported:

| Reason | Description |
|--------|-------------|
| `PrerequisiteNotMet` | One or more fields cannot be applied because a prerequisite is unmet — a minimum hardware version (e.g. `cpuAdvanced.hotAddEnabled` needs 11) or a runtime condition such as a configured vNUMA topology. `message` lists every blocked field and why, e.g. `"Prerequisites not met: cpuAdvanced.hotAddEnabled (requires hwVer >= 11)"`. |
| `PowerOffRequired` | No prerequisite failures, but one or more fields are not currently hot-pluggable while the VM is powered on. `message` lists the deferred fields; they apply automatically the next time the VM is powered off. |
| `ComputeConfigMismatch` | No blocked fields, but at least one field still needs to be written to converge spec and the live configuration. This is normally transient and clears on the next reconcile. |

If the condition is ever `False`, refer first to `reason` and then `message` for which fields are affected.

## Encryption

The field `spec.crypto` may be used in conjunction with a VM's storage class and/or virtual trusted platform module (vTPM) to control a VM's encryption level.

### Encrypting a VM

A VM may be encrypted with either:

* the default key provider
* an `EncryptionClass` resource

#### Default Key Provider

By default, `spec.crypto.useDefaultKeyProvider` is true, meaning that if there is a default key provider and the VM has an encryption storage class and/or vTPM, the VM will be subject to some level of encryption. For example, if there was a default key provider present, it would be used to encrypt the following VM:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
  namespace: my-namespace
spec:
  className:    my-vm-class
  imageName:    vmi-0a0044d7c690bcbea
  storageClass: my-encrypted-storage-class
```

#### EncryptionClass

It is also possible to set `spec.crypto.encryptionClassName` to the name of an `EncryptionClass` resource in the same namespace as the VM. This resource specifies the provider and key ID used to encrypt workloads. For example, the following VM would be deployed and encrypted using the `EncryptionClass` named `my-encryption-class`:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
  namespace: my-namespace
spec:
  className:    my-vm-class
  imageName:    vmi-0a0044d7c690bcbea
  storageClass: my-encrypted-storage-class
  crypto:
    encryptionClassName: my-encryption-class
```

### Rekeying a VM

Users can rekey VMs and their [unmanaged disks](#volume-type) by:

* Using the default key provider, if one exists, by removing `spec.crypto.encryptionClassName`.
* Switching to a different `EncryptionClass` by changing the value of `spec.crypto.encryptionClassName`.

!!! note "Rekeying with a different `EncryptionClass`"

    Please note that picking a different `EncryptionClass` to rekey a VM requires the new `EncryptionClass` resource to either:

    * Have a different provider ID than the one currently used by the VM
    * Have a different key ID than the one currently used by the VM

    For example, imagine the following, two `EncryptionClass` resources:


    === "`EncryptionClass 1`"

        ```yaml
        apiVersion: encryption.vmware.com/v1alpha1
        kind: EncryptionClass
        metadata:
          name: my-encryption-class-1
          namespace: my-namespace-1
        spec:
          keyProvider: local
        ```

    === "EncryptionClass 2"

        ```yaml
        apiVersion: encryption.vmware.com/v1alpha1
        kind: EncryptionClass
        metadata:
          name: my-encryption-class-2
          namespace: my-namespace-1
        spec:
          keyProvider: local
        ```

    Switching a VM from `my-encryption-class-1` to `my-encryption-class-2` will have no effect since both `EncryptionClass` resources:

    * Reference the same, underlying key provider
    * Do not specify the key ID, thus rely on key generation

    Even though the lack of an explicit key ID means one will be generated, the logic to rekey a VM depends on comparing the key ID from the `EncryptionClass` with the one currently used by the VM. If the one from the `EncryptionClass` is empty, i.e. use a generated key, then it does not cause a rekey to occur since the VM already has a key.

Either change results in the VM and its [unmanaged disks](#volume-type) being rekeyed using the new key provider.

### Decrypting a VM

It is not possible to decrypt an encrypted VM using VM Operator.

### Encryption Status

The following fields may be used to determine the encryption status of a VM:

| Name | Description |
|------|-------------|
| `status.crypto.encrypted` | The observed state of the VM's encryption. May be `Config`, `Disks`, or both. |
| `status.crypto.providerID` | The provider ID used to encrypt the VM. |
| `status.crypto.keyID` | The key ID used to encrypt the VM. |
| `status.crypto.hasVTPM` | True if the VM has a vTPM. |

For example, the following is an example of the status of a VM encrypted with an encryption storage class:

```yaml
status:
  crypto:
    encrypted:
    - Config
    - Disks
    providerID: my-key-provider-id
    keyID: my-key-id
```

The following is an example of a VM with a vTPM:

```yaml
status:
  crypto:
    encrypted:
    - Config
    providerID: my-key-provider-id
    keyID: my-key-id
    hasVTPM: true
```

#### Encryption Type

The type of encryption used by the VM is reported in the list `status.crypto.encrypted`. The list may contain the values `Config` and/or `Disks`, depending on the storage class and hardware present in the VM as the chart below illustrates:

|                          | Config | Disks |
|--------------------------|:------:|:-----:|
| Encryption storage class |    ✓   |   ✓   |
| vTPM                     |    ✓   |       |

The `Config` type refers to all files related to a VM except for virtual disks. The `Disks` type indicates at least one of a VM's virtual disks is encrypted. To determine which of the VM's disks are encrypted, please refer to [`status.volumes[].crypto`](#volume-status).

#### EncryptionSynced Condition

The condition `VirtualMachineEncryptionSynced` is also used to report whether or not the VM's desired encryption state was synchronized. For example, a VM that should be encrypted but is powered on may have the following condition:

```yaml
status:
  conditions:
  - type: VirtualMachineEncryptionSynced
    status: False
    reason: InvalidState
    message: Must be powered off to encrypt VM.
```

If the VM requested encryption and it was successful, then the condition will be:

```yaml
status:
  conditions:
  - type: VirtualMachineEncryptionSynced
    status: True
```

When `VirtualMachineEncryptionSynced` has `status: False`, the `reason` field may be set to one of or combination of the following values:

| Reason | Description |
|--------|-------------|
| `EncryptionClassNotFound` | The resource specified with `spec.crypto.encryptionClassName` cannot be found. |
| `EncryptionClassInvalid` |  The resource specified with `spec.crypto.encryptionClassName` contains an invalid provider and/or key ID. |
| `InvalidState` | The VM cannot be encrypted, rekeyed, or updated in its current state. |
| `InvalidChanges` | The VM has pending changes that would prohibit an encrypt, rekey, or update operation. |
| `ReconfigureError` |  An encrypt, rekey, or update operation was attempted but failed due to a reason related to encryption. |

If the condition is ever false, please refer first to the condition's `reason` field and then `message` for more information.

##### EncryptionSynced While Moving To A VolumeAttributesClass

When the `StoragePolicyMutability` capability is enabled and `spec.volumeAttributesClassName` is changed, the mobility operator moves the VM to the storage policy of the new class with a `VirtualMachineInfraMigration`, and applies the encryption that the policy requires. Until `status.volumeAttributesClassName` is the class in `spec.volumeAttributesClassName`, the VM is still moving, so its crypto state does not yet describe the result of the move. During that time, the condition `VirtualMachineEncryptionSynced` is `False` and reports the `Ready` condition of the `VirtualMachineInfraMigration` that has the same namespace and name as the VM, instead of the crypto state, with the following reasons, which are the ones of the mobility operator. This only applies to a VM that is encrypted, or whose new storage policy is encrypted. Once `status.volumeAttributesClassName` is recorded, the condition reports from the crypto state again, as described above.

| Reason | Description |
|--------|-------------|
| `ObjectNotFound` | There is no `VirtualMachineInfraMigration` for the VM yet. |
| `InProgress` | The `VirtualMachineInfraMigration` has not reported `Ready` for its current spec, or is `Ready` but `status.volumeAttributesClassName` is not yet recorded. |
| Any other | The `VirtualMachineInfraMigration` reports `Ready` as `False` or `Unknown`, and its reason and message are carried as they are. The migration retries most reasons, and see the VM's `VirtualMachineInfraMigrationReady` condition for the details. `NotSupported` and `Infeasible` mean it cannot proceed without a change to its spec. |

## Networking

The `spec.network` field may be used to configure networking for a `VirtualMachine` resource.

!!! note "Immutable Network Configuration"

    Currently, the VM's network configuration is immutable after the VM is deployed. This may change in the future, but at this time, if the VM's network settings need to be updated, the VM must be redeployed.

### Disable Networking

It is possible to disable a VM's networking entirely by setting `spec.network.disabled` to `true`. This ensures the VM is not configured with any network interfaces. Please note this field currently has no effect on VMs that are already deployed.

### Global Guest Network Configuration

There are several options which may be used to influence the guest's global networking configuration. The term _global_ is in contrast to _per network interface_. Support for these fields depends on the bootstrap provider:

| Field | Description | Cloud-Init | LinuxPrep | Sysprep |
|-------|-------------|:----------:|:---------:|:-------:|
| `spec.network.hostName` | The guest's host name | ✓ | ✓ | ✓ |
| `spec.network.domainName` | The guest's domain name | ✓ | ✓ | ✓ |
| `spec.network.nameservers` | A list DNS server IP addresses |  | ✓ | ✓ |
| `spec.network.searchDomains` | A list of DNS search domains |  | ✓ | ✓ |

### Network Interfaces

The field `spec.network.interfaces` describes one or more network interfaces to add to the VM, ex.:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
  namespace: my-namespace
spec:
  className:    my-vm-class
  imageName:    vmi-0a0044d7c690bcbea
  storageClass: my-storage-class
  network:
    interfaces:
    - name: eth0
    - name: eth1
```

#### Default Network Interface

If `spec.network.interfaces` is not specified when deploying a VM, a default network interface is added unless `spec.network.disabled` is `true`.

#### VPC Port Setting

An interface that is connected to a VPC `Subnet` may name the `SubnetPortSetting` to apply to its port with the optional field `spec.network.interfaces[].portSettingName`, ex.:

```yaml
network:
  interfaces:
  - name: eth0
    network:
      apiVersion: crd.nsx.vmware.com/v1alpha1
      kind:       Subnet
      name:       my-subnet
    portSettingName: my-port-setting
```

VM Operator sets the value as `spec.portSettingName` of the `SubnetPort` it creates for the interface, and NSX Operator applies the named port setting. Please note:

* The field is rejected unless the interface's network is a VPC `Subnet`. A `SubnetSet` is not supported, which includes the namespace's default network that is used when `network` is not specified, so the `network` must be set explicitly with `kind: Subnet`.
* The field is mutually exclusive with `externalRef`, since VM Operator does not modify an externally owned `SubnetPort`.

#### Network Adapter Type

The `VirtualMachineClass` used to deploy a VM determines the type for the VM's network adapters. If the number of interfaces for a `VirtualMachine` exceeds the number of interfaces in a `VirtualMachineClass`, the `VirtualVmxnet3` type is used for the additional interfaces. For example, consider the following `VirtualMachineClass` that specifies two different network interfaces:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineClass
metadata:
  name: my-vm-class
  namespace: my-namespace
spec:
  configSpec:
    _typeName: VirtualMachineConfigSpec
    deviceChange:
    - _typeName: VirtualDeviceConfigSpec
      device:
        _typeName: VirtualE1000
        key: -100
      operation: add
    - _typeName: VirtualDeviceConfigSpec
      device:
        _typeName: VirtualVmxnet2
        key: -200
      operation: add
  hardware:
    cpus: 2
    memory: 4Gi
```

What happens when the following VM is deployed with the above class?

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
  namespace: my-namespace
spec:
  className: my-vm-class
  imageName: vmi-0a0044d7c690bcbea
  storageClass: my-storage-class
  network:
    interfaces:
    - name: eth0
    - name: eth1
    - name: eth2
```

The first two network interfaces in the VM are configured using the VM class. The third interface is configured using `VirtualVmxnet3`. In other words:

| Interface | Type |
|---|---|
| `eth0` | `VirtualE1000` |
| `eth1` | `VirtualVmxnet2` |
| `eth2` | `VirtualVmxnet3` |

The v1alpha6 `VirtualMachine` API includes per-interface fields for adapter model, tuning, and related settings in the table below. Under the default VM Service configuration, these fields are available on the `VirtualMachine` CRD alongside the name, network reference, and bootstrap fields documented in [Per-interface guest network configuration](#per-interface-guest-network-configuration).

Each `spec.network.interfaces[]` entry may include an optional `type` of `VMXNet3`, `SRIOV`, or legacy vSphere models: `E1000`, `E1000e`, `VMXNet2`, and `PCNet32`. When `type` is omitted, it is backfilled during schema upgrade from the actual vSphere VM hardware in the same interface order, defaulting to VMXNet3 when there is no matching adapter. The VM spec defines how many interfaces you request; the VirtualMachineClass does not add or remove interfaces from that list.

| Field | Description |
|-------|-------------|
| `type` | Virtual device model: `VMXNet3`, `SRIOV`, or legacy types `E1000`, `E1000e`, `VMXNet2`, or `PCNet32`. Omitted values are backfilled from the running VM's hardware during schema upgrade, by interface order as described above. |
| `vnumaNodeID` | Pins the adapter to a virtual NUMA node. Requires EFI firmware (`spec.bootOptions.firmware: efi`), a non-zero `spec.cpuAdvanced.topology.vnumaNodeCount`, and a minimum hardware version. Unlike the `vmxnet3` PowerCycle-mode fields below, this field is never hot-pluggable — changing it always requires the VM to be powered off. |
| `vmxnet3` | VMXNet3-only performance and offload settings. **Requires `type: VMXNet3`.** See [VMXNet3 interface tuning](#vmxnet3-interface-tuning). |
| `advancedProperties` | Additional per-adapter VMX settings as key/value pairs. Keys must not duplicate a first-class field (for example a key that duplicates a `vmxnet3` subfield is rejected). Like `spec.advanced.extraConfig`, bag key changes are always written immediately regardless of power state and never produce `PowerCyclePending`. |

#### VMXNet3 interface tuning

Use `spec.network.interfaces[].vmxnet3` only when `type` is `VMXNet3`. The API rejects this block for other adapter types.

| Field | Description | Change applies on |
|-------|-------------|:----:|
| `uptv2Enabled` | Enables UPT v2 (uniform passthrough) for this adapter. VM Operator only validates a sufficiently high VM hardware version and full memory reservation before applying; UPT-capable physical hardware and a current VMXNet3 guest driver are additional vSphere-level requirements that are *not* validated by VM Operator. | Live* |
| `ctxPerDev` | Transmit context threading: `PerVM` (default), `PerDevice`, or `PerQueue` (often used with RSS for high throughput). | PowerCycle |
| `rssOffloadEnabled` | Receive Side Scaling offload so the physical NIC can spread receive traffic across queues. | PowerCycle |
| `udpRssEnabled` | Extends RSS-style distribution to UDP as well as TCP. | PowerCycle |
| `pnicFeatures` | Set of physical NIC queue features (for example `ReceiveSideScaling`, `LargeReceiveOffload`). | PowerCycle |
| `coalescingScheme` | Interrupt coalescing mode: `Disabled`, `Adapt`, `Static`, or `RateBasedCoalescing`. | Live |
| `coalescingParams` | Parameter string for `Static` or `RateBasedCoalescing` (packet queue limit or interrupts per second, depending on scheme). Ignored for `Disabled` or `Adapt`. | Live |

The `Change applies on` column reflects how a change to that field is applied when the VM is already powered on: **Live** fields apply and report synced immediately; **PowerCycle** fields are written to the VM immediately but are not considered fully synced — and the VM reports `NetworkConfigSynced=False/PowerCyclePending` — until the VM is next power-cycled (powered off, then on). See [NetworkConfigSynced condition](#networkconfigsynced-condition) below for the full set of reasons this condition can report.

`*` `uptv2Enabled` is hot-pluggable and, once its prerequisite is met, applies immediately like a `Live` field — it does not use the ExtraConfig PowerCycle mechanism and never produces `PowerCyclePending`. If the prerequisite is not met, it instead produces `PrerequisiteNotMet`.

VM-level advanced options are documented in [Advanced VM settings](#advanced-vm-settings).

#### NetworkConfigSynced condition

`status.extraConfig` includes the effective per-interface VMX keys the operator is managing, merged from `spec.network.interfaces[].vmxnet3` and `advancedProperties`.

The `VirtualMachineNetworkConfigSynced` condition reports whether these per-interface settings have been applied. When `status: False`, the `reason` field explains why:

| Reason | Description |
|--------|-------------|
| `PrerequisiteNotMet` | A field's prerequisite (hardware version, EFI firmware, or vNUMA topology) is not met. Only `vnumaNodeID` and `uptv2Enabled` can trigger this reason. |
| `PowerOffRequired` | A field that requires the VM to be powered off to take effect (`vnumaNodeID`) changed while the VM was powered on; the change applies once the VM is powered off — no subsequent power-on is required. |
| `PowerCyclePending` | A `PowerCycle`-mode `vmxnet3` field (`ctxPerDev`, `rssOffloadEnabled`, `udpRssEnabled`, or `pnicFeatures`) changed while the VM was powered on. The value is written immediately, but a power-cycle is required to fully converge. |
| `NetworkConfigError` | The reconciler failed to apply the desired configuration. |

When multiple conditions apply in the same update, `PrerequisiteNotMet` takes priority over `PowerOffRequired`, which in turn takes priority over `PowerCyclePending`.

`advancedProperties` bag key changes are always written immediately, regardless of power state, and never produce any of the above reasons — the condition reports `True` for those keys right away.

#### Per-interface guest network configuration

There are several options which may be used to influence the guest's per-interface networking configuration. Support for these fields depends on the bootstrap provider.

| Field | Description | Cloud-Init | LinuxPrep | Sysprep |
|-------|-------------|:----------:|:---------:|:-------:|
| `spec.network.interfaces[].guestDeviceName` | The name of the interface in the guest | ✓ |  |  |
| `spec.network.interfaces[].addresses` | The IP4 and IP6 addresses (with prefix length) for the interface | ✓ | ✓ | ✓ |
| `spec.network.interfaces[].dhcp4` | Controls IPv4 DHCP: `true` requests a DHCP address, `false` explicitly disables DHCP (relies on static allocation), omitted defers to the network provider | ✓ | ✓ | ✓ |
| `spec.network.interfaces[].dhcp6` | Controls DHCPv6: `true` requests a DHCPv6 address, `false` explicitly disables DHCPv6 (relies on static allocation), omitted defers to the network provider | ✓ | ✓ | ✓ |
| `spec.network.interfaces[].ipamModes` | Requests which IP address families (`IPv4`, `IPv6`, or both) the network provider allocates for this interface; omitted means the provider applies its default. Cannot be changed after the interface is created, including the transition from unset to set | ✓ | ✓ | ✓ |
| `spec.network.interfaces[].gateway4` | The IP4 address of the gateway for the IP4 address family | ✓ | ✓ | ✓ |
| `spec.network.interfaces[].gateway6` | The IP6 address of the gateway for the IP6 address family | ✓ | ✓ | ✓ |
| `spec.network.interfaces[].mtu` | The maximum transmission unit size in bytes | ✓ |  |  |
| `spec.network.interfaces[].nameservers` | A list of DNS server IP addresses | ✓ |  |  |
| `spec.network.interfaces[].routes` | A list of static routes | ✓ |  |  |
| `spec.network.interfaces[].searchDomains` | A list of DNS search domains | ✓ |  |  |

!!! note "Underlying Network Support"

    Please note support for the fields `spec.network.interfaces[].addresses`, `spec.network.interfaces[].dhcp4`, `spec.network.interfaces[].dhcp6`, and `spec.network.interfaces[].ipamModes` depends on the underlying network.

### Intended Network Config

Deploying a VM also normally means bootstrapping the guest with a valid network configuration. But what if the guest does not include a bootstrap engine, or the one included is not supported by VM Operator? Enter `status.network.config`.  Normally a Kubernetes resource's status contains _observed_ state. However, in the case of the VM's `status.network.config` field, the data represents the _intended_ network configuration. For example, the following YAML illustrates a VM deployed with a single network interface:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
  namespace: my-namespace
spec:
  className: my-vm-class
  imageName: vmi-0a0044d7c690bcbea
  storageClass: my-storage-class
  network:
    interfaces:
    - name: eth0
```

After being reconciled, the VM's status may resemble the following:

```yaml
status:
  network:
    config:
      dns:
        hostName: my-vm
        nameservers:
        - 8.8.8.8
        - 8.8.4.4
        searchDomains:
        - hello.world
        - fu.bar
        - example.com
      interfaces:
      - name: eth0
        ip:
          addresses: 192.168.0.3/24
          gateway4:  192.168.0.1
```

The above data does _not_ represent the _observed_ network configuration of the VM, but rather the network configuration that was _provided_ to the VM in order to bootstrap the guest. The information itself is derived from several locations:

| Field | Source |
|-------|--------|
| `status.network.config.dns.hostName` | From `spec.network.hostName` if non-empty, otherwise from `metadata.name` |
| `status.network.config.dns.domainName` | From `spec.network.domainName` if non-empty |
| `status.network.config.dns.nameservers[]` | From `spec.network.nameservers[]` if non-empty, otherwise from the `ConfigMap` used to initialize VM Operator |
| `status.network.config.dns.searchDomains[]` | From `spec.network.searchDomains[]` is used if non-empty, otherwise from the `ConfigMap` used to initialize VM Operator |
| `status.network.config.interfaces[]` | There will be an interface for every corresponding interface in `spec.network.interfaces[]` |
| `status.network.config.interfaces[].name` | From the corresponding `spec.network.interfaces[].name` |
| `status.network.config.interfaces[].dns.nameservers[]` | From the corresponding `spec.network.interfaces[].nameservers[]` |
| `status.network.config.interfaces[].dns.searchDomains[]` | From the corresponding `spec.network.interfaces[].searchDomains[]` |
| `status.network.config.interfaces[].ip.addresses[]` | From the corresponding `spec.network.interfaces[].addresses[]` if non-empty, otherwise from IPAM unless the connected network is configured to use DHCP4 *and* DHCP6, in which case this field will be empty |
| `status.network.config.interfaces[].ip.dhcp.ip4.enabled` | From the corresponding `spec.network.interfaces[].dhcp4` if `true`, otherwise `true` if the connected network is configured to use DHCP4 |
| `status.network.config.interfaces[].ip.dhcp.ip6.enabled` | From the corresponding `spec.network.interfaces[].dhcp6` if `true`, otherwise `true` if the connected network is configured to use DHCP6 |
| `status.network.config.interfaces[].ip.gateway4` | From the corresponding `spec.network.interfaces[].gateway4` if non-empty, otherwise from IPAM unless the connected network is configured to use DHCP4, in which case this field will be empty |
| `status.network.config.interfaces[].ip.gateway6` | From the corresponding `spec.network.interfaces[].gateway6` if non-empty, otherwise from IPAM unless the connected network is configured to use DHCP6, in which case this field will be empty |

## Advanced VM settings

VM advanced settings can be configured using optional fields under `spec.advanced`. For adapter-specific VMX keys, use the per-interface `spec.network.interfaces[]` fields along with their respective `advancedProperties`. The `spec.advanced.extraConfig` field should be reserved exclusively for VM-wide keys that lack a first-class field below.

| Field | Description | Change applies on |
|-------|-------------|:----:|
| `bootDiskCapacity` | Desired capacity of the boot disk from the VM image. Applied when the VM is deployed. Ignored when deploying from an ISO with CD-ROM devices, and ignored once the boot disk has a PVC, resize the PVC instead. Resizing has guest and risk implications. | _NA_ |
| `defaultVolumeProvisioningMode` | Default provisioning mode for PVCs owned by this VM. | _NA_ |
| `changeBlockTracking` | Enables change block tracking for backup integrations. | _NA_ |
| `preferHtEnabled` | Prefer scheduling vCPUs on hyperthreads of the same core for locality. | PowerCycle |
| `hugePages1GEnabled` | Use 1 GiB huge pages for VM memory. | PowerOff |
| `timeTrackerLowLatencyEnabled` | Low-latency time tracking; often used with high latency sensitivity. | PowerCycle |
| `cpuAffinityExclusiveNoStatsEnabled` | Disable per-VM CPU accounting statistics; often used with high latency sensitivity. | PowerCycle |
| `vmxSwapEnabled` | Allow or disallow VMX process swap; set `false` to reduce swap-related jitter. | PowerCycle |
| `pnumaNodeAffinity` | Pin the VM to listed physical host NUMA node IDs (distinct from per-NIC `vnumaNodeID`). | PowerCycle |
| `extraConfig` | Fallback list of VM-wide VMX key/value pairs not modeled above. Keys that duplicate a first-class field, or that match a reserved key or the `vmservice.`/`guestinfo.` prefixes, are rejected by the admission webhook. | _NA_* |

The `Change applies on` column reflects how a change to that field is applied when the VM is already powered on:

* **PowerCycle** — the new value is written immediately, but the change is not considered fully synced until the VM is next power-cycled (powered off, then on).
* **PowerOff** — the change cannot be applied while the VM is powered on; it is deferred until the VM is powered off, at which point it is applied.
* **_NA_** — not subject to this mode; applies without a power transition.

`*` `extraConfig` bag keys are always written immediately, regardless of power state, and are never deferred. VM Operator has no semantic knowledge of an arbitrary VMX key, so it cannot know whether that key actually requires a power cycle to take effect on the running VM — determining that, and power-cycling the VM if needed, is the user's responsibility.

Removing a key from `spec.advanced.extraConfig` removes it from the VM's VMX and from `status.extraConfig` — it is not left stale.

### ExtraConfigSynced condition

`status.extraConfig` reflects the effective VMX extraConfig currently applied to the VM, merged from the VM Image, VM Class, `spec.network.interfaces[]` advanced properties, and `spec.advanced.extraConfig`.

The `VirtualMachineExtraConfigSynced` condition (and the analogous `VirtualMachineNetworkConfigSynced` for per-interface settings) reports whether these VM-wide and per-interface advanced settings have been applied. When `status: False`, the `reason` field explains why:

| Reason | Description |
|--------|-------------|
| `PowerCyclePending` | A `PowerCycle`-mode first-class field changed while the VM was powered on. The value applies immediately, but a power-cycle is required to fully converge. |
| `PowerOffRequired` | A `PowerOff`-mode first-class field changed while the VM was powered on. The change is deferred, and the key is absent from `status.extraConfig`, until the VM is powered off. |
| `ExtraConfigError` | The reconciler failed to apply the desired configuration. |

If a `PowerOff`-mode field and a `PowerCycle`-mode field both change in the same update, `PowerOffRequired` takes priority and is reported instead of `PowerCyclePending`.

These reasons are only ever produced by first-class fields. A `spec.advanced.extraConfig` bag key change is applied immediately and the condition reports `True` right away, even if that particular key actually requires a power cycle to take effect — VM Operator does not track this for arbitrary keys.

## Storage

A VM deployed from a `VirtualMachineImage` or `ClusterVirtualMachineImage` inherit the disk(s) from those images. Additional storage may also be provided by using [PersistentVolumes](https://kubernetes.io/docs/concepts/storage/persistent-volumes).

### Storage Usage

The following fields summarize a `VirtualMachine` resource's overall storage usage:

| Name | Description |
|------|-------------|
| `status.storage.other.used` | The total storage space used by all of the VM's non-disk files, ex. snapshots, logs, etc. |
| `status.storage.other.disks` | The total storage space used by all of the VM's non-PVC disks. |
| `status.storage.requested.disks` | The total storage space requested by all of the VM's non-PVC disks. |
| `status.storage.total` | A sum of `status.storage.other.used` and `status.storage.requested.disks`. |

The value of `status.storage.total` is what is reported against the namespace's storage quota.

For example, the following illustrates the storage usage for a `VirtualMachine`:

```yaml
status:
  storage:
    total: 11Gi
    used:
      other: 1Gi
      disks: 5Gi
    requested:
      disks: 10Gi
```

Individual volume usage may be determined by inspecting [`status.volumes`](#volume-status).


### Storage Quota

`VirtualMachine` resources on a vSphere Supervisor must adhere to the namespace's storage quota:

#### Storage Quota Reservation

Deploying a `VirtualMachine` resource will fail an admission check unless the total capacity required by the disk(s) from the `VirtualMachineImage` or `ClusterVirtualMachineImage` is less than or equal to the amount of free space available in the namespace according to its storage quota. For example, consider the following:

* A VM is deployed from an image that has a disk which is only `2Gi` in size, but has the capacity to grow to `100Gi`.
* The storage quota for the namespace is `500Gi` and there is currently only `50Gi` available.

The VM in the above scenario will fail the admission check. While the image's disk is only `2Gi` in size and there are `50Gi` of free space in the namespace, the disk's _total_ capacity is `100Gi`, which exceeds the quota.

#### Storage Quota Usage

Deployed `VirtualMachine` resources contribute to the total storage usage in a given namespace. The usage of a `VirtualMachine` is calculated based on the total usage of a VM's non disk files (ex. snapshots, logs, etc.) and the requested capacity of a VM's non-PVC disks. For example, consider the following VM:

| File | Used        | Requested | Counted against quota |
|------|:-----------:|:---------:|:---------------------:|
| Snapshots | `5Gi` | | Yes |
| Logs | `1Gi` | | Yes |
| Disk 1 | `1Gi` | | No |
| Disk 1 | | `10Gi` | Yes |
| PVC 1 | `5Gi` | | No |
| PVC 1 | | `50Gi` | No |

The value of `status.storage.total` will be `16Gi`, which is what will be counted against the namespace's storage quota.

### Volumes

A `VirtualMachine` resource's disks are referred to as _volumes_.

#### Volume Type

There are two types of volumes: _Managed_ and _Unmanaged_:

* **Managed** volumes refer to storage that is provided by [PersistentVolumes](https://kubernetes.io/docs/concepts/storage/persistent-volumes).
* **Unmanaged** volumes refer to the disk(s) that came from the `VirtualMachineImage` or `ClusterVirtualMachineImage` from which the `VirtualMachine` was deployed.

!!! note "API Terminology"
    In the API, unmanaged volumes appear with `type: Classic` in `status.volumes`. This documentation uses "unmanaged" to describe these disks for clarity, but the API value remains `Classic`.

!!! note "Automatic PVC Creation for Image Disks"
    When a `VirtualMachine` is deployed from a VM image, the system automatically creates PersistentVolumeClaims (PVCs) for the disks that come from the image. This process, called _disk registration_, converts unmanaged disks into managed volumes, providing:

    - Consistent storage lifecycle management through Kubernetes
    - Integration with Kubernetes storage quotas and resource management
    - Ability to track and manage all VM storage through the PVC API

    The registration process:

    1. **Backfill**: When the VM is first created or upgraded, any unmanaged disks are automatically added to `spec.volumes` with their current placement information (controller type, bus number, and unit number). A disk is identified as unmanaged if no `spec.volumes` entry exists with matching `controllerType`, `controllerBusNumber`, and `unitNumber` values.
    2. **PVC Creation**: For each unmanaged disk, a PVC is created with:
        - An owner reference pointing to the VM
        - A `dataSourceRef` pointing back to the VM
        - The storage class from `vm.spec.storageClass`
        - The current disk capacity as the requested size
        - Appropriate access modes based on the disk's sharing configuration
    3. **Volume Registration**: A `CnsRegisterVolume` custom resource is created to register the existing disk with the CSI storage provider, allowing the PVC to bind to the underlying disk without copying data.
    4. **Spec Update**: Once the PVC is bound, the `spec.volumes` entry is updated with the PVC claim name.

    This automatic conversion happens transparently during VM reconciliation. Disks from VM images transition from unmanaged volumes to managed volumes without requiring user intervention or data migration.

    **Note**: You can provide your own PVC references for image disks by pre-populating `spec.volumes` with entries that have matching controller placement values. See [Mapping spec.volumes to Image Disks](#mapping-specvolumes-to-image-disks) for details.

#### Volume Specification

A volume in the `spec.volumes` field supports the following properties:

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | The volume's name (must be a DNS_LABEL and unique within the VM) |
| `persistentVolumeClaim` | object | Reference to a PersistentVolumeClaim |
| `controllerType` | enum | Controller type: `IDE`, `NVME`, `SATA`, or `SCSI` (defaults to `SCSI` if not specified) |
| `controllerBusNumber` | int32 | The bus number of the controller (references `spec.hardware.<controllerType>Controllers`) |
| `unitNumber` | int32 | The unit number on the controller (must be unique per controller and cannot be 7 for SCSI) |
| `diskMode` | enum | The disk attachment mode (see [Disk Modes](#disk-modes)) |
| `sharingMode` | enum | The volume sharing mode: `None` or `MultiWriter` (see [Volume Sharing Modes](#volume-sharing-modes)) |
| `applicationType` | enum | Application-specific volume configuration: `OracleRAC` or `MicrosoftWSFC` (see [Application Types](#application-types)) |

All placement-related fields (`controllerType`, `controllerBusNumber`, `unitNumber`) are immutable once set. The `diskMode`, `sharingMode` (volume sharing mode), and `applicationType` fields are also immutable.

##### Disk Modes

The `diskMode` field controls how changes to the disk are persisted:

| Disk Mode | Persistent | Independent | Included in Snapshots | Notes |
|-----------|:----------:|:-----------:|:---------------------:|-------|
| `Persistent` | Yes | No | Yes | Default mode for standard volumes |
| `IndependentPersistent` | Yes | Yes | No | Changes persist but disk not included in snapshots/backups; default for OracleRAC and MicrosoftWSFC |
| `NonPersistent` | No | No | Yes | Changes discarded on power-off |
| `IndependentNonPersistent` | No | Yes | No | Changes discarded on power-off, not included in snapshots |

!!! warning
    Any data written to volumes attached as `IndependentNonPersistent` or `NonPersistent` will be discarded when the VM is powered off.

##### Volume Sharing Modes

The `sharingMode` field controls whether the volume can be shared across multiple VMs:

| Volume Sharing Mode | Description |
|---------------------|-------------|
| `None` | Volume is not shared (default for most volumes, and for MicrosoftWSFC) |
| `MultiWriter` | Volume can be shared across multiple VMs for multi-writer scenarios (default for OracleRAC) |

For volumes with sharing mode `MultiWriter`, the PersistentVolumeClaim must have `ReadWriteMany` access mode.

##### Application Types

The `applicationType` field provides application-specific defaults for specialized workloads:

| Application Type | Default Disk Mode | Default Volume Sharing Mode | Controller Selection |
|------------------|-------------------|----------------------------|---------------------|
| `OracleRAC` | `IndependentPersistent` | `MultiWriter` | First SCSI controller with `sharingMode: None` and available slot. If none exists, creates a new ParaVirtual SCSI controller with `sharingMode: None` (if fewer than 4 SCSI controllers exist). |
| `MicrosoftWSFC` | `IndependentPersistent` | `None` | First SCSI controller with `sharingMode: Physical` and available slot. If none exists, creates a new ParaVirtual SCSI controller with `sharingMode: Physical` (if fewer than 4 SCSI controllers exist). |

!!! note "Application-Based Defaults"
    When an `applicationType` is specified, the corresponding `diskMode` and volume `sharingMode` values are automatically set by the mutation webhook if not explicitly provided. The validation webhook ensures these values are correct and will reject requests with invalid combinations.

    The `applicationType` field is immutable and cannot be changed after the volume is created.

#### Volume Placement

When adding a volume, VM Operator determines the appropriate controller and unit number using the following logic:

1. **Explicit Placement**: If `controllerType`, `controllerBusNumber`, and `unitNumber` are all specified, the volume is attached to that exact location. The request will fail if:
    * The specified controller doesn't exist
    * The specified unit number is already in use
    * The specified unit number is invalid (e.g., 7 for SCSI controllers)

2. **Partial Placement**: If only `controllerType` and/or `controllerBusNumber` are specified, VM Operator selects an available unit number on the specified or first matching controller.

3. **Application-Based Placement**: If `applicationType` is specified, the controller is selected based on the application's requirements (see [Application Types](#application-types)).

4. **Automatic Placement** (default): If no placement fields are specified, the volume is attached to:
    * The first SCSI controller with an available slot
    * If no SCSI controller has available slots, a new ParaVirtual SCSI controller is created (if fewer than 4 SCSI controllers exist)

The chosen placement is reflected in `status.volumes` with the actual `controllerType`, `controllerBusNumber`, and `unitNumber` values.

#### Automatic Volume Management

When a VM is deployed from an image or migrated from another environment, the system automatically manages disk lifecycle through the following process:

##### Image Disk Conversion

Disks included in VM images are automatically converted to PVC-backed volumes:

1. **Initial Deployment**: When deploying from a `VirtualMachineImage` or `ClusterVirtualMachineImage`, the boot disk and any additional disks from the image are initially attached as unmanaged volumes.

2. **Disk Identification**: The system identifies image disks by comparing the VM's attached disks against entries in `spec.volumes`:
    - Each disk from the image has specific placement: controller type, bus number, and unit number
    - If a `spec.volumes` entry has matching `controllerType`, `controllerBusNumber`, and `unitNumber`, it's mapped to that image disk
    - If no matching entry exists in `spec.volumes`, the disk is identified as unmanaged and needs backfilling

3. **Automatic Registration**: During the first reconciliation after deployment, the system:
    - Detects any unmanaged (non-PVC) disks attached to the VM
    - Creates a PVC for each disk with appropriate metadata
    - Registers the existing disk with the CNS storage provider
    - Waits for the PVC to be bound before proceeding
    - Updates `spec.volumes` to reference the newly created PVC

4. **No Data Movement**: The registration process does not copy or move data. The PVC is bound to the existing disk in place through the `CnsRegisterVolume` mechanism.

The generated PVC names follow the pattern `disk-<uuid>` where `<uuid>` is a unique identifier. These PVCs are owned by the VM and will be deleted when the VM is deleted.

!!! tip "Pre-mapping Image Disks"
    To control the PVC names or storage classes for image disks, create `spec.volumes` entries before deploying the VM with `controllerType`, `controllerBusNumber`, and `unitNumber` values matching the disks in the image's `status.disks`. See [Mapping spec.volumes to Image Disks](#mapping-specvolumes-to-image-disks) for details.

##### Linked Clone Promotion

For VMs deployed as linked clones (sharing base disks with the parent image), the system can promote linked clone disks to independent disks as part of the registration process. This ensures each VM has fully independent storage that can be managed separately.

Linked clones are commonly created when:

- Using instant clone deployments
- Deploying from Content Library templates with delta disk support
- Using VM images with linked clone optimization enabled

During registration, linked clone disks are:

1. **Detected**: The system identifies disks with parent/backing relationships
2. **Promoted**: The linked clone disk is converted to a fully independent disk (promoting all deltas)
3. **Registered**: The now-independent disk is registered as a PVC

!!! info "Promotion Behavior"
    Disk promotion consolidates the linked clone delta disk and its parent into a single, independent disk. This process:

    - Happens automatically during the first reconciliation after deployment
    - Requires sufficient datastore space for the full disk size
    - Cannot be reversed once completed
    - Is tracked by monitoring for disk promotion tasks in vCenter

##### Image Type Considerations

The automatic disk conversion process works with both OVF and VM type images:

###### OVF Images

OVF (Open Virtualization Format) images contain disk definitions in the OVF descriptor:

- Disks are deployed as new virtual disks in the target datastore
- Each disk starts as an unmanaged volume
- Automatic registration converts them to PVCs during first reconciliation
- The process respects any storage policies defined in the OVF

###### VM Images

VM images reference existing VMs in vCenter as templates:

- Disks are typically deployed as linked clones (if supported)
- The system inherits disk configurations from the source VM
- Linked clone disks are promoted before registration
- Storage policies from the source VM can be mapped to storage classes

!!! note "DataSourceRef and Image Disks"
    When PVCs are created for image disks, they include a `dataSourceRef` field pointing to the VM. This indicates:

    - The PVC was created through automatic registration, not user action
    - The underlying disk came from a VM image, not from a new PVC request
    - The CSI provisioner should use the `CnsRegisterVolume` workflow instead of creating a new disk

#### Adding Volumes

##### Adding Volumes from VM Images

When deploying a VM from an image, volumes are automatically created and registered as described in [Image Disk Conversion](#image-disk-conversion). No manual intervention is required.

###### Mapping spec.volumes to Image Disks

To customize how image disks are managed or to provide explicit PVC references for image disks, you can pre-populate `spec.volumes` entries that map to the disks from the image. VM Operator uses the controller placement information to match `spec.volumes` entries to image disks.

**Important**: To correctly map a `spec.volumes` entry to a disk from the image, you must specify matching placement values:

- `controllerType` - must match the disk's controller type from the image
- `controllerBusNumber` - must match the controller's bus number from the image
- `unitNumber` - must match the disk's unit number from the image

These values can be found in the VM image's status:

```bash
kubectl get vmimage <image-name> -o jsonpath='{.status.disks}' | jq
# or for cluster-scoped images:
kubectl get clustervmimage <image-name> -o jsonpath='{.status.disks}' | jq
```

**Example**: If an image has the following disk in its status:

```yaml
status:
  disks:
  - controllerType: SCSI
    controllerBusNumber: 0
    unitNumber: 0
    capacity: 20Gi
```

To map a `spec.volumes` entry to this disk, specify:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
spec:
  imageName: my-image
  volumes:
  - name: boot-disk
    controllerType: SCSI
    controllerBusNumber: 0
    unitNumber: 0
    # Optionally provide a PVC reference
    persistentVolumeClaim:
      claimName: my-custom-boot-pvc
```

**Key Points**:

1. **All three placement fields are required** for mapping: If you specify `controllerType`, `controllerBusNumber`, and `unitNumber` that match an image disk, VM Operator knows this `spec.volumes` entry is intended for that specific image disk.

2. **Automatic generation if not specified**: If you don't pre-populate `spec.volumes` for image disks, VM Operator automatically creates entries during the backfill process.

3. **PVC reference is optional**: You can provide a `persistentVolumeClaim.claimName` to use a specific PVC for the image disk. If omitted, a PVC will be automatically created with a generated name.

4. **Mismatched placement creates new volumes**: If the placement values don't match any disk from the image, VM Operator treats it as a request for a new volume attachment (which will fail if no PVC is provided).

**Multi-Disk Image Example**:

For an image with multiple disks:

```yaml
# Image status shows:
# - Disk 0: SCSI 0:0 (20Gi boot disk)
# - Disk 1: SCSI 0:1 (50Gi data disk)

apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
spec:
  imageName: multi-disk-image
  volumes:
  # Map to boot disk (SCSI 0:0)
  - name: os-disk
    controllerType: SCSI
    controllerBusNumber: 0
    unitNumber: 0
    persistentVolumeClaim:
      claimName: my-os-pvc
  # Map to data disk (SCSI 0:1)
  - name: data-disk
    controllerType: SCSI
    controllerBusNumber: 0
    unitNumber: 1
    persistentVolumeClaim:
      claimName: my-data-pvc
```

This explicit mapping allows you to:

- Use specific, pre-created PVCs for image disks
- Choose meaningful names for the volumes
- Control which storage class is used (via the PVC's `storageClassName`)
- Set up volume configurations before deployment

##### Adding Unmanaged Volumes

There is no support for adding unmanaged vSphere disks directly to `VirtualMachine` resources. Additional storage _must_ be provided by managed volumes, i.e. [PersistentVolumeClaims](https://kubernetes.io/docs/concepts/storage/persistent-volumes/#persistentvolumeclaims).

##### Adding Managed Volumes

The following steps describe how to provide additional storage with [PersistentVolumes](https://kubernetes.io/docs/concepts/storage/persistent-volumes):

1. Create a [PersistentVolumeClaim](https://kubernetes.io/docs/concepts/storage/persistent-volumes/#persistentvolumeclaims) resource by picking a `StorageClass` associated with the namespace in which the VM exists:

    ```yaml
    apiVersion: v1
    kind: PersistentVolumeClaim
    metadata:
      name: my-pvc
    spec:
      accessModes:
      - ReadWriteOnce
      volumeMode: Block
      resources:
        requests:
          storage: 8Gi
      storageClassName: my-storage-class
    ```

2. Update the VM's `spec.volumes` field with a new volume that references the PVC:

    ```yaml
    apiVersion: vmoperator.vmware.com/v1alpha6
    kind: VirtualMachine
    metadata:
      name: my-vm
      namespace: my-namespace
    spec:
      className:    my-vm-class
      imageName:    vmi-0a0044d7c690bcbea
      storageClass: my-storage-class
      volumes:
      - name: my-disk-1
        persistentVolumeClaim:
          claimName: my-pvc
    ```

    For more control over placement, you can specify additional fields:

    ```yaml
    spec:
      volumes:
      - name: my-disk-1
        persistentVolumeClaim:
          claimName: my-pvc
        controllerType: SCSI
        controllerBusNumber: 0
        unitNumber: 2
        diskMode: Persistent
        sharingMode: None
    ```

    For specialized workloads like Oracle RAC, use the `applicationType`:

    ```yaml
    spec:
      volumes:
      - name: oracle-data
        persistentVolumeClaim:
          claimName: oracle-data-pvc
        applicationType: OracleRAC
    ```

3. Wait for the new volume to be provisioned and attached to the VM.

4. SSH into the guest.

5. Format the new disk with desired filesystem.

6. Mount the disk and begin using it.

#### Removing Volumes

Volumes can be removed from a VM by deleting the corresponding entry from `spec.volumes`. The behavior depends on the volume type and how it was created:

##### Removing User-Added Managed Volumes

For volumes that were explicitly added by users (PVCs created manually):

1. Remove the volume entry from `spec.volumes`:
   ```bash
   kubectl patch vm <vm-name> -n <namespace> --type=json -p='[{"op": "remove", "path": "/spec/volumes/<index>"}]'
   ```

2. The disk will be detached from the VM during the next reconciliation.

3. The PVC will **not** be automatically deleted. You must manually delete the PVC if you no longer need the data:
   ```bash
   kubectl delete pvc <pvc-name> -n <namespace>
   ```

!!! warning "Data Preservation"
    Always ensure you have backups before deleting PVCs. Once deleted, the data cannot be recovered unless you have snapshots or backups.

##### Removing Image-Based Volumes

For volumes that were automatically created from VM images:

1. **Cannot Remove Boot Disks**: The boot disk (typically the first disk from the image) should not be removed as it contains the operating system.

2. **Removing Additional Image Disks**: Additional disks from the image can be removed from `spec.volumes`, but:
    - The automatically created PVC has an owner reference to the VM
    - If you remove the volume from `spec.volumes` but keep the VM, the PVC remains but is no longer attached
    - When the VM is later deleted, VM Operator removes its owner reference from any PVC that is no longer attached, immediately before the VM's finalizer is removed. A detached PVC therefore **survives** VM deletion instead of being cascade-deleted, matching how a traditional vSphere VM behaves — only disks still attached at delete time are destroyed with the VM. See [Preventing Owner Reference Removal](#preventing-owner-reference-removal) to opt a specific PVC out of this behavior.

3. **Reclaiming Storage**: To properly clean up a removed image-based volume that survived VM deletion:
   ```bash
   kubectl delete pvc disk-<uuid> -n <namespace>
   ```

!!! note "PVC Ownership"
    PVCs created automatically for image disks have `ownerReferences` pointing to the VM. This means:

    - Deleting the VM cascade-deletes only the PVCs that are **still attached** (listed in `spec.volumes`) at the time of deletion
    - A PVC that was detached from `spec.volumes` before the VM was deleted has its owner reference removed and survives the VM's deletion, unless it carries the `vmoperator.vmware.com/keep-owner-ref` annotation
    - Removing the volume from `spec.volumes` does NOT delete the PVC automatically, whether or not the VM is later deleted
    - To prevent accidental data loss, an attached PVC — or a detached PVC that has survived VM deletion and is no longer needed — must be deleted explicitly

##### Detach vs. Delete

The system provides two operations:

| Operation | Action | PVC Status | Data Status |
|-----------|--------|------------|-------------|
| Remove from `spec.volumes` | Detaches disk from VM | Remains in namespace | Data preserved |
| Delete PVC | Deletes PVC and underlying disk | Deleted | Data lost (unless snapshotted) |

To detach a volume temporarily (keeping the data for potential reattachment):

1. Remove the volume from `spec.volumes`
2. Keep the PVC in the namespace
3. Later, add the volume back to `spec.volumes` with the same PVC claim name

!!! note "Detaching Before VM Deletion"
    If a volume is detached and the VM is later deleted, VM Operator automatically removes the VM's owner reference from the detached PVC immediately before the VM's finalizer is removed. The PVC is therefore **not** cascade-deleted along with the VM. To restore the old cascade-delete behavior for a specific PVC, annotate it with `vmoperator.vmware.com/keep-owner-ref` — see [Preventing Owner Reference Removal](#preventing-owner-reference-removal).

##### Volume Removal Prerequisites

Before removing a volume:

1. **Power State**: The VM should be powered off unless the volume is not critical
2. **Guest OS**: Unmount the volume from within the guest OS if it's currently mounted
3. **Data Backup**: Ensure you have backups of any important data
4. **Dependencies**: Check that no applications depend on the data in the volume

##### Monitoring Volume Removal

After removing a volume, monitor the VM's status:

```bash
kubectl get vm <vm-name> -n <namespace> -o jsonpath='{.status.volumes}' | jq
```

The removed volume should no longer appear in `status.volumes` once the detachment is complete.

#### Volume Status

The field `status.volumes` described the observed state of a `VirtualMachine` resource's volumes, including information about the volume's usage, placement, and encryption properties:

=== "Volume Properties"

    | Name | Description |
    |------|-------------|
    | `name` | The name of the volume. For managed disks this is the name from `spec.volumes` and for unmanaged disks this is the name of the underlying disk. |
    | `type` | The [type](#volume-type) of the attached volume, i.e. either `Classic` (unmanaged) or `Managed` |
    | `attached` | Whether or not the volume has been successfully attached to the `VirtualMachine`. |
    | `controllerType` | The observed controller type to which the volume is attached (`IDE`, `NVME`, `SATA`, or `SCSI`). |
    | `controllerBusNumber` | The observed bus number of the controller to which the volume is attached. |
    | `unitNumber` | The observed unit number of the volume on its controller. |
    | `diskMode` | The observed disk mode (`Persistent`, `IndependentPersistent`, `NonPersistent`, or `IndependentNonPersistent`). |
    | `sharingMode` | The observed volume sharing mode (`None` or `MultiWriter`). |
    | `diskUUID` | The unique identifier of the volume's underlying disk. |
    | `limit` | The maximum amount of space that may be used by this volume. |
    | `requested` | The minimum amount of space that may be used by this volume. |
    | `used` | The total storage space occupied by the volume on disk. |
    | `crypto` | An optional field set only if the volume is encrypted. |
    | `error` | The last observed error that may have occurred when attaching/detaching the disk. |

=== "Encryption Properties"

    If the field `crypto` is set, it will contain the following information:

    | Name | Description |
    |------|-------------|
    | `keyID` | The identifier of the key used to encrypt the volume.  |
    | `providerID` | The identifier of the provider used to encrypt the volume. |

!!! note "Volume Type in Status"
    During the automatic disk registration process, volumes from VM images will initially appear with `type: Classic` in the status. Once the PVC is created and bound, and the registration process is complete, these volumes remain as `type: Classic` in the status even though they are backed by PVCs. The `type` field in status indicates the origin of the disk (from an image) rather than the current storage implementation.

    To determine if an unmanaged volume has been converted to use a PVC, check if the corresponding entry in `spec.volumes` has a `persistentVolumeClaim` field populated.

The following example shows the status for a single, encrypted volume that originated from a VM image:

```yaml
status:
  volumes:
  - name: my-vm
    type: Classic
    attached: true
    controllerType: SCSI
    controllerBusNumber: 0
    unitNumber: 0
    diskMode: Persistent
    sharingMode: None
    diskUUID: 6000C295-760e-e736-3a10-1395a8749300
    limit: 10Gi
    used: 2Gi
    crypto:
      keyID: "19"
      providerID: gce2e-standard
```

The status may also reflect multiple volumes, with disks from images and user-added managed volumes:

```yaml
status:
  volumes:
  - name: my-vm
    type: Classic
    attached: true
    controllerType: SCSI
    controllerBusNumber: 0
    unitNumber: 0
    diskMode: Persistent
    sharingMode: None
    diskUUID: 6000C295-760e-e736-3a10-1395a8749300
    limit: 10Gi
    used: 2Gi
    crypto:
      keyID: "19"
      providerID: gce2e-standard
  - name: my-disk-1
    type: Managed
    attached: true
    controllerType: SCSI
    controllerBusNumber: 0
    unitNumber: 1
    diskMode: Persistent
    sharingMode: None
    diskUUID: 6000C299-8a21-f2ad-7084-2195c255f905
    limit: 1Gi
    used: "0"
```

For Oracle RAC volumes with multi-writer support, the status would show:

```yaml
status:
  volumes:
  - name: oracle-data
    type: Managed
    attached: true
    controllerType: SCSI
    controllerBusNumber: 0
    unitNumber: 2
    diskMode: IndependentPersistent
    sharingMode: MultiWriter
    diskUUID: 6000C299-1234-5678-9abc-def012345678
    limit: 100Gi
    used: 45Gi
```

#### Managing PVCs for Image Disks

When the system automatically creates PVCs for disks that come from VM images, these PVCs have special characteristics:

##### Ownership and Lifecycle

- **Owner References**: Automatically created PVCs have an owner reference pointing to the `VirtualMachine`. When the VM is deleted, PVCs that are still attached (listed in `spec.volumes`) are automatically deleted along with it. A PVC that was detached before the VM was deleted has its owner reference removed immediately before the VM's finalizer is removed, so it survives instead of being cascade-deleted — see [Preventing Owner Reference Removal](#preventing-owner-reference-removal) to opt a specific PVC out of this behavior.
- **Naming Convention**: PVCs are created with generated names following the pattern `disk-<uuid>`. This ensures uniqueness across the namespace.
- **DataSource Reference**: Each PVC includes a `dataSourceRef` field pointing back to the VM, indicating the PVC was created through the automatic registration process. Unlike the owner reference, `dataSourceRef` is immutable once set and is never removed, even after the disk is detached or the VM is deleted.

##### Preventing Owner Reference Removal

By default, once a PVC is no longer attached to a VM — its entry has been removed from `spec.volumes` — VM Operator removes the VM's owner reference from that PVC the next time the VM is deleted, immediately before the VM's finalizer is removed. This lets a detached PVC survive VM deletion instead of being cascade-deleted, matching how a traditional vSphere VM behaves: only disks still attached at delete time are destroyed with the VM.

To opt a specific PVC out of this behavior — for example, if you intend to reattach it later and still want it cleaned up automatically should you never get around to it — annotate the PVC with:

```yaml
metadata:
  annotations:
    vmoperator.vmware.com/keep-owner-ref: ""
```

- Only the presence of the annotation key is checked; its value is never inspected, so any value (including an empty string) opts the PVC out.
- The annotation is evaluated only at the moment the VM is deleted, against whichever PVCs are detached at that time. It has no effect on a PVC that is still attached, since an attached PVC's owner reference is never removed in the first place.
- The annotation lives on the PVC, not the VM, and only affects that specific PVC.

##### Storage Class and Policies

The storage class for automatically created PVCs is determined by:

1. **VM Storage Class**: By default, PVCs use the storage class specified in `vm.spec.storageClass`.
2. **Storage Policy Inheritance**: If the original disk has an associated vSphere storage policy, the system attempts to map it to an equivalent Kubernetes storage class.
3. **Existing PVC**: If a PVC already exists for a disk (from a previous reconciliation), its existing storage class is preserved.

##### PVC Annotations

Automatically created PVCs include the following annotation:

- `cns.vmware.com.protected/disk-backing`: Specifies the backing type of the disk (e.g., FlatVer2, RDM, etc.), used by the CSI driver during volume attachment.

##### Volume Modes and Access Modes

- **Volume Mode**: Set to `Block` for environments with shared disk support, otherwise `Filesystem`.
- **Access Modes**:
    - `ReadWriteOnce` for standard disks
    - `ReadWriteMany` for disks with `sharingMode: MultiWriter`

##### Resizing PVCs

After registration, you can expand PVC-backed disks by updating the PVC's requested storage size, provided:

- The storage class supports volume expansion (`allowVolumeExpansion: true`)
- The new size is larger than the current size
- The VM's storage quota has sufficient capacity

The system will automatically update the underlying virtual disk to match the PVC's requested size during subsequent reconciliations.

##### Viewing Registered PVCs

To view PVCs created for a VM's image disks:

```bash
kubectl get pvc -n <namespace> -l vm.vmoperator.vmware.com/name=<vm-name>
```

To see the relationship between volumes and PVCs:

```bash
kubectl get vm <vm-name> -n <namespace> -o jsonpath='{.spec.volumes[*].persistentVolumeClaim.claimName}' | tr ' ' '\n'
```

##### CNS Volume Registration

The automatic PVC creation process uses vSphere's Container Native Storage (CNS) to register existing virtual disks as Kubernetes persistent volumes. This process involves several components:

###### CnsRegisterVolume Custom Resource

For each unmanaged disk being converted to a PVC, the system creates a `CnsRegisterVolume` (CRV) custom resource:

```yaml
apiVersion: cns.vmware.com/v1alpha1
kind: CnsRegisterVolume
metadata:
  name: disk-<uuid>
  namespace: <vm-namespace>
  ownerReferences:
  - apiVersion: vmoperator.vmware.com/v1alpha6
    blockOwnerDeletion: true
    controller: true
    kind: VirtualMachine
    name: <vm-name>
    uid: <vm-uid>
  labels:
    vmoperator.vmware.com/created-by: <vm-name>
spec:
  pvcName: disk-<uuid>
  volumeID: <datastore-url>/<disk-path>
  accessMode: ReadWriteOnce  # or ReadWriteMany for shared disks
  diskURLPath: <datastore-url>/<disk-path>
```

The vSphere CSI driver watches for `CnsRegisterVolume` resources and:

1. Registers the existing disk with the CNS service in vCenter
2. Creates a PersistentVolume (PV) pointing to the registered disk
3. Binds the PV to the PVC specified in the CRV

###### Registration Workflow

The complete registration workflow:

1. **Detection**: VM Operator detects unmanaged disks during reconciliation
2. **Backfill**: Disks are added to `spec.volumes` with placement information
3. **PVC Creation**: A PVC is created for each disk with `dataSourceRef` pointing to the VM
4. **CRV Creation**: A `CnsRegisterVolume` is created with details about the disk location
5. **CNS Registration**: The CSI driver registers the disk with CNS
6. **PV Creation**: The CSI driver creates a PV and binds it to the PVC
7. **Cleanup**: Once the PVC is bound, the CRV is deleted
8. **Completion**: The `VirtualMachineUnmanagedVolumesRegistered` condition is set to `True`

###### Registration Status

During registration, PVCs go through the following phases:

| PVC Phase | CRV Status | Description |
|-----------|------------|-------------|
| `Pending` | Exists | Waiting for CSI driver to process CRV |
| `Pending` | Processing | CSI driver is registering the disk with CNS |
| `Bound` | Deleted | Registration complete, PVC is bound to PV |

###### Troubleshooting Registration

If automatic PVC creation fails, check:

1. **VM Conditions**: Look for the `VirtualMachineUnmanagedVolumesBackfilled` and `VirtualMachineUnmanagedVolumesRegistered` conditions in `vm.status.conditions`:
   ```bash
   kubectl get vm <vm-name> -n <namespace> -o jsonpath='{.status.conditions[?(@.type=="VirtualMachineUnmanagedVolumesRegistered")]}'
   ```

2. **CnsRegisterVolume Resources**: Check for `CnsRegisterVolume` custom resources in the VM's namespace that may be stuck:
   ```bash
   kubectl get cnsregistervolume -n <namespace>
   kubectl describe cnsregistervolume <crv-name> -n <namespace>
   ```

3. **PVC Status**: Check the PVC's events and status:
   ```bash
   kubectl describe pvc disk-<uuid> -n <namespace>
   ```

4. **Storage Quota**: Ensure the namespace has sufficient storage quota for the PVCs:
   ```bash
   kubectl get resourcequota -n <namespace>
   ```

5. **Storage Class**: Verify the storage class specified in `vm.spec.storageClass` exists and is available:
   ```bash
   kubectl get storageclass <storage-class-name>
   ```

6. **CSI Driver**: Check the vSphere CSI driver logs for errors:
   ```bash
   kubectl logs -n vmware-system-csi -l app=vsphere-csi-controller
   ```

###### Common Registration Issues

| Issue | Symptoms | Resolution |
|-------|----------|------------|
| Storage quota exceeded | PVC stuck in `Pending`, quota error in events | Increase namespace storage quota |
| Datastore not accessible | CRV exists, no PV created | Verify datastore permissions and accessibility |
| CNS not enabled | CRV exists, CSI driver errors | Enable CNS in vCenter (vSphere 7.0+) |
| Disk already registered | Registration fails with conflict | Check for existing PV with same disk UUID |
| Storage policy mismatch | PVC pending, policy error in events | Ensure storage class maps to valid vSphere storage policy |


## Power Management

### Power States

#### On, Off, & Suspend

The field `spec.powerState` controls the power state of a VM and may be set to one of the following values:

| Power State | Description |
|-------------|-------------|
| `PoweredOn` | Powers on a powered off VM or resumes a suspended VM |
| `PoweredOff` | Powers off a powered on or suspended VM (controlled by `spec.powerOffMode`) |
| `Suspended` | Suspends a powered on VM (controlled by `spec.suspendMode`) |

#### Restart

It is possible to restart a powered on VM by setting `spec.nextRestartTime` to `now` (case-insensitive). A mutating webhook transforms `now` into an RFC3339Nano-formatted string. During the VM's reconciliation, the value of `spec.nextRestartTime` is compared to the last time the VM was restarted by VM Operator. If `spec.nextRestartTime` occurs _after_ the last time a restart occurred, then the VM is restarted in accordance with `spec.restartMode`.

Please note that it is not possible to schedule future restarts by assigning an explicit RFC3339Nano-formatted string to `spec.nextRestartTime`. The only valid values for `spec.nextRestartTime` are an empty string when creating a VM and `now` (case-insensitive) when updating/patching an existing VM.


#### Default Power State on Create

When updating a VM's power state, an empty string is not allowed -- the desired power state must be specified explicitly. However, on create, the VM's power state may be omitted. When this occurs, the power state defaults to `PoweredOn`.


#### Transitions

Please note that there are supported power state transitions, and if a power state is requested that is not a supported transition, an error will be returned from a validating webhook.

<table>
    <tbody>
        <tr>
            <th></th>
            <th style="text-align:center;" colspan="4">Desired Power Operations</th>
        </tr>
        <tr>
            <th style="text-align:center;">Observed Power State</th>
            <th style="text-align:center;">Power On / Resume</th>
            <th style="text-align:center;">Power Off</th>
            <th style="text-align:center;">Suspend</th>
            <th style="text-align:center;">Restart</th>
        </tr>
        <tr>
            <th style="text-align:center;"><code>PoweredOn</code></th>
            <td style="text-align:center;"><code>NA</code></td>
            <td style="text-align:center;">✓</td>
            <td style="text-align:center;">✓</td>
            <td style="text-align:center;">✓</td>
        </tr>
        <tr>
            <th style="text-align:center;"><code>PoweredOff</code></th>
            <td style="text-align:center;">✓</td>
            <td style="text-align:center;"><code>NA</code></td>
            <td style="text-align:center;">❌</td>
            <td style="text-align:center;">❌</td>
        </tr>
        <tr>
            <th style="text-align:center;"><code>Suspended</code></th>
            <td style="text-align:center;">✓</td>
            <td style="text-align:center;">✓<br /><em>if <code>spec.powerOffMode: Hard</code></em></td>
            <td style="text-align:center;"><code>NA</code></td>
            <td style="text-align:center;">❌</td>
        </tr>
    </tbody>
</table>


### Power Op Mode

The fields `spec.powerOffMode`, `spec.suspendMode`, and `spec.restartMode` control how a VM is powered off, suspended, and restarted:

| Mode | Description | Default |
|-------------|-------------|:-----------------:|
| `Hard` | Halts, suspends, or restarts the VM with no interaction with the guest |  |
| `Soft` | The guest is shutdown, suspended, or restarted gracefully (requires VM Tools) |  |
| `TrySoft` | Attempts a graceful shutdown/standby/restart if VM Tools is present, otherwise falls back to a hard operation the VM has not achieved the desired power state after five minutes. | ✓ |

### Power On Check

The annotation `poweron.check.vmoperator.vmware.com/<COMPONENT>: <REASON>` may be applied when creating a new VM in order to prevent the VM from being powered on until the annotation is removed. The VM's `spec.powerState` field may still be set to `PoweredOn`, but the VM will not be powered on until the annotation is removed.

This allows external components to participate in a VM's power-on event. For example, there may be an external service that watches all `VirtualMachine` objects and creates new Computer objects in Active Directory, and needs to ensure the VM does not power on until its Computer object is created. This service can use a mutation webhook to apply the annotation to new VMs, only removing it once the Computer object is created in Active Directory.

There may be multiple instances of the annotation on a VM, hence its format:

```yaml
poweron.check.vmoperator.vmware.com/<COMPONENT>: <REASON>
```

For example:

```yaml
annotations:
  poweron.check.vmoperator.vmware.com/ad: "waiting on computer object"
  poweron.check.vmoperator.vmware.com/net: "waiting on net auth"
  poweron.check.vmoperator.vmware.com/app1: "waiting on app auth"
```

All check annotations must be removed before a VM can be powered on. This annotation is also subject to the following rules:

* May be applied by any user when creating a new VM.
* May be applied by privileged users when updating existing VMs.
* May be removed by privileged users when updating existing VMs.

Please note, non-privileged users cannot remove this annotation. If a non-privileged user accidentally creates a _new_ VM with this annotation, it would mean the VM cannot be powered on until a _privileged_ user removes the annotation. In this case, the non-privileged user's best recourse is to delete the VM and redeploy it without the annotation. The reasons non-privileged users can only _add_ the annotation and not remove it are:

* External services that want to ensure new VMs are subject to this annotation would use mutation webhooks, which act in the context of the end-user.
* External services also want to prevent the end-user from _removing_ the annotation until such time that some external condition is met that allows the VM to be powered on, at which point the external service can remove the annotation.

## Identifiers

In addition to the `VirtualMachine` resource's object name, i.e. `metadata.name`, there are several other methods by which a VM can be identified:

### BIOS UUID

The field `spec.biosUUID` defaults to a random V4 UUID. This field is immutable and may only be set manually when creating a VM by a privileged user, such as a service account. The value of `spec.biosUUID` is generally unique across all VMs running in a hypervisor, but there may be cases where it is duplicated, such as when a backed-up VM is restored to a new VM. The value of `spec.biosUUID` is assigned to a vSphere VM's `config.uuid` property, which is why it is possible to discover a vSphere VM with this value using the following command:

```shell
govc vm.info -vm.uuid $(k get vm -o jsonpath='{.spec.biosUUID}' -n $ns $name)
```

### Instance UUID

The field `spec.biosUUID` defaults to a random V4 UUID. This field is immutable and may only be set manually when creating a VM by a privileged user, such as a service account. The instance UUID is used by vSphere to uniquely identify all VMs, including those that may share the same BIOS UUID. The value of `spec.instanceUUID` is assigned to a vSphere VM's `config.instanceUUID` property, which is why it is possible to discover a vSphere VM with this value using the following command:

```shell
govc vm.info -vm.uuid $(k get vm -o jsonpath='{.spec.instanceUUID}' -n $ns $name)
```

## Guest OS

### Configuration

The optional field `spec.guestID` that may be used when deploying a VM to specify its guest operating system identifier. This field may also be updated when a VM is powered off. The value of this field is derived from the list of [supported guest identifiers](https://developer.broadcom.com/xapis/vsphere-web-services-api/latest/vim.vm.GuestOsDescriptor.GuestOsIdentifier.html). The following command may be used to query the currently supported guest identifiers for a given vSphere environment:

```shell
govc vm.option.info -cluster CLUSTER_NAME
```

The above command will emit output similar to the following:

```shell
almalinux_64Guest           AlmaLinux (64-bit)
rockylinux_64Guest          Rocky Linux (64-bit)
windows2022srvNext_64Guest  Microsoft Windows Server 2025 (64-bit)
...
```

### Status

The configured guest OS ID and name may be gleamed from the VM's status as well:

```yaml
status:
  guest:
    guestFullName: Ubuntu Linux (64-bit)
    guestID: ubuntu64Guest
```

## CD-ROM

The `spec.hardware.cdrom` field may be used to mount one or more ISO images in a VM. Each entry in the `spec.hardware.cdrom` field must reference a unique `VirtualMachineImage` or `ClusterVirtualMachineImage` resource as backing. Multiple CD-ROM devices using the same backing image, regardless of image kind (namespace or cluster scope), are not allowed.

### CD-ROM Name

The `spec.hardware.cdrom[].name` field consists of at least two lowercase letters or digits of this CD-ROM device. It must be unique among all CD-ROM devices attached to the VM.

### CD-ROM Image

The `spec.hardware.cdrom[].image` field is the Kubernetes object reference to the ISO type `VirtualMachineImage` or `ClusterVirtualMachineImage` resource. The following commands may be used to discover the available ISO type images:

=== "Get ISO images for a namespace"

    ```shell
    kubectl get -n <NAMESPACE> vmi -l image.vmoperator.vmware.com/type=ISO
    ```

=== "Get ISO images for a cluster"

    ```shell
    kubectl get cvmi -l image.vmoperator.vmware.com/type=ISO
    ```

### CD-ROM Connection State

The `spec.hardware.cdrom[].connected` field controls the connection state of the CD-ROM device. When set to `true`, the device is added and connected to the VM, or updated to a connected state if already present but disconnected. When explicitly set to `false`, the device is added but remains disconnected from the VM, or updated to a disconnected state if already connected.

### CD-ROM Guest Control

The `spec.hardware.cdrom[].allowGuestControl` field controls the guest OS's ability to connect/disconnect the CD-ROM device. If set to `true` (default value), a web console connection may be used to connect/disconnect the CD-ROM device from within the guest OS.

For more information on the ISO VM workflow, please refer to the [Deploy a VM with ISO](../../../tutorials/deploy-vm/iso/) tutorial.

## vSphere Policies

vSphere policies provide a way to apply compute and tag policies to VMs. These policies can control placement, resource allocation, and operational behavior of VMs in a vSphere environment.

### Configuration

The field `spec.policies` may be used to specify one or more policies to apply to a VM. Each policy reference includes the API version, kind, and name of the policy object:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
  namespace: my-namespace
spec:
  className: my-vm-class
  imageName: vmi-0a0044d7c690bcbea
  storageClass: my-storage-class
  policies:
  - apiVersion: vsphere.policy.vmware.com/v1alpha1
    kind: ComputePolicy
    name: my-compute-policy
```

Only `ComputePolicy`, `AutomaticVMEvictionPolicy`, `BestEffortRestartPolicy`, and `ControlledRebalancingPolicy` objects with `spec.enforcementMode: Optional` can be explicitly applied to VMs through the `spec.policies` field. Mandatory policies are automatically applied based on their match criteria and do not need to be specified.

### Status

Information about the policies applied to a VM can be found in `status.policies`. This includes both explicitly requested policies and any mandatory policies that were automatically applied:

```yaml
status:
  policies:
  - apiVersion: vsphere.policy.vmware.com/v1alpha1
    kind: ComputePolicy
    name: my-compute-policy
    generation: 2
  - apiVersion: vsphere.policy.vmware.com/v1alpha1
    kind: ComputePolicy
    name: namespace-default-policy
    generation: 1
```

The `generation` field indicates the observed generation of the policy when it was applied to the VM, which helps track whether the VM is using the latest version of a policy.

### Policy Types

#### ComputePolicy

A `ComputePolicy` defines compute-related policies for VMs, such as placement rules, resource allocations, and operational constraints. These policies can be:

- **Mandatory**: Automatically applied to VMs based on match criteria
- **Optional**: Must be explicitly referenced in the VM's `spec.policies` field

The policy may include references to `TagPolicy` objects that define vSphere tags to be applied to activate the policy.

#### AutomaticVMEvictionPolicy

An `AutomaticVMEvictionPolicy` authorizes DRS to power off a matching VM when it cannot be evacuated from a host entering maintenance mode (for example, a VM using PCI passthrough or a multi-GPU device that has no live-migration path). It reuses `ComputePolicy`'s spec/status shape and can be:

- **Mandatory**: Automatically applied to VMs based on match criteria
- **Optional**: Must be explicitly referenced in the VM's `spec.policies` field

Like `ComputePolicy`, it may include references to `TagPolicy` objects that define the vSphere tag(s) applied to activate the policy. VM Operator does not decide which VMs are powered off or perform the power-off itself — it only applies the vSphere tag that DRS acts on.

#### BestEffortRestartPolicy

A `BestEffortRestartPolicy` controls whether a VM powered off by DRS for host maintenance is, on a best-effort basis, restarted on any available host in the cluster afterward (rather than only the original host). It reuses `ComputePolicy`'s spec/status shape and can be:

- **Mandatory**: Automatically applied to VMs based on match criteria
- **Optional**: Must be explicitly referenced in the VM's `spec.policies` field

#### ControlledRebalancingPolicy

A `ControlledRebalancingPolicy` excludes a matching VM from evacuation by DRS during cluster load balancing, so the VM stays on its current host until it is explicitly relocated. It reuses `ComputePolicy`'s spec/status shape and can be:

- **Mandatory**: Automatically applied to VMs based on match criteria
- **Optional**: Must be explicitly referenced in the VM's `spec.policies` field

Like `ComputePolicy`, it may include references to `TagPolicy` objects that define the vSphere tag(s) applied to activate the policy. VM Operator does not decide when a VM is rebalanced — it only applies the vSphere tag that DRS acts on.

#### TagPolicy

A `TagPolicy` defines vSphere tags that should be applied to workloads. These are typically referenced by `ComputePolicy` objects and are not directly applied to VMs.

### Policy Evaluation

When a VM is created or updated, the system evaluates which policies should be applied based on:

1. **Explicit policies**: Those listed in `spec.policies`
2. **Mandatory policies**: Those with `spec.enforcementMode: Mandatory` that match the VM
3. **Match criteria**: Policies can specify match criteria based on:
   - Workload labels
   - Image name and labels
   - Guest operating system (ID and family)
   - Workload kind (Pod or VirtualMachine)

The evaluation results are reflected in `status.policies`, showing all policies that have been applied to the VM.

## Affinity

The optional field `spec.affinity` that may be used to define a set of affinity/anti-affinity scheduling rules for VMs.

When the `VMHardAffinityDuringExecution` capability is enabled, the `spec.affinity` field may be used by any VM, regardless of whether the VM belongs to a VirtualMachineGroup. Otherwise, the VM must have a non-empty `spec.groupName` value that references a valid VirtualMachineGroup in the same namespace.

### Virtual Machine Affinity/Anti-affinity

The `spec.affinity.vmAffinity` and `spec.affinity.vmAntiAffinity` fields are used to define scheduling rules related to other VMs.

### Affinity/Anti-affinity verbs

Note: Please refer to the [Validation rules](#validation-rules) section below for supported affinity/anti-affinity verb combinations in the context of a zone/host.

#### RequiredDuringSchedulingPreferredDuringExecution

RequiredDuringSchedulingPreferredDuringExecution describes affinity requirements that must be met or the VM will not be scheduled. Additionally, it also describes the affinity requirements that should be met during run-time, but the VM can still be run if the requirements cannot be satisfied. This setting is available via `vmAffinity` and `vmAntiAffinity` fields in `spec.affinity`.

#### PreferredDuringSchedulingPreferredDuringExecution

PreferredDuringSchedulingPreferredDuringExecution describes affinity requirements that should be met, but the VM can still be scheduled if the requirement cannot be satisfied. The scheduler will prefer to schedule VMs that satisfy the affinity expressions specified by this field, but it may choose to violate one or more of the expressions. Additionally, it also describes the affinity requirements that should be met during run-time, but the VM can still be run if the requirements cannot be satisfied. This setting is available via `vmAffinity` and `vmAntiAffinity` fields in `spec.affinity`.

#### TopologyKey
The `topologyKey` field is specified with the VM Affinity/Anti-Affinity based scheduling constraints to designate the scope of the rule. Commonly used values include:

* `kubernetes.io/hostname` -- The rule is executed in the context of a node/host.
* `topology.kubernetes.io/zone` -- This rule is executed in the context of a zone.

### Validation rules

The above affinity/anti-affinity settings are available with the following rules in place:

* When topology key is in the context of a zone, the only supported verbs are PreferredDuringSchedulingPreferredDuringExecution and RequiredDuringSchedulingPreferredDuringExecution.
* When topology key is in the context of a host, the only supported verbs are PreferredDuringSchedulingPreferredDuringExecution and RequiredDuringSchedulingPreferredDuringExecution for VM-VM node-level anti-affinity scheduling.


### Examples

The following is an example of VM affinity that uses the topologyKey field to indicate the VM affinity rule applies to the Zone scope:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm-1
  namespace: my-namespace-1
  labels:
    app: my-app-1
spec:
  groupName: my-vm-group  # Optional
  affinity:
    vmAffinity:
      requiredDuringSchedulingPreferredDuringExecution:
      - labelSelector:
          matchLabels:
            app: my-app-1
        # The topology key is what designates the scope of the rule.
        # For example, "topologyKey: kubernetes.io/hostname" would
        # indicate the rule applies to nodes and not zones.
        # For more detail, please refer to
        # https://kubernetes.io/docs/concepts/scheduling-eviction/assign-pod-node/.
        topologyKey: topology.kubernetes.io/zone
```

#### VM Anti-Affinity

The following example shows VM anti-affinity at the host level, ensuring VMs with the label `tier: database` are distributed across different hosts:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: database-vm-1
  namespace: my-namespace-1
  labels:
    tier: database
spec:
  groupName: database-group  # Optional
  affinity:
    vmAntiAffinity:
      requiredDuringSchedulingPreferredDuringExecution:
      - labelSelector:
          matchLabels:
            tier: database
        topologyKey: kubernetes.io/hostname
```

### Affinity status

When the `VMHardAffinityDuringExecution` capability is enabled, `status.affinity.policies` reports every VM Operator affinity policy that applies to the VM and whether the VM currently complies with it. This includes policies requested by the VM's own `spec.affinity` and policies that other VMs requested and that apply to this VM because it carries the target labels.

```yaml
status:
  affinity:
    policies:
    - type: AntiAffinity
      strictness: RequiredDuringSchedulingPreferredDuringExecution
      topologyKey: kubernetes.io/hostname
      targets:
      - key: tier
        value: database
      policyID: 8f1c2d0e-1b2a-4c3d-9e8f-0a1b2c3d4e5f
      compliance: Compliant
      origin: Self
```

Each entry has the following fields:

| Field | Description |
|-------|-------------|
| `type` | `Affinity` or `AntiAffinity`. |
| `strictness` | The verb from `spec.affinity` that produced the policy, such as `RequiredDuringSchedulingPreferredDuringExecution`. |
| `topologyKey` | `kubernetes.io/hostname` for a host-level policy or `topology.kubernetes.io/zone` for a zone-level policy. |
| `targets` | The label key/value pairs the policy matches, sorted by key and then value. |
| `policyID` | The vCenter compute policy ID. Empty while `compliance` is `Pending`. |
| `compliance` | See below. |
| `origin` | `Self` when the VM's own `spec.affinity` requests the policy. `Peer` when another VM's `spec.affinity` requests it and it applies to this VM because the VM carries the target labels. |

The `compliance` field is one of:

| Value | Meaning |
|-------|---------|
| `Pending` | VM Operator has not yet mapped the policy to its vCenter policy ID. This is expected shortly after the affinity is requested, and the entry is completed without any action. |
| `Compliant` | vCenter reports that the VM satisfies the policy. |
| `NotCompliant` | vCenter reports that the VM violates the policy. |
| `NotApplicable` | vCenter reports that the policy does not currently apply to the VM. |
| `Unknown` | vCenter reports a compliance state that VM Operator does not recognize. |

Notes:

- Compliance is the value that vCenter most recently recorded. Changes are reflected on the VM without any action from the user.
- `status.affinity` is removed when no affinity policy applies to the VM, and it is not set when the capability is disabled.
- Policies in vCenter that were not created by VM Operator are not reported.
- Entries are sorted, so the order is stable across reconciles.

## VirtualMachine Groups

VirtualMachine Groups provide a way to manage multiple VMs as a single unit, enabling coordinated operations and advanced placement capabilities.

### Group Membership

A VM becomes a member of a group by setting its `spec.groupName` field to the name of a VirtualMachineGroup in the same namespace:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: web-server-1
  namespace: my-namespace
spec:
  groupName: web-tier-group  # Join the web-tier-group
  className: my-vm-class
  imageName: ubuntu-22.04
  storageClass: my-storage-class
```

When a VM joins a group:

- An owner reference to the group is automatically added to the VM
- The VM appears in the group's `status.members` list
- The VM inherits the group's power state management

### VirtualMachineGroup Resource

The VirtualMachineGroup resource defines how a collection of VMs should be managed:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineGroup
metadata:
  name: web-tier-group
  namespace: my-namespace
spec:
  # Optional: This group can itself belong to another group
  groupName: application-group
  # Power state management for all group members
  powerState: PoweredOn
  # Boot order defines startup sequence
  bootOrder:
  - members:
    - name: database-vm
      kind: VirtualMachine
  - members:
    - name: app-server-1
      kind: VirtualMachine
    - name: app-server-2
      kind: VirtualMachine
    powerOnDelay: 10s
    powerOffDelay: 30s
  - members:
    - name: web-server-1
      kind: VirtualMachine
    - name: web-server-2
      kind: VirtualMachine
    powerOnDelay: 5s
```

### Boot Ordering

Boot ordering allows you to control the startup sequence of VMs within a group:

- **Boot groups**: VMs are organized into sequential boot groups
- **Parallel startup**: All members within a boot group start simultaneously
- **Delays**: Optional delays between boot groups ensure dependencies are ready
- **Power on**: When powering on, boot groups are processed in order, one at a time (see [Power-On Ordering](#power-on-ordering))
- **Power off**: When powering off, boot groups are processed in reverse order, one at a time (see [Power-Off Ordering](#power-off-ordering))

Example use cases:
- Starting database servers before application servers
- Ensuring infrastructure services are ready before dependent workloads
- Implementing multi-tier application startup sequences

### Power-On Ordering

When a group's `spec.powerState` is set to `PoweredOn`, the boot groups power on in order (first boot group first):

- **One boot group at a time**: A boot group powers on only after every member of the previous boot group is powered on. A VM counts as powered on when its `status.powerState` is `PoweredOn`. VM Operator does not wait for the guest operating system or VMware Tools to be ready. The members of a boot group that waits keep their current desired power state, and their `PowerStateSynced` condition has the reason `Queued`.
- **Delays count from completion**: `powerOnDelay` is a wait before the members of the boot group power on. It starts when the previous boot group is powered on, and it is not cumulative. In the example above, the database VM powers on first, the application servers power on 10 seconds after the database VM is powered on, and the web servers power on 5 seconds after both application servers are powered on.
- **First boot group, without a delay**: The first boot group has no previous boot group to wait for, so its `powerOnDelay` has no effect.
- **Members that do not power on**: A member that does not exist, that does not have `spec.groupName` set to the group, or that cannot power on, stops the power on at its boot group. For example, a VM that has a `poweron.check.vmoperator.vmware.com/` annotation does not power on until the annotation is removed, so later boot groups wait for it. Create or fix the member, or remove it from `spec.bootOrder`, to continue.
- **Nested groups**: A member group counts as powered on when all of its VMs, at any depth, are powered on. During a power on, the member group's `PowerStateSynced` condition names the VM that is not yet powered on.
- **Changes during a power on**: The group works out the next step from its current spec and the current state of its members. If a member of a boot group that already started is powered off, the group powers it on again, and later boot groups wait for it. This also applies to the VMs of a member group. Edits to the group, such as a changed `spec.bootOrder`, apply from the next step.

The power on is complete when every boot group is powered on. After that, a member whose power state is changed directly is reported with the reason `NotSynced`, and the group does not change it back.

### Power-Off Ordering

When a group's `spec.powerState` is set to `PoweredOff`, the boot groups power off in reverse order (last boot group first):

- **One boot group at a time**: A boot group powers off only after every member of the group before it in the power-off sequence (the next higher index) is powered off. This applies to every `powerOffMode`. The members of a boot group that waits keep their current desired power state, and their `PowerStateSynced` condition has the reason `Queued`.
- **Delays count from completion**: `powerOffDelay` is a wait before the members of the boot group power off. It starts when the previous boot group is powered off, and it is not cumulative. In the example above, the web servers power off first, the application servers power off 30 seconds after both web servers are powered off, and the database VM powers off as soon as both application servers are powered off.
- **Last boot group, without a delay**: The last boot group is the first to power off. It has no earlier group in the power-off sequence to wait for, so its `powerOffDelay` has no effect.
- **Power off modes**: `powerOffMode` keeps its usual meaning for each VM. With `TrySoft`, a VM that does not shut down within 5 minutes is powered off hard. With `Soft`, VM Operator never powers off a VM hard, so the next boot group waits until the VM is powered off.
- **Suspended VMs**: A suspended VM counts as powered off when `powerOffMode` is `Soft`, because a soft power off does not act on a suspended VM. With `Hard` and `TrySoft`, the VM is powered off first.
- **Missing members**: A member that does not exist, or that does not have `spec.groupName` set to the group, stops the power off at its boot group. Create the member or remove it from `spec.bootOrder` to continue.
- **Nested groups**: A member group counts as powered off when all of its VMs, at any depth, are powered off. During a power off, the member group's `PowerStateSynced` condition names the VM that is not yet powered off.
- **Changes during a power off**: The group works out the next step from its current spec and the current state of its members. If a member of a boot group that already started is powered on, the group powers it off again, and later boot groups wait for it. This also applies to the VMs of a member group. Edits to the group, such as a new `powerOffMode` or a changed `spec.bootOrder`, apply from the next step. A guest shutdown that is already running is not interrupted.

The power off is complete when every boot group is powered off. After that, a member whose power state is changed directly is reported with the reason `NotSynced`, and the group does not change it back.

If a power off cannot continue, for example because a guest does not shut down in `Soft` mode, change the group's `powerOffMode`, change `spec.powerState`, or remove the member from `spec.bootOrder`.

### Nested Groups

VirtualMachineGroups can be hierarchical - a group can belong to another group by setting its own `spec.groupName` field:

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineGroup
metadata:
  name: database-group
  namespace: my-namespace
spec:
  groupName: application-group  # This group belongs to application-group
  powerState: PoweredOn
```

This enables:

- Multi-level organizational structures
- Cascading power management
- Complex application topologies

### Power State Management

Groups provide coordinated power state control:

- **Group power state**: Setting `spec.powerState` on a group affects all members
- **Synchronized operations**: Members are powered on/off according to boot order
- **State inheritance**: New members added to a powered-on group will be powered on

### Placement Decisions

Groups can influence VM placement through:

- **Affinity rules**: VMs in a group can define affinity/anti-affinity rules
- **Placement status**: The group's `status.members[].placement` shows placement recommendations
- **Datastore recommendations**: Optimal datastore placement for group members

### Group Status

The VirtualMachineGroup status provides visibility into:

```yaml
status:
  members:
  - name: web-server-1
    kind: VirtualMachine
    conditions:
    - type: GroupLinked
      status: "True"
    - type: PowerStateSynced
      status: "True"
    - type: PlacementReady
      status: "True"
    placement:
      datastores:
      - name: datastore1
        id: datastore-123
  - name: database-vm
    kind: VirtualMachine
    conditions:
    - type: GroupLinked
      status: "True"
  lastUpdatedPowerStateTime: "2024-01-15T10:30:00Z"
  conditions:
  - type: Ready
    status: "True"
```

### Conditions

Groups and their members report various conditions:

**Group Conditions**:
- `Ready`: The group and all its members are in the desired state

**Member Conditions**:
- `GroupLinked`: Member exists and has `spec.groupName` set to this group
- `PowerStateSynced`: Member's power state matches the group's desired state. When it is false, the reason is `Pending` while the group's power state is applied, `Queued` while the member waits for an earlier boot group to reach the target power state, or `NotSynced` when the member's power state was changed directly
- `PlacementReady`: Placement decision is available for this member

### Best Practices

1. **Naming conventions**: Use descriptive group names that indicate purpose (e.g., `web-tier-group`, `database-cluster`)

1. **Boot order design**:
    - Place independent services in the same boot group
    - Use delays sparingly to avoid slow startup times
    - Test boot sequences to ensure dependencies are met

1. **Affinity planning**:
    - Design affinity rules at the group level for consistency
    - Consider both zone and host-level distribution

1. **Power management**:
    - Avoid setting individual VM power states when using groups
    - Use group power state for coordinated control
    - Monitor member conditions to ensure synchronization

1. **Group hierarchy**:
    - Keep nesting levels reasonable (2-3 levels max)
    - Use hierarchy to model real application relationships
    - Ensure parent groups account for child group dependencies

## Schema Upgrade

VM Operator automatically upgrades `VirtualMachine` resources to match the current schema, build version, and activated features. This process ensures existing VMs benefit from new capabilities without manual intervention.

### Overview

When VM Operator is upgraded or new capabilities are activated, existing `VirtualMachine` resources may need their specifications enriched with data from the underlying vSphere VM. This process, called _schema upgrade_, happens automatically during VM reconciliation and ensures that:

1. The VM's spec reflects the actual state in vSphere
2. New features can operate on existing VMs
3. Users can modify VMs using the latest API fields

### Upgrade Tracking

Schema upgrades are tracked using three annotations on each `VirtualMachine`:

| Annotation | Description |
|------------|-------------|
| `vmoperator.vmware.com/upgraded-to-build-version` | The build version of VM Operator when the VM was last upgraded |
| `vmoperator.vmware.com/upgraded-to-schema-version` | The API schema version when the VM was last upgraded (e.g., `v1alpha6`) |
| `vmoperator.vmware.com/upgraded-to-feature-version` | A bitmask tracking which feature-specific upgrades have been applied |

A VM is considered fully upgraded when all three annotations match the current runtime values. Until then, certain operations may be skipped or restricted.

### Feature Versions

The feature version is a bitmask that tracks feature-specific schema upgrades:

| Feature Bit | Value | Description |
|-------------|:-----:|-------------|
| `Base` | 1 | Basic upgrade including BIOS UUID, Instance UUID, and Cloud-Init instance UUID reconciliation |
| `VMSharedDisks` | 2 | Adds controller and device information to support shared disks and advanced placement |
| `AllDisksArePVCs` | 4 | Backfills unmanaged volumes into `spec.volumes` to enable PVC-based management |

The feature version is computed by OR'ing together all activated feature bits. For example, if both `VMSharedDisks` and `AllDisksArePVCs` are enabled, the feature version would be `7` (1 | 2 | 4).

### Upgrade Process

The schema upgrade process runs during VM reconciliation and consists of several stages:

#### Base Upgrade

When a VM's feature version doesn't include the `Base` bit, the following fields are reconciled from vSphere:

* `spec.biosUUID` - The VM's BIOS UUID
* `spec.instanceUUID` - The VM's instance UUID
* `metadata.annotations["vmoperator.vmware.com/instance-id"]` - Cloud-Init instance UUID

#### Volume Backfill

When the `AllDisksArePVCs` feature is enabled and the VM's feature version doesn't include this bit, unmanaged volumes (disks from the VM image) are backfilled into `spec.volumes`. This process:

1. Identifies all virtual disks attached to the VM in vSphere
2. Filters out First Class Disks (FCDs) and linked clones
3. For each unmanaged disk not already in `spec.volumes`, creates a new volume entry with:
    * A generated name
    * Controller placement information (`controllerType`, `controllerBusNumber`)
    * Unit number

The backfill operation sets a condition `VirtualMachineUnmanagedVolumesBackfilled` and temporarily pauses reconciliation to allow the spec update to be persisted.

!!! note
    Volume backfill does not create PersistentVolumeClaim references for unmanaged disks. It only adds the volume metadata to enable consistent volume management.

#### Controller Reconciliation

For each controller present in vSphere but missing from `spec.hardware`, a new controller entry is created:

* **IDE Controllers**: Added to `spec.hardware.ideControllers` with bus number
* **NVME Controllers**: Added to `spec.hardware.nvmeControllers` with bus number and sharing mode
* **SATA Controllers**: Added to `spec.hardware.sataControllers` with bus number
* **SCSI Controllers**: Added to `spec.hardware.scsiControllers` with:
    * Bus number
    * Controller type (ParaVirtual, BusLogic, LsiLogic, LsiLogicSAS)
    * Sharing mode (None, Physical, Virtual)

#### Device Reconciliation

For disks and CD-ROMs already defined in `spec.volumes` or `spec.hardware.cdrom`, placement information is backfilled:

* **Disk Placement**: For each PVC volume, the schema upgrade process:
    1. Queries `CnsNodeVmAttachment` resources to map PVC names to disk UUIDs
    2. Matches disk UUIDs to virtual disks in vSphere
    3. Backfills `unitNumber`, `controllerType`, and `controllerBusNumber` if missing
    4. Skips backfill if any existing placement field conflicts with vSphere state

* **CD-ROM Placement**: For each CD-ROM device, placement fields are similarly backfilled based on the actual device configuration in vSphere.

The backfill is atomic - either all three placement fields (`unitNumber`, `controllerType`, `controllerBusNumber`) are set together, or none are modified. This prevents partial state that could lead to validation errors.

### Mutation Webhook Behavior

The `VirtualMachine` mutation webhook sets default values for volumes and controllers during create and update operations:

#### Volume Defaults

When a volume with a PersistentVolumeClaim is added:

1. **Application-Based Defaults**: If `applicationType` is specified:
    * `OracleRAC`: Sets `diskMode: IndependentPersistent` and volume `sharingMode: MultiWriter`
    * `MicrosoftWSFC`: Sets `diskMode: IndependentPersistent` and volume `sharingMode: None`

2. **Standard Defaults**: If no `applicationType` is specified:
    * `diskMode`: Defaults to `Persistent`
    * Volume `sharingMode`: Defaults to `None`

#### Controller Creation

When a volume is added and no suitable controller exists (only if the VM is already schema-upgraded):

1. The webhook identifies the required controller based on `applicationType` or default logic
2. If no matching controller exists with available slots, a new controller is added:
    * `OracleRAC`: Creates a ParaVirtual SCSI controller with `sharingMode: None`
    * `MicrosoftWSFC`: Creates a ParaVirtual SCSI controller with `sharingMode: Physical`
    * Default: Creates a ParaVirtual SCSI controller with `sharingMode: None`

3. Controller creation is skipped if 4 controllers of that type already exist

!!! note
    Controller creation and volume defaults are only applied during update operations if the VM's schema upgrade annotations indicate it is fully upgraded. This prevents conflicts during the upgrade process.

### Validation Webhook Behavior

The `VirtualMachine` validation webhook enforces placement and application-specific constraints:

#### Placement Validation

For VMs that have been schema-upgraded, volume placement fields are validated:

* `unitNumber`: Required for existing VMs (not required when first creating a VM)
* `controllerType`: Required for existing VMs (not required when first creating a VM)
* `controllerBusNumber`: Required for existing VMs (not required when first creating a VM)

These requirements ensure that once a volume is placed, its location is explicitly tracked and cannot be inadvertently changed.

#### Application Type Validation

When `applicationType` is specified, the validator ensures:

* **OracleRAC volumes**:
    * Volume `sharingMode` must be `MultiWriter`
    * `diskMode` must be `IndependentPersistent`

* **MicrosoftWSFC volumes**:
    * `diskMode` must be `IndependentPersistent`

If these constraints are violated, the validation webhook rejects the request with a detailed error message.

### Upgrade Lifecycle Example

Consider a VM originally created before `VMSharedDisks` support was added:

1. **Initial State**: VM has an unmanaged disk from the image, no annotations
2. **Build Version Upgrade**: `upgraded-to-build-version` and `upgraded-to-schema-version` are set
3. **Base Feature Upgrade**: BIOS and instance UUIDs are reconciled, `upgraded-to-feature-version: "1"` is set
4. **AllDisksArePVCs Enabled**: Unmanaged volumes are backfilled into `spec.volumes`, feature version becomes `"5"` (1 | 4)
5. **VMSharedDisks Enabled**: Controllers are added to `spec.hardware.scsiControllers`, placement info is backfilled for all volumes, feature version becomes `"7"` (1 | 2 | 4)
6. **Fully Upgraded**: VM can now be modified with full placement control and application-specific volume configurations

### Checking Upgrade Status

You can check if a VM has been fully upgraded by examining its annotations:

```bash
kubectl get vm my-vm -o jsonpath='{.metadata.annotations}' | jq
```

Example output for a fully upgraded VM:

```json
{
  "vmoperator.vmware.com/upgraded-to-build-version": "v1.2.3",
  "vmoperator.vmware.com/upgraded-to-schema-version": "v1alpha6",
  "vmoperator.vmware.com/upgraded-to-feature-version": "7"
}
```

If the `upgraded-to-feature-version` value is less than the expected value for all enabled features, the VM is still undergoing schema upgrade. The upgrade will complete automatically during the next reconciliation.
## VirtualMachine Snapshots

VirtualMachine Snapshots can be taken by creating a VirtualMachineSnapshot CR.
This uses the provider APIs to take a snapshot of the VM

### Creating a Snapshot

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachineSnapshot
metadata:
  name: snap-2
spec:
  description: "Snapshot of my-vm with memory"
  vmName: my-vm
  memory: true
```

### Reverting to a Snapshot

Once a snapshot is created, the VM can be reverted to the snapshot by
specifying `spec.currentSnapshotName` to the desired snapshot.

```yaml
apiVersion: vmoperator.vmware.com/v1alpha6
kind: VirtualMachine
metadata:
  name: my-vm
spec:
  currentSnapshotName: snap-1
```

The VM would be reverted to the snapshotted state if the revert operation
is successful. After a successful revert operation, `spec.currentSnapshotName`
would become unset.

### Further Information

See more information about the VirtualMachineSnapshot resource:

- [VirtualMachineSnapshot concept](./vm-snapshot.md) documentation
- VirtualMachineSnapshot API reference
