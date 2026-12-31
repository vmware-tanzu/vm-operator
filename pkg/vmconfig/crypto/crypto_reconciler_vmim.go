// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package crypto

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	mobilityv1a4 "github.com/vmware-tanzu/vm-operator/external/mobility-operator/api/v1alpha4"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
)

// reportInfraMigration sets VirtualMachineEncryptionSynced from the Ready
// condition of the VM's VirtualMachineInfraMigration (VMIM), instead of from the
// VM's crypto state, while the VMIM is moving the VM to the VolumeAttributesClass
// in its spec. It returns true if it set the condition, and false if the caller
// should report from the crypto state. See reconcileArgs.underVAC for why the
// VMIM, and not this reconciler, applies the encryption of such a VM.
//
// The VMIM's Ready condition is the only one read, and the VM is moving to its
// VolumeAttributesClass until status.volumeAttributesClassName is that class,
// see reconcileArgs.vacChangeInProgress. Until then the crypto state does not
// describe the outcome of the move, since the VMIM encrypts, or re-keys, as part
// of it. The condition is False, as follows:
//
//	VMIM                                      Reason
//	----------------------------------------  ------------------------------
//	does not exist                            ObjectNotFound
//	Ready is absent or not current            InProgress
//	Ready=True, status class not yet recorded InProgress
//	Ready=False or Ready=Unknown              the VMIM's reason and message
//
// The reasons VM Operator picks are the ones the mobility operator defines, see
// mobilityv1a4.ReasonObjectNotFound and mobilityv1a4.ReasonInProgress. A
// current Ready that is not True is carried as is, its reason and message, so
// the VM reports what the VMIM reports: whether the VMIM retries it, or it is
// NotSupported or Infeasible, which the VMIM does not and which need a change to
// its spec, see mobilityv1a4.ReasonNotSupported and
// mobilityv1a4.ReasonInfeasible. The VMIM sets the reason of a Ready=True to
// "True", and no message, which says nothing on a condition that is False, so
// it is not carried.
//
// A Ready that is not current has an observedGeneration behind the VMIM's
// metadata.generation, so it describes the previous spec, and is treated as
// absent.
//
// Ready=True does not itself make the condition True. The VM controller's
// status reconcile records the class in status.volumeAttributesClassName while
// the VM's VirtualMachineInfraMigrationReady is True, which reconciles the VM
// again, and then the crypto state reports, as it does for a VM that is not
// moving.
//
// This is not done, and false is returned, when:
//
//   - The VM is not moving, that is the VM is not under a VolumeAttributesClass
//     or status.volumeAttributesClassName is the one in its spec.
//   - The VM is not encrypted and its storage policy is not encrypted, so the
//     VMIM has no encryption to apply and there is no encryption state to
//     report.
func reportInfraMigration(
	ctx context.Context,
	args reconcileArgs) (bool, error) {

	if !args.vacChangeInProgress() {
		return false, nil
	}

	if args.curKey.provider == "" && !args.isEncStorPolicy {
		return false, nil
	}

	var (
		logger = pkglog.FromContextOrDefault(ctx).WithValues(
			"volumeAttributesClassName", args.vm.Spec.VolumeAttributesClassName,
			"observedVolumeAttributesClassName",
			args.vm.Status.VolumeAttributesClassName)

		vmim    mobilityv1a4.VirtualMachineInfraMigration
		vmimKey = ctrlclient.ObjectKeyFromObject(args.vm)
	)

	// The VMIM has the same namespace and name as the VM.
	if err := args.k8sClient.Get(ctx, vmimKey, &vmim); err != nil {
		if !apierrors.IsNotFound(err) {
			return false, fmt.Errorf(
				"failed to get virtual machine infra migration %s: %w",
				vmimKey, err)
		}

		markInfraMigration(
			args,
			mobilityv1a4.ReasonObjectNotFound,
			"No VirtualMachineInfraMigration is moving the VM to "+
				"spec.volumeAttributesClassName")
		logger.V(4).Info("Reported encryption state: no infra migration")
		return true, nil
	}

	// A Ready condition that is behind the VMIM's generation describes the
	// previous spec, so it is not considered until the current one is observed.
	ready := conditions.GetObservedAt(&vmim, vmim.Generation).
		Get(conditions.ReadyConditionType)

	var reason, message string

	switch {
	case ready == nil:
		reason = mobilityv1a4.ReasonInProgress
		message = "VirtualMachineInfraMigration has not yet reported " +
			"Ready for its current spec"

	case ready.Status == metav1.ConditionTrue:
		// The VM controller's status reconcile records the class, not this
		// reconciler. It may not have yet, or it may not at all because the VMIM no longer moves the VM to the class in the
		// spec, for example because the spec was edited again and the mobility
		// operator has not picked it up yet.
		reason = mobilityv1a4.ReasonInProgress
		message = "VirtualMachineInfraMigration is Ready, waiting for " +
			"status.volumeAttributesClassName to be spec.volumeAttributesClassName"

	default:
		// Ready=False or Ready=Unknown. Carry the VMIM's reason and message,
		// which say why it is not Ready and, for NotSupported and Infeasible,
		// that it needs a change to its spec. The message is a condition message
		// as well, so it fits.
		reason = ready.Reason
		message = ready.Message
		if reason == "" {
			// The reason of a condition must not be empty.
			reason = mobilityv1a4.ReasonInProgress
		}
		if message == "" {
			message = "VirtualMachineInfraMigration is not Ready"
		}
	}

	markInfraMigration(args, reason, message)
	logger.V(4).Info(
		"Reported encryption state from infra migration",
		"reason", reason)

	return true, nil
}

// markInfraMigration sets VirtualMachineEncryptionSynced=False with the
// provided reason and message.
func markInfraMigration(args reconcileArgs, reason, message string) {
	conditions.MarkFalse(
		args.vm,
		vmopv1.VirtualMachineEncryptionSynced,
		reason,
		"%s", message)
}
