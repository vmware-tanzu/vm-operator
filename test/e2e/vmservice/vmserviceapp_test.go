// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmservicee2e

import (
	"context"

	. "github.com/onsi/ginkgo/v2"

	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmserviceapp"
)

var _ = Describe("Packer vsphere-supervisor builder", Label("packer"), Label("vmserviceapp"), Label("extended-functional"), func() {
	ctx := context.TODO()
	specInputFunc := func() vmserviceapp.SpecInput {
		return vmserviceapp.SpecInput{
			ArtifactFolder:   artifactFolder,
			ClusterProxy:     svClusterProxy,
			Config:           config,
			SkipCleanup:      skipCleanup,
			WCPClient:        wcpClient,
			WCPNamespaceName: wcpNamespaceName,
		}
	}

	// The specs share their setup in a BeforeAll, so they must run in order. ContinueOnFailure keeps a
	// failing spec from skipping the others.
	Context("Packer", Ordered, ContinueOnFailure, func() {
		vmserviceapp.PackerSpec(ctx, specInputFunc)
	})
})
