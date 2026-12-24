/*
Copyright 2019 The Kubernetes Authors.
Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at
    http://www.apache.org/licenses/LICENSE-2.0
Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package fuzztests

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"slices"
	"time"

	//nolint:depguard
	"github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/google/go-cmp/cmp"
	"k8s.io/apimachinery/pkg/api/apitesting/fuzzer"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	metafuzzer "k8s.io/apimachinery/pkg/apis/meta/fuzzer"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	runtimeserializer "k8s.io/apimachinery/pkg/runtime/serializer"
	ctrlconversion "sigs.k8s.io/controller-runtime/pkg/conversion"
	"sigs.k8s.io/randfill"

	"github.com/vmware-tanzu/vm-operator/api/utilconversion"
	vmopv1a1 "github.com/vmware-tanzu/vm-operator/api/v1alpha1"
	vmopv1a2 "github.com/vmware-tanzu/vm-operator/api/v1alpha2"
	vmopv1a3 "github.com/vmware-tanzu/vm-operator/api/v1alpha3"
	vmopv1a4 "github.com/vmware-tanzu/vm-operator/api/v1alpha4"
	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
)

// GetFuzzer returns a new fuzzer to be used for testing.
func GetFuzzer(scheme *runtime.Scheme, funcs ...fuzzer.FuzzerFuncs) *randfill.Filler {
	funcs = append([]fuzzer.FuzzerFuncs{
		metafuzzer.Funcs,
		func(_ runtimeserializer.CodecFactory) []interface{} {
			return []interface{}{
				// Custom fuzzer for metav1.Time pointers which weren't
				// fuzzed and always resulted in `nil` values.
				// This implementation is somewhat similar to the one provided
				// in the metafuzzer.Funcs.
				func(input **metav1.Time, c randfill.Continue) {
					if c.Bool() {
						// Leave the Time sometimes nil to also get coverage for this case.
						return
					}
					now := metav1.NewTime(time.Now().Add(time.Duration(-c.Intn(3600)) * time.Second)).Rfc3339Copy()
					*input = &now
				},
				// Custom fuzzer for intstr.IntOrString which does not get fuzzed otherwise.
				func(in **intstr.IntOrString, c randfill.Continue) {
					if c.Bool() {
						// Leave the IntOrString sometimes nil to also get coverage for this case.
						return
					}
					if c.Bool() {
						// Set the IntOrString sometimes empty to also get coverage for this case.
						*in = &intstr.IntOrString{}
						return
					}
					v := intstr.FromInt32(c.Int31n(50))
					*in = &v
				},
			}
		},
	}, funcs...)
	return fuzzer.FuzzerFor(
		fuzzer.MergeFuzzerFuncs(funcs...),
		rand.NewSource(rand.Int63()), //nolint:gosec
		runtimeserializer.NewCodecFactory(scheme),
	)
}

// FuzzTestFuncInput contains input parameters
// for the FuzzTestFunc function.
type FuzzTestFuncInput struct {
	Scheme *runtime.Scheme

	Hub              ctrlconversion.Hub
	HubAfterMutation func(ctrlconversion.Hub)

	Spoke                      ctrlconversion.Convertible
	SpokeAfterMutation         func(convertible ctrlconversion.Convertible)
	SkipSpokeAnnotationCleanup bool

	FuzzerFuncs []fuzzer.FuzzerFuncs
}

func SpokeHubSpoke(input FuzzTestFuncInput) {
	fuzzer := GetFuzzer(input.Scheme, input.FuzzerFuncs...)

	for range 10000 {
		// Create the spoke and fuzz it
		spokeBefore := input.Spoke.DeepCopyObject().(ctrlconversion.Convertible)
		fuzzer.Fill(spokeBefore)

		// First convert spoke to hub
		hubCopy := input.Hub.DeepCopyObject().(ctrlconversion.Hub)
		gomega.ExpectWithOffset(1, spokeBefore.ConvertTo(hubCopy)).To(gomega.Succeed())

		// Convert hub back to spoke and check if the resulting spoke is equal to the spoke before the round trip
		spokeAfter := input.Spoke.DeepCopyObject().(ctrlconversion.Convertible)
		gomega.ExpectWithOffset(1, spokeAfter.ConvertFrom(hubCopy)).To(gomega.Succeed())

		// Remove data annotation eventually added by ConvertFrom for avoiding data loss in hub-spoke-hub round trips
		// NOTE: There are use case when we want to skip this operation, e.g. if the spoke object does not have ObjectMeta (e.g. kubeadm types).
		if !input.SkipSpokeAnnotationCleanup {
			metaAfter := spokeAfter.(metav1.Object)
			delete(metaAfter.GetAnnotations(), utilconversion.AnnotationKey)
		}

		if input.SpokeAfterMutation != nil {
			input.SpokeAfterMutation(spokeAfter)
		}

		if !apiequality.Semantic.DeepEqual(spokeBefore, spokeAfter) {
			diff := cmp.Diff(spokeBefore, spokeAfter)
			gomega.ExpectWithOffset(1, false).To(gomega.BeTrue(), diff)
		}
	}
}

func HubSpokeHub(input FuzzTestFuncInput) {
	fuzzer := GetFuzzer(input.Scheme, input.FuzzerFuncs...)

	for range 10000 {
		// Create the hub and fuzz it
		hubBefore := input.Hub.DeepCopyObject().(ctrlconversion.Hub)
		fuzzer.Fill(hubBefore)

		// First convert hub to spoke
		dstCopy := input.Spoke.DeepCopyObject().(ctrlconversion.Convertible)
		gomega.ExpectWithOffset(1, dstCopy.ConvertFrom(hubBefore)).To(gomega.Succeed())

		// Convert spoke back to hub and check if the resulting hub is equal to the hub before the round trip
		hubAfter := input.Hub.DeepCopyObject().(ctrlconversion.Hub)
		gomega.ExpectWithOffset(1, dstCopy.ConvertTo(hubAfter)).To(gomega.Succeed())

		if input.HubAfterMutation != nil {
			input.HubAfterMutation(hubAfter)
		}

		if !apiequality.Semantic.DeepEqual(hubBefore, hubAfter) {
			diff := cmp.Diff(hubBefore, hubAfter)
			gomega.ExpectWithOffset(1, false).To(gomega.BeTrue(), diff)
		}
	}
}

// ClassPolicyFuzzerFuncs limits fuzz inputs to JSON-representable class values.
// In particular, a pointer to a nil slice is encoded as null, not an explicit
// empty array.
func ClassPolicyFuzzerFuncs(_ runtimeserializer.CodecFactory) []interface{} {
	return []interface{}{
		// A v1alpha6 class holds the vCPU count as 32 bits, so a larger legacy
		// count does not round trip.
		func(in *vmopv1a1.VirtualMachineClassHardware, c randfill.Continue) {
			c.FillNoCustom(in)
			in.Cpus = int64(int32(in.Cpus)) //nolint:gosec
		},
		func(in *vmopv1a2.VirtualMachineClassHardware, c randfill.Continue) {
			c.FillNoCustom(in)
			in.Cpus = int64(int32(in.Cpus)) //nolint:gosec
		},
		func(in *vmopv1a3.VirtualMachineClassHardware, c randfill.Continue) {
			c.FillNoCustom(in)
			in.Cpus = int64(int32(in.Cpus)) //nolint:gosec
		},
		func(in *vmopv1a4.VirtualMachineClassHardware, c randfill.Continue) {
			c.FillNoCustom(in)
			in.Cpus = int64(int32(in.Cpus)) //nolint:gosec
		},
		func(in *vmopv1a5.VirtualMachineClassHardware, c randfill.Continue) {
			c.FillNoCustom(in)
			in.Cpus = int64(int32(in.Cpus)) //nolint:gosec
		},
		func(in *vmopv1.VirtualMachineClass, c randfill.Continue) {
			c.FillNoCustom(in)
			// An unset policy restores as Deny, so only valid values round trip.
			in.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
			if c.Bool() {
				in.Spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyAllow
			}
			// An older version has no status. The API server keeps the stored
			// status when an older client writes, so down conversion drops it.
			in.Status = vmopv1.VirtualMachineClassStatus{}
			// Keep projection-dependent fields within their representable domain.
			if cpu := in.Spec.CPUAdvanced; cpu != nil {
				if cpu.LatencySensitivity != nil {
					levels := []string{
						string(vmopv1.VirtualMachineLatencySensitivityNormal),
						string(vmopv1.VirtualMachineLatencySensitivityHigh),
						string(vmopv1.VirtualMachineLatencySensitivityHighWithHyperthreading),
					}
					value := levels[c.Intn(len(levels))]
					policy := &vmopv1.EnumPolicy{Default: &value}
					if c.Intn(2) == 0 {
						// Keep an allowed list that contains the default.
						allowed := append([]string(nil), levels...)
						policy.Allowed = &allowed
					}
					if c.Intn(2) == 0 {
						required := c.Intn(2) == 0
						policy.Required = &required
					}
					cpu.LatencySensitivity = policy
				}
				if cpu.Topology != nil && cpu.Topology.VNUMANodeCount != nil {
					counts := []int32{0, 1, 2, 4}
					cpu.Topology.VNUMANodeCount = vmopv1.FixedClassInt(counts[c.Intn(len(counts))])
					cpu.Topology.CoresPerSocket = vmopv1.FixedClassInt(2)
					in.Spec.CPU = vmopv1.FixedClassInt(4)
				}
			}
			if adv := in.Spec.Advanced; adv != nil {
				// Node IDs are unique and nonnegative, and ExtraConfig defaults
				// use unique keys that no typed field owns.
				if adv.PNUMANodeAffinity != nil && adv.PNUMANodeAffinity.Default != nil {
					members := []int32{}
					for _, n := range *adv.PNUMANodeAffinity.Default {
						if n < 0 {
							// Not -n, which overflows for math.MinInt32.
							n = -(n + 1)
						}
						if !slices.Contains(members, n) {
							members = append(members, n)
						}
					}
					adv.PNUMANodeAffinity.Default = &members
				}
				if adv.ExtraConfig != nil {
					seen := map[string]bool{}
					defaults := []vmopv1common.KeyValuePair{}
					for i, item := range adv.ExtraConfig.Default {
						item.Key = fmt.Sprintf("example.fuzz%d", i)
						if !seen[item.Key] {
							seen[item.Key] = true
							defaults = append(defaults, item)
						}
					}
					adv.ExtraConfig.Default = defaults
				}
			}
			// A hub class holds no raw key that a typed field can express: up
			// conversion promotes it, and the class webhook rejects it. Include
			// ConfigSpecs with other raw keys, with and without typed policies.
			configSpecs := []string{
				`{"_typeName":"VirtualMachineConfigSpec"}`,
				`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep"}`,
				// Allocations hold only the members with no typed field.
				// The typed resources, if any, extend them.
				`{"_typeName":"VirtualMachineConfigSpec","memoryAllocation":{}}`,
				`{"_typeName":"VirtualMachineConfigSpec","cpuAllocation":{"shares":{"level":"high","shares":0}},"memoryAllocation":{"expandableReservation":false}}`,
			}
			in.Spec.ConfigSpec = json.RawMessage(configSpecs[c.Intn(len(configSpecs))])
			// A typed default supplies its ConfigSpec setting, so a hub class
			// holds no raw copy of it.
			vmopv1.DropElevatedClassConfigSpecKeys(&in.Spec)
			data, err := json.Marshal(in)
			if err != nil {
				panic(err)
			}
			*in = vmopv1.VirtualMachineClass{}
			if err := json.Unmarshal(data, in); err != nil {
				panic(err)
			}
		},
		// Half of the device policies have the fixed shape a converted class
		// gets, so the fuzzer exercises it alongside arbitrary policies.
		func(in *vmopv1.VGPUDeviceListPolicy, c randfill.Continue) {
			c.FillNoCustom(in)
			if c.Bool() {
				var devices []vmopv1.VGPUDevice
				c.Fill(&devices)
				if p := vmopv1.ClassVGPUPolicy(devices); p != nil {
					*in = *p
				}
			}
		},
		func(in *vmopv1.DynamicDirectPathIODeviceListPolicy, c randfill.Continue) {
			c.FillNoCustom(in)
			if c.Bool() {
				var devices []vmopv1.DynamicDirectPathIODevice
				c.Fill(&devices)
				if p := vmopv1.ClassDynamicDirectPathIOPolicy(devices); p != nil {
					*in = *p
				}
			}
		},
		// Only the Nvidia vGPU type exists, and an older version has no type.
		func(in *vmopv1.VGPUDevice, c randfill.Continue) {
			c.FillNoCustom(in)
			in.Type = ""
			if c.Bool() {
				in.Type = vmopv1.VirtualMachineVGPUTypeNVIDIA
			}
		},
	}
}
