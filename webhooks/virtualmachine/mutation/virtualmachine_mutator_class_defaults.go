// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mutation

import (
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

// SetClassDefaultsOnCreate writes the defaults of the VM's class into the
// fields a new VM leaves unset.
//
// An imported, restored or failed over VM already exists in vSphere and is
// left as it is. A VM whose class is not found is admitted unchanged, as it is
// without this function.
func SetClassDefaultsOnCreate(
	ctx *pkgctx.WebhookRequestContext,
	c ctrlclient.Client,
	vm *vmopv1.VirtualMachine) error {

	for _, a := range []string{
		vmopv1.ImportedVMAnnotation,
		vmopv1.RestoredVMAnnotation,
		vmopv1.FailedOverVMAnnotation,
	} {
		if metav1.HasAnnotation(vm.ObjectMeta, a) {
			return nil
		}
	}

	class, err := getClassSpec(ctx, c, vm)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("failed to get the VM class for defaulting: %w", err)
	}
	if class != nil {
		vmopv1util.ApplyClassDefaults(vm, class)
	}

	return nil
}

// getClassSpec returns the spec of the class instance the VM is pinned to, or
// of its class, or nil when the VM names neither.
func getClassSpec(
	ctx *pkgctx.WebhookRequestContext,
	c ctrlclient.Client,
	vm *vmopv1.VirtualMachine) (*vmopv1.VirtualMachineClassSpec, error) {

	if ref := vm.Spec.Class; ref != nil && ref.Name != "" {
		var instance vmopv1.VirtualMachineClassInstance
		if err := c.Get(ctx, ctrlclient.ObjectKey{
			Namespace: vm.Namespace,
			Name:      ref.Name,
		}, &instance); err != nil {
			return nil, err
		}
		return &instance.Spec.VirtualMachineClassSpec, nil
	}

	if vm.Spec.ClassName == "" {
		return nil, nil
	}

	var class vmopv1.VirtualMachineClass
	if err := c.Get(ctx, ctrlclient.ObjectKey{
		Namespace: vm.Namespace,
		Name:      vm.Spec.ClassName,
	}, &class); err != nil {
		return nil, err
	}
	return &class.Spec, nil
}
