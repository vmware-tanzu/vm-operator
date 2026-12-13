// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachinepublishrequest_test

import (
	"context"
	"errors"
	"fmt"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/google/uuid"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vapi/library"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	imgregv1a1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha1"
	imgregv1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha2"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachinepublishrequest"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	providerfake "github.com/vmware-tanzu/vm-operator/pkg/providers/fake"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

const finalizerName = "vmoperator.vmware.com/virtualmachinepublishrequest"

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
	var (
		initObjects []client.Object
		ctx         *builder.UnitTestContextForController

		reconciler     *virtualmachinepublishrequest.Reconciler
		fakeVMProvider *providerfake.VMProvider

		vm       *vmopv1.VirtualMachine
		vmpub    *vmopv1.VirtualMachinePublishRequest
		cl       *imgregv1a1.ContentLibrary
		vmpubCtx *pkgctx.VirtualMachinePublishRequestContext
	)

	BeforeEach(func() {
		vm = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "dummy-vm",
				Namespace: "dummy-ns",
			},
			Status: vmopv1.VirtualMachineStatus{
				UniqueID: "dummy-id",
			},
		}

		vmpub = builder.DummyVirtualMachinePublishRequest("dummy-vmpub", vm.Namespace, vm.Name, "dummy-item", "dummy-cl")
		cl = builder.DummyContentLibrary("dummy-cl", vm.Namespace, "dummy-id")
	})

	JustBeforeEach(func() {
		ctx = suite.NewUnitTestContextForController(initObjects...)
		reconciler = virtualmachinepublishrequest.NewReconciler(
			ctx,
			ctx.Client,
			ctx.Client,
			ctx.Recorder,
			ctx.VMProvider,
		)
		fakeVMProvider = ctx.VMProvider.(*providerfake.VMProvider)
		fakeVMProvider.Reset()

		vmpubCtx = &pkgctx.VirtualMachinePublishRequestContext{
			Context:          ctx,
			Logger:           ctx.Logger.WithName(vmpub.Name),
			VMPublishRequest: vmpub,
			VM:               vm,
			ContentLibrary:   cl,
		}
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
		initObjects = nil
		reconciler = nil
	})

	Context("ReconcileNormal", func() {
		BeforeEach(func() {
			initObjects = append(initObjects, cl, vm, vmpub)
		})

		When("object does not have finalizer set", func() {
			BeforeEach(func() {
				vmpub.Finalizers = nil
			})

			It("will set finalizer", func() {
				_, err := reconciler.ReconcileNormal(vmpubCtx)
				Expect(err).NotTo(HaveOccurred())
				Expect(vmpubCtx.VMPublishRequest.GetFinalizers()).To(ContainElement(finalizerName))
			})
		})

		It("will have finalizer set upon successful reconciliation and can be called multiple times", func() {
			_, err := reconciler.ReconcileNormal(vmpubCtx)
			Expect(err).NotTo(HaveOccurred())
			Expect(vmpubCtx.VMPublishRequest.GetFinalizers()).To(ContainElement(finalizerName))

			differentVMpubCtx := &pkgctx.VirtualMachinePublishRequestContext{
				Context:          ctx,
				Logger:           ctx.Logger.WithName(vmpub.Name),
				VMPublishRequest: vmpub,
				VM:               vm,
				ContentLibrary:   cl,
			}

			_, err = reconciler.ReconcileNormal(differentVMpubCtx)
			Expect(err).NotTo(HaveOccurred())
			Expect(vmpubCtx.VMPublishRequest.GetFinalizers()).To(ContainElement(finalizerName))
		})

		When("Complete condition is true but Status.Ready is false", func() {
			BeforeEach(func() {
				conditions.MarkTrue(vmpub, vmopv1.VirtualMachinePublishRequestConditionComplete)
				vmpub.Status.Ready = false

				// If the short-circuit incorrectly triggered on condition status alone,
				// a zero TTL would cause immediate deletion of the resource.
				ttl := int64(0)
				vmpub.Spec.TTLSecondsAfterFinished = &ttl
			})

			It("does not short-circuit into resource cleanup and continues reconciling", func() {
				_, err := reconciler.ReconcileNormal(vmpubCtx)
				Expect(err).NotTo(HaveOccurred())

				// Should NOT have been deleted since Status.Ready was never persisted as true.
				newVMPub := &vmopv1.VirtualMachinePublishRequest{}
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(vmpub), newVMPub)).To(Succeed())
				Expect(newVMPub.DeletionTimestamp.IsZero()).To(BeTrue())

				// Reconciliation continued normally instead of short-circuiting.
				Eventually(func() bool {
					return fakeVMProvider.IsPublishVMCalled()
				}).Should(BeTrue())
			})
		})

		When("VMPubRequest update failed", func() {
			JustBeforeEach(func() {
				// mock update failure
				obj := vmpub.DeepCopy()
				obj.Annotations = map[string]string{"dummy": "dummy"}
				Expect(ctx.Client.Status().Update(ctx, obj)).To(Succeed())
			})
			// This is relying on incorrect behavior in controller-runtime's fake client
			// which has been fixed by: https://github.com/kubernetes-sigs/controller-runtime/pull/2259
			// where a Status would change the entire object and the next Update will
			// fail due to conflict.  Comment out the test while we figure out a way to
			// mimic Update failure.
			XIt("Should not publish VM", func() {
				_, err := reconciler.ReconcileNormal(vmpubCtx)
				Expect(err).To(HaveOccurred())

				// vmpub result should be empty because it never starts.
				Consistently(func() vimtypes.TaskInfoState {
					return fakeVMProvider.GetVMPublishRequestResult(vmpub)
				}).Should(BeEmpty())
			})
		})

		When("Source VM isn't valid", func() {
			BeforeEach(func() {
				initObjects = []client.Object{cl, vmpub}
			})

			JustBeforeEach(func() {
				vmpubCtx.VM = nil
			})

			It("returns error if source VM doesn't exist", func() {
				_, err := reconciler.ReconcileNormal(vmpubCtx)
				Expect(err).To(HaveOccurred())

				// Update SourceValid condition.
				Expect(conditions.IsTrue(vmpub,
					vmopv1.VirtualMachinePublishRequestConditionSourceValid)).To(BeFalse())
			})

			DescribeTable("Source VM's image",
				func(imageType string, createImage, expectRefused bool) {
					if createImage {
						cvmi := &vmopv1.ClusterVirtualMachineImage{
							ObjectMeta: metav1.ObjectMeta{Name: "dummy-image"},
						}
						Expect(ctx.Client.Create(ctx, cvmi)).To(Succeed())
						cvmi.Status.Type = imageType
						Expect(ctx.Client.Status().Update(ctx, cvmi)).To(Succeed())
					}

					// The target library does not exist, so an accepted source
					// VM still fails, but on the target.
					vm.Spec.Image = &vmopv1.VirtualMachineImageRef{
						Kind: "ClusterVirtualMachineImage",
						Name: "dummy-image",
					}
					vmpubCtx.VM = vm

					_, err := reconciler.ReconcileNormal(vmpubCtx)

					c := conditions.Get(vmpub, vmopv1.VirtualMachinePublishRequestConditionSourceValid)
					Expect(c).ToNot(BeNil())
					if expectRefused {
						Expect(err).To(MatchError(reconcile.TerminalError(nil)))
						Expect(c.Status).To(Equal(metav1.ConditionFalse))
						Expect(c.Reason).To(Equal(vmopv1.SourceVirtualMachineDirectBootReason))
						Expect(c.Message).To(ContainSubstring("direct boot VM"))
					} else {
						Expect(c.Status).To(Equal(metav1.ConditionTrue))
					}
				},
				Entry("refuses a VM from a blob image", "BLOB", true, true),
				Entry("accepts a VM from an OVF image", "OVF", true, false),
				Entry("accepts a VM whose image no longer exists", "", false, false),
			)

			When("Source VM has empty uniqueID", func() {
				BeforeEach(func() {
					vm.Status.UniqueID = ""
					initObjects = append(initObjects, vm)
				})

				JustBeforeEach(func() {
					vmpubCtx.VM = vm
				})

				It("should return error and retry", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).To(HaveOccurred())

					// Update SourceValid condition.
					Expect(conditions.IsTrue(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionSourceValid)).To(BeFalse())
				})
			})
		})

		When("Target isn't valid", func() {
			BeforeEach(func() {
				initObjects = []client.Object{vm, vmpub}
			})

			It("returns error to retry if content library doesn't exist", func() {
				_, err := reconciler.ReconcileNormal(vmpubCtx)
				Expect(err).To(HaveOccurred())

				// Update TargetValid condition.
				Expect(conditions.IsTrue(vmpub,
					vmopv1.VirtualMachinePublishRequestConditionTargetValid)).To(BeFalse())
			})

			It("returns error if content library is not writable", func() {
				cl.Spec.Writable = false
				Expect(ctx.Client.Create(ctx, cl)).To(Succeed())

				_, err := reconciler.ReconcileNormal(vmpubCtx)
				Expect(err).To(HaveOccurred())

				// Update TargetValid condition.
				Expect(conditions.IsTrue(vmpub,
					vmopv1.VirtualMachinePublishRequestConditionTargetValid)).To(BeFalse())
			})

			It("returns error if content library is not ready", func() {
				cl.Status.Conditions = []imgregv1a1.Condition{
					{
						Type:   imgregv1a1.ReadyCondition,
						Status: corev1.ConditionFalse,
					},
				}
				Expect(ctx.Client.Create(ctx, cl)).To(Succeed())

				_, err := reconciler.ReconcileNormal(vmpubCtx)
				Expect(err).To(HaveOccurred())

				// Update TargetValid condition.
				Expect(conditions.IsTrue(vmpub,
					vmopv1.VirtualMachinePublishRequestConditionTargetValid)).To(BeFalse())
			})

			When("item with same name already exists in the content library", func() {
				JustBeforeEach(func() {
					Expect(ctx.Client.Create(ctx, cl)).To(Succeed())
					fakeVMProvider.GetItemFromLibraryByNameFn = func(ctx context.Context,
						contentLibrary, itemName string) (*library.Item, error) {
						return &library.Item{ID: "dummy-id"}, nil
					}
				})

				It("doesn't return error to skip requeue", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).NotTo(HaveOccurred())

					// Update TargetValid condition.
					Expect(conditions.IsTrue(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionTargetValid)).To(BeFalse())
				})
			})

			When("item with same name already exists in inventory", func() {
				JustBeforeEach(func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.InventoryContentLibrary = true
					})
					clv1a2 := builder.DummyContentLibraryV1A2("dummy-cl", vm.Namespace, "dummy-id")
					Expect(ctx.Client.Create(ctx, clv1a2)).To(Succeed())
					Expect(ctx.Client.Create(ctx, cl)).To(Succeed())

					fakeVMProvider.GetItemFromInventoryByNameFn = func(ctx context.Context,
						contentLibrary, itemName string) (object.Reference, error) {
						return &object.VirtualMachine{}, nil
					}
				})

				It("doesn't return error to skip requeue", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).NotTo(HaveOccurred())

					// Update TargetValid condition.
					Expect(conditions.IsFalse(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionTargetValid)).To(BeTrue())
				})
			})
		})

		When("target is subject to quota validation", func() {
			var (
				files, diskFiles, configFiles []vimtypes.VirtualMachineFileLayoutExFileInfo
				expectedCapacityValue         *resource.Quantity
			)

			BeforeEach(func() {
				clv1a2 := builder.DummyContentLibraryV1A2("dummy-cl", vm.Namespace, "dummy-id")
				clv1a2.Labels = map[string]string{
					pkgconst.AsyncQuotaPerformCheckAnnotationKey: "true",
				}
				initObjects = append(initObjects, clv1a2)

				files = []vimtypes.VirtualMachineFileLayoutExFileInfo{
					{
						Key:        int32(2),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/common-photon-vm-l1bn.vmsd",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeSnapshotList),
						Size:       int64(707),
						UniqueSize: int64(707),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(16),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/common-photon-vm-l1bn-Snapshot6.vmem",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeSnapshotMemory),
						Size:       int64(4294967296),
						UniqueSize: int64(4294967296),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(17),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/common-photon-vm-l1bn-Snapshot6.vmsn",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeSnapshotData),
						Size:       int64(7736308),
						UniqueSize: int64(7736308),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(7),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/common-photon-vm-l1bn-b811bf60.vswp",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeSwap),
						Size:       int64(4294967296),
						UniqueSize: int64(4294967296),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(8),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/vmx-common-photon-vm-l1b-ef380a048d163f9f18f90ba77eaf46a6e209f6092176f51309ee7177a5358b15-2.vswp",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeSwap),
						Size:       int64(85983232),
						UniqueSize: int64(85983232),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(9),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/vmware-1.log",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeLog),
						Size:       int64(515080),
						UniqueSize: int64(515080),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(10),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/vmware.log",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeLog),
						Size:       int64(257172),
						UniqueSize: int64(257172),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(11),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/common-photon-vm-l1bn-aux.xml",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeSnapshotManifestList),
						Size:       int64(14),
						UniqueSize: int64(14),
						Accessible: ptr.To(true),
					},
				}

				configFiles = []vimtypes.VirtualMachineFileLayoutExFileInfo{
					{
						Key:        int32(0),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/common-photon-vm-l1bn.vmx",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeConfig),
						Size:       int64(6678),
						UniqueSize: int64(6678),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(1),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/common-photon-vm-l1bn.nvram",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeNvram),
						Size:       int64(270840),
						UniqueSize: int64(270840),
						Accessible: ptr.To(true),
					},
				}

				diskFiles = []vimtypes.VirtualMachineFileLayoutExFileInfo{
					{
						Key:        int32(3),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/common-photon-vm-l1bn_3.vmdk",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeDiskDescriptor),
						Size:       int64(976),
						UniqueSize: int64(500), // To simulate a scenario where blocks are deduplicated on the storage layer.
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(4),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/common-photon-vm-l1bn_3-flat.vmdk",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeDiskExtent),
						Size:       int64(930086912),
						UniqueSize: int64(930086912),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(12),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/common-photon-vm-l1bn_3-000001.vmdk",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeDiskDescriptor),
						Size:       int64(448),
						UniqueSize: int64(448),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(13),
						Name:       "[sharedVmfs-0] 1e276b88-65a8-4351-a400-3c42ffaec9d8/common-photon-vm-l1bn_3-000001-sesparse.vmdk",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeDiskExtent),
						Size:       int64(24117248),
						UniqueSize: int64(24117248),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(5),
						Name:       "[sharedVmfs-0] fcd/06e101194d1f4dd4a58473d5bbf464da.vmdk",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeDiskDescriptor),
						Size:       int64(895),
						UniqueSize: int64(895),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(6),
						Name:       "[sharedVmfs-0] fcd/06e101194d1f4dd4a58473d5bbf464da-flat.vmdk",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeDiskExtent),
						Size:       int64(0),
						UniqueSize: int64(0),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(14),
						Name:       "[sharedVmfs-0] fcd/06e101194d1f4dd4a58473d5bbf464da-000001.vmdk",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeDiskDescriptor),
						Size:       int64(475),
						UniqueSize: int64(475),
						Accessible: ptr.To(true),
					},
					{
						Key:        int32(15),
						Name:       "[sharedVmfs-0] fcd/06e101194d1f4dd4a58473d5bbf464da-000001-sesparse.vmdk",
						Type:       string(vimtypes.VirtualMachineFileLayoutExFileTypeDiskExtent),
						Size:       int64(1048576),
						UniqueSize: int64(1048576),
						Accessible: ptr.To(true),
					},
				}
			})
			JustBeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.InventoryContentLibrary = true
				})

				files = append(files, diskFiles...)
				files = append(files, configFiles...)

				expected := int64(0)
				for _, f := range diskFiles {
					expected += f.Size
				}

				for _, f := range configFiles {
					expected += f.Size
				}

				expectedCapacityValue = resource.NewQuantity(expected, resource.BinarySI)
			})
			When("validation has not been initiated", func() {
				When("there is an error getting VM files", func() {
					JustBeforeEach(func() {
						fakeVMProvider.GetVirtualMachineFilesFn = func(ctx context.Context,
							vm *vmopv1.VirtualMachine) ([]vimtypes.VirtualMachineFileLayoutExFileInfo, error) {

							return nil, errors.New("fake error")
						}
					})
					It("should leave the request untouched and return an error", func() {
						_, err := reconciler.ReconcileNormal(vmpubCtx)
						Expect(err).To(HaveOccurred())
						Expect(vmpub.Annotations).To(BeEmpty())
					})
				})

				When("no files are returned", func() {
					JustBeforeEach(func() {
						fakeVMProvider.GetVirtualMachineFilesFn = func(ctx context.Context,
							vm *vmopv1.VirtualMachine) ([]vimtypes.VirtualMachineFileLayoutExFileInfo, error) {

							return nil, nil
						}
					})
					It("should leave the request untouched and return an error", func() {
						_, err := reconciler.ReconcileNormal(vmpubCtx)
						Expect(err).To(HaveOccurred())
						Expect(vmpub.Annotations).To(BeEmpty())
					})
				})

				When("there is no error getting VM files", func() {
					JustBeforeEach(func() {
						fakeVMProvider.GetVirtualMachineFilesFn = func(ctx context.Context,
							vm *vmopv1.VirtualMachine) ([]vimtypes.VirtualMachineFileLayoutExFileInfo, error) {

							return files, nil
						}
					})
					It("should apply the correct annotations and not return an error", func() {
						_, err := reconciler.ReconcileNormal(vmpubCtx)
						Expect(err).NotTo(HaveOccurred())
						Expect(vmpub.Annotations).NotTo(BeEmpty())

						Expect(vmpub.Annotations).To(HaveKeyWithValue(
							pkgconst.AsyncQuotaPerformCheckAnnotationKey, "true"))
						Expect(vmpub.Annotations).To(HaveKeyWithValue(
							pkgconst.AsyncQuotaCheckRequestedCapacityAnnotationKey, expectedCapacityValue.String()))
					})
				})
			})

			When("validation has been initiated, but has yet to complete", func() {
				BeforeEach(func() {
					vmpub.Annotations = map[string]string{
						pkgconst.AsyncQuotaPerformCheckAnnotationKey:           "true",
						pkgconst.AsyncQuotaCheckRequestedCapacityAnnotationKey: expectedCapacityValue.String(),
					}
				})

				It("should leave the request untouched and not return an error", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).NotTo(HaveOccurred())
					Expect(vmpub.Annotations).NotTo(BeEmpty())

					Expect(vmpub.Annotations).To(HaveKeyWithValue(
						pkgconst.AsyncQuotaPerformCheckAnnotationKey, "true"))
					Expect(vmpub.Annotations).To(HaveKeyWithValue(
						pkgconst.AsyncQuotaCheckRequestedCapacityAnnotationKey, expectedCapacityValue.String()))
				})
			})

			When("validation has completed with a failed status", func() {
				BeforeEach(func() {
					vmpub.Annotations = map[string]string{
						pkgconst.AsyncQuotaPerformCheckAnnotationKey: "true",
						pkgconst.AsyncQuotaCheckStatusAnnotationKey:  "Failed",
						pkgconst.AsyncQuotaCheckMessageAnnotationKey: "Requested capacity exceeds project foo quota limit.",
					}
				})

				It("should mark the target as invalid and complete with a fatal reason", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).To(HaveOccurred())
					Expect(conditions.IsFalse(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionTargetValid)).To(BeTrue())
					Expect(conditions.IsFalse(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionComplete)).To(BeTrue())
					Expect(conditions.GetReason(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionComplete)).To(Equal(vmopv1.FatalReason))
				})
			})

			When("validation has completed with a unexpected status", func() {
				BeforeEach(func() {
					vmpub.Annotations = map[string]string{
						pkgconst.AsyncQuotaPerformCheckAnnotationKey: "true",
						pkgconst.AsyncQuotaCheckStatusAnnotationKey:  "Unknown",
						pkgconst.AsyncQuotaCheckMessageAnnotationKey: "yada yada yada",
					}
				})

				It("should mark the target as invalid and complete with a fatal reason", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).To(HaveOccurred())
					Expect(conditions.IsFalse(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionTargetValid)).To(BeTrue())
					Expect(conditions.IsFalse(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionComplete)).To(BeTrue())
					Expect(conditions.GetReason(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionComplete)).To(Equal(vmopv1.FatalReason))
				})
			})

			When("validation has completed successfully", func() {
				BeforeEach(func() {
					vmpub.Annotations = map[string]string{
						pkgconst.AsyncQuotaPerformCheckAnnotationKey: "true",
					}
				})

				It("should not return an error to allow continued processing", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).NotTo(HaveOccurred())
				})
			})
		})

		When("source VM is encrypted", func() {
			const oneGiBInBytes = 1 /* B */ * 1024 /* KiB */ * 1024 /* MiB */ * 1024 /* GiB */

			var clv1a2 *imgregv1.ContentLibrary
			BeforeEach(func() {
				clv1a2 = builder.DummyContentLibraryV1A2("dummy-cl", vm.Namespace, "dummy-id")
				initObjects = append(initObjects, clv1a2)

				vm.Status.Crypto = &vmopv1.VirtualMachineCryptoStatus{
					Encrypted: []vmopv1.VirtualMachineEncryptionType{vmopv1.VirtualMachineEncryptionTypeDisks},
				}
				vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
					{
						Name:     "my-disk-100",
						DiskUUID: "100",
						Type:     vmopv1.VolumeTypeClassic,
						Crypto: &vmopv1.VirtualMachineVolumeCryptoStatus{
							ProviderID: "my-provider-id",
							KeyID:      "my-key-id",
						},
						Attached:  true,
						Limit:     kubeutil.BytesToResource(10 * oneGiBInBytes),
						Requested: kubeutil.BytesToResource(10 * oneGiBInBytes),
						Used:      kubeutil.BytesToResource(500 + (1 * oneGiBInBytes)),
					},
					{
						Name:     "my-disk-101",
						DiskUUID: "100",
						Type:     vmopv1.VolumeTypeClassic,
						Crypto: &vmopv1.VirtualMachineVolumeCryptoStatus{
							ProviderID: "my-provider-id",
							KeyID:      "my-key-id",
						},
						Attached:  true,
						Limit:     kubeutil.BytesToResource(10 * oneGiBInBytes),
						Requested: kubeutil.BytesToResource(10 * oneGiBInBytes),
						Used:      kubeutil.BytesToResource(500 + (1 * oneGiBInBytes)),
					},
				}
			})

			JustBeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.InventoryContentLibrary = true
				})
			})

			When("source VM has only encrypted disks", func() {
				It("should not return an error", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).NotTo(HaveOccurred())
				})
			})

			When("source VM has encrypted and unencrypted disks", func() {
				BeforeEach(func() {
					vm.Status.Volumes = append(vm.Status.Volumes, vmopv1.VirtualMachineVolumeStatus{
						Name:      "my-disk-102",
						DiskUUID:  "100",
						Type:      vmopv1.VolumeTypeClassic,
						Attached:  true,
						Limit:     kubeutil.BytesToResource(10 * oneGiBInBytes),
						Requested: kubeutil.BytesToResource(10 * oneGiBInBytes),
						Used:      kubeutil.BytesToResource(500 + (1 * oneGiBInBytes)),
					})
				})

				It("should return an error", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).To(HaveOccurred())

					Expect(conditions.IsFalse(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionSourceValid)).To(BeTrue())
					Expect(conditions.GetReason(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionSourceValid)).To(Equal(
						vmopv1.SourceVirtualMachineUnsupportedEncryptionReason))
				})
			})

			When("target content library's storage class is empty", func() {
				It("should not return an error", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).NotTo(HaveOccurred())
				})
			})

			When("target content library's storage class doesn't exist", func() {
				BeforeEach(func() {
					clv1a2.Spec.StorageClass = builder.DummyStorageClassName
				})

				It("should return an error", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(ContainSubstring("failed to get storageClass")))
				})
			})

			When("target content library's storage class does not support encryption", func() {
				BeforeEach(func() {
					sc := builder.DummyStorageClass()
					clv1a2.Spec.StorageClass = builder.DummyStorageClassName

					initObjects = append(initObjects, sc)
				})

				It("should return an error", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).To(HaveOccurred())

					Expect(conditions.IsFalse(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionTargetValid)).To(BeTrue())
					Expect(conditions.GetReason(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionTargetValid)).To(Equal(
						vmopv1.TargetContentLibraryIncompatibleStorageClassReason))
				})
			})
		})

		When("Source and target are both valid", func() {
			When("Publish VM succeeds", func() {
				It("requeue and sets VM Publish request status to Success", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).ToNot(HaveOccurred())

					// Eventually vmpub result should be updated to success.
					Eventually(func() bool {
						return fakeVMProvider.IsPublishVMCalled()
					}).Should(BeTrue())

					Eventually(func() vimtypes.TaskInfoState {
						return fakeVMProvider.GetVMPublishRequestResult(vmpub)
					}).Should(Equal(vimtypes.TaskInfoStateSuccess))

					By("Should set sourceRef/targetRef")
					Expect(vmpub.Status.SourceRef.Name).To(Equal(vm.Name))
					Expect(vmpub.Status.TargetRef.Item.Name).To(Equal("dummy-item"))
					Expect(vmpub.Status.TargetRef.Location).To(Equal(vmpub.Spec.Target.Location))
				})

				When("publishing to inventory", func() {
					JustBeforeEach(func() {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.InventoryContentLibrary = true
						})
						clv1a2 := builder.DummyContentLibraryV1A2("dummy-cl", vm.Namespace, "dummy-id")
						Expect(ctx.Client.Create(ctx, clv1a2)).To(Succeed())
					})
					It("requeue and sets VM Publish request status to Success", func() {
						_, err := reconciler.ReconcileNormal(vmpubCtx)
						Expect(err).ToNot(HaveOccurred())

						// Eventually vmpub result should be updated to success.
						Eventually(func() bool {
							return fakeVMProvider.IsPublishVMCalled()
						}).Should(BeTrue())

						Eventually(func() vimtypes.TaskInfoState {
							return fakeVMProvider.GetVMPublishRequestResult(vmpub)
						}).Should(Equal(vimtypes.TaskInfoStateSuccess))

						By("Should set sourceRef/targetRef")
						Expect(vmpub.Status.SourceRef.Name).To(Equal(vm.Name))
						Expect(vmpub.Status.TargetRef.Item.Name).To(Equal("dummy-item"))
						Expect(vmpub.Status.TargetRef.Location).To(Equal(vmpub.Spec.Target.Location))
					})
				})

				When(".spec.source.name is empty", func() {
					BeforeEach(func() {
						vm.Name = vmpub.Name
						vmpub.Spec.Source.Name = ""
					})

					It("requeue and sets VM Publish request status to Success", func() {
						_, err := reconciler.ReconcileNormal(vmpubCtx)
						Expect(err).ToNot(HaveOccurred())

						// Eventually vmpub result should be updated to success.
						Eventually(func() bool {
							return fakeVMProvider.IsPublishVMCalled()
						}).Should(BeTrue())

						By("Should set sourceRef/targetRef")
						Expect(vmpub.Status.SourceRef.Name).To(Equal(vm.Name))
						Expect(vmpub.Status.TargetRef.Item.Name).To(Equal("dummy-item"))
						Expect(vmpub.Status.TargetRef.Location).To(Equal(vmpub.Spec.Target.Location))
					})
				})

				When(".spec.target.item.name is empty", func() {
					BeforeEach(func() {
						vmpub.Spec.Target.Item.Name = ""
					})

					It("requeue and sets VM Publish request status to Success", func() {
						_, err := reconciler.ReconcileNormal(vmpubCtx)
						Expect(err).ToNot(HaveOccurred())

						// Eventually vmpub result should be updated to success.
						Eventually(func() bool {
							return fakeVMProvider.IsPublishVMCalled()
						}).Should(BeTrue())

						Eventually(func() vimtypes.TaskInfoState {
							return fakeVMProvider.GetVMPublishRequestResult(vmpub)
						}).Should(Equal(vimtypes.TaskInfoStateSuccess))

						By("Should set sourceRef/targetRef")
						Expect(vmpub.Status.SourceRef.Name).To(Equal(vm.Name))
						Expect(vmpub.Status.TargetRef.Item.Name).To(Equal("dummy-vm-image"))
						Expect(vmpub.Status.TargetRef.Location).To(Equal(vmpub.Spec.Target.Location))
					})
				})
			})

			When("Publish VM fails", func() {
				JustBeforeEach(func() {
					fakeVMProvider.PublishVirtualMachineFn = func(ctx context.Context, vm *vmopv1.VirtualMachine,
						vmPub *vmopv1.VirtualMachinePublishRequest, cl *imgregv1a1.ContentLibrary, actID string) (string, error) {
						fakeVMProvider.AddToVMPublishMap(actID, vimtypes.TaskInfoStateError)
						return "", fmt.Errorf("dummy error")
					}
				})

				It("returns success but sets VM Publish status to error", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).NotTo(HaveOccurred())

					// Eventually vmpub result should be updated to error.
					Eventually(func() bool {
						return fakeVMProvider.IsPublishVMCalled()
					}).Should(BeTrue())

					Eventually(func() vimtypes.TaskInfoState {
						return fakeVMProvider.GetVMPublishRequestResult(vmpub)
					}).Should(Equal(vimtypes.TaskInfoStateError))

					By("Should set sourceRef/targetRef")
					Expect(vmpub.Status.SourceRef.Name).To(Equal(vm.Name))
					Expect(vmpub.Status.TargetRef.Item.Name).To(Equal(vmpub.Spec.Target.Item.Name))
					Expect(vmpub.Status.TargetRef.Location).To(Equal(vmpub.Spec.Target.Location))
				})
			})
		})

		Context("A previous publish request has been sent", func() {
			BeforeEach(func() {
				vmpub.Status.Attempts = 1
				lastAttemptTime := time.Now().Add(-time.Minute)
				vmpub.Status.LastAttemptTime = metav1.NewTime(lastAttemptTime)
			})

			When("Previous task doesn't exist", func() {
				JustBeforeEach(func() {
					fakeVMProvider.Lock()
					fakeVMProvider.GetTasksByActIDFn = func(ctx context.Context, vm *vmopv1.VirtualMachine, actID string) (tasksInfo []vimtypes.TaskInfo, retErr error) {
						return nil, nil
					}
					fakeVMProvider.Unlock()
				})

				It("Should send a second publish VM request", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).NotTo(HaveOccurred())

					Expect(conditions.IsTrue(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionUploaded)).To(BeFalse())
					Expect(conditions.IsTrue(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionImageAvailable)).To(BeFalse())

					Eventually(func() bool {
						return fakeVMProvider.IsPublishVMCalled()
					}).Should(BeTrue())

					// vmpub result should eventually be success.
					Eventually(func() vimtypes.TaskInfoState {
						return fakeVMProvider.GetVMPublishRequestResult(vmpub)
					}).Should(Equal(vimtypes.TaskInfoStateSuccess))
				})
			})

			When("Previous request succeeded", func() {
				var (
					itemID = uuid.New().String()
					task   *vimtypes.TaskInfo
				)

				When("task succeeded but failed to parse item ID", func() {
					JustBeforeEach(func() {
						task = &vimtypes.TaskInfo{
							DescriptionId: virtualmachinepublishrequest.OVFCaptureTaskDescriptionID,
							State:         vimtypes.TaskInfoStateSuccess,
							QueueTime:     time.Now().Add(time.Minute),
						}
						fakeVMProvider.GetTasksByActIDFn = func(ctx context.Context, vm *vmopv1.VirtualMachine, actID string) (tasksInfo []vimtypes.TaskInfo, retErr error) {
							return []vimtypes.TaskInfo{*task}, nil
						}
					})

					It("result object invalid, Upload condition is false, not send a second publish VM request and return success", func() {
						_, err := reconciler.ReconcileNormal(vmpubCtx)
						Expect(err).NotTo(HaveOccurred())

						Expect(fakeVMProvider.IsPublishVMCalled()).To(BeFalse())

						uploadCondition := conditions.Get(vmpub, vmopv1.VirtualMachinePublishRequestConditionUploaded)
						Expect(uploadCondition).ToNot(BeNil())
						Expect(uploadCondition.Status).To(Equal(metav1.ConditionFalse))
						Expect(uploadCondition.Reason).To(Equal(vmopv1.UploadItemIDInvalidReason))
					})

					It("result type invalid, Upload condition is false, not send a second publish VM request and return success", func() {
						task.Result = vimtypes.ManagedObjectReference{Type: "ContentLibrary",
							Value: fmt.Sprintf("clib-%s", itemID)}
						_, err := reconciler.ReconcileNormal(vmpubCtx)
						Expect(err).NotTo(HaveOccurred())

						Expect(fakeVMProvider.IsPublishVMCalled()).To(BeFalse())

						uploadCondition := conditions.Get(vmpub, vmopv1.VirtualMachinePublishRequestConditionUploaded)
						Expect(uploadCondition.Status).To(Equal(metav1.ConditionFalse))
						Expect(uploadCondition.Reason).To(Equal(vmopv1.UploadItemIDInvalidReason))
					})

					It("result value invalid, Upload condition is false, not send a second publish VM request and return success", func() {
						task.Result = vimtypes.ManagedObjectReference{Type: "ContentLibraryItem", Value: itemID}
						_, err := reconciler.ReconcileNormal(vmpubCtx)
						Expect(err).NotTo(HaveOccurred())

						Expect(fakeVMProvider.IsPublishVMCalled()).To(BeFalse())

						uploadCondition := conditions.Get(vmpub, vmopv1.VirtualMachinePublishRequestConditionUploaded)
						Expect(uploadCondition).ToNot(BeNil())
						Expect(uploadCondition.Status).To(Equal(metav1.ConditionFalse))
						Expect(uploadCondition.Reason).To(Equal(vmopv1.UploadItemIDInvalidReason))
					})
				})

				When("Uploaded item id is valid", func() {
					JustBeforeEach(func() {
						fakeVMProvider.Lock()
						fakeVMProvider.GetTasksByActIDFn = func(ctx context.Context, vm *vmopv1.VirtualMachine, actID string) (tasksInfo []vimtypes.TaskInfo, retErr error) {
							task := vimtypes.TaskInfo{
								DescriptionId: virtualmachinepublishrequest.OVFCaptureTaskDescriptionID,
								State:         vimtypes.TaskInfoStateSuccess,
								QueueTime:     time.Now().Add(time.Minute),
								Result: vimtypes.ManagedObjectReference{Type: "ContentLibraryItem",
									Value: fmt.Sprintf("clibitem-%s", itemID)},
							}
							return []vimtypes.TaskInfo{task}, nil
						}
						fakeVMProvider.Unlock()
					})

					When("task succeeded but failed to parse item ID", func() {
						JustBeforeEach(func() {
							fakeVMProvider.Lock()
							fakeVMProvider.GetTasksByActIDFn = func(ctx context.Context, vm *vmopv1.VirtualMachine, actID string) (tasksInfo []vimtypes.TaskInfo, retErr error) {
								task := vimtypes.TaskInfo{
									DescriptionId: virtualmachinepublishrequest.OVFCaptureTaskDescriptionID,
									State:         vimtypes.TaskInfoStateSuccess,
									QueueTime:     time.Now().Add(time.Minute),
									Result: vimtypes.ManagedObjectReference{Type: "ContentLibrary",
										Value: fmt.Sprintf("item-%s", itemID)},
								}
								return []vimtypes.TaskInfo{task}, nil
							}
							fakeVMProvider.Unlock()
						})
					})

					When("VirtualMachineImage is available", func() {
						JustBeforeEach(func() {
							vmi := builder.DummyVirtualMachineImage("dummy-image")
							vmi.Namespace = vmpub.Namespace
							Expect(ctx.Client.Create(ctx, vmi)).To(Succeed())
							vmi.Status.ProviderItemID = itemID
							Expect(ctx.Client.Status().Update(ctx, vmi)).To(Succeed())
						})

						It("Complete condition is true, not send a second publish VM request and return success", func() {
							_, err := reconciler.ReconcileNormal(vmpubCtx)
							Expect(err).NotTo(HaveOccurred())

							Expect(fakeVMProvider.IsPublishVMCalled()).To(BeFalse())

							Expect(conditions.IsTrue(vmpub,
								vmopv1.VirtualMachinePublishRequestConditionUploaded)).To(BeTrue())
							Expect(conditions.IsTrue(vmpub,
								vmopv1.VirtualMachinePublishRequestConditionImageAvailable)).To(BeTrue())
							Expect(vmpub.Status.ImageName).To(Equal("dummy-image"))
							completeCond := conditions.Get(vmpub, vmopv1.VirtualMachinePublishRequestConditionComplete)
							Expect(completeCond).ToNot(BeNil())
							Expect(completeCond.Status).To(Equal(metav1.ConditionTrue))
							Expect(vmpub.Status.Ready).To(BeTrue())
							Expect(vmpub.Status.CompletionTime.IsZero()).To(BeFalse())
						})

						It("backfills ImageName when ImageAvailable is true but ImageName is empty", func() {
							// Simulate inconsistent state: conditions patch wrote ImageAvailable, status patch failed (e.g. conflict).
							conditions.MarkTrue(vmpub, vmopv1.VirtualMachinePublishRequestConditionUploaded)
							conditions.MarkTrue(vmpub, vmopv1.VirtualMachinePublishRequestConditionImageAvailable)
							vmpub.Status.ImageName = ""

							_, err := reconciler.ReconcileNormal(vmpubCtx)
							Expect(err).NotTo(HaveOccurred())

							Expect(fakeVMProvider.IsPublishVMCalled()).To(BeFalse())
							Expect(vmpub.Status.ImageName).To(Equal("dummy-image"))
							Expect(conditions.IsTrue(vmpub,
								vmopv1.VirtualMachinePublishRequestConditionImageAvailable)).To(BeTrue())
							Expect(conditions.IsTrue(vmpub,
								vmopv1.VirtualMachinePublishRequestConditionComplete)).To(BeTrue())
							Expect(vmpub.Status.Ready).To(BeTrue())
						})

						It("re-completes when the Complete condition is stale-true but Status.Ready was never persisted", func() {
							staleTime := metav1.NewTime(time.Now().Add(-time.Hour).Truncate(time.Second))
							conditions.Set(vmpub, &metav1.Condition{
								Type:               vmopv1.VirtualMachinePublishRequestConditionComplete,
								Status:             metav1.ConditionTrue,
								Reason:             string(metav1.ConditionTrue),
								LastTransitionTime: staleTime,
							})
							vmpub.Status.Ready = false
							vmpub.Status.CompletionTime = metav1.Time{}

							_, err := reconciler.ReconcileNormal(vmpubCtx)
							Expect(err).NotTo(HaveOccurred())

							Expect(fakeVMProvider.IsPublishVMCalled()).To(BeFalse())

							completeCond := conditions.Get(vmpub, vmopv1.VirtualMachinePublishRequestConditionComplete)
							Expect(completeCond).ToNot(BeNil())
							Expect(completeCond.Status).To(Equal(metav1.ConditionTrue))
							Expect(completeCond.LastTransitionTime).To(Equal(staleTime))
							Expect(vmpub.Status.Ready).To(BeTrue())
							Expect(vmpub.Status.CompletionTime.IsZero()).To(BeFalse())
						})

						It("Update item description failed once", func() {
							fakeVMProvider.Lock()
							fakeVMProvider.UpdateContentLibraryItemFn = func(ctx context.Context,
								itemID, newName string, newDescription *string) error {
								return fmt.Errorf("dummy error")
							}
							fakeVMProvider.Unlock()

							_, err := reconciler.ReconcileNormal(vmpubCtx)
							Expect(err).To(HaveOccurred())

							By("ImageAvailable is true and Complete is false")
							Expect(fakeVMProvider.IsPublishVMCalled()).To(BeFalse())
							Expect(conditions.IsTrue(vmpub,
								vmopv1.VirtualMachinePublishRequestConditionUploaded)).To(BeTrue())
							Expect(conditions.IsTrue(vmpub,
								vmopv1.VirtualMachinePublishRequestConditionImageAvailable)).To(BeTrue())
							Expect(conditions.IsTrue(vmpub,
								vmopv1.VirtualMachinePublishRequestConditionComplete)).To(BeFalse())
							Expect(vmpub.Status.Ready).To(BeFalse())

							// requeue reconcile and update item description succeeded.
							fakeVMProvider.Lock()
							fakeVMProvider.UpdateContentLibraryItemFn = nil
							fakeVMProvider.Unlock()

							_, err = reconciler.ReconcileNormal(vmpubCtx)
							Expect(err).NotTo(HaveOccurred())

							By("Complete is true")
							Expect(conditions.IsTrue(vmpub,
								vmopv1.VirtualMachinePublishRequestConditionComplete)).To(BeTrue())
							Expect(vmpub.Status.Ready).To(BeTrue())
						})

						When("TTLSecondsAfterFinished is set", func() {
							JustBeforeEach(func() {
								ttl := int64(0)
								vmpub.Spec.TTLSecondsAfterFinished = &ttl
							})

							It("Should delete VirtualMachinePublishRequest resource", func() {
								_, err := reconciler.ReconcileNormal(vmpubCtx)
								Expect(err).NotTo(HaveOccurred())

								Eventually(func() bool {
									newVMPub := &vmopv1.VirtualMachinePublishRequest{}
									err := ctx.Client.Get(ctx, client.ObjectKeyFromObject(vmpub), newVMPub)
									return apierrors.IsNotFound(err) || !newVMPub.DeletionTimestamp.IsZero()
								}).Should(BeTrue())
							})
						})
					})

					When("VirtualMachineImage is unavailable", func() {
						It("ImageAvailable condition is false, not send a second publish VM request and return success", func() {
							_, err := reconciler.ReconcileNormal(vmpubCtx)
							Expect(err).NotTo(HaveOccurred())

							Expect(fakeVMProvider.IsPublishVMCalled()).To(BeFalse())
							Expect(conditions.IsTrue(vmpub,
								vmopv1.VirtualMachinePublishRequestConditionUploaded)).To(BeTrue())
							Expect(conditions.IsTrue(vmpub,
								vmopv1.VirtualMachinePublishRequestConditionImageAvailable)).To(BeFalse())
							Expect(conditions.IsTrue(vmpub,
								vmopv1.VirtualMachinePublishRequestConditionComplete)).To(BeFalse())
							Expect(vmpub.Status.Ready).To(BeFalse())
						})
					})
				})

				When("library type is inventory", func() {
					When("task is nil", func() {
						BeforeEach(func() {
							itemID = "vm-123"
							clv1a2 := builder.DummyContentLibraryV1A2("dummy-cl", vm.Namespace, "dummy-id")

							initObjects = append(initObjects, clv1a2)
						})
						JustBeforeEach(func() {
							pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
								config.Features.InventoryContentLibrary = true
							})
							fakeVMProvider.GetItemFromInventoryByNameFn = func(
								ctx context.Context,
								contentLibrary, itemName string) (object.Reference, error) {

								return &object.VirtualMachine{}, nil
							}
						})
						When("target already exists in the inventory", func() {
							It("should mark target invalid", func() {
								_, err := reconciler.ReconcileNormal(vmpubCtx)
								Expect(err).NotTo(HaveOccurred())

								Expect(conditions.IsFalse(vmpub,
									vmopv1.VirtualMachinePublishRequestConditionTargetValid)).To(BeTrue())
							})
						})
						When("target does not exist in the inventory", func() {
							JustBeforeEach(func() {
								fakeVMProvider.ContainsExtraConfigEntryFn = func(
									ctx context.Context,
									objVM *object.VirtualMachine,
									key, value string) (bool, error) {

									return true, nil
								}
							})
							It("should mark target valid, uploaded, and should not call publish", func() {
								_, err := reconciler.ReconcileNormal(vmpubCtx)
								Expect(err).NotTo(HaveOccurred())

								Expect(fakeVMProvider.IsPublishVMCalled()).To(BeFalse())

								Expect(conditions.IsTrue(vmpub,
									vmopv1.VirtualMachinePublishRequestConditionTargetValid)).To(BeTrue())
								Expect(conditions.IsTrue(vmpub,
									vmopv1.VirtualMachinePublishRequestConditionUploaded)).To(BeTrue())
							})
						})
					})
					When("task is succeeded", func() {
						BeforeEach(func() {
							itemID = "vm-123"
							clv1a2 := builder.DummyContentLibraryV1A2("dummy-cl", vm.Namespace, "dummy-id")

							initObjects = append(initObjects, clv1a2)
						})
						JustBeforeEach(func() {
							pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
								config.Features.InventoryContentLibrary = true
							})

							fakeVMProvider.GetTasksByActIDFn = func(ctx context.Context, vm *vmopv1.VirtualMachine, actID string) ([]vimtypes.TaskInfo, error) {
								task := vimtypes.TaskInfo{
									ActivationId:  actID,
									DescriptionId: virtualmachinepublishrequest.CloneTaskDescriptionID,
									State:         vimtypes.TaskInfoStateSuccess,
									QueueTime:     time.Now().Add(time.Minute),
									Result: vimtypes.ManagedObjectReference{Type: "VirtualMachine",
										Value: itemID},
								}
								return []vimtypes.TaskInfo{task}, nil
							}
						})

						When("VirtualMachineImage is available", func() {
							JustBeforeEach(func() {
								vmi := builder.DummyVirtualMachineImage("dummy-image")
								vmi.Namespace = vmpub.Namespace
								Expect(ctx.Client.Create(ctx, vmi)).To(Succeed())
								vmi.Status.ProviderItemID = itemID
								Expect(ctx.Client.Status().Update(ctx, vmi)).To(Succeed())
							})

							It("Complete condition is true, not send a second publish VM request and return success", func() {
								_, err := reconciler.ReconcileNormal(vmpubCtx)
								Expect(err).NotTo(HaveOccurred())

								Expect(fakeVMProvider.IsPublishVMCalled()).To(BeFalse())

								Expect(conditions.IsTrue(vmpub,
									vmopv1.VirtualMachinePublishRequestConditionUploaded)).To(BeTrue())
								Expect(conditions.IsTrue(vmpub,
									vmopv1.VirtualMachinePublishRequestConditionImageAvailable)).To(BeTrue())
								Expect(vmpub.Status.ImageName).To(Equal("dummy-image"))
								Expect(conditions.IsTrue(vmpub,
									vmopv1.VirtualMachinePublishRequestConditionComplete)).To(BeTrue())
								Expect(vmpub.Status.Ready).To(BeTrue())
							})
						})
						When("VirtualMachineImage is unavailable", func() {
							It("ImageAvailable condition is false, not send a second publish VM request and return success", func() {
								_, err := reconciler.ReconcileNormal(vmpubCtx)
								Expect(err).NotTo(HaveOccurred())

								Expect(fakeVMProvider.IsPublishVMCalled()).To(BeFalse())
								Expect(conditions.IsTrue(vmpub,
									vmopv1.VirtualMachinePublishRequestConditionUploaded)).To(BeTrue())
								Expect(conditions.IsTrue(vmpub,
									vmopv1.VirtualMachinePublishRequestConditionImageAvailable)).To(BeFalse())
								Expect(conditions.IsTrue(vmpub,
									vmopv1.VirtualMachinePublishRequestConditionComplete)).To(BeFalse())
								Expect(vmpub.Status.Ready).To(BeFalse())
							})
						})
					})
				})
			})

			When("Previous request failed", func() {
				JustBeforeEach(func() {
					fakeVMProvider.GetTasksByActIDFn = func(ctx context.Context, vm *vmopv1.VirtualMachine, actID string) (tasksInfo []vimtypes.TaskInfo, retErr error) {
						currentTime := time.Now()
						task := vimtypes.TaskInfo{
							DescriptionId: virtualmachinepublishrequest.OVFCaptureTaskDescriptionID,
							State:         vimtypes.TaskInfoStateError,
							StartTime:     &currentTime,
						}
						return []vimtypes.TaskInfo{task}, nil
					}
				})

				It("Should send a second publish VM request", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).NotTo(HaveOccurred())

					Expect(conditions.IsTrue(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionUploaded)).To(BeFalse())

					Eventually(func() bool {
						return fakeVMProvider.IsPublishVMCalled()
					}).Should(BeTrue())

					// vmpub result should eventually be success.
					Eventually(func() vimtypes.TaskInfoState {
						return fakeVMProvider.GetVMPublishRequestResult(vmpub)
					}).Should(Equal(vimtypes.TaskInfoStateSuccess))
				})

				When("backoffLimit is exhausted", func() {
					BeforeEach(func() {
						vmpub.Status.Attempts = 3
					})

					It("should mark complete with a fatal reason and not requeue", func() {
						_, err := reconciler.ReconcileNormal(vmpubCtx)
						Expect(err).To(HaveOccurred())
						Expect(errors.As(err, &pkgerr.NoRequeueError{})).To(BeTrue())

						Expect(conditions.IsFalse(vmpub,
							vmopv1.VirtualMachinePublishRequestConditionComplete)).To(BeTrue())
						Expect(conditions.GetReason(vmpub,
							vmopv1.VirtualMachinePublishRequestConditionComplete)).To(Equal(vmopv1.FatalReason))
					})
				})

				When("backoffLimit is set to 0 and status.attempts exceeds backoffLimit", func() {
					initialAttempts := int64(2)
					BeforeEach(func() {
						vmpub.Status.Attempts = initialAttempts
						vmpub.Spec.BackoffLimit = 0
					})

					It("should not return an error attempt to publish again", func() {
						_, err := reconciler.ReconcileNormal(vmpubCtx)
						Expect(err).NotTo(HaveOccurred())

						Eventually(func() bool {
							return fakeVMProvider.IsPublishVMCalled()
						}).Should(BeTrue())

						Expect(vmpub.Status.Attempts).To(Equal(initialAttempts + 1))
						Expect(conditions.IsFalse(vmpub,
							vmopv1.VirtualMachinePublishRequestConditionComplete)).To(BeFalse())
					})
				})
			})

			When("Previous request is queued", func() {
				JustBeforeEach(func() {
					fakeVMProvider.GetTasksByActIDFn = func(ctx context.Context, vm *vmopv1.VirtualMachine, actID string) (tasksInfo []vimtypes.TaskInfo, retErr error) {
						task := vimtypes.TaskInfo{
							DescriptionId: virtualmachinepublishrequest.OVFCaptureTaskDescriptionID,
							State:         vimtypes.TaskInfoStateQueued,
							QueueTime:     time.Now().Add(time.Minute),
						}
						return []vimtypes.TaskInfo{task}, nil
					}
				})

				It("Should return early and requeue", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).NotTo(HaveOccurred())

					Expect(conditions.IsTrue(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionUploaded)).To(BeFalse())

					Consistently(func() bool {
						return fakeVMProvider.IsPublishVMCalled()
					}).Should(BeFalse())
				})
			})

			When("Previous request is in progress", func() {
				JustBeforeEach(func() {
					fakeVMProvider.GetTasksByActIDFn = func(ctx context.Context, vm *vmopv1.VirtualMachine, actID string) (tasksInfo []vimtypes.TaskInfo, retErr error) {
						task := vimtypes.TaskInfo{
							DescriptionId: virtualmachinepublishrequest.OVFCaptureTaskDescriptionID,
							State:         vimtypes.TaskInfoStateRunning,
							QueueTime:     time.Now(),
						}
						return []vimtypes.TaskInfo{task}, nil
					}
				})

				It("Should return early and requeue", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).NotTo(HaveOccurred())

					Expect(conditions.IsTrue(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionUploaded)).To(BeFalse())

					Consistently(func() bool {
						return fakeVMProvider.IsPublishVMCalled()
					}).Should(BeFalse())
				})
			})

			When("Prior task succeeded but lost track of this task", func() {
				JustBeforeEach(func() {
					fakeVMProvider.Lock()
					fakeVMProvider.GetTasksByActIDFn = func(ctx context.Context, vm *vmopv1.VirtualMachine, actID string) (tasksInfo []vimtypes.TaskInfo, retErr error) {
						return nil, nil
					}
					vmpub.UID = "123"
					description := fmt.Sprintf("virtualmachinepublishrequest.vmoperator.vmware.com: %s\n",
						vmpub.UID)
					fakeVMProvider.GetItemFromLibraryByNameFn = func(ctx context.Context,
						contentLibrary, itemName string) (*library.Item, error) {
						return &library.Item{ID: "dummy-id", Description: &description}, nil
					}
					fakeVMProvider.Unlock()
				})

				It("target valid and mark Upload to true", func() {
					_, err := reconciler.ReconcileNormal(vmpubCtx)
					Expect(err).NotTo(HaveOccurred())

					// Update TargetValid condition.
					Expect(conditions.IsTrue(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionTargetValid)).To(BeTrue())
					Expect(conditions.IsTrue(vmpub,
						vmopv1.VirtualMachinePublishRequestConditionUploaded)).To(BeTrue())
				})
			})
		})
	})
}
