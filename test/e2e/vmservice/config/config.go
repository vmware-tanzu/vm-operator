// Copyright (c) 2020-2025 Broadcom. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"strings"

	"time"

	. "github.com/onsi/gomega"
	"sigs.k8s.io/yaml"

	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
)

// E2EConfig extends the shared framework config with infrastructure settings.
// For configuration, it should be a "bottom up" manner in terms of the layering architecture.
type E2EConfig struct {
	framework.Config

	InfraConfig *InfraConfig `json:"infraConfig,omitempty"`

	// VeeamConfig points the backup/restore suite at a Veeam Backup &
	// Replication server. The suite is skipped when Server is empty.
	VeeamConfig *VeeamConfig `json:"veeamConfig,omitempty"`

	// SupervisorCapabilities is the read-only snapshot loaded during suite setup.
	// It is runtime state and must not be supplied by the configuration file.
	SupervisorCapabilities map[string]bool `json:"-"`

	// NetworkProvider is the network provider of the Supervisor, detected
	// during suite setup. It is runtime state and must not be supplied by the
	// configuration file.
	NetworkProvider pkgcfg.NetworkProviderType `json:"-"`
}

// IsVDS returns true if the Supervisor uses vSphere Distributed Switch
// networking.
func (c *E2EConfig) IsVDS() bool {
	return c.NetworkProvider == pkgcfg.NetworkProviderTypeVDS
}

// IsNSXT returns true if the Supervisor uses NSX-T (T1) networking.
func (c *E2EConfig) IsNSXT() bool {
	return c.NetworkProvider == pkgcfg.NetworkProviderTypeNSXT
}

// IsNSX returns true if the Supervisor uses any NSX based networking, either
// NSX-T (T1) or NSX VPC.
func (c *E2EConfig) IsNSX() bool {
	return c.IsNSXT() || c.IsVPC()
}

// IsVPC returns true if the Supervisor uses NSX VPC networking.
func (c *E2EConfig) IsVPC() bool {
	return c.NetworkProvider == pkgcfg.NetworkProviderTypeVPC
}

// VeeamConfig holds the Veeam Backup & Replication connection settings.
type VeeamConfig struct {
	// Server is "host", "host:port", or "https://host:port" of the VBR REST
	// API. The port defaults to 9419.
	Server   string `json:"server,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	// Repository is the name of the backup repository jobs write to. The
	// first repository is used when empty.
	Repository string `json:"repository,omitempty"`
	// RunID is folded into the names of the Veeam jobs the suite creates so
	// that concurrent runs against a shared server do not collide and leaked
	// jobs can be traced back to their run. A random ID is used when empty.
	RunID string `json:"runID,omitempty"`

	// Relay controls the relay that lets VBR reach an isolated testbed's
	// vCenter and ESXi hosts: "auto" (or empty) turns it on when the jumphost
	// tunnel is up, "true" always, and "false" never.
	Relay string `json:"relay,omitempty"`
	// SSHAddress is "host" or "host:port" of the SSH server on the VBR host.
	// It defaults to the host of Server, port 22.
	SSHAddress string `json:"sshAddress,omitempty"`
	// SSHUsername and SSHPassword log in to the VBR host as an
	// administrator. They default to Username and Password.
	SSHUsername string `json:"sshUsername,omitempty"`
	SSHPassword string `json:"sshPassword,omitempty"`
	// LoopbackAdapter is the dedicated loopback adapter on the VBR host
	// the relay adds testbed addresses to. It defaults to
	// "vmop-e2e-loopback".
	LoopbackAdapter string `json:"loopbackAdapter,omitempty"`
}

type InfraConfig struct {
	// vcenter
	InfraName      string `json:"infraName,omitempty"`
	KubeconfigPath string `json:"kubeconfigPath,omitempty"`
	// Assume only one namespace for mgmt cluster on the infra provider
	ManagementClusterConfig *ManagementClusterConfig `json:"managementClusterConfig,omitempty"`
}

type ManagementClusterConfig struct {
	ManagementClusterName string     `json:"managementClusterName,omitempty"`
	Resources             *Resources `json:"resources,omitempty"`
}

type Resources struct {
	PhotonImageDisplayName        string `json:"photonImageDisplayName,omitempty"`
	UbuntuImageDisplayName        string `json:"ubuntuImageDisplayName,omitempty"`
	WindowsImageDisplayName       string `json:"windowsImageDisplayName,omitempty"`
	EncryptedImageDisplayName     string `json:"encryptedImageDisplayName,omitempty"`
	StorageClassName              string `json:"storageClassName,omitempty"`
	VMClassName                   string `json:"vmClassName,omitempty"`
	ContentLibrarySubscriptionURL string `json:"contentLibrarySubscriptionURL,omitempty"`

	// HostLocalStorageClassName is a WaitForFirstConsumer storage class whose
	// policy requires host-local storage. Specs that need it are skipped
	// when it is empty.
	HostLocalStorageClassName string `json:"hostLocalStorageClassName,omitempty"`

	// HostLocalImmediateStorageClassName is an Immediate storage class whose
	// policy requires host-local storage. Specs that need it are skipped
	// when it is empty.
	HostLocalImmediateStorageClassName string `json:"hostLocalImmediateStorageClassName,omitempty"`
}

func (c *E2EConfig) GetInfraConfig() *InfraConfig {
	return c.InfraConfig
}

// GetVeeamConfig returns the Veeam settings, never nil.
func (c *E2EConfig) GetVeeamConfig() VeeamConfig {
	if c.VeeamConfig == nil {
		return VeeamConfig{}
	}

	return *c.VeeamConfig
}

// LoadE2EConfig loads the configuration for the e2e test environment.
func LoadE2EConfig(configPath string) *E2EConfig {
	configData, err := os.ReadFile(configPath)

	Expect(err).ToNot(HaveOccurred(), "failed to read the e2e test config file: %s", configPath)
	Expect(configData).ToNot(BeEmpty(), "the e2e test config file should not be empty: %s", configPath)

	configData = []byte(expandEnv(string(configData)))
	config := &E2EConfig{}
	Expect(yaml.Unmarshal(configData, config)).To(Succeed(), "failed to convert the e2e test config file to yaml")

	Expect(config.Validate()).To(Succeed(), "The e2e test config file is not valid")

	return config
}

// expandEnv substitutes "$NAME", "${NAME}", and "${NAME:-default}" references
// in data with the named environment variable, falling back to default (or
// the empty string, if no default is given) when the variable is unset or
// empty. The default itself is expanded recursively, rather than substituted
// verbatim, so a pattern like "${E2E_KUBECONFIG_PATH:-$HOME/.kube/wcp-config}"
// still resolves $HOME when E2E_KUBECONFIG_PATH is unset.
func expandEnv(data string) string {
	var expandVar func(v string) string
	expandVar = func(v string) string {
		parts := strings.SplitN(v, ":-", 2)
		if val, ok := os.LookupEnv(parts[0]); ok && val != "" {
			return val
		}

		if len(parts) == 2 {
			return os.Expand(parts[1], expandVar)
		}

		return ""
	}

	return os.Expand(data, expandVar)
}

func (c *E2EConfig) Validate() error {
	// WCP must be provided.
	if c.InfraConfig.InfraName == "" {
		return framework.ErrEmptyArg("InfraConfig.InfraName")
	}

	// Intervals should be valid ginkgo intervals.
	for k, intervals := range c.Intervals {
		switch len(intervals) {
		case 0:
			return framework.ErrInvalidArg("Intervals[%s]=%q", k, intervals)
		case 1, 2:
		default:
			return framework.ErrInvalidArg("Intervals[%s]=%q", k, intervals)
		}

		for _, i := range intervals {
			if _, err := time.ParseDuration(i); err != nil {
				return framework.ErrInvalidArg("Intervals[%s]=%q", k, intervals)
			}
		}
	}

	return nil
}
