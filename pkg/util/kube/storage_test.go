// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package kube_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/internal"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = DescribeTable("GetStoragePolicyIDFromStorageClass",
	func(inPolicyID, expPolicyID, expErr string) {
		obj := storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-storage-class",
			},
		}
		if inPolicyID != "" {
			obj.Parameters = map[string]string{"storagePolicyID": inPolicyID}
		}
		policyID, err := kubeutil.GetStoragePolicyIDFromStorageClass(obj)
		if expErr != "" {
			Expect(err).To(HaveOccurred())
			Expect(err).To(MatchError(expErr))
		} else {
			Expect(policyID).To(Equal(expPolicyID))
		}
	},
	Entry(
		"has policy ID",
		fakeString,
		fakeString,
		""),

	Entry(
		"does not have policy ID",
		"",
		"",
		""),
)

var _ = DescribeTable("GetStoragePolicyIDFromVAC",
	func(inPolicyID, expPolicyID string, expectErr bool) {
		obj := storagev1.VolumeAttributesClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-volume-attributes-class",
			},
		}
		if inPolicyID != "" {
			obj.Parameters = map[string]string{internal.StoragePolicyIDParameter: inPolicyID}
		}
		policyID, err := kubeutil.GetStoragePolicyIDFromVAC(obj)
		if expectErr {
			Expect(err).To(HaveOccurred())
			Expect(err).To(MatchError(kubeutil.ErrMissingParameter{
				ObjectName:    obj.Name,
				ObjectKind:    internal.VolumeAttributesClassKind,
				ParameterName: internal.StoragePolicyIDParameter,
			}))
		} else {
			Expect(err).ToNot(HaveOccurred())
			Expect(policyID).To(Equal(expPolicyID))
		}
	},
	Entry(
		"has policy ID",
		fakeString,
		fakeString,
		false),
	Entry(
		"does not have policy ID",
		"",
		"",
		true),
)

var _ = Describe("GetStoragePolicyID", func() {
	var (
		ctx    context.Context
		client ctrlclient.Client
		vm     vmopv1.VirtualMachine
	)

	BeforeEach(func() {
		ctx = pkgcfg.WithConfig(pkgcfg.Config{
			PodNamespace: fakeString,
		})
		vm = vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "my-vm",
				Namespace: "my-ns",
			},
			Spec: vmopv1.VirtualMachineSpec{},
		}
	})

	When("VM has StorageClass set", func() {
		BeforeEach(func() {
			vm.Spec.StorageClass = "my-storage-class"
		})

		When("StorageClass exists with policy ID", func() {
			BeforeEach(func() {
				sc := storagev1.StorageClass{
					ObjectMeta: metav1.ObjectMeta{Name: "my-storage-class"},
					Parameters: map[string]string{
						internal.StoragePolicyIDParameter: fakeString,
					},
				}
				client = fake.NewClientBuilder().WithObjects(&sc).Build()
			})
			It("returns the policy ID from the StorageClass", func() {
				policyID, err := kubeutil.GetStoragePolicyID(ctx, client, vm)
				Expect(err).ToNot(HaveOccurred())
				Expect(policyID).To(Equal(fakeString))
			})
		})

		When("StorageClass does not exist", func() {
			BeforeEach(func() {
				client = fake.NewClientBuilder().Build()
			})
			It("returns the error from the API", func() {
				_, err := kubeutil.GetStoragePolicyID(ctx, client, vm)
				Expect(err).To(HaveOccurred())
				Expect(apierrors.IsNotFound(err)).To(BeTrue())
			})
		})

		When("StorageClass exists but has no policy ID parameter", func() {
			BeforeEach(func() {
				sc := storagev1.StorageClass{
					ObjectMeta: metav1.ObjectMeta{Name: "my-storage-class"},
					Parameters: map[string]string{},
				}
				client = fake.NewClientBuilder().WithObjects(&sc).Build()
			})
			It("returns ErrMissingParameter", func() {
				_, err := kubeutil.GetStoragePolicyID(ctx, client, vm)
				Expect(err).To(MatchError(kubeutil.ErrMissingParameter{
					ObjectName:    "my-storage-class",
					ObjectKind:    internal.StorageClassKind,
					ParameterName: internal.StoragePolicyIDParameter,
				}))
			})
		})
	})

	When("VM has empty StorageClass and no VolumeAttributesClassName", func() {
		It("returns ErrMissingParameter for missing field", func() {
			client = fake.NewClientBuilder().Build()
			_, err := kubeutil.GetStoragePolicyID(ctx, client, vm)
			Expect(err).To(MatchError(fmt.Errorf("%s object is empty", internal.StorageClassKind)))
		})
	})

	When("VM has VolumeAttributesClassName set", func() {
		BeforeEach(func() {
			vm.Spec.VolumeAttributesClassName = "my-vac"
		})

		When("StoragePolicyMutability feature is disabled", func() {
			It("returns ErrMissingParameter for capability", func() {
				client = fake.NewClientBuilder().Build()
				_, err := kubeutil.GetStoragePolicyID(ctx, client, vm)
				Expect(err).To(MatchError(fmt.Errorf("%s %q object is specified but capability is not enabled", internal.VolumeAttributesClassKind, "my-vac")))
			})
		})

		When("StoragePolicyMutability feature is enabled", func() {
			BeforeEach(func() {
				ctx = pkgcfg.WithConfig(pkgcfg.Config{
					PodNamespace: fakeString,
					Features:     pkgcfg.FeatureStates{StoragePolicyMutability: true},
				})
			})

			When("VolumeAttributesClass exists with policy ID", func() {
				BeforeEach(func() {
					vac := storagev1.VolumeAttributesClass{
						ObjectMeta: metav1.ObjectMeta{Name: "my-vac"},
						Parameters: map[string]string{
							internal.StoragePolicyIDParameter: fakeString,
						},
					}
					client = fake.NewClientBuilder().WithObjects(&vac).Build()
				})
				It("returns the policy ID from the VolumeAttributesClass", func() {
					policyID, err := kubeutil.GetStoragePolicyID(ctx, client, vm)
					Expect(err).ToNot(HaveOccurred())
					Expect(policyID).To(Equal(fakeString))
				})
			})

			When("VolumeAttributesClass does not exist", func() {
				BeforeEach(func() {
					client = fake.NewClientBuilder().Build()
				})
				It("returns the error from the API", func() {
					_, err := kubeutil.GetStoragePolicyID(ctx, client, vm)
					Expect(err).To(HaveOccurred())
					Expect(apierrors.IsNotFound(err)).To(BeTrue())
				})
			})

			When("VolumeAttributesClass exists but has no policy ID parameter", func() {
				BeforeEach(func() {
					vac := storagev1.VolumeAttributesClass{
						ObjectMeta: metav1.ObjectMeta{Name: "my-vac"},
						Parameters: map[string]string{},
					}
					client = fake.NewClientBuilder().WithObjects(&vac).Build()
				})
				It("returns ErrMissingParameter", func() {
					_, err := kubeutil.GetStoragePolicyID(ctx, client, vm)
					Expect(err).To(MatchError(kubeutil.ErrMissingParameter{
						ObjectName:    "my-vac",
						ObjectKind:    internal.VolumeAttributesClassKind,
						ParameterName: internal.StoragePolicyIDParameter,
					}))
				})
			})
		})
	})
})

var _ = Describe("GetVACNamesForStoragePolicyID", func() {
	var (
		ctx       context.Context
		client    ctrlclient.Client
		funcs     interceptor.Funcs
		withObjs  []ctrlclient.Object
		policyID  string
		names     []string
		err       error
		newVAC    func(name string, params map[string]string) *storagev1.VolumeAttributesClass
		policyKey = internal.StoragePolicyIDParameter
	)

	BeforeEach(func() {
		ctx = context.Background()
		funcs = interceptor.Funcs{}
		policyID = uuid.NewString()
		withObjs = nil
		newVAC = func(
			name string,
			params map[string]string) *storagev1.VolumeAttributesClass {

			return &storagev1.VolumeAttributesClass{
				ObjectMeta: metav1.ObjectMeta{Name: name},
				DriverName: "fake",
				Parameters: params,
			}
		}
	})

	JustBeforeEach(func() {
		scheme := runtime.NewScheme()
		Expect(storagev1.AddToScheme(scheme)).To(Succeed())

		client = fake.NewClientBuilder().
			WithObjects(withObjs...).
			WithScheme(scheme).
			WithInterceptorFuncs(funcs).
			Build()

		names, err = kubeutil.GetVACNamesForStoragePolicyID(
			ctx, client, policyID)
	})

	When("there are no VolumeAttributesClasses", func() {
		It("should return no names", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(names).To(BeEmpty())
		})
	})

	When("listing the VolumeAttributesClasses returns an error", func() {
		BeforeEach(func() {
			funcs.List = func(
				ctx context.Context,
				client ctrlclient.WithWatch,
				list ctrlclient.ObjectList,
				opts ...ctrlclient.ListOption) error {

				return apierrors.NewInternalError(errors.New(fakeString))
			}
		})
		It("should return the error", func() {
			Expect(err).To(MatchError(ContainSubstring(fakeString)))
			Expect(names).To(BeEmpty())
		})
	})

	When("one VolumeAttributesClass refers to the policy", func() {
		BeforeEach(func() {
			withObjs = []ctrlclient.Object{
				newVAC("vac-a", map[string]string{policyKey: policyID}),
				newVAC("vac-other", map[string]string{policyKey: uuid.NewString()}),
			}
		})
		It("should return only its name", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(names).To(Equal([]string{"vac-a"}))
		})
	})

	When("several VolumeAttributesClasses refer to the policy", func() {
		BeforeEach(func() {
			withObjs = []ctrlclient.Object{
				newVAC("vac-c", map[string]string{policyKey: policyID}),
				newVAC("vac-a", map[string]string{policyKey: policyID}),
				newVAC("vac-b", map[string]string{policyKey: policyID}),
			}
		})
		It("should return all of the names, sorted", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(names).To(Equal([]string{"vac-a", "vac-b", "vac-c"}))
		})
	})

	When("a VolumeAttributesClass has no storage policy ID", func() {
		BeforeEach(func() {
			withObjs = []ctrlclient.Object{
				newVAC("vac-none", nil),
				newVAC("vac-empty", map[string]string{policyKey: ""}),
			}
		})
		It("should ignore it", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(names).To(BeEmpty())
		})

		When("the provided policy ID is empty", func() {
			BeforeEach(func() {
				policyID = ""
			})
			It("should still not match it", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(names).To(BeEmpty())
			})
		})
	})
})

var _ = Describe("GetStoragePolicyIDAndSource", func() {
	var (
		ctx    context.Context
		client ctrlclient.Client
		vm     vmopv1.VirtualMachine
	)

	BeforeEach(func() {
		ctx = pkgcfg.WithConfig(pkgcfg.Config{
			PodNamespace: fakeString,
			Features:     pkgcfg.FeatureStates{StoragePolicyMutability: true},
		})
		vm = vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "my-vm",
				Namespace: "my-ns",
			},
		}

		sc := storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{Name: "my-storage-class"},
			Parameters: map[string]string{
				internal.StoragePolicyIDParameter: "id-from-storageclass",
			},
		}
		vac := storagev1.VolumeAttributesClass{
			ObjectMeta: metav1.ObjectMeta{Name: "my-vac"},
			Parameters: map[string]string{
				internal.StoragePolicyIDParameter: "id-from-vac",
			},
		}
		client = fake.NewClientBuilder().WithObjects(&sc, &vac).Build()
	})

	When("VM has only a StorageClass", func() {
		BeforeEach(func() {
			vm.Spec.StorageClass = "my-storage-class"
		})
		It("returns the policy ID and the StorageClass as the source", func() {
			policyID, srcPolicyObj, err := kubeutil.GetStoragePolicyIDAndSource(ctx, client, vm)
			Expect(err).ToNot(HaveOccurred())
			Expect(policyID).To(Equal("id-from-storageclass"))
			Expect(srcPolicyObj).To(Equal(kubeutil.StoragePolicySource{
				Kind: internal.StorageClassKind,
				Name: "my-storage-class",
			}))
			Expect(srcPolicyObj.IsVolumeAttributesClass()).To(BeFalse())
		})
	})

	When("VM has only a VolumeAttributesClass", func() {
		BeforeEach(func() {
			vm.Spec.VolumeAttributesClassName = "my-vac"
		})
		It("returns the policy ID and the VolumeAttributesClass as the source", func() {
			policyID, srcPolicyObj, err := kubeutil.GetStoragePolicyIDAndSource(ctx, client, vm)
			Expect(err).ToNot(HaveOccurred())
			Expect(policyID).To(Equal("id-from-vac"))
			Expect(srcPolicyObj).To(Equal(kubeutil.StoragePolicySource{
				Kind: internal.VolumeAttributesClassKind,
				Name: "my-vac",
			}))
			Expect(srcPolicyObj.IsVolumeAttributesClass()).To(BeTrue())
		})
	})

	When("VM has a StorageClass and a VolumeAttributesClass", func() {
		BeforeEach(func() {
			vm.Spec.StorageClass = "my-storage-class"
			vm.Spec.VolumeAttributesClassName = "my-vac"
		})

		It("prefers the VolumeAttributesClass over the StorageClass", func() {
			policyID, srcPolicyObj, err := kubeutil.GetStoragePolicyIDAndSource(ctx, client, vm)
			Expect(err).ToNot(HaveOccurred())
			Expect(policyID).To(Equal("id-from-vac"))
			Expect(srcPolicyObj).To(Equal(kubeutil.StoragePolicySource{
				Kind: internal.VolumeAttributesClassKind,
				Name: "my-vac",
			}))
		})

		When("StoragePolicyMutability feature is disabled", func() {
			BeforeEach(func() {
				ctx = pkgcfg.WithConfig(pkgcfg.Config{
					PodNamespace: fakeString,
				})
			})
			It("returns the capability error and the VolumeAttributesClass as the source", func() {
				policyID, srcPolicyObj, err := kubeutil.GetStoragePolicyIDAndSource(ctx, client, vm)
				Expect(err).To(MatchError(fmt.Errorf("%s %q object is specified but capability is not enabled", internal.VolumeAttributesClassKind, "my-vac")))
				Expect(policyID).To(BeEmpty())
				Expect(srcPolicyObj).To(Equal(kubeutil.StoragePolicySource{
					Kind: internal.VolumeAttributesClassKind,
					Name: "my-vac",
				}))
			})
		})
	})

	When("the referenced VolumeAttributesClass does not exist", func() {
		BeforeEach(func() {
			vm.Spec.VolumeAttributesClassName = "does-not-exist"
		})
		It("returns the API error and the VolumeAttributesClass as the source", func() {
			policyID, srcPolicyObj, err := kubeutil.GetStoragePolicyIDAndSource(ctx, client, vm)
			Expect(apierrors.IsNotFound(err)).To(BeTrue())
			Expect(policyID).To(BeEmpty())
			Expect(srcPolicyObj).To(Equal(kubeutil.StoragePolicySource{
				Kind: internal.VolumeAttributesClassKind,
				Name: "does-not-exist",
			}))
		})
	})

	When("the referenced StorageClass does not exist", func() {
		BeforeEach(func() {
			vm.Spec.StorageClass = "does-not-exist"
		})
		It("returns the API error and the StorageClass as the source", func() {
			policyID, srcPolicyObj, err := kubeutil.GetStoragePolicyIDAndSource(ctx, client, vm)
			Expect(apierrors.IsNotFound(err)).To(BeTrue())
			Expect(policyID).To(BeEmpty())
			Expect(srcPolicyObj).To(Equal(kubeutil.StoragePolicySource{
				Kind: internal.StorageClassKind,
				Name: "does-not-exist",
			}))
		})
	})

	When("VM has neither a StorageClass nor a VolumeAttributesClass", func() {
		It("returns the empty-object error and an unnamed StorageClass as the source", func() {
			policyID, srcPolicyObj, err := kubeutil.GetStoragePolicyIDAndSource(ctx, client, vm)
			Expect(err).To(MatchError(fmt.Errorf("%s object is empty", internal.StorageClassKind)))
			Expect(policyID).To(BeEmpty())
			Expect(srcPolicyObj).To(Equal(kubeutil.StoragePolicySource{
				Kind: internal.StorageClassKind,
			}))
		})
	})
})

var _ = Describe("SetStoragePolicyID", func() {
	var (
		obj storagev1.StorageClass
	)

	BeforeEach(func() {
		obj = storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: fakeString,
			},
			Parameters: map[string]string{
				internal.StoragePolicyIDParameter: fakeString,
			},
		}
	})

	When("storageClass is nil", func() {
		It("should panic", func() {
			Expect(func() {
				kubeutil.SetStoragePolicyID(nil, "")
			}).To(PanicWith("storageClass is nil"))
		})
	})
	When("id is empty", func() {
		It("should remove the policy ID from the StorageClass", func() {
			id, err := kubeutil.GetStoragePolicyIDFromStorageClass(obj)
			Expect(err).ToNot(HaveOccurred())
			Expect(id).To(Equal(fakeString))

			kubeutil.SetStoragePolicyID(&obj, "")

			id, err = kubeutil.GetStoragePolicyIDFromStorageClass(obj)
			Expect(err).To(MatchError(kubeutil.ErrMissingParameter{
				ObjectName:    fakeString,
				ObjectKind:    internal.StorageClassKind,
				ParameterName: internal.StoragePolicyIDParameter,
			}))
			Expect(id).To(BeEmpty())
		})
	})
	When("id is non-empty", func() {
		It("should set the policy ID on the StorageClass", func() {
			kubeutil.SetStoragePolicyID(&obj, fakeString+"1")
			id, err := kubeutil.GetStoragePolicyIDFromStorageClass(obj)
			Expect(err).ToNot(HaveOccurred())
			Expect(id).To(Equal(fakeString + "1"))
		})
	})
})

var _ = Describe("GetPVCZoneConstraints", func() {

	It("Unmarshal JSON", func() {
		pvcs := make([]corev1.PersistentVolumeClaim, 1)
		pvcs[0] = corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name: "bound-pvc",
				Annotations: map[string]string{
					"csi.vsphere.volume-accessible-topology": `[{"topology.kubernetes.io/zone":"zone1"},{"topology.kubernetes.io/zone":"zone2"},{"topology.kubernetes.io/zone":"zone3"}]`,
				},
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimBound,
			},
		}
		zones, err := kubeutil.GetPVCZoneConstraints(nil, pvcs, "source-vm")
		Expect(err).ToNot(HaveOccurred())
		Expect(zones.UnsortedList()).To(ConsistOf("zone1", "zone2", "zone3"))
	})

	It("Unmarshal JSON", func() {
		pvcs := make([]corev1.PersistentVolumeClaim, 1)
		pvcs[0] = corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name: "pending-pvc",
				Annotations: map[string]string{
					"csi.vsphere.volume-requested-topology": `[{"topology.kubernetes.io/zone":"zone1"},{"topology.kubernetes.io/zone":"zone2"},{"topology.kubernetes.io/zone":"zone3"}]`,
				},
			},
			Status: corev1.PersistentVolumeClaimStatus{
				Phase: corev1.ClaimPending,
			},
		}
		zones, err := kubeutil.GetPVCZoneConstraints(nil, pvcs, "source-vm")
		Expect(err).ToNot(HaveOccurred())
		Expect(zones.UnsortedList()).To(ConsistOf("zone1", "zone2", "zone3"))
	})

	Context("Pending PVC with Immediate StorageClass", func() {

		It("Returns error", func() {
			sc := *builder.DummyStorageClass()
			sc.VolumeBindingMode = ptr.To(storagev1.VolumeBindingImmediate)
			storageClasses := map[string]storagev1.StorageClass{
				sc.Name: sc,
			}

			pvcs := make([]corev1.PersistentVolumeClaim, 1)
			pvcs[0] = corev1.PersistentVolumeClaim{
				ObjectMeta: metav1.ObjectMeta{
					Name: "pending-pvc",
					Annotations: map[string]string{
						"csi.vsphere.volume-requested-topology": `[{"topology.kubernetes.io/zone":"zone1"}]`,
					},
				},
				Spec: corev1.PersistentVolumeClaimSpec{
					StorageClassName: &sc.Name,
				},
				Status: corev1.PersistentVolumeClaimStatus{
					Phase: corev1.ClaimPending,
				},
			}

			_, err := kubeutil.GetPVCZoneConstraints(storageClasses, pvcs, "source-vm")
			Expect(err).To(MatchError("PVC pending-pvc is not bound"))
			Expect(pkgerr.IsNoRequeueError(err)).To(BeTrue())
		})
	})

	Context("Bound PVC with Immediate StorageClass and Unbound PVC with WFFC StorageClass", func() {

		It("Returns success with common zones", func() {
			immdSC := *builder.DummyStorageClass()
			immdSC.VolumeBindingMode = ptr.To(storagev1.VolumeBindingImmediate)
			wffcSC := *builder.DummyStorageClass()
			wffcSC.Name += "-wffc"
			wffcSC.VolumeBindingMode = ptr.To(storagev1.VolumeBindingWaitForFirstConsumer)

			storageClasses := map[string]storagev1.StorageClass{
				immdSC.Name: immdSC,
				wffcSC.Name: wffcSC,
			}

			pvcs := make([]corev1.PersistentVolumeClaim, 2)
			pvcs[0] = corev1.PersistentVolumeClaim{
				ObjectMeta: metav1.ObjectMeta{
					Name: "bound-pvc",
					Annotations: map[string]string{
						"csi.vsphere.volume-accessible-topology": `[{"topology.kubernetes.io/zone":"zone1"},{"topology.kubernetes.io/zone":"zoneX"}]`,
					},
				},
				Spec: corev1.PersistentVolumeClaimSpec{
					StorageClassName: &immdSC.Name,
				},
				Status: corev1.PersistentVolumeClaimStatus{
					Phase: corev1.ClaimBound,
				},
			}
			pvcs[1] = corev1.PersistentVolumeClaim{
				ObjectMeta: metav1.ObjectMeta{
					Name: "pending-pvc",
					Annotations: map[string]string{
						"csi.vsphere.volume-requested-topology": `[{"topology.kubernetes.io/zone":"zone1"},{"topology.kubernetes.io/zone":"zoneY"}]`,
					},
				},
				Spec: corev1.PersistentVolumeClaimSpec{
					StorageClassName: &wffcSC.Name,
				},
				Status: corev1.PersistentVolumeClaimStatus{
					Phase: corev1.ClaimPending,
				},
			}

			zones, err := kubeutil.GetPVCZoneConstraints(storageClasses, pvcs, "source-vm")
			Expect(err).ToNot(HaveOccurred())
			Expect(zones.UnsortedList()).To(ConsistOf("zone1"))
		})
	})

	Context("Bound PVC with accessible zones that include zones not requested", func() {

		It("Returns success with common zones", func() {
			immdSC := *builder.DummyStorageClass()
			immdSC.VolumeBindingMode = ptr.To(storagev1.VolumeBindingImmediate)

			storageClasses := map[string]storagev1.StorageClass{
				immdSC.Name: immdSC,
			}

			pvcs := make([]corev1.PersistentVolumeClaim, 1)
			pvcs[0] = corev1.PersistentVolumeClaim{
				ObjectMeta: metav1.ObjectMeta{
					Name: "bound-pvc",
					Annotations: map[string]string{
						"csi.vsphere.volume-requested-topology":  `[{"topology.kubernetes.io/zone":"zone1"},{"topology.kubernetes.io/zone":"zone2"},{"topology.kubernetes.io/zone":"zone3"}]`,
						"csi.vsphere.volume-accessible-topology": `[{"topology.kubernetes.io/zone":"zone1"},{"topology.kubernetes.io/zone":"zoneX"}]`,
					},
				},
				Spec: corev1.PersistentVolumeClaimSpec{
					StorageClassName: &immdSC.Name,
				},
				Status: corev1.PersistentVolumeClaimStatus{
					Phase: corev1.ClaimBound,
				},
			}

			zones, err := kubeutil.GetPVCZoneConstraints(storageClasses, pvcs, "source-vm")
			Expect(err).ToNot(HaveOccurred())
			Expect(zones.UnsortedList()).To(ConsistOf("zone1"))
		})
	})

	Context("PVC with DataSourceRef", func() {

		It("skips zone constraints when DataSourceRef points to a VirtualMachine", func() {
			pvcs := []corev1.PersistentVolumeClaim{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name: "clone-from-vm-pvc",
						Annotations: map[string]string{
							"csi.vsphere.volume-accessible-topology": `[{"topology.kubernetes.io/zone":"zone-is-ignored"}]`,
						},
					},
					Spec: corev1.PersistentVolumeClaimSpec{
						DataSourceRef: &corev1.TypedObjectReference{
							APIGroup: ptr.To(vmopv1.GroupVersion.Group),
							Kind:     "VirtualMachine",
							Name:     "source-vm",
						},
					},
					Status: corev1.PersistentVolumeClaimStatus{
						Phase: corev1.ClaimBound,
					},
				},
			}
			zones, err := kubeutil.GetPVCZoneConstraints(nil, pvcs, "source-vm")
			Expect(err).ToNot(HaveOccurred())
			Expect(zones).To(BeNil())
		})

		It("still applies zone constraints when DataSourceRef points to another VirtualMachine", func() {
			pvcs := []corev1.PersistentVolumeClaim{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name: "registered-from-other-vm-pvc",
						Annotations: map[string]string{
							"csi.vsphere.volume-accessible-topology": `[{"topology.kubernetes.io/zone":"zone-from-other-vm-pvc"}]`,
						},
					},
					Spec: corev1.PersistentVolumeClaimSpec{
						DataSourceRef: &corev1.TypedObjectReference{
							APIGroup: ptr.To(vmopv1.GroupVersion.Group),
							Kind:     "VirtualMachine",
							Name:     "other-vm",
						},
					},
					Status: corev1.PersistentVolumeClaimStatus{
						Phase: corev1.ClaimBound,
					},
				},
			}
			zones, err := kubeutil.GetPVCZoneConstraints(nil, pvcs, "source-vm")
			Expect(err).ToNot(HaveOccurred())
			Expect(zones.UnsortedList()).To(ConsistOf("zone-from-other-vm-pvc"))
		})

		It("still applies zone constraints when DataSourceRef is not a VirtualMachine", func() {
			pvcs := []corev1.PersistentVolumeClaim{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name: "restore-from-snapshot-pvc",
						Annotations: map[string]string{
							"csi.vsphere.volume-accessible-topology": `[{"topology.kubernetes.io/zone":"zone-from-snapshot-pvc"}]`,
						},
					},
					Spec: corev1.PersistentVolumeClaimSpec{
						DataSourceRef: &corev1.TypedObjectReference{
							APIGroup: ptr.To("snapshot.storage.k8s.io"),
							Kind:     "VolumeSnapshot",
							Name:     "src-snap",
						},
					},
					Status: corev1.PersistentVolumeClaimStatus{
						Phase: corev1.ClaimBound,
					},
				},
			}
			zones, err := kubeutil.GetPVCZoneConstraints(nil, pvcs, "source-vm")
			Expect(err).ToNot(HaveOccurred())
			Expect(zones.UnsortedList()).To(ConsistOf("zone-from-snapshot-pvc"))
		})
	})
})

var _ = DescribeTableSubtree("GetPVCZoneConstraints Table",

	func(phase corev1.PersistentVolumeClaimPhase) {

		DescribeTable("PVC Phase",
			func(pvcsZones [][]string, expZones []string, expErr string) {
				pvcs := make([]corev1.PersistentVolumeClaim, 0, len(pvcsZones))
				for i, zones := range pvcsZones {
					var annotations map[string]string

					if len(zones) > 0 {
						topology := make([]map[string]string, 0, len(zones))
						for _, z := range zones {
							topology = append(topology, map[string]string{"topology.kubernetes.io/zone": z})
						}

						volTopology, err := json.Marshal(topology)
						Expect(err).NotTo(HaveOccurred())
						if phase == corev1.ClaimBound {
							annotations = map[string]string{
								"csi.vsphere.volume-accessible-topology": string(volTopology),
							}
						} else {
							annotations = map[string]string{
								"csi.vsphere.volume-requested-topology": string(volTopology),
							}
						}
					}

					pvc := corev1.PersistentVolumeClaim{
						ObjectMeta: metav1.ObjectMeta{
							Name:        fmt.Sprintf("pvc-%d", i),
							Annotations: annotations,
						},
						Status: corev1.PersistentVolumeClaimStatus{
							Phase: phase,
						},
					}
					pvcs = append(pvcs, pvc)
				}

				zones, err := kubeutil.GetPVCZoneConstraints(nil, pvcs, "source-vm")
				if expErr != "" {
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring(expErr))
					Expect(zones).To(BeEmpty())
				} else {
					Expect(zones.UnsortedList()).To(ConsistOf(expZones))
				}
			},
			Entry(
				"One PVC with no zones",
				[][]string{
					{},
				},
				[]string{},
				""),
			Entry(
				"One PVC with one zone",
				[][]string{
					{"zone1"},
				},
				[]string{"zone1"},
				""),
			Entry(
				"One PVC with one zone and PVC without zone",
				[][]string{
					{},
					{"zone1"},
				},
				[]string{"zone1"},
				""),
			Entry(
				"Multiple PVCs with one common zone",
				[][]string{
					{"zone1", "zoneX"},
					{"zone1", "zoneY"},
					{"zone1", "zoneZ"},
				},
				[]string{"zone1"},
				""),
			Entry(
				"Multiple PVCs with multiple common zones",
				[][]string{
					{"zone1", "zoneX", "zone2"},
					{"zone1", "zoneY", "zone2"},
					{"zone1", "zoneZ", "zone2"},
				},
				[]string{"zone1", "zone2"},
				""),
			Entry(
				"Multiple PVCs with no common zones",
				[][]string{
					{"zoneX"},
					{"zoneY", "zone1"},
					{"zoneZ", "zone1"},
				},
				nil,
				"no allowed zones remaining after applying PVC zone constraints"),
		)
	},
	Entry("Bound", corev1.ClaimBound),
	Entry("Pending", corev1.ClaimPending),
)

var _ = Describe("IsEncryptedStorageClass", func() {
	var (
		ok            bool
		ctx           context.Context
		err           error
		client        ctrlclient.Client
		funcs         interceptor.Funcs
		storageClass  storagev1.StorageClass
		storagePolicy infrav1.StoragePolicy
		withObjs      []ctrlclient.Object
		profileID     string
		id            string
	)

	BeforeEach(func() {
		ctx = pkgcfg.WithConfig(pkgcfg.Config{
			PodNamespace: fakeString,
		})
		funcs = interceptor.Funcs{}
		profileID = uuid.NewString()
		storageClass = storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: fakeString,
				UID:  types.UID(uuid.NewString()),
			},
			Parameters: map[string]string{
				internal.StoragePolicyIDParameter: profileID,
			},
		}
		storagePolicy = infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(profileID),
			},
			Status: infrav1.StoragePolicyStatus{Encrypted: true},
		}
		withObjs = []ctrlclient.Object{&storageClass, &storagePolicy}
	})

	JustBeforeEach(func() {
		scheme := runtime.NewScheme()
		Expect(infrav1.AddToScheme(scheme)).To(Succeed())
		Expect(storagev1.AddToScheme(scheme)).To(Succeed())

		client = fake.NewClientBuilder().
			WithScheme(scheme).
			WithObjects(withObjs...).
			WithInterceptorFuncs(funcs).
			Build()

		ok, id, err = kubeutil.IsEncryptedStorageClass(ctx, client, storageClass.Name)
	})

	When("getting the StorageClass returns a not found error", func() {
		BeforeEach(func() {
			funcs.Get = func(
				ctx context.Context,
				client ctrlclient.WithWatch,
				key ctrlclient.ObjectKey,
				obj ctrlclient.Object,
				opts ...ctrlclient.GetOption) error {

				if _, ok := obj.(*storagev1.StorageClass); ok {
					return apierrors.NewNotFound(
						storagev1.Resource(internal.StorageClassResource),
						obj.GetName())
				}

				return client.Get(ctx, key, obj, opts...)
			}
		})
		It("should not return an error", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(ok).To(BeFalse())
		})
	})

	When("getting the StorageClass returns an error", func() {
		BeforeEach(func() {
			funcs.Get = func(
				ctx context.Context,
				client ctrlclient.WithWatch,
				key ctrlclient.ObjectKey,
				obj ctrlclient.Object,
				opts ...ctrlclient.GetOption) error {

				if _, ok := obj.(*storagev1.StorageClass); ok {
					return apierrors.NewInternalError(errors.New(fakeString))
				}

				return client.Get(ctx, key, obj, opts...)
			}
		})
		It("should return the error", func() {
			Expect(err).To(MatchError(apierrors.NewInternalError(errors.New(fakeString)).Error()))
			Expect(ok).To(BeFalse())
		})
	})

	When("the StorageClass has no profile ID", func() {
		BeforeEach(func() {
			storageClass.Parameters = nil
		})
		It("should return false and an empty profile ID", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(ok).To(BeFalse())
			Expect(id).To(BeEmpty())
		})
	})

	When("the StoragePolicy is encrypted", func() {
		It("should return true and the profile ID", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(ok).To(BeTrue())
			Expect(id).To(Equal(profileID))
		})
	})

	When("the StoragePolicy is not encrypted", func() {
		BeforeEach(func() {
			storagePolicy.Status.Encrypted = false
		})
		It("should return false and the profile ID", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(ok).To(BeFalse())
			Expect(id).To(Equal(profileID))
		})
	})

	When("there is no StoragePolicy", func() {
		BeforeEach(func() {
			withObjs = []ctrlclient.Object{&storageClass}
		})
		It("should return a not-found error and the profile ID", func() {
			Expect(apierrors.IsNotFound(err)).To(BeTrue())
			Expect(ok).To(BeFalse())
			Expect(id).To(Equal(profileID))
		})
	})

	When("getting the StoragePolicy returns a non-404 error", func() {
		BeforeEach(func() {
			funcs.Get = func(
				ctx context.Context,
				client ctrlclient.WithWatch,
				key ctrlclient.ObjectKey,
				obj ctrlclient.Object,
				opts ...ctrlclient.GetOption) error {

				if _, ok := obj.(*infrav1.StoragePolicy); ok {
					return apierrors.NewInternalError(errors.New(fakeString))
				}
				return client.Get(ctx, key, obj, opts...)
			}
		})
		It("should return the error and the profile ID", func() {
			Expect(err).To(MatchError(apierrors.NewInternalError(errors.New(fakeString)).Error()))
			Expect(ok).To(BeFalse())
			Expect(id).To(Equal(profileID))
		})
	})
})

var _ = Describe("IsEncryptedStoragePolicyForVM", func() {
	var (
		ok               bool
		ctx              context.Context
		err              error
		client           ctrlclient.Client
		vm               vmopv1.VirtualMachine
		storageClass     storagev1.StorageClass
		scStoragePolicy  infrav1.StoragePolicy
		vac              storagev1.VolumeAttributesClass
		vacStoragePolicy infrav1.StoragePolicy
		withObjs         []ctrlclient.Object
		interceptors     interceptor.Funcs
		scProfileID      string
		vacProfileID     string
		id               string
	)

	BeforeEach(func() {
		ctx = pkgcfg.WithConfig(pkgcfg.Config{
			PodNamespace: fakeString,
			Features:     pkgcfg.FeatureStates{StoragePolicyMutability: true},
		})

		scProfileID = uuid.NewString()
		vacProfileID = uuid.NewString()

		storageClass = storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-storage-class",
				UID:  types.UID(uuid.NewString()),
			},
			Parameters: map[string]string{
				internal.StoragePolicyIDParameter: scProfileID,
			},
		}
		scStoragePolicy = infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(scProfileID),
			},
			Status: infrav1.StoragePolicyStatus{Encrypted: false},
		}

		vac = storagev1.VolumeAttributesClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-vac",
				UID:  types.UID(uuid.NewString()),
			},
			Parameters: map[string]string{
				internal.StoragePolicyIDParameter: vacProfileID,
			},
		}
		vacStoragePolicy = infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(vacProfileID),
			},
			Status: infrav1.StoragePolicyStatus{Encrypted: true},
		}

		vm = vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "my-vm",
				Namespace: "my-ns",
			},
			Spec: vmopv1.VirtualMachineSpec{
				StorageClass: storageClass.Name,
			},
		}

		withObjs = []ctrlclient.Object{
			&storageClass,
			&scStoragePolicy,
			&vac,
			&vacStoragePolicy,
		}

		// Unlike the fake client, a client that is not backed by a cache fails
		// the request to get an object with an empty name instead of returning
		// a not-found error.
		interceptors = interceptor.Funcs{
			Get: func(
				ctx context.Context,
				c ctrlclient.WithWatch,
				key ctrlclient.ObjectKey,
				obj ctrlclient.Object,
				opts ...ctrlclient.GetOption) error {

				if key.Name == "" {
					return errors.New("resource name may not be empty")
				}
				return c.Get(ctx, key, obj, opts...)
			},
		}
	})

	JustBeforeEach(func() {
		scheme := runtime.NewScheme()
		Expect(infrav1.AddToScheme(scheme)).To(Succeed())
		Expect(storagev1.AddToScheme(scheme)).To(Succeed())

		client = fake.NewClientBuilder().
			WithScheme(scheme).
			WithObjects(withObjs...).
			WithInterceptorFuncs(interceptors).
			Build()

		ok, id, err = kubeutil.IsEncryptedStoragePolicyForVM(ctx, client, &vm)
	})

	When("the VM does not specify a VolumeAttributesClass", func() {
		When("the StorageClass's StoragePolicy is encrypted", func() {
			BeforeEach(func() {
				scStoragePolicy.Status.Encrypted = true
			})
			It("should return true and the StorageClass's profile ID", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeTrue())
				Expect(id).To(Equal(scProfileID))
			})
		})

		When("the StorageClass's StoragePolicy is not encrypted", func() {
			It("should return false and the StorageClass's profile ID", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeFalse())
				Expect(id).To(Equal(scProfileID))
			})
		})

		When("the StorageClass does not exist", func() {
			BeforeEach(func() {
				withObjs = []ctrlclient.Object{&scStoragePolicy}
			})
			It("should not return an error", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeFalse())
				Expect(id).To(BeEmpty())
			})
		})

		When("there is no StoragePolicy for the StorageClass", func() {
			BeforeEach(func() {
				withObjs = []ctrlclient.Object{&storageClass}
			})
			It("should return a not-found error and the StorageClass's profile ID", func() {
				Expect(apierrors.IsNotFound(err)).To(BeTrue())
				Expect(ok).To(BeFalse())
				Expect(id).To(Equal(scProfileID))
			})
		})

		// There is no StorageClass to get, and getting one with an empty name
		// fails with a client that is not backed by a cache.
		When("the VM does not specify a StorageClass", func() {
			BeforeEach(func() {
				vm.Spec.StorageClass = ""
			})
			It("should not return an error", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeFalse())
				Expect(id).To(BeEmpty())
			})
		})

		When("the StoragePolicyMutability feature is disabled", func() {
			BeforeEach(func() {
				ctx = pkgcfg.WithConfig(pkgcfg.Config{
					PodNamespace: fakeString,
				})
				scStoragePolicy.Status.Encrypted = true
			})
			It("should use the StorageClass", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeTrue())
				Expect(id).To(Equal(scProfileID))
			})
		})
	})

	When("the VM specifies a VolumeAttributesClass", func() {
		BeforeEach(func() {
			vm.Spec.VolumeAttributesClassName = vac.Name
		})

		When("the VolumeAttributesClass's StoragePolicy is encrypted and the StorageClass's is not", func() {
			It("should return true and the VolumeAttributesClass's profile ID", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeTrue())
				Expect(id).To(Equal(vacProfileID))
			})
		})

		When("the VolumeAttributesClass's StoragePolicy is not encrypted and the StorageClass's is", func() {
			BeforeEach(func() {
				vacStoragePolicy.Status.Encrypted = false
				scStoragePolicy.Status.Encrypted = true
			})
			It("should return false and the VolumeAttributesClass's profile ID", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeFalse())
				Expect(id).To(Equal(vacProfileID))
			})
		})

		When("the VM does not specify a StorageClass", func() {
			BeforeEach(func() {
				vm.Spec.StorageClass = ""
			})
			It("should return true and the VolumeAttributesClass's profile ID", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeTrue())
				Expect(id).To(Equal(vacProfileID))
			})
		})

		// While the capability is not enabled the VolumeAttributesClass is not
		// considered, so the VM is handled as if it did not specify one.
		When("the StoragePolicyMutability feature is disabled", func() {
			BeforeEach(func() {
				ctx = pkgcfg.WithConfig(pkgcfg.Config{
					PodNamespace: fakeString,
				})
			})
			It("should ignore the VolumeAttributesClass and use the StorageClass", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeFalse())
				Expect(id).To(Equal(scProfileID))
			})

			When("only the StorageClass's StoragePolicy is encrypted", func() {
				BeforeEach(func() {
					scStoragePolicy.Status.Encrypted = true
					vacStoragePolicy.Status.Encrypted = false
				})
				It("should return true and the StorageClass's profile ID", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(ok).To(BeTrue())
					Expect(id).To(Equal(scProfileID))
				})
			})

			When("the VolumeAttributesClass does not exist", func() {
				BeforeEach(func() {
					withObjs = []ctrlclient.Object{
						&storageClass,
						&scStoragePolicy,
					}
				})
				It("should not return an error", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(id).To(Equal(scProfileID))
				})
			})

			// The VM is handled as if it did not specify a VolumeAttributesClass,
			// so there is no StorageClass to get either.
			When("the VM does not specify a StorageClass", func() {
				BeforeEach(func() {
					vm.Spec.StorageClass = ""
				})
				It("should not return an error", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(ok).To(BeFalse())
					Expect(id).To(BeEmpty())
				})
			})
		})

		When("the VolumeAttributesClass does not exist", func() {
			BeforeEach(func() {
				withObjs = []ctrlclient.Object{
					&storageClass,
					&scStoragePolicy,
					&vacStoragePolicy,
				}
			})
			It("should return a not-found error naming the VolumeAttributesClass", func() {
				Expect(apierrors.IsNotFound(err)).To(BeTrue())
				Expect(err).To(MatchError(ContainSubstring(fmt.Sprintf(
					"failed to get storage policy ID from %s %q",
					internal.VolumeAttributesClassKind, vac.Name))))
				Expect(ok).To(BeFalse())
				Expect(id).To(BeEmpty())
			})
		})

		When("the VolumeAttributesClass has no profile ID", func() {
			BeforeEach(func() {
				vac.Parameters = nil
			})
			It("should return an error naming the VolumeAttributesClass", func() {
				Expect(err).To(MatchError(ContainSubstring(fmt.Sprintf(
					"failed to get storage policy ID from %s %q",
					internal.VolumeAttributesClassKind, vac.Name))))
				Expect(ok).To(BeFalse())
				Expect(id).To(BeEmpty())
			})
		})

		When("there is no StoragePolicy for the VolumeAttributesClass", func() {
			BeforeEach(func() {
				withObjs = []ctrlclient.Object{
					&storageClass,
					&scStoragePolicy,
					&vac,
				}
			})
			It("should return a not-found error naming the storage policy and the VolumeAttributesClass, and the profile ID", func() {
				Expect(apierrors.IsNotFound(err)).To(BeTrue())
				Expect(err).To(MatchError(ContainSubstring(fmt.Sprintf(
					"failed to check if storage policy %q from %s %q is encrypted",
					vacProfileID, internal.VolumeAttributesClassKind, vac.Name))))
				Expect(ok).To(BeFalse())
				Expect(id).To(Equal(vacProfileID))
			})
		})
	})
})

var _ = DescribeTable("IsVMUnderVAC",
	func(
		vacName string,
		storagePolicyMutability bool,
		expected bool) {

		ctx := pkgcfg.WithConfig(pkgcfg.Config{
			Features: pkgcfg.FeatureStates{
				StoragePolicyMutability: storagePolicyMutability,
			},
		})
		vm := vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				StorageClass:              "my-storage-class",
				VolumeAttributesClassName: vacName,
			},
		}
		Expect(kubeutil.IsVMUnderVAC(ctx, &vm)).To(Equal(expected))
	},
	Entry("a VolumeAttributesClass and the capability enabled",
		"my-vac", true, true),
	Entry("a VolumeAttributesClass and the capability disabled",
		"my-vac", false, false),
	Entry("no VolumeAttributesClass and the capability enabled",
		"", true, false),
	Entry("no VolumeAttributesClass and the capability disabled",
		"", false, false),
)

var _ = DescribeTable("IsPVCUnderVAC",
	func(
		vacName *string,
		storagePolicyMutability bool,
		expected bool) {

		ctx := pkgcfg.WithConfig(pkgcfg.Config{
			Features: pkgcfg.FeatureStates{
				StoragePolicyMutability: storagePolicyMutability,
			},
		})
		pvc := corev1.PersistentVolumeClaim{
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName:          ptr.To("my-storage-class"),
				VolumeAttributesClassName: vacName,
			},
		}
		Expect(kubeutil.IsPVCUnderVAC(ctx, &pvc)).To(Equal(expected))
	},
	Entry("a VolumeAttributesClass and the capability enabled",
		ptr.To("my-vac"), true, true),
	Entry("a VolumeAttributesClass and the capability disabled",
		ptr.To("my-vac"), false, false),
	Entry("an empty VolumeAttributesClass and the capability enabled",
		ptr.To(""), true, false),
	Entry("no VolumeAttributesClass and the capability enabled",
		nil, true, false),
	Entry("no VolumeAttributesClass and the capability disabled",
		nil, false, false),
)

var _ = Describe("IsEncryptedStoragePolicyForPVC", func() {
	var (
		ok            bool
		ctx           context.Context
		err           error
		client        ctrlclient.Client
		pvc           corev1.PersistentVolumeClaim
		storageClass  storagev1.StorageClass
		storagePolicy infrav1.StoragePolicy
		vac           storagev1.VolumeAttributesClass
		vacPolicy     infrav1.StoragePolicy
		withObjs      []ctrlclient.Object
		profileID     string
		vacProfileID  string
		id            string
	)

	BeforeEach(func() {
		ctx = pkgcfg.WithConfig(pkgcfg.Config{
			PodNamespace: fakeString,
		})

		profileID = uuid.NewString()
		storageClass = storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-storage-class",
				UID:  types.UID(uuid.NewString()),
			},
			Parameters: map[string]string{
				internal.StoragePolicyIDParameter: profileID,
			},
		}
		storagePolicy = infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(profileID),
			},
			Status: infrav1.StoragePolicyStatus{Encrypted: true},
		}

		vacProfileID = uuid.NewString()
		vac = storagev1.VolumeAttributesClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-vac",
				UID:  types.UID(uuid.NewString()),
			},
			Parameters: map[string]string{
				internal.StoragePolicyIDParameter: vacProfileID,
			},
		}
		vacPolicy = infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(vacProfileID),
			},
			Status: infrav1.StoragePolicyStatus{Encrypted: false},
		}

		pvc = corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "my-pvc",
				Namespace: "my-ns",
			},
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName: ptr.To(storageClass.Name),
			},
		}

		withObjs = []ctrlclient.Object{
			&storageClass,
			&storagePolicy,
			&vac,
			&vacPolicy,
		}
	})

	JustBeforeEach(func() {
		scheme := runtime.NewScheme()
		Expect(infrav1.AddToScheme(scheme)).To(Succeed())
		Expect(storagev1.AddToScheme(scheme)).To(Succeed())

		client = fake.NewClientBuilder().
			WithScheme(scheme).
			WithObjects(withObjs...).
			Build()

		ok, id, err = kubeutil.IsEncryptedStoragePolicyForPVC(ctx, client, &pvc)
	})

	When("the PVC's StorageClass has an encrypted StoragePolicy", func() {
		It("should return true and the profile ID", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(ok).To(BeTrue())
			Expect(id).To(Equal(profileID))
		})
	})

	When("the PVC's StorageClass has a StoragePolicy that is not encrypted", func() {
		BeforeEach(func() {
			storagePolicy.Status.Encrypted = false
		})
		It("should return false and the profile ID", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(ok).To(BeFalse())
			Expect(id).To(Equal(profileID))
		})
	})

	When("the PVC does not specify a StorageClass", func() {
		BeforeEach(func() {
			pvc.Spec.StorageClassName = nil
		})
		It("should return false without an error", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(ok).To(BeFalse())
			Expect(id).To(BeEmpty())
		})
	})

	When("the PVC specifies an empty StorageClass", func() {
		BeforeEach(func() {
			pvc.Spec.StorageClassName = ptr.To("")
		})
		It("should return false without an error", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(ok).To(BeFalse())
			Expect(id).To(BeEmpty())
		})
	})

	When("the PVC's StorageClass does not exist", func() {
		BeforeEach(func() {
			pvc.Spec.StorageClassName = ptr.To(storageClass.Name + fakeString)
		})
		It("should return false without an error", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(ok).To(BeFalse())
			Expect(id).To(BeEmpty())
		})
	})

	When("the PVC's StorageClass has no StoragePolicy", func() {
		BeforeEach(func() {
			withObjs = []ctrlclient.Object{&storageClass}
		})
		It("should return a not-found error and the StorageClass's profile ID", func() {
			Expect(apierrors.IsNotFound(err)).To(BeTrue())
			Expect(ok).To(BeFalse())
			Expect(id).To(Equal(profileID))
		})
	})

	When("the PVC specifies a VolumeAttributesClass", func() {
		BeforeEach(func() {
			pvc.Spec.VolumeAttributesClassName = ptr.To(vac.Name)
		})

		When("the StoragePolicyMutability feature is enabled", func() {
			BeforeEach(func() {
				ctx = pkgcfg.WithConfig(pkgcfg.Config{
					PodNamespace: fakeString,
					Features:     pkgcfg.FeatureStates{StoragePolicyMutability: true},
				})
			})

			// The VolumeAttributesClass's storage policy takes precedence over
			// the StorageClass's.
			When("the VolumeAttributesClass's storage policy is encrypted and the StorageClass's is not", func() {
				BeforeEach(func() {
					vacPolicy.Status.Encrypted = true
					storagePolicy.Status.Encrypted = false
				})
				It("should return true and the VolumeAttributesClass's profile ID", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(ok).To(BeTrue())
					Expect(id).To(Equal(vacProfileID))
				})
			})

			When("the VolumeAttributesClass's storage policy is not encrypted and the StorageClass's is", func() {
				It("should return false and the VolumeAttributesClass's profile ID", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(ok).To(BeFalse())
					Expect(id).To(Equal(vacProfileID))
				})
			})

			When("the PVC does not specify a StorageClass", func() {
				BeforeEach(func() {
					pvc.Spec.StorageClassName = nil
					vacPolicy.Status.Encrypted = true
				})
				It("should return true and the VolumeAttributesClass's profile ID", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(ok).To(BeTrue())
					Expect(id).To(Equal(vacProfileID))
				})
			})

			When("the PVC specifies an empty VolumeAttributesClass", func() {
				BeforeEach(func() {
					pvc.Spec.VolumeAttributesClassName = ptr.To("")
					vacPolicy.Status.Encrypted = false
				})
				It("should return the StorageClass's storage policy", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(ok).To(BeTrue())
					Expect(id).To(Equal(profileID))
				})
			})

			When("the VolumeAttributesClass does not exist", func() {
				BeforeEach(func() {
					withObjs = []ctrlclient.Object{
						&storageClass,
						&storagePolicy,
						&vacPolicy,
					}
				})
				It("should return a not-found error naming the VolumeAttributesClass", func() {
					Expect(apierrors.IsNotFound(err)).To(BeTrue())
					Expect(err).To(MatchError(ContainSubstring(fmt.Sprintf(
						"failed to get storage policy ID from %s %q",
						internal.VolumeAttributesClassKind, vac.Name))))
					Expect(ok).To(BeFalse())
					Expect(id).To(BeEmpty())
				})
			})

			When("the VolumeAttributesClass has no profile ID", func() {
				BeforeEach(func() {
					vac.Parameters = nil
				})
				It("should return an error naming the VolumeAttributesClass", func() {
					Expect(err).To(MatchError(ContainSubstring(fmt.Sprintf(
						"failed to get storage policy ID from %s %q",
						internal.VolumeAttributesClassKind, vac.Name))))
					Expect(ok).To(BeFalse())
					Expect(id).To(BeEmpty())
				})
			})

			When("there is no StoragePolicy for the VolumeAttributesClass", func() {
				BeforeEach(func() {
					withObjs = []ctrlclient.Object{
						&storageClass,
						&storagePolicy,
						&vac,
					}
				})
				It("should return a not-found error naming the storage policy and the VolumeAttributesClass, and the profile ID", func() {
					Expect(apierrors.IsNotFound(err)).To(BeTrue())
					Expect(err).To(MatchError(ContainSubstring(fmt.Sprintf(
						"failed to check if storage policy %q from %s %q is encrypted",
						vacProfileID, internal.VolumeAttributesClassKind, vac.Name))))
					Expect(ok).To(BeFalse())
					Expect(id).To(Equal(vacProfileID))
				})
			})
		})

		// The VolumeAttributesClass of a PVC is a field of the Kubernetes API,
		// not of VM Operator's, so unlike a VM it is not an error to specify one
		// when the capability is not enabled. It is not considered.
		When("the StoragePolicyMutability feature is disabled", func() {
			BeforeEach(func() {
				vacPolicy.Status.Encrypted = true
				storagePolicy.Status.Encrypted = false
			})
			It("should return the StorageClass's storage policy", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeFalse())
				Expect(id).To(Equal(profileID))
			})

			When("the VolumeAttributesClass does not exist", func() {
				BeforeEach(func() {
					withObjs = []ctrlclient.Object{&storageClass, &storagePolicy}
				})
				It("should not return an error", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(ok).To(BeFalse())
					Expect(id).To(Equal(profileID))
				})
			})

			When("the PVC does not specify a StorageClass", func() {
				BeforeEach(func() {
					pvc.Spec.StorageClassName = nil
				})
				It("should return false without an error", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(ok).To(BeFalse())
					Expect(id).To(BeEmpty())
				})
			})
		})
	})
})

var _ = Describe("IsEncryptedStorageProfile", func() {
	var (
		ok            bool
		ctx           context.Context
		err           error
		client        ctrlclient.Client
		funcs         interceptor.Funcs
		withObjs      []ctrlclient.Object
		storageClass  storagev1.StorageClass
		storagePolicy infrav1.StoragePolicy
		profileID     string
	)

	BeforeEach(func() {
		ctx = pkgcfg.WithConfig(pkgcfg.Config{
			PodNamespace: fakeString,
		})
		funcs = interceptor.Funcs{}
		profileID = uuid.NewString()
		storageClass = storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: fakeString,
				UID:  types.UID(uuid.NewString()),
			},
			Parameters: map[string]string{
				internal.StoragePolicyIDParameter: profileID,
			},
		}
		storagePolicy = infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(profileID),
				UID:       types.UID(uuid.NewString()),
			},
			Spec: infrav1.StoragePolicySpec{
				ID: profileID,
			},
			Status: infrav1.StoragePolicyStatus{
				Encrypted: true,
			},
		}
		withObjs = []ctrlclient.Object{&storageClass}
	})

	JustBeforeEach(func() {
		scheme := runtime.NewScheme()
		Expect(infrav1.AddToScheme(scheme)).To(Succeed())
		Expect(storagev1.AddToScheme(scheme)).To(Succeed())

		client = fake.NewClientBuilder().
			WithObjects(withObjs...).
			WithScheme(scheme).
			WithInterceptorFuncs(funcs).
			Build()

		ok, err = kubeutil.IsEncryptedStorageProfile(
			ctx, client, profileID)
	})

	When("getting the StorageClass returns an error", func() {
		BeforeEach(func() {
			funcs.List = func(
				ctx context.Context,
				client ctrlclient.WithWatch,
				list ctrlclient.ObjectList,
				opts ...ctrlclient.ListOption) error {

				if _, ok := list.(*storagev1.StorageClassList); ok {
					return apierrors.NewInternalError(errors.New(fakeString))
				}

				return client.List(ctx, list, opts...)
			}
		})
		It("should return the error", func() {
			Expect(err).To(MatchError(apierrors.NewInternalError(errors.New(fakeString)).Error()))
			Expect(ok).To(BeFalse())
		})
	})

	When("there are no StorageClasses", func() {
		BeforeEach(func() {
			withObjs = nil
		})
		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not found"))
			Expect(ok).To(BeFalse())
		})
	})

	When("there is a StorageClass but does not match the profile ID", func() {
		BeforeEach(func() {
			profileID += "1"
		})
		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not found"))
			Expect(ok).To(BeFalse())
		})
	})

	When("there is not a StoragePolicy", func() {
		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(apierrors.IsNotFound(err)).To(BeTrue())
			Expect(ok).To(BeFalse())
		})
	})

	When("there is a StoragePolicy that matches the profile ID", func() {
		BeforeEach(func() {
			withObjs = append(withObjs, &storagePolicy)
		})
		It("should return true", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(ok).To(BeTrue())
		})
	})

	Context("when StoragePolicyMutability feature is enabled", func() {
		var vac storagev1.VolumeAttributesClass

		BeforeEach(func() {
			ctx = pkgcfg.WithConfig(pkgcfg.Config{
				PodNamespace: fakeString,
				Features: pkgcfg.FeatureStates{
					StoragePolicyMutability: true,
				},
			})
			vac = storagev1.VolumeAttributesClass{
				ObjectMeta: metav1.ObjectMeta{
					Name: fakeString + "-vac",
					UID:  types.UID(uuid.NewString()),
				},
				Parameters: map[string]string{
					internal.StoragePolicyIDParameter: profileID,
				},
			}
		})

		When("getting the VolumeAttributesClass returns an error", func() {
			BeforeEach(func() {
				funcs.List = func(
					ctx context.Context,
					client ctrlclient.WithWatch,
					list ctrlclient.ObjectList,
					opts ...ctrlclient.ListOption) error {

					if _, ok := list.(*storagev1.VolumeAttributesClassList); ok {
						return apierrors.NewInternalError(errors.New(fakeString))
					}

					return client.List(ctx, list, opts...)
				}
			})
			It("should return the error", func() {
				Expect(err).To(MatchError(apierrors.NewInternalError(errors.New(fakeString)).Error()))
				Expect(ok).To(BeFalse())
			})
		})

		When("there are no VolumeAttributesClasses but StorageClass matches", func() {
			BeforeEach(func() {
				withObjs = []ctrlclient.Object{&storageClass, &storagePolicy}
			})
			It("should return true", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeTrue())
			})
		})

		When("VolumeAttributesClass matches the profile ID", func() {
			BeforeEach(func() {
				// Remove StorageClass to ensure it's found via VAC
				withObjs = []ctrlclient.Object{&vac, &storagePolicy}
			})
			It("should return true", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(BeTrue())
			})
		})

		When("neither matches the profile ID", func() {
			BeforeEach(func() {
				vac.Parameters[internal.StoragePolicyIDParameter] = profileID + "1"
				storageClass.Parameters[internal.StoragePolicyIDParameter] = profileID + "1"
				withObjs = []ctrlclient.Object{&vac, &storageClass}
			})
			It("should return an error", func() {
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("not found"))
				Expect(ok).To(BeFalse())
			})
		})
	})
})

var _ = DescribeTable("GetStoragePolicyObjectName",
	func(in, expOut string) {
		Expect(kubeutil.GetStoragePolicyObjectName(in)).To(Equal(expOut))
	},
	Entry(
		"empty policy ID",
		"",
		""),

	// spellchecker:off
	Entry(
		"invalid policy ID",
		fakeString,
		"pol-51d9d4388a3dccf4"),

	Entry(
		"valid policy ID",
		"b0b48647-dd96-4e24-8ef0-f5ba458d4d2d",
		"pol-b0b48647-8ef0f5ba458d4d2d"),
	// spellchecker:on
)

var _ = Describe("MarkEncryptedStorageClass", func() {
	var (
		ctx           context.Context
		err           error
		client        ctrlclient.Client
		funcs         interceptor.Funcs
		withObjs      []ctrlclient.Object
		storageClass  storagev1.StorageClass
		storagePolicy infrav1.StoragePolicy
		profileID     string
		encrypted     bool
	)

	BeforeEach(func() {
		ctx = pkgcfg.WithConfig(pkgcfg.Config{
			PodNamespace: fakeString,
		})
		funcs = interceptor.Funcs{
			// The real code does a Patch that includes status changes.
			// With WithStatusSubresource, we need to intercept and handle this specially.
			Patch: func(
				ctx context.Context,
				client ctrlclient.WithWatch,
				obj ctrlclient.Object,
				patch ctrlclient.Patch,
				opts ...ctrlclient.PatchOption) error {

				// Save the status before patching (for StoragePolicy)
				var savedStatus *infrav1.StoragePolicyStatus
				if pol, ok := obj.(*infrav1.StoragePolicy); ok {
					savedStatus = pol.Status.DeepCopy()
				}

				// First, apply the spec/metadata patch
				if err := client.Patch(ctx, obj, patch, opts...); err != nil {
					return err
				}

				// Then, apply the status separately (if it's a StoragePolicy and status was set)
				if savedStatus != nil {
					if pol, ok := obj.(*infrav1.StoragePolicy); ok {
						pol.Status = *savedStatus
						return client.Status().Update(ctx, pol)
					}
				}
				return nil
			},
		}
		profileID = uuid.NewString()
		encrypted = true
		storageClass = storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{
				Name: fakeString,
				UID:  types.UID(uuid.NewString()),
			},
			Parameters: map[string]string{
				internal.StoragePolicyIDParameter: profileID,
			},
		}
		storagePolicy = infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(profileID),
				UID:       types.UID(uuid.NewString()),
			},
			Spec: infrav1.StoragePolicySpec{
				ID: profileID,
			},
		}
		withObjs = []ctrlclient.Object{&storageClass}
	})

	JustBeforeEach(func() {
		scheme := runtime.NewScheme()
		Expect(infrav1.AddToScheme(scheme)).To(Succeed())
		Expect(storagev1.AddToScheme(scheme)).To(Succeed())

		client = fake.NewClientBuilder().
			WithObjects(withObjs...).
			WithScheme(scheme).
			WithStatusSubresource(&infrav1.StoragePolicy{}).
			WithInterceptorFuncs(funcs).
			Build()

		err = kubeutil.MarkEncryptedStorageClass(
			ctx, client, storageClass, encrypted)
	})

	When("StorageClass does not have a policy ID", func() {
		BeforeEach(func() {
			storageClass.Parameters = nil
		})
		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err).To(MatchError(kubeutil.ErrMissingParameter{
				ObjectName:    fakeString,
				ObjectKind:    internal.StorageClassKind,
				ParameterName: internal.StoragePolicyIDParameter,
			}))
		})
	})

	When("StoragePolicy does not exist", func() {
		It("should create a new StoragePolicy with encryption status", func() {
			Expect(err).ToNot(HaveOccurred())

			var obj infrav1.StoragePolicy
			Expect(client.Get(ctx, ctrlclient.ObjectKey{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(profileID),
			}, &obj)).To(Succeed())

			Expect(obj.Spec.ID).To(Equal(profileID))
			Expect(obj.Status.Encrypted).To(Equal(encrypted))
			Expect(obj.OwnerReferences).To(HaveLen(1))
			Expect(obj.OwnerReferences[0].UID).To(Equal(storageClass.UID))
			Expect(obj.OwnerReferences[0].Name).To(Equal(storageClass.Name))
		})
	})

	When("creating the StoragePolicy returns an error", func() {
		BeforeEach(func() {
			funcs.Create = func(
				ctx context.Context,
				client ctrlclient.WithWatch,
				obj ctrlclient.Object,
				opts ...ctrlclient.CreateOption) error {

				if _, ok := obj.(*infrav1.StoragePolicy); ok {
					return apierrors.NewInternalError(errors.New(fakeString))
				}

				return client.Create(ctx, obj, opts...)
			}
		})
		It("should return the error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to create StoragePolicy"))
			Expect(err.Error()).To(ContainSubstring(fakeString))
		})
	})

	When("updating the StoragePolicy status returns an error", func() {
		BeforeEach(func() {
			funcs.SubResourceUpdate = func(
				ctx context.Context,
				client ctrlclient.Client,
				subResourceName string,
				obj ctrlclient.Object,
				opts ...ctrlclient.SubResourceUpdateOption) error {

				if _, ok := obj.(*infrav1.StoragePolicy); ok {
					return apierrors.NewInternalError(errors.New(fakeString))
				}

				return client.SubResource(subResourceName).Update(ctx, obj, opts...)
			}
		})
		It("should return the error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to update StoragePolicy"))
			Expect(err.Error()).To(ContainSubstring(fakeString))
		})
	})

	When("StoragePolicy exists and is already marked encrypted with StorageClass as owner", func() {
		BeforeEach(func() {
			storagePolicy.Status.Encrypted = true
			storagePolicy.OwnerReferences = []metav1.OwnerReference{
				{
					APIVersion: storagev1.SchemeGroupVersion.String(),
					Kind:       internal.StorageClassKind,
					Name:       storageClass.Name,
					UID:        storageClass.UID,
				},
			}
			withObjs = append(withObjs, &storagePolicy)
			encrypted = true
		})
		It("should not update the StoragePolicy", func() {
			Expect(err).ToNot(HaveOccurred())

			var obj infrav1.StoragePolicy
			Expect(client.Get(ctx, ctrlclient.ObjectKey{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(profileID),
			}, &obj)).To(Succeed())

			Expect(obj.Status.Encrypted).To(BeTrue())
		})
	})

	When("StoragePolicy exists and is already marked not encrypted with StorageClass as owner", func() {
		BeforeEach(func() {
			storagePolicy.Status.Encrypted = false
			storagePolicy.OwnerReferences = []metav1.OwnerReference{
				{
					APIVersion: storagev1.SchemeGroupVersion.String(),
					Kind:       internal.StorageClassKind,
					Name:       storageClass.Name,
					UID:        storageClass.UID,
				},
			}
			withObjs = append(withObjs, &storagePolicy)
			encrypted = false
		})
		It("should not update the StoragePolicy", func() {
			Expect(err).ToNot(HaveOccurred())

			var obj infrav1.StoragePolicy
			Expect(client.Get(ctx, ctrlclient.ObjectKey{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(profileID),
			}, &obj)).To(Succeed())

			Expect(obj.Status.Encrypted).To(BeFalse())
		})
	})

	When("StoragePolicy exists but encryption status needs to be updated", func() {
		BeforeEach(func() {
			storagePolicy.Status.Encrypted = false
			storagePolicy.OwnerReferences = []metav1.OwnerReference{
				{
					APIVersion: storagev1.SchemeGroupVersion.String(),
					Kind:       internal.StorageClassKind,
					Name:       storageClass.Name,
					UID:        storageClass.UID,
				},
			}
			withObjs = append(withObjs, &storagePolicy)
			encrypted = true
		})
		It("should update the encryption status", func() {
			Expect(err).ToNot(HaveOccurred())

			var obj infrav1.StoragePolicy
			Expect(client.Get(ctx, ctrlclient.ObjectKey{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(profileID),
			}, &obj)).To(Succeed())

			Expect(obj.Status.Encrypted).To(BeTrue())
		})
	})

	When("StoragePolicy exists but StorageClass is not an owner", func() {
		BeforeEach(func() {
			storagePolicy.Status.Encrypted = true
			storagePolicy.OwnerReferences = []metav1.OwnerReference{
				{
					APIVersion: storagev1.SchemeGroupVersion.String(),
					Kind:       internal.StorageClassKind,
					Name:       "other-storage-class",
					UID:        types.UID(uuid.NewString()),
				},
			}
			withObjs = append(withObjs, &storagePolicy)
			encrypted = true
		})
		It("should add StorageClass as an owner", func() {
			Expect(err).ToNot(HaveOccurred())

			var obj infrav1.StoragePolicy
			Expect(client.Get(ctx, ctrlclient.ObjectKey{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(profileID),
			}, &obj)).To(Succeed())

			Expect(obj.OwnerReferences).To(HaveLen(2))
			Expect(obj.Status.Encrypted).To(BeTrue())

			// Check that both owners are present
			var foundOriginal, foundNew bool
			for _, ref := range obj.OwnerReferences {
				if ref.Name == "other-storage-class" {
					foundOriginal = true
				}
				if ref.Name == storageClass.Name && ref.UID == storageClass.UID {
					foundNew = true
				}
			}
			Expect(foundOriginal).To(BeTrue())
			Expect(foundNew).To(BeTrue())
		})
	})

	When("patching the StoragePolicy returns an error", func() {
		BeforeEach(func() {
			storagePolicy.Status.Encrypted = false
			storagePolicy.OwnerReferences = []metav1.OwnerReference{
				{
					APIVersion: storagev1.SchemeGroupVersion.String(),
					Kind:       internal.StorageClassKind,
					Name:       storageClass.Name,
					UID:        storageClass.UID,
				},
			}
			withObjs = append(withObjs, &storagePolicy)
			encrypted = true

			funcs.Patch = func(
				ctx context.Context,
				client ctrlclient.WithWatch,
				obj ctrlclient.Object,
				patch ctrlclient.Patch,
				opts ...ctrlclient.PatchOption) error {

				if _, ok := obj.(*infrav1.StoragePolicy); ok {
					return apierrors.NewInternalError(errors.New(fakeString))
				}

				return client.Patch(ctx, obj, patch, opts...)
			}
		})
		It("should return the error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to patch StoragePolicy"))
			Expect(err.Error()).To(ContainSubstring(fakeString))
		})
	})

	When("getting the StoragePolicy returns a non-404 error", func() {
		BeforeEach(func() {
			funcs.Get = func(
				ctx context.Context,
				client ctrlclient.WithWatch,
				key ctrlclient.ObjectKey,
				obj ctrlclient.Object,
				opts ...ctrlclient.GetOption) error {

				if _, ok := obj.(*infrav1.StoragePolicy); ok {
					return apierrors.NewInternalError(errors.New(fakeString))
				}

				return client.Get(ctx, key, obj, opts...)
			}
		})
		It("should return the error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring(fakeString))
		})
	})
})

var _ = Describe("IsHostLocalStorageProfile", func() {
	var (
		ctx           context.Context
		client        ctrlclient.Client
		withObjs      []ctrlclient.Object
		storageClass  storagev1.StorageClass
		storagePolicy infrav1.StoragePolicy
		profileID     string
	)

	BeforeEach(func() {
		ctx = pkgcfg.WithConfig(pkgcfg.Config{PodNamespace: fakeString})
		profileID = uuid.NewString()
		storageClass = storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{Name: fakeString},
			Parameters: map[string]string{
				internal.StoragePolicyIDParameter: profileID,
			},
		}
		storagePolicy = infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: fakeString,
				Name:      kubeutil.GetStoragePolicyObjectName(profileID),
			},
			Spec:   infrav1.StoragePolicySpec{ID: profileID},
			Status: infrav1.StoragePolicyStatus{HostLocal: new(true)},
		}
		withObjs = []ctrlclient.Object{&storageClass, &storagePolicy}
	})

	JustBeforeEach(func() {
		scheme := runtime.NewScheme()
		Expect(infrav1.AddToScheme(scheme)).To(Succeed())
		Expect(storagev1.AddToScheme(scheme)).To(Succeed())

		client = fake.NewClientBuilder().
			WithObjects(withObjs...).
			WithScheme(scheme).
			Build()
	})

	When("the policy declares host-local storage", func() {
		It("reports true", func() {
			Expect(kubeutil.IsHostLocalStorageProfile(
				ctx, client, profileID)).To(BeTrue())
		})
	})

	When("the policy does not declare host-local storage", func() {
		BeforeEach(func() {
			storagePolicy.Status.HostLocal = new(false)
		})

		It("reports false", func() {
			Expect(kubeutil.IsHostLocalStorageProfile(
				ctx, client, profileID)).To(BeFalse())
		})
	})

	When("the StoragePolicy does not exist", func() {
		BeforeEach(func() {
			withObjs = []ctrlclient.Object{&storageClass}
		})

		It("returns an error rather than false, so callers retry instead of "+
			"treating host-local storage as ordinary storage", func() {

			_, err := kubeutil.IsHostLocalStorageProfile(ctx, client, profileID)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to get StoragePolicy"))
		})
	})

	When("the StoragePolicy status has not been reconciled yet", func() {
		BeforeEach(func() {
			storagePolicy.Status.HostLocal = nil
		})

		It("returns an error rather than false, so callers retry", func() {
			_, err := kubeutil.IsHostLocalStorageProfile(ctx, client, profileID)
			Expect(err).To(MatchError(ContainSubstring("has not been reconciled yet")))
		})
	})

	When("the profile ID is empty", func() {
		It("returns an error", func() {
			_, err := kubeutil.IsHostLocalStorageProfile(ctx, client, "")
			Expect(err).To(MatchError("storage policy profile ID is empty"))
		})
	})

})

var _ = Describe("IsVirtualMachineDataSourceRef", func() {
	newPVC := func(
		apiGroup *string, kind, name string) corev1.PersistentVolumeClaim {

		return corev1.PersistentVolumeClaim{
			Spec: corev1.PersistentVolumeClaimSpec{
				DataSourceRef: &corev1.TypedObjectReference{
					APIGroup: apiGroup,
					Kind:     kind,
					Name:     name,
				},
			},
		}
	}

	It("is true for a data source that is the named VM", func() {
		pvc := newPVC(ptr.To(vmopv1.GroupVersion.Group), "VirtualMachine", "my-vm")
		Expect(kubeutil.IsVirtualMachineDataSourceRef(pvc, "my-vm")).To(BeTrue())
	})

	It("is false for a data source that is another VM", func() {
		pvc := newPVC(ptr.To(vmopv1.GroupVersion.Group), "VirtualMachine", "other-vm")
		Expect(kubeutil.IsVirtualMachineDataSourceRef(pvc, "my-vm")).To(BeFalse())
	})

	It("is false for a data source of another kind", func() {
		pvc := newPVC(ptr.To("snapshot.storage.k8s.io"), "VolumeSnapshot", "my-vm")
		Expect(kubeutil.IsVirtualMachineDataSourceRef(pvc, "my-vm")).To(BeFalse())
	})

	It("is false for a data source without an API group", func() {
		pvc := newPVC(nil, "VirtualMachine", "my-vm")
		Expect(kubeutil.IsVirtualMachineDataSourceRef(pvc, "my-vm")).To(BeFalse())
	})

	It("is false without a data source", func() {
		Expect(kubeutil.IsVirtualMachineDataSourceRef(
			corev1.PersistentVolumeClaim{}, "my-vm")).To(BeFalse())
	})
})

var _ = Describe("GetStoragePolicyIDForPVC", func() {
	var (
		ctx      context.Context
		client   ctrlclient.Client
		withObjs []ctrlclient.Object
		pvc      corev1.PersistentVolumeClaim
	)

	BeforeEach(func() {
		ctx = pkgcfg.NewContext()
		withObjs = []ctrlclient.Object{
			&storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{Name: "my-sc"},
				Parameters: map[string]string{
					internal.StoragePolicyIDParameter: "sc-policy",
				},
			},
			&storagev1.VolumeAttributesClass{
				ObjectMeta: metav1.ObjectMeta{Name: "my-vac"},
				Parameters: map[string]string{
					internal.StoragePolicyIDParameter: "vac-policy",
				},
			},
		}
		pvc = corev1.PersistentVolumeClaim{
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName:          ptr.To("my-sc"),
				VolumeAttributesClassName: ptr.To("my-vac"),
			},
		}
	})

	JustBeforeEach(func() {
		scheme := runtime.NewScheme()
		Expect(storagev1.AddToScheme(scheme)).To(Succeed())
		client = fake.NewClientBuilder().
			WithObjects(withObjs...).
			WithScheme(scheme).
			Build()
	})

	When("StoragePolicyMutability is disabled", func() {
		It("returns the StorageClass's policy", func() {
			Expect(kubeutil.GetStoragePolicyIDForPVC(ctx, client, pvc)).
				To(Equal("sc-policy"))
		})
	})

	When("StoragePolicyMutability is enabled", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.StoragePolicyMutability = true
			})
		})

		It("returns the VolumeAttributesClass's policy", func() {
			Expect(kubeutil.GetStoragePolicyIDForPVC(ctx, client, pvc)).
				To(Equal("vac-policy"))
		})

		When("the PVC has no VolumeAttributesClass", func() {
			BeforeEach(func() {
				pvc.Spec.VolumeAttributesClassName = nil
			})

			It("returns the StorageClass's policy", func() {
				Expect(kubeutil.GetStoragePolicyIDForPVC(ctx, client, pvc)).
					To(Equal("sc-policy"))
			})
		})

		When("the VolumeAttributesClass does not exist", func() {
			BeforeEach(func() {
				withObjs = withObjs[:1]
			})

			It("returns an error", func() {
				_, err := kubeutil.GetStoragePolicyIDForPVC(ctx, client, pvc)
				Expect(err).To(MatchError(ContainSubstring(
					`failed to get storage policy ID from VolumeAttributesClass "my-vac"`)))
			})
		})
	})

	When("the PVC has no StorageClass", func() {
		BeforeEach(func() {
			pvc.Spec.StorageClassName = nil
		})

		It("returns no policy", func() {
			Expect(kubeutil.GetStoragePolicyIDForPVC(ctx, client, pvc)).
				To(BeEmpty())
		})
	})

	When("the StorageClass does not exist", func() {
		BeforeEach(func() {
			withObjs = withObjs[1:]
		})

		It("returns an error", func() {
			_, err := kubeutil.GetStoragePolicyIDForPVC(ctx, client, pvc)
			Expect(err).To(MatchError(ContainSubstring(
				`failed to get storage policy ID from StorageClass "my-sc"`)))
		})
	})
})
