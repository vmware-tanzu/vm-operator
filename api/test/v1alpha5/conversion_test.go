// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5_test

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"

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

	"github.com/google/go-cmp/cmp"

	"k8s.io/apimachinery/pkg/api/apitesting/fuzzer"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	runtimeserializer "k8s.io/apimachinery/pkg/runtime/serializer"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/randfill"

	"github.com/vmware-tanzu/vm-operator/api/test/utilconversion/fuzztests"
	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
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
			It("retains typed policies alongside unprojectable raw ExtraConfig", func() {
				for _, raw := range []string{`{"extraConfig":{"legacy":true}}`, `{"extraConfig":"legacy"}`} {
					hub := classWithPolicies()
					hub.Spec.ConfigSpec = json.RawMessage(raw)
					hub.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{PreferHTEnabled: vmopv1.FixedClassBool(false)}
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub)).To(Succeed())
					encoded, err := json.Marshal(spoke)
					Expect(err).NotTo(HaveOccurred())
					var older struct {
						Spec struct{ ConfigSpec json.RawMessage }
					}
					Expect(json.Unmarshal(encoded, &older)).To(Succeed())
					Expect(older.Spec.ConfigSpec).To(MatchJSON(raw))
					var restored vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&restored)).To(Succeed())
					Expect(restored.Spec.ConfigSpec).To(MatchJSON(raw))
					Expect(restored.Spec.Advanced).To(Equal(hub.Spec.Advanced))
					Expect(restored.Spec.Resources).To(Equal(hub.Spec.Resources))
				}
			})
			It("round trips the fields that have no older counterpart", func() {
				hub := withNewClassFields(classWithPolicies())
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Resources.Shares).To(Equal(hub.Spec.Resources.Shares))
				Expect(restored.Spec.CPUAdvanced).To(Equal(hub.Spec.CPUAdvanced))
				Expect(restored.Spec.Advanced).To(Equal(hub.Spec.Advanced))
				Expect(restored.Spec.BootOptions).To(Equal(hub.Spec.BootOptions))
				Expect(restored.Spec.Hardware.VGPUs).To(Equal(hub.Spec.Hardware.VGPUs))
			})
			It("keeps the fields that have no older counterpart when an older writer edits another field", func() {
				hub := withNewClassFields(classWithPolicies())
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				encoded, err := json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				var doc map[string]any
				Expect(json.Unmarshal(encoded, &doc)).To(Succeed())
				doc["spec"].(map[string]any)["description"] = "edited by an older writer"
				encoded, err = json.Marshal(doc)
				Expect(err).NotTo(HaveOccurred())
				edited := version.newSpoke()
				Expect(json.Unmarshal(encoded, edited)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(edited.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Description).To(Equal("edited by an older writer"))
				Expect(restored.Spec.CPUAdvanced).To(Equal(hub.Spec.CPUAdvanced))
				Expect(restored.Spec.Advanced).To(Equal(hub.Spec.Advanced))
				Expect(restored.Spec.BootOptions).To(Equal(hub.Spec.BootOptions))
				Expect(restored.Spec.Hardware.VGPUs).To(Equal(hub.Spec.Hardware.VGPUs))
			})
			It("adds none of the fields to a class that sets none", func() {
				hub := classWithPolicies()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.Resources.Shares).To(BeNil())
				Expect(restored.Spec.CPUAdvanced).To(BeNil())
				Expect(restored.Spec.Advanced).To(BeNil())
				Expect(restored.Spec.BootOptions).To(BeNil())
			})
			It("preserves unrepresentable advanced raw leaves across old API reads", func() {
				for _, raw := range []string{
					`{"_typeName":"VirtualMachineConfigSpec","changeTrackingEnabled":"legacy"}`,
					`{"_typeName":"VirtualMachineConfigSpec","extraConfig":{"legacy":true}}`,
					`{"_typeName":"VirtualMachineConfigSpec","extraConfig":"legacy"}`,
					`{"_typeName":"VirtualMachineConfigSpec","extraConfig":["legacy",7,null,{"key":7,"value":"bad-key"},{"key":null,"value":"null-key"},{"key":"opaque","value":{"future":true}}]}`,
				} {
					spoke := version.newSpoke()
					Expect(json.Unmarshal([]byte(`{"spec":{"configSpec":`+raw+`}}`), spoke)).To(Succeed())
					hub := vmopv1.VirtualMachineClass{Spec: vmopv1.VirtualMachineClassSpec{Advanced: &vmopv1.VirtualMachineClassAdvancedPolicy{PreferHTEnabled: vmopv1.FixedClassBool(true)}}}
					Expect(spoke.ConvertTo(&hub)).To(Succeed())
					Expect(advancedPresets(hub.Spec.Advanced)).To(BeNil())
					Expect(hub.Spec.ConfigSpec).To(MatchJSON(raw))
					Expect(version.newSpoke().ConvertFrom(&hub)).To(Succeed())
				}
				// Promoting an independent supported leaf must not make an
				// unsupported ExtraConfig shape fail the return projection.
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{"spec":{"configSpec":{"cpuHotAddEnabled":true,"extraConfig":{"legacy":true}}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				// cpuHotAddEnabled is promoted to its class policy; the bag is
				// not a list, so it stays raw and spec.advanced stays empty.
				Expect(hub.Spec.CPUAdvanced).ToNot(BeNil())
				Expect(hub.Spec.CPUAdvanced.HotAddEnabled).ToNot(BeNil())
				Expect(advancedPresets(hub.Spec.Advanced)).To(BeNil())
				Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"extraConfig":{"legacy":true}}`))
				Expect(version.newSpoke().ConvertFrom(&hub)).To(Succeed())
			})
			It("leaves reserved namespaces, non-canonical booleans and over-long lists in the raw ConfigSpec", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{"spec":{"configSpec":{"extraConfig":[`+
					`{"key":"ethernet0.foo","value":"x"},{"key":"guestinfo.a","value":"x"},{"key":"vmservice.a","value":"x"},`+
					`{"key":"sched.mem.lpage.enable1GPage","value":"1"},{"key":"example.ok","value":"y"}]}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.Advanced).NotTo(BeNil())
				Expect(hub.Spec.Advanced.HugePages1GEnabled).To(BeNil())
				Expect(hub.Spec.Advanced.ExtraConfig.Default).To(Equal([]common.KeyValuePair{{Key: "example.ok", Value: "y"}}))
				for _, key := range []string{"ethernet0.foo", "guestinfo.a", "vmservice.a", "sched.mem.lpage.enable1GPage"} {
					Expect(string(hub.Spec.ConfigSpec)).To(ContainSubstring(key))
				}

				var many []string
				for i := range 300 {
					many = append(many, fmt.Sprintf(`{"key":"example.k%d","value":"v"}`, i))
				}
				Expect(json.Unmarshal([]byte(`{"spec":{"configSpec":{"extraConfig":[`+strings.Join(many, ",")+`]}}}`), spoke)).To(Succeed())
				hub = vmopv1.VirtualMachineClass{}
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.Advanced.ExtraConfig.Default).To(HaveLen(256))
				Expect(string(hub.Spec.ConfigSpec)).To(ContainSubstring("example.k299"))
			})
			It("preserves unsupported duplicate NUMA members and null ExtraConfig values", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{"spec":{"configSpec":{"extraConfig":[{"key":"numa.nodeAffinity","value":"0,0"},{"key":"null.raw","value":null},{"key":"null.typed","value":{"_typeName":"string","_value":null}}]}}}`), spoke)).To(Succeed())
				hub := vmopv1.VirtualMachineClass{Spec: vmopv1.VirtualMachineClassSpec{Advanced: &vmopv1.VirtualMachineClassAdvancedPolicy{PreferHTEnabled: &vmopv1.BoolPolicy{}}}}
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(advancedPresets(hub.Spec.Advanced)).To(BeNil())
				Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","extraConfig":[{"key":"numa.nodeAffinity","value":"0,0"},{"key":"null.raw","value":null},{"key":"null.typed","value":{"_typeName":"string","_value":null}}]}`))
			})
			It("overlays typed ExtraConfig by key without duplicates and retains unrelated raw properties", func() {
				f := false
				hub := classWithPolicies()
				hub.Spec.ConfigSpec = json.RawMessage(`{"annotation":"keep","extraConfig":[{"_typeName":"OptionValue","key":"numa.vcpu.preferHT","value":{"_typeName":"string","_value":"TRUE"},"future":42},{"key":"unrelated","value":{"_typeName":"string","_value":"keep"}}]}`)
				hub.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{PreferHTEnabled: &vmopv1.BoolPolicy{Default: &f}, ExtraConfig: &vmopv1.ExtraConfigListPolicy{Default: []common.KeyValuePair{{Key: "numa.vcpu.preferHT", Value: "TRUE"}}}}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				encoded, err := json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				var result struct {
					Spec struct {
						ConfigSpec struct {
							ExtraConfig []struct {
								Key   string
								Value struct {
									Value string `json:"_value"`
								}
								Future int
							}
						}
					}
				}
				Expect(json.Unmarshal(encoded, &result)).To(Succeed())
				Expect(result.Spec.ConfigSpec.ExtraConfig).To(HaveLen(2))
				count := 0
				for _, entry := range result.Spec.ConfigSpec.ExtraConfig {
					if entry.Key == "numa.vcpu.preferHT" {
						count++
						Expect(entry.Value.Value).To(Equal("FALSE"))
						Expect(entry.Future).To(Equal(42))
					}
				}
				Expect(count).To(Equal(1))
			})

			It("elevates advanced values while retaining unknown and non-string ExtraConfig", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{"spec":{"configSpec":{"_typeName":"VirtualMachineConfigSpec","changeTrackingEnabled":false,"futureField":{"n":9007199254740993},"extraConfig":[{"_typeName":"OptionValue","key":"numa.vcpu.preferHT","value":{"_typeName":"string","_value":"TRUE"}},{"key":"numa.nodeAffinity","value":"0,2"},{"key":"example.thing","value":{"_typeName":"string","_value":"hello"}},{"key":"future.numeric","value":9007199254740993},{"key":"future.opaque","value":"hello","futureProperty":true}]}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.Advanced).NotTo(BeNil())
				Expect(hub.Spec.Advanced.PreferHTEnabled.Default).To(HaveValue(BeTrue()))
				Expect(*hub.Spec.Advanced.PNUMANodeAffinity.Default).To(Equal([]int32{0, 2}))
				Expect(hub.Spec.Advanced.ExtraConfig.Default[0].Key).To(Equal("example.thing"))
				Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","changeTrackingEnabled":false,"futureField":{"n":9007199254740993},"extraConfig":[{"key":"future.numeric","value":9007199254740993},{"key":"future.opaque","value":"hello","futureProperty":true}]}`))
			})
			It("preserves advanced policy metadata and honors one older field edit", func() {
				hub := classWithPolicies()
				f, t := false, true
				glob := "guestinfo.*"
				hub.Spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
					PreferHTEnabled:    &vmopv1.BoolPolicy{Default: &f, AllowOverride: &t},
					HugePages1GEnabled: &vmopv1.BoolPolicy{Default: &t, AllowOverride: &t},
					ExtraConfig: &vmopv1.ExtraConfigListPolicy{
						Allowed: &[]vmopv1.ExtraConfigAllowed{{ExtraConfigMatcher: vmopv1.ExtraConfigMatcher{Key: &glob}}},
					},
				}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var unchanged vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&unchanged)).To(Succeed())
				Expect(unchanged.Spec.Advanced).To(Equal(hub.Spec.Advanced))

				// An older writer flips one projected value.
				var obj map[string]interface{}
				encoded, err := json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				Expect(json.Unmarshal(encoded, &obj)).To(Succeed())
				configSpec := obj["spec"].(map[string]interface{})["configSpec"].(map[string]interface{})
				for _, item := range configSpec["extraConfig"].([]interface{}) {
					entry := item.(map[string]interface{})
					if entry["key"] == "sched.mem.lpage.enable1GPage" {
						entry["value"] = map[string]interface{}{"_typeName": "string", "_value": "FALSE"}
					}
				}
				encoded, err = json.Marshal(obj)
				Expect(err).NotTo(HaveOccurred())
				Expect(json.Unmarshal(encoded, spoke)).To(Succeed())
				var edited vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&edited)).To(Succeed())
				Expect(edited.Spec.Advanced.HugePages1GEnabled.Default).To(HaveValue(BeFalse()))
				Expect(edited.Spec.Advanced.HugePages1GEnabled.AllowOverride).To(HaveValue(BeFalse()))
				Expect(edited.Spec.Advanced.PreferHTEnabled).To(Equal(hub.Spec.Advanced.PreferHTEnabled))
				Expect(edited.Spec.Advanced.ExtraConfig).To(Equal(hub.Spec.Advanced.ExtraConfig))
			})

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
				// The legacy CPU is in cores, which a conversion cannot turn into
				// a frequency because it cannot read the host frequency. It
				// records the cores in an annotation for the class mutation
				// webhook and leaves the frequency unset.
				Expect(hub.Spec.Resources.Requests.CPUFrequency).To(BeNil())
				Expect(hub.Spec.Resources.Limits.CPUFrequency).To(BeNil())
				Expect(vmopv1.ParseClassLegacyCPU(hub.Annotations)).To(Equal(vmopv1.ClassLegacyCPU{
					Requests: vmopv1.ClassLegacyCPUValue{Cores: "2"},
					Limits:   vmopv1.ClassLegacyCPUValue{Cores: "4"},
				}))
				Expect(hub.Spec.Resources.Requests.Memory.Default.String()).To(Equal("1Gi"))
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
				Expect(hub.Spec.Hardware.InstanceStorage.Default.StorageClass).To(Equal("local"))
				Expect(hub.Spec.Hardware.InstanceStorage.Default.Volumes[0].Size.String()).To(Equal("16Gi"))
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
				Expect(hub.Spec.Resources.Limits.CPUFrequency).To(Equal(&vmopv1.CPUFrequencyRange{}))
				Expect(hub.Spec.Resources.Limits.Memory).To(Equal(&vmopv1.ResourceQuantityRange{}))
				Expect(hub.Spec.Resources.Requests.CPUFrequency).To(BeNil())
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
				Expect(hub.Spec.Resources.Limits.CPUFrequency).To(BeNil())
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
				hub.Spec.Resources.Limits.Memory = vmopv1.FixedClassResource(resource.MustParse("2Gi"))
				// 2GHz is 1 core at the 2000 MHz host frequency, which the class
				// mutation webhook records when it sets a frequency.
				hub.Spec.Resources.Limits.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("2GHz"))}
				vmopv1.SetClassLegacyCPU(&hub.ObjectMeta, vmopv1.ClassLegacyCPU{
					Limits: vmopv1.ClassLegacyCPUValue{MHz: 2000},
				})

				down := version.newSpoke()
				Expect(down.ConvertFrom(&hub)).To(Succeed())
				Expect(legacyLimits(down)).To(Equal(map[string]any{"cpu": "1", "memory": "2Gi"}))
			})

			It("reads a frequency with no recorded host frequency back as no limit cores", func() {
				hub := classWithPolicies()
				hub.Spec.Resources.Limits.CPUFrequency = &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("2GHz"))}

				down := version.newSpoke()
				Expect(down.ConvertFrom(hub)).To(Succeed())
				Expect(legacyLimits(down)["cpu"]).To(Equal("0"))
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

			It("records cores an older client sets, unsets that frequency and keeps the other", func() {
				hub := classWithPolicies()
				// The class mutation webhook recorded the host frequency it used.
				vmopv1.SetClassLegacyCPU(&hub.ObjectMeta, vmopv1.ClassLegacyCPU{
					Requests: vmopv1.ClassLegacyCPUValue{MHz: 2000},
					Limits:   vmopv1.ClassLegacyCPUValue{MHz: 2000},
				})
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				data, err := json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				var obj map[string]any
				Expect(json.Unmarshal(data, &obj)).To(Succeed())
				Expect(unstructured.SetNestedField(obj, "4", "spec", "policies", "resources", "requests", "cpu")).To(Succeed())
				data, err = json.Marshal(obj)
				Expect(err).NotTo(HaveOccurred())
				edited := version.newSpoke()
				Expect(json.Unmarshal(data, edited)).To(Succeed())
				Expect(edited.(metav1.Object).GetAnnotations()).NotTo(HaveKey(vmopv1.ClassLegacyCPUAnnotationKey))

				var restored vmopv1.VirtualMachineClass
				Expect(edited.ConvertTo(&restored)).To(Succeed())
				// The older client changed the request to 4 cores. The
				// conversion cannot turn that into a frequency, so it records
				// the cores, and the class mutation webhook computes it. The
				// limit it did not change keeps its preserved frequency.
				Expect(restored.Spec.Resources.Requests.CPUFrequency).To(BeNil())
				legacy := vmopv1.ParseClassLegacyCPU(restored.Annotations)
				Expect(legacy.Requests).To(Equal(vmopv1.ClassLegacyCPUValue{Cores: "4"}))
				Expect(legacy.Limits.MHz).To(Equal(int64(2000)))
				Expect(restored.Spec.Resources.Limits.CPUFrequency).To(Equal(hub.Spec.Resources.Limits.CPUFrequency))
			})

			It("restores the legacy CPU annotation through an unchanged older-client write", func() {
				hub := classWithPolicies()
				vmopv1.SetClassLegacyCPU(&hub.ObjectMeta, vmopv1.ClassLegacyCPU{
					Requests: vmopv1.ClassLegacyCPUValue{Cores: "2", MHz: 2000},
				})
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				Expect(spoke.(metav1.Object).GetAnnotations()).NotTo(HaveKey(vmopv1.ClassLegacyCPUAnnotationKey))

				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Annotations).To(Equal(hub.Annotations))
				Expect(restored.Spec.Resources).To(Equal(hub.Spec.Resources))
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
				Expect(hardware).NotTo(HaveKey("instanceStorage"))
			})

			// New behavior: hardware.instanceStorage is a policy with a default.
			It("moves instance storage to and from hardware.instanceStorage.default", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{
					"metadata":{"name":"is","namespace":"tenant"},
					"spec":{"hardware":{"cpus":2,"memory":"1Gi",
						"instanceStorage":{"storageClass":"local","volumes":[{"size":"16Gi"},{"size":"32Gi"}]}}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.Hardware.InstanceStorage).NotTo(BeNil())
				Expect(hub.Spec.Hardware.InstanceStorage.Default.StorageClass).To(Equal("local"))
				Expect(hub.Spec.Hardware.InstanceStorage.Default.Volumes).To(HaveLen(2))
				Expect(hub.Spec.Hardware.InstanceStorage.GetDefault().Volumes[1].Size.String()).To(Equal("32Gi"))

				data, err := json.Marshal(hub.Spec.Hardware)
				Expect(err).NotTo(HaveOccurred())
				Expect(data).To(ContainSubstring(`"instanceStorage":{"default":{"storageClass":"local","volumes":[{"size":"16Gi"},{"size":"32Gi"}]}}`))

				back := version.newSpoke()
				Expect(back.ConvertFrom(&hub)).To(Succeed())
				backJSON, err := json.Marshal(back)
				Expect(err).NotTo(HaveOccurred())
				Expect(string(backJSON)).To(ContainSubstring(`"instanceStorage":{"storageClass":"local","volumes":[{"size":"16Gi"},{"size":"32Gi"}]}`))
			})

			It("treats an unset or empty legacy instance storage as no policy", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{"metadata":{"name":"none","namespace":"tenant"},"spec":{"hardware":{"cpus":2,"memory":"1Gi"}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.Hardware.InstanceStorage).To(BeNil())
				Expect(hub.Spec.Hardware.InstanceStorage.GetDefault()).To(Equal(vmopv1.InstanceStorage{}))
			})

			It("restores the instance storage policy shapes an older API cannot express", func() {
				for _, policy := range []*vmopv1.InstanceStoragePolicy{
					{},
					{Default: &vmopv1.InstanceStorage{}},
					{Default: &vmopv1.InstanceStorage{StorageClass: "local", Volumes: []vmopv1.InstanceStorageVolume{{Size: resource.MustParse("1Gi")}}}},
				} {
					hub := vmopv1.VirtualMachineClass{Spec: vmopv1.VirtualMachineClassSpec{Hardware: vmopv1.VirtualMachineClassHardware{InstanceStorage: policy}}}
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(&hub)).To(Succeed())
					var restored vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&restored)).To(Succeed())
					Expect(restored.Spec.Hardware.InstanceStorage).To(Equal(policy))
				}
			})

			It("lets an older writer clear or edit only the volumes of the preserved instance storage", func() {
				hub := vmopv1.VirtualMachineClass{Spec: vmopv1.VirtualMachineClassSpec{Hardware: vmopv1.VirtualMachineClassHardware{
					InstanceStorage: &vmopv1.InstanceStoragePolicy{Default: &vmopv1.InstanceStorage{StorageClass: "local", Volumes: []vmopv1.InstanceStorageVolume{{Size: resource.MustParse("1Gi")}}}},
				}}}
				edit := func(change func(map[string]interface{})) vmopv1.VirtualMachineClass {
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(&hub)).To(Succeed())
					var obj map[string]interface{}
					encoded, err := json.Marshal(spoke)
					Expect(err).NotTo(HaveOccurred())
					Expect(json.Unmarshal(encoded, &obj)).To(Succeed())
					change(obj["spec"].(map[string]interface{})["hardware"].(map[string]interface{}))
					encoded, err = json.Marshal(obj)
					Expect(err).NotTo(HaveOccurred())
					spoke = version.newSpoke()
					Expect(json.Unmarshal(encoded, spoke)).To(Succeed())
					var out vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&out)).To(Succeed())
					return out
				}

				cleared := edit(func(hw map[string]interface{}) { delete(hw, "instanceStorage") })
				Expect(cleared.Spec.Hardware.InstanceStorage).To(BeNil())

				volumes := edit(func(hw map[string]interface{}) {
					hw["instanceStorage"].(map[string]interface{})["volumes"] = []interface{}{map[string]interface{}{"size": "2Gi"}, map[string]interface{}{"size": "3Gi"}}
				})
				Expect(volumes.Spec.Hardware.InstanceStorage.Default.StorageClass).To(Equal("local"))
				Expect(volumes.Spec.Hardware.InstanceStorage.Default.Volumes).To(HaveLen(2))
				Expect(volumes.Spec.Hardware.InstanceStorage.Default.Volumes[0].Size.String()).To(Equal("2Gi"))
			})

			It("lets an older writer's instance storage edit win over the preserved policy", func() {
				hub := vmopv1.VirtualMachineClass{Spec: vmopv1.VirtualMachineClassSpec{Hardware: vmopv1.VirtualMachineClassHardware{
					InstanceStorage: &vmopv1.InstanceStoragePolicy{Default: &vmopv1.InstanceStorage{StorageClass: "local", Volumes: []vmopv1.InstanceStorageVolume{{Size: resource.MustParse("1Gi")}}}},
				}}}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(&hub)).To(Succeed())
				var obj map[string]interface{}
				encoded, err := json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				Expect(json.Unmarshal(encoded, &obj)).To(Succeed())
				is := obj["spec"].(map[string]interface{})["hardware"].(map[string]interface{})["instanceStorage"].(map[string]interface{})
				is["storageClass"] = "remote"
				encoded, err = json.Marshal(obj)
				Expect(err).NotTo(HaveOccurred())
				Expect(json.Unmarshal(encoded, spoke)).To(Succeed())
				var edited vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&edited)).To(Succeed())
				Expect(edited.Spec.Hardware.InstanceStorage.Default.StorageClass).To(Equal("remote"))
				Expect(edited.Spec.Hardware.InstanceStorage.Default.Volumes).To(HaveLen(1))
			})

			It("promotes supported compute fields using effective legacy size and preserves unknown raw values", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"cpus":8,"memory":"4Gi"},"configSpec":{"_typeName":"VirtualMachineConfigSpec","numCPUs":16,"numCoresPerSocket":2,"virtualNuma":{"coresPerNumaNode":4,"exposeVnumaOnCpuHotadd":false},"cpuHotRemoveEnabled":true,"latencySensitivity":{"level":"high"},"simultaneousThreads":2,"flags":{"vvtdEnabled":false,"future":{"value":12345678901234567890}}}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(*hub.Spec.CPUAdvanced.Topology.VNUMANodeCount.Default).To(Equal(int32(2)))
				Expect(*hub.Spec.CPUAdvanced.IOMMUEnabled.Default).To(BeFalse())
				Expect(*hub.Spec.CPUAdvanced.LatencySensitivity.Default).To(Equal("HighWithHyperthreading"))
				Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":16,"cpuHotRemoveEnabled":true,"virtualNuma":{"exposeVnumaOnCpuHotadd":false},"flags":{"future":{"value":12345678901234567890}}}`))
			})

			It("preserves compute policies and honors individual older-writer edits", func() {
				hub := classWithPolicies()
				value, override := true, true
				hub.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
					HotAddEnabled: &vmopv1.BoolPolicy{Default: &value, AllowOverride: &override},
					IOMMUEnabled:  &vmopv1.BoolPolicy{Default: &value, AllowOverride: &override},
				}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec).To(Equal(hub.Spec))
				body, err := json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				var old struct {
					Spec struct {
						ConfigSpec json.RawMessage `json:"configSpec"`
					} `json:"spec"`
				}
				Expect(json.Unmarshal(body, &old)).To(Succeed())
				doc, err := vmopv1.ParseClassConfigSpec(old.Spec.ConfigSpec)
				Expect(err).NotTo(HaveOccurred())
				Expect(doc.Set("cpuHotAddEnabled", false)).To(Succeed())
				old.Spec.ConfigSpec, err = doc.Marshal()
				Expect(err).NotTo(HaveOccurred())
				body, err = json.Marshal(old)
				Expect(err).NotTo(HaveOccurred())
				Expect(json.Unmarshal(body, spoke)).To(Succeed())
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				// The writer's value is taken and the preserved governance stays.
				Expect(restored.Spec.CPUAdvanced.HotAddEnabled).To(Equal(&vmopv1.BoolPolicy{Default: ptr.To(false), AllowOverride: &override}))
				Expect(restored.Spec.CPUAdvanced.IOMMUEnabled).To(Equal(hub.Spec.CPUAdvanced.IOMMUEnabled))
				Expect(restored.Spec.Resources).To(Equal(hub.Spec.Resources))
			})

			It("retains unsupported raw compute values and clears stale reused destinations", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"cpus":8},"configSpec":{"latencySensitivity":{"level":"low"},"virtualNuma":{"coresPerNumaNode":3}}}}`), spoke)).To(Succeed())
				hub := vmopv1.VirtualMachineClass{Spec: vmopv1.VirtualMachineClassSpec{CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(true)}}}
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.CPUAdvanced).To(BeNil())
				Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"latencySensitivity":{"level":"low"},"virtualNuma":{"coresPerNumaNode":3}}`))
			})

			Context("CPU and memory allocations", func() {
				type olderResources struct {
					Spec struct {
						ConfigSpec json.RawMessage `json:"configSpec,omitempty"`
						Policies   struct {
							Resources struct {
								Requests map[string]string `json:"requests,omitempty"`
								Limits   map[string]string `json:"limits,omitempty"`
							} `json:"resources,omitempty"`
						} `json:"policies,omitempty"`
					} `json:"spec"`
				}

				// convertUp converts an older class with the given ConfigSpec
				// allocations and policies.resources to the hub.
				convertUp := func(allocations, policies string) *vmopv1.VirtualMachineClass {
					GinkgoHelper()
					spec := `{"hardware":{"cpus":2,"memory":"4Gi"}`
					if allocations != "" {
						spec += `,"configSpec":{"_typeName":"VirtualMachineConfigSpec",` + allocations + `}`
					}
					if policies != "" {
						spec += `,"policies":{"resources":` + policies + `}`
					}
					spoke := version.newSpoke()
					Expect(json.Unmarshal([]byte(`{"spec":`+spec+`}}`), spoke)).To(Succeed())
					hub := &vmopv1.VirtualMachineClass{}
					Expect(spoke.ConvertTo(hub)).To(Succeed())
					return hub
				}

				older := func(hub *vmopv1.VirtualMachineClass) (ctrlconversion.Convertible, olderResources) {
					GinkgoHelper()
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub.DeepCopy())).To(Succeed())
					body, err := json.Marshal(spoke)
					Expect(err).NotTo(HaveOccurred())
					var out olderResources
					Expect(json.Unmarshal(body, &out)).To(Succeed())
					return spoke, out
				}

				// edit changes the older class's spec as an older client would,
				// keeping its annotations, and converts the result up.
				edit := func(spoke ctrlconversion.Convertible, change func(spec map[string]any)) *vmopv1.VirtualMachineClass {
					GinkgoHelper()
					body, err := json.Marshal(spoke)
					Expect(err).NotTo(HaveOccurred())
					var object map[string]any
					Expect(json.Unmarshal(body, &object)).To(Succeed())
					change(object["spec"].(map[string]any))
					body, err = json.Marshal(object)
					Expect(err).NotTo(HaveOccurred())
					edited := version.newSpoke()
					Expect(json.Unmarshal(body, edited)).To(Succeed())
					hub := &vmopv1.VirtualMachineClass{}
					Expect(edited.ConvertTo(hub)).To(Succeed())
					return hub
				}

				mhz := func(r *vmopv1.CPUFrequencyRange) string {
					if r == nil {
						return "unset"
					}
					if r.Default == nil {
						return "unlimited"
					}
					return string(*r.Default)
				}
				bytes := func(r *vmopv1.ResourceQuantityRange) string {
					if r == nil {
						return "unset"
					}
					if r.Default == nil {
						return "unlimited"
					}
					return r.Default.String()
				}
				typed := func(hub *vmopv1.VirtualMachineClass) []string {
					r := hub.Spec.Resources
					return []string{
						mhz(r.Requests.CPUFrequency), mhz(r.Limits.CPUFrequency),
						bytes(r.Requests.Memory), bytes(r.Limits.Memory),
					}
				}

				expectStable := func(hub *vmopv1.VirtualMachineClass) {
					GinkgoHelper()
					spoke, _ := older(hub)
					again := &vmopv1.VirtualMachineClass{}
					Expect(spoke.ConvertTo(again)).To(Succeed())
					Expect(apiequality.Semantic.DeepEqual(again.Spec, hub.Spec)).To(BeTrue(),
						cmp.Diff(hub.Spec, again.Spec))
					Expect(again.Annotations[vmopv1.ClassAllocationAnnotationKey]).To(
						Equal(hub.Annotations[vmopv1.ClassAllocationAnnotationKey]))
					Expect(again.Annotations[vmopv1.ClassLegacyCPUAnnotationKey]).To(
						Equal(hub.Annotations[vmopv1.ClassLegacyCPUAnnotationKey]))
				}

				DescribeTable("moves a ConfigSpec allocation into the typed resources",
					func(allocations, residual string, expected []string) {
						hub := convertUp(allocations, "")
						Expect(typed(hub)).To(Equal(expected))
						Expect(hub.Spec.ConfigSpec).To(MatchJSON(
							`{"_typeName":"VirtualMachineConfigSpec",` + residual + `}`))
						Expect(hub.Annotations).NotTo(HaveKey(vmopv1.ClassAllocationAnnotationKey))

						// The older view reads every value in the ConfigSpec.
						_, view := older(hub)
						Expect(view.Spec.ConfigSpec).To(MatchJSON(
							`{"_typeName":"VirtualMachineConfigSpec",` + allocations + `}`))
						Expect(view.Spec.Policies.Resources.Requests).To(HaveEach("0"))
						Expect(view.Spec.Policies.Resources.Limits).To(HaveEach("0"))
						expectStable(hub)
					},
					Entry("reservation and limit, with custom shares moved too",
						`"cpuAllocation":{"reservation":1000,"limit":3000,"shares":{"level":"custom","shares":123}},`+
							`"memoryAllocation":{"reservation":512,"limit":2048,"expandableReservation":false}`,
						`"cpuAllocation":{},`+
							`"memoryAllocation":{"expandableReservation":false}`,
						[]string{"1000MHz", "3000MHz", "512Mi", "2Gi"}),
					Entry("reservation only",
						`"cpuAllocation":{"reservation":1000},"memoryAllocation":{"reservation":512}`,
						`"cpuAllocation":{},"memoryAllocation":{}`,
						[]string{"1000MHz", "unset", "512Mi", "unset"}),
					Entry("limit of -1",
						`"cpuAllocation":{"limit":-1},"memoryAllocation":{"limit":-1}`,
						`"cpuAllocation":{},"memoryAllocation":{}`,
						[]string{"unset", "unlimited", "unset", "unlimited"}),
					Entry("limit of 0 stays raw and the reservation moves",
						`"cpuAllocation":{"reservation":500,"limit":0},"memoryAllocation":{"reservation":256,"limit":0}`,
						`"cpuAllocation":{"limit":0},"memoryAllocation":{"limit":0}`,
						[]string{"500MHz", "unset", "256Mi", "unset"}),
					Entry("reservation of 0 stays raw",
						`"cpuAllocation":{"reservation":0},"memoryAllocation":{"reservation":0,"limit":1024}`,
						`"cpuAllocation":{"reservation":0},"memoryAllocation":{"reservation":0}`,
						[]string{"unset", "unset", "unset", "1Gi"}),
					Entry("reservation above its limit stays raw",
						`"cpuAllocation":{"reservation":2000,"limit":1000},"memoryAllocation":{"reservation":512,"limit":256}`,
						`"cpuAllocation":{"reservation":2000,"limit":1000},"memoryAllocation":{"reservation":512,"limit":256}`,
						[]string{"unset", "unset", "unset", "unset"}),
					Entry("values of the wrong type or sign stay raw",
						`"cpuAllocation":{"reservation":"a","limit":-2},"memoryAllocation":{"reservation":-1}`,
						`"cpuAllocation":{"reservation":"a","limit":-2},"memoryAllocation":{"reservation":-1}`,
						[]string{"unset", "unset", "unset", "unset"}),
				)

				const both = `"cpuAllocation":{"reservation":7,"limit":9,"shares":{"level":"custom","shares":123}},` +
					`"memoryAllocation":{"reservation":7,"limit":9}`

				It("drops the allocation that policies.resources replaces and reads it back", func() {
					hub := convertUp(both, `{"requests":{"cpu":"1","memory":"1Gi"}}`)
					Expect(typed(hub)).To(Equal([]string{"unset", "unset", "1Gi", "unset"}))
					Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec"}`))
					// The cores wait for the host frequency, and the ConfigSpec
					// MHz is not used in their place.
					Expect(vmopv1.ParseClassLegacyCPU(hub.Annotations).Requests.Cores).To(Equal("1"))

					_, view := older(hub)
					Expect(view.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec",` + both + `}`))
					Expect(view.Spec.Policies.Resources.Requests).To(HaveKeyWithValue("cpu", "1"))
					Expect(view.Spec.Policies.Resources.Requests).To(HaveKeyWithValue("memory", "1Gi"))
					expectStable(hub)
				})

				It("reads policies.resources back where it was written", func() {
					hub := convertUp("", `{"requests":{"memory":"1Gi"},"limits":{"cpu":"2","memory":"2Gi"}}`)
					Expect(hub.Spec.ConfigSpec).To(BeEmpty())
					_, view := older(hub)
					Expect(view.Spec.ConfigSpec).To(BeEmpty())
					Expect(view.Spec.Policies.Resources.Requests).To(HaveKeyWithValue("memory", "1Gi"))
					Expect(view.Spec.Policies.Resources.Limits).To(HaveKeyWithValue("memory", "2Gi"))
					Expect(view.Spec.Policies.Resources.Limits).To(HaveKeyWithValue("cpu", "2"))
					expectStable(hub)
				})

				DescribeTable("keeps a policies limit of -1 next to a ConfigSpec allocation",
					func(allocations string, expected []string) {
						hub := convertUp(allocations, `{"limits":{"cpu":"-1","memory":"-1"}}`)
						Expect(typed(hub)).To(Equal(expected))
						_, view := older(hub)
						Expect(view.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec",` + allocations + `}`))
						Expect(view.Spec.Policies.Resources.Limits).To(HaveKeyWithValue("cpu", "-1"))
						Expect(view.Spec.Policies.Resources.Limits).To(HaveKeyWithValue("memory", "-1"))
						expectStable(hub)
					},
					Entry("with a ConfigSpec limit",
						`"cpuAllocation":{"reservation":100,"limit":3000},"memoryAllocation":{"limit":2048}`,
						[]string{"100MHz", "3000MHz", "unset", "2Gi"}),
					Entry("with a ConfigSpec limit of -1",
						`"cpuAllocation":{"limit":-1},"memoryAllocation":{"limit":-1}`,
						[]string{"unset", "unlimited", "unset", "unlimited"}),
					Entry("with no ConfigSpec limit",
						`"cpuAllocation":{"reservation":100},"memoryAllocation":{"reservation":128}`,
						[]string{"100MHz", "unlimited", "128Mi", "unlimited"}),
				)

				It("takes an older writer's edit of a ConfigSpec allocation and keeps the rest", func() {
					hub := convertUp(`"cpuAllocation":{"reservation":1000,"limit":3000},"memoryAllocation":{"reservation":512}`, "")
					lower, upper := vmopv1.NewCPUFrequencyMHz(100), vmopv1.NewCPUFrequencyMHz(4000)
					hub.Spec.Resources.Limits.CPUFrequency.Min = &lower
					hub.Spec.Resources.Limits.CPUFrequency.Max = &upper
					spoke, _ := older(hub)

					edited := edit(spoke, func(spec map[string]any) {
						cs := spec["configSpec"].(map[string]any)
						cs["cpuAllocation"].(map[string]any)["reservation"] = 2000
						delete(cs["memoryAllocation"].(map[string]any), "reservation")
					})
					Expect(typed(edited)).To(Equal([]string{"2000MHz", "3000MHz", "unset", "unset"}))
					Expect(edited.Spec.Resources.Limits.CPUFrequency).To(Equal(hub.Spec.Resources.Limits.CPUFrequency))
				})

				It("takes policies.resources that an older writer adds", func() {
					spoke, _ := older(convertUp(both, ""))
					edited := edit(spoke, func(spec map[string]any) {
						spec["policies"] = map[string]any{"resources": map[string]any{
							"requests": map[string]any{"cpu": "1", "memory": "1Gi"},
						}}
					})
					Expect(typed(edited)).To(Equal([]string{"unset", "unset", "1Gi", "unset"}))
					Expect(edited.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec"}`))
					Expect(vmopv1.ParseClassLegacyCPU(edited.Annotations).Requests.Cores).To(Equal("1"))
					expectStable(edited)
				})

				It("uses the ConfigSpec allocation when an older writer removes policies.resources", func() {
					spoke, _ := older(convertUp(both, `{"requests":{"cpu":"1","memory":"1Gi"}}`))
					edited := edit(spoke, func(spec map[string]any) {
						delete(spec, "policies")
					})
					Expect(typed(edited)).To(Equal([]string{"7MHz", "9MHz", "7Mi", "9Mi"}))
					Expect(edited.Annotations).NotTo(HaveKey(vmopv1.ClassAllocationAnnotationKey))
					Expect(edited.Annotations).NotTo(HaveKey(vmopv1.ClassLegacyCPUAnnotationKey))
					expectStable(edited)
				})

				It("takes an older writer's edit of policies.resources", func() {
					spoke, _ := older(convertUp(both, `{"requests":{"memory":"1Gi"}}`))
					edited := edit(spoke, func(spec map[string]any) {
						resources := spec["policies"].(map[string]any)["resources"].(map[string]any)
						resources["requests"].(map[string]any)["memory"] = "2Gi"
					})
					Expect(bytes(edited.Spec.Resources.Requests.Memory)).To(Equal("2Gi"))
					expectStable(edited)
				})
			})

			It("promotes ConfigSpec shares into fixed class shares and round trips them", func() {
				fixed := func(level vmopv1.SharesLevel, count *int32) *vmopv1.VirtualMachineClassSharesPolicy {
					p := &vmopv1.VirtualMachineClassSharesPolicy{
						Level: &vmopv1.EnumPolicy{Default: ptrTo(string(level)), Allowed: &[]string{string(level)}},
					}
					if count != nil {
						p.Value = &vmopv1.SharesValueRange{Min: count, Max: count, Default: count}
					}
					return p
				}
				for _, tc := range []struct {
					name       string
					configSpec string
					raw        string
					cpu, mem   *vmopv1.VirtualMachineClassSharesPolicy
				}{
					{
						name:       "preset levels, with a count dropped",
						configSpec: `{"cpuAllocation":{"reservation":10,"shares":{"level":"high"}},"memoryAllocation":{"shares":{"level":"normal","shares":1000}}}`,
						raw:        `{"cpuAllocation":{},"memoryAllocation":{}}`,
						cpu:        fixed(vmopv1.SharesLevelHigh, nil),
						mem:        fixed(vmopv1.SharesLevelNormal, nil),
					},
					{
						name:       "custom with a count",
						configSpec: `{"cpuAllocation":{"shares":{"level":"custom","shares":4000}},"memoryAllocation":{"shares":{"level":"low"}}}`,
						raw:        `{"cpuAllocation":{},"memoryAllocation":{}}`,
						cpu:        fixed(vmopv1.SharesLevelCustom, ptr.To[int32](4000)),
						mem:        fixed(vmopv1.SharesLevelLow, nil),
					},
				} {
					spoke := version.newSpoke()
					Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"cpus":2,"memory":"4Gi"},"configSpec":`+tc.configSpec+`}}`), spoke)).To(Succeed())
					var hub vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&hub)).To(Succeed(), tc.name)
					Expect(hub.Spec.Resources.Shares).NotTo(BeNil(), tc.name)
					Expect(hub.Spec.Resources.Shares.CPU).To(Equal(tc.cpu), tc.name)
					Expect(hub.Spec.Resources.Shares.Memory).To(Equal(tc.mem), tc.name)
					Expect(hub.Spec.ConfigSpec).To(MatchJSON(tc.raw), tc.name)

					// Down-conversion renders the shares into the ConfigSpec.
					older := version.newSpoke()
					Expect(older.ConvertFrom(&hub)).To(Succeed())
					body, err := json.Marshal(older)
					Expect(err).NotTo(HaveOccurred())
					Expect(string(body)).To(ContainSubstring(`"shares"`), tc.name)

					var again vmopv1.VirtualMachineClass
					Expect(older.ConvertTo(&again)).To(Succeed())
					// Rendering the shares into the ConfigSpec adds its type name,
					// which carries no setting.
					Expect(strings.ReplaceAll(string(again.Spec.ConfigSpec), `"_typeName":"VirtualMachineConfigSpec",`, "")).
						To(Equal(string(hub.Spec.ConfigSpec)), tc.name)
					Expect(again.Spec.Resources).To(Equal(hub.Spec.Resources), tc.name)
				}
			})

			It("leaves ConfigSpec shares raw when policies.resources sets the resource, which keeps Normal", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"cpus":2,"memory":"4Gi"},"policies":{"resources":{"requests":{"memory":"1Gi"},"limits":{"cpu":"2"}}},"configSpec":{"cpuAllocation":{"shares":{"level":"high"}},"memoryAllocation":{"shares":{"level":"high"}}}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.Resources.Shares).To(BeNil())
				// policies.resources replaces each allocation, so neither stays
				// in the hub ConfigSpec, and an older API still reads both.
				Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec"}`))
				older := version.newSpoke()
				Expect(older.ConvertFrom(&hub)).To(Succeed())
				body, err := json.Marshal(older)
				Expect(err).NotTo(HaveOccurred())
				Expect(string(body)).To(ContainSubstring(`"shares":{"level":"high"}`))
			})

			It("promotes only the resource policies.resources leaves unset", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"cpus":2,"memory":"4Gi"},"policies":{"resources":{"requests":{"memory":"1Gi"}}},"configSpec":{"cpuAllocation":{"shares":{"level":"high"}},"memoryAllocation":{"shares":{"level":"high"}}}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.Resources.Shares.CPU.Level.Default).To(HaveValue(Equal(string(vmopv1.SharesLevelHigh))))
				Expect(hub.Spec.Resources.Shares.Memory).To(BeNil())
				Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","cpuAllocation":{}}`))
			})

			It("keeps shares that a v1alpha6 class holds in its ConfigSpec", func() {
				raw := `{"_typeName":"VirtualMachineConfigSpec",` +
					`"cpuAllocation":{"shares":{"level":"high","shares":0}},` +
					`"memoryAllocation":{"shares":{"level":"custom","shares":4000}}}`
				hub := &vmopv1.VirtualMachineClass{}
				hub.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
				hub.Spec.ConfigSpec = json.RawMessage(raw)

				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub.DeepCopy())).To(Succeed())
				again := &vmopv1.VirtualMachineClass{}
				Expect(spoke.ConvertTo(again)).To(Succeed())
				Expect(again.Spec.ConfigSpec).To(MatchJSON(raw))
				Expect(again.Spec.Resources.Shares).To(BeNil())
			})

			It("leaves a ConfigSpec shares value it cannot express raw", func() {
				for _, raw := range []string{
					`{"level":"bogus"}`,
					`{"level":"custom"}`,
					`{"level":"custom","shares":0}`,
				} {
					spoke := version.newSpoke()
					Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"cpus":2,"memory":"4Gi"},"configSpec":{"cpuAllocation":{"shares":`+raw+`}}}}`), spoke)).To(Succeed())
					var hub vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&hub)).To(Succeed(), raw)
					Expect(hub.Spec.Resources.Shares).To(BeNil(), raw)
					Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"cpuAllocation":{"shares":`+raw+`}}`), raw)
				}
			})

			// A v1alpha5 VM has none of these fields, so the class was the only
			// source of a value and a VM of an upgraded class cannot change it.
			It("promotes raw-only presets as fixed policies a VM value cannot override", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"cpus":4,"memory":"4Gi"},"configSpec":{"cpuHotAddEnabled":true,"nestedHVEnabled":false,"numCoresPerSocket":2,"latencySensitivity":{"level":"high"},"simultaneousThreads":2}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.CPUAdvanced.HotAddEnabled).To(Equal(&vmopv1.BoolPolicy{Default: ptr.To(true), AllowOverride: ptr.To(false)}))
				Expect(hub.Spec.CPUAdvanced.NestedHardwareVirtualizationEnabled).To(Equal(&vmopv1.BoolPolicy{Default: ptr.To(false), AllowOverride: ptr.To(false)}))
				Expect(hub.Spec.CPUAdvanced.Topology.CoresPerSocket).To(Equal(&vmopv1.IntRange{Min: ptr.To(int32(2)), Max: ptr.To(int32(2)), Default: ptr.To(int32(2))}))
				Expect(hub.Spec.CPUAdvanced.LatencySensitivity).To(Equal(&vmopv1.EnumPolicy{
					Default: ptr.To("HighWithHyperthreading"),
					Allowed: &[]string{"HighWithHyperthreading"},
				}))
			})

			// editSpoke applies an older writer's edit to the spoke's JSON.
			editSpoke := func(spoke ctrlconversion.Convertible, edit func(spec map[string]any)) ctrlconversion.Convertible {
				GinkgoHelper()
				body, err := json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				var obj map[string]any
				Expect(json.Unmarshal(body, &obj)).To(Succeed())
				edit(obj["spec"].(map[string]any))
				body, err = json.Marshal(obj)
				Expect(err).NotTo(HaveOccurred())
				edited := version.newSpoke()
				Expect(json.Unmarshal(body, edited)).To(Succeed())
				return edited
			}
			editConfigSpec := func(spec map[string]any, edit func(cs map[string]any)) {
				cs, _ := spec["configSpec"].(map[string]any)
				if cs == nil {
					cs = map[string]any{}
				}
				edit(cs)
				spec["configSpec"] = cs
			}

			It("keeps the preserved governance when an older writer changes only the default", func() {
				yes, no := true, false
				hub := classWithPolicies()
				hub.Spec.CPU = vmopv1.FixedClassResource(resource.MustParse("4"))
				hub.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
					HotAddEnabled: &vmopv1.BoolPolicy{Default: &yes, AllowOverride: &no},
					Topology: &vmopv1.VirtualMachineClassCPUTopologySpec{
						CoresPerSocket: &vmopv1.IntRange{Min: ptr.To(int32(1)), Max: ptr.To(int32(4)), Default: ptr.To(int32(2))},
					},
				}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())

				// A no-op write restores everything.
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(apiequality.Semantic.DeepEqual(restored.Spec, hub.Spec)).To(BeTrue())

				// A write of false keeps the lock and takes only the default; a
				// cores per socket inside the bounds keeps them.
				edited := editSpoke(spoke, func(spec map[string]any) {
					editConfigSpec(spec, func(cs map[string]any) {
						cs["cpuHotAddEnabled"] = false
						cs["numCoresPerSocket"] = 3
					})
				})
				Expect(edited.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.CPUAdvanced.HotAddEnabled).To(Equal(&vmopv1.BoolPolicy{Default: &no, AllowOverride: &no}))
				Expect(restored.Spec.CPUAdvanced.Topology.CoresPerSocket).To(Equal(
					&vmopv1.IntRange{Min: ptr.To(int32(1)), Max: ptr.To(int32(4)), Default: ptr.To(int32(3))}))

				// A value outside the bounds replaces the policy with the older
				// writer's value, as an edited resource does.
				edited = editSpoke(spoke, func(spec map[string]any) {
					editConfigSpec(spec, func(cs map[string]any) { cs["numCoresPerSocket"] = 8 })
				})
				Expect(edited.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.CPUAdvanced.Topology.CoresPerSocket).To(Equal(vmopv1.FixedClassInt(8)))
				Expect(restored.Spec.CPUAdvanced.HotAddEnabled).To(Equal(hub.Spec.CPUAdvanced.HotAddEnabled))
			})

			It("derives the node count from the raw cores per NUMA node and the new CPU count", func() {
				hub := classWithPolicies()
				hub.Spec.CPU = vmopv1.FixedClassResource(resource.MustParse("4"))
				hub.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
					Topology: &vmopv1.VirtualMachineClassCPUTopologySpec{
						CoresPerSocket: vmopv1.FixedClassInt(2),
						VNUMANodeCount: &vmopv1.IntRange{Min: ptr.To(int32(1)), Max: ptr.To(int32(4)), Default: ptr.To(int32(2))},
					},
				}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())

				for _, tc := range []struct{ cpus, nodes int32 }{{6, 3}, {8, 4}} {
					edited := editSpoke(spoke, func(spec map[string]any) {
						spec["hardware"].(map[string]any)["cpus"] = tc.cpus
					})
					var restored vmopv1.VirtualMachineClass
					Expect(edited.ConvertTo(&restored)).To(Succeed())
					Expect(restored.Spec.CPU.Default.Value()).To(BeEquivalentTo(tc.cpus))
					// The preserved bounds stay, and the derived count is the default.
					Expect(restored.Spec.CPUAdvanced.Topology.VNUMANodeCount).To(Equal(
						&vmopv1.IntRange{Min: ptr.To(int32(1)), Max: ptr.To(int32(4)), Default: ptr.To(tc.nodes)}))
					Expect(restored.Spec.CPUAdvanced.Topology.CoresPerSocket).To(Equal(hub.Spec.CPUAdvanced.Topology.CoresPerSocket))

					// The older view reads back the cores per NUMA node the writer kept.
					older := version.newSpoke()
					Expect(older.ConvertFrom(&restored)).To(Succeed())
					body, err := json.Marshal(older)
					Expect(err).NotTo(HaveOccurred())
					var view struct {
						Spec struct {
							ConfigSpec struct {
								VirtualNuma struct {
									CoresPerNumaNode int32 `json:"coresPerNumaNode"`
								} `json:"virtualNuma"`
							} `json:"configSpec"`
						} `json:"spec"`
					}
					Expect(json.Unmarshal(body, &view)).To(Succeed())
					Expect(view.Spec.ConfigSpec.VirtualNuma.CoresPerNumaNode).To(Equal(int32(2)))
				}
			})

			It("up-converts a ConfigSpec left with only a type name to no ConfigSpec", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{"spec":{"configSpec":{"_typeName":"VirtualMachineConfigSpec","cpuHotAddEnabled":true}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.CPUAdvanced.HotAddEnabled.Default).To(HaveValue(BeTrue()))
				Expect(hub.Spec.ConfigSpec).To(BeEmpty())
			})

			// rawOnlyClass is a class stored at v1alpha6 with raw-only presets, read
			// through the older version, which carries the raw configSpec in the
			// conversion annotation.
			rawOnlyClass := func() *vmopv1.VirtualMachineClass {
				hub := classWithPolicies()
				hub.Spec.CPU = vmopv1.FixedClassResource(resource.MustParse("2"))
				hub.Spec.CPUAdvanced = nil
				hub.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","cpuHotAddEnabled":false,"numCPUs":2,"numCoresPerSocket":2}`)
				return hub
			}
			// expectOneCopy checks that each setting is typed or raw, never both
			// and never neither.
			expectOneCopy := func(spec vmopv1.VirtualMachineClassSpec, hotAdd *bool, coresPerSocket *int32) {
				GinkgoHelper()
				var raw map[string]any
				if len(spec.ConfigSpec) > 0 {
					Expect(json.Unmarshal(spec.ConfigSpec, &raw)).To(Succeed())
				}
				typedHotAdd := spec.CPUAdvanced != nil && vmopv1.ClassBoolDefault(spec.CPUAdvanced.HotAddEnabled) != nil
				typedCores := spec.CPUAdvanced != nil && spec.CPUAdvanced.Topology != nil &&
					vmopv1.ClassIntDefault(spec.CPUAdvanced.Topology.CoresPerSocket) != nil
				if hotAdd == nil {
					Expect(typedHotAdd).To(BeFalse())
					Expect(raw).NotTo(HaveKey("cpuHotAddEnabled"))
				} else if typedHotAdd {
					Expect(*vmopv1.ClassBoolDefault(spec.CPUAdvanced.HotAddEnabled)).To(Equal(*hotAdd))
					Expect(raw).NotTo(HaveKey("cpuHotAddEnabled"), "hot add is both typed and raw")
				} else {
					Expect(raw).To(HaveKeyWithValue("cpuHotAddEnabled", *hotAdd), "hot add is in neither")
				}
				if coresPerSocket == nil {
					Expect(typedCores).To(BeFalse())
					Expect(raw).NotTo(HaveKey("numCoresPerSocket"))
				} else if typedCores {
					Expect(*vmopv1.ClassIntDefault(spec.CPUAdvanced.Topology.CoresPerSocket)).To(Equal(*coresPerSocket))
					Expect(raw).NotTo(HaveKey("numCoresPerSocket"), "cores per socket is both typed and raw")
				} else {
					Expect(raw).To(HaveKeyWithValue("numCoresPerSocket", BeEquivalentTo(*coresPerSocket)), "cores per socket is in neither")
				}
			}

			// The older-writer matrix. A class that holds its compute presets in
			// the raw ConfigSpec (or typed governance next to raw keys) is read
			// through this version, edited the ways an older client can, and
			// written back. Whatever the edit, the result must be a class the
			// provider can render, the writer's edit is what an older client
			// reads afterwards, and no setting is both a typed policy and a raw
			// key.
			type computeKey struct {
				path []string
				flip func(old any) any
				// typed reports whether the class holds the setting as a typed
				// policy.
				typed func(spec vmopv1.VirtualMachineClassSpec) bool
			}
			flipBool := func(old any) any { return !old.(bool) }
			halve := func(old any) any {
				if v := old.(float64); v > 1 {
					return v / 2
				}
				return old.(float64) + 1
			}
			cpuTyped := func(f func(c *vmopv1.VirtualMachineClassCPUAdvancedPolicy) bool) func(vmopv1.VirtualMachineClassSpec) bool {
				return func(s vmopv1.VirtualMachineClassSpec) bool { return s.CPUAdvanced != nil && f(s.CPUAdvanced) }
			}
			topologyTyped := func(f func(t *vmopv1.VirtualMachineClassCPUTopologySpec) bool) func(vmopv1.VirtualMachineClassSpec) bool {
				return cpuTyped(func(c *vmopv1.VirtualMachineClassCPUAdvancedPolicy) bool { return c.Topology != nil && f(c.Topology) })
			}
			computeKeys := []computeKey{
				{[]string{"cpuHotAddEnabled"}, flipBool, cpuTyped(func(c *vmopv1.VirtualMachineClassCPUAdvancedPolicy) bool {
					return vmopv1.ClassBoolDefault(c.HotAddEnabled) != nil
				})},
				{[]string{"flags", "vvtdEnabled"}, flipBool, cpuTyped(func(c *vmopv1.VirtualMachineClassCPUAdvancedPolicy) bool {
					return vmopv1.ClassBoolDefault(c.IOMMUEnabled) != nil
				})},
				{[]string{"nestedHVEnabled"}, flipBool, cpuTyped(func(c *vmopv1.VirtualMachineClassCPUAdvancedPolicy) bool {
					return vmopv1.ClassBoolDefault(c.NestedHardwareVirtualizationEnabled) != nil
				})},
				{[]string{"vPMCEnabled"}, flipBool, cpuTyped(func(c *vmopv1.VirtualMachineClassCPUAdvancedPolicy) bool {
					return vmopv1.ClassBoolDefault(c.PerformanceCountersEnabled) != nil
				})},
				{[]string{"memoryHotAddEnabled"}, flipBool, func(s vmopv1.VirtualMachineClassSpec) bool {
					return s.MemoryAdvanced != nil && vmopv1.ClassBoolDefault(s.MemoryAdvanced.HotAddEnabled) != nil
				}},
				{[]string{"numCoresPerSocket"}, halve, topologyTyped(func(t *vmopv1.VirtualMachineClassCPUTopologySpec) bool {
					return vmopv1.ClassIntDefault(t.CoresPerSocket) != nil
				})},
				{[]string{"virtualNuma", "coresPerNumaNode"}, halve, topologyTyped(func(t *vmopv1.VirtualMachineClassCPUTopologySpec) bool {
					return vmopv1.ClassIntDefault(t.VNUMANodeCount) != nil
				})},
				{[]string{"latencySensitivity", "level"}, func(old any) any {
					if old == "high" {
						return "normal"
					}
					return "high"
				}, cpuTyped(func(c *vmopv1.VirtualMachineClassCPUAdvancedPolicy) bool {
					return vmopv1.ClassEnumDefault(c.LatencySensitivity) != nil
				})},
			}
			getPath := func(m map[string]any, path []string) (any, bool) {
				for i, p := range path {
					v, ok := m[p]
					if !ok {
						return nil, false
					}
					if i == len(path)-1 {
						return v, true
					}
					if m, ok = v.(map[string]any); !ok {
						return nil, false
					}
				}
				return nil, false
			}
			setPath := func(m map[string]any, path []string, value any) {
				for _, p := range path[:len(path)-1] {
					child, ok := m[p].(map[string]any)
					if !ok {
						child = map[string]any{}
						m[p] = child
					}
					m = child
				}
				m[path[len(path)-1]] = value
			}
			deletePath := func(m map[string]any, path []string) {
				if len(path) == 1 {
					delete(m, path[0])
					return
				}
				if child, ok := m[path[0]].(map[string]any); ok {
					delete(child, path[1])
					if len(child) == 0 {
						delete(m, path[0])
					}
				}
			}
			// olderView is the ConfigSpec and CPU count an older client reads
			// from a v1alpha6 class.
			olderView := func(hub *vmopv1.VirtualMachineClass) (map[string]any, float64) {
				GinkgoHelper()
				view := version.newSpoke()
				Expect(view.ConvertFrom(hub)).To(Succeed())
				body, err := json.Marshal(view)
				Expect(err).NotTo(HaveOccurred())
				var obj map[string]any
				Expect(json.Unmarshal(body, &obj)).To(Succeed())
				spec := obj["spec"].(map[string]any)
				cs, _ := spec["configSpec"].(map[string]any)
				if cs == nil {
					cs = map[string]any{}
				}
				cpus, _ := spec["hardware"].(map[string]any)["cpus"].(float64)
				return cs, cpus
			}
			expectComputeInvariants := func(out *vmopv1.VirtualMachineClass, edited ctrlconversion.Convertible) {
				GinkgoHelper()

				// The provider and the class hash can render the class.
				_, err := vmopv1.ProjectClassConfigSpec(&out.Spec)
				Expect(err).NotTo(HaveOccurred(), "the converted class cannot be projected")
				if cpu := out.Spec.CPUAdvanced; cpu != nil && cpu.Topology != nil {
					if nodes := vmopv1.ClassIntDefault(cpu.Topology.VNUMANodeCount); nodes != nil && *nodes > 0 {
						cores := vmopv1.ClassIntDefault(cpu.Topology.CoresPerSocket)
						Expect(cores).NotTo(BeNil(), "a positive vnumaNodeCount default needs a coresPerSocket default")
						Expect(*cores).To(BeNumerically(">", 0))
					}
				}

				// What the writer sent is what an older client reads next.
				body, err := json.Marshal(edited)
				Expect(err).NotTo(HaveOccurred())
				var obj map[string]any
				Expect(json.Unmarshal(body, &obj)).To(Succeed())
				want, _ := obj["spec"].(map[string]any)["configSpec"].(map[string]any)
				if want == nil {
					want = map[string]any{}
				}
				wantCPUs, _ := obj["spec"].(map[string]any)["hardware"].(map[string]any)["cpus"].(float64)
				got, gotCPUs := olderView(out)
				Expect(gotCPUs).To(Equal(wantCPUs))
				var raw map[string]any
				if len(out.Spec.ConfigSpec) > 0 {
					Expect(json.Unmarshal(out.Spec.ConfigSpec, &raw)).To(Succeed())
				}
				for _, key := range computeKeys {
					name := strings.Join(key.path, ".")
					wantValue, wantOK := getPath(want, key.path)
					gotValue, gotOK := getPath(got, key.path)
					Expect(gotOK).To(Equal(wantOK), name+" presence in the older view")
					if wantOK {
						Expect(gotValue).To(Equal(wantValue), name+" in the older view")
					}
					// A setting is typed or raw, never both.
					if _, inRaw := getPath(raw, key.path); inRaw {
						Expect(key.typed(out.Spec)).To(BeFalse(), name+" is both a typed policy and a raw ConfigSpec key")
					}
				}
			}
			computeBase := func(cs string) *vmopv1.VirtualMachineClass {
				hub := classWithPolicies()
				hub.Spec.CPU = vmopv1.FixedClassResource(resource.MustParse("8"))
				hub.Spec.CPUAdvanced = nil
				hub.Spec.ConfigSpec = []byte(cs)
				return hub
			}
			// upgrade is what up-conversion stores for a legacy class: the older
			// API's raw presets promoted to fixed typed policies.
			upgrade := func(legacy *vmopv1.VirtualMachineClass) *vmopv1.VirtualMachineClass {
				GinkgoHelper()
				old := version.newSpoke()
				Expect(old.ConvertFrom(legacy)).To(Succeed())
				stored := &vmopv1.VirtualMachineClass{}
				Expect(old.ConvertTo(stored)).To(Succeed())
				return stored
			}
			// governanceOnly holds typed policies that have no default of their own.
			governanceOnly := func() *vmopv1.VirtualMachineClass {
				allow := true
				hub := computeBase(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":8,"annotation":"a"}`)
				hub.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
					HotAddEnabled:                       &vmopv1.BoolPolicy{AllowOverride: &allow},
					NestedHardwareVirtualizationEnabled: &vmopv1.BoolPolicy{},
				}
				return hub
			}
			for _, base := range []struct {
				name string
				hub  func() *vmopv1.VirtualMachineClass
			}{
				{"booleans", func() *vmopv1.VirtualMachineClass {
					return upgrade(computeBase(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":8,"annotation":"a","cpuHotAddEnabled":true,"cpuHotRemoveEnabled":false,"flags":{"vvtdEnabled":false},"nestedHVEnabled":true,"vPMCEnabled":false,"memoryHotAddEnabled":true}`))
				}},
				{"topology", func() *vmopv1.VirtualMachineClass {
					return upgrade(computeBase(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":8,"annotation":"a","numCoresPerSocket":2,"virtualNuma":{"coresPerNumaNode":4}}`))
				}},
				{"cores per socket only", func() *vmopv1.VirtualMachineClass {
					return upgrade(computeBase(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":8,"annotation":"a","numCoresPerSocket":4}`))
				}},
				{"latency with hyperthreading", func() *vmopv1.VirtualMachineClass {
					return upgrade(computeBase(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":8,"annotation":"a","latencySensitivity":{"level":"high"},"simultaneousThreads":2}`))
				}},
				{"latency normal", func() *vmopv1.VirtualMachineClass {
					return upgrade(computeBase(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":8,"annotation":"a","latencySensitivity":{"level":"normal"}}`))
				}},
				{"everything", func() *vmopv1.VirtualMachineClass {
					return upgrade(computeBase(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":8,"annotation":"a","cpuHotAddEnabled":true,"cpuHotRemoveEnabled":false,"flags":{"vvtdEnabled":false},"nestedHVEnabled":true,"vPMCEnabled":false,"memoryHotAddEnabled":true,"numCoresPerSocket":2,"virtualNuma":{"coresPerNumaNode":4},"latencySensitivity":{"level":"high"},"simultaneousThreads":2}`))
				}},
				{"governance only", governanceOnly},
			} {
				// Each edit is applied to the older client's view of the class.
				type computeEdit struct {
					name string
					do   func(spec map[string]any)
				}
				edits := []computeEdit{
					{"no edit", nil},
					{"an unrelated key", func(spec map[string]any) {
						editConfigSpec(spec, func(cs map[string]any) { cs["annotation"] = "edited" })
					}},
					{"the CPU count", func(spec map[string]any) {
						spec["hardware"].(map[string]any)["cpus"] = 16
						editConfigSpec(spec, func(cs map[string]any) { cs["numCPUs"] = 16 })
					}},
					{"the CPU count and nothing in the ConfigSpec", func(spec map[string]any) {
						spec["hardware"].(map[string]any)["cpus"] = 16
					}},
					{"the CPU count to one that no longer divides", func(spec map[string]any) {
						spec["hardware"].(map[string]any)["cpus"] = 6
						editConfigSpec(spec, func(cs map[string]any) { cs["numCPUs"] = 6 })
					}},
					{"every compute key", func(spec map[string]any) {
						editConfigSpec(spec, func(cs map[string]any) {
							for _, key := range computeKeys {
								if old, ok := getPath(cs, key.path); ok {
									setPath(cs, key.path, key.flip(old))
								}
							}
						})
					}},
					{"every compute key and an unrelated key", func(spec map[string]any) {
						editConfigSpec(spec, func(cs map[string]any) {
							cs["annotation"] = "edited"
							for _, key := range computeKeys {
								if old, ok := getPath(cs, key.path); ok {
									setPath(cs, key.path, key.flip(old))
								}
							}
						})
					}},
					{"every compute key removed", func(spec map[string]any) {
						editConfigSpec(spec, func(cs map[string]any) {
							for _, key := range computeKeys {
								deletePath(cs, key.path)
							}
						})
					}},
				}
				for _, key := range computeKeys {
					edits = append(edits,
						computeEdit{"changing " + strings.Join(key.path, "."), func(spec map[string]any) {
							editConfigSpec(spec, func(cs map[string]any) {
								if old, ok := getPath(cs, key.path); ok {
									setPath(cs, key.path, key.flip(old))
								}
							})
						}},
						computeEdit{"changing " + strings.Join(key.path, ".") + " and the CPU count", func(spec map[string]any) {
							spec["hardware"].(map[string]any)["cpus"] = 16
							editConfigSpec(spec, func(cs map[string]any) {
								cs["numCPUs"] = 16
								if old, ok := getPath(cs, key.path); ok {
									setPath(cs, key.path, key.flip(old))
								}
							})
						}},
						computeEdit{"removing " + strings.Join(key.path, "."), func(spec map[string]any) {
							editConfigSpec(spec, func(cs map[string]any) { deletePath(cs, key.path) })
						}},
					)
				}
				for _, edit := range edits {
					It("keeps the writer's edit and one copy of each setting: "+base.name+", "+edit.name, func() {
						hub := base.hub()
						spoke := version.newSpoke()
						Expect(spoke.ConvertFrom(hub)).To(Succeed())
						edited := spoke
						if edit.do != nil {
							edited = editSpoke(spoke, edit.do)
						}
						var out vmopv1.VirtualMachineClass
						Expect(edited.ConvertTo(&out)).To(Succeed())
						expectComputeInvariants(&out, edited)
						if edit.do == nil {
							// A no-op write must give back the class as stored.
							gotSpec, wantSpec := out.Spec.DeepCopy(), hub.Spec.DeepCopy()
							if len(wantSpec.ConfigSpec) == 0 {
								Expect(gotSpec.ConfigSpec).To(BeEmpty())
							} else {
								Expect(string(gotSpec.ConfigSpec)).To(MatchJSON(string(wantSpec.ConfigSpec)))
							}
							gotSpec.ConfigSpec, wantSpec.ConfigSpec = nil, nil
							Expect(apiequality.Semantic.DeepEqual(gotSpec, wantSpec)).To(BeTrue(), "a no-op write must restore the class as stored")
						}
					})
				}
			}

			// A raw-only class with both cores per socket and cores per NUMA
			// node must stay projectable after an older client changes either
			// the node size or the CPU count: a typed node count needs a typed
			// cores per socket.
			It("keeps cores per socket typed when an older client changes cores per NUMA node", func() {
				hub := computeBase(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":8,"numCoresPerSocket":2,"virtualNuma":{"coresPerNumaNode":4}}`)
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				edited := editSpoke(spoke, func(spec map[string]any) {
					editConfigSpec(spec, func(cs map[string]any) { cs["virtualNuma"] = map[string]any{"coresPerNumaNode": 2} })
				})
				var out vmopv1.VirtualMachineClass
				Expect(edited.ConvertTo(&out)).To(Succeed())
				Expect(vmopv1.ClassIntDefault(out.Spec.CPUAdvanced.Topology.CoresPerSocket)).To(HaveValue(BeEquivalentTo(2)))
				Expect(vmopv1.ClassIntDefault(out.Spec.CPUAdvanced.Topology.VNUMANodeCount)).To(HaveValue(BeEquivalentTo(4)))
				Expect(string(out.Spec.ConfigSpec)).NotTo(ContainSubstring("numCoresPerSocket"))
				_, err := vmopv1.ProjectClassConfigSpec(&out.Spec)
				Expect(err).NotTo(HaveOccurred())
			})

			It("keeps cores per socket typed when an older client changes the CPU count of a NUMA class", func() {
				hub := computeBase(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":8,"numCoresPerSocket":2,"virtualNuma":{"coresPerNumaNode":4}}`)
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				edited := editSpoke(spoke, func(spec map[string]any) {
					spec["hardware"].(map[string]any)["cpus"] = 16
					editConfigSpec(spec, func(cs map[string]any) { cs["numCPUs"] = 16 })
				})
				var out vmopv1.VirtualMachineClass
				Expect(edited.ConvertTo(&out)).To(Succeed())
				Expect(vmopv1.ClassIntDefault(out.Spec.CPUAdvanced.Topology.CoresPerSocket)).To(HaveValue(BeEquivalentTo(2)))
				Expect(vmopv1.ClassIntDefault(out.Spec.CPUAdvanced.Topology.VNUMANodeCount)).To(HaveValue(BeEquivalentTo(4)))
				_, err := vmopv1.ProjectClassConfigSpec(&out.Spec)
				Expect(err).NotTo(HaveOccurred())
			})

			// A typed policy that has no default of its own (governance only) gets
			// the default an older writer adds as a raw key, and keeps its governance.
			It("takes the default an older client adds next to a governance-only policy", func() {
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(governanceOnly())).To(Succeed())
				edited := editSpoke(spoke, func(spec map[string]any) {
					editConfigSpec(spec, func(cs map[string]any) { cs["cpuHotAddEnabled"] = false })
				})
				var out vmopv1.VirtualMachineClass
				Expect(edited.ConvertTo(&out)).To(Succeed())
				Expect(vmopv1.ClassBoolDefault(out.Spec.CPUAdvanced.HotAddEnabled)).To(HaveValue(BeFalse()))
				Expect(out.Spec.CPUAdvanced.HotAddEnabled.AllowOverride).To(HaveValue(BeTrue()), "the preserved governance stays")
				Expect(string(out.Spec.ConfigSpec)).NotTo(ContainSubstring("cpuHotAddEnabled"))
			})

			It("keeps a governance-only policy when an older client edits an unrelated key", func() {
				hub := governanceOnly()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				edited := editSpoke(spoke, func(spec map[string]any) {
					editConfigSpec(spec, func(cs map[string]any) { cs["annotation"] = "edited" })
				})
				var out vmopv1.VirtualMachineClass
				Expect(edited.ConvertTo(&out)).To(Succeed())
				Expect(out.Spec.CPUAdvanced).To(Equal(hub.Spec.CPUAdvanced))
				Expect(string(out.Spec.ConfigSpec)).To(ContainSubstring(`"annotation":"edited"`))
			})

			It("keeps raw-only presets when an older client changes the CPU count", func() {
				hub := rawOnlyClass()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())

				edited := editSpoke(spoke, func(spec map[string]any) {
					spec["hardware"].(map[string]any)["cpus"] = 4
					editConfigSpec(spec, func(cs map[string]any) { cs["numCPUs"] = 4 })
				})
				var restored vmopv1.VirtualMachineClass
				Expect(edited.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.CPU.Default.Value()).To(BeEquivalentTo(4))
				expectOneCopy(restored.Spec, ptr.To(false), ptr.To(int32(2)))
				Expect(string(restored.Spec.ConfigSpec)).To(ContainSubstring(`"numCPUs":4`))
			})

			It("does not leave two copies when an older client flips a promoted value", func() {
				hub := rawOnlyClass()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())

				edited := editSpoke(spoke, func(spec map[string]any) {
					editConfigSpec(spec, func(cs map[string]any) { cs["cpuHotAddEnabled"] = true })
				})
				var restored vmopv1.VirtualMachineClass
				Expect(edited.ConvertTo(&restored)).To(Succeed())
				expectOneCopy(restored.Spec, ptr.To(true), ptr.To(int32(2)))
			})

			It("does not bring back a promoted value an older client removed", func() {
				hub := rawOnlyClass()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())

				edited := editSpoke(spoke, func(spec map[string]any) {
					editConfigSpec(spec, func(cs map[string]any) { delete(cs, "cpuHotAddEnabled") })
				})
				var restored vmopv1.VirtualMachineClass
				Expect(edited.ConvertTo(&restored)).To(Succeed())
				expectOneCopy(restored.Spec, nil, ptr.To(int32(2)))
			})

			It("keeps raw-only presets when an older client edits an unrelated key", func() {
				hub := rawOnlyClass()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())

				edited := editSpoke(spoke, func(spec map[string]any) {
					editConfigSpec(spec, func(cs map[string]any) { cs["annotation"] = "edited" })
				})
				var restored vmopv1.VirtualMachineClass
				Expect(edited.ConvertTo(&restored)).To(Succeed())
				expectOneCopy(restored.Spec, ptr.To(false), ptr.To(int32(2)))
				Expect(string(restored.Spec.ConfigSpec)).To(ContainSubstring(`"annotation":"edited"`))
			})

			It("promotes raw-only presets, and only them, on a no-op older write", func() {
				hub := rawOnlyClass()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				expectOneCopy(restored.Spec, ptr.To(false), ptr.To(int32(2)))
				Expect(restored.Spec.CPUAdvanced.HotAddEnabled).To(Equal(vmopv1.FixedClassBool(false)))
				Expect(restored.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":2}`))
			})

			It("leaves a raw simultaneousThreads of 1 raw and does not own it on restore", func() {
				hub := classWithPolicies()
				hub.Spec.CPUAdvanced = nil
				hub.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","latencySensitivity":{"level":"high"},"simultaneousThreads":1}`)
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())

				// A no-op write promotes the level and leaves the raw 1 alone.
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.CPUAdvanced.LatencySensitivity.Default).To(HaveValue(Equal("High")))
				Expect(string(restored.Spec.ConfigSpec)).To(ContainSubstring(`"simultaneousThreads":1`))
				Expect(string(restored.Spec.ConfigSpec)).NotTo(ContainSubstring("latencySensitivity"))

				// Promotion keeps the raw 1, so what reaches vSphere is what main sent.
				fromSpoke := editSpoke(spoke, func(spec map[string]any) {
					editConfigSpec(spec, func(cs map[string]any) { cs["annotation"] = "edited" })
				})
				Expect(fromSpoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.CPUAdvanced.LatencySensitivity.Default).To(HaveValue(Equal("High")))
				Expect(string(restored.Spec.ConfigSpec)).To(ContainSubstring(`"simultaneousThreads":1`))
				Expect(string(restored.Spec.ConfigSpec)).NotTo(ContainSubstring("latencySensitivity"))

				// An older writer that changes the level takes it out of the
				// restored raw, and the raw 1 stays.
				flipped := editSpoke(spoke, func(spec map[string]any) {
					editConfigSpec(spec, func(cs map[string]any) {
						cs["latencySensitivity"] = map[string]any{"level": "normal"}
					})
				})
				Expect(flipped.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.CPUAdvanced.LatencySensitivity.Default).To(HaveValue(Equal("Normal")))
				Expect(string(restored.Spec.ConfigSpec)).To(ContainSubstring(`"simultaneousThreads":1`))
				Expect(string(restored.Spec.ConfigSpec)).NotTo(ContainSubstring("latencySensitivity"))
			})

			// Typed policies the preserved class holds, next to a raw-only preset,
			// must both survive an older write that changes another raw key.
			It("keeps preserved typed presets and promotes raw-only ones when an older client edits numCPUs", func() {
				for _, tc := range []struct {
					name   string
					typed  func(spec *vmopv1.VirtualMachineClassSpec)
					assert func(spec vmopv1.VirtualMachineClassSpec)
				}{
					{
						name: "cpu flag",
						typed: func(spec *vmopv1.VirtualMachineClassSpec) {
							spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(true)}
						},
						assert: func(spec vmopv1.VirtualMachineClassSpec) {
							Expect(vmopv1.ClassBoolDefault(spec.CPUAdvanced.HotAddEnabled)).To(HaveValue(BeTrue()))
							Expect(spec.CPUAdvanced.HotAddEnabled.AllowOverride).To(HaveValue(BeFalse()), "the preserved policy is kept")
						},
					},
					{
						name: "topology",
						typed: func(spec *vmopv1.VirtualMachineClassSpec) {
							spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
								Topology: &vmopv1.VirtualMachineClassCPUTopologySpec{CoresPerSocket: vmopv1.FixedClassInt(2)},
							}
						},
						assert: func(spec vmopv1.VirtualMachineClassSpec) {
							Expect(spec.CPUAdvanced.Topology).NotTo(BeNil())
							Expect(vmopv1.ClassIntDefault(spec.CPUAdvanced.Topology.CoresPerSocket)).To(HaveValue(BeEquivalentTo(2)))
							Expect(spec.CPUAdvanced.Topology.CoresPerSocket.Min).NotTo(BeNil(), "the preserved range is kept")
						},
					},
					{
						name: "memory flag",
						typed: func(spec *vmopv1.VirtualMachineClassSpec) {
							spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(true)}
						},
						assert: func(spec vmopv1.VirtualMachineClassSpec) {
							Expect(spec.MemoryAdvanced).NotTo(BeNil())
							Expect(vmopv1.ClassBoolDefault(spec.MemoryAdvanced.HotAddEnabled)).To(HaveValue(BeTrue()))
							Expect(spec.MemoryAdvanced.HotAddEnabled.AllowOverride).To(HaveValue(BeFalse()), "the preserved policy is kept")
						},
					},
				} {
					hub := classWithPolicies()
					hub.Spec.CPU = vmopv1.FixedClassResource(resource.MustParse("2"))
					tc.typed(&hub.Spec)
					hub.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","nestedHVEnabled":true,"numCPUs":2}`)
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub)).To(Succeed(), tc.name)

					edited := editSpoke(spoke, func(spec map[string]any) {
						editConfigSpec(spec, func(cs map[string]any) { cs["numCPUs"] = 4 })
					})
					var restored vmopv1.VirtualMachineClass
					Expect(edited.ConvertTo(&restored)).To(Succeed(), tc.name)

					Expect(restored.Spec.CPUAdvanced).NotTo(BeNil(), tc.name)
					tc.assert(restored.Spec)

					// The raw-only preset is typed, not raw and not dropped.
					Expect(vmopv1.ClassBoolDefault(restored.Spec.CPUAdvanced.NestedHardwareVirtualizationEnabled)).To(HaveValue(BeTrue()), tc.name)
					var raw map[string]any
					Expect(json.Unmarshal(restored.Spec.ConfigSpec, &raw)).To(Succeed(), tc.name)
					Expect(raw).NotTo(HaveKey("nestedHVEnabled"), tc.name)
					Expect(raw).To(HaveKeyWithValue("numCPUs", BeEquivalentTo(4)), tc.name)
				}
			})

			It("accepts a configSpec that is not a JSON object without promoting anything", func() {
				for _, raw := range []string{`null`, `[1]`, `"text"`, `5`, `true`} {
					spoke := version.newSpoke()
					Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"cpus":2,"memory":"1Gi"},"configSpec":`+raw+`}}`), spoke)).To(Succeed(), raw)
					var hub vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&hub)).To(Succeed(), raw)
					Expect(hub.Spec.CPUAdvanced).To(BeNil(), raw)
					Expect(string(hub.Spec.ConfigSpec)).To(Equal(raw), raw)

					older := version.newSpoke()
					Expect(older.ConvertFrom(&hub)).To(Succeed(), raw)
					var again vmopv1.VirtualMachineClass
					Expect(older.ConvertTo(&again)).To(Succeed(), raw)
					Expect(string(again.Spec.ConfigSpec)).To(Equal(raw), raw)
				}
			})

			It("keeps a ConfigSpec that is exactly {} byte stable", func() {
				for _, withPreset := range []bool{false, true} {
					hub := classWithPolicies()
					hub.Spec.ConfigSpec = []byte(`{}`)
					if withPreset {
						hub.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(true)}
					}
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub)).To(Succeed())
					var restored vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&restored)).To(Succeed())
					Expect(string(restored.Spec.ConfigSpec)).To(Equal(`{}`))
					Expect(apiequality.Semantic.DeepEqual(restored.Spec, hub.Spec)).To(BeTrue())
				}
			})

			It("restores a class with no ConfigSpec that conversion gave one", func() {
				hub := classWithPolicies()
				hub.Spec.ConfigSpec = nil
				hub.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(true)}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.ConfigSpec).To(BeEmpty())
				Expect(apiequality.Semantic.DeepEqual(restored.Spec, hub.Spec)).To(BeTrue())
			})

			It("keeps a ConfigSpec that is exactly a type name byte stable", func() {
				const typeOnly = `{"_typeName":"VirtualMachineConfigSpec"}`
				for _, withPreset := range []bool{false, true} {
					hub := classWithPolicies()
					hub.Spec.ConfigSpec = []byte(typeOnly)
					if withPreset {
						hub.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(true)}
					}
					spoke := version.newSpoke()
					Expect(spoke.ConvertFrom(hub)).To(Succeed())
					var restored vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&restored)).To(Succeed())
					Expect(string(restored.Spec.ConfigSpec)).To(Equal(typeOnly))
					Expect(apiequality.Semantic.DeepEqual(restored.Spec, hub.Spec)).To(BeTrue())
				}
			})

			It("promotes the promotable keys of a legacy class on a no-op older write and keeps the rest", func() {
				hub := classWithPolicies()
				hub.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep","cpuHotAddEnabled":true,"numCoresPerSocket":2}`)
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.CPUAdvanced.HotAddEnabled).To(Equal(vmopv1.FixedClassBool(true)))
				Expect(restored.Spec.CPUAdvanced.Topology.CoresPerSocket).To(Equal(vmopv1.FixedClassInt(2)))
				Expect(restored.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep"}`))

				// A second no-op write, now of a class that holds the policies,
				// gives it back unchanged.
				again := version.newSpoke()
				Expect(again.ConvertFrom(&restored)).To(Succeed())
				var twice vmopv1.VirtualMachineClass
				Expect(again.ConvertTo(&twice)).To(Succeed())
				Expect(twice.Spec.ConfigSpec).To(MatchJSON(string(restored.Spec.ConfigSpec)))
				twice.Spec.ConfigSpec, restored.Spec.ConfigSpec = nil, nil
				Expect(apiequality.Semantic.DeepEqual(twice.Spec, restored.Spec)).To(BeTrue())
			})

			It("round trips a raw-only memory allocation as a stable class", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{"spec":{"configSpec":{"memoryAllocation":{"reservation":1024,"limit":2048}}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				older := version.newSpoke()
				Expect(older.ConvertFrom(&hub)).To(Succeed())
				var again vmopv1.VirtualMachineClass
				Expect(older.ConvertTo(&again)).To(Succeed())
				Expect(apiequality.Semantic.DeepEqual(again.Spec, hub.Spec)).To(BeTrue())
			})

			It("retains unrepresentable latency and SMT combinations unchanged", func() {
				for _, pair := range []struct {
					level   string
					threads int32
				}{{"high", 0}, {"high", 3}, {"normal", 2}} {
					spoke := version.newSpoke()
					body, err := json.Marshal(map[string]any{"spec": map[string]any{"configSpec": map[string]any{"latencySensitivity": map[string]any{"level": pair.level}, "simultaneousThreads": pair.threads}}})
					Expect(err).NotTo(HaveOccurred())
					Expect(json.Unmarshal(body, spoke)).To(Succeed())
					var hub vmopv1.VirtualMachineClass
					Expect(spoke.ConvertTo(&hub)).To(Succeed())
					Expect(hub.Spec.CPUAdvanced).To(BeNil())
					raw, err := vmopv1.ProjectClassConfigSpec(&hub.Spec)
					Expect(err).NotTo(HaveOccurred())
					doc, err := vmopv1.ParseClassConfigSpec(raw)
					Expect(err).NotTo(HaveOccurred())
					var threads int32
					ok, err := doc.Get("simultaneousThreads", &threads)
					Expect(err).NotTo(HaveOccurred())
					Expect(ok).To(BeTrue())
					Expect(threads).To(Equal(pair.threads))
				}
			})
			It("preserves unrepresentable raw leaf types and incompatible NUMA topology", func() {
				spoke := version.newSpoke()
				raw := `{"cpuHotRemoveEnabled":"legacy-invalid","numCoresPerSocket":1.5,"latencySensitivity":{"level":1}}`
				Expect(json.Unmarshal([]byte(`{"spec":{"configSpec":`+raw+`}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.CPUAdvanced).To(BeNil())
				Expect(hub.Spec.ConfigSpec).To(MatchJSON(raw))
				Expect(json.Unmarshal([]byte(`{"spec":{"hardware":{"cpus":6},"configSpec":{"numCoresPerSocket":2,"virtualNuma":{"coresPerNumaNode":3}}}}`), spoke)).To(Succeed())
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.CPUAdvanced.Topology.VNUMANodeCount).To(BeNil())
				Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"virtualNuma":{"coresPerNumaNode":3}}`))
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
				Expect(restored.Spec.Network).To(Equal(hub.Spec.Network))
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
				// A zero request is unset. The 2 core limit is recorded as cores
				// until the class mutation webhook sets the frequency.
				Expect(hub.Spec.Resources.Requests.CPUFrequency).To(BeNil())
				Expect(hub.Spec.Resources.Requests.Memory.Default.String()).To(Equal("1Gi"))
				Expect(hub.Spec.Resources.Limits.CPUFrequency).To(BeNil())
				Expect(vmopv1.ParseClassLegacyCPU(hub.Annotations)).To(Equal(vmopv1.ClassLegacyCPU{
					Limits: vmopv1.ClassLegacyCPUValue{Cores: "2"},
				}))
				Expect(hub.Spec.Resources.Limits.Memory).To(BeNil())
				Expect(hub.Spec.CPU).NotTo(BeNil())

				down := version.newSpoke()
				Expect(down.ConvertFrom(&hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(down.ConvertTo(&restored)).To(Succeed())
				Expect(apiequality.Semantic.DeepEqual(restored.Spec.Resources, hub.Spec.Resources)).To(BeTrue())
				Expect(restored.Annotations).To(Equal(hub.Annotations))
				// An older client still reads the cores it wrote.
				Expect(legacyLimits(down)["cpu"]).To(Equal("2"))
			})

			It("projects unset requests and limits to zero legacy values", func() {
				hub := &vmopv1.VirtualMachineClass{Spec: vmopv1.VirtualMachineClassSpec{
					UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyDeny,
					CPU:                 vmopv1.FixedClassResource(resource.MustParse("2")),
					Memory:              vmopv1.FixedClassResource(resource.MustParse("2Gi")),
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
				Entry("no profile by default among allowed profiles", &vmopv1.EnumPolicy{Default: ptr.To(""), Allowed: &[]string{"", "profile-a"}}),
			)

			It("projects no reserved profile ID when the class's default is no profile", func() {
				hub := classWithPolicies()
				hub.Spec.ReservedProfileName = &vmopv1.EnumPolicy{Default: ptr.To(""), Allowed: &[]string{"", "profile-a"}}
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
					Count:   &vmopv1.CountRange{Min: ptr.To(int32(1))},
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
					UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyDeny,
					Resources:           vmopv1.VirtualMachineClassResources{Requests: vmopv1.VirtualMachineClassResourceSpec{Memory: &vmopv1.ResourceQuantityRange{Default: &zero}}},
					Hardware: vmopv1.VirtualMachineClassHardware{
						VGPUs: &vmopv1.VGPUDeviceListPolicy{Default: []vmopv1.VGPUDevice{}},
					},
				}}
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var restored vmopv1.VirtualMachineClass
				Expect(spoke.ConvertTo(&restored)).To(Succeed())
				Expect(restored.Spec.CPU).To(BeNil())
				Expect(restored.Spec.Resources.Requests.Memory.Default).NotTo(BeNil())
				Expect(restored.Spec.Resources.Requests.Memory.Default.IsZero()).To(BeTrue())
				Expect(restored.Spec.Resources.Requests.Memory.Min).To(BeNil())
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
				Expect(json.Unmarshal([]byte(`{"requests":{"memory":"123456789012345678901234567890"},"limits":{"memory":"8Gi"}}`), spoke)).To(Succeed())
				before, err := json.Marshal(spoke)
				Expect(err).NotTo(HaveOccurred())
				hub := vmopv1.VirtualMachineClassResources{}
				Expect(scheme.Convert(spoke, &hub, nil)).To(Succeed())
				originalMemory := resource.MustParse("123456789012345678901234567890")
				Expect(hub.Requests.Memory.Default.Cmp(originalMemory)).To(BeZero())
				Expect(hub.Requests.CPUFrequency).To(BeNil())
				Expect(hub.Limits.CPUFrequency).To(BeNil())
				Expect(hub.Limits.Memory.Default.String()).To(Equal("8Gi"))

				projected := version.newResources()
				Expect(scheme.Convert(&hub, projected, nil)).To(Succeed())
				actual, err := json.Marshal(projected)
				Expect(err).NotTo(HaveOccurred())
				Expect(actual).To(MatchJSON(before))
				hub.Requests.Memory.Default.Add(resource.MustParse("1"))
				Expect(hub.Requests.Memory.Min.Cmp(originalMemory)).To(BeZero())
				Expect(hub.Requests.Memory.Max.Cmp(originalMemory)).To(BeZero())
				var fromOriginal, fromProjected vmopv1.VirtualMachineClassResources
				Expect(scheme.Convert(spoke, &fromOriginal, nil)).To(Succeed())
				Expect(scheme.Convert(projected, &fromProjected, nil)).To(Succeed())
				Expect(fromOriginal.Requests.Memory.Default.Cmp(originalMemory)).To(BeZero())
				Expect(fromProjected.Requests.Memory.Default.Cmp(originalMemory)).To(BeZero())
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
	count := vmopv1.CountRange{Min: ptr.To(int32(1)), Max: ptr.To(int32(4))}
	return &vmopv1.VirtualMachineClass{
		ObjectMeta: metav1.ObjectMeta{Name: "class", Namespace: "tenant"},
		Spec: vmopv1.VirtualMachineClassSpec{
			UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyDeny,
			CPU:                 &vmopv1.ResourceQuantityRange{Min: &minimum, Max: &maximum, Default: &def},
			Memory:              &vmopv1.ResourceQuantityRange{Default: &memory},
			Resources: vmopv1.VirtualMachineClassResources{
				Requests: vmopv1.VirtualMachineClassResourceSpec{
					CPUFrequency: &vmopv1.CPUFrequencyRange{Min: ptr.To(vmopv1.CPUFrequency("0MHz")), Max: ptr.To(vmopv1.CPUFrequency("2GHz")), Default: ptr.To(vmopv1.CPUFrequency("500MHz"))},
				},
				Limits: vmopv1.VirtualMachineClassResourceSpec{
					CPUFrequency: &vmopv1.CPUFrequencyRange{Default: ptr.To(vmopv1.CPUFrequency("2.4GHz"))},
				},
			},
			Hardware: vmopv1.VirtualMachineClassHardware{
				VGPUs: &vmopv1.VGPUDeviceListPolicy{
					Count:   &count,
					Default: []vmopv1.VGPUDevice{{Name: "gpu0", ProfileName: "gpu-a"}},
					Allowed: &[]vmopv1.VGPUDeviceAllowed{
						{
							VGPUDeviceMatcher: vmopv1.VGPUDeviceMatcher{ProfileName: ptr.To("gpu-*")},
							Count:             &vmopv1.CountRange{Max: ptr.To(int32(2))},
						},
					},
					Denied: []vmopv1.VGPUDeviceMatcher{{ProfileName: ptr.To("gpu-b")}},
				},
				DynamicDirectPathIODevices: &vmopv1.DynamicDirectPathIODeviceListPolicy{
					Default: []vmopv1.DynamicDirectPathIODevice{
						{Name: "nic0", VendorID: 1, DeviceID: 2, CustomLabel: "x"},
						{Name: "nic1", VendorID: 1, DeviceID: 2, CustomLabel: "y"},
					},
					Allowed: &[]vmopv1.DynamicDirectPathIODeviceAllowed{{
						DynamicDirectPathIODeviceMatcher: vmopv1.DynamicDirectPathIODeviceMatcher{VendorID: ptr.To(int64(1))},
					}},
				},
			},
			Network: vmopv1.VirtualMachineClassNetwork{
				Interfaces: &vmopv1.NetworkInterfaceListPolicy{
					Count: &vmopv1.CountRange{Min: ptrTo[int32](1), Max: ptrTo[int32](2)},
					Default: []vmopv1.VirtualMachineNetworkInterfaceTemplate{
						{Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3, VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{UPTv2Enabled: ptrTo(true)}},
						{Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3, VNUMANodeID: ptrTo[int32](1)},
					},
				},
			},
			ReservedProfileName: &vmopv1.EnumPolicy{Default: &profile, Allowed: &profiles, Required: &required},
			ReservedSlots:       4, //nolint:staticcheck // Deprecated field must round trip.
		},
	}
}

// withNewClassFields adds a value for every class field that has no
// v1alpha5 counterpart, one of each shape.
func withNewClassFields(class *vmopv1.VirtualMachineClass) *vmopv1.VirtualMachineClass {
	spec := &class.Spec
	spec.Resources.Shares = &vmopv1.VirtualMachineClassResourceShares{
		CPU: &vmopv1.VirtualMachineClassSharesPolicy{
			Level: &vmopv1.EnumPolicy{Default: ptrTo(string(vmopv1.SharesLevelCustom)), Allowed: &[]string{string(vmopv1.SharesLevelNormal), string(vmopv1.SharesLevelCustom)}},
			Value: &vmopv1.SharesValueRange{Min: ptrTo[int32](100), Max: ptrTo[int32](5000), Default: ptrTo[int32](4000)},
		},
		Memory: &vmopv1.VirtualMachineClassSharesPolicy{
			Level: &vmopv1.EnumPolicy{Default: ptrTo(string(vmopv1.SharesLevelHigh))},
		},
	}
	spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
		ReservationLockedToMax: &vmopv1.BoolPolicy{Default: ptrTo(true), AllowOverride: ptrTo(false)},
		Topology: &vmopv1.VirtualMachineClassCPUTopologySpec{
			NUMAFixedAutoAffinityEnabled: &vmopv1.BoolPolicy{Default: ptrTo(true)},
			ExposeVNUMAOnCPUHotAdd:       &vmopv1.BoolPolicy{AllowOverride: ptrTo(true)},
		},
	}
	spec.Advanced = &vmopv1.VirtualMachineClassAdvancedPolicy{
		ChangeBlockTracking:           &vmopv1.ChangeBlockTrackingPolicy{Default: ptrTo(true)},
		BootDiskCapacity:              &vmopv1.BootDiskCapacityPolicy{Default: ptrTo(resource.MustParse("20Gi"))},
		DefaultVolumeProvisioningMode: &vmopv1.VolumeProvisioningModePolicy{Default: vmopv1.VolumeProvisioningModeThick},
	}
	spec.BootOptions = &vmopv1.VirtualMachineClassBootOptionsPolicy{
		BootDelay:           &vmopv1.BootDelayPolicy{Default: &metav1.Duration{Duration: 5 * time.Second}},
		Firmware:            &vmopv1.FirmwarePolicy{Default: vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI},
		NetworkBootProtocol: &vmopv1.NetworkBootProtocolPolicy{Default: vmopv1.VirtualMachineBootOptionsNetworkBootProtocolIP6},
		BootRetry:           &vmopv1.BootRetryPolicy{Default: vmopv1.VirtualMachineBootOptionsBootRetryEnabled},
		BootRetryDelay:      &vmopv1.BootRetryDelayPolicy{Default: &metav1.Duration{Duration: time.Minute}},
		EFISecureBoot:       &vmopv1.EFISecureBootPolicy{Default: vmopv1.VirtualMachineBootOptionsEFISecureBootEnabled},
	}
	spec.Hardware.VGPUs.Default[0].EnableUVM = ptrTo(true)
	(*spec.Hardware.VGPUs.Allowed)[0].EnableUVM = &vmopv1.BoolPolicy{Default: ptrTo(false), AllowOverride: ptrTo(false)}
	return class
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

var _ = Describe("Shared class preset helpers", Label("api"), func() {
	It("edits nested presets without losing unknown objects or integer precision", func() {
		raw := json.RawMessage(`{"_typeName":"VirtualMachineConfigSpec","flags":{"vvtdEnabled":false,"future":{"number":123456789012345678901234567890}},"cpuHotAddEnabled":true}`)
		before := append(json.RawMessage(nil), raw...)
		doc, err := vmopv1.ParseClassConfigSpec(raw)
		Expect(err).NotTo(HaveOccurred())
		var value bool
		ok, err := doc.Get("flags.vvtdEnabled", &value)
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeTrue())
		Expect(value).To(BeFalse())
		untouched, err := doc.Marshal()
		Expect(err).NotTo(HaveOccurred())
		Expect(untouched).To(Equal(raw))
		Expect(doc.Delete("flags.vvtdEnabled")).To(Succeed())
		Expect(doc.Set("bootOptions.bootDelay", int64(1234567890123456789))).To(Succeed())
		changed, err := doc.Marshal()
		Expect(err).NotTo(HaveOccurred())
		Expect(changed).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","flags":{"future":{"number":123456789012345678901234567890}},"cpuHotAddEnabled":true,"bootOptions":{"bootDelay":1234567890123456789}}`))
		Expect(raw).To(Equal(before))
	})
	It("preserves nil and explicit false defaults independently", func() {
		Expect(vmopv1.ClassBoolDefault(nil)).To(BeNil())
		policy := vmopv1.FixedClassBool(false)
		Expect(*policy.AllowOverride).To(BeFalse())
		projected := vmopv1.ClassBoolDefault(policy)
		Expect(projected).NotTo(BeNil())
		Expect(*projected).To(BeFalse())
		*projected = true
		Expect(*policy.Default).To(BeFalse())
		def := ""
		allowed := []string{"fallback"}
		Expect(*vmopv1.ClassEnumDefault(&vmopv1.EnumPolicy{Default: &def, Allowed: &allowed})).To(BeEmpty())
		Expect(*vmopv1.ClassEnumDefault(&vmopv1.EnumPolicy{Allowed: &allowed})).To(Equal("fallback"))
	})
	It("distinguishes null values from explicit false and reports malformed objects", func() {
		doc, err := vmopv1.ParseClassConfigSpec(json.RawMessage(`{"flags":null,"cpuHotAddEnabled":null}`))
		Expect(err).NotTo(HaveOccurred())
		var value bool
		ok, err := doc.Get("cpuHotAddEnabled", &value)
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeFalse())
		ok, err = doc.Get("flags.vvtdEnabled", &value)
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeFalse())
		_, err = vmopv1.ParseClassConfigSpec(json.RawMessage(`{"flags":`))
		Expect(err).To(HaveOccurred())
	})
})

var _ = Describe("Typed compute projection precedence", Label("api"), func() {
	It("does not rewrite a raw simultaneousThreads for a High typed default", func() {
		level := "High"
		spec := vmopv1.VirtualMachineClassSpec{
			ConfigSpec:  json.RawMessage(`{"latencySensitivity":{"level":"high"},"simultaneousThreads":2}`),
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{LatencySensitivity: &vmopv1.EnumPolicy{Default: &level}},
		}
		raw, err := vmopv1.ProjectClassConfigSpec(&spec)
		Expect(err).NotTo(HaveOccurred())
		doc, err := vmopv1.ParseClassConfigSpec(raw)
		Expect(err).NotTo(HaveOccurred())
		var threads int32
		ok, err := doc.Get("simultaneousThreads", &threads)
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeTrue())
		Expect(threads).To(Equal(int32(2)))
	})

	It("sets simultaneousThreads only for HighWithHyperthreading", func() {
		level := "HighWithHyperthreading"
		spec := vmopv1.VirtualMachineClassSpec{
			ConfigSpec:  json.RawMessage(`{"_typeName":"VirtualMachineConfigSpec"}`),
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{LatencySensitivity: &vmopv1.EnumPolicy{Default: &level}},
		}
		raw, err := vmopv1.ProjectClassConfigSpec(&spec)
		Expect(err).NotTo(HaveOccurred())
		Expect(raw).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","latencySensitivity":{"level":"high"},"simultaneousThreads":2}`))
	})
})

var _ = Describe("Raw ConfigSpec document edits", Label("api"), func() {
	It("leaves the document byte-for-byte unchanged when deleting a missing key", func() {
		for _, in := range []string{
			`{"z":1,"flags":{},"a":null,"cpuAdvanced":{"_typeName":"X"}}`,
			`{"flags":null,"b":2,"a":1}`,
			`{"flags":{"other":true},"b":2}`,
		} {
			doc, err := vmopv1.ParseClassConfigSpec(json.RawMessage(in))
			Expect(err).NotTo(HaveOccurred())
			Expect(doc.Delete("flags.vvtdEnabled")).To(Succeed())
			Expect(doc.Delete("absent.nested.key")).To(Succeed())
			out, err := doc.Marshal()
			Expect(err).NotTo(HaveOccurred())
			Expect(string(out)).To(Equal(in))
		}
	})

	It("treats a null ConfigSpec as an empty one", func() {
		// An older API cannot tell null from empty, so a typed preset is
		// rendered into a new object rather than rejected.
		hot := true
		spec := vmopv1.VirtualMachineClassSpec{
			ConfigSpec:     json.RawMessage(`null`),
			MemoryAdvanced: &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{HotAddEnabled: &vmopv1.BoolPolicy{Default: &hot}},
		}
		raw, err := vmopv1.ProjectClassConfigSpec(&spec)
		Expect(err).NotTo(HaveOccurred())
		Expect(raw).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","memoryHotAddEnabled":true}`))
	})

	It("does not leave simultaneousThreads behind when the lenient projection cannot set the latency level", func() {
		level := "HighWithHyperthreading"
		spec := vmopv1.VirtualMachineClassSpec{
			ConfigSpec:  json.RawMessage(`{"latencySensitivity":5}`),
			CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{LatencySensitivity: &vmopv1.EnumPolicy{Default: &level}},
		}
		raw := vmopv1.ProjectClassConfigSpecForOlderAPI(&spec)
		Expect(raw).To(MatchJSON(`{"latencySensitivity":5}`))
	})

	It("returns a copy of the ConfigSpec when the lenient projection falls back", func() {
		hot := true
		src := json.RawMessage(`[1]`)
		spec := vmopv1.VirtualMachineClassSpec{
			ConfigSpec:     src,
			MemoryAdvanced: &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{HotAddEnabled: &vmopv1.BoolPolicy{Default: &hot}},
		}
		raw := vmopv1.ProjectClassConfigSpecForOlderAPI(&spec)
		Expect(raw).To(Equal(src))
		raw[1] = '2'
		Expect(string(src)).To(Equal(`[1]`))
	})
})

var _ = Describe("CPU VM counterpart conversion", Label("api"), func() {
	for _, version := range []struct {
		name  string
		spoke func() ctrlconversion.Convertible
	}{
		{"v1alpha1", func() ctrlconversion.Convertible { return &vmopv1a1.VirtualMachine{} }},
		{"v1alpha2", func() ctrlconversion.Convertible { return &vmopv1a2.VirtualMachine{} }},
		{"v1alpha3", func() ctrlconversion.Convertible { return &vmopv1a3.VirtualMachine{} }},
		{"v1alpha4", func() ctrlconversion.Convertible { return &vmopv1a4.VirtualMachine{} }},
		{"v1alpha5", func() ctrlconversion.Convertible { return &vmopv1a5.VirtualMachine{} }},
	} {
		It("preserves new flags through "+version.name, func() {
			value := true
			hub := &vmopv1.VirtualMachine{Spec: vmopv1.VirtualMachineSpec{CPUAdvanced: &vmopv1.VirtualMachineCPUAdvancedSpec{HotAddEnabled: &value}}}
			spoke := version.spoke()
			Expect(spoke.ConvertFrom(hub)).To(Succeed())
			var restored vmopv1.VirtualMachine
			Expect(spoke.ConvertTo(&restored)).To(Succeed())
			Expect(restored.Spec.CPUAdvanced.HotAddEnabled).NotTo(BeNil())
			Expect(*restored.Spec.CPUAdvanced.HotAddEnabled).To(BeTrue())
		})
	}
})

var _ = Describe("VMClassInstance down-conversion", Label("api"), func() {
	It("converts an instance whose vNUMA node count cannot be derived from the CPU size", func() {
		instance := &vmopv1.VirtualMachineClassInstance{}
		instance.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			Topology: &vmopv1.VirtualMachineClassCPUTopologySpec{
				CoresPerSocket: vmopv1.FixedClassInt(2),
				VNUMANodeCount: vmopv1.FixedClassInt(2),
			},
		}
		older := &vmopv1a5.VirtualMachineClassInstance{}
		Expect(older.ConvertFrom(instance)).To(Succeed())

		var restored vmopv1.VirtualMachineClassInstance
		Expect(older.ConvertTo(&restored)).To(Succeed())
		Expect(restored.Spec.CPUAdvanced).To(Equal(instance.Spec.CPUAdvanced))
	})

	It("converts a class with an unsupported latency level", func() {
		level := "Low"
		class := &vmopv1.VirtualMachineClass{}
		class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			LatencySensitivity: &vmopv1.EnumPolicy{Default: &level},
		}
		older := &vmopv1a5.VirtualMachineClass{}
		Expect(older.ConvertFrom(class)).To(Succeed())
	})
})

var _ = Describe("Class ConfigSpec projection errors", Label("api"), func() {
	// A typed IOMMU default renders into flags.vvtdEnabled, which a raw
	// "flags": 1 makes impossible.
	badClass := func() *vmopv1.VirtualMachineClass {
		class := &vmopv1.VirtualMachineClass{}
		class.Spec.ConfigSpec = []byte(`{"_typeName":"VirtualMachineConfigSpec","flags":1}`)
		class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			IOMMUEnabled: vmopv1.FixedClassBool(true),
		}
		return class
	}

	It("returns the error to the provider and the hash", func() {
		_, err := vmopv1.ProjectClassConfigSpec(&badClass().Spec)
		Expect(err).To(HaveOccurred())
	})

	It("returns an error for a vNUMA node count the CPU size cannot divide", func() {
		class := &vmopv1.VirtualMachineClass{}
		class.Spec.CPUAdvanced = &vmopv1.VirtualMachineClassCPUAdvancedPolicy{
			Topology: &vmopv1.VirtualMachineClassCPUTopologySpec{
				CoresPerSocket: vmopv1.FixedClassInt(2),
				VNUMANodeCount: vmopv1.FixedClassInt(2),
			},
		}
		_, err := vmopv1.ProjectClassConfigSpec(&class.Spec)
		Expect(err).To(HaveOccurred())
	})

	It("still converts the same class down to an older version", func() {
		older := &vmopv1a5.VirtualMachineClass{}
		Expect(older.ConvertFrom(badClass())).To(Succeed())
		Expect(string(older.Spec.ConfigSpec)).To(Equal(`{"_typeName":"VirtualMachineConfigSpec","flags":1}`))

		var restored vmopv1.VirtualMachineClass
		Expect(older.ConvertTo(&restored)).To(Succeed())
	})
})

var _ = Describe("Indexed class ExtraConfig overlay", Label("api"), func() {
	It("merges many keys once while preserving residual duplicates and typed precedence", func() {
		entries := []json.RawMessage{
			json.RawMessage(`{"key":"unmatched","value":"first"}`),
			json.RawMessage(`{"key":"unmatched","value":"second"}`),
			json.RawMessage(`null`),
			json.RawMessage(`"unsupported"`),
		}
		values := []common.KeyValuePair{}
		for i := range 512 {
			key := fmt.Sprintf("guestinfo.key%d", i)
			values = append(values, common.KeyValuePair{Key: key, Value: fmt.Sprintf("typed%d", i)})
			if i < 256 {
				raw, err := json.Marshal(map[string]any{"key": key, "value": "raw", "future": i})
				Expect(err).NotTo(HaveOccurred())
				entries = append(entries, raw)
			}
		}
		entries = append(entries, json.RawMessage(`{"key":"guestinfo.key0","value":"duplicate","anotherFuture":42}`))
		values = append(values, common.KeyValuePair{Key: "guestinfo.key0", Value: "last"}, common.KeyValuePair{Key: "numa.vcpu.preferHT", Value: "TRUE"})
		raw, err := json.Marshal(map[string]any{"extraConfig": entries})
		Expect(err).NotTo(HaveOccurred())
		spec := vmopv1.VirtualMachineClassSpec{
			ConfigSpec: raw,
			Advanced: &vmopv1.VirtualMachineClassAdvancedPolicy{
				ExtraConfig:     &vmopv1.ExtraConfigListPolicy{Default: values},
				PreferHTEnabled: vmopv1.FixedClassBool(false),
			},
		}
		projected, err := vmopv1.ProjectClassConfigSpec(&spec)
		Expect(err).NotTo(HaveOccurred())
		doc, err := vmopv1.ParseClassConfigSpec(projected)
		Expect(err).NotTo(HaveOccurred())
		var actual []json.RawMessage
		present, err := doc.Get("extraConfig", &actual)
		Expect(err).NotTo(HaveOccurred())
		Expect(present).To(BeTrue())
		Expect(actual).To(HaveLen(517))
		for i := range 4 {
			Expect(actual[i]).To(MatchJSON(entries[i]))
		}
		for i, raw := range actual[4:] {
			var item struct {
				Key   string
				Value struct {
					Value string `json:"_value"`
				}
				Future        *int
				AnotherFuture *int
			}
			Expect(json.Unmarshal(raw, &item)).To(Succeed())
			switch {
			case i < 511:
				n := i + 1
				Expect(item.Key).To(Equal(fmt.Sprintf("guestinfo.key%d", n)))
				Expect(item.Value.Value).To(Equal(fmt.Sprintf("typed%d", n)))
				if n < 256 {
					Expect(item.Future).To(HaveValue(Equal(n)))
				}
			case i == 511:
				Expect(item.Key).To(Equal("guestinfo.key0"))
				Expect(item.Value.Value).To(Equal("last"))
				Expect(item.Future).To(HaveValue(Equal(0)))
				Expect(item.AnotherFuture).To(HaveValue(Equal(42)))
			default:
				Expect(item.Key).To(Equal("numa.vcpu.preferHT"))
				Expect(item.Value.Value).To(Equal("FALSE"))
			}
		}
	})
})

func ptrTo[T any](v T) *T { return &v }

// advancedPresets returns the advanced policy without the fields a converted
// class lists open for what a v1alpha5 VM could set, or nil when nothing else
// is set.
func advancedPresets(a *vmopv1.VirtualMachineClassAdvancedPolicy) *vmopv1.VirtualMachineClassAdvancedPolicy {
	if a == nil {
		return nil
	}
	c := a.DeepCopy()
	c.ChangeBlockTracking, c.BootDiskCapacity, c.DefaultVolumeProvisioningMode = nil, nil, nil
	if apiequality.Semantic.DeepEqual(c, &vmopv1.VirtualMachineClassAdvancedPolicy{}) {
		return nil
	}
	return c
}

var _ = Describe("VirtualMachineNetworkInterfaceTemplate", Label("api"), func() {
	It("is embedded inline so the VM network interface JSON stays flat", func() {
		nic := vmopv1.VirtualMachineNetworkInterfaceSpec{
			Name: "eth0",
			VirtualMachineNetworkInterfaceTemplate: vmopv1.VirtualMachineNetworkInterfaceTemplate{
				Type:        vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
				VNUMANodeID: ptrTo[int32](1),
				VMXNet3:     &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{UPTv2Enabled: ptrTo(true)},
			},
		}
		data, err := json.Marshal(nic)
		Expect(err).ToNot(HaveOccurred())
		Expect(data).To(MatchJSON(`{"name":"eth0","type":"VMXNet3","vnumaNodeID":1,"vmxnet3":{"uptv2Enabled":true}}`))

		var out vmopv1.VirtualMachineNetworkInterfaceSpec
		Expect(json.Unmarshal(data, &out)).To(Succeed())
		Expect(out).To(Equal(nic))
	})
})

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
