// Copyright (c) 2026 Broadcom. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

// Package computepolicies contains E2E tests for the compute-policy CRDs
// reconciled by the policyevaluation controller. This file covers
// AutomaticVMEvictionPolicy and BestEffortRestartPolicy, introduced for
// the VM eviction compute policies.
package computepolicies

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/vmware/govmomi/vapi/tags"
	"github.com/vmware/govmomi/vim25"

	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vspherepolv1 "github.com/vmware-tanzu/vm-operator/external/vsphere-policy/api/v1alpha1"

	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/testbed"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/common"
	e2eConfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/vmservice"
	"github.com/vmware-tanzu/vm-operator/test/e2e/wcpframework"
)

// SpecInput holds the inputs for Spec.
type SpecInput struct {
	ClusterProxy     wcpframework.WCPClusterProxyInterface
	Config           *e2eConfig.E2EConfig
	WCPClient        wcp.WorkloadManagementAPI
	ArtifactFolder   string
	WCPNamespaceName string
}

// Spec verifies that a Mandatory AutomaticVMEvictionPolicy tags a
// matching VM and that the policy appears in the VM's status.policies, per
// .sdd/specs/007-vm-eviction-policy/plan.md's Test strategy item
// 1, plus that an already-created, non-matching VM picks up the policy once
// its match is widened — the latter specifically exercises the
// PolicyToPolicyEvaluationMapperFn watch/informer path, which a
// fake-client unit test cannot validate. AutomaticVMEvictionPolicy and
// BestEffortRestartPolicy CRs are mirrored from the WCP InfraPolicy admin
// API exactly like ComputePolicy CRs are (see virtualmachinelcm.go's "IaaS
// Policies" Context for a vm_host_affinity example of the same mirroring) --
// the only difference is the capability of the real
// vCenter compute policy the InfraPolicy references (wcp.AutomaticVMEvictionCapability/
// wcp.BestEffortRestartCapability instead of wcp.ComputePolicyCapabilityVMHostAffinity),
// which is what causes WCP to mirror the corresponding kind down, matching
// spec.md's "CSP admin applies AutomaticVMEvictionPolicy" framing. WCP
// creates the backing TagPolicy CR internally as part of that mirroring;
// createInfraPolicyForComputePolicy, createVSphereInfraPolicy,
// createAutomaticVMEvictionComputePolicy, createAutomaticVMEvictionPolicy,
// and createBestEffortRestartPolicy are the single seams for this.
func Spec(ctx context.Context, inputGetter func() SpecInput) {
	const specName = "vm-eviction-policy"

	var (
		input           SpecInput
		clusterProxy    *common.VMServiceClusterProxy
		svClusterClient ctrlclient.Client
		adminClient     ctrlclient.Client
		vCenterClient   *vim25.Client
		tagManager      *tags.Manager
		tagCategoryID   string

		vmName     string
		vm         *vmopv1.VirtualMachine
		matchLabel map[string]string
		suffix     string

		evacuationPolicy    *vspherepolv1.AutomaticVMEvictionPolicy
		restartPolicy       *vspherepolv1.BestEffortRestartPolicy
		policyNameToVMTagID map[string]string
	)

	BeforeEach(func() {
		input = inputGetter()
		Expect(input.Config).ToNot(BeNil(),
			"Invalid argument. input.Config can't be nil when calling %s spec", specName)
		Expect(input.Config.InfraConfig).ToNot(BeNil(),
			"Invalid argument. input.Config.InfraConfig can't be nil when calling %s spec", specName)
		Expect(input.ClusterProxy).ToNot(BeNil(),
			"Invalid argument. input.ClusterProxy can't be nil when calling %s spec", specName)
		Expect(input.WCPNamespaceName).ToNot(BeEmpty(),
			"Invalid argument. input.WCPNamespaceName can't be empty when calling %s spec", specName)

		clusterProxy = input.ClusterProxy.(*common.VMServiceClusterProxy)
		svClusterClient = clusterProxy.GetClient()

		skipper.SkipUnlessSupervisorCapabilityEnabled(input.Config.SupervisorCapabilities, consts.VMEvictionCapabilityName)

		cancelPodWatches := framework.WatchPodLogsAndEventsInNamespaces(
			ctx,
			[]string{input.Config.GetVariable("VMOPNamespace")},
			clusterProxy.GetRESTConfig(),
			filepath.Join(input.ArtifactFolder, specName),
		)
		DeferCleanup(cancelPodWatches)

		adminProxy, err := clusterProxy.NewAdminClusterProxy(ctx)
		Expect(err).ToNot(HaveOccurred(), "failed to get admin cluster proxy")
		DeferCleanup(func() { adminProxy.Dispose(ctx) })

		adminClient, err = adminProxy.GetAdminClient()
		Expect(err).ToNot(HaveOccurred(), "failed to get admin client")

		vCenterClient = vcenter.NewVimClientFromKubeconfig(ctx, clusterProxy.GetKubeconfigPath())
		DeferCleanup(func() { vcenter.LogoutVimClient(vCenterClient) })

		restClient, err := vcenter.NewRestClient(ctx, vCenterClient, testbed.AdminUsername, testbed.AdminPassword)
		Expect(err).ToNot(HaveOccurred(), "failed to create rest client")
		tagManager = tags.NewManager(restClient)

		suffix = capiutil.RandomString(4)

		// One shared, MULTIPLE-cardinality category per spec run: every tag this Spec
		// creates (eviction/restart/host-affinity, across every It) lives in it, so
		// there's no need for a fresh category per tag or per test.
		tagCategoryID, err = input.WCPClient.CreateTagCategory(
			fmt.Sprintf("%s-category-%s", specName, suffix), "e2e VM eviction policy test")
		Expect(err).ToNot(HaveOccurred(), "failed to create tag category")
		Expect(tagCategoryID).NotTo(BeEmpty(), "tag category ID should be returned")
		DeferCleanup(func(cleanupCtx context.Context) {
			_ = tagManager.DeleteCategory(cleanupCtx, &tags.Category{ID: tagCategoryID})
		})

		vmName = fmt.Sprintf("%s-%s", specName, suffix)
		matchLabel = map[string]string{
			"vmoperator.vmware.com/e2e-vm-eviction-test": suffix,
		}
		vm = nil
		evacuationPolicy = nil
		restartPolicy = nil
	})

	AfterEach(func() {
		if vm != nil {
			vmoperator.DeleteVirtualMachineAndWait(ctx, input.Config, svClusterClient, input.WCPNamespaceName, vmName)
		}
	})

	It("Should tag a matching VM and surface the policy in status.policies",
		Label("core-functional"),
		func() {
			tagID := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-eviction", suffix)

			By("Creating a Mandatory AutomaticVMEvictionPolicy matching the test label")
			evacuationPolicy, _ = createAutomaticVMEvictionPolicy(ctx, adminClient, input,
				fmt.Sprintf("vm-eviction-policy-%s", suffix),
				vspherepolv1.PolicyEnforcementModeMandatory, matchLabel, tagID, nil)

			policyNameToVMTagID = map[string]string{
				evacuationPolicy.Name: tagID,
			}

			By("Creating a VM matching the policy's label selector")
			vm = createMatchingVM(ctx, input, svClusterClient, vmName, matchLabel)
			vmoperator.WaitForVirtualMachineCreation(ctx, input.Config, svClusterClient, input.WCPNamespaceName, vmName)

			By("Verifying the VM's status.policies and the real vSphere tag assignment")
			vmservice.VerifyVMTagsAndPolicyAssignment(
				ctx,
				input.Config,
				svClusterClient,
				tagManager,
				input.WCPNamespaceName,
				vmName,
				policyNameToVMTagID,
				[]string{evacuationPolicy.Name})
		})

	It("Should re-evaluate an already-created VM when a policy's match is widened",
		Label("core-functional"),
		func() {
			tagID := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-eviction-widen", suffix)

			By("Creating a Mandatory AutomaticVMEvictionPolicy that does not yet match the VM's label")
			nonMatchingLabel := map[string]string{
				"vmoperator.vmware.com/e2e-vm-eviction-test": capiutil.RandomString(6),
			}
			evacuationPolicy, _ = createAutomaticVMEvictionPolicy(ctx, adminClient, input,
				fmt.Sprintf("vm-eviction-widen-policy-%s", suffix),
				vspherepolv1.PolicyEnforcementModeMandatory, nonMatchingLabel, tagID, nil)

			By("Creating a VM that does not match the policy yet")
			vm = createMatchingVM(ctx, input, svClusterClient, vmName, matchLabel)
			vmoperator.WaitForVirtualMachineCreation(ctx, input.Config, svClusterClient, input.WCPNamespaceName, vmName)

			By("Verifying the VM does not have the policy applied yet")
			curVM, err := utils.GetVirtualMachine(ctx, svClusterClient, input.WCPNamespaceName, vmName)
			Expect(err).ToNot(HaveOccurred(), "failed to get K8s VM CR")
			Expect(curVM.Status.Policies).To(BeEmpty(),
				"VM should not have any policies applied before the policy's match is widened")

			By("Widening the policy's match to the VM's actual label, without touching the VM")
			evacuationPolicyPatch := evacuationPolicy.DeepCopy()
			evacuationPolicyPatch.Spec.Match = &vspherepolv1.MatchSpec{
				Workload: &vspherepolv1.MatchWorkloadSpec{
					Labels: matchLabelSelector(matchLabel),
				},
			}
			Expect(adminClient.Patch(ctx, evacuationPolicyPatch, ctrlclient.MergeFrom(evacuationPolicy))).
				To(Succeed(), "failed to widen AutomaticVMEvictionPolicy %q match", evacuationPolicy.Name)

			By("Verifying the already-created VM picks up the widened policy via the AutomaticVMEvictionPolicy watch")
			vmservice.VerifyVMTagsAndPolicyAssignment(
				ctx,
				input.Config,
				svClusterClient,
				tagManager,
				input.WCPNamespaceName,
				vmName,
				map[string]string{evacuationPolicy.Name: tagID},
				[]string{evacuationPolicy.Name})
		})

	It("Should tag a VM that explicitly references a matching Optional BestEffortRestartPolicy",
		Label("core-functional"),
		func() {
			tagID := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-restart", suffix)

			By("Creating an Optional BestEffortRestartPolicy matching the test label")
			restartPolicy, _ = createBestEffortRestartPolicy(ctx, adminClient, input,
				fmt.Sprintf("vm-restart-policy-%s", suffix),
				vspherepolv1.PolicyEnforcementModeOptional, matchLabel, tagID, nil)

			By("Creating a VM that explicitly references the policy and matches its label selector")
			vm = createVMWithExplicitPolicyRefs(ctx, input, svClusterClient, vmName, matchLabel,
				explicitPolicyRef(bestEffortRestartPolicyKind, restartPolicy.Name))
			vmoperator.WaitForVirtualMachineCreation(ctx, input.Config, svClusterClient, input.WCPNamespaceName, vmName)

			By("Verifying the VM's status.policies and the real vSphere tag assignment")
			vmservice.VerifyVMTagsAndPolicyAssignment(
				ctx,
				input.Config,
				svClusterClient,
				tagManager,
				input.WCPNamespaceName,
				vmName,
				map[string]string{restartPolicy.Name: tagID},
				[]string{restartPolicy.Name})
		})

	It("Should surface an error when a VM explicitly references a non-matching Optional BestEffortRestartPolicy",
		Label("core-functional"),
		func() {
			tagID := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-restart-no-match", suffix)

			By("Creating an Optional BestEffortRestartPolicy that does not match the VM's label")
			nonMatchingLabel := map[string]string{
				"vmoperator.vmware.com/e2e-vm-eviction-test": capiutil.RandomString(6),
			}
			restartPolicy, _ = createBestEffortRestartPolicy(ctx, adminClient, input,
				fmt.Sprintf("vm-restart-no-match-policy-%s", suffix),
				vspherepolv1.PolicyEnforcementModeOptional, nonMatchingLabel, tagID, nil)

			By("Creating a VM that explicitly references the non-matching policy")
			vm = createVMWithExplicitPolicyRefs(ctx, input, svClusterClient, vmName, matchLabel,
				explicitPolicyRef(bestEffortRestartPolicyKind, restartPolicy.Name))

			By("Verifying the VM's PolicyEvaluation reports a not-ready error naming the non-matching policy")
			verifyPolicyEvaluationNotReady(ctx, input, svClusterClient, vmName, "does not match")

			By("Verifying the VM's PlacementReady condition surfaces the non-matching policy error")
			verifyVMPlacementNotReady(ctx, input, svClusterClient, vmName, "does not match")
		})

	It("Should surface both a Mandatory AutomaticVMEvictionPolicy and an Optional BestEffortRestartPolicy in status.policies",
		Label("smoke"),
		func() {
			evictionTagID := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-eviction-mixed", suffix)
			restartTagID := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-restart-mixed", suffix)

			By("Creating a Mandatory AutomaticVMEvictionPolicy matching the test label")
			var infraPolicyNames []string
			evacuationPolicy, infraPolicyNames = createAutomaticVMEvictionPolicy(ctx, adminClient, input,
				fmt.Sprintf("vm-eviction-mixed-policy-%s", suffix),
				vspherepolv1.PolicyEnforcementModeMandatory, matchLabel, evictionTagID, infraPolicyNames)

			By("Creating an Optional BestEffortRestartPolicy matching the same label")
			restartPolicy, _ = createBestEffortRestartPolicy(ctx, adminClient, input,
				fmt.Sprintf("vm-restart-mixed-policy-%s", suffix),
				vspherepolv1.PolicyEnforcementModeOptional, matchLabel, restartTagID, infraPolicyNames)

			By("Creating a VM that matches the mandatory policy and explicitly references the optional one")
			vm = createVMWithExplicitPolicyRefs(ctx, input, svClusterClient, vmName, matchLabel,
				explicitPolicyRef(bestEffortRestartPolicyKind, restartPolicy.Name))
			vmoperator.WaitForVirtualMachineCreation(ctx, input.Config, svClusterClient, input.WCPNamespaceName, vmName)

			By("Verifying the VM's status.policies and vSphere tags include both policies")
			vmservice.VerifyVMTagsAndPolicyAssignment(
				ctx,
				input.Config,
				svClusterClient,
				tagManager,
				input.WCPNamespaceName,
				vmName,
				map[string]string{
					evacuationPolicy.Name: evictionTagID,
					restartPolicy.Name:    restartTagID,
				},
				[]string{evacuationPolicy.Name, restartPolicy.Name})
		})

	It("Should tag a VM matching both a Mandatory AutomaticVMEvictionPolicy and a Mandatory BestEffortRestartPolicy",
		Label("core-functional"),
		func() {
			evictionTagID := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-eviction-both-mandatory", suffix)
			restartTagID := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-restart-both-mandatory", suffix)

			By("Creating a Mandatory AutomaticVMEvictionPolicy and a Mandatory BestEffortRestartPolicy, both matching the test label")
			var infraPolicyNames []string
			evacuationPolicy, infraPolicyNames = createAutomaticVMEvictionPolicy(ctx, adminClient, input,
				fmt.Sprintf("vm-eviction-both-mandatory-policy-%s", suffix),
				vspherepolv1.PolicyEnforcementModeMandatory, matchLabel, evictionTagID, infraPolicyNames)
			restartPolicy, _ = createBestEffortRestartPolicy(ctx, adminClient, input,
				fmt.Sprintf("vm-restart-both-mandatory-policy-%s", suffix),
				vspherepolv1.PolicyEnforcementModeMandatory, matchLabel, restartTagID, infraPolicyNames)

			By("Creating a VM matching both policies' label selector, with no explicit references")
			vm = createMatchingVM(ctx, input, svClusterClient, vmName, matchLabel)
			vmoperator.WaitForVirtualMachineCreation(ctx, input.Config, svClusterClient, input.WCPNamespaceName, vmName)

			By("Verifying the VM's status.policies and vSphere tags include both policies")
			vmservice.VerifyVMTagsAndPolicyAssignment(
				ctx,
				input.Config,
				svClusterClient,
				tagManager,
				input.WCPNamespaceName,
				vmName,
				map[string]string{
					evacuationPolicy.Name: evictionTagID,
					restartPolicy.Name:    restartTagID,
				},
				[]string{evacuationPolicy.Name, restartPolicy.Name})
		})

	It("Should tag a VM explicitly referencing both an Optional AutomaticVMEvictionPolicy and an Optional BestEffortRestartPolicy",
		Label("core-functional"),
		func() {
			evictionTagID := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-eviction-both-optional", suffix)
			restartTagID := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-restart-both-optional", suffix)

			By("Creating an Optional AutomaticVMEvictionPolicy and an Optional BestEffortRestartPolicy, both matching the test label")
			var infraPolicyNames []string
			evacuationPolicy, infraPolicyNames = createAutomaticVMEvictionPolicy(ctx, adminClient, input,
				fmt.Sprintf("vm-eviction-both-optional-policy-%s", suffix),
				vspherepolv1.PolicyEnforcementModeOptional, matchLabel, evictionTagID, infraPolicyNames)
			restartPolicy, _ = createBestEffortRestartPolicy(ctx, adminClient, input,
				fmt.Sprintf("vm-restart-both-optional-policy-%s", suffix),
				vspherepolv1.PolicyEnforcementModeOptional, matchLabel, restartTagID, infraPolicyNames)

			By("Creating a VM that explicitly references both Optional policies")
			vm = createVMWithExplicitPolicyRefs(ctx, input, svClusterClient, vmName, matchLabel,
				explicitPolicyRef(automaticVMEvictionPolicyKind, evacuationPolicy.Name),
				explicitPolicyRef(bestEffortRestartPolicyKind, restartPolicy.Name))
			vmoperator.WaitForVirtualMachineCreation(ctx, input.Config, svClusterClient, input.WCPNamespaceName, vmName)

			By("Verifying the VM's status.policies and vSphere tags include both explicitly-referenced policies")
			vmservice.VerifyVMTagsAndPolicyAssignment(
				ctx,
				input.Config,
				svClusterClient,
				tagManager,
				input.WCPNamespaceName,
				vmName,
				map[string]string{
					evacuationPolicy.Name: evictionTagID,
					restartPolicy.Name:    restartTagID,
				},
				[]string{evacuationPolicy.Name, restartPolicy.Name})
		})

	It("Should update the VM's vSphere tag when the policy's Tags are changed",
		Label("core-functional"),
		func() {
			tagID1 := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-eviction-update-1", suffix)

			By("Creating a Mandatory AutomaticVMEvictionPolicy tagging the VM with the first real vSphere tag")
			evacuationPolicy, _ = createAutomaticVMEvictionPolicy(ctx, adminClient, input,
				fmt.Sprintf("vm-eviction-update-policy-%s", suffix),
				vspherepolv1.PolicyEnforcementModeMandatory, matchLabel, tagID1, nil)

			By("Creating a VM matching the policy's label selector")
			vm = createMatchingVM(ctx, input, svClusterClient, vmName, matchLabel)
			vmoperator.WaitForVirtualMachineCreation(ctx, input.Config, svClusterClient, input.WCPNamespaceName, vmName)

			By("Verifying the VM has the first tag assigned")
			vmservice.VerifyVMTagsAndPolicyAssignment(
				ctx,
				input.Config,
				svClusterClient,
				tagManager,
				input.WCPNamespaceName,
				vmName,
				map[string]string{evacuationPolicy.Name: tagID1},
				[]string{evacuationPolicy.Name})

			tagID2 := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-eviction-update-2", suffix)

			By("Creating a second TagPolicy referencing a second real vSphere tag")
			tagPolicy2 := createTagPolicy(ctx, adminClient, input.WCPNamespaceName,
				fmt.Sprintf("vm-eviction-update-tag-policy-2-%s", suffix), []string{tagID2})
			DeferCleanup(func() { _ = adminClient.Delete(ctx, tagPolicy2) })

			By("Updating the policy's Tags to reference the second TagPolicy instead of the first")
			evacuationPolicyPatch := evacuationPolicy.DeepCopy()
			evacuationPolicyPatch.Spec.Tags = []string{tagPolicy2.Name}
			Expect(adminClient.Patch(ctx, evacuationPolicyPatch, ctrlclient.MergeFrom(evacuationPolicy))).
				To(Succeed(), "failed to update AutomaticVMEvictionPolicy %q tags", evacuationPolicy.Name)
			evacuationPolicy = evacuationPolicyPatch

			By("Verifying the VM now has only the second tag assigned")
			vmservice.VerifyVMTagsAndPolicyAssignment(
				ctx,
				input.Config,
				svClusterClient,
				tagManager,
				input.WCPNamespaceName,
				vmName,
				map[string]string{evacuationPolicy.Name: tagID2},
				[]string{evacuationPolicy.Name})
		})

	It("Should remove the VM's vSphere tag and status.policies entry when the policy is deleted",
		Label("core-functional"),
		func() {
			tagID := createVSphereTag(input.WCPClient, tagManager, tagCategoryID, "vm-eviction-delete", suffix)

			By("Creating a Mandatory AutomaticVMEvictionPolicy matching the test label")
			evacuationPolicy, _ = createAutomaticVMEvictionPolicy(ctx, adminClient, input,
				fmt.Sprintf("vm-eviction-delete-policy-%s", suffix),
				vspherepolv1.PolicyEnforcementModeMandatory, matchLabel, tagID, nil)

			By("Creating a VM matching the policy's label selector")
			vm = createMatchingVM(ctx, input, svClusterClient, vmName, matchLabel)
			vmoperator.WaitForVirtualMachineCreation(ctx, input.Config, svClusterClient, input.WCPNamespaceName, vmName)

			By("Verifying the VM has the tag and policy assigned before deletion")
			vmservice.VerifyVMTagsAndPolicyAssignment(
				ctx,
				input.Config,
				svClusterClient,
				tagManager,
				input.WCPNamespaceName,
				vmName,
				map[string]string{evacuationPolicy.Name: tagID},
				[]string{evacuationPolicy.Name})

			By("Deleting the AutomaticVMEvictionPolicy")
			Expect(adminClient.Delete(ctx, evacuationPolicy)).
				To(Succeed(), "failed to delete AutomaticVMEvictionPolicy %q", evacuationPolicy.Name)
			evacuationPolicy = nil

			By("Verifying the VM's tag and status.policies entry are removed")
			vmservice.VerifyVMTagsAndPolicyAssignment(
				ctx,
				input.Config,
				svClusterClient,
				tagManager,
				input.WCPNamespaceName,
				vmName,
				nil,
				nil)
		})
}

// Policy kind names as recorded in a VM's spec.policies/status.policies
// entries, mirroring the private kind constants of the same name in
// controllers/vspherepolicy/policyevaluation/policyevaluation_controller.go.
const (
	automaticVMEvictionPolicyKind = "AutomaticVMEvictionPolicy"
	bestEffortRestartPolicyKind   = "BestEffortRestartPolicy"
)

// explicitPolicyRef builds a spec.policies entry explicitly referencing the
// named CR of the given compute-policy kind.
func explicitPolicyRef(kind, name string) vmopv1.PolicySpec {
	return vmopv1.PolicySpec{
		APIVersion: vspherepolv1.GroupVersion.String(),
		Kind:       kind,
		Name:       name,
	}
}

// buildVM constructs (without creating) a VM in the given namespace with
// the given labels and explicit policy references.
func buildVM(
	input SpecInput,
	imageName, vmName string,
	labels map[string]string,
	policies []vmopv1.PolicySpec) *vmopv1.VirtualMachine {

	clusterResources := input.Config.InfraConfig.ManagementClusterConfig.Resources

	return &vmopv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{
			Name:      vmName,
			Namespace: input.WCPNamespaceName,
			Labels:    labels,
		},
		Spec: vmopv1.VirtualMachineSpec{
			ImageName:    imageName,
			ClassName:    clusterResources.VMClassName,
			StorageClass: clusterResources.StorageClassName,
			PowerState:   vmopv1.VirtualMachinePowerStateOn,
			Policies:     policies,
		},
	}
}

// createMatchingVM creates a VM in the given namespace with the given
// labels, returning the created object so the caller can register it for
// AfterEach cleanup.
func createMatchingVM(
	ctx context.Context,
	input SpecInput,
	svClusterClient ctrlclient.Client,
	vmName string,
	labels map[string]string) *vmopv1.VirtualMachine {

	GinkgoHelper()

	return createVMWithExplicitPolicyRefs(ctx, input, svClusterClient, vmName, labels)
}

// createVMWithExplicitPolicyRefs creates a VM in the given namespace with
// the given labels and explicit spec.policies references, returning the
// created object so the caller can register it for AfterEach cleanup.
func createVMWithExplicitPolicyRefs(
	ctx context.Context,
	input SpecInput,
	svClusterClient ctrlclient.Client,
	vmName string,
	labels map[string]string,
	policies ...vmopv1.PolicySpec) *vmopv1.VirtualMachine {

	GinkgoHelper()

	clusterResources := input.Config.InfraConfig.ManagementClusterConfig.Resources
	imageDisplayName := vmservice.GetDefaultImageDisplayName(clusterResources)
	imageName := vmoperator.WaitForVirtualMachineImageName(
		ctx, &input.Config.Config, svClusterClient, input.WCPNamespaceName, imageDisplayName)

	vm := buildVM(input, imageName, vmName, labels, policies)
	Expect(svClusterClient.Create(ctx, vm)).To(Succeed(), "failed to create virtualmachine %q", vmName)

	return vm
}

// verifyPolicyEvaluationNotReady asserts that the VM's PolicyEvaluation
// object reports a not-ready Ready condition whose message contains
// wantMessageSubstring.
func verifyPolicyEvaluationNotReady(
	ctx context.Context,
	input SpecInput,
	svClusterClient ctrlclient.Client,
	vmName, wantMessageSubstring string) {

	GinkgoHelper()

	var policyEvaluation vspherepolv1.PolicyEvaluation
	Eventually(func(g Gomega) {
		g.Expect(svClusterClient.Get(ctx, ctrlclient.ObjectKey{
			Namespace: input.WCPNamespaceName,
			Name:      fmt.Sprintf("vm-%s", vmName),
		}, &policyEvaluation)).To(Succeed(), "PolicyEvaluation object should exist")

		cond := apimeta.FindStatusCondition(policyEvaluation.Status.Conditions, vspherepolv1.ReadyConditionType)
		g.Expect(cond).NotTo(BeNil(), "Ready condition should be present")
		g.Expect(cond.Status).To(Equal(metav1.ConditionFalse), "PolicyEvaluation should not be ready")
		g.Expect(cond.Message).To(ContainSubstring(wantMessageSubstring))
	}, input.Config.GetIntervals("default", "wait-policy-evaluation-creation")...).
		Should(Succeed(), "PolicyEvaluation should report the expected not-ready condition")
}

// verifyVMPlacementNotReady asserts that the VM's PlacementReady condition
// is False with a message containing wantMessageSubstring.
func verifyVMPlacementNotReady(
	ctx context.Context,
	input SpecInput,
	svClusterClient ctrlclient.Client,
	vmName, wantMessageSubstring string) {

	GinkgoHelper()

	Eventually(func(g Gomega) {
		curVM, err := utils.GetVirtualMachine(ctx, svClusterClient, input.WCPNamespaceName, vmName)
		g.Expect(err).ToNot(HaveOccurred(), "failed to get K8s VM CR")

		cond := apimeta.FindStatusCondition(curVM.GetConditions(), vmopv1.VirtualMachineConditionPlacementReady)
		g.Expect(cond).NotTo(BeNil(), "PlacementReady condition should be present")
		g.Expect(cond.Status).To(Equal(metav1.ConditionFalse), "PlacementReady should not be ready")
		g.Expect(cond.Message).To(ContainSubstring(wantMessageSubstring))
	}, input.Config.GetIntervals("default", "wait-policy-evaluation-creation")...).
		Should(Succeed(), "PlacementReady should report the expected not-ready condition")
}

// matchLabelSelector converts a label map into the equality LabelSelectorRequirements
// used by MatchWorkloadSpec.Labels.
func matchLabelSelector(labels map[string]string) []metav1.LabelSelectorRequirement {
	matchExpressions := make([]metav1.LabelSelectorRequirement, 0, len(labels))
	for k, v := range labels {
		matchExpressions = append(matchExpressions, metav1.LabelSelectorRequirement{
			Key:      k,
			Operator: metav1.LabelSelectorOpIn,
			Values:   []string{v},
		})
	}

	return matchExpressions
}

// wcpEnforcementMode converts a vspherepolv1.PolicyEnforcementMode
// ("Mandatory"/"Optional") into the casing the WCP admin API's
// InfraPolicyEnforcementMode enum uses ("MANDATORY"/"OPTIONAL").
func wcpEnforcementMode(mode vspherepolv1.PolicyEnforcementMode) wcp.InfraPolicyEnforcementMode {
	return wcp.InfraPolicyEnforcementMode(strings.ToUpper(string(mode)))
}

// createAutomaticVMEvictionComputePolicy creates the real vCenter compute
// policy backing an AutomaticVMEvictionPolicy admin object's required
// PolicyID field, then creates and applies the WCP infrastructure policy for
// it (see createInfraPolicyForComputePolicy). Unlike createVSphereInfraPolicy's
// CreateComputePolicy, dcli's "compute policies create" verb is not
// supported server-side for automatic_vm_eviction; the VM selector and
// restart action must go through createtagsandpolicies instead, which is why
// this can't just build a wcp.ComputePolicySpec for createVSphereInfraPolicy
// like every other capability in this suite does.
func createAutomaticVMEvictionComputePolicy(
	wcpClient wcp.WorkloadManagementAPI,
	namespace string,
	infraPolicySpec wcp.InfraPolicySpec,
	vmTagID string,
	existingInfraPolicyNames []string) []string {

	GinkgoHelper()

	By("Creating a real vCenter compute policy to back the policy's PolicyID")
	computePolicyID, err := wcpClient.CreateComputePolicyWithSpec(
		fmt.Sprintf("%s-compute-policy", infraPolicySpec.Name),
		infraPolicySpec.Description,
		wcp.AutomaticVMEvictionCapability,
		map[string]any{
			"vm_selector": map[string]any{
				"tag": map[string]any{
					"tag_id": vmTagID,
				},
			},
			"restart_action": map[string]any{
				"kind":       "RESTART_ON_CURRENT_HOST",
				"strictness": "REQUIRED",
			},
		})
	Expect(err).ToNot(HaveOccurred(), "failed to create compute policy")
	Expect(computePolicyID).NotTo(BeEmpty(), "compute policy ID should be returned")

	return createInfraPolicyForComputePolicy(wcpClient, namespace, computePolicyID, infraPolicySpec, existingInfraPolicyNames)
}

// createAutomaticVMEvictionPolicy creates the real vCenter compute policy
// and WCP infrastructure policy that back an AutomaticVMEvictionPolicy (see
// createAutomaticVMEvictionComputePolicy), then waits for WCP to mirror it
// into the Supervisor cluster as the corresponding CR. It returns the
// mirrored CR and the updated list of infra policy names applied to the
// namespace, which the caller must thread into any subsequent
// createVSphereInfraPolicy-based call (createBestEffortRestartPolicy) in the
// same namespace.
func createAutomaticVMEvictionPolicy(
	ctx context.Context,
	adminClient ctrlclient.Client,
	input SpecInput,
	name string,
	enforcementMode vspherepolv1.PolicyEnforcementMode,
	matchLabel map[string]string,
	vmTagID string,
	// existingInfraPolicyNames mirrors createBestEffortRestartPolicy's chaining
	// contract; no existing test happens to call this helper after another one
	// in the same namespace, so it is always nil today.
	existingInfraPolicyNames []string) (*vspherepolv1.AutomaticVMEvictionPolicy, []string) { //nolint:unparam

	GinkgoHelper()

	infraPolicyNames := createAutomaticVMEvictionComputePolicy(input.WCPClient, input.WCPNamespaceName, wcp.InfraPolicySpec{
		Name:               name,
		Description:        "e2e VM eviction policy test",
		EnforcementMode:    wcpEnforcementMode(enforcementMode),
		MatchWorkloadLabel: matchLabel,
	}, vmTagID, existingInfraPolicyNames)

	obj := &vspherepolv1.AutomaticVMEvictionPolicy{}
	waitForVSpherePolicyCreated(ctx, input, adminClient, name, obj)

	return obj, infraPolicyNames
}

// createBestEffortRestartPolicy creates the real vCenter compute policy and
// WCP infrastructure policy that back a BestEffortRestartPolicy (see
// createVSphereInfraPolicy), then waits for WCP to mirror it into the
// Supervisor cluster as the corresponding CR. It returns the mirrored CR and
// the updated list of infra policy names applied to the namespace, which
// the caller must thread into any subsequent createVSphereInfraPolicy-based
// call (createAutomaticVMEvictionPolicy) in the same namespace; no existing
// test calls this helper before another one in the same namespace, so the
// second return value is always discarded today.
func createBestEffortRestartPolicy(
	ctx context.Context,
	adminClient ctrlclient.Client,
	input SpecInput,
	name string,
	enforcementMode vspherepolv1.PolicyEnforcementMode,
	matchLabel map[string]string,
	vmTagID string,
	existingInfraPolicyNames []string) (*vspherepolv1.BestEffortRestartPolicy, []string) { //nolint:unparam

	GinkgoHelper()

	infraPolicyNames := createVSphereInfraPolicy(input.WCPClient, input.WCPNamespaceName, wcp.ComputePolicySpec{
		Name:        fmt.Sprintf("%s-compute-policy", name),
		Description: "e2e VM eviction policy test",
		VMTagID:     vmTagID,
		Capability:  wcp.BestEffortRestartCapability,
	}, wcp.InfraPolicySpec{
		Name:               name,
		Description:        "e2e VM eviction policy test",
		EnforcementMode:    wcpEnforcementMode(enforcementMode),
		MatchWorkloadLabel: matchLabel,
	}, existingInfraPolicyNames)

	obj := &vspherepolv1.BestEffortRestartPolicy{}
	waitForVSpherePolicyCreated(ctx, input, adminClient, name, obj)

	return obj, infraPolicyNames
}
