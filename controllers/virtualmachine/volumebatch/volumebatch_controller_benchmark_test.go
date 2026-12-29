// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package volumebatch_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/cache"
	storagehelpers "k8s.io/component-helpers/storage/volume"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachine/volumebatch"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	cnsv1alpha1 "github.com/vmware-tanzu/vm-operator/external/vsphere-csi-driver/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	providerfake "github.com/vmware-tanzu/vm-operator/pkg/providers/fake"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/constants"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

// BenchmarkVolumeBatchWFFC measures one ReconcileNormal for pending
// PVCs with host-local detection enabled. Each class has its own policy.
// Host-local cases model a Supervisor with 32 Nodes.
// Reads of PVCs, classes and policies use a client-go store and deep copies
// to model the informer cache. PVC writes are checked and discarded so every
// iteration still needs to select a node for every claim.
//
//	go test ./controllers/virtualmachine/volumebatch -run '^$' -bench '^BenchmarkVolumeBatchWFFC$' -benchmem
func BenchmarkVolumeBatchWFFC(b *testing.B) {
	for _, tc := range []struct{ claims, classes int }{
		{1, 1}, {10, 1}, {60, 1}, {60, 4}, {60, 60},
	} {
		name := fmt.Sprintf("PVCs=%d/Classes=%d", tc.claims, tc.classes)
		b.Run(name+"/Zonal", func(b *testing.B) {
			benchmarkVolumeBatchWFFC(b, tc.claims, tc.classes, false)
		})
		if tc.classes == 1 {
			b.Run(name+"/HostLocal", func(b *testing.B) {
				benchmarkVolumeBatchWFFC(b, tc.claims, tc.classes, true)
			})
		}
	}
}

func benchmarkVolumeBatchWFFC(b *testing.B, claims, classes int, hostLocal bool) {
	b.Helper()

	ctx := pkgcfg.UpdateContext(pkgcfg.NewContext(), func(cfg *pkgcfg.Config) {
		cfg.PodNamespace = "vmop-system"
		cfg.Features.HostLocalStorage = true
		cfg.Features.VMWaitForFirstConsumerPVC = true
	})
	vm := &vmopv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{Name: "bench", Namespace: "bench", UID: "bench-vm"},
		Status: vmopv1.VirtualMachineStatus{
			BiosUUID:     "bios",
			InstanceUUID: "instance",
			Zone:         "zone-a",
			Hardware:     &vmopv1.VirtualMachineHardwareStatus{},
		},
	}

	var objects []ctrlclient.Object
	classNames := make([]string, classes)
	for i := range classes {
		id := fmt.Sprintf("aa6d5a82-1c88-45da-85d3-%012x", i)
		sc := builder.DummyStorageClassWithID(id)
		sc.Name = fmt.Sprintf("class-%d", i)
		sc.VolumeBindingMode = new(storagev1.VolumeBindingWaitForFirstConsumer)
		classNames[i] = sc.Name
		objects = append(objects, sc, &infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: pkgcfg.FromContext(ctx).PodNamespace,
				Name:      kubeutil.GetStoragePolicyObjectName(id),
			},
			Spec:   infrav1.StoragePolicySpec{ID: id},
			Status: infrav1.StoragePolicyStatus{HostLocal: &hostLocal},
		})
	}
	for i := range claims {
		name := fmt.Sprintf("disk-%d", i)
		bus := int32(i / 15)
		if i%15 == 0 {
			vm.Status.Hardware.Controllers = append(vm.Status.Hardware.Controllers, vmopv1.VirtualControllerStatus{
				Type: vmopv1.VirtualControllerTypeSCSI, BusNumber: bus, DeviceKey: 1000 + bus,
			})
		}
		vol := builder.DummyPVCVolume(name, name)
		vol.ControllerType = vmopv1.VirtualControllerTypeSCSI
		vol.ControllerBusNumber = &bus
		vm.Spec.Volumes = append(vm.Spec.Volumes, vol)
		objects = append(objects, &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Namespace: vm.Namespace, Name: name},
			Spec:       corev1.PersistentVolumeClaimSpec{StorageClassName: &classNames[i%classes]},
			Status:     corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimPending},
		})
	}

	// The fake client's Get round-trips objects through JSON. Match the
	// controller-runtime cache reader for the objects in the PVC loop instead.
	stores := make(map[reflect.Type]cache.Store)
	for _, obj := range objects {
		t := reflect.TypeOf(obj)
		if stores[t] == nil {
			stores[t] = cache.NewStore(cache.MetaNamespaceKeyFunc)
		}
		if err := stores[t].Add(obj); err != nil {
			b.Fatal(err)
		}
	}

	var nodes corev1.NodeList
	wantNode, wantZone := vm.Status.Zone, "true"
	if hostLocal {
		vm.Status.Provider = &vmopv1.VirtualMachineProviderStatus{HostID: "host-31"}
		wantNode, wantZone = "node-31", "false"
		for i := range 32 {
			nodes.Items = append(nodes.Items, corev1.Node{
				ObjectMeta: metav1.ObjectMeta{
					Name: fmt.Sprintf("node-%d", i),
					Annotations: map[string]string{
						kubeutil.ESXHostMoIDNodeAnnotationKey: fmt.Sprintf("host-%d", i),
					},
				},
			})
		}
	}

	var updates int
	c := fake.NewClientBuilder().
		WithScheme(builder.NewScheme()).
		WithIndex(&cnsv1alpha1.CnsNodeVmAttachment{}, "spec.nodeuuid", func(obj ctrlclient.Object) []string {
			return []string{strings.ToLower(obj.(*cnsv1alpha1.CnsNodeVmAttachment).Spec.NodeUUID)}
		}).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, c ctrlclient.WithWatch, key ctrlclient.ObjectKey, obj ctrlclient.Object, opts ...ctrlclient.GetOption) error {
				store := stores[reflect.TypeOf(obj)]
				if store == nil {
					return c.Get(ctx, key, obj, opts...)
				}
				item, found, err := store.GetByKey(cache.NewObjectName(key.Namespace, key.Name).String())
				if err != nil || !found {
					b.Fatalf("cannot get %T %s from store: found=%t, err=%v", obj, key, found, err)
				}
				cloned := item.(ctrlclient.Object).DeepCopyObject()
				reflect.ValueOf(obj).Elem().Set(reflect.ValueOf(cloned).Elem())
				return nil
			},
			List: func(ctx context.Context, c ctrlclient.WithWatch, list ctrlclient.ObjectList, opts ...ctrlclient.ListOption) error {
				if out, ok := list.(*corev1.NodeList); ok {
					nodes.DeepCopyInto(out)
					return nil
				}
				return c.List(ctx, list, opts...)
			},
			Update: func(ctx context.Context, c ctrlclient.WithWatch, obj ctrlclient.Object, opts ...ctrlclient.UpdateOption) error {
				pvc, ok := obj.(*corev1.PersistentVolumeClaim)
				if !ok {
					return c.Update(ctx, obj, opts...)
				}
				if pvc.Annotations[storagehelpers.AnnSelectedNode] != wantNode ||
					pvc.Annotations[constants.CNSSelectedNodeIsZoneAnnotationKey] != wantZone {
					b.Fatalf("unexpected selected node for %s: %v", pvc.Name, pvc.Annotations)
				}
				updates++
				return nil
			},
		}).Build()
	volCtx := &pkgctx.VolumeContext{Context: ctx, VM: vm}
	r := volumebatch.NewReconciler(ctx, c, volCtx.Logger, nil, providerfake.NewVMProvider())

	// Let the controller create the empty batch attachment before timing.
	if err := r.ReconcileNormal(volCtx); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		updates = 0
		if err := r.ReconcileNormal(volCtx); err != nil {
			b.Fatal(err)
		}
		if updates != claims {
			b.Fatalf("selected a node for %d of %d PVCs", updates, claims)
		}
	}
}
