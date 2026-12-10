// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package spq

import (
	"context"

	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/util/workqueue"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/cource"
)

type contextKeyType uint8

const contextKeyValue contextKeyType = 0

// SyncRequest identifies the storage policy source whose usage must be synced
// in a namespace. It is the reconcile request of the controller that reports
// the usage of VMs.
type SyncRequest struct {
	// Namespace is the namespace in which the usage is synced.
	Namespace string

	// Kind is the kind of the storage policy source, either StorageClassKind or
	// VolumeAttributesClassKind.
	Kind string

	// Name is the name of the StorageClass or VolumeAttributesClass. Both are
	// cluster-scoped, so the namespace is only the scope of the usage.
	Name string
}

// FromContext returns the channel on which an event for a namespaced
// StorageClass or VolumeAttributesClass resource may be sent to signal the sync
// of the usage for VMs in that namespace using that StorageClass or
// VolumeAttributesClass. Use NewSyncEvent to create the event.
func FromContext(ctx context.Context) chan event.GenericEvent {
	return cource.FromContext(ctx, contextKeyValue)
}

// NewSyncEvent returns the event that signals the sync of the usage in the
// provided namespace of the resources that use the named storage policy
// source. The kind is either StorageClassKind or VolumeAttributesClassKind and
// is carried as the kind of the event's object, which is the object's TypeMeta
// and is read with GetObjectKind.
func NewSyncEvent(namespace, kind, name string) event.GenericEvent {
	obj := &unstructured.Unstructured{}
	obj.SetGroupVersionKind(storagev1.SchemeGroupVersion.WithKind(kind))
	obj.SetNamespace(namespace)
	obj.SetName(name)
	return event.GenericEvent{Object: obj}
}

// SyncEventToRequests maps an event created by NewSyncEvent to the request
// that syncs the usage. An event without a kind is treated as an event for a
// StorageClass.
func SyncEventToRequests(_ context.Context, obj client.Object) []SyncRequest {
	if obj == nil {
		return nil
	}

	kind := obj.GetObjectKind().GroupVersionKind().Kind
	if kind == "" {
		kind = StorageClassKind
	}

	return []SyncRequest{{
		Namespace: obj.GetNamespace(),
		Kind:      kind,
		Name:      obj.GetName(),
	}}
}

// VirtualMachineVACChangedHandler returns the event handler that enqueues the
// requests needed to move the usage of a VirtualMachine when it moves between
// VolumeAttributesClasses. Only updates that change the VM's
// spec.volumeAttributesClassName result in requests, and each one enqueues:
//
//   - the old VolumeAttributesClass, so the VM drops out of its usage,
//   - the new VolumeAttributesClass, so the VM is added to its usage, and
//   - the VM's StorageClass, since a VM that has a VolumeAttributesClass is
//     reported there instead of with its StorageClass.
//
// This relies on the update event carrying both the old and the new object,
// since the old VolumeAttributesClass is no longer known to the VM once its
// spec has been updated.
func VirtualMachineVACChangedHandler() handler.TypedEventHandler[*vmopv1.VirtualMachine, SyncRequest] {
	return handler.TypedFuncs[*vmopv1.VirtualMachine, SyncRequest]{
		UpdateFunc: func(
			_ context.Context,
			e event.TypedUpdateEvent[*vmopv1.VirtualMachine],
			q workqueue.TypedRateLimitingInterface[SyncRequest]) {

			if e.ObjectOld == nil || e.ObjectNew == nil {
				return
			}

			var (
				oldVAC = e.ObjectOld.Spec.VolumeAttributesClassName
				newVAC = e.ObjectNew.Spec.VolumeAttributesClassName
			)
			if oldVAC == newVAC {
				return
			}

			namespace := e.ObjectNew.Namespace

			if sc := e.ObjectNew.Spec.StorageClass; sc != "" {
				q.Add(SyncRequest{
					Namespace: namespace,
					Kind:      StorageClassKind,
					Name:      sc,
				})
			}
			for _, vac := range []string{oldVAC, newVAC} {
				if vac != "" {
					q.Add(SyncRequest{
						Namespace: namespace,
						Kind:      VolumeAttributesClassKind,
						Name:      vac,
					})
				}
			}
		},
	}
}
