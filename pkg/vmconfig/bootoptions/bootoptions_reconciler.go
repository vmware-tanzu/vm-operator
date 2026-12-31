// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package bootoptions

import (
	"context"
	"fmt"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/network"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/pkg/util/resize"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig"
)

type reconciler struct{}

var _ vmconfig.Reconciler = reconciler{}

func New() vmconfig.Reconciler {
	return reconciler{}
}

func (r reconciler) Name() string {
	return "bootoptions"
}

func (r reconciler) OnResult(
	_ context.Context,
	_ *vmopv1.VirtualMachine,
	_ mo.VirtualMachine,
	_ error) error {
	return nil
}

// Reconcile configures the VM's boot options.
func Reconcile(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vimClient *vim25.Client,
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	return New().Reconcile(ctx, k8sClient, vimClient, vm, moVM, configSpec)
}

func (r reconciler) Reconcile(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vimClient *vim25.Client,
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	if ctx == nil {
		panic("context is nil")
	}
	if k8sClient == nil {
		panic("k8sClient is nil")
	}
	if vimClient == nil {
		panic("vimClient is nil")
	}
	if vm == nil {
		panic("vm is nil")
	}
	if configSpec == nil {
		panic("configSpec is nil")
	}

	ci := vimtypes.VirtualMachineConfigInfo{}
	if moVM.Config != nil {
		ci = *moVM.Config
	}

	vmBootOptions := &vmopv1.VirtualMachineBootOptions{}
	if vm.Spec.BootOptions != nil {
		vmBootOptions = vm.Spec.BootOptions
	}

	var csBootOptions vimtypes.VirtualMachineBootOptions
	if configSpec.BootOptions != nil {
		csBootOptions = *configSpec.BootOptions
	}

	if vmBootOptions.BootDelay != nil {
		csBootOptions.BootDelay = vmBootOptions.BootDelay.Duration.Milliseconds()
	}

	if vmBootOptions.BootRetry != "" {
		csBootOptions.BootRetryEnabled = ptr.To(vmBootOptions.BootRetry == vmopv1.VirtualMachineBootOptionsBootRetryEnabled)
	}

	if vmBootOptions.BootRetryDelay != nil {
		csBootOptions.BootRetryDelay = vmBootOptions.BootRetryDelay.Duration.Milliseconds()
	}

	if vmBootOptions.EFISecureBoot != "" {
		csBootOptions.EfiSecureBootEnabled = ptr.To(vmBootOptions.EFISecureBoot == vmopv1.VirtualMachineBootOptionsEFISecureBootEnabled)
	}

	var networkBootProtocol string
	switch vmBootOptions.NetworkBootProtocol {
	case vmopv1.VirtualMachineBootOptionsNetworkBootProtocolIP6:
		networkBootProtocol = string(vimtypes.VirtualMachineBootOptionsNetworkBootProtocolTypeIpv6)
	case vmopv1.VirtualMachineBootOptionsNetworkBootProtocolIP4:
		networkBootProtocol = string(vimtypes.VirtualMachineBootOptionsNetworkBootProtocolTypeIpv4)
	default:
	}
	csBootOptions.NetworkBootProtocol = networkBootProtocol

	bootOrder, err := reconcileBootOrder(ctx, k8sClient, vm, moVM, vmBootOptions, ci)
	if err != nil {
		return err
	}

	csBootOptions.BootOrder = bootOrder
	cs := vimtypes.VirtualMachineConfigSpec{
		BootOptions: &csBootOptions,
	}

	resize.CompareBootOptions(ci, cs, configSpec)

	return nil
}

func reconcileBootOrder(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	vmBootOptions *vmopv1.VirtualMachineBootOptions,
	ci vimtypes.VirtualMachineConfigInfo) ([]vimtypes.BaseVirtualMachineBootOptionsBootableDevice, error) {

	if len(vmBootOptions.BootOrder) == 0 {
		return nil, nil
	}

	devices := object.VirtualDeviceList(ci.Hardware.Device)
	allDisks := devices.SelectByType((*vimtypes.VirtualDisk)(nil))
	allCdrom := devices.SelectByType((*vimtypes.VirtualCdrom)(nil))

	var bootOrder []vimtypes.BaseVirtualMachineBootOptionsBootableDevice
	for _, bd := range vmBootOptions.BootOrder {
		switch bd.Type {
		case vmopv1.VirtualMachineBootOptionsBootableDiskDevice:
			// Get list of volumes from vm.status.volumes and search
			// for volume with matching name and get UUID of volume.
			var volUUID string
			for _, v := range vm.Status.Volumes {
				if v.Name == bd.Name {
					volUUID = v.DiskUUID
					break
				}
			}

			if volUUID == "" {
				return nil, fmt.Errorf("unable to locate disk matching name %q", bd.Name)
			}
			// Search ConfigInfo for disk with matching UUID and obtain
			// device key.
			var (
				diskUUID string
				bdd      *vimtypes.VirtualMachineBootOptionsBootableDiskDevice
			)
			for _, d := range allDisks {
				vd := d.(*vimtypes.VirtualDisk)
				switch tb := vd.Backing.(type) {
				case *vimtypes.VirtualDiskSeSparseBackingInfo:
					diskUUID = tb.Uuid
				case *vimtypes.VirtualDiskSparseVer1BackingInfo:
					// No UUID for this backing type.
					continue
				case *vimtypes.VirtualDiskSparseVer2BackingInfo:
					diskUUID = tb.Uuid
				case *vimtypes.VirtualDiskFlatVer1BackingInfo:
					// No UUID for this backing type.
					continue
				case *vimtypes.VirtualDiskFlatVer2BackingInfo:
					diskUUID = tb.Uuid
				case *vimtypes.VirtualDiskLocalPMemBackingInfo:
					diskUUID = tb.Uuid
				case *vimtypes.VirtualDiskRawDiskMappingVer1BackingInfo:
					diskUUID = tb.Uuid
				case *vimtypes.VirtualDiskRawDiskVer2BackingInfo:
					diskUUID = tb.Uuid
				case *vimtypes.VirtualDiskPartitionedRawDiskVer2BackingInfo:
					diskUUID = tb.Uuid
				}
				if pkgutil.DiskUUIDKey(volUUID) == pkgutil.DiskUUIDKey(diskUUID) {
					bdd = &vimtypes.VirtualMachineBootOptionsBootableDiskDevice{
						DeviceKey: vd.Key,
					}
					break
				}
			}

			if bdd == nil {
				return nil, fmt.Errorf("unable to locate a disk matching UUID %q", volUUID)
			}
			bootOrder = append(bootOrder, bdd)
		case vmopv1.VirtualMachineBootOptionsBootableNetworkDevice:
			if vm.Spec.Network == nil {
				return nil, fmt.Errorf("spec.network is not defined for VM %q", vm.NamespacedName())
			}
			// Get list of Network Interfaces from vm.spec.network.interfaces
			// and search for interface with matching name and get its index.
			ifaceIdx := -1
			for i, iface := range vm.Spec.Network.Interfaces {
				if iface.Name == bd.Name {
					ifaceIdx = i
					break
				}
			}

			if ifaceIdx == -1 {
				return nil, fmt.Errorf("unable to locate a network interface matching name %q in spec.network", bd.Name)
			}

			logger := pkglog.FromContextOrDefault(ctx)
			vmCtx := pkgctx.VirtualMachineContext{
				Context: ctx,
				Logger:  logger,
				VM:      vm,
			}

			// Get map which maps device keys to index in vm.spec.network.interfaces.
			// Boot-order device selection must use the authoritative exact-only map
			// only: the second (name-resolution) return may carry relaxed fallback
			// entries for numbered interfaces and must never point boot at hardware.
			networkDeviceKeysToSpecIdx, _ := network.MapEthernetDevicesToSpecIdx(vmCtx, k8sClient, moVM)

			// Search map for index matching the one found above. If found, then we
			// have our target deviceKey. We can then append the correct
			// VirtualMachineBootOptionsBootableEthernetDevice to bootOrder.
			var bed *vimtypes.VirtualMachineBootOptionsBootableEthernetDevice
			for deviceKey, specIdx := range networkDeviceKeysToSpecIdx {
				if specIdx == ifaceIdx {
					bed = &vimtypes.VirtualMachineBootOptionsBootableEthernetDevice{
						DeviceKey: deviceKey,
					}
					break
				}
			}

			if bed == nil {
				// G13/I15: an interface carrying a unit number (feature enabled)
				// resolves only at its declared slot (MapEthernetDevicesToSpecIdx
				// is exact-only for numbered interfaces), so a miss means the
				// declared slot holds no device yet. That happens for an
				// interface added while the VM is powered on (admitted, but its
				// device is not added until the next power-off), during the
				// powered-off reconcile that adds or renumbers the device (this
				// runs against the pre-Reconfigure hardware), and for a numbered
				// interface backed by an SR-IOV card (outside the unit-number
				// band until SR-IOV support lands): treat it as not-yet-converged by
				// skipping this boot-order entry — leaving the rest of the boot
				// order intact — rather than failing every reconcile for the
				// whole window. The steady-state divergence is already surfaced
				// by the T036 VirtualMachineHardwareNICsVerified condition; no
				// boot-options-specific Event or condition is added here.
				//
				// An UN-numbered interface's miss is not explainable by an
				// in-flight unitNumber change (it resolves via CR/zip fallback
				// exactly as before this feature), so it remains a hard error:
				// its device should exist, and booting an entry that cannot be
				// located is a real configuration problem.
				if u := vmopv1util.NICInterfaceUnitNumber(
					&vm.Spec.Network.Interfaces[ifaceIdx],
					pkgcfg.FromContext(ctx).Features.VMNetworkUnitNumbers); u != nil {

					pkglog.FromContextOrDefault(ctx).V(4).Info(
						"Skipping boot order entry: no device at the interface's declared unit number yet",
						"interface", bd.Name,
						"unitNumber", *u)
					continue
				}

				return nil, fmt.Errorf("unable to locate network interface matching name %q", bd.Name)
			}
			bootOrder = append(bootOrder, bed)
		case vmopv1.VirtualMachineBootOptionsBootableCDRomDevice:
			// If there is a CD-ROM device then append the type to the
			// ConfigSpec boot order. No need to specify device key. The
			// first one will be used.
			if len(allCdrom) == 0 {
				return nil, fmt.Errorf("no cdrom device found")
			}
			bootOrder = append(bootOrder, &vimtypes.VirtualMachineBootOptionsBootableCdromDevice{})
		default:
			return nil, fmt.Errorf("unsupported bootable device type: %q", bd.Type)
		}
	}

	return bootOrder, nil
}
