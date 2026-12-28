// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation/field"

	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

// maxParentClassRefs is how many parents a class can have. The class webhook
// enforces it, not the schema, so it can be lifted later without an API
// change: two parents that disagree on a field would need a merge rule.
const maxParentClassRefs = 1

// validateParentClassRefsCount rejects more than one entry in
// spec.parentClassRefs, and any entry while the
// supports_vm_service_classless_vm capability is off.
func validateParentClassRefsCount(
	ctx *pkgctx.WebhookRequestContext,
	vmClass *vmopv1.VirtualMachineClass) field.ErrorList {

	refs := vmClass.Spec.ParentClassRefs
	if len(refs) == 0 {
		return nil
	}

	path := field.NewPath("spec", "parentClassRefs")

	if !pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		return field.ErrorList{field.Forbidden(path,
			"parent classes are not supported until the supports_vm_service_classless_vm capability is enabled")}
	}

	if len(refs) > maxParentClassRefs {
		return field.ErrorList{field.TooMany(path, len(refs), maxParentClassRefs)}
	}

	return nil
}

// validateParentClassConfigSpec rejects a class that has both a parent and a
// configSpec. Only the top class of a chain may set configSpec, and VMs of
// every class in the chain get the top class's. That covers creating a child
// with a configSpec and adding a parent to a class that has one.
func validateParentClassConfigSpec(vmClass *vmopv1.VirtualMachineClass) field.ErrorList {
	if len(vmClass.Spec.ParentClassRefs) == 0 || !isConfigSpecSet(vmClass.Spec.ConfigSpec) {
		return nil
	}

	return field.ErrorList{field.Forbidden(
		field.NewPath("spec", "configSpec"),
		"only the top class of a chain may set configSpec, and this class has a parent")}
}

// isConfigSpecSet reports whether raw holds a configSpec. An absent, null or
// empty object is not one.
func isConfigSpecSet(raw []byte) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 &&
		!bytes.Equal(raw, []byte("null")) &&
		!bytes.Equal(raw, []byte("{}"))
}

// validateParentClassRefsCycle rejects a class whose parent chain leads back
// to the class itself. The system namespace is the namespace the webhook runs
// in. See vmopv1util.ResolveParentClassChain for how the chain is walked.
func validateParentClassRefsCycle(
	ctx *pkgctx.WebhookRequestContext,
	c client.Client,
	vmClass *vmopv1.VirtualMachineClass) (field.ErrorList, error) {

	err := vmopv1util.ResolveParentClassChain(ctx, c, ctx.Namespace, vmClass)

	// A missing parent is not rejected: it is handled where the class is used.
	if err == nil || errors.Is(err, vmopv1util.MissingParentError{}) {
		return nil, nil
	}

	var cycle vmopv1util.ParentCycleError
	if !errors.As(err, &cycle) {
		return nil, err
	}

	// Report the cycle on the entry that leads into it.
	var (
		path = field.NewPath("spec", "parentClassRefs")
		idx  int
	)
	for i, ref := range vmClass.Spec.ParentClassRefs {
		if ref.Name == cycle.Parent {
			idx = i
			break
		}
	}

	return field.ErrorList{field.Invalid(
		path.Index(idx).Child("name"), cycle.Parent,
		"creates a cycle")}, nil
}

// maxReferrersInMessage caps how many referring classes a rejected delete
// names.
const maxReferrersInMessage = 5

// validateNotParentOfClass rejects deleting a class that another class lists
// in spec.parentClassRefs.
//
// Only a class in the system namespace, which is the namespace the webhook runs
// in, is a parent: a child resolves its parent there, also for a copy of the
// child in another namespace. So the referring classes are looked for in every
// namespace, and a copy of the parent elsewhere can be deleted.
//
// There is no finalizer, so nothing has to be cleaned up after an interrupted
// delete, and a namespace delete completes by retrying: the classes nobody
// refers to go first and their parents on a later pass.
func validateNotParentOfClass(
	ctx *pkgctx.WebhookRequestContext,
	c client.Client,
	vmClass *vmopv1.VirtualMachineClass) ([]string, error) {

	if ctx.Namespace == "" || vmClass.Namespace != ctx.Namespace {
		return nil, nil
	}

	var list vmopv1.VirtualMachineClassList
	if err := c.List(ctx, &list); err != nil {
		return nil, fmt.Errorf("failed to list classes: %w", err)
	}

	var referrers []string
	for i := range list.Items {
		child := &list.Items[i]
		for _, ref := range child.Spec.ParentClassRefs {
			if ref.Name == vmClass.Name {
				referrers = append(referrers,
					child.Namespace+"/"+child.Name)
				break
			}
		}
	}

	if len(referrers) == 0 {
		return nil, nil
	}

	sort.Strings(referrers)
	shown, more := referrers, ""
	if len(shown) > maxReferrersInMessage {
		more = fmt.Sprintf(" and %d more", len(shown)-maxReferrersInMessage)
		shown = shown[:maxReferrersInMessage]
	}

	return []string{fmt.Sprintf(
		"class %q is the parent of %s%s; delete or change those classes first",
		vmClass.Name, strings.Join(shown, ", "), more)}, nil
}
