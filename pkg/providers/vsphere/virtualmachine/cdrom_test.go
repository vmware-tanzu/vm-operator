// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine_test

import (
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vapi/library"
	"github.com/vmware/govmomi/vapi/rest"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	imgregv1a1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	pkgclient "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/client"
	"github.com/vmware-tanzu/vm-operator/test/builder"
	"github.com/vmware-tanzu/vm-operator/test/testutil"
)

func cdromTests() {

	const (
		ns                = "test-ns"
		vmName            = "test-vm"
		vmiName           = "vmi-iso"
		cvmiName          = "cvmi-iso"
		vmiFileName       = "vmi-iso-file-name"
		cvmiFileName      = "cvmi-iso-file-name"
		vmiKind           = "VirtualMachineImage"
		cvmiKind          = "ClusterVirtualMachineImage"
		cdromName1        = "cdrom1"
		cdromName2        = "cdrom2"
		cdromDeviceKey1   = int32(3000)
		cdromDeviceKey2   = int32(3001)
		ideControllerKey  = int32(200)
		sataControllerKey = int32(15000)
		pciControllerKey  = int32(100)
	)

	Context("UpdateCdromDeviceChanges", func() {

		var (
			result    []vimtypes.BaseVirtualDeviceConfigSpec
			resultErr error

			ctx        *builder.TestContextForVCSim
			vmCtx      pkgctx.VirtualMachineContext
			restClient *rest.Client
			k8sClient  ctrlclient.Client
			curDevices object.VirtualDeviceList
		)

		BeforeEach(func() {
			ctx = suite.NewTestContextForVCSim(builder.VCSimTestConfig{
				WithContentLibrary: true,
			})
			vcClient, err := pkgclient.NewClient(ctx, ctx.VCClientConfig)
			Expect(err).ToNot(HaveOccurred())
			restClient = vcClient.RestClient()

			vmCtx = pkgctx.VirtualMachineContext{
				Context: ctx,
				Logger:  suite.GetLogger(),
				VM:      builder.DummyBasicVirtualMachine(vmName, ns),
				MoVM:    mo.VirtualMachine{},
			}
			curDevices = object.VirtualDeviceList{}
		})

		Context("Happy Path (no errors occurred)", func() {

			BeforeEach(func() {
				// Create a fake K8s client with both namespace & cluster scope ISO type images and their content library item objects.
				k8sInitObjs := builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)
				k8sInitObjs = append(k8sInitObjs, builder.DummyImageAndItemObjectsForCdromBacking(cvmiName, "", cvmiKind, cvmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)...)
				k8sClient = builder.NewFakeClient(k8sInitObjs...)
			})

			JustBeforeEach(func() {
				result, resultErr = virtualmachine.UpdateCdromDeviceChangesLegacy(vmCtx, restClient, k8sClient, curDevices)
				Expect(resultErr).ToNot(HaveOccurred())
			})

			When("VM.Spec.Cdrom is empty and VM has no existing CD-ROM device", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = nil
				})

				It("should return an empty list of device changes", func() {
					Expect(result).To(BeEmpty())
				})
			})

			When("VM.Spec.Cdrom adds a new CD-ROM device", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				When("VM has IDE controller slots available", func() {

					BeforeEach(func() {
						curDevices = object.VirtualDeviceList{
							&vimtypes.VirtualIDEController{
								VirtualController: vimtypes.VirtualController{
									VirtualDevice: vimtypes.VirtualDevice{
										Key: ideControllerKey,
									},
									Device: []int32{}, // can have two devices assigned
								},
							},
						}
					})

					It("should add the new CD-ROM device with IDE controller assigned", func() {
						Expect(result).To(HaveLen(1))
						verifyCdromDeviceConfigSpec(result[0], vimtypes.VirtualDeviceConfigSpecOperationAdd, true, false, true, ideControllerKey, 0, vmiFileName)
					})
				})

				When("VM has no IDE but SATA controller slots available", func() {

					BeforeEach(func() {
						curDevices = object.VirtualDeviceList{
							&vimtypes.VirtualSATAController{
								VirtualController: vimtypes.VirtualController{
									BusNumber: 0,
									VirtualDevice: vimtypes.VirtualDevice{
										Key: sataControllerKey,
									},
									Device: []int32{}, // can have four devices assigned
								},
							},
						}
					})

					It("should add the new CD-ROM device with SATA controller assigned", func() {
						Expect(result).To(HaveLen(1))
						verifyCdromDeviceConfigSpec(result[0], vimtypes.VirtualDeviceConfigSpecOperationAdd, true, false, true, sataControllerKey, 0, vmiFileName)
					})

				})

				When("VM has neither IDE nor SATA controller slot available", func() {

					When("PCI controller is present in the VM", func() {

						BeforeEach(func() {
							curDevices = object.VirtualDeviceList{
								&vimtypes.VirtualPCIController{
									VirtualController: vimtypes.VirtualController{
										VirtualDevice: vimtypes.VirtualDevice{
											Key: pciControllerKey,
										},
									},
								},
							}
						})

						It("should add a new CD-ROM and AHCI controller with the CD-ROM assigned to the latter", func() {
							Expect(result).To(HaveLen(2))

							var cdromChange, ahciChange vimtypes.BaseVirtualDeviceConfigSpec
							for _, r := range result {
								if _, ok := r.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualCdrom); ok {
									cdromChange = r
								} else if _, ok := r.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualAHCIController); ok {
									ahciChange = r
								} else {
									Fail("unexpected device change")
								}
							}
							Expect(cdromChange).ToNot(BeNil())
							Expect(ahciChange).ToNot(BeNil())

							Expect(ahciChange.GetVirtualDeviceConfigSpec().Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationAdd))
							ahci := ahciChange.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualAHCIController)
							Expect(ahci.ControllerKey).To(Equal(pciControllerKey))

							verifyCdromDeviceConfigSpec(result[0], vimtypes.VirtualDeviceConfigSpecOperationAdd, true, false, true, ahci.Key, 0, vmiFileName)
						})
					})

					When("PCI controller is not present in the VM", func() {

						It("should add a new CD-ROM, AHCI controller, and PCI controller with expected controller assignment", func() {
							Expect(result).To(HaveLen(3))

							var cdromChange, ahciChange, pciChange vimtypes.BaseVirtualDeviceConfigSpec
							for _, r := range result {
								if _, ok := r.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualCdrom); ok {
									cdromChange = r
								} else if _, ok := r.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualAHCIController); ok {
									ahciChange = r
								} else if _, ok := r.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualPCIController); ok {
									pciChange = r
								} else {
									Fail("unexpected device change")
								}
							}
							Expect(cdromChange).ToNot(BeNil())
							Expect(ahciChange).ToNot(BeNil())
							Expect(pciChange).ToNot(BeNil())

							pci := pciChange.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualPCIController)
							ahci := ahciChange.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualAHCIController)
							Expect(ahci.ControllerKey).To(Equal(pci.Key))
							Expect(ahci.UnitNumber).ToNot(BeNil())

							verifyCdromDeviceConfigSpec(cdromChange, vimtypes.VirtualDeviceConfigSpecOperationAdd, true, false, true, ahci.Key, 0, vmiFileName)
						})
					})
				})
			})

			When("VM.Spec.Cdrom adds multiple new CD-ROM devices with different connection state", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
							{
								Name: cdromName2,
								Image: vmopv1.VirtualMachineImageRef{
									Name: cvmiName,
									Kind: cvmiKind,
								},
								AllowGuestControl: ptr.To(false),
								Connected:         ptr.To(false),
							},
						},
					}

					curDevices = object.VirtualDeviceList{
						&vimtypes.VirtualIDEController{
							VirtualController: vimtypes.VirtualController{
								VirtualDevice: vimtypes.VirtualDevice{
									Key: ideControllerKey,
								},
								Device: []int32{}, // can have two devices assigned
							},
						},
					}
				})

				It("should add new CD-ROM devices with default controller assigned and expected connection state", func() {
					Expect(result).To(HaveLen(2))

					var cdromChangeVmi, cdromChangeCvmi vimtypes.BaseVirtualDeviceConfigSpec
					var unitNumVmi, unitNumCvmi *int32
					for _, r := range result {
						if d, ok := r.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualCdrom); ok {
							if b, ok := d.Backing.(*vimtypes.VirtualCdromIsoBackingInfo); ok {
								switch b.FileName {
								case vmiFileName:
									cdromChangeVmi = r
									unitNumVmi = d.UnitNumber
								case cvmiFileName:
									cdromChangeCvmi = r
									unitNumCvmi = d.UnitNumber
								}
							}
						}
					}
					Expect(cdromChangeVmi).ToNot(BeNil())
					Expect(cdromChangeCvmi).ToNot(BeNil())
					Expect(unitNumVmi).ToNot(BeNil())
					Expect(unitNumCvmi).ToNot(BeNil())

					verifyCdromDeviceConfigSpec(cdromChangeVmi, vimtypes.VirtualDeviceConfigSpecOperationAdd, true, false, true, ideControllerKey, *unitNumVmi, vmiFileName)
					verifyCdromDeviceConfigSpec(cdromChangeCvmi, vimtypes.VirtualDeviceConfigSpecOperationAdd, false, false, false, ideControllerKey, *unitNumCvmi, cvmiFileName)
				})
			})

			When("VM.Spec.Cdrom adds multiple new CD-ROM devices assigning to different SATA controllers", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
							},
							{
								Name: cdromName2,
								Image: vmopv1.VirtualMachineImageRef{
									Name: cvmiName,
									Kind: cvmiKind,
								},
							},
						},
					}

					// Create a SATA controller with 29 devices already assigned.
					// This ensures only one more device can be assigned to this controller.
					assigned := make([]int32, 0, 29)
					for i := range 29 {
						assigned = append(assigned, int32(i))
					}
					curDevices = object.VirtualDeviceList{
						&vimtypes.VirtualPCIController{
							VirtualController: vimtypes.VirtualController{
								VirtualDevice: vimtypes.VirtualDevice{
									Key: pciControllerKey,
								},
								Device: []int32{sataControllerKey},
							},
						},
						&vimtypes.VirtualAHCIController{
							VirtualSATAController: vimtypes.VirtualSATAController{
								VirtualController: vimtypes.VirtualController{
									BusNumber: 0,
									VirtualDevice: vimtypes.VirtualDevice{
										Key: sataControllerKey,
									},
									Device: assigned,
								},
							},
						},
					}
				})

				It("should add new CD-ROMs and SATA controller with expected config", func() {
					var (
						newSataKey          int32
						cdromControllerKeys []int32
					)

					// Expect 3 new devices: 2 CD-ROMs and 1 SATA controller.
					Expect(result).To(HaveLen(3))

					for _, r := range result {
						Expect(r.GetVirtualDeviceConfigSpec().Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationAdd))
						if sata, ok := r.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualAHCIController); ok {
							Expect(sata.ControllerKey).To(Equal(pciControllerKey))
							// The bus number should be 1 since the existing SATA controller has bus number 0.
							Expect(sata.BusNumber).To(Equal(int32(1)))
							Expect(sata.Device).To(HaveLen(1))
							newSataKey = sata.Key
						} else if cdrom, ok := r.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualCdrom); ok {
							cdromControllerKeys = append(cdromControllerKeys, cdrom.ControllerKey)
						} else {
							Fail("unexpected device change")
						}
					}

					By("Verify CD-ROM devices are assigned to expected SATA controllers")
					Expect(cdromControllerKeys).To(HaveLen(2))
					Expect(cdromControllerKeys).To(ContainElement(sataControllerKey))
					Expect(cdromControllerKeys).To(ContainElement(newSataKey))
				})
			})

			When("VM.Spec.Cdrom removes existing CD-ROM devices", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
					curDevices = object.VirtualDeviceList{
						&vimtypes.VirtualCdrom{
							// Set all the expected fields to avoid this CD-ROM being updated.
							VirtualDevice: vimtypes.VirtualDevice{
								Key: cdromDeviceKey1,
								Backing: &vimtypes.VirtualCdromIsoBackingInfo{
									VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
										FileName: vmiFileName,
									},
								},
								ControllerKey: ideControllerKey,
								Connectable: &vimtypes.VirtualDeviceConnectInfo{
									StartConnected:    true,
									AllowGuestControl: true,
								},
							},
						},
						&vimtypes.VirtualCdrom{
							// CD-ROM to be removed.
							VirtualDevice: vimtypes.VirtualDevice{
								Key: cdromDeviceKey2,
							},
						},
					}
				})

				It("should remove the specified CD-ROM device from VM", func() {
					Expect(result).To(HaveLen(1))
					devSpec := result[0].GetVirtualDeviceConfigSpec()
					Expect(devSpec).ToNot(BeNil())
					Expect(devSpec.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationRemove))
					cdrom, ok := devSpec.Device.(*vimtypes.VirtualCdrom)
					Expect(ok).To(BeTrue())
					Expect(cdrom.Key).To(Equal(cdromDeviceKey2))
				})
			})

			When("VM.Spec.Cdrom updates existing CD-ROM devices connection", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName2,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								// Disconnect the CD-ROM device and disallow guest control.
								AllowGuestControl: ptr.To(false),
								Connected:         ptr.To(false),
							},
						},
					}
					curDevices = object.VirtualDeviceList{
						&vimtypes.VirtualCdrom{
							// CD-ROM to be updated (currently connected and allowed guest control).
							VirtualDevice: vimtypes.VirtualDevice{
								Key: cdromDeviceKey1,
								Backing: &vimtypes.VirtualCdromIsoBackingInfo{
									VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
										FileName: vmiFileName,
									},
								},
								Connectable: &vimtypes.VirtualDeviceConnectInfo{
									AllowGuestControl: true,
									StartConnected:    true,
									Connected:         true,
								},
								ControllerKey: ideControllerKey,
								UnitNumber:    new(int32),
							},
						},
					}
				})

				It("should update the existing CD-ROM device as expected", func() {
					Expect(result).To(HaveLen(1))
					verifyCdromDeviceConfigSpec(result[0], vimtypes.VirtualDeviceConfigSpecOperationEdit, false, false, false, ideControllerKey, 0, vmiFileName)
				})
			})

			When("VM.spec.Cdrom replaces an existing CD-ROM device", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								// CD-ROM to be added with a new backing image.
								Name: cdromName2,
								Image: vmopv1.VirtualMachineImageRef{
									Name: cvmiName,
									Kind: cvmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
					curDevices = object.VirtualDeviceList{
						&vimtypes.VirtualCdrom{
							// CD-ROM to be replaced.
							VirtualDevice: vimtypes.VirtualDevice{
								Key: cdromDeviceKey1,
								Backing: &vimtypes.VirtualCdromIsoBackingInfo{
									VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
										FileName: vmiFileName,
									},
								},
								Connectable: &vimtypes.VirtualDeviceConnectInfo{
									AllowGuestControl: true,
									StartConnected:    true,
									Connected:         true,
								},
								ControllerKey: ideControllerKey,
								UnitNumber:    new(int32),
							},
						},
						// Controller assigned to the current CD-ROM.
						&vimtypes.VirtualIDEController{
							VirtualController: vimtypes.VirtualController{
								VirtualDevice: vimtypes.VirtualDevice{
									Key: ideControllerKey,
								},
								Device: []int32{
									cdromDeviceKey1,
								},
							},
						},
					}
				})

				It("should remove the existing CD-ROM and add a new CD-ROM with the correct controller assigned", func() {
					Expect(result).To(HaveLen(2))
					// First result should add the new CD-ROM device with its unit number being 0 on the controller.
					verifyCdromDeviceConfigSpec(result[0], vimtypes.VirtualDeviceConfigSpecOperationAdd, true, false, true, ideControllerKey, 0, cvmiFileName)
					// Second result should being removing the old CD-ROM device.
					devSpec := result[1].GetVirtualDeviceConfigSpec()
					Expect(devSpec).ToNot(BeNil())
					Expect(devSpec.Operation).To(Equal(vimtypes.VirtualDeviceConfigSpecOperationRemove))
					removed, ok := devSpec.Device.(*vimtypes.VirtualCdrom)
					Expect(ok).To(BeTrue())
					Expect(removed.Key).To(Equal(cdromDeviceKey1))
				})
			})
		})

		Context("Error Path", func() {

			var k8sInitObjs []ctrlclient.Object

			JustBeforeEach(func() {
				k8sClient = builder.NewFakeClient(k8sInitObjs...)

				result, resultErr = virtualmachine.UpdateCdromDeviceChangesLegacy(vmCtx, restClient, k8sClient, curDevices)
				Expect(resultErr).To(HaveOccurred())
			})

			When("VM.Spec.Cdrom specifics a VMI cannot be found", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: "non-existent-vmi",
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("not found"))
				})
			})

			When("VM.Spec.Cdrom specifies a VMI not ready", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, ctx.ContentLibraryIsoItemID, false, false, resource.MustParse("0"), true, true, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("image condition is not ready"))
				})
			})

			When("VM.Spec.Cdrom specifies a VMI of non-ISO type", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeOvf)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("image type \"OVF\" is not ISO"))
				})
			})

			When("VM.Spec.Cdrom specifies a VMI without provider ref", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), false, false, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("image provider ref is empty"))
				})
			})

			When("VM.Spec.Cdrom specifies a VMI with provider ref object not found", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, false, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("not found"))
				})
			})

			When("VM.Spec.Cdrom specifics a CVMI cannot be found", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: "non-existent-cvmi",
									Kind: cvmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("not found"))
				})
			})

			When("VM.Spec.Cdrom specifies a CVMI not ready", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(cvmiName, "", cvmiKind, cvmiFileName, ctx.ContentLibraryIsoItemID, false, false, resource.MustParse("0"), true, true, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: cvmiName,
									Kind: cvmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("image condition is not ready"))
				})
			})

			When("VM.Spec.Cdrom specifies a CVMI of non-ISO type", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(cvmiName, "", cvmiKind, cvmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeOvf)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: cvmiName,
									Kind: cvmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("image type \"OVF\" is not ISO"))
				})
			})

			When("VM.Spec.Cdrom specifies a CVMI without provider ref", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(cvmiName, "", cvmiKind, cvmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), false, false, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: cvmiName,
									Kind: cvmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("image provider ref is empty"))
				})
			})

			When("VM.Spec.Cdrom specifies a CVMI with provider ref object not found", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(cvmiName, "", cvmiKind, cvmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, false, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: cvmiName,
									Kind: cvmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("not found"))
				})
			})

			When("VM.Spec.Cdrom specifies an invalid image kind", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: "invalid-kind",
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("unsupported image kind: \"invalid-kind\""))
				})
			})

			When("VM.Spec.Cdrom specifies an image file with empty storage URI", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, "", ctx.ContentLibraryIsoItemID, true, false, resource.MustParse("0"), true, true, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("no storage URI found in the content library item status"))
				})
			})

			When("VM.Spec.Cdrom specifies a connected CD-ROM but cannot find the content library item to sync", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, "invalid-item-uuid", true, false, resource.MustParse("0"), true, true, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("error getting library item invalid-item-uuid to sync"))
				})
			})

			When("VM.Spec.Cdrom specifies a connected CD-ROM but fails to sync the content library item", func() {

				var (
					libMgr *library.Manager
					tempCL library.Library
					itemID string
				)

				BeforeEach(func() {
					// Create a new local library without publication to force a sync error.
					libMgr = library.NewManager(restClient)
					tempCL = library.Library{
						Name: "temp-library",
						Type: "LOCAL",
						Storage: []library.StorageBacking{
							{
								DatastoreID: ctx.Datastore.Reference().Value,
								Type:        "DATASTORE",
							},
						},
					}
					clID, err := libMgr.CreateLibrary(ctx, tempCL)
					Expect(err).ToNot(HaveOccurred())
					Expect(clID).ToNot(BeEmpty())
					tempCL.ID = clID

					// Add a new item to the library to use as the backing for the CD-ROM device.
					libItem := library.Item{
						Name:      "temp-item",
						Type:      library.ItemTypeISO,
						LibraryID: clID,
					}
					itemID := builder.CreateContentLibraryItem(
						ctx,
						libMgr,
						libItem,
						path.Join(
							testutil.GetRootDirOrDie(),
							"test", "builder", "testdata",
							"images", "ttylinux-pc_i486-16.1.iso"),
					)
					Expect(itemID).ToNot(BeEmpty())

					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, itemID, true, false, resource.MustParse("0"), true, true, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				AfterEach(func() {
					if tempCL.ID != "" {
						Expect(libMgr.DeleteLibrary(ctx, &tempCL)).To(Succeed())
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("error syncing library item " + itemID))
				})
			})

			When("VM.Spec.Cdrom specifies an image file backed by multiple CD-ROM devices", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}

					curDevices = object.VirtualDeviceList{
						&vimtypes.VirtualCdrom{
							VirtualDevice: vimtypes.VirtualDevice{
								Key: cdromDeviceKey1,
								Backing: &vimtypes.VirtualCdromIsoBackingInfo{
									VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
										FileName: vmiFileName,
									},
								},
							},
						},
						&vimtypes.VirtualCdrom{
							VirtualDevice: vimtypes.VirtualDevice{
								Key: cdromDeviceKey2,
								Backing: &vimtypes.VirtualCdromIsoBackingInfo{
									VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
										FileName: vmiFileName,
									},
								},
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("found multiple CD-ROMs with same backing file name"))
				})
			})

			When("error adding a new SATA controller", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
							},
						},
					}

					// Create 4 SATA controllers (max supported) with full devices assigned to each.
					// This would cause CD-ROM assignment to create a new SATA and fail due to exceeding SATA limits.
					assigned := make([]int32, 0, 30)
					for i := range 30 {
						assigned = append(assigned, int32(i))
					}
					curDevices = object.VirtualDeviceList{
						&vimtypes.VirtualPCIController{
							VirtualController: vimtypes.VirtualController{
								VirtualDevice: vimtypes.VirtualDevice{
									Key: pciControllerKey,
								},
								Device: []int32{sataControllerKey, sataControllerKey + 1, sataControllerKey + 2, sataControllerKey + 3},
							},
						},
						&vimtypes.VirtualAHCIController{
							VirtualSATAController: vimtypes.VirtualSATAController{
								VirtualController: vimtypes.VirtualController{
									BusNumber: 0,
									VirtualDevice: vimtypes.VirtualDevice{
										Key: sataControllerKey,
									},
									Device: assigned,
								},
							},
						},
						&vimtypes.VirtualAHCIController{
							VirtualSATAController: vimtypes.VirtualSATAController{
								VirtualController: vimtypes.VirtualController{
									BusNumber: 1,
									VirtualDevice: vimtypes.VirtualDevice{
										Key: sataControllerKey + 1,
									},
									Device: assigned,
								},
							},
						},
						&vimtypes.VirtualAHCIController{
							VirtualSATAController: vimtypes.VirtualSATAController{
								VirtualController: vimtypes.VirtualController{
									BusNumber: 2,
									VirtualDevice: vimtypes.VirtualDevice{
										Key: sataControllerKey + 2,
									},
									Device: assigned,
								},
							},
						},
						&vimtypes.VirtualAHCIController{
							VirtualSATAController: vimtypes.VirtualSATAController{
								VirtualController: vimtypes.VirtualController{
									BusNumber: 3,
									VirtualDevice: vimtypes.VirtualDevice{
										Key: sataControllerKey + 3,
									},
									Device: assigned,
								},
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(resultErr.Error()).To(ContainSubstring("error adding a new SATA controller"))
				})
			})
		})

		Context("VMSharedDisks capability enabled", func() {

			BeforeEach(func() {
				vmCtx.Context = pkgcfg.NewContext()
				pkgcfg.SetContext(vmCtx.Context, func(config *pkgcfg.Config) {
					config.Features.VMSharedDisks = true
				})

				k8sInitObjs := builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)
				k8sInitObjs = append(k8sInitObjs, builder.DummyImageAndItemObjectsForCdromBacking(cvmiName, "", cvmiKind, cvmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)...)
				k8sClient = builder.NewFakeClient(k8sInitObjs...)
			})

			JustBeforeEach(func() {
				// Set up the restClient in context
				ctx := pkgctx.WithRestClient(vmCtx.Context, restClient)

				// Create moVM with the current devices
				moVM := mo.VirtualMachine{
					Config: &vimtypes.VirtualMachineConfigInfo{
						Hardware: vimtypes.VirtualHardware{
							Device: curDevices,
						},
					},
					Runtime: vmCtx.MoVM.Runtime,
				}

				// Create empty configSpec
				configSpec := &vimtypes.VirtualMachineConfigSpec{}

				resultErr = virtualmachine.UpdateCdromDeviceChangesWithSharedDisks(
					ctx,
					k8sClient,
					vmCtx.VM,
					nil, // vcVM not needed for these tests
					moVM,
					configSpec)
				result = configSpec.DeviceChange
			})

			When("VM is powered on and needs CD-ROM devices added", func() {

				BeforeEach(func() {
					vmCtx.MoVM.Runtime.PowerState = vimtypes.VirtualMachinePowerStatePoweredOn

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, vmopv1.VirtualControllerTypeIDE, ptr.To(int32(0)), ptr.To(int32(0)), ptr.To(true), ptr.To(true)),
						},
					}

					curDevices = object.VirtualDeviceList{
						builder.DummyIDEController(ideControllerKey, 0, []int32{}),
					}
				})

				It("should skip adding CD-ROM devices when VM is powered on", func() {
					Expect(resultErr).ToNot(HaveOccurred())
					Expect(result).To(BeEmpty())
				})
			})

			When("controller changes are pending in configSpec", func() {
				var pendingConfigSpec *vimtypes.VirtualMachineConfigSpec

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, vmopv1.VirtualControllerTypeIDE, ptr.To(int32(0)), ptr.To(int32(1)), ptr.To(true), ptr.To(true)),
						},
					}
					curDevices = object.VirtualDeviceList{
						builder.DummyIDEController(ideControllerKey, 0, []int32{}),
					}
				})

				JustBeforeEach(func() {
					ctx := pkgctx.WithRestClient(vmCtx.Context, restClient)
					moVM := mo.VirtualMachine{
						Config: &vimtypes.VirtualMachineConfigInfo{
							Hardware: vimtypes.VirtualHardware{
								Device: curDevices,
							},
						},
						Runtime: vmCtx.MoVM.Runtime,
					}

					resultErr = virtualmachine.UpdateCdromDeviceChangesWithSharedDisks(
						ctx, k8sClient, vmCtx.VM, nil, moVM, pendingConfigSpec)
				})

				When("IDE controller is being added", func() {
					BeforeEach(func() {
						pendingConfigSpec = &vimtypes.VirtualMachineConfigSpec{
							DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
								&vimtypes.VirtualDeviceConfigSpec{
									Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
									Device:    builder.DummyIDEController(-100, 1, nil),
								},
							},
						}
					})

					It("should skip CD-ROM reconciliation", func() {
						Expect(resultErr).ToNot(HaveOccurred())
						Expect(pendingConfigSpec.DeviceChange).To(HaveLen(1)) // Only IDE controller, no CD-ROM
					})
				})

				When("SATA controller is being added", func() {
					BeforeEach(func() {
						pendingConfigSpec = &vimtypes.VirtualMachineConfigSpec{
							DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
								&vimtypes.VirtualDeviceConfigSpec{
									Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
									Device:    builder.DummySATAController(-200, 0, nil),
								},
							},
						}
					})

					It("should skip CD-ROM reconciliation", func() {
						Expect(resultErr).ToNot(HaveOccurred())
						Expect(pendingConfigSpec.DeviceChange).To(HaveLen(1)) // Only SATA controller, no CD-ROM
					})
				})

				When("IDE controller is being removed", func() {
					BeforeEach(func() {
						pendingConfigSpec = &vimtypes.VirtualMachineConfigSpec{
							DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
								&vimtypes.VirtualDeviceConfigSpec{
									Operation: vimtypes.VirtualDeviceConfigSpecOperationRemove,
									Device:    builder.DummyIDEController(ideControllerKey, 0, nil),
								},
							},
						}
					})

					It("should skip CD-ROM reconciliation", func() {
						Expect(resultErr).ToNot(HaveOccurred())
						Expect(pendingConfigSpec.DeviceChange).To(HaveLen(1)) // Only removal, no CD-ROM
					})
				})

				When("SATA controller is being edited", func() {
					BeforeEach(func() {
						pendingConfigSpec = &vimtypes.VirtualMachineConfigSpec{
							DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
								&vimtypes.VirtualDeviceConfigSpec{
									Operation: vimtypes.VirtualDeviceConfigSpecOperationEdit,
									Device:    builder.DummySATAController(sataControllerKey, 0, nil),
								},
							},
						}
					})

					It("should skip CD-ROM reconciliation", func() {
						Expect(resultErr).ToNot(HaveOccurred())
						Expect(pendingConfigSpec.DeviceChange).To(HaveLen(1)) // Only edit, no CD-ROM
					})
				})

				When("non-CD-ROM controller (SCSI) is being added", func() {
					BeforeEach(func() {
						pendingConfigSpec = &vimtypes.VirtualMachineConfigSpec{
							DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
								&vimtypes.VirtualDeviceConfigSpec{
									Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
									Device:    builder.DummyParaVirtualSCSIController(-300, 0),
								},
							},
						}
					})

					It("should proceed with CD-ROM reconciliation", func() {
						Expect(resultErr).ToNot(HaveOccurred())
						Expect(pendingConfigSpec.DeviceChange).To(HaveLen(2)) // SCSI controller + CD-ROM
					})
				})

				When("disk device is being added", func() {
					BeforeEach(func() {
						pendingConfigSpec = &vimtypes.VirtualMachineConfigSpec{
							DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
								&vimtypes.VirtualDeviceConfigSpec{
									Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
									Device:    builder.DummyVirtualDisk(-400, ideControllerKey, ptr.To(int32(0)), "", ""),
								},
							},
						}
					})

					It("should proceed with CD-ROM reconciliation", func() {
						Expect(resultErr).ToNot(HaveOccurred())
						Expect(pendingConfigSpec.DeviceChange).To(HaveLen(2)) // Disk + CD-ROM
					})
				})
			})

			When("VM.Spec.Cdrom adds a new CD-ROM device with controller information", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, vmopv1.VirtualControllerTypeIDE, ptr.To(int32(0)), ptr.To(int32(1)), ptr.To(true), ptr.To(true)),
						},
					}

					curDevices = object.VirtualDeviceList{
						builder.DummyIDEController(ideControllerKey, 0, []int32{}),
					}
				})

				It("should add the new CD-ROM device with specified controller assignment", func() {
					Expect(resultErr).ToNot(HaveOccurred())
					Expect(result).To(HaveLen(1))
					verifyCdromDeviceConfigSpec(result[0], vimtypes.VirtualDeviceConfigSpecOperationAdd, true, false, true, ideControllerKey, 1, vmiFileName)
				})
			})

			When("VM.Spec.Cdrom adds a new CD-ROM device with SATA controller information", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, vmopv1.VirtualControllerTypeSATA, ptr.To(int32(0)), ptr.To(int32(5)), ptr.To(true), ptr.To(true)),
						},
					}

					curDevices = object.VirtualDeviceList{
						builder.DummySATAController(sataControllerKey, 0, []int32{}),
					}
				})

				It("should add the new CD-ROM device with specified SATA controller assignment", func() {
					Expect(resultErr).ToNot(HaveOccurred())
					Expect(result).To(HaveLen(1))
					verifyCdromDeviceConfigSpec(result[0], vimtypes.VirtualDeviceConfigSpecOperationAdd, true, false, true, sataControllerKey, 5, vmiFileName)
				})
			})

			When("VM.Spec.Cdrom specifies controller information but controller is not found", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, vmopv1.VirtualControllerTypeIDE, ptr.To(int32(0)), ptr.To(int32(0)), ptr.To(true), ptr.To(true)),
						},
					}

					curDevices = object.VirtualDeviceList{}
				})

				It("should return an error", func() {
					Expect(resultErr).To(HaveOccurred())
					Expect(resultErr.Error()).To(ContainSubstring("controller not found"))
				})
			})

			When("VM.Spec.Cdrom specifies incomplete controller information", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, "", nil, nil, ptr.To(true), ptr.To(true)),
						},
					}

					curDevices = object.VirtualDeviceList{
						builder.DummyIDEController(ideControllerKey, 0, []int32{}),
					}
				})

				It("should return an error", func() {
					Expect(resultErr).To(HaveOccurred())
					Expect(resultErr.Error()).To(ContainSubstring("all the controller information"))
				})
			})

			When("VM.Spec.Cdrom adds multiple CD-ROM devices with different controllers", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, vmopv1.VirtualControllerTypeIDE, ptr.To(int32(0)), ptr.To(int32(0)), ptr.To(true), ptr.To(true)),
							builder.DummyCdromSpec(cdromName2, cvmiName, cvmiKind, vmopv1.VirtualControllerTypeSATA, ptr.To(int32(0)), ptr.To(int32(10)), ptr.To(false), ptr.To(false)),
						},
					}

					curDevices = object.VirtualDeviceList{
						builder.DummyIDEController(ideControllerKey, 0, []int32{}),
						builder.DummySATAController(sataControllerKey, 0, []int32{}),
					}
				})

				It("should add both CD-ROM devices with correct controller assignments", func() {
					Expect(resultErr).ToNot(HaveOccurred())
					Expect(result).To(HaveLen(2))

					verifyCdromDeviceConfigSpec(result[0], vimtypes.VirtualDeviceConfigSpecOperationAdd, true, false, true, ideControllerKey, 0, vmiFileName)
					verifyCdromDeviceConfigSpec(result[1], vimtypes.VirtualDeviceConfigSpecOperationAdd, false, false, false, sataControllerKey, 10, cvmiFileName)
				})
			})

			When("VM.Spec.Cdrom specifies unit number already used by existing device", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, vmopv1.VirtualControllerTypeIDE, ptr.To(int32(0)), ptr.To(int32(0)), ptr.To(true), ptr.To(true)),
							builder.DummyCdromSpec(cdromName2, cvmiName, cvmiKind, vmopv1.VirtualControllerTypeIDE, ptr.To(int32(0)), ptr.To(int32(0)), ptr.To(false), ptr.To(false)),
						},
					}

					curDevices = object.VirtualDeviceList{
						builder.DummyIDEController(ideControllerKey, 0, []int32{}),
					}
				})

				It("should return an error for duplicate unit number", func() {
					Expect(resultErr).To(HaveOccurred())
					Expect(resultErr.Error()).To(ContainSubstring("found a CD-ROM spec with a used unitNumber 0"))
				})
			})

			When("VM has existing CD-ROM and placement changes", func() {

				When("controller type changes from IDE to SATA", func() {

					BeforeEach(func() {
						vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, vmopv1.VirtualControllerTypeSATA, ptr.To(int32(0)), ptr.To(int32(3)), ptr.To(true), ptr.To(false)),
							},
						}

						curDevices = object.VirtualDeviceList{
							builder.DummyIDEController(ideControllerKey, 0, []int32{cdromDeviceKey1}),
							builder.DummySATAController(sataControllerKey, 0, []int32{}),
							builder.DummyCdromDevice(cdromDeviceKey1, ideControllerKey, 0, vmiFileName),
						}
					})

					It("should remove old CD-ROM and add new one with SATA controller", func() {
						Expect(resultErr).ToNot(HaveOccurred())
						Expect(result).To(HaveLen(2))

						// First operation should be remove.
						removedDevice := verifyRemoveOperation(result[0], ideControllerKey)
						Expect(removedDevice.Key).To(Equal(cdromDeviceKey1))

						// Second operation should be add with new placement.
						verifyCdromDeviceConfigSpec(result[1], vimtypes.VirtualDeviceConfigSpecOperationAdd, false, false, true, sataControllerKey, 3, vmiFileName)
					})
				})

				When("controller bus number changes", func() {

					BeforeEach(func() {
						vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, vmopv1.VirtualControllerTypeSATA, ptr.To(int32(1)), ptr.To(int32(2)), ptr.To(true), ptr.To(true)),
							},
						}

						curDevices = object.VirtualDeviceList{
							builder.DummySATAController(sataControllerKey, 0, []int32{cdromDeviceKey1}),
							builder.DummySATAController(sataControllerKey+1, 1, []int32{}),
							builder.DummyCdromDevice(cdromDeviceKey1, sataControllerKey, 5, vmiFileName),
						}
					})

					It("should remove old CD-ROM and add new one with different bus number", func() {
						Expect(resultErr).ToNot(HaveOccurred())
						Expect(result).To(HaveLen(2))

						// First operation should be remove.
						removedDevice := verifyRemoveOperation(result[0], sataControllerKey)
						Expect(removedDevice.Key).To(Equal(cdromDeviceKey1))
						Expect(*removedDevice.UnitNumber).To(Equal(int32(5)))

						// Second operation should be add with new placement.
						verifyCdromDeviceConfigSpec(result[1], vimtypes.VirtualDeviceConfigSpecOperationAdd, true, false, true, sataControllerKey+1, 2, vmiFileName)
					})
				})

				When("unit number changes on same controller", func() {

					BeforeEach(func() {
						vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, vmopv1.VirtualControllerTypeIDE, ptr.To(int32(0)), ptr.To(int32(1)), ptr.To(true), ptr.To(false)),
							},
						}

						curDevices = object.VirtualDeviceList{
							builder.DummyIDEController(ideControllerKey, 0, []int32{cdromDeviceKey1}),
							builder.DummyCdromDevice(cdromDeviceKey1, ideControllerKey, 0, vmiFileName),
						}
					})

					It("should remove old CD-ROM and add new one with different unit number", func() {
						Expect(resultErr).ToNot(HaveOccurred())
						Expect(result).To(HaveLen(2))

						// First operation should be remove.
						removedDevice := verifyRemoveOperation(result[0], ideControllerKey)
						Expect(removedDevice.Key).To(Equal(cdromDeviceKey1))
						Expect(*removedDevice.UnitNumber).To(Equal(int32(0)))

						// Second operation should be add with new placement.
						verifyCdromDeviceConfigSpec(result[1], vimtypes.VirtualDeviceConfigSpecOperationAdd, false, false, true, ideControllerKey, 1, vmiFileName)
					})
				})

				When("multiple CD-ROMs with mixed placement changes", func() {

					BeforeEach(func() {
						vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, vmopv1.VirtualControllerTypeSATA, ptr.To(int32(0)), ptr.To(int32(5)), ptr.To(true), ptr.To(false)),
								builder.DummyCdromSpec(cdromName2, cvmiName, cvmiKind, vmopv1.VirtualControllerTypeIDE, ptr.To(int32(0)), ptr.To(int32(1)), ptr.To(false), ptr.To(false)),
							},
						}

						curDevices = object.VirtualDeviceList{
							builder.DummyIDEController(ideControllerKey, 0, []int32{cdromDeviceKey1, cdromDeviceKey2}),
							builder.DummySATAController(sataControllerKey, 0, []int32{}),
							builder.DummyCdromDevice(cdromDeviceKey1, ideControllerKey, 0, vmiFileName),
							builder.DummyCdromDevice(cdromDeviceKey2, ideControllerKey, 1, cvmiFileName),
						}
					})

					It("should remove and re-add first CD-ROM, keep second CD-ROM unchanged", func() {
						Expect(resultErr).ToNot(HaveOccurred())
						Expect(result).To(HaveLen(2))

						// First CD-ROM: should be removed and re-added.
						removedDevice := verifyRemoveOperation(result[0], ideControllerKey)
						Expect(removedDevice.Key).To(Equal(cdromDeviceKey1))

						// New CD-ROM with SATA controller.
						verifyCdromDeviceConfigSpec(result[1], vimtypes.VirtualDeviceConfigSpecOperationAdd, false, false, true, sataControllerKey, 5, vmiFileName)

						// Verify second CD-ROM does not appear in device changes.
						// Since it has no placement change, it should not be in the result.
						for _, change := range result {
							device := change.GetVirtualDeviceConfigSpec().Device
							if cdrom, ok := device.(*vimtypes.VirtualCdrom); ok {
								backing := cdrom.Backing.(*vimtypes.VirtualCdromIsoBackingInfo)
								Expect(backing.FileName).NotTo(Equal(cvmiFileName))
							}
						}
					})
				})

				When("placement change but target controller does not exist", func() {

					BeforeEach(func() {
						vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								builder.DummyCdromSpec(cdromName1, vmiName, vmiKind, vmopv1.VirtualControllerTypeSATA, ptr.To(int32(0)), ptr.To(int32(3)), ptr.To(true), ptr.To(false)),
							},
						}

						curDevices = object.VirtualDeviceList{
							builder.DummyIDEController(ideControllerKey, 0, []int32{cdromDeviceKey1}),
							builder.DummyCdromDevice(cdromDeviceKey1, ideControllerKey, 0, vmiFileName),
						}
					})

					It("should return an error when target controller is missing", func() {
						Expect(resultErr).To(HaveOccurred())
						Expect(resultErr.Error()).To(ContainSubstring("controller not found"))
					})
				})
			})

		})
	})

	Context("UpdateConfigSpecCdromDeviceConnection", func() {

		var (
			ctx        *builder.TestContextForVCSim
			vmCtx      pkgctx.VirtualMachineContext
			restClient *rest.Client
			k8sClient  ctrlclient.Client
			configInfo *vimtypes.VirtualMachineConfigInfo
			configSpec *vimtypes.VirtualMachineConfigSpec

			updateErr error
		)

		BeforeEach(func() {
			ctx = suite.NewTestContextForVCSim(builder.VCSimTestConfig{
				WithContentLibrary: true,
			})
			vcClient, err := pkgclient.NewClient(ctx, ctx.VCClientConfig)
			Expect(err).ToNot(HaveOccurred())
			restClient = vcClient.RestClient()

			vmCtx = pkgctx.VirtualMachineContext{
				Context: pkgcfg.NewContext(),
				Logger:  suite.GetLogger(),
				VM:      builder.DummyBasicVirtualMachine(vmName, ns),
				MoVM:    mo.VirtualMachine{},
			}
			configInfo = &vimtypes.VirtualMachineConfigInfo{}
			configSpec = &vimtypes.VirtualMachineConfigSpec{}
		})

		JustBeforeEach(func() {
			updateErr = virtualmachine.UpdateConfigSpecCdromDeviceConnection(vmCtx, restClient, k8sClient, configInfo, configSpec)
		})

		Context("Happy Path (no error occurs)", func() {

			BeforeEach(func() {
				// Create a fake K8s client with both namespace & cluster scope ISO type images and their content library item objects.
				k8sInitObjs := builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)
				k8sInitObjs = append(k8sInitObjs, builder.DummyImageAndItemObjectsForCdromBacking(cvmiName, "", cvmiKind, cvmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)...)
				k8sClient = builder.NewFakeClient(k8sInitObjs...)
			})

			When("VM.Spec.Cdrom has no changes", func() {

				BeforeEach(func() {
					// VM has a CD-ROM device with the same backing file name as the image ref in VM.Spec.Cdrom.
					configInfo = &vimtypes.VirtualMachineConfigInfo{
						Hardware: vimtypes.VirtualHardware{
							Device: []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualCdrom{
									VirtualDevice: vimtypes.VirtualDevice{
										Key: cdromDeviceKey1,
										Backing: &vimtypes.VirtualCdromIsoBackingInfo{
											VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
												FileName: vmiFileName,
											},
										},
										Connectable: &vimtypes.VirtualDeviceConnectInfo{
											StartConnected:    true,
											Connected:         false,
											AllowGuestControl: true,
										},
									},
								},
							},
						},
					}

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return no device changes", func() {
					Expect(updateErr).ToNot(HaveOccurred())
					Expect(configSpec.DeviceChange).To(BeEmpty())
				})
			})

			When("VM.Spec.Cdrom updates existing CD-ROM connection state", func() {

				BeforeEach(func() {
					// VM has a connected CD-ROM device with the same backing file name as the image ref in VM.Spec.Cdrom.
					configInfo = &vimtypes.VirtualMachineConfigInfo{
						Hardware: vimtypes.VirtualHardware{
							Device: []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualCdrom{
									VirtualDevice: vimtypes.VirtualDevice{
										Key: cdromDeviceKey1,
										Backing: &vimtypes.VirtualCdromIsoBackingInfo{
											VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
												FileName: vmiFileName,
											},
										},
										Connectable: &vimtypes.VirtualDeviceConnectInfo{
											StartConnected:    true,
											Connected:         false,
											AllowGuestControl: true,
										},
										ControllerKey: ideControllerKey,
										UnitNumber:    new(int32),
									},
								},
							},
						},
					}

					// Update the CD-ROM device to be disconnected and disallow guest control.
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(false),
								Connected:         ptr.To(false),
							},
						},
					}
				})

				It("should return a device change to update the CD-ROM device with expected connection state", func() {
					Expect(updateErr).ToNot(HaveOccurred())
					Expect(configSpec.DeviceChange).To(HaveLen(1))

					verifyCdromDeviceConfigSpec(configSpec.DeviceChange[0], vimtypes.VirtualDeviceConfigSpecOperationEdit, false, false, false, ideControllerKey, 0, vmiFileName)
				})
			})
		})

		Context("Error Path", func() {

			var k8sInitObjs []ctrlclient.Object

			JustBeforeEach(func() {
				k8sClient = builder.NewFakeClient(k8sInitObjs...)

				updateErr = virtualmachine.UpdateConfigSpecCdromDeviceConnection(vmCtx, restClient, k8sClient, configInfo, configSpec)
			})

			// These test cases are similar to those in UpdateCdromDeviceChanges.
			// Instead of checking specific error messages, we verify the general error messages returned by UpdateConfigSpecCdromDeviceConnection.
			When("error getting backing file name by image ref", func() {

				BeforeEach(func() {
					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: "non-existent-vmi",
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(updateErr.Error()).To(ContainSubstring("error getting backing file name by image ref"))
				})
			})

			When("error getting CD-ROM device by backing file name", func() {

				BeforeEach(func() {
					// Use multiple CD-ROM devices with the same backing file name to force an error.
					configInfo = &vimtypes.VirtualMachineConfigInfo{
						Hardware: vimtypes.VirtualHardware{
							Device: []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualCdrom{
									VirtualDevice: vimtypes.VirtualDevice{
										Key: cdromDeviceKey1,
										Backing: &vimtypes.VirtualCdromIsoBackingInfo{
											VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
												FileName: vmiFileName,
											},
										},
									},
								},
								&vimtypes.VirtualCdrom{
									VirtualDevice: vimtypes.VirtualDevice{
										Key: cdromDeviceKey2,
										Backing: &vimtypes.VirtualCdromIsoBackingInfo{
											VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
												FileName: vmiFileName,
											},
										},
									},
								},
							},
						},
					}

					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(updateErr.Error()).To(ContainSubstring("error getting CD-ROM device by backing file name"))
				})
			})

			When("Updating a CD-ROM device that doesn't exist in the VM", func() {

				BeforeEach(func() {
					k8sInitObjs = builder.DummyImageAndItemObjectsForCdromBacking(vmiName, ns, vmiKind, vmiFileName, ctx.ContentLibraryIsoItemID, true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)

					vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
						Cdrom: []vmopv1.VirtualMachineCdromSpec{
							{
								Name: cdromName1,
								Image: vmopv1.VirtualMachineImageRef{
									Name: vmiName,
									Kind: vmiKind,
								},
								AllowGuestControl: ptr.To(true),
								Connected:         ptr.To(true),
							},
						},
					}
				})

				It("should return an error", func() {
					Expect(updateErr.Error()).To(ContainSubstring("no CD-ROM is found for image ref"))
				})
			})
		})
	})
}

// verifyRemoveOperation verifies a CD-ROM remove operation and returns the removed device.
func verifyRemoveOperation(
	deviceConfigSpec vimtypes.BaseVirtualDeviceConfigSpec,
	expectedControllerKey int32) *vimtypes.VirtualCdrom {

	Expect(deviceConfigSpec.GetVirtualDeviceConfigSpec().Operation).To(
		Equal(vimtypes.VirtualDeviceConfigSpecOperationRemove))
	removedDevice := deviceConfigSpec.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualCdrom)
	Expect(removedDevice.ControllerKey).To(Equal(expectedControllerKey))
	return removedDevice
}

// verifyCdromDeviceConfigSpec is a helper function to verify the given device
// config spec is a CD-ROM device change with all the expected properties set.
func verifyCdromDeviceConfigSpec(
	deviceConfigSpec vimtypes.BaseVirtualDeviceConfigSpec,
	op vimtypes.VirtualDeviceConfigSpecOperation,
	startConnected,
	connected, //nolint:unparam
	allowGuestControl bool,
	controllerKey int32,
	unitNumber int32,
	backingFileName string) {

	Expect(deviceConfigSpec.GetVirtualDeviceConfigSpec().Operation).To(Equal(op))

	Expect(deviceConfigSpec.GetVirtualDeviceConfigSpec().Device).To(BeAssignableToTypeOf(&vimtypes.VirtualCdrom{}))
	cdrom := deviceConfigSpec.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualCdrom)
	Expect(cdrom.Connectable).ToNot(BeNil())
	Expect(cdrom.Connectable.StartConnected).To(Equal(startConnected))
	Expect(cdrom.Connectable.Connected).To(Equal(connected))
	Expect(cdrom.Connectable.AllowGuestControl).To(Equal(allowGuestControl))
	Expect(cdrom.ControllerKey).To(Equal(controllerKey))
	Expect(cdrom.UnitNumber).ToNot(BeNil())
	Expect(*cdrom.UnitNumber).To(Equal(unitNumber))

	Expect(cdrom.Backing).To(BeAssignableToTypeOf(&vimtypes.VirtualCdromIsoBackingInfo{}))
	Expect(cdrom.Backing.(*vimtypes.VirtualCdromIsoBackingInfo).FileName).To(Equal(backingFileName))
}

var _ = Describe("CD-ROM creation config", Label(testlabels.Create), func() {
	var (
		vmCtx      pkgctx.VirtualMachineContext
		k8sClient  ctrlclient.Client
		configSpec vimtypes.VirtualMachineConfigSpec
	)

	BeforeEach(func() {
		vmCtx = pkgctx.VirtualMachineContext{
			Context: pkgcfg.NewContextWithDefaultConfig(),
			VM:      builder.DummyBasicVirtualMachine("iso-create", "test-ns"),
		}
		vmCtx.VM.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
			Cdrom: []vmopv1.VirtualMachineCdromSpec{{
				Name:      "installer",
				Image:     vmopv1.VirtualMachineImageRef{Kind: "VirtualMachineImage", Name: "installer"},
				Connected: ptr.To(true), AllowGuestControl: ptr.To(true),
			}},
		}
		objects := builder.DummyImageAndItemObjectsForCdromBacking("installer", "test-ns",
			"VirtualMachineImage", "[iso-datastore] library/installer.iso", "item-1",
			true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)
		objects = append(objects, builder.DummyImageAndItemObjectsForCdromBacking("drivers", "",
			"ClusterVirtualMachineImage", "[other-datastore] library/drivers.iso", "item-2",
			true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)...)
		k8sClient = builder.NewFakeClient(objects...)
		configSpec = vimtypes.VirtualMachineConfigSpec{Name: "iso-create"}
	})

	It("adds controllers before media and preserves connection settings for first boot", func() {
		Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, k8sClient, &configSpec)).To(Succeed())
		Expect(configSpec.DeviceChange).To(HaveLen(3))
		Expect(configSpec.DeviceChange[0].GetVirtualDeviceConfigSpec().Device).To(BeAssignableToTypeOf(&vimtypes.VirtualPCIController{}))
		Expect(configSpec.DeviceChange[1].GetVirtualDeviceConfigSpec().Device).To(BeAssignableToTypeOf(&vimtypes.VirtualAHCIController{}))
		cdrom := configSpec.DeviceChange[2].GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualCdrom)
		Expect(cdrom.Backing.(*vimtypes.VirtualCdromIsoBackingInfo).FileName).To(Equal("[iso-datastore] library/installer.iso"))
		Expect(cdrom.Connectable).To(Equal(&vimtypes.VirtualDeviceConnectInfo{StartConnected: true, AllowGuestControl: true}))
		Expect(cdrom.ControllerKey).To(Equal(configSpec.DeviceChange[1].GetVirtualDeviceConfigSpec().Device.GetVirtualDevice().Key))
		Expect(cdrom.UnitNumber).To(Equal(ptr.To[int32](0)))
	})

	It("retains every ISO backing in the placement spec", func() {
		vmCtx.VM.Spec.Hardware.Cdrom = append(vmCtx.VM.Spec.Hardware.Cdrom, vmopv1.VirtualMachineCdromSpec{
			Name: "drivers", Image: vmopv1.VirtualMachineImageRef{Kind: "ClusterVirtualMachineImage", Name: "drivers"},
		})
		Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, k8sClient, &configSpec)).To(Succeed())
		placement, err := virtualmachine.CreateConfigSpecForPlacement(vmCtx, configSpec, nil, nil)
		Expect(err).NotTo(HaveOccurred())
		keys := map[int32]bool{}
		var paths []string
		var units []int32
		for _, change := range configSpec.DeviceChange {
			d := change.GetVirtualDeviceConfigSpec().Device.GetVirtualDevice()
			Expect(d.Key).To(BeNumerically("<", 0))
			Expect(keys).NotTo(HaveKey(d.Key))
			keys[d.Key] = true
		}
		for _, change := range placement.DeviceChange {
			if cdrom, ok := change.GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualCdrom); ok {
				paths = append(paths, cdrom.Backing.(*vimtypes.VirtualCdromIsoBackingInfo).FileName)
				units = append(units, *cdrom.UnitNumber)
			}
		}
		Expect(paths).To(Equal([]string{"[iso-datastore] library/installer.iso", "[other-datastore] library/drivers.iso"}))
		Expect(units).To(Equal([]int32{0, 1}))
	})

	DescribeTable("honors explicit controller placement",
		func(controllerType vmopv1.VirtualControllerType, bus, unit int32) {
			pkgcfg.SetContext(vmCtx, func(c *pkgcfg.Config) { c.Features.VMSharedDisks = true })
			cd := &vmCtx.VM.Spec.Hardware.Cdrom[0]
			cd.ControllerType, cd.ControllerBusNumber, cd.UnitNumber = controllerType, &bus, &unit
			Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, k8sClient, &configSpec)).To(Succeed())
			controller := configSpec.DeviceChange[1].GetVirtualDeviceConfigSpec().Device.(vimtypes.BaseVirtualController).GetVirtualController()
			cdrom := configSpec.DeviceChange[2].GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualCdrom)
			Expect(controller.BusNumber).To(Equal(bus))
			Expect(cdrom.ControllerKey).To(Equal(controller.Key))
			Expect(cdrom.UnitNumber).To(Equal(&unit))
		},
		Entry("IDE bus 0", vmopv1.VirtualControllerTypeIDE, int32(0), int32(0)),
		Entry("IDE bus 1", vmopv1.VirtualControllerTypeIDE, int32(1), int32(1)),
		Entry("SATA bus 3", vmopv1.VirtualControllerTypeSATA, int32(3), int32(29)),
	)

	It("reuses an existing IDE controller and avoids a disk's occupied unit", func() {
		configSpec.DeviceChange = []vimtypes.BaseVirtualDeviceConfigSpec{
			&vimtypes.VirtualDeviceConfigSpec{Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
				Device: &vimtypes.VirtualIDEController{VirtualController: vimtypes.VirtualController{VirtualDevice: vimtypes.VirtualDevice{Key: -500}}}},
			&vimtypes.VirtualDeviceConfigSpec{Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
				Device: &vimtypes.VirtualDisk{VirtualDevice: vimtypes.VirtualDevice{Key: -501, ControllerKey: -500, UnitNumber: ptr.To[int32](0)}}},
		}
		Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, k8sClient, &configSpec)).To(Succeed())
		Expect(configSpec.DeviceChange).To(HaveLen(3))
		cdrom := configSpec.DeviceChange[2].GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualCdrom)
		Expect(cdrom.ControllerKey).To(Equal(int32(-500)))
		Expect(cdrom.UnitNumber).To(Equal(ptr.To[int32](1)))
		Expect(cdrom.Key).To(BeNumerically("<", -501))
	})

	It("rejects an occupied explicit unit without changing the input config", func() {
		pkgcfg.SetContext(vmCtx, func(c *pkgcfg.Config) { c.Features.VMSharedDisks = true })
		cd := &vmCtx.VM.Spec.Hardware.Cdrom[0]
		cd.ControllerType, cd.ControllerBusNumber, cd.UnitNumber = vmopv1.VirtualControllerTypeIDE, ptr.To[int32](0), ptr.To[int32](0)
		configSpec.DeviceChange = []vimtypes.BaseVirtualDeviceConfigSpec{
			&vimtypes.VirtualDeviceConfigSpec{Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
				Device: &vimtypes.VirtualIDEController{VirtualController: vimtypes.VirtualController{VirtualDevice: vimtypes.VirtualDevice{Key: -500}}}},
			&vimtypes.VirtualDeviceConfigSpec{Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
				Device: &vimtypes.VirtualDisk{VirtualDevice: vimtypes.VirtualDevice{Key: -501, ControllerKey: -500, UnitNumber: ptr.To[int32](0)}}},
		}
		original, err := vimtypes.DeepCopy(configSpec)
		Expect(err).NotTo(HaveOccurred())
		Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, k8sClient, &configSpec)).To(MatchError(ContainSubstring("used unitNumber 0")))
		Expect(configSpec).To(Equal(original))
	})

	It("adds SATA when an IDE controller is full even without its child list", func() {
		configSpec.DeviceChange = []vimtypes.BaseVirtualDeviceConfigSpec{
			&vimtypes.VirtualDeviceConfigSpec{Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
				Device: &vimtypes.VirtualIDEController{VirtualController: vimtypes.VirtualController{VirtualDevice: vimtypes.VirtualDevice{Key: -500}}}},
		}
		for unit := range int32(2) {
			configSpec.DeviceChange = append(configSpec.DeviceChange, &vimtypes.VirtualDeviceConfigSpec{
				Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
				Device:    &vimtypes.VirtualDisk{VirtualDevice: vimtypes.VirtualDevice{Key: -501 - unit, ControllerKey: -500, UnitNumber: ptr.To(unit)}},
			})
		}
		Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, k8sClient, &configSpec)).To(Succeed())
		Expect(configSpec.DeviceChange).To(HaveLen(6))
		sata := configSpec.DeviceChange[4].GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualAHCIController)
		cdrom := configSpec.DeviceChange[5].GetVirtualDeviceConfigSpec().Device.(*vimtypes.VirtualCdrom)
		Expect(cdrom.ControllerKey).To(Equal(sata.Key))
		Expect(cdrom.UnitNumber).To(Equal(ptr.To[int32](0)))
	})

	It("reuses an explicit SATA controller with a disk in another slot", func() {
		pkgcfg.SetContext(vmCtx, func(c *pkgcfg.Config) { c.Features.VMSharedDisks = true })
		cd := &vmCtx.VM.Spec.Hardware.Cdrom[0]
		cd.ControllerType, cd.ControllerBusNumber, cd.UnitNumber = vmopv1.VirtualControllerTypeSATA, ptr.To[int32](2), ptr.To[int32](29)
		configSpec.DeviceChange = []vimtypes.BaseVirtualDeviceConfigSpec{
			&vimtypes.VirtualDeviceConfigSpec{Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
				Device: &vimtypes.VirtualAHCIController{VirtualSATAController: vimtypes.VirtualSATAController{VirtualController: vimtypes.VirtualController{VirtualDevice: vimtypes.VirtualDevice{Key: -500}, BusNumber: 2}}}},
			&vimtypes.VirtualDeviceConfigSpec{Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd,
				Device: &vimtypes.VirtualDisk{VirtualDevice: vimtypes.VirtualDevice{Key: -501, ControllerKey: -500, UnitNumber: ptr.To[int32](0)}}},
		}
		Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, k8sClient, &configSpec)).To(Succeed())
		Expect(configSpec.DeviceChange).To(HaveLen(3))
		Expect(configSpec.DeviceChange[2].GetVirtualDeviceConfigSpec().Device.GetVirtualDevice().ControllerKey).To(Equal(int32(-500)))
	})

	It("returns an error for incomplete explicit placement", func() {
		pkgcfg.SetContext(vmCtx, func(c *pkgcfg.Config) { c.Features.VMSharedDisks = true })
		Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, k8sClient, &configSpec)).To(MatchError(ContainSubstring("missing controller placement")))
		Expect(configSpec.DeviceChange).To(BeEmpty())
	})

	It("rejects duplicate backing paths", func() {
		vmCtx.VM.Spec.Hardware.Cdrom = append(vmCtx.VM.Spec.Hardware.Cdrom, vmCtx.VM.Spec.Hardware.Cdrom[0])
		Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, k8sClient, &configSpec)).To(MatchError(ContainSubstring("duplicate ISO backing")))
		Expect(configSpec.DeviceChange).To(BeEmpty())
	})

	It("fails before returning a partial config when an image is missing", func() {
		vmCtx.VM.Spec.Hardware.Cdrom = append(vmCtx.VM.Spec.Hardware.Cdrom, vmopv1.VirtualMachineCdromSpec{
			Name: "missing", Image: vmopv1.VirtualMachineImageRef{Kind: "VirtualMachineImage", Name: "missing"},
		})
		Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, k8sClient, &configSpec)).To(MatchError(ContainSubstring("failed to resolve CD-ROM \"missing\" image")))
		Expect(configSpec.DeviceChange).To(BeEmpty())
	})

	It("replaces inherited CD-ROM media and remains stable on repeated generation", func() {
		configSpec.DeviceChange = []vimtypes.BaseVirtualDeviceConfigSpec{
			&vimtypes.VirtualDeviceConfigSpec{Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd, Device: &vimtypes.VirtualCdrom{}},
		}
		Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, k8sClient, &configSpec)).To(Succeed())
		Expect(configSpec.DeviceChange).To(HaveLen(3))
		first, err := vimtypes.DeepCopy(configSpec)
		Expect(err).NotTo(HaveOccurred())
		Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, k8sClient, &configSpec)).To(Succeed())
		Expect(configSpec).To(Equal(first))
	})

	It("does not touch a VM without requested media", func() {
		vmCtx.VM.Spec.Hardware = nil
		configSpec.DeviceChange = []vimtypes.BaseVirtualDeviceConfigSpec{
			&vimtypes.VirtualDeviceConfigSpec{Operation: vimtypes.VirtualDeviceConfigSpecOperationAdd, Device: &vimtypes.VirtualCdrom{}},
		}
		Expect(virtualmachine.UpdateConfigSpecCdromsForCreate(vmCtx, nil, nil, &configSpec)).To(Succeed())
		Expect(configSpec.DeviceChange).To(HaveLen(1))
	})
})
