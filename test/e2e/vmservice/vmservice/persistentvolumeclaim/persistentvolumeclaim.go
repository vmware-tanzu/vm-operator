// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

// Package persistentvolumeclaim contains E2E tests for the PersistentVolumeClaim
// admission webhook that guards instance storage PVCs.
package persistentvolumeclaim

import (
	"context"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	capiutil "sigs.k8s.io/cluster-api/util"

	"github.com/vmware-tanzu/vm-operator/test/e2e/manifestbuilders"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/wcpframework"
)

const (
	// instanceStorageLabelKey is the label that marks a PVC as instance
	// storage. The webhook configuration only sends PVCs with this label
	// (or that previously had it) to VM Operator.
	instanceStorageLabelKey = "vmoperator.vmware.com/instance-storage-resource"

	notAllowedMsg = "with instance storage label is not allowed"
	addLabelMsg   = "adding instance storage label is not allowed"
)

// SpecInput is the input to Spec.
type SpecInput struct {
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	Config           *e2eConfig.E2EConfig
	WCPNamespaceName string
	StorageClassName string
}

// Spec exercises the PersistentVolumeClaim validating webhook as a
// non-privileged user. Unlabeled PVCs are not sent to the webhook and so
// behave normally; PVCs that have, or gain, the instance storage label are
// rejected.
func Spec(ctx context.Context, inputGetter func() SpecInput) {
	const specName = "pvc-instance-storage-webhook"

	var (
		input    SpecInput
		svClient ctrlclient.Client
	)

	newPVC := func(name string, labels map[string]string) *corev1.PersistentVolumeClaim {
		GinkgoHelper()

		pvc, err := manifestbuilders.PersistentVolumeClaim(manifestbuilders.PVC{
			ClaimName:        name,
			Namespace:        input.WCPNamespaceName,
			StorageClassName: input.StorageClassName,
			RequestSize:      "1Gi",
		})
		Expect(err).ToNot(HaveOccurred(), "failed to build PVC %s", name)
		pvc.Labels = labels
		return pvc
	}

	BeforeEach(func() {
		input = inputGetter()
		Expect(input.Config).ToNot(BeNil(),
			"Invalid argument. input.Config can't be nil when calling %s spec", specName)
		Expect(input.ClusterProxy).ToNot(BeNil(),
			"Invalid argument. input.ClusterProxy can't be nil when calling %s spec", specName)
		Expect(input.WCPNamespaceName).ToNot(BeEmpty(),
			"Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", specName)

		svClient = input.ClusterProxy.(*common.VMServiceClusterProxy).GetClient()
	})

	Context("When a non-privileged user manages PVCs", Label("core-functional", "experimental"), func() {
		It("rejects creating a PVC with the instance storage label", func() {
			name := fmt.Sprintf("e2e-is-create-%s", capiutil.RandomString(6))
			pvc := newPVC(name, map[string]string{instanceStorageLabelKey: ""})

			err := svClient.Create(ctx, pvc)
			if err == nil {
				// Do not leak the PVC if the webhook let it through.
				DeferCleanup(func() { _ = svClient.Delete(ctx, pvc) })
			}
			Expect(err).To(HaveOccurred(), "labeled PVC create should be denied")
			Expect(err.Error()).To(ContainSubstring(notAllowedMsg))
		})

		It("allows an unlabeled PVC but rejects adding the instance storage label", func() {
			name := fmt.Sprintf("e2e-is-update-%s", capiutil.RandomString(6))
			pvc := newPVC(name, nil)

			By("Creating a PVC without the label, which is not sent to the webhook")
			Expect(svClient.Create(ctx, pvc)).To(Succeed(), "unlabeled PVC create should be allowed")
			DeferCleanup(func() {
				err := svClient.Delete(ctx, pvc)
				Expect(ctrlclient.IgnoreNotFound(err)).To(Succeed(), "failed to delete PVC %s", name)
			})

			By("Adding the label, which the webhook must reject")
			Eventually(func(g Gomega) {
				cur := &corev1.PersistentVolumeClaim{}
				g.Expect(svClient.Get(ctx, ctrlclient.ObjectKeyFromObject(pvc), cur)).To(Succeed())
				cur.Labels = map[string]string{instanceStorageLabelKey: ""}

				err := svClient.Update(ctx, cur)
				g.Expect(err).To(HaveOccurred())
				// A conflict means another writer touched the PVC; retry.
				g.Expect(apierrors.IsConflict(err)).To(BeFalse(), "retry on conflict")
				g.Expect(err.Error()).To(ContainSubstring(addLabelMsg))
			}).Should(Succeed(), "adding the instance storage label should be denied")
		})
	})
}
