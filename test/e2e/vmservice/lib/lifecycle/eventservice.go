// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package lifecycle

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/kubernetes/test/e2e/framework"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"

	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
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

	// A multi-zone or multi-Supervisor deployment has several Supervisors. The
	// service goes on the one the kubeconfig points at, which is where the
	// specs run.
	supervisor := vcenter.GetSupervisorIDFromKubeconfig(ctx, config.InfraConfig.KubeconfigPath)
	Expect(supervisor).ToNot(BeEmpty(),
		"could not find the Supervisor ID for kubeconfig %s", config.InfraConfig.KubeconfigPath)

	// Each step below runs only until it reaches a state that already holds,
	// so a rerun after a partial earlier run, or against a Supervisor where the
	// service is registered but not enabled, goes on to the next step.
	//
	// Registering a service also registers its first version, and fails if the
	// service is already there. Then try the version alone, which fails if that
	// exists too. Any other failure is a real one.
	if err := wcpClient.RegisterCarvelService(carvelYAML); err != nil {
		Expect(dcliResponseContains(err, "already exists")).To(BeTrue(),
			"register Supervisor Service %s: %v", serviceID, err)
		framework.Logf("Supervisor Service %s is registered, adding version %s", serviceID, version)

		if err := wcpClient.RegisterCarvelServiceVersion(serviceID, carvelYAML); err != nil {
			Expect(dcliResponseContains(err, "already exists")).To(BeTrue(),
				"register version %s of Supervisor Service %s: %v", version, serviceID, err)
			framework.Logf("Supervisor Service %s version %s is already registered", serviceID, version)
		}
	}

	// A newly registered service can already be active, and activating an
	// active service is an error.
	if err := wcpClient.ActivateSupervisorService(serviceID); err != nil {
		Expect(dcliResponseContains(err, "already active")).To(BeTrue(),
			"activate Supervisor Service %s: %v", serviceID, err)
		framework.Logf("Supervisor Service %s is already active", serviceID)
	}

	installOnSupervisor(wcpClient, supervisor, serviceID, version)

	Eventually(func() bool {
		return lifecycleCRDInstalled(ctx, client)
	}, config.GetIntervals("default", "wait-event-service-enabled")...).
		WithContext(ctx).Should(BeTrue(),
		"timed out waiting for CRD %s after enabling %s %s", lifecycleHookCRDName, serviceID, version)
}

// installOnSupervisor installs the service version on one Supervisor and
// accepts unverified images, which the suite's Event Service build needs and
// which only the supervisor-scoped API can do. The install can fail while the
// platform operators behind it are not ready, so it is retried. An install that
// already exists counts as done.
func installOnSupervisor(wcpClient wcp.WorkloadManagementAPI, supervisor, serviceID, version string) {
	GinkgoHelper()

	Eventually(func(g Gomega) {
		err := wcpClient.InstallSupervisorService(supervisor, serviceID, version, true)
		if err != nil && dcliResponseContains(err, "already exists") {
			framework.Logf("Supervisor Service %s %s is already installed on Supervisor %s",
				serviceID, version, supervisor)

			return
		}
		g.Expect(err).ToNot(HaveOccurred())
	}, 2*time.Minute, 20*time.Second).Should(Succeed(),
		"install %s %s on Supervisor %s", serviceID, version, supervisor)
}

// dcliResponseContains reports whether err is a dcli error whose response
// contains substr. The wcp error text is the exit status, so the reason is only
// in the response.
func dcliResponseContains(err error, substr string) bool {
	var dcliErr wcp.DcliError

	return errors.As(err, &dcliErr) && strings.Contains(dcliErr.Response(), substr)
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
