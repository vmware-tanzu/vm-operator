// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/go-logr/logr"
	"github.com/vmware/govmomi/fault"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/pbm"
	pbmtypes "github.com/vmware/govmomi/pbm/types"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vapi/tags"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	apierrorsutil "k8s.io/apimachinery/pkg/util/errors"
	"k8s.io/apimachinery/pkg/util/sets"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"

	imgregv1a1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha1"
	imgregv1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha2"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	ctxop "github.com/vmware-tanzu/vm-operator/pkg/context/operation"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	vcclient "github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/client"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/clustermodules"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/internal"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/network"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/placement"
	res "github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/resources"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/session"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/storage"
	upgradevm "github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/upgrade/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vmlifecycle"
	"github.com/vmware-tanzu/vm-operator/pkg/topology"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/pkg/util/blobtemplate"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/cource"
	"github.com/vmware-tanzu/vm-operator/pkg/util/paused"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	pkgvol "github.com/vmware-tanzu/vm-operator/pkg/util/volumes"
	clsutil "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/library"
	vmutil "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/vm"
	"github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/watcher"
	vmconfbootoptions "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/bootoptions"
	vmconfcrypto "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/crypto"
	vmconfdirectboot "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/directboot"
	vmconfdiskpromo "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/diskpromo"
	vmconfextraconfig "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/extraconfig"
	vmconfnetworkextraconfig "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/networkextraconfig"
	vmconfpolicy "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/policy"
	vmconfunmanagedvolsreg "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/volumes/unmanaged/register"
)

var (
	ErrSetPowerState            = res.ErrSetPowerState
	ErrUpgradeSchema            = upgradevm.ErrUpgradeSchema
	ErrUpgradeObject            = upgradevm.ErrUpgradeObject
	ErrBackup                   = virtualmachine.ErrBackingUp
	ErrBootstrapReconfigure     = vmlifecycle.ErrBootstrapReconfigure
	ErrBootstrapCustomize       = vmlifecycle.ErrBootstrapCustomize
	ErrReconfigure              = session.ErrReconfigure
	ErrRestart                  = pkgerr.NoRequeueNoErr("restarted vm")
	ErrUpgradeHardwareVersion   = session.ErrUpgradeHardwareVersion
	ErrIsPaused                 = pkgerr.NoRequeueNoErr("is paused")
	ErrHasTask                  = pkgerr.NoRequeueNoErr("has outstanding task")
	ErrPromoteDisks             = vmconfdiskpromo.ErrPromoteDisks
	ErrCreate                   = pkgerr.NoRequeueNoErr("created vm")
	ErrUpdate                   = pkgerr.NoRequeueNoErr("updated vm")
	ErrSnapshotRevert           = pkgerr.NoRequeueNoErr("reverted snapshot")
	ErrPolicyNotReady           = vmconfpolicy.ErrPolicyNotReady
	ErrRegisterVolumes          = vmconfunmanagedvolsreg.ErrPendingRegister
	ErrAddedInstanceStorageVols = pkgerr.NoRequeueNoErr("added instance storage volumes")
)

// VMCreateArgs contains the arguments needed to create a VM on VC.
type VMCreateArgs struct {
	vmlifecycle.CreateArgs
	vmlifecycle.BootstrapData

	VMClass        vmopv1.VirtualMachineClass
	ResourcePolicy *vmopv1.VirtualMachineSetResourcePolicy
	ImageObj       ctrlclient.Object
	ImageSpec      vmopv1.VirtualMachineImageSpec
	ImageStatus    vmopv1.VirtualMachineImageStatus

	Storage               storage.VMStorageData
	HostLocalPVCs         []corev1.PersistentVolumeClaim
	HasInstanceStorage    bool
	ChildResourcePoolName string
	ChildFolderName       string
	ClusterMoRef          vimtypes.ManagedObjectReference

	NetworkDevices []network.Device

	// BlobMetadata is the parsed metadata.json of a blob image. It is nil for
	// every other image type.
	BlobMetadata *blobtemplate.Metadata
}

// TODO: Until we sort out what the Session becomes.
type vmUpdateArgs = session.VMUpdateArgs
type vmResizeArgs = session.VMResizeArgs

var (
	createCountLock       sync.Mutex
	concurrentCreateCount int

	// currentlyReconciling tracks the VMs currently being created in a
	// non-blocking goroutine.
	currentlyReconciling sync.Map

	// SkipVMImageCLProviderCheck skips the checks that a VM Image has a Content Library item provider
	// since a VirtualMachineImage created for a VM template won't have either. This has been broken for
	// a long time but was otherwise masked on how the tests used to be organized.
	SkipVMImageCLProviderCheck = false
)

func (vs *vSphereVMProvider) CreateOrUpdateVirtualMachine(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) error {

	_, err := vs.createOrUpdateVirtualMachine(ctx, vm, false)
	return err
}

func (vs *vSphereVMProvider) CreateOrUpdateVirtualMachineAsync(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) (<-chan error, error) {

	return vs.createOrUpdateVirtualMachine(ctx, vm, true)
}

func (vs *vSphereVMProvider) createOrUpdateVirtualMachine(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	async bool) (chan error, error) {

	logger := pkglog.FromContextOrDefault(ctx)
	logger.V(4).Info("Entering createOrUpdateVirtualMachine")

	if vm.APIVersion == "" || vm.Kind == "" {
		// Updating to controller-runtime v0.22.3 also updates the k8s.io/yaml
		// dependency, which now returns an error when marshalling objects from
		// JSON to YAML if the object's GVK is missing. Since client-go does not
		// set the API Version or Kind when unmarshaling an object from the API
		// server (see https://github.com/kubernetes/client-go/issues/541), this
		// seems like a bug/issue with their interop. Since backup does need to
		// marshal from JSON-to-YAML, ensure the VM's GVK is set correctly early
		// in case others encounter this as well.
		if err := kubeutil.SyncGVKToObject(
			vm,
			vs.k8sClient.Scheme()); err != nil {

			return nil, fmt.Errorf("failed to sync vm gvk: %w", err)
		}
	}

	vmNamespacedName := vm.NamespacedName()

	if _, ok := currentlyReconciling.Load(vmNamespacedName); ok {
		// Do not process the VM again if it is already being reconciled in a
		// goroutine.
		return nil, providers.ErrReconcileInProgress
	}

	vmCtx := pkgctx.NewVirtualMachineContext(
		pkgctx.WithVCOpID(ctx, vm, "createOrUpdateVM"),
		vm,
		true,
	)
	ctx = vmCtx.Context

	client, err := vs.getVcClient(ctx)
	if err != nil {
		return nil, err
	}

	// Set the VC UUID annotation on the VM before attempting creation or
	// update. Among other things, the annotation facilitates differential
	// handling of restore and fail-over operations.
	if vm.Annotations == nil {
		vm.Annotations = make(map[string]string)
	}
	vCenterInstanceUUID := client.VimClient().ServiceContent.About.InstanceUuid
	vm.Annotations[vmopv1.ManagerID] = vCenterInstanceUUID

	// Check to see if the VM can be found on the underlying platform.
	foundVM, err := vs.getVM(vmCtx, client, false)
	if err != nil {
		vmCtx.Logger.Error(err, "failed to find vm")
		return nil, err
	}

	if foundVM != nil {
		// Mark that this is an update operation.
		ctxop.MarkUpdate(vmCtx)

		vmCtx.Logger.V(4).Info("found VM and updating")
		return nil, vs.updateVirtualMachine(vmCtx, foundVM, client)
	}

	// Mark that this is a create operation.
	ctxop.MarkCreate(vmCtx)

	// Do not allow more than N create threads/goroutines.
	//
	// - In blocking create mode, this ensures there are reconciler threads
	//   available to reconcile non-create operations.
	//
	// - In non-blocking create mode, this ensures the number of goroutines
	//   spawned to create VMs does not take up too much memory.
	allowed, decrementConcurrentCreatesFn := vs.vmCreateConcurrentAllowed(vmCtx)
	if !allowed {
		return nil, providers.ErrTooManyCreates
	}

	// cleanupFn tracks the function(s) that must be invoked upon leaving this
	// function during a blocking create or after an async create.
	cleanupFn := decrementConcurrentCreatesFn

	if !async {
		defer cleanupFn()

		vmCtx.Logger.V(4).Info("Doing a blocking create")

		createArgs, err := vs.getCreateArgs(vmCtx, client)
		if err != nil {
			return nil, err
		}

		if _, err := vs.createVirtualMachine(
			vmCtx,
			client,
			createArgs); err != nil {

			return nil, err
		}

		return nil, nil
	}

	if _, ok := currentlyReconciling.LoadOrStore(
		vmNamespacedName,
		struct{}{}); ok {

		// If the VM is already being created in a goroutine, then there is no
		// need to create it again.
		//
		// However, we need to make sure we decrement the number of concurrent
		// creates before returning.
		cleanupFn()
		return nil, providers.ErrReconcileInProgress
	}

	vmCtx.Logger.V(4).Info("Doing a non-blocking create")

	// Update the cleanup function to include indicating a concurrent create is
	// no longer occurring.
	cleanupFn = func() {
		currentlyReconciling.Delete(vmNamespacedName)
		decrementConcurrentCreatesFn()
	}

	var asyncCreateStarted bool
	defer func() {
		// If the async create go routine was started then it will call
		// the cleanupFn when it is done.
		if !asyncCreateStarted {
			cleanupFn()
		}
	}()

	createArgs, err := vs.getCreateArgs(vmCtx, client)
	if err != nil {
		return nil, err
	}

	// Create a copy of the context and replace its VM with a copy to
	// ensure modifications in the goroutine below are not impacted or
	// impact the operations above us in the call stack.
	copyOfCtx := vmCtx
	copyOfCtx.VM = vmCtx.VM.DeepCopy()

	// Start a goroutine to create the VM in the background.
	chanErr := make(chan error)
	go vs.createVirtualMachineAsync(
		copyOfCtx,
		client,
		createArgs,
		chanErr,
		cleanupFn)

	asyncCreateStarted = true

	// Return with the error channel. The VM will be re-enqueued once the create
	// completes with success or failure.
	return chanErr, nil
}

// CleanupVirtualMachine cleans and sanitizes the vSphere VM before it
// is unregistered from Supervisor. This is used when a VM custom
// resource with
// "vmoperator.vmware.com.protected/skip-delete-platform-resource"
// annotation is deleted.
func (vs *vSphereVMProvider) CleanupVirtualMachine(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) error {

	vmNamespacedName := vm.NamespacedName()

	if _, ok := currentlyReconciling.Load(vmNamespacedName); ok {
		// If the VM is already being reconciled in a goroutine then it cannot
		// be cleaned up yet.  Return and requeue.
		return providers.ErrReconcileInProgress
	}

	vmCtx := pkgctx.NewVirtualMachineContext(
		pkgctx.WithVCOpID(ctx, vm, "cleanupVM"),
		vm,
	)
	ctx = vmCtx.Context

	client, err := vs.getVcClient(ctx)
	if err != nil {
		return err
	}

	vcVM, err := vs.getVM(vmCtx, client, false)
	if err != nil {
		return err
	} else if vcVM == nil {
		// VM does not exist, nothing to clean up.
		vmCtx.Logger.Info("VM does not exist in vCenter, skipping cleanup")
		return nil
	}

	// Clean up all VM Operator modifications from the vCenter VM.
	if err := virtualmachine.CleanupVMServiceState(
		vmCtx,
		vcVM); err != nil {

		return fmt.Errorf("failed to cleanup VM service state: %w", err)
	}

	return nil
}

func (vs *vSphereVMProvider) DeleteVirtualMachine(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) error {

	vmNamespacedName := vm.NamespacedName()

	if _, ok := currentlyReconciling.Load(vmNamespacedName); ok {
		// If the VM is already being reconciled in a goroutine then it cannot
		// be deleted yet.
		return providers.ErrReconcileInProgress
	}

	vmCtx := pkgctx.NewVirtualMachineContext(
		pkgctx.WithVCOpID(ctx, vm, "deleteVM"),
		vm,
		true,
	)
	ctx = vmCtx.Context

	client, err := vs.getVcClient(ctx)
	if err != nil {
		return err
	}

	vcVM, err := vs.getVM(vmCtx, client, false)
	if err != nil {
		return err
	} else if vcVM == nil {
		// VM does not exist.
		return vs.postDeleteVirtualMachine(vmCtx, vm)
	}

	if err := vcVM.Properties(
		vmCtx,
		vcVM.Reference(),
		virtualmachine.VMDeletePropertiesSelector,
		&vmCtx.MoVM); err != nil {

		return fmt.Errorf("failed to fetch props when deleting VM: %w", err)
	}

	// Only process connected VMs or if the connection state is empty.
	if cs := vmCtx.MoVM.Summary.Runtime.ConnectionState; cs != "" && cs !=
		vimtypes.VirtualMachineConnectionStateConnected {

		// Return a NoRequeueError so the VM is not requeued for
		// reconciliation.
		//
		// The watcher service ensures that VMs will be reconciled
		// immediately upon their summary.runtime.connectionState value
		// changing.
		//
		// TODO(akutz) Determine if we should surface some type of condition
		//             that indicates this state.
		return fmt.Errorf("failed to delete vm: %w", pkgerr.NoRequeueError{
			Message: fmt.Sprintf("unsupported connection state: %s", cs),
		})
	}

	if paused.ByAdmin(vmCtx.MoVM) {
		if vmCtx.VM.Labels == nil {
			vmCtx.VM.Labels = make(map[string]string)
		}
		vmCtx.VM.Labels[vmopv1.PausedVMLabelKey] = "admin"

		// Throw an error to distinguish from successful deletion.
		return fmt.Errorf("failed to delete vm: %w", pkgerr.NoRequeueError{
			Message: constants.VMPausedByAdminError,
		})
	}

	// If the disk promotion task is still running, try to cancel since it has the
	// VM locked and delete cannot happen while it is running.
	if pkgcfg.FromContext(vmCtx).Features.FastDeploy {
		ctxWithRecentTaskInfo, err := vs.getRecentTaskInfo(vmCtx, client)
		if err != nil {
			return fmt.Errorf("failed to fetch recent tasks: %w", err)
		}
		vmCtx.Context = ctxWithRecentTaskInfo

		for _, t := range pkgctx.GetVMRecentTasks(vmCtx) {
			if t.State == vimtypes.TaskInfoStateRunning &&
				t.DescriptionId == vmconfdiskpromo.PromoteDisksTaskKey {
				task := object.NewTask(vcVM.Client(), t.Task)
				if err := task.Cancel(vmCtx); err != nil {
					return fmt.Errorf("failed to cancel disk promotion task: %w", err)
				}
			}
		}
	}

	if err := virtualmachine.DeleteVirtualMachine(vmCtx, vcVM); err != nil {
		return err
	}

	return vs.postDeleteVirtualMachine(vmCtx, vm)
}

// postDeleteVirtualMachine performs the general cleanup of resources related
// to a VM once the VM has been deleted from, unregistered from, or is otherwise
// gone from, vCenter. It is idempotent.
func (vs *vSphereVMProvider) postDeleteVirtualMachine(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) error {

	// Release any external network interfaces that the VM was associated
	// with. VM Operator does not own or delete those.
	return network.ReleaseAllExternalNetworkInterfaces(ctx, vm, vs.k8sClient)
}

func (vs *vSphereVMProvider) PublishVirtualMachine(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	vmPub *vmopv1.VirtualMachinePublishRequest,
	cl *imgregv1a1.ContentLibrary,
	actID string) (string, error) {

	logger := pkglog.FromContextOrDefault(ctx).WithValues(
		"clName", cl.Namespace+"/"+cl.Name)
	ctx = logr.NewContext(ctx, logger)

	vmCtx := pkgctx.NewVirtualMachineContext(
		pkgctx.WithVCOpID(ctx, vm, "publishVM"),
		vm,
	)
	ctx = vmCtx.Context

	// For CL publishing ensure the activation ID is at the end of the ID
	// so we can correlate this underlying publish task.
	id := ctx.Value(vimtypes.ID{})
	if opID, ok := id.(string); ok {
		opID += "-" + actID
		ctx = context.WithValue(ctx, vimtypes.ID{}, opID)
		vmCtx.Context = ctx
	}

	client, err := vs.getVcClient(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to get vCenter client: %w", err)
	}

	if pkgcfg.FromContext(ctx).Features.InventoryContentLibrary {
		v1a2contentLibrary := &imgregv1.ContentLibrary{}
		objKey := ctrlclient.ObjectKey{
			Name:      vmPub.Spec.Target.Location.Name,
			Namespace: vmPub.Namespace,
		}

		if err := vs.k8sClient.Get(ctx, objKey, v1a2contentLibrary); err != nil {
			return "", fmt.Errorf("failed to get v1a2 content library %v: %w", objKey, err)
		}

		if v1a2contentLibrary.Spec.Type == imgregv1.LibraryTypeInventory {
			var (
				storagePolicyID string
				err             error
			)

			storageClassName := v1a2contentLibrary.Spec.StorageClass
			if storageClassName != "" {
				sc := storagev1.StorageClass{}
				if err := vs.k8sClient.Get(vmCtx, ctrlclient.ObjectKey{Name: storageClassName}, &sc); err != nil {
					return "", fmt.Errorf("failed to get storage class %q: %w", storageClassName, err)
				}
				storagePolicyID, err = kubeutil.GetStoragePolicyIDFromStorageClass(sc)

				if err != nil {
					return "", err
				}
			}
			logger.V(4).Info("Publishing VM as cloned template", "activationID", actID)

			return virtualmachine.CloneVM(vmCtx, client.VimClient(), vmPub, v1a2contentLibrary, storagePolicyID)
		}
	}
	logger.V(4).Info("Publishing VM as OVF", "activationID", actID)

	return virtualmachine.CreateOVF(vmCtx, client.RestClient(), vmPub, cl, actID)
}

func (vs *vSphereVMProvider) GetVirtualMachineGuestHeartbeat(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) (vmopv1.GuestHeartbeatStatus, error) {

	vmCtx := pkgctx.NewVirtualMachineContext(
		pkgctx.WithVCOpID(ctx, vm, "heartbeat"),
		vm,
	)
	ctx = vmCtx.Context

	client, err := vs.getVcClient(ctx)
	if err != nil {
		return "", err
	}

	vcVM, err := vs.getVM(vmCtx, client, true)
	if err != nil {
		return "", err
	}

	status, err := virtualmachine.GetGuestHeartBeatStatus(vmCtx, vcVM)
	if err != nil {
		return "", err
	}

	return status, nil
}

func (vs *vSphereVMProvider) GetVirtualMachineProperties(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	propertyPaths []string) (map[string]any, error) {

	vmCtx := pkgctx.NewVirtualMachineContext(
		pkgctx.WithVCOpID(ctx, vm, "properties"),
		vm,
	)
	ctx = vmCtx.Context

	client, err := vs.getVcClient(vmCtx)
	if err != nil {
		return nil, err
	}

	vcVM, err := vs.getVM(vmCtx, client, true)
	if err != nil {
		return nil, err
	}

	propSet := []vimtypes.PropertySpec{{Type: "VirtualMachine"}}
	if len(propertyPaths) == 0 {
		propSet[0].All = vimtypes.NewBool(true)
	} else {
		propSet[0].PathSet = propertyPaths
	}

	rep, err := property.DefaultCollector(client.VimClient()).RetrieveProperties(
		ctx,
		vimtypes.RetrieveProperties{
			SpecSet: []vimtypes.PropertyFilterSpec{
				{
					ObjectSet: []vimtypes.ObjectSpec{
						{
							Obj: vcVM.Reference(),
						},
					},
					PropSet: propSet,
				},
			},
		})

	if err != nil {
		return nil, err
	}

	if len(rep.Returnval) == 0 {
		return nil, fmt.Errorf("no properties")
	}

	result := map[string]any{}
	for i := range rep.Returnval[0].PropSet {
		dp := rep.Returnval[0].PropSet[i]
		result[dp.Name] = dp.Val
	}

	return result, nil
}

func (vs *vSphereVMProvider) GetVirtualMachineFiles(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) ([]vimtypes.VirtualMachineFileLayoutExFileInfo, error) {

	vmCtx := pkgctx.NewVirtualMachineContext(
		pkgctx.WithVCOpID(ctx, vm, "vmFiles"),
		vm,
	)
	ctx = vmCtx.Context

	client, err := vs.getVcClient(ctx)
	if err != nil {
		return nil, err
	}

	vcVM, err := vs.getVM(vmCtx, client, true)
	if err != nil {
		return nil, err
	}

	var o mo.VirtualMachine
	err = vcVM.Properties(vmCtx, vcVM.Reference(), []string{"layoutEx"}, &o)
	if err != nil {
		return nil, err
	}

	if o.LayoutEx != nil {
		return o.LayoutEx.File, nil
	}

	return nil, nil
}

func (vs *vSphereVMProvider) GetVirtualMachineWebMKSTicket(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	pubKey string) (string, error) {

	vmCtx := pkgctx.NewVirtualMachineContext(
		pkgctx.WithVCOpID(ctx, vm, "webconsole"),
		vm,
	)
	ctx = vmCtx.Context

	client, err := vs.getVcClient(ctx)
	if err != nil {
		return "", err
	}

	vcVM, err := vs.getVM(vmCtx, client, true)
	if err != nil {
		return "", err
	}

	ticket, err := virtualmachine.GetWebConsoleTicket(vmCtx, vcVM, pubKey)
	if err != nil {
		return "", err
	}

	return ticket, nil
}

func (vs *vSphereVMProvider) GetVirtualMachineHardwareVersion(
	ctx context.Context,
	vm *vmopv1.VirtualMachine) (vimtypes.HardwareVersion, error) {

	vmCtx := pkgctx.NewVirtualMachineContext(
		pkgctx.WithVCOpID(ctx, vm, "hwVersion"),
		vm,
	)
	ctx = vmCtx.Context

	client, err := vs.getVcClient(ctx)
	if err != nil {
		return 0, err
	}

	vcVM, err := vs.getVM(vmCtx, client, true)
	if err != nil {
		return 0, err
	}

	var o mo.VirtualMachine
	err = vcVM.Properties(vmCtx, vcVM.Reference(), []string{"config.version"}, &o)
	if err != nil {
		return 0, err
	}

	return vimtypes.ParseHardwareVersion(o.Config.Version)
}

func (vs *vSphereVMProvider) vmCreatePathName(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	createArgs *VMCreateArgs) error {

	if hw := vmCtx.VM.Spec.Hardware; hw == nil || len(hw.Cdrom) == 0 {
		return nil // only needed when deploying ISO library items
	}

	if createArgs.StorageProfileID == "" {
		return nil
	}
	if createArgs.ConfigSpec.Files == nil {
		createArgs.ConfigSpec.Files = &vimtypes.VirtualMachineFileInfo{}
	}
	if createArgs.ConfigSpec.Files.VmPathName != "" {
		return nil
	}

	vc := vcClient.VimClient()

	pc, err := pbm.NewClient(vmCtx, vc)
	if err != nil {
		return err
	}

	ds, err := pc.DatastoreMap(vmCtx, vc, createArgs.ClusterMoRef)
	if err != nil {
		return err
	}

	req := []pbmtypes.BasePbmPlacementRequirement{
		&pbmtypes.PbmPlacementCapabilityProfileRequirement{
			ProfileId: pbmtypes.PbmProfileId{UniqueId: createArgs.StorageProfileID},
		},
	}

	res, err := pc.CheckRequirements(vmCtx, ds.PlacementHub, nil, req)
	if err != nil {
		return err
	}

	hubs := res.CompatibleDatastores()

	if createArgs.HostMoID != "" {
		// The VM is created on the host placement chose, so its home must be
		// on a datastore that host can reach. This matters for host-local
		// storage, whose datastores are each mounted on a single host.
		hubs, err = hubsOnHost(vmCtx, vc, hubs, createArgs.HostMoID)
		if err != nil {
			return err
		}
	}

	if len(hubs) == 0 {
		return nil
	}

	hub := hubs[rand.Intn(len(hubs))] //nolint:gosec

	createArgs.ConfigSpec.Files.VmPathName = (&object.DatastorePath{
		Datastore: ds.Name[hub.HubId],
	}).String()

	vmCtx.Logger.Info("vmCreatePathName", "VmPathName", createArgs.ConfigSpec.Files.VmPathName)

	return nil
}

// hubsOnHost returns the given placement hubs whose datastores are mounted on
// the host with the given managed object ID.
func hubsOnHost(
	ctx context.Context,
	vimClient *vim25.Client,
	hubs []pbmtypes.PbmPlacementHub,
	hostMoID string) ([]pbmtypes.PbmPlacementHub, error) {

	var host mo.HostSystem
	if err := property.DefaultCollector(vimClient).RetrieveOne(
		ctx,
		vimtypes.ManagedObjectReference{
			Type:  string(vimtypes.ManagedObjectTypeHostSystem),
			Value: hostMoID,
		},
		[]string{"datastore"},
		&host); err != nil {

		return nil, fmt.Errorf(
			"failed to get the datastores of host %q: %w", hostMoID, err)
	}

	mounted := sets.New[string]()
	for _, ds := range host.Datastore {
		mounted.Insert(ds.Value)
	}

	onHost := make([]pbmtypes.PbmPlacementHub, 0, len(hubs))
	for _, hub := range hubs {
		if mounted.Has(hub.HubId) {
			onHost = append(onHost, hub)
		}
	}

	return onHost, nil
}

func (vs *vSphereVMProvider) vmCreatePathNameFromDatastoreRecommendation(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs) error {

	if createArgs.ConfigSpec.Files == nil {
		createArgs.ConfigSpec.Files = &vimtypes.VirtualMachineFileInfo{}
	}
	if createArgs.ConfigSpec.Files.VmPathName != "" {
		return nil
	}
	if len(createArgs.Datastores) == 0 {
		return errors.New("no compatible datastores")
	}

	createArgs.ConfigSpec.Files.VmPathName = fmt.Sprintf(
		"[%s] %s/%s.vmx",
		createArgs.Datastores[0].Name,
		vmCtx.VM.UID,
		vmCtx.VM.Name)

	vmCtx.Logger.Info(
		"vmCreatePathName",
		"VmPathName", createArgs.ConfigSpec.Files.VmPathName)

	return nil
}

func (vs *vSphereVMProvider) getCreateArgs(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client) (*VMCreateArgs, error) {

	createArgs, err := vs.vmCreateGetArgs(vmCtx, vcClient)
	if err != nil {
		return nil, err
	}

	if err := vs.vmCreateDoPlacement(vmCtx, vcClient, createArgs); err != nil {
		return nil, err
	}

	if err := vs.vmCreateGetFolderAndRPMoIDs(vmCtx, vcClient, createArgs); err != nil {
		return nil, err
	}

	if pkgcfg.FromContext(vmCtx).Features.FastDeploy {
		if err := vs.vmCreateGetSourceFilePaths(vmCtx, vcClient, createArgs); err != nil {
			return nil, err
		}
		if err := vs.vmCreateDirectBoot(vmCtx, createArgs); err != nil {
			return nil, err
		}
		if err := vs.vmCreatePathNameFromDatastoreRecommendation(vmCtx, createArgs); err != nil {
			return nil, err
		}
	} else {
		if err := vs.vmCreatePathName(vmCtx, vcClient, createArgs); err != nil {
			return nil, err
		}
	}

	if err := vs.vmCreateIsReady(vmCtx, createArgs); err != nil {
		return nil, err
	}

	return createArgs, nil
}

func (vs *vSphereVMProvider) createVirtualMachine(
	ctx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	args *VMCreateArgs) (*object.VirtualMachine, error) {

	moRef, err := vmlifecycle.CreateVirtualMachine(
		ctx,
		vs.k8sClient,
		vcClient.RestClient(),
		vcClient.VimClient(),
		vcClient.Finder(),
		&args.CreateArgs)

	if err != nil {
		ctx.Logger.Error(err, "CreateVirtualMachine failed")
		pkgcond.MarkError(
			ctx.VM,
			vmopv1.VirtualMachineConditionCreated,
			"Error",
			err)

		if pkgcfg.FromContext(ctx).Features.FastDeploy {
			pkgcond.MarkError(
				ctx.VM,
				vmopv1.VirtualMachineConditionPlacementReady,
				"Error",
				err)
		}

		return nil, err
	}

	ctx.VM.Status.UniqueID = moRef.Reference().Value
	pkgcond.MarkTrue(ctx.VM, vmopv1.VirtualMachineConditionCreated)

	if pkgcfg.FromContext(ctx).Features.FastDeploy {
		if zoneName := args.ZoneName; zoneName != "" {
			if ctx.VM.Labels == nil {
				ctx.VM.Labels = map[string]string{}
			}
			ctx.VM.Labels[corev1.LabelTopologyZone] = zoneName
		}
	}

	return object.NewVirtualMachine(vcClient.VimClient(), *moRef), ErrCreate
}

func (vs *vSphereVMProvider) createVirtualMachineAsync(
	ctx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	args *VMCreateArgs,
	chanErr chan error,
	cleanupFn func()) {

	defer func() {
		close(chanErr)
		cleanupFn()
	}()

	moRef, vimErr := vmlifecycle.CreateVirtualMachine(
		ctx,
		vs.k8sClient,
		vcClient.RestClient(),
		vcClient.VimClient(),
		vcClient.Finder(),
		&args.CreateArgs)

	if vimErr != nil {
		ctx.Logger.Error(vimErr, "CreateVirtualMachine failed")
		chanErr <- vimErr
	} else {
		chanErr <- ErrCreate
	}

	objPatch := ctrlclient.MergeFrom(ctx.VM.DeepCopy())

	if vimErr != nil {
		pkgcond.MarkError(
			ctx.VM,
			vmopv1.VirtualMachineConditionCreated,
			"Error",
			vimErr)
	} else {
		if pkgcfg.FromContext(ctx).Features.FastDeploy {
			if zoneName := args.ZoneName; zoneName != "" {
				if ctx.VM.Labels == nil {
					ctx.VM.Labels = map[string]string{}
				}
				ctx.VM.Labels[corev1.LabelTopologyZone] = zoneName
			}
		}

		ctx.VM.Status.UniqueID = moRef.Reference().Value
		pkgcond.MarkTrue(ctx.VM, vmopv1.VirtualMachineConditionCreated)
	}

	if err := vs.k8sClient.Status().Patch(ctx, ctx.VM, objPatch); err != nil {
		ctx.Logger.Error(err, "Failed to patch VM status after create")
		chanErr <- err
	}
}

// VMUpdatePropertiesSelector is the set of VM properties fetched at the start
// of updateVirtualMachine.
var VMUpdatePropertiesSelector = []string{
	"config",
	"guest",
	"layoutEx",
	"recentTask",
	"resourcePool",
	"runtime",
	"snapshot",
	"summary",
	"parent",
}

// VMUpdatePropertiesSelectorFor returns the set of VM properties fetched at
// the start of updateVirtualMachine: VMUpdatePropertiesSelector, plus
// computePolicies when the affinity status feature is enabled. A vCenter
// that does not support computePolicies faults the whole request, so it is
// requested only behind the feature gate.
func VMUpdatePropertiesSelectorFor(ctx context.Context) []string {
	if !virtualmachine.AffinityStatusEnabled(ctx) {
		return VMUpdatePropertiesSelector
	}
	return append(
		slices.Clone(VMUpdatePropertiesSelector),
		watcher.ComputePoliciesPropertyPath)
}

func getReconcileErr(msg string, reconcileErr, err error) error {
	err = fmt.Errorf("failed to reconcile %s: %w", msg, err)
	if reconcileErr == nil {
		return err
	}
	return fmt.Errorf("%w, %w", err, reconcileErr)
}

func errOrReconcileErr(reconcileErr, err error) error {
	if reconcileErr != nil {
		return reconcileErr
	}
	return err
}

// updateVirtualMachine performs the following operations in the stated order:
//
//  1. Fetch properties
//  2. Fetch recent tasks
//  3. Fetch attached tags
//  4. Fetch volume info
//  5. Reconcile status
//  6. Reconcile location
//  7. Reconcile schema upgrade
//  8. Reconcile backup state
//  9. Reconcile snapshot revert
//  10. Reconcile config
//  11. Reconcile power state
//  12. Reconcile snapshot create
func (vs *vSphereVMProvider) updateVirtualMachine(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	vcClient *vcclient.Client) error {

	vmCtx.Logger.V(4).Info("Updating VirtualMachine")

	var reconcileErr error

	//
	// 1. Fetch properties
	//
	if err := vcVM.Properties(
		vmCtx,
		vcVM.Reference(),
		VMUpdatePropertiesSelectorFor(vmCtx),
		&vmCtx.MoVM); err != nil {

		return fmt.Errorf("failed to fetch vm properties: %w", err)
	}

	//
	// 2. Get the recent tasks.
	//
	ctxWithRecentTaskInfo, err := vs.getRecentTaskInfo(vmCtx, vcClient)
	if err != nil {
		return fmt.Errorf("failed to fetch recent tasks: %w", err)
	}
	vmCtx.Context = ctxWithRecentTaskInfo

	//
	// 3. Get the attached tags.
	//
	ctxWithAttachedTags, err := vs.getTags(vmCtx, vcClient)
	if err != nil {
		return fmt.Errorf("failed to fetch vm tags: %w", err)
	}
	vmCtx.Context = ctxWithAttachedTags

	//
	// 4. Get the volume info.
	//
	ctxWithVolumeInfo, err := vs.getVolumeInfo(vmCtx, vcClient)
	if err != nil {
		return fmt.Errorf("failed to fetch volume info: %w", err)
	}
	vmCtx.Context = ctxWithVolumeInfo

	//
	// 5. Reconcile status
	//
	if err := vs.reconcileStatus(vmCtx, vcVM, vcClient); err != nil {
		if pkgerr.IsNoRequeueError(err) {
			return errOrReconcileErr(reconcileErr, err)
		}
		reconcileErr = getReconcileErr("status", reconcileErr, err)
	}

	//
	// 6. Reconcile location
	//
	if err := vs.reconcileLocation(vmCtx, vcClient); err != nil {
		if pkgerr.IsNoRequeueError(err) {
			return errOrReconcileErr(reconcileErr, err)
		}
		reconcileErr = getReconcileErr("location", reconcileErr, err)
	}

	//
	// 7. Reconcile schema upgrade
	//
	//    It is important that this step occurs *after* the status is
	//    reconciled. This is because reconciling the status builds information
	//    used during the schema upgrade to push data back into the spec.
	//
	if err := vs.reconcileSchemaUpgrade(vmCtx); err != nil {
		if pkgerr.IsNoRequeueError(err) {
			return errOrReconcileErr(reconcileErr, err)
		}
		reconcileErr = getReconcileErr("schema upgrade", reconcileErr, err)
	}

	//
	// 8. Reconcile backup state (VKS nodes excluded)
	//
	if err := vs.reconcileBackupState(vmCtx, vcVM); err != nil {
		if pkgerr.IsNoRequeueError(err) {
			return errOrReconcileErr(reconcileErr, err)
		}
		reconcileErr = getReconcileErr("backup state", reconcileErr, err)
	}

	features := pkgcfg.FromContext(vmCtx.Context).Features

	//
	// 9. Reconcile snapshot revert
	//
	if features.VMSnapshots {
		if err := vs.reconcileSnapshotRevert(vmCtx, vcVM); err != nil {
			if pkgerr.IsNoRequeueError(err) {
				return errOrReconcileErr(reconcileErr, err)
			}
			reconcileErr = getReconcileErr("snapshot revert", reconcileErr, err)
		}
	}

	//
	// 10. Reconcile config
	//
	if err := vs.reconcileConfig(vmCtx, vcVM, vcClient); err != nil {
		if pkgerr.IsNoRequeueError(err) {
			// When disk registration is pending and VMSnapshots are enabled,
			// annotate any queued snapshots so they don't appear stuck with
			// empty conditions. ReconcileCurrentSnapshot is skipped on this
			// path, so we set the condition here before exiting early.
			if features.VMSnapshots && features.AllDisksArePVCs &&
				!pkgcond.IsTrue(vmCtx.VM, vmconfunmanagedvolsreg.Condition) {
				if setErr := ReconcileSnapshotWaitForCRVCondition(
					vmCtx, vs.k8sClient); setErr != nil {
					reconcileErr = getReconcileErr(
						"snapshot wait-for-crv condition", reconcileErr, setErr)
				}
			}
			return errOrReconcileErr(reconcileErr, err)
		}
		reconcileErr = getReconcileErr("config", reconcileErr, err)

		// Only return the error if the VM is *not* going from powered on to
		// off. This allows a VM to be powered off even if there is a reconfig
		// error.
		if !vmCtx.IsOnToOff() {
			return reconcileErr
		}
	}

	//
	// 11. Reconcile power state
	//
	if err := vs.reconcilePowerState(vmCtx, vcVM); err != nil {
		if pkgerr.IsNoRequeueError(err) {
			return errOrReconcileErr(reconcileErr, err)
		}
		reconcileErr = getReconcileErr("power state", reconcileErr, err)
	}

	//
	// 12. Reconcile snapshot create
	//
	if features.VMSnapshots {
		if err := vs.reconcileCurrentSnapshot(vmCtx, vcVM); err != nil {
			if pkgerr.IsNoRequeueError(err) {
				return errOrReconcileErr(reconcileErr, err)
			}
			reconcileErr = getReconcileErr("snapshot create", reconcileErr, err)
		}
	}

	return reconcileErr
}

// reconcileLocation validates that the VM is within its expected namespace
// ResourcePool and Folder hierarchy. If the VM is found outside this hierarchy,
// all further reconciliation is blocked until the VM is returned to the correct
// location. This prevents unintended changes to VMs that have been manually
// moved in the vCenter inventory.
func (vs *vSphereVMProvider) reconcileLocation(vmCtx pkgctx.VirtualMachineContext, vcClient *vcclient.Client) error {
	vmCtx.Logger.V(4).Info("Reconciling VirtualMachine location")
	if vmCtx.MoVM.ResourcePool == nil {
		return fmt.Errorf("VM is not assigned to any resource pools")
	}
	if vmCtx.MoVM.Parent == nil {
		return fmt.Errorf("VM has no parent folder")
	}

	zoneName := vmCtx.VM.Status.Zone
	if zoneName == "" {
		vmCtx.Logger.Info("VM has no zone set; skipping location validation")
		return nil
	}

	expectedFolder, expectedRootRPMoID, err := topology.GetNamespaceFolderAndRPMoID(
		vmCtx,
		vs.k8sClient,
		zoneName,
		vmCtx.VM.Namespace,
	)
	if err != nil {
		return fmt.Errorf("failed to get expected namespace resource pool: %w", err)
	}

	isVMInValidRP, err := validateVMResourcePool(vmCtx, expectedRootRPMoID, vcClient)
	if err != nil {
		return fmt.Errorf("failed to validate VM resource pool: %w", err)
	}
	isVMInValidFolder, err := validateVMFolder(vmCtx, expectedFolder, vcClient)
	if err != nil {
		return fmt.Errorf("failed to validate VM folder: %w", err)
	}

	// If the VM is outside its expected RP or Folder hierarchy, block all further
	// reconciliation by returning a NoRequeueError. The VM will not be reconciled
	// again until its inventory location changes.
	if !isVMInValidRP || !isVMInValidFolder {
		var reason string
		switch {
		case !isVMInValidRP && !isVMInValidFolder:
			reason = "ResourcePoolAndFolderMismatch"
		case !isVMInValidRP:
			reason = "ResourcePoolMismatch"
		default:
			reason = "FolderMismatch"
		}
		pkgcond.MarkFalse(
			vmCtx.VM,
			vmopv1.VirtualMachineLocationValid,
			reason,
			"VM was moved to an unexpected ResourcePool or Folder",
		)

		return pkgerr.NoRequeueError{Message: fmt.Sprintf(
			"VM %s/%s relocated outside expected hierarchy: "+
				"expected RP %s got %s, expected folder %s got %s",
			vmCtx.VM.Namespace, vmCtx.VM.Name,
			expectedRootRPMoID, vmCtx.MoVM.ResourcePool.Value,
			expectedFolder, vmCtx.MoVM.Parent.Value,
		)}
	}

	pkgcond.MarkTrue(vmCtx.VM, vmopv1.VirtualMachineLocationValid)
	return nil
}

// validateVMResourcePool checks that the VM resides within the expected
// namespace ResourcePool hierarchy. It accepts the VM being directly in the
// namespace RP or in an immediate child RP (e.g. a VKS workload pool). Only
// one level of depth is validated: deeper nesting is not a supported
// configuration and would not be detected as valid here.
func validateVMResourcePool(
	vmCtx pkgctx.VirtualMachineContext,
	expectedRootRPMoID string,
	vcClient *vcclient.Client) (bool, error) {

	if vmCtx.MoVM.ResourcePool.Value == expectedRootRPMoID {
		return true, nil
	}

	moPool, err := vcenter.GetResourcePoolProperties(
		vmCtx,
		vcClient.VimClient(),
		vmCtx.MoVM.ResourcePool.Value,
	)
	if err != nil {
		return false, err
	}
	if moPool.Parent != nil && moPool.Parent.Value == expectedRootRPMoID {
		return true, nil
	}

	return false, nil
}

// validateVMFolder checks that the VM resides within the expected namespace
// Folder hierarchy. It accepts the VM being directly in the namespace Folder
// or in an immediate child Folder (e.g. a VKS workload folder). Only one
// level of depth is validated: deeper nesting is not a supported configuration
// and would not be detected as valid here.
func validateVMFolder(
	vmCtx pkgctx.VirtualMachineContext,
	expectedFolder string,
	vcClient *vcclient.Client) (bool, error) {

	if vmCtx.MoVM.Parent.Value == expectedFolder {
		return true, nil
	}
	moFolder, err := vcenter.GetFolderProperties(
		vmCtx,
		vcClient.VimClient(),
		vmCtx.MoVM.Parent.Value,
	)
	if err != nil {
		return false, err
	}
	// Accept VMs in an immediate child of the namespace folder (e.g. VKS node folders).
	if moFolder.Parent != nil && moFolder.Parent.Value == expectedFolder {
		return true, nil
	}
	return false, nil
}

func (vs *vSphereVMProvider) reconcileStatus(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	vcClient *vcclient.Client) error {

	vmCtx.Logger.V(4).Info("Reconciling status")

	var (
		networkDeviceKeysToSpecIdxNaming map[int32]int
		networkDeviceKeysToUnitNumber    map[int32]int32
	)
	if vmCtx.MoVM.Config != nil {
		_, networkDeviceKeysToSpecIdxNaming = network.MapEthernetDevicesToSpecIdx(
			vmCtx, vs.k8sClient, vmCtx.MoVM)

		// Observed NIC unit numbers, keyed by device key, for the status
		// path. Gated on the capability: when disabled the map stays nil and
		// status.network.interfaces[i].unitNumber is never written.
		if pkgcfg.FromContext(vmCtx).Features.VMNetworkUnitNumbers {
			networkDeviceKeysToUnitNumber = make(map[int32]int32)
			for _, dev := range vmCtx.MoVM.Config.Hardware.Device {
				if !pkgutil.IsEthernetCard(dev) {
					continue
				}
				if u := dev.GetVirtualDevice().UnitNumber; u != nil {
					networkDeviceKeysToUnitNumber[dev.GetVirtualDevice().Key] = *u
				}
			}
		}
	}

	var computePolicyQuerier vmlifecycle.ComputePolicyQuerier
	if virtualmachine.AffinityStatusEnabled(vmCtx) {
		computePolicyQuerier = vmlifecycle.NewComputePolicyQuerier(
			vcClient.RestClient())
	}

	var homeStoragePolicyQuerier vmlifecycle.HomeStoragePolicyQuerier
	if pkgcfg.FromContext(vmCtx).Features.StoragePolicyMutability {
		homeStoragePolicyQuerier = vmlifecycle.NewHomeStoragePolicyQuerier(
			vcClient.PbmClient())
	}

	return vmlifecycle.ReconcileStatus(
		vmCtx,
		vs.k8sClient,
		vcVM,
		vmlifecycle.ReconcileStatusData{
			ComputePolicyQuerier:             computePolicyQuerier,
			HomeStoragePolicyQuerier:         homeStoragePolicyQuerier,
			NetworkDeviceKeysToSpecIdxNaming: networkDeviceKeysToSpecIdxNaming,
			NetworkDeviceKeysToUnitNumber:    networkDeviceKeysToUnitNumber,
		})
}

func (vs *vSphereVMProvider) getRecentTaskInfo(
	ctx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client) (context.Context, error) {

	if len(ctx.MoVM.RecentTask) == 0 {
		return ctx.Context, nil
	}

	objectSet := make([]vimtypes.ObjectSpec, len(ctx.MoVM.RecentTask))
	for i, ref := range ctx.MoVM.RecentTask {
		objectSet[i].Obj = ref
	}

	// Tasks can expire between fetching recentTask and retrieving their info.
	// Allow missing objects so one expired task does not fail the whole batch.
	pc := property.DefaultCollector(vcClient.VimClient())
	res, err := pc.RetrieveProperties(ctx, vimtypes.RetrieveProperties{
		SpecSet: []vimtypes.PropertyFilterSpec{{
			PropSet: []vimtypes.PropertySpec{{
				Type:    "Task",
				PathSet: []string{"info"},
			}},
			ObjectSet:                     objectSet,
			ReportMissingObjectsInResults: new(true),
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve task info: %w", err)
	}

	logger := pkglog.FromContextOrDefault(ctx)

	// Property collector results need not follow the requested object order.
	// Preserve recentTask order because consumers may act on the first task.
	contents := make(map[vimtypes.ManagedObjectReference]vimtypes.ObjectContent, len(res.Returnval))
	for _, content := range res.Returnval {
		contents[content.Obj] = content
	}

	rt := make([]vimtypes.TaskInfo, 0, len(res.Returnval))
	for _, ref := range ctx.MoVM.RecentTask {
		content, ok := contents[ref]
		if !ok {
			continue
		}

		task, err := mo.ObjectContentToType(content)
		if err != nil {
			if fault.Is(err, &vimtypes.ManagedObjectNotFound{}) {
				continue
			}
			return nil, fmt.Errorf("failed to retrieve task info: %w", err)
		}

		t, ok := task.(mo.Task)
		if !ok {
			return nil, fmt.Errorf("failed to retrieve task info for %s: unexpected object type %T", ref, task)
		}
		rt = append(rt, t.Info)

		logLevel := 4
		if t.Info.State == vimtypes.TaskInfoStateRunning ||
			t.Info.State == vimtypes.TaskInfoStateError {

			logLevel = 2
		}

		if l := logger.V(logLevel); l.Enabled() {
			var descMsg string
			if t.Info.Description != nil {
				descMsg = t.Info.Description.Message
			}

			var completedTime string
			if t.Info.CompleteTime != nil {
				completedTime = t.Info.CompleteTime.String()
			}

			var entity string
			if t.Info.Entity != nil {
				entity = t.Info.Entity.String()
			}

			var startTime string
			if t.Info.StartTime != nil {
				startTime = t.Info.StartTime.String()
			}

			l.Info("VM has task",
				"activationId", t.Info.ActivationId,
				"descriptionId", t.Info.DescriptionId,
				"description", descMsg,
				"cancelable", t.Info.Cancelable,
				"cancelled", t.Info.Cancelled,
				"changeTag", t.Info.ChangeTag,
				"completeTime", completedTime,
				"entity", entity,
				"entityName", t.Info.EntityName,
				"error", t.Info.Error,
				"eventChainId", t.Info.EventChainId,
				"key", t.Info.Key,
				"locked", vimtypes.ToString(t.Info.Locked),
				"name", t.Info.Name,
				"parentTaskKey", t.Info.ParentTaskKey,
				"progress", t.Info.Progress,
				"queueTime", t.Info.QueueTime,
				"reason", t.Info.Reason,
				"result", t.Info.Result,
				"rootTaskKey", t.Info.RootTaskKey,
				"startTime", startTime,
				"state", t.Info.State,
				"task", t.Info.Task)
		}
	}

	if len(rt) > 0 {
		return pkgctx.WithVMRecentTasks(ctx.Context, rt), nil
	}

	return ctx.Context, nil
}

func (vs *vSphereVMProvider) getTags(
	ctx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client) (context.Context, error) {

	var (
		logger = pkglog.FromContextOrDefault(ctx)
		mgr    = tags.NewManager(vcClient.RestClient())
	)

	list, err := mgr.ListAttachedTags(ctx, ctx.MoVM.Reference())
	if err != nil {
		return nil, fmt.Errorf("failed to list vm's attached tags: %w", err)
	}

	if len(list) > 0 {
		logger.Info(
			"Got associated tags for VM",
			"tags", list)
		return pkgctx.WithVMTags(ctx.Context, list), nil
	}

	return ctx.Context, nil
}

func (vs *vSphereVMProvider) getVolumeInfo(
	ctx pkgctx.VirtualMachineContext,
	_ *vcclient.Client) (context.Context, error) { //nolint:unparam

	return pkgvol.WithContext(
		ctx.Context,
		pkgvol.GetVolumeInfoFromVM(ctx.VM, ctx.MoVM),
	), nil
}

func (vs *vSphereVMProvider) reconcileSchemaUpgrade(
	vmCtx pkgctx.VirtualMachineContext) error {

	return upgradevm.ReconcileSchemaUpgrade(
		vmCtx,
		vs.k8sClient,
		vmCtx.VM,
		vmCtx.MoVM)
}

func (vs *vSphereVMProvider) reconcileConfig(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine,
	vcClient *vcclient.Client) error {

	vmCtx.Logger.V(4).Info("Reconciling config")

	if err := verifyConfigInfo(vmCtx); err != nil {
		return err
	}
	if err := verifyConnectionState(vmCtx); err != nil {
		return err
	}
	if err := verifyResourcePool(vmCtx); err != nil {
		return err
	}

	clusterMoRef, err := vcenter.GetResourcePoolOwnerMoRef(
		vmCtx,
		vcVM.Client(),
		vmCtx.MoVM.ResourcePool.Value)
	if err != nil {
		return err
	}

	ses := &session.Session{
		K8sClient:    vs.k8sClient,
		Client:       vcClient.Client,
		Finder:       vcClient.Finder(),
		ClusterMoRef: clusterMoRef,
	}

	getUpdateArgsFn := func() (*vmUpdateArgs, error) {
		return vs.vmUpdateGetArgs(vmCtx)
	}

	getResizeArgsFn := func() (*vmResizeArgs, error) {
		return vs.vmResizeGetArgs(vmCtx)
	}

	return ses.UpdateVirtualMachine(
		vmCtx,
		vcVM,
		getUpdateArgsFn,
		getResizeArgsFn)
}

func (vs *vSphereVMProvider) reconcileBackupState(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine) error {

	vmCtx.Logger.V(4).Info("Reconciling backup state")

	if kubeutil.HasCAPILabels(vmCtx.VM.Labels) &&
		!metav1.HasAnnotation(
			vmCtx.VM.ObjectMeta,
			vmopv1.ForceEnableBackupAnnotation,
		) {

		return nil
	}

	vmCtx.Logger.V(4).Info("Backing up VM Service managed VM")

	diskUUIDToPVC, err := GetAttachedDiskUUIDToPVC(vmCtx, vs.k8sClient)
	if err != nil {
		vmCtx.Logger.Error(err, "failed to get disk uuid to PVC mapping for backup")
		return err
	}

	additionalResources, err := GetAdditionalResourcesForBackup(vmCtx, vs.k8sClient)
	if err != nil {
		vmCtx.Logger.Error(err, "failed to get additional resources for backup")
		return err
	}

	backupOpts := virtualmachine.BackupVirtualMachineOptions{
		VMCtx:               vmCtx,
		VcVM:                vcVM,
		DiskUUIDToPVC:       diskUUIDToPVC,
		AdditionalResources: additionalResources,
		BackupVersion:       fmt.Sprint(time.Now().UnixMilli()),
		ClassicDiskUUIDs:    GetAttachedClassicDiskUUIDs(vmCtx),
	}

	return virtualmachine.BackupVirtualMachine(backupOpts)
}

func (vs *vSphereVMProvider) reconcilePowerState(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine) (retErr error) {

	vmCtx.Logger.V(4).Info("Reconciling power state")

	defer func() {
		SetPowerStateSyncedCondition(vmCtx, retErr)
	}()

	if err := verifyConnectionState(vmCtx); err != nil {
		return err
	}
	if err := verifyResourcePool(vmCtx); err != nil {
		return err
	}

	// Check if the VM's power state should be delayed by a parent group.
	if pkgcfg.FromContext(vmCtx).Features.VMGroups &&
		(vmCtx.VM.Spec.PowerState == vmopv1.VirtualMachinePowerStateOn ||
			vmCtx.VM.Spec.PowerState == vmopv1.VirtualMachinePowerStateOff) {
		if val := vmCtx.VM.Annotations[pkgconst.ApplyPowerStateTimeAnnotation]; val != "" {
			when, err := time.Parse(time.RFC3339Nano, val)
			if err != nil {
				vmCtx.Logger.Error(err,
					"Failed to parse apply power state time from annotation",
					"annotationKey", pkgconst.ApplyPowerStateTimeAnnotation,
					"annotationValue", val)
				return err
			}
			if when.After(time.Now().UTC()) {
				// Apply power state time has not yet arrived.
				// Requeue the request with a delay of the remaining time.
				vmCtx.Logger.Info(
					"Skipping power state as the time has not yet arrived",
					"applyPowerStateTime", when)
				return pkgerr.RequeueError{
					After: time.Until(when),
				}
			}
			// Apply power state time has arrived. Remove the stale annotation
			// and continue the power state change.
			delete(vmCtx.VM.Annotations, pkgconst.ApplyPowerStateTimeAnnotation)
		}
	}

	if isVMPaused(vmCtx) {
		return ErrIsPaused
	}
	if pkgctx.HasVMRunningTask(vmCtx, false) {
		return ErrHasTask
	}

	const (
		hard    = vmopv1.VirtualMachinePowerOpModeHard
		soft    = vmopv1.VirtualMachinePowerOpModeSoft
		trySoft = vmopv1.VirtualMachinePowerOpModeTrySoft
	)

	var (
		setPowerState     bool
		powerOpMode       vmopv1.VirtualMachinePowerOpMode
		currentPowerState vmopv1.VirtualMachinePowerState
		desiredPowerState = vmCtx.VM.Spec.PowerState
	)

	// Translate the VM's current power state into the VM Op power state
	// value.
	currentPowerState = vmopv1util.ConvertPowerState(vmCtx.Logger,
		vmCtx.MoVM.Summary.Runtime.PowerState)

	switch desiredPowerState {

	case vmopv1.VirtualMachinePowerStateOn:

		if currentPowerState == vmopv1.VirtualMachinePowerStateOn {
			// Check to see if a possible restart is required.
			// Please note a VM may only be restarted if it is powered on.
			if vmCtx.VM.Spec.NextRestartTime == "" {
				return nil
			}

			// If non-empty, the value of spec.nextRestartTime is guaranteed
			// to be a valid RFC3339Nano timestamp due to the webhooks,
			// however, we still check for the error due to testing that may
			// not involve webhooks.
			nextRestartTime, err := time.Parse(
				time.RFC3339Nano, vmCtx.VM.Spec.NextRestartTime)
			if err != nil {
				return fmt.Errorf(
					"spec.nextRestartTime %q cannot be parsed with %q %w",
					vmCtx.VM.Spec.NextRestartTime, time.RFC3339Nano, err)
			}

			result, err := vmutil.RestartAndWait(
				logr.NewContext(vmCtx, vmCtx.Logger),
				vcVM.Client(),
				vmutil.ManagedObjectFromObject(vcVM),
				false,
				nextRestartTime,
				vmutil.ParsePowerOpMode(string(vmCtx.VM.Spec.RestartMode)))
			if err != nil {
				return err
			}
			if result.AnyChange() {
				lastRestartTime := metav1.NewTime(nextRestartTime)
				vmCtx.VM.Status.LastRestartTime = &lastRestartTime

				return ErrRestart
			}

			return nil
		}

		powerOpMode = hard

		for k, v := range vmCtx.VM.Annotations {
			if strings.HasPrefix(k, vmopv1.CheckAnnotationPowerOn+"/") {
				vmCtx.Logger.Info(
					"Skipping poweron due to annotation",
					"annotationKey", k, "annotationValue", v)
				return nil
			}
		}

		setPowerState = true

	case vmopv1.VirtualMachinePowerStateOff:
		powerOpMode = vmCtx.VM.Spec.PowerOffMode
		switch currentPowerState {
		case vmopv1.VirtualMachinePowerStateOn:
			setPowerState = true
		case vmopv1.VirtualMachinePowerStateSuspended:
			setPowerState = vmCtx.VM.Spec.PowerOffMode == hard ||
				vmCtx.VM.Spec.PowerOffMode == trySoft
		case vmopv1.VirtualMachinePowerStateOff:
			// The VM is already powered off.
		}

	case vmopv1.VirtualMachinePowerStateSuspended:
		powerOpMode = vmCtx.VM.Spec.SuspendMode
		setPowerState = currentPowerState == vmopv1.VirtualMachinePowerStateOn

	}

	if setPowerState {
		err := res.NewVMFromObject(vcVM).SetPowerState(
			vmCtx,
			currentPowerState,
			vmCtx.VM.Spec.PowerState,
			powerOpMode)

		if errors.Is(err, ErrSetPowerState) &&
			desiredPowerState == vmopv1.VirtualMachinePowerStateOn {

			if vmCtx.VM.Annotations == nil {
				vmCtx.VM.Annotations = map[string]string{}
			}
			vmCtx.VM.Annotations[vmopv1.FirstBootDoneAnnotation] = "true"
		}

		return err
	}

	return nil
}

// SetPowerStateSyncedCondition sets the VirtualMachinePowerStateSynced
// condition based on the outcome of this reconcile's attempt (in
// reconcilePowerState) to converge spec.powerState. It runs after
// reconcileStatusPowerState (pkg/providers/vsphere/vmlifecycle/update_status.go)
// has already refreshed vmCtx.VM.Status.PowerState earlier in the same pass,
// so comparing status against spec here reflects this pass's pre-op state for
// every exit path of reconcilePowerState, including its early returns.
// Exported so its branches can be unit tested with a synthetic error, since
// vcsim cannot produce a real NoCompatibleHost/autoevac task fault.
func SetPowerStateSyncedCondition(vmCtx pkgctx.VirtualMachineContext, err error) {
	// ErrSetPowerState is a NoRequeueNoErr sentinel: SetPowerState returns it
	// when the power op it just performed actually changed the VM's power
	// state, i.e. success, not failure.
	if vmCtx.VM.Status.PowerState == vmCtx.VM.Spec.PowerState || errors.Is(err, ErrSetPowerState) {
		c := pkgcond.TrueCondition(vmopv1.VirtualMachinePowerStateSynced)
		c.Reason = "Synced"
		c.Message = string(vmCtx.VM.Spec.PowerState)
		pkgcond.Set(vmCtx.VM, c)
		return
	}

	if pkgcfg.FromContext(vmCtx).Features.VMEviction && errors.Is(err, vmutil.ErrInfraMaintenanceFault) {
		pkgcond.MarkFalse(
			vmCtx.VM,
			vmopv1.VirtualMachinePowerStateSynced,
			vmopv1.VirtualMachineInfraInMaintenanceReason,
			"Unable to reconcile virtual machine power state because the underlying infrastructure is in maintenance")
		return
	}

	pkgcond.MarkFalse(
		vmCtx.VM,
		vmopv1.VirtualMachinePowerStateSynced,
		"NotSynced",
		"spec.powerState=%s != status.powerState=%s",
		vmCtx.VM.Spec.PowerState, vmCtx.VM.Status.PowerState)
}

func (vs *vSphereVMProvider) reconcileCurrentSnapshot(
	vmCtx pkgctx.VirtualMachineContext,
	vcVM *object.VirtualMachine) error {

	vmCtx.Logger.V(4).Info("Reconciling current snapshot")

	return ReconcileCurrentSnapshot(vmCtx, vs.k8sClient, vcVM)
}

func verifyConfigInfo(vmCtx pkgctx.VirtualMachineContext) error {
	if vmCtx.MoVM.Config == nil {
		return pkgerr.NoRequeueError{
			Message: "nil config info",
		}
	}
	return nil
}

func verifyConnectionState(vmCtx pkgctx.VirtualMachineContext) error {
	// Only reconcile connected VMs or if the connection state is empty.
	if cs := vmCtx.MoVM.Summary.Runtime.ConnectionState; cs != "" && cs !=
		vimtypes.VirtualMachineConnectionStateConnected {

		// Return a NoRequeueError so the VM is not requeued for
		// reconciliation.
		//
		// The watcher service ensures that VMs will be reconciled
		// immediately upon their summary.runtime.connectionState value
		// changing.
		//
		// TODO(akutz) Determine if we should surface some type of condition
		//             that indicates this state.
		return pkgerr.NoRequeueError{
			Message: fmt.Sprintf("unsupported connection state: %s", cs),
		}
	}

	return nil
}

func verifyResourcePool(vmCtx pkgctx.VirtualMachineContext) error {
	if vmCtx.MoVM.ResourcePool == nil {
		// Same error as govmomi VirtualMachine::ResourcePool().
		return pkgerr.NoRequeueError{
			Message: "VM does not belong to a resource pool",
		}
	}
	return nil
}

// vmCreateDoPlacement determines placement of the VM prior to creating the VM
// on VC. If VM has a group name specified, placement is determined by group.
func (vs *vSphereVMProvider) vmCreateDoPlacement(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	createArgs *VMCreateArgs) (retErr error) {

	defer func() {
		if retErr != nil {
			pkgcond.MarkError(
				vmCtx.VM,
				vmopv1.VirtualMachineConditionPlacementReady,
				"NotReady",
				retErr)
		} else {
			pkgcond.MarkTrue(
				vmCtx.VM,
				vmopv1.VirtualMachineConditionPlacementReady)
		}
	}()

	if pkgcfg.FromContext(vmCtx).Features.VSpherePolicies {
		if err := vmconfpolicy.Reconcile(
			pkgctx.WithRestClient(vmCtx, vcClient.RestClient()),
			vs.k8sClient,
			vcClient.Client.VimClient(),
			vmCtx.VM,
			vmCtx.MoVM,
			&createArgs.ConfigSpec); err != nil {

			return fmt.Errorf(
				"failed to reconcile vSphere policies for placement: %w", err)
		}
	}

	if pkgcfg.FromContext(vmCtx).Features.VMGroups &&
		vmCtx.VM.Spec.GroupName != "" {

		// First update and check if the VM is linked to its group.
		if err := vmopv1util.UpdateGroupLinkedCondition(
			vmCtx,
			vmCtx.VM,
			vs.k8sClient,
		); err != nil {
			return fmt.Errorf("failed to update VM group linked condition: %w", err)
		}

		if !pkgcond.IsTrue(
			vmCtx.VM,
			vmopv1.VirtualMachineGroupMemberConditionGroupLinked,
		) {
			return ErrVMNotLinkedToGroup
		}

		// Place the VM via its group when it has no zone label, or (with
		// VMAffinityDuringExecution enabled) when it is a zone-labeled non-VKS
		// VM so it can still benefit from DRS host recommendations. Zone-labeled
		// VKS nodes, and any zone-labeled VM when the feature is disabled, use
		// the regular placement flow to honor the zone override.
		zoneName := vmCtx.VM.Labels[corev1.LabelTopologyZone]
		useGroupPlacement := zoneName == "" ||
			(pkgcfg.FromContext(vmCtx).Features.VMAffinityDuringExecution &&
				!kubeutil.HasCAPILabels(vmCtx.VM.Labels))

		if useGroupPlacement {
			vmCtx.Logger.Info(
				"Getting VM placement result from its group",
				"groupName", vmCtx.VM.Spec.GroupName)

			return vs.vmCreateDoPlacementByGroup(vmCtx, vcClient, createArgs)
		}
	}

	var needHostLocalPlacement bool
	if pkgcfg.FromContext(vmCtx).Features.HostLocalStorage {
		need, err := hostLocalPlacementNeeded(createArgs.HostLocalPVCs)
		if err != nil {
			// The only failure is a host-local PVC waiting to bind, and the
			// VM is reconciled again when its PVCs change.
			return pkgerr.NoRequeueNoErr(err.Error())
		}
		needHostLocalPlacement = need
	}

	placementConfigSpec, err := vs.vmCreatePlacementConfigSpec(
		vmCtx, vcClient, createArgs)
	if err != nil {
		return err
	}

	pvcZones, err := kubeutil.GetPVCZoneConstraints(
		createArgs.Storage.StorageClasses,
		createArgs.Storage.PVCs,
		vmCtx.VM.Name)
	if err != nil {
		return err
	}

	constraints := placement.Constraints{
		ChildRPName:            createArgs.ChildResourcePoolName,
		Zones:                  pvcZones,
		NeedHostLocalPlacement: needHostLocalPlacement,
	}

	result, err := placement.Placement(
		vmCtx,
		vs.k8sClient,
		vcClient.VimClient(),
		vcClient.Finder(),
		placementConfigSpec,
		constraints)
	if err != nil {
		return err
	}

	return processPlacementResult(vmCtx, vcClient, createArgs, *result)
}

// labelDerivedTags returns the LabelDerivedTags that enable namespace-wide
// label-derived Tags when the tagging API is enabled, and nil otherwise. Create and
// placement have no owned Tags; they use the Tags that already exist.
func (vs *vSphereVMProvider) labelDerivedTags(
	ctx context.Context) *virtualmachine.LabelDerivedTags {

	if !pkgcfg.FromContext(ctx).Features.TaggingAPI {
		return nil
	}
	return &virtualmachine.LabelDerivedTags{Client: vs.k8sClient}
}

// vmCreateDoPlacementByGroup places the VM from the group's placement result.
func (vs *vSphereVMProvider) vmCreateDoPlacementByGroup(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	createArgs *VMCreateArgs) error {

	// Should never happen when this function is called, check just in case.
	if vmCtx.VM.Spec.GroupName == "" {
		return pkgerr.NoRequeueError{Message: "VM.Spec.GroupName is empty"}
	}

	var vmg vmopv1.VirtualMachineGroup
	if err := vs.k8sClient.Get(
		vmCtx,
		ctrlclient.ObjectKey{
			Namespace: vmCtx.VM.Namespace,
			Name:      vmCtx.VM.Spec.GroupName,
		},
		&vmg,
	); err != nil {
		return fmt.Errorf("failed to get VM Group object: %w", err)
	}

	var memberStatus vmopv1.VirtualMachineGroupMemberStatus
	for _, m := range vmg.Status.Members {
		if m.Kind == vmCtx.VM.Kind && m.Name == vmCtx.VM.Name && m.UID == vmCtx.VM.UID {
			memberStatus = m
			break
		}
	}

	if !pkgcond.IsTrue(
		&memberStatus,
		vmopv1.VirtualMachineGroupMemberConditionPlacementReady,
	) {
		return pkgerr.NoRequeueError{
			Message: "waiting for group placement",
		}
	}

	placementStatus := memberStatus.Placement
	if placementStatus == nil {
		return fmt.Errorf("group placement status is empty")
	}

	// This should be logged once and helpful to debug group placement issues.
	vmCtx.Logger.Info(
		"VM Group placement is ready",
		"placement", placementStatus,
	)

	// Create a placement result from the group's placement status.
	var result placement.Result
	result.ZoneName = placementStatus.Zone

	if placementStatus.Node != "" {
		result.HostMoRef = &vimtypes.ManagedObjectReference{
			Type:  string(vimtypes.ManagedObjectTypeHostSystem),
			Value: placementStatus.Node,
		}
	}

	if placementStatus.Pool != "" {
		result.PoolMoRef = vimtypes.ManagedObjectReference{
			Type:  string(vimtypes.ManagedObjectTypeResourcePool),
			Value: placementStatus.Pool,
		}
	}

	result.Datastores = make([]placement.DatastoreResult, len(placementStatus.Datastores))
	for i, ds := range placementStatus.Datastores {
		if val := ds.DiskKey; val != nil {
			result.Datastores[i].DiskKey = *val
			result.Datastores[i].ForDisk = true
		}

		result.Datastores[i].MoRef = vimtypes.ManagedObjectReference{
			Type:  string(vimtypes.ManagedObjectTypeDatastore),
			Value: ds.ID,
		}

		result.Datastores[i].Name = ds.Name
		result.Datastores[i].URL = ds.URL
		result.Datastores[i].DiskFormats = ds.SupportedDiskFormats
		result.Datastores[i].TopLevelDirectoryCreateSupported = ds.TopLevelDirectoryCreateSupported
	}

	// InstanceStoragePlacement flag is needed to update the VM's annotations
	// with the selected host for VMs that have instance storage backed volumes.
	// They're likely not supported for group placement. Leave it here for now
	// to keep consistent with the single VM placement workflow.
	if pkgcfg.FromContext(vmCtx).Features.InstanceStorage {
		if vmopv1util.IsInstanceStoragePresent(vmCtx.VM) {
			result.InstanceStoragePlacement = true
		}
	}

	// A VM with host-local storage must be created on the host its group's
	// placement recommended, since that is the host that can reach its
	// volumes. Group placement always asks for a host, so this only guards
	// against a placement status that is missing one.
	if pkgcfg.FromContext(vmCtx).Features.HostLocalStorage {
		need, err := hostLocalPlacementNeeded(createArgs.HostLocalPVCs)
		if err != nil {
			// The only failure is a host-local PVC waiting to bind, and the
			// VM is reconciled again when its PVCs change.
			return pkgerr.NoRequeueNoErr(err.Error())
		}
		result.HostLocalPlacement = need

		// The group's placement may predate a change to the VM's volumes, so
		// confirm the host it chose can still reach them.
		if need && result.HostMoRef != nil {
			if err := vs.vmGroupCheckHostLocalPlacement(
				vmCtx,
				vcClient.VimClient(),
				createArgs,
				&vmg,
				result.HostMoRef.Value); err != nil {

				return err
			}
		}
	}

	return processPlacementResult(vmCtx, vcClient, createArgs, result)
}

// processPlacementResult updates the createArgs and VM annotations/labels with
// the given placement result.
func processPlacementResult(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	createArgs *VMCreateArgs,
	result placement.Result) error {

	// When VMAffinityDuringExecution is enabled, a zone-labeled non-VKS VM took
	// part in group/DRS placement; the chosen zone must still match its pinned
	// zone label. A mismatch means the VM would be relocated to a different zone,
	// so block placement and surface a condition for the user to reconcile the
	// label with the desired placement. VKS nodes and VMs without a zone label
	// are unaffected.
	if pkgcfg.FromContext(vmCtx).Features.VMAffinityDuringExecution &&
		!kubeutil.HasCAPILabels(vmCtx.VM.Labels) {

		if zoneLabel := vmCtx.VM.Labels[corev1.LabelTopologyZone]; zoneLabel != "" &&
			result.ZoneName != "" && result.ZoneName != zoneLabel {
			return pkgerr.NoRequeueError{
				Message: fmt.Sprintf(
					"placement selected zone %q which differs from the VM zone label %q",
					result.ZoneName, zoneLabel),
			}
		}
	}

	if result.ZoneName != "" {
		if pkgcfg.FromContext(vmCtx).Features.FastDeploy {
			createArgs.ZoneName = result.ZoneName
		} else {
			if vmCtx.VM.Labels == nil {
				vmCtx.VM.Labels = map[string]string{}
			}
			// Note if the VM create fails for some reason, but this label gets updated on the k8s VM,
			// then this is the pre-assigned zone on later create attempts.
			vmCtx.VM.Labels[corev1.LabelTopologyZone] = result.ZoneName
		}
	}

	if result.PoolMoRef.Value != "" {
		createArgs.ResourcePoolMoID = result.PoolMoRef.Value
	}

	if result.HostMoRef != nil {
		createArgs.HostMoID = result.HostMoRef.Value
	}

	if pkgcfg.FromContext(vmCtx).Features.FastDeploy {
		createArgs.DatacenterMoID = vcClient.Datacenter().Reference().Value
		createArgs.Datastores = make([]vmlifecycle.DatastoreRef, len(result.Datastores))
		for i := range result.Datastores {
			createArgs.Datastores[i].DiskKey = result.Datastores[i].DiskKey
			createArgs.Datastores[i].ForDisk = result.Datastores[i].ForDisk
			createArgs.Datastores[i].MoRef = result.Datastores[i].MoRef
			createArgs.Datastores[i].Name = result.Datastores[i].Name
			createArgs.Datastores[i].URL = result.Datastores[i].URL
			createArgs.Datastores[i].DiskFormats = result.Datastores[i].DiskFormats
			createArgs.Datastores[i].TopLevelDirectoryCreateSupported = result.Datastores[i].TopLevelDirectoryCreateSupported
		}
	}

	if result.InstanceStoragePlacement {
		hostMoID := createArgs.HostMoID
		if hostMoID == "" {
			return fmt.Errorf("placement result missing host required for instance storage")
		}

		hostFQDN, err := vcenter.GetESXHostFQDN(vmCtx, vcClient.VimClient(), hostMoID)
		if err != nil {
			return err
		}

		if vmCtx.VM.Annotations == nil {
			vmCtx.VM.Annotations = map[string]string{}
		}
		vmCtx.VM.Annotations[constants.InstanceStorageSelectedNodeMOIDAnnotationKey] = hostMoID
		vmCtx.VM.Annotations[constants.InstanceStorageSelectedNodeAnnotationKey] = hostFQDN
	}

	if result.HostLocalPlacement && createArgs.HostMoID == "" {
		// Nothing is recorded on the VM here. The host chosen for a pending
		// host-local volume is only a candidate until the VM is actually
		// created on it, and placement may be re-entered several times before
		// then. It is stamped onto the VM's host-local PVCs after a successful
		// create instead, which is both the handoff to CNS and how a later
		// reconcile recovers the decision.
		return fmt.Errorf(
			"placement result missing host required for host-local storage")
	}

	return nil
}

// vmCreateGetFolderAndRPMoIDs gets the MoIDs of the Folder and Resource Pool the VM will be created under.
func (vs *vSphereVMProvider) vmCreateGetFolderAndRPMoIDs(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	createArgs *VMCreateArgs) error {

	if createArgs.ResourcePoolMoID == "" {
		// We did not do placement so find this namespace/zone ResourcePool and Folder.

		nsFolderMoID, rpMoID, err := topology.GetNamespaceFolderAndRPMoID(vmCtx, vs.k8sClient,
			vmCtx.VM.Labels[corev1.LabelTopologyZone], vmCtx.VM.Namespace)
		if err != nil {
			return err
		}

		// If this VM has a ResourcePolicy ResourcePool, lookup the child ResourcePool under the
		// namespace/zone's root ResourcePool. This will be the VM's ResourcePool.
		if createArgs.ChildResourcePoolName != "" {
			parentRP := object.NewResourcePool(vcClient.VimClient(),
				vimtypes.ManagedObjectReference{Type: "ResourcePool", Value: rpMoID})

			childRP, err := vcenter.GetChildResourcePool(vmCtx, parentRP, createArgs.ChildResourcePoolName)
			if err != nil {
				return err
			}

			rpMoID = childRP.Reference().Value
		}

		createArgs.ResourcePoolMoID = rpMoID
		createArgs.FolderMoID = nsFolderMoID

	} else {
		// Placement already selected the ResourcePool/Cluster, so we just need this namespace's Folder.
		nsFolderMoID, err := topology.GetNamespaceFolderMoID(vmCtx, vs.k8sClient, vmCtx.VM.Namespace)
		if err != nil {
			return err
		}

		createArgs.FolderMoID = nsFolderMoID
	}

	// If this VM has a ResourcePolicy Folder, lookup the child Folder under the namespace's Folder.
	// This will be the VM's parent Folder in the VC inventory.
	if createArgs.ChildFolderName != "" {
		parentFolder := object.NewFolder(vcClient.VimClient(),
			vimtypes.ManagedObjectReference{Type: "Folder", Value: createArgs.FolderMoID})

		childFolder, err := vcenter.GetChildFolder(vmCtx, parentFolder, createArgs.ChildFolderName)
		if err != nil {
			return err
		}

		createArgs.FolderMoID = childFolder.Reference().Value
	}

	// Now that we know the ResourcePool, use that to look up the CCR.
	clusterMoRef, err := vcenter.GetResourcePoolOwnerMoRef(vmCtx, vcClient.VimClient(), createArgs.ResourcePoolMoID)
	if err != nil {
		return err
	}
	createArgs.ClusterMoRef = clusterMoRef

	return nil
}

// vmCreateGetSourceFilePaths gets paths to the source file(s) used to create
// the VM.
func (vs *vSphereVMProvider) vmCreateGetSourceFilePaths(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	createArgs *VMCreateArgs) error {

	if len(createArgs.Datastores) == 0 {
		return errors.New("no compatible datastores")
	}

	var (
		datacenterID = vs.vcClient.Datacenter().Reference().Value
		datastoreID  = createArgs.Datastores[0].MoRef.Value
		itemID       = createArgs.ImageStatus.ProviderItemID
		itemVersion  = createArgs.ImageStatus.ProviderContentVersion
		profileID    = createArgs.StorageProfileID
		isBlob       = isBlobImageType(createArgs.ImageStatus.Type)
	)

	// Create/patch/get the VirtualMachineImageCache resource.
	obj, err := vmopv1util.EnsureImageCacheLocation(
		vmCtx,
		vs.k8sClient,
		ctrlclient.ObjectKey{
			Namespace: pkgcfg.FromContext(vmCtx).PodNamespace,
			Name:      pkgutil.VMIName(itemID),
		},
		itemID,
		itemVersion,
		datacenterID,
		datastoreID,
		profileID)
	if err != nil {
		return fmt.Errorf(
			"failed to createOrPatch image cache resource: %w", err)
	}

	// Check if the files are cached.
	for i := range obj.Status.Locations {
		l := obj.Status.Locations[i]
		if l.DatacenterID == datacenterID &&
			l.DatastoreID == datastoreID &&
			l.ProfileID == profileID {

			if c := pkgcond.Get(l, vmopv1.ReadyConditionType); c != nil {
				switch c.Status {
				case metav1.ConditionTrue:

					// A location's status does not record the content version
					// of its files. Wait if they are of another version, so a
					// VM does not mix the boot arguments of one version with
					// the files of another.
					if isBlob && !cachedFilesHaveVersion(
						l.Files, obj.Name, profileID, itemVersion) {

						vmCtx.Logger.Info(
							"cached files are of another content version",
							"files", l.Files,
							"expectedContentVersion", itemVersion)
						break
					}

					// Verify the files are still cached. If the files are
					// found to no longer exist, a reconcile request is enqueued
					// for the VMI cache object.
					filesReady, err := vs.vmCreateGetSourceFilePathsVerify(
						vmCtx,
						vcClient,
						obj,
						l.Files)
					if err != nil {
						return err
					}

					if filesReady {
						// The location has the cached files.
						vmCtx.Logger.Info("got source files", "files", l.Files)

						createArgs.CachedFileNames = map[string]string{}

						for i := range l.Files {
							id := l.Files[i].ID

							if name := l.Files[i].Name; name != "" {
								createArgs.CachedFileNames[name] = id
							}

							switch {
							case isBlob:
								// The files of a blob image are referenced by
								// the direct boot info, not copied or attached
								// to the VM.
							case strings.EqualFold(".vmdk", path.Ext(id)):
								createArgs.DiskPaths = append(
									createArgs.DiskPaths, id)
							default:
								createArgs.FilePaths = append(
									createArgs.FilePaths, id)
							}
						}

						vmCtx.Logger.Info("got cached file names",
							"cachedFileNames", createArgs.CachedFileNames)

						readyCond := pkgcond.TrueCondition(vmopv1.VirtualMachineConditionImageCacheReady)
						readyCond.Message = fmt.Sprintf(
							"VirtualMachineImageCache location %s:%s was ready at %s",
							datacenterID, datastoreID, c.LastTransitionTime.Format(time.RFC3339))
						pkgcond.Set(vmCtx.VM, readyCond)

						return nil
					}

				case metav1.ConditionFalse:
					// The files could not be cached at that location.
					return fmt.Errorf("failed to cache files: %s", c.Message)
				case metav1.ConditionUnknown:
					// The files are not cached yet at this location.
				}
			}
		}
	}

	// The cached files are not yet ready. Include the reason if the hardware
	// stage failed, because the files may never be cached in that case.
	message := "cached files not ready"
	if pkgcond.IsFalse(
		obj,
		vmopv1.VirtualMachineImageCacheConditionHardwareReady) {

		message = fmt.Sprintf(
			"%s: failed to get hardware: %s",
			message,
			pkgcond.GetMessage(
				obj,
				vmopv1.VirtualMachineImageCacheConditionHardwareReady))
	}

	return pkgerr.VMICacheNotReadyError{
		Message:      message,
		Name:         obj.Name,
		DatacenterID: datacenterID,
		DatastoreID:  datastoreID,
		ProfileID:    profileID,
	}
}

// cachedFilesHaveVersion returns true if every file is in the image cache
// directory of the content version. The directory name is the only record of the
// version of a cached file.
func cachedFilesHaveVersion(
	files []vmopv1.VirtualMachineImageCacheFileStatus,
	cacheName, profileID, contentVersion string) bool {

	for i := range files {
		// Use the datastore name from the path, as only the directory matters.
		var p object.DatastorePath
		if !p.FromString(files[i].ID) || p.Datastore == "" {
			return false
		}
		if path.Dir(files[i].ID) != clsutil.GetCacheDirectory(
			p.Datastore, cacheName, profileID, contentVersion) {

			return false
		}
	}
	return true
}

// vmCreateDirectBoot sets the ConfigSpec's DirectBootInfo for a VM created
// from a blob image, using the image's metadata and the cached file paths at
// the placed datastore. It replaces any DirectBootInfo from the VM class. It
// does nothing for any other image type.
func (vs *vSphereVMProvider) vmCreateDirectBoot(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs) error {

	if !isBlobImageType(createArgs.ImageStatus.Type) {
		return nil
	}

	// vCenter translates a datastore path to the host path, so the cached
	// path is used as is.
	info, err := vmconfdirectboot.Info(
		createArgs.BlobMetadata,
		createArgs.CachedFileNames)
	if err != nil {
		return markNotCreated(vmCtx, err)
	}

	createArgs.ConfigSpec.DirectBootInfo = info

	return nil
}

// vmCreateGetSourceFilePathsVerify verifies the provided file(s) are still
// available. If a file is missing, a reconcile request is enqueued for the VMI
// cache object. Other errors are returned so the VM reconcile can retry.
func (vs *vSphereVMProvider) vmCreateGetSourceFilePathsVerify(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	obj vmopv1.VirtualMachineImageCache,
	srcFiles []vmopv1.VirtualMachineImageCacheFileStatus) (bool, error) {

	for i := range srcFiles {
		s := srcFiles[i]
		if err := pkgutil.DatastoreFileExists(
			vmCtx,
			vcClient.VimClient(),
			s.ID,
			vcClient.Datacenter()); err != nil {

			if !errors.Is(err, os.ErrNotExist) {
				return false, fmt.Errorf(
					"failed to verify cached file %q: %w", s.ID, err)
			}

			vmCtx.Logger.Info("cached file is missing", "filePath", s.ID)

			chanSource := cource.FromContextWithBuffer(
				vmCtx, "VirtualMachineImageCache", 100)
			chanSource <- event.GenericEvent{
				Object: &vmopv1.VirtualMachineImageCache{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: obj.Namespace,
						Name:      obj.Name,
					},
				},
			}

			return false, nil
		}
	}

	return true, nil
}

func (vs *vSphereVMProvider) vmCreateIsReady(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs) error {

	if policy := createArgs.ResourcePolicy; policy != nil {
		if name := vmCtx.VM.Annotations[pkgconst.ClusterModuleNameAnnotationKey]; name != "" {
			_, moduleUUID := clustermodules.FindClusterModuleUUID(
				vmCtx,
				name,
				createArgs.ClusterMoRef,
				policy)
			if moduleUUID == "" {
				return fmt.Errorf("VirtualMachineSetResourcePolicy cluster module is not ready")
			}
		}
	}

	if createArgs.HasInstanceStorage {
		if _, ok := vmCtx.VM.Annotations[constants.InstanceStoragePVCsBoundAnnotationKey]; !ok {
			return fmt.Errorf("instance storage PVCs are not bound yet")
		}
	}

	return nil
}

func (vs *vSphereVMProvider) vmCreateConcurrentAllowed(vmCtx pkgctx.VirtualMachineContext) (bool, func()) {
	maxDeployThreads := pkgcfg.FromContext(vmCtx).GetMaxDeployThreadsOnProvider()

	createCountLock.Lock()
	if concurrentCreateCount >= maxDeployThreads {
		createCountLock.Unlock()
		vmCtx.Logger.Info("Too many create VirtualMachine already occurring. Re-queueing request")
		return false, nil
	}

	concurrentCreateCount++
	createCountLock.Unlock()

	decrementFn := func() {
		createCountLock.Lock()
		concurrentCreateCount--
		createCountLock.Unlock()
	}

	return true, decrementFn
}

func (vs *vSphereVMProvider) vmCreateGetArgs(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client) (*VMCreateArgs, error) {

	createArgs, err := vs.vmCreateGetPrereqs(vmCtx, vcClient)
	if err != nil {
		return nil, err
	}

	err = vs.vmCreateDoNetworking(vmCtx, vcClient, createArgs)
	if err != nil {
		return nil, err
	}

	err = vs.vmCreateGenConfigSpec(vmCtx, vcClient, createArgs)
	if err != nil {
		return nil, err
	}

	return createArgs, nil
}

// vmCreateGetPrereqs returns the VMCreateArgs populated with the k8s objects required to
// create the VM on VC.
func (vs *vSphereVMProvider) vmCreateGetPrereqs(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client) (*VMCreateArgs, error) {

	createArgs := &VMCreateArgs{}
	var prereqErrs []error

	if err := vs.vmCreateGetVirtualMachineClass(vmCtx, createArgs); err != nil {
		prereqErrs = append(prereqErrs, err)
	}

	if err := vs.vmCreateGetVirtualMachineImage(vmCtx, createArgs); err != nil {
		prereqErrs = append(prereqErrs, err)
	}

	if err := vs.vmCreateGetSetResourcePolicy(vmCtx, createArgs); err != nil {
		prereqErrs = append(prereqErrs, err)
	}

	if err := vs.vmCreateGetBootstrap(vmCtx, createArgs); err != nil {
		prereqErrs = append(prereqErrs, err)
	}

	if err := vs.vmCreateGetStoragePrereqs(vmCtx, vcClient, createArgs); err != nil {
		prereqErrs = append(prereqErrs, err)
	}

	// This is about the point where historically we'd declare the prereqs ready or not. There
	// is still a lot of work to do - and things to fail - before the actual create, but there
	// is no point in continuing if the above checks aren't met since we are missing data
	// required to create the VM.
	if len(prereqErrs) > 0 {
		return nil, apierrorsutil.NewAggregate(prereqErrs)
	}

	if !vmopv1util.IsClasslessVM(*vmCtx.VM) {
		// Only set VM Class field for non-synthesized classes.
		if pkgcfg.FromContext(vmCtx).Features.VMResizeCPUMemory {
			vmopv1util.MustSetLastResizedAnnotation(vmCtx.VM, createArgs.VMClass)
		}
		vmCtx.VM.Status.Class = &common.LocalObjectRef{
			APIVersion: vmopv1.GroupVersion.String(),
			Kind:       createArgs.VMClass.Kind,
			Name:       createArgs.VMClass.Name,
		}
	}

	return createArgs, nil
}

func (vs *vSphereVMProvider) vmCreateGetVirtualMachineClass(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs) error {

	vmClass, err := GetVirtualMachineClass(vmCtx, vs.k8sClient)
	if err != nil {
		return err
	}

	if !IsVirtualMachineClassReady(vmCtx, &vmClass) {
		// The class is written when zone data arrives, which re-enqueues the
		// VMs that use it, so there is nothing to poll for.
		return pkgerr.NoRequeueNoErr(fmt.Sprintf("class %s is not ready", vmClass.Name))
	}

	createArgs.VMClass = vmClass

	return nil
}

func (vs *vSphereVMProvider) vmCreateGetVirtualMachineImage(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs) error {

	imageObj, imageSpec, imageStatus, err := GetVirtualMachineImageSpecAndStatus(vmCtx, vs.k8sClient)
	if err != nil {
		return err
	}

	createArgs.ImageObj = imageObj
	createArgs.ImageSpec = imageSpec
	createArgs.ImageStatus = imageStatus

	var providerRef common.LocalObjectRef
	if imageSpec.ProviderRef != nil {
		providerRef = *imageSpec.ProviderRef
	}

	// This is clunky, but we need to know how to use the image to create the VM. Our only supported
	// method is via the ContentLibrary, so check if this image was derived from a CL item.
	switch providerRef.Kind {
	case "ClusterContentLibraryItem", "ContentLibraryItem":
		createArgs.UseContentLibrary = true
		createArgs.ProviderItemID = imageStatus.ProviderItemID
		createArgs.ImageType = imageStatus.Type
	default:
		if !SkipVMImageCLProviderCheck {
			err := fmt.Errorf("unsupported image provider kind: %s", providerRef.Kind)
			pkgcond.MarkError(vmCtx.VM, vmopv1.VirtualMachineConditionImageReady, "NotSupported", err)
			return err
		}
		// Testing only: we'll clone the source VM found in the Inventory.
		createArgs.UseContentLibrary = false
		createArgs.ProviderItemID = vmCtx.VM.Spec.Image.Name
	}

	return nil
}

func (vs *vSphereVMProvider) vmCreateGetSetResourcePolicy(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs) error {

	resourcePolicy, err := GetVMSetResourcePolicy(vmCtx, vs.k8sClient)
	if err != nil {
		return err
	}

	// The SetResourcePolicy is optional (TKG VMs will always have it).
	if resourcePolicy != nil {
		createArgs.ResourcePolicy = resourcePolicy
		createArgs.ChildFolderName = resourcePolicy.Spec.Folder
		createArgs.ChildResourcePoolName = resourcePolicy.Spec.ResourcePool.Name
	}

	return nil
}

func (vs *vSphereVMProvider) vmCreateGetBootstrap(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs) error {

	bsData, err := GetVirtualMachineBootstrap(vmCtx, vs.k8sClient)
	if err != nil {
		return err
	}

	createArgs.BootstrapData = bsData

	return nil
}

func (vs *vSphereVMProvider) vmCreateGetStoragePrereqs(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	createArgs *VMCreateArgs) error {

	if pkgcfg.FromContext(vmCtx).Features.InstanceStorage {
		// To determine all the storage profiles, we need the class because of
		// the possibility of InstanceStorage volumes. If we weren't able to get
		// the class earlier, still check & set the storage condition because
		// instance storage usage is rare, it is helpful to report as many
		// prereqs as possible, and we'll reevaluate this once the class is
		// available.
		//
		// Add the class's instance storage disks - if any - to the VM.Spec.
		// Once the instance storage disks are added to the VM, they are set in
		// stone even if the class itself or the VM's assigned class changes.
		var addedVolumes bool
		createArgs.HasInstanceStorage, addedVolumes = AddInstanceStorageVolumes(
			vmCtx,
			createArgs.VMClass.Spec.Hardware.InstanceStorage.GetDefault())
		if addedVolumes {
			// Return to update the VM Spec with the just added volumes. This is so
			// that the VM controller will see the VM has instance storage volumes
			// and will disable the fast deploy feature in this VM's context.
			return ErrAddedInstanceStorageVols
		}
	}

	vmStorageClass := vmCtx.VM.Spec.StorageClass
	if vmStorageClass == "" {
		cfg := vcClient.Config()

		// This will be true in WCP.
		if cfg.StorageClassRequired {
			err := fmt.Errorf("StorageClass is required but not specified")
			pkgcond.MarkError(vmCtx.VM, vmopv1.VirtualMachineConditionStorageReady, "StorageClassRequired", err)
			return err
		}

		// Testing only for standalone gce2e.
		if cfg.Datastore == "" {
			err := fmt.Errorf("no Datastore provided in configuration")
			pkgcond.MarkError(vmCtx.VM, vmopv1.VirtualMachineConditionStorageReady, "DatastoreNotFound", err)
			return err
		}

		datastore, err := vcClient.Finder().Datastore(vmCtx, cfg.Datastore)
		if err != nil {
			pkgcond.MarkError(vmCtx.VM, vmopv1.VirtualMachineConditionStorageReady, "DatastoreNotFound", err)
			return fmt.Errorf("failed to find Datastore %s: %w", cfg.Datastore, err)
		}

		createArgs.DatastoreMoID = datastore.Reference().Value
	}

	vmStorage, err := storage.GetVMStorageData(vmCtx, vs.k8sClient)
	if err != nil {
		reason, msg := errToConditionReasonAndMessage(err)
		pkgcond.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionStorageReady, reason, "%s", msg)
		return err
	}

	storageProfileID, err := kubeutil.GetStoragePolicyID(vmCtx, vs.k8sClient, *vmCtx.VM)
	if err != nil {
		return err
	}

	// The profile ID was read from the VM's StorageClass or VolumeAttributesClass
	// above, so there is no need to list them again to confirm it exists.
	isEnc, err := kubeutil.IsEncryptedStoragePolicy(vmCtx, vs.k8sClient, storageProfileID)
	if err != nil {
		return err
	}

	var hostLocalPVCs []corev1.PersistentVolumeClaim
	if pkgcfg.FromContext(vmCtx).Features.HostLocalStorage {
		// Which PVCs are host-local is resolved here rather than during
		// placement. Resolving it reads the StoragePolicy objects, which may
		// be missing or not reconciled yet. Failing here returns an ordinary
		// error, so the VM is retried with backoff instead of waiting on a PVC
		// change that may never come.
		hostLocalPVCs, err = hostLocalPVCsForVM(
			vmCtx, vs.k8sClient, vmCtx.VM.Name, vmStorage)
		if err != nil {
			err = fmt.Errorf("failed to determine host-local PVCs: %w", err)
			reason, msg := errToConditionReasonAndMessage(err)
			pkgcond.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionStorageReady, reason, "%s", msg)
			return err
		}
	}

	provisioningType, err := virtualmachine.GetDefaultDiskProvisioningType(
		vmCtx, vcClient, storageProfileID)
	if err != nil {
		reason, msg := errToConditionReasonAndMessage(err)
		pkgcond.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionStorageReady, reason, "%s", msg)
		return err
	}

	createArgs.Storage = vmStorage
	createArgs.HostLocalPVCs = hostLocalPVCs
	createArgs.StorageProvisioning = provisioningType
	createArgs.StorageProfileID = storageProfileID
	createArgs.IsEncryptedStorageProfile = isEnc
	pkgcond.MarkTrue(vmCtx.VM, vmopv1.VirtualMachineConditionStorageReady)

	return nil
}

func (vs *vSphereVMProvider) vmCreateDoNetworking(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	createArgs *VMCreateArgs) error {

	devices, err := network.CreateNetworkDevices(
		vmCtx,
		vmCtx.VM,
		vs.k8sClient,
		vcClient.VimClient(),
		vcClient.Finder())
	if err != nil {
		pkgcond.MarkError(vmCtx.VM, vmopv1.VirtualMachineConditionNetworkReady,
			"NotReady", err)
		return err
	}

	if len(devices) > 0 {
		createArgs.NetworkDevices = devices
		pkgcond.MarkTrue(vmCtx.VM, vmopv1.VirtualMachineConditionNetworkReady)
	} else {
		// Either no network interfaces or marked as disabled. Historically, we have
		// removed the network ready condition to indicate there is no networking.
		pkgcond.Delete(vmCtx.VM, vmopv1.VirtualMachineConditionNetworkReady)
	}

	return nil
}

func (vs *vSphereVMProvider) vmCreateGenConfigSpec(
	vmCtx pkgctx.VirtualMachineContext,
	vcClient *vcclient.Client,
	createArgs *VMCreateArgs) error {

	// TODO: This is a partial dupe of what's done in the update path in the remaining Session code. I got
	// tired of trying to keep that in sync so we get to live with a frankenstein thing longer.

	configSpec, err := virtualmachine.ClassConfigSpecFromClassSpec(vmCtx, &createArgs.VMClass.Spec)
	if err != nil {
		return err
	}

	createArgs.ConfigSpec = virtualmachine.CreateConfigSpec(
		vmCtx,
		configSpec,
		createArgs.VMClass.Spec,
		createArgs.ImageStatus)

	features := pkgcfg.FromContext(vmCtx).Features

	// Blob images are only supported by fast deploy, which builds the direct
	// boot info. The VM controller also clears the feature for a single VM, so
	// the message lists the reasons for that. The reconcile is retried, so the
	// VM is created once fast deploy can be used for it.
	if !features.FastDeploy && isBlobImageType(createArgs.ImageStatus.Type) {
		return markNotCreated(vmCtx, errors.New(
			"blob images require fast deploy, which is not enabled for this "+
				"VM: the feature may be disabled, the fast deploy mode may "+
				"not be direct or linked, the VM may have instance storage, "+
				"or its storage may be encrypted without support for "+
				"bring your own encryption keys"))
	}

	if features.FastDeploy {
		if err := vs.vmCreateGenConfigSpecImage(vmCtx, createArgs); err != nil {
			return err
		}
		createArgs.ConfigSpec.VmProfile = []vimtypes.BaseVirtualMachineProfileSpec{
			&vimtypes.VirtualMachineDefinedProfileSpec{
				ProfileId: createArgs.StorageProfileID,
			},
		}
	}

	// Get the encryption class details for the VM.
	if features.BringYourOwnEncryptionKey {
		doCryptoReconcile := true
		if vmCtx.VM.Spec.Crypto != nil {
			// If vTPM mode is 'Clone', then we skip the below reconcile.
			doCryptoReconcile = vmCtx.VM.Spec.Crypto.VTPMMode != vmopv1.VirtualMachineCryptoVTPMModeClone
		}

		if doCryptoReconcile {
			if err := vmconfcrypto.Reconcile(
				vmCtx,
				vs.k8sClient,
				vcClient.VimClient(),
				vmCtx.VM,
				vmCtx.MoVM,
				&createArgs.ConfigSpec); err != nil {

				return err
			}
		}
	}

	if err := vmconfbootoptions.Reconcile(
		vmCtx,
		vs.k8sClient,
		vcClient.VimClient(),
		vmCtx.VM,
		vmCtx.MoVM,
		&createArgs.ConfigSpec); err != nil {

		return err
	}

	if err := vs.vmCreateGenConfigSpecExtraConfig(vmCtx, createArgs); err != nil {
		return err
	}

	if features.VMServiceClasslessVM {
		if err := vmconfextraconfig.Reconcile(
			vmCtx,
			vs.k8sClient,
			vcClient.VimClient(),
			vmCtx.VM,
			vmCtx.MoVM,
			&createArgs.ConfigSpec); err != nil {

			return err
		}
		if err := vmconfnetworkextraconfig.Reconcile(
			vmCtx,
			vs.k8sClient,
			vcClient.VimClient(),
			vmCtx.VM,
			vmCtx.MoVM,
			&createArgs.ConfigSpec); err != nil {

			return err
		}
	}

	// vm-operator never writes direct boot keys, whether they come from the
	// class, the global ExtraConfig, or the image. Direct boot is configured
	// through the ConfigSpec's DirectBootInfo.
	createArgs.ConfigSpec.ExtraConfig = pkgutil.OptionValues(
		createArgs.ConfigSpec.ExtraConfig).WithoutDirectBoot()

	if err := vs.vmCreateGenConfigSpecChangeBootDiskSize(vmCtx, createArgs); err != nil {
		return err
	}

	if err := vs.vmCreateGenConfigSpecZipNetworkInterfaces(vmCtx, createArgs); err != nil {
		return err
	}

	if err := virtualmachine.AddAffinityPoliciesToConfigSpec(vmCtx.Context, vmCtx.VM, &createArgs.ConfigSpec, false, vs.labelDerivedTags(vmCtx)); err != nil {
		return fmt.Errorf("build create affinity config: %w", err)
	}
	internal.LogSanitized(vmCtx, vmCtx.Logger.V(4), "Completed generating config spec for VM create", "configSpec", createArgs.ConfigSpec, pkgutil.SanitizeConfigSpec)

	return nil
}

// NormalizeVAppConfigExpressionProperties converts vAppProperty types from
// expression and ip:network to string so they can be configured via vApp
// bootstrap templating. Supervisor does not support vApp network expressions.
func NormalizeVAppConfigExpressionProperties(configSpec *vimtypes.VirtualMachineConfigSpec) {
	if configSpec == nil {
		return
	}
	if bvac := configSpec.VAppConfig; bvac != nil {
		if vac := bvac.GetVmConfigSpec(); vac != nil {
			for i := range vac.Property {
				if info := vac.Property[i].Info; info != nil {
					if info.Type == "expression" ||
						strings.HasPrefix(info.Type, "ip:") {

						info.Type = "string"
						info.DefaultValue = ""
						info.UserConfigurable = ptr.To(true)
					}
				}
			}
		}
	}
}

// markNotCreated records why a VM cannot be created yet on the Created
// condition and returns the error. Errors returned before the create call do
// not otherwise touch that condition.
func markNotCreated(vmCtx pkgctx.VirtualMachineContext, err error) error {
	pkgcond.MarkError(
		vmCtx.VM,
		vmopv1.VirtualMachineConditionCreated,
		"Error",
		err)
	return err
}

// vmCreateGetImageConfigSpec returns the ConfigSpec of the image. A blob image
// contributes no GuestId, vAppConfig, crypto, ExtraConfig, storage controllers,
// or disks, so its ConfigSpec is empty. Instead, its metadata is stored in
// createArgs and its minimum hardware version is applied to the VM's ConfigSpec.
func (vs *vSphereVMProvider) vmCreateGetImageConfigSpec(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs,
	vmiCache vmopv1.VirtualMachineImageCache,
	imageType string) (vimtypes.VirtualMachineConfigSpec, error) {

	switch imageType {
	case imageTypeBlob:
		md, err := GetBlobMetadataFromCache(vmCtx, vs.k8sClient, vmiCache)
		if err != nil {
			return vimtypes.VirtualMachineConfigSpec{}, err
		}
		createArgs.BlobMetadata = md

		// The ConfigSpec version already holds the larger of the VM and class
		// versions. Setting it here, while the ConfigSpec is generated, lets
		// placement see it.
		version, err := BlobHardwareVersion(
			createArgs.ConfigSpec.Version,
			md.Compatibility.MinHardwareVersion)
		if err != nil {
			return vimtypes.VirtualMachineConfigSpec{}, markNotCreated(vmCtx, err)
		}
		createArgs.ConfigSpec.Version = version

		return vimtypes.VirtualMachineConfigSpec{}, nil
	case imageTypeOVF:
		return GetConfigSpecFromOVFCache(vmCtx, vs.k8sClient, vmiCache)
	default:
		return vs.getConfigSpecFromVM(vmCtx, vmiCache, createArgs.VMClass)
	}
}

func (vs *vSphereVMProvider) vmCreateGenConfigSpecImage(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs) error {

	var (
		logger    = vmCtx.Logger
		imageType = strings.ToLower(createArgs.ImageStatus.Type)
	)

	// The image type is copied from the content library item's status, so its
	// case is not guaranteed. Use the constant for any casing of the blob type.
	if isBlobImageType(imageType) {
		imageType = imageTypeBlob
	}

	switch imageType {
	case imageTypeOVF, imageTypeVM:
		// Allowed
	case imageTypeBlob:
		// Blob images are only supported with the PodVMV2 capability. The
		// reconcile is retried, so the VM is created once it is activated.
		// This function only runs with fast deploy enabled, which is checked
		// by the caller.
		if !pkgcfg.FromContext(vmCtx).Features.PodVMV2 {
			return markNotCreated(vmCtx, errors.New(
				"blob images require the supports_podvm_v2 capability, "+
					"which is not activated"))
		}
	default:
		logger.Info("Disallowed image type for VM create",
			"type", createArgs.ImageStatus.Type)
		return nil
	}

	var (
		itemID      = createArgs.ImageStatus.ProviderItemID
		itemVersion = createArgs.ImageStatus.ProviderContentVersion
	)

	if itemID == "" {
		return errors.New("empty image provider item id")
	}
	if itemVersion == "" {
		switch imageType {
		case imageTypeOVF, imageTypeBlob:
			return errors.New("empty image provider content version")
		case imageTypeVM:
			// TODO(akutz) VM-backed images do not currently have versions
			//             associated with them. They may eventually, so this
			//             is a placeholder to handle that use case.
		}
	}

	// Get and validate the VirtualMachineImageCache
	vmiCache, err := GetVirtualMachineImageCache(
		vmCtx,
		vs.k8sClient,
		itemID,
		itemVersion,
		imageType,
		pkgcfg.FromContext(vmCtx).PodNamespace)
	if err != nil {
		if errors.Is(err, errBlobImageCachedAsOVF) {
			return markNotCreated(vmCtx, err)
		}
		return err
	}

	imgConfigSpec, err := vs.vmCreateGetImageConfigSpec(
		vmCtx, createArgs, vmiCache, imageType)
	if err != nil {
		return err
	}

	if createArgs.ConfigSpec.GuestId == "" {
		createArgs.ConfigSpec.GuestId = imgConfigSpec.GuestId
	}

	// Inherit the image's vAppConfig.
	createArgs.ConfigSpec.VAppConfig = imgConfigSpec.VAppConfig

	// Change any vAppProperty types from expression to string since the
	// expressions are not supported as they are all to do with networking, and
	// VM Service VMs rely on Supervisor networking, not vApp networking.
	NormalizeVAppConfigExpressionProperties(&createArgs.ConfigSpec)

	if imageType == imageTypeVM && vmCtx.VM.Spec.Crypto != nil &&
		vmCtx.VM.Spec.Crypto.VTPMMode == vmopv1.VirtualMachineCryptoVTPMModeClone {
		// Inherit the image's CryptoSpec
		createArgs.ConfigSpec.Crypto = imgConfigSpec.Crypto
	}

	// Merge the image's extra config.
	if srcEC, err := virtualmachine.FilteredExtraConfig(
		imgConfigSpec.ExtraConfig,
		false); err != nil {

		return err

	} else if len(srcEC) > 0 {

		// When deploying from an image with type "vm" we do not want to
		// copy the encryption.bundle property if the vTPM mode specified
		// in spec.crypto.vTPMMode is 'New'.
		if imageType == imageTypeVM && vmCtx.VM.Spec.Crypto != nil &&
			vmCtx.VM.Spec.Crypto.VTPMMode == vmopv1.VirtualMachineCryptoVTPMModeNew {

			srcEC = srcEC.Delete("encryption.bundle")
		}
		if dstEC := createArgs.ConfigSpec.ExtraConfig; len(dstEC) == 0 {
			// The current config spec doesn't have any extra config, so just
			// set it to use the extra config from the image.
			createArgs.ConfigSpec.ExtraConfig = srcEC
		} else {
			// The current config spec already has extra config, so merge the
			// extra config from the image, but do not overwrite any keys that
			// already exist in the current config spec.
			createArgs.ConfigSpec.ExtraConfig = object.OptionValueList(dstEC).
				Join(srcEC...)
		}
	}

	if !pkgcfg.FromContext(vmCtx).Features.VMSharedDisks {
		// Inherit the image's disks and their controllers.
		pkgutil.CopyStorageControllersAndDisks(
			&createArgs.ConfigSpec,
			imgConfigSpec,
			createArgs.StorageProfileID)
	} else {
		dstKeyToSrcKey, controllersToRemove, err :=
			pkgutil.ValidateStorageControllerCompatibility(
				createArgs.ConfigSpec,
				imgConfigSpec)

		if err != nil {
			return fmt.Errorf(
				"%s: %w", pkgutil.ControllerConflictVMClassImage, err)
		}

		pkgutil.MergeStorageControllersAndDisks(
			&createArgs.ConfigSpec,
			imgConfigSpec,
			dstKeyToSrcKey,
			controllersToRemove,
			createArgs.StorageProfileID)

		specControllersConfigSpec :=
			pkgutil.CreateUserStorageControllersConfigSpec(
				vmCtx,
				vmCtx.VM,
				createArgs.ConfigSpec)

		// DeviceChanges for spec controllers will be reconciled by the virtual
		// controller reconciler after creation; hence, the controllers are only
		// validated here.
		if _, _, err := pkgutil.ValidateStorageControllerCompatibility(
			specControllersConfigSpec,
			createArgs.ConfigSpec); err != nil {

			return fmt.Errorf(
				"%s: %w", pkgutil.ControllerConflictVMClassImageUser, err)
		}
	}

	if pkgcfg.FromContext(vmCtx).Features.AllDisksArePVCs {
		if err := vs.vmCreateGenConfigSpecImagePVCDataSourceRefs(
			vmCtx,
			createArgs); err != nil {

			return fmt.Errorf(
				"failed to get storage info from pvc data source refs: %w", err)
		}
	}

	// If no guest ID is specified in the VM spec or image, and the class has
	// no guest ID or only the UI default (otherGuest64), set the guest ID to
	// otherGuest so the VM has a valid guest OS and can power on. A blob image
	// boots a 64-bit kernel, so it defaults to otherGuest64, which is not a
	// Linux-family guest ID and so does not get a default LinuxPrep bootstrap.
	defaultGuestID := vimtypes.VirtualMachineGuestOsIdentifierOtherGuest
	if imageType == imageTypeBlob {
		defaultGuestID = vimtypes.VirtualMachineGuestOsIdentifierOtherGuest64
	}
	if DefaultGuestIDIfEmpty(
		vmCtx.VM.Spec.GuestID,
		imgConfigSpec.GuestId,
		defaultGuestID,
		&createArgs.ConfigSpec) {

		logger.Info(
			"Defaulted guest ID as no guest ID was specified",
			"guestID", defaultGuestID)
	}

	return nil
}

// BlobHardwareVersion returns the hardware version of a blob image VM: the
// larger of the ConfigSpec version and the image's minimum hardware version,
// which comes from the image's metadata. When the image has no minimum, the
// ConfigSpec version is returned unchanged. No other floor is applied. It
// returns an error if the image's version cannot be a hardware version.
func BlobHardwareVersion(
	configSpecVersion string,
	imageMinVersion int32) (string, error) {

	if imageMinVersion <= 0 {
		return configSpecVersion, nil
	}
	if imageMinVersion > math.MaxUint8 {
		return "", fmt.Errorf(
			"invalid minimum hardware version in blob metadata: %d",
			imageMinVersion)
	}

	version := vimtypes.HardwareVersion(imageMinVersion)
	if v, err := vimtypes.ParseHardwareVersion(configSpecVersion); err == nil {
		version = max(version, v)
	}
	return version.String(), nil
}

// DefaultGuestIDIfEmpty sets configSpec.GuestId to defaultGuestID when no guest
// ID is specified by the VM spec, image, or class. VM classes created via the
// vSphere UI default to otherGuest64; this is treated as unset and overridden
// so that OVFs without an OperatingSystemSection can power on successfully.
// Returns true only if the guest ID was changed.
func DefaultGuestIDIfEmpty(
	vmSpecGuestID, imgGuestID string,
	defaultGuestID vimtypes.VirtualMachineGuestOsIdentifier,
	configSpec *vimtypes.VirtualMachineConfigSpec) bool {

	if vmSpecGuestID != "" ||
		(configSpec.GuestId != "" &&
			configSpec.GuestId != string(vimtypes.VirtualMachineGuestOsIdentifierOtherGuest64)) ||
		imgGuestID != "" ||
		configSpec.GuestId == string(defaultGuestID) {

		return false
	}

	configSpec.GuestId = string(defaultGuestID)

	return true
}

func (vs *vSphereVMProvider) vmCreateGenConfigSpecImagePVCDataSourceRefs(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs) error {

	if createArgs.ConfigSpec.DeviceChange == nil {
		return nil
	}

	logger := pkglog.FromContextOrDefault(vmCtx).
		WithName("vmCreateGenConfigSpecImagePVCDataSourceRefs")

	if err := pkgutil.EnsureDisksHaveControllers(
		&createArgs.ConfigSpec); err != nil {

		return fmt.Errorf(
			"failed to ensure disk/controller specs for hydrated pvcs: %w", err)
	}

	// Get a controller map from the ConfigSpec.
	info := pkgvol.GetVolumeInfoFromConfigSpec(
		vmCtx.VM,
		&createArgs.ConfigSpec)

	var errs []error

	// Update any disks' storage policies / sizes based on values from PVCs that
	// refer back to a disk from spec.volumes. This mapping occurs by way of the
	// target ID of a disk from the configSpec, where disk devices originate
	// from the image. If the target ID from a configSpec appears in the VM's
	// spec.volumes list, then check if that list member points to a PVC. If so,
	// grab the PVC's storage policy and size and apply them to the disk device
	// in the configSpec.
	for _, dc := range createArgs.ConfigSpec.DeviceChange {
		if ds := dc.GetVirtualDeviceConfigSpec(); ds != nil {
			if disk, ok := ds.Device.(*vimtypes.VirtualDisk); ok {
				if c, ok := info.Controllers[disk.ControllerKey]; ok {
					var (
						ct = c.Type
						cb = c.Bus
						un = disk.UnitNumber
					)
					if ct != "" && un != nil {
						diskTID := vmopv1util.TargetID{
							ControllerType: ct,
							ControllerBus:  cb,
							UnitNumber:     *un,
						}.String()

						if vol, ok := info.Volumes[diskTID]; ok {

							if pvc := vol.PersistentVolumeClaim; pvc != nil {
								if claimName := pvc.ClaimName; claimName != "" {

									logger.Info("Updating disk device from PVC",
										"targetID", diskTID,
										"volume", vol)

									if err := vs.updateDiskDeviceFromPVC(
										vmCtx,
										claimName,
										createArgs.Storage.StorageClassToPolicyID,
										ds,
										disk); err != nil {

										errs = append(errs, err)
									}
								}
							}
						}
					}
				}
			}
		}
	}

	if len(errs) > 0 {
		return apierrorsutil.NewAggregate(errs)
	}

	return nil
}

func (vs *vSphereVMProvider) updateDiskDeviceFromPVC(
	vmCtx pkgctx.VirtualMachineContext,
	claimName string,
	storageClassToPolicyID map[string]string,
	deviceSpec *vimtypes.VirtualDeviceConfigSpec,
	disk *vimtypes.VirtualDisk,
) error {

	pvc := &corev1.PersistentVolumeClaim{}
	key := ctrlclient.ObjectKey{
		Namespace: vmCtx.VM.Namespace,
		Name:      claimName,
	}

	if err := vs.k8sClient.Get(vmCtx, key, pvc); err != nil {
		return fmt.Errorf(
			"failed to get pvc %s for the specified claim: %w", key, err,
		)
	}

	scn := pvc.Spec.StorageClassName
	if scn == nil {
		return fmt.Errorf("pvc %s has no storage class", key)
	}

	pid, ok := storageClassToPolicyID[*scn]
	if !ok || pid == "" {
		return fmt.Errorf("failed to find policy for storage class %q", *scn)
	}

	deviceSpec.Profile = []vimtypes.BaseVirtualMachineProfileSpec{
		&vimtypes.VirtualMachineDefinedProfileSpec{
			ProfileId: pid,
		},
	}

	if c, ok := pvc.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
		if !c.IsZero() {
			pb := c.Value()
			if db := disk.CapacityInBytes; pb > db {
				disk.CapacityInBytes = pb
			}
		}
	}

	return nil
}

func (vs *vSphereVMProvider) getConfigSpecFromVM(
	vmCtx pkgctx.VirtualMachineContext,
	vmiCache vmopv1.VirtualMachineImageCache,
	vmClass vmopv1.VirtualMachineClass) (vimtypes.VirtualMachineConfigSpec, error) {

	vcClient, err := vs.getVcClient(vmCtx)
	if err != nil {
		return vimtypes.VirtualMachineConfigSpec{},
			fmt.Errorf("failed to get vc client: %w", err)
	}

	vm := object.NewVirtualMachine(
		vcClient.VimClient(),
		vimtypes.ManagedObjectReference{
			Type:  string(vimtypes.ManagedObjectTypeVirtualMachine),
			Value: vmiCache.Spec.ProviderID,
		})

	var moVM mo.VirtualMachine
	if err := vm.Properties(
		vmCtx,
		vm.Reference(),
		[]string{"config"},
		&moVM); err != nil {

		return vimtypes.VirtualMachineConfigSpec{},
			fmt.Errorf("failed to get properties for image vm: %w", err)
	}

	if moVM.Config == nil {
		return vimtypes.VirtualMachineConfigSpec{},
			fmt.Errorf("failed to get configInfo for image vm")
	}

	if err := ensureValidvTPMConfig(vmCtx, vmClass, moVM.Config.Hardware.Device); err != nil {
		return vimtypes.VirtualMachineConfigSpec{}, err
	}

	configSpec := moVM.Config.ToConfigSpec()

	if cryptoKeyID := moVM.Config.KeyId; cryptoKeyID != nil && vmCtx.VM.Spec.Crypto != nil &&
		vmCtx.VM.Spec.Crypto.VTPMMode == vmopv1.VirtualMachineCryptoVTPMModeClone {

		cryptoSpec := &vimtypes.CryptoSpecEncrypt{
			CryptoKeyId: vimtypes.CryptoKeyId{
				KeyId:      cryptoKeyID.KeyId,
				ProviderId: cryptoKeyID.ProviderId,
			},
		}

		configSpec.Crypto = cryptoSpec

		vmCtx.Logger.V(4).Info("Copied keyID into image's ConfigSpec.CryptoSpec", "CryptoSpec", cryptoSpec)
	}

	return configSpec, nil
}

func (vs *vSphereVMProvider) vmCreateGenConfigSpecExtraConfig(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs) error {

	ecMap := maps.Clone(vs.globalExtraConfig)

	if v, exists := ecMap[constants.ExtraConfigRunContainerKey]; exists {
		// The local-vcsim config sets the JSON_EXTRA_CONFIG with RUN.container so vcsim
		// creates a container for the VM. The only current use of this template function
		// is to fill in the {{.Name}} from the images status.
		renderTemplateFn := func(name, text string) string {
			t, err := template.New(name).Parse(text)
			if err != nil {
				return text
			}
			b := strings.Builder{}
			if err := t.Execute(&b, createArgs.ImageStatus); err != nil {
				return text
			}
			return b.String()
		}
		k := constants.ExtraConfigRunContainerKey
		ecMap[k] = renderTemplateFn(k, v)
	}

	if pkgutil.HasVirtualPCIPassthroughDeviceChange(createArgs.ConfigSpec.DeviceChange) {
		mmioSize := vmCtx.VM.Annotations[constants.PCIPassthruMMIOOverrideAnnotation]
		if mmioSize == "" {
			mmioSize = constants.PCIPassthruMMIOSizeDefault
		}
		if mmioSize != "0" {
			ecMap[constants.PCIPassthruMMIOExtraConfigKey] = constants.ExtraConfigTrue
			ecMap[constants.PCIPassthruMMIOSizeExtraConfigKey] = mmioSize
		}
	}

	// The ConfigSpec's current ExtraConfig values (that came from the class)
	// take precedence over what was set here.
	createArgs.ConfigSpec.ExtraConfig = pkgutil.OptionValues(
		createArgs.ConfigSpec.ExtraConfig).
		Append(pkgutil.OptionValuesFromMap(ecMap)...)

	// Leave constants.VMOperatorV1Alpha1ExtraConfigKey for the update path (if that's still even needed)

	return nil
}

func (vs *vSphereVMProvider) vmCreateGenConfigSpecChangeBootDiskSize(
	vmCtx pkgctx.VirtualMachineContext,
	_ *VMCreateArgs) error {

	advanced := vmCtx.VM.Spec.Advanced
	if advanced == nil || advanced.BootDiskCapacity == nil || advanced.BootDiskCapacity.IsZero() {
		return nil
	}

	// TODO: How to we determine the DeviceKey for the DeviceChange entry? We probably have to
	// crack the image/source, which is hard to do ATM. Punt on this for a placement consideration
	// and we'll resize the boot (first) disk after VM create like before.

	return nil
}

func (vs *vSphereVMProvider) vmCreateGenConfigSpecZipNetworkInterfaces(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs) error {

	if vmCtx.VM.Spec.Network == nil || vmCtx.VM.Spec.Network.Disabled {
		pkgutil.RemoveDevicesFromConfigSpec(&createArgs.ConfigSpec, pkgutil.IsEthernetCard)
		return nil
	}

	devIdx := 0
	var unmatchedEthDevices []int

	for idx := range createArgs.ConfigSpec.DeviceChange {
		spec := createArgs.ConfigSpec.DeviceChange[idx].GetVirtualDeviceConfigSpec()
		if spec == nil || spec.Operation != vimtypes.VirtualDeviceConfigSpecOperationAdd ||
			!pkgutil.IsEthernetCard(spec.Device) {
			continue
		}

		if devIdx < len(createArgs.NetworkDevices) {
			dev := createArgs.NetworkDevices[devIdx]
			interfaceSpec := vmCtx.VM.Spec.Network.Interfaces[devIdx]

			_, isSRIOV := spec.Device.(*vimtypes.VirtualSriovEthernetCard)

			// An SRIOV-typed interface keeps a class SR-IOV card: the
			// replacement below would be built as vmxnet3, because
			// CreateVirtualEthernetCard cannot build an SR-IOV card yet.
			if interfaceSpec.Type == "" ||
				(isSRIOV && interfaceSpec.Type == vmopv1.VirtualMachineNetworkInterfaceTypeSRIOV) {

				if isSRIOV {
					// SR-IOV stop-gap, until full SR-IOV support lands: SR-IOV
					// cards sit outside the ethernet unit-number band, so do
					// not stamp the interface's unit number onto one.
					dev.UnitNumber = nil
				}
				ethCard := spec.Device.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard()
				if err := network.UpdateVMClassEthCardFromDevice(vmCtx, dev, ethCard); err != nil {
					return err
				}
			} else {
				ethCard, err := network.CreateVirtualEthernetCard(vmCtx, dev, interfaceSpec)
				if err != nil {
					return err
				}
				// The class device is replaced by a freshly built one, so carry
				// the interface's explicit unit number onto it, as the fallback
				// branch below does. Only populated when VMNetworkUnitNumbers is
				// enabled.
				if u := dev.UnitNumber; u != nil {
					ethCard.GetVirtualDevice().UnitNumber = new(*u)
				}
				spec.Device = ethCard
			}

			devIdx++

		} else {
			// This ConfigSpec Ethernet device does not have a corresponding entry in the VM Spec, so we
			// don't have a working backing for it. Remove it from the ConfigSpec since that is the easiest
			// thing to do, since extra NICs can cause later complications around GOSC and other customizations.
			// The downside with this is that if a NIC is added to the VM Spec, it will always have the default
			// device type.
			// Revisit this later if we don't like that behavior: the VirtualEthernetCardNetworkBackingInfo
			// can be used for a placeholder backing.
			unmatchedEthDevices = append(unmatchedEthDevices, idx-len(unmatchedEthDevices))
		}
	}

	if len(unmatchedEthDevices) > 0 {
		deviceChange := createArgs.ConfigSpec.DeviceChange
		for _, idx := range unmatchedEthDevices {
			deviceChange = append(deviceChange[:idx], deviceChange[idx+1:]...)
		}
		createArgs.ConfigSpec.DeviceChange = deviceChange
	}

	// Any remaining VM Spec network interfaces were not matched with a device in the ConfigSpec, so
	// create a new virtual Ethernet card for them.
	for i := devIdx; i < len(createArgs.NetworkDevices); i++ {
		interfaceSpec := vmCtx.VM.Spec.Network.Interfaces[i]

		ethCard, err := network.CreateVirtualEthernetCard(vmCtx, createArgs.NetworkDevices[i], interfaceSpec)
		if err != nil {
			return err
		}

		// Carry the interface's explicit unit number onto the device (T001:
		// vSphere honors it on create; only user-pinned values exist at
		// create time). NetworkDevices' UnitNumber is populated only when
		// VMNetworkUnitNumbers is enabled, so nothing is stamped when the
		// feature is off.
		if u := createArgs.NetworkDevices[i].UnitNumber; u != nil {
			ethCard.GetVirtualDevice().UnitNumber = new(*u)
		}

		createArgs.ConfigSpec.DeviceChange = append(createArgs.ConfigSpec.DeviceChange, &vimtypes.VirtualDeviceConfigSpec{
			Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
			Device:    ethCard,
		})
	}

	return nil
}

func (vs *vSphereVMProvider) vmUpdateGetArgs(
	vmCtx pkgctx.VirtualMachineContext) (*vmUpdateArgs, error) {

	updateArgs := &vmUpdateArgs{}

	vmClass, err := GetVirtualMachineClass(vmCtx, vs.k8sClient)
	if err != nil {
		return nil, err
	}
	updateArgs.VMClass = vmClass

	var resourcePolicy *vmopv1.VirtualMachineSetResourcePolicy
	if vmCtx.VM.Annotations[pkgconst.ClusterModuleNameAnnotationKey] != "" {
		var err error
		// Post create the resource policy is only needed to set the cluster module.
		resourcePolicy, err = GetVMSetResourcePolicy(vmCtx, vs.k8sClient)
		if err != nil {
			return nil, err
		}
		if resourcePolicy == nil {
			return nil, fmt.Errorf("cannot set cluster module without resource policy")
		}
	}
	updateArgs.ResourcePolicy = resourcePolicy

	bsData, err := GetVirtualMachineBootstrap(vmCtx, vs.k8sClient)
	if err != nil {
		return nil, err
	}
	updateArgs.BootstrapData = bsData

	ecMap := maps.Clone(vs.globalExtraConfig)
	maps.DeleteFunc(ecMap, func(k string, v string) bool {
		// Remove keys that we only want set on create.
		return k == constants.ExtraConfigRunContainerKey
	})
	updateArgs.ExtraConfig = ecMap

	configSpec, err := GetProjectedVMClassConfigSpec(vmCtx, &updateArgs.VMClass.Spec)
	if err != nil {
		return nil, err
	}

	updateArgs.ConfigSpec = virtualmachine.CreateConfigSpec(
		vmCtx,
		configSpec,
		updateArgs.VMClass.Spec,
		vmopv1.VirtualMachineImageStatus{})

	return updateArgs, nil
}

func (vs *vSphereVMProvider) vmResizeGetArgs(
	vmCtx pkgctx.VirtualMachineContext) (*vmResizeArgs, error) {

	resizeArgs := &vmResizeArgs{}

	if !vmopv1util.IsClasslessVM(*vmCtx.VM) {
		vmClass, err := GetVirtualMachineClass(vmCtx, vs.k8sClient)
		if err != nil {
			if !apierrors.IsNotFound(err) {
				return nil, err
			}
		} else if IsVirtualMachineClassReady(vmCtx, &vmClass) {
			// A class that is not ready cannot resize the VM yet, but it
			// must not hold back the rest of the update, so it is skipped
			// like a missing class until it is ready.
			resizeArgs.VMClass = &vmClass
		}
	}

	var resourcePolicy *vmopv1.VirtualMachineSetResourcePolicy
	if vmCtx.VM.Annotations[pkgconst.ClusterModuleNameAnnotationKey] != "" {
		var err error
		// Post create the resource policy is only needed to set the cluster module.
		resourcePolicy, err = GetVMSetResourcePolicy(vmCtx, vs.k8sClient)
		if err != nil {
			return nil, err
		}
		if resourcePolicy == nil {
			return nil, fmt.Errorf("cannot set cluster module without resource policy")
		}
	}
	resizeArgs.ResourcePolicy = resourcePolicy

	bsData, err := GetVirtualMachineBootstrap(vmCtx, vs.k8sClient)
	if err != nil {
		return nil, err
	}
	resizeArgs.BootstrapData = bsData

	if resizeArgs.VMClass != nil {
		configSpec, err := GetProjectedVMClassConfigSpec(vmCtx, &resizeArgs.VMClass.Spec)
		if err != nil {
			return nil, err
		}

		resizeArgs.ConfigSpec = virtualmachine.CreateConfigSpec(
			vmCtx,
			configSpec,
			resizeArgs.VMClass.Spec,
			vmopv1.VirtualMachineImageStatus{})

	}

	return resizeArgs, nil
}
