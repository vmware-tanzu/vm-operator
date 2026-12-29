// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/cespare/xxhash/v2"
	"github.com/go-logr/logr"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	ctrlbuilder "sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	ctrlutil "sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/patch"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/pkg/record"
	pkgvmclass "github.com/vmware-tanzu/vm-operator/pkg/vmclass"
)

// AddToManager adds this package's controller to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr manager.Manager) error {
	var (
		controlledType     = &vmopv1.VirtualMachineClass{}
		controlledTypeName = reflect.TypeOf(controlledType).Elem().Name()

		controllerNameShort = fmt.Sprintf("%s-controller", strings.ToLower(controlledTypeName))
	)

	r := NewReconcilerWithMinCPUFrequency(
		ctx,
		mgr.GetClient(),
		ctrl.Log.WithName("controllers").WithName(controlledTypeName),
		record.New(mgr.GetEventRecorder(controllerNameShort)),
		cpuMinFrequencyFn(ctx),
	)

	builder := ctrl.NewControllerManagedBy(mgr).
		For(controlledType).
		WithOptions(controller.Options{
			MaxConcurrentReconciles: ctx.GetMaxConcurrentReconciles(controllerNameShort, 1),
			LogConstructor:          pkglog.ControllerLogConstructor(controllerNameShort, controlledType, mgr.GetScheme()),
		})

	// A class whose defaults need zone data that was not available when it
	// was written is written again once the data is, see nudgeZoneBackfill.
	// The zone data objects exist only with the classless VM capability.
	if pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		zoneData := handler.EnqueueRequestsFromMapFunc(ZoneDataMapper(mgr.GetClient()))
		for _, obj := range []client.Object{
			&vimv1.ConfigTarget{},
			&vimv1.VirtualMachineConfigOptions{},
			&vimv1.VirtualMachineGuestOptions{},
		} {
			builder = builder.Watches(
				obj,
				zoneData,
				ctrlbuilder.WithPredicates(ZoneDataPredicate()))
		}
	}

	// The class status is computed from the ConfigTarget of each cluster of each
	// zone, which are only created when this feature is on.
	if pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		if err := mgr.GetFieldIndexer().IndexField(
			ctx,
			&vmopv1.VirtualMachineClass{},
			classIDField,
			func(o client.Object) []string {
				return []string{pkgvmclass.ClassID(o.(*vmopv1.VirtualMachineClass))}
			}); err != nil {
			return fmt.Errorf("failed to index VirtualMachineClass by %s: %w", classIDField, err)
		}

		systemNamespace := pkgcfg.FromContext(ctx).PodNamespace
		systemClasses := handler.EnqueueRequestsFromMapFunc(toSystemClasses(mgr.GetClient(), systemNamespace))
		builder = builder.
			Owns(&vmopv1.VirtualMachineClassInventory{}).
			Watches(&topologyv1.AvailabilityZone{}, systemClasses).
			Watches(&vimv1.ConfigTarget{}, systemClasses).
			Watches(&vimv1.VirtualMachineConfigOptions{}, systemClasses).
			Watches(
				&topologyv1.Zone{},
				handler.EnqueueRequestsFromMapFunc(zoneToClasses(mgr.GetClient()))).
			Watches(
				&vmopv1.VirtualMachineClassInventory{},
				handler.EnqueueRequestsFromMapFunc(systemInventoryToClasses(mgr.GetClient(), systemNamespace)))

		if err := addInventoryToManager(ctx, mgr); err != nil {
			return err
		}
	}

	return builder.Complete(r)
}

// classIDField indexes VirtualMachineClasses by id, to find the classes of
// every namespace that are copies of a class in the system namespace.
const classIDField = "spec.externalID"

// isSystemNamespace reports whether the namespace has the classes that are
// copied into other namespaces.
func isSystemNamespace(ctx context.Context, namespace string) bool {
	return namespace == pkgcfg.FromContext(ctx).PodNamespace
}

// toSystemClasses maps any object to every class of the system namespace. A
// class there covers every zone, so every change of a zone or its hardware can
// change the status of every class.
func toSystemClasses(c client.Client, systemNamespace string) handler.MapFunc {
	return func(ctx context.Context, _ client.Object) []reconcile.Request {
		return classesInNamespace(ctx, c, systemNamespace)
	}
}

// zoneToClasses maps a Zone to the classes of its namespace.
func zoneToClasses(c client.Client) handler.MapFunc {
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		return classesInNamespace(ctx, c, o.GetNamespace())
	}
}

// systemInventoryToClasses maps the inventory of a class in the system
// namespace to the copies of the class in every other namespace.
func systemInventoryToClasses(c client.Client, systemNamespace string) handler.MapFunc {
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		if o.GetNamespace() != systemNamespace {
			return nil
		}

		var list vmopv1.VirtualMachineClassList
		if err := c.List(ctx, &list, client.MatchingFields{classIDField: o.GetName()}); err != nil {
			pkglog.FromContextOrDefault(ctx).Error(err, "failed to list VirtualMachineClasses",
				"name", o.GetName())
			return nil
		}

		var requests []reconcile.Request
		for i := range list.Items {
			if list.Items[i].Namespace != systemNamespace {
				requests = append(requests, reconcile.Request{
					NamespacedName: client.ObjectKeyFromObject(&list.Items[i]),
				})
			}
		}
		return requests
	}
}

func classesInNamespace(
	ctx context.Context,
	c client.Client,
	namespace string) []reconcile.Request {

	var list vmopv1.VirtualMachineClassList
	if err := c.List(ctx, &list, client.InNamespace(namespace)); err != nil {
		pkglog.FromContextOrDefault(ctx).Error(err, "failed to list VirtualMachineClasses",
			"namespace", namespace)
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

// cpuMinFrequencyFn returns the function that reads the minimum host CPU
// frequency the VM provider cached, or nil if there is no provider.
func cpuMinFrequencyFn(ctx *pkgctx.ControllerManagerContext) func() uint64 {
	if ctx.VMProvider == nil {
		return nil
	}
	return ctx.VMProvider.CPUMinFrequencyMHz
}

// zoneDataRequeueAfter is how long to wait to look again for zone data that is
// not available yet and that no watch reports, see nudgeZoneBackfill.
const zoneDataRequeueAfter = 30 * time.Second

// NewReconciler returns a new Reconciler. It has no source for the minimum
// host CPU frequency, see NewReconcilerWithMinCPUFrequency.
func NewReconciler(
	ctx context.Context,
	client client.Client,
	logger logr.Logger,
	recorder record.Recorder) *Reconciler {

	return NewReconcilerWithMinCPUFrequency(ctx, client, logger, recorder, nil)
}

// NewReconcilerWithMinCPUFrequency returns a new Reconciler. If the classless
// VM capability is disabled, minCPUFrequencyMHz tells whether the zone data of
// the classes is available: it returns the minimum host CPU frequency the VM
// provider cached, or zero until it is known.
func NewReconcilerWithMinCPUFrequency(
	ctx context.Context,
	client client.Client,
	logger logr.Logger,
	recorder record.Recorder,
	minCPUFrequencyMHz func() uint64) *Reconciler {

	return &Reconciler{
		Context:            ctx,
		Client:             client,
		Logger:             logger,
		Recorder:           recorder,
		minCPUFrequencyMHz: minCPUFrequencyMHz,
	}
}

// Reconciler reconciles a VirtualMachineClass object.
type Reconciler struct {
	client.Client
	Context  context.Context
	Logger   logr.Logger
	Recorder record.Recorder

	minCPUFrequencyMHz func() uint64
}

// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineclasses,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineclasses/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineclassinstances,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineclassinstances/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineclassinventories,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineclassinventories/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=topology.tanzu.vmware.com,resources=availabilityzones;zones,verbs=get;list;watch
// +kubebuilder:rbac:groups=vim.vmware.com,resources=configtargets;virtualmachineconfigoptions;virtualmachineguestoptions,verbs=get;list;watch

func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (_ ctrl.Result, reterr error) {
	ctx = pkgcfg.JoinContext(ctx, r.Context)

	vmClass := &vmopv1.VirtualMachineClass{}
	if err := r.Get(ctx, req.NamespacedName, vmClass); err != nil {
		if apierrors.IsNotFound(err) &&
			pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM &&
			isSystemNamespace(ctx, req.Namespace) {

			// The inventory outlives the class when the class is deleted
			// without its dependents.
			return ctrl.Result{}, pkgvmclass.ClearInventory(ctx, r.Client, req.NamespacedName)
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	var result ctrl.Result
	if vmClass.DeletionTimestamp.IsZero() {
		changed, wait, err := r.nudgeZoneBackfill(ctx, vmClass)
		if err != nil {
			return ctrl.Result{}, fmt.Errorf(
				"failed to backfill the zone defaults of VirtualMachineClass %s: %w", req.NamespacedName, err)
		}
		if changed {
			// The write enqueues the class again with the result.
			return ctrl.Result{}, nil
		}
		if wait {
			// Nothing reports the data when it becomes available.
			result.RequeueAfter = zoneDataRequeueAfter
		}
	}

	vmClassCtx := &pkgctx.VirtualMachineClassContext{
		Context: ctx,
		Logger:  pkglog.FromContextOrDefault(ctx),
		VMClass: vmClass,
	}

	patchHelper, err := patch.NewHelper(vmClass, r.Client)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("failed to init patch helper for %s: %w", vmClassCtx, err)
	}
	defer func() {
		if err := patchHelper.Patch(ctx, vmClass); err != nil {
			// The class was deleted while its status was computed. The patch
			// helper aggregates errors, so look the class up again.
			if apierrors.IsNotFound(r.Get(ctx, req.NamespacedName, &vmopv1.VirtualMachineClass{})) {
				return
			}
			if reterr == nil {
				reterr = err
			}
			vmClassCtx.Logger.Error(err, "patch failed")
		}
	}()

	if !vmClass.DeletionTimestamp.IsZero() {
		// Noop.
		return ctrl.Result{}, nil
	}

	if err := r.ReconcileNormal(vmClassCtx); err != nil {
		vmClassCtx.Logger.Error(err, "Failed to reconcile VirtualMachineClass")
		return ctrl.Result{}, err
	}

	return result, nil
}

func (r *Reconciler) ReconcileNormal(vmClassCtx *pkgctx.VirtualMachineClassContext) error {
	// The status is display only, so a failure to compute it does not stop
	// the instances below from being reconciled.
	var statusErr error
	if pkgcfg.FromContext(vmClassCtx).Features.VMServiceClasslessVM {
		statusErr = r.reconcileStatus(vmClassCtx)
	}

	// Reconcile VM class instances if the Supervisor supports it.
	if pkgcfg.FromContext(vmClassCtx).Features.ImmutableClasses {
		vmClassCtx.Logger.Info("Reconciling VirtualMachineClassInstances for VM class")
		if err := r.reconcileInstance(vmClassCtx); err != nil {
			return errors.Join(statusErr, err)
		}
	}

	return statusErr
}

// reconcileStatus sets the conditions of the class. For a class in the system
// namespace it also writes the inventory of the class, with what a VM of the
// class can get in each zone. A class in any other namespace is a copy of a class
// in the system namespace, so its conditions come from that class's inventory,
// for the zones of its own namespace.
//
// When the class cannot be evaluated, it is marked not ready and its inventory
// is not changed. A write conflict on the inventory only causes a retry.
func (r *Reconciler) reconcileStatus(vmClassCtx *pkgctx.VirtualMachineClassContext) error {
	class := vmClassCtx.VMClass

	if isSystemNamespace(vmClassCtx, class.Namespace) {
		zones, err := r.zones(vmClassCtx, vmClassCtx.Logger, class)
		if err != nil {
			pkgvmclass.SetEvaluationFailed(class)
			return err
		}
		inv, err := pkgvmclass.ApplySystemInventory(vmClassCtx, r.Client, class, zones)
		if err != nil {
			// A stale cache causes these two, and the retry succeeds. They say
			// nothing about the class, so its conditions are not changed.
			if !apierrors.IsConflict(err) && !apierrors.IsAlreadyExists(err) {
				pkgvmclass.SetEvaluationFailed(class)
			}
			return err
		}
		pkgvmclass.SetClassStatus(class, inv.Status.Zones)
		return nil
	}

	zoneNames, err := namespaceZones(vmClassCtx, r.Client, class.Namespace)
	if err != nil {
		pkgvmclass.SetEvaluationFailed(class)
		return err
	}
	zones, err := systemZones(vmClassCtx, r.Client, pkgvmclass.ClassID(class))
	if err != nil {
		pkgvmclass.SetEvaluationFailed(class)
		return err
	}
	if zones == nil {
		pkgvmclass.SetNotEvaluated(class)
		return nil
	}
	pkgvmclass.SetClassStatus(class, pkgvmclass.SelectZones(zones, zoneNames))
	return nil
}

// namespaceZones returns the names of the zones of a namespace. A zone being
// deleted is left out.
func namespaceZones(ctx context.Context, c client.Client, namespace string) ([]string, error) {
	var list topologyv1.ZoneList
	if err := c.List(ctx, &list, client.InNamespace(namespace)); err != nil {
		return nil, fmt.Errorf("failed to list zones in %s: %w", namespace, err)
	}
	names := make([]string, 0, len(list.Items))
	for i := range list.Items {
		if list.Items[i].DeletionTimestamp.IsZero() {
			names = append(names, list.Items[i].Name)
		}
	}
	return names, nil
}

// systemZones returns the zones of the system inventory of the class with the
// given id. It returns nil when the class has no inventory with a status, and
// an empty list when the inventory has no zones.
func systemZones(
	ctx context.Context,
	c client.Client,
	classID string) ([]vmopv1.VirtualMachineClassZoneStatus, error) {

	var inv vmopv1.VirtualMachineClassInventory
	key := client.ObjectKey{Namespace: pkgcfg.FromContext(ctx).PodNamespace, Name: classID}
	if err := c.Get(ctx, key, &inv); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get VirtualMachineClassInventory %s: %w", key, err)
	}
	// The status is written after the object is created. The inventory of a
	// deleted class is no longer updated.
	if !inv.DeletionTimestamp.IsZero() || len(inv.Status.Conditions) == 0 {
		return nil, nil
	}
	if inv.Status.Zones == nil {
		return []vmopv1.VirtualMachineClassZoneStatus{}, nil
	}
	return inv.Status.Zones, nil
}

// zones returns every zone with the ConfigTargets of its clusters and the
// options of the hardware versions that limit the class there. A zone is not
// ready when it has no cluster, or a cluster has no usable ConfigTarget. A zone
// being deleted is left out.
func (r *Reconciler) zones(
	ctx context.Context,
	logger logr.Logger,
	class *vmopv1.VirtualMachineClass) ([]pkgvmclass.Zone, error) {

	var list topologyv1.AvailabilityZoneList
	if err := r.List(ctx, &list); err != nil {
		return nil, fmt.Errorf("failed to list availability zones: %w", err)
	}

	zones := make([]pkgvmclass.Zone, 0, len(list.Items))
	for i := range list.Items {
		obj := &list.Items[i]
		if !obj.DeletionTimestamp.IsZero() {
			continue
		}

		clusterMoIDs := obj.Spec.ClusterComputeResourceMoIDs
		if len(clusterMoIDs) == 0 && obj.Spec.ClusterComputeResourceMoId != "" {
			clusterMoIDs = []string{obj.Spec.ClusterComputeResourceMoId}
		}

		zone := pkgvmclass.Zone{Name: obj.Name}
		var missing []string
		for _, moID := range clusterMoIDs {
			var ct vimv1.ConfigTarget
			if err := r.Get(ctx, client.ObjectKey{Name: moID}, &ct); err != nil {
				if !apierrors.IsNotFound(err) {
					return nil, fmt.Errorf("failed to get ConfigTarget %s: %w", moID, err)
				}
				missing = append(missing, moID)
				continue
			}
			if !pkgvmclass.UsableConfigTarget(&ct) {
				missing = append(missing, moID)
				continue
			}
			zone.ConfigTargets = append(zone.ConfigTargets, ct)
		}

		switch {
		case len(clusterMoIDs) == 0:
			logger.V(4).Info("Zone has no cluster", "zone", obj.Name)
			zone.NotReady = "the zone has no resources"
		case len(missing) > 0:
			logger.V(4).Info("Zone has clusters with no ready ConfigTarget",
				"zone", obj.Name, "clusters", missing)
			zone.NotReady = "the zone's resources are not available yet"
		default:
			opts, err := r.configOptions(ctx, &class.Spec, zone.ConfigTargets)
			if err != nil {
				return nil, err
			}
			zone.ConfigOptions = opts
		}
		zones = append(zones, zone)
	}

	return zones, nil
}

// configOptions returns the status of the VirtualMachineConfigOptions object
// of each hardware version that limits the class in a zone with the given
// ConfigTargets, by version. A version that is unknown or has no object is
// left out, so it sets no limit.
func (r *Reconciler) configOptions(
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

// TODO: copied from pkg/providers/vsphere/vmlifecycle/bootstrap.go.
func getVimTypeHash(obj vimtypes.AnyType) (string, error) {
	data, err := json.Marshal(obj)
	if err != nil {
		return "", fmt.Errorf("failed to marshal vim type to json: %w", err)
	}
	h := xxhash.New()
	if _, err := h.Write(data); err != nil {
		return "", fmt.Errorf("failed to write vim type to hash: %w", err)
	}
	out := h.Sum(nil)
	return fmt.Sprintf("%x", out), nil
}

// vmClassHash returns a hash of the VM Class Reserved + VirtualMachineConfigSpec.
func vmClassHash(ctx *pkgctx.VirtualMachineClassContext, class *vmopv1.VirtualMachineClass) (string, error) {
	// Typed CPU and memory presets are rendered back into the ConfigSpec, so a
	// preset that conversion moved out of the raw configSpec still contributes
	// to the hash. A class without typed presets hashes its raw configSpec
	// exactly as before, so it keeps its hash and gets no new instance.
	raw, err := vmopv1.ProjectClassConfigSpec(&class.Spec)
	if err != nil {
		return "", fmt.Errorf("failed to project class %s presets: %w", class.Name, err)
	}
	if len(raw) == 0 {
		// wcpsvc is expected to always set configSpec when creating a VM class.
		return "", fmt.Errorf("%s configSpec is nil", class.Name)
	}

	spec, err := vsphere.GetVMClassConfigSpec(ctx, raw)
	if err != nil {
		return "", err
	}

	data := struct {
		Reserved bool                              `json:"reserved"`
		Spec     vimtypes.VirtualMachineConfigSpec `json:"spec"`
	}{
		vmopv1.ClassProfileDefault(class.Spec.ReservedProfileName) != "",
		spec,
	}

	return getVimTypeHash(data)
}

// reconcileInstance creates a VirtualMachineClassInstance for the
// given VirtualMachineClass. The name of the instance object contains
// the a hash of ConfigSpec (and other relevant fields) to uniquely
// identify a configuration. The hash is generated using a 64-bit
// xxHash algorithm. The instance also contains:
//   - An annotation containing the same hash
//   - A label with the corresponding VM class name to allow for
//     efficient server side queries to list instances for a given VM
//     class.
//   - A label to indicate if an instance is active. An instance is
//     marked inactive if the configuration of the VM class is modified,
//     or the class is removed from the namespace or deleted.  There
//     can only be one active instance of a VM class. So, all other
//     instances are marked inactive.
//   - Owner reference to the owning class.
func (r *Reconciler) reconcileInstance(ctx *pkgctx.VirtualMachineClassContext) error {
	hash, err := vmClassHash(ctx, ctx.VMClass)
	if err != nil {
		ctx.Logger.Error(err, "Failed to calculate the hash value required to create VM class instance")
		return err
	}

	vmClassInstance := &vmopv1.VirtualMachineClassInstance{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: ctx.VMClass.Namespace,
			Name:      ctx.VMClass.Name + "-" + hash,
		},
	}

	// Note that there's a window where users will be able to specify
	// a stale VM class instance to create a VM if the call comes in
	// after we create a new instance but before we mark the existing
	// active one as "inactive". The alternative is to flip the order
	// but that will lead to rejection of VM creations even though
	// there's a valid class associated with the namespace. So we
	// choose former.
	_, err = ctrlutil.CreateOrPatch(ctx, r.Client, vmClassInstance, func() error {
		if err := ctrlutil.SetControllerReference(
			ctx.VMClass, vmClassInstance, r.Scheme()); err != nil {

			return err
		}

		vmClassInstance.Spec.VirtualMachineClassSpec = ctx.VMClass.Spec

		// Set the hash as an annotation on the instance.
		if vmClassInstance.Annotations == nil {
			vmClassInstance.Annotations = make(map[string]string)
		}
		vmClassInstance.Annotations[pkgconst.VirtualMachineClassHashAnnotationKey] = hash

		// Copy the legacy CPU annotation, which an older API version needs to
		// read the instance's CPU in cores, see vmopv1.ProjectClassCPUCores.
		if legacyCPU, ok := ctx.VMClass.Annotations[vmopv1.ClassLegacyCPUAnnotationKey]; ok {
			vmClassInstance.Annotations[vmopv1.ClassLegacyCPUAnnotationKey] = legacyCPU
		} else {
			delete(vmClassInstance.Annotations, vmopv1.ClassLegacyCPUAnnotationKey)
		}

		// Set a label to mark the instance as active.
		if vmClassInstance.Labels == nil {
			vmClassInstance.Labels = make(map[string]string)
		}
		vmClassInstance.Labels[vmopv1.VMClassInstanceActiveLabelKey] = ""

		return nil
	})
	if err != nil {
		return err
	}

	var list vmopv1.VirtualMachineClassInstanceList

	if err := r.Client.List(ctx, &list,
		client.InNamespace(ctx.VMClass.Namespace)); err != nil {

		ctx.Logger.Error(err, "Error listing instances for VM class")
		return err
	}

	for _, instance := range list.Items {
		// Only process instances owned by this VM class
		owned, err := ctrlutil.HasOwnerReference(instance.OwnerReferences, ctx.VMClass, r.Scheme())
		if err != nil {
			return fmt.Errorf("failed to check if VM class instance is owned by the class. err: %w", err)
		}

		if !owned {
			ctx.Logger.Info("Skipping this instance since it is not owned by VM class")
			continue
		}

		// Create a deepcopy of the object for patching.
		patch := client.MergeFrom(instance.DeepCopy())

		if val, ok := instance.Annotations[pkgconst.VirtualMachineClassHashAnnotationKey]; ok && val == hash {
			// Hash value on the VM class instance matches with the
			// hash we just calculated. Mark this class as active.
			if _, ok := instance.Labels[vmopv1.VMClassInstanceActiveLabelKey]; !ok {
				ctx.Logger.Info("Marking instance as active")
				if instance.Labels == nil {
					instance.Labels = make(map[string]string)
				}
				instance.Labels[vmopv1.VMClassInstanceActiveLabelKey] = ""
			}
		} else {
			// Mark the instance as inactive since its hash does not
			// match the hash of the current version of VM class.
			ctx.Logger.Info("Marking instance as inactive")
			delete(instance.Labels, vmopv1.VMClassInstanceActiveLabelKey)
			// If this was the last label, set labels to nil so the
			// field gets removed from the object.
		}

		if err := r.Client.Patch(ctx, &instance, patch); err != nil {
			ctx.Logger.Error(err, "patch failed")
			return err
		}
	}

	return nil
}
