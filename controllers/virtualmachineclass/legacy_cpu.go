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
	"github.com/vmware-tanzu/vm-operator/pkg/util/classcpu"
)

const (
	// PendingLegacyCPUIndexKey is the field index of the classes that have CPU
	// waiting for the minimum host CPU frequency.
	PendingLegacyCPUIndexKey = "status.pendingLegacyCPU"

	pendingLegacyCPUIndexValue = "true"

	// PendingLegacyCPURetryAfter is how long to wait before healing a class
	// again that stayed waiting for the minimum host CPU frequency although
	// this pod knew it.
	//
	// That happens when the class mutation webhook that served the heal runs in
	// another pod, which has not seen the frequency yet. The pods catch up
	// within seconds, so the retry is short, and it is bounded by
	// MaxLegacyCPUHealRetries so that a class that never resolves cannot make
	// this loop.
	PendingLegacyCPURetryAfter = 10 * time.Second

	// MaxLegacyCPUHealRetries is how many times in a row a class is healed
	// again after it stayed waiting while the frequency was known. After that
	// the class is left until the next event reconciles it.
	MaxLegacyCPUHealRetries = 5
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

// PendingClassesMapper returns a mapper from what announces a minimum host CPU
// frequency, a ConfigTarget or the infra node controller's signal, to the
// classes that are waiting for it. The list is filtered by the
// PendingLegacyCPUIndexKey field index, so a frequency that arrives while
// nothing waits costs one cached index lookup.
func PendingClassesMapper(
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
// has it afterwards, which is the same class if nothing is waiting, and how
// long to wait before healing it again, which is zero unless the class stayed
// waiting.
//
// A conversion records the cores of an older API version in an annotation and
// the class mutation webhook turns them into a frequency, but the webhook can
// only do that on a write and the frequency may not be known when the class is
// written. This sends a patch that changes nothing, which the API server still
// admits as an UPDATE, so the webhook runs again and reads the frequency, if it
// is known by now. If the webhook resolves the class, the API server stores
// the result, otherwise the patch changes nothing and writes nothing.
//
// It only does that if this pod can read the frequency itself, using the same
// lookup as the webhook. If it cannot, nothing could be resolved, so it does
// nothing and does not ask to be called again: the class controller reconciles
// the waiting classes when the frequency arrives, see PendingClassesMapper.
//
// The patch carries the resource version it was built from, so that it fails
// with a conflict instead of overwriting a concurrent write, and the class is
// reconciled again.
//
// If the frequency is known here but the class stays waiting, the webhook that
// served the patch runs in a pod that has not seen it yet. The class is healed
// again after a short delay, at most MaxLegacyCPUHealRetries times in a row.
func (r *Reconciler) healLegacyCPU(
	ctx context.Context,
	class *vmopv1.VirtualMachineClass) (*vmopv1.VirtualMachineClass, time.Duration, error) {

	key := client.ObjectKeyFromObject(class)

	if !vmopv1.ClassLegacyCPUPending(&class.Spec, class.Annotations) {
		r.healRetries.Delete(key)
		return class, 0, nil
	}

	if classcpu.MinHostMHz(ctx, r.Client, r.minCPUFrequencyMHz) <= 0 {
		r.healRetries.Delete(key)
		return class, 0, nil
	}

	healed := class.DeepCopy()
	if err := r.Client.Patch(
		ctx,
		healed,
		client.MergeFromWithOptions(class, client.MergeFromWithOptimisticLock{})); err != nil {

		return nil, 0, err
	}

	if !vmopv1.ClassLegacyCPUPending(&healed.Spec, healed.Annotations) {
		r.healRetries.Delete(key)
		return healed, 0, nil
	}

	retries := 1
	if v, ok := r.healRetries.Load(key); ok {
		retries = v.(int) + 1 //nolint:forcetypeassert // Only ints are stored.
	}
	if retries > MaxLegacyCPUHealRetries {
		r.healRetries.Delete(key)
		pkglog.FromContextOrDefault(ctx).Info(
			"VirtualMachineClass is still waiting for the minimum host CPU frequency",
			"class", key.String(), "retries", MaxLegacyCPUHealRetries)
		return healed, 0, nil
	}
	r.healRetries.Store(key, retries)

	return healed, PendingLegacyCPURetryAfter, nil
}
