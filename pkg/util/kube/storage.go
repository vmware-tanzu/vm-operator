// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/cespare/xxhash/v2"
	"github.com/google/uuid"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/internal"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

// IsHostLocalStorageProfile reports whether the policy requires host-local
// storage. See [StoragePolicyResolver.IsHostLocalPolicy].
func IsHostLocalStorageProfile(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	profileID string) (bool, error) {

	return newUncachedStoragePolicyResolver(k8sClient).IsHostLocalPolicy(ctx, profileID)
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

// GetStoragePolicyIDAndSource returns the VM's storage policy ID and the
// class that supplies it. See [StoragePolicyResolver.PolicyIDAndSourceForVM].
func GetStoragePolicyIDAndSource(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm vmopv1.VirtualMachine) (string, StoragePolicySource, error) {

	return newUncachedStoragePolicyResolver(k8sClient).PolicyIDAndSourceForVM(ctx, &vm)
}

// GetStoragePolicyID returns the VM's storage policy ID.
// See [GetStoragePolicyIDAndSource] for how the policy is selected.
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

// IsEncryptedStorageClass reports whether the named StorageClass uses an
// encrypted policy and returns its profile ID.
// See [StoragePolicyResolver.IsEncryptedStorageClass].
func IsEncryptedStorageClass(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	name string) (bool, string, error) {

	return newUncachedStoragePolicyResolver(k8sClient).IsEncryptedStorageClass(ctx, name)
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

// IsEncryptedStoragePolicyForVM reports whether the VM's effective policy
// is encrypted and returns its profile ID.
// See [StoragePolicyResolver.IsEncryptedForVM].
func IsEncryptedStoragePolicyForVM(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vm *vmopv1.VirtualMachine) (bool, string, error) {

	return newUncachedStoragePolicyResolver(k8sClient).IsEncryptedForVM(ctx, vm)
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

// GetStoragePolicyIDForPVC returns the PVC's effective storage policy ID.
// See [StoragePolicyResolver.PolicyIDForPVC].
func GetStoragePolicyIDForPVC(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	pvc corev1.PersistentVolumeClaim) (string, error) {

	return newUncachedStoragePolicyResolver(k8sClient).PolicyIDForPVC(ctx, &pvc)
}

// IsEncryptedStoragePolicyForPVC reports whether the PVC's effective policy
// is encrypted and returns its profile ID.
// See [StoragePolicyResolver.IsEncryptedForPVC].
func IsEncryptedStoragePolicyForPVC(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	pvc *corev1.PersistentVolumeClaim) (bool, string, error) {

	return newUncachedStoragePolicyResolver(k8sClient).IsEncryptedForPVC(ctx, pvc)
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

	return newUncachedStoragePolicyResolver(k8sClient).IsEncryptedPolicy(ctx, profileID)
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
