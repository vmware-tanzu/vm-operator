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

// +kubebuilder:webhook:verbs=create;update;delete,path=/default-validate-vmoperator-vmware-com-v1alpha6-virtualmachineclass,mutating=false,failurePolicy=fail,groups=vmoperator.vmware.com,resources=virtualmachineclasses,versions=v1alpha6,name=default.validating.virtualmachineclass.v1alpha6.vmoperator.vmware.com,sideEffects=None,admissionReviewVersions=v1;v1beta1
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
func NewValidator(c client.Client) builder.Validator {
	return validator{
		client:    c,
		converter: runtime.DefaultUnstructuredConverter,
	}
}

type validator struct {
	client    client.Client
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

	fieldErrs = append(fieldErrs, validateIdentity(ctx, vmClass)...)
	fieldErrs = append(fieldErrs, validateParentClassRefsCount(ctx, vmClass)...)
	fieldErrs = append(fieldErrs, validateParentClassConfigSpec(vmClass)...)
	cycleErrs, err := validateParentClassRefsCycle(ctx, v.client, vmClass)
	if err != nil {
		return webhook.Errored(http.StatusInternalServerError, err)
	}
	fieldErrs = append(fieldErrs, cycleErrs...)
	fieldErrs = append(fieldErrs, v.validatePolicies(ctx, vmClass)...)
	vGPUErrs, warnings := v.validateVGPUs(vmClass.Spec.Hardware.VGPUs)
	fieldErrs = append(fieldErrs, vGPUErrs...)
	fieldErrs = append(fieldErrs, v.validateDirectPathIODevices(vmClass.Spec.Hardware.DynamicDirectPathIODevices)...)
	fieldErrs = append(fieldErrs, validateComputePolicies(vmClass)...)
	fieldErrs = append(fieldErrs, validateAdvancedPolicies(vmClass, nil)...)
	fieldErrs = append(fieldErrs, validateRawConfigSpecKeys(vmClass)...)
	warnings = append(warnings, warnRawConfigSpecKeys(vmClass)...)

	validationErrs := make([]string, 0, len(fieldErrs))
	for _, fieldErr := range fieldErrs {
		validationErrs = append(validationErrs, fieldErr.Error())
	}

	return common.BuildValidationResponse(ctx, warnings, validationErrs, nil)
}

func (v validator) ValidateDelete(ctx *pkgctx.WebhookRequestContext) admission.Response {
	// For a delete, the object is the class being deleted.
	vmClass, err := v.vmClassFromUnstructured(ctx.Obj)
	if err != nil {
		return webhook.Errored(http.StatusBadRequest, err)
	}

	validationErrs, err := validateNotParentOfClass(ctx, v.client, vmClass)
	if err != nil {
		return webhook.Errored(http.StatusInternalServerError, err)
	}

	return common.BuildValidationResponse(ctx, nil, validationErrs, nil)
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

	fieldErrs = append(fieldErrs, validateIdentity(ctx, vmClass)...)

	// Check the parent references only when they change, so an update that
	// leaves them alone is not rejected for a cycle that another class's edit
	// completed, or for a reference written while the capability was on. The
	// configSpec rule also runs when configSpec changes.
	refsChanged := !apiequality.Semantic.DeepEqual(vmClass.Spec.ParentClassRefs, oldVMClass.Spec.ParentClassRefs)
	if refsChanged ||
		!apiequality.Semantic.DeepEqual(vmClass.Spec.ConfigSpec, oldVMClass.Spec.ConfigSpec) {

		fieldErrs = append(fieldErrs, validateParentClassConfigSpec(vmClass)...)
	}
	if refsChanged {
		fieldErrs = append(fieldErrs, validateParentClassRefsCount(ctx, vmClass)...)
		cycleErrs, err := validateParentClassRefsCycle(ctx, v.client, vmClass)
		if err != nil {
			return webhook.Errored(http.StatusInternalServerError, err)
		}
		fieldErrs = append(fieldErrs, cycleErrs...)
	}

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

	// Check the compute policies only when something they depend on changes,
	// for the same reason.
	if !apiequality.Semantic.DeepEqual(vmClass.Spec.CPUAdvanced, oldVMClass.Spec.CPUAdvanced) ||
		!apiequality.Semantic.DeepEqual(vmClass.Spec.MemoryAdvanced, oldVMClass.Spec.MemoryAdvanced) ||
		!apiequality.Semantic.DeepEqual(vmClass.Spec.CPU, oldVMClass.Spec.CPU) ||
		!apiequality.Semantic.DeepEqual(vmClass.Spec.ConfigSpec, oldVMClass.Spec.ConfigSpec) {

		fieldErrs = append(fieldErrs, validateComputePolicies(vmClass)...)
	}
	if !apiequality.Semantic.DeepEqual(vmClass.Spec.Advanced, oldVMClass.Spec.Advanced) {
		fieldErrs = append(fieldErrs, validateAdvancedPolicies(vmClass, oldVMClass)...)
	}
	if !apiequality.Semantic.DeepEqual(vmClass.Spec.ConfigSpec, oldVMClass.Spec.ConfigSpec) {
		fieldErrs = append(fieldErrs, validateRawConfigSpecKeys(vmClass)...)
		warnings = append(warnings, warnRawConfigSpecKeys(vmClass)...)
	}

	validationErrs := make([]string, 0, len(fieldErrs))
	for _, fieldErr := range fieldErrs {
		validationErrs = append(validationErrs, fieldErr.Error())
	}

	return common.BuildValidationResponse(ctx, warnings, validationErrs, nil)
}

// validateIdentity checks that a class's id and name agree with its
// metadata.name where they must. In the system namespace the id is the class's
// name, because that is how the class is addressed; the name there is free, so
// two classes may share it. In any other namespace the name is the class's
// name, because that is what a VirtualMachine references. Immutability is the
// CRD's rule, not this one.
func validateIdentity(
	ctx *pkgctx.WebhookRequestContext,
	vmClass *vmopv1.VirtualMachineClass) field.ErrorList {

	var fieldErrs field.ErrorList

	// ctx.Namespace is the namespace the webhook runs in, which is the system
	// namespace; it is not the namespace of the class in the request.
	if systemNS := ctx.Namespace; systemNS != "" && vmClass.Namespace == systemNS {

		if id := vmClass.Spec.ExternalID; id != "" && id != vmClass.Name {
			fieldErrs = append(fieldErrs, field.Invalid(
				field.NewPath("spec", "externalID"), id,
				fmt.Sprintf("must equal metadata.name %q in namespace %s", vmClass.Name, systemNS)))
		}
		return fieldErrs
	}

	if name := vmClass.Spec.Name; name != "" && name != vmClass.Name {
		fieldErrs = append(fieldErrs, field.Invalid(
			field.NewPath("spec", "name"), name,
			fmt.Sprintf("must equal metadata.name %q outside the system namespace", vmClass.Name)))
	}
	return fieldErrs
}

func (v validator) validatePolicies(ctx *pkgctx.WebhookRequestContext, vmClass *vmopv1.VirtualMachineClass) field.ErrorList {
	var allErrs field.ErrorList

	request, limits := vmClass.Spec.Resources.Requests, vmClass.Spec.Resources.Limits
	reqPath := field.NewPath("spec", "resources", "requests")

	// Validate the CPU request. The frequencies are compared as MHz.
	cpuRequest, _ := request.CPUFrequency.MHzDefault()
	cpuLimit, _ := limits.CPUFrequency.MHzDefault()
	if cpuRequest != 0 && cpuLimit != 0 && cpuRequest > cpuLimit {
		allErrs = append(allErrs, field.Invalid(
			reqPath.Child("cpuFrequency"),
			string(*request.CPUFrequency.Default), invalidCPUReqMsg))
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
		allErrs = append(allErrs, validateDefaultCount(p, policy.Count, len(policy.Default), "devices")...)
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
		field.NewPath("spec", "hardware", "dynamicDirectPathIODevices"), policy.Count, len(policy.Default), "devices")
}

// validateDefaultCount checks that the number of default devices is within the
// list count. It runs only when the policy has a default: a count with no
// default is valid, because it means the VM must choose the devices. The v1alpha6 CRD has the same rule in CEL, but a write through an
// older API version skips it: the older version carries only the default
// devices, and the conversion restores the count from the earlier class.
func validateDefaultCount(p *field.Path, count *vmopv1.CountRange, n int, unit string) field.ErrorList {
	if count == nil {
		return nil
	}
	var allErrs field.ErrorList
	if count.Min != nil && int64(n) < int64(*count.Min) {
		allErrs = append(allErrs, field.Invalid(p.Child("default"), n,
			fmt.Sprintf("the default list must have at least count.min %s (%d)", unit, *count.Min)))
	}
	if count.Max != nil && int64(n) > int64(*count.Max) {
		allErrs = append(allErrs, field.Invalid(p.Child("default"), n,
			fmt.Sprintf("the default list must have at most count.max %s (%d)", unit, *count.Max)))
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

// validateRawConfigSpecKeys rejects a raw ConfigSpec key that a typed field
// covers when the key holds a value the typed field can express and the typed
// field has no default. A write through an older API version never reaches
// here with such a key, because conversion has already promoted it.
func validateRawConfigSpecKeys(class *vmopv1.VirtualMachineClass) field.ErrorList {
	spec := class.Spec.DeepCopy()
	vmopv1.DropElevatedClassConfigSpecKeys(spec)
	vmopv1.DropElevatedClassExtraConfig(spec)

	var errs field.ErrorList
	for _, key := range vmopv1.ExpressibleClassConfigSpecKeys(spec) {
		errs = append(errs, field.Invalid(
			field.NewPath("spec", "configSpec", key), "",
			"set this value with the typed field in spec.resources, spec.cpuAdvanced or spec.memoryAdvanced instead"))
	}
	for _, key := range vmopv1.ExpressibleClassExtraConfigKeys(spec) {
		errs = append(errs, field.Invalid(
			field.NewPath("spec", "configSpec", "extraConfig").Key(key), "",
			"set this value with the typed field in spec.advanced instead"))
	}
	return errs
}

// warnRawConfigSpecKeys warns about a raw ConfigSpec key that a typed field
// covers but that holds a value the typed field cannot express, so it stays raw.
func warnRawConfigSpecKeys(class *vmopv1.VirtualMachineClass) admission.Warnings {
	keys := vmopv1.UnexpressibleClassConfigSpecKeys(&class.Spec)
	warnings := make(admission.Warnings, 0, len(keys))
	for _, key := range keys {
		warnings = append(warnings, fmt.Sprintf(
			"spec.configSpec.%s holds a value that the typed CPU and memory fields cannot express, so it stays in the raw ConfigSpec", key))
	}
	for _, key := range vmopv1.UnexpressibleClassExtraConfigKeys(&class.Spec) {
		warnings = append(warnings, fmt.Sprintf(
			"spec.configSpec.extraConfig item %q holds a value that the typed advanced fields cannot express, so it stays in the raw ConfigSpec", key))
	}
	return warnings
}
