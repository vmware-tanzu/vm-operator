// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package kube_test

import (
	"context"
	"encoding/json"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("CheckPVCBinding", Label("experimental"), func() {
	var (
		resolver *kubeutil.StoragePolicyResolver
		pvc      corev1.PersistentVolumeClaim
	)

	BeforeEach(func() {
		sc := &storagev1.StorageClass{ObjectMeta: metav1.ObjectMeta{Name: "default-mode"}}
		resolver = kubeutil.NewStoragePolicyResolver(builder.NewFakeClient(sc))
		pvc = corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Name: "disk"},
			Spec:       corev1.PersistentVolumeClaimSpec{StorageClassName: &sc.Name},
			Status:     corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimPending},
		}
	})

	It("treats an unspecified binding mode as Immediate", func() {
		err := kubeutil.CheckPVCBinding(context.Background(), resolver, &pvc, "vm")
		Expect(err).To(MatchError("PVC disk is not bound"))
	})

	It("exempts only the VM's own image disks from binding", func() {
		pvc.Spec.DataSourceRef = &corev1.TypedObjectReference{
			APIGroup: ptr.To(vmopv1.GroupVersion.Group),
			Kind:     "VirtualMachine",
			Name:     "source-vm",
		}
		Expect(kubeutil.CheckPVCBinding(context.Background(), resolver, &pvc, "source-vm")).To(Succeed())
		Expect(kubeutil.CheckPVCBinding(context.Background(), resolver, &pvc, "other-vm")).
			To(MatchError("PVC disk is not bound"))
	})

	It("identifies the claim and missing StorageClass", func() {
		pvc.Spec.StorageClassName = ptr.To("missing")
		err := kubeutil.CheckPVCBinding(context.Background(), resolver, &pvc, "vm")
		Expect(err).To(MatchError(ContainSubstring(`failed to get StorageClass "missing" for PVC "disk"`)))
	})
})

var _ = Describe("GetPVCZoneConstraints", func() {
	var resolver *kubeutil.StoragePolicyResolver

	BeforeEach(func() {
		resolver = kubeutil.NewStoragePolicyResolver(fake.NewClientBuilder().Build())
	})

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
		zones, err := kubeutil.GetPVCZoneConstraints(context.Background(), resolver, pvcs, "source-vm")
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
		zones, err := kubeutil.GetPVCZoneConstraints(context.Background(), resolver, pvcs, "source-vm")
		Expect(err).ToNot(HaveOccurred())
		Expect(zones.UnsortedList()).To(ConsistOf("zone1", "zone2", "zone3"))
	})

	Context("Pending PVC with Immediate StorageClass", func() {

		It("Returns error", func() {
			sc := *builder.DummyStorageClass()
			sc.VolumeBindingMode = ptr.To(storagev1.VolumeBindingImmediate)
			resolver = kubeutil.NewStoragePolicyResolver(builder.NewFakeClient(&sc))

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

			_, err := kubeutil.GetPVCZoneConstraints(context.Background(), resolver, pvcs, "source-vm")
			Expect(err).To(MatchError("PVC pending-pvc is not bound"))
		})
	})

	Context("Bound PVC with Immediate StorageClass and Unbound PVC with WFFC StorageClass", func() {

		It("Returns success with common zones", func() {
			immdSC := *builder.DummyStorageClass()
			immdSC.VolumeBindingMode = ptr.To(storagev1.VolumeBindingImmediate)
			wffcSC := *builder.DummyStorageClass()
			wffcSC.Name += "-wffc"
			wffcSC.VolumeBindingMode = ptr.To(storagev1.VolumeBindingWaitForFirstConsumer)

			resolver = kubeutil.NewStoragePolicyResolver(builder.NewFakeClient(&immdSC, &wffcSC))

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

			zones, err := kubeutil.GetPVCZoneConstraints(context.Background(), resolver, pvcs, "source-vm")
			Expect(err).ToNot(HaveOccurred())
			Expect(zones.UnsortedList()).To(ConsistOf("zone1"))
		})
	})

	Context("Bound PVC with accessible zones that include zones not requested", func() {

		It("Returns success with common zones", func() {
			immdSC := *builder.DummyStorageClass()
			immdSC.VolumeBindingMode = ptr.To(storagev1.VolumeBindingImmediate)

			resolver = kubeutil.NewStoragePolicyResolver(builder.NewFakeClient(&immdSC))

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

			zones, err := kubeutil.GetPVCZoneConstraints(context.Background(), resolver, pvcs, "source-vm")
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
			zones, err := kubeutil.GetPVCZoneConstraints(context.Background(), resolver, pvcs, "source-vm")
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
			zones, err := kubeutil.GetPVCZoneConstraints(context.Background(), resolver, pvcs, "source-vm")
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
			zones, err := kubeutil.GetPVCZoneConstraints(context.Background(), resolver, pvcs, "source-vm")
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

				resolver := kubeutil.NewStoragePolicyResolver(fake.NewClientBuilder().Build())
				zones, err := kubeutil.GetPVCZoneConstraints(context.Background(), resolver, pvcs, "source-vm")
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

var _ = Describe("IsVirtualMachineDataSourceRef", func() {
	newPVC := func(
		apiGroup *string, kind, name string) *corev1.PersistentVolumeClaim {

		return &corev1.PersistentVolumeClaim{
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
			&corev1.PersistentVolumeClaim{}, "my-vm")).To(BeFalse())
	})
})
