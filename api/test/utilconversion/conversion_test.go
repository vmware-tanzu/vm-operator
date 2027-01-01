// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package utilconversion_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"

	"github.com/vmware-tanzu/vm-operator/api/utilconversion"
	vmopv1a1 "github.com/vmware-tanzu/vm-operator/api/v1alpha1"
	vmopv1a2 "github.com/vmware-tanzu/vm-operator/api/v1alpha2"
	vmopv1a3 "github.com/vmware-tanzu/vm-operator/api/v1alpha3"
	vmopv1a4 "github.com/vmware-tanzu/vm-operator/api/v1alpha4"
	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

func hubVM() *vmopv1.VirtualMachine {
	return &vmopv1.VirtualMachine{
		TypeMeta: metav1.TypeMeta{Kind: "VirtualMachine", APIVersion: vmopv1.GroupVersion.String()},
		ObjectMeta: metav1.ObjectMeta{
			Name: "vm", Namespace: "test",
			Labels:      map[string]string{"app": "old"},
			Annotations: map[string]string{"example.com/remove": "old"},
		},
		Spec: vmopv1.VirtualMachineSpec{
			ClassName:           "medium",
			ReservedProfileName: new("profile"),
			Network: &vmopv1.VirtualMachineNetworkSpec{
				Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
					{Name: "eth0", DHCP4: new(false), UnitNumber: new(int32(9))},
				},
			},
		},
		Status: vmopv1.VirtualMachineStatus{
			Conditions: []metav1.Condition{{
				Type: "Ready", Status: metav1.ConditionTrue, ObservedGeneration: 1<<53 + 1,
			}},
		},
	}
}

func annotation(t *testing.T, obj metav1.Object) map[string]any {
	t.Helper()
	// Ignore key order while preserving integers too large for float64.
	d := json.NewDecoder(strings.NewReader(obj.GetAnnotations()[utilconversion.AnnotationKey]))
	d.UseNumber()
	var data map[string]any
	if err := d.Decode(&data); err != nil {
		t.Fatal(err)
	}
	if _, ok := data["metadata"]; ok {
		t.Fatal("unexpected top-level metadata in conversion annotation")
	}
	return data
}

func vmSpokes() []ctrlconversion.Convertible {
	return []ctrlconversion.Convertible{
		&vmopv1a1.VirtualMachine{}, &vmopv1a2.VirtualMachine{},
		&vmopv1a3.VirtualMachine{}, &vmopv1a4.VirtualMachine{},
		&vmopv1a5.VirtualMachine{},
	}
}

func TestVMNetworkInterfaceOrder(t *testing.T) {
	vm := hubVM()
	// Some callers pair NICs by index. Keep both names and unit numbers unsorted.
	vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
		{Name: "eth2", UnitNumber: new(int32(9))},
		{Name: "eth0", UnitNumber: new(int32(11))},
		{Name: "eth1", UnitNumber: new(int32(7))},
	}

	for _, spoke := range vmSpokes() {
		t.Run(fmt.Sprintf("%T", spoke), func(t *testing.T) {
			// Decode into a fresh spoke so only fields carried over JSON survive.
			decoded := spoke.DeepCopyObject().(ctrlconversion.Convertible)
			if err := spoke.ConvertFrom(vm.DeepCopy()); err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(spoke)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, decoded); err != nil {
				t.Fatal(err)
			}
			var restored vmopv1.VirtualMachine
			if err := decoded.ConvertTo(&restored); err != nil {
				t.Fatal(err)
			}
			if restored.Spec.Network == nil {
				t.Fatal("network missing after conversion")
			}
			if diff := cmp.Diff(vm.Spec.Network.Interfaces, restored.Spec.Network.Interfaces); diff != "" {
				t.Errorf("interface order or values changed (-want +got)\n%s", diff)
			}
		})
	}
}

func TestVMConversionAnnotation(t *testing.T) {
	vm := hubVM()
	var legacy metav1.ObjectMeta
	if err := utilconversion.MarshalData(vm, &legacy); err != nil {
		t.Fatal(err)
	}
	want := annotation(t, &legacy)

	for _, spoke := range vmSpokes() {
		t.Run(fmt.Sprintf("%T", spoke), func(t *testing.T) {
			if err := spoke.ConvertFrom(vm.DeepCopy()); err != nil {
				t.Fatal(err)
			}
			meta := spoke.(metav1.Object)
			expected := want
			if _, ok := spoke.(*vmopv1a5.VirtualMachine); ok {
				// v1alpha5 carries className directly. All other fields in this
				// fixture are needed for restoration or identify the saved NIC.
				expected = annotation(t, &legacy)
				delete(expected["spec"].(map[string]any), "className")
			}
			if diff := cmp.Diff(expected, annotation(t, meta)); diff != "" {
				t.Fatalf("conversion data changed (-legacy +typed)\n%s", diff)
			}

			meta.GetLabels()["app"] = "new"
			delete(meta.GetAnnotations(), "example.com/remove")
			meta.GetAnnotations()["example.com/add"] = "new"
			var restored vmopv1.VirtualMachine
			if err := spoke.ConvertTo(&restored); err != nil {
				t.Fatal(err)
			}
			if restored.Labels["app"] != "new" || restored.Name != vm.Name || restored.Namespace != vm.Namespace {
				t.Errorf("unexpected metadata after conversion: %+v", restored.ObjectMeta)
			}
			if diff := cmp.Diff(map[string]string{"example.com/add": "new"}, restored.Annotations); diff != "" {
				t.Errorf("annotations after conversion (-want +got)\n%s", diff)
			}
			if diff := cmp.Diff(vm.Spec.ReservedProfileName, restored.Spec.ReservedProfileName); diff != "" {
				t.Errorf("reserved profile changed (-want +got)\n%s", diff)
			}
		})
	}
}

func TestV1Alpha5VMAnnotationCompatibility(t *testing.T) {
	vm := hubVM()
	vm.Spec.Network.HostName = "before"
	vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
		{Name: "eth2", DHCP4: new(true), MACAddr: "00:50:56:00:00:01"},
		{Name: "eth0", DHCP6: new(false), UnitNumber: new(int32(9)), MTU: new(int64(1500))},
		{Name: "eth1", UnitNumber: new(int32(7))},
	}

	var spoke vmopv1a5.VirtualMachine
	if err := spoke.ConvertFrom(vm.DeepCopy()); err != nil {
		t.Fatal(err)
	}
	saved := annotation(t, &spoke)
	var full metav1.ObjectMeta
	if err := utilconversion.MarshalSpecStatus(vm.TypeMeta, &vm.Spec, &vm.Status, &full); err != nil {
		t.Fatal(err)
	}
	wantSpec := annotation(t, &full)["spec"].(map[string]any)
	delete(wantSpec, "className")
	if diff := cmp.Diff(wantSpec, saved["spec"]); diff != "" {
		t.Fatalf("unexpected saved fields (-want +got)\n%s", diff)
	}

	// An older client can change shared fields and reorder NICs. Hub-only
	// fields must follow their names with either generation of annotation.
	spoke.Spec.ClassName = "large"
	spoke.Spec.Network.HostName = "after"
	nics := spoke.Spec.Network.Interfaces
	nics[0], nics[2] = nics[2], nics[0]
	nics[1].MTU = new(int64(9000))
	want := vm.DeepCopy()
	want.Spec.ClassName = "large"
	want.Spec.Network.HostName = "after"
	wantNICs := want.Spec.Network.Interfaces
	wantNICs[0], wantNICs[2] = wantNICs[2], wantNICs[0]
	wantNICs[1].MTU = new(int64(9000))

	legacy := spoke.DeepCopy()
	legacy.Annotations[utilconversion.AnnotationKey] = full.Annotations[utilconversion.AnnotationKey]
	for name, input := range map[string]*vmopv1a5.VirtualMachine{"full": legacy, "compact": &spoke} {
		t.Run(name, func(t *testing.T) {
			var restored vmopv1.VirtualMachine
			if err := input.ConvertTo(&restored); err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(want.Spec, restored.Spec); diff != "" {
				t.Errorf("restored spec (-want +got)\n%s", diff)
			}
			if diff := cmp.Diff(want.Status, restored.Status); diff != "" {
				t.Errorf("restored status (-want +got)\n%s", diff)
			}
		})
	}
}

func TestReplicaSetTemplateMetadata(t *testing.T) {
	var rs vmopv1.VirtualMachineReplicaSet
	rs.Name = "replicas"
	rs.Spec.Template.Labels = map[string]string{"app": "web"}
	rs.Spec.Template.Annotations = map[string]string{"example.com/key": "value"}
	var dst metav1.ObjectMeta
	if err := utilconversion.MarshalSpecStatus(rs.TypeMeta, &rs.Spec, &rs.Status, &dst); err != nil {
		t.Fatal(err)
	}
	annotation(t, &dst)
	var restored vmopv1.VirtualMachineReplicaSet
	if ok, err := utilconversion.UnmarshalData(&dst, &restored); err != nil || !ok {
		t.Fatalf("restore conversion annotation: found=%t err=%v", ok, err)
	}
	if diff := cmp.Diff(rs.Spec.Template.ObjectMeta, restored.Spec.Template.ObjectMeta); diff != "" {
		t.Errorf("template metadata changed (-want +got)\n%s", diff)
	}
}

func BenchmarkVMConversionAnnotation(b *testing.B) {
	for _, fields := range []int{0, 100} {
		vm := hubVM()
		if fields > 0 {
			managed := make(map[string]struct{}, fields)
			for i := range fields {
				managed[fmt.Sprintf("f:field%d", i)] = struct{}{}
			}
			raw, err := json.Marshal(managed)
			if err != nil {
				b.Fatal(err)
			}
			vm.ManagedFields = []metav1.ManagedFieldsEntry{{
				Manager: "test", FieldsType: "FieldsV1", FieldsV1: &metav1.FieldsV1{Raw: raw},
			}}
		}
		b.Run(fmt.Sprintf("fields=%d", fields), func(b *testing.B) {
			b.Run("MarshalData", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if err := utilconversion.MarshalData(vm, &metav1.ObjectMeta{}); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("MarshalSpecStatus", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if err := utilconversion.MarshalSpecStatus(vm.TypeMeta, &vm.Spec, &vm.Status, &metav1.ObjectMeta{}); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}

// BenchmarkV1Alpha5VMConversion measures the annotation size and both directions
// of conversion with two NICs, one of which needs hub fields restored.
func BenchmarkV1Alpha5VMConversion(b *testing.B) {
	vm := hubVM()
	vm.Spec.Network.Interfaces = append(vm.Spec.Network.Interfaces,
		vmopv1.VirtualMachineNetworkInterfaceSpec{
			Name: "eth1", DHCP4: new(true), MACAddr: "00:50:56:00:00:01",
		})
	// Generated conversions share the metadata map. Start each down-conversion
	// without annotations so the measured VM does not acquire the last result.
	vm.Annotations = nil
	var spoke vmopv1a5.VirtualMachine
	if err := spoke.ConvertFrom(vm); err != nil {
		b.Fatal(err)
	}
	data := spoke.Annotations[utilconversion.AnnotationKey]
	b.Run("ConvertFrom", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := new(vmopv1a5.VirtualMachine).ConvertFrom(vm); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(len(data)), "annotation-B/op")
	})
	b.Run("ConvertTo", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			// ConvertTo removes the annotation on success.
			spoke.Annotations[utilconversion.AnnotationKey] = data
			if err := spoke.ConvertTo(new(vmopv1.VirtualMachine)); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestVMRestoreCdromEdits(t *testing.T) {
	vm := hubVM()
	vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
		Cdrom: []vmopv1.VirtualMachineCdromSpec{
			{Name: "first", ControllerType: vmopv1.VirtualControllerTypeIDE, ControllerBusNumber: new(int32(0)), UnitNumber: new(int32(1))},
			{Name: "removed"},
			{Name: "last", ControllerType: vmopv1.VirtualControllerTypeSATA, ControllerBusNumber: new(int32(1)), UnitNumber: new(int32(2))},
		},
	}
	for _, spoke := range []ctrlconversion.Convertible{&vmopv1a3.VirtualMachine{}, &vmopv1a4.VirtualMachine{}} {
		t.Run(fmt.Sprintf("%T", spoke), func(t *testing.T) {
			if err := spoke.ConvertFrom(vm.DeepCopy()); err != nil {
				t.Fatal(err)
			}
			// Replace the spoke list while retaining the original annotation.
			if err := json.Unmarshal([]byte(`{"spec":{"cdrom":[{"name":"last","connected":true},{"name":"first"}]}}`), spoke); err != nil {
				t.Fatal(err)
			}
			var restored vmopv1.VirtualMachine
			if err := spoke.ConvertTo(&restored); err != nil {
				t.Fatal(err)
			}
			cdroms := vm.Spec.Hardware.Cdrom
			want := []vmopv1.VirtualMachineCdromSpec{cdroms[2], cdroms[0]}
			want[0].Connected = new(true)
			if diff := cmp.Diff(want, restored.Spec.Hardware.Cdrom); diff != "" {
				t.Errorf("CD-ROM edits or controller placement changed (-want +got)\n%s", diff)
			}
		})
	}
}

func TestVMRestoreEmptyPolicies(t *testing.T) {
	for _, spoke := range vmSpokes() {
		// v1alpha5 carries policies directly.
		if _, ok := spoke.(*vmopv1a5.VirtualMachine); ok {
			continue
		}
		t.Run(fmt.Sprintf("%T", spoke), func(t *testing.T) {
			if err := spoke.ConvertFrom(hubVM()); err != nil {
				t.Fatal(err)
			}
			// The normal writer omits empty policies. Supply an explicit empty array.
			spoke.(metav1.Object).GetAnnotations()[utilconversion.AnnotationKey] = `{"spec":{"policies":[]}}`
			var restored vmopv1.VirtualMachine
			if err := spoke.ConvertTo(&restored); err != nil {
				t.Fatal(err)
			}
			if restored.Spec.Policies == nil || len(restored.Spec.Policies) != 0 {
				t.Errorf("expected empty policies, got %#v", restored.Spec.Policies)
			}
		})
	}
}

func vmWithDevices() *vmopv1.VirtualMachine {
	vm := hubVM()
	vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
		VGPUs:                      []vmopv1.VirtualMachineVGPUDevice{{Name: "gpu", ProfileName: "small", EnableUVM: new(false)}},
		DynamicDirectPathIODevices: []vmopv1.VirtualMachineDynamicDirectPathIODevice{{Name: "pci", VendorID: new(int64(4318))}},
	}
	vm.Spec.Affinity = &vmopv1.AffinitySpec{VMAffinity: &vmopv1.VMAffinitySpec{
		RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{{TopologyKey: "zone"}},
	}}
	vm.Spec.Policies = []vmopv1.PolicySpec{{Name: "policy"}}
	vm.Spec.Network.Interfaces[0].IPAMModes = []corev1.IPFamily{corev1.IPv4Protocol, corev1.IPv6Protocol}
	return vm
}

func TestVMRestoreOwnership(t *testing.T) {
	for _, spoke := range vmSpokes() {
		t.Run(fmt.Sprintf("%T", spoke), func(t *testing.T) {
			vm := vmWithDevices()
			if err := spoke.ConvertFrom(vm); err != nil {
				t.Fatal(err)
			}
			var restored vmopv1.VirtualMachine
			if err := spoke.ConvertTo(&restored); err != nil {
				t.Fatal(err)
			}
			// Mutating restored fields must leave the original hub values intact.
			*restored.Spec.Hardware.VGPUs[0].EnableUVM = true
			*restored.Spec.Hardware.DynamicDirectPathIODevices[0].VendorID = 0
			restored.Spec.Network.Interfaces[0].IPAMModes[0] = corev1.IPv6Protocol
			// v1alpha5 already represents policies and this affinity term.
			if _, ok := spoke.(*vmopv1a5.VirtualMachine); !ok {
				restored.Spec.Policies[0].Name = "changed"
				restored.Spec.Affinity.VMAffinity.RequiredDuringSchedulingPreferredDuringExecution[0].TopologyKey = "changed"
			}
			if diff := cmp.Diff(vmWithDevices().Spec, vm.Spec); diff != "" {
				t.Errorf("original VM changed (-want +got)\n%s", diff)
			}
		})
	}
}

// BenchmarkVMRestore measures conversion with hardware, affinity, policies and IPAM modes.
func BenchmarkVMRestore(b *testing.B) {
	for _, spoke := range vmSpokes() {
		b.Run(fmt.Sprintf("%T", spoke), func(b *testing.B) {
			if err := spoke.ConvertFrom(vmWithDevices()); err != nil {
				b.Fatal(err)
			}
			annotations := spoke.(metav1.Object).GetAnnotations()
			data := annotations[utilconversion.AnnotationKey]
			b.ReportAllocs()
			for b.Loop() {
				annotations[utilconversion.AnnotationKey] = data
				if err := spoke.ConvertTo(new(vmopv1.VirtualMachine)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestGroupConversionAnnotation(t *testing.T) {
	hub := &vmopv1.VirtualMachineGroup{
		Spec: vmopv1.VirtualMachineGroupSpec{
			GroupName: "before",
			BootOrder: []vmopv1.VirtualMachineGroupBootOrderGroup{
				{Members: []vmopv1.GroupMember{{Name: "db"}}},
				{PowerOffDelay: &metav1.Duration{}},
			},
		},
		Status: vmopv1.VirtualMachineGroupStatus{
			Members: []vmopv1.VirtualMachineGroupMemberStatus{{Name: "db", Kind: "VirtualMachine"}},
		},
	}
	var full metav1.ObjectMeta
	if err := utilconversion.MarshalSpecStatus(hub.TypeMeta, &hub.Spec, &hub.Status, &full); err != nil {
		t.Fatal(err)
	}
	for _, spoke := range []interface {
		ctrlconversion.Convertible
		metav1.Object
		SetGroupName(string)
	}{
		&vmopv1a2.VirtualMachineGroup{}, &vmopv1a3.VirtualMachineGroup{},
		&vmopv1a4.VirtualMachineGroup{}, &vmopv1a5.VirtualMachineGroup{},
	} {
		t.Run(fmt.Sprintf("%T", spoke), func(t *testing.T) {
			if err := spoke.ConvertFrom(hub.DeepCopy()); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{
				"spec": map[string]any{"bootOrder": []any{
					map[string]any{}, map[string]any{"powerOffDelay": "0s"},
				}},
				"status": map[string]any{},
			}
			if diff := cmp.Diff(want, annotation(t, spoke)); diff != "" {
				t.Fatalf("saved group data (-want +got)\n%s", diff)
			}

			spoke.SetGroupName("after")
			expected := hub.DeepCopy()
			expected.Spec.GroupName = "after"
			for format, data := range map[string]string{
				"compact": spoke.GetAnnotations()[utilconversion.AnnotationKey],
				"full":    full.Annotations[utilconversion.AnnotationKey],
			} {
				spoke.SetAnnotations(map[string]string{utilconversion.AnnotationKey: data})
				var restored vmopv1.VirtualMachineGroup
				if err := spoke.ConvertTo(&restored); err != nil {
					t.Fatal(err)
				}
				if diff := cmp.Diff(expected.Spec, restored.Spec); diff != "" {
					t.Errorf("%s annotation restored group spec (-want +got)\n%s", format, diff)
				}
			}
		})
	}
}

func TestSnapshotConversionAnnotation(t *testing.T) {
	hub := &vmopv1.VirtualMachineSnapshot{
		Spec: vmopv1.VirtualMachineSnapshotSpec{Description: "before"},
		Status: vmopv1.VirtualMachineSnapshotStatus{
			UniqueID: "old",
			Disks: []vmopv1.VirtualMachineSnapshotDiskStatus{
				{ID: "disk-1", ChangedBlockTrackingID: "cbt-1"},
			},
		},
	}
	var spoke vmopv1a5.VirtualMachineSnapshot
	if err := spoke.ConvertFrom(hub); err != nil {
		t.Fatal(err)
	}
	var full metav1.ObjectMeta
	if err := utilconversion.MarshalSpecStatus(hub.TypeMeta, &hub.Spec, &hub.Status, &full); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"spec": map[string]any{},
		"status": map[string]any{"disks": []any{
			map[string]any{"id": "disk-1", "changedBlockTrackingID": "cbt-1"},
		}},
	}
	if diff := cmp.Diff(want, annotation(t, &spoke)); diff != "" {
		t.Fatalf("saved snapshot data (-want +got)\n%s", diff)
	}

	spoke.Spec.Description = "after"
	spoke.Status.UniqueID = "new"
	expected := hub.DeepCopy()
	expected.Spec.Description = "after"
	expected.Status.UniqueID = "new"
	for format, data := range map[string]string{
		"compact": spoke.Annotations[utilconversion.AnnotationKey],
		"full":    full.Annotations[utilconversion.AnnotationKey],
	} {
		spoke.Annotations = map[string]string{utilconversion.AnnotationKey: data}
		var restored vmopv1.VirtualMachineSnapshot
		if err := spoke.ConvertTo(&restored); err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(expected.Spec, restored.Spec); diff != "" {
			t.Errorf("%s annotation restored snapshot spec (-want +got)\n%s", format, diff)
		}
		if diff := cmp.Diff(expected.Status, restored.Status); diff != "" {
			t.Errorf("%s annotation restored snapshot status (-want +got)\n%s", format, diff)
		}
	}
}

// pruneEmpty removes the null, empty string and empty object values that fields
// without omitempty always write.
func pruneEmpty(value any) {
	switch v := value.(type) {
	case []any:
		for i := range v {
			pruneEmpty(v[i])
		}
	case map[string]any:
		for k, child := range v {
			pruneEmpty(child)
			if m, ok := child.(map[string]any); child == nil || child == "" || (ok && len(m) == 0) {
				delete(v, k)
			}
		}
	}
}

// TestImageCacheConversionAnnotation verifies that the writers save only what
// ConvertTo restores, and that compact and full annotations restore the same hub
// after an older client edits the spoke.
func TestImageCacheConversionAnnotation(t *testing.T) {
	conditions := []metav1.Condition{{
		Type: "Ready", Status: metav1.ConditionTrue, Reason: "True", ObservedGeneration: 1<<53 + 1,
	}}
	conditionsJSON := []any{map[string]any{
		"type": "Ready", "status": "True", "reason": "True", "observedGeneration": json.Number("9007199254740993"),
	}}
	cache := &vmopv1.VirtualMachineImageCache{
		Spec: vmopv1.VirtualMachineImageCacheSpec{ProviderID: "item", ProviderVersion: "before"},
		Status: vmopv1.VirtualMachineImageCacheStatus{
			Blob:       &vmopv1.VirtualMachineImageCacheBlobStatus{ConfigMapName: "blob", ProviderVersion: "v1"},
			Conditions: conditions,
		},
	}
	var full metav1.ObjectMeta
	if err := utilconversion.MarshalData(cache, &full); err != nil {
		t.Fatal(err)
	}
	const edit = `{"spec":{"providerVersion":"after"}}`
	blobJSON := map[string]any{"configMapName": "blob", "providerVersion": "v1"}

	for _, tc := range []struct {
		spokes []ctrlconversion.Convertible
		status map[string]any
	}{
		{
			spokes: []ctrlconversion.Convertible{&vmopv1a3.VirtualMachineImageCache{}, &vmopv1a4.VirtualMachineImageCache{}}, //nolint:staticcheck // Deprecated spokes are still served.
			status: map[string]any{"blob": blobJSON, "conditions": conditionsJSON},
		},
		{
			spokes: []ctrlconversion.Convertible{&vmopv1a5.VirtualMachineImageCache{}},
			status: map[string]any{"blob": blobJSON},
		},
	} {
		for _, spoke := range tc.spokes {
			t.Run(fmt.Sprintf("%T", spoke), func(t *testing.T) {
				if err := spoke.ConvertFrom(cache.DeepCopy()); err != nil {
					t.Fatal(err)
				}
				meta := spoke.(metav1.Object)
				saved := annotation(t, meta)
				for field, want := range map[string]map[string]any{"spec": {}, "status": tc.status} {
					got := saved[field].(map[string]any)
					pruneEmpty(got)
					if diff := cmp.Diff(want, got); diff != "" {
						t.Errorf("saved %s (-want +got)\n%s", field, diff)
					}
				}

				if err := json.Unmarshal([]byte(edit), spoke); err != nil {
					t.Fatal(err)
				}
				want := cache.DeepCopy()
				if err := json.Unmarshal([]byte(edit), want); err != nil {
					t.Fatal(err)
				}
				for format, data := range map[string]string{
					"compact": meta.GetAnnotations()[utilconversion.AnnotationKey],
					"full":    full.Annotations[utilconversion.AnnotationKey],
				} {
					meta.SetAnnotations(map[string]string{utilconversion.AnnotationKey: data})
					restored := &vmopv1.VirtualMachineImageCache{}
					if err := spoke.ConvertTo(restored); err != nil {
						t.Fatal(err)
					}
					restored.SetAnnotations(nil)
					if diff := cmp.Diff(want, restored); diff != "" {
						t.Errorf("%s annotation restored hub (-want +got)\n%s", format, diff)
					}
				}
			})
		}
	}
}

// BenchmarkClassConversion measures both directions for a class whose raw
// ConfigSpec has settings that conversion promotes into typed policies.
func BenchmarkClassConversion(b *testing.B) {
	var (
		src   vmopv1a5.VirtualMachineClass
		hub   vmopv1.VirtualMachineClass
		spoke vmopv1a5.VirtualMachineClass
	)
	src.Name = "small"
	src.Spec.Hardware.Cpus = 4
	src.Spec.ConfigSpec = json.RawMessage(`{"_typeName":"VirtualMachineConfigSpec","cpuHotAddEnabled":true,` +
		`"extraConfig":[{"_typeName":"OptionValue","key":"foo","value":{"_typeName":"string","_value":"bar"}}]}`)
	if err := src.ConvertTo(&hub); err != nil {
		b.Fatal(err)
	}
	if err := spoke.ConvertFrom(&hub); err != nil {
		b.Fatal(err)
	}
	b.Run("ConvertFrom", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := new(vmopv1a5.VirtualMachineClass).ConvertFrom(&hub); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ConvertTo", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := spoke.ConvertTo(new(vmopv1.VirtualMachineClass)); err != nil {
				b.Fatal(err)
			}
		}
	})
}
