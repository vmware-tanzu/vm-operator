// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("CPU Frequency", func() {
	var (
		testConfig builder.VCSimTestConfig
		ctx        *builder.TestContextForVCSim
		vmProvider providers.VirtualMachineProviderInterface
	)

	BeforeEach(func() {
		testConfig = builder.VCSimTestConfig{}
	})

	JustBeforeEach(func() {
		ctx = suite.NewTestContextForVCSim(testConfig)
		vmProvider = vsphere.NewVSphereVMProviderFromClient(ctx, ctx.Client, ctx.Recorder)
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
		vmProvider = nil
	})

	Context("ComputeCPUMinFrequency", func() {
		It("returns success", func() {
			Expect(vmProvider.ComputeCPUMinFrequency(ctx)).To(Succeed())
		})

		It("computes the frequency when nothing is cached", func() {
			vmopv1.SetClassCPUHostFrequencyMHz(0)
			DeferCleanup(vmopv1.SetClassCPUHostFrequencyMHz, uint64(0))

			Expect(vmProvider.ComputeCPUMinFrequency(ctx)).To(Succeed())
			Expect(vmopv1.LegacyClassCPUAllocation(resource.MustParse("1"))).ToNot(BeNil())
		})

		It("does not walk vCenter again once the frequency is cached", func() {
			DeferCleanup(vmopv1.SetClassCPUHostFrequencyMHz, uint64(0))

			Expect(vmProvider.ComputeCPUMinFrequency(ctx)).To(Succeed())

			// A recompute would set this again, so clearing it shows whether
			// the second call walked vCenter.
			vmopv1.SetClassCPUHostFrequencyMHz(0)
			Expect(vmProvider.ComputeCPUMinFrequency(ctx)).To(Succeed())
			Expect(vmopv1.LegacyClassCPUAllocation(resource.MustParse("1"))).To(BeNil())
		})

		It("sets the host frequency that the legacy class CPU conversion uses", func() {
			vmopv1.SetClassCPUHostFrequencyMHz(0)
			DeferCleanup(vmopv1.SetClassCPUHostFrequencyMHz, uint64(0))
			Expect(vmopv1.LegacyClassCPUAllocation(resource.MustParse("1"))).To(BeNil())

			Expect(vmProvider.ComputeCPUMinFrequency(ctx)).To(Succeed())
			Expect(vmopv1.LegacyClassCPUAllocation(resource.MustParse("1"))).ToNot(BeNil())
		})
	})
})
