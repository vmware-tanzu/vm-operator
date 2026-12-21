// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineimagecache

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/source"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/patch"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	clprov "github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/contentlibrary"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/imagecache"
	"github.com/vmware-tanzu/vm-operator/pkg/record"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/cource"
	"github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/client"
	clsutil "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/library"
)

// SkipNameValidation is used for testing to allow multiple controllers with the
// same name since Controller-Runtime has a global singleton registry to
// prevent controllers with the same name, even if attached to different
// managers.
var SkipNameValidation *bool

var (
	controlledTypeName  = reflect.TypeFor[vmopv1.VirtualMachineImageCache]().Name()
	controllerNameShort = strings.ToLower(controlledTypeName) + "-controller"
)

// AddToManager adds this package's controller to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr manager.Manager) error {
	r := NewReconciler(
		ctx,
		mgr.GetClient(),
		ctx.Logger.WithName("controllers").WithName(controlledTypeName),
		record.New(mgr.GetEventRecorder(controllerNameShort)),
		ctx.VMProvider,
	)
	return r.AddToManager(ctx, mgr)
}

// NewReconciler returns a reconciler for VirtualMachineImageCache objects.
func NewReconciler(
	ctx context.Context,
	client ctrlclient.Client,
	logger logr.Logger,
	recorder record.Recorder,
	vmProvider providers.VirtualMachineProviderInterface) *Reconciler {

	return &Reconciler{
		Context:    ctx,
		Client:     client,
		Logger:     logger,
		Recorder:   recorder,
		VMProvider: vmProvider,
	}
}

// Reconciler reconciles a VirtualMachineImageCache object.
type Reconciler struct {
	ctrlclient.Client
	Context    context.Context
	Logger     logr.Logger
	Recorder   record.Recorder
	VMProvider providers.VirtualMachineProviderInterface

	// ClientsForItem optionally overrides the clients for a provider ID.
	// A nil result for either client selects its default implementation.
	ClientsForItem func(providerID string) (clprov.Provider, clsutil.CacheStorageURIsClient)
}

// AddToManager registers the reconciler and its watches with the manager.
func (r *Reconciler) AddToManager(ctx *pkgctx.ControllerManagerContext, mgr manager.Manager) error {
	controlledType := &vmopv1.VirtualMachineImageCache{}
	return ctrl.NewControllerManagedBy(mgr).
		For(controlledType).
		WithOptions(controller.Options{
			MaxConcurrentReconciles: ctx.GetMaxConcurrentReconciles(controllerNameShort, ctx.MaxConcurrentReconciles),
			SkipNameValidation:      SkipNameValidation,
			LogConstructor:          pkglog.ControllerLogConstructor(controllerNameShort, controlledType, mgr.GetScheme()),
		}).
		WatchesRawSource(source.Channel(
			cource.FromContextWithBuffer(ctx, controlledTypeName, 100),
			&handler.EnqueueRequestForObject{})).
		Complete(r)
}

// Reconcile updates one VirtualMachineImageCache and persists its status.
//
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineimagecaches,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineimagecaches/status,verbs=get;update;patch
func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (_ ctrl.Result, reterr error) {
	ctx = pkgcfg.JoinContext(ctx, r.Context)

	var obj vmopv1.VirtualMachineImageCache
	if err := r.Get(ctx, req.NamespacedName, &obj); err != nil {
		return ctrl.Result{}, ctrlclient.IgnoreNotFound(err)
	}

	patchHelper, err := patch.NewHelper(&obj, r.Client)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf(
			"failed to init patch helper for %s: %w", req.NamespacedName, err)
	}
	defer func() {
		if err := patchHelper.Patch(ctx, &obj); err != nil {
			if reterr == nil {
				reterr = err
			}
			pkglog.FromContextOrDefault(ctx).Error(err, "patch failed")
		}
	}()

	if !obj.DeletionTimestamp.IsZero() {
		// Noop.
		return ctrl.Result{}, nil
	}

	return pkgerr.ResultFromError(r.ReconcileNormal(ctx, &obj))
}

const (
	conditionReasonFailed  = "Failed"
	conditionReasonBlocked = "Blocked"
)

// ReconcileNormal caches image metadata and, when requested, the image files.
func (r *Reconciler) ReconcileNormal(
	ctx context.Context,
	obj *vmopv1.VirtualMachineImageCache) (retErr error) {

	ctx = pkgctx.WithVCOpID(ctx, obj, "imageCache")

	// Fast Deploy could be enabled before the CRD added profileID. Repair
	// those objects first so the next reconcile sees the persisted locations.
	if cleanupEmptyProfileIDs(obj) {
		return nil
	}

	needsFiles := len(obj.Spec.Locations) > 0
	if !needsFiles {
		pkgcond.Delete(obj, vmopv1.VirtualMachineImageCacheConditionProviderReady)
		pkgcond.Delete(obj, vmopv1.VirtualMachineImageCacheConditionFilesReady)
	}
	defer func() {
		if retErr != nil {
			pkgcond.MarkError(obj, vmopv1.ReadyConditionType, conditionReasonFailed, retErr)
		} else {
			pkgcond.SetSummary(obj, pkgcond.WithStepCounter())
		}
	}()

	// Verify the item's ID.
	if obj.Spec.ProviderID == "" {
		return pkgerr.NoRequeueError{Message: "spec.providerID is empty"}
	}

	// Verify the item's version. Only library items are versioned.
	vmBacked := strings.HasPrefix(obj.Spec.ProviderID, "vm-")
	if !vmBacked && obj.Spec.ProviderVersion == "" {
		return pkgerr.NoRequeueError{Message: "spec.providerVersion is empty"}
	}

	logger := pkglog.FromContextOrDefault(ctx).WithValues(
		"providerID", obj.Spec.ProviderID,
		"providerVersion", obj.Spec.ProviderVersion)
	ctx = logr.NewContext(ctx, logger)

	c, err := r.VMProvider.VSphereClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to get vSphere client: %w", err)
	}

	var (
		library    clprov.Provider
		copyClient clsutil.CacheStorageURIsClient
		item       *clprov.CacheItem
	)
	if r.ClientsForItem != nil {
		library, copyClient = r.ClientsForItem(obj.Spec.ProviderID)
	}
	// VM-backed images skip both content library stages.
	if !vmBacked {
		if library == nil {
			library = clprov.NewProvider(ctx, c.RestClient())
		}
		item, err = r.reconcileHardware(ctx, library, obj)
	}
	markCondition(obj, vmopv1.VirtualMachineImageCacheConditionHardwareReady, err)
	isBlob := item != nil && item.IsBlob

	// OVF disks can be cached independently of the envelope only while the
	// library serves the requested version. Blob files require valid metadata.
	if err != nil && (item == nil || isBlob || errors.Is(err, clprov.ErrContentVersionMismatch)) {
		if needsFiles {
			const message = "waiting for the hardware stage to succeed"
			pkgcond.MarkFalse(obj, vmopv1.VirtualMachineImageCacheConditionProviderReady, conditionReasonBlocked, message)
			pkgcond.MarkFalse(obj, vmopv1.VirtualMachineImageCacheConditionFilesReady, conditionReasonBlocked, message)
		}
		return err
	}
	if !needsFiles {
		return nil
	}

	var syncErr error
	if item != nil {
		syncErr = item.Sync(ctx)
	}
	markCondition(obj, vmopv1.VirtualMachineImageCacheConditionProviderReady, syncErr)
	if syncErr != nil && isBlob {
		pkgcond.MarkFalse(obj, vmopv1.VirtualMachineImageCacheConditionFilesReady,
			conditionReasonBlocked, "waiting for the provider to sync")
		return syncErr
	}

	return r.reconcileFiles(ctx, c, obj, item, copyClient)
}

func markCondition(obj pkgcond.Setter, condition string, err error) {
	if err != nil {
		pkgcond.MarkError(obj, condition, conditionReasonFailed, err)
	} else {
		pkgcond.MarkTrue(obj, condition)
	}
}

// reconcileHardware publishes the metadata and its version together. Only
// advance status after the owned ConfigMap has been successfully persisted.
func (r *Reconciler) reconcileHardware(
	ctx context.Context,
	p clprov.Provider,
	obj *vmopv1.VirtualMachineImageCache) (*clprov.CacheItem, error) {

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: obj.Namespace,
			Name:      obj.Name,
		},
	}

	var item *clprov.CacheItem
	_, err := controllerutil.CreateOrPatch(ctx, r.Client, cm, func() error {
		if err := controllerutil.SetControllerReference(obj, cm, r.Scheme()); err != nil {
			return fmt.Errorf("failed to set hardware ConfigMap owner: %w", err)
		}
		var err error
		item, err = clprov.ResolveCacheItem(ctx, p, obj, cm.Data)
		if err != nil || item.HardwareCached {
			return err
		}
		if cm.Data == nil {
			cm.Data = make(map[string]string)
		}
		return item.WriteHardware(ctx, cm.Data)
	})
	if err != nil {
		return item, fmt.Errorf("failed to reconcile hardware ConfigMap %s: %w", cm.Name, err)
	}

	if item.IsBlob {
		obj.Status.OVF = nil
		obj.Status.Blob = &vmopv1.VirtualMachineImageCacheBlobStatus{
			ConfigMapName:   cm.Name,
			ProviderVersion: obj.Spec.ProviderVersion,
		}
	} else {
		obj.Status.Blob = nil
		obj.Status.OVF = &vmopv1.VirtualMachineImageCacheOVFStatus{
			ConfigMapName:   cm.Name,
			ProviderVersion: obj.Spec.ProviderVersion,
		}
	}
	return item, nil
}

func cleanupEmptyProfileIDs(
	obj *vmopv1.VirtualMachineImageCache) bool {

	var (
		oldSpecLocLen = len(obj.Spec.Locations)
		oldStatLocLen = len(obj.Status.Locations)
	)

	obj.Spec.Locations = slices.DeleteFunc(
		obj.Spec.Locations,
		func(e vmopv1.VirtualMachineImageCacheLocationSpec) bool {
			return e.ProfileID == ""
		})
	obj.Status.Locations = slices.DeleteFunc(
		obj.Status.Locations,
		func(e vmopv1.VirtualMachineImageCacheLocationStatus) bool {
			return e.ProfileID == ""
		})

	return oldSpecLocLen != len(obj.Spec.Locations) ||
		oldStatLocLen != len(obj.Status.Locations)
}

func (r *Reconciler) reconcileFiles(
	ctx context.Context,
	vcClient *client.Client,
	obj *vmopv1.VirtualMachineImageCache,
	item *clprov.CacheItem,
	copyClient clsutil.CacheStorageURIsClient) error {

	files, err := imagecache.ResolveFiles(ctx, vcClient, obj, item, copyClient)
	if err != nil {
		pkgcond.MarkError(obj, vmopv1.VirtualMachineImageCacheConditionFilesReady, conditionReasonFailed, err)
		// Always surface the failure on FilesReady. Only return the error,
		// and so requeue with backoff, for blob items and items whose
		// library lookup failed: their failures can clear on their own
		// (a lookup error, or a subscribed library that is still
		// syncing). Other failures are recorded on the condition but not
		// retried until something else triggers a reconcile, which is
		// how this stage behaved before blob caching was added.
		if item != nil && (item.IsBlob || item.LookupErr != nil) {
			return err
		}
		return nil
	}

	// Reuse each location's conditions to preserve transition times. Only
	// requested locations contribute to FilesReady.
	var copyErrs []error
	locations := make([]pkgcond.Getter, len(obj.Spec.Locations))
	for i, spec := range obj.Spec.Locations {
		status := locationStatus(obj, spec)
		locations[i] = status
		cached, err := files.CacheAt(ctx, r.Client, spec)
		if err == nil {
			status.Files = cached
		} else if item != nil && item.IsBlob {
			copyErrs = append(copyErrs, fmt.Errorf("failed to cache blob at %s/%s with profile %s: %w",
				spec.DatacenterID, spec.DatastoreID, spec.ProfileID, err))
		}
		markCondition(status, vmopv1.ReadyConditionType, err)
	}
	pkgcond.SetAggregate(obj, vmopv1.VirtualMachineImageCacheConditionFilesReady, locations, pkgcond.WithStepCounter())
	return errors.Join(copyErrs...)
}

func locationStatus(
	obj *vmopv1.VirtualMachineImageCache,
	spec vmopv1.VirtualMachineImageCacheLocationSpec) *vmopv1.VirtualMachineImageCacheLocationStatus {

	for i := range obj.Status.Locations {
		s := &obj.Status.Locations[i]
		if s.DatacenterID == spec.DatacenterID && s.DatastoreID == spec.DatastoreID && s.ProfileID == spec.ProfileID {
			return s
		}
	}
	obj.Status.Locations = append(obj.Status.Locations, vmopv1.VirtualMachineImageCacheLocationStatus{
		DatacenterID: spec.DatacenterID,
		DatastoreID:  spec.DatastoreID,
		ProfileID:    spec.ProfileID,
	})
	return &obj.Status.Locations[len(obj.Status.Locations)-1]
}
