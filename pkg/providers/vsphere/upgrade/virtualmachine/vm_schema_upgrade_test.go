// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine_test

import (
	"context"
	"fmt"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/client-go/tools/events"
	"k8s.io/klog/v2"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	imgregv1a1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	cnsv1alpha1 "github.com/vmware-tanzu/vm-operator/external/vsphere-csi-driver/api/v1alpha1"
	"github.com/vmware-tanzu/vm-operator/pkg"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	ctxop "github.com/vmware-tanzu/vm-operator/pkg/context/operation"
	upgradevm "github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/upgrade/virtualmachine"
	pkgrecord "github.com/vmware-tanzu/vm-operator/pkg/record"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

const (
	testVMIName         = "test-vmi"
	testVMIFileName     = "test-file.iso"
	testLibItemID       = "test-item-id"
	testBiosUUID        = "test-bios-uuid"
	testInstanceUUID    = "test-instance-uuid"
	testNamespace       = "default"
	testDiskUUID1       = "disk-uuid-1"
	testDiskUUID2       = "disk-uuid-2"
	testPVCName1        = "pvc-1"
	testPVCName2        = "pvc-2"
	testPVCVolumeName1  = "pvc-volume-1"
	testPVCVolumeName2  = "pvc-volume-2"
	testAttachmentName1 = "vm-attachment-1"
	testAttachmentName2 = "vm-attachment-2"
	testDiskFileName1   = "[datastore1] vm/disk1.vmdk"
	testDiskFileName2   = "[datastore1] vm/disk2.vmdk"
	testDiskCapacity1   = 10737418240
	testDiskCapacity2   = 21474836480
	testControllerKey   = 1000
	testDiskKey1        = 2000
	testDiskKey2        = 2001
	testMismatchValue   = 99
)

var _ = Describe("ReconcileSchemaUpgrade", func() {

	var (
		ctx       context.Context
		k8sClient ctrlclient.Client
		vm        *vmopv1.VirtualMachine
		moVM      mo.VirtualMachine
	)

	BeforeEach(func() {
		pkg.BuildVersion = "v1.2.3"
		ctx = pkgcfg.NewContextWithDefaultConfig()
		ctx = logr.NewContext(ctx, klog.Background())

		k8sInitObjs := builder.DummyImageAndItemObjectsForCdromBacking(
			testVMIName, "default", "VirtualMachineImage", testVMIFileName, testLibItemID,
			true, true, resource.MustParse("100Mi"), true, true, imgregv1a1.ContentLibraryItemTypeIso)

		k8sClient = builder.NewFakeClient(k8sInitObjs...)

		vm = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				UID:       types.UID("abc-123"),
				Namespace: "default",
			},
		}
		moVM = mo.VirtualMachine{
			Config: &vimtypes.VirtualMachineConfigInfo{},
		}
	})

	When("it should panic", func() {
		When("ctx is nil", func() {
			BeforeEach(func() {
				ctx = nil
			})
			It("should panic", func() {
				fn := func() {
					_ = upgradevm.ReconcileSchemaUpgrade(ctx, k8sClient, vm, moVM)
				}
				Expect(fn).To(PanicWith("context is nil"))
			})
		})

		When("k8sClient is nil", func() {
			JustBeforeEach(func() {
				k8sClient = nil
			})
			It("should panic", func() {
				fn := func() {
					_ = upgradevm.ReconcileSchemaUpgrade(ctx, k8sClient, vm, moVM)
				}
				Expect(fn).To(PanicWith("k8sClient is nil"))
			})
		})

		When("vm is nil", func() {
			JustBeforeEach(func() {
				vm = nil
			})
			It("should panic", func() {
				fn := func() {
					_ = upgradevm.ReconcileSchemaUpgrade(ctx, k8sClient, vm, moVM)
				}
				Expect(fn).To(PanicWith("vm is nil"))
			})
		})

		When("moVM.config is nil", func() {
			BeforeEach(func() {
				moVM.Config = nil
			})
			It("should panic", func() {
				fn := func() {
					_ = upgradevm.ReconcileSchemaUpgrade(ctx, k8sClient, vm, moVM)
				}
				Expect(fn).To(PanicWith("moVM.config is nil"))
			})
		})
	})

	When("it should not panic", func() {
		var (
			expectedErr1 error
			expectedErr2 error
		)

		BeforeEach(func() {
			expectedErr1 = upgradevm.ErrUpgradeSchema
			expectedErr2 = upgradevm.ErrUpgradeObject

		})
		JustBeforeEach(func() {
			err1 := upgradevm.ReconcileSchemaUpgrade(
				ctx,
				k8sClient,
				vm,
				moVM)
			if expectedErr1 == nil {
				Expect(err1).ToNot(HaveOccurred())
			} else {
				Expect(err1).To(MatchError(expectedErr1))
			}

			err2 := upgradevm.ReconcileSchemaUpgrade(
				ctx,
				k8sClient,
				vm,
				moVM)
			if expectedErr2 == nil {
				Expect(err2).ToNot(HaveOccurred())
			} else {
				Expect(err2).To(MatchError(expectedErr2))
			}

			Expect(upgradevm.ReconcileSchemaUpgrade(
				ctx,
				k8sClient,
				vm,
				moVM)).To(Succeed())
		})

		When("the object is already upgraded", func() {
			BeforeEach(func() {
				expectedErr1 = nil
				expectedErr2 = nil

				vm.Annotations = map[string]string{
					pkgconst.UpgradedToBuildVersionAnnotationKey:  pkgcfg.FromContext(ctx).BuildVersion,
					pkgconst.UpgradedToSchemaVersionAnnotationKey: vmopv1.GroupVersion.Version,
				}
				vm.Spec.InstanceUUID = ""
				vm.Spec.BiosUUID = ""
				vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						InstanceID: "",
					},
				}
				moVM.Config = &vimtypes.VirtualMachineConfigInfo{
					InstanceUuid: "123",
					Uuid:         "123",
				}
			})

			When("feature version annotation is missing", func() {
				BeforeEach(func() {
					expectedErr1 = upgradevm.ErrUpgradeObject
					// Remove feature version annotation to simulate upgrade
					delete(vm.Annotations, pkgconst.UpgradedToFeatureVersionAnnotationKey)
				})

				It("should perform object upgrade", func() {
					// Without feature version annotation, upgrade should still occur
					// since the feature versioning is new
					Expect(vm.Spec.InstanceUUID).To(Equal("123"))
					Expect(vm.Spec.BiosUUID).To(Equal("123"))
				})
			})

			When("feature version is outdated", func() {
				BeforeEach(func() {
					expectedErr1 = upgradevm.ErrUpgradeObject
					// Set an old feature version (only base)
					vm.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey] = "1"
					// Enable a new feature that requires upgrade
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMSharedDisks = true
					})
				})

				It("should perform upgrade to add new feature", func() {
					// Upgrade should occur because feature version doesn't include VMSharedDisks
				})
			})

			When("all annotations match current versions", func() {
				BeforeEach(func() {
					// Set feature version to match current activated features
					vm.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey] = "1" // Base only
				})

				It("should not modify any of the fields it would otherwise upgrade", func() {
					Expect(vm.Spec.InstanceUUID).To(BeEmpty())
					Expect(vm.Spec.BiosUUID).To(BeEmpty())
					Expect(vm.Spec.Bootstrap.CloudInit.InstanceID).To(BeEmpty())
				})
			})
		})

		When("the object needs to be upgraded", func() {
			BeforeEach(func() {
				moVM.Config = &vimtypes.VirtualMachineConfigInfo{
					Uuid:         "test-bios-uuid",
					InstanceUuid: "test-instance-uuid",
				}
			})

			assertUpgraded := func() {
				ExpectWithOffset(1, vm.Annotations).To(HaveKeyWithValue(
					pkgconst.UpgradedToBuildVersionAnnotationKey,
					pkgcfg.FromContext(ctx).BuildVersion))
				ExpectWithOffset(1, vm.Annotations).To(HaveKeyWithValue(
					pkgconst.UpgradedToSchemaVersionAnnotationKey,
					vmopv1.GroupVersion.Version))
				ExpectWithOffset(1, vm.Annotations).To(HaveKey(
					pkgconst.UpgradedToFeatureVersionAnnotationKey))
			}

			assertFeatureVersion := func(expected string) {
				ExpectWithOffset(1, vm.Annotations).To(HaveKeyWithValue(
					pkgconst.UpgradedToFeatureVersionAnnotationKey,
					expected))
			}

			Context("Feature version tracking", func() {
				When("no features are enabled", func() {
					It("should set feature version to base only", func() {
						assertUpgraded()
						// Feature version should be "1" (base only)
						assertFeatureVersion("1")
					})
				})

				When("VMSharedDisks feature is enabled", func() {
					BeforeEach(func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMSharedDisks = true
						})
					})

					It("should set feature version including VMSharedDisks and AllDisksArePVCs", func() {
						assertUpgraded()
						// Feature version should be "7" (base=1 | VMSharedDisks=2 | AllDisksArePVCs=4)
						// VMSharedDisks enables both VMSharedDisks and AllDisksArePVCs features
						assertFeatureVersion("7")
					})
				})

				When("AllDisksArePVCs feature is enabled", func() {
					BeforeEach(func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.AllDisksArePVCs = true
						})
					})

					It("should set feature version including AllDisksArePVCs", func() {
						assertUpgraded()
						// Feature version should be "5" (base=1 | AllDisksArePVCs=4)
						assertFeatureVersion("5")
					})
				})

				When("both VMSharedDisks and AllDisksArePVCs features are enabled", func() {
					BeforeEach(func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMSharedDisks = true
							config.Features.AllDisksArePVCs = true
						})
					})

					It("should set feature version including both features", func() {
						assertUpgraded()
						// Feature version should be "7" (base=1 | VMSharedDisks=2 | AllDisksArePVCs=4)
						assertFeatureVersion("7")
					})
				})

				When("VMServiceClasslessVM feature is enabled", func() {
					BeforeEach(func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMServiceClasslessVM = true
						})

						vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{Name: "eth0"},
							},
						}
					})

					When("VC VM has an vmxnet3 NIC", func() {
						BeforeEach(func() {
							moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualVmxnet3{},
							}
						})
						It("should backfill NIC type from moVM", func() {
							assertUpgraded()
							assertFeatureVersion("9")
							Expect(vm.Spec.Network.Interfaces[0].Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3))
						})
					})

					When("VC VM has an SR-IOV NIC", func() {
						BeforeEach(func() {
							moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualSriovEthernetCard{},
							}
						})
						It("should backfill SRIOV from moVM", func() {
							assertUpgraded()
							assertFeatureVersion("9")
							Expect(vm.Spec.Network.Interfaces[0].Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeSRIOV))
						})
					})

					When("VC VM has an more EthCards than VM Spec interfaces", func() {
						BeforeEach(func() {
							moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualVmxnet2{},
								&vimtypes.VirtualPCNet32{},
							}
						})
						It("should backfill NIC type from moVM and ignore extra", func() {
							assertUpgraded()
							assertFeatureVersion("9")
							Expect(vm.Spec.Network.Interfaces[0].Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet2))
						})
					})

					When("VM Spec interfaces than EthCards", func() {
						BeforeEach(func() {
							vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{Name: "eth0-vmxnet3"},
								{Name: "eth1-e1000"},
								{Name: "eth2-e1000e"},
								{Name: "eth3-vmxnet2"},
								{Name: "eth4-pcnet32"},
								{Name: "eth5-sriov"},
								{Name: "eth6-default"}, // gets vmxnet3 default
							}

							moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualVmxnet3{},
								&vimtypes.VirtualE1000{},
								&vimtypes.VirtualE1000e{},
								&vimtypes.VirtualVmxnet2{},
								&vimtypes.VirtualPCNet32{},
								&vimtypes.VirtualSriovEthernetCard{},
							}
						})
						It("should backfill types from moVM and default to vmxnet3", func() {
							assertUpgraded()
							assertFeatureVersion("9")
							Expect(vm.Spec.Network.Interfaces[0].Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3))
							Expect(vm.Spec.Network.Interfaces[1].Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeE1000))
							Expect(vm.Spec.Network.Interfaces[2].Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeE1000e))
							Expect(vm.Spec.Network.Interfaces[3].Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet2))
							Expect(vm.Spec.Network.Interfaces[4].Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypePCNet32))
							Expect(vm.Spec.Network.Interfaces[5].Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeSRIOV))
							Expect(vm.Spec.Network.Interfaces[6].Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3))
						})
					})

					When("VC VM has ExtraConfig vmx field set", func() {
						BeforeEach(func() {
							moVM.Config.ExtraConfig = []vimtypes.BaseOptionValue{
								&vimtypes.OptionValue{
									Key:   "numa.vcpu.preferHT",
									Value: "TRUE",
								},
							}
						})
						It("should backfill spec.advanced from moVM ExtraConfig", func() {
							assertUpgraded()
							assertFeatureVersion("9")
							Expect(vm.Spec.Advanced).ToNot(BeNil())
							Expect(vm.Spec.Advanced.PreferHTEnabled).ToNot(BeNil())
							Expect(*vm.Spec.Advanced.PreferHTEnabled).To(BeTrue())
						})
					})

					When("VC VM has VMXNet3 NIC with UPTv2Enabled=true", func() {
						BeforeEach(func() {
							uptv2 := true
							moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualVmxnet3{Uptv2Enabled: &uptv2},
							}
						})
						It("should backfill vmxnet3.UPTv2Enabled from moVM device", func() {
							assertUpgraded()
							assertFeatureVersion("9")
							Expect(vm.Spec.Network.Interfaces[0].VMXNet3).ToNot(BeNil())
							Expect(vm.Spec.Network.Interfaces[0].VMXNet3.UPTv2Enabled).ToNot(BeNil())
							Expect(*vm.Spec.Network.Interfaces[0].VMXNet3.UPTv2Enabled).To(BeTrue())
						})
					})

					When("VC VM has NIC with positive NUMA node assignment", func() {
						BeforeEach(func() {
							dev := &vimtypes.VirtualVmxnet3{}
							dev.NumaNode = ptr.To(int32(2))
							moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{dev}
						})
						It("should backfill VNUMANodeID from moVM device", func() {
							assertUpgraded()
							assertFeatureVersion("9")
							Expect(vm.Spec.Network.Interfaces[0].VNUMANodeID).ToNot(BeNil())
							Expect(*vm.Spec.Network.Interfaces[0].VNUMANodeID).To(Equal(int32(2)))
						})
					})
				})

				When("VMNetworkUnitNumbers feature is enabled", func() {
					var rec *events.FakeRecorder

					BeforeEach(func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMNetworkUnitNumbers = true
						})

						// The backfill emits a Warning event for zip-matched
						// interfaces via the context recorder; without one it
						// panics. The production reconcile context always
						// carries a recorder.
						rec = events.NewFakeRecorder(100)
						ctx = pkgrecord.WithContext(ctx, pkgrecord.New(rec))

						vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{Name: "eth0"},
							},
						}
					})

					ethCardWithUnit := func(key int32, unit *int32) vimtypes.BaseVirtualDevice {
						dev := &vimtypes.VirtualVmxnet3{}
						dev.Key = key
						dev.UnitNumber = unit
						return dev
					}

					When("VC VM has a NIC with an observed unit number", func() {
						BeforeEach(func() {
							moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
								ethCardWithUnit(4000, ptr.To(int32(7))),
							}
						})

						It("should backfill the observed unit number and stamp the bit", func() {
							assertUpgraded()
							// base=1 | NICUnitNumbers=16
							assertFeatureVersion("17")
							Expect(vm.Spec.Network.Interfaces[0].UnitNumber).To(Equal(ptr.To(int32(7))))
						})

						It("should emit the zip-ambiguity event for positionally matched interfaces", func() {
							// "eth0" has no Network ref or MAC, so the hodgepodge
							// matcher cannot claim a device: the record comes from
							// the positional zip, which is the only case that
							// leaves no trace in the spec (G8.2).
							assertUpgraded()
							Expect(rec.Events).To(HaveLen(1))
							Expect(<-rec.Events).To(SatisfyAll(
								ContainSubstring("NICUnitNumberBackfillAmbiguous"),
								ContainSubstring("eth0")))
						})
					})

					When("spec already carries explicit unit numbers", func() {
						BeforeEach(func() {
							vm.Spec.Network.Interfaces[0].UnitNumber = ptr.To(int32(9))
							moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
								ethCardWithUnit(4000, ptr.To(int32(7))),
							}
						})

						It("should leave the explicit value untouched (spec wins, no event)", func() {
							assertUpgraded()
							assertFeatureVersion("17")
							Expect(vm.Spec.Network.Interfaces[0].UnitNumber).To(Equal(ptr.To(int32(9))))
							Expect(rec.Events).To(BeEmpty())
						})
					})

					When("VM has no interfaces", func() {
						BeforeEach(func() {
							vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
						})

						It("should record nothing but still stamp the bit", func() {
							assertUpgraded()
							assertFeatureVersion("17")
						})
					})

					When("observed value would duplicate an explicit spec value", func() {
						// eth0's explicit value pins slot 7, whose device is
						// therefore reserved from the zip; eth1 zips with the
						// slot-8 device and is recorded.
						BeforeEach(func() {
							vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{Name: "eth0", UnitNumber: ptr.To(int32(7))},
								{Name: "eth1"},
							}
							moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
								ethCardWithUnit(4000, ptr.To(int32(7))),
								ethCardWithUnit(4001, ptr.To(int32(8))),
							}
						})

						It("should reserve the pinned slot and record the rest, bit still stamped", func() {
							assertUpgraded()
							assertFeatureVersion("17")
							Expect(vm.Spec.Network.Interfaces[0].UnitNumber).To(Equal(ptr.To(int32(7))))
							Expect(vm.Spec.Network.Interfaces[1].UnitNumber).To(Equal(ptr.To(int32(8))))
							Expect(rec.Events).To(HaveLen(1))
						})
					})

					When("the only free device is the one an explicit spec value claims", func() {
						// G7/I13: the backfill must never write a spec the API
						// would reject. eth0's explicit 7 claims the only device's
						// slot, so eth1's write is skipped and eth1 stays nil; the
						// mutator numbers it on this same patch (I18).
						BeforeEach(func() {
							vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{Name: "eth0", UnitNumber: ptr.To(int32(7))},
								{Name: "eth1"},
							}
							moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
								ethCardWithUnit(4000, ptr.To(int32(7))),
							}
						})

						It("should skip the duplicate write, leave the interface nil, bit still stamped", func() {
							assertUpgraded()
							assertFeatureVersion("17")
							Expect(vm.Spec.Network.Interfaces[0].UnitNumber).To(Equal(ptr.To(int32(7))))
							Expect(vm.Spec.Network.Interfaces[1].UnitNumber).To(BeNil())
							Expect(rec.Events).To(BeEmpty())
						})
					})
				})
				When("VMNetworkUnitNumbers and VMServiceClasslessVM features are enabled", func() {
					const netName = "my-network"

					ethCard := func(
						dev vimtypes.BaseVirtualDevice,
						key, unit int32,
						mac string) vimtypes.BaseVirtualDevice {

						card := dev.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard()
						card.Key = key
						card.UnitNumber = ptr.To(unit)
						card.MacAddress = mac
						card.Backing = &vimtypes.VirtualEthernetCardNetworkBackingInfo{
							VirtualDeviceDeviceBackingInfo: vimtypes.VirtualDeviceDeviceBackingInfo{
								DeviceName: netName,
							},
						}
						return dev
					}

					BeforeEach(func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMNetworkUnitNumbers = true
							config.Features.VMServiceClasslessVM = true
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeNamed
						})
						ctx = pkgrecord.WithContext(ctx,
							pkgrecord.New(events.NewFakeRecorder(100)))

						// The interfaces are listed in the reverse order of
						// their devices. Only matching by MAC pairs them
						// correctly.
						vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name:    "eth0",
									MACAddr: "00:50:56:00:00:02",
									Network: &vmopv1common.PartialObjectRef{Name: netName},
								},
								{
									Name:    "eth1",
									MACAddr: "00:50:56:00:00:01",
									Network: &vmopv1common.PartialObjectRef{Name: netName},
								},
							},
						}
						moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
							ethCard(&vimtypes.VirtualE1000{}, 4000, 7, "00:50:56:00:00:01"),
							ethCard(&vimtypes.VirtualVmxnet3{}, 4001, 8, "00:50:56:00:00:02"),
						}
					})

					It("should record each type from the device the unit number names", func() {
						// The unit-number backfill runs first and matches by
						// MAC. The NIC config backfill then pairs by unit
						// number. In the other order it would zip by
						// position and give eth0 the E1000's type.
						assertUpgraded()
						// base=1 | TelcoVMServiceAPI=8 | NICUnitNumbers=16
						assertFeatureVersion("25")
						Expect(vm.Spec.Network.Interfaces[0].UnitNumber).To(Equal(ptr.To(int32(8))))
						Expect(vm.Spec.Network.Interfaces[0].Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3))
						Expect(vm.Spec.Network.Interfaces[1].UnitNumber).To(Equal(ptr.To(int32(7))))
						Expect(vm.Spec.Network.Interfaces[1].Type).To(Equal(vmopv1.VirtualMachineNetworkInterfaceTypeE1000))
					})
				})
			})

			When("VMNetworkUnitNumbers feature is disabled", func() {
				BeforeEach(func() {
					vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
						Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
							{Name: "eth0"},
						},
					}
					moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
						func() vimtypes.BaseVirtualDevice {
							dev := &vimtypes.VirtualVmxnet3{}
							dev.Key = 4000
							dev.UnitNumber = ptr.To(int32(7))
							return dev
						}(),
					}
				})

				It("should not backfill unit numbers even without the bit", func() {
					assertUpgraded()
					assertFeatureVersion("1")
					Expect(vm.Spec.Network.Interfaces[0].UnitNumber).To(BeNil())
				})
			})

			Context("BIOS UUID reconciliation", func() {
				When("BIOS UUID is empty in VM spec", func() {
					It("should set BIOS UUID from moVM", func() {
						assertUpgraded()
						Expect(vm.Spec.BiosUUID).To(Equal("test-bios-uuid"))
					})
				})

				When("BIOS UUID is already set in VM spec", func() {
					BeforeEach(func() {
						vm.Spec.BiosUUID = "existing-bios-uuid"
					})
					It("should not modify existing BIOS UUID", func() {
						Expect(vm.Spec.BiosUUID).To(Equal("existing-bios-uuid"))
					})
				})

				When("moVM config UUID is empty", func() {
					BeforeEach(func() {
						moVM.Config.Uuid = ""
					})
					It("should not set BIOS UUID", func() {
						Expect(vm.Spec.BiosUUID).To(BeEmpty())
					})
				})
			})

			Context("Instance UUID reconciliation", func() {
				When("Instance UUID is empty in VM spec", func() {
					It("should set Instance UUID from moVM", func() {
						assertUpgraded()
						Expect(vm.Spec.InstanceUUID).To(Equal("test-instance-uuid"))
					})
				})

				When("Instance UUID is already set in VM spec", func() {
					BeforeEach(func() {
						vm.Spec.InstanceUUID = "existing-instance-uuid"
					})
					It("should not modify existing Instance UUID", func() {
						Expect(vm.Spec.InstanceUUID).To(Equal("existing-instance-uuid"))
					})
				})

				When("moVM config InstanceUuid is empty", func() {
					BeforeEach(func() {
						moVM.Config.InstanceUuid = ""
					})
					It("should not set Instance UUID", func() {
						Expect(vm.Spec.InstanceUUID).To(BeEmpty())
					})
				})
			})

			Context("CloudInit instance UUID reconciliation", func() {
				When("VM has CloudInit bootstrap configuration", func() {
					BeforeEach(func() {
						vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
					})

					When("CloudInit InstanceID is empty", func() {
						It("should generate CloudInit InstanceID", func() {
							assertUpgraded()
							Expect(vm.Spec.Bootstrap.CloudInit.InstanceID).ToNot(BeEmpty())
						})
					})

					When("CloudInit InstanceID is already set", func() {
						BeforeEach(func() {
							vm.Spec.Bootstrap.CloudInit.InstanceID = "existing-cloud-init-id"
						})
						It("should not modify existing CloudInit InstanceID", func() {
							Expect(vm.Spec.Bootstrap.CloudInit.InstanceID).To(Equal("existing-cloud-init-id"))
						})
					})
				})

				When("VM has no bootstrap configuration", func() {
					It("should not set CloudInit InstanceID", func() {
						Expect(vm.Spec.Bootstrap).To(BeNil())
					})
				})

				When("VM has bootstrap but no CloudInit configuration", func() {
					BeforeEach(func() {
						vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{}
					})
					It("should not set CloudInit InstanceID", func() {
						Expect(vm.Spec.Bootstrap.CloudInit).To(BeNil())
					})
				})
			})

			Context("Incremental feature upgrade", func() {
				When("VM has base feature version but VMSharedDisks is newly enabled", func() {
					BeforeEach(func() {
						expectedErr1 = upgradevm.ErrUpgradeObject
						expectedErr2 = nil

						// VM was previously upgraded with only base features
						vm.Annotations = map[string]string{
							pkgconst.UpgradedToBuildVersionAnnotationKey:   pkgcfg.FromContext(ctx).BuildVersion,
							pkgconst.UpgradedToSchemaVersionAnnotationKey:  vmopv1.GroupVersion.Version,
							pkgconst.UpgradedToFeatureVersionAnnotationKey: "1", // Base only
						}
						// Now VMSharedDisks is enabled
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMSharedDisks = true
						})
						// Add a controller to test controller reconciliation
						moVM.Config.Hardware = vimtypes.VirtualHardware{
							Device: []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualIDEController{
									VirtualController: vimtypes.VirtualController{
										VirtualDevice: vimtypes.VirtualDevice{Key: 200},
										BusNumber:     0,
									},
								},
							},
						}
					})

					It("should upgrade to include VMSharedDisks and AllDisksArePVCs features", func() {
						assertUpgraded()
						// Feature version should now be "7" (base=1 | VMSharedDisks=2 | AllDisksArePVCs=4)
						// VMSharedDisks enables both features
						assertFeatureVersion("7")
						// Controller should be reconciled
						Expect(vm.Spec.Hardware).ToNot(BeNil())
						Expect(vm.Spec.Hardware.IDEControllers).To(HaveLen(1))
					})
				})

				When("VM has base feature version but AllDisksArePVCs is newly enabled", func() {
					BeforeEach(func() {
						expectedErr1 = upgradevm.ErrUpgradeObject
						expectedErr2 = nil

						// VM was previously upgraded with only base features
						vm.Annotations = map[string]string{
							pkgconst.UpgradedToBuildVersionAnnotationKey:   pkgcfg.FromContext(ctx).BuildVersion,
							pkgconst.UpgradedToSchemaVersionAnnotationKey:  vmopv1.GroupVersion.Version,
							pkgconst.UpgradedToFeatureVersionAnnotationKey: "1", // Base only
						}
						// Now AllDisksArePVCs is enabled
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.AllDisksArePVCs = true
						})
					})

					It("should upgrade to include AllDisksArePVCs feature", func() {
						assertUpgraded()
						// Feature version should now be "5" (base=1 | AllDisksArePVCs=4)
						assertFeatureVersion("5")
					})
				})

				When("VM has base+AllDisksArePVCs but VMSharedDisks is newly enabled", func() {
					BeforeEach(func() {
						expectedErr1 = upgradevm.ErrUpgradeObject
						expectedErr2 = nil

						// VM was previously upgraded with base and AllDisksArePVCs
						vm.Annotations = map[string]string{
							pkgconst.UpgradedToBuildVersionAnnotationKey:   pkgcfg.FromContext(ctx).BuildVersion,
							pkgconst.UpgradedToSchemaVersionAnnotationKey:  vmopv1.GroupVersion.Version,
							pkgconst.UpgradedToFeatureVersionAnnotationKey: "5", // base=1 | AllDisksArePVCs=4
						}
						// Now VMSharedDisks is also enabled
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.AllDisksArePVCs = true
							config.Features.VMSharedDisks = true
						})
						// Add a controller to test controller reconciliation
						moVM.Config.Hardware = vimtypes.VirtualHardware{
							Device: []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualIDEController{
									VirtualController: vimtypes.VirtualController{
										VirtualDevice: vimtypes.VirtualDevice{Key: 200},
										BusNumber:     0,
									},
								},
							},
						}
					})

					It("should upgrade to include all features", func() {
						assertUpgraded()
						// Feature version should now be "7" (base=1 | VMSharedDisks=2 | AllDisksArePVCs=4)
						assertFeatureVersion("7")
						// Controller should be reconciled
						Expect(vm.Spec.Hardware).ToNot(BeNil())
						Expect(vm.Spec.Hardware.IDEControllers).To(HaveLen(1))
					})
				})
			})

			Context("Conditional upgrade execution based on features", func() {
				When("VMSharedDisks feature is not enabled", func() {
					BeforeEach(func() {
						// VMSharedDisks is NOT enabled
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMSharedDisks = false
						})
						// Add a controller that would normally be reconciled
						moVM.Config.Hardware = vimtypes.VirtualHardware{
							Device: []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualIDEController{
									VirtualController: vimtypes.VirtualController{
										VirtualDevice: vimtypes.VirtualDevice{Key: 200},
										BusNumber:     0,
									},
								},
							},
						}
					})

					It("should not reconcile controllers or devices", func() {
						assertUpgraded()
						// Controllers should not be reconciled
						Expect(vm.Spec.Hardware).To(BeNil())
						// Feature version should only have base
						assertFeatureVersion("1")
					})
				})

				When("neither AllDisksArePVCs nor VMSharedDisks is enabled", func() {
					BeforeEach(func() {
						// Both features are NOT enabled
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMSharedDisks = false
							config.Features.AllDisksArePVCs = false
						})
					})

					It("should only perform base upgrades", func() {
						assertUpgraded()
						// Only base features should be upgraded
						Expect(vm.Spec.BiosUUID).To(Equal("test-bios-uuid"))
						Expect(vm.Spec.InstanceUUID).To(Equal("test-instance-uuid"))
						// Feature version should only have base
						assertFeatureVersion("1")
					})
				})
			})

			Context("Controller reconciliation", func() {
				BeforeEach(func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMSharedDisks = true
					})
				})

				Context("IDE Controllers", func() {
					BeforeEach(func() {
						moVM.Config.Hardware = vimtypes.VirtualHardware{
							Device: []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualIDEController{
									VirtualController: vimtypes.VirtualController{
										VirtualDevice: vimtypes.VirtualDevice{
											Key: 200,
										},
										BusNumber: 0,
									},
								},
							},
						}
					})

					It("should add IDE controller to VM spec", func() {
						Expect(vm.Spec.Hardware).ToNot(BeNil())
						Expect(vm.Spec.Hardware.IDEControllers).To(HaveLen(1))
						Expect(vm.Spec.Hardware.IDEControllers[0].BusNumber).To(Equal(int32(0)))
					})

					When("IDE controller already exists in VM spec", func() {
						BeforeEach(func() {
							vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
								IDEControllers: []vmopv1.IDEControllerSpec{
									{BusNumber: 0},
								},
							}
						})
						It("should not add duplicate IDE controller", func() {
							Expect(vm.Spec.Hardware.IDEControllers).To(HaveLen(1))
						})
					})
				})

				Context("NVME Controllers", func() {
					BeforeEach(func() {
						moVM.Config.Hardware = vimtypes.VirtualHardware{
							Device: []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualNVMEController{
									VirtualController: vimtypes.VirtualController{
										VirtualDevice: vimtypes.VirtualDevice{
											Key: 300,
										},
										BusNumber: 0,
									},
									SharedBus: string(vimtypes.VirtualNVMEControllerSharingNoSharing),
								},
							},
						}
					})

					It("should add NVME controller to VM spec", func() {
						Expect(vm.Spec.Hardware).ToNot(BeNil())
						Expect(vm.Spec.Hardware.NVMEControllers).To(HaveLen(1))
						controller := vm.Spec.Hardware.NVMEControllers[0]
						Expect(controller.BusNumber).To(Equal(int32(0)))
						Expect(controller.SharingMode).To(Equal(vmopv1.VirtualControllerSharingModeNone))
					})

					When("NVME controller already exists in VM spec", func() {
						BeforeEach(func() {
							vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
								NVMEControllers: []vmopv1.NVMEControllerSpec{
									{BusNumber: 0},
								},
							}
						})
						It("should not add duplicate NVME controller", func() {
							Expect(vm.Spec.Hardware.NVMEControllers).To(HaveLen(1))
						})
					})

					When("NVME controller has physical sharing", func() {
						BeforeEach(func() {
							moVM.Config.Hardware.Device[0].(*vimtypes.VirtualNVMEController).SharedBus = string(vimtypes.VirtualNVMEControllerSharingPhysicalSharing)
						})
						It("should set physical sharing mode", func() {
							controller := vm.Spec.Hardware.NVMEControllers[0]
							Expect(controller.SharingMode).To(Equal(vmopv1.VirtualControllerSharingModePhysical))
						})
					})
				})

				Context("SATA Controllers", func() {
					BeforeEach(func() {
						moVM.Config.Hardware = vimtypes.VirtualHardware{
							Device: []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualAHCIController{
									VirtualSATAController: vimtypes.VirtualSATAController{
										VirtualController: vimtypes.VirtualController{
											VirtualDevice: vimtypes.VirtualDevice{
												Key: 400,
											},
											BusNumber: 0,
										},
									},
								},
							},
						}
					})

					It("should add SATA controller to VM spec", func() {
						Expect(vm.Spec.Hardware).ToNot(BeNil())
						Expect(vm.Spec.Hardware.SATAControllers).To(HaveLen(1))
						controller := vm.Spec.Hardware.SATAControllers[0]
						Expect(controller.BusNumber).To(Equal(int32(0)))
					})

					When("SATA controller already exists in VM spec", func() {
						BeforeEach(func() {
							vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
								SATAControllers: []vmopv1.SATAControllerSpec{
									{BusNumber: 0},
								},
							}
						})
						It("should not add duplicate SATA controller", func() {
							Expect(vm.Spec.Hardware.SATAControllers).To(HaveLen(1))
						})
					})
				})

				Context("SCSI Controllers", func() {
					When("ParaVirtual SCSI Controller", func() {
						BeforeEach(func() {
							moVM.Config.Hardware = vimtypes.VirtualHardware{
								Device: []vimtypes.BaseVirtualDevice{
									&vimtypes.ParaVirtualSCSIController{
										VirtualSCSIController: vimtypes.VirtualSCSIController{
											VirtualController: vimtypes.VirtualController{
												VirtualDevice: vimtypes.VirtualDevice{
													Key: 1000,
												},
												BusNumber: 0,
											},
											SharedBus: vimtypes.VirtualSCSISharingNoSharing,
										},
									},
								},
							}
						})

						It("should add ParaVirtual SCSI controller to VM spec", func() {
							Expect(vm.Spec.Hardware).ToNot(BeNil())
							Expect(vm.Spec.Hardware.SCSIControllers).To(HaveLen(1))
							controller := vm.Spec.Hardware.SCSIControllers[0]
							Expect(controller.BusNumber).To(Equal(int32(0)))
							Expect(controller.Type).To(Equal(vmopv1.SCSIControllerTypeParaVirtualSCSI))
							Expect(controller.SharingMode).To(Equal(vmopv1.VirtualControllerSharingModeNone))
						})
					})

					When("LSI Logic SCSI Controller", func() {
						BeforeEach(func() {
							moVM.Config.Hardware = vimtypes.VirtualHardware{
								Device: []vimtypes.BaseVirtualDevice{
									&vimtypes.VirtualLsiLogicController{
										VirtualSCSIController: vimtypes.VirtualSCSIController{
											VirtualController: vimtypes.VirtualController{
												VirtualDevice: vimtypes.VirtualDevice{
													Key: 1001,
												},
												BusNumber: 1,
											},
											SharedBus: vimtypes.VirtualSCSISharingPhysicalSharing,
										},
									},
								},
							}
						})

						It("should add LSI Logic SCSI controller to VM spec", func() {
							Expect(vm.Spec.Hardware).ToNot(BeNil())
							Expect(vm.Spec.Hardware.SCSIControllers).To(HaveLen(1))
							controller := vm.Spec.Hardware.SCSIControllers[0]
							Expect(controller.BusNumber).To(Equal(int32(1)))
							Expect(controller.Type).To(Equal(vmopv1.SCSIControllerTypeLsiLogic))
							Expect(controller.SharingMode).To(Equal(vmopv1.VirtualControllerSharingModePhysical))
						})
					})

					When("LSI Logic SAS SCSI Controller", func() {
						BeforeEach(func() {
							moVM.Config.Hardware = vimtypes.VirtualHardware{
								Device: []vimtypes.BaseVirtualDevice{
									&vimtypes.VirtualLsiLogicSASController{
										VirtualSCSIController: vimtypes.VirtualSCSIController{
											VirtualController: vimtypes.VirtualController{
												VirtualDevice: vimtypes.VirtualDevice{
													Key: 1002,
												},
												BusNumber: 2,
											},
											SharedBus: vimtypes.VirtualSCSISharingVirtualSharing,
										},
									},
								},
							}
						})

						It("should add LSI Logic SAS SCSI controller to VM spec", func() {
							Expect(vm.Spec.Hardware).ToNot(BeNil())
							Expect(vm.Spec.Hardware.SCSIControllers).To(HaveLen(1))
							controller := vm.Spec.Hardware.SCSIControllers[0]
							Expect(controller.BusNumber).To(Equal(int32(2)))
							Expect(controller.Type).To(Equal(vmopv1.SCSIControllerTypeLsiLogicSAS))
							Expect(controller.SharingMode).To(Equal(vmopv1.VirtualControllerSharingModeVirtual))
						})
					})

					When("Bus Logic SCSI Controller", func() {
						BeforeEach(func() {
							moVM.Config.Hardware = vimtypes.VirtualHardware{
								Device: []vimtypes.BaseVirtualDevice{
									&vimtypes.VirtualBusLogicController{
										VirtualSCSIController: vimtypes.VirtualSCSIController{
											VirtualController: vimtypes.VirtualController{
												VirtualDevice: vimtypes.VirtualDevice{
													Key: 1003,
												},
												BusNumber: 3,
											},
										},
									},
								},
							}
						})

						It("should add Bus Logic SCSI controller to VM spec", func() {
							Expect(vm.Spec.Hardware).ToNot(BeNil())
							Expect(vm.Spec.Hardware.SCSIControllers).To(HaveLen(1))
							controller := vm.Spec.Hardware.SCSIControllers[0]
							Expect(controller.BusNumber).To(Equal(int32(3)))
							Expect(controller.Type).To(Equal(vmopv1.SCSIControllerTypeBusLogic))
						})
					})

					When("SCSI controller already exists in VM spec", func() {
						BeforeEach(func() {
							vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
								SCSIControllers: []vmopv1.SCSIControllerSpec{
									{BusNumber: 0},
								},
							}
							moVM.Config.Hardware = vimtypes.VirtualHardware{
								Device: []vimtypes.BaseVirtualDevice{
									&vimtypes.ParaVirtualSCSIController{
										VirtualSCSIController: vimtypes.VirtualSCSIController{
											VirtualController: vimtypes.VirtualController{
												VirtualDevice: vimtypes.VirtualDevice{
													Key: 1000,
												},
												BusNumber: 0,
											},
										},
									},
								},
							}
						})
						It("should not add duplicate SCSI controller", func() {
							Expect(vm.Spec.Hardware.SCSIControllers).To(HaveLen(1))
						})
					})
				})

				Context("Multiple controllers", func() {
					BeforeEach(func() {
						moVM.Config.Hardware = vimtypes.VirtualHardware{
							Device: []vimtypes.BaseVirtualDevice{
								&vimtypes.VirtualIDEController{
									VirtualController: vimtypes.VirtualController{
										VirtualDevice: vimtypes.VirtualDevice{Key: 200},
										BusNumber:     0,
									},
								},
								&vimtypes.VirtualNVMEController{
									VirtualController: vimtypes.VirtualController{
										VirtualDevice: vimtypes.VirtualDevice{Key: 300},
										BusNumber:     0,
									},
									SharedBus: string(vimtypes.VirtualNVMEControllerSharingNoSharing),
								},
								&vimtypes.ParaVirtualSCSIController{
									VirtualSCSIController: vimtypes.VirtualSCSIController{
										VirtualController: vimtypes.VirtualController{
											VirtualDevice: vimtypes.VirtualDevice{Key: 1000},
											BusNumber:     0,
										},
									},
								},
							},
						}
					})

					It("should add all controller types", func() {
						Expect(vm.Spec.Hardware).ToNot(BeNil())
						Expect(vm.Spec.Hardware.IDEControllers).To(HaveLen(1))
						Expect(vm.Spec.Hardware.NVMEControllers).To(HaveLen(1))
						Expect(vm.Spec.Hardware.SCSIControllers).To(HaveLen(1))
					})
				})
			})

		})
	})

	Context("reconcileVirtualCDROMs", func() {
		var (
			cdromSpec    vmopv1.VirtualMachineCdromSpec
			moVM         mo.VirtualMachine
			expectedErr1 error
			expectedErr2 error
		)

		BeforeEach(func() {
			expectedErr1 = upgradevm.ErrUpgradeSchema
			expectedErr2 = upgradevm.ErrUpgradeObject

			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMSharedDisks = true
			})
			cdromSpec = vmopv1.VirtualMachineCdromSpec{
				Image: vmopv1.VirtualMachineImageRef{
					Kind: "VirtualMachineImage",
					Name: "test-vmi",
				},
			}
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				Cdrom: []vmopv1.VirtualMachineCdromSpec{cdromSpec},
			}
			moVM = mo.VirtualMachine{
				Config: &vimtypes.VirtualMachineConfigInfo{
					Hardware: vimtypes.VirtualHardware{
						Device: []vimtypes.BaseVirtualDevice{},
					},
				},
			}
		})

		JustBeforeEach(func() {
			err1 := upgradevm.ReconcileSchemaUpgrade(ctx, k8sClient, vm, moVM)
			if expectedErr1 == nil {
				Expect(err1).ToNot(HaveOccurred())
			} else {
				Expect(err1).To(MatchError(expectedErr1))
			}

			err2 := upgradevm.ReconcileSchemaUpgrade(ctx, k8sClient, vm, moVM)
			if expectedErr2 == nil {
				Expect(err2).ToNot(HaveOccurred())
			} else {
				Expect(err2).To(MatchError(expectedErr2))
			}
		})

		When("VM has no CD-ROM specs", func() {
			BeforeEach(func() {
				vm.Spec.Hardware = nil
			})

			It("should skip reconciliation", func() {
				Expect(vm.Spec.Hardware).To(BeNil())
			})
		})

		When("VM has empty CD-ROM specs", func() {
			BeforeEach(func() {
				vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
					Cdrom: []vmopv1.VirtualMachineCdromSpec{},
				}
			})

			It("should skip reconciliation", func() {
				Expect(vm.Spec.Hardware.Cdrom).To(BeEmpty())
			})
		})

		When("VM has CD-ROM specs but no matching devices", func() {
			BeforeEach(func() {
				// Add a CD-ROM device with different backing file.
				cdromDevice := &vimtypes.VirtualCdrom{
					VirtualDevice: vimtypes.VirtualDevice{
						Key: 100,
						DeviceInfo: &vimtypes.Description{
							Label: "CD/DVD drive 1",
						},
						ControllerKey: 200,
						UnitNumber:    ptr.To(int32(0)),
						Backing: &vimtypes.VirtualCdromIsoBackingInfo{
							VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
								FileName: "different-file.iso",
							},
						},
					},
				}
				moVM.Config.Hardware.Device = append(
					moVM.Config.Hardware.Device, cdromDevice)
			})

			It("should not modify CD-ROM specs", func() {
				originalSpec := vm.Spec.Hardware.Cdrom[0]
				Expect(vm.Spec.Hardware.Cdrom[0]).To(Equal(originalSpec))
			})
		})

		When("VM has CD-ROM specs with matching backing files", func() {
			var (
				cdromDevice   *vimtypes.VirtualCdrom
				ideController *vimtypes.VirtualIDEController
			)

			BeforeEach(func() {
				ideController = &vimtypes.VirtualIDEController{
					VirtualController: vimtypes.VirtualController{
						VirtualDevice: vimtypes.VirtualDevice{
							Key: 200,
							DeviceInfo: &vimtypes.Description{
								Label: "IDE 0",
							},
						},
						BusNumber: 0,
					},
				}

				cdromDevice = &vimtypes.VirtualCdrom{
					VirtualDevice: vimtypes.VirtualDevice{
						Key: 100,
						DeviceInfo: &vimtypes.Description{
							Label: "CD/DVD drive 1",
						},
						ControllerKey: 200,
						UnitNumber:    ptr.To(int32(0)),
						Backing: &vimtypes.VirtualCdromIsoBackingInfo{
							VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
								FileName: "test-file.iso", // This should match the resolved file name
							},
						},
					},
				}

				moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
					ideController, cdromDevice,
				}

				vm.Status.Hardware = &vmopv1.VirtualMachineHardwareStatus{
					Controllers: []vmopv1.VirtualControllerStatus{
						{
							DeviceKey: 200,
							Type:      vmopv1.VirtualControllerTypeIDE,
							BusNumber: 0,
						},
					},
				}
			})

			It("should backfill controller information when backing files match", func() {
				Expect(vm.Spec.Hardware.Cdrom).To(HaveLen(1))
				cdromSpec := vm.Spec.Hardware.Cdrom[0]
				Expect(cdromSpec.ControllerType).To(Equal(vmopv1.VirtualControllerTypeIDE))
				Expect(cdromSpec.ControllerBusNumber).To(HaveValue(Equal(int32(0))))
				Expect(cdromSpec.UnitNumber).To(HaveValue(Equal(int32(0))))
			})

			When("controller type is empty", func() {
				BeforeEach(func() {
					vm.Spec.Hardware.Cdrom[0].UnitNumber = ptr.To(int32(0))
					vm.Spec.Hardware.Cdrom[0].ControllerType = ""
					vm.Spec.Hardware.Cdrom[0].ControllerBusNumber = ptr.To(int32(0))
				})

				It("should update when controller type is empty", func() {
					cdromSpec := vm.Spec.Hardware.Cdrom[0]
					Expect(cdromSpec.ControllerType).To(Equal(vmopv1.VirtualControllerTypeIDE))
				})
			})
		})

		When("VM has CD-ROM specs with SATA controller", func() {
			var (
				cdromDevice    *vimtypes.VirtualCdrom
				sataController *vimtypes.VirtualAHCIController
			)

			BeforeEach(func() {
				sataController = &vimtypes.VirtualAHCIController{
					VirtualSATAController: vimtypes.VirtualSATAController{
						VirtualController: vimtypes.VirtualController{
							VirtualDevice: vimtypes.VirtualDevice{
								Key: 300,
								DeviceInfo: &vimtypes.Description{
									Label: "SATA 0",
								},
							},
							BusNumber: 0,
						},
					},
				}

				cdromDevice = &vimtypes.VirtualCdrom{
					VirtualDevice: vimtypes.VirtualDevice{
						Key: 100,
						DeviceInfo: &vimtypes.Description{
							Label: "CD/DVD drive 1",
						},
						ControllerKey: 300,
						UnitNumber:    ptr.To(int32(0)),
						Backing: &vimtypes.VirtualCdromIsoBackingInfo{
							VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
								FileName: "test-file.iso",
							},
						},
					},
				}

				moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
					sataController, cdromDevice,
				}

				vm.Status.Hardware = &vmopv1.VirtualMachineHardwareStatus{
					Controllers: []vmopv1.VirtualControllerStatus{
						{
							DeviceKey: 300,
							Type:      vmopv1.VirtualControllerTypeSATA,
							BusNumber: 0,
						},
					},
				}
			})

			It("should backfill SATA controller information when backing files match", func() {
				Expect(vm.Spec.Hardware.Cdrom).To(HaveLen(1))
				cdromSpec := vm.Spec.Hardware.Cdrom[0]
				Expect(cdromSpec.ControllerType).To(Equal(vmopv1.VirtualControllerTypeSATA))
				Expect(cdromSpec.ControllerBusNumber).To(HaveValue(Equal(int32(0))))
				Expect(cdromSpec.UnitNumber).To(HaveValue(Equal(int32(0))))
			})
		})

	})

	// Context reconcileVirtualDisks tests the backfilling of PVC volume placement
	// information (UnitNumber, ControllerType, ControllerBusNumber) from the
	// vSphere VM hardware configuration. These tests verify that the atomic
	// backfill logic works correctly - all three fields are backfilled together
	// or none at all if any conflict is detected.
	Context("reconcileVirtualDisks", func() {
		var (
			pvcVolume1  vmopv1.VirtualMachineVolume
			pvcVolume2  vmopv1.VirtualMachineVolume
			diskDevice1 *vimtypes.VirtualDisk
			diskDevice2 *vimtypes.VirtualDisk
			scsiCtrl    *vimtypes.ParaVirtualSCSIController
			attachment1 *cnsv1alpha1.CnsNodeVmAttachment
			attachment2 *cnsv1alpha1.CnsNodeVmAttachment

			expectedErr1 error
			expectedErr2 error
		)

		// Test helper functions for this Context

		// assertPVCPlacementPopulated verifies all placement fields are set correctly
		assertPVCPlacementPopulated := func(vol vmopv1.VirtualMachineVolume, unitNumber, busNumber int32, controllerType vmopv1.VirtualControllerType) { //nolint:unparam // controllerType is a fixture parameter.
			Expect(vol.UnitNumber).To(HaveValue(Equal(unitNumber)))
			Expect(vol.ControllerType).To(Equal(controllerType))
			Expect(vol.ControllerBusNumber).To(HaveValue(Equal(busNumber)))
		}

		// assertPVCPlacementEmpty verifies all placement fields are empty
		assertPVCPlacementEmpty := func(vol vmopv1.VirtualMachineVolume) {
			Expect(vol.UnitNumber).To(BeNil())
			Expect(vol.ControllerType).To(BeEmpty())
			Expect(vol.ControllerBusNumber).To(BeNil())
		}

		// createControllerStatus creates a VirtualControllerStatus for tests
		createControllerStatus := func(deviceKey, busNumber int32, controllerType vmopv1.VirtualControllerType) vmopv1.VirtualControllerStatus {
			return vmopv1.VirtualControllerStatus{
				DeviceKey: deviceKey,
				Type:      controllerType,
				BusNumber: busNumber,
			}
		}

		// setupK8sClientWithAttachments creates a fake Kubernetes client with CNS
		// attachment indexing. This is required for GetCnsNodeVMAttachmentsForVM to work
		// properly in tests, as it relies on indexing by spec.nodeuuid field.
		setupK8sClientWithAttachments := func(attachments ...*cnsv1alpha1.CnsNodeVmAttachment) {
			scheme := builder.NewScheme()
			objs := make([]ctrlclient.Object, len(attachments))
			for i, att := range attachments {
				objs[i] = att
			}
			k8sClient = fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(objs...).
				WithStatusSubresource(builder.KnownObjectTypes()...).
				WithIndex(
					&cnsv1alpha1.CnsNodeVmAttachment{},
					"spec.nodeuuid",
					func(rawObj ctrlclient.Object) []string {
						attachment := rawObj.(*cnsv1alpha1.CnsNodeVmAttachment)
						return []string{attachment.Spec.NodeUUID}
					}).
				Build()
		}

		BeforeEach(func() {
			expectedErr1 = upgradevm.ErrUpgradeSchema
			expectedErr2 = upgradevm.ErrUpgradeObject

			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMSharedDisks = true
			})

			scsiCtrl = builder.DummyParaVirtualSCSIController(testControllerKey, 0)

			diskDevice1 = builder.DummyVirtualDiskWithCapacity(testDiskKey1, testControllerKey, 0, testDiskFileName1, testDiskUUID1, testDiskCapacity1)
			diskDevice2 = builder.DummyVirtualDiskWithCapacity(testDiskKey2, testControllerKey, 1, testDiskFileName2, testDiskUUID2, testDiskCapacity2)

			pvcVolume1 = builder.DummyPVCVolume(testPVCVolumeName1, testPVCName1)
			pvcVolume2 = builder.DummyPVCVolume(testPVCVolumeName2, testPVCName2)

			attachment1 = builder.DummyCnsNodeVMAttachment(testAttachmentName1, testNamespace, testBiosUUID, testPVCName1, testDiskUUID1, true)
			attachment2 = builder.DummyCnsNodeVMAttachment(testAttachmentName2, testNamespace, testBiosUUID, testPVCName2, testDiskUUID2, true)

			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{pvcVolume1, pvcVolume2}
			vm.Status.BiosUUID = testBiosUUID
			vm.Status.Hardware = &vmopv1.VirtualMachineHardwareStatus{
				Controllers: []vmopv1.VirtualControllerStatus{
					createControllerStatus(testControllerKey, 0, vmopv1.VirtualControllerTypeSCSI),
				},
			}

			moVM.Config = &vimtypes.VirtualMachineConfigInfo{
				Uuid:         testBiosUUID,
				InstanceUuid: testInstanceUUID,
				Hardware: vimtypes.VirtualHardware{
					Device: []vimtypes.BaseVirtualDevice{
						scsiCtrl,
						diskDevice1,
						diskDevice2,
					},
				},
			}

			setupK8sClientWithAttachments(attachment1, attachment2)
		})

		JustBeforeEach(func() {
			err1 := upgradevm.ReconcileSchemaUpgrade(ctx, k8sClient, vm, moVM)
			if expectedErr1 == nil {
				Expect(err1).ToNot(HaveOccurred())
			} else {
				Expect(err1).To(MatchError(expectedErr1))
			}

			err2 := upgradevm.ReconcileSchemaUpgrade(ctx, k8sClient, vm, moVM)
			if expectedErr2 == nil {
				Expect(err2).ToNot(HaveOccurred())
			} else {
				Expect(err2).To(MatchError(expectedErr2))
			}
		})

		When("VM has no BiosUUID in status", func() {
			BeforeEach(func() {
				vm.Status.BiosUUID = ""
			})

			It("should not backfill PVC volumes", func() {
				assertPVCPlacementEmpty(vm.Spec.Volumes[0])
			})
		})

		When("VM has no volumes", func() {
			BeforeEach(func() {
				vm.Spec.Volumes = nil
				// Also clear disk devices so unmanaged volume backfill doesn't add them
				moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
					scsiCtrl,
				}
			})

			It("should skip reconciliation", func() {
				Expect(vm.Spec.Volumes).To(BeEmpty())
			})
		})

		When("VM has volumes with all fields already populated", func() {
			BeforeEach(func() {
				vm.Spec.Volumes[0].UnitNumber = ptr.To(int32(0))
				vm.Spec.Volumes[0].ControllerType = vmopv1.VirtualControllerTypeSCSI
				vm.Spec.Volumes[0].ControllerBusNumber = ptr.To(int32(0))
				vm.Spec.Volumes[1].UnitNumber = ptr.To(int32(1))
				vm.Spec.Volumes[1].ControllerType = vmopv1.VirtualControllerTypeSCSI
				vm.Spec.Volumes[1].ControllerBusNumber = ptr.To(int32(0))
			})

			It("should not modify already populated fields", func() {
				Expect(vm.Spec.Volumes[0].UnitNumber).To(HaveValue(Equal(int32(0))))
				Expect(vm.Spec.Volumes[0].ControllerType).To(Equal(vmopv1.VirtualControllerTypeSCSI))
				Expect(vm.Spec.Volumes[0].ControllerBusNumber).To(HaveValue(Equal(int32(0))))
			})
		})

		When("VM has PVC volumes needing backfill", func() {
			It("should backfill all placement info", func() {
				assertPVCPlacementPopulated(vm.Spec.Volumes[0], 0, 0, vmopv1.VirtualControllerTypeSCSI)
				assertPVCPlacementPopulated(vm.Spec.Volumes[1], 1, 0, vmopv1.VirtualControllerTypeSCSI)
			})
		})

		When("CNS attachment diskUUID differs from the disk UUID only by letter case", func() {
			BeforeEach(func() {
				// Vary the case in both directions: the first disk's CNS
				// attachment is upper case, while the second disk's vCenter
				// backing UUID is.
				upperAttachment1 := builder.DummyCnsNodeVMAttachment(testAttachmentName1, testNamespace, testBiosUUID, testPVCName1, "DISK-UUID-1", true)
				diskDevice2.Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo).Uuid = "DISK-UUID-2"
				setupK8sClientWithAttachments(upperAttachment1, attachment2)
			})

			It("should backfill all placement info", func() {
				assertPVCPlacementPopulated(vm.Spec.Volumes[0], 0, 0, vmopv1.VirtualControllerTypeSCSI)
				assertPVCPlacementPopulated(vm.Spec.Volumes[1], 1, 0, vmopv1.VirtualControllerTypeSCSI)
			})
		})

		When("VM has PVC volume without CNS attachment", func() {
			BeforeEach(func() {
				setupK8sClientWithAttachments(attachment1)
			})

			It("should only backfill volumes with attachments", func() {
				assertPVCPlacementPopulated(vm.Spec.Volumes[0], 0, 0, vmopv1.VirtualControllerTypeSCSI)
				assertPVCPlacementEmpty(vm.Spec.Volumes[1])
			})
		})

		When("CNS attachment is not attached", func() {
			BeforeEach(func() {
				unattachedAttachment := attachment1.DeepCopy()
				unattachedAttachment.Status.Attached = false

				setupK8sClientWithAttachments(unattachedAttachment, attachment2)
			})

			It("should backfill volumes even when not attached", func() {
				// The implementation ignores Attached status since we are checking
				// directly against the attached virtual devices.
				assertPVCPlacementPopulated(vm.Spec.Volumes[0], 0, 0, vmopv1.VirtualControllerTypeSCSI)
			})
		})

		When("CNS attachment has no disk UUID", func() {
			BeforeEach(func() {
				noDiskUUIDAttachment := attachment1.DeepCopy()
				noDiskUUIDAttachment.Status.AttachmentMetadata = map[string]string{}

				setupK8sClientWithAttachments(noDiskUUIDAttachment, attachment2)
			})

			It("should not backfill volumes without disk UUID", func() {
				assertPVCPlacementEmpty(vm.Spec.Volumes[0])
			})
		})

		When("disk UUID is not found in VM hardware", func() {
			BeforeEach(func() {
				diskDevice1.Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo).Uuid = "different-uuid"
			})

			It("should not backfill volumes with non-matching disk UUID", func() {
				assertPVCPlacementEmpty(vm.Spec.Volumes[0])
			})
		})

		When("controller is not found in status", func() {
			BeforeEach(func() {
				vm.Status.Hardware.Controllers = []vmopv1.VirtualControllerStatus{}
			})

			It("should not backfill volumes without controller info", func() {
				assertPVCPlacementEmpty(vm.Spec.Volumes[0])
			})
		})

		// These tests verify that when a single placement field is already set but
		// conflicts with the vSphere VM hardware, no backfilling occurs. This ensures
		// atomic backfilling - we don't partially update fields when conflicts exist.
		When("PVC volume has mismatched unit number", func() {
			BeforeEach(func() {
				vm.Spec.Volumes[0].UnitNumber = ptr.To(int32(testMismatchValue))
			})

			It("should not backfill due to mismatch", func() {
				vol1 := &vm.Spec.Volumes[0]
				Expect(vol1.UnitNumber).To(HaveValue(Equal(int32(testMismatchValue))))
				Expect(vol1.ControllerType).To(BeEmpty())
				Expect(vol1.ControllerBusNumber).To(BeNil())
			})
		})

		When("PVC volume has mismatched controller bus number", func() {
			BeforeEach(func() {
				vm.Spec.Volumes[0].ControllerBusNumber = ptr.To(int32(testMismatchValue))
			})

			It("should not backfill due to mismatch", func() {
				vol1 := &vm.Spec.Volumes[0]
				Expect(vol1.ControllerBusNumber).To(HaveValue(Equal(int32(testMismatchValue))))
				Expect(vol1.UnitNumber).To(BeNil())
				Expect(vol1.ControllerType).To(BeEmpty())
			})
		})

		When("PVC volume has mismatched controller type", func() {
			BeforeEach(func() {
				vm.Spec.Volumes[0].ControllerType = vmopv1.VirtualControllerTypeIDE
			})

			It("should not backfill due to mismatch", func() {
				vol1 := &vm.Spec.Volumes[0]
				Expect(vol1.ControllerType).To(Equal(vmopv1.VirtualControllerTypeIDE))
				Expect(vol1.UnitNumber).To(BeNil())
				Expect(vol1.ControllerBusNumber).To(BeNil())
			})
		})

		// These tests verify mixed conflict scenarios where some fields match the
		// vSphere VM hardware but others don't. The atomic backfill logic should
		// reject the backfill entirely when any field conflicts, even if others match.
		When("PVC volume has mixed conflicts - UnitNumber matches but ControllerType is different", func() {
			BeforeEach(func() {
				vm.Spec.Volumes[0].UnitNumber = ptr.To(int32(0))
				vm.Spec.Volumes[0].ControllerType = vmopv1.VirtualControllerTypeNVME
			})

			It("should not backfill due to controller type mismatch", func() {
				pvc1 := vm.Spec.Volumes[0]
				Expect(pvc1.UnitNumber).To(HaveValue(Equal(int32(0))))
				Expect(pvc1.ControllerType).To(Equal(vmopv1.VirtualControllerTypeNVME))
				Expect(pvc1.ControllerBusNumber).To(BeNil())
			})
		})

		When("PVC volume has mixed conflicts - ControllerType matches but UnitNumber is different", func() {
			BeforeEach(func() {
				vm.Spec.Volumes[0].UnitNumber = ptr.To(int32(testMismatchValue))
				vm.Spec.Volumes[0].ControllerType = vmopv1.VirtualControllerTypeSCSI
			})

			It("should not backfill due to unit number mismatch", func() {
				pvc1 := vm.Spec.Volumes[0]
				Expect(pvc1.UnitNumber).To(HaveValue(Equal(int32(testMismatchValue))))
				Expect(pvc1.ControllerType).To(Equal(vmopv1.VirtualControllerTypeSCSI))
				Expect(pvc1.ControllerBusNumber).To(BeNil())
			})
		})

		When("PVC volume has mixed conflicts - ControllerBusNumber matches but ControllerType is different", func() {
			BeforeEach(func() {
				vm.Spec.Volumes[0].ControllerBusNumber = ptr.To(int32(0))
				vm.Spec.Volumes[0].ControllerType = vmopv1.VirtualControllerTypeNVME
			})

			It("should not backfill due to controller type mismatch", func() {
				pvc1 := vm.Spec.Volumes[0]
				Expect(pvc1.ControllerBusNumber).To(HaveValue(Equal(int32(0))))
				Expect(pvc1.ControllerType).To(Equal(vmopv1.VirtualControllerTypeNVME))
				Expect(pvc1.UnitNumber).To(BeNil())
			})
		})

		// These tests verify partial backfill scenarios where one field is already
		// set with a value that matches the vSphere VM hardware. The remaining empty
		// fields should be backfilled since there are no conflicts.
		When("PVC volume has partial backfill with matching values", func() {
			When("only UnitNumber is set", func() {
				BeforeEach(func() {
					vm.Spec.Volumes[0].UnitNumber = ptr.To(int32(0))
				})

				It("should backfill remaining fields when unit number matches", func() {
					assertPVCPlacementPopulated(vm.Spec.Volumes[0], 0, 0, vmopv1.VirtualControllerTypeSCSI)
				})
			})

			When("only ControllerType is set", func() {
				BeforeEach(func() {
					vm.Spec.Volumes[0].ControllerType = vmopv1.VirtualControllerTypeSCSI
				})

				It("should backfill remaining fields when controller type matches", func() {
					assertPVCPlacementPopulated(vm.Spec.Volumes[0], 0, 0, vmopv1.VirtualControllerTypeSCSI)
				})
			})

			When("only ControllerBusNumber is set", func() {
				BeforeEach(func() {
					vm.Spec.Volumes[0].ControllerBusNumber = ptr.To(int32(0))
				})

				It("should backfill remaining fields when bus number matches", func() {
					assertPVCPlacementPopulated(vm.Spec.Volumes[0], 0, 0, vmopv1.VirtualControllerTypeSCSI)
				})
			})
		})

		When("VM has non-PVC volumes", func() {
			BeforeEach(func() {
				vm.Spec.Volumes = append(vm.Spec.Volumes, vmopv1.VirtualMachineVolume{
					Name:                       "non-pvc-volume",
					VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{},
				})
			})

			It("should skip non-PVC volumes", func() {
				pvc1 := vm.Spec.Volumes[0]
				Expect(pvc1.UnitNumber).ToNot(BeNil())
				Expect(vm.Spec.Volumes[2].PersistentVolumeClaim).To(BeNil())
			})
		})

		// This test verifies that volumes attached to different controllers of the
		// same type are correctly backfilled with their respective bus numbers. This
		// ensures the backfill logic can distinguish between multiple SCSI controllers.
		Context("Multiple controllers of same type", func() {
			const (
				testControllerKey0 = 1000
				testControllerKey1 = 1001
			)

			var (
				scsiCtrl0 *vimtypes.ParaVirtualSCSIController
				scsiCtrl1 *vimtypes.ParaVirtualSCSIController
			)

			BeforeEach(func() {
				scsiCtrl0 = builder.DummyParaVirtualSCSIController(testControllerKey0, 0)
				scsiCtrl1 = builder.DummyParaVirtualSCSIController(testControllerKey1, 1)

				diskDevice1.ControllerKey = testControllerKey0
				diskDevice2.ControllerKey = testControllerKey1
				diskDevice2.UnitNumber = ptr.To(int32(0))

				vm.Status.Hardware.Controllers = []vmopv1.VirtualControllerStatus{
					createControllerStatus(testControllerKey0, 0, vmopv1.VirtualControllerTypeSCSI),
					createControllerStatus(testControllerKey1, 1, vmopv1.VirtualControllerTypeSCSI),
				}

				moVM.Config.Hardware.Device = []vimtypes.BaseVirtualDevice{
					scsiCtrl0,
					scsiCtrl1,
					diskDevice1,
					diskDevice2,
				}
			})

			When("VM has disks on multiple SCSI controller buses", func() {
				It("should backfill with correct bus numbers for each disk", func() {
					By("Verifying first volume is on controller bus 0")
					assertPVCPlacementPopulated(vm.Spec.Volumes[0], 0, 0, vmopv1.VirtualControllerTypeSCSI)

					By("Verifying second volume is on controller bus 1")
					assertPVCPlacementPopulated(vm.Spec.Volumes[1], 0, 1, vmopv1.VirtualControllerTypeSCSI)
				})
			})
		})
	})
})

// vcsim integration coverage for the backfill flow. This is the only place
// the NIC unit-number backfill is exercised end-to-end: the E2E environment
// cannot flip the VMNetworkUnitNumbers capability mid-run, so the
// greenfield (first post-create reconcile) and brownfield (operator
// upgrade) flows are both covered here against the govmomi simulator.
//
// Test caveats (R3/I26): vcsim cannot evidence unit-number collision
// behavior for payloads this product builds — its duplicate-unit check bails
// when devices differ in ControllerKey, and operator-built ethernet cards
// leave ControllerKey unset, so the check never fires. Do not add a vcsim
// "collision is rejected" assertion (it would pass for the wrong reason or
// not at all), and do not add a vcsim same-slot Remove+Add test (it passes
// vacuously and is not evidence for R1). T001 items 6 and 8 are the only
// real evidence for both.
var _ = Describe("ReconcileSchemaUpgrade NIC unit numbers (vcsim)", func() {

	var (
		vcsimCtx  *builder.TestContextForVCSim
		ctx       context.Context
		k8sClient ctrlclient.Client
		vcVM      *object.VirtualMachine
		moVM      mo.VirtualMachine
		rec       *events.FakeRecorder
		vmObj     *vmopv1.VirtualMachine
	)

	assertFeatureVersion := func(expected string) {
		ExpectWithOffset(1, vmObj.Annotations).To(HaveKeyWithValue(
			pkgconst.UpgradedToFeatureVersionAnnotationKey, expected))
	}

	dcEthCards := func() []vimtypes.BaseVirtualDevice {
		return object.VirtualDeviceList(moVM.Config.Hardware.Device).
			SelectByType((*vimtypes.VirtualEthernetCard)(nil))
	}

	BeforeEach(func() {
		pkg.BuildVersion = "v1.2.3"

		vcsimCtx = builder.NewTestContextForVCSim(
			ctxop.WithContext(pkgcfg.NewContextWithDefaultConfig()),
			builder.VCSimTestConfig{})
		ctx = vcsimCtx

		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.Features.VMNetworkUnitNumbers = true
			config.NetworkProviderType = pkgcfg.NetworkProviderTypeNamed
		})

		// The backfill emits events via the context recorder; without one it
		// panics. The production reconcile context always carries one.
		rec = events.NewFakeRecorder(100)
		ctx = pkgrecord.WithContext(ctx, pkgrecord.New(rec))

		k8sClient = builder.NewFakeClient()

		var err error
		vcVM, err = vcsimCtx.Finder.VirtualMachine(ctx, "DC0_C0_RP0_VM0")
		Expect(err).ToNot(HaveOccurred())

		pc := property.DefaultCollector(vcsimCtx.VCClient.Client)
		Expect(pc.RetrieveOne(
			ctx,
			vcVM.Reference(),
			[]string{"config"},
			&moVM)).To(Succeed())
	})

	AfterEach(func() {
		vcsimCtx.AfterEach()
		vcsimCtx = nil
		ctx = nil
		k8sClient = nil
		vcVM = nil
		moVM = mo.VirtualMachine{}
		rec = nil
	})

	// runUpgrade calls ReconcileSchemaUpgrade twice: the first call stamps
	// the build/schema annotations and returns ErrUpgradeSchema before any
	// feature backfill runs; the second performs the backfill and stamps the
	// feature-version bit.
	runUpgrade := func(vm *vmopv1.VirtualMachine) error {
		err1 := upgradevm.ReconcileSchemaUpgrade(ctx, k8sClient, vm, moVM)
		if err1 != nil {
			ExpectWithOffset(1, err1).To(MatchError(upgradevm.ErrUpgradeSchema))
		}
		return upgradevm.ReconcileSchemaUpgrade(ctx, k8sClient, vm, moVM)
	}

	When("the VM has interfaces for every ethernet device", func() {
		BeforeEach(func() {
			ethCards := dcEthCards()
			Expect(ethCards).ToNot(BeEmpty())

			var ifaces []vmopv1.VirtualMachineNetworkInterfaceSpec
			for i, dev := range ethCards {
				card := dev.(vimtypes.BaseVirtualEthernetCard).GetVirtualEthernetCard()
				iface := vmopv1.VirtualMachineNetworkInterfaceSpec{
					Name: fmt.Sprintf("eth%d", i),
					Network: &vmopv1common.PartialObjectRef{
						Name: card.Backing.(*vimtypes.VirtualEthernetCardNetworkBackingInfo).DeviceName,
					},
				}
				if card.MacAddress != "" {
					iface.MACAddr = card.MacAddress
				}
				ifaces = append(ifaces, iface)
			}

			vmObj = &vmopv1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					UID:       types.UID("vcsim-abc-123"),
					Namespace: testNamespace,
				},
				Spec: vmopv1.VirtualMachineSpec{
					Network: &vmopv1.VirtualMachineNetworkSpec{Interfaces: ifaces},
				},
			}
		})

		It("should backfill the observed unit numbers and stamp the bit", func() {
			Expect(runUpgrade(vmObj)).To(MatchError(upgradevm.ErrUpgradeObject))

			assertFeatureVersion("17") // base=1 | NICUnitNumbers=16

			seen := sets.New[int32]()
			for i, iface := range vmObj.Spec.Network.Interfaces {
				Expect(iface.UnitNumber).ToNot(BeNil(), "interface %d", i)
				Expect(*iface.UnitNumber).To(BeNumerically(">=", 7))
				Expect(*iface.UnitNumber).To(BeNumerically("<=", 16))
				Expect(seen.Has(*iface.UnitNumber)).To(BeFalse())
				seen.Insert(*iface.UnitNumber)
			}

			// Already upgraded: the third run is a no-op that no longer
			// reaches the backfill.
			before := vmObj.DeepCopy()
			Expect(upgradevm.ReconcileSchemaUpgrade(ctx, k8sClient, vmObj, moVM)).
				To(Succeed())
			Expect(vmObj.Spec.Network.Interfaces).To(Equal(before.Spec.Network.Interfaces))
		})
	})

	When("the VM spec carries explicit unit numbers", func() {
		BeforeEach(func() {
			Expect(dcEthCards()).ToNot(BeEmpty())

			vmObj = &vmopv1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					UID:       types.UID("vcsim-abc-123"),
					Namespace: testNamespace,
				},
				Spec: vmopv1.VirtualMachineSpec{
					Network: &vmopv1.VirtualMachineNetworkSpec{
						Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
							{Name: "eth0", UnitNumber: ptr.To(int32(9))},
						},
					},
				},
			}
		})

		It("should leave the explicit value untouched (spec wins)", func() {
			Expect(runUpgrade(vmObj)).To(MatchError(upgradevm.ErrUpgradeObject))
			assertFeatureVersion("17")
			Expect(vmObj.Spec.Network.Interfaces[0].UnitNumber).To(Equal(ptr.To(int32(9))))
		})
	})

	When("the VM has no interfaces", func() {
		BeforeEach(func() {
			vmObj = &vmopv1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					UID:       types.UID("vcsim-abc-123"),
					Namespace: testNamespace,
				},
				Spec: vmopv1.VirtualMachineSpec{
					Network: &vmopv1.VirtualMachineNetworkSpec{},
				},
			}
		})

		It("should record nothing but still stamp the bit", func() {
			Expect(runUpgrade(vmObj)).To(MatchError(upgradevm.ErrUpgradeObject))
			assertFeatureVersion("17")
		})
	})
})
