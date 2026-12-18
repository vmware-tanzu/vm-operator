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
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/builder"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
)

const (
	webHookName = "default"
)

// -kubebuilder:webhook:path=/default-mutate-vmoperator-vmware-com-v1alpha6-virtualmachineclass,mutating=true,failurePolicy=fail,groups=vmoperator.vmware.com,resources=virtualmachineclasses,verbs=create;update,versions=v1alpha6,name=default.mutating.virtualmachineclass.v1alpha6.vmoperator.vmware.com,sideEffects=None,admissionReviewVersions=v1;v1beta1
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
		if SetIdentity(modified) {
			wasMutated = true
		}
	case admissionv1.Update:
		oldObj, err := m.vmClassFromUnstructured(ctx.OldObj)
		if err != nil {
			return admission.Errored(http.StatusInternalServerError, err)
		}
		if SetControllerName(modified, oldObj) {
			wasMutated = true
		}
		// A typed default supplies the raw key's value, so remove the raw key.
		if dropElevatedKeys(&modified.Spec) {
			wasMutated = true
		}
		// A class written before spec.externalID and spec.name existed has
		// neither, so fill them on its next update.
		if SetIdentity(modified) {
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

// SetIdentity sets an empty spec.externalID and spec.name to the class's
// metadata.name, which is the right value in every case where nothing else
// knows better: the id of a class in the system namespace is its name, the
// name of a class in any other namespace is its name, and a copy that arrives
// without the id of its source has no other id to use. It reports whether it
// changed the class.
func SetIdentity(class *vmopv1.VirtualMachineClass) bool {
	// A create that uses generateName reaches admission before the name is
	// chosen, so there is nothing to set yet; the next write sets it.
	if class.Name == "" {
		return false
	}
	var changed bool
	if class.Spec.ExternalID == "" {
		class.Spec.ExternalID, changed = class.Name, true
	}
	if class.Spec.Name == "" {
		class.Spec.Name, changed = class.Name, true
	}
	return changed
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
