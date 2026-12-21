// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package classcpu has what the class mutation webhook uses to resolve the CPU,
// in cores, of a class that an older API version wrote into a frequency.
package classcpu

import (
	"context"

	"sigs.k8s.io/controller-runtime/pkg/client"

	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
)

// MinHostMHz returns the minimum host CPU frequency, in MHz, that converts the
// cores of a legacy class into a frequency, or zero if it is not known yet.
//
// With the classless VM capability enabled it is the lowest non-zero frequency
// across the ConfigTargets, which the ConfigTarget controller publishes per
// cluster. Otherwise it is the frequency the infra node controller made the VM
// provider cache, which providerMHz returns, and which may be nil.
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
