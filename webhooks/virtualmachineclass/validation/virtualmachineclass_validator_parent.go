// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation/field"

	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"

	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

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
