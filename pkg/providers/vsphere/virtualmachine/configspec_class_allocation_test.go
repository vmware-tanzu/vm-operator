// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine_test

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vimtypes "github.com/vmware/govmomi/vim25/types"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

// The expected allocations in this table are what the provider sent for each
// v1alpha5 class before conversion moved ConfigSpec allocations to the typed
// class resources. Moving them must not change any of these.
var _ = Describe("CreateConfigSpec for a legacy class allocation", func() {

	// hostMHz is the minimum host CPU frequency that resolves legacy cores.
	const hostMHz = 2000

	type policy struct {
		cpu, memory string
	}

	alloc := func(
		level vimtypes.SharesLevel,
		shares int32,
		reservation, limit *int64) *vimtypes.ResourceAllocationInfo {

		return &vimtypes.ResourceAllocationInfo{
			Shares:      &vimtypes.SharesInfo{Level: level, Shares: shares},
			Reservation: reservation,
			Limit:       limit,
		}
	}
	normal := func(reservation, limit *int64) *vimtypes.ResourceAllocationInfo {
		return alloc(vimtypes.SharesLevelNormal, 0, reservation, limit)
	}
	i := ptr.To[int64]
	def := func() *vimtypes.ResourceAllocationInfo { return normal(i(0), i(-1)) }

	quantity := func(s string) resource.Quantity {
		if s == "" {
			return resource.Quantity{}
		}
		return resource.MustParse(s)
	}

	// convert converts a v1alpha5 class up and, as the class mutation webhook
	// does, resolves its legacy CPU cores.
	convert := func(configSpec string, requests, limits policy) *vmopv1.VirtualMachineClass {
		src := &vmopv1a5.VirtualMachineClass{
			ObjectMeta: metav1.ObjectMeta{Name: "class", Namespace: "ns"},
		}
		if configSpec != "" {
			src.Spec.ConfigSpec = json.RawMessage(configSpec)
		}
		src.Spec.Policies.Resources.Requests = vmopv1a5.VirtualMachineResourceSpec{
			Cpu: quantity(requests.cpu), Memory: quantity(requests.memory),
		}
		src.Spec.Policies.Resources.Limits = vmopv1a5.VirtualMachineResourceSpec{
			Cpu: quantity(limits.cpu), Memory: quantity(limits.memory),
		}
		dst := &vmopv1.VirtualMachineClass{}
		Expect(src.ConvertTo(dst)).To(Succeed())

		legacy := vmopv1.ParseClassLegacyCPU(dst.Annotations)
		resolve := func(cores string, freq **vmopv1.CPUFrequencyRange, mhz *int64) {
			if cores == "" {
				return
			}
			*freq = vmopv1.FixedClassCPUFrequency(
				vmopv1.ClassCPUCoresToFrequency(resource.MustParse(cores), hostMHz))
			*mhz = hostMHz
		}
		resolve(legacy.Requests.Cores, &dst.Spec.Resources.Requests.CPUFrequency, &legacy.Requests.MHz)
		resolve(legacy.Limits.Cores, &dst.Spec.Resources.Limits.CPUFrequency, &legacy.Limits.MHz)
		vmopv1.SetClassLegacyCPU(&dst.ObjectMeta, legacy)
		return dst
	}

	createConfigSpec := func(spec vmopv1.VirtualMachineClassSpec) vimtypes.VirtualMachineConfigSpec {
		ctx := pkgcfg.NewContextWithDefaultConfig()
		classConfigSpec, err := virtualmachine.ClassConfigSpecFromClassSpec(ctx, &spec)
		Expect(err).ToNot(HaveOccurred())
		vmCtx := pkgctx.VirtualMachineContext{
			Context: ctx,
			VM:      builder.DummyBasicVirtualMachine("vm", "ns"),
		}
		return virtualmachine.CreateConfigSpec(
			vmCtx, classConfigSpec, spec, vmopv1.VirtualMachineImageStatus{})
	}

	// createResizeConfigSpec builds the desired ConfigSpec the way the provider
	// does for an existing VM.
	createResizeConfigSpec := func(spec vmopv1.VirtualMachineClassSpec) vimtypes.VirtualMachineConfigSpec {
		ctx := pkgcfg.NewContextWithDefaultConfig()
		classConfigSpec, err := vsphere.GetProjectedVMClassConfigSpec(ctx, &spec)
		Expect(err).ToNot(HaveOccurred())
		vmCtx := pkgctx.VirtualMachineContext{
			Context: ctx,
			VM:      builder.DummyBasicVirtualMachine("vm", "ns"),
		}
		return virtualmachine.CreateConfigSpec(
			vmCtx, classConfigSpec, spec, vmopv1.VirtualMachineImageStatus{})
	}

	DescribeTable("sends the same CPU and memory allocation as before",
		func(
			configSpec string,
			requests, limits policy,
			cpu, memory *vimtypes.ResourceAllocationInfo) {

			class := convert(configSpec, requests, limits)
			out := createConfigSpec(class.Spec)
			Expect(out.CpuAllocation).To(Equal(cpu))
			Expect(out.MemoryAllocation).To(Equal(memory))

			// Update and resize compare the VM with this ConfigSpec, and
			// resize syncs the VM spec from it, so it must not change either.
			out = createResizeConfigSpec(class.Spec)
			Expect(out.CpuAllocation).To(Equal(cpu))
			Expect(out.MemoryAllocation).To(Equal(memory))
		},
		Entry("no allocation anywhere",
			`{"_typeName":"VirtualMachineConfigSpec","numCPUs":2}`,
			policy{}, policy{}, def(), def()),
		Entry("configSpec reservation, limit, custom shares and expandableReservation",
			`{"_typeName":"VirtualMachineConfigSpec",`+
				`"cpuAllocation":{"_typeName":"ResourceAllocationInfo","reservation":1000,"limit":3000,`+
				`"expandableReservation":false,"shares":{"_typeName":"SharesInfo","shares":123,"level":"custom"}},`+
				`"memoryAllocation":{"_typeName":"ResourceAllocationInfo","reservation":512,"limit":2048,`+
				`"shares":{"_typeName":"SharesInfo","shares":0,"level":"high"}}}`,
			policy{}, policy{},
			&vimtypes.ResourceAllocationInfo{
				Reservation:           i(1000),
				Limit:                 i(3000),
				ExpandableReservation: ptr.To(false),
				Shares:                &vimtypes.SharesInfo{Level: vimtypes.SharesLevelCustom, Shares: 123},
			},
			alloc(vimtypes.SharesLevelHigh, 0, i(512), i(2048))),
		Entry("configSpec reservation only",
			`{"cpuAllocation":{"reservation":1000},"memoryAllocation":{"reservation":512}}`,
			policy{}, policy{}, normal(i(1000), i(-1)), normal(i(512), i(-1))),
		Entry("configSpec limit only",
			`{"cpuAllocation":{"limit":3000},"memoryAllocation":{"limit":2048}}`,
			policy{}, policy{}, normal(i(0), i(3000)), normal(i(0), i(2048))),
		Entry("configSpec shares only",
			`{"cpuAllocation":{"shares":{"shares":0,"level":"high"}}}`,
			policy{}, policy{},
			alloc(vimtypes.SharesLevelHigh, 0, i(0), i(-1)), def()),
		Entry("configSpec reservation 0 and limit -1",
			`{"cpuAllocation":{"reservation":0,"limit":-1},"memoryAllocation":{"reservation":0,"limit":-1}}`,
			policy{}, policy{}, def(), def()),
		Entry("configSpec limit 0",
			`{"cpuAllocation":{"reservation":500,"limit":0},"memoryAllocation":{"reservation":256,"limit":0}}`,
			policy{}, policy{}, normal(i(500), i(0)), normal(i(256), i(0))),
		Entry("configSpec limit -1 with no reservation",
			`{"cpuAllocation":{"limit":-1},"memoryAllocation":{"limit":-1}}`,
			policy{}, policy{}, def(), def()),
		Entry("configSpec reservation above its limit",
			`{"cpuAllocation":{"reservation":2000,"limit":1000},"memoryAllocation":{"reservation":512,"limit":256}}`,
			policy{}, policy{}, normal(i(2000), i(1000)), normal(i(512), i(256))),
		Entry("configSpec empty allocation",
			`{"cpuAllocation":{},"memoryAllocation":{}}`,
			policy{}, policy{}, def(), def()),
		Entry("policies request and limit",
			`{"_typeName":"VirtualMachineConfigSpec","numCPUs":2}`,
			policy{cpu: "1", memory: "1Gi"}, policy{cpu: "2", memory: "2Gi"},
			normal(i(2000), i(4000)), normal(i(1024), i(2048))),
		Entry("policies limit only",
			"",
			policy{}, policy{cpu: "2", memory: "2Gi"},
			normal(nil, i(4000)), normal(nil, i(2048))),
		Entry("policies request only",
			"",
			policy{cpu: "1", memory: "1Gi"}, policy{},
			normal(i(2000), i(-1)), normal(i(1024), i(-1))),
		Entry("both policies and configSpec",
			`{"cpuAllocation":{"reservation":7,"limit":9,"expandableReservation":true,`+
				`"shares":{"shares":123,"level":"custom"}},`+
				`"memoryAllocation":{"reservation":7,"limit":9,"shares":{"shares":0,"level":"high"}}}`,
			policy{cpu: "1", memory: "1Gi"}, policy{},
			normal(i(2000), i(-1)), normal(i(1024), i(-1))),
		Entry("policies limit -1 only, with a configSpec allocation",
			`{"cpuAllocation":{"reservation":100,"limit":3000},"memoryAllocation":{"reservation":128,"limit":2048}}`,
			policy{}, policy{cpu: "-1", memory: "-1"},
			normal(i(100), i(3000)), normal(i(128), i(2048))),
		Entry("policies limit -1 only, with no configSpec allocation",
			"",
			policy{}, policy{cpu: "-1", memory: "-1"}, def(), def()),
		Entry("policies memory and configSpec CPU",
			`{"cpuAllocation":{"reservation":100,"shares":{"shares":0,"level":"low"}}}`,
			policy{memory: "1Gi"}, policy{},
			alloc(vimtypes.SharesLevelLow, 0, i(100), i(-1)), normal(i(1024), i(-1))),
		Entry("policies CPU and configSpec memory",
			`{"memoryAllocation":{"limit":2048}}`,
			policy{cpu: "1"}, policy{},
			normal(i(2000), i(-1)), normal(i(0), i(2048))),
	)

	It("lays typed values over the class ConfigSpec allocation", func() {
		class := &vmopv1.VirtualMachineClass{}
		class.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec",` +
			`"cpuAllocation":{"shares":{"level":"custom","shares":123}},` +
			`"memoryAllocation":{"reservation":0,"expandableReservation":true}}`)
		class.Spec.Resources.Requests.CPUFrequency = vmopv1.FixedClassCPUFrequency(1000)
		class.Spec.Resources.Limits.Memory = vmopv1.FixedClassResource(resource.MustParse("2Gi"))

		out := createConfigSpec(class.Spec)
		Expect(out.CpuAllocation).To(Equal(
			alloc(vimtypes.SharesLevelCustom, 123, i(1000), i(-1))))
		Expect(out.MemoryAllocation).To(Equal(&vimtypes.ResourceAllocationInfo{
			Shares:                &vimtypes.SharesInfo{Level: vimtypes.SharesLevelNormal},
			Reservation:           i(0),
			Limit:                 i(2048),
			ExpandableReservation: ptr.To(true),
		}))
	})

	DescribeTable("takes devices from the same place as before",
		func(configSpec, cpu string) {
			class := convert(configSpec, policy{cpu: cpu}, policy{})
			class.Spec.Hardware.VGPUs = vmopv1.ClassVGPUPolicy(
				[]vmopv1.VGPUDevice{{ProfileName: "profile"}})
			Expect(createConfigSpec(class.Spec).DeviceChange).To(BeEmpty())
		},
		Entry("when the ConfigSpec held only an allocation",
			`{"cpuAllocation":{"reservation":1000}}`, ""),
		Entry("when policies.resources replaced the only allocation",
			`{"cpuAllocation":{"reservation":1000}}`, "1"),
	)

	// Unlike before, the ConfigSpec CPU allocation is not used while the
	// cores wait for the host CPU frequency.
	It("does not use the ConfigSpec CPU allocation for unresolved cores", func() {
		src := &vmopv1a5.VirtualMachineClass{}
		src.Spec.ConfigSpec = json.RawMessage(
			`{"cpuAllocation":{"reservation":1000,"limit":3000}}`)
		src.Spec.Policies.Resources.Requests.Cpu = resource.MustParse("1")
		class := &vmopv1.VirtualMachineClass{}
		Expect(src.ConvertTo(class)).To(Succeed())

		Expect(createConfigSpec(class.Spec).CpuAllocation).To(Equal(def()))
	})
})
