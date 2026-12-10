// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package storagepolicyquota_test

import (
	"fmt"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/controllers/storage/storagepolicyquota"
	spqv1 "github.com/vmware-tanzu/vm-operator/external/storage-policy-quota/api/v1alpha3"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	spqutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/spq"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func unitTests() {
	Describe(
		"Reconcile",
		Label(
			testlabels.Controller,
		),
		unitTestsReconcile,
	)
}

func unitTestsReconcile() {

	const (
		namespaceName    = "default"
		storageQuotaName = "my-storage-quota"
		storageClassName = "my-storage-class"
		storagePolicyID  = "my-storage-policy"
		caBundle         = "fake-ca-bundle"
	)

	var (
		ctx         *builder.UnitTestContextForController
		withObjects []client.Object

		reconciler                     *storagepolicyquota.Reconciler
		storagePolicyQuota             *spqv1.StoragePolicyQuota
		validatingWebhookConfiguration *admissionv1.ValidatingWebhookConfiguration
		// enableFeatureFunc is used to enable the VMSnapshots feature flag
		enableFeatureFunc = func(ctx *builder.UnitTestContextForController) {}
	)

	BeforeEach(func() {
		withObjects = []client.Object{
			&storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{
					Name: storageClassName,
				},
				Provisioner: "fake",
				Parameters: map[string]string{
					"storagePolicyID": storagePolicyID,
				},
			},
		}

		validatingWebhookConfiguration = &admissionv1.ValidatingWebhookConfiguration{
			ObjectMeta: metav1.ObjectMeta{
				Name: pkgconst.ValidatingWebhookConfigurationName,
			},
			Webhooks: []admissionv1.ValidatingWebhook{
				{
					ClientConfig: admissionv1.WebhookClientConfig{
						CABundle: []byte(caBundle),
					},
				},
			},
		}

		storagePolicyQuota = &spqv1.StoragePolicyQuota{
			ObjectMeta: metav1.ObjectMeta{
				Name:      storageQuotaName,
				Namespace: namespaceName,
			},
			Spec: spqv1.StoragePolicyQuotaSpec{
				StoragePolicyId: storagePolicyID,
			},
			Status: spqv1.StoragePolicyQuotaStatus{
				SCLevelQuotaStatuses: spqv1.SCLevelQuotaStatusList{
					{
						StorageClassName: storageClassName,
					},
				},
			},
		}
	})

	JustBeforeEach(func() {
		withObjects = append(withObjects, storagePolicyQuota, validatingWebhookConfiguration)

		ctx = suite.NewUnitTestContextForController(withObjects...)
		if enableFeatureFunc != nil {
			enableFeatureFunc(ctx)
		}
		reconciler = storagepolicyquota.NewReconciler(
			ctx.Context,
			ctx.Client,
			ctx.Logger,
			ctx.Recorder,
			ctx.Namespace,
		)
	})

	AfterEach(func() {
		enableFeatureFunc = nil
	})

	Context("Reconcile", func() {
		var (
			err       error
			name      string
			namespace string
		)

		BeforeEach(func() {
			err = nil
			name = storageQuotaName
			namespace = namespaceName
		})

		JustBeforeEach(func() {
			_, err = reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{
					Namespace: namespace,
					Name:      name,
				}})
			Expect(ctx.Client.Get(
				ctx,
				client.ObjectKeyFromObject(storagePolicyQuota),
				storagePolicyQuota)).To(Succeed())
		})

		// Please note it is not possible to validate garbage collection with
		// the fake client or with envtest, because neither of them implement
		// the Kubernetes garbage collector.
		When("Deleted", func() {
			BeforeEach(func() {
				storagePolicyQuota.DeletionTimestamp = &metav1.Time{Time: time.Now()}
				storagePolicyQuota.Finalizers = append(storagePolicyQuota.Finalizers, "fake.com/finalizer")
			})
			It("returns success", func() {
				Expect(err).ToNot(HaveOccurred())
			})
		})

		When("Normal", func() {
			assertStoragePolicyUsage := func(err error) {
				ExpectWithOffset(1, err).ToNot(HaveOccurred())
				By("Checking StoragePolicyUsage for VirtualMachine and VirtualMachineSnapshot")
				resourceKinds := []struct {
					kind               string
					nameFunc           func(string) string
					quotaExtensionName string
					enabled            bool
				}{
					{
						kind:               spqutil.VirtualMachineKind,
						nameFunc:           spqutil.StoragePolicyUsageNameForVM,
						quotaExtensionName: spqutil.StoragePolicyQuotaVMExtensionName,
						enabled:            true,
					},
					{
						kind:               spqutil.VirtualMachineSnapshotKind,
						nameFunc:           spqutil.StoragePolicyUsageNameForVMSnapshot,
						quotaExtensionName: spqutil.StoragePolicyQuotaVMSnapshotExtensionName,
						enabled:            enableFeatureFunc != nil,
					},
				}
				for _, resourceKind := range resourceKinds {
					var obj spqv1.StoragePolicyUsage
					if !resourceKind.enabled {
						ExpectWithOffset(1, ctx.Client.Get(
							ctx,
							types.NamespacedName{
								Namespace: namespace,
								Name:      resourceKind.nameFunc(storageClassName),
							},
							&obj)).NotTo(Succeed())
						continue
					}
					Eventually(func(g Gomega) {
						ExpectWithOffset(1, ctx.Client.Get(
							ctx,
							types.NamespacedName{
								Namespace: namespace,
								Name:      resourceKind.nameFunc(storageClassName),
							},
							&obj)).To(Succeed())
						ExpectWithOffset(1, obj.Spec.ResourceAPIgroup).To(Equal(ptr.To(vmopv1.GroupVersion.Group)))
						ExpectWithOffset(1, obj.Spec.ResourceExtensionName).To(Equal(resourceKind.quotaExtensionName))
						ExpectWithOffset(1, obj.Spec.ResourceExtensionNamespace).To(Equal(ctx.Namespace))
						ExpectWithOffset(1, obj.Spec.ResourceKind).To(Equal(resourceKind.kind))
						ExpectWithOffset(1, obj.Spec.StorageClassName).To(Equal(storageClassName))
						ExpectWithOffset(1, obj.Spec.StoragePolicyId).To(Equal(storagePolicyID))
						ExpectWithOffset(1, obj.Spec.CABundle).To(Equal([]byte(caBundle)))
					}).Should(Succeed())
				}
			}

			When("StoragePolicyUsage resources do not exist", func() {
				It("creates resource for VirtualMachine by default", func() {
					assertStoragePolicyUsage(err)
				})
				When("VMSnapshot feature flag is enabled", func() {
					BeforeEach(func() {
						enableFeatureFunc = func(ctx *builder.UnitTestContextForController) {
							pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
								config.Features.VMSnapshots = true
							})
						}
					})
					JustBeforeEach(func() {
						Expect(pkgcfg.FromContext(ctx).Features.VMSnapshots).To(BeTrue())
					})
					It("creates resources for VirtualMachine and VirtualMachineSnapshot", func() {
						assertStoragePolicyUsage(err)
					})
				})
			})

			Context("with VolumeAttributesClasses", func() {
				const (
					vacName      = "my-vac"
					otherVACName = "my-other-vac"
				)

				var (
					mutability  bool
					vmSnapshots bool
				)

				getSPU := func(name string) (spqv1.StoragePolicyUsage, error) {
					var obj spqv1.StoragePolicyUsage
					err := ctx.Client.Get(
						ctx,
						types.NamespacedName{Namespace: namespace, Name: name},
						&obj)
					return obj, err
				}

				BeforeEach(func() {
					mutability = false
					vmSnapshots = false

					withObjects = append(withObjects,
						// Uses the policy of the quota.
						&storagev1.VolumeAttributesClass{
							ObjectMeta: metav1.ObjectMeta{Name: vacName},
							DriverName: "fake",
							Parameters: map[string]string{
								"storagePolicyID": storagePolicyID,
							},
						},
						// Uses another policy.
						&storagev1.VolumeAttributesClass{
							ObjectMeta: metav1.ObjectMeta{Name: otherVACName},
							DriverName: "fake",
							Parameters: map[string]string{
								"storagePolicyID": "another-storage-policy",
							},
						})

					enableFeatureFunc = func(ctx *builder.UnitTestContextForController) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.StoragePolicyMutability = mutability
							config.Features.VMSnapshots = vmSnapshots
						})
					}
				})

				When("the StoragePolicyMutability feature flag is disabled", func() {
					It("only creates the StoragePolicyUsage for the StorageClass", func() {
						Expect(err).ToNot(HaveOccurred())

						_, err := getSPU(spqutil.StoragePolicyUsageNameForVM(storageClassName))
						Expect(err).ToNot(HaveOccurred())

						_, err = getSPU(spqutil.StoragePolicyUsageNameForVMVAC(vacName))
						Expect(apierrors.IsNotFound(err)).To(BeTrue())
					})
				})

				When("the StoragePolicyMutability feature flag is enabled", func() {
					BeforeEach(func() {
						mutability = true
					})

					It("creates the StoragePolicyUsage for the StorageClass", func() {
						Expect(err).ToNot(HaveOccurred())

						obj, err := getSPU(spqutil.StoragePolicyUsageNameForVM(storageClassName))
						Expect(err).ToNot(HaveOccurred())
						Expect(obj.Spec.StorageClassName).To(Equal(storageClassName))
						Expect(obj.Spec.VolumeAttributesClassName).To(BeEmpty())
					})

					It("creates the StoragePolicyUsage for the VolumeAttributesClass of the policy", func() {
						Expect(err).ToNot(HaveOccurred())

						obj, err := getSPU(spqutil.StoragePolicyUsageNameForVMVAC(vacName))
						Expect(err).ToNot(HaveOccurred())
						Expect(obj.Spec.StorageClassName).To(BeEmpty())
						Expect(obj.Spec.VolumeAttributesClassName).To(Equal(vacName))
						Expect(obj.Spec.StoragePolicyId).To(Equal(storagePolicyID))
						Expect(obj.Spec.ResourceAPIgroup).To(Equal(ptr.To(vmopv1.GroupVersion.Group)))
						Expect(obj.Spec.ResourceKind).To(Equal(spqutil.VirtualMachineKind))
						Expect(obj.Spec.ResourceExtensionName).To(Equal(spqutil.StoragePolicyQuotaVMExtensionName))
						Expect(obj.Spec.ResourceExtensionNamespace).To(Equal(ctx.Namespace))
						Expect(obj.Spec.CABundle).To(Equal([]byte(caBundle)))
						Expect(obj.OwnerReferences).To(HaveLen(1))
						Expect(obj.OwnerReferences[0].Kind).To(Equal(spqutil.StoragePolicyQuotaKind))
						Expect(obj.OwnerReferences[0].Name).To(Equal(storageQuotaName))
						Expect(obj.OwnerReferences[0].Controller).To(Equal(ptr.To(true)))
					})

					It("does not create a StoragePolicyUsage for a VolumeAttributesClass of another policy", func() {
						Expect(err).ToNot(HaveOccurred())

						_, err := getSPU(spqutil.StoragePolicyUsageNameForVMVAC(otherVACName))
						Expect(apierrors.IsNotFound(err)).To(BeTrue())
					})

					When("the VMSnapshots feature flag is enabled", func() {
						BeforeEach(func() {
							vmSnapshots = true
						})

						It("creates the snapshot StoragePolicyUsage only for the StorageClass", func() {
							Expect(err).ToNot(HaveOccurred())

							_, err := getSPU(spqutil.StoragePolicyUsageNameForVMSnapshot(storageClassName))
							Expect(err).ToNot(HaveOccurred())

							// The usage of snapshots is still reported per
							// StorageClass.
							_, err = getSPU("vac-" + vacName + "-vmsnapshot-usage")
							Expect(apierrors.IsNotFound(err)).To(BeTrue())
						})
					})

					When("the StoragePolicyUsage for the VolumeAttributesClass already exists", func() {
						BeforeEach(func() {
							withObjects = append(withObjects, &spqv1.StoragePolicyUsage{
								ObjectMeta: metav1.ObjectMeta{
									Namespace: namespace,
									Name:      spqutil.StoragePolicyUsageNameForVMVAC(vacName),
								},
								Spec: spqv1.StoragePolicyUsageSpec{
									StoragePolicyId:           storagePolicyID,
									VolumeAttributesClassName: vacName,
								},
								Status: spqv1.StoragePolicyUsageStatus{
									ResourceTypeLevelQuotaUsage: &spqv1.QuotaUsageDetails{
										Used: ptr.To(resource.MustParse("10Gi")),
									},
								},
							})
						})

						It("patches the spec and keeps the reported usage", func() {
							Expect(err).ToNot(HaveOccurred())

							obj, err := getSPU(spqutil.StoragePolicyUsageNameForVMVAC(vacName))
							Expect(err).ToNot(HaveOccurred())
							Expect(obj.Spec.ResourceKind).To(Equal(spqutil.VirtualMachineKind))
							Expect(obj.Spec.CABundle).To(Equal([]byte(caBundle)))
							Expect(obj.Status.ResourceTypeLevelQuotaUsage).ToNot(BeNil())
							Expect(obj.Status.ResourceTypeLevelQuotaUsage.Used).To(
								Equal(ptr.To(resource.MustParse("10Gi"))))
						})
					})
				})

				// The VolumeAttributesClassName is mutable, so a value could be set
				// on the StoragePolicyUsage of a StorageClass, which would no
				// longer be recognized as keyed by it.
				When("the StoragePolicyUsage of the StorageClass has a stale VolumeAttributesClassName", func() {
					var names []string

					BeforeEach(func() {
						vmSnapshots = true

						names = []string{
							spqutil.StoragePolicyUsageNameForVM(storageClassName),
							spqutil.StoragePolicyUsageNameForVMSnapshot(storageClassName),
						}
						extensionNames := []string{
							spqutil.StoragePolicyQuotaVMExtensionName,
							spqutil.StoragePolicyQuotaVMSnapshotExtensionName,
						}
						for i := range names {
							withObjects = append(withObjects, &spqv1.StoragePolicyUsage{
								ObjectMeta: metav1.ObjectMeta{
									Namespace: namespace,
									Name:      names[i],
								},
								Spec: spqv1.StoragePolicyUsageSpec{
									StoragePolicyId:           storagePolicyID,
									StorageClassName:          storageClassName,
									VolumeAttributesClassName: "stale-vac",
									ResourceExtensionName:     extensionNames[i],
								},
							})
						}
					})

					assertCleared := func() {
						Expect(err).ToNot(HaveOccurred())

						for _, name := range names {
							obj, err := getSPU(name)
							Expect(err).ToNot(HaveOccurred())
							Expect(obj.Spec.StorageClassName).To(Equal(storageClassName), name)
							Expect(obj.Spec.VolumeAttributesClassName).To(BeEmpty(), name)
						}
					}

					When("the StoragePolicyMutability feature flag is disabled", func() {
						It("clears it for the VM and the snapshot usage", assertCleared)
					})

					When("the StoragePolicyMutability feature flag is enabled", func() {
						BeforeEach(func() {
							mutability = true
						})

						It("clears it for the VM and the snapshot usage", assertCleared)
					})
				})
			})

			When("a StoragePolicyUsage resource does exist", func() {
				var dst *spqv1.StoragePolicyUsage

				BeforeEach(func() {
					dst = &spqv1.StoragePolicyUsage{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespace,
							Name:      spqutil.StoragePolicyUsageNameForVM(storageClassName),
						},
						Spec: spqv1.StoragePolicyUsageSpec{
							StoragePolicyId: storagePolicyID,
						},
					}
					withObjects = append(withObjects, dst)
				})

				When("the resource does not have a controller reference", func() {
					It("patches the resource", func() {
						assertStoragePolicyUsage(err)
					})
				})
				When("the resource does have a controller reference", func() {
					When("it is not the StoragePolicyQuota", func() {
						BeforeEach(func() {
							dst.ObjectMeta.OwnerReferences = []metav1.OwnerReference{
								{
									APIVersion:         vmopv1.GroupName,
									Kind:               spqutil.VirtualMachineKind,
									Name:               "my-vm",
									UID:                types.UID("1234"),
									Controller:         ptr.To(true),
									BlockOwnerDeletion: ptr.To(true),
								},
							}
						})
						It("returns an error", func() {
							Expect(err).To(HaveOccurred())
							Expect(err).To(MatchError(fmt.Sprintf(
								"failed to CreateOrPatch SPU %s: Object %s/%s is already owned by another %s controller %s",
								dst.Name,
								dst.Namespace,
								dst.Name,
								spqutil.VirtualMachineKind,
								"my-vm")))
						})
					})
					When("it is the StoragePolicyQuota", func() {
						BeforeEach(func() {
							dst.ObjectMeta.OwnerReferences = []metav1.OwnerReference{
								{
									APIVersion:         spqv1.GroupVersion.String(),
									Kind:               spqutil.StoragePolicyQuotaKind,
									Name:               storageQuotaName,
									UID:                storagePolicyQuota.UID,
									Controller:         ptr.To(true),
									BlockOwnerDeletion: ptr.To(true),
								},
							}
						})
						It("patches the resource", func() {
							assertStoragePolicyUsage(err)
						})
					})
				})
			})

			When("a VMSnapshot StoragePolicyUsage resource does exist but with wrong extension name", func() {
				var dst *spqv1.StoragePolicyUsage
				BeforeEach(func() {
					By("VMSnapshot feature flag is enabled")
					enableFeatureFunc = func(ctx *builder.UnitTestContextForController) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMSnapshots = true
						})
					}

					By("Create SPU for snapshot with wrong extension name")
					dst = &spqv1.StoragePolicyUsage{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespace,
							Name:      spqutil.StoragePolicyUsageNameForVMSnapshot(storageClassName),
							OwnerReferences: []metav1.OwnerReference{
								{
									APIVersion:         spqv1.GroupVersion.String(),
									Kind:               spqutil.StoragePolicyQuotaKind,
									Name:               storageQuotaName,
									UID:                storagePolicyQuota.UID,
									Controller:         ptr.To(true),
									BlockOwnerDeletion: ptr.To(true),
								},
							},
						},
						Spec: spqv1.StoragePolicyUsageSpec{
							StoragePolicyId:       storagePolicyID,
							ResourceExtensionName: spqutil.StoragePolicyQuotaVMExtensionName, // Wrong extension name.
						},
					}
					withObjects = append(withObjects, dst)
				})

				JustBeforeEach(func() {
					Expect(pkgcfg.FromContext(ctx).Features.VMSnapshots).To(BeTrue())
				})

				It("recreates VirtualMachineSnapshot with correct resourceExtensionName", func() {
					assertStoragePolicyUsage(err)
				})
			})
		})

		When("Object not found", func() {
			Context("name is invalid", func() {
				BeforeEach(func() {
					name = "invalid"
				})
				It("ignores the error", func() {
					Expect(err).ToNot(HaveOccurred())
				})
			})
			Context("namespace is invalid", func() {
				BeforeEach(func() {
					namespace = "invalid"
				})
				It("ignores the error", func() {
					Expect(err).ToNot(HaveOccurred())
				})
			})
		})

		When("Unable to get CABundle; annotation is missing", func() {
			BeforeEach(func() {
				validatingWebhookConfiguration.Webhooks = []admissionv1.ValidatingWebhook{}
			})

			It("returns an error", func() {
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("unable to get annotation"))
			})
		})
	})
}
