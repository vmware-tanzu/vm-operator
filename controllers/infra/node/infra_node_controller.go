// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package node

import (
	"context"
	"fmt"

	"github.com/go-logr/logr"

	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/record"
	"github.com/vmware-tanzu/vm-operator/pkg/util/classcpu"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

type provider interface {
	ComputeCPUMinFrequency(ctx context.Context) error
	CPUMinFrequencyMHz() uint64
}

// SkipNameValidation is used for testing to allow multiple controllers with the
// same name since Controller-Runtime has a global singleton registry to
// prevent controllers with the same name, even if attached to different
// managers.
var SkipNameValidation *bool

// Enabled returns whether the controller should run. It caches the minimum host
// CPU frequency that the class mutation webhook uses to resolve a legacy class
// CPU. With the classless VM capability enabled the ConfigTargets publish that
// frequency instead, so the controller is not needed.
func Enabled(ctx context.Context) bool {
	return !pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM
}

// AddToManager adds this package's controller to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr manager.Manager) error {
	var (
		controllerName      = "infra-node"
		controlledType      = &corev1.Node{}
		controllerNameShort = fmt.Sprintf("%s-controller", controllerName)
	)

	r := NewReconciler(
		ctx,
		mgr.GetClient(),
		ctrl.Log.WithName("controllers").WithName(controllerName),
		record.New(mgr.GetEventRecorder(controllerNameShort)),
		ctx.VMProvider,
	)

	return ctrl.NewControllerManagedBy(mgr).
		Named(controllerName).
		For(controlledType).
		WithEventFilter(
			// Queue a reconcile request when a new node is added or removed
			// so we can calculate the minimum CPU frequency.
			// If a new node is added to the vSphere cluster, we rely on the
			// next sync.
			predicate.Funcs{
				CreateFunc: func(e event.CreateEvent) bool {
					return true
				},
				DeleteFunc: func(e event.DeleteEvent) bool {
					return true
				},
				UpdateFunc: func(e event.UpdateEvent) bool {
					return false
				},
				GenericFunc: func(e event.GenericEvent) bool {
					return false
				},
			},
		).
		WithOptions(controller.Options{
			SkipNameValidation:      SkipNameValidation,
			MaxConcurrentReconciles: ctx.GetMaxConcurrentReconciles(controllerNameShort, 0),
			// Run in every pod, not just the leader. The reconciler only
			// computes a process-local value (the minimum CPU frequency used
			// to convert legacy VM class CPU values) and writes nothing to the
			// cluster. The conversion webhook serves requests from every pod,
			// so every pod needs the value, not just the leader.
			NeedLeaderElection: ptr.To(false),
			LogConstructor:     pkglog.ControllerLogConstructor(controllerNameShort, controlledType, mgr.GetScheme()),
		}).
		Complete(r)
}

func NewReconciler(
	ctx context.Context,
	client client.Client,
	logger logr.Logger,
	recorder record.Recorder,
	provider provider) *Reconciler {
	return &Reconciler{
		Context:  ctx,
		Client:   client,
		Logger:   logger,
		Recorder: recorder,
		provider: provider,
	}
}

type Reconciler struct {
	client.Client
	Context  context.Context
	Logger   logr.Logger
	Recorder record.Recorder
	provider provider
}

// +kubebuilder:rbac:groups="",resources=nodes,verbs=get;list;watch

func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	ctx = pkgcfg.JoinContext(ctx, r.Context)

	pkglog.FromContextOrDefault(ctx).Info("Received reconcile request")

	// Update the minimum CPU frequency. This frequency is used to populate the
	// resource allocation fields in the ConfigSpec for cloning the VM, and to
	// resolve the CPU, in cores, of a legacy VM class.
	before := r.provider.CPUMinFrequencyMHz()
	err := r.provider.ComputeCPUMinFrequency(ctx)

	// A partial success also caches a frequency, so signal whenever the cached
	// one became known or changed, even if the computation returned an error.
	// A class that is waiting for it can be resolved then. The signal never
	// blocks and does nothing if no class controller runs in this pod.
	if after := r.provider.CPUMinFrequencyMHz(); after != 0 && after != before {
		classcpu.NotifyFrequency(r.Context)
	}

	return ctrl.Result{}, err
}
