// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package storagepolicyquota

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/go-logr/logr"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	ctrlbuilder "sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	ctrlutil "sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	spqv1 "github.com/vmware-tanzu/vm-operator/external/storage-policy-quota/api/v1alpha3"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/record"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	spqutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/spq"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

// AddToManager adds this package's controller to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr manager.Manager) error {
	var (
		controlledType     = &spqv1.StoragePolicyQuota{}
		controlledTypeName = reflect.TypeOf(controlledType).Elem().Name()

		controllerNameShort = fmt.Sprintf("%s-controller", strings.ToLower(controlledTypeName))
	)

	r := NewReconciler(
		ctx,
		mgr.GetClient(),
		ctrl.Log.WithName("controllers").WithName(controlledTypeName),
		record.New(mgr.GetEventRecorder(controllerNameShort)),
		ctx.Namespace,
	)

	builder := ctrl.NewControllerManagedBy(mgr).
		For(controlledType).
		Watches(&admissionv1.ValidatingWebhookConfiguration{},
			handler.EnqueueRequestsFromMapFunc(
				spqutil.ValidatingWebhookConfigurationToStoragePolicyQuotaMapper(r.Client)),
			ctrlbuilder.WithPredicates(
				// The manager cache (pkg/manager) already restricts
				// ValidatingWebhookConfiguration list/watch to the single
				// VM Operator configuration by metadata.name, so the name
				// checks below are not needed with that cache. They are
				// kept so this controller stays correct when it is
				// constructed with a manager whose cache is not filtered,
				// as in tests. The mapper applies the same name check.
				predicate.Funcs{
					CreateFunc: func(e event.CreateEvent) bool {
						return e.Object.GetName() == pkgconst.ValidatingWebhookConfigurationName
					},
					UpdateFunc: func(e event.UpdateEvent) bool {
						return e.ObjectNew.GetName() == pkgconst.ValidatingWebhookConfigurationName
					},
					DeleteFunc:  func(event.DeleteEvent) bool { return false },
					GenericFunc: func(event.GenericEvent) bool { return false },
				},
				kubeutil.TypedResourceVersionChangedPredicate[client.Object]{},
			))

	if pkgcfg.FromContext(ctx).Features.StoragePolicyMutability {
		// A VolumeAttributesClass that is created after the quota needs its
		// own StoragePolicyUsage resources. Only creation matters: the
		// parameters of a VolumeAttributesClass, which is where the storage
		// policy ID comes from, are immutable, and the usage resources are
		// not removed when the class is deleted.
		builder = builder.Watches(&storagev1.VolumeAttributesClass{},
			handler.EnqueueRequestsFromMapFunc(
				spqutil.VolumeAttributesClassToStoragePolicyQuotaMapper(r.Client)),
			ctrlbuilder.WithPredicates(
				predicate.Funcs{
					CreateFunc:  func(event.CreateEvent) bool { return true },
					UpdateFunc:  func(event.UpdateEvent) bool { return false },
					DeleteFunc:  func(event.DeleteEvent) bool { return false },
					GenericFunc: func(event.GenericEvent) bool { return false },
				}))
	}

	return builder.
		WithOptions(controller.Options{
			MaxConcurrentReconciles: ctx.GetMaxConcurrentReconciles(controllerNameShort, 0),
			LogConstructor:          pkglog.ControllerLogConstructor(controllerNameShort, controlledType, mgr.GetScheme()),
		}).
		Complete(r)
}

// NewReconciler returns a reconciler for storage quotas.
func NewReconciler(
	ctx context.Context,
	client client.Client,
	logger logr.Logger,
	recorder record.Recorder,
	podNamespace string) *Reconciler {

	return &Reconciler{
		Context:      ctx,
		Client:       client,
		Logger:       logger,
		Recorder:     recorder,
		PodNamespace: podNamespace,
	}
}

// Reconciler reconciles a StoragePolicyQuota object.
type Reconciler struct {
	client.Client
	Context      context.Context
	Logger       logr.Logger
	Recorder     record.Recorder
	PodNamespace string
}

//
// Please note, the delete permissions are required on storagepolicyquotas
// because it is set as the ControllerOwnerReference for the created
// StoragePolicyUsage resource. If a controller owner reference does not have
// delete on the owner, then a 422 (unprocessable entity) is returned.
//

// +kubebuilder:rbac:groups=cns.vmware.com,resources=storagepolicyquotas,verbs=get;list;watch;update;patch;delete
// +kubebuilder:rbac:groups=cns.vmware.com,resources=storagepolicyquotas/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=cns.vmware.com,resources=storagepolicyusages,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=cns.vmware.com,resources=storagepolicyusages/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=admissionregistration.k8s.io,resources=validatingwebhookconfigurations,verbs=get;list;watch
// +kubebuilder:rbac:groups=storage.k8s.io,resources=storageclasses;volumeattributesclasses,verbs=get;list;watch

func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (_ ctrl.Result, reterr error) {
	ctx = pkgcfg.JoinContext(ctx, r.Context)

	var obj spqv1.StoragePolicyQuota
	if err := r.Get(ctx, req.NamespacedName, &obj); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	// Ensure the GVK for the object is synced back into the object since
	// the object's APIVersion and Kind fields may be used later.
	kubeutil.MustSyncGVKToObject(&obj, r.Scheme())

	if !obj.DeletionTimestamp.IsZero() {
		// No-op
		return ctrl.Result{}, nil
	}

	logger := pkglog.FromContextOrDefault(ctx)

	if err := r.ReconcileNormal(ctx, logger, &obj); err != nil {
		logger.Error(err, "Failed to ReconcileNormal StoragePolicyQuota")
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}

type resourceKindInfo struct {
	kind               string
	nameFunc           func(string) string
	quotaExtensionName string
	// Only create StoragePolicyUsage for enabled resource kinds.
	enabled bool
	// If yes, check if quotaExtensionName is correct, otherwise delete the
	// SPU.
	requireExtensionNameCheck bool
	// If yes, the StoragePolicyUsage is keyed by a VolumeAttributesClass
	// instead of a StorageClass, and the object name provided to nameFunc is
	// the name of the VolumeAttributesClass.
	vac bool
}

func (r *Reconciler) ReconcileNormal(
	ctx context.Context,
	logger logr.Logger,
	spq *spqv1.StoragePolicyQuota) error {

	caBundle, err := spqutil.GetWebhookCABundle(ctx, r.Client)
	if err != nil {
		return err
	}

	// Get the list of storage classes for the provided policy quota.
	objs, err := spqutil.GetStorageClassesForPolicyQuota(
		ctx,
		r.Client,
		spq)
	if err != nil {
		return err
	}

	// Create the StoragePolicyUsage resources for below kinds:
	// - VirtualMachine.
	// - VirtualMachineSnapshot.
	resourceKinds := []resourceKindInfo{
		{
			kind:               spqutil.VirtualMachineKind,
			nameFunc:           spqutil.StoragePolicyUsageNameForVM,
			quotaExtensionName: spqutil.StoragePolicyQuotaVMExtensionName,
			enabled:            true,
		},
		{
			kind:                      spqutil.VirtualMachineSnapshotKind,
			nameFunc:                  spqutil.StoragePolicyUsageNameForVMSnapshot,
			quotaExtensionName:        spqutil.StoragePolicyQuotaVMSnapshotExtensionName,
			enabled:                   pkgcfg.FromContext(ctx).Features.VMSnapshots,
			requireExtensionNameCheck: pkgcfg.FromContext(ctx).Features.VMSnapshots,
		},
	}

	scNames := make([]string, len(objs))
	for i := range objs {
		scNames[i] = objs[i].Name
	}

	errs := r.reconcileSPUs(
		ctx,
		logger,
		spq,
		caBundle,
		resourceKinds,
		scNames)

	// When the policy of a VM can come from a VolumeAttributesClass, also
	// create the StoragePolicyUsage resources that are keyed by each
	// VolumeAttributesClass backed by the quota's policy. These are created
	// only for VirtualMachines. The usage of VirtualMachineSnapshots is still
	// reported per StorageClass.
	if pkgcfg.FromContext(ctx).Features.StoragePolicyMutability {
		vacs, err := spqutil.GetVolumeAttributesClassesForPolicyQuota(
			ctx,
			r.Client,
			spq)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}

		vacNames := make([]string, len(vacs))
		for i := range vacs {
			vacNames[i] = vacs[i].Name
		}

		errs = append(errs, r.reconcileSPUs(
			ctx,
			logger,
			spq,
			caBundle,
			[]resourceKindInfo{
				{
					kind:               spqutil.VirtualMachineKind,
					nameFunc:           spqutil.StoragePolicyUsageNameForVMVAC,
					quotaExtensionName: spqutil.StoragePolicyQuotaVMExtensionName,
					enabled:            true,
					vac:                true,
				},
			},
			vacNames)...)
	}

	return errors.Join(errs...)
}

// reconcileSPUs creates or patches a StoragePolicyUsage for every combination
// of the provided resource kinds and object names. The object names are the
// names of StorageClasses, or the names of VolumeAttributesClasses for the
// resource kinds that are keyed by them. All failures are returned.
func (r *Reconciler) reconcileSPUs(
	ctx context.Context,
	logger logr.Logger,
	spq *spqv1.StoragePolicyQuota,
	caBundle []byte,
	resourceKinds []resourceKindInfo,
	objectNames []string) []error {

	var errs []error
	for _, objectName := range objectNames {
		for _, resourceKind := range resourceKinds {
			if !resourceKind.enabled {
				logger.V(4).Info("Skip creating storage policy usage for resource kind",
					"kind", resourceKind.kind)
				continue
			}

			// Handle Upgrade Workaround (Delete-Then-Create if name is wrong).
			// This should just be a one time thing during upgrade.
			if err := r.handleIncorrectSPUResourceExtensionName(
				ctx,
				spq.Namespace,
				resourceKind,
				objectName); err != nil {

				errs = append(errs, err)
				continue
			}

			// Create or Patch the SPU.
			if err := r.createOrPatchSPU(
				ctx,
				spq,
				resourceKind,
				objectName,
				caBundle); err != nil {

				errs = append(errs, err)
			}
		}
	}

	return errs
}

// handleIncorrectSPUResourceExtensionName checks for and deletes an SPU if its
// ResourceExtensionName is incorrect due to an upgrade scenario
// (workaround for immutability).
func (r *Reconciler) handleIncorrectSPUResourceExtensionName(
	ctx context.Context,
	namespace string,
	resourceKind resourceKindInfo,
	objectName string) error {

	if !resourceKind.requireExtensionNameCheck {
		return nil
	}

	spu := spqv1.StoragePolicyUsage{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: namespace,
			Name:      resourceKind.nameFunc(objectName),
		},
	}

	if err := r.Client.Get(
		ctx,
		client.ObjectKey{Namespace: spu.Namespace, Name: spu.Name},
		&spu); err != nil {

		if !apierrors.IsNotFound(err) {
			return fmt.Errorf("failed to fetch SPU %s: %w", spu.Name, err)
		}
		// SPU not found, nothing to delete.
		return nil
	}

	// Check if the current SPU has the wrong name (due to old VMOP version)
	if resourceKind.quotaExtensionName != spu.Spec.ResourceExtensionName {
		pkglog.FromContextOrDefault(ctx).Info(
			"SPU found with wrong quotaExtensionName, deleting",
			"spuNamespace", spu.Namespace,
			"spuName", spu.Name,
			"expected", resourceKind.quotaExtensionName,
			"found", spu.Spec.ResourceExtensionName)

		if err := r.Client.Delete(ctx, &spu); err != nil {
			if !apierrors.IsNotFound(err) {
				return fmt.Errorf("failed to delete SPU %s: %w", spu.Name, err)
			}
		}
		// SPU not found, nothing to delete.
	}
	return nil
}

// createOrPatchSPU ensures the StoragePolicyUsage exists and has the correct spec.
func (r *Reconciler) createOrPatchSPU(
	ctx context.Context,
	spq *spqv1.StoragePolicyQuota,
	resourceKind resourceKindInfo,
	objectName string,
	caBundle []byte) error {

	spu := spqv1.StoragePolicyUsage{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: spq.Namespace,
			Name:      resourceKind.nameFunc(objectName),
		},
	}

	mutator := func() error {
		if err := ctrlutil.SetControllerReference(spq, &spu, r.Scheme()); err != nil {
			return err
		}

		if resourceKind.vac {
			// The StorageClassName is required by the API, but is empty for
			// a StoragePolicyUsage that is keyed by a VolumeAttributesClass.
			spu.Spec.StorageClassName = ""
			spu.Spec.VolumeAttributesClassName = objectName
		} else {
			spu.Spec.StorageClassName = objectName
			spu.Spec.VolumeAttributesClassName = ""
		}
		spu.Spec.StoragePolicyId = spq.Spec.StoragePolicyId
		spu.Spec.ResourceAPIgroup = ptr.To(vmopv1.GroupVersion.Group)
		spu.Spec.ResourceKind = resourceKind.kind
		spu.Spec.ResourceExtensionName = resourceKind.quotaExtensionName
		spu.Spec.ResourceExtensionNamespace = r.PodNamespace
		spu.Spec.CABundle = caBundle

		return nil
	}

	if _, err := ctrlutil.CreateOrPatch(ctx, r.Client, &spu, mutator); err != nil {
		return fmt.Errorf("failed to CreateOrPatch SPU %s: %w", spu.Name, err)
	}
	return nil
}
