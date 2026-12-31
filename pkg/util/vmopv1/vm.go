// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmopv1

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-logr/logr"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	byokv1 "github.com/vmware-tanzu/vm-operator/external/byok/api/v1alpha1"
	cnsv1alpha1 "github.com/vmware-tanzu/vm-operator/external/vsphere-csi-driver/api/v1alpha1"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	spqutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/spq"
)

const (
	vmKind            = "VirtualMachine"
	vmiKind           = "VirtualMachineImage"
	cvmiKind          = "Cluster" + vmiKind
	imgNotFoundFormat = "no VM image exists for %q in namespace or cluster scope"
)

// ErrImageNotFound is returned from ResolveImageName if the image cannot be
// found at the namespace or cluster scopes. This type will return true when
// provided to the apierrors.IsNotFound function.
type ErrImageNotFound struct {
	msg string
}

func (e ErrImageNotFound) Error() string {
	return e.msg
}

func (e ErrImageNotFound) Status() metav1.Status {
	return metav1.Status{
		Reason: metav1.StatusReasonNotFound,
		Code:   http.StatusNotFound,
	}
}

// ResolveImageName resolves the provided name of a VM image either to a
// VirtualMachineImage resource or ClusterVirtualMachineImage resource.
func ResolveImageName(
	ctx context.Context,
	k8sClient client.Client,
	namespace, imgName string) (client.Object, error) {

	// Return early if the VM image name is empty.
	if imgName == "" {
		return nil, fmt.Errorf("imgName is empty")
	}

	// Query the image from the object name in order to set the result in
	// spec.image.
	if strings.HasPrefix(imgName, "vmi-") {

		var obj client.Object

		obj = &vmopv1.VirtualMachineImage{}
		if err := k8sClient.Get(
			ctx,
			client.ObjectKey{Namespace: namespace, Name: imgName},
			obj); err != nil {

			if !apierrors.IsNotFound(err) {
				return nil, err
			}

			obj = &vmopv1.ClusterVirtualMachineImage{}
			if err := k8sClient.Get(
				ctx,
				client.ObjectKey{Name: imgName},
				obj); err != nil {

				if !apierrors.IsNotFound(err) {
					return nil, err
				}

				return nil, ErrImageNotFound{
					msg: fmt.Sprintf(imgNotFoundFormat, imgName)}
			}
		}

		return obj, nil
	}

	var obj client.Object

	// Check if a single namespace scope image exists by the status name.
	var vmiList vmopv1.VirtualMachineImageList
	if err := k8sClient.List(ctx, &vmiList, client.InNamespace(namespace),
		client.MatchingFields{
			"status.name": imgName,
		},
	); err != nil {
		return nil, err
	}
	switch len(vmiList.Items) {
	case 0:
		break
	case 1:
		obj = &vmiList.Items[0]
	default:
		return nil, fmt.Errorf(
			"multiple VM images exist for %q in namespace scope", imgName)
	}

	// Check if a single cluster scope image exists by the status name.
	var cvmiList vmopv1.ClusterVirtualMachineImageList
	if err := k8sClient.List(ctx, &cvmiList, client.MatchingFields{
		"status.name": imgName,
	}); err != nil {
		return nil, err
	}
	switch len(cvmiList.Items) {
	case 0:
		break
	case 1:
		if obj != nil {
			return nil, fmt.Errorf(
				"multiple VM images exist for %q in namespace and cluster scope",
				imgName)
		}
		obj = &cvmiList.Items[0]
	default:
		return nil, fmt.Errorf(
			"multiple VM images exist for %q in cluster scope", imgName)
	}

	if obj == nil {
		return nil,
			ErrImageNotFound{msg: fmt.Sprintf(imgNotFoundFormat, imgName)}
	}

	return obj, nil
}

// DetermineHardwareVersion returns the hardware version recommended for the
// provided VirtualMachine based on its own spec.minHardwareVersion, as well as
// the hardware in the provided ConfigSpec and requirements of the given
// VirtualMachineImage.
func DetermineHardwareVersion(
	vm vmopv1.VirtualMachine,
	configSpec vimtypes.VirtualMachineConfigSpec,
	imgStatus vmopv1.VirtualMachineImageStatus) vimtypes.HardwareVersion {

	// Get the minimum hardware version required by the VM from the VM spec.
	vmMinVersion := vimtypes.HardwareVersion(vm.Spec.MinHardwareVersion) //nolint:gosec // disable G115

	// Check to see if the ConfigSpec specifies a hardware version.
	var configSpecVersion vimtypes.HardwareVersion
	if configSpec.Version != "" {
		configSpecVersion, _ = vimtypes.ParseHardwareVersion(configSpec.Version)
	}

	// If the ConfigSpec contained a valid hardware version, then the version
	// the VM will use is determined by comparing the ConfigSpec version and the
	// one from the VM's spec.minHardwareVersion field and returning the largest
	// of the two versions.
	if configSpecVersion.IsValid() {
		return max(vmMinVersion, configSpecVersion)
	}

	// A VM Class with an embedded ConfigSpec should have the version set, so
	// this is a ConfigSpec we created from the HW devices in the class. If the
	// image's version is too old to support passthrough devices or PVCs if
	// configured, bump the version so those devices will work.
	var imageVersion vimtypes.HardwareVersion
	if imgStatus.HardwareVersion != nil {
		imageVersion = vimtypes.HardwareVersion(*imgStatus.HardwareVersion) //nolint:gosec // disable G115
	}

	// This only catches PVCs set at VM create time.
	minVerFromDevs := MinHardwareVersionForDevices(
		imageVersion,
		pkgutil.HasVirtualPCIPassthroughDeviceChange(configSpec.DeviceChange),
		HasPVC(vm),
		hasvTPM(configSpec.DeviceChange))

	// Return the larger of the two versions. If both versions are zero, then
	// the underlying platform determines the default hardware version.
	return max(vmMinVersion, minVerFromDevs)
}

// MinHardwareVersionForDevices returns the lowest hardware version that the
// devices of a VM need, raised to imageVersion. VMs with PCI pass-through
// devices require a minimum hardware version, as do VMs with PVCs and vTPMs.
// The version required by PCI pass-through devices is higher than the one
// required by PVCs, so the first device kind that is present decides. It
// returns 0 when no device sets a floor and the image has no version.
func MinHardwareVersionForDevices(
	imageVersion vimtypes.HardwareVersion,
	passthrough, pvc, vtpm bool) vimtypes.HardwareVersion {

	switch {
	case passthrough:
		return max(imageVersion, pkgconst.MinSupportedHWVersionForPCIPassthruDevices)
	case pvc:
		return max(imageVersion, pkgconst.MinSupportedHWVersionForPVC)
	case vtpm:
		return max(imageVersion, pkgconst.MinSupportedHWVersionForVTPM)
	}
	return 0
}

// HasPVC returns true if any of spec.volumes contains a PVC.
func HasPVC(vm vmopv1.VirtualMachine) bool {
	for i := range vm.Spec.Volumes {
		if vm.Spec.Volumes[i].PersistentVolumeClaim != nil {
			return true
		}
	}
	return false
}

func hasvTPM(devChanges []vimtypes.BaseVirtualDeviceConfigSpec) bool {
	for i := range devChanges {
		if _, ok := devChanges[i].GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualTPM); ok {
			return true
		}
	}
	return false
}

// IsClasslessVM returns true if the provided VM was not deployed from a VM
// class.
func IsClasslessVM(vm vmopv1.VirtualMachine) bool {
	return vm.Spec.ClassName == ""
}

// IsImagelessVM returns true if the provided VM was not deployed from a VM
// image.
func IsImagelessVM(vm vmopv1.VirtualMachine) bool {
	return vm.Spec.Image == nil && vm.Spec.ImageName == ""
}

// ImageRefsEqual returns true if the two image refs match.
func ImageRefsEqual(ref1, ref2 *vmopv1.VirtualMachineImageRef) bool {
	if ref1 == nil && ref2 == nil {
		return true
	}

	if ref1 != nil && ref2 != nil {
		return *ref1 == *ref2
	}

	return false
}

// SyncStorageUsageForVM updates the StoragePolicyUsage resources that report
// the usage of the provided VM.
//
// The usage of the VM's StorageClass is always synced. When the
// StoragePolicyMutability capability is enabled and the VM has a
// VolumeAttributesClass, the usage of the VolumeAttributesClass is synced too,
// since the VM is reported there instead of to its StorageClass.
//
// This does not sync the usage that the VM used to be reported to when it moves
// to or between VolumeAttributesClasses. That is the responsibility of the
// watch on VMs that the StoragePolicyUsage controller registers, which learns
// the old VolumeAttributesClass from the update event.
func SyncStorageUsageForVM(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) {

	// Always sync the StorageClass, for VM deletion and snapshots.
	syncStorageUsage(
		ctx,
		vm.Namespace,
		spqutil.StorageClassKind,
		vm.Spec.StorageClass)

	if vm.Spec.VolumeAttributesClassName != "" &&
		pkgcfg.FromContext(ctx).Features.StoragePolicyMutability {

		syncStorageUsage(
			ctx,
			vm.Namespace,
			spqutil.VolumeAttributesClassKind,
			vm.Spec.VolumeAttributesClassName)
	}
}

// SyncStorageUsageForStorageClass updates the StoragePolicyUsage resources that
// are keyed by the named StorageClass in the provided namespace.
//
// This is for callers that only know the name of a StorageClass, such as the
// VirtualMachineSnapshot controller, which reports the usage of snapshots per
// StorageClass, including the StorageClass of a PersistentVolumeClaim. Callers
// that have a VM should use SyncStorageUsageForVM instead.
func SyncStorageUsageForStorageClass(
	ctx context.Context,
	namespace, storageClass string) {

	syncStorageUsage(ctx, namespace, spqutil.StorageClassKind, storageClass)
}

func syncStorageUsage(
	ctx context.Context,
	namespace, kind, name string) {

	go func() {
		if namespace == "" || name == "" {
			return
		}
		spqutil.FromContext(ctx) <- spqutil.NewSyncEvent(namespace, kind, name)
	}()
}

// SnapshotToVMMapperFn returns a mapper function that can be used to
// queue reconcile requests for the VirtualMachines in response to an
// event on the VirtualMachineSnapshot resource.
func SnapshotToVMMapperFn(
	ctx context.Context,
	logger logr.Logger,
) func(_ context.Context, o client.Object) []reconcile.Request {

	return func(_ context.Context, o client.Object) []reconcile.Request {
		snapshot := o.(*vmopv1.VirtualMachineSnapshot)
		logger := logger.WithValues("snapshotName", snapshot.Name, "namespace", snapshot.Namespace)

		// Only process snapshots that reference a VM
		if snapshot.Spec.VMName == "" {
			logger.V(4).Info("Skipping snapshot with no VM reference")
			return nil
		}

		// Only process snapshots that are not ready.
		if pkgcond.IsTrue(snapshot, vmopv1.VirtualMachineSnapshotReadyCondition) {
			logger.V(4).Info("Skipping snapshot that is already ready")
			return nil
		}

		logger.V(4).Info("Queuing VM reconciliation due to snapshot event", "vmName", snapshot.Spec.VMName)

		// Queue reconciliation for the referenced VM
		return []reconcile.Request{
			{
				NamespacedName: client.ObjectKey{
					Namespace: snapshot.Namespace,
					Name:      snapshot.Spec.VMName,
				},
			},
		}
	}
}

// EncryptionClassToVirtualMachineMapper returns a mapper function used to
// enqueue reconcile requests for VMs in response to an event on the
// EncryptionClass resource.
func EncryptionClassToVirtualMachineMapper(
	ctx context.Context,
	k8sClient client.Client) handler.MapFunc {

	if ctx == nil {
		panic("context is nil")
	}
	if k8sClient == nil {
		panic("k8sClient is nil")
	}

	// For a given EncryptionClass, return reconcile requests for VMs that
	// specify the same EncryptionClass.
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		if ctx == nil {
			panic("context is nil")
		}
		if o == nil {
			panic("object is nil")
		}
		obj, ok := o.(*byokv1.EncryptionClass)
		if !ok {
			panic(fmt.Sprintf("object is %T", o))
		}

		logger := pkglog.FromContextOrDefault(ctx).
			WithValues("name", o.GetName(), "namespace", o.GetNamespace())
		logger.V(4).Info("Reconciling all VMs referencing an EncryptionClass")

		// Find all VM resources that reference this EncryptionClass.
		vmList := &vmopv1.VirtualMachineList{}
		if err := k8sClient.List(
			ctx,
			vmList,
			client.InNamespace(obj.Namespace)); err != nil {

			if !apierrors.IsNotFound(err) {
				logger.Error(
					err,
					"Failed to list VirtualMachines for "+
						"reconciliation due to EncryptionClass watch")
			}
			return nil
		}

		// Populate reconcile requests for VMs that reference this
		// EncryptionClass.
		var requests []reconcile.Request
		for i := range vmList.Items {
			vm := vmList.Items[i]
			if vm.Spec.Crypto == nil {
				continue
			}
			if vm.Spec.Crypto.EncryptionClassName == obj.Name {
				requests = append(
					requests,
					reconcile.Request{
						NamespacedName: client.ObjectKey{
							Namespace: vm.Namespace,
							Name:      vm.Name,
						},
					})
			}
		}

		if len(requests) > 0 {
			logger.V(4).Info(
				"Reconciling VMs due to EncryptionClass watch",
				"requests", requests)
		}

		return requests
	}
}

// CnsRegisterVolumeToVirtualMachineMapper returns a mapper function used to
// enqueue reconcile requests for VMs in response to an event on the
// CnsRegisterVolume resource.
func CnsRegisterVolumeToVirtualMachineMapper(
	ctx context.Context,
	k8sClient client.Client) handler.MapFunc {

	if ctx == nil {
		panic("context is nil")
	}
	if k8sClient == nil {
		panic("k8sClient is nil")
	}

	// For a given CnsRegisterVolume, return reconcile requests for the VM
	// that owns it.
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		if ctx == nil {
			panic("context is nil")
		}
		if o == nil {
			panic("object is nil")
		}

		logger := pkglog.FromContextOrDefault(ctx).
			WithValues("name", o.GetName(), "namespace", o.GetNamespace())
		logger.V(4).Info("Reconciling VMs due to CnsRegisterVolume event")

		var requests []reconcile.Request

		for _, ownerRef := range o.GetOwnerReferences() {
			if ownerRef.Kind == vmKind {
				requests = append(requests, reconcile.Request{
					NamespacedName: client.ObjectKey{
						Namespace: o.GetNamespace(),
						Name:      ownerRef.Name,
					},
				})
				logger.V(4).Info("Found VM owner reference", "vm", ownerRef.Name)
			}
		}

		if len(requests) > 0 {
			logger.V(4).Info(
				"Reconciling VMs due to CnsRegisterVolume watch",
				"requests", requests)
		}

		return requests
	}
}

// CnsNodeVMBatchAttachmentToVirtualMachineMapper returns a mapper function
// used to enqueue reconcile requests for VMs in response to an event on the
// CnsNodeVMBatchAttachment resource.
// A reconcile request is only enqueued when all of the following are true:
//   - The CnsNodeVMBatchAttachment has an owner reference with Kind
//     "VirtualMachine".
//   - CnsNodeVMBatchAttachmentReportsCacheMiss returns true for the object.
func CnsNodeVMBatchAttachmentToVirtualMachineMapper(
	ctx context.Context,
) handler.MapFunc {

	if ctx == nil {
		panic("context is nil")
	}

	return func(ctx context.Context, o client.Object) []reconcile.Request {
		if ctx == nil {
			panic("context is nil")
		}
		if o == nil {
			panic("object is nil")
		}

		ba, ok := o.(*cnsv1alpha1.CnsNodeVMBatchAttachment)
		if !ok {
			panic(fmt.Sprintf("object is %T", o))
		}

		logger := pkglog.FromContextOrDefault(ctx).
			WithValues("name", o.GetName(), "namespace", o.GetNamespace())

		// Only enqueue for batch attachments that report a PVC volume-ID
		// cache miss; this is the signal that CSI has not yet resolved the
		// volume and a VM reconciliation should be triggered.
		if !CnsNodeVMBatchAttachmentReportsCacheMiss(ba) {
			logger.V(4).Info(
				"Skipping CnsNodeVMBatchAttachment without PVC volume-ID cache miss")
			return nil
		}

		var requests []reconcile.Request

		for _, ownerRef := range o.GetOwnerReferences() {
			if ownerRef.Kind == vmKind {
				requests = append(requests, reconcile.Request{
					NamespacedName: client.ObjectKey{
						Namespace: o.GetNamespace(),
						Name:      ownerRef.Name,
					},
				})
				logger.V(4).Info(
					"Queuing VM reconciliation due to CnsNodeVMBatchAttachment cache miss",
					"vmName", ownerRef.Name)
			}
		}

		if len(requests) > 0 {
			logger.V(4).Info(
				"Reconciling VMs due to CnsNodeVMBatchAttachment watch",
				"requests", requests)
		}

		return requests
	}
}

// PVCToVirtualMachineVolumeClaimNameMapper returns a mapper function used to enqueue
// reconcile requests for VirtualMachines that reference the Spec.Volumes.
func PVCToVirtualMachineVolumeClaimNameMapper(
	_ context.Context,
	k8sClient client.Client) handler.TypedMapFunc[*corev1.PersistentVolumeClaim, reconcile.Request] {

	if k8sClient == nil {
		panic("k8sClient is nil")
	}

	return func(ctx context.Context, pvc *corev1.PersistentVolumeClaim) []reconcile.Request {
		logger := pkglog.FromContextOrDefault(ctx).
			WithName("PVCToVirtualMachineVolumeClaimNameMapper").
			WithValues("name", pvc.Name, "namespace", pvc.Namespace)
		logger.V(4).Info("Reconciling VMs by ClaimName due to PVC event")

		// TODO(BMV): Can't use VMSpecVolumesPVCsIndexKey due to import cycles.
		const key = "spec.volumes.persistentVolumeClaim.claimName"

		list := &vmopv1.VirtualMachineList{}
		err := k8sClient.List(
			ctx,
			list,
			client.InNamespace(pvc.Namespace),
			client.MatchingFields{key: pvc.Name})
		if err != nil {
			logger.Error(err, "Failed to list VirtualMachines by ClaimName for PVC")
			return nil
		}

		requests := make([]reconcile.Request, 0, len(list.Items))
		for _, vm := range list.Items {
			requests = append(requests, reconcile.Request{
				NamespacedName: client.ObjectKey{
					Namespace: vm.Namespace,
					Name:      vm.Name,
				},
			})
		}

		if len(requests) > 0 {
			logger.V(4).Info(
				"Reconciling VMs due to PVC watch",
				"requests", requests)
		}

		return requests
	}
}

// KubernetesNodeLabelKey is the name of the label key used to identify a
// Kubernetes cluster node.
const KubernetesNodeLabelKey = "cluster.x-k8s.io/cluster-name"

// IsKubernetesNode returns true if the provided VM has the label
// cluster.x-k8s.io/cluster-name.
func IsKubernetesNode(vm vmopv1.VirtualMachine) bool {
	_, ok := vm.Labels[KubernetesNodeLabelKey]
	return ok
}

// GetContextWithWorkloadDomainIsolation gets a new context with the
// WorkloadDomainIsolation capability set to a value based on the provided VM.
func GetContextWithWorkloadDomainIsolation(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) context.Context {

	// Typically the WorkloadDomainIsolation will be enabled but older
	// versions of vSphere Kubernetes Service (VKS) do not support
	// that feature so it will be disabled. However, an old VKS version
	// should not impact non-VKS VMs so enable it for just those VMs.

	cfg := pkgcfg.FromContext(ctx)
	if cfg.Features.WorkloadDomainIsolation {
		return ctx
	}

	if IsKubernetesNode(*vm) {
		return ctx
	}

	// Enable WorkloadDomainIsolation for this non-VKS VM.
	// Layer the updated Config into the context so all logic beneath this
	// line in the call stack will use the updated value.
	cfg.Features.WorkloadDomainIsolation = true
	return pkgcfg.WithContext(ctx, cfg)
}

// ConvertPowerState converts a govomomi type power state to a
// VM Operator type power state.
func ConvertPowerState(logger logr.Logger,
	powerState vimtypes.VirtualMachinePowerState) vmopv1.VirtualMachinePowerState {
	switch powerState {
	case vimtypes.VirtualMachinePowerStatePoweredOn:
		return vmopv1.VirtualMachinePowerStateOn
	case vimtypes.VirtualMachinePowerStatePoweredOff:
		return vmopv1.VirtualMachinePowerStateOff
	case vimtypes.VirtualMachinePowerStateSuspended:
		return vmopv1.VirtualMachinePowerStateSuspended
	default:
		logger.Info("Unknown snapshot power state, defaulting to Off",
			"powerState", powerState)
		return vmopv1.VirtualMachinePowerStateOff
	}
}

// IsFSRSupported checks if Fast-Suspend-Resume is supported for the VM.
// A VM does not support FSR if,
// - One of its physical shared SCSI controllers has an attached disk.
func IsFSRSupported(vm vmopv1.VirtualMachine) bool {

	if vm.Spec.Hardware == nil {
		return true
	}

	controllersWithDisks := make(sets.Set[int32])
	for _, vol := range vm.Spec.Volumes {
		if vol.ControllerType == vmopv1.VirtualControllerTypeSCSI &&
			vol.ControllerBusNumber != nil {

			controllersWithDisks.Insert(*vol.ControllerBusNumber)
		}
	}

	// FSR is not supported if one of its shared SCSI controllers has an
	// attached disk.
	isFSRSupported := true

	// Check if one of its shared SCSI controllers has an attached disk.
	for _, controller := range vm.Spec.Hardware.SCSIControllers {
		if controller.SharingMode == vmopv1.VirtualControllerSharingModePhysical {
			if controllersWithDisks.Has(controller.BusNumber) {
				isFSRSupported = false
				break
			}
		}
	}

	return isFSRSupported
}

// GetVNUMANodeCount returns the configured virtual NUMA node count for the VM.
// Returns 0 when CPUAdvanced, Topology, or VNUMANodeCount is nil.
func GetVNUMANodeCount(vm *vmopv1.VirtualMachine) int32 {
	if vm.Spec.CPUAdvanced == nil || vm.Spec.CPUAdvanced.Topology == nil ||
		vm.Spec.CPUAdvanced.Topology.VNUMANodeCount == nil {
		return 0
	}
	return *vm.Spec.CPUAdvanced.Topology.VNUMANodeCount
}

// FullMemReservationSpecMet returns true when the VM spec describes full
// guest memory reservation via either mechanism accepted by vSphere:
//   - spec.memoryAdvanced.reservationLockedToMax == true
//   - spec.resources.requests.memory equals spec.memory
//
// Note: this checks only spec-declared intent. Callers that have access
// to the live vSphere ConfigInfo should additionally check
// ci.MemoryReservationLockedToMax and ci.MemoryAllocation.Reservation.
func FullMemReservationSpecMet(vm *vmopv1.VirtualMachine) bool {
	if vm.Spec.MemoryAdvanced != nil && vm.Spec.MemoryAdvanced.ReservationLockedToMax != nil &&
		*vm.Spec.MemoryAdvanced.ReservationLockedToMax {
		return true
	}
	res := vm.Spec.Resources
	if res != nil && res.Requests != nil && vm.Spec.Memory != nil &&
		res.Requests.Memory != nil &&
		res.Requests.Memory.Cmp(*vm.Spec.Memory) == 0 {
		return true
	}
	return false
}

// FirmwareIsEFI returns true when the VM's effective firmware type is EFI.
// It prefers spec.bootOptions.firmware and falls back to the live vSphere
// config (ci.Firmware) when the spec value is absent, mirroring the same
// precedence used during reconciliation.
func FirmwareIsEFI(vm *vmopv1.VirtualMachine, ci vimtypes.VirtualMachineConfigInfo) bool {
	firmware := ""
	if vm.Spec.BootOptions != nil {
		firmware = string(vm.Spec.BootOptions.Firmware)
	}
	if firmware == "" {
		firmware = ci.Firmware
	}
	return firmware == string(vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI)
}
