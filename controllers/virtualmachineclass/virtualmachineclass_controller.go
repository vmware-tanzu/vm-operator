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
	apimeta "k8s.io/apimachinery/pkg/api/meta"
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
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	pkgvmclass "github.com/vmware-tanzu/vm-operator/pkg/vmclass"
)

// parentClassNameField is the field index on a VirtualMachineClass's
// spec.parentClassRefs[].name, used to find the children of a class.
const parentClassNameField = "spec.parentClassRefs.name"

// AddToManager adds this package's controller to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr manager.Manager) error {
	var (
		controlledType     = &vmopv1.VirtualMachineClass{}
		controlledTypeName = reflect.TypeOf(controlledType).Elem().Name()

		controllerNameShort = fmt.Sprintf("%s-controller", strings.ToLower(controlledTypeName))
	)

	if err := mgr.GetFieldIndexer().IndexField(
		ctx,
		controlledType,
		parentClassNameField,
		func(obj client.Object) []string {
			class := obj.(*vmopv1.VirtualMachineClass)
			names := make([]string, 0, len(class.Spec.ParentClassRefs))
			for _, ref := range class.Spec.ParentClassRefs {
				names = append(names, ref.Name)
			}
			return names
		}); err != nil {

		return err
	}

	r := NewReconcilerWithMinCPUFrequency(
		ctx,
		mgr.GetClient(),
		ctrl.Log.WithName("controllers").WithName(controlledTypeName),
		record.New(mgr.GetEventRecorder(controllerNameShort)),
		cpuMinFrequencyFn(ctx),
	)

	builder := ctrl.NewControllerManagedBy(mgr).
		For(controlledType).
		// A change to a class, including its creation and deletion, requeues
		// the classes that name it as a parent, so a child reports a parent
		// that disappears or comes back. The child's own status update then
		// requeues its children in turn.
		Watches(
			controlledType,
			handler.EnqueueRequestsFromMapFunc(
				childClassMapper(mgr.GetClient(), pkgcfg.FromContext(ctx).PodNamespace)))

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

	builder = builder.
		WithOptions(controller.Options{
			MaxConcurrentReconciles: ctx.GetMaxConcurrentReconciles(controllerNameShort, 1),
			LogConstructor:          pkglog.ControllerLogConstructor(controllerNameShort, controlledType, mgr.GetScheme()),
		})

	// The zone status reads the ConfigTarget of each cluster of each zone. The
	// zone controller only creates ConfigTargets when this feature is on.
	if pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		if err := mgr.GetFieldIndexer().IndexField(
			ctx,
			&topologyv1.Zone{},
			zoneClusterMoIDsField,
			func(o client.Object) []string {
				return o.(*topologyv1.Zone).Spec.ManagedVMs.ClusterMoIDs
			}); err != nil {
			return fmt.Errorf("failed to index Zone by %s: %w", zoneClusterMoIDsField, err)
		}

		builder = builder.
			Watches(
				&topologyv1.Zone{},
				handler.EnqueueRequestsFromMapFunc(zoneToClasses(mgr.GetClient()))).
			Watches(
				&vimv1.ConfigTarget{},
				handler.EnqueueRequestsFromMapFunc(configTargetToClasses(mgr.GetClient()))).
			Watches(
				&vimv1.VirtualMachineConfigOptions{},
				handler.EnqueueRequestsFromMapFunc(configOptionsToClasses(mgr.GetClient())))
	}

	return builder.Complete(r)
}

// zoneClusterMoIDsField indexes Zones by the MoIDs of their clusters.
const zoneClusterMoIDsField = "spec.managedVMs.clusterMoIDs"

// zoneToClasses maps a Zone to the classes of its namespace.
func zoneToClasses(c client.Client) handler.MapFunc {
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		return classesInNamespace(ctx, c, o.GetNamespace())
	}
}

// configTargetToClasses maps a ConfigTarget, named by its cluster's MoID, to
// the classes of the namespaces whose zones include that cluster.
func configTargetToClasses(c client.Client) handler.MapFunc {
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		return classesOfClusters(ctx, c, o.GetName())
	}
}

// configOptionsToClasses maps a VirtualMachineConfigOptions object to the
// classes of the namespaces whose zones include a cluster that owns it. Each
// owning ConfigTarget is named by its cluster's MoID.
func configOptionsToClasses(c client.Client) handler.MapFunc {
	return func(ctx context.Context, o client.Object) []reconcile.Request {
		var moIDs []string
		for _, ref := range o.GetOwnerReferences() {
			if ref.Kind == "ConfigTarget" {
				moIDs = append(moIDs, ref.Name)
			}
		}
		return classesOfClusters(ctx, c, moIDs...)
	}
}

// classesOfClusters returns the classes of the namespaces whose zones include
// any of the clusters with the given MoIDs, each once.
func classesOfClusters(
	ctx context.Context,
	c client.Client,
	moIDs ...string) []reconcile.Request {

	namespaces := map[string]struct{}{}
	for _, moID := range moIDs {
		var zones topologyv1.ZoneList
		if err := c.List(ctx, &zones,
			client.MatchingFields{zoneClusterMoIDsField: moID}); err != nil {
			pkglog.FromContextOrDefault(ctx).Error(err, "failed to list Zones for cluster",
				"cluster", moID)
			continue
		}
		for i := range zones.Items {
			namespaces[zones.Items[i].Namespace] = struct{}{}
		}
	}

	requests := make([]reconcile.Request, 0, len(namespaces))
	for ns := range namespaces {
		requests = append(requests, classesInNamespace(ctx, c, ns)...)
	}
	return requests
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
// +kubebuilder:rbac:groups=vim.vmware.com,resources=configtargets;virtualmachineconfigoptions;virtualmachineguestoptions,verbs=get;list;watch

func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (_ ctrl.Result, reterr error) {
	ctx = pkgcfg.JoinContext(ctx, r.Context)

	vmClass := &vmopv1.VirtualMachineClass{}
	if err := r.Get(ctx, req.NamespacedName, vmClass); err != nil {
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
	// the parent check or the instances below from being reconciled.
	var readyBefore *metav1.Condition
	if c := apimeta.FindStatusCondition(
		vmClassCtx.VMClass.Status.Conditions,
		vmopv1.VirtualMachineClassConditionReady); c != nil {

		readyBefore = c.DeepCopy()
	}

	var statusErr error
	if pkgcfg.FromContext(vmClassCtx).Features.VMServiceClasslessVM {
		statusErr = r.reconcileStatus(vmClassCtx)
	}

	// A missing or cyclic parent wins over the readiness of the zones, so
	// this runs after the status.
	if err := r.reconcileParent(vmClassCtx); err != nil {
		return errors.Join(statusErr, err)
	}

	// The zones and the parent may each set Ready, so keep the time of the
	// last real change to not patch the class on every reconcile.
	if c := apimeta.FindStatusCondition(
		vmClassCtx.VMClass.Status.Conditions,
		vmopv1.VirtualMachineClassConditionReady); c != nil &&
		readyBefore != nil && c.Status == readyBefore.Status {

		c.LastTransitionTime = readyBefore.LastTransitionTime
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

// reconcileStatus sets what a VM of the class can get in each zone of the
// class's namespace. When the zones cannot be read, the class is marked not
// ready and its earlier zones are kept.
func (r *Reconciler) reconcileStatus(vmClassCtx *pkgctx.VirtualMachineClassContext) error {
	zones, err := r.zones(vmClassCtx, vmClassCtx.Logger, vmClassCtx.VMClass)
	if err != nil {
		pkgvmclass.SetEvaluationFailed(vmClassCtx.VMClass)
		return err
	}
	pkgvmclass.SetStatus(vmClassCtx.VMClass, zones)
	return nil
}

// zones returns the zones of the class's namespace with the ConfigTargets of
// their clusters and the options of the hardware versions that limit the
// class there. A zone is not ready when it has no cluster, or a cluster has no
// usable ConfigTarget. A zone being deleted is left out.
func (r *Reconciler) zones(
	ctx context.Context,
	logger logr.Logger,
	class *vmopv1.VirtualMachineClass) ([]pkgvmclass.Zone, error) {

	namespace := class.Namespace

	var list topologyv1.ZoneList
	if err := r.List(ctx, &list, client.InNamespace(namespace)); err != nil {
		return nil, fmt.Errorf("failed to list zones in %s: %w", namespace, err)
	}

	zones := make([]pkgvmclass.Zone, 0, len(list.Items))
	for i := range list.Items {
		obj := &list.Items[i]
		if !obj.DeletionTimestamp.IsZero() {
			continue
		}

		zone := pkgvmclass.Zone{Name: obj.Name}
		var missing []string
		for _, moID := range obj.Spec.ManagedVMs.ClusterMoIDs {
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
		case len(obj.Spec.ManagedVMs.ClusterMoIDs) == 0:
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
	// Conversion removes a ConfigSpec allocation that policies.resources
	// replaces. It stays in the hash, so that the class keeps its hash.
	raw = vmopv1.ProjectClassDroppedAllocations(&class.Spec, class.Annotations, raw)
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

		// Copy the annotations that an older API version needs to read the
		// instance's allocation, see vmopv1.ProjectClassCPUCores and
		// vmopv1.ProjectClassAllocations.
		for _, key := range []string{
			vmopv1.ClassLegacyCPUAnnotationKey,
			vmopv1.ClassAllocationAnnotationKey,
		} {
			if value, ok := ctx.VMClass.Annotations[key]; ok {
				vmClassInstance.Annotations[key] = value
			} else {
				delete(vmClassInstance.Annotations, key)
			}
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

// reconcileParent reports a broken parent chain as VirtualMachineClassReady=False:
// a chain that leads back to the class (ParentCycle), or a parent that is not in
// the system namespace (ParentNotFound). It only owns those two reasons: it
// clears the condition once the chain is sound, and leaves a Ready condition
// with any other reason alone.
func (r *Reconciler) reconcileParent(
	vmClassCtx *pkgctx.VirtualMachineClassContext) error {

	vmClass := vmClassCtx.VMClass

	var reason, message string

	err := vmopv1util.ResolveParentClassChain(
		vmClassCtx,
		r.Client,
		pkgcfg.FromContext(vmClassCtx).PodNamespace,
		vmClass)
	switch {
	case err == nil:
	case errors.Is(err, vmopv1util.ParentCycleError{}):
		reason = vmopv1.VirtualMachineClassReasonParentCycle
		message = err.Error()
	case errors.Is(err, vmopv1util.MissingParentError{}):
		reason = vmopv1.VirtualMachineClassReasonParentNotFound
		message = err.Error()
	default:
		return err
	}

	if reason != "" {
		apimeta.SetStatusCondition(&vmClass.Status.Conditions, metav1.Condition{
			Type:               vmopv1.VirtualMachineClassConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             reason,
			Message:            message,
			ObservedGeneration: vmClass.Generation,
		})
		return nil
	}

	if c := apimeta.FindStatusCondition(
		vmClass.Status.Conditions,
		vmopv1.VirtualMachineClassConditionReady); c != nil &&
		(c.Reason == vmopv1.VirtualMachineClassReasonParentCycle ||
			c.Reason == vmopv1.VirtualMachineClassReasonParentNotFound) {

		apimeta.RemoveStatusCondition(
			&vmClass.Status.Conditions,
			vmopv1.VirtualMachineClassConditionReady)
	}

	return nil
}

// childClassMapper maps a class in the system namespace to the classes in any
// namespace that list it as a parent. Parents are only resolved in the system
// namespace, so a class elsewhere has no children.
func childClassMapper(
	c client.Reader,
	systemNS string) func(context.Context, client.Object) []reconcile.Request {

	return func(ctx context.Context, o client.Object) []reconcile.Request {
		if o.GetNamespace() != systemNS {
			return nil
		}

		var list vmopv1.VirtualMachineClassList
		if err := c.List(
			ctx,
			&list,
			client.MatchingFields{parentClassNameField: o.GetName()}); err != nil {

			return nil
		}

		requests := make([]reconcile.Request, 0, len(list.Items))
		for i := range list.Items {
			requests = append(requests, reconcile.Request{
				NamespacedName: client.ObjectKeyFromObject(&list.Items[i]),
			})
		}
		return requests
	}
}
