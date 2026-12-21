// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package spq_test

import (
	"context"
	"errors"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	spqv1 "github.com/vmware-tanzu/vm-operator/external/storage-policy-quota/api/v1alpha3"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	spqutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/spq"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = DescribeTable("StoragePolicyUsageName",
	func(s string, expected string) {
		Ω(spqutil.StoragePolicyUsageNameForVM(s)).Should(Equal(expected))
	},
	Entry("empty input", "", "-vm-usage"),
	Entry("non-empty-input", "my-class", "my-class-vm-usage"),
)

var _ = DescribeTable("StoragePolicyUsageName",
	func(s string, expected string) {
		Ω(spqutil.StoragePolicyUsageNameForVMSnapshot(s)).Should(Equal(expected))
	},
	Entry("empty input", "", "-vmsnapshot-usage"),
	Entry("non-empty-input", "my-class", "my-class-vmsnapshot-usage"),
)

var _ = Describe("IsStoragePolicyInNamespace", func() {
	var (
		ctx         context.Context
		client      ctrlclient.Client
		withObjects []ctrlclient.Object
		withFuncs   interceptor.Funcs
		namespace   string
		name        string
		policyID    string
		ok          bool
		err         error
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContext()
		namespace = defaultNamespace
		name = myStorageClass
		policyID = sc1PolicyID
		withFuncs = interceptor.Funcs{}
		withObjects = []ctrlclient.Object{
			&corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					Name: namespace,
				},
			},
		}
	})

	JustBeforeEach(func() {
		client = builder.NewFakeClientWithInterceptors(
			withFuncs, withObjects...)
		ok, err = spqutil.IsStoragePolicyInNamespace(
			ctx, client, name, policyID, namespace)
	})

	When("FSS_PODVMONSTRETCHEDSUPERVISOR is disabled", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.PodVMOnStretchedSupervisor = false
			})
		})
		When("listing resource quotas returns an error", func() {
			BeforeEach(func() {
				withFuncs.List = func(
					ctx context.Context,
					client ctrlclient.WithWatch,
					list ctrlclient.ObjectList,
					opts ...ctrlclient.ListOption) error {

					if _, ok := list.(*corev1.ResourceQuotaList); ok {
						return errors.New(fakeString)
					}

					return client.List(ctx, list, opts...)
				}
			})
			It("should return an error", func() {
				Expect(err).To(MatchError(fakeString))
				Expect(ok).To(BeFalse())
			})
		})
		When("there is a match", func() {
			BeforeEach(func() {
				withObjects = append(
					withObjects,
					&corev1.ResourceQuota{
						ObjectMeta: metav1.ObjectMeta{
							Namespace:    namespace,
							GenerateName: "fake-",
						},
						Spec: corev1.ResourceQuotaSpec{
							Hard: corev1.ResourceList{
								corev1.ResourceName(name + ".storageclass.storage.k8s.io/fake"): resource.MustParse("10Gi"),
							},
						},
					},
				)
			})
			It("should return true", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeTrue())
			})
		})
		When("there is not a match", func() {
			It("should return false", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeFalse())
			})
		})
	})

	When("FSS_PODVMONSTRETCHEDSUPERVISOR is enabled", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.PodVMOnStretchedSupervisor = true
			})
		})
		When("listing storage classes returns an error", func() {
			BeforeEach(func() {
				withFuncs.List = func(
					ctx context.Context,
					client ctrlclient.WithWatch,
					list ctrlclient.ObjectList,
					opts ...ctrlclient.ListOption) error {

					if _, ok := list.(*spqv1.StoragePolicyQuotaList); ok {
						return errors.New(fakeString)
					}

					return client.List(ctx, list, opts...)
				}
			})
			It("should return an error", func() {
				Expect(err).To(MatchError(fakeString))
				Expect(ok).To(BeFalse())
			})
		})
		When("there is a match", func() {
			BeforeEach(func() {
				withObjects = append(
					withObjects,
					&spqv1.StoragePolicyQuota{
						ObjectMeta: metav1.ObjectMeta{
							Namespace:    namespace,
							GenerateName: "fake-",
						},
						Spec: spqv1.StoragePolicyQuotaSpec{
							StoragePolicyId: sc1PolicyID,
						},
					},
				)
			})
			It("should return true", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeTrue())
			})
		})
		When("there is not a match", func() {
			It("should return false", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeFalse())
			})
		})
	})
})

var _ = Describe("GetStorageClassInNamespace", func() {
	var (
		ctx         context.Context
		client      ctrlclient.Client
		withObjects []ctrlclient.Object
		withFuncs   interceptor.Funcs
		namespace   string
		name        string
		inName      string
		obj         storagev1.StorageClass
		err         error
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContext()
		namespace = defaultNamespace
		name = myStorageClass
		inName = name
		withFuncs = interceptor.Funcs{}
		withObjects = []ctrlclient.Object{
			&corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					Name: namespace,
				},
			},
			&storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{
					Name: name,
				},
				Parameters: map[string]string{
					"storagePolicyID": sc1PolicyID,
				},
			},
		}
	})

	JustBeforeEach(func() {
		client = builder.NewFakeClientWithInterceptors(
			withFuncs, withObjects...)

		obj, err = spqutil.GetStorageClassInNamespace(
			ctx, client, namespace, inName)
	})

	When("storage class does not exist", func() {
		BeforeEach(func() {
			inName = fakeString
		})
		It("should return NotFound", func() {
			Expect(err).To(HaveOccurred())
			Expect(apierrors.IsNotFound(err)).To(BeTrue())
			Expect(obj).To(BeZero())
		})
	})

	When("storage class does exist", func() {
		When("FSS_PODVMONSTRETCHEDSUPERVISOR is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.PodVMOnStretchedSupervisor = true
				})
			})
			When("listing storage policy quotas returns an error", func() {
				BeforeEach(func() {
					withFuncs.List = func(
						ctx context.Context,
						client ctrlclient.WithWatch,
						list ctrlclient.ObjectList,
						opts ...ctrlclient.ListOption) error {

						if _, ok := list.(*spqv1.StoragePolicyQuotaList); ok {
							return errors.New(fakeString)
						}

						return client.List(ctx, list, opts...)
					}
				})
				It("should return an error", func() {
					Expect(err).To(MatchError(fakeString))
					Expect(obj).To(BeZero())
				})
			})
			When("there is a match", func() {
				BeforeEach(func() {
					withObjects = append(
						withObjects,
						&spqv1.StoragePolicyQuota{
							ObjectMeta: metav1.ObjectMeta{
								Namespace:    namespace,
								GenerateName: "fake-",
							},
							Spec: spqv1.StoragePolicyQuotaSpec{
								StoragePolicyId: sc1PolicyID,
							},
						},
					)
				})
				It("should return the storage class", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(obj.Name).To(Equal(name))
				})
			})
			When("there is not a match", func() {
				It("should return NotFoundInNamespace", func() {
					Expect(err).To(HaveOccurred())
					Expect(err).To(MatchError(spqutil.NotFoundInNamespace{Namespace: namespace, StorageClass: name}))
					Expect(obj).To(BeZero())
				})
			})
		})
	})
})

var _ = Describe("NotFoundInNamespace", func() {
	err := spqutil.NotFoundInNamespace{
		Namespace:    fakeString,
		StorageClass: myStorageClass,
	}
	Context("Error", func() {
		It("should return the expected string", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(Equal("Storage policy is not associated with the namespace fake"))
		})
	})
	Context("String", func() {
		It("should return the expected string", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.String()).To(Equal("Storage policy is not associated with the namespace fake"))
		})
	})
})

var _ = Describe("GetStorageClassesForPolicyQuota", func() {
	var (
		ctx         context.Context
		client      ctrlclient.Client
		withObjects []ctrlclient.Object
		withFuncs   interceptor.Funcs
		namespace   string
		name        string
		ok          bool
		err         error
		sqp         *spqv1.StoragePolicyQuota
		sc          []storagev1.StorageClass
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContext()
		namespace = defaultNamespace
		name = myStorageClass
		withFuncs = interceptor.Funcs{}
		withObjects = []ctrlclient.Object{
			&corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					Name: namespace,
				},
			},
			&storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{
					Name: name,
				},
				Parameters: map[string]string{
					"storagePolicyID": sc1PolicyID,
				},
			},
			&storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{
					Name: name + "-other",
				},
				Parameters: map[string]string{
					"storagePolicyID": sc1PolicyID + "-other",
				},
			},
		}

		sqp = &spqv1.StoragePolicyQuota{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: namespace,
				Name:      name + "-storagepolicyquota",
			},
			Spec: spqv1.StoragePolicyQuotaSpec{
				StoragePolicyId: sc1PolicyID,
			},
		}
	})

	JustBeforeEach(func() {
		client = builder.NewFakeClientWithInterceptors(withFuncs, withObjects...)
		sc, err = spqutil.GetStorageClassesForPolicyQuota(ctx, client, sqp)
	})

	When("listing storage classes returns an error", func() {
		BeforeEach(func() {
			withFuncs.List = func(
				ctx context.Context,
				client ctrlclient.WithWatch,
				list ctrlclient.ObjectList,
				opts ...ctrlclient.ListOption) error {

				if _, ok := list.(*storagev1.StorageClassList); ok {
					return errors.New(fakeString)
				}

				return client.List(ctx, list, opts...)
			}
		})

		It("should return an error", func() {
			Expect(err).To(MatchError(fakeString))
			Expect(ok).To(BeFalse())
			Expect(sc).To(BeEmpty())
		})
	})

	When("storage class is not part of policy quota", func() {
		BeforeEach(func() {
			sqp.Spec.StoragePolicyId = "some-other-policy-id"
		})

		It("should not return storage class", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(sc).To(BeEmpty())
		})
	})

	When("storage class is a part of policy quota", func() {
		It("should return storage class", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(sc).To(HaveLen(1))
			Expect(sc[0].Name).To(Equal(name))
		})
	})
})

var _ = Describe("GetStorageClassesForPolicy", func() {
	var (
		ctx         context.Context
		client      ctrlclient.Client
		withObjects []ctrlclient.Object
		withFuncs   interceptor.Funcs
		namespace   string
		inPolicyID  string
		sc1Name     string
		sc2Name     string
		obj         []storagev1.StorageClass
		err         error
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContext()
		namespace = defaultNamespace
		inPolicyID = sc1PolicyID
		sc1Name = "my-storage-class-1"
		sc2Name = "my-storage-class-2"
		withFuncs = interceptor.Funcs{}
		withObjects = []ctrlclient.Object{
			&corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					Name: namespace,
				},
			},
		}
	})

	JustBeforeEach(func() {
		withObjects = append(
			withObjects,
			&storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{
					Name: sc1Name,
				},
				Parameters: map[string]string{
					"storagePolicyID": sc1PolicyID,
				},
			},
			&storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{
					Name: sc2Name,
				},
				Parameters: map[string]string{
					"storagePolicyID": sc2PolicyID,
				},
			},
		)

		client = builder.NewFakeClientWithInterceptors(
			withFuncs, withObjects...)

		obj, err = spqutil.GetStorageClassesForPolicy(
			ctx, client, namespace, inPolicyID)
	})

	When("policy id does not exist", func() {
		BeforeEach(func() {
			inPolicyID = fakeString
		})
		It("should return an empty list", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(obj).To(BeEmpty())
		})
	})

	When("storage classes are available", func() {
		When("FSS_PODVMONSTRETCHEDSUPERVISOR is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.PodVMOnStretchedSupervisor = true
				})
			})
			When("listing storage classes returns an error", func() {
				BeforeEach(func() {
					withFuncs.List = func(
						ctx context.Context,
						client ctrlclient.WithWatch,
						list ctrlclient.ObjectList,
						opts ...ctrlclient.ListOption) error {

						if _, ok := list.(*storagev1.StorageClassList); ok {
							return errors.New(fakeString)
						}

						return client.List(ctx, list, opts...)
					}
				})
				It("should return an error", func() {
					Expect(err).To(MatchError(fakeString))
					Expect(obj).To(BeZero())
				})
			})
			When("listing storage policy quotas returns an error", func() {
				BeforeEach(func() {
					withFuncs.List = func(
						ctx context.Context,
						client ctrlclient.WithWatch,
						list ctrlclient.ObjectList,
						opts ...ctrlclient.ListOption) error {

						if _, ok := list.(*spqv1.StoragePolicyQuotaList); ok {
							return errors.New(fakeString)
						}

						return client.List(ctx, list, opts...)
					}
				})
				It("should return an error", func() {
					Expect(err).To(MatchError(fakeString))
					Expect(obj).To(BeZero())
				})
			})
			When("there is a match", func() {
				BeforeEach(func() {
					withObjects = append(
						withObjects,
						&spqv1.StoragePolicyQuota{
							ObjectMeta: metav1.ObjectMeta{
								Namespace:    namespace,
								GenerateName: "fake-",
							},
							Spec: spqv1.StoragePolicyQuotaSpec{
								StoragePolicyId: sc1PolicyID,
							},
						},
					)
				})
				It("should return the storage class", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(obj).To(HaveLen(1))
					Expect(obj[0].Name).To(Equal(sc1Name))
				})
			})
			When("there are multiple matches", func() {
				const newPolicyID = "my-new-policy-id"

				BeforeEach(func() {
					inPolicyID = newPolicyID

					withObjects = append(
						withObjects,
						&storagev1.StorageClass{
							ObjectMeta: metav1.ObjectMeta{
								Name: sc1Name + "-new",
							},
							Parameters: map[string]string{
								"storagePolicyID": newPolicyID,
							},
						},
						&storagev1.StorageClass{
							ObjectMeta: metav1.ObjectMeta{
								Name: sc2Name + "-new",
							},
							Parameters: map[string]string{
								"storagePolicyID": newPolicyID,
							},
						},
						&spqv1.StoragePolicyQuota{
							ObjectMeta: metav1.ObjectMeta{
								Namespace:    namespace,
								GenerateName: "fake-",
							},
							Spec: spqv1.StoragePolicyQuotaSpec{
								StoragePolicyId: newPolicyID,
							},
						},
					)
				})
				It("should return the storage classes", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(obj).To(HaveLen(2))
					Expect(obj[0].Name).To(Equal(sc1Name + "-new"))
					Expect(obj[1].Name).To(Equal(sc2Name + "-new"))
				})
			})
			When("there is not a match", func() {
				It("should return an empty list", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(obj).To(BeEmpty())
				})
			})
		})
	})
})

var _ = Describe("GetWebhookCABundle", func() {
	var (
		ctx         context.Context
		client      ctrlclient.Client
		withObjects []ctrlclient.Object
		withFuncs   interceptor.Funcs
		namespace   string
		config      *admissionv1.ValidatingWebhookConfiguration
		secret      *corev1.Secret
		caBundle    []byte
		err         error
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContext()
		namespace = defaultNamespace
		withFuncs = interceptor.Funcs{}
		withObjects = []ctrlclient.Object{
			&corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					Name: namespace,
				},
			},
		}

		secret = &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "vmware-system-vmop-serving-cert",
				Namespace: namespace,
			},
			Data: map[string][]byte{
				"ca.crt": []byte("fake-ca-bundle"),
			},
		}

		config = &admissionv1.ValidatingWebhookConfiguration{
			ObjectMeta: metav1.ObjectMeta{
				Name: pkgconst.ValidatingWebhookConfigurationName,
				Annotations: map[string]string{
					"cert-manager.io/inject-ca-from": fmt.Sprintf("%s/vmware-system-vmop-serving-cert", namespace),
				},
			},
			Webhooks: []admissionv1.ValidatingWebhook{},
		}
	})

	JustBeforeEach(func() {
		withObjects = append(withObjects, config, secret)

		client = builder.NewFakeClientWithInterceptors(withFuncs, withObjects...)

		caBundle, err = spqutil.GetWebhookCABundle(ctx, client)
	})

	When("webhooks exists and contains CA Bundle", func() {
		BeforeEach(func() {
			config.Webhooks = []admissionv1.ValidatingWebhook{
				{
					ClientConfig: admissionv1.WebhookClientConfig{
						CABundle: []byte("fake-ca-bundle"),
					},
				},
			}
		})

		It("should return the CA bundle", func() {
			Expect(err).NotTo(HaveOccurred())
			Expect(caBundle).To(Equal(config.Webhooks[0].ClientConfig.CABundle))
		})
	})

	When("webhooks does not exist", func() {
		It("should return the CA bundle from the secret", func() {
			Expect(err).NotTo(HaveOccurred())
			Expect(caBundle).To(Equal(secret.Data["ca.crt"]))
		})
	})

	When("ValidatingWebhookConfiguration is not found", func() {
		errMsg := `validatingwebhookconfigurations.admissionregistration.k8s.io "vmware-system-vmop-validating-webhook-configuration" not found`

		BeforeEach(func() {
			config = &admissionv1.ValidatingWebhookConfiguration{}
		})

		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring(errMsg))
		})
	})

	When("certificate annotation is not present", func() {
		BeforeEach(func() {
			delete(config.Annotations, "cert-manager.io/inject-ca-from")
		})

		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("unable to get annotation for key"))
		})
	})

	When("certificate annotation is present with empty value", func() {
		BeforeEach(func() {
			config.Annotations["cert-manager.io/inject-ca-from"] = ""
		})

		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("unable to get annotation for key"))
		})
	})

	When("certificate annotation is present and missing namespace", func() {
		BeforeEach(func() {
			config.Annotations["cert-manager.io/inject-ca-from"] = "vmware-system-vmop-serving-cert"
		})

		It("should not return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("unable to get namespace and name for key"))
		})
	})

	When("certificate Secret is not found", func() {
		BeforeEach(func() {
			secret.Name = "fake"
		})

		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring(`secrets "vmware-system-vmop-serving-cert" not found`))
		})
	})

	When("secret is missing ca.crt", func() {
		BeforeEach(func() {
			delete(secret.Data, "ca.crt")
		})

		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("unable to get CA bundle from secret"))
		})
	})

	When("ca.crt is empty", func() {
		BeforeEach(func() {
			secret.Data["ca.crt"] = []byte("")
		})

		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("unable to get CA bundle from secret"))
		})
	})
})

var _ = Describe("ValidatingWebhookConfigurationToStoragePolicyQuotaMapper", func() {
	var (
		ctx       context.Context
		objects   []ctrlclient.Object
		webhook   *admissionv1.ValidatingWebhookConfiguration
		listCalls int
		listError error
		requests  []reconcile.Request
	)
	BeforeEach(func() {
		ctx = pkgcfg.NewContextWithDefaultConfig()
		listCalls = 0
		listError = nil
		webhook = &admissionv1.ValidatingWebhookConfiguration{
			ObjectMeta: metav1.ObjectMeta{Name: pkgconst.ValidatingWebhookConfigurationName},
		}
		// No usages or CA source are needed to enqueue a quota. Include the same
		// quota name in different namespaces to verify keys retain their scope.
		objects = []ctrlclient.Object{
			&spqv1.StoragePolicyQuota{ObjectMeta: metav1.ObjectMeta{Name: "quota", Namespace: "namespace-a"}},
			&spqv1.StoragePolicyQuota{ObjectMeta: metav1.ObjectMeta{Name: "quota", Namespace: "namespace-b"}},
			&spqv1.StoragePolicyQuota{ObjectMeta: metav1.ObjectMeta{Name: "other-quota", Namespace: "namespace-b"}},
		}
	})
	JustBeforeEach(func() {
		client := builder.NewFakeClientWithInterceptors(interceptor.Funcs{
			Get: func(context.Context, ctrlclient.WithWatch, ctrlclient.ObjectKey,
				ctrlclient.Object, ...ctrlclient.GetOption) error {
				Fail("the mapper must leave CA lookup to quota reconciliation")
				return nil
			},
			List: func(ctx context.Context, c ctrlclient.WithWatch, list ctrlclient.ObjectList,
				opts ...ctrlclient.ListOption) error {
				Expect(list).To(BeAssignableToTypeOf(&spqv1.StoragePolicyQuotaList{}),
					"the mapper must not list usages")
				listCalls++
				if listError != nil {
					return listError
				}
				return c.List(ctx, list, opts...)
			},
		}, objects...)
		requests = spqutil.ValidatingWebhookConfigurationToStoragePolicyQuotaMapper(client)(ctx, webhook)
	})
	It("fans out to every quota without inspecting usages or CA sources", func() {
		Expect(listCalls).To(Equal(1))
		Expect(requests).To(ConsistOf(
			reconcile.Request{NamespacedName: ctrlclient.ObjectKey{Name: "quota", Namespace: "namespace-a"}},
			reconcile.Request{NamespacedName: ctrlclient.ObjectKey{Name: "quota", Namespace: "namespace-b"}},
			reconcile.Request{NamespacedName: ctrlclient.ObjectKey{Name: "other-quota", Namespace: "namespace-b"}},
		))
	})
	When("the configuration is unrelated", func() {
		BeforeEach(func() { webhook.Name = "unrelated" })
		It("does not list quotas or enqueue requests", func() {
			Expect(listCalls).To(BeZero())
			Expect(requests).To(BeEmpty())
		})
	})
	When("no quotas exist", func() {
		BeforeEach(func() { objects = nil })
		It("does not enqueue requests", func() { Expect(requests).To(BeEmpty()) })
	})
	When("listing quotas fails", func() {
		BeforeEach(func() { listError = errors.New("quota list failed") })
		It("does not enqueue incomplete requests", func() { Expect(requests).To(BeEmpty()) })
	})
})

var _ = DescribeTable("StoragePolicyUsageNameForVMVAC",
	func(s string, expected string) {
		Ω(spqutil.StoragePolicyUsageNameForVMVAC(s)).Should(Equal(expected))
	},
	Entry("empty input", "", "vac--vm-usage"),
	Entry("non-empty-input", "my-class", "vac-my-class-vm-usage"),
)

var _ = Describe("GetVolumeAttributesClassesForPolicyQuota", func() {
	const policyID = "my-policy-id"

	var (
		withObjects []ctrlclient.Object
		withFuncs   interceptor.Funcs
		quota       *spqv1.StoragePolicyQuota
		vacs        []storagev1.VolumeAttributesClass
		err         error
	)

	BeforeEach(func() {
		withFuncs = interceptor.Funcs{}
		withObjects = []ctrlclient.Object{
			&storagev1.VolumeAttributesClass{
				ObjectMeta: metav1.ObjectMeta{Name: "vac-1"},
				DriverName: "fake",
				Parameters: map[string]string{"storagePolicyID": policyID},
			},
			&storagev1.VolumeAttributesClass{
				ObjectMeta: metav1.ObjectMeta{Name: "vac-2"},
				DriverName: "fake",
				Parameters: map[string]string{"storagePolicyID": policyID},
			},
			&storagev1.VolumeAttributesClass{
				ObjectMeta: metav1.ObjectMeta{Name: "vac-other-policy"},
				DriverName: "fake",
				Parameters: map[string]string{"storagePolicyID": "other-policy"},
			},
			&storagev1.VolumeAttributesClass{
				ObjectMeta: metav1.ObjectMeta{Name: "vac-without-policy"},
				DriverName: "fake",
			},
			// A StorageClass that uses the policy must not be returned.
			&storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{Name: "my-sc"},
				Parameters: map[string]string{"storagePolicyID": policyID},
			},
		}
		quota = &spqv1.StoragePolicyQuota{
			ObjectMeta: metav1.ObjectMeta{Namespace: "my-ns", Name: "my-quota"},
			Spec:       spqv1.StoragePolicyQuotaSpec{StoragePolicyId: policyID},
		}
	})

	JustBeforeEach(func() {
		vacs, err = spqutil.GetVolumeAttributesClassesForPolicyQuota(
			context.Background(),
			builder.NewFakeClientWithInterceptors(withFuncs, withObjects...),
			quota)
	})

	When("listing volume attributes classes returns an error", func() {
		BeforeEach(func() {
			withFuncs.List = func(
				ctx context.Context,
				c ctrlclient.WithWatch,
				list ctrlclient.ObjectList,
				opts ...ctrlclient.ListOption) error {

				if _, ok := list.(*storagev1.VolumeAttributesClassList); ok {
					return errors.New("fake")
				}
				return c.List(ctx, list, opts...)
			}
		})
		It("returns the error", func() {
			Expect(err).To(MatchError("fake"))
			Expect(vacs).To(BeEmpty())
		})
	})

	When("volume attributes classes use the policy of the quota", func() {
		It("returns only those classes", func() {
			Expect(err).ToNot(HaveOccurred())
			names := make([]string, len(vacs))
			for i := range vacs {
				names[i] = vacs[i].Name
			}
			Expect(names).To(ConsistOf("vac-1", "vac-2"))
		})
	})

	When("no volume attributes class uses the policy of the quota", func() {
		BeforeEach(func() {
			quota.Spec.StoragePolicyId = "some-other-policy-id"
		})
		It("returns no classes", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(vacs).To(BeEmpty())
		})
	})
})

var _ = Describe("VolumeAttributesClassToStoragePolicyQuotaMapper", func() {
	const policyID = "my-policy-id"

	var (
		ctx       context.Context
		objects   []ctrlclient.Object
		vac       ctrlclient.Object
		listError error
		requests  []reconcile.Request
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContextWithDefaultConfig()
		listError = nil
		vac = &storagev1.VolumeAttributesClass{
			ObjectMeta: metav1.ObjectMeta{Name: "my-vac"},
			DriverName: "fake",
			Parameters: map[string]string{"storagePolicyID": policyID},
		}
		// Include the same quota name in different namespaces to verify the
		// keys retain their scope.
		objects = []ctrlclient.Object{
			&spqv1.StoragePolicyQuota{
				ObjectMeta: metav1.ObjectMeta{Name: "quota", Namespace: "namespace-a"},
				Spec:       spqv1.StoragePolicyQuotaSpec{StoragePolicyId: policyID},
			},
			&spqv1.StoragePolicyQuota{
				ObjectMeta: metav1.ObjectMeta{Name: "quota", Namespace: "namespace-b"},
				Spec:       spqv1.StoragePolicyQuotaSpec{StoragePolicyId: policyID},
			},
			&spqv1.StoragePolicyQuota{
				ObjectMeta: metav1.ObjectMeta{Name: "other-policy", Namespace: "namespace-b"},
				Spec:       spqv1.StoragePolicyQuotaSpec{StoragePolicyId: "other-policy-id"},
			},
		}
	})

	JustBeforeEach(func() {
		client := builder.NewFakeClientWithInterceptors(interceptor.Funcs{
			List: func(ctx context.Context, c ctrlclient.WithWatch, list ctrlclient.ObjectList,
				opts ...ctrlclient.ListOption) error {
				if listError != nil {
					return listError
				}
				return c.List(ctx, list, opts...)
			},
		}, objects...)
		requests = spqutil.VolumeAttributesClassToStoragePolicyQuotaMapper(client)(ctx, vac)
	})

	It("enqueues only the quotas that use the policy of the class", func() {
		Expect(requests).To(ConsistOf(
			reconcile.Request{NamespacedName: ctrlclient.ObjectKey{Name: "quota", Namespace: "namespace-a"}},
			reconcile.Request{NamespacedName: ctrlclient.ObjectKey{Name: "quota", Namespace: "namespace-b"}},
		))
	})

	When("the class does not have a policy", func() {
		BeforeEach(func() {
			vac.(*storagev1.VolumeAttributesClass).Parameters = nil
		})
		It("does not enqueue requests", func() {
			Expect(requests).To(BeEmpty())
		})
	})

	When("the object is not a volume attributes class", func() {
		BeforeEach(func() {
			vac = &storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{Name: "my-sc"},
				Parameters: map[string]string{"storagePolicyID": policyID},
			}
		})
		It("does not enqueue requests", func() {
			Expect(requests).To(BeEmpty())
		})
	})

	When("no quota uses the policy of the class", func() {
		BeforeEach(func() {
			vac.(*storagev1.VolumeAttributesClass).Parameters["storagePolicyID"] = "unused-policy"
		})
		It("does not enqueue requests", func() {
			Expect(requests).To(BeEmpty())
		})
	})

	When("listing quotas fails", func() {
		BeforeEach(func() {
			listError = errors.New("quota list failed")
		})
		It("does not enqueue incomplete requests", func() {
			Expect(requests).To(BeEmpty())
		})
	})
})

var _ = Describe("SyncRequest", func() {
	scRequest := func(name string) spqutil.SyncRequest {
		return spqutil.SyncRequest{
			Namespace: "my-namespace",
			Kind:      spqutil.StorageClassKind,
			Name:      name,
		}
	}
	vacRequest := func(name string) spqutil.SyncRequest { //nolint:unparam // name is a fixture parameter.
		return spqutil.SyncRequest{
			Namespace: "my-namespace",
			Kind:      spqutil.VolumeAttributesClassKind,
			Name:      name,
		}
	}
	usage := func(sc, vac string) *spqv1.StoragePolicyUsage {
		return &spqv1.StoragePolicyUsage{
			Spec: spqv1.StoragePolicyUsageSpec{
				StorageClassName:          sc,
				VolumeAttributesClassName: vac,
			},
		}
	}

	DescribeTable("VMUsageName",
		func(req spqutil.SyncRequest, expected string) {
			Expect(req.VMUsageName()).To(Equal(expected))
		},
		Entry("StorageClass", scRequest("gold"), "gold-vm-usage"),
		Entry("VolumeAttributesClass", vacRequest("gold"), "vac-gold-vm-usage"),
		Entry("an unknown kind is treated as a StorageClass",
			spqutil.SyncRequest{Kind: "Unknown", Name: "gold"}, "gold-vm-usage"),
	)

	DescribeTable("IsKeyOf",
		func(req spqutil.SyncRequest, spu *spqv1.StoragePolicyUsage, expected bool) {
			Expect(req.IsKeyOf(spu)).To(Equal(expected))
		},
		Entry("StorageClass, usage keyed by the StorageClass",
			scRequest("gold"), usage("gold", ""), true),
		Entry("StorageClass, usage keyed by another StorageClass",
			scRequest("gold"), usage("silver", ""), false),
		Entry("StorageClass, usage keyed by a VolumeAttributesClass",
			scRequest("gold"), usage("", "gold"), false),
		Entry("StorageClass, usage keyed by neither",
			scRequest("gold"), usage("", ""), false),
		Entry("VolumeAttributesClass, usage keyed by the VolumeAttributesClass",
			vacRequest("gold"), usage("", "gold"), true),
		Entry("VolumeAttributesClass, usage keyed by another VolumeAttributesClass",
			vacRequest("gold"), usage("", "silver"), false),
		Entry("VolumeAttributesClass, usage keyed by a StorageClass",
			vacRequest("gold"), usage("gold", ""), false),
		Entry("VolumeAttributesClass, usage keyed by neither",
			vacRequest("gold"), usage("", ""), false),
		Entry("an unknown kind is treated as a StorageClass",
			spqutil.SyncRequest{Kind: "Unknown", Name: "gold"}, usage("gold", ""), true),
	)

	Specify("a StorageClass and a VolumeAttributesClass can be named the same, but are not each other's key", func() {
		// The StorageClass vac-gold and the VolumeAttributesClass gold.
		sc, vac := scRequest("vac-gold"), vacRequest("gold")
		Expect(sc.VMUsageName()).To(Equal(vac.VMUsageName()))

		scUsage, vacUsage := usage("vac-gold", ""), usage("", "gold")

		Expect(sc.IsKeyOf(scUsage)).To(BeTrue())
		Expect(sc.IsKeyOf(vacUsage)).To(BeFalse())

		Expect(vac.IsKeyOf(vacUsage)).To(BeTrue())
		Expect(vac.IsKeyOf(scUsage)).To(BeFalse())
	})
})
