// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha5_test

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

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

var _ = Describe("VMClass unlistedFieldPolicy and hardware.version conversion", Label("api"), func() {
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
			spokeWithConfigSpec := func(configSpec string) ctrlconversion.Convertible {
				spoke := version.newSpoke()
				spec := `{"metadata":{"name":"c","namespace":"ns"},"spec":{"hardware":{"cpus":2,"memory":"1Gi"}`
				if configSpec != "" {
					spec += `,"configSpec":` + configSpec
				}
				Expect(json.Unmarshal([]byte(spec+`}}`), spoke)).To(Succeed())
				return spoke
			}

			toHub := func(spoke ctrlconversion.Convertible) *vmopv1.VirtualMachineClass {
				hub := &vmopv1.VirtualMachineClass{}
				ExpectWithOffset(1, spoke.ConvertTo(hub)).To(Succeed())
				return hub
			}

			fromHub := func(hub *vmopv1.VirtualMachineClass) ctrlconversion.Convertible {
				spoke := version.newSpoke()
				ExpectWithOffset(1, spoke.ConvertFrom(hub)).To(Succeed())
				return spoke
			}

			patchSpoke := func(spoke ctrlconversion.Convertible, patch string) {
				ExpectWithOffset(1, json.Unmarshal([]byte(patch), spoke)).To(Succeed())
			}

			Context("to v1alpha6", func() {
				It("writes Deny and moves configSpec.version vmx-N to hardware.version.default", func() {
					spoke := spokeWithConfigSpec(`{"_typeName":"VirtualMachineConfigSpec","version":"vmx-19","annotation":"keep"}`)
					before, err := json.Marshal(spoke)
					Expect(err).NotTo(HaveOccurred())

					hub := toHub(spoke)
					Expect(hub.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))
					Expect(hub.Spec.Hardware.Version).To(Equal(&vmopv1.IntRange{Default: ptrTo[int32](19)}))
					Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep"}`))

					// The older object is not modified.
					after, err := json.Marshal(spoke)
					Expect(err).NotTo(HaveOccurred())
					Expect(after).To(MatchJSON(before))
				})

				It("leaves hardware.version as {} when there is no version", func() {
					for _, cs := range []string{``, `{}`, `{"_typeName":"VirtualMachineConfigSpec"}`} {
						hub := toHub(spokeWithConfigSpec(cs))
						Expect(hub.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))
						Expect(hub.Spec.Hardware.Version).To(Equal(&vmopv1.IntRange{}))
					}
				})

				It("keeps a version that is not a valid vmx-N raw and lists {}", func() {
					for _, v := range []string{`"vmx-"`, `"vmx-abc"`, `"vmx-0"`, `"vmx--3"`, `"19"`, `"vmx-99999999999"`, `19`, `null`} {
						cs := `{"_typeName":"VirtualMachineConfigSpec","version":` + v + `}`
						hub := toHub(spokeWithConfigSpec(cs))
						Expect(hub.Spec.Hardware.Version).To(Equal(&vmopv1.IntRange{}), v)
						Expect(hub.Spec.ConfigSpec).To(MatchJSON(cs), v)
					}
				})

				It("does not fail on a configSpec that is not a JSON object", func() {
					for _, cs := range []string{`[]`, `"x"`, `7`} {
						spoke := spokeWithConfigSpec(cs)
						hub := &vmopv1.VirtualMachineClass{}
						Expect(spoke.ConvertTo(hub)).To(Succeed(), cs)
						Expect(hub.Spec.Hardware.Version).To(Equal(&vmopv1.IntRange{}), cs)
						Expect(hub.Spec.ConfigSpec).To(MatchJSON(cs), cs)
					}
				})
			})

			Context("from v1alpha6", func() {
				It("renders hardware.version.default as configSpec.version", func() {
					hub := &vmopv1.VirtualMachineClass{
						ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "ns"},
						Spec: vmopv1.VirtualMachineClassSpec{
							UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow,
							Hardware: vmopv1.VirtualMachineClassHardware{
								Version: &vmopv1.IntRange{
									Min: ptrTo[int32](15), Max: ptrTo[int32](21), Default: ptrTo[int32](19),
								},
							},
							ConfigSpec: json.RawMessage(`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep"}`),
						},
					}
					before := hub.DeepCopy()
					spoke := fromHub(hub)
					Expect(hub).To(Equal(before))

					out, err := json.Marshal(spoke)
					Expect(err).NotTo(HaveOccurred())
					var obj struct {
						Spec struct {
							ConfigSpec json.RawMessage `json:"configSpec"`
						} `json:"spec"`
					}
					Expect(json.Unmarshal(out, &obj)).To(Succeed())
					Expect(obj.Spec.ConfigSpec).To(MatchJSON(
						`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep","version":"vmx-19"}`))
				})

				It("renders into a class with no configSpec", func() {
					hub := &vmopv1.VirtualMachineClass{
						ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "ns"},
						Spec: vmopv1.VirtualMachineClassSpec{
							Hardware: vmopv1.VirtualMachineClassHardware{
								Version: &vmopv1.IntRange{Default: ptrTo[int32](20)},
							},
						},
					}
					spoke := fromHub(hub)
					out, err := json.Marshal(spoke)
					Expect(err).NotTo(HaveOccurred())
					var obj struct {
						Spec struct {
							ConfigSpec json.RawMessage `json:"configSpec"`
						} `json:"spec"`
					}
					Expect(json.Unmarshal(out, &obj)).To(Succeed())
					Expect(obj.Spec.ConfigSpec).To(MatchJSON(
						`{"_typeName":"VirtualMachineConfigSpec","version":"vmx-20"}`))

					back := toHub(spoke)
					Expect(back.Spec.ConfigSpec).To(BeNil())
					Expect(back.Spec.Hardware.Version).To(Equal(hub.Spec.Hardware.Version))
				})

				It("renders no version when the range has no usable default", func() {
					for _, v := range []*vmopv1.IntRange{
						nil,
						{},
						{Min: ptrTo[int32](10)},
						{Default: ptrTo[int32](0)},
						{Default: ptrTo[int32](-4)},
					} {
						hub := &vmopv1.VirtualMachineClass{
							ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "ns"},
							Spec: vmopv1.VirtualMachineClassSpec{
								Hardware: vmopv1.VirtualMachineClassHardware{Version: v},
								ConfigSpec: json.RawMessage(
									`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep"}`),
							},
						}
						out, err := json.Marshal(fromHub(hub))
						Expect(err).NotTo(HaveOccurred())
						Expect(string(out)).NotTo(ContainSubstring("vmx-"))

						back := toHub(fromHub(hub))
						Expect(back.Spec.Hardware.Version).To(Equal(v))
						Expect(back.Spec.ConfigSpec).To(MatchJSON(string(hub.Spec.ConfigSpec)))
					}
				})

				It("keeps the policy, range and configSpec through a round trip", func() {
					for _, policy := range []vmopv1.UnlistedFieldPolicy{
						"", vmopv1.UnlistedFieldPolicyDeny, vmopv1.UnlistedFieldPolicyAllow,
					} {
						for _, cs := range []string{
							``, `{}`, `{"_typeName":"VirtualMachineConfigSpec"}`,
							`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep"}`,
							`{"annotation":"keep"}`,
						} {
							hub := &vmopv1.VirtualMachineClass{
								ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "ns"},
								Spec: vmopv1.VirtualMachineClassSpec{
									UnlistedFieldPolicy: policy,
									Hardware: vmopv1.VirtualMachineClassHardware{
										Version: &vmopv1.IntRange{
											Min: ptrTo[int32](15), Max: ptrTo[int32](21), Default: ptrTo[int32](19),
										},
									},
								},
							}
							if cs != "" {
								hub.Spec.ConfigSpec = json.RawMessage(cs)
							}
							back := toHub(fromHub(hub))
							// An unset policy restores as Deny.
							want := policy
							if want == "" {
								want = vmopv1.UnlistedFieldPolicyDeny
							}
							Expect(back.Spec.UnlistedFieldPolicy).To(Equal(want))
							Expect(back.Spec.Hardware.Version).To(Equal(hub.Spec.Hardware.Version))
							if cs == "" {
								Expect(back.Spec.ConfigSpec).To(BeNil())
							} else {
								Expect(back.Spec.ConfigSpec).To(MatchJSON(cs))
							}
						}
					}
				})

				It("stores the policy and the range in the conversion annotation", func() {
					hub := &vmopv1.VirtualMachineClass{
						ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "ns"},
						Spec: vmopv1.VirtualMachineClassSpec{
							UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow,
							Hardware: vmopv1.VirtualMachineClassHardware{
								Version: &vmopv1.IntRange{Max: ptrTo[int32](21), Default: ptrTo[int32](19)},
							},
						},
					}
					spoke := fromHub(hub)
					var data map[string]map[string]json.RawMessage
					Expect(json.Unmarshal(
						[]byte(spoke.(metav1.Object).GetAnnotations()[utilconversion.AnnotationKey]),
						&data)).To(Succeed())
					Expect(data["spec"]["unlistedFieldPolicy"]).To(MatchJSON(`"Allow"`))
					Expect(data["spec"]["hardware"]).To(MatchJSON(`{"instanceStorage":{},"version":{"max":21,"default":19}}`))
				})
			})

			Context("an older writer", func() {
				classWithRange := func() *vmopv1.VirtualMachineClass {
					return &vmopv1.VirtualMachineClass{
						ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "ns"},
						Spec: vmopv1.VirtualMachineClassSpec{
							UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow,
							Hardware: vmopv1.VirtualMachineClassHardware{
								Version: &vmopv1.IntRange{
									Min: ptrTo[int32](15), Max: ptrTo[int32](21), Default: ptrTo[int32](19),
								},
							},
							ConfigSpec: json.RawMessage(`{"_typeName":"VirtualMachineConfigSpec"}`),
						},
					}
				}

				It("restores the range and the policy when it leaves the version alone", func() {
					spoke := fromHub(classWithRange())
					patchSpoke(spoke, `{"spec":{"hardware":{"cpus":4}}}`)
					hub := toHub(spoke)
					Expect(hub.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyAllow))
					Expect(hub.Spec.Hardware.Version).To(Equal(classWithRange().Spec.Hardware.Version))
				})

				It("replaces the default it changes and keeps the bounds that still hold", func() {
					spoke := fromHub(classWithRange())
					patchSpoke(spoke, `{"spec":{"configSpec":{"_typeName":"VirtualMachineConfigSpec","version":"vmx-20"}}}`)
					hub := toHub(spoke)
					Expect(hub.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyAllow))
					Expect(hub.Spec.Hardware.Version).To(Equal(&vmopv1.IntRange{
						Min: ptrTo[int32](15), Max: ptrTo[int32](21), Default: ptrTo[int32](20),
					}))
					Expect(hub.Spec.ConfigSpec).To(MatchJSON(`{"_typeName":"VirtualMachineConfigSpec"}`))
				})

				It("drops a bound its new default violates", func() {
					spoke := fromHub(classWithRange())
					patchSpoke(spoke, `{"spec":{"configSpec":{"_typeName":"VirtualMachineConfigSpec","version":"vmx-22"}}}`)
					Expect(toHub(spoke).Spec.Hardware.Version).To(Equal(&vmopv1.IntRange{
						Min: ptrTo[int32](15), Default: ptrTo[int32](22),
					}))

					spoke = fromHub(classWithRange())
					patchSpoke(spoke, `{"spec":{"configSpec":{"_typeName":"VirtualMachineConfigSpec","version":"vmx-13"}}}`)
					Expect(toHub(spoke).Spec.Hardware.Version).To(Equal(&vmopv1.IntRange{
						Max: ptrTo[int32](21), Default: ptrTo[int32](13),
					}))
				})

				It("sets a version on a class that had none", func() {
					hub := classWithRange()
					hub.Spec.Hardware.Version = nil
					spoke := fromHub(hub)
					patchSpoke(spoke, `{"spec":{"configSpec":{"_typeName":"VirtualMachineConfigSpec","version":"vmx-17"}}}`)
					Expect(toHub(spoke).Spec.Hardware.Version).To(Equal(
						&vmopv1.IntRange{Default: ptrTo[int32](17)}))
				})

				It("leaves {} when it removes the version, since bounds need a default", func() {
					spoke := fromHub(classWithRange())
					patchSpoke(spoke, `{"spec":{"configSpec":{"_typeName":"VirtualMachineConfigSpec"}}}`)
					hub := toHub(spoke)
					Expect(hub.Spec.Hardware.Version).To(Equal(&vmopv1.IntRange{}))
					Expect(hub.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyAllow))
				})
			})
		})
	}
})

var _ = Describe("VMClassInstance unlistedFieldPolicy and hardware.version conversion", Label("api"), func() {
	for _, version := range []struct {
		name     string
		newSpoke func() ctrlconversion.Convertible
	}{
		{"v1alpha4", func() ctrlconversion.Convertible { return &vmopv1a4.VirtualMachineClassInstance{} }},
		{"v1alpha5", func() ctrlconversion.Convertible { return &vmopv1a5.VirtualMachineClassInstance{} }},
	} {
		Context(version.name, func() {
			newHub := func() *vmopv1.VirtualMachineClassInstance {
				return &vmopv1.VirtualMachineClassInstance{
					ObjectMeta: metav1.ObjectMeta{Name: "i", Namespace: "ns"},
					Spec: vmopv1.VirtualMachineClassInstanceSpec{
						VirtualMachineClassSpec: vmopv1.VirtualMachineClassSpec{
							UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyAllow,
							Hardware: vmopv1.VirtualMachineClassHardware{
								Version: &vmopv1.IntRange{
									Min: ptrTo[int32](15), Max: ptrTo[int32](21), Default: ptrTo[int32](19),
								},
							},
							ConfigSpec: json.RawMessage(`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep"}`),
						},
					},
				}
			}

			It("keeps the policy and the range through a round trip", func() {
				hub := newHub()
				spoke := version.newSpoke()
				Expect(spoke.ConvertFrom(hub)).To(Succeed())
				var back vmopv1.VirtualMachineClassInstance
				Expect(spoke.ConvertTo(&back)).To(Succeed())
				Expect(back.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyAllow))
				Expect(back.Spec.Hardware.Version).To(Equal(hub.Spec.Hardware.Version))
				Expect(back.Spec.ConfigSpec).To(MatchJSON(string(hub.Spec.ConfigSpec)))
			})

			It("writes Deny and moves the version for an older instance", func() {
				spoke := version.newSpoke()
				Expect(json.Unmarshal([]byte(`{
					"metadata":{"name":"i","namespace":"ns"},
					"spec":{"hardware":{"cpus":2,"memory":"1Gi"},
						"configSpec":{"_typeName":"VirtualMachineConfigSpec","version":"vmx-18"}}}`), spoke)).To(Succeed())
				var hub vmopv1.VirtualMachineClassInstance
				Expect(spoke.ConvertTo(&hub)).To(Succeed())
				Expect(hub.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))
				Expect(hub.Spec.Hardware.Version).To(Equal(&vmopv1.IntRange{Default: ptrTo[int32](18)}))
				Expect(string(hub.Spec.ConfigSpec)).NotTo(ContainSubstring("version"))
			})
		})
	}
})
