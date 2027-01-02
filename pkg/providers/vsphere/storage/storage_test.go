// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package storage_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/storage"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("GetVMStorageData", func() {
	var (
		vmCtx pkgctx.VirtualMachineContext
		sc    *storagev1.StorageClass
		pvc   *corev1.PersistentVolumeClaim
	)

	BeforeEach(func() {
		vm := builder.DummyBasicVirtualMachine("storage-test", "storage-test-ns")
		vmCtx = pkgctx.VirtualMachineContext{Context: pkgcfg.NewContext(), VM: vm}
		sc = builder.DummyStorageClassWithID("class-policy")
		pvc = &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Name: "pvc1", Namespace: vm.Namespace},
			Spec:       corev1.PersistentVolumeClaimSpec{StorageClassName: &sc.Name},
		}
		vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{builder.DummyPVCVolume("volume1", pvc.Name)}
	})

	It("keeps PVCs in spec order and resolves their classes before placement", func() {
		pkgcfg.SetContext(vmCtx, func(cfg *pkgcfg.Config) {
			cfg.Features.StoragePolicyMutability = true
		})
		vac := builder.DummyVolumeAttributesClassWithID("vac-policy")
		second := pvc.DeepCopy()
		second.Name = "pvc2"
		second.Spec.VolumeAttributesClassName = &vac.Name
		vm := vmCtx.VM
		vm.Spec.StorageClass = sc.Name
		vm.Spec.Volumes = append(vm.Spec.Volumes, builder.DummyInstanceStorageVirtualMachineVolumes()...)
		vm.Spec.Volumes = append(vm.Spec.Volumes, builder.DummyPVCVolume("volume2", second.Name))
		client := builder.NewFakeClient(sc, vac, second, pvc)

		data, err := storage.GetVMStorageData(vmCtx, client)
		Expect(err).ToNot(HaveOccurred())
		Expect(data.PVCs).To(HaveLen(2))
		Expect(data.PVCs[0].Name).To(Equal(pvc.Name))
		Expect(data.PVCs[1].Name).To(Equal(second.Name))

		// The current placement uses the classes resolved during prerequisites.
		Expect(client.Delete(vmCtx, sc)).To(Succeed())
		Expect(client.Delete(vmCtx, vac)).To(Succeed())
		Expect(data.Resolver.PolicyIDForVM(vmCtx, vm)).To(Equal("class-policy"))
		Expect(data.Resolver.PolicyIDForPVC(vmCtx, &data.PVCs[0])).To(Equal("class-policy"))
		Expect(data.Resolver.PolicyIDForPVC(vmCtx, &data.PVCs[1])).To(Equal("vac-policy"))

		_, err = storage.GetVMStorageData(vmCtx, client)
		Expect(apierrors.IsNotFound(err)).To(BeTrue())
	})

	It("checks instance storage classes without requiring instance PVCs", func() {
		vmCtx.VM.Spec.Volumes = builder.DummyInstanceStorageVirtualMachineVolumes()
		_, err := storage.GetVMStorageData(vmCtx, builder.NewFakeClient())
		Expect(apierrors.IsNotFound(err)).To(BeTrue())
		Expect(err).To(MatchError(ContainSubstring("instance-pvc-1")))
	})

	It("reports a missing VolumeAttributesClass with its PVC before placement", func() {
		pkgcfg.SetContext(vmCtx, func(cfg *pkgcfg.Config) {
			cfg.Features.StoragePolicyMutability = true
		})
		pvc.Spec.VolumeAttributesClassName = new("missing-vac")
		_, err := storage.GetVMStorageData(vmCtx, builder.NewFakeClient(sc, pvc))
		Expect(apierrors.IsNotFound(err)).To(BeTrue())
		Expect(err).To(MatchError(And(ContainSubstring("pvc1"), ContainSubstring("missing-vac"))))
	})

	It("checks the binding class even when the policy comes from a VAC", func() {
		pkgcfg.SetContext(vmCtx, func(cfg *pkgcfg.Config) {
			cfg.Features.StoragePolicyMutability = true
		})
		vac := builder.DummyVolumeAttributesClass()
		pvc.Spec.VolumeAttributesClassName = &vac.Name
		_, err := storage.GetVMStorageData(vmCtx, builder.NewFakeClient(vac, pvc))
		Expect(apierrors.IsNotFound(err)).To(BeTrue())
		Expect(err).To(MatchError(ContainSubstring(sc.Name)))
	})

	It("allows a PVC with no class", func() {
		pvc.Spec.StorageClassName = nil
		data, err := storage.GetVMStorageData(vmCtx, builder.NewFakeClient(pvc))
		Expect(err).ToNot(HaveOccurred())
		Expect(data.PVCs).To(HaveLen(1))
		Expect(data.Resolver.PolicyIDForPVC(vmCtx, &data.PVCs[0])).To(BeEmpty())
	})
})
