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
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	pkgvmclass "github.com/vmware-tanzu/vm-operator/pkg/vmclass"
)

// addInventoryToManager adds the controller that writes the status of the
// inventories. The indexes must exist.
func addInventoryToManager(ctx *pkgctx.ControllerManagerContext, mgr manager.Manager) error {
	var (
		controlledType     = &vmopv1.VirtualMachineClassInventory{}
		controlledTypeName = reflect.TypeOf(controlledType).Elem().Name()

		controllerNameShort = fmt.Sprintf("%s-controller", strings.ToLower(controlledTypeName))
	)

	r := NewInventoryReconciler(
		ctx,
		mgr.GetClient(),
		ctrl.Log.WithName("controllers").WithName(controlledTypeName))

	builder := ctrl.NewControllerManagedBy(mgr).
		For(controlledType).
		WithOptions(controller.Options{
			MaxConcurrentReconciles: ctx.GetMaxConcurrentReconciles(controllerNameShort, 1),
			LogConstructor:          pkglog.ControllerLogConstructor(controllerNameShort, controlledType, mgr.GetScheme()),
		})
	return watchForInventories(mgr.GetClient(), builder).Complete(r)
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

// InventoryReconciler writes the status and the labels of each
// VirtualMachineClassInventory from its spec, and nothing else writes them. The
// class reconciler creates the inventories and writes their spec.
type InventoryReconciler struct {
	client.Client
	Context context.Context
	Logger  logr.Logger
}

func (r *InventoryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	ctx = pkgcfg.JoinContext(ctx, r.Context)

	if !pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		return ctrl.Result{}, nil
	}

	inv := &vmopv1.VirtualMachineClassInventory{}
	if err := r.Get(ctx, req.NamespacedName, inv); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !inv.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	classes, err := r.classes(ctx, inv)
	if err != nil {
		return ctrl.Result{}, err
	}
	results, err := r.results(ctx, inv, classes)
	if err != nil {
		return ctrl.Result{}, err
	}
	if err := pkgvmclass.PatchInventoryLabels(ctx, r.Client, inv, classes); err != nil {
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, pkgvmclass.PatchInventoryStatus(ctx, r.Client, inv, func() {
		if len(results) == 0 {
			// The inventory must not show classes that are gone. The next class
			// uses it again.
			inv.Status = vmopv1.VirtualMachineClassInventoryStatus{}
			return
		}
		pkgvmclass.SetInventoryStatus(inv, results)
	})
}

// classes returns the classes that the inventory covers. A class that is gone, is
// being deleted or does not have the zone of the inventory is left out.
func (r *InventoryReconciler) classes(
	ctx context.Context,
	inv *vmopv1.VirtualMachineClassInventory) ([]vmopv1.VirtualMachineClass, error) {

	var found []vmopv1.VirtualMachineClass
	if len(inv.Spec.ClassNames) == 0 {
		var list vmopv1.VirtualMachineClassList
		if err := r.List(ctx, &list, client.InNamespace(inv.Namespace)); err != nil {
			return nil, fmt.Errorf("failed to list classes in %s: %w", inv.Namespace, err)
		}
		found = list.Items
	}
	for _, name := range inv.Spec.ClassNames {
		var class vmopv1.VirtualMachineClass
		key := client.ObjectKey{Namespace: inv.Namespace, Name: name}
		if err := r.Get(ctx, key, &class); err != nil {
			if apierrors.IsNotFound(err) {
				continue
			}
			return nil, fmt.Errorf("failed to get VirtualMachineClass %s: %w", key, err)
		}
		found = append(found, class)
	}

	classes := make([]vmopv1.VirtualMachineClass, 0, len(found))
	for i := range found {
		if found[i].DeletionTimestamp.IsZero() && pkgvmclass.HasZone(&found[i], inv.Spec.Zone) {
			classes = append(classes, found[i])
		}
	}
	return classes, nil
}

// results returns the result of each class in the zone of the inventory, from
// the source that the inventory names.
func (r *InventoryReconciler) results(
	ctx context.Context,
	inv *vmopv1.VirtualMachineClassInventory,
	classes []vmopv1.VirtualMachineClass) ([]pkgvmclass.Result, error) {

	results := make([]pkgvmclass.Result, len(classes))
	for i := range classes {
		var (
			class = &classes[i]
			err   error
		)
		results[i].Name = class.Name
		switch inv.Spec.Source {
		case vmopv1.VirtualMachineClassInventorySourceHardware:
			results[i].Status, err = r.compute(ctx, class, inv.Spec.Zone)
		case vmopv1.VirtualMachineClassInventorySourceInventory:
			results[i].Status, results[i].NotAvailable, err = r.stored(ctx, class, inv.Spec.Zone)
		default:
			err = fmt.Errorf("unknown source %q", inv.Spec.Source)
		}
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

// stored returns what was already computed for the class in the zone, or nil when
// there is no result yet. notAvailable is true when there is no result to wait
// for, because the system class does not exist or does not have the zone.
func (r *InventoryReconciler) stored(
	ctx context.Context,
	class *vmopv1.VirtualMachineClass,
	zone string) (_ *vmopv1.VirtualMachineClassInventoryStatus, notAvailable bool, _ error) {

	systemClass, err := getSystemClass(ctx, r.Client, class)
	if err != nil {
		return nil, false, err
	}
	if systemClass == nil || !pkgvmclass.HasZone(systemClass, zone) {
		return nil, true, nil
	}
	status, err := storedResult(ctx, r.Client, systemClass, zone)
	return status, false, err
}

// compute returns what a VM of the class can get from the hardware of the zone.
func (r *InventoryReconciler) compute(
	ctx context.Context,
	class *vmopv1.VirtualMachineClass,
	zoneName string) (*vmopv1.VirtualMachineClassInventoryStatus, error) {

	zone, err := r.zone(ctx, class, zoneName)
	if err != nil {
		return nil, err
	}
	return pkgvmclass.Compute(class, zone), nil
}

// zone returns the ConfigTargets of the clusters of the zone, and the options of
// the hardware versions that limit the class there. The zone is not ready when it
// is gone, it has no cluster, or one of its clusters is gone. Otherwise it has no
// data when a cluster has no usable ConfigTarget, for example because no namespace
// uses the zone.
func (r *InventoryReconciler) zone(
	ctx context.Context,
	class *vmopv1.VirtualMachineClass,
	name string) (pkgvmclass.Zone, error) {

	var (
		az     topologyv1.AvailabilityZone
		logger = pkglog.FromContextOrDefault(ctx).WithValues("zone", name)
	)
	if err := r.Get(ctx, client.ObjectKey{Name: name}, &az); client.IgnoreNotFound(err) != nil {
		return pkgvmclass.Zone{}, fmt.Errorf("failed to get AvailabilityZone %s: %w", name, err)
	}
	moIDs := clusterMoIDs(&az)
	if len(moIDs) == 0 {
		logger.V(4).Info("Zone has no cluster")
		return pkgvmclass.Zone{NotReady: "the zone has no resources"}, nil
	}

	var (
		zone          pkgvmclass.Zone
		gone, missing []string
	)
	for _, moID := range moIDs {
		var ct vimv1.ConfigTarget
		if err := r.Get(ctx, client.ObjectKey{Name: moID}, &ct); err != nil {
			if !apierrors.IsNotFound(err) {
				return pkgvmclass.Zone{}, fmt.Errorf("failed to get ConfigTarget %s: %w", moID, err)
			}
			missing = append(missing, moID)
			continue
		}
		switch {
		case pkgvmclass.UsableConfigTarget(&ct):
			zone.ConfigTargets = append(zone.ConfigTargets, ct)
		case pkgvmclass.ClusterGone(&ct):
			gone = append(gone, moID)
		default:
			missing = append(missing, moID)
		}
	}
	switch {
	case len(gone) > 0:
		logger.V(4).Info("Zone has clusters that do not exist", "clusters", gone)
		return pkgvmclass.Zone{NotReady: "some of the zone's resources do not exist anymore"}, nil
	case len(missing) > 0:
		logger.V(4).Info("Zone has clusters with no ready ConfigTarget", "clusters", missing)
		return pkgvmclass.Zone{NoData: true}, nil
	}

	var err error
	zone.ConfigOptions, err = r.configOptions(ctx, &class.Spec, zone.ConfigTargets)
	return zone, err
}

// clusterMoIDs returns the managed object IDs of the clusters of the zone.
func clusterMoIDs(az *topologyv1.AvailabilityZone) []string {
	if len(az.Spec.ClusterComputeResourceMoIDs) == 0 && az.Spec.ClusterComputeResourceMoId != "" {
		return []string{az.Spec.ClusterComputeResourceMoId}
	}
	return az.Spec.ClusterComputeResourceMoIDs
}

// configOptions returns the status of the VirtualMachineConfigOptions object
// of each hardware version that limits the class in a zone with the given
// ConfigTargets, by version. A version that is unknown or has no object is
// left out, and sets no limit.
func (r *InventoryReconciler) configOptions(
	ctx context.Context,
	spec *vmopv1.VirtualMachineClassSpec,
	cts []vimv1.ConfigTarget) (map[int32]*vimv1.VirtualMachineConfigOptionsStatus, error) {

	lo, def, hi := pkgvmclass.HardwareVersions(spec, cts)
	out := map[int32]*vimv1.VirtualMachineConfigOptionsStatus{}
	for _, v := range []int32{lo, def, hi} {
		if v <= 0 || out[v] != nil {
			continue
		}
		var obj vimv1.VirtualMachineConfigOptions
		name := pkgvmclass.ConfigOptionsName(v)
		if err := r.Get(ctx, client.ObjectKey{Name: name}, &obj); err != nil {
			if apierrors.IsNotFound(err) {
				continue
			}
			return nil, fmt.Errorf("failed to get VirtualMachineConfigOptions %s: %w", name, err)
		}
		out[v] = &obj.Status
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}
