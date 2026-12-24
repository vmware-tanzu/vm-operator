// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"fmt"

	vimtypes "github.com/vmware/govmomi/vim25/types"

	corev1 "k8s.io/api/core/v1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/storage"
	"github.com/vmware-tanzu/vm-operator/pkg/util"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

// CreateConfigSpec returns an initial ConfigSpec that is created by overlaying the
// base ConfigSpec with VM Class spec and other arguments.
// TODO: We eventually need to de-dupe much of this with the ConfigSpec manipulation that's later done
// in the "update" pre-power on path. That operates on a ConfigInfo so we'd need to populate that from
// the config we build here.
func CreateConfigSpec(
	vmCtx pkgctx.VirtualMachineContext,
	configSpec vimtypes.VirtualMachineConfigSpec,
	vmClassSpec vmopv1.VirtualMachineClassSpec,
	vmImageStatus vmopv1.VirtualMachineImageStatus) vimtypes.VirtualMachineConfigSpec {

	configSpec.Name = vmCtx.VM.Name
	if configSpec.Annotation == "" {
		// If the class ConfigSpec doesn't specify any annotations, set the default one.
		configSpec.Annotation = constants.VCVMAnnotation
	}
	// Explicit size defaults take precedence over values in the config spec.
	if q := vmopv1.ClassResourceDefaultOrNil(vmClassSpec.CPU); q != nil {
		configSpec.NumCPUs = int32(q.Value()) //nolint:gosec // validated as an int32 vCPU count
	}
	if q := vmopv1.ClassResourceDefaultOrNil(vmClassSpec.Memory); q != nil {
		configSpec.MemoryMB = MemoryQuantityToMb(*q)
	}
	adjustClassVNUMA(vmCtx, vmClassSpec, &configSpec)
	configSpec.ManagedBy = &vimtypes.ManagedByInfo{
		ExtensionKey: vmopv1.ManagedByExtensionKey,
		Type:         vmopv1.ManagedByExtensionType,
	}

	if pkgcfg.FromContext(vmCtx).Features.ExtensionCompatConstraint {
		configSpec.ExtensionCompatibilityConstraint = extensionCompatibilityConstraintSet()
	} else {
		configSpec.ExtensionCompatibilityConstraint = nil
	}

	// Ensure ExtraConfig contains the name/namespace of the VM's Kubernetes
	// resource.
	configSpec.ExtraConfig = util.OptionValues(configSpec.ExtraConfig).Merge(
		&vimtypes.OptionValue{
			Key:   constants.ExtraConfigVMServiceNamespacedName,
			Value: vmCtx.VM.NamespacedName(),
		},
	)

	// Ensure ExtraConfig contains the VM Class's reservation profile if set.
	if id := vmopv1.ClassProfileDefault(vmClassSpec.ReservedProfileName); id != "" {
		configSpec.ExtraConfig = util.OptionValues(configSpec.ExtraConfig).Merge(
			&vimtypes.OptionValue{
				Key:   constants.ExtraConfigReservedProfileID,
				Value: id,
			},
		)
	}

	// spec.biosUUID is only set when creating a VM and is immutable.
	// This field should not be updated for existing VMs.
	if id := vmCtx.VM.Spec.BiosUUID; id != "" {
		configSpec.Uuid = id
	}
	// spec.instanceUUID is only set when creating a VM and is immutable.
	// This field should not be updated for existing VMs.
	if id := vmCtx.VM.Spec.InstanceUUID; id != "" {
		configSpec.InstanceUuid = id
	}

	// If VM Spec guestID is specified, initially set the guest ID in ConfigSpec
	// to ensure VM is created with the expected guest ID.
	if guestID := vmCtx.VM.Spec.GuestID; guestID != "" {
		configSpec.GuestId = guestID
	}

	hardwareVersion := vmopv1util.DetermineHardwareVersion(
		*vmCtx.VM, configSpec, vmImageStatus)
	if hardwareVersion.IsValid() {
		configSpec.Version = hardwareVersion.String()
	}

	if bootOptions := vmCtx.VM.Spec.BootOptions; bootOptions != nil &&
		(bootOptions.Firmware == vmopv1.VirtualMachineBootOptionsFirmwareTypeBIOS ||
			bootOptions.Firmware == vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI) {

		configSpec.Firmware = string(bootOptions.Firmware)
	} else if vmImageStatus.Firmware != "" {
		// Use the image's firmware type if present.
		// This is necessary until the vSphere UI can support creating VM Classes with
		// an empty/nil firmware type. Since VM Classes created via the vSphere UI always has
		// a non-empty firmware value set, this can cause VM boot failures.
		// TODO: Use image firmware only when the class config spec has an empty firmware type.
		configSpec.Firmware = vmImageStatus.Firmware
	}

	if advanced := vmCtx.VM.Spec.Advanced; advanced != nil && advanced.ChangeBlockTracking != nil {
		configSpec.ChangeTrackingEnabled = advanced.ChangeBlockTracking
	}

	// Populate the CPU reservation and limits in the ConfigSpec if the class
	// specifies any.
	setClassAllocation(
		&configSpec.CpuAllocation,
		nonZeroMHzDefault(vmClassSpec.Resources.Requests.CPUFrequency),
		nonZeroMHzDefault(vmClassSpec.Resources.Limits.CPUFrequency))

	// Populate the memory reservation and limits in the ConfigSpec if the
	// class specifies any.
	setClassAllocation(
		&configSpec.MemoryAllocation,
		memoryMbDefault(vmClassSpec.Resources.Requests.Memory),
		memoryMbDefault(vmClassSpec.Resources.Limits.Memory))

	// A class that names a shares default supplies it; otherwise the level
	// stays Normal.
	if s := vmClassSpec.Resources.Shares; s != nil {
		if info := classSharesInfo(s.CPU); info != nil {
			configSpec.CpuAllocation.Shares = info
		}
		if info := classSharesInfo(s.Memory); info != nil {
			configSpec.MemoryAllocation.Shares = info
		}
	}

	return configSpec
}

// setClassAllocation sets the class's typed reservation and limit on an
// allocation.
//
// When the class ConfigSpec has an allocation, the typed values are laid over
// it, so that its shares and other settings survive. When it has none, a typed
// value is the whole allocation, with normal shares and an unlimited limit
// unless the class sets one.
func setClassAllocation(ap **vimtypes.ResourceAllocationInfo, reservation, limit *int64) {
	if *ap == nil && (reservation != nil || limit != nil) {
		*ap = &vimtypes.ResourceAllocationInfo{
			Shares: &vimtypes.SharesInfo{
				Level: vimtypes.SharesLevelNormal,
			},
			Reservation: reservation,
			Limit:       limit,
		}
		if limit == nil {
			(*ap).Limit = ptr.To[int64](-1)
		}
		return
	}

	if *ap != nil {
		// Copy, so that the caller's ConfigSpec is not changed.
		a := **ap
		if reservation != nil {
			a.Reservation = reservation
		}
		if limit != nil {
			a.Limit = limit
		}
		*ap = &a
	}
	initResourceAllocation(ap)
}

// memoryMbDefault returns a pointer to the default of a class memory range in
// MB, or nil when the range or its default is unset or zero.
func memoryMbDefault(r *vmopv1.ResourceQuantityRange) *int64 {
	if q := vmopv1.ClassResourceNonZeroDefault(r); q != nil {
		return ptr.To(MemoryQuantityToMb(*q))
	}
	return nil
}

// classSharesInfo returns the vSphere shares a class default names, or nil when
// the class names no usable default.
func classSharesInfo(p *vmopv1.VirtualMachineClassSharesPolicy) *vimtypes.SharesInfo {
	if p == nil || p.Level == nil || p.Level.Default == nil {
		return nil
	}
	switch vmopv1.SharesLevel(*p.Level.Default) {
	case vmopv1.SharesLevelLow:
		return &vimtypes.SharesInfo{Level: vimtypes.SharesLevelLow}
	case vmopv1.SharesLevelNormal:
		return &vimtypes.SharesInfo{Level: vimtypes.SharesLevelNormal}
	case vmopv1.SharesLevelHigh:
		return &vimtypes.SharesInfo{Level: vimtypes.SharesLevelHigh}
	case vmopv1.SharesLevelCustom:
		if p.Value != nil && p.Value.Default != nil {
			return &vimtypes.SharesInfo{
				Level:  vimtypes.SharesLevelCustom,
				Shares: *p.Value.Default,
			}
		}
	}
	return nil
}

// nonZeroMHzDefault returns a pointer to the default of a class CPU frequency
// range in MHz, or nil when the range or its default is unset, invalid or zero.
func nonZeroMHzDefault(r *vmopv1.CPUFrequencyRange) *int64 {
	if mhz, ok := r.MHzDefault(); ok && mhz > 0 {
		return &mhz
	}
	return nil
}

// CreateConfigSpecForPlacement creates a ConfigSpec that is suitable for
// Placement. configSpec will likely be - or at least derived from - the
// ConfigSpec returned by CreateConfigSpec above.
//
// diskPaths optionally maps a PVC name to the datastore path of its
// already-provisioned volume. See addPVCPlacementDisks.
func CreateConfigSpecForPlacement(
	vmCtx pkgctx.VirtualMachineContext,
	configSpec vimtypes.VirtualMachineConfigSpec,
	storageData storage.VMStorageData,
	diskPaths map[string]string,
	labelTags *LabelDerivedTags) (vimtypes.VirtualMachineConfigSpec, error) {

	pciDevKey := pciDevicesStartDeviceKey - 28000

	// If still false after the placement spec's devices are iterated, then
	// an empty disk will be added to the spec to ensure the placement spec
	// has at least one disk. Otherwise the placement API fails.
	hasVirtualDisk := false

	deviceChangeCopy := make([]vimtypes.BaseVirtualDeviceConfigSpec, 0, len(configSpec.DeviceChange))
	for _, devChange := range configSpec.DeviceChange {
		if spec := devChange.GetVirtualDeviceConfigSpec(); spec != nil {
			if bd := spec.Device; bd != nil {
				switch d := bd.(type) {

				case *vimtypes.VirtualPCIPassthrough:
					if d := bd.GetVirtualDevice(); d != nil {
						switch d.Backing.(type) {
						case *vimtypes.VirtualPCIPassthroughVmiopBackingInfo,
							*vimtypes.VirtualPCIPassthroughDynamicBackingInfo:
							if d.Key == 0 {
								// Ensure Dynamic PCI Passthrough and vGPU
								// devices have a non-zero device key.
								d.Key = pciDevKey
								pciDevKey--
							}
						}
					}

				case *vimtypes.VirtualDisk:
					if !hasVirtualDisk {
						// Indicate the VM has at least one disk.
						hasVirtualDisk = true
					}

					if d.VDiskId != nil && d.VDiskId.Id != "" {
						// If the disk is not an FCD, then its file operation
						// depends on whether or not it has a file name set in
						// its backing.
						//
						// It is possible for OVFs to include disks that are not
						// backed by any files.
						//
						// In order for GoVmomi's ovf.ToConfigSpec function to
						// distinguish between a file-backed disk and when a new
						// disk should be created, the file-backed disks include
						// the file name in the ConfigSpec returned from
						// ovf.ToConfigSpec. However, this file name would cause
						// issues when the ConfigSpec is sent to the placement
						// API since the disk will not exist at a location that
						// is just the name of the file. Despite the field name,
						// FileName refers to the fully-qualified datastore path
						// for existing disks.
						//
						// This section wipes the file names out of the
						// VirtualDisk devices in the config spec sent to the
						// placement API. This ensures the disks' required
						// policy, crypto requirements, and capacity are all
						// considered, while not failing placement due to an
						// invalid value in the FileName field.
						//
						// This section also ensures the FileOperation is
						// considered a Create, since ovf.ToConfigSpec will set
						// the operation to an empty string for file-backed
						// disks.
						spec.FileOperation = vimtypes.VirtualDeviceConfigSpecFileOperationCreate

						switch tb := d.Backing.(type) {
						case *vimtypes.VirtualDiskFlatVer1BackingInfo:
							tb.FileName = ""
						case *vimtypes.VirtualDiskFlatVer2BackingInfo:
							tb.FileName = ""
						case *vimtypes.VirtualDiskSeSparseBackingInfo:
							tb.FileName = ""
						case *vimtypes.VirtualDiskSparseVer1BackingInfo:
							tb.FileName = ""
						case *vimtypes.VirtualDiskSparseVer2BackingInfo:
							tb.FileName = ""
						case *vimtypes.VirtualDiskLocalPMemBackingInfo:
							tb.FileName = ""
						case *vimtypes.VirtualDiskRawDiskMappingVer1BackingInfo:
							tb.FileName = ""
						case *vimtypes.VirtualDiskRawDiskVer2BackingInfo:
							tb.DescriptorFileName = ""
						case *vimtypes.VirtualDiskPartitionedRawDiskVer2BackingInfo:
							tb.DescriptorFileName = ""
						}
					} else {
						// Disks that are not FCDs may still carry a backing that points at
						// an existing file, ex. the source VM's disk when deploying from a
						// VM-backed (inventory) image. DRS treats a file name as an existing
						// disk that must stay on its datastore, which fails placement when
						// the VM's storage policy is not compatible with that datastore. Use
						// a shallow copy of the device so the original ConfigSpec, which
						// fast deploy needs to map the file name to its cached disk, is not
						// modified.
						devChange = placementDiskWithoutBackingFile(spec, d)
					}
				}
			}

		}
		deviceChangeCopy = append(deviceChangeCopy, devChange)
	}

	configSpec.DeviceChange = deviceChangeCopy

	if !hasVirtualDisk {
		// PlaceVmsXCluster expects there to always be at least one disk so add a dummy disk. Typically
		// because of fast deploy, the image's disks will be present, but for like ISO there is no image,
		// so add the dummy disk.
		//
		// The dummy disk is added even when the VM has PVCs, and it must come
		// before their placement disks below. DRS puts the VM's home on the
		// datastore of the first disk in DeviceChange that it places itself,
		// and returns it in files.vmPathName, and a PVC disk named by its
		// existing datastore path is pinned rather than placed (vCenter 9.2
		// and later). Leading with a disk that carries the VM's own
		// storage policy keeps the VM's home on a datastore that complies with
		// that policy, rather than on the datastore of one of its volumes --
		// for example a host-local datastore when the VM's storage class is a
		// shared one.
		configSpec.DeviceChange = append(configSpec.DeviceChange, &vimtypes.VirtualDeviceConfigSpec{
			Operation:     vimtypes.VirtualDeviceConfigSpecOperationAdd,
			FileOperation: vimtypes.VirtualDeviceConfigSpecFileOperationCreate,
			Device: &vimtypes.VirtualDisk{
				CapacityInBytes: 1024 * 1024,
				VirtualDevice: vimtypes.VirtualDevice{
					Key:        -42,
					UnitNumber: ptr.To[int32](0),
					Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
						ThinProvisioned: ptr.To(true),
					},
				},
			},
			Profile: []vimtypes.BaseVirtualMachineProfileSpec{
				&vimtypes.VirtualMachineDefinedProfileSpec{
					ProfileId: storageData.StorageClassToPolicyID[vmCtx.VM.Spec.StorageClass],
				},
			},
		})
	}

	// Add a placement-only disk for each of the VM's PVCs, so the recommendation
	// accounts for their storage policies and, for the volumes that already
	// exist, for where they actually live. These are added after the VM's own
	// disks; see the dummy disk above for why the order matters.
	//
	// This is only done when host-local storage is supported, which also means
	// vCenter 9.2 or later. Only from that release does placement keep a disk
	// named by its existing path where it is, and keep the VM's home off that
	// disk's datastore. On earlier releases, the VM's home could land on the
	// datastore of one of its PVCs, so the placement ConfigSpec is left as it
	// was before PVC disks were added to it.
	if pkgcfg.FromContext(vmCtx).Features.HostLocalStorage {
		addPVCPlacementDisks(&configSpec, storageData, diskPaths, vmCtx.VM.Name)
	}

	if pkgcfg.FromContext(vmCtx).Features.InstanceStorage {
		isVolumes := vmopv1util.FilterInstanceStorageVolumes(vmCtx.VM)

		for idx, dev := range CreateInstanceStorageDiskDevices(isVolumes) {
			configSpec.DeviceChange = append(configSpec.DeviceChange, &vimtypes.VirtualDeviceConfigSpec{
				Operation:     vimtypes.VirtualDeviceConfigSpecOperationAdd,
				FileOperation: vimtypes.VirtualDeviceConfigSpecFileOperationCreate,
				Device:        dev,
				Profile: []vimtypes.BaseVirtualMachineProfileSpec{
					&vimtypes.VirtualMachineDefinedProfileSpec{
						ProfileId: storageData.StorageClassToPolicyID[isVolumes[idx].PersistentVolumeClaim.InstanceVolumeClaim.StorageClass],
						ProfileData: &vimtypes.VirtualMachineProfileRawData{
							ExtensionKey: "com.vmware.vim.sps",
						},
					},
				},
			})
		}
	}

	if err := util.EnsureDisksHaveControllers(&configSpec); err != nil {
		return vimtypes.VirtualMachineConfigSpec{}, err
	}

	// Populate affinity policies and tags for placement.
	if err := AddAffinityPoliciesToConfigSpec(vmCtx.Context, vmCtx.VM, &configSpec, true, labelTags); err != nil {
		return vimtypes.VirtualMachineConfigSpec{}, fmt.Errorf("build placement affinity config: %w", err)
	}

	cleanupConfigSpecForPlacement(&configSpec)

	// TODO: Add more devices and fields
	//  - storage profile/class
	//  - anything in ExtraConfig matter here?
	//  - any way to do the cluster modules for anti-affinity?
	//  - whatever else I'm forgetting

	return configSpec, nil
}

// Descriptive labels for the INVARIANT extension compatibility
// constraints VM Operator registers on every VM it creates.
// ConstraintName plays no part in a constraint's identity or
// evaluation. Identity is the (ConstraintType, ConstraintKind) pair.
const (
	extensionCompatConstraintNameService           = "svc-invariant"
	extensionCompatConstraintNameFolder            = "folder-invariant"
	extensionCompatConstraintNamePool              = "pool-invariant"
	extensionCompatConstraintNameVMStoragePolicy   = "vm-policy-invariant"
	extensionCompatConstraintNameDiskStoragePolicy = "disk-policy-invariant"
	extensionCompatConstraintNameDevice            = "device-invariant"
)

// extensionCompatibilityConstraintSet returns the set of INVARIANT extension
// compatibility constraints VM Operator registers on every VM it creates.
// These constraints let vpxd reject admin-initiated relocate/reconfigure
// operations that would break Supervisor's assumptions (e.g. moving a VM out
// of its namespace's resource pool), while still allowing host and datastore
// changes within the same cluster and StorageClass. See the Safety Rails
// design spec for the full rationale.
func extensionCompatibilityConstraintSet() *vimtypes.VirtualMachineExtensionCompatibilityConstraintSet {
	newInvariant := func(
		name string,
		constraintType vimtypes.VirtualMachineExtensionCompatibilityConstraintType,
	) vimtypes.VirtualMachineExtensionCompatibilityConstraint {
		return vimtypes.VirtualMachineExtensionCompatibilityConstraint{
			ConstraintName: name,
			ConstraintType: string(constraintType),
			ConstraintKind: string(vimtypes.VirtualMachineExtensionCompatibilityConstraintKindINVARIANT),
		}
	}

	return &vimtypes.VirtualMachineExtensionCompatibilityConstraintSet{
		Constraint: []vimtypes.VirtualMachineExtensionCompatibilityConstraint{
			newInvariant(extensionCompatConstraintNameService, vimtypes.VirtualMachineExtensionCompatibilityConstraintTypeSERVICE),
			newInvariant(extensionCompatConstraintNameFolder, vimtypes.VirtualMachineExtensionCompatibilityConstraintTypeFOLDER),
			newInvariant(extensionCompatConstraintNamePool, vimtypes.VirtualMachineExtensionCompatibilityConstraintTypePOOL),
			newInvariant(extensionCompatConstraintNameVMStoragePolicy, vimtypes.VirtualMachineExtensionCompatibilityConstraintTypeVM_STORAGE_POLICY),
			newInvariant(extensionCompatConstraintNameDiskStoragePolicy, vimtypes.VirtualMachineExtensionCompatibilityConstraintTypeDISK_STORAGE_POLICY),
			newInvariant(extensionCompatConstraintNameDevice, vimtypes.VirtualMachineExtensionCompatibilityConstraintTypeDEVICE),
		},
	}
}

// cleanupConfigSpecForPlacement removes fields from the placement
// ConfigSpec that are unnecessary for placement.
func cleanupConfigSpecForPlacement(configSpec *vimtypes.VirtualMachineConfigSpec) {

	if configSpec.VAppConfig != nil {
		if vmConfigSpec := configSpec.VAppConfig.GetVmConfigSpec(); vmConfigSpec != nil {
			// VKS images have a huge vApp properties since it contains a bunch of config
			// yaml and other metadata. This is a lot of log spam when logging the placement
			// request and response.
			if len(vmConfigSpec.Property) > 0 {
				cs := *vmConfigSpec
				cs.Property = nil
				configSpec.VAppConfig = &cs
			}
		}
	}
}

// ConfigSpecFromVMClassDevices creates a ConfigSpec that adds the standalone hardware devices from
// the VMClass if any. This ConfigSpec will be used as the class ConfigSpec to CreateConfigSpec, with
// the rest of the class fields - like CPU count - applied on top.
func ConfigSpecFromVMClassDevices(vmClassSpec *vmopv1.VirtualMachineClassSpec) vimtypes.VirtualMachineConfigSpec {
	devsFromClass := CreatePCIDevicesFromVMClass(vmClassSpec.Hardware)
	if len(devsFromClass) == 0 {
		return vimtypes.VirtualMachineConfigSpec{}
	}

	var configSpec vimtypes.VirtualMachineConfigSpec
	for _, dev := range devsFromClass {
		configSpec.DeviceChange = append(configSpec.DeviceChange, &vimtypes.VirtualDeviceConfigSpec{
			Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
			Device:    dev,
		})
	}
	return configSpec
}

func initResourceAllocation(ap **vimtypes.ResourceAllocationInfo) {
	if *ap == nil {
		*ap = &vimtypes.ResourceAllocationInfo{}
	}
	a := *ap

	// The documentation for a ResourceAllocation object states that all (VM)
	// fields must be set for certain APIs, including ImportVApp. A part of
	// that API is used by the vpxd placement engine to construct fake VMs in
	// order to support assignable hardware. Therefore:
	// - default Shares level to normal
	// - default Reservation/Limit to their best effort values
	if a.Shares == nil {
		a.Shares = &vimtypes.SharesInfo{
			Level: vimtypes.SharesLevelNormal,
		}
	}
	if a.Reservation == nil {
		a.Reservation = ptr.To[int64](0)
	}
	if a.Limit == nil {
		a.Limit = ptr.To[int64](-1)
	}
}

// placementDiskWithoutBackingFile returns a shallow copy of the disk's device
// config spec whose backing no longer references an existing file, parent disk,
// or datastore. Only the spec, disk, and backing structs are copied, so the
// copy still shares pointers with the input (ex. the spec's Profile and the
// disk's Connectable and StorageIOAllocation), and those must not be modified
// through the copy. The input spec and disk are never modified. If the disk's
// backing references neither a file nor a datastore, the input spec is
// returned as is.
func placementDiskWithoutBackingFile(
	spec *vimtypes.VirtualDeviceConfigSpec,
	disk *vimtypes.VirtualDisk) vimtypes.BaseVirtualDeviceConfigSpec {

	var backing vimtypes.BaseVirtualDeviceBackingInfo

	switch tb := disk.Backing.(type) {
	case *vimtypes.VirtualDiskFlatVer1BackingInfo:
		c := *tb
		c.FileName, c.Datastore, c.Parent = "", nil, nil
		backing = &c
	case *vimtypes.VirtualDiskFlatVer2BackingInfo:
		c := *tb
		c.FileName, c.Datastore, c.Parent = "", nil, nil
		backing = &c
	case *vimtypes.VirtualDiskSeSparseBackingInfo:
		c := *tb
		c.FileName, c.Datastore, c.Parent = "", nil, nil
		backing = &c
	case *vimtypes.VirtualDiskSparseVer1BackingInfo:
		c := *tb
		c.FileName, c.Datastore, c.Parent = "", nil, nil
		backing = &c
	case *vimtypes.VirtualDiskSparseVer2BackingInfo:
		c := *tb
		c.FileName, c.Datastore, c.Parent = "", nil, nil
		backing = &c
	case *vimtypes.VirtualDiskLocalPMemBackingInfo:
		c := *tb
		c.FileName, c.Datastore = "", nil
		backing = &c
	case *vimtypes.VirtualDiskRawDiskMappingVer1BackingInfo:
		c := *tb
		c.FileName, c.Datastore, c.Parent = "", nil, nil
		backing = &c
	default:
		// TODO: VirtualDiskRawDiskVer2BackingInfo and
		// VirtualDiskPartitionedRawDiskVer2BackingInfo reference an existing
		// disk via DescriptorFileName rather than FileName, so they are
		// passed to placement unchanged. Determine whether DRS also pins
		// those disks and clear DescriptorFileName in a follow-up if so.
		return spec
	}

	// A disk without a file name is a new disk, so ensure the operation is
	// a create only when the original referenced a file. Otherwise leave the
	// original operation intact.
	var hadFile bool
	if bfb, ok := disk.Backing.(vimtypes.BaseVirtualDeviceFileBackingInfo); ok {
		fb := bfb.GetVirtualDeviceFileBackingInfo()
		hadFile = fb.FileName != "" || fb.Datastore != nil
	}
	if !hadFile {
		return spec
	}

	diskCopy := *disk
	diskCopy.Backing = backing

	specCopy := *spec
	specCopy.Device = &diskCopy
	specCopy.FileOperation = vimtypes.VirtualDeviceConfigSpecFileOperationCreate

	return &specCopy
}

// addPVCPlacementDisks adds one placement-only disk to the given placement
// ConfigSpec for each of the VM's PVCs, carrying that PVC's storage policy, so
// that the recommended host and datastore are compatible with all of the VM's
// storage rather than only with the VM's own files.
//
// diskPaths optionally maps a PVC name to the datastore path of its
// already-provisioned volume. A disk given its real path is what lets DRS
// resolve the host for host-local storage: only one host can reach a host-local
// datastore, so naming the path narrows placement to that host without
// placement having to be told which host to use.
//
// Each disk carries the PVC's effective storage policy, which is the policy of
// its VolumeAttributesClass when one applies (see storageData.PVCToPolicyID).
//
// PVCs whose data source is the VM itself, named vmName, are skipped: those
// disks originate from the image and are already present in the ConfigSpec,
// where vmCreateGenConfigSpecImagePVCDataSourceRefs applies their policy and
// size. Adding them again would count the same storage twice. A PVC whose data
// source is another VM is an ordinary volume to this one, so it is kept.
//
// Controllers for these disks are not created here. The caller runs
// EnsureDisksHaveControllers once for the whole ConfigSpec.
func addPVCPlacementDisks(
	configSpec *vimtypes.VirtualMachineConfigSpec,
	storageData storage.VMStorageData,
	diskPaths map[string]string,
	vmName string) {

	for _, pvc := range storageData.PVCs {
		if !kubeutil.IsVirtualMachineDataSourceRef(pvc, vmName) {
			capacity, ok := pvc.Status.Capacity[corev1.ResourceStorage]
			if !ok {
				capacity = pvc.Spec.Resources.Requests[corev1.ResourceStorage]
			}

			policyID := storageData.PVCToPolicyID[pvc.Name]

			backing := &vimtypes.VirtualDiskFlatVer2BackingInfo{
				ThinProvisioned: new(false),
			}

			// A volume that already exists is named by its path, so it is not
			// created. One that does not exist yet -- a WaitForFirstConsumer volume,
			// or a Bound volume CNS returned no path for -- has no file, so
			// placement must account for the space its disk will need on the
			// candidate datastore. This is the same rule fastDeployDirect applies,
			// and it only affects how DRS accounts for the disk: this ConfigSpec is
			// used to ask for a recommendation and never creates anything.
			fileOp := vimtypes.VirtualDeviceConfigSpecFileOperationCreate
			if p := diskPaths[pvc.Name]; p != "" {
				backing.FileName = p
				fileOp = ""
			}

			configSpec.DeviceChange = append(
				configSpec.DeviceChange,
				&vimtypes.VirtualDeviceConfigSpec{
					Operation:     vimtypes.VirtualDeviceConfigSpecOperationAdd,
					FileOperation: fileOp,
					Device: &vimtypes.VirtualDisk{
						CapacityInBytes: capacity.Value(),
						VirtualDevice: vimtypes.VirtualDevice{
							Backing: backing,
						},
					},
					Profile: []vimtypes.BaseVirtualMachineProfileSpec{
						&vimtypes.VirtualMachineDefinedProfileSpec{
							ProfileId: policyID,
						},
					},
				})
		}
	}
}
