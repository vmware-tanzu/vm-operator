// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package crypto_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/go-logr/logr"
	"github.com/vmware/govmomi"
	"github.com/vmware/govmomi/crypto"
	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/soap"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/cache"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	byokv1 "github.com/vmware-tanzu/vm-operator/external/byok/api/v1alpha1"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	ctxop "github.com/vmware-tanzu/vm-operator/pkg/context/operation"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig"
	pkgcrypto "github.com/vmware-tanzu/vm-operator/pkg/vmconfig/crypto"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

// BenchmarkReconcileFCDs measures one Reconcile of an existing encrypted VM
// whose PVC-backed disks already are in their desired encryption state. Reads
// from Kubernetes use a client-go store and deep copies to model the informer
// cache.
//
// Plain cases use PVCs whose StorageClass is not encrypted and make no calls to
// vCenter, so they isolate the cost of the lookups in Kubernetes. Encrypted
// cases validate a key provider in an in-process vcsim for the VM and for each
// disk, so their time and allocations also include the vCenter client and the
// simulator.
//
//	go test ./pkg/vmconfig/crypto -run '^$' -bench '^BenchmarkReconcileFCDs$' -benchmem
func BenchmarkReconcileFCDs(b *testing.B) {
	for _, tc := range []struct{ claims, classes int }{
		{1, 1}, {10, 1}, {60, 1}, {60, 4}, {60, 60},
	} {
		name := fmt.Sprintf("PVCs=%d/Classes=%d", tc.claims, tc.classes)
		b.Run(name+"/Encrypted", func(b *testing.B) {
			benchmarkReconcileFCDs(b, tc.claims, tc.classes, true)
		})
		b.Run(name+"/Plain", func(b *testing.B) {
			benchmarkReconcileFCDs(b, tc.claims, tc.classes, false)
		})
	}
}

func benchmarkReconcileFCDs(b *testing.B, claims, classes int, encrypted bool) {
	b.Helper()

	const namespace = "bench"

	providerID, keyID := "provider", "key"

	r := pkgcrypto.New()
	ctx := ctxop.WithContext(pkgcfg.UpdateContext(
		pkgcfg.NewContext(),
		func(cfg *pkgcfg.Config) { cfg.PodNamespace = "vmop-system" }))
	ctx = vmconfig.WithContext(r.WithContext(ctx))
	ctx = logr.NewContext(ctx, logr.Discard())
	ctx = pkgctx.WithVMRecentTasks(ctx, []vimtypes.TaskInfo{})

	var (
		vimClient = &vim25.Client{}
		soapCalls = &countingRoundTripper{}
	)
	if encrypted {
		vimClient, providerID, keyID = newBenchmarkKMS(ctx, b)
		soapCalls.RoundTripper = vimClient.RoundTripper
		vimClient.RoundTripper = soapCalls
	}

	cryptoKeyID := func() *vimtypes.CryptoKeyId {
		return &vimtypes.CryptoKeyId{
			KeyId:      keyID,
			ProviderId: &vimtypes.KeyProviderId{Id: providerID},
		}
	}

	var objects []ctrlclient.Object
	addClass := func(name, policyID string, encrypted bool) {
		sc := builder.DummyStorageClassWithID(policyID)
		sc.Name = name
		objects = append(objects, sc, &infrav1.StoragePolicy{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: pkgcfg.FromContext(ctx).PodNamespace,
				Name:      kubeutil.GetStoragePolicyObjectName(policyID),
			},
			Status: infrav1.StoragePolicyStatus{Encrypted: encrypted},
		})
	}
	policyID := func(i int) string {
		return fmt.Sprintf("aa6d5a82-1c88-45da-85d3-%012x", i)
	}

	// The VM's own class is encrypted, and is not one of the PVCs' classes.
	addClass("vm-class", policyID(classes), true)
	classNames := make([]string, classes)
	for i := range classes {
		classNames[i] = fmt.Sprintf("class-%d", i)
		addClass(classNames[i], policyID(i), encrypted)
	}

	objects = append(objects, &byokv1.EncryptionClass{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "enc"},
		Spec: byokv1.EncryptionClassSpec{
			KeyProvider: providerID,
			KeyID:       keyID,
		},
	})

	vm := &vmopv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "bench"},
		Spec: vmopv1.VirtualMachineSpec{
			StorageClass: "vm-class",
			Crypto: &vmopv1.VirtualMachineCryptoSpec{
				UseDefaultKeyProvider: new(false),
			},
		},
	}
	if encrypted {
		vm.Spec.Crypto.EncryptionClassName = "enc"
	}
	moVM := mo.VirtualMachine{
		Config: &vimtypes.VirtualMachineConfigInfo{KeyId: cryptoKeyID()},
	}

	for i := range claims {
		var (
			name = fmt.Sprintf("disk-%d", i)
			bus  = int32(i / 15)
			unit = int32(i % 15)
		)
		// Unit number 7 belongs to the SCSI controller.
		if unit >= 7 {
			unit++
		}
		if i%15 == 0 {
			moVM.Config.Hardware.Device = append(
				moVM.Config.Hardware.Device,
				&vimtypes.ParaVirtualSCSIController{
					VirtualSCSIController: vimtypes.VirtualSCSIController{
						VirtualController: vimtypes.VirtualController{
							VirtualDevice: vimtypes.VirtualDevice{Key: 1000 + bus},
							BusNumber:     bus,
						},
					},
				})
		}

		backing := &vimtypes.VirtualDiskFlatVer2BackingInfo{
			VirtualDeviceFileBackingInfo: vimtypes.VirtualDeviceFileBackingInfo{
				FileName: fmt.Sprintf("[datastore1] bench/%s.vmdk", name),
			},
			Uuid: name,
		}
		if encrypted {
			backing.KeyId = cryptoKeyID()
		}
		moVM.Config.Hardware.Device = append(
			moVM.Config.Hardware.Device,
			&vimtypes.VirtualDisk{
				VirtualDevice: vimtypes.VirtualDevice{
					Key:           int32(2000 + i),
					ControllerKey: 1000 + bus,
					UnitNumber:    &unit,
					Backing:       backing,
				},
				VDiskId: &vimtypes.ID{Id: name},
			})

		vol := builder.DummyPVCVolume(name, name)
		vol.ControllerType = vmopv1.VirtualControllerTypeSCSI
		vol.ControllerBusNumber = &bus
		vol.UnitNumber = &unit
		vm.Spec.Volumes = append(vm.Spec.Volumes, vol)

		objects = append(objects, &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: namespace,
				Name:      name,
				Annotations: map[string]string{
					pkgconst.PVCEncryptionClassNameAnnotation: "enc",
				},
			},
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName: &classNames[i%classes],
			},
		})
	}

	// The fake client's Get round-trips objects through JSON. Match the
	// controller-runtime cache reader instead.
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

	var gets int
	c := fake.NewClientBuilder().
		WithScheme(builder.NewScheme()).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(_ context.Context, _ ctrlclient.WithWatch, key ctrlclient.ObjectKey, obj ctrlclient.Object, _ ...ctrlclient.GetOption) error {
				gets++
				store := stores[reflect.TypeOf(obj)]
				if store == nil {
					b.Fatalf("unexpected get of %T %s", obj, key)
				}
				item, found, err := store.GetByKey(cache.NewObjectName(key.Namespace, key.Name).String())
				if err != nil || !found {
					b.Fatalf("cannot get %T %s from store: found=%t, err=%v", obj, key, found, err)
				}
				cloned := item.(ctrlclient.Object).DeepCopyObject()
				reflect.ValueOf(obj).Elem().Set(reflect.ValueOf(cloned).Elem())
				return nil
			},
		}).Build()

	b.ReportAllocs()
	for b.Loop() {
		gets, soapCalls.count = 0, 0
		configSpec := &vimtypes.VirtualMachineConfigSpec{}
		if err := r.Reconcile(ctx, c, vimClient, vm, moVM, configSpec); err != nil {
			b.Fatal(err)
		}
		if len(configSpec.DeviceChange) != 0 || configSpec.Crypto != nil {
			b.Fatal("unexpected change to the VM's encryption")
		}
	}
	b.ReportMetric(float64(gets), "gets/op")
	b.ReportMetric(float64(soapCalls.count), "vccalls/op")
}

type countingRoundTripper struct {
	soap.RoundTripper
	count int
}

func (c *countingRoundTripper) RoundTrip(
	ctx context.Context,
	req, res soap.HasFault) error {

	c.count++
	return c.RoundTripper.RoundTrip(ctx, req, res)
}

// newBenchmarkKMS starts a vcsim with a standard key provider and returns a
// client for it, along with the provider ID and a key ID.
func newBenchmarkKMS(
	ctx context.Context,
	b *testing.B) (*vim25.Client, string, string) {

	b.Helper()

	model := simulator.VPX()
	b.Cleanup(model.Remove)
	if err := model.Create(); err != nil {
		b.Fatal(err)
	}
	server := model.Service.NewServer()
	b.Cleanup(server.Close)

	client, err := govmomi.NewClient(ctx, server.URL, true)
	if err != nil {
		b.Fatal(err)
	}

	const providerID = "bench-provider"
	m := crypto.NewManagerKmip(client.Client)
	if err := m.RegisterKmsCluster(
		ctx,
		providerID,
		vimtypes.KmipClusterInfoKmsManagementTypeTrustAuthority); err != nil {

		b.Fatal(err)
	}
	keyID, err := m.GenerateKey(ctx, providerID)
	if err != nil {
		b.Fatal(err)
	}

	return client.Client, providerID, keyID
}
