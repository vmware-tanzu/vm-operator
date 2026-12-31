// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/resource"
	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"

	vmopv1a1 "github.com/vmware-tanzu/vm-operator/api/v1alpha1"
	vmopv1a2 "github.com/vmware-tanzu/vm-operator/api/v1alpha2"
	vmopv1a3 "github.com/vmware-tanzu/vm-operator/api/v1alpha3"
	vmopv1a4 "github.com/vmware-tanzu/vm-operator/api/v1alpha4"
	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// These tests cover the conversion of a class that uses every legacy setting
// at once. The conversion of each setting is tested on its own elsewhere; here
// the policies share one object and one conversion annotation.

var olderClassVersions = []struct {
	name string
	new  func() ctrlconversion.Convertible
}{
	{"v1alpha1", func() ctrlconversion.Convertible { return &vmopv1a1.VirtualMachineClass{} }},
	{"v1alpha2", func() ctrlconversion.Convertible { return &vmopv1a2.VirtualMachineClass{} }},
	{"v1alpha3", func() ctrlconversion.Convertible { return &vmopv1a3.VirtualMachineClass{} }},
	{"v1alpha4", func() ctrlconversion.Convertible { return &vmopv1a4.VirtualMachineClass{} }},
	{"v1alpha5", func() ctrlconversion.Convertible { return &vmopv1a5.VirtualMachineClass{} }},
}

// fullLegacyClass returns a class that sets devices, reservations, shares, a
// NIC card, a reserved profile and many ExtraConfig keys.
func fullLegacyClass(t *testing.T) *vmopv1a5.VirtualMachineClass {
	t.Helper()

	extraConfig := []map[string]string{
		{"key": "numa.nodeAffinity", "value": "0,1"},
		{"key": "sched.mem.lpage.enable1GPage", "value": "TRUE"},
		{"key": "ethernet0.ctxPerDev", "value": "1"},
		{"key": "example.pattern[*]?", "value": `a\b*c?[d]`},
		{"key": "example.long", "value": strings.Repeat("v", 2048)},
	}
	for i := range 200 {
		extraConfig = append(extraConfig, map[string]string{
			"key":   fmt.Sprintf("example.key%d", i),
			"value": strings.Repeat("v", 1024),
		})
	}
	configSpec, err := json.Marshal(map[string]any{
		"_typeName":        "VirtualMachineConfigSpec",
		"version":          "vmx-21",
		"extraConfig":      extraConfig,
		"cpuHotAddEnabled": true,
		"memoryAllocation": map[string]any{
			"shares": map[string]any{"level": "high", "shares": 0},
		},
		"deviceChange": []any{map[string]any{
			"_typeName": "VirtualDeviceConfigSpec",
			"operation": "add",
			"device":    map[string]any{"_typeName": "VirtualVmxnet3", "key": -100},
		}},
	})
	NewWithT(t).Expect(err).ToNot(HaveOccurred())

	class := &vmopv1a5.VirtualMachineClass{}
	class.Name, class.Namespace = "full", "ns"
	class.Spec.Hardware.Cpus = 4
	class.Spec.Hardware.Memory = resource.MustParse("8Gi")
	for i := range 4 {
		class.Spec.Hardware.Devices.VGPUDevices = append(class.Spec.Hardware.Devices.VGPUDevices,
			vmopv1a5.VGPUDevice{ProfileName: fmt.Sprintf("grid_%d", i)})
		class.Spec.Hardware.Devices.DynamicDirectPathIODevices = append(class.Spec.Hardware.Devices.DynamicDirectPathIODevices,
			vmopv1a5.DynamicDirectPathIODevice{VendorID: 4318, DeviceID: 7000 + int64(i), CustomLabel: "gpu"})
	}
	class.Spec.Policies.Resources.Requests.Cpu = resource.MustParse("2")
	class.Spec.Policies.Resources.Limits.Cpu = resource.MustParse("4")
	class.Spec.ConfigSpec = configSpec
	class.Spec.ReservedProfileID = "profile-a"
	class.Spec.ReservedSlots = 2
	return class
}

// throughAPI converts the hub class to the given version, serializes it as the
// API server would, and returns the decoded object.
func throughAPI(g Gomega, hub *vmopv1.VirtualMachineClass, spoke ctrlconversion.Convertible) int {
	g.Expect(spoke.ConvertFrom(hub.DeepCopy())).To(Succeed())
	data, err := json.Marshal(spoke)
	g.Expect(err).ToNot(HaveOccurred())
	g.Expect(json.Unmarshal(data, spoke)).To(Succeed())

	var obj struct {
		Metadata struct {
			Annotations map[string]string `json:"annotations"`
		} `json:"metadata"`
	}
	g.Expect(json.Unmarshal(data, &obj)).To(Succeed())
	size := 0
	for k, v := range obj.Metadata.Annotations {
		size += len(k) + len(v)
	}
	return size
}

func classSpecJSON(g Gomega, class *vmopv1.VirtualMachineClass) string {
	data, err := json.Marshal(class.Spec)
	g.Expect(err).ToNot(HaveOccurred())
	return string(data)
}

func TestFullClassConversionAcrossVersions(t *testing.T) {
	hub := upConvertClass(t, fullLegacyClass(t))

	for _, version := range olderClassVersions {
		t.Run(version.name, func(t *testing.T) {
			g := NewWithT(t)
			spoke := version.new()
			size := throughAPI(g, hub, spoke)
			t.Logf("annotations: %d bytes", size)
			// The API server limits the annotations of one object to 256 KiB.
			g.Expect(size).To(BeNumerically("<", 256*1024))

			got := &vmopv1.VirtualMachineClass{}
			g.Expect(spoke.ConvertTo(got)).To(Succeed())
			g.Expect(classSpecJSON(g, got)).To(MatchJSON(classSpecJSON(g, hub)))
		})
	}

	t.Run("every version in turn", func(t *testing.T) {
		g := NewWithT(t)
		got := hub.DeepCopy()
		for _, version := range olderClassVersions {
			spoke := version.new()
			throughAPI(g, got, spoke)
			got = &vmopv1.VirtualMachineClass{}
			g.Expect(spoke.ConvertTo(got)).To(Succeed(), version.name)
		}
		g.Expect(classSpecJSON(g, got)).To(MatchJSON(classSpecJSON(g, hub)))
	})
}

func TestFullClassConversionWithSeveralOlderEdits(t *testing.T) {
	g := NewWithT(t)
	hub := upConvertClass(t, fullLegacyClass(t))

	spoke := downConvertClass(t, hub)
	spoke.Spec.Hardware.Cpus = 8
	spoke.Spec.Hardware.Devices.VGPUDevices = []vmopv1a5.VGPUDevice{{ProfileName: "grid_new"}}
	spoke.Spec.ConfigSpec = json.RawMessage(strings.Replace(string(spoke.Spec.ConfigSpec),
		"example.key7\"", "example.renamed\"", 1))
	got := upConvertClass(t, spoke)

	// The edited settings follow the writer.
	g.Expect(got.Spec.CPU.Default).To(HaveValue(BeEquivalentTo(8)))
	g.Expect(got.Spec.Hardware.VGPUs.Default).To(HaveLen(1))
	g.Expect(got.Spec.Hardware.VGPUs.Count.Max).To(HaveValue(BeEquivalentTo(1)))
	g.Expect(*got.Spec.Hardware.VGPUs.Allowed).To(HaveLen(1))
	keys := map[string]bool{}
	for _, entry := range *got.Spec.Advanced.ExtraConfig.Allowed {
		keys[*entry.Key] = true
	}
	g.Expect(keys).To(HaveKey("example.renamed"))
	g.Expect(keys).ToNot(HaveKey("example.key7"))

	// The rest is what it was.
	g.Expect(got.Spec.Memory).To(Equal(hub.Spec.Memory))
	g.Expect(got.Spec.Hardware.DynamicDirectPathIODevices).To(Equal(hub.Spec.Hardware.DynamicDirectPathIODevices))
	g.Expect(got.Spec.Advanced.PNUMANodeAffinity).To(Equal(hub.Spec.Advanced.PNUMANodeAffinity))
	g.Expect(got.Spec.ReservedProfileName).To(Equal(hub.Spec.ReservedProfileName))
	g.Expect(got.Spec.ReservedSlots).To(Equal(hub.Spec.ReservedSlots)) //nolint:staticcheck // Older writers still set it.
}
