// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmopv1

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// FindParentCycle reports whether the parent chain of vmClass leads back to
// vmClass. When it does, the result is the chain of class names, from vmClass
// back to vmClass, for example [a b c a]. Otherwise the result is nil.
//
// Parents are always resolved in systemNS. A class in another namespace is a
// copy, and no class refers to a copy, so such a class is never in a cycle.
//
// A parent that does not exist ends the walk without an error: it is not a
// cycle, and a missing parent is handled where the class is used. So does a
// class that is part of a cycle that does not include vmClass.
//
// Reads go through c, which may be a cached client, so a cycle that two
// concurrent writes complete together can be missed; the controller finds it
// on a later reconcile.
func FindParentCycle(
	ctx context.Context,
	c ctrlclient.Reader,
	systemNS string,
	vmClass *vmopv1.VirtualMachineClass) ([]string, error) {

	if systemNS == "" || vmClass.Namespace != systemNS {
		return nil, nil
	}

	// Follow every entry, so a class is checked even before the cap of one
	// entry is enforced. The classes after the first hop follow their first
	// entry.
	for _, ref := range vmClass.Spec.ParentClassRefs {
		var (
			chain = []string{vmClass.Name}
			seen  = map[string]struct{}{vmClass.Name: {}}
			name  = ref.Name
		)

		for name != "" {
			chain = append(chain, name)
			if _, ok := seen[name]; ok {
				if name == vmClass.Name {
					return chain, nil
				}
				break
			}
			seen[name] = struct{}{}

			parent := &vmopv1.VirtualMachineClass{}
			if err := c.Get(ctx, ctrlclient.ObjectKey{
				Namespace: systemNS,
				Name:      name,
			}, parent); err != nil {
				if apierrors.IsNotFound(err) {
					break
				}
				return nil, fmt.Errorf(
					"failed to get parent class %s/%s: %w",
					systemNS, name, err)
			}

			name = ""
			if len(parent.Spec.ParentClassRefs) > 0 {
				name = parent.Spec.ParentClassRefs[0].Name
			}
		}
	}

	return nil, nil
}
