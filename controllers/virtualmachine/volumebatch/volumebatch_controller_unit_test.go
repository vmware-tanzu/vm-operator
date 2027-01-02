// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package volumebatch_test

import (
	"context"
	"errors"
	"fmt"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	storagehelpers "k8s.io/component-helpers/storage/volume"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/log"

	vimtypes "github.com/vmware/govmomi/vim25/types"

	cnsv1alpha1 "github.com/vmware-tanzu/vm-operator/external/vsphere-csi-driver/api/v1alpha1"
	"github.com/vmware-tanzu/vm-operator/test/builder"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachine/volumebatch"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	"github.com/vmware-tanzu/vm-operator/pkg/patch"
	providerfake "github.com/vmware-tanzu/vm-operator/pkg/providers/fake"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/util"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

func unitTests() {
	Describe(
		"Volume Batch Controller",
		Label(
			testlabels.Controller,
			testlabels.API,
		),
		unitTestsReconcile,
	)
	unitTestsConcurrentStatusUpdates()
}

func unitTestsReconcile() {
	const (
		ns                    = "dummy-ns"
		dummyBiosUUID         = "dummy-bios-uuid"
		dummyInstanceUUID     = "dummy-instance-uuid"
		dummyDiskUUID         = "111-222-333-disk-uuid"
		claimName1            = "pvc-volume-1"
		claimName2            = "pvc-volume-2"
		volumeName1           = "cns-volume-1"
		volumeName2           = "cns-volume-2"
		detachingVolumeSuffix = ":detaching"
	)
	var (
		reconciler     *volumebatch.Reconciler
		initObjects    []client.Object
		withFuncs      interceptor.Funcs
		ctx            *builder.UnitTestContextForController
		fakeVMProvider *providerfake.VMProvider
		volCtx         *pkgctx.VolumeContext

		vm               *vmopv1.VirtualMachine
		vmVol            *vmopv1.VirtualMachineVolume
		vmVolumeWithPVC1 *vmopv1.VirtualMachineVolume
		boundPVC1        *corev1.PersistentVolumeClaim
		vmVolumeWithPVC2 *vmopv1.VirtualMachineVolume
		boundPVC2        *corev1.PersistentVolumeClaim
	)

	BeforeEach(func() {
		vm = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "dummy-vm",
				Namespace: ns,
			},
			Status: vmopv1.VirtualMachineStatus{
				BiosUUID:     dummyBiosUUID,
				InstanceUUID: dummyInstanceUUID,
				Hardware: &vmopv1.VirtualMachineHardwareStatus{
					Controllers: []vmopv1.VirtualControllerStatus{
						{
							Type:      vmopv1.VirtualControllerTypeSCSI,
							BusNumber: 0,
							DeviceKey: 1000,
						},
					},
				},
			},
		}

		vmVolumeWithPVC1 = &vmopv1.VirtualMachineVolume{
			Name: volumeName1,
			VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
				PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
					PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: claimName1,
					},
				},
			},
			ControllerType:      vmopv1.VirtualControllerTypeSCSI,
			ControllerBusNumber: ptr.To(int32(0)),
			UnitNumber:          ptr.To(int32(0)),
			DiskMode:            vmopv1.VolumeDiskModePersistent,
			SharingMode:         vmopv1.VolumeSharingModeNone,
		}

		boundPVC1 = &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      vmVolumeWithPVC1.VirtualMachineVolumeSource.PersistentVolumeClaim.ClaimName,
				Namespace: ns,
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimBound,
			},
		}

		vmVolumeWithPVC2 = &vmopv1.VirtualMachineVolume{
			Name: volumeName2,
			VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
				PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
					PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: claimName2,
					},
				},
			},
			ControllerType:      vmopv1.VirtualControllerTypeSCSI,
			ControllerBusNumber: ptr.To(int32(0)),
			UnitNumber:          ptr.To(int32(1)),
			DiskMode:            vmopv1.VolumeDiskModePersistent,
			SharingMode:         vmopv1.VolumeSharingModeNone,
		}

		boundPVC2 = &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      vmVolumeWithPVC2.VirtualMachineVolumeSource.PersistentVolumeClaim.ClaimName,
				Namespace: ns,
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimBound,
			},
		}
	})

	JustBeforeEach(func() {
		ctx = suite.NewUnitTestContextForController()

		// Replace the fake client with our own that has the expected index.
		ctx.Client = fake.NewClientBuilder().
			WithScheme(ctx.Client.Scheme()).
			WithObjects(initObjects...).
			WithInterceptorFuncs(withFuncs).
			WithStatusSubresource(builder.KnownObjectTypes()...).
			WithIndex(
				&cnsv1alpha1.CnsNodeVmAttachment{},
				"spec.nodeuuid",
				func(rawObj client.Object) []string {
					attachment := rawObj.(*cnsv1alpha1.CnsNodeVmAttachment)
					// Mirrors the real indexer registered in AddToManager,
					// which lowercases NodeUUID so lookups by BiosUUID are
					// case-insensitive.
					return []string{strings.ToLower(attachment.Spec.NodeUUID)}
				}).
			Build()

		reconciler = volumebatch.NewReconciler(
			ctx,
			ctx.Client,
			ctx.Logger,
			ctx.Recorder,
			ctx.VMProvider,
		)
		fakeVMProvider = ctx.VMProvider.(*providerfake.VMProvider)

		volCtx = &pkgctx.VolumeContext{
			Context: ctx,
			Logger:  log.Log,
			VM:      vm,
		}
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
		initObjects = nil
		withFuncs = interceptor.Funcs{}
		reconciler = nil
		volCtx = nil
		vm = nil
		vmVol = nil
		vmVolumeWithPVC1 = nil
	})

	getCNSBatchAttachmentForVolumeName := func(ctx *builder.UnitTestContextForController, vm *vmopv1.VirtualMachine) *cnsv1alpha1.CnsNodeVMBatchAttachment {
		GinkgoHelper()

		objectKey := client.ObjectKey{Name: util.CNSBatchAttachmentNameForVM(vm.Name), Namespace: vm.Namespace}
		attachment := &cnsv1alpha1.CnsNodeVMBatchAttachment{}

		err := ctx.Client.Get(ctx, objectKey, attachment)
		if err == nil {
			return attachment
		}

		if apierrors.IsNotFound(err) {
			return nil
		}

		Expect(err).ToNot(HaveOccurred())
		return nil
	}

	Context("ReconcileNormal", func() {
		When("VM does not have InstanceUUID", func() {
			BeforeEach(func() {
				vmVol = vmVolumeWithPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, *vmVol)
				vm.Status.InstanceUUID = ""
			})

			It("returns success", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())

				By("Did not create CnsNodeVMBatchAttachment", func() {
					Expect(getCNSBatchAttachmentForVolumeName(ctx, vm)).To(BeNil())
					Expect(vm.Status.Volumes).To(BeEmpty())
				})
			})
		})

		When("VM does not have BiosUUID", func() {
			BeforeEach(func() {
				vmVol = vmVolumeWithPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, *vmVol)
				vm.Status.BiosUUID = ""
			})

			It("returns success", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())

				By("Did not create CnsNodeVMBatchAttachment", func() {
					Expect(getCNSBatchAttachmentForVolumeName(ctx, vm)).To(BeNil())
					Expect(vm.Status.Volumes).To(BeEmpty())
				})
			})
		})

		When("VM Spec.Volumes is empty", func() {
			It("returns success", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.Volumes).To(BeEmpty())
				Expect(vm.Status.Volumes).To(BeEmpty())
			})
		})

		When("VM Spec.Volumes is not empty", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, boundPVC1)

				vmVol = vmVolumeWithPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, *vmVol)
			})

			When("hardware failed to get VM hardware version", func() {
				JustBeforeEach(func() {
					fakeVMProvider.GetVirtualMachineHardwareVersionFn = func(_ context.Context, _ *vmopv1.VirtualMachine) (vimtypes.HardwareVersion, error) {
						return 0, errors.New("dummy-error")
					}
				})

				It("returns error", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())

					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(attachment).To(BeNil())
					Expect(vm.Status.Volumes).To(BeEmpty())
				})
			})

			When("VM hardware version is smaller than minimal requirement", func() {
				JustBeforeEach(func() {
					fakeVMProvider.GetVirtualMachineHardwareVersionFn = func(_ context.Context, _ *vmopv1.VirtualMachine) (vimtypes.HardwareVersion, error) {
						return vimtypes.VMX11, nil
					}
				})

				It("returns error", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())

					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(attachment).To(BeNil())
					Expect(vm.Status.Volumes).To(BeEmpty())
				})
			})

			When("failed to parse VM hardware version", func() {
				JustBeforeEach(func() {
					fakeVMProvider.GetVirtualMachineHardwareVersionFn = func(_ context.Context, _ *vmopv1.VirtualMachine) (vimtypes.HardwareVersion, error) {
						return 0, nil
					}
				})

				It("succeeds", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())
				})
			})

			When("there is basic PVC", func() {
				It("should build batchAttachment and fill vm volume status", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).NotTo(HaveOccurred())

					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)

					Expect(attachment).NotTo(BeNil())
					Expect(attachment.Spec.Volumes).To(HaveLen(1))

					attVol1 := attachment.Spec.Volumes[0]
					Expect(attVol1.Name).To(Equal(volumeName1))
					Expect(attVol1.PersistentVolumeClaim.ClaimName).To(Equal(claimName1))

					Expect(vm.Status.Volumes).To(HaveLen(1))
					assertVMVolStatusFromBatchAttachmentSpec(vm, attachment, 0, 0)
				})
			})

			When("there is a PVC with application type: Oracle RAC", func() {
				BeforeEach(func() {
					vm.Spec.Volumes[0].ApplicationType = vmopv1.VolumeApplicationTypeOracleRAC // This sets IndependentPersistent + MultiWriter
					vm.Spec.Volumes[0].DiskMode = vmopv1.VolumeDiskModePersistent              // Override to Persistent
					vm.Spec.Volumes[0].SharingMode = vmopv1.VolumeSharingModeNone              // Override to None
				})

				It("sets volme variables correctly", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).NotTo(HaveOccurred())

					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)

					Expect(attachment).NotTo(BeNil())
					Expect(attachment.Spec.Volumes).To(HaveLen(1))

					// Explicit settings should override application type presets
					attVol1 := attachment.Spec.Volumes[0]
					Expect(attVol1.PersistentVolumeClaim.DiskMode).To(Equal(cnsv1alpha1.Persistent))
					Expect(attVol1.PersistentVolumeClaim.SharingMode).To(Equal(cnsv1alpha1.SharingNone))
				})
			})

			When("volume has unsupported disk mode", func() {
				BeforeEach(func() {
					vm.Spec.Volumes[0].DiskMode = "UnsupportedDiskMode"
				})

				It("returns NoRequeueError and batch attachment is not created", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("unsupported disk mode"))
					Expect(err.Error()).To(ContainSubstring("UnsupportedDiskMode"))
					Expect(err.Error()).To(ContainSubstring(volumeName1))

					// Verify batch attachment is not created
					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(attachment).To(BeNil())

					// Verify VM status volumes is empty
					Expect(vm.Status.Volumes).To(BeEmpty())
				})
			})

			When("volume has unsupported sharing mode", func() {
				BeforeEach(func() {
					vm.Spec.Volumes[0].SharingMode = "UnsupportedSharingMode"
				})

				It("returns NoRequeueError and batch attachment is not created", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("unsupported sharing mode"))
					Expect(err.Error()).To(ContainSubstring("UnsupportedSharingMode"))
					Expect(err.Error()).To(ContainSubstring(volumeName1))

					// Verify batch attachment is not created
					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(attachment).To(BeNil())

					// Verify VM status volumes is empty
					Expect(vm.Status.Volumes).To(BeEmpty())
				})
			})

			When("controller type and bus number are set", func() {
				BeforeEach(func() {
					vm.Spec.Volumes[0].ControllerType = vmopv1.VirtualControllerTypeSCSI
					vm.Spec.Volumes[0].ControllerBusNumber = ptr.To[int32](0)
					vm.Spec.Volumes[0].UnitNumber = ptr.To[int32](5)
				})

				It("sets volme variables correctly", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).NotTo(HaveOccurred())

					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)

					Expect(attachment).NotTo(BeNil())
					Expect(attachment.Spec.Volumes).To(HaveLen(1))

					attVol1 := attachment.Spec.Volumes[0]
					Expect(attVol1.PersistentVolumeClaim.ControllerKey).
						To(Equal(ptr.To(int32(1000))))
					Expect(attVol1.PersistentVolumeClaim.UnitNumber).
						To(Equal(ptr.To(int32(5))))
				})
			})

			When("PVC is not bound", func() {
				BeforeEach(func() {
					initObjects = nil
					boundPVC1.Status.Phase = corev1.ClaimPending
					sc := builder.DummyStorageClass()
					boundPVC1.Spec.StorageClassName = &sc.Name
					initObjects = append(initObjects, boundPVC1, sc)
				})

				It("should not add the volume to batchAttachment", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).NotTo(HaveOccurred())

					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)

					Expect(attachment).NotTo(BeNil())
					Expect(attachment.Spec.Volumes).To(BeEmpty())
				})
			})

			When("classic volume in VM status", func() {
				const classicVolumeName = "classic-volume-1"

				BeforeEach(func() {
					Expect(vm.Spec.Volumes).To(HaveLen(1))
					Expect(vm.Spec.Volumes[0].ControllerType).To(Equal(vmopv1.VirtualControllerTypeSCSI))
					Expect(vm.Spec.Volumes[0].ControllerBusNumber).To(Equal(ptr.To(int32(0))))
					Expect(vm.Spec.Volumes[0].UnitNumber).To(Equal(ptr.To(int32(0))))

					vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
						{
							Name:                classicVolumeName,
							Type:                vmopv1.VolumeTypeClassic,
							DiskUUID:            "100",
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To(int32(0)),
							UnitNumber:          ptr.To(int32(0)),
						},
					}
				})

				When("with same Target ID as the volume in vm.spec.volumes", func() {
					It("should not add the volume to VM Status.Volumes with Managed type", func() {
						err := reconciler.ReconcileNormal(volCtx)
						Expect(err).NotTo(HaveOccurred())

						Expect(vm.Status.Volumes).To(HaveLen(1))
						Expect(vm.Status.Volumes[0].Name).To(Equal(classicVolumeName))
						Expect(vm.Status.Volumes[0].Type).To(Equal(vmopv1.VolumeTypeClassic))
					})
				})

				When("with different Target ID as the volume in vm.spec.volumes", func() {
					BeforeEach(func() {
						Expect(vm.Spec.Volumes).To(HaveLen(1))
						// Change the unit number to make the Target ID
						// different from the classic volume in vm.status.volumes.
						vm.Spec.Volumes[0].UnitNumber = ptr.To(int32(1))
					})

					It("should add the volume to VM Status.Volumes with Managed type", func() {
						err := reconciler.ReconcileNormal(volCtx)
						Expect(err).NotTo(HaveOccurred())

						Expect(vm.Status.Volumes).To(HaveLen(2))
						Expect(vm.Status.Volumes[0].Name).To(Equal(volumeName1))
						Expect(vm.Status.Volumes[0].Type).To(Equal(vmopv1.VolumeTypeManaged))
						Expect(vm.Status.Volumes[1].Name).To(Equal(classicVolumeName))
						Expect(vm.Status.Volumes[1].Type).To(Equal(vmopv1.VolumeTypeClassic))
					})
				})
			})
		})

		When("VM Spec.Volumes is empty and there are legacy CnsNodeVmAttachment resources", func() {
			var (
				legacyAttachment1     *cnsv1alpha1.CnsNodeVmAttachment
				legacyAttachment2     *cnsv1alpha1.CnsNodeVmAttachment
				legacyAttachmentName1 string
				legacyAttachmentName2 string
				vmVolWithLegacy1      *vmopv1.VirtualMachineVolume
				legacyPVC1            *corev1.PersistentVolumeClaim
				vmVolWithLegacy2      *vmopv1.VirtualMachineVolume
				legacyPVC2            *corev1.PersistentVolumeClaim
			)

			const (
				legacyPVCName1 = "legacy-pvc-1"
				legacyPVCName2 = "legacy-pvc-2"

				legacyVolumeName1 = "legacy-volume-1"
				legacyVolumeName2 = "legacy-volume-2"

				diskUUID1 = "diskuuid1"
				diskUUID2 = "diskuuid2"
			)

			BeforeEach(func() {
				legacyAttachmentName1 = util.CNSAttachmentNameForVolume(vm.Name, legacyVolumeName1)
				legacyAttachmentName2 = util.CNSAttachmentNameForVolume(vm.Name, legacyVolumeName2)
				// Create legacy attachments for testing
				legacyAttachment1 = &cnsv1alpha1.CnsNodeVmAttachment{
					ObjectMeta: metav1.ObjectMeta{
						Name:      legacyAttachmentName1,
						Namespace: ns,
					},
					Spec: cnsv1alpha1.CnsNodeVmAttachmentSpec{
						NodeUUID:   dummyBiosUUID,
						VolumeName: legacyPVCName1,
					},
					Status: cnsv1alpha1.CnsNodeVmAttachmentStatus{
						Attached: true,
						AttachmentMetadata: map[string]string{
							cnsv1alpha1.AttributeFirstClassDiskUUID: diskUUID1,
						},
					},
				}

				legacyAttachment2 = &cnsv1alpha1.CnsNodeVmAttachment{
					ObjectMeta: metav1.ObjectMeta{
						Name:      legacyAttachmentName2,
						Namespace: ns,
					},
					Spec: cnsv1alpha1.CnsNodeVmAttachmentSpec{
						NodeUUID:   dummyBiosUUID,
						VolumeName: legacyPVCName2,
					},
					Status: cnsv1alpha1.CnsNodeVmAttachmentStatus{
						Attached: false,
						AttachmentMetadata: map[string]string{
							cnsv1alpha1.AttributeFirstClassDiskUUID: diskUUID2,
						},
					},
				}

				vmVolWithLegacy1 = &vmopv1.VirtualMachineVolume{
					Name: legacyVolumeName1,
					VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
						PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
							PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
								ClaimName: legacyPVCName1,
							},
						},
					},
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(0)),
					UnitNumber:          ptr.To(int32(0)),
					DiskMode:            vmopv1.VolumeDiskModePersistent,
					SharingMode:         vmopv1.VolumeSharingModeNone,
				}

				legacyPVC1 = &corev1.PersistentVolumeClaim{
					ObjectMeta: metav1.ObjectMeta{
						Name:      legacyPVCName1,
						Namespace: ns,
					},
					Status: corev1.PersistentVolumeClaimStatus{
						Phase: corev1.ClaimBound,
					},
				}

				// legacy volume 2 still has same PVC name as VM spec
				vmVolWithLegacy2 = &vmopv1.VirtualMachineVolume{
					Name: legacyVolumeName2,
					VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
						PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
							PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
								ClaimName: legacyPVCName2,
							},
						},
					},
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(0)),
					UnitNumber:          ptr.To(int32(0)),
					DiskMode:            vmopv1.VolumeDiskModePersistent,
					SharingMode:         vmopv1.VolumeSharingModeNone,
				}

				legacyPVC2 = &corev1.PersistentVolumeClaim{
					ObjectMeta: metav1.ObjectMeta{
						Name:      legacyPVCName2,
						Namespace: ns,
					},
					Status: corev1.PersistentVolumeClaimStatus{
						Phase: corev1.ClaimBound,
					},
				}
			})

			When("legacy attachment exists but is not attached because deprecated", func() {
				BeforeEach(func() {
					// legacy volume 1 is in VM spec
					legacyAttachment1.Spec.VolumeName = legacyPVCName1
					// Add a volume that matches legacy attachment
					legacyAttachment1.Status.Attached = false
					legacyAttachment1.Status.Error = volumebatch.CNSNodeVMAttachmentDeprecatedErrorMsg

					vm.Spec.Volumes = append(vm.Spec.Volumes, *vmVolWithLegacy1)
					initObjects = append(initObjects, legacyAttachment1, legacyAttachment2, legacyPVC1)
				})

				It("should delete unattached deprecated legacy attachments", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					// Verify legacy attachment was deleted.
					legacyKey1 := client.ObjectKey{Name: legacyAttachment1.Name, Namespace: ns}
					attachment1 := &cnsv1alpha1.CnsNodeVmAttachment{}
					err1 := ctx.Client.Get(ctx, legacyKey1, attachment1)
					Expect(apierrors.IsNotFound(err1)).To(BeTrue(), "Unattached legacy attachment should be deleted")

					// Just expect that the error has been reflected in the status. This situation is
					// a little different in that it kind of is :detaching, but it is still in the spec.
					Expect(vm.Status.Volumes).To(HaveLen(1))
					Expect(vm.Status.Volumes[0].Error).To(Equal(volumebatch.CNSNodeVMAttachmentDeprecatedErrorMsg))

					err = reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					batchAttachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(batchAttachment).ToNot(BeNil())

					By("BatchAttach should have legacy volume", func() {
						Expect(batchAttachment.Spec.Volumes).To(HaveLen(1))
						vol := batchAttachment.Spec.Volumes[0]
						Expect(vol.Name).To(Equal(legacyVolumeName1))
						Expect(vol.PersistentVolumeClaim).ToNot(BeNil())
						Expect(vol.PersistentVolumeClaim.ClaimName).To(Equal(legacyPVCName1))
					})
				})
			})

			When("legacy attachments exist but volumes are not in VM spec", func() {
				BeforeEach(func() {
					// Add legacy attachments but no corresponding volumes in VM spec
					initObjects = append(initObjects, legacyAttachment1, legacyAttachment2)
				})

				It("should delete orphaned legacy attachments", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					// Verify legacy attachments were deleted
					legacyKey1 := client.ObjectKey{Name: legacyAttachment1.Name, Namespace: ns}
					legacyKey2 := client.ObjectKey{Name: legacyAttachment2.Name, Namespace: ns}

					attachment1 := &cnsv1alpha1.CnsNodeVmAttachment{}
					attachment2 := &cnsv1alpha1.CnsNodeVmAttachment{}

					err1 := ctx.Client.Get(ctx, legacyKey1, attachment1)
					err2 := ctx.Client.Get(ctx, legacyKey2, attachment2)

					Expect(apierrors.IsNotFound(err1)).To(BeTrue(), "Legacy attachment 1 should be deleted")
					Expect(apierrors.IsNotFound(err2)).To(BeTrue(), "Legacy attachment 2 should be deleted")

					batchAttachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(batchAttachment).ToNot(BeNil())
					Expect(batchAttachment.Spec.Volumes).To(BeEmpty())

					By("VM Status.Volumes should not contain legacy volume", func() {
						Expect(vm.Status.Volumes).To(BeEmpty())
					})
				})
			})

			When("legacy attachments exist and one corresponding volume is in VM spec", func() {
				BeforeEach(func() {
					// legacy volume 1 is in VM spec
					legacyAttachment1.Spec.VolumeName = legacyPVCName1
					// Add a volume that matches legacy attachment

					vm.Spec.Volumes = append(vm.Spec.Volumes, *vmVolWithLegacy1)
					initObjects = append(initObjects, legacyAttachment1, legacyAttachment2, legacyPVC1)
				})

				It("should keep matching legacy attachments and delete orphaned ones", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					// Verify matching legacy attachment still exists
					legacyKey1 := client.ObjectKey{Name: legacyAttachment1.Name, Namespace: ns}
					attachment1 := &cnsv1alpha1.CnsNodeVmAttachment{}
					err1 := ctx.Client.Get(ctx, legacyKey1, attachment1)
					Expect(err1).ToNot(HaveOccurred(), "Matching legacy attachment should be preserved")

					// Verify orphaned legacy attachment was deleted
					legacyKey2 := client.ObjectKey{Name: legacyAttachment2.Name, Namespace: ns}
					attachment2 := &cnsv1alpha1.CnsNodeVmAttachment{}
					err2 := ctx.Client.Get(ctx, legacyKey2, attachment2)
					Expect(apierrors.IsNotFound(err2)).To(BeTrue(), "Orphaned legacy attachment should be deleted")

					// Batch attachment should be created still
					batchAttachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(batchAttachment).ToNot(BeNil())
					Expect(batchAttachment.Spec.Volumes).To(BeEmpty())

					By("VM Status.Volumes should contain legacy volume that is tracked by legacy attachment", func() {
						Expect(vm.Status.Volumes).To(HaveLen(1))
						assertVMVolStatusFromLegacyAttachment(legacyVolumeName1, attachment1, vm.Status.Volumes[0])
					})
				})
			})

			When("all volumes are tracked by legacy attachments and all in VM spec", func() {
				BeforeEach(func() {
					vm.Spec.Volumes = append(vm.Spec.Volumes, *vmVolWithLegacy1, *vmVolWithLegacy2)
					// Create a legacy attachment for the second volume too
					initObjects = append(initObjects, legacyAttachment1, legacyAttachment2, legacyPVC1, legacyPVC2)
				})

				It("should not create batch attachment when all volumes are handled by legacy attachments", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).NotTo(HaveOccurred())

					// No batch attachment should be created since all volumes are legacy-tracked
					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(attachment).ToNot(BeNil())
					Expect(attachment.Spec.Volumes).To(BeEmpty())

					attachment1 := &cnsv1alpha1.CnsNodeVmAttachment{}
					attachment2 := &cnsv1alpha1.CnsNodeVmAttachment{}

					legacyKey1 := client.ObjectKey{Name: legacyAttachment1.Name, Namespace: ns}
					legacyKey2 := client.ObjectKey{Name: legacyAttachment2.Name, Namespace: ns}

					Expect(ctx.Client.Get(ctx, legacyKey1, attachment1)).To(Succeed())
					Expect(ctx.Client.Get(ctx, legacyKey2, attachment2)).To(Succeed())

					By("VM Status.Volumes should contain the all volumes", func() {
						Expect(vm.Status.Volumes).To(HaveLen(2))
						assertVMVolStatusFromLegacyAttachment(legacyVolumeName1, attachment1, vm.Status.Volumes[0])
						assertVMVolStatusFromLegacyAttachment(legacyVolumeName2, attachment2, vm.Status.Volumes[1])
					})
				})
			})

			When("legacy attachment has different PVC name than VM spec", func() {
				BeforeEach(func() {
					// Add a volume with same name but different PVC
					vmVolWithDifferentPVC := &vmopv1.VirtualMachineVolume{
						Name: legacyVolumeName1,
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: "different-pvc", // Different from legacy-pvc-1
								},
							},
						},
						ControllerType:      vmopv1.VirtualControllerTypeSCSI,
						ControllerBusNumber: ptr.To(int32(0)),
						UnitNumber:          ptr.To(int32(0)),
						DiskMode:            vmopv1.VolumeDiskModePersistent,
						SharingMode:         vmopv1.VolumeSharingModeNone,
					}

					legacyPVC1.Name = "different-pvc"

					vm.Spec.Volumes = append(vm.Spec.Volumes, *vmVolWithDifferentPVC, *vmVolWithLegacy2)
					initObjects = append(initObjects, legacyAttachment1, legacyAttachment2, legacyPVC1, legacyPVC2)
				})

				It("should delete legacy attachment and create batch attachment", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					// Verify legacy attachments were deleted (PVC mismatch makes them orphaned)
					legacyKey1 := client.ObjectKey{Name: legacyAttachment1.Name, Namespace: ns}
					legacyKey2 := client.ObjectKey{Name: legacyAttachment2.Name, Namespace: ns}

					attachment1 := &cnsv1alpha1.CnsNodeVmAttachment{}
					attachment2 := &cnsv1alpha1.CnsNodeVmAttachment{}

					err1 := ctx.Client.Get(ctx, legacyKey1, attachment1)
					err2 := ctx.Client.Get(ctx, legacyKey2, attachment2)

					Expect(apierrors.IsNotFound(err1)).To(BeTrue(), "Legacy attachment with different PVC should be deleted")
					Expect(err2).ToNot(HaveOccurred(), "Legacy attachment with same PVC should not be deleted")

					// Batch attachment should be created for the volume
					batchAttachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(batchAttachment).ToNot(BeNil())
					Expect(batchAttachment.Spec.Volumes).To(HaveLen(1))
					Expect(batchAttachment.Spec.Volumes[0].Name).To(Equal("legacy-volume-1"))
					Expect(batchAttachment.Spec.Volumes[0].PersistentVolumeClaim.ClaimName).To(Equal("different-pvc"))

					By("VM Status.Volumes should contain the all volumes", func() {
						Expect(vm.Status.Volumes).To(HaveLen(2))
						// volume1's status is refreshed, fetched from batch attachment, with minimum status.
						assertVMVolStatusFromBatchAttachmentSpec(vm, batchAttachment, 0, 0)
						assertVMVolStatusFromLegacyAttachment(legacyVolumeName2, attachment2, vm.Status.Volumes[1])
					})
				})
			})

			When("legacy attachment exist in vm status but not in vm spec", func() {
				BeforeEach(func() {
					legacyVolumeStatus := vmopv1.VirtualMachineVolumeStatus{
						Name:     legacyVolumeName1,
						Attached: true,
						DiskUUID: diskUUID1,
						Type:     vmopv1.VolumeTypeManaged,
					}
					legacyAttachment1.Status.AttachmentMetadata[cnsv1alpha1.AttributeFirstClassDiskUUID] = diskUUID1

					vm.Status.Volumes = append(vm.Status.Volumes, legacyVolumeStatus)

					initObjects = append(initObjects, legacyAttachment1)
				})

				It("should delete legacy attachment and add detaching volume to VM Status.Volumes", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					// Verify legacy attachments were deleted (PVC mismatch makes them orphaned)
					legacyKey1 := client.ObjectKey{Name: legacyAttachment1.Name, Namespace: ns}
					legacyKey2 := client.ObjectKey{Name: legacyAttachment2.Name, Namespace: ns}

					attachment1 := &cnsv1alpha1.CnsNodeVmAttachment{}
					attachment2 := &cnsv1alpha1.CnsNodeVmAttachment{}

					err1 := ctx.Client.Get(ctx, legacyKey1, attachment1)
					err2 := ctx.Client.Get(ctx, legacyKey2, attachment2)

					Expect(apierrors.IsNotFound(err1)).To(BeTrue(), "Legacy attachment should be deleted")
					Expect(apierrors.IsNotFound(err2)).To(BeTrue(), "Orphaned legacy attachment should be deleted")

					By("VM Status.Volumes should contain the volume 1 with detaching suffix", func() {
						Expect(vm.Status.Volumes).To(HaveLen(1))
						// Attachment is already deleted, so directly compare the fields.
						Expect(vm.Status.Volumes[0].Name).To(Equal(legacyVolumeName1 + detachingVolumeSuffix))
						Expect(vm.Status.Volumes[0].Attached).To(BeTrue())
						Expect(vm.Status.Volumes[0].DiskUUID).To(Equal(diskUUID1))
						Expect(vm.Status.Volumes[0].Type).To(Equal(vmopv1.VolumeTypeManaged))
					})
				})
			})

			When("legacy attachment has different NodeUUID (stale)", func() {
				BeforeEach(func() {
					// Make legacy attachment have stale NodeUUID
					legacyAttachment1.Spec.NodeUUID = "stale-bios-uuid"

					vm.Spec.Volumes = append(vm.Spec.Volumes, *vmVolWithLegacy1)
					initObjects = append(initObjects, legacyAttachment1, legacyPVC1)
				})

				It("should treat volume as greenfield and create batch attachment", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					// Current behavior: stale legacy attachment is NOT automatically deleted
					// (only orphaned attachments not matching VM spec are deleted)
					legacyKey1 := client.ObjectKey{Name: legacyAttachment1.Name, Namespace: ns}
					attachment1 := &cnsv1alpha1.CnsNodeVmAttachment{}
					err1 := ctx.Client.Get(ctx, legacyKey1, attachment1)
					Expect(err1).ToNot(HaveOccurred(), "Stale legacy attachment still exists in current implementation")

					// Volume should be processed by batch controller regardless
					batchAttachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(batchAttachment).ToNot(BeNil())
					Expect(batchAttachment.Spec.Volumes).To(HaveLen(1))
					Expect(batchAttachment.Spec.Volumes[0].Name).To(Equal("legacy-volume-1"))

					By("VM Status.Volumes should contain refreshed volume that is tracked by batch attachment, with minimum status", func() {
						assertVMVolStatusFromBatchAttachmentSpec(vm, batchAttachment, 0, 0)
					})
				})
			})

			When("legacy attachment NodeUUID matches BiosUUID only when case-folded", func() {
				BeforeEach(func() {
					// Legacy attachment's NodeUUID differs from the VM's
					// BiosUUID only by letter casing; the volume is in the
					// VM spec, so a case-sensitive match would wrongly treat
					// this as orphaned/stale and delete it.
					legacyAttachment1.Spec.NodeUUID = strings.ToUpper(dummyBiosUUID)
					legacyAttachment1.Spec.VolumeName = legacyPVCName1

					vm.Spec.Volumes = append(vm.Spec.Volumes, *vmVolWithLegacy1)
					initObjects = append(initObjects, legacyAttachment1, legacyPVC1)
				})

				It("is still found via the case-insensitive NodeUUID index and not treated as orphaned", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					legacyKey1 := client.ObjectKey{Name: legacyAttachment1.Name, Namespace: ns}
					attachment1 := &cnsv1alpha1.CnsNodeVmAttachment{}
					Expect(ctx.Client.Get(ctx, legacyKey1, attachment1)).To(Succeed(),
						"legacy attachment matching BiosUUID modulo case should not be deleted as orphaned")

					By("VM Status.Volumes should contain legacy volume that is tracked by legacy attachment", func() {
						Expect(vm.Status.Volumes).To(HaveLen(1))
						assertVMVolStatusFromLegacyAttachment(legacyVolumeName1, attachment1, vm.Status.Volumes[0])
					})
				})
			})

			When("error occurs while getting legacy attachments", func() {
				BeforeEach(func() {
					// Add a volume to trigger processing
					vmVol = vmVolumeWithPVC1
					vm.Spec.Volumes = append(vm.Spec.Volumes, *vmVol)
					initObjects = append(initObjects, boundPVC1)

					// Set up interceptor to simulate error when listing CnsNodeVmAttachment
					withFuncs.List = func(ctx context.Context, client client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
						if _, ok := list.(*cnsv1alpha1.CnsNodeVmAttachmentList); ok {
							return errors.New("simulated list error")
						}
						return client.List(ctx, list, opts...)
					}
				})

				It("should return error and not proceed with batch processing", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("simulated list error"))

					// No batch attachment should be created due to error
					batchAttachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(batchAttachment).To(BeNil())

					By("VM Status.Volumes should not be updated either", func() {
						Expect(vm.Status.Volumes).To(BeEmpty())
					})
				})
			})

			When("error occurs while deleting orphaned legacy attachments", func() {
				BeforeEach(func() {
					legacyVolumeStatus := vmopv1.VirtualMachineVolumeStatus{
						Name:     legacyVolumeName1,
						Attached: true,
						DiskUUID: diskUUID1,
						Type:     vmopv1.VolumeTypeManaged,
					}

					legacyAttachment1.Status.AttachmentMetadata[cnsv1alpha1.AttributeFirstClassDiskUUID] = diskUUID1

					vm.Status.Volumes = append(vm.Status.Volumes, legacyVolumeStatus)

					// Add orphaned legacy attachment
					initObjects = append(initObjects, legacyAttachment1)

					// Set up interceptor to simulate error when deleting CnsNodeVmAttachment
					withFuncs.Delete = func(ctx context.Context, client client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
						if _, ok := obj.(*cnsv1alpha1.CnsNodeVmAttachment); ok {
							return errors.New("simulated delete error")
						}
						return client.Delete(ctx, obj, opts...)
					}
				})

				It("should log error but continue with batch processing", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(Equal(errors.New("simulated delete error"))) // Should not fail, just log error

					// Legacy attachment should still exist due to delete error
					legacyKey := client.ObjectKey{Name: legacyAttachment1.Name, Namespace: ns}
					attachment := &cnsv1alpha1.CnsNodeVmAttachment{}
					err = ctx.Client.Get(ctx, legacyKey, attachment)
					Expect(err).ToNot(HaveOccurred(), "Legacy attachment should still exist due to delete error")

					// Batch processing should continue normally (no volumes to process in this case)
					batchAttachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(batchAttachment).ToNot(BeNil())
					Expect(batchAttachment.Spec.Volumes).To(BeEmpty())

					By("VM Status.Volumes should still contain the volume in the status, but with detaching suffix", func() {
						Expect(vm.Status.Volumes).To(HaveLen(1))
						Expect(vm.Status.Volumes[0].Name).To(Equal(legacyVolumeName1 + detachingVolumeSuffix))
						Expect(vm.Status.Volumes[0].Attached).To(BeTrue())
						Expect(vm.Status.Volumes[0].DiskUUID).To(Equal(diskUUID1))
						Expect(vm.Status.Volumes[0].Type).To(Equal(vmopv1.VolumeTypeManaged))
					})
				})
			})
		})

		When("VM Status.Volumes is sorted as expected", func() {
			var vmVol1 vmopv1.VirtualMachineVolume
			var vmVol2 vmopv1.VirtualMachineVolume

			BeforeEach(func() {
				vmVol1 = *vmVolumeWithPVC1
				vmVol2 = *vmVolumeWithPVC2
				vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol1, vmVol2)

				initObjects = append(initObjects, boundPVC1, boundPVC2)
			})

			// We sort by DiskUUID, but the volumes in CnsNodeVMBatchAttachment
			// haven't been "attached" yet, so expect the Spec.Volumes order.
			When("CnsNodeVMBatchAttachment do not have DiskUUID set", func() {
				It("returns success", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(attachment).ToNot(BeNil())

					By("VM Status.Volumes are stable-sorted by Spec.Volumes order", func() {
						Expect(vm.Status.Volumes).To(HaveLen(2))
						Expect(attachment.Spec.Volumes).To(HaveLen(2))
						assertVMVolStatusFromBatchAttachmentSpec(vm, attachment, 0, 0)
						assertVMVolStatusFromBatchAttachmentSpec(vm, attachment, 1, 1)
					})
				})
			})

			When("CnsNodeVMBatchAttachment have DiskUUID set", func() {
				dummyDiskUUID1 := "z"
				dummyDiskUUID2 := "a"

				BeforeEach(func() {
					attachment := cnsBatchAttachmentForVMVolume(vm, []vmopv1.VirtualMachineVolume{vmVol1, vmVol2})
					attachment.Status.VolumeStatus = append(attachment.Status.VolumeStatus,
						cnsv1alpha1.VolumeStatus{
							Name: vmVol1.Name,
							PersistentVolumeClaim: cnsv1alpha1.PersistentVolumeClaimStatus{
								ClaimName: claimName1,
								Conditions: []metav1.Condition{
									{
										Type:    cnsv1alpha1.ConditionAttached,
										Status:  metav1.ConditionTrue,
										Reason:  "True",
										Message: "",
									},
								},
								DiskUUID: dummyDiskUUID1,
							},
						},
						cnsv1alpha1.VolumeStatus{
							Name: vmVol2.Name,
							PersistentVolumeClaim: cnsv1alpha1.PersistentVolumeClaimStatus{
								ClaimName: claimName2,
								Conditions: []metav1.Condition{
									{
										Type:    cnsv1alpha1.ConditionAttached,
										Status:  metav1.ConditionTrue,
										Reason:  "True",
										Message: "",
									},
								},
								DiskUUID: dummyDiskUUID2,
							},
						},
					)

					initObjects = append(initObjects, attachment)
				})

				It("returns success", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(attachment).ToNot(BeNil())

					By("VM Status.Volumes are stable-sorted by Spec.Volumes order", func() {
						Expect(vm.Status.Volumes).To(HaveLen(2))
						Expect(attachment.Status.VolumeStatus).To(HaveLen(2))
						assertVMVolStatusFromBatchAttachmentStatus(vm, attachment, 1, 0, false)
						assertVMVolStatusFromBatchAttachmentStatus(vm, attachment, 0, 1, false)
					})
				})

				When("Collecting limit and usage information", func() {
					classicDisk1 := func() vmopv1.VirtualMachineVolumeStatus {
						return vmopv1.VirtualMachineVolumeStatus{
							Name:     "my-disk-0",
							Type:     vmopv1.VolumeTypeClassic,
							Limit:    ptr.To(resource.MustParse("10Gi")),
							Used:     ptr.To(resource.MustParse("91Gi")),
							Attached: true,
							DiskUUID: "100",
						}
					}

					classicDisk2 := func() vmopv1.VirtualMachineVolumeStatus {
						return vmopv1.VirtualMachineVolumeStatus{
							Name:     "my-disk-1",
							Type:     vmopv1.VolumeTypeClassic,
							Limit:    ptr.To(resource.MustParse("15Gi")),
							Used:     ptr.To(resource.MustParse("5Gi")),
							Attached: true,
							DiskUUID: "101",
						}
					}

					BeforeEach(func() {
						vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
							classicDisk1(),
							classicDisk2(),
						}
					})
					AfterEach(func() {
						vm.Status.Volumes = nil
					})

					assertBaselineVolStatus := func() {
						GinkgoHelper()

						err := reconciler.ReconcileNormal(volCtx)
						Expect(err).ToNot(HaveOccurred())

						attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
						Expect(attachment).ToNot(BeNil())

						By("VM Status.Volumes are sorted by DiskUUID", func() {
							Expect(vm.Status.Volumes).To(HaveLen(4))
							Expect(attachment.Status.VolumeStatus).To(HaveLen(2))

							Expect(vm.Status.Volumes[0]).To(Equal(classicDisk1()))
							Expect(vm.Status.Volumes[1]).To(Equal(classicDisk2()))

							assertVMVolStatusFromBatchAttachmentStatus(vm, attachment, 2, 1, false)
							assertVMVolStatusFromBatchAttachmentStatus(vm, attachment, 3, 0, false)
						})
					}

					It("does not remove any existing classic disks", func() {
						assertBaselineVolStatus()
					})

					When("Existing status has usage info for a PVC", func() {
						BeforeEach(func() {
							vm.Status.Volumes = append(vm.Status.Volumes,
								vmopv1.VirtualMachineVolumeStatus{
									Name: vmVol1.Name,
									Type: vmopv1.VolumeTypeManaged,
									Used: ptr.To(resource.MustParse("1Gi")),
								},
							)
						})

						assertPVCHasUsage := func() {
							GinkgoHelper()

							Expect(vm.Status.Volumes[3].Used).To(Equal(ptr.To(resource.MustParse("1Gi"))))
						}

						It("includes the PVC usage in the result", func() {
							assertBaselineVolStatus()
							assertPVCHasUsage()
						})

						When("Existing status has stale PVC", func() {
							BeforeEach(func() {
								vm.Status.Volumes = append(vm.Status.Volumes,
									vmopv1.VirtualMachineVolumeStatus{
										Name: "non-existing-pvc",
										Type: vmopv1.VolumeTypeManaged,
										Used: ptr.To(resource.MustParse("1Gi")),
									},
								)
							})

							It("should be removed from the result", func() {
								assertBaselineVolStatus()
								assertPVCHasUsage()
							})
						})

						When("PVC resource exists with limit or request", func() {
							assertPVCHasLimit := func() {
								GinkgoHelper()

								Expect(vm.Status.Volumes[3].Limit).To(Equal(ptr.To(resource.MustParse("20Gi"))))
							}

							When("PVC has limit", func() {
								It("should report its limit", func() {
									boundPVC1.Spec.Resources.Limits = corev1.ResourceList{
										corev1.ResourceStorage: resource.MustParse("20Gi"),
									}
									Expect(ctx.Client.Update(ctx, boundPVC1)).To(Succeed())

									assertBaselineVolStatus()
									assertPVCHasUsage()
									assertPVCHasLimit()
								})
							})

							When("PVC has request", func() {
								It("should report its request", func() {
									boundPVC1.Spec.Resources.Requests = corev1.ResourceList{
										corev1.ResourceStorage: resource.MustParse("20Gi"),
									}
									Expect(ctx.Client.Update(ctx, boundPVC1)).To(Succeed())

									assertBaselineVolStatus()
									assertPVCHasUsage()
									assertPVCHasLimit()
								})
							})

							When("PVC has limit and request", func() {
								It("should report its limit", func() {
									boundPVC1.Spec.Resources.Limits = corev1.ResourceList{
										corev1.ResourceStorage: resource.MustParse("20Gi"),
									}
									boundPVC1.Spec.Resources.Requests = corev1.ResourceList{
										corev1.ResourceStorage: resource.MustParse("10Gi"),
									}
									Expect(ctx.Client.Update(ctx, boundPVC1)).To(Succeed())

									assertBaselineVolStatus()
									assertPVCHasUsage()
									assertPVCHasLimit()
								})
							})
						})
					})

					When("Existing status has crypto info for a PVC", func() {
						newCryptoStatus := func() *vmopv1.VirtualMachineVolumeCryptoStatus {
							return &vmopv1.VirtualMachineVolumeCryptoStatus{
								ProviderID: "my-provider-id",
								KeyID:      "my-key-id",
							}
						}

						assertPVCHasCrypto := func() {
							GinkgoHelper()

							Expect(vm.Status.Volumes[3].Crypto).To(Equal(newCryptoStatus()))
						}

						BeforeEach(func() {
							vm.Status.Volumes = append(vm.Status.Volumes,
								vmopv1.VirtualMachineVolumeStatus{
									Name:   vmVol1.Name,
									Type:   vmopv1.VolumeTypeManaged,
									Crypto: newCryptoStatus(),
								},
							)
						})

						It("includes the PVC crypto in the result", func() {
							assertBaselineVolStatus()
							assertPVCHasCrypto()
						})
					})
				})
			})
		})

		When("VM Spec.Volumes has CNS volume that references WFFC StorageClass", func() {
			const zoneName = "my-zone"

			var storageClass *storagev1.StorageClass
			var wffcPVC *corev1.PersistentVolumeClaim

			BeforeEach(func() {
				storageClass = builder.DummyStorageClass()
				storageClass.VolumeBindingMode = ptr.To(storagev1.VolumeBindingWaitForFirstConsumer)
				initObjects = append(initObjects, storageClass)

				wffcPVC = boundPVC1.DeepCopy()
				wffcPVC.Spec.StorageClassName = &storageClass.Name
				wffcPVC.Status.Phase = corev1.ClaimPending
				initObjects = append(initObjects, wffcPVC)

				vmVol = vmVolumeWithPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, *vmVol)
				vm.Status.Zone = zoneName
				vm.Namespace = ns
			})

			JustBeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMWaitForFirstConsumerPVC = true
				})
			})

			AfterEach(func() {
				storageClass = nil
				wffcPVC = nil
			})

			Context("Feature is disabled", func() {
				JustBeforeEach(func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMWaitForFirstConsumerPVC = false
					})
				})

				It("returns error", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(MatchError(ContainSubstring("PVC with WFFC storage class support is not enabled")))
				})
			})

			When("PVC does not exist", func() {
				BeforeEach(func() {
					vm.Spec.Volumes[0].PersistentVolumeClaim.ClaimName = "bogus"
				})

				It("returns error", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("cannot get PVC"))
				})
			})

			When("PVC StorageClassName is unset", func() {
				BeforeEach(func() {
					wffcPVC.Spec.StorageClassName = nil
				})

				It("returns error", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(ContainSubstring("does not have StorageClassName set")))
				})
			})

			When("PVC has AnnSelectedNode annotation", func() {
				BeforeEach(func() {
					wffcPVC.Annotations = map[string]string{
						storagehelpers.AnnSelectedNode: "node1",
					}
				})

				It("returns success", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())
				})
			})

			When("StorageClass does not exist", func() {
				BeforeEach(func() {
					wffcPVC.Spec.StorageClassName = ptr.To("bogus")
				})

				It("returns error", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("cannot get StorageClass"))
				})
			})

			When("VM does not have Zone assigned", func() {
				BeforeEach(func() {
					vm.Status.Zone = ""
				})

				It("returns a NoRequeueError, since an update to the VM reconciles it again", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("VM does not have Zone set"))
					Expect(pkgerr.IsNoRequeueError(err)).To(BeTrue())
				})
			})

			It("returns success", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())

				By("Adds node-is-zone and selected-node annotation to PVC", func() {
					pvc := &corev1.PersistentVolumeClaim{}
					Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(wffcPVC), pvc)).To(Succeed())
					Expect(pvc.Annotations).To(HaveKeyWithValue(constants.CNSSelectedNodeIsZoneAnnotationKey, "true"))
					Expect(pvc.Annotations).To(HaveKeyWithValue(storagehelpers.AnnSelectedNode, zoneName))
				})
			})

			Context("PVC StorageClass is host-local", func() {
				createStoragePolicy := func(policyID string, hostLocal bool) {
					GinkgoHelper()
					sp := &infrav1.StoragePolicy{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: pkgcfg.FromContext(ctx).PodNamespace,
							Name:      kubeutil.GetStoragePolicyObjectName(policyID),
						},
						Spec: infrav1.StoragePolicySpec{ID: policyID},
					}
					Expect(ctx.Client.Create(ctx, sp)).To(Succeed())
					sp.Status.HostLocal = &hostLocal
					Expect(ctx.Client.Status().Update(ctx, sp)).To(Succeed())
				}

				JustBeforeEach(func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.HostLocalStorage = true
					})

					// The policy namespace comes from the context's config.
					createStoragePolicy(storageClass.Parameters["storagePolicyID"], true)
				})

				// A host-local volume can only be reached from one host, so
				// the selected node is the Node of the host the VM runs on
				// rather than the VM's zone.
				When("the VM's status names its host", func() {
					JustBeforeEach(func() {
						Expect(ctx.Client.Create(ctx, &corev1.Node{
							ObjectMeta: metav1.ObjectMeta{
								Name: "esx-host-42.example.com",
								Annotations: map[string]string{
									kubeutil.ESXHostMoIDNodeAnnotationKey: "host-42",
								},
							},
						})).To(Succeed())
						volCtx.VM.Status.Provider = &vmopv1.VirtualMachineProviderStatus{
							HostID: "host-42",
						}
					})

					It("sets the selected node to the host's Node", func() {
						err := reconciler.ReconcileNormal(volCtx)
						Expect(err).ToNot(HaveOccurred())

						pvc := &corev1.PersistentVolumeClaim{}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(wffcPVC), pvc)).To(Succeed())
						Expect(pvc.Annotations).To(HaveKeyWithValue(storagehelpers.AnnSelectedNode, "esx-host-42.example.com"))
						Expect(pvc.Annotations).To(HaveKeyWithValue(constants.CNSSelectedNodeIsZoneAnnotationKey, "false"))
					})

					It("selects a host and a zone for PVCs sharing a class when a VAC overrides one policy", func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.StoragePolicyMutability = true
						})

						vac := builder.DummyVolumeAttributesClass()
						Expect(ctx.Client.Create(ctx, vac)).To(Succeed())
						createStoragePolicy(vac.Parameters["storagePolicyID"], false)

						second := boundPVC2.DeepCopy()
						second.Status.Phase = corev1.ClaimPending
						second.Spec.StorageClassName = &storageClass.Name
						second.Spec.VolumeAttributesClassName = &vac.Name
						Expect(ctx.Client.Create(ctx, second)).To(Succeed())
						vm.Spec.Volumes = append(vm.Spec.Volumes, *vmVolumeWithPVC2)

						Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

						first := &corev1.PersistentVolumeClaim{}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(wffcPVC), first)).To(Succeed())
						Expect(first.Annotations).To(HaveKeyWithValue(storagehelpers.AnnSelectedNode, "esx-host-42.example.com"))
						Expect(first.Annotations).To(HaveKeyWithValue(constants.CNSSelectedNodeIsZoneAnnotationKey, "false"))
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(second), second)).To(Succeed())
						Expect(second.Annotations).To(HaveKeyWithValue(storagehelpers.AnnSelectedNode, zoneName))
						Expect(second.Annotations).To(HaveKeyWithValue(constants.CNSSelectedNodeIsZoneAnnotationKey, "true"))
					})

					When("the VMWaitForFirstConsumerPVC feature is disabled", func() {
						JustBeforeEach(func() {
							pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
								config.Features.VMWaitForFirstConsumerPVC = false
							})
						})

						// Host-local is just another flavor of WFFC and does not
						// depend on the zonal WFFC feature.
						It("still sets the selected node to the host's Node", func() {
							err := reconciler.ReconcileNormal(volCtx)
							Expect(err).ToNot(HaveOccurred())

							pvc := &corev1.PersistentVolumeClaim{}
							Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(wffcPVC), pvc)).To(Succeed())
							Expect(pvc.Annotations).To(HaveKeyWithValue(storagehelpers.AnnSelectedNode, "esx-host-42.example.com"))
							Expect(pvc.Annotations).To(HaveKeyWithValue(constants.CNSSelectedNodeIsZoneAnnotationKey, "false"))
						})
					})

					When("the PVC's data source is the VM itself", func() {
						JustBeforeEach(func() {
							pvc := &corev1.PersistentVolumeClaim{}
							Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(wffcPVC), pvc)).To(Succeed())
							pvc.Spec.DataSourceRef = &corev1.TypedObjectReference{
								APIGroup: ptr.To(vmopv1.GroupVersion.Group),
								Kind:     "VirtualMachine",
								Name:     volCtx.VM.Name,
							}
							Expect(ctx.Client.Update(ctx, pvc)).To(Succeed())
						})

						It("does not set the selected node", func() {
							Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

							pvc := &corev1.PersistentVolumeClaim{}
							Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(wffcPVC), pvc)).To(Succeed())
							Expect(pvc.Annotations).ToNot(HaveKey(storagehelpers.AnnSelectedNode))
						})
					})
				})

				When("the VM's status does not name its host yet", func() {
					It("does not set the selected node, and waits for the VM to be updated", func() {
						err := reconciler.ReconcileNormal(volCtx)
						Expect(err).To(MatchError(ContainSubstring("VM does not have a host set")))
						Expect(pkgerr.IsNoRequeueError(err)).To(BeTrue())

						pvc := &corev1.PersistentVolumeClaim{}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(wffcPVC), pvc)).To(Succeed())
						Expect(pvc.Annotations).ToNot(HaveKey(storagehelpers.AnnSelectedNode))
					})
				})

				When("the HostLocalStorage feature is disabled", func() {
					JustBeforeEach(func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.HostLocalStorage = false
						})
					})

					It("falls back to zone-based selected-node", func() {
						err := reconciler.ReconcileNormal(volCtx)
						Expect(err).ToNot(HaveOccurred())

						pvc := &corev1.PersistentVolumeClaim{}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(wffcPVC), pvc)).To(Succeed())
						Expect(pvc.Annotations).To(HaveKeyWithValue(constants.CNSSelectedNodeIsZoneAnnotationKey, "true"))
						Expect(pvc.Annotations).To(HaveKeyWithValue(storagehelpers.AnnSelectedNode, zoneName))
					})
				})
			})

			When("There an existing CnsNodeVMBatchAttachment has the volume with that PVC in spec", func() {
				BeforeEach(func() {
					batchAtt := cnsBatchAttachmentForVMVolume(vm, nil)
					batchAtt.Spec.Volumes = []cnsv1alpha1.VolumeSpec{
						{
							Name: volumeName1,
							PersistentVolumeClaim: cnsv1alpha1.PersistentVolumeClaimSpec{
								ClaimName: claimName1,
							},
						},
					}

					initObjects = append(initObjects, batchAtt)
				})

				It("returns success and skip handling PVC with WFFC", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					By("Skip adding node-is-zone and selected-node annotation to PVC", func() {
						pvc := &corev1.PersistentVolumeClaim{}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(wffcPVC), pvc)).To(Succeed())
						Expect(pvc.Annotations).NotTo(HaveKeyWithValue(constants.CNSSelectedNodeIsZoneAnnotationKey, "true"))
						Expect(pvc.Annotations).NotTo(HaveKeyWithValue(storagehelpers.AnnSelectedNode, zoneName))
					})

					By("Keeping the volume in batchAttachment spec", func() {
						attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
						Expect(attachment).ToNot(BeNil())
						Expect(attachment.Spec.Volumes).To(HaveLen(1))
						attVol1 := attachment.Spec.Volumes[0]
						Expect(attVol1.Name).To(Equal(volumeName1))
						Expect(attVol1.PersistentVolumeClaim.ClaimName).To(Equal(claimName1))
					})
				})
			})
		})

		When("VM Spec.Volumes is empty and there is an existing CnsNodeVMBatchAttachment", func() {
			var attachment *cnsv1alpha1.CnsNodeVMBatchAttachment
			BeforeEach(func() {
				attachment = cnsBatchAttachmentForVMVolume(vm, []vmopv1.VirtualMachineVolume{})
			})

			AfterEach(func() {
				attachment = nil
			})

			JustBeforeEach(func() {
				initObjects = append(initObjects, attachment)
			})

			When("there is no pvcs on the VM", func() {
				It("Should keep batchAttachment with empty spec.volumes", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())
					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(attachment).ToNot(BeNil())
					Expect(attachment.Spec.Volumes).To(BeEmpty())

					Expect(vm.Status.Volumes).To(BeEmpty())
				})
			})

			When("VM Spec.Volumes has changed PVC", func() {
				BeforeEach(func() {
					vmVol1 := *vmVolumeWithPVC1
					vmVolWithDifferentPVC := *vmVolumeWithPVC1
					vmVolWithDifferentPVC.PersistentVolumeClaim.ClaimName = boundPVC2.Name
					// VM Spec has Volume with new PVC.
					vm.Spec.Volumes = append(vm.Spec.Volumes, vmVolWithDifferentPVC)
					initObjects = append(initObjects, boundPVC2)

					// Old attachment still points to vmVol1 with old PVC.
					attachment = cnsBatchAttachmentForVMVolume(vm, []vmopv1.VirtualMachineVolume{vmVol1})
					attachment.Status.VolumeStatus = append(attachment.Status.VolumeStatus,
						cnsv1alpha1.VolumeStatus{
							Name: vmVol1.Name,
							PersistentVolumeClaim: cnsv1alpha1.PersistentVolumeClaimStatus{
								ClaimName: claimName1,
								Conditions: []metav1.Condition{
									{
										Type:    cnsv1alpha1.ConditionAttached,
										Status:  metav1.ConditionTrue,
										Reason:  "True",
										Message: "",
									},
								},
							},
						},
					)

					vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
						{
							Name:     "cns-volume1-1",
							Attached: true,
						},
					}

					initObjects = append(initObjects, attachment)
				})

				It("returns success and refresh the vm volume status", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(attachment).ToNot(BeNil())

					By("VM Status.Volumes are stable-sorted by Spec.Volumes order", func() {
						Expect(vm.Status.Volumes).To(HaveLen(1))
						Expect(attachment.Status.VolumeStatus).To(HaveLen(1))
						assertVMVolStatusFromBatchAttachmentSpec(vm, attachment, 0, 0)
					})
				})
			})

			When("VM Spec.Volumes has a new volume that causes an error in buildVolumeSpecs", func() {
				BeforeEach(func() {
					vmVol1 := *vmVolumeWithPVC1

					// VM Spec has existing volume and a new volume with unsupported disk mode.
					vmVolWithUnsupportedMode := *vmVolumeWithPVC2
					vmVolWithUnsupportedMode.DiskMode = "UnsupportedDiskMode"
					vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol1, vmVolWithUnsupportedMode)
					initObjects = append(initObjects, boundPVC1, boundPVC2)

					// Old attachment points to vmVol1.
					attachment = cnsBatchAttachmentForVMVolume(vm, []vmopv1.VirtualMachineVolume{vmVol1})
					attachment.Status.VolumeStatus = append(attachment.Status.VolumeStatus,
						cnsv1alpha1.VolumeStatus{
							Name: vmVol1.Name,
							PersistentVolumeClaim: cnsv1alpha1.PersistentVolumeClaimStatus{
								ClaimName: claimName1,
								Conditions: []metav1.Condition{
									{
										Type:    cnsv1alpha1.ConditionAttached,
										Status:  metav1.ConditionTrue,
										Reason:  "True",
										Message: "",
									},
								},
							},
						},
					)

					vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
						{
							Name:     vmVol1.Name,
							Attached: true,
							Type:     vmopv1.VolumeTypeManaged,
						},
					}

					initObjects = append(initObjects, attachment)
				})

				It("returns error and does not update batch attachment or VM status", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("unsupported disk mode"))

					// Verify batch attachment is not updated (still has 1 volume)
					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(attachment).ToNot(BeNil())
					Expect(attachment.Spec.Volumes).To(HaveLen(1))
					Expect(attachment.Spec.Volumes[0].Name).To(Equal(vmVolumeWithPVC1.Name))

					// Verify VM status volumes is not updated (still has 1 volume, no -detaching suffix)
					Expect(vm.Status.Volumes).To(HaveLen(1))
					Expect(vm.Status.Volumes[0].Name).To(Equal(vmVolumeWithPVC1.Name))
					Expect(vm.Status.Volumes[0].Attached).To(BeTrue())
				})
			})

			When("existing CnsNodeVMBatchAttachment has detaching volume in status", func() {
				BeforeEach(func() {
					attachment.Status.VolumeStatus = append(attachment.Status.VolumeStatus,
						cnsv1alpha1.VolumeStatus{
							Name: volumeName1 + detachingVolumeSuffix,
							PersistentVolumeClaim: cnsv1alpha1.PersistentVolumeClaimStatus{
								ClaimName: claimName1,
								Conditions: []metav1.Condition{
									{
										Type:    cnsv1alpha1.ConditionAttached,
										Status:  metav1.ConditionTrue,
										Reason:  "True",
										Message: "",
									},
								},
								DiskUUID: dummyDiskUUID,
							},
						},
					)
					initObjects = append(initObjects, attachment)
				})

				It("returns success and refresh the vm volume status", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(attachment).ToNot(BeNil())
					Expect(attachment.Spec.Volumes).To(BeEmpty())

					By("VM Status.Volumes should contain the volume with detaching suffix", func() {
						Expect(vm.Status.Volumes).To(HaveLen(1))
						assertVMVolStatusFromBatchAttachmentStatus(vm, attachment, 0, 0, false)
					})
				})
			})

			When("Volumes are just being detached and CnsNodeVMBatchAttachment's status has not been cleared by CSI yet", func() {
				BeforeEach(func() {
					attachment.Status.VolumeStatus = append(attachment.Status.VolumeStatus,
						cnsv1alpha1.VolumeStatus{
							Name: volumeName1 + detachingVolumeSuffix,
							PersistentVolumeClaim: cnsv1alpha1.PersistentVolumeClaimStatus{
								ClaimName: claimName1,
								Conditions: []metav1.Condition{
									{
										Type:    cnsv1alpha1.ConditionAttached,
										Status:  metav1.ConditionFalse,
										Reason:  "True",
										Message: "",
									},
								},
								DiskUUID: "diskuuid1",
							},
						},
						cnsv1alpha1.VolumeStatus{
							Name: volumeName2,
							PersistentVolumeClaim: cnsv1alpha1.PersistentVolumeClaimStatus{
								ClaimName: claimName2,
								Conditions: []metav1.Condition{
									{
										Type:    cnsv1alpha1.ConditionAttached,
										Status:  metav1.ConditionTrue,
										Reason:  "True",
										Message: "",
									},
								},
								DiskUUID: "diskuuid2",
							},
						},
					)
					initObjects = append(initObjects, attachment)
				})

				It("returns success and refresh the vm volume status", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					attachment := getCNSBatchAttachmentForVolumeName(ctx, vm)
					Expect(attachment).ToNot(BeNil())
					Expect(attachment.Spec.Volumes).To(BeEmpty())

					By("VM Status.Volumes should contain the volume with detaching suffix", func() {
						Expect(vm.Status.Volumes).To(HaveLen(2))
						assertVMVolStatusFromBatchAttachmentStatus(vm, attachment, 0, 0, false)
						assertVMVolStatusFromBatchAttachmentStatus(vm, attachment, 1, 1, true)
					})
				})
			})
		})
	})

	Context("ReconcileDelete", func() {
		When("VM is marked for deletion", func() {
			BeforeEach(func() {
				now := metav1.Now()
				vm.DeletionTimestamp = &now
			})

			It("returns success", func() {
				err := reconciler.ReconcileDelete(volCtx)
				Expect(err).ToNot(HaveOccurred())
			})
		})
	})
}

func cnsBatchAttachmentForVMVolume(
	vm *vmopv1.VirtualMachine,
	vmVols []vmopv1.VirtualMachineVolume,
) *cnsv1alpha1.CnsNodeVMBatchAttachment {
	batchAttachment := &cnsv1alpha1.CnsNodeVMBatchAttachment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      util.CNSBatchAttachmentNameForVM(vm.Name),
			Namespace: vm.Namespace,
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion:         "vmoperator.vmware.com/v1alpha1",
					Kind:               "VirtualMachine",
					Name:               vm.Name,
					UID:                vm.UID,
					Controller:         ptr.To(true),
					BlockOwnerDeletion: ptr.To(true),
				},
			},
		},
		Spec: cnsv1alpha1.CnsNodeVMBatchAttachmentSpec{
			InstanceUUID: vm.Status.InstanceUUID,
			Volumes:      []cnsv1alpha1.VolumeSpec{},
		},
		Status: cnsv1alpha1.CnsNodeVMBatchAttachmentStatus{
			VolumeStatus: []cnsv1alpha1.VolumeStatus{},
		},
	}

	for _, vmVol := range vmVols {
		batchAttachment.Spec.Volumes = append(batchAttachment.Spec.Volumes,
			cnsv1alpha1.VolumeSpec{
				Name: vmVol.Name,
				PersistentVolumeClaim: cnsv1alpha1.PersistentVolumeClaimSpec{
					ClaimName: vmVol.PersistentVolumeClaim.ClaimName,
				},
			})
	}

	return batchAttachment
}

func assertVMVolStatusFromBatchAttachmentStatus(
	vm *vmopv1.VirtualMachine,
	attachment *cnsv1alpha1.CnsNodeVMBatchAttachment,
	vmVolStatusIndex,
	attachmentStatusIndex int,
	detachingSuffix bool,
) {
	GinkgoHelper()

	Expect(len(vm.Status.Volumes)).To(BeNumerically(">", vmVolStatusIndex), fmt.Sprintf("vm volume status should have len larger than %d", vmVolStatusIndex))
	vmVolStatus := vm.Status.Volumes[vmVolStatusIndex]
	Expect(len(attachment.Status.VolumeStatus)).To(BeNumerically(">", attachmentStatusIndex), fmt.Sprintf("attachment volume status should have len larger than %d", attachmentStatusIndex))
	attachmentVolStatus := attachment.Status.VolumeStatus[attachmentStatusIndex]

	volName := attachmentVolStatus.Name
	if detachingSuffix {
		volName = attachmentVolStatus.Name + ":detaching"
	}
	Expect(vmVolStatus.Name).To(Equal(volName), "volume name should match")
	Expect(vmVolStatus.Type).To(Equal(vmopv1.VolumeTypeManaged), "type should match")
	Expect(vmVolStatus.Attached).To(Equal(attachmentVolStatus.PersistentVolumeClaim.Conditions[0].Status == metav1.ConditionTrue), "attached should match")
	Expect(vmVolStatus.DiskUUID).To(Equal(attachmentVolStatus.PersistentVolumeClaim.DiskUUID), "diskuuid should match")
	Expect(vmVolStatus.Error).To(Equal(attachmentVolStatus.PersistentVolumeClaim.Conditions[0].Message), "error should match")
}

func assertVMVolStatusFromBatchAttachmentSpec(
	vm *vmopv1.VirtualMachine,
	attachment *cnsv1alpha1.CnsNodeVMBatchAttachment,
	vmVolStatusIndex,
	attachmentStatusIndex int,
) {
	GinkgoHelper()

	Expect(len(vm.Status.Volumes)).To(BeNumerically(">", vmVolStatusIndex), fmt.Sprintf("vm volume status should have len larger than %d", vmVolStatusIndex))
	vmVolStatus := vm.Status.Volumes[vmVolStatusIndex]
	Expect(len(attachment.Spec.Volumes)).To(BeNumerically(">", attachmentStatusIndex), fmt.Sprintf("attachment volume spec should have len larger than %d", attachmentStatusIndex))
	attachmentVolSpec := attachment.Spec.Volumes[attachmentStatusIndex]

	Expect(vmVolStatus.Type).To(Equal(vmopv1.VolumeTypeManaged), "type should match")
	Expect(vmVolStatus.Name).To(Equal(attachmentVolSpec.Name), "volume name should match")
	Expect(vmVolStatus.Attached).To(BeFalse(), "attached should be set to false by default")
	Expect(vmVolStatus.DiskUUID).To(BeEmpty(), "diskUUID should be set to empty by default")
	Expect(vmVolStatus.Error).To(BeEmpty(), "error should be set to empty by default")
}

func assertVMVolStatusFromLegacyAttachment(
	name string,
	attachment *cnsv1alpha1.CnsNodeVmAttachment,
	vmVolStatus vmopv1.VirtualMachineVolumeStatus,
) {
	GinkgoHelper()

	diskUUID := attachment.Status.AttachmentMetadata[cnsv1alpha1.AttributeFirstClassDiskUUID]

	Expect(vmVolStatus.Name).To(Equal(name))
	Expect(vmVolStatus.Attached).To(Equal(attachment.Status.Attached))
	Expect(vmVolStatus.DiskUUID).To(Equal(diskUUID))
	Expect(vmVolStatus.Error).To(Equal(attachment.Status.Error))
}

// unitTestsConcurrentStatusUpdates covers the scenario where the volume
// batch controller and the main VM controller (vmlifecycle/update_status.go)
// independently update the shared VirtualMachine status.Volumes list. A
// reconcile that's computed against a stale snapshot must not be able to
// silently overwrite a field (e.g. ControllerType) that the other controller
// concurrently wrote - it must converge without losing it.
func unitTestsConcurrentStatusUpdates() {
	Describe(
		"Reattaching volumes while another controller concurrently updates status",
		Label(testlabels.Controller, testlabels.API),
		func() {
			const (
				ns                = "dummy-ns-concurrent-status"
				dummyBiosUUID     = "dummy-bios-uuid"
				dummyInstanceUUID = "dummy-instance-uuid"
				dummyDiskUUID     = "111-222-333-disk-uuid"
				claimName1        = "pvc-volume-1"
				volumeName1       = "cns-volume-1"
			)

			var (
				reconciler       *volumebatch.Reconciler
				ctx              *builder.UnitTestContextForController
				vm               *vmopv1.VirtualMachine
				vmVolumeWithPVC1 vmopv1.VirtualMachineVolume
				boundPVC1        *corev1.PersistentVolumeClaim
			)

			BeforeEach(func() {
				vmVolumeWithPVC1 = vmopv1.VirtualMachineVolume{
					Name: volumeName1,
					VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
						PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
							PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{ClaimName: claimName1},
						},
					},
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: new(int32),
					UnitNumber:          new(int32),
					DiskMode:            vmopv1.VolumeDiskModePersistent,
					SharingMode:         vmopv1.VolumeSharingModeNone,
				}

				vm = &vmopv1.VirtualMachine{
					ObjectMeta: metav1.ObjectMeta{Name: "dummy-vm", Namespace: ns},
					Spec:       vmopv1.VirtualMachineSpec{Volumes: []vmopv1.VirtualMachineVolume{vmVolumeWithPVC1}},
					Status: vmopv1.VirtualMachineStatus{
						BiosUUID:     dummyBiosUUID,
						InstanceUUID: dummyInstanceUUID,
						Hardware: &vmopv1.VirtualMachineHardwareStatus{
							Controllers: []vmopv1.VirtualControllerStatus{
								{Type: vmopv1.VirtualControllerTypeSCSI, BusNumber: 0, DeviceKey: 1000},
							},
						},
					},
				}

				boundPVC1 = &corev1.PersistentVolumeClaim{
					ObjectMeta: metav1.ObjectMeta{Name: claimName1, Namespace: ns},
					Status:     corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
				}

				// No VolumeStatus on the attachment yet - CSI hasn't
				// reported it as attached at round 1.
				attachment := cnsBatchAttachmentForVMVolume(vm, []vmopv1.VirtualMachineVolume{vmVolumeWithPVC1})

				ctx = suite.NewUnitTestContextForController()
				ctx.Client = fake.NewClientBuilder().
					WithScheme(ctx.Client.Scheme()).
					WithObjects(vm, boundPVC1, attachment).
					WithStatusSubresource(builder.KnownObjectTypes()...).
					WithIndex(
						&cnsv1alpha1.CnsNodeVmAttachment{},
						"spec.nodeuuid",
						func(rawObj client.Object) []string {
							attachment := rawObj.(*cnsv1alpha1.CnsNodeVmAttachment)
							return []string{attachment.Spec.NodeUUID}
						}).
					Build()
				reconciler = volumebatch.NewReconciler(ctx, ctx.Client, ctx.Logger, ctx.Recorder, ctx.VMProvider)
			})

			AfterEach(func() {
				ctx.AfterEach()
				ctx = nil
			})

			// simulateAttach marks the batch attachment as CSI-attached with
			// a DiskUUID, mirroring what happens shortly after reattach.
			simulateAttach := func() {
				liveAttachment := &cnsv1alpha1.CnsNodeVMBatchAttachment{}
				Expect(ctx.Client.Get(ctx, client.ObjectKey{
					Name:      util.CNSBatchAttachmentNameForVM(vm.Name),
					Namespace: vm.Namespace,
				}, liveAttachment)).To(Succeed())
				liveAttachment.Status.VolumeStatus = append(liveAttachment.Status.VolumeStatus,
					cnsv1alpha1.VolumeStatus{
						Name: vmVolumeWithPVC1.Name,
						PersistentVolumeClaim: cnsv1alpha1.PersistentVolumeClaimStatus{
							ClaimName: claimName1,
							DiskUUID:  dummyDiskUUID,
							Conditions: []metav1.Condition{
								{Type: cnsv1alpha1.ConditionAttached, Status: metav1.ConditionTrue},
							},
						},
					},
				)
				Expect(ctx.Client.Status().Update(ctx, liveAttachment)).To(Succeed())
			}

			// reconcileAndFetch runs one volume batch ReconcileNormal call
			// against a fresh Get of the VM and returns both the mutated
			// in-memory object and a patch.Helper capturing the "before"
			// state from that Get - i.e. it hasn't been patched back yet.
			reconcileAndFetch := func() (*vmopv1.VirtualMachine, *patch.Helper) {
				fetched := &vmopv1.VirtualMachine{}
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vm), fetched)).To(Succeed())
				helper, err := patch.NewHelper(fetched, ctx.Client)
				Expect(err).ToNot(HaveOccurred())
				Expect(reconciler.ReconcileNormal(&pkgctx.VolumeContext{
					Context: ctx, Logger: ctx.Logger, VM: fetched,
				})).To(Succeed())

				return fetched, helper
			}

			getControllerType := func() vmopv1.VirtualControllerType {
				latest := &vmopv1.VirtualMachine{}
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vm), latest)).To(Succeed())
				Expect(latest.Status.Volumes).To(HaveLen(1))

				return latest.Status.Volumes[0].ControllerType
			}

			// backfillControllerType simulates the main VM controller's
			// concurrent write (vmlifecycle/update_status.go backfilling
			// ControllerType from vSphere hardware info), landing after the
			// volume batch controller's Get in reconcileAndFetch above.
			backfillControllerType := func() error {
				freshVM := &vmopv1.VirtualMachine{}
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vm), freshVM)).To(Succeed())
				helper, err := patch.NewHelper(freshVM, ctx.Client)
				Expect(err).ToNot(HaveOccurred())
				Expect(freshVM.Status.Volumes).To(HaveLen(1))
				freshVM.Status.Volumes[0].ControllerType = vmopv1.VirtualControllerTypeSCSI

				return helper.Patch(ctx, freshVM, patch.WithStatusOptimisticLock{})
			}

			It("does not lose the concurrently-written ControllerType, and converges on retry", func() {
				// Round 1: creates the placeholder status entry
				// (Attached=false, no ControllerType) and patches it.
				round1VM, round1Helper := reconcileAndFetch()
				Expect(round1VM.Status.Volumes[0].Attached).To(BeFalse())
				Expect(round1VM.Status.Volumes[0].ControllerType).To(BeEmpty())
				Expect(round1Helper.Patch(ctx, round1VM, patch.WithStatusOptimisticLock{})).To(Succeed())

				simulateAttach()

				// Round 2: reads a snapshot taken right after simulateAttach,
				// but before the concurrent ControllerType backfill below,
				// and recomputes: Attached flips true (a genuine change from
				// its own perspective), but ControllerType is still empty.
				// Not patched back yet.
				staleVM, staleHelper := reconcileAndFetch()
				Expect(staleVM.Status.Volumes[0].Attached).To(BeTrue())
				Expect(staleVM.Status.Volumes[0].ControllerType).To(BeEmpty())

				Expect(backfillControllerType()).To(Succeed())
				Expect(getControllerType()).To(Equal(vmopv1.VirtualControllerTypeSCSI), "sanity: fresh write landed")

				// The volume batch controller now patches back its round-2
				// result, computed before the concurrent backfill above.
				// Attached differs from staleHelper's captured "before", so
				// the whole Volumes list - including the stale, empty
				// ControllerType - is part of this patch. It must fail with
				// a conflict rather than silently overwrite the concurrent
				// write.
				err := staleHelper.Patch(ctx, staleVM, patch.WithStatusOptimisticLock{})
				Expect(err).To(HaveOccurred(),
					"the stale patch must be rejected rather than silently overwrite the concurrently-written ControllerType")
				Expect(getControllerType()).To(Equal(vmopv1.VirtualControllerTypeSCSI),
					"the concurrently-written ControllerType must survive the rejected stale patch")

				// On retry (as controller-runtime would do after a conflict
				// error), the volume batch controller converges without
				// loss: its next reconcile starts from a fresh snapshot that
				// already has ControllerType set, so its own carry-forward
				// preserves it.
				retryVM, retryHelper := reconcileAndFetch()
				Expect(retryHelper.Patch(ctx, retryVM, patch.WithStatusOptimisticLock{})).To(Succeed())
				Expect(getControllerType()).To(Equal(vmopv1.VirtualControllerTypeSCSI),
					"ControllerType must still be present after the volume batch controller's retry")
			})
		})
}
