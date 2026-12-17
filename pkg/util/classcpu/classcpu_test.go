// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package classcpu_test

import (
	"context"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/classcpu"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/cource"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe(
	"MinHostMHz",
	Label(testlabels.API),
	func() {
		target := func(name string, mhz int64) *vimv1.ConfigTarget {
			t := &vimv1.ConfigTarget{}
			t.Name = name
			t.Status.MinHostCPUMHz = mhz
			return t
		}

		ctxWithClassless := func(enabled bool) context.Context {
			return pkgcfg.UpdateContext(pkgcfg.NewContext(), func(config *pkgcfg.Config) {
				config.Features.VMServiceClasslessVM = enabled
			})
		}

		When("the classless VM capability is disabled", func() {
			It("returns what the provider cached", func() {
				Expect(classcpu.MinHostMHz(
					ctxWithClassless(false), nil, func() uint64 { return 2400 })).To(BeEquivalentTo(2400))
			})

			It("returns zero until the provider cached one", func() {
				Expect(classcpu.MinHostMHz(
					ctxWithClassless(false), nil, func() uint64 { return 0 })).To(BeZero())
			})

			It("returns zero without a provider", func() {
				Expect(classcpu.MinHostMHz(ctxWithClassless(false), nil, nil)).To(BeZero())
			})

			It("does not read the ConfigTargets", func() {
				c := builder.NewFakeClient(target("domain-c1", 1000))
				Expect(classcpu.MinHostMHz(ctxWithClassless(false), c, nil)).To(BeZero())
			})
		})

		When("the classless VM capability is enabled", func() {
			It("returns the lowest non-zero frequency of the ConfigTargets", func() {
				c := builder.NewFakeClient(
					target("domain-c1", 0),
					target("domain-c2", 3000),
					target("domain-c3", 2000))
				Expect(classcpu.MinHostMHz(
					ctxWithClassless(true), c, func() uint64 { return 1 })).To(BeEquivalentTo(2000))
			})

			It("returns zero if no ConfigTarget has a frequency", func() {
				c := builder.NewFakeClient(target("domain-c1", 0))
				Expect(classcpu.MinHostMHz(ctxWithClassless(true), c, nil)).To(BeZero())
			})

			It("returns zero without a client", func() {
				Expect(classcpu.MinHostMHz(ctxWithClassless(true), nil, nil)).To(BeZero())
			})

			It("returns zero if the ConfigTargets cannot be listed", func() {
				c := builder.NewFakeClientWithInterceptors(interceptor.Funcs{
					List: func(
						context.Context,
						client.WithWatch,
						client.ObjectList,
						...client.ListOption) error {

						return errors.New("boom")
					},
				})
				Expect(classcpu.MinHostMHz(ctxWithClassless(true), c, nil)).To(BeZero())
			})
		})
	})

var _ = Describe(
	"NotifyFrequency",
	Label(testlabels.API),
	func() {
		It("does nothing without channels in the context", func() {
			Expect(func() { classcpu.NotifyFrequency(context.Background()) }).ToNot(Panic())
		})

		It("sends one signal", func() {
			ctx := cource.NewContext()
			classcpu.NotifyFrequency(ctx)
			Expect(cource.FromContextWithBuffer(ctx, classcpu.FrequencyChannelKey, 1)).To(HaveLen(1))
		})

		It("never blocks if nothing reads the channel", func() {
			ctx := cource.NewContext()
			done := make(chan struct{})
			go func() {
				defer GinkgoRecover()
				defer close(done)
				for range 10 {
					classcpu.NotifyFrequency(ctx)
				}
			}()
			Eventually(done).Should(BeClosed())

			// The signals that did not fit are dropped.
			Expect(cource.FromContextWithBuffer(ctx, classcpu.FrequencyChannelKey, 1)).To(HaveLen(1))
		})
	})
