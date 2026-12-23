// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation/field"

	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"

	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
)

// validateParentClassRefsCycle rejects a class whose parent chain leads back
// to the class itself. The system namespace is the namespace the webhook runs
// in. See vmopv1util.FindParentCycle for how the chain is walked.
func validateParentClassRefsCycle(
	ctx *pkgctx.WebhookRequestContext,
	c client.Client,
	vmClass *vmopv1.VirtualMachineClass) (field.ErrorList, error) {

	chain, err := vmopv1util.FindParentCycle(ctx, c, ctx.Namespace, vmClass)
	if err != nil || len(chain) == 0 {
		return nil, err
	}

	// chain[1] is the entry the cycle starts from; report it there.
	var (
		path = field.NewPath("spec", "parentClassRefs")
		idx  int
	)
	for i, ref := range vmClass.Spec.ParentClassRefs {
		if ref.Name == chain[1] {
			idx = i
			break
		}
	}

	return field.ErrorList{field.Invalid(
		path.Index(idx).Child("name"), chain[1],
		fmt.Sprintf("creates a cycle: %s", strings.Join(chain, " -> ")))}, nil
}
