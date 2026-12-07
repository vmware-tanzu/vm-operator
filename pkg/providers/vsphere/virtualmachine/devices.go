// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	vimtypes "github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

const (
	// A negative device range is traditionally used.
	pciDevicesStartDeviceKey      = int32(-200)
	instanceStorageStartDeviceKey = int32(-300)

	// pvcPlacementDeviceKeyOffset is how far past the lowest device key already
	// in a placement ConfigSpec the placement-only PVC disks begin. No fixed
	// range can be assumed free, since the ConfigSpec carries devices from the
	// VM class, whose keys are authored outside this repository. Device keys are
	// negative by convention, so this is subtracted rather than added.
	pvcPlacementDeviceKeyOffset = int32(1000)
)

func CreatePCIPassThroughDevice(deviceKey int32, backingInfo vimtypes.BaseVirtualDeviceBackingInfo) vimtypes.BaseVirtualDevice {
	device := &vimtypes.VirtualPCIPassthrough{
		VirtualDevice: vimtypes.VirtualDevice{
			Key:     deviceKey,
			Backing: backingInfo,
		},
	}
	return device
}

// CreatePCIDevicesFromConfigSpec creates vim25 VirtualDevices from the specified list of PCI devices from the VM Class ConfigSpec.
func CreatePCIDevicesFromConfigSpec(pciDevsFromConfigSpec []*vimtypes.VirtualPCIPassthrough) []vimtypes.BaseVirtualDevice {
	devices := make([]vimtypes.BaseVirtualDevice, 0, len(pciDevsFromConfigSpec))

	deviceKey := pciDevicesStartDeviceKey

	for i := range pciDevsFromConfigSpec {
		dev := pciDevsFromConfigSpec[i]
		dev.Key = deviceKey
		devices = append(devices, dev)
		deviceKey--
	}

	return devices
}

// CreatePCIDevicesFromVMClass creates vim25 VirtualDevices from the default PCI
// devices of the VM Class hardware, one device for each item.
func CreatePCIDevicesFromVMClass(hardware vmopv1.VirtualMachineClassHardware) []vimtypes.BaseVirtualDevice {
	vGPUs := hardware.VGPUs.GetDefault()
	dynamicDirectPathIODevices := hardware.DynamicDirectPathIODevices.GetDefault()

	devices := make([]vimtypes.BaseVirtualDevice, 0, len(vGPUs)+len(dynamicDirectPathIODevices))

	deviceKey := pciDevicesStartDeviceKey

	for _, vGPU := range vGPUs {
		backingInfo := &vimtypes.VirtualPCIPassthroughVmiopBackingInfo{
			Vgpu: vGPU.ProfileName,
		}
		dev := CreatePCIPassThroughDevice(deviceKey, backingInfo)
		devices = append(devices, dev)
		deviceKey--
	}

	for _, dynamicDirectPath := range dynamicDirectPathIODevices {
		allowedDev := vimtypes.VirtualPCIPassthroughAllowedDevice{
			VendorId: int32(dynamicDirectPath.VendorID), //nolint:gosec // disable G115
			DeviceId: int32(dynamicDirectPath.DeviceID), //nolint:gosec // disable G115
		}
		backingInfo := &vimtypes.VirtualPCIPassthroughDynamicBackingInfo{
			AllowedDevice: []vimtypes.VirtualPCIPassthroughAllowedDevice{allowedDev},
			CustomLabel:   dynamicDirectPath.CustomLabel,
		}
		dev := CreatePCIPassThroughDevice(deviceKey, backingInfo)
		devices = append(devices, dev)
		deviceKey--
	}

	return devices
}

func CreateInstanceStorageDiskDevices(isVolumes []vmopv1.VirtualMachineVolume) []vimtypes.BaseVirtualDevice {
	devices := make([]vimtypes.BaseVirtualDevice, 0, len(isVolumes))
	deviceKey := instanceStorageStartDeviceKey

	for _, volume := range isVolumes {
		device := &vimtypes.VirtualDisk{
			CapacityInBytes: volume.PersistentVolumeClaim.InstanceVolumeClaim.Size.Value(),
			VirtualDevice: vimtypes.VirtualDevice{
				Key: deviceKey,
				Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
					ThinProvisioned: ptr.To(false),
				},
			},
			VDiskId: &vimtypes.ID{
				Id: constants.InstanceStorageVDiskID,
			},
		}
		devices = append(devices, device)
		deviceKey--
	}

	return devices
}
