// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package session_test

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vapi/tags"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	vspherepolv1 "github.com/vmware-tanzu/vm-operator/external/vsphere-policy/api/v1alpha1"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	ctxop "github.com/vmware-tanzu/vm-operator/pkg/context/operation"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/clustermodules"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/network"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/session"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/vmlifecycle"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	pkgclient "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/client"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig"
	vmconfextraconfig "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/extraconfig"
	vmconfpolicy "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/policy"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("Update ConfigSpec", func() {

	var (
		ctx        context.Context
		config     *vimtypes.VirtualMachineConfigInfo
		configSpec *vimtypes.VirtualMachineConfigSpec
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContext()
		config = &vimtypes.VirtualMachineConfigInfo{}
		configSpec = &vimtypes.VirtualMachineConfigSpec{}
	})

	// Just a few examples for testing these things here. Need to think more about whether this
	// is a good way or not. Probably better to do this via UpdateVirtualMachine when we have
	// better integration tests.

	Context("Basic Hardware", func() {
		var vmClassSpec *vmopv1.VirtualMachineClassSpec

		BeforeEach(func() {
			vmClassSpec = &vmopv1.VirtualMachineClassSpec{}
		})

		JustBeforeEach(func() {
			session.UpdateHardwareConfigSpec(config, configSpec, vmClassSpec)
		})

		Context("Updates Hardware", func() {
			BeforeEach(func() {
				vmClassSpec.CPU = &vmopv1.IntRange{Default: ptr.To[int32](42)}
				vmClassSpec.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse("2000Mi"))}
			})

			It("config spec is not empty", func() {
				Expect(configSpec.NumCPUs).To(BeNumerically("==", 42))
				Expect(configSpec.MemoryMB).To(BeNumerically("==", 2000))
			})
		})

		Context("config already matches", func() {
			BeforeEach(func() {
				config.Hardware.NumCPU = 42
				vmClassSpec.CPU = &vmopv1.IntRange{Default: ptr.To(config.Hardware.NumCPU)}
				config.Hardware.MemoryMB = 1500
				vmClassSpec.Memory = &vmopv1.ResourceQuantityRange{Default: ptr.To(resource.MustParse(fmt.Sprintf("%dMi", config.Hardware.MemoryMB)))}
			})

			It("config spec show no changes", func() {
				Expect(configSpec.NumCPUs).To(BeZero())
				Expect(configSpec.MemoryMB).To(BeZero())
			})
		})
	})

	Context("ExtraConfig", func() {
		var vm *vmopv1.VirtualMachine
		var globalExtraConfig map[string]string
		var ecMap map[string]string

		BeforeEach(func() {
			vm = &vmopv1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Annotations: make(map[string]string),
				},
			}
			globalExtraConfig = make(map[string]string)
		})

		JustBeforeEach(func() {
			session.UpdateConfigSpecExtraConfig(
				config,
				configSpec,
				vm,
				globalExtraConfig)

			ecMap = pkgutil.OptionValues(configSpec.ExtraConfig).StringMap()
		})

		Context("Empty input", func() {
			Specify("no changes", func() {
				Expect(ecMap).To(BeEmpty())
			})
		})

		When("vm and globalExtraConfig params are nil", func() {
			BeforeEach(func() {
				vm = nil
				globalExtraConfig = nil
			})
			Specify("no changes", func() {
				Expect(ecMap).To(BeEmpty())
			})
		})

		When("globalExtraConfig has direct boot keys", func() {
			BeforeEach(func() {
				globalExtraConfig["guestinfo.test"] = "test"
				globalExtraConfig["directBoot.linux"] = "/vmfs/volumes/x/vmlinuz"
				globalExtraConfig["DIRECTBOOT.initrd0"] = "/vmfs/volumes/x/initrd"
			})

			It("does not write the direct boot keys", func() {
				Expect(ecMap).To(HaveKeyWithValue("guestinfo.test", "test"))
				Expect(ecMap).ToNot(HaveKey("directBoot.linux"))
				Expect(ecMap).ToNot(HaveKey("DIRECTBOOT.initrd0"))
			})
		})

		Context("Updates configSpec.ExtraConfig", func() {
			BeforeEach(func() {
				config.ExtraConfig = append(config.ExtraConfig, &vimtypes.OptionValue{
					Key: constants.VMOperatorV1Alpha1ExtraConfigKey, Value: constants.VMOperatorV1Alpha1ConfigReady})
				globalExtraConfig["guestinfo.test"] = "test"
				globalExtraConfig["global"] = "test"
			})

			When("VM uses LinuxPrep with vAppConfig bootstrap", func() {
				BeforeEach(func() {
					vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
						LinuxPrep:  &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
						VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{},
					}
				})

				It("Expected configSpec.ExtraConfig", func() {
					By("VM Image compatible", func() {
						Expect(ecMap).To(HaveKeyWithValue(constants.VMOperatorV1Alpha1ExtraConfigKey, constants.VMOperatorV1Alpha1ConfigEnabled))
					})

					By("Global map", func() {
						Expect(ecMap).To(HaveKeyWithValue("guestinfo.test", "test"))
						Expect(ecMap).To(HaveKeyWithValue("global", "test"))
					})
				})
			})

			Context("When VM uses other bootstrap", func() {
				BeforeEach(func() {
					vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
						Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{},
					}
				})

				It("defer cloud-init extra config is still ready", func() {
					By("Should not include an update to the ExtraConfig field", func() {
						Expect(ecMap).ToNot(HaveKey(constants.VMOperatorV1Alpha1ExtraConfigKey))
					})

					By("Global map", func() {
						Expect(ecMap).To(HaveKeyWithValue("guestinfo.test", "test"))
						Expect(ecMap).To(HaveKeyWithValue("global", "test"))
					})
				})
			})
		})

		Context("ExtraConfig has a non-empty MM flag", func() {
			BeforeEach(func() {
				config.ExtraConfig = append(
					config.ExtraConfig,
					&vimtypes.OptionValue{
						Key:   constants.MMPowerOffVMExtraConfigKey,
						Value: "true",
					})
			})
			It("Should be set to an empty value", func() {
				Expect(ecMap).To(HaveKeyWithValue(constants.MMPowerOffVMExtraConfigKey, ""))
			})
			When("vm params are nil", func() {
				BeforeEach(func() {
					vm = nil
				})
				It("Should be set to an empty value", func() {
					Expect(ecMap).To(HaveKeyWithValue(constants.MMPowerOffVMExtraConfigKey, ""))
				})
				When("globalExtraConfig is nil", func() {
					BeforeEach(func() {
						globalExtraConfig = nil
					})
					It("Should be set to an empty value", func() {
						Expect(ecMap).To(HaveKeyWithValue(constants.MMPowerOffVMExtraConfigKey, ""))
					})
				})
			})
		})

		Context("ExtraConfig value already exists", func() {
			BeforeEach(func() {
				config.ExtraConfig = append(config.ExtraConfig, &vimtypes.OptionValue{Key: "foo", Value: "bar"})
				globalExtraConfig["foo"] = "bar"
			})

			It("No changes", func() {
				Expect(ecMap).To(BeEmpty())
			})
		})
	})

	Context("ChangeBlockTracking", func() {
		var vmSpec vmopv1.VirtualMachineSpec

		BeforeEach(func() {
			config.ChangeTrackingEnabled = nil
		})

		AfterEach(func() {
			configSpec.ChangeTrackingEnabled = nil
		})

		It("cbt and status cbt unset", func() {
			session.UpdateConfigSpecChangeBlockTracking(config, configSpec, vmSpec)
			Expect(configSpec.ChangeTrackingEnabled).To(BeNil())
		})

		It("configSpec cbt set to true", func() {
			config.ChangeTrackingEnabled = ptr.To(true)
			vmSpec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
				ChangeBlockTracking: ptr.To(false),
			}

			session.UpdateConfigSpecChangeBlockTracking(config, configSpec, vmSpec)
			Expect(configSpec.ChangeTrackingEnabled).ToNot(BeNil())
			Expect(*configSpec.ChangeTrackingEnabled).To(BeFalse())
		})

		It("configSpec cbt set to true with Advanced set to nil", func() {
			config.ChangeTrackingEnabled = ptr.To(true)
			vmSpec.Advanced = nil

			session.UpdateConfigSpecChangeBlockTracking(config, configSpec, vmSpec)
			Expect(configSpec.ChangeTrackingEnabled).To(BeNil())
		})

		It("configSpec cbt set to false", func() {
			config.ChangeTrackingEnabled = ptr.To(false)
			vmSpec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
				ChangeBlockTracking: ptr.To(true),
			}

			session.UpdateConfigSpecChangeBlockTracking(config, configSpec, vmSpec)
			Expect(configSpec.ChangeTrackingEnabled).ToNot(BeNil())
			Expect(*configSpec.ChangeTrackingEnabled).To(BeTrue())
		})

		It("configSpec cbt matches", func() {
			config.ChangeTrackingEnabled = ptr.To(true)
			vmSpec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
				ChangeBlockTracking: ptr.To(true),
			}

			session.UpdateConfigSpecChangeBlockTracking(config, configSpec, vmSpec)
			Expect(configSpec.ChangeTrackingEnabled).To(BeNil())
		})
	})

	XContext("Ethernet Card Changes", func() {
		var expectedList object.VirtualDeviceList
		var currentList object.VirtualDeviceList
		var deviceChanges []vimtypes.BaseVirtualDeviceConfigSpec
		var dvpg1 *vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo
		var dvpg2 *vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo
		var results network.NetworkInterfaceResults
		var err error

		BeforeEach(func() {
			dvpg1 = &vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo{
				Port: vimtypes.DistributedVirtualSwitchPortConnection{
					PortgroupKey: "key1",
					SwitchUuid:   "uuid1",
				},
			}

			dvpg2 = &vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo{
				Port: vimtypes.DistributedVirtualSwitchPortConnection{
					PortgroupKey: "key2",
					SwitchUuid:   "uuid2",
				},
			}
		})

		JustBeforeEach(func() {
			for i := range expectedList {
				results.Devices = append(results.Devices,
					network.Device{
						EthCard: expectedList[i],
					})
			}
			deviceChanges, err = session.UpdateEthCardDeviceChanges(ctx, &results, currentList)
		})

		AfterEach(func() {
			currentList = nil
			expectedList = nil
			results = network.NetworkInterfaceResults{}
		})

		Context("No devices", func() {
			It("returns empty list", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(deviceChanges).To(BeEmpty())
				Expect(results.UpdatedEthCards).To(BeFalse())
			})
		})

		Context("No device change when nothing changes", func() {
			var card1 vimtypes.BaseVirtualDevice
			var key1 int32 = 100
			var card2 vimtypes.BaseVirtualDevice
			var key2 int32 = 200

			BeforeEach(func() {
				card1, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet3", dvpg1)
				Expect(err).ToNot(HaveOccurred())
				card1.GetVirtualDevice().Key = key1
				expectedList = append(expectedList, card1)

				card2, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet3", dvpg1)
				Expect(err).ToNot(HaveOccurred())
				card2.GetVirtualDevice().Key = key2
				currentList = append(currentList, card2)
			})

			It("returns no device changes", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(deviceChanges).To(BeEmpty())
				Expect(results.UpdatedEthCards).To(BeFalse())
			})
		})

		Context("Add device", func() {
			var card1 vimtypes.BaseVirtualDevice
			var key1 int32 = 100

			BeforeEach(func() {
				card1, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet3", dvpg1)
				Expect(err).ToNot(HaveOccurred())
				card1.GetVirtualDevice().Key = key1
				expectedList = append(expectedList, card1)
			})

			It("returns add device change", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(deviceChanges).To(HaveLen(1))
				Expect(results.UpdatedEthCards).To(BeTrue())

				configSpec := deviceChanges[0].GetVirtualDeviceConfigSpec()
				Expect(configSpec.Device.GetVirtualDevice().Key).To(Equal(card1.GetVirtualDevice().Key))
				Expect(configSpec.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationAdd))
			})
		})

		Context("Add and remove device when backing change", func() {
			var card1 vimtypes.BaseVirtualDevice
			var card2 vimtypes.BaseVirtualDevice

			BeforeEach(func() {
				card1, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet3", dvpg1)
				Expect(err).ToNot(HaveOccurred())
				expectedList = append(expectedList, card1)

				card2, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet3", dvpg2)
				Expect(err).ToNot(HaveOccurred())
				currentList = append(currentList, card2)
			})

			It("returns remove and add device changes", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(deviceChanges).To(HaveLen(2))
				Expect(results.UpdatedEthCards).To(BeTrue())

				configSpec := deviceChanges[0].GetVirtualDeviceConfigSpec()
				Expect(configSpec.Device.GetVirtualDevice().Key).To(Equal(card2.GetVirtualDevice().Key))
				Expect(configSpec.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationRemove))

				configSpec = deviceChanges[1].GetVirtualDeviceConfigSpec()
				Expect(configSpec.Device.GetVirtualDevice().Key).To(Equal(card1.GetVirtualDevice().Key))
				Expect(configSpec.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationAdd))
			})
		})

		Context("Add and remove device when MAC address is different", func() {
			var card1 vimtypes.BaseVirtualDevice
			var key1 int32 = 100
			var card2 vimtypes.BaseVirtualDevice
			var key2 int32 = 200

			BeforeEach(func() {
				card1, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet3", dvpg1)
				Expect(err).ToNot(HaveOccurred())
				card1.GetVirtualDevice().Key = key1
				card1.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard().AddressType = string(vimtypes.VirtualEthernetCardMacTypeManual)
				card1.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard().MacAddress = "mac1"
				expectedList = append(expectedList, card1)

				card2, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet3", dvpg1)
				Expect(err).ToNot(HaveOccurred())
				card2.GetVirtualDevice().Key = key2
				card2.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard().AddressType = string(vimtypes.VirtualEthernetCardMacTypeManual)
				card2.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard().MacAddress = "mac2"
				currentList = append(currentList, card2)
			})

			It("returns remove and add device changes", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(deviceChanges).To(HaveLen(2))
				Expect(results.UpdatedEthCards).To(BeTrue())

				configSpec := deviceChanges[0].GetVirtualDeviceConfigSpec()
				Expect(configSpec.Device.GetVirtualDevice().Key).To(Equal(card2.GetVirtualDevice().Key))
				Expect(configSpec.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationRemove))

				configSpec = deviceChanges[1].GetVirtualDeviceConfigSpec()
				Expect(configSpec.Device.GetVirtualDevice().Key).To(Equal(card1.GetVirtualDevice().Key))
				Expect(configSpec.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationAdd))
			})
		})

		XContext("Add and remove device when card type is different", func() {
			var card1 vimtypes.BaseVirtualDevice
			var key1 int32 = 100
			var card2 vimtypes.BaseVirtualDevice
			var key2 int32 = 200

			BeforeEach(func() {
				card1, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet3", dvpg1)
				Expect(err).ToNot(HaveOccurred())
				card1.GetVirtualDevice().Key = key1
				expectedList = append(expectedList, card1)

				card2, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet2", dvpg1)
				Expect(err).ToNot(HaveOccurred())
				card2.GetVirtualDevice().Key = key2
				currentList = append(currentList, card2)
			})

			It("returns remove and add device changes", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(deviceChanges).To(HaveLen(2))

				configSpec := deviceChanges[0].GetVirtualDeviceConfigSpec()
				Expect(configSpec.Device.GetVirtualDevice().Key).To(Equal(card2.GetVirtualDevice().Key))
				Expect(configSpec.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationRemove))

				configSpec = deviceChanges[1].GetVirtualDeviceConfigSpec()
				Expect(configSpec.Device.GetVirtualDevice().Key).To(Equal(card1.GetVirtualDevice().Key))
				Expect(configSpec.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationAdd))
			})
		})

		Context("Add and remove device when ExternalID is different", func() {
			var card1 vimtypes.BaseVirtualDevice
			var key1 int32 = 100
			var card2 vimtypes.BaseVirtualDevice
			var key2 int32 = 200

			BeforeEach(func() {
				card1, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet3", dvpg1)
				Expect(err).ToNot(HaveOccurred())
				card1.GetVirtualDevice().Key = key1
				card1.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard().ExternalId = "ext1"
				expectedList = append(expectedList, card1)

				card2, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet3", dvpg1)
				Expect(err).ToNot(HaveOccurred())
				card2.GetVirtualDevice().Key = key2
				card2.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard().ExternalId = "ext2"
				currentList = append(currentList, card2)
			})

			It("returns remove and add device changes", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(deviceChanges).To(HaveLen(2))
				Expect(results.UpdatedEthCards).To(BeTrue())

				configSpec := deviceChanges[0].GetVirtualDeviceConfigSpec()
				Expect(configSpec.Device.GetVirtualDevice().Key).To(Equal(card2.GetVirtualDevice().Key))
				Expect(configSpec.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationRemove))

				configSpec = deviceChanges[1].GetVirtualDeviceConfigSpec()
				Expect(configSpec.Device.GetVirtualDevice().Key).To(Equal(card1.GetVirtualDevice().Key))
				Expect(configSpec.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationAdd))
			})
		})

		Context("Keeps existing device with same backing", func() {
			var card1 vimtypes.BaseVirtualDevice
			var key1 int32 = 100
			var card2 vimtypes.BaseVirtualDevice
			var key2 int32 = 200

			BeforeEach(func() {
				card1, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet3", dvpg1)
				Expect(err).ToNot(HaveOccurred())
				card1.GetVirtualDevice().Key = key1
				Expect(results.UpdatedEthCards).To(BeFalse())
				expectedList = append(expectedList, card1)

				card2, err = object.EthernetCardTypes().CreateEthernetCard("vmxnet3", dvpg1)
				Expect(err).ToNot(HaveOccurred())
				card2.GetVirtualDevice().Key = key2
				currentList = append(currentList, card2)
			})

			It("returns empty list", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(deviceChanges).To(BeEmpty())
				Expect(results.UpdatedEthCards).To(BeFalse())
			})
		})
	})

	Context("Create vSphere PCI device", func() {
		var vgpuDevices = []vmopv1.VGPUDevice{
			{
				Name:        "gpu0",
				ProfileName: "SampleProfile",
			},
		}
		var ddpioDevices = []vmopv1.DynamicDirectPathIODevice{
			{
				Name:        "ddpio0",
				VendorID:    42,
				DeviceID:    43,
				CustomLabel: "SampleLabel",
			},
		}
		var pciDevices vmopv1.VirtualMachineClassHardware
		Context("For VM Class Spec vGPU device", func() {
			BeforeEach(func() {
				pciDevices = vmopv1.VirtualMachineClassHardware{
					VGPUs: &vmopv1.VGPUDeviceListPolicy{Default: vgpuDevices},
				}
			})
			It("should create vSphere device with VmiopBackingInfo", func() {
				vSphereDevices := virtualmachine.CreatePCIDevicesFromVMClass(pciDevices)
				Expect(vSphereDevices).To(HaveLen(1))
				virtualDevice := vSphereDevices[0].GetVirtualDevice()
				backing := virtualDevice.Backing.(*vimtypes.VirtualPCIPassthroughVmiopBackingInfo)
				Expect(backing.Vgpu).To(Equal(pciDevices.VGPUs.Default[0].ProfileName))
			})
		})
		Context("For VM Class Spec Dynamic DirectPath I/O device", func() {
			BeforeEach(func() {
				pciDevices = vmopv1.VirtualMachineClassHardware{
					DynamicDirectPathIODevices: &vmopv1.DynamicDirectPathIODeviceListPolicy{Default: ddpioDevices},
				}
			})
			It("should create vSphere device with DynamicBackingInfo", func() {
				vSphereDevices := virtualmachine.CreatePCIDevicesFromVMClass(pciDevices)
				Expect(vSphereDevices).To(HaveLen(1))
				virtualDevice := vSphereDevices[0].GetVirtualDevice()
				backing := virtualDevice.Backing.(*vimtypes.VirtualPCIPassthroughDynamicBackingInfo)
				Expect(backing.AllowedDevice[0].DeviceId).To(Equal(int32(pciDevices.DynamicDirectPathIODevices.Default[0].DeviceID)))
				Expect(backing.AllowedDevice[0].VendorId).To(Equal(int32(pciDevices.DynamicDirectPathIODevices.Default[0].VendorID)))
				Expect(backing.CustomLabel).To(Equal(pciDevices.DynamicDirectPathIODevices.Default[0].CustomLabel))
			})
		})

		When("PCI devices from ConfigSpec are specified", func() {

			var devIn []*vimtypes.VirtualPCIPassthrough

			Context("For ConfigSpec VGPU device", func() {
				BeforeEach(func() {
					devIn = []*vimtypes.VirtualPCIPassthrough{
						{
							VirtualDevice: vimtypes.VirtualDevice{
								Backing: &vimtypes.VirtualPCIPassthroughVmiopBackingInfo{
									Vgpu: "configspec-profile",
								},
							},
						},
					}
				})
				It("should create vSphere device with VmiopBackingInfo", func() {
					devList := virtualmachine.CreatePCIDevicesFromConfigSpec(devIn)
					Expect(devList).To(HaveLen(1))

					Expect(devList[0]).ToNot(BeNil())
					Expect(devList[0]).To(BeAssignableToTypeOf(&vimtypes.VirtualPCIPassthrough{}))
					Expect(devList[0].(*vimtypes.VirtualPCIPassthrough).Backing).ToNot(BeNil())
					Expect(devList[0].(*vimtypes.VirtualPCIPassthrough).Backing).To(BeAssignableToTypeOf(&vimtypes.VirtualPCIPassthroughVmiopBackingInfo{}))
					Expect(devList[0].(*vimtypes.VirtualPCIPassthrough).Backing.(*vimtypes.VirtualPCIPassthroughVmiopBackingInfo).Vgpu).To(Equal("configspec-profile"))
				})
			})

			Context("For ConfigSpec DirectPath I/O device", func() {
				BeforeEach(func() {
					devIn = []*vimtypes.VirtualPCIPassthrough{
						{
							VirtualDevice: vimtypes.VirtualDevice{
								Backing: &vimtypes.VirtualPCIPassthroughDynamicBackingInfo{
									CustomLabel: "configspec-ddpio-label",
									AllowedDevice: []vimtypes.VirtualPCIPassthroughAllowedDevice{
										{
											VendorId: 456,
											DeviceId: 457,
										},
									},
								},
							},
						},
					}
				})
				It("should create vSphere device with DynamicBackingInfo", func() {
					devList := virtualmachine.CreatePCIDevicesFromConfigSpec(devIn)
					Expect(devList).To(HaveLen(1))

					Expect(devList[0]).ToNot(BeNil())
					Expect(devList[0]).To(BeAssignableToTypeOf(&vimtypes.VirtualPCIPassthrough{}))

					Expect(devList[0].(*vimtypes.VirtualPCIPassthrough).Backing).ToNot(BeNil())
					backing := devList[0].(*vimtypes.VirtualPCIPassthrough).Backing
					Expect(backing).To(BeAssignableToTypeOf(&vimtypes.VirtualPCIPassthroughDynamicBackingInfo{}))

					Expect(backing.(*vimtypes.VirtualPCIPassthroughDynamicBackingInfo).CustomLabel).To(Equal("configspec-ddpio-label"))
					Expect(backing.(*vimtypes.VirtualPCIPassthroughDynamicBackingInfo).AllowedDevice[0].VendorId).To(BeEquivalentTo(456))
					Expect(backing.(*vimtypes.VirtualPCIPassthroughDynamicBackingInfo).AllowedDevice[0].DeviceId).To(BeEquivalentTo(457))
				})
			})
		})
	})

	Context("UpdateConfigSpecGuestID", func() {
		const fakeGuestID = "fakeGuestID"
		var vmSpecGuestID string

		JustBeforeEach(func() {
			session.UpdateConfigSpecGuestID(config, configSpec, vmSpecGuestID)
		})

		When("VM spec guestID is empty", func() {
			BeforeEach(func() {
				vmSpecGuestID = ""
			})

			It("should not set guestID in configSpec", func() {
				Expect(configSpec.GuestId).To(BeEmpty())
			})
		})

		When("VM spec guestID is not empty and VM ConfigInfo guestID is empty", func() {
			BeforeEach(func() {
				vmSpecGuestID = fakeGuestID
				config.GuestId = ""
			})

			It("should set guestID in configSpec", func() {
				Expect(configSpec.GuestId).To(Equal(vmSpecGuestID))
			})
		})

		When("VM spec guestID is different from the VM ConfigInfo guestID", func() {
			BeforeEach(func() {
				vmSpecGuestID = fakeGuestID
				config.GuestId = "some-other-guestID"
			})

			It("should set guestID in configSpec", func() {
				Expect(configSpec.GuestId).To(Equal(vmSpecGuestID))
			})
		})

		When("VM spec guestID already matches VM ConfigInfo guestID", func() {
			BeforeEach(func() {
				config.GuestId = fakeGuestID
				vmSpecGuestID = fakeGuestID
			})

			It("should not set guestID in configSpec", func() {
				Expect(configSpec.GuestId).To(BeEmpty())
			})
		})
	})
})

var _ = Describe("UpdateVirtualMachine", func() {

	var (
		ctx        *builder.TestContextForVCSim
		testConfig builder.VCSimTestConfig
		sess       *session.Session
		vm         *vmopv1.VirtualMachine
		vcVM       *object.VirtualMachine
		vmCtx      pkgctx.VirtualMachineContext
		updateArgs *session.VMUpdateArgs
		resizeArgs *session.VMResizeArgs
		vmProps    = vsphere.VMUpdatePropertiesSelector
	)

	BeforeEach(func() {
		testConfig.NumFaultDomains = 1
		vm = builder.DummyVirtualMachine()
		vm.Name = "my-vm"
		vm.Namespace = "my-namespace"
		vm.Spec.Hardware = nil
		vm.Spec.Network.Interfaces = nil
		vm.Spec.Volumes = nil
		resizeArgs = nil
		updateArgs = &session.VMUpdateArgs{
			ResourcePolicy: &vmopv1.VirtualMachineSetResourcePolicy{},
		}
	})

	getResizeArgs := func() (*session.VMResizeArgs, error) {
		return resizeArgs, nil
	}
	getUpdateArgs := func() (*session.VMUpdateArgs, error) {
		return updateArgs, nil
	}

	JustBeforeEach(func() {
		ctx = suite.NewTestContextForVCSim(testConfig)

		vcClient, err := pkgclient.NewClient(ctx, ctx.VCClientConfig)
		Expect(err).ToNot(HaveOccurred())

		ccr, err := ctx.Finder.ClusterComputeResourceOrDefault(ctx, "*")
		Expect(err).ToNot(HaveOccurred())
		Expect(ccr).ToNot(BeNil())

		vmList, err := ctx.Finder.VirtualMachineList(ctx, "*")
		Expect(err).ToNot(HaveOccurred())
		Expect(vmList).ToNot(BeNil())
		Expect(vmList).ToNot(BeEmpty())
		vcVM = vmList[0]

		vmCtx = pkgctx.VirtualMachineContext{
			Context: ctxop.WithContext(ctx),
			Logger:  suite.GetLogger().WithName(vcVM.Name()),
			VM:      vm,
		}

		pkgcfg.UpdateContext(vmCtx, func(config *pkgcfg.Config) {
			config.NetworkProviderType = pkgcfg.NetworkProviderTypeNamed
		})

		configSpec := vimtypes.VirtualMachineConfigSpec{
			Annotation: constants.VCVMAnnotation,
			GuestId:    string(vimtypes.VirtualMachineGuestOsIdentifierCentosGuest),
			ManagedBy: &vimtypes.ManagedByInfo{
				ExtensionKey: vmopv1.ManagedByExtensionKey,
				Type:         vmopv1.ManagedByExtensionType,
			},
			ExtraConfig: []vimtypes.BaseOptionValue{
				&vimtypes.OptionValue{
					Key:   constants.ExtraConfigVMServiceNamespacedName,
					Value: vmCtx.VM.NamespacedName(),
				},
			},
		}

		devList, err := vcVM.Device(ctx)
		Expect(err).ToNot(HaveOccurred())

		if devs := devList.SelectByType(&vimtypes.VirtualCdrom{}); len(devs) > 0 {
			for i := range devs {
				configSpec.DeviceChange = append(configSpec.DeviceChange,
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationRemove,
						Device:    devs[i],
					},
				)
			}
		}

		if devs := devList.SelectByType(&vimtypes.VirtualEthernetCard{}); len(devs) > 0 {
			for i := range devs {
				configSpec.DeviceChange = append(configSpec.DeviceChange,
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationRemove,
						Device:    devs[i],
					},
				)
			}
		}

		// Update the vSphere VM with the VM namespace/name/managedBy
		t, err := vcVM.Reconfigure(ctx, configSpec)
		Expect(err).ToNot(HaveOccurred())
		Expect(t.Wait(ctx)).To(Succeed())

		Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

		sess = &session.Session{
			Client:       vcClient,
			K8sClient:    ctx.Client,
			Finder:       ctx.Finder,
			ClusterMoRef: ccr.Reference(),
		}
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
	})

	assertUpdate := func() {
		GinkgoHelper()

		Expect(ctxop.IsUpdate(vmCtx)).To(BeTrue())
	}

	DescribeTable("local affinity updates commit both receipts through the session", func(poweredOn, resize bool, lifecycleState string) {
		pkgcfg.SetContext(vmCtx, func(cfg *pkgcfg.Config) {
			cfg.Features.TaggingAPI = false
			cfg.Features.VMAffinityDuringExecution = true
			cfg.Features.VMHardAffinityDuringExecution = true
			cfg.Features.VMResizeCPUMemory = resize
		})
		// vcsim does not provision affinity tags or enforce policies. Pre-create
		// backend tags; this test verifies session wiring and applied receipts.
		tagManager := tags.NewManager(ctx.RestClient)
		category, err := tagManager.CreateCategory(ctx, &tags.Category{Name: vm.Namespace, Cardinality: "MULTIPLE", AssociableTypes: []string{"VirtualMachine"}})
		Expect(err).ToNot(HaveOccurred())
		for _, name := range []string{"vmoperator:app:nginx", "vmoperator:af-pds-pde-host-0d65cedea5c5987a-app:nginx"} {
			_, err := tagManager.CreateTag(ctx, &tags.Tag{Name: name, CategoryID: category})
			Expect(err).ToNot(HaveOccurred())
		}
		vm.UID = "affinity-vm"
		vm.Labels = map[string]string{"app": "nginx"}
		vm.Spec.Affinity = &vmopv1.AffinitySpec{VMAffinity: &vmopv1.VMAffinitySpec{
			PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{{TopologyKey: corev1.LabelHostname,
				LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "nginx"}}}},
		}}
		if poweredOn {
			vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
			if vmCtx.MoVM.Summary.Runtime.PowerState != vimtypes.VirtualMachinePowerStatePoweredOn {
				task, err := vcVM.PowerOn(ctx)
				Expect(err).ToNot(HaveOccurred())
				Expect(task.Wait(ctx)).To(Succeed())
			}
		} else {
			vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
			if vmCtx.MoVM.Summary.Runtime.PowerState != vimtypes.VirtualMachinePowerStatePoweredOff {
				task, err := vcVM.PowerOff(ctx)
				Expect(err).ToNot(HaveOccurred())
				Expect(task.Wait(ctx)).To(Succeed())
			}
		}
		Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
		if resize {
			Expect(vmopv1util.SetLastResizedAnnotationClassName(vm, "old-class")).To(Succeed())
			vm.Spec.ClassName = "new-class"
			resizeArgs = &session.VMResizeArgs{VMClass: &vmopv1.VirtualMachineClass{ObjectMeta: metav1.ObjectMeta{Name: "new-class"}},
				ConfigSpec: vimtypes.VirtualMachineConfigSpec{NumCPUs: vmCtx.MoVM.Config.Hardware.NumCPU + 2}}
		}
		if lifecycleState == "suspended" {
			task, err := vcVM.Suspend(ctx)
			Expect(err).ToNot(HaveOccurred())
			Expect(task.Wait(ctx)).To(Succeed())
			Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
			Expect(vmCtx.MoVM.Runtime.PowerState).To(Equal(vimtypes.VirtualMachinePowerStateSuspended))
		} else if lifecycleState == "running task" {
			vmCtx.Context = pkgctx.WithVMRecentTasks(vmCtx.Context, []vimtypes.TaskInfo{{
				State: vimtypes.TaskInfoStateRunning, DescriptionId: "VirtualMachine.reconfigure",
			}})
		} else if lifecycleState != "" {
			switch lifecycleState {
			case "admin paused":
				vmCtx.MoVM.Config.ExtraConfig = append(vmCtx.MoVM.Config.ExtraConfig,
					&vimtypes.OptionValue{Key: vmopv1.PauseVMExtraConfigKey, Value: "TRUE"})
			case "devops paused":
				metav1.SetMetaDataAnnotation(&vm.ObjectMeta, vmopv1.PauseAnnotation, "")
			}

			err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
			Expect(err == nil || errors.Is(err, session.ErrReconfigure)).To(BeTrue(), "update returned %v", err)
			Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
			// Affinity is skipped while the VM is paused.
			Expect(virtualmachine.GetVMTagsFromExtraConfig(vmCtx.MoVM.Config)).To(BeEmpty())
			policyRecord, _ := object.OptionValueList(vmCtx.MoVM.Config.ExtraConfig).GetString(virtualmachine.ExtraConfigPlacementPoliciesKey)
			Expect(policyRecord).To(BeEmpty())
			attached, err := tagManager.GetAttachedTags(ctx, vcVM.Reference())
			Expect(err).ToNot(HaveOccurred())
			Expect(attached).To(BeEmpty())

			// The pending affinity update must apply once the lifecycle guard clears.
			delete(vm.Annotations, vmopv1.PauseAnnotation)
		}
		Eventually(func(g Gomega) {
			err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
			g.Expect(err == nil || errors.Is(err, session.ErrReconfigure) || errors.Is(err, vmlifecycle.ErrBootstrapCustomize)).To(BeTrue(), "update returned %v", err)
			g.Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
			g.Expect(virtualmachine.GetVMTagsFromExtraConfig(vmCtx.MoVM.Config)).To(Equal([]string{"vmoperator:af-pds-pde-host-0d65cedea5c5987a-app:nginx", "vmoperator:app:nginx"}))
		}).Should(Succeed())
		policyRecord, ok := object.OptionValueList(vmCtx.MoVM.Config.ExtraConfig).GetString(virtualmachine.ExtraConfigPlacementPoliciesKey)
		Expect(ok).To(BeTrue())
		Expect(policyRecord).To(ContainSubstring("vmoperator:af-pds-pde-host-0d65cedea5c5987a-app:nginx"))
		var owned vspherepolv1.TagList
		Expect(ctx.Client.List(ctx, &owned, ctrlclient.InNamespace(vm.Namespace))).To(Succeed())
		Expect(owned.Items).To(BeEmpty())
		// Disabling the feature alone must not detach the recorded associations.
		pkgcfg.SetContext(vmCtx, func(cfg *pkgcfg.Config) { cfg.Features.VMHardAffinityDuringExecution = false })
		vm.Spec.Affinity = nil
		err = sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
		Expect(err == nil || errors.Is(err, session.ErrReconfigure) || errors.Is(err, vmlifecycle.ErrBootstrapCustomize)).To(BeTrue(), "update returned %v", err)
		Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
		Expect(virtualmachine.GetVMTagsFromExtraConfig(vmCtx.MoVM.Config)).To(HaveLen(2))
	},
		Entry("powered off", false, false, ""),
		Entry("powered on", true, false, ""),
		Entry("powered-off resize", false, true, ""),
		Entry("admin paused", true, false, "admin paused"),
		Entry("devops paused", true, false, "devops paused"),
		Entry("suspended", true, false, "suspended"),
		Entry("running task", true, false, "running task"),
	)

	Context("legacy affinity tag upgrade", func() {
		var (
			tagManager *tags.Manager
			legacyID   string
		)

		JustBeforeEach(func() {
			pkgcfg.SetContext(vmCtx, func(cfg *pkgcfg.Config) {
				cfg.Features.TaggingAPI = false
				cfg.Features.VMAffinityDuringExecution = true
				cfg.Features.VMHardAffinityDuringExecution = true
			})
			vm.UID = "legacy-affinity-vm"
			vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
			vm.Spec.Affinity = nil

			// vcsim does not provision affinity tags, so create and attach a
			// legacy "key:value" tag in the namespace category.
			tagManager = tags.NewManager(ctx.RestClient)
			category, err := tagManager.CreateCategory(ctx, &tags.Category{
				Name:            vm.Namespace,
				Cardinality:     "MULTIPLE",
				AssociableTypes: []string{"VirtualMachine"},
			})
			Expect(err).ToNot(HaveOccurred())
			legacyID, err = tagManager.CreateTag(ctx, &tags.Tag{
				Name:       "app:nginx",
				CategoryID: category,
			})
			Expect(err).ToNot(HaveOccurred())
			Expect(tagManager.AttachTag(ctx, legacyID, vcVM.Reference())).To(Succeed())
			vmCtx.Context = pkgctx.WithVMTags(vmCtx.Context, []string{legacyID})
		})

		update := func() {
			GinkgoHelper()

			err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
			Expect(err == nil || errors.Is(err, session.ErrReconfigure)).To(BeTrue(), "update returned %v", err)
			Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
		}

		versionOf := func() string {
			v, _ := object.OptionValueList(vmCtx.MoVM.Config.ExtraConfig).GetString(
				virtualmachine.ExtraConfigAffinityTagsVersionKey)
			return v
		}

		It("detaches the legacy tag and stamps a VM created at v1alpha5 with v2", func() {
			metav1.SetMetaDataAnnotation(&vm.ObjectMeta, pkgconst.CreatedAtSchemaVersionAnnotationKey, "v1alpha5")

			update()

			Expect(versionOf()).To(Equal(virtualmachine.AffinityTagsVersion2))
			attached, err := tagManager.GetAttachedTags(ctx, vcVM.Reference())
			Expect(err).ToNot(HaveOccurred())
			Expect(attached).To(BeEmpty())
		})

		It("leaves a VM not created at v1alpha5 untouched", func() {
			metav1.SetMetaDataAnnotation(&vm.ObjectMeta, pkgconst.CreatedAtSchemaVersionAnnotationKey, "v1alpha6")

			update()

			Expect(versionOf()).To(BeEmpty())
			attached, err := tagManager.GetAttachedTags(ctx, vcVM.Reference())
			Expect(err).ToNot(HaveOccurred())
			Expect(attached).To(HaveLen(1))
		})
	})

	Context("affinity Tag resources", func() {
		var (
			tagCreates int
			failCreate bool
			declared   []vspherepolv1.Tag
		)

		affinity := func(value string) *vmopv1.AffinitySpec {
			return &vmopv1.AffinitySpec{VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
				RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{{
					TopologyKey:   corev1.LabelHostname,
					LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": value}},
				}},
			}}
		}

		update := func() error {
			err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
			if errors.Is(err, session.ErrReconfigure) || errors.Is(err, vmlifecycle.ErrBootstrapCustomize) {
				return nil
			}
			return err
		}

		JustBeforeEach(func() {
			tagCreates, failCreate = 0, false
			pkgcfg.SetContext(vmCtx, func(cfg *pkgcfg.Config) {
				cfg.Features.TaggingAPI = true
				cfg.Features.VMAffinityDuringExecution = true
				cfg.Features.VMPlacementPolicies = true
				cfg.Features.VMHardAffinityDuringExecution = true
			})
			vm.UID = "tag-vm"
			vm.Labels = nil
			vm.Spec.Affinity = nil

			// A Tag this VM owns from an earlier affinity spec.
			prev := vm.DeepCopy()
			prev.Spec.Affinity = affinity("old")
			var err error
			declared, err = virtualmachine.DesiredAffinityTags(vmCtx, prev)
			Expect(err).ToNot(HaveOccurred())
			var objs []ctrlclient.Object
			for i := range declared {
				tag := declared[i].DeepCopy()
				Expect(controllerutil.SetOwnerReference(vm, tag, builder.NewScheme())).To(Succeed())
				objs = append(objs, tag)
			}
			sess.K8sClient = builder.NewFakeClientWithInterceptors(interceptor.Funcs{
				Create: func(ctx context.Context, c ctrlclient.WithWatch, o ctrlclient.Object, opts ...ctrlclient.CreateOption) error {
					if _, ok := o.(*vspherepolv1.Tag); ok {
						tagCreates++
						if failCreate {
							return fmt.Errorf("injected tag create failure")
						}
					}
					return c.Create(ctx, o, opts...)
				},
			}, objs...)
		})

		owned := func() int {
			var l vspherepolv1.TagList
			Expect(sess.K8sClient.List(vmCtx, &l, ctrlclient.InNamespace(vm.Namespace))).To(Succeed())
			n := 0
			for i := range l.Items {
				for _, r := range l.Items[i].OwnerReferences {
					if r.UID == vm.UID {
						n++
					}
				}
			}
			return n
		}

		It("prunes ownership when the VM has no affinity", func() {
			Expect(owned()).To(Equal(len(declared)))
			Expect(update()).To(Succeed())
			Expect(owned()).To(BeZero())
		})

		It("leaves ownership of a paused VM untouched", func() {
			metav1.SetMetaDataAnnotation(&vm.ObjectMeta, vmopv1.PauseAnnotation, "")
			Expect(update()).To(Succeed())
			Expect(owned()).To(Equal(len(declared)))
		})

		It("writes nothing to vCenter when ensuring Tags fails", func() {
			vm.Spec.Affinity = affinity("db")
			failCreate = true
			Expect(update()).To(MatchError(ContainSubstring("injected tag create failure")))
			Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
			Expect(virtualmachine.GetVMTagsFromExtraConfig(vmCtx.MoVM.Config)).To(BeEmpty())
			policyRecord, _ := object.OptionValueList(vmCtx.MoVM.Config.ExtraConfig).GetString(virtualmachine.ExtraConfigPlacementPoliciesKey)
			Expect(policyRecord).To(BeEmpty())
		})

		It("does not touch Tags when the tagging API is disabled", func() {
			pkgcfg.SetContext(vmCtx, func(cfg *pkgcfg.Config) { cfg.Features.TaggingAPI = false })
			Expect(update()).To(Succeed())
			Expect(tagCreates).To(BeZero())
			Expect(owned()).To(Equal(len(declared)))
		})
	})

	When("VM is powered off", func() {
		JustBeforeEach(func() {
			// Ensure the VM is powered off.
			switch vmCtx.MoVM.Summary.Runtime.PowerState {
			case vimtypes.VirtualMachinePowerStatePoweredOn,
				vimtypes.VirtualMachinePowerStateSuspended:
				t, err := vcVM.PowerOff(ctx)
				Expect(err).ToNot(HaveOccurred())
				Expect(t.Wait(ctx)).To(Succeed())
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
			case vimtypes.VirtualMachinePowerStatePoweredOff:
				// The VM is already powered off.
			}
			Expect(vmCtx.MoVM.Summary.Runtime.PowerState).To(Equal(vimtypes.VirtualMachinePowerStatePoweredOff))
		})

		const (
			oldDiskSizeBytes = int64(10 * 1024 * 1024 * 1024)
			newDiskSizeGi    = 20
			newDiskSizeBytes = int64(newDiskSizeGi * 1024 * 1024 * 1024)
		)

		When("the boot disk size is changed for non-ISO VMs", func() {
			JustBeforeEach(func() {
				vmDevs := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device)
				disks := vmDevs.SelectByType(&vimtypes.VirtualDisk{})
				Expect(disks).To(HaveLen(1))
				Expect(disks[0]).To(BeAssignableToTypeOf(&vimtypes.VirtualDisk{}))
				diskCapacityBytes := disks[0].(*vimtypes.VirtualDisk).CapacityInBytes
				Expect(diskCapacityBytes).To(Equal(oldDiskSizeBytes))

				q := resource.MustParse(fmt.Sprintf("%dGi", newDiskSizeGi))
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: &q,
				}
				if vm.Spec.Hardware == nil {
					vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
				}
				vm.Spec.Hardware.Cdrom = nil
			})
			It("should resize the boot disk", func() {
				// Reconfigure
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(session.ErrReconfigure))
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
				// Customize
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(vmlifecycle.ErrBootstrapCustomize))
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
				// No-op
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

				vmDevs := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device)
				disks := vmDevs.SelectByType(&vimtypes.VirtualDisk{})
				Expect(disks).To(HaveLen(1))
				Expect(disks[0]).To(BeAssignableToTypeOf(&vimtypes.VirtualDisk{}))
				diskCapacityBytes := disks[0].(*vimtypes.VirtualDisk).CapacityInBytes
				Expect(diskCapacityBytes).To(Equal(newDiskSizeBytes))
				assertUpdate()
			})
		})

		When("the boot disk size is changed and the VM stays powered off with VMResizeCPUMemory", func() {
			JustBeforeEach(func() {
				vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMResizeCPUMemory = true
				})
				resizeArgs = &session.VMResizeArgs{
					ResourcePolicy: &vmopv1.VirtualMachineSetResourcePolicy{},
				}

				q := resource.MustParse(fmt.Sprintf("%dGi", newDiskSizeGi))
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: &q,
				}
				if vm.Spec.Hardware == nil {
					vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
				}
				vm.Spec.Hardware.Cdrom = nil
			})

			It("should resize the boot disk", func() {
				err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
				Expect(err == nil || errors.Is(err, session.ErrReconfigure)).To(BeTrue())
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

				vmDevs := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device)
				disks := vmDevs.SelectByType(&vimtypes.VirtualDisk{})
				Expect(disks).To(HaveLen(1))
				Expect(disks[0].(*vimtypes.VirtualDisk).CapacityInBytes).To(Equal(newDiskSizeBytes))
			})
		})

		When("the boot disk size is set on a direct boot VM with no disks", func() {
			JustBeforeEach(func() {
				vmCtx.MoVM.Config.DirectBootInfo = &vimtypes.VirtualMachineDirectBootInfo{}
				vmCtx.MoVM.Config.Hardware.Device = object.VirtualDeviceList(
					vmCtx.MoVM.Config.Hardware.Device).Select(
					func(d vimtypes.BaseVirtualDevice) bool {
						_, isDisk := d.(*vimtypes.VirtualDisk)
						return !isDisk
					})

				q := resource.MustParse(fmt.Sprintf("%dGi", newDiskSizeGi))
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: &q,
				}
				if vm.Spec.Hardware == nil {
					vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
				}
				vm.Spec.Hardware.Cdrom = nil
			})

			It("should skip the boot disk capacity and continue to power on", func() {
				// There is no reconfigure since the resize is skipped, so the next
				// step is customize.
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(vmlifecycle.ErrBootstrapCustomize))
			})
		})

		When("the boot disk size is set on a direct boot VM with no disks that stays powered off with VMResizeCPUMemory", func() {
			JustBeforeEach(func() {
				vmCtx.MoVM.Config.DirectBootInfo = &vimtypes.VirtualMachineDirectBootInfo{}
				vmCtx.MoVM.Config.Hardware.Device = object.VirtualDeviceList(
					vmCtx.MoVM.Config.Hardware.Device).Select(
					func(d vimtypes.BaseVirtualDevice) bool {
						_, isDisk := d.(*vimtypes.VirtualDisk)
						return !isDisk
					})

				vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMResizeCPUMemory = true
				})
				resizeArgs = &session.VMResizeArgs{
					ResourcePolicy: &vmopv1.VirtualMachineSetResourcePolicy{},
				}

				q := resource.MustParse(fmt.Sprintf("%dGi", newDiskSizeGi))
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: &q,
				}
				if vm.Spec.Hardware == nil {
					vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
				}
				vm.Spec.Hardware.Cdrom = nil
			})

			It("should skip the boot disk capacity", func() {
				err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
				Expect(err == nil || errors.Is(err, session.ErrReconfigure)).To(BeTrue(), "unexpected error: %v", err)
			})
		})

		When("the boot disk size is set on a direct boot VM with a data disk", func() {
			JustBeforeEach(func() {
				vmCtx.MoVM.Config.DirectBootInfo = &vimtypes.VirtualMachineDirectBootInfo{}

				q := resource.MustParse(fmt.Sprintf("%dGi", newDiskSizeGi))
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: &q,
				}
				if vm.Spec.Hardware == nil {
					vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
				}
				vm.Spec.Hardware.Cdrom = nil
			})

			It("should not resize the data disk", func() {
				// There is no reconfigure since the resize is skipped.
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(vmlifecycle.ErrBootstrapCustomize))
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

				disks := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device).SelectByType(&vimtypes.VirtualDisk{})
				Expect(disks).To(HaveLen(1))
				Expect(disks[0].(*vimtypes.VirtualDisk).CapacityInBytes).To(Equal(oldDiskSizeBytes))
			})
		})

		When("the boot disk size is set on a blob image VM whose direct boot info is not returned by vCenter", func() {
			JustBeforeEach(func() {
				Expect(vmCtx.MoVM.Config.DirectBootInfo).To(BeNil())

				cvmi := &vmopv1.ClusterVirtualMachineImage{
					ObjectMeta: metav1.ObjectMeta{Name: "blob-image"},
				}
				Expect(sess.K8sClient.Create(ctx, cvmi)).To(Succeed())
				cvmi.Status.Type = "BLOB"
				Expect(sess.K8sClient.Status().Update(ctx, cvmi)).To(Succeed())
				vm.Spec.Image = &vmopv1.VirtualMachineImageRef{
					Kind: "ClusterVirtualMachineImage",
					Name: cvmi.Name,
				}

				q := resource.MustParse(fmt.Sprintf("%dGi", newDiskSizeGi))
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: &q,
				}
				if vm.Spec.Hardware == nil {
					vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
				}
				vm.Spec.Hardware.Cdrom = nil
			})

			It("should not resize the data disk", func() {
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(vmlifecycle.ErrBootstrapCustomize))
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

				disks := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device).SelectByType(&vimtypes.VirtualDisk{})
				Expect(disks).To(HaveLen(1))
				Expect(disks[0].(*vimtypes.VirtualDisk).CapacityInBytes).To(Equal(oldDiskSizeBytes))
			})
		})

		When("the boot disk size is changed and the boot disk has a PVC", func() {
			JustBeforeEach(func() {
				devs := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device)
				disk := devs.SelectByType(&vimtypes.VirtualDisk{})[0].(*vimtypes.VirtualDisk)
				controller := devs.FindByKey(disk.ControllerKey).(vimtypes.BaseVirtualController)

				vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
					{
						Name:                "boot",
						ControllerType:      vmopv1.VirtualControllerTypeSCSI,
						ControllerBusNumber: ptr.To(controller.GetVirtualController().BusNumber),
						UnitNumber:          disk.UnitNumber,
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: "boot-pvc",
								},
							},
						},
					},
				}

				q := resource.MustParse(fmt.Sprintf("%dGi", newDiskSizeGi))
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: &q,
				}
				if vm.Spec.Hardware == nil {
					vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
				}
				vm.Spec.Hardware.Cdrom = nil
			})

			It("should ignore the boot disk capacity", func() {
				// There is no reconfigure since the resize is skipped. The PVC
				// is not attached since there is no volume controller here.
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(ContainSubstring("persistent volumes is pending")))
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

				devs := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device)
				disks := devs.SelectByType(&vimtypes.VirtualDisk{})
				Expect(disks).To(HaveLen(1))
				Expect(disks[0].(*vimtypes.VirtualDisk).CapacityInBytes).To(Equal(oldDiskSizeBytes))
			})
		})

		When("the boot disk size is changed and the boot disk is a linked clone", func() {
			JustBeforeEach(func() {
				devs := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device)
				disk := devs.SelectByType(&vimtypes.VirtualDisk{})[0].(*vimtypes.VirtualDisk)
				backing, ok := disk.Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo)
				Expect(ok).To(BeTrue())
				backing.Parent = &vimtypes.VirtualDiskFlatVer2BackingInfo{}

				q := resource.MustParse(fmt.Sprintf("%dGi", newDiskSizeGi))
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: &q,
				}
				if vm.Spec.Hardware == nil {
					vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
				}
				vm.Spec.Hardware.Cdrom = nil
			})

			It("should skip the boot disk capacity", func() {
				// There is no reconfigure since the resize is skipped, so the next
				// step is customize.
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(vmlifecycle.ErrBootstrapCustomize))
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

				devs := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device)
				disks := devs.SelectByType(&vimtypes.VirtualDisk{})
				Expect(disks).To(HaveLen(1))
				Expect(disks[0].(*vimtypes.VirtualDisk).CapacityInBytes).To(Equal(oldDiskSizeBytes))
			})
		})

		When("the boot disk size is changed and the boot disk has a snapshot", func() {
			JustBeforeEach(func() {
				devs := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device)
				disk := devs.SelectByType(&vimtypes.VirtualDisk{})[0].(*vimtypes.VirtualDisk)

				vmCtx.MoVM.LayoutEx = &vimtypes.VirtualMachineFileLayoutEx{
					Snapshot: []vimtypes.VirtualMachineFileLayoutExSnapshotLayout{
						{Disk: []vimtypes.VirtualMachineFileLayoutExDiskLayout{{Key: disk.Key}}},
					},
				}

				q := resource.MustParse(fmt.Sprintf("%dGi", newDiskSizeGi))
				vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
					BootDiskCapacity: &q,
				}
				if vm.Spec.Hardware == nil {
					vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
				}
				vm.Spec.Hardware.Cdrom = nil
			})

			It("should skip the boot disk capacity", func() {
				// There is no reconfigure since the resize is skipped, so the next
				// step is customize.
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(vmlifecycle.ErrBootstrapCustomize))
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

				devs := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device)
				disks := devs.SelectByType(&vimtypes.VirtualDisk{})
				Expect(disks).To(HaveLen(1))
				Expect(disks[0].(*vimtypes.VirtualDisk).CapacityInBytes).To(Equal(oldDiskSizeBytes))
			})
		})

		When("there are no NICs", func() {
			BeforeEach(func() {
				vm.Spec.Network.Interfaces = nil
			})
			It("should customize the VM", func() {
				// Customize
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(vmlifecycle.ErrBootstrapCustomize))
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
				// No-op
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
				assertUpdate()
			})
		})

		When("there is a single NIC", func() {
			BeforeEach(func() {
				vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{
						Name: "eth0",
						Network: &common.PartialObjectRef{
							Name: "VM Network",
						},
					},
				}
			})
			When("with networking disabled", func() {
				BeforeEach(func() {
					vm.Spec.Network.Disabled = true
				})
				It("should customize VM", func() {
					// Customize
					Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(vmlifecycle.ErrBootstrapCustomize))
					Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
					// No-op
					Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
					Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
					assertUpdate()
				})
			})
		})

		When("VM.Spec.GuestID is changed", func() {

			When("the guest ID value is invalid", func() {

				BeforeEach(func() {
					vm.Spec.GuestID = "invalid-guest-id"
				})

				It("should return an error and set the VM's Guest ID condition false", func() {
					errMsg := "reconfigure VM task failed"
					err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring(errMsg))
					c := conditions.Get(vm, vmopv1.GuestIDReconfiguredCondition)
					Expect(c).ToNot(BeNil())
					expectedCondition := conditions.FalseCondition(
						vmopv1.GuestIDReconfiguredCondition,
						"Invalid",
						"The specified guest ID value is not supported: invalid-guest-id",
					)
					Expect(*c).To(conditions.MatchCondition(*expectedCondition))
					assertUpdate()
				})
			})

			When("the guest ID value is valid", func() {

				BeforeEach(func() {
					vm.Spec.GuestID = "vmwarePhoton64Guest"
				})

				It("should update the VM with the specified guest ID", func() {
					// Reconfigure
					Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(session.ErrReconfigure))
					Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
					// Customize
					Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(vmlifecycle.ErrBootstrapCustomize))
					Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
					// No-op
					Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
					Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
					Expect(vmCtx.MoVM.Config.GuestId).To(Equal("vmwarePhoton64Guest"))
					assertUpdate()
				})
			})

			When("the guest ID spec is removed", func() {

				BeforeEach(func() {
					vm.Spec.GuestID = ""
				})

				It("should clear the VM guest ID condition if previously set", func() {
					vm.Status.Conditions = []metav1.Condition{
						{
							Type:   vmopv1.GuestIDReconfiguredCondition,
							Status: metav1.ConditionFalse,
						},
					}

					// Customize
					Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(vmlifecycle.ErrBootstrapCustomize))
					Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
					// No-op
					Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
					Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

					Expect(conditions.Get(vm, vmopv1.GuestIDReconfiguredCondition)).To(BeNil())
					assertUpdate()
				})
			})
		})

		When("VM has CD-ROM", func() {

			const (
				vmiName     = "vmi-iso"
				vmiKind     = "VirtualMachineImage"
				vmiFileName = "dummy.iso"
			)

			BeforeEach(func() {
				vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
					Cdrom: []vmopv1.VirtualMachineCdromSpec{
						{
							Name: "cdrom1",
							Image: vmopv1.VirtualMachineImageRef{
								Name: vmiName,
								Kind: vmiKind,
							},
							AllowGuestControl: ptr.To(true),
							Connected:         ptr.To(true),
						},
					},
				}

				testConfig.WithContentLibrary = true
			})

			JustBeforeEach(func() {
				// Add required objects to get CD-ROM backing file name.
				objs := builder.DummyImageAndItemObjectsForCdromBacking(
					vmiName,
					vmCtx.VM.Namespace,
					vmiKind,
					vmiFileName,
					ctx.ContentLibraryIsoItemID,
					true,
					true,
					resource.MustParse("100Mi"),
					true,
					true,
					"ISO")
				for _, obj := range objs {
					Expect(ctx.Client.Create(ctx, obj)).To(Succeed())
				}
			})

			It("should reconfigure the VM with the expected CD-ROM device", func() {
				// Reconfigure
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(session.ErrReconfigure))
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
				// No-op
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

				cdromDeviceList := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device).SelectByType(&vimtypes.VirtualCdrom{})
				Expect(cdromDeviceList).To(HaveLen(1))
				cdrom := cdromDeviceList[0].(*vimtypes.VirtualCdrom)
				Expect(cdrom.Connectable.StartConnected).To(BeTrue())
				Expect(cdrom.Connectable.Connected).To(BeFalse())
				Expect(cdrom.Connectable.AllowGuestControl).To(BeTrue())
				Expect(cdrom.ControllerKey).ToNot(BeZero())
				Expect(cdrom.UnitNumber).ToNot(BeNil())
				Expect(cdrom.Backing).To(BeAssignableToTypeOf(&vimtypes.VirtualCdromIsoBackingInfo{}))
				backing := cdrom.Backing.(*vimtypes.VirtualCdromIsoBackingInfo)
				Expect(backing.FileName).To(Equal(vmiFileName))
				assertUpdate()
			})

			When("the boot disk size is changed for VM with CD-ROM", func() {

				JustBeforeEach(func() {
					vmDevs := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device)
					disks := vmDevs.SelectByType(&vimtypes.VirtualDisk{})
					Expect(disks).To(HaveLen(1))
					Expect(disks[0]).To(BeAssignableToTypeOf(&vimtypes.VirtualDisk{}))
					diskCapacityBytes := disks[0].(*vimtypes.VirtualDisk).CapacityInBytes
					Expect(diskCapacityBytes).To(Equal(oldDiskSizeBytes))

					q := resource.MustParse(fmt.Sprintf("%dGi", newDiskSizeGi))
					vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
						BootDiskCapacity: &q,
					}
				})

				It("should reconfigure the VM without resizing the boot disk", func() {
					// Reconfigure
					Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(session.ErrReconfigure))
					Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
					// No-op
					Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
					Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

					vmDevs := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device)
					disks := vmDevs.SelectByType(&vimtypes.VirtualDisk{})
					Expect(disks).To(HaveLen(1))
					Expect(disks[0]).To(BeAssignableToTypeOf(&vimtypes.VirtualDisk{}))
					diskCapacityBytes := disks[0].(*vimtypes.VirtualDisk).CapacityInBytes
					Expect(diskCapacityBytes).To(Equal(oldDiskSizeBytes))
					// VM is powered on.
					assertUpdate()
				})
			})
		})

		Context("vSphere Policies", func() {

			var (
				policyTag1ID string
				policyTag2ID string
				policyTag3ID string

				tagMgr *tags.Manager
			)

			JustBeforeEach(func() {
				var err error

				tagMgr = tags.NewManager(ctx.RestClient)

				// Create a category for the policy tags
				categoryID, err := tagMgr.CreateCategory(ctx, &tags.Category{
					Name:            "my-policy-category",
					Description:     "Category for policy tags",
					AssociableTypes: []string{"VirtualMachine"},
				})
				Expect(err).ToNot(HaveOccurred())

				policyTag1ID, err = tagMgr.CreateTag(ctx, &tags.Tag{
					Name:       "my-policy-tag-1",
					CategoryID: categoryID,
				})
				Expect(err).ToNot(HaveOccurred())

				policyTag2ID, err = tagMgr.CreateTag(ctx, &tags.Tag{
					Name:       "my-policy-tag-2",
					CategoryID: categoryID,
				})
				Expect(err).ToNot(HaveOccurred())

				policyTag3ID, err = tagMgr.CreateTag(ctx, &tags.Tag{
					Name:       "my-policy-tag-3",
					CategoryID: categoryID,
				})
				Expect(err).ToNot(HaveOccurred())
			})

			When("Capability is enabled", func() {
				JustBeforeEach(func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VSpherePolicies = true
					})
				})

				It("should add policy tags to VM ExtraConfig during update", func() {
					By("Setting up VM UID for proper PolicyEvaluation naming", func() {
						vm.UID = "test-vm-update-policy-uid"
					})

					By("Creating a PolicyEvaluation object with policy results", func() {
						policyEval := &vspherepolv1.PolicyEvaluation{
							ObjectMeta: metav1.ObjectMeta{
								Namespace:  vm.Namespace,
								Name:       "vm-" + vm.Name,
								Generation: 1,
								OwnerReferences: []metav1.OwnerReference{
									{
										APIVersion:         vmopv1.GroupVersion.String(),
										Kind:               "VirtualMachine",
										Name:               vm.Name,
										UID:                vm.UID,
										Controller:         ptr.To(true),
										BlockOwnerDeletion: ptr.To(true),
									},
								},
							},
							Spec: vspherepolv1.PolicyEvaluationSpec{
								Workload: &vspherepolv1.PolicyEvaluationWorkloadSpec{
									Guest: &vspherepolv1.PolicyEvaluationGuestSpec{
										GuestID:     string(vimtypes.VirtualMachineGuestOsIdentifierCentosGuest),
										GuestFamily: vspherepolv1.GuestFamilyTypeLinux,
									},
								},
							},
							Status: vspherepolv1.PolicyEvaluationStatus{
								ObservedGeneration: 1,
								Policies: []vspherepolv1.PolicyEvaluationResult{
									{
										Name: "test-update-active-policy",
										Kind: "ComputePolicy",
										Tags: []string{policyTag1ID, policyTag2ID},
									},
								},
								Conditions: []metav1.Condition{
									*conditions.TrueCondition(vspherepolv1.ReadyConditionType),
								},
							},
						}

						// Create the PolicyEvaluation in the fake Kubernetes client
						Expect(ctx.Client.Create(ctx, policyEval)).To(Succeed())
					})

					By("Updating the VM", func() {
						// Update the VM
						err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
						Expect(errors.Is(err, vsphere.ErrReconfigure)).To(BeTrue())
					})

					By("Verifying policy tags were added to ExtraConfig", func() {
						// Refresh VM properties
						Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

						Expect(vmCtx.MoVM.Config).ToNot(BeNil())
						Expect(vmCtx.MoVM.Config.ExtraConfig).ToNot(BeNil())

						ecMap := pkgutil.OptionValues(vmCtx.MoVM.Config.ExtraConfig).StringMap()

						// Verify active tags are present
						Expect(ecMap).To(HaveKey(vmconfpolicy.ExtraConfigPolicyTagsKey))
						activeTags := ecMap[vmconfpolicy.ExtraConfigPolicyTagsKey]
						Expect(activeTags).To(ContainSubstring(policyTag1ID))
						Expect(activeTags).To(ContainSubstring(policyTag2ID))
					})

					assertUpdate()
				})

				It("should update policy tags when PolicyEvaluation changes", func() {
					By("Setting up VM UID and initial policy", func() {
						vm.UID = "test-vm-policy-change-uid"

						// Create initial PolicyEvaluation
						policyEval := &vspherepolv1.PolicyEvaluation{
							ObjectMeta: metav1.ObjectMeta{
								Namespace:  vm.Namespace,
								Name:       "vm-" + vm.Name,
								Generation: 1,
								OwnerReferences: []metav1.OwnerReference{
									{
										APIVersion:         vmopv1.GroupVersion.String(),
										Kind:               "VirtualMachine",
										Name:               vm.Name,
										UID:                vm.UID,
										Controller:         ptr.To(true),
										BlockOwnerDeletion: ptr.To(true),
									},
								},
							},
							Spec: vspherepolv1.PolicyEvaluationSpec{
								Workload: &vspherepolv1.PolicyEvaluationWorkloadSpec{
									Guest: &vspherepolv1.PolicyEvaluationGuestSpec{
										GuestID:     string(vimtypes.VirtualMachineGuestOsIdentifierCentosGuest),
										GuestFamily: vspherepolv1.GuestFamilyTypeLinux,
									},
								},
							},
							Status: vspherepolv1.PolicyEvaluationStatus{
								ObservedGeneration: 1,
								Policies: []vspherepolv1.PolicyEvaluationResult{
									{
										Name: "initial-policy",
										Kind: "ComputePolicy",
										Tags: []string{policyTag1ID},
									},
								},
								Conditions: []metav1.Condition{
									*conditions.TrueCondition(vspherepolv1.ReadyConditionType),
								},
							},
						}

						Expect(ctx.Client.Create(ctx, policyEval)).To(Succeed())
					})

					By("Performing initial VM update", func() {
						// Update the VM
						err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
						Expect(errors.Is(err, vsphere.ErrReconfigure)).To(BeTrue())

						Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

						ecMap := pkgutil.OptionValues(vmCtx.MoVM.Config.ExtraConfig).StringMap()
						Expect(ecMap[vmconfpolicy.ExtraConfigPolicyTagsKey]).To(ContainSubstring(policyTag1ID))
					})

					By("Updating the PolicyEvaluation with new tags", func() {
						// Get the existing PolicyEvaluation
						policyEval := &vspherepolv1.PolicyEvaluation{}
						Expect(ctx.Client.Get(ctx, ctrlclient.ObjectKey{
							Namespace: vm.Namespace,
							Name:      "vm-" + vm.Name,
						}, policyEval)).To(Succeed())

						// Update with new tags
						policyEval.Generation = 2
						Expect(ctx.Client.Update(ctx, policyEval)).To(Succeed())

						policyEval.Status.ObservedGeneration = 2
						policyEval.Status.Policies = []vspherepolv1.PolicyEvaluationResult{
							{
								Name: "updated-policy",
								Kind: "ComputePolicy",
								Tags: []string{policyTag2ID, policyTag3ID},
							},
						}
						Expect(ctx.Client.Status().Update(ctx, policyEval)).To(Succeed())
					})

					By("Updating the VM again", func() {
						// Update the VM
						err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
						Expect(errors.Is(err, vsphere.ErrReconfigure)).To(BeTrue())
					})

					By("Verifying policy tags were updated", func() {
						Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

						ecMap := pkgutil.OptionValues(vmCtx.MoVM.Config.ExtraConfig).StringMap()

						// Verify updated active tags
						Expect(ecMap).To(HaveKey(vmconfpolicy.ExtraConfigPolicyTagsKey))
						activeTags := ecMap[vmconfpolicy.ExtraConfigPolicyTagsKey]
						Expect(activeTags).To(ContainSubstring(policyTag2ID))
						Expect(activeTags).To(ContainSubstring(policyTag3ID))
						Expect(activeTags).ToNot(ContainSubstring(policyTag1ID))
					})

					assertUpdate()
				})
			})

			When("Capability is disabled", func() {
				JustBeforeEach(func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VSpherePolicies = false
					})
				})

				It("should not add policy tags to VM ExtraConfig during update", func() {
					By("Setting up VM UID", func() {
						vm.UID = "test-vm-no-policy-uid"
					})

					By("Creating a PolicyEvaluation object (which should be ignored)", func() {
						policyEval := &vspherepolv1.PolicyEvaluation{
							ObjectMeta: metav1.ObjectMeta{
								Namespace:  vm.Namespace,
								Name:       "vm-" + vm.Name,
								Generation: 1,
								OwnerReferences: []metav1.OwnerReference{
									{
										APIVersion:         vmopv1.GroupVersion.String(),
										Kind:               "VirtualMachine",
										Name:               vm.Name,
										UID:                vm.UID,
										Controller:         ptr.To(true),
										BlockOwnerDeletion: ptr.To(true),
									},
								},
							},
							Spec: vspherepolv1.PolicyEvaluationSpec{
								Workload: &vspherepolv1.PolicyEvaluationWorkloadSpec{
									Guest: &vspherepolv1.PolicyEvaluationGuestSpec{
										GuestID:     string(vimtypes.VirtualMachineGuestOsIdentifierCentosGuest),
										GuestFamily: vspherepolv1.GuestFamilyTypeLinux,
									},
								},
							},
							Status: vspherepolv1.PolicyEvaluationStatus{
								ObservedGeneration: 1,
								Policies: []vspherepolv1.PolicyEvaluationResult{
									{
										Name: "ignored-policy",
										Kind: "ComputePolicy",
										Tags: []string{policyTag1ID, policyTag2ID},
									},
								},
							},
						}

						// Create the PolicyEvaluation in the fake Kubernetes client
						Expect(ctx.Client.Create(ctx, policyEval)).To(Succeed())
					})

					By("Updating the VM", func() {
						// Update the VM
						Expect(errors.Is(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs), vsphere.ErrBootstrapCustomize)).To(BeTrue())
					})

					By("Verifying no policy tags were added to ExtraConfig", func() {
						// Refresh VM properties
						Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())

						if vmCtx.MoVM.Config != nil && vmCtx.MoVM.Config.ExtraConfig != nil {
							ecMap := pkgutil.OptionValues(vmCtx.MoVM.Config.ExtraConfig).StringMap()

							// Verify no active tags are present
							Expect(ecMap).ToNot(HaveKey(vmconfpolicy.ExtraConfigPolicyTagsKey))
						}
					})

					assertUpdate()
				})

				It("should update VM successfully without policy reconciliation", func() {
					By("Updating the VM without any PolicyEvaluation", func() {
						// First update
						Expect(errors.Is(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs), vsphere.ErrBootstrapCustomize)).To(BeTrue())

						// Second update
						Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
						Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
					})

					By("Verifying no policy tags throughout updates", func() {
						if vmCtx.MoVM.Config != nil && vmCtx.MoVM.Config.ExtraConfig != nil {
							ecMap := pkgutil.OptionValues(vmCtx.MoVM.Config.ExtraConfig).StringMap()

							// Ensure no policy-related keys exist
							Expect(ecMap).ToNot(HaveKey(vmconfpolicy.ExtraConfigPolicyTagsKey))
						}
					})

					assertUpdate()
				})
			})
		})

		Context("Virtual Controllers", func() {
			BeforeEach(func() {
				vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
			})

			When("Capability is enabled", func() {

				JustBeforeEach(func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMSharedDisks = true
					})
				})

				It("should not edit virtual controllers to VM during update when VM is powered on", func() {
					By("Set existing nvme controller", func() {
						vm.Spec.Hardware.NVMEControllers = []vmopv1.NVMEControllerSpec{
							{
								BusNumber:   1,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
							},
						}

						err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
						Expect(errors.Is(err, vsphere.ErrReconfigure)).To(BeTrue())
						// Refresh VM properties
						Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
					})

					By("Update NVME controller's sharingMode", func() {
						vm.Spec.Hardware.NVMEControllers = []vmopv1.NVMEControllerSpec{
							{
								BusNumber:   1,
								SharingMode: vmopv1.VirtualControllerSharingModePhysical, // Changed to physical.
							},
						}
					})

					By("Setting VM power state to On", func() {
						vmCtx.MoVM.Runtime.PowerState = vimtypes.VirtualMachinePowerStatePoweredOn
					})

					By("Updating the VM", func() {
						// Update the VM
						Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
					})

					By("Verifying NVME controller was not updated", func() {
						Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
						devList := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device).SelectByType(&vimtypes.VirtualNVMEController{})
						Expect(devList).To(HaveLen(1))
						nvmeController := devList[0].(*vimtypes.VirtualNVMEController)

						Expect(nvmeController.SharedBus).To(Equal(string(vimtypes.VirtualNVMEControllerSharingNoSharing)))
					})
				})

				It("should add virtual controllers to VM during update when VM is powered on", func() {
					By("Setting VM power state to On", func() {
						vmCtx.MoVM.Runtime.PowerState = vimtypes.VirtualMachinePowerStatePoweredOn
					})

					By("Specifying virtual controllers in the VM spec", func() {
						vm.Spec.Hardware.SATAControllers = []vmopv1.SATAControllerSpec{
							{
								BusNumber: 1,
							},
						}
					})

					By("Updating the VM", func() {
						// Update the VM
						err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
						Expect(errors.Is(err, vsphere.ErrReconfigure)).To(BeTrue())
					})

					By("Verifying SATA controller was added", func() {
						// Refresh VM properties
						Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
						// Collect all the existing controller device keys.
						devList := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device).SelectByType(&vimtypes.VirtualAHCIController{})
						Expect(devList).To(HaveLen(1))
						assertUpdate()
					})
				})

				It("should add virtual controllers to VM during update if VM is powered off", func() {
					By("Setting up VM power state to Off", func() {
						vmCtx.MoVM.Runtime.PowerState = vimtypes.VirtualMachinePowerStatePoweredOff
					})

					By("Specifying virtual controllers in the VM spec", func() {
						vm.Spec.Hardware.IDEControllers = []vmopv1.IDEControllerSpec{
							{
								BusNumber: 1,
							},
						}
						vm.Spec.Hardware.NVMEControllers = []vmopv1.NVMEControllerSpec{
							{
								BusNumber:   1,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
							},
						}
						vm.Spec.Hardware.SATAControllers = []vmopv1.SATAControllerSpec{
							{
								BusNumber: 1,
							},
						}
						vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   1,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
								Type:        vmopv1.SCSIControllerTypeLsiLogic,
							},
						}
					})

					By("Updating the VM", func() {
						// Update the VM
						err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
						Expect(errors.Is(err, vsphere.ErrReconfigure)).To(BeTrue())
					})

					By("Verifying virtual controllers were added", func() {
						// Refresh VM properties
						Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
						// Collect all the existing controller device keys.
						ideControllers := []vimtypes.VirtualIDEController{}
						nvmeControllers := []vimtypes.VirtualNVMEController{}
						sataControllers := []vimtypes.VirtualAHCIController{}
						scsiControllers := []vimtypes.BaseVirtualSCSIController{}
						for _, d := range vmCtx.MoVM.Config.Hardware.Device {
							switch d := d.(type) {
							case *vimtypes.VirtualIDEController:
								ideControllers = append(ideControllers, *d)
							case *vimtypes.VirtualNVMEController:
								nvmeControllers = append(nvmeControllers, *d)
							case *vimtypes.VirtualAHCIController:
								sataControllers = append(sataControllers, *d)
							case vimtypes.BaseVirtualSCSIController:
								scsiControllers = append(scsiControllers, d)
							}
						}

						Expect(ideControllers).To(HaveLen(1))
						Expect(ideControllers[0].BusNumber).To(Equal(int32(1)))
						Expect(nvmeControllers).To(HaveLen(1))
						Expect(nvmeControllers[0].BusNumber).To(Equal(int32(1)))
						Expect(sataControllers).To(HaveLen(1))
						Expect(sataControllers[0].BusNumber).To(Equal(int32(1)))
						Expect(scsiControllers).To(HaveLen(1))
						Expect(scsiControllers[0].GetVirtualSCSIController().BusNumber).To(Equal(int32(1)))
						_, ok := scsiControllers[0].(*vimtypes.VirtualLsiLogicController)
						Expect(ok).To(BeTrue())
					})

					assertUpdate()
				})
			})

			When("Capability is disabled", func() {

				JustBeforeEach(func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMSharedDisks = false
					})
				})

				It("should not add virtual controllers to VM during update even if VM is powered off", func() {
					By("Setting up VM power state to Off", func() {
						vmCtx.MoVM.Runtime.PowerState = vimtypes.VirtualMachinePowerStatePoweredOff
					})

					By("Specifying virtual controllers in the VM spec", func() {
						vm.Spec.Hardware.SATAControllers = []vmopv1.SATAControllerSpec{
							{
								BusNumber: 1,
							},
						}
					})

					By("Updating the VM", func() {
						// Update the VM
						Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(MatchError(vmlifecycle.ErrBootstrapCustomize))
						Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
						// No-op
						Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
					})

					By("Verifying SATA controller was not added", func() {
						Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
						// Collect all the existing controller device keys.
						devList := object.VirtualDeviceList(vmCtx.MoVM.Config.Hardware.Device).SelectByType(&vimtypes.VirtualAHCIController{})
						Expect(devList).To(BeEmpty())
					})

					assertUpdate()
				})
			})
		})

		Context("Volume Reconciliation", func() {
			BeforeEach(func() {
				// Set the desired power state to on so IsOffToOn() returns true
				vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
			})

			When("VM has a PVC with no status entry", func() {
				BeforeEach(func() {
					vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name: "my-pvc",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "my-pvc",
									},
								},
							},
						},
					}
					vm.Status.Volumes = nil
				})
				It("should return an error about pending volume (not found)", func() {
					err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring(`notFound="my-pvc"`))
				})
			})

			When("VM has a PVC that is not attached", func() {
				BeforeEach(func() {
					vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name: "my-pvc",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "my-pvc",
									},
								},
							},
						},
					}
					vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
						{
							Name:     "my-pvc",
							Attached: false,
							Type:     vmopv1.VolumeTypeManaged,
						},
					}
				})
				It("should return an error about pending volume (not attached)", func() {
					err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring(`notAttached="my-pvc"`))
				})
			})

			When("VM has a PVC that is attached", func() {
				BeforeEach(func() {
					vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name: "my-pvc",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "my-pvc",
									},
								},
							},
						},
					}
					vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
						{
							Name:     "my-pvc",
							Attached: true,
							Type:     vmopv1.VolumeTypeManaged,
						},
					}
				})
				It("should proceed without error from volume reconciliation", func() {
					// The error returned will be from bootstrap customize, not volumes
					err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
					Expect(err).To(Or(BeNil(), MatchError(vmlifecycle.ErrBootstrapCustomize)))
				})
			})

			When("VM has a classic volume being registered as a PVC (unattached but with matching target ID)", func() {
				BeforeEach(func() {
					// Spec has a PVC with target ID (controller type, bus number, unit number)
					vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name:                "classic-disk-as-pvc",
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To[int32](0),
							UnitNumber:          ptr.To[int32](1),
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "classic-disk-as-pvc",
									},
								},
							},
						},
					}
					// Status has the volume as a classic type (not yet attached as PVC)
					// but with matching target ID, indicating it's being registered
					vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
						{
							Name:                "classic-disk-as-pvc",
							Attached:            false,
							Type:                vmopv1.VolumeTypeClassic,
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To[int32](0),
							UnitNumber:          ptr.To[int32](1),
						},
					}
				})
				It("should allow power on even though the PVC is not attached", func() {
					// The error returned will be from bootstrap customize, not volumes
					// This is the key behavior change from the commit
					err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
					Expect(err).To(Or(BeNil(), MatchError(vmlifecycle.ErrBootstrapCustomize)))
				})
			})

			When("VM has a classic volume with datastore reference (unattached, different target IDs)", func() {
				BeforeEach(func() {
					// Spec has a PVC with target ID
					vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name:                "classic-disk-as-pvc",
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To[int32](0),
							UnitNumber:          ptr.To[int32](1),
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "classic-disk-as-pvc",
									},
								},
							},
						},
					}
					// Status has the volume as a classic type but with DIFFERENT target ID
					// This should NOT allow power on
					vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
						{
							Name:                "classic-disk-as-pvc",
							Attached:            false,
							Type:                vmopv1.VolumeTypeClassic,
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To[int32](0),
							UnitNumber:          ptr.To[int32](2), // Different unit number
						},
					}
				})
				It("should return an error about pending volume (not attached)", func() {
					err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring(`notAttached="classic-disk-as-pvc"`))
				})
			})

			When("VM has a PVC without target ID in spec and classic volume in status", func() {
				BeforeEach(func() {
					// Spec has a PVC without target ID
					vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name: "classic-disk-as-pvc",
							// No ControllerType, ControllerBusNumber, or UnitNumber
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "classic-disk-as-pvc",
									},
								},
							},
						},
					}
					// Status has the volume as a classic type with target ID
					vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
						{
							Name:                "classic-disk-as-pvc",
							Attached:            false,
							Type:                vmopv1.VolumeTypeClassic,
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To[int32](0),
							UnitNumber:          ptr.To[int32](1),
						},
					}
				})
				It("should return an error because spec has no target ID", func() {
					// Without target ID in spec, it cannot match the classic volume
					err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring(`notAttached="classic-disk-as-pvc"`))
				})
			})

			When("VM has multiple PVCs with mixed attachment states", func() {
				BeforeEach(func() {
					vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name:                "classic-disk-as-pvc",
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To[int32](0),
							UnitNumber:          ptr.To[int32](1),
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "classic-disk-as-pvc",
									},
								},
							},
						},
						{
							Name: "regular-pvc",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "regular-pvc",
									},
								},
							},
						},
					}
					vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
						{
							Name:                "classic-disk-as-pvc",
							Attached:            false,
							Type:                vmopv1.VolumeTypeClassic,
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To[int32](0),
							UnitNumber:          ptr.To[int32](1),
						},
						{
							Name:     "regular-pvc",
							Attached: true,
							Type:     vmopv1.VolumeTypeManaged,
						},
					}
				})
				It("should allow power on when classic volume matches and regular PVC is attached", func() {
					// The classic disk is allowed because it matches target ID
					// The regular PVC is attached
					err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
					Expect(err).To(Or(BeNil(), MatchError(vmlifecycle.ErrBootstrapCustomize)))
				})
			})

			When("VM has multiple PVCs with one unattached regular PVC", func() {
				BeforeEach(func() {
					vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name:                "classic-disk-as-pvc",
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To[int32](0),
							UnitNumber:          ptr.To[int32](1),
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "classic-disk-as-pvc",
									},
								},
							},
						},
						{
							Name: "regular-pvc",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "regular-pvc",
									},
								},
							},
						},
					}
					vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
						{
							Name:                "classic-disk-as-pvc",
							Attached:            false,
							Type:                vmopv1.VolumeTypeClassic,
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To[int32](0),
							UnitNumber:          ptr.To[int32](1),
						},
						{
							Name:     "regular-pvc",
							Attached: false, // Not attached
							Type:     vmopv1.VolumeTypeManaged,
						},
					}
				})
				It("should return an error for the unattached regular PVC", func() {
					err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring(`notAttached="regular-pvc"`))
				})
			})
		})
	})

	When("CPU/memory resize via VMResizeCPUMemory with VMServiceClasslessVM enabled", func() {

		var wantNumCPUs int32

		JustBeforeEach(func() {
			// Ensure the vcsim VM is powered off so the reconfigure is accepted.
			switch vmCtx.MoVM.Summary.Runtime.PowerState {
			case vimtypes.VirtualMachinePowerStatePoweredOn,
				vimtypes.VirtualMachinePowerStateSuspended:
				t, err := vcVM.PowerOff(ctx)
				Expect(err).ToNot(HaveOccurred())
				Expect(t.Wait(ctx)).To(Succeed())
				Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
			case vimtypes.VirtualMachinePowerStatePoweredOff:
				// The VM is already powered off.
			}
			Expect(vmCtx.MoVM.Summary.Runtime.PowerState).To(
				Equal(vimtypes.VirtualMachinePowerStatePoweredOff))

			// Spec.PowerState must be Off so that isOffToOn=false and
			// useResizeArgs=true, routing through resizeVMWhenPoweredStateOff.
			vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff

			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMResizeCPUMemory = true
				config.Features.VMServiceClasslessVM = true
			})

			// Mirror the controller's per-reconcile context setup: register the
			// vmconfig reconcilers that UpdateVirtualMachine depends on when
			// VMServiceClasslessVM is enabled.
			vmCtx.Context = vmconfig.WithContext(vmCtx.Context)
			vmCtx.Context = vmconfig.Register(vmCtx.Context, vmconfextraconfig.New())

			// Request 2 more CPUs than the live VM currently has.
			wantNumCPUs = vmCtx.MoVM.Config.Hardware.NumCPU + 2

			// Trigger ResizeNeeded by setting a different class name from the annotation.
			Expect(vmopv1util.SetLastResizedAnnotationClassName(vm, "old-class")).To(Succeed())
			vm.Spec.ClassName = "new-class"

			resizeArgs = &session.VMResizeArgs{
				VMClass: &vmopv1.VirtualMachineClass{
					ObjectMeta: metav1.ObjectMeta{Name: "new-class"},
				},
				// Simulate class-derived desired spec: only CPU count changes.
				ConfigSpec: vimtypes.VirtualMachineConfigSpec{
					NumCPUs: wantNumCPUs,
				},
			}
		})

		Context("when spec.cpu is nil (no backfill)", func() {

			BeforeEach(func() {
				vm.Spec.CPU = nil
			})

			It("applies the class CPU count", func() {
				err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
				Expect(err == nil || errors.Is(err, vsphere.ErrReconfigure)).To(BeTrue())

				By("verifying the live VM has the new CPU count", func() {
					Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
					Expect(vmCtx.MoVM.Config.Hardware.NumCPU).To(Equal(wantNumCPUs))
				})
			})
		})

		Context("when spec.cpu is backfilled to the current live value", func() {

			JustBeforeEach(func() {
				// Simulate backfill: spec.cpu matches the live CPU count.
				// SyncClassSizeAndAllocationToSpec (called from resizeVMWhenPoweredStateOff
				// else-branch) overwrites this with the class CPU count so that
				// OverwriteSpecComputeConfig applies the class intent.
				vm.Spec.CPU = ptr.To(vmCtx.MoVM.Config.Hardware.NumCPU)
			})

			It("class CPU count wins over the backfilled spec value", func() {
				err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
				Expect(err == nil || errors.Is(err, vsphere.ErrReconfigure)).To(BeTrue())

				By("verifying the live VM has the class CPU count (not the backfilled value)", func() {
					Expect(vcVM.Properties(ctx, vcVM.Reference(), vmProps, &vmCtx.MoVM)).To(Succeed())
					Expect(vmCtx.MoVM.Config.Hardware.NumCPU).To(Equal(wantNumCPUs))
				})
			})
		})
	})

	When("VM's resource police changes", func() {
		var (
			dummyRP    *vmopv1.VirtualMachineSetResourcePolicy
			cmProvider clustermodules.Provider
		)

		BeforeEach(func() {
			dummyRP = builder.DummyVirtualMachineSetResourcePolicy()
			resizeArgs = &session.VMResizeArgs{}
			updateArgs = &session.VMUpdateArgs{}
			resizeArgs.ResourcePolicy = dummyRP
			updateArgs.ResourcePolicy = dummyRP
		})

		JustBeforeEach(func() {
			cmProvider = clustermodules.NewProvider(sess.Client.RestClient())
		})

		AfterEach(func() {
			dummyRP = nil
			cmProvider = nil
		})

		verifyClusterModuleAdd := func() {
			Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
			Expect(vmCtx.VM.Annotations[pkgconst.ClusterModuleUUIDAnnotationKey]).To(
				Equal(dummyRP.Status.ClusterModules[0].ModuleUuid))
			added, err := cmProvider.IsMoRefModuleMember(vmCtx, dummyRP.Status.ClusterModules[0].ModuleUuid, vmCtx.MoVM.Self)
			Expect(err).ToNot(HaveOccurred())
			Expect(added).To(BeTrue())
		}

		It("should updates its cluster module membership accordingly", func() {
			Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())

			By("set up vm's vsphere-cluster-module-group annotation", func() {
				metav1.SetMetaDataAnnotation(&vmCtx.VM.ObjectMeta,
					pkgconst.ClusterModuleNameAnnotationKey,
					builder.DummyClusterModule)
			})

			By("bypass annotation check and return cluster module not found error", func() {
				err := sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(ContainSubstring(fmt.Sprintf(
					" %q not found in VirtualMachineSetResourcePolicy", builder.DummyClusterModule))))
			})

			By("simulate vsphere-cluster-module-group-uuid is unchanged", func() {
				dummyRP.Status.ClusterModules = []vmopv1.VSphereClusterModuleStatus{
					{
						GroupName:   builder.DummyClusterModule,
						ClusterMoID: sess.ClusterMoRef.Value,
						ModuleUuid:  uuid.NewString(),
					},
				}
				metav1.SetMetaDataAnnotation(&vmCtx.VM.ObjectMeta,
					pkgconst.ClusterModuleUUIDAnnotationKey,
					dummyRP.Status.ClusterModules[0].ModuleUuid)
			})

			By("exit early without adding the vm to the cluster module", func() {
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
			})

			By("simulate vsphere-cluster-module-group-uuid annotation differing only by letter case", func() {
				metav1.SetMetaDataAnnotation(&vmCtx.VM.ObjectMeta,
					pkgconst.ClusterModuleUUIDAnnotationKey,
					strings.ToUpper(dummyRP.Status.ClusterModules[0].ModuleUuid))
			})

			By("still exit early since the module uuid is the same modulo case", func() {
				Expect(sess.UpdateVirtualMachine(vmCtx, vcVM, getUpdateArgs, getResizeArgs)).To(Succeed())
			})

			By("set up a dummy cluster module and update VirtualMachineSetResourcePolicy status", func() {
				cmID, err := cmProvider.CreateModule(vmCtx, sess.ClusterMoRef)
				Expect(err).NotTo(HaveOccurred())
				Expect(cmID).ToNot(BeEmpty())
				exist, err := cmProvider.DoesModuleExist(vmCtx, cmID, sess.ClusterMoRef)
				Expect(err).ToNot(HaveOccurred())
				Expect(exist).To(BeTrue())
				dummyRP.Status.ClusterModules[0].ModuleUuid = cmID
				delete(vmCtx.VM.ObjectMeta.Annotations, pkgconst.ClusterModuleUUIDAnnotationKey)
			})

			By("add vm to the cluster module and add vsphere-cluster-module-group-uuid annotation to vm", verifyClusterModuleAdd)

			By("simulate cluster module changes", func() {
				Expect(cmProvider.DeleteModule(ctx, dummyRP.Status.ClusterModules[0].ModuleUuid)).To(Succeed())
				exist, err := cmProvider.DoesModuleExist(vmCtx, dummyRP.Status.ClusterModules[0].ModuleUuid, sess.ClusterMoRef)
				Expect(err).ToNot(HaveOccurred())
				Expect(exist).To(BeFalse())

				newID, err := cmProvider.CreateModule(ctx, sess.ClusterMoRef)
				Expect(err).NotTo(HaveOccurred())
				Expect(newID).ToNot(BeEmpty())
				dummyRP.Status.ClusterModules[0].ModuleUuid = newID
			})

			By("add vm to the cluster module and add vsphere-cluster-module-group-uuid annotation to vm", verifyClusterModuleAdd)
		})

	})
})

var _ = Describe("UpdateVMGuestIDReconfiguredCondition", func() {

	var (
		vmCtx      pkgctx.VirtualMachineContext
		vmopVM     vmopv1.VirtualMachine
		configSpec vimtypes.VirtualMachineConfigSpec
		taskInfo   *vimtypes.TaskInfo
	)

	BeforeEach(func() {
		// Init VM with the condition set to verify it's actually deleted.
		vmopVM = vmopv1.VirtualMachine{
			Status: vmopv1.VirtualMachineStatus{
				Conditions: []metav1.Condition{
					{
						Type:   vmopv1.GuestIDReconfiguredCondition,
						Status: metav1.ConditionFalse,
					},
				},
			},
		}
		vmCtx = pkgctx.VirtualMachineContext{
			VM: &vmopVM,
		}
		configSpec = vimtypes.VirtualMachineConfigSpec{}
		taskInfo = &vimtypes.TaskInfo{}
	})

	JustBeforeEach(func() {
		session.UpdateVMGuestIDReconfiguredCondition(vmCtx.VM, configSpec, taskInfo)
	})

	Context("ConfigSpec doesn't have a guest ID", func() {

		BeforeEach(func() {
			configSpec.GuestId = ""
		})

		It("should delete the existing VM's guest ID condition", func() {
			Expect(conditions.Get(&vmopVM, vmopv1.GuestIDReconfiguredCondition)).To(BeNil())
		})
	})

	Context("ConfigSpec has a guest ID", func() {

		BeforeEach(func() {
			configSpec.GuestId = "test-guest-id-value"
		})

		When("TaskInfo is nil", func() {

			BeforeEach(func() {
				taskInfo = nil
			})

			It("should delete the VM's guest ID condition", func() {
				Expect(conditions.Get(&vmopVM, vmopv1.GuestIDReconfiguredCondition)).To(BeNil())
			})
		})

		When("TaskInfo.Error is nil", func() {

			BeforeEach(func() {
				taskInfo.Error = nil
			})

			It("should delete the VM's guest ID condition", func() {
				Expect(conditions.Get(&vmopVM, vmopv1.GuestIDReconfiguredCondition)).To(BeNil())
			})
		})

		When("TaskInfo.Error.Fault is not an InvalidPropertyFault", func() {

			BeforeEach(func() {
				taskInfo.Error = &vimtypes.LocalizedMethodFault{
					Fault: &vimtypes.InvalidName{
						Name: "some-invalid-name",
					},
				}
			})

			It("should delete the VM's guest ID condition", func() {
				Expect(conditions.Get(&vmopVM, vmopv1.GuestIDReconfiguredCondition)).To(BeNil())
			})
		})

		When("TaskInfo.Error contains an invalid property error NOT about guestID", func() {

			BeforeEach(func() {
				taskInfo.Error = &vimtypes.LocalizedMethodFault{
					Fault: &vimtypes.InvalidArgument{
						InvalidProperty: "config.version",
					},
				}
			})

			It("should delete the VM's guest ID condition", func() {
				Expect(conditions.Get(&vmopVM, vmopv1.GuestIDReconfiguredCondition)).To(BeNil())
			})
		})

		When("TaskInfo.Error contains an invalid property error of guestID", func() {

			BeforeEach(func() {
				taskInfo.Error = &vimtypes.LocalizedMethodFault{
					Fault: &vimtypes.InvalidArgument{
						InvalidProperty: "configSpec.guestId",
					},
				}
			})

			It("should set the VM's guest ID condition to false with the invalid value in the reason", func() {
				c := conditions.Get(&vmopVM, vmopv1.GuestIDReconfiguredCondition)
				Expect(c).NotTo(BeNil())
				Expect(c.Status).To(Equal(metav1.ConditionFalse))
				Expect(c.Reason).To(Equal("Invalid"))
				Expect(c.Message).To(Equal("The specified guest ID value is not supported: test-guest-id-value"))
			})
		})
	})
})
