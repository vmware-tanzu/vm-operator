// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package wcp

import (
	"context"
	"os"
	"strings"

	. "github.com/onsi/gomega"

	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/testbed"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
)

const (
	// BackendEnvVar selects the WorkloadManagementAPI implementation. The
	// default, "vapi", uses VAPI for every operation that has a VAPI
	// implementation and falls back to DCLI over SSH for the rest. Set it to
	// "dcli" to force DCLI for everything, which is handy against builds where
	// an API is not yet exposed over REST.
	BackendEnvVar = "E2E_WCP_BACKEND"

	backendDCLI = "dcli"
	backendVAPI = "vapi"
)

// NewWCPAPIClient returns a WorkloadManagementAPI for the vCenter.
//
// Unless E2E_WCP_BACKEND=dcli, operations with a VAPI implementation use it and
// the SSH connection needed by the remaining DCLI operations is only
// established when the first of those is called.
func NewWCPAPIClient(vCenterHostname string, username, password, sshUsername, sshPassword string) (WorkloadManagementAPI, error) {
	dcliClient := newLazyWcpDcliClient(vCenterHostname, username, password, sshUsername, sshPassword)

	if strings.EqualFold(os.Getenv(BackendEnvVar), backendDCLI) {
		// Preserve the eager connection (and its error) of the DCLI backend.
		if _, err := dcliClient.getRunner(); err != nil {
			return nil, err
		}

		return dcliClient, nil
	}

	return newWcpVCClient(vCenterHostname, username, password, dcliClient)
}

// NewWCPAPIClientFromKubeconfigFile uses a kubeconfig file pointed at a supervisor
// cluster context with an administrator user to return a WCP client that
// points at the VC corresponding to that supervisor cluster.
func NewWCPAPIClientFromKubeconfigFile(ctx context.Context, kubeconfig string) WorkloadManagementAPI {
	vCenterHostname := vcenter.GetVCPNIDFromKubeconfigFile(ctx, kubeconfig)
	Expect(vCenterHostname).NotTo(BeEmpty(), "Unable to determine VC PNID")

	wcpClient, err := NewWCPAPIClient(vCenterHostname, testbed.AdminUsername, testbed.AdminPassword,
		testbed.RootUsername, testbed.RootPassword)
	Expect(err).NotTo(HaveOccurred())

	return wcpClient
}
