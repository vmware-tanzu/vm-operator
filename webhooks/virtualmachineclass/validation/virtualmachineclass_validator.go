// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"fmt"
	"net/http"
	"path"
	"reflect"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"

	"github.com/vmware-tanzu/vm-operator/pkg/builder"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/webhooks/common"
)

const (
	webHookName = "default"

	invalidCPUReqMsg    = "CPU request must not be larger than the CPU limit"
	invalidMemoryReqMsg = "memory request must not be larger than the memory limit"
)

// +kubebuilder:webhook:verbs=create;update,path=/default-validate-vmoperator-vmware-com-v1alpha6-virtualmachineclass,mutating=false,failurePolicy=fail,groups=vmoperator.vmware.com,resources=virtualmachineclasses,versions=v1alpha6,name=default.validating.virtualmachineclass.v1alpha6.vmoperator.vmware.com,sideEffects=None,admissionReviewVersions=v1;v1beta1
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineclasses,verbs=get;list
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineclasses/status,verbs=get

// AddToManager adds the webhook to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr ctrlmgr.Manager) error {
	hook, err := builder.NewValidatingWebhook(ctx, mgr, webHookName, NewValidator(mgr.GetClient()))
	if err != nil {
		return fmt.Errorf("failed to create VirtualMachineClass validation webhook: %w", err)
	}
	mgr.GetWebhookServer().Register(hook.Path, hook)

	return nil
}

// NewValidator returns the package's Validator.
func NewValidator(_ client.Client) builder.Validator {
	return validator{
		converter: runtime.DefaultUnstructuredConverter,
	}
}

type validator struct {
	converter runtime.UnstructuredConverter
}

func (v validator) For() schema.GroupVersionKind {
	return vmopv1.GroupVersion.WithKind(reflect.TypeOf(vmopv1.VirtualMachineClass{}).Name())
}

func (v validator) ValidateCreate(ctx *pkgctx.WebhookRequestContext) admission.Response {
	vmClass, err := v.vmClassFromUnstructured(ctx.Obj)
	if err != nil {
		return webhook.Errored(http.StatusBadRequest, err)
	}

	var fieldErrs field.ErrorList

	fieldErrs = append(fieldErrs, v.validatePolicies(ctx, vmClass)...)
	vGPUErrs, warnings := v.validateVGPUs(vmClass.Spec.Hardware.VGPUs)
	fieldErrs = append(fieldErrs, vGPUErrs...)
	fieldErrs = append(fieldErrs, v.validateDirectPathIODevices(vmClass.Spec.Hardware.DynamicDirectPathIODevices)...)

	validationErrs := make([]string, 0, len(fieldErrs))
	for _, fieldErr := range fieldErrs {
		validationErrs = append(validationErrs, fieldErr.Error())
	}

	return common.BuildValidationResponse(ctx, warnings, validationErrs, nil)
}

func (v validator) ValidateDelete(*pkgctx.WebhookRequestContext) admission.Response {
	return admission.Allowed("")
}

func (v validator) ValidateUpdate(ctx *pkgctx.WebhookRequestContext) admission.Response {
	vmClass, err := v.vmClassFromUnstructured(ctx.Obj)
	if err != nil {
		return webhook.Errored(http.StatusBadRequest, err)
	}

	oldVMClass, err := v.vmClassFromUnstructured(ctx.OldObj)
	if err != nil {
		return webhook.Errored(http.StatusBadRequest, err)
	}

	var fieldErrs field.ErrorList

	// Check requests, limits and device policies only when they change, so an
	// update that leaves them alone, such as vCenter re-syncing a class, is not
	// rejected for values the class already had.
	if !apiequality.Semantic.DeepEqual(vmClass.Spec.Resources, oldVMClass.Spec.Resources) {
		fieldErrs = append(fieldErrs, v.validatePolicies(ctx, vmClass)...)
	}

	var warnings admission.Warnings
	if !apiequality.Semantic.DeepEqual(vmClass.Spec.Hardware.VGPUs, oldVMClass.Spec.Hardware.VGPUs) {
		var vGPUErrs field.ErrorList
		vGPUErrs, warnings = v.validateVGPUs(vmClass.Spec.Hardware.VGPUs)
		fieldErrs = append(fieldErrs, vGPUErrs...)
	}
	if !apiequality.Semantic.DeepEqual(
		vmClass.Spec.Hardware.DynamicDirectPathIODevices,
		oldVMClass.Spec.Hardware.DynamicDirectPathIODevices) {

		fieldErrs = append(fieldErrs, v.validateDirectPathIODevices(vmClass.Spec.Hardware.DynamicDirectPathIODevices)...)
	}

	validationErrs := make([]string, 0, len(fieldErrs))
	for _, fieldErr := range fieldErrs {
		validationErrs = append(validationErrs, fieldErr.Error())
	}

	return common.BuildValidationResponse(ctx, warnings, validationErrs, nil)
}

func (v validator) validatePolicies(ctx *pkgctx.WebhookRequestContext, vmClass *vmopv1.VirtualMachineClass) field.ErrorList {
	var allErrs field.ErrorList

	request, limits := vmClass.Spec.Resources.Requests, vmClass.Spec.Resources.Limits
	reqPath := field.NewPath("spec", "resources", "requests")

	// Validate the CPU request.
	cpuRequest, cpuLimit := vmopv1.ClassResourceDefault(request.CPU), vmopv1.ClassResourceDefault(limits.CPU)
	if !isRequestLimitValid(cpuRequest, cpuLimit) {
		allErrs = append(allErrs, field.Invalid(reqPath.Child("cpu"), cpuRequest.String(), invalidCPUReqMsg))
	}

	// Validate the memory request.
	memoryRequest, memoryLimit := vmopv1.ClassResourceDefault(request.Memory), vmopv1.ClassResourceDefault(limits.Memory)
	if !isRequestLimitValid(memoryRequest, memoryLimit) {
		allErrs = append(allErrs, field.Invalid(reqPath.Child("memory"), memoryRequest.String(), invalidMemoryReqMsg))
	}

	// TODO: Validate req and limit against hardware configuration of the class

	return allErrs
}

// validateVGPUs checks the vGPU policy: the profile name pattern syntax, which
// CEL cannot express, and the default list against the list count, which CEL
// does not check for a write through an older API version. It also warns about
// default devices that older API versions cannot write back.
func (v validator) validateVGPUs(policy *vmopv1.VGPUDeviceListPolicy) (field.ErrorList, admission.Warnings) {
	if policy == nil {
		return nil, nil
	}

	var (
		allErrs  field.ErrorList
		warnings admission.Warnings
		p        = field.NewPath("spec", "hardware", "vGPUs")
	)

	for i, entry := range policy.GetAllowed() {
		allErrs = append(allErrs, validateProfileNamePattern(
			p.Child("allowed").Index(i).Child("profileName"), entry.ProfileName)...)
	}
	for i, entry := range policy.Denied {
		allErrs = append(allErrs, validateProfileNamePattern(
			p.Child("denied").Index(i).Child("profileName"), entry.ProfileName)...)
	}
	if policy.Default != nil {
		allErrs = append(allErrs, validateDefaultCount(p, policy.Count, len(policy.Default))...)
	}

	seen := map[string]struct{}{}
	for _, device := range policy.Default {
		if _, ok := seen[device.ProfileName]; ok {
			warnings = append(warnings, fmt.Sprintf(
				"%s has more than one device with profile %q: API versions v1alpha2 to v1alpha5 key vGPU devices by profile name and cannot write this class back",
				p.Child("default"), device.ProfileName))
			break
		}
		seen[device.ProfileName] = struct{}{}
	}

	return allErrs, warnings
}

// validateDirectPathIODevices checks the default list of the Dynamic DirectPath
// I/O policy against the list count.
func (v validator) validateDirectPathIODevices(policy *vmopv1.DynamicDirectPathIODeviceListPolicy) field.ErrorList {
	if policy == nil {
		return nil
	}
	if policy.Default == nil {
		return nil
	}
	return validateDefaultCount(
		field.NewPath("spec", "hardware", "dynamicDirectPathIODevices"), policy.Count, len(policy.Default))
}

// validateDefaultCount checks that the number of default devices is within the
// list count. It runs only when the policy has a default: a count with no
// default is valid, because it means the VM must choose the devices. The v1alpha6 CRD has the same rule in CEL, but a write through an
// older API version skips it: the older version carries only the default
// devices, and the conversion restores the count from the earlier class.
func validateDefaultCount(p *field.Path, count *vmopv1.CountRange, n int) field.ErrorList {
	if count == nil {
		return nil
	}
	var allErrs field.ErrorList
	if count.Min != nil && int64(n) < int64(*count.Min) {
		allErrs = append(allErrs, field.Invalid(p.Child("default"), n,
			fmt.Sprintf("the default list must have at least count.min devices (%d)", *count.Min)))
	}
	if count.Max != nil && int64(n) > int64(*count.Max) {
		allErrs = append(allErrs, field.Invalid(p.Child("default"), n,
			fmt.Sprintf("the default list must have at most count.max devices (%d)", *count.Max)))
	}
	return allErrs
}

func validateProfileNamePattern(p *field.Path, pattern *string) field.ErrorList {
	if pattern == nil {
		return nil
	}
	if _, err := path.Match(*pattern, ""); err != nil {
		return field.ErrorList{field.Invalid(p, *pattern, err.Error())}
	}
	return nil
}

// vmClassFromUnstructured returns the VirtualMachineClass from the unstructured object.
func (v validator) vmClassFromUnstructured(obj runtime.Unstructured) (*vmopv1.VirtualMachineClass, error) {
	vmClass := &vmopv1.VirtualMachineClass{}
	if err := v.converter.FromUnstructured(obj.UnstructuredContent(), vmClass); err != nil {
		return nil, err
	}
	return vmClass, nil
}

func isRequestLimitValid(request, limit resource.Quantity) bool {
	return request.IsZero() || limit.IsZero() || request.Cmp(limit) <= 0
}
