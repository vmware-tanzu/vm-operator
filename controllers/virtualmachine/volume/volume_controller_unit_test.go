// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package volume_test

import (
	"context"
	"errors"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	apierrorsutil "k8s.io/apimachinery/pkg/util/errors"
	storagehelpers "k8s.io/component-helpers/storage/volume"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	cnsv1alpha1 "github.com/vmware-tanzu/vm-operator/external/vsphere-csi-driver/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachine/volume"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	providerfake "github.com/vmware-tanzu/vm-operator/pkg/providers/fake"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/util"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func unitTests() {
	Describe(
		"Reconcile",
		Label(
			testlabels.Controller,
			testlabels.API,
		),
		unitTestsReconcile,
	)
}

func unitTestsReconcile() {
	const (
		dummyBiosUUID                 = "dummy-bios-uuid"
		dummyDiskUUID                 = "111-222-333-disk-uuid"
		dummyInstanceStorageClassName = "dummy-instance-storage-class"
	)

	var (
		initObjects         []client.Object
		withFuncs           interceptor.Funcs
		ctx                 *builder.UnitTestContextForController
		instanceStorageTest bool

		reconciler     *volume.Reconciler
		fakeVMProvider *providerfake.VMProvider
		volCtx         *pkgctx.VolumeContext
		vm             *vmopv1.VirtualMachine

		vmVol            vmopv1.VirtualMachineVolume
		vmVolumeWithPVC1 *vmopv1.VirtualMachineVolume
		boundPVC1        *corev1.PersistentVolumeClaim
		vmVolumeWithPVC2 *vmopv1.VirtualMachineVolume
		boundPVC2        *corev1.PersistentVolumeClaim

		vmVolForInstPVC1 *vmopv1.VirtualMachineVolume
	)

	BeforeEach(func() {
		const ns = "dummy-ns"

		vmVolumeWithPVC1 = &vmopv1.VirtualMachineVolume{
			Name: "cns-volume-1",
			VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
				PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
					PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: "pvc-volume-1",
					},
				},
			},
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
			Name: "cns-volume-2",
			VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
				PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
					PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: "pvc-volume-2",
					},
				},
			},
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

		vm = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "dummy-vm",
				Namespace: ns,
			},
			Status: vmopv1.VirtualMachineStatus{
				BiosUUID: dummyBiosUUID,
			},
		}

		vmVolForInstPVC1 = &vmopv1.VirtualMachineVolume{
			Name: "instance-pvc-1",
			VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
				PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
					PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: "instance-pvc-1",
					},
					InstanceVolumeClaim: &vmopv1.InstanceVolumeClaimVolumeSource{
						StorageClass: dummyInstanceStorageClassName,
						Size:         resource.MustParse("256Gi"),
					},
				},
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

		reconciler = volume.NewReconciler(
			ctx,
			ctx.Client,
			ctx.Logger,
			ctx.Recorder,
			ctx.VMProvider,
		)
		fakeVMProvider = ctx.VMProvider.(*providerfake.VMProvider)

		if instanceStorageTest {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.InstanceStorage = true
			})
			reconciler.GetInstanceStoragePVCClient = func() (client.Reader, error) {
				return ctx.Client, nil
			}
		}

		volCtx = &pkgctx.VolumeContext{
			Context: ctx,
			Logger:  ctx.Logger,
			VM:      vm,
		}
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
		initObjects = nil
		withFuncs = interceptor.Funcs{}
		volCtx = nil
		reconciler = nil
		instanceStorageTest = false
	})

	getCNSAttachmentForVolumeName := func(vm *vmopv1.VirtualMachine, volumeName string) *cnsv1alpha1.CnsNodeVmAttachment {

		GinkgoHelper()

		objectKey := client.ObjectKey{Name: util.CNSAttachmentNameForVolume(vm.Name, volumeName), Namespace: vm.Namespace}
		attachment := &cnsv1alpha1.CnsNodeVmAttachment{}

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

		When("Instance storage is configured on VM", func() {
			BeforeEach(func() {
				vmVol = *vmVolForInstPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol)
				vm.Annotations = make(map[string]string)
				vm.Annotations[constants.InstanceStorageSelectedNodeAnnotationKey] = "selected-node.domain.com"
				vm.Annotations[constants.InstanceStorageSelectedNodeMOIDAnnotationKey] = "host-88"
			})

			BeforeEach(func() {
				instanceStorageTest = true
			})

			It("selected-node annotation not set - no PVCs created", func() {
				delete(vm.Annotations, constants.InstanceStorageSelectedNodeAnnotationKey)
				delete(vm.Annotations, constants.InstanceStorageSelectedNodeMOIDAnnotationKey)
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())
				expectPVCsStatus(volCtx, ctx, false, false, 0)
			})

			It("PVCs are created but not bound after selected-node annotation set", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())
				expectPVCsStatus(volCtx, ctx, true, false, len(vm.Spec.Volumes))

				By("Multiple reconciles", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())
					expectPVCsStatus(volCtx, ctx, true, false, len(vm.Spec.Volumes))
				})
			})

			It("PVCs are created and placement is failed - remove all error PVCs", func() {
				By("create PVCs and not realized", func() {
					Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())
					expectPVCsStatus(volCtx, ctx, true, false, len(vm.Spec.Volumes))
				})

				By("Adjust PVC CreationTimestamp", func() {
					adjustPVCCreationTimestamp(volCtx, ctx)
				})

				By("PVCs realization turned into error - remove all PVCs", func() {
					patchInstanceStoragePVCs(volCtx, ctx, false, true)
					Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())
					expectPVCsStatus(volCtx, ctx, false, false, 0)
				})
			})

			It("PVCs are created and realized", func() {
				By("create PVCs and not realized", func() {
					Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())
					expectPVCsStatus(volCtx, ctx, true, false, len(vm.Spec.Volumes))
				})

				By("PVCs are bound", func() {
					patchInstanceStoragePVCs(volCtx, ctx, true, false)
					Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())
					expectPVCsStatus(volCtx, ctx, true, true, len(vm.Spec.Volumes))
				})
			})

			When("Storage policy quota is insufficient - PVCs should not create", func() {
				BeforeEach(func() {
					withFuncs = interceptor.Funcs{
						Create: func(ctx context.Context, client client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
							return apierrors.NewForbidden(schema.GroupResource{}, "", errors.New("insufficient quota for creating PVC"))
						},
					}
				})

				It("returns error", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("insufficient quota"))
					expectPVCsStatus(volCtx, ctx, true, false, 0)
				})
			})

			When("VM has nil spec.crypto", func() {
				BeforeEach(func() {
					vm.Spec.Crypto = nil
				})
				Specify("PVCs are created sans the expected annotation", func() {
					Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())
					pvcList, err := getInstanceStoragePVCs(volCtx, ctx)
					Expect(err).ToNot(HaveOccurred())
					Expect(pvcList).ToNot(BeEmpty())
					for i := range pvcList {
						Expect(pvcList[i].Annotations).ToNot(HaveKey(constants.EncryptionClassNameAnnotation))
					}
				})
			})

			When("VM has empty spec.crypto.encryptionClassName", func() {
				BeforeEach(func() {
					vm.Spec.Crypto = &vmopv1.VirtualMachineCryptoSpec{
						EncryptionClassName: "",
					}
				})
				Specify("PVCs are created sans the expected annotation", func() {
					Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())
					pvcList, err := getInstanceStoragePVCs(volCtx, ctx)
					Expect(err).ToNot(HaveOccurred())
					Expect(pvcList).ToNot(BeEmpty())
					for i := range pvcList {
						Expect(pvcList[i].Annotations).ToNot(HaveKey(constants.EncryptionClassNameAnnotation))
					}
				})
			})

			When("VM has non-empty spec.crypto.encryptionClassName", func() {
				BeforeEach(func() {
					vm.Spec.Crypto = &vmopv1.VirtualMachineCryptoSpec{
						EncryptionClassName: "my-encryption-class",
					}
				})
				Specify("PVCs are created with the expected annotation", func() {
					Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())
					pvcList, err := getInstanceStoragePVCs(volCtx, ctx)
					Expect(err).ToNot(HaveOccurred())
					Expect(pvcList).ToNot(BeEmpty())
					for i := range pvcList {
						Expect(pvcList[i].Annotations).To(HaveKeyWithValue(
							constants.EncryptionClassNameAnnotation,
							vm.Spec.Crypto.EncryptionClassName))
					}
				})
			})
		})

		When("VM does not have BiosUUID", func() {
			BeforeEach(func() {
				vmVol = *vmVolumeWithPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol)
				vm.Status.BiosUUID = ""
			})

			It("returns success", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())

				By("Did not create CnsNodeVmAttachment", func() {
					Expect(getCNSAttachmentForVolumeName(vm, vmVol.Name)).To(BeNil())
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

		When("CnsNodeVmAttachment exists for a different VM", func() {
			BeforeEach(func() {
				vmVol = *vmVolumeWithPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol)
				attachment := cnsAttachmentForVMVolume(vm, vmVol)

				otherAttachment := cnsAttachmentForVMVolume(vm, *vmVolumeWithPVC2)
				otherAttachment.Spec.NodeUUID = "some-other-uuid"
				otherAttachment.Status.Attached = true
				otherAttachment.Status.AttachmentMetadata = map[string]string{
					cnsv1alpha1.AttributeFirstClassDiskUUID: dummyDiskUUID,
				}
				initObjects = append(initObjects, attachment, otherAttachment)
			})

			It("returns success", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())

				By("Ignores the CnsNodeVmAttachment for other VM", func() {
					Expect(vm.Status.Volumes).To(HaveLen(1))

					attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)
					Expect(attachment).ToNot(BeNil())
					assertVMVolStatusFromAttachment(vmVol, attachment, vm.Status.Volumes[0])
				})
			})
		})

		When("VM Spec.Volumes contains CNS volumes and VM isn't powered on", func() {
			var vmVol1, vmVol2 vmopv1.VirtualMachineVolume

			BeforeEach(func() {
				initObjects = append(initObjects, boundPVC1, boundPVC2)

				vmVol1 = *vmVolumeWithPVC1
				vmVol2 = *vmVolumeWithPVC2
				vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol1, vmVol2)
				vm.Status.PowerState = vmopv1.VirtualMachinePowerStateOff
			})

			It("only allows one pending attachment at a time", func() {
				Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

				By("Created first CnsNodeVmAttachment", func() {
					attachments := &cnsv1alpha1.CnsNodeVmAttachmentList{}
					Expect(ctx.Client.List(ctx, attachments, client.InNamespace(vm.Namespace))).To(Succeed())
					Expect(attachments.Items).To(HaveLen(1))

					attachment := getCNSAttachmentForVolumeName(vm, vmVol1.Name)
					Expect(attachment).ToNot(BeNil())
					assertAttachmentSpecFromVMVol(vm, vmVol1, attachment)

					By("Expected VM Status.Volumes", func() {
						Expect(vm.Status.Volumes).To(HaveLen(1))
						assertVMVolStatusFromAttachment(vmVol1, attachment, vm.Status.Volumes[0])
					})

					// Mark as attached to let next volume proceed.
					attachment.Status.Attached = true
					Expect(ctx.Client.Status().Update(ctx, attachment)).To(Succeed())
				})

				Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

				By("First Volume is marked as attached", func() {
					Expect(vm.Status.Volumes).To(HaveLen(2))

					attachment := getCNSAttachmentForVolumeName(vm, vmVol1.Name)
					Expect(attachment).ToNot(BeNil())
					Expect(attachment.Status.Attached).To(BeTrue())
					assertVMVolStatusFromAttachment(vmVol1, attachment, vm.Status.Volumes[0])
				})

				By("Created second CnsNodeVmAttachment", func() {
					attachments := &cnsv1alpha1.CnsNodeVmAttachmentList{}
					Expect(ctx.Client.List(ctx, attachments, client.InNamespace(vm.Namespace))).To(Succeed())
					Expect(attachments.Items).To(HaveLen(2))

					Expect(getCNSAttachmentForVolumeName(vm, vmVol1.Name)).ToNot(BeNil())
					attachment := getCNSAttachmentForVolumeName(vm, vmVol2.Name)
					Expect(attachment).ToNot(BeNil())
					assertAttachmentSpecFromVMVol(vm, vmVol2, attachment)

					By("Expected VM Status.Volumes", func() {
						Expect(vm.Status.Volumes).To(HaveLen(2))
						assertVMVolStatusFromAttachment(vmVol2, attachment, vm.Status.Volumes[1])
					})

					attachment.Status.Attached = true
					Expect(ctx.Client.Status().Update(ctx, attachment)).To(Succeed())
				})

				Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

				By("Second Volume is mark as attached", func() {
					Expect(vm.Status.Volumes).To(HaveLen(2))

					attachment := getCNSAttachmentForVolumeName(vm, vmVol2.Name)
					Expect(attachment).ToNot(BeNil())
					Expect(attachment.Status.Attached).To(BeTrue())
					assertVMVolStatusFromAttachment(vmVol2, attachment, vm.Status.Volumes[1])
				})
			})

			It("only allows one pending attachment at a time when attachment has an error", func() {
				Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

				By("Created first CnsNodeVmAttachment", func() {
					attachments := &cnsv1alpha1.CnsNodeVmAttachmentList{}
					Expect(ctx.Client.List(ctx, attachments, client.InNamespace(vm.Namespace))).To(Succeed())
					Expect(attachments.Items).To(HaveLen(1))

					attachment := getCNSAttachmentForVolumeName(vm, vmVol1.Name)
					Expect(attachment).ToNot(BeNil())
					assertAttachmentSpecFromVMVol(vm, vmVol1, attachment)

					By("Expected VM Status.Volumes", func() {
						Expect(vm.Status.Volumes).To(HaveLen(1))
						assertVMVolStatusFromAttachment(vmVol1, attachment, vm.Status.Volumes[0])
					})

					// Mark as failure and ensure the second volume isn't created.
					attachment.Status.Error = "failure"
					Expect(ctx.Client.Status().Update(ctx, attachment)).To(Succeed())
				})

				Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

				By("First Volume is marked with error", func() {
					Expect(vm.Status.Volumes).To(HaveLen(1))

					attachment := getCNSAttachmentForVolumeName(vm, vmVol1.Name)
					Expect(attachment).ToNot(BeNil())
					assertVMVolStatusFromAttachment(vmVol1, attachment, vm.Status.Volumes[0])
				})

				By("Does not create second CnsNodeVmAttachment", func() {
					attachments := &cnsv1alpha1.CnsNodeVmAttachmentList{}
					Expect(ctx.Client.List(ctx, attachments, client.InNamespace(vm.Namespace))).To(Succeed())
					Expect(attachments.Items).To(HaveLen(1))

					Expect(getCNSAttachmentForVolumeName(vm, vmVol1.Name)).ToNot(BeNil())
					Expect(getCNSAttachmentForVolumeName(vm, vmVol2.Name)).To(BeNil())
				})

				By("Simulate attach of first volume", func() {
					attachment := getCNSAttachmentForVolumeName(vm, vmVol1.Name)
					Expect(attachment).ToNot(BeNil())
					attachment.Status.Attached = true
					attachment.Status.Error = ""
					Expect(ctx.Client.Status().Update(ctx, attachment)).To(Succeed())
				})

				Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

				By("First Volume is marked as attached", func() {
					Expect(vm.Status.Volumes).To(HaveLen(2))

					attachment := getCNSAttachmentForVolumeName(vm, vmVol1.Name)
					Expect(attachment).ToNot(BeNil())
					Expect(attachment.Status.Attached).To(BeTrue())
					assertVMVolStatusFromAttachment(vmVol1, attachment, vm.Status.Volumes[0])
				})

				By("Created second CnsNodeVmAttachment", func() {
					attachments := &cnsv1alpha1.CnsNodeVmAttachmentList{}
					Expect(ctx.Client.List(ctx, attachments, client.InNamespace(vm.Namespace))).To(Succeed())
					Expect(attachments.Items).To(HaveLen(2))

					attachment := getCNSAttachmentForVolumeName(vm, vmVol2.Name)
					Expect(attachment).ToNot(BeNil())
					assertAttachmentSpecFromVMVol(vm, vmVol2, attachment)

					By("Expected VM Status.Volumes", func() {
						Expect(vm.Status.Volumes).To(HaveLen(2))
						assertVMVolStatusFromAttachment(vmVol2, attachment, vm.Status.Volumes[1])
					})
				})

				Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

				By("Expected VM Status.Volumes", func() {
					Expect(vm.Status.Volumes).To(HaveLen(2))

					attachment := getCNSAttachmentForVolumeName(vm, vmVol1.Name)
					Expect(attachment).ToNot(BeNil())
					assertVMVolStatusFromAttachment(vmVol1, attachment, vm.Status.Volumes[0])

					attachment = getCNSAttachmentForVolumeName(vm, vmVol2.Name)
					Expect(attachment).ToNot(BeNil())
					assertVMVolStatusFromAttachment(vmVol2, attachment, vm.Status.Volumes[1])
				})
			})
		})

		When("VM Spec.Volumes contains CNS volumes and need to get VM's hardware version", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, boundPVC1)

				vmVol = *vmVolumeWithPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol)
			})

			It("returns error when failed to get VM hardware version", func() {
				fakeVMProvider.Lock()
				fakeVMProvider.GetVirtualMachineHardwareVersionFn = func(_ context.Context, _ *vmopv1.VirtualMachine) (vimtypes.HardwareVersion, error) {
					return 0, errors.New("dummy-error")
				}
				fakeVMProvider.Unlock()

				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).To(HaveOccurred())

				attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)

				Expect(attachment).To(BeNil())
				Expect(vm.Status.Volumes).To(BeEmpty())
			})

			It("returns error when VM hardware version is smaller than minimal requirement", func() {
				fakeVMProvider.Lock()
				fakeVMProvider.GetVirtualMachineHardwareVersionFn = func(_ context.Context, _ *vmopv1.VirtualMachine) (vimtypes.HardwareVersion, error) {
					return vimtypes.VMX11, nil
				}
				fakeVMProvider.Unlock()

				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).To(HaveOccurred())

				attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)

				Expect(attachment).To(BeNil())
				Expect(vm.Status.Volumes).To(BeEmpty())
			})

			It("returns success when failed to parse VM hardware version", func() {
				fakeVMProvider.Lock()
				fakeVMProvider.GetVirtualMachineHardwareVersionFn = func(_ context.Context, _ *vmopv1.VirtualMachine) (vimtypes.HardwareVersion, error) {
					return 0, nil
				}
				fakeVMProvider.Unlock()

				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())

				attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)

				By("Created expected CnsNodeVmAttachment", func() {
					Expect(attachment).ToNot(BeNil())
					assertAttachmentSpecFromVMVol(vm, vmVol, attachment)
				})

				By("Expected VM Status.Volumes", func() {
					Expect(vm.Status.Volumes).To(HaveLen(1))
					assertVMVolStatusFromAttachment(vmVol, attachment, vm.Status.Volumes[0])
				})
			})
		})

		When("VM Spec.Volumes has CNS volume", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, boundPVC1)

				vmVol = *vmVolumeWithPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol)
			})

			It("returns success", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())

				attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)

				By("Created expected CnsNodeVmAttachment", func() {
					Expect(attachment).ToNot(BeNil())
					assertAttachmentSpecFromVMVol(vm, vmVol, attachment)
				})

				By("Expected VM Status.Volumes", func() {
					Expect(vm.Status.Volumes).To(HaveLen(1))
					assertVMVolStatusFromAttachment(vmVol, attachment, vm.Status.Volumes[0])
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

				vmVol = *vmVolumeWithPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol)
				vm.Status.Zone = zoneName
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
					Expect(err).To(MatchError("PVC with WFFC storage class support is not enabled"))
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

					By("Did not create CnsNodeVmAttachment", func() {
						Expect(getCNSAttachmentForVolumeName(vm, vmVol.Name)).To(BeNil())
						Expect(vm.Status.Volumes).To(BeEmpty())
					})
				})
			})

			When("PVC StorageClassName is unset", func() {
				BeforeEach(func() {
					wffcPVC.Spec.StorageClassName = nil
				})

				It("returns error", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("does not have StorageClassName set"))

					By("Did not create CnsNodeVmAttachment", func() {
						Expect(getCNSAttachmentForVolumeName(vm, vmVol.Name)).To(BeNil())
						Expect(vm.Status.Volumes).To(BeEmpty())
					})
				})
			})

			When("StorageClass does not exist", func() {
				BeforeEach(func() {
					wffcPVC.Spec.StorageClassName = ptr.To("bogus")
				})

				It("returns error", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("cannot get StorageClass for PVC"))

					By("Did not create CnsNodeVmAttachment", func() {
						Expect(getCNSAttachmentForVolumeName(vm, vmVol.Name)).To(BeNil())
						Expect(vm.Status.Volumes).To(BeEmpty())
					})
				})
			})

			When("VM does not have Zone assigned", func() {
				BeforeEach(func() {
					vm.Status.Zone = ""
				})

				It("waits without an error", func() {
					// The VM is reconciled again once its zone is set, so this
					// is an expected wait rather than an error to retry.
					Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

					By("Did not create CnsNodeVmAttachment", func() {
						Expect(getCNSAttachmentForVolumeName(vm, vmVol.Name)).To(BeNil())
						Expect(vm.Status.Volumes).To(BeEmpty())
					})
				})
			})

			Context("PVC StorageClass is host-local", func() {
				JustBeforeEach(func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.HostLocalStorage = true
					})

					// Host-local is detected from the storage policy's
					// StorageLocality SPBM capability, which the storagepolicy
					// controller surfaces on the StoragePolicy CR's status.
					// Created here rather than via initObjects because the
					// namespace comes from the context's config.
					policyID := storageClass.Parameters["storagePolicyID"]
					sp := &infrav1.StoragePolicy{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: pkgcfg.FromContext(ctx).PodNamespace,
							Name:      kubeutil.GetStoragePolicyObjectName(policyID),
						},
						Spec: infrav1.StoragePolicySpec{ID: policyID},
					}
					Expect(ctx.Client.Create(ctx, sp)).To(Succeed())
					sp.Status.HostLocal = new(true)
					Expect(ctx.Client.Status().Update(ctx, sp)).To(Succeed())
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
					It("waits without an error and does not set the selected node", func() {
						// The VM is reconciled again once its status names its
						// host, so this is not returned as an error.
						Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

						pvc := &corev1.PersistentVolumeClaim{}
						Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(wffcPVC), pvc)).To(Succeed())
						Expect(pvc.Annotations).ToNot(HaveKey(storagehelpers.AnnSelectedNode))
						Expect(getCNSAttachmentForVolumeName(vm, vmVol.Name)).To(BeNil())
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

			It("returns success", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())

				By("Adds node-is-zone and selected-node annotation to PVC", func() {
					pvc := &corev1.PersistentVolumeClaim{}
					Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(wffcPVC), pvc)).To(Succeed())
					Expect(pvc.Annotations).To(HaveKeyWithValue(constants.CNSSelectedNodeIsZoneAnnotationKey, "true"))
					Expect(pvc.Annotations).To(HaveKeyWithValue(storagehelpers.AnnSelectedNode, zoneName))
				})

				attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)

				By("Created expected CnsNodeVmAttachment", func() {
					Expect(attachment).ToNot(BeNil())
					assertAttachmentSpecFromVMVol(vm, vmVol, attachment)
				})

				By("Expected VM Status.Volumes", func() {
					Expect(vm.Status.Volumes).To(HaveLen(1))
					assertVMVolStatusFromAttachment(vmVol, attachment, vm.Status.Volumes[0])
				})
			})
		})

		When("VM Spec.Volumes has CNS volume with existing CnsNodeVmAttachment", func() {
			dummyErrMsg := "vmware foobar 42"

			BeforeEach(func() {
				vmVol = *vmVolumeWithPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol)

				attachment := cnsAttachmentForVMVolume(vm, vmVol)
				attachment.Status.Attached = true
				attachment.Status.AttachmentMetadata = map[string]string{
					cnsv1alpha1.AttributeFirstClassDiskUUID: dummyDiskUUID,
				}
				attachment.Status.Error = dummyErrMsg
				initObjects = append(initObjects, attachment)
			})

			It("returns success", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())

				By("Expected VM Status.Volumes", func() {
					Expect(vm.Status.Volumes).To(HaveLen(1))

					attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)
					Expect(attachment).ToNot(BeNil())
					assertVMVolStatusFromAttachment(vmVol, attachment, vm.Status.Volumes[0])
				})
			})
		})

		When("VM Spec.Volumes has CNS volume with an existing CnsNodeVmAttachment for a different VM", func() {

			When("CnsNodeVmAttachment has OwnerRef of different VM", func() {

				BeforeEach(func() {
					vmVol = *vmVolumeWithPVC1
					vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol)
					initObjects = append(initObjects, boundPVC1)

					attachment := cnsAttachmentForVMVolume(vm, vmVol)
					attachment.ObjectMeta.OwnerReferences[0].UID = "some-other-uuid"
					attachment.Spec.NodeUUID = "some-other-bios-uuid"
					attachment.Status.Attached = true
					attachment.Status.AttachmentMetadata = map[string]string{
						cnsv1alpha1.AttributeFirstClassDiskUUID: dummyDiskUUID,
					}
					initObjects = append(initObjects, attachment)
				})

				It("returns expected error", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring(" has a different controlling owner"))

					By("Expected VM Status.Volumes", func() {
						Expect(vm.Status.Volumes).To(BeEmpty())
					})

					By("attachment still exists", func() {
						Expect(getCNSAttachmentForVolumeName(vm, vmVol.Name)).ToNot(BeNil())
					})
				})
			})

			When("CnsNodeVmAttachment has OwnerRef of this VM but different NodeUUID", func() {

				BeforeEach(func() {
					vmVol = *vmVolumeWithPVC1
					vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol)
					initObjects = append(initObjects, boundPVC1)

					attachment := cnsAttachmentForVMVolume(vm, vmVol)
					attachment.Spec.NodeUUID = "some-old-bios-uuid"
					attachment.Status.Attached = true
					attachment.Status.AttachmentMetadata = map[string]string{
						cnsv1alpha1.AttributeFirstClassDiskUUID: dummyDiskUUID,
					}
					initObjects = append(initObjects, attachment)
				})

				It("returns expected error", func() {
					Expect(getCNSAttachmentForVolumeName(vm, vmVol.Name)).ToNot(BeNil())

					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("deleted stale CnsNodeVmAttachment"))

					By("old attachment was deleted", func() {
						attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)
						Expect(attachment).To(BeNil())
					})

					By("returns success on next reconcile", func() {
						err := reconciler.ReconcileNormal(volCtx)
						Expect(err).ToNot(HaveOccurred())

						By("Expected VM Status.Volumes", func() {
							Expect(vm.Status.Volumes).To(HaveLen(1))

							attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)
							Expect(attachment).ToNot(BeNil())
							assertVMVolStatusFromAttachment(vmVol, attachment, vm.Status.Volumes[0])
						})
					})
				})
			})

			When("CnsNodeVmAttachment has OwnerRef of this VM and NodeUUID matches BiosUUID only when case-folded", func() {

				BeforeEach(func() {
					vmVol = *vmVolumeWithPVC1
					vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol)
					initObjects = append(initObjects, boundPVC1)

					attachment := cnsAttachmentForVMVolume(vm, vmVol)
					attachment.Spec.NodeUUID = strings.ToUpper(vm.Status.BiosUUID)
					attachment.Status.Attached = true
					attachment.Status.AttachmentMetadata = map[string]string{
						cnsv1alpha1.AttributeFirstClassDiskUUID: dummyDiskUUID,
					}
					initObjects = append(initObjects, attachment)
				})

				It("is not treated as stale and is not deleted", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					By("Expected VM Status.Volumes", func() {
						Expect(vm.Status.Volumes).To(HaveLen(1))

						attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)
						Expect(attachment).ToNot(BeNil())
						Expect(attachment.Spec.NodeUUID).To(Equal(strings.ToUpper(vm.Status.BiosUUID)))
					})
				})
			})
		})

		When("VM Spec.Volumes has CNS volume with existing CnsNodeVmAttachment for a different PVC", func() {

			BeforeEach(func() {
				vmVol = *vmVolumeWithPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol)
				initObjects = append(initObjects, boundPVC1)

				attachment := cnsAttachmentForVMVolume(vm, vmVol)
				attachment.UID = "1d2b1552-8294-4a72-91c7-7cf52b2e0990"
				attachment.Status.Attached = true
				attachment.Status.AttachmentMetadata = map[string]string{
					cnsv1alpha1.AttributeFirstClassDiskUUID: dummyDiskUUID,
				}
				initObjects = append(initObjects, attachment)
			})

			It("returns success", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())

				By("Expected VM Status.Volumes", func() {
					attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)
					Expect(attachment).ToNot(BeNil())
					Expect(attachment.UID).ToNot(BeEmpty())
					Expect(attachment.Status.Attached).To(BeTrue())
					Expect(vm.Status.Volumes).To(HaveLen(1))
					assertVMVolStatusFromAttachment(vmVol, attachment, vm.Status.Volumes[0])
				})

				By("change volume claim name", func() {
					vmVol.PersistentVolumeClaim.ClaimName = "my-new-claim-name"
					vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{vmVol}

					newPVC := &corev1.PersistentVolumeClaim{
						ObjectMeta: metav1.ObjectMeta{
							Name:      vmVol.PersistentVolumeClaim.ClaimName,
							Namespace: vm.Namespace,
						},
					}
					Expect(ctx.Client.Create(ctx, newPVC)).To(Succeed())
					newPVC.Status.Phase = corev1.ClaimBound
					Expect(ctx.Client.Status().Update(ctx, newPVC)).To(Succeed())

					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())
				})

				By("new CnsNodeVmAttachment is created with new claim name", func() {
					attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)
					Expect(attachment).ToNot(BeNil())
					Expect(attachment.UID).To(BeEmpty())
					Expect(attachment.Status.Attached).To(BeFalse())
					Expect(attachment.Status.AttachmentMetadata).To(BeEmpty())
					assertAttachmentSpecFromVMVol(vm, vmVol, attachment)

					Expect(vm.Status.Volumes).To(HaveLen(1))
					assertVMVolStatusFromAttachment(vmVol, attachment, vm.Status.Volumes[0])
				})
			})
		})

		When("VM Spec.Volumes has CNS volume with a SOAP error", func() {
			awfulErrMsg := `failed to attach cns volume: \"88854b48-2b1c-43f8-8889-de4b5ca2cab5\" to node vm: \"VirtualMachine:vm-42
[VirtualCenterHost: vc.vmware.com, UUID: 42080725-d6b0-c045-b24e-29c4dadca6f2, Datacenter: Datacenter
[Datacenter: Datacenter:datacenter, VirtualCenterHost: vc.vmware.com]]\".
fault: \"(*vimtypes.LocalizedMethodFault)(0xc003d9b9a0)({\\n DynamicData: (vimtypes.DynamicData)
{\\n },\\n Fault: (*vimtypes.ResourceInUse)(0xc002e69080)({\\n VimFault: (vimtypes.VimFault)
{\\n MethodFault: (vimtypes.MethodFault) {\\n FaultCause: (*vimtypes.LocalizedMethodFault)(\u003cnil\u003e),\\n
FaultMessage: ([]vimtypes.LocalizableMessage) \u003cnil\u003e\\n }\\n },\\n Type: (string) \\\"\\\",\\n Name:
(string) (len=6) \\\"volume\\\"\\n }),\\n LocalizedMessage: (string) (len=32)
\\\"The resource 'volume' is in use.\\\"\\n})\\n\". opId: \"67d69c68\""
`

			BeforeEach(func() {
				vmVol = *vmVolumeWithPVC1
				vm.Spec.Volumes = append(vm.Spec.Volumes, vmVol)
				initObjects = append(initObjects, boundPVC1)

				attachment := cnsAttachmentForVMVolume(vm, vmVol)
				attachment.Status.Attached = true
				attachment.Status.AttachmentMetadata = map[string]string{
					cnsv1alpha1.AttributeFirstClassDiskUUID: dummyDiskUUID,
				}
				attachment.Status.Error = awfulErrMsg
				initObjects = append(initObjects, attachment)
			})

			It("returns success", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())

				By("Expected VM Status.Volumes with sanitized error", func() {
					Expect(vm.Status.Volumes).To(HaveLen(1))

					attachment := getCNSAttachmentForVolumeName(vm, vmVol.Name)
					Expect(attachment).ToNot(BeNil())
					attachment.Status.Error = "failed to attach cns volume"
					assertVMVolStatusFromAttachment(vmVol, attachment, vm.Status.Volumes[0])
				})
			})
		})

		When("VM has orphaned CNS volume in Status.Volumes", func() {
			var attachment *cnsv1alpha1.CnsNodeVmAttachment

			BeforeEach(func() {
				vmVol = *vmVolumeWithPVC1
				initObjects = append(initObjects, boundPVC1)
				vm.Status.Volumes = append(vm.Status.Volumes, vmopv1.VirtualMachineVolumeStatus{
					Name:     vmVol.Name,
					DiskUUID: dummyDiskUUID,
				})

				attachment = cnsAttachmentForVMVolume(vm, vmVol)
				attachment.Finalizers = append(attachment.Finalizers, "simulate-orphaned-volume")
				attachment.Status.Attached = true
				attachment.Status.Error = "slowness"
				attachment.Status.AttachmentMetadata = map[string]string{
					cnsv1alpha1.AttributeFirstClassDiskUUID: dummyDiskUUID,
				}
				initObjects = append(initObjects, attachment)
			})

			It("returns success", func() {
				err := reconciler.ReconcileNormal(volCtx)
				Expect(err).ToNot(HaveOccurred())
				Expect(vm.Spec.Volumes).To(BeEmpty())

				By("Orphaned CNS volume preserved in Status.Volumes", func() {
					Expect(vm.Status.Volumes).To(HaveLen(1))
					assertVMVolStatusFromAttachmentDetaching(vmVol, attachment, vm.Status.Volumes[0])
				})

				By("Orphaned CNS volume is still preserved in Status.Volumes after another reconcile", func() {
					Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

					Expect(vm.Status.Volumes).To(HaveLen(1))
					assertVMVolStatusFromAttachmentDetaching(vmVol, attachment, vm.Status.Volumes[0])
				})

				By("CNS attachment is finally deleted", func() {
					attachment1 := getCNSAttachmentForVolumeName(vm, vmVol.Name)
					Expect(attachment1).ToNot(BeNil())
					Expect(attachment1.DeletionTimestamp.IsZero()).To(BeFalse())
					attachment1.Finalizers = nil
					Expect(ctx.Client.Update(ctx, attachment1)).To(Succeed())

					Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())
					Expect(vm.Status.Volumes).To(BeEmpty())
					Expect(getCNSAttachmentForVolumeName(vm, vmVol.Name)).To(BeNil())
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
				vm.Status.PowerState = vmopv1.VirtualMachinePowerStateOn

				initObjects = append(initObjects, boundPVC1, boundPVC2)
			})

			// We sort by DiskUUID, but the CnsNodeVmAttachment haven't been "attached" yet,
			// so expect the Spec.Volumes order.
			When("CnsNodeVmAttachments do not have DiskUUID set", func() {
				It("returns success", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					attachment1 := getCNSAttachmentForVolumeName(vm, vmVol1.Name)
					Expect(attachment1).ToNot(BeNil())
					assertAttachmentSpecFromVMVol(vm, vmVol1, attachment1)

					attachment2 := getCNSAttachmentForVolumeName(vm, vmVol2.Name)
					Expect(attachment2).ToNot(BeNil())
					assertAttachmentSpecFromVMVol(vm, vmVol2, attachment2)

					By("VM Status.Volumes are stable-sorted by Spec.Volumes order", func() {
						Expect(vm.Status.Volumes).To(HaveLen(2))
						assertVMVolStatusFromAttachment(vmVol1, attachment1, vm.Status.Volumes[0])
						assertVMVolStatusFromAttachment(vmVol2, attachment2, vm.Status.Volumes[1])
					})
				})
			})

			When("CnsNodeVmAttachments have a mixed-case DiskUUID", func() {
				BeforeEach(func() {
					attachment1 := cnsAttachmentForVMVolume(vm, vmVol1)
					attachment1.Status.Attached = true
					attachment1.Status.AttachmentMetadata = map[string]string{
						cnsv1alpha1.AttributeFirstClassDiskUUID: "6000C298-DF15-fe89-ddcb-8ea33329595d",
					}

					initObjects = append(initObjects, attachment1)
				})

				It("stores the DiskUUID in the VM status in lower case", func() {
					Expect(reconciler.ReconcileNormal(volCtx)).To(Succeed())

					Expect(vm.Status.Volumes).To(HaveLen(2))
					Expect(vm.Status.Volumes).To(ContainElement(
						HaveField("DiskUUID", "6000c298-df15-fe89-ddcb-8ea33329595d")))
				})
			})

			When("CnsNodeVmAttachments have DiskUUID set", func() {
				dummyDiskUUID1 := "z"
				dummyDiskUUID2 := "a"

				BeforeEach(func() {
					attachment1 := cnsAttachmentForVMVolume(vm, vmVol1)
					attachment1.Status.Attached = true
					attachment1.Status.AttachmentMetadata = map[string]string{
						cnsv1alpha1.AttributeFirstClassDiskUUID: dummyDiskUUID1,
					}

					attachment2 := cnsAttachmentForVMVolume(vm, vmVol2)
					attachment2.Status.Attached = true
					attachment2.Status.AttachmentMetadata = map[string]string{
						cnsv1alpha1.AttributeFirstClassDiskUUID: dummyDiskUUID2,
					}

					initObjects = append(initObjects, attachment1, attachment2)
				})

				It("returns success", func() {
					err := reconciler.ReconcileNormal(volCtx)
					Expect(err).ToNot(HaveOccurred())

					attachment1 := getCNSAttachmentForVolumeName(vm, vmVol1.Name)
					Expect(attachment1).ToNot(BeNil())
					assertAttachmentSpecFromVMVol(vm, vmVol1, attachment1)

					attachment2 := getCNSAttachmentForVolumeName(vm, vmVol2.Name)
					Expect(attachment2).ToNot(BeNil())
					assertAttachmentSpecFromVMVol(vm, vmVol2, attachment2)

					By("VM Status.Volumes are sorted by DiskUUID", func() {
						Expect(vm.Status.Volumes).To(HaveLen(2))
						assertVMVolStatusFromAttachment(vmVol2, attachment2, vm.Status.Volumes[0])
						assertVMVolStatusFromAttachment(vmVol1, attachment1, vm.Status.Volumes[1])
					})
				})

				When("Collecting limit and usage information", func() {

					classicDisk1 := func() vmopv1.VirtualMachineVolumeStatus {
						return vmopv1.VirtualMachineVolumeStatus{
							Name:     "my-disk-0",
							Type:     vmopv1.VolumeTypeClassic,
							Limit:    ptr.To(resource.MustParse("10Gi")),
							Used:     ptr.To(resource.MustParse("9.1Gi")),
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

						Expect(vm.Status.Volumes).To(HaveLen(4))

						attachment1 := getCNSAttachmentForVolumeName(vm, vmVol1.Name)
						Expect(attachment1).ToNot(BeNil())
						assertAttachmentSpecFromVMVol(vm, vmVol1, attachment1)

						attachment2 := getCNSAttachmentForVolumeName(vm, vmVol2.Name)
						Expect(attachment2).ToNot(BeNil())
						assertAttachmentSpecFromVMVol(vm, vmVol2, attachment2)

						By("VM Status.Volumes are sorted by DiskUUID", func() {
							Expect(vm.Status.Volumes[0]).To(Equal(classicDisk1()))
							Expect(vm.Status.Volumes[1]).To(Equal(classicDisk2()))
							assertVMVolStatusFromAttachment(vmVol2, attachment2, vm.Status.Volumes[2])
							assertVMVolStatusFromAttachment(vmVol1, attachment1, vm.Status.Volumes[3])
						})
					}

					It("does not remove any existing classic disks", func() {
						assertBaselineVolStatus()
					})

					When("Existing status has usage info for a PVC", func() {

						assertPVCHasUsage := func() {

							GinkgoHelper()

							Expect(vm.Status.Volumes[3].Used).To(Equal(ptr.To(resource.MustParse("1Gi"))))
						}

						BeforeEach(func() {
							vm.Status.Volumes = append(vm.Status.Volumes,
								vmopv1.VirtualMachineVolumeStatus{
									Name: vmVol1.Name,
									Type: vmopv1.VolumeTypeManaged,
									Used: ptr.To(resource.MustParse("1Gi")),
								},
							)
						})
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

							When("The first PVC is an instance storage volume", func() {
								assertIPVCHasLimit := func() {

									GinkgoHelper()

									Expect(vm.Status.Volumes[3].Limit).To(Equal(ptr.To(resource.MustParse("15Gi"))))
									Expect(vm.Status.Volumes[3].Requested).To(Equal(ptr.To(resource.MustParse("15Gi"))))
								}

								BeforeEach(func() {
									vm.Spec.Volumes[0].PersistentVolumeClaim.InstanceVolumeClaim = &vmopv1.InstanceVolumeClaimVolumeSource{
										Size: resource.MustParse("15Gi"),
									}
								})
								It("should include the limit in the result", func() {
									assertBaselineVolStatus()
									assertPVCHasUsage()
									assertIPVCHasLimit()
								})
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

func cnsAttachmentForVMVolume(
	vm *vmopv1.VirtualMachine,
	vmVol vmopv1.VirtualMachineVolume) *cnsv1alpha1.CnsNodeVmAttachment {
	return &cnsv1alpha1.CnsNodeVmAttachment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      util.CNSAttachmentNameForVolume(vm.Name, vmVol.Name),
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
		Spec: cnsv1alpha1.CnsNodeVmAttachmentSpec{
			NodeUUID:   vm.Status.BiosUUID,
			VolumeName: vmVol.PersistentVolumeClaim.ClaimName,
		},
	}
}

func expectPVCsStatus(ctx *pkgctx.VolumeContext, testCtx *builder.UnitTestContextForController, selectedNodeSet, bound bool, pvcsCount int) {
	if selectedNodeSet {
		Expect(ctx.VM.Annotations).To(HaveKey(constants.InstanceStorageSelectedNodeAnnotationKey))
		Expect(ctx.VM.Annotations).To(HaveKey(constants.InstanceStorageSelectedNodeMOIDAnnotationKey))
	} else {
		Expect(ctx.VM.Annotations).ToNot(HaveKey(constants.InstanceStorageSelectedNodeAnnotationKey))
		Expect(ctx.VM.Annotations).ToNot(HaveKey(constants.InstanceStorageSelectedNodeMOIDAnnotationKey))
	}

	if bound {
		Expect(ctx.VM.Annotations).To(HaveKey(constants.InstanceStoragePVCsBoundAnnotationKey))
	} else {
		Expect(ctx.VM.Annotations).ToNot(HaveKey(constants.InstanceStoragePVCsBoundAnnotationKey))
	}

	pvcList, err := getInstanceStoragePVCs(ctx, testCtx)
	Expect(err).ToNot(HaveOccurred())
	Expect(pvcList).To(HaveLen(pvcsCount))
}

func adjustPVCCreationTimestamp(ctx *pkgctx.VolumeContext, testCtx *builder.UnitTestContextForController) {
	pvcList, err := getInstanceStoragePVCs(ctx, testCtx)
	Expect(err).ToNot(HaveOccurred())

	for _, pvc := range pvcList {
		pvc.CreationTimestamp = metav1.NewTime(time.Now().Add(-2 * pkgcfg.FromContext(ctx).InstanceStorage.PVPlacementFailedTTL))
		Expect(testCtx.Client.Update(ctx, &pvc)).To(Succeed())
	}
}

func getInstanceStoragePVCs(ctx *pkgctx.VolumeContext, testCtx *builder.UnitTestContextForController) ([]corev1.PersistentVolumeClaim, error) {
	var errs []error
	pvcList := make([]corev1.PersistentVolumeClaim, 0)

	volumes := vmopv1util.FilterInstanceStorageVolumes(ctx.VM)
	for _, vol := range volumes {
		objKey := client.ObjectKey{
			Namespace: ctx.VM.Namespace,
			Name:      vol.PersistentVolumeClaim.ClaimName,
		}
		pvc := &corev1.PersistentVolumeClaim{}
		if err := testCtx.Client.Get(ctx, objKey, pvc); client.IgnoreNotFound(err) != nil {
			errs = append(errs, err)
			continue
		}
		// The system returns empty object when no PVC resources exists in the system.
		// This check filters out unwanted objects that causes assertions fail.
		if !metav1.IsControlledBy(pvc, ctx.VM) {
			continue
		}
		pvcList = append(pvcList, *pvc)
	}

	return pvcList, apierrorsutil.NewAggregate(errs)
}

func patchInstanceStoragePVCs(ctx *pkgctx.VolumeContext, testCtx *builder.UnitTestContextForController, setStatusBound, setErrorAnnotation bool) {
	pvcList, err := getInstanceStoragePVCs(ctx, testCtx)
	Expect(err).ToNot(HaveOccurred())

	for _, pvc := range pvcList {
		if setStatusBound {
			pvc.Status.Phase = corev1.ClaimBound
			Expect(testCtx.Client.Status().Update(ctx, &pvc)).To(Succeed())
		}
		if setErrorAnnotation {
			if pvc.Annotations == nil {
				pvc.Annotations = make(map[string]string)
			}
			pvc.Annotations[constants.InstanceStoragePVPlacementErrorAnnotationKey] = constants.InstanceStorageNotEnoughResErr
		} else {
			delete(pvc.Annotations, constants.InstanceStoragePVPlacementErrorAnnotationKey)
		}
		Expect(testCtx.Client.Update(ctx, &pvc)).To(Succeed())
	}
}

func assertAttachmentSpecFromVMVol(
	vm *vmopv1.VirtualMachine,
	vmVol vmopv1.VirtualMachineVolume,
	attachment *cnsv1alpha1.CnsNodeVmAttachment) {

	GinkgoHelper()

	Expect(attachment.Spec.NodeUUID).To(Equal(vm.Status.BiosUUID))
	Expect(attachment.Spec.VolumeName).To(Equal(vmVol.PersistentVolumeClaim.ClaimName))

	ownerRefs := attachment.GetOwnerReferences()
	Expect(ownerRefs).To(HaveLen(1))
	ownerRef := ownerRefs[0]
	Expect(ownerRef.Name).To(Equal(vm.Name))
	Expect(ownerRef.Controller).ToNot(BeNil())
	Expect(*ownerRef.Controller).To(BeTrue())
}

func assertVMVolStatusFromAttachment(
	vmVol vmopv1.VirtualMachineVolume,
	attachment *cnsv1alpha1.CnsNodeVmAttachment,
	vmVolStatus vmopv1.VirtualMachineVolumeStatus) {

	GinkgoHelper()

	diskUUID := attachment.Status.AttachmentMetadata[cnsv1alpha1.AttributeFirstClassDiskUUID]

	Expect(vmVolStatus.Name).To(Equal(vmVol.Name))
	Expect(vmVolStatus.Attached).To(Equal(attachment.Status.Attached))
	Expect(vmVolStatus.DiskUUID).To(Equal(diskUUID))
	Expect(vmVolStatus.Error).To(Equal(attachment.Status.Error))
}

func assertVMVolStatusFromAttachmentDetaching(
	vmVol vmopv1.VirtualMachineVolume,
	attachment *cnsv1alpha1.CnsNodeVmAttachment,
	vmVolStatus vmopv1.VirtualMachineVolumeStatus) {

	GinkgoHelper()

	diskUUID := attachment.Status.AttachmentMetadata[cnsv1alpha1.AttributeFirstClassDiskUUID]

	Expect(vmVolStatus.Name).To(Equal(vmVol.Name + ":detaching"))
	Expect(vmVolStatus.Attached).To(Equal(attachment.Status.Attached))
	Expect(vmVolStatus.DiskUUID).To(Equal(diskUUID))
	Expect(vmVolStatus.Error).To(Equal(attachment.Status.Error))
}
