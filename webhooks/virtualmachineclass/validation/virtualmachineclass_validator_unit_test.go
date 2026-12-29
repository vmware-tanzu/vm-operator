// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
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
			ctx.vmClass.Spec.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("2GHz"))}
			ctx.vmClass.Spec.Resources.Limits.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("1GHz"))}
		}
		if args.invalidMemoryRequest {
			ctx.vmClass.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("2Gi"))}
			ctx.vmClass.Spec.Resources.Limits.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("1Gi"))}
		}
		if args.noCPULimit {
			ctx.vmClass.Spec.Resources.Limits.CPUFrequency = nil
		}
		if args.noMemoryLimit {
			ctx.vmClass.Spec.Resources.Limits.Memory = nil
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
	invalidCPUField := field.Invalid(reqPath.Child("cpuFrequency"), "2GHz", "CPU request must not be larger than the CPU limit")
	invalidMemField := field.Invalid(reqPath.Child("memory"), "2Gi", "memory request must not be larger than the memory limit")
	When("typed presets cannot be rendered into the raw configSpec", func() {
		It("denies a class the provider could not render", func() {
			ctx.vmClass.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","flags":1}`)
			ctx.vmClass.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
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
			ctx.vmClass.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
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

	DescribeTable("vNUMA topology against the CPU size",
		func(cpu *int, nodes, cores *int32, expectedAllowed bool, expectedReason string) {
			if cpu == nil {
				ctx.vmClass.Spec.CPU = nil
			} else {
				ctx.vmClass.Spec.CPU = vmopv1.FixedClassResource(*resource.NewQuantity(int64(*cpu), resource.DecimalSI))
			}
			topology := &vmopv1.VirtualMachineClassCPUTopologySpec{}
			if nodes != nil {
				topology.VNUMANodeCount = vmopv1.FixedClassInt(*nodes)
			}
			if cores != nil {
				topology.CoresPerSocket = vmopv1.FixedClassInt(*cores)
			}
			ctx.vmClass.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{Topology: topology}
			obj, err := builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj = obj

			response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
			Expect(response.Allowed).To(Equal(expectedAllowed))
			if expectedReason != "" {
				Expect(string(response.Result.Reason)).To(ContainSubstring(expectedReason))
			}
		},
		Entry("allows no node count", ptr.To(8), nil, ptr.To(int32(2)), true, ""),
		Entry("allows a zero node count without cores per socket", ptr.To(8), ptr.To(int32(0)), nil, true, ""),
		Entry("allows a CPU size that divides into the nodes and sockets", ptr.To(8), ptr.To(int32(2)), ptr.To(int32(2)), true, ""),
		Entry("allows cores per socket equal to the cores per node", ptr.To(8), ptr.To(int32(2)), ptr.To(int32(4)), true, ""),
		Entry("allows cores per socket that divide the cores per node", ptr.To(8), ptr.To(int32(2)), ptr.To(int32(1)), true, ""),
		Entry("allows cores per socket that are a multiple of the cores per node", ptr.To(8), ptr.To(int32(4)), ptr.To(int32(4)), true, ""),
		Entry("denies nodes without cores per socket", ptr.To(8), ptr.To(int32(2)), nil, false, "requires positive coresPerSocket"),
		Entry("denies nodes with a zero cores per socket", ptr.To(8), ptr.To(int32(2)), ptr.To(int32(0)), false, "requires positive coresPerSocket"),
		Entry("denies nodes without a CPU size", nil, ptr.To(int32(2)), ptr.To(int32(2)), false, "divisible CPU size"),
		Entry("denies a CPU size the nodes do not divide", ptr.To(7), ptr.To(int32(2)), ptr.To(int32(1)), false, "divisible CPU size"),
		Entry("denies cores per socket unrelated to the cores per node", ptr.To(12), ptr.To(int32(2)), ptr.To(int32(4)), false, "multiple or divisor"),
	)

	When("the raw configSpec holds a key a typed field covers", func() {
		create := func(configSpec string, typed *vmopv1.VirtualMachineClassCPUAdvancedPolicy) admission.Response { //nolint:unparam // typed is a fixture parameter.
			ctx.vmClass.Spec.CPUAdvanced = typed
			ctx.vmClass.Spec.ConfigSpec = []byte(configSpec)
			obj, err := builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj = obj
			return ctx.ValidateCreate(&ctx.WebhookRequestContext)
		}

		It("denies an expressible value and names the path", func() {
			response := create(`{"_typeName":"VirtualMachineConfigSpec","numCoresPerSocket":4}`, nil)
			Expect(response.Allowed).To(BeFalse())
			Expect(string(response.Result.Reason)).To(ContainSubstring("spec.configSpec.numCoresPerSocket"))
		})
		It("denies an expressible boolean", func() {
			response := create(`{"_typeName":"VirtualMachineConfigSpec","nestedHVEnabled":true}`, nil)
			Expect(response.Allowed).To(BeFalse())
			Expect(string(response.Result.Reason)).To(ContainSubstring("spec.configSpec.nestedHVEnabled"))
		})
		It("allows a latency level the typed field does not support, with a warning", func() {
			response := create(`{"_typeName":"VirtualMachineConfigSpec","latencySensitivity":{"level":"low"}}`, nil)
			Expect(response.Allowed).To(BeTrue())
			Expect(response.Warnings).To(ConsistOf(ContainSubstring("spec.configSpec.latencySensitivity.level")))
		})
		It("allows an unrelated key without a warning", func() {
			response := create(`{"_typeName":"VirtualMachineConfigSpec","annotation":"x"}`, nil)
			Expect(response.Allowed).To(BeTrue())
			Expect(response.Warnings).To(BeEmpty())
		})
	})

	When("a typed latency default depends on the raw configSpec", func() {
		create := func(configSpec string, typed bool) bool {
			if typed {
				ctx.vmClass.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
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

	Context("device default count", func() {
		create := func() (allowed bool, message string, warnings []string) {
			var err error
			ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
			if response.Result != nil {
				message = response.Result.Message + string(response.Result.Reason)
			}
			return response.Allowed, message, response.Warnings
		}

		// An older API version carries only the default devices, so a write
		// through it can replace the default with a list that the preserved
		// count doesn't allow. The v1alpha6 CEL rules don't run for it.
		It("denies a vGPU default above the count max", func() {
			ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Count:   &vmopv1.CountRange{Max: ptr.To[int32](1)},
				Default: []vmopv1.VGPUDevice{{Name: "a", ProfileName: "p"}, {Name: "b", ProfileName: "q"}},
			}
			allowed, message, _ := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("spec.hardware.vGPUs.default"))
			Expect(message).To(ContainSubstring("at most count.max devices (1)"))
		})
		It("denies a vGPU default below the count min", func() {
			ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Count:   &vmopv1.CountRange{Min: ptr.To[int32](2)},
				Default: []vmopv1.VGPUDevice{{Name: "a", ProfileName: "p"}},
			}
			allowed, message, _ := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("at least count.min devices (2)"))
		})
		It("allows a count min with no default", func() {
			ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Count: &vmopv1.CountRange{Min: ptr.To[int32](1)},
			}
			ctx.vmClass.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Count: &vmopv1.CountRange{Min: ptr.To[int32](1)},
			}
			allowed, _, _ := create()
			Expect(allowed).To(BeTrue())
		})
		It("denies a DirectPath I/O default outside the count", func() {
			ctx.vmClass.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Count:   &vmopv1.CountRange{Max: ptr.To[int32](1)},
				Default: []vmopv1.DynamicDirectPathIODevice{{Name: "a", VendorID: 1, DeviceID: 2}, {Name: "b", VendorID: 1, DeviceID: 2}},
			}
			allowed, message, _ := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("spec.hardware.dynamicDirectPathIODevices.default"))
		})
		It("allows defaults within the count", func() {
			ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Count:   &vmopv1.CountRange{Min: ptr.To[int32](1), Max: ptr.To[int32](2)},
				Default: []vmopv1.VGPUDevice{{Name: "a", ProfileName: "p"}},
			}
			allowed, _, warnings := create()
			Expect(allowed).To(BeTrue())
			Expect(warnings).To(BeEmpty())
		})
		It("warns, but allows, a vGPU default with two devices of one profile", func() {
			ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "a", ProfileName: "p"}, {Name: "b", ProfileName: "p"}},
			}
			allowed, _, warnings := create()
			Expect(allowed).To(BeTrue())
			Expect(warnings).To(HaveLen(1))
			Expect(warnings[0]).To(ContainSubstring(`profile "p"`))
			Expect(warnings[0]).To(ContainSubstring("v1alpha2 to v1alpha5"))
		})
	})

	Context("advanced policies", func() {
		create := func() (allowed bool, message string) {
			var err error
			ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
			if response.Result != nil {
				message = response.Result.Message + string(response.Result.Reason)
			}
			return response.Allowed, message
		}

		extraConfig := func(policy *vmopv1.ExtraConfigListPolicy) {
			ctx.vmClass.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{ExtraConfig: policy}
		}

		It("allows a class with no advanced policies", func() {
			allowed, _ := create()
			Expect(allowed).To(BeTrue())
		})
		It("allows defaults that pass their policies", func() {
			ctx.vmClass.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				PNUMANodeAffinity: &vmopv1.Int32ListPolicy{
					Count:   &vmopv1.CountRange{Min: ptr.To[int32](1), Max: ptr.To[int32](2)},
					Default: &[]int32{0, 1},
					Allowed: &[]int32{0, 1, 2, 3},
					Denied:  []int32{7},
				},
				ExtraConfig: &vmopv1.ExtraConfigListPolicy{
					Default: []vmopv1common.KeyValuePair{{Key: "example.a", Value: "on"}},
					Allowed: &[]vmopv1.ExtraConfigAllowed{{
						ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: ptr.To("example.*")},
						Value:              &vmopv1.StringPolicy{Allowed: &[]string{"on", "off"}, Default: ptr.To("on")},
					}},
					Denied: []vmopv1.ExtraConfigMatcher{{Key: ptr.To("example.secret")}},
				},
			}
			allowed, message := create()
			Expect(allowed).To(BeTrue(), message)
		})
		It("denies a pNUMA default above the count max", func() {
			ctx.vmClass.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				PNUMANodeAffinity: &vmopv1.Int32ListPolicy{
					Count:   &vmopv1.CountRange{Max: ptr.To[int32](1)},
					Default: &[]int32{0, 1},
				},
			}
			allowed, message := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("spec.advanced.pnumaNodeAffinity.default"))
			Expect(message).To(ContainSubstring("at most count.max values (1)"))
		})
		It("denies a pNUMA default that is not allowed", func() {
			ctx.vmClass.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Default: &[]int32{4}, Allowed: &[]int32{0, 1}},
			}
			allowed, message := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("default value is not allowed"))
		})
		It("denies a pNUMA default that is denied", func() {
			ctx.vmClass.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Default: &[]int32{1}, Denied: []int32{1}},
			}
			allowed, message := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("default value is denied"))
		})
		It("denies a malformed ExtraConfig key pattern", func() {
			extraConfig(&vmopv1.ExtraConfigListPolicy{
				Allowed: &[]vmopv1.ExtraConfigAllowed{{ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: ptr.To("example.[")}}},
				Denied:  []vmopv1.ExtraConfigMatcher{{Key: ptr.To(`trailing\`)}},
			})
			allowed, message := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("spec.advanced.extraConfig.allowed[0].key"))
			Expect(message).To(ContainSubstring("spec.advanced.extraConfig.denied[0].key"))
		})
		It("denies a malformed value pattern", func() {
			extraConfig(&vmopv1.ExtraConfigListPolicy{
				Allowed: &[]vmopv1.ExtraConfigAllowed{{Value: &vmopv1.StringPolicy{Denied: []string{"["}}}},
			})
			allowed, message := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("spec.advanced.extraConfig.allowed[0].value.denied[0]"))
		})
		It("denies a default key that is denied", func() {
			extraConfig(&vmopv1.ExtraConfigListPolicy{
				Default: []vmopv1common.KeyValuePair{{Key: "example.secret", Value: "x"}},
				Denied:  []vmopv1.ExtraConfigMatcher{{Key: ptr.To("example.*")}},
			})
			allowed, message := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("default key is denied"))
		})
		It("denies a default key that no allowed entry matches", func() {
			extraConfig(&vmopv1.ExtraConfigListPolicy{
				Default: []vmopv1common.KeyValuePair{{Key: "other.key", Value: "x"}},
				Allowed: &[]vmopv1.ExtraConfigAllowed{{ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: ptr.To("example.*")}}},
			})
			allowed, message := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("default key is not allowed"))
		})
		It("denies a default value that its matching entry does not allow", func() {
			extraConfig(&vmopv1.ExtraConfigListPolicy{
				Default: []vmopv1common.KeyValuePair{{Key: "example.a", Value: "maybe"}},
				Allowed: &[]vmopv1.ExtraConfigAllowed{{
					ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: ptr.To("example.*")},
					Value:              &vmopv1.StringPolicy{Allowed: &[]string{"on", "off"}, Default: ptr.To("on")},
				}},
			})
			allowed, message := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("value matches no allowed pattern"))
		})
		It("allows a count min with no default", func() {
			extraConfig(&vmopv1.ExtraConfigListPolicy{Count: &vmopv1.CountRange{Min: ptr.To[int32](2), Max: ptr.To[int32](5)}})
			allowed, message := create()
			Expect(allowed).To(BeTrue(), message)
		})
		It("denies duplicate default keys", func() {
			extraConfig(&vmopv1.ExtraConfigListPolicy{
				Default: []vmopv1common.KeyValuePair{{Key: "example.a", Value: "1"}, {Key: "example.a", Value: "2"}},
			})
			allowed, message := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("non-empty and unique"))
		})
		It("denies a default count outside the list count", func() {
			extraConfig(&vmopv1.ExtraConfigListPolicy{
				Count:   &vmopv1.CountRange{Max: ptr.To[int32](1)},
				Default: []vmopv1common.KeyValuePair{{Key: "example.a", Value: "1"}, {Key: "example.b", Value: "2"}},
			})
			allowed, message := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("spec.advanced.extraConfig.default"))
		})
		DescribeTable("denies a default key that another field owns",
			func(key string) {
				extraConfig(&vmopv1.ExtraConfigListPolicy{
					Default: []vmopv1common.KeyValuePair{{Key: key, Value: "x"}},
				})
				allowed, message := create()
				Expect(allowed).To(BeFalse())
				Expect(message).To(ContainSubstring("spec.advanced.extraConfig.default[0].key"))
			},
			Entry("typed field", "numa.vcpu.preferHT"),
			Entry("typed NUMA field", "numa.nodeAffinity"),
			Entry("vmservice prefix", "vmservice.custom"),
			Entry("guestinfo prefix", "guestinfo.custom"),
			Entry("ethernet device", "ethernet0.ctxPerDev"),
			Entry("exact system key", "disk.enableUUID"),
			Entry("exact PCI passthru key", "pciPassthru.use64bitMMIO"),
		)

		It("indexes each pNUMA default value in its error", func() {
			ctx.vmClass.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				PNUMANodeAffinity: &vmopv1.Int32ListPolicy{
					Default: &[]int32{0, 1},
					Denied:  []int32{1, 1},
				},
			}
			allowed, message := create()
			Expect(allowed).To(BeFalse())
			Expect(message).To(ContainSubstring("spec.advanced.pnumaNodeAffinity.default[1]"))
			Expect(message).ToNot(ContainSubstring("spec.advanced.pnumaNodeAffinity.default[0]"))
		})

		Context("an allowed entry's count", func() {
			policy := func(count *vmopv1.CountRange, keys ...string) *vmopv1.ExtraConfigListPolicy {
				defaults := make([]vmopv1common.KeyValuePair, 0, len(keys))
				for _, key := range keys {
					defaults = append(defaults, vmopv1common.KeyValuePair{Key: key, Value: "x"})
				}
				return &vmopv1.ExtraConfigListPolicy{
					Default: defaults,
					Allowed: &[]vmopv1.ExtraConfigAllowed{
						{ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: ptr.To("example.a.*")}, Count: count},
						{},
					},
				}
			}

			It("denies a default list with more matching items than count.max", func() {
				extraConfig(policy(&vmopv1.CountRange{Max: ptr.To[int32](1)}, "example.a.1", "example.a.2"))
				allowed, message := create()
				Expect(allowed).To(BeFalse())
				Expect(message).To(ContainSubstring("spec.advanced.extraConfig.allowed[0].count.max"))
			})
			It("denies a default list with fewer matching items than count.min", func() {
				extraConfig(policy(&vmopv1.CountRange{Min: ptr.To[int32](2)}, "example.a.1", "example.b"))
				allowed, message := create()
				Expect(allowed).To(BeFalse())
				Expect(message).To(ContainSubstring("spec.advanced.extraConfig.allowed[0].count.min"))
			})
			It("counts an item only for the first entry that matches it", func() {
				extraConfig(policy(&vmopv1.CountRange{Min: ptr.To[int32](1), Max: ptr.To[int32](1)}, "example.a.1", "example.b"))
				allowed, message := create()
				Expect(allowed).To(BeTrue(), message)
			})
			It("does not apply when the class supplies no default list", func() {
				extraConfig(policy(&vmopv1.CountRange{Min: ptr.To[int32](2)}))
				allowed, message := create()
				Expect(allowed).To(BeTrue(), message)
			})
		})
	})

	When("the raw configSpec holds an extraConfig item a typed advanced field covers", func() {
		createRaw := func(configSpec string, typed *vmopv1.VirtualMachineClassAdvancedPolicy) admission.Response {
			ctx.vmClass.Spec.Advanced = typed
			ctx.vmClass.Spec.ConfigSpec = []byte(configSpec)
			obj, err := builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj = obj
			return ctx.ValidateCreate(&ctx.WebhookRequestContext)
		}
		item := func(key, value string) string {
			return `{"_typeName":"OptionValue","key":"` + key + `","value":{"_typeName":"string","_value":"` + value + `"}}`
		}
		raw := func(items ...string) string {
			return `{"_typeName":"VirtualMachineConfigSpec","extraConfig":[` + strings.Join(items, ",") + `]}`
		}

		It("denies an expressible value and names the key", func() {
			response := createRaw(raw(item("numa.vcpu.preferHT", "TRUE")), nil)
			Expect(response.Allowed).To(BeFalse())
			Expect(string(response.Result.Reason)).To(ContainSubstring("spec.configSpec.extraConfig[numa.vcpu.preferHT]"))
			Expect(string(response.Result.Reason)).To(ContainSubstring("spec.advanced"))
		})
		It("allows the item when a typed default supplies it", func() {
			response := createRaw(raw(item("numa.vcpu.preferHT", "TRUE")), &vmopv1.VirtualMachineClassAdvancedPolicy{
				PreferHTEnabled: vmopv1.FixedClassBool(true),
			})
			Expect(response.Allowed).To(BeTrue())
		})
		It("allows a value the typed field cannot express, with a warning", func() {
			response := createRaw(raw(item("numa.vcpu.preferHT", "AUTO")), nil)
			Expect(response.Allowed).To(BeTrue())
			Expect(response.Warnings).To(ConsistOf(ContainSubstring("numa.vcpu.preferHT")))
		})
		It("allows an unrelated item without a warning", func() {
			response := createRaw(raw(item("example.thing", "x")), nil)
			Expect(response.Allowed).To(BeTrue())
			Expect(response.Warnings).To(BeEmpty())
		})
	})
}

func vGPUPolicy(allowed, denied []string) *vmopv1.VGPUDeviceListPolicy {
	policy := &vmopv1.VGPUDeviceListPolicy{}
	if allowed != nil {
		entries := make([]vmopv1.VGPUDeviceAllowed, 0, len(allowed))
		for _, pattern := range allowed {
			entries = append(entries, vmopv1.VGPUDeviceAllowed{
				VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To(pattern)},
			})
		}
		policy.Allowed = &entries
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
			ctx.oldVMClass.Spec.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("2GHz"))}
			ctx.oldVMClass.Spec.Resources.Limits.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("1GHz"))}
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
			ctx.vmClass.Spec.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("2GHz"))}
			ctx.vmClass.Spec.Resources.Limits.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("1GHz"))}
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
			ctx.vmClass.Spec.Resources.Requests.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("5GHz"))}
			ctx.vmClass.Spec.Resources.Limits.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("10GHz"))}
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
	invalidCPUField := field.Invalid(reqPath.Child("cpuFrequency"), "2GHz", "CPU request must not be larger than the CPU limit")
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

	Context("device policies", func() {
		update := func() (allowed bool, warnings []string) {
			var err error
			ctx.WebhookRequestContext.OldObj, err = builder.ToUnstructured(ctx.oldVMClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			response := ctx.ValidateUpdate(&ctx.WebhookRequestContext)
			return response.Allowed, response.Warnings
		}

		It("allows a DirectPath I/O only edit when a malformed vGPU pattern is already stored", func() {
			ctx.oldVMClass.Spec.Hardware.VGPUs = vGPUPolicy([]string{"nvidia-["}, nil)
			ctx.vmClass.Spec.Hardware.VGPUs = vGPUPolicy([]string{"nvidia-["}, nil)
			ctx.vmClass.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Default: []vmopv1.DynamicDirectPathIODevice{{Name: "a", VendorID: 1, DeviceID: 2}},
			}
			allowed, _ := update()
			Expect(allowed).To(BeTrue())
		})

		It("allows a vGPU only edit when a DirectPath I/O default outside its count is already stored", func() {
			stored := &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Count:   &vmopv1.CountRange{Max: ptr.To[int32](0)},
				Default: []vmopv1.DynamicDirectPathIODevice{{Name: "a", VendorID: 1, DeviceID: 2}},
			}
			ctx.oldVMClass.Spec.Hardware.DynamicDirectPathIODevices = stored
			ctx.vmClass.Spec.Hardware.DynamicDirectPathIODevices = stored.DeepCopy()
			ctx.vmClass.Spec.Hardware.VGPUs = vGPUPolicy([]string{"nvidia-*"}, nil)
			allowed, _ := update()
			Expect(allowed).To(BeTrue())
		})

		It("denies a v1alpha6 write whose changed default breaks the count", func() {
			count := &vmopv1.CountRange{Max: ptr.To[int32](1)}
			ctx.oldVMClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Count:   count,
				Default: []vmopv1.VGPUDevice{{Name: "vgpu-0", ProfileName: "p"}},
			}
			// An older write whose default breaks the count has its count
			// dropped by the conversion, so only a v1alpha6 write reaches this.
			ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Count:   count.DeepCopy(),
				Default: []vmopv1.VGPUDevice{{Name: "vgpu-0", ProfileName: "p"}, {Name: "vgpu-1", ProfileName: "q"}},
			}
			allowed, _ := update()
			Expect(allowed).To(BeFalse())
		})

		It("warns when the vGPU default changes to two devices of one profile", func() {
			ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "a", ProfileName: "p"}, {Name: "b", ProfileName: "p"}},
			}
			allowed, warnings := update()
			Expect(allowed).To(BeTrue())
			Expect(warnings).To(HaveLen(1))
		})

		It("does not warn when the vGPUs do not change", func() {
			policy := &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "a", ProfileName: "p"}, {Name: "b", ProfileName: "p"}},
			}
			ctx.oldVMClass.Spec.Hardware.VGPUs = policy
			ctx.vmClass.Spec.Hardware.VGPUs = policy.DeepCopy()
			allowed, warnings := update()
			Expect(allowed).To(BeTrue())
			Expect(warnings).To(BeEmpty())
		})
	})

	Context("advanced policies", func() {
		update := func() bool {
			var err error
			ctx.WebhookRequestContext.OldObj, err = builder.ToUnstructured(ctx.oldVMClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			return ctx.ValidateUpdate(&ctx.WebhookRequestContext).Allowed
		}
		bad := func() *vmopv1.VirtualMachineClassAdvancedPolicy {
			return &vmopv1.VirtualMachineClassAdvancedPolicy{
				PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Default: &[]int32{4}, Allowed: &[]int32{0}},
			}
		}

		It("allows an edit elsewhere when an invalid advanced policy is already stored", func() {
			ctx.oldVMClass.Spec.Advanced = bad()
			ctx.vmClass.Spec.Advanced = bad()
			ctx.vmClass.Spec.Description = "changed"
			Expect(update()).To(BeTrue())
		})
		It("allows an edit of the policies that keeps a stored reserved default key", func() {
			stored := func() *vmopv1.VirtualMachineClassAdvancedPolicy {
				return &vmopv1.VirtualMachineClassAdvancedPolicy{ExtraConfig: &vmopv1.ExtraConfigListPolicy{
					Default: []vmopv1common.KeyValuePair{{Key: "ethernet0.foo", Value: "x"}},
				}}
			}
			ctx.oldVMClass.Spec.Advanced = stored()
			ctx.vmClass.Spec.Advanced = stored()
			ctx.vmClass.Spec.Advanced.PreferHTEnabled = &vmopv1.BoolPolicy{Default: ptr.To(true)}
			Expect(update()).To(BeTrue())
		})
		It("denies a write that adds a reserved default key", func() {
			ctx.vmClass.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{ExtraConfig: &vmopv1.ExtraConfigListPolicy{
				Default: []vmopv1common.KeyValuePair{{Key: "ethernet0.foo", Value: "x"}},
			}}
			Expect(update()).To(BeFalse())
		})
		It("denies a write that changes the advanced policies to an invalid state", func() {
			ctx.vmClass.Spec.Advanced = bad()
			Expect(update()).To(BeFalse())
		})
	})

	When("the class has compute policies that fail the new checks", func() {
		var invalidLatency = func() *vmopv1.VirtualMachineClassCPUAdvancedPolicy {
			allowed := []string{"Normal", "Low"}
			return &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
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
			ctx.oldVMClass.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{IOMMUEnabled: vmopv1.FixedClassBool(true)}
			var err error
			ctx.WebhookRequestContext.OldObj, err = builder.ToUnstructured(ctx.oldVMClass)
			Expect(err).ToNot(HaveOccurred())
			ctx.vmClass.Spec.ConfigSpec = bad
			ctx.vmClass.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{IOMMUEnabled: vmopv1.FixedClassBool(true)}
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

var _ = Describe("class id and name", Label(testlabels.API, testlabels.Validation, testlabels.Webhook), func() {
	const systemNS = "vmware-system-vmop"

	validate := func(namespace, name, externalID, specName string) admission.Response {
		ctx := newUnitTestContextForValidatingWebhook(false)
		ctx.WebhookContext.Namespace = systemNS
		ctx.vmClass.Name, ctx.vmClass.Namespace = name, namespace
		ctx.vmClass.Spec.ExternalID, ctx.vmClass.Spec.Name = externalID, specName
		var err error
		ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vmClass)
		Expect(err).ToNot(HaveOccurred())
		return ctx.ValidateCreate(&ctx.WebhookRequestContext)
	}

	DescribeTable("in the system namespace",
		func(externalID, specName string, allowed bool) {
			Expect(validate(systemNS, "abc123", externalID, specName).Allowed).To(Equal(allowed))
		},
		Entry("accepts an unset id and name", "", "", true),
		Entry("accepts an id that equals metadata.name", "abc123", "gold", true),
		Entry("accepts a name that another class may share", "abc123", "gold", true),
		Entry("rejects an id that differs from metadata.name", "other", "gold", false),
	)

	DescribeTable("in another namespace",
		func(externalID, specName string, allowed bool) {
			Expect(validate("ns", "gold", externalID, specName).Allowed).To(Equal(allowed))
		},
		Entry("accepts an unset id and name", "", "", true),
		Entry("accepts a name that equals metadata.name and the source's id", "abc123", "gold", true),
		Entry("rejects a name that differs from metadata.name", "abc123", "silver", false),
	)
})

var _ = Describe("Flex VM Classes rules", Label(testlabels.API, testlabels.Validation, testlabels.Webhook), func() {
	var ctx *unitValidatingWebhookContext

	enable := func(c *unitValidatingWebhookContext, enabled bool) {
		pkgcfg.SetContext(c, func(cfg *pkgcfg.Config) {
			cfg.Features.VMServiceClasslessVM = enabled
		})
	}
	quantity := func(s string) *resource.Quantity {
		q := resource.MustParse(s)
		return &q
	}
	create := func(c *unitValidatingWebhookContext) admission.Response {
		var err error
		c.WebhookRequestContext.Obj, err = builder.ToUnstructured(c.vmClass)
		Expect(err).ToNot(HaveOccurred())
		return c.ValidateCreate(&c.WebhookRequestContext)
	}
	update := func(c *unitValidatingWebhookContext) admission.Response {
		var err error
		c.WebhookRequestContext.Obj, err = builder.ToUnstructured(c.vmClass)
		Expect(err).ToNot(HaveOccurred())
		c.WebhookRequestContext.OldObj, err = builder.ToUnstructured(c.oldVMClass)
		Expect(err).ToNot(HaveOccurred())
		return c.ValidateUpdate(&c.WebhookRequestContext)
	}
	message := func(r admission.Response) string {
		if r.Result == nil {
			return ""
		}
		return r.Result.Message + string(r.Result.Reason)
	}
	withVGPU := func(c *vmopv1.VirtualMachineClass) {
		c.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
			Default: []vmopv1.VGPUDevice{{Name: "gpu", ProfileName: "nvidia-a100-40c"}},
		}
	}

	Context("capability gate", func() {
		It("does not apply the rules when the capability is off", func() {
			ctx = newUnitTestContextForValidatingWebhook(false)
			enable(ctx, false)
			withVGPU(ctx.vmClass)
			ctx.vmClass.Spec.CPU = nil
			Expect(create(ctx).Allowed).To(BeTrue())
		})
	})

	Context("on create", func() {
		BeforeEach(func() {
			ctx = newUnitTestContextForValidatingWebhook(false)
			enable(ctx, true)
		})

		It("accepts the default test class", func() {
			Expect(create(ctx).Allowed).To(BeTrue())
		})

		Context("unlistedFieldPolicy Deny", func() {
			It("rejects a class that does not list cpu", func() {
				ctx.vmClass.Spec.CPU = nil
				r := create(ctx)
				Expect(r.Allowed).To(BeFalse())
				Expect(message(r)).To(ContainSubstring("spec.cpu"))
			})
			It("rejects a class that does not list memory", func() {
				ctx.vmClass.Spec.Memory = nil
				Expect(message(create(ctx))).To(ContainSubstring("spec.memory"))
			})
			It("accepts cpu and memory listed as {}", func() {
				ctx.vmClass.Spec.CPU = &vmopv1.ResourceQuantityRange{}
				ctx.vmClass.Spec.Memory = &vmopv1.ResourceQuantityRange{}
				ctx.vmClass.Spec.Resources = vmopv1.VirtualMachineClassResources{}
				Expect(create(ctx).Allowed).To(BeTrue())
			})
			It("treats an unset policy as Deny", func() {
				ctx.vmClass.Spec.UnlistedFieldPolicy = ""
				ctx.vmClass.Spec.CPU = nil
				Expect(create(ctx).Allowed).To(BeFalse())
			})
			It("accepts an Allow class that lists neither", func() {
				ctx.vmClass.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
				ctx.vmClass.Spec.CPU = nil
				ctx.vmClass.Spec.Memory = nil
				ctx.vmClass.Spec.Resources = vmopv1.VirtualMachineClassResources{}
				Expect(create(ctx).Allowed).To(BeTrue())
			})
		})

		Context("the VM the class defaults produce", func() {
			It("rejects a request default above the size default", func() {
				ctx.vmClass.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{Default: quantity("8Gi")}
				ctx.vmClass.Spec.Resources.Limits.Memory = nil
				r := create(ctx)
				Expect(r.Allowed).To(BeFalse())
				Expect(message(r)).To(ContainSubstring("the VM a user gets from this class's defaults"))
				Expect(message(r)).To(ContainSubstring("spec.memory"))
			})

			Context("device memory reservation", func() {
				It("rejects a vGPU default without full reservation, naming both fixes", func() {
					withVGPU(ctx.vmClass)
					r := create(ctx)
					Expect(r.Allowed).To(BeFalse())
					Expect(message(r)).To(ContainSubstring("spec.memoryAdvanced.reservationLockedToMax"))
					Expect(message(r)).To(ContainSubstring("spec.resources.requests.memory"))
				})
				It("rejects a DirectPath I/O default without full reservation", func() {
					ctx.vmClass.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
						Default: []vmopv1.DynamicDirectPathIODevice{{Name: "d", VendorID: 1}},
					}
					Expect(create(ctx).Allowed).To(BeFalse())
				})
				It("rejects an SR-IOV default interface without full reservation", func() {
					ctx.vmClass.Spec.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
						Default: []vmopv1.VirtualMachineNetworkInterfaceTemplate{{Type: vmopv1.VirtualMachineNetworkInterfaceTypeSRIOV}},
					}
					Expect(create(ctx).Allowed).To(BeFalse())
				})
				It("accepts a vGPU default with requests.memory equal to the size", func() {
					withVGPU(ctx.vmClass)
					ctx.vmClass.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{Default: quantity("4Gi")}
					Expect(create(ctx).Allowed).To(BeTrue())
				})
				It("accepts a vGPU default with the lock and no memory request", func() {
					withVGPU(ctx.vmClass)
					ctx.vmClass.Spec.Resources.Requests.Memory = nil
					ctx.vmClass.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
						ReservationLockedToMax: &vmopv1.BoolPolicy{Default: ptr.To(true)},
					}
					Expect(create(ctx).Allowed).To(BeTrue())
				})
				It("rejects the lock together with a memory request default", func() {
					withVGPU(ctx.vmClass)
					ctx.vmClass.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
						ReservationLockedToMax: &vmopv1.BoolPolicy{Default: ptr.To(true)},
					}
					r := create(ctx)
					Expect(r.Allowed).To(BeFalse())
					Expect(message(r)).To(ContainSubstring("must not be set when spec.memoryAdvanced.reservationLockedToMax is true"))
				})
				It("rejects the lock with a memory limit default below the size", func() {
					withVGPU(ctx.vmClass)
					ctx.vmClass.Spec.Resources.Requests.Memory = nil
					ctx.vmClass.Spec.Resources.Limits.Memory = &vmopv1.ResourceQuantityRange{Default: quantity("2Gi")}
					ctx.vmClass.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
						ReservationLockedToMax: &vmopv1.BoolPolicy{Default: ptr.To(true)},
					}
					Expect(message(create(ctx))).To(ContainSubstring("limits.memory"))
				})
				It("rejects a lock policy that defaults to false with a device default", func() {
					withVGPU(ctx.vmClass)
					ctx.vmClass.Spec.Resources.Requests.Memory = nil
					ctx.vmClass.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
						ReservationLockedToMax: &vmopv1.BoolPolicy{Default: ptr.To(false)},
					}
					Expect(create(ctx).Allowed).To(BeFalse())
				})
				It("does not require the lock for a device that is only allowed", func() {
					allowed := []vmopv1.VGPUDeviceAllowed{{ProfileName: ptr.To("nvidia-a100-40c")}}
					ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{Allowed: &allowed}
					Expect(create(ctx).Allowed).To(BeTrue())
				})
				It("rejects a device the raw configSpec adds without full reservation", func() {
					ctx.vmClass.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","deviceChange":[` +
						`{"_typeName":"VirtualDeviceConfigSpec","operation":"add","device":` +
						`{"_typeName":"VirtualPCIPassthrough","key":-1}}]}`)
					Expect(create(ctx).Allowed).To(BeFalse())
				})
			})
		})

		Context("configSpec.deviceChange", func() {
			It("rejects an operation other than add", func() {
				ctx.vmClass.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","deviceChange":[` +
					`{"_typeName":"VirtualDeviceConfigSpec","operation":"remove","device":` +
					`{"_typeName":"VirtualE1000","key":4000}}]}`)
				r := create(ctx)
				Expect(r.Allowed).To(BeFalse())
				Expect(message(r)).To(ContainSubstring("spec.configSpec.deviceChange[0].operation"))
			})
			It("accepts add", func() {
				ctx.vmClass.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","deviceChange":[` +
					`{"_typeName":"VirtualDeviceConfigSpec","operation":"add","device":` +
					`{"_typeName":"VirtualE1000","key":-1}}]}`)
				Expect(create(ctx).Allowed).To(BeTrue())
			})
		})

		Context("instance storage", func() {
			It("rejects a missing storage class, no volumes and a zero size", func() {
				ctx.vmClass.Spec.Hardware.InstanceStorage = &vmopv1.InstanceStoragePolicy{
					Default: &vmopv1.InstanceStorage{},
				}
				m := message(create(ctx))
				Expect(m).To(ContainSubstring("storageClass"))
				Expect(m).To(ContainSubstring("volumes"))

				ctx.vmClass.Spec.Hardware.InstanceStorage.Default = &vmopv1.InstanceStorage{
					StorageClass: "sc",
					Volumes:      []vmopv1.InstanceStorageVolume{{Size: resource.MustParse("0")}},
				}
				Expect(message(create(ctx))).To(ContainSubstring("must be greater than 0"))
			})
			It("accepts a storage class and a sized volume", func() {
				ctx.vmClass.Spec.Hardware.InstanceStorage = builder.DummyInstanceStoragePolicy()
				Expect(create(ctx).Allowed).To(BeTrue())
			})
		})
	})

	// A rule that reads several fields runs whole when any of them changes, and
	// not otherwise, so an unrelated edit of an older invalid class is allowed.
	Context("on update", func() {
		BeforeEach(func() {
			ctx = newUnitTestContextForValidatingWebhook(true)
			enable(ctx, true)
		})

		invalidDeviceClass := func(c *vmopv1.VirtualMachineClass) {
			withVGPU(c)
			c.Spec.Resources.Requests.Memory = nil
		}

		It("allows a description-only update of a class that predates the rules", func() {
			invalidDeviceClass(ctx.oldVMClass)
			invalidDeviceClass(ctx.vmClass)
			ctx.vmClass.Spec.CPU = nil
			ctx.oldVMClass.Spec.CPU = nil
			ctx.vmClass.Spec.Description = "changed"
			Expect(update(ctx).Allowed).To(BeTrue())
		})

		DescribeTable("re-runs the device rule when any input it reads changes",
			func(change func(c *vmopv1.VirtualMachineClass)) {
				// Start valid: a vGPU with the lock. Then change one input so the
				// combination is invalid, without touching the device list.
				for _, c := range []*vmopv1.VirtualMachineClass{ctx.oldVMClass, ctx.vmClass} {
					withVGPU(c)
					c.Spec.Resources.Requests.Memory = nil
					c.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
						ReservationLockedToMax: &vmopv1.BoolPolicy{Default: ptr.To(true)},
					}
				}
				change(ctx.vmClass)
				Expect(update(ctx).Allowed).To(BeFalse())
			},
			Entry("the lock default", func(c *vmopv1.VirtualMachineClass) {
				c.Spec.MemoryAdvanced.ReservationLockedToMax.Default = ptr.To(false)
			}),
			Entry("a memory request default alongside the lock", func(c *vmopv1.VirtualMachineClass) {
				c.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{Default: quantity("2Gi")}
			}),
			Entry("the memory size, against a limit", func(c *vmopv1.VirtualMachineClass) {
				c.Spec.Resources.Limits.Memory = &vmopv1.ResourceQuantityRange{Default: quantity("4Gi")}
				c.Spec.Memory = &vmopv1.ResourceQuantityRange{Default: quantity("8Gi")}
			}),
		)

		It("re-runs the device rule when only the device list changes", func() {
			ctx.vmClass.Spec.Resources.Requests.Memory = nil
			ctx.oldVMClass.Spec.Resources.Requests.Memory = nil
			withVGPU(ctx.vmClass)
			Expect(update(ctx).Allowed).To(BeFalse())
		})

		It("re-runs the Deny rule when the policy changes", func() {
			ctx.oldVMClass.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
			ctx.oldVMClass.Spec.CPU = nil
			ctx.vmClass.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
			ctx.vmClass.Spec.CPU = nil
			Expect(update(ctx).Allowed).To(BeFalse())
		})

		It("does not re-run the Deny rule for an unrelated change", func() {
			ctx.oldVMClass.Spec.CPU = nil
			ctx.vmClass.Spec.CPU = nil
			ctx.vmClass.Spec.Description = "changed"
			Expect(update(ctx).Allowed).To(BeTrue())
		})
	})
})
