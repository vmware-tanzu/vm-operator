// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"fmt"

	"github.com/vmware/govmomi/object"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	pkgvol "github.com/vmware-tanzu/vm-operator/pkg/util/volumes"
)

func updateVirtualDiskDeviceChanges(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client,
	virtualDisks object.VirtualDeviceList) ([]vimtypes.BaseVirtualDeviceConfigSpec, error) {

	advanced := vmCtx.VM.Spec.Advanced
	if advanced == nil {
		return nil, nil
	}

	capacity := advanced.BootDiskCapacity
	if capacity == nil || capacity.IsZero() {
		return nil, nil
	}

	// Skip resizing ISO VMs with attached CD-ROMs as their boot disks are FCDs
	// and should be managed by PVCs.
	if hw := vmCtx.VM.Spec.Hardware; hw != nil && len(hw.Cdrom) > 0 {
		return nil, nil
	}

	// Skip resizing direct boot VMs, as they boot from a kernel and initrds and
	// have no boot disk. Any disks they have are data disks managed by PVCs.
	directBoot, err := isDirectBootVM(vmCtx, k8sClient)
	if err != nil {
		return nil, err
	}
	if directBoot {
		return nil, nil
	}

	var deviceChanges []vimtypes.BaseVirtualDeviceConfigSpec
	found := false
	for _, vmDevice := range virtualDisks {
		vmDisk, ok := vmDevice.(*vimtypes.VirtualDisk)
		if !ok {
			continue
		}

		// Assume the first disk as the boot disk. We can make this smarter by
		// looking at the disk path or whatever else later.
		// TODO: De-dupe this with resizeBootDiskDeviceChange() in the clone path.

		newCapacityInBytes := capacity.Value()

		bootDisk, pvcName := getBootDiskInfo(vmCtx)

		// A linked clone, or a disk with a snapshot, cannot be extended. The
		// capacity is not applied after the VM is deployed.
		if bootDisk != nil && (bootDisk.LinkedClone || bootDisk.Snapshot) {
			vmCtx.Logger.Info(
				"Skipping spec.advanced.bootDiskCapacity since the boot "+
					"disk is a linked clone or has a snapshot",
				"linkedClone", bootDisk.LinkedClone,
				"snapshot", bootDisk.Snapshot,
				"requestedBytes", capacity.Value(),
				"currentBytes", vmDisk.CapacityInBytes)
			return nil, nil
		}

		// Once the boot disk has a PVC, the PVC is the source of truth for the
		// size of the disk, like any other disk.
		if pvcName != "" {
			if newCapacityInBytes > vmDisk.CapacityInBytes {
				vmCtx.Logger.Info(
					"Ignoring spec.advanced.bootDiskCapacity since the boot "+
						"disk has a PVC, resize the PVC instead",
					"pvcName", pvcName,
					"requestedBytes", newCapacityInBytes,
					"currentBytes", vmDisk.CapacityInBytes)
			}
			return nil, nil
		}

		if newCapacityInBytes < vmDisk.CapacityInBytes {
			err := fmt.Errorf("cannot shrink boot disk from %d bytes to %d bytes",
				vmDisk.CapacityInBytes, newCapacityInBytes)
			return nil, err
		}

		if vmDisk.CapacityInBytes < newCapacityInBytes {
			vmDisk.CapacityInBytes = newCapacityInBytes
			deviceChanges = append(deviceChanges, &vimtypes.VirtualDeviceConfigSpec{
				Operation: vimtypes.VirtualDeviceConfigSpecOperationEdit,
				Device:    vmDisk,
			})
		}

		found = true
		break
	}

	if !found {
		return nil, fmt.Errorf("could not find the boot disk to change capacity")
	}

	return deviceChanges, nil
}

// isDirectBootVM returns true if the VM boots from a kernel and initrds. vCenter
// may not return config.directBootInfo for such a VM, so also check whether the
// VM's image is a blob image.
func isDirectBootVM(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client) (bool, error) {

	if config := vmCtx.MoVM.Config; config != nil && config.DirectBootInfo != nil {
		return true, nil
	}
	return vmopv1util.IsImageRefBlob(vmCtx, k8sClient, *vmCtx.VM)
}

// getBootDiskInfo returns the first disk, which is assumed to be the boot disk,
// and the name of the PVC that backs it, if any. The disk is nil if the VM has
// no disks.
func getBootDiskInfo(
	vmCtx pkgctx.VirtualMachineContext) (*pkgvol.VirtualDiskInfo, string) {

	info := pkgvol.GetVolumeInfoFromVM(vmCtx.VM, vmCtx.MoVM)
	if len(info.Disks) == 0 {
		return nil, ""
	}

	disk := info.Disks[0]
	vol := info.Volumes[disk.Target.String()]
	if vol == nil || vol.PersistentVolumeClaim == nil {
		return &disk, ""
	}

	return &disk, vol.PersistentVolumeClaim.ClaimName
}
