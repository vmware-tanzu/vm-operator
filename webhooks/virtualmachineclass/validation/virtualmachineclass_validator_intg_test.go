// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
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
		"Update id and name",
		Label(
			testlabels.Update,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		intgTestsIdentity,
	)
	Describe(
		"Zones",
		Label(
			testlabels.Create,
			testlabels.Update,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		intgTestsZones,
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

	DescribeTable("advanced policy schema", validateSchema,
		Entry("accepts a keyless list policy", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{PNUMANodeAffinity: &vmopv1.Int32ListPolicy{
				Count:   &vmopv1.CountRange{Min: ptr.To[int32](1), Max: ptr.To[int32](2)},
				Default: ptr.To([]int32{0, 1}),
				Allowed: ptr.To([]int32{0, 1, 2, 3}),
			}}
		}, false),
		Entry("accepts an empty policy", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{PNUMANodeAffinity: &vmopv1.Int32ListPolicy{}}
		}, false),
		Entry("rejects negative default NUMA node IDs", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Default: ptr.To([]int32{-1})}}
		}, true),
		Entry("rejects negative allowed NUMA node IDs", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Allowed: ptr.To([]int32{-1})}}
		}, true),
		Entry("rejects a NUMA default outside the allowed values", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{PNUMANodeAffinity: &vmopv1.Int32ListPolicy{
				Default: ptr.To([]int32{1}), Allowed: ptr.To([]int32{0, 2}),
			}}
		}, true),
		Entry("rejects a NUMA default that is denied", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{PNUMANodeAffinity: &vmopv1.Int32ListPolicy{
				Default: ptr.To([]int32{1}), Denied: []int32{1},
			}}
		}, true),
		Entry("rejects a NUMA default above the count max", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{PNUMANodeAffinity: &vmopv1.Int32ListPolicy{
				Count: &vmopv1.CountRange{Max: ptr.To[int32](1)}, Default: ptr.To([]int32{0, 1}),
			}}
		}, true),
		Entry("rejects a NUMA count with min above max", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{PNUMANodeAffinity: &vmopv1.Int32ListPolicy{
				Count: &vmopv1.CountRange{Min: ptr.To[int32](2), Max: ptr.To[int32](1)},
			}}
		}, true),
		Entry("accepts ExtraConfig key patterns and a value policy", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{ExtraConfig: &vmopv1.ExtraConfigListPolicy{
				Default: []vmopv1common.KeyValuePair{{Key: "example.a", Value: "on"}},
				Allowed: ptr.To([]vmopv1.ExtraConfigAllowed{
					{
						ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: ptr.To("example.*")},
						Count:              &vmopv1.CountRange{Max: ptr.To[int32](4)},
						Value:              &vmopv1.StringPolicy{Allowed: ptr.To([]string{"on", "off"}), Default: ptr.To("on")},
					},
					{},
				}),
				Denied: []vmopv1.ExtraConfigMatcher{{Key: ptr.To("example.secret")}},
			}}
		}, false),
		Entry("rejects an empty ExtraConfig key pattern", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{ExtraConfig: &vmopv1.ExtraConfigListPolicy{
				Allowed: ptr.To([]vmopv1.ExtraConfigAllowed{{ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: ptr.To("")}}}),
			}}
		}, true),
		Entry("rejects an ExtraConfig default above the count max", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{ExtraConfig: &vmopv1.ExtraConfigListPolicy{
				Count:   &vmopv1.CountRange{Max: ptr.To[int32](1)},
				Default: []vmopv1common.KeyValuePair{{Key: "example.a", Value: "1"}, {Key: "example.b", Value: "2"}},
			}}
		}, true),
		Entry("rejects a non-empty allowed value list without a default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{ExtraConfig: &vmopv1.ExtraConfigListPolicy{
				Allowed: ptr.To([]vmopv1.ExtraConfigAllowed{{Value: &vmopv1.StringPolicy{Allowed: ptr.To([]string{"on"})}}}),
			}}
		}, true),
		Entry("rejects a fixed boolean without a default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{PreferHTEnabled: &vmopv1.BoolPolicy{AllowOverride: ptr.To(false)}}
		}, true),
	)

	DescribeTable("CPU size values the Go type cannot hold",
		func(value any, expected string) {
			// API servers before Kubernetes 1.36 do not enforce format int32,
			// so the schema needs an explicit maximum.
			obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(ctx.vmClass)
			Expect(err).ToNot(HaveOccurred())
			class := &unstructured.Unstructured{Object: obj}
			class.SetGroupVersionKind(vmopv1.GroupVersion.WithKind("VirtualMachineClass"))
			Expect(unstructured.SetNestedField(class.Object, value, "spec", "cpu", "default")).To(Succeed())

			err = ctx.Client.Create(ctx, class)
			if expected == "" {
				Expect(err).ToNot(HaveOccurred())
			} else {
				Expect(err).To(MatchError(ContainSubstring(expected)))
			}
		},
		Entry("accepts an integer", int64(4), ""),
		Entry("rejects a string", "4", "spec.cpu.default"),
		Entry("rejects a fraction", 1.5, "spec.cpu.default"),
		Entry("rejects a value above int32", int64(2147483648), "spec.cpu.default"),
	)

	DescribeTable("class policy schema", validateSchema,
		Entry("accepts a CPU and a memory range", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.IntRange{
				Min: ptr.To[int32](1), Max: ptr.To[int32](4), Default: ptr.To[int32](2),
			}
			class.Spec.Memory = &vmopv1.ResourceQuantityRange{
				Min: ptr.To(resource.MustParse("1Gi")), Max: ptr.To(resource.MustParse("8Gi")), Default: ptr.To(resource.MustParse("4Gi")),
			}
		}, false),
		Entry("rejects bound without default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.IntRange{Min: ptr.To[int32](1)}
		}, true),
		Entry("rejects default below minimum", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.IntRange{
				Min: ptr.To[int32](4), Default: ptr.To[int32](2),
			}
		}, true),
		Entry("rejects default above maximum", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.IntRange{
				Max: ptr.To[int32](4), Default: ptr.To[int32](8),
			}
		}, true),
		Entry("rejects a zero CPU size", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.IntRange{Default: ptr.To[int32](0)}
		}, true),
		Entry("rejects a zero CPU size min", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = &vmopv1.IntRange{
				Min: ptr.To[int32](0), Default: ptr.To[int32](2),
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
		Entry("accepts explicit false compute defaults", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(false)}
		}, false),
		Entry("rejects fixed boolean without a default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: &vmopv1.BoolPolicy{AllowOverride: ptr.To(false)}}
		}, true),
		Entry("rejects negative topology defaults", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{CoresPerSocket: vmopv1.FixedClassInt(-1)}}
		}, true),
		Entry("rejects positive NUMA node default without cores per socket", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{VNUMANodeCount: vmopv1.FixedClassInt(2)}}
		}, true),
		Entry("rejects duplicate allowed latency sensitivity levels", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{LatencySensitivity: &vmopv1.EnumPolicy{Default: ptr.To("Normal"), Allowed: &[]string{"Normal", "Normal"}}}
		}, true),
		Entry("rejects unsupported latency defaults", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{LatencySensitivity: &vmopv1.EnumPolicy{Default: ptr.To("Low")}}
		}, true),
		Entry("rejects NUMA defaults without divisible guest CPU size", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = vmopv1.FixedClassInt(3)
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{CoresPerSocket: vmopv1.FixedClassInt(1), VNUMANodeCount: vmopv1.FixedClassInt(2)}}
		}, true),
		Entry("rejects multiple allowed latency levels without a default", func(class *vmopv1.VirtualMachineClass) {
			values := []string{"Normal", "High"}
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{LatencySensitivity: &vmopv1.EnumPolicy{Allowed: &values}}
		}, true),
		Entry("rejects Normal latency next to raw hyperthreading", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","simultaneousThreads":2}`)
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{LatencySensitivity: &vmopv1.EnumPolicy{Default: ptr.To("Normal")}}
		}, true),
		Entry("accepts HighWithHyperthreading next to raw hyperthreading", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","simultaneousThreads":2}`)
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{LatencySensitivity: &vmopv1.EnumPolicy{Default: ptr.To("HighWithHyperthreading")}}
		}, false),
		Entry("rejects unsupported allowed latency levels", func(class *vmopv1.VirtualMachineClass) {
			values := []string{"Normal", "Low"}
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{LatencySensitivity: &vmopv1.EnumPolicy{Default: ptr.To("Normal"), Allowed: &values}}
		}, true),
		Entry("rejects CPU and NUMA topology with incompatible socket divisibility", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPU = vmopv1.FixedClassInt(6)
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{CoresPerSocket: vmopv1.FixedClassInt(2), VNUMANodeCount: vmopv1.FixedClassInt(2)}}
		}, true),
		Entry("accepts enum default in allowed values", func(class *vmopv1.VirtualMachineClass) {
			allowed := []string{"gold", "silver"}
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To("gold"), Allowed: &allowed}
		}, false),
		Entry("rejects enum default outside allowed values", func(class *vmopv1.VirtualMachineClass) {
			allowed := []string{"silver"}
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To("gold"), Allowed: &allowed}
		}, true),
		Entry("rejects a reserved profile default without allowed values", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To("gold")}
		}, true),
		Entry("rejects multiple allowed profiles without a default", func(class *vmopv1.VirtualMachineClass) {
			allowed := []string{"gold", "silver"}
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Allowed: &allowed}
		}, true),
		Entry("rejects a single allowed profile without an explicit default", func(class *vmopv1.VirtualMachineClass) {
			allowed := []string{"gold"}
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Allowed: &allowed}
		}, true),
		Entry("accepts no profile by default with profiles a VM may choose", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To(""), Allowed: &[]string{"", "gold", "silver"}}
		}, false),
		Entry("accepts an empty allowed list without a default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Allowed: &[]string{}}
		}, false),
		Entry("rejects a required profile that allows no profile", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To("gold"), Allowed: &[]string{"", "gold"}, Required: ptr.To(true)}
		}, true),
		Entry("rejects a required profile with an empty allowed list", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Allowed: &[]string{}, Required: ptr.To(true)}
		}, true),
		Entry("rejects a required profile with no default and no allowed list", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Required: ptr.To(true)}
		}, true),
		Entry("rejects a required profile whose default is empty", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To(""), Allowed: &[]string{""}, Required: ptr.To(true)}
		}, true),
		Entry("accepts an empty-default policy that is not required", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To(""), Allowed: &[]string{""}}
		}, false),
		Entry("rejects a required profile with a single allowed profile and no default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Allowed: &[]string{"gold"}, Required: ptr.To(true)}
		}, true),
		Entry("accepts a required profile with a default among several allowed", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To("gold"), Allowed: &[]string{"gold", "silver"}, Required: ptr.To(true)}
		}, false),
		Entry("rejects more than 64 allowed profiles", func(class *vmopv1.VirtualMachineClass) {
			allowed := make([]string, 65)
			for i := range allowed {
				allowed[i] = fmt.Sprintf("profile-%d", i)
			}
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: &allowed[0], Allowed: &allowed}
		}, true),
		Entry("rejects duplicate allowed profiles", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To("gold"), Allowed: &[]string{"gold", "silver", "gold"}}
		}, true),
		Entry("accepts 64 unique allowed profiles", func(class *vmopv1.VirtualMachineClass) {
			allowed := make([]string, 64)
			for i := range allowed {
				allowed[i] = fmt.Sprintf("profile-%d", i)
			}
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: &allowed[0], Allowed: &allowed}
		}, false),
		Entry("accepts 64 denied devices of each type", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{Denied: make([]vmopv1.VGPUDeviceMatcher, 64)}
			class.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{Denied: make([]vmopv1.DynamicDirectPathIODeviceMatcher, 64)}
		}, false),
		Entry("rejects 65 denied vGPU devices", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{Denied: make([]vmopv1.VGPUDeviceMatcher, 65)}
		}, true),
		Entry("rejects 65 denied Dynamic DirectPath I/O devices", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{Denied: make([]vmopv1.DynamicDirectPathIODeviceMatcher, 65)}
		}, true),
		Entry("accepts a vGPU profile pattern of 512 characters", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{Denied: []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To(strings.Repeat("a", 512))}}}
		}, false),
		Entry("rejects a vGPU profile pattern longer than 512 characters", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{Denied: []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To(strings.Repeat("a", 513))}}}
		}, true),
		Entry("rejects an allowed profile name longer than 253 characters", func(class *vmopv1.VirtualMachineClass) {
			allowed := []string{"a", strings.Repeat("a", 254)}
			class.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To("a"), Allowed: &allowed}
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

	cpuFrequencyRange := func(minimum, maximum, def string) *vmopv1.CPUFrequencyRange {
		r := &vmopv1.CPUFrequencyRange{}
		for _, b := range []struct {
			value string
			field **vmopv1.CPUFrequency
		}{{minimum, &r.Min}, {maximum, &r.Max}, {def, &r.Default}} {
			if b.value != "" {
				*b.field = ptr.To(vmopv1.CPUFrequency(b.value))
			}
		}
		return r
	}

	DescribeTable("class requests and limits schema", validateAllocation,
		Entry("accepts an unset limit", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Limits.CPUFrequency = nil
		}, ""),
		Entry("accepts a limit with no default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Limits.CPUFrequency = &vmopv1.CPUFrequencyRange{}
		}, ""),
		Entry("accepts a limit with no max", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("", "", "1GHz")
			class.Spec.Resources.Limits.CPUFrequency = cpuFrequencyRange("2GHz", "", "4GHz")
		}, ""),
		Entry("accepts a bounded limit", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Limits.Memory = quantityRange("4Gi", "16Gi", "8Gi")
		}, ""),
		Entry("accepts an unset request", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = nil
			class.Spec.Resources.Requests.Memory = nil
		}, ""),
		Entry("accepts a zero request min with a non-zero default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("0MHz", "2GHz", "1GHz")
		}, ""),
		Entry("rejects a zero CPU request default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("0MHz", "2GHz", "0MHz")
		}, "a request default must be greater than 0"),
		Entry("rejects a zero memory request default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.Memory = quantityRange("", "", "0")
		}, "a request default must be greater than 0"),
		Entry("accepts a request default equal to the limit default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("", "", "2GHz")
			class.Spec.Resources.Limits.CPUFrequency = cpuFrequencyRange("", "", "2000MHz")
		}, ""),
		Entry("accepts a request default with an unlimited limit", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("", "", "8GHz")
			class.Spec.Resources.Limits.CPUFrequency = &vmopv1.CPUFrequencyRange{}
		}, ""),
		Entry("rejects a CPU limit of zero", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = nil
			class.Spec.Resources.Limits.CPUFrequency = cpuFrequencyRange("", "", "0MHz")
		}, "limits must be greater than 0"),
		Entry("rejects a memory limit of zero", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.Memory = nil
			class.Spec.Resources.Limits.Memory = quantityRange("", "", "0")
		}, "limits must be greater than 0"),
		Entry("rejects a CPU limit min of zero", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Limits.CPUFrequency = cpuFrequencyRange("0MHz", "4GHz", "4GHz")
		}, "limits must be greater than 0"),
		Entry("rejects a memory limit min of zero", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Limits.Memory = quantityRange("0", "8Gi", "4Gi")
		}, "limits must be greater than 0"),
		Entry("accepts a positive limit with a min", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Limits.CPUFrequency = cpuFrequencyRange("200MHz", "4GHz", "4GHz")
			class.Spec.Resources.Limits.Memory = quantityRange("1Gi", "8Gi", "4Gi")
		}, ""),
		Entry("rejects a -1 CPU limit", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = nil
			class.Spec.Resources.Limits.CPUFrequency = cpuFrequencyRange("", "", "-1MHz")
		}, "should match"),
		Entry("rejects a fixed -1 memory limit", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.Memory = nil
			class.Spec.Resources.Limits.Memory = quantityRange("-1", "-1", "-1")
		}, "limits must be greater than 0"),
		Entry("rejects a fractional negative memory limit bound", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Limits.Memory = quantityRange("-500m", "", "8Gi")
		}, "limits must be greater than 0"),
		Entry("rejects a negative CPU request", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("", "", "-1MHz")
		}, "should match"),
		Entry("rejects a negative memory request bound", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.Memory = quantityRange("-1Gi", "", "2Gi")
		}, "requests must not be negative"),
		Entry("rejects a CPU request default above the CPU limit default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("", "", "3GHz")
			class.Spec.Resources.Limits.CPUFrequency = cpuFrequencyRange("", "", "2GHz")
		}, "the CPU request default must not exceed the CPU limit default"),
		Entry("rejects a memory request default above the memory limit default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.Memory = quantityRange("", "", "8Gi")
			class.Spec.Resources.Limits.Memory = quantityRange("", "", "4Gi")
		}, "the memory request default must not exceed the memory limit default"),
		Entry("accepts a decimal GHz CPU frequency", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("", "", "1.5GHz")
		}, ""),
		Entry("rejects a bare integer CPU frequency", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("", "", "2000")
		}, "should match"),
		Entry("rejects a milli suffix CPU frequency", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("", "", "200m")
		}, "should match"),
		Entry("rejects another quantity suffix CPU frequency", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("", "", "2G")
		}, "should match"),
		Entry("rejects a lower case unit", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("", "", "2ghz")
		}, "should match"),
		Entry("rejects a GHz value that is not a whole number of MHz", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("", "", "2.4005GHz")
		}, "should match"),
		Entry("rejects a CPU frequency default below the min", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("2GHz", "4GHz", "1500MHz")
		}, "default must not be below min"),
		Entry("rejects a CPU frequency default above the max", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("1GHz", "2GHz", "2001MHz")
		}, "default must not exceed max"),
		Entry("rejects a bounded CPU frequency range with no default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Requests.CPUFrequency = cpuFrequencyRange("1GHz", "", "")
		}, "a bounded range requires a default"),
	)

	vgpus := func(names ...string) []vmopv1.VGPUDevice {
		var devices []vmopv1.VGPUDevice
		for i, name := range names {
			devices = append(devices, vmopv1.VGPUDevice{Name: fmt.Sprintf("gpu%d", i), ProfileName: name})
		}
		return devices
	}

	DescribeTable("class device schema", validateAllocation,
		Entry("accepts no device policies", func(class *vmopv1.VirtualMachineClass) {}, ""),
		Entry("accepts one device for each item, including several of one profile", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{Default: vgpus("profile-a", "profile-a")}
			class.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Default: []vmopv1.DynamicDirectPathIODevice{
					{Name: "ddpio0", VendorID: 1, DeviceID: 2},
					{Name: "ddpio1", VendorID: 1, DeviceID: 2},
					{Name: "ddpio2", VendorID: 1, DeviceID: 2, CustomLabel: "label"},
				},
			}
		}, ""),
		Entry("accepts constraints with no default devices", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Count:   &vmopv1.CountRange{Min: ptr.To[int32](1), Max: ptr.To[int32](4)},
				Allowed: &[]vmopv1.VGPUDeviceAllowed{{VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("nvidia-a100-*")}, Count: &vmopv1.CountRange{Max: ptr.To[int32](1)}}},
				Denied:  []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To("nvidia-a100-10c")}},
			}
			class.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{{
					DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{VendorID: ptr.To[int64](0x8086), DeviceID: ptr.To[int64](0x1593)},
					Count:                            &vmopv1.CountRange{Max: ptr.To[int32](1)},
				}},
			}
		}, ""),
		Entry("accepts a default within the count", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Count:   &vmopv1.CountRange{Min: ptr.To[int32](2), Max: ptr.To[int32](2)},
				Default: vgpus("profile-a", "profile-b"),
			}
		}, ""),
		Entry("rejects a default above the count max", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Count:   &vmopv1.CountRange{Max: ptr.To[int32](1)},
				Default: vgpus("profile-a", "profile-b"),
			}
		}, "the default list must have at most count.max devices"),
		Entry("rejects a default below the count min", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Count:   &vmopv1.CountRange{Min: ptr.To[int32](2)},
				Default: []vmopv1.DynamicDirectPathIODevice{{Name: "ddpio0", VendorID: 1, DeviceID: 2}},
			}
		}, "the default list must have at least count.min devices"),
		Entry("accepts network interface defaults within the count", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
				Count: &vmopv1.CountRange{Min: ptr.To[int32](1), Max: ptr.To[int32](4)},
				Default: []vmopv1.VirtualMachineNetworkInterfaceTemplate{
					{Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3},
					{Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3, VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{UPTv2Enabled: ptr.To(true)}},
				},
			}
		}, ""),
		Entry("rejects network interface defaults above the count max", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
				Count:   &vmopv1.CountRange{Max: ptr.To[int32](1)},
				Default: []vmopv1.VirtualMachineNetworkInterfaceTemplate{{}, {}},
			}
		}, "the default list must have at most count.max interfaces"),
		Entry("rejects network interface defaults below the count min", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
				Count:   &vmopv1.CountRange{Min: ptr.To[int32](2)},
				Default: []vmopv1.VirtualMachineNetworkInterfaceTemplate{{}},
			}
		}, "the default list must have at least count.min interfaces"),
		Entry("accepts the CPU and NUMA policies that are new in v1alpha6", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				ReservationLockedToMax: &vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(false)},
				Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
					NUMAFixedAutoAffinityEnabled: &vmopv1.BoolPolicy{Default: ptr.To(true)},
					ExposeVNUMAOnCPUHotAdd:       &vmopv1.BoolPolicy{AllowOverride: ptr.To(true)},
				},
			}
		}, ""),
		Entry("rejects a fixed CPU reservationLockedToMax without a default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				ReservationLockedToMax: &vmopv1.BoolPolicy{AllowOverride: ptr.To(false)},
			}
		}, "a fixed boolean requires a default"),
		Entry("rejects a fixed numaFixedAutoAffinityEnabled without a default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
					NUMAFixedAutoAffinityEnabled: &vmopv1.BoolPolicy{AllowOverride: ptr.To(false)},
				},
			}
		}, "a fixed boolean requires a default"),
		Entry("accepts defaults for the VM fields that shipped in v1alpha5", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				ChangeBlockTracking:           &vmopv1.ChangeBlockTrackingPolicy{Default: ptr.To(true)},
				BootDiskCapacity:              &vmopv1.BootDiskCapacityPolicy{Default: ptr.To(resource.MustParse("20Gi"))},
				DefaultVolumeProvisioningMode: &vmopv1.VolumeProvisioningModePolicy{Default: vmopv1.VolumeProvisioningModeThin},
			}
			class.Spec.BootOptions = &vmopv1.VirtualMachineClassBootOptionsPolicy{
				BootDelay:           &vmopv1.BootDelayPolicy{Default: &metav1.Duration{Duration: 5 * time.Second}},
				Firmware:            &vmopv1.FirmwarePolicy{Default: vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI},
				NetworkBootProtocol: &vmopv1.NetworkBootProtocolPolicy{Default: vmopv1.VirtualMachineBootOptionsNetworkBootProtocolIP6},
				BootRetry:           &vmopv1.BootRetryPolicy{Default: vmopv1.VirtualMachineBootOptionsBootRetryEnabled},
				BootRetryDelay:      &vmopv1.BootRetryDelayPolicy{Default: &metav1.Duration{Duration: time.Minute}},
				EFISecureBoot:       &vmopv1.EFISecureBootPolicy{Default: vmopv1.VirtualMachineBootOptionsEFISecureBootEnabled},
			}
		}, ""),
		Entry("rejects an unknown firmware default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.BootOptions = &vmopv1.VirtualMachineClassBootOptionsPolicy{
				Firmware: &vmopv1.FirmwarePolicy{Default: "uefi"},
			}
		}, "Unsupported value"),
		Entry("rejects an unknown network boot protocol default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.BootOptions = &vmopv1.VirtualMachineClassBootOptionsPolicy{
				NetworkBootProtocol: &vmopv1.NetworkBootProtocolPolicy{Default: "IP5"},
			}
		}, "Unsupported value"),
		Entry("accepts those fields listed with no default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				ChangeBlockTracking:           &vmopv1.ChangeBlockTrackingPolicy{},
				BootDiskCapacity:              &vmopv1.BootDiskCapacityPolicy{},
				DefaultVolumeProvisioningMode: &vmopv1.VolumeProvisioningModePolicy{},
			}
			class.Spec.BootOptions = &vmopv1.VirtualMachineClassBootOptionsPolicy{
				BootDelay:      &vmopv1.BootDelayPolicy{},
				BootRetry:      &vmopv1.BootRetryPolicy{},
				BootRetryDelay: &vmopv1.BootRetryDelayPolicy{},
				EFISecureBoot:  &vmopv1.EFISecureBootPolicy{},
			}
		}, ""),
		Entry("rejects a zero bootDiskCapacity default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				BootDiskCapacity: &vmopv1.BootDiskCapacityPolicy{Default: ptr.To(resource.MustParse("0"))},
			}
		}, "default must be greater than zero"),
		Entry("rejects an unknown provisioning mode default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
				DefaultVolumeProvisioningMode: &vmopv1.VolumeProvisioningModePolicy{Default: "Bogus"},
			}
		}, "Unsupported value"),
		Entry("rejects a negative bootDelay default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.BootOptions = &vmopv1.VirtualMachineClassBootOptionsPolicy{
				BootDelay: &vmopv1.BootDelayPolicy{Default: &metav1.Duration{Duration: -time.Second}},
			}
		}, "default must not be negative"),
		Entry("rejects an unknown efiSecureBoot default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.BootOptions = &vmopv1.VirtualMachineClassBootOptionsPolicy{
				EFISecureBoot: &vmopv1.EFISecureBootPolicy{Default: "Bogus"},
			}
		}, "Unsupported value"),
		Entry("rejects an unknown bootRetry default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.BootOptions = &vmopv1.VirtualMachineClassBootOptionsPolicy{
				BootRetry: &vmopv1.BootRetryPolicy{Default: "Bogus"},
			}
		}, "Unsupported value"),
		Entry("rejects a bootRetryDelay default without a bootRetry default of Enabled", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.BootOptions = &vmopv1.VirtualMachineClassBootOptionsPolicy{
				BootRetry:      &vmopv1.BootRetryPolicy{Default: vmopv1.VirtualMachineBootOptionsBootRetryDisabled},
				BootRetryDelay: &vmopv1.BootRetryDelayPolicy{Default: &metav1.Duration{Duration: time.Minute}},
			}
		}, "a bootRetryDelay default requires a bootRetry default of Enabled"),
		Entry("rejects a bootRetryDelay default with no bootRetry default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.BootOptions = &vmopv1.VirtualMachineClassBootOptionsPolicy{
				BootRetryDelay: &vmopv1.BootRetryDelayPolicy{Default: &metav1.Duration{Duration: time.Minute}},
			}
		}, "a bootRetryDelay default requires a bootRetry default of Enabled"),
		Entry("accepts a Custom shares default with a value", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
				CPU: &vmopv1.VirtualMachineClassSharesPolicy{
					Level: &vmopv1.EnumPolicy{Default: ptr.To(string(vmopv1.SharesLevelCustom)), Allowed: &[]string{string(vmopv1.SharesLevelNormal), string(vmopv1.SharesLevelCustom)}},
					Value: &vmopv1.SharesValueRange{Min: ptr.To[int32](100), Max: ptr.To[int32](5000), Default: ptr.To[int32](4000)},
				},
				Memory: &vmopv1.VirtualMachineClassSharesPolicy{
					Level: &vmopv1.EnumPolicy{Default: ptr.To(string(vmopv1.SharesLevelHigh))},
				},
			}
		}, ""),
		Entry("accepts shares value bounds without a default when the level default is not Custom", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
				CPU: &vmopv1.VirtualMachineClassSharesPolicy{
					Level: &vmopv1.EnumPolicy{Default: ptr.To(string(vmopv1.SharesLevelNormal)), Allowed: &[]string{string(vmopv1.SharesLevelNormal), string(vmopv1.SharesLevelCustom)}},
					Value: &vmopv1.SharesValueRange{Min: ptr.To[int32](100), Max: ptr.To[int32](5000)},
				},
			}
		}, ""),
		Entry("rejects an unknown shares level default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
				Memory: &vmopv1.VirtualMachineClassSharesPolicy{Level: &vmopv1.EnumPolicy{Default: ptr.To("Bogus")}},
			}
		}, "level default must be one of"),
		Entry("rejects a shares level default that is not allowed", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
				CPU: &vmopv1.VirtualMachineClassSharesPolicy{
					Level: &vmopv1.EnumPolicy{Default: ptr.To(string(vmopv1.SharesLevelLow)), Allowed: &[]string{string(vmopv1.SharesLevelNormal)}},
				},
			}
		}, "default must be allowed"),
		Entry("rejects an unknown allowed shares level", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
				CPU: &vmopv1.VirtualMachineClassSharesPolicy{Level: &vmopv1.EnumPolicy{Allowed: &[]string{"Bogus"}, Default: ptr.To(string(vmopv1.SharesLevelHigh))}},
			}
		}, "allowed levels must be"),
		Entry("rejects a shares value default when the level default is not Custom", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
				CPU: &vmopv1.VirtualMachineClassSharesPolicy{
					Level: &vmopv1.EnumPolicy{Default: ptr.To(string(vmopv1.SharesLevelHigh))},
					Value: &vmopv1.SharesValueRange{Default: ptr.To[int32](4000)},
				},
			}
		}, "a value default requires a level default of Custom"),
		Entry("rejects a Custom shares level default without a value default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
				CPU: &vmopv1.VirtualMachineClassSharesPolicy{Level: &vmopv1.EnumPolicy{Default: ptr.To(string(vmopv1.SharesLevelCustom))}},
			}
		}, "a level default of Custom requires a value default"),
		Entry("rejects a shares value when Custom is not an allowed level", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
				CPU: &vmopv1.VirtualMachineClassSharesPolicy{
					Level: &vmopv1.EnumPolicy{Default: ptr.To(string(vmopv1.SharesLevelNormal)), Allowed: &[]string{string(vmopv1.SharesLevelNormal), string(vmopv1.SharesLevelHigh)}},
					Value: &vmopv1.SharesValueRange{Min: ptr.To[int32](100)},
				},
			}
		}, "a value requires Custom to be an allowed level"),
		Entry("rejects a nonpositive shares value", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
				CPU: &vmopv1.VirtualMachineClassSharesPolicy{
					Level: &vmopv1.EnumPolicy{Default: ptr.To(string(vmopv1.SharesLevelCustom))},
					Value: &vmopv1.SharesValueRange{Default: ptr.To[int32](0)},
				},
			}
		}, "default must be positive"),
		Entry("rejects a shares value default outside its bounds", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
				CPU: &vmopv1.VirtualMachineClassSharesPolicy{
					Level: &vmopv1.EnumPolicy{Default: ptr.To(string(vmopv1.SharesLevelCustom))},
					Value: &vmopv1.SharesValueRange{Max: ptr.To[int32](1000), Default: ptr.To[int32](2000)},
				},
			}
		}, "default must not exceed max"),
		Entry("accepts enableUVM on a vGPU default and on an allowed entry", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "gpu-a", EnableUVM: ptr.To(true)}},
				Allowed: &[]vmopv1.VGPUDeviceAllowed{{
					VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("gpu-*")},
					EnableUVM:         &vmopv1.BoolPolicy{Default: ptr.To(false), AllowOverride: ptr.To(false)},
				}},
			}
		}, ""),
		Entry("rejects a fixed enableUVM without a default", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{{
					VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("gpu-*")},
					EnableUVM:         &vmopv1.BoolPolicy{AllowOverride: ptr.To(false)},
				}},
			}
		}, "a fixed boolean requires a default"),
		Entry("rejects a network interface count max above the VM API cap", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
				Count: &vmopv1.CountRange{Max: ptr.To[int32](11)},
			}
		}, "a VM can have at most 10 network interfaces"),
		Entry("rejects a network interface count min above the VM API cap", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
				Count: &vmopv1.CountRange{Min: ptr.To[int32](11)},
			}
		}, "a VM can have at most 10 network interfaces"),
		Entry("rejects a default network interface with an unknown type", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
				Default: []vmopv1.VirtualMachineNetworkInterfaceTemplate{{Type: "Bogus"}},
			}
		}, "Unsupported value"),
		Entry("rejects a negative default network interface vnumaNodeID", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
				Default: []vmopv1.VirtualMachineNetworkInterfaceTemplate{{VNUMANodeID: ptr.To[int32](-1)}},
			}
		}, "should be greater than or equal to 0"),
		Entry("rejects default network interface vmxnet3 tuning on another type", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Network.Interfaces = &vmopv1.NetworkInterfaceListPolicy{
				Default: []vmopv1.VirtualMachineNetworkInterfaceTemplate{{
					Type:    vmopv1.VirtualMachineNetworkInterfaceTypeE1000,
					VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{UPTv2Enabled: ptr.To(true)},
				}},
			}
		}, "vmxnet3 tuning fields require interface type VMXNet3"),
		Entry("rejects a count min above its max", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Count: &vmopv1.CountRange{Min: ptr.To[int32](3), Max: ptr.To[int32](2)},
			}
		}, "min must not exceed max"),
		Entry("rejects a negative entry count", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Allowed: &[]vmopv1.VGPUDeviceAllowed{{Count: &vmopv1.CountRange{Min: ptr.To[int32](-1)}}},
			}
		}, "spec.hardware.vGPUs.allowed[0].count.min"),
		Entry("rejects duplicate device names", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "a"}, {Name: "gpu0", ProfileName: "b"}},
			}
		}, "Duplicate value"),
		Entry("rejects an empty device name", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{ProfileName: "a"}},
			}
		}, "spec.hardware.vGPUs.default[0].name"),
		Entry("rejects a device name that is not a DNS label", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Default: []vmopv1.DynamicDirectPathIODevice{{Name: "Not_A_Label", VendorID: 1, DeviceID: 2}},
			}
		}, "spec.hardware.dynamicDirectPathIODevices.default[0].name"),
		Entry("accepts DirectPath I/O IDs up to 65535", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Default: []vmopv1.DynamicDirectPathIODevice{{Name: "ddpio0", VendorID: 65535, DeviceID: 0}},
				Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{{
					DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{VendorID: ptr.To[int64](65535)},
				}},
			}
		}, ""),
		Entry("rejects a DirectPath I/O vendor ID above 65535", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Default: []vmopv1.DynamicDirectPathIODevice{{Name: "ddpio0", VendorID: 65536, DeviceID: 1}},
			}
		}, "spec.hardware.dynamicDirectPathIODevices.default[0].vendorID"),
		Entry("rejects a negative DirectPath I/O device ID", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Default: []vmopv1.DynamicDirectPathIODevice{{Name: "ddpio0", VendorID: 1, DeviceID: -1}},
			}
		}, "spec.hardware.dynamicDirectPathIODevices.default[0].deviceID"),
		Entry("rejects a matcher device ID above 65535", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Denied: []vmopv1.DynamicDirectPathIODeviceMatcher{{DeviceID: ptr.To[int64](65536)}},
			}
		}, "spec.hardware.dynamicDirectPathIODevices.denied[0].deviceID"),
		Entry("rejects a malformed profile name pattern", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Denied: []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To("nvidia-[a100")}},
			}
		}, "syntax error in pattern"),
		Entry("rejects an empty default vGPU profile name", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: ""}},
			}
		}, "spec.hardware.vGPUs.default[0].profileName"),
		Entry("rejects an empty vGPU profile name matcher", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Denied: []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To("")}},
			}
		}, "spec.hardware.vGPUs.denied[0].profileName"),
		Entry("accepts the Nvidia vGPU type", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "p", Type: vmopv1.VirtualMachineVGPUTypeNVIDIA}},
			}
		}, ""),
		Entry("rejects an unsupported vGPU type", func(class *vmopv1.VirtualMachineClass) {
			class.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "p", Type: "Amd"}},
			}
		}, "spec.hardware.vGPUs.default[0].type"),
	)

	It("defaults the vGPU type to Nvidia", func() {
		ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
			Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "p"}},
		}
		Expect(ctx.Client.Create(ctx, ctx.vmClass)).To(Succeed())
		got := &vmopv1.VirtualMachineClass{}
		Expect(ctx.Client.Get(ctx, ctrlclient.ObjectKeyFromObject(ctx.vmClass), got)).To(Succeed())
		Expect(got.Spec.Hardware.VGPUs.Default[0].Type).To(Equal(vmopv1.VirtualMachineVGPUTypeNVIDIA))
	})

	// An unset allowed list allows any device and an empty one allows none, so
	// the two must stay apart through the API server and a Go client.
	It("keeps an empty allowed list apart from an unset one", func() {
		ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
			Allowed: &[]vmopv1.VGPUDeviceAllowed{},
		}
		ctx.vmClass.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
			Denied: []vmopv1.DynamicDirectPathIODeviceMatcher{{VendorID: ptr.To[int64](1)}},
		}
		Expect(ctx.Client.Create(ctx, ctx.vmClass)).To(Succeed())
		got := &vmopv1.VirtualMachineClass{}
		Expect(ctx.Client.Get(ctx, ctrlclient.ObjectKeyFromObject(ctx.vmClass), got)).To(Succeed())
		Expect(got.Spec.Hardware.VGPUs.Allowed).ToNot(BeNil())
		Expect(*got.Spec.Hardware.VGPUs.Allowed).To(BeEmpty())
		Expect(got.Spec.Hardware.DynamicDirectPathIODevices.Allowed).To(BeNil())
	})

	// The webhook skips device checks when the policy is semantically
	// unchanged, and apiequality.Semantic treats a nil and an empty default
	// alike. The schema still checks an explicit empty default against
	// count.min, so the skip opens no gap.
	It("rejects an update from no default to an empty default below count.min", func() {
		ctx.vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
			Count: &vmopv1.CountRange{Min: ptr.To[int32](1)},
		}
		Expect(ctx.Client.Create(ctx, ctx.vmClass)).To(Succeed())
		obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(ctx.vmClass)
		Expect(err).ToNot(HaveOccurred())
		class := &unstructured.Unstructured{Object: obj}
		class.SetAPIVersion(vmopv1.GroupVersion.String())
		class.SetKind("VirtualMachineClass")
		Expect(unstructured.SetNestedSlice(class.Object, []any{}, "spec", "hardware", "vGPUs", "default")).To(Succeed())
		Expect(ctx.Client.Update(ctx, class)).To(MatchError(ContainSubstring(
			"the default list must have at least count.min devices")))
	})

	// A v1alpha6 class may list two vGPUs of one profile, but the older API
	// versions key their vGPU list by profile name. The API server enforces
	// that at admission for a write through an older version, so a client of
	// an older version cannot write back a class with two devices of one
	// profile, even unchanged. This pins that known limit of the older
	// schemas; the conversion itself keeps both devices (api/test).
	It("rejects an older API version write with two vGPUs of one profile", func() {
		class := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "vmoperator.vmware.com/v1alpha5",
			"kind":       "VirtualMachineClass",
			"metadata":   map[string]any{"generateName": "legacy-", "namespace": ctx.Namespace},
			"spec": map[string]any{"hardware": map[string]any{
				"cpus":   int64(2),
				"memory": "1Gi",
				"devices": map[string]any{"vgpuDevices": []any{
					map[string]any{"profileName": "profile-a"},
					map[string]any{"profileName": "profile-a"},
				}},
			}},
		}}
		Expect(ctx.Client.Create(ctx, class)).To(MatchError(ContainSubstring("spec.hardware.devices.vgpuDevices[1]: Duplicate value")))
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

func intgTestsIdentity() {
	var (
		ctx   *intgValidatingWebhookContext
		class *vmopv1.VirtualMachineClass
	)

	BeforeEach(func() {
		ctx = newIntgValidatingWebhookContext()
		class = ctx.vmClass.DeepCopy()
		class.GenerateName = ""
		class.Name = "gold"
	})

	AfterEach(func() {
		ctx = nil
	})

	// update re-reads the class, applies fn and writes it back.
	update := func(fn func(*vmopv1.VirtualMachineClass)) error {
		current := &vmopv1.VirtualMachineClass{}
		ExpectWithOffset(1, ctx.Client.Get(ctx, ctrlclient.ObjectKeyFromObject(class), current)).To(Succeed())
		fn(current)
		return ctx.Client.Update(ctx, current)
	}

	When("a class has no id or name", func() {
		BeforeEach(func() {
			Expect(ctx.Client.Create(ctx, class)).To(Succeed())
		})

		It("accepts setting them once", func() {
			Expect(update(func(c *vmopv1.VirtualMachineClass) {
				c.Spec.ExternalID, c.Spec.Name = "abc123", "gold"
			})).To(Succeed())
		})
	})

	When("a class has an id and name", func() {
		BeforeEach(func() {
			class.Spec.ExternalID, class.Spec.Name = "abc123", "gold"
			Expect(ctx.Client.Create(ctx, class)).To(Succeed())
		})

		It("accepts an update that leaves them alone", func() {
			Expect(update(func(c *vmopv1.VirtualMachineClass) {
				c.Spec.Description = "changed"
			})).To(Succeed())
		})

		It("rejects changing the id", func() {
			Expect(update(func(c *vmopv1.VirtualMachineClass) {
				c.Spec.ExternalID = "other"
			})).To(MatchError(ContainSubstring("spec.externalID is immutable once set (current value abc123)")))
		})

		It("rejects clearing the id", func() {
			Expect(update(func(c *vmopv1.VirtualMachineClass) {
				c.Spec.ExternalID = ""
			})).To(MatchError(ContainSubstring("spec.externalID is immutable once set")))
		})

		It("rejects changing the name", func() {
			Expect(update(func(c *vmopv1.VirtualMachineClass) {
				c.Spec.Name = "silver"
			})).To(MatchError(ContainSubstring("spec.name is immutable once set")))
		})
	})

	DescribeTable("a class id or name that is not a DNS subdomain or is too long",
		func(id, name string) {
			class.Spec.ExternalID, class.Spec.Name = id, name
			Expect(ctx.Client.Create(ctx, class)).To(MatchError(ContainSubstring("spec.")))
		},
		Entry("uppercase and underscore id", "Not_A_DNS_Name", ""),
		Entry("empty label in id", "a..b", ""),
		Entry("label that starts with a dash in name", "", "a.-b"),
		Entry("id over 200 characters", strings.Repeat("a", 201), ""),
		Entry("name over 63 characters", "", strings.Repeat("a", 64)),
	)

	It("accepts an id of 200 characters and a name of 63", func() {
		class.Name = strings.Repeat("n", 63)
		class.Spec.ExternalID, class.Spec.Name = strings.Repeat("i", 200), class.Name
		Expect(ctx.Client.Create(ctx, class)).To(Succeed())
	})

	It("accepts an id scoped with dots", func() {
		const uuid = "0b7c2f0e-6a53-4c0e-9d0b-3f1f5a6b7c8d"
		class.Spec.ExternalID = "provider." + uuid + ".tenant." + uuid + ".gold"
		Expect(ctx.Client.Create(ctx, class)).To(Succeed())
	})

	When("a class outside the system namespace has a name other than metadata.name", func() {
		It("rejects it", func() {
			class.Spec.Name = "silver"
			Expect(ctx.Client.Create(ctx, class)).To(MatchError(ContainSubstring("spec.name")))
		})
	})
}

func intgTestsZones() {
	var (
		ctx   *intgValidatingWebhookContext
		class *vmopv1.VirtualMachineClass
	)

	BeforeEach(func() {
		ctx = newIntgValidatingWebhookContext()
		class = ctx.vmClass.DeepCopy()
		class.GenerateName = ""
		class.Name = "gold"
	})

	AfterEach(func() {
		ctx = nil
	})

	get := func() *vmopv1.VirtualMachineClass {
		GinkgoHelper()
		current := &vmopv1.VirtualMachineClass{}
		Expect(ctx.Client.Get(ctx, ctrlclient.ObjectKeyFromObject(class), current)).To(Succeed())
		return current
	}

	// write stores spec with CreateOrUpdate, as the writer of a namespace copy
	// does.
	write := func(spec vmopv1.VirtualMachineClassSpec) controllerutil.OperationResult {
		GinkgoHelper()
		obj := &vmopv1.VirtualMachineClass{}
		obj.Namespace, obj.Name = class.Namespace, class.Name
		result, err := controllerutil.CreateOrUpdate(ctx, ctx.Client, obj, func() error {
			obj.Spec = *spec.DeepCopy()
			return nil
		})
		Expect(err).ToNot(HaveOccurred())
		return result
	}

	DescribeTable("stores the zones and keeps them through an older version",
		func(before, zones *[]string) {
			class.Spec.Zones = before
			Expect(write(class.Spec)).To(Equal(controllerutil.OperationResultCreated))
			Expect(get().Spec.Zones).To(Equal(before))

			class.Spec.Zones = zones
			Expect(write(class.Spec)).To(Equal(controllerutil.OperationResultUpdated))
			current := get()
			Expect(current.Spec.Zones).To(Equal(zones))

			// Convert the stored class to v1alpha5, edit it there and write
			// the result back.
			older := &vmopv1a5.VirtualMachineClass{}
			Expect(older.ConvertFrom(current)).To(Succeed())
			older.Spec.Description = "older writer"
			data, err := json.Marshal(older)
			Expect(err).ToNot(HaveOccurred())
			older = &vmopv1a5.VirtualMachineClass{}
			Expect(json.Unmarshal(data, older)).To(Succeed())
			converted := &vmopv1.VirtualMachineClass{}
			Expect(older.ConvertTo(converted)).To(Succeed())

			Expect(write(converted.Spec)).To(Equal(controllerutil.OperationResultUpdated))
			current = get()
			Expect(current.Spec.Zones).To(Equal(zones))
			Expect(current.Spec.Description).To(Equal("older writer"))
		},
		Entry("a list to unset", &[]string{"zone-a"}, nil),
		Entry("unset to empty", nil, &[]string{}),
		Entry("empty to a list", &[]string{}, &[]string{"zone-b", "zone-a.example"}),
	)

	DescribeTable("rejects invalid zones",
		func(zones []string, message string) {
			class.Spec.Zones = &zones
			Expect(ctx.Client.Create(ctx, class)).To(MatchError(And(
				ContainSubstring("spec.zones"), ContainSubstring(message))))
		},
		Entry("duplicate", []string{"zone-a", "zone-a"}, "Duplicate value"),
		Entry("empty name", []string{""}, "at least 1 chars long"),
		Entry("uppercase name", []string{"Zone-A"}, "should match"),
		Entry("name over 253 characters", []string{strings.Repeat("a", 254)}, "may not be more than 253"),
		Entry("too many", zoneNames(65), "must have at most 64 items"),
	)

	It("accepts the maximum number of zones", func() {
		class.Spec.Zones = ptr.To(zoneNames(64))
		Expect(ctx.Client.Create(ctx, class)).To(Succeed())
	})
}

func zoneNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("zone-%d", i)
	}
	return names
}
