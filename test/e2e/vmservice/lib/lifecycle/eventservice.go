// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package lifecycle

import (
	"bytes"
	"context"
	"fmt"
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/kubernetes/test/e2e/framework"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"

	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
)

const (
	// EventServiceYAMLEnv names the environment variable that holds the path
	// to the Event Service Carvel Supervisor Service YAML published by the
	// Lifecycle Framework team. The file is not kept in this repository.
	EventServiceYAMLEnv = "EVENT_SERVICE_YAML"

	lifecycleHookCRDName = "lifecyclehooks." + lifecyclev1.GroupName
)

// carvelDoc is the part of a Carvel PackageMetadata or Package document that
// EnableEventService reads.
type carvelDoc struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Spec struct {
		Version string `json:"version"`
	} `json:"spec"`
}

// EnableEventService makes sure the Event Service Supervisor Service, which
// runs the Lifecycle Operator, is registered, activated and enabled on the
// Supervisor, and waits until the Lifecycle Operator's CRDs exist.
//
// It does nothing when the CRDs are already installed. Otherwise it needs the
// YAML at the path in EVENT_SERVICE_YAML, and fails if that is not set. The
// service ID and version are read from the YAML. The service is left enabled
// afterward, since other specs and runs share the Supervisor.
func EnableEventService(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	wcpClient wcp.WorkloadManagementAPI,
	client ctrlclient.Client) {

	GinkgoHelper()

	if lifecycleCRDInstalled(ctx, client) {
		framework.Logf("Lifecycle Operator CRDs are installed, Event Service is already enabled")
		return
	}

	By("Enabling the Event Service Supervisor Service")

	path := os.Getenv(EventServiceYAMLEnv)
	Expect(path).ToNot(BeEmpty(),
		"the Lifecycle Operator CRDs are not installed; set %s to the Event Service YAML to enable it",
		EventServiceYAMLEnv)

	carvelYAML, err := os.ReadFile(path)
	Expect(err).ToNot(HaveOccurred(), "read %s=%s", EventServiceYAMLEnv, path)

	serviceID, version, err := parseEventServiceYAML(carvelYAML)
	Expect(err).ToNot(HaveOccurred(), "parse %s", path)

	clusters, err := wcpClient.ListClusters()
	Expect(err).ToNot(HaveOccurred(), "list WCP clusters")
	Expect(clusters).To(HaveLen(1),
		"expected exactly one Supervisor cluster to enable %s on", serviceID)
	cluster := clusters[0].MoID

	// Registering fails when the service or version is already registered, so
	// a failure is logged and the next step decides if it mattered.
	if err := wcpClient.RegisterCarvelService(carvelYAML); err != nil {
		framework.Logf("register service %s failed, trying to add version %s: %v", serviceID, version, err)

		if err := wcpClient.RegisterCarvelServiceVersion(serviceID, carvelYAML); err != nil {
			framework.Logf("register version %s of %s failed, assuming it exists: %v", version, serviceID, err)
		}
	}

	Expect(wcpClient.ActivateSupervisorService(serviceID)).To(Succeed(),
		"activate Supervisor Service %s", serviceID)

	// Create fails if the service is already on the cluster, for instance
	// while it is still installing; Set then reconciles it to the version.
	if createErr := wcpClient.CreateOrSetClusterSupervisorService(
		wcp.Create, cluster, serviceID, version, nil); createErr != nil {

		framework.Logf("create of %s %s on %s failed, trying set: %v",
			serviceID, version, cluster, createErr)
		Expect(wcpClient.CreateOrSetClusterSupervisorService(
			wcp.Set, cluster, serviceID, version, nil)).To(Succeed(),
			"enable %s %s on %s (create failed with: %v)", serviceID, version, cluster, createErr)
	}

	Eventually(func() bool {
		return lifecycleCRDInstalled(ctx, client)
	}, config.GetIntervals("default", "wait-event-service-enabled")...).
		WithContext(ctx).Should(BeTrue(),
		"timed out waiting for CRD %s after enabling %s %s", lifecycleHookCRDName, serviceID, version)
}

// parseEventServiceYAML returns the Supervisor Service ID and version from a
// Carvel PackageMetadata and Package multi-document YAML.
func parseEventServiceYAML(data []byte) (serviceID, version string, err error) {
	for raw := range bytes.SplitSeq(data, []byte("\n---")) {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}

		var doc carvelDoc
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return "", "", fmt.Errorf("unmarshal document: %w", err)
		}

		switch doc.Kind {
		case "PackageMetadata":
			serviceID = doc.Metadata.Name
		case "Package":
			version = doc.Spec.Version
		}
	}

	if serviceID == "" || version == "" {
		return "", "", fmt.Errorf(
			"expected a PackageMetadata name and a Package version, got %q and %q", serviceID, version)
	}

	return serviceID, version, nil
}

func lifecycleCRDInstalled(ctx context.Context, client ctrlclient.Client) bool {
	GinkgoHelper()

	err := client.Get(ctx, types.NamespacedName{Name: lifecycleHookCRDName},
		&apiextensionsv1.CustomResourceDefinition{})
	if apierrors.IsNotFound(err) {
		return false
	}
	Expect(err).ToNot(HaveOccurred(), "get CRD %s", lifecycleHookCRDName)

	return true
}
