# v1alpha6

Package v1alpha6 is one of the schemas for VM Operator.


---

## Kinds


### ClusterVirtualMachineImage



ClusterVirtualMachineImage is the schema for the clustervirtualmachineimages
API.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `ClusterVirtualMachineImage`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineImageSpec](#virtualmachineimagespec)_ |  |
| `status` _[VirtualMachineImageStatus](#virtualmachineimagestatus)_ |  |

### VirtualMachine



VirtualMachine is the schema for the virtualmachines API and represents the
desired state and observed status of a virtualmachines resource.

_Appears in:_
- [VirtualMachineTemplate](#virtualmachinetemplate)

| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachine`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineSpec](#virtualmachinespec)_ |  |
| `status` _[VirtualMachineStatus](#virtualmachinestatus)_ |  |

### VirtualMachineClass



VirtualMachineClass is the schema for the virtualmachineclasses API and
represents the desired state and observed status of a virtualmachineclasses
resource.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineClass`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineClassSpec](#virtualmachineclassspec)_ |  |
| `status` _[VirtualMachineClassStatus](#virtualmachineclassstatus)_ |  |

### VirtualMachineClassInstance



VirtualMachineClassInstance is the schema for the virtualmachineclassinstances API and
represents the desired state and observed status of a virtualmachineclassinstance
resource.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineClassInstance`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)_ |  |
| `status` _[VirtualMachineClassInstanceStatus](#virtualmachineclassinstancestatus)_ |  |

### VirtualMachineClassInventory



VirtualMachineClassInventory shows what VMs can get from one or more
VirtualMachineClass objects in one zone. VM Operator creates and updates
inventories; do not edit them.

In the system namespace there is one inventory for each class in each of its
zones. It holds the policy of the class clamped to the hardware of the zone. In
any other namespace with classes there is one inventory for each zone of the
namespace, with the name of the zone. It merges what the system inventories
have for the classes of the namespace that have the zone. A class of the
namespace is a copy of the system class with the name in its spec.externalID. A
class has the zones in its spec.zones, or every zone when that is unset.

Each inventory has the label topology.kubernetes.io/zone, and one label for each
class that it covers: class.vmoperator.vmware.com/ followed by the spec.name of
the class, with an empty value. Two classes in the system namespace can have the
same spec.name. To find the system inventory of a class, list with both labels,
and take the one whose spec.classNames has only the spec.externalID of the
class.

The merged policy covers what at least one class permits: the smallest min, the
largest max, and the union of the allowed values. A default is only set when
every class that is available in the zone has the same one. A class whose VMs
cannot set a field does not change what the other classes permit. The field then
has no default, a list has no min count, and an enum is not required, because a
VM of that class leaves the field unset.

An inventory is display only. A merged policy can include values that no
single class permits, so a VM is always checked against the class it names.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineClassInventory`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineClassInventorySpec](#virtualmachineclassinventoryspec)_ |  |
| `status` _[VirtualMachineClassInventoryStatus](#virtualmachineclassinventorystatus)_ |  |

### VirtualMachineGroup



VirtualMachineGroup is the schema for the VirtualMachineGroup API and
represents the desired state and observed status of a VirtualMachineGroup
resource.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineGroup`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineGroupSpec](#virtualmachinegroupspec)_ |  |
| `status` _[VirtualMachineGroupStatus](#virtualmachinegroupstatus)_ |  |

### VirtualMachineGroupPublishRequest



VirtualMachineGroupPublishRequest defines the information necessary to
publish the VirtualMachines in a VirtualMachineGroup as VirtualMachineImages
to an image registry.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineGroupPublishRequest`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineGroupPublishRequestSpec](#virtualmachinegrouppublishrequestspec)_ |  |
| `status` _[VirtualMachineGroupPublishRequestStatus](#virtualmachinegrouppublishrequeststatus)_ |  |

### VirtualMachineImage



VirtualMachineImage is the schema for the virtualmachineimages API.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineImage`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineImageSpec](#virtualmachineimagespec)_ |  |
| `status` _[VirtualMachineImageStatus](#virtualmachineimagestatus)_ |  |

### VirtualMachineImageCache



VirtualMachineImageCache is the schema for the
virtualmachineimagecaches API.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineImageCache`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineImageCacheSpec](#virtualmachineimagecachespec)_ |  |
| `status` _[VirtualMachineImageCacheStatus](#virtualmachineimagecachestatus)_ |  |

### VirtualMachinePublishRequest



VirtualMachinePublishRequest defines the information necessary to publish a
VirtualMachine as a VirtualMachineImage to an image registry.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachinePublishRequest`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachinePublishRequestSpec](#virtualmachinepublishrequestspec)_ |  |
| `status` _[VirtualMachinePublishRequestStatus](#virtualmachinepublishrequeststatus)_ |  |

### VirtualMachineReplicaSet



VirtualMachineReplicaSet is the schema for the virtualmachinereplicasets API.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineReplicaSet`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineReplicaSetSpec](#virtualmachinereplicasetspec)_ |  |
| `status` _[VirtualMachineReplicaSetStatus](#virtualmachinereplicasetstatus)_ |  |

### VirtualMachineReservedProfile



VirtualMachineReservedProfile is the schema for the
virtualmachinereservedprofiles API and
represents the desired state and observed status of a
virtualmachinereservedprofiles resource.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineReservedProfile`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineReservedProfileSpec](#virtualmachinereservedprofilespec)_ |  |
| `status` _[VirtualMachineReservedProfileStatus](#virtualmachinereservedprofilestatus)_ |  |

### VirtualMachineService



VirtualMachineService is the Schema for the virtualmachineservices API.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineService`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineServiceSpec](#virtualmachineservicespec)_ |  |
| `status` _[VirtualMachineServiceStatus](#virtualmachineservicestatus)_ |  |

### VirtualMachineSetResourcePolicy



VirtualMachineSetResourcePolicy is the Schema for the virtualmachinesetresourcepolicies API.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineSetResourcePolicy`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineSetResourcePolicySpec](#virtualmachinesetresourcepolicyspec)_ |  |
| `status` _[VirtualMachineSetResourcePolicyStatus](#virtualmachinesetresourcepolicystatus)_ |  |

### VirtualMachineSnapshot



VirtualMachineSnapshot is the schema for the virtualmachinesnapshot API.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineSnapshot`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineSnapshotSpec](#virtualmachinesnapshotspec)_ |  |
| `status` _[VirtualMachineSnapshotStatus](#virtualmachinesnapshotstatus)_ |  |

### VirtualMachineWebConsoleRequest



VirtualMachineWebConsoleRequest allows the creation of a one-time, web
console connection to a VM.



| Field | Description |
| --- | --- |
| `apiVersion` _string_ | `vmoperator.vmware.com/v1alpha6`
| `kind` _string_ | `VirtualMachineWebConsoleRequest`
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineWebConsoleRequestSpec](#virtualmachinewebconsolerequestspec)_ |  |
| `status` _[VirtualMachineWebConsoleRequestStatus](#virtualmachinewebconsolerequeststatus)_ |  |


## Types
### AffinitySpec



AffinitySpec defines the group of affinity scheduling rules.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `vmAffinity` _[VMAffinitySpec](#vmaffinityspec)_ | VMAffinity describes affinity scheduling rules related to other VMs. |
| `vmAntiAffinity` _[VMAntiAffinitySpec](#vmantiaffinityspec)_ | VMAntiAffinity describes anti-affinity scheduling rules related to other
VMs. |

### BoolPolicy



BoolPolicy describes a boolean default and whether it can be overridden.

_Appears in:_
- [VGPUDeviceAllowed](#vgpudeviceallowed)
- [VGPUDeviceResolvedAllowed](#vgpudeviceresolvedallowed)
- [VirtualMachineClassAdvancedPolicy](#virtualmachineclassadvancedpolicy)
- [VirtualMachineClassCPUAdvancedPolicy](#virtualmachineclasscpuadvancedpolicy)
- [VirtualMachineClassCPUTopologyPolicy](#virtualmachineclasscputopologypolicy)
- [VirtualMachineClassMemoryAdvancedPolicy](#virtualmachineclassmemoryadvancedpolicy)
- [VirtualMachineClassZoneAdvancedPolicy](#virtualmachineclasszoneadvancedpolicy)

| Field | Description |
| --- | --- |
| `default` _boolean_ | Default is the value supplied by the class. It must be set when
allowOverride is false.
If unset, the class supplies no value and vSphere decides. |
| `allowOverride` _boolean_ | AllowOverride permits a VM of this class to set a different value. When
false, the default is fixed and a VM may not change it.
If unset, a VM may set a different value. |

### BootDelayPolicy



BootDelayPolicy is the boot delay a class supplies to a VM that leaves the
field unset.

_Appears in:_
- [VirtualMachineClassBootOptionsPolicy](#virtualmachineclassbootoptionspolicy)

| Field | Description |
| --- | --- |
| `default` _[Duration](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#duration-v1-meta)_ | Default is the default duration, as a duration string such as "10s" or
"1m30s". It must not be negative.
If unset, the class supplies no default duration. |

### BootDiskCapacityPolicy



BootDiskCapacityPolicy is the boot disk capacity a class supplies to a VM
that leaves the field unset.

_Appears in:_
- [VirtualMachineClassAdvancedPolicy](#virtualmachineclassadvancedpolicy)
- [VirtualMachineClassZoneAdvancedPolicy](#virtualmachineclasszoneadvancedpolicy)

| Field | Description |
| --- | --- |
| `default` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Default is the default capacity, as a quantity string such as "100Gi". It
must be greater than zero.
If unset, the class supplies no default capacity. |

### BootRetryDelayPolicy



BootRetryDelayPolicy is the boot retry delay a class supplies to a VM that
leaves the field unset.

_Appears in:_
- [VirtualMachineClassBootOptionsPolicy](#virtualmachineclassbootoptionspolicy)

| Field | Description |
| --- | --- |
| `default` _[Duration](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#duration-v1-meta)_ | Default is the default duration, as a duration string such as "10s" or
"1m30s". It must not be negative.
If unset, the class supplies no default duration. |

### BootRetryPolicy



BootRetryPolicy is a boot retry setting a class supplies to a VM that
leaves the field unset.

_Appears in:_
- [VirtualMachineClassBootOptionsPolicy](#virtualmachineclassbootoptionspolicy)

| Field | Description |
| --- | --- |
| `default` _[VirtualMachineBootOptionsBootRetry](#virtualmachinebootoptionsbootretry)_ | Default is Enabled or Disabled.
If unset, the class supplies no default. |

### CPUFrequency

_Underlying type:_ `string`

CPUFrequency is a CPU frequency with a required unit, either MHz or GHz,
for example "200MHz" or "2.4GHz". The unit is case-sensitive. A GHz value
may have up to three decimal places, so it always resolves to a whole number
of MHz ("2.4GHz" is 2400 MHz). A bare integer, the Kubernetes "m" (milli)
suffix and every other quantity suffix are rejected.

_Appears in:_
- [CPUFrequencyRange](#cpufrequencyrange)
- [VirtualMachineResourceQuantity](#virtualmachineresourcequantity)


### CPUFrequencyRange



CPUFrequencyRange describes a CPU frequency default with optional inclusive
bounds. An omitted bound is open. Bounds do not supply an implicit default.
In a class spec, a range with a bound must have a default. The class webhook
checks this instead of the schema, because a status that merges classes with
different defaults has bounds and no default.

_Appears in:_
- [VirtualMachineClassResourcePolicy](#virtualmachineclassresourcepolicy)

| Field | Description |
| --- | --- |
| `min` _[CPUFrequency](#cpufrequency)_ | Min is the inclusive lower bound, for example "200MHz" or "2GHz".
If unset, the range has no lower bound. |
| `max` _[CPUFrequency](#cpufrequency)_ | Max is the inclusive upper bound, for example "3GHz".
If unset, the range has no upper bound. |
| `default` _[CPUFrequency](#cpufrequency)_ | Default is the value supplied by this class, for example "2.4GHz". It must
be within min and max. In a class spec, it must be set when min or max is
set.
If unset, the class supplies no default value. |

### ChangeBlockTrackingPolicy



ChangeBlockTrackingPolicy is the change block tracking setting a class
supplies to a VM that leaves the field unset.

_Appears in:_
- [VirtualMachineClassAdvancedPolicy](#virtualmachineclassadvancedpolicy)
- [VirtualMachineClassZoneAdvancedPolicy](#virtualmachineclasszoneadvancedpolicy)

| Field | Description |
| --- | --- |
| `default` _boolean_ | Default is the default value: true or false.
If unset, the class supplies no default value. |



### ClassLegacyCPUValue



ClassLegacyCPUValue is one legacy CPU request or limit.

_Appears in:_
- [ClassLegacyCPU](#classlegacycpu)

| Field | Description |
| --- | --- |
| `cores` _string_ | Cores is the CPU in cores as an older API version wrote it, in the
notation of a resource quantity. It is empty if the older API did not
set it. A limit of -1 means no limit and is never stored here: it
converts to an empty frequency range instead. |
| `mhz` _integer_ | MHz is the minimum host CPU frequency, in MHz, that converts between
the cores and the frequency of this value. It is zero until the class
mutation webhook records it, and it is fixed from then on, so a later
change in the cluster does not move a class. |

### CoalescingScheme

_Underlying type:_ `string`

CoalescingScheme specifies the interrupt coalescing scheme for a VMXNet3
interface.
Its value is one of the constants below. Other strings shorter than 128
characters are accepted for forward compatibility.

_Appears in:_
- [VirtualMachineNetworkInterfaceVMXNet3Spec](#virtualmachinenetworkinterfacevmxnet3spec)


### CountRange



CountRange bounds how many items a list, or an entry of a list, may hold.
It has no default: the default count is the length of the list's default.
An unset bound sets no class limit.

_Appears in:_
- [DynamicDirectPathIODeviceAllowed](#dynamicdirectpathiodeviceallowed)
- [DynamicDirectPathIODeviceListPolicy](#dynamicdirectpathiodevicelistpolicy)
- [DynamicDirectPathIODeviceResolvedAllowed](#dynamicdirectpathiodeviceresolvedallowed)
- [DynamicDirectPathIODeviceResolvedListPolicy](#dynamicdirectpathiodeviceresolvedlistpolicy)
- [ExtraConfigAllowed](#extraconfigallowed)
- [ExtraConfigListPolicy](#extraconfiglistpolicy)
- [Int32ListPolicy](#int32listpolicy)
- [NetworkInterfaceListPolicy](#networkinterfacelistpolicy)
- [VGPUDeviceAllowed](#vgpudeviceallowed)
- [VGPUDeviceListPolicy](#vgpudevicelistpolicy)
- [VGPUDeviceResolvedAllowed](#vgpudeviceresolvedallowed)
- [VGPUDeviceResolvedListPolicy](#vgpudeviceresolvedlistpolicy)

| Field | Description |
| --- | --- |
| `min` _integer_ | Min is the inclusive lower bound, 0 or greater.
If unset, the class sets no minimum count. |
| `max` _integer_ | Max is the inclusive upper bound, 0 or greater and not less than min.
If unset, the class sets no maximum count. |

### DynamicDirectPathIODevice



DynamicDirectPathIODevice is one Dynamic DirectPath I/O device a class
supplies to a VM.

_Appears in:_
- [DynamicDirectPathIODeviceListPolicy](#dynamicdirectpathiodevicelistpolicy)
- [DynamicDirectPathIODeviceResolvedListPolicy](#dynamicdirectpathiodeviceresolvedlistpolicy)

| Field | Description |
| --- | --- |
| `name` _string_ | Name identifies the device. It is unique among the devices of this list and
is 1 to 63 lowercase letters, digits or "-", starting and ending with a
letter or digit. |
| `vendorID` _integer_ | VendorID identifies the device vendor, from 0 to 65535. |
| `deviceID` _integer_ | DeviceID identifies the device model, from 0 to 65535. |
| `customLabel` _string_ | CustomLabel selects a device backing. It is passed through to the device,
and the allowed and denied lists do not match on it.
If unset, no custom label is passed to the device. |

### DynamicDirectPathIODeviceAllowed



DynamicDirectPathIODeviceAllowed permits the Dynamic DirectPath I/O devices
its key fields match.

_Appears in:_
- [DynamicDirectPathIODeviceListPolicy](#dynamicdirectpathiodevicelistpolicy)

| Field | Description |
| --- | --- |
| `vendorID` _integer_ | VendorID matches the vendor exactly, from 0 to 65535.
If unset, the entry matches a device from any vendor. |
| `deviceID` _integer_ | DeviceID matches the device model exactly, from 0 to 65535.
If unset, the entry matches any device model. |
| `count` _[CountRange](#countrange)_ | Count bounds how many devices this entry matches.
If unset, the class sets no limit on how many devices the entry matches. |

### DynamicDirectPathIODeviceListPolicy



DynamicDirectPathIODeviceListPolicy describes the Dynamic DirectPath I/O
devices of a class. Entries match devices by vendorID and deviceID.

_Appears in:_
- [VirtualMachineClassHardware](#virtualmachineclasshardware)

| Field | Description |
| --- | --- |
| `count` _[CountRange](#countrange)_ | Count bounds how many devices a VM may have.
If unset, the class sets no limit on the number of devices. |
| `default` _[DynamicDirectPathIODevice](#dynamicdirectpathiodevice) array_ | Default is the list of devices a VM of this class gets when the VM does
not specify its own list. A list the VM specifies replaces it and is
never merged with it. The number of devices in it must be within count.
If unset, a VM gets no devices by default. |
| `allowed` _[DynamicDirectPathIODeviceAllowed](#dynamicdirectpathiodeviceallowed)_ | Allowed lists the devices a VM may have, in at most 64 entries. The first
entry that matches a device applies to it. When set, a device that no entry
matches is not permitted, and when empty, no device is permitted.
If unset, any device is allowed. |
| `denied` _[DynamicDirectPathIODeviceMatcher](#dynamicdirectpathiodevicematcher) array_ | Denied lists the devices a VM may not have, in at most 64 entries. It is
checked before allowed.
If unset, no device is denied. |

### DynamicDirectPathIODeviceMatcher



DynamicDirectPathIODeviceMatcher matches Dynamic DirectPath I/O devices by
their key fields. An unset key field matches any device.

_Appears in:_
- [DynamicDirectPathIODeviceAllowed](#dynamicdirectpathiodeviceallowed)
- [DynamicDirectPathIODeviceListPolicy](#dynamicdirectpathiodevicelistpolicy)
- [DynamicDirectPathIODeviceResolvedAllowed](#dynamicdirectpathiodeviceresolvedallowed)

| Field | Description |
| --- | --- |
| `vendorID` _integer_ | VendorID matches the vendor exactly, from 0 to 65535.
If unset, the entry matches a device from any vendor. |
| `deviceID` _integer_ | DeviceID matches the device model exactly, from 0 to 65535.
If unset, the entry matches any device model. |

### DynamicDirectPathIODeviceResolvedAllowed



DynamicDirectPathIODeviceResolvedAllowed is one allowed entry of a class
resolved to the Dynamic DirectPath I/O devices of a zone.

_Appears in:_
- [DynamicDirectPathIODeviceResolvedListPolicy](#dynamicdirectpathiodeviceresolvedlistpolicy)

| Field | Description |
| --- | --- |
| `devices` _[DynamicDirectPathIODeviceMatcher](#dynamicdirectpathiodevicematcher) array_ | Devices lists the devices of the zone this entry applies to. A device
is in the list of the first class entry that matches it only. Each item is
one device model, with both vendorID and deviceID set. |
| `count` _[CountRange](#countrange)_ | Count bounds how many of these devices a VM may have in total.
If unset, the number of these devices has no limit. |

### DynamicDirectPathIODeviceResolvedListPolicy



DynamicDirectPathIODeviceResolvedListPolicy is a
DynamicDirectPathIODeviceListPolicy resolved to the devices of a zone. It
has no denied list, because the allowed entries already exclude denied
devices.

_Appears in:_
- [VirtualMachineClassZoneHardware](#virtualmachineclasszonehardware)

| Field | Description |
| --- | --- |
| `count` _[CountRange](#countrange)_ | Count bounds how many devices a VM may have.
If unset, the number of devices has no limit. |
| `default` _[DynamicDirectPathIODevice](#dynamicdirectpathiodevice) array_ | Default is the list a VM gets when it omits the list.
If unset, there are no default devices, or the classes of the inventory
have different ones. |
| `allowed` _[DynamicDirectPathIODeviceResolvedAllowed](#dynamicdirectpathiodeviceresolvedallowed)_ | Allowed has one entry for each allowed entry of the class that matches
at least one device of the zone, in the order of the class. A class with
no allowed list resolves to one entry with every device of the zone
that the class does not deny. When empty, no device is allowed. It has at
most 256 entries.
If unset, the classes of the inventory need more entries than that. |

### EFISecureBootPolicy



EFISecureBootPolicy is an EFI secure boot setting a class supplies to a VM
that leaves the field unset.

_Appears in:_
- [VirtualMachineClassBootOptionsPolicy](#virtualmachineclassbootoptionspolicy)

| Field | Description |
| --- | --- |
| `default` _[VirtualMachineBootOptionsEFISecureBoot](#virtualmachinebootoptionsefisecureboot)_ | Default is Enabled or Disabled.
If unset, the class supplies no default. |

### EnumPolicy



EnumPolicy describes a default and the permitted scalar values. An unset
allowed list permits any value and an empty one permits none. In a class
spec, a non-empty allowed list requires an explicit default, so no value is
supplied to VMs unless the class names it. The class webhook checks this
instead of the schema, because a status that merges classes with different
defaults has an allowed list and no default.

_Appears in:_
- [VirtualMachineClassCPUAdvancedPolicy](#virtualmachineclasscpuadvancedpolicy)
- [VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)
- [VirtualMachineClassInventoryStatus](#virtualmachineclassinventorystatus)
- [VirtualMachineClassSpec](#virtualmachineclassspec)

| Field | Description |
| --- | --- |
| `default` _string_ | Default is the value supplied by this class, at most 253 characters. It must
be one of the allowed values. In a class spec, it must be set when allowed is
not empty.
If unset, the class supplies no default value. |
| `allowed` _string_ | Allowed contains the permitted values. An empty list permits none. The
list holds at most 256 unique values of at most 253 characters each.
If unset, any value is permitted. |
| `required` _boolean_ | Required disallows an empty value after defaulting.
If unset, an empty value is permitted. |

### ExtraConfigAllowed



ExtraConfigAllowed permits the ExtraConfig items its key field matches.

_Appears in:_
- [ExtraConfigListPolicy](#extraconfiglistpolicy)

| Field | Description |
| --- | --- |
| `key` _string_ | Key is a glob pattern of 1 to 512 characters. A key without any of the characters *, ?, [ and \
matches exactly. A * matches any sequence of characters other than /, a ?
matches any single character other than /, [ ] matches one character from
a set or range, and \ escapes the next character, so \* matches a
literal asterisk. A pattern that ends in a lone \ is invalid.
If unset, the entry matches an item with any key. |
| `count` _[CountRange](#countrange)_ | Count bounds how many items this entry matches.
If unset, the class sets no limit on how many items the entry matches. |
| `value` _[StringPolicy](#stringpolicy)_ | Value bounds the value of the items this entry matches.
If unset, the class does not restrict the value of the items the entry
matches. |

### ExtraConfigListPolicy



ExtraConfigListPolicy describes the ExtraConfig of a class. Entries match
items by key.

_Appears in:_
- [VirtualMachineClassAdvancedPolicy](#virtualmachineclassadvancedpolicy)

| Field | Description |
| --- | --- |
| `count` _[CountRange](#countrange)_ | Count bounds how many items a VM may have.
If unset, the class sets no limit on the number of items. |
| `default` _KeyValuePair array_ | Default is the list of items a VM of this class gets when the VM does not
specify its own list. A list the VM specifies replaces it and is never
merged with it. It holds at most 256 items with unique, non-empty keys. Each
item must be permitted by denied and by the allowed entry that applies to
it, and the number of items must be within count and within the count of
each allowed entry. A key that a typed field of advanced covers, a key
reserved for the system and a network device key are not permitted.
If unset, a VM gets no items by default. |
| `allowed` _[ExtraConfigAllowed](#extraconfigallowed)_ | Allowed lists the items a VM may have, in at most 256 entries. The first
entry that matches an item applies to it. When set, an item that no entry
matches is not permitted, and when empty, no item is permitted.
If unset, any item is allowed. |
| `denied` _[ExtraConfigMatcher](#extraconfigmatcher) array_ | Denied lists the items a VM may not have, in at most 256 entries. It is
checked before allowed.
If unset, no item is denied. |

### ExtraConfigMatcher



ExtraConfigMatcher matches ExtraConfig items by their key field. An unset
key field matches any item.

_Appears in:_
- [ExtraConfigAllowed](#extraconfigallowed)
- [ExtraConfigListPolicy](#extraconfiglistpolicy)

| Field | Description |
| --- | --- |
| `key` _string_ | Key is a glob pattern of 1 to 512 characters. A key without any of the characters *, ?, [ and \
matches exactly. A * matches any sequence of characters other than /, a ?
matches any single character other than /, [ ] matches one character from
a set or range, and \ escapes the next character, so \* matches a
literal asterisk. A pattern that ends in a lone \ is invalid.
If unset, the entry matches an item with any key. |

### FirmwarePolicy



FirmwarePolicy is a firmware type a class supplies to a VM that leaves the
field unset. The image's firmware outranks it.

_Appears in:_
- [VirtualMachineClassBootOptionsPolicy](#virtualmachineclassbootoptionspolicy)

| Field | Description |
| --- | --- |
| `default` _[VirtualMachineBootOptionsFirmwareType](#virtualmachinebootoptionsfirmwaretype)_ | Default is the default firmware type: bios or efi.
If unset, the class supplies no default firmware type. |

### GroupMember



GroupMember describes a member of a VirtualMachineGroup.

_Appears in:_
- [VirtualMachineGroupBootOrderGroup](#virtualmachinegroupbootordergroup)

| Field | Description |
| --- | --- |
| `name` _string_ | Name is the name of member of this group. |
| `kind` _string_ | Kind is the kind of member of this group, which can be either
VirtualMachine or VirtualMachineGroup.

If omitted, it defaults to VirtualMachine. |

### GuestHeartbeatAction



GuestHeartbeatAction describes an action based on the guest heartbeat.

_Appears in:_
- [VirtualMachineReadinessProbeSpec](#virtualmachinereadinessprobespec)

| Field | Description |
| --- | --- |
| `thresholdStatus` _[GuestHeartbeatStatus](#guestheartbeatstatus)_ | ThresholdStatus is the value that the guest heartbeat status must be at or above to be
considered successful. |

### GuestHeartbeatStatus

_Underlying type:_ `string`

GuestHeartbeatStatus is the guest heartbeat status.

_Appears in:_
- [GuestHeartbeatAction](#guestheartbeataction)


### GuestInfoAction



GuestInfoAction describes a key from GuestInfo that must match the associated
value expression.

_Appears in:_
- [VirtualMachineReadinessProbeSpec](#virtualmachinereadinessprobespec)

| Field | Description |
| --- | --- |
| `key` _string_ | Key is the name of the GuestInfo key.

The key is automatically prefixed with "guestinfo." before being
evaluated. Thus if the key "guestinfo.mykey" is provided, it will be
evaluated as "guestinfo.guestinfo.mykey". |
| `value` _string_ | Value is a regular expression that is matched against the value of the
specified key.

An empty value is the equivalent of "match any" or ".*".

All values must adhere to the RE2 regular expression syntax as documented
at https://golang.org/s/re2syntax. Invalid values may be rejected or
ignored depending on the implementation of this API. Either way, invalid
values will not be considered when evaluating the ready state of a VM. |

### IDEControllerSpec





_Appears in:_
- [VirtualMachineHardwareSpec](#virtualmachinehardwarespec)

| Field | Description |
| --- | --- |
| `busNumber` _integer_ | BusNumber describes the desired bus number of the controller. |

### InstanceStorage



InstanceStorage provides information used to configure instance
storage volumes for a VirtualMachine.

_Appears in:_
- [InstanceStoragePolicy](#instancestoragepolicy)

| Field | Description |
| --- | --- |
| `storageClass` _string_ | StorageClass is the name of the storage class that provides the instance
storage volumes, independent of the storage class of the VM's other
volumes. Use a storage class that is available in the namespace of the
class, and set it whenever volumes is set.
If unset, the instance storage volumes cannot be provisioned. |
| `volumes` _[InstanceStorageVolume](#instancestoragevolume) array_ | Volumes describes the instance storage volumes each VM of the class gets
when it is created. Later changes to this list do not affect existing VMs.
If unset, no instance storage volumes are created. |

### InstanceStoragePolicy



InstanceStoragePolicy describes the instance storage of a class. Unlike a
device list, instance storage is only a default: it is copied to a VM once,
when the VM is created, and the class has no count, allowed or denied bounds
for it.

_Appears in:_
- [VirtualMachineClassHardware](#virtualmachineclasshardware)
- [VirtualMachineClassZoneHardware](#virtualmachineclasszonehardware)

| Field | Description |
| --- | --- |
| `default` _[InstanceStorage](#instancestorage)_ | Default is the instance storage a VM gets when it is created from the
class. The VM's instance storage volumes are a copy of it, and later
changes to the class do not affect existing VMs.
If unset, the class configures no instance storage. |

### InstanceStorageVolume



InstanceStorageVolume contains information required to create an
instance storage volume on a VirtualMachine.

_Appears in:_
- [InstanceStorage](#instancestorage)

| Field | Description |
| --- | --- |
| `size` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Size is the capacity of the instance storage volume, as a quantity
string such as "256Gi". |

### InstanceVolumeClaimVolumeSource



InstanceVolumeClaimVolumeSource contains information about the instance
storage volume claimed as a PVC.

_Appears in:_
- [PersistentVolumeClaimVolumeSource](#persistentvolumeclaimvolumesource)

| Field | Description |
| --- | --- |
| `storageClass` _string_ | StorageClass is the name of the Kubernetes StorageClass that provides
the backing storage for this instance storage volume. |
| `size` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Size is the size of the requested instance storage volume. |

### Int32ListPolicy



Int32ListPolicy describes a list of unique, non-negative 32-bit integer
values, such as a list of node IDs. Each item is the value itself, so there
is no per-entry count.

_Appears in:_
- [VirtualMachineClassAdvancedPolicy](#virtualmachineclassadvancedpolicy)
- [VirtualMachineClassZoneAdvancedPolicy](#virtualmachineclasszoneadvancedpolicy)

| Field | Description |
| --- | --- |
| `count` _[CountRange](#countrange)_ | Count bounds how many values a VM may have.
If unset, the class sets no limit on the number of values. |
| `default` _integer_ | Default is the list of values a VM of this class gets when the VM does
not specify its own list. A list the VM specifies replaces it and is
never merged with it. It holds at most 64 unique values, each 0 or greater,
that allowed and denied permit, and their number must be within count.
If unset, a VM gets no values by default. |
| `allowed` _integer_ | Allowed lists the values a VM may have, at most 256 unique values, each 0 or
greater. When set, a value that is not listed is not permitted, and when
empty, no value is permitted.
If unset, any valid value is allowed. |
| `denied` _integer array_ | Denied lists the values a VM may not have, at most 64 unique values, each 0
or greater. It is checked before allowed.
If unset, no value is denied. |

### IntRange



IntRange describes a 32-bit integer default and optional inclusive bounds.
In a class spec, a range with a bound must have a default. The class webhook
checks this instead of the schema, because a status that merges classes with
different defaults has bounds and no default.

_Appears in:_
- [VirtualMachineClassCPUTopologyPolicy](#virtualmachineclasscputopologypolicy)
- [VirtualMachineClassHardware](#virtualmachineclasshardware)
- [VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)
- [VirtualMachineClassInventoryStatus](#virtualmachineclassinventorystatus)
- [VirtualMachineClassSpec](#virtualmachineclassspec)
- [VirtualMachineClassZoneHardware](#virtualmachineclasszonehardware)

| Field | Description |
| --- | --- |
| `min` _integer_ | Min is the inclusive lower bound.
If unset, the range has no lower bound. |
| `max` _integer_ | Max is the inclusive upper bound.
If unset, the range has no upper bound. |
| `default` _integer_ | Default is the value supplied by the class. It must be within min and max.
In a class spec, it must be set when min or max is set.
If unset, the class supplies no default value. |

### LoadBalancerIngress



LoadBalancerIngress represents the status of a load balancer ingress point:
traffic intended for the service should be sent to an ingress point.
IP or Hostname may both be set in this structure. It is up to the consumer to
determine which field should be used when accessing this LoadBalancer.

_Appears in:_
- [LoadBalancerStatus](#loadbalancerstatus)

| Field | Description |
| --- | --- |
| `ip` _string_ | IP is set for load balancer ingress points that are specified by an IP
address. |
| `hostname` _string_ | Hostname is set for load balancer ingress points that are specified by a
DNS address. |

### LoadBalancerStatus



LoadBalancerStatus represents the status of a load balancer.

_Appears in:_
- [VirtualMachineServiceStatus](#virtualmachineservicestatus)

| Field | Description |
| --- | --- |
| `ingress` _[LoadBalancerIngress](#loadbalanceringress) array_ | Ingress is a list containing ingress addresses for the load balancer.
Traffic intended for the service should be sent to any of these ingress
points. |

### NVMEControllerSpec





_Appears in:_
- [VirtualMachineHardwareSpec](#virtualmachinehardwarespec)

| Field | Description |
| --- | --- |
| `busNumber` _integer_ | BusNumber describes the desired bus number of the controller. |
| `sharingMode` _[VirtualControllerSharingMode](#virtualcontrollersharingmode)_ | SharingMode describes the sharing mode for the controller.

Defaults to None. |

### NetworkBootProtocolPolicy



NetworkBootProtocolPolicy is a network boot protocol a class supplies to a
VM that leaves the field unset.

_Appears in:_
- [VirtualMachineClassBootOptionsPolicy](#virtualmachineclassbootoptionspolicy)

| Field | Description |
| --- | --- |
| `default` _[VirtualMachineBootOptionsNetworkBootProtocol](#virtualmachinebootoptionsnetworkbootprotocol)_ | Default is the default protocol: IP4 or IP6.
If unset, the class supplies no default protocol. |

### NetworkDeviceStatus



NetworkDeviceStatus defines the network interface IP configuration including
gateway, subnet mask and IP address as seen by OVF properties.

_Appears in:_
- [NetworkStatus](#networkstatus)

| Field | Description |
| --- | --- |
| `Gateway4` _string_ | Gateway4 is the gateway for the IPv4 address family for this device. |
| `Gateway6` _string_ | Gateway6 is the gateway for the IPv6 address family for this device.
This may be a link-local address, since IPv6 routers commonly
advertise their gateway that way. |
| `MacAddress` _string_ | MacAddress is the MAC address of the network device. |
| `IPAddresses` _string array_ | IpAddresses represents one or more IPv4 addresses assigned to the
network device in CIDR notation, ex. "192.0.2.1/16". |
| `IPv6Addresses` _string array_ | IPv6Addresses represents one or more IPv6 addresses assigned to the
network device in CIDR notation, ex. "2001:db8::1/64". This is not
filtered for link-local, loopback, or unspecified addresses; use the
IsUsableIP template function to filter those out explicitly. |

### NetworkInterfaceListPolicy



NetworkInterfaceListPolicy describes the network interfaces of a class: the
interfaces a VM gets by default and how many it may have.

_Appears in:_
- [VirtualMachineClassNetwork](#virtualmachineclassnetwork)

| Field | Description |
| --- | --- |
| `count` _[CountRange](#countrange)_ | Count bounds how many interfaces a VM of this class may have, up to a
maximum of 10.
If unset, the class sets no limit beyond the maximum of 10. |
| `default` _[VirtualMachineNetworkInterfaceTemplate](#virtualmachinenetworkinterfacetemplate) array_ | Default is the ordered list of at most 10 interfaces a VM of this class gets
when the VM does not specify its own list. A list the VM specifies replaces
it and is never merged with it. Each item sets only the interface type,
virtual NUMA node and tuning options, so it has neither a name nor a
network. The number of interfaces in it must be within count.
If unset, the class supplies no default list of interfaces. |

### NetworkStatus



NetworkStatus describes the observed state of the VM's network configuration.

_Appears in:_
- [VirtualMachineTemplate](#virtualmachinetemplate)

| Field | Description |
| --- | --- |
| `Devices` _[NetworkDeviceStatus](#networkdevicestatus) array_ | Devices describe a list of current status information for each
network interface that is desired to be attached to the
VirtualMachineTemplate. |
| `Nameservers` _string array_ | Nameservers describe a list of the DNS servers accessible by one of the
VM's configured network devices. |

### OVFProperty



OVFProperty describes an OVF property associated with an image.
OVF properties may be used in conjunction with the vAppConfig bootstrap
provider to customize a VM during its creation.

_Appears in:_
- [VirtualMachineImageStatus](#virtualmachineimagestatus)

| Field | Description |
| --- | --- |
| `key` _string_ | Key describes the OVF property's key. |
| `type` _string_ | Type describes the OVF property's type. |
| `default` _string_ | Default describes the OVF property's default value. |

### PNICQueueFeature

_Underlying type:_ `string`

PNICQueueFeature names one physical NIC queue offload feature for VMXNet3
pnicFeatures: LargeReceiveOffload, ReceiveSideScaling, or a string of
digits, not starting with 0, that gives a feature bit value directly. A
direct value is meaningful only as a power of 2 from 1 to 128.

_Appears in:_
- [VirtualMachineNetworkInterfaceVMXNet3Spec](#virtualmachinenetworkinterfacevmxnet3spec)


### PersistentVolumeClaimVolumeSource



PersistentVolumeClaimVolumeSource is a composite for the Kubernetes
corev1.PersistentVolumeClaimVolumeSource and instance storage options.

_Appears in:_
- [VirtualMachineVolume](#virtualmachinevolume)
- [VirtualMachineVolumeSource](#virtualmachinevolumesource)

| Field | Description |
| --- | --- |
| `claimName` _string_ | claimName is the name of a PersistentVolumeClaim in the same namespace as the pod using this volume.
More info: https://kubernetes.io/docs/concepts/storage/persistent-volumes#persistentvolumeclaims |
| `readOnly` _boolean_ | readOnly Will force the ReadOnly setting in VolumeMounts.
Default false. |
| `instanceVolumeClaim` _[InstanceVolumeClaimVolumeSource](#instancevolumeclaimvolumesource)_ | InstanceVolumeClaim is set if the PVC is backed by instance storage. |

### PolicySpec

_Underlying type:_ `LocalObjectRef`



_Appears in:_
- [PolicyStatus](#policystatus)
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `apiVersion` _string_ | APIVersion defines the versioned schema of this representation of an
object. More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#resources |
| `kind` _string_ | Kind is a string value representing the REST resource this object
represents.
Servers may infer this from the endpoint the client submits requests to.
Cannot be updated.
In CamelCase.
More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#types-kinds |
| `name` _string_ | Name refers to a unique resource in the current namespace.
More info: http://kubernetes.io/docs/user-guide/identifiers#names |

### PolicyStatus





_Appears in:_
- [VirtualMachineStatus](#virtualmachinestatus)

| Field | Description |
| --- | --- |
| `generation` _integer_ | Generation describes the observed generation of the policy applied to
this VM. |

### QuiesceSpec



QuiesceSpec represents specifications that will be used to quiesce
the guest when taking a snapshot.

_Appears in:_
- [VirtualMachineSnapshotSpec](#virtualmachinesnapshotspec)

| Field | Description |
| --- | --- |
| `timeout` _[Duration](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#duration-v1-meta)_ | Timeout represents the maximum time in minutes for snapshot
operation to be performed on the virtual machine. The timeout
can not be less than 5 minutes or more than 240 minutes. |

### ResourcePoolSpec



ResourcePoolSpec defines a Logical Grouping of workloads that share resource
policies.

_Appears in:_
- [VirtualMachineSetResourcePolicySpec](#virtualmachinesetresourcepolicyspec)

| Field | Description |
| --- | --- |
| `name` _string_ | Name describes the name of the ResourcePool grouping. |
| `reservations` _[VirtualMachineResourceSpec](#virtualmachineresourcespec)_ | Reservations describes the guaranteed resources reserved for the
ResourcePool. |
| `limits` _[VirtualMachineResourceSpec](#virtualmachineresourcespec)_ | Limits describes the limit to resources available to the ResourcePool. |

### ResourcePoolStatus



ResourcePoolStatus describes the observed state of a vSphere child
resource pool created for the Spec.ResourcePool.Name.

_Appears in:_
- [VirtualMachineSetResourcePolicyStatus](#virtualmachinesetresourcepolicystatus)

| Field | Description |
| --- | --- |
| `clusterMoID` _string_ |  |
| `childResourcePoolMoID` _string_ |  |

### ResourceQuantityRange



ResourceQuantityRange describes a default with optional inclusive bounds.
An omitted bound is open. Bounds do not supply an implicit default.
In a class spec, a range with a bound must have a default. The class webhook
checks this instead of the schema, because a status that merges classes with
different defaults has bounds and no default.

_Appears in:_
- [VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)
- [VirtualMachineClassInventoryStatus](#virtualmachineclassinventorystatus)
- [VirtualMachineClassResourcePolicy](#virtualmachineclassresourcepolicy)
- [VirtualMachineClassSpec](#virtualmachineclassspec)

| Field | Description |
| --- | --- |
| `min` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Min is the inclusive lower bound, as a quantity string, for
example "4Gi".
If unset, the range has no lower bound. |
| `max` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Max is the inclusive upper bound, as a quantity string, for
example "64Gi".
If unset, the range has no upper bound. |
| `default` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Default is the value supplied by this class, as a quantity
string, for example "8Gi". It must be within min and max. In a class spec,
it must be set when min or max is set.
If unset, the class supplies no default value. |

### SATAControllerSpec





_Appears in:_
- [VirtualMachineHardwareSpec](#virtualmachinehardwarespec)

| Field | Description |
| --- | --- |
| `busNumber` _integer_ | BusNumber describes the desired bus number of the controller. |

### SCSIControllerSpec





_Appears in:_
- [VirtualMachineHardwareSpec](#virtualmachinehardwarespec)

| Field | Description |
| --- | --- |
| `busNumber` _integer_ | BusNumber describes the desired bus number of the controller. |
| `sharingMode` _[VirtualControllerSharingMode](#virtualcontrollersharingmode)_ | SharingMode describes the sharing mode for the controller.

Defaults to None. |
| `type` _[SCSIControllerType](#scsicontrollertype)_ | Type describes the desired type of SCSI controller.

Defaults to ParaVirtual. |

### SCSIControllerType

_Underlying type:_ `string`



_Appears in:_
- [SCSIControllerSpec](#scsicontrollerspec)


### StringPolicy



StringPolicy describes a free-form string. The allowed and denied values are
glob patterns: a string without any of the characters *, ?, [ and \ matches
exactly, a * matches any sequence of characters other than /, a ? matches
any single character other than /, [ ] matches one character from a set or
range, and \ escapes the next character, so \* matches a literal asterisk. A
pattern that ends in a lone \ is invalid. Denied is checked first.

_Appears in:_
- [ExtraConfigAllowed](#extraconfigallowed)

| Field | Description |
| --- | --- |
| `default` _string_ | Default is the value supplied by this class, at most 1024 characters. It
must be set when allowed is not empty, must not match a denied pattern, and
must match an allowed pattern when allowed is set.
If unset, the class supplies no default value. |
| `allowed` _string_ | Allowed contains glob patterns for the permitted values, at most 64 of at
most 1024 characters each. An empty list permits none. A pattern without any of the characters
*, ?, [ and \ matches exactly. A * matches any sequence of characters other
than /, a ? matches any single character other than /, [ ] matches one
character from a set or range, and \ escapes the next character, so \*
matches a literal asterisk. A pattern with invalid syntax is rejected.
If unset, any value that is not denied is permitted. |
| `denied` _string array_ | Denied contains glob patterns for the prohibited values, at most 64 of at
most 1024 characters each. It is checked before allowed. A pattern without any of the characters
*, ?, [ and \ matches exactly. A * matches any sequence of characters other
than /, a ? matches any single character other than /, [ ] matches one
character from a set or range, and \ escapes the next character, so \*
matches a literal asterisk. A pattern with invalid syntax is rejected.
If unset, no value is denied. |
| `required` _boolean_ | Required disallows an empty value after defaulting.
If unset, an empty value is permitted. |

### TCPSocketAction



TCPSocketAction describes an action based on opening a socket.

_Appears in:_
- [VirtualMachineReadinessProbeSpec](#virtualmachinereadinessprobespec)

| Field | Description |
| --- | --- |
| `port` _[IntOrString](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#intorstring-intstr-util)_ | Port specifies a number or name of the port to access on the VM.
If the format of port is a number, it must be in the range 1 to 65535.
If the format of name is a string, it must be an IANA_SVC_NAME. |
| `host` _string_ | Host is an optional host name to connect to. Host defaults to the VM IP. |

### TxContextThreadingMode

_Underlying type:_ `string`

TxContextThreadingMode specifies the transmit context threading mode for a
VMXNet3 interface.
Its value is one of the constants below, or a single digit from 1 to 9.

_Appears in:_
- [VirtualMachineNetworkInterfaceVMXNet3Spec](#virtualmachinenetworkinterfacevmxnet3spec)


### UDPRSSMode

_Underlying type:_ `boolean`

UDPRSSMode controls whether UDP Receive Side Scaling is enabled on a VMXNet3
interface.

_Appears in:_
- [VirtualMachineNetworkInterfaceVMXNet3Spec](#virtualmachinenetworkinterfacevmxnet3spec)


### UnlistedFieldPolicy

_Underlying type:_ `string`

UnlistedFieldPolicy describes what a VM of a class may do with a field the
class does not list.

_Appears in:_
- [VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)
- [VirtualMachineClassSpec](#virtualmachineclassspec)


### VGPUDevice



VGPUDevice is one vGPU device a class supplies to a VM.

_Appears in:_
- [VGPUDeviceListPolicy](#vgpudevicelistpolicy)
- [VGPUDeviceResolvedListPolicy](#vgpudeviceresolvedlistpolicy)

| Field | Description |
| --- | --- |
| `name` _string_ | Name identifies the device. It is unique among the devices of this list and
is 1 to 63 lowercase letters, digits or "-", starting and ending with a
letter or digit. |
| `profileName` _string_ | ProfileName identifies the vGPU profile. It must not be empty. |
| `type` _[VirtualMachineVGPUType](#virtualmachinevgputype)_ | Type identifies the vGPU vendor plugin. Only Nvidia is supported.
If unset, Nvidia is used. |
| `enableUVM` _boolean_ | EnableUVM enables unified virtual memory for the device.
If unset, the class supplies no value. |

### VGPUDeviceAllowed



VGPUDeviceAllowed permits the vGPU devices its key fields match.

_Appears in:_
- [VGPUDeviceListPolicy](#vgpudevicelistpolicy)

| Field | Description |
| --- | --- |
| `profileName` _string_ | ProfileName is a glob pattern of 1 to 512 characters. A name without any of the
characters *, ?, [ and \ matches exactly. A * matches any sequence of
characters other than /, a ? matches any single character other than /, [ ]
matches one character from a set or range, and \ escapes the next
character, so \* matches a literal asterisk. A pattern with invalid syntax,
such as an unclosed [ or a trailing lone \, is rejected.
If unset, the entry matches a device with any profile name. |
| `count` _[CountRange](#countrange)_ | Count bounds how many devices this entry matches.
If unset, the class sets no limit on how many devices the entry matches. |
| `enableUVM` _[BoolPolicy](#boolpolicy)_ | EnableUVM is the unified virtual memory policy of the devices this entry
matches: the default and whether a VM may change it.
If unset, the class sets no unified virtual memory policy for these
devices. |

### VGPUDeviceListPolicy



VGPUDeviceListPolicy describes the vGPU devices of a class. Entries match
devices by profileName.

_Appears in:_
- [VirtualMachineClassHardware](#virtualmachineclasshardware)

| Field | Description |
| --- | --- |
| `count` _[CountRange](#countrange)_ | Count bounds how many devices a VM may have.
If unset, the class sets no limit on the number of devices. |
| `default` _[VGPUDevice](#vgpudevice) array_ | Default is the list of devices a VM of this class gets when the VM does
not specify its own list. A list the VM specifies replaces it and is
never merged with it. The number of devices in it must be within count.
If unset, a VM gets no devices by default. |
| `allowed` _[VGPUDeviceAllowed](#vgpudeviceallowed)_ | Allowed lists the devices a VM may have, in at most 64 entries. The first
entry that matches a device applies to it. When set, a device that no entry
matches is not permitted, and when empty, no device is permitted.
If unset, any device is allowed. |
| `denied` _[VGPUDeviceMatcher](#vgpudevicematcher) array_ | Denied lists the devices a VM may not have, in at most 64 entries. It is
checked before allowed.
If unset, no device is denied. |

### VGPUDeviceMatcher



VGPUDeviceMatcher matches vGPU devices by their key field. An unset key
field matches any device.

_Appears in:_
- [VGPUDeviceAllowed](#vgpudeviceallowed)
- [VGPUDeviceListPolicy](#vgpudevicelistpolicy)

| Field | Description |
| --- | --- |
| `profileName` _string_ | ProfileName is a glob pattern of 1 to 512 characters. A name without any of the
characters *, ?, [ and \ matches exactly. A * matches any sequence of
characters other than /, a ? matches any single character other than /, [ ]
matches one character from a set or range, and \ escapes the next
character, so \* matches a literal asterisk. A pattern with invalid syntax,
such as an unclosed [ or a trailing lone \, is rejected.
If unset, the entry matches a device with any profile name. |

### VGPUDeviceResolvedAllowed



VGPUDeviceResolvedAllowed is one allowed entry of a class resolved to the
vGPU profiles of a zone.

_Appears in:_
- [VGPUDeviceResolvedListPolicy](#vgpudeviceresolvedlistpolicy)

| Field | Description |
| --- | --- |
| `profileNames` _string array_ | ProfileNames lists the profiles of the zone this entry applies to. A
profile is in the list of the first class entry that matches it only. |
| `count` _[CountRange](#countrange)_ | Count bounds how many devices with any of these profiles a VM may have
in total.
If unset, the number of devices with these profiles has no limit. |
| `enableUVM` _[BoolPolicy](#boolpolicy)_ | EnableUVM is the unified virtual memory policy of the devices with these
profiles.
If unset, no class sets a unified virtual memory policy for these devices. |

### VGPUDeviceResolvedListPolicy



VGPUDeviceResolvedListPolicy is a VGPUDeviceListPolicy resolved to the vGPU
profiles of a zone. It has no denied list, because the allowed entries
already exclude denied profiles.

_Appears in:_
- [VirtualMachineClassZoneHardware](#virtualmachineclasszonehardware)

| Field | Description |
| --- | --- |
| `count` _[CountRange](#countrange)_ | Count bounds how many devices a VM may have.
If unset, the number of devices has no limit. |
| `default` _[VGPUDevice](#vgpudevice) array_ | Default is the list a VM gets when it omits the list.
If unset, there are no default devices, or the classes of the inventory
have different ones. |
| `allowed` _[VGPUDeviceResolvedAllowed](#vgpudeviceresolvedallowed)_ | Allowed has one entry for each allowed entry of the class that matches
at least one profile of the zone, in the order of the class. A class with
no allowed list resolves to one entry with every profile of the zone
that the class does not deny. When empty, no profile is allowed. It has at
most 256 entries.
If unset, the classes of the inventory need more entries than that. |

### VMAffinitySpec



VMAffinitySpec defines the affinity requirements for scheduling rules related
to other VMs.

_Appears in:_
- [AffinitySpec](#affinityspec)

| Field | Description |
| --- | --- |
| `requiredDuringSchedulingPreferredDuringExecution` _[VMAffinityTerm](#vmaffinityterm) array_ | RequiredDuringSchedulingPreferredDuringExecution describes affinity
requirements that must be met or the VM will not be scheduled.

When there are multiple elements, the lists of nodes corresponding to
each term are intersected, i.e. all terms must be satisfied.

Note: Any update to this field will replace the entire list rather than
merging with the existing elements. |
| `preferredDuringSchedulingPreferredDuringExecution` _[VMAffinityTerm](#vmaffinityterm) array_ | PreferredDuringSchedulingPreferredDuringExecution describes affinity
requirements that should be met, but the VM can still be scheduled if
the requirement cannot be satisfied. The scheduler will prefer to
schedule VMs that satisfy the affinity expressions specified by this
field, but it may choose to violate one or more of the expressions.

When there are multiple elements, the lists of nodes corresponding to
each term are intersected, i.e. all terms must be satisfied.

Note: Any update to this field will replace the entire list rather than
merging with the existing elements. |
| `requiredDuringSchedulingRequiredDuringExecution` _[VMAffinityTerm](#vmaffinityterm) array_ | RequiredDuringSchedulingRequiredDuringExecution describes affinity
requirements that must be met or the VM will not be scheduled and
that must continue to be met.

When there are multiple elements, the lists of nodes corresponding to
each term are intersected, i.e. all terms must be satisfied.

Note: Any update to this field will replace the entire list rather than
merging with the existing elements. |

### VMAffinityTerm



VMAffinityTerm defines the VM affinity/anti-affinity term.

_Appears in:_
- [VMAffinitySpec](#vmaffinityspec)
- [VMAntiAffinitySpec](#vmantiaffinityspec)

| Field | Description |
| --- | --- |
| `labelSelector` _[LabelSelector](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#labelselector-v1-meta)_ | LabelSelector is a label query over a set of VMs.
When omitted, this term matches with no VMs. |
| `topologyKey` _string_ | TopologyKey describes where this VM should be co-located (affinity) or not
co-located (anti-affinity).
Commonly used values include:
`kubernetes.io/hostname` -- The rule is executed in the context of a node/host.
`topology.kubernetes.io/zone` -- This rule is executed in the context of a zone.

Please note, The following rules apply when specifying the topology key in the context of a zone/host.

- When topology key is in the context of a zone, the only supported verbs are
  PreferredDuringSchedulingPreferredDuringExecution and RequiredDuringSchedulingPreferredDuringExecution.
- When topology key is in the context of a host, the only supported verbs are
  PreferredDuringSchedulingPreferredDuringExecution and RequiredDuringSchedulingPreferredDuringExecution
  for VM-VM node-level anti-affinity scheduling. |

### VMAntiAffinitySpec



VMAntiAffinitySpec defines the anti-affinity requirements for scheduling
rules related to other VMs.

_Appears in:_
- [AffinitySpec](#affinityspec)

| Field | Description |
| --- | --- |
| `requiredDuringSchedulingPreferredDuringExecution` _[VMAffinityTerm](#vmaffinityterm) array_ | RequiredDuringSchedulingPreferredDuringExecution describes anti-affinity
requirements that must be met or the VM will not be scheduled.

When there are multiple elements, the lists of nodes corresponding to
each term are intersected, i.e. all terms must be satisfied.

Note: Any update to this field will replace the entire list rather than
merging with the existing elements. |
| `preferredDuringSchedulingPreferredDuringExecution` _[VMAffinityTerm](#vmaffinityterm) array_ | PreferredDuringSchedulingPreferredDuringExecution describes anti-affinity
requirements that should be met, but the VM can still be scheduled if
the requirement cannot be satisfied. The scheduler will prefer to
schedule VMs that satisfy the anti-affinity expressions specified by
this field, but it may choose to violate one or more of the expressions.
Additionally, it also describes the anti-affinity requirements that
should be met during run-time, but the VM can still be run if the
requirements cannot be satisfied.

When there are multiple elements, the lists of nodes corresponding to
each term are intersected, i.e. all terms must be satisfied.

Note: Any update to this field will replace the entire list rather than
merging with the existing elements. |
| `requiredDuringSchedulingRequiredDuringExecution` _[VMAffinityTerm](#vmaffinityterm) array_ | RequiredDuringSchedulingRequiredDuringExecution describes anti-affinity
requirements that must be met or the VM will not be scheduled and
that must continue to be met.

When there are multiple elements, the lists of nodes corresponding to
each term are intersected, i.e. all terms must be satisfied.

Note: Any update to this field will replace the entire list rather than
merging with the existing elements. |

### VSphereClusterModuleStatus



VSphereClusterModuleStatus describes the observed state of a vSphere
cluster module.

_Appears in:_
- [VirtualMachineSetResourcePolicyStatus](#virtualmachinesetresourcepolicystatus)

| Field | Description |
| --- | --- |
| `groupName` _string_ |  |
| `moduleUUID` _string_ |  |
| `clusterMoID` _string_ |  |

### VirtualControllerSharingMode

_Underlying type:_ `string`



_Appears in:_
- [NVMEControllerSpec](#nvmecontrollerspec)
- [SCSIControllerSpec](#scsicontrollerspec)


### VirtualControllerStatus





_Appears in:_
- [VirtualMachineHardwareStatus](#virtualmachinehardwarestatus)

| Field | Description |
| --- | --- |
| `busNumber` _integer_ | BusNumber describes the observed bus number of the controller. |
| `type` _[VirtualControllerType](#virtualcontrollertype)_ | Type describes the observed type of the controller. |
| `deviceKey` _integer_ | DeviceKey describes the observed device key of the controller. |
| `devices` _[VirtualDeviceStatus](#virtualdevicestatus) array_ | Devices describes the observed devices connected to the controller. |

### VirtualControllerType

_Underlying type:_ `string`



_Appears in:_
- [VirtualControllerStatus](#virtualcontrollerstatus)
- [VirtualMachineCdromSpec](#virtualmachinecdromspec)
- [VirtualMachineImageDiskInfo](#virtualmachineimagediskinfo)
- [VirtualMachineVolume](#virtualmachinevolume)
- [VirtualMachineVolumeStatus](#virtualmachinevolumestatus)


### VirtualDeviceStatus





_Appears in:_
- [VirtualControllerStatus](#virtualcontrollerstatus)

| Field | Description |
| --- | --- |
| `type` _[VirtualDeviceType](#virtualdevicetype)_ | Type describes the type of the virtual device. |
| `unitNumber` _integer_ | UnitNumber describes the observed unit number of the device. |

### VirtualDeviceType

_Underlying type:_ `string`



_Appears in:_
- [VirtualDeviceStatus](#virtualdevicestatus)


### VirtualMachineAdvancedSpec



VirtualMachineAdvancedSpec describes a set of optional, advanced VM
configuration options.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `bootDiskCapacity` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | BootDiskCapacity is the capacity of the VM's boot disk -- the first disk
from the VirtualMachineImage from which the VM was deployed.

Please note it is not advised to change this value while the VM is
running. Also, resizing the VM's boot disk may require actions inside of
the guest to take advantage of the additional capacity. Finally, changing
the size of the VM's boot disk, even increasing it, could adversely
affect the VM.

Please note this field is ignored if the VM is deployed from an ISO with
CD-ROM devices attached.

Please note this field applies when the VM is deployed. After the boot
disk has a PersistentVolumeClaim, changes to this field are ignored.
Resize the PersistentVolumeClaim instead. |
| `defaultVolumeProvisioningMode` _[VolumeProvisioningMode](#volumeprovisioningmode)_ | DefaultVolumeProvisioningMode specifies the default provisioning mode for
persistent volumes managed by this VM. |
| `changeBlockTracking` _boolean_ | ChangeBlockTracking is a flag that enables incremental backup support
for this VM, a feature utilized by external backup systems such as
VMware Data Recovery. |
| `preferHtEnabled` _boolean_ | PreferHTEnabled hints to the ESXi scheduler to prefer placing vCPUs on
hyperthreads of the same physical core, improving memory locality for
latency-sensitive workloads.

When omitted, vSphere decides the effective value. |
| `hugePages1GEnabled` _boolean_ | HugePages1GEnabled enables 1 GB huge page backing for VM memory, reducing
TLB pressure for memory-intensive workloads such as Telco VNFs.
Cannot be changed while the VM is powered on.

When omitted, vSphere decides the effective value. |
| `timeTrackerLowLatencyEnabled` _boolean_ | TimeTrackerLowLatencyEnabled enables the low-latency time tracking mode,
using a higher-resolution timer to reduce scheduling jitter for
latency-sensitive workloads. Typically set alongside LatencySensitivity=High.

When omitted, vSphere decides the effective value. |
| `cpuAffinityExclusiveNoStatsEnabled` _boolean_ | CPUAffinityExclusiveNoStatsEnabled disables per-VM CPU accounting
statistics, reducing scheduler overhead for latency-sensitive workloads.
Typically set alongside LatencySensitivity=High.

When omitted, vSphere decides the effective value. |
| `vmxSwapEnabled` _boolean_ | VMXSwapEnabled controls whether the VMX process memory may be swapped to
disk by the host. Set to false to disable VMX swapping, reducing latency
jitter for memory-sensitive workloads.

When omitted, vSphere decides the effective value. |
| `pnumaNodeAffinity` _integer array_ | PNUMANodeAffinity pins this VM to the specified physical host NUMA nodes.
vSphere scheduler places vCPUs and memory only on the listed physical
NUMA node IDs. An empty slice removes any existing affinity constraint.

This is distinct from per-NIC virtual NUMA node assignment
(interfaces[].vnumaNodeID), which assigns a NIC to a vNUMA node. |
| `extraConfig` _KeyValuePair array_ | ExtraConfig is a fallback for VM-level VMX properties not yet promoted to
first-class fields above. Keys with reserved prefixes (vmservice., vmtools.,
etc.) are denied by the admission webhook. Device-specific properties
(ethernetX.*) must use spec.network.interfaces[].vmxnet3 for first-class
VMXNet3 fields, or spec.network.interfaces[].advancedProperties for other keys. |

### VirtualMachineAffinityCompliance

_Underlying type:_ `string`

VirtualMachineAffinityCompliance is the VM's compliance with a policy.

_Appears in:_
- [VirtualMachineAffinityPolicyStatus](#virtualmachineaffinitypolicystatus)


### VirtualMachineAffinityLabel



VirtualMachineAffinityLabel is a resolved target label pair of a policy.

_Appears in:_
- [VirtualMachineAffinityPolicyStatus](#virtualmachineaffinitypolicystatus)

| Field | Description |
| --- | --- |
| `key` _string_ | Key is the label key. |
| `value` _string_ | Value is the label value. |

### VirtualMachineAffinityPolicyOrigin

_Underlying type:_ `string`

VirtualMachineAffinityPolicyOrigin describes why a policy applies to the VM.

_Appears in:_
- [VirtualMachineAffinityPolicyStatus](#virtualmachineaffinitypolicystatus)


### VirtualMachineAffinityPolicyStatus



VirtualMachineAffinityPolicyStatus describes one VM Operator affinity
policy that applies to the VM.

_Appears in:_
- [VirtualMachineAffinityStatus](#virtualmachineaffinitystatus)

| Field | Description |
| --- | --- |
| `type` _[VirtualMachineAffinityPolicyType](#virtualmachineaffinitypolicytype)_ | Type is the kind of the policy. |
| `strictness` _[VirtualMachineAffinityPolicyStrictness](#virtualmachineaffinitypolicystrictness)_ | Strictness describes how strictly the policy is enforced. |
| `topologyKey` _string_ | TopologyKey is the topology at which the policy applies, either
kubernetes.io/hostname or topology.kubernetes.io/zone. |
| `targets` _[VirtualMachineAffinityLabel](#virtualmachineaffinitylabel) array_ | Targets are the label pairs the policy targets, sorted by key, then
value, with no duplicates. |
| `policyID` _string_ | PolicyID is the vCenter compute policy ID. It is empty while the
compliance is Pending. |
| `compliance` _[VirtualMachineAffinityCompliance](#virtualmachineaffinitycompliance)_ | Compliance is the most recent compliance state that vCenter recorded
for the VM, or Pending if the policy ID is not yet known. |
| `origin` _[VirtualMachineAffinityPolicyOrigin](#virtualmachineaffinitypolicyorigin)_ | Origin describes why the policy applies to the VM: Self when the VM's
own spec.affinity requests it, or Peer when another VM's spec.affinity
requests it and this VM carries the target labels. |

### VirtualMachineAffinityPolicyStrictness

_Underlying type:_ `string`

VirtualMachineAffinityPolicyStrictness describes how strictly a policy is
enforced. The values match the names of the spec.affinity term lists.

_Appears in:_
- [VirtualMachineAffinityPolicyStatus](#virtualmachineaffinitypolicystatus)


### VirtualMachineAffinityPolicyType

_Underlying type:_ `string`

VirtualMachineAffinityPolicyType is the kind of a VM Operator affinity
placement policy.

_Appears in:_
- [VirtualMachineAffinityPolicyStatus](#virtualmachineaffinitypolicystatus)


### VirtualMachineAffinityStatus



VirtualMachineAffinityStatus reports the VM Operator affinity policies
that apply to the VM.

_Appears in:_
- [VirtualMachineStatus](#virtualmachinestatus)

| Field | Description |
| --- | --- |
| `policies` _[VirtualMachineAffinityPolicyStatus](#virtualmachineaffinitypolicystatus) array_ | Policies describes each VM Operator affinity policy that applies to the
VM and the VM's compliance with it. |

### VirtualMachineBootOptions



VirtualMachineBootOptions defines the boot-time behavior of a virtual machine.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `firmware` _[VirtualMachineBootOptionsFirmwareType](#virtualmachinebootoptionsfirmwaretype)_ | Firmware represents the firmware for the virtual machine to use. Any update
to this value after the virtual machine has already been created will be
ignored. Setting will happen in the following manner:

1. If this value is specified, it will be used to set the VM firmware. If this
   value is unset, then
2. the virtual machine image will be checked. If that value is set, then it will
   be used to set the VM firmware. If that value is unset, then
3. the virtual machine class will be checked. If that value is set, then it will
   be used to set the VM firmware. If that value is unset, then
4. the VM firmware will be set, by default, to BIOS.

The available values of this field are:

- bios
- efi |
| `bootDelay` _[Duration](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#duration-v1-meta)_ | BootDelay is the delay before starting the boot sequence. The boot delay
specifies a time interval between virtual machine power on or restart and
the beginning of the boot sequence. |
| `bootOrder` _[VirtualMachineBootOptionsBootableDevice](#virtualmachinebootoptionsbootabledevice) array_ | BootOrder represents the boot order of the virtual machine. After list is exhausted,
default BIOS boot device algorithm is used for booting. Note that order of the entries
in the list is important: device listed first is used for boot first, if that one
fails second entry is used, and so on. Platform may have some internal limit on the
number of devices it supports. If bootable device is not reached before platform's limit
is hit, boot will fail. At least single entry is supported by all products supporting
boot order settings. |
| `bootRetry` _[VirtualMachineBootOptionsBootRetry](#virtualmachinebootoptionsbootretry)_ | BootRetry specifies whether a virtual machine that fails to boot
will try again. The available values are:

- Enabled -- A virtual machine that fails to boot will try again
             after BootRetryDelay time period has expired.
- Disabled -- The virtual machine waits indefinitely for you to
              initiate boot retry. |
| `bootRetryDelay` _[Duration](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#duration-v1-meta)_ | BootRetryDelay specifies a time interval between virtual machine boot failure
and the subsequent attempt to boot again. The virtual machine uses this value
only if BootRetry is Enabled. |
| `efiSecureBoot` _[VirtualMachineBootOptionsEFISecureBoot](#virtualmachinebootoptionsefisecureboot)_ | EFISecureBoot specifies whether the virtual machine's firmware will
perform signature checks of any EFI images loaded during startup. If set to
true, signature checks will be performed and the virtual machine's firmware
will refuse to start any images which do not pass those signature checks.

Please note, this field will not be honored unless the value of
spec.bootOptions.firmware is "EFI". The available values are:

- Enabled -- Signature checks will be performed and the virtual machine's firmware
             will refuse to start any images which do not pass those signature checks.
- Disabled -- No signature checks will be performed. |
| `networkBootProtocol` _[VirtualMachineBootOptionsNetworkBootProtocol](#virtualmachinebootoptionsnetworkbootprotocol)_ | NetworkBootProtocol is the protocol to attempt during PXE network boot or NetBoot.
The available protocols are:

- IP4 -- PXE (or Apple NetBoot) over IPv4. The default.
- IP6 -- PXE over IPv6. Only meaningful for EFI virtual machines. |

### VirtualMachineBootOptionsBootRetry

_Underlying type:_ `string`

VirtualMachineBootOptionsBootRetry represents whether a virtual machine that fails to boot
will automatically try again.

Its values turn boot retry on or off.

_Appears in:_
- [BootRetryPolicy](#bootretrypolicy)
- [VirtualMachineBootOptions](#virtualmachinebootoptions)


### VirtualMachineBootOptionsBootableDevice



VirtualMachineBootOptionsBootableDevice represents a bootable device
that a VM may be booted from.

_Appears in:_
- [VirtualMachineBootOptions](#virtualmachinebootoptions)

| Field | Description |
| --- | --- |
| `type` _[VirtualMachineBootOptionsBootableDeviceType](#virtualmachinebootoptionsbootabledevicetype)_ | Type represents the type of bootable device.

The available device types are:

- Disk
- Network
- CDRom |
| `name` _string_ | Name represents the name of the bootable device. It is
required for Disk and Network device types, while ignored
for CDRom device types. |

### VirtualMachineBootOptionsBootableDeviceType

_Underlying type:_ `string`

VirtualMachineBootOptionsBootableDeviceType represents the type of bootable device.

_Appears in:_
- [VirtualMachineBootOptionsBootableDevice](#virtualmachinebootoptionsbootabledevice)


### VirtualMachineBootOptionsEFISecureBoot

_Underlying type:_ `string`

VirtualMachineBootOptionsEFISecureBoot represents whether the virtual machine will
perform EFI Secure Boot.

Its values turn secure boot on or off.

_Appears in:_
- [EFISecureBootPolicy](#efisecurebootpolicy)
- [VirtualMachineBootOptions](#virtualmachinebootoptions)


### VirtualMachineBootOptionsFirmwareType

_Underlying type:_ `string`

VirtualMachineBootOptionsFirmwareType represents the firmware to use.

Its values are firmware types.

_Appears in:_
- [FirmwarePolicy](#firmwarepolicy)
- [VirtualMachineBootOptions](#virtualmachinebootoptions)
- [VirtualMachineHardwareStatus](#virtualmachinehardwarestatus)



### VirtualMachineBootOptionsNetworkBootProtocol

_Underlying type:_ `string`

VirtualMachineBootOptionsNetworkBootProtocol represents the protocol to
use during PXE network boot or NetBoot.

Its values are IP versions.

_Appears in:_
- [NetworkBootProtocolPolicy](#networkbootprotocolpolicy)
- [VirtualMachineBootOptions](#virtualmachinebootoptions)


### VirtualMachineBootstrapCloudInitSpec



VirtualMachineBootstrapCloudInitSpec describes the CloudInit configuration
used to bootstrap the VM.

_Appears in:_
- [VirtualMachineBootstrapSpec](#virtualmachinebootstrapspec)

| Field | Description |
| --- | --- |
| `instanceID` _string_ | InstanceID is the cloud-init metadata instance ID.
If omitted, this field defaults to the VM's BiosUUID. |
| `cloudConfig` _[CloudConfig](#cloudconfig)_ | CloudConfig describes a subset of a Cloud-Init CloudConfig, used to
bootstrap the VM.

Please note this field and RawCloudConfig are mutually exclusive. |
| `rawCloudConfig` _[SecretKeySelector](#secretkeyselector)_ | RawCloudConfig describes a key in a Secret resource that contains the
CloudConfig data used to bootstrap the VM.

The CloudConfig data specified by the key may be plain-text,
base64-encoded, or gzipped and base64-encoded.

Please note this field and CloudConfig are mutually exclusive. |
| `sshAuthorizedKeys` _string array_ | SSHAuthorizedKeys is a list of public keys that CloudInit will apply to
the guest's default user. |
| `useGlobalNameserversAsDefault` _boolean_ | UseGlobalNameserversAsDefault will use the global nameservers specified in
the NetworkSpec as the per-interface nameservers when the per-interface
nameservers is not provided.

Defaults to true if omitted. |
| `useGlobalSearchDomainsAsDefault` _boolean_ | UseGlobalSearchDomainsAsDefault will use the global search domains specified
in the NetworkSpec as the per-interface search domains when the per-interface
search domains is not provided.

Defaults to true if omitted. |
| `waitOnNetwork4` _boolean_ | WaitOnNetwork4 indicates whether the cloud-init datasource should wait
for an IPv4 address to be available before writing the instance-data.

When set to true, the cloud-init datasource will sleep for a second,
check network status, and repeat until an IPv4 address is available. |
| `waitOnNetwork6` _boolean_ | WaitOnNetwork6 indicates whether the cloud-init datasource should wait
for an IPv6 address to be available before writing the instance-data.

When set to true, the cloud-init datasource will sleep for a second,
check network status, and repeat until an IPv6 address is available. |

### VirtualMachineBootstrapLinuxPrepSpec



VirtualMachineBootstrapLinuxPrepSpec describes the LinuxPrep configuration
used to bootstrap the VM.

_Appears in:_
- [VirtualMachineBootstrapSpec](#virtualmachinebootstrapspec)

| Field | Description |
| --- | --- |
| `hardwareClockIsUTC` _boolean_ | HardwareClockIsUTC specifies whether the hardware clock is in UTC or
local time. |
| `timeZone` _string_ | TimeZone is a case-sensitive timezone, such as Europe/Sofia.

Valid values are based on the tz (timezone) database used by Linux and
other Unix systems. The values are strings in the form of
"Area/Location," in which Area is a continent or ocean name, and
Location is the city, island, or other regional designation.

Please see https://kb.vmware.com/s/article/2145518 for a list of valid
time zones for Linux systems. |
| `expirePasswordAfterNextLogin` _boolean_ | ExpirePasswordAfterNextLogin indicates whether or not the root account is required to
change their password after the next login. |
| `password` _[PasswordSecretKeySelector](#passwordsecretkeyselector)_ | Password is the new root password for the machine.

When not explicitly specified, the Key field for the selector defaults to
`password`. |
| `scriptText` _[ValueOrSecretKeySelector](#valueorsecretkeyselector)_ | ScriptText is the script to run before and after customization.

Please see https://knowledge.broadcom.com/external/article?legacyId=1026614
for script examples. |
| `customizeAtNextPowerOn` _boolean_ | CustomizeAtNextPowerOn describes when customization is performed on the VM.

When set to false, the VM will not be customized at the next power on. When
set to true, the VM will be customized at the next power on, and after the
customization this field will be set to false. This allows for when
customization is done explicitly requested, i.e. so that changes made in the
VM are not overridden by a later customization.

When not set, the VM will only be customized at every power on when the hash
of the previous customization specification is different from the current
specification. |

### VirtualMachineBootstrapSpec



VirtualMachineBootstrapSpec defines the desired state of a VM's bootstrap
configuration.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `cloudInit` _[VirtualMachineBootstrapCloudInitSpec](#virtualmachinebootstrapcloudinitspec)_ | CloudInit may be used to bootstrap Linux guests with Cloud-Init or
Windows guests that support Cloudbase-Init.

The guest's networking stack is configured by Cloud-Init on Linux guests
and Cloudbase-Init on Windows guests.

Please note this bootstrap provider may not be used in conjunction with
the other bootstrap providers. |
| `linuxPrep` _[VirtualMachineBootstrapLinuxPrepSpec](#virtualmachinebootstraplinuxprepspec)_ | LinuxPrep may be used to bootstrap Linux guests.

The guest's networking stack is configured by Guest OS Customization
(GOSC).

Please note this bootstrap provider may be used in conjunction with the
VAppConfig bootstrap provider when wanting to configure the guest's
network with GOSC but also send vApp/OVF properties into the guest.

This bootstrap provider may not be used in conjunction with the CloudInit
or Sysprep bootstrap providers. |
| `sysprep` _[VirtualMachineBootstrapSysprepSpec](#virtualmachinebootstrapsysprepspec)_ | Sysprep may be used to bootstrap Windows guests.

The guest's networking stack is configured by Guest OS Customization
(GOSC).

Please note this bootstrap provider may be used in conjunction with the
VAppConfig bootstrap provider when wanting to configure the guest's
network with GOSC but also send vApp/OVF properties into the guest.

This bootstrap provider may not be used in conjunction with the CloudInit
or LinuxPrep bootstrap providers. |
| `vAppConfig` _[VirtualMachineBootstrapVAppConfigSpec](#virtualmachinebootstrapvappconfigspec)_ | VAppConfig may be used to bootstrap guests that rely on vApp properties
(how VMware surfaces OVF properties on guests) to transport data into the
guest.

The guest's networking stack may be configured using either vApp
properties or GOSC.

Many OVFs define one or more properties that are used by the guest to
bootstrap its networking stack. If the VirtualMachineImage defines one or
more properties like this, then they can be configured to use the network
data provided for this VM at runtime by setting these properties to Go
template strings.

It is also possible to use GOSC to bootstrap this VM's network stack by
configuring either the LinuxPrep or Sysprep bootstrap providers.

Please note the VAppConfig bootstrap provider in conjunction with the
LinuxPrep bootstrap provider is the equivalent of setting the v1alpha1
VM metadata transport to "OvfEnv".

This bootstrap provider may not be used in conjunction with the CloudInit
bootstrap provider. |
| `disabled` _boolean_ | Disabled is a flag that indicates whether or not to disable bootstrap
for this VM.

When set to true, the bootstrap customization is not applied to the VM,
even if a bootstrap provider such as CloudInit, LinuxPrep, Sysprep, or
VAppConfig is specified. |

### VirtualMachineBootstrapSysprepSpec



VirtualMachineBootstrapSysprepSpec describes the Sysprep configuration used
to bootstrap the VM.

_Appears in:_
- [VirtualMachineBootstrapSpec](#virtualmachinebootstrapspec)

| Field | Description |
| --- | --- |
| `sysprep` _[Sysprep](#sysprep)_ | Sysprep is an object representation of a Windows sysprep.xml answer file.

This field encloses all the individual keys listed in a sysprep.xml file.

For more detailed information please see
https://technet.microsoft.com/en-us/library/cc771830(v=ws.10).aspx.

Please note this field and RawSysprep are mutually exclusive. |
| `rawSysprep` _[SecretKeySelector](#secretkeyselector)_ | RawSysprep describes a key in a Secret resource that contains an XML
string of the Sysprep text used to bootstrap the VM.

The data specified by the Secret key may be plain-text, base64-encoded,
or gzipped and base64-encoded.

Please note this field and Sysprep are mutually exclusive. |
| `customizeAtNextPowerOn` _boolean_ | CustomizeAtNextPowerOn describes when customization is performed on the VM.

When set to false, the VM will not be customized at the next power on. When
set to true, the VM will be customized at the next power on, and after the
customization this field will be set to false. This allows for when
customization is done explicitly requested, i.e. so that changes made in the
VM are not overridden by a later customization.

When not set, the VM will only be customized at every power on when the hash
of the previous customization specification is different from the current
specification. |

### VirtualMachineBootstrapVAppConfigSpec



VirtualMachineBootstrapVAppConfigSpec describes the vApp configuration
used to bootstrap the VM.

_Appears in:_
- [VirtualMachineBootstrapSpec](#virtualmachinebootstrapspec)

| Field | Description |
| --- | --- |
| `properties` _KeyValueOrSecretKeySelectorPair array_ | Properties is a list of vApp/OVF property key/value pairs.

Please note this field and RawProperties are mutually exclusive. |
| `rawProperties` _string_ | RawProperties is the name of a Secret resource in the same Namespace as
this VM where each key/value pair from the Secret is used as a vApp
key/value pair.

Please note this field and Properties are mutually exclusive. |

### VirtualMachineCPUAdvancedSpec



VirtualMachineCPUAdvancedSpec describes advanced CPU scheduling and topology
configuration for a VirtualMachine.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `latencySensitivity` _[VirtualMachineLatencySensitivityLevel](#virtualmachinelatencysensitivitylevel)_ | LatencySensitivity sets the vSphere CPU scheduler latency sensitivity
level. Maps to ConfigSpec.LatencySensitivity.Level and
ConfigSpec.SimultaneousThreads (for HighWithHyperthreading).
Requires full CPU and memory reservation when set to High or
HighWithHyperthreading: spec.resources.requests.cpuFrequency must be set to the
full capacity of the vCPUs in MHz, and spec.resources.requests.memory
must equal spec.memory unless spec.memoryAdvanced.reservationLockedToMax
is true.
When unset, the setting is cleared, reverting to the vSphere default.
Can be reconfigured while the VM is powered on. |
| `topology` _[VirtualMachineCPUTopologySpec](#virtualmachinecputopologyspec)_ | Topology describes CPU topology configuration (cores per socket
and the number of virtual NUMA nodes). All sub-fields are
optional and used together to define the guest CPU layout. |
| `hotAddEnabled` _boolean_ | HotAddEnabled allows vCPUs to be added to the VM while it is powered
on (CPU hot-add). Maps to ConfigSpec.CpuHotAddEnabled.
Requires hardware version vmx-11 or later.
Requires power-off to apply. |
| `iommuEnabled` _boolean_ | IOMMUEnabled enables Intel Virtualization Technology for Directed I/O
(VT-d / IOMMU) for this VM. Required for SR-IOV and PCI passthrough
workloads. Maps to ConfigSpec.Flags.VvtdEnabled.
Minimum hardware version depends on CPU vendor:
vmx-14 or later on Intel CPUs; vmx-18 or later on AMD CPUs.
Requires power-off to apply. |
| `nestedHardwareVirtualizationEnabled` _boolean_ | NestedHardwareVirtualizationEnabled exposes hardware-assisted
virtualization to the guest OS, enabling the guest to run its own
hypervisor or use hardware VMX instructions. Required for nested
virtualization workloads.
Maps to ConfigSpec.NestedHVEnabled.
Requires hardware version vmx-9 or later.
Requires power-off to apply. |
| `performanceCountersEnabled` _boolean_ | PerformanceCountersEnabled enables virtualized CPU performance
counters (vPMC), allowing profiling tools inside the guest OS to
access hardware performance counter data.
Maps to ConfigSpec.VPMCEnabled.
Requires hardware version vmx-9 or later.
Requires power-off to apply. |

### VirtualMachineCPUAllocationStatus



VirtualMachineCPUAllocationStatus describes the observed CPU configuration of the VM.
Despite "Allocation" in the type name (a historical reference to the resource reservation
and limit fields), this struct covers the full observed CPU configuration as surfaced
in the VM's status under status.hardware.cpu.

_Appears in:_
- [VirtualMachineHardwareStatus](#virtualmachinehardwarestatus)

| Field | Description |
| --- | --- |
| `total` _integer_ | Total describes the observed number of processors. |
| `reservation` _integer_ | Reservation describes the observed CPU reservation in MHz. |
| `limit` _integer_ | Limit describes the observed CPU limit in MHz. A nil value indicates
no limit is set (unlimited). Maps to CpuAllocation.Limit. |
| `coresPerSocket` _integer_ | CoresPerSocket describes the observed number of cores per virtual socket.
Maps to VirtualHardware.numCoresPerSocket. |
| `simultaneousThreads` _integer_ | SimultaneousThreads describes the observed number of SMT (simultaneous
multithreading) threads per core. A value of 2 indicates hyperthreading
is enabled. Maps to VirtualHardware.simultaneousThreads. |
| `latencySensitivity` _string_ | LatencySensitivity describes the observed CPU scheduler latency
sensitivity level as reported by vSphere (e.g. "low", "normal", "high").
An empty string indicates the field is not available or not set.
Maps to VirtualMachineConfigInfo.latencySensitivity.level. |
| `hotAddEnabled` _boolean_ | HotAddEnabled describes whether CPU hot-add is observed as enabled.
Maps to VirtualMachineConfigInfo.cpuHotAddEnabled. |
| `iommuEnabled` _boolean_ | IOMMUEnabled describes whether Intel VT-d (IOMMU) is observed as enabled.
Maps to VirtualMachineFlagInfo.vvtdEnabled. |
| `nestedHardwareVirtualizationEnabled` _boolean_ | NestedHardwareVirtualizationEnabled describes whether nested hardware
virtualization is observed as enabled.
Maps to VirtualMachineConfigInfo.nestedHVEnabled. |
| `performanceCountersEnabled` _boolean_ | PerformanceCountersEnabled describes whether virtual CPU performance
counters are observed as enabled.
Maps to VirtualMachineConfigInfo.vPMCEnabled. |
| `vnuma` _[VirtualMachineVNUMATopologyStatus](#virtualmachinevnumatopologystatus)_ | VNUMA describes the observed vNUMA topology of the VM.
Maps to VirtualMachineConfigInfo.numaInfo. |

### VirtualMachineCPUTopologySpec



VirtualMachineCPUTopologySpec describes the guest CPU topology.

_Appears in:_
- [VirtualMachineCPUAdvancedSpec](#virtualmachinecpuadvancedspec)

| Field | Description |
| --- | --- |
| `coresPerSocket` _integer_ | CoresPerSocket controls the number of cores per virtual socket.
When unset or 0, any explicit cores-per-socket configuration is cleared,
reverting to the vSphere default (auto sizing). 0 is a sentinel for
"auto" and is equivalent to leaving the field unset.
Maps to ConfigSpec.NumCoresPerSocket.
Requires power-off to apply. |
| `vnumaNodeCount` _integer_ | VNUMANodeCount sets the number of virtual NUMA nodes. vSphere derives
coresPerNumaNode as total vCPU count / VNUMANodeCount; the vCPU count
should be evenly divisible by VNUMANodeCount for a balanced topology.
The derived coresPerNumaNode must be a multiple or divisor of
CoresPerSocket; the VM will fail to power on if this constraint is
violated.
When unset or 0, any manual vNUMA configuration is cleared, enabling
automatic vNUMA sizing. 0 is a sentinel for "auto" and is equivalent to
leaving the field unset.
When set to a value > 0, must be set together with CoresPerSocket.
Maps to ConfigSpec.VirtualNuma.CoresPerNumaNode.
Requires hardware version vmx-20 or later.
Requires power-off to apply. |

### VirtualMachineCdromSpec



VirtualMachineCdromSpec describes the desired state of a CD-ROM device.

_Appears in:_
- [VirtualMachineHardwareSpec](#virtualmachinehardwarespec)

| Field | Description |
| --- | --- |
| `name` _string_ | Name consists of at least two lowercase letters or digits of this CD-ROM.
It must be unique among all CD-ROM devices attached to the VM.

This field is immutable when the VM is powered on. |
| `image` _[VirtualMachineImageRef](#virtualmachineimageref)_ | Image describes the reference to an ISO type VirtualMachineImage or
ClusterVirtualMachineImage resource used as the backing for the CD-ROM.
If the image kind is omitted, it defaults to VirtualMachineImage.

This field is immutable when the VM is powered on.

Please note, unlike the spec.imageName field, the value of this
spec.cdrom.image.name MUST be a Kubernetes object name. |
| `controllerBusNumber` _integer_ | ControllerBusNumber describes the bus number of the controller to which
this CD-ROM should be attached.

The bus number specifies a controller based on the value of the
controllerType field:

  - IDE  -- spec.hardware.ideControllers
  - SATA -- spec.hardware.sataControllers

If this and controllerType are both omitted, the CD-ROM will be attached
to the  first available IDE controller. If there is no IDE controller
with an available slot, a new SATA controller will be added as long as
there are currently three or fewer SATA controllers.

If the specified controller has no available slots, the request will be
denied. |
| `controllerType` _[VirtualControllerType](#virtualcontrollertype)_ | ControllerType describes the type of the controller to which this CD-ROM
should be attached.

Please keep in mind the number of devices supported by the different
types of controllers:

  - IDE                -- 4 total (2 per controller)
  - SATA               -- 120 total (30 per controller)

Defaults to IDE when controllerBusNumber is also omitted; otherwise the
default value is determined by the logic outlined in the description of
the controllerBusNumber field. |
| `unitNumber` _integer_ | UnitNumber describes the desired unit number for attaching the CD-ROM to
a storage controller.

When omitted, the next available unit number of the selected controller
is used.

This value must be unique for the controller referenced by the
controllerBusNumber and controllerType properties. If the value is
already used by another device, this CD-ROM will not be attached. |
| `connected` _boolean_ | Connected describes the desired connection state of the CD-ROM device.

When true, the CD-ROM device is added and connected to the VM.
If the device already exists, it is updated to a connected state.

When explicitly set to false, the CD-ROM device is added but remains
disconnected from the VM. If the CD-ROM device already exists, it is
updated to a disconnected state.

Note: Before disconnecting a CD-ROM, the device may need to be unmounted
in the guest OS. Refer to the following KB article for more details:
https://knowledge.broadcom.com/external/article?legacyId=2144053

Defaults to true if omitted. |
| `allowGuestControl` _boolean_ | AllowGuestControl describes whether or not a web console connection
may be used to connect/disconnect the CD-ROM device.

Defaults to true if omitted. |

### VirtualMachineClassAdvancedPolicy



VirtualMachineClassAdvancedPolicy describes advanced VM configuration
policies, one for each advanced VM setting.

_Appears in:_
- [VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)
- [VirtualMachineClassSpec](#virtualmachineclassspec)

| Field | Description |
| --- | --- |
| `preferHtEnabled` _[BoolPolicy](#boolpolicy)_ | PreferHTEnabled prefers hyperthreads of the same physical core.
If unset, the class lists no policy for this setting, so it supplies no default and
unlistedFieldPolicy decides whether a VM may set it. |
| `hugePages1GEnabled` _[BoolPolicy](#boolpolicy)_ | HugePages1GEnabled enables 1 GB huge-page memory backing.
If unset, the class lists no policy for this setting, so it supplies no default and
unlistedFieldPolicy decides whether a VM may set it. |
| `timeTrackerLowLatencyEnabled` _[BoolPolicy](#boolpolicy)_ | TimeTrackerLowLatencyEnabled enables low-latency time tracking.
If unset, the class lists no policy for this setting, so it supplies no default and
unlistedFieldPolicy decides whether a VM may set it. |
| `cpuAffinityExclusiveNoStatsEnabled` _[BoolPolicy](#boolpolicy)_ | CPUAffinityExclusiveNoStatsEnabled disables per-VM CPU accounting.
If unset, the class lists no policy for this setting, so it supplies no default and
unlistedFieldPolicy decides whether a VM may set it. |
| `vmxSwapEnabled` _[BoolPolicy](#boolpolicy)_ | VMXSwapEnabled permits swapping the VMX process's memory.
If unset, the class lists no policy for this setting, so it supplies no default and
unlistedFieldPolicy decides whether a VM may set it. |
| `pnumaNodeAffinity` _[Int32ListPolicy](#int32listpolicy)_ | PNUMANodeAffinity pins the VM to physical NUMA node IDs.
If unset, the class lists no physical NUMA node affinity, so it supplies
no default and unlistedFieldPolicy decides whether a VM may set one. |
| `extraConfig` _[ExtraConfigListPolicy](#extraconfiglistpolicy)_ | ExtraConfig describes additional key/value configuration items that have
no dedicated policy.
If unset, the class lists no extra configuration items, so it supplies no
default items and unlistedFieldPolicy decides whether a VM may set any. |
| `changeBlockTracking` _[ChangeBlockTrackingPolicy](#changeblocktrackingpolicy)_ | ChangeBlockTracking is the default for change block tracking.
If unset, the class supplies no default for change block tracking. |
| `bootDiskCapacity` _[BootDiskCapacityPolicy](#bootdiskcapacitypolicy)_ | BootDiskCapacity is the default capacity of the boot disk, as a quantity
string such as "100Gi". It must be greater than zero.
If unset, the class supplies no default boot disk capacity. |
| `defaultVolumeProvisioningMode` _[VolumeProvisioningModePolicy](#volumeprovisioningmodepolicy)_ | DefaultVolumeProvisioningMode is the default provisioning mode of a VM's
volumes.
If unset, the class supplies no default provisioning mode. |

### VirtualMachineClassBootOptionsPolicy



VirtualMachineClassBootOptionsPolicy describes the boot option defaults of a
class. Each field has the same path as in the VM's spec.bootOptions.

_Appears in:_
- [VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)
- [VirtualMachineClassInventoryStatus](#virtualmachineclassinventorystatus)
- [VirtualMachineClassSpec](#virtualmachineclassspec)

| Field | Description |
| --- | --- |
| `firmware` _[FirmwarePolicy](#firmwarepolicy)_ | Firmware is the default firmware type. A firmware type set on the VM or by
its image takes precedence.
If unset, the class supplies no default firmware type. |
| `networkBootProtocol` _[NetworkBootProtocolPolicy](#networkbootprotocolpolicy)_ | NetworkBootProtocol is the default protocol to attempt during PXE network
boot or NetBoot.
If unset, the class supplies no default protocol. |
| `bootDelay` _[BootDelayPolicy](#bootdelaypolicy)_ | BootDelay is the default delay before the boot sequence starts.
If unset, the class supplies no default boot delay. |
| `bootRetry` _[BootRetryPolicy](#bootretrypolicy)_ | BootRetry is the default for whether a VM that fails to boot tries again.
If unset, the class supplies no default. |
| `bootRetryDelay` _[BootRetryDelayPolicy](#bootretrydelaypolicy)_ | BootRetryDelay is the default interval between a boot failure and the next
attempt. A default requires a bootRetry default of Enabled.
If unset, the class supplies no default interval. |
| `efiSecureBoot` _[EFISecureBootPolicy](#efisecurebootpolicy)_ | EFISecureBoot is the default for whether EFI secure boot checks the
signatures of images loaded at startup.
If unset, the class supplies no default. |

### VirtualMachineClassCPUAdvancedPolicy



VirtualMachineClassCPUAdvancedPolicy describes class cpu presets and policy.

_Appears in:_
- [VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)
- [VirtualMachineClassInventoryStatus](#virtualmachineclassinventorystatus)
- [VirtualMachineClassSpec](#virtualmachineclassspec)

| Field | Description |
| --- | --- |
| `topology` _[VirtualMachineClassCPUTopologyPolicy](#virtualmachineclasscputopologypolicy)_ | Topology describes guest CPU topology.
If unset, the class lists no CPU topology policy, and
unlistedFieldPolicy decides whether a VM may set the topology. |
| `latencySensitivity` _[EnumPolicy](#enumpolicy)_ | LatencySensitivity is the VM's latency sensitivity level. The default and
every allowed value must be Normal, High or HighWithHyperthreading. A
default of Normal or High is rejected when configSpec sets
simultaneousThreads to a value other than 1.
If unset, the class lists no latency sensitivity policy, so it supplies
no default and unlistedFieldPolicy decides whether a VM may set it. |
| `hotAddEnabled` _[BoolPolicy](#boolpolicy)_ | HotAddEnabled allows vCPUs to be added to the VM while it is powered on.
If unset, the class lists no policy for this setting, so it supplies no default and
unlistedFieldPolicy decides whether a VM may set it. |
| `iommuEnabled` _[BoolPolicy](#boolpolicy)_ | IOMMUEnabled enables Intel VT-d / IOMMU for the VM, which SR-IOV and PCI
passthrough workloads require.
If unset, the class lists no policy for this setting, so it supplies no default and
unlistedFieldPolicy decides whether a VM may set it. |
| `nestedHardwareVirtualizationEnabled` _[BoolPolicy](#boolpolicy)_ | NestedHardwareVirtualizationEnabled exposes hardware-assisted
virtualization to the guest, allowing it to run its own hypervisor.
If unset, the class lists no policy for this setting, so it supplies no default and
unlistedFieldPolicy decides whether a VM may set it. |
| `performanceCountersEnabled` _[BoolPolicy](#boolpolicy)_ | PerformanceCountersEnabled exposes virtualized CPU performance counters
to the guest, allowing profiling tools in the guest to read them.
If unset, the class lists no policy for this setting, so it supplies no default and
unlistedFieldPolicy decides whether a VM may set it. |
| `reservationLockedToMax` _[BoolPolicy](#boolpolicy)_ | ReservationLockedToMax locks the CPU reservation to the maximum the host
can provide. It has an effect only from hardware version vmx-23.
If unset, the class lists no policy for this setting, so it supplies no
default and unlistedFieldPolicy decides whether a VM may set it. |

### VirtualMachineClassCPUTopologyPolicy



VirtualMachineClassCPUTopologyPolicy describes permitted guest CPU topology.

_Appears in:_
- [VirtualMachineClassCPUAdvancedPolicy](#virtualmachineclasscpuadvancedpolicy)

| Field | Description |
| --- | --- |
| `coresPerSocket` _[IntRange](#intrange)_ | CoresPerSocket is the number of cores per virtual socket; zero means auto.
The default, minimum and maximum cannot be negative.
If unset, the class lists no cores-per-socket policy, so it supplies no
default and unlistedFieldPolicy decides whether a VM may set it. |
| `vnumaNodeCount` _[IntRange](#intrange)_ | VNUMANodeCount is the number of virtual NUMA nodes; zero means auto. The
default, minimum and maximum cannot be negative. A default above 0 requires
a coresPerSocket default above 0 and a cpu default that it divides evenly,
and the resulting vCPUs per node must be a multiple or divisor of the
coresPerSocket default.
If unset, the class lists no virtual NUMA node count policy, so it
supplies no default and unlistedFieldPolicy decides whether a VM may set
it. |
| `numaFixedAutoAffinityEnabled` _[BoolPolicy](#boolpolicy)_ | NUMAFixedAutoAffinityEnabled fixes the automatic NUMA affinity of the VM.
It has an effect only from hardware version vmx-23.
If unset, the class lists no policy for this setting, so it supplies no
default and unlistedFieldPolicy decides whether a VM may set it. |

### VirtualMachineClassHardware



VirtualMachineClassHardware describes hardware presets and constraints for a
class.

_Appears in:_
- [VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)
- [VirtualMachineClassSpec](#virtualmachineclassspec)

| Field | Description |
| --- | --- |
| `vGPUs` _[VGPUDeviceListPolicy](#vgpudevicelistpolicy)_ | VGPUs describes the vGPU devices a VM gets by default and the vGPU
devices a VM may have.
If unset, no vGPU devices are added, and unlistedFieldPolicy decides
whether a VM may have any. |
| `dynamicDirectPathIODevices` _[DynamicDirectPathIODeviceListPolicy](#dynamicdirectpathiodevicelistpolicy)_ | DynamicDirectPathIODevices describes the Dynamic DirectPath I/O devices a
VM gets by default and the devices a VM may have.
If unset, no Dynamic DirectPath I/O devices are added, and
unlistedFieldPolicy decides whether a VM may have any. |
| `instanceStorage` _[InstanceStoragePolicy](#instancestoragepolicy)_ | InstanceStorage describes the instance storage volumes a VM gets by
default.
If unset, the class configures no instance storage. |
| `version` _[IntRange](#intrange)_ | Version bounds the virtual hardware version of a VM of this class. The
default is the version the class supplies and the bounds limit the
hardware version a VM may request. The default, minimum and maximum are
each at least 1. An empty object lists the field and allows any version.
If unset, the class lists no hardware version, so it supplies no default
and unlistedFieldPolicy decides whether a VM may choose one. |

### VirtualMachineClassInstanceSpec



VirtualMachineClassInstanceSpec defines the desired state of VirtualMachineClassInstance.
It is a composite of VirtualMachineClassSpec.

_Appears in:_
- [VirtualMachineClassInstance](#virtualmachineclassinstance)

| Field | Description |
| --- | --- |
| `externalID` _string_ | ExternalID is the class's id, which clients use to address it across
Supervisors and namespaces. In the system namespace it equals
metadata.name; a copy of the class in another namespace carries the id of
the class it was copied from. It is a DNS subdomain of at most 200
characters: lowercase letters, digits, "-" and ".", where each part
between dots starts and ends with a letter or digit. It cannot be changed
once set.
If unset, it is set to metadata.name. |
| `name` _string_ | Name is the class's user-facing name, which a VM uses to reference the
class. In a namespace other than the system namespace it is the name the
class is created with; in the system namespace it is the name that copies of
the class get, and it need not be unique there. It is a DNS subdomain of at
most 63 characters: lowercase letters, digits, "-" and ".", where each
part between dots starts and ends with a letter or digit. It cannot be
changed once set. It must be set when the class's id is longer than 63
characters.
If unset, it is set to the name the class is created with, which in the
system namespace is the class's id. |
| `zones` _string_ | Zones lists the names of the zones in which the class is available. The
list holds at most 128 unique names. Each name is a DNS subdomain of at
most 253 characters: lowercase letters, digits, "-" and ".", where each
part between dots starts and ends with a letter or digit.
If unset, the class is available in every zone of its namespace,
including zones that are added later. An empty list makes the class
available in no zone. |
| `controllerName` _string_ | ControllerName describes the name of the controller responsible for
reconciling VirtualMachine resources that are realized from this
VirtualMachineClass.

When omitted, controllers reconciling VirtualMachine resources determine
the default controller name from the environment variable
DEFAULT_VM_CLASS_CONTROLLER_NAME. If this environment variable is not
defined or empty, it defaults to vmoperator.vmware.com/vsphere.

Once a non-empty value is assigned to this field, attempts to set this
field to an empty value will be silently ignored. |
| `unlistedFieldPolicy` _[UnlistedFieldPolicy](#unlistedfieldpolicy)_ | UnlistedFieldPolicy describes what a VM of this class may do with a
field the class does not list. Deny requires the VM to leave such a
field unset, and Allow lets the VM set it within the bounds of what the
zone's vSphere environment reports as supported. If unset, Deny is
used. |
| `hardware` _[VirtualMachineClassHardware](#virtualmachineclasshardware)_ | Hardware describes the virtual hardware presets and constraints of the
class.
If unset, the class lists no hardware presets or constraints, and
unlistedFieldPolicy decides which hardware settings a VM may set. |
| `network` _[VirtualMachineClassNetwork](#virtualmachineclassnetwork)_ | Network describes the network presets and constraints of the class.
If unset, the class lists no network presets or constraints, and
unlistedFieldPolicy decides which network settings a VM may set. |
| `cpu` _[IntRange](#intrange)_ | CPU is the guest-visible vCPU count. The default, minimum and maximum are
each at least 1.
If unset, the class supplies no default vCPU count, and
unlistedFieldPolicy decides whether a VM may set one. |
| `memory` _[ResourceQuantityRange](#resourcequantityrange)_ | Memory is the guest-visible memory, in bytes. The default, minimum and
maximum are quantity strings such as "4Gi", and each must be at least 4 MiB
and a multiple of 4 MiB.
If unset, the class supplies no default memory size, and
unlistedFieldPolicy decides whether a VM may set one. |
| `resources` _[VirtualMachineClassResources](#virtualmachineclassresources)_ | Resources describes reservations and limits.
If unset, the class requests no CPU or memory reservation and sets no
CPU or memory limit. |
| `advanced` _[VirtualMachineClassAdvancedPolicy](#virtualmachineclassadvancedpolicy)_ | Advanced describes advanced VM configuration policies.
If unset, the class lists no advanced configuration policies, and
unlistedFieldPolicy decides which advanced settings a VM may set. |
| `cpuAdvanced` _[VirtualMachineClassCPUAdvancedPolicy](#virtualmachineclasscpuadvancedpolicy)_ | CPUAdvanced describes advanced CPU presets and policies.
If unset, the class lists no advanced CPU policies, and
unlistedFieldPolicy decides which advanced CPU settings a VM may set. |
| `memoryAdvanced` _[VirtualMachineClassMemoryAdvancedPolicy](#virtualmachineclassmemoryadvancedpolicy)_ | MemoryAdvanced describes advanced memory presets and policies.
If unset, the class lists no advanced memory policies, and
unlistedFieldPolicy decides which advanced memory settings a VM may set. |
| `bootOptions` _[VirtualMachineClassBootOptionsPolicy](#virtualmachineclassbootoptionspolicy)_ | BootOptions describes the boot option defaults of the class. A
bootRetryDelay default requires a bootRetry default of Enabled.
If unset, the class supplies no boot option defaults. |
| `description` _string_ | Description is a free-form description of the class.
If unset, the class has no description. |
| `configSpec` _[RawMessage](#rawmessage)_ | ConfigSpec describes additional configuration information for a
VirtualMachine. Its contents are a JSON object in the form of the
vSphere VirtualMachineConfigSpec data object, marshaled to JSON using the
discriminator field "_typeName" to preserve type information. Use it
only for settings that have no typed field in this class. A value that a
typed field of cpuAdvanced, memoryAdvanced or advanced can express must be
set in that field: here it is rejected, or removed when the typed field has
a default.
If unset, no additional configuration is applied from the class. |
| `reservedProfileName` _[EnumPolicy](#enumpolicy)_ | ReservedProfileName selects the reservation profile for the class.
A default requires an explicit list of allowed profile names. When required
is true, default must be set to a non-empty value, and allowed must not be
empty or contain an empty string.
If unset, the class supplies no reserved profile, and
unlistedFieldPolicy decides whether a VM may choose one. |
| `reservedSlots` _integer_ | ReservedSlots describes the number of slots reserved for VMs that use
this VirtualMachineClass.
This field is only valid in conjunction with reservedProfileName.

Deprecated: retained for compatibility with older namespace writers. |

### VirtualMachineClassInstanceStatus



VirtualMachineClassInstanceStatus defines the observed state of VirtualMachineClassInstance.

_Appears in:_
- [VirtualMachineClassInstance](#virtualmachineclassinstance)


### VirtualMachineClassInventorySource

_Underlying type:_ `string`

VirtualMachineClassInventorySource is where the values of an inventory come
from.

_Appears in:_
- [VirtualMachineClassInventorySpec](#virtualmachineclassinventoryspec)


### VirtualMachineClassInventorySpec



VirtualMachineClassInventorySpec says which classes and which zone an
inventory covers. Only VM Operator sets it.

_Appears in:_
- [VirtualMachineClassInventory](#virtualmachineclassinventory)

| Field | Description |
| --- | --- |
| `source` _[VirtualMachineClassInventorySource](#virtualmachineclassinventorysource)_ | Source is where the values of the inventory come from: Hardware or
Inventory. |
| `zone` _string_ | Zone is the name of the zone that the inventory covers. It has 1 to 253
characters. |
| `classNames` _string array_ | ClassNames lists the names of the VirtualMachineClass objects, in the
namespace of the inventory, that the inventory covers. The list holds at
most 256 unique names. The policies of more than one class are merged. A
class whose spec.zones does not have the zone is left out.
If unset, the inventory covers every class in its namespace, including
classes that are added later. |

### VirtualMachineClassInventoryStatus



VirtualMachineClassInventoryStatus is what a VM of the classes of an inventory
can get in the zone of the inventory. Each section has the same form as in
the class spec, except the device lists (see VirtualMachineClassZoneHardware),
and holds the resolved policy: the class spec clamped to the zone's hardware. An
inventory of several classes holds the merged policy of the classes (see
VirtualMachineClassInventory).

The status has every field that a VM can set, with the limits of the class and
the zone. A field with no limit is empty ({}). This includes the fields that a
class does not list when its unlistedFieldPolicy is Allow. The exceptions are
advanced.extraConfig, which is never shown, and a field that only has a default,
which is shown when the class sets the default.

A field is omitted when the class does not list it and its unlistedFieldPolicy
is Deny, so a VM cannot set it. It is also omitted when its resolved policy is
not valid, for example when the zone's hardware excludes the class default. In
that case the VirtualMachineClassCompatible condition is False with the reason
NotCompliant. The status never keeps an earlier value for an omitted field.
hardware.version is shown even when the class does not list it, because a VM
always has one.

An allowed list never has a denied value, so a denied list is empty in status
when there is an allowed list. Only advanced.pnumaNodeAffinity can have a denied
list: when the zone's NUMA nodes are not known and a class has no allowed list,
there is nothing to take the denied values out of.

_Appears in:_
- [VirtualMachineClassInventory](#virtualmachineclassinventory)

| Field | Description |
| --- | --- |
| `observedGeneration` _integer_ | ObservedGeneration is the generation of the inventory the status
describes. |
| `classGeneration` _integer_ | ClassGeneration is the generation of the class that the status describes.
It is lower than the generation of the class until a change of the class
is evaluated.
If unset, the inventory has not been evaluated yet, its class is gone, or it
does not compute a single class from the hardware. |
| `classNames` _string array_ | ClassNames lists the names of the VirtualMachineClass objects that the
status describes. It includes a class that has the zone but is not
available there. The message of the VirtualMachineClassReady condition
names that class.
If unset, the inventory has not been evaluated yet, or its classes are
gone. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions describes the observed conditions of the classes in the zone:
VirtualMachineClassReady (at least one class is available in the zone) and
VirtualMachineClassCompatible (a VM gets what each available class asks
for). VirtualMachineClassCompatible is not set when no class is available
in the zone. The conditions are display only.
If unset, the inventory has not been evaluated yet, or its classes are
gone. |
| `hardware` _[VirtualMachineClassZoneHardware](#virtualmachineclasszonehardware)_ | Hardware describes the resolved virtual hardware policy.
If unset, a VM cannot set this section, or its resolved policy is not
valid in the zone. |
| `network` _[VirtualMachineClassNetwork](#virtualmachineclassnetwork)_ | Network describes the resolved network policy.
If unset, a VM cannot set this section, or its resolved policy is not
valid in the zone. |
| `cpu` _[IntRange](#intrange)_ | CPU is the resolved guest-visible vCPU count policy.
If unset, a VM cannot set this section, or its resolved policy is not
valid in the zone. |
| `memory` _[ResourceQuantityRange](#resourcequantityrange)_ | Memory is the resolved guest-visible memory policy, in bytes.
If unset, a VM cannot set this section, or its resolved policy is not
valid in the zone. |
| `resources` _[VirtualMachineClassResources](#virtualmachineclassresources)_ | Resources describes the resolved reservation and limit policy.
If unset, a VM cannot set this section, or its resolved policy is not
valid in the zone. |
| `advanced` _[VirtualMachineClassZoneAdvancedPolicy](#virtualmachineclasszoneadvancedpolicy)_ | Advanced describes the resolved advanced VM configuration policy.
If unset, a VM cannot set this section, or its resolved policy is not
valid in the zone. |
| `cpuAdvanced` _[VirtualMachineClassCPUAdvancedPolicy](#virtualmachineclasscpuadvancedpolicy)_ | CPUAdvanced describes the resolved advanced CPU policy.
If unset, a VM cannot set this section, or its resolved policy is not
valid in the zone. |
| `memoryAdvanced` _[VirtualMachineClassMemoryAdvancedPolicy](#virtualmachineclassmemoryadvancedpolicy)_ | MemoryAdvanced describes the resolved advanced memory policy.
If unset, a VM cannot set this section, or its resolved policy is not
valid in the zone. |
| `bootOptions` _[VirtualMachineClassBootOptionsPolicy](#virtualmachineclassbootoptionspolicy)_ | BootOptions describes the boot option defaults.
If unset, no class supplies boot option defaults. |
| `reservedProfileName` _[EnumPolicy](#enumpolicy)_ | ReservedProfileName is the resolved reservation profile policy.
If unset, a VM cannot set this section, or its resolved policy is not
valid in the zone. |

### VirtualMachineClassMemoryAdvancedPolicy



VirtualMachineClassMemoryAdvancedPolicy describes class memory presets and policy.

_Appears in:_
- [VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)
- [VirtualMachineClassInventoryStatus](#virtualmachineclassinventorystatus)
- [VirtualMachineClassSpec](#virtualmachineclassspec)

| Field | Description |
| --- | --- |
| `hotAddEnabled` _[BoolPolicy](#boolpolicy)_ | HotAddEnabled allows memory to be added to the VM while it is powered on.
If unset, the class lists no policy for this setting, so it supplies no default and
unlistedFieldPolicy decides whether a VM may set it. |
| `reservationLockedToMax` _[BoolPolicy](#boolpolicy)_ | ReservationLockedToMax pins the host memory reservation to the full
guest-visible memory size.
If unset, the class lists no policy for this setting, so it supplies no default and
unlistedFieldPolicy decides whether a VM may set it. |

### VirtualMachineClassNetwork



VirtualMachineClassNetwork describes network presets and constraints for a
class.

_Appears in:_
- [VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)
- [VirtualMachineClassInventoryStatus](#virtualmachineclassinventorystatus)
- [VirtualMachineClassSpec](#virtualmachineclassspec)

| Field | Description |
| --- | --- |
| `interfaces` _[NetworkInterfaceListPolicy](#networkinterfacelistpolicy)_ | Interfaces describes the network interfaces a VM gets by default and how
many a VM may have.
If unset, the class supplies no default network interfaces, and
unlistedFieldPolicy decides whether a VM may set its own. |

### VirtualMachineClassResourcePolicy



VirtualMachineClassResourcePolicy describes CPU frequency and memory value
ranges for requests or limits.

_Appears in:_
- [VirtualMachineClassResources](#virtualmachineclassresources)

| Field | Description |
| --- | --- |
| `cpuFrequency` _[CPUFrequencyRange](#cpufrequencyrange)_ | CPUFrequency is the host CPU capacity a VM reserves or is limited to; it is
not a count of vCPUs. Each value is a whole number of MHz, or a number of
GHz with up to three decimal places, for example "200MHz" or "2.4GHz". The
unit is required and case-sensitive, and a value has at most 20 characters.
If unset, no CPU reservation (under requests) or CPU limit (under
limits) comes from the class. |
| `memory` _[ResourceQuantityRange](#resourcequantityrange)_ | Memory is the amount of memory a VM reserves or is limited to, as a
quantity string measured in bytes, such as "4Gi".
If unset, no memory reservation (under requests) or memory limit (under
limits) comes from the class. |

### VirtualMachineClassResources



VirtualMachineClassResources describes reservations and limits.

_Appears in:_
- [VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)
- [VirtualMachineClassInventoryStatus](#virtualmachineclassinventorystatus)
- [VirtualMachineClassSpec](#virtualmachineclassspec)

| Field | Description |
| --- | --- |
| `requests` _[VirtualMachineClassResourcePolicy](#virtualmachineclassresourcepolicy)_ | Requests describes CPU and memory reservations. No value may be negative,
and a request default must be greater than 0 and must not exceed the limit
default of the same resource; leave a request unset for no reservation from
the class. A min of 0 lets a VM reserve anything from nothing up to max.
If unset, the class requests no CPU or memory reservation. |
| `limits` _[VirtualMachineClassResourcePolicy](#virtualmachineclassresourcepolicy)_ | Limits describes CPU and memory limits. Every value must be greater than 0;
leave a limit unset for unlimited. A limit without a default is unlimited,
and a limit without a max lets a VM choose any limit, including unlimited.
If unset, the class sets no CPU or memory limit. |

### VirtualMachineClassSpec



VirtualMachineClassSpec defines the desired state of VirtualMachineClass.
The vNUMA node count must be consistent with the CPU size and the cores per
socket.

_Appears in:_
- [VirtualMachineClass](#virtualmachineclass)
- [VirtualMachineClassInstanceSpec](#virtualmachineclassinstancespec)

| Field | Description |
| --- | --- |
| `externalID` _string_ | ExternalID is the class's id, which clients use to address it across
Supervisors and namespaces. In the system namespace it equals
metadata.name; a copy of the class in another namespace carries the id of
the class it was copied from. It is a DNS subdomain of at most 200
characters: lowercase letters, digits, "-" and ".", where each part
between dots starts and ends with a letter or digit. It cannot be changed
once set.
If unset, it is set to metadata.name. |
| `name` _string_ | Name is the class's user-facing name, which a VM uses to reference the
class. In a namespace other than the system namespace it is the name the
class is created with; in the system namespace it is the name that copies of
the class get, and it need not be unique there. It is a DNS subdomain of at
most 63 characters: lowercase letters, digits, "-" and ".", where each
part between dots starts and ends with a letter or digit. It cannot be
changed once set. It must be set when the class's id is longer than 63
characters.
If unset, it is set to the name the class is created with, which in the
system namespace is the class's id. |
| `zones` _string_ | Zones lists the names of the zones in which the class is available. The
list holds at most 128 unique names. Each name is a DNS subdomain of at
most 253 characters: lowercase letters, digits, "-" and ".", where each
part between dots starts and ends with a letter or digit.
If unset, the class is available in every zone of its namespace,
including zones that are added later. An empty list makes the class
available in no zone. |
| `controllerName` _string_ | ControllerName describes the name of the controller responsible for
reconciling VirtualMachine resources that are realized from this
VirtualMachineClass.

When omitted, controllers reconciling VirtualMachine resources determine
the default controller name from the environment variable
DEFAULT_VM_CLASS_CONTROLLER_NAME. If this environment variable is not
defined or empty, it defaults to vmoperator.vmware.com/vsphere.

Once a non-empty value is assigned to this field, attempts to set this
field to an empty value will be silently ignored. |
| `unlistedFieldPolicy` _[UnlistedFieldPolicy](#unlistedfieldpolicy)_ | UnlistedFieldPolicy describes what a VM of this class may do with a
field the class does not list. Deny requires the VM to leave such a
field unset, and Allow lets the VM set it within the bounds of what the
zone's vSphere environment reports as supported. If unset, Deny is
used. |
| `hardware` _[VirtualMachineClassHardware](#virtualmachineclasshardware)_ | Hardware describes the virtual hardware presets and constraints of the
class.
If unset, the class lists no hardware presets or constraints, and
unlistedFieldPolicy decides which hardware settings a VM may set. |
| `network` _[VirtualMachineClassNetwork](#virtualmachineclassnetwork)_ | Network describes the network presets and constraints of the class.
If unset, the class lists no network presets or constraints, and
unlistedFieldPolicy decides which network settings a VM may set. |
| `cpu` _[IntRange](#intrange)_ | CPU is the guest-visible vCPU count. The default, minimum and maximum are
each at least 1.
If unset, the class supplies no default vCPU count, and
unlistedFieldPolicy decides whether a VM may set one. |
| `memory` _[ResourceQuantityRange](#resourcequantityrange)_ | Memory is the guest-visible memory, in bytes. The default, minimum and
maximum are quantity strings such as "4Gi", and each must be at least 4 MiB
and a multiple of 4 MiB.
If unset, the class supplies no default memory size, and
unlistedFieldPolicy decides whether a VM may set one. |
| `resources` _[VirtualMachineClassResources](#virtualmachineclassresources)_ | Resources describes reservations and limits.
If unset, the class requests no CPU or memory reservation and sets no
CPU or memory limit. |
| `advanced` _[VirtualMachineClassAdvancedPolicy](#virtualmachineclassadvancedpolicy)_ | Advanced describes advanced VM configuration policies.
If unset, the class lists no advanced configuration policies, and
unlistedFieldPolicy decides which advanced settings a VM may set. |
| `cpuAdvanced` _[VirtualMachineClassCPUAdvancedPolicy](#virtualmachineclasscpuadvancedpolicy)_ | CPUAdvanced describes advanced CPU presets and policies.
If unset, the class lists no advanced CPU policies, and
unlistedFieldPolicy decides which advanced CPU settings a VM may set. |
| `memoryAdvanced` _[VirtualMachineClassMemoryAdvancedPolicy](#virtualmachineclassmemoryadvancedpolicy)_ | MemoryAdvanced describes advanced memory presets and policies.
If unset, the class lists no advanced memory policies, and
unlistedFieldPolicy decides which advanced memory settings a VM may set. |
| `bootOptions` _[VirtualMachineClassBootOptionsPolicy](#virtualmachineclassbootoptionspolicy)_ | BootOptions describes the boot option defaults of the class. A
bootRetryDelay default requires a bootRetry default of Enabled.
If unset, the class supplies no boot option defaults. |
| `description` _string_ | Description is a free-form description of the class.
If unset, the class has no description. |
| `configSpec` _[RawMessage](#rawmessage)_ | ConfigSpec describes additional configuration information for a
VirtualMachine. Its contents are a JSON object in the form of the
vSphere VirtualMachineConfigSpec data object, marshaled to JSON using the
discriminator field "_typeName" to preserve type information. Use it
only for settings that have no typed field in this class. A value that a
typed field of cpuAdvanced, memoryAdvanced or advanced can express must be
set in that field: here it is rejected, or removed when the typed field has
a default.
If unset, no additional configuration is applied from the class. |
| `reservedProfileName` _[EnumPolicy](#enumpolicy)_ | ReservedProfileName selects the reservation profile for the class.
A default requires an explicit list of allowed profile names. When required
is true, default must be set to a non-empty value, and allowed must not be
empty or contain an empty string.
If unset, the class supplies no reserved profile, and
unlistedFieldPolicy decides whether a VM may choose one. |
| `reservedSlots` _integer_ | ReservedSlots describes the number of slots reserved for VMs that use
this VirtualMachineClass.
This field is only valid in conjunction with reservedProfileName.

Deprecated: retained for compatibility with older namespace writers. |

### VirtualMachineClassStatus



VirtualMachineClassStatus defines the observed state of VirtualMachineClass.

_Appears in:_
- [VirtualMachineClass](#virtualmachineclass)

| Field | Description |
| --- | --- |
| `observedGeneration` _integer_ | ObservedGeneration is the generation of the class the status describes.
If unset, no status has been reported for the class yet. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions describes the observed conditions of the class in its zones: the
ones in spec.zones, or when that is unset, every zone for a class in the
system namespace, and the zones of the namespace for any other class.

VirtualMachineClassReady is True when the class can be evaluated and is
available in every zone. VirtualMachineClassCompatible is True when the
class is delivered as written in every zone where it is available. It is
not set when the class is available in no zone.

The conditions are display only. A VirtualMachineClassInventory has the
limits in each zone.
If unset, no conditions have been reported for the class yet. |

### VirtualMachineClassZoneAdvancedPolicy



VirtualMachineClassZoneAdvancedPolicy is the advanced VM configuration
policy of a class in one zone. It has every advanced setting of the class
except extraConfig, whose keys are not a finite list.

_Appears in:_
- [VirtualMachineClassInventoryStatus](#virtualmachineclassinventorystatus)

| Field | Description |
| --- | --- |
| `preferHtEnabled` _[BoolPolicy](#boolpolicy)_ | PreferHTEnabled prefers hyperthreads of the same physical core.
If unset, a VM cannot set this field, or its resolved policy is not valid in
the zone. |
| `hugePages1GEnabled` _[BoolPolicy](#boolpolicy)_ | HugePages1GEnabled enables 1 GB huge-page memory backing.
If unset, a VM cannot set this field, or its resolved policy is not valid in
the zone. |
| `timeTrackerLowLatencyEnabled` _[BoolPolicy](#boolpolicy)_ | TimeTrackerLowLatencyEnabled enables low-latency time tracking.
If unset, a VM cannot set this field, or its resolved policy is not valid in
the zone. |
| `cpuAffinityExclusiveNoStatsEnabled` _[BoolPolicy](#boolpolicy)_ | CPUAffinityExclusiveNoStatsEnabled disables per-VM CPU accounting.
If unset, a VM cannot set this field, or its resolved policy is not valid in
the zone. |
| `vmxSwapEnabled` _[BoolPolicy](#boolpolicy)_ | VMXSwapEnabled permits swapping the VMX process's memory.
If unset, a VM cannot set this field, or its resolved policy is not valid in
the zone. |
| `pnumaNodeAffinity` _[Int32ListPolicy](#int32listpolicy)_ | PNUMANodeAffinity pins the VM to physical NUMA node IDs.
If unset, a VM cannot set this field, or its resolved policy is not valid in
the zone. |
| `changeBlockTracking` _[ChangeBlockTrackingPolicy](#changeblocktrackingpolicy)_ | ChangeBlockTracking is the default for change block tracking.
If unset, no class supplies a default for change block tracking. |
| `bootDiskCapacity` _[BootDiskCapacityPolicy](#bootdiskcapacitypolicy)_ | BootDiskCapacity is the default capacity of the boot disk.
If unset, no class supplies a default boot disk capacity. |
| `defaultVolumeProvisioningMode` _[VolumeProvisioningModePolicy](#volumeprovisioningmodepolicy)_ | DefaultVolumeProvisioningMode is the default provisioning mode of a VM's
volumes.
If unset, no class supplies a default provisioning mode. |

### VirtualMachineClassZoneHardware



VirtualMachineClassZoneHardware is the resolved virtual hardware policy of
a class in a zone. It is VirtualMachineClassHardware with each device list
resolved to the devices of the zone.

_Appears in:_
- [VirtualMachineClassInventoryStatus](#virtualmachineclassinventorystatus)

| Field | Description |
| --- | --- |
| `vGPUs` _[VGPUDeviceResolvedListPolicy](#vgpudeviceresolvedlistpolicy)_ | VGPUs is the resolved vGPU device policy.
If unset, a VM cannot have a vGPU, or the policy cannot be met in the zone. |
| `dynamicDirectPathIODevices` _[DynamicDirectPathIODeviceResolvedListPolicy](#dynamicdirectpathiodeviceresolvedlistpolicy)_ | DynamicDirectPathIODevices is the resolved Dynamic DirectPath I/O
device policy.
If unset, a VM cannot have these devices, or the policy cannot be met in
the zone. |
| `instanceStorage` _[InstanceStoragePolicy](#instancestoragepolicy)_ | InstanceStorage describes the instance storage volumes a VM gets by
default.
If unset, a VM gets no instance storage by default, or the classes of the
inventory have different instance storage. |
| `version` _[IntRange](#intrange)_ | Version is the resolved virtual hardware version policy. It is shown even
when the class does not list it, because other limits depend on it. It then
has the zone's default version, and with an unlistedFieldPolicy of Allow the
zone's maximum version.
If unset, the version policy of the class is not valid in the zone, or the
class permits only the zone's default version and that is not known. |

### VirtualMachineCryptoSpec



VirtualMachineCryptoSpec defines the desired state of a VirtualMachine's
encryption state.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `encryptionClassName` _string_ | EncryptionClassName describes the name of the EncryptionClass resource
used to encrypt this VM.

Please note, this field is not required to encrypt the VM. If the
underlying platform has a default key provider, the VM may still be fully
or partially encrypted depending on the specified storage and VM classes.

If there is a default key provider and an encryption storage class is
selected, the files in the VM's home directory and non-PVC virtual disks
will be encrypted

If there is a default key provider and a VolumeAttributesClass with an
encryption storage policy is selected, the files in the VM's home
directory will be encrypted. For an existing VM, a virtual disk that is
not backed by a PVC is not encrypted because of that storage policy.

If there is a default key provider and a VM Class with a virtual, trusted
platform module (vTPM) is selected, the files in the VM's home directory,
minus any virtual disks, will be encrypted.

If the underlying vSphere platform does not have a default key provider,
then this field is required when specifying an encryption storage class,
a VolumeAttributesClass with an encryption storage policy, and/or a VM
Class with a vTPM.

If this field is set, the VM's storage policy must be encryption-enabled.
That is the storage policy of spec.volumeAttributesClassName when it is
set, otherwise the storage policy of spec.storageClass. |
| `useDefaultKeyProvider` _boolean_ | UseDefaultKeyProvider describes the desired behavior for when an explicit
EncryptionClass is not provided.

When an explicit EncryptionClass is not provided and this value is true:

- Deploying a VirtualMachine with an encryption storage policy or vTPM
  will be encrypted using the default key provider.

- If a VirtualMachine is not encrypted, uses an encryption storage
  policy or has a virtual, trusted platform module (vTPM), there is a
  default key provider, the VM will be encrypted using the default key
  provider.

- If a VirtualMachine is encrypted with a provider other than the default
  key provider, the VM will be rekeyed using the default key provider.

When an explicit EncryptionClass is not provided and this value is false:

- Deploying a VirtualMachine with an encryption storage policy or vTPM
  will fail.

- If a VirtualMachine is encrypted with a provider other than the default
  key provider, the VM will be not be rekeyed.

  Please note, this could result in a VirtualMachine that cannot be
  powered on since it is encrypted using a provider or key that may have
  been removed. Without the key, the VM cannot be decrypted and thus
  cannot be powered on.

Defaults to true if omitted. |
| `vTPMMode` _[VirtualMachineCryptoVTPMMode](#virtualmachinecryptovtpmmode)_ | VTPMMode describes the desired behavior when deploying a VirtualMachine
using a VirtualMachine-backed image which created from an encrypted
VirtualMachine with a vTPM.

The possible values for this field are:

- Clone - The vTPM will be preserved from the VirtualMachineImage.
- New - The vTPM will not be preserved.

The default value of this field is New. |

### VirtualMachineCryptoStatus





_Appears in:_
- [VirtualMachineStatus](#virtualmachinestatus)

| Field | Description |
| --- | --- |
| `encrypted` _[VirtualMachineEncryptionType](#virtualmachineencryptiontype) array_ | Encrypted describes the observed state of the VirtualMachine's
encryption. There may be two values in this list:

- Config -- This refers to all of the files related to a VM except any
            virtual disks.
- Disks  -- This refers to at least one of the VM's attached disks. To
            determine the encryption state of the individual disks,
            please refer to status.volumes[].crypto. |
| `providerID` _string_ | ProviderID describes the provider ID used to encrypt the VirtualMachine.
Please note, this field will be empty if the VirtualMachine is not
encrypted. |
| `keyID` _string_ | KeyID describes the key ID used to encrypt the VirtualMachine.
Please note, this field will be empty if the VirtualMachine is not
encrypted. |
| `hasVTPM` _boolean_ | HasVTPM indicates whether or not the VM has a vTPM. |

### VirtualMachineCryptoVTPMMode

_Underlying type:_ `string`

VirtualMachineCryptoVTPMMode represents whether to preserve the vTPM
from an encrypted VirtualMachine-backed image when deploying a VirtualMachine.

_Appears in:_
- [VirtualMachineCryptoSpec](#virtualmachinecryptospec)



### VirtualMachineDynamicDirectPathIODevice



VirtualMachineDynamicDirectPathIODevice describes one desired Dynamic
DirectPath I/O device.

_Appears in:_
- [VirtualMachineHardwareSpec](#virtualmachinehardwarespec)

| Field | Description |
| --- | --- |
| `name` _string_ | Name uniquely identifies the device within the VM's Dynamic DirectPath
I/O device list. It must be a DNS-1123 label. |
| `vendorID` _integer_ | VendorID is the PCI vendor ID, matching the environment-browser entry. |
| `deviceID` _integer_ | DeviceID is the PCI device ID, matching the environment-browser entry. |
| `customLabel` _string_ | CustomLabel selects the device backing. |

### VirtualMachineEncryptionType

_Underlying type:_ `string`



_Appears in:_
- [VirtualMachineCryptoStatus](#virtualmachinecryptostatus)


### VirtualMachineGroupBootOrderGroup



VirtualMachineGroupBootOrderGroup describes a boot order group within a
VirtualMachineGroup.

_Appears in:_
- [VirtualMachineGroupSpec](#virtualmachinegroupspec)

| Field | Description |
| --- | --- |
| `members` _[GroupMember](#groupmember) array_ | Members describes the names of VirtualMachine or VirtualMachineGroup
objects that are members of this boot order group. The VM or VM Group
objects must be in the same namespace as this group. |
| `powerOnDelay` _[Duration](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#duration-v1-meta)_ | PowerOnDelay is the amount of time to wait before powering on all the
members of this boot order group.

When powering on, boot order groups are processed in order (first group
first). A boot order group is powered on only after all the members of
the previous boot order group are powered on, and the delay is counted
from that time. Delays are not cumulative across groups.

The first boot order group is powered on first, without a delay, as
there is no previous boot order group to wait for.

If omitted, the members will be powered on as soon as the previous boot
order group is powered on. |
| `powerOffDelay` _[Duration](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#duration-v1-meta)_ | PowerOffDelay is the amount of time to wait before powering off all the
members of this boot order group.

When powering off, boot order groups are processed in reverse order
(last group first). A boot order group is powered off only after all
the members of the group before it in the power-off sequence (the group
with the next higher index) are powered off, and the delay is counted
from that time. Delays are not cumulative across groups.

The last boot order group is powered off first, without a delay, as
there is no earlier group in the power-off sequence to wait for.

If omitted, the members will be powered off as soon as the group before
it in the power-off sequence is powered off. |

### VirtualMachineGroupMemberStatus



VirtualMachineGroupMemberStatus describes the observed status of a group
member.

_Appears in:_
- [VirtualMachineGroupStatus](#virtualmachinegroupstatus)

| Field | Description |
| --- | --- |
| `name` _string_ | Name is the name of this member. |
| `kind` _string_ | Kind is the kind of this member, which can be either VirtualMachine or
VirtualMachineGroup. |
| `uid` _[UID](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#uid-types-pkg)_ | UID is the K8s metadata UID of this current member object. |
| `placement` _[VirtualMachinePlacementStatus](#virtualmachineplacementstatus)_ | Placement describes the placement results for this member.

Please note this field is only set for VirtualMachine members. |
| `powerState` _[VirtualMachinePowerState](#virtualmachinepowerstate)_ | PowerState describes the observed power state of this member.

Please note this field is only set for VirtualMachine members. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions describes any conditions associated with this member.

- The GroupLinked condition is True when the member exists and has its
  "Spec.GroupName" field set to the group's name.
- The PowerStateSynced condition is True for the VirtualMachine member
  when the member's power state matches the group's power state.
- The PlacementReady condition is True for the VirtualMachine member
  when the member has a placement decision ready.
- The ReadyType condition is True for the VirtualMachineGroup member
  when all of its members' conditions are True. |

### VirtualMachineGroupPlacementDatastoreStatus





_Appears in:_
- [VirtualMachinePlacementStatus](#virtualmachineplacementstatus)

| Field | Description |
| --- | --- |
| `name` _string_ | Name describes the name of a datastore. |
| `id` _string_ | ID describes the datastore ID. |
| `url` _string_ | URL describes the datastore URL. |
| `supportedDiskFormats` _string array_ | SupportedDiskFormat describes the list of disk formats supported by this
datastore. |
| `diskKey` _integer_ | DiskKey describes the device key to which this recommendation applies.
When omitted, this recommendation is for the VM's home directory. |
| `topLevelDirectoryCreateSupported` _boolean_ | TopLevelDirectoryCreateSupported indicates whether or not the datastore
supports creating a top-level directory or requires the use of the
namespace manager (i.e. vSAN). |

### VirtualMachineGroupPublishRequestImageStatus





_Appears in:_
- [VirtualMachineGroupPublishRequestStatus](#virtualmachinegrouppublishrequeststatus)

| Field | Description |
| --- | --- |
| `source` _string_ | Source is the name of the published VirtualMachine. |
| `publishRequestName` _string_ | PublishRequestName is the name of the VirtualMachinePublishRequest object
created to publish the VM. |
| `imageName` _string_ | ImageName is the name of the VirtualMachineImage resource that is
eventually realized after the publication operation completes.

This field will not be set until the VirtualMachineImage resource
is realized. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions is a copy of the conditions from the
VirtualMachinePublishRequest object created to publish the VM. |

### VirtualMachineGroupPublishRequestSpec



VirtualMachineGroupPublishRequestSpec defines the desired state of a
VirtualMachineGroupPublishRequest.

All the fields in this spec are optional. This is especially useful when a
DevOps persona wants to publish a VM Group without doing anything more than
applying a VirtualMachineGroupPublishRequest resource that has the same name
as said VMs in the same namespace as said VMs in VM Group.

_Appears in:_
- [VirtualMachineGroupPublishRequest](#virtualmachinegrouppublishrequest)

| Field | Description |
| --- | --- |
| `source` _string_ | Source is the name of the VirtualMachineGroup to be published.

If this value is omitted then the publication controller checks to
see if there is a VirtualMachineGroup with the same name as this
VirtualMachineGroupPublishRequest resource. If such a resource exists,
then it is the source of the publication. |
| `virtualMachines` _string array_ | VirtualMachines is a list of the VirtualMachine objects from the source
VirtualMachineGroup that are included in this publish request.

If omitted, this field defaults to the names of all of the VMs currently
a member of the group, either directly or indirectly via a nested group. |
| `target` _string_ | Target is the name of the ContentLibrary resource to which the
VirtualMachines from the VirtualMachineGroup should be published.

When this value is omitted, the controller attempts to identify the
target location by matching a ContentLibrary resource with the label
"imageregistry.vmware.com/default".

Please note that while optional, if a VirtualMachineGroupPublishRequest
sans target information is applied to a namespace without a default
publication target, then the VirtualMachineGroupPublishRequest resource
will be marked in error. |
| `ttlSecondsAfterFinished` _integer_ | TTLSecondsAfterFinished is the time-to-live duration for how long this
resource will be allowed to exist once the publication operation
completes. After the TTL expires, the resource will be automatically
deleted without the user having to take any direct action.
This will be passed into each VirtualMachinePublishRequestSpec.

If this field is unset then the request resource will not be
automatically deleted. If this field is set to zero then the request
resource is eligible for deletion immediately after it finishes. |

### VirtualMachineGroupPublishRequestStatus



VirtualMachineGroupPublishRequestStatus defines the observed state of a
VirtualMachineGroupPublishRequest.

_Appears in:_
- [VirtualMachineGroupPublishRequest](#virtualmachinegrouppublishrequest)

| Field | Description |
| --- | --- |
| `source` _string_ | Source is the name of the published VirtualMachineGroup. |
| `target` _string_ | Target is the name of the ContentLibrary to which the group is published. |
| `completionTime` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#time-v1-meta)_ | CompletionTime represents when the request was completed. It is not
guaranteed to be set in happens-before order across separate operations.
It is represented in RFC3339 form and is in UTC. |
| `startTime` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#time-v1-meta)_ | StartTime represents when the request was acknowledged by the
controller. It is not guaranteed to be set in happens-before order
across separate operations. It is represented in RFC3339 form and is
in UTC.

Please note that the group will not be published until the group's Ready
condition is true. |
| `images` _[VirtualMachineGroupPublishRequestImageStatus](#virtualmachinegrouppublishrequestimagestatus) array_ | Images describes the observed status of the individual VirtualMachine
publications. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions is a list of the latest, available observations of the
request's current state. |

### VirtualMachineGroupSpec



VirtualMachineGroupSpec defines the desired state of VirtualMachineGroup.

_Appears in:_
- [VirtualMachineGroup](#virtualmachinegroup)

| Field | Description |
| --- | --- |
| `groupName` _string_ | GroupName describes the name of the group that this group belongs to.

When this field is set to a valid group that contains this VM Group as a
member, an owner reference to that group is added to this VM Group.

When this field is deleted or changed, any existing owner reference to
the previous group will be removed from this VM Group. |
| `bootOrder` _[VirtualMachineGroupBootOrderGroup](#virtualmachinegroupbootordergroup) array_ | BootOrder describes the boot sequence for this group members. Each boot
order contains a set of members that will be powered on simultaneously.
The orders are processed sequentially in the order they appear in this
list. Each boot order group is powered on only after the previous boot
order group is powered on, with an optional PowerOnDelay counted from
that time.

When powering off, the boot order groups are processed in reverse order
(last group first). Each boot order group is powered off only after the
group before it in the power-off sequence (the group with the next
higher index) is powered off, with an optional PowerOffDelay counted
from that time. |
| `powerState` _[VirtualMachinePowerState](#virtualmachinepowerstate)_ | PowerState describes the desired power state of a VirtualMachineGroup.

Please note this field may be omitted when creating a new VM group. This
ensures that the power states of any existing VMs that are added to the
group do not have their power states changed until the group's power
state is explicitly altered.

However, once the field is set to a non-empty value, it may no longer be
set to an empty value. This means that if the group's power state is
PoweredOn, and a VM whose power state is PoweredOff is added to the
group, that VM will be powered on. |
| `nextForcePowerStateSyncTime` _string_ | NextForcePowerStateSyncTime may be used to force sync the power state of
the group to all of its members, by setting the value of this field to
"now" (case-insensitive).

A mutating webhook changes this value to the current time (UTC), which
the VM Group controller then uses to trigger a sync of the group's power
state to its members.

Please note it is not possible to schedule future syncs using this field.
The only value that users may set is the string "now" (case-insensitive). |
| `powerOffMode` _[VirtualMachinePowerOpMode](#virtualmachinepoweropmode)_ | PowerOffMode describes the desired behavior when powering off a VM Group.
Refer to the VirtualMachine.PowerOffMode field for more details.

Please note this field is only propagated to the group's members when
the group's power state is changed or the nextForcePowerStateSyncTime
field is set to "now". |
| `suspendMode` _[VirtualMachinePowerOpMode](#virtualmachinepoweropmode)_ | SuspendMode describes the desired behavior when suspending a VM Group.
Refer to the VirtualMachine.SuspendMode field for more details.

Please note this field is only propagated to the group's members when
the group's power state is changed or the nextForcePowerStateSyncTime
field is set to "now". |

### VirtualMachineGroupStatus



VirtualMachineGroupStatus defines the observed state of VirtualMachineGroup.

_Appears in:_
- [VirtualMachineGroup](#virtualmachinegroup)

| Field | Description |
| --- | --- |
| `members` _[VirtualMachineGroupMemberStatus](#virtualmachinegroupmemberstatus) array_ | Members describes the observed status of group members. |
| `lastUpdatedPowerStateTime` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#time-v1-meta)_ | LastUpdatedPowerStateTime shows that the group applied its last power
state request to all of its members. The group sets it to the start of
the second after the time of the request (trunc(time) + 1s). A request
is open until this time is later than the time of the request. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions describes any conditions associated with this VM Group.

- The ReadyType condition is True when all of the group members have
  all of their expected conditions set to True. |


### VirtualMachineGuestStatus





_Appears in:_
- [VirtualMachineStatus](#virtualmachinestatus)

| Field | Description |
| --- | --- |
| `guestID` _string_ | GuestID describes the ID of the observed operating system. |
| `guestFullName` _string_ | GuestFullName describes the full name of the observed operating system. |

### VirtualMachineHardwareSpec





_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `vGPUs` _[VirtualMachineVGPUDevice](#virtualmachinevgpudevice) array_ | VGPUs describes the desired vGPU devices attached to the VM. Each item
is one device; two GPUs of the same profile are two items. |
| `dynamicDirectPathIODevices` _[VirtualMachineDynamicDirectPathIODevice](#virtualmachinedynamicdirectpathiodevice) array_ | DynamicDirectPathIODevices describes the desired Dynamic DirectPath I/O
devices attached to the VM. Each item is one device. |
| `cdrom` _[VirtualMachineCdromSpec](#virtualmachinecdromspec) array_ | Cdrom describes the desired state of the VM's CD-ROM devices.

Each CD-ROM device requires a reference to an ISO-type
VirtualMachineImage or ClusterVirtualMachineImage resource as backing.

Multiple CD-ROM devices using the same backing image, regardless of image
kinds (namespace or cluster scope), are not allowed.

CD-ROM devices can be added, updated, or removed when the VM is powered
off. When the VM is powered on, only the connection state of existing
CD-ROM devices can be changed.
CD-ROM devices are attached to the VM in the specified list-order. |
| `ideControllers` _[IDEControllerSpec](#idecontrollerspec) array_ | IDEControllers describes the desired list of IDE controllers for the VM.

IDE controllers are platform default devices and are not defaulted when
the VM is created. Instead, this field is populated from the IDE
controllers that exist on the underlying vSphere VM, ex. two IDE
controllers, with bus 0 and bus 1, on x86 VMs, and none on ARM VMs,
which do not support IDE controllers.

Once populated, IDE controllers may not be added or removed. |
| `nvmeControllers` _[NVMEControllerSpec](#nvmecontrollerspec) array_ | NVMEControllers describes the desired list of NVME controllers for the
VM. |
| `sataControllers` _[SATAControllerSpec](#satacontrollerspec) array_ | SATAControllers describes the desired list of SATA controllers for the
VM.

Please note, all SATA controllers are VirtualAHCI. |
| `scsiControllers` _[SCSIControllerSpec](#scsicontrollerspec) array_ | SCSIControllers describes the desired list of SCSI controllers for the
VM. |

### VirtualMachineHardwareStatus





_Appears in:_
- [VirtualMachineStatus](#virtualmachinestatus)

| Field | Description |
| --- | --- |
| `firmware` _[VirtualMachineBootOptionsFirmwareType](#virtualmachinebootoptionsfirmwaretype)_ | Firmware describes the observed VM firmware. |
| `controllers` _[VirtualControllerStatus](#virtualcontrollerstatus) array_ | Controllers describes the observed list of virtual controllers for the
VM. |
| `cpu` _[VirtualMachineCPUAllocationStatus](#virtualmachinecpuallocationstatus)_ | CPU describes the observed CPU allocation of the VM. |
| `memory` _[VirtualMachineMemoryAllocationStatus](#virtualmachinememoryallocationstatus)_ | Memory describes the observed memory allocation of the VM. |
| `vGPUs` _[VirtualMachineHardwareVGPUStatus](#virtualmachinehardwarevgpustatus) array_ | VGPUs describes the observed vGPUs used by this VM. |

### VirtualMachineHardwareVGPUStatus





_Appears in:_
- [VirtualMachineHardwareStatus](#virtualmachinehardwarestatus)

| Field | Description |
| --- | --- |
| `type` _[VirtualMachineVGPUType](#virtualmachinevgputype)_ | Type describes the observed type of the vGPU. |
| `profile` _string_ | Profile describes the observed profile used by the vGPU.

Please note, this is only applicable to Nvidia vGPUs. |
| `migrationType` _[VirtualMachineVGPUMigrationType](#virtualmachinevgpumigrationtype)_ | MigrationType describes the vGPU's observed vMotion support. |

### VirtualMachineImageCacheBlobStatus



VirtualMachineImageCacheBlobStatus describes the observed status of the cached
metadata of a blob-type library item.

_Appears in:_
- [VirtualMachineImageCacheStatus](#virtualmachineimagecachestatus)

| Field | Description |
| --- | --- |
| `configMapName` _string_ | ConfigMapName describes the name of the ConfigMap resource that contains
the blob item's metadata.json file. The data is located in the ConfigMap
key "value". |
| `providerVersion` _string_ | ProviderVersion describes the observed provider version at which the
metadata is cached.
The provider is Content Library, the version is the content version. |

### VirtualMachineImageCacheFileStatus





_Appears in:_
- [VirtualMachineImageCacheLocationStatus](#virtualmachineimagecachelocationstatus)

| Field | Description |
| --- | --- |
| `id` _string_ | ID describes the value used to locate the file.
The value of this field depends on the type of file:

- Type=Other                  -- The ID value describes a datastore path,
                                 ex. "[my-datastore-1] .contentlib-cache/1234/5678/my-disk-1.vmdk"
- Type=Disk, DiskType=Classic -- The ID value describes a datastore
                                 path.
- Type=Disk, DiskType=Managed -- The ID value describes a First Class
                                 Disk (FCD). |
| `type` _[VirtualMachineImageCacheFileType](#virtualmachineimagecachefiletype)_ | Type describes the type of file. |
| `name` _string_ | Name describes the original name of the file. |
| `diskType` _[VolumeType](#volumetype)_ | DiskType describes the type of disk.
This field is only non-empty when Type=Disk. |

### VirtualMachineImageCacheFileType

_Underlying type:_ `string`

VirtualMachineImageCacheFileType describes the types of files that may be
cached.

_Appears in:_
- [VirtualMachineImageCacheFileStatus](#virtualmachineimagecachefilestatus)


### VirtualMachineImageCacheLocationSpec





_Appears in:_
- [VirtualMachineImageCacheSpec](#virtualmachineimagecachespec)

| Field | Description |
| --- | --- |
| `datacenterID` _string_ | DatacenterID describes the ID of the datacenter to which the image should
be cached. |
| `profileID` _string_ | ProfileID describes the ID of the storage profile used to cache the
image.
Please note, this profile *must* include the datastore specified by the
datastoreID field. |
| `datastoreID` _string_ | DatastoreID describes the ID of the datastore to which the image should
be cached. |

### VirtualMachineImageCacheLocationStatus





_Appears in:_
- [VirtualMachineImageCacheStatus](#virtualmachineimagecachestatus)

| Field | Description |
| --- | --- |
| `datacenterID` _string_ | DatacenterID describes the ID of the datacenter where the image is
cached. |
| `datastoreID` _string_ | DatastoreID describes the ID of the datastore where the image is cached. |
| `profileID` _string_ | ProfileID describes the ID of the storage profile used to cache the
image. |
| `files` _[VirtualMachineImageCacheFileStatus](#virtualmachineimagecachefilestatus) array_ | Files describes the image's files cached on this datastore. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions describes any conditions associated with this cache location.

Generally this should just include the ReadyType condition. |

### VirtualMachineImageCacheOVFStatus





_Appears in:_
- [VirtualMachineImageCacheStatus](#virtualmachineimagecachestatus)

| Field | Description |
| --- | --- |
| `configMapName` _string_ | ConfigMapName describes the name of the ConfigMap resource that contains
the image's OVF envelope encoded as YAML. The data is located in the
ConfigMap key "value". |
| `providerVersion` _string_ | ProviderVersion describes the observed provider version at which the OVF
is cached.
The provider is Content Library, the version is the content version. |

### VirtualMachineImageCacheSpec



VirtualMachineImageCacheSpec defines the desired state of
VirtualMachineImageCache.

_Appears in:_
- [VirtualMachineImageCache](#virtualmachineimagecache)

| Field | Description |
| --- | --- |
| `providerID` _string_ | ProviderID describes the ID of the provider item to which the image
corresponds.
If the provider is Content Library, the ID refers to a Content Library
item. |
| `providerVersion` _string_ | ProviderVersion describes the version of the provider item to which the
image corresponds.
The provider is Content Library, the version is the content version. |
| `locations` _[VirtualMachineImageCacheLocationSpec](#virtualmachineimagecachelocationspec) array_ | Locations describes the locations where the image should be cached. |

### VirtualMachineImageCacheStatus



VirtualMachineImageCacheStatus defines the observed state of
VirtualMachineImageCache.

_Appears in:_
- [VirtualMachineImageCache](#virtualmachineimagecache)

| Field | Description |
| --- | --- |
| `locations` _[VirtualMachineImageCacheLocationStatus](#virtualmachineimagecachelocationstatus) array_ | Locations describe the observed locations where the image is cached. |
| `ovf` _[VirtualMachineImageCacheOVFStatus](#virtualmachineimagecacheovfstatus)_ | OVF describes the observed status of the cached OVF content. |
| `blob` _[VirtualMachineImageCacheBlobStatus](#virtualmachineimagecacheblobstatus)_ | Blob describes the observed status of the cached metadata of a blob-type
library item. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions describes any conditions associated with this cached image.

Generally this should just include the ReadyType condition, which will
only be True if all of the cached locations also have True ReadyType
condition. |

### VirtualMachineImageDiskInfo



VirtualMachineImageDiskInfo describes information about any disks associated with
this image.

_Appears in:_
- [VirtualMachineImageStatus](#virtualmachineimagestatus)

| Field | Description |
| --- | --- |
| `name` _string_ | Name is the unique identifier for the virtual disk. |
| `limit` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Limit is the total virtual disk capacity. |
| `requested` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Requested is the minimum storage requirements for the virtual disk. |
| `controllerType` _[VirtualControllerType](#virtualcontrollertype)_ | ControllerType describes the type of controller to which this disk is
attached. |
| `controllerBusNumber` _integer_ | ControllerBusNumber describes bus number of the controller to which this
disk is attached. |
| `unitNumber` _integer_ | UnitNumber describes the unit number for this disk. |

### VirtualMachineImageOSInfo



VirtualMachineImageOSInfo describes the image's guest operating system.

_Appears in:_
- [VirtualMachineImageStatus](#virtualmachineimagestatus)

| Field | Description |
| --- | --- |
| `id` _string_ | ID describes the operating system ID.

This value is also added to the image resource's labels as
VirtualMachineImageOSIDLabel. |
| `type` _string_ | Type describes the operating system type.

This value is also added to the image resource's labels as
VirtualMachineImageOSTypeLabel. |
| `version` _string_ | Version describes the operating system version.

This value is also added to the image resource's labels as
VirtualMachineImageOSVersionLabel. |

### VirtualMachineImageProductInfo



VirtualMachineImageProductInfo describes product information for an image.

_Appears in:_
- [VirtualMachineImageStatus](#virtualmachineimagestatus)

| Field | Description |
| --- | --- |
| `product` _string_ | Product is a general descriptor for the image. |
| `vendor` _string_ | Vendor describes the organization/user that produced the image. |
| `version` _string_ | Version describes the short-form version of the image. |
| `fullVersion` _string_ | FullVersion describes the long-form version of the image. |

### VirtualMachineImageRef





_Appears in:_
- [VirtualMachineCdromSpec](#virtualmachinecdromspec)
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `kind` _string_ | Kind describes the type of image, either a namespace-scoped
VirtualMachineImage or cluster-scoped ClusterVirtualMachineImage. |
| `name` _string_ | Name refers to the name of a VirtualMachineImage resource in the same
namespace as this VM or a cluster-scoped ClusterVirtualMachineImage. |

### VirtualMachineImageSpec



VirtualMachineImageSpec defines the desired state of VirtualMachineImage.

_Appears in:_
- [ClusterVirtualMachineImage](#clustervirtualmachineimage)
- [VirtualMachineImage](#virtualmachineimage)

| Field | Description |
| --- | --- |
| `providerRef` _[LocalObjectRef](#localobjectref)_ | ProviderRef is a reference to the resource that contains the source of
this image's information. |

### VirtualMachineImageStatus



VirtualMachineImageStatus defines the observed state of VirtualMachineImage.

_Appears in:_
- [ClusterVirtualMachineImage](#clustervirtualmachineimage)
- [VirtualMachineImage](#virtualmachineimage)

| Field | Description |
| --- | --- |
| `name` _string_ | Name describes the display name of this image. |
| `capabilities` _string array_ | Capabilities describes the image's observed capabilities.

The capabilities are discerned when VM Operator reconciles an image.
If the source of an image is an OVF in Content Library, then the
capabilities are parsed from the OVF property
capabilities.image.vmoperator.vmware.com as a comma-separated list of
values. Well-known capabilities include:

* cloud-init
* nvidia-gpu
* sriov-net

Every capability is also added to the resource's labels as
VirtualMachineImageCapabilityLabel + Value. For example, if the
capability is "cloud-init" then the following label will be added to the
resource: capability.image.vmoperator.vmware.com/cloud-init. |
| `firmware` _string_ | Firmware describe the firmware type used by this image, ex. BIOS, EFI. |
| `hardwareVersion` _integer_ | HardwareVersion describes the observed hardware version of this image. |
| `osInfo` _[VirtualMachineImageOSInfo](#virtualmachineimageosinfo)_ | OSInfo describes the observed operating system information for this
image.

The OS information is also added to the image resource's labels. Please
refer to VirtualMachineImageOSInfo for more information. |
| `ovfProperties` _[OVFProperty](#ovfproperty) array_ | OVFProperties describes the observed user configurable OVF properties defined for this
image. |
| `vmwareSystemProperties` _KeyValuePair array_ | VMwareSystemProperties describes the observed VMware system properties defined for
this image. |
| `productInfo` _[VirtualMachineImageProductInfo](#virtualmachineimageproductinfo)_ | ProductInfo describes the observed product information for this image. |
| `disks` _[VirtualMachineImageDiskInfo](#virtualmachineimagediskinfo) array_ | Disks describes the observed disk information for this image. |
| `providerContentVersion` _string_ | ProviderContentVersion describes the content version from the provider item
that this image corresponds to. If the provider of this image is a Content
Library, this will be the version of the corresponding Content Library item. |
| `providerItemID` _string_ | ProviderItemID describes the ID of the provider item that this image corresponds to.
If the provider of this image is a Content Library, this ID will be that of the
corresponding Content Library item. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions describes the observed conditions for this image. |
| `type` _string_ | Type describes the content library item type (OVF, ISO, or VM) of the
image. |

### VirtualMachineLatencySensitivityLevel

_Underlying type:_ `string`

VirtualMachineLatencySensitivityLevel defines the vSphere CPU scheduler
latency sensitivity level for a VirtualMachine.

_Appears in:_
- [VirtualMachineCPUAdvancedSpec](#virtualmachinecpuadvancedspec)


### VirtualMachineMemoryAdvancedSpec



VirtualMachineMemoryAdvancedSpec describes advanced memory configuration
for a VirtualMachine.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `hotAddEnabled` _boolean_ | HotAddEnabled allows memory to be added to the VM while it is powered
on (memory hot-add). Maps to ConfigSpec.MemoryHotAddEnabled.
Requires hardware version vmx-7 or later.
Requires power-off to apply. |
| `reservationLockedToMax` _boolean_ | ReservationLockedToMax pins the host memory reservation to the full
guest-visible memory size. Required for SR-IOV workloads, which need
full guest RAM pinned on the host.
Maps to ConfigSpec.MemoryReservationLockedToMax.
Can be reconfigured while the VM is powered on. |

### VirtualMachineMemoryAllocationStatus



VirtualMachineMemoryAllocationStatus describes the observed memory configuration of the VM.
Despite "Allocation" in the type name (a historical reference to the resource reservation
and limit fields), this struct covers the full observed memory configuration as surfaced
in the VM's status under status.hardware.memory.

_Appears in:_
- [VirtualMachineHardwareStatus](#virtualmachinehardwarestatus)

| Field | Description |
| --- | --- |
| `total` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Total describes the observed amount of configured memory. |
| `reservation` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Reservation describes the observed memory reservation. |
| `limit` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Limit describes the observed memory limit. A nil value indicates no
limit is set (unlimited). Maps to MemoryAllocation.Limit. |
| `reservationLockedToMax` _boolean_ | ReservationLockedToMax describes whether the memory reservation is
observed as locked to the VM's memory size.
Maps to VirtualMachineConfigInfo.memoryReservationLockedToMax. |
| `hotAddEnabled` _boolean_ | HotAddEnabled describes whether memory hot-add is observed as enabled.
Maps to VirtualMachineConfigInfo.memoryHotAddEnabled. |

### VirtualMachineNetworkConfigDHCPOptionsStatus



VirtualMachineNetworkConfigDHCPOptionsStatus describes the configured
DHCP options.

_Appears in:_
- [VirtualMachineNetworkConfigDHCPStatus](#virtualmachinenetworkconfigdhcpstatus)

| Field | Description |
| --- | --- |
| `enabled` _boolean_ | Enabled describes whether DHCP is enabled. |

### VirtualMachineNetworkConfigDHCPStatus



VirtualMachineNetworkConfigDHCPStatus describes the configured state of the
system-wide DHCP settings for IP4 and IP6.

_Appears in:_
- [VirtualMachineNetworkConfigInterfaceIPStatus](#virtualmachinenetworkconfiginterfaceipstatus)

| Field | Description |
| --- | --- |
| `ip4` _[VirtualMachineNetworkConfigDHCPOptionsStatus](#virtualmachinenetworkconfigdhcpoptionsstatus)_ | IP4 describes the configured state of the IP4 DHCP settings. |
| `ip6` _[VirtualMachineNetworkConfigDHCPOptionsStatus](#virtualmachinenetworkconfigdhcpoptionsstatus)_ | IP6 describes the configured state of the IP6 DHCP settings. |

### VirtualMachineNetworkConfigDNSStatus



VirtualMachineNetworkConfigDNSStatus describes the configured state of the
RFC 1034 client-side DNS settings.

_Appears in:_
- [VirtualMachineNetworkConfigInterfaceStatus](#virtualmachinenetworkconfiginterfacestatus)
- [VirtualMachineNetworkConfigStatus](#virtualmachinenetworkconfigstatus)

| Field | Description |
| --- | --- |
| `hostName` _string_ | HostName is the host name portion of the DNS name. For example,
the "my-vm" part of "my-vm.domain.local". |
| `domainName` _string_ | DomainName is the domain name portion of the DNS name. For example,
the "domain.local" part of "my-vm.domain.local". |
| `nameservers` _string array_ | Nameservers is a list of the IP addresses for the DNS servers to use.

IP4 addresses are specified using dotted decimal notation. For example,
"192.0.2.1".

IP6 addresses are 128-bit addresses represented as eight fields of up to
four hexadecimal digits. A colon separates each field (:). For example,
2001:DB8:101::230:6eff:fe04:d9ff. The address can also consist of the
symbol '::' to represent multiple 16-bit groups of contiguous 0's only
once in an address as described in RFC 2373. |
| `searchDomains` _string array_ | SearchDomains is a list of domains in which to search for hosts, in the
order of preference. |

### VirtualMachineNetworkConfigInterfaceIPStatus



VirtualMachineNetworkConfigInterfaceIPStatus describes the configured state
of a VM's network interface's IP configuration.

_Appears in:_
- [VirtualMachineNetworkConfigInterfaceStatus](#virtualmachinenetworkconfiginterfacestatus)

| Field | Description |
| --- | --- |
| `dhcp` _[VirtualMachineNetworkConfigDHCPStatus](#virtualmachinenetworkconfigdhcpstatus)_ | DHCP describes the interface's configured DHCP options. |
| `addresses` _string array_ | Addresses describes configured IP addresses for this interface.
Addresses include the network's prefix length, ex. 192.168.0.0/24 or
2001:DB8:101::230:6eff:fe04:d9ff::/64. |
| `gateway4` _string_ | Gateway4 describes the interface's configured, default, IP4 gateway.

Please note the IP address include the network prefix length, ex.
192.168.0.1/24. |
| `gateway6` _string_ | Gateway6 describes the interface's configured, default, IP6 gateway.

Please note the IP address includes the network prefix length, ex.
2001:db8:101::1/64. |

### VirtualMachineNetworkConfigInterfaceStatus



VirtualMachineNetworkConfigInterfaceStatus describes the configured state of
network interface.

_Appears in:_
- [VirtualMachineNetworkConfigStatus](#virtualmachinenetworkconfigstatus)

| Field | Description |
| --- | --- |
| `name` _string_ | Name describes the corresponding network interface with the same name
in the VM's desired network interface list.

Please note this name is not necessarily related to the name of the
device as it is surfaced inside of the guest. |
| `ip` _[VirtualMachineNetworkConfigInterfaceIPStatus](#virtualmachinenetworkconfiginterfaceipstatus)_ | IP describes the interface's configured IP information. |
| `dns` _[VirtualMachineNetworkConfigDNSStatus](#virtualmachinenetworkconfigdnsstatus)_ | DNS describes the interface's configured DNS information. |

### VirtualMachineNetworkConfigStatus





_Appears in:_
- [VirtualMachineNetworkStatus](#virtualmachinenetworkstatus)

| Field | Description |
| --- | --- |
| `interfaces` _[VirtualMachineNetworkConfigInterfaceStatus](#virtualmachinenetworkconfiginterfacestatus) array_ | Interfaces describes the configured state of the network interfaces. |
| `dns` _[VirtualMachineNetworkConfigDNSStatus](#virtualmachinenetworkconfigdnsstatus)_ | DNS describes the configured state of client-side DNS. |

### VirtualMachineNetworkDHCPOptionsStatus



VirtualMachineNetworkDHCPOptionsStatus describes the observed state of
DHCP options.

_Appears in:_
- [VirtualMachineNetworkDHCPStatus](#virtualmachinenetworkdhcpstatus)

| Field | Description |
| --- | --- |
| `config` _KeyValuePair array_ | Config describes platform-dependent settings for the DHCP client.

The key part is a unique number while the value part is the platform
specific configuration command. For example on Linux and BSD systems
using the file dhclient.conf output would be reported at system scope:
key='1', value='timeout 60;' key='2', value='reboot 10;'. The output
reported per interface would be:
key='1', value='prepend domain-name-servers 192.0.2.1;'
key='2', value='require subnet-mask, domain-name-servers;'. |
| `enabled` _boolean_ | Enabled reports the status of the DHCP client services. |

### VirtualMachineNetworkDHCPStatus



VirtualMachineNetworkDHCPStatus describes the observed state of the
client-side, system-wide DHCP settings for IP4 and IP6.

_Appears in:_
- [VirtualMachineNetworkIPStackStatus](#virtualmachinenetworkipstackstatus)
- [VirtualMachineNetworkInterfaceIPStatus](#virtualmachinenetworkinterfaceipstatus)

| Field | Description |
| --- | --- |
| `ip4` _[VirtualMachineNetworkDHCPOptionsStatus](#virtualmachinenetworkdhcpoptionsstatus)_ | IP4 describes the observed state of the IP4 DHCP client settings. |
| `ip6` _[VirtualMachineNetworkDHCPOptionsStatus](#virtualmachinenetworkdhcpoptionsstatus)_ | IP6 describes the observed state of the IP6 DHCP client settings. |

### VirtualMachineNetworkDNSStatus



VirtualMachineNetworkDNSStatus describes the observed state of the guest's
RFC 1034 client-side DNS settings.

_Appears in:_
- [VirtualMachineNetworkIPStackStatus](#virtualmachinenetworkipstackstatus)
- [VirtualMachineNetworkInterfaceStatus](#virtualmachinenetworkinterfacestatus)

| Field | Description |
| --- | --- |
| `dhcp` _boolean_ | DHCP indicates whether or not dynamic host control protocol (DHCP) was
used to configure DNS configuration. |
| `hostName` _string_ | HostName is the host name portion of the DNS name. For example,
the "my-vm" part of "my-vm.domain.local". |
| `domainName` _string_ | DomainName is the domain name portion of the DNS name. For example,
the "domain.local" part of "my-vm.domain.local". |
| `nameservers` _string array_ | Nameservers is a list of the IP addresses for the DNS servers to use.

IP4 addresses are specified using dotted decimal notation. For example,
"192.0.2.1".

IP6 addresses are 128-bit addresses represented as eight fields of up to
four hexadecimal digits. A colon separates each field (:). For example,
2001:DB8:101::230:6eff:fe04:d9ff. The address can also consist of the
symbol '::' to represent multiple 16-bit groups of contiguous 0's only
once in an address as described in RFC 2373. |
| `searchDomains` _string array_ | SearchDomains is a list of domains in which to search for hosts, in the
order of preference. |

### VirtualMachineNetworkIPRouteGatewayStatus



VirtualMachineNetworkIPRouteGatewayStatus describes the observed state of
a guest network's IP route's next hop gateway.

_Appears in:_
- [VirtualMachineNetworkIPRouteStatus](#virtualmachinenetworkiproutestatus)

| Field | Description |
| --- | --- |
| `device` _string_ | Device is the name of the device in the guest for which this gateway
applies. |
| `address` _string_ | Address is the IP4 or IP6 address of the gateway. |

### VirtualMachineNetworkIPRouteStatus



VirtualMachineNetworkIPRouteStatus describes the observed state of a
guest network's IP routes.

_Appears in:_
- [VirtualMachineNetworkIPStackStatus](#virtualmachinenetworkipstackstatus)
- [VirtualMachineNetworkRouteStatus](#virtualmachinenetworkroutestatus)

| Field | Description |
| --- | --- |
| `gateway` _[VirtualMachineNetworkIPRouteGatewayStatus](#virtualmachinenetworkiproutegatewaystatus)_ | Gateway describes where to send the packets to next. |
| `networkAddress` _string_ | NetworkAddress is the IP4 or IP6 address of the destination network.

Addresses include the network's prefix length, ex. 192.168.0.0/24 or
2001:DB8:101::230:6eff:fe04:d9ff::/64.

IP6 addresses are 128-bit addresses represented as eight fields of up to
four hexadecimal digits. A colon separates each field (:). For example,
2001:DB8:101::230:6eff:fe04:d9ff. The address can also consist of symbol
'::' to represent multiple 16-bit groups of contiguous 0's only once in
an address as described in RFC 2373. |

### VirtualMachineNetworkIPStackStatus



VirtualMachineNetworkIPStackStatus describes the observed state of a
VM's IP stack.

_Appears in:_
- [VirtualMachineNetworkStatus](#virtualmachinenetworkstatus)

| Field | Description |
| --- | --- |
| `dhcp` _[VirtualMachineNetworkDHCPStatus](#virtualmachinenetworkdhcpstatus)_ | DHCP describes the VM's observed, client-side, system-wide DHCP options. |
| `dns` _[VirtualMachineNetworkDNSStatus](#virtualmachinenetworkdnsstatus)_ | DNS describes the VM's observed, client-side DNS configuration. |
| `ipRoutes` _[VirtualMachineNetworkIPRouteStatus](#virtualmachinenetworkiproutestatus) array_ | IPRoutes contain the VM's routing tables for all address families. |
| `kernelConfig` _KeyValuePair array_ | KernelConfig describes the observed state of the VM's kernel IP
configuration settings.

The key part contains a unique number while the value part contains the
'key=value' as provided by the underlying provider. For example, on
Linux and/or BSD, the systcl -a output would be reported as:
key='5', value='net.ipv4.tcp_keepalive_time = 7200'. |

### VirtualMachineNetworkInterfaceIPAddrStatus



VirtualMachineNetworkInterfaceIPAddrStatus describes information about a
specific IP address.

_Appears in:_
- [VirtualMachineNetworkInterfaceIPStatus](#virtualmachinenetworkinterfaceipstatus)

| Field | Description |
| --- | --- |
| `address` _string_ | Address is an IP4 or IP6 address and their network prefix length.

An IP4 address is specified using dotted decimal notation. For example,
"192.0.2.1".

IP6 addresses are 128-bit addresses represented as eight fields of up to
four hexadecimal digits. A colon separates each field (:). For example,
2001:DB8:101::230:6eff:fe04:d9ff. The address can also consist of the
symbol '::' to represent multiple 16-bit groups of contiguous 0's only
once in an address as described in RFC 2373. |
| `lifetime` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#time-v1-meta)_ | Lifetime describes when this address will expire. |
| `origin` _string_ | Origin describes how this address was configured. |
| `state` _string_ | State describes the state of this IP address. |

### VirtualMachineNetworkInterfaceIPStatus



VirtualMachineNetworkInterfaceIPStatus describes the observed state of a
VM's network interface's IP configuration.

_Appears in:_
- [VirtualMachineNetworkInterfaceStatus](#virtualmachinenetworkinterfacestatus)

| Field | Description |
| --- | --- |
| `autoConfigurationEnabled` _boolean_ | AutoConfigurationEnabled describes whether or not ICMPv6 router
solicitation requests are enabled or disabled from a given interface.

These requests acquire an IP6 address and default gateway route from
zero-to-many routers on the connected network.

If not set then ICMPv6 is not available on this VM. |
| `dhcp` _[VirtualMachineNetworkDHCPStatus](#virtualmachinenetworkdhcpstatus)_ | DHCP describes the VM's observed, client-side, interface-specific DHCP
options. |
| `addresses` _[VirtualMachineNetworkInterfaceIPAddrStatus](#virtualmachinenetworkinterfaceipaddrstatus) array_ | Addresses describes observed IP addresses for this interface. |
| `macAddr` _string_ | MACAddr describes the observed MAC address for this interface. |

### VirtualMachineNetworkInterfaceSpec



VirtualMachineNetworkInterfaceSpec describes the desired state of a VM's
network interface.

_Appears in:_
- [VirtualMachineNetworkSpec](#virtualmachinenetworkspec)

| Field | Description |
| --- | --- |
| `name` _string_ | Name describes the unique name of this network interface, used to
distinguish it from other network interfaces attached to this VM.

When the bootstrap provider is Cloud-Init and GuestDeviceName is not
specified, the device inside the guest will be renamed to this value.
Please note it is up to the user to ensure the provided name does not
conflict with any other devices inside the guest, ex. dvd, cdrom, sda, etc. |
| `type` _[VirtualMachineNetworkInterfaceType](#virtualmachinenetworkinterfacetype)_ | Type is the NIC device model: VMXNet3, SRIOV, E1000, E1000e, VMXNet2 or
PCNet32. When vmxnet3 is set, type must also be set, to VMXNet3.
If unset, VMXNet3 is used for new network interfaces. |
| `vnumaNodeID` _integer_ | VNUMANodeID assigns this interface to a specific virtual NUMA node.
The value is 0 or greater and identifies a virtual NUMA node of the VM's
CPU topology.
Co-locating a NIC with the vCPUs that process its traffic reduces
cross-NUMA memory latency for latency-sensitive workloads.
Requires EFI firmware, because legacy BIOS does not support device
assignment, and virtual hardware version 20 or later.
Cannot be changed while the VM is powered on.
If unset, the interface is not assigned to a specific virtual NUMA node. |
| `vmxnet3` _[VirtualMachineNetworkInterfaceVMXNet3Spec](#virtualmachinenetworkinterfacevmxnet3spec)_ | VMXNet3 contains configuration options specific to VMXNet3 interfaces.
When this field is set, type must also be set, to VMXNet3.
If unset, no VMXNet3-specific tuning is applied to the interface. |
| `network` _[PartialObjectRef](#partialobjectref)_ | Network is the name of the network resource to which this interface is
connected.

If no network is provided, then this interface will be connected to the
Namespace's default network. |
| `externalRef` _[LocalObjectRef](#localobjectref)_ | ExternalRef identifies a pre-created network interface in the VM namespace.
VM Operator uses the resource without taking lifecycle ownership.
ExternalRef is mutually exclusive with Network and MACAddr. |
| `guestDeviceName` _string_ | GuestDeviceName is used to rename the device inside the guest when the
bootstrap provider is Cloud-Init. Please note it is up to the user to
ensure the provided device name does not conflict with any other devices
inside the guest, ex. dvd, cdrom, sda, etc. |
| `macAddr` _string_ | MACAddr is the optional MAC address of this interface.

If no MAC address is provided, one will be generated by either the network
provider or vCenter.

Please note this field is only supported when the Network API Group is
crd.nsx.vmware.com. |
| `portSettingName` _string_ | PortSettingName is the name of the SubnetPortSetting, in the VM's
namespace, that is applied to the VPC SubnetPort backing this interface.
The value is set as the SubnetPort's spec.portSettingName.

When this field is unset, the SubnetPort's spec.portSettingName is also
unset, which selects the default port setting. Removing the field from
an interface therefore reverts the interface to the default.

Please note this field is only supported when the Network API Group is
crd.nsx.vmware.com and the Network Kind is Subnet. It is not supported
for a SubnetSet, which includes the default network used when Network
is not specified. It is mutually exclusive with ExternalRef, since an
externally owned SubnetPort is not modified by VM Operator. |
| `addresses` _string array_ | Addresses is an optional list of IP4 or IP6 addresses to assign to this
interface.

Please note this field is only supported if the connected network
supports manual IP allocation.

Please note IP4 and IP6 addresses must include the network prefix length,
ex. 192.168.0.10/24 or 2001:db8:101::a/64.

Please note this field may not contain IP4 addresses if DHCP4 is set
to true or IP6 addresses if DHCP6 is set to true. |
| `dhcp4` _boolean_ | DHCP4 controls IPv4 DHCP for this interface.

When set to true, the interface requests an IPv4 address via DHCP.
When set to false, DHCP for IPv4 is explicitly disabled; the interface
relies on static allocation.
When omitted, the network provider determines the allocation method
from subnet configuration.

Please note this field is only supported if the network connection
supports DHCP.

When true, Addresses must not contain IP4 addresses and Gateway4 must be
omitted. When the bootstrap provider is CloudInit, Gateway4 may instead be
set to "None" to ignore routes supplied by DHCPv4 while still obtaining an
IPv4 address. |
| `dhcp6` _boolean_ | DHCP6 controls DHCPv6 for this interface.

When set to true, the interface requests an IPv6 address via DHCPv6.
When set to false, DHCPv6 is explicitly disabled; the interface relies
on static allocation.
When omitted, the network provider determines the allocation method
from subnet configuration.

Please note this field is only supported if the network connection
supports DHCP.

When true, Addresses must not contain IP6 addresses and Gateway6 must be
omitted. When the bootstrap provider is CloudInit, Gateway6 may instead be
set to "None" to ignore routes supplied by DHCPv6 while still obtaining an
IPv6 address. |
| `gateway4` _string_ | Gateway4 is the default, IP4 gateway for this interface.

If omitted, the gateway from the network provider is used. Set to an
IPv4 address to override that gateway, or to "None" to ignore it.

When the bootstrap provider is CloudInit, "None" also ignores all routes
supplied by DHCPv4, including the default route. DHCPv4 address allocation
is unaffected, and static routes in Routes are still applied.

If both DHCPv4 and DHCPv6 are enabled on this interface, either
explicitly or by the network provider, CloudInit ignores DHCP routes
only when Gateway4 and Gateway6 are both "None". When DHCP4 and DHCP6
are both explicitly true, setting only one of them to "None" is
rejected.

Setting a gateway address requires a network that supports manual IP
allocation and cannot be combined with DHCP4 set to true. When the
bootstrap provider is not CloudInit, these restrictions also apply to
"None". |
| `gateway6` _string_ | Gateway6 is the primary IP6 gateway for this interface.

If omitted, the gateway from the network provider is used. Set to an
IPv6 address to override that gateway, or to "None" to ignore it.

When the bootstrap provider is CloudInit, "None" also ignores all routes
supplied by DHCPv6. DHCPv6 address allocation is unaffected, and static
routes in Routes are still applied. Routes learned from IPv6 router
advertisements are unaffected.

If both DHCPv4 and DHCPv6 are enabled on this interface, either
explicitly or by the network provider, CloudInit ignores DHCP routes
only when Gateway4 and Gateway6 are both "None". When DHCP4 and DHCP6
are both explicitly true, setting only one of them to "None" is
rejected.

Setting a gateway address requires a network that supports manual IP
allocation and cannot be combined with DHCP6 set to true. When the
bootstrap provider is not CloudInit, these restrictions also apply to
"None". |
| `mtu` _integer_ | MTU is the Maximum Transmission Unit size in bytes.

Please note this feature is available only with the following bootstrap
providers: CloudInit. |
| `nameservers` _string array_ | Nameservers is a list of IP4 and/or IP6 addresses used as DNS
nameservers.

Please note this feature is available only with the following bootstrap
providers: CloudInit and Sysprep.

When using CloudInit and UseGlobalNameserversAsDefault is either unset or
true, if nameservers is not provided, the global nameservers will be used
instead.

Please note that Linux allows only three nameservers
(https://linux.die.net/man/5/resolv.conf). |
| `routes` _[VirtualMachineNetworkRouteSpec](#virtualmachinenetworkroutespec) array_ | Routes is a list of optional, static routes.

Please note this feature is available only with the following bootstrap
providers: CloudInit.

These routes are applied in addition to routes supplied by DHCP. To
ignore DHCP routes, set Gateway4 or Gateway6 to "None" for that address
family. Static routes in this list are still applied in that case. |
| `searchDomains` _string array_ | SearchDomains is a list of search domains used when resolving IP
addresses with DNS.

Please note this feature is available only with the following bootstrap
providers: CloudInit.

When using CloudInit and UseGlobalSearchDomainsAsDefault is either unset
or true, if search domains is not provided, the global search domains
will be used instead. |
| `unitNumber` _integer_ | UnitNumber is the slot on the virtual PCI bus for this network
interface. Values 7-16 are valid: the virtual PCI bus is shared with
other devices (video card, controllers, etc.) that occupy the lower
slots, and non-SRIOV ethernet cards are allocated units 7-16.

Once set, this value is this interface's identifier for its underlying
vSphere hardware device -- not merely a slot a device happens to occupy.

This field may be left unset, including when the VM is created. An
interface created without a unit number receives one from vSphere when
its device is created, and that value is recorded into this field once
the VM has been reconciled. From that point on, an interface added to
this VM without a unit number is assigned the next available one when
the request is admitted.

This value must be unique among all network interfaces attached to
this VM. The admission webhook rejects requests where two interfaces
share the same unit number or where the value is outside the valid
range.

Changing this field on an existing interface is a hardware replacement,
not a relocation: the interface's current device (if no other interface
claims it) is removed, and a new device is created at the
newly-requested slot on the VM's next reconcile. The new device has a
new identity -- a new key, and, for an automatically assigned MAC
address, a new MAC address (and therefore possibly a new DHCP-assigned
IP) -- and the change does not take effect while the VM stays powered
on.

Note that once this field is set, other changes to the interface --
such as re-pointing it at a different network -- are likewise applied
by replacing the device at this unit number rather than by modifying
it in place, and so carry the same new-key/new-MAC caveat. |
| `advancedProperties` _KeyValuePair array_ | AdvancedProperties is a fallback for device-specific VMX properties not
yet exposed as first-class fields. Each key is the bare property name
without the ethernetX. prefix; the device index is injected at runtime
based on the vSphere device key.

The admission webhook rejects keys that duplicate a first-class field
above (e.g. "ctxPerDev" is rejected because VMXNet3.CtxPerDev exists). |
| `ipamModes` _[IPFamily](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#ipfamily-v1-core) array_ | IPAMModes requests which IP address families (IPv4 and/or IPv6) the network
provider allocates for this interface. Allowed values are IPv4 and IPv6.
Each family appears at most once; duplicate values are rejected by the API
server; order does not change meaning—[IPv4, IPv6] and [IPv6, IPv4] are the
same dual-stack request.

When unset, the provider's default applies for which families are allocated.
When set, the controller forwards the requested families to the provider for this interface.

IPAMModes is immutable for this network interface once the interface is
created, including the transition from unset to set or set to unset.
There is no supported way to convert an interface between single-stack
and dual-stack, or between IPv4-only and IPv6-only, after creation.
Removing this interface entry and adding a new one with the same name
but different IPAMModes is not a supported way to work around this
restriction; it deletes and recreates the underlying network interface. |

### VirtualMachineNetworkInterfaceStatus



VirtualMachineNetworkInterfaceStatus describes the observed state of a
VM's network interface.

_Appears in:_
- [VirtualMachineNetworkStatus](#virtualmachinenetworkstatus)

| Field | Description |
| --- | --- |
| `name` _string_ | Name describes the corresponding network interface with the same name
in the VM's desired network interface list. If unset, then there is no
corresponding entry for this interface.

Please note this name is not necessarily related to the name of the
device as it is surfaced inside of the guest. |
| `deviceKey` _integer_ | DeviceKey describes the unique hardware device key of this network
interface. |
| `unitNumber` _integer_ | UnitNumber describes the observed PCI unit number of this network
interface's virtual device, as reported by vSphere. This is an
informational counterpart to the interface's unitNumber field in the
VM's desired network interface list, and reflects the slot actually
observed in vSphere even when it differs from the spec value.

Please note this field only appears for interfaces reported by VMware
Tools in guest info; a VM without Tools running has no interface status
entries at all. |
| `ip` _[VirtualMachineNetworkInterfaceIPStatus](#virtualmachinenetworkinterfaceipstatus)_ | IP describes the observed state of the interface's IP configuration. |
| `dns` _[VirtualMachineNetworkDNSStatus](#virtualmachinenetworkdnsstatus)_ | DNS describes the observed state of the interface's DNS configuration. |
| `vnumaNodeID` _integer_ | VNUMANodeID reflects the observed virtual NUMA node assignment for this
interface. Unset if the interface has no NUMA node affinity configured. |
| `vmxnet3` _[VirtualMachineNetworkInterfaceVMXNet3Status](#virtualmachinenetworkinterfacevmxnet3status)_ | VMXNet3 reflects the observed VMXNet3-specific device properties for
this interface. Unset if the interface is not a VMXNet3 adapter. |

### VirtualMachineNetworkInterfaceTemplate



VirtualMachineNetworkInterfaceTemplate holds the type, virtual NUMA node
and tuning settings of a network interface.

_Appears in:_
- [NetworkInterfaceListPolicy](#networkinterfacelistpolicy)
- [VirtualMachineNetworkInterfaceSpec](#virtualmachinenetworkinterfacespec)

| Field | Description |
| --- | --- |
| `type` _[VirtualMachineNetworkInterfaceType](#virtualmachinenetworkinterfacetype)_ | Type is the NIC device model: VMXNet3, SRIOV, E1000, E1000e, VMXNet2 or
PCNet32. When vmxnet3 is set, type must also be set, to VMXNet3.
If unset, VMXNet3 is used for new network interfaces. |
| `vnumaNodeID` _integer_ | VNUMANodeID assigns this interface to a specific virtual NUMA node.
The value is 0 or greater and identifies a virtual NUMA node of the VM's
CPU topology.
Co-locating a NIC with the vCPUs that process its traffic reduces
cross-NUMA memory latency for latency-sensitive workloads.
Requires EFI firmware, because legacy BIOS does not support device
assignment, and virtual hardware version 20 or later.
Cannot be changed while the VM is powered on.
If unset, the interface is not assigned to a specific virtual NUMA node. |
| `vmxnet3` _[VirtualMachineNetworkInterfaceVMXNet3Spec](#virtualmachinenetworkinterfacevmxnet3spec)_ | VMXNet3 contains configuration options specific to VMXNet3 interfaces.
When this field is set, type must also be set, to VMXNet3.
If unset, no VMXNet3-specific tuning is applied to the interface. |

### VirtualMachineNetworkInterfaceType

_Underlying type:_ `string`

VirtualMachineNetworkInterfaceType specifies the NIC device type.

Its values are NIC device models.

_Appears in:_
- [VirtualMachineNetworkInterfaceSpec](#virtualmachinenetworkinterfacespec)
- [VirtualMachineNetworkInterfaceTemplate](#virtualmachinenetworkinterfacetemplate)


### VirtualMachineNetworkInterfaceVMXNet3Spec



VirtualMachineNetworkInterfaceVMXNet3Spec contains tuning options specific to
VMXNet3 network interfaces.

These fields are only valid when the interface Type is VMXNet3.

_Appears in:_
- [VirtualMachineNetworkInterfaceSpec](#virtualmachinenetworkinterfacespec)
- [VirtualMachineNetworkInterfaceTemplate](#virtualmachinenetworkinterfacetemplate)

| Field | Description |
| --- | --- |
| `uptv2Enabled` _boolean_ | UPTv2Enabled enables UPT v2 (Uniform Passthrough v2) for this interface.
UPT allows the guest to drive the physical NIC virtual function directly
via SR-IOV while preserving vMotion support by dynamically switching
between passthrough and emulation mode. UPTv1 is deprecated.

Requires virtual hardware version 20 or later, a SmartNIC with UPT
support, a full VM memory reservation, and a VMXNet3 v7 guest driver.

If unset, UPT v2 is disabled. |
| `ctxPerDev` _[TxContextThreadingMode](#txcontextthreadingmode)_ | CtxPerDev sets the TX context threading mode for this interface.
PerVM (default) gives one TX thread for the whole VM.
PerDevice gives one TX thread per vNIC.
PerQueue gives 2-8 TX threads per vNIC queue (scheduler-determined);
recommended for 100G workloads combined with pnicFeatures including ReceiveSideScaling.
One of PerDevice, PerVM or PerQueue, or a single digit from 1 to 9 for a
direct value.

If unset, vSphere uses its default, PerVM. |
| `rssOffloadEnabled` _boolean_ | RSSOffloadEnabled enables RSS (Receive Side Scaling) offload, allowing
the physical NIC to distribute incoming packets across multiple receive
queues using a hardware-computed hash. Reduces hypervisor CPU overhead
and improves multi-core utilization for high-throughput workloads.
Requires pNIC RSS support.

If unset, vSphere decides the effective value. |
| `udpRssEnabled` _[UDPRSSMode](#udprssmode)_ | UDPRSSEnabled extends RSS to UDP traffic. By default RSS only distributes
TCP flows. Enabling this also distributes UDP flows, improving throughput
for UDP-heavy workloads such as GTP-U tunnels, QUIC, or media streaming.

If unset, vSphere decides the effective value. |
| `pnicFeatures` _[PNICQueueFeature](#pnicqueuefeature) array_ | PNICFeatures lists physical NIC queue offload features to enable. The
primary use is including ReceiveSideScaling, which allows the vNIC to leverage physical
NIC RSS hardware queues. Typically set to ["ReceiveSideScaling"] alongside
ctxPerDev=PerQueue for maximum 100G throughput.
The list holds at most 16 unique items. Each is LargeReceiveOffload,
ReceiveSideScaling, or a string of at most 50 digits, not starting with
0, that gives a feature bit value directly. A direct value is meaningful
only as a power of 2 from 1 to 128.

If unset, no extra pNIC queue features are
enabled. |
| `coalescingScheme` _[CoalescingScheme](#coalescingscheme)_ | CoalescingScheme sets the interrupt coalescing scheme for this interface.
Use Disabled for latency-sensitive (LS=High) non-DPDK
workloads to minimise interrupt latency.
One of Disabled, Adapt, Static or RateBasedCoalescing. Other strings
shorter than 128 characters are accepted for forward compatibility.

If unset, vSphere decides the effective value. |
| `coalescingParams` _string_ | CoalescingParams sets the coalescing parameter when coalescingScheme is
RateBasedCoalescing or Static. It is shorter than 128 characters, and its
meaning depends on the scheme:
  - RateBasedCoalescing: a 32-bit unsigned integer, in interrupts per
    second (e.g. "4000")
  - Static: an integer packet queue limit (e.g. "64")
Ignored when coalescingScheme is Disabled or Adapt.

If unset, vSphere uses the default for the
coalescing scheme. |

### VirtualMachineNetworkInterfaceVMXNet3Status



VirtualMachineNetworkInterfaceVMXNet3Status describes observed VMXNet3 device
properties for a network interface.

_Appears in:_
- [VirtualMachineNetworkInterfaceStatus](#virtualmachinenetworkinterfacestatus)

| Field | Description |
| --- | --- |
| `uptv2Enabled` _boolean_ | UPTv2Enabled reflects the observed UPTv2 enablement config on this interface. |
| `uptv2Active` _boolean_ | UPTv2Active indicates whether UPTv2 (Uniform Pass-through v2) is active at
runtime. True means the NIC is operating in pass-through mode. False means
the NIC has network connectivity but UPTv2 is inactive (see UPTv2InactiveReasonVM
and UPTv2InactiveReasonOther for the reason). Unset if the NIC is not VMXNet3
or UPTv2Enabled is not true. Read from
VirtualMachineDeviceRuntimeInfoVirtualEthernetCardRuntimeState. |
| `uptv2InactiveReasonVm` _string array_ | UPTv2InactiveReasonVM lists reasons why UPTv2 is inactive that are related
to virtual machine state or configuration. Populated when UPTv2Active is false. |
| `uptv2InactiveReasonOther` _string array_ | UPTv2InactiveReasonOther lists reasons why UPTv2 is inactive that are not
related to virtual machine state or configuration. Populated when UPTv2Active is false. |

### VirtualMachineNetworkRouteSpec



VirtualMachineNetworkRouteSpec defines a static route for a guest.

_Appears in:_
- [VirtualMachineNetworkInterfaceSpec](#virtualmachinenetworkinterfacespec)

| Field | Description |
| --- | --- |
| `to` _string_ | To is either "default", or an IP4 or IP6 address. |
| `via` _string_ | Via is an IP4 or IP6 address. |
| `metric` _integer_ | Metric is the weight/priority of the route. |


### VirtualMachineNetworkSpec



VirtualMachineNetworkSpec defines a VM's desired network configuration.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `hostName` _string_ | HostName describes the value the guest uses as its host name. If omitted,
the name of the VM will be used.

Please note, this feature is available with the following bootstrap
providers: CloudInit, LinuxPrep, and Sysprep.

This field must adhere to the format specified in RFC-1034, Section 3.5
for DNS labels:

  * The total length is restricted to 63 characters or less.
  * The total length is restricted to 15 characters or less on Windows
    systems.
  * The value may begin with a digit per RFC-1123.
  * Underscores are not allowed.
  * Dashes are permitted, but not at the start or end of the value.
  * Symbol unicode points, such as emoji, are permitted, ex. ✓. However,
    please note that the use of emoji, even where allowed, may not
    compatible with the guest operating system, so it recommended to
    stick with more common characters for this value.
  * The value may be a valid IP4 or IP6 address. Please note, the use of
    an IP address for a host name is not compatible with all guest
    operating systems and is discouraged. Additionally, using an IP
    address for the host name is disallowed if spec.network.domainName is
    non-empty.

Please note, the combined values of spec.network.hostName and
spec.network.domainName may not exceed 255 characters in length. |
| `domainName` _string_ | DomainName describes the value the guest uses as its domain name.

Please note, this feature is available with the following bootstrap
providers: CloudInit, LinuxPrep, and Sysprep.

This field must adhere to the format specified in RFC-1034, Section 3.5
for DNS names:

  * When joined with the host name, the total length is restricted to 255
    characters or less.
  * Individual segments must be 63 characters or less.
  * The top-level domain( ex. ".com"), is at least two letters with no
    special characters.
  * Underscores are not allowed.
  * Dashes are permitted, but not at the start or end of the value.
  * Long, top-level domain names (ex. ".london") are permitted.
  * Symbol unicode points, such as emoji, are disallowed in the top-level
    domain.

Please note, the combined values of spec.network.hostName and
spec.network.domainName may not exceed 255 characters in length.

When deploying a guest running Microsoft Windows, this field describes
the domain the computer should join. |
| `disabled` _boolean_ | Disabled is a flag that indicates whether or not to disable networking
for this VM.

When set to true, the VM is not configured with a default interface nor
any specified from the Interfaces field. |
| `nameservers` _string array_ | Nameservers is a list of IP4 and/or IP6 addresses used as DNS
nameservers. These are applied globally.

Please note global nameservers are only available with the following
bootstrap providers: LinuxPrep and Sysprep. The Cloud-Init bootstrap
provider supports per-interface nameservers. However, when Cloud-Init
is used and UseGlobalNameserversAsDefault is true, the global
nameservers will be used when the per-interface nameservers is not
provided.

Please note that Linux allows only three nameservers
(https://linux.die.net/man/5/resolv.conf). |
| `searchDomains` _string array_ | SearchDomains is a list of search domains used when resolving IP
addresses with DNS. These are applied globally.

Please note global search domains are only available with the following
bootstrap providers: LinuxPrep and Sysprep. The Cloud-Init bootstrap
provider supports per-interface search domains. However, when Cloud-Init
is used and UseGlobalSearchDomainsAsDefault is true, the global search
domains will be used when the per-interface search domains is not provided. |
| `interfaces` _[VirtualMachineNetworkInterfaceSpec](#virtualmachinenetworkinterfacespec) array_ | Interfaces is the list of network interfaces used by this VM.

If the Interfaces field is empty and the Disabled field is false, then
a default interface with the name eth0 will be created.

The maximum number of network interface allowed is 10 because a vSphere
virtual machine may not have more than 10 virtual ethernet card devices. |
| `vlans` _[VirtualMachineNetworkVLANSpec](#virtualmachinenetworkvlanspec) array_ | VLANs is a list of VLAN interfaces to be configured on top of the
physical network interfaces.

VLAN interfaces are virtual network interfaces that tag traffic with a
VLAN ID. Each VLAN must reference a parent interface from the Interfaces
list via the Link field.

Please note this feature is available only with the following bootstrap
providers: CloudInit. |

### VirtualMachineNetworkStatus



VirtualMachineNetworkStatus defines the observed state of a VM's
network configuration.

_Appears in:_
- [VirtualMachineStatus](#virtualmachinestatus)

| Field | Description |
| --- | --- |
| `config` _[VirtualMachineNetworkConfigStatus](#virtualmachinenetworkconfigstatus)_ | Config describes the resolved, configured network settings for the VM,
such as an interface's IP address obtained from IPAM, or global DNS
settings.

Please note this information does *not* represent the *observed* network
state of the VM, but is intended for situations where someone boots a VM
with no appropriate bootstrap engine and needs to know the network config
valid for the deployed VM. |
| `hostName` _string_ | HostName describes the observed hostname reported by the VirtualMachine's
guest operating system.

Please note, this value is only reported if VMware Tools is installed in
the guest, and the value may or may not be a fully qualified domain name
(FQDN), it simply depends on what is reported by the guest. |
| `interfaces` _[VirtualMachineNetworkInterfaceStatus](#virtualmachinenetworkinterfacestatus) array_ | Interfaces describes the status of the VM's network interfaces. |
| `ipStacks` _[VirtualMachineNetworkIPStackStatus](#virtualmachinenetworkipstackstatus) array_ | IPStacks describes information about the guest's configured IP networking
stacks. |
| `primaryIP4` _string_ | PrimaryIP4 describes the VM's primary IP4 address.

If the bootstrap provider is CloudInit then this value is set to the
value of the VM's "guestinfo.local-ipv4" property. Please see
https://bit.ly/3NJB534 for more information on how this value is
calculated.

If the bootstrap provider is anything else then this field is set to the
value of the infrastructure VM's "guest.ipAddress" field. Please see
https://bit.ly/3Au0jM4 for more information. |
| `primaryIP6` _string_ | PrimaryIP6 describes the VM's primary IP6 address.

If the bootstrap provider is CloudInit then this value is set to the
value of the VM's "guestinfo.local-ipv6" property. Please see
https://bit.ly/3NJB534 for more information on how this value is
calculated.

If the bootstrap provider is anything else then this field is set to the
value of the infrastructure VM's "guest.ipAddress" field. Please see
https://bit.ly/3Au0jM4 for more information. |

### VirtualMachineNetworkVLANSpec



VirtualMachineNetworkVLANSpec describes a VLAN sub-interface configuration.

_Appears in:_
- [VirtualMachineNetworkSpec](#virtualmachinenetworkspec)

| Field | Description |
| --- | --- |
| `name` _string_ | Name is the name of this VLAN interface. |
| `id` _integer_ | ID is the VLAN ID, a number between 0 and 4094. |
| `link` _string_ | Link is the name of the parent interface on which this VLAN is created.
This must reference an interface name from the Interfaces list. |

### VirtualMachinePlacementStatus





_Appears in:_
- [VirtualMachineGroupMemberStatus](#virtualmachinegroupmemberstatus)

| Field | Description |
| --- | --- |
| `zoneID` _string_ | Zone describes the recommended zone for this VM. |
| `node` _string_ | Node describes the recommended node for this VM. |
| `pool` _string_ | Pool describes the recommended resource pool for this VM. |
| `datastores` _[VirtualMachineGroupPlacementDatastoreStatus](#virtualmachinegroupplacementdatastorestatus) array_ | Datastores describe the recommended datastores for this VM.
This includes the recommendations for each of the VM's disks
and files. |

### VirtualMachinePowerOpMode

_Underlying type:_ `string`

VirtualMachinePowerOpMode represents the various power operation modes when
powering off or suspending a VM.

_Appears in:_
- [VirtualMachineGroupSpec](#virtualmachinegroupspec)
- [VirtualMachineSpec](#virtualmachinespec)


### VirtualMachinePowerState

_Underlying type:_ `string`

VirtualMachinePowerState defines a VM's desired and observed power states.

_Appears in:_
- [VirtualMachineGroupMemberStatus](#virtualmachinegroupmemberstatus)
- [VirtualMachineGroupSpec](#virtualmachinegroupspec)
- [VirtualMachineSnapshotStatus](#virtualmachinesnapshotstatus)
- [VirtualMachineSpec](#virtualmachinespec)
- [VirtualMachineStatus](#virtualmachinestatus)


### VirtualMachinePromoteDisksMode

_Underlying type:_ `string`

VirtualMachinePromoteDisksMode represents the available modes for promoting
child disks to full clones.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)


### VirtualMachineProviderStatus



VirtualMachineProviderStatus describes the observed state of the
VirtualMachine from the underlying infrastructure provider (vSphere/vCenter).

_Appears in:_
- [VirtualMachineStatus](#virtualmachinestatus)

| Field | Description |
| --- | --- |
| `creationTimestamp` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#time-v1-meta)_ | CreationTimestamp describes the timestamp the underlying
hypervisor reports when the VM is successfully created.

This value should be immutable, but ultimately it is up to the
provider as to whether or not the value ever changes. |
| `hostID` _string_ | HostID describes the observed managed object ID of the ESXi host on
which the VirtualMachine is scheduled, ex. host-42.

Unlike status.nodeName, which is the host's name in vCenter, this is the
host's vSphere managed object ID. |

### VirtualMachinePublishRequestSource



VirtualMachinePublishRequestSource is the source of a publication request,
typically a VirtualMachine resource.

_Appears in:_
- [VirtualMachinePublishRequestSpec](#virtualmachinepublishrequestspec)
- [VirtualMachinePublishRequestStatus](#virtualmachinepublishrequeststatus)

| Field | Description |
| --- | --- |
| `name` _string_ | Name is the name of the referenced object.

If omitted this value defaults to the name of the
VirtualMachinePublishRequest resource. |
| `apiVersion` _string_ | APIVersion is the API version of the referenced object. |
| `kind` _string_ | Kind is the kind of referenced object. |

### VirtualMachinePublishRequestSpec



VirtualMachinePublishRequestSpec defines the desired state of a
VirtualMachinePublishRequest.

All the fields in this spec are optional. This is especially useful when a
DevOps persona wants to publish a VM without doing anything more than
applying a VirtualMachinePublishRequest resource that has the same name
as said VM in the same namespace as said VM.

_Appears in:_
- [VirtualMachinePublishRequest](#virtualmachinepublishrequest)

| Field | Description |
| --- | --- |
| `source` _[VirtualMachinePublishRequestSource](#virtualmachinepublishrequestsource)_ | Source is the source of the publication request, ex. a VirtualMachine
resource.

If this value is omitted then the publication controller checks to
see if there is a resource with the same name as this
VirtualMachinePublishRequest resource, an API version equal to
spec.source.apiVersion, and a kind equal to spec.source.kind. If such
a resource exists, then it is the source of the publication. |
| `target` _[VirtualMachinePublishRequestTarget](#virtualmachinepublishrequesttarget)_ | Target is the target of the publication request, ex. item
information and a ContentLibrary resource.

If this value is omitted, the controller uses spec.source.name + "-image"
as the name of the published item. Additionally, when omitted the
controller attempts to identify the target location by matching a
resource with an API version equal to spec.target.location.apiVersion, a
kind equal to spec.target.location.kind, w/ the label
"imageregistry.vmware.com/default".

Please note that while optional, if a VirtualMachinePublishRequest sans
target information is applied to a namespace without a default
publication target, then the VirtualMachinePublishRequest resource
will be marked in error. |
| `ttlSecondsAfterFinished` _integer_ | TTLSecondsAfterFinished is the time-to-live duration for how long this
resource will be allowed to exist once the publication operation
completes. After the TTL expires, the resource will be automatically
deleted without the user having to take any direct action.

If this field is unset then the request resource will not be
automatically deleted. If this field is set to zero then the request
resource is eligible for deletion immediately after it finishes. |
| `backoffLimit` _integer_ | BackoffLimit is the number of status.attempts that should be allowed
before failing the VirtualMachinePublishRequest and halting any
future processing. |

### VirtualMachinePublishRequestStatus



VirtualMachinePublishRequestStatus defines the observed state of a
VirtualMachinePublishRequest.

_Appears in:_
- [VirtualMachinePublishRequest](#virtualmachinepublishrequest)

| Field | Description |
| --- | --- |
| `sourceRef` _[VirtualMachinePublishRequestSource](#virtualmachinepublishrequestsource)_ | SourceRef is the reference to the source of the publication request,
ex. a VirtualMachine resource. |
| `targetRef` _[VirtualMachinePublishRequestTarget](#virtualmachinepublishrequesttarget)_ | TargetRef is the reference to the target of the publication request,
ex. item information and a ContentLibrary resource. |
| `completionTime` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#time-v1-meta)_ | CompletionTime represents time when the request was completed. It is not
guaranteed to be set in happens-before order across separate operations.
It is represented in RFC3339 form and is in UTC. |
| `startTime` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#time-v1-meta)_ | StartTime represents time when the request was acknowledged by the
controller. It is not guaranteed to be set in happens-before order
across separate operations. It is represented in RFC3339 form and is
in UTC. |
| `attempts` _integer_ | Attempts represents the number of times the request to publish the VM
has been attempted. |
| `lastAttemptTime` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#time-v1-meta)_ | LastAttemptTime represents the time when the latest request was sent. |
| `imageName` _string_ | ImageName is the name of the VirtualMachineImage resource that is
eventually realized in the same namespace as the VM and publication
request after the publication operation completes.

This field will not be set until the VirtualMachineImage resource
is realized. |
| `ready` _boolean_ | Ready is set to true only when the VM has been published successfully
and the new VirtualMachineImage resource is ready.

Readiness is determined by waiting until there is status condition
Type=Complete and ensuring it and all other status conditions present
have a Status=True. The conditions present will be:

  * SourceValid
  * TargetValid
  * Uploaded
  * ImageAvailable
  * Complete |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions is a list of the latest, available observations of the
request's current state. |

### VirtualMachinePublishRequestTarget



VirtualMachinePublishRequestTarget is the target of a publication request,
typically a ContentLibrary resource.

_Appears in:_
- [VirtualMachinePublishRequestSpec](#virtualmachinepublishrequestspec)
- [VirtualMachinePublishRequestStatus](#virtualmachinepublishrequeststatus)

| Field | Description |
| --- | --- |
| `item` _[VirtualMachinePublishRequestTargetItem](#virtualmachinepublishrequesttargetitem)_ | Item contains information about the name of the object to which
the VM is published.

Please note this value is optional and if omitted, the controller
will use spec.source.name + "-image" as the name of the published
item. |
| `location` _[VirtualMachinePublishRequestTargetLocation](#virtualmachinepublishrequesttargetlocation)_ | Location contains information about the location to which to publish
the VM. |

### VirtualMachinePublishRequestTargetItem



VirtualMachinePublishRequestTargetItem is the item part of a
publication request's target.

_Appears in:_
- [VirtualMachinePublishRequestTarget](#virtualmachinepublishrequesttarget)

| Field | Description |
| --- | --- |
| `name` _string_ | Name is the name of the published object.

If the spec.target.location.apiVersion equals
imageregistry.vmware.com/v1alpha1 and the spec.target.location.kind
equals ContentLibrary, then this should be the name that will
show up in vCenter Content Library, not the custom resource name
in the namespace.

If omitted then the controller will use spec.source.name + "-image". |
| `description` _string_ | Description is the description to assign to the published object. |

### VirtualMachinePublishRequestTargetLocation



VirtualMachinePublishRequestTargetLocation is the location part of a
publication request's target.

_Appears in:_
- [VirtualMachinePublishRequestTarget](#virtualmachinepublishrequesttarget)

| Field | Description |
| --- | --- |
| `name` _string_ | Name is the name of the referenced object.

Please note an error will be returned if this field is not
set in a namespace that lacks a default publication target.

A default publication target is a resource with an API version
equal to spec.target.location.apiVersion, a kind equal to
spec.target.location.kind, and has the label
"imageregistry.vmware.com/default". |
| `apiVersion` _string_ | APIVersion is the API version of the referenced object. |
| `kind` _string_ | Kind is the kind of referenced object. |

### VirtualMachineReadinessProbeSpec



VirtualMachineReadinessProbeSpec describes a probe used to determine if a VM
is in a ready state. All probe actions are mutually exclusive.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `tcpSocket` _[TCPSocketAction](#tcpsocketaction)_ | TCPSocket specifies an action involving a TCP port.

Deprecated: The TCPSocket action requires network connectivity that is not supported in all environments.
This field will be removed in a later API version. |
| `guestHeartbeat` _[GuestHeartbeatAction](#guestheartbeataction)_ | GuestHeartbeat specifies an action involving the guest heartbeat status. |
| `guestInfo` _[GuestInfoAction](#guestinfoaction) array_ | GuestInfo specifies an action involving key/value pairs from GuestInfo.

The elements are evaluated with the logical AND operator, meaning
all expressions must evaluate as true for the probe to succeed.

For example, a VM resource's probe definition could be specified as the
following:

        guestInfo:
        - key:   ready
          value: true

With the above configuration in place, the VM would not be considered
ready until the GuestInfo key "ready" was set to the value "true".

From within the guest operating system it is possible to set GuestInfo
key/value pairs using the program "vmware-rpctool," which is included
with VM Tools. For example, the following command will set the key
"guestinfo.ready" to the value "true":

        vmware-rpctool "info-set guestinfo.ready true"

Once executed, the VM's readiness probe will be signaled and the
VM resource will be marked as ready. |
| `timeoutSeconds` _integer_ | TimeoutSeconds specifies a number of seconds after which the probe times out.
Defaults to 10 seconds. Minimum value is 1. |
| `periodSeconds` _integer_ | PeriodSeconds specifics how often (in seconds) to perform the probe.
Defaults to 10 seconds. Minimum value is 1. |

### VirtualMachineReplicaSetSpec



VirtualMachineReplicaSetSpec is the specification of a VirtualMachineReplicaSet.

_Appears in:_
- [VirtualMachineReplicaSet](#virtualmachinereplicaset)

| Field | Description |
| --- | --- |
| `replicas` _integer_ | Replicas is the number of desired replicas.
This is a pointer to distinguish between explicit zero and unspecified.
Defaults to 1. |
| `deletePolicy` _string_ | DeletePolicy defines the policy used to identify nodes to delete when downscaling.
Only supported deletion policy is "Random". |
| `selector` _[LabelSelector](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#labelselector-v1-meta)_ | Selector is a label to query over virtual machines that should match the
replica count. A virtual machine's label keys and values must match in order
to be controlled by this VirtualMachineReplicaSet.

It must match the VirtualMachine template's labels.
More info: https://kubernetes.io/docs/concepts/overview/working-with-objects/labels/#label-selectors |
| `template` _[VirtualMachineTemplateSpec](#virtualmachinetemplatespec)_ | Template is the object that describes the virtual machine that will be
created if insufficient replicas are detected. |

### VirtualMachineReplicaSetStatus



VirtualMachineReplicaSetStatus represents the observed state of a
VirtualMachineReplicaSet resource.

_Appears in:_
- [VirtualMachineReplicaSet](#virtualmachinereplicaset)

| Field | Description |
| --- | --- |
| `replicas` _integer_ | Replicas is the most recently observed number of replicas. |
| `fullyLabeledReplicas` _integer_ | FullyLabeledReplicas is the number of replicas that have labels matching the
labels of the virtual machine template of the VirtualMachineReplicaSet. |
| `readyReplicas` _integer_ | ReadyReplicas is the number of ready replicas for this VirtualMachineReplicaSet. A
virtual machine is considered ready when it's "Ready" condition is marked as
true. |
| `observedGeneration` _integer_ | ObservedGeneration reflects the generation of the most recently observed
VirtualMachineReplicaSet. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions represents the latest available observations of a
VirtualMachineReplicaSet's current state. |

### VirtualMachineReservedProfileSpec





_Appears in:_
- [VirtualMachineReservedProfile](#virtualmachinereservedprofile)

| Field | Description |
| --- | --- |
| `name` _string_ | Name is the name of the reserved profile ID. |

### VirtualMachineReservedProfileStatus



VirtualMachineReservedProfileStatus defines the observed state of
VirtualMachineReservedProfile.

_Appears in:_
- [VirtualMachineReservedProfile](#virtualmachinereservedprofile)

| Field | Description |
| --- | --- |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions describes the observed conditions of the
VirtualMachineReservedProfile. |
| `zones` _[VirtualMachineReservedProfileZoneStatus](#virtualmachinereservedprofilezonestatus) array_ | Zones describes the observed status of the class in one or more zones. |

### VirtualMachineReservedProfileZoneStatus





_Appears in:_
- [VirtualMachineReservedProfileStatus](#virtualmachinereservedprofilestatus)

| Field | Description |
| --- | --- |
| `name` _string_ | Name is the name of the zone. |
| `reservedSlots` _integer_ | ReservedSlots describes the number of slots reserved for VMs that use
this reserved profile. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions describes the observed conditions of the
VirtualMachineReservedProfile in the zone. |

### VirtualMachineReservedSpec



VirtualMachineReservedSpec describes a set of VM configuration options
reserved for system use. Modification attempts by DevOps users will result
in a validation error.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `resourcePolicyName` _string_ |  |

### VirtualMachineResourceQuantity



VirtualMachineResourceQuantity holds a pair of CPU frequency and memory
resource quantities. It is used for spec.resources.requests and
spec.resources.limits.

_Appears in:_
- [VirtualMachineResourcesSpec](#virtualmachineresourcesspec)

| Field | Description |
| --- | --- |
| `cpuFrequency` _[CPUFrequency](#cpufrequency)_ | CPUFrequency is a host-level CPU frequency allocation with a required
MHz or GHz unit (e.g. "2000MHz" or "2GHz"). It is not a count of vCPUs;
spec.cpu is the vCPU count.

For spec.resources.requests and spec.resources.limits, it maps to
CpuAllocation.Reservation and CpuAllocation.Limit respectively, in MHz.
An unset limit means unlimited. |
| `memory` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Memory is a memory resource quantity in bytes (e.g. "8Gi").

For spec.resources.requests and spec.resources.limits, maps to
MemoryAllocation.Reservation and MemoryAllocation.Limit respectively. |

### VirtualMachineResourceSpec



VirtualMachineResourceSpec describes scalar resource-pool allocations.

_Appears in:_
- [ResourcePoolSpec](#resourcepoolspec)

| Field | Description |
| --- | --- |
| `cpu` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | CPU is the CPU allocation. |
| `memory` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Memory is the memory allocation. |

### VirtualMachineResourcesSpec



VirtualMachineResourcesSpec describes the desired compute resource
allocation for a VirtualMachine. All sub-fields are optional; a nil
sub-field defers to the VirtualMachineClass value via field-level merge.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `requests` _[VirtualMachineResourceQuantity](#virtualmachineresourcequantity)_ | Requests is the host-level resource reservation (host guarantee).
requests.cpuFrequency is a frequency with a MHz or GHz unit
(e.g. "2000MHz"); requests.memory is in bytes (e.g. "8Gi").
Maps to CpuAllocation.Reservation and MemoryAllocation.Reservation.
Can be reconfigured while the VM is powered on. |
| `limits` _[VirtualMachineResourceQuantity](#virtualmachineresourcequantity)_ | Limits is the host-level resource allocation ceiling.
limits.cpuFrequency is a frequency with a MHz or GHz unit
(e.g. "2000MHz"); limits.memory is in bytes (e.g. "8Gi").
A memory limit must be either greater than 0, or -1 to explicitly
request no ceiling; a nil value also means unlimited, deferring to the
VM Class or vSphere default. No other negative value is valid. A CPU
frequency limit has no -1; leave it unset for unlimited.
Maps to CpuAllocation.Limit and MemoryAllocation.Limit.
Can be reconfigured while the VM is powered on. |

### VirtualMachineServicePort



VirtualMachineServicePort describes the specification of a service port to
be exposed by a VirtualMachineService. This VirtualMachineServicePort
specification includes attributes that define the external and internal
representation of the service port.

_Appears in:_
- [VirtualMachineServiceSpec](#virtualmachineservicespec)

| Field | Description |
| --- | --- |
| `name` _string_ | Name describes the name to be used to identify this
VirtualMachineServicePort. |
| `protocol` _string_ | Protocol describes the Layer 4 transport protocol for this port.
Supports "TCP", "UDP", and "SCTP". |
| `port` _integer_ | Port describes the external port that will be exposed by the service. |
| `targetPort` _integer_ | TargetPort describes the internal port open on a VirtualMachine that
should be mapped to the external Port. |

### VirtualMachineServiceSpec



VirtualMachineServiceSpec defines the desired state of VirtualMachineService.

_Appears in:_
- [VirtualMachineService](#virtualmachineservice)

| Field | Description |
| --- | --- |
| `type` _[VirtualMachineServiceType](#virtualmachineservicetype)_ | Type specifies a desired VirtualMachineServiceType for this
VirtualMachineService. Supported types are ClusterIP, LoadBalancer,
ExternalName. |
| `ports` _[VirtualMachineServicePort](#virtualmachineserviceport) array_ | Ports specifies a list of VirtualMachineServicePort to expose with this
VirtualMachineService. Each of these ports will be an accessible network
entry point to access this service by. |
| `selector` _object (keys:string, values:string)_ | Selector specifies a map of key-value pairs, also known as a Label
Selector, that is used to match this VirtualMachineService with the set
of VirtualMachines that should back this VirtualMachineService. |
| `loadBalancerIP` _string_ | LoadBalancer will get created with the IP specified in this field.
Only applies to VirtualMachineService Type: LoadBalancer
This feature depends on whether the underlying load balancer provider
supports specifying the loadBalancerIP when a load balancer is created.
This field will be ignored if the provider does not support the feature.

Deprecated: This field was under-specified and its meaning varies across implementations.
Using it is non-portable and it may not support dual-stack.
Users are encouraged to use implementation-specific annotations when available. |
| `loadBalancerSourceRanges` _string array_ | LoadBalancerSourceRanges is an array of IP addresses in the format of
CIDRs, for example: 103.21.244.0/22 and 10.0.0.0/24.
If specified and supported by the load balancer provider, this will
restrict ingress traffic to the specified client IPs. This field will be
ignored if the provider does not support the feature. |
| `clusterIp` _string_ | ClusterIP is the IP address of the service and is usually assigned
randomly by the master. If an address is specified manually and is not in
use by others, it will be allocated to the service; otherwise, creation
of the service will fail. This field can not be changed through updates.
Valid values are "None", empty string (""), or a valid IP address. "None"
can be specified for headless services when proxying is not required.
Only applies to types ClusterIP and LoadBalancer.
Ignored if type is ExternalName.
More info: https://kubernetes.io/docs/concepts/services-networking/service/#virtual-ips-and-service-proxies |
| `externalName` _string_ | ExternalName is the external reference that kubedns or equivalent will
return as a CNAME record for this service. No proxying will be involved.
Must be a valid RFC-1123 hostname (https://tools.ietf.org/html/rfc1123)
and requires Type to be ExternalName. |
| `ipFamilies` _[IPFamily](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#ipfamily-v1-core) array_ | IPFamilies is a list of IP families (e.g. IPv4, IPv6) assigned to this
VirtualMachineService. Together with ipFamilyPolicy, it guides how the controller
configures the Kubernetes Service. Cluster-level constraints (for example requesting IPv6
when no IPv6 Service range exists) usually surface as errors reconciling the child Service,
not as rejection of the VirtualMachineService object at create time.
This field is conditionally mutable: it allows
for adding or removing a secondary IP family, but it does not allow
changing the primary IP family of the VirtualMachineService. Valid values are "IPv4"
and "IPv6". This field applies to types ClusterIP (including headless) and LoadBalancer.
This field will be wiped when updating a VirtualMachineService to type ExternalName.

This field may hold a maximum of two entries (dual-stack families, in
either order).  These families must correspond to the values of the
clusterIPs field, if specified. Both clusterIPs and ipFamilies are
governed by the ipFamilyPolicy field. |
| `ipFamilyPolicy` _[IPFamilyPolicy](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#ipfamilypolicy-v1-core)_ | IPFamilyPolicy represents the dual-stack-ness requested or required by
this VirtualMachineService. If there is no value provided, then this field will be set
to SingleStack. VirtualMachineServices can be "SingleStack" (a single IP family),
"PreferDualStack" (two IP families on dual-stack configured clusters or
a single IP family on single-stack clusters), or "RequireDualStack"
(two IP families on dual-stack configured clusters, otherwise fail). The
ipFamilies and clusterIPs fields depend on the value of this field. This
field will be wiped when updating a VirtualMachineService to type ExternalName. |

### VirtualMachineServiceStatus



VirtualMachineServiceStatus defines the observed state of
VirtualMachineService.

_Appears in:_
- [VirtualMachineService](#virtualmachineservice)

| Field | Description |
| --- | --- |
| `loadBalancer` _[LoadBalancerStatus](#loadbalancerstatus)_ | LoadBalancer contains the current status of the load balancer,
if one is present. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions describes the observed conditions of the VirtualMachineService. |

### VirtualMachineServiceType

_Underlying type:_ `string`

VirtualMachineServiceType string describes ingress methods for a service.

_Appears in:_
- [VirtualMachineServiceSpec](#virtualmachineservicespec)


### VirtualMachineSetResourcePolicySpec



VirtualMachineSetResourcePolicySpec defines the desired state of
VirtualMachineSetResourcePolicy.

_Appears in:_
- [VirtualMachineSetResourcePolicy](#virtualmachinesetresourcepolicy)

| Field | Description |
| --- | --- |
| `resourcePool` _[ResourcePoolSpec](#resourcepoolspec)_ |  |
| `folder` _string_ |  |
| `clusterModuleGroups` _string array_ |  |

### VirtualMachineSetResourcePolicyStatus



VirtualMachineSetResourcePolicyStatus defines the observed state of
VirtualMachineSetResourcePolicy.

_Appears in:_
- [VirtualMachineSetResourcePolicy](#virtualmachinesetresourcepolicy)

| Field | Description |
| --- | --- |
| `resourcePools` _[ResourcePoolStatus](#resourcepoolstatus) array_ |  |
| `clustermodules` _[VSphereClusterModuleStatus](#vsphereclustermodulestatus) array_ |  |

### VirtualMachineSnapshotDiskStatus



VirtualMachineSnapshotDiskStatus defines the status of a specific disk
captured in the VirtualMachineSnapshot.

_Appears in:_
- [VirtualMachineSnapshotStatus](#virtualmachinesnapshotstatus)

| Field | Description |
| --- | --- |
| `id` _string_ | ID is the unique identifier of the disk in the snapshot. |
| `changedBlockTrackingID` _string_ | ChangedBlockTrackingID represents the Change Block Tracking (CBT) change ID
for the disk at the time the snapshot was taken. This value may be empty
if CBT is not enabled or not applicable. |

### VirtualMachineSnapshotReference





_Appears in:_
- [VirtualMachineSnapshotStatus](#virtualmachinesnapshotstatus)
- [VirtualMachineStatus](#virtualmachinestatus)

| Field | Description |
| --- | --- |
| `type` _[VirtualMachineSnapshotReferenceType](#virtualmachinesnapshotreferencetype)_ | Type describes the type of the snapshot reference.

Possible values are: Managed, Unmanaged |
| `name` _string_ | Name is the name of the snapshot resource.  This field is only set
for managed snapshots. |

### VirtualMachineSnapshotReferenceType

_Underlying type:_ `string`

VirtualMachineSnapshotReferenceType defines the type of the snapshot reference.

_Appears in:_
- [VirtualMachineSnapshotReference](#virtualmachinesnapshotreference)


### VirtualMachineSnapshotSpec



VirtualMachineSnapshotSpec defines the desired state of VirtualMachineSnapshot.

_Appears in:_
- [VirtualMachineSnapshot](#virtualmachinesnapshot)

| Field | Description |
| --- | --- |
| `memory` _boolean_ | Memory represents whether the snapshot includes the VM's
memory. If true, a dump of the internal state of the virtual
machine (a memory dump) is included in the snapshot. Memory
snapshots consume time and resources and thus, take longer to
create.
The virtual machine must support this capability.
When set to false, the power state of the snapshot is set to
false.
For a VM in suspended state, memory is always included
in the snapshot. |
| `quiesce` _[QuiesceSpec](#quiescespec)_ | Quiesce represents the spec used for granular control over
quiesce details. If quiesceSpec is set and the virtual machine
is powered on when the snapshot is taken, VMware Tools is used
to quiesce the file system in the virtual machine. This assures
that a disk snapshot represents a consistent state of the guest
file systems. If the virtual machine is powered off or VMware
Tools are not available, the quiesce spec is ignored. |
| `description` _string_ | Description represents a description of the snapshot. |
| `vmName` _string_ | VMName represents the name of the virtual machine for which the
snapshot is requested. |

### VirtualMachineSnapshotStatus



VirtualMachineSnapshotStatus defines the observed state of VirtualMachineSnapshot.

_Appears in:_
- [VirtualMachineSnapshot](#virtualmachinesnapshot)

| Field | Description |
| --- | --- |
| `powerState` _[VirtualMachinePowerState](#virtualmachinepowerstate)_ | PowerState represents the observed power state of the virtual
machine when the snapshot was taken. |
| `quiesced` _boolean_ | Quiesced represents whether or not the snapshot was created
with the quiesce option to ensure a snapshot with a consistent
state of the guest file system. |
| `uniqueID` _string_ | UniqueID describes a unique identifier provider by the backing
infrastructure (e.g., vSphere) that can be used to distinguish
this snapshot from other snapshots of this virtual machine. |
| `children` _[VirtualMachineSnapshotReference](#virtualmachinesnapshotreference) array_ | Children represents the snapshots for which this snapshot is
the parent. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions describes the observed conditions of the VirtualMachine. |
| `storage` _[VirtualMachineSnapshotStorageStatus](#virtualmachinesnapshotstoragestatus)_ | Storage describes the observed amount of storage used by a
VirtualMachineSnapshot, including the space for FCDs. |
| `disks` _[VirtualMachineSnapshotDiskStatus](#virtualmachinesnapshotdiskstatus) array_ | Disks represents the list of disks included in the snapshot. |

### VirtualMachineSnapshotStorageStatus



VirtualMachineSnapshotStorageStatus defines the observed state of a
VirtualMachineSnapshot's storage.

_Appears in:_
- [VirtualMachineSnapshotStatus](#virtualmachinesnapshotstatus)

| Field | Description |
| --- | --- |
| `used` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Used describes the observed amount of storage used by a
VirtualMachineSnapshot, except the space for FCDs. |
| `requested` _[VirtualMachineSnapshotStorageStatusRequested](#virtualmachinesnapshotstoragestatusrequested) array_ | Requested describes the observed amount of storage requested by a
VirtualMachineSnapshot. It's a list of requested storage for each
storage class.
Since a snapshot can have multiple PVCs, it can point to multiple storage
classes. |

### VirtualMachineSnapshotStorageStatusRequested



VirtualMachineSnapshotStorageStatusRequested describes the observed amount of
storage requested by a VirtualMachineSnapshot for a storage class.

_Appears in:_
- [VirtualMachineSnapshotStorageStatus](#virtualmachinesnapshotstoragestatus)

| Field | Description |
| --- | --- |
| `storageClass` _string_ | StorageClass is the name of the storage class. |
| `total` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Total describes the total storage space requested by a
VirtualMachineSnapshot for the storage class. |

### VirtualMachineSpec



VirtualMachineSpec defines the desired state of a VirtualMachine.

_Appears in:_
- [VirtualMachine](#virtualmachine)
- [VirtualMachineTemplateSpec](#virtualmachinetemplatespec)

| Field | Description |
| --- | --- |
| `reservedProfileName` _string_ | ReservedProfileName identifies a VirtualMachineReservedProfile in this
namespace. Omission inherits the class default; an explicit empty string
selects no profile. A non-empty value must be a DNS-1123 subdomain. A
selected profile must match the VM's CPU, memory and passthrough device
configuration. |
| `image` _[VirtualMachineImageRef](#virtualmachineimageref)_ | Image describes the reference to the VirtualMachineImage or
ClusterVirtualMachineImage resource used to deploy this VM.

Please note, unlike the field spec.imageName, the value of
spec.image.name MUST be a Kubernetes object name.

Please also note, when creating a new VirtualMachine, if this field and
spec.imageName are both non-empty, then they must refer to the same
resource or an error is returned.

Please note, this field *may* be empty if the VM was imported instead of
deployed by VM Operator. An imported VirtualMachine resource references
an existing VM on the underlying platform that was not deployed from a
VM image. |
| `imageName` _string_ | ImageName describes the name of the image resource used to deploy this
VM.

This field may be used to specify the name of a VirtualMachineImage
or ClusterVirtualMachineImage resource. The resolver first checks to see
if there is a VirtualMachineImage with the specified name in the
same namespace as the VM being deployed. If no such resource exists, the
resolver then checks to see if there is a ClusterVirtualMachineImage
resource with the specified name.

This field may also be used to specify the display name (vSphere name) of
a VirtualMachineImage or ClusterVirtualMachineImage resource. If the
display name unambiguously resolves to a distinct VM image (among all
existing VirtualMachineImages in the VM's namespace and all existing
ClusterVirtualMachineImages), then a mutation webhook updates the
spec.image field with the reference to the resolved VM image. If the
display name resolves to multiple or no VM images, then the mutation
webhook denies the request and returns an error.

Please also note, when creating a new VirtualMachine, if this field and
spec.image are both non-empty, then they must refer to the same
resource or an error is returned.

Please note, this field *may* be empty if the VM was imported instead of
deployed by VM Operator. An imported VirtualMachine resource references
an existing VM on the underlying platform that was not deployed from a
VM image. |
| `className` _string_ | ClassName describes the name of the VirtualMachineClass resource used to
deploy this VM.

When creating a virtual machine, if this field is empty and a
VirtualMachineClassInstance is specified in spec.class, then
this field is populated with the VirtualMachineClass object's
name.

Please also note, when creating a new VirtualMachine, if this field and
spec.class are both non-empty, then they must refer to the same
VirtualMachineClass or an error is returned.

Please note, this field *may* be empty if the VM was imported instead of
deployed by VM Operator. An imported VirtualMachine resource references
an existing VM on the underlying platform that was not deployed from a
VM class.

If a VM is using a class, a different value in spec.className
leads to the VM being resized. |
| `class` _[LocalObjectRef](#localobjectref)_ | Class describes the VirtualMachineClassInstance resource that is
referenced by this virtual machine. This can be the
VirtualMachineClassInstance that the virtual machine was
created, or later resized with.

The value of spec.class.Name must be the Kubernetes object name
of a valid VirtualMachineClassInstance resource.

Please also note, if this field and spec.className are both
non-empty, then they must refer to the same VirtualMachineClass
or an error is returned.

If a className is specified, but this field is omitted, VM operator
picks the latest instance for the VM class to create the VM.

If a VM class has been modified and thus, the newly available
VirtualMachineClassInstance can be specified in spec.class to
trigger a resize operation. |
| `affinity` _[AffinitySpec](#affinityspec)_ | Affinity describes the VM's scheduling constraints. |
| `crypto` _[VirtualMachineCryptoSpec](#virtualmachinecryptospec)_ | Crypto describes the desired encryption state of the VirtualMachine. |
| `storageClass` _string_ | StorageClass describes the name of a Kubernetes StorageClass resource
used to configure this VM's storage-related attributes.

Please see https://kubernetes.io/docs/concepts/storage/storage-classes/
for more information on Kubernetes storage classes. |
| `volumeAttributesClassName` _string_ | VolumeAttributesClassName describes the name of a Kubernetes VolumeAttributesClass resource
used to configure this VM's storage-related attributes.

Please see https://kubernetes.io/docs/concepts/storage/volume-attributes-classes/
for more information on Kubernetes volume attribute classes.

The storage policy that the VolumeAttributesClass refers to takes
precedence over the one that spec.storageClass refers to.

Please note this field is only supported when the storage policy
mutability capability is enabled. A request that sets this field, or
changes it to another value, while the capability is disabled is
rejected. Leaving the field unchanged is always allowed.

Once set, this field cannot be removed. The storage policy of the
VolumeAttributesClass takes precedence over the one of the
StorageClass, so removing the field would silently change the VM's
effective storage policy.

Changing this field on an existing VM requests a storage migration to
the storage policy of the new VolumeAttributesClass. Once the migration
is complete, the observed value is reported in
status.volumeAttributesClassName. |
| `bootstrap` _[VirtualMachineBootstrapSpec](#virtualmachinebootstrapspec)_ | Bootstrap describes the desired state of the guest's bootstrap
configuration.

If omitted, a default bootstrap method may be selected based on the
guest OS identifier. If Linux, then the LinuxPrep method is used. |
| `network` _[VirtualMachineNetworkSpec](#virtualmachinenetworkspec)_ | Network describes the desired network configuration for the VM.

Please note this value may be omitted entirely and the VM will be
assigned a single, virtual network interface that is connected to the
Namespace's default network. |
| `powerState` _[VirtualMachinePowerState](#virtualmachinepowerstate)_ | PowerState describes the desired power state of a VirtualMachine.

Please note this field may be omitted when creating a new VM and will
default to "PoweredOn." However, once the field is set to a non-empty
value, it may no longer be set to an empty value.

Additionally, setting this value to "Suspended" is not supported when
creating a new VM. The valid values when creating a new VM are
"PoweredOn" and "PoweredOff." An empty value is also allowed on create
since this value defaults to "PoweredOn" for new VMs. |
| `powerOffMode` _[VirtualMachinePowerOpMode](#virtualmachinepoweropmode)_ | PowerOffMode describes the desired behavior when powering off a VM.

There are three, supported power off modes: Hard, Soft, and
TrySoft. The first mode, Hard, is the equivalent of a physical
system's power cord being ripped from the wall. The Soft mode
requires the VM's guest to have VM Tools installed and attempts to
gracefully shutdown the VM. Its variant, TrySoft, first attempts
a graceful shutdown, and if that fails or the VM is not in a powered off
state after five minutes, the VM is halted.

If omitted, the mode defaults to TrySoft. |
| `suspendMode` _[VirtualMachinePowerOpMode](#virtualmachinepoweropmode)_ | SuspendMode describes the desired behavior when suspending a VM.

There are three, supported suspend modes: Hard, Soft, and
TrySoft. The first mode, Hard, is where vSphere suspends the VM to
disk without any interaction inside of the guest. The Soft mode
requires the VM's guest to have VM Tools installed and attempts to
gracefully suspend the VM. Its variant, TrySoft, first attempts
a graceful suspend, and if that fails or the VM is not in a put into
standby by the guest after five minutes, the VM is suspended.

If omitted, the mode defaults to TrySoft. |
| `nextRestartTime` _string_ | NextRestartTime may be used to restart the VM, in accordance with
RestartMode, by setting the value of this field to "now"
(case-insensitive).

A mutating webhook changes this value to the current time (UTC), which
the VM controller then uses to determine the VM should be restarted by
comparing the value to the timestamp of the last time the VM was
restarted.

Please note it is not possible to schedule future restarts using this
field. The only value that users may set is the string "now"
(case-insensitive). |
| `restartMode` _[VirtualMachinePowerOpMode](#virtualmachinepoweropmode)_ | RestartMode describes the desired behavior for restarting a VM when
spec.nextRestartTime is set to "now" (case-insensitive).

There are three, supported suspend modes: Hard, Soft, and
TrySoft. The first mode, Hard, is where vSphere resets the VM without any
interaction inside of the guest. The Soft mode requires the VM's guest to
have VM Tools installed and asks the guest to restart the VM. Its
variant, TrySoft, first attempts a soft restart, and if that fails or
does not complete within five minutes, the VM is hard reset.

If omitted, the mode defaults to TrySoft. |
| `volumes` _[VirtualMachineVolume](#virtualmachinevolume) array_ | Volumes describes a list of volumes that can be mounted to the VM. |
| `readinessProbe` _[VirtualMachineReadinessProbeSpec](#virtualmachinereadinessprobespec)_ | ReadinessProbe describes a probe used to determine the VM's ready state. |
| `advanced` _[VirtualMachineAdvancedSpec](#virtualmachineadvancedspec)_ | Advanced describes a set of optional, advanced VM configuration options. |
| `reserved` _[VirtualMachineReservedSpec](#virtualmachinereservedspec)_ | Reserved describes a set of VM configuration options reserved for system
use.

Please note attempts to modify the value of this field by a DevOps user
will result in a validation error. |
| `minHardwareVersion` _integer_ | MinHardwareVersion describes the desired, minimum hardware version.

The logic that determines the hardware version is as follows:

1. If this field is set, then its value is used.
2. Otherwise, if the VirtualMachineClass used to deploy the VM contains a
   non-empty hardware version, then it is used.
3. Finally, if the hardware version is still undetermined, the value is
   set to the default hardware version for the Datacenter/Cluster/Host
   where the VM is provisioned.

This field is never updated to reflect the derived hardware version.
Instead, VirtualMachineStatus.HardwareVersion surfaces
the observed hardware version.

Please note, setting this field's value to N ensures a VM's hardware
version is equal to or greater than N. For example, if a VM's observed
hardware version is 10 and this field's value is 13, then the VM will be
upgraded to hardware version 13. However, if the observed hardware
version is 17 and this field's value is 13, no change will occur.

Several features are hardware version dependent, for example:

* NVMe Controllers                >= 14
* Dynamic Direct Path I/O devices >= 17

Please refer to https://kb.vmware.com/s/article/1003746 for a list of VM
hardware versions.

It is important to remember that a VM's hardware version may not be
downgraded and upgrading a VM deployed from an image based on an older
hardware version to a more recent one may result in unpredictable
behavior. In other words, please be careful when choosing to upgrade a
VM to a newer hardware version. |
| `instanceUUID` _string_ | InstanceUUID describes the desired Instance UUID for a VM.
If omitted, this field defaults to a random UUID.
This value is only used for the VM Instance UUID,
it is not used within cloudInit.
This identifier is used by VirtualCenter to uniquely identify all
virtual machine instances, including those that may share the same BIOS UUID. |
| `biosUUID` _string_ | BiosUUID describes the desired BIOS UUID for a VM.
If omitted, this field defaults to a random UUID.
When the bootstrap provider is Cloud-Init, this value is used as the
default value for spec.bootstrap.cloudInit.instanceID if it is omitted. |
| `guestID` _string_ | GuestID describes the desired guest operating system identifier for a VM.

The logic that determines the guest ID is as follows:

If this field is set, then its value is used.
Otherwise, if the VM is deployed from an OVF template that defines a
guest ID, then that value is used.
The guest ID from VirtualMachineClass used to deploy the VM is ignored.

For a complete list of supported values, please refer to
https://developer.broadcom.com/xapis/vsphere-web-services-api/latest/vim.vm.GuestOsDescriptor.GuestOsIdentifier.html.

Please note that some guest ID values may require a minimal hardware
version, which can be set using the `spec.minHardwareVersion` field.
To see the mapping between virtual hardware versions and the product
versions that support a specific guest ID, please refer to
https://knowledge.broadcom.com/external/article/315655/virtual-machine-hardware-versions.html.

Please note that this field is immutable after the VM is powered on.
To change the guest ID after the VM is powered on, the VM must be powered
off and then powered on again with the updated guest ID spec.

This field is required when the VM has any CD-ROM devices attached. |
| `promoteDisksMode` _[VirtualMachinePromoteDisksMode](#virtualmachinepromotedisksmode)_ | PromoteDisksMode describes the mode used to promote a VM's delta disks to
full disks. The available modes are:

- Disabled -- Do not promote disks.
- Online   -- Promote disks while the VM is powered on. VMs with
              snapshots do not support online promotion.
- Offline  -- Promote disks while the VM is powered off.

Please note, this field is ignored for encrypted VMs since they do not
use delta disks.

Defaults to Online. |
| `bootOptions` _[VirtualMachineBootOptions](#virtualmachinebootoptions)_ | BootOptions describes the settings that control the boot behavior of the
virtual machine. These settings take effect during the next power-on of the
virtual machine. |
| `currentSnapshotName` _string_ | CurrentSnapshotName represents the desired snapshot that the VM
should point to. This field can be specified to revert the VM
to a given snapshot. Once the virtual machine has been
successfully reverted to the desired snapshot, the value of
this field is cleared.

The value of this field must be the name of an existing
VirtualMachineSnapshot resource in the same namespace.

Reverting a virtual machine to a snapshot rolls back the data
and the configuration of the virtual machine to that of the
specified snapshot. The VirtualMachineSpec of the
VirtualMachine resource is replaced from the one stored with
the snapshot.

If the virtual machine is currently powered off, but you revert to
a snapshot that was taken while the VM was powered on, then the
VM will be automatically powered on during the revert.
Additionally, the VirtualMachineSpec will be updated to match
the power state from the snapshot (i.e., powered on). This can
be overridden by specifying the PowerState to PoweredOff in the
VirtualMachineSpec. |
| `groupName` _string_ | GroupName indicates the name of the VirtualMachineGroup to which this
VM belongs.

VMs that belong to a group do not drive their own placement, rather that
is handled by the group.

When this field is set to a valid group that contains this VM as a
member, an owner reference to that group is added to this VM.

When this field is deleted or changed, any existing owner reference to
the previous group will be removed from this VM. |
| `hardware` _[VirtualMachineHardwareSpec](#virtualmachinehardwarespec)_ | Hardware describes the VM's desired hardware. |
| `policies` _[PolicySpec](#policyspec) array_ | Policies describes a list of policies that should be explicitly applied
to this VM.

Please note, not all policies may be applied explicitly to a VM. Please
consult a policy to determine if it may be applied directly. For example,
the ComputePolicy object from the vsphere.policy.vmware.com API group
has a field named spec.type. Only ComputePolicy objects with
type=Optional may be applied explicitly to a VM.

Valid policy types are: ComputePolicy, AutomaticVMEvictionPolicy,
BestEffortRestartPolicy, ControlledRebalancingPolicy. |
| `cpu` _integer_ | CPU is the guest-visible vCPU count. Maps to ConfigSpec.NumCPUs.
When set, overrides the corresponding VirtualMachineClass hardware
value.

An increase can be applied while the VM is powered on when
cpuAdvanced.hotAddEnabled is already enabled on the live VM; a
decrease always requires power-off. |
| `memory` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Memory is the guest-visible memory in bytes (e.g. "8Gi"). Maps to
ConfigSpec.MemoryMB.
When set, overrides the corresponding VirtualMachineClass hardware
value.

An increase can be applied while the VM is powered on when
memoryAdvanced.hotAddEnabled is already enabled on the live VM; a
decrease always requires power-off. Note that enabling
memoryAdvanced.hotAddEnabled at the vSphere level is a necessary but
not sufficient condition: the guest OS and its drivers must also
support memory hot-add for the guest to recognize the additional
memory. Not all guest operating systems support this capability. |
| `resources` _[VirtualMachineResourcesSpec](#virtualmachineresourcesspec)_ | Resources describes the desired compute resource allocation for this VM.
When set, these values override the corresponding fields from the
VirtualMachineClass via field-level merge. |
| `cpuAdvanced` _[VirtualMachineCPUAdvancedSpec](#virtualmachinecpuadvancedspec)_ | CPUAdvanced describes advanced CPU scheduling and topology configuration
for this VM. |
| `memoryAdvanced` _[VirtualMachineMemoryAdvancedSpec](#virtualmachinememoryadvancedspec)_ | MemoryAdvanced describes advanced memory configuration for this VM. |

### VirtualMachineStatus



VirtualMachineStatus defines the observed state of a VirtualMachine instance.

_Appears in:_
- [VirtualMachine](#virtualmachine)

| Field | Description |
| --- | --- |
| `class` _[LocalObjectRef](#localobjectref)_ | Class is a reference to the VirtualMachineClass resource used to deploy
this VM. |
| `nodeName` _string_ | NodeName describes the observed name of the node where the VirtualMachine
is scheduled. |
| `powerState` _[VirtualMachinePowerState](#virtualmachinepowerstate)_ | PowerState describes the observed power state of the VirtualMachine. |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#condition-v1-meta) array_ | Conditions describes the observed conditions of the VirtualMachine. |
| `crypto` _[VirtualMachineCryptoStatus](#virtualmachinecryptostatus)_ | Crypto describes the observed state of the VirtualMachine's encryption
configuration. |
| `network` _[VirtualMachineNetworkStatus](#virtualmachinenetworkstatus)_ | Network describes the observed state of the VM's network configuration.
Please note much of the network status information is only available if
the guest has VM Tools installed. |
| `uniqueID` _string_ | UniqueID describes a unique identifier that is provided by the underlying
infrastructure provider, such as vSphere. |
| `biosUUID` _string_ | BiosUUID describes a unique identifier provided by the underlying
infrastructure provider that is exposed to the Guest OS BIOS as a unique
hardware identifier. |
| `instanceUUID` _string_ | InstanceUUID describes the unique instance UUID provided by the
underlying infrastructure provider, such as vSphere. |
| `volumes` _[VirtualMachineVolumeStatus](#virtualmachinevolumestatus) array_ | Volumes describes the observed state of the volumes that are intended to
be attached to the VirtualMachine. |
| `changeBlockTracking` _boolean_ | ChangeBlockTracking describes whether or not change block tracking is
enabled for the VirtualMachine. |
| `zone` _string_ | Zone describes the availability zone where the VirtualMachine has been
scheduled.

Please note this field may be empty when the cluster is not zone-aware. |
| `lastRestartTime` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#time-v1-meta)_ | LastRestartTime describes the last time the VM was restarted. |
| `hardwareVersion` _integer_ | HardwareVersion describes the VirtualMachine resource's observed
hardware version.

Please refer to VirtualMachineSpec.MinHardwareVersion for more
information on the topic of a VM's hardware version. |
| `storage` _[VirtualMachineStorageStatus](#virtualmachinestoragestatus)_ | Storage describes the observed state of the VirtualMachine's storage. |
| `volumeAttributesClassName` _string_ | VolumeAttributesClassName describes the observed name of the Kubernetes
VolumeAttributesClass resource (also known as the storage profile name)
that the VirtualMachine is configured to.

Please see VirtualMachineSpec.VolumeAttributesClassName for the desired
value.

This field is only reported when the storage policy mutability
capability is enabled and spec.volumeAttributesClassName is set. It is
reconciled from the storage policy that vCenter reports for the VM's home
directory, which is mapped to a VolumeAttributesClass that refers to that
policy, so it also reflects the outcome of the VM's
VirtualMachineInfraMigration, the resource with the same namespace and
name as the VM. Since more than one VolumeAttributesClass may refer to
the same storage policy, the one in spec.volumeAttributesClassName is
preferred, followed by the one this field already holds.

Once the field holds a different value than the spec, it is only
updated while the VM's VirtualMachineInfraMigrationReady condition is
True. It is not cleared once set, even if the
VirtualMachineInfraMigration is deleted, since it describes what the VM
is configured to, not the migration. |
| `provider` _[VirtualMachineProviderStatus](#virtualmachineproviderstatus)_ | Provider describes the observed state of the VirtualMachine from
the underlying infrastructure provider (vSphere/vCenter). |
| `currentSnapshot` _[VirtualMachineSnapshotReference](#virtualmachinesnapshotreference)_ | CurrentSnapshot describes the observed working snapshot of the VirtualMachine.
This field contains the name of the current snapshot. |
| `rootSnapshots` _[VirtualMachineSnapshotReference](#virtualmachinesnapshotreference) array_ | RootSnapshots represents the observed list of root snapshots of
a VM. Since each snapshot includes the list of its child
snapshots, these root snapshot references can effectively be
used to construct the entire snapshot chain of a virtual
machine. |
| `guest` _[VirtualMachineGuestStatus](#virtualmachinegueststatus)_ | Guest describes the observed state of the VM's guest. |
| `hardware` _[VirtualMachineHardwareStatus](#virtualmachinehardwarestatus)_ | Hardware describes the observed state of the VM's hardware. |
| `policies` _[PolicyStatus](#policystatus) array_ | Policies describes the observed policies applied to this VM. |
| `extraConfig` _KeyValuePair array_ | ExtraConfig reflects the effective VMX extraConfig applied to the VM,
merged from all sources: VM Image, VM Class, spec.network.interfaces[]
advanced properties, and spec.advanced.extraConfig.
This denotes the current configuration of the VM. |
| `affinity` _[VirtualMachineAffinityStatus](#virtualmachineaffinitystatus)_ | Affinity describes the VM Operator affinity policies that apply to
this VM and the VM's compliance with each. |

### VirtualMachineStorageStatus



VirtualMachineStorageStatus defines the observed state of a VirtualMachine's
storage.

_Appears in:_
- [VirtualMachineStatus](#virtualmachinestatus)

| Field | Description |
| --- | --- |
| `total` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Total describes the total storage space used by a VirtualMachine that
counts against the Namespace's storage quota.
This value is a sum of requested.disks + used.other. |
| `requested` _[VirtualMachineStorageStatusRequested](#virtualmachinestoragestatusrequested)_ | Requested describes the observed amount of storage requested by a
VirtualMachine. |
| `usage` _[VirtualMachineStorageStatusUsed](#virtualmachinestoragestatusused)_ | Used describes the observed amount of storage used by a VirtualMachine. |

### VirtualMachineStorageStatusRequested





_Appears in:_
- [VirtualMachineStorageStatus](#virtualmachinestoragestatus)

| Field | Description |
| --- | --- |
| `disks` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Disks describes the total storage space requested by a VirtualMachine's
disks. |

### VirtualMachineStorageStatusUsed





_Appears in:_
- [VirtualMachineStorageStatus](#virtualmachinestoragestatus)

| Field | Description |
| --- | --- |
| `disks` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Disks describes the total storage space used by a VirtualMachine's
disks. |
| `snapshots` _[VirtualMachineStorageStatusUsedSnapshotDetails](#virtualmachinestoragestatususedsnapshotdetails)_ | Snapshots describes the total storage space used by a VirtualMachine's
snapshots. |
| `other` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Other describes the total storage space used by the VirtualMachine's
non disk files, ex. the configuration file, swap space, logs, etc. |

### VirtualMachineStorageStatusUsedSnapshotDetails





_Appears in:_
- [VirtualMachineStorageStatusUsed](#virtualmachinestoragestatusused)

| Field | Description |
| --- | --- |
| `vm` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | VM describes the total storage space used by the VirtualMachine's
VirtualMachineSnapshot, including the space for snapshot's metadata,
memory file, delta disks, etc. |
| `volume` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Volume describes the total storage space used by the VirtualMachine's
VolumeSnapshot, including the space for first class disk(FCD)'s
delta disks. |


### VirtualMachineTemplateSpec



VirtualMachineTemplateSpec describes the data needed to create a VirtualMachine
from a template.

_Appears in:_
- [VirtualMachineReplicaSetSpec](#virtualmachinereplicasetspec)

| Field | Description |
| --- | --- |
| `metadata` _[ObjectMeta](#objectmeta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |
| `spec` _[VirtualMachineSpec](#virtualmachinespec)_ | Specification of the desired behavior of each replica virtual machine. |

### VirtualMachineVGPUDevice



VirtualMachineVGPUDevice describes one desired vGPU device.

_Appears in:_
- [VirtualMachineHardwareSpec](#virtualmachinehardwarespec)

| Field | Description |
| --- | --- |
| `name` _string_ | Name uniquely identifies the device within the VM's vGPU list. It must be
a DNS-1123 label. |
| `profileName` _string_ | ProfileName identifies the vGPU profile in the environment browser. |
| `type` _[VirtualMachineVGPUType](#virtualmachinevgputype)_ | Type identifies the vGPU vendor plugin. Only Nvidia is supported. It
matches status.hardware.vGPUs[].type. |
| `enableUVM` _boolean_ | EnableUVM controls whether Unified Virtual Memory is enabled for the
device. A change is applied only while the VM is powered off. |

### VirtualMachineVGPUMigrationType

_Underlying type:_ `string`



_Appears in:_
- [VirtualMachineHardwareVGPUStatus](#virtualmachinehardwarevgpustatus)


### VirtualMachineVGPUType

_Underlying type:_ `string`

VirtualMachineVGPUType is the vendor plugin of a vGPU device.

Only Nvidia is supported.

_Appears in:_
- [VGPUDevice](#vgpudevice)
- [VirtualMachineHardwareVGPUStatus](#virtualmachinehardwarevgpustatus)
- [VirtualMachineVGPUDevice](#virtualmachinevgpudevice)


### VirtualMachineVNUMATopologyStatus



VirtualMachineVNUMATopologyStatus describes the observed virtual NUMA topology
of the VM as reported by vSphere. vNUMA topology is a VM-level concept that
spans both CPU and memory; it is surfaced here as part of the CPU status because
NUMA nodes are primarily defined by their CPU core assignments.

_Appears in:_
- [VirtualMachineCPUAllocationStatus](#virtualmachinecpuallocationstatus)

| Field | Description |
| --- | --- |
| `coresPerNumaNode` _integer_ | CoresPerNumaNode describes the observed number of cores per vNUMA node.
When zero, vNUMA node sizing is determined automatically by vSphere.
Maps to VirtualMachineVirtualNumaInfo.coresPerNumaNode. |
| `autoCoresPerNumaNode` _boolean_ | AutoCoresPerNumaNode describes whether the number of cores per vNUMA
node is determined automatically by vSphere.
Maps to VirtualMachineVirtualNumaInfo.autoCoresPerNumaNode. |

### VirtualMachineVolume



VirtualMachineVolume represents a named volume in a VM.

_Appears in:_
- [VirtualMachineSpec](#virtualmachinespec)

| Field | Description |
| --- | --- |
| `name` _string_ | Name represents the volume's name. Must be a DNS_LABEL and unique within
the VM. |
| `persistentVolumeClaim` _[PersistentVolumeClaimVolumeSource](#persistentvolumeclaimvolumesource)_ | PersistentVolumeClaim represents a reference to a PersistentVolumeClaim
in the same namespace.

More information is available at
https://kubernetes.io/docs/concepts/storage/persistent-volumes#persistentvolumeclaims. |
| `removable` _boolean_ | Removable describes whether or not this volume may be removed from
spec.volumes. This is a safety measure that allows users to prevent the
accidental removal of disks from a VM that should not be removed, such as
the VM's boot disk(s).

Users may change this value at any time.

When deploying a VM, disks from the VM image are automatically marked as
removable=false in order to prevent the accidental removal of the disks
needed to boot the VM.

Defaults to true. |
| `applicationType` _[VolumeApplicationType](#volumeapplicationtype)_ | ApplicationType describes the type of application for which this volume
is intended to be used.

  - OracleRAC      -- The volume is configured with
                      diskMode=IndependentPersistent and
                      sharingMode=MultiWriter and attached to the first
                      SCSI controller with an available slot and
                      sharingMode=None. If no such controller exists,
                      a new ParaVirtual SCSI controller will be created
                      with sharingMode=None long as there are currently
                      three or fewer SCSI controllers.
  - MicrosoftWSFC  -- The volume is configured with
                      diskMode=IndependentPersistent and attached to a
                      SCSI controller with sharingMode=Physical.
                      If no such controller exists, a new ParaVirtual
                      SCSI controller will be created with
                      sharingMode=Physical as long as there are currently
                      three or fewer SCSI controllers. |
| `controllerBusNumber` _integer_ | ControllerBusNumber describes the bus number of the controller to which
this volume should be attached.

The bus number specifies a controller based on the value of the
controllerType field:

  - IDE  -- spec.hardware.ideControllers
  - NVME -- spec.hardware.nvmeControllers
  - SATA -- spec.hardware.sataControllers
  - SCSI -- spec.hardware.scsiControllers

If this and controllerType are both omitted, the volume will be attached
to the first available SCSI controller. If there is no SCSI controller
with an available slot, a new ParaVirtual SCSI controller will be added
as long as there are currently three or fewer SCSI controllers.

If the specified controller has no available slots, the request will be
denied. |
| `controllerType` _[VirtualControllerType](#virtualcontrollertype)_ | ControllerType describes the type of the controller to which this volume
should be attached.

Please keep in mind the number of volumes supported by the different
types of controllers:

  - IDE                -- 4 total (2 per controller)
  - NVME               -- 256 total (64 per controller)
  - SATA               -- 120 total (30 per controller)
  - SCSI (ParaVirtual) -- 256 total (64 per controller)
  - SCSI (BusLogic)    -- 60 total (15 per controller)
  - SCSI (LsiLogic)    -- 60 total (15 per controller)
  - SCSI (LsiLogicSAS) -- 60 total (15 per controller)

Please note, the number of supported volumes per SCSI controller may seem
off, but remember that a SCSI controller occupies a slot on its own bus.
Thus even though a ParaVirtual SCSI controller supports 65 targets and
the other types of SCSI controllers support 16 targets, one of the
targets is occupied by the controller itself.

Defaults to SCSI when controllerBusNumber is also omitted; otherwise the
default value is determined by the logic outlined in the description of
the controllerBusNumber field. |
| `diskMode` _[VolumeDiskMode](#volumediskmode)_ | DiskMode describes the desired mode to use when attaching the volume.

Please note, volumes attached as IndependentNonPersistent or
IndependentPersistent are not included in a VM's snapshots or backups.

Also, any data written to volumes attached as IndependentNonPersistent or
NonPersistent will be discarded when the VM is powered off.

When applicationType=OracleRAC or applicationType=MicrosoftWSFC, this
field defaults to IndependentPersistent.
Otherwise, defaults to Persistent. |
| `sharingMode` _[VolumeSharingMode](#volumesharingmode)_ | SharingMode describes the volume's desired sharing mode.

When applicationType=OracleRAC, this field defaults to MultiWriter.
Otherwise, defaults to None. |
| `unitNumber` _integer_ | UnitNumber describes the desired unit number for attaching the volume to
a storage controller.

When omitted, the next available unit number of the selected controller
is used.

This value must be unique for the controller referenced by the
controllerBusNumber and controllerType properties. If the value is
already used by another device, this volume will not be attached.

Please note the value 7 is invalid if controllerType=SCSI as 7 is the
unit number of the SCSI controller on its own bus. |

### VirtualMachineVolumeCryptoStatus





_Appears in:_
- [VirtualMachineVolumeStatus](#virtualmachinevolumestatus)

| Field | Description |
| --- | --- |
| `providerID` _string_ | ProviderID describes the provider ID used to encrypt the volume.
Please note, this field will be empty if the volume is not
encrypted. |
| `keyID` _string_ | KeyID describes the key ID used to encrypt the volume.
Please note, this field will be empty if the volume is not
encrypted. |

### VirtualMachineVolumeSource



VirtualMachineVolumeSource represents the source location of a volume to
mount. Only one of its members may be specified.

_Appears in:_
- [VirtualMachineVolume](#virtualmachinevolume)

| Field | Description |
| --- | --- |
| `persistentVolumeClaim` _[PersistentVolumeClaimVolumeSource](#persistentvolumeclaimvolumesource)_ | PersistentVolumeClaim represents a reference to a PersistentVolumeClaim
in the same namespace.

More information is available at
https://kubernetes.io/docs/concepts/storage/persistent-volumes#persistentvolumeclaims. |

### VirtualMachineVolumeStatus



VirtualMachineVolumeStatus defines the observed state of a
VirtualMachineVolume instance.

_Appears in:_
- [VirtualMachineStatus](#virtualmachinestatus)

| Field | Description |
| --- | --- |
| `name` _string_ | Name describes the name of the volume. |
| `controllerBusNumber` _integer_ | ControllerBusNumber describes the volume's observed controller bus
number. |
| `controllerType` _[VirtualControllerType](#virtualcontrollertype)_ | ControllerType describes the volume's observed controller type. |
| `unitNumber` _integer_ | UnitNumber describes the volume's observed unit number. |
| `type` _[VolumeType](#volumetype)_ | Type is the type of the attached volume. |
| `diskMode` _[VolumeDiskMode](#volumediskmode)_ | DiskMode describes the volume's observed disk mode. |
| `sharingMode` _[VolumeSharingMode](#volumesharingmode)_ | SharingMode describes the volume's observed sharing mode. |
| `provisioningMode` _[VolumeProvisioningMode](#volumeprovisioningmode)_ | ProvisioningMode describes the volume's observed provisioning mode.
This indicates whether the disk is thin-provisioned, thick-provisioned,
or thick-provisioned with eager zeroing. |
| `crypto` _[VirtualMachineVolumeCryptoStatus](#virtualmachinevolumecryptostatus)_ | Crypto describes the volume's encryption status. |
| `limit` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Limit describes the maximum, requested capacity of the volume. |
| `requested` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Requested describes the minimum, requested capacity of the volume.

Please note, this value is used when calculating a VM's impact to a
namespace's storage quota. |
| `used` _[Quantity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#quantity-resource-api)_ | Used describes the observed, non-shared size of the volume on disk.

For example, if this is a linked-clone's boot volume, this value
represents the space consumed by the linked clone, not the parent.

Another example is when a volume is thin-provisioned. The volume's
capacity may be 20Gi, but the actual usage on disk may only be a few
hundred mebibytes. |
| `attached` _boolean_ | Attached represents whether a volume has been successfully attached to
the VirtualMachine or not. |
| `diskUUID` _string_ | DiskUUID represents the underlying virtual disk UUID and is present when
attachment succeeds. |
| `error` _string_ | Error represents the last error seen when attaching or detaching a
volume.  Error will be empty if attachment succeeds. |

### VirtualMachineWebConsoleRequestSpec



VirtualMachineWebConsoleRequestSpec describes the desired state for a web
console request to a VM.

_Appears in:_
- [VirtualMachineWebConsoleRequest](#virtualmachinewebconsolerequest)

| Field | Description |
| --- | --- |
| `name` _string_ | Name is the name of a VM in the same Namespace as this web console
request. |
| `publicKey` _string_ | PublicKey is used to encrypt the status.response. This is expected to be a RSA OAEP public key in X.509 PEM format. |

### VirtualMachineWebConsoleRequestStatus



VirtualMachineWebConsoleRequestStatus describes the observed state of the
request.

_Appears in:_
- [VirtualMachineWebConsoleRequest](#virtualmachinewebconsolerequest)

| Field | Description |
| --- | --- |
| `response` _string_ | Response will be the authenticated ticket corresponding to this web console request. |
| `expiryTime` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.24/#time-v1-meta)_ | ExpiryTime is the time at which access via this request will expire. |
| `proxyAddr` _string_ | ProxyAddr describes the host address and optional port used to access
the VM's web console.

The value could be a DNS entry, IPv4, or IPv6 address, followed by an
optional port. For example, valid values include:

    DNS
        * host.com
        * host.com:6443

    IPv4
        * 1.2.3.4
        * 1.2.3.4:6443

    IPv6
        * 1234:1234:1234:1234:1234:1234:1234:1234
        * [1234:1234:1234:1234:1234:1234:1234:1234]:6443
        * 1234:1234:1234:0000:0000:0000:1234:1234
        * 1234:1234:1234::::1234:1234
        * [1234:1234:1234::::1234:1234]:6443

In other words, the field may be set to any value that is parsable
by Go's https://pkg.go.dev/net#ResolveIPAddr and
https://pkg.go.dev/net#ParseIP functions. |

### VolumeApplicationType

_Underlying type:_ `string`



_Appears in:_
- [VirtualMachineVolume](#virtualmachinevolume)


### VolumeDiskMode

_Underlying type:_ `string`



_Appears in:_
- [VirtualMachineVolume](#virtualmachinevolume)
- [VirtualMachineVolumeStatus](#virtualmachinevolumestatus)


### VolumeProvisioningMode

_Underlying type:_ `string`

VolumeProvisioningMode is the type used to express the
desired or observed provisioning mode for a virtual machine disk.

Its values are disk provisioning types.

_Appears in:_
- [VirtualMachineAdvancedSpec](#virtualmachineadvancedspec)
- [VirtualMachineVolumeStatus](#virtualmachinevolumestatus)
- [VolumeProvisioningModePolicy](#volumeprovisioningmodepolicy)


### VolumeProvisioningModePolicy



VolumeProvisioningModePolicy is a provisioning mode a class supplies to a
VM that leaves the field unset.

_Appears in:_
- [VirtualMachineClassAdvancedPolicy](#virtualmachineclassadvancedpolicy)
- [VirtualMachineClassZoneAdvancedPolicy](#virtualmachineclasszoneadvancedpolicy)

| Field | Description |
| --- | --- |
| `default` _[VolumeProvisioningMode](#volumeprovisioningmode)_ | Default is the default provisioning mode: Thin, Thick or ThickEagerZero.
If unset, the class supplies no default provisioning mode. |

### VolumeSharingMode

_Underlying type:_ `string`



_Appears in:_
- [VirtualMachineVolume](#virtualmachinevolume)
- [VirtualMachineVolumeStatus](#virtualmachinevolumestatus)


### VolumeType

_Underlying type:_ `string`

VolumeType describes the type of a VirtualMachine volume.

_Appears in:_
- [VirtualMachineImageCacheFileStatus](#virtualmachineimagecachefilestatus)
- [VirtualMachineVolumeStatus](#virtualmachinevolumestatus)

