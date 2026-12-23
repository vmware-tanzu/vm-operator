// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package lifecycle_test

import (
	"context"
	"errors"
	"slices"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	lifecyclev1 "github.com/vmware-tanzu/vm-operator/external/lifecycle/api/v1alpha1"

	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/lifecycle"
	"github.com/vmware-tanzu/vm-operator/pkg/record"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("PublishStages", Label(testlabels.Controller), func() {
	var (
		objs     []ctrlclient.Object
		funcs    interceptor.Funcs
		cnt      *counts
		c        ctrlclient.Client
		ctx      context.Context
		recorder record.Recorder
		events   chan string
	)

	getStages := func() *lifecyclev1.LifecycleStages {
		var s lifecyclev1.LifecycleStages
		ExpectWithOffset(1, c.Get(
			context.Background(),
			ctrlclient.ObjectKey{Name: lifecycle.StagesName},
			&s)).To(Succeed())
		return &s
	}

	BeforeEach(func() {
		objs = nil
		funcs = interceptor.Funcs{}
		cnt = &counts{}
		ctx = ctxOn()
		recorder, events = builder.NewFakeRecorder()
	})

	JustBeforeEach(func() {
		c = builder.NewFakeClientWithInterceptors(countingFuncs(cnt, funcs), objs...)
		cnt.create.Store(0)
		cnt.patch.Store(0)
		cnt.get.Store(0)
	})

	It("makes no API call when the capability is off", func() {
		Expect(lifecycle.PublishStages(ctxOff(), c, recorder)).To(Succeed())
		Expect(cnt.get.Load()).To(BeZero())
		Expect(cnt.create.Load()).To(BeZero())
		Expect(cnt.patch.Load()).To(BeZero())
	})

	It("creates the instance with the four blocking, reentrant stages", func() {
		Expect(lifecycle.PublishStages(ctx, c, recorder)).To(Succeed())

		s := getStages()
		Expect(s.Spec.Target).To(Equal(lifecyclev1.LifecycleStagesTarget{
			Group: "vmoperator.vmware.com",
			Kind:  "VirtualMachine",
		}))
		Expect(s.Spec.Stages).To(HaveLen(4))

		names := []string{}
		for _, st := range s.Spec.Stages {
			names = append(names, st.Name)
			Expect(st.Type).To(Equal(lifecyclev1.LifecycleStageTypeReentrant))
			Expect(st.Blocking).To(BeTrue())
			Expect(st.ConditionName).To(Equal("LifecycleHookReady"))
		}
		Expect(names).To(ConsistOf(
			"Create", "PowerStateChange", "Delete", "ResourceDelete"))
		Expect(events).ToNot(Receive())
	})

	When("the instance already exists", func() {
		var (
			published []lifecyclev1.LifecycleStageDefinition
			unknown   lifecyclev1.LifecycleStageDefinition
			existing  *lifecyclev1.LifecycleStages
		)

		BeforeEach(func() {
			// Start from what VM Operator publishes on an empty cluster.
			c = builder.NewFakeClient()
			Expect(lifecycle.PublishStages(ctx, c, recorder)).To(Succeed())
			published = getStages().Spec.Stages
			Expect(published).To(HaveLen(4))

			unknown = lifecyclev1.LifecycleStageDefinition{
				Name:          "AddedByNewerVersion",
				Description:   "A stage this version does not know.",
				Type:          lifecyclev1.LifecycleStageTypeSingle,
				ConditionName: "SomeOtherCondition",
			}

			existing = &lifecyclev1.LifecycleStages{
				ObjectMeta: metav1.ObjectMeta{Name: lifecycle.StagesName},
				Spec: lifecyclev1.LifecycleStagesSpec{
					Target: lifecyclev1.LifecycleStagesTarget{
						Group: "vmoperator.vmware.com",
						Kind:  "VirtualMachine",
					},
					Stages: slices.Clone(published),
				},
			}
			objs = append(objs, existing)
		})

		When("it has a stage VM Operator does not know", func() {
			BeforeEach(func() {
				existing.Spec.Stages = append(
					[]lifecyclev1.LifecycleStageDefinition{unknown},
					published...)
			})

			It("keeps the stage and writes nothing", func() {
				Expect(lifecycle.PublishStages(ctx, c, recorder)).To(Succeed())
				Expect(getStages().Spec.Stages).To(Equal(existing.Spec.Stages))
				Expect(cnt.create.Load()).To(BeZero())
				Expect(cnt.patch.Load()).To(BeZero())
				Expect(events).ToNot(Receive())
			})
		})

		When("one of VM Operator's stages is missing", func() {
			BeforeEach(func() {
				existing.Spec.Stages = append(
					slices.Clone(published[1:]), unknown)
			})

			It("adds it and keeps the others", func() {
				Expect(lifecycle.PublishStages(ctx, c, recorder)).To(Succeed())
				Expect(getStages().Spec.Stages).To(ConsistOf(
					published[0], published[1], published[2], published[3],
					unknown))
				Expect(cnt.patch.Load()).To(Equal(int32(1)))
			})
		})

		When("only a description differs", func() {
			BeforeEach(func() {
				existing.Spec.Stages[2].Description = "Edited."
				existing.Spec.Stages = append(existing.Spec.Stages, unknown)
			})

			It("updates it and keeps the others", func() {
				Expect(lifecycle.PublishStages(ctx, c, recorder)).To(Succeed())
				Expect(getStages().Spec.Stages).To(Equal(
					append(slices.Clone(published), unknown)))
				Expect(cnt.patch.Load()).To(Equal(int32(1)))
				Expect(events).ToNot(Receive())
			})
		})

		DescribeTable("when it differs in any other way",
			func(edit func(*lifecyclev1.LifecycleStagesSpec), mismatch string) {
				edit(&existing.Spec)
				c = builder.NewFakeClientWithInterceptors(
					countingFuncs(cnt, funcs), existing)

				Expect(lifecycle.PublishStages(ctx, c, recorder)).To(Succeed())

				Expect(getStages().Spec).To(Equal(existing.Spec))
				Expect(cnt.patch.Load()).To(BeZero())
				Expect(events).To(Receive(And(
					HavePrefix("Warning DeclarationMismatch "),
					HaveSuffix(": "+mismatch))))
				Expect(events).ToNot(Receive())
			},
			Entry("type", func(s *lifecyclev1.LifecycleStagesSpec) {
				s.Stages[0].Type = lifecyclev1.LifecycleStageTypeSingle
			}, "stage Create"),
			Entry("blocking", func(s *lifecyclev1.LifecycleStagesSpec) {
				s.Stages[2].Blocking = false
			}, "stage Delete"),
			Entry("condition name", func(s *lifecyclev1.LifecycleStagesSpec) {
				s.Stages[2].ConditionName = "Edited"
			}, "stage Delete"),
			Entry("event name", func(s *lifecyclev1.LifecycleStagesSpec) {
				s.Stages[2].EventName = "Edited"
			}, "stage Delete"),
			Entry("target", func(s *lifecyclev1.LifecycleStagesSpec) {
				s.Target.Kind = "Other"
			}, "spec.target"),
			Entry("two stages", func(s *lifecyclev1.LifecycleStagesSpec) {
				s.Stages[0].Blocking = false
				s.Stages[2].Blocking = false
			}, "stage Create, stage Delete"),
			Entry("a stage, with another one missing and a description edited",
				func(s *lifecyclev1.LifecycleStagesSpec) {
					s.Stages[1].Description = "Edited."
					s.Stages[2].Blocking = false
					s.Stages = s.Stages[:3]
				}, "stage Delete"),
		)

		When("another version adds a stage between the read and the write", func() {
			BeforeEach(func() {
				existing.Spec.Stages = slices.Clone(published[1:])

				var raced bool
				funcs.Patch = func(
					ctx context.Context,
					cl ctrlclient.WithWatch,
					obj ctrlclient.Object,
					patch ctrlclient.Patch,
					opts ...ctrlclient.PatchOption) error {

					if !raced {
						raced = true
						var other lifecyclev1.LifecycleStages
						Expect(cl.Get(
							ctx,
							ctrlclient.ObjectKeyFromObject(obj),
							&other)).To(Succeed())
						other.Spec.Stages = append(other.Spec.Stages, unknown)
						Expect(cl.Update(ctx, &other)).To(Succeed())
					}
					return cl.Patch(ctx, obj, patch, opts...)
				}
			})

			It("retries the conflict and keeps the added stage", func() {
				Expect(lifecycle.PublishStages(ctx, c, recorder)).To(Succeed())
				Expect(getStages().Spec.Stages).To(ConsistOf(
					published[0], published[1], published[2], published[3],
					unknown))
				Expect(cnt.patch.Load()).To(Equal(int32(2)))
			})
		})
	})

	It("does not write an unchanged instance", func() {
		Expect(lifecycle.PublishStages(ctx, c, recorder)).To(Succeed())
		cnt.create.Store(0)
		cnt.patch.Store(0)

		Expect(lifecycle.PublishStages(ctx, c, recorder)).To(Succeed())
		Expect(cnt.create.Load()).To(BeZero())
		Expect(cnt.patch.Load()).To(BeZero())
	})

	When("the API server keeps failing", func() {
		BeforeEach(func() {
			funcs.Get = func(
				_ context.Context,
				_ ctrlclient.WithWatch,
				_ ctrlclient.ObjectKey,
				_ ctrlclient.Object,
				_ ...ctrlclient.GetOption) error {

				return errors.New("boom")
			}
		})

		It("retries a bounded number of times, then returns the error", func() {
			err := lifecycle.PublishStages(ctx, c, recorder)
			Expect(err).To(MatchError(ContainSubstring("boom")))
			Expect(cnt.get.Load()).To(BeNumerically(">", 1))
			Expect(cnt.get.Load()).To(BeNumerically("<=", 10))
		})
	})

	When("a failure is transient", func() {
		BeforeEach(func() {
			var failed bool
			funcs.Get = func(
				ctx context.Context,
				cl ctrlclient.WithWatch,
				key ctrlclient.ObjectKey,
				obj ctrlclient.Object,
				opts ...ctrlclient.GetOption) error {

				if !failed {
					failed = true
					return errors.New("transient")
				}
				return cl.Get(ctx, key, obj, opts...)
			}
		})

		It("succeeds on retry", func() {
			Expect(lifecycle.PublishStages(ctx, c, recorder)).To(Succeed())
			Expect(getStages().Spec.Stages).To(HaveLen(4))
		})
	})
})
