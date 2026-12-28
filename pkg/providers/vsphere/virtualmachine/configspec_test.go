// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine_test

import (
	"context"
	"encoding/json"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/google/uuid"
	"github.com/vmware/govmomi/object"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/storage"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("CreateConfigSpec", func() {
	const (
		vmName      = "dummy-vm"
		fakeGuestID = "fake-guest-id"
	)

	var (
		vm              *vmopv1.VirtualMachine
		vmCtx           pkgctx.VirtualMachineContext
		vmClassSpec     vmopv1.VirtualMachineClassSpec
		vmImageStatus   vmopv1.VirtualMachineImageStatus
		configSpec      vimtypes.VirtualMachineConfigSpec
		classConfigSpec vimtypes.VirtualMachineConfigSpec
		pvcVolume       = vmopv1.VirtualMachineVolume{
			Name: "vmware",
			VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
				PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
					PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: "my-pvc",
					},
				},
			},
		}
	)

	BeforeEach(func() {
		vmClass := builder.DummyVirtualMachineClass("my-class")
		vmClassSpec = vmClass.Spec
		vmImageStatus = vmopv1.VirtualMachineImageStatus{Firmware: "efi"}

		vm = builder.DummyVirtualMachine()
		vm.Name = vmName
		vm.Spec.InstanceUUID = uuid.NewString()
		vm.Spec.BiosUUID = uuid.NewString()
		// Explicitly set these in the tests.
		vm.Spec.Volumes = nil
		vm.Spec.MinHardwareVersion = 0

		vmCtx = pkgctx.VirtualMachineContext{
			Context: pkgcfg.NewContext(),
			Logger:  suite.GetLogger().WithValues("vmName", vm.GetName()),
			VM:      vm,
		}
	})

	JustBeforeEach(func() {
		configSpec = virtualmachine.CreateConfigSpec(
			vmCtx,
			classConfigSpec,
			vmClassSpec,
			vmImageStatus)
		Expect(configSpec).ToNot(BeNil())
	})

	Context("No VM Class ConfigSpec", func() {
		BeforeEach(func() {
			classConfigSpec = vimtypes.VirtualMachineConfigSpec{}
		})

		When("the class names shares defaults", func() {
			BeforeEach(func() {
				vmClassSpec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
					CPU: &vmopv1.VirtualMachineClassSharesPolicy{
						Level: &vmopv1.EnumPolicy{Default: ptr.To(string(vmopv1.SharesLevelHigh))},
					},
					Memory: &vmopv1.VirtualMachineClassSharesPolicy{
						Level: &vmopv1.EnumPolicy{Default: ptr.To(string(vmopv1.SharesLevelCustom))},
						Value: &vmopv1.SharesValueRange{Default: ptr.To[int32](5000)},
					},
				}
			})

			It("uses them in place of Normal", func() {
				Expect(configSpec.CpuAllocation.Shares).To(Equal(
					&vimtypes.SharesInfo{Level: vimtypes.SharesLevelHigh}))
				Expect(configSpec.MemoryAllocation.Shares).To(Equal(
					&vimtypes.SharesInfo{Level: vimtypes.SharesLevelCustom, Shares: 5000}))
			})
		})

		When("the class names a Custom default with no count", func() {
			BeforeEach(func() {
				vmClassSpec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
					CPU: &vmopv1.VirtualMachineClassSharesPolicy{
						Level: &vmopv1.EnumPolicy{Default: ptr.To(string(vmopv1.SharesLevelCustom))},
					},
				}
			})

			It("keeps Normal", func() {
				Expect(configSpec.CpuAllocation.Shares.Level).To(Equal(vimtypes.SharesLevelNormal))
			})
		})

		When("Basic ConfigSpec assertions", func() {
			It("returns expected config spec", func() {
				Expect(configSpec).ToNot(BeNil())

				Expect(configSpec.Name).To(Equal(vmName))
				Expect(configSpec.Version).To(BeEmpty())
				Expect(configSpec.Annotation).ToNot(BeEmpty())
				Expect(configSpec.NumCPUs).To(BeEquivalentTo(vmClassSpec.CPU.Default.Value()))
				Expect(configSpec.MemoryMB).To(BeEquivalentTo(4 * 1024))
				Expect(configSpec.CpuAllocation.Shares).ToNot(BeNil())
				Expect(configSpec.CpuAllocation.Shares.Level).To(Equal(vimtypes.SharesLevelNormal))
				Expect(configSpec.CpuAllocation.Limit).To(HaveValue(BeEquivalentTo(2000)))
				Expect(configSpec.CpuAllocation.Reservation).To(HaveValue(BeEquivalentTo(1000)))
				Expect(configSpec.MemoryAllocation.Shares).ToNot(BeNil())
				Expect(configSpec.MemoryAllocation.Shares.Level).To(Equal(vimtypes.SharesLevelNormal))
				Expect(configSpec.MemoryAllocation.Limit).To(HaveValue(BeEquivalentTo(4096)))
				Expect(configSpec.MemoryAllocation.Reservation).To(HaveValue(BeEquivalentTo(2048)))
				Expect(configSpec.Firmware).To(Equal(vmImageStatus.Firmware))
			})

			Context("VM Class has no requests/limits (best effort)", func() {
				BeforeEach(func() {
					vmClassSpec.Resources.Requests = vmopv1.VirtualMachineClassResourcePolicy{}
					vmClassSpec.Resources.Limits = vmopv1.VirtualMachineClassResourcePolicy{}
				})

				It("returns expected config spec", func() {
					Expect(configSpec.CpuAllocation.Shares).ToNot(BeNil())
					Expect(configSpec.CpuAllocation.Shares.Level).To(Equal(vimtypes.SharesLevelNormal))
					Expect(configSpec.CpuAllocation.Limit).To(HaveValue(BeEquivalentTo(-1)))
					Expect(configSpec.CpuAllocation.Reservation).To(HaveValue(BeZero()))
					Expect(configSpec.MemoryAllocation.Shares).ToNot(BeNil())
					Expect(configSpec.MemoryAllocation.Shares.Level).To(Equal(vimtypes.SharesLevelNormal))
					Expect(configSpec.MemoryAllocation.Limit).To(HaveValue(BeEquivalentTo(-1)))
					Expect(configSpec.MemoryAllocation.Reservation).To(HaveValue(BeZero()))
				})
			})

			Context("VM Class has limits with no default", func() {
				BeforeEach(func() {
					vmClassSpec.Resources.Limits = vmopv1.VirtualMachineClassResourcePolicy{
						CPUFrequency: &vmopv1.CPUFrequencyRange{},
						Memory:       &vmopv1.ResourceQuantityRange{},
					}
				})

				It("returns unlimited limits", func() {
					Expect(configSpec.CpuAllocation.Limit).To(HaveValue(BeEquivalentTo(-1)))
					Expect(configSpec.CpuAllocation.Reservation).To(HaveValue(BeEquivalentTo(1000)))
					Expect(configSpec.MemoryAllocation.Limit).To(HaveValue(BeEquivalentTo(-1)))
					Expect(configSpec.MemoryAllocation.Reservation).To(HaveValue(BeEquivalentTo(2048)))
				})
			})

			Context("VM Class has request but no limits", func() {
				BeforeEach(func() {
					vmClassSpec.Resources.Limits = vmopv1.VirtualMachineClassResourcePolicy{}
				})

				It("returns expected config spec", func() {
					Expect(configSpec.CpuAllocation.Shares).ToNot(BeNil())
					Expect(configSpec.CpuAllocation.Shares.Level).To(Equal(vimtypes.SharesLevelNormal))
					Expect(configSpec.CpuAllocation.Limit).To(HaveValue(BeEquivalentTo(-1)))
					Expect(configSpec.CpuAllocation.Reservation).To(HaveValue(BeEquivalentTo(1000)))
					Expect(configSpec.MemoryAllocation.Shares).ToNot(BeNil())
					Expect(configSpec.MemoryAllocation.Shares.Level).To(Equal(vimtypes.SharesLevelNormal))
					Expect(configSpec.MemoryAllocation.Limit).To(HaveValue(BeEquivalentTo(-1)))
					Expect(configSpec.MemoryAllocation.Reservation).To(HaveValue(BeEquivalentTo(2048)))
				})
			})
		})

		When("ExtensionCompatConstraint capability is disabled", func() {
			It("does not set the extension compatibility constraint", func() {
				Expect(configSpec.ExtensionCompatibilityConstraint).To(BeNil())
			})

			When("the incoming ConfigSpec already has a constraint set", func() {
				BeforeEach(func() {
					classConfigSpec.ExtensionCompatibilityConstraint = &vimtypes.VirtualMachineExtensionCompatibilityConstraintSet{
						Constraint: []vimtypes.VirtualMachineExtensionCompatibilityConstraint{
							{
								ConstraintName: "stale-invariant",
								ConstraintType: string(vimtypes.VirtualMachineExtensionCompatibilityConstraintTypePOOL),
								ConstraintKind: string(vimtypes.VirtualMachineExtensionCompatibilityConstraintKindINVARIANT),
							},
						},
					}
				})

				It("wipes out the existing extension compatibility constraint", func() {
					Expect(configSpec.ExtensionCompatibilityConstraint).To(BeNil())
				})
			})
		})

		When("ExtensionCompatConstraint capability is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.ExtensionCompatConstraint = true
				})
			})

			It("embeds the 6 INVARIANT extension compatibility constraints", func() {
				Expect(configSpec.ExtensionCompatibilityConstraint).ToNot(BeNil())

				constraints := configSpec.ExtensionCompatibilityConstraint.Constraint
				Expect(constraints).To(HaveLen(6))

				byType := map[string]vimtypes.VirtualMachineExtensionCompatibilityConstraint{}
				for _, c := range constraints {
					Expect(c.ConstraintKind).To(Equal(string(vimtypes.VirtualMachineExtensionCompatibilityConstraintKindINVARIANT)))
					byType[c.ConstraintType] = c
				}

				Expect(byType).To(HaveKeyWithValue(
					string(vimtypes.VirtualMachineExtensionCompatibilityConstraintTypeSERVICE),
					HaveField("ConstraintName", "svc-invariant")))
				Expect(byType).To(HaveKeyWithValue(
					string(vimtypes.VirtualMachineExtensionCompatibilityConstraintTypeFOLDER),
					HaveField("ConstraintName", "folder-invariant")))
				Expect(byType).To(HaveKeyWithValue(
					string(vimtypes.VirtualMachineExtensionCompatibilityConstraintTypePOOL),
					HaveField("ConstraintName", "pool-invariant")))
				Expect(byType).To(HaveKeyWithValue(
					string(vimtypes.VirtualMachineExtensionCompatibilityConstraintTypeVM_STORAGE_POLICY),
					HaveField("ConstraintName", "vm-policy-invariant")))
				Expect(byType).To(HaveKeyWithValue(
					string(vimtypes.VirtualMachineExtensionCompatibilityConstraintTypeDISK_STORAGE_POLICY),
					HaveField("ConstraintName", "disk-policy-invariant")))
				Expect(byType).To(HaveKeyWithValue(
					string(vimtypes.VirtualMachineExtensionCompatibilityConstraintTypeDEVICE),
					HaveField("ConstraintName", "device-invariant")))
			})
		})

		When("VM has no bios or instance uuid", func() {
			BeforeEach(func() {
				vm.Spec.InstanceUUID = ""
				vm.Spec.BiosUUID = ""
			})

			It("config spec has empty uuids", func() {
				Expect(configSpec.Uuid).To(BeEmpty())
				Expect(configSpec.InstanceUuid).To(BeEmpty())
			})
		})

		When("VM has bios and instance uuid", func() {
			It("config spec has expected uuids", func() {
				Expect(configSpec.Uuid).ToNot(BeEmpty())
				Expect(configSpec.Uuid).To(Equal(vm.Spec.BiosUUID))
				Expect(configSpec.InstanceUuid).To(Equal(vm.Spec.InstanceUUID))
			})
		})

		When("VM has min version", func() {
			BeforeEach(func() {
				vmImageStatus = vmopv1.VirtualMachineImageStatus{}
				vm.Spec.MinHardwareVersion = int32(vimtypes.VMX10)
			})

			It("config spec has expected version", func() {
				Expect(configSpec.Version).To(Equal(vimtypes.VMX10.String()))
			})
		})

		When("VM has PVCs", func() {
			BeforeEach(func() {
				vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{pvcVolume}
				vm.Spec.MinHardwareVersion = int32(vimtypes.VMX10)
			})

			It("config spec has expected version for PVCs", func() {
				Expect(configSpec.Version).To(Equal(vimtypes.VMX15.String()))
			})
		})

		When("VM spec has guestID set", func() {
			BeforeEach(func() {
				vm.Spec.GuestID = fakeGuestID
			})

			It("config spec has the expected guestID set", func() {
				Expect(configSpec.GuestId).To(Equal(fakeGuestID))
			})
		})
	})

	Context("VM Class ConfigSpec", func() {
		BeforeEach(func() {
			classConfigSpec = vimtypes.VirtualMachineConfigSpec{
				Name:       "dont-use-this-dummy-VM",
				Annotation: "test-annotation",
				CpuAllocation: &vimtypes.ResourceAllocationInfo{
					Reservation: ptr.To[int64](42),
				},
				MemoryAllocation: &vimtypes.ResourceAllocationInfo{
					Reservation: ptr.To[int64](42),
				},
				DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualE1000{
							VirtualEthernetCard: vimtypes.VirtualEthernetCard{
								VirtualDevice: vimtypes.VirtualDevice{
									Key: 4000,
								},
							},
						},
					},
				},
				Firmware: "bios",
			}
		})

		It("Returns expected config spec", func() {
			Expect(configSpec.Name).To(Equal(vmName))
			Expect(configSpec.Version).To(BeEmpty())
			Expect(configSpec.Annotation).To(Equal("test-annotation"))
			Expect(configSpec.NumCPUs).To(BeEquivalentTo(vmClassSpec.CPU.Default.Value()))
			Expect(configSpec.MemoryMB).To(BeEquivalentTo(4 * 1024))
			Expect(configSpec.CpuAllocation).ToNot(BeNil())
			Expect(configSpec.CpuAllocation.Shares).ToNot(BeNil())
			Expect(configSpec.CpuAllocation.Shares.Level).To(Equal(vimtypes.SharesLevelNormal))
			Expect(configSpec.CpuAllocation.Reservation).To(HaveValue(BeEquivalentTo(1000)))
			Expect(configSpec.CpuAllocation.Limit).To(HaveValue(BeEquivalentTo(2000)))
			Expect(configSpec.MemoryAllocation).ToNot(BeNil())
			Expect(configSpec.MemoryAllocation.Shares).ToNot(BeNil())
			Expect(configSpec.MemoryAllocation.Shares.Level).To(Equal(vimtypes.SharesLevelNormal))
			Expect(configSpec.MemoryAllocation.Reservation).To(HaveValue(BeEquivalentTo(2048)))
			Expect(configSpec.MemoryAllocation.Limit).To(HaveValue(BeEquivalentTo(4096)))
			Expect(configSpec.Firmware).To(Equal(vmImageStatus.Firmware))
			Expect(configSpec.DeviceChange).To(HaveLen(1))
			dSpec := configSpec.DeviceChange[0].GetVirtualDeviceConfigSpec()
			_, ok := dSpec.Device.(*vimtypes.VirtualE1000)
			Expect(ok).To(BeTrue())
		})

		When("Image firmware is empty", func() {
			BeforeEach(func() {
				vmImageStatus = vmopv1.VirtualMachineImageStatus{}
			})

			It("config spec has the firmware from the class", func() {
				Expect(configSpec.Firmware).ToNot(Equal(vmImageStatus.Firmware))
				Expect(configSpec.Firmware).To(Equal(classConfigSpec.Firmware))
			})
		})

		When("VM has a valid firmware set in boot options", func() {
			BeforeEach(func() {
				vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
					Firmware: vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI,
				}
			})

			It("config spec has firmware from VM boot options", func() {
				Expect(configSpec.Firmware).To(Equal(string(vm.Spec.BootOptions.Firmware)))
			})
		})

		When("VM has an invalid firmware set in boot options", func() {
			BeforeEach(func() {
				vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
					Firmware: "foo",
				}
			})

			It("config spec doesn't have the invalid value", func() {
				Expect(configSpec.Firmware).ToNot(Equal(string(vm.Spec.BootOptions.Firmware)))
			})
		})

		When("VM Image hardware version is set", func() {
			BeforeEach(func() {
				vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{pvcVolume}
				vmImageStatus.HardwareVersion = ptr.To(int32(vimtypes.VMX21))
			})

			It("config spec has expected version", func() {
				Expect(configSpec.Version).To(Equal(vimtypes.VMX21.String()))
			})
		})

		When("VM Class config spec has devices", func() {

			Context("VM Class has vGPU", func() {
				BeforeEach(func() {
					classConfigSpec.DeviceChange = append(classConfigSpec.DeviceChange,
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
					)
				})

				It("config spec has expected version", func() {
					Expect(configSpec.Version).To(Equal(vimtypes.VMX17.String()))
				})

				Context("VM MinHardwareVersion is greatest", func() {
					BeforeEach(func() {
						vm.Spec.MinHardwareVersion = int32(vimtypes.MaxValidHardwareVersion)
					})

					It("config spec has expected version", func() {
						Expect(configSpec.Version).To(Equal(vimtypes.MaxValidHardwareVersion.String()))
					})
				})
			})

			Context("VM Class has DDPIO", func() {
				BeforeEach(func() {
					classConfigSpec.DeviceChange = append(classConfigSpec.DeviceChange,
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
					)
				})

				It("config spec has expected version", func() {
					Expect(configSpec.Version).To(Equal("vmx-17"))
				})

				Context("VM MinHardwareVersion is greatest", func() {
					BeforeEach(func() {
						vm.Spec.MinHardwareVersion = int32(vimtypes.MaxValidHardwareVersion)
					})

					It("config spec has expected version", func() {
						Expect(configSpec.Version).To(Equal(vimtypes.MaxValidHardwareVersion.String()))
					})
				})
			})
		})

		When("VM Class config spec specifies version", func() {
			BeforeEach(func() {
				classConfigSpec.Version = vimtypes.MaxValidHardwareVersion.String()
			})

			It("config spec has expected version", func() {
				Expect(configSpec.Version).To(Equal(vimtypes.MaxValidHardwareVersion.String()))
			})

			When("VM and/or VM Image have version set", func() {
				Context("VM and VM Image are less than class", func() {
					BeforeEach(func() {
						vm.Spec.MinHardwareVersion = int32(vimtypes.MaxValidHardwareVersion - 2)
						vmImageStatus.HardwareVersion = ptr.To(int32(vimtypes.MaxValidHardwareVersion - 1))
					})

					It("config spec has expected version", func() {
						Expect(configSpec.Version).To(Equal(vimtypes.MaxValidHardwareVersion.String()))
					})
				})

				Context("VM MinHardwareVersion is greatest", func() {
					BeforeEach(func() {
						vm.Spec.MinHardwareVersion = int32(vimtypes.MaxValidHardwareVersion)
						vmImageStatus.HardwareVersion = ptr.To(int32(vimtypes.MaxValidHardwareVersion - 1))
					})

					It("config spec has expected version", func() {
						Expect(configSpec.Version).To(Equal(vimtypes.MaxValidHardwareVersion.String()))
					})
				})

				Context("VM Image HardwareVersion is greatest", func() {
					BeforeEach(func() {
						vm.Spec.MinHardwareVersion = int32(vimtypes.MaxValidHardwareVersion - 3)
						vmImageStatus.HardwareVersion = ptr.To(int32(vimtypes.MaxValidHardwareVersion - 1))
					})

					It("config spec has expected version", func() {
						// When the ConfigSpec.Version is set the image is ignored so it won't
						// be the expected value.
						Expect(configSpec.Version).To(Equal(vimtypes.MaxValidHardwareVersion.String()))
					})
				})
			})
		})

		When("VM Class hardware.version has a default instead of a ConfigSpec version", func() {
			BeforeEach(func() {
				classConfigSpec.Version = ""
				vmClassSpec.Hardware.Version = &vmopv1.IntRange{
					Default: ptr.To(int32(vimtypes.MaxValidHardwareVersion - 2)),
				}
				// The class's ConfigSpec is derived from the class spec, which
				// renders the hardware version default into it.
				derived, err := virtualmachine.ClassConfigSpecFromClassSpec(context.Background(), &vmClassSpec)
				Expect(err).ToNot(HaveOccurred())
				classConfigSpec.Version = derived.Version
			})

			It("config spec has the class default version", func() {
				Expect(configSpec.Version).To(Equal((vimtypes.MaxValidHardwareVersion - 2).String()))
			})

			Context("VM MinHardwareVersion is greater", func() {
				BeforeEach(func() {
					vm.Spec.MinHardwareVersion = int32(vimtypes.MaxValidHardwareVersion)
				})

				It("config spec has the VM version", func() {
					Expect(configSpec.Version).To(Equal(vimtypes.MaxValidHardwareVersion.String()))
				})
			})

			Context("VM Image HardwareVersion is greater", func() {
				BeforeEach(func() {
					vmImageStatus.HardwareVersion = ptr.To(int32(vimtypes.MaxValidHardwareVersion))
				})

				It("config spec ignores the image, as it does for a ConfigSpec version", func() {
					Expect(configSpec.Version).To(Equal((vimtypes.MaxValidHardwareVersion - 2).String()))
				})
			})

			Context("hardware.version is set without a default", func() {
				BeforeEach(func() {
					vmClassSpec.Hardware.Version = &vmopv1.IntRange{}
					classConfigSpec.Version = ""
					vm.Spec.MinHardwareVersion = int32(vimtypes.MaxValidHardwareVersion - 1)
				})

				It("config spec has the VM version", func() {
					Expect(configSpec.Version).To(Equal((vimtypes.MaxValidHardwareVersion - 1).String()))
				})
			})
		})

		When("VM spec has guestID set", func() {
			BeforeEach(func() {
				vm.Spec.GuestID = fakeGuestID
			})

			It("config spec has the expected guestID set", func() {
				Expect(configSpec.GuestId).To(Equal(fakeGuestID))
			})
		})

		When("only raw ConfigSpec supplies a reserved profile", func() {
			BeforeEach(func() {
				vmClassSpec.ReservedProfileName = nil
				classConfigSpec.ExtraConfig = []vimtypes.BaseOptionValue{
					&vimtypes.OptionValue{Key: constants.ExtraConfigReservedProfileID, Value: "legacy-raw-profile"},
				}
			})

			It("preserves the legacy reservation", func() {
				profileID, ok := object.OptionValueList(configSpec.ExtraConfig).Get(constants.ExtraConfigReservedProfileID)
				Expect(ok).To(BeTrue())
				Expect(profileID).To(Equal("legacy-raw-profile"))
			})
		})

		When("VM Class has reserved profile ID", func() {
			BeforeEach(func() {
				vmClassSpec.ReservedProfileName = vmopv1.FixedClassProfile("my-profile-id")
			})
			Specify("configSpec should have the expected ExtraConfig value", func() {
				profileID, ok := object.OptionValueList(configSpec.ExtraConfig).Get(
					constants.ExtraConfigReservedProfileID)
				Expect(ok).To(BeTrue())
				Expect(profileID).To(BeAssignableToTypeOf(""))
				Expect(profileID).To(Equal(*vmClassSpec.ReservedProfileName.Default))

				namespacedName, _ := object.OptionValueList(
					configSpec.ExtraConfig).GetString(
					constants.ExtraConfigVMServiceNamespacedName)
				Expect(namespacedName).To(Equal(vm.NamespacedName()))
			})
		})

		When("VM Class allows reserved profiles but its default is no profile", func() {
			BeforeEach(func() {
				allowed := []string{"", "only-profile"}
				vmClassSpec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To(""), Allowed: &allowed}
			})
			It("does not supply an allowed profile that is not the default", func() {
				_, ok := object.OptionValueList(configSpec.ExtraConfig).Get(
					constants.ExtraConfigReservedProfileID)
				Expect(ok).To(BeFalse())
			})
		})

		When("VM Class allows one reserved profile without a default", func() {
			BeforeEach(func() {
				allowed := []string{"only-profile"}
				vmClassSpec.ReservedProfileName = &vmopv1.EnumPolicy{Allowed: &allowed}
			})
			It("does not supply the allowed profile", func() {
				_, ok := object.OptionValueList(configSpec.ExtraConfig).Get(
					constants.ExtraConfigReservedProfileID)
				Expect(ok).To(BeFalse())
			})
		})

		When("VM Class has reservations", func() {
			BeforeEach(func() {
				vmClassSpec.Resources.Requests = vmopv1.VirtualMachineClassResourcePolicy{}
				vmClassSpec.Resources.Limits = vmopv1.VirtualMachineClassResourcePolicy{}
				classConfigSpec.CpuAllocation = &vimtypes.ResourceAllocationInfo{
					Reservation: ptr.To[int64](200),
				}
				classConfigSpec.MemoryAllocation = &vimtypes.ResourceAllocationInfo{
					Reservation: ptr.To[int64](200),
				}
			})
			Context("with explicit zero allocation defaults", func() {
				BeforeEach(func() {
					zero := vmopv1.FixedClassResource(resource.MustParse("0"))
					zeroMHz := vmopv1.CPUFrequency("0MHz")
					zeroCPU := &vmopv1.CPUFrequencyRange{Min: &zeroMHz, Max: &zeroMHz, Default: &zeroMHz}
					vmClassSpec.Resources.Requests.CPUFrequency = zeroCPU.DeepCopy()
					vmClassSpec.Resources.Requests.Memory = zero.DeepCopy()
					vmClassSpec.Resources.Limits.CPUFrequency = zeroCPU.DeepCopy()
					vmClassSpec.Resources.Limits.Memory = zero.DeepCopy()
					classConfigSpec.CpuAllocation.Limit = ptr.To[int64](300)
					classConfigSpec.MemoryAllocation.Limit = ptr.To[int64](400)
				})
				It("preserves the legacy raw allocation precedence", func() {
					Expect(*configSpec.CpuAllocation.Reservation).To(Equal(int64(200)))
					Expect(*configSpec.CpuAllocation.Limit).To(Equal(int64(300)))
					Expect(*configSpec.MemoryAllocation.Reservation).To(Equal(int64(200)))
					Expect(*configSpec.MemoryAllocation.Limit).To(Equal(int64(400)))
				})
			})
			Specify("configSpec should have the allocation defaults", func() {
				Expect(configSpec.CpuAllocation).ToNot(BeNil())
				Expect(configSpec.CpuAllocation.Reservation).ToNot(BeNil())
				Expect(configSpec.CpuAllocation.Limit).ToNot(BeNil())
				Expect(*configSpec.CpuAllocation.Reservation).To(Equal(int64(200)))
				Expect(*configSpec.CpuAllocation.Limit).To(Equal(int64(-1)))
				Expect(configSpec.CpuAllocation.Shares.Level).To(Equal(vimtypes.SharesLevelNormal))

				Expect(configSpec.MemoryAllocation).ToNot(BeNil())
				Expect(configSpec.MemoryAllocation.Reservation).ToNot(BeNil())
				Expect(configSpec.MemoryAllocation.Limit).ToNot(BeNil())
				Expect(*configSpec.MemoryAllocation.Reservation).To(Equal(int64(200)))
				Expect(*configSpec.MemoryAllocation.Limit).To(Equal(int64(-1)))
				Expect(configSpec.MemoryAllocation.Shares).ToNot(BeNil())
				Expect(configSpec.MemoryAllocation.Shares.Level).To(Equal(vimtypes.SharesLevelNormal))
			})
		})
	})

	Context("affinity creation", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
				config.Features.VMPlacementPolicies = true
				config.Features.VMAffinityDuringExecution = true
			})
		})

		JustBeforeEach(func() {
			Expect(configSpec.VmPlacementPolicies).To(BeEmpty())
			Expect(configSpec.TagSpecs).To(BeEmpty())
			Expect(virtualmachine.AddAffinityPoliciesToConfigSpec(vmCtx.Context, vmCtx.VM, &configSpec, false, nil)).To(Succeed())
		})

		When("VM spec has affinity policies set", func() {
			Context("required affinity policy with zone topology key", func() {
				BeforeEach(func() {
					vmCtx.VM.Labels = map[string]string{
						"app":                          "db",
						"env":                          "prod",
						"zone":                         "us-west",
						"vmoperator.vmware.com/paused": "true", // should be filtered out
					}

					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAffinity: &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"env": "prod",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "app",
												Values:   []string{"db"},
												Operator: metav1.LabelSelectorOpIn,
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
					}
				})

				It("should not have placement policies and tag specs", func() {
					Expect(configSpec.VmPlacementPolicies).To(BeEmpty())
					expectedTagNames := []string{}
					assertVMTags(configSpec, expectedTagNames, vmCtx.VM.Namespace)
				})
			})

			Context("anti-affinity policy with zone topology key", func() {
				BeforeEach(func() {
					vmCtx.VM.Labels = map[string]string{
						"app": "web",
						"env": "prod",
					}

					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"app": "web",
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
					}
				})

				It("should have not have anti-affinity policies and tag specs", func() {
					Expect(configSpec.VmPlacementPolicies).To(BeEmpty())
					expectedTagNames := []string{}
					assertVMTags(configSpec, expectedTagNames, vmCtx.VM.Namespace)
				})
			})
			Context("VKS node VM with both host and zone topology keys with capw labels", func() {
				BeforeEach(func() {
					vmCtx.VM.Labels = map[string]string{
						"app":                            "web",
						"env":                            "prod",
						kubeutil.CAPWClusterRoleLabelKey: "node",
					}

					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAffinity: &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"app": "web",
										},
									},
									TopologyKey: corev1.LabelHostname,
								},
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"env": "prod",
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
						VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"app": "db",
										},
									},
									TopologyKey: corev1.LabelHostname,
								},
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"env": "dev",
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
					}
				})
				It("should ignore both host affinity policies and zone affinity policies", func() {
					Expect(configSpec.VmPlacementPolicies).To(BeEmpty())
					expectedTagNames := []string{}
					assertVMTags(configSpec, expectedTagNames, vmCtx.VM.Namespace)
				})
			})
			Context("VKS node VM with both host and zone topology keys with capv labels", func() {
				BeforeEach(func() {
					vmCtx.VM.Labels = map[string]string{
						"app":                            "web",
						"env":                            "prod",
						kubeutil.CAPVClusterRoleLabelKey: "node",
					}

					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAffinity: &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"app": "web",
										},
									},
									TopologyKey: corev1.LabelHostname,
								},
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"env": "prod",
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
						VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"app": "db",
										},
									},
									TopologyKey: corev1.LabelHostname,
								},
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"env": "dev",
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
					}
				})

				It("should ignore both host affinity policies and zone affinity policies", func() {
					Expect(configSpec.VmPlacementPolicies).To(BeEmpty())
					expectedTagNames := []string{}
					assertVMTags(configSpec, expectedTagNames, vmCtx.VM.Namespace)
				})
			})
		})

		When("VM spec has no affinity policies but has labels", func() {
			BeforeEach(func() {
				vmCtx.VM.Labels = map[string]string{
					"app": "standalone",
					"env": "test",
				}
				vmCtx.VM.Spec.Affinity = nil
			})

			It("should not have any tag specs when no affinity rules exist", func() {
				Expect(configSpec.VmPlacementPolicies).To(BeEmpty())
				Expect(configSpec.TagSpecs).To(BeEmpty())
			})
		})

		When("VM has labels but affinity only references some of them", func() {
			BeforeEach(func() {
				vmCtx.VM.Labels = map[string]string{
					"app":                          "web",
					"env":                          "prod",
					"tier":                         "frontend",
					"version":                      "1.0",
					"owner":                        "team-a",
					"vmoperator.vmware.com/paused": "true", // should be filtered out
				}

				vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
					VMAffinity: &vmopv1.VMAffinitySpec{
						RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
							{
								LabelSelector: &metav1.LabelSelector{
									MatchLabels: map[string]string{
										"app": "web",
									},
									MatchExpressions: []metav1.LabelSelectorRequirement{
										{
											Key:      "env",
											Values:   []string{"prod", "staging"},
											Operator: metav1.LabelSelectorOpIn,
										},
									},
								},
								TopologyKey: corev1.LabelHostname,
							},
						},
					},
				}
			})

			It("should only include labels referenced in affinity rules", func() {
				Expect(configSpec.VmPlacementPolicies).To(HaveLen(3))

				// Only "app" and "env" keys are referenced in affinity rules
				// "tier", "version", and "owner" labels should be excluded from tags
				expectedTagNames := []string{"app:web", "env:prod"}
				assertVMTags(configSpec, expectedTagNames, vmCtx.VM.Namespace)
			})
		})

		When("VMAffinityDuringExecution feature flag is disabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.VMAffinityDuringExecution = false
				})

				vmCtx.VM.Labels = map[string]string{
					"app": "test",
				}
				vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
					VMAffinity: &vmopv1.VMAffinitySpec{
						RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
							{
								LabelSelector: &metav1.LabelSelector{
									MatchLabels: map[string]string{
										"app": "test",
									},
								},
								TopologyKey: corev1.LabelTopologyZone,
							},
						},
					},
				}
			})

			It("should not have placement policies or tag specs", func() {
				Expect(configSpec.VmPlacementPolicies).To(BeEmpty())
				Expect(configSpec.TagSpecs).To(BeEmpty())
			})
		})

		When("VMHardAffinityDuringExecution feature flag is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.VMHardAffinityDuringExecution = true
				})

				vmCtx.VM.Labels = map[string]string{
					"app": "web",
				}
				vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
					VMAffinity: &vmopv1.VMAffinitySpec{
						RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
							{
								LabelSelector: &metav1.LabelSelector{
									MatchLabels: map[string]string{"app": "db"},
								},
								TopologyKey: corev1.LabelTopologyZone,
							},
						},
					},
					VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
						RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
							{
								LabelSelector: &metav1.LabelSelector{
									MatchLabels: map[string]string{"app": "web"},
								},
								TopologyKey: corev1.LabelTopologyZone,
							},
						},
					},
				}
			})

			It("should configure zonal policies on create", func() {
				zone := string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone)
				strictness := string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution)

				Expect(configSpec.VmPlacementPolicies).To(ConsistOf(
					&vimtypes.VmVmAffinity{
						AffinedVmsTag: vimtypes.TagId{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "vmoperator:af-rds-pde-zone-f6cb1f79e599022e-app:db",
								Category: vmCtx.VM.Namespace,
							},
						},
						PolicyStrictness: strictness,
						PolicyTopology:   zone,
					},
					&vimtypes.VmToVmGroupsAntiAffinity{
						SelfTag: expectedAffinitySelfTag(vmCtx, strictness, zone, []virtualmachine.LabelPair{{Key: "app", Value: "web"}}),
						AntiAffinedVmGroupTags: []vimtypes.TagId{
							{
								NameId: &vimtypes.TagIdNameId{
									Tag:      "vmoperator:app:web",
									Category: vmCtx.VM.Namespace,
								},
							},
						},
						PolicyStrictness: strictness,
						PolicyTopology:   zone,
					},
				))
				self := expectedAffinitySelfTag(vmCtx, strictness, zone, []virtualmachine.LabelPair{{Key: "app", Value: "web"}})
				assertVMTags(configSpec, []string{"vmoperator:app:web", self.NameId.Tag}, vmCtx.VM.Namespace)
			})
		})
	})
})

var _ = Describe("CreateConfigSpecForPlacement", func() {

	var (
		vmCtx          pkgctx.VirtualMachineContext
		storageData    storage.VMStorageData
		diskPaths      map[string]string
		baseConfigSpec vimtypes.VirtualMachineConfigSpec
		configSpec     vimtypes.VirtualMachineConfigSpec
	)

	BeforeEach(func() {
		baseConfigSpec = vimtypes.VirtualMachineConfigSpec{}
		storageData = storage.VMStorageData{
			StorageClassToPolicyID: map[string]string{},
		}
		diskPaths = nil

		vm := builder.DummyVirtualMachine()
		vmCtx = pkgctx.VirtualMachineContext{
			Context: pkgcfg.NewContext(),
			Logger:  suite.GetLogger().WithValues("vmName", vm.GetName()),
			VM:      vm,
		}
	})

	JustBeforeEach(func() {
		var err error
		configSpec, err = virtualmachine.CreateConfigSpecForPlacement(
			vmCtx,
			baseConfigSpec,
			storageData,
			diskPaths,
			nil)
		Expect(err).ToNot(HaveOccurred())
		Expect(configSpec).ToNot(BeNil())
	})

	Context("Returns expected ConfigSpec", func() {
		BeforeEach(func() {
			baseConfigSpec = vimtypes.VirtualMachineConfigSpec{
				Name:       "dummy-VM",
				Annotation: "test-annotation",
				NumCPUs:    42,
				MemoryMB:   4096,
				Firmware:   "secret-sauce",
				DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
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
						Device: &vimtypes.VirtualVmxnet3{
							VirtualVmxnet: vimtypes.VirtualVmxnet{
								VirtualEthernetCard: vimtypes.VirtualEthernetCard{
									VirtualDevice: vimtypes.VirtualDevice{
										Backing: &vimtypes.VirtualEthernetCardDistributedVirtualPortBackingInfo{},
									},
								},
							},
						},
					},
				},
			}
		})

		It("Placement ConfigSpec contains expected fields set from class config spec", func() {
			Expect(configSpec.Annotation).ToNot(BeEmpty())
			Expect(configSpec.Annotation).To(Equal(baseConfigSpec.Annotation))
			Expect(configSpec.NumCPUs).To(Equal(baseConfigSpec.NumCPUs))
			Expect(configSpec.MemoryMB).To(Equal(baseConfigSpec.MemoryMB))
			Expect(configSpec.CpuAllocation).To(Equal(baseConfigSpec.CpuAllocation))
			Expect(configSpec.MemoryAllocation).To(Equal(baseConfigSpec.MemoryAllocation))
			Expect(configSpec.Firmware).To(Equal(baseConfigSpec.Firmware))

			Expect(configSpec.DeviceChange).To(HaveLen(5))

			dSpec0 := configSpec.DeviceChange[0].GetVirtualDeviceConfigSpec()
			_, ok := dSpec0.Device.(*vimtypes.VirtualPCIPassthrough)
			Expect(ok).To(BeTrue())
			Expect(dSpec0.Device.GetVirtualDevice().Key).ToNot(BeZero())

			dSpec1 := configSpec.DeviceChange[1].GetVirtualDeviceConfigSpec()
			_, ok = dSpec1.Device.(*vimtypes.VirtualVmxnet3)
			Expect(ok).To(BeTrue())

			dSpec2 := configSpec.DeviceChange[2].GetVirtualDeviceConfigSpec()
			disk, ok := dSpec2.Device.(*vimtypes.VirtualDisk)
			Expect(ok).To(BeTrue())
			Expect(disk.CapacityInBytes).To(BeEquivalentTo(1024 * 1024)) // Dummy disk size
			Expect(disk.UnitNumber).To(HaveValue(BeEquivalentTo(0)))

			dSpec3 := configSpec.DeviceChange[3].GetVirtualDeviceConfigSpec()
			_, ok = dSpec3.Device.(*vimtypes.VirtualPCIController)
			Expect(ok).To(BeTrue())

			dSpec4 := configSpec.DeviceChange[4].GetVirtualDeviceConfigSpec()
			_, ok = dSpec4.Device.(*vimtypes.ParaVirtualSCSIController)
			Expect(ok).To(BeTrue())
		})

		Context("VirtualDisk is already present", func() {
			BeforeEach(func() {
				baseConfigSpec.DeviceChange = []vimtypes.BaseVirtualDeviceConfigSpec{
					&vimtypes.VirtualDeviceConfigSpec{
						Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
						Device: &vimtypes.VirtualDisk{
							CapacityInBytes: 42,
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
				}
			})

			It("Returns expected ConfigSpec.DeviceChanges", func() {
				Expect(configSpec.DeviceChange).To(HaveLen(4))

				dSpec0 := configSpec.DeviceChange[0].GetVirtualDeviceConfigSpec()
				disk, ok := dSpec0.Device.(*vimtypes.VirtualDisk)
				Expect(ok).To(BeTrue())
				Expect(disk.CapacityInBytes).To(BeEquivalentTo(42))
				Expect(disk.UnitNumber).To(HaveValue(BeEquivalentTo(0)))

				dSpec1 := configSpec.DeviceChange[1].GetVirtualDeviceConfigSpec()
				_, ok = dSpec1.Device.(*vimtypes.VirtualPCIPassthrough)
				Expect(ok).To(BeTrue())

				dSpec2 := configSpec.DeviceChange[2].GetVirtualDeviceConfigSpec()
				_, ok = dSpec2.Device.(*vimtypes.VirtualPCIController)
				Expect(ok).To(BeTrue())

				dSpec3 := configSpec.DeviceChange[3].GetVirtualDeviceConfigSpec()
				_, ok = dSpec3.Device.(*vimtypes.ParaVirtualSCSIController)
				Expect(ok).To(BeTrue())
			})
		})
	})

	Context("VirtualDisk has a backing file", func() {
		var (
			diskSpec *vimtypes.VirtualDeviceConfigSpec
			dsRef    vimtypes.ManagedObjectReference
		)

		BeforeEach(func() {
			dsRef = vimtypes.ManagedObjectReference{
				Type: "Datastore", Value: "datastore-42"}

			diskSpec = &vimtypes.VirtualDeviceConfigSpec{
				Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
				Device: &vimtypes.VirtualDisk{
					CapacityInBytes: 42,
					VirtualDevice: vimtypes.VirtualDevice{
						Key: 100,
						Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
							VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
								FileName:  "[src-ds] src-vm/src-vm.vmdk",
								Datastore: &dsRef,
							},
							Parent: &vimtypes.VirtualDiskFlatVer2BackingInfo{
								VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
									FileName: "[src-ds] src-vm/parent.vmdk",
								},
							},
						},
					},
				},
			}
			baseConfigSpec.DeviceChange = []vimtypes.BaseVirtualDeviceConfigSpec{diskSpec}
		})

		It("clears the file, datastore, and parent from the placement disk without modifying the original", func() {
			var placementSpec *vimtypes.VirtualDeviceConfigSpec
			for _, dc := range configSpec.DeviceChange {
				if s := dc.GetVirtualDeviceConfigSpec(); s != nil {
					if _, ok := s.Device.(*vimtypes.VirtualDisk); ok {
						placementSpec = s
					}
				}
			}
			Expect(placementSpec).ToNot(BeNil())
			Expect(placementSpec.FileOperation).To(Equal(vimtypes.VirtualDeviceConfigSpecFileOperationCreate))

			disk := placementSpec.Device.(*vimtypes.VirtualDisk)
			Expect(disk.CapacityInBytes).To(BeEquivalentTo(42))
			Expect(disk.Key).To(BeEquivalentTo(100))

			b := disk.Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo)
			Expect(b.FileName).To(BeEmpty())
			Expect(b.Datastore).To(BeNil())
			Expect(b.Parent).To(BeNil())

			// The input must be untouched since fast deploy uses its file
			// name to find the cached disk.
			Expect(diskSpec.FileOperation).To(BeEmpty())
			ob := diskSpec.Device.(*vimtypes.VirtualDisk).Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo)
			Expect(ob.FileName).To(Equal("[src-ds] src-vm/src-vm.vmdk"))
			Expect(ob.Datastore).To(Equal(&dsRef))
			Expect(ob.Parent).ToNot(BeNil())
		})

		When("the disk is a raw disk mapping", func() {
			BeforeEach(func() {
				diskSpec.Device.(*vimtypes.VirtualDisk).Backing = &vimtypes.VirtualDiskRawDiskMappingVer1BackingInfo{
					VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
						FileName:  "[src-ds] src-vm/src-vm-rdm.vmdk",
						Datastore: &dsRef,
					},
					LunUuid: "lun-1",
				}
			})

			It("clears the file name and datastore from the placement disk without modifying the original", func() {
				placementSpec := configSpec.DeviceChange[0].GetVirtualDeviceConfigSpec()
				Expect(placementSpec.FileOperation).To(Equal(vimtypes.VirtualDeviceConfigSpecFileOperationCreate))

				b := placementSpec.Device.(*vimtypes.VirtualDisk).Backing.(*vimtypes.VirtualDiskRawDiskMappingVer1BackingInfo)
				Expect(b.FileName).To(BeEmpty())
				Expect(b.Datastore).To(BeNil())
				Expect(b.LunUuid).To(Equal("lun-1"))

				ob := diskSpec.Device.(*vimtypes.VirtualDisk).Backing.(*vimtypes.VirtualDiskRawDiskMappingVer1BackingInfo)
				Expect(ob.FileName).To(Equal("[src-ds] src-vm/src-vm-rdm.vmdk"))
				Expect(ob.Datastore).To(Equal(&dsRef))
			})
		})

		When("the disk is a raw disk with a descriptor file", func() {
			BeforeEach(func() {
				diskSpec.Device.(*vimtypes.VirtualDisk).Backing = &vimtypes.VirtualDiskRawDiskVer2BackingInfo{
					DescriptorFileName: "[src-ds] src-vm/src-vm-raw.vmdk",
				}
			})

			It("leaves the disk spec as is", func() {
				Expect(configSpec.DeviceChange[0]).To(BeIdenticalTo(baseConfigSpec.DeviceChange[0]))
			})
		})

		When("the disk is an FCD", func() {
			BeforeEach(func() {
				diskSpec.Device.(*vimtypes.VirtualDisk).VDiskId = &vimtypes.ID{Id: "fcd-1"}
			})

			It("clears the file name as before", func() {
				disk := configSpec.DeviceChange[0].GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualDisk)
				Expect(disk.Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo).FileName).To(BeEmpty())
			})
		})
	})

	Context("VirtualDisk has no backing file", func() {
		BeforeEach(func() {
			baseConfigSpec.DeviceChange = []vimtypes.BaseVirtualDeviceConfigSpec{
				&vimtypes.VirtualDeviceConfigSpec{
					Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
					Device: &vimtypes.VirtualDisk{
						CapacityInBytes: 42,
						VirtualDevice: vimtypes.VirtualDevice{
							Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
								ThinProvisioned: ptr.To(true),
							},
						},
					},
				},
			}
		})

		It("leaves the disk spec as is", func() {
			Expect(configSpec.DeviceChange[0]).To(BeIdenticalTo(baseConfigSpec.DeviceChange[0]))
			Expect(configSpec.DeviceChange[0].GetVirtualDeviceConfigSpec().FileOperation).To(BeEmpty())
		})
	})

	Context("vAppConfig Cleanup", func() {
		Context("ConfigSpec has VAppConfig", func() {
			BeforeEach(func() {
				baseConfigSpec.VAppConfig = &vimtypes.VmConfigSpec{
					Property: []vimtypes.VAppPropertySpec{
						{
							Info: &vimtypes.VAppPropertyInfo{
								Key:   0,
								Id:    "prop1",
								Value: "value1",
							},
						},
						{
							Info: &vimtypes.VAppPropertyInfo{
								Key:   1,
								Id:    "prop2",
								Value: "some-large-config-yaml-content",
							},
						},
					},
					OvfEnvironmentTransport: []string{"foobar"},
				}
			})

			It("should clear the Property field", func() {
				Expect(configSpec.VAppConfig).ToNot(BeNil())
				vmConfigSpec := configSpec.VAppConfig.GetVmConfigSpec()
				Expect(vmConfigSpec).ToNot(BeNil())
				Expect(vmConfigSpec.Property).To(BeNil())
				Expect(vmConfigSpec.OvfEnvironmentTransport).To(ContainElement("foobar"))
			})
		})

		Context("ConfigSpec does not have VAppConfig", func() {
			BeforeEach(func() {
				baseConfigSpec.VAppConfig = nil
			})

			It("should not panic", func() {
				// The configSpec was created successfully without panic
				Expect(configSpec).ToNot(BeNil())
			})
		})
	})

	Context("When InstanceStorage is configured", func() {
		const storagePolicyID = "storage-id-42"

		BeforeEach(func() {
			pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
				config.Features.InstanceStorage = true
			})

			builder.AddDummyInstanceStorageVolume(vmCtx.VM)
			storageData.StorageClassToPolicyID[builder.DummyStorageClassName] = storagePolicyID
		})
		It("ConfigSpec contains expected InstanceStorage devices", func() {
			Expect(configSpec.DeviceChange).To(HaveLen(5))
			assertInstanceStorageDeviceChange(configSpec.DeviceChange[1], 1, 256, storagePolicyID)
			assertInstanceStorageDeviceChange(configSpec.DeviceChange[2], 2, 512, storagePolicyID)
		})
	})

	Context("AF/AAF policies", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
				config.Features.VMPlacementPolicies = true
			})
		})

		DescribeTableSubtree("zonal rules for pinned VMs",
			func(hardAffinity bool, expectedPlain, expectedVKS int) {
				BeforeEach(func() {
					vmCtx.VM.Labels = map[string]string{corev1.LabelTopologyZone: "zone-a"}
					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAffinity: &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{{
								TopologyKey:   corev1.LabelTopologyZone,
								LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "db"}},
							}},
						},
					}
					pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
						config.Features.VMAffinityDuringExecution = true
						config.Features.VMHardAffinityDuringExecution = hardAffinity
					})
				})

				It("should gate zonal placement rules on hard affinity", func() {
					Expect(configSpec.VmPlacementPolicies).To(HaveLen(expectedPlain))
				})

				When("the VM is a VKS node", func() {
					BeforeEach(func() {
						vmCtx.VM.Labels[kubeutil.CAPWClusterRoleLabelKey] = "worker"
					})

					It("should gate zonal placement rules on hard affinity", func() {
						Expect(configSpec.VmPlacementPolicies).To(HaveLen(expectedVKS))
					})
				})
			},
			// The zone label and VKS node exclusions only apply when hard
			// affinity is disabled.
			Entry("hard affinity disabled", false, 0, 0),
			Entry("hard affinity enabled", true, 1, 1),
		)

		When("hard affinity is enabled for a VM pinned to a zone", func() {
			BeforeEach(func() {
				vmCtx.VM.Labels = map[string]string{corev1.LabelTopologyZone: "zone-a"}
				vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
					VMAffinity: &vmopv1.VMAffinitySpec{
						RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{{
							TopologyKey:   corev1.LabelTopologyZone,
							LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "db"}},
						}},
					},
				}
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.VMAffinityDuringExecution = true
					config.Features.VMHardAffinityDuringExecution = true
				})
			})

			It("should add a prefixed zonal affinity policy", func() {
				Expect(configSpec.VmPlacementPolicies).To(ConsistOf(&vimtypes.VmVmAffinity{
					PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
					PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone),
					AffinedVmsTag: vimtypes.TagId{NameId: &vimtypes.TagIdNameId{
						Tag: "vmoperator:app:db",
					}},
				}))
			})
		})

		When("VM spec has affinity policies set", func() {
			Context("required affinity policy with zone topology key", func() {
				BeforeEach(func() {
					vmCtx.VM.Labels = map[string]string{
						"app":                          "db",
						"env":                          "prod",
						"zone":                         "us-west",
						"vmoperator.vmware.com/paused": "true", // should be filtered out
					}

					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAffinity: &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"env": "prod",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "app",
												Values:   []string{"db"},
												Operator: metav1.LabelSelectorOpIn,
											},
											{
												Key:      "zone",
												Values:   []string{"us-west"},
												Operator: metav1.LabelSelectorOpIn,
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
					}
				})

				It("config spec should have the expected affinity policy", func() {
					Expect(configSpec.VmPlacementPolicies).To(HaveLen(3))

					pols := []vimtypes.BaseVmPlacementPolicy{
						&vimtypes.VmVmAffinity{
							PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
							PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone),
							AffinedVmsTag: vimtypes.TagId{
								NameId: &vimtypes.TagIdNameId{
									Tag:      fmt.Sprintf("%s:%s", "env", "prod"),
									Category: vmCtx.VM.Namespace,
								},
							},
						},
						&vimtypes.VmVmAffinity{
							PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
							PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone),
							AffinedVmsTag: vimtypes.TagId{
								NameId: &vimtypes.TagIdNameId{
									Tag:      fmt.Sprintf("%s:%s", "app", "db"),
									Category: vmCtx.VM.Namespace,
								},
							},
						},
						&vimtypes.VmVmAffinity{
							PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
							PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone),
							AffinedVmsTag: vimtypes.TagId{
								NameId: &vimtypes.TagIdNameId{
									Tag:      fmt.Sprintf("%s:%s", "zone", "us-west"),
									Category: vmCtx.VM.Namespace,
								},
							},
						},
					}

					Expect(configSpec.VmPlacementPolicies).To(ConsistOf(pols))
					assertVMTags(configSpec, []string{"env:prod", "app:db", "zone:us-west"}, vmCtx.VM.Namespace)
				})
			})

			Context("preferred affinity policy with zone topology key", func() {
				BeforeEach(func() {
					vmCtx.VM.Labels = map[string]string{
						"env":                          "prod",
						"app":                          "db",
						"zone":                         "us-east",
						"vmoperator.vmware.com/paused": "true", // should be filtered out
					}

					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAffinity: &vmopv1.VMAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"env": "prod",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "app",
												Values:   []string{"db"},
												Operator: metav1.LabelSelectorOpIn,
											},
											{
												Key:      "zone",
												Values:   []string{"us-east"},
												Operator: metav1.LabelSelectorOpIn,
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
					}
				})

				It("config spec should have the expected affinity policy", func() {
					Expect(configSpec.VmPlacementPolicies).To(HaveLen(3))

					pols := []vimtypes.BaseVmPlacementPolicy{
						&vimtypes.VmVmAffinity{
							PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution),
							PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone),
							AffinedVmsTag: vimtypes.TagId{
								NameId: &vimtypes.TagIdNameId{
									Tag:      fmt.Sprintf("%s:%s", "env", "prod"),
									Category: vmCtx.VM.Namespace,
								},
							},
						},
						&vimtypes.VmVmAffinity{
							PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution),
							PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone),
							AffinedVmsTag: vimtypes.TagId{
								NameId: &vimtypes.TagIdNameId{
									Tag:      fmt.Sprintf("%s:%s", "app", "db"),
									Category: vmCtx.VM.Namespace,
								},
							},
						},
						&vimtypes.VmVmAffinity{
							PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution),
							PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone),
							AffinedVmsTag: vimtypes.TagId{
								NameId: &vimtypes.TagIdNameId{
									Tag:      fmt.Sprintf("%s:%s", "zone", "us-east"),
									Category: vmCtx.VM.Namespace,
								},
							},
						},
					}

					Expect(configSpec.VmPlacementPolicies).To(ConsistOf(pols))
					assertVMTags(configSpec, []string{"env:prod", "app:db", "zone:us-east"}, vmCtx.VM.Namespace)
				})

				Context("base config spec has TagSpecs from vsphere policies", func() {
					ts := vimtypes.TagSpec{
						ArrayUpdateSpec: vimtypes.ArrayUpdateSpec{
							Operation: vimtypes.ArrayUpdateOperationAdd,
						},
						Id: vimtypes.TagId{
							Uuid: "urn:vmomi:InventoryServiceTag:foo-bar:GLOBAL",
						},
					}

					BeforeEach(func() {
						baseConfigSpec.TagSpecs = []vimtypes.TagSpec{ts}
					})

					It("config spec should still have existing TagSpec", func() {
						assertVMTags(
							configSpec,
							[]string{"env:prod", "app:db", "zone:us-east"},
							vmCtx.VM.Namespace,
							ts)
					})
				})
			})
		})

		When("VM spec has VM-VM anti-affinity policies set", func() {
			BeforeEach(func() {
				// Add some labels to the VM to be used for tagging
				vmCtx.VM.Labels = map[string]string{
					"vm-label1":                    "vm-value1",
					"vm-label2":                    "vm-value2",
					"vmoperator.vmware.com/paused": "true", // should be filtered out
				}
			})

			Context("required anti-affinity policy with zone topology key", func() {
				BeforeEach(func() {
					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"component": "web",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "tier",
												Operator: metav1.LabelSelectorOpIn,
												Values:   []string{"frontend", "backend"},
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"environment": "prod",
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
					}
				})

				It("creates a single VmToVmGroupsAntiAffinity policy with all labels", func() {
					Expect(configSpec.VmPlacementPolicies).To(HaveLen(1))

					policy, ok := configSpec.VmPlacementPolicies[0].(*vimtypes.VmToVmGroupsAntiAffinity)
					Expect(ok).To(BeTrue())

					// Validate AntiAffinedVmGroupTags contains all labels from selectors.
					expectedAntiAffinityLabels := []vimtypes.TagId{
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "component:web",
								Category: vmCtx.VM.Namespace,
							},
						},
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "tier:frontend",
								Category: vmCtx.VM.Namespace,
							},
						},
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "tier:backend",
								Category: vmCtx.VM.Namespace,
							},
						},
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "environment:prod",
								Category: vmCtx.VM.Namespace,
							},
						},
					}
					Expect(policy.AntiAffinedVmGroupTags).To(ConsistOf(expectedAntiAffinityLabels))

					Expect(policy.PolicyStrictness).To(Equal(string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution)))
					Expect(policy.PolicyTopology).To(Equal(string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone)))

					// Tagspecs are empty as VM does not have relevant labels.
					assertVMTags(configSpec, []string{}, vmCtx.VM.Namespace)
				})
			})

			Context("preferred anti-affinity policy with zone topology key", func() {
				BeforeEach(func() {
					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"component": "web",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "tier",
												Operator: metav1.LabelSelectorOpIn,
												Values:   []string{"frontend", "backend"},
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"environment": "prod",
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
					}
				})

				It("creates a single VmToVmGroupsAntiAffinity policy with all labels", func() {
					Expect(configSpec.VmPlacementPolicies).To(HaveLen(1))

					policy, ok := configSpec.VmPlacementPolicies[0].(*vimtypes.VmToVmGroupsAntiAffinity)
					Expect(ok).To(BeTrue())

					// Validate AntiAffinedVmGroupTags contains all labels from selectors.
					expectedAntiAffinityLabels := []vimtypes.TagId{
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "component:web",
								Category: vmCtx.VM.Namespace,
							},
						},
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "tier:frontend",
								Category: vmCtx.VM.Namespace,
							},
						},
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "tier:backend",
								Category: vmCtx.VM.Namespace,
							},
						},
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "environment:prod",
								Category: vmCtx.VM.Namespace,
							},
						},
					}
					Expect(policy.AntiAffinedVmGroupTags).To(ConsistOf(expectedAntiAffinityLabels))

					Expect(policy.PolicyStrictness).To(Equal(string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution)))
					Expect(policy.PolicyTopology).To(Equal(string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone)))

					// Tagspecs are empty as VM does not have relevant labels.
					assertVMTags(configSpec, []string{}, vmCtx.VM.Namespace)
				})
			})

			When("VMAffinityDuringExecution feature is enabled", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
						config.Features.VMAffinityDuringExecution = true
					})
				})

				Context("required affinity policy with host topology key", func() {
					BeforeEach(func() {
						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAffinity: &vmopv1.VMAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"component": "web",
											},
											MatchExpressions: []metav1.LabelSelectorRequirement{
												{
													Key:      "tier",
													Operator: metav1.LabelSelectorOpIn,
													Values:   []string{"frontend", "backend"},
												},
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"environment": "prod",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
								},
							},
						}
					})

					It("config spec should have the expected host-level affinity policies", func() {
						Expect(configSpec.VmPlacementPolicies).To(HaveLen(4))

						pols := []vimtypes.BaseVmPlacementPolicy{
							&vimtypes.VmVmAffinity{
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
								AffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "component:web",
										Category: vmCtx.VM.Namespace,
									},
								},
							},
							&vimtypes.VmVmAffinity{
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
								AffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "tier:frontend",
										Category: vmCtx.VM.Namespace,
									},
								},
							},
							&vimtypes.VmVmAffinity{
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
								AffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "tier:backend",
										Category: vmCtx.VM.Namespace,
									},
								},
							},
							&vimtypes.VmVmAffinity{
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
								AffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "environment:prod",
										Category: vmCtx.VM.Namespace,
									},
								},
							},
						}

						Expect(configSpec.VmPlacementPolicies).To(HaveLen(4))
						Expect(configSpec.VmPlacementPolicies).To(ConsistOf(pols))
						// With VMAffinityDuringExecution enabled, only labels
						// referenced in affinity rules are added as TagSpecs
						// Since VM labels ("vm-label1", "vm-label2") don't
						//  match affinity rule references
						// ("component", "tier", "environment"),
						// no TagSpecs should be generated
						Expect(configSpec.TagSpecs).To(BeEmpty())
					})
				})

				Context("preferred affinity policy with host topology key", func() {
					BeforeEach(func() {
						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAffinity: &vmopv1.VMAffinitySpec{
								PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"component": "web",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"environment": "prod",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
								},
							},
						}
					})

					It("config spec should have the expected host-level affinity policies", func() {
						Expect(configSpec.VmPlacementPolicies).To(HaveLen(2))

						pols := []vimtypes.BaseVmPlacementPolicy{
							&vimtypes.VmVmAffinity{
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
								AffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "component:web",
										Category: vmCtx.VM.Namespace,
									},
								},
							},
							&vimtypes.VmVmAffinity{
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
								AffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "environment:prod",
										Category: vmCtx.VM.Namespace,
									},
								},
							},
						}

						Expect(configSpec.VmPlacementPolicies).To(HaveLen(2))
						Expect(configSpec.VmPlacementPolicies).To(ConsistOf(pols))
						// With VMAffinityDuringExecution enabled, only labels
						// referenced in affinity rules are added as TagSpecs
						// Since VM labels ("vm-label1", "vm-label2") don't match
						// affinity rule references ("component", "environment"),
						// no TagSpecs should be generated
						Expect(configSpec.TagSpecs).To(BeEmpty())
					})
				})

				Context("required anti-affinity policy with host topology key", func() {
					BeforeEach(func() {
						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"component": "web",
											},
											MatchExpressions: []metav1.LabelSelectorRequirement{
												{
													Key:      "tier",
													Operator: metav1.LabelSelectorOpIn,
													Values:   []string{"frontend", "backend"},
												},
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"environment": "prod",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
								},
							},
						}
					})

					It("creates multiple VmVmAntiAffinity policies with host topology", func() {
						Expect(configSpec.VmPlacementPolicies).To(HaveLen(4))

						expectedPolicies := []vimtypes.BaseVmPlacementPolicy{
							&vimtypes.VmVmAntiAffinity{
								AntiAffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "component:web",
										Category: vmCtx.VM.Namespace,
									},
								},
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
							},
							&vimtypes.VmVmAntiAffinity{
								AntiAffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "tier:frontend",
										Category: vmCtx.VM.Namespace,
									},
								},
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
							},
							&vimtypes.VmVmAntiAffinity{
								AntiAffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "tier:backend",
										Category: vmCtx.VM.Namespace,
									},
								},
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
							},
							&vimtypes.VmVmAntiAffinity{
								AntiAffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "environment:prod",
										Category: vmCtx.VM.Namespace,
									},
								},
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
							},
						}

						Expect(configSpec.VmPlacementPolicies).To(ConsistOf(expectedPolicies))
						// With VMAffinityDuringExecution enabled, only labels
						// referenced in affinity rules are added as TagSpecs
						// Since VM labels ("vm-label1", "vm-label2") don't match
						// affinity rule references ("component", "tier", "environment"),
						// no TagSpecs should be generated
						Expect(configSpec.TagSpecs).To(BeEmpty())
					})
				})

				Context("preferred anti-affinity policy with host topology key", func() {
					BeforeEach(func() {
						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
								PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"component": "web",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"environment": "prod",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
								},
							},
						}
					})

					It("creates multiple VmVmAntiAffinity policies with host topology", func() {
						Expect(configSpec.VmPlacementPolicies).To(HaveLen(2))

						expectedPolicies := []vimtypes.BaseVmPlacementPolicy{
							&vimtypes.VmVmAntiAffinity{
								AntiAffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "component:web",
										Category: vmCtx.VM.Namespace,
									},
								},
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
							},
							&vimtypes.VmVmAntiAffinity{
								AntiAffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "environment:prod",
										Category: vmCtx.VM.Namespace,
									},
								},
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
							},
						}

						Expect(configSpec.VmPlacementPolicies).To(ConsistOf(expectedPolicies))
						// With VMAffinityDuringExecution enabled, only labels
						// referenced in affinity rules are added as TagSpecs
						// Since VM labels ("vm-label1", "vm-label2") don't match
						// affinity rule references ("component", "environment"),
						// no TagSpecs should be generated
						Expect(configSpec.TagSpecs).To(BeEmpty())
					})
				})

				Context("mixed zone and host topology anti-affinity terms", func() {
					BeforeEach(func() {
						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"zone-label": "zone-value",
											},
										},
										TopologyKey: corev1.LabelTopologyZone,
									},
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"host-label": "host-value",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
								},
							},
						}
					})

					It("creates separate policies for zone and host topologies", func() {
						Expect(configSpec.VmPlacementPolicies).To(HaveLen(2))

						pols := []vimtypes.BaseVmPlacementPolicy{
							&vimtypes.VmToVmGroupsAntiAffinity{
								AntiAffinedVmGroupTags: []vimtypes.TagId{
									{
										NameId: &vimtypes.TagIdNameId{
											Tag:      "zone-label:zone-value",
											Category: vmCtx.VM.Namespace,
										},
									},
								},
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone),
							},
							&vimtypes.VmVmAntiAffinity{
								AntiAffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "host-label:host-value",
										Category: vmCtx.VM.Namespace,
									},
								},
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost),
							},
						}

						Expect(configSpec.VmPlacementPolicies).To(HaveLen(2))
						Expect(configSpec.VmPlacementPolicies).To(ConsistOf(pols))
						// With VMAffinityDuringExecution enabled, only labels
						// referenced in affinity rules are added as TagSpecs
						// Since VM labels ("vm-label1", "vm-label2") don't match
						// affinity rule references ("zone-label", "host-label"),
						// no TagSpecs should be generated
						Expect(configSpec.TagSpecs).To(BeEmpty())
					})
				})
				Context("VKS node VM with both host and zone topology keys with capv labels", func() {
					BeforeEach(func() {
						vmCtx.VM.Labels = map[string]string{
							"app":                            "web",
							"env":                            "prod",
							kubeutil.CAPVClusterRoleLabelKey: "node",
						}

						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAffinity: &vmopv1.VMAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"app": "web",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"env": "prod",
											},
										},
										TopologyKey: corev1.LabelTopologyZone,
									},
								},
							},
							VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"app": "db",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"env": "dev",
											},
										},
										TopologyKey: corev1.LabelTopologyZone,
									},
								},
							},
						}
					})

					// Host affinity is ignored as cluster modules is used for VMs with
					// capv labels, but zone affinity still applies since the VM has no
					// zone label pinning it to a zone already.
					It("should ignore host affinity policies but keep zone affinity policies", func() {
						pols := []vimtypes.BaseVmPlacementPolicy{
							&vimtypes.VmVmAffinity{
								AffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "env:prod",
										Category: vmCtx.VM.Namespace,
									},
								},
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone),
							},
							&vimtypes.VmToVmGroupsAntiAffinity{
								AntiAffinedVmGroupTags: []vimtypes.TagId{
									{
										NameId: &vimtypes.TagIdNameId{
											Tag:      "env:dev",
											Category: vmCtx.VM.Namespace,
										},
									},
								},
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone),
							},
						}

						Expect(configSpec.VmPlacementPolicies).To(HaveLen(2))
						Expect(configSpec.VmPlacementPolicies).To(ConsistOf(pols))
						assertVMTags(configSpec, []string{"env:prod"}, vmCtx.VM.Namespace)
					})
				})
				Context("VKS node VM with both host and zone topology keys with capw labels", func() {
					BeforeEach(func() {
						vmCtx.VM.Labels = map[string]string{
							"app":                            "web",
							"env":                            "prod",
							kubeutil.CAPWClusterRoleLabelKey: "node",
						}

						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAffinity: &vmopv1.VMAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"app": "web",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"env": "prod",
											},
										},
										TopologyKey: corev1.LabelTopologyZone,
									},
								},
							},
							VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"app": "db",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"env": "dev",
											},
										},
										TopologyKey: corev1.LabelTopologyZone,
									},
								},
							},
						}
					})

					// Host affinity is ignored as cluster modules is used for VMs with
					// capw labels, but zone affinity still applies since the VM has no
					// zone label pinning it to a zone already.
					It("should ignore host affinity policies but keep zone affinity policies", func() {
						pols := []vimtypes.BaseVmPlacementPolicy{
							&vimtypes.VmVmAffinity{
								AffinedVmsTag: vimtypes.TagId{
									NameId: &vimtypes.TagIdNameId{
										Tag:      "env:prod",
										Category: vmCtx.VM.Namespace,
									},
								},
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone),
							},
							&vimtypes.VmToVmGroupsAntiAffinity{
								AntiAffinedVmGroupTags: []vimtypes.TagId{
									{
										NameId: &vimtypes.TagIdNameId{
											Tag:      "env:dev",
											Category: vmCtx.VM.Namespace,
										},
									},
								},
								PolicyStrictness: string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
								PolicyTopology:   string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone),
							},
						}

						Expect(configSpec.VmPlacementPolicies).To(HaveLen(2))
						Expect(configSpec.VmPlacementPolicies).To(ConsistOf(pols))
						assertVMTags(configSpec, []string{"env:prod"}, vmCtx.VM.Namespace)
					})
				})
			})

			When("VMAffinityDuringExecution and VMHardAffinityDuringExecution features are enabled", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
						config.Features.VMAffinityDuringExecution = true
						config.Features.VMHardAffinityDuringExecution = true
					})

					hostTerm := func(key, value string) vmopv1.VMAffinityTerm {
						return vmopv1.VMAffinityTerm{
							LabelSelector: &metav1.LabelSelector{
								MatchLabels: map[string]string{key: value},
							},
							TopologyKey: corev1.LabelHostname,
						}
					}

					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								hostTerm("a", "1"), hostTerm("b", "2"),
							},
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								hostTerm("c", "3"), hostTerm("d", "4"),
							},
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								hostTerm("e", "5"), hostTerm("f", "6"),
							},
						},
					}
				})

				It("creates a single VmToVmGroupsAntiAffinity policy per host strictness", func() {
					tagIDs := func(tags ...string) []vimtypes.TagId {
						ids := make([]vimtypes.TagId, 0, len(tags))
						for _, t := range tags {
							ids = append(ids, vimtypes.TagId{
								NameId: &vimtypes.TagIdNameId{
									Tag:      t,
									Category: vmCtx.VM.Namespace,
								},
							})
						}
						return ids
					}
					host := string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost)

					Expect(configSpec.VmPlacementPolicies).To(ConsistOf(
						&vimtypes.VmToVmGroupsAntiAffinity{
							SelfTag:                expectedAffinitySelfTag(vmCtx, string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution), host, []virtualmachine.LabelPair{{Key: "a", Value: "1"}, {Key: "b", Value: "2"}}),
							AntiAffinedVmGroupTags: tagIDs("vmoperator:a:1", "vmoperator:b:2"),
							PolicyStrictness:       string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution),
							PolicyTopology:         host,
						},
						&vimtypes.VmToVmGroupsAntiAffinity{
							SelfTag:                expectedAffinitySelfTag(vmCtx, string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementRequiredDuringExecution), host, []virtualmachine.LabelPair{{Key: "c", Value: "3"}, {Key: "d", Value: "4"}}),
							AntiAffinedVmGroupTags: tagIDs("vmoperator:c:3", "vmoperator:d:4"),
							PolicyStrictness:       string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementRequiredDuringExecution),
							PolicyTopology:         host,
						},
						&vimtypes.VmToVmGroupsAntiAffinity{
							SelfTag:                expectedAffinitySelfTag(vmCtx, string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution), host, []virtualmachine.LabelPair{{Key: "e", Value: "5"}, {Key: "f", Value: "6"}}),
							AntiAffinedVmGroupTags: tagIDs("vmoperator:e:5", "vmoperator:f:6"),
							PolicyStrictness:       string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution),
							PolicyTopology:         host,
						},
					))
				})
			})

			When("VMHardAffinityDuringExecution feature is enabled", func() {
				var (
					term = func(key, value, topology string) vmopv1.VMAffinityTerm {
						return vmopv1.VMAffinityTerm{
							LabelSelector: &metav1.LabelSelector{
								MatchLabels: map[string]string{key: value},
							},
							TopologyKey: topology,
						}
					}
					tagID = func(tag string) vimtypes.TagId {
						return vimtypes.TagId{
							NameId: &vimtypes.TagIdNameId{
								Tag:      tag,
								Category: vmCtx.VM.Namespace,
							},
						}
					}
					host     = string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost)
					zone     = string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone)
					reqReq   = string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementRequiredDuringExecution)
					reqPref  = string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution)
					prefPref = string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution)
				)

				BeforeEach(func() {
					pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
						config.Features.VMAffinityDuringExecution = true
						config.Features.VMHardAffinityDuringExecution = true
					})
				})

				Context("host affinity terms for every strictness", func() {
					BeforeEach(func() {
						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAffinity: &vmopv1.VMAffinitySpec{
								RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
									term("a", "1", corev1.LabelHostname),
									term("b", "2", corev1.LabelHostname),
								},
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									term("c", "3", corev1.LabelHostname),
								},
								PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									term("d", "4", corev1.LabelHostname),
								},
							},
						}
					})

					It("creates one VmVmAffinity policy per tag", func() {
						Expect(configSpec.VmPlacementPolicies).To(ConsistOf(
							&vimtypes.VmVmAffinity{AffinedVmsTag: tagID("vmoperator:a:1"), PolicyStrictness: reqReq, PolicyTopology: host},
							&vimtypes.VmVmAffinity{AffinedVmsTag: tagID("vmoperator:b:2"), PolicyStrictness: reqReq, PolicyTopology: host},
							&vimtypes.VmVmAffinity{AffinedVmsTag: tagID("vmoperator:c:3"), PolicyStrictness: reqPref, PolicyTopology: host},
							&vimtypes.VmVmAffinity{AffinedVmsTag: tagID("vmoperator:d:4"), PolicyStrictness: prefPref, PolicyTopology: host},
						))
					})
				})

				Context("zone terms for every strictness", func() {
					BeforeEach(func() {
						pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
							config.Features.VMPlacementPolicies = true
						})
						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAffinity: &vmopv1.VMAffinitySpec{
								RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
									term("a", "1", corev1.LabelTopologyZone),
								},
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									term("b", "2", corev1.LabelTopologyZone),
								},
							},
							VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
								RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
									term("c", "3", corev1.LabelTopologyZone),
									term("d", "4", corev1.LabelTopologyZone),
								},
								PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									term("e", "5", corev1.LabelTopologyZone),
								},
							},
						}
					})

					It("creates VmVmAffinity and grouped anti-affinity zone policies", func() {
						Expect(configSpec.VmPlacementPolicies).To(ConsistOf(
							&vimtypes.VmVmAffinity{AffinedVmsTag: tagID("vmoperator:a:1"), PolicyStrictness: reqReq, PolicyTopology: zone},
							&vimtypes.VmVmAffinity{AffinedVmsTag: tagID("vmoperator:b:2"), PolicyStrictness: reqPref, PolicyTopology: zone},
							&vimtypes.VmToVmGroupsAntiAffinity{
								SelfTag:                expectedAffinitySelfTag(vmCtx, reqReq, zone, []virtualmachine.LabelPair{{Key: "c", Value: "3"}, {Key: "d", Value: "4"}}),
								AntiAffinedVmGroupTags: []vimtypes.TagId{tagID("vmoperator:c:3"), tagID("vmoperator:d:4")},
								PolicyStrictness:       reqReq,
								PolicyTopology:         zone,
							},
							&vimtypes.VmToVmGroupsAntiAffinity{
								SelfTag:                expectedAffinitySelfTag(vmCtx, prefPref, zone, []virtualmachine.LabelPair{{Key: "e", Value: "5"}}),
								AntiAffinedVmGroupTags: []vimtypes.TagId{tagID("vmoperator:e:5")},
								PolicyStrictness:       prefPref,
								PolicyTopology:         zone,
							},
						))
					})
				})

				Context("VM labels referenced only by required-required terms", func() {
					BeforeEach(func() {
						vmCtx.VM.Labels = map[string]string{"a": "1", "unused": "x"}
						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAffinity: &vmopv1.VMAffinitySpec{
								RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
									term("a", "1", corev1.LabelHostname),
								},
							},
							VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
								RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
									term("b", "2", corev1.LabelHostname),
								},
							},
						}
					})

					It("adds the referenced VM label, AF hash, and requester self tag", func() {
						self := expectedAffinitySelfTag(vmCtx, reqReq, host, []virtualmachine.LabelPair{{Key: "b", Value: "2"}})
						assertVMTags(configSpec, []string{
							"vmoperator:a:1",
							"vmoperator:af-rds-rde-host-85da2b053abf2948-a:1",
							self.NameId.Tag,
						}, vmCtx.VM.Namespace)
					})
				})

				Context("host anti-affinity with no matching tags", func() {
					BeforeEach(func() {
						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
								RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
									{TopologyKey: corev1.LabelHostname},
								},
							},
						}
					})

					It("produces no policies", func() {
						Expect(configSpec.VmPlacementPolicies).To(BeEmpty())
					})
				})
			})

			When("VMHardAffinityDuringExecution feature is disabled", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
						config.Features.VMAffinityDuringExecution = true
						config.Features.VMHardAffinityDuringExecution = false
					})

					vmCtx.VM.Labels = map[string]string{"a": "1"}
					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAffinity: &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{"a": "1"},
									},
									TopologyKey: corev1.LabelHostname,
								},
							},
						},
						VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{"b": "2"},
									},
									TopologyKey: corev1.LabelHostname,
								},
							},
						},
					}
				})

				It("ignores requiredDuringExecution terms", func() {
					Expect(configSpec.VmPlacementPolicies).To(BeEmpty())
					Expect(configSpec.TagSpecs).To(BeEmpty())
				})
			})

			When("VMAffinityDuringExecution feature is disabled", func() {
				Context("host topology affinity terms are ignored", func() {
					BeforeEach(func() {
						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAffinity: &vmopv1.VMAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"component": "web",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
								},
								PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"environment": "prod",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
								},
							},
						}
					})

					It("produces no placement policies", func() {
						Expect(configSpec.VmPlacementPolicies).To(BeEmpty())
						assertVMTags(configSpec, []string{}, vmCtx.VM.Namespace)
					})
				})

				Context("host topology anti-affinity terms are ignored", func() {
					BeforeEach(func() {
						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"component": "web",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
								},
								PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"environment": "prod",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
								},
							},
						}
					})

					It("produces no placement policies", func() {
						Expect(configSpec.VmPlacementPolicies).To(BeEmpty())

						// Tagspecs are empty as VM does not have relevant labels.
						assertVMTags(configSpec, []string{}, vmCtx.VM.Namespace)
					})
				})

				Context("mixed zone and host topology terms only produce zone policies", func() {
					BeforeEach(func() {
						vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"zone-label": "zone-value",
											},
										},
										TopologyKey: corev1.LabelTopologyZone,
									},
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"host-label": "host-value",
											},
										},
										TopologyKey: corev1.LabelHostname,
									},
								},
							},
						}
					})

					It("creates only the zone topology policy", func() {
						Expect(configSpec.VmPlacementPolicies).To(HaveLen(1))

						policy, ok := configSpec.VmPlacementPolicies[0].(*vimtypes.VmToVmGroupsAntiAffinity)
						Expect(ok).To(BeTrue())
						Expect(policy.PolicyTopology).To(Equal(string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone)))
						Expect(policy.AntiAffinedVmGroupTags).To(ConsistOf(vimtypes.TagId{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "zone-label:zone-value",
								Category: vmCtx.VM.Namespace,
							},
						}))

						// Tagspecs are empty as VM does not have relevant labels.
						assertVMTags(configSpec, []string{}, vmCtx.VM.Namespace)
					})
				})
			})

			Context("with simple MatchLabels case", func() {
				BeforeEach(func() {
					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"tier":        "frontend",
											"environment": "prod",
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
					}
				})

				It("creates a policy with correct anti-affinity labels and VM tags", func() {
					Expect(configSpec.VmPlacementPolicies).To(HaveLen(1))

					policy, ok := configSpec.VmPlacementPolicies[0].(*vimtypes.VmToVmGroupsAntiAffinity)
					Expect(ok).To(BeTrue())

					// Validate AntiAffinedVmGroupTags contains selector labels
					expectedAntiAffinityLabels := []vimtypes.TagId{
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "tier:frontend",
								Category: vmCtx.VM.Namespace,
							},
						},
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "environment:prod",
								Category: vmCtx.VM.Namespace,
							},
						},
					}
					Expect(policy.AntiAffinedVmGroupTags).To(ConsistOf(expectedAntiAffinityLabels))

					Expect(policy.PolicyStrictness).To(Equal(string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution)))
					Expect(policy.PolicyTopology).To(Equal(string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone)))

					// Tagspecs are empty as VM does not have relevant labels.
					assertVMTags(configSpec, []string{}, vmCtx.VM.Namespace)
				})
			})

			Context("with MatchExpressions multiple values", func() {
				BeforeEach(func() {
					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "tier",
												Operator: metav1.LabelSelectorOpIn,
												Values:   []string{"frontend", "backend", "middleware"},
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
					}
				})

				It("creates a policy with expanded labels from MatchExpressions", func() {
					Expect(configSpec.VmPlacementPolicies).To(HaveLen(1))

					policy, ok := configSpec.VmPlacementPolicies[0].(*vimtypes.VmToVmGroupsAntiAffinity)
					Expect(ok).To(BeTrue())

					// Validate AntiAffinedVmGroupTags contains all expanded labels.
					expectedAntiAffinityLabels := []vimtypes.TagId{
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "tier:frontend",
								Category: vmCtx.VM.Namespace,
							},
						},
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "tier:backend",
								Category: vmCtx.VM.Namespace,
							},
						},
						{
							NameId: &vimtypes.TagIdNameId{
								Tag:      "tier:middleware",
								Category: vmCtx.VM.Namespace,
							},
						},
					}
					Expect(policy.AntiAffinedVmGroupTags).To(ConsistOf(expectedAntiAffinityLabels))

					Expect(policy.PolicyStrictness).To(Equal(string(vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution)))
					Expect(policy.PolicyTopology).To(Equal(string(vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone)))

					// Tagspecs are empty as VM does not have relevant labels.
					assertVMTags(configSpec, []string{}, vmCtx.VM.Namespace)
				})
			})

			Context("with invalid label selector", func() {
				BeforeEach(func() {
					vmCtx.VM.Spec.Affinity = &vmopv1.AffinitySpec{
						VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "tier",
												Operator: metav1.LabelSelectorOpNotIn, // Unsupported operator
												Values:   []string{"frontend"},
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						},
					}
				})

				It("creates a minimal policy with VM tags but no anti-affinity rules", func() {
					Expect(configSpec.VmPlacementPolicies).To(BeEmpty())

					// VM tags are empty as selector was invalid.
					assertVMTags(configSpec, []string{}, vmCtx.VM.Namespace)
				})
			})
		})
	})
})

var _ = Describe("ConfigSpecFromVMClassDevices", func() {

	var (
		vmClassSpec *vmopv1.VirtualMachineClassSpec
		configSpec  vimtypes.VirtualMachineConfigSpec
	)

	Context("when Class specifies GPU/DDPIO in Hardware", func() {

		BeforeEach(func() {
			vmClassSpec = &vmopv1.VirtualMachineClassSpec{}

			vmClassSpec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
				Default: []vmopv1.VGPUDevice{{
					Name:        "gpu0",
					ProfileName: "createplacementspec-profile",
				}},
			}

			vmClassSpec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
				Default: []vmopv1.DynamicDirectPathIODevice{{
					Name:        "ddpio0",
					VendorID:    20,
					DeviceID:    30,
					CustomLabel: "createplacementspec-label",
				}},
			}
		})

		JustBeforeEach(func() {
			configSpec = virtualmachine.ConfigSpecFromVMClassDevices(vmClassSpec)
		})

		When("the class has no device policies", func() {
			BeforeEach(func() {
				vmClassSpec.Hardware.VGPUs = nil
				vmClassSpec.Hardware.DynamicDirectPathIODevices = nil
			})

			It("Returns an empty ConfigSpec", func() {
				Expect(configSpec.DeviceChange).To(BeEmpty())
			})
		})

		When("the class has constraints but no default devices", func() {
			BeforeEach(func() {
				vmClassSpec.Hardware.VGPUs = &vmopv1.VGPUDeviceListPolicy{
					Count:   &vmopv1.CountRange{Min: ptr.To[int32](1)},
					Allowed: &[]vmopv1.VGPUDeviceAllowed{{VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("*")}}},
					Denied:  []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To("denied")}},
				}
				vmClassSpec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
					Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{{
						DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{VendorID: ptr.To[int64](20)},
					}},
				}
			})

			It("Adds no devices", func() {
				Expect(configSpec.DeviceChange).To(BeEmpty())
			})
		})

		When("the class has several devices of one identity", func() {
			BeforeEach(func() {
				vmClassSpec.Hardware.VGPUs.Default = []vmopv1.VGPUDevice{
					{Name: "gpu0", ProfileName: "same-profile"},
					{Name: "gpu1", ProfileName: "same-profile"},
				}
				vmClassSpec.Hardware.DynamicDirectPathIODevices.Default = []vmopv1.DynamicDirectPathIODevice{
					{Name: "ddpio0", VendorID: 20, DeviceID: 30},
					{Name: "ddpio1", VendorID: 20, DeviceID: 30},
					{Name: "ddpio2", VendorID: 20, DeviceID: 30, CustomLabel: "other-label"},
				}
			})

			It("Adds one device for each item with distinct keys", func() {
				Expect(configSpec.DeviceChange).To(HaveLen(5))

				keys := map[int32]struct{}{}
				var vgpus, labels []string
				for _, change := range configSpec.DeviceChange {
					dev := change.GetVirtualDeviceConfigSpec().Device.GetVirtualDevice()
					keys[dev.Key] = struct{}{}
					switch backing := dev.Backing.(type) {
					case *vimtypes.VirtualPCIPassthroughVmiopBackingInfo:
						vgpus = append(vgpus, backing.Vgpu)
					case *vimtypes.VirtualPCIPassthroughDynamicBackingInfo:
						labels = append(labels, backing.CustomLabel)
					}
				}
				Expect(keys).To(HaveLen(5))
				Expect(vgpus).To(Equal([]string{"same-profile", "same-profile"}))
				Expect(labels).To(Equal([]string{"", "", "other-label"}))
			})
		})

		It("Returns expected ConfigSpec", func() {
			Expect(configSpec).ToNot(BeNil())
			Expect(configSpec.DeviceChange).To(HaveLen(2)) // One each for GPU an DDPIO above

			dSpec1 := configSpec.DeviceChange[0].GetVirtualDeviceConfigSpec()
			dev1, ok := dSpec1.Device.(*vimtypes.VirtualPCIPassthrough)
			Expect(ok).To(BeTrue())
			pciDev1 := dev1.GetVirtualDevice()
			pciBacking1, ok1 := pciDev1.Backing.(*vimtypes.VirtualPCIPassthroughVmiopBackingInfo)
			Expect(ok1).To(BeTrue())
			Expect(pciBacking1.Vgpu).To(Equal(vmClassSpec.Hardware.VGPUs.Default[0].ProfileName))

			dSpec2 := configSpec.DeviceChange[1].GetVirtualDeviceConfigSpec()
			dev2, ok2 := dSpec2.Device.(*vimtypes.VirtualPCIPassthrough)
			Expect(ok2).To(BeTrue())
			pciDev2 := dev2.GetVirtualDevice()
			pciBacking2, ok2 := pciDev2.Backing.(*vimtypes.VirtualPCIPassthroughDynamicBackingInfo)
			Expect(ok2).To(BeTrue())
			Expect(pciBacking2.AllowedDevice[0].DeviceId).To(BeEquivalentTo(vmClassSpec.Hardware.DynamicDirectPathIODevices.Default[0].DeviceID))
			Expect(pciBacking2.AllowedDevice[0].VendorId).To(BeEquivalentTo(vmClassSpec.Hardware.DynamicDirectPathIODevices.Default[0].VendorID))
			Expect(pciBacking2.CustomLabel).To(Equal(vmClassSpec.Hardware.DynamicDirectPathIODevices.Default[0].CustomLabel))
		})
	})
})

var _ = Describe("ClassConfigSpecFromClassSpec", func() {
	It("renders advanced defaults into the ConfigSpec and leaves changeTrackingEnabled raw", func() {
		ctx := pkgcfg.NewContextWithDefaultConfig()
		class := &vmopv1.VirtualMachineClassSpec{
			ConfigSpec: json.RawMessage(`{"changeTrackingEnabled":true,"annotation":"keep"}`),
			Advanced: &vmopv1.VirtualMachineClassAdvancedPolicy{
				PreferHTEnabled:   &vmopv1.BoolPolicy{Default: ptr.To(true)},
				PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Default: ptr.To([]int32{0, 2})},
				ExtraConfig: &vmopv1.ExtraConfigListPolicy{Default: []vmopv1common.KeyValuePair{
					{Key: "example.class", Value: "retained"},
				}},
			},
		}
		config, err := virtualmachine.ClassConfigSpecFromClassSpec(ctx, class)
		Expect(err).NotTo(HaveOccurred())
		Expect(config.Annotation).To(Equal("keep"))
		Expect(config.ChangeTrackingEnabled).To(HaveValue(BeTrue()))
		extra := map[string]interface{}{}
		for _, entry := range config.ExtraConfig {
			v := entry.GetOptionValue()
			extra[v.Key] = v.Value
		}
		Expect(extra).To(HaveKeyWithValue("numa.vcpu.preferHT", "TRUE"))
		Expect(extra).To(HaveKeyWithValue("numa.nodeAffinity", "0,2"))
		Expect(extra).To(HaveKeyWithValue("example.class", "retained"))
	})

	It("renders nothing for advanced policies without a default", func() {
		ctx := pkgcfg.NewContextWithDefaultConfig()
		class := &vmopv1.VirtualMachineClassSpec{
			ConfigSpec: json.RawMessage(`{"annotation":"keep"}`),
			Advanced: &vmopv1.VirtualMachineClassAdvancedPolicy{
				PreferHTEnabled:   &vmopv1.BoolPolicy{AllowOverride: ptr.To(true)},
				PNUMANodeAffinity: &vmopv1.Int32ListPolicy{Allowed: &[]int32{0, 1}},
				ExtraConfig:       &vmopv1.ExtraConfigListPolicy{Denied: []vmopv1.ExtraConfigMatcher{{Key: ptr.To("example.*")}}},
			},
		}
		config, err := virtualmachine.ClassConfigSpecFromClassSpec(ctx, class)
		Expect(err).NotTo(HaveOccurred())
		Expect(config.ExtraConfig).To(BeEmpty())
	})

	It("preserves raw ConfigSpec device precedence over typed defaults", func() {
		classConfig := vimtypes.VirtualMachineConfigSpec{
			Annotation: "class annotation",
			DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
				&vimtypes.VirtualDeviceConfigSpec{
					Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
					Device: &vimtypes.VirtualPCIPassthrough{
						VirtualDevice: vimtypes.VirtualDevice{
							Key:     -100,
							Backing: &vimtypes.VirtualPCIPassthroughVmiopBackingInfo{Vgpu: "raw-profile"},
						},
					},
				},
			},
		}
		raw, err := pkgutil.MarshalConfigSpecToJSON(classConfig)
		Expect(err).ToNot(HaveOccurred())

		vgpuDefault := []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "profile"}}
		ddpioDefault := []vmopv1.DynamicDirectPathIODevice{{Name: "ddpio0", VendorID: 20, DeviceID: 30}}
		classSpec := vmopv1.VirtualMachineClassSpec{
			ConfigSpec: raw,
			Hardware: vmopv1.VirtualMachineClassHardware{
				VGPUs:                      &vmopv1.VGPUDeviceListPolicy{Default: vgpuDefault},
				DynamicDirectPathIODevices: &vmopv1.DynamicDirectPathIODeviceListPolicy{Default: ddpioDefault},
			},
		}

		got, err := virtualmachine.ClassConfigSpecFromClassSpec(context.Background(), &classSpec)
		Expect(err).ToNot(HaveOccurred())
		Expect(got.Annotation).To(Equal(classConfig.Annotation))
		Expect(got.DeviceChange).To(Equal(classConfig.DeviceChange))
	})
})

var _ = Describe("CalculateAffinityOpts", func() {
	var (
		vm    *vmopv1.VirtualMachine
		vmCtx pkgctx.VirtualMachineContext
	)

	BeforeEach(func() {
		vm = builder.DummyVirtualMachine()
		vm.Name = "test-vm"

		vmCtx = pkgctx.VirtualMachineContext{
			Context: pkgcfg.NewContext(),
			Logger:  suite.GetLogger().WithValues("vmName", vm.GetName()),
			VM:      vm,
		}
	})

	Describe("Feature flag combinations", func() {
		When("both flags are disabled", func() {
			It("should disable both host and zone rules", func() {
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.VMPlacementPolicies = false
					config.Features.VMAffinityDuringExecution = false
				})

				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
				Expect(constraints.ConfigureHostRules).To(BeFalse())
				Expect(constraints.ConfigureZoneRules).To(BeFalse())
			})
		})

		When("only VMPlacementPolicies is enabled", func() {
			It("should enable only zone rules", func() {
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.VMPlacementPolicies = true
					config.Features.VMAffinityDuringExecution = false
				})

				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
				Expect(constraints.ConfigureHostRules).To(BeFalse())
				Expect(constraints.ConfigureZoneRules).To(BeTrue())
			})
		})

		When("only VMAffinityDuringExecution is enabled", func() {
			It("should enable only host rules", func() {
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.VMPlacementPolicies = false
					config.Features.VMAffinityDuringExecution = true
				})

				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
				Expect(constraints.ConfigureHostRules).To(BeTrue())
				Expect(constraints.ConfigureZoneRules).To(BeFalse())
			})
		})

		When("both flags are enabled", func() {
			It("should enable both host and zone rules", func() {
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.VMPlacementPolicies = true
					config.Features.VMAffinityDuringExecution = true
				})

				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
				Expect(constraints.ConfigureHostRules).To(BeTrue())
				Expect(constraints.ConfigureZoneRules).To(BeTrue())
			})
		})
	})

	Describe("VKS node detection", func() {
		When("VM has CAPI labels (VKS node)", func() {
			BeforeEach(func() {
				// Add CAPI labels to make it a VKS node VM
				vm.Labels = map[string]string{
					kubeutil.CAPWClusterRoleLabelKey: "control-plane",
				}
			})

			It("should disable host rules but allow zone rules when it has no zone label", func() {
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.VMPlacementPolicies = true
					config.Features.VMAffinityDuringExecution = true
				})

				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
				Expect(constraints.ConfigureHostRules).To(BeFalse(), "VKS node VMs should disable host rules")
				Expect(constraints.ConfigureZoneRules).To(BeTrue(), "VKS node VMs without a zone label are not yet zone-constrained")
			})

			It("should allow zone rules when VMPlacementPolicies is enabled and VMAffinityDuringExecution is disabled", func() {
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.VMPlacementPolicies = true
					config.Features.VMAffinityDuringExecution = false
				})

				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
				Expect(constraints.ConfigureHostRules).To(BeFalse())
				Expect(constraints.ConfigureZoneRules).To(BeTrue(), "VKS node VMs without a zone label are not yet zone-constrained")
			})

			When("the VM also has a zone label", func() {
				BeforeEach(func() {
					vm.Labels[corev1.LabelTopologyZone] = "zone-a"
				})

				It("should disable both host and zone rules when VMAffinityDuringExecution is enabled", func() {
					pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
						config.Features.VMPlacementPolicies = true
						config.Features.VMAffinityDuringExecution = true
					})

					constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
					Expect(constraints.ConfigureHostRules).To(BeFalse(), "VKS node VMs should disable host rules")
					Expect(constraints.ConfigureZoneRules).To(BeFalse(), "zone-labeled VKS node VMs are already zone-constrained")
				})

				It("should disable zone rules even when VMAffinityDuringExecution is disabled", func() {
					pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
						config.Features.VMPlacementPolicies = true
						config.Features.VMAffinityDuringExecution = false
					})

					constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
					Expect(constraints.ConfigureHostRules).To(BeFalse())
					Expect(constraints.ConfigureZoneRules).To(BeFalse(), "zone-labeled VKS node VMs are already zone-constrained")
				})
			})
		})

		When("VM does not have CAPI labels (regular VM)", func() {
			BeforeEach(func() {
				vm.Labels = map[string]string{
					"app": "test-app",
				}
			})

			It("should allow host rules when VMAffinityDuringExecution is enabled", func() {
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.VMPlacementPolicies = true
					config.Features.VMAffinityDuringExecution = true
				})

				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
				Expect(constraints.ConfigureHostRules).To(BeTrue(), "Regular VMs should allow host rules")
				Expect(constraints.ConfigureZoneRules).To(BeTrue())
			})
		})
	})

	Describe("Workflow context", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
				config.Features.VMPlacementPolicies = true
				config.Features.VMAffinityDuringExecution = true
			})
		})

		When("isPlacement is false (creation workflow)", func() {
			It("should disable zone rules regardless of feature flags", func() {
				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, false, nil)
				Expect(constraints.ConfigureHostRules).To(BeTrue(), "Host rules should still be enabled during creation")
				Expect(constraints.ConfigureZoneRules).To(BeFalse(), "Zone rules should be disabled during VM creation")
			})
		})

		When("isPlacement is true (placement workflow)", func() {
			It("should allow zone rules when VMPlacementPolicies is enabled", func() {
				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
				Expect(constraints.ConfigureHostRules).To(BeTrue())
				Expect(constraints.ConfigureZoneRules).To(BeTrue(), "Zone rules should be enabled during placement")
			})
		})
	})

	Describe("VMHardAffinityDuringExecution", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
				config.Features.VMPlacementPolicies = true
				config.Features.VMAffinityDuringExecution = true
				config.Features.VMHardAffinityDuringExecution = true
			})
		})

		DescribeTable("should enable required-during-execution terms, hashed tags, and tag prefix",
			func(isPlacement bool) {
				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, isPlacement, nil)
				Expect(constraints.ConfigureRequiredDuringExecution).To(BeTrue())
				Expect(constraints.ConfigureHashedTags).To(BeTrue())
				Expect(constraints.ConfigureTagPrefix).To(BeTrue())
			},
			Entry("during creation", false),
			Entry("during placement", true),
		)

		It("should disable required-during-execution terms, hashed tags, and tag prefix when the feature is off", func() {
			pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
				config.Features.VMHardAffinityDuringExecution = false
			})
			constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
			Expect(constraints.ConfigureRequiredDuringExecution).To(BeFalse())
			Expect(constraints.ConfigureHashedTags).To(BeFalse())
			Expect(constraints.ConfigureTagPrefix).To(BeFalse())
		})

		It("should allow zone rules during creation", func() {
			constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, false, nil)
			Expect(constraints.ConfigureHostRules).To(BeTrue())
			Expect(constraints.ConfigureZoneRules).To(BeTrue())
		})

		It("should allow zone rules during placement", func() {
			constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
			Expect(constraints.ConfigureHostRules).To(BeTrue())
			Expect(constraints.ConfigureZoneRules).To(BeTrue())
		})

		It("should keep zone rules for a VM with a zone label", func() {
			vm.Labels = map[string]string{corev1.LabelTopologyZone: "zone-a"}
			constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
			Expect(constraints.ConfigureHostRules).To(BeTrue())
			Expect(constraints.ConfigureZoneRules).To(BeTrue())
		})

		It("should still disable zone rules when VMPlacementPolicies is disabled", func() {
			pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
				config.Features.VMPlacementPolicies = false
			})
			constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, false, nil)
			Expect(constraints.ConfigureZoneRules).To(BeFalse())
		})

		DescribeTable("should enable all rules for a VKS node",
			func(label string, isPlacement, hasZoneLabel bool) {
				vm.Labels = map[string]string{label: "worker"}
				if hasZoneLabel {
					vm.Labels[corev1.LabelTopologyZone] = "zone-a"
				}
				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, isPlacement, nil)
				Expect(constraints.ConfigureHostRules).To(BeTrue())
				Expect(constraints.ConfigureZoneRules).To(BeTrue())
			},
			Entry("CAPW create", kubeutil.CAPWClusterRoleLabelKey, false, false),
			Entry("CAPW placement", kubeutil.CAPWClusterRoleLabelKey, true, false),
			Entry("CAPW zone label", kubeutil.CAPWClusterRoleLabelKey, true, true),
			Entry("CAPV create", kubeutil.CAPVClusterRoleLabelKey, false, false),
			Entry("CAPV placement", kubeutil.CAPVClusterRoleLabelKey, true, false),
			Entry("CAPV zone label", kubeutil.CAPVClusterRoleLabelKey, true, true),
		)

		It("should still honor disabled base capabilities for a VKS node", func() {
			vm.Labels = map[string]string{kubeutil.CAPWClusterRoleLabelKey: "worker"}
			pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
				config.Features.VMPlacementPolicies = false
				config.Features.VMAffinityDuringExecution = false
			})
			constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
			Expect(constraints.ConfigureHostRules).To(BeFalse())
			Expect(constraints.ConfigureZoneRules).To(BeFalse())
		})
	})

	Describe("Combined scenarios", func() {
		When("VKS node VM with creation workflow", func() {
			BeforeEach(func() {
				vm.Labels = map[string]string{
					kubeutil.CAPWClusterRoleLabelKey: "worker",
				}
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.VMPlacementPolicies = true
					config.Features.VMAffinityDuringExecution = true
				})
			})

			It("should disable both host and zone rules", func() {
				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, false, nil)
				Expect(constraints.ConfigureHostRules).To(BeFalse(), "VKS nodes should disable host rules")
				Expect(constraints.ConfigureZoneRules).To(BeFalse(), "Creation workflow should disable zone rules")
			})
		})

		When("VKS node VM with placement workflow", func() {
			BeforeEach(func() {
				vm.Labels = map[string]string{
					kubeutil.CAPWClusterRoleLabelKey: "worker",
				}
				pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
					config.Features.VMPlacementPolicies = true
					config.Features.VMAffinityDuringExecution = true
				})
			})

			It("should disable host rules but allow zone rules when it has no zone label", func() {
				constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
				Expect(constraints.ConfigureHostRules).To(BeFalse(), "VKS nodes should disable host rules")
				Expect(constraints.ConfigureZoneRules).To(BeTrue(), "VKS nodes without a zone label are not yet zone-constrained")
			})

			When("the VM also has a zone label", func() {
				BeforeEach(func() {
					vm.Labels[corev1.LabelTopologyZone] = "zone-a"
				})

				It("should disable both host and zone rules", func() {
					constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
					Expect(constraints.ConfigureHostRules).To(BeFalse(), "VKS nodes should disable host rules")
					Expect(constraints.ConfigureZoneRules).To(BeFalse(), "zone-labeled VKS nodes are already zone-constrained")
				})
			})
		})

		When("regular VM with different flag combinations", func() {
			When("VM does not have zone label", func() {
				BeforeEach(func() {
					vm.Labels = map[string]string{
						"app": "test-app",
					}
				})

				It("should respect feature flags during placement workflow", func() {
					testCases := []struct {
						vmPlacement  bool
						vmAffinity   bool
						expectedZone bool
						expectedHost bool
						description  string
					}{
						{false, false, false, false, "no flags enabled"},
						{true, false, true, false, "only placement enabled"},
						{false, true, false, true, "only affinity enabled"},
						{true, true, true, true, "both flags enabled"},
					}

					for _, tc := range testCases {
						pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
							config.Features.VMPlacementPolicies = tc.vmPlacement
							config.Features.VMAffinityDuringExecution = tc.vmAffinity
						})

						constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
						Expect(constraints.ConfigureHostRules).To(Equal(tc.expectedHost),
							"Host rules mismatch for case: %s", tc.description)
						Expect(constraints.ConfigureZoneRules).To(Equal(tc.expectedZone),
							"Zone rules mismatch for case: %s", tc.description)
					}
				})

				It("should disable zone rules during creation workflow regardless of flags", func() {
					testCases := []struct {
						vmPlacement  bool
						vmAffinity   bool
						expectedHost bool
						description  string
					}{
						{false, false, false, "no flags enabled"},
						{true, false, false, "only placement enabled"},
						{false, true, true, "only affinity enabled"},
						{true, true, true, "both flags enabled"},
					}

					for _, tc := range testCases {
						pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
							config.Features.VMPlacementPolicies = tc.vmPlacement
							config.Features.VMAffinityDuringExecution = tc.vmAffinity
						})

						constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, false, nil)
						Expect(constraints.ConfigureHostRules).To(Equal(tc.expectedHost),
							"Host rules mismatch for case: %s", tc.description)
						Expect(constraints.ConfigureZoneRules).To(BeFalse(),
							"Zone rules should always be false during creation for case: %s", tc.description)
					}
				})
			})

			When("VM has zone label", func() {
				BeforeEach(func() {
					vm.Labels = map[string]string{
						"app":                         "test-app",
						"topology.kubernetes.io/zone": "zone-a",
					}
				})

				It("should respect VMAffinityDuringExecution feature for zone-labeled VMs", func() {
					testCases := []struct {
						vmPlacement  bool
						vmAffinity   bool
						expectedZone bool
						expectedHost bool
						description  string
					}{
						{false, false, false, false, "no flags enabled"},
						{true, false, true, false, "only placement enabled"},
						{false, true, false, true, "only affinity enabled - zone label disables zone rules"},
						{true, true, false, true, "both flags enabled - zone label disables zone rules"},
					}

					for _, tc := range testCases {
						pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
							config.Features.VMPlacementPolicies = tc.vmPlacement
							config.Features.VMAffinityDuringExecution = tc.vmAffinity
						})

						constraints := virtualmachine.CalculateAffinityOpts(vmCtx.Context, vmCtx.VM, true, nil)
						Expect(constraints.ConfigureHostRules).To(Equal(tc.expectedHost),
							"Host rules mismatch for case: %s", tc.description)
						Expect(constraints.ConfigureZoneRules).To(Equal(tc.expectedZone),
							"Zone rules mismatch for case: %s", tc.description)
					}
				})
			})
		})
	})
})

func assertInstanceStorageDeviceChange(
	deviceChange vimtypes.BaseVirtualDeviceConfigSpec,
	expectedUnitNumber int32,
	expectedSizeGB int,
	expectedStoragePolicyID string) {

	dc := deviceChange.GetVirtualDeviceConfigSpec()
	Expect(dc.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationAdd))
	Expect(dc.FileOperation).To(Equal(vimtypes.VirtualDeviceConfigSpecFileOperationCreate))

	dev, ok := dc.Device.(*vimtypes.VirtualDisk)
	Expect(ok).To(BeTrue())
	Expect(dev.UnitNumber).ToNot(BeNil())
	Expect(*dev.UnitNumber).To(Equal(expectedUnitNumber))
	Expect(dev.CapacityInBytes).To(BeEquivalentTo(expectedSizeGB * 1024 * 1024 * 1024))

	Expect(dc.Profile).To(HaveLen(1))
	profile, ok := dc.Profile[0].(*vimtypes.VirtualMachineDefinedProfileSpec)
	Expect(ok).To(BeTrue())
	Expect(profile.ProfileId).To(Equal(expectedStoragePolicyID))
}

func findVirtualDiskDeviceChanges(configSpec vimtypes.VirtualMachineConfigSpec) []*vimtypes.VirtualDeviceConfigSpec {
	var out []*vimtypes.VirtualDeviceConfigSpec
	for _, devChange := range configSpec.DeviceChange {
		dc := devChange.GetVirtualDeviceConfigSpec()
		if _, ok := dc.Device.(*vimtypes.VirtualDisk); ok {
			out = append(out, dc)
		}
	}
	return out
}

func assertVMTags(
	configSpec vimtypes.VirtualMachineConfigSpec,
	expectedTagNames []string,
	vmNamespace string,
	tagSpecs ...vimtypes.TagSpec) {

	for _, tagName := range expectedTagNames {
		tagSpecs = append(tagSpecs, vimtypes.TagSpec{
			ArrayUpdateSpec: vimtypes.ArrayUpdateSpec{
				Operation: vimtypes.ArrayUpdateOperationAdd,
			},
			Id: vimtypes.TagId{
				NameId: &vimtypes.TagIdNameId{
					Tag:      tagName,
					Category: vmNamespace,
				},
			},
		})
	}
	Expect(configSpec.TagSpecs).To(ConsistOf(tagSpecs))
}

// expectedAffinitySelfTag derives a placement expectation using the policy hash
// contract, which has separate fixed-vector tests.
func expectedAffinitySelfTag(vmCtx pkgctx.VirtualMachineContext, strictness, topology string, pairs []virtualmachine.LabelPair) vimtypes.TagId {
	GinkgoHelper()
	policyHash, err := virtualmachine.NewAffinityPolicyHash(
		virtualmachine.AffinityPolicyTypeGroupedAntiAffinity,
		vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness(strictness),
		vimtypes.VmPlacementPolicyVmPlacementPolicyTopology(topology), pairs)
	Expect(err).NotTo(HaveOccurred())
	return vimtypes.TagId{NameId: &vimtypes.TagIdNameId{Tag: policyHash.TagName, Category: vmCtx.VM.Namespace}}
}

var _ = Describe("Typed class compute configuration", Label(testlabels.API), func() {
	It("uses the shared projection and preserves raw unrelated values", func() {
		spec := &vmopv1.VirtualMachineClassSpec{
			ConfigSpec:     []byte(`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep","cpuHotRemoveEnabled":true,"virtualNuma":{"exposeVnumaOnCpuHotadd":true},"flags":{"vvtdEnabled":true}}`),
			CPUAdvanced:    &vmopv1.VirtualMachineClassCPUAdvancedPolicy{IOMMUEnabled: vmopv1.FixedClassBool(false)},
			MemoryAdvanced: &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(true)},
		}
		actual, err := virtualmachine.ClassConfigSpecFromClassSpec(context.Background(), spec)
		Expect(err).NotTo(HaveOccurred())
		Expect(actual.Annotation).To(Equal("keep"))
		// The CPU hot-remove flag has no typed field, so it stays raw.
		Expect(actual.CpuHotRemoveEnabled).To(Equal(ptr.To(true)))
		Expect(actual.Flags.VvtdEnabled).To(Equal(ptr.To(false)))
		Expect(actual.MemoryHotAddEnabled).To(Equal(ptr.To(true)))
		Expect(actual.VirtualNuma.ExposeVnumaOnCpuHotadd).To(Equal(ptr.To(true)))
	})
})

var _ = Describe("Class vNUMA for the VM's CPU count", Label(testlabels.API), func() {
	var (
		vm    *vmopv1.VirtualMachine
		vmCtx pkgctx.VirtualMachineContext
		spec  vmopv1.VirtualMachineClassSpec
	)

	BeforeEach(func() {
		vm = builder.DummyVirtualMachine()
		vm.Spec.Resources = nil
		vm.Spec.CPUAdvanced = nil
		vmCtx = pkgctx.VirtualMachineContext{
			Context: pkgcfg.NewContext(),
			Logger:  suite.GetLogger().WithValues("vmName", vm.GetName()),
			VM:      vm,
		}
		pkgcfg.SetContext(vmCtx, func(c *pkgcfg.Config) { c.Features.VMServiceClasslessVM = true })

		// Class cpu 4 with two nodes projects two cores per node.
		spec = vmopv1.VirtualMachineClassSpec{
			CPU: vmopv1.FixedClassResource(resource.MustParse("4")),
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
				Topology: &vmopv1.VirtualMachineClassCPUTopologyPolicy{
					CoresPerSocket: vmopv1.FixedClassInt(2),
					VNUMANodeCount: vmopv1.FixedClassInt(2),
				},
			},
		}
	})

	coresPerNode := func() *int32 {
		GinkgoHelper()
		classConfigSpec, err := virtualmachine.ClassConfigSpecFromClassSpec(vmCtx, &spec)
		Expect(err).ToNot(HaveOccurred())
		out := virtualmachine.CreateConfigSpec(vmCtx, classConfigSpec, spec, vmopv1.VirtualMachineImageStatus{})
		if out.VirtualNuma == nil {
			return nil
		}
		return out.VirtualNuma.CoresPerNumaNode
	}

	setVMCPU := func(cpu string) {
		q := resource.MustParse(cpu)
		vm.Spec.CPU = &q
	}

	It("keeps the class cores per node when the VM sets no CPU count", func() {
		Expect(coresPerNode()).To(HaveValue(BeEquivalentTo(2)))
	})

	It("keeps the class cores per node when the VM CPU count equals the class's", func() {
		setVMCPU("4")
		Expect(coresPerNode()).To(HaveValue(BeEquivalentTo(2)))
	})

	It("keeps the node count for a VM with its own CPU count", func() {
		setVMCPU("8")
		Expect(coresPerNode()).To(HaveValue(BeEquivalentTo(4)))
	})

	It("leaves vNUMA to vSphere when the VM CPU count does not divide by the node count", func() {
		setVMCPU("6")
		spec.CPUAdvanced.Topology.VNUMANodeCount = vmopv1.FixedClassInt(4)
		spec.CPUAdvanced.Topology.CoresPerSocket = vmopv1.FixedClassInt(1)
		spec.CPU = vmopv1.FixedClassResource(resource.MustParse("8"))
		Expect(coresPerNode()).To(BeNil())
	})

	It("leaves vNUMA to vSphere when the cores per node do not fit the cores per socket", func() {
		// Class cpu 4, two cores per socket, two nodes; the VM's six CPUs give
		// three cores per node, which neither divides nor is divided by two.
		setVMCPU("6")
		Expect(coresPerNode()).To(BeNil())
	})

	It("checks the VM's own cores per socket even when its CPU count is the class's", func() {
		// Class cpu 8 with two nodes gives four cores per node; a VM that keeps
		// cpu 8 but sets three cores per socket cannot use it.
		spec.CPU = vmopv1.FixedClassResource(resource.MustParse("8"))
		setVMCPU("8")
		vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
			Topology: &vmopv1.VirtualMachineCPUTopologySpec{CoresPerSocket: ptr.To(int32(3))},
		}
		Expect(coresPerNode()).To(BeNil())
	})

	It("checks the VM's own cores per socket when the VM sets no CPU count", func() {
		spec.CPU = vmopv1.FixedClassResource(resource.MustParse("8"))
		vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
			Topology: &vmopv1.VirtualMachineCPUTopologySpec{CoresPerSocket: ptr.To(int32(3))},
		}
		Expect(coresPerNode()).To(BeNil())
	})

	It("uses the VM's own cores per socket when it sets one", func() {
		setVMCPU("6")
		vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
			Topology: &vmopv1.VirtualMachineCPUTopologySpec{CoresPerSocket: ptr.To(int32(3))},
		}
		Expect(coresPerNode()).To(HaveValue(BeEquivalentTo(3)))
	})

	It("does not touch a VM that sets its own node count", func() {
		setVMCPU("8")
		vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
			Topology: &vmopv1.VirtualMachineCPUTopologySpec{VNUMANodeCount: ptr.To(int32(2))},
		}
		Expect(coresPerNode()).To(HaveValue(BeEquivalentTo(2)))
	})

	It("does nothing without the classless VM capability", func() {
		pkgcfg.SetContext(vmCtx, func(c *pkgcfg.Config) { c.Features.VMServiceClasslessVM = false })
		setVMCPU("8")
		Expect(coresPerNode()).To(HaveValue(BeEquivalentTo(2)))
	})
})

var _ = Describe("Class hardware devices with typed presets", Label(testlabels.API), func() {
	vGPUs := &vmopv1.VGPUDeviceListPolicy{
		Default: []vmopv1.VGPUDevice{{Name: "vgpu-0", ProfileName: "profile-a"}},
	}

	It("adds class devices and applies typed presets when the class has no raw ConfigSpec", func() {
		spec := &vmopv1.VirtualMachineClassSpec{
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(true)},
		}
		spec.Hardware.VGPUs = vGPUs.DeepCopy()
		actual, err := virtualmachine.ClassConfigSpecFromClassSpec(context.Background(), spec)
		Expect(err).NotTo(HaveOccurred())
		Expect(actual.CpuHotAddEnabled).To(Equal(ptr.To(true)))
		Expect(actual.DeviceChange).NotTo(BeEmpty())
	})

	It("does not add class devices when the class has a raw ConfigSpec", func() {
		spec := &vmopv1.VirtualMachineClassSpec{
			ConfigSpec:  []byte(`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep"}`),
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(true)},
		}
		spec.Hardware.VGPUs = vGPUs.DeepCopy()
		actual, err := virtualmachine.ClassConfigSpecFromClassSpec(context.Background(), spec)
		Expect(err).NotTo(HaveOccurred())
		Expect(actual.CpuHotAddEnabled).To(Equal(ptr.To(true)))
		Expect(actual.DeviceChange).To(BeEmpty())
	})

	It("adds class devices to a legacy class whose raw ConfigSpec held only promotable keys", func() {
		// A class like this was stored as {"cpuHotAddEnabled": true} with
		// hardware.devices. Main ignored the devices, because the raw ConfigSpec
		// was not empty; once an older write promotes the key, the raw ConfigSpec
		// is empty and the devices are added. This pins that edge case.
		spec := &vmopv1.VirtualMachineClassSpec{
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(true)},
		}
		spec.Hardware.VGPUs = vGPUs.DeepCopy()
		Expect(spec.ConfigSpec).To(BeEmpty())
		actual, err := virtualmachine.ClassConfigSpecFromClassSpec(context.Background(), spec)
		Expect(err).NotTo(HaveOccurred())
		Expect(actual.CpuHotAddEnabled).To(Equal(ptr.To(true)))
		Expect(actual.DeviceChange).NotTo(BeEmpty())
	})

	It("adds class devices when the class has no ConfigSpec content", func() {
		spec := &vmopv1.VirtualMachineClassSpec{}
		spec.Hardware.VGPUs = vGPUs.DeepCopy()
		actual, err := virtualmachine.ClassConfigSpecFromClassSpec(context.Background(), spec)
		Expect(err).NotTo(HaveOccurred())
		Expect(actual.DeviceChange).NotTo(BeEmpty())
	})
})

var _ = Describe("CreateConfigSpecForPlacement PVC disks", func() {

	var (
		vmCtx          pkgctx.VirtualMachineContext
		storageData    storage.VMStorageData
		diskPaths      map[string]string
		baseConfigSpec vimtypes.VirtualMachineConfigSpec
		configSpec     vimtypes.VirtualMachineConfigSpec
	)

	// dummyDiskKey is the key of the placement-only disk added when the VM has
	// no disks of its own.
	const dummyDiskKey = int32(-42)

	// pvcDiskChanges returns the device changes the PVC placement added. Those
	// disks carry no device key, since a disk does not need one: keys are only
	// needed so that a child device can name the controller it belongs to.
	pvcDiskChanges := func(
		spec vimtypes.VirtualMachineConfigSpec) []*vimtypes.VirtualDeviceConfigSpec {

		var out []*vimtypes.VirtualDeviceConfigSpec
		for _, dc := range findVirtualDiskDeviceChanges(spec) {
			if dc.Device.(*vimtypes.VirtualDisk).Key == 0 {
				out = append(out, dc)
			}
		}
		return out
	}

	BeforeEach(func() {
		baseConfigSpec = vimtypes.VirtualMachineConfigSpec{}
		diskPaths = nil
		storageData = storage.VMStorageData{
			StorageClassToPolicyID: map[string]string{
				"my-sc": "my-policy-id",
				"vm-sc": "vm-policy-id",
			},
			PVCToPolicyID: map[string]string{
				"pvc-1": "my-policy-id",
			},
			PVCs: []corev1.PersistentVolumeClaim{
				{
					ObjectMeta: metav1.ObjectMeta{Name: "pvc-1"},
					Spec: corev1.PersistentVolumeClaimSpec{
						StorageClassName: ptr.To("my-sc"),
						Resources: corev1.VolumeResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceStorage: resource.MustParse("10Gi"),
							},
						},
					},
				},
			},
		}

		vm := builder.DummyVirtualMachine()
		vm.Spec.StorageClass = "vm-sc"
		vmCtx = pkgctx.VirtualMachineContext{
			Context: pkgcfg.UpdateContext(
				pkgcfg.NewContext(),
				func(config *pkgcfg.Config) {
					config.Features.HostLocalStorage = true
				}),
			Logger: suite.GetLogger().WithValues("vmName", vm.GetName()),
			VM:     vm,
		}
	})

	JustBeforeEach(func() {
		var err error
		configSpec, err = virtualmachine.CreateConfigSpecForPlacement(
			vmCtx, baseConfigSpec, storageData, diskPaths, nil)
		Expect(err).ToNot(HaveOccurred())
	})

	When("host-local storage is not supported", func() {
		BeforeEach(func() {
			diskPaths = map[string]string{"pvc-1": "[my-ds] fcd/abc.vmdk"}
			pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
				config.Features.HostLocalStorage = false
			})
		})

		It("adds no PVC disks, as on vCenter releases before 9.2", func() {
			Expect(pvcDiskChanges(configSpec)).To(BeEmpty())
		})
	})

	When("the PVC is under a VolumeAttributesClass with another policy", func() {
		BeforeEach(func() {
			storageData.PVCToPolicyID["pvc-1"] = "vac-policy-id"
		})

		It("carries the PVC's effective policy rather than its StorageClass's", func() {
			changes := pvcDiskChanges(configSpec)
			Expect(changes).To(HaveLen(1))
			Expect(changes[0].Profile[0].(*vimtypes.VirtualMachineDefinedProfileSpec).
				ProfileId).To(Equal("vac-policy-id"))
		})
	})

	When("the PVC's data source is another VM", func() {
		BeforeEach(func() {
			storageData.PVCs[0].Spec.DataSourceRef = &corev1.TypedObjectReference{
				APIGroup: ptr.To(vmopv1.GroupVersion.Group),
				Kind:     "VirtualMachine",
				Name:     "some-other-vm",
			}
		})

		It("adds a PVC disk, since the volume is not one of this VM's disks", func() {
			Expect(pvcDiskChanges(configSpec)).To(HaveLen(1))
		})
	})

	When("the PVC is not provisioned", func() {
		It("adds a disk that is created, carrying the PVC's policy", func() {
			changes := pvcDiskChanges(configSpec)
			Expect(changes).To(HaveLen(1))

			disk := changes[0].Device.(*vimtypes.VirtualDisk)
			Expect(disk.CapacityInBytes).To(BeEquivalentTo(10 * 1024 * 1024 * 1024))

			// The volume does not exist yet, so placement must account for the
			// space the disk will need on the candidate datastore.
			Expect(changes[0].FileOperation).To(Equal(
				vimtypes.VirtualDeviceConfigSpecFileOperationCreate))
			Expect(changes[0].Profile).To(HaveLen(1))
			Expect(changes[0].Profile[0].(*vimtypes.VirtualMachineDefinedProfileSpec).
				ProfileId).To(Equal("my-policy-id"))
		})
	})

	When("the PVC is provisioned and its disk path is known", func() {
		BeforeEach(func() {
			diskPaths = map[string]string{"pvc-1": "[my-ds] fcd/abc.vmdk"}
		})

		It("names the disk by its path and does not create it", func() {
			changes := pvcDiskChanges(configSpec)
			Expect(changes).To(HaveLen(1))

			disk := changes[0].Device.(*vimtypes.VirtualDisk)
			backing, ok := disk.Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo)
			Expect(ok).To(BeTrue())
			Expect(backing.FileName).To(Equal("[my-ds] fcd/abc.vmdk"))

			// The file already exists, so it must not be created.
			Expect(changes[0].FileOperation).To(BeEmpty())
		})
	})

	When("the only PVC is the VM's own disk", func() {
		BeforeEach(func() {
			storageData.PVCs[0].Spec.DataSourceRef = &corev1.TypedObjectReference{
				APIGroup: ptr.To(vmopv1.GroupVersion.Group),
				Kind:     "VirtualMachine",
				Name:     vmCtx.VM.Name,
			}
		})

		It("adds no PVC disk, since that disk is already in the ConfigSpec", func() {
			// Only the dummy disk the placement API requires is present.
			Expect(pvcDiskChanges(configSpec)).To(BeEmpty())
		})
	})

	// DRS puts the VM's home on the datastore of the first disk in
	// DeviceChange that it places itself. A PVC disk named by its existing
	// path is pinned rather than placed, so the first disk must be one that
	// carries the VM's own storage policy.
	When("the VM has no disks of its own", func() {
		assertDummyDiskLeads := func() {
			GinkgoHelper()

			disks := findVirtualDiskDeviceChanges(configSpec)
			Expect(disks).ToNot(BeEmpty())

			first := disks[0]
			Expect(first.Device.(*vimtypes.VirtualDisk).Key).To(Equal(dummyDiskKey))
			Expect(first.FileOperation).To(Equal(
				vimtypes.VirtualDeviceConfigSpecFileOperationCreate))
			Expect(first.Profile).To(HaveLen(1))
			Expect(first.Profile[0].(*vimtypes.VirtualMachineDefinedProfileSpec).
				ProfileId).To(Equal("vm-policy-id"))

			Expect(pvcDiskChanges(configSpec)).
				To(HaveLen(len(disks) - 1))
		}

		When("its PVC is provisioned", func() {
			BeforeEach(func() {
				diskPaths = map[string]string{"pvc-1": "[my-ds] fcd/abc.vmdk"}
			})

			It("leads with a disk carrying the VM's policy", func() {
				assertDummyDiskLeads()
			})
		})

		When("its PVC is not provisioned", func() {
			It("leads with a disk carrying the VM's policy", func() {
				assertDummyDiskLeads()
			})
		})

		It("does not set the VM profile", func() {
			Expect(configSpec.VmProfile).To(BeEmpty())
		})
	})

	When("the VM has a disk of its own", func() {
		BeforeEach(func() {
			diskPaths = map[string]string{"pvc-1": "[my-ds] fcd/abc.vmdk"}
			baseConfigSpec.DeviceChange = append(baseConfigSpec.DeviceChange,
				&vimtypes.VirtualDeviceConfigSpec{
					Operation:     vimtypes.VirtualDeviceConfigSpecOperationAdd,
					FileOperation: vimtypes.VirtualDeviceConfigSpecFileOperationCreate,
					Device: &vimtypes.VirtualDisk{
						CapacityInBytes: 1024,
						VirtualDevice: vimtypes.VirtualDevice{
							Key: -10,
							Backing: &vimtypes.VirtualDiskFlatVer2BackingInfo{
								ThinProvisioned: ptr.To(true),
							},
						},
					},
				})
		})

		It("adds no dummy disk and keeps the VM's disk ahead of the PVC disks", func() {
			disks := findVirtualDiskDeviceChanges(configSpec)
			Expect(disks).To(HaveLen(2))
			Expect(disks[0].Device.(*vimtypes.VirtualDisk).Key).To(BeEquivalentTo(-10))
			Expect(disks[1].Device.(*vimtypes.VirtualDisk).Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo).
				FileName).To(Equal("[my-ds] fcd/abc.vmdk"))
		})
	})
})
