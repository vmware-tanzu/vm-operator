// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package flexvmclasses

import (
	"context"
	"fmt"
	"os"
	"time"

	ginkgo "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
)

const fullMemoryReservationMsg = "requires full guest memory reservation"

// VMDeviceMemorySpec verifies that the VM validating webhook requires full
// guest memory reservation for a VM with a vGPU or DirectPath I/O device
// (spec.hardware.vGPUs, spec.hardware.dynamicDirectPathIODevices), and that a
// VM of a fixed class from before Flex VM Classes is unaffected: such a class
// keeps its own full-reservation check and its VMs carry no devices in their
// spec.
//
// Every check is a server-side dry run, so no VM is created and no GPU or
// passthrough hardware is needed. The webhook also still rejects the Flex
// device fields as not supported yet, so the specs assert on the reservation
// message alone. The update path is covered by webhook unit tests.
func VMDeviceMemorySpec(ctx context.Context, inputGetter func() SpecInput) {
	const specName = "flex-vm-device-memory"

	var (
		input        SpecInput
		client       ctrlclient.Client
		namespace    string
		linuxVMIName string
		className    string
		storageClass string
	)

	ginkgo.BeforeEach(func() {
		if phase := os.Getenv("FLEX_UPGRADE_PHASE"); phase != "" {
			ginkgo.Skip(fmt.Sprintf("FLEX_UPGRADE_PHASE=%s selects the staged upgrade specs only", phase))
		}

		input = inputGetter()
		Expect(input.Config).ToNot(BeNil(),
			"Invalid argument. input.Config can't be nil when calling %s spec", specName)
		Expect(input.ClusterProxy).ToNot(BeNil(),
			"Invalid argument. input.ClusterProxy can't be nil when calling %s spec", specName)
		Expect(input.WCPClient).ToNot(BeNil(),
			"Invalid argument. input.WCPClient can't be nil when calling %s spec", specName)
		Expect(input.WCPNamespaceName).ToNot(BeEmpty(),
			"Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", specName)

		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)
		skipper.SkipUnlessSupervisorCapabilityEnabled(
			input.Config.SupervisorCapabilities, consts.VMServiceClasslessVMCapabilityName)

		client = input.ClusterProxy.GetClient()
		namespace = input.WCPNamespaceName

		resources := input.Config.InfraConfig.ManagementClusterConfig.Resources
		className = resources.VMClassName
		storageClass = resources.StorageClassName
		linuxVMIName = vmoperator.WaitForVirtualMachineImageName(
			ctx, &input.Config.Config, client, namespace,
			vmservice.GetDefaultImageDisplayName(resources))
	})

	newVM := func(prefix, class string) *vmopv1.VirtualMachine {
		return &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Name:      fmt.Sprintf("%s-%s", prefix, capiutil.RandomString(4)),
				Namespace: namespace,
			},
			Spec: vmopv1.VirtualMachineSpec{
				ClassName:    class,
				ImageName:    linuxVMIName,
				StorageClass: storageClass,
				PowerState:   vmopv1.VirtualMachinePowerStateOff,
			},
		}
	}

	devices := map[string]func(*vmopv1.VirtualMachine){
		"a vGPU": func(vm *vmopv1.VirtualMachine) {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				VGPUs: []vmopv1.VirtualMachineVGPUDevice{{
					Name:        "gpu0",
					ProfileName: "e2e-profile",
				}},
			}
		},
		"a DirectPath I/O device": func(vm *vmopv1.VirtualMachine) {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				DynamicDirectPathIODevices: []vmopv1.VirtualMachineDynamicDirectPathIODevice{{
					Name:     "dev0",
					VendorID: ptr.To(int64(0x10de)),
					DeviceID: ptr.To(int64(0x1234)),
				}},
			}
		},
	}

	// New behavior.
	for name, set := range devices {
		ginkgo.It(fmt.Sprintf("rejects a VM with %s and no full memory reservation", name),
			ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
				vm := newVM("flex-devmem", className)
				set(vm)
				vm.Spec.Memory = ptr.To(resource.MustParse("2Gi"))

				for _, reservation := range []struct {
					what string
					set  func()
				}{
					{"no reservation", func() {}},
					{"a partial request", func() {
						vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
							Requests: &vmopv1.VirtualMachineResourceQuantity{
								Memory: ptr.To(resource.MustParse("1Gi")),
							},
						}
					}},
				} {
					reservation.set()
					err := client.Create(ctx, vm.DeepCopy(), ctrlclient.DryRunAll)
					Expect(err).To(HaveOccurred(), reservation.what)
					Expect(err.Error()).To(ContainSubstring("spec.resources.requests.memory"), reservation.what)
					Expect(err.Error()).To(ContainSubstring(fullMemoryReservationMsg), reservation.what)
				}
			})

		ginkgo.It(fmt.Sprintf("does not reject a VM with %s for memory when it is fully reserved", name),
			ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
				for _, reserve := range []struct {
					what string
					set  func(*vmopv1.VirtualMachine)
				}{
					{"the reservation lock", func(vm *vmopv1.VirtualMachine) {
						vm.Spec.MemoryAdvanced = &vmopv1.VirtualMachineMemoryAdvancedSpec{
							ReservationLockedToMax: ptr.To(true),
						}
					}},
					{"a request equal to memory", func(vm *vmopv1.VirtualMachine) {
						vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{
							Requests: &vmopv1.VirtualMachineResourceQuantity{
								Memory: ptr.To(resource.MustParse("2Gi")),
							},
						}
					}},
				} {
					vm := newVM("flex-devmem-ok", className)
					set(vm)
					vm.Spec.Memory = ptr.To(resource.MustParse("2Gi"))
					reserve.set(vm)

					// The Flex device fields are still gated as not supported
					// yet, so the create is rejected, but not for memory.
					err := client.Create(ctx, vm, ctrlclient.DryRunAll)
					if err != nil {
						Expect(err.Error()).ToNot(ContainSubstring(fullMemoryReservationMsg), reserve.what)
					}
				}
			})
	}

	// Existing behavior: the check applies to devices in the VM spec only.
	ginkgo.Context("existing VM admission is unaffected", func() {
		ginkgo.It("admits a v1alpha6 VM without devices and without a memory reservation",
			ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
				vm := newVM("flex-devmem-none", className)
				vm.Spec.Memory = ptr.To(resource.MustParse("2Gi"))
				Expect(client.Create(ctx, vm, ctrlclient.DryRunAll)).To(Succeed())
			})

		// A class written through the VI admin API with a vGPU keeps its own
		// full-reservation check, so its VMs are fully reserved by the class
		// and carry no device in their spec.
		ginkgo.It("admits VMs of a fixed class with a vGPU through v1alpha6 and v1alpha5",
			ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
				fixedClass := "flex-devmem-" + capiutil.RandomString(6)
				Expect(input.WCPClient.CreateVMClass(wcp.VMClassSpec{
					ID: fixedClass, CPUCount: new(2), MemoryMB: new(2048),
					MemoryReservation: new(100),
					Devices: wcp.VirtualDevices{
						VGPUDevices: []wcp.VGPUDevice{{ProfileName: "mockup-vmiop"}},
					},
				})).To(Succeed(), "failed to create legacy VM class %s", fixedClass)
				ginkgo.DeferCleanup(func() {
					vmservice.VerifyVMClassDeletion(input.WCPClient, fixedClass)
				})
				Expect(vmservice.EnsureNamespaceHasAccess(
					input.WCPClient, fixedClass, namespace)).To(Succeed())

				Eventually(func(g Gomega) {
					g.Expect(client.Get(ctx, ctrlclient.ObjectKey{
						Namespace: namespace, Name: fixedClass,
					}, &vmopv1.VirtualMachineClass{})).To(Succeed())
				}, 5*time.Minute, 5*time.Second).Should(Succeed())

				Expect(client.Create(ctx,
					newVM("flex-devmem-fixed-a6", fixedClass),
					ctrlclient.DryRunAll)).To(Succeed())

				Expect(client.Create(ctx, &vmopv1a5.VirtualMachine{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "flex-devmem-fixed-a5-" + capiutil.RandomString(4),
						Namespace: namespace,
					},
					Spec: vmopv1a5.VirtualMachineSpec{
						ClassName:    fixedClass,
						ImageName:    linuxVMIName,
						StorageClass: storageClass,
						PowerState:   vmopv1a5.VirtualMachinePowerStateOff,
					},
				}, ctrlclient.DryRunAll)).To(Succeed())
			})
	})
}
