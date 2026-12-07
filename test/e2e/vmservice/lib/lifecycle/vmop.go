// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package lifecycle

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"

	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
)

// GetLifecycleStages returns the cluster-scoped LifecycleStages VM Operator
// publishes on startup.
func GetLifecycleStages(
	ctx context.Context,
	client ctrlclient.Client) (*lifecyclev1.LifecycleStages, error) {

	stages := &lifecyclev1.LifecycleStages{}
	if err := client.Get(ctx, types.NamespacedName{Name: StagesObjectName}, stages); err != nil {
		return nil, err
	}

	return stages, nil
}

// RestartVMOperator triggers a rollout of the VM Operator deployment and waits
// for it to complete.
func RestartVMOperator(
	ctx context.Context,
	config *e2eConfig.E2EConfig,
	client ctrlclient.Client) {

	GinkgoHelper()

	key := types.NamespacedName{
		Namespace: config.GetVariable("VMOPNamespace"),
		Name:      config.GetVariable("VMOPDeploymentName"),
	}

	By("Restarting VM Operator " + key.String())

	deployment := &appsv1.Deployment{}
	Expect(client.Get(ctx, key, deployment)).To(Succeed(), "get deployment %s", key)

	base := deployment.DeepCopy()
	if deployment.Spec.Template.Annotations == nil {
		deployment.Spec.Template.Annotations = map[string]string{}
	}
	deployment.Spec.Template.Annotations["kubectl.kubernetes.io/restartedAt"] =
		time.Now().UTC().Format(time.RFC3339)
	Expect(client.Patch(ctx, deployment, ctrlclient.MergeFrom(base))).To(Succeed(),
		"patch deployment %s", key)
	generation := deployment.Generation

	Eventually(func(g Gomega) {
		d := &appsv1.Deployment{}
		g.Expect(client.Get(ctx, key, d)).To(Succeed())
		g.Expect(d.Status.ObservedGeneration).To(BeNumerically(">", generation-1))
		g.Expect(d.Status.UpdatedReplicas).To(Equal(d.Status.Replicas))
		g.Expect(d.Status.ReadyReplicas).To(Equal(d.Status.Replicas))
		g.Expect(d.Status.AvailableReplicas).To(Equal(d.Status.Replicas))
	}, config.GetIntervals("default", "wait-vmop-restart")...).
		WithContext(ctx).Should(Succeed(), "timed out waiting for %s to roll out", key)
}
