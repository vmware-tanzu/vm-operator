// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmwatcher

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/go-logr/logr"
	"github.com/vmware/govmomi/property"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	"k8s.io/apimachinery/pkg/util/wait"
	ctrl "sigs.k8s.io/controller-runtime"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	zonectrl "github.com/vmware-tanzu/vm-operator/controllers/infra/zone"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/cource"
	vsphereclient "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/client"
	"github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/watcher"
)

func init() {
	// Every 30m print the cache statistics.
	ticker := time.NewTicker(30 * time.Minute)
	logger := ctrl.Log.WithName("vm-watcher-cache-stats")
	go func() {
		for range ticker.C {
			kvp := watcher.CacheGetStats()
			logger.Info("VM watcher cache stats", kvp...)
		}
	}()
}

const (
	// restartBackoffInitial is how long the service waits before it restarts
	// the watcher after the first failure.
	restartBackoffInitial = 500 * time.Millisecond

	// restartBackoffMax is the longest the service waits before it restarts
	// the watcher.
	restartBackoffMax = 2 * time.Minute

	// restartBackoffResetAfter is how long one attempt must have run before
	// its failure no longer counts toward the backoff. An attempt that ran
	// this long is not part of a fast failure loop, so the next restart starts
	// again from restartBackoffInitial.
	restartBackoffResetAfter = 2 * time.Minute
)

// newRestartBackoff returns the backoff used between attempts to start the
// watcher.
func newRestartBackoff() wait.Backoff {
	return wait.Backoff{
		Duration: restartBackoffInitial,
		Factor:   2,
		Jitter:   0.1,
		Steps:    math.MaxInt32,
		Cap:      restartBackoffMax,
	}
}

// AddToManager adds this package's runnable to the provided manager.
func AddToManager(
	ctx *pkgctx.ControllerManagerContext,
	mgr manager.Manager) error {

	// Index the VM's MoRef ID set in status. This is used by the vm-watcher
	// service to quickly indirect a MoRefs to a Namespace/Name.
	if err := mgr.GetFieldIndexer().IndexField(
		ctx,
		&vmopv1.VirtualMachine{},
		"status.uniqueID",
		func(rawObj ctrlclient.Object) []string {
			vm := rawObj.(*vmopv1.VirtualMachine)
			return []string{vm.Status.UniqueID}
		}); err != nil {
		return err
	}

	return mgr.Add(New(ctx, mgr.GetClient(), ctx.VMProvider))
}

type Service struct {
	ctrlclient.Client
	ctx      context.Context
	provider providers.VirtualMachineProviderInterface
}

func New(
	ctx context.Context,
	client ctrlclient.Client,
	provider providers.VirtualMachineProviderInterface) manager.Runnable {

	return Service{
		Client:   client,
		ctx:      ctx,
		provider: provider,
	}
}

var _ manager.LeaderElectionRunnable = Service{}

func (s Service) NeedLeaderElection() bool {
	return true
}

func (s Service) Start(ctx context.Context) error {
	ctx = cource.JoinContext(ctx, s.ctx)
	ctx = watcher.JoinContext(ctx, s.ctx)
	ctx = pkgcfg.JoinContext(ctx, s.ctx)

	logger := pkglog.FromContextOrDefault(s.ctx).WithName("VMWatcherService")
	ctx = logr.NewContext(ctx, logger)

	logger.Info("Starting VM watcher service")

	backoff := newRestartBackoff()

	for ctx.Err() == nil {
		started := time.Now()
		err := s.waitForChanges(ctx)
		if ctx.Err() != nil {
			break
		}

		// An attempt that ran for a while, such as a watcher that was
		// healthy until its session was logged out for a credential
		// rotation, resets the backoff so the restart is quick.
		if time.Since(started) >= restartBackoffResetAfter {
			backoff = newRestartBackoff()
		}
		delay := backoff.Step()

		switch {
		case err == nil:
			logger.Info("VM watcher stopped, restarting",
				"delay", delay)
		case vsphereclient.IsInvalidLogin(err) ||
			vsphereclient.IsNotAuthenticatedError(err):

			// An invalid login or auth error is not fatal. Restarting
			// creates another watcher with what should be updated
			// credentials.
			// TODO: Might want even longer deploy to prevent lockout.
			logger.Info("Authn/authz issue with vm watcher, restarting",
				"delay", delay, "error", err.Error())
		default:
			logger.Error(err, "Unexpected error with vm watcher, restarting",
				"delay", delay)
		}

		// Wait before restarting so a persistent failure, such as an
		// unreachable vCenter or invalid credentials, does not spin and
		// repeatedly log in to vCenter.
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return ctx.Err()
}

func (s Service) vmFolderMoRefWithIDs(
	ctx context.Context,
	vcClient *vsphereclient.Client) (map[vimtypes.ManagedObjectReference][]string, error) {

	// Get a list of all the folders that can contain VM Service VMs.
	var (
		zones                 topologyv1.ZoneList
		objSet                []vimtypes.ObjectSpec
		moids                 = map[string][]string{}
		zonesWithoutFinalizer []topologyv1.Zone
	)

	if err := s.Client.List(ctx, &zones); err != nil {
		return nil, err
	}

	for i := range zones.Items {
		z := zones.Items[i]

		if v := z.Spec.ManagedVMs.FolderMoID; v != "" {

			// If a zone is being deleted and it does not have any
			// finalizer, the zone controller has already stopped the
			// watcher and removed the finalizer. Or, a zone is being
			// deleted even before a watcher could start. In either
			// case, no need to watch this folder.
			if !z.DeletionTimestamp.IsZero() &&
				!controllerutil.ContainsFinalizer(&z, zonectrl.Finalizer) {
				continue
			}

			if _, ok := moids[v]; !ok {
				moids[v] = make([]string, 0, 1)

				objSet = append(objSet, vimtypes.ObjectSpec{
					Obj: vimtypes.ManagedObjectReference{
						Type:  "Folder",
						Value: v,
					},
				})
			}
			moids[v] = append(moids[v], fmt.Sprintf("%s/%s", z.Namespace, z.Name))

			// Ensure we add a finalizer to zones that the watcher is watching.
			if !controllerutil.ContainsFinalizer(&z, zonectrl.Finalizer) {
				zonesWithoutFinalizer = append(zonesWithoutFinalizer, z)
			}
		}
	}

	if len(objSet) == 0 {
		return nil, nil
	}

	// Filter the folder MoIDs for ones that exist on VC. The watcher will fail to start if
	// any of the initial MoIDs don't exist but need to watcher to start. For any stale Zones
	// the infra Zone controller will keep retrying to add their folder to the watcher.
	pc := property.DefaultCollector(vcClient.VimClient())
	res, err := pc.RetrieveProperties(ctx, vimtypes.RetrieveProperties{
		SpecSet: []vimtypes.PropertyFilterSpec{
			{
				PropSet: []vimtypes.PropertySpec{
					{
						Type: "Folder",
					},
				},
				ObjectSet:                     objSet,
				ReportMissingObjectsInResults: vimtypes.NewBool(true),
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get managed VMs folder properties: %w", err)
	}

	moRefWithIDs := make(map[vimtypes.ManagedObjectReference][]string, len(res.Returnval))
	for _, o := range res.Returnval {
		moRefWithIDs[o.Obj] = moids[o.Obj.Value]
	}

	// For Zones with a valid FolderMoID but without the finalizer, add it before starting the
	// watcher so the infra Zone controller will remove it from the watcher.
	for _, z := range zonesWithoutFinalizer {
		moref := vimtypes.ManagedObjectReference{
			Type:  "Folder",
			Value: z.Spec.ManagedVMs.FolderMoID,
		}

		if _, ok := moRefWithIDs[moref]; ok {
			zPatch := ctrlclient.MergeFromWithOptions(z.DeepCopy(), ctrlclient.MergeFromWithOptimisticLock{})
			z.Finalizers = append(z.Finalizers, zonectrl.Finalizer)
			if err := s.Client.Patch(ctx, &z, zPatch); err != nil {
				return nil, fmt.Errorf("failed to add finalizer: %w", err)
			}
		}
	}

	return moRefWithIDs, nil
}

var emptyResult watcher.Result

// WatchedPropertyPaths returns the VM property paths that the watcher
// watches: watcher.DefaultWatchedPropertyPaths, plus computePolicies when the
// affinity status feature is enabled. A vCenter that does not support
// computePolicies faults the whole property filter, so it is watched only
// behind the feature gate.
func WatchedPropertyPaths(ctx context.Context) []string {
	paths := watcher.DefaultWatchedPropertyPaths()
	if virtualmachine.AffinityStatusEnabled(ctx) {
		paths = append(paths, watcher.ComputePoliciesPropertyPath)
	}
	return paths
}

func (s Service) waitForChanges(ctx context.Context) error {

	var (
		logger     = pkglog.FromContextOrDefault(ctx)
		chanSource = cource.FromContextWithBuffer(ctx, "VirtualMachine", 100)
	)

	vcClient, err := s.provider.VSphereClient(ctx)
	if err != nil {
		return err
	}
	logger.Info("Got vsphere client")

	moRefWithIDs, err := s.vmFolderMoRefWithIDs(ctx, vcClient)
	if err != nil {
		return err
	}
	logger.Info("Got vm service folders",
		"refs", slices.Collect(maps.Keys(moRefWithIDs)))

	// Start the watcher.
	w, err := watcher.Start(
		ctx,
		vcClient.VimClient(),
		WatchedPropertyPaths(ctx),
		nil,
		s.lookupNamespacedName,
		moRefWithIDs)
	if err != nil {
		return err
	}

	for {
		select {
		case result := <-w.Result():
			if result == emptyResult {
				logger.Info("Received empty result, watcher is closed")
				return w.Err()
			}

			// Validate the vm exists on this cluster.
			var verifiedObj ctrlclient.Object

			if result.Verified {
				if obj, ok := result.VerifiedObj.(ctrlclient.Object); ok {
					verifiedObj = obj
				} else {
					logger.V(4).Info(
						"Received result but verified object is invalid",
						"result", result)
					result.Verified = false
				}
			}

			if !result.Verified {
				var vm vmopv1.VirtualMachine
				if s.Get(
					ctx,
					ctrlclient.ObjectKey{
						Namespace: result.Namespace,
						Name:      result.Name,
					},
					&vm) == nil {

					result.Verified = true
					verifiedObj = &vm
				}
			}

			if !result.Verified {
				logger.V(4).Info(
					"Received result but unable to validate vm",
					"result", result)
				continue
			}

			// Enqueue a reconcile request for the VM.
			logger.V(4).Info("Received result", "result", result)
			chanSource <- event.GenericEvent{
				Object: verifiedObj,
			}

		case <-w.Done():
			logger.Info("Received done signal, watcher is closed")
			return w.Err()
		}
	}
}

// lookupNamespacedName looks up the namespace and name for a given MoRef using
// the Kubernetes client's cache, where the "status.uniqueID" field of VMs are
// indexed for fast lookup.
func (s Service) lookupNamespacedName(
	ctx context.Context,
	moRef vimtypes.ManagedObjectReference,
	namespace, name string) watcher.LookupNamespacedNameResult {

	if namespace != "" && name != "" {
		var obj vmopv1.VirtualMachine
		if err := s.Client.Get(
			ctx,
			ctrlclient.ObjectKey{Namespace: namespace, Name: name},
			&obj); err == nil {

			return watcher.LookupNamespacedNameResult{
				Namespace:   obj.Namespace,
				Name:        obj.Name,
				Verified:    obj.Status.UniqueID != "",
				VerifiedObj: &obj,
				Deleted:     !obj.DeletionTimestamp.IsZero(),
			}
		}
	}

	var list vmopv1.VirtualMachineList
	if err := s.Client.List(
		ctx,
		&list,
		ctrlclient.MatchingFields{"status.uniqueID": moRef.Value}); err == nil {

		if len(list.Items) == 1 {
			return watcher.LookupNamespacedNameResult{
				Namespace:   list.Items[0].Namespace,
				Name:        list.Items[0].Name,
				Verified:    true,
				VerifiedObj: &list.Items[0],
				Deleted:     !list.Items[0].DeletionTimestamp.IsZero(),
			}
		}
	}

	return watcher.LookupNamespacedNameResult{}
}
