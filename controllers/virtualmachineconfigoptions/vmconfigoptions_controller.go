// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineconfigoptions

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/go-logr/logr"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/patch"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	"github.com/vmware-tanzu/vm-operator/pkg/record"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	envbrowser "github.com/vmware-tanzu/vm-operator/pkg/util/environmentbrowser"
	"github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/configoptions"
)

const (
	// Finalizer is the finalizer placed on VirtualMachineConfigOptions objects
	// by VM Operator.
	Finalizer = "vmoperator.vmware.com/virtualmachineconfigoptions"

	// ConfigTargetKind is the owner-reference Kind used to identify a
	// ConfigTarget among a VirtualMachineConfigOptions' owner references.
	ConfigTargetKind = "ConfigTarget"

	// ConfigTargetNotFoundReason is the Ready condition reason used while a
	// VirtualMachineConfigOptions has no ConfigTarget owner reference yet.
	ConfigTargetNotFoundReason = "ConfigTargetNotFound"

	// ClusterInventoryFailedReason is the Ready condition reason used when the
	// owning ConfigTargets or their cluster inventory cannot be read, so the
	// source cluster and cache revision cannot be determined.
	ClusterInventoryFailedReason = "ClusterInventoryFailed"

	// QueryFailedReason is the Ready condition reason used when
	// QueryConfigOptionEx fails.
	QueryFailedReason = "QueryFailed"

	// GuestOptionsReconcileFailedReason is the Ready condition reason used
	// when the VirtualMachineGuestOptions fanned out from this object cannot
	// be created, patched or garbage-collected.
	GuestOptionsReconcileFailedReason = "GuestOptionsReconcileFailed"

	// NotFoundReason is the Ready condition reason used when
	// QueryConfigOptionEx reports no config option for the requested
	// hardware version.
	NotFoundReason = "NotFound"
)

// SkipNameValidation is used for testing to allow multiple controllers with the
// same name since Controller-Runtime has a global singleton registry to
// prevent controllers with the same name, even if attached to different
// managers.
var SkipNameValidation *bool

var _ = SkipNameValidation

// AddToManager adds this package's controller to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr manager.Manager) error {
	var (
		controlledType     = &vimv1.VirtualMachineConfigOptions{}
		controlledTypeName = reflect.TypeOf(controlledType).Elem().Name()

		controllerNameShort = fmt.Sprintf("%s-controller", strings.ToLower(controlledTypeName))
	)

	r := NewReconciler(
		ctx,
		mgr.GetClient(),
		ctrl.Log.WithName("controllers").WithName(controlledTypeName),
		record.New(mgr.GetEventRecorder(controllerNameShort)),
		ctx.VMProvider,
	)

	return ctrl.NewControllerManagedBy(mgr).
		For(controlledType).
		WithOptions(controller.Options{
			MaxConcurrentReconciles: ctx.GetMaxConcurrentReconciles(controllerNameShort, 1),
			SkipNameValidation:      SkipNameValidation,
			LogConstructor:          pkglog.ControllerLogConstructor(controllerNameShort, controlledType, mgr.GetScheme()),
		}).
		Complete(r)
}

// NewReconciler returns a new Reconciler for VirtualMachineConfigOptions.
func NewReconciler(
	ctx context.Context,
	c client.Client,
	logger logr.Logger,
	recorder record.Recorder,
	vmProvider providers.VirtualMachineProviderInterface) *Reconciler {

	return &Reconciler{
		Context:    ctx,
		Client:     c,
		Logger:     logger,
		Recorder:   recorder,
		VMProvider: vmProvider,
	}
}

// Reconciler reconciles a VirtualMachineConfigOptions object.
type Reconciler struct {
	client.Client
	Context    context.Context
	Logger     logr.Logger
	Recorder   record.Recorder
	VMProvider providers.VirtualMachineProviderInterface
	queries    envbrowser.VersionedCache[*vimtypes.VirtualMachineConfigOption]
}

// +kubebuilder:rbac:groups=vim.vmware.com,resources=virtualmachineconfigoptions,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=vim.vmware.com,resources=virtualmachineconfigoptions/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=vim.vmware.com,resources=configtargets,verbs=get;list;watch
// +kubebuilder:rbac:groups=vim.vmware.com,resources=virtualmachineguestoptions,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=vim.vmware.com,resources=virtualmachineguestoptions/status,verbs=get;update;patch

func (r *Reconciler) Reconcile(
	ctx context.Context,
	req ctrl.Request) (_ ctrl.Result, reterr error) {

	ctx = pkgcfg.JoinContext(ctx, r.Context)
	if !pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		return ctrl.Result{}, nil
	}

	var obj vimv1.VirtualMachineConfigOptions
	if err := r.Get(ctx, req.NamespacedName, &obj); err != nil {
		if apierrors.IsNotFound(err) {
			r.queries.Delete(req.Name)
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	patchHelper, err := patch.NewHelper(&obj, r.Client)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("failed to init patch helper for %s: %w", req, err)
	}
	defer func() {
		if err := patchHelper.Patch(ctx, &obj); err != nil {
			if reterr == nil {
				reterr = err
			} else {
				reterr = fmt.Errorf("%w,%w", err, reterr)
			}
		}
	}()

	if !obj.DeletionTimestamp.IsZero() {
		return r.ReconcileDelete(ctx, &obj)
	}
	result, err := r.ReconcileNormal(ctx, &obj)
	if err != nil {
		return result, err
	}
	if result.RequeueAfter == 0 {
		result.RequeueAfter = envbrowser.RefreshInterval
	}
	return result, nil
}

// ReconcileDelete handles deletion of a VirtualMachineConfigOptions object.
// Deleting this object -- whether because ConfigTarget's GC dropped it or
// because it was removed directly -- means obj's hardware version no longer
// has any config option, so any VirtualMachineGuestOptions it previously fanned
// out are stale and must be pruned the same as a live reconcile that observes
// an empty descriptor list. The finalizer is removed only after that GC
// succeeds: it exists to hold obj until cleanup completes, so removing it
// first would let obj vanish on a GC error, and the leak would never retry.
func (r *Reconciler) ReconcileDelete(
	ctx context.Context,
	obj *vimv1.VirtualMachineConfigOptions) (ctrl.Result, error) {

	r.queries.Delete(obj.Name)
	if err := r.garbageCollectGuestOptions(ctx, obj.Spec.HardwareVersion, sets.New[string]()); err != nil {
		return ctrl.Result{}, err
	}

	controllerutil.RemoveFinalizer(obj, Finalizer)
	return ctrl.Result{}, nil
}

// ReconcileNormal reconciles a VirtualMachineConfigOptions object during normal
// (non-delete) operations.
func (r *Reconciler) ReconcileNormal(
	ctx context.Context,
	obj *vimv1.VirtualMachineConfigOptions) (ctrl.Result, error) {

	if controllerutil.AddFinalizer(obj, Finalizer) {
		// Return immediately to persist the finalizer before proceeding.
		return ctrl.Result{}, nil
	}

	clusterMoID, revision, err := r.findClusterMoID(ctx, obj)
	if err != nil {
		pkgcond.MarkError(obj, vimv1.ReadyConditionType, ClusterInventoryFailedReason, err)
		return ctrl.Result{}, err
	}
	if clusterMoID == "" {
		// No ConfigTarget owner found yet; surface it on the Ready condition
		// and requeue after a short delay.
		pkgcond.MarkFalse(obj, vimv1.ReadyConditionType, ConfigTargetNotFoundReason,
			"no %s owner reference found yet", ConfigTargetKind)
		return ctrl.Result{RequeueAfter: 10 * time.Second}, nil
	}

	configOption, err := r.queries.Get(obj.Name, revision, func() (*vimtypes.VirtualMachineConfigOption, error) {
		return r.VMProvider.QueryConfigOptionEx(ctx, clusterMoID, obj.Spec.HardwareVersion)
	})
	if err != nil {
		pkgcond.MarkError(obj, vimv1.ReadyConditionType, QueryFailedReason, err)
		return ctrl.Result{}, fmt.Errorf("failed to query config option ex: %w", err)
	}

	if configOption == nil {
		obj.Status = vimv1.VirtualMachineConfigOptionsStatus{
			Conditions:      obj.Status.Conditions,
			SourceClusterID: clusterMoID,
		}
		// A nil, error-free result from QueryConfigOptionEx is vSphere's
		// positive answer that this hardware version has no config option in
		// this environment -- not a transient/unknown signal, which would
		// have come back as a non-nil error above. Treat it the same as a
		// successful query that reports zero guest OS descriptors: any
		// VirtualMachineGuestOptions previously fanned out for this hardware
		// version are stale and must be pruned, same as the non-nil-but-empty
		// case fanOutGuestOptions already handles.
		pkgcond.MarkFalse(obj, vimv1.ReadyConditionType, NotFoundReason,
			"config option not found for hardware version %s", obj.Spec.HardwareVersion)
		if err := r.fanOutGuestOptions(ctx, obj.Spec.HardwareVersion, nil); err != nil {
			pkgcond.MarkError(obj, vimv1.ReadyConditionType, GuestOptionsReconcileFailedReason, err)
			return ctrl.Result{}, err
		}
		obj.Status.ObservedGeneration = obj.Generation
		return ctrl.Result{}, nil
	}

	applyStatus(obj, configOption)
	obj.Status.SourceClusterID = clusterMoID

	if err := r.fanOutGuestOptions(ctx, obj.Spec.HardwareVersion, configOption.GuestOSDescriptor); err != nil {
		pkgcond.MarkError(obj, vimv1.ReadyConditionType, GuestOptionsReconcileFailedReason, err)
		return ctrl.Result{}, err
	}

	pkgcond.MarkTrue(obj, vimv1.ReadyConditionType)
	obj.Status.ObservedGeneration = obj.Generation
	return ctrl.Result{}, nil
}

// findClusterMoID returns the ID of the cluster whose status this object reports
// and the revision of the owner set the result depends on. It selects the owner with the oldest host product version and
// build, with cluster ID as a stable tie-break. It keeps one real ConfigOption
// rather than constructing an inconsistent cross-cluster mixture of fields.
func (r *Reconciler) findClusterMoID(ctx context.Context, obj *vimv1.VirtualMachineConfigOptions) (string, string, error) {
	var candidates []envbrowser.Cluster

	for _, ref := range obj.OwnerReferences {
		if ref.Kind != ConfigTargetKind || ref.APIVersion != vimv1.GroupVersion.String() {
			continue
		}
		var ct vimv1.ConfigTarget
		if err := r.Get(ctx, client.ObjectKey{Name: ref.Name}, &ct); err != nil {
			// The owner reference can outlive its ConfigTarget until garbage
			// collection removes it. Skip it, as a deleting or replaced owner
			// is skipped below, so a live co-owner still drives reconciliation.
			if apierrors.IsNotFound(err) {
				continue
			}
			return "", "", fmt.Errorf("failed to get ConfigTarget %s: %w", ref.Name, err)
		}
		if !ct.DeletionTimestamp.IsZero() || ct.UID != ref.UID {
			continue
		}
		inventory, err := r.VMProvider.GetEnvironmentBrowserInventory(ctx, ct.Spec.ID.ID)
		if err != nil {
			return "", "", fmt.Errorf("failed to read ConfigTarget %s inventory: %w", ref.Name, err)
		}
		candidates = append(candidates, envbrowser.Cluster{ID: ct.Spec.ID.ID, UID: string(ct.UID), Inventory: inventory})
	}
	id, ownersRevision, err := envbrowser.SelectCluster(candidates)
	if err != nil {
		return "", "", fmt.Errorf("failed to select source cluster for %s: %w", obj.Name, err)
	}
	return id, cacheRevision(obj, ownersRevision), nil
}

// cacheRevision derives the QueryConfigOptionEx cache revision from the owner
// set's revision. It also covers the object identity and hardware version so
// that replacing the object or changing what is queried invalidates the cache.
// Changing the format invalidates every cached entry, which is safe but costs
// one rediscovery per object, so change it only when the inputs change.
func cacheRevision(obj *vimv1.VirtualMachineConfigOptions, ownersRevision string) string {
	if ownersRevision == "" {
		// An unknown owner inventory must keep caching disabled.
		return ""
	}
	return string(obj.UID) + ":" + obj.Spec.HardwareVersion + ":" + ownersRevision
}

// applyStatus maps configOption fields onto obj.Status. It has no side
// effects beyond obj itself -- fanning out child VirtualMachineGuestOptions
// objects is the separate fanOutGuestOptions method.
func applyStatus(
	obj *vimv1.VirtualMachineConfigOptions,
	configOption *vimtypes.VirtualMachineConfigOption) {

	configoptions.PopulateStatus(obj, configOption)
	obj.Status.Description = configOption.Description
	obj.Status.GuestOSDefaultIndex = configOption.GuestOSDefaultIndex
	obj.Status.SupportedMonitorTypes = configOption.SupportedMonitorType
	obj.Status.SupportedOvfEnvironmentTransports = configOption.SupportedOvfEnvironmentTransport
	obj.Status.SupportedOvfInstallTransports = configOption.SupportedOvfInstallTransport

	guestIDs := make([]vimv1.VirtualMachineGuestOSIdentifier, 0, len(configOption.GuestOSDescriptor))
	for _, desc := range configOption.GuestOSDescriptor {
		guestIDs = append(guestIDs, vimv1.VirtualMachineGuestOSIdentifier(desc.Id))
	}
	obj.Status.GuestOSIdentifiers = guestIDs
}

// fanOutGuestOptions creates or updates a VirtualMachineGuestOptions object
// for each guest OS descriptor, then garbage-collects hardwareVersion's entry
// from any VirtualMachineGuestOptions no longer reported. Every descriptor is
// attempted even if an earlier one fails -- each is an independent,
// idempotent upsert, so a failure on one must not block progress on the
// others. Errors from all descriptors are joined and returned together; any
// descriptor left unconverged this pass is retried, along with the rest, on
// the next reconcile triggered by that error.
func (r *Reconciler) fanOutGuestOptions(
	ctx context.Context,
	hardwareVersion string,
	descriptors []vimtypes.GuestOsDescriptor) error {

	// Keyed by the sanitized object name (not the raw guest OS ID) since
	// that is the actual VirtualMachineGuestOptions identity: distinct IDs
	// can collide onto the same truncated, DNS-safe name, and comparing
	// garbage collection against the wrong key could delete an object still
	// live under its colliding sibling ID.
	liveNames := sets.New[string]()

	var errs []error
	for i := range descriptors {
		liveNames.Insert(pkgutil.VimGuestOptionsName(descriptors[i].Id))
		if err := r.reconcileGuestOptions(ctx, hardwareVersion, descriptors[i]); err != nil {
			errs = append(errs, err)
		}
	}

	if err := r.garbageCollectGuestOptions(ctx, hardwareVersion, liveNames); err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

// reconcileGuestOptions creates or updates the VirtualMachineGuestOptions
// object for the given guest OS descriptor.
//
// This object is shared: every VirtualMachineConfigOptions (one per hardware
// version) that reports support for this guest OS upserts its own entry into
// Status.HardwareVersions. That fan-in means more than one hardware version's
// reconcile can race to update the same object. Writes therefore use
// client.MergeFromWithOptimisticLock, so a concurrent writer's patch fails
// with a conflict instead of silently dropping an entry; the error is simply
// returned, and controller-runtime's own requeue re-fetches and re-applies on
// the next attempt. Status is a subresource, so it is persisted separately via
// Status().Patch. Each write is skipped when nothing changed, to avoid bumping
// ResourceVersion and re-triggering watchers on an otherwise idle reconcile.
func (r *Reconciler) reconcileGuestOptions(
	ctx context.Context,
	hardwareVersion string,
	desc vimtypes.GuestOsDescriptor) error {

	name := pkgutil.VimGuestOptionsName(desc.Id)
	hwStatus := buildHardwareVersionStatus(hardwareVersion, desc)

	obj := &vimv1.VirtualMachineGuestOptions{
		ObjectMeta: metav1.ObjectMeta{Name: name},
	}

	if err := r.Get(ctx, client.ObjectKey{Name: name}, obj); err != nil {
		if !apierrors.IsNotFound(err) {
			return fmt.Errorf("failed to get VirtualMachineGuestOptions %s: %w", name, err)
		}
		obj.Spec.ID = vimv1.VirtualMachineGuestOSIdentifier(desc.Id)
		if err := r.Create(ctx, obj); err != nil {
			return fmt.Errorf("failed to create VirtualMachineGuestOptions %s: %w", name, err)
		}
		obj.Status.FullName = desc.FullName
		obj.Status.Family.FromVimType(desc.Family)
		obj.Status.HardwareVersions = upsertHardwareVersionStatus(obj.Status.HardwareVersions, hwStatus)
		if err := r.Status().Update(ctx, obj); err != nil {
			return fmt.Errorf("failed to update status for VirtualMachineGuestOptions %s: %w", name, err)
		}
		return nil
	}

	// Patch the spec toward desired, skipping the write when nothing changed
	// so an idle reconcile does not bump ResourceVersion and re-trigger
	// watchers.
	specBase := obj.DeepCopy()
	obj.Spec.ID = vimv1.VirtualMachineGuestOSIdentifier(desc.Id)
	if !apiequality.Semantic.DeepEqual(specBase.Spec, obj.Spec) {
		if err := r.Patch(ctx, obj, client.MergeFromWithOptions(specBase, client.MergeFromWithOptimisticLock{})); err != nil {
			return fmt.Errorf("failed to patch VirtualMachineGuestOptions %s: %w", name, err)
		}
	}

	// Upsert this hardware version's entry into the shared status list. The
	// optimistic lock makes a racing writer's patch fail with a conflict
	// rather than silently dropping an entry; skip the write when nothing
	// changed.
	statusBase := obj.DeepCopy()
	obj.Status.FullName = desc.FullName
	obj.Status.Family.FromVimType(desc.Family)
	obj.Status.HardwareVersions = upsertHardwareVersionStatus(obj.Status.HardwareVersions, hwStatus)
	if !apiequality.Semantic.DeepEqual(statusBase.Status, obj.Status) {
		if err := r.Status().Patch(ctx, obj, client.MergeFromWithOptions(statusBase, client.MergeFromWithOptimisticLock{})); err != nil {
			return fmt.Errorf("failed to patch status for VirtualMachineGuestOptions %s: %w", name, err)
		}
	}

	return nil
}

// garbageCollectGuestOptions removes hardwareVersion's entry from
// Status.HardwareVersions on every VirtualMachineGuestOptions whose name is
// not in liveNames. A VirtualMachineGuestOptions is deleted outright once
// that removal leaves it with no remaining hardware-version entries, so a
// guest OS still reported by another hardware version is left untouched.
// Every candidate is attempted even if an earlier one fails, and the joined
// errors are retried, along with the rest, on the next reconcile.
func (r *Reconciler) garbageCollectGuestOptions(
	ctx context.Context,
	hardwareVersion string,
	liveNames sets.Set[string]) error {

	var list vimv1.VirtualMachineGuestOptionsList
	if err := r.List(ctx, &list); err != nil {
		return fmt.Errorf("failed to list VirtualMachineGuestOptions: %w", err)
	}

	var errs []error
	for i := range list.Items {
		obj := &list.Items[i]

		if liveNames.Has(obj.Name) {
			continue
		}

		if err := r.removeHardwareVersionAndDeleteIfOrphaned(ctx, obj, hardwareVersion); err != nil {
			errs = append(errs, fmt.Errorf(
				"failed to garbage collect VirtualMachineGuestOptions %q: %w", obj.Name, err))
		}
	}

	return errors.Join(errs...)
}

// removeHardwareVersionAndDeleteIfOrphaned removes hardwareVersion's entry
// from obj.Status.HardwareVersions and, if that leaves obj with no remaining
// hardware-version entries, deletes obj. If obj has no entry for
// hardwareVersion, this is a no-op -- it was never reported by that hardware
// version, so there is nothing to reconcile away.
func (r *Reconciler) removeHardwareVersionAndDeleteIfOrphaned(
	ctx context.Context,
	obj *vimv1.VirtualMachineGuestOptions,
	hardwareVersion string) error {

	// base is taken before DeleteFunc, which mutates obj.Status.HardwareVersions'
	// backing array in place -- copying after would capture the already-pruned
	// state and make the patch below compute an empty (no-op) diff.
	base := obj.DeepCopy()

	obj.Status.HardwareVersions = slices.DeleteFunc(obj.Status.HardwareVersions,
		func(hv vimv1.VirtualMachineGuestOptionsHardwareVersionStatus) bool {
			return hv.HardwareVersion == hardwareVersion
		})

	if len(obj.Status.HardwareVersions) == len(base.Status.HardwareVersions) {
		return nil
	}

	if len(obj.Status.HardwareVersions) == 0 {
		// obj was fetched by the caller's List, so another hardware
		// version's reconcile could concurrently upsert a new entry into
		// this shared object between then and now. Gate the delete on
		// obj's ResourceVersion so a racing writer's addition causes a
		// conflict here instead of being silently deleted along with the
		// object; the next reconcile retries with fresh data.
		precondition := client.Preconditions{ResourceVersion: &obj.ResourceVersion}
		if err := r.Delete(ctx, obj, precondition); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("failed to delete orphaned VirtualMachineGuestOptions %q: %w", obj.Name, err)
		}

		return nil
	}

	if err := r.Status().Patch(ctx, obj, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})); err != nil {
		return fmt.Errorf("failed to patch status for VirtualMachineGuestOptions %q: %w", obj.Name, err)
	}

	return nil
}

// upsertHardwareVersionStatus returns versions with hwStatus inserted,
// replacing any existing entry for the same hardware version.
func upsertHardwareVersionStatus(
	versions []vimv1.VirtualMachineGuestOptionsHardwareVersionStatus,
	hwStatus vimv1.VirtualMachineGuestOptionsHardwareVersionStatus,
) []vimv1.VirtualMachineGuestOptionsHardwareVersionStatus {

	for i := range versions {
		if versions[i].HardwareVersion == hwStatus.HardwareVersion {
			versions[i] = hwStatus
			return versions
		}
	}
	return append(versions, hwStatus)
}

// buildHardwareVersionStatus builds a
// VirtualMachineGuestOptionsHardwareVersionStatus from a GuestOsDescriptor.
func buildHardwareVersionStatus(
	hardwareVersion string,
	desc vimtypes.GuestOsDescriptor) vimv1.VirtualMachineGuestOptionsHardwareVersionStatus {

	return configoptions.GuestStatus(hardwareVersion, desc)
}
