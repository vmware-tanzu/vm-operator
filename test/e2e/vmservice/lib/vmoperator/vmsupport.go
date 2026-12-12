// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmoperator

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/session"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	e2eframework "k8s.io/kubernetes/test/e2e/framework"

	"github.com/vmware-tanzu/vm-operator/test/e2e/framework"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/testbed"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
)

const (
	// vmSupportBundleTimeout bounds generating and downloading one bundle.
	vmSupportBundleTimeout = 5 * time.Minute

	// vmSupportBundleSubdir is the artifact sub-directory bundles are saved in.
	vmSupportBundleSubdir = "vm-support-bundles"
)

// vmSupportManifests are the vm-support manifests collected for a VM. They
// include VirtualMachines:logs, which carries the VM's vmware.log.
var vmSupportManifests = []string{
	"Userworld:HostAgent",
	"Logs:System",
	"VirtualMachines:base",
	"VirtualMachines:CoreDumps",
	"VirtualMachines:diskinfo",
	"VirtualMachines:logs",
}

// CollectVMSupportBundle returns a DumpFunc that downloads a vm-support bundle
// for the named VirtualMachine from the ESX host it currently runs on, and
// saves it as <artifactDir>/vm-support-bundles/<ns>-<name>-<timestamp>.tgz.
//
// Problems are logged rather than returned. It is a no-op when the VM, or its
// backing vSphere VM, does not exist.
func CollectVMSupportBundle(
	clusterProxy framework.ClusterProxyInterface,
	artifactDir, ns, name string) DumpFunc {

	return func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, vmSupportBundleTimeout)
		defer cancel()

		path, err := collectVMSupportBundle(ctx, clusterProxy, artifactDir, ns, name)
		switch {
		case err != nil:
			e2eframework.Logf("Failed to collect vm-support bundle for VM %s/%s: %v", ns, name, err)
		case path != "":
			e2eframework.Logf("Saved vm-support bundle for VM %s/%s to %s", ns, name, path)
		}
	}
}

// collectVMSupportBundle saves a vm-support bundle for the VM to dir and
// returns its path. It returns an empty path when there is nothing to collect.
func collectVMSupportBundle(
	ctx context.Context,
	clusterProxy framework.ClusterProxyInterface,
	dir, ns, name string) (string, error) {

	vm, err := utils.GetVirtualMachine(ctx, clusterProxy.GetClient(), ns, name)
	if apierrors.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to get VirtualMachine: %w", err)
	}
	if vm.Status.UniqueID == "" {
		// The VM was never created in vSphere.
		return "", nil
	}
	vimClient, logout, err := newVimClient(ctx, clusterProxy.GetKubeconfigPath())
	if err != nil {
		return "", fmt.Errorf("failed to get vCenter client: %w", err)
	}
	defer logout()

	vmRef := vimtypes.ManagedObjectReference{Type: "VirtualMachine", Value: vm.Status.UniqueID}
	var moVM mo.VirtualMachine
	if err := property.DefaultCollector(vimClient).RetrieveOne(ctx, vmRef,
		[]string{"config.files.vmPathName", "config.datastoreUrl", "runtime.host"}, &moVM); err != nil {
		return "", fmt.Errorf("failed to get properties of vSphere VM %s: %w", vmRef.Value, err)
	}
	if moVM.Config == nil || moVM.Runtime.Host == nil {
		return "", fmt.Errorf("vSphere VM %s has no config or host", vmRef.Value)
	}

	var moHost mo.HostSystem
	if err := property.DefaultCollector(vimClient).RetrieveOne(ctx, *moVM.Runtime.Host,
		[]string{"name", "config.network.vnic"}, &moHost); err != nil {
		return "", fmt.Errorf("failed to get host of vSphere VM %s: %w", vmRef.Value, err)
	}

	host := hostAddress(moHost)
	bundleURL := vmSupportURL(host, moVM.Config.Files.VmPathName, moVM.Config.DatastoreUrl)

	bundleDir := filepath.Join(dir, vmSupportBundleSubdir)
	if err := os.MkdirAll(bundleDir, 0o775); err != nil {
		return "", fmt.Errorf("failed to create vm-support artifact directory: %w", err)
	}
	out := filepath.Join(bundleDir, fmt.Sprintf("%s-%s-%s.tgz",
		ns, name, time.Now().Format("20060102T150405")))

	e2eframework.Logf("Collecting vm-support bundle for VM %s/%s from host %s", ns, name, host)

	if err := downloadVMSupport(ctx, vimClient, bundleURL, out); err != nil {
		return "", fmt.Errorf("failed to download vm-support bundle: %w", err)
	}
	return out, nil
}

// newVimClient logs in to the vCenter that manages the Supervisor and returns
// the client with a function that logs it out.
func newVimClient(ctx context.Context, kubeconfigPath string) (*vim25.Client, func(), error) {
	host := vcenter.GetVCPNIDFromKubeconfigFile(ctx, kubeconfigPath)
	if host == "" {
		return nil, nil, fmt.Errorf("failed to determine the vCenter address")
	}

	c, err := vcenter.NewVimClient(host, testbed.AdminUsername, testbed.AdminPassword)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to log in to vCenter %s: %w", host, err)
	}

	return c, func() {
		// Use a fresh context: the caller's may already be done.
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = session.NewManager(c).Logout(ctx)
	}, nil
}

// hostAddress returns the address to reach the ESX host on: the IP of its first
// VMkernel NIC, which is the management interface. A host's name is not always
// its IP, so the name is only the fallback when no IP is configured.
func hostAddress(host mo.HostSystem) string {
	if host.Config != nil && host.Config.Network != nil {
		for _, vnic := range host.Config.Network.Vnic {
			if vnic.Spec.Ip != nil && vnic.Spec.Ip.IpAddress != "" {
				return vnic.Spec.Ip.IpAddress
			}
		}
	}

	return host.Name
}

// vmSupportURL builds the vm-support.cgi URL for a VM on host. The VM's
// "[datastore] dir/vm.vmx" path is rewritten to its /vmfs/volumes/... path.
// vm-support.cgi on the ESX host expects the VM's on-host filesystem
// path instead of the vSphere datastore path.
func vmSupportURL(host, vmPathName string, datastores []vimtypes.VirtualMachineConfigInfoDatastoreUrlPair) string {
	for _, ds := range datastores {
		vmPathName = strings.Replace(vmPathName, "["+ds.Name+"] ", ds.Url+"/", 1)
	}

	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]" // IPv6 literal.
	}

	q := url.Values{}
	q.Set("manifests", strings.Join(vmSupportManifests, " "))
	q.Set("vm", vmPathName)

	return fmt.Sprintf("https://%s/cgi-bin/vm-support.cgi?%s", host, q.Encode())
}

func downloadVMSupport(
	ctx context.Context,
	vimClient *vim25.Client,
	bundleURL, out string) error {

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bundleURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create vm-support request: %w", err)
	}

	// Prefer a service ticket minted by vCenter for the host's URL, and fall
	// back to the ESX credentials when that fails.
	ticket, err := session.NewManager(vimClient).AcquireGenericServiceTicket(ctx,
		&vimtypes.SessionManagerHttpServiceRequestSpec{
			Method: "httpGet",
			Url:    bundleURL,
		})
	switch {
	case err == nil:
		req.AddCookie(&http.Cookie{Name: "vmware_cgi_ticket", Value: ticket.Id})
	case os.Getenv("ESX_USER") != "":
		e2eframework.Logf("Service ticket unavailable (%v); using ESX credentials", err)
		req.SetBasicAuth(os.Getenv("ESX_USER"), os.Getenv("ESX_PWD"))
	default:
		return fmt.Errorf("failed to acquire a service ticket and ESX_USER is not set: %w", err)
	}

	// HTTPS_PROXY / NO_PROXY apply, which carries the request through the
	// gateway on isolated testbeds. ESX hosts present self-signed
	// certificates, so verification is skipped.
	transport := &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true},
		DisableKeepAlives: true,
	}

	httpClient := &http.Client{Transport: transport}

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to request vm-support bundle from %s: %w", req.URL.Host, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("vm-support.cgi returned %s", resp.Status)
	}

	f, err := os.Create(out)
	if err != nil {
		return fmt.Errorf("failed to create bundle file %s: %w", out, err)
	}

	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = f.Close()
		return fmt.Errorf("download incomplete, partial bundle kept at %s: %w", out, err)
	}

	// Close can report a failed final write, so the bundle may be truncated.
	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to finish writing bundle, partial bundle kept at %s: %w", out, err)
	}

	return nil
}
