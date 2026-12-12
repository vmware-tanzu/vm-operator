// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package v1alpha2_test

import (
	"encoding/json"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"reflect"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/apitesting/fuzzer"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/runtime"
	runtimeserializer "k8s.io/apimachinery/pkg/runtime/serializer"
	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"
	"sigs.k8s.io/randfill"

	"github.com/vmware-tanzu/vm-operator/api/test/utilconversion/fuzztests"
	vmopv1a2 "github.com/vmware-tanzu/vm-operator/api/v1alpha2"
	vmopv1a2sysprep "github.com/vmware-tanzu/vm-operator/api/v1alpha2/sysprep"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1sysprep "github.com/vmware-tanzu/vm-operator/api/v1alpha6/sysprep"
)

var _ = Describe("FuzzyConversion", Label("api", "fuzz"), func() {

	var (
		scheme *runtime.Scheme
		input  fuzztests.FuzzTestFuncInput
	)

	BeforeEach(func() {
		scheme = runtime.NewScheme()
		Expect(vmopv1a2.AddToScheme(scheme)).To(Succeed())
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
				Spoke:  &vmopv1a2.VirtualMachine{},
				SpokeAfterMutation: func(convertible ctrlconversion.Convertible) {
					vm := convertible.(*vmopv1a2.VirtualMachine)
					// This field was removed in v1a3 but we'll try to populate it
					// back that doesn't work with random fuzzed data.
					vm.Status.Image = nil
				},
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
				Hub:   &vmopv1.VirtualMachineClass{},
				Spoke: &vmopv1a2.VirtualMachineClass{},
				FuzzerFuncs: []fuzzer.FuzzerFuncs{fuzztests.ClassPolicyFuzzerFuncs, legacyClassCPUFuzzerFuncs,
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

	Context("VirtualMachineImage", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				Hub:    &vmopv1.VirtualMachineImage{},
				Spoke:  &vmopv1a2.VirtualMachineImage{},
				FuzzerFuncs: []fuzzer.FuzzerFuncs{
					overrideVirtualMachineImageFieldsFuncs,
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

	Context("ClusterVirtualMachineImage", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				Hub:    &vmopv1.ClusterVirtualMachineImage{},
				Spoke:  &vmopv1a2.ClusterVirtualMachineImage{},
				FuzzerFuncs: []fuzzer.FuzzerFuncs{
					overrideVirtualMachineImageFieldsFuncs,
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

	Context("VirtualMachinePublishRequest", func() {
		BeforeEach(func() {
			input = fuzztests.FuzzTestFuncInput{
				Scheme: scheme,
				Hub:    &vmopv1.VirtualMachinePublishRequest{},
				Spoke:  &vmopv1a2.VirtualMachinePublishRequest{},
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
				Spoke:  &vmopv1a2.VirtualMachineService{},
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
				Spoke:  &vmopv1a2.VirtualMachineSetResourcePolicy{},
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
				Spoke:  &vmopv1a2.VirtualMachineWebConsoleRequest{},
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
				Spoke:  &vmopv1a2.VirtualMachineGroup{},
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
		Expect(vmopv1a2.AddToScheme(scheme)).To(Succeed())
		Expect(vmopv1.AddToScheme(scheme)).To(Succeed())
		vm1 := &vmopv1a2.VirtualMachine{}
		vm2 := &vmopv1.VirtualMachine{}
		Expect(scheme.Convert(vm1, vm2, nil)).To(Succeed())
	})
})

func overrideVirtualMachineFieldsFuncs(codecs runtimeserializer.CodecFactory) []interface{} {
	return []interface{}{
		func(vmSpec *vmopv1a2.VirtualMachineSpec, c randfill.Continue) {
			c.FillNoCustom(vmSpec)

			if bs := vmSpec.Bootstrap; bs != nil {
				if bs.Sysprep != nil && bs.Sysprep.Sysprep != nil {
					sysPrep := vmSpec.Bootstrap.Sysprep.Sysprep

					// In v1a3, GUIRunOnce was changed to a pointer field. Change the empty slice into a nil
					// field so reflect.DeepEqual() determines correctly if GUIRunOnce is unset.
					if len(sysPrep.GUIRunOnce.Commands) == 0 {
						sysPrep.GUIRunOnce.Commands = nil
					}

					// In v1a3, UserData was changed to a non-pointer field. Change a nil pointer into an
					// empty struct.
					if sysPrep.UserData == nil {
						sysPrep.UserData = &vmopv1a2sysprep.UserData{}
					}

					// In v1a3, JoinDomain was removed and instead the Spec.Network.DomainName
					// is used.
					if sysPrep.Identification != nil && sysPrep.Identification.JoinDomain != "" {
						if vmSpec.Network == nil {
							vmSpec.Network = &vmopv1a2.VirtualMachineNetworkSpec{}
						}
					}
				}
			}
		},
		func(vmSpec *vmopv1.VirtualMachineSpec, c randfill.Continue) {
			c.FillNoCustom(vmSpec)

			// TODO: Conversion
			if vmSpec.Class != nil {
				vmSpec.Class = nil
			}

			if bs := vmSpec.Bootstrap; bs != nil {
				if bs.Sysprep != nil && bs.Sysprep.Sysprep != nil {
					sysPrep := vmSpec.Bootstrap.Sysprep

					if sysPrep.Sysprep.GUIRunOnce != nil {
						if len(sysPrep.Sysprep.GUIRunOnce.Commands) == 0 {
							sysPrep.Sysprep.GUIRunOnce = nil
						}
					}

					// Match the check done in sysprep conversion.
					if reflect.DeepEqual(sysPrep.Sysprep, &vmopv1sysprep.Sysprep{}) {
						sysPrep.Sysprep = nil
					}
				}
			}
		},
		func(vmStatus *vmopv1a2.VirtualMachineStatus, c randfill.Continue) {
			c.FillNoCustom(vmStatus)

			// This field was removed in v1a3.
			vmStatus.Image = nil
		},
		func(msg *json.RawMessage, c randfill.Continue) {
			*msg = []byte(`{"foo":"bar"}`)
		},
	}
}

func overrideVirtualMachineImageFieldsFuncs(codecs runtimeserializer.CodecFactory) []interface{} {
	return []interface{}{
		func(vmiStatus *vmopv1.VirtualMachineImageStatus, c randfill.Continue) {
			c.FillNoCustom(vmiStatus)

			// Since only VMOP updates the CVMI/VMI's we didn't bother
			// with conversion when adding this field.
			vmiStatus.Disks = nil
			vmiStatus.Type = ""
		},
	}
}

func ptrOf[T any](v T) *T {
	return &v
}

// legacyClassCPUFuzzerFuncs leaves the CPU of a legacy class allocation unset.
// It is in cores, which the conversion cannot turn into a CPU frequency
// without host data. The class upgrade step converts it later, so until then a
// legacy CPU does not survive a round trip through the hub version.
func legacyClassCPUFuzzerFuncs(_ runtimeserializer.CodecFactory) []interface{} {
	return []interface{}{
		func(in *vmopv1a2.VirtualMachineResourceSpec, c randfill.Continue) {
			c.FillNoCustom(in)
			in.Cpu = resource.Quantity{}
		},
	}
}
