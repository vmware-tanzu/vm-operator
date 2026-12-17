// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package apiready_test

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	fakediscovery "k8s.io/client-go/discovery/fake"
	clienttesting "k8s.io/client-go/testing"

	pkgapiready "github.com/vmware-tanzu/vm-operator/pkg/apiready"
)

var _ = Describe("MobilityAPIMissing", func() {
	var fakeDiscovery *fakediscovery.FakeDiscovery

	BeforeEach(func() {
		fakeDiscovery = &fakediscovery.FakeDiscovery{Fake: &clienttesting.Fake{}}
	})

	When("the group version is not served", func() {
		It("returns true", func() {
			missing, err := pkgapiready.MobilityAPIMissing(fakeDiscovery)
			Expect(err).ToNot(HaveOccurred())
			Expect(missing).To(BeTrue())
		})
	})

	When("the group version is served without the kind", func() {
		BeforeEach(func() {
			fakeDiscovery.Resources = []*metav1.APIResourceList{{
				GroupVersion: pkgapiready.MobilityGroupVersion(),
				APIResources: []metav1.APIResource{{Kind: "Other"}},
			}}
		})
		It("returns true", func() {
			missing, err := pkgapiready.MobilityAPIMissing(fakeDiscovery)
			Expect(err).ToNot(HaveOccurred())
			Expect(missing).To(BeTrue())
		})
	})

	When("the group version is served with the kind", func() {
		BeforeEach(func() {
			fakeDiscovery.Resources = []*metav1.APIResourceList{{
				GroupVersion: pkgapiready.MobilityGroupVersion(),
				APIResources: []metav1.APIResource{
					{Kind: "VirtualMachineInfraMigration"},
				},
			}}
		})
		It("returns false", func() {
			missing, err := pkgapiready.MobilityAPIMissing(fakeDiscovery)
			Expect(err).ToNot(HaveOccurred())
			Expect(missing).To(BeFalse())
		})
	})

	When("discovery fails", func() {
		BeforeEach(func() {
			fakeDiscovery.PrependReactor(
				"get", "resource",
				func(clienttesting.Action) (bool, runtime.Object, error) {
					return true, nil, errors.New("fake")
				})
		})
		It("returns an error and does not report the API as missing", func() {
			missing, err := pkgapiready.MobilityAPIMissing(fakeDiscovery)
			Expect(err).To(MatchError(ContainSubstring("fake")))
			Expect(missing).To(BeFalse())
		})
	})
})

// toggleDiscovery serves the mobility API only while served is true. It is safe
// to flip while a Watcher is polling it.
type toggleDiscovery struct {
	discovery.DiscoveryInterface
	served atomic.Bool
}

func (d *toggleDiscovery) ServerResourcesForGroupVersion(
	groupVersion string) (*metav1.APIResourceList, error) {

	if !d.served.Load() {
		return nil, apierrors.NewNotFound(schema.GroupResource{}, groupVersion)
	}
	return &metav1.APIResourceList{
		GroupVersion: groupVersion,
		APIResources: []metav1.APIResource{
			{Kind: "VirtualMachineInfraMigration"},
		},
	}, nil
}

var _ = Describe("Watcher", func() {
	var (
		disco      *toggleDiscovery
		restarts   atomic.Int32
		reason     atomic.Value
		restartErr atomic.Value
		watcher    *pkgapiready.Watcher
		cancel     context.CancelFunc
		done       chan struct{}
	)

	BeforeEach(func() {
		disco = &toggleDiscovery{}
		restarts.Store(0)
		reason = atomic.Value{}
		restartErr = atomic.Value{}
		watcher = &pkgapiready.Watcher{
			Discovery: disco,
			Interval:  10 * time.Millisecond,
			Restart: func(_ context.Context, r string) error {
				restarts.Add(1)
				reason.Store(r)
				if err, ok := restartErr.Load().(error); ok {
					return err
				}
				return nil
			},
		}
	})

	JustBeforeEach(func() {
		var ctx context.Context
		ctx, cancel = context.WithCancel(context.Background())
		done = make(chan struct{})
		go func() {
			defer close(done)
			_ = watcher.Start(ctx)
		}()
	})

	AfterEach(func() {
		cancel()
		Eventually(done).Should(BeClosed())
	})

	It("needs leader election", func() {
		Expect(watcher.NeedLeaderElection()).To(BeTrue())
	})

	When("the API stays missing", func() {
		It("does not restart", func() {
			Consistently(restarts.Load, "200ms", "10ms").Should(BeZero())
		})
	})

	When("the API appears", func() {
		It("restarts once and stops", func() {
			Consistently(restarts.Load, "100ms", "10ms").Should(BeZero())
			disco.served.Store(true)
			Eventually(done).Should(BeClosed())
			Expect(restarts.Load()).To(Equal(int32(1)))
			Expect(reason.Load()).To(ContainSubstring("is now served"))
		})
	})

	When("the restart fails", func() {
		BeforeEach(func() {
			disco.served.Store(true)
			restartErr.Store(errors.New("fake"))
		})
		It("tries again at the next interval", func() {
			Eventually(restarts.Load).Should(BeNumerically(">", 1))
		})
	})
})
