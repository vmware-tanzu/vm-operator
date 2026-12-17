// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package classcpu has what the class mutation webhook, the class controller
// and the infra node controller share to resolve the CPU, in cores, of a class
// that an older API version wrote into a frequency.
package classcpu

import (
	"context"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"

	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/cource"
)

// FrequencyChannelKey is the key of the channel source that signals the class
// controller that the minimum host CPU frequency the VM provider cached became
// known or changed. It is only used when the classless VM capability is
// disabled, because with it enabled the ConfigTarget publishes the frequency
// and the class controller watches it.
const FrequencyChannelKey = "VirtualMachineClassCPUFrequency"

// MinHostMHz returns the minimum host CPU frequency, in MHz, that converts the
// cores of a legacy class into a frequency, or zero if it is not known yet.
//
// With the classless VM capability enabled it is the lowest non-zero frequency
// across the ConfigTargets, which the ConfigTarget controller publishes per
// cluster. Otherwise it is the frequency the infra node controller made the VM
// provider cache, which providerMHz returns, and which may be nil.
//
// The class mutation webhook and the class controller both use this, so a
// controller never heals a class with a frequency that the webhook cannot read.
func MinHostMHz(
	ctx context.Context,
	c client.Reader,
	providerMHz func() uint64) int64 {

	if !pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		if providerMHz == nil {
			return 0
		}
		return int64(providerMHz()) //nolint:gosec // A frequency in MHz fits.
	}

	if c == nil {
		return 0
	}

	var list vimv1.ConfigTargetList
	if err := c.List(ctx, &list); err != nil {
		pkglog.FromContextOrDefault(ctx).Error(
			err, "Failed to list ConfigTargets for the minimum host CPU frequency")
		return 0
	}

	var minMHz int64
	for i := range list.Items {
		if mhz := list.Items[i].Status.MinHostCPUMHz; mhz > 0 && (minMHz == 0 || mhz < minMHz) {
			minMHz = mhz
		}
	}
	return minMHz
}

// NotifyFrequency tells the class controller, if this process has one, that
// the minimum host CPU frequency the VM provider cached became known or
// changed, so it can resolve the classes that are waiting for it.
//
// It never blocks: every pod runs the infra node controller but only the pod
// that holds the lease runs the class controller, so on the others nothing
// reads the channel. A signal that is dropped or never read is harmless,
// because the class controller reconciles every class when it starts.
func NotifyFrequency(ctx context.Context) {
	if !cource.ValidateContext(ctx) {
		return
	}
	select {
	case cource.FromContextWithBuffer(ctx, FrequencyChannelKey, 1) <- event.GenericEvent{
		// The consumer maps the event to the waiting classes and does not read
		// the object.
		Object: &vmopv1.VirtualMachineClass{},
	}:
	default:
	}
}
