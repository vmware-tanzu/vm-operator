// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package spq

import (
	"context"
	"fmt"
	"strings"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	spqv1 "github.com/vmware-tanzu/vm-operator/external/storage-policy-quota/api/v1alpha3"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/internal"
)

const (
	storageResourceQuotaStrPattern = ".storageclass.storage.k8s.io/"

	// StoragePolicyQuotaKind is the name of the StoragePolicyQuota kind.
	StoragePolicyQuotaKind = "StoragePolicyQuota"

	// StoragePolicyUsageKind is the name of the StoragePolicyUsage kind.
	StoragePolicyUsageKind = "StoragePolicyUsage"

	// StoragePolicyQuotaVMExtensionName is the name of the storage policy
	// extension service provided by VM Service for VirtualMachines.
	// *Note*:
	// This is immutable for backward compatibility, so we can't add
	// the vm prefix.
	StoragePolicyQuotaVMExtensionName = "vmware-system-vmop-webhook-service"

	// StoragePolicyQuotaVMSnapshotExtensionName is the name of the storage policy
	// extension service provided by VM Service for VMSnapshots.
	// *Note*:
	// We need to use distinct name for each SPU even though their resourceKind differ.
	// This is due to the limitation of quota webhook.
	// Storage quota framework uses the extension name from the webhook service
	// (and not resource kind) to consolidate all the SPUs for the StoragePolicyQuota
	// for a namespace.  Therefore, each extension must have a different name.
	StoragePolicyQuotaVMSnapshotExtensionName = "snapshot-vmware-system-vmop-webhook-service"

	WebhookConfigAnnotationKey = "cert-manager.io/inject-ca-from"
	SecretCertKey              = "ca.crt"

	// VirtualMachineKind is the name of the VirtualMachine kind.
	VirtualMachineKind = "VirtualMachine"

	// VirtualMachineSnapshotKind is the name of the VirtualMachineSnapshot kind.
	VirtualMachineSnapshotKind = "VirtualMachineSnapshot"

	// StorageClassKind is the name of the StorageClass kind. It identifies a
	// storage policy source that is a StorageClass.
	StorageClassKind = internal.StorageClassKind

	// VolumeAttributesClassKind is the name of the VolumeAttributesClass kind.
	// It identifies a storage policy source that is a VolumeAttributesClass.
	VolumeAttributesClassKind = internal.VolumeAttributesClassKind

	// vacUsageNamePrefix is the prefix of the name of every
	// StoragePolicyUsage resource that is keyed by a VolumeAttributesClass
	// instead of a StorageClass. The prefix matches the naming used by the
	// vSphere CSI driver for the usage of PersistentVolumeClaims.
	vacUsageNamePrefix = "vac-"
)

// StoragePolicyUsageNameForVM returns the name of the StoragePolicyUsage
// resource with a given StorageClass name for VirtualMachine resources.
func StoragePolicyUsageNameForVM(storageClassName string) string {
	return storageClassName + "-vm-usage"
}

// StoragePolicyUsageNameForVMVAC returns the name of the StoragePolicyUsage
// resource with a given VolumeAttributesClass name for VirtualMachine
// resources.
func StoragePolicyUsageNameForVMVAC(vacName string) string {
	return vacUsageNamePrefix + vacName + "-vm-usage"
}

// VMUsageName returns the name of the StoragePolicyUsage that reports the usage
// of the VirtualMachines that use the request's StorageClass or
// VolumeAttributesClass.
func (r SyncRequest) VMUsageName() string {
	if r.Kind == VolumeAttributesClassKind {
		return StoragePolicyUsageNameForVMVAC(r.Name)
	}
	return StoragePolicyUsageNameForVM(r.Name)
}

// IsKeyOf returns true if the StoragePolicyUsage is keyed by the request's
// StorageClass or VolumeAttributesClass, and not only named like the one that
// is, as described by the StoragePolicyUsage type: a StoragePolicyUsage keyed by
// a StorageClass has a storageClassName, and one keyed by a
// VolumeAttributesClass has an empty storageClassName and a
// volumeAttributesClassName.
//
// The name of the former is <storageClass>-vm-usage and the name of the latter
// is vac-<volumeAttributesClass>-vm-usage, so a StorageClass named vac-<name>
// and a VolumeAttributesClass named <name> are named the same. Reporting the
// usage of the VMs to a StoragePolicyUsage that is not keyed by the request
// would report them to the wrong one.
func (r SyncRequest) IsKeyOf(spu *spqv1.StoragePolicyUsage) bool {
	if r.Kind == VolumeAttributesClassKind {
		return spu.Spec.StorageClassName == "" &&
			spu.Spec.VolumeAttributesClassName == r.Name
	}
	return spu.Spec.StorageClassName == r.Name &&
		spu.Spec.VolumeAttributesClassName == ""
}

// StoragePolicyUsageNameForVMSnapshot returns the name of the StoragePolicyUsage
// resource with a given StorageClass name for VirtualMachineSnapshot resources.
func StoragePolicyUsageNameForVMSnapshot(storageClassName string) string {
	return storageClassName + "-vmsnapshot-usage"
}

// GetStorageClassesForPolicy returns the StorageClass resources that reference
// the provided policy ID for a given namespace.
func GetStorageClassesForPolicy(
	ctx context.Context,
	k8sClient client.Client,
	namespace, id string) ([]storagev1.StorageClass, error) {

	var obj storagev1.StorageClassList
	if err := k8sClient.List(ctx, &obj); err != nil {
		return nil, err
	}

	var matches []storagev1.StorageClass
	for i := range obj.Items {
		o := obj.Items[i]
		if id == o.Parameters[internal.StoragePolicyIDParameter] {
			ok, err := IsStoragePolicyInNamespace(
				ctx,
				k8sClient,
				o.Name,
				id,
				namespace)
			if err != nil {
				return nil, err
			}
			if ok {
				matches = append(matches, o)
			}
		}
	}

	return matches, nil
}

// GetStorageClassesForPolicyQuota returns the StorageClass resources that reference
// the provided StoragePolicyQuota. These are StorageClasses that have been associated
// with the namespace.
func GetStorageClassesForPolicyQuota(
	ctx context.Context,
	k8sClient client.Client,
	spq *spqv1.StoragePolicyQuota) ([]storagev1.StorageClass, error) {

	var obj storagev1.StorageClassList
	if err := k8sClient.List(ctx, &obj); err != nil {
		return nil, err
	}

	var matches []storagev1.StorageClass
	for i := range obj.Items {
		o := obj.Items[i]
		if spq.Spec.StoragePolicyId == o.Parameters[internal.StoragePolicyIDParameter] {
			matches = append(matches, o)
		}
	}

	return matches, nil
}

// GetVolumeAttributesClassesForPolicyQuota returns the VolumeAttributesClass
// resources that reference the storage policy of the provided
// StoragePolicyQuota.
func GetVolumeAttributesClassesForPolicyQuota(
	ctx context.Context,
	k8sClient client.Client,
	spq *spqv1.StoragePolicyQuota) ([]storagev1.VolumeAttributesClass, error) {

	var obj storagev1.VolumeAttributesClassList
	if err := k8sClient.List(ctx, &obj); err != nil {
		return nil, err
	}

	var matches []storagev1.VolumeAttributesClass
	for i := range obj.Items {
		o := obj.Items[i]
		if spq.Spec.StoragePolicyId == o.Parameters[internal.StoragePolicyIDParameter] {
			matches = append(matches, o)
		}
	}

	return matches, nil
}

type NotFoundInNamespace struct {
	Namespace    string
	StorageClass string
}

func (e NotFoundInNamespace) String() string {
	return fmt.Sprintf(
		"Storage policy is not associated with the namespace %s",
		e.Namespace)
}

func (e NotFoundInNamespace) Error() string {
	return e.String()
}

// GetStorageClassInNamespace returns the named storage class if it is applied
// to the provided namespace. If the storage class does not exist, a NotFound
// error is returned. If the storage class exists, but is not available in the
// specified namespace, a NotFoundInNamespace error is returned.
func GetStorageClassInNamespace(
	ctx context.Context,
	k8sClient client.Client,
	namespace, name string) (storagev1.StorageClass, error) {

	var sc storagev1.StorageClass
	if err := k8sClient.Get(
		ctx,
		client.ObjectKey{Name: name},
		&sc); err != nil {

		return storagev1.StorageClass{}, err
	}

	policyID := sc.Parameters[internal.StoragePolicyIDParameter]

	ok, err := IsStoragePolicyInNamespace(ctx, k8sClient, sc.Name, policyID, namespace)
	if err != nil {
		return storagev1.StorageClass{}, err
	}

	if !ok {
		return storagev1.StorageClass{}, NotFoundInNamespace{
			Namespace:    namespace,
			StorageClass: name,
		}
	}

	return sc, nil
}

// IsStoragePolicyInNamespace returns true if the provided storage policy is
// available in the provided namespace.
func IsStoragePolicyInNamespace(
	ctx context.Context,
	k8sClient client.Client,
	objName string,
	policyID string,
	namespace string) (bool, error) {

	if pkgcfg.FromContext(ctx).Features.PodVMOnStretchedSupervisor {
		if policyID == "" {
			return false, fmt.Errorf("storage object does not have policy ID")
		}

		var obj spqv1.StoragePolicyQuotaList
		if err := k8sClient.List(
			ctx,
			&obj,
			client.InNamespace(namespace)); err != nil {

			return false, err
		}

		for i := range obj.Items {
			if obj.Items[i].Spec.StoragePolicyId == policyID {
				return true, nil
			}
		}

	} else {
		// For backwards compatibility, validation
		// over ResourceQuota will consider policyID only coming
		// from StorageClasses
		var obj corev1.ResourceQuotaList
		if err := k8sClient.List(
			ctx,
			&obj,
			client.InNamespace(namespace)); err != nil {

			return false, err
		}

		prefix := objName + storageResourceQuotaStrPattern
		for i := range obj.Items {
			for name := range obj.Items[i].Spec.Hard {
				if strings.HasPrefix(name.String(), prefix) {
					return true, nil
				}
			}
		}
	}

	return false, nil
}

// GetWebhookCABundle returns the CA Bundle used for validating webhooks. It attempts to fetch the CA Bundle
// from the ValidatingWebhookConfiguration first before attempting to fetch from the certificate Secret.
func GetWebhookCABundle(ctx context.Context, k8sClient client.Client) ([]byte, error) {
	webhookConfiguration := &admissionv1.ValidatingWebhookConfiguration{}
	if err := k8sClient.Get(ctx, client.ObjectKey{Name: pkgconst.ValidatingWebhookConfigurationName}, webhookConfiguration); err != nil {
		return nil, err
	}

	var caBundle []byte
	for _, webhook := range webhookConfiguration.Webhooks {
		if len(webhook.ClientConfig.CABundle) > 0 {
			caBundle = webhook.ClientConfig.CABundle
			break
		}
	}

	if len(caBundle) == 0 {
		certSecretNamespaceName, ok := webhookConfiguration.Annotations[WebhookConfigAnnotationKey]
		if !ok || certSecretNamespaceName == "" {
			return nil, fmt.Errorf("unable to get annotation for key: %s", WebhookConfigAnnotationKey)
		}

		namespaceAndName := strings.Split(certSecretNamespaceName, "/")
		if len(namespaceAndName) != 2 {
			return nil, fmt.Errorf("unable to get namespace and name for key: %s", WebhookConfigAnnotationKey)
		}

		certSecret := &corev1.Secret{}
		key := client.ObjectKey{Namespace: namespaceAndName[0], Name: namespaceAndName[1]}
		if err := k8sClient.Get(ctx, key, certSecret); err != nil {
			return nil, err
		}

		caBundle, ok = certSecret.Data[SecretCertKey]
		if !ok || len(caBundle) == 0 {
			return nil, fmt.Errorf("unable to get CA bundle from secret; data[%s] not found", SecretCertKey)
		}
	}

	return caBundle, nil
}

// ValidatingWebhookConfigurationToStoragePolicyQuotaMapper enqueues all watched
// quotas when the VM Operator webhook configuration changes. Every quota uses
// the same CA bundle, which is resolved during normal quota reconciliation.
func ValidatingWebhookConfigurationToStoragePolicyQuotaMapper(k8sClient client.Reader) handler.MapFunc {
	return func(ctx context.Context, obj client.Object) []reconcile.Request {
		if obj.GetName() != pkgconst.ValidatingWebhookConfigurationName {
			return nil
		}

		var quotas spqv1.StoragePolicyQuotaList
		// Only read names and namespaces; avoid copying quota specs and status.
		if err := k8sClient.List(ctx, &quotas, client.UnsafeDisableDeepCopy); err != nil {
			pkglog.FromContextOrDefault(ctx).Error(err,
				"Failed to list storage policy quotas for webhook CA reconciliation")
			return nil
		}

		requests := make([]reconcile.Request, len(quotas.Items))
		for i := range quotas.Items {
			requests[i] = reconcile.Request{
				NamespacedName: client.ObjectKeyFromObject(&quotas.Items[i]),
			}
		}
		return requests
	}
}

// VolumeAttributesClassToStoragePolicyQuotaMapper enqueues every
// StoragePolicyQuota, in any namespace, that uses the storage policy of the
// provided VolumeAttributesClass. The quota reconciler then creates the usage
// resources that are keyed by the VolumeAttributesClass.
func VolumeAttributesClassToStoragePolicyQuotaMapper(k8sClient client.Reader) handler.MapFunc {
	return func(ctx context.Context, obj client.Object) []reconcile.Request {
		vac, ok := obj.(*storagev1.VolumeAttributesClass)
		if !ok {
			return nil
		}

		policyID := vac.Parameters[internal.StoragePolicyIDParameter]
		if policyID == "" {
			return nil
		}

		var quotas spqv1.StoragePolicyQuotaList
		// Only read the spec's policy ID, namespaces and names; avoid copying
		// quota specs and status.
		if err := k8sClient.List(ctx, &quotas, client.UnsafeDisableDeepCopy); err != nil {
			pkglog.FromContextOrDefault(ctx).Error(err,
				"Failed to list storage policy quotas for volume attributes class",
				"volumeAttributesClass", vac.Name)
			return nil
		}

		var requests []reconcile.Request
		for i := range quotas.Items {
			if quotas.Items[i].Spec.StoragePolicyId == policyID {
				requests = append(requests, reconcile.Request{
					NamespacedName: client.ObjectKeyFromObject(&quotas.Items[i]),
				})
			}
		}
		return requests
	}
}
