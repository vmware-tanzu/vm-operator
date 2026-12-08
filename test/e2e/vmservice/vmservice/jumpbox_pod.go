// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmservice

import (
	"context"

	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/e2e/manifestbuilders"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
)

const (
	jumpboxPodImage = "dockerhub.packages.vcfd.broadcom.net/library/photon:5.0"

	// jumpboxPodScript prepares the Photon container to act as a jumpbox and
	// then keeps it running. Only the extras repo is removed so the base and
	// updates repos remain available to tdnf.
	jumpboxPodScript = `set -ex
rm -f /etc/yum.repos.d/photon-extras.repo
tdnf install -y openssh-clients sshpass
mkdir -p /root/.ssh
while true; do sleep 30; done
`
)

// DeployJumpboxPod creates a jumpbox Pod named consts.JumpboxPodName in
// the given namespace. The jumpbox reaches VM Service VMs that are not directly
// reachable from the test runner.
func DeployJumpboxPod(ctx context.Context, clusterProxy *common.VMServiceClusterProxy, namespace string) {
	podYAML := jumpboxPodYAML(consts.JumpboxPodName, namespace)
	Expect(clusterProxy.ApplyWithArgs(ctx, podYAML)).To(Succeed(), "failed to create jumpbox Pod")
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
					Name:    name,
					Image:   jumpboxPodImage,
					Command: []string{"/bin/bash", "-c", jumpboxPodScript},
					SecurityContext: &corev1.SecurityContext{
						RunAsUser: ptr.To(int64(0)),
					},
				},
			},
		},
	}
}
