// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere

import (
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
)

// VMCreateDirectBoot exposes vmCreateDirectBoot to the external test package.
func VMCreateDirectBoot(
	vmCtx pkgctx.VirtualMachineContext,
	createArgs *VMCreateArgs) error {

	return (&vSphereVMProvider{}).vmCreateDirectBoot(vmCtx, createArgs)
}
