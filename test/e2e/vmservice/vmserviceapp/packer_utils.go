// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vmserviceapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	e2eframework "k8s.io/kubernetes/test/e2e/framework"

	e2essh "github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/ssh"
	"github.com/vmware-tanzu/vm-operator/test/e2e/redact"
)

const (
	tcpForwardEnabled  = "\"AllowTcpForwarding yes\""
	tcpForwardDisabled = "\"AllowTcpForwarding no\""
	configCheckCmd     = "grep -Fx %s /etc/ssh/sshd_config"
	configChangeCmd    = "sed -i s/%s/%s/g /etc/ssh/sshd_config"
	restartServiceCmd  = "systemctl restart sshd"

	// templatesDir is the directory, relative to the repository root, that
	// contains the Packer HCL templates for the vsphere-supervisor builder.
	templatesDir = "test/e2e/vmservice/vmserviceapp/templates"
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

	// Output only captures stderr in the ExitError, so add it to the returned error.
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
		err = fmt.Errorf("%w: stderr: %s", err, strings.TrimSpace(string(exitErr.Stderr)))
	}

	if err != nil && ctx.Err() != nil {
		return out, fmt.Errorf("packer build did not finish (timeout %s): %w: %w", opts.Timeout, ctx.Err(), err)
	}
	return out, err
}

// GetTemplatePath returns the absolute path to the given Packer HCL template.
// Like the other E2E fixtures, the template is located relative to the working
// directory, which is assumed to be the repository root.
func GetTemplatePath(templateName string) (string, error) {
	path, err := filepath.Abs(filepath.Join(templatesDir, templateName))
	if err != nil {
		return "", fmt.Errorf("failed to resolve template file %s: %w", templateName, err)
	}

	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("template file %s is not accessible: %w", path, err)
	}

	return path, nil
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
