// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	"path"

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
		vGPUPatterns         []string
		deniedVGPUPatterns   []string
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

		if len(args.vGPUPatterns)+len(args.deniedVGPUPatterns) > 0 {
			ctx.vmClass.Spec.Hardware.VGPUs = vGPUPolicy(args.vGPUPatterns, args.deniedVGPUPatterns)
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

	vGPUPath := field.NewPath("spec", "hardware", "vGPUs")
	DescribeTable("create vGPU patterns", validateCreate,
		Entry("should allow exact and wildcard patterns",
			createArgs{vGPUPatterns: []string{"nvidia-a100-80c", "nvidia-a100-*", "nvidia-a100-[48]0c", `literal\*`}, deniedVGPUPatterns: []string{"nvidia-a100-10c"}},
			true, nil, nil),
		Entry("should deny a malformed allowed pattern",
			createArgs{vGPUPatterns: []string{"ok", "nvidia-[a100"}},
			false, field.Invalid(vGPUPath.Child("allowed").Index(1).Child("profileName"), "nvidia-[a100", path.ErrBadPattern.Error()).Error(), nil),
		Entry("should deny a malformed denied pattern",
			createArgs{deniedVGPUPatterns: []string{`trailing\`}},
			false, field.Invalid(vGPUPath.Child("denied").Index(0).Child("profileName"), `trailing\`, path.ErrBadPattern.Error()).Error(), nil),
	)
}

func vGPUPolicy(allowed, denied []string) *vmopv1.VGPUDeviceListPolicy {
	policy := &vmopv1.VGPUDeviceListPolicy{}
	for _, pattern := range allowed {
		policy.Allowed = append(policy.Allowed, vmopv1.VGPUDeviceAllowed{
			VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To(pattern)},
		})
	}
	for _, pattern := range denied {
		policy.Denied = append(policy.Denied, vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To(pattern)})
	}
	return policy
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

		oldVGPUPatterns []string
		vGPUPatterns    []string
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
		if len(args.oldVGPUPatterns) > 0 {
			// The stored class already has a malformed pattern.
			ctx.oldVMClass.Spec.Hardware.VGPUs = vGPUPolicy(args.oldVGPUPatterns, nil)
			ctx.WebhookRequestContext.OldObj, err = builder.ToUnstructured(ctx.oldVMClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.vmClass.Spec.Hardware.VGPUs = ctx.oldVMClass.Spec.Hardware.VGPUs.DeepCopy()
		}
		if len(args.vGPUPatterns) > 0 {
			ctx.vmClass.Spec.Hardware.VGPUs = vGPUPolicy(args.vGPUPatterns, nil)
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

	vGPUPath := field.NewPath("spec", "hardware", "vGPUs")
	DescribeTable("update vGPU patterns", validateUpdate,
		Entry("should allow a valid pattern", updateArgs{vGPUPatterns: []string{"nvidia-*"}}, true, nil, nil),
		Entry("should deny a malformed pattern",
			updateArgs{vGPUPatterns: []string{"nvidia-["}},
			false, field.Invalid(vGPUPath.Child("allowed").Index(0).Child("profileName"), "nvidia-[", path.ErrBadPattern.Error()).Error(), nil),
		Entry("should allow an update that leaves an existing malformed pattern unchanged",
			updateArgs{oldVGPUPatterns: []string{"nvidia-["}, changeHwMemory: true}, true, nil, nil),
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
