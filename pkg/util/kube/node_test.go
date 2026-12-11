// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package kube_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
)

var _ = Describe("GetNodeNameForESXHostMoID", func() {
	var (
		ctx      context.Context
		client   ctrlclient.Client
		withObjs []ctrlclient.Object
	)

	BeforeEach(func() {
		ctx = context.Background()
		withObjs = []ctrlclient.Object{
			&corev1.Node{
				ObjectMeta: metav1.ObjectMeta{
					Name: "esx-1.example.com",
					Annotations: map[string]string{
						kubeutil.ESXHostMoIDNodeAnnotationKey: "host-1",
					},
				},
			},
			&corev1.Node{
				ObjectMeta: metav1.ObjectMeta{
					Name: "esx-2.example.com",
					Annotations: map[string]string{
						kubeutil.ESXHostMoIDNodeAnnotationKey: "host-2",
					},
				},
			},
		}
	})

	JustBeforeEach(func() {
		client = fake.NewClientBuilder().WithObjects(withObjs...).Build()
	})

	It("returns the name of the Node annotated with the host's MoID", func() {
		Expect(kubeutil.GetNodeNameForESXHostMoID(ctx, client, "host-2")).
			To(Equal("esx-2.example.com"))
	})

	It("returns an error when no Node is annotated with the host's MoID", func() {
		_, err := kubeutil.GetNodeNameForESXHostMoID(ctx, client, "host-3")
		Expect(err).To(MatchError(ContainSubstring(`with value "host-3"`)))
	})
})
