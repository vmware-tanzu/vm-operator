# Data Model: SR-IOV NIC Support

- **Spec**: [`spec.md`](./spec.md)

All changes are in `vmoperator.vmware.com/v1alpha6`, which is not released.

## Spec: `spec.network.interfaces[].sriov`

```go
// VirtualMachineNetworkInterfaceSRIOVSpec configures an SR-IOV interface.
//
// +kubebuilder:validation:XValidation:rule="[has(self.physicalFunctionID), has(self.autoSelectPF) && self.autoSelectPF, has(self.dvx)].filter(m, m).size() <= 1",message="only one of physicalFunctionID, autoSelectPF, or dvx may be set"
type VirtualMachineNetworkInterfaceSRIOVSpec struct {
	// +optional
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]$`

	// PhysicalFunctionID is the PCI address of the physical function that
	// backs this interface, for example "0000:31:00.2". The address is
	// specific to a host: the VM can only run on a host that has an SR-IOV
	// enabled physical function at this address.
	PhysicalFunctionID string `json:"physicalFunctionID,omitempty"`

	// +optional

	// AutoSelectPF lets vSphere select the physical function each time the
	// VM is powered on, from the SR-IOV enabled uplinks of the switch to
	// which the interface is connected.
	AutoSelectPF *bool `json:"autoSelectPF,omitempty"`

	// +optional

	// DVX backs this interface with a Device Virtualization Extensions
	// device class.
	DVX *VirtualMachineDVXSpec `json:"dvx,omitempty"`

	// +optional

	// AllowGuestOSMTUChange allows the guest to change the MTU of this
	// interface. If unset, the current setting of the device is kept, and a
	// new device uses the vSphere default.
	AllowGuestOSMTUChange *bool `json:"allowGuestOSMTUChange,omitempty"`
}

// VirtualMachineDVXSpec identifies a DVX device.
type VirtualMachineDVXSpec struct {
	// +required
	// +kubebuilder:validation:MinLength=1

	// DeviceClass is the name of the DVX device class.
	DeviceClass string `json:"deviceClass"`

	// +optional
	// +listType=map
	// +listMapKey=key

	// ConfigParams are the parameters of the device class.
	ConfigParams []vmopv1common.KeyValuePair `json:"configParams,omitempty"`
}
```

- `VirtualMachineNetworkInterfaceSpec` gets `SRIOV *VirtualMachineNetworkInterfaceSRIOVSpec` with JSON name `sriov`, and this rule: `!has(self.sriov) || (has(self.type) && self.type == 'SRIOV')`.
- The field is on the VM interface type, not on `VirtualMachineNetworkInterfaceTemplate`, because classes also use the template and class support is a non-goal.
- `autoSelectPF: false` is the same as unset.
- `VirtualMachineDVXSpec` is new. v18 expected to share it with a PCI device API that is not in this repository.

## Number of interfaces

`spec.network.interfaces` changes from `MaxItems=10` to `MaxItems=138` (10 + 128). The webhook applies the limits for each kind:

| Check | Limit |
|---|---|
| Interfaces with a type other than `SRIOV`, or no type | 10 |
| `SRIOV` interfaces plus `spec.hardware` PCI passthrough devices, hardware version below 20 | 16 |
| The same, hardware version 20 or later, or not known | 128 |

Older API versions also have `MaxItems=10`. They get the same new value. Otherwise, a client of an older version could not update a VM that has more than 10 interfaces.

## Mode to vSphere

| Spec | `VirtualSriovEthernetCard` |
|---|---|
| `physicalFunctionID: X` | `SriovBacking.PhysicalFunctionBacking.Id = X` |
| `autoSelectPF: true` | `SriovBacking.PhysicalFunctionBacking.Id = "Automatic-0000:00:00.0"` |
| `dvx` | `DvxBackingInfo`; `SriovBacking` unset |
| no mode, class has an SR-IOV card | the class backing, unchanged |
| no mode, no class card | same as `autoSelectPF: true` |

For the PF backing, `DeviceId` is `"0"`, `VendorId` is `0` and `SystemId` is `"BYPASS"`. The host forces these values. The VF backing is always unset.

## When a live card agrees with the spec

| Spec | Live card agrees when |
|---|---|
| `physicalFunctionID: X` | PF id is `X`, ignoring case. `Automatic-X` does not agree. |
| `autoSelectPF: true` | PF id starts with `Automatic-`, with any address after it |
| `dvx` | same device class and same parameters, in any order |
| no mode | always |
| `allowGuestOSMTUChange` set | same value, unset on the card counts as `false` |

## Status: `status.network.interfaces[].sriov`

```go
type VirtualMachineNetworkInterfaceSRIOVStatus struct {
	// +optional
	PhysicalFunctionID string `json:"physicalFunctionID,omitempty"`
	// +optional
	PhysicalFunctionDeviceName string `json:"physicalFunctionDeviceName,omitempty"`
	// +optional
	VirtualFunctionID string `json:"virtualFunctionID,omitempty"`
}
```

- `physicalFunctionID` has no `Automatic-` prefix. It is unset when no PF is assigned (`Automatic-0000:00:00.0`).
- `virtualFunctionID` is a PCI address. v18 had an integer.
- As for other interface status, an entry exists only when VMware Tools reports the interface.
- vSphere 8.0.3 did not report the VF of a powered-on VM (`research.md`, R5), so `virtualFunctionID` can be empty.

## Conditions

No new condition type. `VirtualMachineNetworkConfigSynced` uses its existing reasons:

| Case | Status / reason |
|---|---|
| Change waits for power-off | `False` / `PowerOffRequired` |
| vSphere rejects the reconfigure | `False` / `NetworkConfigError`, with the vSphere message |
| Live card agrees | `True`, if other NIC settings are also synced |

Create and power-on failures use the existing VM create and power-on error reporting.

## Feature version

`FeatureVersionSRIOV` (32) is added after `FeatureVersionNICUnitNumbers` (16). `FeatureVersionAll` becomes 63.

## Conversion

v1alpha5 and older do not have `sriov`. It is restored by interface name, the same as `vmxnet3`.

## Examples

Existing pinned VM, after the backfill:

```yaml
spec:
  network:
    interfaces:
    - name: eth1
      type: SRIOV
      sriov:
        physicalFunctionID: "0000:31:00.2"
        allowGuestOSMTUChange: true
status:
  network:
    interfaces:
    - name: eth1
      sriov:
        physicalFunctionID: "0000:31:00.2"
        physicalFunctionDeviceName: vmnic4
```

Automatic selection:

```yaml
spec:
  network:
    interfaces:
    - name: eth1
      type: SRIOV
      sriov:
        autoSelectPF: true
status:
  network:
    interfaces:
    - name: eth1
      sriov:
        physicalFunctionID: "0000:4b:00.0"   # selected at power-on
        physicalFunctionDeviceName: vmnic6
```

DVX:

```yaml
spec:
  network:
    interfaces:
    - name: eth1
      type: SRIOV
      sriov:
        dvx:
          deviceClass: com.example.nic
          configParams:
          - key: mode
            value: fast
```
