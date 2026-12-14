// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package node_test

import (
	"context"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"

	"github.com/vmware-tanzu/vm-operator/controllers/infra/node"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgmgr "github.com/vmware-tanzu/vm-operator/pkg/manager"
	providerfake "github.com/vmware-tanzu/vm-operator/pkg/providers/fake"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func intgTests() {
	Describe(
		"Reconcile",
		Label(
			testlabels.Controller,
			testlabels.EnvTest,
			testlabels.API,
		),
		intgTestsReconcile,
	)
}

func intgTestsReconcile() {
	var (
		ctx *builder.IntegrationTestContext
		obj *corev1.Node
	)

	BeforeEach(func() {
		ctx = suite.NewIntegrationTestContext()
		obj = &corev1.Node{
			ObjectMeta: metav1.ObjectMeta{
				Name: "dummy-node",
			},
		}
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
		intgFakeVMProvider.Reset()
	})

	Context("Reconcile", func() {
		var isCalled int32

		BeforeEach(func() {
			intgFakeVMProvider.Lock()
			intgFakeVMProvider.ComputeCPUMinFrequencyFn = func(ctx context.Context) error {
				atomic.AddInt32(&isCalled, 1)
				return nil
			}
			intgFakeVMProvider.Unlock()

			Expect(ctx.Client.Create(ctx, obj)).To(Succeed())
		})

		AfterEach(func() {
			err := ctx.Client.Delete(ctx, obj)
			Expect(err == nil || apierrors.IsNotFound(err)).To(BeTrue())
		})

		It("Verify that provider is called to update CPU frequency", func() {
			Eventually(func() int32 {
				return atomic.LoadInt32(&isCalled)
			}).Should(Equal(int32(1)))
		})
	})

	// The minimum CPU frequency is a process-local value that the VM class
	// conversion webhook reads in every pod, so the controller must run in a
	// pod that does not hold the leader lease.
	Context("In a manager that is not the leader", func() {
		const leaderElectionID = "vmop-infra-node-test-lock"

		var (
			lease    *coordinationv1.Lease
			cancel   context.CancelFunc
			isCalled int32
		)

		BeforeEach(func() {
			isCalled = 0

			// Pre-create the lease held by another identity, so the manager
			// below never becomes the leader.
			lease = &coordinationv1.Lease{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "default",
					Name:      leaderElectionID,
				},
				Spec: coordinationv1.LeaseSpec{
					HolderIdentity:       ptr.To("some-other-pod"),
					LeaseDurationSeconds: ptr.To(int32(3600)),
					RenewTime:            &metav1.MicroTime{Time: time.Now()},
				},
			}
			Expect(ctx.Client.Create(ctx, lease)).To(Succeed())

			provider := providerfake.NewVMProvider()
			provider.ComputeCPUMinFrequencyFn = func(context.Context) error {
				atomic.AddInt32(&isCalled, 1)
				return nil
			}

			mgr, err := pkgmgr.New(ctx, pkgmgr.Options{
				KubeConfig:            suite.GetEnvTestConfig(),
				MetricsAddr:           "0",
				Scheme:                runtime.NewScheme(),
				LeaderElectionEnabled: true,
				LeaderElectionID:      leaderElectionID,
				PodNamespace:          "default",
				InitializeProviders: func(
					c *pkgctx.ControllerManagerContext,
					_ ctrlmgr.Manager) error {

					c.VMProvider = provider
					return nil
				},
				AddToManager: node.AddToManager,
			})
			Expect(err).ToNot(HaveOccurred())

			var mgrCtx context.Context
			mgrCtx, cancel = context.WithCancel(ctx)
			go func() {
				defer GinkgoRecover()
				Expect(mgr.Start(mgrCtx)).To(Succeed())
			}()

			Expect(ctx.Client.Create(ctx, obj)).To(Succeed())
		})

		AfterEach(func() {
			cancel()
			Expect(ctx.Client.Delete(ctx, lease)).To(Succeed())
			err := ctx.Client.Delete(ctx, obj)
			Expect(err == nil || apierrors.IsNotFound(err)).To(BeTrue())
		})

		It("Should still compute the CPU frequency", func() {
			Eventually(func() int32 {
				return atomic.LoadInt32(&isCalled)
			}).Should(BeNumerically(">=", 1))
		})
	})
}
