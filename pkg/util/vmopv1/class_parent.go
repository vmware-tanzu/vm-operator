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

// ParentCycleError is returned when the parent chain of a class leads back to
// the class.
type ParentCycleError struct {
	// Parent is the name of the class's own parent, the entry in
	// spec.parentClassRefs that leads into the cycle.
	Parent string
}

// Error implements error.
func (e ParentCycleError) Error() string {
	return fmt.Sprintf("parent class %q creates a cycle", e.Parent)
}

// Is reports whether target is a ParentCycleError, whatever its chain, so a
// caller that does not need the chain can use
// errors.Is(err, ParentCycleError{}).
func (ParentCycleError) Is(target error) bool {
	_, ok := target.(ParentCycleError)
	return ok
}

// MissingParentError is returned when a class in the parent chain does not
// exist in the system namespace.
type MissingParentError struct {
	// Name is the name of the parent that was not found.
	Name string

	// Namespace is the system namespace the parent was looked up in.
	Namespace string
}

// Error implements error.
func (e MissingParentError) Error() string {
	return fmt.Sprintf("parent class %q not found in %s", e.Name, e.Namespace)
}

// Is reports whether target is a MissingParentError, whatever its name, so a
// caller that does not need the name can use
// errors.Is(err, MissingParentError{}).
func (MissingParentError) Is(target error) bool {
	_, ok := target.(MissingParentError)
	return ok
}

// ResolveParentClassChain walks the parent chain of vmClass. It returns nil
// when every parent exists and the chain does not lead back to vmClass, a
// ParentCycleError when it does, and a MissingParentError when a parent does
// not exist. When both apply, the cycle is returned. Any other error is a
// failure to read a parent.
//
// Parents are always resolved in systemNS, also for a copy of the class in
// another namespace. No class refers to a copy, so only a class in systemNS can
// be part of a cycle. A class that is part of a cycle that does not include
// vmClass ends the walk without being reported.
//
// A caller decides what each error means: the class webhook accepts a missing
// parent and rejects a cycle, and use of the class fails closed on either.
//
// Reads go through c, which may be a cached client, so a cycle that two
// concurrent writes complete together can be missed; the controller finds it
// on a later reconcile.
func ResolveParentClassChain(
	ctx context.Context,
	c ctrlclient.Reader,
	systemNS string,
	vmClass *vmopv1.VirtualMachineClass) error {

	if systemNS == "" {
		return nil
	}

	var (
		inSystemNS = vmClass.Namespace == systemNS
		missing    *MissingParentError
	)

	// Follow every entry, so a class is checked even before the cap of one
	// entry is enforced. The classes after the first hop follow their first
	// entry.
	for _, ref := range vmClass.Spec.ParentClassRefs {
		var (
			seen = map[string]struct{}{}
			name = ref.Name
		)
		if inSystemNS {
			seen[vmClass.Name] = struct{}{}
		}

		for name != "" {
			if _, ok := seen[name]; ok {
				if inSystemNS && name == vmClass.Name {
					return ParentCycleError{Parent: ref.Name}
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
					if missing == nil {
						missing = &MissingParentError{Name: name, Namespace: systemNS}
					}
					break
				}
				return fmt.Errorf(
					"failed to get parent class %s/%s: %w",
					systemNS, name, err)
			}

			name = ""
			if len(parent.Spec.ParentClassRefs) > 0 {
				name = parent.Spec.ParentClassRefs[0].Name
			}
		}
	}

	if missing != nil {
		return *missing
	}
	return nil
}
