// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package crd_test

import (
	"context"
	"slices"
	"strings"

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
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgcrd "github.com/vmware-tanzu/vm-operator/pkg/crd"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
)

const (
	storagePoliciesCRD = "storagepolicies.infra.vmware.com"
)

var (
	basesNonGated = []string{
		"clustervirtualmachineimages.vmoperator.vmware.com",
		"contentlibraryproviders.vmoperator.vmware.com",
		"contentsourcebindings.vmoperator.vmware.com",
		"contentsources.vmoperator.vmware.com",
		"virtualmachineclassbindings.vmoperator.vmware.com",
		"virtualmachineclasses.vmoperator.vmware.com",
		"virtualmachineimages.vmoperator.vmware.com",
		"virtualmachinepublishrequests.vmoperator.vmware.com",
		"virtualmachinereplicasets.vmoperator.vmware.com",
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

	basesAll = slices.Concat(
		basesNonGated,
		basesFastDeploy,
		basesImmutableClasses,
		basesSnapshots,
		basesVMGroups,
	)

	externalBYOK = []string{
		"encryptionclasses.encryption.vmware.com",
	}

	externalVSpherePolicy = []string{
		"computepolicies.vsphere.policy.vmware.com",
		"policyevaluations.vsphere.policy.vmware.com",
		"tagpolicies.vsphere.policy.vmware.com",
	}

	externalVMEviction = []string{
		"automaticvmevictionpolicies.vsphere.policy.vmware.com",
		"besteffortrestartpolicies.vsphere.policy.vmware.com",
	}

	externalAll = slices.Concat(
		externalBYOK,
		externalVSpherePolicy,
		externalVMEviction,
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
				FastDeploy:       false,
				ImmutableClasses: false,
				VMGroups:         false,
				VMSnapshots:      false,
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

	AfterEach(func() {
		ctx = nil
		client = nil
	})

	assertField := func(expected bool, fields ...string) {
		GinkgoHelper()

		obj := unstructured.Unstructured{
			Object: map[string]any{},
		}
		obj.SetAPIVersion("apiextensions.k8s.io/v1")
		obj.SetKind("CustomResourceDefinition")
		obj.SetName("virtualmachines.vmoperator.vmware.com")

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
			)

			DescribeTable("vm api should not have status fields",
				func(field string) {
					fields := statusFieldPath(field)
					assertField(false, fields...)
				},
				Entry("currentSnapshot", "currentSnapshot"),
				Entry("rootSnapshots", "rootSnapshots"),
				Entry("policies", "policies"),
				Entry("volumes diskMode", "volumes.[].diskMode"),
				Entry("volumes sharingMode", "volumes.[].sharingMode"),
				Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
				Entry("volumes controllerType", "volumes.[].controllerType"),
				Entry("hardware controllers", "hardware.controllers"),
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

		When("all features are enabled", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.FastDeploy = true
					config.Features.ImmutableClasses = true
					config.Features.VMGroups = true
					config.Features.VMSnapshots = true
					config.Features.VSpherePolicies = true
					config.Features.VMEviction = true
					config.Features.BringYourOwnEncryptionKey = true
					config.Features.GuestCustomizationVCDParity = true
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
						FastDeploy:                true,
						ImmutableClasses:          true,
						VMGroups:                  true,
						VMSnapshots:               true,
						VSpherePolicies:           true,
						VMEviction:                true,
						BringYourOwnEncryptionKey: true,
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
				)

				DescribeTable("vm api should have removed status fields",
					func(field string) {
						fields := statusFieldPath(field)
						assertField(true, fields...)
					},
					Entry("currentSnapshot", "currentSnapshot"),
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
				)

				DescribeTable("vm api should have removed status fields",
					func(field string) {
						fields := statusFieldPath(field)
						assertField(false, fields...)
					},
					Entry("currentSnapshot", "currentSnapshot"),
					Entry("rootSnapshots", "rootSnapshots"),
					Entry("policies", "policies"),
					Entry("volumes diskMode", "volumes.[].diskMode"),
					Entry("volumes sharingMode", "volumes.[].sharingMode"),
					Entry("volumes controllerBusNumber", "volumes.[].controllerBusNumber"),
					Entry("volumes controllerType", "volumes.[].controllerType"),
					Entry("hardware controllers", "hardware.controllers"),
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
					)

					DescribeTable("vm api should have removed status fields",
						func(field string) {
							fields := statusFieldPath(field)
							assertField(false, fields...)
						},
						Entry("currentSnapshot", "currentSnapshot"),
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
