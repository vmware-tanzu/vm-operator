// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineclass_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	"github.com/vmware/govmomi/vim25/types"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachineclass"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/manager"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var suite = builder.NewTestSuiteForControllerWithContext(
	// The zone status watches ConfigTarget and Zone, which the controller only
	// registers when this feature is on.
	pkgcfg.UpdateContext(
		pkgcfg.NewContextWithDefaultConfig(),
		func(config *pkgcfg.Config) {
			config.Features.VMServiceClasslessVM = true
		}),
	virtualmachineclass.AddToManager,
	manager.InitializeProvidersNoopFn)

func TestVirtualMachineClass(t *testing.T) {
	suite.Register(t, "VirtualMachineClass controller suite", intgTests, unitTests)
}

var _ = BeforeSuite(suite.BeforeSuite)

var _ = AfterSuite(suite.AfterSuite)

// setConfigSpec populates the spec.configSpec field as wcpsvc would when creating a VM Class.
func setConfigSpec(vmClass *vmopv1.VirtualMachineClass) {
	var spec types.VirtualMachineConfigSpec
	if r := vmClass.Spec.CPU; r != nil && r.Default != nil {
		spec.NumCPUs = int32(r.Default.Value())
	}
	if r := vmClass.Spec.Memory; r != nil && r.Default != nil {
		spec.MemoryMB = r.Default.Value()
	}

	var err error
	vmClass.Spec.ConfigSpec, err = pkgutil.MarshalConfigSpecToJSON(spec)
	if err != nil {
		panic(err)
	}
}
