// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package providers

import (
	"context"
	"errors"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vapi/library"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	imgregv1a1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	"github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/client"
)

var (
	// ErrTooManyCreates is returned from the CreateOrUpdateVirtualMachine and
	// CreateOrUpdateVirtualMachineAsync functions when the number of create
	// threads/goroutines have reached the allowed limit.
	ErrTooManyCreates = errors.New("too many creates")

	// ErrReconcileInProgress is returned from the
	// CreateOrUpdateVirtualMachine and DeleteVirtualMachine functions when
	// the VM is still being reconciled in a background thread.
	ErrReconcileInProgress = errors.New("reconcile already in progress")
)

type VMGroupPlacement struct {
	VMGroup   *vmopv1.VirtualMachineGroup
	VMMembers []*vmopv1.VirtualMachine
}

// VirtualMachineProviderInterface is a pluggable interface for VM Providers.
type VirtualMachineProviderInterface interface {
	CreateOrUpdateVirtualMachine(ctx context.Context, vm *vmopv1.VirtualMachine) error
	CreateOrUpdateVirtualMachineAsync(ctx context.Context, vm *vmopv1.VirtualMachine) (<-chan error, error)
	DeleteVirtualMachine(ctx context.Context, vm *vmopv1.VirtualMachine) error
	// CleanupVirtualMachine removes all VM Operator modifications from a vCenter VM
	// without deleting it. This is used when a VM has the skip-delete-platform-resource
	// annotation to ensure the vCenter VM is left in a clean state.
	CleanupVirtualMachine(ctx context.Context, vm *vmopv1.VirtualMachine) error
	PublishVirtualMachine(ctx context.Context, vm *vmopv1.VirtualMachine,
		vmPub *vmopv1.VirtualMachinePublishRequest, cl *imgregv1a1.ContentLibrary, actID string) (string, error)
	GetVirtualMachineGuestHeartbeat(ctx context.Context, vm *vmopv1.VirtualMachine) (vmopv1.GuestHeartbeatStatus, error)
	GetVirtualMachineProperties(ctx context.Context, vm *vmopv1.VirtualMachine, propertyPaths []string) (map[string]any, error)
	GetVirtualMachineFiles(ctx context.Context, vm *vmopv1.VirtualMachine) ([]vimtypes.VirtualMachineFileLayoutExFileInfo, error)
	GetVirtualMachineWebMKSTicket(ctx context.Context, vm *vmopv1.VirtualMachine, pubKey string) (string, error)
	GetVirtualMachineHardwareVersion(ctx context.Context, vm *vmopv1.VirtualMachine) (vimtypes.HardwareVersion, error)
	PlaceVirtualMachineGroup(ctx context.Context, group *vmopv1.VirtualMachineGroup, groupPlacements []VMGroupPlacement) error

	CreateOrUpdateVirtualMachineSetResourcePolicy(ctx context.Context, resourcePolicy *vmopv1.VirtualMachineSetResourcePolicy) error
	DeleteVirtualMachineSetResourcePolicy(ctx context.Context, resourcePolicy *vmopv1.VirtualMachineSetResourcePolicy) error

	// "Infra" related
	UpdateVcPNID(ctx context.Context, vcPNID, vcPort string) error
	UpdateVcCreds(ctx context.Context, data map[string][]byte) error
	ComputeCPUMinFrequency(ctx context.Context) error
	// CPUMinFrequencyMHz returns the minimum CPU frequency, in MHz, that
	// ComputeCPUMinFrequency last cached, or zero if it has not cached one.
	CPUMinFrequencyMHz() uint64

	GetItemFromLibraryByName(ctx context.Context, contentLibrary, itemName string) (*library.Item, error)
	GetItemFromInventoryByName(ctx context.Context, contentLibrary, itemName string) (object.Reference, error)
	ContainsExtraConfigEntry(ctx context.Context, objVM *object.VirtualMachine, key, value string) (bool, error)

	UpdateContentLibraryItem(ctx context.Context, itemID, newName string, newDescription *string) error
	SyncVirtualMachineImage(ctx context.Context, cli, vmi ctrlclient.Object) error

	GetTasksByActID(ctx context.Context, vm *vmopv1.VirtualMachine, actID string) (tasksInfo []vimtypes.TaskInfo, retErr error)

	// DoesProfileSupportEncryption returns true if the specified profile
	// supports encryption by checking whether or not the underlying policy
	// contains any IOFILTERs.
	DoesProfileSupportEncryption(ctx context.Context, profileID string) (bool, error)

	// GetStoragePolicyStatus returns the status information for a given
	// storage policy.
	GetStoragePolicyStatus(ctx context.Context, profileID string) (infrav1.StoragePolicyStatus, error)

	// VSphereClient returns the provider's vSphere client.
	VSphereClient(context.Context) (*client.Client, error)

	// DeleteSnapshot deletes a snapshot from a virtual machine.
	DeleteSnapshot(ctx context.Context, vmSnapshot *vmopv1.VirtualMachineSnapshot,
		vm *vmopv1.VirtualMachine, removeChildren bool, consolidate *bool) (bool, error)
	// GetSnapshotSize returns the size of a snapshot.
	GetSnapshotSize(ctx context.Context, vmSnapshotName string, vm *vmopv1.VirtualMachine) (int64, error)
	// SyncVMSnapshotTreeStatus syncs the VM's current and root snapshots status.
	SyncVMSnapshotTreeStatus(ctx context.Context, vm *vmopv1.VirtualMachine) error

	// GetEnvironmentBrowserInventory reads inventory through the property collector,
	// without issuing EnvironmentBrowser RPCs.
	GetEnvironmentBrowserInventory(ctx context.Context, clusterMoID string) (EnvironmentBrowserInventory, error)

	// GetVirtualMachineConfigTarget returns the vSphere cluster's
	// EnvironmentBrowser QueryConfigTarget and QueryConfigOptionDescriptor
	// results for the cluster identified by clusterMoID.
	GetVirtualMachineConfigTarget(ctx context.Context, clusterMoID string) (*vimtypes.ConfigTarget, []vimtypes.VirtualMachineConfigOptionDescriptor, error)

	// QueryConfigOptionEx returns the VirtualMachineConfigOption for a given
	// cluster and hardware version. The clusterMoID is the managed object ID of
	// the vSphere cluster (e.g. "domain-c1234"). The hardwareVersion is the
	// desired hardware version string (e.g. "vmx-22"). Returns nil without error
	// when no config option is found.
	QueryConfigOptionEx(ctx context.Context, clusterMoID, hardwareVersion string) (*vimtypes.VirtualMachineConfigOption, error)

	// ResolveTagIDs returns the ID of the vCenter tag category with the given
	// name and the IDs of the named tags in that category. The category name
	// is required. Names that do not exist are absent from the returned map.
	// A missing category is not an error: the returned category ID is empty
	// and the map has no entries. The object, which may be nil, is the one
	// being reconciled and is used to correlate the request with vCenter logs.
	ResolveTagIDs(ctx context.Context, obj ctrlclient.Object, category string, names []string) (string, map[string]string, error)
}

// EnvironmentBrowserInventory identifies the inputs to environment discovery.
// Revision changes when cluster membership, host software or hardware changes.
// MinHostVersion and MinHostBuild identify the oldest host software in the cluster.
// MinHostCPUMHz is the lowest CPU frequency across the hosts, or zero if no host
// reports one. MaxHostNumaNodes is the largest NUMA node count on a single host,
// or zero if no host reports one.
type EnvironmentBrowserInventory struct {
	Revision         string
	MinHostVersion   string
	MinHostBuild     uint64
	MinHostCPUMHz    int64
	MaxHostNumaNodes int32
}
