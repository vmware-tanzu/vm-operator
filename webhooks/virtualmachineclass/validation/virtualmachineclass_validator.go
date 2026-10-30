// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	utilvalidation "k8s.io/apimachinery/pkg/util/validation"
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
	fieldErrs = append(fieldErrs, v.validateZones(vmClass)...)

	validationErrs := make([]string, 0, len(fieldErrs))
	for _, fieldErr := range fieldErrs {
		validationErrs = append(validationErrs, fieldErr.Error())
	}

	return common.BuildValidationResponse(ctx, nil, validationErrs, nil)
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

	// Check requests and limits only when they change, so an update that
	// leaves them alone, such as vCenter re-syncing a class, is not rejected
	// for values the class already had.
	if !apiequality.Semantic.DeepEqual(vmClass.Spec.Resources, oldVMClass.Spec.Resources) {
		fieldErrs = append(fieldErrs, v.validatePolicies(ctx, vmClass)...)
	}

	// Check zones and governance only when they change, for the same reason.
	// Writes through older API versions skip the v1alpha6 schema, so the
	// converted object is validated here.
	if !apiequality.Semantic.DeepEqual(vmClass.Spec.Zones, oldVMClass.Spec.Zones) ||
		!apiequality.Semantic.DeepEqual(vmClass.Spec.Governs, oldVMClass.Spec.Governs) {
		fieldErrs = append(fieldErrs, v.validateZones(vmClass)...)
	}

	validationErrs := make([]string, 0, len(fieldErrs))
	for _, fieldErr := range fieldErrs {
		validationErrs = append(validationErrs, fieldErr.Error())
	}

	return common.BuildValidationResponse(ctx, nil, validationErrs, nil)
}

// validateZones checks the zone lists and the governance enums. An unset
// spec.zones makes the class available in every zone, so any governing zone
// is within it; an empty one makes the class available nowhere.
func (v validator) validateZones(vmClass *vmopv1.VirtualMachineClass) field.ErrorList {
	var allErrs field.ErrorList

	specPath := field.NewPath("spec")
	allErrs = append(allErrs, validateZoneList(specPath.Child("zones"), vmClass.Spec.Zones)...)

	governs := vmClass.Spec.Governs
	if governs == nil {
		return allErrs
	}

	governsPath := specPath.Child("governs")
	allErrs = append(allErrs, validateZoneList(governsPath.Child("zones"), governs.Zones)...)

	if vmClass.Spec.Zones != nil && governs.Zones != nil {
		for i, zone := range *governs.Zones {
			if !slices.Contains(*vmClass.Spec.Zones, zone) {
				allErrs = append(allErrs, field.Invalid(
					governsPath.Child("zones").Index(i), zone, "governs.zones must be a subset of zones"))
			}
		}
	}

	switch governs.Enforcement {
	case "", vmopv1.VirtualMachineClassEnforcementDeny:
	default:
		allErrs = append(allErrs, field.NotSupported(
			governsPath.Child("enforcement"), governs.Enforcement,
			[]string{string(vmopv1.VirtualMachineClassEnforcementDeny)}))
	}

	switch governs.ExistingVMs {
	case "", vmopv1.VirtualMachineClassExistingVMsAllowOnViolation, vmopv1.VirtualMachineClassExistingVMsDenyPowerOn:
	default:
		allErrs = append(allErrs, field.NotSupported(
			governsPath.Child("existingVMs"), governs.ExistingVMs,
			[]string{
				string(vmopv1.VirtualMachineClassExistingVMsAllowOnViolation),
				string(vmopv1.VirtualMachineClassExistingVMsDenyPowerOn),
			}))
	}

	return allErrs
}

// validateZoneList rejects duplicate entries and entries that are not valid
// Zone names (DNS-1123 subdomains).
func validateZoneList(path *field.Path, zones *[]string) field.ErrorList {
	var allErrs field.ErrorList
	if zones == nil {
		return allErrs
	}
	seen := make(map[string]struct{}, len(*zones))
	for i, zone := range *zones {
		for _, msg := range utilvalidation.IsDNS1123Subdomain(zone) {
			allErrs = append(allErrs, field.Invalid(path.Index(i), zone, msg))
		}
		if _, ok := seen[zone]; ok {
			allErrs = append(allErrs, field.Duplicate(path.Index(i), zone))
		}
		seen[zone] = struct{}{}
	}
	return allErrs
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
