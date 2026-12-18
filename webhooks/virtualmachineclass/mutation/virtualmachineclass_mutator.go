// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mutation

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"

	admissionv1 "k8s.io/api/admission/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/builder"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
)

const (
	webHookName = "default"
)

// +kubebuilder:webhook:path=/default-mutate-vmoperator-vmware-com-v1alpha6-virtualmachineclass,mutating=true,failurePolicy=fail,matchPolicy=Exact,groups=vmoperator.vmware.com,resources=virtualmachineclasses,verbs=create;update,versions=v1alpha6,name=default.mutating.virtualmachineclass.v1alpha6.vmoperator.vmware.com,sideEffects=None,admissionReviewVersions=v1;v1beta1
// -kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineclass,verbs=get;list
// -kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineclass/status,verbs=get

// AddToManager adds the webhook to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr ctrlmgr.Manager) error {
	hook, err := builder.NewMutatingWebhook(ctx, mgr, webHookName, NewMutator(nil))
	if err != nil {
		return fmt.Errorf("failed to create mutation webhook: %w", err)
	}
	mgr.GetWebhookServer().Register(hook.Path, hook)

	return nil
}

// NewMutator returns the package's Mutator.
func NewMutator(_ client.Client) builder.Mutator {
	return mutator{
		converter: runtime.DefaultUnstructuredConverter,
	}
}

type mutator struct {
	converter runtime.UnstructuredConverter
}

func (m mutator) Mutate(ctx *pkgctx.WebhookRequestContext) admission.Response {
	modified, err := m.vmClassFromUnstructured(ctx.Obj)
	if err != nil {
		return admission.Errored(http.StatusInternalServerError, err)
	}

	var wasMutated bool

	switch ctx.Op {
	case admissionv1.Create:
		wasMutated = dropElevatedKeys(&modified.Spec)
		if m.applyDefaults(ctx, modified) {
			wasMutated = true
		}
	case admissionv1.Update:
		oldObj, err := m.vmClassFromUnstructured(ctx.OldObj)
		if err != nil {
			return admission.Errored(http.StatusInternalServerError, err)
		}
		// Only an update that changes the spec is defaulted, so metadata-only
		// writes, such as finalizer removal, stay untouched.
		specChanged := !apiequality.Semantic.DeepEqual(modified.Spec, oldObj.Spec)
		if SetControllerName(modified, oldObj) {
			wasMutated = true
		}
		// A typed default supplies the raw key's value, so remove the raw key.
		if dropElevatedKeys(&modified.Spec) {
			wasMutated = true
		}
		if specChanged && m.applyDefaults(ctx, modified) {
			wasMutated = true
		}
	case admissionv1.Delete, admissionv1.Connect:
		// No mutation is performed for these operations.
	}

	if !wasMutated {
		return admission.Allowed("")
	}

	rawModified, err := json.Marshal(modified)
	if err != nil {
		return admission.Errored(http.StatusInternalServerError, err)
	}
	return admission.PatchResponseFromRaw(ctx.RawObj, rawModified)
}

// applyDefaults defaults the fields the class mutating webhook owns when the
// VMServiceClasslessVM capability is enabled, and reports whether it changed
// any. Today that is only unlistedFieldPolicy. The webhook does not set the
// memory reservation lock for a class that attaches devices: whether a
// class's default VM is fully reserved is a validation (vmop-4325), because
// requests.memory equal to the size is an equally valid way to meet it.
// Number ranges are never completed.
func (m mutator) applyDefaults(
	ctx *pkgctx.WebhookRequestContext,
	vmClass *vmopv1.VirtualMachineClass) bool {

	if !pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		return false
	}
	// A class that is being deleted only has its finalizers removed.
	if !vmClass.DeletionTimestamp.IsZero() {
		return false
	}

	spec := &vmClass.Spec
	changed := false

	if spec.UnlistedFieldPolicy == "" {
		spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
		changed = true
	}

	return changed
}

// dropElevatedKeys removes the raw ConfigSpec keys and extraConfig items that a
// typed default supplies, and reports whether it removed any.
func dropElevatedKeys(spec *vmopv1.VirtualMachineClassSpec) bool {
	dropped := vmopv1.DropElevatedClassConfigSpecKeys(spec)
	return vmopv1.DropElevatedClassExtraConfig(spec) || dropped
}

func (m mutator) For() schema.GroupVersionKind {
	return vmopv1.GroupVersion.WithKind(reflect.TypeOf(vmopv1.VirtualMachineClass{}).Name())
}

// vmClassFromUnstructured returns the VirtualMachineClass from the unstructured object.
func (m mutator) vmClassFromUnstructured(obj runtime.Unstructured) (*vmopv1.VirtualMachineClass, error) {
	vmClass := &vmopv1.VirtualMachineClass{}
	if err := m.converter.FromUnstructured(obj.UnstructuredContent(), vmClass); err != nil {
		return nil, err
	}
	return vmClass, nil
}

// SetControllerName preserves the original value of spec.controllerName if
// an attempt is made to set the field with a non-empty value to empty.
// Return true if the field was preserved, otherwise false.
func SetControllerName(newObj, oldObj *vmopv1.VirtualMachineClass) bool {
	if newObj.Spec.ControllerName == "" {
		if oldObj.Spec.ControllerName != "" {
			newObj.Spec.ControllerName = oldObj.Spec.ControllerName
			return true
		}
	}
	return false
}
