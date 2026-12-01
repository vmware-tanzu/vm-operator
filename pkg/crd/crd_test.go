// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package crd_test

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	vspherepolv1 "github.com/vmware-tanzu/vm-operator/external/vsphere-policy/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgcrd "github.com/vmware-tanzu/vm-operator/pkg/crd"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

const (
	storagePoliciesCRD = "storagepolicies.infra.vmware.com"
	vmiCRD             = "virtualmachineimages.vmoperator.vmware.com"
	cvmiCRD            = "clustervirtualmachineimages.vmoperator.vmware.com"
)

var (
	basesNonGated = []string{
		"clustervirtualmachineimages.vmoperator.vmware.com",
		"contentlibraryproviders.vmoperator.vmware.com",
		"contentsourcebindings.vmoperator.vmware.com",
		"contentsources.vmoperator.vmware.com",
		"virtualmachineclassbindings.vmoperator.vmware.com",
		"virtualmachineclasses.vmoperator.vmware.com",
		"virtualmachinereservedprofiles.vmoperator.vmware.com",
		"virtualmachineimages.vmoperator.vmware.com",
		"virtualmachinepublishrequests.vmoperator.vmware.com",
		"virtualmachines.vmoperator.vmware.com",
		"virtualmachineservices.vmoperator.vmware.com",
		"virtualmachinesetresourcepolicies.vmoperator.vmware.com",
		"virtualmachinewebconsolerequests.vmoperator.vmware.com",
		"webconsolerequests.vmoperator.vmware.com",
	}

	basesVMGroups = []string{
		"virtualmachinegrouppublishrequests.vmoperator.vmware.com",
		"virtualmachinegroups.vmoperator.vmware.com",
	}

	basesSnapshots = []string{
		"virtualmachinesnapshots.vmoperator.vmware.com",
	}

	basesFastDeploy = []string{
		"virtualmachineimagecaches.vmoperator.vmware.com",
	}

	basesImmutableClasses = []string{
		"virtualmachineclassinstances.vmoperator.vmware.com",
	}

	basesK8sWorkloadMgmtAPI = []string{
		"virtualmachinereplicasets.vmoperator.vmware.com",
	}

	basesAll = slices.Concat(
		basesNonGated,
		basesFastDeploy,
		basesImmutableClasses,
		basesSnapshots,
		basesVMGroups,
		basesK8sWorkloadMgmtAPI,
	)

	externalBYOK = []string{
		"encryptionclasses.encryption.vmware.com",
	}

	externalVSpherePolicy = []string{
		"computepolicies.vsphere.policy.vmware.com",
		"policyevaluations.vsphere.policy.vmware.com",
		"requiredduringexecutionvmplacementpolicies.vsphere.policy.vmware.com",
		"tagpolicies.vsphere.policy.vmware.com",
	}

	externalTagAPI = []string{
		"tags.vsphere.policy.vmware.com",
	}

	externalEnvironmentBrowser = []string{
		"configtargets.vim.vmware.com",
		"virtualmachineconfigoptions.vim.vmware.com",
		"virtualmachineguestoptions.vim.vmware.com",
	}

	externalVMEviction = []string{
		"automaticvmevictionpolicies.vsphere.policy.vmware.com",
		"besteffortrestartpolicies.vsphere.policy.vmware.com",
	}

	externalControlledRebalancing = []string{
		"controlledrebalancingpolicies.vsphere.policy.vmware.com",
	}

	externalAll = slices.Concat(
		externalBYOK,
		externalVSpherePolicy,
		externalTagAPI,
		externalEnvironmentBrowser,
		externalVMEviction,
		externalControlledRebalancing,
		[]string{storagePoliciesCRD},
	)
)

func init() {
	slices.Sort(basesAll)
	basesAll = slices.Compact(basesAll)
}

func assertCRDsConsistOf[T any](
	crds []T,
	expectedNames ...string) {

	GinkgoHelper()

	slices.Sort(expectedNames)
	expectedNames = slices.Compact(expectedNames)

	Expect(expectedNames).To(HaveLen(len(crds)))

	actualNames := make([]string, len(crds))
	for i := range crds {
		switch tCRD := (any)(crds[i]).(type) {
		case unstructured.Unstructured:
			actualNames[i] = tCRD.GetName()
		case apiextensionsv1.CustomResourceDefinition:
			actualNames[i] = tCRD.GetName()
		case *unstructured.Unstructured:
			actualNames[i] = tCRD.GetName()
		case *apiextensionsv1.CustomResourceDefinition:
			actualNames[i] = tCRD.GetName()
		}

	}

	Expect(actualNames).To(ConsistOf(expectedNames))
}

var _ = Describe("UnstructuredBases", func() {
	It("should get the expected crds", func() {
		crds, err := pkgcrd.UnstructuredBases()
		Expect(err).ToNot(HaveOccurred())
		assertCRDsConsistOf(crds, basesAll...)
	})

	// A printer column whose path is not in its version's schema prints
	// nothing and is not reported by the API server.
	It("should only print class size columns that are in the v1alpha6 schema", func() {
		crds, err := pkgcrd.UnstructuredBases()
		Expect(err).ToNot(HaveOccurred())
		var missing []string
		for _, obj := range crds {
			if !slices.Contains([]string{
				"virtualmachineclasses.vmoperator.vmware.com",
				"virtualmachineclassinstances.vmoperator.vmware.com",
			}, obj.GetName()) {
				continue
			}
			crd := &apiextensionsv1.CustomResourceDefinition{}
			Expect(runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, crd)).To(Succeed())
			for _, version := range crd.Spec.Versions {
				if version.Name != "v1alpha6" {
					continue
				}
				for _, column := range version.AdditionalPrinterColumns {
					if column.Name != "CPU" && column.Name != "Memory" {
						continue
					}
					path := strings.TrimPrefix(column.JSONPath, ".")
					schema := version.Schema.OpenAPIV3Schema
					for _, name := range strings.Split(path, ".") {
						next, ok := schema.Properties[name]
						if !ok {
							missing = append(missing, fmt.Sprintf("%s %s %s: %s",
								crd.Name, version.Name, column.Name, column.JSONPath))
							break
						}
						schema = &next
					}
				}
			}
		}
		Expect(missing).To(BeEmpty())
	})
})

var _ = Describe("UnstructuredExternal", func() {
	It("should get the expected crds", func() {
		crds, err := pkgcrd.UnstructuredExternal()
		Expect(err).ToNot(HaveOccurred())
		assertCRDsConsistOf(crds, externalAll...)
	})
})

var _ = Describe("Install", func() {
	var (
		ctx    context.Context
		client ctrlclient.Client
	)

	BeforeEach(func() {
		ctx = pkgcfg.WithConfig(pkgcfg.Config{
			CRDCleanupEnabled: false,
			Features: pkgcfg.FeatureStates{
				FastDeploy:         false,
				ImmutableClasses:   false,
				VMGroups:           false,
				VMSnapshots:        false,
				K8sWorkloadMgmtAPI: false,
			},
		})

		scheme := runtime.NewScheme()
		Expect(apiextensionsv1.AddToScheme(scheme)).To(Succeed())
		client = fake.NewClientBuilder().
			WithScheme(scheme).
			Build()
	})

	JustBeforeEach(func() {
		Expect(pkgcrd.Install(ctx, client, nil)).To(Succeed())
	})

	It("should stop writing after one update with cleanup disabled", func() {
		// Creation removes disabled feature fields, while updates with cleanup
		// disabled retain fields from the embedded schema. Allow that first update.
		recordingClient := &writeRecordingClient{Client: client}
		Expect(pkgcrd.Install(ctx, recordingClient, nil)).To(Succeed())
		Expect(recordingClient.writes).To(ConsistOf(
			"patch/virtualmachines.vmoperator.vmware.com",
			"patch/virtualmachineservices.vmoperator.vmware.com",
		))

		for range 2 {
			recordingClient.writes = nil
			Expect(pkgcrd.Install(ctx, recordingClient, nil)).To(Succeed())
			Expect(recordingClient.writes).To(BeEmpty())
		}
	})

	When("CRDs are installed again", func() {
		var recordingClient *writeRecordingClient

		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.CRDCleanupEnabled = true
			})
		})

		JustBeforeEach(func() {
			recordingClient = &writeRecordingClient{Client: client}
		})

		It("should skip writes when CRDs are unchanged", func() {
			Expect(pkgcrd.Install(ctx, recordingClient, nil)).To(Succeed())
			Expect(recordingClient.writes).To(BeEmpty())
		})

		It("should preserve conversion configuration without patching", func() {
			key := ctrlclient.ObjectKey{Name: "virtualmachines.vmoperator.vmware.com"}
			var obj apiextensionsv1.CustomResourceDefinition
			Expect(client.Get(ctx, key, &obj)).To(Succeed())
			conversion := &apiextensionsv1.CustomResourceConversion{
				Strategy: apiextensionsv1.WebhookConverter,
				Webhook: &apiextensionsv1.WebhookConversion{
					ConversionReviewVersions: []string{"v1"},
					ClientConfig: &apiextensionsv1.WebhookClientConfig{
						Service: &apiextensionsv1.ServiceReference{
							Name: "webhook", Namespace: "default",
							Path: ptr.To("/convert"), Port: ptr.To(int32(443)),
						},
					},
				},
			}
			obj.Spec.Conversion = conversion
			obj.Labels = map[string]string{"test": "preserved"}
			Expect(client.Update(ctx, &obj)).To(Succeed())

			Expect(pkgcrd.Install(ctx, recordingClient, nil)).To(Succeed())
			Expect(recordingClient.writes).To(BeEmpty())
			Expect(client.Get(ctx, key, &obj)).To(Succeed())
			Expect(obj.Spec.Conversion).To(Equal(conversion))
			Expect(obj.Labels).To(HaveKeyWithValue("test", "preserved"))
		})

		It("should patch a changed spec and skip it on the next installation", func() {
			key := ctrlclient.ObjectKey{Name: "virtualmachines.vmoperator.vmware.com"}
			var expected apiextensionsv1.CustomResourceDefinition
			Expect(client.Get(ctx, key, &expected)).To(Succeed())
			obj := expected.DeepCopy()
			obj.Spec.Names.ShortNames = []string{"changed"}
			Expect(client.Update(ctx, obj)).To(Succeed())

			Expect(pkgcrd.Install(ctx, recordingClient, nil)).To(Succeed())
			Expect(recordingClient.writes).To(Equal([]string{"patch/" + key.Name}))
			Expect(client.Get(ctx, key, obj)).To(Succeed())
			Expect(obj.Spec).To(Equal(expected.Spec))

			recordingClient.writes = nil
			Expect(pkgcrd.Install(ctx, recordingClient, nil)).To(Succeed())
			Expect(recordingClient.writes).To(BeEmpty())
		})
	})

	AfterEach(func() {
		ctx = nil
		client = nil
	})

	assertFieldForCRD := func(crdName string, expected bool, fields ...string) {
		GinkgoHelper()

		obj := unstructured.Unstructured{
			Object: map[string]any{},
		}
		obj.SetAPIVersion("apiextensions.k8s.io/v1")
		obj.SetKind("CustomResourceDefinition")
		obj.SetName(crdName)

		Expect(client.Get(
			ctx,
			ctrlclient.ObjectKeyFromObject(&obj),
			&obj)).To(Succeed())

		versions, _, err := unstructured.NestedSlice(
			obj.Object, "spec", "versions")
		Expect(err).ToNot(HaveOccurred())

		hasField := false
		for j := range versions {
			v := versions[j].(map[string]any)
			_, okay, err := unstructured.NestedFieldNoCopy(
				v,
				fields...)
			Expect(err).ToNot(HaveOccurred())
			if okay {
				hasField = okay
				break
			}
		}
		Expect(hasField).To(Equal(expected))
	}

	assertField := func(expected bool, fields ...string) {
		GinkgoHelper()
		assertFieldForCRD("virtualmachines.vmoperator.vmware.com", expected, fields...)
	}

	assertVMSvcField := func(expected bool, fields ...string) {
		GinkgoHelper()
		assertFieldForCRD("virtualmachineservices.vmoperator.vmware.com", expected, fields...)
	}

	assertVMGroupField := func(expected bool, fields ...string) {
		GinkgoHelper()
		assertFieldForCRD("virtualmachinegroups.vmoperator.vmware.com", expected, fields...)
	}

	assertCELRulesContaining := func(crdName string, celPath []string, fieldRef string, expectPresent bool) {
		GinkgoHelper()

		obj := unstructured.Unstructured{Object: map[string]any{}}
		obj.SetAPIVersion("apiextensions.k8s.io/v1")
		obj.SetKind("CustomResourceDefinition")
		obj.SetName(crdName)
		Expect(client.Get(ctx, ctrlclient.ObjectKeyFromObject(&obj), &obj)).To(Succeed())

		versions, _, err := unstructured.NestedSlice(obj.Object, "spec", "versions")
		Expect(err).ToNot(HaveOccurred())

		found := false
		for j := range versions {
			v := versions[j].(map[string]any)
			rules, _, _ := unstructured.NestedSlice(v, celPath...)
			for _, r := range rules {
				ruleMap, ok := r.(map[string]any)
				if !ok {
					continue
				}
				if ruleText, _ := ruleMap["rule"].(string); strings.Contains(ruleText, fieldRef) {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		Expect(found).To(Equal(expectPresent))
	}

	DescribeTable("BYO network interface installed schema cleanup policy",
		func(cleanup bool) {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.BringYourOwnNetworkInterface = true
				config.Features.K8sWorkloadMgmtAPI = true
			})
			Expect(pkgcrd.Install(ctx, client, nil)).To(Succeed())
			assertField(true, specFieldPath("network.interfaces.[].externalRef")...)
			assertFieldForCRD("virtualmachinereplicasets.vmoperator.vmware.com", true,
				specFieldPath("template.spec.network.interfaces.[].externalRef")...)
			assertCELRulesContaining("virtualmachinereplicasets.vmoperator.vmware.com",
				specCELPath("template.spec.network.interfaces.[]"), "externalRef", true)
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.BringYourOwnNetworkInterface = false
				config.CRDCleanupEnabled = cleanup
			})
			Expect(pkgcrd.Install(ctx, client, nil)).To(Succeed())
			assertField(!cleanup, specFieldPath("network.interfaces.[].externalRef")...)
			assertCELRulesContaining("virtualmachines.vmoperator.vmware.com",
				specCELPath("network.interfaces.[]"), "externalRef", !cleanup)
			assertFieldForCRD("virtualmachinereplicasets.vmoperator.vmware.com", !cleanup,
				specFieldPath("template.spec.network.interfaces.[].externalRef")...)
			assertCELRulesContaining("virtualmachinereplicasets.vmoperator.vmware.com",
				specCELPath("template.spec.network.interfaces.[]"), "externalRef", !cleanup)
		},
		Entry("retains schema and CEL when cleanup is disabled", false),
		Entry("removes schema and CEL when cleanup is enabled", true),
	)

	When("no crds are installed", func() {
		When("no capabilities are enabled", func() {
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, basesNonGated...)
			})

			DescribeTable("vm api should not have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertField(false, fields...)
				},
				Entry("bootOptions", "bootOptions"),
				Entry("class", "class"),
				Entry("currentSnapshotName", "currentSnapshotName"),
				Entry("groupName", "groupName"),
				Entry("policies", "policies"),
				Entry("linuxPrep expire password", "bootstrap.linuxPrep.expirePasswordAfterNextLogin"),
				Entry("linuxPrep root password", "bootstrap.linuxPrep.password"),
				Entry("linuxPrep script text ", "bootstrap.linuxPrep.scriptText"),
				Entry("sysprep expire password", "bootstrap.sysprep.sysprep.expirePasswordAfterNextLogin"),
				Entry("sysprep script text", "bootstrap.sysprep.sysprep.scriptText"),
				Entry("ideControllers", "hardware.ideControllers"),
				Entry("nvmeControllers", "hardware.nvmeControllers"),
				Entry("sataControllers", "hardware.sataControllers"),
				Entry("scsiControllers", "hardware.scsiControllers"),
				Entry("cdrom's controllerBusNumber", "hardware.cdrom.[].controllerBusNumber"),
				Entry("cdrom's controllerType", "hardware.cdrom.[].controllerType"),
				Entry("cdrom's unitNumber", "hardware.cdrom.[].unitNumber"),
				Entry("volumes pvc applicationType", "volumes.[].applicationType"),
				Entry("volumes pvc controllerBusNumber", "volumes.[].controllerBusNumber"),
				Entry("volumes pvc controllerType", "volumes.[].controllerType"),
				Entry("volumes pvc diskMode", "volumes.[].diskMode"),
				Entry("volumes pvc sharingMode", "volumes.[].sharingMode"),
				Entry("volumes pvc unitNumber", "volumes.[].unitNumber"),
				Entry("network interface unitNumber", "network.interfaces.[].unitNumber"),
				Entry("advanced preferHtEnabled", "advanced.preferHtEnabled"),
				Entry("advanced hugePages1GEnabled", "advanced.hugePages1GEnabled"),
				Entry("advanced timeTrackerLowLatencyEnabled", "advanced.timeTrackerLowLatencyEnabled"),
				Entry("advanced cpuAffinityExclusiveNoStatsEnabled", "advanced.cpuAffinityExclusiveNoStatsEnabled"),
				Entry("advanced vmxSwapEnabled", "advanced.vmxSwapEnabled"),
				Entry("advanced pnumaNodeAffinity", "advanced.pnumaNodeAffinity"),
				Entry("advanced extraConfig", "advanced.extraConfig"),
				Entry("network interface type", "network.interfaces.[].type"),
				Entry("network interface vnumaNodeID", "network.interfaces.[].vnumaNodeID"),
				Entry("network interface vmxnet3", "network.interfaces.[].vmxnet3"),
				Entry("network interface advancedProperties", "network.interfaces.[].advancedProperties"),
				Entry("network interface ipamModes", "network.interfaces.[].ipamModes"),
				Entry("external interface reference", "network.interfaces.[].externalRef"),
				Entry("resources", "resources"),
				Entry("cpuAdvanced", "cpuAdvanced"),
				Entry("memoryAdvanced", "memoryAdvanced"),
			)

			DescribeTable("vm service api should not have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertVMSvcField(false, fields...)
				},
				Entry("ipFamilies", "ipFamilies"),
				Entry("ipFamilyPolicy", "ipFamilyPolicy"),
			)

			It("vm api should not have CEL rules referencing vmxnet3", func() {
				assertCELRulesContaining(
					"virtualmachines.vmoperator.vmware.com",
					specCELPath("network.interfaces.[]"),
					"vmxnet3",
					false,
				)
			})

			It("vm api should not have CEL rules referencing externalRef", func() {
				assertCELRulesContaining("virtualmachines.vmoperator.vmware.com",
					specCELPath("network.interfaces.[]"), "externalRef", false)
			})

			It("vm api should not have CEL rules referencing ipamModes", func() {
				assertCELRulesContaining(
					"virtualmachines.vmoperator.vmware.com",
					specCELPath("network.interfaces.[]"),
					"ipamModes",
					false,
				)
			})

			It("vm service api should not have CEL rules referencing ipFamilies", func() {
				assertCELRulesContaining(
					"virtualmachineservices.vmoperator.vmware.com",
					specCELPath(""),
					"ipFamilies",
					false,
				)
			})

			DescribeTable("vm api should not have status fields",
				func(field string) {
					fields := statusFieldPath(field)
					assertField(false, fields...)
				},
				Entry("currentSnapshot", "currentSnapshot"),
				Entry("network interface unitNumber", "network.interfaces.[].unitNumber"),
				Entry("rootSnapshots", "rootSnapshots"),
				Entry("policies", "policies"),
				Entry("volumes diskMode", "volumes.[].diskMode"),
				Entry("volumes sharingMode", "volumes.[].sharingMode"),
				Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
				Entry("volumes controllerType", "volumes.[].controllerType"),
				Entry("hardware controllers", "hardware.controllers"),
				Entry("extraConfig", "extraConfig"),
			)
		})

		When("byok is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.BringYourOwnEncryptionKey = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, append(slices.Concat(basesNonGated, externalBYOK), storagePoliciesCRD)...)
			})
		})

		When("vSphere policies are enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VSpherePolicies = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, externalVSpherePolicy)...)
			})

			DescribeTable("vm api should have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertField(true, fields...)
				},
				Entry("policies", "policies"),
			)

			DescribeTable("vm api should have status fields",
				func(field string) {
					fields := statusFieldPath(field)
					assertField(true, fields...)
				},
				Entry("policies", "policies"),
			)
		})

		When("VMEviction is enabled without vSphere policies", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMEviction = true
				})
			})
			It("should not install the VM eviction policy crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, basesNonGated...)
			})
		})

		When("vSphere policies are enabled without VMEviction", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VSpherePolicies = true
				})
			})
			It("should not install the VM eviction policy crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, externalVSpherePolicy)...)
			})
		})

		When("vSphere policies and VMEviction are enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VSpherePolicies = true
					config.Features.VMEviction = true
				})
			})
			It("should get the expected crds, including both VM eviction policy crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, externalVSpherePolicy, externalVMEviction)...)
			})
		})

		When("ControlledRebalancingPolicy is enabled without vSphere policies", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.ControlledRebalancingPolicy = true
				})
			})
			It("should not install the controlled rebalancing policy crd", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, basesNonGated...)
			})
		})

		When("vSphere policies are enabled without ControlledRebalancingPolicy", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VSpherePolicies = true
				})
			})
			It("should not install the controlled rebalancing policy crd", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, externalVSpherePolicy)...)
			})
		})

		When("vSphere policies and ControlledRebalancingPolicy are enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VSpherePolicies = true
					config.Features.ControlledRebalancingPolicy = true
				})
			})
			It("should get the expected crds, including the controlled rebalancing policy crd", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, externalVSpherePolicy, externalControlledRebalancing)...)
			})
		})

		When("TaggingAPI is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.TaggingAPI = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, externalTagAPI)...)
			})
		})

		When("groups are enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMGroups = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, basesVMGroups)...)
			})

			DescribeTable("vm api should have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertField(true, fields...)
				},
				Entry("bootOptions", "bootOptions"),
				Entry("groupName", "groupName"),
			)

			It("vmgroup api should not have powerOffDelay without VMServiceClasslessVM", func() {
				assertVMGroupField(false, specFieldPath("bootOrder.[].powerOffDelay")...)
			})
		})

		When("groups and VMServiceClasslessVM are enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMGroups = true
					config.Features.VMServiceClasslessVM = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, basesVMGroups, externalEnvironmentBrowser)...)
			})

			It("vmgroup api should have powerOffDelay", func() {
				assertVMGroupField(true, specFieldPath("bootOrder.[].powerOffDelay")...)
			})
		})

		When("K8sWorkloadMgmtAPI is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.K8sWorkloadMgmtAPI = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, basesK8sWorkloadMgmtAPI)...)
			})
		})

		When("snapshots are enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMSnapshots = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, basesSnapshots)...)
			})

			DescribeTable("vm api should have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertField(true, fields...)
				},
				Entry("currentSnapshotName", "currentSnapshotName"),
			)

			DescribeTable("vm api should have status fields",
				func(field string) {
					fields := statusFieldPath(field)
					assertField(true, fields...)
				},
				Entry("currentSnapshot", "currentSnapshot"),
				Entry("rootSnapshots", "rootSnapshots"),
			)
		})

		When("immutable classes are enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.ImmutableClasses = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, basesImmutableClasses)...)
			})
			DescribeTable("vm api should have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertField(true, fields...)
				},
				Entry("class", "class"),
			)
		})

		When("Guest customization VCD parity is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.GuestCustomizationVCDParity = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, basesNonGated...)
			})
			DescribeTable("vm api should have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertField(true, fields...)
				},
				Entry("linuxPrep expire password", "bootstrap.linuxPrep.expirePasswordAfterNextLogin"),
				Entry("linuxPrep root password", "bootstrap.linuxPrep.password"),
				Entry("linuxPrep script text ", "bootstrap.linuxPrep.scriptText"),
				Entry("sysprep expire password", "bootstrap.sysprep.sysprep.expirePasswordAfterNextLogin"),
				Entry("sysprep script text", "bootstrap.sysprep.sysprep.scriptText"),
			)
		})

		When("classless VM capability is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMServiceClasslessVM = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, externalEnvironmentBrowser)...)
			})
			DescribeTable("vm api should have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertField(true, fields...)
				},
				Entry("advanced preferHtEnabled", "advanced.preferHtEnabled"),
				Entry("advanced hugePages1GEnabled", "advanced.hugePages1GEnabled"),
				Entry("advanced timeTrackerLowLatencyEnabled", "advanced.timeTrackerLowLatencyEnabled"),
				Entry("advanced cpuAffinityExclusiveNoStatsEnabled", "advanced.cpuAffinityExclusiveNoStatsEnabled"),
				Entry("advanced vmxSwapEnabled", "advanced.vmxSwapEnabled"),
				Entry("advanced pnumaNodeAffinity", "advanced.pnumaNodeAffinity"),
				Entry("advanced extraConfig", "advanced.extraConfig"),
				Entry("network interface type", "network.interfaces.[].type"),
				Entry("network interface vnumaNodeID", "network.interfaces.[].vnumaNodeID"),
				Entry("network interface vmxnet3", "network.interfaces.[].vmxnet3"),
				Entry("network interface advancedProperties", "network.interfaces.[].advancedProperties"),
				Entry("resources", "resources"),
				Entry("cpuAdvanced", "cpuAdvanced"),
				Entry("memoryAdvanced", "memoryAdvanced"),
			)
			DescribeTable("vm api should have status fields",
				func(field string) {
					fields := statusFieldPath(field)
					assertField(true, fields...)
				},
				Entry("extraConfig", "extraConfig"),
			)

			It("vm api should have CEL rules referencing vmxnet3", func() {
				assertCELRulesContaining(
					"virtualmachines.vmoperator.vmware.com",
					specCELPath("network.interfaces.[]"),
					"vmxnet3",
					true,
				)
			})
		})

		When("BYO network interfaces capability is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.BringYourOwnNetworkInterface = true
				})
			})
			It("exposes the reference and its CEL rules", func() {
				assertField(true, specFieldPath("network.interfaces.[].externalRef")...)
				assertCELRulesContaining("virtualmachines.vmoperator.vmware.com",
					specCELPath("network.interfaces.[]"), "externalRef", true)
			})
		})

		When("VM network unit numbers capability is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMNetworkUnitNumbers = true
				})
			})

			DescribeTable("vm api should have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertField(true, fields...)
				},
				Entry("network interface unitNumber", "network.interfaces.[].unitNumber"),
			)

			DescribeTable("vm api should have status fields",
				func(field string) {
					fields := statusFieldPath(field)
					assertField(true, fields...)
				},
				Entry("network interface unitNumber", "network.interfaces.[].unitNumber"),
			)
		})

		When("VM shared disks (OracleRAC) is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMSharedDisks = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, append(basesNonGated, storagePoliciesCRD)...)
			})
			DescribeTable("vm api should have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertField(true, fields...)
				},
				Entry("ideControllers", "hardware.ideControllers"),
				Entry("nvmeControllers", "hardware.nvmeControllers"),
				Entry("sataControllers", "hardware.sataControllers"),
				Entry("scsiControllers", "hardware.scsiControllers"),
				Entry("cdrom's controllerBusNumber", "hardware.cdrom.[].controllerBusNumber"),
				Entry("cdrom's controllerType", "hardware.cdrom.[].controllerType"),
				Entry("cdrom's unitNumber", "hardware.cdrom.[].unitNumber"),
				Entry("volumes applicationType", "volumes.[].applicationType"),
				Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
				Entry("volumes controllerType", "volumes.[].controllerType"),
				Entry("volumes diskMode", "volumes.[].diskMode"),
				Entry("volumes sharingMode", "volumes.[].sharingMode"),
				Entry("volumes unitNumber", "volumes.[].unitNumber"),
			)
			DescribeTable("vm api should have status fields",
				func(field string) {
					fields := statusFieldPath(field)
					assertField(true, fields...)
				},
				Entry("volumes diskMode", "volumes.[].diskMode"),
				Entry("volumes sharingMode", "volumes.[].sharingMode"),
				Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
				Entry("volumes controllerType", "volumes.[].controllerType"),
				Entry("hardware controllers", "hardware.controllers"),
			)
		})

		When("AllDisksArePVCs is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.AllDisksArePVCs = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, append(basesNonGated, storagePoliciesCRD)...)
			})
			DescribeTable("vm api should have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertField(true, fields...)
				},
				Entry("ideControllers", "hardware.ideControllers"),
				Entry("nvmeControllers", "hardware.nvmeControllers"),
				Entry("sataControllers", "hardware.sataControllers"),
				Entry("scsiControllers", "hardware.scsiControllers"),
				Entry("cdrom's controllerBusNumber", "hardware.cdrom.[].controllerBusNumber"),
				Entry("cdrom's controllerType", "hardware.cdrom.[].controllerType"),
				Entry("cdrom's unitNumber", "hardware.cdrom.[].unitNumber"),
				Entry("volumes applicationType", "volumes.[].applicationType"),
				Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
				Entry("volumes controllerType", "volumes.[].controllerType"),
				Entry("volumes diskMode", "volumes.[].diskMode"),
				Entry("volumes sharingMode", "volumes.[].sharingMode"),
				Entry("volumes unitNumber", "volumes.[].unitNumber"),
			)
			DescribeTable("vm api should have status fields",
				func(field string) {
					fields := statusFieldPath(field)
					assertField(true, fields...)
				},
				Entry("volumes diskMode", "volumes.[].diskMode"),
				Entry("volumes sharingMode", "volumes.[].sharingMode"),
				Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
				Entry("volumes controllerType", "volumes.[].controllerType"),
				Entry("hardware controllers", "hardware.controllers"),
			)
		})

		When("WorkloadIPv6 is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.WorkloadIPv6 = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, basesNonGated...)
			})
			DescribeTable("vm api should have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertField(true, fields...)
				},
				Entry("network interface ipamModes", "network.interfaces.[].ipamModes"),
			)
			DescribeTable("vm service api should have spec fields",
				func(field string) {
					fields := specFieldPath(field)
					assertVMSvcField(true, fields...)
				},
				Entry("ipFamilies", "ipFamilies"),
				Entry("ipFamilyPolicy", "ipFamilyPolicy"),
			)

			It("vm api should have CEL rules referencing ipamModes", func() {
				assertCELRulesContaining(
					"virtualmachines.vmoperator.vmware.com",
					specCELPath("network.interfaces.[]"),
					"ipamModes",
					true,
				)
			})

			It("vm service api should have CEL rules referencing ipFamilies", func() {
				assertCELRulesContaining(
					"virtualmachineservices.vmoperator.vmware.com",
					specCELPath(""),
					"ipFamilies",
					true,
				)
			})
		})

		When("fast deploy is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.FastDeploy = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, append(slices.Concat(basesNonGated, basesFastDeploy), storagePoliciesCRD)...)
			})
		})

		When("the environment browser is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMServiceClasslessVM = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesNonGated, externalEnvironmentBrowser)...)
			})
		})

		When("all features are enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.FastDeploy = true
					config.Features.ImmutableClasses = true
					config.Features.VMGroups = true
					config.Features.VMSnapshots = true
					config.Features.VSpherePolicies = true
					config.Features.VMEviction = true
					config.Features.ControlledRebalancingPolicy = true
					config.Features.BringYourOwnEncryptionKey = true
					config.Features.GuestCustomizationVCDParity = true
					config.Features.VMServiceClasslessVM = true
					config.Features.K8sWorkloadMgmtAPI = true
					config.Features.TaggingAPI = true
					config.Features.VMNetworkUnitNumbers = true
				})
			})
			It("should get the expected crds", func() {
				var obj apiextensionsv1.CustomResourceDefinitionList
				Expect(client.List(ctx, &obj)).To(Succeed())
				assertCRDsConsistOf(obj.Items, slices.Concat(basesAll, externalAll)...)
			})
		})
	})

	When("crds were already installed with caps enabled and with conversion info", func() {
		var (
			crc apiextensionsv1.CustomResourceConversion
		)

		BeforeEach(func() {

			crc = apiextensionsv1.CustomResourceConversion{
				Strategy: apiextensionsv1.WebhookConverter,
				Webhook: &apiextensionsv1.WebhookConversion{
					ConversionReviewVersions: []string{"v1"},
					ClientConfig: &apiextensionsv1.WebhookClientConfig{
						URL: ptr.To("http://127.0.0.1"),
						Service: &apiextensionsv1.ServiceReference{
							Namespace: "default",
							Name:      "webhook",
							Path:      ptr.To("/convert"),
							Port:      ptr.To(int32(443)),
						},
					},
				},
			}

			Expect(pkgcrd.Install(
				pkgcfg.WithConfig(pkgcfg.Config{
					Features: pkgcfg.FeatureStates{
						FastDeploy:                   true,
						ImmutableClasses:             true,
						VMGroups:                     true,
						VMSnapshots:                  true,
						VSpherePolicies:              true,
						VMEviction:                   true,
						ControlledRebalancingPolicy:  true,
						BringYourOwnEncryptionKey:    true,
						VMServiceClasslessVM:         true,
						K8sWorkloadMgmtAPI:           true,
						TaggingAPI:                   true,
						VMNetworkUnitNumbers:         true,
						BringYourOwnNetworkInterface: true,
					},
				}),
				client,
				func(kind string, obj *unstructured.Unstructured) error {
					if err := unstructured.SetNestedMap(
						obj.Object,
						map[string]any{
							"strategy": string(crc.Strategy),
							"webhook": map[string]any{
								"clientConfig": map[string]any{
									"url": *crc.Webhook.ClientConfig.URL,
									"service": map[string]any{
										"namespace": crc.Webhook.ClientConfig.Service.Namespace,
										"name":      crc.Webhook.ClientConfig.Service.Name,
										"path":      *crc.Webhook.ClientConfig.Service.Path,
									},
								},
							},
						},
						"spec",
						"conversion"); err != nil {
						return err
					}

					if err := unstructured.SetNestedStringSlice(
						obj.Object,
						crc.Webhook.ConversionReviewVersions,
						"spec",
						"conversion",
						"webhook",
						"conversionReviewVersions"); err != nil {
						return err
					}

					if err := unstructured.SetNestedField(
						obj.Object,
						int64(*crc.Webhook.ClientConfig.Service.Port),
						"spec",
						"conversion",
						"webhook",
						"clientConfig",
						"service",
						"port"); err != nil {
						return err
					}

					return nil

				})).To(Succeed())

			// Verify the CRDs were installed.
			var obj apiextensionsv1.CustomResourceDefinitionList
			Expect(client.List(ctx, &obj)).To(Succeed())
			assertCRDsConsistOf(obj.Items, slices.Concat(basesAll, externalAll)...)
			for i := range obj.Items {
				ExpectWithOffset(1, obj.Items[i].Spec.Conversion).ToNot(BeNil())
				ExpectWithOffset(1, *obj.Items[i].Spec.Conversion).To(Equal(crc))
			}
		})

		When("CRD cleanup is disabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.CRDCleanupEnabled = false
				})
			})

			When("no capabilities are enabled", func() {
				It("should get the expected crds", func() {
					var obj apiextensionsv1.CustomResourceDefinitionList
					Expect(client.List(ctx, &obj)).To(Succeed())
					assertCRDsConsistOf(obj.Items, slices.Concat(basesAll, externalAll)...)
					for i := range obj.Items {
						ExpectWithOffset(1, obj.Items[i].Spec.Conversion).ToNot(BeNil())
						ExpectWithOffset(1, *obj.Items[i].Spec.Conversion).To(Equal(crc))
					}
				})

				DescribeTable("vm api should have removed spec fields",
					func(field string) {
						fields := specFieldPath(field)
						assertField(true, fields...)
					},
					Entry("bootOptions", "bootOptions"),
					Entry("class", "class"),
					Entry("currentSnapshotName", "currentSnapshotName"),
					Entry("groupName", "groupName"),
					Entry("policies", "policies"),
					Entry("linuxPrep expire password", "bootstrap.linuxPrep.expirePasswordAfterNextLogin"),
					Entry("linuxPrep root password", "bootstrap.linuxPrep.password"),
					Entry("linuxPrep script text ", "bootstrap.linuxPrep.scriptText"),
					Entry("sysprep expire password", "bootstrap.sysprep.sysprep.expirePasswordAfterNextLogin"),
					Entry("sysprep script text", "bootstrap.sysprep.sysprep.scriptText"),
					Entry("ideControllers", "hardware.ideControllers"),
					Entry("nvmeControllers", "hardware.nvmeControllers"),
					Entry("sataControllers", "hardware.sataControllers"),
					Entry("scsiControllers", "hardware.scsiControllers"),
					Entry("cdrom's controllerBusNumber", "hardware.cdrom.[].controllerBusNumber"),
					Entry("cdrom's controllerType", "hardware.cdrom.[].controllerType"),
					Entry("cdrom's unitNumber", "hardware.cdrom.[].unitNumber"),
					Entry("volumes applicationType", "volumes.[].applicationType"),
					Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
					Entry("volumes controllerType", "volumes.[].controllerType"),
					Entry("volumes diskMode", "volumes.[].diskMode"),
					Entry("volumes sharingMode", "volumes.[].sharingMode"),
					Entry("volumes unitNumber", "volumes.[].unitNumber"),
					Entry("network interface unitNumber", "network.interfaces.[].unitNumber"),
					Entry("external interface reference", "network.interfaces.[].externalRef"),
				)

				DescribeTable("vm api should have removed status fields",
					func(field string) {
						fields := statusFieldPath(field)
						assertField(true, fields...)
					},
					Entry("currentSnapshot", "currentSnapshot"),
					Entry("network interface unitNumber", "network.interfaces.[].unitNumber"),
					Entry("rootSnapshots", "rootSnapshots"),
					Entry("policies", "policies"),
					Entry("volumes diskMode", "volumes.[].diskMode"),
					Entry("volumes sharingMode", "volumes.[].sharingMode"),
					Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
					Entry("volumes controllerType", "volumes.[].controllerType"),
					Entry("hardware controllers", "hardware.controllers"),
				)
			})
		})

		When("CRD cleanup is enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.CRDCleanupEnabled = true
				})
			})
			When("no capabilities are enabled", func() {
				It("should get the expected crds", func() {
					var obj apiextensionsv1.CustomResourceDefinitionList
					Expect(client.List(ctx, &obj)).To(Succeed())
					assertCRDsConsistOf(obj.Items, basesNonGated...)
					for i := range obj.Items {
						ExpectWithOffset(1, obj.Items[i].Spec.Conversion).ToNot(BeNil())
						ExpectWithOffset(1, *obj.Items[i].Spec.Conversion).To(Equal(crc))
					}
				})

				DescribeTable("vm api should have removed spec fields",
					func(field string) {
						fields := specFieldPath(field)
						assertField(false, fields...)
					},
					Entry("bootOptions", "bootOptions"),
					Entry("class", "class"),
					Entry("currentSnapshotName", "currentSnapshotName"),
					Entry("groupName", "groupName"),
					Entry("policies", "policies"),
					Entry("linuxPrep expire password", "bootstrap.linuxPrep.expirePasswordAfterNextLogin"),
					Entry("linuxPrep root password", "bootstrap.linuxPrep.password"),
					Entry("linuxPrep script text ", "bootstrap.linuxPrep.scriptText"),
					Entry("sysprep expire password", "bootstrap.sysprep.sysprep.expirePasswordAfterNextLogin"),
					Entry("sysprep script text", "bootstrap.sysprep.sysprep.scriptText"),
					Entry("ideControllers", "hardware.ideControllers"),
					Entry("nvmeControllers", "hardware.nvmeControllers"),
					Entry("sataControllers", "hardware.sataControllers"),
					Entry("scsiControllers", "hardware.scsiControllers"),
					Entry("cdrom's controllerBusNumber", "hardware.cdrom.[].controllerBusNumber"),
					Entry("cdrom's controllerType", "hardware.cdrom.[].controllerType"),
					Entry("cdrom's unitNumber", "hardware.cdrom.[].unitNumber"),
					Entry("volumes applicationType", "volumes.[].applicationType"),
					Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
					Entry("volumes controllerType", "volumes.[].controllerType"),
					Entry("volumes diskMode", "volumes.[].diskMode"),
					Entry("volumes sharingMode", "volumes.[].sharingMode"),
					Entry("volumes unitNumber", "volumes.[].unitNumber"),
					Entry("network interface unitNumber", "network.interfaces.[].unitNumber"),
					Entry("external interface reference", "network.interfaces.[].externalRef"),
					Entry("advanced preferHtEnabled", "advanced.preferHtEnabled"),
					Entry("advanced hugePages1GEnabled", "advanced.hugePages1GEnabled"),
					Entry("advanced timeTrackerLowLatencyEnabled", "advanced.timeTrackerLowLatencyEnabled"),
					Entry("advanced cpuAffinityExclusiveNoStatsEnabled", "advanced.cpuAffinityExclusiveNoStatsEnabled"),
					Entry("advanced vmxSwapEnabled", "advanced.vmxSwapEnabled"),
					Entry("advanced pnumaNodeAffinity", "advanced.pnumaNodeAffinity"),
					Entry("advanced extraConfig", "advanced.extraConfig"),
					Entry("network interface type", "network.interfaces.[].type"),
					Entry("network interface vnumaNodeID", "network.interfaces.[].vnumaNodeID"),
					Entry("network interface vmxnet3", "network.interfaces.[].vmxnet3"),
					Entry("network interface advancedProperties", "network.interfaces.[].advancedProperties"),
				)

				DescribeTable("vm api should have removed status fields",
					func(field string) {
						fields := statusFieldPath(field)
						assertField(false, fields...)
					},
					Entry("currentSnapshot", "currentSnapshot"),
					Entry("network interface unitNumber", "network.interfaces.[].unitNumber"),
					Entry("rootSnapshots", "rootSnapshots"),
					Entry("policies", "policies"),
					Entry("volumes diskMode", "volumes.[].diskMode"),
					Entry("volumes sharingMode", "volumes.[].sharingMode"),
					Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
					Entry("volumes controllerType", "volumes.[].controllerType"),
					Entry("hardware controllers", "hardware.controllers"),
					Entry("extraConfig", "extraConfig"),
				)

				When("one of the crds is already deleted", func() {
					BeforeEach(func() {
						obj := apiextensionsv1.CustomResourceDefinition{
							ObjectMeta: metav1.ObjectMeta{
								Name: "virtualmachinegroups.vmoperator.vmware.com",
							},
						}
						Expect(client.Delete(ctx, &obj)).To(Succeed())
					})

					It("should get the expected crds", func() {
						var obj apiextensionsv1.CustomResourceDefinitionList
						Expect(client.List(ctx, &obj)).To(Succeed())
						assertCRDsConsistOf(obj.Items, basesNonGated...)
						for i := range obj.Items {
							ExpectWithOffset(1, obj.Items[i].Spec.Conversion).ToNot(BeNil())
							ExpectWithOffset(1, *obj.Items[i].Spec.Conversion).To(Equal(crc))
						}
					})

					DescribeTable("vm api should have removed spec fields",
						func(field string) {
							fields := specFieldPath(field)
							assertField(false, fields...)
						},
						Entry("bootOptions", "bootOptions"),
						Entry("class", "class"),
						Entry("currentSnapshotName", "currentSnapshotName"),
						Entry("groupName", "groupName"),
						Entry("policies", "policies"),
						Entry("linuxPrep expire password", "bootstrap.linuxPrep.expirePasswordAfterNextLogin"),
						Entry("linuxPrep root password", "bootstrap.linuxPrep.password"),
						Entry("linuxPrep script text ", "bootstrap.linuxPrep.scriptText"),
						Entry("sysprep expire password", "bootstrap.sysprep.sysprep.expirePasswordAfterNextLogin"),
						Entry("sysprep script text", "bootstrap.sysprep.sysprep.scriptText"),
						Entry("ideControllers", "hardware.ideControllers"),
						Entry("nvmeControllers", "hardware.nvmeControllers"),
						Entry("sataControllers", "hardware.sataControllers"),
						Entry("scsiControllers", "hardware.scsiControllers"),
						Entry("cdrom's controllerBusNumber", "hardware.cdrom.[].controllerBusNumber"),
						Entry("cdrom's controllerType", "hardware.cdrom.[].controllerType"),
						Entry("cdrom's unitNumber", "hardware.cdrom.[].unitNumber"),
						Entry("volumes applicationType", "volumes.[].applicationType"),
						Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
						Entry("volumes controllerType", "volumes.[].controllerType"),
						Entry("volumes diskMode", "volumes.[].diskMode"),
						Entry("volumes sharingMode", "volumes.[].sharingMode"),
						Entry("volumes unitNumber", "volumes.[].unitNumber"),
						Entry("network interface unitNumber", "network.interfaces.[].unitNumber"),
						Entry("external interface reference", "network.interfaces.[].externalRef"),
						Entry("advanced preferHtEnabled", "advanced.preferHtEnabled"),
						Entry("advanced hugePages1GEnabled", "advanced.hugePages1GEnabled"),
						Entry("advanced timeTrackerLowLatencyEnabled", "advanced.timeTrackerLowLatencyEnabled"),
						Entry("advanced cpuAffinityExclusiveNoStatsEnabled", "advanced.cpuAffinityExclusiveNoStatsEnabled"),
						Entry("advanced vmxSwapEnabled", "advanced.vmxSwapEnabled"),
						Entry("advanced pnumaNodeAffinity", "advanced.pnumaNodeAffinity"),
						Entry("advanced extraConfig", "advanced.extraConfig"),
						Entry("network interface type", "network.interfaces.[].type"),
						Entry("network interface vnumaNodeID", "network.interfaces.[].vnumaNodeID"),
						Entry("network interface vmxnet3", "network.interfaces.[].vmxnet3"),
						Entry("network interface advancedProperties", "network.interfaces.[].advancedProperties"),
					)

					DescribeTable("vm api should have removed status fields",
						func(field string) {
							fields := statusFieldPath(field)
							assertField(false, fields...)
						},
						Entry("currentSnapshot", "currentSnapshot"),
						Entry("network interface unitNumber", "network.interfaces.[].unitNumber"),
						Entry("rootSnapshots", "rootSnapshots"),
						Entry("policies", "policies"),
						Entry("volumes diskMode", "volumes.[].diskMode"),
						Entry("volumes sharingMode", "volumes.[].sharingMode"),
						Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
						Entry("volumes controllerType", "volumes.[].controllerType"),
						Entry("hardware controllers", "hardware.controllers"),
						Entry("extraConfig", "extraConfig"),
					)
				})
			})
		})
	})
})

func specFieldPath(fieldPath string) []string {
	fieldNames := strings.Split(fieldPath, ".")
	return buildFieldPath("spec", fieldNames...)
}

func statusFieldPath(fieldPath string) []string {
	fieldNames := strings.Split(fieldPath, ".")
	return buildFieldPath("status", fieldNames...)
}

// specCELPath returns the path to x-kubernetes-validations for a schema object
// relative to a CRD version entry. An empty fieldPath returns the spec-level
// validations path; otherwise fieldPath is a dot-separated chain where "[]"
// denotes array items (e.g. "network.interfaces.[]").
func specCELPath(fieldPath string) []string {
	if fieldPath == "" {
		return []string{"schema", "openAPIV3Schema", "properties", "spec", "x-kubernetes-validations"}
	}
	fieldNames := strings.Split(fieldPath, ".")
	path := buildFieldPath("spec", fieldNames...)
	return append(path, "x-kubernetes-validations")
}

func buildFieldPath(parentField string, fieldNames ...string) []string {
	result := []string{"schema", "openAPIV3Schema", "properties", parentField, "properties"}
	result = append(result, fieldNames[0])
	for _, name := range fieldNames[1:] {
		// Use "[]" to indicate previous element is an array type.
		if name == "[]" {
			result = append(result, "items")
			continue
		}
		result = append(result, "properties", name)
	}
	return result
}

// These tests apply actual AutomaticVMEvictionPolicy/BestEffortRestartPolicy
// resources to a real kube-apiserver to verify the generated CRDs' kubebuilder
// markers (required fields, string length bounds, defaulting, status
// subresource) are enforced. The fake client used elsewhere skips OpenAPI
// schema validation entirely, so only a real apiserver can catch a marker
// that was dropped or miscopied during code generation.
var _ = Describe(
	"AutomaticVMEvictionPolicy and BestEffortRestartPolicy schema",
	Label(testlabels.EnvTest),
	func() {

		var (
			ctx       context.Context
			client    ctrlclient.Client
			namespace string
		)

		BeforeEach(func() {
			ctx = pkgcfg.WithConfig(pkgcfg.Config{
				CRDCleanupEnabled: true,
				Features: pkgcfg.FeatureStates{
					VSpherePolicies: true,
					VMEviction:      true,
				},
			})
			Expect(pkgcrd.Install(ctx, envTestClient, nil)).To(Succeed())

			// The apiserver establishes a newly created CRD's REST endpoint
			// asynchronously. The typed client built below defaults to a
			// dynamic RESTMapper that discovers GVK-to-resource mappings
			// from the apiserver, so building it before the CRD is
			// Established can race ahead and miss the new resource. This
			// is unrelated to AddToScheme below, which only registers Go
			// types in-memory and never talks to the apiserver.
			for _, crdName := range []string{
				"automaticvmevictionpolicies.vsphere.policy.vmware.com",
				"besteffortrestartpolicies.vsphere.policy.vmware.com",
			} {
				Eventually(func(g Gomega) {
					crd := &apiextensionsv1.CustomResourceDefinition{}
					g.Expect(envTestClient.Get(
						ctx,
						ctrlclient.ObjectKey{Name: crdName},
						crd)).To(Succeed())

					established := false
					for _, cond := range crd.Status.Conditions {
						if cond.Type == apiextensionsv1.Established &&
							cond.Status == apiextensionsv1.ConditionTrue {
							established = true
						}
					}
					g.Expect(established).To(BeTrue())
				}).Should(Succeed())
			}

			scheme := runtime.NewScheme()
			Expect(vspherepolv1.AddToScheme(scheme)).To(Succeed())
			Expect(corev1.AddToScheme(scheme)).To(Succeed())

			var err error
			client, err = ctrlclient.New(envTestEnv.Config, ctrlclient.Options{Scheme: scheme})
			Expect(err).ToNot(HaveOccurred())

			ns := &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{GenerateName: "vmevacuation-crd-test-"},
			}
			Expect(client.Create(ctx, ns)).To(Succeed())
			namespace = ns.Name
		})

		newAutomaticVMEvictionPolicy := func(policyID string) *vspherepolv1.AutomaticVMEvictionPolicy {
			return &vspherepolv1.AutomaticVMEvictionPolicy{
				ObjectMeta: metav1.ObjectMeta{
					GenerateName: "auto-host-evac-",
					Namespace:    namespace,
				},
				Spec: vspherepolv1.AutomaticVMEvictionPolicySpec{
					PolicyID: policyID,
				},
			}
		}

		newBestEffortRestartPolicy := func(policyID string) *vspherepolv1.BestEffortRestartPolicy {
			return &vspherepolv1.BestEffortRestartPolicy{
				ObjectMeta: metav1.ObjectMeta{
					GenerateName: "best-effort-restart-",
					Namespace:    namespace,
				},
				Spec: vspherepolv1.BestEffortRestartPolicySpec{
					PolicyID: policyID,
				},
			}
		}

		It("should accept a valid AutomaticVMEvictionPolicy and default enforcementMode", func() {
			obj := newAutomaticVMEvictionPolicy("policy-1")
			Expect(client.Create(ctx, obj)).To(Succeed())
			Expect(obj.Spec.EnforcementMode).To(Equal(vspherepolv1.PolicyEnforcementModeMandatory))
		})

		It("should accept a valid BestEffortRestartPolicy and default enforcementMode", func() {
			obj := newBestEffortRestartPolicy("policy-1")
			Expect(client.Create(ctx, obj)).To(Succeed())
			Expect(obj.Spec.EnforcementMode).To(Equal(vspherepolv1.PolicyEnforcementModeMandatory))
		})

		It("should reject an AutomaticVMEvictionPolicy missing policyID", func() {
			obj := newAutomaticVMEvictionPolicy("")
			err := client.Create(ctx, obj)
			Expect(apierrors.IsInvalid(err)).To(BeTrue())
		})

		It("should reject an AutomaticVMEvictionPolicy with a policyID over 64 characters", func() {
			obj := newAutomaticVMEvictionPolicy(strings.Repeat("a", 65))
			err := client.Create(ctx, obj)
			Expect(apierrors.IsInvalid(err)).To(BeTrue())
		})

		It("should reject a BestEffortRestartPolicy with a policyID over 64 characters", func() {
			obj := newBestEffortRestartPolicy(strings.Repeat("a", 65))
			err := client.Create(ctx, obj)
			Expect(apierrors.IsInvalid(err)).To(BeTrue())
		})

		It("should reject an AutomaticVMEvictionPolicy with a description over 1024 characters", func() {
			obj := newAutomaticVMEvictionPolicy("policy-1")
			obj.Spec.Description = strings.Repeat("a", 1025)
			err := client.Create(ctx, obj)
			Expect(apierrors.IsInvalid(err)).To(BeTrue())
		})

		It("should reject an invalid enforcementMode value", func() {
			obj := newAutomaticVMEvictionPolicy("policy-1")
			obj.Spec.EnforcementMode = "NotAValidMode"
			err := client.Create(ctx, obj)
			Expect(apierrors.IsInvalid(err)).To(BeTrue())
		})

		It("should ignore status updates submitted through the main endpoint", func() {
			obj := newAutomaticVMEvictionPolicy("policy-1")
			Expect(client.Create(ctx, obj)).To(Succeed())

			obj.Status.ObservedGeneration = 42
			Expect(client.Update(ctx, obj)).To(Succeed())

			fetched := &vspherepolv1.AutomaticVMEvictionPolicy{}
			Expect(client.Get(ctx, ctrlclient.ObjectKeyFromObject(obj), fetched)).To(Succeed())
			Expect(fetched.Status.ObservedGeneration).To(BeZero())
		})

		It("should persist status conditions written through the status subresource", func() {
			obj := newAutomaticVMEvictionPolicy("policy-1")
			Expect(client.Create(ctx, obj)).To(Succeed())

			obj.Status.Conditions = []metav1.Condition{
				{
					Type:               vspherepolv1.ReadyConditionType,
					Status:             metav1.ConditionTrue,
					Reason:             "Ready",
					Message:            "",
					LastTransitionTime: metav1.Now(),
					ObservedGeneration: obj.Generation,
				},
			}
			Expect(client.Status().Update(ctx, obj)).To(Succeed())

			fetched := &vspherepolv1.AutomaticVMEvictionPolicy{}
			Expect(client.Get(ctx, ctrlclient.ObjectKeyFromObject(obj), fetched)).To(Succeed())
			Expect(fetched.Status.Conditions).To(HaveLen(1))
			Expect(fetched.Status.Conditions[0].Type).To(Equal(vspherepolv1.ReadyConditionType))
		})
	},
)

// These tests apply mutated CRD schemas to a real kube-apiserver and verify
// acceptance. The fake-client unit tests cannot catch CEL compilation errors
// since the fake client skips schema validation — only a real apiserver runs
// the CEL type-checker at CRD apply time.
var _ = Describe(
	"Install against real API server",
	Label(testlabels.EnvTest),
	func() {
		DescribeTable("should skip writes after API server defaulting and convergence",
			func(cleanup, enabled bool) {
				ctx := pkgcfg.WithConfig(pkgcfg.Config{
					CRDCleanupEnabled: cleanup,
					Features:          featureStates(enabled),
				})
				if cleanup && !enabled {
					// Exercise deletion even when this entry runs in isolation.
					Expect(pkgcrd.Install(pkgcfg.WithConfig(pkgcfg.Config{
						Features: featureStates(true),
					}), envTestClient, nil)).To(Succeed())
				}
				Expect(pkgcrd.Install(ctx, envTestClient, nil)).To(Succeed())
				if cleanup && !enabled {
					// CRD deletion is asynchronous. Wait for finalization before
					// checking that subsequent installs no longer issue deletes.
					Eventually(func(g Gomega) {
						// Avoid fetching large CRD schemas on every poll.
						var crds metav1.PartialObjectMetadataList
						crds.SetGroupVersionKind(apiextensionsv1.SchemeGroupVersion.WithKind("CustomResourceDefinitionList"))
						g.Expect(envTestClient.List(ctx, &crds)).To(Succeed())
						for _, crd := range crds.Items {
							g.Expect(crd.DeletionTimestamp.IsZero()).To(BeTrue(),
								"CRD %s is still terminating", crd.Name)
						}
					}).WithTimeout(3*time.Minute).WithPolling(time.Second).Should(Succeed(), func() string {
						// Fetch status only on failure to help diagnose slow cleanup.
						var crds apiextensionsv1.CustomResourceDefinitionList
						if err := envTestClient.List(ctx, &crds); err != nil {
							return fmt.Sprintf("Failed to collect CRD cleanup diagnostics: %v", err)
						}
						var diagnostics []string
						for _, crd := range crds.Items {
							if !crd.DeletionTimestamp.IsZero() {
								diagnostics = append(diagnostics, fmt.Sprintf(
									"CRD %s: deletionTimestamp=%v, finalizers=%v, conditions=%+v",
									crd.Name, crd.DeletionTimestamp, crd.Finalizers, crd.Status.Conditions))
							}
						}
						if len(diagnostics) == 0 {
							return "No CRDs remain terminating while collecting cleanup diagnostics."
						}
						return strings.Join(diagnostics, "\n")
					})
				}
				if !cleanup {
					// Creation always removes disabled feature fields, so allow
					// one update to converge when cleanup is disabled.
					Expect(pkgcrd.Install(ctx, envTestClient, nil)).To(Succeed())
				}
				recordingClient := &writeRecordingClient{Client: envTestClient}
				for range 2 {
					recordingClient.writes = nil
					Expect(pkgcrd.Install(ctx, recordingClient, nil)).To(Succeed())
					Expect(recordingClient.writes).To(BeEmpty())
				}
			},
			Entry("with cleanup and capabilities enabled", true, true),
			Entry("with cleanup enabled and capabilities disabled", true, false),
			Entry("with cleanup disabled and capabilities enabled", false, true),
			Entry("with cleanup and capabilities disabled", false, false),
		)

		It("should accept CRDs with all capabilities disabled", func() {
			ctx := pkgcfg.WithConfig(pkgcfg.Config{
				CRDCleanupEnabled: true,
				Features:          pkgcfg.FeatureStates{},
			})
			// The kube-apiserver will reject the CRD if any x-kubernetes-validations
			// entry references a field that was removed from the schema.
			Expect(pkgcrd.Install(ctx, envTestClient, nil)).To(Succeed())
		})

		It("should accept CRDs with all capabilities enabled", func() {
			ctx := pkgcfg.WithConfig(pkgcfg.Config{
				CRDCleanupEnabled: true,
				Features:          featureStates(true),
			})
			Expect(pkgcrd.Install(ctx, envTestClient, nil)).To(Succeed())
		})

		It("should accept CRDs when all features are enabled then disabled", func() {
			install := func(enabled bool) error {
				return pkgcrd.Install(
					pkgcfg.WithConfig(pkgcfg.Config{
						CRDCleanupEnabled: true,
						Features:          featureStates(enabled),
					}),
					envTestClient,
					nil)
			}
			// Reset to a clean state; earlier specs leave CRDs installed.
			// CRD presence checks are flaky and hence not doing those.
			Expect(install(false)).To(Succeed())
			Expect(install(true)).To(Succeed())
			Expect(install(false)).To(Succeed())
		})

		When("K8sWorkloadMgmtAPI is disabled after being enabled", func() {
			const replicaSetCRD = "virtualmachinereplicasets.vmoperator.vmware.com"

			newReplicaSetCR := func() *unstructured.Unstructured {
				return &unstructured.Unstructured{
					Object: map[string]any{
						"apiVersion": "vmoperator.vmware.com/v1alpha6",
						"kind":       "VirtualMachineReplicaSet",
						"metadata": map[string]any{
							"name":      "test-rs",
							"namespace": "default",
						},
						"spec": map[string]any{
							"replicas": int64(0),
							"selector": map[string]any{
								"matchLabels": map[string]any{"app": "test-rs"},
							},
						},
					},
				}
			}

			getReplicaSetCRD := func() error {
				var obj apiextensionsv1.CustomResourceDefinition
				return envTestClient.Get(
					context.Background(),
					ctrlclient.ObjectKey{Name: replicaSetCRD},
					&obj)
			}

			BeforeEach(func() {
				ctx := pkgcfg.WithConfig(pkgcfg.Config{
					Features: pkgcfg.FeatureStates{
						K8sWorkloadMgmtAPI: true,
					},
				})
				Expect(pkgcrd.Install(ctx, envTestClient, nil)).To(Succeed())
				Eventually(getReplicaSetCRD).Should(Succeed())

				// Create a CR so the CRD is in use when it is disabled.
				Eventually(func() error {
					return envTestClient.Create(
						context.Background(), newReplicaSetCR())
				}).Should(Succeed())
			})

			AfterEach(func() {
				// Ignore errors since the CRD may have been deleted.
				_ = envTestClient.Delete(context.Background(), newReplicaSetCR())
			})

			It("should delete the CRD when cleanup is enabled", func() {
				ctx := pkgcfg.WithConfig(pkgcfg.Config{
					CRDCleanupEnabled: true,
					Features:          pkgcfg.FeatureStates{},
				})
				Expect(pkgcrd.Install(ctx, envTestClient, nil)).To(Succeed())
				Eventually(func() bool {
					return apierrors.IsNotFound(getReplicaSetCRD())
				}).Should(BeTrue())
			})

			It("should keep the CRD when cleanup is disabled", func() {
				ctx := pkgcfg.WithConfig(pkgcfg.Config{
					CRDCleanupEnabled: false,
					Features:          pkgcfg.FeatureStates{},
				})
				Expect(pkgcrd.Install(ctx, envTestClient, nil)).To(Succeed())
				Consistently(getReplicaSetCRD).Should(Succeed())
			})
		})
	},
)

// featureStates returns a FeatureStates with every bool field set to the
// given value.
func featureStates(enabled bool) pkgcfg.FeatureStates {
	var fs pkgcfg.FeatureStates
	v := reflect.ValueOf(&fs).Elem()
	for _, f := range v.Fields() {
		if f.Kind() == reflect.Bool {
			f.SetBool(enabled)
		}
	}
	fs.VMServiceClasslessVM = true
	return fs
}

// writeRecordingClient records write attempts while preserving the underlying client's behavior.
type writeRecordingClient struct {
	ctrlclient.Client
	writes []string
}

func (c *writeRecordingClient) Create(
	ctx context.Context,
	obj ctrlclient.Object,
	opts ...ctrlclient.CreateOption,
) error {
	c.writes = append(c.writes, "create/"+obj.GetName())
	return c.Client.Create(ctx, obj, opts...)
}

func (c *writeRecordingClient) Update(
	ctx context.Context,
	obj ctrlclient.Object,
	opts ...ctrlclient.UpdateOption,
) error {
	c.writes = append(c.writes, "update/"+obj.GetName())
	return c.Client.Update(ctx, obj, opts...)
}

func (c *writeRecordingClient) Delete(
	ctx context.Context,
	obj ctrlclient.Object,
	opts ...ctrlclient.DeleteOption,
) error {
	c.writes = append(c.writes, "delete/"+obj.GetName())
	return c.Client.Delete(ctx, obj, opts...)
}

func (c *writeRecordingClient) Patch(
	ctx context.Context,
	obj ctrlclient.Object,
	patch ctrlclient.Patch,
	opts ...ctrlclient.PatchOption,
) error {
	c.writes = append(c.writes, "patch/"+obj.GetName())
	return c.Client.Patch(ctx, obj, patch, opts...)
}

var _ = Describe("Flex VM API schema", Ordered, Label(testlabels.API, testlabels.EnvTest), func() {
	var ctx context.Context
	BeforeAll(func() {
		ctx = pkgcfg.NewContextWithDefaultConfig()
		Expect(pkgcrd.Install(ctx, envTestClient, nil)).To(Succeed())
	})

	newVM := func() *unstructured.Unstructured {
		return &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "vmoperator.vmware.com/v1alpha6", "kind": "VirtualMachine",
			"metadata": map[string]any{"generateName": "flex-api-", "namespace": "default"},
			"spec": map[string]any{
				"reservedProfileName": "",
				"hardware": map[string]any{
					"vGPUs": []any{
						map[string]any{"name": "gpu-0", "type": "Nvidia", "profileName": "gpu-small", "enableUVM": true},
						map[string]any{"name": "gpu-1", "profileName": "gpu-small"},
					},
					"dynamicDirectPathIODevices": []any{
						map[string]any{"name": "pci-0", "vendorID": int64(4318), "deviceID": int64(0), "customLabel": "device"},
						map[string]any{"name": "pci-1"},
					},
				},
			},
		}}
	}

	It("preserves the VM spec and observed status through API server storage", func() {
		vm := newVM()
		wantHardware, _, err := unstructured.NestedMap(vm.Object, "spec", "hardware")
		Expect(err).NotTo(HaveOccurred())
		// The API server defaults an omitted vGPU type to Nvidia.
		wantHardware["vGPUs"].([]any)[1].(map[string]any)["type"] = "Nvidia"
		Eventually(func() error { return envTestClient.Create(ctx, vm) }).Should(Succeed())
		DeferCleanup(func() { Expect(envTestClient.Delete(ctx, vm)).To(Succeed()) })
		storedHardware, found, err := unstructured.NestedMap(vm.Object, "spec", "hardware")
		Expect(err).NotTo(HaveOccurred())
		Expect(found).To(BeTrue())
		Expect(storedHardware).To(Equal(wantHardware))
		profile, found, err := unstructured.NestedString(vm.Object, "spec", "reservedProfileName")
		Expect(err).NotTo(HaveOccurred())
		Expect(found).To(BeTrue())
		Expect(profile).To(BeEmpty())
		expectedSpec := vm.Object["spec"]
		hardware := map[string]any{
			"firmware": "efi", "sevEnabled": false, "sevSnpEnabled": true, "tdxEnabled": false, "smcPresent": true,
			"cpu": map[string]any{"hotRemoveEnabled": false},
		}
		status := map[string]any{
			"changeBlockTracking": false, "hardware": hardware,
		}
		vm.Object["status"] = status
		Expect(envTestClient.Status().Update(ctx, vm)).To(Succeed())
		Expect(envTestClient.Get(ctx, ctrlclient.ObjectKeyFromObject(vm), vm)).To(Succeed())
		Expect(vm.Object["spec"]).To(Equal(expectedSpec))
		Expect(vm.Object["status"]).To(Equal(status))
		// Removing the pointer-valued selection preserves omission, not empty.
		Expect(unstructured.SetNestedField(vm.Object, "reserved-small", "spec", "reservedProfileName")).To(Succeed())
		Expect(envTestClient.Update(ctx, vm)).To(Succeed())
		unstructured.RemoveNestedField(vm.Object, "spec", "reservedProfileName")
		Expect(envTestClient.Update(ctx, vm)).To(Succeed())
		Expect(envTestClient.Get(ctx, ctrlclient.ObjectKeyFromObject(vm), vm)).To(Succeed())
		_, found, err = unstructured.NestedFieldNoCopy(vm.Object, "spec", "reservedProfileName")
		Expect(err).NotTo(HaveOccurred())
		Expect(found).To(BeFalse())
	})

	DescribeTable("rejects invalid device lists", func(hardware map[string]any) {
		vm := newVM()
		Expect(unstructured.SetNestedMap(vm.Object, hardware, "spec", "hardware")).To(Succeed())
		Eventually(func() bool {
			return apierrors.IsInvalid(envTestClient.Create(ctx, vm))
		}).Should(BeTrue(), "expected schema rejection")
	},
		Entry("vGPU missing name", map[string]any{"vGPUs": []any{map[string]any{"profileName": "gpu"}}}),
		Entry("vGPU empty name", map[string]any{"vGPUs": []any{map[string]any{"name": "", "profileName": "gpu"}}}),
		Entry("duplicate vGPU name", map[string]any{"vGPUs": []any{map[string]any{"name": "gpu-0", "profileName": "a"}, map[string]any{"name": "gpu-0", "profileName": "b"}}}),
		Entry("DirectPath device missing name", map[string]any{"dynamicDirectPathIODevices": []any{map[string]any{"vendorID": int64(1)}}}),
		Entry("invalid PCI ID", map[string]any{"dynamicDirectPathIODevices": []any{map[string]any{"name": "pci-0", "vendorID": int64(65536), "deviceID": int64(1)}}}),
		Entry("vGPU missing profileName", map[string]any{"vGPUs": []any{map[string]any{"name": "gpu-0"}}}),
		Entry("vGPU empty profileName", map[string]any{"vGPUs": []any{map[string]any{"name": "gpu-0", "profileName": ""}}}),
		Entry("vGPU unknown type", map[string]any{"vGPUs": []any{map[string]any{"name": "gpu-0", "type": "Other", "profileName": "gpu"}}}),
		Entry("vGPU name not a DNS-1123 label", map[string]any{"vGPUs": []any{map[string]any{"name": "GPU_0", "profileName": "gpu"}}}),
		Entry("vGPU name starts with dash", map[string]any{"vGPUs": []any{map[string]any{"name": "-gpu", "profileName": "gpu"}}}),
		Entry("vGPU name too long", map[string]any{"vGPUs": []any{map[string]any{"name": strings.Repeat("a", 64), "profileName": "gpu"}}}),
		Entry("DirectPath name not a DNS-1123 label", map[string]any{"dynamicDirectPathIODevices": []any{map[string]any{"name": "PCI.0"}}}),
		Entry("DirectPath name ends with dash", map[string]any{"dynamicDirectPathIODevices": []any{map[string]any{"name": "pci-"}}}),
		Entry("DirectPath name too long", map[string]any{"dynamicDirectPathIODevices": []any{map[string]any{"name": strings.Repeat("a", 64)}}}),
		Entry("duplicate DirectPath device name", map[string]any{"dynamicDirectPathIODevices": []any{map[string]any{"name": "pci-0", "vendorID": int64(1)}, map[string]any{"name": "pci-0", "vendorID": int64(2)}}}),
	)
	DescribeTable("validates the device item names and reservedProfileName", func(mutate func(map[string]any), wantInvalid bool) {
		vm := newVM()
		mutate(vm.Object["spec"].(map[string]any))
		if wantInvalid {
			Eventually(func() bool {
				return apierrors.IsInvalid(envTestClient.Create(ctx, vm))
			}).Should(BeTrue(), "expected schema rejection")
			return
		}
		Eventually(func() error { return envTestClient.Create(ctx, vm) }).Should(Succeed())
		DeferCleanup(func() { Expect(envTestClient.Delete(ctx, vm)).To(Succeed()) })
	},
		Entry("max length device names are valid", func(spec map[string]any) {
			hw := spec["hardware"].(map[string]any)
			hw["vGPUs"] = []any{map[string]any{"name": strings.Repeat("a", 63), "profileName": "gpu"}}
			hw["dynamicDirectPathIODevices"] = []any{map[string]any{"name": "0-" + strings.Repeat("b", 59) + "-0"}}
		}, false),
		Entry("empty reservedProfileName means no profile", func(spec map[string]any) {
			spec["reservedProfileName"] = ""
		}, false),
		Entry("omitted reservedProfileName", func(spec map[string]any) {
			delete(spec, "reservedProfileName")
		}, false),
		Entry("DNS-1123 label reservedProfileName", func(spec map[string]any) {
			spec["reservedProfileName"] = "reserved-small"
		}, false),
		Entry("DNS-1123 subdomain reservedProfileName", func(spec map[string]any) {
			spec["reservedProfileName"] = "reserved.small-1"
		}, false),
		Entry("253 character reservedProfileName", func(spec map[string]any) {
			spec["reservedProfileName"] = strings.Repeat("a", 63) + "." + strings.Repeat("a", 63) + "." + strings.Repeat("a", 63) + "." + strings.Repeat("a", 61)
		}, false),
		Entry("254 character reservedProfileName", func(spec map[string]any) {
			spec["reservedProfileName"] = strings.Repeat("a", 254)
		}, true),
		Entry("uppercase reservedProfileName", func(spec map[string]any) {
			spec["reservedProfileName"] = "Reserved"
		}, true),
		Entry("underscore reservedProfileName", func(spec map[string]any) {
			spec["reservedProfileName"] = "reserved_small"
		}, true),
		Entry("leading dot reservedProfileName", func(spec map[string]any) {
			spec["reservedProfileName"] = ".reserved"
		}, true),
		Entry("empty subdomain label reservedProfileName", func(spec map[string]any) {
			spec["reservedProfileName"] = "reserved..small"
		}, true),
		Entry("trailing dash reservedProfileName", func(spec map[string]any) {
			spec["reservedProfileName"] = "reserved-"
		}, true),
	)
})

// The fake client does not evaluate field selectors, so only a real API server
// can show that the selectable field markers on the image CRDs work.
var _ = Describe(
	"VirtualMachineImage selectable fields",
	Label(testlabels.EnvTest),
	func() {

		var (
			ctx       context.Context
			client    ctrlclient.Client
			namespace string
		)

		BeforeEach(func() {
			ctx = pkgcfg.NewContextWithDefaultConfig()
			Expect(pkgcrd.Install(ctx, envTestClient, nil)).To(Succeed())

			for _, crdName := range []string{vmiCRD, cvmiCRD} {
				Eventually(func(g Gomega) {
					crd := &apiextensionsv1.CustomResourceDefinition{}
					g.Expect(envTestClient.Get(
						ctx,
						ctrlclient.ObjectKey{Name: crdName},
						crd)).To(Succeed())

					established := false
					for _, cond := range crd.Status.Conditions {
						if cond.Type == apiextensionsv1.Established &&
							cond.Status == apiextensionsv1.ConditionTrue {
							established = true
						}
					}
					g.Expect(established).To(BeTrue())
				}).Should(Succeed())
			}

			scheme := runtime.NewScheme()
			Expect(vmopv1.AddToScheme(scheme)).To(Succeed())
			Expect(corev1.AddToScheme(scheme)).To(Succeed())

			var err error
			client, err = ctrlclient.New(envTestEnv.Config, ctrlclient.Options{Scheme: scheme})
			Expect(err).ToNot(HaveOccurred())

			ns := &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{GenerateName: "vmi-fields-test-"},
			}
			Expect(client.Create(ctx, ns)).To(Succeed())
			namespace = ns.Name

			for _, s := range []struct{ name, displayName, itemID string }{
				{"vmi-1", "photon", "item-1"},
				{"vmi-2", "ubuntu", "item-2"},
			} {
				vmi := &vmopv1.VirtualMachineImage{
					ObjectMeta: metav1.ObjectMeta{
						Name:      s.name,
						Namespace: namespace,
					},
				}
				Expect(client.Create(ctx, vmi)).To(Succeed())
				vmi.Status.Name = s.displayName
				vmi.Status.ProviderItemID = s.itemID
				Expect(client.Status().Update(ctx, vmi)).To(Succeed())
			}
		})

		DescribeTable("should filter by a declared field",
			func(field, value, expName string) {
				var list vmopv1.VirtualMachineImageList
				Expect(client.List(
					ctx,
					&list,
					ctrlclient.InNamespace(namespace),
					ctrlclient.MatchingFields{field: value})).To(Succeed())
				Expect(list.Items).To(HaveLen(1))
				Expect(list.Items[0].Name).To(Equal(expName))
			},
			Entry("status.name", "status.name", "ubuntu", "vmi-2"),
			Entry("status.providerItemID", "status.providerItemID", "item-1", "vmi-1"),
		)

		It("should accept status.name for ClusterVirtualMachineImage", func() {
			var list vmopv1.ClusterVirtualMachineImageList
			Expect(client.List(
				ctx,
				&list,
				ctrlclient.MatchingFields{"status.name": "photon"})).To(Succeed())
		})

		It("should reject an undeclared field", func() {
			var list vmopv1.VirtualMachineImageList
			err := client.List(
				ctx,
				&list,
				ctrlclient.InNamespace(namespace),
				ctrlclient.MatchingFields{"status.type": "OVF"})
			Expect(apierrors.IsBadRequest(err)).To(BeTrue())
			Expect(err).To(MatchError(ContainSubstring("field label not supported")))
		})
	})
