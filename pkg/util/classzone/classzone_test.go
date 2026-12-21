// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package classzone_test

import (
	"context"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	vimv1 "github.com/vmware-tanzu/vm-operator/external/vim/api/v1alpha1"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/classzone"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe(
	"Backfill stamp",
	Label(testlabels.API),
	func() {
		It("is only backfilled with the current version", func() {
			Expect(classzone.IsBackfilled(nil)).To(BeFalse())
			Expect(classzone.IsBackfilled(map[string]string{
				pkgconst.ClassZoneBackfillVersionAnnotationKey: "0",
			})).To(BeFalse())
			Expect(classzone.IsBackfilled(map[string]string{
				pkgconst.ClassZoneBackfillVersionAnnotationKey: pkgconst.ClassZoneBackfillVersion,
			})).To(BeTrue())
		})

		It("sets and removes the stamp, reporting changes", func() {
			meta := &metav1.ObjectMeta{}
			Expect(classzone.SetBackfilled(meta, false)).To(BeFalse())
			Expect(classzone.SetBackfilled(meta, true)).To(BeTrue())
			Expect(classzone.IsBackfilled(meta.Annotations)).To(BeTrue())
			Expect(classzone.SetBackfilled(meta, true)).To(BeFalse())
			Expect(classzone.SetBackfilled(meta, false)).To(BeTrue())
			Expect(meta.Annotations).ToNot(HaveKey(pkgconst.ClassZoneBackfillVersionAnnotationKey))
		})

		It("replaces an old version", func() {
			meta := &metav1.ObjectMeta{Annotations: map[string]string{
				pkgconst.ClassZoneBackfillVersionAnnotationKey: "0",
			}}
			Expect(classzone.SetBackfilled(meta, true)).To(BeTrue())
			Expect(classzone.IsBackfilled(meta.Annotations)).To(BeTrue())
		})

		It("removes an old version", func() {
			meta := &metav1.ObjectMeta{Annotations: map[string]string{
				pkgconst.ClassZoneBackfillVersionAnnotationKey: "0",
			}}
			Expect(classzone.SetBackfilled(meta, false)).To(BeTrue())
			Expect(meta.Annotations).ToNot(HaveKey(pkgconst.ClassZoneBackfillVersionAnnotationKey))
		})
	})

var _ = Describe(
	"DataAvailable",
	Label(testlabels.API),
	func() {
		target := func(generation int64) *vimv1.ConfigTarget {
			t := &vimv1.ConfigTarget{}
			t.Name = "domain-c1"
			t.Generation = generation
			t.Status.ObservedGeneration = 1
			return t
		}
		configOptions := func() client.Object {
			o := &vimv1.VirtualMachineConfigOptions{}
			o.Name = "vmx-21"
			return o
		}
		guestOptions := func() client.Object {
			o := &vimv1.VirtualMachineGuestOptions{}
			o.Name = "vmx-21"
			return o
		}

		classlessCtx := func(classless bool) context.Context {
			return pkgcfg.UpdateContext(
				pkgcfg.NewContextWithDefaultConfig(),
				func(config *pkgcfg.Config) {
					config.Features.VMServiceClasslessVM = classless
				})
		}

		DescribeTable("reads the zone objects with the classless capability",
			func(objs []client.Object, expected bool) {
				ok, err := classzone.DataAvailable(
					classlessCtx(true), builder.NewFakeClient(objs...), nil)
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(Equal(expected))
			},
			Entry("nothing exists", nil, false),
			Entry("all exist and the target is observed",
				[]client.Object{target(1), configOptions(), guestOptions()}, true),
			Entry("the target is not observed at its generation",
				[]client.Object{target(2), configOptions(), guestOptions()}, false),
			Entry("no config options",
				[]client.Object{target(1), guestOptions()}, false),
			Entry("no guest options",
				[]client.Object{target(1), configOptions()}, false),
			Entry("no target",
				[]client.Object{configOptions(), guestOptions()}, false),
		)

		It("ignores the provider frequency with the classless capability", func() {
			ok, err := classzone.DataAvailable(
				classlessCtx(true), builder.NewFakeClient(), func() uint64 { return 2000 })
			Expect(err).ToNot(HaveOccurred())
			Expect(ok).To(BeFalse())
		})

		DescribeTable("reads the provider frequency without the classless capability",
			func(providerMHz func() uint64, expected bool) {
				// The zone objects are present but are not what decides.
				objs := []client.Object{target(1), configOptions(), guestOptions()}
				ok, err := classzone.DataAvailable(
					classlessCtx(false), builder.NewFakeClient(objs...), providerMHz)
				Expect(err).ToNot(HaveOccurred())
				Expect(ok).To(Equal(expected))
			},
			Entry("there is no provider", nil, false),
			Entry("the frequency is not known yet", func() uint64 { return 0 }, false),
			Entry("the frequency is known", func() uint64 { return 2400 }, true),
		)

		It("does not read the zone objects without the classless capability", func() {
			c := builder.NewFakeClientWithInterceptors(interceptor.Funcs{
				List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
					return errors.New("boom")
				},
			})
			ok, err := classzone.DataAvailable(
				classlessCtx(false), c, func() uint64 { return 2400 })
			Expect(err).ToNot(HaveOccurred())
			Expect(ok).To(BeTrue())
		})

		It("returns a list error", func() {
			c := builder.NewFakeClientWithInterceptors(interceptor.Funcs{
				List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
					return errors.New("boom")
				},
			})
			_, err := classzone.DataAvailable(classlessCtx(true), c, nil)
			Expect(err).To(MatchError("boom"))
		})
	})
