// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package flexvmclasses

import (
	"bytes"
	"context"
	"fmt"
	"time"

	ginkgo "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/manifestbuilders"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
)

// ClassResourcesSpec verifies how VM class resources (size, requests and
// limits) are exposed and realized. Every new behavior is paired with a check
// of the existing behavior it must not break: classes created through the
// VI admin API, the v1alpha5 API, and writers that predate v1alpha6 ranges.
func ClassResourcesSpec(ctx context.Context, inputGetter func() SpecInput) {
	const specName = "flex-vm-classes-class-resources"

	var (
		input     SpecInput
		proxy     *common.VMServiceClusterProxy
		client    ctrlclient.Client
		vimClient *vim25.Client
		imageName string
		storage   string
	)

	ginkgo.BeforeEach(func() {
		input = inputGetter()
		Expect(input.Config).NotTo(BeNil(), "Invalid argument. input.Config can't be nil when calling %s spec", specName)
		Expect(input.ClusterProxy).NotTo(BeNil(), "Invalid argument. input.ClusterProxy can't be nil when calling %s spec", specName)
		Expect(input.WCPClient).NotTo(BeNil(), "Invalid argument. input.WCPClient can't be nil when calling %s spec", specName)
		Expect(input.WCPNamespaceName).NotTo(BeEmpty(), "Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", specName)

		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)
		skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.VMServiceClasslessVMCapabilityName)
		if phase := StagedUpgradePhase(); phase != "" {
			ginkgo.Skip(fmt.Sprintf("%s=%s selects the staged upgrade specs only", UpgradePhaseEnv, phase))
		}

		proxy = input.ClusterProxy.(*common.VMServiceClusterProxy)
		client = proxy.GetClient()
		resources := input.Config.InfraConfig.ManagementClusterConfig.Resources
		storage = resources.StorageClassName
		imageName = vmoperator.WaitForVirtualMachineImageName(ctx, &input.Config.Config, client, input.WCPNamespaceName, vmservice.GetDefaultImageDisplayName(resources))

		vimClient = vcenter.NewVimClientFromKubeconfigWithLogout(ctx, proxy.GetKubeconfigPath())
	})

	// Specs for classes with min/max ranges are added with the v2 class API
	// (T912, vmop-4327): no supported path can author such a class today,
	// because the standard E2E user cannot write classes through the Kubernetes
	// API and the VI admin API cannot express ranges.

	// New behavior: the installed class CRDs print the size defaults and
	// reject zero or negative limits and zero request defaults. Classes cannot be written by the E2E
	// user, so this reads the installed schema; envtest covers admission.
	ginkgo.It("publishes the v1alpha6 class size columns and request and limit rules", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		names := []string{"virtualmachineclasses"}
		// The class instance CRD is installed only with immutable classes.
		if input.Config.SupervisorCapabilities[consts.VMServiceImmutableClassesCapabilityName] {
			names = append(names, "virtualmachineclassinstances")
		}
		for _, name := range names {
			version := classCRDVersion(ctx, client, name+".vmoperator.vmware.com", "v1alpha6")
			columns, _, err := unstructured.NestedSlice(version, "additionalPrinterColumns")
			Expect(err).NotTo(HaveOccurred())
			paths := map[string]any{}
			for _, column := range columns {
				column := column.(map[string]any)
				paths[column["name"].(string)] = column["jsonPath"]
			}
			Expect(paths).To(HaveKeyWithValue("CPU", ".spec.cpu.default"), name)
			Expect(paths).To(HaveKeyWithValue("Memory", ".spec.memory.default"), name)

			rules, _, err := unstructured.NestedSlice(version,
				"schema", "openAPIV3Schema", "properties", "spec", "properties", "resources", "properties", "limits", "x-kubernetes-validations")
			Expect(err).NotTo(HaveOccurred())
			Expect(rules).To(ContainElement(HaveKeyWithValue("message", "limits must be greater than 0")), name)

			rules, _, err = unstructured.NestedSlice(version,
				"schema", "openAPIV3Schema", "properties", "spec", "properties", "resources", "properties", "requests", "x-kubernetes-validations")
			Expect(err).NotTo(HaveOccurred())
			Expect(rules).To(ContainElement(HaveKeyWithValue("message",
				"a request default must be greater than 0; leave the request unset for no reservation")), name)
		}
	})

	// Existing behavior: a class created through the VI admin API.
	ginkgo.It("exposes a legacy VI admin class through v1alpha5 and v1alpha6 and realizes it for a v1alpha5 VirtualMachine", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		const (
			cpuCount      = 2
			memoryMB      = 2048
			reservationPC = 50
		)
		className := "flex-legacy-" + capiutil.RandomString(6)

		// CPUReservation and MemoryReservation are percentages of the class's
		// CPU and memory, as with the existing "guaranteed" test classes
		// that use 100.
		cpu, mem, cpuRes, memRes := cpuCount, memoryMB, reservationPC, reservationPC
		Expect(input.WCPClient.CreateVMClass(wcp.VMClassSpec{
			ID: className, CPUCount: &cpu, MemoryMB: &mem, CPUReservation: &cpuRes, MemoryReservation: &memRes,
		})).To(Succeed(), "failed to create legacy VM class %s", className)
		ginkgo.DeferCleanup(func() { vmservice.VerifyVMClassDeletion(input.WCPClient, className) })
		Expect(vmservice.EnsureNamespaceHasAccess(input.WCPClient, className, input.WCPNamespaceName)).To(Succeed())

		classKey := ctrlclient.ObjectKey{Namespace: input.WCPNamespaceName, Name: className}

		ginkgo.By("reading the class as v1alpha5 with its original values")
		a5 := &vmopv1a5.VirtualMachineClass{}
		Eventually(func(g Gomega) {
			g.Expect(client.Get(ctx, classKey, a5)).To(Succeed())
		}, 5*time.Minute, 5*time.Second).Should(Succeed())
		Expect(a5.Spec.Hardware.Cpus).To(BeEquivalentTo(cpuCount))
		Expect(a5.Spec.Hardware.Memory.Value()).To(BeEquivalentTo(memoryMB * mib))
		requests := a5.Spec.Policies.Resources.Requests
		Expect(requests.Cpu.IsZero()).To(BeFalse(), "a CPU reservation must appear as a CPU request")
		Expect(requests.Memory.Value()).To(BeEquivalentTo(memoryMB*mib*reservationPC/100), "memory request must be the reserved share of memory")
		Expect(a5.Spec.Policies.Resources.Limits.Cpu.IsZero()).To(BeTrue())
		Expect(a5.Spec.Policies.Resources.Limits.Memory.IsZero()).To(BeTrue())

		ginkgo.By("reading the class as v1alpha6 once the class mutating webhook has resolved it")
		a6 := &vmopv1.VirtualMachineClass{}
		// The legacy CPU is in cores. The webhook resolves it to a frequency
		// and stamps the class, either when the class is written or when the
		// class controller writes it again once the minimum host CPU frequency
		// is known, so wait for the stamp, the recorded cores and the
		// frequency.
		Eventually(func(g Gomega) {
			g.Expect(client.Get(ctx, classKey, a6)).To(Succeed())
			g.Expect(a6.Annotations).To(HaveKeyWithValue(
				pkgconst.ClassZoneBackfillVersionAnnotationKey,
				pkgconst.ClassZoneBackfillVersion))
			g.Expect(a6.Annotations).To(HaveKey(vmopv1.ClassLegacyCPUAnnotationKey))
			g.Expect(a6.Spec.Resources.Requests.CPUFrequency).ToNot(BeNil())
		}, 5*time.Minute, 5*time.Second).Should(Succeed())

		ginkgo.By("verifying the v1alpha6 class has fixed ranges that match")
		expectFixedRange(a6.Spec.CPU, *resource.NewQuantity(cpuCount, resource.DecimalSI), "size cpu")
		expectFixedRange(a6.Spec.Memory, a5.Spec.Hardware.Memory, "size memory")
		// A legacy CPU request is in cores. The conversion turns it into a
		// fixed frequency range with the cluster minimum host frequency.
		Expect(a6.Spec.Resources.Requests.CPUFrequency).NotTo(BeNil(), "a legacy CPU request must convert to a frequency")
		Expect(a6.Spec.Resources.Requests.CPUFrequency.Default).NotTo(BeNil())
		Expect(a6.Spec.Resources.Requests.CPUFrequency.Min).To(Equal(a6.Spec.Resources.Requests.CPUFrequency.Default))
		Expect(a6.Spec.Resources.Requests.CPUFrequency.Max).To(Equal(a6.Spec.Resources.Requests.CPUFrequency.Default))
		expectLegacyAllocation(a6.Spec.Resources.Requests.Memory, requests.Memory, "requests memory")
		Expect(a6.Spec.Resources.Limits.CPUFrequency).To(BeNil())
		Expect(a6.Spec.Resources.Limits.Memory).To(BeNil())

		ginkgo.By("creating a v1alpha5 VirtualMachine from the class")
		vmName := "flex-legacy-vm-" + capiutil.RandomString(6)
		vm := manifestbuilders.VirtualMachineA5(manifestbuilders.VirtualMachineYaml{
			Namespace: input.WCPNamespaceName, Name: vmName, ImageName: imageName,
			VMClassName: className, StorageClassName: storage, PowerState: "PoweredOff",
		})
		vmoperator.CreateVirtualMachine(ctx, input.Config, proxy, vm, false)
		moID := vmoperator.WaitForVirtualMachineMOID(ctx, input.Config, client, input.WCPNamespaceName, vmName)

		ginkgo.By("verifying the class is ready for the VirtualMachine")
		vmoperator.WaitOnVirtualMachineCondition(ctx, input.Config, client, input.WCPNamespaceName, vmName,
			metav1.Condition{Type: vmopv1.VirtualMachineConditionClassReady, Status: metav1.ConditionTrue})

		ginkgo.By("verifying the realized vSphere hardware and allocations")
		s := getComputeSnapshot(ctx, vimClient, moID)
		Expect(s.NumCPU).To(BeEquivalentTo(cpuCount))
		Expect(s.MemoryMB).To(BeEquivalentTo(memoryMB))
		Expect(s.CPUReservation).To(BeNumerically(">", 0))
		Expect(s.CPULimit).To(BeEquivalentTo(-1))
		Expect(s.MemoryReservation).To(BeEquivalentTo(memoryMB * reservationPC / 100))
		Expect(s.MemoryLimit).To(BeEquivalentTo(-1))
	})

	// A legacy class whose allocation is in its ConfigSpec. The reservation and
	// limit move to the typed resources; the shares, which have no typed field,
	// stay in the ConfigSpec, and the VM is realized as before.
	ginkgo.It("moves a legacy class ConfigSpec allocation to typed resources and realizes it unchanged", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		const (
			cpuCount       = 2
			memoryMB       = 2048
			cpuReservation = 100
			cpuLimit       = 2000
			memReservation = 1024
			memLimit       = 2048
			cpuShares      = 3000
			memShares      = 30000
		)
		className := "flex-alloc-" + capiutil.RandomString(6)

		allocation := func(reservation, limit int64, shares int32) *vimtypes.ResourceAllocationInfo {
			return &vimtypes.ResourceAllocationInfo{
				Reservation: &reservation,
				Limit:       &limit,
				Shares:      &vimtypes.SharesInfo{Level: vimtypes.SharesLevelCustom, Shares: shares},
			}
		}
		cpu, mem := cpuCount, memoryMB
		Expect(input.WCPClient.CreateVMClass(wcp.VMClassSpec{
			ID: className, CPUCount: &cpu, MemoryMB: &mem,
			ConfigSpec: &vimtypes.VirtualMachineConfigSpec{
				CpuAllocation:    allocation(cpuReservation, cpuLimit, cpuShares),
				MemoryAllocation: allocation(memReservation, memLimit, memShares),
			},
		})).To(Succeed(), "failed to create legacy VM class %s", className)
		ginkgo.DeferCleanup(func() { vmservice.VerifyVMClassDeletion(input.WCPClient, className) })
		Expect(vmservice.EnsureNamespaceHasAccess(input.WCPClient, className, input.WCPNamespaceName)).To(Succeed())

		classKey := ctrlclient.ObjectKey{Namespace: input.WCPNamespaceName, Name: className}

		ginkgo.By("reading the allocation through v1alpha5 where it was written")
		a5 := &vmopv1a5.VirtualMachineClass{}
		Eventually(func(g Gomega) {
			g.Expect(client.Get(ctx, classKey, a5)).To(Succeed())
		}, 5*time.Minute, 5*time.Second).Should(Succeed())
		Expect(a5.Spec.Policies.Resources.Requests.Cpu.IsZero()).To(BeTrue())
		Expect(a5.Spec.Policies.Resources.Requests.Memory.IsZero()).To(BeTrue())
		Expect(a5.Spec.Policies.Resources.Limits.Cpu.IsZero()).To(BeTrue())
		Expect(a5.Spec.Policies.Resources.Limits.Memory.IsZero()).To(BeTrue())
		var written vimtypes.VirtualMachineConfigSpec
		Expect(vimtypes.NewJSONDecoder(bytes.NewReader(a5.Spec.ConfigSpec)).Decode(&written)).To(Succeed())
		Expect(written.CpuAllocation).To(Equal(allocation(cpuReservation, cpuLimit, cpuShares)))
		Expect(written.MemoryAllocation).To(Equal(allocation(memReservation, memLimit, memShares)))

		ginkgo.By("reading the reservation and limit as v1alpha6 typed resources")
		a6 := &vmopv1.VirtualMachineClass{}
		Expect(client.Get(ctx, classKey, a6)).To(Succeed())
		requests, limits := a6.Spec.Resources.Requests, a6.Spec.Resources.Limits
		mhz, ok := requests.CPUFrequency.MHzDefault()
		Expect(ok).To(BeTrue(), "the CPU reservation must be typed")
		Expect(mhz).To(BeEquivalentTo(cpuReservation))
		mhz, ok = limits.CPUFrequency.MHzDefault()
		Expect(ok).To(BeTrue(), "the CPU limit must be typed")
		Expect(mhz).To(BeEquivalentTo(cpuLimit))
		expectFixedRange(requests.Memory, *resource.NewQuantity(memReservation*mib, resource.BinarySI), "requests memory")
		expectFixedRange(limits.Memory, *resource.NewQuantity(memLimit*mib, resource.BinarySI), "limits memory")
		var kept vimtypes.VirtualMachineConfigSpec
		Expect(vimtypes.NewJSONDecoder(bytes.NewReader(a6.Spec.ConfigSpec)).Decode(&kept)).To(Succeed())
		Expect(kept.CpuAllocation).NotTo(BeNil())
		Expect(kept.CpuAllocation.Reservation).To(BeNil())
		Expect(kept.CpuAllocation.Limit).To(BeNil())
		Expect(kept.CpuAllocation.Shares).To(Equal(written.CpuAllocation.Shares))
		Expect(kept.MemoryAllocation).NotTo(BeNil())
		Expect(kept.MemoryAllocation.Reservation).To(BeNil())
		Expect(kept.MemoryAllocation.Limit).To(BeNil())
		Expect(kept.MemoryAllocation.Shares).To(Equal(written.MemoryAllocation.Shares))

		ginkgo.By("creating a v1alpha5 VirtualMachine from the class")
		vmName := "flex-alloc-vm-" + capiutil.RandomString(6)
		vm := manifestbuilders.VirtualMachineA5(manifestbuilders.VirtualMachineYaml{
			Namespace: input.WCPNamespaceName, Name: vmName, ImageName: imageName,
			VMClassName: className, StorageClassName: storage, PowerState: "PoweredOff",
		})
		vmoperator.CreateVirtualMachine(ctx, input.Config, proxy, vm, false)
		moID := vmoperator.WaitForVirtualMachineMOID(ctx, input.Config, client, input.WCPNamespaceName, vmName)

		ginkgo.By("verifying the realized vSphere allocations")
		s := getComputeSnapshot(ctx, vimClient, moID)
		Expect(s.CPUReservation).To(BeEquivalentTo(cpuReservation))
		Expect(s.CPULimit).To(BeEquivalentTo(cpuLimit))
		Expect(s.MemoryReservation).To(BeEquivalentTo(memReservation))
		Expect(s.MemoryLimit).To(BeEquivalentTo(memLimit))
		var vmMO mo.VirtualMachine
		ref := vimtypes.ManagedObjectReference{Type: "VirtualMachine", Value: moID}
		Expect(property.DefaultCollector(vimClient).RetrieveOne(ctx, ref, []string{"config"}, &vmMO)).To(Succeed())
		Expect(vmMO.Config).NotTo(BeNil())
		Expect(vmMO.Config.CpuAllocation.Shares).To(Equal(written.CpuAllocation.Shares))
		Expect(vmMO.Config.MemoryAllocation.Shares).To(Equal(written.MemoryAllocation.Shares))
	})
}

// classCRDVersion returns one served version of an installed CRD.
func classCRDVersion(ctx context.Context, client ctrlclient.Client, name, version string) map[string]any {
	ginkgo.GinkgoHelper()
	crd := &unstructured.Unstructured{}
	crd.SetAPIVersion("apiextensions.k8s.io/v1")
	crd.SetKind("CustomResourceDefinition")
	Expect(client.Get(ctx, ctrlclient.ObjectKey{Name: name}, crd)).To(Succeed(), "failed to get CRD %s", name)
	versions, _, err := unstructured.NestedSlice(crd.Object, "spec", "versions")
	Expect(err).NotTo(HaveOccurred())
	for _, entry := range versions {
		if item := entry.(map[string]any); item["name"] == version {
			return item
		}
	}
	ginkgo.Fail("CRD " + name + " does not serve " + version)
	return nil
}

// classHardwareProperties returns the schema properties of the class's
// spec.hardware in one served version of the installed class CRD.
func classHardwareProperties(ctx context.Context, client ctrlclient.Client, version string) map[string]any {
	ginkgo.GinkgoHelper()
	crdVersion := classCRDVersion(ctx, client, "virtualmachineclasses.vmoperator.vmware.com", version)
	properties, found, err := unstructured.NestedMap(crdVersion,
		"schema", "openAPIV3Schema", "properties", "spec", "properties", "hardware", "properties")
	Expect(err).NotTo(HaveOccurred())
	Expect(found).To(BeTrue(), "the %s class has no hardware properties", version)
	return properties
}
