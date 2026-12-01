// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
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
	When("typed presets cannot be rendered into the raw configSpec", func() {
		It("denies a class the provider could not render", func() {
			ctx.vmClass.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","flags":1}`)
			ctx.vmClass.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
				IOMMUEnabled: vmopv1.FixedClassBool(true),
			}
			obj, err := builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj = obj
			response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
			Expect(response.Allowed).To(BeFalse())
			Expect(string(response.Result.Reason)).To(ContainSubstring("cannot be rendered"))
		})

		It("denies a memory preset the provider could not render", func() {
			ctx.vmClass.Spec.ConfigSpec = []byte(`[1]`)
			ctx.vmClass.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedSpec{
				HotAddEnabled: vmopv1.FixedClassBool(true),
			}
			obj, err := builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj = obj
			Expect(ctx.ValidateCreate(&ctx.WebhookRequestContext).Allowed).To(BeFalse())
		})

		It("allows the same configSpec without typed presets", func() {
			ctx.vmClass.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","flags":1}`)
			obj, err := builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj = obj
			Expect(ctx.ValidateCreate(&ctx.WebhookRequestContext).Allowed).To(BeTrue())
		})
	})

	When("a typed latency default depends on the raw configSpec", func() {
		create := func(configSpec string, typed bool) bool {
			if typed {
				ctx.vmClass.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{
					LatencySensitivity: &vmopv1.EnumPolicy{Default: ptr.To("Normal")},
				}
			}
			ctx.vmClass.Spec.ConfigSpec = []byte(configSpec)
			obj, err := builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj = obj
			return ctx.ValidateCreate(&ctx.WebhookRequestContext).Allowed
		}

		It("denies a configSpec that is not an object", func() {
			Expect(create(`[1]`, true)).To(BeFalse())
		})
		It("denies a simultaneousThreads of the wrong type", func() {
			Expect(create(`{"simultaneousThreads":"two"}`, true)).To(BeFalse())
		})
		It("denies a hyperthreading value with Normal latency", func() {
			Expect(create(`{"simultaneousThreads":2}`, true)).To(BeFalse())
		})
		It("allows the same configSpec without a typed latency default", func() {
			Expect(create(`[1]`, false)).To(BeTrue())
			Expect(create(`{"simultaneousThreads":"two"}`, false)).To(BeTrue())
		})
	})

	DescribeTable("create table", validateCreate,
		Entry("should allow valid", createArgs{}, true, nil, nil),
		Entry("should allow no cpu limit", createArgs{noCPULimit: true}, true, nil, nil),
		Entry("should allow no memory limit", createArgs{noMemoryLimit: true}, true, nil, nil),
		Entry("should deny invalid cpu request", createArgs{invalidCPURequest: true}, false, invalidCPUField.Error(), nil),
		Entry("should deny invalid memory request", createArgs{invalidMemoryRequest: true}, false, invalidMemField.Error(), nil),
	)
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

	When("the class has compute policies that fail the new checks", func() {
		var invalidLatency = func() *vmopv1.VirtualMachineClassCPUAdvancedSpec {
			allowed := []string{"Normal", "Low"}
			return &vmopv1.VirtualMachineClassCPUAdvancedSpec{
				LatencySensitivity: &vmopv1.EnumPolicy{Default: ptr.To("Normal"), Allowed: &allowed},
			}
		}

		update := func() admission.Response {
			var err error
			ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			return ctx.ValidateUpdate(&ctx.WebhookRequestContext)
		}

		BeforeEach(func() {
			ctx.oldVMClass.Spec.CPUAdvanced = invalidLatency()
			var err error
			ctx.WebhookRequestContext.OldObj, err = builder.ToUnstructured(ctx.oldVMClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.vmClass.Spec.CPUAdvanced = invalidLatency()
		})

		It("allows a description-only update of a class the provider could not render", func() {
			bad := []byte(`{"_typeName":"VirtualMachineConfigSpec","flags":1}`)
			ctx.oldVMClass.Spec.ConfigSpec = bad
			ctx.oldVMClass.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{IOMMUEnabled: vmopv1.FixedClassBool(true)}
			var err error
			ctx.WebhookRequestContext.OldObj, err = builder.ToUnstructured(ctx.oldVMClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.vmClass.Spec.ConfigSpec = bad
			ctx.vmClass.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedSpec{IOMMUEnabled: vmopv1.FixedClassBool(true)}
			ctx.vmClass.Spec.Description = "changed"
			Expect(update().Allowed).To(BeTrue())
		})

		It("allows a description-only update", func() {
			ctx.vmClass.Spec.Description = "changed"
			Expect(update().Allowed).To(BeTrue())
		})

		It("denies an update that changes the compute policies", func() {
			ctx.vmClass.Spec.CPUAdvanced.HotAddEnabled = vmopv1.FixedClassBool(true)
			Expect(update().Allowed).To(BeFalse())
		})
	})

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
