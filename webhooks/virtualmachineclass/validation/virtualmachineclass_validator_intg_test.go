// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	ctrlutil "sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func intgTests() {
	Describe(
		"Create",
		Label(
			testlabels.Create,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		intgTestsValidateCreate,
	)
	Describe(
		"Update",
		Label(
			testlabels.Update,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		intgTestsValidateUpdate,
	)
	Describe(
		"Delete",
		Label(
			testlabels.Delete,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		intgTestsValidateDelete,
	)
}

type intgValidatingWebhookContext struct {
	builder.IntegrationTestContext
	vmClass *vmopv1.VirtualMachineClass
}

func newIntgValidatingWebhookContext() *intgValidatingWebhookContext {
	ctx := &intgValidatingWebhookContext{
		IntegrationTestContext: *suite.NewIntegrationTestContext(),
	}

	ctx.vmClass = builder.DummyVirtualMachineClassGenName()
	ctx.vmClass.Namespace = ctx.Namespace

	return ctx
}

func intgTestsValidateCreate() {
	var (
		ctx *intgValidatingWebhookContext
	)

	validateCreate := func(expectedAllowed bool, expectedReason string, expectedErr error) {
		vmClass := ctx.vmClass.DeepCopy()

		if !expectedAllowed {
			vmClass.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("2Gi"))}
			vmClass.Spec.Resources.Limits.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("1Gi"))}
		}

		err := ctx.Client.Create(ctx, vmClass)
		if expectedAllowed {
			Expect(err).ToNot(HaveOccurred())
		} else {
			Expect(err).To(HaveOccurred())
		}
		if expectedReason != "" {
			Expect(err.Error()).To(ContainSubstring(expectedReason))
		}
	}

	validateSchema := func(mutator func(*vmopv1.VirtualMachineClass), expectFailure bool) {
		vmClass := ctx.vmClass.DeepCopy()
		mutator(vmClass)
		err := ctx.Client.Create(ctx, vmClass)
		if expectFailure {
			Expect(err).To(HaveOccurred())
		} else {
			Expect(err).ToNot(HaveOccurred())
		}
	}

	BeforeEach(func() {
		ctx = newIntgValidatingWebhookContext()
	})
	AfterEach(func() {
		ctx = nil
	})

	// The v1alpha6 schema rejects a request default above its limit default
	// before the webhook runs; the webhook check covers writes through older
	// API versions and is unit tested.
	DescribeTable("create table", validateCreate,
		Entry("should work", true, "", nil),
		Entry("should not work for invalid", false, "the memory request default must not exceed the memory limit default", nil),
	)

	DescribeTable("class policy schema", validateSchema,
		Entry("accepts numeric and string quantities", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.ResourceQuantityRange{
				Min: ptr.To(resource.MustParse("1")), Max: ptr.To(resource.MustParse("4")), Default: ptr.To(resource.MustParse("2")),
			}
			class.Spec.Memory = &vmopv1.ResourceQuantityRange{
				Min: ptr.To(resource.MustParse("1Gi")), Max: ptr.To(resource.MustParse("8Gi")), Default: ptr.To(resource.MustParse("4Gi")),
			}
		}, false),
		Entry("rejects bound without default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.ResourceQuantityRange{Min: ptr.To(resource.MustParse("1"))}
		}, true),
		Entry("rejects default below minimum", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.ResourceQuantityRange{
				Min: ptr.To(resource.MustParse("4")), Default: ptr.To(resource.MustParse("2")),
			}
		}, true),
		Entry("rejects default above maximum", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.ResourceQuantityRange{
				Max: ptr.To(resource.MustParse("4")), Default: ptr.To(resource.MustParse("8")),
			}
		}, true),
		Entry("rejects fractional CPU size defaults", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("1500m"))}
		}, true),
		Entry("rejects CPU size defaults above int32", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("2147483648"))}
		}, true),
		Entry("rejects a zero CPU size", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("0"))}
		}, true),
		Entry("rejects a zero CPU size min", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.ResourceQuantityRange{
				Min: ptr.To(resource.MustParse("0")), Default: ptr.To(resource.MustParse("2")),
			}
		}, true),
		Entry("rejects a zero memory size", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("0"))}
		}, true),
		Entry("accepts a memory size of exactly 4Mi", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("4Mi"))}
			class.Spec.Resources.Requests.Memory = nil
			class.Spec.Resources.Limits.Memory = nil
		}, false),
		Entry("rejects a memory size below 4Mi", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("2Mi"))}
		}, true),
		Entry("rejects a memory size that is not a multiple of 4Mi", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("4097Mi"))}
		}, true),
		Entry("rejects a memory size max that is not a multiple of 4Mi", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Memory = &vmopv1.ResourceQuantityRange{
				Min: ptr.To(resource.MustParse("4Gi")), Max: ptr.To(resource.MustParse("8G")), Default: ptr.To(resource.MustParse("4Gi")),
			}
		}, true),
		Entry("rejects a negative memory size min", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Memory = &vmopv1.ResourceQuantityRange{
				Min: ptr.To(resource.MustParse("-1Gi")), Default: ptr.To(resource.MustParse("2Gi")),
			}
		}, true),
	)

	quantityRange := func(minimum, maximum, def string) *vmopv1.ResourceQuantityRange {
		r := &vmopv1.ResourceQuantityRange{}
		for _, b := range []struct {
			value string
			field **resource.Quantity
		}{{minimum, &r.Min}, {maximum, &r.Max}, {def, &r.Default}} {
			if b.value != "" {
				*b.field = ptr.To(resource.MustParse(b.value))
			}
		}
		return r
	}

	// An empty wantErr means the class is admitted.
	validateAllocation := func(mutator func(*vmopv1.VirtualMachineClass), wantErr string) {
		vmClass := ctx.vmClass.DeepCopy()
		mutator(vmClass)
		err := ctx.Client.Create(ctx, vmClass)
		if wantErr == "" {
			Expect(err).ToNot(HaveOccurred())
		} else {
			Expect(err).To(MatchError(ContainSubstring(wantErr)))
		}
	}

	DescribeTable("class requests and limits schema", validateAllocation,
		Entry("accepts an unset limit", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Limits.CPU = nil
		}, ""),
		Entry("accepts a limit with no default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Limits.CPU = &vmopv1.ResourceQuantityRange{}
		}, ""),
		Entry("accepts a limit with no max", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPU = quantityRange("", "", "1")
			class.Spec.Resources.Limits.CPU = quantityRange("2", "", "4")
		}, ""),
		Entry("accepts a bounded limit", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Limits.Memory = quantityRange("4Gi", "16Gi", "8Gi")
		}, ""),
		Entry("accepts an unset request", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPU = nil
			class.Spec.Resources.Requests.Memory = nil
		}, ""),
		Entry("accepts a zero request min with a non-zero default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPU = quantityRange("0", "2", "1")
		}, ""),
		Entry("rejects a zero CPU request default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPU = quantityRange("0", "2", "0")
		}, "a request default must be greater than 0"),
		Entry("rejects a zero memory request default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.Memory = quantityRange("", "", "0")
		}, "a request default must be greater than 0"),
		Entry("accepts a request default equal to the limit default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPU = quantityRange("", "", "2")
			class.Spec.Resources.Limits.CPU = quantityRange("", "", "2")
		}, ""),
		Entry("accepts a request default with an unlimited limit", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPU = quantityRange("", "", "8")
			class.Spec.Resources.Limits.CPU = &vmopv1.ResourceQuantityRange{}
		}, ""),
		Entry("rejects a zero limit", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPU = nil
			class.Spec.Resources.Limits.CPU = quantityRange("", "", "0")
		}, "limits must be greater than 0"),
		Entry("rejects a zero limit min", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Limits.CPU = quantityRange("0", "4", "4")
		}, "limits must be greater than 0"),
		Entry("rejects a -1 CPU limit", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPU = nil
			class.Spec.Resources.Limits.CPU = quantityRange("", "", "-1")
		}, "limits must be greater than 0"),
		Entry("rejects a fixed -1 memory limit", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.Memory = nil
			class.Spec.Resources.Limits.Memory = quantityRange("-1", "-1", "-1")
		}, "limits must be greater than 0"),
		Entry("rejects a fractional negative memory limit bound", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Limits.Memory = quantityRange("-500m", "", "8Gi")
		}, "limits must be greater than 0"),
		Entry("rejects a negative CPU request", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPU = quantityRange("", "", "-1")
		}, "requests must not be negative"),
		Entry("rejects a negative memory request bound", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.Memory = quantityRange("-1Gi", "", "2Gi")
		}, "requests must not be negative"),
		Entry("rejects a CPU request default above the CPU limit default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPU = quantityRange("", "", "3")
			class.Spec.Resources.Limits.CPU = quantityRange("", "", "2")
		}, "the CPU request default must not exceed the CPU limit default"),
		Entry("rejects a memory request default above the memory limit default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.Memory = quantityRange("", "", "8Gi")
			class.Spec.Resources.Limits.Memory = quantityRange("", "", "4Gi")
		}, "the memory request default must not exceed the memory limit default"),
	)
}

func intgTestsValidateUpdate() {
	var (
		ctx *intgValidatingWebhookContext
	)

	BeforeEach(func() {
		ctx = newIntgValidatingWebhookContext()
	})
	AfterEach(func() {
		ctx = nil
	})

	DescribeTable("zone governance schema", func(specJSON string, invalid bool) {
		// Check both create and update so narrowing availability cannot bypass CEL.
		candidate := ctx.vmClass.DeepCopy()
		Expect(json.Unmarshal([]byte(specJSON), &candidate.Spec)).To(Succeed())
		err := ctx.Client.Create(ctx, candidate)
		if invalid {
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "%v", err)
		} else {
			Expect(err).NotTo(HaveOccurred())
		}
		original := ctx.vmClass.DeepCopy()
		Expect(ctx.Client.Create(ctx, original)).To(Succeed())
		original.Spec = candidate.Spec
		err = ctx.Client.Update(ctx, original)
		if invalid {
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "%v", err)
		} else {
			Expect(err).NotTo(HaveOccurred())
		}
	},
		Entry("no governance", `{}`, false),
		Entry("governance inherits all zones", `{"governs":{}}`, false),
		Entry("governance inherits empty availability", `{"zones":[],"governs":{}}`, false),
		Entry("governance inherits explicit availability", `{"zones":["a"],"governs":{}}`, false),
		Entry("unrestricted availability permits explicit governance", `{"governs":{"zones":["a"]}}`, false),
		Entry("empty governance with unrestricted availability", `{"governs":{"zones":[]}}`, false),
		Entry("both empty", `{"zones":[],"governs":{"zones":[]}}`, false),
		Entry("empty governance within explicit availability", `{"zones":["a"],"governs":{"zones":[]}}`, false),
		Entry("subset", `{"zones":["a","b"],"governs":{"zones":["b"]}}`, false),
		Entry("equal sets in different order", `{"zones":["a","b"],"governs":{"zones":["b","a"]}}`, false),
		Entry("outside availability", `{"zones":["a"],"governs":{"zones":["b"]}}`, true),
		Entry("outside empty availability", `{"zones":[],"governs":{"zones":["a"]}}`, true),
		Entry("duplicate availability", `{"zones":["a","a"]}`, true),
		Entry("duplicate governing zones", `{"governs":{"zones":["a","a"]}}`, true),
		Entry("empty zone name", `{"zones":[""]}`, true),
		Entry("empty governing zone name", `{"governs":{"zones":[""]}}`, true),
		Entry("invalid zone name", `{"zones":["Zone_A"]}`, true),
		Entry("invalid governing zone name", `{"governs":{"zones":["-a"]}}`, true),
		Entry("DNS subdomain zone name", `{"zones":["zone-a.example"]}`, false),
		Entry("allow existing violations", `{"governs":{"enforcement":"Deny","existingVMs":"AllowOnViolation"}}`, false),
		Entry("deny power-on", `{"governs":{"existingVMs":"DenyPowerOn"}}`, false),
		Entry("invalid enforcement", `{"governs":{"enforcement":"Allow"}}`, true),
		Entry("invalid existing-VM policy", `{"governs":{"existingVMs":"PowerOff"}}`, true),
	)

	It("preserves all zone states through CreateOrUpdate and storage", func() {
		class := ctx.vmClass.DeepCopy()
		Expect(ctx.Client.Create(ctx, class)).To(Succeed())
		key := ctrlclient.ObjectKeyFromObject(class)
		for _, zones := range []*[]string{nil, ptr.To([]string{}), ptr.To([]string{"a", "b"}), nil} {
			_, err := ctrlutil.CreateOrUpdate(ctx, ctx.Client, class, func() error {
				class.Spec.Zones = zones
				class.Spec.Governs = &vmopv1.VirtualMachineClassGovernance{Zones: zones}
				return nil
			})
			Expect(err).NotTo(HaveOccurred())
			stored := &vmopv1.VirtualMachineClass{}
			Expect(ctx.Client.Get(ctx, key, stored)).To(Succeed())
			Expect(stored.Spec.Zones).To(Equal(zones))
			Expect(stored.Spec.Governs).NotTo(BeNil())
			Expect(stored.Spec.Governs.Zones).To(Equal(zones))
			// The schema foundation must not install webhook defaults early.
			Expect(stored.Spec.Governs.Enforcement).To(BeEmpty())
		}
	})

	It("clears governance and keeps unset governing zones through CreateOrUpdate and storage", func() {
		class := ctx.vmClass.DeepCopy()
		Expect(ctx.Client.Create(ctx, class)).To(Succeed())
		key := ctrlclient.ObjectKeyFromObject(class)
		update := func(zones *[]string, governs *vmopv1.VirtualMachineClassGovernance) *vmopv1.VirtualMachineClass {
			_, err := ctrlutil.CreateOrUpdate(ctx, ctx.Client, class, func() error {
				class.Spec.Zones = zones
				class.Spec.Governs = governs
				return nil
			})
			Expect(err).NotTo(HaveOccurred())
			stored := &vmopv1.VirtualMachineClass{}
			Expect(ctx.Client.Get(ctx, key, stored)).To(Succeed())
			return stored
		}

		// Governance is set, then removed.
		stored := update(nil, &vmopv1.VirtualMachineClassGovernance{
			Zones:       ptr.To([]string{"a"}),
			ExistingVMs: vmopv1.VirtualMachineClassExistingVMsDenyPowerOn,
		})
		Expect(stored.Spec.Governs).NotTo(BeNil())
		stored = update(nil, nil)
		Expect(stored.Spec.Governs).To(BeNil())

		// Governance with governs.zones omitted inherits a set spec.zones; the
		// omission must be stored as omitted, not as an empty list.
		stored = update(ptr.To([]string{"a", "b"}), &vmopv1.VirtualMachineClassGovernance{
			ExistingVMs: vmopv1.VirtualMachineClassExistingVMsAllowOnViolation,
		})
		Expect(stored.Spec.Zones).To(Equal(ptr.To([]string{"a", "b"})))
		Expect(stored.Spec.Governs).NotTo(BeNil())
		Expect(stored.Spec.Governs.Zones).To(BeNil())
	})
}

func intgTestsValidateDelete() {
	var (
		err error
		ctx *intgValidatingWebhookContext
	)

	BeforeEach(func() {
		ctx = newIntgValidatingWebhookContext()
		err = ctx.Client.Create(ctx, ctx.vmClass)
		Expect(err).ToNot(HaveOccurred())
	})
	JustBeforeEach(func() {
		err = ctx.Client.Delete(suite, ctx.vmClass)
	})
	AfterEach(func() {
		err = nil
		ctx = nil
	})

	When("delete is performed", func() {
		It("should allow the request", func() {
			Expect(ctx.Namespace).ToNot(BeNil())
			Expect(err).ToNot(HaveOccurred())
		})
	})
}
