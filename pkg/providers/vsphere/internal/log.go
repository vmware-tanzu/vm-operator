// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package internal

import (
	"context"

	"github.com/go-logr/logr"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
)

// LogSanitized logs the value v under the given key using the given logger,
// which carries the verbosity level, ex. logger.V(4). The value is serialized
// and logged only if the logger is enabled, and it is first passed through
// sanitize unless sensitive data logging is enabled.
func LogSanitized[T any](
	ctx context.Context,
	logger logr.Logger,
	msg, key string,
	v T,
	sanitize func(T) T) {

	if !logger.Enabled() {
		return
	}

	if !pkgcfg.FromContext(ctx).LogSensitiveData {
		v = sanitize(v)
	}

	logger.Info(msg, key, vimtypes.ToString(v))
}
