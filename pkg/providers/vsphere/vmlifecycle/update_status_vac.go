// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmlifecycle

import (
	"context"
	"fmt"
	"slices"

	"github.com/vmware/govmomi/pbm"
	pbmtypes "github.com/vmware/govmomi/pbm/types"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
)

// HomeStoragePolicyQuerier queries vCenter for the storage policy that is
// associated with the home directory of a VM.
type HomeStoragePolicyQuerier interface {
	// Query returns the IDs of the storage policies associated with the home
	// directory of the VM with the provided managed object ID.
	// The VM is the Kubernetes object the query is made for.
	Query(
		ctx context.Context,
		vm *vmopv1.VirtualMachine,
		moID string) ([]string, error)
}

// NewHomeStoragePolicyQuerier returns a HomeStoragePolicyQuerier that uses the
// PBM service that pbmClient is connected to.
func NewHomeStoragePolicyQuerier(
	pbmClient *pbm.Client) HomeStoragePolicyQuerier {

	return homeStoragePolicyQuerier{pbmClient: pbmClient}
}

type homeStoragePolicyQuerier struct {
	pbmClient *pbm.Client
}

func (q homeStoragePolicyQuerier) Query(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	moID string) ([]string, error) {

	ctx = pkgctx.WithVCOpID(ctx, vm, "queryHomeStoragePolicy")

	// The "virtualMachine" object type is the VM's home directory. Disks are
	// queried with the "virtualDiskId" object type.
	ids, err := q.pbmClient.QueryAssociatedProfile(
		ctx,
		pbmtypes.PbmServerObjectRef{
			ObjectType: string(pbmtypes.PbmObjectTypeVirtualMachine),
			Key:        moID,
		})
	if err != nil {
		return nil, err
	}

	policyIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		if id.UniqueId != "" {
			policyIDs = append(policyIDs, id.UniqueId)
		}
	}

	return policyIDs, nil
}

// reconcileStatusVolumeAttributesClass records in
// status.volumeAttributesClassName the VolumeAttributesClass that the VM is
// configured to, which is worked out from the storage policy that vCenter
// reports for the VM's home directory. This function is the only writer of
// the field.
//
// Nothing is done when the storage policy mutability capability is disabled,
// when the spec names no VolumeAttributesClass, or when the status already
// matches the spec. It is also skipped while the VM's infra migration is
// reported as anything but Ready, since vCenter may report the target policy
// before the migration has completed. The field is not cleared once set.
//
// More than one VolumeAttributesClass may refer to the same storage policy, so
// vCenter alone cannot tell which one the VM is configured to. Of the
// VolumeAttributesClasses that refer to the reported policy, the name is the
// first of the following that applies:
//
//  1. The one in the spec.
//  2. The one that the status already holds.
//  3. The only one, if there is just one.
//
// If none of these apply, the status is left as it was.
func reconcileStatusVolumeAttributesClass(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client,
	data ReconcileStatusData) []error {

	if !pkgcfg.FromContext(vmCtx).Features.StoragePolicyMutability ||
		data.HomeStoragePolicyQuerier == nil {

		return nil
	}

	var (
		vm       = vmCtx.VM
		specName = vm.Spec.VolumeAttributesClassName
	)

	if specName == "" ||
		specName == vm.Status.VolumeAttributesClassName ||
		vm.Status.UniqueID == "" {

		return nil
	}

	// A VM whose status holds a different VAC is being moved to the one in the
	// spec, and only a Ready migration says the move is complete. The
	// VirtualMachineInfraMigrationReady condition is absent when the migration
	// has not reported Ready for its current generation, so it is not enough
	// to skip only on a condition that is not True. An empty status is a VM
	// that has not been moved, for example one that was just created.
	c := conditions.Get(
		vm,
		vmopv1.VirtualMachineConditionInfraMigrationReady)
	if (c != nil && c.Status != metav1.ConditionTrue) ||
		(c == nil && vm.Status.VolumeAttributesClassName != "") {

		vmCtx.Logger.V(4).Info(
			"Skipping volume attributes class status, infra migration is not ready",
			"hasCondition", c != nil)
		return nil
	}

	policyIDs, err := data.HomeStoragePolicyQuerier.Query(
		vmCtx, vm, vm.Status.UniqueID)
	if err != nil {
		return []error{fmt.Errorf(
			"failed to query home storage policy: %w", err)}
	}

	var candidates []string
	for _, policyID := range policyIDs {
		names, err := kubeutil.GetVACNamesForStoragePolicyID(
			vmCtx, k8sClient, policyID)
		if err != nil {
			return []error{err}
		}
		candidates = append(candidates, names...)
	}

	name := resolveVolumeAttributesClassName(
		specName, vm.Status.VolumeAttributesClassName, candidates)
	if name == "" {
		vmCtx.Logger.V(4).Info(
			"Home storage policy does not identify a volume attributes class",
			"storagePolicyIDs", policyIDs,
			"volumeAttributesClasses", candidates)
		return nil
	}

	if name != vm.Status.VolumeAttributesClassName {
		vmCtx.Logger.Info(
			"Observed volume attributes class",
			"volumeAttributesClassName", name)
		vm.Status.VolumeAttributesClassName = name
	}

	return nil
}

// resolveVolumeAttributesClassName returns the name of the
// VolumeAttributesClass from candidates that the VM is configured to, or an
// empty string if it cannot be determined. See
// reconcileStatusVolumeAttributesClass for the rules.
func resolveVolumeAttributesClassName(
	specName, statusName string,
	candidates []string) string {

	switch {
	case slices.Contains(candidates, specName):
		return specName
	case statusName != "" && slices.Contains(candidates, statusName):
		return statusName
	case len(candidates) == 1:
		return candidates[0]
	}

	return ""
}
