// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass

import (
	"context"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/util/classzone"
)

// ZoneDataPredicate passes the events of the objects that hold zone data, which
// are the ConfigTarget, VirtualMachineConfigOptions and
// VirtualMachineGuestOptions, when the data can have changed: an object that
// appears, or whose generation or status changed. A deleted object cannot make
// a class resolve, and neither can an update that changes neither.
func ZoneDataPredicate() predicate.Predicate {
	return predicate.Funcs{
		CreateFunc: func(event.CreateEvent) bool { return true },
		UpdateFunc: func(e event.UpdateEvent) bool {
			if e.ObjectOld == nil || e.ObjectNew == nil {
				return false
			}
			return e.ObjectOld.GetGeneration() != e.ObjectNew.GetGeneration() ||
				!apiequality.Semantic.DeepEqual(zoneStatus(e.ObjectOld), zoneStatus(e.ObjectNew))
		},
		DeleteFunc:  func(event.DeleteEvent) bool { return false },
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
}

// zoneStatus returns the status of an object that holds zone data.
func zoneStatus(obj client.Object) any {
	switch o := obj.(type) {
	case *vimv1.ConfigTarget:
		return o.Status
	case *vimv1.VirtualMachineConfigOptions:
		return o.Status
	case *vimv1.VirtualMachineGuestOptions:
		return o.Status
	}
	return nil
}

// ZoneDataMapper maps an event of an object that holds zone data to every
// class. A class that lacks the zone backfill stamp is nudged by Reconcile, and
// the others are left alone there, so mapping all of them keeps the mapper
// simple.
func ZoneDataMapper(
	c client.Client) func(context.Context, client.Object) []reconcile.Request {

	return func(ctx context.Context, _ client.Object) []reconcile.Request {
		var list vmopv1.VirtualMachineClassList
		if err := c.List(ctx, &list); err != nil {
			pkglog.FromContextOrDefault(ctx).Error(
				err, "Failed to list the classes for a zone data event")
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

// nudgeZoneBackfill writes a class that lacks the current zone backfill stamp
// again, if the zone data its defaults depend on is available. It reports
// whether the write changed the class, and whether the data is not available
// yet and the caller has to look again later.
//
// The class mutation webhook fills in the defaults that depend on zone data,
// such as the minimum host CPU frequency, but it can only do that when the class
// is written, and the data may not be available then. It leaves the stamp off
// in that case. Once the data is available this sends a patch that changes
// nothing, which the API server still admits as an UPDATE, so the webhook runs
// again and stamps the class if it can now resolve everything. If it can, the
// API server stores the result, otherwise the patch changes nothing and writes
// nothing.
//
// What zone data is, see classzone.DataAvailable, depends on the classless VM
// capability. With it, the zone data objects are watched, and an event
// evaluates the class again, so there is nothing to wait for. Without it there
// is nothing to watch, since the frequency is cached on the VM provider, so the
// caller is told to requeue until it is known.
//
// The patch carries the resource version it was built from, so it fails with a
// conflict instead of overwriting a concurrent write. The write that conflicted
// enqueues the class again, so a conflict is not an error, and it counts as a
// change since the class is stale.
func (r *Reconciler) nudgeZoneBackfill(
	ctx context.Context,
	class *vmopv1.VirtualMachineClass) (changed bool, wait bool, err error) {

	if classzone.IsBackfilled(class.Annotations) {
		return false, false, nil
	}

	available, err := classzone.DataAvailable(ctx, r.Client, r.minCPUFrequencyMHz)
	if err != nil {
		return false, false, err
	}
	if !available {
		return false, !pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM, nil
	}

	written := class.DeepCopy()
	if err := r.Client.Patch(
		ctx,
		written,
		client.MergeFromWithOptions(class, client.MergeFromWithOptimisticLock{})); err != nil {

		if apierrors.IsConflict(err) {
			return true, false, nil
		}
		return false, false, err
	}

	return !apiequality.Semantic.DeepEqual(class.Spec, written.Spec) ||
		!apiequality.Semantic.DeepEqual(class.Annotations, written.Annotations), false, nil
}
