// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package classzone has what the class mutation webhook, the class controller
// and the VM provider share to track whether the defaults of a class that need
// zone data, such as the minimum host CPU frequency, have been filled in.
package classzone

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/util/classcpu"
)

// IsBackfilled reports whether the annotations carry the current zone backfill
// version, meaning every zone-dependent default of the class was resolved.
func IsBackfilled(annotations map[string]string) bool {
	return annotations[pkgconst.ClassZoneBackfillVersionAnnotationKey] ==
		pkgconst.ClassZoneBackfillVersion
}

// SetBackfilled sets the zone backfill version annotation to the current
// version if backfilled is true, and removes it otherwise. It reports whether
// the annotations changed.
func SetBackfilled(meta *metav1.ObjectMeta, backfilled bool) bool {
	_, has := meta.Annotations[pkgconst.ClassZoneBackfillVersionAnnotationKey]

	if !backfilled {
		if !has {
			return false
		}
		delete(meta.Annotations, pkgconst.ClassZoneBackfillVersionAnnotationKey)
		return true
	}

	if IsBackfilled(meta.Annotations) {
		return false
	}
	if meta.Annotations == nil {
		meta.Annotations = map[string]string{}
	}
	meta.Annotations[pkgconst.ClassZoneBackfillVersionAnnotationKey] =
		pkgconst.ClassZoneBackfillVersion
	return true
}

// DataAvailable reports whether the zone data that class defaults are computed
// from can be read.
//
// With the classless VM capability enabled that is at least one ConfigTarget
// that its controller has reconciled at its current generation, and at least
// one VirtualMachineConfigOptions and VirtualMachineGuestOptions. The objects
// exist only with that capability.
//
// Otherwise it is the minimum host CPU frequency, which the infra node
// controller makes the VM provider cache and providerMHz returns, being known
// (non-zero). That is the same value classcpu.MinHostMHz reads in that mode.
// providerMHz may be nil, which means it is not known.
func DataAvailable(
	ctx context.Context,
	c client.Reader,
	providerMHz func() uint64) (bool, error) {

	if !pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		return classcpu.MinHostMHz(ctx, c, providerMHz) > 0, nil
	}

	var targets vimv1.ConfigTargetList
	if err := c.List(ctx, &targets); err != nil {
		return false, err
	}

	var observed bool
	for i := range targets.Items {
		t := &targets.Items[i]
		if t.Status.ObservedGeneration == t.Generation {
			observed = true
			break
		}
	}
	if !observed {
		return false, nil
	}

	var configOptions vimv1.VirtualMachineConfigOptionsList
	if err := c.List(ctx, &configOptions, client.Limit(1)); err != nil {
		return false, err
	}
	if len(configOptions.Items) == 0 {
		return false, nil
	}

	var guestOptions vimv1.VirtualMachineGuestOptionsList
	if err := c.List(ctx, &guestOptions, client.Limit(1)); err != nil {
		return false, err
	}
	return len(guestOptions.Items) > 0, nil
}
