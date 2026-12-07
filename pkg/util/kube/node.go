// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
)

// ESXHostMoIDNodeAnnotationKey is the annotation a Supervisor Node object
// carries naming the managed object ID of the ESXi host it corresponds to.
const ESXHostMoIDNodeAnnotationKey = "vmware-system-esxi-node-moid"

// GetNodeNameForESXHostMoID returns the name of the Supervisor Node that
// corresponds to the ESXi host with the given managed object ID. The name it
// returns is the Node's Kubernetes name rather than one derived from vCenter,
// which matters because CSI matches a PVC's selected node against
// kubernetes.io/hostname.
func GetNodeNameForESXHostMoID(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	hostMoID string) (string, error) {

	var nodes corev1.NodeList
	if err := k8sClient.List(ctx, &nodes); err != nil {
		return "", fmt.Errorf("failed to list Nodes: %w", err)
	}

	for i := range nodes.Items {
		if nodes.Items[i].Annotations[ESXHostMoIDNodeAnnotationKey] == hostMoID {
			return nodes.Items[i].Name, nil
		}
	}

	return "", fmt.Errorf(
		"no Node has the %q annotation with value %q",
		ESXHostMoIDNodeAnnotationKey, hostMoID)
}
