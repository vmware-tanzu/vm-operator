// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"

	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func unitTests() {
	Describe(
		"Create",
		Label(
			testlabels.Create,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		unitTestsValidateCreate,
	)
	Describe(
		"Update",
		Label(
			testlabels.Update,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		unitTestsValidateUpdate,
	)
	Describe(
		"Delete",
		Label(
			testlabels.Delete,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		unitTestsValidateDelete,
	)
}

type unitValidatingWebhookContext struct {
	builder.UnitTestContextForValidatingWebhook
	vmClass    *vmopv1.VirtualMachineClass
	oldVMClass *vmopv1.VirtualMachineClass
}

func newUnitTestContextForValidatingWebhook(isUpdate bool) *unitValidatingWebhookContext {
	vmClass := builder.DummyVirtualMachineClassGenName()
	obj, err := builder.ToUnstructured(vmClass)
	Expect(err).ToNot(HaveOccurred())

	var oldVMClass *vmopv1.VirtualMachineClass
	var oldObj *unstructured.Unstructured

	if isUpdate {
		oldVMClass = vmClass.DeepCopy()
		oldObj, err = builder.ToUnstructured(oldVMClass)
		Expect(err).ToNot(HaveOccurred())
	}

	return &unitValidatingWebhookContext{
		UnitTestContextForValidatingWebhook: *suite.NewUnitTestContextForValidatingWebhook(obj, oldObj),
		vmClass:                             vmClass,
		oldVMClass:                          oldVMClass,
	}
}

func unitTestsValidateCreate() {
	var (
		ctx *unitValidatingWebhookContext
	)

	type createArgs struct {
		invalidCPURequest    bool
		invalidMemoryRequest bool
		noCPULimit           bool
		noMemoryLimit        bool
	}

	validateCreate := func(args createArgs, expectedAllowed bool, expectedReason string, expectedErr error) {
		var err error

		if args.invalidCPURequest {
			ctx.vmClass.Spec.Resources.Requests.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("2Gi"))}
			ctx.vmClass.Spec.Resources.Limits.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("1Gi"))}
		}
		if args.invalidMemoryRequest {
			ctx.vmClass.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("2Gi"))}
			ctx.vmClass.Spec.Resources.Limits.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("1Gi"))}
		}
		if args.noCPULimit {
			ctx.vmClass.Spec.Resources.Limits.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("0"))}
		}
		if args.noMemoryLimit {
			ctx.vmClass.Spec.Resources.Limits.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("0"))}
		}

		ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vmClass)
		Expect(err).ToNot(HaveOccurred())

		response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
		Expect(response.Allowed).To(Equal(expectedAllowed))
		if expectedReason != "" {
			Expect(string(response.Result.Reason)).To(Equal(expectedReason))
		}
		if expectedErr != nil {
			Expect(response.Result.Message).To(Equal(expectedErr.Error()))
		}
	}

	BeforeEach(func() {
		ctx = newUnitTestContextForValidatingWebhook(false)
	})
	AfterEach(func() {
		ctx = nil
	})

	reqPath := field.NewPath("spec", "resources", "requests")
	invalidCPUField := field.Invalid(reqPath.Child("cpu"), "2Gi", "CPU request must not be larger than the CPU limit")
	invalidMemField := field.Invalid(reqPath.Child("memory"), "2Gi", "memory request must not be larger than the memory limit")
	DescribeTable("create table", validateCreate,
		Entry("should allow valid", createArgs{}, true, nil, nil),
		Entry("should allow no cpu limit", createArgs{noCPULimit: true}, true, nil, nil),
		Entry("should allow no memory limit", createArgs{noMemoryLimit: true}, true, nil, nil),
		Entry("should deny invalid cpu request", createArgs{invalidCPURequest: true}, false, invalidCPUField.Error(), nil),
		Entry("should deny invalid memory request", createArgs{invalidMemoryRequest: true}, false, invalidMemField.Error(), nil),
	)

	// The older API versions skip the v1alpha6 schema, so the webhook checks
	// the converted object.
	DescribeTable("zones and governance", append([]any{func(mutate func(*vmopv1.VirtualMachineClassSpec), expectedErr string) {
		mutate(&ctx.vmClass.Spec)
		var err error
		ctx.WebhookRequestContext.Obj, err = toUnstructuredJSON(ctx.vmClass)
		Expect(err).ToNot(HaveOccurred())
		response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
		if expectedErr == "" {
			Expect(response.Allowed).To(BeTrue(), "%v", response.Result)
		} else {
			Expect(response.Allowed).To(BeFalse())
			Expect(string(response.Result.Reason)).To(ContainSubstring(expectedErr))
		}
	}}, zoneEntries()...)...)
}

// toUnstructuredJSON converts through JSON, as an admission request does, so an
// explicitly empty list is kept; the default converter drops it.
func toUnstructuredJSON(obj any) (*unstructured.Unstructured, error) {
	data, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{}
	if err := json.Unmarshal(data, &u.Object); err != nil {
		return nil, err
	}
	return u, nil
}

func zoneEntries() []any {
	zones := func(z ...string) *[]string {
		z = append([]string{}, z...)
		return &z
	}
	return []any{
		Entry("unset zones and governance", func(*vmopv1.VirtualMachineClassSpec) {}, ""),
		Entry("unset zones with governing zones", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Governs = &vmopv1.VirtualMachineClassGovernance{Zones: zones("a")}
		}, ""),
		Entry("governing zones are a subset", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Zones = zones("a", "b")
			s.Governs = &vmopv1.VirtualMachineClassGovernance{Zones: zones("b")}
		}, ""),
		Entry("empty governing zones within empty zones", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Zones = zones()
			s.Governs = &vmopv1.VirtualMachineClassGovernance{Zones: zones()}
		}, ""),
		Entry("governing zones outside zones", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Zones = zones("a")
			s.Governs = &vmopv1.VirtualMachineClassGovernance{Zones: zones("a", "b")}
		}, "governs.zones must be a subset of zones"),
		Entry("governing zones outside empty zones", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Zones = zones()
			s.Governs = &vmopv1.VirtualMachineClassGovernance{Zones: zones("a")}
		}, "governs.zones must be a subset of zones"),
		Entry("duplicate zones", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Zones = zones("a", "a")
		}, "Duplicate value"),
		Entry("duplicate governing zones", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Governs = &vmopv1.VirtualMachineClassGovernance{Zones: zones("a", "a")}
		}, "Duplicate value"),
		Entry("empty zone name", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Zones = zones("")
		}, "spec.zones[0]"),
		Entry("invalid governing zone name", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Governs = &vmopv1.VirtualMachineClassGovernance{Zones: zones("Zone_A")}
		}, "spec.governs.zones[0]"),
		Entry("valid enums", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Governs = &vmopv1.VirtualMachineClassGovernance{
				Enforcement: vmopv1.VirtualMachineClassEnforcementDeny,
				ExistingVMs: vmopv1.VirtualMachineClassExistingVMsDenyPowerOn,
			}
		}, ""),
		Entry("invalid enforcement", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Governs = &vmopv1.VirtualMachineClassGovernance{Enforcement: "Allow"}
		}, "spec.governs.enforcement"),
		Entry("invalid existing VM policy", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Governs = &vmopv1.VirtualMachineClassGovernance{ExistingVMs: "PowerOff"}
		}, "spec.governs.existingVMs"),
	}
}

func unitTestsValidateUpdate() {
	var (
		ctx      *unitValidatingWebhookContext
		response admission.Response
	)

	type updateArgs struct {
		changeHwCPU    bool
		changeHwMemory bool
		changeCPU      bool
		changeMemory   bool

		invalidCPURequest    bool
		invalidMemoryRequest bool
		oldInvalidCPURequest bool
	}

	validateUpdate := func(args updateArgs, expectedAllowed bool, expectedReason string, expectedErr error) {
		var err error

		if args.oldInvalidCPURequest {
			// The stored class already has a CPU request above its limit.
			ctx.oldVMClass.Spec.Resources.Requests.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("2"))}
			ctx.oldVMClass.Spec.Resources.Limits.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("1"))}
			ctx.WebhookRequestContext.OldObj, err = builder.ToUnstructured(ctx.oldVMClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.vmClass.Spec.Resources = *ctx.oldVMClass.Spec.Resources.DeepCopy()
		}
		if args.invalidCPURequest {
			ctx.vmClass.Spec.Resources.Requests.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("2"))}
			ctx.vmClass.Spec.Resources.Limits.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("1"))}
		}
		if args.invalidMemoryRequest {
			ctx.vmClass.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("2Gi"))}
			ctx.vmClass.Spec.Resources.Limits.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("1Gi"))}
		}
		if args.changeHwCPU {
			ctx.vmClass.Spec.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("64"))}
		}
		if args.changeHwMemory {
			ctx.vmClass.Spec.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("5Gi"))}
		}
		if args.changeCPU {
			ctx.vmClass.Spec.Resources.Requests.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("5Gi"))}
			ctx.vmClass.Spec.Resources.Limits.CPU = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("10Gi"))}
		}
		if args.changeMemory {
			ctx.vmClass.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("5Gi"))}
			ctx.vmClass.Spec.Resources.Limits.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("10Gi"))}
		}

		ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vmClass)
		Expect(err).ToNot(HaveOccurred())

		response := ctx.ValidateUpdate(&ctx.WebhookRequestContext)
		Expect(response.Allowed).To(Equal(expectedAllowed))
		if expectedReason != "" {
			Expect(string(response.Result.Reason)).To(Equal(expectedReason))
		}
		if expectedErr != nil {
			Expect(response.Result.Message).To(ContainSubstring(expectedErr.Error()))
		}
	}

	BeforeEach(func() {
		ctx = newUnitTestContextForValidatingWebhook(true)
	})
	AfterEach(func() {
		ctx = nil
	})

	DescribeTable("update VM Class spec", validateUpdate,
		Entry("should allow", updateArgs{}, true, nil, nil),
		Entry("should allow hw cpu change", updateArgs{changeHwCPU: true}, true, nil, nil),
		Entry("should allow hw memory change", updateArgs{changeHwMemory: true}, true, nil, nil),
		Entry("should allow policy cpu change", updateArgs{changeCPU: true}, true, nil, nil),
		Entry("should allow policy memory change", updateArgs{changeMemory: true}, true, nil, nil),
	)

	reqPath := field.NewPath("spec", "resources", "requests")
	invalidCPUField := field.Invalid(reqPath.Child("cpu"), "2", "CPU request must not be larger than the CPU limit")
	invalidMemField := field.Invalid(reqPath.Child("memory"), "2Gi", "memory request must not be larger than the memory limit")
	DescribeTable("update requests and limits", validateUpdate,
		Entry("should deny a CPU request raised above its limit", updateArgs{invalidCPURequest: true}, false, invalidCPUField.Error(), nil),
		Entry("should deny a memory request raised above its limit", updateArgs{invalidMemoryRequest: true}, false, invalidMemField.Error(), nil),
		Entry("should allow an update that leaves an existing invalid request unchanged", updateArgs{oldInvalidCPURequest: true, changeHwMemory: true}, true, nil, nil),
		Entry("should deny an existing invalid request when resources change", updateArgs{oldInvalidCPURequest: true, invalidMemoryRequest: true}, false, nil, nil),
	)

	DescribeTable("update zones and governance", func(mutate func(*vmopv1.VirtualMachineClassSpec), oldBad bool, expectedErr string) {
		if oldBad {
			// The stored class already violates the rules, as one written by an
			// older API version could.
			mutate(&ctx.oldVMClass.Spec)
			var err error
			ctx.WebhookRequestContext.OldObj, err = toUnstructuredJSON(ctx.oldVMClass)
			Expect(err).ToNot(HaveOccurred())
			mutate(&ctx.vmClass.Spec)
			ctx.vmClass.Spec.Description = "changed"
		} else {
			mutate(&ctx.vmClass.Spec)
		}
		var err error
		ctx.WebhookRequestContext.Obj, err = toUnstructuredJSON(ctx.vmClass)
		Expect(err).ToNot(HaveOccurred())
		response := ctx.ValidateUpdate(&ctx.WebhookRequestContext)
		if expectedErr == "" {
			Expect(response.Allowed).To(BeTrue(), "%v", response.Result)
		} else {
			Expect(response.Allowed).To(BeFalse())
			Expect(string(response.Result.Reason)).To(ContainSubstring(expectedErr))
		}
	},
		Entry("allows a valid change", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Zones = &[]string{"a", "b"}
			s.Governs = &vmopv1.VirtualMachineClassGovernance{Zones: &[]string{"a"}}
		}, false, ""),
		Entry("denies governing zones outside zones", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Zones = &[]string{"a"}
			s.Governs = &vmopv1.VirtualMachineClassGovernance{Zones: &[]string{"b"}}
		}, false, "governs.zones must be a subset of zones"),
		Entry("denies duplicate zones", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Zones = &[]string{"a", "a"}
		}, false, "Duplicate value"),
		Entry("denies an invalid enum", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Governs = &vmopv1.VirtualMachineClassGovernance{Enforcement: "Allow"}
		}, false, "spec.governs.enforcement"),
		Entry("allows an unrelated update of a class that already violates the rules", func(s *vmopv1.VirtualMachineClassSpec) {
			s.Zones = &[]string{"a"}
			s.Governs = &vmopv1.VirtualMachineClassGovernance{Zones: &[]string{"b"}}
		}, true, ""),
	)

	When("the update is performed while object deletion", func() {
		JustBeforeEach(func() {
			t := metav1.Now()
			ctx.WebhookRequestContext.Obj.SetDeletionTimestamp(&t)
			response = ctx.ValidateUpdate(&ctx.WebhookRequestContext)
		})

		It("should allow the request", func() {
			Expect(response.Allowed).To(BeTrue())
			Expect(response.Result).ToNot(BeNil())
		})
	})
}

func unitTestsValidateDelete() {
	var (
		ctx      *unitValidatingWebhookContext
		response admission.Response
	)

	BeforeEach(func() {
		ctx = newUnitTestContextForValidatingWebhook(false)
	})
	AfterEach(func() {
		ctx = nil
	})

	When("the delete is performed", func() {
		JustBeforeEach(func() {
			response = ctx.ValidateDelete(&ctx.WebhookRequestContext)
		})

		It("should allow the request", func() {
			Expect(response.Allowed).To(BeTrue())
			Expect(response.Result).ToNot(BeNil())
		})
	})
}
