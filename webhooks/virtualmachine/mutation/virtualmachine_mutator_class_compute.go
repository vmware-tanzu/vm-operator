// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mutation

import (
	"fmt"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

// SetClassComputeDefaultsOnCreate copies the CPU and memory defaults of the
// VM's class to the VM, overwriting any conflicting value, when the VM is
// created.
func SetClassComputeDefaultsOnCreate(
	ctx *pkgctx.WebhookRequestContext,
	c ctrlclient.Client,
	newVM *vmopv1.VirtualMachine) (bool, error) {

	return setClassComputeDefaults(ctx, c, newVM, nil)
}

// SetClassComputeDefaultsOnUpdate copies the CPU and memory defaults of the
// VM's class to the VM when the VM changes class. Ordinary updates preserve the
// VM's selected configuration, even if its class has since been edited, and
// removing the class retains the VM's values.
func SetClassComputeDefaultsOnUpdate(
	ctx *pkgctx.WebhookRequestContext,
	c ctrlclient.Client,
	newVM, oldVM *vmopv1.VirtualMachine) (bool, error) {

	return setClassComputeDefaults(ctx, c, newVM, oldVM)
}

func setClassComputeDefaults(
	ctx *pkgctx.WebhookRequestContext,
	c ctrlclient.Client,
	vm, oldVM *vmopv1.VirtualMachine) (bool, error) {

	features := pkgcfg.FromContext(ctx).Features
	if !features.VMServiceClasslessVM || vm.Spec.ClassName == "" {
		return false, nil
	}

	if oldVM != nil {
		classChanged := vm.Spec.ClassName != oldVM.Spec.ClassName ||
			!apiequality.Semantic.DeepEqual(vm.Spec.Class, oldVM.Spec.Class)
		if !features.VMResizeCPUMemory || !classChanged {
			return false, nil
		}
	}

	// A className change must not read a snapshot of the previous class.
	useInstance := features.ImmutableClasses &&
		vm.Spec.Class != nil && vm.Spec.Class.Name != ""
	if oldVM != nil &&
		vm.Spec.ClassName != oldVM.Spec.ClassName &&
		apiequality.Semantic.DeepEqual(vm.Spec.Class, oldVM.Spec.Class) {

		useInstance = false
	}

	var classSpec vmopv1.VirtualMachineClassSpec
	if useInstance {
		var instance vmopv1.VirtualMachineClassInstance
		key := ctrlclient.ObjectKey{
			Namespace: vm.Namespace,
			Name:      vm.Spec.Class.Name,
		}
		if err := c.Get(ctx, key, &instance); err != nil {
			return false, fmt.Errorf("resolve class instance %s: %w", key, err)
		}
		classSpec = instance.Spec.VirtualMachineClassSpec
	} else {
		var class vmopv1.VirtualMachineClass
		key := ctrlclient.ObjectKey{
			Namespace: vm.Namespace,
			Name:      vm.Spec.ClassName,
		}
		if err := c.Get(ctx, key, &class); err != nil {
			// Existing provisioning flows admit the VM before its class is
			// copied into the namespace. Reconciliation resolves it then.
			if apierrors.IsNotFound(err) {
				return false, nil
			}
			return false, fmt.Errorf("resolve class %s: %w", key, err)
		}
		classSpec = class.Spec
	}

	effective, err := vmopv1util.EffectiveClassComputeSpec(&classSpec)
	if err != nil {
		return false, fmt.Errorf(
			"resolve compute defaults for class %s: %w", vm.Spec.ClassName, err)
	}

	return vmopv1util.ApplyClassComputeDefaults(vm, effective, oldVM != nil), nil
}
