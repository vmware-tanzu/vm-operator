// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package flexvmclasses

import (
	"context"
	"fmt"

	ginkgo "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
)

// ClassSchemaSpec verifies the installed VM class CRD schemas. It reads only
// CRDs, so it needs no image, class, VM or vCenter session and runs on any
// WCP Supervisor, whether or not classless VMs are supported. Classes cannot
// be written by the E2E user, so envtest covers admission and the unit tests
// cover conversion.
func ClassSchemaSpec(ctx context.Context, inputGetter func() SpecInput) {
	var client ctrlclient.Client

	ginkgo.BeforeEach(func() {
		if phase := StagedUpgradePhase(); phase != "" {
			ginkgo.Skip(fmt.Sprintf("%s=%s selects the staged upgrade specs only", UpgradePhaseEnv, phase))
		}
		input := inputGetter()
		Expect(input.Config).NotTo(BeNil())
		Expect(input.ClusterProxy).NotTo(BeNil())
		skipper.SkipUnlessInfraIs(input.Config.InfraConfig.InfraName, consts.WCP)
		client = input.ClusterProxy.(*common.VMServiceClusterProxy).GetClient()
	})

	// New behavior: the v1alpha6 class CRDs replace reservedProfileID with the
	// reservedProfileName policy.
	ginkgo.It("publishes the v1alpha6 reserved profile policy", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		names := []string{"virtualmachineclasses"}
		// The class instance CRD is installed only with immutable classes.
		if inputGetter().Config.SupervisorCapabilities[consts.VMServiceImmutableClassesCapabilityName] {
			names = append(names, "virtualmachineclassinstances")
		}
		for _, name := range names {
			version := classCRDVersion(ctx, client, name+".vmoperator.vmware.com", "v1alpha6")
			props, _, err := unstructured.NestedMap(version,
				"schema", "openAPIV3Schema", "properties", "spec", "properties")
			Expect(err).NotTo(HaveOccurred())
			Expect(props).NotTo(HaveKey("reservedProfileID"), name)
			Expect(props).To(HaveKey("reservedProfileName"), name)
			policy, _, err := unstructured.NestedMap(props, "reservedProfileName", "properties")
			Expect(err).NotTo(HaveOccurred())
			Expect(policy).To(HaveKey("default"), name)
			Expect(policy).To(HaveKey("allowed"), name)
			Expect(policy).To(HaveKey("required"), name)
		}
	})

	// New behavior: the class mutating webhook that defaults
	// unlistedFieldPolicy is registered for v1alpha6. The E2E user cannot write classes, so the defaulting itself is
	// covered by envtest; this guards the deployment, since a webhook that is
	// registered with the server but missing from the Supervisor's webhook
	// configuration never runs. The VI admin class spec in class_devices.go
	// checks the Deny default the webhook must agree with.
	ginkgo.It("registers the class mutating webhook for v1alpha6 with Equivalent matching", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		const webhookName = "default.mutating.virtualmachineclass.v1alpha6.vmoperator.vmware.com"

		list := &unstructured.UnstructuredList{}
		list.SetGroupVersionKind(schema.GroupVersionKind{
			Group:   "admissionregistration.k8s.io",
			Version: "v1",
			Kind:    "MutatingWebhookConfigurationList",
		})
		Expect(client.List(ctx, list)).To(Succeed())

		var found []map[string]any
		for _, config := range list.Items {
			webhooks, _, err := unstructured.NestedSlice(config.Object, "webhooks")
			Expect(err).NotTo(HaveOccurred())
			for _, w := range webhooks {
				webhook, ok := w.(map[string]any)
				Expect(ok).To(BeTrue())
				if webhook["name"] == webhookName {
					found = append(found, webhook)
				}
			}
		}
		Expect(found).To(HaveLen(1), "the %s webhook must be registered exactly once", webhookName)

		// An equivalent API version, such as a v1alpha1 write from vCenter, is
		// converted and goes through the webhook like the validating one.
		Expect(found[0]["matchPolicy"]).To(Equal("Equivalent"))
		rules, _, err := unstructured.NestedSlice(found[0], "rules")
		Expect(err).NotTo(HaveOccurred())
		Expect(rules).To(HaveLen(1))
		versions, _, err := unstructured.NestedStringSlice(rules[0].(map[string]any), "apiVersions")
		Expect(err).NotTo(HaveOccurred())
		Expect(versions).To(Equal([]string{"v1alpha6"}))
	})

	// Existing behavior: the v1alpha5 schema still carries the profile ID that
	// older writers use.
	ginkgo.It("keeps reservedProfileID in the v1alpha5 class schema", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		version := classCRDVersion(ctx, client, "virtualmachineclasses.vmoperator.vmware.com", "v1alpha5")
		props, _, err := unstructured.NestedMap(version,
			"schema", "openAPIV3Schema", "properties", "spec", "properties")
		Expect(err).NotTo(HaveOccurred())
		Expect(props).To(HaveKey("reservedProfileID"))
		Expect(props).NotTo(HaveKey("reservedProfileName"))
	})

	// New behavior: v1alpha6 classes have a set of zones. Existing behavior:
	// v1alpha5 classes have no zones.
	ginkgo.It("publishes the class zones in v1alpha6 only", ginkgo.Label(FeatureLabel, "extended-functional", "experimental"), func() {
		names := []string{"virtualmachineclasses"}
		// The class instance CRD is installed only with immutable classes.
		if inputGetter().Config.SupervisorCapabilities[consts.VMServiceImmutableClassesCapabilityName] {
			names = append(names, "virtualmachineclassinstances")
		}
		for _, name := range names {
			version := classCRDVersion(ctx, client, name+".vmoperator.vmware.com", "v1alpha6")
			listType, found, err := unstructured.NestedString(version,
				"schema", "openAPIV3Schema", "properties", "spec", "properties", "zones", "x-kubernetes-list-type")
			Expect(err).NotTo(HaveOccurred())
			Expect(found).To(BeTrue(), "%s has no spec.zones list type", name)
			Expect(listType).To(Equal("set"), name)

			version = classCRDVersion(ctx, client, name+".vmoperator.vmware.com", "v1alpha5")
			props, _, err := unstructured.NestedMap(version,
				"schema", "openAPIV3Schema", "properties", "spec", "properties")
			Expect(err).NotTo(HaveOccurred())
			Expect(props).NotTo(HaveKey("zones"), name)
		}
	})
}
