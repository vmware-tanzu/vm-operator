// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vcenter

import (
	"context"
	"fmt"

	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
)

// VirtualMachineProperties are the properties returned by
// GetVirtualMachineProperties.
type VirtualMachineProperties struct {
	// VM is the VM with the requested properties.
	VM mo.VirtualMachine

	// ResourcePool has the "owner" and "parent" of the VM's ResourcePool.
	ResourcePool *mo.ResourcePool

	// Folder has the "parent" of the VM's Folder.
	Folder *mo.Folder

	// Host has the "name" of the host the VM is registered on.
	Host *mo.HostSystem
}

// GetVirtualMachineProperties fetches the given VM properties, along with the
// "owner" and "parent" properties of the VM's ResourcePool, the "parent"
// property of the VM's Folder, and the "name" property of the VM's host, in a
// single round trip to vCenter.
//
// The vmProps must include "resourcePool" and "parent" for the VM's own
// references to be populated.
//
// The ResourcePool, Folder or Host is nil if vCenter did not return it, such as
// when the VM does not have one or its properties could not be read. That is
// not an error here, so that callers that do not need them may still proceed.
func GetVirtualMachineProperties(
	ctx context.Context,
	vimClient *vim25.Client,
	vmRef vimtypes.ManagedObjectReference,
	vmProps []string) (VirtualMachineProperties, error) {

	const (
		vmType     = string(vimtypes.ManagedObjectTypeVirtualMachine)
		rpType     = string(vimtypes.ManagedObjectTypeResourcePool)
		folderType = string(vimtypes.ManagedObjectTypeFolder)
		hostType   = string(vimtypes.ManagedObjectTypeHostSystem)
	)

	res, err := property.DefaultCollector(vimClient).RetrieveProperties(
		ctx,
		vimtypes.RetrieveProperties{
			SpecSet: []vimtypes.PropertyFilterSpec{{
				PropSet: []vimtypes.PropertySpec{
					{Type: vmType, PathSet: vmProps},
					{Type: rpType, PathSet: []string{"owner", "parent"}},
					{Type: folderType, PathSet: []string{"parent"}},
					{Type: hostType, PathSet: []string{"name"}},
				},
				ObjectSet: []vimtypes.ObjectSpec{{
					Obj: vmRef,
					SelectSet: []vimtypes.BaseSelectionSpec{
						&vimtypes.TraversalSpec{Type: vmType, Path: "resourcePool"},
						&vimtypes.TraversalSpec{Type: vmType, Path: "parent"},
						&vimtypes.TraversalSpec{Type: vmType, Path: "runtime.host"},
					},
				}},
			}},
		})
	if err != nil {
		return VirtualMachineProperties{},
			fmt.Errorf("failed to retrieve properties for VM %s: %w", vmRef.Value, err)
	}

	var (
		moVM     *mo.VirtualMachine
		moRP     *mo.ResourcePool
		moFolder *mo.Folder
		moHost   *mo.HostSystem
	)

	for _, content := range res.Returnval {
		obj, err := mo.ObjectContentToType(content)
		if err != nil {
			if content.Obj == vmRef {
				return VirtualMachineProperties{},
					fmt.Errorf("failed to decode properties for VM %s: %w", vmRef.Value, err)
			}
			pkglog.FromContextOrDefault(ctx).Error(err,
				"Failed to get properties of object related to VM",
				"object", content.Obj)
			continue
		}

		switch o := obj.(type) {
		case mo.VirtualMachine:
			moVM = &o
		case mo.ResourcePool:
			moRP = &o
		case mo.VirtualApp:
			// A VirtualApp is a ResourcePool.
			moRP = &o.ResourcePool
		case mo.Folder:
			moFolder = &o
		case mo.HostSystem:
			moHost = &o
		}
	}

	if moVM == nil {
		return VirtualMachineProperties{},
			fmt.Errorf("no properties returned for VM %s", vmRef.Value)
	}

	return VirtualMachineProperties{
		VM:           *moVM,
		ResourcePool: moRP,
		Folder:       moFolder,
		Host:         moHost,
	}, nil
}
