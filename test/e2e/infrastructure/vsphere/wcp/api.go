// Copyright (c) 2020-2025 Broadcom. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package wcp

// WorkloadManagementAPI exposes the vCenter and WCP operations the e2e framework
// needs to set up and tear down test infrastructure: Supervisor and namespace
// management, VM classes, content libraries, zones, tags and compute policies.
// It is deliberately a minimal subset of the vCenter APIs, not a faithful
// mirror of them.
//
// There are two implementations. wcpVCClient talks to the vCenter REST API
// and is preferred. wcpDcliClient runs DCLI commands over SSH. The VAPI client
// embeds the DCLI client, so any method it does not implement runs through
// DCLI. See NewWCPAPIClient and E2E_WCP_BACKEND for how one is selected.
//
// Failures that carry a server response implement ResponseError, so callers can
// match on the VAPI error type with either implementation.
type WorkloadManagementAPI interface {
	// Close releases the resources, e.g. SSH connections, held by the client.
	Close() error

	// Supervisor Cluster CRUD
	ListSupervisorSummary() (SupervisorSummaryList, error)

	// Namespace CRUD
	ListClusters() ([]WCPClusterDetails, error)
	GetCluster(string) (WCPClusterDetails, error)
	GetNamespace(string) (NamespaceDetails, error)
	GetNamespaceV2(string) (NamespaceDetails, error)
	CreateNamespaceWithSpecs(clusterMoid, namespace string, storageSpecs []StorageSpec, vmsvcSpec VMServiceSpecDetails) error
	CreateNamespaceWithVMReservation(namespace, zone, supervisorID string, storageSpecs []StorageSpec, vmsvcSpec VMServiceSpecDetails, vmClassNameToReservedCount map[string]int) error
	CreateNamespaceWithNetwork(clusterMoid, namespace string, storageSpecs []StorageSpec, vmsvcSpec VMServiceSpecDetails, network *NameSpaceNetworkInfo) error
	DeleteNamespace(namespace string) error
	SetNamespaceStorageSpecs(namespace string, specs []StorageSpec) error

	GetVirtualMachine(vmMoid string) (VirtualMachineDetails, error)

	// Namespaces Authz
	CreateNamespacePermissions(user Principal, namespace string, level AccessType) error
	RemoveNamespacePermissions(principal Principal, namespace string) error

	// VMService APIs.
	// GetVMClassInfo returns info about a given VMClass.
	GetVMClassInfo(vmClass string) (VMClassInfo, error)

	// ListVMClasses lists all the VMClasses in the VC.
	ListVMClasses() ([]VMClassInfo, error)

	// CreateVMClass creates VMClass with given spec in the VC.
	CreateVMClass(createSpec VMClassSpec) error

	// UpdateVMClass updates an existing VMClass in the VC.
	UpdateVMClass(updateSpec VMClassSpec) error

	// DeleteVMClass deletes specified VMClass from the VC.
	DeleteVMClass(vmClass string) error

	// UpdateNamespaceVMServiceSpec updates namespace instance for changes made w.r.t. VMService specs.
	UpdateNamespaceVMServiceSpec(namespaceName string, updateSpec NamespaceUpdateVMserviceSpec) error

	// ListContentLibraries lists all the content libraries in the VC
	ListContentLibraries() ([]string, error)

	// GetContentLibrary returns a ContentLibrary via an ID.
	GetContentLibrary(id string) (ContentLibraryInfo, error)

	// FetchContentLibraryIDByName fetches a content library ID given name of CL ID
	FetchContentLibraryIDByName(name string, libraries []string) (string, error)

	// ListDatastores lists all datastores in vCenter.
	ListDatastores() ([]Datastore, error)

	// CreateLocalContentLibrary creates a local Content Library with the associated storage backing info.
	CreateLocalContentLibrary(name string, storageBackings StorageBackingInfo) (string, error)

	// DeleteLocalContentLibrary deletes a local Content Library.
	DeleteLocalContentLibrary(id string) error

	// CreateSubscribedContentLibrary creates a subscribed Content Library with the given subscription URL and storage backing info.
	CreateSubscribedContentLibrary(name, subscriptionURL, thumbprint string, onDemand bool, storageBackings StorageBackingInfo) (string, error)

	// SyncSubscribedContentLibrary synchronizes the specified content library.
	SyncSubscribedContentLibrary(id string) error

	// DeleteSubscribedContentLibrary deletes a subscribed Content Library.
	DeleteSubscribedContentLibrary(id string) error

	// ListContentLibraryItems returns a list of library item identifiers.
	ListContentLibraryItems(contentLibraryID string) ([]string, error)

	// AssociateContentLibrariesToCluster associates a list of content libraries to a Supervisor Cluster.
	AssociateContentLibrariesToCluster(cluster string, contentLibraries ...ClusterContentLibrarySpec) error

	// AssociateImageRegistryContentLibrariesToNamespace associates a list of Image Registry content libraries to a Supervisor Namespace.
	AssociateImageRegistryContentLibrariesToNamespace(namespace string, contentLibraries ...ContentLibrarySpec) error

	// DisassociateImageRegistryContentLibrariesFromNamespace disassociates the provided list of content libraries from a Supervisor namespace.
	// If they were not already associated, this will be accepted as success.
	DisassociateImageRegistryContentLibrariesFromNamespace(namespace string, contentLibraryIDs ...string) error

	// RegisterVM registers an existing virtual machine as VM Service managed VM.
	RegisterVM(namespace string, vmMoID string) (string, error)

	// CRUD APIs for configuring Key Providers
	CreateKeyProvider(provider string) error
	DeleteKeyProvider(provider string) error
	BackupKeyProvider(provider string) error

	// CRUD APIs for Zones
	ListVSphereZones() (VSphereZoneList, error)
	GetZonesBoundWithSupervisor(supervisorID string) (ZoneList, error)
	UpdateNamespaceWithZones(namespace string, zones []ZoneSpec) error
	DeleteZoneFromNamespace(namespace string, zone string) error
	CreateZoneBindingsWithSupervisor(supervisorID string, zoneBindingSpecs []ZoneBindingSpecs) error
	DeleteZoneBindingsWithSupervisor(supervisorID string, zones string) error

	CreateTagCategory(name, description string) (string, error)
	CreateTag(name, description, categoryID string) (string, error)
	AssignTagsToHost(tagIDs []string, hostID string) error

	// IaaS Policy APIs.
	CreateComputePolicy(spec ComputePolicySpec) (string, error)
	CreateComputePolicyWithSpec(name, description string, capability ComputePolicyCapability, specJSON map[string]any) (string, error)
	GetComputePolicy(policyID string) (ComputePolicyInfo, error)
	DeleteComputePolicy(policyID string) error
	CreateInfraPolicy(spec InfraPolicySpec) error
	DeleteInfraPolicy(name string) error
	UpdateNamespaceWithInfraPolicies(namespace string, policyNames ...string) error
	ListComputePolicyTagUsage(categoryName, tagName string) ([]TagUsageEntry, error)
	GetVMPolicyCompliance(policyID, vmMoid string) (VMPolicyComplianceStatus, error)

	// Host APIs.
	ListHostIDs() ([]string, error)
}
