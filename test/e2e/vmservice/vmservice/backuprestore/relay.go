// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package backuprestore

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"golang.org/x/net/proxy"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/view"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"

	"k8s.io/kubernetes/test/e2e/framework"

	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/veeam"
	e2econfig "github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/config"
)

const (
	// isolatedStateDirEnv is set by hack/e2e/isolated.sh while the jumphost
	// tunnel to an isolated testbed is up.
	isolatedStateDirEnv = "E2E_ISOLATED_STATE_DIR"

	// vCenterFQDNSetting is the vCenter advanced setting that holds its PNID.
	vCenterFQDNSetting = "VirtualCenter.FQDN"

	// Ports VBR uses: vCenter for inventory, and ESXi for NBD disk transfer.
	// VBR does not use ESXi 443 for hosts it manages through vCenter.
	vCenterHTTPSPort = 443
	esxiNFCPort      = 902

	// relayVCenterPort is where the relay offers the vCenter on the VBR
	// host, and the port the suite registers it with: VBR's own gateway
	// holds 443 on every address of the VBR host.
	relayVCenterPort = 10443

	// registrationDescriptionPrefix starts the description of every vCenter
	// registration the suite adds.
	registrationDescriptionPrefix = "Registered by the VM Operator E2E suite"
)

// relayEnabled reports whether VBR needs the relay to reach the testbed: by
// default, when the jumphost tunnel to an isolated testbed is up.
func relayEnabled(cfg e2econfig.VeeamConfig) bool {
	switch strings.ToLower(strings.TrimSpace(cfg.Relay)) {
	case "", "auto":
		return os.Getenv(isolatedStateDirEnv) != ""
	case "true":
		return true
	case "false":
		return false
	}

	Fail(fmt.Sprintf("veeamConfig.relay (VEEAM_RELAY) must be auto, true, or false, not %q", cfg.Relay))

	return false
}

// resolveVCPNID returns the vCenter PNID for a relayed testbed. The suite's
// PNID comes from VCSA_IP when it is set, which setup-testbed-env.sh sets to
// the vCenter address. An isolated vCenter's certificate names only its PNID,
// and vCenter hands out URLs with it, so an address is replaced with the PNID
// vCenter reports, which the relay then makes resolvable on the VBR host.
// Routed testbeds keep registering by whatever VCSA_IP holds, which works
// when the vCenter certificate carries that address.
func resolveVCPNID(ctx context.Context, vimClient *vim25.Client, pnid string) string {
	GinkgoHelper()

	if net.ParseIP(pnid) == nil {
		return pnid
	}

	opts, err := object.NewOptionManager(vimClient, *vimClient.ServiceContent.Setting).Query(ctx, vCenterFQDNSetting)
	Expect(err).ToNot(HaveOccurred(), "failed to read %s from vCenter %s", vCenterFQDNSetting, pnid)
	Expect(opts).ToNot(BeEmpty(), "vCenter %s has no %s setting", pnid, vCenterFQDNSetting)

	fqdn, _ := opts[0].GetOptionValue().Value.(string)
	Expect(fqdn).ToNot(BeEmpty(), "vCenter %s has an empty %s setting", pnid, vCenterFQDNSetting)

	framework.Logf("Using vCenter PNID %s for vCenter %s", fqdn, pnid)

	return fqdn
}

// startRelay lets VBR reach the vCenter and ESXi hosts of an isolated
// testbed through the E2E runner (see veeam.StartRelay). It holds the relay
// lock on the VBR host until the specs are done; DeferCleanup removes the
// relay after the vCenter registration and jobs are gone.
func (t *testEnv) startRelay(ctx context.Context, vimClient *vim25.Client) {
	GinkgoHelper()

	cfg := t.config.GetVeeamConfig()

	targets, names := relayTargets(ctx, vimClient, t.vcPNID)

	address := cfg.SSHAddress
	if address == "" {
		address = veeam.ServerHost(cfg.Server)
	}

	username, password := cfg.SSHUsername, cfg.SSHPassword
	if username == "" {
		username, password = cfg.Username, cfg.Password
	}

	lockTimeout, lockInterval := parseInterval(t.config, "wait-veeam-relay-lock")

	By(fmt.Sprintf("Relay the testbed to the Veeam host %s", address))

	relay, err := veeam.StartRelay(ctx, veeam.RelayConfig{
		Address:         address,
		Username:        username,
		Password:        password,
		LoopbackAdapter: cfg.LoopbackAdapter,
		Targets:         targets,
		HostNames:       names,
		Owner:           fmt.Sprintf("run %s (vCenter %s) at %s", t.runID, t.vcPNID, time.Now().UTC().Format(time.RFC3339)),
		LockTimeout:     lockTimeout,
		LockInterval:    lockInterval,
		// ALL_PROXY points at the jumphost tunnel.
		Dial: proxy.Dial,
		Logf: framework.Logf,
	})
	Expect(err).ToNot(HaveOccurred(), "failed to relay the isolated testbed to the Veeam host %s", address)

	t.relay = relay

	// From here on, a request that changes VBR goes ahead only after the VBR
	// host confirms that this run still holds the relay lease.
	t.vbr.SetRequestGuard(relay.Guard)

	DeferCleanup(func(ctx SpecContext) {
		// Read the relay's state before Close: a relay that stopped working
		// fails the suite even when no spec noticed it.
		stopped := relay.Err()

		if err := relay.Close(ctx); err != nil {
			framework.Logf("Failed to remove the Veeam relay: %v", err)
		}

		Expect(stopped).ToNot(HaveOccurred(), "the Veeam relay stopped working before the specs finished")
	})
}

// relayTargets returns the addresses VBR must reach: the vCenter (offered on
// relayVCenterPort), and every ESXi host on 902, by the address vCenter
// connects to it on.
// It also returns the names VBR must resolve: the vCenter PNID, and the ESXi
// hosts vCenter knows by name.
func relayTargets(ctx context.Context, vimClient *vim25.Client, pnid string) ([]veeam.RelayTarget, map[string]string) {
	GinkgoHelper()

	vcIP := net.ParseIP(vimClient.URL().Hostname()).To4()
	Expect(vcIP).ToNot(BeNil(), "the Veeam relay needs the vCenter's IPv4 address, but the suite connects to vCenter as %q", vimClient.URL().Hostname())

	targets := []veeam.RelayTarget{{
		IP:          vcIP.String(),
		Ports:       []int{vCenterHTTPSPort},
		ListenPorts: map[int]int{vCenterHTTPSPort: relayVCenterPort},
	}}
	names := map[string]string{pnid: vcIP.String()}

	m := view.NewManager(vimClient)

	v, err := m.CreateContainerView(ctx, vimClient.ServiceContent.RootFolder, []string{"HostSystem"}, true)
	Expect(err).ToNot(HaveOccurred())

	defer func() { _ = v.Destroy(ctx) }()

	var hosts []mo.HostSystem

	Expect(v.Retrieve(ctx, []string{"HostSystem"}, []string{"name", "config.network.vnic", "config.virtualNicManagerInfo.netConfig"}, &hosts)).
		To(Succeed(), "failed to list the ESXi hosts of vCenter %s", pnid)
	Expect(hosts).ToNot(BeEmpty(), "vCenter %s has no ESXi hosts", pnid)

	for _, h := range hosts {
		ip := esxiAddress(h)
		Expect(ip).ToNot(BeEmpty(), "cannot find the management address of ESXi host %s", h.Name)

		if ip != h.Name {
			names[h.Name] = ip
		}

		targets = append(targets, veeam.RelayTarget{IP: ip, Ports: []int{esxiNFCPort}})
	}

	return targets, names
}

// esxiAddress returns the IPv4 address vCenter reaches an ESXi host on: its
// inventory name when that is an address, else the address of its
// management VMkernel adapter (vmk0 if none is selected).
func esxiAddress(h mo.HostSystem) string {
	if ip := net.ParseIP(h.Name).To4(); ip != nil {
		return ip.String()
	}

	if h.Config == nil || h.Config.Network == nil {
		return ""
	}

	selected := map[string]bool{}

	if info := h.Config.VirtualNicManagerInfo; info != nil {
		for _, nc := range info.NetConfig {
			if nc.NicType == string(types.HostVirtualNicManagerNicTypeManagement) {
				for _, key := range nc.SelectedVnic {
					selected[key] = true
				}

				for _, cv := range nc.CandidateVnic {
					if selected[cv.Key] && cv.Spec.Ip != nil {
						if ip := net.ParseIP(cv.Spec.Ip.IpAddress).To4(); ip != nil {
							return ip.String()
						}
					}
				}
			}
		}
	}

	for _, vnic := range h.Config.Network.Vnic {
		if vnic.Device == "vmk0" && vnic.Spec.Ip != nil {
			if ip := net.ParseIP(vnic.Spec.Ip.IpAddress).To4(); ip != nil {
				return ip.String()
			}
		}
	}

	return ""
}

// vCenterPort is the port VBR reaches the vCenter on.
func (t *testEnv) vCenterPort() int {
	if t.relay != nil {
		return relayVCenterPort
	}

	return veeam.DefaultVCenterPort
}

// removeStaleRegistration removes a vCenter registration that an earlier run
// of the suite added for a vCenter with the same PNID, along with the jobs it
// left behind, which keep VBR from removing the vCenter. Isolated testbeds
// reuse PNIDs, so such a registration points at a vCenter that is gone. The
// relay lease means no other run is using it, and each delete goes ahead only
// after the VBR host confirms that this run still holds the lease.
func (t *testEnv) removeStaleRegistration(ctx context.Context, server veeam.ManagedServer) {
	GinkgoHelper()

	By(fmt.Sprintf("Remove the stale Veeam registration %s of vCenter %s", server.ID, server.Name))
	framework.Logf("Removing Veeam managed server %s (%q), which an earlier run registered", server.ID, server.Description)

	jobs, err := t.vbr.SuiteJobsForVCenter(ctx, server.Name)
	Expect(err).ToNot(HaveOccurred())

	for _, j := range jobs {
		framework.Logf("Deleting Veeam job %s (%s) left behind for vCenter %s", j.Name, j.ID, server.Name)
		Expect(t.vbr.DeleteJob(ctx, j.ID, t.waitOpts)).To(Succeed(), "failed to delete the stale Veeam job %s", j.Name)
	}

	Expect(t.vbr.UnregisterVCenter(ctx, server, t.waitOpts)).To(Succeed(), "failed to remove the stale Veeam registration %s of vCenter %s", server.ID, server.Name)
}
