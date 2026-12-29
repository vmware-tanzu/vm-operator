// Copyright (c) 2019-2025 Broadcom. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package vmoperator

import (
	"context"
	"fmt"
	"math"
	"net"
	"reflect"
	"slices"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	"k8s.io/apimachinery/pkg/api/meta"

	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/util/retry"
	e2eframework "k8s.io/kubernetes/test/e2e/framework"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	netopv1alpha1 "github.com/vmware-tanzu/net-operator-api/api/v1alpha1"
	vpcv1alpha1 "github.com/vmware-tanzu/nsx-operator/pkg/apis/vpc/v1alpha1"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	ncpv1alpha1 "github.com/vmware-tanzu/vm-operator/external/ncp/api/v1alpha1"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
	"github.com/vmware-tanzu/vm-operator/test/e2e/manifestbuilders"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
)

const (
	virtualMachineKind     = "VirtualMachine"
	NetworkProviderTypeVPC = "NSXT_VPC"
)

// NetworkProviderInfo contains the network provider information for a VM.
type NetworkProviderInfo struct {
	NetworkType string
	IPv4        string
	SubnetMask  string
	Gateway     string
}

func IsNetworkNsxtVPC(ctx context.Context, client ctrlclient.Client, config *config.E2EConfig) bool {
	envs, err := utils.GetCommandEnvVars(ctx, client, config.GetVariable("VMOPNamespace"), config.GetVariable("VMOPDeploymentName"), config.GetVariable("VMOPManagerCommand"))
	Expect(err).ToNot(HaveOccurred(), "%q cannot be fetched from %q", config.GetVariable("EnvNetworkProvider"), config.GetVariable("VMOPManagerCommand"))

	return envs[config.GetVariable("EnvNetworkProvider")] == NetworkProviderTypeVPC
}

// WaitForVirtualMachineToExist waits for the VM to be created in etcd, as
// indicated by the Get() retuning success.
func WaitForVirtualMachineToExist(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) {
	By("Verifying the existence of VM CR in etcd")
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(vm).NotTo(BeNil())
	}, config.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed(), "Timed out waiting for k8s VirtualMachine %s to exist", vmName)
}

// WaitForVirtualMachineConditionCreated waits for the VM to be created on VC,
// as indicated by the VirtualMachineConditionCreated condition.
func WaitForVirtualMachineConditionCreated(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) {
	By("Waiting for vSphere VM to be created")
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred())

		actualCondition := meta.FindStatusCondition(vm.GetConditions(), vmopv1.VirtualMachineConditionCreated)
		g.Expect(actualCondition).ToNot(BeNil())
		g.Expect(actualCondition.Status).To(Equal(metav1.ConditionTrue))
	}, config.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed(),
		"Timed out waiting for VirtualMachine %s to be created on VC", vmName)
}

// WaitForVirtualMachineImageCacheReady waits for VirtualMachineConditionImageCacheReady to become True.
// This is needed for ISO-type images whose content library files must be cached on the datastore.
func WaitForVirtualMachineImageCacheReady(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client, ns, vmName string,
	optSpec ...string) {

	spec := "default"
	if len(optSpec) > 0 && optSpec[0] != "" {
		spec = optSpec[0]
	}

	By("Waiting for VirtualMachine image cache to be ready")

	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).ToNot(HaveOccurred())

		cond := meta.FindStatusCondition(vm.GetConditions(), vmopv1.VirtualMachineConditionImageCacheReady)
		g.Expect(cond).ToNot(BeNil(),
			"VirtualMachineConditionImageCacheReady condition not yet present on VM %s/%s", ns, vmName)
		g.Expect(cond.Status).To(Equal(metav1.ConditionTrue),
			"VirtualMachineConditionImageCacheReady is %s: %s", cond.Status, cond.Message)
	}, config.GetIntervals(spec, "wait-virtual-machine-image-creation")...).
		Should(Succeed(), "Timed out waiting for VirtualMachine %s/%s image cache to be ready", ns, vmName)
}

// WaitForVirtualMachineStatusClassUpdated waits for the VM Status to
// report the expected class name.
func WaitForVirtualMachineStatusClassUpdated(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName, className string) {
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred())

		g.Expect(vm.Status.Class).NotTo(BeNil())
		g.Expect(vm.Status.Class.Name).To(Equal(className))
	}, config.GetIntervals("default", "wait-virtual-machine-resize")...).Should(Succeed(), "Timed out waiting for VirtualMachines %s Status.Class to be updated to %s", vmName, className)
}

// WaitForVirtualMachineUpgraded waits for the VM to be marked as upgraded to
// the current feature version. The validating webhook denies changes to
// upgrade-gated fields (such as spec.network.interfaces, spec.cpu,
// spec.memory, spec.resources, spec.hardware controllers and the VMX-backed
// spec.advanced fields) until then, so call this before patching them on a
// VM that was just created.
func WaitForVirtualMachineUpgraded(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) {
	GinkgoHelper()
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(vm.Annotations).To(HaveKey(pkgconst.UpgradedToFeatureVersionAnnotationKey),
			"VM %s/%s has not been upgraded yet", ns, vmName)
	}, config.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed(),
		"Timed out waiting for VirtualMachine %s/%s to be upgraded", ns, vmName)
}

// UpdateVirtualMachineClassName sets the VM's class name. The config parameter
// is retained for callers but is no longer consulted: the patch retries on its
// own bounded backoff rather than on the spec's wait intervals.
func UpdateVirtualMachineClassName(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName, className string) {
	Expect(PatchVirtualMachineWithRetry(ctx, client, ns, vmName,
		func(vm *vmopv1.VirtualMachine) error {
			vm.Spec.ClassName = className
			return nil
		})).To(Succeed(),
		"failed to update VirtualMachine %s ClassName to %s", vmName, className)
}

// CheckVirtualMachinesConditionConsistent asserts that the named conditions on
// the VirtualMachine remain at the expected status (and, if False, reason)
// for the duration of the "consistent-virtual-machine-condition" interval.
// At least one expected condition must be provided; an empty list fails the
// spec immediately rather than passing vacuously. The failure message names
// the condition type along with the expected and actual values.
func CheckVirtualMachinesConditionConsistent(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client,
	ns string, vmName string, expectedConditions ...metav1.Condition) {
	GinkgoHelper()

	if len(expectedConditions) == 0 {
		Fail("CheckVirtualMachinesConditionConsistent requires at least one expected condition")
	}

	Consistently(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).ToNot(HaveOccurred(), "get VM %s/%s", ns, vmName)

		for _, expected := range expectedConditions {
			actual := meta.FindStatusCondition(vm.GetConditions(), expected.Type)
			g.Expect(actual).ToNot(BeNil(), "VM %s/%s condition %s is missing", ns, vmName, expected.Type)
			g.Expect(actual.Status).To(Equal(expected.Status),
				"VM %s/%s condition %s status changed: expected %s, got %s (reason %q)",
				ns, vmName, expected.Type, expected.Status, actual.Status, actual.Reason)
			if actual.Status == metav1.ConditionFalse {
				g.Expect(actual.Reason).To(Equal(expected.Reason),
					"VM %s/%s condition %s reason changed: expected %q, got %q",
					ns, vmName, expected.Type, expected.Reason, actual.Reason)
			}
		}
	}, config.GetIntervals("default", "consistent-virtual-machine-condition")...).Should(Succeed(),
		"VM %s/%s conditions did not remain consistent", ns, vmName)
}

// WaitForVirtualMachineCreation waits for the VirtualMachine to exist, be
// created on vSphere, reach the powered-on state, and have an IPv4 address.
func WaitForVirtualMachineCreation(ctx context.Context, config *config.E2EConfig, svClusterClient ctrlclient.Client, ns, vmName string) {
	By(fmt.Sprintf("Verify that a single VirtualMachine '%s/%s' is created", ns, vmName))
	WaitForVirtualMachineToExist(ctx, config, svClusterClient, ns, vmName)
	WaitForVirtualMachineConditionCreated(ctx, config, svClusterClient, ns, vmName)
	WaitForVirtualMachinePowerState(ctx, config, svClusterClient, ns, vmName, vmopv1.VirtualMachinePowerStateOn)
	WaitForVirtualMachineIP(ctx, config, svClusterClient, ns, vmName)
}

// intervalDurations converts a config Eventually-style interval pair (as
// returned by E2EConfig.GetIntervals, e.g. []any{"5m", "3s"}) into a
// (timeout, poll) duration pair for wait.PollUntilContextTimeout.
func intervalDurations(intervals []any) (timeout, poll time.Duration) {
	timeout, err := time.ParseDuration(fmt.Sprint(intervals[0]))
	Expect(err).ToNot(HaveOccurred())
	poll, err = time.ParseDuration(fmt.Sprint(intervals[1]))
	Expect(err).ToNot(HaveOccurred())
	return timeout, poll
}

// hasVirtualMachineIP polls, without failing the spec, whether the
// VirtualMachine has an IPv4 address within the given timeout.
func hasVirtualMachineIP(
	ctx context.Context,
	svClusterClient ctrlclient.Client,
	ns, vmName string,
	timeout, poll time.Duration) bool {

	err := wait.PollUntilContextTimeout(ctx, poll, timeout, true, func(ctx context.Context) (bool, error) {
		vm, err := utils.GetVirtualMachine(ctx, svClusterClient, ns, vmName)
		if err != nil {
			e2eframework.Logf("retry due to: %v", err)
			return false, nil
		}

		if vm.Status.Network == nil || vm.Status.Network.PrimaryIP4 == "" {
			return false, nil
		}

		return net.ParseIP(vm.Status.Network.PrimaryIP4) != nil, nil
	})
	return err == nil
}

// WaitForVirtualMachineIP checks the VirtualMachine's Status IP. If the
// first wait times out, it checks disk promotion state. When promotion has
// started and is not yet Synced, that is a plausible cause (promotion can
// reset guest networking), so it waits for promotion to finish and checks the
// IP once more. The promotion wait is skipped when Synced is already True or
// PromoteDisksMode is Disabled, since there is nothing to wait for in either
// case. Synced can be stale for a VM that was promoted earlier and then given
// a new child disk, until the diskpromo reconciler resets it.
func WaitForVirtualMachineIP(
	ctx context.Context,
	config *config.E2EConfig,
	svClusterClient ctrlclient.Client,
	ns, vmName string,
	optSpec ...string) {

	spec := "default"
	if len(optSpec) > 0 && optSpec[0] != "" {
		spec = optSpec[0]
	}

	ipTimeout, ipPoll := intervalDurations(config.GetIntervals(spec, "wait-virtual-machine-vmip"))

	By(fmt.Sprintf("Verify that an IP (ipv4) is allocated to the VirtualMachine '%s/%s'", ns, vmName))
	if hasVirtualMachineIP(ctx, svClusterClient, ns, vmName, ipTimeout, ipPoll) {
		return
	}

	vm, err := utils.GetVirtualMachine(ctx, svClusterClient, ns, vmName)
	Expect(err).ToNot(HaveOccurred())
	// Synced=True means promotion already completed or was never needed. For
	// PromoteDisksMode=Disabled, the diskpromo reconciler removes the Synced
	// condition, so it never becomes True; skip the wait for those VMs too.
	// Go straight to the final IP check in both cases.
	promotionDisabled := vm.Spec.PromoteDisksMode == vmopv1.VirtualMachinePromoteDisksModeDisabled
	if !promotionDisabled && !meta.IsStatusConditionTrue(vm.GetConditions(), vmopv1.VirtualMachineDiskPromotionSynced) {
		if !meta.IsStatusConditionTrue(vm.GetConditions(), vmopv1.VirtualMachineDiskPromotionStarted) {
			Fail(fmt.Sprintf("Timed out waiting for disk promotion to complete while waiting for VirtualMachine %s to get an IPv4 address", vmName))
		}

		By(fmt.Sprintf("VirtualMachine '%s/%s' IP not ready yet; wait for disk promotion in case it's the cause", ns, vmName))
		promoTimeout, promoPoll := intervalDurations(config.GetIntervals("default", "wait-virtual-machine-disk-promotion"))
		if err := wait.PollUntilContextTimeout(ctx, promoPoll, promoTimeout, true, func(ctx context.Context) (bool, error) {
			vm, err := utils.GetVirtualMachine(ctx, svClusterClient, ns, vmName)
			if err != nil {
				e2eframework.Logf("retry due to: %v", err)
				return false, nil
			}

			return meta.IsStatusConditionTrue(vm.GetConditions(), vmopv1.VirtualMachineDiskPromotionSynced), nil
		}); err != nil {
			e2eframework.Logf("disk promotion did not reach Synced=True for VirtualMachine %s/%s: %v", ns, vmName, err)
		}
	}

	By(fmt.Sprintf("Verify that an IP (ipv4) is allocated to the VirtualMachine '%s/%s'", ns, vmName))
	Expect(hasVirtualMachineIP(ctx, svClusterClient, ns, vmName, ipTimeout, ipPoll)).To(BeTrue(),
		"Timed out waiting for VirtualMachine %s to get an IPv4 address after checking disk promotion", vmName)
}

// GetVirtualMachineServiceEndpointsTargetRefNames returns the set of VM names
// referenced via TargetRef by the named VirtualMachineService's Endpoints,
// across both ready and not-ready addresses.
func GetVirtualMachineServiceEndpointsTargetRefNames(ctx context.Context, client ctrlclient.Client, ns, name string) (sets.Set[string], error) {
	endpoints := &corev1.Endpoints{}
	if err := client.Get(ctx, ctrlclient.ObjectKey{Namespace: ns, Name: name}, endpoints); err != nil {
		return nil, err
	}

	names := sets.New[string]()
	for _, subset := range endpoints.Subsets {
		for _, addr := range subset.Addresses {
			if addr.TargetRef != nil {
				names.Insert(addr.TargetRef.Name)
			}
		}
		for _, addr := range subset.NotReadyAddresses {
			if addr.TargetRef != nil {
				names.Insert(addr.TargetRef.Name)
			}
		}
	}

	return names, nil
}

// WaitForVirtualMachineServiceEndpointsVMs waits until the named
// VirtualMachineService's Endpoints reference exactly the given set of VMs
// via TargetRef, no more and no less.
func WaitForVirtualMachineServiceEndpointsVMs(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, name string, expectedVMNames []string) {
	By(fmt.Sprintf("Verify VirtualMachineService '%s/%s' Endpoints reference exactly VMs %v", ns, name, expectedVMNames))
	Eventually(func(g Gomega) {
		names, err := GetVirtualMachineServiceEndpointsTargetRefNames(ctx, client, ns, name)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(names.UnsortedList()).To(ConsistOf(expectedVMNames))
	}, config.GetIntervals("default", "wait-virtual-machine-service-endpoints")...).Should(Succeed(),
		"Timed out waiting for VirtualMachineService %s/%s Endpoints to reference exactly VMs %v", ns, name, expectedVMNames)
}

// WaitForVirtualMachineMOID waits for the VirtualMachine to have a non-empty
// status.uniqueID (its vSphere MoID) and returns it.
func WaitForVirtualMachineMOID(ctx context.Context, config *config.E2EConfig, svClusterClient ctrlclient.Client, ns, vmName string) string {
	var moID string
	By("Verify that the VirtualMachine has a Unique ID/MOID")
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, svClusterClient, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred())

		moID = vm.Status.UniqueID
		g.Expect(moID).NotTo(BeEmpty())
	}, config.GetIntervals("default", "wait-virtual-machine-moid")...).Should(Succeed(), "Timed out waiting for VirtualMachine %s to have a MOID", vmName)

	return moID
}

// WaitForVirtualMachineMoRef waits for the VirtualMachine to have a non-empty
// status.uniqueID and returns it as a vSphere managed object reference.
func WaitForVirtualMachineMoRef(ctx context.Context, config *config.E2EConfig, svClusterClient ctrlclient.Client, ns, vmName string) vimtypes.ManagedObjectReference {
	moID := WaitForVirtualMachineMOID(ctx, config, svClusterClient, ns, vmName)
	return vimtypes.ManagedObjectReference{Type: "VirtualMachine", Value: moID}
}

// WaitForPVCAttachment waits for the named PVC-backed volume to be attached
// to the VirtualMachine, as reported in status.volumes.
func WaitForPVCAttachment(ctx context.Context, config *config.E2EConfig, svClusterClient ctrlclient.Client, ns, vmName, pvcName string) {
	By("Verify that the VirtualMachine has a PVC attachment: " + pvcName)
	// Note that we rely on the assumption that the volume name is the
	// same as the PVC name. This is enforced by the VM manifest
	// builder that uses the PVC name as the volume name.
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, svClusterClient, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred())

		var found, attached bool
		for _, vol := range vm.Status.Volumes {
			if strings.HasPrefix(vol.Name, pvcName) {
				found = true
				attached = vol.Attached
				break
			}
		}

		g.Expect(found).To(BeTrue(), "no volume found with name prefix %s", pvcName)
		g.Expect(attached).To(BeTrue(), "volume %s is not yet attached", pvcName)
	}, config.GetIntervals("default", "wait-pvc-attachment")...).Should(Succeed(),
		"Timed out waiting for VirtualMachine %s/%s to have PVC %s attached", ns, vmName, pvcName)
}

// WaitForVirtualMachineInstanceStorageAnnotations waits for the
// VirtualMachine to exist and have the instance-storage-selected-node
// annotation set.
func WaitForVirtualMachineInstanceStorageAnnotations(ctx context.Context, config *config.E2EConfig, svClusterClient ctrlclient.Client, ns, vmName string) {
	By("Verify that we have a single VirtualMachine")
	WaitForVirtualMachineToExist(ctx, config, svClusterClient, ns, vmName)

	By("Verify that VirtualMachine is up and running in vSphere and Instance Storage Annotations are added")
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, svClusterClient, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(vm.GetAnnotations()).To(HaveKey("vmoperator.vmware.com/instance-storage-selected-node"))
	}, config.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed(),
		"Timed out waiting for VirtualMachine %s/%s to have Instance Storage annotations", ns, vmName)
}

// WaitOnVirtualMachineConditionUpdate waits for the named condition on a
// VirtualMachine to reach the expected status, and, if the status is False,
// the expected reason. It uses the "wait-virtual-machine-condition-update"
// interval; use WaitOnVirtualMachineCondition when waiting on a condition
// during initial VM creation.
func WaitOnVirtualMachineConditionUpdate(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string,
	expectedCondition metav1.Condition) {
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred())

		actualCondition := meta.FindStatusCondition(vm.GetConditions(), expectedCondition.Type)
		g.Expect(actualCondition).ToNot(BeNil())
		g.Expect(actualCondition.Status).To(Equal(expectedCondition.Status))

		if actualCondition.Status == metav1.ConditionFalse {
			// Wait for reason eventually to become the expected one.
			// When we delete a VMClass, if WCP_Namespaced_VM_Class is not enabled,
			// the reason may be VirtualMachineClassBindingNotFound at first,
			// but it would eventually be VirtualMachineClassNotFound
			g.Expect(actualCondition.Reason).To(Equal(expectedCondition.Reason))
		}
	}, config.GetIntervals("default", "wait-virtual-machine-condition-update")...).Should(Succeed(), "Timed out waiting for VirtualMachines %s condition to be updated", vmName)
}

// WaitOnVirtualMachineCondition waits for the named condition on a
// VirtualMachine to reach the expected status, and, if the status is False,
// the expected reason. It uses the "wait-virtual-machine-creation" interval;
// use WaitOnVirtualMachineConditionUpdate when waiting on a condition that
// changes after the VM already exists.
func WaitOnVirtualMachineCondition(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, vmName string,
	expectedCondition metav1.Condition) {
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).ToNot(HaveOccurred())

		actualCondition := meta.FindStatusCondition(vm.GetConditions(), expectedCondition.Type)
		g.Expect(actualCondition).ToNot(BeNil())

		g.Expect(actualCondition.Status).Should(Equal(expectedCondition.Status))

		if actualCondition.Status == metav1.ConditionFalse {
			g.Expect(actualCondition.Reason).Should(Equal(expectedCondition.Reason))
		}
	}, config.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed(), "Timed out waiting for Condition: %+v on VirtualMachine: %s", expectedCondition, vmName)
}

// findBootDiskVolume returns the volume at ControllerBusNumber 0, UnitNumber 0
// (the boot disk), or nil if spec.volumes has no such entry.
// Note: This assumes there is only a single boot disk. Reconsider if/when
// multiple boot disks are supported.
func findBootDiskVolume(volumes []vmopv1.VirtualMachineVolume) *vmopv1.VirtualMachineVolume {
	for i := range volumes {
		vol := &volumes[i]
		if vol.ControllerBusNumber != nil && *vol.ControllerBusNumber == 0 &&
			vol.UnitNumber != nil && *vol.UnitNumber == 0 {
			return vol
		}
	}
	return nil
}

// IntervalOptions customizes which config-file interval entry a wait helper
// uses. A nil *IntervalOptions, or one with a nil Spec, selects the
// "default" interval; passing a non-nil Spec looks up "<Spec>/<key>" first
// and falls back to "default/<key>" (see config.GetIntervals). Use this when
// a specific spec needs a different budget than every other caller of the
// same helper.
type IntervalOptions struct {
	Spec *string
}

// spec returns the interval spec to use, defaulting to "default" for a nil
// receiver or a nil Spec field.
func (o *IntervalOptions) spec() string {
	if o == nil || o.Spec == nil {
		return "default"
	}
	return *o.Spec
}

// WaitForBootDiskPVC waits for the VirtualMachineUnmanagedVolumesBackfilled and
// VirtualMachineUnmanagedVolumesRegistered conditions to become true, then polls
// spec.volumes until the boot disk (ControllerBusNumber 0, UnitNumber 0) has a
// non-empty PersistentVolumeClaim.ClaimName. Returns the boot-disk volume name.
// Only call this when the AllDisksArePVCs capability is enabled.
//
// opts selects the "wait-virtual-machine-condition-update" interval; pass
// nil unless a specific spec needs a longer budget for boot-disk promotion
// (e.g. because it is known to trigger a live Storage vMotion) without
// affecting every other caller of this function.
func WaitForBootDiskPVC(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, vmName string,
	opts *IntervalOptions,
) (string, *vmopv1.VirtualMachine) {
	By("Waiting on virtual machine conditions to become true")

	conditions := []metav1.Condition{
		{
			Type:   consts.VMUnmanagedVolumesBackfilledCondition,
			Status: metav1.ConditionTrue,
		},
		{
			Type:   consts.VMUnmanagedVolumesRegisteredCondition,
			Status: metav1.ConditionTrue,
		},
	}
	for _, condition := range conditions {
		WaitOnVirtualMachineCondition(ctx, config, client, ns, vmName, condition)
	}

	By("Waiting for the boot disk to be promoted to a PVC")
	var (
		bootDiskVolName string
		vm              *vmopv1.VirtualMachine
	)
	Eventually(func(g Gomega) {
		var err error
		vm, err = utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred(), "failed to get VirtualMachine %s/%s", ns, vmName)

		bootDiskVol := findBootDiskVolume(vm.Spec.Volumes)
		g.Expect(bootDiskVol).ToNot(BeNil(), "boot disk volume not found in spec.volumes")
		g.Expect(bootDiskVol.PersistentVolumeClaim).ToNot(BeNil(),
			"Expected boot disk to have a PersistentVolumeClaim")
		g.Expect(bootDiskVol.PersistentVolumeClaim.ClaimName).ToNot(BeEmpty(),
			"Expected boot disk PVC to have a claim name")
		bootDiskVolName = bootDiskVol.Name
	}, config.GetIntervals(opts.spec(), "wait-virtual-machine-condition-update")...).
		Should(Succeed(), "Timed out waiting for boot disk to be found in spec.volumes")

	return bootDiskVolName, vm
}

// Utility function to ensure that a VirtualMachine is deleted.
func WaitForVirtualMachineToBeDeleted(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) {
	Eventually(func(g Gomega) {
		_, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).To(HaveOccurred())
		g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
	}, config.GetIntervals("default", "wait-virtual-machine-deletion")...).WithContext(ctx).Should(Succeed(), "Timed out waiting for VirtualMachine %s to be deleted", vmName)
}

// Utility function to ensure that a Subnet/SubnetSet is deleted.
func WaitForSubnetOrSubnetSetToBeDeleted(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, subnetName, kind string) {
	switch kind {
	case "Subnet":
		Eventually(func(g Gomega) {
			_, err := utils.GetSubnet(ctx, client, ns, subnetName)
			g.Expect(err).To(HaveOccurred())
			g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
		}, config.GetIntervals("default", "wait-subnet-deletion")...).Should(Succeed(), "Timed out waiting for Subnet %s to be deleted", subnetName)
	case "SubnetSet":
		Eventually(func(g Gomega) {
			_, err := utils.GetSubnetSet(ctx, client, ns, subnetName)
			g.Expect(err).To(HaveOccurred())
			g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
		}, config.GetIntervals("default", "wait-subnet-deletion")...).Should(Succeed(), "Timed out waiting for SubnetSet %s to be deleted", subnetName)
	default:
		Fail(fmt.Sprintf("unknown kind: %s", kind))
	}
}

func WaitForVirtualMachineZone(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, zone, vmName string) {
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred())

		if zone == "" {
			g.Expect(vm.Status.Zone).ToNot(BeEmpty())
		} else {
			g.Expect(vm.Status.Zone).To(Equal(zone))
		}
	}, config.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed(), "Timed out waiting for VirtualMachines %s to be created in zone %s", vmName, zone)
}

// PatchVirtualMachine fetches an existing VM, applies mutateFn, and patches any
// changes to its spec or metadata. It never creates a VM. The callback must not
// change the VM's name or namespace. By default, it uses a plain merge patch.
// Pass ctrlclient.MergeFromWithOptimisticLock{} to reject concurrent changes.
// Callers that retry should use PatchVirtualMachineWithRetry, which re-fetches
// and re-applies the mutation on retryable errors.
func PatchVirtualMachine(
	ctx context.Context,
	client ctrlclient.Client,
	ns, vmName string,
	mutateFn func(*vmopv1.VirtualMachine) error,
	opts ...ctrlclient.MergeFromOption) error {

	vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
	if err != nil {
		return fmt.Errorf("failed to get VirtualMachine %s/%s: %w", ns, vmName, err)
	}

	base := vm.DeepCopy()
	if err := mutateFn(vm); err != nil {
		return fmt.Errorf("failed to mutate VirtualMachine %s/%s: %w", ns, vmName, err)
	}
	if vm.Name != vmName || vm.Namespace != ns {
		return fmt.Errorf("mutateFn must not change VirtualMachine %s/%s name or namespace", ns, vmName)
	}
	if apiequality.Semantic.DeepEqual(base, vm) {
		return nil
	}

	if err := client.Patch(ctx, vm, ctrlclient.MergeFromWithOptions(base, opts...)); err != nil {
		return fmt.Errorf("failed to patch VirtualMachine %s/%s: %w", ns, vmName, err)
	}
	return nil
}

// patchRetryBackoff bounds PatchVirtualMachineWithRetry: ~10 retries over
// roughly 10 seconds, enough to ride out a controller write storm without
// eating into the spec's own wait intervals.
var patchRetryBackoff = wait.Backoff{
	Steps:    10,
	Duration: 100 * time.Millisecond,
	Factor:   1.5,
	Jitter:   0.3,
}

// PatchVirtualMachineWithRetry behaves like PatchVirtualMachine but, similar
// to the mutate loops in controller-runtime's CreateOrPatch helpers, re-fetches
// the latest VM and re-applies mutateFn while the patch fails with a conflict
// (only produced when the caller passes
// ctrlclient.MergeFromWithOptimisticLock{}). Any other error, e.g. a webhook
// rejection, is returned immediately without retrying. Transient connectivity
// errors are deliberately not retried here: every e2e client is wrapped by
// framework.NewRetryableClient, which already re-issues calls that fail
// transiently, so classifying them here too would only nest a second retry
// budget on top of that one. mutateFn may be invoked more than once against
// freshly fetched VMs and must be idempotent — e.g. an append-style mutation
// should first check whether the entry is already there.
func PatchVirtualMachineWithRetry(
	ctx context.Context,
	client ctrlclient.Client,
	ns, vmName string,
	mutateFn func(*vmopv1.VirtualMachine) error,
	opts ...ctrlclient.MergeFromOption) error {

	return retry.OnError(patchRetryBackoff, func(err error) bool {
		return apierrors.IsConflict(err)
	}, func() error {
		return PatchVirtualMachine(ctx, client, ns, vmName, mutateFn, opts...)
	})
}

// PatchVirtualMachineGroupPublishRequestWithRetry patches the group publish
// request with the changes made by mutateFn, re-applying them to the latest
// object while the patch fails with a conflict. As with
// PatchVirtualMachineWithRetry, mutateFn must be idempotent.
func PatchVirtualMachineGroupPublishRequestWithRetry(
	ctx context.Context,
	client ctrlclient.Client,
	ns, name string,
	mutateFn func(*vmopv1a5.VirtualMachineGroupPublishRequest) error,
	opts ...ctrlclient.MergeFromOption) error {

	return retry.OnError(
		patchRetryBackoff,
		apierrors.IsConflict,
		func() error {
			obj := &vmopv1a5.VirtualMachineGroupPublishRequest{}
			key := ctrlclient.ObjectKey{Namespace: ns, Name: name}
			if err := client.Get(ctx, key, obj); err != nil {
				return fmt.Errorf("failed to get VirtualMachineGroupPublishRequest %s: %w", key, err)
			}

			base := obj.DeepCopy()
			if err := mutateFn(obj); err != nil {
				return err
			}

			if err := client.Patch(ctx, obj, ctrlclient.MergeFromWithOptions(base, opts...)); err != nil {
				return fmt.Errorf("failed to patch VirtualMachineGroupPublishRequest %s: %w", key, err)
			}
			return nil
		})
}

// PatchVirtualMachineSnapshotWithRetry patches the snapshot with the changes
// made by mutateFn, re-applying them to the latest object while the patch
// fails with a conflict. As with PatchVirtualMachineWithRetry, mutateFn must
// be idempotent.
func PatchVirtualMachineSnapshotWithRetry(
	ctx context.Context,
	client ctrlclient.Client,
	ns, name string,
	mutateFn func(*vmopv1a5.VirtualMachineSnapshot) error,
	opts ...ctrlclient.MergeFromOption) error {

	return retry.OnError(
		patchRetryBackoff,
		apierrors.IsConflict,
		func() error {
			obj := &vmopv1a5.VirtualMachineSnapshot{}
			key := ctrlclient.ObjectKey{Namespace: ns, Name: name}
			if err := client.Get(ctx, key, obj); err != nil {
				return fmt.Errorf("failed to get VirtualMachineSnapshot %s: %w", key, err)
			}

			base := obj.DeepCopy()
			if err := mutateFn(obj); err != nil {
				return err
			}

			if err := client.Patch(ctx, obj, ctrlclient.MergeFromWithOptions(base, opts...)); err != nil {
				return fmt.Errorf("failed to patch VirtualMachineSnapshot %s: %w", key, err)
			}
			return nil
		})
}

// UpdateVirtualMachinePowerState patches the desired power state of an existing
// VM, re-applying the change with the latest VM on conflict. Power state is a
// scalar the controllers never write for an ungrouped VM, so the patch needs no
// optimistic-lock precondition, which would only add conflicts against the
// status churn of a reconciling VM.
func UpdateVirtualMachinePowerState(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string, powerState vmopv1.VirtualMachinePowerState) {
	GinkgoHelper()
	Expect(PatchVirtualMachineWithRetry(ctx, client, ns, vmName,
		func(vm *vmopv1.VirtualMachine) error {
			vm.Spec.PowerState = powerState
			return nil
		})).To(Succeed(),
		"failed to update VirtualMachine %s/%s PowerState to %s", ns, vmName, powerState)
}

// UpdateVirtualMachinePowerStateAndWait patches the desired power state of an
// existing VM and waits for its status to report that state.
func UpdateVirtualMachinePowerStateAndWait(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string, powerState vmopv1.VirtualMachinePowerState) {
	GinkgoHelper()
	UpdateVirtualMachinePowerState(ctx, config, client, ns, vmName, powerState)
	WaitForVirtualMachinePowerState(ctx, config, client, ns, vmName, powerState)
}

// PowerOnVirtualMachineAndWait powers on an existing VM and waits for it to be powered on.
func PowerOnVirtualMachineAndWait(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) {
	GinkgoHelper()
	UpdateVirtualMachinePowerStateAndWait(ctx, config, client, ns, vmName, vmopv1.VirtualMachinePowerStateOn)
}

// PowerOffVirtualMachineAndWait powers off an existing VM and waits for it to be powered off.
func PowerOffVirtualMachineAndWait(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) {
	GinkgoHelper()
	UpdateVirtualMachinePowerStateAndWait(ctx, config, client, ns, vmName, vmopv1.VirtualMachinePowerStateOff)
}

// PowerCycleVirtualMachineAndWait powers a VM off and back on, waiting for each transition.
func PowerCycleVirtualMachineAndWait(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) {
	GinkgoHelper()
	PowerOffVirtualMachineAndWait(ctx, config, client, ns, vmName)
	PowerOnVirtualMachineAndWait(ctx, config, client, ns, vmName)
}

// SuspendVirtualMachineAndWait suspends an existing VM using the specified
// suspend mode and waits for it to be suspended.
func SuspendVirtualMachineAndWait(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, vmName string,
	suspendMode vmopv1.VirtualMachinePowerOpMode) {

	GinkgoHelper()
	Expect(PatchVirtualMachineWithRetry(ctx, client, ns, vmName,
		func(vm *vmopv1.VirtualMachine) error {
			vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateSuspended
			vm.Spec.SuspendMode = suspendMode
			return nil
		})).To(Succeed(),
		"failed to suspend VirtualMachine %s/%s using %s suspend mode", ns, vmName, suspendMode)
	WaitForVirtualMachinePowerState(ctx, config, client, ns, vmName, vmopv1.VirtualMachinePowerStateSuspended)
}

// WaitForVirtualMachinePowerState waits for the VM's status to report the
// expected power state.
func WaitForVirtualMachinePowerState(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, vmName string,
	expectedPowerState vmopv1.VirtualMachinePowerState) {
	GinkgoHelper()
	WaitForVirtualMachinePowerStateWithGomega(Default, ctx, config, client, ns, vmName, expectedPowerState)
}

// WaitForVirtualMachinePowerStateWithGomega is WaitForVirtualMachinePowerState
// that reports a timeout to the given Gomega, so that the caller can handle
// it.
func WaitForVirtualMachinePowerStateWithGomega(
	gm Gomega,
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, vmName string,
	expectedPowerState vmopv1.VirtualMachinePowerState) {
	GinkgoHelper()
	By(fmt.Sprintf("Waiting for VM %s/%s power state to reach %s", ns, vmName, expectedPowerState))
	gm.Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(vm.Status.PowerState).To(Equal(expectedPowerState))
	}, config.GetIntervals("default", "wait-virtual-machine-powerstate")...).WithContext(ctx).Should(Succeed(), "Timed out waiting for VirtualMachines %s PowerState to be updated to %s", vmName, expectedPowerState)
}

// diskPromotionAbsentTimeout is how long the DiskPromotionSynced condition must
// stay absent before WaitForVirtualMachineDiskPromotion skips the wait.
const diskPromotionAbsentTimeout = time.Minute

// WaitForVirtualMachineDiskPromotion waits for the VM to finish disk
// promotion, which is DiskPromotionSynced=True. When the supervisor supports
// AllDisksArePVCs, it also waits for UnmanagedVolumesRegistered=True, because
// the registration of a promoted disk starts only after the promotion.
//
// The promotion wait is skipped at once for PromoteDisksMode Disabled. It is
// also skipped when the VM has no DiskPromotionSynced condition for
// diskPromotionAbsentTimeout without a break. Only the disk promotion
// reconciler sets it, and it runs only when FastDeploy is enabled. A test cannot
// always tell if FastDeploy applies to a VM, and the VM controller writes the
// power state to etcd before the conditions. Thus, one read without the
// condition is not sufficient to skip the wait.
//
// VM Operator does not change the power state of a VM while a promotion task
// runs, and the registration that follows blocks it too. Call this after the
// VM is first powered on and before a test changes its power state, so the
// power state change is not delayed by minutes.
func WaitForVirtualMachineDiskPromotion(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, vmName string) {
	GinkgoHelper()
	By(fmt.Sprintf("Waiting for VM %s/%s to finish disk promotion", ns, vmName))
	registration := config.SupervisorCapabilities[consts.AllDisksArePVCapabilityName]
	var absentSince time.Time
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred())
		if vm.Spec.PromoteDisksMode == vmopv1.VirtualMachinePromoteDisksModeDisabled {
			// The disk promotion reconciler does not promote disks and
			// removes the condition.
		} else if c := meta.FindStatusCondition(vm.GetConditions(), vmopv1.VirtualMachineDiskPromotionSynced); c != nil {
			absentSince = time.Time{}
			g.Expect(c.Status).To(Equal(metav1.ConditionTrue),
				"disk promotion has not finished: %s: %s", c.Reason, c.Message)
		} else {
			if absentSince.IsZero() {
				absentSince = time.Now()
			}
			g.Expect(time.Since(absentSince)).To(BeNumerically(">=", diskPromotionAbsentTimeout),
				"condition %s is not set yet", vmopv1.VirtualMachineDiskPromotionSynced)
		}
		if registration {
			g.Expect(meta.FindStatusCondition(vm.GetConditions(), consts.VMUnmanagedVolumesRegisteredCondition)).To(
				HaveField("Status", metav1.ConditionTrue), "unmanaged volumes are not registered")
		}
	}, config.GetIntervals("default", "wait-virtual-machine-disk-promotion")...).WithContext(ctx).Should(Succeed(),
		"Timed out waiting for VirtualMachine %s/%s to finish disk promotion", ns, vmName)
}

func WaitForLinuxPrepCustomizeNextPowerOnFalse(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, vmName string) {
	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(vm.Spec.Bootstrap).ToNot(BeNil())
		g.Expect(vm.Spec.Bootstrap.LinuxPrep).ToNot(BeNil())
		g.Expect(vm.Spec.Bootstrap.LinuxPrep.CustomizeAtNextPowerOn).To(HaveValue(BeFalse()))
	}, config.GetIntervals("default", "wait-virtual-machine-vmip")...).Should(Succeed(), "Timed out waiting for VirtualMachines %s LinuxPrep CustomizeNextPowerOn to be updated to be false", vmName)
}

func GetVirtualMachineMOID(ctx context.Context, client ctrlclient.Client, ns, vmName string) string {
	vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
	Expect(err).ShouldNot(HaveOccurred())
	Expect(vm.Status.UniqueID).ShouldNot(BeEmpty())

	return vm.Status.UniqueID
}

// GetVirtualMachineZone returns the zone the VirtualMachine was placed in.
// It does a single read with no retry and fails the spec if status.zone is
// empty, since the namespace resource pool is per-zone and cannot be resolved
// without it. Call it only after the VM has been placed.
func GetVirtualMachineZone(ctx context.Context, client ctrlclient.Client, ns, vmName string) string {
	vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
	Expect(err).ShouldNot(HaveOccurred())
	Expect(vm.Status.Zone).ShouldNot(BeEmpty(), "VM %s/%s has no status.zone", ns, vmName)

	return vm.Status.Zone
}

func GetVirtualMachineIP(ctx context.Context, client ctrlclient.Client, ns, vmName string) string {
	vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
	Expect(err).ShouldNot(HaveOccurred())

	if vm.Status.Network == nil {
		return ""
	}

	return vm.Status.Network.PrimaryIP4
}

func DeleteVirtualMachine(ctx context.Context, client ctrlclient.Client, ns, vmName string) {
	vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
	Expect(err).ShouldNot(HaveOccurred())
	Expect(client.Delete(ctx, vm)).Should(Succeed())
}

// DeleteVirtualMachineAndWait deletes the VirtualMachine and waits for it to
// be gone. It is a no-op if the VM does not exist, so it can be registered
// unconditionally in cleanup (e.g. via DeferCleanup).
func DeleteVirtualMachineAndWait(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) {
	vm, err := utils.GetVirtualMachine(ctx, client, ns, vmName)
	if apierrors.IsNotFound(err) {
		return
	}
	Expect(err).ToNot(HaveOccurred(), "failed to get VirtualMachine %s/%s", ns, vmName)
	Expect(client.Delete(ctx, vm)).To(Succeed(), "failed to delete VirtualMachine %s/%s", ns, vmName)
	WaitForVirtualMachineToBeDeleted(ctx, config, client, ns, vmName)
}

// DeleteSubnetOrSubnetSet deletes the Subnet or SubnetSet. It is a no-op if
// the object does not exist. The delete is retried because a network cannot
// be deleted until the SubnetPorts owned by a recently deleted VirtualMachine
// have been garbage-collected.
func DeleteSubnetOrSubnetSet(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, subnetName, kind string) {
	var getObj func() (ctrlclient.Object, error)

	switch kind {
	case "Subnet":
		getObj = func() (ctrlclient.Object, error) { return utils.GetSubnet(ctx, client, ns, subnetName) }
	case "SubnetSet":
		getObj = func() (ctrlclient.Object, error) { return utils.GetSubnetSet(ctx, client, ns, subnetName) }
	default:
		Expect(false).To(BeTrue(), "unsupported kind: %s", kind)
	}

	Eventually(func(g Gomega) {
		obj, err := getObj()
		if apierrors.IsNotFound(err) {
			return
		}

		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(client.Delete(ctx, obj)).To(Succeed())
	}, config.GetIntervals("default", "wait-subnet-deletion")...).Should(Succeed(), "Timed out deleting %s %s/%s", kind, ns, subnetName)
}

// DeleteSubnetOrSubnetSetAndWait deletes the Subnet or SubnetSet and waits
// for it to be gone. It is a no-op if the object does not exist, so it can be
// registered unconditionally in cleanup (e.g. via DeferCleanup).
func DeleteSubnetOrSubnetSetAndWait(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, subnetName, kind string) {
	DeleteSubnetOrSubnetSet(ctx, config, client, ns, subnetName, kind)
	WaitForSubnetOrSubnetSetToBeDeleted(ctx, config, client, ns, subnetName, kind)
}

// Utility function to get a image k8s name given its display name.
func WaitForVirtualMachineImageName(ctx context.Context, config *framework.Config,
	client ctrlclient.Client, namespace, imageDisplayName string) string {

	options := []ctrlclient.ListOption{ctrlclient.InNamespace(namespace)}
	var imageName string

	Eventually(func(g Gomega) {
		imgList, err := utils.ListVirtualMachineImagesWithOptions(ctx, client, options)
		g.Expect(err).ToNot(HaveOccurred(), "Failed to list VirtualMachineImages")

		for _, img := range imgList.Items {
			if img.Status.Name == imageDisplayName {
				imageName = img.Name
				return
			}
		}

		g.Expect(imageName).ToNot(BeEmpty(), "no VirtualMachineImage found with display name %s", imageDisplayName)
	}, config.GetIntervals("default", "wait-virtual-machine-image-creation")...).Should(Succeed(),
		"failed to find vm image with display name %s", imageDisplayName)

	return imageName
}

// Utility function to wait for a VMI to have its Status.Disks populated.
func WaitForVirtualMachineImageStatusDisks(ctx context.Context, config *framework.Config,
	client ctrlclient.Client, namespace, imageName string) {

	objKey := ctrlclient.ObjectKey{Name: imageName, Namespace: namespace}

	Eventually(func(g Gomega) {
		vmi := &vmopv1.VirtualMachineImage{}
		g.Expect(client.Get(ctx, objKey, vmi)).To(Succeed())
		g.Expect(vmi.Status.Disks).ToNot(BeEmpty())
	}, config.GetIntervals("default", "wait-virtual-machine-image-creation")...).Should(Succeed(),
		"failed to wait for vm image %s to have Status.Disks populated", imageName)
}

// WaitForOVFVirtualMachineImageReady waits for a namespace-scoped OVF VirtualMachineImage to
// have both Status.Disks and Status.ProviderContentVersion populated.
//
// Use this (instead of WaitForVirtualMachineImageStatusDisks) when the caller is about to create
// a VM from the image and FastDeploy is enabled: the validating webhook rejects VMs whose OVF
// image has an empty ProviderContentVersion. For Inventory-CL images (type=VM) ProviderContentVersion
// is never set by the controller, but the webhook already skips the check for non-OVF images,
// so WaitForVirtualMachineImageStatusDisks is sufficient there.
func WaitForOVFVirtualMachineImageReady(ctx context.Context, config *framework.Config,
	client ctrlclient.Client, namespace, imageName string, optSpec ...string) {

	spec := "default"
	if len(optSpec) > 0 && optSpec[0] != "" {
		spec = optSpec[0]
	}

	objKey := ctrlclient.ObjectKey{Name: imageName, Namespace: namespace}

	Eventually(func(g Gomega) {
		vmi := &vmopv1.VirtualMachineImage{}
		g.Expect(client.Get(ctx, objKey, vmi)).To(Succeed())
		g.Expect(vmi.Status.Disks).ToNot(BeEmpty())
		// ProviderContentVersion must be non-empty before the validating webhook
		// will allow a VM referencing this OVF image to be created.
		g.Expect(vmi.Status.ProviderContentVersion).ToNot(BeEmpty())
	}, config.GetIntervals(spec, "wait-virtual-machine-image-creation")...).Should(Succeed(),
		"failed to wait for OVF vm image %s to have Status.Disks and Status.ProviderContentVersion populated", imageName)
}

// Utility function to get a ClusterVirtualMachineImage k8s object's name by its display name.
func WaitForClusterVirtualMachineImageName(ctx context.Context, config *framework.Config,
	client ctrlclient.Client, imageDisplayName string) (string, error) {

	var cvmiName string

	Eventually(func(g Gomega) {
		cvmiList, err := utils.ListClusterVirtualMachineImages(ctx, client)
		g.Expect(err).ToNot(HaveOccurred(), "Failed to list ClusterVirtualMachineImages")

		for _, cvmiObj := range cvmiList.Items {
			if cvmiObj.Status.Name == imageDisplayName {
				cvmiName = cvmiObj.Name
				return
			}
		}

		g.Expect(cvmiName).ToNot(BeEmpty(), "no ClusterVirtualMachineImage found with display name %s", imageDisplayName)
	}, config.GetIntervals("default", "wait-virtual-machine-image-creation")...).Should(Succeed(),
		"failed to find cvmi by display name %s", imageDisplayName)

	return cvmiName, nil
}

func MemoryQuantityToMb(q resource.Quantity) int {
	return int(math.Ceil(float64(q.Value()) / float64(1024*1024)))
}

// VerifyVirtualMachinePublishRequestCondition waits until the expected condition is met on the VirtualMachinePublishRequest.
func VerifyVirtualMachinePublishRequestCondition(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, vmPubName string,
	expectedCondition metav1.Condition) {
	Eventually(func(g Gomega) {
		vmPub, err := utils.GetVirtualMachinePublishRequest(ctx, client, ns, vmPubName)
		g.Expect(err).ToNot(HaveOccurred())

		actualCondition := meta.FindStatusCondition(vmPub.GetConditions(), expectedCondition.Type)
		g.Expect(actualCondition).ToNot(BeNil())

		g.Expect(actualCondition.Status).Should(Equal(expectedCondition.Status))

		if actualCondition.Status == metav1.ConditionFalse {
			g.Expect(actualCondition.Reason).Should(Equal(expectedCondition.Reason))
		}
	}, config.GetIntervals("default", "wait-virtual-machine-publish-request-condition")...).Should(Succeed(), "Timed out waiting for Condition: %+v on VirtualMachinePublishRequest: %s", expectedCondition, vmPubName)
}

// VerifyVirtualMachinePublishRequestUploaded waits, on its own generous
// budget, until the VirtualMachinePublishRequest reports Uploaded=True.
// Publishing to an Inventory content library backs Uploaded by a vSphere
// CloneVM_Task cloning the source VM as a template, which can take far
// longer than the Complete condition that follows it (a fast, in-cluster
// VirtualMachineImage lookup). Waiting on Uploaded separately keeps that
// slow, VC-side clone from having to fit inside the same short budget used
// for Complete.
func WaitForVirtualMachinePublishRequestUploaded(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, vmPubName string) {
	Eventually(func(g Gomega) {
		vmPub, err := utils.GetVirtualMachinePublishRequest(ctx, client, ns, vmPubName)
		g.Expect(err).ToNot(HaveOccurred())

		actualCondition := meta.FindStatusCondition(vmPub.GetConditions(), vmopv1.VirtualMachinePublishRequestConditionUploaded)
		g.Expect(actualCondition).ToNot(BeNil())
		g.Expect(actualCondition.Status).Should(Equal(metav1.ConditionTrue))
	}, config.GetIntervals("default", "wait-virtual-machine-publish-request-upload-condition")...).Should(Succeed(), "Timed out waiting for Uploaded=True on VirtualMachinePublishRequest: %s", vmPubName)
}

// VerifyVirtualMachineGroupPublishRequestImagesUploaded waits, on the same
// generous budget as VerifyVirtualMachinePublishRequestUploaded, until every
// VirtualMachinePublishRequest child tracked in status.images reports
// Uploaded=True. Publishing to an Inventory content library backs Uploaded
// by a vSphere CloneVM_Task per VM, which can take far longer than the
// group's Complete condition that follows (a fast, in-cluster
// VirtualMachineImage lookup for each child). Waiting on Uploaded here keeps
// that slow, VC-side clone from having to fit inside the short budget used
// for Complete.
func WaitForVirtualMachineGroupPublishRequestImagesUploaded(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, name string) {
	Eventually(func(g Gomega) {
		vmGroupPub, err := utils.GetVirtualMachineGroupPublishRequest(ctx, client, ns, name)
		g.Expect(err).ToNot(HaveOccurred())

		g.Expect(vmGroupPub.Status.Images).ToNot(BeEmpty())
		for _, image := range vmGroupPub.Status.Images {
			actualCondition := meta.FindStatusCondition(image.Conditions, vmopv1.VirtualMachinePublishRequestConditionUploaded)
			g.Expect(actualCondition).ToNot(BeNil(), "no Uploaded condition yet for %s", image.PublishRequestName)
			g.Expect(actualCondition.Status).Should(Equal(metav1.ConditionTrue), "Uploaded not true yet for %s", image.PublishRequestName)
		}
	}, config.GetIntervals("default", "wait-virtual-machine-publish-request-upload-condition")...).Should(Succeed(),
		"Timed out waiting for Uploaded=True on all VirtualMachineGroupPublishRequest images: %s", name)
}

// VerifyVirtualMachineGroupPublishRequestCompleted waits until the completed condition is true.
func VerifyVirtualMachineGroupPublishRequestCompleted(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, name string) {
	var lastConditions []metav1.Condition

	Eventually(func(g Gomega) {
		vmGroupPub, err := utils.GetVirtualMachineGroupPublishRequest(ctx, client, ns, name)
		g.Expect(err).ToNot(HaveOccurred())

		if matched, _ := ConsistOf(lastConditions).Match(vmGroupPub.Status.Conditions); !matched {
			lastConditions = vmGroupPub.Status.Conditions
			e2eframework.Logf("VirtualMachineGroupPublishRequest %s Conditions: %v", name, lastConditions)
		}

		completeCondition := meta.FindStatusCondition(vmGroupPub.Status.Conditions,
			vmopv1.VirtualMachineGroupPublishRequestConditionComplete)
		g.Expect(completeCondition).ToNot(BeNil(),
			"VirtualMachineGroupPublishRequest %s has no Complete condition yet", name)
		g.Expect(completeCondition.Status).To(Equal(metav1.ConditionTrue),
			"Complete condition is %s: %s", completeCondition.Status, completeCondition.Message)
	}, config.GetIntervals("default", "wait-virtual-machine-group-publish-request-condition")...).Should(Succeed(),
		"Timed out waiting for VirtualMachineGroupPublishRequest to be completed")
}

func VerifyVirtualMachineGroupPublishRequestDeleted(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, name string) {
	Eventually(func(g Gomega) {
		_, err := utils.GetVirtualMachineGroupPublishRequest(ctx, client, ns, name)
		g.Expect(err).To(HaveOccurred())
		g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
	}, config.GetIntervals("default", "wait-virtual-machine-group-publish-request-deletion")...).Should(Succeed(),
		"Timed out waiting for VirtualMachineGroupPublishRequest to be deleted")
}

func VerifyVirtualMachineGroupLinked(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, name string,
	expectedMembers sets.Set[vmopv1.GroupMember]) {
	e2eframework.Logf("%s expected members: %v", name, expectedMembers)

	var lastActualMembers sets.Set[vmopv1.GroupMember]

	Eventually(func(g Gomega) {
		vmGroup, err := utils.GetVirtualMachineGroup(ctx, client, ns, name)
		g.Expect(err).ToNot(HaveOccurred())

		actualMembers := make(sets.Set[vmopv1.GroupMember])

		for _, member := range vmGroup.Status.Members {
			for _, condition := range member.Conditions {
				if condition.Type == vmopv1.VirtualMachineGroupMemberConditionGroupLinked &&
					condition.Status == metav1.ConditionTrue {
					actualMembers.Insert(vmopv1.GroupMember{
						Name: member.Name,
						Kind: member.Kind,
					})

					break
				}
			}
		}

		if !reflect.DeepEqual(lastActualMembers, actualMembers) {
			lastActualMembers = actualMembers
			e2eframework.Logf("%s actual members: %v", name, lastActualMembers)
		}

		g.Expect(actualMembers.Equal(expectedMembers)).To(BeTrue(),
			"actual members %v do not match expected members %v", actualMembers, expectedMembers)
	}, config.GetIntervals("default", "wait-virtual-machine-group-condition-update")...).Should(Succeed(),
		"Timed out waiting for VirtualMachineGroup to have expected members with group linked condition")
}

func VerifyWebConsoleRequestStatus(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, webconsoleName string) {
	By("Verify that WebConsoleRequest populates Proxy Address in Status")
	Eventually(func(g Gomega) {
		webconsole, err := utils.GetVWebConsoleRequest(ctx, client, ns, webconsoleName)
		g.Expect(err).ToNot(HaveOccurred())

		actualStatusProxyAddr := webconsole.Status.ProxyAddr
		g.Expect(actualStatusProxyAddr).ToNot(BeNil())
	}, config.GetIntervals("default", "wait-virtual-machine-web-console-request-creation")...).Should(Succeed(), "Timed out waiting for WebConsoleRequest %s Status to populate proxy addr", webconsoleName)
}

func VerifyVirtualMachineWebConsoleRequestStatus(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmWebconsoleName string) {
	By("Verify that VirtualMachineWebConsoleRequest populates Proxy Address in Status")
	Eventually(func(g Gomega) {
		vmWebconsole, err := utils.GetVirtualMachineWebConsoleRequest(ctx, client, ns, vmWebconsoleName)
		g.Expect(err).ToNot(HaveOccurred())

		actualStatusProxyAddr := vmWebconsole.Status.ProxyAddr
		g.Expect(actualStatusProxyAddr).ToNot(BeNil())
	}, config.GetIntervals("default", "wait-virtual-machine-web-console-request-creation")...).Should(Succeed(), "Timed out waiting for VirtualMachineWebConsoleRequest %s Status to populate proxy addr", vmWebconsoleName)
}

func DeleteVirtualMachinePublishRequest(ctx context.Context, client ctrlclient.Client, ns, vmPubName string) {
	vmPub, err := utils.GetVirtualMachinePublishRequest(ctx, client, ns, vmPubName)
	if apierrors.IsNotFound(err) {
		return
	}
	Expect(err).ToNot(HaveOccurred())
	Expect(client.Delete(ctx, vmPub)).To(Succeed())
}

func WaitForVirtualMachinePublishRequestToBeDeleted(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmPubName string) {
	Eventually(func(g Gomega) {
		_, err := utils.GetVirtualMachinePublishRequest(ctx, client, ns, vmPubName)
		g.Expect(err).To(HaveOccurred())
		g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
	}, config.GetIntervals("default", "wait-virtual-machine-publish-request-deletion")...).Should(Succeed(), "Timed out waiting for VirtualMachinePublishRequest %s to be deleted", vmPubName)
}

func GetVirtualMachinePublishRequestSourceName(ctx context.Context, config *config.E2EConfig, svClusterClient ctrlclient.Client, ns, vmPubName string) (string, error) {
	var vmPubSourceName string

	Eventually(func(g Gomega) {
		vmPub, err := utils.GetVirtualMachinePublishRequest(ctx, svClusterClient, ns, vmPubName)
		g.Expect(err).ToNot(HaveOccurred())

		vmPubStatusSourceRef := vmPub.Status.SourceRef
		g.Expect(vmPubStatusSourceRef).ToNot(BeNil())

		vmPubSourceName = vmPub.Status.SourceRef.Name
		g.Expect(vmPubSourceName).ToNot(BeEmpty())
	}, config.GetIntervals("default", "wait-virtual-machine-publish-request-condition")...).Should(Succeed(), "failed to get vmpub %s source name", vmPubName)

	return vmPubSourceName, nil
}

// GetVirtualMachinePublishRequestImageName returns the name of the
// VirtualMachineImage realized from the item the publish request uploaded,
// as recorded in status.imageName. The controller sets this by matching the
// image's providerItemID to the uploaded item's ID, so unlike a lookup by
// display name it cannot resolve to another image that shares the target
// item name, e.g. an item published to a different library by an earlier spec.
func GetVirtualMachinePublishRequestImageName(ctx context.Context, config *config.E2EConfig, svClusterClient ctrlclient.Client, ns, vmPubName string) string {
	var imageName string

	Eventually(func(g Gomega) {
		vmPub, err := utils.GetVirtualMachinePublishRequest(ctx, svClusterClient, ns, vmPubName)
		g.Expect(err).ToNot(HaveOccurred())

		imageName = vmPub.Status.ImageName
		g.Expect(imageName).ToNot(BeEmpty())
	}, config.GetIntervals("default", "wait-virtual-machine-publish-request-condition")...).Should(Succeed(), "failed to get vmpub %s image name", vmPubName)

	return imageName
}

func GetVirtualMachinePublishRequestTargetItemName(ctx context.Context, config *config.E2EConfig, svClusterClient ctrlclient.Client, ns, vmPubName string) (string, error) {
	var vmPubTargetItemName string

	Eventually(func(g Gomega) {
		vmPub, err := utils.GetVirtualMachinePublishRequest(ctx, svClusterClient, ns, vmPubName)
		g.Expect(err).ToNot(HaveOccurred())

		vmPubStatusTargetRef := vmPub.Status.TargetRef
		g.Expect(vmPubStatusTargetRef).ToNot(BeNil())

		vmPubTargetItemName = vmPub.Status.TargetRef.Item.Name
		g.Expect(vmPubTargetItemName).ToNot(BeEmpty())
	}, config.GetIntervals("default", "wait-virtual-machine-publish-request-condition")...).Should(Succeed(), "failed to get vmpub %s target item name", vmPubName)

	return vmPubTargetItemName, nil
}

// listVDSNetworkProviderInfo returns the NetworkProviderInfo entries for the
// Net-Operator NetworkInterface owned by the given VM in a VDS topology.
func listVDSNetworkProviderInfo(ctx context.Context, client ctrlclient.Client, ns, vmName string) ([]NetworkProviderInfo, error) {
	networkIfList := &netopv1alpha1.NetworkInterfaceList{}
	if err := client.List(ctx, networkIfList, ctrlclient.InNamespace(ns)); err != nil {
		return nil, err
	}

	if len(networkIfList.Items) == 0 {
		return nil, fmt.Errorf("no NetworkInterfaces found in namespace %s", ns)
	}

	for _, networkIf := range networkIfList.Items {
		for _, ownerRef := range networkIf.OwnerReferences {
			if ownerRef.Kind == virtualMachineKind && ownerRef.Name == vmName {
				if len(networkIf.Status.IPConfigs) == 0 {
					return nil, fmt.Errorf("no IPConfigs found for NetworkInterface %s", networkIf.Name)
				}

				res := make([]NetworkProviderInfo, len(networkIf.Status.IPConfigs))
				for i, ipConfig := range networkIf.Status.IPConfigs {
					res[i] = NetworkProviderInfo{
						NetworkType: consts.VDSNetworkType,
						IPv4:        ipConfig.IP,
						SubnetMask:  ipConfig.SubnetMask,
						Gateway:     ipConfig.Gateway,
					}
				}

				return res, nil
			}
		}
	}

	return nil, fmt.Errorf("no NetworkInterface found for VirtualMachine %s", vmName)
}

// listNSXVirtualNetworkIfProviderInfo returns the NetworkProviderInfo entries
// for the NCP VirtualNetworkInterface owned by the given VM in an NSX (non-VPC)
// topology.
func listNSXVirtualNetworkIfProviderInfo(ctx context.Context, client ctrlclient.Client, ns, vmName string) ([]NetworkProviderInfo, error) {
	vnetIfList := &ncpv1alpha1.VirtualNetworkInterfaceList{}
	if err := client.List(ctx, vnetIfList, ctrlclient.InNamespace(ns)); err != nil {
		return nil, err
	}

	if len(vnetIfList.Items) == 0 {
		return nil, fmt.Errorf("no VirtualNetworkInterfaces found in namespace %s", ns)
	}

	for _, vnetIf := range vnetIfList.Items {
		for _, ownerRef := range vnetIf.OwnerReferences {
			if ownerRef.Kind == virtualMachineKind && ownerRef.Name == vmName {
				if len(vnetIf.Status.IPAddresses) == 0 {
					return nil, fmt.Errorf("no IPAddresses found for VirtualNetworkInterface %s", vnetIf.Name)
				}

				res := make([]NetworkProviderInfo, len(vnetIf.Status.IPAddresses))
				for i, ipAddr := range vnetIf.Status.IPAddresses {
					res[i] = NetworkProviderInfo{
						NetworkType: consts.NSXNetworkType,
						IPv4:        ipAddr.IP,
						SubnetMask:  ipAddr.SubnetMask,
						Gateway:     ipAddr.Gateway,
					}
				}

				return res, nil
			}
		}
	}

	return nil, fmt.Errorf("no VirtualNetworkInterface found for VirtualMachine %s", vmName)
}

// listSubnetPortProviderInfo returns the NetworkProviderInfo entries for the
// NSX Operator SubnetPort owned by the given VM in a VPC topology.
func listSubnetPortProviderInfo(ctx context.Context, client ctrlclient.Client, ns, vmName string) ([]NetworkProviderInfo, error) {
	subnetPortList := &vpcv1alpha1.SubnetPortList{}
	if err := client.List(ctx, subnetPortList, ctrlclient.InNamespace(ns)); err != nil {
		return nil, err
	}

	if len(subnetPortList.Items) == 0 {
		return nil, fmt.Errorf("no SubnetPort found in namespace %s", ns)
	}

	for _, subnetPort := range subnetPortList.Items {
		for _, ownerRef := range subnetPort.OwnerReferences {
			if ownerRef.Kind == virtualMachineKind && ownerRef.Name == vmName {
				if len(subnetPort.Status.NetworkInterfaceConfig.IPAddresses) == 0 {
					return nil, fmt.Errorf("no IPAddresses found for SubnetPort %s", subnetPort.Name)
				}

				// Note SubnetPort provides IPAddress with CIDR format.
				res := make([]NetworkProviderInfo, len(subnetPort.Status.NetworkInterfaceConfig.IPAddresses))
				for i, ipAddr := range subnetPort.Status.NetworkInterfaceConfig.IPAddresses {
					ip, ipNet, err := net.ParseCIDR(ipAddr.IPAddress)
					if err != nil || ipNet == nil {
						return nil, fmt.Errorf("failed to parse CIDR from SubnetPort IPAddress %s", ipAddr.IPAddress)
					}

					res[i] = NetworkProviderInfo{
						NetworkType: consts.VPCNetworkType,
						IPv4:        ip.String(),
						SubnetMask:  net.IP(ipNet.Mask).String(),
						Gateway:     ipAddr.Gateway,
					}
				}

				return res, nil
			}
		}
	}

	return nil, fmt.Errorf("no SubnetPort found for VirtualMachine %s", vmName)
}

// GetVirtualMachineNetworkProviderIP returns the IP address of the network provider for the given VM.
// For VDS topology, it returns the IP address of the network interface from net-operator.
// For NSX topology, it returns the IP address of the virtual network interface from ncp.
// For VPC topology, it returns the IP address of the subnetport from nsx operator.
//
// This does a single read with no retry; use WaitForVMNetworkProviderInfo if
// the network provider object may not exist yet.
func GetVirtualMachineNetworkProviderIP(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) string {
	if framework.NetworkTopologyIs(config.InfraConfig.NetworkingTopology, consts.VDS) {
		By("Getting VM network provider IP from Net-Operator's networkinterfaces in VDS")

		infos, err := listVDSNetworkProviderInfo(ctx, client, ns, vmName)
		Expect(err).ToNot(HaveOccurred())

		return infos[0].IPv4
	}

	if framework.NetworkTopologyIs(config.InfraConfig.NetworkingTopology, consts.NSX) {
		if IsNetworkNsxtVPC(ctx, client, config) {
			By("Getting VM network provider IP from NSX Operator's SubnetPort in NSX")

			infos, err := listSubnetPortProviderInfo(ctx, client, ns, vmName)
			Expect(err).ToNot(HaveOccurred())

			return infos[0].IPv4
		}

		By("Getting VM network provider IP from NCP's VirtualNetworkInterfaces in NSX")

		infos, err := listNSXVirtualNetworkIfProviderInfo(ctx, client, ns, vmName)
		Expect(err).ToNot(HaveOccurred())

		return infos[0].IPv4
	}

	return ""
}

func waitForVDSNetworkIf(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) []NetworkProviderInfo {
	var res []NetworkProviderInfo

	Eventually(func() error {
		var err error
		res, err = listVDSNetworkProviderInfo(ctx, client, ns, vmName)
		return err
	}, config.GetIntervals("default", "wait-virtual-machine-vmip")...).Should(Succeed())

	return res
}

func waitForNSXVirtualNetworkIf(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) []NetworkProviderInfo {
	var res []NetworkProviderInfo

	Eventually(func() error {
		var err error
		res, err = listNSXVirtualNetworkIfProviderInfo(ctx, client, ns, vmName)
		return err
	}, config.GetIntervals("default", "wait-virtual-machine-vmip")...).Should(Succeed())

	return res
}

func waitForSubnetPort(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) []NetworkProviderInfo {
	var res []NetworkProviderInfo

	Eventually(func() error {
		var err error
		res, err = listSubnetPortProviderInfo(ctx, client, ns, vmName)
		return err
	}, config.GetIntervals("default", "wait-virtual-machine-vmip")...).Should(Succeed())

	return res
}

// WaitForVMNetworkProviderInfo waits for the network provider (NetworkInterface in VDS, VirtualNetworkInterface in NSX, Subnetport in VPC)
// to be created and contain the network information for the given VM.
func WaitForVMNetworkProviderInfo(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, vmName string) []NetworkProviderInfo {
	var res []NetworkProviderInfo

	if framework.NetworkTopologyIs(config.InfraConfig.NetworkingTopology, consts.VDS) {
		By("Getting VM network provider IP from Net-Operator's networkinterfaces in VDS")

		res = waitForVDSNetworkIf(ctx, config, client, ns, vmName)
	} else if framework.NetworkTopologyIs(config.InfraConfig.NetworkingTopology, consts.NSX) {
		if IsNetworkNsxtVPC(ctx, client, config) {
			By("Getting VM network provider IP from NSX Operator's SubnetPort in NSX")

			res = waitForSubnetPort(ctx, config, client, ns, vmName)
		} else {
			By("Getting VM network provider IP from NCP's VirtualNetworkInterfaces in NSX")

			res = waitForNSXVirtualNetworkIf(ctx, config, client, ns, vmName)
		}
	}

	return res
}

func WaitOnVirtualMachineGroupCondition(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, groupName string,
	expectedCondition metav1.Condition) {
	Eventually(func(g Gomega) {
		vmg, err := utils.GetVirtualMachineGroup(ctx, client, ns, groupName)
		g.Expect(err).ToNot(HaveOccurred())

		c := meta.FindStatusCondition(vmg.Status.Conditions, expectedCondition.Type)
		g.Expect(c).ToNot(BeNil())
		g.Expect(c.Status).Should(Equal(expectedCondition.Status))

		if expectedCondition.Reason != "" {
			g.Expect(c.Reason).Should(Equal(expectedCondition.Reason))
		}
	}, config.GetIntervals("default", "wait-virtual-machine-group-condition-update")...).Should(Succeed(), "Timed out waiting for Condition: %+v on VirtualMachineGroup: %q", expectedCondition, groupName)
}

func WaitOnVirtualMachineGroupMemberCondition(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, groupName, memberName, memberKind string,
	expectedCondition metav1.Condition) {
	Eventually(func(g Gomega) {
		vmg, err := utils.GetVirtualMachineGroup(ctx, client, ns, groupName)
		g.Expect(err).ToNot(HaveOccurred())

		var member *vmopv1.VirtualMachineGroupMemberStatus
		for i := range vmg.Status.Members {
			if vmg.Status.Members[i].Name == memberName && vmg.Status.Members[i].Kind == memberKind {
				member = &vmg.Status.Members[i]
				break
			}
		}
		g.Expect(member).ToNot(BeNil(), "member %s/%s not found in VirtualMachineGroup %s", memberKind, memberName, groupName)

		c := meta.FindStatusCondition(member.Conditions, expectedCondition.Type)
		g.Expect(c).ToNot(BeNil(), "condition type %s not found for member %s/%s in VirtualMachineGroup %s", expectedCondition.Type, memberKind, memberName, groupName)
		g.Expect(c.Status).Should(Equal(expectedCondition.Status))

		if expectedCondition.Reason != "" {
			g.Expect(c.Reason).Should(Equal(expectedCondition.Reason))
		}
	}, config.GetIntervals("default", "wait-virtual-machine-group-condition-update")...).Should(Succeed(), "Timed out waiting for member %s/%s condition: %+v on VirtualMachineGroup: %s", memberKind, memberName, expectedCondition, groupName)
}

func WaitForVirtualMachineGroupToBeDeleted(ctx context.Context, config *config.E2EConfig, client ctrlclient.Client, ns, groupName string) {
	Eventually(func(g Gomega) {
		_, err := utils.GetVirtualMachineGroup(ctx, client, ns, groupName)
		g.Expect(err).To(HaveOccurred())
		g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
	}, config.GetIntervals("default", "wait-virtual-machine-group-deletion")...).Should(Succeed(), "Timed out waiting for VirtualMachineGroup %s to be deleted", groupName)
}

func VerifyVirtualMachineSnapshotCondition(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, name string,
	powerState vmopv1.VirtualMachinePowerState,
	quiesced bool,
	children []vmopv1.VirtualMachineSnapshotReference,
) {
	GinkgoHelper()

	var lastConditions []metav1.Condition
	Eventually(func(g Gomega) {
		vmSnapshot, err := utils.GetVirtualMachineSnapshot(ctx, client, ns, name)
		g.Expect(err).ToNot(HaveOccurred())

		if !reflect.DeepEqual(lastConditions, vmSnapshot.Status.Conditions) {
			e2eframework.Logf("VirtualMachineSnapshot %s Conditions changed: %v", name, vmSnapshot.Status.Conditions)
			lastConditions = vmSnapshot.Status.Conditions
		}

		readyCondition := meta.FindStatusCondition(vmSnapshot.Status.Conditions, vmopv1.VirtualMachineSnapshotReadyCondition)
		g.Expect(readyCondition).ToNot(BeNil())
		g.Expect(readyCondition.Status).To(Equal(metav1.ConditionTrue))
	}, config.GetIntervals("default", "wait-virtual-machine-snapshot-condition")...).Should(Succeed(),
		"Timed out waiting for VirtualMachineSnapshot to be ready, current conditions: %v", lastConditions)

	Eventually(func(g Gomega) {
		vmSnapshot, err := utils.GetVirtualMachineSnapshot(ctx, client, ns, name)
		g.Expect(err).To(Succeed())
		g.Expect(vmSnapshot.Status.UniqueID).NotTo(BeEmpty())
		g.Expect(vmSnapshot.Status.PowerState).To(Equal(powerState),
			"PowerState is not equal to %v", powerState)
		g.Expect(vmSnapshot.Status.Quiesced).To(Equal(quiesced),
			"Quiesced is not equal to %v", quiesced)
		g.Expect(vmSnapshot.Status.Children).To(HaveLen(len(children)),
			"Children is not equal to %v", children)
		g.Expect(vmSnapshot.Status.Children).To(ConsistOf(children),
			"Children is not equal to %v", children)
		g.Expect(vmSnapshot.Status.Storage).NotTo(BeNil(), "Storage is nil")
		g.Expect(vmSnapshot.Status.Storage.Used).NotTo(BeNil(), "Used is nil")
		g.Expect(vmSnapshot.Status.Storage.Requested).NotTo(BeNil(), "Requested is nil")
	}, config.GetIntervals("default", "wait-virtual-machine-snapshot-condition")...).Should(Succeed(),
		"Timed out waiting for VirtualMachineSnapshot's condition")
}

func VerifySnapshotStatusOnVirtualMachine(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, name string,
	currentSnapshot *vmopv1.VirtualMachineSnapshotReference,
	rootSnapshots []vmopv1.VirtualMachineSnapshotReference,
	powerState vmopv1.VirtualMachinePowerState,
) {
	GinkgoHelper()

	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, name)
		g.Expect(err).To(Succeed())
		g.Expect(vm.Spec.CurrentSnapshotName).To(BeEmpty(),
			"spec.CurrentSnapshotName should be empty")
		g.Expect(vm.Status.CurrentSnapshot).To(Equal(currentSnapshot),
			"CurrentSnapshot is not equal to %v", currentSnapshot)
		g.Expect(vm.Status.RootSnapshots).To(HaveLen(len(rootSnapshots)),
			"RootSnapshots's length is not equal to %v", len(rootSnapshots))
		g.Expect(vm.Status.RootSnapshots).To(ConsistOf(rootSnapshots),
			"RootSnapshots is not equal to %v", rootSnapshots)
		g.Expect(vm.Status.PowerState).To(Equal(powerState),
			"PowerState is not equal to %v", powerState)
	}, config.GetIntervals("default", "wait-virtual-machine-snapshot-related-resource")...).Should(Succeed(),
		"Timed out waiting for VirtualMachineSnapshot's related resource")
}

func VerifyVirtualMachineRestartMode(
	ctx context.Context,
	config *config.E2EConfig,
	client ctrlclient.Client,
	ns, name string,
	restartMode vmopv1.VirtualMachinePowerOpMode,
) {
	GinkgoHelper()

	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, client, ns, name)
		g.Expect(err).To(Succeed())
		g.Expect(vm.Spec.RestartMode).To(Equal(restartMode))
	}, config.GetIntervals("default", "wait-virtual-machine-snapshot-related-resource")...).Should(Succeed(),
		"Timed out waiting for restart mode of VM")
}

func VerifyVMSnapshotDeletion(
	ctx context.Context,
	client ctrlclient.Client,
	vmSvcE2EConfig *config.E2EConfig,
	params manifestbuilders.VirtualMachineSnapshotParams,
) {
	GinkgoHelper()

	Eventually(func(g Gomega) {
		_, err := utils.GetVirtualMachineSnapshot(ctx, client, params.Namespace, params.Name)
		g.Expect(err).To(HaveOccurred())
		g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
	}, vmSvcE2EConfig.GetIntervals("default", "wait-virtual-machine-snapshot-deletion")...).Should(Succeed(),
		"Timed out waiting for VirtualMachineSnapshot to be deleted")
}

func VerifyVMSnapshotQuotaUsage(
	ctx context.Context,
	client ctrlclient.Client,
	vmSvcE2EConfig *config.E2EConfig,
	ns string,
	spuName string,
	snapshots ...string,
) {
	GinkgoHelper()

	Eventually(func(g Gomega) {
		usageTotal := resource.NewQuantity(0, resource.BinarySI)

		for _, snapshot := range snapshots {
			snapshotCR, err := utils.GetVirtualMachineSnapshot(ctx, client, ns, snapshot)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(snapshotCR.Status).NotTo(BeNil())
			g.Expect(snapshotCR.Status.Storage).NotTo(BeNil())
			g.Expect(snapshotCR.Status.Storage.Used).NotTo(BeNil())
			usageTotal.Add(*snapshotCR.Status.Storage.Used)
		}

		storagePolicyUsage, err := utils.GetStoragePolicyUsage(ctx, client, ns, spuName)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(storagePolicyUsage.Status.ResourceTypeLevelQuotaUsage.Used.Value()).To(Equal(usageTotal.Value()),
			"expect StoragePolicyUsage %s to have correct used capacity", spuName)
	}, vmSvcE2EConfig.GetIntervals("default", "wait-virtual-machine-snapshot-quota-usage")...).Should(Succeed(),
		"Timed out waiting for StoragePolicyUsage %s to reflect snapshot quota usage", spuName)
}

func EnsureVMSnapshotDeleted(
	ctx context.Context,
	client ctrlclient.Client,
	vmSvcE2EConfig *config.E2EConfig,
	params manifestbuilders.VirtualMachineSnapshotParams,
) {
	GinkgoHelper()

	e2eframework.Logf("Delete VirtualMachineSnapshot: %s/%s", params.Namespace, params.Name)
	Eventually(func(g Gomega) {
		err := utils.DeleteVirtualMachineSnapshot(ctx, client, params.Namespace, params.Name)
		g.Expect(err).To(HaveOccurred())
		g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
	}, vmSvcE2EConfig.GetIntervals("default", "wait-virtual-machine-snapshot-deletion")...).Should(Succeed(),
		"Timed out waiting for VirtualMachineSnapshot to be deleted")
}

func VerifyVMDeleted(
	ctx context.Context,
	client ctrlclient.Client,
	vmSvcE2EConfig *config.E2EConfig,
	ns, name string) {
	Eventually(func(g Gomega) {
		err := utils.DeleteVirtualMachine(ctx, client, ns, name)
		g.Expect(err).To(HaveOccurred())
		g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
	}, vmSvcE2EConfig.GetIntervals("default", "wait-virtual-machine-deletion")...).Should(Succeed(),
		"Timed out waiting for VirtualMachine to be deleted")
}

// EventuallyBootDiskStoragePolicyMatchesVMStorageClass polls until the boot
// disk identified in vm.Status.Volumes has a vSphere storage profile whose
// corresponding Kubernetes StorageClass name matches vm.Spec.StorageClass.
//
// Boot disk identification uses FindBootDiskVolumeStatus (Classic → non-
// removable spec entry → first spec entry).  The profile is resolved via PBM
// QueryAssociatedProfiles using the disk's backing UUID and the VM's MoID
// (status.uniqueID).  The profile ID is then mapped to a StorageClass name
// via the "storagePolicyID" parameter on StorageClass objects in the cluster.
//
// The caller must supply an authenticated vimClient (vim25.Client) so that
// this helper can reach vSphere without establishing its own connection.
func EventuallyBootDiskStoragePolicyMatchesVMStorageClass(
	ctx context.Context,
	vmSvcE2EConfig *config.E2EConfig,
	vimClient *vim25.Client,
	k8sClient ctrlclient.Client,
	namespace, name string,
) {
	GinkgoHelper()

	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, k8sClient, namespace, name)
		g.Expect(err).NotTo(HaveOccurred())

		g.Expect(vm.Spec.StorageClass).NotTo(BeEmpty(),
			"VirtualMachine %s/%s must set spec.storageClass for boot disk assertion",
			namespace, name)

		g.Expect(vm.Status.UniqueID).NotTo(BeEmpty(),
			"VirtualMachine %s/%s has no status.uniqueID yet; VM may not be powered on",
			namespace, name)

		boot := utils.FindBootDiskVolumeStatus(vm)
		g.Expect(boot).NotTo(BeNil(),
			"no boot disk found in status.volumes for VirtualMachine %s/%s", namespace, name)

		if boot.Type == vmopv1.VolumeTypeManaged {
			g.Expect(boot.DiskUUID).NotTo(BeEmpty(),
				"boot disk %q in VirtualMachine %s/%s has no diskUUID yet", boot.Name, namespace, name)
		}

		scName, err := utils.StorageClassNameForBootDisk(
			ctx, vimClient, k8sClient, vm, boot)
		g.Expect(err).NotTo(HaveOccurred(),
			"StorageClassNameForBootDisk failed for boot disk %q on VirtualMachine %s/%s",
			boot.Name, namespace, name)

		g.Expect(scName).To(Equal(vm.Spec.StorageClass),
			"boot disk %q storage policy StorageClass %q does not match spec.storageClass %q on VirtualMachine %s/%s",
			boot.Name, scName, vm.Spec.StorageClass, namespace, name)
	}, vmSvcE2EConfig.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed(),
		"Timed out waiting for boot disk storage policy to match spec.storageClass on VirtualMachine %s/%s", namespace, name)
}

// EventuallyBootDiskCapacityMatches polls until the boot disk capacity agrees
// in all three places: the vCenter virtual disk, the boot disk PVC's
// spec.resources.requests.storage, and the PV bound to the PVC
// (status.capacity). The boot disk PVC must be Bound. The VM can be powered
// on or off.
//
// Only call this when the AllDisksArePVCs capability is enabled.
func EventuallyBootDiskCapacityMatches(
	ctx context.Context,
	vmSvcE2EConfig *config.E2EConfig,
	vimClient *vim25.Client,
	k8sClient ctrlclient.Client,
	namespace, name string,
	expected resource.Quantity,
) {
	GinkgoHelper()

	Eventually(func(g Gomega) {
		vm, err := utils.GetVirtualMachine(ctx, k8sClient, namespace, name)
		g.Expect(err).NotTo(HaveOccurred())

		g.Expect(vm.Status.UniqueID).NotTo(BeEmpty())

		bootVol := findBootDiskVolume(vm.Spec.Volumes)
		g.Expect(bootVol).NotTo(BeNil(), "boot disk volume not found in spec.volumes")
		g.Expect(bootVol.PersistentVolumeClaim).NotTo(BeNil())
		g.Expect(bootVol.PersistentVolumeClaim.ClaimName).NotTo(BeEmpty())

		var boot *vmopv1.VirtualMachineVolumeStatus
		for i := range vm.Status.Volumes {
			if vm.Status.Volumes[i].Name == bootVol.Name {
				boot = &vm.Status.Volumes[i]
				break
			}
		}
		g.Expect(boot).NotTo(BeNil(), "boot disk %q not found in status.volumes", bootVol.Name)
		g.Expect(boot.DiskUUID).NotTo(BeEmpty())

		// The PVC requests the expected size and is bound to a PV of that size.
		var pvc corev1.PersistentVolumeClaim
		g.Expect(k8sClient.Get(ctx, ctrlclient.ObjectKey{
			Namespace: namespace,
			Name:      bootVol.PersistentVolumeClaim.ClaimName,
		}, &pvc)).To(Succeed())
		g.Expect(pvc.Status.Phase).To(Equal(corev1.ClaimBound))
		requested := pvc.Spec.Resources.Requests[corev1.ResourceStorage]
		g.Expect(requested.Cmp(expected)).To(BeZero(),
			"boot disk PVC requests %s, expected %s", requested.String(), expected.String())
		capacity := pvc.Status.Capacity[corev1.ResourceStorage]
		g.Expect(capacity.Cmp(expected)).To(BeZero(),
			"boot disk PVC capacity is %s, expected %s", capacity.String(), expected.String())

		// The vCenter disk has the expected size.
		var moVM mo.VirtualMachine
		vcVM := object.NewVirtualMachine(vimClient, vimtypes.ManagedObjectReference{
			Type:  "VirtualMachine",
			Value: vm.Status.UniqueID,
		})
		g.Expect(vcVM.Properties(ctx, vcVM.Reference(), []string{"config.hardware.device"}, &moVM)).To(Succeed())
		g.Expect(moVM.Config).NotTo(BeNil())

		var found bool
		for _, d := range moVM.Config.Hardware.Device {
			disk, ok := d.(*vimtypes.VirtualDisk)
			if !ok {
				continue
			}
			if !strings.EqualFold(utils.VirtualDiskBackingUUID(disk), boot.DiskUUID) {
				continue
			}
			found = true
			g.Expect(disk.CapacityInBytes).To(Equal(expected.Value()),
				"vCenter boot disk capacity is %d bytes, expected %d", disk.CapacityInBytes, expected.Value())
			if b, ok := disk.Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo); ok {
				g.Expect(b.Parent).To(BeNil(), "boot disk still has a parent")
			}
		}
		g.Expect(found).To(BeTrue(), "boot disk with UUID %q not found on the vCenter VM", boot.DiskUUID)
	}, vmSvcE2EConfig.GetIntervals("default", "wait-virtual-machine-condition-update")...).Should(Succeed(),
		"Timed out waiting for the boot disk capacity of VirtualMachine %s/%s to be %s", namespace, name, expected.String())
}

// WaitForVMCnsRegisterVolumesRegistered waits until every CnsRegisterVolume
// owned by the given VM (identified by its controller owner reference) has
// status.registered=true.
//
// This must be called before creating a VirtualMachineSnapshot when the
// AllDisksArePVCs feature is enabled. If a snapshot is taken while a
// CnsRegisterVolume is still in progress, the VMDK acquires a snapshot delta
// child and becomes a non-running-point disk. VSLM's RegisterDisk then
// rejects it with InvalidArgument("path"), leaving the PVC permanently
// Pending and the snapshot stuck WaitingForCSISync.
//
// If no CnsRegisterVolumes exist for the VM (e.g. it was deployed from an
// FCD-backed ISO image), the function returns immediately — no registration
// is needed for FCDs.
func WaitForVMCnsRegisterVolumesRegistered(
	ctx context.Context,
	vmSvcE2EConfig *config.E2EConfig,
	client ctrlclient.Client,
	ns, vmName string,
) {
	crvGVK := schema.GroupVersionKind{
		Group:   "cns.vmware.com",
		Version: "v1alpha1",
		Kind:    "CnsRegisterVolumeList",
	}

	By(fmt.Sprintf("Waiting for all CnsRegisterVolumes to be registered for VM %s/%s", ns, vmName))
	Eventually(func(g Gomega) {
		vm := &vmopv1.VirtualMachine{}
		g.Expect(client.Get(ctx, ctrlclient.ObjectKey{Namespace: ns, Name: vmName}, vm)).To(Succeed())

		crvList := &unstructured.UnstructuredList{}
		crvList.SetGroupVersionKind(crvGVK)
		g.Expect(client.List(ctx, crvList, ctrlclient.InNamespace(ns))).To(Succeed())

		crvList.Items = slices.DeleteFunc(crvList.Items, func(crv unstructured.Unstructured) bool {
			return !metav1.IsControlledBy(&crv, vm)
		})

		if len(crvList.Items) == 0 {
			// No CRVs for this VM — either FCD-backed image or registration
			// not yet triggered. Safe to return; if registration is
			// still pending the snapshot gate in vm-operator will hold it.
			return
		}

		for i := range crvList.Items {
			crv := &crvList.Items[i]
			registered, found, err := unstructured.NestedBool(crv.Object, "status", "registered")
			errMsg, _, _ := unstructured.NestedString(crv.Object, "status", "error")
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(found).To(BeTrue(), "CnsRegisterVolume %s/%s has no status.registered field", ns, crv.GetName())
			g.Expect(registered).To(BeTrue(), "CnsRegisterVolume %s/%s not yet registered (error: %q)",
				ns, crv.GetName(), errMsg)
		}

		e2eframework.Logf("All %d CnsRegisterVolume(s) for VM %s/%s are registered",
			len(crvList.Items), ns, vmName)
	}, vmSvcE2EConfig.GetIntervals("default", "wait-virtual-machine-creation")...).Should(Succeed(),
		"Timed out waiting for CnsRegisterVolumes to be registered for VM %s/%s", ns, vmName)
}
