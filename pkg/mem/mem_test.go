// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mem_test

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/metrics"

	"github.com/vmware-tanzu/vm-operator/pkg/mem"
)

var _ = Describe("Start", func() {
	var (
		s      sinkr
		logger logr.Logger
	)
	BeforeEach(func() {
		s = sinkr{}
		logger = logr.New(&s)
	})
	JustBeforeEach(func() {
		mem.Start(logger, time.Millisecond*500, metrics.Registry.MustRegister)
	})
	It("Should log the memory at least twice", func() {
		Eventually(func(g Gomega) {
			g.Expect(atomic.LoadInt32(&s.infoCalls)).To(BeNumerically(">=", int32(2)))
			mf, err := metrics.Registry.Gather()
			g.Expect(err).ToNot(HaveOccurred())
			g.Expect(mf).To(HaveLen(26))
		}, time.Second*20).Should(Succeed())
	})
})

var _ = Describe("GetCgroupLimit", func() {
	var root string

	BeforeEach(func() {
		root = GinkgoT().TempDir()
	})

	write := func(rel, content string) {
		p := filepath.Join(root, rel)
		Expect(os.MkdirAll(filepath.Dir(p), 0o755)).To(Succeed())
		Expect(os.WriteFile(p, []byte(content), 0o600)).To(Succeed())
	}

	It("returns false when no file exists", func() {
		_, ok := mem.GetCgroupLimit(root)
		Expect(ok).To(BeFalse())
	})
	It("reads cgroup v2", func() {
		write("memory.max", "1887436800\n")
		n, ok := mem.GetCgroupLimit(root)
		Expect(ok).To(BeTrue())
		Expect(n).To(Equal(int64(1887436800)))
	})
	It("reads cgroup v1", func() {
		write("memory/memory.limit_in_bytes", "1887436800\n")
		n, ok := mem.GetCgroupLimit(root)
		Expect(ok).To(BeTrue())
		Expect(n).To(Equal(int64(1887436800)))
	})
	It("treats max as no limit", func() {
		write("memory.max", "max\n")
		_, ok := mem.GetCgroupLimit(root)
		Expect(ok).To(BeFalse())
	})
	It("treats the cgroup v1 unlimited value as no limit", func() {
		write("memory/memory.limit_in_bytes", "9223372036854771712\n")
		_, ok := mem.GetCgroupLimit(root)
		Expect(ok).To(BeFalse())
	})
	It("returns false for garbage", func() {
		write("memory.max", "abc")
		_, ok := mem.GetCgroupLimit(root)
		Expect(ok).To(BeFalse())
	})
})

var _ = Describe("SetLimit", func() {
	var (
		root string
		prev int64
	)

	BeforeEach(func() {
		root = GinkgoT().TempDir()
		prev = debug.SetMemoryLimit(-1)
		GinkgoT().Setenv("GOMEMLIMIT", "")
	})
	AfterEach(func() {
		debug.SetMemoryLimit(prev)
	})

	It("sets the limit to the ratio of the container limit", func() {
		Expect(os.WriteFile(filepath.Join(root, "memory.max"), []byte("1000000"), 0o600)).To(Succeed())
		Expect(mem.SetLimit(logr.Discard(), root, 0.85)).To(Equal(int64(850000)))
		Expect(debug.SetMemoryLimit(-1)).To(Equal(int64(850000)))
	})
	It("does nothing when there is no container limit", func() {
		Expect(mem.SetLimit(logr.Discard(), root, 0.85)).To(BeZero())
		Expect(debug.SetMemoryLimit(-1)).To(Equal(prev))
	})
	It("does nothing when GOMEMLIMIT is set", func() {
		GinkgoT().Setenv("GOMEMLIMIT", "100MiB")
		Expect(os.WriteFile(filepath.Join(root, "memory.max"), []byte("1000000"), 0o600)).To(Succeed())
		Expect(mem.SetLimit(logr.Discard(), root, 0.85)).To(BeZero())
		Expect(debug.SetMemoryLimit(-1)).To(Equal(prev))
	})
})

type sinkr struct {
	infoCalls int32
}

func (s sinkr) Init(info logr.RuntimeInfo) {
}

func (s sinkr) Enabled(level int) bool {
	return true
}

func (s *sinkr) Info(level int, msg string, keysAndValues ...any) {
	atomic.AddInt32(&s.infoCalls, 1)
}

func (s sinkr) Error(err error, msg string, keysAndValues ...any) {
}

func (s sinkr) WithValues(keysAndValues ...any) logr.LogSink {
	return &s
}

func (s sinkr) WithName(name string) logr.LogSink {
	return &s
}
