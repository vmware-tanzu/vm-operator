// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package node_test

import (
	"context"
	"errors"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/event"

	"github.com/vmware-tanzu/vm-operator/controllers/infra/node"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	providerfake "github.com/vmware-tanzu/vm-operator/pkg/providers/fake"
	"github.com/vmware-tanzu/vm-operator/pkg/util/classcpu"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/cource"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func unitTests() {
	Describe(
		"Enabled",
		Label(testlabels.Controller, testlabels.API),
		func() {
			It("runs when the classless VM capability is disabled", func() {
				ctx := pkgcfg.UpdateContext(pkgcfg.NewContext(), func(config *pkgcfg.Config) {
					config.Features.VMServiceClasslessVM = false
				})
				Expect(node.Enabled(ctx)).To(BeTrue())
			})

			It("does not run when the classless VM capability is enabled", func() {
				ctx := pkgcfg.UpdateContext(pkgcfg.NewContext(), func(config *pkgcfg.Config) {
					config.Features.VMServiceClasslessVM = true
				})
				Expect(node.Enabled(ctx)).To(BeFalse())
			})
		})

	Describe(
		"Reconcile signals the class controller",
		Label(testlabels.Controller, testlabels.API),
		unitTestsSignal,
	)
}

func unitTestsSignal() {
	var (
		ctx      context.Context
		provider *providerfake.VMProvider
		cached   atomic.Uint64
		computed atomic.Uint64
		computeE error
		r        *node.Reconciler
		signals  chan event.GenericEvent
	)

	reconcile := func() error {
		_, err := r.Reconcile(ctx, ctrl.Request{})
		return err
	}

	BeforeEach(func() {
		ctx = cource.WithContext(pkgcfg.NewContext())
		cached.Store(0)
		computed.Store(0)
		computeE = nil

		provider = providerfake.NewVMProvider()
		provider.ComputeCPUMinFrequencyFn = func(context.Context) error {
			// Like the VM provider, which caches a partial result too.
			cached.Store(computed.Load())
			return computeE
		}
		provider.CPUMinFrequencyMHzFn = cached.Load

		r = node.NewReconciler(ctx, builder.NewFakeClient(), suite.GetLogger(), nil, provider)
		signals = cource.FromContextWithBuffer(ctx, classcpu.FrequencyChannelKey, 1)
	})

	It("signals when the frequency becomes known", func() {
		computed.Store(2400)
		Expect(reconcile()).To(Succeed())
		Expect(signals).To(HaveLen(1))
	})

	It("signals when the frequency changes", func() {
		computed.Store(2400)
		Expect(reconcile()).To(Succeed())
		<-signals

		computed.Store(2000)
		Expect(reconcile()).To(Succeed())
		Expect(signals).To(HaveLen(1))
	})

	It("does not signal while the frequency is not known", func() {
		Expect(reconcile()).To(Succeed())
		Expect(signals).To(BeEmpty())
	})

	It("does not signal when the frequency did not change", func() {
		computed.Store(2400)
		Expect(reconcile()).To(Succeed())
		<-signals

		Expect(reconcile()).To(Succeed())
		Expect(signals).To(BeEmpty())
	})

	It("signals a partial result and still returns the error", func() {
		computed.Store(2400)
		computeE = errors.New("one cluster failed")

		Expect(reconcile()).To(MatchError("one cluster failed"))
		Expect(signals).To(HaveLen(1))
	})

	It("never blocks if no class controller reads the signal", func() {
		done := make(chan struct{})
		go func() {
			defer GinkgoRecover()
			defer close(done)
			for i := uint64(1); i <= 5; i++ {
				computed.Store(1000 + i)
				Expect(reconcile()).To(Succeed())
			}
		}()
		Eventually(done).Should(BeClosed())
		Expect(signals).To(HaveLen(1))
	})

	It("does nothing without channels in its context", func() {
		r = node.NewReconciler(
			pkgcfg.NewContext(), builder.NewFakeClient(), suite.GetLogger(), nil, provider)
		computed.Store(2400)
		Expect(reconcile()).To(Succeed())
	})
}
