// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package environmentbrowser_test

import (
	"errors"
	"sync"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/environmentbrowser"
)

var _ = Describe("VersionedCache", Label(testlabels.API), func() {
	var (
		cache environmentbrowser.VersionedCache[int]
		calls atomic.Int32
	)

	// counting returns a query that reports how many times it has run.
	counting := func() func() (int, error) {
		return func() (int, error) { return int(calls.Add(1)), nil }
	}

	BeforeEach(func() {
		cache = environmentbrowser.VersionedCache[int]{}
		calls.Store(0)
	})

	It("queries once and then serves the same revision from the cache", func() {
		for range 3 {
			v, err := cache.Get("a", "r1", counting())
			Expect(err).ToNot(HaveOccurred())
			Expect(v).To(Equal(1))
		}
		Expect(calls.Load()).To(Equal(int32(1)))
	})

	It("queries again when the revision differs", func() {
		_, _ = cache.Get("a", "r1", counting())
		v, err := cache.Get("a", "r2", counting())
		Expect(err).ToNot(HaveOccurred())
		Expect(v).To(Equal(2))
	})

	It("treats revisions as opaque, so returning to an earlier revision is a miss", func() {
		_, _ = cache.Get("a", "r1", counting())
		_, _ = cache.Get("a", "r2", counting())
		v, err := cache.Get("a", "r1", counting())
		Expect(err).ToNot(HaveOccurred())
		Expect(v).To(Equal(3))
		Expect(calls.Load()).To(Equal(int32(3)))
	})

	It("keeps keys independent", func() {
		_, _ = cache.Get("a", "r1", counting())
		_, _ = cache.Get("b", "r1", counting())
		_, _ = cache.Get("a", "r1", counting())
		_, _ = cache.Get("b", "r1", counting())
		Expect(calls.Load()).To(Equal(int32(2)))
	})

	It("never caches an empty revision and drops the previous entry", func() {
		_, _ = cache.Get("a", "r1", counting())
		_, _ = cache.Get("a", "", counting())
		_, _ = cache.Get("a", "", counting())
		Expect(calls.Load()).To(Equal(int32(3)))

		// The entry for r1 was invalidated, not resurrected.
		_, _ = cache.Get("a", "r1", counting())
		Expect(calls.Load()).To(Equal(int32(4)))
	})

	It("does not cache errors and invalidates the previous entry", func() {
		_, _ = cache.Get("a", "r1", counting())

		_, err := cache.Get("a", "r2", func() (int, error) {
			calls.Add(1)
			return 0, errors.New("boom")
		})
		Expect(err).To(MatchError("boom"))

		// A failure must not leave the old r1 result servable.
		v, err := cache.Get("a", "r1", counting())
		Expect(err).ToNot(HaveOccurred())
		Expect(v).To(Equal(3))
	})

	It("evicts on Delete", func() {
		_, _ = cache.Get("a", "r1", counting())
		cache.Delete("a")
		cache.Delete("missing")
		v, err := cache.Get("a", "r1", counting())
		Expect(err).ToNot(HaveOccurred())
		Expect(v).To(Equal(2))
	})

	It("does not resurrect a result whose query was in flight during Delete", func() {
		started, release := make(chan struct{}), make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer GinkgoRecover()
			defer close(done)
			_, err := cache.Get("a", "r1", func() (int, error) {
				calls.Add(1)
				close(started)
				<-release
				return 42, nil
			})
			Expect(err).ToNot(HaveOccurred())
		}()

		<-started
		cache.Delete("a")
		close(release)
		<-done

		v, err := cache.Get("a", "r1", counting())
		Expect(err).ToNot(HaveOccurred())
		Expect(v).To(Equal(2))
	})

	It("does not let a slow query for one key block another key", func() {
		started, release := make(chan struct{}), make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer GinkgoRecover()
			defer wg.Done()
			_, _ = cache.Get("slow", "r1", func() (int, error) {
				close(started)
				<-release
				return 1, nil
			})
		}()
		<-started

		finished := make(chan struct{})
		go func() {
			defer GinkgoRecover()
			defer close(finished)
			v, err := cache.Get("fast", "r1", func() (int, error) { return 7, nil })
			Expect(err).ToNot(HaveOccurred())
			Expect(v).To(Equal(7))
			cache.Delete("other")
		}()
		Eventually(finished).Should(BeClosed())

		close(release)
		wg.Wait()
	})

	It("serializes concurrent queries for one key so the second reuses the first", func() {
		started, release := make(chan struct{}), make(chan struct{})
		results := make(chan int, 2)
		query := func() int {
			n := int(calls.Add(1))
			if n == 1 {
				close(started)
				<-release
			}
			return n
		}
		get := func() {
			defer GinkgoRecover()
			v, err := cache.Get("a", "r1", func() (int, error) {
				return query(), nil
			})
			Expect(err).ToNot(HaveOccurred())
			results <- v
		}

		// The first caller holds the key's lock while its query runs, so the
		// second can only proceed after the result is cached.
		go get()
		<-started
		go get()
		close(release)

		Eventually(results).Should(HaveLen(2))
		Expect(<-results).To(Equal(1))
		Expect(<-results).To(Equal(1))
		Expect(calls.Load()).To(Equal(int32(1)))
	})
})
