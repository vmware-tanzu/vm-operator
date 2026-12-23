// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package flexvmclasses

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	ginkgo "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/vim25"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/manifestbuilders"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
)

const (
	// UpgradePhaseEnv selects the staged upgrade phase. Specs outside the
	// staged upgrade skip while it is set.
	UpgradePhaseEnv      = "FLEX_UPGRADE_PHASE"
	upgradeRunIDEnv      = "FLEX_UPGRADE_RUN_ID"
	upgradeCheckpointPre = "flex-"
)

// StagedUpgradePhase returns the staged upgrade phase, or "" when the staged
// upgrade is not being run.
func StagedUpgradePhase() string { return os.Getenv(UpgradePhaseEnv) }

// legacyCase is a legacy class fixture. Later stories (devices, instance
// storage, reserved classes, shares) add entries to legacyCases. The generic
// checks in the staged upgrade apply to every case; the hooks add checks that
// are specific to it.
type legacyCase struct {
	// Suffix is part of the class and VM names; keep it short and DNS safe.
	Suffix string
	// SkipVM creates no VM from the class. Use it for a class whose VM can't
	// be realized on the testbed, such as one with devices that need hardware
	// the testbed doesn't have; the class is still converted and edited.
	SkipVM bool
	// Build returns the VI admin API spec the legacy class is created with.
	Build func(className string) wcp.VMClassSpec
	// Edit returns the VI admin API spec used after the upgrade to edit the
	// class the way a vCenter that was not upgraded would.
	Edit func(created wcp.VMClassSpec) wcp.VMClassSpec
	// VerifyPrepared checks facts that must hold before the upgrade.
	VerifyPrepared func(rec legacyRecord)
	// VerifyConverted checks the converted v1alpha6 class after the upgrade.
	VerifyConverted func(class *vmopv1.VirtualMachineClass, rec legacyRecord)
	// VerifyEdited checks the v1alpha6 class after Edit was applied. It is
	// retried until it passes, because the class is synced from vCenter, so
	// it must check what Edit changes and use g for every assertion.
	VerifyEdited func(g Gomega, class *vmopv1.VirtualMachineClass, rec legacyRecord, edited wcp.VMClassSpec)
}

var legacyCases = []legacyCase{
	{
		Suffix: "be",
		Build: func(className string) wcp.VMClassSpec {
			return wcp.VMClassSpec{ID: className, CPUCount: new(2), MemoryMB: new(2048)}
		},
		Edit: func(created wcp.VMClassSpec) wcp.VMClassSpec {
			created.CPUCount = new(*created.CPUCount + 1)
			return created
		},
		VerifyPrepared: func(rec legacyRecord) {
			Expect(rec.Compute.CPUReservation).To(BeZero())
			Expect(rec.Compute.MemoryReservation).To(BeZero())
		},
		VerifyConverted: func(class *vmopv1.VirtualMachineClass, _ legacyRecord) {
			Expect(class.Spec.Resources.Requests.CPUFrequency).To(BeNil())
			Expect(class.Spec.Resources.Requests.Memory).To(BeNil())
		},
		VerifyEdited: func(g Gomega, class *vmopv1.VirtualMachineClass, _ legacyRecord, _ wcp.VMClassSpec) {
			g.Expect(class.Spec.Resources.Requests.CPUFrequency).To(BeNil())
			g.Expect(class.Spec.Resources.Requests.Memory).To(BeNil())
		},
	},
	{
		Suffix: "gt",
		Build: func(className string) wcp.VMClassSpec {
			// The reservations are percentages of the class's CPU and memory.
			return wcp.VMClassSpec{
				ID: className, CPUCount: new(2), MemoryMB: new(2048),
				CPUReservation: new(50), MemoryReservation: new(50),
			}
		},
		Edit: func(created wcp.VMClassSpec) wcp.VMClassSpec {
			created.MemoryMB = new(*created.MemoryMB * 2)
			return created
		},
		VerifyPrepared: func(rec legacyRecord) {
			Expect(rec.Compute.CPUReservation).To(BeNumerically(">", 0))
			Expect(rec.Compute.MemoryReservation).To(BeEquivalentTo(rec.Compute.MemoryMB / 2))
		},
		VerifyConverted: func(class *vmopv1.VirtualMachineClass, rec legacyRecord) {
			// A legacy CPU reservation is in cores. The conversion records
			// the cores in an annotation and the class mutating webhook turns
			// them into a fixed frequency range with the minimum host
			// frequency.
			Expect(class.Spec.Resources.Requests.CPUFrequency).NotTo(BeNil())
			Expect(class.Spec.Resources.Requests.CPUFrequency.Default).NotTo(BeNil())
			Expect(class.Spec.Resources.Requests.Memory).NotTo(BeNil())
			Expect(class.Spec.Resources.Requests.Memory.Default.Value()).To(BeEquivalentTo(rec.Compute.MemoryReservation * mib))
		},
		VerifyEdited: func(g Gomega, class *vmopv1.VirtualMachineClass, _ legacyRecord, edited wcp.VMClassSpec) {
			g.Expect(class.Spec.Resources.Requests.Memory).NotTo(BeNil())
			g.Expect(class.Spec.Resources.Requests.Memory.Default.Value()).To(BeEquivalentTo(int64(*edited.MemoryMB) * mib / 2))
		},
	},
	deviceLegacyCase,
	computeLegacyCase,
	advancedLegacyCase,
}

var deviceLegacyCase = legacyCase{
	Suffix: "dv",
	SkipVM: true,
	Build: func(className string) wcp.VMClassSpec {
		return wcp.VMClassSpec{
			ID: className, CPUCount: new(2), MemoryMB: new(2048),
			Devices: wcp.VirtualDevices{
				// Two vGPUs of one profile are safe: vCenter's wcpsvc writes
				// classes through v1alpha1 (vmclass_kube.go builds a
				// v1alpha1.VirtualMachineClass and writes it with
				// controllerutil.CreateOrUpdate), and v1alpha1 has no
				// listType=map on vgpuDevices, so the duplicate is accepted.
				VGPUDevices: []wcp.VGPUDevice{{ProfileName: "mockup-vmiop"}, {ProfileName: "mockup-vmiop"}},
				DynamicDirectPathIODevices: []wcp.DynamicDirectPathIODevice{
					{VendorID: 4318, DeviceID: 7632, CustomLabel: "gpu"},
					{VendorID: 4318, DeviceID: 7632, CustomLabel: "gpu"},
				},
			},
		}
	},
	Edit: func(created wcp.VMClassSpec) wcp.VMClassSpec {
		// An empty, non-nil list clears the list; a nil list leaves it unchanged.
		created.Devices = wcp.VirtualDevices{
			VGPUDevices:                []wcp.VGPUDevice{{ProfileName: "mockup-vmiop-edited"}},
			DynamicDirectPathIODevices: []wcp.DynamicDirectPathIODevice{},
		}
		return created
	},
	VerifyPrepared: func(rec legacyRecord) {
		Expect(rec.Devices.VGPUDevices).To(HaveLen(2))
		Expect(rec.Devices.DynamicDirectPathIODevices).To(HaveLen(2))
	},
	VerifyConverted: func(class *vmopv1.VirtualMachineClass, rec legacyRecord) {
		expectClassDevices(class, rec.Devices)
	},
	VerifyEdited: func(g Gomega, class *vmopv1.VirtualMachineClass, _ legacyRecord, _ wcp.VMClassSpec) {
		g.Expect(class.Spec.Hardware.VGPUs.GetDefault()).To(HaveLen(1))
		g.Expect(class.Spec.Hardware.VGPUs.GetDefault()[0].ProfileName).To(Equal("mockup-vmiop-edited"))
		g.Expect(class.Spec.Hardware.DynamicDirectPathIODevices.GetDefault()).To(BeEmpty())
	},
}

// computeLegacyCase covers compute presets that live in the legacy class's
// raw ConfigSpec. PromoteClassConfigSpec runs on every v1alpha5 to v1alpha6
// conversion, so a v1alpha6 read of a class still stored as v1alpha5 shows the
// presets promoted to typed policies, and the same read after an older-API
// write, here the VI admin edit, shows them promoted or restored as stored
// depending on whether the edit changes anything else in the ConfigSpec. In
// every form each setting must be in exactly one place with its original
// value. Explicit false values and a topology avoid host-specific CPU feature
// prerequisites.
var computeLegacyCase = legacyCase{
	Suffix: "cp",
	Build: func(className string) wcp.VMClassSpec {
		return wcp.VMClassSpec{
			ID: className, CPUCount: new(2), MemoryMB: new(2048),
			ConfigSpec: &vimtypes.VirtualMachineConfigSpec{
				NumCoresPerSocket:   ptr.To(int32(2)),
				CpuHotAddEnabled:    ptr.To(false),
				CpuHotRemoveEnabled: ptr.To(false),
				MemoryHotAddEnabled: ptr.To(false),
			},
		}
	},
	Edit: func(created wcp.VMClassSpec) wcp.VMClassSpec {
		created.CPUCount = new(*created.CPUCount + 2)
		return created
	},
	VerifyPrepared: func(rec legacyRecord) {
		Expect(rec.Compute.CoresPerSocket).To(BeEquivalentTo(2))
		Expect(rec.Compute.CPUHotAdd).To(BeFalse())
		Expect(rec.Compute.CPUHotRemove).To(BeFalse())
		Expect(rec.Compute.MemoryHotAdd).To(BeFalse())
	},
	VerifyConverted: func(class *vmopv1.VirtualMachineClass, _ legacyRecord) {
		expectComputePresetOneCopy(Default, class)
	},
	VerifyEdited: func(g Gomega, class *vmopv1.VirtualMachineClass, _ legacyRecord, _ wcp.VMClassSpec) {
		expectComputePresetOneCopy(g, class)
	},
}

// advancedLegacyCase covers advanced presets that live in the legacy class's
// raw ConfigSpec ExtraConfig. As for the compute presets, each setting must be
// in exactly one of the typed policy and the raw ConfigSpec, with its original
// value. changeTrackingEnabled has no class policy, so it always stays raw.
var advancedLegacyCase = legacyCase{
	Suffix: "ad",
	Build: func(className string) wcp.VMClassSpec {
		return wcp.VMClassSpec{
			ID: className, CPUCount: new(2), MemoryMB: new(2048),
			ConfigSpec: &vimtypes.VirtualMachineConfigSpec{
				ChangeTrackingEnabled: ptr.To(false),
				ExtraConfig: []vimtypes.BaseOptionValue{
					&vimtypes.OptionValue{Key: "numa.vcpu.preferHT", Value: "FALSE"},
					&vimtypes.OptionValue{Key: "example.vmclass-upgrade", Value: "preserved"},
				},
			},
		}
	},
	Edit: func(created wcp.VMClassSpec) wcp.VMClassSpec {
		created.CPUCount = new(*created.CPUCount + 2)
		return created
	},
	VerifyConverted: func(class *vmopv1.VirtualMachineClass, _ legacyRecord) {
		expectAdvancedPresetOneCopy(Default, class)
	},
	VerifyEdited: func(g Gomega, class *vmopv1.VirtualMachineClass, _ legacyRecord, _ wcp.VMClassSpec) {
		expectAdvancedPresetOneCopy(g, class)
	},
}

// expectAdvancedPresetOneCopy checks the "ad" legacy case after the upgrade and
// after an older-API write: each ExtraConfig setting is either a typed policy
// default or a raw ConfigSpec entry, never both and never neither.
func expectAdvancedPresetOneCopy(g Gomega, class *vmopv1.VirtualMachineClass) {
	var raw struct {
		ChangeTrackingEnabled *bool `json:"changeTrackingEnabled"`
		ExtraConfig           []struct {
			Key   string `json:"key"`
			Value struct {
				Value string `json:"_value"`
			} `json:"value"`
		} `json:"extraConfig"`
	}
	if len(class.Spec.ConfigSpec) > 0 {
		g.Expect(json.Unmarshal(class.Spec.ConfigSpec, &raw)).To(Succeed())
	}
	g.Expect(raw.ChangeTrackingEnabled).To(HaveValue(BeFalse()), "changeTrackingEnabled stays in the configSpec")

	rawValue := func(key string) (string, bool) {
		for _, entry := range raw.ExtraConfig {
			if entry.Key == key {
				return entry.Value.Value, true
			}
		}
		return "", false
	}

	var typedPreferHT *bool
	var typedExtra string
	var typedExtraFound bool
	if advanced := class.Spec.Advanced; advanced != nil {
		typedPreferHT = vmopv1.ClassBoolDefault(advanced.PreferHTEnabled)
		if advanced.ExtraConfig != nil {
			for _, item := range advanced.ExtraConfig.Default {
				if item.Key == "example.vmclass-upgrade" {
					typedExtra, typedExtraFound = item.Value, true
				}
			}
			if typedExtraFound {
				// The key is one the legacy class supplied, so the converted
				// class allows it with its own value only.
				g.Expect(advanced.ExtraConfig.Allowed).To(HaveValue(ContainElement(And(
					HaveField("Key", HaveValue(Equal("example.vmclass-upgrade"))),
					HaveField("Value", HaveValue(HaveField("Allowed", HaveValue(Equal([]string{typedExtra}))))),
				))), "example.vmclass-upgrade is not fixed to its value")
			}
		}
	}

	value, inRaw := rawValue("numa.vcpu.preferHT")
	g.Expect(typedPreferHT != nil || inRaw).To(BeTrue(), "preferHtEnabled is in neither the typed policy nor the configSpec")
	g.Expect(typedPreferHT != nil && inRaw).To(BeFalse(), "preferHtEnabled is both a typed policy and a configSpec entry")
	if typedPreferHT != nil {
		g.Expect(*typedPreferHT).To(BeFalse())
	} else {
		g.Expect(strings.EqualFold(value, "false")).To(BeTrue())
	}

	value, inRaw = rawValue("example.vmclass-upgrade")
	g.Expect(typedExtraFound || inRaw).To(BeTrue(), "example.vmclass-upgrade is in neither the typed policy nor the configSpec")
	g.Expect(typedExtraFound && inRaw).To(BeFalse(), "example.vmclass-upgrade is both a typed default and a configSpec entry")
	if typedExtraFound {
		g.Expect(typedExtra).To(Equal("preserved"))
	} else {
		g.Expect(value).To(Equal("preserved"))
	}
}

// expectComputePresetOneCopy checks the "cp" legacy case after the upgrade and
// after an older-API write. Conversion promotes the raw keys to typed policies
// when it changes anything else in the ConfigSpec, and the class is restored
// as stored when it does not, so either form is right. What must hold is that
// each setting is in exactly one of them, with its original value: never
// both, never neither.
func expectComputePresetOneCopy(g Gomega, class *vmopv1.VirtualMachineClass) {
	var raw map[string]any
	if len(class.Spec.ConfigSpec) > 0 {
		g.Expect(json.Unmarshal(class.Spec.ConfigSpec, &raw)).To(Succeed())
	}
	cpu, memory := class.Spec.CPUAdvanced, class.Spec.MemoryAdvanced

	var (
		hotAdd, memoryHotAdd *bool
		coresPerSocket       *int32
	)
	if cpu != nil {
		hotAdd = vmopv1.ClassBoolDefault(cpu.HotAddEnabled)
		if cpu.Topology != nil {
			coresPerSocket = vmopv1.ClassIntDefault(cpu.Topology.CoresPerSocket)
		}
	}
	if memory != nil {
		memoryHotAdd = vmopv1.ClassBoolDefault(memory.HotAddEnabled)
	}

	for _, setting := range []struct {
		key   string
		typed bool
		want  any
	}{
		{"cpuHotAddEnabled", hotAdd != nil, false},
		{"cpuHotRemoveEnabled", false, false},
		{"memoryHotAddEnabled", memoryHotAdd != nil, false},
		{"numCoresPerSocket", coresPerSocket != nil, float64(2)},
	} {
		_, inRaw := raw[setting.key]
		g.Expect(setting.typed || inRaw).To(BeTrue(), "%s is in neither the typed policies nor the configSpec", setting.key)
		g.Expect(setting.typed && inRaw).To(BeFalse(), "%s is both a typed policy and a configSpec key", setting.key)
		if inRaw {
			g.Expect(raw[setting.key]).To(Equal(setting.want), setting.key)
		}
	}
	if hotAdd != nil {
		g.Expect(*hotAdd).To(BeFalse())
	}
	if memoryHotAdd != nil {
		g.Expect(*memoryHotAdd).To(BeFalse())
	}
	if coresPerSocket != nil {
		g.Expect(*coresPerSocket).To(BeEquivalentTo(2))
	}
}

// legacyRecord is what the prepare phase records for one legacy case.
type legacyRecord struct {
	Suffix     string `json:"suffix"`
	ClassName  string `json:"className"`
	VMName     string `json:"vmName"`
	ClassUID   string `json:"classUID"`
	VMUID      string `json:"vmUID"`
	VMMOID     string `json:"vmMOID"`
	PowerState string `json:"powerState"`

	// Legacy v1alpha5 view of the class.
	CPUs          int64                   `json:"cpus"`
	Memory        resource.Quantity       `json:"memory"`
	CPURequest    resource.Quantity       `json:"cpuRequest"`
	MemoryRequest resource.Quantity       `json:"memoryRequest"`
	CPULimit      resource.Quantity       `json:"cpuLimit"`
	MemoryLimit   resource.Quantity       `json:"memoryLimit"`
	Devices       vmopv1a5.VirtualDevices `json:"devices"`

	// Compute is the realized configuration of the powered-on VM.
	Compute computeSnapshot `json:"compute"`
}

type upgradeCheckpoint struct {
	RunID             string         `json:"runID"`
	Namespace         string         `json:"namespace"`
	Phase             string         `json:"phase"`
	ImageName         string         `json:"imageName"`
	OriginalVMClasses []string       `json:"originalVMClasses"`
	Cases             []legacyRecord `json:"cases"`
}

func (c *upgradeCheckpoint) record(suffix string) legacyRecord {
	ginkgo.GinkgoHelper()
	for _, r := range c.Cases {
		if r.Suffix == suffix {
			return r
		}
	}
	ginkgo.Fail(fmt.Sprintf("checkpoint has no record for case %q", suffix))
	return legacyRecord{}
}

// UpgradeSpec provides prepare and verify phases for a real operator upgrade.
// The specs intentionally do not deploy or upgrade the operator; the external
// runner does that between the two invocations.
func UpgradeSpec(ctx context.Context, inputGetter func() SpecInput) {
	var (
		input         SpecInput
		client        ctrlclient.Client
		proxy         *common.VMServiceClusterProxy
		checkpoint    upgradeCheckpoint
		checkpointKey ctrlclient.ObjectKey
	)

	className := func(c legacyCase) string { return "flex-" + c.Suffix + "-" + checkpoint.RunID }
	vmName := func(c legacyCase) string { return "flex-vm-" + c.Suffix + "-" + checkpoint.RunID }

	ginkgo.BeforeEach(func() {
		phase := StagedUpgradePhase()
		if phase == "" {
			ginkgo.Skip("set " + UpgradePhaseEnv + " to run the staged upgrade fixture")
		}
		input = inputGetter()
		Expect(input.Config).NotTo(BeNil())
		Expect(input.ClusterProxy).NotTo(BeNil())
		Expect(input.WCPClient).NotTo(BeNil())
		Expect(input.WCPNamespaceName).NotTo(BeEmpty())
		Expect(os.Getenv("E2E_NAMESPACE")).To(Equal(input.WCPNamespaceName), "the upgrade fixture requires an explicitly supplied, persistent E2E_NAMESPACE")
		checkpoint.RunID = os.Getenv(upgradeRunIDEnv)
		Expect(validation.IsDNS1123Label(checkpoint.RunID)).To(BeEmpty(), "%s must be a DNS label", upgradeRunIDEnv)
		Expect(len(checkpoint.RunID)).To(BeNumerically("<=", 31), "%s must be at most 31 characters", upgradeRunIDEnv)
		Expect([]string{"prepare", "verify"}).To(ContainElement(phase), "%s must be prepare or verify", UpgradePhaseEnv)
		checkpoint.Namespace = input.WCPNamespaceName
		checkpointKey = ctrlclient.ObjectKey{Namespace: input.WCPNamespaceName, Name: upgradeCheckpointPre + checkpoint.RunID}
		proxy = input.ClusterProxy.(*common.VMServiceClusterProxy)
		client = proxy.GetClient()
		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)
		skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.VMServiceClasslessVMCapabilityName)
	})

	ginkgo.It("prepares legacy Flex VM Classes fixtures for an operator upgrade", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		if StagedUpgradePhase() != "prepare" {
			ginkgo.Skip("set " + UpgradePhaseEnv + "=prepare to create the pre-upgrade fixtures")
		}

		ginkgo.By("recording the namespace's pre-existing class access list")
		namespace, err := input.WCPClient.GetNamespace(checkpoint.Namespace)
		Expect(err).NotTo(HaveOccurred())
		checkpoint.OriginalVMClasses = append([]string(nil), namespace.VMServiceSpec.VMClasses...)

		ginkgo.By("finding the namespace's image using the baseline v1alpha5 API")
		// The old release does not serve the candidate's v1alpha6 image API.
		imageDisplayName := input.Config.InfraConfig.ManagementClusterConfig.Resources.PhotonImageDisplayName
		Expect(imageDisplayName).NotTo(BeEmpty())
		Eventually(func(g Gomega) {
			images := &vmopv1a5.VirtualMachineImageList{}
			g.Expect(client.List(ctx, images, ctrlclient.InNamespace(checkpoint.Namespace))).To(Succeed())
			for _, image := range images.Items {
				if image.Status.Name == imageDisplayName && len(image.Status.Disks) > 0 && image.Status.ProviderContentVersion != "" {
					checkpoint.ImageName = image.Name
					break
				}
			}
			g.Expect(checkpoint.ImageName).NotTo(BeEmpty(), "configured Photon image must be ready in the persistent namespace")
		}, input.Config.GetIntervals("default", "wait-virtual-machine-image-creation")...).Should(Succeed())

		checkpoint.Phase = "preparing"
		checkpointConfigMap := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Namespace: checkpoint.Namespace, Name: checkpointKey.Name},
			Data:       map[string]string{},
		}
		writeCheckpoint := func() {
			ginkgo.GinkgoHelper()
			data, err := json.Marshal(checkpoint)
			Expect(err).NotTo(HaveOccurred())
			checkpointConfigMap.Data["checkpoint.json"] = string(data)
		}
		writeCheckpoint()
		Expect(client.Create(ctx, checkpointConfigMap)).To(Succeed(), "checkpoint already exists; use a new %s", upgradeRunIDEnv)

		vimClient := vcenter.NewVimClientFromKubeconfigWithLogout(ctx, proxy.GetKubeconfigPath())

		for _, c := range legacyCases {
			rec := prepareLegacyCase(ctx, input, client, vimClient, checkpoint, c, className(c), vmName(c))
			checkpoint.Cases = append(checkpoint.Cases, rec)
		}

		ginkgo.By("persisting a durable checkpoint for the candidate-release verify phase")
		checkpoint.Phase = "ready"
		writeCheckpoint()
		Expect(client.Update(ctx, checkpointConfigMap)).To(Succeed())
	})

	ginkgo.It("verifies legacy Flex VM Classes fixtures after an operator upgrade", ginkgo.Label(FeatureLabel, "core-functional", "experimental"), func() {
		if StagedUpgradePhase() != "verify" {
			ginkgo.Skip("set " + UpgradePhaseEnv + "=verify after deploying the candidate operator")
		}

		ginkgo.By("loading the pre-upgrade checkpoint")
		checkpointConfigMap := &corev1.ConfigMap{}
		Expect(client.Get(ctx, checkpointKey, checkpointConfigMap)).To(Succeed(), "prepare phase checkpoint is missing")
		Expect(json.Unmarshal([]byte(checkpointConfigMap.Data["checkpoint.json"]), &checkpoint)).To(Succeed())
		Expect(checkpoint.RunID).To(Equal(os.Getenv(upgradeRunIDEnv)))
		Expect(checkpoint.Namespace).To(Equal(input.WCPNamespaceName))
		Expect(checkpoint.Phase).To(Equal("ready"))

		verificationPassed := false
		ginkgo.DeferCleanup(func(cleanupCtx context.Context) {
			if !verificationPassed || ginkgo.CurrentSpecReport().Failed() {
				_, _ = fmt.Fprintf(ginkgo.GinkgoWriter, "Keeping upgrade fixture %q because verification did not pass\n", checkpoint.RunID)
				return
			}
			ginkgo.By("deleting the candidate VMs and the VMs preserved through upgrade")
			for _, c := range legacyCases {
				if c.SkipVM {
					continue
				}
				vmoperator.DeleteVirtualMachineAndWait(cleanupCtx, input.Config, client, checkpoint.Namespace, vmName(c)+"-post")
				vmoperator.DeleteVirtualMachineAndWait(cleanupCtx, input.Config, client, checkpoint.Namespace, vmName(c))
			}
			ginkgo.By("restoring the namespace's original VMClass access list")
			err := input.WCPClient.UpdateNamespaceVMServiceSpec(checkpoint.Namespace, wcp.NamespaceUpdateVMserviceSpec{VMClasses: &checkpoint.OriginalVMClasses})
			Expect(err).NotTo(HaveOccurred())
			wcp.WaitForNamespaceReady(input.WCPClient, checkpoint.Namespace)
			ginkgo.By("deleting the test VMClasses")
			for _, c := range legacyCases {
				vmservice.VerifyVMClassDeletion(input.WCPClient, className(c))
			}
			Expect(client.Delete(cleanupCtx, checkpointConfigMap)).To(Succeed())
		})

		vimClient := vcenter.NewVimClientFromKubeconfigWithLogout(ctx, proxy.GetKubeconfigPath())

		for _, c := range legacyCases {
			ginkgo.By(fmt.Sprintf("verifying legacy case %q", c.Suffix))
			verifyLegacyCase(ctx, input, client, proxy, vimClient, checkpoint, c, checkpoint.record(c.Suffix))
		}

		verificationPassed = true
	})
}

// prepareLegacyCase creates one legacy class and a powered-on v1alpha5 VM from
// it, using only baseline-compatible APIs, and records what it observed.
func prepareLegacyCase(
	ctx context.Context,
	input SpecInput,
	client ctrlclient.Client,
	vimClient *vim25.Client,
	checkpoint upgradeCheckpoint,
	c legacyCase,
	className, vmName string) legacyRecord {

	ginkgo.GinkgoHelper()

	ginkgo.By(fmt.Sprintf("creating legacy case %q through the VI admin API", c.Suffix))
	Expect(input.WCPClient.CreateVMClass(c.Build(className))).To(Succeed())
	Expect(vmservice.EnsureNamespaceHasAccess(input.WCPClient, className, checkpoint.Namespace)).To(Succeed())

	rec := legacyRecord{Suffix: c.Suffix, ClassName: className, VMName: vmName}

	ginkgo.By("capturing the baseline v1alpha5 class")
	legacyClass := &vmopv1a5.VirtualMachineClass{}
	Eventually(func(g Gomega) {
		g.Expect(client.Get(ctx, ctrlclient.ObjectKey{Namespace: checkpoint.Namespace, Name: className}, legacyClass)).To(Succeed())
	}, 5*time.Minute, 5*time.Second).Should(Succeed())
	rec.ClassUID = string(legacyClass.UID)
	Expect(rec.ClassUID).NotTo(BeEmpty())
	rec.CPUs = legacyClass.Spec.Hardware.Cpus
	rec.Memory = legacyClass.Spec.Hardware.Memory
	rec.CPURequest = legacyClass.Spec.Policies.Resources.Requests.Cpu
	rec.MemoryRequest = legacyClass.Spec.Policies.Resources.Requests.Memory
	rec.CPULimit = legacyClass.Spec.Policies.Resources.Limits.Cpu
	rec.MemoryLimit = legacyClass.Spec.Policies.Resources.Limits.Memory
	rec.Devices = legacyClass.Spec.Hardware.Devices

	if c.SkipVM {
		if c.VerifyPrepared != nil {
			c.VerifyPrepared(rec)
		}
		return rec
	}

	ginkgo.By("creating a powered-on v1alpha5 VirtualMachine")
	vmObj := manifestbuilders.VirtualMachineA5(manifestbuilders.VirtualMachineYaml{
		Namespace: checkpoint.Namespace, Name: vmName,
		ImageName: checkpoint.ImageName, VMClassName: className,
		StorageClassName: input.Config.InfraConfig.ManagementClusterConfig.Resources.StorageClassName,
		PowerState:       "PoweredOn",
	})
	Expect(client.Create(ctx, vmObj)).To(Succeed(), "failed to create baseline v1alpha5 VM")

	var vm *vmopv1a5.VirtualMachine
	Eventually(func(g Gomega) {
		vm = &vmopv1a5.VirtualMachine{}
		g.Expect(client.Get(ctx, ctrlclient.ObjectKey{Namespace: checkpoint.Namespace, Name: vmName}, vm)).To(Succeed())
		g.Expect(vm.Status.UniqueID).NotTo(BeEmpty())
		g.Expect(vm.Status.PowerState).To(Equal(vmopv1a5.VirtualMachinePowerStateOn))
	}, 10*time.Minute, 10*time.Second).Should(Succeed())
	rec.VMUID = string(vm.UID)
	rec.VMMOID = vm.Status.UniqueID
	rec.PowerState = string(vm.Status.PowerState)

	ginkgo.By("capturing the baseline vSphere compute settings")
	rec.Compute = getComputeSnapshot(ctx, vimClient, rec.VMMOID)
	Expect(rec.Compute.NumCPU).To(BeEquivalentTo(rec.CPUs))
	Expect(rec.Compute.MemoryMB).To(BeEquivalentTo(rec.Memory.Value() / mib))
	if c.VerifyPrepared != nil {
		c.VerifyPrepared(rec)
	}
	return rec
}

// verifyLegacyCase checks one legacy case after the operator upgrade.
func verifyLegacyCase(
	ctx context.Context,
	input SpecInput,
	client ctrlclient.Client,
	proxy *common.VMServiceClusterProxy,
	vimClient *vim25.Client,
	checkpoint upgradeCheckpoint,
	c legacyCase,
	rec legacyRecord) {

	ginkgo.GinkgoHelper()

	classKey := ctrlclient.ObjectKey{Namespace: checkpoint.Namespace, Name: rec.ClassName}

	ginkgo.By("verifying the converted v1alpha6 class")
	class := &vmopv1.VirtualMachineClass{}
	// A legacy CPU in cores is resolved to a frequency by the class mutating
	// webhook, which runs when the class controller writes the class once zone
	// data is available, so wait for the class to carry the zone backfill
	// stamp.
	Eventually(func(g Gomega) {
		g.Expect(client.Get(ctx, classKey, class)).To(Succeed())
		g.Expect(class.Annotations).To(HaveKeyWithValue(
			pkgconst.ClassZoneBackfillVersionAnnotationKey,
			pkgconst.ClassZoneBackfillVersion))
	}, 5*time.Minute, 5*time.Second).Should(Succeed())
	Expect(string(class.UID)).To(Equal(rec.ClassUID))
	expectFixedRange(class.Spec.CPU, *resource.NewQuantity(rec.CPUs, resource.DecimalSI), "size cpu")
	expectFixedRange(class.Spec.Memory, rec.Memory, "size memory")
	// A legacy CPU request or limit is in cores and converts to a frequency
	// with the cluster minimum host frequency, so each case checks its own.
	expectLegacyAllocation(class.Spec.Resources.Requests.Memory, rec.MemoryRequest, "requests memory")
	expectLegacyAllocation(class.Spec.Resources.Limits.Memory, rec.MemoryLimit, "limits memory")
	expectClassDevicesOrNone(class, rec.Devices)
	if c.VerifyConverted != nil {
		c.VerifyConverted(class, rec)
	}

	ginkgo.By("verifying the v1alpha5 view still returns the legacy fields")
	legacy := &vmopv1a5.VirtualMachineClass{}
	Expect(client.Get(ctx, classKey, legacy)).To(Succeed())
	Expect(string(legacy.UID)).To(Equal(rec.ClassUID))
	Expect(legacy.Spec.Hardware.Cpus).To(Equal(rec.CPUs))
	Expect(legacy.Spec.Hardware.Memory.Cmp(rec.Memory)).To(BeZero())
	Expect(legacy.Spec.Policies.Resources.Requests.Memory.Cmp(rec.MemoryRequest)).To(BeZero())
	Expect(legacy.Spec.Policies.Resources.Limits.Memory.Cmp(rec.MemoryLimit)).To(BeZero())
	Expect(legacy.Spec.Hardware.Devices).To(Equal(rec.Devices))

	if !c.SkipVM {
		verifyLegacyVM(ctx, input, client, proxy, vimClient, checkpoint, rec)
	}

	ginkgo.By("editing the class through the VI admin API as a not-yet-upgraded vCenter would")
	editClass(ctx, input, client, checkpoint, c, rec, class)
}

// verifyLegacyVM checks the VM created before the upgrade and a new VM from
// the upgraded class.
func verifyLegacyVM(
	ctx context.Context,
	input SpecInput,
	client ctrlclient.Client,
	proxy *common.VMServiceClusterProxy,
	vimClient *vim25.Client,
	checkpoint upgradeCheckpoint,
	rec legacyRecord) {

	ginkgo.GinkgoHelper()

	ginkgo.By("checking the original VM identity and power state")
	vm := &vmopv1.VirtualMachine{}
	Eventually(func(g Gomega) {
		g.Expect(client.Get(ctx, ctrlclient.ObjectKey{Namespace: checkpoint.Namespace, Name: rec.VMName}, vm)).To(Succeed())
		g.Expect(string(vm.UID)).To(Equal(rec.VMUID))
		g.Expect(vm.Status.UniqueID).To(Equal(rec.VMMOID))
		g.Expect(string(vm.Status.PowerState)).To(Equal(rec.PowerState))
	}, 5*time.Minute, 10*time.Second).Should(Succeed())

	ginkgo.By("checking the preserved VM's vSphere hardware and allocations")
	Expect(getComputeSnapshot(ctx, vimClient, rec.VMMOID)).To(Equal(rec.Compute))

	ginkgo.By("creating a new v1alpha6 VM from the upgraded class")
	postName := rec.VMName + "-post"
	postVM := &vmopv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{Namespace: checkpoint.Namespace, Name: postName},
		Spec: vmopv1.VirtualMachineSpec{
			ImageName:    vm.Spec.ImageName,
			ClassName:    rec.ClassName,
			StorageClass: input.Config.InfraConfig.ManagementClusterConfig.Resources.StorageClassName,
			PowerState:   vmopv1.VirtualMachinePowerStateOn,
		},
	}
	vmoperator.CreateVirtualMachine(ctx, input.Config, proxy, postVM, false)
	Eventually(func(g Gomega) {
		got := &vmopv1.VirtualMachine{}
		g.Expect(client.Get(ctx, ctrlclient.ObjectKeyFromObject(postVM), got)).To(Succeed())
		g.Expect(got.Status.PowerState).To(Equal(vmopv1.VirtualMachinePowerStateOn))
		g.Expect(got.Status.UniqueID).NotTo(BeEmpty())
		postVM = got
	}, 10*time.Minute, 10*time.Second).Should(Succeed())
	Expect(getComputeSnapshot(ctx, vimClient, postVM.Status.UniqueID)).To(Equal(rec.Compute), "a new VM must realize the same compute settings as before the upgrade")
}

// editClass edits the legacy class through the VI admin API and checks the
// v1alpha6 view.
func editClass(
	ctx context.Context,
	input SpecInput,
	client ctrlclient.Client,
	checkpoint upgradeCheckpoint,
	c legacyCase,
	rec legacyRecord,
	class *vmopv1.VirtualMachineClass) {

	ginkgo.GinkgoHelper()

	classKey := ctrlclient.ObjectKey{Namespace: checkpoint.Namespace, Name: rec.ClassName}

	// Build is called again so the edit starts from the spec the class was
	// created with.
	edited := c.Edit(c.Build(rec.ClassName))
	Expect(input.WCPClient.UpdateVMClass(edited)).To(Succeed())
	Eventually(func(g Gomega) {
		// A fresh object each time: decoding into a populated one keeps
		// fields the response omits, such as a cleared device list.
		*class = vmopv1.VirtualMachineClass{}
		g.Expect(client.Get(ctx, classKey, class)).To(Succeed())
		g.Expect(class.Spec.CPU).NotTo(BeNil())
		g.Expect(class.Spec.Memory).NotTo(BeNil())
		g.Expect(class.Spec.CPU.Default.Value()).To(BeEquivalentTo(*edited.CPUCount))
		g.Expect(class.Spec.Memory.Default.Value()).To(BeEquivalentTo(int64(*edited.MemoryMB) * mib))
	}, 5*time.Minute, 5*time.Second).Should(Succeed(), "the VI admin edit must be reflected in the v1alpha6 view")
	expectFixedRange(class.Spec.CPU, *resource.NewQuantity(int64(*edited.CPUCount), resource.DecimalSI), "edited size cpu")
	expectFixedRange(class.Spec.Memory, *resource.NewQuantity(int64(*edited.MemoryMB)*mib, resource.BinarySI), "edited size memory")
	Expect(string(class.UID)).To(Equal(rec.ClassUID))
	if c.VerifyEdited != nil {
		Eventually(func(g Gomega) {
			*class = vmopv1.VirtualMachineClass{}
			g.Expect(client.Get(ctx, classKey, class)).To(Succeed())
			c.VerifyEdited(g, class, rec, edited)
		}, 5*time.Minute, 5*time.Second).Should(Succeed(), "the VI admin edit must be reflected in the v1alpha6 view")
	}
}

// expectClassDevicesOrNone asserts the device policies of a converted class:
// one default item for each legacy device, or no policy when there were none.
func expectClassDevicesOrNone(class *vmopv1.VirtualMachineClass, legacy vmopv1a5.VirtualDevices) {
	ginkgo.GinkgoHelper()

	if len(legacy.VGPUDevices) == 0 {
		Expect(class.Spec.Hardware.VGPUs.GetDefault()).To(BeEmpty())
	}
	if len(legacy.DynamicDirectPathIODevices) == 0 {
		Expect(class.Spec.Hardware.DynamicDirectPathIODevices.GetDefault()).To(BeEmpty())
	}
	if len(legacy.VGPUDevices)+len(legacy.DynamicDirectPathIODevices) > 0 {
		expectClassDevices(class, legacy)
	}
}
