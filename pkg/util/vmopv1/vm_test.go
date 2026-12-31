// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmopv1_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	byokv1 "github.com/vmware-tanzu/vm-operator/external/byok/api/v1alpha1"
	cnsv1alpha1 "github.com/vmware-tanzu/vm-operator/external/vsphere-csi-driver/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/cource"
	spqutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/spq"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("ErrImageNotFound", func() {
	It("should return true from apierrors.IsNotFound", func() {
		Expect(apierrors.IsNotFound(vmopv1util.ErrImageNotFound{})).To(BeTrue())
	})
})

var _ = Describe("ResolveImageName", func() {

	const (
		actualNamespace = "my-namespace"

		nsImg1ID   = "vmi-1"
		nsImg1Name = "image-a"

		nsImg2ID   = "vmi-2"
		nsImg2Name = "image-b"

		nsImg3ID   = "vmi-3"
		nsImg3Name = "image-b"

		nsImg4ID   = "vmi-4"
		nsImg4Name = "image-c"

		clImg1ID   = "vmi-5"
		clImg1Name = "image-d"

		clImg2ID   = "vmi-6"
		clImg2Name = "image-e"

		clImg3ID   = "vmi-7"
		clImg3Name = "image-e"

		clImg4ID   = "vmi-8"
		clImg4Name = "image-c"
	)

	var (
		name      string
		namespace string
		client    ctrlclient.Client
		err       error
		obj       ctrlclient.Object
	)

	BeforeEach(func() {
		namespace = actualNamespace

		newNsImgFn := func(id, name string) *vmopv1.VirtualMachineImage {
			img := builder.DummyVirtualMachineImage(id)
			img.Namespace = actualNamespace
			img.Status.Name = name
			return img
		}

		newClImgFn := func(id, name string) *vmopv1.ClusterVirtualMachineImage {
			img := builder.DummyClusterVirtualMachineImage(id)
			img.Status.Name = name
			return img
		}

		// Replace the client with a fake client that has the index of VM images.
		client = fake.NewClientBuilder().WithScheme(builder.NewScheme()).
			WithIndex(
				&vmopv1.VirtualMachineImage{},
				"status.name",
				func(rawObj ctrlclient.Object) []string {
					image := rawObj.(*vmopv1.VirtualMachineImage)
					return []string{image.Status.Name}
				}).
			WithIndex(&vmopv1.ClusterVirtualMachineImage{},
				"status.name",
				func(rawObj ctrlclient.Object) []string {
					image := rawObj.(*vmopv1.ClusterVirtualMachineImage)
					return []string{image.Status.Name}
				}).
			WithObjects(
				newNsImgFn(nsImg1ID, nsImg1Name),
				newNsImgFn(nsImg2ID, nsImg2Name),
				newNsImgFn(nsImg3ID, nsImg3Name),
				newNsImgFn(nsImg4ID, nsImg4Name),
				newClImgFn(clImg1ID, clImg1Name),
				newClImgFn(clImg2ID, clImg2Name),
				newClImgFn(clImg3ID, clImg3Name),
				newClImgFn(clImg4ID, clImg4Name),
			).
			Build()
	})

	JustBeforeEach(func() {
		obj, err = vmopv1util.ResolveImageName(
			context.Background(), client, namespace, name)
	})

	When("name is vmi", func() {
		When("no image exists", func() {
			const missingVmi = "vmi-9999999"
			BeforeEach(func() {
				name = missingVmi
			})
			It("should return an error", func() {
				Expect(err).To(HaveOccurred())
				Expect(apierrors.IsNotFound(err)).To(BeTrue())
				Expect(err).To(BeAssignableToTypeOf(vmopv1util.ErrImageNotFound{}))
				Expect(err.Error()).To(Equal(fmt.Sprintf("no VM image exists for %q in namespace or cluster scope", missingVmi)))
				Expect(obj).To(BeNil())
			})
		})
		When("img is namespace-scoped", func() {
			BeforeEach(func() {
				name = nsImg1ID
			})
			It("should return image ref", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(obj).To(BeAssignableToTypeOf(&vmopv1.VirtualMachineImage{}))
				img := obj.(*vmopv1.VirtualMachineImage)
				Expect(img.Name).To(Equal(nsImg1ID))
			})
		})
		When("img is cluster-scoped", func() {
			BeforeEach(func() {
				name = clImg1ID
			})
			It("should return image ref", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(obj).To(BeAssignableToTypeOf(&vmopv1.ClusterVirtualMachineImage{}))
				img := obj.(*vmopv1.ClusterVirtualMachineImage)
				Expect(img.Name).To(Equal(clImg1ID))
			})
		})
	})

	When("name is display name", func() {
		BeforeEach(func() {
			name = nsImg1Name
		})
		It("should return image ref", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(obj).To(BeAssignableToTypeOf(&vmopv1.VirtualMachineImage{}))
			img := obj.(*vmopv1.VirtualMachineImage)
			Expect(img.Name).To(Equal(nsImg1ID))
		})
	})
	When("name is empty", func() {
		BeforeEach(func() {
			name = ""
		})
		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(Equal("imgName is empty"))
			Expect(obj).To(BeNil())
		})
	})

	When("name matches multiple, namespaced-scoped images", func() {
		BeforeEach(func() {
			name = nsImg2Name
		})
		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(Equal(fmt.Sprintf("multiple VM images exist for %q in namespace scope", nsImg2Name)))
			Expect(obj).To(BeNil())
		})
	})

	When("name matches multiple, cluster-scoped images", func() {
		BeforeEach(func() {
			name = clImg2Name
		})
		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(Equal(fmt.Sprintf("multiple VM images exist for %q in cluster scope", clImg2Name)))
			Expect(obj).To(BeNil())
		})
	})

	When("name matches both namespace and cluster-scoped images", func() {
		BeforeEach(func() {
			name = clImg4Name
		})
		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(Equal(fmt.Sprintf("multiple VM images exist for %q in namespace and cluster scope", clImg4Name)))
			Expect(obj).To(BeNil())
		})
	})

	When("name does not match any namespace or cluster-scoped images", func() {
		const invalidImageID = "invalid"
		BeforeEach(func() {
			name = invalidImageID
		})
		It("should return an error", func() {
			Expect(err).To(HaveOccurred())
			Expect(apierrors.IsNotFound(err)).To(BeTrue())
			Expect(err).To(BeAssignableToTypeOf(vmopv1util.ErrImageNotFound{}))
			Expect(err.Error()).To(Equal(fmt.Sprintf("no VM image exists for %q in namespace or cluster scope", invalidImageID)))
			Expect(obj).To(BeNil())
		})
	})

	When("name matches a single namespace-scoped image", func() {
		BeforeEach(func() {
			name = nsImg1Name
		})
		It("should return image ref", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(obj).To(BeAssignableToTypeOf(&vmopv1.VirtualMachineImage{}))
			img := obj.(*vmopv1.VirtualMachineImage)
			Expect(img.Name).To(Equal(nsImg1ID))
		})
	})

	When("name matches a single cluster-scoped image", func() {
		BeforeEach(func() {
			name = clImg1Name
		})
		It("should return image ref", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(obj).To(BeAssignableToTypeOf(&vmopv1.ClusterVirtualMachineImage{}))
			img := obj.(*vmopv1.ClusterVirtualMachineImage)
			Expect(img.Name).To(Equal(clImg1ID))
		})
	})
})

var _ = DescribeTable("DetermineHardwareVersion",
	func(
		vm vmopv1.VirtualMachine,
		configSpec vimtypes.VirtualMachineConfigSpec,
		imgStatus vmopv1.VirtualMachineImageStatus,
		expected vimtypes.HardwareVersion,
	) {
		Ω(vmopv1util.DetermineHardwareVersion(vm, configSpec, imgStatus)).Should(Equal(expected))
	},
	Entry(
		"empty inputs",
		vmopv1.VirtualMachine{},
		vimtypes.VirtualMachineConfigSpec{},
		vmopv1.VirtualMachineImageStatus{},
		vimtypes.HardwareVersion(0),
	),
	Entry(
		"spec.minHardwareVersion is 11",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				MinHardwareVersion: 11,
			},
		},
		vimtypes.VirtualMachineConfigSpec{},
		vmopv1.VirtualMachineImageStatus{},
		vimtypes.HardwareVersion(11),
	),
	Entry(
		"spec.minHardwareVersion is 11, configSpec.version is 13",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				MinHardwareVersion: 11,
			},
		},
		vimtypes.VirtualMachineConfigSpec{
			Version: "vmx-13",
		},
		vmopv1.VirtualMachineImageStatus{},
		vimtypes.HardwareVersion(13),
	),
	Entry(
		"spec.minHardwareVersion is 11, configSpec.version is invalid",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				MinHardwareVersion: 11,
			},
		},
		vimtypes.VirtualMachineConfigSpec{
			Version: "invalid",
		},
		vmopv1.VirtualMachineImageStatus{},
		vimtypes.HardwareVersion(11),
	),
	Entry(
		"spec.minHardwareVersion is 11, configSpec has pci pass-through",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				MinHardwareVersion: 11,
			},
		},
		vimtypes.VirtualMachineConfigSpec{
			DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
				&vimtypes.VirtualDeviceConfigSpec{
					Device: &vimtypes.VirtualPCIPassthrough{},
				},
			},
		},
		vmopv1.VirtualMachineImageStatus{},
		pkgconst.MinSupportedHWVersionForPCIPassthruDevices,
	),
	Entry(
		"spec.minHardwareVersion is 11, vm has pvc",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				MinHardwareVersion: 11,
				Volumes: []vmopv1.VirtualMachineVolume{
					{
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{},
						},
					},
				},
			},
		},
		vimtypes.VirtualMachineConfigSpec{},
		vmopv1.VirtualMachineImageStatus{},
		pkgconst.MinSupportedHWVersionForPVC,
	),
	Entry(
		"spec.minHardwareVersion is 11, configSpec has pci pass-through, image version is 20",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				MinHardwareVersion: 11,
			},
		},
		vimtypes.VirtualMachineConfigSpec{
			DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
				&vimtypes.VirtualDeviceConfigSpec{
					Device: &vimtypes.VirtualPCIPassthrough{},
				},
			},
		},
		vmopv1.VirtualMachineImageStatus{
			HardwareVersion: &[]int32{20}[0],
		},
		vimtypes.HardwareVersion(20),
	),
	Entry(
		"spec.minHardwareVersion is 11, vm has pvc, image version is 20",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				MinHardwareVersion: 11,
				Volumes: []vmopv1.VirtualMachineVolume{
					{
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{},
						},
					},
				},
			},
		},
		vimtypes.VirtualMachineConfigSpec{},
		vmopv1.VirtualMachineImageStatus{
			HardwareVersion: &[]int32{20}[0],
		},
		vimtypes.HardwareVersion(20),
	),
	Entry(
		"spec.minHardwareVersion is 11, vm has vTPM, image version is 10",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				MinHardwareVersion: 11,
			},
		},
		vimtypes.VirtualMachineConfigSpec{
			DeviceChange: []vimtypes.BaseVirtualDeviceConfigSpec{
				&vimtypes.VirtualDeviceConfigSpec{
					Device: &vimtypes.VirtualTPM{},
				},
			},
		},
		vmopv1.VirtualMachineImageStatus{
			HardwareVersion: &[]int32{10}[0],
		},
		pkgconst.MinSupportedHWVersionForVTPM,
	),
)

var _ = DescribeTable("HasPVC",
	func(
		vm vmopv1.VirtualMachine,
		expected bool,
	) {
		Ω(vmopv1util.HasPVC(vm)).Should(Equal(expected))
	},
	Entry(
		"spec.volumes is empty",
		vmopv1.VirtualMachine{},
		false,
	),
	Entry(
		"spec.volumes is non-empty with no pvcs",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Volumes: []vmopv1.VirtualMachineVolume{
					{
						Name: "hello",
					},
				},
			},
		},
		false,
	),
	Entry(
		"spec.volumes is non-empty with at least one pvc",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Volumes: []vmopv1.VirtualMachineVolume{
					{
						Name: "hello",
					},
					{
						Name: "world",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{},
						},
					},
				},
			},
		},
		true,
	),
)

var _ = DescribeTable("IsClasslessVM",
	func(
		vm vmopv1.VirtualMachine,
		expected bool,
	) {
		Ω(vmopv1util.IsClasslessVM(vm)).Should(Equal(expected))
	},
	Entry(
		"spec.className is empty",
		vmopv1.VirtualMachine{},
		true,
	),
	Entry(
		"spec.className is non-empty",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				ClassName: "small",
			},
		},
		false,
	),
)

var _ = DescribeTable("IsImageLessVM",
	func(
		vm vmopv1.VirtualMachine,
		expected bool,
	) {
		Ω(vmopv1util.IsImagelessVM(vm)).Should(Equal(expected))
	},
	Entry(
		"spec.image is nil and spec.imageName is empty",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Image:     nil,
				ImageName: "",
			},
		},
		true,
	),
	Entry(
		"spec.image is not nil and spec.imageName is empty",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Image:     &vmopv1.VirtualMachineImageRef{},
				ImageName: "",
			},
		},
		false,
	),
	Entry(
		"spec.image is nil and spec.imageName is non-empty",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Image:     nil,
				ImageName: "non-empty",
			},
		},
		false,
	),
	Entry(
		"spec.image is not nil and spec.imageName is non-empty",
		vmopv1.VirtualMachine{
			Spec: vmopv1.VirtualMachineSpec{
				Image:     &vmopv1.VirtualMachineImageRef{},
				ImageName: "non-empty",
			},
		},
		false,
	),
)

var _ = DescribeTable("ImageRefsEqual",
	func(
		ref1 *vmopv1.VirtualMachineImageRef,
		ref2 *vmopv1.VirtualMachineImageRef,
		expected bool,
	) {
		Ω(vmopv1util.ImageRefsEqual(ref1, ref2)).Should(Equal(expected))
	},
	Entry(
		"both refs nil",
		nil,
		nil,
		true,
	),
	Entry(
		"ref1 is nil, ref2 is not",
		nil,
		&vmopv1.VirtualMachineImageRef{
			Name: "dummy",
		},
		false,
	),
	Entry(
		"ref1 is not nil, ref2 is nil",
		&vmopv1.VirtualMachineImageRef{
			Name: "dummy",
		},
		nil,
		false,
	),
	Entry(
		"both not nil, one containing an extra field",
		&vmopv1.VirtualMachineImageRef{
			Name: "dummy",
		},
		&vmopv1.VirtualMachineImageRef{
			Name: "dummy",
			Kind: "ClusterVirtualMachineImage",
		},
		false,
	),
	Entry(
		"both not nil, same values",
		&vmopv1.VirtualMachineImageRef{
			Name: "dummy",
		},
		&vmopv1.VirtualMachineImageRef{
			Name: "dummy",
		},
		true,
	),
)

var _ = Describe("SyncStorageUsageForStorageClass", func() {
	var (
		ctx          context.Context
		namespace    string
		storageClass string
		chanEvent    chan event.GenericEvent
	)
	BeforeEach(func() {
		ctx = cource.NewContext()
		namespace = "my-namespace"
		storageClass = "my-storage-class"
		chanEvent = spqutil.FromContext(ctx)
	})
	JustBeforeEach(func() {
		vmopv1util.SyncStorageUsageForStorageClass(ctx, namespace, storageClass)
	})
	When("namespace is empty", func() {
		BeforeEach(func() {
			namespace = ""
		})
		Specify("no event should be received", func() {
			Consistently(chanEvent).ShouldNot(Receive())
		})
	})
	When("storageClassName is empty", func() {
		BeforeEach(func() {
			storageClass = ""
		})
		Specify("no event should be received", func() {
			Consistently(chanEvent).ShouldNot(Receive())
		})
	})
	When("namespace and storageClassName are both non-empty", func() {
		Specify("an event for the StorageClass should be received", func() {
			e := <-chanEvent
			Expect(e).ToNot(BeNil())
			Expect(e.Object).ToNot(BeNil())
			Expect(e.Object.GetNamespace()).To(Equal(namespace))
			Expect(e.Object.GetName()).To(Equal(storageClass))
			Expect(e.Object.GetObjectKind().GroupVersionKind().Kind).To(
				Equal(spqutil.StorageClassKind))
		})
	})
})

var _ = Describe("SyncStorageUsageForVM", func() {
	type syncEvent struct {
		namespace string
		kind      string
		name      string
	}

	var (
		ctx        context.Context
		vm         *vmopv1.VirtualMachine
		mutability bool
		chanEvent  chan event.GenericEvent
	)

	BeforeEach(func() {
		mutability = false
		vm = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: "my-namespace",
				Name:      "my-vm",
			},
			Spec: vmopv1.VirtualMachineSpec{
				StorageClass:              "my-storage-class",
				VolumeAttributesClassName: "my-vac",
			},
		}
	})

	JustBeforeEach(func() {
		ctx = pkgcfg.WithContext(cource.NewContext(), pkgcfg.Default())
		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.Features.StoragePolicyMutability = mutability
		})
		chanEvent = spqutil.FromContext(ctx)
		vmopv1util.SyncStorageUsageForVM(ctx, vm)
	})

	// receive waits for the expected number of events and then asserts no
	// more events are sent.
	receive := func(expected int) []syncEvent {
		var events []syncEvent
		for range expected {
			var e event.GenericEvent
			Eventually(chanEvent).Should(Receive(&e))
			events = append(events, syncEvent{
				namespace: e.Object.GetNamespace(),
				kind:      e.Object.GetObjectKind().GroupVersionKind().Kind,
				name:      e.Object.GetName(),
			})
		}
		Consistently(chanEvent).ShouldNot(Receive())
		return events
	}

	storageClassEvent := syncEvent{
		namespace: "my-namespace",
		kind:      spqutil.StorageClassKind,
		name:      "my-storage-class",
	}
	vacEvent := syncEvent{
		namespace: "my-namespace",
		kind:      spqutil.VolumeAttributesClassKind,
		name:      "my-vac",
	}

	When("the StoragePolicyMutability capability is disabled", func() {
		It("syncs only the StorageClass, even if the VM has a VolumeAttributesClass", func() {
			Expect(receive(1)).To(ConsistOf(storageClassEvent))
		})

		When("the VM does not have a VolumeAttributesClass", func() {
			BeforeEach(func() {
				vm.Spec.VolumeAttributesClassName = ""
			})
			It("syncs only the StorageClass", func() {
				Expect(receive(1)).To(ConsistOf(storageClassEvent))
			})
		})
	})

	When("the StoragePolicyMutability capability is enabled", func() {
		BeforeEach(func() {
			mutability = true
		})

		When("the VM has a StorageClass and a VolumeAttributesClass", func() {
			It("syncs both, the StorageClass for VM deletion and snapshots", func() {
				Expect(receive(2)).To(ConsistOf(storageClassEvent, vacEvent))
			})
		})

		When("the VM does not have a VolumeAttributesClass", func() {
			BeforeEach(func() {
				vm.Spec.VolumeAttributesClassName = ""
			})
			It("syncs only the StorageClass", func() {
				Expect(receive(1)).To(ConsistOf(storageClassEvent))
			})
		})

		When("the VM does not have a StorageClass", func() {
			BeforeEach(func() {
				vm.Spec.StorageClass = ""
			})
			It("syncs only the VolumeAttributesClass", func() {
				Expect(receive(1)).To(ConsistOf(vacEvent))
			})
		})

		When("the VM has neither a StorageClass nor a VolumeAttributesClass", func() {
			BeforeEach(func() {
				vm.Spec.StorageClass = ""
				vm.Spec.VolumeAttributesClassName = ""
			})
			It("does not sync anything", func() {
				Expect(receive(0)).To(BeEmpty())
			})
		})

		When("the VM does not have a namespace", func() {
			BeforeEach(func() {
				vm.Namespace = ""
			})
			It("does not sync anything", func() {
				Expect(receive(0)).To(BeEmpty())
			})
		})
	})
})

var _ = Describe("EncryptionClassToVirtualMachineMapper", func() {
	const (
		encryptionClassName = "my-encryption-class"
		keyProviderID       = "my-key-provider-id"
		keyID               = "my-key-id"
		namespaceName       = "fake"
	)

	var (
		ctx       context.Context
		k8sClient ctrlclient.Client
		withObjs  []ctrlclient.Object
		withFuncs interceptor.Funcs
		obj       ctrlclient.Object
		mapFn     handler.MapFunc
		mapFnCtx  context.Context
		mapFnObj  ctrlclient.Object
		reqs      []reconcile.Request
	)
	BeforeEach(func() {
		reqs = nil
		withObjs = nil
		withFuncs = interceptor.Funcs{}

		ctx = context.Background()
		mapFnCtx = ctx

		obj = &byokv1.EncryptionClass{
			ObjectMeta: metav1.ObjectMeta{
				Name:      encryptionClassName,
				Namespace: namespaceName,
			},
			Spec: byokv1.EncryptionClassSpec{
				KeyProvider: keyProviderID,
				KeyID:       keyID,
			},
		}
		mapFnObj = obj
	})
	JustBeforeEach(func() {
		withObjs = append(withObjs, obj)
		k8sClient = builder.NewFakeClientWithInterceptors(withFuncs, withObjs...)
		Expect(k8sClient).ToNot(BeNil())
	})
	When("panic is expected", func() {
		When("ctx is nil", func() {
			JustBeforeEach(func() {
				ctx = nil
			})
			It("should panic", func() {
				Expect(func() {
					_ = vmopv1util.EncryptionClassToVirtualMachineMapper(
						ctx,
						k8sClient)
				}).To(PanicWith("context is nil"))
			})
		})
		When("k8sClient is nil", func() {
			JustBeforeEach(func() {
				k8sClient = nil
			})
			It("should panic", func() {
				Expect(func() {
					_ = vmopv1util.EncryptionClassToVirtualMachineMapper(
						ctx,
						k8sClient)
				}).To(PanicWith("k8sClient is nil"))
			})
		})
		Context("mapFn", func() {
			JustBeforeEach(func() {
				mapFn = vmopv1util.EncryptionClassToVirtualMachineMapper(
					ctx,
					k8sClient)
				Expect(mapFn).ToNot(BeNil())
			})
			When("ctx is nil", func() {
				BeforeEach(func() {
					mapFnCtx = nil
				})
				It("should panic", func() {
					Expect(func() {
						_ = mapFn(mapFnCtx, mapFnObj)
					}).To(PanicWith("context is nil"))
				})
			})
			When("object is nil", func() {
				BeforeEach(func() {
					mapFnObj = nil
				})
				It("should panic", func() {
					Expect(func() {
						_ = mapFn(mapFnCtx, mapFnObj)
					}).To(PanicWith("object is nil"))
				})
			})
			When("object is invalid", func() {
				BeforeEach(func() {
					mapFnObj = &vmopv1.VirtualMachine{}
				})
				It("should panic", func() {
					Expect(func() {
						_ = mapFn(mapFnCtx, mapFnObj)
					}).To(PanicWith(fmt.Sprintf("object is %T", mapFnObj)))
				})
			})
		})
	})
	When("panic is not expected", func() {
		JustBeforeEach(func() {
			mapFn = vmopv1util.EncryptionClassToVirtualMachineMapper(
				ctx,
				k8sClient)
			Expect(mapFn).ToNot(BeNil())
			reqs = mapFn(mapFnCtx, mapFnObj)
			_ = reqs
		})
		When("there is an error listing vms", func() {
			BeforeEach(func() {
				withFuncs.List = func(
					ctx context.Context,
					client ctrlclient.WithWatch,
					list ctrlclient.ObjectList,
					opts ...ctrlclient.ListOption) error {

					if _, ok := list.(*vmopv1.VirtualMachineList); ok {
						return errors.New("fake")
					}
					return client.List(ctx, list, opts...)
				}
			})
			Specify("no reconcile requests should be returned", func() {
				Expect(reqs).To(BeEmpty())
			})
		})
		When("there are no matching vms", func() {
			BeforeEach(func() {
				withObjs = append(withObjs,
					&vmopv1.VirtualMachine{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespaceName,
							Name:      "vm-1",
						},
					},
					&vmopv1.VirtualMachine{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespaceName,
							Name:      "vm-2",
						},
						Spec: vmopv1.VirtualMachineSpec{
							Crypto: &vmopv1.VirtualMachineCryptoSpec{},
						},
					},
					&vmopv1.VirtualMachine{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespaceName,
							Name:      "vm-3",
						},
						Spec: vmopv1.VirtualMachineSpec{
							Crypto: &vmopv1.VirtualMachineCryptoSpec{
								EncryptionClassName: encryptionClassName + "1",
							},
						},
					},
				)
			})
			Specify("no reconcile requests should be returned", func() {
				Expect(reqs).To(BeEmpty())
			})
		})
		When("there is a single matching vm", func() {
			BeforeEach(func() {
				withObjs = append(withObjs,
					&vmopv1.VirtualMachine{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespaceName,
							Name:      "vm-1",
						},
					},
					&vmopv1.VirtualMachine{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespaceName,
							Name:      "vm-2",
						},
						Spec: vmopv1.VirtualMachineSpec{
							Crypto: &vmopv1.VirtualMachineCryptoSpec{},
						},
					},
					&vmopv1.VirtualMachine{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespaceName,
							Name:      "vm-3",
						},
						Spec: vmopv1.VirtualMachineSpec{
							Crypto: &vmopv1.VirtualMachineCryptoSpec{
								EncryptionClassName: encryptionClassName,
							},
						},
					},
				)
			})
			Specify("one reconcile request should be returned", func() {
				Expect(reqs).To(ConsistOf(
					reconcile.Request{
						NamespacedName: types.NamespacedName{
							Namespace: namespaceName,
							Name:      "vm-3",
						},
					},
				))
			})
		})
		When("there are multiple matching vms", func() {
			BeforeEach(func() {
				withObjs = append(withObjs,
					&vmopv1.VirtualMachine{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespaceName,
							Name:      "vm-1",
						},
					},
					&vmopv1.VirtualMachine{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespaceName,
							Name:      "vm-2",
						},
						Spec: vmopv1.VirtualMachineSpec{
							Crypto: &vmopv1.VirtualMachineCryptoSpec{},
						},
					},
					&vmopv1.VirtualMachine{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespaceName,
							Name:      "vm-3",
						},
						Spec: vmopv1.VirtualMachineSpec{
							Crypto: &vmopv1.VirtualMachineCryptoSpec{
								EncryptionClassName: encryptionClassName,
							},
						},
					},
					&vmopv1.VirtualMachine{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespaceName,
							Name:      "vm-4",
						},
						Spec: vmopv1.VirtualMachineSpec{
							Crypto: &vmopv1.VirtualMachineCryptoSpec{
								EncryptionClassName: encryptionClassName,
							},
						},
					},
					&vmopv1.VirtualMachine{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: namespaceName,
							Name:      "vm-5",
						},
						Spec: vmopv1.VirtualMachineSpec{
							Crypto: &vmopv1.VirtualMachineCryptoSpec{
								EncryptionClassName: encryptionClassName,
							},
						},
					},
				)
			})
			Specify("an equal number of requests should be returned", func() {
				Expect(reqs).To(ConsistOf(
					reconcile.Request{
						NamespacedName: types.NamespacedName{
							Namespace: namespaceName,
							Name:      "vm-4",
						},
					},
					reconcile.Request{
						NamespacedName: types.NamespacedName{
							Namespace: namespaceName,
							Name:      "vm-5",
						},
					},
					reconcile.Request{
						NamespacedName: types.NamespacedName{
							Namespace: namespaceName,
							Name:      "vm-3",
						},
					},
				))
			})
		})
	})
})

var _ = DescribeTable("IsKubernetesNode",
	func(
		vm vmopv1.VirtualMachine,
		expected bool,
	) {
		Ω(vmopv1util.IsKubernetesNode(vm)).Should(Equal(expected))
	},
	Entry(
		"does not have label",
		vmopv1.VirtualMachine{},
		false,
	),
	Entry(
		"has label",
		vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Labels: map[string]string{
					vmopv1util.KubernetesNodeLabelKey: "",
				},
			},
		},
		true,
	),
)

var _ = DescribeTable("GetContextWithWorkloadDomainIsolation",
	func(
		ctx context.Context,
		vm vmopv1.VirtualMachine,
		expected, identical bool,
	) {
		c := vmopv1util.GetContextWithWorkloadDomainIsolation(ctx, &vm)
		Ω(pkgcfg.FromContext(c).Features.WorkloadDomainIsolation).Should(Equal(expected))
		if identical {
			Ω(c).Should(BeIdenticalTo(ctx))
		} else {
			Ω(c).ShouldNot(BeIdenticalTo(ctx))
		}
	},
	Entry(
		"is not kubernetes node",
		pkgcfg.NewContext(),
		vmopv1.VirtualMachine{},
		true,
		false,
	),
	Entry(
		"is not kubernetes node with capability enabled",
		pkgcfg.WithConfig(pkgcfg.Config{
			Features: pkgcfg.FeatureStates{
				WorkloadDomainIsolation: true,
			},
		}),
		vmopv1.VirtualMachine{},
		true,
		true,
	),
	Entry(
		"is kubernetes node with capability disabled",
		pkgcfg.NewContext(),
		vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Labels: map[string]string{
					vmopv1util.KubernetesNodeLabelKey: "",
				},
			},
		},
		false,
		true,
	),
	Entry(
		"is kubernetes node with capability enabled",
		pkgcfg.WithConfig(pkgcfg.Config{
			Features: pkgcfg.FeatureStates{
				WorkloadDomainIsolation: true,
			},
		}),
		vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Labels: map[string]string{
					vmopv1util.KubernetesNodeLabelKey: "",
				},
			},
		},
		true,
		true,
	),
)

var _ = DescribeTable("ConvertPowerState",
	func(
		powerState vimtypes.VirtualMachinePowerState,
		expected vmopv1.VirtualMachinePowerState,
	) {
		Ω(vmopv1util.ConvertPowerState(logr.Discard(), powerState)).Should(Equal(expected))
	},
	Entry(
		"powered on",
		vimtypes.VirtualMachinePowerStatePoweredOn,
		vmopv1.VirtualMachinePowerStateOn,
	),
	Entry(
		"powered off",
		vimtypes.VirtualMachinePowerStatePoweredOff,
		vmopv1.VirtualMachinePowerStateOff,
	),
	Entry(
		"suspended",
		vimtypes.VirtualMachinePowerStateSuspended,
		vmopv1.VirtualMachinePowerStateSuspended,
	),
	Entry(
		"unknown",
		vimtypes.VirtualMachinePowerState("unknown"),
		vmopv1.VirtualMachinePowerStateOff,
	),
)

var _ = Describe("CnsRegisterVolumeToVirtualMachineMapper", func() {
	var (
		ctx        context.Context
		k8sClient  ctrlclient.Client
		vm         *vmopv1.VirtualMachine
		mapperFunc func(context.Context, ctrlclient.Object) []reconcile.Request
	)

	BeforeEach(func() {
		ctx = context.Background()
		k8sClient = builder.NewFakeClient()
		vm = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-vm",
				Namespace: "test-namespace",
				UID:       types.UID("test-uid"),
			},
			Spec: vmopv1.VirtualMachineSpec{},
		}
		Expect(k8sClient.Create(ctx, vm)).To(Succeed())
		mapperFunc = vmopv1util.CnsRegisterVolumeToVirtualMachineMapper(ctx, k8sClient)
	})

	It("should panic with nil context", func() {
		Expect(func() {
			ctx = nil
			vmopv1util.CnsRegisterVolumeToVirtualMachineMapper(ctx, k8sClient)
		}).To(Panic())
	})

	It("should panic with nil client", func() {
		Expect(func() {
			vmopv1util.CnsRegisterVolumeToVirtualMachineMapper(ctx, nil)
		}).To(Panic())
	})

	Context("when CnsRegisterVolume has owner reference to VM", func() {
		var crv *cnsv1alpha1.CnsRegisterVolume

		BeforeEach(func() {
			crv = &cnsv1alpha1.CnsRegisterVolume{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-crv",
					Namespace: vm.Namespace,
					OwnerReferences: []metav1.OwnerReference{
						{
							APIVersion: vmopv1.GroupVersion.String(),
							Kind:       "VirtualMachine",
							Name:       vm.Name,
							UID:        vm.UID,
						},
					},
				},
				Spec: cnsv1alpha1.CnsRegisterVolumeSpec{
					PvcName: "test-pvc",
				},
			}
		})

		It("should return reconcile request for the owner VM", func() {
			requests := mapperFunc(ctx, crv)
			Expect(requests).To(HaveLen(1))
			Expect(requests[0].NamespacedName.Name).To(Equal(vm.Name))
			Expect(requests[0].NamespacedName.Namespace).To(Equal(vm.Namespace))
		})
	})

	Context("when CnsRegisterVolume has no VM association", func() {
		var crv *cnsv1alpha1.CnsRegisterVolume

		BeforeEach(func() {
			crv = &cnsv1alpha1.CnsRegisterVolume{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-crv",
					Namespace: vm.Namespace,
				},
				Spec: cnsv1alpha1.CnsRegisterVolumeSpec{
					PvcName: "test-pvc",
				},
			}
		})

		It("should return no reconcile requests", func() {
			requests := mapperFunc(ctx, crv)
			Expect(requests).To(BeEmpty())
		})
	})

	Context("when mapper function is called with nil context", func() {
		It("should panic", func() {
			Expect(func() {
				mapperFunc(nil, &cnsv1alpha1.CnsRegisterVolume{})
			}).To(Panic())
		})
	})

	Context("when mapper function is called with nil object", func() {
		It("should panic", func() {
			Expect(func() {
				mapperFunc(ctx, nil)
			}).To(Panic())
		})
	})
})

var _ = Describe("CnsNodeVMBatchAttachmentToVirtualMachineMapper", func() {
	const (
		vmName    = "test-vm"
		namespace = "test-namespace"
	)

	var (
		ctx        context.Context
		vm         *vmopv1.VirtualMachine
		mapperFunc func(context.Context, ctrlclient.Object) []reconcile.Request

		newBA = func(
			ownerKind string,
			topConditions []metav1.Condition,
			volConditions []metav1.Condition,
		) *cnsv1alpha1.CnsNodeVMBatchAttachment {
			ba := &cnsv1alpha1.CnsNodeVMBatchAttachment{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-ba",
					Namespace: namespace,
				},
			}
			if ownerKind != "" {
				ba.OwnerReferences = []metav1.OwnerReference{
					{
						APIVersion: vmopv1.GroupVersion.String(),
						Kind:       ownerKind,
						Name:       vmName,
					},
				}
			}
			ba.Status.Conditions = topConditions
			if len(volConditions) > 0 {
				ba.Status.VolumeStatus = []cnsv1alpha1.VolumeStatus{
					{
						Name: "vol-0",
						PersistentVolumeClaim: cnsv1alpha1.PersistentVolumeClaimStatus{
							ClaimName:  "pvc-0",
							Conditions: volConditions,
						},
					},
				}
			}
			return ba
		}

		cacheMissCondition = metav1.Condition{
			Type:    "VolumeAttached",
			Status:  metav1.ConditionFalse,
			Reason:  "failed to find volumeID for PVC pvc-0",
			Message: "failed to find volumeID for PVC pvc-0",
		}
	)

	BeforeEach(func() {
		ctx = context.Background()
		vm = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      vmName,
				Namespace: namespace,
			},
		}
		mapperFunc = vmopv1util.CnsNodeVMBatchAttachmentToVirtualMachineMapper(ctx)
	})

	It("should panic with nil context", func() {
		Expect(func() {
			ctx = nil
			vmopv1util.CnsNodeVMBatchAttachmentToVirtualMachineMapper(ctx)
		}).To(Panic())
	})

	Context("when the inner mapper function is called with nil context", func() {
		It("should panic", func() {
			Expect(func() {
				mapperFunc(nil, newBA("VirtualMachine", nil, nil))
			}).To(Panic())
		})
	})

	Context("when the inner mapper function is called with nil object", func() {
		It("should panic", func() {
			Expect(func() {
				mapperFunc(ctx, nil)
			}).To(Panic())
		})
	})

	Context("when CnsNodeVMBatchAttachment has no owner reference", func() {
		It("should return no reconcile requests even with a cache miss condition", func() {
			ba := newBA("", []metav1.Condition{cacheMissCondition}, nil)
			requests := mapperFunc(ctx, ba)
			Expect(requests).To(BeEmpty())
		})
	})

	Context("when CnsNodeVMBatchAttachment has a non-VM owner reference", func() {
		It("should return no reconcile requests even with a cache miss condition", func() {
			ba := newBA("SomeOtherKind", []metav1.Condition{cacheMissCondition}, nil)
			requests := mapperFunc(ctx, ba)
			Expect(requests).To(BeEmpty())
		})
	})

	Context("when CnsNodeVMBatchAttachment has a VM owner reference", func() {
		Context("but reports no cache miss", func() {
			It("should return no reconcile requests", func() {
				ba := newBA("VirtualMachine", nil, nil)
				requests := mapperFunc(ctx, ba)
				Expect(requests).To(BeEmpty())
			})
		})

		Context("and reports a cache miss in top-level status conditions", func() {
			It("should return a reconcile request for the owner VM", func() {
				ba := newBA("VirtualMachine", []metav1.Condition{cacheMissCondition}, nil)
				requests := mapperFunc(ctx, ba)
				Expect(requests).To(HaveLen(1))
				Expect(requests[0].NamespacedName.Name).To(Equal(vm.Name))
				Expect(requests[0].NamespacedName.Namespace).To(Equal(vm.Namespace))
			})
		})

		Context("and reports a cache miss in per-volume status conditions", func() {
			It("should return a reconcile request for the owner VM", func() {
				ba := newBA("VirtualMachine", nil, []metav1.Condition{cacheMissCondition})
				requests := mapperFunc(ctx, ba)
				Expect(requests).To(HaveLen(1))
				Expect(requests[0].NamespacedName.Name).To(Equal(vm.Name))
				Expect(requests[0].NamespacedName.Namespace).To(Equal(vm.Namespace))
			})
		})
	})
})

var _ = Describe("PVCToVirtualMachineVolumeClaimNameMapper", func() {
	const (
		namespaceName = "fake"
	)

	var (
		ctx           context.Context
		k8sClient     ctrlclient.Client
		withObjs      []ctrlclient.Object
		withFuncs     interceptor.Funcs
		pvc1, pvc2    *corev1.PersistentVolumeClaim
		vm1, vm2, vm3 *vmopv1.VirtualMachine
		mapFn         handler.TypedMapFunc[*corev1.PersistentVolumeClaim, reconcile.Request]
		reqs          []reconcile.Request
	)

	BeforeEach(func() {
		reqs = nil
		withObjs = nil
		withFuncs = interceptor.Funcs{}

		ctx = context.Background()

		pvc1 = &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-pvc-1",
				Namespace: namespaceName,
			},
		}

		pvc2 = &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-pvc-2",
				Namespace: namespaceName,
			},
		}

		vm1 = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-vm1",
				Namespace: namespaceName,
			},
		}

		vm2 = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-vm2",
				Namespace: namespaceName,
			},
		}

		vm3 = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-vm3",
				Namespace: namespaceName,
			},
		}
	})

	pvcsToVMVolumes := func(pvcs ...*corev1.PersistentVolumeClaim) []vmopv1.VirtualMachineVolume {
		vols := make([]vmopv1.VirtualMachineVolume, 0, len(pvcs))
		for _, pvc := range pvcs {
			vol := vmopv1.VirtualMachineVolume{
				Name: "disk-" + pvc.Name,
				VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
					PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
						PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
							ClaimName: pvc.Name,
						},
					},
				},
			}
			vols = append(vols, vol)
		}
		return vols
	}

	JustBeforeEach(func() {
		withObjs = append(withObjs, vm1, vm2, vm3)

		// TODO: We need to redo how and where we're defining the extractor funcs,
		// so this isn't duplicated.
		k8sClient = fake.NewClientBuilder().
			WithScheme(builder.NewScheme()).
			WithInterceptorFuncs(withFuncs).
			WithObjects(withObjs...).
			WithIndex(
				&vmopv1.VirtualMachine{},
				kubeutil.VMSpecVolumesPVCsIndexKey,
				kubeutil.VMSpecVolumesPVCsIndexerFunc,
			).
			Build()
	})

	When("panic is expected", func() {
		When("k8sClient is nil", func() {
			JustBeforeEach(func() {
				k8sClient = nil
			})
			It("should panic", func() {
				Expect(func() {
					_ = vmopv1util.PVCToVirtualMachineVolumeClaimNameMapper(ctx, k8sClient)
				}).To(PanicWith("k8sClient is nil"))
			})
		})
	})

	When("panic is not expected", func() {
		JustBeforeEach(func() {
			mapFn = vmopv1util.PVCToVirtualMachineVolumeClaimNameMapper(ctx, k8sClient)
			Expect(mapFn).ToNot(BeNil())
			reqs = mapFn(ctx, pvc1)
		})

		When("there is an error listing vms", func() {
			BeforeEach(func() {
				withFuncs.List = func(
					ctx context.Context,
					client ctrlclient.WithWatch,
					list ctrlclient.ObjectList,
					opts ...ctrlclient.ListOption) error {

					if _, ok := list.(*vmopv1.VirtualMachineList); ok {
						return errors.New("fake")
					}
					return client.List(ctx, list, opts...)
				}
			})
			It("no reconcile requests should be returned", func() {
				Expect(reqs).To(BeEmpty())
			})
		})

		When("there are no matching vms", func() {
			It("no reconcile requests should be returned", func() {
				Expect(reqs).To(BeEmpty())
			})
		})

		When("there is a single matching vm", func() {
			BeforeEach(func() {
				vm1.Spec.Volumes = pvcsToVMVolumes(pvc1)
				vm2.Spec.Volumes = pvcsToVMVolumes(pvc2)
			})

			It("one reconcile request should be returned", func() {
				Expect(reqs).To(ConsistOf(
					reconcile.Request{
						NamespacedName: types.NamespacedName{
							Name:      vm1.Name,
							Namespace: namespaceName,
						},
					},
				))
			})
		})

		When("there are multiple matching vms", func() {
			BeforeEach(func() {
				vm1.Spec.Volumes = pvcsToVMVolumes(pvc1)
				vm2.Spec.Volumes = pvcsToVMVolumes(pvc2)
				vm3.Spec.Volumes = pvcsToVMVolumes(pvc1, pvc2)
			})

			It("an equal number of requests should be returned", func() {
				Expect(reqs).To(ConsistOf(
					reconcile.Request{
						NamespacedName: types.NamespacedName{
							Namespace: namespaceName,
							Name:      vm1.Name,
						},
					},
					reconcile.Request{
						NamespacedName: types.NamespacedName{
							Namespace: namespaceName,
							Name:      vm3.Name,
						},
					},
				))
			})
		})
	})
})

var _ = Describe("IsFSRSupported", func() {
	var (
		vm vmopv1.VirtualMachine
	)

	BeforeEach(func() {
		vm = vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-vm",
				Namespace: "test-namespace",
			},
		}
	})

	Context("when VM has no hardware spec", func() {
		It("should return true (FSR is supported)", func() {
			vm.Spec.Hardware = nil
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeTrue())
		})
	})

	Context("when VM has no SCSI controllers", func() {
		It("should return true (FSR is supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{},
			}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeTrue())
		})
	})

	Context("when VM has no volumes", func() {
		It("should return true (FSR is supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeTrue())
		})
	})

	Context("when VM has SCSI controller with None sharing mode", func() {
		It("should return true (FSR is supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModeNone,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
				{
					Name:                "disk-1",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(0)),
					UnitNumber:          ptr.To(int32(0)),
				},
			}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeTrue())
		})
	})

	Context("when VM has SCSI controller with Virtual sharing mode", func() {
		It("should return true (FSR is supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModeVirtual,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
				{
					Name:                "disk-1",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(0)),
					UnitNumber:          ptr.To(int32(0)),
				},
			}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeTrue())
		})
	})

	Context("when VM has SCSI controller with Physical sharing mode but no attached disks", func() {
		It("should return true (FSR is supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
					{
						BusNumber:   1,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModeNone,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
				{
					Name:                "disk-1",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(1)), // Attached to controller 1, not 0.
					UnitNumber:          ptr.To(int32(0)),
				},
			}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeTrue())
		})
	})

	Context("when VM has SCSI controller with Physical sharing mode and attached disk", func() {
		It("should return false (FSR is NOT supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
				{
					Name:                "disk-1",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(0)), // Attached to Physical shared controller.
					UnitNumber:          ptr.To(int32(0)),
				},
			}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeFalse())
		})
	})

	Context("when VM has multiple SCSI controllers and one Physical shared controller has a disk", func() {
		It("should return false (FSR is NOT supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModeNone,
					},
					{
						BusNumber:   1,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
					{
						BusNumber:   2,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModeVirtual,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
				{
					Name:                "disk-1",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(0)),
					UnitNumber:          ptr.To(int32(0)),
				},
				{
					Name:                "disk-2",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(1)), // Attached to Physical shared controller.
					UnitNumber:          ptr.To(int32(0)),
				},
				{
					Name:                "disk-3",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(2)),
					UnitNumber:          ptr.To(int32(0)),
				},
			}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeFalse())
		})
	})

	Context("when VM has multiple Physical shared controllers with disks", func() {
		It("should return false (FSR is NOT supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
					{
						BusNumber:   1,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
				{
					Name:                "disk-1",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(0)),
					UnitNumber:          ptr.To(int32(0)),
				},
				{
					Name:                "disk-2",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(1)),
					UnitNumber:          ptr.To(int32(0)),
				},
			}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeFalse())
		})
	})

	Context("when VM has multiple Physical shared controllers but only one has a disk", func() {
		It("should return false (FSR is NOT supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
					{
						BusNumber:   1,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
				{
					Name:                "disk-1",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(0)), // Only controller 0 has a disk.
					UnitNumber:          ptr.To(int32(0)),
				},
			}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeFalse())
		})
	})

	Context("when VM has Physical shared controller with multiple disks", func() {
		It("should return false (FSR is NOT supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
				{
					Name:                "disk-1",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(0)),
					UnitNumber:          ptr.To(int32(0)),
				},
				{
					Name:                "disk-2",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(0)),
					UnitNumber:          ptr.To(int32(1)),
				},
				{
					Name:                "disk-3",
					ControllerType:      vmopv1.VirtualControllerTypeSCSI,
					ControllerBusNumber: ptr.To(int32(0)),
					UnitNumber:          ptr.To(int32(2)),
				},
			}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeFalse())
		})
	})

	Context("when VM has only Physical shared controllers but all without disks", func() {
		It("should return true (FSR is supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
					{
						BusNumber:   1,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeTrue())
		})
	})

	Context("when VM has Physical shared SCSI controller but volume is attached to non-SCSI controller", func() {
		It("should return true (FSR is supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
				{
					Name:                "disk-1",
					ControllerType:      vmopv1.VirtualControllerTypeNVME,
					ControllerBusNumber: ptr.To(int32(0)),
					UnitNumber:          ptr.To(int32(0)),
				},
			}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeTrue())
		})
	})

	Context("when VM has Physical shared SCSI controller but volume has no ControllerType specified", func() {
		It("should return true (FSR is supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
				{
					Name:                "disk-1",
					ControllerBusNumber: ptr.To(int32(0)),
					UnitNumber:          ptr.To(int32(0)),
				},
			}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeTrue())
		})
	})

	Context("when VM has Physical shared SCSI controller but volume has no ControllerBusNumber specified", func() {
		It("should return true (FSR is supported)", func() {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
				},
			}
			vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
				{
					Name:           "disk-1",
					ControllerType: vmopv1.VirtualControllerTypeSCSI,
					UnitNumber:     ptr.To(int32(0)),
				},
			}
			Expect(vmopv1util.IsFSRSupported(vm)).To(BeTrue())
		})
	})
})

var _ = Describe("GetVNUMANodeCount", func() {
	var vm *vmopv1.VirtualMachine

	BeforeEach(func() {
		vm = &vmopv1.VirtualMachine{}
	})

	When("CPUAdvanced is nil", func() {
		It("returns 0", func() {
			// vm.Spec.CPUAdvanced defaults to nil
			Expect(vmopv1util.GetVNUMANodeCount(vm)).To(Equal(int32(0)))
		})
	})

	When("CPUAdvanced.Topology is nil", func() {
		It("returns 0", func() {
			vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{}
			Expect(vmopv1util.GetVNUMANodeCount(vm)).To(Equal(int32(0)))
		})
	})

	When("VNUMANodeCount is nil", func() {
		It("returns 0", func() {
			vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
				Topology: &vmopv1.VirtualMachineCPUTopologySpec{},
			}
			Expect(vmopv1util.GetVNUMANodeCount(vm)).To(Equal(int32(0)))
		})
	})

	When("VNUMANodeCount is set", func() {
		It("returns the value", func() {
			vm.Spec.CPUAdvanced = &vmopv1.VirtualMachineCPUAdvancedSpec{
				Topology: &vmopv1.VirtualMachineCPUTopologySpec{
					VNUMANodeCount: ptr.To(int32(4)),
				},
			}
			Expect(vmopv1util.GetVNUMANodeCount(vm)).To(Equal(int32(4)))
		})
	})
})

var _ = Describe("FullMemReservationSpecMet", func() {
	var vm *vmopv1.VirtualMachine

	BeforeEach(func() {
		vm = &vmopv1.VirtualMachine{}
	})

	When("neither field is set", func() {
		It("returns false", func() {
			Expect(vmopv1util.FullMemReservationSpecMet(vm)).To(BeFalse())
		})
	})

	When("memoryAdvanced.reservationLockedToMax is true", func() {
		It("returns true", func() {
			vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
				ReservationLockedToMax: ptr.To(true),
			}
			Expect(vmopv1util.FullMemReservationSpecMet(vm)).To(BeTrue())
		})
	})

	When("memoryAdvanced.reservationLockedToMax is false", func() {
		It("returns false", func() {
			vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
				ReservationLockedToMax: ptr.To(false),
			}
			Expect(vmopv1util.FullMemReservationSpecMet(vm)).To(BeFalse())
		})
	})

	When("resources.requests.memory equals spec.memory", func() {
		It("returns true", func() {
			mem := resource.MustParse("4Gi")
			vm.Spec.Memory = &mem
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: &mem},
			}
			Expect(vmopv1util.FullMemReservationSpecMet(vm)).To(BeTrue())
		})
	})

	When("resources.requests.memory is less than spec.memory", func() {
		It("returns false", func() {
			req := resource.MustParse("2Gi")
			size := resource.MustParse("4Gi")
			vm.Spec.Memory = &size
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: &req},
			}
			Expect(vmopv1util.FullMemReservationSpecMet(vm)).To(BeFalse())
		})
	})

	When("resources.requests.memory is set but spec.memory is nil", func() {
		It("returns false", func() {
			mem := resource.MustParse("4Gi")
			vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
				Requests: &vmopv1.VirtualMachineResourceQuantity{Memory: &mem},
			}
			Expect(vmopv1util.FullMemReservationSpecMet(vm)).To(BeFalse())
		})
	})
})

var _ = DescribeTable("ResolveHardwareVersion",
	func(
		vmMin, class, image vimtypes.HardwareVersion,
		passthrough, pvc, vtpm bool,
		expected vimtypes.HardwareVersion) {

		Ω(vmopv1util.ResolveHardwareVersion(vmMin, class, image, passthrough, pvc, vtpm)).Should(Equal(expected))
	},
	Entry("nothing sets a version", vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), false, false, false, vimtypes.HardwareVersion(0)),
	Entry("only the VM minimum", vimtypes.HardwareVersion(11), vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), false, false, false, vimtypes.HardwareVersion(11)),
	Entry("the image version is ignored without a device", vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(20), false, false, false, vimtypes.HardwareVersion(0)),
	Entry("class version above the VM minimum", vimtypes.HardwareVersion(11), vimtypes.HardwareVersion(19), vimtypes.HardwareVersion(0), false, false, false, vimtypes.HardwareVersion(19)),
	Entry("VM minimum above the class version", vimtypes.HardwareVersion(21), vimtypes.HardwareVersion(19), vimtypes.HardwareVersion(0), false, false, false, vimtypes.HardwareVersion(21)),
	Entry("class version wins over the device floors", vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(13), vimtypes.HardwareVersion(0), true, true, true, vimtypes.HardwareVersion(13)),
	Entry("passthrough", vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), true, false, false, pkgconst.MinSupportedHWVersionForPCIPassthruDevices),
	Entry("passthrough wins over PVC and vTPM", vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), true, true, true, pkgconst.MinSupportedHWVersionForPCIPassthruDevices),
	Entry("passthrough, newer image", vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(21), true, false, false, vimtypes.HardwareVersion(21)),
	Entry("passthrough, VM minimum above the floor", vimtypes.HardwareVersion(22), vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), true, false, false, vimtypes.HardwareVersion(22)),
	Entry("PVC", vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), false, true, false, pkgconst.MinSupportedHWVersionForPVC),
	Entry("PVC wins over vTPM", vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), false, true, true, pkgconst.MinSupportedHWVersionForPVC),
	Entry("vTPM", vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), vimtypes.HardwareVersion(0), false, false, true, pkgconst.MinSupportedHWVersionForVTPM),
)
