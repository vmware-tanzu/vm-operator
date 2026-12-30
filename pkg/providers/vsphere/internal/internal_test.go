// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package internal_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/internal"
)

var _ = Describe("SanitizeCustomizationSpec", func() {
	var (
		inCustSpec, outCustSpec vimtypes.CustomizationSpec
	)

	BeforeEach(func() {
		inCustSpec = vimtypes.CustomizationSpec{}
	})

	JustBeforeEach(func() {
		outCustSpec = internal.SanitizeCustomizationSpec(inCustSpec)
	})

	When("CustomizationCloudinitPrep", func() {
		BeforeEach(func() {
			inCustSpec.Identity = &internal.CustomizationCloudinitPrep{
				Metadata: "metadata",
				Userdata: "userdata",
			}
		})

		It("redacts userdata", func() {
			Expect(inCustSpec.Identity).ToNot(BeNil())
			c := inCustSpec.Identity.(*internal.CustomizationCloudinitPrep)
			Expect(c.Metadata).To(Equal("metadata"))
			Expect(c.Userdata).To(Equal("userdata"))

			Expect(outCustSpec.Identity).ToNot(BeNil())
			c = outCustSpec.Identity.(*internal.CustomizationCloudinitPrep)
			Expect(c.Metadata).To(Equal("metadata"))
			Expect(c.Userdata).To(Equal("***"))
		})
	})

	When("CustomizationLinuxPrep", func() {
		BeforeEach(func() {
			inCustSpec.Identity = &vimtypes.CustomizationLinuxPrep{
				Password: &vimtypes.CustomizationPassword{
					Value: "value",
				},
				ScriptText: "value",
			}
		})

		It("redacts fields", func() {
			Expect(inCustSpec.Identity).ToNot(BeNil())
			s := inCustSpec.Identity.(*vimtypes.CustomizationLinuxPrep)
			Expect(s.Password).ToNot(BeNil())
			Expect(s.Password.Value).To(Equal("value"))
			Expect(s.ScriptText).To(Equal("value"))

			Expect(outCustSpec.Identity).ToNot(BeNil())
			s = outCustSpec.Identity.(*vimtypes.CustomizationLinuxPrep)
			Expect(s.Password).ToNot(BeNil())
			Expect(s.Password.Value).To(Equal("***"))
			Expect(s.ScriptText).To(Equal("***"))
		})
	})

	When("CustomizationSysprepText", func() {
		BeforeEach(func() {
			inCustSpec.Identity = &vimtypes.CustomizationSysprepText{
				Value: "value",
			}
		})

		It("redacts value", func() {
			Expect(inCustSpec.Identity).ToNot(BeNil())
			s := inCustSpec.Identity.(*vimtypes.CustomizationSysprepText)
			Expect(s.Value).To(Equal("value"))

			Expect(outCustSpec.Identity).ToNot(BeNil())
			s = outCustSpec.Identity.(*vimtypes.CustomizationSysprepText)
			Expect(s.Value).To(Equal("***"))
		})
	})

	When("CustomizationSysprep", func() {
		BeforeEach(func() {
			inCustSpec.Identity = &vimtypes.CustomizationSysprep{
				GuiUnattended: vimtypes.CustomizationGuiUnattended{
					Password: &vimtypes.CustomizationPassword{
						Value: "value",
					},
					TimeZone: 42,
				},
				UserData: vimtypes.CustomizationUserData{
					ProductId: "key",
				},
				GuiRunOnce: &vimtypes.CustomizationGuiRunOnce{
					CommandList: []string{"cmd1", "cmd2"},
				},
				Identification: vimtypes.CustomizationIdentification{
					DomainAdmin: "admin",
					DomainAdminPassword: &vimtypes.CustomizationPassword{
						Value: "value",
					},
				},
				ScriptText: "value",
			}
		})

		It("redacts fields", func() {
			Expect(inCustSpec.Identity).ToNot(BeNil())
			s := inCustSpec.Identity.(*vimtypes.CustomizationSysprep)
			Expect(s.GuiUnattended.TimeZone).To(BeEquivalentTo(42))
			Expect(s.GuiUnattended.Password).ToNot(BeNil())
			Expect(s.GuiUnattended.Password.Value).To(Equal("value"))
			Expect(s.Identification.DomainAdmin).To(Equal("admin"))
			Expect(s.Identification.DomainAdminPassword).ToNot(BeNil())
			Expect(s.Identification.DomainAdminPassword.Value).To(Equal("value"))
			Expect(s.ScriptText).To(Equal("value"))
			Expect(s.UserData.ProductId).To(Equal("key"))
			Expect(s.GuiRunOnce.CommandList).To(Equal([]string{"cmd1", "cmd2"}))

			Expect(outCustSpec.Identity).ToNot(BeNil())
			s = outCustSpec.Identity.(*vimtypes.CustomizationSysprep)
			Expect(s.GuiUnattended.TimeZone).To(BeEquivalentTo(42))
			Expect(s.GuiUnattended.Password).ToNot(BeNil())
			Expect(s.GuiUnattended.Password.Value).To(Equal("***"))
			Expect(s.Identification.DomainAdmin).To(Equal("admin"))
			Expect(s.Identification.DomainAdminPassword).ToNot(BeNil())
			Expect(s.Identification.DomainAdminPassword.Value).To(Equal("***"))
			Expect(s.ScriptText).To(Equal("***"))
			Expect(s.UserData.ProductId).To(Equal("***"))
			Expect(s.GuiRunOnce.CommandList).To(Equal([]string{"***", "***"}))
		})
	})
})

var _ = Describe("LogSanitized", func() {
	const secret = "s3cr3t"

	var (
		ctx       context.Context
		verbosity int
		logs      []string
		logger    logr.Logger
		sanitized int
	)

	sanitize := func(cs vimtypes.CustomizationSpec) vimtypes.CustomizationSpec {
		sanitized++
		return internal.SanitizeCustomizationSpec(cs)
	}

	spec := func() vimtypes.CustomizationSpec {
		return vimtypes.CustomizationSpec{
			Identity: &vimtypes.CustomizationLinuxPrep{
				ScriptText: secret,
			},
		}
	}

	BeforeEach(func() {
		ctx = pkgcfg.NewContextWithDefaultConfig()
		verbosity = 4
		logs = nil
		sanitized = 0
	})

	JustBeforeEach(func() {
		logger = funcr.New(func(_, args string) {
			logs = append(logs, args)
		}, funcr.Options{Verbosity: verbosity})
	})

	It("should log the sanitized value by default", func() {
		internal.LogSanitized(ctx, logger.V(4), "msg", "key", spec(), sanitize)
		Expect(sanitized).To(Equal(1))
		Expect(logs).To(HaveLen(1))
		Expect(logs[0]).To(ContainSubstring(`"key"`))
		Expect(logs[0]).ToNot(ContainSubstring(secret))
	})

	When("sensitive data logging is enabled", func() {
		BeforeEach(func() {
			ctx = pkgcfg.UpdateContext(ctx, func(c *pkgcfg.Config) {
				c.LogSensitiveData = true
			})
		})

		It("should log the original value without sanitizing", func() {
			internal.LogSanitized(ctx, logger.V(4), "msg", "key", spec(), sanitize)
			Expect(sanitized).To(BeZero())
			Expect(logs).To(HaveLen(1))
			Expect(logs[0]).To(ContainSubstring(secret))
		})
	})

	When("the level is not enabled", func() {
		It("should neither sanitize nor log", func() {
			internal.LogSanitized(ctx, logger.V(5), "msg", "key", spec(), sanitize)
			Expect(sanitized).To(BeZero())
			Expect(logs).To(BeEmpty())
		})
	})
})
