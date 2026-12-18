// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package node_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware-tanzu/vm-operator/controllers/infra/node"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
)

func unitTests() {
	Describe(
		"Enabled",
		Label(testlabels.Controller, testlabels.API),
		func() {
			It("runs when the classless VM capability is disabled", func() {
				ctx := pkgcfg.UpdateContext(pkgcfg.NewContext(), func(config *pkgcfg.Config) {
					config.Features.VMServiceClasslessVM = false
				})
				Expect(node.Enabled(ctx)).To(BeTrue())
			})

			It("does not run when the classless VM capability is enabled", func() {
				ctx := pkgcfg.UpdateContext(pkgcfg.NewContext(), func(config *pkgcfg.Config) {
					config.Features.VMServiceClasslessVM = true
				})
				Expect(node.Enabled(ctx)).To(BeFalse())
			})
		})
}
