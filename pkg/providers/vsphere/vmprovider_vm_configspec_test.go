// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/vmware/govmomi/vapi/tags"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/client"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/google/uuid"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func vmConfigSpecTests() {
	var (
		parentCtx   context.Context
		initObjects []client.Object
		testConfig  builder.VCSimTestConfig
		ctx         *builder.TestContextForVCSim
		vmProvider  providers.VirtualMachineProviderInterface
		nsInfo      builder.WorkloadNamespaceInfo

		vm                   *vmopv1.VirtualMachine
		vmClass              *vmopv1.VirtualMachineClass
		skipCreateOrUpdateVM bool

		vcVM       *object.VirtualMachine
		configSpec *vimtypes.VirtualMachineConfigSpec
		ethCard    vimtypes.VirtualEthernetCard
	)

	BeforeEach(func() {
		parentCtx = newVMTestParentContext()
		testConfig = newVMTestConfig()

		vmClass, vm = newVMTestObjects("test-vm")

		testConfig.WithNetworkConfig = builder.NetworkConfigNamed

		ethCard = vimtypes.VirtualEthernetCard{
			VirtualDevice: vimtypes.VirtualDevice{
				Key: 4000,
				DeviceInfo: &vimtypes.Description{
					Label:   "test-configspec-nic-label",
					Summary: "VM Network",
				},
				SlotInfo: &vimtypes.VirtualDevicePciBusSlotInfo{
					VirtualDeviceBusSlotInfo: vimtypes.VirtualDeviceBusSlotInfo{},
					PciSlotNumber:            32,
				},
				ControllerKey: 100,
			},
			AddressType: string(vimtypes.VirtualEthernetCardMacTypeManual),
			MacAddress:  "00:0c:29:93:d7:27",
			ResourceAllocation: &vimtypes.VirtualEthernetCardResourceAllocation{
				Reservation: ptr.To[int64](42),
			},
		}
	})

	JustBeforeEach(func() {
		ctx, vmProvider, nsInfo = setupVMTest(
			parentCtx, testConfig, vmClass, vm, initObjects...)

		if configSpec != nil {
			var w bytes.Buffer
			enc := vimtypes.NewJSONEncoder(&w)
			Expect(enc.Encode(configSpec)).To(Succeed())

			// Update the VM Class with the XML.
			vmClass.Spec.ConfigSpec = w.Bytes()
			Expect(ctx.Client.Update(ctx, vmClass)).To(Succeed())
		}

		vm.Spec.Network.Disabled = false
		vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
			{
				Name:    "eth0",
				Network: &vmopv1common.PartialObjectRef{Name: dvpgName},
			},
		}

		if !skipCreateOrUpdateVM {
			var err error
			vcVM, err = createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
			Expect(err).ToNot(HaveOccurred())
		}
	})

	AfterEach(func() {
		vcVM = nil
		configSpec = nil

		vmTestAfterEach(ctx, vm)

		vmClass = nil
		vm = nil
		skipCreateOrUpdateVM = false

		ctx = nil
		initObjects = nil
		vmProvider = nil
		nsInfo = builder.WorkloadNamespaceInfo{}
	})

	Context("local affinity create", func() {
		BeforeEach(func() {
			skipCreateOrUpdateVM = true
			pkgcfg.SetContext(parentCtx, func(cfg *pkgcfg.Config) {
				cfg.Features.TaggingAPI = false
				cfg.Features.VMAffinityDuringExecution = true
				cfg.Features.VMHardAffinityDuringExecution = true
			})
			vm.Labels = map[string]string{"app": "nginx"}
		})
		DescribeTable("applies affinity create policies and tags", func(anti, mutable bool) {
			pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
				c.Features.TaggingAPI = false
				c.Features.VMAffinityDuringExecution = true
				c.Features.VMHardAffinityDuringExecution = mutable
			})
			vm.Labels = map[string]string{"app": "nginx"}
			terms := []vmopv1.VMAffinityTerm{{TopologyKey: corev1.LabelHostname, LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "nginx"}}}}
			vm.Spec.Affinity = &vmopv1.AffinitySpec{VMAffinity: &vmopv1.VMAffinitySpec{PreferredDuringSchedulingPreferredDuringExecution: terms}}
			// The original tag name follows the feature enablement: prefixed
			// when VMHardAffinityDuringExecution is on, bare key:value otherwise.
			constraints := virtualmachine.CalculateAffinityOpts(ctx, vm, false, nil)
			Expect(constraints.ConfigureTagPrefix).To(Equal(mutable))
			Expect(constraints.ConfigureHashedTags).To(Equal(mutable))
			original := "app:nginx"
			if constraints.ConfigureTagPrefix {
				original = virtualmachine.TagName("app", "nginx")
			}
			expected := []string{original, "vmoperator:af-pds-pde-host-0d65cedea5c5987a-app:nginx"}
			if anti {
				vm.Spec.Affinity = &vmopv1.AffinitySpec{VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{PreferredDuringSchedulingPreferredDuringExecution: terms}}
				policyHash, err := virtualmachine.NewAffinityPolicyHash(virtualmachine.AffinityPolicyTypeGroupedAntiAffinity,
					vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution,
					vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost, []virtualmachine.LabelPair{{Key: "app", Value: "nginx"}})
				Expect(err).NotTo(HaveOccurred())
				expected[1] = policyHash.TagName
			}
			if !mutable {
				// The legacy path attaches only the original tag.
				expected = expected[:1]
			}
			manager := tags.NewManager(ctx.RestClient)
			category, err := manager.CreateCategory(ctx, &tags.Category{Name: vm.Namespace, Cardinality: "MULTIPLE", AssociableTypes: []string{"VirtualMachine"}})
			Expect(err).NotTo(HaveOccurred())
			for _, name := range expected {
				_, err := manager.CreateTag(ctx, &tags.Tag{Name: name, CategoryID: category})
				Expect(err).NotTo(HaveOccurred())
			}
			// vcsim does not expose create-time tag associations through its
			// REST tag inventory. Verify the outgoing create request instead.
			createSpecs := make(chan vimtypes.VirtualMachineConfigSpec, 1)
			ctx.SimulatorContext().Map.Handler = func(_ *simulator.Context, m *simulator.Method) (mo.Reference, vimtypes.BaseMethodFault) {
				if req, ok := m.Body.(*vimtypes.CreateVM_Task); ok {
					createSpecs <- req.Config
				}
				return nil, nil
			}
			vcVM, err = createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
			Expect(err).NotTo(HaveOccurred())
			var created vimtypes.VirtualMachineConfigSpec
			Expect(createSpecs).To(Receive(&created))
			var tagNames []string
			for _, tag := range created.TagSpecs {
				Expect(tag.Operation).To(Equal(vimtypes.ArrayUpdateOperationAdd))
				Expect(tag.Id.NameId).NotTo(BeNil())
				Expect(tag.Id.NameId.Category).To(Equal(vm.Namespace))
				tagNames = append(tagNames, tag.Id.NameId.Tag)
			}
			Expect(tagNames).To(ConsistOf(expected))
			Expect(created.VmPlacementPolicies).To(HaveLen(1))
			var current mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), []string{"config"}, &current)).To(Succeed())
			version, hasVersion := object.OptionValueList(current.Config.ExtraConfig).GetString(virtualmachine.ExtraConfigAffinityTagsVersionKey)
			Expect(hasVersion).To(Equal(mutable))
			if mutable {
				Expect(version).To(Equal(virtualmachine.AffinityTagsVersion2))
			}
			record, ok := object.OptionValueList(current.Config.ExtraConfig).GetString(virtualmachine.ExtraConfigPlacementPoliciesKey)
			if mutable {
				Expect(virtualmachine.GetVMTagsFromExtraConfig(current.Config)).To(ConsistOf(expected))
				Expect(ok).To(BeTrue())
				Expect(record).To(ContainSubstring(expected[1]))
			} else {
				Expect(virtualmachine.GetVMTagsFromExtraConfig(current.Config)).To(BeEmpty())
				Expect(ok).To(BeFalse())
			}
		}, Entry("AF", false, true), Entry("grouped AAF", true, true),
			Entry("legacy AF", false, false), Entry("legacy AAF", true, false))

		DescribeTable("stamps the affinity tags version on create regardless of affinity", func(mutable bool) {
			pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
				c.Features.TaggingAPI = false
				c.Features.VMAffinityDuringExecution = true
				c.Features.VMHardAffinityDuringExecution = mutable
			})
			vm.Spec.Affinity = nil

			var err error
			vcVM, err = createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
			Expect(err).NotTo(HaveOccurred())

			var current mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), []string{"config"}, &current)).To(Succeed())
			version, ok := object.OptionValueList(current.Config.ExtraConfig).GetString(virtualmachine.ExtraConfigAffinityTagsVersionKey)
			Expect(ok).To(Equal(mutable))
			if mutable {
				Expect(version).To(Equal(virtualmachine.AffinityTagsVersion2))
			}
		},
			Entry("new tag scheme enabled", true),
			Entry("new tag scheme disabled", false))
	})

	Context("FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET", func() {
		var instanceUUID string

		BeforeEach(func() {
			skipCreateOrUpdateVM = true
		})

		JustBeforeEach(func() {
			vmList, err := ctx.Finder.VirtualMachineList(ctx, "*")
			Expect(err).ToNot(HaveOccurred())
			Expect(vmList).ToNot(BeEmpty())

			vcVM = vmList[0]
			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())
			instanceUUID = o.Config.InstanceUuid
			vm.Spec.InstanceUUID = instanceUUID

			// Move the imported VM into the namespace's resource pool and folder
			// so that reconcileLocation accepts the VM as living in an
			// authorized location for this namespace.
			nsRP := ctx.GetResourcePoolForNamespace(nsInfo.Namespace, "", "")
			nsRPRef := nsRP.Reference()
			nsFolderRef := nsInfo.Folder.Reference()
			relocateTask, err := vcVM.Relocate(
				ctx,
				vimtypes.VirtualMachineRelocateSpec{
					Pool:   &nsRPRef,
					Folder: &nsFolderRef,
				},
				vimtypes.VirtualMachineMovePriorityDefaultPriority)
			Expect(err).ToNot(HaveOccurred())
			Expect(relocateTask.Wait(ctx)).To(Succeed())

			powerState, err := vcVM.PowerState(ctx)
			Expect(err).ToNot(HaveOccurred())
			if powerState == vimtypes.VirtualMachinePowerStatePoweredOn {
				tsk, err := vcVM.PowerOff(ctx)
				Expect(err).ToNot(HaveOccurred())
				Expect(tsk.Wait(ctx)).To(Succeed())
			}
			vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
		})

		When("fss is disabled", func() {
			JustBeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMImportNewNet = false
				})
			})

			assertClassNotFound := func(
				ctx *builder.TestContextForVCSim,
				vmProvider providers.VirtualMachineProviderInterface,
				vm *vmopv1.VirtualMachine,
				className string) {

				vcVM, err := createOrUpdateAndGetVcVM(
					ctx, vmProvider, vm)
				ExpectWithOffset(1, err).To(HaveOccurred())
				ExpectWithOffset(1, err.Error()).To(ContainSubstring(
					fmt.Sprintf(
						"virtualmachineclasses.vmoperator.vmware.com %q not found",
						className)))
				ExpectWithOffset(1, vcVM).To(BeNil())
			}

			When("spec.className is empty", func() {
				JustBeforeEach(func() {
					vm.Spec.ClassName = ""
				})
				When("spec.instanceUUID matches existing VM", func() {
					JustBeforeEach(func() {
						vm.Spec.InstanceUUID = instanceUUID
					})
					It("should error when getting class", func() {
						assertClassNotFound(
							ctx,
							vmProvider,
							vm,
							"")
					})
				})
				When("spec.instanceUUID does not match existing VM", func() {
					JustBeforeEach(func() {
						vm.Spec.InstanceUUID = uuid.NewString()
					})
					It("should error when getting class", func() {
						assertClassNotFound(
							ctx,
							vmProvider,
							vm,
							"")
					})
				})
			})

		})

		When("fss is enabled", func() {

			assertPoweredOnNoVMClassCondition := func() {
				var err error
				vcVM, err = createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
				ExpectWithOffset(1, err).ToNot(HaveOccurred())
				ExpectWithOffset(1, vm.Status.PowerState).To(Equal(vmopv1.VirtualMachinePowerStateOn))
				powerState, err := vcVM.PowerState(ctx)
				ExpectWithOffset(1, err).ToNot(HaveOccurred())
				ExpectWithOffset(1, powerState).To(Equal(vimtypes.VirtualMachinePowerStatePoweredOn))
				ExpectWithOffset(1, conditions.IsTrue(vm, vmopv1.VirtualMachineConditionClassReady)).To(BeFalse())
			}

			JustBeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMImportNewNet = true
				})
			})

			When("spec.className is empty", func() {
				JustBeforeEach(func() {
					vm.Spec.ClassName = ""
				})
				When("spec.instanceUUID matches existing VM", func() {
					JustBeforeEach(func() {
						vm.Spec.InstanceUUID = instanceUUID
					})
					It("should synthesize class from vSphere VM and power it on", func() {
						assertPoweredOnNoVMClassCondition()
					})
				})
				When("spec.instanceUUID does not match existing VM", func() {
					JustBeforeEach(func() {
						vm.Spec.InstanceUUID = uuid.NewString()
					})
					It("should return an error", func() {
						var err error
						vcVM, err = createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
						Expect(err).To(MatchError("cannot synthesize class from nil ConfigInfo"))
						Expect(vcVM).To(BeNil())
					})
				})
			})
		})
	})

	Context("GetVirtualMachineProperties", func() {
		const (
			propName              = "config.name"
			propPowerState        = "runtime.powerState"
			propExtraConfig       = "config.extraConfig"
			propPathName          = "config.files.vmPathName"
			propExtraConfigKeyKey = "vmservice.example"
			propExtraConfigKey    = `config.extraConfig["` + propExtraConfigKeyKey + `"]`
		)
		var (
			err           error
			result        map[string]any
			propertyPaths []string
		)
		AfterEach(func() {
			propertyPaths = nil
		})
		JustBeforeEach(func() {
			if len(propertyPaths) > 0 {
				result, err = vmProvider.GetVirtualMachineProperties(ctx, vm, propertyPaths)
			}
		})
		When("getting "+propExtraConfig, func() {
			BeforeEach(func() {
				propertyPaths = []string{propExtraConfig}
			})
			It("should retrieve a non-zero number of properties", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(result).ToNot(BeEmpty())
			})
		})
		DescribeTable("getting "+propExtraConfigKey,
			func(val any) {
				t, err := vcVM.Reconfigure(ctx, vimtypes.VirtualMachineConfigSpec{
					ExtraConfig: []vimtypes.BaseOptionValue{
						&vimtypes.OptionValue{
							Key:   propExtraConfigKeyKey,
							Value: val,
						},
					},
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(t.Wait(ctx)).To(Succeed())

				result, err := vmProvider.GetVirtualMachineProperties(
					ctx,
					vm,
					[]string{propExtraConfigKey})

				Expect(err).ToNot(HaveOccurred())
				Expect(result).To(HaveKeyWithValue(
					propExtraConfigKey,
					vimtypes.OptionValue{
						Key:   propExtraConfigKeyKey,
						Value: val,
					}))
			},
			Entry("value is a string", "Hello, world."),
			Entry("value is a uint8", uint8(8)),
			Entry("value is an int32", int32(32)),
			Entry("value is a float64", float64(64)),
			Entry("value is a bool", true),
		)
		When("getting "+propName, func() {
			BeforeEach(func() {
				propertyPaths = []string{propName}
			})
			It("should retrieve a single property", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(result).To(HaveLen(1))
				Expect(result[propName]).To(Equal(vm.Name))
			})
		})
		When("getting "+propPowerState, func() {
			BeforeEach(func() {
				propertyPaths = []string{propPowerState}
			})
			It("should retrieve a single property", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(result).To(HaveLen(1))
				switch vm.Spec.PowerState {
				case vmopv1.VirtualMachinePowerStateOn:
					Expect(result[propPowerState]).To(Equal(vimtypes.VirtualMachinePowerStatePoweredOn))
				case vmopv1.VirtualMachinePowerStateOff:
					Expect(result[propPowerState]).To(Equal(vimtypes.VirtualMachinePowerStatePoweredOff))
				case vmopv1.VirtualMachinePowerStateSuspended:
					Expect(result[propPowerState]).To(Equal(vimtypes.VirtualMachinePowerStateSuspended))
				default:
					panic(fmt.Sprintf("invalid power state: %s", vm.Spec.PowerState))
				}
			})
		})
		When("getting "+propPathName, func() {
			BeforeEach(func() {
				propertyPaths = []string{propPathName}
			})
			It("should not be set", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(result).To(HaveLen(1))
				Expect(result[propName]).To(BeNil()) // should only be set if cdrom is present
			})
		})
	})

	Context("VM Class has no ConfigSpec", func() {
		BeforeEach(func() {
			configSpec = nil
		})

		It("creates VM", func() {
			Expect(conditions.IsTrue(vm, vmopv1.VirtualMachineConditionCreated)).To(BeTrue())

			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())
			Expect(o.Config.Annotation).To(Equal(constants.VCVMAnnotation))
			Expect(o.Summary.Config.NumCpu).To(BeEquivalentTo(*vmClass.Spec.CPU.Default))
			Expect(o.Summary.Config.MemorySizeMB).To(BeEquivalentTo(vmClass.Spec.Memory.Default.Value() / 1024 / 1024))
		})
	})

	Context("ConfigSpec specifies direct boot ExtraConfig keys", func() {
		BeforeEach(func() {
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				ExtraConfig: []vimtypes.BaseOptionValue{
					&vimtypes.OptionValue{Key: "my.key", Value: "my-value"},
					&vimtypes.OptionValue{Key: "directBoot.linux", Value: "/vmfs/volumes/x/vmlinuz"},
					&vimtypes.OptionValue{Key: "DIRECTBOOT.initrd0", Value: "/vmfs/volumes/x/initrd"},
				},
			}
		})

		It("creates the VM without the direct boot keys", func() {
			Expect(conditions.IsTrue(vm, vmopv1.VirtualMachineConditionCreated)).To(BeTrue())

			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())
			ec := object.OptionValueList(o.Config.ExtraConfig)
			v, ok := ec.GetString("my.key")
			Expect(ok).To(BeTrue())
			Expect(v).To(Equal("my-value"))
			for _, kv := range o.Config.ExtraConfig {
				Expect(strings.ToLower(kv.GetOptionValue().Key)).
					ToNot(HavePrefix("directboot."))
			}
		})
	})

	Context("ConfigSpec specifies annotation", func() {
		BeforeEach(func() {
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				Annotation: "my-annotation",
			}
		})

		It("VM has class annotation", func() {
			Expect(conditions.IsTrue(vm, vmopv1.VirtualMachineConditionCreated)).To(BeTrue())

			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())
			Expect(o.Config.Annotation).To(Equal("my-annotation"))
		})
	})

	Context("ConfigSpec specifies hardware spec", func() {
		BeforeEach(func() {
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				Name:     "config-spec-name-is-not-used",
				NumCPUs:  7,
				MemoryMB: 5102,
			}
		})

		It("CPU and memory from ConfigSpec are ignored", func() {
			Expect(conditions.IsTrue(vm, vmopv1.VirtualMachineConditionCreated)).To(BeTrue())

			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())
			Expect(o.Summary.Config.Name).To(Equal(vm.Name))
			Expect(o.Summary.Config.NumCpu).To(BeEquivalentTo(*vmClass.Spec.CPU.Default))
			Expect(o.Summary.Config.NumCpu).ToNot(BeEquivalentTo(configSpec.NumCPUs))
			Expect(o.Summary.Config.MemorySizeMB).To(BeEquivalentTo(vmClass.Spec.Memory.Default.Value() / 1024 / 1024))
			Expect(o.Summary.Config.MemorySizeMB).ToNot(BeEquivalentTo(configSpec.MemoryMB))
		})
	})

	Context("VM Class spec CPU reservation & limits are non-zero and ConfigSpec specifies CPU reservation", func() {
		BeforeEach(func() {
			vmClass.Spec.Resources.Requests.CPUFrequency.Default = ptr.To(vmopv1.CPUFrequency("2GHz"))
			vmClass.Spec.Resources.Limits.CPUFrequency.Default = ptr.To(vmopv1.CPUFrequency("3GHz"))

			// Specify a CPU reservation via ConfigSpec. This value should not be honored.
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				CpuAllocation: &vimtypes.ResourceAllocationInfo{
					Reservation: ptr.To[int64](6),
				},
			}
		})

		It("VM gets CPU reservation from VM Class spec", func() {
			Expect(conditions.IsTrue(vm, vmopv1.VirtualMachineConditionCreated)).To(BeTrue())

			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())

			reservation := o.Config.CpuAllocation.Reservation
			Expect(reservation).ToNot(BeNil())
			Expect(*reservation).To(Equal(int64(2000)))
			Expect(*reservation).ToNot(Equal(*configSpec.CpuAllocation.Reservation))

			limit := o.Config.CpuAllocation.Limit
			Expect(limit).ToNot(BeNil())
			Expect(*limit).To(Equal(int64(3000)))
		})
	})

	Context("VM Class spec CPU reservation is zero and ConfigSpec specifies CPU reservation", func() {
		BeforeEach(func() {
			vmClass.Spec.Resources.Requests.CPUFrequency.Default = ptr.To(vmopv1.CPUFrequency("0MHz"))
			vmClass.Spec.Resources.Limits.CPUFrequency.Default = ptr.To(vmopv1.CPUFrequency("0MHz"))

			// Specify a CPU reservation via ConfigSpec
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				CpuAllocation: &vimtypes.ResourceAllocationInfo{
					Reservation: ptr.To[int64](6),
				},
			}
		})

		It("VM gets CPU reservation from ConfigSpec", func() {
			Expect(conditions.IsTrue(vm, vmopv1.VirtualMachineConditionCreated)).To(BeTrue())

			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())

			reservation := o.Config.CpuAllocation.Reservation
			Expect(reservation).ToNot(BeNil())
			Expect(*reservation).ToNot(BeZero())
			Expect(*reservation).To(Equal(*configSpec.CpuAllocation.Reservation))
		})
	})

	Context("VM Class guarantees all guest memory with the reservation lock", func() {
		BeforeEach(func() {
			vmClass.Spec.Memory = vmopv1.FixedClassResource(resource.MustParse("4Gi"))
			vmClass.Spec.Resources.Requests.Memory = vmopv1.FixedClassResource(resource.MustParse("4Gi"))
			vmClass.Spec.Resources.Limits.Memory = vmopv1.FixedClassResource(resource.MustParse("4Gi"))
			vmClass.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{ReservationLockedToMax: vmopv1.FixedClassBool(true)}
		})
		It("realizes full reservation through the shared provider projection", func() {
			Expect(conditions.IsTrue(vm, vmopv1.VirtualMachineConditionCreated)).To(BeTrue())
			var actual mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &actual)).To(Succeed())
			Expect(actual.Config.MemoryReservationLockedToMax).To(Equal(ptr.To(true)))
			Expect(actual.Config.MemoryAllocation.Reservation).NotTo(BeNil())
			Expect(*actual.Config.MemoryAllocation.Reservation).To(BeEquivalentTo(actual.Config.Hardware.MemoryMB))
		})
	})

	Context("VM Class spec Memory reservation & limits are non-zero and ConfigSpec specifies memory reservation", func() {
		BeforeEach(func() {
			vmClass.Spec.Resources.Requests.Memory.Default = ptr.To(resource.MustParse("4Mi"))
			vmClass.Spec.Resources.Limits.Memory.Default = ptr.To(resource.MustParse("4Mi"))

			// Specify a Memory reservation via ConfigSpec
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				MemoryAllocation: &vimtypes.ResourceAllocationInfo{
					Reservation: ptr.To[int64](5120),
				},
			}
		})

		It("VM gets memory reservation from VM Class spec", func() {
			Expect(conditions.IsTrue(vm, vmopv1.VirtualMachineConditionCreated)).To(BeTrue())

			resources := &vmClass.Spec.Resources

			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())

			reservation := o.Config.MemoryAllocation.Reservation
			Expect(reservation).ToNot(BeNil())
			Expect(*reservation).To(Equal(virtualmachine.MemoryQuantityToMb(*resources.Requests.Memory.Default)))
			Expect(*reservation).ToNot(Equal(*configSpec.MemoryAllocation.Reservation))

			limit := o.Config.MemoryAllocation.Limit
			Expect(limit).ToNot(BeNil())
			Expect(*limit).To(Equal(virtualmachine.MemoryQuantityToMb(*resources.Limits.Memory.Default)))
		})
	})

	Context("VM Class spec Memory reservations are zero and ConfigSpec specifies memory reservation", func() {
		BeforeEach(func() {
			vmClass.Spec.Resources.Requests.Memory.Default = ptr.To(resource.MustParse("0Mi"))
			vmClass.Spec.Resources.Limits.Memory.Default = ptr.To(resource.MustParse("0Mi"))

			// Specify a Memory reservation via ConfigSpec
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				MemoryAllocation: &vimtypes.ResourceAllocationInfo{
					Reservation: ptr.To[int64](5120),
				},
			}
		})

		It("VM gets memory reservation from ConfigSpec", func() {
			Expect(conditions.IsTrue(vm, vmopv1.VirtualMachineConditionCreated)).To(BeTrue())

			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())

			reservation := o.Config.MemoryAllocation.Reservation
			Expect(reservation).ToNot(BeNil())
			Expect(*reservation).ToNot(BeZero())
			Expect(*reservation).To(Equal(*configSpec.MemoryAllocation.Reservation))
		})
	})

	Context("VM Class ConfigSpec specifies a network interface", func() {

		BeforeEach(func() {
			testConfig.WithNetworkConfig = builder.NetworkConfigNamed

			// Create the ConfigSpec with an ethernet card.
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualE1000{
							VirtualEthernetCard: ethCard,
						},
					},
				},
			}
		})

		It("Reconfigures the VM with the NIC specified in ConfigSpec", func() {
			Expect(conditions.IsTrue(vm, vmopv1.VirtualMachineConditionCreated)).To(BeTrue())

			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())

			devList := object.VirtualDeviceList(o.Config.Hardware.Device)
			l := devList.SelectByType(&vimtypes.VirtualEthernetCard{})
			Expect(l).To(HaveLen(1))

			dev := l[0].GetVirtualDevice()
			backing, ok := dev.Backing.(*vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo)
			Expect(ok).Should(BeTrue())
			_, dvpg := getDVPG(ctx, dvpgName)
			Expect(backing.Port.PortgroupKey).To(Equal(dvpg.Reference().Value))

			ethDevice, ok := l[0].(*vimtypes.VirtualE1000)
			Expect(ok).To(BeTrue())
			Expect(ethDevice.AddressType).To(Equal(ethCard.AddressType))
			Expect(ethDevice.MacAddress).To(Equal(ethCard.MacAddress))

			Expect(dev.DeviceInfo).To(Equal(ethCard.VirtualDevice.DeviceInfo))
			Expect(dev.DeviceGroupInfo).To(Equal(ethCard.VirtualDevice.DeviceGroupInfo))
			Expect(dev.SlotInfo).To(Equal(ethCard.VirtualDevice.SlotInfo))
			Expect(dev.ControllerKey).To(Equal(ethCard.VirtualDevice.ControllerKey))
			Expect(ethDevice.ResourceAllocation).ToNot(BeNil())
			Expect(ethDevice.ResourceAllocation.Reservation).ToNot(BeNil())
			Expect(*ethDevice.ResourceAllocation.Reservation).To(Equal(*ethCard.ResourceAllocation.Reservation))
		})
	})

	// NIC unit number tests (T029): the create path stamps a spec
	// interface's explicit unitNumber onto the ConfigSpec device —
	// overriding a class-provided value on the class-ConfigSpec branch,
	// set on the fallback default-device branch — and leaves values
	// alone when the VMNetworkUnitNumbers capability is off. Only
	// user-pinned values exist at create time; the mutator does not run
	// on create. The vmCreateGenConfigSpecZipNetworkInterfaces flow is
	// exercised end to end through the real create path, asserting the
	// units observed on the created VM's hardware.
	Context("VM Class ConfigSpec NIC unit numbers", func() {

		const classMAC = "00:0c:29:93:d7:27"

		var (
			ifaces            []vmopv1.VirtualMachineNetworkInterfaceSpec
			enableUnitNumbers bool
		)

		// setInterfacesAndCreate applies the per-test spec interfaces and
		// feature flag (both must happen after the shared JustBeforeEach,
		// which overwrites the spec interfaces), then runs the create flow.
		setInterfacesAndCreate := func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMNetworkUnitNumbers = enableUnitNumbers
			})

			vm.Spec.Network.Interfaces = ifaces
			var err error
			vcVM, err = createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
			Expect(err).ToNot(HaveOccurred())
		}

		// ethDevicesByMAC returns the created VM's ethernet devices keyed by
		// MAC address.
		ethDevicesByMAC := func() map[string]*vimtypes.VirtualEthernetCard {
			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())

			devList := object.VirtualDeviceList(o.Config.Hardware.Device)
			ethDevs := devList.SelectByType(&vimtypes.VirtualEthernetCard{})

			out := make(map[string]*vimtypes.VirtualEthernetCard, len(ethDevs))
			for _, dev := range ethDevs {
				ethDev := dev.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard()
				out[ethDev.MacAddress] = ethDev
			}
			return out
		}

		// withClassEthCard puts the class-fixture ethernet card (with the
		// given unit number) into the VM class ConfigSpec, creating a
		// class-ConfigSpec NIC for the zip to pair with the first spec
		// interface.
		withClassEthCard := func(unit *int32) {
			ethCard.VirtualDevice.UnitNumber = unit
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualE1000{
							VirtualEthernetCard: ethCard,
						},
					},
				},
			}
		}

		BeforeEach(func() {
			testConfig.WithNetworkConfig = builder.NetworkConfigNamed
			skipCreateOrUpdateVM = true
		})

		AfterEach(func() {
			ifaces = nil
			enableUnitNumbers = false
		})

		When("the class device has a unit number the spec overrides", func() {
			BeforeEach(func() {
				withClassEthCard(ptr.To(int32(8)))

				enableUnitNumbers = true
				ifaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:       "eth0",
						Network:    &vmopv1common.PartialObjectRef{Name: dvpgName},
						UnitNumber: ptr.To(int32(9)),
					},
				}
			})

			It("the spec unit number wins on the created device", func() {
				setInterfacesAndCreate()

				ethDevs := ethDevicesByMAC()
				Expect(ethDevs).To(HaveKey(classMAC))
				Expect(ethDevs[classMAC].GetVirtualDevice().UnitNumber).To(Equal(ptr.To(int32(9))))
			})
		})

		When("the class device has no unit number and the spec declares one", func() {
			BeforeEach(func() {
				withClassEthCard(nil)

				enableUnitNumbers = true
				ifaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:       "eth0",
						Network:    &vmopv1common.PartialObjectRef{Name: dvpgName},
						UnitNumber: ptr.To(int32(9)),
					},
				}
			})

			It("the created device carries the spec unit number", func() {
				setInterfacesAndCreate()

				ethDevs := ethDevicesByMAC()
				Expect(ethDevs).To(HaveKey(classMAC))
				Expect(ethDevs[classMAC].GetVirtualDevice().UnitNumber).To(Equal(ptr.To(int32(9))))
			})
		})

		When("the spec interface sets a type and declares a unit number", func() {
			BeforeEach(func() {
				withClassEthCard(ptr.To(int32(8)))

				enableUnitNumbers = true
				ifaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:       "eth0",
						Network:    &vmopv1common.PartialObjectRef{Name: dvpgName},
						Type:       vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
						UnitNumber: ptr.To(int32(9)),
					},
				}
			})

			It("the device built in place of the class device carries the spec unit number", func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMNetworkUnitNumbers = enableUnitNumbers
				})
				vm.Spec.Network.Interfaces = ifaces

				// A single call, so only the create ConfigSpec is observed: a
				// later update would converge the slot by replacement and hide
				// a unit number dropped at create.
				Expect(vmProvider.CreateOrUpdateVirtualMachine(ctx, vm)).To(MatchError(vsphere.ErrCreate))
				Expect(vm.Status.UniqueID).ToNot(BeEmpty())
				vcVM = ctx.GetVMFromMoID(vm.Status.UniqueID)
				Expect(vcVM).ToNot(BeNil())

				ethDevs := ethDevicesByMAC()
				Expect(ethDevs).To(HaveLen(1))
				for _, dev := range ethDevs {
					Expect(dev.GetVirtualDevice().UnitNumber).To(Equal(ptr.To(int32(9))))
				}
			})
		})

		When("the class device is SR-IOV and the spec declares a unit number", func() {
			BeforeEach(func() {
				withClassEthCard(nil)
				configSpec.DeviceChange[0].GetVirtualDeviceConfigSpec().Device = &vimtypes.VirtualSriovEthernetCard{
					VirtualEthernetCard: ethCard,
				}

				enableUnitNumbers = true
				ifaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:       "eth0",
						Network:    &vmopv1common.PartialObjectRef{Name: dvpgName},
						UnitNumber: ptr.To(int32(9)),
					},
				}
			})

			It("the spec unit number is not stamped on the SR-IOV device", func() {
				setInterfacesAndCreate()

				ethDevs := ethDevicesByMAC()
				Expect(ethDevs).To(HaveKey(classMAC))
				Expect(ethDevs[classMAC].GetVirtualDevice().UnitNumber).ToNot(Equal(ptr.To(int32(9))))
			})
		})

		When("the class device is SR-IOV and the spec interface is SRIOV-typed", func() {
			BeforeEach(func() {
				withClassEthCard(nil)
				configSpec.DeviceChange[0].GetVirtualDeviceConfigSpec().Device = &vimtypes.VirtualSriovEthernetCard{
					VirtualEthernetCard: ethCard,
				}

				enableUnitNumbers = true
				ifaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:       "eth0",
						Network:    &vmopv1common.PartialObjectRef{Name: dvpgName},
						Type:       vmopv1.VirtualMachineNetworkInterfaceTypeSRIOV,
						UnitNumber: ptr.To(int32(9)),
					},
				}
			})

			It("keeps the class SR-IOV device and does not stamp the unit number", func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMNetworkUnitNumbers = enableUnitNumbers
				})
				vm.Spec.Network.Interfaces = ifaces

				// A single call, so only the create ConfigSpec is observed.
				Expect(vmProvider.CreateOrUpdateVirtualMachine(ctx, vm)).To(MatchError(vsphere.ErrCreate))
				Expect(vm.Status.UniqueID).ToNot(BeEmpty())
				vcVM = ctx.GetVMFromMoID(vm.Status.UniqueID)
				Expect(vcVM).ToNot(BeNil())

				var o mo.VirtualMachine
				Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())
				sriovDevs := object.VirtualDeviceList(o.Config.Hardware.Device).
					SelectByType(&vimtypes.VirtualSriovEthernetCard{})
				Expect(sriovDevs).To(HaveLen(1))
				sriovDev := sriovDevs[0].(*vimtypes.VirtualSriovEthernetCard)
				Expect(sriovDev.MacAddress).To(Equal(classMAC))
				Expect(sriovDev.UnitNumber).ToNot(Equal(ptr.To(int32(9))))
			})
		})

		When("the spec has no unit number and the class device has one", func() {
			BeforeEach(func() {
				withClassEthCard(ptr.To(int32(8)))

				enableUnitNumbers = true
				ifaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:    "eth0",
						Network: &vmopv1common.PartialObjectRef{Name: dvpgName},
					},
				}
			})

			It("the class-provided unit number is preserved", func() {
				setInterfacesAndCreate()

				ethDevs := ethDevicesByMAC()
				Expect(ethDevs).To(HaveKey(classMAC))
				Expect(ethDevs[classMAC].GetVirtualDevice().UnitNumber).To(Equal(ptr.To(int32(8))))
			})
		})

		When("a spec interface beyond the class device count carries a unit number", func() {
			BeforeEach(func() {
				withClassEthCard(nil)

				enableUnitNumbers = true
				ifaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:    "eth0",
						Network: &vmopv1common.PartialObjectRef{Name: dvpgName},
					},
					{
						Name:       "eth1",
						Network:    &vmopv1common.PartialObjectRef{Name: dvpgName},
						UnitNumber: ptr.To(int32(10)),
					},
				}
			})

			It("the fallback default device carries the spec unit number", func() {
				setInterfacesAndCreate()

				ethDevs := ethDevicesByMAC()
				Expect(ethDevs).To(HaveLen(2))
				Expect(ethDevs).To(HaveKey(classMAC))
				// The class device (interface eth0) is unstamped: vSphere
				// auto-assigned it a slot (the first free ethernet unit), which
				// the post-create backfill would record.
				Expect(ethDevs[classMAC].GetVirtualDevice().UnitNumber).
					ToNot(Equal(ptr.To(int32(10))))
				// ...and the fallback device (interface eth1) carries eth1's
				// explicit unit number.
				var fallbackDev *vimtypes.VirtualEthernetCard
				for mac, dev := range ethDevs {
					if mac != classMAC {
						fallbackDev = dev
					}
				}
				Expect(fallbackDev).ToNot(BeNil())
				Expect(fallbackDev.GetVirtualDevice().UnitNumber).To(Equal(ptr.To(int32(10))))
			})
		})

		When("the VMNetworkUnitNumbers capability is disabled", func() {
			BeforeEach(func() {
				withClassEthCard(ptr.To(int32(8)))

				enableUnitNumbers = false
				ifaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name:       "eth0",
						Network:    &vmopv1common.PartialObjectRef{Name: dvpgName},
						UnitNumber: ptr.To(int32(9)),
					},
				}
			})

			It("class values are preserved and spec unit numbers are not stamped", func() {
				setInterfacesAndCreate()

				ethDevs := ethDevicesByMAC()
				Expect(ethDevs).To(HaveKey(classMAC))
				// The class value survives untouched; the spec's 9 is ignored
				// (Device.UnitNumber is not populated with the flag off).
				Expect(ethDevs[classMAC].GetVirtualDevice().UnitNumber).To(Equal(ptr.To(int32(8))))
			})
		})
	})

	Context("ConfigSpec does not specify any network interfaces", func() {

		BeforeEach(func() {
			testConfig.WithNetworkConfig = builder.NetworkConfigNamed

			configSpec = &vimtypes.VirtualMachineConfigSpec{}
		})

		It("Reconfigures the VM with the default NIC settings from provider", func() {
			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())

			devList := object.VirtualDeviceList(o.Config.Hardware.Device)
			l := devList.SelectByType(&vimtypes.VirtualEthernetCard{})
			Expect(l).To(HaveLen(1))

			dev := l[0].GetVirtualDevice()
			backing, ok := dev.Backing.(*vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo)
			Expect(ok).Should(BeTrue())
			_, dvpg := getDVPG(ctx, dvpgName)
			Expect(backing.Port.PortgroupKey).To(Equal(dvpg.Reference().Value))
		})
	})

	Context("VM Class Spec and ConfigSpec both contain GPU and DirectPath devices", func() {
		BeforeEach(func() {
			vmClass.Spec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{
					{
						Name:        "gpu0",
						ProfileName: "profile-from-class",
					},
				},
			}
			vmClass.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Default: []vmopv1.DynamicDirectPathIODevice{
					{
						Name:        "ddpio0",
						VendorID:    50,
						DeviceID:    51,
						CustomLabel: "label-from-class",
					},
				},
			}

			// Create the ConfigSpec with a GPU and a DDPIO device.
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualPCIPassthrough{
							VirtualDevice: vimtypes.VirtualDevice{
								Backing: &vimtypes.VirtualPCIPassthroughVmiopBackingInfo{
									Vgpu: "profile-from-config-spec",
								},
							},
						},
					},
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualPCIPassthrough{
							VirtualDevice: vimtypes.VirtualDevice{
								Backing: &vimtypes.VirtualPCIPassthroughDynamicBackingInfo{
									AllowedDevice: []vimtypes.VirtualPCIPassthroughAllowedDevice{
										{
											VendorId: 52,
											DeviceId: 53,
										},
									},
									CustomLabel: "label-from-config-spec",
								},
							},
						},
					},
				},
			}
		})

		It("GPU and DirectPath devices from VM Class Spec.Devices are ignored", func() {
			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())

			devList := object.VirtualDeviceList(o.Config.Hardware.Device)
			p := devList.SelectByType(&vimtypes.VirtualPCIPassthrough{})
			Expect(p).To(HaveLen(2))

			pciDev1 := p[0].GetVirtualDevice()
			pciBacking1, ok1 := pciDev1.Backing.(*vimtypes.VirtualPCIPassthroughVmiopBackingInfo)
			Expect(ok1).Should(BeTrue())
			Expect(pciBacking1.Vgpu).To(Equal("profile-from-config-spec"))

			pciDev2 := p[1].GetVirtualDevice()
			pciBacking2, ok2 := pciDev2.Backing.(*vimtypes.VirtualPCIPassthroughDynamicBackingInfo)
			Expect(ok2).Should(BeTrue())
			Expect(pciBacking2.AllowedDevice).To(HaveLen(1))
			Expect(pciBacking2.AllowedDevice[0].VendorId).To(Equal(int32(52)))
			Expect(pciBacking2.AllowedDevice[0].DeviceId).To(Equal(int32(53)))
			Expect(pciBacking2.CustomLabel).To(Equal("label-from-config-spec"))
		})
	})

	Context("VM Class Config specifies an ethCard, a GPU and a DDPIO device", func() {

		BeforeEach(func() {
			// Create the ConfigSpec with an ethernet card, a GPU and a DDPIO device.
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualE1000{
							VirtualEthernetCard: ethCard,
						},
					},
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualPCIPassthrough{
							VirtualDevice: vimtypes.VirtualDevice{
								Backing: &vimtypes.VirtualPCIPassthroughVmiopBackingInfo{
									Vgpu: "SampleProfile2",
								},
							},
						},
					},
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualPCIPassthrough{
							VirtualDevice: vimtypes.VirtualDevice{
								Backing: &vimtypes.VirtualPCIPassthroughDynamicBackingInfo{
									AllowedDevice: []vimtypes.VirtualPCIPassthroughAllowedDevice{
										{
											VendorId: 52,
											DeviceId: 53,
										},
									},
									CustomLabel: "SampleLabel2",
								},
							},
						},
					},
				},
			}
		})

		It("Reconfigures the VM with a NIC, GPU and DDPIO device specified in ConfigSpec", func() {
			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())

			devList := object.VirtualDeviceList(o.Config.Hardware.Device)
			l := devList.SelectByType(&vimtypes.VirtualEthernetCard{})
			Expect(l).To(HaveLen(1))

			dev := l[0].GetVirtualDevice()
			backing, ok := dev.Backing.(*vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo)
			Expect(ok).Should(BeTrue())
			_, dvpg := getDVPG(ctx, dvpgName)
			Expect(backing.Port.PortgroupKey).To(Equal(dvpg.Reference().Value))

			ethDevice, ok := l[0].(*vimtypes.VirtualE1000)
			Expect(ok).To(BeTrue())
			Expect(ethDevice.AddressType).To(Equal(ethCard.AddressType))
			Expect(dev.DeviceInfo).To(Equal(ethCard.VirtualDevice.DeviceInfo))
			Expect(dev.DeviceGroupInfo).To(Equal(ethCard.VirtualDevice.DeviceGroupInfo))
			Expect(dev.SlotInfo).To(Equal(ethCard.VirtualDevice.SlotInfo))
			Expect(dev.ControllerKey).To(Equal(ethCard.VirtualDevice.ControllerKey))
			Expect(ethDevice.MacAddress).To(Equal(ethCard.MacAddress))
			Expect(ethDevice.ResourceAllocation).ToNot(BeNil())
			Expect(ethDevice.ResourceAllocation.Reservation).ToNot(BeNil())
			Expect(*ethDevice.ResourceAllocation.Reservation).To(Equal(*ethCard.ResourceAllocation.Reservation))

			p := devList.SelectByType(&vimtypes.VirtualPCIPassthrough{})
			Expect(p).To(HaveLen(2))
			pciDev1 := p[0].GetVirtualDevice()
			pciBacking1, ok1 := pciDev1.Backing.(*vimtypes.VirtualPCIPassthroughVmiopBackingInfo)
			Expect(ok1).Should(BeTrue())
			Expect(pciBacking1.Vgpu).To(Equal("SampleProfile2"))
			pciDev2 := p[1].GetVirtualDevice()
			pciBacking2, ok2 := pciDev2.Backing.(*vimtypes.VirtualPCIPassthroughDynamicBackingInfo)
			Expect(ok2).Should(BeTrue())
			Expect(pciBacking2.AllowedDevice).To(HaveLen(1))
			Expect(pciBacking2.AllowedDevice[0].VendorId).To(Equal(int32(52)))
			Expect(pciBacking2.AllowedDevice[0].DeviceId).To(Equal(int32(53)))
			Expect(pciBacking2.CustomLabel).To(Equal("SampleLabel2"))

			// CPU and memory should be from vm class
			Expect(o.Summary.Config.NumCpu).To(BeEquivalentTo(*vmClass.Spec.CPU.Default))
			Expect(o.Summary.Config.MemorySizeMB).To(BeEquivalentTo(vmClass.Spec.Memory.Default.Value() / 1024 / 1024))
		})
	})

	Context("VM Class Config specifies disks, disk controllers, other miscellaneous devices", func() {
		BeforeEach(func() {
			// Create the ConfigSpec with disks, disk controller and some misc devices: pointing device,
			// video card, etc. This works fine with vcsim and helps with testing adding misc devices.
			// The simulator can still reconfigure the VM with default device types like pointing devices,
			// keyboard, video card, etc. But VC has some restrictions with reconfiguring a VM with new
			// default device types via ConfigSpec and are usually ignored.
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualPointingDevice{
							VirtualDevice: vimtypes.VirtualDevice{
								Backing: &vimtypes.VirtualPointingDeviceDeviceBackingInfo{
									HostPointingDevice: "autodetect",
								},
								Key:           700,
								ControllerKey: 300,
							},
						},
					},
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualPS2Controller{
							VirtualController: vimtypes.VirtualController{
								Device: []int32{700},
								VirtualDevice: vimtypes.VirtualDevice{
									Key: 300,
								},
							},
						},
					},
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualMachineVideoCard{
							UseAutoDetect: ptr.To(false),
							NumDisplays:   1,
							VirtualDevice: vimtypes.VirtualDevice{
								Key:           500,
								ControllerKey: 100,
							},
						},
					},
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualPCIController{
							VirtualController: vimtypes.VirtualController{
								Device: []int32{500},
								VirtualDevice: vimtypes.VirtualDevice{
									Key: 100,
								},
							},
						},
					},
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualDisk{
							CapacityInBytes: 1024,
							VirtualDevice: vimtypes.VirtualDevice{
								Key: -42,
								Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
									ThinProvisioned: ptr.To(true),
								},
							},
						},
					},
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualSCSIController{
							VirtualController: vimtypes.VirtualController{
								Device: []int32{-42},
							},
						},
					},
				},
			}
		})

		It("Reconfigures the VM with all misc devices in ConfigSpec, including SCSI disk controller", func() {
			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())

			devList := object.VirtualDeviceList(o.Config.Hardware.Device)

			// Fast Deploy creates the VM from the ConfigSpec directly, so the
			// VM has exactly the devices the class asked for. The content
			// library deploy path instead left a vcsim-supplied default
			// pointing device and video card behind alongside these.
			pointingDev := devList.SelectByType(&vimtypes.VirtualPointingDevice{})
			Expect(pointingDev).To(HaveLen(1))
			dev := pointingDev[0].GetVirtualDevice()
			backing, ok := dev.Backing.(*vimtypes.VirtualPointingDeviceDeviceBackingInfo)
			Expect(ok).Should(BeTrue())
			Expect(backing.HostPointingDevice).To(Equal("autodetect"))
			Expect(dev.Key).To(Equal(int32(700)))
			Expect(dev.ControllerKey).To(Equal(int32(300)))

			ps2Controllers := devList.SelectByType(&vimtypes.VirtualPS2Controller{})
			Expect(ps2Controllers).To(HaveLen(1))
			dev = ps2Controllers[0].GetVirtualDevice()
			Expect(dev.Key).To(Equal(int32(300)))

			pciControllers := devList.SelectByType(&vimtypes.VirtualPCIController{})
			Expect(pciControllers).To(HaveLen(1))
			dev = pciControllers[0].GetVirtualDevice()
			Expect(dev.Key).To(Equal(int32(100)))

			video := devList.SelectByType(&vimtypes.VirtualMachineVideoCard{})
			Expect(video).To(HaveLen(1))
			dev = video[0].GetVirtualDevice()
			Expect(dev.Key).To(Equal(int32(500)))
			Expect(dev.ControllerKey).To(Equal(int32(100)))

			// SCSI disk controllers may remain due to CNS and RDM.
			diskControllers := devList.SelectByType(&vimtypes.VirtualSCSIController{})
			Expect(diskControllers).To(HaveLen(1))

			// Only preexisting disk should be present on VM -- len: 1
			disks := devList.SelectByType(&vimtypes.VirtualDisk{})
			Expect(disks).To(HaveLen(1))
			dev = disks[0].GetVirtualDevice()
			Expect(dev.Key).ToNot(Equal(int32(-42)))
		})
	})

	Context("VM Class Config does not specify a hardware version", func() {

		Context("VM Class has vGPU and/or DDPIO devices", func() {
			BeforeEach(func() {
				// Create the ConfigSpec with a GPU and a DDPIO device.
				configSpec = &vimtypes.VirtualMachineConfigSpec{
					Name: "dummy-VM",
					DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
						&vimtypes.VirtualDeviceConfigSpec{
							Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
							Device: &vimtypes.VirtualPCIPassthrough{
								VirtualDevice: vimtypes.VirtualDevice{
									Backing: &vimtypes.VirtualPCIPassthroughVmiopBackingInfo{
										Vgpu: "profile-from-configspec",
									},
								},
							},
						},
						&vimtypes.VirtualDeviceConfigSpec{
							Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
							Device: &vimtypes.VirtualPCIPassthrough{
								VirtualDevice: vimtypes.VirtualDevice{
									Backing: &vimtypes.VirtualPCIPassthroughDynamicBackingInfo{
										AllowedDevice: []vimtypes.VirtualPCIPassthroughAllowedDevice{
											{
												VendorId: 52,
												DeviceId: 53,
											},
										},
										CustomLabel: "label-from-configspec",
									},
								},
							},
						},
					},
				}
			})

			It("creates a VM with a hardware version minimum supported for PCI devices", func() {
				var o mo.VirtualMachine
				Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())
				Expect(o.Config.Version).To(Equal(fmt.Sprintf("vmx-%d", pkgconst.MinSupportedHWVersionForPCIPassthruDevices)))
			})
		})

		Context("VM Class has vGPU and/or DDPIO devices and VM spec has a PVC", func() {
			BeforeEach(func() {
				// Need to create the PVC before creating the VM.
				skipCreateOrUpdateVM = true

				// Create the ConfigSpec with a GPU and a DDPIO device.
				configSpec = &vimtypes.VirtualMachineConfigSpec{
					Name: "dummy-VM",
					DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
						&vimtypes.VirtualDeviceConfigSpec{
							Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
							Device: &vimtypes.VirtualPCIPassthrough{
								VirtualDevice: vimtypes.VirtualDevice{
									Backing: &vimtypes.VirtualPCIPassthroughVmiopBackingInfo{
										Vgpu: "profile-from-configspec",
									},
								},
							},
						},
						&vimtypes.VirtualDeviceConfigSpec{
							Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
							Device: &vimtypes.VirtualPCIPassthrough{
								VirtualDevice: vimtypes.VirtualDevice{
									Backing: &vimtypes.VirtualPCIPassthroughDynamicBackingInfo{
										AllowedDevice: []vimtypes.VirtualPCIPassthroughAllowedDevice{
											{
												VendorId: 52,
												DeviceId: 53,
											},
										},
										CustomLabel: "label-from-configspec",
									},
								},
							},
						},
					},
				}

				vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
					{
						Name: "dummy-vol",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: "pvc-claim-1",
								},
							},
						},
					},
				}

				vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
					{
						Name:     "dummy-vol",
						Attached: true,
					},
				}
			})

			It("creates a VM with a hardware version minimum supported for PCI devices", func() {
				pvc1 := &corev1.PersistentVolumeClaim{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "pvc-claim-1",
						Namespace: vm.Namespace,
					},
					Spec: corev1.PersistentVolumeClaimSpec{
						StorageClassName: ptr.To(ctx.StorageClassName),
					},
				}
				Expect(ctx.Client.Create(ctx, pvc1)).To(Succeed())

				vcVM, err := createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
				Expect(err).ToNot(HaveOccurred())

				var o mo.VirtualMachine
				Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())
				Expect(o.Config.Version).To(Equal(fmt.Sprintf("vmx-%d", pkgconst.MinSupportedHWVersionForPCIPassthruDevices)))
			})
		})

		Context("VM spec has a PVC", func() {
			BeforeEach(func() {
				// Need to create the PVC before creating the VM.
				skipCreateOrUpdateVM = true

				vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
					{
						Name: "dummy-vol",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: "pvc-claim-1",
								},
							},
						},
					},
				}

				vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
					{
						Name:     "dummy-vol",
						Attached: true,
					},
				}
			})

			It("creates a VM with a hardware version minimum supported for PVCs", func() {
				pvc1 := &corev1.PersistentVolumeClaim{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "pvc-claim-1",
						Namespace: vm.Namespace,
					},
					Spec: corev1.PersistentVolumeClaimSpec{
						StorageClassName: ptr.To(ctx.StorageClassName),
					},
				}
				Expect(ctx.Client.Create(ctx, pvc1)).To(Succeed())

				vcVM, err := createOrUpdateAndGetVcVM(ctx, vmProvider, vm)
				Expect(err).ToNot(HaveOccurred())

				var o mo.VirtualMachine
				Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())
				Expect(o.Config.Version).To(Equal(fmt.Sprintf("vmx-%d", pkgconst.MinSupportedHWVersionForPVC)))
			})

		})
	})

	Context("VM Class Config specifies a hardware version", func() {
		BeforeEach(func() {
			configSpec = &vimtypes.VirtualMachineConfigSpec{Version: "vmx-14"}
		})

		When("The minimum hardware version on the VMSpec is greater than VMClass", func() {
			BeforeEach(func() {
				vm.Spec.MinHardwareVersion = 15
			})

			It("updates the VM to minimum hardware version from the Spec", func() {
				var o mo.VirtualMachine
				Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())
				Expect(o.Config.Version).To(Equal("vmx-15"))
			})
		})

		When("The minimum hardware version on the VMSpec is less than VMClass", func() {
			BeforeEach(func() {
				vm.Spec.MinHardwareVersion = 13
			})

			It("uses the hardware version from the VMClass", func() {
				var o mo.VirtualMachine
				Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())
				Expect(o.Config.Version).To(Equal("vmx-14"))
			})
		})
	})

	When("configSpec has disk and disk controllers", func() {
		BeforeEach(func() {
			configSpec = &vimtypes.VirtualMachineConfigSpec{
				Name: "dummy-VM",
				DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualSATAController{
							VirtualController: vimtypes.VirtualController{
								VirtualDevice: vimtypes.VirtualDevice{
									Key: 101,
								},
							},
						},
					},
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualSCSIController{
							VirtualController: vimtypes.VirtualController{
								VirtualDevice: vimtypes.VirtualDevice{
									Key: 103,
								},
							},
						},
					},
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualNVMEController{
							VirtualController: vimtypes.VirtualController{
								VirtualDevice: vimtypes.VirtualDevice{
									Key: 104,
								},
							},
						},
					},
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualDisk{
							CapacityInBytes: 1024,
							VirtualDevice: vimtypes.VirtualDevice{
								Key: -42,
								Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
									ThinProvisioned: ptr.To(true),
								},
							},
						},
					},
				},
			}
		})

		It("creates a VM with disk controllers", func() {
			var o mo.VirtualMachine
			Expect(vcVM.Properties(ctx, vcVM.Reference(), nil, &o)).To(Succeed())

			devList := object.VirtualDeviceList(o.Config.Hardware.Device)
			satacont := devList.SelectByType(&vimtypes.VirtualSATAController{})
			Expect(satacont).To(HaveLen(1))
			dev := satacont[0].GetVirtualDevice()
			Expect(dev.Key).To(Equal(int32(101)))

			scsicont := devList.SelectByType(&vimtypes.VirtualSCSIController{})
			Expect(scsicont).To(HaveLen(1))
			dev = scsicont[0].GetVirtualDevice()
			Expect(dev.Key).To(Equal(int32(103)))

			nvmecont := devList.SelectByType(&vimtypes.VirtualNVMEController{})
			Expect(nvmecont).To(HaveLen(1))
			dev = nvmecont[0].GetVirtualDevice()
			Expect(dev.Key).To(Equal(int32(104)))

			// only preexisting disk should be present on VM -- len: 1
			disks := devList.SelectByType(&vimtypes.VirtualDisk{})
			Expect(disks).To(HaveLen(1))
			dev1 := disks[0].GetVirtualDevice()
			Expect(dev1.Key).ToNot(Equal(int32(-42)))
		})
	})
}
