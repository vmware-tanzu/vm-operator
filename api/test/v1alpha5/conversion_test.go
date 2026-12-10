// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5_test

import (
	"encoding/json"
	"path"

	"github.com/vmware-tanzu/vm-operator/api/utilconversion"
	vmopv1a1 "github.com/vmware-tanzu/vm-operator/api/v1alpha1"
	vmopv1a2 "github.com/vmware-tanzu/vm-operator/api/v1alpha2"
	vmopv1a3 "github.com/vmware-tanzu/vm-operator/api/v1alpha3"
	vmopv1a4 "github.com/vmware-tanzu/vm-operator/api/v1alpha4"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/apitesting/fuzzer"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	runtimeserializer "k8s.io/apimachinery/pkg/runtime/serializer"
	"sigs.k8s.io/randfill"

	"github.com/vmware-tanzu/vm-operator/api/test/utilconversion/fuzztests"
	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

var _ = Describe("FuzzyConversion", Label("api", "fuzz"), func() {

	var (
		scheme *runtime.Scheme
		input  fuzztests.FuzzTestFuncInput
	)

	BeforeEach(func() {
		scheme = runtime.NewScheme()
		Expect(vmopv1a5.AddToScheme(scheme)).To(Succeed())
		Expect(vmopv1.AddToScheme(scheme)).To(Succeed())
	})

	AfterEach(func() {
		input = fuzztests.FuzzTestFuncInput{}
	})

	Context("VirtualMachine", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				Hub:    &vmopv1.VirtualMachine{},
				Spoke:  &vmopv1a5.VirtualMachine{},
				FuzzerFuncs: []fuzzer.FuzzerFuncs{
					overrideVirtualMachineFieldsFuncs,
				},
			}
		})
		Context("Spoke-Hub-Spoke", func() {
			It("should get fuzzy with it", func() {
				fuzztests.SpokeHubSpoke(input)
			})
		})
		Context("Hub-Spoke-Hub", func() {
			It("should get fuzzy with it", func() {
				fuzztests.HubSpokeHub(input)
			})
		})
	})

	Context("VirtualMachineClass", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				HubAfterMutation: func(h ctrlconversion.Hub) {
					if m := h.(metav1.Object); len(m.GetAnnotations()) == 0 {
						m.SetAnnotations(nil)
					}
				},
				SpokeAfterMutation: func(h ctrlconversion.Convertible) {
					if m := h.(metav1.Object); len(m.GetAnnotations()) == 0 {
						m.SetAnnotations(nil)
					}
				},
				Hub:         &vmopv1.VirtualMachineClass{},
				Spoke:       &vmopv1a5.VirtualMachineClass{},
				FuzzerFuncs: []fuzzer.FuzzerFuncs{fuzztests.ClassPolicyFuzzerFuncs, overrideVirtualMachineFieldsFuncs},
			}
		})
		Context("Spoke-Hub-Spoke", func() {
			It("should get fuzzy with it", func() {
				fuzztests.SpokeHubSpoke(input)
			})
		})
		Context("Hub-Spoke-Hub", func() {
			It("should get fuzzy with it", func() {
				fuzztests.HubSpokeHub(input)
			})
		})
	})

	Context("VirtualMachineGroup", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				Hub:    &vmopv1.VirtualMachineGroup{},
				Spoke:  &vmopv1a5.VirtualMachineGroup{},
			}
		})
		Context("Spoke-Hub-Spoke", func() {
			It("should get fuzzy with it", func() {
				fuzztests.SpokeHubSpoke(input)
			})
		})
		Context("Hub-Spoke-Hub", func() {
			It("should get fuzzy with it", func() {
				fuzztests.HubSpokeHub(input)
			})
		})
	})

	Context("VirtualMachineImage", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				Hub:    &vmopv1.VirtualMachineImage{},
				Spoke:  &vmopv1a5.VirtualMachineImage{},
			}
		})
		Context("Spoke-Hub-Spoke", func() {
			It("should get fuzzy with it", func() {
				fuzztests.SpokeHubSpoke(input)
			})
		})
		Context("Hub-Spoke-Hub", func() {
			It("should get fuzzy with it", func() {
				fuzztests.HubSpokeHub(input)
			})
		})
	})

	Context("ClusterVirtualMachineImage", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				Hub:    &vmopv1.ClusterVirtualMachineImage{},
				Spoke:  &vmopv1a5.ClusterVirtualMachineImage{},
			}
		})
		Context("Spoke-Hub-Spoke", func() {
			It("should get fuzzy with it", func() {
				fuzztests.SpokeHubSpoke(input)
			})
		})
		Context("Hub-Spoke-Hub", func() {
			It("should get fuzzy with it", func() {
				fuzztests.HubSpokeHub(input)
			})
		})
	})

	Context("VirtualMachineImageCache", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				Hub:    &vmopv1.VirtualMachineImageCache{},
				Spoke:  &vmopv1a5.VirtualMachineImageCache{},
			}
		})
		Context("Spoke-Hub-Spoke", func() {
			It("should get fuzzy with it", func() {
				fuzztests.SpokeHubSpoke(input)
			})
		})
		Context("Hub-Spoke-Hub", func() {
			It("should get fuzzy with it", func() {
				fuzztests.HubSpokeHub(input)
			})
		})
	})

	Context("VirtualMachinePublishRequest", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				Hub:    &vmopv1.VirtualMachinePublishRequest{},
				Spoke:  &vmopv1a5.VirtualMachinePublishRequest{},
			}
		})
		Context("Spoke-Hub-Spoke", func() {
			It("should get fuzzy with it", func() {
				fuzztests.SpokeHubSpoke(input)
			})
		})
		Context("Hub-Spoke-Hub", func() {
			It("should get fuzzy with it", func() {
				fuzztests.HubSpokeHub(input)
			})
		})
	})

	Context("VirtualMachineService", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				Hub:    &vmopv1.VirtualMachineService{},
				Spoke:  &vmopv1a5.VirtualMachineService{},
			}
		})
		Context("Spoke-Hub-Spoke", func() {
			It("should get fuzzy with it", func() {
				fuzztests.SpokeHubSpoke(input)
			})
		})
		Context("Hub-Spoke-Hub", func() {
			It("should get fuzzy with it", func() {
				fuzztests.HubSpokeHub(input)
			})
		})
	})

	Context("VirtualMachineSetResourcePolicy", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				Hub:    &vmopv1.VirtualMachineSetResourcePolicy{},
				Spoke:  &vmopv1a5.VirtualMachineSetResourcePolicy{},
			}
		})
		Context("Spoke-Hub-Spoke", func() {
			It("should get fuzzy with it", func() {
				fuzztests.SpokeHubSpoke(input)
			})
		})
		Context("Hub-Spoke-Hub", func() {
			It("should get fuzzy with it", func() {
				fuzztests.HubSpokeHub(input)
			})
		})
	})

	Context("VirtualMachineWebConsoleRequest", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				Hub:    &vmopv1.VirtualMachineWebConsoleRequest{},
				Spoke:  &vmopv1a5.VirtualMachineWebConsoleRequest{},
			}
		})
		Context("Spoke-Hub-Spoke", func() {
			It("should get fuzzy with it", func() {
				fuzztests.SpokeHubSpoke(input)
			})
		})
		Context("Hub-Spoke-Hub", func() {
			It("should get fuzzy with it", func() {
				fuzztests.HubSpokeHub(input)
			})
		})
	})
})

var _ = Describe("Client-side conversion", func() {
	It("should convert VirtualMachine from current API version to latest API version", func() {
		scheme := runtime.NewScheme()
		Expect(vmopv1a5.AddToScheme(scheme)).To(Succeed())
		Expect(vmopv1.AddToScheme(scheme)).To(Succeed())
		vm1 := &vmopv1a5.VirtualMachine{}
		vm2 := &vmopv1.VirtualMachine{}
		Expect(scheme.Convert(vm1, vm2, nil)).To(Succeed())
	})
})

func overrideVirtualMachineFieldsFuncs(codecs runtimeserializer.CodecFactory) []interface{} {
	return []interface{}{
		func(msg *json.RawMessage, c randfill.Continue) {
			*msg = []byte(`{"foo":"bar"}`)
		},
	}
}

var _ = Describe("VMClass schema migration", Label("api"), func() {
	for _, version := range []struct {
		name     string
		newSpoke func() ctrlconversion.Convertible
	}{
		{"v1alpha1", func() ctrlconversion.Convertible { return &vmopv1a1.VirtualMachineClass{} }},
		{"v1alpha2", func() ctrlconversion.Convertible { return &vmopv1a2.VirtualMachineClass{} }},
		{"v1alpha3", func() ctrlconversion.Convertible { return &vmopv1a3.VirtualMachineClass{} }},
		{"v1alpha4", func() ctrlconversion.Convertible { return &vmopv1a4.VirtualMachineClass{} }},
		{"v1alpha5", func() ctrlconversion.Convertible { return &vmopv1a5.VirtualMachineClass{} }},
	} {
		Context(version.name, func() {
			It("moves legacy scalars without changing units, devices, storage or reservation slots", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{
					"metadata":{"name":"legacy","namespace":"tenant"},
					"spec":{
						"hardware":{"cpus":4,"memory":"4Gi","devices":{
							"vgpuDevices":[{"profileName":"gpu-a"}],
							"dynamicDirectPathIODevices":[{"vendorID":1,"deviceID":2,"customLabel":"a"},{"vendorID":1,"deviceID":2,"customLabel":"b"}]},
							"instanceStorage":{"storageClass":"local","volumes":[{"size":"16Gi"}]}},
						"policies":{"resources":{"requests":{"cpu":"2","memory":"1Gi"},"limits":{"cpu":"4","memory":"8Gi"}}},
						"configSpec":{"_typeName":"VirtualMachineConfigSpec","annotation":"keep"},
						"reservedProfileID":"profile-a","reservedSlots":0
					}}`), spoke)).To(Succeed())
				before := spoke.DeepCopyObject()
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.CPU.Default.String()).To(Equal("4"))
				Expect(hub.Spec.CPU.Min.Cmp(*hub.Spec.CPU.Default)).To(BeZero())
				Expect(hub.Spec.CPU.Max.Cmp(*hub.Spec.CPU.Default)).To(BeZero())
				Expect(hub.Spec.Memory.Default.String()).To(Equal("4Gi"))
				Expect(hub.Spec.Resources.Requests.CPU.Default.String()).To(Equal("2"))
				Expect(hub.Spec.Resources.Requests.Memory.Default.String()).To(Equal("1Gi"))
				Expect(hub.Spec.Resources.Limits.CPU.Default.String()).To(Equal("4"))
				Expect(hub.Spec.Resources.Limits.Memory.Default.String()).To(Equal("8Gi"))
				Expect(*hub.Spec.ReservedProfileName.Default).To(Equal("profile-a"))
				Expect(*hub.Spec.ReservedProfileName.Allowed).To(Equal([]string{"profile-a"}))
				Expect(*hub.Spec.ReservedProfileName.Required).To(BeTrue())
				Expect(hub.Spec.ReservedSlots).To(BeZero()) //nolint:staticcheck // Deprecated field must round trip.
				Expect(hub.Spec.Hardware.VGPUs).To(Equal(&vmopv1.VGPUDeviceListPolicy{
					Count:   fixedCount(1),
					Default: []vmopv1.VGPUDevice{{Name: "vgpu-0", ProfileName: "gpu-a"}},
					Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpuEntry("gpu-a", 1)},
				}))
				Expect(hub.Spec.Hardware.DynamicDirectPathIODevices).To(Equal(&vmopv1.DynamicDirectPathIODeviceListPolicy{
					Count: fixedCount(2),
					Default: []vmopv1.DynamicDirectPathIODevice{
						{Name: "ddpio-0", VendorID: 1, DeviceID: 2, CustomLabel: "a"},
						{Name: "ddpio-1", VendorID: 1, DeviceID: 2, CustomLabel: "b"},
					},
					Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{ddpioEntry(1, 2, 2)},
				}))
				Expect(hub.Spec.Hardware.InstanceStorage.StorageClass).To(Equal("local"))
				Expect(hub.Spec.Hardware.InstanceStorage.Volumes[0].Size.String()).To(Equal("16Gi"))
				Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep"}`))
				Expect(apiequality.Semantic.DeepEqual(spoke, before)).To(BeTrue())
			})

			legacyLimits := func(spoke runtime.Object) map[string]any {
				data, err := json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				var obj map[string]any
				Expect(json.Unmarshal(data, &obj)).To(Succeed())
				limits, _, err := unstructured.NestedMap(obj, "spec", "policies", "resources", "limits")
				Expect(err).NotTo(HaveOccurred())
				return limits
			}

			It("converts a legacy -1 limit to an unlimited limit and reads it back as -1", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{
					"metadata":{"name":"legacy","namespace":"tenant"},
					"spec":{
						"hardware":{"cpus":4,"memory":"4Gi"},
						"policies":{"resources":{"requests":{"cpu":"-1","memory":"1Gi"},"limits":{"cpu":"-1","memory":"-1"}}}
					}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				// A limit without a default is unlimited.
				Expect(hub.Spec.Resources.Limits.CPU).To(Equal(&vmopv1.ResourceQuantityRange{}))
				Expect(hub.Spec.Resources.Limits.Memory).To(Equal(&vmopv1.ResourceQuantityRange{}))
				Expect(vmopv1.ClassResourceNonZeroDefault(hub.Spec.Resources.Limits.CPU)).To(BeNil())
				// Only limits treat -1 as unlimited; a -1 request is kept,
				// and the v1alpha6 schema rejects it.
				Expect(hub.Spec.Resources.Requests.CPU.Default.String()).To(Equal("-1"))
				Expect(hub.Spec.Resources.Requests.Memory.Default.String()).To(Equal("1Gi"))

				down := version.newSpoke()
				Expect(down.ConvertFrom(&hub)).To(Succeed())
				Expect(legacyLimits(down)).To(Equal(map[string]any{"cpu": "-1", "memory": "-1"}))
			})

			It("reads a legacy zero limit back as zero", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{
					"metadata":{"name":"legacy","namespace":"tenant"},
					"spec":{
						"hardware":{"cpus":4,"memory":"4Gi"},
						"policies":{"resources":{"limits":{"cpu":"0","memory":"0"}}}
					}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.Resources.Limits.CPU).To(BeNil())
				Expect(hub.Spec.Resources.Limits.Memory).To(BeNil())

				down := version.newSpoke()
				Expect(down.ConvertFrom(&hub)).To(Succeed())
				Expect(legacyLimits(down)).To(Equal(map[string]any{"cpu": "0", "memory": "0"}))
			})

			It("reads a limit set after a legacy -1 limit back as the new limit", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{
					"metadata":{"name":"legacy","namespace":"tenant"},
					"spec":{
						"hardware":{"cpus":4,"memory":"4Gi"},
						"policies":{"resources":{"limits":{"cpu":"-1","memory":"-1"}}}
					}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				hub.Spec.Resources.Limits.CPU = vmopv1.FixedClassResource(resource.MustParse("2"))

				down := version.newSpoke()
				Expect(down.ConvertFrom(&hub)).To(Succeed())
				Expect(legacyLimits(down)).To(Equal(map[string]any{"cpu": "2", "memory": "-1"}))
			})

			It("keeps size ranges through an older-client write that changes another field", func() {
				hub := classWithPolicies()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				data, err := json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				var obj map[string]any
				Expect(json.Unmarshal(data, &obj)).To(Succeed())
				Expect(unstructured.SetNestedField(obj, "edited", "spec", "description")).To(Succeed())
				data, err = json.Marshal(obj)
				Expect(err).NotTo(HaveOccurred())
				edited := version.newSpoke()
				Expect(json.Unmarshal(data, edited)).To(Succeed())

				var restored vmopv1.VirtualMachineClass
				Expect(edited.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Description).To(Equal("edited"))
				Expect(restored.Spec.CPU).To(Equal(hub.Spec.CPU))
				Expect(restored.Spec.Memory).To(Equal(hub.Spec.Memory))
			})

			It("preserves policies through an unchanged older-client write", func() {
				hub := classWithPolicies()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				before := spoke.DeepCopyObject()
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec).To(Equal(hub.Spec))
				Expect(restored.Annotations).NotTo(HaveKey(utilconversion.AnnotationKey))
				Expect(apiequality.Semantic.DeepEqual(spoke, before)).To(BeTrue())
				Expect(hub.Annotations).NotTo(HaveKey(utilconversion.AnnotationKey))
			})

			It("stores only the resources and device policies in the conversion annotation", func() {
				hub := classWithPolicies()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var data map[string]map[string]json.RawMessage
				Expect(json.Unmarshal([]byte(spoke.(metav1.Object).GetAnnotations()[utilconversion.AnnotationKey]), &data)).To(Succeed())
				Expect(data).To(HaveKey("spec"))
				Expect(data["spec"]).To(HaveKey("resources"))
				Expect(data["spec"]).To(HaveKey("hardware"))
				Expect(data["spec"]).NotTo(HaveKey("reservedProfileID"))
				var hardware map[string]json.RawMessage
				Expect(json.Unmarshal(data["spec"]["hardware"], &hardware)).To(Succeed())
				Expect(hardware).To(HaveKey("vGPUs"))
				Expect(hardware).To(HaveKey("dynamicDirectPathIODevices"))
				Expect(hardware["instanceStorage"]).To(MatchJSON(`{}`))
			})

			It("copies metadata before preserving class policies", func() {
				hub := classWithPolicies()
				hub.Annotations = map[string]string{"user": "keep"}
				hub.Labels = map[string]string{"user": "keep"}
				before := hub.DeepCopy()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(hub).To(Equal(before))
				spoke.(metav1.Object).GetLabels()["user"] = "changed"
				spoke.(metav1.Object).GetAnnotations()["user"] = "changed"
				Expect(hub).To(Equal(before))
			})

			It("honors older-writer edits without discarding other policies", func() {
				hub := classWithPolicies()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"cpus":8},"reservedProfileID":"profile-b","reservedSlots":0}}`), spoke)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.CPU.Default.String()).To(Equal("8"))
				Expect(restored.Spec.CPU.Min.String()).To(Equal("8"))
				Expect(restored.Spec.CPU.Max.String()).To(Equal("8"))
				Expect(restored.Spec.Memory).To(Equal(hub.Spec.Memory))
				Expect(restored.Spec.Hardware.VGPUs).To(Equal(hub.Spec.Hardware.VGPUs))
				Expect(restored.Spec.Hardware.DynamicDirectPathIODevices).To(Equal(hub.Spec.Hardware.DynamicDirectPathIODevices))
				Expect(*restored.Spec.ReservedProfileName.Default).To(Equal("profile-b"))
				Expect(*restored.Spec.ReservedProfileName.Allowed).To(Equal([]string{"profile-b"}))
				Expect(*restored.Spec.ReservedProfileName.Required).To(BeTrue())
				Expect(restored.Spec.ReservedSlots).To(BeZero()) //nolint:staticcheck // Deprecated field must round trip.
			})

			It("leaves the vGPU type unset from a legacy list and restores it on the way back", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{
					"metadata":{"name":"legacy","namespace":"tenant"},
					"spec":{"hardware":{"cpus":4,"memory":"4Gi","devices":{
						"vgpuDevices":[{"profileName":"gpu-a"}]}}}}`), spoke)).To(Succeed())
				var legacy vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&legacy)).To(Succeed())
				Expect(legacy.Spec.Hardware.VGPUs.Default[0].Type).To(BeEmpty())

				hub := classWithPolicies()
				hub.Spec.Hardware.VGPUs.Default[0].Type = vmopv1.VirtualMachineVGPUTypeNVIDIA
				down := version.newSpoke()
				Expect(down.ConvertFrom(hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(down.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Hardware.VGPUs.Default[0].Type).To(Equal(vmopv1.VirtualMachineVGPUTypeNVIDIA))
			})

			It("names legacy devices by position and keeps same-identity devices as separate items", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{
					"metadata":{"name":"legacy","namespace":"tenant"},
					"spec":{"hardware":{"cpus":4,"memory":"4Gi","devices":{
						"vgpuDevices":[{"profileName":"gpu-a"},{"profileName":"gpu-b"}],
						"dynamicDirectPathIODevices":[
							{"vendorID":1,"deviceID":2,"customLabel":"same"},
							{"vendorID":1,"deviceID":2,"customLabel":"same"},
							{"vendorID":1,"deviceID":2}]}}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.Hardware.VGPUs).To(Equal(&vmopv1.VGPUDeviceListPolicy{
					Count: fixedCount(2),
					Default: []vmopv1.VGPUDevice{
						{Name: "vgpu-0", ProfileName: "gpu-a"},
						{Name: "vgpu-1", ProfileName: "gpu-b"},
					},
					Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpuEntry("gpu-a", 1), vgpuEntry("gpu-b", 1)},
				}))
				// Devices that differ only by label share one entry, because the
				// label is not a key and the first matching entry applies.
				Expect(hub.Spec.Hardware.DynamicDirectPathIODevices).To(Equal(&vmopv1.DynamicDirectPathIODeviceListPolicy{
					Count: fixedCount(3),
					Default: []vmopv1.DynamicDirectPathIODevice{
						{Name: "ddpio-0", VendorID: 1, DeviceID: 2, CustomLabel: "same"},
						{Name: "ddpio-1", VendorID: 1, DeviceID: 2, CustomLabel: "same"},
						{Name: "ddpio-2", VendorID: 1, DeviceID: 2},
					},
					Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{ddpioEntry(1, 2, 3)},
				}))

				By("converting the same legacy list again yields the same names")
				var again vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&again)).To(Succeed())
				Expect(again.Spec.Hardware).To(Equal(hub.Spec.Hardware))

				By("projecting the defaults back unchanged")
				down := version.newSpoke()
				Expect(down.ConvertFrom(&hub)).To(Succeed())
				data, err := json.Marshal(down)
				Expect(err).NotTo(HaveOccurred())
				var obj map[string]any
				Expect(json.Unmarshal(data, &obj)).To(Succeed())
				devices, _, err := unstructured.NestedMap(obj, "spec", "hardware", "devices")
				Expect(err).NotTo(HaveOccurred())
				Expect(devices).To(Equal(map[string]any{
					"vgpuDevices": []any{
						map[string]any{"profileName": "gpu-a"},
						map[string]any{"profileName": "gpu-b"},
					},
					"dynamicDirectPathIODevices": []any{
						map[string]any{"vendorID": float64(1), "deviceID": float64(2), "customLabel": "same"},
						map[string]any{"vendorID": float64(1), "deviceID": float64(2), "customLabel": "same"},
						map[string]any{"vendorID": float64(1), "deviceID": float64(2)},
					},
				}))
			})

			It("keeps two vGPUs of one profile through an older wire round trip", func() {
				hub := classWithPolicies()
				hub.Spec.Hardware.VGPUs.Default = []vmopv1.VGPUDevice{
					{Name: "gpu0", ProfileName: "same"},
					{Name: "gpu1", ProfileName: "same"},
				}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				data, err := json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				wire := version.newSpoke()
				Expect(json.Unmarshal(data, wire)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(wire.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Hardware.VGPUs).To(Equal(hub.Spec.Hardware.VGPUs))
			})

			// An empty policy would list the field with no bounds, opening it
			// in a class whose unlisted-field policy closes unlisted fields, so
			// an empty legacy list converts to no policy, like an unset one.
			It("converts an empty legacy device list to no policy", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{
					"metadata":{"name":"legacy","namespace":"tenant"},
					"spec":{"hardware":{"cpus":4,"memory":"4Gi","devices":{"vgpuDevices":[]}}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.Hardware.VGPUs).To(BeNil())
				Expect(hub.Spec.Hardware.DynamicDirectPathIODevices).To(BeNil())
			})

			It("restores names and constraints through an older write that leaves the devices alone", func() {
				hub := classWithPolicies()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(json.Unmarshal([]byte(`{"spec":{"description":"edited"}}`), spoke)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Description).To(Equal("edited"))
				Expect(restored.Spec.Hardware.VGPUs).To(Equal(hub.Spec.Hardware.VGPUs))
				Expect(restored.Spec.Hardware.DynamicDirectPathIODevices).To(Equal(hub.Spec.Hardware.DynamicDirectPathIODevices))
			})

			It("replaces only the defaults an older writer changed", func() {
				hub := classWithPolicies()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"devices":{"vgpuDevices":[{"profileName":"gpu-z"},{"profileName":"gpu-y"}]}}}}`), spoke)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())

				By("using the writer's devices as the default, with generated names")
				Expect(restored.Spec.Hardware.VGPUs.Default).To(Equal([]vmopv1.VGPUDevice{
					{Name: "vgpu-0", ProfileName: "gpu-z"},
					{Name: "vgpu-1", ProfileName: "gpu-y"},
				}))

				By("restoring what the older API cannot express")
				Expect(restored.Spec.Hardware.VGPUs.Count).To(Equal(hub.Spec.Hardware.VGPUs.Count))
				Expect(restored.Spec.Hardware.VGPUs.Allowed).To(Equal(hub.Spec.Hardware.VGPUs.Allowed))
				Expect(restored.Spec.Hardware.VGPUs.Denied).To(Equal(hub.Spec.Hardware.VGPUs.Denied))

				By("restoring the other device policy as it was")
				Expect(restored.Spec.Hardware.DynamicDirectPathIODevices).To(Equal(hub.Spec.Hardware.DynamicDirectPathIODevices))
			})

			It("keeps the names of devices an older writer leaves in the default", func() {
				hub := classWithPolicies()
				hub.Spec.Hardware.VGPUs.Default = []vmopv1.VGPUDevice{{Name: "vgpu-1", ProfileName: "x"}}
				hub.Spec.Hardware.VGPUs.Count = nil
				hub.Spec.Hardware.DynamicDirectPathIODevices.Default = []vmopv1.DynamicDirectPathIODevice{
					{Name: "first", VendorID: 1, DeviceID: 2, CustomLabel: "x"},
					{Name: "second", VendorID: 1, DeviceID: 2, CustomLabel: "x"},
					{Name: "third", VendorID: 1, DeviceID: 2, CustomLabel: "y"},
				}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"devices":{
					"vgpuDevices":[{"profileName":"x"},{"profileName":"a"},{"profileName":"x"}],
					"dynamicDirectPathIODevices":[
						{"vendorID":1,"deviceID":2,"customLabel":"y"},
						{"vendorID":1,"deviceID":2,"customLabel":"x"},
						{"vendorID":1,"deviceID":2,"customLabel":"z"},
						{"vendorID":1,"deviceID":2,"customLabel":"x"},
						{"vendorID":1,"deviceID":2,"customLabel":"x"}]}}}}`), spoke)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())

				By("matching each preserved device at most once, in order")
				Expect(restored.Spec.Hardware.VGPUs.Default).To(Equal([]vmopv1.VGPUDevice{
					{Name: "vgpu-1", ProfileName: "x"},
					{Name: "vgpu-0", ProfileName: "a"},
					{Name: "vgpu-2", ProfileName: "x"},
				}))
				Expect(restored.Spec.Hardware.DynamicDirectPathIODevices.Default).To(Equal([]vmopv1.DynamicDirectPathIODevice{
					{Name: "third", VendorID: 1, DeviceID: 2, CustomLabel: "y"},
					{Name: "first", VendorID: 1, DeviceID: 2, CustomLabel: "x"},
					{Name: "ddpio-2", VendorID: 1, DeviceID: 2, CustomLabel: "z"},
					{Name: "second", VendorID: 1, DeviceID: 2, CustomLabel: "x"},
					{Name: "ddpio-4", VendorID: 1, DeviceID: 2, CustomLabel: "x"},
				}))
			})

			It("keeps the name of a DirectPath I/O device whose label an older writer changes", func() {
				hub := classWithPolicies()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"devices":{"dynamicDirectPathIODevices":[
					{"vendorID":1,"deviceID":2,"customLabel":"x"},
					{"vendorID":1,"deviceID":2,"customLabel":"renamed"}]}}}}`), spoke)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				// The first device matches fully; the second matches the first
				// preserved device left over by vendor and device ID.
				Expect(restored.Spec.Hardware.DynamicDirectPathIODevices.Default).To(Equal([]vmopv1.DynamicDirectPathIODevice{
					{Name: "nic0", VendorID: 1, DeviceID: 2, CustomLabel: "x"},
					{Name: "nic1", VendorID: 1, DeviceID: 2, CustomLabel: "renamed"},
				}))
			})

			It("drops a preserved count that an older writer's default doesn't satisfy and keeps the rest", func() {
				// The older API can't see the count, so the write is accepted
				// and the writer's list wins. The class webhook would otherwise
				// reject this class, and every later write of it.
				for _, devices := range []string{
					`[{"profileName":"a"},{"profileName":"b"},{"profileName":"c"},{"profileName":"d"},{"profileName":"e"}]`,
					`[]`,
				} {
					hub := classWithPolicies()
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub)).To(Succeed())
					Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"devices":{"vgpuDevices":`+devices+`}}}}`), spoke)).To(Succeed())
					var restored vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&restored)).To(Succeed())
					Expect(restored.Spec.Hardware.VGPUs.Count).To(BeNil(), devices)
					Expect(restored.Spec.Hardware.VGPUs.Allowed).To(Equal(hub.Spec.Hardware.VGPUs.Allowed), devices)
					Expect(restored.Spec.Hardware.VGPUs.Denied).To(Equal(hub.Spec.Hardware.VGPUs.Denied), devices)
				}
			})

			It("keeps the preserved count when an older writer's default satisfies it", func() {
				hub := classWithPolicies()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"devices":{"vgpuDevices":[{"profileName":"a"},{"profileName":"b"}]}}}}`), spoke)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Hardware.VGPUs.Count).To(Equal(hub.Spec.Hardware.VGPUs.Count))
			})

			It("does not change the devices it converts", func() {
				in := []vmopv1.VGPUDevice{{ProfileName: "a"}}
				policy := vmopv1.ClassVGPUPolicy(in)
				Expect(in[0].Name).To(BeEmpty())
				policy.Default[0].ProfileName = "changed"
				Expect(in[0].ProfileName).To(Equal("a"))
				ddpio := []vmopv1.DynamicDirectPathIODevice{{VendorID: 1}}
				_ = vmopv1.ClassDynamicDirectPathIOPolicy(ddpio)
				Expect(ddpio[0].Name).To(BeEmpty())
			})

			It("clears the defaults but keeps the constraints when an older writer removes the devices", func() {
				hub := classWithPolicies()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"devices":{"vgpuDevices":[],"dynamicDirectPathIODevices":[]}}}}`), spoke)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Hardware.VGPUs.Default).To(BeEmpty())
				Expect(restored.Spec.Hardware.VGPUs.Allowed).To(Equal(hub.Spec.Hardware.VGPUs.Allowed))
				Expect(restored.Spec.Hardware.DynamicDirectPathIODevices.Default).To(BeEmpty())
				Expect(restored.Spec.Hardware.DynamicDirectPathIODevices.Allowed).To(Equal(hub.Spec.Hardware.DynamicDirectPathIODevices.Allowed))
			})

			It("adds default devices an older writer introduces to a class without a device policy", func() {
				hub := classWithPolicies()
				hub.Spec.Hardware.VGPUs = nil
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"devices":{"vgpuDevices":[{"profileName":"gpu-new"}]}}}}`), spoke)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Hardware.VGPUs).To(Equal(&vmopv1.VGPUDeviceListPolicy{
					Count:   fixedCount(1),
					Default: []vmopv1.VGPUDevice{{Name: "vgpu-0", ProfileName: "gpu-new"}},
					Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpuEntry("gpu-new", 1)},
				}))
			})

			Context("fixed policies of a converted class", func() {
				convert := func(raw string) *vmopv1.VirtualMachineClass {
					spoke := version.newSpoke()
					ExpectWithOffset(1, json.Unmarshal([]byte(`{
						"metadata":{"name":"legacy","namespace":"tenant"},
						"spec":{"hardware":{"cpus":4,"memory":"4Gi","devices":`+raw+`}}}`), spoke)).To(Succeed())
					hub := &vmopv1.VirtualMachineClass{}
					ExpectWithOffset(1, spoke.ConvertTo(hub)).To(Succeed())
					return hub
				}

				// A class with no devices has no device policy at all.
				It("gives a class without devices no device policy", func() {
					hub := convert(`{}`)
					Expect(hub.Spec.Hardware.VGPUs).To(BeNil())
					Expect(hub.Spec.Hardware.DynamicDirectPathIODevices).To(BeNil())
				})

				It("fixes several vGPUs of different and equal profiles", func() {
					hub := convert(`{"vgpuDevices":[{"profileName":"a"},{"profileName":"b"},{"profileName":"a"}]}`)
					Expect(hub.Spec.Hardware.VGPUs.Count).To(Equal(fixedCount(3)))
					Expect(*hub.Spec.Hardware.VGPUs.Allowed).To(Equal([]vmopv1.VGPUDeviceAllowed{
						vgpuEntry("a", 2), vgpuEntry("b", 1),
					}))
				})

				It("matches a profile name with pattern characters exactly", func() {
					name := `gpu-*[1]?\x`
					hub := &vmopv1.VirtualMachineClass{}
					spoke := version.newSpoke()
					Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"cpus":4,"memory":"4Gi","devices":{"vgpuDevices":[{"profileName":"gpu-*[1]?\\x"}]}}}}`), spoke)).To(Succeed())
					Expect(spoke.ConvertTo(hub)).To(Succeed())
					Expect(hub.Spec.Hardware.VGPUs.Default[0].ProfileName).To(Equal(name))
					entry := (*hub.Spec.Hardware.VGPUs.Allowed)[0]
					matched, err := path.Match(*entry.ProfileName, name)
					Expect(err).ToNot(HaveOccurred())
					Expect(matched).To(BeTrue())
					matched, err = path.Match(*entry.ProfileName, `gpu-a[1]?\x`)
					Expect(err).ToNot(HaveOccurred())
					Expect(matched).To(BeFalse())
				})

				It("fixes a mix of vGPU and DirectPath I/O devices independently", func() {
					hub := convert(`{
						"vgpuDevices":[{"profileName":"a"}],
						"dynamicDirectPathIODevices":[{"vendorID":1,"deviceID":2},{"vendorID":3,"deviceID":4}]}`)
					Expect(hub.Spec.Hardware.VGPUs.Count).To(Equal(fixedCount(1)))
					Expect(hub.Spec.Hardware.DynamicDirectPathIODevices.Count).To(Equal(fixedCount(2)))
					Expect(*hub.Spec.Hardware.DynamicDirectPathIODevices.Allowed).To(Equal(
						[]vmopv1.DynamicDirectPathIODeviceAllowed{ddpioEntry(1, 2, 1), ddpioEntry(3, 4, 1)}))
				})

				It("is stable through a round trip and a repeated conversion", func() {
					raw := `{
						"vgpuDevices":[{"profileName":"a"},{"profileName":"b"}],
						"dynamicDirectPathIODevices":[{"vendorID":1,"deviceID":2,"customLabel":"x"}]}`
					hub := convert(raw)
					Expect(convert(raw).Spec.Hardware).To(Equal(hub.Spec.Hardware))
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub)).To(Succeed())
					var restored vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&restored)).To(Succeed())
					Expect(restored.Spec.Hardware).To(Equal(hub.Spec.Hardware))
					again := version.newSpoke()
					Expect(again.ConvertFrom(&restored)).To(Succeed())
					Expect(apiequality.Semantic.DeepEqual(again, spoke)).To(BeTrue())
				})

				It("keeps the fixed policy when an older writer leaves the devices alone", func() {
					hub := convert(`{"vgpuDevices":[{"profileName":"a"},{"profileName":"b"}]}`)
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub)).To(Succeed())
					Expect(json.Unmarshal([]byte(`{"spec":{"description":"edited"}}`), spoke)).To(Succeed())
					var restored vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&restored)).To(Succeed())
					Expect(restored.Spec.Hardware).To(Equal(hub.Spec.Hardware))
				})

				It("re-fixes the policy to the list an older writer changes", func() {
					hub := convert(`{
						"vgpuDevices":[{"profileName":"a"},{"profileName":"b"}],
						"dynamicDirectPathIODevices":[{"vendorID":1,"deviceID":2}]}`)
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub)).To(Succeed())
					Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"devices":{
						"vgpuDevices":[{"profileName":"b"},{"profileName":"c"},{"profileName":"c"}],
						"dynamicDirectPathIODevices":[{"vendorID":1,"deviceID":2},{"vendorID":5,"deviceID":6}]}}}}`), spoke)).To(Succeed())
					var restored vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&restored)).To(Succeed())
					Expect(restored.Spec.Hardware.VGPUs).To(Equal(&vmopv1.VGPUDeviceListPolicy{
						Count: fixedCount(3),
						Default: []vmopv1.VGPUDevice{
							{Name: "vgpu-1", ProfileName: "b"},
							{Name: "vgpu-0", ProfileName: "c"},
							{Name: "vgpu-2", ProfileName: "c"},
						},
						Allowed: &[]vmopv1.VGPUDeviceAllowed{vgpuEntry("b", 1), vgpuEntry("c", 2)},
					}))
					Expect(restored.Spec.Hardware.DynamicDirectPathIODevices).To(Equal(&vmopv1.DynamicDirectPathIODeviceListPolicy{
						Count: fixedCount(2),
						Default: []vmopv1.DynamicDirectPathIODevice{
							{Name: "ddpio-0", VendorID: 1, DeviceID: 2},
							{Name: "ddpio-1", VendorID: 5, DeviceID: 6},
						},
						Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{ddpioEntry(1, 2, 1), ddpioEntry(5, 6, 1)},
					}))
				})

				It("removes the policy when an older writer clears the devices", func() {
					hub := convert(`{
						"vgpuDevices":[{"profileName":"a"}],
						"dynamicDirectPathIODevices":[{"vendorID":1,"deviceID":2}]}`)
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub)).To(Succeed())
					Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"devices":{"vgpuDevices":[],"dynamicDirectPathIODevices":null}}}}`), spoke)).To(Succeed())
					var restored vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&restored)).To(Succeed())
					Expect(restored.Spec.Hardware.VGPUs).To(BeNil())
					Expect(restored.Spec.Hardware.DynamicDirectPathIODevices).To(BeNil())
				})

				It("does not re-fix a policy someone customized through v1alpha6", func() {
					hub := convert(`{"vgpuDevices":[{"profileName":"a"}]}`)
					hub.Spec.Hardware.VGPUs.Count = &vmopv1.CountRange{Min: ptrTo[int32](1), Max: ptrTo[int32](4)}
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub)).To(Succeed())
					Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"devices":{"vgpuDevices":[{"profileName":"a"},{"profileName":"b"}]}}}}`), spoke)).To(Succeed())
					var restored vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&restored)).To(Succeed())
					Expect(restored.Spec.Hardware.VGPUs.Count).To(Equal(hub.Spec.Hardware.VGPUs.Count))
					Expect(restored.Spec.Hardware.VGPUs.Allowed).To(Equal(hub.Spec.Hardware.VGPUs.Allowed))
				})
			})

			It("keeps a device policy without defaults through an older write", func() {
				hub := classWithPolicies()
				hub.Spec.Hardware.VGPUs.Default = nil
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Hardware.VGPUs).To(Equal(hub.Spec.Hardware.VGPUs))
			})

			It("converts zero or empty legacy requests and limits to unset ranges and back", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{
					"metadata":{"name":"legacy","namespace":"tenant"},
					"spec":{
						"hardware":{"cpus":4,"memory":"4Gi"},
						"policies":{"resources":{"requests":{"cpu":"0","memory":"1Gi"},"limits":{"cpu":"2"}}}
					}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.Resources.Requests.CPU).To(BeNil())
				Expect(hub.Spec.Resources.Requests.Memory.Default.String()).To(Equal("1Gi"))
				Expect(hub.Spec.Resources.Limits.CPU.Default.String()).To(Equal("2"))
				Expect(hub.Spec.Resources.Limits.Memory).To(BeNil())
				Expect(hub.Spec.CPU).NotTo(BeNil())

				down := version.newSpoke()
				Expect(down.ConvertFrom(&hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(down.ConvertTo(&restored)).To(Succeed())
				Expect(apiequality.Semantic.DeepEqual(restored.Spec.Resources, hub.Spec.Resources)).To(BeTrue())
			})

			It("projects unset requests and limits to zero legacy values", func() {
				hub := &vmopv1.VirtualMachineClass{Spec: vmopv1.VirtualMachineClassSpec{
					CPU:    vmopv1.FixedClassResource(resource.MustParse("2")),
					Memory: vmopv1.FixedClassResource(resource.MustParse("2Gi")),
				}}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Resources.Requests).To(Equal(vmopv1.VirtualMachineClassResourceSpec{}))
				Expect(restored.Spec.Resources.Limits).To(Equal(vmopv1.VirtualMachineClassResourceSpec{}))
			})

			DescribeTable("preserves profile selection states through older clients",
				func(policy *vmopv1.EnumPolicy) {
					hub := classWithPolicies()
					hub.Spec.ReservedProfileName = policy
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub)).To(Succeed())
					var restored vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&restored)).To(Succeed())
					Expect(restored.Spec).To(Equal(hub.Spec))
				},
				Entry("omitted policy", (*vmopv1.EnumPolicy)(nil)),
				Entry("empty allowed list", &vmopv1.EnumPolicy{Allowed: &[]string{}}),
				Entry("no profile by default among allowed profiles", &vmopv1.EnumPolicy{Default: ptrTo(""), Allowed: &[]string{"", "profile-a"}}),
			)

			It("projects no reserved profile ID when the class's default is no profile", func() {
				hub := classWithPolicies()
				hub.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptrTo(""), Allowed: &[]string{"", "profile-a"}}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				raw, err := json.Marshal(spoke)
				Expect(err).ToNot(HaveOccurred())
				Expect(string(raw)).ToNot(ContainSubstring(`"reservedProfileID":"profile-a"`))
			})

			It("drops a device policy left empty when an older writer clears its devices", func() {
				hub := classWithPolicies()
				hub.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
					Default: []vmopv1.DynamicDirectPathIODevice{{Name: "ddpio-0", VendorID: 1, DeviceID: 2}},
					Count:   &vmopv1.CountRange{Min: ptrTo[int32](1)},
				}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"devices":{"dynamicDirectPathIODevices":null}}}}`), spoke)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Hardware.DynamicDirectPathIODevices).To(BeNil())
			})

			It("keeps an empty allowed device list through older clients", func() {
				hub := classWithPolicies()
				hub.Spec.Hardware.DynamicDirectPathIODevices = &vmopv1.DynamicDirectPathIODeviceListPolicy{
					Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{},
				}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Hardware.DynamicDirectPathIODevices).To(Equal(hub.Spec.Hardware.DynamicDirectPathIODevices))
			})

			It("honors an older writer clearing the profile without losing resource ranges", func() {
				hub := classWithPolicies()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(json.Unmarshal([]byte(`{"spec":{"reservedProfileID":""}}`), spoke)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.ReservedProfileName).To(BeNil())
				expected := hub.Spec.DeepCopy()
				expected.ReservedProfileName = nil
				Expect(restored.Spec).To(Equal(*expected))
			})

			It("preserves nil, explicit zero and empty list policy values", func() {
				zero := resource.MustParse("0")
				hub := &vmopv1.VirtualMachineClass{Spec: vmopv1.VirtualMachineClassSpec{
					Resources: vmopv1.VirtualMachineClassResources{Requests: vmopv1.VirtualMachineClassResourceSpec{CPU: &vmopv1.ResourceQuantityRange{Default: &zero}}},
					Hardware: vmopv1.VirtualMachineClassHardware{
						VGPUs: &vmopv1.VGPUDeviceListPolicy{Default: []vmopv1.VGPUDevice{}},
					},
				}}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.CPU).To(BeNil())
				Expect(restored.Spec.Resources.Requests.CPU.Default).NotTo(BeNil())
				Expect(restored.Spec.Resources.Requests.CPU.Default.IsZero()).To(BeTrue())
				Expect(restored.Spec.Resources.Requests.CPU.Min).To(BeNil())
				Expect(restored.Spec.Hardware.VGPUs).NotTo(BeNil())
				Expect(restored.Spec.Hardware.VGPUs.Default).To(BeEmpty())
				Expect(restored.Spec.Hardware.DynamicDirectPathIODevices).To(BeNil())
			})

			It("returns malformed conversion data without modifying the input", func() {
				spoke := version.newSpoke()
				spoke.(metav1.Object).SetAnnotations(map[string]string{utilconversion.AnnotationKey: "{"})
				before := spoke.DeepCopyObject()
				Expect(spoke.ConvertTo(&vmopv1.VirtualMachineClass{})).NotTo(Succeed())
				Expect(apiequality.Semantic.DeepEqual(spoke, before)).To(BeTrue())
			})
		})
	}

	It("preserves policies in client-side scheme and list conversion", func() {
		scheme := runtime.NewScheme()
		Expect(vmopv1a5.AddToScheme(scheme)).To(Succeed())
		Expect(vmopv1.AddToScheme(scheme)).To(Succeed())
		hub := &vmopv1.VirtualMachineClassList{Items: []vmopv1.VirtualMachineClass{*classWithPolicies()}}
		var spoke vmopv1a5.VirtualMachineClassList
		Expect(scheme.Convert(hub, &spoke, nil)).To(Succeed())
		var restored vmopv1.VirtualMachineClassList
		Expect(scheme.Convert(&spoke, &restored, nil)).To(Succeed())
		Expect(restored.Items[0].Spec).To(Equal(hub.Items[0].Spec))
	})

	for _, version := range []struct {
		name     string
		newSpoke func() ctrlconversion.Convertible
	}{
		{"v1alpha4", func() ctrlconversion.Convertible { return &vmopv1a4.VirtualMachineClassInstance{} }},
		{"v1alpha5", func() ctrlconversion.Convertible { return &vmopv1a5.VirtualMachineClassInstance{} }},
	} {
		Context(version.name+" class instances", func() {
			It("preserves policies and isolates source metadata in both directions", func() {
				hub := &vmopv1.VirtualMachineClassInstance{
					ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{"user": "keep"}, Labels: map[string]string{"user": "keep"}},
					Spec:       vmopv1.VirtualMachineClassInstanceSpec{VirtualMachineClassSpec: classWithPolicies().Spec},
				}
				beforeHub := hub.DeepCopy()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(hub).To(Equal(beforeHub))
				beforeSpoke := spoke.DeepCopyObject()
				var restored vmopv1.VirtualMachineClassInstance
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec).To(Equal(hub.Spec))
				Expect(restored.Annotations).NotTo(HaveKey(utilconversion.AnnotationKey))
				restored.Labels["user"] = "changed"
				restored.Annotations["user"] = "changed"
				Expect(spoke).To(Equal(beforeSpoke))
				spoke.(metav1.Object).GetLabels()["user"] = "changed"
				spoke.(metav1.Object).GetAnnotations()["user"] = "changed"
				Expect(hub).To(Equal(beforeHub))
			})
			It("stores only the resources and device policies in the conversion annotation", func() {
				hub := &vmopv1.VirtualMachineClassInstance{
					Spec: vmopv1.VirtualMachineClassInstanceSpec{VirtualMachineClassSpec: classWithPolicies().Spec},
				}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var data map[string]map[string]json.RawMessage
				Expect(json.Unmarshal([]byte(spoke.(metav1.Object).GetAnnotations()[utilconversion.AnnotationKey]), &data)).To(Succeed())
				Expect(data["spec"]).To(HaveKey("resources"))
				Expect(data["spec"]).To(HaveKey("hardware"))
				Expect(data["spec"]).NotTo(HaveKey("reservedProfileID"))
			})
			It("preserves a multi-value profile policy in the annotation and restores it when unchanged", func() {
				hub := &vmopv1.VirtualMachineClassInstance{
					Spec: vmopv1.VirtualMachineClassInstanceSpec{VirtualMachineClassSpec: classWithPolicies().Spec},
				}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var data map[string]map[string]json.RawMessage
				Expect(json.Unmarshal([]byte(spoke.(metav1.Object).GetAnnotations()[utilconversion.AnnotationKey]), &data)).To(Succeed())
				Expect(data["spec"]).To(HaveKey("reservedProfileName"))
				var restored vmopv1.VirtualMachineClassInstance
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.ReservedProfileName).To(Equal(hub.Spec.ReservedProfileName))
				Expect(restored.Spec.ReservedProfileName.Allowed).To(Equal(&[]string{"profile-a", "profile-b"}))
			})
			It("resets the profile policy when an older writer changes reservedProfileID", func() {
				hub := &vmopv1.VirtualMachineClassInstance{
					Spec: vmopv1.VirtualMachineClassInstanceSpec{VirtualMachineClassSpec: classWithPolicies().Spec},
				}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(json.Unmarshal([]byte(`{"spec":{"reservedProfileID":"profile-z"}}`), spoke)).To(Succeed())
				var restored vmopv1.VirtualMachineClassInstance
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.ReservedProfileName).To(Equal(vmopv1.FixedClassProfile("profile-z")))
				Expect(restored.Spec.Resources).To(Equal(hub.Spec.Resources))
				Expect(restored.Spec.ReservedSlots).To(Equal(hub.Spec.ReservedSlots)) //nolint:staticcheck // Deprecated field must round trip.
			})
			It("returns malformed annotations without changing source metadata", func() {
				spoke := version.newSpoke()
				spoke.(metav1.Object).SetAnnotations(map[string]string{utilconversion.AnnotationKey: "{", "user": "keep"})
				before := spoke.DeepCopyObject()
				Expect(spoke.ConvertTo(&vmopv1.VirtualMachineClassInstance{})).To(MatchError(ContainSubstring("restore VMClassInstance conversion data")))
				Expect(spoke).To(Equal(before))
			})
		})
	}

})

var _ = Describe("VMClass allocation conversions", Label("api"), func() {
	for _, version := range []struct {
		name         string
		newResources func() any
	}{
		{"v1alpha1", func() any { return &vmopv1a1.VirtualMachineClassResources{} }},
		{"v1alpha2", func() any { return &vmopv1a2.VirtualMachineClassResources{} }},
		{"v1alpha3", func() any { return &vmopv1a3.VirtualMachineClassResources{} }},
		{"v1alpha4", func() any { return &vmopv1a4.VirtualMachineClassResources{} }},
		{"v1alpha5", func() any { return &vmopv1a5.VirtualMachineClassResources{} }},
	} {
		Context(version.name, func() {
			It("converts allocations and isolates quantity storage", func() {
				scheme := runtime.NewScheme()
				Expect(vmopv1a1.AddToScheme(scheme)).To(Succeed())
				Expect(vmopv1a2.AddToScheme(scheme)).To(Succeed())
				Expect(vmopv1a3.AddToScheme(scheme)).To(Succeed())
				Expect(vmopv1a4.AddToScheme(scheme)).To(Succeed())
				Expect(vmopv1a5.AddToScheme(scheme)).To(Succeed())
				Expect(vmopv1.AddToScheme(scheme)).To(Succeed())
				spoke := version.newResources()
				Expect(json.Unmarshal([]byte(`{"requests":{"cpu":"123456789012345678901234567890","memory":"1Gi"},"limits":{"cpu":"4","memory":"8Gi"}}`), spoke)).To(Succeed())
				before, err := json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				hub := vmopv1.VirtualMachineClassResources{}
				Expect(scheme.Convert(spoke, &hub, nil)).To(Succeed())
				originalCPU := resource.MustParse("123456789012345678901234567890")
				Expect(hub.Requests.CPU.Default.Cmp(originalCPU)).To(BeZero())
				Expect(hub.Requests.Memory.Default.String()).To(Equal("1Gi"))
				Expect(hub.Limits.CPU.Default.String()).To(Equal("4"))
				Expect(hub.Limits.Memory.Default.String()).To(Equal("8Gi"))

				projected := version.newResources()
				Expect(scheme.Convert(&hub, projected, nil)).To(Succeed())
				actual, err := json.Marshal(projected)
				Expect(err).NotTo(HaveOccurred())
				Expect(actual).To(MatchJSON(before))
				hub.Requests.CPU.Default.Add(resource.MustParse("1"))
				Expect(hub.Requests.CPU.Min.Cmp(originalCPU)).To(BeZero())
				Expect(hub.Requests.CPU.Max.Cmp(originalCPU)).To(BeZero())
				var fromOriginal, fromProjected vmopv1.VirtualMachineClassResources
				Expect(scheme.Convert(spoke, &fromOriginal, nil)).To(Succeed())
				Expect(scheme.Convert(projected, &fromProjected, nil)).To(Succeed())
				Expect(fromOriginal.Requests.CPU.Default.Cmp(originalCPU)).To(BeZero())
				Expect(fromProjected.Requests.CPU.Default.Cmp(originalCPU)).To(BeZero())
				actual, err = json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				Expect(actual).To(MatchJSON(before))
				actual, err = json.Marshal(projected)
				Expect(err).NotTo(HaveOccurred())
				Expect(actual).To(MatchJSON(before))
			})
		})
	}
})

func classWithPolicies() *vmopv1.VirtualMachineClass {
	minimum, maximum, def := resource.MustParse("2"), resource.MustParse("16"), resource.MustParse("4")
	memory := resource.MustParse("4Gi")
	profile := "profile-a"
	profiles := []string{"profile-a", "profile-b"}
	required := true
	count := vmopv1.CountRange{Min: ptrTo[int32](1), Max: ptrTo[int32](4)}
	return &vmopv1.VirtualMachineClass{
		ObjectMeta: metav1.ObjectMeta{Name: "class", Namespace: "tenant"},
		Spec: vmopv1.VirtualMachineClassSpec{
			CPU:    &vmopv1.ResourceQuantityRange{Min: &minimum, Max: &maximum, Default: &def},
			Memory: &vmopv1.ResourceQuantityRange{Default: &memory},
			Hardware: vmopv1.VirtualMachineClassHardware{
				VGPUs: &vmopv1.VGPUDeviceListPolicy{
					Count:   &count,
					Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "gpu-a"}},
					Allowed: &[]vmopv1.VGPUDeviceAllowed{
						{
							VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptrTo("gpu-*")},
							Count:             &vmopv1.CountRange{Max: ptrTo[int32](2)},
						},
					},
					Denied: []vmopv1.VGPUDeviceMatcher{{ProfileName: ptrTo("gpu-b")}},
				},
				DynamicDirectPathIODevices: &vmopv1.DynamicDirectPathIODeviceListPolicy{
					Default: []vmopv1.DynamicDirectPathIODevice{
						{Name: "nic0", VendorID: 1, DeviceID: 2, CustomLabel: "x"},
						{Name: "nic1", VendorID: 1, DeviceID: 2, CustomLabel: "y"},
					},
					Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{{
						DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{VendorID: ptrTo[int64](1)},
					}},
				},
			},
			ReservedProfileName: &vmopv1.EnumPolicy{Default: &profile, Allowed: &profiles, Required: &required},
			ReservedSlots:       4, //nolint:staticcheck // Deprecated field must round trip.
		},
	}
}

var _ = Describe("VMClass default helpers", Label("api"), func() {
	four, zero := resource.MustParse("4"), resource.MustParse("0")

	It("returns nil for an unset range or default", func() {
		Expect(vmopv1.ClassResourceDefaultOrNil(nil)).To(BeNil())
		Expect(vmopv1.ClassResourceDefaultOrNil(&vmopv1.ResourceQuantityRange{})).To(BeNil())
		Expect(vmopv1.ClassResourceNonZeroDefault(nil)).To(BeNil())
		Expect(vmopv1.ClassResourceNonZeroDefault(&vmopv1.ResourceQuantityRange{})).To(BeNil())
	})

	It("returns an independent copy of a set default", func() {
		r := &vmopv1.ResourceQuantityRange{Default: &four}
		q := vmopv1.ClassResourceDefaultOrNil(r)
		Expect(q).NotTo(BeNil())
		Expect(q.Cmp(four)).To(BeZero())
		Expect(q).NotTo(BeIdenticalTo(r.Default))
		Expect(vmopv1.ClassResourceNonZeroDefault(r)).NotTo(BeNil())
	})

	It("distinguishes a zero default", func() {
		r := &vmopv1.ResourceQuantityRange{Default: &zero}
		Expect(vmopv1.ClassResourceDefaultOrNil(r)).NotTo(BeNil())
		Expect(vmopv1.ClassResourceNonZeroDefault(r)).To(BeNil())
	})
})

func ptrTo[T any](v T) *T { return &v }

func fixedCount(n int32) *vmopv1.CountRange {
	return &vmopv1.CountRange{Min: ptrTo(n), Max: ptrTo(n)}
}

func vgpuEntry(profile string, n int32) vmopv1.VGPUDeviceAllowed {
	return vmopv1.VGPUDeviceAllowed{
		VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptrTo(profile)},
		Count:             fixedCount(n),
	}
}

func ddpioEntry(vendor, device int64, n int32) vmopv1.DynamicDirectPathIODeviceAllowed {
	return vmopv1.DynamicDirectPathIODeviceAllowed{
		DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{
			VendorID: ptrTo(vendor),
			DeviceID: ptrTo(device),
		},
		Count: fixedCount(n),
	}
}
