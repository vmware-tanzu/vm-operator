// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mem

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/go-logr/logr"
)

const (
	// CgroupRoot is the default location of the cgroup filesystem.
	CgroupRoot = "/sys/fs/cgroup"

	// DefaultLimitRatio is the fraction of the container memory limit used for
	// the Go soft memory limit.
	DefaultLimitRatio = 0.85

	// unlimited is the threshold above which a cgroup memory limit is treated
	// as "no limit". Cgroup v1 reports a very large number instead of "max".
	unlimited = int64(1) << 60
)

// GetCgroupLimit returns the container memory limit in bytes from the cgroup
// filesystem rooted at root. It supports cgroup v2 (memory.max) and cgroup v1
// (memory/memory.limit_in_bytes). The returned bool is false when no limit is
// set or the limit cannot be read.
func GetCgroupLimit(root string) (int64, bool) {
	for _, p := range []string{
		filepath.Join(root, "memory.max"),
		filepath.Join(root, "memory", "memory.limit_in_bytes"),
	} {
		data, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			continue
		}
		s := strings.TrimSpace(string(data))
		if s == "" || s == "max" {
			return 0, false
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n <= 0 || n >= unlimited {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

// SetLimit sets the Go soft memory limit to ratio times the container memory
// limit. It does nothing if the GOMEMLIMIT environment variable is set, as the
// Go runtime already honors it, or if the container has no memory limit. It
// returns the limit that was set, or zero if none was set.
func SetLimit(logger logr.Logger, cgroupRoot string, ratio float64) int64 {
	if v := os.Getenv("GOMEMLIMIT"); v != "" {
		logger.Info("Go memory limit set by GOMEMLIMIT", "value", v)
		return 0
	}

	limit, ok := GetCgroupLimit(cgroupRoot)
	if !ok {
		logger.Info("Go memory limit not set, no container memory limit found")
		return 0
	}

	soft := int64(float64(limit) * ratio)
	debug.SetMemoryLimit(soft)
	logger.Info("Go memory limit set from container memory limit",
		"containerLimitBytes", limit, "ratio", ratio, "goMemLimitBytes", soft)
	return soft
}
