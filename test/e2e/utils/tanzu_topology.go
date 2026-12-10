// Copyright (c) 2021 VMware, Inc. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"context"
	"fmt"

	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
)

// ZoneHostInfo contains host information for a specific zone.
type ZoneHostInfo struct {
	ZoneName string
	HostIDs  []string
}

func ListAvailabilityZones(ctx context.Context, client ctrlclient.Client) (*topologyv1.AvailabilityZoneList, error) {
	availabilityZoneList := &topologyv1.AvailabilityZoneList{}

	err := client.List(ctx, availabilityZoneList)
	if err != nil {
		return nil, err
	}

	return availabilityZoneList, nil
}

// GetHostsPerZone returns accurate mapping of zone names to their associated host IDs.
func GetHostsPerZone(ctx context.Context, k8sClient ctrlclient.Client, kubeconfigPath string) ([]ZoneHostInfo, error) {
	// Get all availability zones (cluster-scoped)
	availabilityZones, err := ListAvailabilityZones(ctx, k8sClient)
	if err != nil {
		return nil, fmt.Errorf("failed to list availability zones: %w", err)
	}

	// Create vSphere client
	vimClient := vcenter.NewVimClientFromKubeconfigFile(ctx, kubeconfigPath)
	if vimClient == nil {
		return nil, fmt.Errorf("failed to create vSphere client")
	}
	defer vcenter.LogoutVimClient(vimClient)

	var zoneHostInfos []ZoneHostInfo

	// For each availability zone, query its cluster(s) for hosts
	for _, az := range availabilityZones.Items {
		hostIDs, err := getHostsForAvailabilityZone(ctx, vimClient, &az)
		if err != nil {
			return nil, fmt.Errorf("failed to get hosts for zone %s: %w", az.Name, err)
		}

		zoneInfo := ZoneHostInfo{
			ZoneName: az.Name,
			HostIDs:  hostIDs,
		}
		zoneHostInfos = append(zoneHostInfos, zoneInfo)
	}

	return zoneHostInfos, nil
}

// getHostsForAvailabilityZone queries vSphere to get all hosts in the clusters associated with an availability zone.
func getHostsForAvailabilityZone(ctx context.Context, client *vim25.Client, az *topologyv1.AvailabilityZone) ([]string, error) {
	var allHostIDs []string

	// Handle both single and multiple cluster MoIDs
	clusterMoIDs := az.Spec.ClusterComputeResourceMoIDs
	if len(clusterMoIDs) == 0 && az.Spec.ClusterComputeResourceMoId != "" {
		clusterMoIDs = []string{az.Spec.ClusterComputeResourceMoId}
	}

	if len(clusterMoIDs) == 0 {
		return nil, fmt.Errorf("no cluster compute resource MoIDs found for availability zone %s", az.Name)
	}

	// Query each cluster for its hosts
	for _, clusterMoID := range clusterMoIDs {
		hostIDs, err := vsphere.GetHostsForCluster(ctx, client, clusterMoID)
		if err != nil {
			return nil, fmt.Errorf("failed to get hosts for cluster %s: %w", clusterMoID, err)
		}
		allHostIDs = append(allHostIDs, hostIDs...)
	}

	return allHostIDs, nil
}

// GetNamespaceCandidateClusterMoIDs returns the managed object IDs of the
// clusters a VM in the namespace can be placed on. It mirrors how VM Operator
// gets placement candidates: the namespace's resource pool(s) in each of its
// zones, read from the namespaced Zones when workloadDomainIsolation is true or
// from the AvailabilityZones otherwise, and then each pool's owning cluster.
// A namespace associated with several zones yields one cluster per zone.
func GetNamespaceCandidateClusterMoIDs(
	ctx context.Context,
	k8sClient ctrlclient.Client,
	vimClient *vim25.Client,
	namespace string,
	workloadDomainIsolation bool) ([]string, error) {

	var poolMoIDs []string

	if workloadDomainIsolation {
		zones, err := wcp.ListZonesByNamespace(ctx, k8sClient, namespace)
		if err != nil {
			return nil, fmt.Errorf("failed to list zones in namespace %s: %w", namespace, err)
		}
		for _, z := range zones.Items {
			if !z.DeletionTimestamp.IsZero() {
				continue
			}
			poolMoIDs = append(poolMoIDs, z.Spec.ManagedVMs.PoolMoIDs...)
		}
	} else {
		azs, err := ListAvailabilityZones(ctx, k8sClient)
		if err != nil {
			return nil, fmt.Errorf("failed to list availability zones: %w", err)
		}
		for _, az := range azs.Items {
			nsInfo, ok := az.Spec.Namespaces[namespace]
			if !ok {
				continue
			}
			if len(nsInfo.PoolMoIDs) != 0 {
				poolMoIDs = append(poolMoIDs, nsInfo.PoolMoIDs...)
			} else if nsInfo.PoolMoId != "" {
				poolMoIDs = append(poolMoIDs, nsInfo.PoolMoId)
			}
		}
	}

	if len(poolMoIDs) == 0 {
		return nil, fmt.Errorf("no resource pools found for namespace %s", namespace)
	}

	var (
		clusterMoIDs []string
		seen         = map[string]struct{}{}
		pc           = property.DefaultCollector(vimClient)
	)

	for _, poolMoID := range poolMoIDs {
		var rp mo.ResourcePool
		if err := pc.RetrieveOne(
			ctx,
			vimtypes.ManagedObjectReference{Type: "ResourcePool", Value: poolMoID},
			[]string{"owner"},
			&rp); err != nil {

			return nil, fmt.Errorf("failed to get owner of resource pool %s: %w", poolMoID, err)
		}

		if rp.Owner.Type != "ClusterComputeResource" {
			continue
		}
		if _, ok := seen[rp.Owner.Value]; !ok {
			seen[rp.Owner.Value] = struct{}{}
			clusterMoIDs = append(clusterMoIDs, rp.Owner.Value)
		}
	}

	if len(clusterMoIDs) == 0 {
		return nil, fmt.Errorf("no clusters own the resource pools %v of namespace %s", poolMoIDs, namespace)
	}

	return clusterMoIDs, nil
}
