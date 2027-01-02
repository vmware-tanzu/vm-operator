// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package context

import (
	"context"
	"fmt"
	"slices"

	"github.com/go-logr/logr"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
)

type vmContextKey uint8

const (
	// vmRecentTasksContextKey is the context key for
	// setting/getting a []vimtypes.RecentTask slice from a context.
	vmRecentTasksContextKey vmContextKey = iota
	vmTagsContextKey
)

// VirtualMachineContext is the context used for VirtualMachineControllers.
type VirtualMachineContext struct {
	context.Context
	Logger logr.Logger
	VM     *vmopv1.VirtualMachine
	MoVM   mo.VirtualMachine

	// MoResourcePool has the owner and parent of the VM's ResourcePool,
	// MoFolder has the parent of the VM's Folder, and MoHost has the name of
	// the host the VM is registered on. They are fetched with MoVM when an
	// existing VM is updated. Each is nil if it was not fetched or was not
	// returned by vCenter.
	MoResourcePool *mo.ResourcePool
	MoFolder       *mo.Folder
	MoHost         *mo.HostSystem
}

// NewVirtualMachineContext returns a VirtualMachineContext based on existing
// context and VM. When skipVMName is true, the "vmName" value won't be added
// to the logger.
func NewVirtualMachineContext(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	skipVMName ...bool) VirtualMachineContext {

	logger := pkglog.FromContextOrDefault(ctx)
	updatedLogger := false

	// When coming from the VirtualMachine controller, this info is already there
	// so to keep lines shorter don't add it again.
	if len(skipVMName) == 0 || !skipVMName[0] {
		logger = logger.WithValues("vmName", vm.NamespacedName())
		updatedLogger = true
	}

	if vm.Status.UniqueID != "" {
		logger = logger.WithValues("moID", vm.Status.UniqueID)
		updatedLogger = true
	}

	if updatedLogger {
		ctx = logr.NewContext(ctx, logger)
	}

	return VirtualMachineContext{
		Context: ctx,
		Logger:  logger,
		VM:      vm,
	}
}

func (v VirtualMachineContext) String() string {
	if v.VM == nil {
		return ""
	}
	return fmt.Sprintf("%s %s/%s", v.VM.GroupVersionKind(), v.VM.Namespace, v.VM.Name)
}

func (v VirtualMachineContext) IsOffToOn() bool {
	if v.VM == nil {
		return false
	}
	return v.MoVM.Runtime.PowerState != vimtypes.VirtualMachinePowerStatePoweredOn &&
		v.VM.Spec.PowerState == vmopv1.VirtualMachinePowerStateOn
}

func (v VirtualMachineContext) IsOnToOff() bool {
	if v.VM == nil {
		return false
	}
	return v.MoVM.Runtime.PowerState == vimtypes.VirtualMachinePowerStatePoweredOn &&
		v.VM.Spec.PowerState == vmopv1.VirtualMachinePowerStateOff
}

var ignoredTaskDescriptionIDs = []string{
	"com.vmware.wcp.mobility.virtualmachinesimport.create",
}

// Snapshot-related task description IDs that should block VM reconciliation.
var snapshotTaskDescriptionIDs = []string{
	"VirtualMachine.createSnapshot",
	"VirtualMachine.removeSnapshot",
	"VirtualMachine.revertToSnapshot",
}

// HasVMRunningTask returns true if the VM has a running task that should block
// reconciling the VM's desired state.
func HasVMRunningTask(ctx context.Context, checkSharedLock bool) bool {
	for _, t := range GetVMRecentTasks(ctx) {
		if t.State == vimtypes.TaskInfoStateRunning &&
			!slices.Contains(ignoredTaskDescriptionIDs, t.DescriptionId) {

			if t.Entity != nil && checkSharedLock {
				return slices.Contains(t.Locked, *t.Entity)
			}

			return true
		}
	}
	return false
}

// HasVMRunningSnapshotTask returns true if the VM has a running snapshot-related task.
func HasVMRunningSnapshotTask(ctx context.Context) bool {
	for _, t := range GetVMRecentTasks(ctx) {
		if t.State == vimtypes.TaskInfoStateRunning &&
			slices.Contains(snapshotTaskDescriptionIDs, t.DescriptionId) {
			return true
		}
	}
	return false
}

func GetVMRecentTasks(ctx context.Context) []vimtypes.TaskInfo {
	obj := ctx.Value(vmRecentTasksContextKey)
	if obj == nil {
		return nil
	}

	val, ok := obj.([]vimtypes.TaskInfo)
	if !ok {
		return nil
	}

	return val
}

func WithVMRecentTasks(
	parent context.Context,
	taskInfo []vimtypes.TaskInfo) context.Context {

	return context.WithValue(parent, vmRecentTasksContextKey, taskInfo)
}

func WithVMTags(
	parent context.Context,
	tags []string) context.Context {

	return context.WithValue(parent, vmTagsContextKey, tags)
}

func GetVMTags(ctx context.Context) []string {
	obj := ctx.Value(vmTagsContextKey)
	if obj == nil {
		return nil
	}

	val, ok := obj.([]string)
	if !ok {
		return nil
	}

	return val
}
