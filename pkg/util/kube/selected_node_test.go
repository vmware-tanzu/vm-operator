// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package kube_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/internal"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

var _ = Describe("GetSelectedNodeForWFFCPVC", func() {
	const (
		policyID = "my-policy"
		nodeName = "esx-42.example.com"
		zoneName = "zone-a"
	)

	var (
		ctx           context.Context
		client        ctrlclient.Client
		withObjs      []ctrlclient.Object
		storagePolicy *infrav1.StoragePolicy
		vm            *vmopv1.VirtualMachine
		pvc           corev1.PersistentVolumeClaim
		sc            storagev1.StorageClass

		node   string
		isZone bool
		err    error
	)

	BeforeEach(func() {
		ctx = pkgcfg.UpdateContext(
			pkgcfg.NewContext(),
			func(config *pkgcfg.Config) {
				config.PodNamespace = "pod-ns"
				config.Features.HostLocalStorage = true
				config.Features.VMWaitForFirstConsumerPVC = true
			})

		sc = storagev1.StorageClass{
			ObjectMeta:        metav1.ObjectMeta{Name: "my-sc"},
			VolumeBindingMode: ptr.To(storagev1.VolumeBindingWaitForFirstConsumer),
			Parameters: map[string]string{
				internal.StoragePolicyIDParameter: policyID,
			},
		}
		storagePolicy = &infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: "pod-ns",
				Name:      kubeutil.GetStoragePolicyObjectName(policyID),
			},
			Spec:   infrav1.StoragePolicySpec{ID: policyID},
			Status: infrav1.StoragePolicyStatus{HostLocal: new(true)},
		}
		withObjs = []ctrlclient.Object{
			&sc,
			storagePolicy,
			&corev1.Node{
				ObjectMeta: metav1.ObjectMeta{
					Name: nodeName,
					Annotations: map[string]string{
						kubeutil.ESXHostMoIDNodeAnnotationKey: "host-42",
					},
				},
			},
		}

		vm = &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{Name: "my-vm"},
			Status: vmopv1.VirtualMachineStatus{
				Zone:     zoneName,
				Provider: &vmopv1.VirtualMachineProviderStatus{HostID: "host-42"},
			},
		}
		pvc = corev1.PersistentVolumeClaim{
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName: ptr.To(sc.Name),
			},
		}
	})

	JustBeforeEach(func() {
		scheme := runtime.NewScheme()
		Expect(corev1.AddToScheme(scheme)).To(Succeed())
		Expect(storagev1.AddToScheme(scheme)).To(Succeed())
		Expect(infrav1.AddToScheme(scheme)).To(Succeed())
		client = fake.NewClientBuilder().
			WithObjects(withObjs...).
			WithScheme(scheme).
			Build()

		node, isZone, err = kubeutil.GetSelectedNodeForWFFCPVC(
			ctx, client, vm, pvc, sc)
	})

	When("the StorageClass binds immediately", func() {
		BeforeEach(func() {
			sc.VolumeBindingMode = ptr.To(storagev1.VolumeBindingImmediate)
		})

		It("returns no node", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(node).To(BeEmpty())
		})
	})

	When("the PVC's storage policy is host-local", func() {
		It("returns the Node of the VM's host", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(node).To(Equal(nodeName))
			Expect(isZone).To(BeFalse())
		})

		It("keeps the host mapping only for the current resolver", func() {
			resolver := kubeutil.NewStoragePolicyResolver(client)
			selected, _, err := resolver.SelectedNodeForWFFCPVC(ctx, vm, &pvc, &sc)
			Expect(err).ToNot(HaveOccurred())
			Expect(selected).To(Equal(nodeName))

			Expect(client.Delete(ctx, &corev1.Node{
				ObjectMeta: metav1.ObjectMeta{Name: nodeName},
			})).To(Succeed())
			selected, _, err = resolver.SelectedNodeForWFFCPVC(ctx, vm, &pvc, &sc)
			Expect(err).ToNot(HaveOccurred())
			Expect(selected).To(Equal(nodeName))

			fresh := kubeutil.NewStoragePolicyResolver(client)
			_, _, err = fresh.SelectedNodeForWFFCPVC(ctx, vm, &pvc, &sc)
			Expect(err).To(MatchError(ContainSubstring(`failed to resolve node for host "host-42"`)))
		})

		It("resolves a different host and retries a missing Node", func() {
			resolver := kubeutil.NewStoragePolicyResolver(client)
			_, _, err := resolver.SelectedNodeForWFFCPVC(ctx, vm, &pvc, &sc)
			Expect(err).ToNot(HaveOccurred())

			vm.Status.Provider.HostID = "host-99"
			_, _, err = resolver.SelectedNodeForWFFCPVC(ctx, vm, &pvc, &sc)
			Expect(err).To(MatchError(ContainSubstring(`failed to resolve node for host "host-99"`)))

			Expect(client.Create(ctx, &corev1.Node{
				ObjectMeta: metav1.ObjectMeta{
					Name: "node-99",
					Annotations: map[string]string{
						kubeutil.ESXHostMoIDNodeAnnotationKey: "host-99",
					},
				},
			})).To(Succeed())
			selected, isZone, err := resolver.SelectedNodeForWFFCPVC(ctx, vm, &pvc, &sc)
			Expect(err).ToNot(HaveOccurred())
			Expect(selected).To(Equal("node-99"))
			Expect(isZone).To(BeFalse())
		})

		When("VMWaitForFirstConsumerPVC is disabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMWaitForFirstConsumerPVC = false
				})
			})

			It("still returns the Node of the VM's host", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(node).To(Equal(nodeName))
			})
		})

		When("the VM's status does not name its host yet", func() {
			BeforeEach(func() {
				vm.Status.Provider = nil
			})

			It("returns a NoRequeueNoErr error", func() {
				Expect(err).To(MatchError(ContainSubstring("VM does not have a host set")))
				Expect(pkgerr.IsNoRequeueNoError(err)).To(BeTrue())
			})
		})

		When("no Node corresponds to the VM's host", func() {
			BeforeEach(func() {
				vm.Status.Provider.HostID = "host-99"
			})

			It("returns an error", func() {
				Expect(err).To(MatchError(ContainSubstring(
					`failed to resolve node for host "host-99"`)))
				Expect(pkgerr.IsNoRequeueError(err)).To(BeFalse())
			})
		})

		When("the PVC's data source is the VM itself", func() {
			BeforeEach(func() {
				pvc.Spec.DataSourceRef = &corev1.TypedObjectReference{
					APIGroup: ptr.To(vmopv1.GroupVersion.Group),
					Kind:     "VirtualMachine",
					Name:     vm.Name,
				}
			})

			It("returns no node", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(node).To(BeEmpty())
			})
		})

		When("the PVC's data source is another VM", func() {
			BeforeEach(func() {
				pvc.Spec.DataSourceRef = &corev1.TypedObjectReference{
					APIGroup: ptr.To(vmopv1.GroupVersion.Group),
					Kind:     "VirtualMachine",
					Name:     "other-vm",
				}
			})

			It("returns the Node of the VM's host", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(node).To(Equal(nodeName))
			})
		})

		When("the HostLocalStorage capability is disabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.HostLocalStorage = false
				})
			})

			It("returns the VM's zone", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(node).To(Equal(zoneName))
				Expect(isZone).To(BeTrue())
			})
		})
	})

	When("the PVC's storage policy is not host-local", func() {
		BeforeEach(func() {
			storagePolicy.Status.HostLocal = new(false)
		})

		It("returns the VM's zone", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(node).To(Equal(zoneName))
			Expect(isZone).To(BeTrue())
		})

		When("the VM's status has no zone but its label does", func() {
			BeforeEach(func() {
				vm.Status.Zone = ""
				vm.Labels = map[string]string{corev1.LabelTopologyZone: "zone-b"}
			})

			It("returns the zone from the label", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(node).To(Equal("zone-b"))
			})
		})

		When("the VM has no zone", func() {
			BeforeEach(func() {
				vm.Status.Zone = ""
			})

			It("returns a NoRequeueNoErr error", func() {
				Expect(err).To(MatchError(ContainSubstring("VM does not have Zone set")))
				Expect(pkgerr.IsNoRequeueNoError(err)).To(BeTrue())
			})
		})

		When("VMWaitForFirstConsumerPVC is disabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMWaitForFirstConsumerPVC = false
				})
			})

			It("returns an error", func() {
				Expect(err).To(MatchError(
					"PVC with WFFC storage class support is not enabled"))
			})
		})
	})

	When("the StoragePolicy has not been reconciled yet", func() {
		BeforeEach(func() {
			storagePolicy.Status.HostLocal = nil
		})

		It("returns an error", func() {
			Expect(err).To(MatchError(ContainSubstring("has not been reconciled yet")))
		})
	})

	When("the PVC is under a VolumeAttributesClass with a host-local policy", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.StoragePolicyMutability = true
			})

			// The StorageClass's own policy is not host-local, but the
			// VolumeAttributesClass's policy supersedes it.
			sc.Parameters[internal.StoragePolicyIDParameter] = "shared-policy"
			withObjs = append(withObjs,
				&infrav1.StoragePolicy{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "pod-ns",
						Name:      kubeutil.GetStoragePolicyObjectName("shared-policy"),
					},
					Spec:   infrav1.StoragePolicySpec{ID: "shared-policy"},
					Status: infrav1.StoragePolicyStatus{HostLocal: new(false)},
				},
				&storagev1.VolumeAttributesClass{
					ObjectMeta: metav1.ObjectMeta{Name: "my-vac"},
					Parameters: map[string]string{
						internal.StoragePolicyIDParameter: policyID,
					},
				})
			pvc.Spec.VolumeAttributesClassName = ptr.To("my-vac")
		})

		It("returns the Node of the VM's host", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(node).To(Equal(nodeName))
			Expect(isZone).To(BeFalse())
		})
	})
})
