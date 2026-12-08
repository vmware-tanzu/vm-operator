// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmservice

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/vmware-tanzu/vm-operator/test/e2e/manifestbuilders"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
)

const jumpboxPodImage = "dockerhub.packages.vcfd.broadcom.net/library/photon:5.0"

// DeployJumpboxPod creates a jumpbox Pod named consts.JumpboxPodName in
// the given namespace. The jumpbox reaches VM Service VMs that are not directly
// reachable from the test runner.
func DeployJumpboxPod(ctx context.Context, clusterProxy *common.VMServiceClusterProxy, namespace string) {
	podYAML := jumpboxPodYAML(consts.JumpboxPodName, namespace)
	Expect(clusterProxy.ApplyWithArgs(ctx, podYAML)).To(Succeed(), "failed to create jumpbox pod")
}

// jumpboxPodYAML returns the manifest for a jumpbox Pod with the given name
// in the given namespace.
func jumpboxPodYAML(name, namespace string) []byte {
	return manifestbuilders.ToYAML(jumpboxPod(name, namespace))
}

// jumpboxPod returns a Photon OS Pod that installs the SSH client tools when
// the container starts.
func jumpboxPod(name, namespace string) *corev1.Pod {
	return &corev1.Pod{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{
					Name:  name,
					Image: jumpboxPodImage,
					// Prepare the container to act as a jumpbox and keep it
					// running. Only the extras repo is removed so the base and
					// updates repos remain available to tdnf.
					Command: []string{"/bin/bash", "-c", `set -ex
rm -f /etc/yum.repos.d/photon-extras.repo
tdnf install -y openssh-clients sshpass
mkdir -p /root/.ssh
while true; do sleep 30; done
`},
					// Ready only once the SSH tools are installed.
					ReadinessProbe: &corev1.Probe{
						ProbeHandler: corev1.ProbeHandler{
							Exec: &corev1.ExecAction{
								Command: []string{"/bin/bash", "-c", "sshpass -V && ssh -V"},
							},
						},
						PeriodSeconds: 5,
					},
					SecurityContext: &corev1.SecurityContext{
						RunAsUser: new(int64(0)),
					},
				},
			},
		},
	}
}

// WaitForJumpboxPodReady waits until the jumpbox Pod in namespace reports the
// Ready condition. The timeout comes from the wait-pod-ready interval.
func WaitForJumpboxPodReady(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, namespace string) {
	GinkgoHelper()
	Eventually(func(g Gomega) {
		pod, err := utils.GetPod(ctx, client, namespace, consts.JumpboxPodName)
		g.Expect(err).ToNot(HaveOccurred(), "failed to get jumpbox pod")
		g.Expect(isPodReady(pod)).To(BeTrue(), "jumpbox pod is not ready")
	}, config.GetIntervals("default", "wait-pod-ready")...).Should(Succeed(),
		"Timed out waiting for jumpbox pod %s/%s to be ready", namespace, consts.JumpboxPodName)
}

// isPodReady reports whether pod has the Ready condition set to True.
func isPodReady(pod *corev1.Pod) bool {
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}
