// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/cespare/xxhash/v2"
	"github.com/google/uuid"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/internal"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

const (
	csiRequestedTopologyAnnotation  = "csi.vsphere.volume-requested-topology"
	csiAccessibleTopologyAnnotation = "csi.vsphere.volume-accessible-topology"
)

func getPVCZones(pvc corev1.PersistentVolumeClaim, key string) sets.Set[string] {
	v, ok := pvc.Annotations[key]
	if !ok {
		return nil
	}

	zones := sets.Set[string]{}

	var topology []map[string]string
	if json.Unmarshal([]byte(v), &topology) == nil {
		for i := range topology {
			if z := topology[i]["topology.kubernetes.io/zone"]; z != "" {
				zones.Insert(z)
			}
		}
	}

	return zones
}

func getPVCRequestedZones(pvc corev1.PersistentVolumeClaim) sets.Set[string] {
	return getPVCZones(pvc, csiRequestedTopologyAnnotation)
}

func getPVCAccessibleZones(pvc corev1.PersistentVolumeClaim) sets.Set[string] {
	return getPVCZones(pvc, csiAccessibleTopologyAnnotation)
}

// IsHostLocalStorageProfile returns true if the storage policy with the given
// profile ID requires host-local storage, i.e. storage attached to and mounted
// on a single ESXi host.
//
// This reads the observed SPBM capability from the profile's StoragePolicy
// object rather than trusting an annotation on the StorageClass. A missing
// StoragePolicy, or one whose status has not been reconciled yet, is returned
// as an error rather than as false, because falsely reporting a host-local
// policy as ordinary storage would let the VM be placed on a host that cannot
// reach its disks — the exact failure this is meant to prevent. Callers should
// propagate the error and retry.
func IsHostLocalStorageProfile(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	profileID string) (bool, error) {

	if profileID == "" {
		return false, errors.New("storage policy profile ID is empty")
	}

	name := GetStoragePolicyObjectName(profileID)

	var obj infrav1.StoragePolicy
	if err := k8sClient.Get(
		ctx,
		ctrlclient.ObjectKey{
			Namespace: pkgcfg.FromContext(ctx).PodNamespace,
			Name:      name,
		},
		&obj); err != nil {

		return false, fmt.Errorf(
			"failed to get StoragePolicy %q for profile ID %q: %w",
			name, profileID, err)
	}

	if obj.Status.HostLocal == nil {
		return false, fmt.Errorf(
			"StoragePolicy %q for profile ID %q has not been reconciled yet",
			name, profileID)
	}

	return *obj.Status.HostLocal, nil
}

// IsVirtualMachineDataSourceRef returns true if the given PVC's data source is
// the VirtualMachine with the given name, i.e. the volume is one of that VM's
// own disks. Such disks are already in the VM's placement ConfigSpec and must
// not be counted twice.
//
// The name is compared as well as the API group and kind. A PVC that was
// registered from one VM's disk keeps that VM as its data source even after it
// is detached and attached to another VM, and to the other VM it is an ordinary
// volume.
func IsVirtualMachineDataSourceRef(
	pvc corev1.PersistentVolumeClaim,
	vmName string) bool {

	dsRef := pvc.Spec.DataSourceRef
	if dsRef == nil || dsRef.APIGroup == nil {
		return false
	}

	return *dsRef.APIGroup == vmopv1.GroupVersion.Group &&
		dsRef.Kind == "VirtualMachine" &&
		dsRef.Name == vmName
}

func GetPVCZoneConstraints(
	storageClasses map[string]storagev1.StorageClass,
	pvcs []corev1.PersistentVolumeClaim,
	vmName string) (sets.Set[string], error) {

	var zones sets.Set[string]

	for _, pvc := range pvcs {
		if IsVirtualMachineDataSourceRef(pvc, vmName) {
			// Skip the zonal constraint check for PVCs with us as the DataSourceRef since
			// those disks are in the placement ConfigSpec. Note that the reference may
			// point to another object type such as VolumeSnapshot.
			continue
		}

		var z sets.Set[string]

		// We don't expect anything else but check since we check CSI specific annotations below.
		if v, ok := pvc.Annotations["volume.kubernetes.io/storage-provisioner"]; ok && v != "csi.vsphere.vmware.com" {
			continue
		}

		switch pvc.Status.Phase {
		case corev1.ClaimBound:
			z = getPVCAccessibleZones(pvc)
			if z.Len() > 1 {
				if reqZones := getPVCRequestedZones(pvc); reqZones.Len() > 0 {
					// A PVC's accessible zones are all the zones that the PV datastore is accessible on,
					// which may include zones that were not requested. Constrain our candidates to the
					// accessible zones which were also requested.
					z = z.Intersection(reqZones)
				}
			}

		case corev1.ClaimPending:
			var isImmediate bool

			// We need to determine if the PVC's StorageClass is Immediate and we just
			// caught this PVC before it was bound, or otherwise it is WFFC and we need
			// to limit our placement candidates to its requested zones.

			// While we have the DefaultStorageClass feature gate enabled, we don't mark an
			// StorageClass with storageclass.kubernetes.io/is-default-class, so don't bother
			// trying to resolve that here now.
			if scName := pvc.Spec.StorageClassName; scName != nil && *scName != "" {
				if sc, ok := storageClasses[*scName]; ok {
					isImmediate = sc.VolumeBindingMode == nil || *sc.VolumeBindingMode == storagev1.VolumeBindingImmediate
				}
			}

			if isImmediate {
				// Must wait for this PVC to get bound so we know its accessible zones.
				return nil, pkgerr.NoRequeueErrorf("PVC %s is not bound", pvc.Name)
			}

			z = getPVCRequestedZones(pvc)

		default: // corev1.ClaimLost
			// TBD: For now preserve our prior behavior: don't explicitly fail here, and create the
			// VM and wait for the volume to be attached prior to powering on the VM.
			continue
		}

		if z.Len() > 0 {
			if zones == nil {
				zones = z
			} else {
				t := zones.Intersection(z)
				if t.Len() == 0 {
					return nil, fmt.Errorf("no allowed zones remaining after applying PVC zone constraints")
				}

				zones = t
			}
		}
	}

	return zones, nil
}

// ErrMissingParameter is returned from GetStoragePolicyID funcs if the object
// does not have the storage policy ID parameter.
type ErrMissingParameter struct {
	ObjectName    string
	ObjectKind    string
	ParameterName string
}

func (e ErrMissingParameter) String() string {
	return fmt.Sprintf(
		"%s %q does not have %q parameter",
		e.ObjectKind, e.ObjectName, e.ParameterName)
}

func (e ErrMissingParameter) Error() string {
	return e.String()
}

// GetStoragePolicyIDFromStorageClass returns the storage policy ID for a given StorageClass.
// If no ID is found, an error is returned.
// Use GetStoragePolicyID for abstraction of the source of the policy ID (StorageClass or VolumeAttributesClass (VAC) object).
func GetStoragePolicyIDFromStorageClass(obj storagev1.StorageClass) (string, error) {
	policyID := obj.Parameters[internal.StoragePolicyIDParameter]
	if policyID == "" {
		return "", ErrMissingParameter{
			ObjectName:    obj.Name,
			ObjectKind:    internal.StorageClassKind,
			ParameterName: internal.StoragePolicyIDParameter,
		}
	}
	return policyID, nil
}

// GetStoragePolicyIDFromVAC returns the storage policy ID for a given VAC.
// If no ID is found, an error is returned.
// Use GetStoragePolicyID for abstraction of the source of the policy ID (StorageClass or VolumeAttributesClass (VAC) object).
func GetStoragePolicyIDFromVAC(obj storagev1.VolumeAttributesClass) (string, error) {
	policyID := obj.Parameters[internal.StoragePolicyIDParameter]
	if policyID == "" {
		return "", ErrMissingParameter{
			ObjectName:    obj.Name,
			ObjectKind:    internal.VolumeAttributesClassKind,
			ParameterName: internal.StoragePolicyIDParameter,
		}
	}
	return policyID, nil
}

// GetVACNamesForStoragePolicyID returns the sorted names of
// the VolumeAttributesClass (VAC) objects that refer to the provided storage
// policy ID. VACs that do not specify a storage policy ID are ignored.
//
// More than one name may be returned, since more than one VAC may refer to the
// same storage policy.
func GetVACNamesForStoragePolicyID(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	policyID string) ([]string, error) {

	var list storagev1.VolumeAttributesClassList
	if err := k8sClient.List(ctx, &list); err != nil {
		return nil, fmt.Errorf("failed to list volume attributes classes: %w", err)
	}

	var names []string
	for i := range list.Items {
		id, err := GetStoragePolicyIDFromVAC(list.Items[i])
		if err != nil {
			continue
		}
		if id == policyID {
			names = append(names, list.Items[i].Name)
		}
	}
	slices.Sort(names)

	return names, nil
}

// StoragePolicySource identifies the Kubernetes object a VM references as the
// source of its storage policy ID.
type StoragePolicySource struct {
	// Kind is either "StorageClass" or "VolumeAttributesClass".
	Kind string

	// Name is the name of the object. It is empty if the VM references neither
	// a StorageClass nor a VolumeAttributesClass.
	Name string
}

// IsVolumeAttributesClass returns true if the source is a
// VolumeAttributesClass.
func (s StoragePolicySource) IsVolumeAttributesClass() bool {
	return s.Kind == internal.VolumeAttributesClassKind
}

// GetStoragePolicyIDAndSource returns the storage policy ID for a given VM
// along with the object the ID comes from.
// The storage policy ID can be obtained from the VolumeAttributesClass (VAC)
// object, depending on if the StoragePolicyMutability feature is enabled.
// If the feature is disabled or VAC doesn't specify the policy ID,
// the storage policy ID is obtained from the StorageClass.
//
// Throws an error if the VolumeAttributesClass field is used while the
// StoragePolicyMutability feature is disabled.
//
// The source is always the object the VM references, even if an error is
// returned, so callers can attribute the error to it. For example, if the
// feature is disabled and the VM specifies a VolumeAttributesClass, the source
// is that VolumeAttributesClass and the error says the capability is not
// enabled.
func GetStoragePolicyIDAndSource(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm vmopv1.VirtualMachine) (string, StoragePolicySource, error) {

	var srcPolicyObj StoragePolicySource

	// VolumeAttributeClass's policyID trumps StorageClass's policyID.

	if vm.Spec.VolumeAttributesClassName != "" {
		srcPolicyObj = StoragePolicySource{
			Kind: internal.VolumeAttributesClassKind,
			Name: vm.Spec.VolumeAttributesClassName,
		}

		if !pkgcfg.FromContext(ctx).Features.StoragePolicyMutability {
			return "", srcPolicyObj, fmt.Errorf(
				"%s %q object is specified but capability is not enabled",
				srcPolicyObj.Kind, srcPolicyObj.Name,
			)
		}
		vac := &storagev1.VolumeAttributesClass{}
		if err := k8sClient.Get(ctx, ctrlclient.ObjectKey{Name: srcPolicyObj.Name}, vac); err != nil {
			return "", srcPolicyObj, err
		}

		policyID, err := GetStoragePolicyIDFromVAC(*vac)
		if err != nil {
			return "", srcPolicyObj, err
		}
		return policyID, srcPolicyObj, nil
	}

	srcPolicyObj = StoragePolicySource{
		Kind: internal.StorageClassKind,
		Name: vm.Spec.StorageClass,
	}

	if srcPolicyObj.Name == "" {
		return "", srcPolicyObj, fmt.Errorf("%s object is empty", srcPolicyObj.Kind)
	}

	sc := &storagev1.StorageClass{}
	if err := k8sClient.Get(ctx, ctrlclient.ObjectKey{Name: srcPolicyObj.Name}, sc); err != nil {
		return "", srcPolicyObj, err
	}

	policyID, err := GetStoragePolicyIDFromStorageClass(*sc)
	if err != nil {
		return "", srcPolicyObj, err
	}
	return policyID, srcPolicyObj, nil
}

// GetStoragePolicyID returns the storage policy ID for a given VM. It calls
// GetStoragePolicyIDAndSource and discards the source, so the ID is resolved,
// and errors are returned, exactly as described there.
func GetStoragePolicyID(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm vmopv1.VirtualMachine) (string, error) {

	policyID, _, err := GetStoragePolicyIDAndSource(ctx, k8sClient, vm)
	return policyID, err
}

// SetStoragePolicyID sets the storage policy ID on the given StorageClass.
// An empty id removes the parameter from the StorageClass.
func SetStoragePolicyID(obj *storagev1.StorageClass, id string) {
	if obj == nil {
		panic("storageClass is nil")
	}
	if id == "" {
		delete(obj.Parameters, internal.StoragePolicyIDParameter)
		return
	}
	if obj.Parameters == nil {
		obj.Parameters = map[string]string{}
	}
	obj.Parameters[internal.StoragePolicyIDParameter] = id
}

// IsEncryptedStorageClass returns true if the provided StorageClass name was
// marked as encrypted. If encryption is supported, the StorageClass's profile
// ID is also returned. That includes the error case where checking whether or
// not the StorageClass's storage policy is encrypted fails, so the caller can
// report which storage policy it was.
//
// This function only knows about StorageClasses. To check the storage policy of
// a VM, use IsEncryptedStoragePolicyForVM, which also honors the VM's
// VolumeAttributesClass, and to check the storage policy of a PVC, use
// IsEncryptedStoragePolicyForPVC.
func IsEncryptedStorageClass(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	name string) (bool, string, error) {

	var obj storagev1.StorageClass
	if err := k8sClient.Get(
		ctx,
		ctrlclient.ObjectKey{Name: name},
		&obj); err != nil {

		return false, "", ctrlclient.IgnoreNotFound(err)
	}

	profileID, _ := GetStoragePolicyIDFromStorageClass(obj)
	if profileID == "" {
		return false, "", nil
	}

	// The profile ID was just read from the StorageClass, so there is no need
	// to list all StorageClasses and VolumeAttributesClasses to find it again.
	ok, err := IsEncryptedStoragePolicy(ctx, k8sClient, profileID)
	if err != nil {
		return false, profileID, err
	}

	return ok, profileID, nil
}

// IsVMUnderVAC returns true if the provided VM specifies a
// VolumeAttributesClass and the StoragePolicyMutability capability is enabled.
// The VM's storage policy then comes from the VolumeAttributesClass, not the
// StorageClass. While the capability is not enabled the VolumeAttributesClass
// is not considered, just as for a PVC, see IsPVCUnderVAC. A VM can still
// specify one then, since the field can be left unchanged after the
// capability is disabled.
func IsVMUnderVAC(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) bool {

	return vm.Spec.VolumeAttributesClassName != "" &&
		pkgcfg.FromContext(ctx).Features.StoragePolicyMutability
}

// IsEncryptedStoragePolicyForVM returns true if the storage policy that
// applies to the provided VM is marked as encrypted. If the policy is
// resolved, its profile ID is also returned. That includes the error case
// where checking whether or not the resolved policy is encrypted fails, so
// the caller can report which storage policy it was.
//
// When the VM is not under a VolumeAttributesClass, see IsVMUnderVAC, the
// policy is the one of spec.storageClass. A StorageClass that is empty, does
// not exist, or does not specify a storage policy ID is not an error. The VM is
// simply not encrypted.
//
// When the VM is under a VolumeAttributesClass, the policy is resolved with
// GetStoragePolicyIDAndSource, so the VolumeAttributesClass's policy takes
// precedence over the StorageClass's.
func IsEncryptedStoragePolicyForVM(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine) (bool, string, error) {

	if !IsVMUnderVAC(ctx, vm) {
		// A VM that is not under a VolumeAttributesClass keeps the behavior it has
		// always had: a StorageClass that is empty, does not exist, or does not
		// specify a storage policy ID is not encrypted, and is not an error.
		if vm.Spec.StorageClass == "" {
			// Do not get a StorageClass with an empty name, as a client that is
			// not backed by a cache fails that request instead of returning a
			// not-found error.
			return false, "", nil
		}
		return IsEncryptedStorageClass(ctx, k8sClient, vm.Spec.StorageClass)
	}

	profileID, src, err := GetStoragePolicyIDAndSource(ctx, k8sClient, *vm)
	if err != nil {
		return false, "", fmt.Errorf(
			"failed to get storage policy ID from %s %q: %w",
			src.Kind, src.Name, err)
	}

	// The profile ID was just resolved from the VolumeAttributesClass, so there
	// is no need to list all of them again to find it.
	ok, err := IsEncryptedStoragePolicy(ctx, k8sClient, profileID)
	if err != nil {
		return false, profileID, fmt.Errorf(
			"failed to check if storage policy %q from %s %q is encrypted: %w",
			profileID, src.Kind, src.Name, err)
	}

	return ok, profileID, nil
}

// IsPVCUnderVAC returns true if the provided PVC specifies a
// VolumeAttributesClass and the StoragePolicyMutability capability is enabled.
// The PVC's storage policy then comes from the VolumeAttributesClass, not the
// StorageClass, and the PVC's storage policy, and the encryption that policy
// requires, is applied by the migration CR that moves the PVC to it (the
// VirtualMachineInfraMigration for an attached PVC), not by VM Operator.
func IsPVCUnderVAC(
	ctx context.Context,
	pvc *corev1.PersistentVolumeClaim) bool {

	return ptr.Deref(pvc.Spec.VolumeAttributesClassName) != "" &&
		pkgcfg.FromContext(ctx).Features.StoragePolicyMutability
}

// GetStoragePolicyIDForPVC returns the ID of the storage policy that applies to
// the provided PVC, or "" if the PVC has no StorageClass.
//
// When the PVC specifies spec.volumeAttributesClassName and the
// StoragePolicyMutability capability is enabled, the policy is the one of the
// VolumeAttributesClass, which takes precedence over the StorageClass's. This
// is the same precedence IsEncryptedStoragePolicyForPVC applies.
func GetStoragePolicyIDForPVC(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	pvc corev1.PersistentVolumeClaim) (string, error) {

	if IsPVCUnderVAC(ctx, &pvc) {
		return getStoragePolicyIDFromVACName(
			ctx, k8sClient, ptr.Deref(pvc.Spec.VolumeAttributesClassName))
	}

	scName := ptr.Deref(pvc.Spec.StorageClassName)
	if scName == "" {
		return "", nil
	}

	var sc storagev1.StorageClass
	if err := k8sClient.Get(
		ctx,
		ctrlclient.ObjectKey{Name: scName},
		&sc); err != nil {

		return "", fmt.Errorf(
			"failed to get storage policy ID from %s %q: %w",
			internal.StorageClassKind, scName, err)
	}

	profileID, err := GetStoragePolicyIDFromStorageClass(sc)
	if err != nil {
		return "", fmt.Errorf(
			"failed to get storage policy ID from %s %q: %w",
			internal.StorageClassKind, scName, err)
	}

	return profileID, nil
}

// getStoragePolicyIDFromVACName returns the ID of the storage policy of the
// VolumeAttributesClass with the given name.
func getStoragePolicyIDFromVACName(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vacName string) (string, error) {

	var vac storagev1.VolumeAttributesClass
	if err := k8sClient.Get(
		ctx,
		ctrlclient.ObjectKey{Name: vacName},
		&vac); err != nil {

		return "", fmt.Errorf(
			"failed to get storage policy ID from %s %q: %w",
			internal.VolumeAttributesClassKind, vacName, err)
	}

	profileID, err := GetStoragePolicyIDFromVAC(vac)
	if err != nil {
		return "", fmt.Errorf(
			"failed to get storage policy ID from %s %q: %w",
			internal.VolumeAttributesClassKind, vacName, err)
	}

	return profileID, nil
}

// IsEncryptedStoragePolicyForPVC returns true if the storage policy that
// applies to the provided PVC is marked as encrypted. If the policy is
// resolved, its profile ID is also returned. That includes the error case
// where checking whether or not the resolved policy is encrypted fails, so
// the caller can report which storage policy it was.
//
// When the PVC specifies spec.volumeAttributesClassName and the
// StoragePolicyMutability capability is enabled, the policy is the one of the
// VolumeAttributesClass, which takes precedence over the StorageClass's.
// Similar behavior as the VM.
func IsEncryptedStoragePolicyForPVC(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	pvc *corev1.PersistentVolumeClaim) (bool, string, error) {

	if !IsPVCUnderVAC(ctx, pvc) {
		storageClassName := ptr.Deref(pvc.Spec.StorageClassName)
		if storageClassName == "" {
			return false, "", nil
		}
		return IsEncryptedStorageClass(ctx, k8sClient, storageClassName)
	}

	// VolumeAttributeClass's policyID trumps StorageClass's policyID.

	vacName := ptr.Deref(pvc.Spec.VolumeAttributesClassName)
	profileID, err := getStoragePolicyIDFromVACName(ctx, k8sClient, vacName)
	if err != nil {
		return false, "", err
	}

	// The profile ID was just resolved from the VolumeAttributesClass, so there
	// is no need to list all of them again to find it.
	ok, err := IsEncryptedStoragePolicy(ctx, k8sClient, profileID)
	if err != nil {
		return false, profileID, fmt.Errorf(
			"failed to check if storage policy %q from %s %q is encrypted: %w",
			profileID, internal.VolumeAttributesClassKind, vacName, err)
	}

	return ok, profileID, nil
}

// IsEncryptedStorageProfile returns true if the provided storage profile ID was
// marked as encrypted.
func IsEncryptedStorageProfile(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	profileID string) (bool, error) {

	foundStorageProfile := false

	if pkgcfg.FromContext(ctx).Features.StoragePolicyMutability {
		var volumeAttributesClasses storagev1.VolumeAttributesClassList
		if err := k8sClient.List(ctx, &volumeAttributesClasses); err != nil {
			return false, err
		}
		foundStorageProfile = slices.IndexFunc(volumeAttributesClasses.Items,
			func(volumeAttributesClass storagev1.VolumeAttributesClass) bool {
				pid, _ := GetStoragePolicyIDFromVAC(volumeAttributesClass)
				return pid == profileID
			},
		) != -1
	}

	if !foundStorageProfile {
		var storageClasses storagev1.StorageClassList
		if err := k8sClient.List(ctx, &storageClasses); err != nil {
			return false, err
		}
		foundStorageProfile = slices.IndexFunc(storageClasses.Items,
			func(storageClass storagev1.StorageClass) bool {
				pid, _ := GetStoragePolicyIDFromStorageClass(storageClass)
				return pid == profileID
			},
		) != -1
	}

	if !foundStorageProfile {
		return false, fmt.Errorf(
			"storage class with profile ID %s not found",
			profileID,
		)
	}

	return IsEncryptedStoragePolicy(ctx, k8sClient, profileID)
}

// IsEncryptedStoragePolicy returns true if the StoragePolicy for the provided
// profile ID is marked as encrypted. Unlike IsEncryptedStorageProfile, it does
// not list StorageClasses or VolumeAttributesClasses to confirm that one
// references the profile ID, so it should only be used when the caller already
// read the profile ID from such an object.
func IsEncryptedStoragePolicy(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	profileID string) (bool, error) {

	storagePolicyName := GetStoragePolicyObjectName(profileID)
	if storagePolicyName == "" {
		return false, fmt.Errorf(
			"was not able to construct a storage policy name for profile ID %s",
			profileID,
		)
	}

	key := ctrlclient.ObjectKey{
		Namespace: pkgcfg.FromContext(ctx).PodNamespace,
		Name:      storagePolicyName,
	}
	var storagePolicy infrav1.StoragePolicy
	if err := k8sClient.Get(ctx, key, &storagePolicy); err != nil {
		return false, err
	}

	return storagePolicy.Status.Encrypted, nil
}

// GetStoragePolicyObjectName returns the expected name of a StoragePolicy
// object based on the policy's profile ID.
func GetStoragePolicyObjectName(profileID string) string {
	if profileID == "" {
		return ""
	}

	if _, err := uuid.Parse(profileID); err != nil {

		if !testing.Testing() {
			// If not used for testing then an invalid profile ID should
			// return an empty string to indicate this is invalid.
			return ""
		}

		logger := pkglog.FromContextOrDefault(context.Background()).
			WithName("GetStoragePolicyObjectName").
			V(0)
		logger.Error(
			nil,
			"!!! GetStoragePolicyObjectName called with invalid profileID !!!",
			"profileID", profileID)

		// If the provided profileID is not a valid UUID, then just hash it to
		// construct the StoragePolicy name. This is for testing.
		h := xxhash.New()
		if _, err := h.Write([]byte(profileID)); err != nil {
			panic(err)
		}
		return fmt.Sprintf("pol-%x", h.Sum(nil))
	}

	s := strings.ReplaceAll(strings.ToLower(profileID), "-", "")
	return fmt.Sprintf("pol-%s-%s", s[0:8], s[16:32])
}

// MarkEncryptedStorageClass records the provided StorageClass as encrypted.
func MarkEncryptedStorageClass(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	storageClass storagev1.StorageClass,
	encrypted bool) error {

	profileID, err := GetStoragePolicyIDFromStorageClass(storageClass)
	if err != nil {
		return err
	}

	var (
		obj = infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: pkgcfg.FromContext(ctx).PodNamespace,
				Name:      GetStoragePolicyObjectName(profileID),
			},
		}
		ownerRef = internal.GetOwnerRefForStorageClass(storageClass)
	)

	// Get the StoragePolicy.
	if err := k8sClient.Get(
		ctx,
		ctrlclient.ObjectKeyFromObject(&obj),
		&obj); err != nil {

		// Return any error other than 404.
		if !apierrors.IsNotFound(err) {
			return err
		}

		//
		// The StoragePolicy was not found.
		//

		// The StoragePolicy does not already exist, so go ahead and create the
		// StoragePolicy and return early.
		obj.OwnerReferences = []metav1.OwnerReference{ownerRef}
		obj.Spec.ID = profileID
		if err := k8sClient.Create(ctx, &obj); err != nil {
			return fmt.Errorf("failed to create StoragePolicy \"%s/%s\" "+
				"for StorageClass %q: %w",
				obj.Namespace,
				obj.Name,
				storageClass.Name,
				err)
		}

		obj.Status.Encrypted = encrypted
		if err := k8sClient.Status().Update(ctx, &obj); err != nil {
			return fmt.Errorf("failed to update StoragePolicy \"%s/%s\" "+
				"for StorageClass %q: %w",
				obj.Namespace,
				obj.Name,
				storageClass.Name,
				err)
		}

		return nil
	}

	//
	// The StoragePolicy already exists, so check if it needs to be updated.
	//

	var (
		alreadyEncrypted    = obj.Status.Encrypted
		storageClassIsOwner = slices.Contains(obj.OwnerReferences, ownerRef)
	)

	if encrypted && alreadyEncrypted && storageClassIsOwner {
		// The StorageClass should be marked encrypted, and the
		// StoragePolicy already reflects that. There is nothing to do, so
		// return early.
		return nil

	} else if !encrypted && !alreadyEncrypted && storageClassIsOwner {
		// The StorageClass should NOT be marked encrypted, and the
		// StoragePolicy already reflects that. There is nothing to do, so
		// return early.
		return nil
	}

	// Create the patch used to update the StoragePolicy.
	objPatch := ctrlclient.StrategicMergeFrom(
		obj.DeepCopyObject().(ctrlclient.Object))

	if !storageClassIsOwner {
		obj.OwnerReferences = append(obj.OwnerReferences, ownerRef)
	}
	obj.Status.Encrypted = encrypted

	// Patch the StoragePolicy with the change.
	if err := k8sClient.Patch(ctx, &obj, objPatch); err != nil {
		return fmt.Errorf("failed to patch StoragePolicy \"%s/%s\" "+
			"for StorageClass %q: %w",
			obj.Namespace,
			obj.Name,
			storageClass.Name,
			err)
	}

	return nil
}
