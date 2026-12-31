// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/go-logr/logr"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	ctrlbuilder "sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	"sigs.k8s.io/controller-runtime/pkg/source"

	netopv1alpha1 "github.com/vmware-tanzu/net-operator-api/api/v1alpha1"
	vpcv1alpha1 "github.com/vmware-tanzu/nsx-operator/pkg/apis/vpc/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	byokv1 "github.com/vmware-tanzu/vm-operator/external/byok/api/v1alpha1"
	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"
	ncpv1alpha1 "github.com/vmware-tanzu/vm-operator/external/ncp/api/v1alpha1"
	cnsv1alpha1 "github.com/vmware-tanzu/vm-operator/external/vsphere-csi-driver/api/v1alpha1"
	vspherepolv1 "github.com/vmware-tanzu/vm-operator/external/vsphere-policy/api/v1alpha1"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	ctxop "github.com/vmware-tanzu/vm-operator/pkg/context/operation"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	"github.com/vmware-tanzu/vm-operator/pkg/lifecycle"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/patch"
	"github.com/vmware-tanzu/vm-operator/pkg/prober"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/record"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/cource"
	netsetutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/networksettings"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ovfcache"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig/bootoptions"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig/crypto"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig/diskpromo"
	vmconfextraconfig "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/extraconfig"
	vmconfnetworkextraconfig "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/networkextraconfig"
)

const (
	deprecatedFinalizerName = "virtualmachine.vmoperator.vmware.com"
	finalizerName           = "vmoperator.vmware.com/virtualmachine"
)

// SkipNameValidation is used for testing to allow multiple controllers with the
// same name since Controller-Runtime has a global singleton registry to
// prevent controllers with the same name, even if attached to different
// managers.
var SkipNameValidation *bool

// AddToManager adds this package's controller to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr manager.Manager) error {
	var (
		controlledType     = &vmopv1.VirtualMachine{}
		controlledTypeName = reflect.TypeOf(controlledType).Elem().Name()

		controllerNameShort = fmt.Sprintf("%s-controller", strings.ToLower(controlledTypeName))
	)

	// Set up field index for VirtualMachine by ClaimName to efficiently query VMs
	// referencing a PVC. This index is also used by the batch controller.
	if err := kubeutil.IndexVMSpecVolumesPVCs(ctx, mgr); err != nil {
		return err
	}

	proberManager, err := prober.AddToManager(ctx, mgr, ctx.VMProvider)
	if err != nil {
		return err
	}

	// Index PersistentVolumeClaims by any VirtualMachine OwnerReference's
	// UID so ReconcileDelete can efficiently find the PVCs owned by a VM
	// being deleted.
	if err := kubeutil.IndexPVCByVMOwnerRef(ctx, mgr); err != nil {
		return err
	}

	r := NewReconciler(
		ctx,
		mgr.GetClient(),
		mgr.GetAPIReader(),
		ctrl.Log.WithName("controllers").WithName(controlledTypeName),
		record.New(mgr.GetEventRecorder(controllerNameShort)),
		ctx.VMProvider,
		proberManager)

	builder := ctrl.NewControllerManagedBy(mgr).
		Named(strings.ToLower(controlledTypeName)).
		WithOptions(controller.Options{
			MaxConcurrentReconciles: ctx.GetMaxConcurrentReconciles(controllerNameShort, ctx.MaxConcurrentReconciles),
			SkipNameValidation:      SkipNameValidation,
			LogConstructor:          pkglog.ControllerLogConstructor(controllerNameShort, controlledType, mgr.GetScheme()),
		})

	// Watch VirtualMachines.
	builder = builder.Watches(
		controlledType,
		&kubeutil.EnqueueRequestForObject{
			Logger:      ctrl.Log.WithName("vmqueue"),
			GetPriority: kubeutil.GetVirtualMachineReconcilePriority,
		})

	builder = builder.Watches(&vmopv1.VirtualMachineClass{},
		handler.EnqueueRequestsFromMapFunc(classToVMMapperFn(ctx, r.Client)))

	if pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey {
		builder = builder.Watches(
			&byokv1.EncryptionClass{},
			handler.EnqueueRequestsFromMapFunc(
				vmopv1util.EncryptionClassToVirtualMachineMapper(ctx, r.Client),
			))
	}

	if pkgcfg.FromContext(ctx).AsyncSignalEnabled {
		builder = builder.WatchesRawSource(source.Channel(
			cource.FromContextWithBuffer(ctx, "VirtualMachine", 100),
			&kubeutil.EnqueueRequestForObject{
				Logger:      ctrl.Log.WithName("asyncvmqueue"),
				GetPriority: kubeutil.GetVirtualMachineReconcilePriority,
			}))
	}

	if pkgcfg.FromContext(ctx).Features.FastDeploy {
		builder = builder.Watches(
			&vmopv1.VirtualMachineImageCache{},
			handler.EnqueueRequestsFromMapFunc(
				vmopv1util.VirtualMachineImageCacheToItemMapper(
					ctx,
					r.Logger.WithName("VirtualMachineImageCacheToItemMapper"),
					r.Client,
					vmopv1.GroupVersion,
					controlledTypeName,
				),
			),
		)
	}

	// Watch CnsRegisterVolume resources to trigger VM reconciliation
	// when all unmanaged disks are being converted to PVCs.
	if pkgcfg.FromContext(ctx).Features.AllDisksArePVCs {
		builder = builder.Watches(
			&cnsv1alpha1.CnsRegisterVolume{},
			handler.EnqueueRequestsFromMapFunc(
				vmopv1util.CnsRegisterVolumeToVirtualMachineMapper(ctx, r.Client),
			))
	}

	// Watch VirtualMachineSnapshot resources to trigger VM reconciliation
	// when snapshots are created or updated.
	// We could also use the owner reference to queue the request, but on
	// the off chance that the owner ref has not been set, use a custom mapper.
	if pkgcfg.FromContext(ctx).Features.VMSnapshots {
		builder = builder.Watches(
			&vmopv1.VirtualMachineSnapshot{},
			handler.EnqueueRequestsFromMapFunc(
				vmopv1util.SnapshotToVMMapperFn(
					ctx,
					r.Logger.WithName("SnapshotToVMMapper"),
				),
			),
		)
	}

	// Watch VirtualMachineGroup resources to trigger VMs reconciliation when
	// their groups are created or updated (e.g. placement results).
	if pkgcfg.FromContext(ctx).Features.VMGroups {
		builder = builder.Watches(
			&vmopv1.VirtualMachineGroup{},
			handler.EnqueueRequestsFromMapFunc(
				vmopv1util.GroupToMembersMapperFn(
					ctx, r.Client, "VirtualMachine",
				),
			),
		)
	}

	if pkgcfg.FromContext(ctx).Features.VSpherePolicies {
		builder = builder.Watches(
			&vspherepolv1.PolicyEvaluation{},
			handler.EnqueueRequestForOwner(
				mgr.GetScheme(),
				mgr.GetRESTMapper(),
				&vmopv1.VirtualMachine{}),
		)
	}

	var networkInterfaceHandler handler.EventHandler
	if pkgcfg.FromContext(ctx).Features.BringYourOwnNetworkInterface {
		if err := kubeutil.IndexVMExternalNetworkInterfaces(ctx, mgr); err != nil {
			return err
		}

		// Setup watches for the network interface CR types supported on this
		// cluster. A VM may reference an external network interface CR it does
		// not own, so map those to the VMs that reference them.
		networkInterfaceHandler = handler.EnqueueRequestsFromMapFunc(
			kubeutil.NetworkInterfaceToVMMapper(r.Client))
	} else {
		networkInterfaceHandler = handler.EnqueueRequestForOwner(
			mgr.GetScheme(),
			mgr.GetRESTMapper(),
			&vmopv1.VirtualMachine{})
	}

	if pkgcfg.FromContext(ctx).Features.TaggingAPI {
		if err := kubeutil.RegisterVMTagsIndexes(ctx, mgr.GetFieldIndexer()); err != nil {
			return fmt.Errorf("failed to register VM Tag field indexes: %w", err)
		}
		if virtualmachine.AffinityStatusEnabled(ctx) {
			if err := kubeutil.RegisterTagPolicyIDIndex(ctx, mgr.GetFieldIndexer()); err != nil {
				return fmt.Errorf("failed to register Tag policy ID field index: %w", err)
			}
		}
		builder = builder.Watches(
			&vspherepolv1.Tag{},
			handler.EnqueueRequestsFromMapFunc(
				kubeutil.TagToVirtualMachineMapper(ctx, r.Client)),
			ctrlbuilder.WithPredicates(kubeutil.TagFanOutPredicate(ctx)),
		)
	}

	if pkgcfg.FromContext(ctx).Features.LifecycleHooks {
		builder = builder.Watches(
			&lifecyclev1.LifecycleState{},
			handler.EnqueueRequestForOwner(
				mgr.GetScheme(),
				mgr.GetRESTMapper(),
				&vmopv1.VirtualMachine{}),
			ctrlbuilder.WithPredicates(lifecycle.StatusChangedPredicate{}),
		)
	}

	// Setup watches for the network interface CR types supported on this cluster.
	for _, providerType := range netsetutil.GetClusterSupportedProviderTypesFromConfig(ctx) {
		switch providerType {
		case pkgcfg.NetworkProviderTypeVDS:
			builder = builder.Watches(
				&netopv1alpha1.NetworkInterface{},
				networkInterfaceHandler,
			)

		case pkgcfg.NetworkProviderTypeNSXT:
			builder = builder.Watches(
				&ncpv1alpha1.VirtualNetworkInterface{},
				networkInterfaceHandler,
			)

		case pkgcfg.NetworkProviderTypeVPC:
			builder = builder.Watches(
				&vpcv1alpha1.SubnetPort{},
				networkInterfaceHandler,
			)

		case pkgcfg.NetworkProviderTypeNamed:
			// The named network provider has no network interface CR to watch.
		}
	}

	builder = builder.WatchesRawSource(source.Kind(
		mgr.GetCache(),
		&corev1.PersistentVolumeClaim{},
		handler.TypedEnqueueRequestsFromMapFunc(
			vmopv1util.PVCToVirtualMachineVolumeClaimNameMapper(ctx, r.Client),
		),
	))

	// Watch CnsNodeVMBatchAttachment in order to account for the volume
	// registration race outlined/fixed in
	// https://github.com/vmware-tanzu/vm-operator/pull/1572.
	if pkgcfg.FromContext(ctx).Features.VMSharedDisks {
		builder = builder.Watches(
			&cnsv1alpha1.CnsNodeVMBatchAttachment{},
			handler.EnqueueRequestsFromMapFunc(
				vmopv1util.CnsNodeVMBatchAttachmentToVirtualMachineMapper(ctx),
			),
		)
	}

	return builder.Complete(r)
}

// classToVMMapperFn returns a mapper function that can be used to queue reconcile request
// for the VirtualMachines in response to an event on the VirtualMachineClass resource when
// WCP_Namespaced_VM_Class FSS is enabled.
func classToVMMapperFn(
	ctx *pkgctx.ControllerManagerContext,
	c client.Client) func(_ context.Context, o client.Object) []reconcile.Request {

	// For a given VirtualMachineClass, return reconcile requests
	// for those VirtualMachines with corresponding VirtualMachinesClasses referenced
	return func(_ context.Context, o client.Object) []reconcile.Request {
		class := o.(*vmopv1.VirtualMachineClass)
		logger := ctx.Logger.WithValues("name", class.Name, "namespace", class.Namespace)

		logger.V(4).Info("Reconciling all VMs referencing a VM class because of a VirtualMachineClass watch")

		// Find all VM resources that reference this VM Class.
		// TODO: May need an index or to use pagination.
		vmList := &vmopv1.VirtualMachineList{}
		if err := c.List(ctx, vmList, client.InNamespace(class.Namespace)); err != nil {
			logger.Error(err, "Failed to list VirtualMachines for reconciliation due to VirtualMachineClass watch")
			return nil
		}

		// Populate reconcile requests for VMs that reference this VM Class.
		var reconcileRequests []reconcile.Request
		for _, vm := range vmList.Items {
			if vm.Spec.ClassName == class.Name {
				// TODO: We could be smarter here on what VMs actually need to be reconciled.
				key := client.ObjectKey{Namespace: vm.Namespace, Name: vm.Name}
				reconcileRequests = append(reconcileRequests, reconcile.Request{NamespacedName: key})
			}
		}

		if len(reconcileRequests) > 0 {
			logger.V(4).Info("Returning VM reconcile requests due to VirtualMachineClass watch", "requests", reconcileRequests)
		}
		return reconcileRequests
	}
}

func NewReconciler(
	ctx context.Context,
	client client.Client,
	apiReader client.Reader,
	logger logr.Logger,
	recorder record.Recorder,
	vmProvider providers.VirtualMachineProviderInterface,
	prober prober.Manager) *Reconciler {

	return &Reconciler{
		Context:    ctx,
		Client:     client,
		APIReader:  apiReader,
		Logger:     logger,
		Recorder:   &vmRecorderWrapper{Recorder: recorder},
		VMProvider: vmProvider,
		Prober:     prober,

		affinityBackoff: workqueue.NewTypedItemExponentialFailureRateLimiter[types.NamespacedName](
			1, affinityRetryMaxMultiplier),
	}
}

// vmRecorderWrapper wraps the Recorder to emit NoRequeueErrors as pending
// instead of failures during create.
type vmRecorderWrapper struct {
	record.Recorder
}

func (v *vmRecorderWrapper) EmitEvent(object runtime.Object, opName string, err error, ignoreSuccess bool) {
	if opName == "Create" {
		if _, ok := errors.AsType[pkgerr.NoRequeueError](err); ok {
			v.Warn(object, opName+"Pending", err.Error())
			return
		}
	}

	v.Recorder.EmitEvent(object, opName, err, ignoreSuccess)
}

// Reconciler reconciles a VirtualMachine object.
type Reconciler struct {
	client.Client
	Context    context.Context
	Logger     logr.Logger
	Recorder   record.Recorder
	VMProvider providers.VirtualMachineProviderInterface
	Prober     prober.Manager

	// APIReader reads directly from the API server, bypassing the cache. It
	// is used sparingly, to confirm state before acting on a cached read that
	// may be stale.
	APIReader client.Reader

	// affinityBackoff tracks, per VM, the number of consecutive reconciles
	// that were requeued because the affinity status could not be resolved.
	// It is used only to compute the requeue delay and is not wired into the
	// controller's work queue. Its "delays" are unitless multipliers (1ns is
	// 1x); the real delay is the multiplier times the configured base delay.
	affinityBackoff workqueue.TypedRateLimiter[types.NamespacedName]
}

const (
	// affinityRetryMaxMultiplier caps the affinity retry delay at this many
	// times AffinityStatusPendingRequeueDelay.
	affinityRetryMaxMultiplier = 16
)

// affinityRetryDelay records the outcome of the reconcile for the VM and
// returns the backoff delay to use when an affinity status retry is needed.
// The delay doubles with each consecutive retry, up to
// affinityRetryMaxMultiplier times the base delay. It returns zero and
// resets the backoff when no retry is needed.
func (r *Reconciler) affinityRetryDelay(
	ctx *pkgctx.VirtualMachineContext) time.Duration {

	key := client.ObjectKeyFromObject(ctx.VM)

	if !virtualmachine.IsAffinityStatusRetry(ctx) {
		r.affinityBackoff.Forget(key)
		return 0
	}

	// When returns 1, 2, 4, 8, 16, 16, ... as a Duration of that many
	// nanoseconds, which is used here as a multiplier.
	multiplier := r.affinityBackoff.When(key)

	return time.Duration(multiplier.Nanoseconds()) *
		pkgcfg.FromContext(ctx).AffinityStatusPendingRequeueDelay
}

// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachines,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachines/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineclasses,verbs=get;list
// +kubebuilder:rbac:groups=vmware.com,resources=virtualnetworkinterfaces;virtualnetworkinterfaces/status,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=netoperator.vmware.com,resources=networkinterfaces,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=storage.k8s.io,resources=storageclasses,verbs=get;list;watch
// +kubebuilder:rbac:groups=cns.vmware.com,resources=storagepolicyquotas,verbs=get;list;watch
// +kubebuilder:rbac:groups=crd.nsx.vmware.com,resources=subnetports,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=crd.nsx.vmware.com,resources=subnetports/status,verbs=get;update;patch
// +kubebuilder:rbac:groups="",resources=configmaps,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="events.k8s.io",resources=events,verbs=create;update;patch
// +kubebuilder:rbac:groups="",resources=resourcequotas;namespaces,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=persistentvolumes,verbs=get;list;watch
// +kubebuilder:rbac:groups=encryption.vmware.com,resources=encryptionclasses,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=persistentvolumeclaims,verbs=get;list;patch
// +kubebuilder:rbac:groups=vsphere.policy.vmware.com,resources=tags,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=lifecycle.vcfa.vmware.com,resources=lifecyclestates,verbs=get;list;watch;create;patch;delete
// +kubebuilder:rbac:groups=lifecycle.vcfa.vmware.com,resources=lifecyclesubscribedstages,verbs=get;list;watch

// Reconcile the object.
func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (_ ctrl.Result, reterr error) {
	ctx = pkgcfg.JoinContext(ctx, r.Context)
	ctx = cource.JoinContext(ctx, r.Context)
	ctx = vmconfig.WithContext(ctx)

	if pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey {
		ctx = vmconfig.Register(ctx, crypto.New())
	}

	if pkgcfg.FromContext(ctx).Features.FastDeploy {
		ctx = vmconfig.Register(ctx, diskpromo.New())
	}
	ctx = vmconfig.Register(ctx, bootoptions.New())

	if pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		ctx = vmconfig.Register(ctx, vmconfextraconfig.New())
		ctx = vmconfig.Register(ctx, vmconfnetworkextraconfig.New())
	}

	ctx = ctxop.WithContext(ctx)
	ctx = virtualmachine.WithAffinityStatusRetryContext(ctx)
	ctx = ovfcache.JoinContext(ctx, r.Context)
	ctx = record.WithContext(ctx, r.Recorder)

	vm := &vmopv1.VirtualMachine{}
	if err := r.Get(ctx, req.NamespacedName, vm); err != nil {
		if apierrors.IsNotFound(err) {
			// The VM is gone, so drop any retry state that was left behind.
			r.affinityBackoff.Forget(req.NamespacedName)
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	logger := pkglog.FromContextOrDefault(ctx)

	if pkgcfg.FromContext(ctx).Features.FastDeploy {

		// Check to see if the VM's annotations specify a fast-deploy mode.
		mode := vm.Annotations[pkgconst.FastDeployAnnotationKey]

		if mode == "" {
			// If the VM's annotation does not specify a fast-deploy mode then
			// get the mode from the global config.
			mode = pkgcfg.FromContext(ctx).FastDeployMode
		}

		reason := "unsupported mode"
		if !pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey {
			// The VM's storage policy comes from spec.volumeAttributesClassName
			// when the VM is under a VolumeAttributesClass, otherwise from
			// spec.storageClass.
			isEncStorPolicy, profileID, err := kubeutil.IsEncryptedStoragePolicyForVM(
				ctx, r.Client, vm)
			if err != nil {
				logger.Error(err,
					"Failed to check if the storage policy of the VM is encrypted",
					"profileID", profileID)
				return ctrl.Result{}, err
			}
			if isEncStorPolicy {
				mode = ""
				reason = "encrypted storage class sans byok"
				if kubeutil.IsVMUnderVAC(ctx, vm) {
					reason = "encrypted volume attributes class sans byok"
				}
			}
		}

		if mode != "" {
			if pkgcfg.FromContext(ctx).Features.InstanceStorage && vmopv1util.IsInstanceStoragePresent(vm) {
				mode = ""
				reason = "instance storage present"
			}
		}

		switch strings.ToLower(mode) {
		case pkgconst.FastDeployModeDirect, pkgconst.FastDeployModeLinked:
			logger.V(4).Info("Using fast-deploy for this VM", "mode", mode)
		default:
			// Create a copy of the config where the Fast Deploy feature is
			// disabled for this call-stack.
			cfg := pkgcfg.FromContext(ctx)
			cfg.Features.FastDeploy = false
			ctx = pkgcfg.WithContext(ctx, cfg)
			logger.Info(
				"Disabled fast-deploy for this VM",
				"mode", mode, "reason", reason)
		}
	}

	// Update the type of placement logic based on whether or not the VM is a
	// Kubernetes node and the WorkloadDomainIsolation capability.
	ctx = vmopv1util.GetContextWithWorkloadDomainIsolation(ctx, vm)
	if !pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation {
		logger.Info("Disabled WorkloadDomainIsolation capability for this VM")
	}

	vmCtx := &pkgctx.VirtualMachineContext{
		Context: ctx,
		Logger:  logger,
		VM:      vm,
	}

	patchHelper, err := patch.NewHelper(vm, r.Client)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("failed to init patch helper for %s: %w", vmCtx, err)
	}

	defer func() {
		vmopv1util.SyncStorageUsageForVM(ctx, vm)
		if err := patchHelper.Patch(ctx, vm, patch.WithStatusOptimisticLock{}); err != nil {
			if reterr == nil {
				reterr = err
			}
			vmCtx.Logger.Error(err, "patch failed")
		}
	}()

	if !vm.DeletionTimestamp.IsZero() {
		r.affinityBackoff.Forget(client.ObjectKeyFromObject(vm))
		return pkgerr.ResultFromError(r.ReconcileDelete(vmCtx))
	}

	err = r.ReconcileNormal(vmCtx)

	// Update the affinity retry state on every outcome so that a reconcile
	// that fails before the affinity status is resolved does not leave a
	// stale counter behind.
	affinityRetryDelay := r.affinityRetryDelay(vmCtx)

	if err != nil && !ignoredCreateErr(err) {
		return pkgerr.ResultFromError(err)
	}

	// Requeue after N amount of time according to the state of the VM.
	return ctrl.Result{
		RequeueAfter: requeueDelay(vmCtx, err, affinityRetryDelay),
	}, nil
}

// Determine if we should request a non-zero requeue delay in order to trigger a
// non-rate limited reconcile at some point in the future.
//
// When async signal is disabled, this is used to trigger a specific reconcile
// to discovery the VM IP address rather than relying on the resync period to
// do.
//
// TODO
// It would be much preferable to determine that a non-error resync is required
// at the source of the determination that the VM IP is not available rather
// than up here in the reconcile loop. However, in the interest of time, we are
// making this determination here and will have to refactor at some later date.
func requeueDelay(
	ctx *pkgctx.VirtualMachineContext,
	err error,
	affinityRetryDelay time.Duration) time.Duration {

	// Do not requeue if the VMI cache object is not ready. Instead allow the
	// watcher to trigger the reconcile when the cache object is updated.
	if ctx.VM.Labels[pkgconst.VMICacheLabelKey] != "" {
		return 0
	}

	// If there were too many concurrent create operations or if the VM is in
	// Creating phase, the reconciler has run out of threads or goroutines to
	// Create VMs on the provider. Do not queue immediately to avoid exponential
	// backoff.
	if ignoredCreateErr(err) ||
		!pkgcond.IsTrue(ctx.VM, vmopv1.VirtualMachineConditionCreated) {

		return pkgcfg.FromContext(ctx).CreateVMRequeueDelay
	}

	// Requeue when an error prevented the affinity status from being fully
	// resolved. No watch event is guaranteed to follow such an error.
	// The delay backs off exponentially across consecutive retries.
	affinityRetry := affinityRetryDelay > 0

	// Otherwise, do not requeue for the IP address or a Pending affinity
	// policy if async signal is enabled. The property collector reports the
	// VM's computePolicies changes and the Tag watch covers the Kubernetes
	// side.
	if pkgcfg.FromContext(ctx).AsyncSignalEnabled {
		if affinityRetry {
			return affinityRetryDelay
		}
		return 0
	}

	// Without the watcher, also requeue while an affinity policy is Pending.
	var pendingDelay time.Duration
	if affinityRetry {
		pendingDelay = affinityRetryDelay
	} else if hasPendingAffinityPolicyStatus(ctx) {
		pendingDelay = pkgcfg.FromContext(ctx).AffinityStatusPendingRequeueDelay
	}

	if ctx.VM.Status.PowerState == vmopv1.VirtualMachinePowerStateOn {
		networkSpec := ctx.VM.Spec.Network
		if networkSpec != nil && !networkSpec.Disabled {
			networkStatus := ctx.VM.Status.Network
			if networkStatus == nil || (networkStatus.PrimaryIP4 == "" && networkStatus.PrimaryIP6 == "") {
				ipDelay := pkgcfg.FromContext(ctx).PoweredOnVMHasIPRequeueDelay
				if pendingDelay > 0 && pendingDelay < ipDelay {
					return pendingDelay
				}
				return ipDelay
			}
		}
	}

	return pendingDelay
}

// hasPendingAffinityPolicyStatus returns true when the affinity status feature is
// enabled and any status.affinity entry is Pending.
func hasPendingAffinityPolicyStatus(ctx *pkgctx.VirtualMachineContext) bool {
	if !virtualmachine.AffinityStatusEnabled(ctx) || ctx.VM.Status.Affinity == nil {
		return false
	}
	return slices.ContainsFunc(
		ctx.VM.Status.Affinity.Policies,
		func(p vmopv1.VirtualMachineAffinityPolicyStatus) bool {
			return p.Compliance == vmopv1.VirtualMachineAffinityCompliancePending
		})
}

func (r *Reconciler) ReconcileDelete(ctx *pkgctx.VirtualMachineContext) (reterr error) {
	ctx.Logger.Info("Reconciling VirtualMachine Deletion")

	skipDelete := false
	for k, v := range ctx.VM.Annotations {
		switch {
		case k == vmopv1.PauseAnnotation,
			strings.HasPrefix(k, vmopv1.CheckAnnotationDelete+"/"):

			skipDelete = true
			ctx.Logger.Info(
				"Skipping delete due to annotation",
				"annotationKey", k, "annotationValue", v)
		}
	}
	if skipDelete {
		return nil
	}

	if controllerutil.ContainsFinalizer(ctx.VM, finalizerName) ||
		controllerutil.ContainsFinalizer(ctx.VM, deprecatedFinalizerName) {

		// hooksBlocked is set while the Delete or ResourceDelete stage is held
		// on hooks. A held delete is neither a success nor a failure, so no
		// Delete event is emitted until the VM is actually gone or fails.
		//
		// deleteReleased is set when the Delete stage was just released and
		// the vSphere VM destroyed. The pass then ends early, before the
		// ResourceDelete stage, with a requeue, so the Delete stage condition
		// is persisted. That requeue is not a failure and not yet the end of
		// the delete, so no Delete event is emitted until the pass that
		// finishes it.
		hooksBlocked := false
		deleteReleased := false

		_, skip := ctx.VM.Annotations[pkgconst.SkipDeletePlatformResourceKey]
		if skip {
			ctx.Logger.Info("Skipping deletion of underlying VM",
				"reason", pkgconst.SkipDeletePlatformResourceKey,
				"managedObjectID", ctx.VM.Status.UniqueID,
				"biosUUID", ctx.VM.Status.BiosUUID,
				"instanceUUID", ctx.VM.Status.InstanceUUID)

			// Clean up all VM Operator modifications from the vCenter VM
			// before removing the finalizer. This ensures the VM is left in
			// a clean state without any ExtraConfig keys or ManagedBy fields.
			// TODO: we should also remove any tags added to the VM for
			// affinity / anti-affinity or policy evaluations.
			if err := r.VMProvider.CleanupVirtualMachine(ctx, ctx.VM); err != nil {
				return fmt.Errorf("failed to cleanup VM Operator modifications: %w", err)
			}

			ctx.Logger.V(4).Info("Successfully sanitized vCenter VM before unregistering")
		} else {
			defer func() {
				if !hooksBlocked && !deleteReleased {
					r.Recorder.EmitEvent(ctx.VM, "Delete", reterr, false)
				}
			}()

			if err := r.VMProvider.DeleteVirtualMachine(ctx, ctx.VM); err != nil {
				if !errors.Is(err, vsphere.ErrDelete) {
					hooksBlocked = lifecycle.IsHooksBlocked(err)
					return err
				}
				deleteReleased = true
			}
		}

		// Remove this VM's OwnerRef from any PVC that is no longer attached
		// to it. Without this, Kubernetes garbage collection would delete
		// every PVC still OwnerRef'd to the VM once the finalizer below is
		// removed, even PVCs whose disks were detached from the VM prior to
		// deletion. This runs regardless of whether the underlying vCenter
		// VM was deleted or merely unregistered above, since the Kubernetes
		// cascade-delete risk exists either way.
		if err := kubeutil.RemoveStaleVMOwnerRefFromPVCs(ctx, r.Client, ctx.VM); err != nil {
			return fmt.Errorf("failed to remove stale pvc owner refs: %w", err)
		}

		// The Delete stage was just released. Stop before ResourceDelete so the
		// deferred patch persists LifecycleHookReady=True/DeleteStage; the
		// ResourceDelete stage would otherwise overwrite it in this same pass.
		// The next pass finds no vSphere VM and evaluates ResourceDelete.
		if deleteReleased {
			return pkgerr.RequeueError{}
		}

		// Hold the VM finalizers until the ResourceDelete stage hooks resolve.
		// This runs only after Delete has resolved and everything above has
		// succeeded. Blocked keeps the finalizers and returns nil; the
		// LifecycleState watch reconciles the VM again when HooksReady flips.
		state, err := lifecycle.GetOrCreateLifecycleState(ctx, r.Client, ctx.VM)
		if err != nil {
			lifecycle.MarkUnknown(ctx.VM, lifecycle.StageResourceDelete, err)
			return err
		}
		result, err := lifecycle.ReconcileStage(
			ctx, r.Client, ctx.VM, state, lifecycle.StageResourceDelete)
		if err != nil {
			lifecycle.MarkUnknown(ctx.VM, lifecycle.StageResourceDelete, err)
			return err
		}
		if !result.Proceed {
			hooksBlocked = true
			return nil
		}

		// Release the LifecycleState only after everything above has
		// succeeded. Pass the state ReconcileStage just wrote, which already
		// dropped VM Operator's finalizer in the same write as the resume; a
		// separate read would be stale and conflict with it. With no hooked
		// stage the state is nil and the existing object is read instead. With
		// the capability off nothing is read or written.
		if err := lifecycle.ReleaseLifecycleState(
			ctx, r.Client, ctx.VM, state); err != nil {

			return err
		}

		controllerutil.RemoveFinalizer(ctx.VM, finalizerName)
		controllerutil.RemoveFinalizer(ctx.VM, deprecatedFinalizerName)
	}

	// BMV: Shouldn't this be in the ContainsFinalizer block?
	r.Prober.RemoveFromProberManager(ctx.VM)

	ctx.Logger.Info("Finished Reconciling VirtualMachine Deletion")
	return nil
}

// ReconcileNormal processes a level trigger for this VM: create if it doesn't exist otherwise update the existing VM.
func (r *Reconciler) ReconcileNormal(ctx *pkgctx.VirtualMachineContext) (reterr error) {
	// Return early if the VM reconciliation is paused.
	if _, exists := ctx.VM.Annotations[vmopv1.PauseAnnotation]; exists {
		ctx.Logger.Info("Skipping reconciliation since VirtualMachine contains the pause annotation")
		return nil
	}

	if !controllerutil.ContainsFinalizer(ctx.VM, finalizerName) {
		// If the object has the deprecated finalizer, remove it.
		if updated := controllerutil.RemoveFinalizer(ctx.VM, deprecatedFinalizerName); updated {
			ctx.Logger.V(5).Info("Removed deprecated finalizer", "finalizerName", deprecatedFinalizerName)
		}

		// The finalizer must be present before proceeding in order to ensure that the VM will
		// be cleaned up. Return immediately after here to let the patcher helper update the
		// object, and then we'll proceed on the next reconciliation.
		controllerutil.AddFinalizer(ctx.VM, finalizerName)
		return nil
	}

	ctx.Logger.Info("Reconciling VirtualMachine")

	// Adopt a Lifecycle Operator-created LifecycleState by adding our
	// finalizer now, not at a checkpoint: namespace deletion removes objects
	// without it before the Delete hooks can run.
	_, err := lifecycle.GetOrCreateLifecycleState(ctx, r.Client, ctx.VM)
	if err != nil {
		return err
	}

	defer func() {
		l := ctx.Logger
		if pkgerr.IsNoRequeueError(reterr) {
			l = l.WithValues("noRequeueReason", reterr.Error())
		}
		l.Info("Finished Reconciling VirtualMachine")
	}()

	if pkgcfg.FromContext(ctx).Features.FastDeploy {
		// Do not proceed unless the VMI cache this VM needs is ready.
		ready, err := r.isVMICacheReady(ctx)
		if err != nil {
			// The readiness could not be determined, so retry with backoff
			// rather than wait for a cache update that may never come.
			return err
		}
		if !ready {
			return pkgerr.NoRequeueError{Message: "disk image cache is not ready"}
		}
	}

	var chanErr <-chan error

	if pkgcfg.FromContext(ctx).AsyncSignalEnabled &&
		pkgcfg.FromContext(ctx).AsyncCreateEnabled {
		//
		// Non-blocking create
		//
		chanErr, err = r.VMProvider.CreateOrUpdateVirtualMachineAsync(ctx, ctx.VM)
	} else {
		//
		// Blocking create
		//
		err = r.VMProvider.CreateOrUpdateVirtualMachine(ctx, ctx.VM)
	}

	switch {
	case ctxop.IsCreate(ctx) && !ignoredCreateErr(err):

		if chanErr == nil {
			//
			// Blocking create
			//
			err = r.handleBlockingCreateErr(ctx, err)
		} else {
			//
			// Non-blocking create
			//
			if err != nil {
				// Failed before goroutine, such as when getting the pre-reqs
				// to do a create, i.e. createArgs.
				err = r.handleBlockingCreateErr(ctx, err)
			} else {
				go r.handleNonBlockingCreateErr(ctx.VM.DeepCopy(), chanErr)
			}
		}
	case ctxop.IsUpdate(ctx):

		r.Recorder.EmitEvent(
			ctx.VM, "Update", filterNoRequeueErr(err), false)

	case err != nil && !ignoredCreateErr(err):

		// Catch all event for neither create nor update op.
		r.Recorder.EmitEvent(
			ctx.VM, "ReconcileNormal", filterNoRequeueErr(err), true)
	}

	if !pkgcfg.FromContext(ctx).AsyncSignalEnabled {

		// Add the VM to the probe manager. This is idempotent.
		r.Prober.AddToProberManager(ctx.VM)

	} else if p := ctx.VM.Spec.ReadinessProbe; p != nil && p.TCPSocket != nil {
		// TCP probes still use the probe manager.
		r.Prober.AddToProberManager(ctx.VM)
	} else {
		// Remove the probe in case it *was* a TCP probe but switched to one
		// of the other types.
		r.Prober.RemoveFromProberManager(ctx.VM)
	}

	return err
}

// ignoredCreateErr is written this way in order to illustrate coverage more
// accurately.
func ignoredCreateErr(err error) bool {
	if errors.Is(err, providers.ErrReconcileInProgress) {
		return true
	}
	if errors.Is(err, providers.ErrTooManyCreates) {
		return true
	}
	return false
}

func (r *Reconciler) handleBlockingCreateErr(
	ctx *pkgctx.VirtualMachineContext, err error) error {

	if pkgcfg.FromContext(ctx).Features.FastDeploy {
		if pkgerr.WatchVMICacheIfNotReady(err, ctx.VM) {
			// If the cache is not yet ready then do not return an error,
			// but simultaneously, do not reflect a successful create. The
			// VM will be requeued once the cache object is ready.
			err = pkgerr.NoRequeueError{Message: "disk image cache is not ready"}
		}
	}

	r.Recorder.EmitEvent(ctx.VM, "Create", err, false)
	return err
}

func (r *Reconciler) handleNonBlockingCreateErr(
	obj *vmopv1.VirtualMachine, chanErr <-chan error) {

	// Emit event once channel is closed.
	failed := false
	for err := range chanErr {
		if err != nil &&
			!errors.Is(err, vsphere.ErrCreate) &&
			!pkgerr.IsNoRequeueError(err) {

			failed = true
			r.Recorder.EmitEvent(obj, "Create", err, false)
		}
	}
	if !failed {
		// If no error the channel is just closed.
		r.Recorder.EmitEvent(obj, "Create", nil, false)
	}
}

func (r *Reconciler) isVMICacheReady(ctx *pkgctx.VirtualMachineContext) (bool, error) {
	vmicName := ctx.VM.Labels[pkgconst.VMICacheLabelKey]
	if vmicName == "" {
		// The object is not waiting on a VMI cache object and can proceed.
		return true, nil
	}

	var (
		vmic    vmopv1.VirtualMachineImageCache
		vmicKey = client.ObjectKey{
			Namespace: pkgcfg.FromContext(ctx).PodNamespace,
			Name:      vmicName,
		}
	)

	if err := r.Client.Get(ctx, vmicKey, &vmic); err != nil {
		ctx.Logger.Error(
			err,
			"Skipping due to failure getting vmicache object")
		return false, nil
	}

	// Assert the image hardware is ready.
	if !pkgcond.IsTrue(
		vmic,
		vmopv1.VirtualMachineImageCacheConditionHardwareReady) {

		ctx.Logger.V(4).Info(
			"Skipping due to missing true condition",
			"conditionType", vmopv1.VirtualMachineImageCacheConditionHardwareReady)

		// The user cannot normally read the VMI cache object, so report why it
		// failed on the VM.
		if pkgcond.IsFalse(
			vmic,
			vmopv1.VirtualMachineImageCacheConditionHardwareReady) {

			pkgcond.MarkFalse(
				ctx.VM,
				vmopv1.VirtualMachineConditionImageCacheReady,
				"NotReady",
				"failed to get hardware: %s",
				pkgcond.GetMessage(
					vmic,
					vmopv1.VirtualMachineImageCacheConditionHardwareReady))
		}
		return false, nil
	}

	// Check and see if the VM is waiting on the disks yet.
	location := ctx.VM.Annotations[pkgconst.VMICacheLocationAnnotationKey]
	if location == "" {
		// Remove the label the VM that indicate it is waiting on the VMI cache
		// resource to be ready with the OVF.
		delete(ctx.VM.Labels, pkgconst.VMICacheLabelKey)

		return true, nil
	}

	// Find the matching location status.
	var locStatus *vmopv1.VirtualMachineImageCacheLocationStatus
	locParts := strings.Split(location, ",")
	switch len(locParts) {
	case 2:
		// An annotation value with only two parts was generated before we
		// included the storage profile ID in it. Remove the label and
		// annotation so the updated annotation value will get set.
		delete(ctx.VM.Labels, pkgconst.VMICacheLabelKey)
		delete(ctx.VM.Annotations, pkgconst.VMICacheLocationAnnotationKey)

		ctx.Logger.Info("Removing old VMIC annotation without profileID")
		return false, nil

	case 3:
		dcID, dsID, pID := locParts[0], locParts[1], locParts[2]
		for i := range vmic.Status.Locations {
			l := vmic.Status.Locations[i]
			if l.DatacenterID == dcID && l.DatastoreID == dsID && l.ProfileID == pID {
				locStatus = &l
				break
			}
		}

		if locStatus == nil && !vmicSpecHasLocation(vmic, dcID, dsID, pID) {
			// The cached copy may not include a location the provider just
			// added, so confirm against the API server before acting.
			inLiveSpec, err := r.liveVMICSpecHasLocation(
				ctx, vmicKey, dcID, dsID, pID)
			if err != nil {
				// Keep waiting on the location, but return the error so the
				// VM is retried. A location that is really missing would
				// never produce the cache update that wakes the VM.
				return false, err
			}

			if !inLiveSpec {
				// The location this VM is waiting on is not requested in
				// the VMI cache spec, so it would never become ready.
				// Remove the label and annotation, which also triggers the
				// next reconcile, so the provider adds the location again.
				delete(ctx.VM.Labels, pkgconst.VMICacheLabelKey)
				delete(ctx.VM.Annotations, pkgconst.VMICacheLocationAnnotationKey)

				ctx.Logger.Info(
					"VMIC location missing from spec",
					"vmicName", vmicName,
					"location", location)
				return false, nil
			}
		}
	}

	// Assert the cached disks are ready.
	if locStatus == nil || !pkgcond.IsTrue(
		locStatus,
		vmopv1.ReadyConditionType) {

		ctx.Logger.V(4).Info(
			"Skipping due to missing true condition",
			"conditionType", vmopv1.VirtualMachineImageCacheConditionFilesReady,
			"locationStatus", locStatus)
		return false, nil
	}

	// Remove the label and annotations from the VM that indicate it is waiting
	// on a VMI cache resource to be ready with the cached disks.
	delete(ctx.VM.Labels, pkgconst.VMICacheLabelKey)
	delete(ctx.VM.Annotations, pkgconst.VMICacheLocationAnnotationKey)

	return true, nil
}

// vmicSpecHasLocation returns true if the given VMI cache object's
// spec.locations includes the location identified by the given datacenter,
// datastore, and profile IDs.
func vmicSpecHasLocation(
	vmic vmopv1.VirtualMachineImageCache,
	dcID, dsID, pID string) bool {

	return slices.ContainsFunc(
		vmic.Spec.Locations,
		func(l vmopv1.VirtualMachineImageCacheLocationSpec) bool {
			return l.DatacenterID == dcID &&
				l.DatastoreID == dsID &&
				l.ProfileID == pID
		})
}

// liveVMICSpecHasLocation is like vmicSpecHasLocation, but reads the VMI cache
// object directly from the API server rather than from the cache. The provider
// adds a location to the object just before it labels the VM as waiting on it,
// so the cached copy may not include it yet. A location is only treated as
// missing once the live object confirms it, so an error is returned if the
// live read fails.
func (r *Reconciler) liveVMICSpecHasLocation(
	ctx *pkgctx.VirtualMachineContext,
	vmicKey client.ObjectKey,
	dcID, dsID, pID string) (bool, error) {

	var vmic vmopv1.VirtualMachineImageCache
	if err := r.APIReader.Get(ctx, vmicKey, &vmic); err != nil {
		return false, fmt.Errorf(
			"failed to get vmicache %q from the API server: %w",
			vmicKey.Name, err)
	}

	return vmicSpecHasLocation(vmic, dcID, dsID, pID), nil
}

func filterNoRequeueErr(err error) error {
	if pkgerr.IsNoRequeueError(err) {
		return nil
	}
	return err
}
