// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"time"
)

// Config represents the internal configuration of VM Operator. It should only
// be read/written via the context functions.
//
// Please note that all fields in this type MUST be types that are copied by
// value, not reference. That means no string slices, maps, etc. The reason is
// to prevent the possibility of race conditions when reading/writing data to
// a Config instance stored in a context.
type Config struct {
	BuildCommit  string
	BuildNumber  string
	BuildVersion string
	BuildType    string

	ContainerNode bool

	ContentAPIWait  time.Duration
	JSONExtraConfig string

	// Features reflects the feature states.
	Features FeatureStates

	// InstanceStorage contains configuration details related to the instance
	// storage feature.
	InstanceStorage InstanceStorage

	LeaderElectionID        string
	MaxConcurrentReconciles int

	// MaxCreateVMsOnProvider is the percentage of reconciler threads that can
	// be used to create VMs on the provider concurrently.
	//
	// Defaults to 80.
	MaxCreateVMsOnProvider int

	// MaxDeployThreadsOnProvider is the number of threads used to deploy VMs
	// concurrently.
	//
	// Callers should not read this value directly, instead callers should use
	// the GetMaxDeployThreadsOnProvider function.
	MaxDeployThreadsOnProvider int

	// CreateVMRequeueDelay is the requeue delay that is used to retry a VM
	// create that was unable to handled because MaxDeployThreadsOnProvider
	// creates where already in progress.
	// Defaults to 10 seconds.
	CreateVMRequeueDelay time.Duration

	// PoweredOnVMHasIPRequeueDelay is the requeue delay that is when a VM
	// is powered on but does not yet have an IP assigned. This is used so
	// the VM Status is updated sooner than waiting for the SyncPeriod to
	// occur.
	// Defaults to 10 seconds.
	PoweredOnVMHasIPRequeueDelay time.Duration

	// SyncImageRequeueDelay is the requeue delay that is used to requeue an
	// image that wants to be synced but is not yet ready.
	// Defaults to 10 seconds.
	SyncImageRequeueDelay time.Duration

	// AffinityStatusPendingRequeueDelay is the requeue delay that is used
	// when a VM's status.affinity has a Pending entry, so the VM checks again
	// whether vCenter has associated the policy. The property collector and
	// the Tag watch usually trigger the reconcile sooner.
	// Defaults to 30 seconds.
	AffinityStatusPendingRequeueDelay time.Duration

	// SnapshotInProgressRequeueDelay is the requeue delay that is
	// used to requeue when a snapshot is in progress. This is used so
	// we can come back and update the status of the snapshot of the
	// snapshot.
	// Defaults to 10 seconds.
	SnapshotInProgressRequeueDelay time.Duration

	NetworkProviderType  NetworkProviderType
	VSphereNetworking    bool
	LoadBalancerProvider string

	// ClusterNetworkProviderTypes is the list of network provider types
	// that are supported on this cluster.
	// When the WorkloadNetworkConfiguration capability is disabled, this
	// will contain one entry that matches the NetworkProviderType. When
	// enabled, this will contain the provider types in the cluster-scoped
	// singleton WorkloadNetworkConfiguration CR. This field is immutable.
	// If a new provider type is supported in cluster, as indicated by an
	// update to the WorkloadNetworkConfiguration, the VMOP deployment will
	// be restarted.
	// Use GetClusterSupportedProviderTypesFromConfig to split this into a
	// slice of pkgcfg.NetworkProviderType.
	ClusterNetworkProviderTypes string

	PodName               string
	PodNamespace          string
	PodServiceAccountName string
	DeploymentName        string

	// SIGUSR2RestartEnabled allows SIGUSR2 to cause the pod to restart.
	SIGUSR2RestartEnabled bool

	// PrivilegedUsers is a comma-delimited a list of users that are, in
	// addition to the kube-admin and system users, treated as privileged by
	// VM Operator, ex. allowed to make changes to certain
	// annotations/labels/properties on resources.
	//
	// For information as to why this field is not a []string, please see the
	// GoDocs for the Config type.
	PrivilegedUsers string

	ProfilerAddr                 string
	RateLimitBurst               int
	RateLimitQPS                 int
	SyncPeriod                   time.Duration
	WatchNamespace               string
	WebhookServiceContainerPort  int
	WebhookServiceName           string
	WebhookServiceNamespace      string
	WebhookSecretName            string
	WebhookSecretNamespace       string
	WebhookSecretVolumeMountPath string

	// LogSensitiveData means that logs will potentially contain sensitive data
	// such as passwords. Defaults to false.
	LogSensitiveData bool

	// AsyncSignalEnabled may be set to false to disable the vm-watcher service
	// used to reconcile VirtualMachine objects if their backend state has
	// changed.
	//
	// Defaults to true.
	AsyncSignalEnabled bool

	// AsyncCreateEnabled may be set to false to disable non-blocking create
	// operations.
	//
	// Please note, this flag has no impact if AsyncSignalDisabled is true.
	//
	// Defaults to true.
	AsyncCreateEnabled bool

	// MemStatsPeriod describes the interval at which memory statistics are
	// emitted to the log file.
	//
	// Defaults to 10m.
	MemStatsPeriod time.Duration

	// FastDeployMode determines the default mode for Fast Deploy
	// feature.
	//
	// Please note, this flag has no impact if the Fast Deploy feature is not
	// enabled.
	//
	// The valid values are "direct" and "linked." If the FSS is enabled and:
	//
	//   - the value is "direct," then the VM is deployed using cached disks.
	//   - the value is "linked," then the VM is deployed as a linked clone.
	//   - the value is empty, then "direct" mode is used.
	//   - the value is anything else, then fast deploy is not used to deploy
	//     VMs.
	//
	// Defaults to "direct".
	FastDeployMode string

	// VCCredsSecretName is the name of the secret in the pod namespace that
	// contains the VC credentials.
	//
	// Defaults to "wcp-vmop-sa-vc-auth".
	VCCredsSecretName string

	// CRDCleanupEnabled indicates to delete CRDs or remove their fields when a
	// feature/capability is disabled.
	//
	// Please note, this field has no effect if a CRD is being installed for the
	// first time.
	CRDCleanupEnabled bool

	// MobilityAPIMissing is set when the mobility operator API version this
	// binary is compiled against was not served at startup, while the
	// StoragePolicyMutability feature was enabled. While it is set,
	// StoragePolicyMutability is forced off, see FeatureStates.WithoutMobility,
	// and the pod restarts once the API is served.
	MobilityAPIMissing bool
}

// GetMaxDeployThreadsOnProvider returns MaxDeployThreadsOnProvider if it is >0
// or returns a percentage of MaxConcurrentReconciles based on
// MaxCreateVMsOnProvider.
func (c Config) GetMaxDeployThreadsOnProvider() int {
	if c.MaxDeployThreadsOnProvider > 0 {
		return c.MaxDeployThreadsOnProvider
	}
	return int(
		float64(c.MaxConcurrentReconciles) /
			(float64(100) / float64(c.MaxCreateVMsOnProvider)))
}

// WithoutMobility returns the features with every feature turned off that
// requires the mobility operator API.
//
// VM Operator and the mobility operator upgrade in no defined order, so VM
// Operator can start before the mobility operator serves the API version this
// binary is compiled against.
func (f FeatureStates) WithoutMobility() FeatureStates {
	f.StoragePolicyMutability = false
	return f
}

type FeatureStates struct {
	InstanceStorage               bool // FSS_WCP_INSTANCE_STORAGE
	PodVMOnStretchedSupervisor    bool // FSS_PODVMONSTRETCHEDSUPERVISOR
	TKGMultipleCL                 bool // to be fetched dynamically from capability
	VMResizeCPUMemory             bool // FSS_WCP_VMSERVICE_RESIZE_CPU_MEMORY
	VMImportNewNet                bool // FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET
	WorkloadDomainIsolation       bool // FSS_WCP_WORKLOAD_DOMAIN_ISOLATION
	VMIncrementalRestore          bool // FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE
	BringYourOwnEncryptionKey     bool // FSS_WCP_VMSERVICE_BYOK
	SVAsyncUpgrade                bool // FSS_WCP_SUPERVISOR_ASYNC_UPGRADE
	FastDeploy                    bool // FSS_WCP_VMSERVICE_FAST_DEPLOY
	MutableNetworks               bool
	VMGroups                      bool
	ImmutableClasses              bool
	VMSnapshots                   bool
	InventoryContentLibrary       bool
	VMPlacementPolicies           bool
	VSpherePolicies               bool
	VMWaitForFirstConsumerPVC     bool
	VMSharedDisks                 bool
	GuestCustomizationVCDParity   bool
	AllDisksArePVCs               bool
	VMAffinityDuringExecution     bool
	StoragePolicyMutability       bool
	VMVlanSubinterface            bool
	VMServiceClasslessVM          bool
	PerNamespaceNetworkProvider   bool
	WorkloadIPv6                  bool
	WorkloadNetworkConfiguration  bool
	ExtensionCompatConstraint     bool
	VMEviction                    bool
	ControlledRebalancingPolicy   bool
	VMNetworkUnitNumbers          bool
	K8sWorkloadMgmtAPI            bool
	TaggingAPI                    bool
	VMHardAffinityDuringExecution bool
	CSIBackupAPI                  bool
	BringYourOwnNetworkInterface  bool
	LifecycleHooks                bool
}

type InstanceStorage struct {
	// PVPlacementFailedTTL is the wait time before declaring PV placement
	// failed after the error annotation is set on a PVC.
	//
	// Defaults to 5m.
	PVPlacementFailedTTL time.Duration

	// JitterMaxFactor is used to configure the exponential backoff jitter for
	// instance storage.
	//
	// Please note that wait.Jitter sets the maxFactor to 1.0 if the input
	// maxFactor is <= 0.0. For example, with a max factor of 1.0 and seed
	// duration of 10s, wait.Jitter returns a requeue delay between 11 and 19.
	// These numbers ensures multiple reconcile threads are not requeuing at the
	// same intervals.
	//
	// Defaults to 1.0.
	JitterMaxFactor float64

	// SeedRequeueDuration is the seed value for requeuing reconcile attempts
	// related to instance storage resources.
	//
	// Defaults to 10s.
	SeedRequeueDuration time.Duration
}

type NetworkProviderType string

const (
	NetworkProviderTypeNamed NetworkProviderType = "NAMED"
	NetworkProviderTypeNSXT  NetworkProviderType = "NSXT"
	NetworkProviderTypeVDS   NetworkProviderType = "VSPHERE_NETWORK"
	NetworkProviderTypeVPC   NetworkProviderType = "NSXT_VPC"
)
