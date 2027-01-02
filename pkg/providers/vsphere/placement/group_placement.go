// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package placement

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/vim25"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	"k8s.io/apimachinery/pkg/util/sets"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkglog "github.com/vmware-tanzu/vm-operator/pkg/log"
)

// GroupPlacement places the given group members together via a DRS
// PlaceVmsXCluster call.
//
// Each mapping's ZoneName holds the VM's topology.kubernetes.io/zone label. An
// empty ZoneName means the VM has no pinned zone.
//
// Deleting zones are excluded unless every VM is pinned to the same zone.
// Admission restricts new VMs pinned to deleting zones to privileged accounts
// and CAPV service accounts, regardless of the VM's labels identifying its owner.
//
// Placement candidates are constrained to a single zone only when every VM has
// the same, non-empty zone. Each pinned zone must be a placement candidate, and
// each recommendation must honor the VM's pinned zone, regardless of feature flags.
// A violation fails placement for the entire group.
//
// When VMHardAffinityDuringExecution is enabled, each VM's zone is also sent as
// its CandidateVsphereZone. The field is omitted when the feature is disabled.
//
// Each mapping's AllowedZones further limits where the VM may be placed. It is
// enforced like a pinned zone, and a single allowed zone is also sent as the
// VM's CandidateVsphereZone. PlaceVmsXCluster cannot be told about a VM's
// several allowed zones, or about any when the feature is disabled. If it then
// recommends a zone that a VM is not allowed in, placement is tried once more
// with only the zones that all of the limited VMs are allowed in.
func GroupPlacement(
	ctx context.Context,
	client ctrlclient.Client,
	vcClient *vim25.Client,
	finder *find.Finder,
	namespace, childRPName string,
	vmPlacementInputs []VMPlacementInput) (map[string]Result, error) {

	// Honor a shared, admitted zone override, including a deleting zone.
	sharedZone := sharedZoneName(vmPlacementInputs)

	candidates, err := getPlacementCandidates(ctx, client, vcClient, sharedZone, namespace, childRPName)
	if err != nil {
		return nil, fmt.Errorf("failed to get placement candidates: %w", err)
	}
	if len(candidates) == 0 {
		return nil, ErrNoPlacementCandidates
	}

	// Build the mappings sent to PlaceVmsXCluster, where ZoneName is the VM's
	// candidate zone. A VM's zone must be a key in candidates (zone name to RP
	// MoIDs).
	candidateMappings := make([]VMPlacementInput, len(vmPlacementInputs))
	vmZones := make(map[string]sets.Set[string], len(vmPlacementInputs))
	hasAllowedZones := false
	for i, m := range vmPlacementInputs {
		candidateMappings[i].ConfigSpec = m.ConfigSpec

		zones, err := groupMemberZones(m, candidates)
		if err != nil {
			return nil, err
		}

		// Only VMs limited to some zones require zone validation.
		if zones.Len() == 0 {
			continue
		}
		vmZones[m.ConfigSpec.Name] = zones
		if zones.Len() == 1 {
			// CandidateVsphereZone takes a single zone, so a VM allowed in
			// several cannot be limited to them this way.
			candidateMappings[i].ZoneName = zones.UnsortedList()[0]
		}
		if m.AllowedZones.Len() > 0 {
			hasAllowedZones = true
		}
	}

	if !hasAllowedZones {
		return placeGroupInCandidates(
			ctx, vcClient, finder, candidates, candidateMappings, vmZones)
	}

	if len(vmZones) == len(vmPlacementInputs) {
		// Every VM is limited to some zones, so no other zone is of use.
		union := sets.New[string]()
		for _, zones := range vmZones {
			union = union.Union(zones)
		}
		candidates = limitCandidatesToZones(candidates, union)
	}

	results, err := placeGroupInCandidates(
		ctx, vcClient, finder, candidates, candidateMappings, vmZones)
	if !errors.Is(err, ErrGroupPlacementZoneMismatch) {
		return results, err
	}

	// PlaceVmsXCluster was not told about every VM's zones, and chose one that a
	// VM is not allowed in. It could keep doing so, so try once more with only
	// the zones that all of the limited VMs are allowed in, if there are any.
	var common sets.Set[string]
	for _, zones := range vmZones {
		if common == nil {
			common = zones
		} else {
			common = common.Intersection(zones)
		}
	}
	commonCandidates := limitCandidatesToZones(candidates, common)
	if len(commonCandidates) == 0 || len(commonCandidates) == len(candidates) {
		return nil, err
	}

	pkglog.FromContextOrDefault(ctx).Info(
		"Retrying group placement in the zones allowed by all members",
		"zones", sets.List(common), "reason", err.Error())

	return placeGroupInCandidates(
		ctx, vcClient, finder, commonCandidates, candidateMappings, vmZones)
}

// groupMemberZones returns the candidate zones that the VM is limited to by its
// pinned zone and its AllowedZones, or nil if it has neither. It returns an
// error if that leaves the VM without a candidate zone.
func groupMemberZones(
	m VMPlacementInput,
	candidates map[string][]string) (sets.Set[string], error) {

	if m.ZoneName != "" {
		if _, ok := candidates[m.ZoneName]; !ok {
			return nil, fmt.Errorf("for VM %s zone %s is not a placement candidate: %w",
				m.ConfigSpec.Name, m.ZoneName, ErrNoPlacementCandidates)
		}
		if m.AllowedZones.Len() > 0 && !m.AllowedZones.Has(m.ZoneName) {
			return nil, fmt.Errorf("for VM %s zone %s is not one of its allowed zones %s: %w",
				m.ConfigSpec.Name, m.ZoneName,
				strings.Join(sets.List(m.AllowedZones), ","), ErrNoPlacementCandidates)
		}
		return sets.New(m.ZoneName), nil
	}

	if m.AllowedZones.Len() == 0 {
		return nil, nil
	}

	zones := m.AllowedZones.Intersection(sets.KeySet(candidates))
	if zones.Len() == 0 {
		return nil, fmt.Errorf("for VM %s none of its allowed zones %s is a placement candidate: %w",
			m.ConfigSpec.Name,
			strings.Join(sets.List(m.AllowedZones), ","), ErrNoPlacementCandidates)
	}
	return zones, nil
}

// limitCandidatesToZones returns the candidates that are in the given zones.
func limitCandidatesToZones(
	candidates map[string][]string,
	zones sets.Set[string]) map[string][]string {

	limited := make(map[string][]string, zones.Len())
	for zoneName, rpMoIDs := range candidates {
		if zones.Has(zoneName) {
			limited[zoneName] = rpMoIDs
		}
	}
	return limited
}

// placeGroupInCandidates places the VMs in the given candidates (zone name to
// RP MoIDs) with a single PlaceVmsXCluster call. vmZones holds, by VM name, the
// zones each VM is limited to. ErrGroupPlacementZoneMismatch is returned if a
// VM's recommended zone is not one of them.
func placeGroupInCandidates(
	ctx context.Context,
	vcClient *vim25.Client,
	finder *find.Finder,
	candidates map[string][]string,
	vmPlacementInputs []VMPlacementInput,
	vmZones map[string]sets.Set[string]) (map[string]Result, error) {

	needDatastorePlacement := pkgcfg.FromContext(ctx).Features.FastDeploy

	recommendations, err := getGroupPlacementRecommendations(
		ctx,
		vcClient,
		finder,
		candidates,
		vmPlacementInputs,
		needDatastorePlacement)
	if err != nil {
		return nil, err
	}

	// Invert candidates (zone name to RP MoIDs) so a recommended RP can be
	// mapped back to its zone.
	resourcePoolToZoneName := make(map[string]string, len(candidates))
	for zoneName, rpMoIDs := range candidates {
		for _, rpMoID := range rpMoIDs {
			resourcePoolToZoneName[rpMoID] = zoneName
		}
	}

	results := make(map[string]Result, len(recommendations))
	for vmName, recommendation := range recommendations {
		zoneName, ok := resourcePoolToZoneName[recommendation.PoolMoRef.Value]
		if !ok {
			// This should never happen: placement returned a non-candidate RP.
			return nil, fmt.Errorf("no zone assignment for ResourcePool %s",
				recommendation.PoolMoRef.Value)
		}

		// Reject recommendations outside the VM's zones, even when the feature
		// flag prevents sending CandidateVsphereZone to PlaceVmsXCluster.
		if want := vmZones[vmName]; want.Len() > 0 && !want.Has(zoneName) {
			return nil, fmt.Errorf("%w: VM %s requested zone %s, recommended zone %s",
				ErrGroupPlacementZoneMismatch, vmName,
				strings.Join(sets.List(want), ","), zoneName)
		}

		if needDatastorePlacement {
			// Get the name and type of the datastores.
			if err := getDatastoreProperties(ctx, vcClient, &recommendation); err != nil {
				return nil, err
			}
		}

		result := Result{
			ZoneName:   zoneName,
			PoolMoRef:  recommendation.PoolMoRef,
			HostMoRef:  recommendation.HostMoRef,
			Datastores: recommendation.Datastores,
		}

		results[vmName] = result
	}

	return results, nil
}

// sharedZoneName returns the zone name if every input has the same,
// non-empty zone. Otherwise, it returns an empty string.
func sharedZoneName(vmPlacementInputs []VMPlacementInput) string {
	if len(vmPlacementInputs) == 0 || vmPlacementInputs[0].ZoneName == "" {
		return ""
	}
	for _, m := range vmPlacementInputs[1:] {
		if m.ZoneName != vmPlacementInputs[0].ZoneName {
			return ""
		}
	}
	return vmPlacementInputs[0].ZoneName
}

func getGroupPlacementRecommendations(
	ctx context.Context,
	vcClient *vim25.Client,
	finder *find.Finder,
	candidates map[string][]string,
	vmPlacementInputs []VMPlacementInput,
	needDatastorePlacement bool) (map[string]Recommendation, error) {

	var candidateRPMoRefs []vimtypes.ManagedObjectReference

	for _, rpMoIDs := range candidates {
		for _, rpMoID := range rpMoIDs {
			rpMoRef := vimtypes.ManagedObjectReference{
				Type:  string(vimtypes.ManagedObjectTypeResourcePool),
				Value: rpMoID,
			}
			candidateRPMoRefs = append(candidateRPMoRefs, rpMoRef)
		}
	}

	return getClusterPlacementRecommendations(
		ctx,
		vcClient,
		finder,
		candidateRPMoRefs,
		vmPlacementInputs,
		true,
		needDatastorePlacement)
}
