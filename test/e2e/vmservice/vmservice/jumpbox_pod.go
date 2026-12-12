// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmservice

import (
	"context"
	"fmt"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	e2eframework "github.com/vmware-tanzu/vm-operator/test/e2e/framework"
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
					// The jumpbox only installs a few packages and then proxies SSH, so its
					// footprint is small. The request keeps the Pod out of the BestEffort
					// class, and the memory limit leaves headroom above the tdnf install.
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("100m"),
							corev1.ResourceMemory: resource.MustParse("256Mi"),
						},
						Limits: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("512Mi"),
						},
					},
					// Prepare the container to act as a jumpbox and keep it
					// running. Packages come from the Photon 5 updates mirror.
					Command: []string{"/bin/bash", "-c", `set -ex
rm -f /etc/yum.repos.d/*.repo
cat > /etc/yum.repos.d/photon-mirror.repo <<'EOF'
[photon-mirror]
name=Photon Linux 5.0 (x86_64) Updates
baseurl=https://packages.vcfd.broadcom.net/artifactory/photonos-official-generic-prod-local/$releasever/photon_updates_$releasever_$basearch
enabled=1
gpgcheck=1
gpgkey=file:///etc/pki/rpm-gpg/VMWARE-RPM-GPG-KEY-4096
EOF
echo "$(date -u +%FT%TZ) tdnf install starting"
tdnf -4 -v -d debug install -y openssh-clients sshpass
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
// Ready condition. The timeout comes from the wait-pod-ready interval. On
// timeout, the failure message includes the output of kubectl describe for the
// Pod.
func WaitForJumpboxPodReady(ctx context.Context, config *config.E2EConfig, clusterProxy *common.VMServiceClusterProxy, namespace string) {
	GinkgoHelper()
	client := clusterProxy.GetClient()
	Eventually(func(g Gomega) {
		pod, err := utils.GetPod(ctx, client, namespace, consts.JumpboxPodName)
		g.Expect(err).ToNot(HaveOccurred(), "failed to get jumpbox pod")
		g.Expect(isPodReady(pod)).To(BeTrue(), "jumpbox pod is not ready")
	}, config.GetIntervals("default", "wait-pod-ready")...).Should(Succeed(),
		func() string {
			return fmt.Sprintf("Timed out waiting for jumpbox pod %s/%s to be ready:\n%s",
				namespace, consts.JumpboxPodName,
				describeJumpboxPod(ctx, clusterProxy.GetKubeconfigPath(), namespace, consts.JumpboxPodName))
		})
}

// describeJumpboxPod returns the output of kubectl describe for the Pod, which
// includes its status and events. It is used as the failure message when the
// jumpbox Pod does not become ready in time.
func describeJumpboxPod(ctx context.Context, kubeconfigPath, namespace, name string) string {
	var b strings.Builder

	stdout, stderr, err := e2eframework.KubectlDescribeWithNamespacedName(ctx, kubeconfigPath, "pod", namespace, name)
	if err != nil {
		fmt.Fprintf(&b, "kubectl describe pod %s/%s failed: %v: %s\n", namespace, name, err, stderr)
	} else {
		b.Write(stdout)
	}

	// Include the logs of the current container and, when it has restarted,
	// the previous one, so a failed package install can be seen after the
	// fact.
	for _, previous := range []bool{false, true} {
		args := []string{"--kubeconfig", kubeconfigPath, "logs", "-n", namespace, name, "--tail=200"}
		label := "logs"
		if previous {
			args = append(args, "--previous")
			label = "previous logs"
		}
		logs := e2eframework.NewCommand(
			e2eframework.WithCommand("kubectl"),
			e2eframework.WithArgs(args...),
		)
		out, errOut, err := logs.Run(ctx)
		if err != nil {
			if previous {
				// There is no previous container when the pod has not restarted.
				continue
			}
			fmt.Fprintf(&b, "kubectl %s failed: %v: %s\n", label, err, errOut)
			continue
		}
		fmt.Fprintf(&b, "--- %s ---\n%s", label, out)
	}
	return b.String()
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
