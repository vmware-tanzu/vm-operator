// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package storagepolicyusage_test

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	spqv1 "github.com/vmware-tanzu/vm-operator/external/storage-policy-quota/api/v1alpha3"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/cource"
	spqutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/spq"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func intgTests() {
	Describe(
		"Reconcile",
		Label(
			testlabels.Controller,
			testlabels.EnvTest,
		),
		intgTestsReconcile,
	)
}

func intgTestsReconcile() {

	const (
		storageQuotaName = "my-storage-quota"
		storageClassName = "my-storage-class"
		storagePolicyID  = "my-storage-policy"
	)

	var (
		ctx *builder.IntegrationTestContext
	)

	BeforeEach(func() {
		ctx = suite.NewIntegrationTestContext()
		// Please note this is necessary to ensure the test context has the
		// channel the controller uses to receive events.
		ctx.Context = cource.JoinContext(ctx.Context, suite.Context)
	})

	AfterEach(func() {
		ctx.AfterEach()
	})

	BeforeEach(func() {
		By("create StorageClass", func() {
			storageClass := &storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{
					Name: storageClassName,
				},
				Provisioner: "fake",
				Parameters: map[string]string{
					"storagePolicyID": storagePolicyID,
				},
			}
			Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())

			// The StorageClass is not namespaced, so it must be removed for
			// the next spec to be able to create it.
			DeferCleanup(func() {
				Expect(ctx.Client.Delete(ctx, storageClass)).To(Succeed())
			})
		})

		By("create StoragePolicyQuota", func() {
			obj := spqv1.StoragePolicyQuota{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: ctx.Namespace,
					Name:      storageQuotaName,
				},
				Spec: spqv1.StoragePolicyQuotaSpec{
					StoragePolicyId: storagePolicyID,
				},
			}
			Expect(ctx.Client.Create(ctx, &obj)).To(Succeed())
			Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(&obj), &obj)).To(Succeed())
			obj.Status = spqv1.StoragePolicyQuotaStatus{
				SCLevelQuotaStatuses: spqv1.SCLevelQuotaStatusList{
					{
						StorageClassName: storageClassName,
					},
				},
			}
			Expect(ctx.Client.Status().Update(ctx, &obj)).To(Succeed())
		})

		By("create StoragePolicyUsage for VM", func() {
			Expect(ctx.Client.Create(ctx, &spqv1.StoragePolicyUsage{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: ctx.Namespace,
					Name:      spqutil.StoragePolicyUsageNameForVM(storageClassName),
				},
				Spec: spqv1.StoragePolicyUsageSpec{
					StoragePolicyId:       storagePolicyID,
					StorageClassName:      storageClassName,
					ResourceAPIgroup:      ptr.To(vmopv1.GroupVersion.Group),
					ResourceKind:          spqutil.VirtualMachineKind,
					ResourceExtensionName: spqutil.StoragePolicyQuotaVMExtensionName,
				},
			})).To(Succeed())
		})

		By("create StoragePolicyUsage for VMSnapshot", func() {
			Expect(ctx.Client.Create(ctx, &spqv1.StoragePolicyUsage{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: ctx.Namespace,
					Name:      spqutil.StoragePolicyUsageNameForVMSnapshot(storageClassName),
				},
				Spec: spqv1.StoragePolicyUsageSpec{
					StoragePolicyId:       storagePolicyID,
					StorageClassName:      storageClassName,
					ResourceAPIgroup:      ptr.To(vmopv1.GroupVersion.Group),
					ResourceKind:          spqutil.VirtualMachineSnapshotKind,
					ResourceExtensionName: spqutil.StoragePolicyQuotaVMSnapshotExtensionName,
				},
			})).To(Succeed())
		})

		By("create VirtualMachines", func() {
			list := []vmopv1.VirtualMachine{
				{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: ctx.Namespace,
						Name:      "vm-1",
					},
					Spec: vmopv1.VirtualMachineSpec{
						ClassName:    "my-vm-class",
						ImageName:    "my-vm-image",
						StorageClass: storageClassName,
						Volumes: []vmopv1.VirtualMachineVolume{
							{
								Name: "vm-1-volume-1",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "vm-1-pvc-1",
										},
									},
								},
							},
						},
					},
					Status: vmopv1.VirtualMachineStatus{
						Conditions: []metav1.Condition{
							{
								Type:               vmopv1.VirtualMachineConditionCreated,
								Status:             metav1.ConditionTrue,
								Reason:             "created",
								LastTransitionTime: metav1.Now(),
							},
						},
						Storage: &vmopv1.VirtualMachineStorageStatus{
							Total: ptr.To(resource.MustParse("20Gi")),
						},
						Volumes: []vmopv1.VirtualMachineVolumeStatus{
							{
								Name:  "vm-1-volume-1",
								Limit: ptr.To(resource.MustParse("10Gi")),
								Type:  vmopv1.VolumeTypeManaged,
							},
							{
								Name:  "vm-1-volume-2",
								Limit: ptr.To(resource.MustParse("20Gi")),
								Type:  vmopv1.VolumeTypeClassic,
							},
						},
					},
				},
				{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: ctx.Namespace,
						Name:      "vm-2",
					},
					Spec: vmopv1.VirtualMachineSpec{
						ClassName:    "my-vm-class",
						ImageName:    "my-vm-image",
						StorageClass: storageClassName,
						Volumes: []vmopv1.VirtualMachineVolume{
							{
								Name: "vm-2-volume-1",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "vm-2-pvc-1",
										},
									},
								},
							},
						},
					},
					Status: vmopv1.VirtualMachineStatus{
						Conditions: []metav1.Condition{
							{
								Type:               vmopv1.VirtualMachineConditionCreated,
								Status:             metav1.ConditionTrue,
								Reason:             "created",
								LastTransitionTime: metav1.Now(),
							},
						},
						Storage: &vmopv1.VirtualMachineStorageStatus{
							Total: ptr.To(resource.MustParse("50Gi")),
						},
						Volumes: []vmopv1.VirtualMachineVolumeStatus{
							{
								Name:  "vm-2-volume-1",
								Limit: ptr.To(resource.MustParse("10Gi")),
								Type:  vmopv1.VolumeTypeManaged,
							},
							{
								Name:  "vm-2-volume-2",
								Limit: ptr.To(resource.MustParse("20Gi")),
								Type:  vmopv1.VolumeTypeClassic,
							},
						},
					},
				},
			}
			for i := range list {
				obj := &list[i]
				originalStatus := obj.DeepCopy().Status

				Expect(ctx.Client.Create(ctx, obj)).To(Succeed())
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
				obj.Status = originalStatus
				Expect(ctx.Client.Status().Update(ctx, obj)).To(Succeed())
			}
		})

		By("create VMSnapshots", func() {
			list := []vmopv1.VirtualMachineSnapshot{
				{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: ctx.Namespace,
						Name:      "vm-snapshot-1",
						Annotations: map[string]string{
							constants.CSIVSphereVolumeSyncAnnotationKey: constants.CSIVSphereVolumeSyncAnnotationValueRequested,
						},
					},
					Spec: vmopv1.VirtualMachineSnapshotSpec{
						VMName: "vm-1",
					},
					Status: vmopv1.VirtualMachineSnapshotStatus{
						Storage: &vmopv1.VirtualMachineSnapshotStorageStatus{
							Used: ptr.To(resource.MustParse("10Gi")),
							Requested: []vmopv1.VirtualMachineSnapshotStorageStatusRequested{
								{
									StorageClass: storageClassName,
									Total:        ptr.To(resource.MustParse("15Gi")),
								},
							},
						},
					},
				},
				{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: ctx.Namespace,
						Name:      "vm-snapshot-2",
						Annotations: map[string]string{
							constants.CSIVSphereVolumeSyncAnnotationKey: constants.CSIVSphereVolumeSyncAnnotationValueCompleted,
						},
					},
					Spec: vmopv1.VirtualMachineSnapshotSpec{
						VMName: "vm-2",
					},
					Status: vmopv1.VirtualMachineSnapshotStatus{
						Conditions: []metav1.Condition{
							{
								Type:               vmopv1.VirtualMachineSnapshotReadyCondition,
								Status:             metav1.ConditionFalse,
								Reason:             "notReady",
								LastTransitionTime: metav1.Now(),
							},
						},
						Storage: &vmopv1.VirtualMachineSnapshotStorageStatus{
							Used: ptr.To(resource.MustParse("20Gi")),
							Requested: []vmopv1.VirtualMachineSnapshotStorageStatusRequested{
								{
									StorageClass: storageClassName,
									Total:        ptr.To(resource.MustParse("25Gi")),
								},
							},
						},
					},
				},
			}

			for i := range list {
				obj := &list[i]
				originalStatus := obj.DeepCopy().Status

				Expect(ctx.Client.Create(ctx, obj)).To(Succeed())
				Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
				obj.Status = originalStatus
				Expect(ctx.Client.Status().Update(ctx, obj)).To(Succeed())
			}
		})
	})

	When("there is a single reconcile request", func() {
		BeforeEach(func() {
			vmopv1util.SyncStorageUsageForStorageClass(
				ctx,
				ctx.Namespace,
				storageClassName)
		})

		It("should sync the storage usage for the namespace", func() {
			Eventually(func(g Gomega) {
				var spuForVM spqv1.StoragePolicyUsage
				g.Expect(ctx.Client.Get(
					ctx,
					client.ObjectKey{
						Namespace: ctx.Namespace,
						Name:      spqutil.StoragePolicyUsageNameForVM(storageClassName),
					},
					&spuForVM),
				).To(Succeed())
				g.Expect(spuForVM.Status.ResourceTypeLevelQuotaUsage).ToNot(BeNil())
				g.Expect(spuForVM.Status.ResourceTypeLevelQuotaUsage.Reserved).ToNot(BeNil())
				g.Expect(spuForVM.Status.ResourceTypeLevelQuotaUsage.Reserved.Value()).To(Equal(int64(0)))
				g.Expect(spuForVM.Status.ResourceTypeLevelQuotaUsage.Used).ToNot(BeNil())
				g.Expect(spuForVM.Status.ResourceTypeLevelQuotaUsage.Used).To(Equal(ptr.To(resource.MustParse("70Gi"))))
			}, time.Second*5).Should(Succeed())

			// The SPU for VMSnapshot should not be updated since the feature is disabled.
			Consistently(func(g Gomega) {
				var spuForVMSnapshot spqv1.StoragePolicyUsage
				g.Expect(ctx.Client.Get(
					ctx,
					client.ObjectKey{
						Namespace: ctx.Namespace,
						Name:      spqutil.StoragePolicyUsageNameForVMSnapshot(storageClassName),
					},
					&spuForVMSnapshot),
				).To(Succeed())
				g.Expect(spuForVMSnapshot.Status.ResourceTypeLevelQuotaUsage).To(BeNil())
			}, time.Second*5).Should(Succeed())
		})
	})

	When("a VM has a VolumeAttributesClass", func() {
		const (
			vac1Name = "my-vac-1"
			vac2Name = "my-vac-2"
			vmName   = "vm-with-vac"
		)

		var sendCtx context.Context

		// usedBy returns the used capacity that the named StoragePolicyUsage
		// reports, once it has reported any.
		usedBy := func(g Gomega, spuName string) resource.Quantity {
			var spu spqv1.StoragePolicyUsage
			g.Expect(ctx.Client.Get(
				ctx,
				client.ObjectKey{Namespace: ctx.Namespace, Name: spuName},
				&spu)).To(Succeed())
			g.Expect(spu.Status.ResourceTypeLevelQuotaUsage).ToNot(BeNil())
			g.Expect(spu.Status.ResourceTypeLevelQuotaUsage.Used).ToNot(BeNil())
			return *spu.Status.ResourceTypeLevelQuotaUsage.Used
		}

		expectUsed := func(spuName, expected string) {
			EventuallyWithOffset(1, func(g Gomega) {
				used := usedBy(g, spuName)
				want := resource.MustParse(expected)
				g.Expect(used.Cmp(want)).To(BeZero(),
					"%s should report %s but reports %s",
					spuName, want.String(), used.String())
			}).WithTimeout(time.Second * 10).WithPolling(100 * time.Millisecond).
				Should(Succeed())
		}

		// waitForCache waits until the cache that the controller lists the VMs
		// from has the VM with its storage status. The usage is synced by one
		// event, and nothing signals it again once the cache catches up, so a
		// VM that is not cached yet would be left out of it.
		waitForCache := func(name string) {
			EventuallyWithOffset(1, func(g Gomega) {
				var vm vmopv1.VirtualMachine
				g.Expect(suite.GetManager().GetClient().Get(
					ctx,
					client.ObjectKey{Namespace: ctx.Namespace, Name: name},
					&vm)).To(Succeed())
				g.Expect(vm.Status.Storage).ToNot(BeNil())
			}).WithTimeout(time.Second * 10).WithPolling(10 * time.Millisecond).
				Should(Succeed())
		}

		// createVM creates a created VM that reports 30Gi of storage. It uses the
		// StorageClass and, unless it is empty, the VolumeAttributesClass.
		createVM := func(name, vac string) *vmopv1.VirtualMachine {
			vm := &vmopv1.VirtualMachine{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: ctx.Namespace,
					Name:      name,
				},
				Spec: vmopv1.VirtualMachineSpec{
					ClassName:                 "my-vm-class",
					ImageName:                 "my-vm-image",
					StorageClass:              storageClassName,
					VolumeAttributesClassName: vac,
				},
			}
			ExpectWithOffset(1, ctx.Client.Create(ctx, vm)).To(Succeed())
			ExpectWithOffset(1, ctx.Client.Get(ctx, client.ObjectKeyFromObject(vm), vm)).To(Succeed())
			vm.Status = vmopv1.VirtualMachineStatus{
				Conditions: []metav1.Condition{
					{
						Type:               vmopv1.VirtualMachineConditionCreated,
						Status:             metav1.ConditionTrue,
						Reason:             "created",
						LastTransitionTime: metav1.Now(),
					},
				},
				Storage: &vmopv1.VirtualMachineStorageStatus{
					Total: ptr.To(resource.MustParse("30Gi")),
				},
			}
			ExpectWithOffset(1, ctx.Client.Status().Update(ctx, vm)).To(Succeed())
			waitForCache(name)
			return vm
		}

		BeforeEach(func() {
			// Please note this is necessary for the context to carry the
			// features that are enabled for the controller.
			sendCtx = pkgcfg.JoinContext(ctx.Context, suite.Context)

			By("wait for the VMs of the shared setup to be cached", func() {
				waitForCache("vm-1")
				waitForCache("vm-2")
			})

			By("create StoragePolicyUsage for the VolumeAttributesClasses", func() {
				for _, name := range []string{vac1Name, vac2Name} {
					Expect(ctx.Client.Create(ctx, &spqv1.StoragePolicyUsage{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: ctx.Namespace,
							Name:      spqutil.StoragePolicyUsageNameForVMVAC(name),
						},
						Spec: spqv1.StoragePolicyUsageSpec{
							StoragePolicyId:           storagePolicyID,
							VolumeAttributesClassName: name,
							ResourceAPIgroup:          ptr.To(vmopv1.GroupVersion.Group),
							ResourceKind:              spqutil.VirtualMachineKind,
							ResourceExtensionName:     spqutil.StoragePolicyQuotaVMExtensionName,
						},
					})).To(Succeed())
				}
			})

			By("create a VirtualMachine that uses the first VolumeAttributesClass", func() {
				createVM(vmName, vac1Name)
			})
		})

		It("reports the VM only to its VolumeAttributesClass and moves it when the class changes", func() {
			vm := &vmopv1.VirtualMachine{}
			Expect(ctx.Client.Get(ctx, client.ObjectKey{
				Namespace: ctx.Namespace,
				Name:      vmName,
			}, vm)).To(Succeed())

			// This syncs the usage of both the StorageClass and the
			// VolumeAttributesClass of the VM.
			vmopv1util.SyncStorageUsageForVM(sendCtx, vm)

			By("reporting the VM to the usage of its VolumeAttributesClass", func() {
				expectUsed(spqutil.StoragePolicyUsageNameForVMVAC(vac1Name), "30Gi")
			})

			By("leaving the VM out of the usage of its StorageClass", func() {
				// Only the VMs without a VolumeAttributesClass are reported to
				// the StorageClass: 20Gi and 50Gi.
				expectUsed(spqutil.StoragePolicyUsageNameForVM(storageClassName), "70Gi")
			})

			By("moving the VM to the second VolumeAttributesClass", func() {
				// Nothing signals the first VolumeAttributesClass other than
				// the update of the VM.
				vm.Spec.VolumeAttributesClassName = vac2Name
				Expect(ctx.Client.Update(ctx, vm)).To(Succeed())

				expectUsed(spqutil.StoragePolicyUsageNameForVMVAC(vac1Name), "0")
				expectUsed(spqutil.StoragePolicyUsageNameForVMVAC(vac2Name), "30Gi")
				expectUsed(spqutil.StoragePolicyUsageNameForVM(storageClassName), "70Gi")
			})
		})

		It("drops a VM from the usage of its StorageClass when it gets its first VolumeAttributesClass", func() {
			vm := createVM("vm-gets-vac", "")

			By("reporting the VM to the usage of its StorageClass", func() {
				vmopv1util.SyncStorageUsageForVM(sendCtx, vm)

				// 20Gi and 50Gi, plus the 30Gi of this VM. The VM with a
				// VolumeAttributesClass is not reported to the StorageClass.
				expectUsed(spqutil.StoragePolicyUsageNameForVM(storageClassName), "100Gi")
			})

			By("setting its VolumeAttributesClass", func() {
				// The VM controller is not part of this suite, so nothing but
				// the update of the VM signals the StorageClass.
				vm.Spec.VolumeAttributesClassName = vac2Name
				Expect(ctx.Client.Update(ctx, vm)).To(Succeed())

				expectUsed(spqutil.StoragePolicyUsageNameForVM(storageClassName), "70Gi")
				expectUsed(spqutil.StoragePolicyUsageNameForVMVAC(vac2Name), "30Gi")
			})
		})
	})
}
