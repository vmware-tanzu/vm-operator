// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmserviceapp

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"golang.org/x/crypto/ssh"
	e2eframework "k8s.io/kubernetes/test/e2e/framework"

	e2essh "github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/ssh"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/wcp"
	"github.com/vmware-tanzu/vm-operator/test/e2e/redact"
)

const (
	tcpForwardEnabled  = "\"AllowTcpForwarding yes\""
	tcpForwardDisabled = "\"AllowTcpForwarding no\""
	configCheckCmd     = "grep -Fx %s /etc/ssh/sshd_config"
	configChangeCmd    = "sed -i s/%s/%s/g /etc/ssh/sshd_config"
	restartServiceCmd  = "systemctl restart sshd"
)

// PackerBuildCmdOpts contains the options to run a packer build command.
type PackerBuildCmdOpts struct {
	TemplateFilePath  string
	TemplateVariables map[string]string
	// Timeout bounds the whole packer build. Zero means no timeout beyond ctx.
	Timeout time.Duration
}

// RunPackerBuildCmd runs a 'packer build' command with the given options.
func RunPackerBuildCmd(ctx context.Context, opts PackerBuildCmdOpts) ([]byte, error) {
	var pluginDirPath string
	if pluginDirPath = os.Getenv("PACKER_PLUGIN_DIR_PATH"); pluginDirPath == "" {
		return nil, errors.New("PACKER_PLUGIN_DIR_PATH is required for running packer build command")
	}

	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	// Timestamp each output line so a slow step can be identified from the output.
	cmdArgs := []string{"build", "-timestamp-ui"}

	// Add all the template variables to the packer build command.
	for key, val := range opts.TemplateVariables {
		cmdArgs = append(cmdArgs, "-var", fmt.Sprintf("%s=%s", key, val))
	}

	// Add the template file path to the end of packer build command.
	cmdArgs = append(cmdArgs, opts.TemplateFilePath)
	cmd := exec.CommandContext(ctx, "packer", cmdArgs...)

	// On timeout, interrupt packer so it runs its cleanup steps, and kill it if it doesn't exit in time.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 2 * time.Minute

	// Set the command directory to ensure packer-plugin-vsphere binary is accessible.
	cmd.Dir = pluginDirPath
	e2eframework.Logf("Running command: %s (in %s)", redact.RedactSensitiveFlags(cmd.String()), cmd.Dir)

	out, err := cmd.Output()

	// Gomega dumps an *exec.ExitError field by field (pid, rusage, ...), which
	// buries the useful details. Flatten it to a message-only error, and add
	// the stderr, which Output only captures in the ExitError.
	if err != nil {
		msg := err.Error()
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok && len(exitErr.Stderr) > 0 {
			msg = fmt.Sprintf("%s: stderr: %s", msg, strings.TrimSpace(string(exitErr.Stderr)))
		}
		if ctx.Err() != nil {
			return out, fmt.Errorf("packer build did not finish (timeout %s): %w: %s", opts.Timeout, ctx.Err(), msg)
		}
		return out, fmt.Errorf("packer build failed: %s", msg) //nolint:err113
	}
	return out, nil
}

// WriteTemplateToDir writes the embedded Packer HCL template with the given
// name into dir and returns the path of the written file. Packer needs a file
// path, so the template is written out at run time.
func WriteTemplateToDir(dir, templateName string) (string, error) {
	data, err := templatesFS.ReadFile(path.Join("templates", templateName))
	if err != nil {
		return "", fmt.Errorf("failed to read embedded template %s: %w", templateName, err)
	}

	templatePath := filepath.Join(dir, templateName)
	if err := os.WriteFile(templatePath, data, 0o600); err != nil {
		return "", fmt.Errorf("failed to write template file %s: %w", templatePath, err)
	}

	return templatePath, nil
}

// attachContentLibraryToNamespace associates the content library with the
// namespace and registers a cleanup that detaches it. The returned function
// detaches it early and is safe to call more than once, including by the
// registered cleanup afterwards.
func attachContentLibraryToNamespace(
	wcpClient wcp.WorkloadManagementAPI,
	namespace, contentLibraryID string,
	writable bool) func() {

	GinkgoHelper()

	Expect(wcpClient.AssociateImageRegistryContentLibrariesToNamespace(namespace, wcp.ContentLibrarySpec{
		ContentLibrary: contentLibraryID,
		Writable:       writable,
	})).To(Succeed(), "failed to attach content library %s (writable: %t) to namespace %s", contentLibraryID, writable, namespace)

	attached := true
	detach := func() {
		GinkgoHelper()

		if !attached {
			return
		}
		attached = false
		Expect(wcpClient.DisassociateImageRegistryContentLibrariesFromNamespace(namespace, contentLibraryID)).To(Succeed(),
			"failed to detach content library %s from namespace %s", contentLibraryID, namespace)
	}
	DeferCleanup(detach)

	return detach
}

// BastionEndpoint returns the host and port Packer must use to reach the SSH
// bastion (the gateway VM), plus a function that releases any resources
// created for that.
//
// Packer's SSH communicator dials the bastion with a plain TCP connection and
// ignores ALL_PROXY, and it does not combine ssh_proxy_host with a bastion.
// On an isolated testbed the gateway VM is only reachable through the jumphost
// tunnel that setup-testbed-env.sh opens, so a local port is forwarded over
// that tunnel's ControlMaster to the gateway's SSH port and Packer is pointed
// at it. Outside an isolated testbed, the gateway is used directly.
//
// The forward is also recorded in the tunnel's forwards file so the tunnel
// supervisor re-adds it after a jumphost reconnect, matching the helper in
// hack/e2e/isolated.sh. The entry is left in place on cancel, as the shell
// helper does; the file goes away when the tunnel is stopped.
func BastionEndpoint(gatewayIP string) (string, int, func(), error) {
	noop := func() {}

	stateDir := os.Getenv("E2E_ISOLATED_STATE_DIR")
	if stateDir == "" {
		return gatewayIP, 22, noop, nil
	}

	ctl := filepath.Join(stateDir, "ctl")
	if _, err := os.Stat(ctl); err != nil {
		return "", 0, noop, fmt.Errorf("isolated tunnel control socket %s is not accessible: %w", ctl, err)
	}

	// The control-socket commands only use the socket, but need a destination.
	target := "jumphost"
	if b, err := os.ReadFile(filepath.Join(stateDir, "jump")); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		target = strings.TrimSpace(string(b))
	}

	var lastOut []byte

	for range 5 {
		port := 20000 + rand.IntN(40000)
		spec := fmt.Sprintf("127.0.0.1:%d:%s:22", port, gatewayIP)

		fctx, fcancel := context.WithTimeout(context.Background(), 30*time.Second)
		out, err := exec.CommandContext(fctx, "ssh", "-S", ctl, "-O", "forward", "-L", spec, target).CombinedOutput()
		fcancel()
		if err == nil {
			// Record the forward so the tunnel supervisor re-adds it after a reconnect.
			// Non-fatal: the forward works now; only the reconnect restore is lost.
			if err := recordForward(filepath.Join(stateDir, "forwards"), spec); err != nil {
				e2eframework.Logf("WARNING: failed to record forward %s for tunnel reconnects: %v", spec, err)
			}
			e2eframework.Logf("Forwarding 127.0.0.1:%d to the gateway VM %s:22 over the isolated tunnel", port, gatewayIP)
			cancel := func() {
				cctx, ccancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer ccancel()
				_ = exec.CommandContext(cctx, "ssh", "-S", ctl, "-O", "cancel", "-L", spec, target).Run()
			}
			return "127.0.0.1", port, cancel, nil
		}

		lastOut = out
	}

	return "", 0, noop, fmt.Errorf("failed to forward a local port to the gateway VM over the isolated tunnel: %s", strings.TrimSpace(string(lastOut)))
}

// recordForward appends a forward spec, e.g. "127.0.0.1:20123:10.0.0.5:22",
// to the isolated tunnel's forwards file so the supervisor in
// hack/e2e/isolated.sh re-adds the forward when it relaunches the master.
func recordForward(forwardsFile, spec string) error {
	f, err := os.OpenFile(forwardsFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	_, err = fmt.Fprintln(f, spec)
	return err
}

// VerifyTCPForwarding checks the TCP forwarding config on the given gateway VM.
// If disabled, it will enable it and restart the sshd service to allow Packer access to source VMs.
func VerifyTCPForwarding(gatewayIP, gatewayUsername, gatewayPassword string) error {
	authPassword := []ssh.AuthMethod{ssh.Password(gatewayPassword)}

	gatewayCmdRunner, err := e2essh.NewSSHCommandRunner(gatewayIP, 22, gatewayUsername, authPassword)
	if err != nil {
		return err
	}
	defer func() { _ = gatewayCmdRunner.Close() }()

	checkDisabledCmd := fmt.Sprintf(configCheckCmd, tcpForwardDisabled)

	disabledOut, err := gatewayCmdRunner.RunCommand(checkDisabledCmd)
	if err == nil && len(disabledOut) != 0 {
		e2eframework.Logf("TCP forwarding is disabled on the gateway VM, enabling it now...")

		enableConfigCmd := fmt.Sprintf(configChangeCmd, tcpForwardDisabled, tcpForwardEnabled)
		if _, err := gatewayCmdRunner.RunCommand(enableConfigCmd); err != nil {
			return fmt.Errorf("failed to enable tcp forwarding config on gateway VM: %w", err)
		}

		if _, err := gatewayCmdRunner.RunCommand(restartServiceCmd); err != nil {
			return fmt.Errorf("failed to restart sshd service on gateway VM: %w", err)
		}

		time.Sleep(10 * time.Second) // time buffer for sshd service fully restarted
	}

	return nil
}
