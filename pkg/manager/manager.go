// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package manager

import (
	"context"
	"fmt"
	"slices"

	"github.com/go-logr/logr"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/fields"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrlcfg "sigs.k8s.io/controller-runtime/pkg/config"
	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"
	metricsfilters "sigs.k8s.io/controller-runtime/pkg/metrics/filters"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	// Load the GCP authentication plug-in.
	_ "k8s.io/client-go/plugin/pkg/client/auth/gcp"

	imgregv1a1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha1"
	imgregv1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha2"
	vpcv1alpha1 "github.com/vmware-tanzu/nsx-operator/pkg/apis/vpc/v1alpha1"

	netopv1alpha1 "github.com/vmware-tanzu/net-operator-api/api/v1alpha1"
	appv1a1 "github.com/vmware-tanzu/vm-operator/external/appplatform/api/v1alpha1"
	byokv1 "github.com/vmware-tanzu/vm-operator/external/byok/api/v1alpha1"
	capv1 "github.com/vmware-tanzu/vm-operator/external/capabilities/api/v1alpha1"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"
	mobilityv1a4 "github.com/vmware-tanzu/vm-operator/external/mobility-operator/api/v1alpha4"
	ncpv1alpha1 "github.com/vmware-tanzu/vm-operator/external/ncp/api/v1alpha1"
	spqv1 "github.com/vmware-tanzu/vm-operator/external/storage-policy-quota/api/v1alpha3"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"
	cnsv1alpha1 "github.com/vmware-tanzu/vm-operator/external/vsphere-csi-driver/api/v1alpha1"
	vspherepolv1 "github.com/vmware-tanzu/vm-operator/external/vsphere-policy/api/v1alpha1"

	vmopapi "github.com/vmware-tanzu/vm-operator/api"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/record"
	netsetutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/networksettings"
)

// Manager is a VM Operator controller manager.
type Manager interface {
	ctrlmgr.Manager

	// GetContext returns the controller manager's pkgctx.
	GetContext() *pkgctx.ControllerManagerContext
}

// New returns a new VM Operator controller manager.
func New(ctx context.Context, opts Options) (Manager, error) {
	// Ensure the default options are set.
	opts.defaults()

	//
	// External -- Kubernetes
	//
	_ = appsv1.AddToScheme(opts.Scheme)
	_ = clientgoscheme.AddToScheme(opts.Scheme)
	_ = capv1.AddToScheme(opts.Scheme)

	//
	// External -- VMware
	//
	_ = cnsv1alpha1.AddToScheme(opts.Scheme)
	_ = netopv1alpha1.AddToScheme(opts.Scheme)
	_ = topologyv1.AddToScheme(opts.Scheme)
	_ = imgregv1a1.AddToScheme(opts.Scheme)
	_ = spqv1.AddToScheme(opts.Scheme)
	_ = byokv1.AddToScheme(opts.Scheme)
	_ = vspherepolv1.AddToScheme(opts.Scheme)
	_ = appv1a1.AddToScheme(opts.Scheme)
	_ = infrav1.AddToScheme(opts.Scheme)
	_ = lifecyclev1.AddToScheme(opts.Scheme)

	//
	// VM Op
	//
	_ = vmopapi.AddToScheme(opts.Scheme)

	if pkgcfg.FromContext(ctx).Features.InventoryContentLibrary {
		_ = imgregv1.AddToScheme(opts.Scheme)
	}

	if pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		_ = vimv1.AddToScheme(opts.Scheme)
	}

	if pkgcfg.FromContext(ctx).Features.StoragePolicyMutability {
		_ = mobilityv1a4.AddToScheme(opts.Scheme)
	}

	// Only add the network provider types' APIs that are supported by the
	// cluster, as resolved at startup from the WorkloadNetworkConfiguration.
	//
	// There is intentionally no check for the VDS (and NAMED) provider type:
	// their network interface types come from the net-operator API, which is
	// always added above because that same API group also defines the
	// WorkloadNetworkConfiguration and NetworkSettings types that are needed
	// regardless of which provider types the cluster supports.
	providerTypes := netsetutil.GetClusterSupportedProviderTypesFromConfig(ctx)
	if slices.Contains(providerTypes, pkgcfg.NetworkProviderTypeNSXT) {
		_ = ncpv1alpha1.AddToScheme(opts.Scheme)
	}
	if slices.Contains(providerTypes, pkgcfg.NetworkProviderTypeVPC) {
		_ = vpcv1alpha1.AddToScheme(opts.Scheme)
	}

	// Build the controller manager.
	mgr, err := ctrlmgr.New(opts.KubeConfig, ctrlmgr.Options{
		Scheme: opts.Scheme,
		Cache: cache.Options{
			DefaultNamespaces: GetNamespaceCacheConfigs(opts.WatchNamespace),
			DefaultTransform:  cache.TransformStripManagedFields(),
			SyncPeriod:        &opts.SyncPeriod,
			ByObject: map[client.Object]cache.ByObject{
				// Only this configuration supplies the storage quota CA bundle.
				// Filter API list/watch requests to avoid caching other webhooks.
				&admissionv1.ValidatingWebhookConfiguration{}: {
					Field: fields.OneTermEqualSelector("metadata.name", pkgconst.ValidatingWebhookConfigurationName),
				},
			},
		},
		Client: client.Options{
			Cache: &client.CacheOptions{
				DisableFor: []client.Object{
					// An informer is created for each watched resource. Due to the
					// number of ConfigMap and Secret resources that may exist,
					// watching each one can result in VM Operator being terminated
					// due to an out-of-memory error, i.e. OOMKill. To avoid this
					// outcome, ConfigMap and Secret resources are not cached.
					&corev1.ConfigMap{},
					&corev1.Secret{},

					// The pkg/exit.Restart function gets a Deployment resource
					// in order to patch it to restart the pods in the
					// deployment when capabilities have changed.
					// Capabilities do not change often enough to warrant
					// caching the Deployment resource, and thus there is no
					// reason to cache Deployment resources as nothing else in
					// VM Operator gets them.
					&appsv1.Deployment{},
				},
			},
		},
		Controller: ctrlcfg.Controller{
			UsePriorityQueue: &opts.UsePriorityQueue,
		},
		Metrics: metricsserver.Options{
			BindAddress:    opts.MetricsAddr,
			SecureServing:  true,
			FilterProvider: metricsfilters.WithAuthenticationAndAuthorization,
			TLSOpts:        opts.MetricsTLSOpts,
		},
		WebhookServer: webhook.NewServer(webhook.Options{
			CertDir: opts.WebhookSecretVolumeMountPath,
			Port:    opts.WebhookServiceContainerPort,
			Host:    opts.WebhookBindAddress,
		}),
		HealthProbeBindAddress:  opts.HealthProbeBindAddress,
		PprofBindAddress:        opts.PprofBindAddress,
		LeaderElection:          opts.LeaderElectionEnabled,
		LeaderElectionID:        opts.LeaderElectionID,
		LeaderElectionNamespace: opts.PodNamespace,
		NewCache:                opts.NewCache,
	})
	if err != nil {
		return nil, fmt.Errorf("unable to create manager: %w", err)
	}

	// Prefix the logger with the pod name.
	logger := opts.Logger.WithName(opts.PodName)

	// Build the controller manager pkgctx.
	controllerManagerContext := &pkgctx.ControllerManagerContext{
		Context:                           logr.NewContext(ctx, logger),
		Namespace:                         opts.PodNamespace,
		Name:                              opts.PodName,
		ServiceAccountName:                opts.PodServiceAccountName,
		LeaderElectionID:                  opts.LeaderElectionID,
		LeaderElectionNamespace:           opts.PodNamespace,
		MaxConcurrentReconciles:           opts.MaxConcurrentReconciles,
		ControllerMaxConcurrentReconciles: opts.ControllerMaxConcurrentReconciles,
		Logger:                            logger,
		Recorder:                          record.New(mgr.GetEventRecorder(fmt.Sprintf("%s/%s", opts.PodNamespace, opts.PodName))),
		ContainerNode:                     opts.ContainerNode,
		SyncPeriod:                        opts.SyncPeriod,
		EnableWebhookClientVerification:   opts.EnableWebhookClientVerification,
	}

	if err := opts.InitializeProviders(controllerManagerContext, mgr); err != nil {
		return nil, err
	}

	// Add the requested items to the manager.
	if err := opts.AddToManager(controllerManagerContext, mgr); err != nil {
		return nil, fmt.Errorf("failed to add resources to the manager: %w", err)
	}

	return &manager{
		Manager: mgr,
		ctx:     controllerManagerContext,
	}, nil
}

type manager struct {
	ctrlmgr.Manager
	ctx *pkgctx.ControllerManagerContext
}

func (m *manager) GetContext() *pkgctx.ControllerManagerContext {
	return m.ctx
}
