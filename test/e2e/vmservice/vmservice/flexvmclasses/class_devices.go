// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package flexvmclasses

import (
	"context"
	"fmt"
	"time"

	ginkgo "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/config/capabilities"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
)

// ClassDevicesSpec verifies how the vGPU and Dynamic DirectPath I/O devices of
// a class are exposed. The v1alpha6 class holds them as device policies whose
// defaults are named items; every new behavior is paired with a check of the
// existing behavior it must not break: classes created and edited through the
// VI admin API, and the v1alpha5 view of those classes.
//
// The specs do not create a VM from a class with devices: that needs a host
// with the matching GPU or passthrough hardware, which the testbed doesn't
// have. The realization of the devices is covered by unit tests of the
// provider.
func ClassDevicesSpec(ctx context.Context, inputGetter func() SpecInput) {
	const specName = "flex-vm-classes-class-devices"

	var (
		input  SpecInput
		client ctrlclient.Client
	)

	ginkgo.BeforeEach(func() {
		input = inputGetter()
		Expect(input.Config).NotTo(BeNil(), "Invalid argument. input.Config can't be nil when calling %s spec", specName)
		Expect(input.ClusterProxy).NotTo(BeNil(), "Invalid argument. input.ClusterProxy can't be nil when calling %s spec", specName)
		Expect(input.WCPClient).NotTo(BeNil(), "Invalid argument. input.WCPClient can't be nil when calling %s spec", specName)
		Expect(input.WCPNamespaceName).NotTo(BeEmpty(), "Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", specName)

		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)
		skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, capabilities.CapabilityKeyVMServiceClasslessVM)
		if phase := StagedUpgradePhase(); phase != "" {
			ginkgo.Skip(fmt.Sprintf("%s=%s selects the staged upgrade specs only", UpgradePhaseEnv, phase))
		}

		client = input.ClusterProxy.(*common.VMServiceClusterProxy).GetClient()
	})

	// New behavior: the installed v1alpha6 class CRD holds the devices as
	// device policies at the VM's paths. Classes with allowed and denied
	// entries can't be written by the E2E user, so this reads the installed
	// schema; envtest covers admission.
	ginkgo.It("publishes the v1alpha6 class device policies in place of the legacy device lists", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		v6 := classHardwareProperties(ctx, client, "v1alpha6")
		Expect(v6).To(HaveKey("vGPUs"))
		Expect(v6).To(HaveKey("dynamicDirectPathIODevices"))
		Expect(v6).NotTo(HaveKey("devices"))
		for _, name := range []string{"vGPUs", "dynamicDirectPathIODevices"} {
			policy, ok := v6[name].(map[string]any)
			Expect(ok).To(BeTrue(), name)
			properties, _, err := unstructured.NestedMap(policy, "properties")
			Expect(err).NotTo(HaveOccurred())
			for _, key := range []string{"count", "default", "allowed", "denied"} {
				Expect(properties).To(HaveKey(key), "%s.%s", name, key)
			}
		}

		// Existing behavior: the older API versions are served unchanged.
		Expect(classHardwareProperties(ctx, client, "v1alpha5")).To(HaveKey("devices"))
	})

	// Existing behavior: classes created and edited through the VI admin API
	// keep their devices, as before, in the v1alpha5 view.
	ginkgo.It("exposes the devices of a legacy VI admin class through v1alpha5 and v1alpha6 and follows its edits", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		className := "flex-devices-" + capiutil.RandomString(6)
		classKey := ctrlclient.ObjectKey{Namespace: input.WCPNamespaceName, Name: className}

		// The profile and the passthrough IDs are never realized: no VM uses
		// this class, so the testbed needs no matching hardware. Two vGPUs
		// of one profile and two passthrough devices of one identity are valid
		// in the VI admin API and must stay two devices each. The duplicate
		// profile is safe: vCenter's wcpsvc writes classes through v1alpha1
		// (vmclass_kube.go builds a v1alpha1.VirtualMachineClass and writes it
		// with controllerutil.CreateOrUpdate), and v1alpha1 has no
		// listType=map on vgpuDevices.
		created := wcp.VMClassSpec{
			ID: className, CPUCount: new(2), MemoryMB: new(2048),
			// vCenter requires a full memory reservation for a class with
			// vGPU or passthrough devices.
			MemoryReservation: new(100),
			Devices: wcp.VirtualDevices{
				VGPUDevices: []wcp.VGPUDevice{
					{ProfileName: "mockup-vmiop"},
					{ProfileName: "mockup-vmiop"},
					{ProfileName: "mockup-vmiop-other"},
				},
				DynamicDirectPathIODevices: []wcp.DynamicDirectPathIODevice{
					{VendorID: 4318, DeviceID: 7632, CustomLabel: "gpu"},
					{VendorID: 4318, DeviceID: 7632, CustomLabel: "gpu"},
					{VendorID: 32902, DeviceID: 5523},
				},
			},
		}
		Expect(input.WCPClient.CreateVMClass(created)).To(Succeed(), "failed to create legacy VM class %s", className)
		ginkgo.DeferCleanup(func() { vmservice.VerifyVMClassDeletion(input.WCPClient, className) })
		Expect(vmservice.EnsureNamespaceHasAccess(input.WCPClient, className, input.WCPNamespaceName)).To(Succeed())

		ginkgo.By("reading the class as v1alpha5 with its original devices")
		a5 := &vmopv1a5.VirtualMachineClass{}
		Eventually(func(g Gomega) {
			g.Expect(client.Get(ctx, classKey, a5)).To(Succeed())
		}, 5*time.Minute, 5*time.Second).Should(Succeed())
		Expect(a5.Spec.Hardware.Devices.VGPUDevices).To(Equal([]vmopv1a5.VGPUDevice{
			{ProfileName: "mockup-vmiop"},
			{ProfileName: "mockup-vmiop"},
			{ProfileName: "mockup-vmiop-other"},
		}))
		Expect(a5.Spec.Hardware.Devices.DynamicDirectPathIODevices).To(Equal([]vmopv1a5.DynamicDirectPathIODevice{
			{VendorID: 4318, DeviceID: 7632, CustomLabel: "gpu"},
			{VendorID: 4318, DeviceID: 7632, CustomLabel: "gpu"},
			{VendorID: 32902, DeviceID: 5523},
		}))

		ginkgo.By("reading the class as v1alpha6 with one named default item for each device")
		a6 := &vmopv1.VirtualMachineClass{}
		Expect(client.Get(ctx, classKey, a6)).To(Succeed())
		expectClassDevices(a6, a5.Spec.Hardware.Devices)
		// The class mutating webhook defaults an unset unlistedFieldPolicy to
		// Deny, which is also what conversion writes for a class from the VI
		// admin API, so such a class reads back with Deny either way.
		Expect(a6.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))
		ginkgo.By("checking the converted device policies are fixed to the legacy devices")
		// count min = max = the number of devices; allowed has one entry per
		// distinct identity (profile name; vendor and device ID, not the
		// label), in first-seen order, bounded by the devices that share it.
		expectFixedVGPUs(a6.Spec.Hardware.VGPUs, []fixedVGPU{
			{profile: "mockup-vmiop", count: 2},
			{profile: "mockup-vmiop-other", count: 1},
		})
		Expect(a6.Spec.Hardware.VGPUs.Denied).To(BeEmpty())
		expectFixedDDPIO(a6.Spec.Hardware.DynamicDirectPathIODevices, []fixedDDPIO{
			{vendorID: 4318, deviceID: 7632, count: 2},
			{vendorID: 32902, deviceID: 5523, count: 1},
		})
		Expect(a6.Spec.Hardware.DynamicDirectPathIODevices.Denied).To(BeEmpty())

		ginkgo.By("editing the devices through the VI admin API as a not-yet-upgraded vCenter would")
		edited := created
		edited.Devices = wcp.VirtualDevices{
			VGPUDevices: []wcp.VGPUDevice{{ProfileName: "mockup-vmiop-edited"}},
			// An empty, non-nil list clears the list; a nil list leaves it
			// unchanged.
			DynamicDirectPathIODevices: []wcp.DynamicDirectPathIODevice{},
		}
		Expect(input.WCPClient.UpdateVMClass(edited)).To(Succeed())
		Eventually(func(g Gomega) {
			// A fresh object each time: decoding into a populated one keeps
			// fields the response omits, such as a cleared device list.
			a6 = &vmopv1.VirtualMachineClass{}
			g.Expect(client.Get(ctx, classKey, a6)).To(Succeed())
			g.Expect(a6.Spec.Hardware.VGPUs.GetDefault()).To(HaveLen(1))
			g.Expect(a6.Spec.Hardware.VGPUs.GetDefault()[0].ProfileName).To(Equal("mockup-vmiop-edited"))
		}, 5*time.Minute, 5*time.Second).Should(Succeed(), "the VI admin edit must be reflected in the v1alpha6 view")

		a5 = &vmopv1a5.VirtualMachineClass{}
		Expect(client.Get(ctx, classKey, a5)).To(Succeed())
		Expect(a5.Spec.Hardware.Devices.VGPUDevices).To(Equal([]vmopv1a5.VGPUDevice{{ProfileName: "mockup-vmiop-edited"}}))
		Expect(a5.Spec.Hardware.Devices.DynamicDirectPathIODevices).To(BeEmpty())
		expectClassDevices(a6, a5.Spec.Hardware.Devices)
		Expect(a6.Spec.UnlistedFieldPolicy).To(Equal(vmopv1.UnlistedFieldPolicyDeny))

		ginkgo.By("checking the policies follow the edited device lists")
		expectFixedVGPUs(a6.Spec.Hardware.VGPUs, []fixedVGPU{
			{profile: "mockup-vmiop-edited", count: 1},
		})
		// An emptied list has no policy.
		Expect(a6.Spec.Hardware.DynamicDirectPathIODevices).To(BeNil())
	})
}

type fixedVGPU struct {
	profile string
	count   int32
}

type fixedDDPIO struct {
	vendorID, deviceID int64
	count              int32
}

// expectFixedVGPUs asserts the policy's count and allowed entries are fixed to
// exactly the given distinct profiles, in order.
func expectFixedVGPUs(policy *vmopv1.VGPUDeviceListPolicy, want []fixedVGPU) {
	ginkgo.GinkgoHelper()

	Expect(policy).NotTo(BeNil())
	var total int32
	for _, w := range want {
		total += w.count
	}
	Expect(policy.Count).NotTo(BeNil())
	Expect(policy.Count.Min).To(HaveValue(Equal(total)), "vGPU count min")
	Expect(policy.Count.Max).To(HaveValue(Equal(total)), "vGPU count max")
	Expect(policy.Allowed).NotTo(BeNil())
	Expect(*policy.Allowed).To(HaveLen(len(want)), "vGPU allowed entries")
	for i, w := range want {
		a := (*policy.Allowed)[i]
		Expect(a.ProfileName).To(HaveValue(Equal(w.profile)), "vGPU allowed %d profile", i)
		Expect(a.Count).NotTo(BeNil(), "vGPU allowed %d count", i)
		Expect(a.Count.Min).To(HaveValue(Equal(w.count)), "vGPU allowed %d min", i)
		Expect(a.Count.Max).To(HaveValue(Equal(w.count)), "vGPU allowed %d max", i)
	}
}

// expectFixedDDPIO is expectFixedVGPUs for Dynamic DirectPath I/O devices.
func expectFixedDDPIO(policy *vmopv1.DynamicDirectPathIODeviceListPolicy, want []fixedDDPIO) {
	ginkgo.GinkgoHelper()

	Expect(policy).NotTo(BeNil())
	var total int32
	for _, w := range want {
		total += w.count
	}
	Expect(policy.Count).NotTo(BeNil())
	Expect(policy.Count.Min).To(HaveValue(Equal(total)), "DirectPath I/O count min")
	Expect(policy.Count.Max).To(HaveValue(Equal(total)), "DirectPath I/O count max")
	Expect(policy.Allowed).NotTo(BeNil())
	Expect(*policy.Allowed).To(HaveLen(len(want)), "DirectPath I/O allowed entries")
	for i, w := range want {
		a := (*policy.Allowed)[i]
		Expect(a.VendorID).To(HaveValue(Equal(w.vendorID)), "DirectPath I/O allowed %d vendor", i)
		Expect(a.DeviceID).To(HaveValue(Equal(w.deviceID)), "DirectPath I/O allowed %d device", i)
		Expect(a.Count).NotTo(BeNil(), "DirectPath I/O allowed %d count", i)
		Expect(a.Count.Min).To(HaveValue(Equal(w.count)), "DirectPath I/O allowed %d min", i)
		Expect(a.Count.Max).To(HaveValue(Equal(w.count)), "DirectPath I/O allowed %d max", i)
	}
}

// expectClassDevices asserts that the v1alpha6 class holds one default item
// for each legacy device, in order, and that the item names are unique.
func expectClassDevices(class *vmopv1.VirtualMachineClass, legacy vmopv1a5.VirtualDevices) {
	ginkgo.GinkgoHelper()

	names := map[string]struct{}{}

	vgpus := class.Spec.Hardware.VGPUs.GetDefault()
	Expect(vgpus).To(HaveLen(len(legacy.VGPUDevices)), "vGPU default items")
	for i, device := range vgpus {
		Expect(device.ProfileName).To(Equal(legacy.VGPUDevices[i].ProfileName), "vGPU %d", i)
		Expect(device.Name).NotTo(BeEmpty(), "vGPU %d name", i)
		names[device.Name] = struct{}{}
	}
	Expect(names).To(HaveLen(len(vgpus)), "vGPU item names must be unique")

	names = map[string]struct{}{}
	ddpio := class.Spec.Hardware.DynamicDirectPathIODevices.GetDefault()
	Expect(ddpio).To(HaveLen(len(legacy.DynamicDirectPathIODevices)), "DirectPath I/O default items")
	for i, device := range ddpio {
		Expect(device.VendorID).To(Equal(legacy.DynamicDirectPathIODevices[i].VendorID), "device %d vendor", i)
		Expect(device.DeviceID).To(Equal(legacy.DynamicDirectPathIODevices[i].DeviceID), "device %d model", i)
		Expect(device.CustomLabel).To(Equal(legacy.DynamicDirectPathIODevices[i].CustomLabel), "device %d label", i)
		Expect(device.Name).NotTo(BeEmpty(), "device %d name", i)
		names[device.Name] = struct{}{}
	}
	Expect(names).To(HaveLen(len(ddpio)), "DirectPath I/O item names must be unique")
}
