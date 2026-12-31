// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/test/builder"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachine/validation"
)

// suite is used for unit and integration testing this webhook.
var suite = builder.NewTestSuiteForValidatingWebhookWithContext(
	pkgcfg.NewContext(),
	validation.AddToManager,
	validation.NewValidator,
	"default.validating.virtualmachine.v1alpha6.vmoperator.vmware.com")

func TestWebhook(t *testing.T) {
	pkgcfg.SetContext(suite, func(config *pkgcfg.Config) {
		config.Features.VMSharedDisks = true
		config.Features.WorkloadIPv6 = true
		config.Features.MutableNetworks = true
		config.Features.VMNetworkUnitNumbers = true
		// With this disabled, the first request for a non-VKS VM replaces the
		// running webhook's config with a copy, and the webhook no longer sees
		// features that a test sets on the suite.
		config.Features.WorkloadDomainIsolation = true
		config.BuildVersion = testBuildVersion // Match annotations set in test VMs
	})

	suite.Register(t, "Validation webhook suite", intgTests, unitTests)
}

var _ = BeforeSuite(suite.BeforeSuite)

var _ = AfterSuite(suite.AfterSuite)
