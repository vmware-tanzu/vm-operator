// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/go-logr/logr"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vapi/tags"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	apiEquality "k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/clustermodules"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/network"
	res "github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/resources"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vmlifecycle"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	netsetutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/networksettings"
	"github.com/vmware-tanzu/vm-operator/pkg/util/paused"
	"github.com/vmware-tanzu/vm-operator/pkg/util/resize"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	vmutil "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/vm"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig"
	vmconfanno2extraconfig "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/anno2extraconfig"
	vmconfbootoptions "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/bootoptions"
	vmconfcdrom "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/cdrom"
	vmconfcrypto "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/crypto"
	vmconfdiskpromo "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/diskpromo"
	vmconfextensioncompatconstraint "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/extensioncompatconstraint"
	vmconfextraconfig "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/extraconfig"
	vmconfnetworkextraconfig "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/networkextraconfig"
	vmconfpolicy "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/policy"
	vmconfvirtualcontroller "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/virtualcontroller"
	vmconfvmtags "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/vmtags"
	vmconfunmanagedvolsreg "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/volumes/unmanaged/register"
)

var (
	ErrReconfigure            = pkgerr.NoRequeueNoErr("reconfigured vm")
	ErrUpgradeHardwareVersion = pkgerr.NoRequeueNoErr("upgraded hardware version")
)

// VMUpdateArgs contains the arguments needed to update a VM on VC.
type VMUpdateArgs struct {
	VMClass        vmopv1.VirtualMachineClass
	ResourcePolicy *vmopv1.VirtualMachineSetResourcePolicy
	ExtraConfig    map[string]string
	BootstrapData  vmlifecycle.BootstrapData
	ConfigSpec     vimtypes.VirtualMachineConfigSpec
	NetworkResults *network.NetworkInterfaceResults
}

// VMResizeArgs contains the arguments needed to resize a VM on VC.
type VMResizeArgs struct {
	VMClass *vmopv1.VirtualMachineClass
	// ConfigSpec derived from the class and VM Spec.
	ConfigSpec vimtypes.VirtualMachineConfigSpec

	BootstrapData  vmlifecycle.BootstrapData
	ResourcePolicy *vmopv1.VirtualMachineSetResourcePolicy
	NetworkResults *network.NetworkInterfaceResults
}

func (s *Session) UpdateVirtualMachine(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	getUpdateArgsFn func() (*VMUpdateArgs, error),
	getResizeArgsFn func() (*VMResizeArgs, error)) error {

	var (
		updateErr  error
		powerState = vmCtx.MoVM.Runtime.PowerState
	)

	vmCtx.Context = pkgctx.WithRestClient(vmCtx.Context, s.Client.RestClient())

	if pkgcfg.FromContext(vmCtx).Features.AllDisksArePVCs {
		vmCtx.Context = pkgctx.WithFinder(vmCtx.Context, s.Client.Finder())
	}

	switch {
	case powerState == vimtypes.VirtualMachinePowerStateSuspended:
		vmCtx.Logger.Info("Reconciling config for suspended vm")
		updateErr = reconcileSuspendedVM(vmCtx, s.K8sClient, vcVM)

	case pkgctx.HasVMRunningTask(vmCtx, false):
		vmCtx.Logger.Info("Reconciling config for VM with running task")
		updateErr = reconcileVMWithTask(vmCtx, s.K8sClient, vcVM)

	case isVMPaused(vmCtx):
		vmCtx.Logger.Info("Reconciling config for paused vm")
		updateErr = reconcilePausedVM(vmCtx, s.K8sClient, vcVM)

	case powerState == vimtypes.VirtualMachinePowerStatePoweredOn:
		vmCtx.Logger.Info("Reconciling config for powered on vm")
		updateErr = s.reconcilePoweredOffOrPoweredOnVM(
			vmCtx,
			vcVM,
			getUpdateArgsFn,
			getResizeArgsFn)

	case powerState == vimtypes.VirtualMachinePowerStatePoweredOff:
		vmCtx.Logger.Info("Reconciling config for powered off vm")
		updateErr = s.reconcilePoweredOffOrPoweredOnVM(
			vmCtx,
			vcVM,
			getUpdateArgsFn,
			getResizeArgsFn)
	}

	if updateErr != nil && !pkgerr.IsNoRequeueError(updateErr) {
		updateErr = fmt.Errorf("updating state failed with %w", updateErr)
	}

	features := pkgcfg.FromContext(vmCtx).Features
	if features.BringYourOwnEncryptionKey || features.VMServiceClasslessVM {
		for _, r := range vmconfig.FromContext(vmCtx) {
			if err := r.OnResult(
				vmCtx,
				vmCtx.VM,
				vmCtx.MoVM,
				updateErr); err != nil {

				err = fmt.Errorf("%s.OnResult failed with %w", r.Name(), err)
				if updateErr == nil {
					updateErr = err
				} else {
					updateErr = fmt.Errorf("%w, %w", updateErr, err)
				}
			}
		}
	}

	return updateErr
}

func reconcilePausedVM(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client,
	vcVM *object.VirtualMachine) error {

	var configSpec vimtypes.VirtualMachineConfigSpec

	if vmCtx.MoVM.Runtime.PowerState != vimtypes.VirtualMachinePowerStateSuspended {
		if err := verifyConfigInfo(vmCtx); err != nil {
			return err
		}

		if err := vmopv1util.OverwriteAlwaysResizeConfigSpec(
			vmCtx,
			*vmCtx.VM,
			*vmCtx.MoVM.Config,
			&configSpec); err != nil {

			return err
		}
	}

	return doReconfigure(
		logr.NewContext(
			vmCtx,
			vmCtx.Logger.WithName("reconcilePausedVM"),
		),
		k8sClient,
		vmCtx.VM,
		vcVM,
		vmCtx.MoVM,
		configSpec)
}

func reconcileVMWithTask(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client,
	vcVM *object.VirtualMachine) error {

	var configSpec vimtypes.VirtualMachineConfigSpec

	return doReconfigure(
		logr.NewContext(
			vmCtx,
			vmCtx.Logger.WithName("reconcileVMWithTask"),
		),
		k8sClient,
		vmCtx.VM,
		vcVM,
		vmCtx.MoVM,
		configSpec)
}

func reconcileSuspendedVM(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client,
	vcVM *object.VirtualMachine) error {

	var configSpec vimtypes.VirtualMachineConfigSpec

	return doReconfigure(
		logr.NewContext(
			vmCtx,
			vmCtx.Logger.WithName("reconcileSuspendedVM"),
		),
		k8sClient,
		vmCtx.VM,
		vcVM,
		vmCtx.MoVM,
		configSpec)
}

func (s *Session) reconcilePoweredOffOrPoweredOnVM(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	getUpdateArgsFn func() (*VMUpdateArgs, error),
	getResizeArgsFn func() (*VMResizeArgs, error)) error {

	if err := verifyConfigInfo(vmCtx); err != nil {
		return err
	}

	var (
		updateArgs        *VMUpdateArgs
		resizeArgs        *VMResizeArgs
		resourcePolicy    *vmopv1.VirtualMachineSetResourcePolicy
		bootstrapData     vmlifecycle.BootstrapData
		useResizeArgs     bool
		currentPowerState = vmCtx.MoVM.Runtime.PowerState
		isOff             = currentPowerState == vimtypes.VirtualMachinePowerStatePoweredOff
		isOffToOn         = isOff && vmCtx.VM.Spec.PowerState == vmopv1.VirtualMachinePowerStateOn
		features          = pkgcfg.FromContext(vmCtx).Features
	)

	vmCtx.Logger.V(4).Info("Choosing between resize and update",
		"currentPowerState", currentPowerState,
		"isOff", isOff,
		"isOffToOn", isOffToOn,
		"features.vmResizeCPUMemory", features.VMResizeCPUMemory)

	if isOff && !isOffToOn {
		useResizeArgs = features.VMResizeCPUMemory
	}

	if useResizeArgs {
		vmCtx.Logger.V(4).Info("Using resize")
		var err error
		resizeArgs, err = getResizeArgsFn()
		if err != nil {
			return err
		}
		bootstrapData = resizeArgs.BootstrapData
		resourcePolicy = resizeArgs.ResourcePolicy

	} else {
		vmCtx.Logger.V(4).Info("Using update")
		var err error
		updateArgs, err = getUpdateArgsFn()
		if err != nil {
			return err
		}
		bootstrapData = updateArgs.BootstrapData
		resourcePolicy = updateArgs.ResourcePolicy
	}

	if err := s.reconcileClusterModule(vmCtx, resourcePolicy); err != nil {
		return err
	}

	if err := s.reconcileHardwareVersion(vmCtx, vcVM); err != nil {
		return err
	}

	if vmCtx.VM.Spec.GuestID == "" {
		// Assume the guest ID is valid until we know otherwise.
		conditions.Delete(vmCtx.VM, vmopv1.GuestIDReconfiguredCondition)
	}

	networkResults, err := s.reconcileNetworkInterfaces(vmCtx)
	if err != nil {
		return err
	}

	switch vmCtx.MoVM.Runtime.PowerState {
	case vimtypes.VirtualMachinePowerStatePoweredOn:

		if err := s.poweredOnReconfigure(
			vmCtx,
			vcVM,
			vmCtx.MoVM.Config,
			networkResults); err != nil {

			return err
		}

	case vimtypes.VirtualMachinePowerStatePoweredOff:

		if useResizeArgs {

			resizeArgs.NetworkResults = &networkResults
			if err := s.resizeVMWhenPoweredStateOff(
				vmCtx,
				vcVM,
				vmCtx.MoVM,
				resizeArgs); err != nil {

				return err
			}

		} else {

			updateArgs.NetworkResults = &networkResults
			if err := s.poweredOffReconfigure(
				vmCtx,
				vcVM,
				vmCtx.MoVM.Config,
				updateArgs); err != nil {

				return err
			}
		}
	case vimtypes.VirtualMachinePowerStateSuspended:
		// A suspended VM is not reconfigured.
	}

	// Moved down below doReconfigure because this function returns error
	// when volume is not ready. But sometimes this could due to corresponding
	// virtualcontrollers are not ready, while configuring virtualcontrollers
	// happens in doReconfigure.
	if err := s.reconcileVolumes(vmCtx); err != nil {
		return err
	}

	return s.reconcileNetworkAndGuestCustomizationState(
		vmCtx,
		vcVM,
		bootstrapData,
		networkResults)
}

// handleRestoredVPCInterfaces handles network device reconciliation after a VM is
// restored from backup in VPC environments. When a VM is restored, its network
// devices retain their original MAC addresses, but the VPC SubnetPort CR is recreated
// with a new Status.Attachment.ID (ExternalID). This function detects such mismatches
// and reconfigures the devices to use the new ExternalID and backing.
// This is bespoke to just VPC restore - eventually we'll just handle this generally as
// a part of hot plug.
func (s *Session) handleRestoredVPCInterfaces(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	networkResults network.NetworkInterfaceResults) error {

	interfaces, ok := vmCtx.VM.Annotations[network.VPCInterfaceRestoredAnnotation]
	if !ok {
		return nil
	}

	vmCtx.Logger.Info("VPC SubnetPorts needing to be restored", "interfaces", interfaces)

	currentEthCards := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device).
		SelectByType((*vimtypes.VirtualEthernetCard)(nil))

	deviceChanges, err := network.VPCPostRestoreBackingFixup(
		vmCtx,
		currentEthCards,
		networkResults.Devices)
	if err != nil {
		return err
	}

	if len(deviceChanges) == 0 {
		delete(vmCtx.VM.Annotations, network.VPCInterfaceRestoredAnnotation)
		vmCtx.Logger.Info("Determined no VPC SubnetPorts needed to restored")
		return nil
	}

	vmCtx.Logger.Info(
		"Reconfiguring VM network devices for restored/failed-over VM",
		"numDeviceChanges", len(deviceChanges))
	configSpec := vimtypes.VirtualMachineConfigSpec{
		DeviceChange: deviceChanges,
	}

	if _, err := res.NewVMFromObject(vcVM).Reconfigure(vmCtx, &configSpec); err != nil {
		return fmt.Errorf("failed to reconfigure restored network devices: %w", err)
	}

	delete(vmCtx.VM.Annotations, network.VPCInterfaceRestoredAnnotation)
	return ErrReconfigure
}

func (s *Session) poweredOnReconfigure(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	config *vimtypes.VirtualMachineConfigInfo,
	networkResults network.NetworkInterfaceResults) error {

	configSpec := &vimtypes.VirtualMachineConfigSpec{}

	if networkType, err := netsetutil.GetProviderType(vmCtx, s.K8sClient, vmCtx.VM.Namespace); err != nil {
		return fmt.Errorf(
			"failed to get network provider type while doing powered on reconfig: %w",
			err)
	} else if networkType == pkgcfg.NetworkProviderTypeVPC {
		if err := s.handleRestoredVPCInterfaces(vmCtx, vcVM, networkResults); err != nil {
			return err
		}
	}

	if err := vmopv1util.OverwriteAlwaysResizeConfigSpec(
		vmCtx,
		*vmCtx.VM,
		*config,
		configSpec); err != nil {

		return err
	}

	// Apply compute config changes while the VM is powered on.
	if pkgcfg.FromContext(vmCtx).Features.VMServiceClasslessVM {
		vmopv1util.OverwriteSpecComputeConfig(*vmCtx.VM, *config, true, configSpec)
	}

	UpdateConfigSpecExtraConfig(vmCtx, config, configSpec, vmCtx.VM, nil)
	UpdateConfigSpecChangeBlockTracking(vmCtx, config, configSpec, vmCtx.VM.Spec)

	if err := virtualmachine.UpdateConfigSpecCdromDeviceConnection(vmCtx, s.Client.RestClient(), s.K8sClient, config, configSpec); err != nil {
		return fmt.Errorf("update CD-ROM device connection error: %w", err)
	}

	reconfigErr := doReconfigure(
		logr.NewContext(
			vmCtx,
			vmCtx.Logger.WithName("poweredOnReconfigure"),
		),
		s.K8sClient,
		vmCtx.VM,
		vcVM,
		vmCtx.MoVM,
		*configSpec)

	if errors.Is(reconfigErr, ErrReconfigure) {
		if cbtErr := s.reconcilePoweredOnChangeBlockTracking(vmCtx, configSpec); cbtErr != nil {
			// The Reconfigure has been performed but we have no way to later determine if
			// this needs to be called. We used to just this best effort after a reconfigure
			// so continue to do that here for now. See vmon-3868 for a more complete fix.
			vmCtx.Logger.Error(cbtErr, "Failed to update CBT for powered on VM")
		}

	}

	if reconfigErr != nil {
		return reconfigErr
	}

	return nil
}

func (s *Session) poweredOffReconfigure(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	config *vimtypes.VirtualMachineConfigInfo,
	updateArgs *VMUpdateArgs) error {

	configSpec, needsResize, err := s.getConfigSpecForPoweredOffVM(
		vmCtx, config, updateArgs)
	if err != nil {
		return err
	}

	// Overlay vm spec compute fields onto the ConfigSpec.
	if pkgcfg.FromContext(vmCtx).Features.VMServiceClasslessVM {
		vmopv1util.OverwriteSpecComputeConfig(*vmCtx.VM, *config, false, configSpec)
	}

	reconfigErr := doReconfigure(
		logr.NewContext(
			vmCtx,
			vmCtx.Logger.WithName("poweredOffReconfigure"),
		),
		s.K8sClient,
		vmCtx.VM,
		vcVM,
		vmCtx.MoVM,
		*configSpec)

	if reconfigErr != nil && !errors.Is(reconfigErr, ErrReconfigure) {
		return reconfigErr
	}

	if needsResize &&
		(reconfigErr == nil || errors.Is(reconfigErr, ErrReconfigure)) {

		vmopv1util.MustSetLastResizedAnnotation(vmCtx.VM, updateArgs.VMClass)

		vmCtx.VM.Status.Class = &vmopv1common.LocalObjectRef{
			APIVersion: vmopv1.GroupVersion.String(),
			Kind:       "VirtualMachineClass",
			Name:       updateArgs.VMClass.Name,
		}
	}

	if reconfigErr == nil || errors.Is(reconfigErr, ErrReconfigure) {
		networkType, err := netsetutil.GetProviderType(vmCtx, s.K8sClient, vmCtx.VM.Namespace)
		if err != nil {
			return fmt.Errorf(
				"failed to get network provider type while doing powered off reconfig: %w",
				err)
		}
		if networkType == pkgcfg.NetworkProviderTypeVPC {
			if v, ok := vmCtx.VM.Annotations[network.VPCInterfaceRestoredAnnotation]; ok {
				vmCtx.Logger.Info("Removing VPC restore annotation after powered off reconfigure",
					"interfaces", v)
				delete(vmCtx.VM.Annotations, network.VPCInterfaceRestoredAnnotation)
			}
		}
	}

	return reconfigErr
}

func verifyConfigInfo(vmCtx pkgctx.VirtualMachineContext) error {
	// See GoVmomi's VirtualMachine::Device() explanation for this check.
	if vmCtx.MoVM.Config == nil {
		return fmt.Errorf(
			"VM config is not available, connectionState=%s",
			vmCtx.MoVM.Runtime.ConnectionState)
	}
	return nil
}

func UpdateEthCardDeviceChanges(
	ctx context.Context,
	results *network.NetworkInterfaceResults,
	currentEthCards object.VirtualDeviceList) ([]vimtypes.BaseVirtualDeviceConfigSpec, error) {

	return network.ReconcileNetworkInterfaces(ctx, results, currentEthCards)
}

// UpdateConfigSpecExtraConfig updates the ExtraConfig of the given ConfigSpec.
// At a minimum, config and configSpec must be non-nil, in which case it will
// just ensure MMPowerOffVMExtraConfigKey is no longer part of ExtraConfig.
func UpdateConfigSpecExtraConfig(
	ctx context.Context,
	config *vimtypes.VirtualMachineConfigInfo,
	configSpec *vimtypes.VirtualMachineConfigSpec,
	vm *vmopv1.VirtualMachine,
	globalExtraConfig map[string]string) {

	// Either initialize extraConfig to an empty map or from a copy of
	// globalExtraConfig.
	var extraConfig map[string]string
	if globalExtraConfig == nil {
		extraConfig = map[string]string{}
	} else {
		extraConfig = maps.Clone(globalExtraConfig)
	}

	// Note if the VM uses both LinuxPrep and vAppConfig. This is used in the
	// loop below.
	linuxPrepAndVAppConfig := isLinuxPrepAndVAppConfig(vm)

	for i := range config.ExtraConfig {
		if o := config.ExtraConfig[i].GetOptionValue(); o != nil {

			switch o.Key {

			// Ensure MMPowerOffVMExtraConfigKey is no longer part of ExtraConfig as
			// setting it to an empty value removes it.
			case constants.MMPowerOffVMExtraConfigKey:
				if o.Value != "" {
					extraConfig[o.Key] = ""
				}

			// For the special V1Alpha1Compatible images, set the
			// VMOperatorV1Alpha1ExtraConfigKey to "Ready" to fix configuration
			// races between cloud-init, vApp, and GOSC. This is addressed by
			// deferring cloud-init to run on second boot and preventing
			// cloud-init from configuring the network. This only matters for
			// two, legacy marketplace images. The check below is what the v1a1
			// OvfEnv transport converts to in v1a2 bootstrap. The v1a1
			// ExtraConfig transport is deprecated.
			case constants.VMOperatorV1Alpha1ExtraConfigKey:
				if linuxPrepAndVAppConfig {
					if o.Value == constants.VMOperatorV1Alpha1ConfigReady {
						extraConfig[o.Key] = constants.VMOperatorV1Alpha1ConfigEnabled
					}
				}
			}
		}
	}

	// Update the ConfigSpec's ExtraConfig property with the results from
	// above. Please note this *may* include keys with empty values. This
	// indicates to vSphere that a key/value pair should be removed.
	configSpec.ExtraConfig = pkgutil.OptionValues(config.ExtraConfig).
		Diff(pkgutil.OptionValuesFromMap(extraConfig)...)
}

func isLinuxPrepAndVAppConfig(vm *vmopv1.VirtualMachine) bool {
	if vm == nil {
		return false
	}
	if vm.Spec.Bootstrap == nil {
		return false
	}
	return vm.Spec.Bootstrap.LinuxPrep != nil && vm.Spec.Bootstrap.VAppConfig != nil
}

func UpdateConfigSpecChangeBlockTracking(
	ctx context.Context,
	config *vimtypes.VirtualMachineConfigInfo,
	configSpec *vimtypes.VirtualMachineConfigSpec,
	vmSpec vmopv1.VirtualMachineSpec) {

	if adv := vmSpec.Advanced; adv != nil && adv.ChangeBlockTracking != nil {
		if !apiEquality.Semantic.DeepEqual(config.ChangeTrackingEnabled, adv.ChangeBlockTracking) {
			configSpec.ChangeTrackingEnabled = adv.ChangeBlockTracking
		}
		return
	}
}

func UpdateHardwareConfigSpec(
	config *vimtypes.VirtualMachineConfigInfo,
	configSpec *vimtypes.VirtualMachineConfigSpec,
	vmClassSpec *vmopv1.VirtualMachineClassSpec) {

	if q := vmopv1.ClassResourceDefaultOrNil(vmClassSpec.CPU); q != nil {
		if nCPUs := int32(q.Value()); config.Hardware.NumCPU != nCPUs { //nolint:gosec // validated as an int32 vCPU count
			configSpec.NumCPUs = nCPUs
		}
	}
	if q := vmopv1.ClassResourceDefaultOrNil(vmClassSpec.Memory); q != nil {
		if memMB := virtualmachine.MemoryQuantityToMb(*q); int64(config.Hardware.MemoryMB) != memMB {
			configSpec.MemoryMB = memMB
		}
	}
}

func UpdateConfigSpecAnnotation(
	config *vimtypes.VirtualMachineConfigInfo,
	configSpec *vimtypes.VirtualMachineConfigSpec) {
	if config.Annotation == "" {
		configSpec.Annotation = constants.VCVMAnnotation
	}
}

// UpdateConfigSpecGuestID sets the given vmSpecGuestID in the ConfigSpec if it
// is not empty and different from the current GuestID in the VM's ConfigInfo.
func UpdateConfigSpecGuestID(
	config *vimtypes.VirtualMachineConfigInfo,
	configSpec *vimtypes.VirtualMachineConfigSpec,
	vmSpecGuestID string) {
	if vmSpecGuestID != "" && config.GuestId != vmSpecGuestID {
		configSpec.GuestId = vmSpecGuestID
	}
}

// updateConfigSpec overlays the VM Class spec with the provided ConfigSpec to
// form a desired ConfigSpec that will be used to reconfigure the VM.
func updateConfigSpec(
	vmCtx pkgctx.VirtualMachineContext,
	config *vimtypes.VirtualMachineConfigInfo,
	updateArgs *VMUpdateArgs) (*vimtypes.VirtualMachineConfigSpec, bool, error) {

	configSpec := &vimtypes.VirtualMachineConfigSpec{}

	if err := vmopv1util.OverwriteAlwaysResizeConfigSpec(
		vmCtx,
		*vmCtx.VM,
		*config,
		configSpec); err != nil {

		return nil, false, err
	}

	UpdateConfigSpecExtraConfig(vmCtx, config, configSpec, vmCtx.VM, updateArgs.ExtraConfig)
	UpdateConfigSpecAnnotation(config, configSpec)
	UpdateConfigSpecChangeBlockTracking(vmCtx, config, configSpec, vmCtx.VM.Spec)
	UpdateConfigSpecGuestID(config, configSpec, vmCtx.VM.Spec.GuestID)

	needsResize := false
	if pkgcfg.FromContext(vmCtx).Features.VMResizeCPUMemory && vmopv1util.ResizeNeeded(*vmCtx.VM, updateArgs.VMClass) {
		needsResize = true
		vmClassSpec := updateArgs.VMClass.Spec
		UpdateHardwareConfigSpec(config, configSpec, &vmClassSpec)
		resize.CompareCPUAllocation(*config, updateArgs.ConfigSpec, configSpec)
		resize.CompareMemoryAllocation(*config, updateArgs.ConfigSpec, configSpec)
		// For backward compatibility, sync the class CPU/memory values into vm.Spec so that
		// OverwriteSpecComputeConfig does not override them with backfilled spec values.
		if pkgcfg.FromContext(vmCtx).Features.VMServiceClasslessVM {
			vmopv1util.SyncClassSizeAndAllocationToSpec(vmCtx.VM, updateArgs.ConfigSpec)
		}
	}

	return configSpec, needsResize, nil
}

func (s *Session) getConfigSpecForPoweredOffVM(
	vmCtx pkgctx.VirtualMachineContext,
	config *vimtypes.VirtualMachineConfigInfo,
	updateArgs *VMUpdateArgs) (*vimtypes.VirtualMachineConfigSpec, bool, error) {

	configSpec, needsResize, err := updateConfigSpec(vmCtx, config, updateArgs)
	if err != nil {
		return nil, false, err
	}

	virtualDevices := object.VirtualDeviceList(config.Hardware.Device)
	currentDisks := virtualDevices.SelectByType((*vimtypes.VirtualDisk)(nil))
	currentEthCards := virtualDevices.SelectByType((*vimtypes.VirtualEthernetCard)(nil))

	diskDeviceChanges, err := updateVirtualDiskDeviceChanges(vmCtx, currentDisks)
	if err != nil {
		return nil, false, err
	}
	configSpec.DeviceChange = append(configSpec.DeviceChange, diskDeviceChanges...)

	ethCardDeviceChanges, err := UpdateEthCardDeviceChanges(vmCtx, updateArgs.NetworkResults, currentEthCards)
	if err != nil {
		return nil, false, err
	}
	configSpec.DeviceChange = append(configSpec.DeviceChange, ethCardDeviceChanges...)

	cdromDeviceChanges, err := virtualmachine.UpdateCdromDeviceChangesLegacy(vmCtx, s.Client.RestClient(), s.K8sClient, virtualDevices)
	if err != nil {
		return nil, false, fmt.Errorf("update CD-ROM device changes error: %w", err)
	}
	configSpec.DeviceChange = append(configSpec.DeviceChange, cdromDeviceChanges...)

	return configSpec, needsResize, nil
}

func (s *Session) reconcileNetworkInterfaces(
	vmCtx pkgctx.VirtualMachineContext) (network.NetworkInterfaceResults, error) {

	vmCtx.Logger.V(4).Info("Reconciling network interfaces")

	networkSpec := vmCtx.VM.Spec.Network
	if networkSpec == nil || networkSpec.Disabled {
		return network.NetworkInterfaceResults{}, nil
	}

	devices, err := network.CreateAndWaitForNetworkInterfaces(
		vmCtx,
		s.K8sClient,
		s.Client.VimClient(),
		s.Finder,
		&s.ClusterMoRef,
		networkSpec)
	if err != nil {
		return network.NetworkInterfaceResults{},
			fmt.Errorf("failed to reconcile network interfaces: %w", err)
	}

	for i, dev := range devices {
		interfaceSpec := vmCtx.VM.Spec.Network.Interfaces[i]

		ethCard, err := network.CreateVirtualEthernetCard(vmCtx, dev, interfaceSpec)
		if err != nil {
			return network.NetworkInterfaceResults{},
				fmt.Errorf("failed to create Ethernet card: %w", err)
		}

		devices[i].EthCard = ethCard
	}

	results := network.NetworkInterfaceResults{Devices: devices}

	if pkgcfg.FromContext(vmCtx).Features.MutableNetworks {
		// TODO: Until we are reconfiguring (hot-plug) a powered on VM for network device
		// changes, don't list orphan interfaces because they need to hang around until
		// the device is actually removed from the VM.
		if vmCtx.MoVM.Runtime.PowerState == vimtypes.VirtualMachinePowerStatePoweredOff {
			orphaned, external, err := network.ListAllOrphanedNetworkInterfaces(vmCtx, s.K8sClient, devices)
			if err != nil {
				return network.NetworkInterfaceResults{},
					fmt.Errorf("failed to list orphaned network interfaces: %w", err)
			}
			results.OrphanedNetworkInterfaces = orphaned
			results.OrphanedExternalNetworkInterfaces = external
		}
	}

	return results, nil
}

func (s *Session) reconcileVolumes(vmCtx pkgctx.VirtualMachineContext) error {

	vmCtx.Logger.V(4).Info("Reconciling volumes")

	if !vmCtx.IsOffToOn() {
		vmCtx.Logger.V(4).Info(
			"Skipping volume reconciliation since VM is not powering on")
		return nil
	}

	// If VM spec has a PVC, check if the volume is attached before powering on.
	var (
		notFoundNames            []string
		unattachedNames          []string
		volNameToTargetIDInSpec  = map[string]vmopv1util.TargetID{}
		classicTargetIDsInStatus = map[vmopv1util.TargetID]struct{}{}
		volNameToStatus          = map[string]vmopv1.VirtualMachineVolumeStatus{}
	)

	// Collect the target IDs of the volumes from spec.
	for _, v := range vmCtx.VM.Spec.Volumes {
		if v.ControllerType != "" &&
			v.ControllerBusNumber != nil &&
			v.UnitNumber != nil {

			volNameToTargetIDInSpec[v.Name] = vmopv1util.TargetID{
				ControllerType: v.ControllerType,
				ControllerBus:  *v.ControllerBusNumber,
				UnitNumber:     *v.UnitNumber,
			}
		}
	}

	// Collect the target IDs of the classic volumes from status.
	for _, v := range vmCtx.VM.Status.Volumes {
		if v.Type == vmopv1.VolumeTypeClassic {
			if v.ControllerType != "" &&
				v.ControllerBusNumber != nil &&
				v.UnitNumber != nil {

				classicTargetIDsInStatus[vmopv1util.TargetID{
					ControllerType: v.ControllerType,
					ControllerBus:  *v.ControllerBusNumber,
					UnitNumber:     *v.UnitNumber,
				}] = struct{}{}
			}
		}
		volNameToStatus[v.Name] = v
	}

	for _, volSpec := range vmCtx.VM.Spec.Volumes {
		if pvc := volSpec.PersistentVolumeClaim; pvc != nil {
			if volStat, ok := volNameToStatus[volSpec.Name]; ok {
				if !volStat.Attached {
					// Allow unattached volumes through as long as they
					// show up as a classic volume in status.
					var isAttachedClassicVol bool
					if tidSpec, ok := volNameToTargetIDInSpec[volStat.Name]; ok {
						if _, ok := classicTargetIDsInStatus[tidSpec]; ok {
							isAttachedClassicVol = true
						}
					}
					if !isAttachedClassicVol {
						unattachedNames = append(
							unattachedNames,
							volSpec.Name)
					}
				}
			} else {
				notFoundNames = append(notFoundNames, volSpec.Name)
			}
		}
	}

	if len(notFoundNames) > 0 || len(unattachedNames) > 0 {
		return fmt.Errorf(
			"one or more persistent volumes is pending: "+
				"notFound=%q, notAttached=%q",
			strings.Join(notFoundNames, ","),
			strings.Join(unattachedNames, ","))
	}

	return nil
}

func (s *Session) fixupMacAddresses(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	networkResults *network.NetworkInterfaceResults) error {

	if pkgcfg.FromContext(vmCtx).Features.MutableNetworks {
		return s.fixupMacAddressMutableNetworks(vmCtx, vcVM, networkResults)
	}

	missingMAC := false
	for i := range networkResults.Devices {
		if networkResults.Devices[i].MacAddress == "" {
			missingMAC = true
			break
		}
	}
	if !missingMAC {
		// Expected path in NSX-T/VPC since it always provides the MAC address.
		return nil
	}

	networkDevices, err := res.NewVMFromObject(vcVM).GetNetworkDevices(vmCtx)
	if err != nil {
		return err
	}

	// Just zip these together until we can do interface identification.
	for i := range min(len(networkDevices), len(networkResults.Devices)) {
		dev := &networkResults.Devices[i]

		if dev.MacAddress == "" {
			ethCard := networkDevices[i].(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard()
			dev.MacAddress = ethCard.MacAddress
		}
	}

	return nil
}

func (s *Session) fixupMacAddressMutableNetworks(
	ctx context.Context,
	vcVM *object.VirtualMachine,
	networkResults *network.NetworkInterfaceResults) error {

	if !networkResults.UpdatedEthCards {
		// Even if there were no network changes, for VDS we still may have fix up the MAC address
		// because VC can assign it since NetOP does not specify in the interface CR Status.
		missingMAC := false
		for idx := range networkResults.Devices {
			if networkResults.Devices[idx].MacAddress == "" {
				missingMAC = true
				break
			}
		}
		if !missingMAC {
			return nil
		}
	}

	networkDevices, err := res.NewVMFromObject(vcVM).GetNetworkDevices(ctx)
	if err != nil {
		return err
	}

	for idx, dev := range networkResults.Devices {
		if dev.EthCardKey != 0 {
			matchingIdx := slices.IndexFunc(networkDevices,
				func(d vimtypes.BaseVirtualDevice) bool { return d.GetVirtualDevice().Key == dev.EthCardKey })
			if matchingIdx >= 0 {
				matchDev := networkDevices[matchingIdx].(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard()
				networkResults.Devices[idx].MacAddress = matchDev.MacAddress
				networkDevices = slices.Delete(networkDevices, matchingIdx, matchingIdx+1)
			}
			continue
		}

		// Pass the result's unit number so the fixup re-identifies devices
		// with the same exact-slot-only semantics as the reconcile pass. For
		// a replaced device (EthCardKey zero, UpdatedEthCards set), this is how
		// the NEWLY-added device — not the removed one — is located by its
		// unit number, and its MAC learned.
		var unitNumber *int32
		if pkgcfg.FromContext(ctx).Features.VMNetworkUnitNumbers {
			unitNumber = dev.UnitNumber
		}
		matchingIdx := network.FindMatchingEthCard(networkDevices, dev.EthCard.(vimtypes.BaseVirtualEthernetCard), unitNumber)
		if matchingIdx >= 0 {
			matchDev := networkDevices[matchingIdx].(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard()
			networkResults.Devices[idx].EthCardKey = matchDev.Key
			networkResults.Devices[idx].MacAddress = matchDev.MacAddress

			networkDevices = slices.Delete(networkDevices, matchingIdx, matchingIdx+1)
		}
	}

	return nil
}

func (s *Session) resizeVMWhenPoweredStateOff(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	resizeArgs *VMResizeArgs) error {

	var (
		err         error
		needsResize bool
		configSpec  vimtypes.VirtualMachineConfigSpec
	)

	if resizeArgs.VMClass != nil {
		needsResize = vmopv1util.ResizeNeeded(*vmCtx.VM, *resizeArgs.VMClass)
		if needsResize {
			// For backward compatibility, sync class compute fields into spec
			// before building the diff so that OverwriteSpecComputeConfig
			// applies the class intent. Scope of sync matches the scope of the resize path.
			if pkgcfg.FromContext(vmCtx).Features.VMServiceClasslessVM {
				vmopv1util.SyncClassSizeAndAllocationToSpec(vmCtx.VM, resizeArgs.ConfigSpec)
			}
			configSpec, err = resize.CreateResizeCPUMemoryConfigSpec(vmCtx, *moVM.Config, resizeArgs.ConfigSpec)
			if err != nil {
				return err
			}
		}
	}

	// Overlay vm spec compute fields after the class-based resize diff so that
	// spec values take precedence.
	if pkgcfg.FromContext(vmCtx).Features.VMServiceClasslessVM {
		vmopv1util.OverwriteSpecComputeConfig(*vmCtx.VM, *moVM.Config, false, &configSpec)
	}

	if pkgcfg.FromContext(vmCtx).Features.MutableNetworks {
		virtualDevices := object.VirtualDeviceList(moVM.Config.Hardware.Device)
		currentEthCards := virtualDevices.SelectByType((*vimtypes.VirtualEthernetCard)(nil))
		ethCardDeviceChanges, err := UpdateEthCardDeviceChanges(vmCtx, resizeArgs.NetworkResults, currentEthCards)
		if err != nil {
			return err
		}
		configSpec.DeviceChange = append(configSpec.DeviceChange, ethCardDeviceChanges...)
	}

	// The boot disk must be extended before the disk is registered as a PVC,
	// which also happens in doReconfigure. Otherwise a VM that is deployed
	// powered off never reaches spec.advanced.bootDiskCapacity, since the VM
	// is not powered on through the update path.
	currentDisks := object.VirtualDeviceList(moVM.Config.Hardware.Device).
		SelectByType((*vimtypes.VirtualDisk)(nil))
	diskDeviceChanges, err := updateVirtualDiskDeviceChanges(vmCtx, currentDisks)
	if err != nil {
		return err
	}
	configSpec.DeviceChange = append(configSpec.DeviceChange, diskDeviceChanges...)

	// Change block tracking is not part of the class-based resize diff, but it
	// is a spec field that must still be applied while the VM is powered off.
	// Without this, a CBT change would not take effect until the VM is next
	// powered on and reconciled through the update path.
	UpdateConfigSpecChangeBlockTracking(
		vmCtx,
		moVM.Config,
		&configSpec,
		vmCtx.VM.Spec)

	if err := vmopv1util.OverwriteAlwaysResizeConfigSpec(
		vmCtx,
		*vmCtx.VM,
		*moVM.Config,
		&configSpec); err != nil {

		return err
	}

	reconfigErr := doReconfigure(
		logr.NewContext(
			vmCtx,
			vmCtx.Logger.WithName("resizeVMWhenPoweredStateOff"),
		),
		s.K8sClient,
		vmCtx.VM,
		vcVM,
		vmCtx.MoVM,
		configSpec)

	if reconfigErr != nil && !errors.Is(reconfigErr, ErrReconfigure) {
		return reconfigErr
	}

	if needsResize {
		vmopv1util.MustSetLastResizedAnnotation(vmCtx.VM, *resizeArgs.VMClass)
	}

	if resizeArgs.VMClass != nil {
		vmCtx.VM.Status.Class = &vmopv1common.LocalObjectRef{
			APIVersion: vmopv1.GroupVersion.String(),
			Kind:       "VirtualMachineClass",
			Name:       resizeArgs.VMClass.Name,
		}
	}

	if networkType, err := netsetutil.GetProviderType(vmCtx, s.K8sClient, vmCtx.VM.Namespace); err != nil {
		return fmt.Errorf(
			"failed to get network provider type while doing powered off resize: %w",
			err)
	} else if networkType == pkgcfg.NetworkProviderTypeVPC {
		if v, ok := vmCtx.VM.Annotations[network.VPCInterfaceRestoredAnnotation]; ok {
			vmCtx.Logger.Info("Removing VPC restore annotation after powered off reconfigure",
				"interfaces", v)
			delete(vmCtx.VM.Annotations, network.VPCInterfaceRestoredAnnotation)
		}
	}

	return reconfigErr
}

func (s *Session) reconcileHardwareVersion(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine) error {

	vmCtx.Logger.V(4).Info("Reconciling hardware version")

	// A VM's hardware can only be upgraded if the VM is powered off.
	opResult, err := vmutil.ReconcileMinHardwareVersion(
		logr.NewContext(vmCtx, vmCtx.Logger),
		vcVM.Client(),
		vmCtx.MoVM,
		false,
		vmCtx.VM.Spec.MinHardwareVersion)
	if err != nil {
		return err
	}

	const skipping = "Skipping hardware version reconciliation since "

	switch opResult {
	case vmutil.ReconcileMinHardwareVersionResultUpgraded:
		vmCtx.Logger.V(4).Info("Upgraded hardware version")
		return ErrUpgradeHardwareVersion
	case vmutil.ReconcileMinHardwareVersionResultNotPoweredOff:
		vmCtx.Logger.V(4).Info(skipping + "VM is not powered off")
	case vmutil.ReconcileMinHardwareVersionResultAlreadyUpgraded:
		vmCtx.Logger.V(4).Info("Hardware version already upgraded")
	case vmutil.ReconcileMinHardwareVersionResultMinHardwareVersionZero:
		vmCtx.Logger.V(4).Info(skipping + "minHardwareVersion is set to zero")
	}

	return nil
}

// reconcileClusterModule adds the current VM as a member of the cluster module as defined in the
// VirtualMachineSetResourcePolicy. ClusterModuleUUIDAnnotationKey helps indicate if an attaching operation is
// needed. This is because attaching to a cluster module is quite expensive since it involves listing all modules.
func (s *Session) reconcileClusterModule(
	vmCtx pkgctx.VirtualMachineContext,
	resourcePolicy *vmopv1.VirtualMachineSetResourcePolicy) error {
	vmCtx.Logger.V(4).Info("Reconciling cluster module")

	if resourcePolicy == nil {
		vmCtx.Logger.V(4).Info("Skipping cluster module reconciliation since resource policy is nil")
		return nil
	}

	// The clusterModule is required be able to enforce the vm-vm anti-affinity policy.
	clusterModuleName := vmCtx.VM.Annotations[pkgconst.ClusterModuleNameAnnotationKey]
	if clusterModuleName == "" {
		vmCtx.Logger.V(4).Info("Skipping cluster module reconciliation since cluster name is empty")
		return nil
	}

	// Find ClusterModule UUID from the ResourcePolicy.
	_, moduleUUID := clustermodules.FindClusterModuleUUID(vmCtx, clusterModuleName, s.ClusterMoRef, resourcePolicy)
	if moduleUUID == "" {
		return fmt.Errorf("ClusterModule %q not found in VirtualMachineSetResourcePolicy", clusterModuleName)
	}

	if oldUUID := vmCtx.VM.Annotations[pkgconst.ClusterModuleUUIDAnnotationKey]; strings.EqualFold(oldUUID, moduleUUID) {
		vmCtx.Logger.V(4).Info("Skipping cluster module reconciliation since cluster module uuid is the same")
		return nil
	}

	if err := clustermodules.NewProvider(
		s.Client.RestClient()).AddMoRefToModule(vmCtx, moduleUUID, vmCtx.MoVM.Self); err != nil {
		return err
	}

	metav1.SetMetaDataAnnotation(&vmCtx.VM.ObjectMeta, pkgconst.ClusterModuleUUIDAnnotationKey, moduleUUID)
	return nil
}

func (s *Session) reconcileNetworkAndGuestCustomizationState(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	bootstrapData vmlifecycle.BootstrapData,
	networkResults network.NetworkInterfaceResults) error {

	for i := range networkResults.OrphanedNetworkInterfaces {
		if err := s.K8sClient.Delete(
			vmCtx,
			networkResults.OrphanedNetworkInterfaces[i],
		); ctrlclient.IgnoreNotFound(err) != nil {
			vmCtx.Logger.Error(err, "failed to delete orphaned network interface")
		}
	}

	// External network interfaces are not managed by VM Operator so they are
	// released instead of deleted.
	var releaseErrs []error
	for _, obj := range networkResults.OrphanedExternalNetworkInterfaces {
		if err := network.ReleaseExternalNetworkInterface(vmCtx, s.K8sClient, obj); err != nil {
			releaseErrs = append(releaseErrs, err)
		}
	}
	if err := errors.Join(releaseErrs...); err != nil {
		return err
	}

	if err := s.fixupMacAddresses(
		vmCtx,
		vcVM,
		&networkResults); err != nil {

		return err
	}

	bootstraps, err := network.BuildBootstraps(vmCtx, vmCtx.VM, networkResults.Devices)
	if err != nil {
		return err
	}

	// Get the information required to bootstrap/customize the VM. This is
	// retrieved outside of the customize/DoBootstrap call path in order to use
	// the information to update the VM object's status with the resolved,
	// intended network configuration.
	bootstrapArgs, err := vmlifecycle.GetBootstrapArgs(
		vmCtx,
		s.K8sClient,
		bootstraps,
		networkResults.UpdatedEthCards,
		bootstrapData)
	if err != nil {
		return err
	}

	// Update the Kubernetes VM object's status with the resolved, intended
	// network configuration.
	vmlifecycle.UpdateNetworkStatusConfig(vmCtx.VM, bootstrapArgs)

	return vmlifecycle.DoBootstrap(
		vmCtx,
		vcVM,
		vmCtx.MoVM.Config,
		bootstrapArgs)
}

// Source of truth is EC and Annotation.
func isVMPaused(vmCtx pkgctx.VirtualMachineContext) bool {
	byAdmin := paused.ByAdmin(vmCtx.MoVM)
	byDevOps := paused.ByDevOps(vmCtx.VM)

	if byAdmin || byDevOps {
		if vmCtx.VM.Labels == nil {
			vmCtx.VM.Labels = make(map[string]string)
		}
		switch {
		case byAdmin && byDevOps:
			vmCtx.VM.Labels[vmopv1.PausedVMLabelKey] = "both"
		case byAdmin:
			vmCtx.VM.Labels[vmopv1.PausedVMLabelKey] = "admin"
		case byDevOps:
			vmCtx.VM.Labels[vmopv1.PausedVMLabelKey] = "devops"
		}
		return true
	}
	delete(vmCtx.VM.Labels, vmopv1.PausedVMLabelKey)
	return false
}

func reconcileCrypto(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	pkglog.FromContextOrDefault(ctx).V(4).Info("Reconciling crypto")

	return vmconfcrypto.Reconcile(
		ctx,
		k8sClient,
		vcVM.Client(),
		vm,
		moVM,
		configSpec)
}

func reconcileBootOptions(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	pkglog.FromContextOrDefault(ctx).V(4).Info("Reconciling boot options")

	return vmconfbootoptions.Reconcile(
		ctx,
		k8sClient,
		vcVM.Client(),
		vm,
		moVM,
		configSpec)
}

func reconcileDiskPromo(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	pkglog.FromContextOrDefault(ctx).V(4).Info("Reconciling disk promotion")

	return vmconfdiskpromo.Reconcile(
		ctx,
		k8sClient,
		vcVM.Client(),
		vm,
		moVM,
		configSpec)
}

func reconcileRegisterUnmanagedDisks(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	pkglog.FromContextOrDefault(ctx).V(4).Info("Reconciling unmanaged disks")

	return vmconfunmanagedvolsreg.Reconcile(
		ctx,
		k8sClient,
		vcVM.Client(),
		vm,
		moVM,
		configSpec)
}

func reconcileExtensionCompatConstraint(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	pkglog.FromContextOrDefault(ctx).V(4).Info("Reconciling extension compat constraint")

	return vmconfextensioncompatconstraint.Reconcile(
		ctx,
		k8sClient,
		vcVM.Client(),
		vm,
		moVM,
		configSpec)
}

func reconcileAnnotationsToExtraConfig(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	pkglog.FromContextOrDefault(ctx).V(4).Info("Reconciling annotations-to-extraConfig")

	return vmconfanno2extraconfig.Reconcile(
		ctx,
		k8sClient,
		vcVM.Client(),
		vm,
		moVM,
		configSpec)
}

func (s *Session) reconcilePoweredOnChangeBlockTracking(
	vmCtx pkgctx.VirtualMachineContext,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	// Special case for CBT: in order for CBT change take effect for a powered
	// on VM, a checkpoint save/restore is needed. The FSR call allows CBT to
	// take effect for powered-on VMs.

	if configSpec.ChangeTrackingEnabled == nil {
		return nil
	}

	vmCtx.Logger.Info("Invoking FSR for ChangeBlockTracking update",
		"enabled", configSpec.ChangeTrackingEnabled)

	if err := s.invokeFsrVirtualMachine(vmCtx); err != nil {
		return fmt.Errorf("failed to invoke FSR for CBT update: %w", err)
	}

	return nil
}

func reconcileVSpherePolicies(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	pkglog.FromContextOrDefault(ctx).V(4).Info("Reconciling vSphere policies")

	if err := vmconfpolicy.Reconcile(
		ctx,
		k8sClient,
		vcVM.Client(),
		vm,
		moVM,
		configSpec); err != nil {

		return err
	}

	return nil
}

// reconcileVirtualControllers check if VM need virtual controller changes,
// If yes, update configSpec.DeviceChange.
func reconcileVirtualControllers(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	pkglog.FromContextOrDefault(ctx).V(4).Info("Reconciling virtual controllers")

	if err := vmconfvirtualcontroller.Reconcile(
		ctx,
		k8sClient,
		vcVM.Client(),
		vm,
		moVM,
		configSpec); err != nil {

		return err
	}

	return nil
}

func reconcileCdrom(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	pkglog.FromContextOrDefault(ctx).V(4).Info("Reconciling CD-ROM devices")

	return vmconfcdrom.Reconcile(
		ctx,
		k8sClient,
		vcVM.Client(),
		vm,
		moVM,
		configSpec)
}

func reconcileAdvancedExtraConfig(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	pkglog.FromContextOrDefault(ctx).V(4).Info("Reconciling advanced extra config")

	return vmconfextraconfig.Reconcile(
		ctx,
		k8sClient,
		vcVM.Client(),
		vm,
		moVM,
		configSpec)
}

func reconcileNetworkExtraConfig(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	pkglog.FromContextOrDefault(ctx).V(4).Info("Reconciling network extra config")

	return vmconfnetworkextraconfig.Reconcile(
		ctx,
		k8sClient,
		vcVM.Client(),
		vm,
		moVM,
		configSpec)
}

// reconcileAffinity reconciles the VM's affinity policies and tags.
func reconcileAffinity(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec) error {

	if paused.ByAdmin(moVM) || paused.ByDevOps(vm) {
		return nil
	}

	var labelTags *virtualmachine.LabelDerivedTags
	if pkgcfg.FromContext(ctx).Features.TaggingAPI {
		pkglog.FromContextOrDefault(ctx).V(4).Info("Reconciling VM Tag resources")
		ownedTags, err := vmconfvmtags.ReconcileTagCRs(ctx, k8sClient, vm)
		if err != nil {
			return err
		}
		labelTags = &virtualmachine.LabelDerivedTags{
			Client:    k8sClient,
			OwnedTags: ownedTags,
		}
	}

	// Detach legacy affinity tags from VMs that predate the tag receipts.
	if rc := pkgctx.GetRestClient(ctx); rc != nil {
		if err := virtualmachine.ReconcileLegacyAffinityTagsDuringVMUpdate(
			ctx,
			tags.NewManager(rc),
			vm,
			moVM.Config,
			configSpec,
			pkgctx.GetVMTags(ctx)); err != nil {

			return err
		}
	}

	return virtualmachine.UpdateConfigSpecAffinity(
		ctx, vm, moVM.Config, configSpec, labelTags)
}

func doReconfigure(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine,
	vcVM *object.VirtualMachine,
	moVM mo.VirtualMachine,
	configSpec vimtypes.VirtualMachineConfigSpec) error {

	features := pkgcfg.FromContext(ctx).Features
	if features.FastDeploy {
		if err := reconcileDiskPromo(
			ctx,
			k8sClient,
			vm,
			vcVM,
			moVM,
			&configSpec); err != nil {

			return err
		}
	}

	if features.BringYourOwnEncryptionKey {
		if err := reconcileCrypto(
			ctx,
			k8sClient,
			vm,
			vcVM,
			moVM,
			&configSpec); err != nil {

			return err
		}
	}

	if features.AllDisksArePVCs {
		if err := reconcileRegisterUnmanagedDisks(
			ctx,
			k8sClient,
			vm,
			vcVM,
			moVM,
			&configSpec); err != nil {

			return err
		}
	}

	if features.ExtensionCompatConstraint {
		if err := reconcileExtensionCompatConstraint(
			ctx,
			k8sClient,
			vm,
			vcVM,
			moVM,
			&configSpec); err != nil {

			return err
		}
	}

	if err := reconcileBootOptions(
		ctx,
		k8sClient,
		vm,
		vcVM,
		moVM,
		&configSpec); err != nil {

		return err
	}

	if err := reconcileAnnotationsToExtraConfig(
		ctx,
		k8sClient,
		vm,
		vcVM,
		moVM,
		&configSpec); err != nil {

		return err
	}

	if features.VMServiceClasslessVM {
		if err := reconcileAdvancedExtraConfig(
			ctx,
			k8sClient,
			vm,
			vcVM,
			moVM,
			&configSpec); err != nil {

			return err
		}
		if err := reconcileNetworkExtraConfig(
			ctx,
			k8sClient,
			vm,
			vcVM,
			moVM,
			&configSpec); err != nil {

			return err
		}
	}

	if features.VSpherePolicies {
		if err := reconcileVSpherePolicies(
			ctx,
			k8sClient,
			vm,
			vcVM,
			moVM,
			&configSpec); err != nil {

			return err
		}
	}

	if features.VMHardAffinityDuringExecution {
		if err := reconcileAffinity(ctx, k8sClient, vm, moVM, &configSpec); err != nil {
			return err
		}
	}

	if features.VMSharedDisks {
		if err := reconcileVirtualControllers(
			ctx,
			k8sClient,
			vm,
			vcVM,
			moVM,
			&configSpec); err != nil {

			return err
		}

		if err := reconcileCdrom(
			ctx,
			k8sClient,
			vm,
			vcVM,
			moVM,
			&configSpec); err != nil {

			return err
		}
	}

	var defaultConfigSpec vimtypes.VirtualMachineConfigSpec
	if apiEquality.Semantic.DeepEqual(configSpec, defaultConfigSpec) {
		return nil
	}

	resVM := res.NewVMFromObject(vcVM)
	taskInfo, err := resVM.Reconfigure(ctx, &configSpec)

	UpdateVMGuestIDReconfiguredCondition(vm, configSpec, taskInfo)

	if err != nil {
		if network.IsNICUnitNumberCollisionFault(err) {
			// A colliding explicit NIC unit number is a permanent error, not
			// a retryable one: retrying an unchanged colliding payload faults
			// identically forever (T001 Q4/E08). Surface NoRequeueError so
			// the VM is not requeued; the original fault stays visible in the
			// message and via the wrapped error below.
			pkglog.FromContextOrDefault(ctx).Error(
				err, "NIC unit number collision on reconfigure is not retryable")
			return fmt.Errorf("failed to reconfigure vm: %w", pkgerr.NoRequeueError{
				Message: fmt.Sprintf(
					"NIC unit number collision: a device already occupies the requested unit number (permanent error, not retried): %v",
					err),
			})
		}
		return err
	}

	return ErrReconfigure
}

// UpdateVMGuestIDReconfiguredCondition deletes the VM's GuestIDReconfigured
// condition if the configSpec doesn't contain a guestID, or if the taskInfo
// does not contain an invalid guestID property error. Otherwise, it sets the
// condition to false with the invalid guest ID property value in the reason.
func UpdateVMGuestIDReconfiguredCondition(
	vm *vmopv1.VirtualMachine,
	configSpec vimtypes.VirtualMachineConfigSpec,
	taskInfo *vimtypes.TaskInfo) {

	if configSpec.GuestId != "" && vmutil.IsTaskInfoErrorInvalidGuestID(taskInfo) {
		conditions.MarkFalse(
			vm,
			vmopv1.GuestIDReconfiguredCondition,
			"Invalid",
			"The specified guest ID value is not supported: %s", configSpec.GuestId,
		)
		return
	}

	conditions.Delete(vm, vmopv1.GuestIDReconfiguredCondition)
}
