// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package spq_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/workqueue"
	"sigs.k8s.io/controller-runtime/pkg/event"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/cource"
	spqutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/spq"
)

var _ = Describe("FromContext", func() {
	Specify("two calls should return the same object", func() {
		ctx := cource.NewContext()
		obj1 := spqutil.FromContext(ctx)
		obj2 := spqutil.FromContext(ctx)
		Expect(obj1).To(Equal(obj2))
	})
})

var _ = Describe("NewSyncEvent", func() {
	DescribeTable("the event's object",
		func(kind string) {
			e := spqutil.NewSyncEvent("my-namespace", kind, "my-name")
			Expect(e.Object).ToNot(BeNil())
			Expect(e.Object.GetNamespace()).To(Equal("my-namespace"))
			Expect(e.Object.GetName()).To(Equal("my-name"))
			gvk := e.Object.GetObjectKind().GroupVersionKind()
			Expect(gvk.Group).To(Equal("storage.k8s.io"))
			Expect(gvk.Version).To(Equal("v1"))
			Expect(gvk.Kind).To(Equal(kind))
		},
		Entry("StorageClass", spqutil.StorageClassKind),
		Entry("VolumeAttributesClass", spqutil.VolumeAttributesClassKind),
	)
})

var _ = Describe("SyncEventToRequests", func() {
	DescribeTable("maps an event to a request that carries the event's kind",
		func(kind string) {
			e := spqutil.NewSyncEvent("my-namespace", kind, "my-class")
			Expect(spqutil.SyncEventToRequests(context.Background(), e.Object)).
				To(Equal([]spqutil.SyncRequest{
					{
						Namespace: "my-namespace",
						Kind:      kind,
						Name:      "my-class",
					},
				}))
		},
		Entry("for a StorageClass", spqutil.StorageClassKind),
		Entry("for a VolumeAttributesClass", spqutil.VolumeAttributesClassKind),
	)

	Specify("a StorageClass and a VolumeAttributesClass with the same name are different requests", func() {
		sc := spqutil.SyncEventToRequests(
			context.Background(),
			spqutil.NewSyncEvent("my-namespace", spqutil.StorageClassKind, "gold").Object)
		vac := spqutil.SyncEventToRequests(
			context.Background(),
			spqutil.NewSyncEvent("my-namespace", spqutil.VolumeAttributesClassKind, "gold").Object)
		Expect(sc).To(HaveLen(1))
		Expect(vac).To(HaveLen(1))
		Expect(sc[0]).ToNot(Equal(vac[0]))
	})

	Specify("an event without a kind is treated as an event for a StorageClass", func() {
		obj := &metav1.PartialObjectMetadata{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: "my-namespace",
				Name:      "my-class",
			},
		}
		Expect(spqutil.SyncEventToRequests(context.Background(), obj)).
			To(Equal([]spqutil.SyncRequest{
				{
					Namespace: "my-namespace",
					Kind:      spqutil.StorageClassKind,
					Name:      "my-class",
				},
			}))
	})

	Specify("a nil object results in no requests", func() {
		Expect(spqutil.SyncEventToRequests(context.Background(), nil)).To(BeEmpty())
	})
})

var _ = Describe("VirtualMachineVACChangedHandler", func() {
	const (
		namespace = "my-namespace"
		scName    = "my-sc"
	)

	var (
		ctx   context.Context
		queue workqueue.TypedRateLimitingInterface[spqutil.SyncRequest]
	)

	newVM := func(sc, vac string) *vmopv1.VirtualMachine {
		return &vmopv1.VirtualMachine{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: namespace,
				Name:      "my-vm",
			},
			Spec: vmopv1.VirtualMachineSpec{
				StorageClass:              sc,
				VolumeAttributesClassName: vac,
			},
		}
	}

	requestFor := func(kind, name string) spqutil.SyncRequest {
		return spqutil.SyncRequest{
			Namespace: namespace,
			Kind:      kind,
			Name:      name,
		}
	}

	drain := func() []spqutil.SyncRequest {
		var requests []spqutil.SyncRequest
		for queue.Len() > 0 {
			item, _ := queue.Get()
			requests = append(requests, item)
			queue.Done(item)
		}
		return requests
	}

	update := func(oldVM, newVM *vmopv1.VirtualMachine) []spqutil.SyncRequest {
		spqutil.VirtualMachineVACChangedHandler().Update(
			ctx,
			event.TypedUpdateEvent[*vmopv1.VirtualMachine]{
				ObjectOld: oldVM,
				ObjectNew: newVM,
			},
			queue)
		return drain()
	}

	BeforeEach(func() {
		ctx = context.Background()
		queue = workqueue.NewTypedRateLimitingQueue(
			workqueue.DefaultTypedControllerRateLimiter[spqutil.SyncRequest]())
	})

	AfterEach(func() {
		queue.ShutDown()
	})

	When("the VolumeAttributesClass does not change", func() {
		It("does not enqueue anything without a VolumeAttributesClass", func() {
			Expect(update(newVM(scName, ""), newVM(scName, ""))).To(BeEmpty())
		})
		It("does not enqueue anything with a VolumeAttributesClass", func() {
			Expect(update(newVM(scName, "vac1"), newVM(scName, "vac1"))).To(BeEmpty())
		})
	})

	When("the VM gets a VolumeAttributesClass", func() {
		It("enqueues the StorageClass and the new VolumeAttributesClass", func() {
			Expect(update(newVM(scName, ""), newVM(scName, "vac1"))).To(ConsistOf(
				requestFor(spqutil.StorageClassKind, scName),
				requestFor(spqutil.VolumeAttributesClassKind, "vac1"),
			))
		})
	})

	When("the VM moves to another VolumeAttributesClass", func() {
		It("enqueues the StorageClass and both VolumeAttributesClasses", func() {
			Expect(update(newVM(scName, "vac1"), newVM(scName, "vac2"))).To(ConsistOf(
				requestFor(spqutil.StorageClassKind, scName),
				requestFor(spqutil.VolumeAttributesClassKind, "vac1"),
				requestFor(spqutil.VolumeAttributesClassKind, "vac2"),
			))
		})
	})

	When("the VM loses its VolumeAttributesClass", func() {
		It("enqueues the StorageClass and the old VolumeAttributesClass", func() {
			Expect(update(newVM(scName, "vac1"), newVM(scName, ""))).To(ConsistOf(
				requestFor(spqutil.StorageClassKind, scName),
				requestFor(spqutil.VolumeAttributesClassKind, "vac1"),
			))
		})
	})

	When("the VM has no StorageClass", func() {
		It("only enqueues the VolumeAttributesClasses", func() {
			Expect(update(newVM("", "vac1"), newVM("", "vac2"))).To(ConsistOf(
				requestFor(spqutil.VolumeAttributesClassKind, "vac1"),
				requestFor(spqutil.VolumeAttributesClassKind, "vac2"),
			))
		})
	})

	When("a StorageClass and a VolumeAttributesClass have the same name", func() {
		It("enqueues both as separate requests", func() {
			Expect(update(newVM("gold", ""), newVM("gold", "gold"))).To(ConsistOf(
				requestFor(spqutil.StorageClassKind, "gold"),
				requestFor(spqutil.VolumeAttributesClassKind, "gold"),
			))
		})
	})

	When("an update event has a nil object", func() {
		It("does not enqueue anything", func() {
			Expect(update(nil, newVM(scName, "vac1"))).To(BeEmpty())
			Expect(update(newVM(scName, "vac1"), nil)).To(BeEmpty())
		})
	})

	When("the event is not an update", func() {
		It("does not enqueue anything", func() {
			h := spqutil.VirtualMachineVACChangedHandler()
			vm := newVM(scName, "vac1")

			h.Create(ctx, event.TypedCreateEvent[*vmopv1.VirtualMachine]{Object: vm}, queue)
			h.Delete(ctx, event.TypedDeleteEvent[*vmopv1.VirtualMachine]{Object: vm}, queue)
			h.Generic(ctx, event.TypedGenericEvent[*vmopv1.VirtualMachine]{Object: vm}, queue)

			Expect(drain()).To(BeEmpty())
		})
	})
})
