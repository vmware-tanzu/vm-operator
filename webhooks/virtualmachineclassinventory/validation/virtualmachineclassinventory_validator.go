// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"fmt"
	"net/http"
	"reflect"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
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

	specNotAllowedMsg = "only VM Operator sets the spec of an inventory"
)

// +kubebuilder:webhook:verbs=create;update,path=/default-validate-vmoperator-vmware-com-v1alpha6-virtualmachineclassinventory,mutating=false,failurePolicy=fail,groups=vmoperator.vmware.com,resources=virtualmachineclassinventories,versions=v1alpha6,name=default.validating.virtualmachineclassinventory.v1alpha6.vmoperator.vmware.com,sideEffects=None,admissionReviewVersions=v1;v1beta1
// +kubebuilder:rbac:groups=vmoperator.vmware.com,resources=virtualmachineclassinventories,verbs=get;list

// AddToManager adds the webhook to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr ctrlmgr.Manager) error {
	hook, err := builder.NewValidatingWebhook(ctx, mgr, webHookName, NewValidator(mgr.GetClient()))
	if err != nil {
		return fmt.Errorf("failed to create VirtualMachineClassInventory validation webhook: %w", err)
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

// validator rejects an inventory that a user creates, and a change of the spec by
// a user. It does not limit other updates and deletes, because the garbage
// collector, which is not a privileged account, needs them.
type validator struct {
	converter runtime.UnstructuredConverter
}

func (v validator) For() schema.GroupVersionKind {
	return vmopv1.GroupVersion.WithKind(reflect.TypeFor[vmopv1.VirtualMachineClassInventory]().Name())
}

func (v validator) ValidateCreate(ctx *pkgctx.WebhookRequestContext) admission.Response {
	return respond(ctx, ctx.IsPrivilegedAccount)
}

func (v validator) ValidateDelete(*pkgctx.WebhookRequestContext) admission.Response {
	return admission.Allowed("")
}

func (v validator) ValidateUpdate(ctx *pkgctx.WebhookRequestContext) admission.Response {
	inv, err := v.fromUnstructured(ctx.Obj)
	if err != nil {
		return webhook.Errored(http.StatusBadRequest, err)
	}
	oldInv, err := v.fromUnstructured(ctx.OldObj)
	if err != nil {
		return webhook.Errored(http.StatusBadRequest, err)
	}
	return respond(ctx, ctx.IsPrivilegedAccount ||
		apiequality.Semantic.DeepEqual(inv.Spec, oldInv.Spec))
}

func respond(ctx *pkgctx.WebhookRequestContext, allowed bool) admission.Response {
	var errs []string
	if !allowed {
		errs = append(errs, field.Forbidden(field.NewPath("spec"), specNotAllowedMsg).Error())
	}
	return common.BuildValidationResponse(ctx, nil, errs, nil)
}

func (v validator) fromUnstructured(
	obj runtime.Unstructured) (*vmopv1.VirtualMachineClassInventory, error) {

	inv := &vmopv1.VirtualMachineClassInventory{}
	if err := v.converter.FromUnstructured(obj.UnstructuredContent(), inv); err != nil {
		return nil, err
	}
	return inv, nil
}
