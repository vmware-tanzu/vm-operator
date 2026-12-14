// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package apiready finds out whether the mobility operator API version VM
// Operator is compiled against is served, and restarts the pod once it is.
//
// VM Operator and the mobility operator upgrade in no defined order, so VM
// Operator may start before the mobility operator serves that version. Starting
// a controller that watches it makes the manager exit, so instead the features
// that need it stay off until it is served.
package apiready

import (
	"context"
	"fmt"
	"reflect"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/discovery"

	mobilityv1a4 "github.com/vmware-tanzu/vm-operator/external/mobility-operator/api/v1alpha4"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
)

// DefaultRecheckInterval is how often Watcher re-checks discovery.
const DefaultRecheckInterval = time.Minute

// MobilityGroupVersion returns the mobility operator API group version this
// binary uses, for example "mobility-operator.vmware.com/v1alpha4".
func MobilityGroupVersion() string {
	return mobilityv1a4.GroupVersion.String()
}

// mobilityKind is the kind of the mobility operator API that must be served for
// the StoragePolicyMutability feature to be usable.
func mobilityKind() string {
	return reflect.TypeFor[mobilityv1a4.VirtualMachineInfraMigration]().Name()
}

// MobilityAPIMissing reports whether the API server does not serve the
// VirtualMachineInfraMigration kind in MobilityGroupVersion. An error means
// discovery itself failed, which says nothing about the API.
func MobilityAPIMissing(client discovery.DiscoveryInterface) (bool, error) {
	list, err := client.ServerResourcesForGroupVersion(MobilityGroupVersion())
	if apierrors.IsNotFound(err) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf(
			"failed to discover %s: %w", MobilityGroupVersion(), err)
	}

	kind := mobilityKind()
	for _, r := range list.APIResources {
		if r.Kind == kind {
			return false, nil
		}
	}
	return true, nil
}

// Watcher is a manager Runnable, added only while the mobility API is missing,
// that restarts the pod once the API is served so the features that need it are
// registered.
type Watcher struct {
	// Discovery is the client used to check if the API is served.
	Discovery discovery.DiscoveryInterface

	// Interval is how often to re-check. It defaults to
	// DefaultRecheckInterval.
	Interval time.Duration

	// Restart restarts the pod, for example with pkg/exit.Restart.
	Restart func(ctx context.Context, reason string) error
}

// NeedLeaderElection makes only the leader restart the Deployment.
func (w *Watcher) NeedLeaderElection() bool {
	return true
}

// Start re-checks discovery until the API is served and the restart succeeds,
// or ctx is done.
func (w *Watcher) Start(ctx context.Context) error {
	logger := pkglog.FromContextOrDefault(ctx).WithName("apiready")

	interval := w.Interval
	if interval <= 0 {
		interval = DefaultRecheckInterval
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}

		missing, err := MobilityAPIMissing(w.Discovery)
		if err != nil {
			logger.Error(err, "Failed to re-check the mobility API")
			continue
		}
		if missing {
			continue
		}

		reason := MobilityGroupVersion() + " is now served"
		if err := w.Restart(ctx, reason); err != nil {
			logger.Error(err, "Failed to restart after the mobility API appeared")
			continue
		}
		return nil
	}
}
