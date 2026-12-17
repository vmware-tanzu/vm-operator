// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass

import (
	"context"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
)

const (
	// PendingLegacyCPUIndexKey is the field index of the classes that have CPU
	// waiting for the minimum host CPU frequency.
	PendingLegacyCPUIndexKey = "status.pendingLegacyCPU"

	pendingLegacyCPUIndexValue = "true"

	// PendingLegacyCPURequeueAfter is how long to wait before trying again to
	// resolve the CPU of a class that is still waiting for the minimum host CPU
	// frequency.
	//
	// With the classless VM capability disabled the frequency comes from the VM
	// provider's cache, which has nothing to watch. With it enabled, a
	// ConfigTarget watch heals a class as soon as a frequency is published, and
	// the requeue only covers a webhook in another pod that has not seen it
	// yet. Only a class that is still waiting is requeued.
	PendingLegacyCPURequeueAfter = 30 * time.Second
)

// PendingLegacyCPUIndexFunc returns the field index value of a class: it
// has one if the class has CPU that is waiting for the minimum host CPU
// frequency.
func PendingLegacyCPUIndexFunc(obj client.Object) []string {
	class, ok := obj.(*vmopv1.VirtualMachineClass)
	if !ok || !vmopv1.ClassLegacyCPUPending(&class.Spec, class.Annotations) {
		return nil
	}
	return []string{pendingLegacyCPUIndexValue}
}

// ConfigTargetPredicate only passes the ConfigTarget events that publish a
// minimum host CPU frequency where there was none, since a class waits only
// while no ConfigTarget has one. A frequency that changes or is cleared later
// does not let a waiting class resolve.
func ConfigTargetPredicate() predicate.Predicate {
	return predicate.Funcs{
		CreateFunc: func(e event.CreateEvent) bool {
			target, ok := e.Object.(*vimv1.ConfigTarget)
			return ok && target.Status.MinHostCPUMHz > 0
		},
		UpdateFunc: func(e event.UpdateEvent) bool {
			oldTarget, ok1 := e.ObjectOld.(*vimv1.ConfigTarget)
			newTarget, ok2 := e.ObjectNew.(*vimv1.ConfigTarget)
			return ok1 && ok2 &&
				oldTarget.Status.MinHostCPUMHz <= 0 &&
				newTarget.Status.MinHostCPUMHz > 0
		},
		DeleteFunc:  func(event.DeleteEvent) bool { return false },
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
}

// ConfigTargetToPendingClassesMapper returns a mapper from a ConfigTarget to
// the classes that are waiting for a minimum host CPU frequency. The list is
// filtered by the PendingLegacyCPUIndexKey field index.
func ConfigTargetToPendingClassesMapper(
	c client.Client) func(context.Context, client.Object) []reconcile.Request {

	return func(ctx context.Context, _ client.Object) []reconcile.Request {
		var list vmopv1.VirtualMachineClassList
		if err := c.List(ctx, &list, client.MatchingFields{
			PendingLegacyCPUIndexKey: pendingLegacyCPUIndexValue,
		}); err != nil {
			pkglog.FromContextOrDefault(ctx).Error(
				err, "Failed to list the classes that are waiting for the minimum host CPU frequency")
			return nil
		}

		requests := make([]reconcile.Request, len(list.Items))
		for i := range list.Items {
			requests[i] = reconcile.Request{
				NamespacedName: client.ObjectKeyFromObject(&list.Items[i]),
			}
		}
		return requests
	}
}

// healLegacyCPU gives a class that has CPU waiting for the minimum host CPU
// frequency the chance to resolve it. It returns the class as the API server
// has it afterwards, or the same class if nothing is waiting.
//
// A conversion records the cores of an older API version in an annotation and
// the class mutation webhook turns them into a frequency, but the webhook can
// only do that on a write and the frequency may not be known when the class is
// written. This sends a patch that changes nothing, which the API server still
// admits as an UPDATE, so the webhook runs again, and reads the frequency if it
// is known by now. If the webhook resolves the class, the API server stores
// the result, otherwise the patch changes nothing and writes nothing.
//
// The patch carries the resource version it was built from, so that it fails
// with a conflict instead of overwriting a concurrent write, and the class is
// reconciled again.
func (r *Reconciler) healLegacyCPU(
	ctx context.Context,
	class *vmopv1.VirtualMachineClass) (*vmopv1.VirtualMachineClass, error) {

	if !vmopv1.ClassLegacyCPUPending(&class.Spec, class.Annotations) {
		return class, nil
	}

	healed := class.DeepCopy()
	if err := r.Client.Patch(
		ctx,
		healed,
		client.MergeFromWithOptions(class, client.MergeFromWithOptimisticLock{})); err != nil {

		return nil, err
	}

	return healed, nil
}
