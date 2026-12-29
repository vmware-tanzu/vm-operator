// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package flexvmclasses

import (
	"context"
	"fmt"

	ginkgo "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
)

// classValidationNamespace is the namespace the class validation specs create
// their classes in.
const classValidationNamespace = "vmware-system-vmop"

// ClassValidationSpec is a smoke test of the VM class validating webhook rules
// that check the VM a user gets from the class defaults: a class with a vGPU
// default needs fully reserved memory, and a class with unlistedFieldPolicy
// Deny must list cpu and memory. The rules apply only when classless VMs are
// supported: with the capability off, the same classes are accepted, as they
// are today, so each case runs in both states and expects the matching
// outcome. Classes are written with the admin client, because the E2E user
// cannot write them. The exhaustive cases are covered by unit and envtest
// tests; this guards that the rules are active on a Supervisor.
func ClassValidationSpec(ctx context.Context, inputGetter func() SpecInput) {
	const specName = "flex-vm-classes-class-validation"

	var (
		input       SpecInput
		adminClient ctrlclient.Client
		// rulesOn is true when the classless VM capability is enabled, which
		// turns the class webhook rules on.
		rulesOn bool
	)

	ginkgo.BeforeEach(func() {
		input = inputGetter()
		Expect(input.Config).NotTo(BeNil(), "Invalid argument. input.Config can't be nil when calling %s spec", specName)
		Expect(input.ClusterProxy).NotTo(BeNil(), "Invalid argument. input.ClusterProxy can't be nil when calling %s spec", specName)

		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)
		rulesOn = input.Config.SupervisorCapabilities[consts.VMServiceClasslessVMCapabilityName]
		if phase := StagedUpgradePhase(); phase != "" {
			ginkgo.Skip(fmt.Sprintf("%s=%s selects the staged upgrade specs only", UpgradePhaseEnv, phase))
		}

		adminProxy, err := input.ClusterProxy.(*common.VMServiceClusterProxy).NewAdminClusterProxy(ctx)
		Expect(err).NotTo(HaveOccurred(), "failed to get admin cluster proxy")
		ginkgo.DeferCleanup(func() { adminProxy.Dispose(ctx) })
		adminClient, err = adminProxy.GetAdminClient()
		Expect(err).NotTo(HaveOccurred(), "failed to get admin client")
	})

	// newClass returns a class with a vGPU default that lists cpu and memory,
	// with the given memory default and no memory reservation.
	newClass := func(memory string) *vmopv1.VirtualMachineClass {
		mem := resource.MustParse(memory)
		cpu := resource.MustParse("2")
		return &vmopv1.VirtualMachineClass{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "flex-validation-" + capiutil.RandomString(6),
				Namespace: classValidationNamespace,
			},
			Spec: vmopv1.VirtualMachineClassSpec{
				UnlistedFieldPolicy: vmopv1.UnlistedFieldPolicyDeny,
				CPU:                 &vmopv1.ResourceQuantityRange{Default: &cpu},
				Memory:              &vmopv1.ResourceQuantityRange{Default: &mem},
				Hardware: vmopv1.VirtualMachineClassHardware{
					VGPUs: &vmopv1.VGPUDeviceListPolicy{
						Default: []vmopv1.VGPUDevice{{Name: "gpu-0", ProfileName: "mockup-vmiop"}},
					},
				},
			},
		}
	}

	// create creates the class and always deletes it on cleanup, even if the
	// create is rejected or a later assertion fails.
	create := func(class *vmopv1.VirtualMachineClass) error {
		ginkgo.DeferCleanup(func() {
			Expect(ctrlclient.IgnoreNotFound(adminClient.Delete(ctx, class))).To(Succeed(), "failed to delete class %s", class.Name)
		})
		return adminClient.Create(ctx, class)
	}

	ginkgo.It("handles a vGPU class default without fully reserved memory by the capability", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		class := newClass("4Gi")
		half := resource.MustParse("2Gi")
		class.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{Default: &half}

		err := create(class)
		if !rulesOn {
			// The rules are off, so the class is accepted as it is today.
			Expect(err).NotTo(HaveOccurred())
			return
		}
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("spec.memoryAdvanced.reservationLockedToMax"))
		Expect(err.Error()).To(ContainSubstring("spec.resources.requests.memory"))
	})

	ginkgo.It("accepts a vGPU class default whose memory reservation is locked to max", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		class := newClass("4Gi")
		class.Spec.MemoryAdvanced = &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{
			ReservationLockedToMax: &vmopv1.BoolPolicy{Default: ptr.To(true)},
		}

		Expect(create(class)).To(Succeed())
	})

	ginkgo.It("accepts a vGPU class default whose memory request equals its memory", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		class := newClass("4Gi")
		full := resource.MustParse("4Gi")
		class.Spec.Resources.Requests.Memory = &vmopv1.ResourceQuantityRange{Default: &full}

		Expect(create(class)).To(Succeed())
	})

	ginkgo.It("handles a Deny class that does not list cpu by the capability", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		class := newClass("4Gi")
		class.Spec.Hardware.VGPUs = nil
		class.Spec.CPU = nil

		err := create(class)
		if !rulesOn {
			Expect(err).NotTo(HaveOccurred())
			return
		}
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("spec.cpu"))
	})
}
