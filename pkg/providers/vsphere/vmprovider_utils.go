// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/ovf"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	"sigs.k8s.io/yaml"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/contentlibrary"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vmlifecycle"
	"github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/pkg/util/blobtemplate"
	"github.com/vmware-tanzu/vm-operator/pkg/util/classzone"
	"github.com/vmware-tanzu/vm-operator/pkg/util/cloudinit"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/linuxprep"
	"github.com/vmware-tanzu/vm-operator/pkg/util/paused"
	"github.com/vmware-tanzu/vm-operator/pkg/util/sysprep"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	pkgvol "github.com/vmware-tanzu/vm-operator/pkg/util/volumes"
)

const (
	errInvalidvTPMConfig = "VM must specify a class configured with a vTPM when deploying from a VMI configured with a vTPM"
)

// TODO: This mostly just a placeholder until we spend time on something better. Individual types
// don't make much sense since we don't lump everything under a single prereq condition anymore.
func errToConditionReasonAndMessage(err error) (string, string) {
	switch {
	case apierrors.IsNotFound(err):
		return "NotFound", err.Error()
	case apierrors.IsForbidden(err):
		return "Forbidden", err.Error()
	case apierrors.IsInvalid(err):
		return "Invalid", err.Error()
	case apierrors.IsInternalError(err):
		return "InternalError", err.Error()
	default:
		return "GetError", err.Error()
	}
}

func errorMessageFromTaskInfoWithKey(taskInfo *vimtypes.TaskInfo, key string) string {
	if taskInfo == nil || taskInfo.Error == nil || taskInfo.Error.Fault == nil {
		return ""
	}

	fault := taskInfo.Error.Fault.GetMethodFault()
	if fault == nil || len(fault.FaultMessage) == 0 {
		return ""
	}

	for _, fm := range fault.FaultMessage {
		if fm.Key == key {
			return fm.Message
		}
	}

	return ""
}

func GetVirtualMachineClass(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client) (vmopv1.VirtualMachineClass, error) {

	// TODO(akutz) Do we still need to check the second condition?
	if vmopv1util.IsClasslessVM(*vmCtx.VM) &&
		pkgcfg.FromContext(vmCtx).Features.VMImportNewNet {

		// If VM was not deployed from a class, then synthesize the class from
		// the underlying VM.
		vmCtx.Logger.Info("Synthesize class from underlying VM")
		return getVirtualMachineClassFromVM(vmCtx)
	}

	obj, err := getVirtualMachineClassFromClassName(vmCtx, k8sClient)
	if err != nil {
		reason, msg := errToConditionReasonAndMessage(err)
		conditions.MarkFalse(
			vmCtx.VM, vmopv1.VirtualMachineConditionClassReady, reason, "%s", msg)
		return vmopv1.VirtualMachineClass{}, err
	}

	// A class that is not backfilled yet is not ready, and the caller marks the
	// condition False, see IsVirtualMachineClassReady. Marking it True here
	// first would flip the condition, and reset its transition time, on every
	// reconcile.
	if classzone.IsBackfilled(obj.Annotations) {
		conditions.MarkTrue(vmCtx.VM, vmopv1.VirtualMachineConditionClassReady)
	}

	return obj, nil
}

// ClassNotReadyReason is the reason of the VM's class condition while the class
// is waiting for zone data.
const ClassNotReadyReason = "ClassNotReady"

// IsVirtualMachineClassReady returns false, and marks the VM's class condition
// False, if the class cannot be used yet. A class is ready only if it carries
// the current zone backfill version, which the class mutation webhook sets once
// every default of the class that needs zone data, such as the minimum host
// CPU frequency, is resolved. Until then the class does not yet say what a VM
// gets. This reads the class itself and never a condition on it.
func IsVirtualMachineClassReady(
	vmCtx pkgctx.VirtualMachineContext,
	class *vmopv1.VirtualMachineClass) bool {

	if classzone.IsBackfilled(class.Annotations) {
		return true
	}

	conditions.MarkFalse(
		vmCtx.VM,
		vmopv1.VirtualMachineConditionClassReady,
		ClassNotReadyReason,
		"Class %s is waiting for zone data",
		class.Name)

	return false
}

func getVirtualMachineClassFromVM(
	vmCtx pkgctx.VirtualMachineContext) (vmopv1.VirtualMachineClass, error) {

	if vmCtx.MoVM.Config == nil {
		return vmopv1.VirtualMachineClass{},
			fmt.Errorf("cannot synthesize class from nil ConfigInfo")
	}

	configSpec := vmCtx.MoVM.Config.ToConfigSpec()
	rawConfigSpec, err := util.MarshalConfigSpecToJSON(configSpec)
	if err != nil {
		return vmopv1.VirtualMachineClass{}, err
	}

	var obj vmopv1.VirtualMachineClass
	obj.Spec.ConfigSpec = rawConfigSpec
	obj.Spec.CPU = vmopv1.FixedClassInt(vmCtx.MoVM.Config.Hardware.NumCPU)
	// Please note that the VMODL (https://via.vmw.com/vm-configinfo-memorymb)
	// for a VM's hardware.memoryMB does not indicate this is the scientific
	// MiB. The name of the property has the suffix "MB", which certainly
	// implies base-10 instead of base-2. However, when looking at a VM in
	// production with "8GB" of memory, the field hardware.memoryMB has a value
	// of 8192, which is actually 8GiB. Therefore this next line uses the K8s
	// resource unit (https://via.vmw.com/k8s-meaning-of-mem) for base-2, "Mi",
	// instead of "M" for base-10.
	memoryQuantity := resource.MustParse(
		fmt.Sprintf("%dMi", vmCtx.MoVM.Config.Hardware.MemoryMB))
	obj.Spec.Memory = vmopv1.FixedClassResource(memoryQuantity)

	return obj, nil
}

func getVirtualMachineClassFromClassName(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client) (vmopv1.VirtualMachineClass, error) {

	var (
		obj vmopv1.VirtualMachineClass
		key = ctrlclient.ObjectKey{
			Name:      vmCtx.VM.Spec.ClassName,
			Namespace: vmCtx.VM.Namespace,
		}
	)

	if err := k8sClient.Get(vmCtx, key, &obj); err != nil {
		return vmopv1.VirtualMachineClass{}, err
	}

	return obj, nil
}

// GetVirtualMachineImageSpecAndStatus returns either the VirtualMachineImage
// or ClusterVirtualMachineImage resource, as well as its spec and status, for
// the resource used to deploy a VM.
//
// Please note, this function is *not* designed to be invoked in the "update"
// VM workflow. This function assumes it is only ever invoked as part of the
// "create" workflow. For example, spec.image *can* be nil during the update
// workflow for imported VMs, and that is perfectly legal. However, this
// function marks a VM in error during the create workflow if spec.image is nil.
func GetVirtualMachineImageSpecAndStatus(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client) (ctrlclient.Object, vmopv1.VirtualMachineImageSpec, vmopv1.VirtualMachineImageStatus, error) {

	if vmCtx.VM.Spec.Image == nil {
		// This should never be possible in production as this function is
		// only called in the create workflow, where spec.image is never nil.
		// Still, it's better to test for this and set a condition in case the
		// call stack for this function changes.
		const (
			reason  = "NotSet"
			message = "spec.image is not set; set it to the name of a " +
				"VirtualMachineImage or ClusterVirtualMachineImage " +
				"to create the VM"
		)
		conditions.MarkFalse(
			vmCtx.VM,
			vmopv1.VirtualMachineConditionImageReady,
			reason,
			"%s", message)
		return nil,
			vmopv1.VirtualMachineImageSpec{},
			vmopv1.VirtualMachineImageStatus{},
			fmt.Errorf("%s: %s", reason, message)
	}

	var (
		obj    ctrlclient.Object
		objErr error
		spec   vmopv1.VirtualMachineImageSpec
		status vmopv1.VirtualMachineImageStatus
		key    = ctrlclient.ObjectKey{
			Name:      vmCtx.VM.Spec.Image.Name,
			Namespace: vmCtx.VM.Namespace,
		}
	)

	switch vmCtx.VM.Spec.Image.Kind {
	case "VirtualMachineImage":
		var img vmopv1.VirtualMachineImage
		if objErr = k8sClient.Get(vmCtx, key, &img); objErr == nil {
			obj, spec, status = &img, img.Spec, img.Status
		}

	case "ClusterVirtualMachineImage":
		key.Namespace = ""
		var img vmopv1.ClusterVirtualMachineImage
		if objErr = k8sClient.Get(vmCtx, key, &img); objErr == nil {
			obj, spec, status = &img, img.Spec, img.Status
		}
	case "":
		// This is only possible IFF VirtualMachine API resources created at a
		// schema version prior to spec.image were not yet deployed when VM Op
		// as upgraded to the schema version with spec.image. This means the
		// create webhook did not run for those resources, populating their
		// spec.image from spec.imageName. Therefore, to be safe, this case
		// does what the webhook does -- looks up the image by both vmi and
		// friendly name.
		if img, err := vmopv1util.ResolveImageName(
			vmCtx,
			k8sClient,
			vmCtx.VM.Namespace,
			vmCtx.VM.Spec.Image.Name); err != nil {

			objErr = err
		} else {
			switch timg := img.(type) {
			case *vmopv1.VirtualMachineImage:
				vmCtx.VM.Spec.Image = &vmopv1.VirtualMachineImageRef{
					Kind: "VirtualMachineImage",
					Name: timg.Name,
				}
				obj, spec, status = timg, timg.Spec, timg.Status
			case *vmopv1.ClusterVirtualMachineImage:
				vmCtx.VM.Spec.Image = &vmopv1.VirtualMachineImageRef{
					Kind: "ClusterVirtualMachineImage",
					Name: timg.Name,
				}
				obj, spec, status = timg, timg.Spec, timg.Status
			}
		}
	default:
		// This should never be possible in production as this function is
		// only called in the create workflow, where spec.image is never nil.
		// Still, it's better to test for this and set a condition in case the
		// call stack for this function changes.
		reason := "UnknownKind"
		msg := vmCtx.VM.Spec.Image.Kind
		conditions.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionImageReady, reason, "%s", msg)

		return nil,
			vmopv1.VirtualMachineImageSpec{},
			vmopv1.VirtualMachineImageStatus{},
			fmt.Errorf("%s: %s", reason, msg)
	}

	if objErr != nil {
		reason := "Unknown"
		if apierrors.IsNotFound(objErr) {
			reason = "NotFound"
		}
		msg := objErr.Error()
		conditions.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionImageReady, reason, "%s", msg)

		return nil,
			vmopv1.VirtualMachineImageSpec{},
			vmopv1.VirtualMachineImageStatus{},
			fmt.Errorf("%s: %w", msg, objErr)
	}

	// Ensure the GVK for the object is synced back into the object since
	// the object's APIVersion and Kind fields may be used later.
	if err := kube.SyncGVKToObject(obj, k8sClient.Scheme()); err != nil {
		return nil,
			vmopv1.VirtualMachineImageSpec{},
			vmopv1.VirtualMachineImageStatus{},
			err
	}

	imageReadyCond := conditions.Get(obj.(conditions.Getter), vmopv1.ReadyConditionType)
	if imageReadyCond == nil || imageReadyCond.Status != metav1.ConditionTrue {
		const vmiNotReadyMessage = "VirtualMachineImage is not ready"

		reason := "NotReady"
		message := vmiNotReadyMessage
		if imageReadyCond != nil {
			reason = imageReadyCond.Reason
			message = imageReadyCond.Message
		}

		conditions.MarkFalse(
			vmCtx.VM,
			vmopv1.VirtualMachineConditionImageReady,
			reason,
			"%s", message)

		return nil,
			vmopv1.VirtualMachineImageSpec{},
			vmopv1.VirtualMachineImageStatus{},
			errors.New(vmiNotReadyMessage)
	}

	c := conditions.TrueCondition(vmopv1.VirtualMachineConditionImageReady)
	c.Message = fmt.Sprintf("VirtualMachineImage was ready at %s",
		imageReadyCond.LastTransitionTime.Format(time.RFC3339))
	conditions.Set(vmCtx.VM, c)

	return obj, spec, status, nil
}

func getSecretData(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client,
	resName, resKey string,
	isCloudInitSecret bool) (map[string]string, error) {

	var data map[string]string

	// For backwards compat use a ConfigMap when V1alpha1ConfigMapTransportAnnotation is set. In v1a1, either a
	// Secret and ConfigMap was supported for metadata (bootstrap) as separate fields, but later versions only
	// supports Secrets for bootstrap data.
	useConfigMap := false
	if _, ok := vmCtx.VM.Annotations[vmopv1.V1alpha1ConfigMapTransportAnnotation]; ok {
		useConfigMap = true
	}

	key := ctrlclient.ObjectKey{Name: resName, Namespace: vmCtx.VM.Namespace}
	if useConfigMap {
		configMap := &corev1.ConfigMap{}
		if err := k8sClient.Get(vmCtx, key, configMap); err != nil {
			reason, msg := errToConditionReasonAndMessage(err)
			conditions.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady, reason, "%s", msg)
			return nil, err
		}

		data = configMap.Data
	} else {
		secret := &corev1.Secret{}
		if err := k8sClient.Get(vmCtx, key, secret); err != nil {
			reason, msg := errToConditionReasonAndMessage(err)
			conditions.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady, reason, "%s", msg)
			return nil, err
		}

		data = make(map[string]string, len(secret.Data))

		for k, v := range secret.Data {
			data[k] = string(v)
		}
	}

	if resKey != "" {
		secretKeys := []string{resKey}
		if isCloudInitSecret {
			// Hack: the v1a1 bootstrap did not have a Key field so for CloudInit we'd check
			// for a few well-known keys. Check for the existence of those other keys when
			// dealing with a CloudInit Secret so existing v1a1 users continue to work.
			secretKeys = append(secretKeys, vmlifecycle.CloudInitUserDataSecretKeys...)
		}

		found := false
		for _, k := range secretKeys {
			if _, ok := data[k]; ok {
				found = true
				break
			}
		}

		if !found && isCloudInitSecret && resKey == "user-data" {
			// Hack: If we didn't find the CloudInit userdata in any of secretKeys, look for
			// ssh-public-keys. This is to allow v1a1 users that did not provide any userdata
			// to continue to work. Note that in v1a2+, we use "user-data" as the key when
			// converting from v1a1. In v1a2+ we have Bootstrap.CloudInit.SSHAuthorizedKeys as
			// the formal way to specify this.
			_, found = data["ssh-public-keys"]
		}

		if !found {
			err := fmt.Errorf("required key %q not found in Secret %s", resKey, resName)
			conditions.MarkError(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady, "RequiredKeyNotFound", err)
			return nil, err
		}
	}

	return data, nil
}

func GetVirtualMachineBootstrap(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client) (vmlifecycle.BootstrapData, error) {

	bootstrapSpec := vmCtx.VM.Spec.Bootstrap
	if bootstrapSpec == nil {
		conditions.Delete(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)
		return vmlifecycle.BootstrapData{}, nil
	}

	var data, vAppData map[string]string
	var vAppExData map[string]map[string]string
	var cloudConfigSecretData *cloudinit.CloudConfigSecretData
	var sysprepSecretData *sysprep.SecretData
	var linuxPrepSecretData *linuxprep.SecretData

	if v := bootstrapSpec.CloudInit; v != nil {
		if cooked := v.CloudConfig; cooked != nil {
			out, err := cloudinit.GetCloudConfigSecretData(
				vmCtx,
				k8sClient,
				vmCtx.VM.Namespace,
				*cooked)
			if err != nil {
				reason, msg := errToConditionReasonAndMessage(err)
				conditions.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady, reason, "%s", msg)
				return vmlifecycle.BootstrapData{}, err
			}
			cloudConfigSecretData = &out
		} else if raw := v.RawCloudConfig; raw != nil {
			var err error
			data, err = getSecretData(vmCtx, k8sClient, raw.Name, raw.Key, true)
			if err != nil {
				reason, msg := errToConditionReasonAndMessage(err)
				conditions.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady, reason, "%s", msg)
				return vmlifecycle.BootstrapData{}, err
			}
		}
	} else if v := bootstrapSpec.Sysprep; v != nil {
		if cooked := v.Sysprep; cooked != nil {
			out, err := sysprep.GetSysprepSecretData(
				vmCtx,
				k8sClient,
				vmCtx.VM.Namespace,
				cooked)
			if err != nil {
				reason, msg := errToConditionReasonAndMessage(err)
				conditions.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady, reason, "%s", msg)
				return vmlifecycle.BootstrapData{}, err
			}
			sysprepSecretData = &out
		} else if raw := v.RawSysprep; raw != nil {
			var err error
			data, err = getSecretData(vmCtx, k8sClient, raw.Name, raw.Key, false)
			if err != nil {
				reason, msg := errToConditionReasonAndMessage(err)
				conditions.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady, reason, "%s", msg)
				return vmlifecycle.BootstrapData{}, err
			}
		}
	} else if v := bootstrapSpec.LinuxPrep; v != nil {
		out, err := linuxprep.GetLinuxPrepSecretData(
			vmCtx,
			k8sClient,
			vmCtx.VM.Namespace,
			v)
		if err != nil {
			reason, msg := errToConditionReasonAndMessage(err)
			conditions.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady, reason, "%s", msg)
			return vmlifecycle.BootstrapData{}, err
		}
		linuxPrepSecretData = &out
	}

	// vApp bootstrap can be used alongside LinuxPrep/Sysprep.
	if vApp := bootstrapSpec.VAppConfig; vApp != nil {

		if vApp.RawProperties != "" {
			var err error
			vAppData, err = getSecretData(vmCtx, k8sClient, vApp.RawProperties, "", false)
			if err != nil {
				reason, msg := errToConditionReasonAndMessage(err)
				conditions.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady, reason, "%s", msg)
				return vmlifecycle.BootstrapData{}, err
			}

		} else {
			for _, p := range vApp.Properties {
				from := p.Value.From
				if from == nil {
					continue
				}

				if data, ok := vAppExData[from.Name]; !ok {
					// Do the easy thing here and carry along each Secret's entire data. We could instead
					// shoehorn this in the vAppData with a concat key using an invalid k8s name delimiter.
					fromData, err := getSecretData(vmCtx, k8sClient, from.Name, from.Key, false)
					if err != nil {
						reason, msg := errToConditionReasonAndMessage(err)
						conditions.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady, reason, "%s", msg)
						return vmlifecycle.BootstrapData{}, err
					}

					if vAppExData == nil {
						vAppExData = make(map[string]map[string]string)
					}
					vAppExData[from.Name] = fromData
				} else if from.Key != "" {
					if _, ok := data[from.Key]; !ok {
						err := fmt.Errorf("required key %q not found in vApp Properties Secret %s", from.Key, from.Name)
						conditions.MarkError(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady, "RequiredKeyNotFound", err)
						return vmlifecycle.BootstrapData{}, err
					}
				}
			}
		}
	}

	conditions.MarkTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)

	return vmlifecycle.BootstrapData{
		Data:        data,
		VAppData:    vAppData,
		VAppExData:  vAppExData,
		CloudConfig: cloudConfigSecretData,
		Sysprep:     sysprepSecretData,
		LinuxPrep:   linuxPrepSecretData,
	}, nil
}

func GetVMSetResourcePolicy(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client) (*vmopv1.VirtualMachineSetResourcePolicy, error) {

	var rpName string
	if reserved := vmCtx.VM.Spec.Reserved; reserved != nil {
		rpName = reserved.ResourcePolicyName
	}
	if rpName == "" {
		conditions.Delete(vmCtx.VM, vmopv1.VirtualMachineConditionVMSetResourcePolicyReady)
		return nil, nil
	}

	key := ctrlclient.ObjectKey{Name: rpName, Namespace: vmCtx.VM.Namespace}
	resourcePolicy := &vmopv1.VirtualMachineSetResourcePolicy{}
	if err := k8sClient.Get(vmCtx, key, resourcePolicy); err != nil {
		reason, msg := errToConditionReasonAndMessage(err)
		conditions.MarkFalse(vmCtx.VM, vmopv1.VirtualMachineConditionVMSetResourcePolicyReady, reason, "%s", msg)
		return nil, err
	}

	// The VirtualMachineSetResourcePolicy doesn't have a Ready condition or field but don't
	// allow a VM to use a policy that's being deleted.
	if !resourcePolicy.DeletionTimestamp.IsZero() {
		err := fmt.Errorf("VirtualMachineSetResourcePolicy is being deleted")
		conditions.MarkError(vmCtx.VM, vmopv1.VirtualMachineConditionVMSetResourcePolicyReady,
			"NotReady", err)
		return nil, err
	}

	conditions.MarkTrue(vmCtx.VM, vmopv1.VirtualMachineConditionVMSetResourcePolicyReady)

	return resourcePolicy, nil
}

// AddInstanceStorageVolumes checks if VM class is configured with instance storage volumes and appends the
// volumes to the VM's Spec if not already done. Return true if the VM had or now has instance storage volumes.
func AddInstanceStorageVolumes(
	vmCtx pkgctx.VirtualMachineContext,
	is vmopv1.InstanceStorage) (bool, bool) {

	if vmopv1util.IsInstanceStoragePresent(vmCtx.VM) {
		// Instance storage disks are copied from the class to the VM only once, regardless
		// if the class changes.
		return true, false
	}

	if len(is.Volumes) == 0 {
		return false, false
	}

	volumes := make([]vmopv1.VirtualMachineVolume, 0, len(is.Volumes))

	for _, isv := range is.Volumes {
		name := constants.InstanceStoragePVCNamePrefix + uuid.NewString()

		vmv := vmopv1.VirtualMachineVolume{
			Name: name,
			VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
				PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
					PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: name,
						ReadOnly:  false,
					},
					InstanceVolumeClaim: &vmopv1.InstanceVolumeClaimVolumeSource{
						StorageClass: is.StorageClass,
						Size:         isv.Size,
					},
				},
			},
		}
		volumes = append(volumes, vmv)
	}

	vmCtx.VM.Spec.Volumes = append(vmCtx.VM.Spec.Volumes, volumes...)
	return true, true
}

func GetVMClassConfigSpec(
	ctx context.Context,
	raw json.RawMessage) (vimtypes.VirtualMachineConfigSpec, error) {

	// A class can have no raw ConfigSpec, for example when conversion promoted
	// every key to a typed preset.
	if len(raw) == 0 {
		return vimtypes.VirtualMachineConfigSpec{}, nil
	}

	configSpec, err := util.UnmarshalConfigSpecFromJSON(raw)
	if err != nil {
		return vimtypes.VirtualMachineConfigSpec{}, err
	}
	util.SanitizeVMClassConfigSpec(ctx, &configSpec)

	return configSpec, nil
}

// GetProjectedVMClassConfigSpec returns the class's ConfigSpec with its typed
// CPU and memory presets rendered back into it, so that updates and resizes
// see the same presets as create, whether the class holds them as typed
// policies or, for presets conversion has not promoted, in the raw ConfigSpec.
func GetProjectedVMClassConfigSpec(
	ctx context.Context,
	spec *vmopv1.VirtualMachineClassSpec) (vimtypes.VirtualMachineConfigSpec, error) {

	raw, err := vmopv1.ProjectClassConfigSpec(spec)
	if err != nil {
		return vimtypes.VirtualMachineConfigSpec{}, fmt.Errorf(
			"failed to project class presets: %w", err)
	}
	if len(raw) == 0 {
		return vimtypes.VirtualMachineConfigSpec{}, nil
	}
	return GetVMClassConfigSpec(ctx, raw)
}

// GetVMClassConfigSpecFromClassName retrieves the VM Class config spec from a
// VM Class identified by className and namespace. It returns the config spec
// derived from either the VM Class's ConfigSpec field or from its hardware
// devices.
func GetVMClassConfigSpecFromClassName(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	className, namespace string,
) (vimtypes.VirtualMachineConfigSpec, error) {

	return virtualmachine.ClassConfigSpecForName(ctx, k8sClient, className, namespace)
}

// GetConfigSpecFromOVFCache retrieves the VM config spec from a
// VirtualMachineImageCache for OVF images.
func GetConfigSpecFromOVFCache(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vmiCache vmopv1.VirtualMachineImageCache) (
	vimtypes.VirtualMachineConfigSpec, error) {

	var ovfConfigMap corev1.ConfigMap
	if err := k8sClient.Get(
		ctx,
		ctrlclient.ObjectKey{
			Namespace: vmiCache.Namespace,
			Name:      vmiCache.Status.OVF.ConfigMapName,
		},
		&ovfConfigMap); err != nil {

		return vimtypes.VirtualMachineConfigSpec{}, fmt.Errorf(
			"failed to get ovf configmap: %w, %w",
			err,
			pkgerr.VMICacheNotReadyError{Name: vmiCache.Name})
	}

	var ovfEnvelope ovf.Envelope
	if err := yaml.Unmarshal(
		[]byte(ovfConfigMap.Data[contentlibrary.ConfigMapValueKey]), &ovfEnvelope); err != nil {

		return vimtypes.VirtualMachineConfigSpec{},
			fmt.Errorf("failed to unmarshal ovf yaml into envelope: %w", err)
	}

	configSpec, err := ovfEnvelope.ToConfigSpec()
	if err != nil {
		return vimtypes.VirtualMachineConfigSpec{},
			fmt.Errorf("failed to transform ovf to config spec: %w", err)
	}

	return configSpec, nil
}

// imageTypeOVF and imageTypeVM are the lower-cased image status types of an OVF
// image and a VM-backed image.
const (
	imageTypeOVF = "ovf"
	imageTypeVM  = "vm"
)

// imageTypeBlob is the image status type of a blob image. It equals the
// content library item type, whose case may differ from the image status type,
// so compare with isBlobImageType.
const imageTypeBlob = contentlibrary.ItemTypeBlob

// isBlobImageType returns true if the image status type is a blob type.
func isBlobImageType(imageType string) bool {
	return vmopv1util.IsBlobImageType(imageType)
}

// errBlobImageCachedAsOVF is returned when an image has the BLOB status type
// but its VirtualMachineImageCache is ready with an OVF status and no blob
// status. Either the content library item is not a blob item, or the cache was
// written by an older controller that recorded every item as OVF and has not
// been refreshed yet.
var errBlobImageCachedAsOVF = errors.New(
	"image type is BLOB but the content library item is cached as OVF: " +
		"the item may not be a blob item, or its cache is not refreshed yet")

// GetBlobMetadataFromCache reads and parses the metadata.json of a blob image
// from the ConfigMap named by the VirtualMachineImageCache's status.blob. It
// returns a VMICacheNotReadyError if the ConfigMap does not exist or does not
// hold the metadata for the content version in status.blob.
func GetBlobMetadataFromCache(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vmiCache vmopv1.VirtualMachineImageCache) (*blobtemplate.Metadata, error) {

	if vmiCache.Status.Blob == nil {
		return nil, pkgerr.VMICacheNotReadyError{
			Message: "blob status not set",
			Name:    vmiCache.Name,
		}
	}

	var configMap corev1.ConfigMap
	if err := k8sClient.Get(
		ctx,
		ctrlclient.ObjectKey{
			Namespace: vmiCache.Namespace,
			Name:      vmiCache.Status.Blob.ConfigMapName,
		},
		&configMap); err != nil {

		return nil, fmt.Errorf(
			"failed to get blob configmap: %w, %w",
			err,
			pkgerr.VMICacheNotReadyError{Name: vmiCache.Name})
	}

	// The ConfigMap is written before the VMIC status update becomes visible, so
	// it may already hold the metadata of a newer version than the cached files.
	if v := vmiCache.Status.Blob.ProviderVersion; configMap.Data[contentlibrary.ConfigMapContentVersionKey] != v {
		return nil, pkgerr.VMICacheNotReadyError{
			Message: "blob metadata version mismatch",
			Name:    vmiCache.Name,
		}
	}

	md, err := blobtemplate.Parse(configMap.Data[contentlibrary.ConfigMapValueKey])
	if err != nil {
		return nil, fmt.Errorf(
			"invalid blob configmap %s: %w",
			ctrlclient.ObjectKeyFromObject(&configMap), err)
	}

	return md, nil
}

// GetVirtualMachineImageCache retrieves and validates a
// VirtualMachineImageCache resource. It fetches the cache object using the
// provided itemID and podNamespace, then validates that the hardware is ready
// by checking the HardwareReady condition. For OVF image types, it also
// ensures the OVF status exists and the provider version matches the expected
// itemVersion. For blob image types, it does the same for the blob status, and
// returns a not-ready error naming both types if the cache is ready with an OVF
// status but no blob status. Returns the validated cache object or an error if
// the cache is not found or not ready.
func GetVirtualMachineImageCache(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	itemID, itemVersion, imageType, podNamespace string,
) (vmopv1.VirtualMachineImageCache, error) {

	var (
		vmiCache    vmopv1.VirtualMachineImageCache
		vmiCacheKey = ctrlclient.ObjectKey{
			Namespace: podNamespace,
			Name:      util.VMIName(itemID),
		}
	)

	// Get the VirtualMachineImageCache resource.
	if err := k8sClient.Get(ctx, vmiCacheKey, &vmiCache); err != nil {
		return vmopv1.VirtualMachineImageCache{},
			fmt.Errorf("failed to get vmi cache object: %w, %w",
				err,
				pkgerr.VMICacheNotReadyError{Name: vmiCacheKey.Name})
	}

	// Check if the hardware is ready.
	hardwareReadyCondition := conditions.Get(
		vmiCache,
		vmopv1.VirtualMachineImageCacheConditionHardwareReady)

	switch {
	case isBlobImageType(imageType) &&
		hardwareReadyCondition != nil &&
		hardwareReadyCondition.Status == metav1.ConditionTrue &&
		vmiCache.Status.Blob == nil &&
		vmiCache.Status.OVF != nil:

		return vmopv1.VirtualMachineImageCache{},
			fmt.Errorf("%w: %w",
				errBlobImageCachedAsOVF,
				pkgerr.VMICacheNotReadyError{Name: vmiCache.Name})

	case hardwareReadyCondition != nil &&
		hardwareReadyCondition.Status == metav1.ConditionFalse:

		return vmopv1.VirtualMachineImageCache{},
			fmt.Errorf("failed to get hardware: %s: %w",
				hardwareReadyCondition.Message,
				pkgerr.VMICacheNotReadyError{Name: vmiCache.Name})

	case hardwareReadyCondition == nil,
		hardwareReadyCondition.Status != metav1.ConditionTrue,
		imageType == "ovf" && vmiCache.Status.OVF == nil,
		imageType == "ovf" && vmiCache.Status.OVF.ProviderVersion != itemVersion,
		isBlobImageType(imageType) && vmiCache.Status.Blob == nil,
		isBlobImageType(imageType) && vmiCache.Status.Blob.ProviderVersion != itemVersion:

		return vmopv1.VirtualMachineImageCache{},
			pkgerr.VMICacheNotReadyError{
				Message: "hardware not ready",
				Name:    vmiCacheKey.Name,
			}
	}

	return vmiCache, nil
}

// GetAttachedDiskUUIDToPVC returns a map of disk UUID to PVC object for all
// attached disks by checking for volumes that have a PersistentVolumeClaim.
func GetAttachedDiskUUIDToPVC(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client) (map[string]corev1.PersistentVolumeClaim, error) {

	var (
		vm   = vmCtx.VM
		moVM = vmCtx.MoVM
	)

	info, ok := pkgvol.FromContext(vmCtx)
	if !ok {
		info = pkgvol.GetVolumeInfoFromVM(vm, moVM)
	}

	// Filter out disks with invalid paths.
	info.Disks = slices.DeleteFunc(info.Disks, func(e pkgvol.VirtualDiskInfo) bool {
		var diskPath object.DatastorePath
		return !diskPath.FromString(e.FileName)
	})

	diskUUIDToPVC := map[string]corev1.PersistentVolumeClaim{}
	for _, disk := range info.Disks {
		vol := info.Volumes[disk.Target.String()]

		if vol != nil && vol.PersistentVolumeClaim != nil {
			pvcObj := corev1.PersistentVolumeClaim{}
			objKey := ctrlclient.ObjectKey{Name: vol.PersistentVolumeClaim.ClaimName, Namespace: vmCtx.VM.Namespace}
			if err := k8sClient.Get(vmCtx, objKey, &pvcObj); err != nil {
				return nil, err
			}

			diskUUIDToPVC[disk.UUID] = pvcObj
		}
	}

	return diskUUIDToPVC, nil
}

func GetAttachedClassicDiskUUIDs(vmCtx pkgctx.VirtualMachineContext) map[string]struct{} {
	var (
		vm   = vmCtx.VM
		moVM = vmCtx.MoVM
	)

	info, ok := pkgvol.FromContext(vmCtx)
	if !ok {
		info = pkgvol.GetVolumeInfoFromVM(vm, moVM)
	}

	// Filter out disks with invalid paths.
	info.Disks = slices.DeleteFunc(info.Disks, func(e pkgvol.VirtualDiskInfo) bool {
		var diskPath object.DatastorePath
		return !diskPath.FromString(e.FileName)
	})

	diskUUIDs := map[string]struct{}{}
	for _, disk := range info.Disks {
		vol := info.Volumes[disk.Target.String()]

		if vol != nil && vol.PersistentVolumeClaim == nil {
			diskUUIDs[disk.UUID] = struct{}{}
		}
	}

	return diskUUIDs
}

// GetAdditionalResourcesForBackup returns a list of Kubernetes client objects
// that are relevant for VM backup (e.g. bootstrap referenced resources).
func GetAdditionalResourcesForBackup(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client) ([]ctrlclient.Object, error) {
	var objects []ctrlclient.Object

	if bootstrapSpec := vmCtx.VM.Spec.Bootstrap; bootstrapSpec != nil {
		if v := bootstrapSpec.CloudInit; v != nil {
			if cooked := v.CloudConfig; cooked != nil {
				out, err := cloudinit.GetSecretResources(vmCtx, k8sClient, vmCtx.VM.Namespace, *cooked)
				if err != nil {
					return nil, err
				}
				// GVK is dropped when getting a core K8s resource from client.
				// Add it in backup so that the resource can be applied successfully during restore.
				for i := range out {
					out[i].GetObjectKind().SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("Secret"))
				}
				objects = append(objects, out...)
			} else if raw := v.RawCloudConfig; raw != nil {
				obj, err := getSecretOrConfigMapObject(vmCtx, k8sClient, raw.Name, true)
				if err != nil {
					return nil, err
				}
				objects = append(objects, obj)
			}
		} else if v := bootstrapSpec.Sysprep; v != nil {
			if cooked := v.Sysprep; cooked != nil {
				out, err := sysprep.GetSecretResources(vmCtx, k8sClient, vmCtx.VM.Namespace, cooked)
				if err != nil {
					return nil, err
				}
				// GVK is dropped when getting a K8s core resource from client.
				// Add it in backup so that the resource can be applied successfully during restore.
				for i := range out {
					out[i].GetObjectKind().SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("Secret"))
				}
				objects = append(objects, out...)
			} else if raw := v.RawSysprep; raw != nil {
				obj, err := getSecretOrConfigMapObject(vmCtx, k8sClient, raw.Name, true)
				if err != nil {
					return nil, err
				}
				objects = append(objects, obj)
			}
		} else if v := bootstrapSpec.LinuxPrep; v != nil {
			out, err := linuxprep.GetSecretResources(vmCtx, k8sClient, vmCtx.VM.Namespace, v)
			if err != nil {
				return nil, err
			}
			// GVK is dropped when getting a core K8s resource from client.
			// Add it in backup so that the resource can be applied successfully during restore.
			for i := range out {
				out[i].GetObjectKind().SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("Secret"))
			}
			objects = append(objects, out...)
		}

		// Get bootstrap related objects from vAppConfig (can be used alongside LinuxPrep/Sysprep).
		if vApp := bootstrapSpec.VAppConfig; vApp != nil {
			if cooked := vApp.Properties; cooked != nil {
				uniqueSecrets := map[string]struct{}{}
				for _, p := range vApp.Properties {
					if from := p.Value.From; from != nil {
						// vAppConfig Properties are backed by Secret resources only.
						// Only return the secret if it has not already been captured.
						if _, captured := uniqueSecrets[from.Name]; captured {
							continue
						}
						obj, err := getSecretOrConfigMapObject(vmCtx, k8sClient, from.Name, false)
						if err != nil {
							return nil, err
						}
						objects = append(objects, obj)
						uniqueSecrets[from.Name] = struct{}{}
					}
				}
			} else if raw := vApp.RawProperties; raw != "" {
				obj, err := getSecretOrConfigMapObject(vmCtx, k8sClient, raw, true)
				if err != nil {
					return nil, err
				}
				objects = append(objects, obj)
			}
		}
	}

	return objects, nil
}

func getSecretOrConfigMapObject(
	vmCtx pkgctx.VirtualMachineContext,
	k8sClient ctrlclient.Client,
	resourceName string,
	configMapFallback bool) (ctrlclient.Object, error) {
	key := ctrlclient.ObjectKey{Name: resourceName, Namespace: vmCtx.VM.Namespace}
	secret := &corev1.Secret{}
	err := k8sClient.Get(vmCtx, key, secret)
	if err != nil {
		configMap := &corev1.ConfigMap{}
		// For backwards compat if we cannot find the Secret, fallback to a ConfigMap. In v1a1, either a
		// Secret and ConfigMap was supported for metadata (bootstrap) as separate fields, but v1a2 only
		// supports Secrets.
		if configMapFallback && apierrors.IsNotFound(err) {
			if k8sClient.Get(vmCtx, key, configMap) == nil {
				// GVK is dropped when getting a core K8s resource from client.
				// Add it in backup so that the resource can be applied successfully during restore.
				configMap.SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("ConfigMap"))
				err = nil
			}
		}

		return configMap, err
	}

	// GVK is dropped when getting a core K8s resource from client.
	// Add it in backup so that the resource can be applied successfully during restore.
	secret.SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("Secret"))

	return secret, err
}

func isVMPaused(vmCtx pkgctx.VirtualMachineContext) bool {
	byAdmin := paused.ByAdmin(vmCtx.MoVM)
	byDevOps := paused.ByDevOps(vmCtx.VM)

	if byAdmin || byDevOps {
		if vmCtx.VM.Labels == nil {
			vmCtx.VM.Labels = make(map[string]string)
		}
		switch {
		case byAdmin && byDevOps:
			vmCtx.VM.Labels[vmopv1.PausedVMLabelKey] = "both"
		case byAdmin:
			vmCtx.VM.Labels[vmopv1.PausedVMLabelKey] = "admin"
		case byDevOps:
			vmCtx.VM.Labels[vmopv1.PausedVMLabelKey] = "devops"
		}
		return true
	}
	delete(vmCtx.VM.Labels, vmopv1.PausedVMLabelKey)
	return false
}

func ensureValidvTPMConfig(
	vmCtx pkgctx.VirtualMachineContext,
	vmClass vmopv1.VirtualMachineClass,
	devices []vimtypes.BaseVirtualDevice) error {

	for _, device := range devices {
		if _, ok := device.(*vimtypes.VirtualTPM); ok {
			// Source is configured with a vTPM. Ensure
			// the VM being created specifies a class which is
			// configured with a vTPM. If the specified class is
			// not configured with a vTPM, then return an error.
			classConfigSpec, err := GetVMClassConfigSpec(vmCtx, vmClass.Spec.ConfigSpec)
			if err != nil {
				return fmt.Errorf("failed to get configSpec from vm class: %w", err)
			}

			for _, devChanges := range classConfigSpec.DeviceChange {
				if _, ok = devChanges.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualTPM); ok {
					return nil
				}
			}

			return errors.New(errInvalidvTPMConfig)
		}
	}

	return nil
}
