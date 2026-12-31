// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package webhooks

import (
	"fmt"

	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/webhooks/configtarget"
	"github.com/vmware-tanzu/vm-operator/webhooks/conversion"
	"github.com/vmware-tanzu/vm-operator/webhooks/persistentvolumeclaim"
	"github.com/vmware-tanzu/vm-operator/webhooks/unifiedstoragequota"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachine"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachineclass"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachineclassinventory"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachineconfigoptions"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachinegroup"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachinegrouppublishrequest"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachineguestoptions"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachinepublishrequest"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachinereplicaset"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachineservice"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachinesetresourcepolicy"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachinesnapshot"
	"github.com/vmware-tanzu/vm-operator/webhooks/virtualmachinewebconsolerequest"
	"github.com/vmware-tanzu/vm-operator/webhooks/vspherepolicy/tag"
)

// AddToManager adds all webhooks and a certificate manager to the provided controller manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr ctrlmgr.Manager) error {
	if err := conversion.AddToManager(ctx, mgr); err != nil {
		return fmt.Errorf("failed to initialize conversion webhooks: %w", err)
	}
	if err := persistentvolumeclaim.AddToManager(ctx, mgr); err != nil {
		return fmt.Errorf("failed to initialize PersistentVolumeClaim webhook: %w", err)
	}
	if err := virtualmachine.AddToManager(ctx, mgr); err != nil {
		return fmt.Errorf("failed to initialize VirtualMachine webhooks: %w", err)
	}
	if err := virtualmachineclass.AddToManager(ctx, mgr); err != nil {
		return fmt.Errorf("failed to initialize VirtualMachineClass webhooks: %w", err)
	}
	if err := virtualmachinepublishrequest.AddToManager(ctx, mgr); err != nil {
		return fmt.Errorf("failed to initialize VirtualMachinePublishRequest webhooks: %w", err)
	}
	if err := virtualmachineservice.AddToManager(ctx, mgr); err != nil {
		return fmt.Errorf("failed to initialize VirtualMachineService webhooks: %w", err)
	}
	if err := virtualmachinesetresourcepolicy.AddToManager(ctx, mgr); err != nil {
		return fmt.Errorf("failed to initialize VirtualMachineSetResourcePolicy webhooks: %w", err)
	}
	if err := virtualmachinewebconsolerequest.AddToManager(ctx, mgr); err != nil {
		return fmt.Errorf("failed to initialize VirtualMachineWebConsoleRequest webhooks: %w", err)
	}

	if pkgcfg.FromContext(ctx).Features.K8sWorkloadMgmtAPI {
		if err := virtualmachinereplicaset.AddToManager(ctx, mgr); err != nil {
			return fmt.Errorf("failed to initialize VirtualMachineReplicaSet webhooks: %w", err)
		}
	}

	if err := unifiedstoragequota.AddToManager(ctx, mgr); err != nil {
		return fmt.Errorf("failed to initialize UnifiedStorageQuota webhooks: %w", err)
	}

	if pkgcfg.FromContext(ctx).Features.TaggingAPI {
		err := tag.AddToManager(ctx, mgr)
		if err != nil {
			return fmt.Errorf("failed to initialize Tag webhook: %w", err)
		}
	}

	if pkgcfg.FromContext(ctx).Features.VMGroups {
		if err := virtualmachinegroup.AddToManager(ctx, mgr); err != nil {
			return fmt.Errorf("failed to initialize VirtualMachineGroup webhooks: %w", err)
		}
		if err := virtualmachinegrouppublishrequest.AddToManager(ctx, mgr); err != nil {
			return fmt.Errorf("failed to initialize VirtualMachineGroupPublishRequest webhooks: %w", err)
		}
	}

	if pkgcfg.FromContext(ctx).Features.VMSnapshots {
		if err := virtualmachinesnapshot.AddToManager(ctx, mgr); err != nil {
			return fmt.Errorf("failed to initialize VirtualMachineSnapshot webhooks: %w", err)
		}
	}

	if pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		if err := virtualmachineconfigoptions.AddToManager(ctx, mgr); err != nil {
			return fmt.Errorf("failed to initialize VirtualMachineConfigOptions webhooks: %w", err)
		}
		if err := configtarget.AddToManager(ctx, mgr); err != nil {
			return fmt.Errorf("failed to initialize ConfigTarget webhooks: %w", err)
		}
		if err := virtualmachineguestoptions.AddToManager(ctx, mgr); err != nil {
			return fmt.Errorf("failed to initialize VirtualMachineGuestOptions webhooks: %w", err)
		}
		if err := virtualmachineclassinventory.AddToManager(ctx, mgr); err != nil {
			return fmt.Errorf("failed to initialize VirtualMachineClassInventory webhooks: %w", err)
		}
	}

	return nil
}
