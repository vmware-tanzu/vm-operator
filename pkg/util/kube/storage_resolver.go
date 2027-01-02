// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/internal"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

// StoragePolicyResolver resolves the storage policy of VMs, PVCs and
// StorageClasses, and answers questions about that policy, such as whether it
// is encrypted or host-local.
//
// A single question typically costs several reads: the StorageClass or
// VolumeAttributesClass that names the policy, and then the StoragePolicy
// that carries its observed status. The resolver caches classes by name and
// policies by namespace and profile ID. One policy read answers both encryption
// and host-local checks. For host-local PVCs it also remembers the last
// successful mapping from ESXi host ID to Supervisor Node name.
//
// Successful reads are memoized, as is a StorageClass that does not exist,
// since a missing StorageClass is not an error when asking if its policy is
// encrypted. Any other failed read, including a missing VolumeAttributesClass
// or StoragePolicy, is returned to every caller that triggers it, so each still
// observes, and may report, its own error, and a transient failure is not
// remembered.
//
// The lifetime of a resolver should be a single operation, such as one
// reconcile step or one admission request, since nothing is ever invalidated.
// A resolver is not safe for concurrent use. Objects it returns are shared
// with the cache and MUST be treated as read-only.
type StoragePolicyResolver struct {
	client          ctrlclient.Client
	storageClasses  objectCache[storagev1.StorageClass]
	volumeAttrClass objectCache[storagev1.VolumeAttributesClass]
	storagePolicies map[storagePolicyKey]*infrav1.StoragePolicy
	hostID          string
	nodeName        string
}

type storagePolicyKey struct {
	namespace string
	profileID string
}

// NewStoragePolicyResolver returns a resolver that caches lookups across
// calls within a single operation.
func NewStoragePolicyResolver(
	k8sClient ctrlclient.Client) *StoragePolicyResolver {

	return &StoragePolicyResolver{
		client: k8sClient,
		storageClasses: objectCache[storagev1.StorageClass]{
			entries: map[ctrlclient.ObjectKey]objectCacheEntry[storagev1.StorageClass]{},
			// A missing StorageClass is not an error when asking if its policy is
			// encrypted, it is just not encrypted, so the answer is remembered.
			rememberNotFound: true,
		},
		volumeAttrClass: newObjectCache[storagev1.VolumeAttributesClass](),
		storagePolicies: make(map[storagePolicyKey]*infrav1.StoragePolicy),
	}
}

// newUncachedStoragePolicyResolver leaves the cache maps nil for standalone
// helpers that perform a single lookup and cannot reuse the results.
func newUncachedStoragePolicyResolver(
	k8sClient ctrlclient.Client) *StoragePolicyResolver {

	return &StoragePolicyResolver{client: k8sClient}
}

// StorageClass returns the StorageClass with the given name.
func (r *StoragePolicyResolver) StorageClass(
	ctx context.Context,
	name string) (*storagev1.StorageClass, error) {

	return r.storageClasses.get(
		ctx, r.client, ctrlclient.ObjectKey{Name: name})
}

// VolumeAttributesClass returns the VolumeAttributesClass with the given name.
func (r *StoragePolicyResolver) VolumeAttributesClass(
	ctx context.Context,
	name string) (*storagev1.VolumeAttributesClass, error) {

	return r.volumeAttrClass.get(
		ctx, r.client, ctrlclient.ObjectKey{Name: name})
}

// StoragePolicy returns the StoragePolicy object for the given profile ID.
func (r *StoragePolicyResolver) StoragePolicy(
	ctx context.Context,
	profileID string) (*infrav1.StoragePolicy, error) {

	key := storagePolicyKey{namespace: pkgcfg.FromContext(ctx).PodNamespace, profileID: profileID}
	if policy := r.storagePolicies[key]; policy != nil {
		return policy, nil
	}

	name := GetStoragePolicyObjectName(profileID)
	if name == "" {
		return nil, fmt.Errorf(
			"was not able to construct a storage policy name for profile ID %s",
			profileID)
	}

	policy := &infrav1.StoragePolicy{}
	objKey := ctrlclient.ObjectKey{Namespace: key.namespace, Name: name}
	if err := r.client.Get(ctx, objKey, policy); err != nil {
		return nil, err
	}
	if r.storagePolicies != nil {
		r.storagePolicies[key] = policy
	}
	return policy, nil
}

// PolicyIDForStorageClass returns the storage policy ID of the StorageClass
// with the given name.
func (r *StoragePolicyResolver) PolicyIDForStorageClass(
	ctx context.Context,
	name string) (string, error) {

	sc, err := r.StorageClass(ctx, name)
	if err != nil {
		return "", err
	}
	return GetStoragePolicyIDFromStorageClass(*sc)
}

// PolicyIDForVolumeAttributesClass returns the storage policy ID of the
// VolumeAttributesClass with the given name.
func (r *StoragePolicyResolver) PolicyIDForVolumeAttributesClass(
	ctx context.Context,
	name string) (string, error) {

	vac, err := r.VolumeAttributesClass(ctx, name)
	if err != nil {
		return "", err
	}
	return GetStoragePolicyIDFromVAC(*vac)
}

// PolicyIDAndSourceForVM returns the VM's storage policy ID and the class
// that supplies it. A specified VolumeAttributesClass takes precedence over
// the StorageClass and requires StoragePolicyMutability to be enabled.
// The source identifies the referenced class even when resolution fails.
func (r *StoragePolicyResolver) PolicyIDAndSourceForVM(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) (string, StoragePolicySource, error) {

	// VolumeAttributeClass's policyID trumps StorageClass's policyID.

	if vm.Spec.VolumeAttributesClassName != "" {
		src := StoragePolicySource{
			Kind: internal.VolumeAttributesClassKind,
			Name: vm.Spec.VolumeAttributesClassName,
		}

		if !pkgcfg.FromContext(ctx).Features.StoragePolicyMutability {
			return "", src, fmt.Errorf(
				"%s %q object is specified but capability is not enabled",
				src.Kind, src.Name)
		}

		policyID, err := r.PolicyIDForVolumeAttributesClass(ctx, src.Name)
		return policyID, src, err
	}

	src := StoragePolicySource{
		Kind: internal.StorageClassKind,
		Name: vm.Spec.StorageClass,
	}
	if src.Name == "" {
		return "", src, fmt.Errorf("%s object is empty", src.Kind)
	}

	policyID, err := r.PolicyIDForStorageClass(ctx, src.Name)
	return policyID, src, err
}

// PolicyIDForVM returns the VM's storage policy ID using
// [StoragePolicyResolver.PolicyIDAndSourceForVM].
func (r *StoragePolicyResolver) PolicyIDForVM(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) (string, error) {

	policyID, _, err := r.PolicyIDAndSourceForVM(ctx, vm)
	return policyID, err
}

// PolicyIDAndSourceForPVC returns the ID of the storage policy that applies to
// the PVC, along with the object the ID comes from. The source is the PVC's
// VolumeAttributesClass when it is under one, see IsPVCUnderVAC, and otherwise
// its StorageClass. If the PVC has neither, the ID and the source's name are
// empty, and that is not an error.
//
// The source is returned even if there is an error, so callers can tell which
// kind of class the error is about.
func (r *StoragePolicyResolver) PolicyIDAndSourceForPVC(
	ctx context.Context,
	pvc *corev1.PersistentVolumeClaim) (string, StoragePolicySource, error) {

	var (
		src      StoragePolicySource
		policyID string
		err      error
	)

	// VolumeAttributesClass's policyID trumps StorageClass's policyID.

	if IsPVCUnderVAC(ctx, pvc) {
		src.Kind = internal.VolumeAttributesClassKind
		src.Name = ptr.Deref(pvc.Spec.VolumeAttributesClassName)
		policyID, err = r.PolicyIDForVolumeAttributesClass(ctx, src.Name)
	} else {
		src.Kind = internal.StorageClassKind
		src.Name = ptr.Deref(pvc.Spec.StorageClassName)
		if src.Name == "" {
			// Do not get a StorageClass with an empty name, as a client that is
			// not backed by a cache fails that request instead of returning a
			// not-found error.
			return "", src, nil
		}
		policyID, err = r.PolicyIDForStorageClass(ctx, src.Name)
	}

	if err != nil {
		return "", src, fmt.Errorf(
			"failed to get storage policy ID from %s %q: %w",
			src.Kind, src.Name, err)
	}
	return policyID, src, nil
}

// PolicyIDForPVC returns the PVC's effective storage policy ID, or an empty
// string if the PVC has neither an applicable VolumeAttributesClass nor a
// StorageClass. See [StoragePolicyResolver.PolicyIDAndSourceForPVC].
func (r *StoragePolicyResolver) PolicyIDForPVC(
	ctx context.Context,
	pvc *corev1.PersistentVolumeClaim) (string, error) {

	policyID, _, err := r.PolicyIDAndSourceForPVC(ctx, pvc)
	return policyID, err
}

// IsEncryptedPolicy reports whether the StoragePolicy for the given profile
// ID is marked as encrypted. It assumes the caller has already verified that
// a StorageClass or VolumeAttributesClass references the profile ID.
func (r *StoragePolicyResolver) IsEncryptedPolicy(
	ctx context.Context,
	profileID string) (bool, error) {

	obj, err := r.StoragePolicy(ctx, profileID)
	if err != nil {
		return false, err
	}
	return obj.Status.Encrypted, nil
}

// IsHostLocalPolicy reports whether the StoragePolicy for the given profile
// ID requires storage attached to a single ESXi host. If the StoragePolicy
// is missing or its host-local status is unknown, callers must propagate
// the error and retry to avoid placing the VM on a host without disk access.
func (r *StoragePolicyResolver) IsHostLocalPolicy(
	ctx context.Context,
	profileID string) (bool, error) {

	if profileID == "" {
		return false, errors.New("storage policy profile ID is empty")
	}

	obj, err := r.StoragePolicy(ctx, profileID)
	if err != nil {
		return false, fmt.Errorf(
			"failed to get StoragePolicy %q for profile ID %s: %w",
			GetStoragePolicyObjectName(profileID), profileID, err)
	}

	if obj.Status.HostLocal == nil {
		return false, fmt.Errorf(
			"StoragePolicy %q for profile ID %s has not been reconciled yet",
			obj.Name, profileID)
	}

	return *obj.Status.HostLocal, nil
}

// IsEncryptedStorageClass reports whether the named StorageClass uses an
// encrypted policy. A missing StorageClass or one without a policy ID is
// treated as unencrypted. Once resolved, the profile ID is returned even
// if the encryption check fails.
func (r *StoragePolicyResolver) IsEncryptedStorageClass(
	ctx context.Context,
	name string) (bool, string, error) {

	profileID, err := r.PolicyIDForStorageClass(ctx, name)
	if err != nil {
		// A StorageClass that does not exist, or that does not specify a
		// storage policy, is simply not encrypted.
		return false, "", ctrlclient.IgnoreNotFound(ignoreMissingParameter(err))
	}

	ok, err := r.IsEncryptedPolicy(ctx, profileID)
	if err != nil {
		return false, profileID, err
	}
	return ok, profileID, nil
}

// IsEncryptedForVM reports whether the VM's effective storage policy is
// encrypted and returns its profile ID, even if the encryption check fails.
//
// When [IsVMUnderVAC] is true, the VolumeAttributesClass supplies the policy.
// Otherwise, an unset or missing StorageClass or one without a policy ID
// is treated as unencrypted.
func (r *StoragePolicyResolver) IsEncryptedForVM(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) (bool, string, error) {

	if !IsVMUnderVAC(ctx, vm) {
		if vm.Spec.StorageClass == "" {
			return false, "", nil
		}
		return r.IsEncryptedStorageClass(ctx, vm.Spec.StorageClass)
	}

	profileID, src, err := r.PolicyIDAndSourceForVM(ctx, vm)
	if err != nil {
		return false, "", fmt.Errorf(
			"failed to get storage policy ID from %s %q: %w",
			src.Kind, src.Name, err)
	}

	ok, err := r.IsEncryptedPolicy(ctx, profileID)
	if err != nil {
		return false, profileID, fmt.Errorf(
			"failed to check if storage policy %s from %s %q is encrypted: %w",
			profileID, src.Kind, src.Name, err)
	}
	return ok, profileID, nil
}

// IsEncryptedForPVC reports whether the PVC's effective storage policy is
// encrypted and returns its profile ID, even if the encryption check fails.
//
// When [IsPVCUnderVAC] is true, a missing VolumeAttributesClass or one
// without a policy ID is an error. Otherwise, an unset or missing StorageClass
// or one without a policy ID is treated as unencrypted.
func (r *StoragePolicyResolver) IsEncryptedForPVC(
	ctx context.Context,
	pvc *corev1.PersistentVolumeClaim) (bool, string, error) {

	profileID, src, err := r.PolicyIDAndSourceForPVC(ctx, pvc)
	if err != nil {
		if !src.IsVolumeAttributesClass() {
			// A StorageClass that does not exist, or that does not specify a
			// storage policy, is simply not encrypted. For a
			// VolumeAttributesClass either one is an error.
			err = ctrlclient.IgnoreNotFound(ignoreMissingParameter(err))
		}
		return false, "", err
	}

	if profileID == "" {
		return false, "", nil
	}

	ok, err := r.IsEncryptedPolicy(ctx, profileID)
	if err != nil {
		return false, profileID, fmt.Errorf(
			"failed to check if storage policy %s from %s %q is encrypted: %w",
			profileID, src.Kind, src.Name, err)
	}
	return ok, profileID, nil
}

// IsHostLocalForPVC returns true if the PVC's effective storage policy
// requires host-local storage. A PVC with no storage policy is not host-local.
func (r *StoragePolicyResolver) IsHostLocalForPVC(
	ctx context.Context,
	pvc *corev1.PersistentVolumeClaim) (bool, error) {

	policyID, err := r.PolicyIDForPVC(ctx, pvc)
	if err != nil {
		return false, err
	}
	if policyID == "" {
		return false, nil
	}
	return r.IsHostLocalPolicy(ctx, policyID)
}

// ignoreMissingParameter returns nil if the error is an ErrMissingParameter,
// and otherwise the error.
func ignoreMissingParameter(err error) error {
	if _, ok := errors.AsType[ErrMissingParameter](err); ok {
		return nil
	}
	return err
}

// objectCache memoizes reads of one kind of object by key. Its zero value
// passes reads through to the client. When caching is enabled, successful
// reads are remembered. A not-found result is remembered only when
// rememberNotFound is set, which is for kinds where a missing object is a valid
// answer rather than an error each caller should observe. Any other error is
// never remembered.
type objectCache[T any] struct {
	entries          map[ctrlclient.ObjectKey]objectCacheEntry[T]
	rememberNotFound bool
}

type objectCacheEntry[T any] struct {
	obj *T
	err error
}

func newObjectCache[T any]() objectCache[T] {
	return objectCache[T]{entries: map[ctrlclient.ObjectKey]objectCacheEntry[T]{}}
}

func (c objectCache[T]) get(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	key ctrlclient.ObjectKey) (*T, error) {

	if e, ok := c.entries[key]; ok {
		return e.obj, e.err
	}

	obj := new(T)
	// Every T cached here is a Kubernetes API type whose pointer is a
	// ctrlclient.Object.
	if err := k8sClient.Get(ctx, key, any(obj).(ctrlclient.Object)); err != nil {
		if c.entries != nil && c.rememberNotFound && apierrors.IsNotFound(err) {
			c.entries[key] = objectCacheEntry[T]{err: err}
		}
		return nil, err
	}

	if c.entries != nil {
		c.entries[key] = objectCacheEntry[T]{obj: obj}
	}
	return obj, nil
}
