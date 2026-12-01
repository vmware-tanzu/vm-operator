// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"fmt"
	"net/http"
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
	fieldErrs = append(fieldErrs, validateComputePolicies(vmClass)...)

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

	// Check the compute policies only when something they depend on changes,
	// for the same reason.
	if !apiequality.Semantic.DeepEqual(vmClass.Spec.CPUAdvanced, oldVMClass.Spec.CPUAdvanced) ||
		!apiequality.Semantic.DeepEqual(vmClass.Spec.MemoryAdvanced, oldVMClass.Spec.MemoryAdvanced) ||
		!apiequality.Semantic.DeepEqual(vmClass.Spec.CPU, oldVMClass.Spec.CPU) ||
		!apiequality.Semantic.DeepEqual(vmClass.Spec.ConfigSpec, oldVMClass.Spec.ConfigSpec) {

		fieldErrs = append(fieldErrs, validateComputePolicies(vmClass)...)
	}

	validationErrs := make([]string, 0, len(fieldErrs))
	for _, fieldErr := range fieldErrs {
		validationErrs = append(validationErrs, fieldErr.Error())
	}

	return common.BuildValidationResponse(ctx, nil, validationErrs, nil)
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

func validateComputePolicies(class *vmopv1.VirtualMachineClass) field.ErrorList {
	cpu := class.Spec.CPUAdvanced
	if cpu == nil && class.Spec.MemoryAdvanced == nil {
		return nil
	}

	var errors field.ErrorList
	if cpu != nil {
		errors = append(errors, validateCPUTopology(class)...)
		errors = append(errors, validateLatencyThreads(class)...)
	}

	// The provider renders the typed presets into the ConfigSpec with strict
	// projection, so a class it cannot render would fail every VM of the class.
	if len(errors) == 0 {
		if _, err := vmopv1.ProjectClassConfigSpec(&class.Spec); err != nil {
			errors = append(errors, field.Invalid(
				field.NewPath("spec", "configSpec"), string(class.Spec.ConfigSpec),
				"the typed CPU and memory presets cannot be rendered into it: "+err.Error()))
		}
	}
	if cpu == nil {
		return errors
	}
	if cpu.LatencySensitivity == nil || cpu.LatencySensitivity.Allowed == nil {
		return errors
	}
	path := field.NewPath("spec", "cpuAdvanced", "latencySensitivity", "allowed")
	valid := []string{"Normal", "High", "HighWithHyperthreading"}
	for i, value := range *cpu.LatencySensitivity.Allowed {
		switch vmopv1.VirtualMachineLatencySensitivityLevel(value) {
		case vmopv1.VirtualMachineLatencySensitivityNormal, vmopv1.VirtualMachineLatencySensitivityHigh, vmopv1.VirtualMachineLatencySensitivityHighWithHyperthreading:
		default:
			errors = append(errors, field.NotSupported(path.Index(i), value, valid))
		}
	}
	return errors
}

// validateCPUTopology checks the cross-field topology invariant that the class
// schema also enforces with CEL. Writes through older API versions skip the
// CEL rule, and conversion can restore a topology next to a CPU size the older
// writer changed, so the webhook repeats the check for every version.
func validateCPUTopology(class *vmopv1.VirtualMachineClass) field.ErrorList {
	topology := class.Spec.CPUAdvanced.Topology
	if topology == nil {
		return nil
	}
	nodes := vmopv1.ClassIntDefault(topology.VNUMANodeCount)
	if nodes == nil || *nodes <= 0 {
		return nil
	}
	path := field.NewPath("spec", "cpuAdvanced", "topology", "vnumaNodeCount")
	cores := vmopv1.ClassIntDefault(topology.CoresPerSocket)
	if cores == nil || *cores <= 0 {
		return field.ErrorList{field.Invalid(path, *nodes,
			"a positive vnumaNodeCount default requires positive coresPerSocket default")}
	}
	size := vmopv1.ClassResourceDefault(class.Spec.CPU)
	count, whole := size.AsInt64()
	if !whole || count <= 0 || count%int64(*nodes) != 0 {
		return field.ErrorList{field.Invalid(path, *nodes,
			"a positive vnumaNodeCount default requires a divisible CPU size default")}
	}
	perNode := count / int64(*nodes)
	if perNode%int64(*cores) != 0 && int64(*cores)%perNode != 0 {
		return field.ErrorList{field.Invalid(path, *nodes,
			"the cores per NUMA node, the CPU size divided by vnumaNodeCount, must be a multiple or divisor of the coresPerSocket default")}
	}
	return nil
}

// validateLatencyThreads rejects a Normal or High latency default next to a raw
// simultaneousThreads other than 1, which would mean hyperthreading. Conversion
// and the provider do not rewrite the raw value, so the contradiction must not
// be written; HighWithHyperthreading is the typed way to ask for it. It only
// applies when a typed latency default is set, so a class that does not use the
// typed field keeps whatever ConfigSpec it had.
func validateLatencyThreads(class *vmopv1.VirtualMachineClass) field.ErrorList {
	policy := class.Spec.CPUAdvanced.LatencySensitivity
	value := vmopv1.ClassEnumDefault(policy)
	if value == nil ||
		vmopv1.VirtualMachineLatencySensitivityLevel(*value) == vmopv1.VirtualMachineLatencySensitivityHighWithHyperthreading ||
		len(class.Spec.ConfigSpec) == 0 {

		return nil
	}
	path := field.NewPath("spec", "cpuAdvanced", "latencySensitivity")
	doc, err := vmopv1.ParseClassConfigSpec(class.Spec.ConfigSpec)
	if err != nil {
		return field.ErrorList{field.Invalid(path, *value,
			"spec.configSpec must be a JSON object to check simultaneousThreads: "+err.Error())}
	}
	var threads int32
	ok, err := doc.Get("simultaneousThreads", &threads)
	if err != nil {
		return field.ErrorList{field.Invalid(path, *value,
			"spec.configSpec.simultaneousThreads must be an integer: "+err.Error())}
	}
	if !ok || threads == 1 {
		return nil
	}
	return field.ErrorList{field.Invalid(path, *value,
		"must be HighWithHyperthreading when spec.configSpec.simultaneousThreads is not 1")}
}
