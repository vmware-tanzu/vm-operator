// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmopv1

import (
	"context"
	"fmt"

	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

const (
	// VirtualMachineImageStatusNameField is the selectable field for
	// VirtualMachineImage.Status.Name.
	VirtualMachineImageStatusNameField = "status.name"

	// VirtualMachineImageProviderItemIDField is the selectable field for
	// VirtualMachineImage.Status.ProviderItemID.
	VirtualMachineImageProviderItemIDField = "status.providerItemID"
)

// ListVirtualMachineImagesByField returns the VirtualMachineImage resources in
// the namespace whose field is equal to value. The field must be one of the
// selectable fields on the VirtualMachineImage CRD.
//
// VirtualMachineImage resources are not cached, so the API server filters the
// list with a field selector. Field selectors on custom resources require
// Kubernetes 1.31 or later.
func ListVirtualMachineImagesByField(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	namespace, field, value string) ([]vmopv1.VirtualMachineImage, error) {

	switch field {
	case VirtualMachineImageStatusNameField,
		VirtualMachineImageProviderItemIDField:
	default:
		return nil, fmt.Errorf(
			"unsupported VirtualMachineImage selectable field %q", field)
	}

	var list vmopv1.VirtualMachineImageList
	if err := k8sClient.List(
		ctx,
		&list,
		ctrlclient.InNamespace(namespace),
		ctrlclient.MatchingFields{field: value}); err != nil {

		return nil, fmt.Errorf(
			"failed to list VirtualMachineImages in namespace %q by %s=%q: %w",
			namespace, field, value, err)
	}
	return list.Items, nil
}
