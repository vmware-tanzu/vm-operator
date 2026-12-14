// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere_test

import (
	"context"
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"

	vimtypes "github.com/vmware/govmomi/vim25/types"
)

func vmHardwareVersionTests() {
	var (
		parentCtx   context.Context
		initObjects []client.Object
		testConfig  builder.VCSimTestConfig
		ctx         *builder.TestContextForVCSim
		vmProvider  providers.VirtualMachineProviderInterface

		vm      *vmopv1.VirtualMachine
		vmClass *vmopv1.VirtualMachineClass
	)

	BeforeEach(func() {
		parentCtx = newVMTestParentContext()
		testConfig = newVMTestConfig()

		vmClass, vm = newVMTestObjects("test-vm")
	})

	JustBeforeEach(func() {
		ctx, vmProvider, _ = setupVMTest(
			parentCtx, testConfig, vmClass, vm, initObjects...)
	})

	AfterEach(func() {
		vmTestAfterEach(ctx, vm)

		vmClass = nil
		vm = nil

		ctx = nil
		initObjects = nil
		vmProvider = nil
	})

	// The VM asks for a minimum hardware version so that the version under test
	// is the one VM Operator chose. DetermineHardwareVersion picks no version at
	// all unless the VM, its class, or its devices call for one; the platform
	// then decides, and what it decides depends on the deploy path — the content
	// library deploy applies the version the OVF declares, whereas a Fast Deploy
	// create leaves it to the host.
	const minHardwareVersion = 17

	BeforeEach(func() {
		vm.Spec.MinHardwareVersion = minHardwareVersion
	})

	JustBeforeEach(func() {
		Expect(createOrUpdateVM(ctx, vmProvider, vm)).To(Succeed())
	})

	It("should return the expected version", func() {
		version, err := vmProvider.GetVirtualMachineHardwareVersion(ctx, vm)
		Expect(err).NotTo(HaveOccurred())
		Expect(version).To(Equal(vimtypes.HardwareVersion(minHardwareVersion)))
	})

	When("the class was converted from an older API that kept the version in its configSpec", func() {
		const classVersion = 19

		BeforeEach(func() {
			// Only a class that went through conversion has its version in
			// hardware.version rather than in its configSpec.
			spoke := &vmopv1a5.VirtualMachineClass{}
			Expect(json.Unmarshal([]byte(`{
				"metadata":{"name":"converted","namespace":"ns"},
				"spec":{
					"hardware":{"cpus":2,"memory":"4Gi"},
					"configSpec":{"_typeName":"VirtualMachineConfigSpec","version":"vmx-19"}
				}}`), spoke)).To(Succeed())
			var hub vmopv1.VirtualMachineClass
			Expect(spoke.ConvertTo(&hub)).To(Succeed())
			Expect(hub.Spec.Hardware.Version).To(Equal(
				&vmopv1.IntRange{Default: ptr.To[int32](classVersion)}))
			Expect(string(hub.Spec.ConfigSpec)).NotTo(ContainSubstring("version"))

			vmClass.Spec.ConfigSpec = hub.Spec.ConfigSpec
			vmClass.Spec.Hardware.Version = hub.Spec.Hardware.Version
			vm.Spec.MinHardwareVersion = 0
		})

		It("should create the VM at the class version", func() {
			version, err := vmProvider.GetVirtualMachineHardwareVersion(ctx, vm)
			Expect(err).NotTo(HaveOccurred())
			Expect(version).To(Equal(vimtypes.HardwareVersion(classVersion)))
		})
	})
}
