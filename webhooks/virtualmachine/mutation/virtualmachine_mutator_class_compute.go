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
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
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

	// Like the other schema-dependent defaults, wait until the schema upgrade
	// has finished before changing a VM on update.
	if oldVM != nil {
		if err := vmopv1util.IsObjectUpgraded(ctx, vm); err != nil {
			pkglog.FromContextOrDefault(ctx).Info(
				"Skipping class compute defaults", "reason", err.Error())
			return false, nil
		}
	}

	// Only a className change counts as a class change. spec.class is also
	// filled in on updates by ResolveClassAndClassName, for example when a VM
	// created before immutable classes gets its active instance, and that
	// must not re-default a VM that stays on the same class.
	if oldVM != nil &&
		(!features.VMResizeCPUMemory || vm.Spec.ClassName == oldVM.Spec.ClassName) {

		return false, nil
	}

	// A className change must not read a snapshot of the previous class.
	useInstance := features.ImmutableClasses &&
		vm.Spec.Class != nil && vm.Spec.Class.Name != ""
	if oldVM != nil && apiequality.Semantic.DeepEqual(vm.Spec.Class, oldVM.Spec.Class) {
		useInstance = false
	}

	newSpec, err := resolveClassSpec(ctx, c, vm.Namespace, vm.Spec.ClassName, vm.Spec.Class, useInstance)
	if err != nil {
		return false, err
	}
	if newSpec == nil {
		// Existing provisioning flows admit the VM before its class is
		// copied into the namespace. Reconciliation resolves it then.
		return false, nil
	}
	effective, err := vmopv1util.EffectiveClassComputeSpec(newSpec)
	if err != nil {
		return false, fmt.Errorf(
			"resolve compute defaults for class %s: %w", vm.Spec.ClassName, err)
	}

	var oldEffective *vmopv1.VirtualMachineClassSpec
	if oldVM != nil && oldVM.Spec.ClassName != "" {
		oldUseInstance := features.ImmutableClasses &&
			oldVM.Spec.Class != nil && oldVM.Spec.Class.Name != ""
		oldSpec, err := resolveClassSpec(ctx, c, oldVM.Namespace, oldVM.Spec.ClassName, oldVM.Spec.Class, oldUseInstance)
		if err != nil {
			// The previous class only tells class-supplied values from the
			// user's. Without it, values are kept.
			pkglog.FromContextOrDefault(ctx).Info(
				"Skipping previous class compute defaults", "reason", err.Error())
		} else if oldSpec != nil {
			if e, err := vmopv1util.EffectiveClassComputeSpec(oldSpec); err == nil {
				oldEffective = e
			}
		}
	}

	return vmopv1util.ApplyClassComputeDefaults(vm, effective, oldEffective), nil
}

// resolveClassSpec returns the spec of the class instance or the named class.
// It returns nil, without an error, when the class instance or the named class
// does not exist.
func resolveClassSpec(
	ctx *pkgctx.WebhookRequestContext,
	c ctrlclient.Client,
	namespace, className string,
	classRef *common.LocalObjectRef,
	useInstance bool) (*vmopv1.VirtualMachineClassSpec, error) {

	if useInstance {
		var instance vmopv1.VirtualMachineClassInstance
		key := ctrlclient.ObjectKey{Namespace: namespace, Name: classRef.Name}
		if err := c.Get(ctx, key, &instance); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, nil
			}
			// Like ResolveClassAndClassName, fail closed on other errors.
			return nil, fmt.Errorf("resolve class instance %s: %w", key, err)
		}
		return &instance.Spec.VirtualMachineClassSpec, nil
	}

	var class vmopv1.VirtualMachineClass
	key := ctrlclient.ObjectKey{Namespace: namespace, Name: className}
	if err := c.Get(ctx, key, &class); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("resolve class %s: %w", key, err)
	}
	return &class.Spec, nil
}
