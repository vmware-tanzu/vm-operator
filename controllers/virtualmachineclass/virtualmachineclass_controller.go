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

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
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

	// The inventories, which the class status is read from, exist only when this
	// feature is on.
	if pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		if err := indexFields(ctx, mgr); err != nil {
			return err
		}
		builder = watchForClassStatus(ctx, mgr.GetClient(), builder)
		if err := addInventoryToManager(ctx, mgr); err != nil {
			return err
		}
	}

	return builder.Complete(r)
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

// reconcileStatus creates the inventories that show the class, and sets the
// conditions of the class from what was computed for it in each of its zones.
// The inventory reconciler writes the status of the inventories. A change of a
// computed result reconciles the class again.
//
// When the class cannot be evaluated, it is marked not ready.
func (r *Reconciler) reconcileStatus(vmClassCtx *pkgctx.VirtualMachineClassContext) error {
	class := vmClassCtx.VMClass

	err := r.reconcileInventories(vmClassCtx, class)
	switch {
	case err == nil:
	case apierrors.IsConflict(err), apierrors.IsAlreadyExists(err):
		// A stale cache causes these two, and the retry succeeds. They say
		// nothing about the class, so its conditions are not changed.
	default:
		pkgvmclass.SetEvaluationFailed(class)
	}
	return err
}

func (r *Reconciler) reconcileInventories(
	ctx context.Context,
	class *vmopv1.VirtualMachineClass) error {

	src, err := sourceFor(ctx, r.Client, class)
	if err != nil {
		return err
	}
	if err := src.apply(ctx, r.Client); err != nil {
		return err
	}

	systemClass, err := getSystemClass(ctx, r.Client, class)
	if err != nil {
		return err
	}
	if systemClass == nil {
		pkgvmclass.SetSystemClassNotFound(class)
		return nil
	}

	zones := src.classZones(class)
	results := make([]pkgvmclass.Result, len(zones))
	for i, zone := range zones {
		if !src.hasZone(zone) || !pkgvmclass.HasZone(systemClass, zone) {
			results[i] = pkgvmclass.Result{Name: zone, NotAvailable: true}
			continue
		}
		status, err := storedResult(ctx, r.Client, systemClass, zone)
		if err != nil {
			return err
		}
		if status != nil && status.ClassGeneration != systemClass.Generation {
			// The result is of an older spec. The inventory is computed again,
			// and that reconciles this class again.
			return nil
		}
		results[i] = pkgvmclass.Result{Name: zone, Status: status}
	}
	pkgvmclass.SetClassStatus(class, results)
	return nil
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
