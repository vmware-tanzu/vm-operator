// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere

import (
	"context"
	"errors"
	"fmt"
	"strings"

	vimtypes "github.com/vmware/govmomi/vim25/types"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	vcclient "github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/client"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/placement"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmconfpolicy "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/policy"
)

type vmGroupPlacementArgs struct {
	// vmPlacementInputs holds each VM's ConfigSpec, its
	// topology.kubernetes.io/zone label, and the zones its PVCs allow. The zone
	// is empty if the VM has no zone label.
	vmPlacementInputs     []placement.VMPlacementInput
	childResourcePoolName string
}

const (
	vmKind = "VirtualMachine"
)

var (
	// ErrVMNotLinkedToGroup indicates that the VM is not linked to its group.
	ErrVMNotLinkedToGroup = errors.New("VM is not linked to its group")

	// ErrVMGroupPlacementConfigSpec is the error returned when not all VMs in the group
	// placement were able to get their placement ConfigSpec, so group placement could not
	// be done.
	ErrVMGroupPlacementConfigSpec = errors.New("failed to get all VM placement ConfigSpecs")
)

func (vs *vSphereVMProvider) PlaceVirtualMachineGroup(
	ctx context.Context,
	group *vmopv1.VirtualMachineGroup,
	groupPlacements []providers.VMGroupPlacement) error {

	ctx = pkgctx.WithVCOpID(ctx, group, "groupPlacement")

	vcClient, err := vs.getVcClient(ctx)
	if err != nil {
		return err
	}

	placementArgs, err := vs.vmGroupGetVMPlacementArgs(ctx, vcClient, groupPlacements)
	if err != nil {
		return err
	}

	if len(placementArgs.vmPlacementInputs) == 0 {
		return nil
	}

	results, err := vs.vmGroupDoPlacement(ctx, vcClient, group.Namespace, placementArgs)
	if err != nil {
		setVMGroupPlacementErr(groupPlacements, err)
		return err
	}

	if err := applyPlacementResultsToGroups(results, groupPlacements); err != nil {
		return err
	}

	return nil
}

func (vs *vSphereVMProvider) vmGroupGetVMPlacementArgs(
	ctx context.Context,
	vcClient *vcclient.Client,
	groupPlacements []providers.VMGroupPlacement) (*vmGroupPlacementArgs, error) {

	placementArgs := &vmGroupPlacementArgs{}
	firstVM := true
	var errs []error

	// placed records each VM with the index of its placement input, so the
	// two are never matched by parallel position.
	type placedVM struct {
		vm       *vmopv1.VirtualMachine
		inputIdx int
	}
	var placed []placedVM

	for _, grpPlacement := range groupPlacements {
		for _, vm := range grpPlacement.VMMembers {
			logger := pkglog.FromContextOrDefault(ctx).WithValues(
				"childGroupName", grpPlacement.VMGroup.Name,
				"vm", vm.Name,
			)

			vmCtx := pkgctx.VirtualMachineContext{
				Context: ctx,
				Logger:  logger,
				VM:      vm,
			}

			createArgs, err := vs.vmGroupGetVMCreatePrereqs(vmCtx, vcClient)
			if err != nil {
				err := fmt.Errorf("failed to get VM placement prereqs: %w", err)
				setVMPlacementReadyCondErr(grpPlacement.VMGroup, vm, err)
				errs = append(errs, err)
				continue
			}

			if firstVM {
				placementArgs.childResourcePoolName = createArgs.ChildResourcePoolName
				firstVM = false
			} else if placementArgs.childResourcePoolName != createArgs.ChildResourcePoolName {
				// Since PlaceVmsXCluster only takes a single list of candidate RPs, all the VMs
				// must have the same child name.
				err := errors.New("all VMs being placed as group must belong to same child ResourcePool")
				setVMPlacementReadyCondErr(grpPlacement.VMGroup, vm, err)
				errs = append(errs, err)
				continue
			}

			configSpec, err := vs.vmGroupGetVMPlacementConfigSpec(vmCtx, vcClient, createArgs)
			if err != nil {
				err := fmt.Errorf("failed to get VM placement ConfigSpec: %w", err)
				setVMPlacementReadyCondErr(grpPlacement.VMGroup, vm, err)
				errs = append(errs, err)
				continue
			}

			// The same zone limits as for a VM placed on its own. The
			// VirtualMachineGroup controller does not watch PVCs, so an
			// Immediate PVC that is not Bound yet is retried with backoff.
			pvcZones, err := kubeutil.GetPVCZoneConstraints(
				createArgs.Storage.StorageClasses,
				createArgs.Storage.PVCs,
				vm.Name)
			if err != nil {
				err := fmt.Errorf("failed to get VM PVC zone constraints: %w", err)
				setVMPlacementReadyCondErr(grpPlacement.VMGroup, vm, err)
				errs = append(errs, err)
				continue
			}

			memberStatus := getOrAddVMMemberStatus(grpPlacement.VMGroup, vm)
			pkgcond.MarkFalse(
				memberStatus,
				vmopv1.VirtualMachineGroupMemberConditionPlacementReady,
				vmopv1.VirtualMachineGroupMemberPendingPlacementReason,
				"")

			vmPlacementInput := placement.VMPlacementInput{
				ConfigSpec:   *configSpec,
				ZoneName:     vm.Labels[corev1.LabelTopologyZone],
				AllowedZones: pvcZones,
			}
			placed = append(placed, placedVM{
				vm:       vm,
				inputIdx: len(placementArgs.vmPlacementInputs),
			})
			placementArgs.vmPlacementInputs = append(placementArgs.vmPlacementInputs,
				vmPlacementInput)
		}
	}

	if len(errs) > 0 {
		return nil, fmt.Errorf("%w: %w", ErrVMGroupPlacementConfigSpec, errors.Join(errs...))
	}

	// Resolve peer membership only after every placement builder has finished.
	// Take the pointers after the slice stops growing so they address the
	// final backing array.
	affinityMembers := make([]virtualmachine.AffinityPlacementMember, 0, len(placed))
	for _, p := range placed {
		affinityMembers = append(affinityMembers,
			virtualmachine.AffinityPlacementMember{
				VM:         p.vm,
				ConfigSpec: &placementArgs.vmPlacementInputs[p.inputIdx].ConfigSpec,
			})
	}
	if err := virtualmachine.AddGroupAntiAffinityPlacementTags(ctx, affinityMembers); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrVMGroupPlacementConfigSpec, err)
	}

	return placementArgs, nil
}

// setVMGroupPlacementErr records the group placement error on every
// participating member's PlacementReady condition. Members remain pending
// placement while subsequent reconciles retry the operation.
func setVMGroupPlacementErr(
	groupPlacements []providers.VMGroupPlacement,
	err error) {

	placementFaults, _ := errors.AsType[*placement.PlaceVMsXClusterErrors](err)
	var hasMemberFault bool
	if placementFaults != nil {
		// Only use the blocked-member message if a participating member can
		// report the fault. Otherwise, preserve the full error on every member.
		for _, grpPlacement := range groupPlacements {
			for _, vm := range grpPlacement.VMMembers {
				if placementFaults.HasFaultForVM(vm.Name) {
					hasMemberFault = true
					break
				}
			}
			if hasMemberFault {
				break
			}
		}
	}

	for _, grpPlacement := range groupPlacements {
		for _, vm := range grpPlacement.VMMembers {
			memberErr := err
			if hasMemberFault {
				if vmErr := placementFaults.ErrorForVM(vm.Name); vmErr != nil {
					memberErr = vmErr
				} else {
					memberErr = errors.New("group placement failed because another member could not be placed")
				}
			}
			pkgcond.MarkError(
				getOrAddVMMemberStatus(grpPlacement.VMGroup, vm),
				vmopv1.VirtualMachineGroupMemberConditionPlacementReady,
				vmopv1.VirtualMachineGroupMemberPendingPlacementReason,
				memberErr)
		}
	}
}

func setVMPlacementReadyCondErr(
	vmGroup *vmopv1.VirtualMachineGroup,
	vm *vmopv1.VirtualMachine,
	err error) {

	memberStatus := getOrAddVMMemberStatus(vmGroup, vm)
	pkgcond.MarkError(
		memberStatus,
		vmopv1.VirtualMachineGroupMemberConditionPlacementReady,
		"NotReady",
		err)
}

func (vs *vSphereVMProvider) vmGroupGetVMCreatePrereqs(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client) (*VMCreateArgs, error) {

	// This reuses parts of the VM controller driven create VM path to
	// generate the VM's placement ConfigSpec. Later, we should work on
	// reducing the duplication here.

	createArgs := &VMCreateArgs{}

	{
		// Partial vmCreateGetPrereqs():

		if err := vs.vmCreateGetVirtualMachineClass(vmCtx, createArgs); err != nil {
			return nil, err
		}

		if err := vs.vmCreateGetVirtualMachineImage(vmCtx, createArgs); err != nil {
			return nil, err
		}

		if err := vs.vmCreateGetSetResourcePolicy(vmCtx, createArgs); err != nil {
			return nil, err
		}

		if err := vs.vmCreateGetStoragePrereqs(vmCtx, vcClient, createArgs); err != nil {
			return nil, err
		}
	}

	// TODO: Networking, what else?

	return createArgs, nil
}

func (vs *vSphereVMProvider) vmGroupGetVMPlacementConfigSpec(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	createArgs *VMCreateArgs) (*vimtypes.VirtualMachineConfigSpec, error) {

	if err := vs.vmCreateGenConfigSpec(vmCtx, vcClient, createArgs); err != nil {
		return nil, err
	}

	{
		// Partial vmCreateDoPlacement():

		if pkgcfg.FromContext(vmCtx).Features.VSpherePolicies {
			if err := vmconfpolicy.Reconcile(
				pkgctx.WithRestClient(vmCtx, vcClient.RestClient()),
				vs.k8sClient,
				vcClient.Client.VimClient(),
				vmCtx.VM,
				vmCtx.MoVM,
				&createArgs.ConfigSpec); err != nil {

				return nil, fmt.Errorf(
					"failed to reconcile vSphere policies for placement: %w", err)
			}
		}

		if pkgcfg.FromContext(vmCtx).Features.HostLocalStorage {
			// This only checks that no host-local PVC is waiting to bind to a
			// host it was already given. Group placement always asks for a
			// host recommendation, so whether one is needed does not matter.
			// The VirtualMachineGroup controller does not watch PVCs, so the
			// error is returned as is and the group is retried with backoff.
			if _, err := hostLocalPlacementNeeded(
				createArgs.HostLocalPVCs); err != nil {
				return nil, err
			}
		}

		// The same ConfigSpec as for a VM placed on its own. PlaceVmsXCluster
		// keeps a disk named by its existing datastore path where it is and
		// only recommends hosts that can reach it.
		placementConfigSpec, err := vs.vmCreatePlacementConfigSpec(
			vmCtx, vcClient, createArgs)
		if err != nil {
			return nil, err
		}

		return &placementConfigSpec, nil
	}
}

func (vs *vSphereVMProvider) vmGroupDoPlacement(
	ctx context.Context,
	vcClient *vcclient.Client,
	namespace string,
	placementArgs *vmGroupPlacementArgs) (map[string]placement.Result, error) {

	return placement.GroupPlacement(
		ctx,
		vs.k8sClient,
		vcClient.VimClient(),
		vcClient.Finder(),
		namespace,
		placementArgs.childResourcePoolName,
		placementArgs.vmPlacementInputs,
	)
}

func applyPlacementResultsToGroups(
	results map[string]placement.Result,
	groupPlacements []providers.VMGroupPlacement) error {

	for _, grpPlacement := range groupPlacements {
		vmGroup := grpPlacement.VMGroup

		for _, vm := range grpPlacement.VMMembers {
			result, ok := results[vm.Name]
			if !ok {
				return fmt.Errorf("no placement result for VM %s in group %s", vm.Name, vmGroup.Name)
			}

			memberStatus := getOrAddVMMemberStatus(vmGroup, vm)
			memberStatus.Placement = placeResultToGroupMemberPlacement(&result)
			// TODO: Clear this on failure for the root group
			pkgcond.MarkTrue(memberStatus, vmopv1.VirtualMachineGroupMemberConditionPlacementReady)
		}
	}

	return nil
}

// getVMMemberStatus returns the VM's member status in the group's status, or
// nil if the group has none for the VM.
func getVMMemberStatus(
	vmGroup *vmopv1.VirtualMachineGroup,
	vm *vmopv1.VirtualMachine) *vmopv1.VirtualMachineGroupMemberStatus {

	for i, m := range vmGroup.Status.Members {
		if m.Kind == vmKind && m.Name == vm.Name && m.UID == vm.UID {
			return &vmGroup.Status.Members[i]
		}
	}

	return nil
}

func getOrAddVMMemberStatus(
	vmGroup *vmopv1.VirtualMachineGroup,
	vm *vmopv1.VirtualMachine) *vmopv1.VirtualMachineGroupMemberStatus {

	if memberStatus := getVMMemberStatus(vmGroup, vm); memberStatus != nil {
		return memberStatus
	}

	vmGroup.Status.Members = append(vmGroup.Status.Members,
		vmopv1.VirtualMachineGroupMemberStatus{
			Name: vm.Name,
			Kind: vmKind,
			UID:  vm.UID,
		},
	)

	return &vmGroup.Status.Members[len(vmGroup.Status.Members)-1]
}

// invalidateGroupMemberPlacement sets the VM's PlacementReady condition in the
// given group's status to false with the given reason and message, so the
// group controller places the VM again. The status is patched with an
// optimistic lock, since the group controller also writes the members list.
// Nothing is written if the group has no member status for the VM.
func (vs *vSphereVMProvider) invalidateGroupMemberPlacement(
	vmCtx pkgctx.VirtualMachineContext,
	vmg *vmopv1.VirtualMachineGroup,
	reason, msg string) error {

	base := vmg.DeepCopy()

	memberStatus := getVMMemberStatus(vmg, vmCtx.VM)
	if memberStatus == nil {
		return nil
	}

	pkgcond.MarkFalse(
		memberStatus,
		vmopv1.VirtualMachineGroupMemberConditionPlacementReady,
		reason,
		"%s",
		msg)

	return vs.k8sClient.Status().Patch(
		vmCtx,
		vmg,
		ctrlclient.MergeFromWithOptions(
			base,
			ctrlclient.MergeFromWithOptimisticLock{}))
}

// volumeNotAccessibleFromZoneReason is the reason of a group member's
// PlacementReady condition when its PVCs do not allow the zone its group
// placement chose.
const volumeNotAccessibleFromZoneReason = "VolumeNotAccessibleFromZone"

// vmGroupCheckPVCZones returns an error if the VM must not be created yet in
// the zone that its group placement chose, zoneName, because of its PVCs.
//
// The member's placement is kept in the group's status until the member is
// created, and a PVC may be added to the VM in the meantime. This applies the
// same limits as for a VM placed on its own: an Immediate PVC must be Bound, so
// that the zones it is accessible from are known, and the zone must be one that
// all of the PVCs allow.
//
// If the PVCs allow other zones, the member's PlacementReady condition in the
// group's status is set to false, so the group controller places it again. The
// placement is left as is when a new one could not help: while an Immediate PVC
// is not Bound, when no zone satisfies all of the PVCs, and when the VM's zone
// label pins it to a zone the PVCs do not allow.
func (vs *vSphereVMProvider) vmGroupCheckPVCZones(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs,
	vmg *vmopv1.VirtualMachineGroup,
	zoneName string) error {

	pvcZones, err := kubeutil.GetPVCZoneConstraints(
		createArgs.Storage.StorageClasses,
		createArgs.Storage.PVCs,
		vmCtx.VM.Name)
	if err != nil {
		return fmt.Errorf("failed to get VM PVC zone constraints: %w", err)
	}

	if pvcZones.Len() == 0 || pvcZones.Has(zoneName) {
		return nil
	}

	allowed := strings.Join(sets.List(pvcZones), ",")

	if label := vmCtx.VM.Labels[corev1.LabelTopologyZone]; label != "" &&
		!pvcZones.Has(label) {

		return fmt.Errorf(
			"VM zone label %q is not one of the zones its PVCs allow: %s",
			label, allowed)
	}

	msg := fmt.Sprintf(
		"group placement zone %q is not one of the zones the VM's PVCs allow: %s",
		zoneName, allowed)

	if err := vs.invalidateGroupMemberPlacement(
		vmCtx, vmg, volumeNotAccessibleFromZoneReason, msg); err != nil {

		return fmt.Errorf(
			"%s, and failed to request a new group placement: %w", msg, err)
	}

	return fmt.Errorf("%s, requested a new group placement", msg)
}

func placeResultToGroupMemberPlacement(
	result *placement.Result) *vmopv1.VirtualMachinePlacementStatus {

	placementStatus := &vmopv1.VirtualMachinePlacementStatus{}
	placementStatus.Zone = result.ZoneName
	placementStatus.Pool = result.PoolMoRef.Value

	if result.HostMoRef != nil {
		placementStatus.Node = result.HostMoRef.Value
	}

	for _, ds := range result.Datastores {
		status := vmopv1.VirtualMachineGroupPlacementDatastoreStatus{
			Name:                             ds.Name,
			ID:                               ds.MoRef.Value,
			URL:                              ds.URL,
			SupportedDiskFormats:             ds.DiskFormats,
			TopLevelDirectoryCreateSupported: ds.TopLevelDirectoryCreateSupported,
		}
		if ds.ForDisk {
			status.DiskKey = ptr.To(ds.DiskKey)
		}

		placementStatus.Datastores = append(placementStatus.Datastores, status)
	}

	return placementStatus
}
