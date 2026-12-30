// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/api/validation"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/sets"
	utilvalidation "k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/apimachinery/pkg/util/validation/field"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	netopv1alpha1 "github.com/vmware-tanzu/net-operator-api/api/v1alpha1"
	vpcv1alpha1 "github.com/vmware-tanzu/nsx-operator/pkg/apis/vpc/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/sysprep"
	ncpv1alpha1 "github.com/vmware-tanzu/vm-operator/external/ncp/api/v1alpha1"
	vspherepolv1 "github.com/vmware-tanzu/vm-operator/external/vsphere-policy/api/v1alpha1"
	"github.com/vmware-tanzu/vm-operator/pkg/builder"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/config"
	"github.com/vmware-tanzu/vm-operator/pkg/topology"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	cloudinitvalidate "github.com/vmware-tanzu/vm-operator/pkg/util/cloudinit/validate"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	netsetutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/networksettings"
	spqutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/spq"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig/anno2extraconfig"
	"github.com/vmware-tanzu/vm-operator/webhooks/common"
)

const (
	webHookName                          = "default"
	isRestrictedNetworkKey               = "IsRestrictedNetwork"
	allowedRestrictedNetworkTCPProbePort = 6443

	vmiKind     = "VirtualMachineImage"
	cvmiKind    = "ClusterVirtualMachineImage"
	vmclassKind = "VirtualMachineClass"

	readinessProbeOnlyOneAction                                 = "only one action can be specified"
	tcpReadinessProbeNotAllowedVPC                              = "VPC networking doesn't allow TCP readiness probe to be specified"
	updatesNotAllowedWhenPowerOn                                = "updates to this field are not allowed when VM power is on"
	addingNewCdromNotAllowedWhenPowerOn                         = "adding new CD-ROMs is not allowed when VM is powered on"
	removingCdromNotAllowedWhenPowerOn                          = "removing CD-ROMs is not allowed when VM is powered on"
	removingBackfilledVolumeNotAllowed                          = "removing volume backfilled from classic disk is not allowed"
	removingVolumeAttributesClassNotAllowed                     = "removing the volume attributes class is not allowed once it is set"
	storagePolicyNotAssociatedOnNSFmt                           = "Storage policy is not associated with the namespace %s by object %s"
	vSphereVolumeSizeNotMBMultiple                              = "value must be a multiple of MB"
	addingModifyingInstanceVolumesNotAllowed                    = "adding or modifying instance storage volume claim(s) is not allowed"
	featureNotEnabled                                           = "the %s feature is not enabled"
	invalidPowerStateOnCreateFmt                                = "cannot set a new VM's power state to %s"
	invalidPowerStateOnUpdateFmt                                = "cannot %s a VM that is %s"
	invalidPowerStateOnUpdateEmptyString                        = "cannot set power state to empty string"
	invalidNextRestartTimeOnCreate                              = "cannot restart VM on create"
	invalidRFC3339NanoTimeFormat                                = "must be formatted as RFC3339Nano"
	invalidNextRestartTimeOnUpdateNow                           = "mutation webhooks are required to restart VM"
	modifyAnnotationNotAllowedForNonAdmin                       = "modifying this annotation is not allowed for non-admin users"
	modifyLabelNotAllowedForNonAdmin                            = "modifying this label is not allowed for non-admin users"
	invalidMinHardwareVersionNotSupported                       = "should be less than or equal to %d"
	invalidMinHardwareVersionDowngrade                          = "cannot downgrade hardware version"
	invalidMinHardwareVersionPowerState                         = "cannot upgrade hardware version unless powered off"
	invalidImageKind                                            = "supported: " + vmiKind + "; " + cvmiKind
	invalidZone                                                 = "cannot use zone that is being deleted"
	restrictedToPrivUsers                                       = "restricted to privileged users"
	controllerBusNumberRangeFmt                                 = "%s controllerBusNumber must be in the range of 0 to %d"
	unitNumberRangeFmt                                          = "%s unitNumber must be in the range of 0 to %d"
	addRestrictedAnnotation                                     = "adding this annotation is restricted to privileged users"
	delRestrictedAnnotation                                     = "removing this annotation is restricted to privileged users"
	modRestrictedAnnotation                                     = "modifying this annotation is restricted to privileged users"
	notUpgraded                                                 = "modifying this VM is not allowed until it is upgraded"
	invalidClassInstanceReference                               = "must specify a valid reference to a VirtualMachineClassInstance object"
	invalidClassInstanceReferenceNotActive                      = "must specify a reference to a VirtualMachineClassInstance object that is active"
	invalidClassInstanceReferenceOwnerMismatch                  = "VirtualMachineClassInstance must be an instance of the VM Class specified by spec.class"
	labelSelectorCanNotContainVMOperatorLabels                  = "label selector can not contain VM Operator managed labels (vmoperator.vmware.com)"
	guestCustomizationVCDParityNotEnabled                       = "VC guest customization VCD parity capability is not enabled"
	bootstrapProviderTypeCannotBeChanged                        = "bootstrap provider type cannot be changed"
	forbiddenRemovableVolume                                    = "cannot remove volume with removable=false"
	requiredDuringSchedulingRequiredDuringExecutionNotSupported = "requiredDuringSchedulingRequiredDuringExecution is not supported"
	requiredDuringExecutionPolicyRequired                       = "requiredDuringSchedulingRequiredDuringExecution requires a RequiredDuringExecutionVMPlacementPolicy in the namespace"

	// ExtraConfig validation error messages.
	extraConfigUseFirstClassFieldFmt       = "%s: use the corresponding first-class field in %s instead"
	extraConfigReservedForSystemFmt        = "%s: this key is reserved for the system"
	extraConfigUseSpecNetworkInterfacesFmt = "%s: use spec.network.interfaces[].vmxnet3 or advancedProperties instead"
	extraConfigUseBareKeyNameFmt           = "%s: use the bare key name without the network device prefix"
	extraConfigDirectBootFmt               = "%s: keys with the prefix directBoot. are managed by the system"
)

var (
	capvDefaultServiceAccount = regexp.MustCompile(`^system:serviceaccount:svc-tkg-[^:]+:(?:default|capv-manager)$`)

	// systemReservedNetworkDeviceProperties is the set of ethernet device suffixes reserved by the system.
	systemReservedNetworkDeviceProperties = map[string]bool{
		"address":                     true,
		"addresstype":                 true,
		"allowguestconnectioncontrol": true,
		"devname":                     true,
		"dvs.connectionid":            true,
		"dvs.portgroupid":             true,
		"dvs.portid":                  true,
		"dvs.switchid":                true,
		"externalid":                  true,
		"filename":                    true,
		"generatedaddress":            true,
		"key":                         true,
		"limit":                       true,
		"measurelatency":              true,
		"migrateconnect":              true,
		"name":                        true,
		"networkname":                 true,
		"opaquenetwork.id":            true,
		"opaquenetwork.type":          true,
		"present":                     true,
		"pxm":                         true,
		"realtime":                    true,
		"reservation":                 true,
		"rtdisableoffload":            true,
		"rtmaxrxqueues":               true,
		"rtmaxtxqueues":               true,
		"rtrxdataringdescsize":        true,
		"rttxdataringdescsize":        true,
		"shares":                      true,
		"startconnected":              true,
		"upt":                         true,
		"uptcompatibility":            true,
		"virtualdev":                  true,
		"vnet":                        true,
		"wakeonpcktrcv":               true,
	}
)

// +kubebuilder:webhook:verbs=create;update,path=/default-validate-vmoperator-vmware-com-v1alpha6-virtualmachine,mutating=false,failurePolicy=fail,groups=vmoperator.vmware.com,resources=virtualmachines,versions=v1alpha6,name=default.validating.virtualmachine.v1alpha6.vmoperator.vmware.com,sideEffects=None,admissionReviewVersions=v1;v1beta1
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachines,verbs=get;list
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachines/status,verbs=get
// +kubebuilder:rbac:groups=netoperator.vmware.com,resources=networksettings,verbs=get;list;watch
// +kubebuilder:rbac:groups=vsphere.policy.vmware.com,resources=requiredduringexecutionvmplacementpolicies,verbs=get;list;watch

// AddToManager adds the webhook to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr ctrlmgr.Manager) error {
	hook, err := builder.NewValidatingWebhook(ctx, mgr, webHookName, NewValidator(mgr.GetClient()))
	if err != nil {
		return fmt.Errorf("failed to create VirtualMachine validation webhook: %w", err)
	}
	mgr.GetWebhookServer().Register(hook.Path, hook)

	return nil
}

// NewValidator returns the package's Validator.
func NewValidator(client ctrlclient.Client) builder.Validator {
	return validator{
		client: client,
		// TODO BMV Use the Context.scheme instead
		converter: runtime.DefaultUnstructuredConverter,
	}
}

type validator struct {
	client    ctrlclient.Client
	converter runtime.UnstructuredConverter
}

// vmFromUnstructured returns the VirtualMachine from the unstructured object.
func (v validator) vmFromUnstructured(obj runtime.Unstructured) (*vmopv1.VirtualMachine, error) {
	vm := &vmopv1.VirtualMachine{}
	if err := v.converter.FromUnstructured(obj.UnstructuredContent(), vm); err != nil {
		return nil, err
	}
	return vm, nil
}

func (v validator) For() schema.GroupVersionKind {
	return vmopv1.GroupVersion.WithKind(reflect.TypeOf(vmopv1.VirtualMachine{}).Name())
}

func (v validator) ValidateCreate(ctx *pkgctx.WebhookRequestContext) admission.Response {
	vm, err := v.vmFromUnstructured(ctx.Obj)
	if err != nil {
		return webhook.Errored(http.StatusBadRequest, err)
	}

	ctx.Context = vmopv1util.GetContextWithWorkloadDomainIsolation(ctx.Context, vm)
	if !pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation {
		ctx.Logger.Info("Disabled WorkloadDomainIsolation capability for this VM")
	}

	var fieldErrs field.ErrorList
	var errs []error

	fieldErrs = append(fieldErrs, v.validateAvailabilityZone(ctx, vm, nil)...)
	fieldErrs = append(fieldErrs, v.validateImageOnCreate(ctx, vm)...)
	fieldErrs = append(fieldErrs, v.validateClassOnCreate(ctx, vm)...)
	fieldErrs = append(fieldErrs, v.validateStorageFields(ctx, vm)...)
	fieldErrs = append(fieldErrs, v.validateCrypto(ctx, vm)...)
	fieldErrs = append(fieldErrs, v.validateBootstrap(ctx, vm)...)

	netFieldErrs, err := v.validateNetwork(ctx, vm, nil)
	if err != nil {
		errs = append(errs, err)
	}
	fieldErrs = append(fieldErrs, netFieldErrs...)

	fieldErrs = append(fieldErrs, v.validateVolumes(ctx, vm, nil)...)
	fieldErrs = append(fieldErrs, v.validateInstanceStorageVolumes(ctx, vm, nil)...)

	probeFieldErrs, err := v.validateReadinessProbe(ctx, vm)
	if err != nil {
		errs = append(errs, err)
	}
	fieldErrs = append(fieldErrs, probeFieldErrs...)

	fieldErrs = append(fieldErrs, v.validateAdvanced(ctx, vm, nil)...)
	fieldErrs = append(fieldErrs, v.validateComputeConfig(ctx, vm)...)
	fieldErrs = append(fieldErrs, v.validatePowerStateOnCreate(ctx, vm)...)
	fieldErrs = append(fieldErrs, v.validateNextRestartTimeOnCreate(ctx, vm)...)
	fieldErrs = append(fieldErrs, v.validateAnnotation(ctx, vm, nil)...)
	fieldErrs = append(fieldErrs, v.validateLabel(ctx, vm, nil)...)
	fieldErrs = append(fieldErrs, v.validateNetworkHostAndDomainName(ctx, vm, nil)...)
	fieldErrs = append(fieldErrs, v.validateMinHardwareVersion(ctx, vm, nil)...)
	fieldErrs = append(fieldErrs, v.validateHardware(ctx, vm, nil)...)
	fieldErrs = append(fieldErrs, v.validateChecks(ctx, vm, nil)...)
	fieldErrs = append(fieldErrs, v.validateNextPowerStateChangeTimeFormat(ctx, vm)...)
	fieldErrs = append(fieldErrs, v.validateBootOptions(ctx, vm, nil)...)
	fieldErrs = append(fieldErrs, v.validateSnapshot(ctx, vm, nil)...)
	fieldErrs = append(fieldErrs, v.validateGroupName(ctx, vm)...)
	fieldErrs = append(fieldErrs, v.validateVMAffinity(ctx, vm, nil)...)
	fieldErrs = append(fieldErrs, v.validateBiosUUID(ctx, vm)...)

	validationErrs := make([]string, 0, len(fieldErrs))
	for _, fieldErr := range fieldErrs {
		validationErrs = append(validationErrs, fieldErr.Error())
	}

	return common.BuildValidationResponse(ctx, nil, validationErrs, errors.Join(errs...))
}

func (v validator) ValidateDelete(*pkgctx.WebhookRequestContext) admission.Response {
	return admission.Allowed("")
}

// Updates to VM's image are only allowed if it is a failed over VM.
func (v validator) validateImageOnUpdate(ctx *pkgctx.WebhookRequestContext, vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {
	var allErrs field.ErrorList

	if pkgcfg.FromContext(ctx).Features.VMIncrementalRestore {
		// Allow resetting of image if this is a failover operation.
		if vmopv1util.IsImagelessVM(*vm) && metav1.HasAnnotation(vm.ObjectMeta, vmopv1.FailedOverVMAnnotation) {
			if !ctx.IsPrivilegedAccount {
				if !vmopv1util.ImageRefsEqual(vm.Spec.Image, oldVM.Spec.Image) {
					allErrs = append(allErrs, field.Forbidden(field.NewPath("spec", "image"), restrictedToPrivUsers))
				}
				if oldVM.Spec.ImageName != vm.Spec.ImageName {
					allErrs = append(allErrs, field.Forbidden(field.NewPath("spec", "imageName"), restrictedToPrivUsers))
				}
			}

			return allErrs
		}
	}

	allErrs = append(allErrs,
		validation.ValidateImmutableField(vm.Spec.ImageName, oldVM.Spec.ImageName, field.NewPath("spec", "imageName"))...)
	allErrs = append(allErrs,
		validation.ValidateImmutableField(vm.Spec.Image, oldVM.Spec.Image, field.NewPath("spec", "image"))...)

	return allErrs
}

// ValidateUpdate validates if the given VirtualMachineSpec update is valid.
// Changes to following fields are not allowed:
//   - Image
//   - ImageName
//   - StorageClass
//   - ResourcePolicyName
//   - Minimum VM Hardware Version
//
// VolumeAttributesClassName cannot be removed once it has been set. Setting it
// or changing it to another value requires the StoragePolicyMutability
// capability to be enabled and the new class to be valid for the VM's
// namespace. Leaving it unchanged is always allowed.
//
// Following fields can only be changed when the VM is powered off.
//   - GuestID
//   - CD-ROM (updating connection state is allowed regardless of power state)
func (v validator) ValidateUpdate(ctx *pkgctx.WebhookRequestContext) admission.Response {
	vm, err := v.vmFromUnstructured(ctx.Obj)
	if err != nil {
		return webhook.Errored(http.StatusBadRequest, err)
	}

	oldVM, err := v.vmFromUnstructured(ctx.OldObj)
	if err != nil {
		return webhook.Errored(http.StatusBadRequest, err)
	}

	ctx.Context = vmopv1util.GetContextWithWorkloadDomainIsolation(ctx.Context, vm)
	if !pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation {
		ctx.Logger.Info("Disabled WorkloadDomainIsolation capability for this VM")
	}

	var fieldErrs field.ErrorList
	var errs []error

	// Check if the VM has been upgraded.
	fieldErrs = append(fieldErrs, v.validateSchemaUpgrade(ctx, vm, oldVM)...)

	// Check if an immutable field has been modified.
	fieldErrs = append(fieldErrs, v.validateImmutableFields(ctx, vm, oldVM)...)

	// First validate any updates to the desired state based on the current
	// power state of the VM.
	fieldErrs = append(fieldErrs, v.validatePowerStateOnUpdate(ctx, vm, oldVM)...)

	// Validations for allowed updates. Return validation responses here for conditional updates regardless
	// of whether the update is allowed or not.
	fieldErrs = append(fieldErrs, v.validateCrypto(ctx, vm)...)
	fieldErrs = append(fieldErrs, v.validateStorageFieldsOnUpdate(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateAvailabilityZone(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateBootstrapProviderImmutable(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateBootstrap(ctx, vm)...)

	netFieldErrs, err := v.validateNetwork(ctx, vm, oldVM)
	if err != nil {
		errs = append(errs, err)
	}
	fieldErrs = append(fieldErrs, netFieldErrs...)

	fieldErrs = append(fieldErrs, v.validateVolumes(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateInstanceStorageVolumes(ctx, vm, oldVM)...)

	probeFieldErrs, err := v.validateReadinessProbe(ctx, vm)
	if err != nil {
		errs = append(errs, err)
	}
	fieldErrs = append(fieldErrs, probeFieldErrs...)

	fieldErrs = append(fieldErrs, v.validateAdvanced(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateComputeConfig(ctx, vm)...)
	fieldErrs = append(fieldErrs, v.validateNextRestartTimeOnUpdate(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateAnnotation(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateMinHardwareVersion(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateLabel(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateNetworkHostAndDomainName(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateHardware(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateChecks(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateNextPowerStateChangeTimeFormat(ctx, vm)...)
	fieldErrs = append(fieldErrs, v.validateBootOptions(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateSnapshot(ctx, vm, oldVM)...)
	fieldErrs = append(fieldErrs, v.validateGroupName(ctx, vm)...)

	validationErrs := make([]string, 0, len(fieldErrs))
	for _, fieldErr := range fieldErrs {
		validationErrs = append(validationErrs, fieldErr.Error())
	}

	return common.BuildValidationResponse(ctx, nil, validationErrs, errors.Join(errs...))
}

func (v validator) validateBootstrapProviderImmutable(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	if ctx.IsPrivilegedAccount {
		return nil
	}

	var fieldErrs field.ErrorList
	p := field.NewPath("spec", "bootstrap")

	oldBS := oldVM.Spec.Bootstrap
	if oldBS == nil {
		return fieldErrs
	}

	bs := vm.Spec.Bootstrap
	if bs == nil {
		return append(fieldErrs, field.Forbidden(p, bootstrapProviderTypeCannotBeChanged))
	}

	// vApp can be combined with LinuxPrep and Sysprep, or used standalone, so don't
	// worry about that here.
	switch {
	case oldBS.CloudInit != nil && bs.CloudInit == nil:
		return append(fieldErrs, field.Forbidden(p.Child("cloudInit"), bootstrapProviderTypeCannotBeChanged))
	case oldBS.LinuxPrep != nil && bs.LinuxPrep == nil:
		return append(fieldErrs, field.Forbidden(p.Child("linuxPrep"), bootstrapProviderTypeCannotBeChanged))
	case oldBS.Sysprep != nil && bs.Sysprep == nil:
		return append(fieldErrs, field.Forbidden(p.Child("sysprep"), bootstrapProviderTypeCannotBeChanged))
	}

	return nil
}

//nolint:gocyclo
func (v validator) validateBootstrap(
	ctx *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList
	bootstrapPath := field.NewPath("spec", "bootstrap")

	var (
		cloudInit  *vmopv1.VirtualMachineBootstrapCloudInitSpec
		linuxPrep  *vmopv1.VirtualMachineBootstrapLinuxPrepSpec
		sysPrep    *vmopv1.VirtualMachineBootstrapSysprepSpec
		vAppConfig *vmopv1.VirtualMachineBootstrapVAppConfigSpec
	)

	if vm.Spec.Bootstrap != nil {
		cloudInit = vm.Spec.Bootstrap.CloudInit
		linuxPrep = vm.Spec.Bootstrap.LinuxPrep
		sysPrep = vm.Spec.Bootstrap.Sysprep
		vAppConfig = vm.Spec.Bootstrap.VAppConfig
	}

	if cloudInit != nil {
		p := bootstrapPath.Child("cloudInit")

		if linuxPrep != nil || sysPrep != nil || vAppConfig != nil {
			allErrs = append(allErrs, field.Forbidden(p,
				"CloudInit may not be used with any other bootstrap provider"))
		}

		if v := cloudInit.CloudConfig; v != nil {
			if cloudInit.RawCloudConfig != nil {
				allErrs = append(allErrs, field.Invalid(p, "cloudInit",
					"cloudConfig and rawCloudConfig are mutually exclusive"))
			}
			allErrs = append(allErrs, cloudinitvalidate.CloudConfigJSONRawMessage(p, *v)...)
		}

	}

	if linuxPrep != nil {
		p := bootstrapPath.Child("linuxPrep")

		if cloudInit != nil || sysPrep != nil {
			allErrs = append(allErrs, field.Forbidden(p,
				"LinuxPrep may not be used with either CloudInit or Sysprep bootstrap providers"))
		}

		if pkgcfg.FromContext(ctx).Features.GuestCustomizationVCDParity {
			if linuxPrep.ScriptText != nil {
				if sc := linuxPrep.ScriptText; sc.From != nil && sc.Value != nil {
					allErrs = append(allErrs, field.Invalid(p.Child("scriptText").Child("value"), "value",
						"from and value are mutually exclusive"))
				}
			}
		} else {
			if linuxPrep.ExpirePasswordAfterNextLogin {
				allErrs = append(allErrs, field.Forbidden(p.Child("expirePasswordAfterNextLogin"),
					guestCustomizationVCDParityNotEnabled))
			}

			if linuxPrep.Password != nil {
				allErrs = append(allErrs, field.Forbidden(p.Child("password"),
					guestCustomizationVCDParityNotEnabled))
			}

			if linuxPrep.ScriptText != nil {
				allErrs = append(allErrs, field.Forbidden(p.Child("scriptText"),
					guestCustomizationVCDParityNotEnabled))
			}
		}
	}

	if sysPrep != nil {
		p := bootstrapPath.Child("sysprep")

		if cloudInit != nil || linuxPrep != nil {
			allErrs = append(allErrs, field.Forbidden(p,
				"Sysprep may not be used with either CloudInit or LinuxPrep bootstrap providers"))
		}

		if sysPrep.Sysprep != nil && sysPrep.RawSysprep != nil {
			allErrs = append(allErrs, field.Invalid(p, "sysPrep",
				"sysprep and rawSysprep are mutually exclusive"))
		} else if sysPrep.Sysprep == nil && sysPrep.RawSysprep == nil {
			allErrs = append(allErrs, field.Invalid(p, "sysPrep",
				"either sysprep or rawSysprep must be provided"))
		}

		if sysPrep.Sysprep != nil {
			allErrs = append(allErrs, v.validateInlineSysprep(ctx, p, vm, sysPrep.Sysprep)...)
		}
	}

	if vAppConfig != nil {
		p := bootstrapPath.Child("vAppConfig")

		if cloudInit != nil {
			allErrs = append(allErrs, field.Forbidden(p,
				"vAppConfig may not be used in conjunction with CloudInit bootstrap provider"))
		}

		if len(vAppConfig.Properties) != 0 && len(vAppConfig.RawProperties) != 0 {
			allErrs = append(allErrs, field.TypeInvalid(p, "vAppConfig",
				"properties and rawProperties are mutually exclusive"))
		}

		for _, property := range vAppConfig.Properties {
			if key := property.Key; key == "" {
				allErrs = append(allErrs, field.Invalid(p.Child("properties").Child("key"), "key",
					"key is a required field in vAppConfig Properties"))
			}
			if value := property.Value; value.From != nil && value.Value != nil {
				allErrs = append(allErrs, field.Invalid(p.Child("properties").Child("value"), "value",
					"from and value are mutually exclusive"))
			}
		}

	}

	return allErrs
}

func (v validator) validateInlineSysprep(
	ctx *pkgctx.WebhookRequestContext,
	p *field.Path,
	vm *vmopv1.VirtualMachine,
	sysprep *sysprep.Sysprep) field.ErrorList {

	var allErrs field.ErrorList
	s := p.Child("sysprep")

	if guiUnattended := sysprep.GUIUnattended; guiUnattended != nil {
		if guiUnattended.AutoLogon && guiUnattended.AutoLogonCount == 0 {
			allErrs = append(allErrs, field.Invalid(s, "guiUnattended",
				"autoLogon requires autoLogonCount to be specified"))
		}

		if guiUnattended.AutoLogon && (guiUnattended.Password == nil || guiUnattended.Password.Name == "") {
			allErrs = append(allErrs, field.Invalid(s, "guiUnattended",
				"autoLogon requires password selector to be set"))
		}
	}

	if identification := sysprep.Identification; identification != nil {
		var domainName string
		if network := vm.Spec.Network; network != nil {
			domainName = network.DomainName
		}
		if domainName != "" && identification.JoinWorkgroup != "" {
			allErrs = append(allErrs, field.Invalid(s, "identification",
				"spec.network.domainName and joinWorkgroup are mutually exclusive"))
		}

		if domainName != "" {
			if identification.DomainAdmin == "" ||
				identification.DomainAdminPassword == nil ||
				identification.DomainAdminPassword.Name == "" {
				allErrs = append(allErrs, field.Invalid(s, "identification",
					"spec.network.domainName requires domainAdmin and domainAdminPassword selector to be set"))
			}
		}

		if identification.JoinWorkgroup != "" {
			if identification.DomainAdmin != "" || identification.DomainAdminPassword != nil || identification.DomainOU != "" {
				allErrs = append(allErrs, field.Invalid(s, "identification",
					"joinWorkgroup and domainAdmin/domainAdminPassword/domainOU are mutually exclusive"))
			}
		}
	}

	if pkgcfg.FromContext(ctx).Features.GuestCustomizationVCDParity {
		if scriptText := sysprep.ScriptText; scriptText != nil {
			if scriptText.From != nil && scriptText.Value != nil {
				allErrs = append(allErrs, field.Invalid(s.Child("scriptText").Child("value"), "value",
					"from and value are mutually exclusive"))
			}
		}
	} else {
		if sysprep.ExpirePasswordAfterNextLogin {
			allErrs = append(allErrs, field.Forbidden(p.Child("expirePasswordAfterNextLogin"),
				guestCustomizationVCDParityNotEnabled))
		}

		if sysprep.ScriptText != nil {
			allErrs = append(allErrs, field.Forbidden(p.Child("scriptText"),
				guestCustomizationVCDParityNotEnabled))
		}
	}

	return allErrs
}

func (v validator) validateImageOnCreate(
	ctx *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var (
		allErrs field.ErrorList
		f       = field.NewPath("spec", "image")
	)

	switch {
	// Imageless VMs are only allowed if the Mobility Import VM, or the Incremental restore FSS is supported.
	case vmopv1util.IsImagelessVM(*vm) &&
		(pkgcfg.FromContext(ctx).Features.VMImportNewNet ||
			pkgcfg.FromContext(ctx).Features.VMIncrementalRestore):
		// TODO: Simplify this once mobility operator starts creating VMs with correct annotation.
		// Skip validations on images if it is a VM that is imported, registered, or failed over.
		if metav1.HasAnnotation(vm.ObjectMeta, vmopv1.ImportedVMAnnotation) ||
			metav1.HasAnnotation(vm.ObjectMeta, vmopv1.RestoredVMAnnotation) ||
			metav1.HasAnnotation(vm.ObjectMeta, vmopv1.FailedOverVMAnnotation) {

			// Restrict creating imageless VM resources to privileged users.
			if !ctx.IsPrivilegedAccount {
				allErrs = append(allErrs, field.Forbidden(f, restrictedToPrivUsers))
			}

			return allErrs
		}

		// Restrict creating imageless VM resources to privileged users.
		// TODO: This should be removed once all consumers have migrated to using annotations.
		if !ctx.IsPrivilegedAccount {
			allErrs = append(allErrs, field.Forbidden(f, restrictedToPrivUsers))
		}

	case vm.Spec.Image == nil:
		allErrs = append(allErrs, field.Required(f, ""))
	case vm.Spec.Image.Kind == "":
		allErrs = append(allErrs, field.Required(f.Child("kind"), invalidImageKind))
	case vm.Spec.Image.Kind != vmiKind && vm.Spec.Image.Kind != cvmiKind:
		allErrs = append(allErrs, field.Invalid(f.Child("kind"), vm.Spec.Image.Kind, invalidImageKind))
	}

	return allErrs
}

func (v validator) validateClassOnCreate(
	ctx *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	if vmopv1util.IsClasslessVM(*vm) {
		f := field.NewPath("spec", "className")

		if pkgcfg.FromContext(ctx).Features.VMImportNewNet {
			if !ctx.IsPrivilegedAccount {
				allErrs = append(allErrs, field.Forbidden(f, restrictedToPrivUsers))
			}
		} else {
			allErrs = append(allErrs, field.Required(f, ""))
		}
	}

	if pkgcfg.FromContext(ctx).Features.ImmutableClasses {
		allErrs = append(allErrs, v.validateClassInstance(ctx, vm)...)
	}

	return allErrs
}

func (v validator) validateClassInstance(ctx *pkgctx.WebhookRequestContext, vm *vmopv1.VirtualMachine) field.ErrorList {
	var allErrs field.ErrorList

	// The mutating webhook ensures that the spec.className and
	// spec.class are both set. Verify if they are valid. However, for
	// pre-v1a4 versions, the class instance will be unset. Return
	// early in that case.

	if vm.Spec.Class == nil {
		return allErrs
	}

	f := field.NewPath("spec", "class")
	classInstance := &vmopv1.VirtualMachineClassInstance{}
	if err := v.client.Get(
		ctx,
		ctrlclient.ObjectKey{Name: vm.Spec.Class.Name, Namespace: vm.Namespace},
		classInstance); err != nil {
		return append(
			allErrs,
			field.Invalid(f.Child("name"), vm.Spec.Class.Name, invalidClassInstanceReference),
		)
	}

	// Specifying an inactive instance is disallowed.
	if _, ok := classInstance.Labels[vmopv1.VMClassInstanceActiveLabelKey]; !ok {
		return append(
			allErrs,
			field.Invalid(f.Child("name"), vm.Spec.Class.Name, invalidClassInstanceReferenceNotActive),
		)
	}

	for _, owner := range classInstance.OwnerReferences {
		if owner.Kind == vmclassKind && owner.Name == vm.Spec.ClassName {
			// The instance is owned by the class specified in spec.className.
			return allErrs
		}
	}

	// The instance does not have an OwnerReference that points to spec.className.
	return append(
		allErrs,
		field.Invalid(f.Child("name"), vm.Spec.Class.Name, invalidClassInstanceReferenceOwnerMismatch))
}

func (v validator) validateClassOnUpdate(ctx *pkgctx.WebhookRequestContext, vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {
	var allErrs field.ErrorList

	if oldVM.Spec.ClassName == vm.Spec.ClassName {
		return allErrs
	}

	if !pkgcfg.FromContext(ctx).Features.VMResizeCPUMemory {
		return append(allErrs,
			validation.ValidateImmutableField(vm.Spec.ClassName, oldVM.Spec.ClassName, field.NewPath("spec", "className"))...)
	}

	if vm.Spec.ClassName == "" {
		if pkgcfg.FromContext(ctx).Features.VMImportNewNet {
			if !ctx.IsPrivilegedAccount {
				// Restrict creating classless VM resources to privileged users.
				allErrs = append(
					allErrs,
					field.Required(field.NewPath("spec", "className"), ""))
			}
		} else {
			allErrs = append(
				allErrs,
				field.Required(field.NewPath("spec", "className"), ""))
		}
	}

	if pkgcfg.FromContext(ctx).Features.ImmutableClasses {
		allErrs = append(allErrs, v.validateClassInstance(ctx, vm)...)
	}

	return allErrs
}

// validateStorageFieldsOnUpdate validates the storage fields when the
// VolumeAttributesClass changes. Unlike spec.storageClass, which is immutable,
// the VolumeAttributesClass can be set or changed after create, but it cannot
// be removed once it is set. The VolumeAttributesClass policy ID takes
// precedence over the StorageClass policy ID, so removing the field would
// silently change the VM's effective storage policy.
func (v validator) validateStorageFieldsOnUpdate(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	if vm.Spec.VolumeAttributesClassName == oldVM.Spec.VolumeAttributesClassName {
		return nil
	}

	if vm.Spec.VolumeAttributesClassName == "" {
		return field.ErrorList{
			field.Forbidden(
				field.NewPath("spec", "volumeAttributesClassName"),
				removingVolumeAttributesClassNotAllowed),
		}
	}

	return v.validateStorageFields(ctx, vm)
}

func (v validator) validateStorageFields(
	ctx *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	objPath := field.NewPath("spec", "storageClass")
	objName := vm.Spec.StorageClass

	if objName == "" {
		// The storage class is required on create. Return here since the
		// checks below all resolve objects by the storage class name.
		return append(allErrs,
			field.Required(objPath, ""))
	}

	// Storage policyID mutability via storage VolumeAttributeClass objects
	// VolumeAttributeClass's policyID trumps StorageClass's policyID.

	if vm.Spec.VolumeAttributesClassName != "" {
		objPath = field.NewPath("spec", "volumeAttributesClassName")
		objName = vm.Spec.VolumeAttributesClassName
	}

	policyID, err := kubeutil.GetStoragePolicyID(ctx, v.client, *vm)
	if err != nil {
		return append(allErrs, field.Invalid(objPath, objName, err.Error()))
	}

	ok, err := spqutil.IsStoragePolicyInNamespace(ctx, v.client, objName, policyID, vm.Namespace)
	if err != nil {
		return append(allErrs, field.Invalid(objPath, objName, err.Error()))
	}

	if !ok {
		allErrs = append(allErrs, field.Invalid(objPath, objName, fmt.Sprintf(storagePolicyNotAssociatedOnNSFmt, vm.Namespace, objName)))
	}

	return allErrs
}

func (v validator) validateCrypto(
	ctx *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var (
		encClassName string
		cryptoPath   = field.NewPath("spec", "crypto")
	)

	if vm.Spec.Crypto != nil {
		encClassName = vm.Spec.Crypto.EncryptionClassName
		if !pkgcfg.FromContext(ctx).Features.BringYourOwnEncryptionKey {
			return field.ErrorList{
				field.Invalid(
					cryptoPath,
					vm.Spec.Crypto,
					fmt.Sprintf(featureNotEnabled, "Bring Your Own Key (Provider)")),
			}
		}
	}

	if encClassName == "" {
		return nil
	}

	var (
		allErrs          field.ErrorList
		encClassNamePath = cryptoPath.Child("encryptionClassName")
	)

	// The VM's storage policy comes from spec.volumeAttributesClassName when the
	// VM is under a VolumeAttributesClass, otherwise from spec.storageClass.
	if ok, _, err := kubeutil.IsEncryptedStoragePolicyForVM(
		ctx,
		v.client,
		vm); err != nil {

		if kubeutil.IsVMUnderVAC(ctx, vm) && apierrors.IsNotFound(err) {
			// The VolumeAttributesClass, or the storage policy it refers to, does
			// not exist. That is a problem with the VM's
			// spec.volumeAttributesClassName, not an internal error of the
			// EncryptionClass.
			allErrs = append(allErrs, field.NotFound(
				field.NewPath("spec", "volumeAttributesClassName"),
				vm.Spec.VolumeAttributesClassName))
		} else {
			allErrs = append(allErrs, field.InternalError(encClassNamePath, err))
		}

	} else if !ok {
		// Return an error on the "vm.Spec.Crypto.EncryptionClassName" path
		// instead of "vm.Spec.StorageClass" or
		// "vm.Spec.VolumeAttributesClassName" because the storage policy is
		// invalid due to the user's choice of encryption class name.
		msg := "requires spec.storageClass specify an encryption storage class"
		if kubeutil.IsVMUnderVAC(ctx, vm) {
			msg = "requires spec.volumeAttributesClassName specify an encryption storage policy"
		}
		allErrs = append(allErrs, field.Invalid(
			encClassNamePath,
			vm.Spec.Crypto.EncryptionClassName,
			msg))
	}

	return allErrs
}

func (v validator) validateNetwork(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) (field.ErrorList, error) {

	var allErrs field.ErrorList

	networkSpec := vm.Spec.Network
	if networkSpec == nil {
		return allErrs, nil
	}

	networkPath := field.NewPath("spec", "network")
	allErrs = append(allErrs, v.validateNetworkSpecWithBootStrap(ctx, networkPath, vm)...)

	if len(networkSpec.Nameservers) > 0 {
		for i, n := range networkSpec.Nameservers {
			if net.ParseIP(n) == nil {
				allErrs = append(allErrs,
					field.Invalid(networkPath.Child("nameservers").Index(i), n, "must be an IPv4 or IPv6 address"))
			}
		}
	}

	if len(networkSpec.Interfaces) > 0 {
		providerTypes, err := netsetutil.GetSupportedProviderTypes(ctx, v.client, vm.Namespace)
		if err != nil {
			return nil, err
		}

		oldExternalRefs := map[string]*vmopv1common.LocalObjectRef{}
		if oldVM != nil && oldVM.Spec.Network != nil {
			for _, i := range oldVM.Spec.Network.Interfaces {
				oldExternalRefs[i.Name] = i.ExternalRef
			}
		}
		// Compare references by API group, kind, and name since the API
		// version does not change which CR is referenced.
		externalRefs := sets.New[string]()

		p := networkPath.Child("interfaces")
		for i, interfaceSpec := range networkSpec.Interfaces {
			p := p.Index(i)

			allErrs = append(allErrs, v.validateNetworkInterfaceSpec(ctx, p, interfaceSpec, vm.Name, providerTypes)...)
			allErrs = append(allErrs, v.validateNetworkInterfaceExternalRef(ctx, p, interfaceSpec, oldExternalRefs[interfaceSpec.Name], providerTypes)...)
			allErrs = append(allErrs, v.validateNetworkInterfaceSpecWithBootstrap(ctx, p, interfaceSpec, vm)...)

			if ref := interfaceSpec.ExternalRef; ref != nil {
				if key := kubeutil.NetworkInterfaceReferenceKey(ref.APIVersion, ref.Kind, ref.Name); key != "" {
					if externalRefs.Has(key) {
						allErrs = append(allErrs, field.Duplicate(p.Child("externalRef"), ref.Name))
					}
					externalRefs.Insert(key)
				}
			}
		}

		allErrs = append(allErrs, v.validateNICUnitNumbers(ctx, vm, oldVM, p)...)
	}

	if len(networkSpec.VLANs) > 0 {
		allErrs = append(allErrs, v.validateNetworkVLANs(ctx, networkPath.Child("vlans"), vm)...)
	}

	if oldVM != nil {
		if pkgcfg.FromContext(ctx).Features.MutableNetworks {
			allErrs = append(allErrs, v.validateNetworkInterfaceMacAddressNotChanged(ctx, vm, oldVM)...)
		}
	}

	return allErrs, nil
}

// validateNetworkInterfaceMacAddressNotChanged tries to check that the MAC address
// for an interface is not changed. From the webhook this is best-effort: one could
// always just remove and then quickly add back the interface with just different
// MAC address.
func (v validator) validateNetworkInterfaceMacAddressNotChanged(
	_ *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	networkSpec := vm.Spec.Network
	if networkSpec == nil || len(networkSpec.Interfaces) == 0 {
		return nil
	}

	oldVMNetworkSpec := oldVM.Spec.Network
	if oldVMNetworkSpec == nil || len(oldVMNetworkSpec.Interfaces) == 0 {
		return nil
	}

	interfaceSpecToKey := func(s vmopv1.VirtualMachineNetworkInterfaceSpec) string {
		return fmt.Sprintf("%s::%s::%s", s.Name, s.Network.Name, s.Network.Kind)
	}

	interfacesToMACs := make(map[string]string, len(oldVMNetworkSpec.Interfaces))
	for _, interfaceSpec := range oldVMNetworkSpec.Interfaces {
		if interfaceSpec.Network == nil {
			// The VM mutation webhook will always set this.
			continue
		}
		interfacesToMACs[interfaceSpecToKey(interfaceSpec)] = interfaceSpec.MACAddr
	}

	var allErrs field.ErrorList

	for i, interfaceSpec := range networkSpec.Interfaces {
		if interfaceSpec.Network == nil {
			continue
		}

		key := interfaceSpecToKey(interfaceSpec)
		if oldMAC, ok := interfacesToMACs[key]; ok && interfaceSpec.MACAddr != oldMAC {
			p := field.NewPath("spec", "network", "interfaces").Index(i).Child("macAddr")
			allErrs = append(allErrs, field.Invalid(p, interfaceSpec.MACAddr, validation.FieldImmutableErrorMsg))
		}
	}

	return allErrs
}

// validateNetworkVLANs validates the VLANs configuration in the network spec.
// VLANs are only supported with CloudInit bootstrap provider.
func (v validator) validateNetworkVLANs(
	ctx *pkgctx.WebhookRequestContext,
	vlansPath *field.Path,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	networkSpec := vm.Spec.Network

	if !pkgcfg.FromContext(ctx).Features.VMVlanSubinterface {
		allErrs = append(allErrs, field.Forbidden(
			vlansPath, fmt.Sprintf(featureNotEnabled, "VLAN Sub Interface"),
		))
		return allErrs
	}

	if vm.Spec.Bootstrap == nil || vm.Spec.Bootstrap.CloudInit == nil {
		allErrs = append(allErrs, field.Forbidden(
			vlansPath, "vlans is available only with the following bootstrap providers: CloudInit",
		))
		return allErrs
	}

	var (
		// Track VLAN Link to an existing interface name
		interfaceNames = sets.New[string]()
		// Track VLAN Link to an existing interface device name
		interfaceDeviceNames = sets.New[string]()
		// Track VLAN IDs per link to detect duplicates.
		vlanIDsPerLink = map[string]map[int64]string{}
	)

	for _, iface := range networkSpec.Interfaces {
		interfaceNames.Insert(iface.Name)
		if iface.GuestDeviceName != "" {
			interfaceDeviceNames.Insert(iface.GuestDeviceName)
		}
	}

	for i, vlanSpec := range networkSpec.VLANs {
		vlanPath := vlansPath.Index(i)

		// Validate VLAN name does not conflict with interface Name or GuestDeviceName.
		if interfaceNames.Has(vlanSpec.Name) {
			allErrs = append(allErrs, field.Invalid(vlanPath.Child("name"), vlanSpec.Name,
				"vlan name must not conflict with an interface name",
			))
		}
		if interfaceDeviceNames.Has(vlanSpec.Name) {
			allErrs = append(allErrs, field.Invalid(vlanPath.Child("name"), vlanSpec.Name,
				"vlan name must not conflict with an interface guestDeviceName",
			))
		}

		// Link is required
		if vlanSpec.Link == "" {
			allErrs = append(allErrs, field.Required(vlanPath.Child("link"),
				"link must reference an interface name",
			))
			continue
		}
		// Validate Link references an existing interface.
		if !interfaceNames.Has(vlanSpec.Link) {
			allErrs = append(allErrs, field.Invalid(vlanPath.Child("link"), vlanSpec.Link,
				"link must reference an existing interface name",
			))
			continue
		}

		// Check for duplicate VLAN IDs on the same parent link.
		if vlanIDsPerLink[vlanSpec.Link] == nil {
			vlanIDsPerLink[vlanSpec.Link] = map[int64]string{}
		}
		if existingVlanName, exists := vlanIDsPerLink[vlanSpec.Link][vlanSpec.ID]; exists {
			allErrs = append(allErrs, field.Invalid(vlanPath.Child("id"), vlanSpec.ID,
				fmt.Sprintf("VLAN ID %d is already used by VLAN %q on the same parent link %q",
					vlanSpec.ID, existingVlanName, vlanSpec.Link),
			))
		} else {
			vlanIDsPerLink[vlanSpec.Link][vlanSpec.ID] = vlanSpec.Name
		}
	}

	return allErrs
}

// Note the code for VDS is basically done, but only support this for VPC right
// now since that is what matters.
var macAddressSupportNetworkGroups = []string{
	// netopv1alpha1.GroupName,
	vpcv1alpha1.GroupVersion.Group,
}

type networkProviderValidation struct {
	group          string
	apiVersion     string
	kinds          []string
	interfaceKinds []string
}

var networkProviderValidations = map[pkgcfg.NetworkProviderType]networkProviderValidation{
	pkgcfg.NetworkProviderTypeVDS: {
		group:          netopv1alpha1.SchemeGroupVersion.Group,
		apiVersion:     netopv1alpha1.SchemeGroupVersion.String(),
		kinds:          []string{"Network"},
		interfaceKinds: []string{"NetworkInterface"},
	},
	pkgcfg.NetworkProviderTypeNSXT: {
		group:          ncpv1alpha1.SchemeGroupVersion.Group,
		apiVersion:     ncpv1alpha1.SchemeGroupVersion.String(),
		kinds:          []string{"VirtualNetwork"},
		interfaceKinds: []string{"VirtualNetworkInterface"},
	},
	pkgcfg.NetworkProviderTypeVPC: {
		group:          vpcv1alpha1.GroupVersion.Group,
		apiVersion:     vpcv1alpha1.SchemeGroupVersion.String(),
		kinds:          []string{"Subnet", "SubnetSet"},
		interfaceKinds: []string{"SubnetPort"},
	},
}

// validateNetworkInterfaceExternalRef validates an interface that uses an
// external network interface CR. The CR is not required to exist yet.
func (v validator) validateNetworkInterfaceExternalRef(
	ctx *pkgctx.WebhookRequestContext,
	interfacePath *field.Path,
	interfaceSpec vmopv1.VirtualMachineNetworkInterfaceSpec,
	oldRef *vmopv1common.LocalObjectRef,
	providerTypes []pkgcfg.NetworkProviderType) field.ErrorList {

	var allErrs field.ErrorList

	ref := interfaceSpec.ExternalRef
	if ref == nil {
		return allErrs
	}

	p := interfacePath.Child("externalRef")

	unchanged := oldRef != nil && *ref == *oldRef

	// With the capability disabled, an unchanged stored reference is allowed
	// so unrelated updates to the VM still succeed.
	if !pkgcfg.FromContext(ctx).Features.BringYourOwnNetworkInterface && !unchanged {
		allErrs = append(allErrs, field.Forbidden(p, "external network interfaces are not enabled"))
	}

	// Only privileged accounts may set or change an externalRef, since sharing
	// a network interface between VMs is not supported. Unchanged references
	// are allowed so non-privileged users can still update the VM.
	if !ctx.IsPrivilegedAccount && !unchanged {
		allErrs = append(allErrs, field.Forbidden(p, "only privileged users may set an external network interface"))
	}

	if interfaceSpec.Network != nil {
		allErrs = append(allErrs, field.Forbidden(p, "network and externalRef are mutually exclusive"))
	}

	if interfaceSpec.MACAddr != "" {
		allErrs = append(allErrs, field.Forbidden(p, "macAddr and externalRef are mutually exclusive"))
	}

	if interfaceSpec.PortSettingName != "" {
		allErrs = append(allErrs, field.Forbidden(p, "portSettingName and externalRef are mutually exclusive"))
	}

	allErrs = append(allErrs, v.validateExternalRefKind(p, ref, providerTypes)...)

	return allErrs
}

// validateExternalRefKind checks that the ExternalRef matches the API group of
// a network provider supported in the namespace and, if so, one of that
// provider's interface kinds. Unlike a network reference, an ExternalRef is
// rejected when no supported provider has an external interface kind (e.g.,
// the Named network provider).
func (v validator) validateExternalRefKind(
	p *field.Path,
	ref *vmopv1common.LocalObjectRef,
	providerTypes []pkgcfg.NetworkProviderType) field.ErrorList {

	gv, err := schema.ParseGroupVersion(ref.APIVersion)
	if err != nil {
		return field.ErrorList{field.Invalid(p.Child("apiVersion"), ref.APIVersion, err.Error())}
	}

	return validateNetworkProviderGroupKind(
		providerTypes,
		p,
		gv,
		ref.Kind,
		func(npv networkProviderValidation) []string { return npv.interfaceKinds },
		true)
}

// validateNetworkProviderGroupKind checks that gv matches the API group of one
// of the network providers in providerTypes and, if so, that kind is one of
// the kinds returned by kindsFn for that provider. When none of providerTypes
// has a validation, the reference is rejected if rejectNoProvider is true, and
// otherwise allowed.
func validateNetworkProviderGroupKind(
	providerTypes []pkgcfg.NetworkProviderType,
	refPath *field.Path,
	gv schema.GroupVersion,
	kind string,
	kindsFn func(networkProviderValidation) []string,
	rejectNoProvider bool) field.ErrorList {

	// Collect validations for all supported provider types in this namespace.
	var validations []networkProviderValidation
	for _, pt := range providerTypes {
		if npv, ok := networkProviderValidations[pt]; ok {
			validations = append(validations, npv)
		}
	}

	if len(validations) == 0 {
		// No validation for any provider type (e.g., Named network provider).
		if rejectNoProvider {
			return field.ErrorList{field.Forbidden(refPath,
				"no network provider in the namespace supports this reference")}
		}
		return nil
	}

	// Each entry in networkProviderValidations has a unique API group, so
	// there is at most one match.
	var matched *networkProviderValidation
	for i := range validations {
		if gv.Group == validations[i].group {
			matched = &validations[i]
			break
		}
	}

	if matched == nil {
		supportedAPIVersions := make([]string, 0, len(validations))
		for _, val := range validations {
			supportedAPIVersions = append(supportedAPIVersions, val.apiVersion)
		}
		// Show the full user-provided APIVersion in the error so the message is
		// as specific as possible, even though only the group determines matching.
		return field.ErrorList{field.NotSupported(refPath.Child("apiVersion"), gv.String(), supportedAPIVersions)}
	}

	// Group matched: check the kind against this provider's supported kinds.
	if kinds := kindsFn(*matched); !slices.Contains(kinds, kind) {
		return field.ErrorList{field.NotSupported(refPath.Child("kind"), kind, kinds)}
	}

	return nil
}

func (v validator) validateNetworkInterfaceNetworkRef(
	_ *pkgctx.WebhookRequestContext,
	providerTypes []pkgcfg.NetworkProviderType,
	interfacePath *field.Path,
	networkGV schema.GroupVersion,
	networkKind string) field.ErrorList {

	return validateNetworkProviderGroupKind(
		providerTypes,
		interfacePath.Child("network"),
		networkGV,
		networkKind,
		func(npv networkProviderValidation) []string { return npv.kinds },
		false)
}

//nolint:gocyclo
func (v validator) validateNetworkInterfaceSpec(
	ctx *pkgctx.WebhookRequestContext,
	interfacePath *field.Path,
	interfaceSpec vmopv1.VirtualMachineNetworkInterfaceSpec,
	vmName string,
	providerTypes []pkgcfg.NetworkProviderType) field.ErrorList {

	var (
		allErrs           field.ErrorList
		networkIfCRName   string
		networkAPIVersion string
		networkName       string
		networkKind       string
	)

	if interfaceSpec.Network != nil {
		networkAPIVersion = interfaceSpec.Network.APIVersion
		networkName = interfaceSpec.Network.Name
		networkKind = interfaceSpec.Network.Kind
	}

	var networkGV schema.GroupVersion
	if networkAPIVersion != "" {
		if gv, err := schema.ParseGroupVersion(networkAPIVersion); err != nil {
			allErrs = append(allErrs, field.Invalid(
				interfacePath.Child("network", "apiVersion"), networkAPIVersion, err.Error()))
		} else {
			networkGV = gv
		}
	}

	if networkGV.Group != "" && networkKind != "" {
		allErrs = append(allErrs,
			v.validateNetworkInterfaceNetworkRef(ctx, providerTypes, interfacePath, networkGV, networkKind)...)
	}

	// The networkInterface CR name ("vmName-networkName-interfaceName" or "vmName-interfaceName") needs to be a DNS1123 Label
	if networkName != "" {
		networkIfCRName = fmt.Sprintf("%s-%s-%s", vmName, networkName, interfaceSpec.Name)
	} else {
		networkIfCRName = fmt.Sprintf("%s-%s", vmName, interfaceSpec.Name)
	}

	for _, msg := range validation.NameIsDNSSubdomain(networkIfCRName, false) {
		allErrs = append(allErrs, field.Invalid(interfacePath.Child("name"), networkIfCRName, "is the resulting network interface name: "+msg))
	}

	// The macAddr field is not allowed with an ExternalRef.
	if interfaceSpec.MACAddr != "" && interfaceSpec.ExternalRef == nil {
		if !slices.Contains(macAddressSupportNetworkGroups, networkGV.Group) {
			allErrs = append(allErrs, field.Invalid(interfacePath.Child("macAddr"), interfaceSpec.MACAddr,
				fmt.Sprintf("macAddr is available only with the following network providers: %s",
					strings.Join(macAddressSupportNetworkGroups, ","))))
		}
	}

	// The portSettingName field is not allowed with an ExternalRef.
	if interfaceSpec.PortSettingName != "" && interfaceSpec.ExternalRef == nil {
		p := interfacePath.Child("portSettingName")

		// Ports setting is only supported on VPC Subnets.
		switch {
		case networkGV.Group != vpcv1alpha1.GroupVersion.Group:
			allErrs = append(allErrs, field.Invalid(p, interfaceSpec.PortSettingName,
				fmt.Sprintf("portSettingName is available only with the following network providers: %s",
					vpcv1alpha1.GroupVersion.Group)))
		case networkKind != "Subnet":
			allErrs = append(allErrs, field.Invalid(p, interfaceSpec.PortSettingName,
				fmt.Sprintf("portSettingName is available only with the following network kinds: %s",
					"Subnet")))
		}
	}

	var ipv4Addrs, ipv6Addrs []string
	for i, ipCIDR := range interfaceSpec.Addresses {
		// NOTE: VPC SubnetPort only takes the IP address so we might want to make this more flexible.
		ip, _, err := net.ParseCIDR(ipCIDR)
		if err != nil {
			p := interfacePath.Child("addresses").Index(i)
			allErrs = append(allErrs, field.Invalid(p, ipCIDR, err.Error()))
			continue
		}

		if ip.To4() != nil {
			ipv4Addrs = append(ipv4Addrs, ipCIDR)
		} else {
			ipv6Addrs = append(ipv6Addrs, ipCIDR)
		}
	}

	if ipv4 := interfaceSpec.Gateway4; ipv4 != "" && ipv4 != "None" {
		p := interfacePath.Child("gateway4")

		if len(ipv4Addrs) == 0 {
			allErrs = append(allErrs, field.Invalid(p, ipv4, "gateway4 must have an IPv4 address in the addresses field"))
		}

		if ip := net.ParseIP(ipv4); ip == nil || ip.To4() == nil {
			allErrs = append(allErrs, field.Invalid(p, ipv4, "must be a valid IPv4 address"))
		}
	}

	if ipv6 := interfaceSpec.Gateway6; ipv6 != "" && ipv6 != "None" {
		p := interfacePath.Child("gateway6")

		if len(ipv6Addrs) == 0 {
			allErrs = append(allErrs, field.Invalid(p, ipv6, "gateway6 must have an IPv6 address in the addresses field"))
		}

		if ip := net.ParseIP(ipv6); ip == nil || ip.To16() == nil || ip.To4() != nil {
			allErrs = append(allErrs, field.Invalid(p, ipv6, "must be a valid IPv6 address"))
		}
	}

	if interfaceSpec.DHCP4 != nil && *interfaceSpec.DHCP4 {
		if len(ipv4Addrs) > 0 {
			p := interfacePath.Child("dhcp4")
			allErrs = append(allErrs, field.Invalid(p, strings.Join(ipv4Addrs, ","),
				"dhcp4 cannot be used with IPv4 addresses in addresses field"))
		}

		if gw := interfaceSpec.Gateway4; gw != "" && gw != "None" {
			p := interfacePath.Child("gateway4")
			allErrs = append(allErrs, field.Invalid(p, gw, "gateway4 is mutually exclusive with dhcp4"))
		}
	}

	if interfaceSpec.DHCP6 != nil && *interfaceSpec.DHCP6 {
		if len(ipv6Addrs) > 0 {
			p := interfacePath.Child("dhcp6")
			allErrs = append(allErrs, field.Invalid(p, strings.Join(ipv6Addrs, ","),
				"dhcp6 cannot be used with IPv6 addresses in addresses field"))
		}

		if gw := interfaceSpec.Gateway6; gw != "" && gw != "None" {
			p := interfacePath.Child("gateway6")
			allErrs = append(allErrs, field.Invalid(p, gw, "gateway6 is mutually exclusive with dhcp6"))
		}
	}

	for i, n := range interfaceSpec.Nameservers {
		if net.ParseIP(n) == nil {
			allErrs = append(allErrs,
				field.Invalid(interfacePath.Child("nameservers").Index(i), n, "must be an IPv4 or IPv6 address"))
		}
	}

	if len(interfaceSpec.Routes) > 0 {
		p := interfacePath.Child("routes")

		for i, r := range interfaceSpec.Routes {
			var toIP net.IP
			if r.To != "default" {
				ip, _, err := net.ParseCIDR(r.To)
				if err != nil {
					allErrs = append(allErrs, field.Invalid(p.Index(i).Child("to"), r.To, err.Error()))
				}
				toIP = ip
			}

			viaIP := net.ParseIP(r.Via)
			if viaIP == nil {
				allErrs = append(allErrs,
					field.Invalid(p.Index(i).Child("via"), r.Via, "must be an IPv4 or IPv6 address"))
			}

			if toIP != nil {
				if (toIP.To4() != nil) != (viaIP.To4() != nil) {
					allErrs = append(allErrs,
						field.Invalid(p.Index(i), "", "cannot mix IP address families"))
				}
			}
		}
	}

	if pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM && len(interfaceSpec.AdvancedProperties) > 0 {
		allErrs = append(allErrs, v.validateNetworkInterfaceAdvancedProperties(
			interfacePath.Child("advancedProperties"), interfaceSpec.AdvancedProperties)...)
	}

	if len(interfaceSpec.IPAMModes) > 0 && !pkgcfg.FromContext(ctx).Features.WorkloadIPv6 {
		allErrs = append(allErrs, field.Forbidden(
			interfacePath.Child("ipamModes"),
			fmt.Sprintf(featureNotEnabled, "WorkloadIPv6"),
		))
	}

	// Validate VMXNet3 configuration if present
	if interfaceSpec.VMXNet3 != nil {
		if interfaceSpec.Type != vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3 {
			allErrs = append(allErrs, field.Forbidden(interfacePath.Child("vmxnet3"),
				"vmxnet3 configuration is only allowed when type is VMXNet3"))
		} else {
			allErrs = append(allErrs, v.validateVMXNet3Spec(interfacePath.Child("vmxnet3"), interfaceSpec.VMXNet3)...)
		}
	}

	return allErrs
}

func (v validator) validateNetworkSpecWithBootStrap(
	_ *pkgctx.WebhookRequestContext,
	networkPath *field.Path,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var (
		networkSpec = vm.Spec.Network
		cloudInit   *vmopv1.VirtualMachineBootstrapCloudInitSpec
		linuxPrep   *vmopv1.VirtualMachineBootstrapLinuxPrepSpec
		sysPrep     *vmopv1.VirtualMachineBootstrapSysprepSpec
		allErrs     field.ErrorList
	)

	if vm.Spec.Bootstrap != nil {
		cloudInit = vm.Spec.Bootstrap.CloudInit
		linuxPrep = vm.Spec.Bootstrap.LinuxPrep
		sysPrep = vm.Spec.Bootstrap.Sysprep
	}

	if len(networkSpec.Nameservers) > 0 {
		if cloudInit != nil {
			if !ptr.DerefWithDefault(cloudInit.UseGlobalNameserversAsDefault, true) {
				allErrs = append(allErrs, field.Invalid(
					networkPath.Child("nameservers"),
					strings.Join(networkSpec.Nameservers, ","),
					"nameservers is available only for CloudInit when UseGlobalNameserversAsDefault is true",
				))
			}
		} else if linuxPrep == nil && sysPrep == nil {
			allErrs = append(allErrs, field.Invalid(
				networkPath.Child("nameservers"),
				strings.Join(networkSpec.Nameservers, ","),
				"nameservers is available only with the following bootstrap providers: LinuxPrep and Sysprep",
			))
		}
	}

	if len(networkSpec.SearchDomains) > 0 {
		if cloudInit != nil {
			if !ptr.DerefWithDefault(cloudInit.UseGlobalSearchDomainsAsDefault, true) {
				allErrs = append(allErrs, field.Invalid(
					networkPath.Child("searchDomains"),
					strings.Join(networkSpec.SearchDomains, ","),
					"searchDomains is available only for CloudInit when UseGlobalSearchDomainsAsDefault is true",
				))
			}
		} else if linuxPrep == nil && sysPrep == nil {
			allErrs = append(allErrs, field.Invalid(
				networkPath.Child("searchDomains"),
				strings.Join(networkSpec.SearchDomains, ","),
				"searchDomains is available only with the following bootstrap providers: LinuxPrep and Sysprep",
			))
		}
	}

	return allErrs
}

// validateNetworkInterfaceAdvancedProperties validates spec.network.interfaces[].advancedProperties.
// Rejects keys that duplicate first-class VMX keys or reserved/device-scoped prefixes.
func (v validator) validateNetworkInterfaceAdvancedProperties(
	advancedPropsPath *field.Path,
	advancedProps []vmopv1common.KeyValuePair) field.ErrorList {

	var allErrs field.ErrorList

	for i, kv := range advancedProps {
		keyPath := advancedPropsPath.Index(i).Child("key")

		if isFirstClassNICAdvancedProperty(kv.Key) {
			allErrs = append(allErrs, field.Forbidden(keyPath,
				fmt.Sprintf(extraConfigUseFirstClassFieldFmt, kv.Key, "spec.network.interfaces[].vmxnet3")))
			continue
		}

		if isNetworkDeviceProperty(kv.Key) {
			allErrs = append(allErrs, field.Forbidden(keyPath,
				fmt.Sprintf(extraConfigUseBareKeyNameFmt, kv.Key)))
			continue
		}

		// Reject reserved prefixes that system controls for network devices.
		if isSystemReservedNetworkDeviceProperty(kv.Key) {
			allErrs = append(allErrs, field.Forbidden(keyPath,
				fmt.Sprintf(extraConfigReservedForSystemFmt, kv.Key)))
			continue
		}
	}

	return allErrs
}

func (v validator) validateVMXNet3Spec(
	vmxnet3Path *field.Path,
	vmxnet3Spec *vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec) field.ErrorList {

	var allErrs field.ErrorList

	// Validate PNICFeatures for power-of-2 integers
	if vmxnet3Spec.PNICFeatures != nil {
		pnicPath := vmxnet3Path.Child("pnicFeatures")
		for i, feature := range vmxnet3Spec.PNICFeatures {
			featurePath := pnicPath.Index(i)

			// Check if it's a known enum value
			switch feature {
			case vmopv1.PNICQueueFeatureLargeReceiveOffload, vmopv1.PNICQueueFeatureReceiveSideScaling:
				// Valid enum values
				continue
			default:
				// Check if it's a valid power-of-2 integer (1, 2, 4, 8, 16, 32, etc.)
				if isPowerOf2String(string(feature)) {
					continue
				}
				// Invalid value
				allErrs = append(allErrs, field.Invalid(featurePath, feature,
					"must be a known enum value (LargeReceiveOffload, ReceiveSideScaling) or a power-of-2 integer (1,2,4,8,16,32,...)"))
			}
		}
	}

	// Validate CoalescingParams when CoalescingScheme is RateBasedCoalescing
	if vmxnet3Spec.CoalescingScheme != nil && vmxnet3Spec.CoalescingParams != nil {
		if *vmxnet3Spec.CoalescingScheme == vmopv1.CoalescingSchemeRateBasedCoalescing {
			// For RateBasedCoalescing, coalescingParams must be a valid unsigned 32-bit integer
			if _, err := strconv.ParseUint(*vmxnet3Spec.CoalescingParams, 10, 32); err != nil {
				coalescingPath := vmxnet3Path.Child("coalescingParams")
				allErrs = append(allErrs, field.Invalid(coalescingPath, *vmxnet3Spec.CoalescingParams,
					"must be a valid 32-bit unsigned integer when coalescingScheme is RateBasedCoalescing"))
			}
		}
	}

	return allErrs
}

// isPowerOf2String checks if a string represents a power-of-2 integer.
func isPowerOf2String(s string) bool {
	// Parse as integer
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return false
	}

	// Check if it's a power of 2: n > 0 && (n & (n-1)) == 0
	return (n & (n - 1)) == 0
}

// MTU, routes, and searchDomains are available only with CloudInit.
// Nameservers is available only with CloudInit and Sysprep.
func (v validator) validateNetworkInterfaceSpecWithBootstrap(
	_ *pkgctx.WebhookRequestContext,
	interfacePath *field.Path,
	interfaceSpec vmopv1.VirtualMachineNetworkInterfaceSpec,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	var (
		cloudInit *vmopv1.VirtualMachineBootstrapCloudInitSpec
		sysPrep   *vmopv1.VirtualMachineBootstrapSysprepSpec
	)

	if vm.Spec.Bootstrap != nil {
		cloudInit = vm.Spec.Bootstrap.CloudInit
		sysPrep = vm.Spec.Bootstrap.Sysprep
	}

	if guestDeviceName := interfaceSpec.GuestDeviceName; guestDeviceName != "" {
		if cloudInit == nil {
			allErrs = append(allErrs, field.Invalid(
				interfacePath.Child("guestDeviceName"),
				guestDeviceName,
				"guestDeviceName is available only with the following bootstrap providers: CloudInit",
			))
		}
	}

	if mtu := interfaceSpec.MTU; mtu != nil {
		if cloudInit == nil {
			allErrs = append(allErrs, field.Invalid(
				interfacePath.Child("mtu"),
				mtu,
				"mtu is available only with the following bootstrap providers: CloudInit",
			))
		}
	}

	if routes := interfaceSpec.Routes; len(routes) > 0 {
		if cloudInit == nil {
			allErrs = append(allErrs, field.Invalid(
				interfacePath.Child("routes"),
				// Not exposing routes here in error message
				"routes",
				"routes is available only with the following bootstrap providers: CloudInit",
			))
		}
	}

	if nameservers := interfaceSpec.Nameservers; len(nameservers) > 0 {
		if cloudInit == nil && sysPrep == nil {
			allErrs = append(allErrs, field.Invalid(
				interfacePath.Child("nameservers"),
				strings.Join(nameservers, ","),
				"nameservers is available only with the following bootstrap providers: CloudInit and Sysprep",
			))
		}
	}

	if searchDomains := interfaceSpec.SearchDomains; len(searchDomains) > 0 {
		if cloudInit == nil {
			allErrs = append(allErrs, field.Invalid(
				interfacePath.Child("searchDomains"),
				strings.Join(searchDomains, ","),
				"searchDomains is available only with the following bootstrap providers: CloudInit",
			))
		}
	}

	dhcp4 := ptr.DerefWithDefault(interfaceSpec.DHCP4, false)
	dhcp6 := ptr.DerefWithDefault(interfaceSpec.DHCP6, false)
	ignoreRoutes4 := interfaceSpec.Gateway4 == "None"
	ignoreRoutes6 := interfaceSpec.Gateway6 == "None"

	if cloudInit != nil {
		if dhcp4 && dhcp6 && ignoreRoutes4 != ignoreRoutes6 {
			// Point at the gateway that is set to None, since that is the
			// one that differs from the default.
			fieldName, value := "gateway4", interfaceSpec.Gateway4
			if ignoreRoutes6 {
				fieldName, value = "gateway6", interfaceSpec.Gateway6
			}
			allErrs = append(allErrs, field.Invalid(
				interfacePath.Child(fieldName),
				value,
				"dual-stack DHCP requires identical DHCP overrides; "+
					"set both gateway4 and gateway6 to None to ignore DHCP "+
					"routes, or omit both"))
		}
	} else {
		if dhcp4 && ignoreRoutes4 {
			allErrs = append(allErrs, field.Invalid(interfacePath.Child("gateway4"),
				interfaceSpec.Gateway4, "gateway4 is mutually exclusive with dhcp4"))
		}
		if dhcp6 && ignoreRoutes6 {
			allErrs = append(allErrs, field.Invalid(interfacePath.Child("gateway6"),
				interfaceSpec.Gateway6, "gateway6 is mutually exclusive with dhcp6"))
		}
	}

	return allErrs
}

// sharedVolumeChecksEnabled returns true if the feature gates that enable the
// shared volume and controller checks are on.
func sharedVolumeChecksEnabled(ctx context.Context) bool {
	features := pkgcfg.FromContext(ctx).Features
	return features.VMSharedDisks || features.AllDisksArePVCs
}

// hardwareChange reports whether spec.hardware differs between the old and new
// VM. The comparison runs at most once per admission request, and only if a
// volume check needs it.
type hardwareChange struct {
	oldVM, vm *vmopv1.VirtualMachine
	evaluated bool
	changed   bool
}

// Changed returns true if this is a create request or spec.hardware changed.
func (h *hardwareChange) Changed() bool {
	if !h.evaluated {
		h.changed = h.oldVM == nil ||
			!equality.Semantic.DeepEqual(h.oldVM.Spec.Hardware, h.vm.Spec.Hardware)
		h.evaluated = true
	}
	return h.changed
}

// storagePolicyKey identifies where a PVC's storage policy comes from. Whether
// the name is of a VolumeAttributesClass or a StorageClass is part of the key
// because the two may share a name.
type storagePolicyKey struct {
	vac  bool
	name string
}

// storagePolicyEncryption memoizes whether the storage policy of a PVC is
// encrypted for the duration of one admission request. Many volumes typically
// share a handful of StorageClasses or VolumeAttributesClasses, and each
// uncached check costs up to a StorageClass or VolumeAttributesClass read and a
// StoragePolicy read. Results are keyed by the class the policy comes from,
// which is the PVC's VolumeAttributesClass when it is under one and otherwise
// its StorageClass. Failed lookups are not memoized so that every volume still
// observes and logs its own error.
type storagePolicyEncryption map[storagePolicyKey]bool

// isEncrypted returns true if the storage policy that applies to the PVC is
// encrypted.
func (s storagePolicyEncryption) isEncrypted(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	pvc *corev1.PersistentVolumeClaim) (bool, error) {

	var key storagePolicyKey
	if kubeutil.IsPVCUnderVAC(ctx, pvc) {
		key = storagePolicyKey{
			vac:  true,
			name: *pvc.Spec.VolumeAttributesClassName,
		}
	} else if pvc.Spec.StorageClassName != nil {
		key = storagePolicyKey{
			name: *pvc.Spec.StorageClassName,
		}
	}

	if encrypted, ok := s[key]; ok {
		return encrypted, nil
	}

	// TODO: IsEncryptedStoragePolicyForPVC will call IsPVCUnderVAC again. The
	// caching is needed elsewhere so we should have it in a common package.
	encrypted, _, err := kubeutil.IsEncryptedStoragePolicyForPVC(
		ctx, k8sClient, pvc)
	if err != nil {
		return false, err
	}
	s[key] = encrypted
	return encrypted, nil
}

func (v validator) validateVolumes(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	if ctx.IsVMOperatorAccount {
		return nil
	}

	if oldVM != nil {
		if err := vmopv1util.IsObjectUpgraded(
			ctx, oldVM); err != nil {

			pkglog.FromContextOrDefault(ctx).Info(
				"Skipping volume validation", "reason", err.Error())
			return nil
		}
	}

	var (
		allErrs           field.ErrorList
		volumesPath       = field.NewPath("spec", "volumes")
		volumeNamesSet    = sets.New[string]()
		volumePVCNamesSet = sets.New[string]()
		oldVolumesMap     = map[string]*vmopv1.VirtualMachineVolume{}
		newVolumesMap     = map[string]*vmopv1.VirtualMachineVolume{}
		hwChange          = hardwareChange{oldVM: oldVM, vm: vm}
		policyEncryption  = storagePolicyEncryption{}
	)

	for i := range vm.Spec.Volumes {
		vol := &vm.Spec.Volumes[i]
		if vol.Name != "" {
			newVolumesMap[vol.Name] = vol
		}
	}

	if oldVM != nil {
		for i := range oldVM.Spec.Volumes {
			vol := &oldVM.Spec.Volumes[i]
			if vol.Name != "" {
				oldVolumesMap[vol.Name] = vol
			}
		}

		// Prevent non-removable volumes from being removed.
		for i, oldVol := range oldVM.Spec.Volumes {
			if volName := oldVol.Name; volName != "" {
				if _, ok := newVolumesMap[volName]; !ok {
					if oldVol.Removable != nil && !*oldVol.Removable {
						allErrs = append(allErrs, field.Forbidden(
							volumesPath.Index(i), forbiddenRemovableVolume))
					}
				}
			}
		}
	}

	for i, vol := range vm.Spec.Volumes {
		volPath := volumesPath.Index(i)

		if vol.Name != "" {
			if _, found := volumeNamesSet[vol.Name]; found {
				allErrs = append(allErrs, field.Duplicate(
					volPath.Child("name"), vol.Name))
			} else {
				volumeNamesSet.Insert(vol.Name)
			}
		} else {
			allErrs = append(allErrs, field.Required(volPath.Child("name"), ""))
		}

		if vol.Name != "" {
			errs := validation.NameIsDNSSubdomain(
				pkgutil.CNSAttachmentNameForVolume(vm.Name, vol.Name), false)
			for _, msg := range errs {
				allErrs = append(allErrs, field.Invalid(volPath.Child("name"),
					vol.Name, msg))
			}
		}

		// Validate that no two volumes have the same PVC claim name.
		if pvc := vol.PersistentVolumeClaim; pvc != nil {
			if claimName := pvc.ClaimName; claimName != "" {
				if volumePVCNamesSet.Has(claimName) {
					allErrs = append(allErrs, field.Duplicate(
						volPath.Child("persistentVolumeClaim", "claimName"),
						claimName,
					))
				} else {
					volumePVCNamesSet.Insert(claimName)
				}
			}
		}

		allErrs = append(allErrs,
			v.validateVolume(
				ctx,
				oldVM,
				vm,
				oldVolumesMap[vol.Name],
				&vm.Spec.Volumes[i],
				&hwChange,
				policyEncryption,
				volPath)...)

	}

	allErrs = append(allErrs,
		v.validateBackfilledVolumesNotRemoved(ctx, vm, oldVM, volumesPath)...)

	return allErrs
}

func (v validator) validateControllerFields(
	vol *vmopv1.VirtualMachineVolume,
	oldVM *vmopv1.VirtualMachine,
	volPath *field.Path,
) field.ErrorList {
	var allErrs field.ErrorList

	unitNumberRequired := oldVM != nil
	if unitNumberRequired && vol.UnitNumber == nil {
		allErrs = append(allErrs, field.Required(
			volPath.Child("unitNumber"),
			"",
		))
	}

	controllerTypeRequired := oldVM != nil ||
		vol.UnitNumber != nil ||
		vol.ControllerBusNumber != nil
	if controllerTypeRequired && vol.ControllerType == "" {
		allErrs = append(allErrs, field.Required(
			volPath.Child("controllerType"),
			"",
		))
	}

	controllerBusNumberRequired := oldVM != nil ||
		vol.UnitNumber != nil ||
		vol.ControllerType != ""
	if controllerBusNumberRequired && vol.ControllerBusNumber == nil {
		allErrs = append(allErrs, field.Required(
			volPath.Child("controllerBusNumber"),
			"",
		))
	}

	return allErrs
}

func (v validator) validateApplicationFields(
	hardware *vmopv1.VirtualMachineHardwareSpec,
	vol *vmopv1.VirtualMachineVolume,
	volPath *field.Path,
) field.ErrorList {
	var allErrs field.ErrorList

	switch vol.ApplicationType {
	case vmopv1.VolumeApplicationTypeOracleRAC:
		if vol.SharingMode != vmopv1.VolumeSharingModeMultiWriter {
			allErrs = append(allErrs, field.Invalid(
				volPath.Child("sharingMode"),
				vol.SharingMode,
				"SharingMode must be MultiWriter for OracleRAC volumes",
			))
		}

		if vol.DiskMode != vmopv1.VolumeDiskModeIndependentPersistent {
			allErrs = append(allErrs, field.Invalid(
				volPath.Child("diskMode"),
				vol.DiskMode,
				"DiskMode must be IndependentPersistent for OracleRAC volumes",
			))
		}
	case vmopv1.VolumeApplicationTypeMicrosoftWSFC:
		if vol.DiskMode != vmopv1.VolumeDiskModeIndependentPersistent {
			allErrs = append(allErrs, field.Invalid(
				volPath.Child("diskMode"),
				vol.DiskMode,
				"DiskMode must be IndependentPersistent for MicrosoftWSFC volumes",
			))
		}

		// Validate that the controller sharing mode is Physical for MicrosoftWSFC volumes
		// if a controller is specified.
		if vol.ControllerBusNumber != nil && vol.ControllerType != "" {
			if sharingMode, ok := vmopv1util.GetControllerSharingModeForBus(
				hardware, vol.ControllerType, *vol.ControllerBusNumber); ok {

				if sharingMode != vmopv1util.MicrosoftWSFCControllerSharingMode {
					allErrs = append(allErrs, field.Invalid(
						volPath.Child("applicationType"),
						vol.ApplicationType,
						fmt.Sprintf("Controller sharing mode must be %s for a MicrosoftWSFC volume", vmopv1util.MicrosoftWSFCControllerSharingMode),
					))
				}
			}
		}
	}

	return allErrs
}

func (v validator) validateVolume(
	ctx *pkgctx.WebhookRequestContext,
	oldVM, vm *vmopv1.VirtualMachine,
	oldVol *vmopv1.VirtualMachineVolume,
	vol *vmopv1.VirtualMachineVolume,
	hwChange *hardwareChange,
	policyEncryption storagePolicyEncryption,
	volPath *field.Path) field.ErrorList {

	var allErrs field.ErrorList

	if pvc := vol.PersistentVolumeClaim; pvc != nil {
		if pvc.ReadOnly {
			allErrs = append(allErrs, field.NotSupported(
				volPath.Child("persistentVolumeClaim", "readOnly"),
				true, []string{"false"}))
		}
		if pvc.ClaimName == "" {
			allErrs = append(allErrs, field.Required(
				volPath.Child("persistentVolumeClaim", "claimName"), ""))
		}
	}

	if !sharedVolumeChecksEnabled(ctx) {
		return allErrs
	}

	if oldVol != nil && oldVol.Name == vol.Name {
		allErrs = append(allErrs,
			v.validateVolumeImmutableFields(vol, oldVol, volPath)...,
		)
	}

	allErrs = append(allErrs,
		v.validateApplicationFields(vm.Spec.Hardware, vol, volPath)...,
	)

	// Validate access mode, sharing mode, and controller combinations if VM is
	// being created or volume is being updated.
	// Skip the validation if the volume is not being updated to avoid rejecting
	// an update caused by an external state change.
	volumeChanged := oldVol == nil || !equality.Semantic.DeepEqual(oldVol, vol)

	if volumeChanged || hwChange.Changed() {
		allErrs = append(allErrs,
			v.validateSharedVolumesOrControllers(
				ctx,
				vm,
				vol,
				policyEncryption,
				volPath,
			)...,
		)
	} else {
		ctx.Logger.V(4).Info(
			"Skipping volume access mode and sharing mode validation",
			"volume", vol.Name,
			"volumeChanged", volumeChanged,
			"hardwareChanged", false,
		)
	}

	allErrs = append(allErrs,
		v.validateControllerFields(vol, oldVM, volPath)...,
	)

	return allErrs
}

func (v validator) validateVolumeImmutableFields(
	vol *vmopv1.VirtualMachineVolume,
	oldVol *vmopv1.VirtualMachineVolume,
	volPath *field.Path) field.ErrorList {

	// Compare the typed values directly so that nothing is allocated unless a
	// field changed. The errors match validation.ValidateImmutableField.
	var allErrs field.ErrorList
	if vol.ApplicationType != oldVol.ApplicationType {
		allErrs = append(allErrs, field.Invalid(
			volPath.Child("applicationType"),
			vol.ApplicationType, validation.FieldImmutableErrorMsg))
	}
	if !ptr.Equal(vol.ControllerBusNumber, oldVol.ControllerBusNumber) {
		allErrs = append(allErrs, field.Invalid(
			volPath.Child("controllerBusNumber"),
			vol.ControllerBusNumber, validation.FieldImmutableErrorMsg))
	}
	if vol.ControllerType != oldVol.ControllerType {
		allErrs = append(allErrs, field.Invalid(
			volPath.Child("controllerType"),
			vol.ControllerType, validation.FieldImmutableErrorMsg))
	}
	if vol.DiskMode != oldVol.DiskMode {
		allErrs = append(allErrs, field.Invalid(
			volPath.Child("diskMode"),
			vol.DiskMode, validation.FieldImmutableErrorMsg))
	}
	if vol.SharingMode != oldVol.SharingMode {
		allErrs = append(allErrs, field.Invalid(
			volPath.Child("sharingMode"),
			vol.SharingMode, validation.FieldImmutableErrorMsg))
	}
	if !ptr.Equal(vol.UnitNumber, oldVol.UnitNumber) {
		allErrs = append(allErrs, field.Invalid(
			volPath.Child("unitNumber"),
			vol.UnitNumber, validation.FieldImmutableErrorMsg))
	}

	return allErrs
}

// validateSharedVolumesOrControllers validates:
// - That a RWX PVC can only be used with a MultiWriter volume or a shared controller.
// - That a RWO PVC can only be used with a MultiWriter volume.
// - That a disk cannot be encrypted if it is shared or if the controller is shared.
func (v validator) validateSharedVolumesOrControllers(
	ctx *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine,
	vol *vmopv1.VirtualMachineVolume,
	policyEncryption storagePolicyEncryption,
	volPath *field.Path) field.ErrorList {

	var (
		allErrs          field.ErrorList
		volShared        bool
		pvcShared        bool
		pvcEncrypted     bool
		controllerShared bool
	)

	if vol.SharingMode != "" {
		volShared = vol.SharingMode == vmopv1.VolumeSharingModeMultiWriter
	}

	// Get the controller sharing mode for the specified controller.
	controllerSharingMode := v.getControllerSharingMode(
		vm.Spec.Hardware,
		vol,
	)
	// A controller without a bus number has not been assigned yet, so it
	// cannot be shared. validateControllerFields reports the missing bus
	// number.
	controllerShared = vol.ControllerType == vmopv1.VirtualControllerTypeSCSI &&
		vol.ControllerBusNumber != nil &&
		(controllerSharingMode == vmopv1.VirtualControllerSharingModePhysical ||
			controllerSharingMode == vmopv1.VirtualControllerSharingModeVirtual)

	// The PVC's access modes and encryption are only consulted when the
	// volume or controller is shared, or for the application types validated
	// below. Skip the API lookups for all other volumes.
	var (
		validateAppType = vol.ApplicationType == vmopv1.VolumeApplicationTypeOracleRAC ||
			vol.ApplicationType == vmopv1.VolumeApplicationTypeMicrosoftWSFC
		needPVCEncrypted = volShared || controllerShared
		needPVC          = needPVCEncrypted || validateAppType
	)

	if pvc := vol.PersistentVolumeClaim; pvc != nil && needPVC {
		// Fetch the PVC to get its access modes
		obj := &corev1.PersistentVolumeClaim{}
		if err := v.client.Get(ctx, ctrlclient.ObjectKey{
			Namespace: vm.Namespace,
			Name:      pvc.ClaimName,
		}, obj); err != nil {
			// If the PVC doesn't exist, skip validation. It will be validated
			// elsewhere or at runtime.
			if apierrors.IsNotFound(err) {
				ctx.Logger.V(4).Info("PVC not found, skipping validation",
					"volume", vol.Name,
					"claimName", pvc.ClaimName,
					"namespace", ctx.Namespace,
					"error", err.Error(),
				)
				return allErrs
			}
			// For other errors, return the error
			allErrs = append(allErrs, field.Invalid(
				volPath.Child("persistentVolumeClaim", "claimName"),
				pvc.ClaimName, err.Error()))
			return allErrs
		}

		pvcShared = slices.Contains(obj.Spec.AccessModes, corev1.ReadWriteMany)
		if needPVCEncrypted {
			var err error
			pvcEncrypted, err = policyEncryption.isEncrypted(
				ctx,
				v.client,
				obj)
			if err != nil {
				ctx.Logger.Error(err,
					"failed to check PVC encryption. Assuming PVC is not encrypted.",
					"volume", vol.Name,
					"claimName", pvc.ClaimName,
					"namespace", ctx.Namespace,
					"storageClassName", ptr.Deref(obj.Spec.StorageClassName),
					"volumeAttributesClassName", ptr.Deref(obj.Spec.VolumeAttributesClassName),
				)
			}
		}
	}

	// MultiWriter volumes or shared controllers (Physical/Virtual) cannot be encrypted.
	if pvcEncrypted {
		if volShared {
			allErrs = append(allErrs, field.Invalid(
				volPath.Child("sharingMode"),
				vol.SharingMode,
				"MultiWriter disk sharing is not supported for encrypted volumes"))
		}

		if controllerShared {
			allErrs = append(allErrs, field.Invalid(
				volPath.Child("controllerBusNumber"),
				fmt.Sprintf("%s:%d", vol.ControllerType, *vol.ControllerBusNumber),
				fmt.Sprintf("Controller with sharing mode %s is not supported for encrypted volumes",
					controllerSharingMode)))
		}
	}

	// TODO(Faisal A): Remove this once we validate all the combinations that
	// are allowed, but for now we will only perform the PVC access mode and
	// volume/controller sharing modes for OracleRAC and MicrosoftWSFC volumes.
	if !validateAppType {
		return allErrs
	}

	// Rule 1 -- If the PVC is not shared, the volume and controller must not
	//           be shared.
	if !pvcShared {
		if volShared {
			allErrs = append(allErrs,
				field.Invalid(
					volPath.Child("sharingMode"),
					vol.SharingMode,
					"MultiWriter sharing mode is not allowed for ReadWriteOnce volume",
				),
			)
		}

		if controllerShared {
			allErrs = append(allErrs,
				field.Invalid(
					volPath.Child("controllerBusNumber"),
					fmt.Sprintf("%s:%d", vol.ControllerType, *vol.ControllerBusNumber),
					fmt.Sprintf("Controller with sharing mode %s is not allowed for ReadWriteOnce volume",
						controllerSharingMode),
				),
			)
		}
	}

	// Rule 2 -- If the PVC is shared then the volume or controller must be
	//           shared.
	//
	// Skip this check until a controller has actually been assigned to the
	// volume (vol.ControllerType != "" and vol.ControllerBusNumber != nil).
	// Controller placement is computed by the mutation webhook only after
	// schema-upgrade backfill has populated spec.hardware.*Controllers from
	// the VM's real, already-created state, so an unset ControllerType or
	// ControllerBusNumber means placement is still pending, not invalid.
	// Once a controller has been assigned, this rule still applies -- e.g.
	// the user explicitly referenced an existing, non-shared controller.
	if pvcShared && !volShared && vol.ControllerType != "" &&
		vol.ControllerBusNumber != nil && !controllerShared {

		allErrs = append(allErrs,
			field.Invalid(
				volPath.Child("sharingMode"),
				vol.SharingMode,
				"ReadWriteMany PVC must have a shared volume or controller",
			),
		)
	}

	return allErrs
}

// getControllerSharingMode gets the sharing mode of the specified controller
// from the VM hardware spec.
// Returns the sharing mode if the controller was found and it supports
// sharing mode, otherwise returns the default sharing mode for the volume
// based on the application type.
func (v validator) getControllerSharingMode(
	hardware *vmopv1.VirtualMachineHardwareSpec,
	vol *vmopv1.VirtualMachineVolume,
) vmopv1.VirtualControllerSharingMode {

	controllerType := vol.ControllerType
	controllerBusNumber := vol.ControllerBusNumber

	if controllerType != "" && controllerBusNumber != nil {
		if sharingMode, ok := vmopv1util.GetControllerSharingModeForBus(
			hardware, controllerType, *controllerBusNumber); ok {

			return sharingMode
		}
	}

	return vmopv1util.DefaultControllerSharingMode(*vol)
}

// validateInstanceStorageVolumes validates if instance storage volumes are added/modified.
func (v validator) validateInstanceStorageVolumes(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	if ctx.IsPrivilegedAccount {
		return allErrs
	}

	var oldVMInstanceStorageVolumes []vmopv1.VirtualMachineVolume
	if oldVM != nil {
		oldVMInstanceStorageVolumes = vmopv1util.FilterInstanceStorageVolumes(oldVM)
	}

	if !equality.Semantic.DeepEqual(vmopv1util.FilterInstanceStorageVolumes(vm), oldVMInstanceStorageVolumes) {
		allErrs = append(allErrs, field.Forbidden(field.NewPath("spec", "volumes"), addingModifyingInstanceVolumesNotAllowed))
	}

	return allErrs
}

// validateBackfilledVolumesNotRemoved checks if any volumes backfilled from
// classic disks have been removed or modified.
func (v validator) validateBackfilledVolumesNotRemoved(
	_ *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine,
	volumesPath *field.Path) field.ErrorList {

	var allErrs field.ErrorList

	if oldVM == nil {
		return allErrs
	}

	newVolumesMap := make(map[string]*vmopv1.VirtualMachineVolume)
	for i := range vm.Spec.Volumes {
		vol := &vm.Spec.Volumes[i]
		if vol.Name != "" {
			newVolumesMap[vol.Name] = vol
		}
	}

	for _, oldVol := range oldVM.Spec.Volumes {
		if oldVol.Name == "" {
			continue
		}

		if !isBackfilledVolume(&oldVol) {
			continue
		}

		// No need to validate immutable fields since they are validated in validateVolume.
		_, exists := newVolumesMap[oldVol.Name]
		if !exists {
			allErrs = append(allErrs, field.Forbidden(
				volumesPath,
				fmt.Sprintf("%s: %s", oldVol.Name, removingBackfilledVolumeNotAllowed)))
		}
	}

	return allErrs
}

// isBackfilledVolume checks if a volume is a backfilled volume from a classic disk.
// Backfilled volumes have no PersistentVolumeClaim but have a target ID.
func isBackfilledVolume(vol *vmopv1.VirtualMachineVolume) bool {
	if vol.PersistentVolumeClaim != nil {
		return false
	}

	return vmopv1util.GetTargetID(vol) != ""
}

func (v validator) isNetworkRestrictedForReadinessProbe(ctx *pkgctx.WebhookRequestContext) (bool, error) {
	configMap := &corev1.ConfigMap{}
	configMapKey := ctrlclient.ObjectKey{Name: config.ProviderConfigMapName, Namespace: ctx.Namespace}
	if err := v.client.Get(ctx, configMapKey, configMap); err != nil {
		return false, fmt.Errorf("error get ConfigMap: %s while validating TCP readiness probe port: %w", configMapKey, err)
	}

	return configMap.Data[isRestrictedNetworkKey] == "true", nil
}

func (v validator) validateReadinessProbe(
	ctx *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine) (field.ErrorList, error) {

	var allErrs field.ErrorList

	probe := vm.Spec.ReadinessProbe
	if probe == nil {
		return allErrs, nil
	}

	readinessProbePath := field.NewPath("spec", "readinessProbe")

	actionsCnt := 0
	if probe.TCPSocket != nil {
		actionsCnt++
	}
	if probe.GuestHeartbeat != nil {
		actionsCnt++
	}
	if len(probe.GuestInfo) != 0 {
		actionsCnt++
	}
	if actionsCnt > 1 {
		allErrs = append(allErrs, field.Forbidden(readinessProbePath, readinessProbeOnlyOneAction))
	}

	if probe.TCPSocket != nil {
		providerTypes, err := netsetutil.GetSupportedProviderTypes(ctx, v.client, vm.Namespace)
		if err != nil {
			return nil, err
		}

		tcpSocketPath := readinessProbePath.Child("tcpSocket")

		// TCP readiness probe is not allowed under VPC Networking
		if slices.Contains(providerTypes, pkgcfg.NetworkProviderTypeVPC) {
			allErrs = append(allErrs, field.Forbidden(tcpSocketPath, tcpReadinessProbeNotAllowedVPC))
		} else if probe.TCPSocket.Port.IntValue() != allowedRestrictedNetworkTCPProbePort {
			// Validate port if environment is a restricted network environment between SV CP VMs and Workload VMs e.g. VMC.
			isRestrictedEnv, err := v.isNetworkRestrictedForReadinessProbe(ctx)
			if err != nil {
				allErrs = append(allErrs, field.Forbidden(tcpSocketPath, err.Error()))
			} else if isRestrictedEnv {
				allErrs = append(allErrs,
					field.NotSupported(tcpSocketPath.Child("port"), probe.TCPSocket.Port.IntValue(),
						[]string{strconv.Itoa(allowedRestrictedNetworkTCPProbePort)}))
			}
		}
	}

	return allErrs, nil
}

var megaByte = resource.MustParse("1Mi")

// validateAdvanced validates spec.advanced. The oldVM is nil on create.
func (v validator) validateAdvanced(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	advanced := vm.Spec.Advanced
	if advanced == nil {
		return allErrs
	}

	advancedPath := field.NewPath("spec", "advanced")

	if capacity := advanced.BootDiskCapacity; capacity != nil && !capacity.IsZero() {
		if capacity.Value()%megaByte.Value() != 0 {
			allErrs = append(allErrs, field.Invalid(advancedPath.Child("bootDiskCapacity"),
				capacity.Value(), vSphereVolumeSizeNotMBMultiple))
		}
	}

	// Reject direct-boot keys regardless of any capability.
	allErrs = append(allErrs,
		validateAdvancedExtraConfigDirectBoot(advancedPath, vm, oldVM)...)

	// Validate extraConfig when VMServiceClasslessVM is enabled
	if pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		allErrs = append(allErrs, v.validateAdvancedExtraConfig(ctx, advancedPath, advanced)...)
	}

	return allErrs
}

// validateAdvancedExtraConfigDirectBoot rejects spec.advanced.extraConfig keys
// with the directBoot. prefix, compared case-insensitively. These keys are
// reserved: direct boot is configured only through the image. On create every
// such key is rejected. On update only a key that is new or whose value
// changed is rejected, so a VM that already has one can still be updated and
// the key can be removed.
func validateAdvancedExtraConfigDirectBoot(
	advancedPath *field.Path,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var oldValues map[string]string
	if oldVM != nil && oldVM.Spec.Advanced != nil {
		oldValues = make(map[string]string, len(oldVM.Spec.Advanced.ExtraConfig))
		for _, kv := range oldVM.Spec.Advanced.ExtraConfig {
			oldValues[kv.Key] = kv.Value
		}
	}

	var allErrs field.ErrorList
	for i, kv := range vm.Spec.Advanced.ExtraConfig {
		if !pkgutil.IsDirectBootExtraConfigKey(kv.Key) {
			continue
		}
		if oldVal, ok := oldValues[kv.Key]; ok && oldVal == kv.Value {
			continue
		}
		allErrs = append(allErrs, field.Forbidden(
			advancedPath.Child("extraConfig").Index(i).Child("key"),
			fmt.Sprintf(extraConfigDirectBootFmt, kv.Key)))
	}
	return allErrs
}

// validateAdvancedExtraConfig validates spec.advanced.extraConfig keys.
func (v validator) validateAdvancedExtraConfig(
	_ *pkgctx.WebhookRequestContext,
	advancedPath *field.Path,
	advanced *vmopv1.VirtualMachineAdvancedSpec) field.ErrorList {

	var allErrs field.ErrorList
	if len(advanced.ExtraConfig) == 0 {
		return allErrs
	}

	ecPath := advancedPath.Child("extraConfig")
	for i, kv := range advanced.ExtraConfig {
		keyPath := ecPath.Index(i).Child("key")

		if isFirstClassVMAdvancedProperty(kv.Key) {
			allErrs = append(allErrs, field.Forbidden(keyPath,
				fmt.Sprintf(extraConfigUseFirstClassFieldFmt, kv.Key, "spec.advanced")))
			continue
		}
		if isNetworkDeviceProperty(kv.Key) {
			allErrs = append(allErrs, field.Forbidden(keyPath,
				fmt.Sprintf(extraConfigUseSpecNetworkInterfacesFmt, kv.Key)))
			continue
		}
		if vmopv1util.IsSystemReservedExtraConfigKey(kv.Key) {
			allErrs = append(allErrs, field.Forbidden(keyPath,
				fmt.Sprintf(extraConfigReservedForSystemFmt, kv.Key)))
			continue
		}
	}

	return allErrs
}

func (v validator) validateNextRestartTimeOnCreate(
	_ *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	if vm.Spec.NextRestartTime != "" {
		allErrs = append(
			allErrs,
			field.Invalid(
				field.NewPath("spec").Child("nextRestartTime"),
				vm.Spec.NextRestartTime,
				invalidNextRestartTimeOnCreate))
	}

	return allErrs
}

func (v validator) validateNextRestartTimeOnUpdate(
	_ *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	if vm.Spec.NextRestartTime == oldVM.Spec.NextRestartTime {
		return nil
	}

	var allErrs field.ErrorList

	nextRestartTimePath := field.NewPath("spec").Child("nextRestartTime")

	if strings.EqualFold(vm.Spec.NextRestartTime, "now") {
		allErrs = append(
			allErrs,
			field.Invalid(
				nextRestartTimePath,
				vm.Spec.NextRestartTime,
				invalidNextRestartTimeOnUpdateNow))
	} else if _, err := time.Parse(time.RFC3339Nano, vm.Spec.NextRestartTime); err != nil {
		allErrs = append(
			allErrs,
			field.Invalid(
				nextRestartTimePath,
				vm.Spec.NextRestartTime,
				invalidRFC3339NanoTimeFormat))
	}

	return allErrs
}

func (v validator) validatePowerStateOnCreate(
	_ *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var (
		allErrs field.ErrorList
	)

	if powerState := vm.Spec.PowerState; powerState == vmopv1.VirtualMachinePowerStateSuspended {
		allErrs = append(
			allErrs,
			field.Invalid(
				field.NewPath("spec").Child("powerState"),
				powerState,
				fmt.Sprintf(invalidPowerStateOnCreateFmt, powerState)))
	}

	return allErrs
}

func (v validator) validatePowerStateOnUpdate(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList
	powerStatePath := field.NewPath("spec").Child("powerState")

	// If a VM is powered off, all config changes are allowed except for setting
	// the power state to shutdown or suspend.
	// If a VM is requesting a power off, we can Reconfigure the VM _after_
	// we power it off - all changes are allowed.
	// If a VM is requesting a power on, we can Reconfigure the VM _before_
	// we power it on - all changes are allowed.
	newDesPS, oldDesPS := vm.Spec.PowerState, oldVM.Spec.PowerState

	if newDesPS == "" {
		allErrs = append(
			allErrs,
			field.Invalid(
				powerStatePath,
				newDesPS,
				invalidPowerStateOnUpdateEmptyString))
		return allErrs
	}

	switch oldDesPS {

	case vmopv1.VirtualMachinePowerStateOn:
		// The VM's previous, desired power state is "on."

		switch newDesPS {

		case vmopv1.VirtualMachinePowerStateOn:
			// The VM's new, desired power state is "on."

			// Check if the VM is currently halted from being powered on due to
			// the check annotation.
			isHalted := false
			for k := range oldVM.Annotations {
				if strings.HasPrefix(k, vmopv1.CheckAnnotationPowerOn) {
					isHalted = true
					break
				}
			}

			if !isHalted {
				allErrs = append(
					allErrs,
					v.validateUpdatesWhenPoweredOn(ctx, vm, oldVM)...)
			}

		default:
			// Other new power states require no validation here.
		}

	case vmopv1.VirtualMachinePowerStateOff:
		// The VM's previous, desired power state is "off."

		switch newDesPS {

		case vmopv1.VirtualMachinePowerStateSuspended:
			// The VM's new, desired power state is "suspended."

			allErrs = append(
				allErrs,
				field.Invalid(
					powerStatePath,
					newDesPS,
					fmt.Sprintf(
						invalidPowerStateOnUpdateFmt,
						"suspend",
						"powered off")))
		default:
			// Other new power states require no validation here.
		}
	case vmopv1.VirtualMachinePowerStateSuspended:
		// No additional validation applies when the previous power state is suspended.
	}

	return allErrs
}

func (v validator) validateUpdatesWhenPoweredOn(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList
	specPath := field.NewPath("spec")

	if vm.Spec.GuestID != oldVM.Spec.GuestID {
		allErrs = append(allErrs, field.Forbidden(specPath.Child("guestID"), updatesNotAllowedWhenPowerOn))
	}

	allErrs = append(allErrs, v.validateHardwareWhenPoweredOn(ctx, vm, oldVM)...)

	// TODO: More checks.

	return allErrs
}

func (v validator) validateSchemaUpgrade(
	ctx *pkgctx.WebhookRequestContext,
	newVM, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	if builder.IsVMOperatorServiceAccount(ctx.WebhookContext, ctx.UserInfo) ||
		builder.IsSystemMasters(ctx.WebhookContext, ctx.UserInfo) {

		// The VM Operator service account and cluster-admin may bypass this
		// check.
		return nil
	}

	var allErrs field.ErrorList
	fieldPath := field.NewPath("metadata", "annotations")

	var (
		newUpBuildVer   = newVM.Annotations[pkgconst.UpgradedToBuildVersionAnnotationKey]
		newUpSchemaVer  = newVM.Annotations[pkgconst.UpgradedToSchemaVersionAnnotationKey]
		newUpFeatureVer = newVM.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey]

		oldUpBuildVer   = oldVM.Annotations[pkgconst.UpgradedToBuildVersionAnnotationKey]
		oldUpSchemaVer  = oldVM.Annotations[pkgconst.UpgradedToSchemaVersionAnnotationKey]
		oldUpFeatureVer = oldVM.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey]
	)

	switch {
	case newUpBuildVer != "" && newUpBuildVer != oldUpBuildVer:
		// Prevent most users from modifying these annotations.
		allErrs = append(allErrs, field.Forbidden(
			fieldPath.Key(pkgconst.UpgradedToBuildVersionAnnotationKey),
			modRestrictedAnnotation))

	case oldUpBuildVer != "" && newUpBuildVer == "":
		ctx.Logger.V(4).Info("Deleted annotation",
			"key", pkgconst.UpgradedToBuildVersionAnnotationKey)
	}

	switch {
	case newUpSchemaVer != "" && newUpSchemaVer != oldUpSchemaVer:
		// Prevent most users from modifying these annotations.
		allErrs = append(allErrs, field.Forbidden(
			fieldPath.Key(pkgconst.UpgradedToSchemaVersionAnnotationKey),
			modRestrictedAnnotation))

	case oldUpSchemaVer != "" && newUpSchemaVer == "":
		// Allow anyone to delete the annotation.
		ctx.Logger.V(4).Info("Deleted annotation",
			"key", pkgconst.UpgradedToSchemaVersionAnnotationKey)
	}

	switch {
	case newUpFeatureVer != "" && newUpFeatureVer != oldUpFeatureVer:
		// Prevent most users from modifying these annotations.
		allErrs = append(allErrs, field.Forbidden(
			fieldPath.Key(pkgconst.UpgradedToFeatureVersionAnnotationKey),
			modRestrictedAnnotation))

	case oldUpFeatureVer != "" && newUpFeatureVer == "":
		// Allow anyone to delete the annotation.
		ctx.Logger.V(4).Info("Deleted annotation",
			"key", pkgconst.UpgradedToFeatureVersionAnnotationKey)
	}

	if vmopv1util.IsObjectUpgraded(ctx, oldVM) != nil {
		// Prevent most users from modifying the VM spec fields,
		// that are backfilled by the schema upgrade and mutable,
		// before the schema upgrade is completed.
		allErrs = append(allErrs,
			v.validateFieldsDuringSchemaUpgrade(ctx, newVM, oldVM)...)
	}

	return allErrs
}

func (v validator) validateHardware(
	ctx *pkgctx.WebhookRequestContext,
	newVM, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	// Validate controller conflicts during VM creation.
	if oldVM == nil && pkgcfg.FromContext(ctx).Features.VMSharedDisks {
		allErrs = append(allErrs, v.validateControllerConflictsOnCreate(ctx, newVM)...)
	}

	allErrs = append(allErrs, v.validateCdrom(ctx, newVM, oldVM)...)
	allErrs = append(allErrs, v.validateControllers(ctx, newVM, oldVM)...)
	allErrs = append(allErrs, v.validateFlexFields(ctx, newVM, oldVM)...)

	return allErrs
}

func (v validator) validateHardwareWhenPoweredOn(
	ctx *pkgctx.WebhookRequestContext,
	newVM, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	allErrs = append(allErrs, v.validateCdromWhenPoweredOn(ctx, newVM, oldVM)...)
	allErrs = append(allErrs, v.validateBootOptionsWhenPoweredOn(ctx, newVM, oldVM)...)

	return allErrs
}

func (v validator) validateImmutableFields(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList
	specPath := field.NewPath("spec")

	allErrs = append(allErrs, v.validateImageOnUpdate(ctx, vm, oldVM)...)
	allErrs = append(allErrs, v.validateClassOnUpdate(ctx, vm, oldVM)...)
	allErrs = append(allErrs, validation.ValidateImmutableField(vm.Spec.StorageClass, oldVM.Spec.StorageClass, specPath.Child("storageClass"))...)
	// New VMs always have non-empty biosUUID. Existing VMs being upgraded may have an empty biosUUID.
	if oldVM.Spec.BiosUUID != "" {
		allErrs = append(allErrs, validation.ValidateImmutableField(vm.Spec.BiosUUID, oldVM.Spec.BiosUUID, specPath.Child("biosUUID"))...)
	}
	// New VMs always have non-empty instanceUUID. Existing VMs being upgraded may have an empty instanceUUID.
	if oldVM.Spec.InstanceUUID != "" {
		allErrs = append(allErrs, validation.ValidateImmutableField(vm.Spec.InstanceUUID, oldVM.Spec.InstanceUUID, specPath.Child("instanceUUID"))...)
	}
	allErrs = append(allErrs, v.validateImmutableReserved(ctx, vm, oldVM)...)
	allErrs = append(allErrs, v.validateImmutableNetwork(ctx, vm, oldVM)...)
	allErrs = append(allErrs, v.validateVMAffinityOnUpdate(ctx, vm, oldVM)...)

	return allErrs
}

func (v validator) validateImmutableReserved(
	_ *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	var newResourcePolicyName, oldResourcePolicyName string
	if reserved := vm.Spec.Reserved; reserved != nil {
		newResourcePolicyName = reserved.ResourcePolicyName
	}
	if reserved := oldVM.Spec.Reserved; reserved != nil {
		oldResourcePolicyName = reserved.ResourcePolicyName
	}

	p := field.NewPath("spec", "reserved")
	return append(allErrs, validation.ValidateImmutableField(newResourcePolicyName, oldResourcePolicyName, p.Child("resourcePolicyName"))...)
}

func (v validator) validateImmutableNetwork(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	oldNetwork := oldVM.Spec.Network
	newNetwork := vm.Spec.Network

	if oldNetwork == nil && newNetwork == nil {
		return allErrs
	}

	if pkgcfg.FromContext(ctx).Features.MutableNetworks {
		return allErrs
	}

	p := field.NewPath("spec", "network")

	var oldInterfaces, newInterfaces []vmopv1.VirtualMachineNetworkInterfaceSpec
	if oldNetwork != nil {
		oldInterfaces = oldNetwork.Interfaces
	}
	if newNetwork != nil {
		newInterfaces = newNetwork.Interfaces
	}

	if len(oldInterfaces) != len(newInterfaces) {
		return append(allErrs, field.Forbidden(p.Child("interfaces"), "network interfaces cannot be added or removed"))
	}

	// Skip comparing interfaces if this is a fail-over to allow vendors to
	// connect network each interface to the test, or the production network.
	if _, ok := vm.Annotations[vmopv1.FailedOverVMAnnotation]; ok {
		return allErrs
	}

	for i := range newInterfaces {
		newInterface := &newInterfaces[i]
		oldInterface := &oldInterfaces[i]
		pi := p.Child("interfaces").Index(i)

		if newInterface.Name != oldInterface.Name {
			allErrs = append(allErrs, field.Forbidden(pi.Child("name"), validation.FieldImmutableErrorMsg))
		}
		if !reflect.DeepEqual(newInterface.Network, oldInterface.Network) {
			allErrs = append(allErrs, field.Forbidden(pi.Child("network"), validation.FieldImmutableErrorMsg))
		}
		if !reflect.DeepEqual(newInterface.ExternalRef, oldInterface.ExternalRef) {
			allErrs = append(allErrs, field.Forbidden(pi.Child("externalRef"), validation.FieldImmutableErrorMsg))
		}

		allErrs = append(allErrs,
			validation.ValidateImmutableField(newInterface.MACAddr, oldInterface.MACAddr, pi.Child("macAddr"))...)
	}

	return allErrs
}

func (v validator) validateAvailabilityZone(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	zoneLabelPath := field.NewPath("metadata", "labels").Key(corev1.LabelTopologyZone)

	if oldVM != nil {
		// Once the zone has been set then make sure the field is immutable.
		if oldVal := oldVM.Labels[corev1.LabelTopologyZone]; oldVal != "" {
			newVal := vm.Labels[corev1.LabelTopologyZone]

			// Privileged accounts are allowed to update the
			// availability zone label on the VM. This is used during
			// restore, or a fail-over where the restored environment
			// may not have access to the zone from backup.
			//
			// All other modifications are rejected.
			if ctx.IsPrivilegedAccount {
				return allErrs
			}

			return append(allErrs, validation.ValidateImmutableField(newVal, oldVal, zoneLabelPath)...)
		}
	}

	// Validate the name of the provided availability zone.
	if zoneName := vm.Labels[corev1.LabelTopologyZone]; zoneName != "" {
		if pkgcfg.FromContext(ctx).Features.WorkloadDomainIsolation {
			// Validate the name of the provided zone. It is the same name as az.
			zone, err := topology.GetZone(ctx.Context, v.client, zoneName, vm.Namespace)
			if err != nil {
				return append(allErrs, field.Invalid(zoneLabelPath, zoneName, err.Error()))
			}
			// Only privileged accounts and CAPV service accounts may create VMs
			// in a deleting zone. CAPV labels on the VM do not grant this access.
			if !zone.DeletionTimestamp.IsZero() {
				if !ctx.IsPrivilegedAccount && !isCAPVServiceAccount(ctx.UserInfo.Username) {
					return append(allErrs, field.Invalid(zoneLabelPath, zoneName, invalidZone))
				}
			}
		} else {
			if _, err := topology.GetAvailabilityZone(ctx.Context, v.client, zoneName); err != nil {
				return append(allErrs, field.Invalid(zoneLabelPath, zoneName, err.Error()))
			}
		}
	}

	return allErrs
}

func (v validator) validateAnnotation(ctx *pkgctx.WebhookRequestContext, vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {
	var allErrs field.ErrorList

	annotationPath := field.NewPath("metadata", "annotations")

	clusterModuleName := vm.Annotations[pkgconst.ClusterModuleNameAnnotationKey]
	if clusterModuleName != "" {
		if vm.Spec.Reserved == nil || vm.Spec.Reserved.ResourcePolicyName == "" {
			allErrs = append(allErrs, field.Forbidden(
				annotationPath.Key(pkgconst.ClusterModuleNameAnnotationKey),
				"cluster module assignment requires spec.reserved.resourcePolicyName to specify a VirtualMachineSetResourcePolicy"))
		}
	}

	if ctx.IsPrivilegedAccount {
		return allErrs
	}

	// Use an empty VM if the oldVM is nil to validate a creation request.
	create := oldVM == nil
	if create {
		oldVM = &vmopv1.VirtualMachine{}
	}

	if vm.Annotations[vmopv1.InstanceIDAnnotation] != oldVM.Annotations[vmopv1.InstanceIDAnnotation] {
		allErrs = append(allErrs, field.Forbidden(annotationPath.Key(vmopv1.InstanceIDAnnotation), modifyAnnotationNotAllowedForNonAdmin))
	}

	if vm.Annotations[vmopv1.FirstBootDoneAnnotation] != oldVM.Annotations[vmopv1.FirstBootDoneAnnotation] {
		allErrs = append(allErrs, field.Forbidden(annotationPath.Key(vmopv1.FirstBootDoneAnnotation), modifyAnnotationNotAllowedForNonAdmin))
	}

	if vm.Annotations[vmopv1.RestoredVMAnnotation] != oldVM.Annotations[vmopv1.RestoredVMAnnotation] {
		allErrs = append(allErrs, field.Forbidden(annotationPath.Key(vmopv1.RestoredVMAnnotation), modifyAnnotationNotAllowedForNonAdmin))
	}

	if vm.Annotations[vmopv1.FailedOverVMAnnotation] != oldVM.Annotations[vmopv1.FailedOverVMAnnotation] {
		allErrs = append(allErrs, field.Forbidden(annotationPath.Key(vmopv1.FailedOverVMAnnotation), modifyAnnotationNotAllowedForNonAdmin))
	}

	if vm.Annotations[vmopv1.ImportedVMAnnotation] != oldVM.Annotations[vmopv1.ImportedVMAnnotation] {
		allErrs = append(allErrs, field.Forbidden(annotationPath.Key(vmopv1.ImportedVMAnnotation), modifyAnnotationNotAllowedForNonAdmin))
	}

	for k := range anno2extraconfig.AnnotationsToExtraConfigKeys {
		if vm.Annotations[k] != oldVM.Annotations[k] {
			allErrs = append(allErrs, field.Forbidden(annotationPath.Key(k), modifyAnnotationNotAllowedForNonAdmin))
		}
	}

	// The following annotations will be added by the mutation webhook upon VM creation.
	if !reflect.DeepEqual(oldVM, &vmopv1.VirtualMachine{}) {
		if vm.Annotations[pkgconst.CreatedAtBuildVersionAnnotationKey] != oldVM.Annotations[pkgconst.CreatedAtBuildVersionAnnotationKey] {
			allErrs = append(allErrs, field.Forbidden(annotationPath.Key(pkgconst.CreatedAtBuildVersionAnnotationKey), modifyAnnotationNotAllowedForNonAdmin))
		}

		if vm.Annotations[pkgconst.CreatedAtSchemaVersionAnnotationKey] != oldVM.Annotations[pkgconst.CreatedAtSchemaVersionAnnotationKey] {
			allErrs = append(allErrs, field.Forbidden(annotationPath.Key(pkgconst.CreatedAtSchemaVersionAnnotationKey), modifyAnnotationNotAllowedForNonAdmin))
		}
	}

	if !create {
		if clusterModuleName != oldVM.Annotations[pkgconst.ClusterModuleNameAnnotationKey] {
			allErrs = append(allErrs, field.Forbidden(annotationPath.Key(pkgconst.ClusterModuleNameAnnotationKey), modifyAnnotationNotAllowedForNonAdmin))
		}
	}

	return allErrs
}

func (v validator) validateMinHardwareVersion(
	_ *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList
	fieldPath := field.NewPath("spec", "minHardwareVersion")

	// kubebuilder validations handles check for minHardwareVersion < 13.
	// This is necessary here to handle brownfield api versions.
	if vimtypes.HardwareVersion(vm.Spec.MinHardwareVersion) > vimtypes.MaxValidHardwareVersion { //nolint:gosec // disable G115
		allErrs = append(allErrs, field.Invalid(
			fieldPath,
			vm.Spec.MinHardwareVersion,
			fmt.Sprintf(invalidMinHardwareVersionNotSupported, vimtypes.MaxValidHardwareVersion)))
	}

	if oldVM != nil {
		// Disallow downgrades.
		oldHV, newHV := oldVM.Spec.MinHardwareVersion, vm.Spec.MinHardwareVersion
		if newHV < oldHV {
			allErrs = append(allErrs, field.Invalid(
				fieldPath,
				vm.Spec.MinHardwareVersion,
				invalidMinHardwareVersionDowngrade))
		}

		// Disallow upgrades unless powered off or will be powered off.
		if newHV > oldHV {
			if oldVM.Spec.PowerState != vmopv1.VirtualMachinePowerStateOff &&
				vm.Spec.PowerState != vmopv1.VirtualMachinePowerStateOff {

				allErrs = append(allErrs, field.Invalid(
					fieldPath,
					vm.Spec.MinHardwareVersion,
					invalidMinHardwareVersionPowerState))
			}
		}
	}

	return allErrs
}

func (v validator) validateLabel(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	if ctx.IsPrivilegedAccount {
		return allErrs
	}

	// Use an empty VM if the oldVM is nil to validate a creation request.
	if oldVM == nil {
		oldVM = &vmopv1.VirtualMachine{}
	}

	labelPath := field.NewPath("metadata", "labels")

	if vm.Labels[vmopv1.PausedVMLabelKey] != oldVM.Labels[vmopv1.PausedVMLabelKey] {
		allErrs = append(allErrs, field.Forbidden(labelPath.Child(vmopv1.PausedVMLabelKey), modifyLabelNotAllowedForNonAdmin))
	}

	return allErrs
}

func (v validator) validateNetworkHostAndDomainName(
	_ *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	if vm == nil {
		panic("vm is nil")
	}

	if err := vmopv1util.ValidateHostAndDomainName(*vm); err != nil {
		// Do not complain about the host name exceeding 15 characters for a
		// Windows guest when the old host name already exceeded 15 characters.
		// This prevents breaking updates/patches to VMs that existed prior to
		// this restriction.
		if oldVM != nil && err.Detail == vmopv1util.ErrInvalidHostNameWindows {
			if bs := oldVM.Spec.Bootstrap; bs != nil && bs.Sysprep != nil {
				oldHostName := oldVM.Name
				if oldVM.Spec.Network != nil && oldVM.Spec.Network.HostName != "" {
					oldHostName = oldVM.Spec.Network.HostName
				}
				if len(oldHostName) > 15 {
					return nil
				}
			}
		}

		return field.ErrorList{err}
	}

	return nil
}

func (v validator) validateCdrom(
	ctx *pkgctx.WebhookRequestContext,
	newVM, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var (
		allErrs field.ErrorList
		newCD   []vmopv1.VirtualMachineCdromSpec
		newHW   = newVM.Spec.Hardware
		f       = field.NewPath("spec", "hardware", "cdrom")
	)

	if newHW != nil {
		newCD = newHW.Cdrom
	}

	if len(newCD) == 0 {
		return allErrs
	}

	// GuestID must be set when deploying an ISO VM with CD-ROMs.
	if newVM.Spec.GuestID == "" {
		allErrs = append(
			allErrs,
			field.Required(
				field.NewPath("spec", "guestID"),
				"when deploying a VM with CD-ROMs"),
		)
	}

	// Validate image kind and uniqueness for each CD-ROM.
	// Namespace and cluster scope images with the same name are considered
	// duplicates since they come from the same content library item file.
	imgNames := make(map[string]struct{}, len(newCD))
	for i, c := range newCD {
		imgPath := f.Index(i).Child("image")
		imgKind := c.Image.Kind
		if imgKind != vmiKind && imgKind != cvmiKind {
			allErrs = append(allErrs, field.NotSupported(imgPath.Child("kind"), imgKind, []string{vmiKind, cvmiKind}))
		}
		imgName := c.Image.Name
		if _, ok := imgNames[imgName]; ok {
			allErrs = append(allErrs, field.Duplicate(imgPath.Child("name"), imgName))
		} else {
			imgNames[imgName] = struct{}{}
		}
	}

	if pkgcfg.FromContext(ctx).Features.VMSharedDisks {
		if oldVM == nil {
			if newVM.Spec.Hardware != nil {
				allErrs = append(allErrs, v.validateCdromControllerSpecsOnCreate(newCD, f)...)
			}
		} else {
			if err := vmopv1util.IsObjectUpgraded(ctx, oldVM); err != nil {
				pkglog.FromContextOrDefault(ctx).Info(
					"Skipping cd-rom controller validation",
					"reason", err.Error())
			} else {
				allErrs = append(allErrs, v.validateCdromControllerSpecsOnUpdate(newCD, f)...)
			}
		}
	}

	return allErrs
}

func (v validator) validateCdromWhenPoweredOn(
	ctx *pkgctx.WebhookRequestContext,
	newVM, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var (
		allErrs field.ErrorList
		newCD   []vmopv1.VirtualMachineCdromSpec
		oldCD   []vmopv1.VirtualMachineCdromSpec
		newHW   = newVM.Spec.Hardware
		oldHW   = oldVM.Spec.Hardware
		f       = field.NewPath("spec", "hardware", "cdrom")
	)

	if newHW != nil {
		newCD = newHW.Cdrom
	}
	if oldHW != nil {
		oldCD = oldHW.Cdrom
	}

	if len(newCD) != len(oldCD) {
		// Adding or removing CD-ROMs is not allowed when VM is powered on.
		allErrs = append(allErrs, field.Forbidden(f, updatesNotAllowedWhenPowerOn))
		return allErrs
	}

	oldCdromNameToImage := make(map[string]vmopv1.VirtualMachineImageRef, len(oldCD))
	for _, c := range oldCD {
		oldCdromNameToImage[c.Name] = c.Image
	}

	newCdromNames := make(map[string]bool, len(newCD))
	for _, c := range newCD {
		newCdromNames[c.Name] = true
	}
	for _, oldCdrom := range oldCD {
		if !newCdromNames[oldCdrom.Name] {
			// Removing CD-ROMs is not allowed when VM is powered on.
			allErrs = append(allErrs, field.Forbidden(f.Child("name"), removingCdromNotAllowedWhenPowerOn))
		}
	}

	for i, c := range newCD {
		if oldImage, ok := oldCdromNameToImage[c.Name]; !ok {
			// Adding new CD-ROMs is not allowed when VM is powered on.
			allErrs = append(allErrs, field.Forbidden(f.Index(i).Child("name"), addingNewCdromNotAllowedWhenPowerOn))
		} else if !reflect.DeepEqual(c.Image, oldImage) {
			// CD-ROM image is changed.
			allErrs = append(allErrs, field.Forbidden(f.Index(i).Child("image"), updatesNotAllowedWhenPowerOn))
		}
	}

	if pkgcfg.FromContext(ctx).Features.VMSharedDisks {
		// Only validate when the VM power state is known which indicates that
		// the VM exists on the vSphere and we have gone through at least
		// one loop of reconciling the VM.
		if oldVM.Status.PowerState != "" {
			if err := vmopv1util.IsObjectUpgraded(ctx, oldVM); err != nil {
				pkglog.FromContextOrDefault(ctx).Info(
					"Skipping cd-rom controller powered-on validation",
					"reason", err.Error())
			} else {
				allErrs = append(allErrs, v.validateCdromControllerSpecWhenPoweredOn(newCD, oldCD, f)...)
			}
		}
	}

	return allErrs
}

// isCAPVServiceAccount checks if the username matches that of the CAPV service account.
// It supports both legacy (svc-tkg-domain-*) and new (svc-tkg-<random>) supervisor service
// namespaces, and both "default" and "capv-manager" service account names.
func isCAPVServiceAccount(username string) bool {
	return capvDefaultServiceAccount.MatchString(username)
}

func (v validator) validateChecks(
	ctx *pkgctx.WebhookRequestContext,
	newVM, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	if errs := v.validateChecksAnnotation(
		ctx,
		newVM,
		oldVM,
		vmopv1.CheckAnnotationPowerOn+"/",
		true); len(errs) > 0 {

		allErrs = append(allErrs, errs...)
	}

	if errs := v.validateChecksAnnotation(
		ctx,
		newVM,
		oldVM,
		vmopv1.CheckAnnotationDelete+"/",
		false); len(errs) > 0 {

		allErrs = append(allErrs, errs...)
	}

	return allErrs
}

func (v validator) validateChecksAnnotation(
	ctx *pkgctx.WebhookRequestContext,
	newVM, oldVM *vmopv1.VirtualMachine,
	prefix string,
	allowNonPrivilegedAddOnCreate bool) field.ErrorList {

	var allErrs field.ErrorList

	if ctx.IsPrivilegedAccount {
		return allErrs
	}

	if oldVM != nil {
		for k := range oldVM.Annotations {
			if strings.HasPrefix(k, prefix) {
				f := field.NewPath("metadata", "annotations", k)
				if _, onNewVM := newVM.Annotations[k]; !onNewVM {
					allErrs = append(allErrs, field.Forbidden(f, delRestrictedAnnotation))
				}
			}
		}
	}

	for k := range newVM.Annotations {
		if strings.HasPrefix(k, prefix) {
			var (
				oldVal    string
				onOldVM   bool
				f         = field.NewPath("metadata", "annotations", k)
				newVal, _ = newVM.Annotations[k]
				create    = oldVM == nil
			)

			if oldVM != nil {
				oldVal, onOldVM = oldVM.Annotations[k]
			}

			if create {
				if !allowNonPrivilegedAddOnCreate {
					allErrs = append(allErrs, field.Forbidden(f, addRestrictedAnnotation))
				}
			} else {
				switch {
				case !onOldVM:
					allErrs = append(allErrs, field.Forbidden(f, addRestrictedAnnotation))
				case oldVal != newVal:
					allErrs = append(allErrs, field.Forbidden(f, modRestrictedAnnotation))
				}
			}
		}
	}

	return allErrs
}

func (v validator) validateNextPowerStateChangeTimeFormat(
	_ *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	if val, ok := vm.Annotations[pkgconst.ApplyPowerStateTimeAnnotation]; ok {
		if _, err := time.Parse(time.RFC3339Nano, val); err != nil {
			allErrs = append(
				allErrs,
				field.Invalid(
					field.NewPath("metadata").Child("annotations").Key(pkgconst.ApplyPowerStateTimeAnnotation),
					val,
					invalidRFC3339NanoTimeFormat))
		}
	}

	return allErrs
}

func (v validator) validateBootOptionsWhenPoweredOn(
	_ *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList
	fieldPath := field.NewPath("spec", "bootOptions")

	if !reflect.DeepEqual(oldVM.Spec.BootOptions, vm.Spec.BootOptions) {
		allErrs = append(allErrs, field.Forbidden(fieldPath, updatesNotAllowedWhenPowerOn))
	}

	return allErrs
}

func (v validator) validateBootOptions(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList
	fieldPath := field.NewPath("spec", "bootOptions")

	bootOptions := vm.Spec.BootOptions
	if bootOptions != nil {
		if bootOptions.BootOrder != nil {
			create := oldVM == nil
			allErrs = append(allErrs, v.validateBootOrder(ctx, vm, create)...)
		}

		// Both fields are required.
		if bootOptions.BootRetryDelay != nil && bootOptions.BootRetry != vmopv1.VirtualMachineBootOptionsBootRetryEnabled {
			allErrs = append(
				allErrs,
				field.Required(
					fieldPath.Child("bootRetry"),
					"bootRetry must be set when setting bootRetryDelay",
				))
		}

		// EFISecureBoot can only be used in conjunction with EFI firmware
		if bootOptions.EFISecureBoot == vmopv1.VirtualMachineBootOptionsEFISecureBootEnabled &&
			bootOptions.Firmware != vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI {

			allErrs = append(
				allErrs,
				field.Forbidden(
					fieldPath.Child("efiSecureBoot"),
					"cannot set efiSecureBoot when image firmware is not 'efi'",
				))
		}
	}

	return allErrs
}

func (v validator) validateBootOrder(
	_ *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine,
	create bool) field.ErrorList {

	var allErrs field.ErrorList
	fieldPath := field.NewPath("spec", "bootOptions", "bootOrder")

	if create {
		// We do not allow for specifying bootOrder on create.
		allErrs = append(allErrs, field.Forbidden(fieldPath, "when creating a VM"))
	} else {
		// Validate that the devices listed in bootOrder are valid. That is,
		// validate that the device type is one of the valid options, that
		// the device exists, and that there are not duplicate devices listed.
		bootableDeviceNames := make(map[string]string)
		for i, bd := range vm.Spec.BootOptions.BootOrder {
			// Name is required for BootableNetworkDevices and BootableDiskDevices
			if bd.Type == vmopv1.VirtualMachineBootOptionsBootableNetworkDevice ||
				bd.Type == vmopv1.VirtualMachineBootOptionsBootableDiskDevice && bd.Name == "" {

				if bd.Name == "" {
					allErrs = append(
						allErrs,
						field.Required(
							fieldPath.Index(i).Child("name"),
							fmt.Sprintf("name must not be empty when specifying a bootable device of type %q", bd.Type),
						))

					continue
				}
			}

			// Ensure duplicate devices are not specified
			if _, ok := bootableDeviceNames[bd.Name]; ok {
				allErrs = append(allErrs, field.Duplicate(fieldPath.Index(i), bd.Name))

				continue
			}
			bootableDeviceNames[bd.Name] = ""

			switch bd.Type {
			case vmopv1.VirtualMachineBootOptionsBootableNetworkDevice:
				if vm.Spec.Network == nil {
					allErrs = append(
						allErrs,
						field.Invalid(
							fieldPath.Index(i),
							bd,
							fmt.Sprintf("cannot specify network device %q when vm.spec.network is empty", bd.Name),
						))

					continue
				}
				// Validate that the named network interface is present.
				found := slices.ContainsFunc(vm.Spec.Network.Interfaces, func(iface vmopv1.VirtualMachineNetworkInterfaceSpec) bool {
					return iface.Name == bd.Name
				})

				if !found {
					allErrs = append(
						allErrs,
						field.Invalid(
							fieldPath.Index(i),
							bd,
							fmt.Sprintf("bootable network device %q was not found in vm.Spec.Network.Interfaces", bd.Name),
						))
				}
			case vmopv1.VirtualMachineBootOptionsBootableDiskDevice:
				// Validate that the named disk is present.
				found := slices.ContainsFunc(vm.Status.Volumes, func(disk vmopv1.VirtualMachineVolumeStatus) bool {
					return disk.Name == bd.Name
				})

				if !found {
					allErrs = append(
						allErrs,
						field.Invalid(
							fieldPath.Index(i),
							bd,
							fmt.Sprintf("bootable disk device %q was not found in vm.Status.Volumes", bd.Name),
						))
				}
			case vmopv1.VirtualMachineBootOptionsBootableCDRomDevice:
				// Validate that a CD-ROM device has been defined.
				if vm.Spec.Hardware == nil || len(vm.Spec.Hardware.Cdrom) == 0 {
					allErrs = append(
						allErrs,
						field.Invalid(
							fieldPath.Index(i),
							bd,
							"no CD-ROM device(s) defined for this VM",
						))
				}
			default:
				allErrs = append(
					allErrs,
					field.Invalid(
						fieldPath.Index(i).Child("type"),
						bd,
						fmt.Sprintf("unsupported bootable device type: %q", bd.Type),
					))
			}
		}
	}

	return allErrs
}

func (v validator) validateSnapshot(
	_ *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine,
	oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	snapshotPath := field.NewPath("spec", "currentSnapshotName")

	// validate a create request
	if oldVM == nil && vm.Spec.CurrentSnapshotName != "" {
		allErrs = append(allErrs, field.Forbidden(snapshotPath, "creating VM with current snapshot is not allowed"))

		return allErrs
	}

	// the Update request has no currentSnapshotName. nothing to validate here
	if vm.Spec.CurrentSnapshotName == "" {
		return allErrs
	}

	// Validate that currentSnapshotName is not empty string if provided
	if strings.TrimSpace(vm.Spec.CurrentSnapshotName) == "" {
		allErrs = append(allErrs, field.Invalid(snapshotPath, vm.Spec.CurrentSnapshotName, "currentSnapshotName cannot be empty"))
		return allErrs
	}

	// If a revert is in progress, we don't allow a new revert.
	if oldVM != nil && oldVM.Spec.CurrentSnapshotName != "" {
		if oldVM.Spec.CurrentSnapshotName != vm.Spec.CurrentSnapshotName {
			allErrs = append(allErrs, field.Forbidden(snapshotPath, "a snapshot revert is already in progress"))
		}
	}

	// Check if the VM is a VKS node and prevent snapshot revert
	if kubeutil.HasCAPILabels(vm.Labels) {
		allErrs = append(allErrs, field.Forbidden(snapshotPath, "snapshot revert is not allowed for VKS nodes"))
	}

	return allErrs
}

func (v validator) validateGroupName(
	ctx *pkgctx.WebhookRequestContext,
	vm *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	if vm.Spec.GroupName != "" && !pkgcfg.FromContext(ctx).Features.VMGroups {
		allErrs = append(allErrs, field.Invalid(
			field.NewPath("spec", "groupName"),
			vm.Spec.GroupName,
			fmt.Sprintf(featureNotEnabled, "VM Groups")),
		)
	}

	return allErrs
}

// hasRequiredDuringExecutionPolicy returns true if the namespace contains at
// least one RequiredDuringExecutionVMPlacementPolicy, regardless of its name.
func (v validator) hasRequiredDuringExecutionPolicy(
	ctx *pkgctx.WebhookRequestContext,
	namespace string) (bool, error) {

	var list vspherepolv1.RequiredDuringExecutionVMPlacementPolicyList
	if err := v.client.List(
		ctx.Context,
		&list,
		ctrlclient.InNamespace(namespace),
		ctrlclient.Limit(1)); err != nil {

		return false, fmt.Errorf(
			"failed to list RequiredDuringExecutionVMPlacementPolicies in %s: %w",
			namespace, err)
	}
	return len(list.Items) > 0, nil
}

// validateRequiredDuringExecution validates the
// requiredDuringSchedulingRequiredDuringExecution terms of the VM's affinity
// and anti-affinity. The terms are only allowed when the
// VMHardAffinityDuringExecution feature is enabled and the VM's namespace has
// a RequiredDuringExecutionVMPlacementPolicy, which is looked up at most once.
// When oldVM is non-nil, only term lists that differ from oldVM are checked, so
// editing an unrelated term does not re-fail an unchanged required term (for
// example after the namespace policy was removed).
func (v validator) validateRequiredDuringExecution(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var (
		allErrs field.ErrorList
		path    = field.NewPath("spec", "affinity")
		fields  []*field.Path
	)

	var oldAffinity, oldAntiAffinity []vmopv1.VMAffinityTerm
	if oldVM != nil && oldVM.Spec.Affinity != nil {
		if a := oldVM.Spec.Affinity.VMAffinity; a != nil {
			oldAffinity = a.RequiredDuringSchedulingRequiredDuringExecution
		}
		if a := oldVM.Spec.Affinity.VMAntiAffinity; a != nil {
			oldAntiAffinity = a.RequiredDuringSchedulingRequiredDuringExecution
		}
	}

	if a := vm.Spec.Affinity.VMAffinity; a != nil &&
		len(a.RequiredDuringSchedulingRequiredDuringExecution) > 0 &&
		!equality.Semantic.DeepEqual(
			a.RequiredDuringSchedulingRequiredDuringExecution, oldAffinity) {

		fields = append(fields, path.Child(
			"vmAffinity", "requiredDuringSchedulingRequiredDuringExecution"))
	}
	if a := vm.Spec.Affinity.VMAntiAffinity; a != nil &&
		len(a.RequiredDuringSchedulingRequiredDuringExecution) > 0 &&
		!equality.Semantic.DeepEqual(
			a.RequiredDuringSchedulingRequiredDuringExecution, oldAntiAffinity) {

		fields = append(fields, path.Child(
			"vmAntiAffinity", "requiredDuringSchedulingRequiredDuringExecution"))
	}

	if len(fields) == 0 {
		return nil
	}

	features := pkgcfg.FromContext(ctx).Features
	if !features.VMHardAffinityDuringExecution {
		for _, p := range fields {
			allErrs = append(allErrs, field.Forbidden(
				p, requiredDuringSchedulingRequiredDuringExecutionNotSupported))
		}
		return allErrs
	}

	found, err := v.hasRequiredDuringExecutionPolicy(ctx, vm.Namespace)
	if err != nil {
		return field.ErrorList{field.InternalError(fields[0], err)}
	}
	if !found {
		for _, p := range fields {
			allErrs = append(allErrs, field.Forbidden(
				p, requiredDuringExecutionPolicyRequired))
		}
	}

	return allErrs
}

func (v validator) validateVMAffinity(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	affinity := vm.Spec.Affinity
	if affinity == nil {
		return nil
	}
	var allErrs field.ErrorList
	features := pkgcfg.FromContext(ctx).Features
	if vm.Spec.GroupName == "" && !features.VMHardAffinityDuringExecution {
		allErrs = append(allErrs, field.Required(field.NewPath("spec", "groupName"), "when setting affinity"))
		return allErrs
	}
	allErrs = append(allErrs, v.validateRequiredDuringExecution(ctx, vm, oldVM)...)
	path := field.NewPath("spec", "affinity")
	// Mutable affinity derives vCenter tag names from selector pairs, so they
	// must be valid label keys and values.
	validateLabels := features.VMHardAffinityDuringExecution
	var oldAf vmopv1.VMAffinitySpec
	var oldAaf vmopv1.VMAntiAffinitySpec
	if oldVM != nil && oldVM.Spec.Affinity != nil {
		if a := oldVM.Spec.Affinity.VMAffinity; a != nil {
			oldAf = *a
		}
		if a := oldVM.Spec.Affinity.VMAntiAffinity; a != nil {
			oldAaf = *a
		}
	}
	// validateTermLists skips lists that are semantically unchanged from the
	// old VM, so editing one list does not re-fail another that was admitted
	// under different rules (e.g. by a privileged account).
	validateTermLists := func(p *field.Path, lists []affinityTermList) field.ErrorList {
		var errs field.ErrorList
		for _, l := range lists {
			if oldVM != nil && equality.Semantic.DeepEqual(l.terms, l.oldTerms) {
				continue
			}
			errs = append(errs, validateAffinityTerms(l.terms, p.Child(l.name), l.topologies, validateLabels)...)
		}
		return errs
	}
	zone := []string{corev1.LabelTopologyZone}
	zoneAndHost := []string{corev1.LabelTopologyZone, corev1.LabelHostname}
	if a := affinity.VMAffinity; a != nil {
		topologies := zone
		if features.VMAffinityDuringExecution {
			topologies = zoneAndHost
		}

		allErrs = append(allErrs, validateTermLists(path.Child("vmAffinity"), []affinityTermList{
			{"requiredDuringSchedulingPreferredDuringExecution",
				a.RequiredDuringSchedulingPreferredDuringExecution, oldAf.RequiredDuringSchedulingPreferredDuringExecution, topologies},
			{"preferredDuringSchedulingPreferredDuringExecution",
				a.PreferredDuringSchedulingPreferredDuringExecution, oldAf.PreferredDuringSchedulingPreferredDuringExecution, topologies},
			{"requiredDuringSchedulingRequiredDuringExecution",
				a.RequiredDuringSchedulingRequiredDuringExecution, oldAf.RequiredDuringSchedulingRequiredDuringExecution, zoneAndHost},
		})...)
	}
	if a := affinity.VMAntiAffinity; a != nil {
		requiredTopologies := zone
		// Privileged accounts may use host anti-affinity required during
		// scheduling even when VMAffinityDuringExecution is disabled.
		if ctx.IsPrivilegedAccount || features.VMAffinityDuringExecution {
			requiredTopologies = zoneAndHost
		}

		allErrs = append(allErrs, validateTermLists(path.Child("vmAntiAffinity"), []affinityTermList{
			{"requiredDuringSchedulingPreferredDuringExecution",
				a.RequiredDuringSchedulingPreferredDuringExecution, oldAaf.RequiredDuringSchedulingPreferredDuringExecution, requiredTopologies},
			{"preferredDuringSchedulingPreferredDuringExecution",
				a.PreferredDuringSchedulingPreferredDuringExecution, oldAaf.PreferredDuringSchedulingPreferredDuringExecution, zoneAndHost},
			{"requiredDuringSchedulingRequiredDuringExecution",
				a.RequiredDuringSchedulingRequiredDuringExecution, oldAaf.RequiredDuringSchedulingRequiredDuringExecution, zoneAndHost},
		})...)
	}
	return allErrs
}

// affinityTermList is one term list of an affinity spec, with the same list on
// the old VM and the topology keys it allows.
type affinityTermList struct {
	name       string
	terms      []vmopv1.VMAffinityTerm
	oldTerms   []vmopv1.VMAffinityTerm
	topologies []string
}

// validateAffinityTerms applies the same structural checks to every term list.
// When validateLabels is true, selector keys and In values must also be valid
// label keys and values. Capability and namespace authorization are checked
// independently by the caller.
func validateAffinityTerms(
	terms []vmopv1.VMAffinityTerm,
	path *field.Path,
	topologies []string,
	validateLabels bool) field.ErrorList {

	var allErrs field.ErrorList
	for i, term := range terms {
		p := path.Index(i)
		if selector := term.LabelSelector; selector != nil {
			s := p.Child("labelSelector")
			if kubeutil.HasVMOperatorLabels(selector.MatchLabels) {
				allErrs = append(allErrs, field.Forbidden(s.Child("matchLabels"), labelSelectorCanNotContainVMOperatorLabels))
			}
			if validateLabels {
				for _, key := range slices.Sorted(maps.Keys(selector.MatchLabels)) {
					m := s.Child("matchLabels").Key(key)
					allErrs = append(allErrs, validateAffinityLabelKey(key, m)...)
					allErrs = append(allErrs, validateAffinityLabelValue(selector.MatchLabels[key], m)...)
				}
			}
			for j, expr := range selector.MatchExpressions {
				e := s.Child("matchExpressions").Index(j)
				switch {
				case expr.Operator != metav1.LabelSelectorOpIn:
					allErrs = append(allErrs, field.NotSupported(e.Child("operator"), expr.Operator,
						[]metav1.LabelSelectorOperator{metav1.LabelSelectorOpIn}))
				case kubeutil.HasVMOperatorLabels(map[string]string{expr.Key: ""}):
					allErrs = append(allErrs, field.Forbidden(e.Child("key"), labelSelectorCanNotContainVMOperatorLabels))
				case validateLabels:
					allErrs = append(allErrs, validateAffinityLabelKey(expr.Key, e.Child("key"))...)
					for k, value := range expr.Values {
						allErrs = append(allErrs, validateAffinityLabelValue(value, e.Child("values").Index(k))...)
					}
				}
			}
		}
		if !slices.Contains(topologies, term.TopologyKey) {
			allErrs = append(allErrs, field.NotSupported(p.Child("topologyKey"), term.TopologyKey, topologies))
		}
	}
	return allErrs
}

func validateAffinityLabelKey(key string, path *field.Path) field.ErrorList {
	if errs := utilvalidation.IsQualifiedName(key); len(errs) != 0 {
		return field.ErrorList{field.Invalid(path, key, strings.Join(errs, "; "))}
	}
	return nil
}

func validateAffinityLabelValue(value string, path *field.Path) field.ErrorList {
	if errs := utilvalidation.IsValidLabelValue(value); len(errs) != 0 {
		return field.ErrorList{field.Invalid(path, value, strings.Join(errs, "; "))}
	}
	return nil
}

func (v validator) validateVMAffinityOnUpdate(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	if equality.Semantic.DeepEqual(vm.Spec.Affinity, oldVM.Spec.Affinity) {
		return nil
	}
	features := pkgcfg.FromContext(ctx).Features
	if features.VMHardAffinityDuringExecution {
		return v.validateVMAffinity(ctx, vm, oldVM)
	}
	return field.ErrorList{field.Forbidden(field.NewPath("spec", "affinity"), "updating Affinity is not allowed")}
}

// validateFieldsDuringSchemaUpgrade checks the fields that are
// backfilled by the schema upgrade are not been modified before the schema
// upgrade has completed. Currently, the schema upgrade backfills fields below:
// - vm.Spec.BiosUUID
// - vm.Spec.InstanceUUID (immutable if set)
// - vm.Spec.Bootstrap.CloudInit.InstanceID (immutable if set)
// - vm.Spec.Hardware.*Controllers
// - vm.Spec.Advanced.{vmx-tagged first-class fields} (VMServiceClasslessVM)
// - vm.Spec.Network.Interfaces[i] (VMServiceClasslessVM or VMNetworkUnitNumbers)
// Fields that are immutable will not be validated.
func (v validator) validateFieldsDuringSchemaUpgrade(
	ctx *pkgctx.WebhookRequestContext,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var (
		allErrs          field.ErrorList
		specPath         = field.NewPath("spec")
		specHardwarePath = specPath.Child("hardware")
	)

	if !equality.Semantic.DeepEqual(vm.Spec.BiosUUID, oldVM.Spec.BiosUUID) {
		allErrs = append(allErrs, field.Forbidden(
			specPath.Child("biosUUID"), notUpgraded))
	}

	if pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		allErrs = append(allErrs,
			validateAdvancedVMXFieldsNotChanged(specPath, vm.Spec.Advanced, oldVM.Spec.Advanced)...)
		allErrs = append(allErrs,
			validateComputeConfigBackfilledFieldsNotChanged(specPath, vm, oldVM)...)
	}

	// The schema upgrade records a VM's observed NIC unit numbers into
	// spec.network.interfaces when VMNetworkUnitNumbers is enabled, so the
	// interfaces guard applies under that capability too (G16), not only
	// under VMServiceClasslessVM, which backfills the same fields.
	if features := pkgcfg.FromContext(ctx).Features; features.VMServiceClasslessVM || features.VMNetworkUnitNumbers {
		allErrs = append(allErrs,
			validateNICBackfilledFieldsNotChanged(specPath, vm, oldVM)...)
	}

	if !pkgcfg.FromContext(ctx).Features.VMSharedDisks {
		return allErrs
	}

	var (
		oldIDEControllers  []vmopv1.IDEControllerSpec
		oldNVMEControllers []vmopv1.NVMEControllerSpec
		oldSATAControllers []vmopv1.SATAControllerSpec
		oldSCSIControllers []vmopv1.SCSIControllerSpec

		newIDEControllers  []vmopv1.IDEControllerSpec
		newNVMEControllers []vmopv1.NVMEControllerSpec
		newSATAControllers []vmopv1.SATAControllerSpec
		newSCSIControllers []vmopv1.SCSIControllerSpec
	)

	if oldVM.Spec.Hardware != nil {
		oldIDEControllers = oldVM.Spec.Hardware.IDEControllers
		oldNVMEControllers = oldVM.Spec.Hardware.NVMEControllers
		oldSATAControllers = oldVM.Spec.Hardware.SATAControllers
		oldSCSIControllers = oldVM.Spec.Hardware.SCSIControllers
	}

	if vm.Spec.Hardware != nil {
		newIDEControllers = vm.Spec.Hardware.IDEControllers
		newNVMEControllers = vm.Spec.Hardware.NVMEControllers
		newSATAControllers = vm.Spec.Hardware.SATAControllers
		newSCSIControllers = vm.Spec.Hardware.SCSIControllers
	}

	// Validate that controllers haven't changed (including nil -> non-nil)
	if !equality.Semantic.DeepEqual(oldIDEControllers, newIDEControllers) {
		allErrs = append(allErrs, field.Forbidden(
			specHardwarePath.Child("ideControllers"), notUpgraded))
	}
	if !equality.Semantic.DeepEqual(oldNVMEControllers, newNVMEControllers) {
		allErrs = append(allErrs, field.Forbidden(
			specHardwarePath.Child("nvmeControllers"), notUpgraded))
	}
	if !equality.Semantic.DeepEqual(oldSATAControllers, newSATAControllers) {
		allErrs = append(allErrs, field.Forbidden(
			specHardwarePath.Child("sataControllers"), notUpgraded))
	}
	if !equality.Semantic.DeepEqual(oldSCSIControllers, newSCSIControllers) {
		allErrs = append(allErrs, field.Forbidden(
			specHardwarePath.Child("scsiControllers"), notUpgraded))
	}

	return allErrs
}

// validateAdvancedVMXFieldsNotChanged checks that each vmx-tagged first-class
// field in spec.advanced is unchanged between oldAdv and newAdv. Only the
// vmx-tagged fields are restricted; unrestricted fields such as extraConfig
// are left alone so users can still modify them during the upgrade window.
func validateAdvancedVMXFieldsNotChanged(
	specPath *field.Path,
	newAdv, oldAdv *vmopv1.VirtualMachineAdvancedSpec) field.ErrorList {

	var allErrs field.ErrorList

	advType := reflect.TypeOf(vmopv1.VirtualMachineAdvancedSpec{})
	advPath := specPath.Child("advanced")

	var newVal, oldVal reflect.Value
	if newAdv != nil {
		newVal = reflect.ValueOf(newAdv).Elem()
	} else {
		newVal = reflect.Zero(advType)
	}
	if oldAdv != nil {
		oldVal = reflect.ValueOf(oldAdv).Elem()
	} else {
		oldVal = reflect.Zero(advType)
	}

	for _, fieldIdx := range vmopv1util.AdvancedVMXKeyMap() {
		if !equality.Semantic.DeepEqual(
			newVal.Field(fieldIdx).Interface(),
			oldVal.Field(fieldIdx).Interface()) {

			name := jsonFieldName(advType.Field(fieldIdx))
			allErrs = append(allErrs, field.Forbidden(
				advPath.Child(name), notUpgraded))
		}
	}
	return allErrs
}

// validateNICBackfilledFieldsNotChanged checks that the spec.network.interfaces
// slice is identical between old and new during the schema upgrade window.
// This prevents adding, removing, reordering, and modifying any interface
// field — including backfilled fields — before the upgrade completes.
func validateNICBackfilledFieldsNotChanged(
	specPath *field.Path,
	vm, oldVM *vmopv1.VirtualMachine) field.ErrorList {

	var allErrs field.ErrorList

	var newIfaces, oldIfaces []vmopv1.VirtualMachineNetworkInterfaceSpec
	if vm.Spec.Network != nil {
		newIfaces = vm.Spec.Network.Interfaces
	}
	if oldVM.Spec.Network != nil {
		oldIfaces = oldVM.Spec.Network.Interfaces
	}

	if !equality.Semantic.DeepEqual(newIfaces, oldIfaces) {
		allErrs = append(allErrs, field.Forbidden(
			specPath.Child("network").Child("interfaces"), notUpgraded))
	}
	return allErrs
}

// jsonFieldName returns the JSON field name from a struct field's json tag,
// falling back to the Go field name if the tag is absent or a dash.
func jsonFieldName(f reflect.StructField) string {
	tag := f.Tag.Get("json")
	if tag == "" || tag == "-" {
		return f.Name
	}
	name, _, _ := strings.Cut(tag, ",")
	if name == "" || name == "-" {
		return f.Name
	}
	return name
}

// validateBiosUUID validates that a non-empty spec.biosUUID is a valid UUID.
func (v validator) validateBiosUUID(_ *pkgctx.WebhookRequestContext, vm *vmopv1.VirtualMachine) field.ErrorList {
	var allErrs field.ErrorList

	fieldPath := field.NewPath("spec", "biosUUID")
	if vm.Spec.BiosUUID != "" && uuid.Validate(vm.Spec.BiosUUID) != nil {
		allErrs = append(allErrs, field.Invalid(fieldPath, vm.Spec.BiosUUID, "must provide a valid UUID"))
	}

	return allErrs
}

func isFirstClassVMAdvancedProperty(key string) bool {
	_, ok := vmopv1util.AdvancedVMXKeyMap()[key]
	return ok
}

func isSystemReservedNetworkDeviceProperty(key string) bool {
	return systemReservedNetworkDeviceProperties[key]
}

func isFirstClassNICAdvancedProperty(key string) bool {
	return vmopv1util.IsFirstClassVMXnet3NICKey(key)
}

func isNetworkDeviceProperty(key string) bool {
	return vmopv1util.IsEthernetDeviceKey(key)
}
