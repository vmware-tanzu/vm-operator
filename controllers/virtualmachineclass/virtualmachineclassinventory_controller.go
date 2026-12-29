// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/go-logr/logr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	pkgvmclass "github.com/vmware-tanzu/vm-operator/pkg/vmclass"
)

// addInventoryToManager adds the controller of the inventories that merge the
// classes of a namespace. The index on classIDField must exist.
func addInventoryToManager(ctx *pkgctx.ControllerManagerContext, mgr manager.Manager) error {
	var (
		controlledType     = &vmopv1.VirtualMachineClassInventory{}
		controlledTypeName = reflect.TypeOf(controlledType).Elem().Name()

		controllerNameShort = fmt.Sprintf("%s-controller", strings.ToLower(controlledTypeName))
	)

	systemNamespace := pkgcfg.FromContext(ctx).PodNamespace
	toInventory := handler.EnqueueRequestsFromMapFunc(toNamespaceInventory(systemNamespace))

	r := NewInventoryReconciler(
		ctx,
		mgr.GetClient(),
		ctrl.Log.WithName("controllers").WithName(controlledTypeName))

	return ctrl.NewControllerManagedBy(mgr).
		For(controlledType).
		WithOptions(controller.Options{
			MaxConcurrentReconciles: ctx.GetMaxConcurrentReconciles(controllerNameShort, 1),
			LogConstructor:          pkglog.ControllerLogConstructor(controllerNameShort, controlledType, mgr.GetScheme()),
		}).
		Watches(&vmopv1.VirtualMachineClass{}, toInventory).
		Watches(&topologyv1.Zone{}, toInventory).
		Watches(
			&vmopv1.VirtualMachineClassInventory{},
			handler.EnqueueRequestsFromMapFunc(systemInventoryToNamespaceInventories(mgr.GetClient(), systemNamespace))).
		Complete(r)
}

// toNamespaceInventory maps an object to the inventory of its namespace.
func toNamespaceInventory(systemNamespace string) handler.MapFunc {
	return func(_ context.Context, o client.Object) []reconcile.Request {
		ns := o.GetNamespace()
		if ns == systemNamespace {
			return nil
		}
		return []reconcile.Request{{NamespacedName: client.ObjectKey{Namespace: ns, Name: ns}}}
	}
}

// systemInventoryToNamespaceInventories maps the system inventory of a class to
// the inventory of each namespace that has the class.
func systemInventoryToNamespaceInventories(c client.Client, systemNamespace string) handler.MapFunc {
	toClasses := systemInventoryToClasses(c, systemNamespace)
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		requests := toClasses(ctx, o)
		for i := range requests {
			requests[i].Name = requests[i].Namespace
		}
		return requests
	}
}

// NewInventoryReconciler returns an InventoryReconciler.
func NewInventoryReconciler(
	ctx context.Context,
	client client.Client,
	logger logr.Logger) *InventoryReconciler {

	return &InventoryReconciler{
		Context: ctx,
		Client:  client,
		Logger:  logger,
	}
}

// InventoryReconciler reconciles the VirtualMachineClassInventory of each
// namespace other than the system namespace. A request names the namespace, and
// one worker at a time handles it, so nothing else writes the owner references
// and status of the inventory. The class reconciler writes the inventories
// in the system namespace.
type InventoryReconciler struct {
	client.Client
	Context context.Context
	Logger  logr.Logger
}

func (r *InventoryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	ctx = pkgcfg.JoinContext(ctx, r.Context)

	if !pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM ||
		isSystemNamespace(ctx, req.Namespace) ||
		req.Name != req.Namespace {

		return ctrl.Result{}, nil
	}

	var list vmopv1.VirtualMachineClassList
	if err := r.List(ctx, &list, client.InNamespace(req.Namespace)); err != nil {
		return ctrl.Result{}, fmt.Errorf("failed to list classes in %s: %w", req.Namespace, err)
	}
	classes := make([]vmopv1.VirtualMachineClass, 0, len(list.Items))
	for i := range list.Items {
		if list.Items[i].DeletionTimestamp.IsZero() {
			classes = append(classes, list.Items[i])
		}
	}
	if len(classes) == 0 {
		// The inventory, if there is one, is garbage collected with its last
		// owner. It stays when the classes are deleted without their
		// dependents, and must not show classes that are gone.
		return ctrl.Result{}, pkgvmclass.ClearInventory(ctx, r.Client, req.NamespacedName)
	}

	zoneNames, err := namespaceZones(ctx, r.Client, req.Namespace)
	if err != nil {
		return ctrl.Result{}, err
	}

	zones := make(map[string][]vmopv1.VirtualMachineClassZoneStatus, len(classes))
	for i := range classes {
		name := classes[i].Name
		if zones[name], err = systemZones(ctx, r.Client, pkgvmclass.ClassID(&classes[i])); err != nil {
			return ctrl.Result{}, err
		}
	}

	if _, err := pkgvmclass.ApplyNamespaceInventory(
		ctx, r.Client, req.Namespace, classes, zones, zoneNames); err != nil {

		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}
