// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vapi/tags"
	vimtypes "github.com/vmware/govmomi/vim25/types"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/sets"

	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vspherepolv1 "github.com/vmware-tanzu/vm-operator/external/vsphere-policy/api/v1alpha1"

	vmopv1a5 "github.com/vmware-tanzu/vm-operator/api/v1alpha5"
	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig/policy"
)

// AffinityOpts defines options for configuring for affinity configuration at the topology level.
// The flags are configured based on certain VM labels & the nature of affinity config: placement time vs create time.
type AffinityOpts struct {
	ConfigureHostRules bool
	ConfigureZoneRules bool

	// ConfigureRequiredDuringExecution is true when terms that are required
	// during execution should be configured. It equals the
	// VMHardAffinityDuringExecution capability.
	ConfigureRequiredDuringExecution bool

	// ConfigureHashedTags is true when policy-hash tags are generated and
	// attached, and generated policies are canonicalized. It equals the
	// VMHardAffinityDuringExecution capability.
	ConfigureHashedTags bool

	// ConfigureTagPrefix is true when original tag names carry the
	// vmoperator: prefix instead of the bare key:value form. It equals the
	// VMHardAffinityDuringExecution capability.
	ConfigureTagPrefix bool

	// ConfigureDerivedAntiAffinityTargets is true when grouped anti-affinity
	// policies target the policy's derived target tags, which label-derived Tags
	// attach to every VM that carries the source label, instead of the
	// original tags. At placement the original tags are targeted as well. It
	// is honored only when ConfigureHashedTags is true.
	ConfigureDerivedAntiAffinityTargets bool
}

// LabelDerivedTags enables namespace-wide label-derived Tags. Grouped
// anti-affinity policies target derived tags, and the VM also carries every Tag
// whose source label it carries. A nil *LabelDerivedTags disables this, in which
// case the output depends only on the VM's own spec and labels.
type LabelDerivedTags struct {
	// Client must be a cache-backed client with the Tag indexes registered.
	Client ctrlclient.Client

	// OwnedTags are Tags created or adopted by the caller in this reconcile.
	// They may be nil.
	OwnedTags []vspherepolv1.Tag
}

// addTagsFromTagCRs appends to tags the vCenter names of the Tags the VM carries
// by its labels. The tags argument holds the names calculated from the VM's own
// spec. It returns tags unchanged when m is nil.
//
// A hash that is both attached and implicit must stay attached. Implicit names,
// which vCenter attaches itself, are subtracted from the Tag-derived names only.
// They are not removed for placement, where policies target the original
// names.
func (m *LabelDerivedTags) addTagsFromTagCRs(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	isPlacement bool,
	policies []vimtypes.BaseVmPlacementPolicy,
	tags []string) ([]string, error) {

	// Nothing to add if label-derived Tags are disabled.
	if m == nil {
		return tags, nil
	}

	// Look up the Tag CRs this VM is a member of.
	crs, err := ListLabelDerivedTags(ctx, m.Client, vm, m.OwnedTags)
	if err != nil {
		return nil, err
	}

	// Skip existing tags.
	skip := sets.New(tags...)

	// Skip names vCenter attaches itself at create time.
	if !isPlacement {
		skip.Insert(implicitAffinityTags(policies)...)
	}

	// Append the Tag-derived names not already covered, on a copy.
	merged := slices.Clone(tags)
	for _, name := range TagVCenterNames(crs) {
		if !skip.Has(name) {
			merged = append(merged, name)
		}
	}
	// Sort and dedupe the final list.
	return normalizeTagNames(merged), nil
}

// ExtraConfigPlacementPoliciesKey records generated affinity policies separately
// from the managed attachments in ExtraConfigVMTagsKey.
const ExtraConfigPlacementPoliciesKey = "vmservice.placementpolicies"

// AddAffinityPoliciesToConfigSpec adds eligible affinity policies and tags to
// configSpec during vm Creation & placement. Creation records generated policies and
// managed tags.
// Generated policies replace the existing policy list.
// Without generated policies the existing list is retained.
// A non-nil labelTags extends the calculation with label-derived Tags; with nil the
// result depends only on the VM's own spec and labels.
func AddAffinityPoliciesToConfigSpec(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec,
	isPlacement bool,
	labelTags *LabelDerivedTags) error {

	opts := CalculateAffinityOpts(ctx, vm, isPlacement, labelTags)
	policies, tags, err := generateAffinityPolicies(ctx, vm, isPlacement, opts)
	if err != nil {
		return err
	}
	if len(policies) != 0 {
		configSpec.VmPlacementPolicies = policies
	}

	if !isPlacement && opts.ConfigureHashedTags {
		setAffinityTagsVersionAsV2(configSpec)
	}

	if !opts.ConfigureHashedTags {
		// Add non-hashed tags, only true when
		// VMHardAffinityDuringExecution is false.
		for _, name := range tags {
			configSpec.TagSpecs = append(configSpec.TagSpecs, vimtypes.TagSpec{
				ArrayUpdateSpec: vimtypes.ArrayUpdateSpec{Operation: vimtypes.ArrayUpdateOperationAdd},
				Id:              affinityNameID(vm.Namespace, name),
			})
		}
		return nil
	}

	tags, err = labelTags.addTagsFromTagCRs(ctx, vm, isPlacement, policies, tags)
	if err != nil {
		return err
	}
	setAffinityTagsDuringCreateVM(vm, configSpec, tags)
	if isPlacement {
		return nil
	}
	tagsToBeRecordedInExtraConfig := slices.Concat(tags, implicitAffinityTags(policies))
	return recordCreateAffinityState(configSpec, policies, normalizeTagNames(tagsToBeRecordedInExtraConfig))
}

// UpdateConfigSpecAffinity reconciles local mutable policies and attachments
// during ReconfigVM task. This modifies affinity policies after VM is created.
func UpdateConfigSpecAffinity(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	config *vimtypes.VirtualMachineConfigInfo,
	spec *vimtypes.VirtualMachineConfigSpec,
	labelTags *LabelDerivedTags) error {

	features := pkgcfg.FromContext(ctx).Features
	if !features.VMHardAffinityDuringExecution {
		// Policies are immutable if VMHardAffinityDuringExecution is false
		return nil
	}

	opts := CalculateAffinityOpts(ctx, vm, false, labelTags)
	policies, tags, err := generateAffinityPolicies(ctx, vm, false, opts)
	if err != nil {
		return err
	}
	tags, err = labelTags.addTagsFromTagCRs(ctx, vm, false, policies, tags)
	if err != nil {
		return err
	}
	// reconcileAffinityPolicies will add policies to extra config
	if err := reconcileAffinityPolicies(config, spec, policies); err != nil {
		return err
	}
	// ReconcileVMTagsDuringVMUpdate will add tags to extra config
	ReconcileVMTagsDuringVMUpdate(ctx, vm, config, spec, tags, implicitAffinityTags(policies))
	return nil
}

// CalculateAffinityOpts calculates the Affinity options based on the VM
// and the workflow. isPlacement is true for placement and false for
// creation or update. A non-nil labelTags enables
// ConfigureDerivedAntiAffinityTargets.
// ConfigureZoneRules is enabled when VMHardAffinityDuringExecution is enabled
// and zone rules are considered during VM placement and  persisted during create.
// Otherwise, ConfigureZoneRules is disabled when:
//   - It is disabled during VM Create configspec creation, as DRS only
//     evaluates zonal policies during placement. Therefore, when the VM is
//     being created, we want to omit zonal policies from the ConfigSpec.
//   - It is disabled for a VKS node VM (CAPI labels) with a zone label set,
//     i.e. an explicit zone is already specified by the VM.
//   - It is disabled when VMAffinityDuringExecution is enabled and the VM has
//     a zone label set, i.e. an explicit zone is already specified by the VM.
//
// ConfigureHostRules is true when the VMHardAffinityDuringExecution capability
// is enabled. Otherwise, if VMAffinityDuringExecution
// capability is enabled, then ConfigureHostRules is enabled except for a
// VKS node VM (CAPI labels), since its host anti-affinity is handled
// via cluster modules instead.
func CalculateAffinityOpts(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	isPlacement bool,
	labelTags *LabelDerivedTags,
) AffinityOpts {
	features := pkgcfg.FromContext(ctx).Features
	opts := AffinityOpts{
		ConfigureDerivedAntiAffinityTargets: labelTags != nil,
	}

	// set base condition for zonal rules based on capability.
	if features.VMPlacementPolicies {
		opts.ConfigureZoneRules = true
	}

	// set base condition for host rules based on capability.
	if features.VMAffinityDuringExecution {
		opts.ConfigureHostRules = true
	}

	// When VMHardAffinityDuringExecution is enabled, the capability checks
	// above are the only opts: zone rules are valid on create, host
	// rules apply to VKS node VMs, and zone labels do not exclude zone rules.
	opts.ConfigureRequiredDuringExecution = features.VMHardAffinityDuringExecution
	opts.ConfigureHashedTags = features.VMHardAffinityDuringExecution
	opts.ConfigureTagPrefix = features.VMHardAffinityDuringExecution
	if features.VMHardAffinityDuringExecution {
		return opts
	}

	// Host anti-affinity for CAPI VMs is handled via cluster module.
	isVksNodeVM := kubeutil.HasCAPILabels(vm.Labels)
	if isVksNodeVM {
		opts.ConfigureHostRules = false
	}

	// Zonal policies are only supported on placement.
	if !isPlacement {
		opts.ConfigureZoneRules = false
	}

	// For VKS nodes with zone labels or failure domains set, or for VMs with
	// a zone label when VMAffinityDuringExecution is enabled, do not configure
	// zonal affinity rules. Zones are assigned from the zone label.
	hasZoneLabel := kubeutil.HasZoneLabel(vm.Labels)
	if hasZoneLabel && (isVksNodeVM || features.VMAffinityDuringExecution) {
		opts.ConfigureZoneRules = false
	}

	return opts
}

// implicitAffinityTags returns the target tag of each AF policy. vCenter
// attaches it to the VM along with the policy, even when the VM does not carry
// the source label, so the tag must be recorded in the receipt for when
// the spec is modified to delete the policy. Detaching the tag
// later is the only way to remove the policy.
func implicitAffinityTags(policies []vimtypes.BaseVmPlacementPolicy) []string {
	var names []string
	for _, policy := range policies {
		if af, ok := policy.(*vimtypes.VmVmAffinity); ok && af.AffinedVmsTag.NameId != nil {
			names = append(names, af.AffinedVmsTag.NameId.Tag)
		}
	}
	return names
}

// generateAffinityPolicies resolves the spec's tags before constructing policies.
// Mutable affinity changes tag calculation and enables hard execution terms;
// policy constructors receive only final tags, strictness, and topology.
func generateAffinityPolicies(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	isPlacement bool,
	opts AffinityOpts) ([]vimtypes.BaseVmPlacementPolicy, []string, error) {

	affinity := vm.Spec.Affinity
	if affinity == nil {
		return nil, nil, nil
	}
	var policies []vimtypes.BaseVmPlacementPolicy
	var tags []string

	addAffinity := func(terms []vmopv1.VMAffinityTerm,
		strictness vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness,
		topology vimtypes.VmPlacementPolicyVmPlacementPolicyTopology) error {

		pairs := affinityTargetsForTopology(ctx, terms, topology)
		targets, attachments, err := calculateAffinityTags(ctx, vm, pairs, strictness, topology, isPlacement, opts)
		if err != nil {
			return err
		}
		for _, target := range targets {
			policies = append(policies, newAffinityPolicy(target, strictness, topology))
		}
		tags = append(tags, attachments...)
		return nil
	}
	addAntiAffinity := func(terms []vmopv1.VMAffinityTerm,
		strictness vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness,
		topology vimtypes.VmPlacementPolicyVmPlacementPolicyTopology) error {

		pairs := affinityTargetsForTopology(ctx, terms, topology)
		targets, self, attachments, err := calculateAntiAffinityTags(ctx, vm, pairs, strictness, topology, isPlacement, opts)
		if err != nil {
			return err
		}
		if len(targets) == 0 {
			return nil
		}
		if opts.ConfigureHashedTags || topology == vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone {
			policies = append(policies, newGroupedAntiAffinityPolicy(self, targets, strictness, topology))
		} else {
			for _, target := range targets {
				policies = append(policies, newAntiAffinityPolicy(target, strictness, topology))
			}
		}
		tags = append(tags, attachments...)
		return nil
	}

	// addTopology adds the affinity and anti-affinity policies for a topology.
	// Terms required during execution are only added when the opts allow.
	addTopology := func(topology vimtypes.VmPlacementPolicyVmPlacementPolicyTopology) error {
		if err := forEachAffinityTermSet(affinity, opts.ConfigureRequiredDuringExecution,
			func(strictness vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness,
				terms, _ []vmopv1.VMAffinityTerm) error {

				return addAffinity(terms, strictness, topology)
			}); err != nil {

			return err
		}
		return forEachAffinityTermSet(affinity, opts.ConfigureRequiredDuringExecution,
			func(strictness vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness,
				_, terms []vmopv1.VMAffinityTerm) error {

				return addAntiAffinity(terms, strictness, topology)
			})
	}

	for _, topology := range eligibleAffinityTopologies(opts) {
		if err := addTopology(topology); err != nil {
			return nil, nil, err
		}
	}
	if opts.ConfigureHashedTags {
		var err error
		policies, err = normalizeAffinityPolicies(policies)
		if err != nil {
			return nil, nil, err
		}
	}
	return policies, normalizeTagNames(tags), nil
}

// forEachAffinityTermSet calls fn once per strictness with the VM's affinity
// and anti-affinity terms of that strictness. Terms required during execution
// are only visited when requiredDuringExecution is true. It is shared by
// policy generation and desired Tag calculation so they cannot drift apart.
func forEachAffinityTermSet(
	affinity *vmopv1.AffinitySpec,
	requiredDuringExecution bool,
	fn func(
		strictness vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness,
		affinityTerms, antiTerms []vmopv1.VMAffinityTerm) error) error {

	var af vmopv1.VMAffinitySpec
	var aaf vmopv1.VMAntiAffinitySpec
	if affinity != nil {
		if affinity.VMAffinity != nil {
			af = *affinity.VMAffinity
		}
		if affinity.VMAntiAffinity != nil {
			aaf = *affinity.VMAntiAffinity
		}
	}

	if err := fn(
		vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessPreferredDuringPlacementPreferredDuringExecution,
		af.PreferredDuringSchedulingPreferredDuringExecution,
		aaf.PreferredDuringSchedulingPreferredDuringExecution); err != nil {

		return err
	}
	if err := fn(
		vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementPreferredDuringExecution,
		af.RequiredDuringSchedulingPreferredDuringExecution,
		aaf.RequiredDuringSchedulingPreferredDuringExecution); err != nil {

		return err
	}
	if requiredDuringExecution {
		return fn(
			vimtypes.VmPlacementPolicyVmPlacementPolicyStrictnessRequiredDuringPlacementRequiredDuringExecution,
			af.RequiredDuringSchedulingRequiredDuringExecution,
			aaf.RequiredDuringSchedulingRequiredDuringExecution)
	}
	return nil
}

// eligibleAffinityTopologies returns the topologies the opts allow rules for,
// zone first and then host.
func eligibleAffinityTopologies(
	opts AffinityOpts) []vimtypes.VmPlacementPolicyVmPlacementPolicyTopology {

	var topologies []vimtypes.VmPlacementPolicyVmPlacementPolicyTopology
	if opts.ConfigureZoneRules {
		topologies = append(topologies, vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone)
	}
	if opts.ConfigureHostRules {
		topologies = append(topologies, vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost)
	}
	return topologies
}

// calculateAffinityTags selects the original or mutable AF tag calculation.
func calculateAffinityTags(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	pairs []LabelPair,
	strictness vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness,
	topology vimtypes.VmPlacementPolicyVmPlacementPolicyTopology,
	isPlacement bool,
	opts AffinityOpts) ([]vimtypes.TagId, []string, error) {

	if opts.ConfigureHashedTags {
		return calculateHashedAffinityTags(ctx, vm, pairs, strictness, topology, isPlacement)
	}

	targets, tags := calculateOriginalAffinityTags(vm, pairs, opts.ConfigureTagPrefix)
	return targets, tags, nil
}

// calculateOriginalAffinityTags returns original target tags and the subset
// whose source labels this VM carries. Mutable affinity prefixes these names;
// the legacy path retains bare key:value names for both AF and AAF.
func calculateOriginalAffinityTags(vm *vmopv1.VirtualMachine, pairs []LabelPair, useTagPrefix bool) ([]vimtypes.TagId, []string) {
	labels := kubeutil.RemoveVMOperatorLabels(vm.Labels)
	targets := make([]vimtypes.TagId, 0, len(pairs))
	var tags []string
	for _, pair := range pairs {
		original := pair.Key + ":" + pair.Value
		if useTagPrefix {
			original = TagName(pair.Key, pair.Value)
		}
		targets = append(targets, affinityNameID(vm.Namespace, original))
		if value, exists := labels[pair.Key]; exists && value == pair.Value {
			tags = append(tags, original)
		}
	}
	return targets, tags
}

// calculateHashedAffinityTags derives AF hashes and local label-derived Tags.
// Placement targets the original names; both create and placement attach the
// original and hashed tags when this VM carries the source label.
func calculateHashedAffinityTags(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	pairs []LabelPair,
	strictness vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness,
	topology vimtypes.VmPlacementPolicyVmPlacementPolicyTopology,
	isPlacement bool) ([]vimtypes.TagId, []string, error) {

	labels := kubeutil.RemoveVMOperatorLabels(vm.Labels)
	var targets []vimtypes.TagId
	var tags []string
	for _, pair := range pairs {
		policyHash, err := NewAffinityPolicyHash(AffinityPolicyTypeAffinity, strictness, topology, []LabelPair{pair})
		if err != nil {
			// Skip the invalid pair, as is done for an invalid selector.
			pkglog.FromContextOrDefault(ctx).Error(err, "invalid affinity target", "key", pair.Key, "value", pair.Value)
			continue
		}
		original := TagName(pair.Key, pair.Value)
		target := policyHash.TagName
		if isPlacement {
			target = original
		}
		targets = append(targets, affinityNameID(vm.Namespace, target))
		if value, exists := labels[pair.Key]; exists && value == pair.Value {
			tags = append(tags, original, policyHash.TagName)
		}
	}
	return targets, tags, nil
}

// calculateAntiAffinityTags selects original targets with either an empty self
// tag for the legacy path or a hashed self tag for mutable AAF.
func calculateAntiAffinityTags(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	pairs []LabelPair,
	strictness vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness,
	topology vimtypes.VmPlacementPolicyVmPlacementPolicyTopology,
	isPlacement bool,
	opts AffinityOpts) ([]vimtypes.TagId, vimtypes.TagId, []string, error) {

	if opts.ConfigureHashedTags {
		return calculateHashedAntiAffinityTags(ctx, vm, pairs, strictness,
			topology, isPlacement, opts.ConfigureDerivedAntiAffinityTargets)
	}
	targets, tags := calculateOriginalAffinityTags(vm, pairs, opts.ConfigureTagPrefix)
	return targets, vimtypes.TagId{}, tags, nil
}

// calculateHashedAntiAffinityTags combines canonical targets with a hashed
// self tag that is always attached to the requesting VM. The targets are the
// original tags, or, when derived is true, the policy's derived target tags
// plus the original tags at placement. With derived set, the requesting VM also
// carries the derived target tag of each source label it carries.
func calculateHashedAntiAffinityTags(
	ctx context.Context,
	vm *vmopv1.VirtualMachine,
	pairs []LabelPair,
	strictness vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness,
	topology vimtypes.VmPlacementPolicyVmPlacementPolicyTopology,
	isPlacement bool,
	derived bool) ([]vimtypes.TagId, vimtypes.TagId, []string, error) {

	if len(pairs) == 0 {
		return nil, vimtypes.TagId{}, nil, nil
	}
	policyHash, err := NewAffinityPolicyHash(AffinityPolicyTypeGroupedAntiAffinity, strictness, topology, pairs)
	if err != nil {
		// Skip the invalid policy, as is done for an invalid selector.
		pkglog.FromContextOrDefault(ctx).Error(err, "invalid anti-affinity targets")
		return nil, vimtypes.TagId{}, nil, nil
	}
	targets, tags := calculateOriginalAffinityTags(vm, policyHash.Targets, true)
	if derived {
		labels := kubeutil.RemoveVMOperatorLabels(vm.Labels)
		derivedTargets := make([]vimtypes.TagId, 0, len(targets))
		for _, pair := range policyHash.Targets {
			name := GroupedAntiAffinityTargetTagName(policyHash, pair)
			derivedTargets = append(derivedTargets, affinityNameID(vm.Namespace, name))
			if value, exists := labels[pair.Key]; exists && value == pair.Value {
				tags = append(tags, name)
			}
		}
		if isPlacement {
			targets = slices.Concat(derivedTargets, targets)
		} else {
			targets = derivedTargets
		}
	}
	self := affinityNameID(vm.Namespace, policyHash.TagName)
	tags = append(tags, policyHash.TagName)
	return targets, self, tags, nil
}

func newAffinityPolicy(target vimtypes.TagId,
	strictness vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness,
	topology vimtypes.VmPlacementPolicyVmPlacementPolicyTopology) *vimtypes.VmVmAffinity {

	return &vimtypes.VmVmAffinity{
		AffinedVmsTag:    target,
		PolicyStrictness: string(strictness),
		PolicyTopology:   string(topology),
	}
}

func newAntiAffinityPolicy(target vimtypes.TagId,
	strictness vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness,
	topology vimtypes.VmPlacementPolicyVmPlacementPolicyTopology) *vimtypes.VmVmAntiAffinity {

	return &vimtypes.VmVmAntiAffinity{
		AntiAffinedVmsTag: target,
		PolicyStrictness:  string(strictness),
		PolicyTopology:    string(topology),
	}
}

func newGroupedAntiAffinityPolicy(self vimtypes.TagId, targets []vimtypes.TagId,
	strictness vimtypes.VmPlacementPolicyVmPlacementPolicyStrictness,
	topology vimtypes.VmPlacementPolicyVmPlacementPolicyTopology) *vimtypes.VmToVmGroupsAntiAffinity {

	return &vimtypes.VmToVmGroupsAntiAffinity{
		SelfTag:                self,
		AntiAffinedVmGroupTags: targets,
		PolicyStrictness:       string(strictness),
		PolicyTopology:         string(topology),
	}
}

func affinityNameID(namespace, name string) vimtypes.TagId {
	return vimtypes.TagId{NameId: &vimtypes.TagIdNameId{Tag: name, Category: namespace}}
}

// affinityTargetsForTopology resolves selectors only for terms with this topology.
func affinityTargetsForTopology(ctx context.Context, terms []vmopv1.VMAffinityTerm,
	topology vimtypes.VmPlacementPolicyVmPlacementPolicyTopology) []LabelPair {

	var topologyKey string
	switch topology {
	case vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyHost:
		topologyKey = corev1.LabelHostname
	case vimtypes.VmPlacementPolicyVmPlacementPolicyTopologyVSphereZone:
		topologyKey = corev1.LabelTopologyZone
	default:
		return nil
	}
	var targets []LabelPair
	for _, term := range terms {
		if term.TopologyKey != topologyKey {
			continue
		}
		pairs, err := extractLabelPairsFromSelector(term.LabelSelector)
		if err != nil {
			pkglog.FromContextOrDefault(ctx).V(4).Error(err, "invalid label selector")
			continue
		}
		targets = append(targets, pairs...)
	}
	return targets
}

// extractLabelPairsFromSelector resolves MatchLabels and In expressions without
// deduplicating pairs. An unsupported operator invalidates the entire selector.
func extractLabelPairsFromSelector(selector *metav1.LabelSelector) ([]LabelPair, error) {
	if selector == nil {
		return nil, nil
	}

	var pairs []LabelPair
	for key, value := range selector.MatchLabels {
		pairs = append(pairs, LabelPair{Key: key, Value: value})
	}
	for _, expr := range selector.MatchExpressions {
		if expr.Operator != metav1.LabelSelectorOpIn {
			return nil, fmt.Errorf("unsupported MatchExpression operator %q, only 'In' is supported", expr.Operator)
		}
		for _, value := range expr.Values {
			pairs = append(pairs, LabelPair{Key: expr.Key, Value: value})
		}
	}
	slices.SortFunc(pairs, func(a, b LabelPair) int {
		return strings.Compare(TagName(a.Key, a.Value), TagName(b.Key, b.Value))
	})
	return pairs, nil
}

// recordCreateAffinityState records generated policies and actual managed tag
// additions. Class policies remain outside the builder's ownership receipt.
func recordCreateAffinityState(spec *vimtypes.VirtualMachineConfigSpec,
	policies []vimtypes.BaseVmPlacementPolicy, tags []string) error {

	record, err := affinityPolicyRecordAsString(policies)
	if err != nil {
		return err
	}
	if old, _ := object.OptionValueList(spec.ExtraConfig).GetString(ExtraConfigPlacementPoliciesKey); len(policies) != 0 || old != "" {
		spec.ExtraConfig = pkgutil.OptionValues(spec.ExtraConfig).Merge(
			&vimtypes.OptionValue{Key: ExtraConfigPlacementPoliciesKey, Value: record},
		)
	}
	if old, _ := object.OptionValueList(spec.ExtraConfig).GetString(ExtraConfigVMTagsKey); len(tags) != 0 || old != "" {
		spec.ExtraConfig = pkgutil.OptionValues(spec.ExtraConfig).Merge(
			&vimtypes.OptionValue{Key: ExtraConfigVMTagsKey, Value: strings.Join(tags, ",")},
		)
	}
	return nil
}

// setAffinityTagsDuringCreateVM adds a tag-add operation to spec for each tag
// in tags, skipping tags that already have one.
//
// It is called while building both the create ConfigSpec and the placement
// ConfigSpec. The placement spec is a copy of the create spec, so it already
// has the create-time additions; skipping them avoids adding each tag twice.
//
// The existing operations are copied first, so changes to spec never affect
// the spec it was copied from.
//
// This only edits the pending spec. It never detaches tags from an existing
// VM; ReconcileVMTagsDuringVMUpdate does that on update and cleanup.
func setAffinityTagsDuringCreateVM(vm *vmopv1.VirtualMachine, spec *vimtypes.VirtualMachineConfigSpec, tags []string) {
	// Copy the existing operations so spec does not share memory with the
	// spec it was copied from, such as the create ConfigSpec.
	if len(spec.TagSpecs) != 0 {
		tagSpecs := make([]vimtypes.TagSpec, 0, len(spec.TagSpecs)+len(tags))
		for _, tag := range spec.TagSpecs {
			if tag.Id.NameId != nil {
				nameID := *tag.Id.NameId
				tag.Id.NameId = &nameID
			}
			tagSpecs = append(tagSpecs, tag)
		}
		spec.TagSpecs = tagSpecs
	}

	present := sets.New[string]()
	for _, tag := range spec.TagSpecs {
		if tag.Operation == vimtypes.ArrayUpdateOperationAdd &&
			tag.Id.NameId != nil && tag.Id.NameId.Category == vm.Namespace {
			present.Insert(tag.Id.NameId.Tag)
		}
	}
	for _, name := range tags {
		if present.Has(name) {
			continue
		}
		spec.TagSpecs = append(spec.TagSpecs, vimtypes.TagSpec{
			ArrayUpdateSpec: vimtypes.ArrayUpdateSpec{Operation: vimtypes.ArrayUpdateOperationAdd},
			Id:              affinityNameID(vm.Namespace, name),
		})
		present.Insert(name)
	}
}

// normalizeAffinityPolicies sorts policies by their serialized form and drops
// duplicates. The deterministic result keeps the recorded policy snapshot
// stable regardless of term order in the VM spec.
func normalizeAffinityPolicies(policies []vimtypes.BaseVmPlacementPolicy) ([]vimtypes.BaseVmPlacementPolicy, error) {
	type entry struct {
		key    string
		policy vimtypes.BaseVmPlacementPolicy
	}
	entries := make([]entry, 0, len(policies))
	for _, policy := range policies {
		data, err := json.Marshal(policy)
		if err != nil {
			return nil, fmt.Errorf("marshal affinity policy: %w", err)
		}
		entries = append(entries, entry{string(data), policy})
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.key, b.key) })
	entries = slices.CompactFunc(entries, func(a, b entry) bool { return a.key == b.key })
	var result []vimtypes.BaseVmPlacementPolicy
	for _, entry := range entries {
		result = append(result, entry.policy)
	}
	return result, nil
}

// affinityPolicyRecord is the JSON document stored in the VM's ExtraConfig
// under ExtraConfigPlacementPoliciesKey.
type affinityPolicyRecord struct {
	Policies []vimtypes.BaseVmPlacementPolicy `json:"policies,omitempty"`
}

// affinityPolicyRecordAsString returns the serialized affinityPolicyRecord for policies.
func affinityPolicyRecordAsString(policies []vimtypes.BaseVmPlacementPolicy) (string, error) {
	data, err := json.Marshal(affinityPolicyRecord{Policies: policies})
	if err != nil {
		return "", fmt.Errorf("marshal affinity policy record: %w", err)
	}
	return string(data), nil
}

// reconcileAffinityPolicies compares a deterministic policy-only snapshot and
// emits changed policies and their receipt into the same configuration task.
// It never reads or writes tag attachments; the complete-set writer owns those.
// VmPlacementPolicies specifies additional policies, not a replacement of the
// VM's existing compute-policy associations. Preserve other outgoing policies
// while recording only the generated policies owned by this reconciler.
// Clearing policies records an empty snapshot; backend policy garbage collection
// follows attachment removal rather than an explicit policy delete operation.
func reconcileAffinityPolicies(
	config *vimtypes.VirtualMachineConfigInfo, spec *vimtypes.VirtualMachineConfigSpec,
	desired []vimtypes.BaseVmPlacementPolicy) error {

	policies, err := normalizeAffinityPolicies(desired)
	if err != nil {
		return err
	}
	record, err := affinityPolicyRecordAsString(policies)
	if err != nil {
		return err
	}
	var old string
	if config != nil {
		old, _ = object.OptionValueList(config.ExtraConfig).GetString(ExtraConfigPlacementPoliciesKey)
	}
	if old == record || old == "" && len(policies) == 0 {
		return nil
	}
	spec.VmPlacementPolicies = append(slices.Clone(spec.VmPlacementPolicies), policies...)
	spec.ExtraConfig = pkgutil.OptionValues(spec.ExtraConfig).Merge(
		&vimtypes.OptionValue{Key: ExtraConfigPlacementPoliciesKey, Value: record},
	)
	return nil
}

// setAffinityTagsVersion records the current affinity tag version in the
// config spec's ExtraConfig.
func setAffinityTagsVersionAsV2(configSpec *vimtypes.VirtualMachineConfigSpec) {
	configSpec.ExtraConfig = pkgutil.OptionValues(configSpec.ExtraConfig).Merge(
		&vimtypes.OptionValue{
			Key:   ExtraConfigAffinityTagsVersionKey,
			Value: AffinityTagsVersion2,
		})
}

// ReconcileLegacyAffinityTagsDuringVMUpdate adds operations to the config spec
// that detach the legacy affinity tags from a VM that has never been
// reconciled with tag CRs. Prior to the TagCR implementation, affinity tags were
// attached as bare "key:value" names with the category as namespace name.
//
// A tag is legacy affinity if satisfies all the following:
// a. it is attached to the VM,
// b. is not one of the tags attached by policy reconciler,
// c. is in the VM's namespace category,
// d. and does not have the AffinityTagPrefix.
// The attachedTagIDs parameter is the list of
// tag IDs attached to the VM. Once the operations are added, the VM is stamped
// with the affinity tag version in the same config spec, so a failed
// reconfigure is retried.
//
// This is a no-op unless the VMHardAffinityDuringExecution capability is
// enabled, since only then are the new tags in use. It is also a no-op when the
// VM was not created at v1alpha5, according to the
// CreatedAtSchemaVersionAnnotationKey annotation, or is already at
// AffinityTagsVersion2. A VM with no version, or with any
// other version, is processed. The tag lookups only happen until the VM is
// stamped with AffinityTagsVersion2.
func ReconcileLegacyAffinityTagsDuringVMUpdate(
	ctx context.Context,
	mgr *tags.Manager,
	vm *vmopv1.VirtualMachine,
	config *vimtypes.VirtualMachineConfigInfo,
	configSpec *vimtypes.VirtualMachineConfigSpec,
	attachedTagIDs []string) error {

	if config == nil || mgr == nil ||
		!pkgcfg.FromContext(ctx).Features.VMHardAffinityDuringExecution {

		return nil
	}

	// Only VMs first created at v1alpha5 can have legacy affinity tags.
	if vm.Annotations[pkgconst.CreatedAtSchemaVersionAnnotationKey] !=
		vmopv1a5.GroupVersion.Version {
		return nil
	}

	logger := pkglog.FromContextOrDefault(ctx)

	ec := object.OptionValueList(config.ExtraConfig)
	if v, _ := ec.GetString(ExtraConfigAffinityTagsVersionKey); v == AffinityTagsVersion2 {
		return nil
	}
	if _, ok := ec.GetString(ExtraConfigVMTagsKey); ok {
		setAffinityTagsVersionAsV2(configSpec)
		logger.Info("Marking VM with affinity tags version",
			"key", ExtraConfigAffinityTagsVersionKey,
			"version", AffinityTagsVersion2)
		return nil
	}

	// lower/trim the attachedTagIDs/policyTagIDs while comparing.
	var policyTagIDs []string
	if v, _ := object.OptionValueList(config.ExtraConfig).GetString(
		policy.ExtraConfigPolicyTagsKey); v != "" {

		for _, id := range strings.Split(v, ",") {
			policyTagIDs = append(policyTagIDs,
				strings.ToLower(strings.TrimSpace(id)))
		}
	}

	var candidates []string
	for _, id := range attachedTagIDs {
		if !slices.Contains(policyTagIDs,
			strings.ToLower(strings.TrimSpace(id))) {
			candidates = append(candidates, id)
		}
	}

	var removed int
	if len(candidates) > 0 {
		// A VM's namespace category may not exist, in which case none of the
		// attached tags are legacy affinity tags.
		category, err := mgr.GetCategory(ctx, vm.Namespace)
		if err == nil {
			for _, id := range candidates {
				tag, err := mgr.GetTag(ctx, id)
				if err != nil {
					return fmt.Errorf("failed to get tag %s: %w", id, err)
				}
				if tag.CategoryID != category.ID ||
					strings.HasPrefix(tag.Name, AffinityTagPrefix) {

					continue
				}
				removeLegacyAffinityTagFromVM(vm, configSpec, tag.Name)
				removed++
				logger.Info("Removing legacy affinity tag",
					"tag", tag.Name, "category", vm.Namespace)
			}
		} else if !pkgutil.IsNotFoundError(err) {
			return fmt.Errorf(
				"failed to get tag category %q: %w", vm.Namespace, err)
		}
	}

	setAffinityTagsVersionAsV2(configSpec)

	logger.Info("Affinity tags successfully upgraded to v2",
		"key", ExtraConfigAffinityTagsVersionKey,
		"version", AffinityTagsVersion2,
		"upgradedTagCount", removed)

	return nil
}

// removeLegacyAffinityTagFromVM adds an operation to the config spec that
// detaches the named legacy affinity tag, in the VM's namespace category, from
// the VM. It is a no-op if the operation is already present.
func removeLegacyAffinityTagFromVM(
	vm *vmopv1.VirtualMachine,
	configSpec *vimtypes.VirtualMachineConfigSpec,
	name string) {

	if !slices.ContainsFunc(configSpec.TagSpecs, func(t vimtypes.TagSpec) bool {
		if t.Operation != vimtypes.ArrayUpdateOperationRemove {
			return false
		}
		if t.Id.NameId == nil {
			return false
		}
		return t.Id.NameId.Tag == name &&
			t.Id.NameId.Category == vm.Namespace
	}) {
		configSpec.TagSpecs = append(configSpec.TagSpecs, vimtypes.TagSpec{
			Operation: vimtypes.ArrayUpdateOperationRemove,
			Id: vimtypes.TagId{
				NameId: &vimtypes.TagIdNameId{
					Tag:      name,
					Category: vm.Namespace,
				},
			},
		})
	}
}
