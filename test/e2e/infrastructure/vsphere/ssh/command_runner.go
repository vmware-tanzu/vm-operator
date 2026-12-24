// Copyright (c) 2020 VMware, Inc. All Rights Reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/net/proxy"
	"k8s.io/apimachinery/pkg/util/wait"
	e2eframework "k8s.io/kubernetes/test/e2e/framework"

	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/testbed"
	"github.com/vmware-tanzu/vm-operator/test/e2e/redact"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
)

const (
	sshRetryDuration = time.Minute
	sshRetryInterval = 5 * time.Second

	// sshHandshakeTimeout bounds a single dial attempt: the TCP connect, any
	// SOCKS5 negotiation, and the SSH handshake.
	sshHandshakeTimeout = 30 * time.Second
)

// SSHCommandRunner knows how to run SSH commands on an arbitrary host. This is
// useful to directly run commands, e.g. on the VC or a supervisor control
// plane VM. Callers should Close the runner when done with it.
type SSHCommandRunner interface {
	// RunCommand runs the command on the host and returns its combined
	// STDOUT and STDERR.
	RunCommand(cmd string) ([]byte, error)
	// Close closes all connections held by the runner.
	Close() error
}

// sshConn is one established SSH connection to the target, plus the jump box
// connection, if any, that it is tunneled through.
type sshConn struct {
	client *ssh.Client
	// gatewayClient is the jump box connection, if any, that client is
	// tunneled through.
	gatewayClient *ssh.Client
}

// close closes the connection to the target and then the jump box.
func (c *sshConn) close() error {
	var errs []error

	if c.client != nil {
		errs = append(errs, c.client.Close())
	}
	if c.gatewayClient != nil {
		errs = append(errs, c.gatewayClient.Close())
	}

	return errors.Join(errs...)
}

// sshCommandRunnerImpl implements the SSHCommandRunner interface, using the
// Golang ssh library.
//
// The runner is long-lived, and the connection under it is not: on an isolated
// testbed it runs through a jumphost tunnel that can be relaunched mid-run,
// which drops every connection made through it. So the runner remembers how to
// dial and, when the connection turns out to be dead, dials a new one instead
// of failing every later command.
type sshCommandRunnerImpl struct {
	// dial establishes a new connection to the target.
	dial func() (*sshConn, error)
	// target is the address the connection is for, used in messages. The
	// connection's own RemoteAddr is the SOCKS proxy when one is in use, so it
	// does not say which host a command ran on.
	target string

	mu     sync.Mutex
	conn   *sshConn
	closed bool
}

type Gateway struct {
	Hostname    string
	Username    string
	Port        int
	AuthMethods []ssh.AuthMethod
}

// NewSSHCommandRunnerFromHTTPProxy returns a helper configured based on the
// HTTP_PROXY set in the env.
func NewSSHCommandRunnerFromHTTPProxy() (SSHCommandRunner, error) {
	gateway, err := GetGateway()
	if err != nil {
		return nil, err
	}

	return NewSSHCommandRunner(gateway.Hostname, gateway.Port, gateway.Username, gateway.AuthMethods)
}

// newClientConfig returns the client config for the user and auth methods.
// Host keys are not verified since the test environments are ephemeral.
func newClientConfig(user string, authMethods []ssh.AuthMethod) *ssh.ClientConfig {
	return &ssh.ClientConfig{
		User:            user,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         sshHandshakeTimeout,
	}
}

// newSSHDialerWithRetries dials the host, retrying every interval until the
// timeout. The error from the last dial is returned on timeout.
func newSSHDialerWithRetries(hostname string, port int, config *ssh.ClientConfig, interval time.Duration, timeout time.Duration) (*ssh.Client, error) {
	var (
		newClient *ssh.Client
		lastErr   error
	)

	addr := net.JoinHostPort(hostname, strconv.Itoa(port))

	pollErr := wait.PollUntilContextTimeout(context.Background(), interval, timeout, true, func(context.Context) (bool, error) {
		newClient, lastErr = DialSSH(addr, config)
		return lastErr == nil, nil
	})
	if lastErr != nil {
		return nil, fmt.Errorf("failed to dial SSH host %s: %w", addr, lastErr)
	}
	if pollErr != nil {
		return nil, fmt.Errorf("failed to dial SSH host %s: %w", addr, pollErr)
	}

	return newClient, nil
}

// DialSSH opens an SSH connection to addr. The TCP connection honors the
// ALL_PROXY / NO_PROXY environment variables (via proxy.Dial), so in
// an isolated testbed, where ALL_PROXY=socks5h://127.0.0.1:<port> points at a
// tunnel through the jumphost, the vCenter and Supervisor become reachable. With
// no ALL_PROXY set this is a plain direct TCP dial.
//
// config.Timeout, when set, bounds the whole attempt: the TCP connect, the
// SOCKS5 negotiation with the proxy, and the SSH handshake.
func DialSSH(addr string, config *ssh.ClientConfig) (*ssh.Client, error) {
	ctx := context.Background()
	var deadline time.Time
	if config.Timeout > 0 {
		deadline = time.Now().Add(config.Timeout)
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}

	// proxy.Dial uses the ALL_PROXY / NO_PROXY dialer from the environment and
	// honors ctx for both the direct connect and the SOCKS5 negotiation. The
	// returned connection is not tied to ctx afterwards.
	conn, err := proxy.Dial(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}

	// Bound the handshake so a server or proxy that accepts the connection but
	// never completes it cannot hang the caller.
	if !deadline.IsZero() {
		_ = conn.SetDeadline(deadline)
	}

	ncc, chans, reqs, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}

	_ = conn.SetDeadline(time.Time{})

	return ssh.NewClient(ncc, chans, reqs), nil
}

// newReconnectingRunner returns a runner for target that dials with dial, and
// connects it now so that a target that cannot be reached is reported here
// rather than by the first command.
func newReconnectingRunner(target string, dial func() (*sshConn, error)) (*sshCommandRunnerImpl, error) {
	s := &sshCommandRunnerImpl{dial: dial, target: target}
	if _, err := s.current(); err != nil {
		return nil, err
	}

	return s, nil
}

// NewSSHCommandRunner returns a helper configured with the given host, for the given username and auth methods.
func NewSSHCommandRunner(hostname string, port int, user string, authMethods []ssh.AuthMethod) (SSHCommandRunner, error) {
	target := net.JoinHostPort(hostname, strconv.Itoa(port))

	return newReconnectingRunner(target, func() (*sshConn, error) {
		client, err := newSSHDialerWithRetries(hostname, port, newClientConfig(user, authMethods), sshRetryInterval, sshRetryDuration)
		if err != nil {
			return nil, err
		}

		return &sshConn{client: client}, nil
	})
}

// NewSSHCommandRunnerWithDialer returns a helper that connects with dial, and
// calls it again for a new connection when the current one is found dead. It
// is meant for callers that already know how to reach the host, and for tests.
func NewSSHCommandRunnerWithDialer(target string, dial func() (*ssh.Client, error)) (SSHCommandRunner, error) {
	return newReconnectingRunner(target, func() (*sshConn, error) {
		client, err := dial()
		if err != nil {
			return nil, err
		}

		return &sshConn{client: client}, nil
	})
}

// NewSSHCommandRunnerWithinGateway uses the gateway as a jump box to create and return a helper configured with the given host, for the given username and auth methods.
func NewSSHCommandRunnerWithinGateway(hostname string, port int, user string, authMethods []ssh.AuthMethod, gw Gateway) (SSHCommandRunner, error) {
	targetHost := net.JoinHostPort(hostname, strconv.Itoa(port))

	return newReconnectingRunner(targetHost, func() (*sshConn, error) {
		gatewayClient, err := newSSHDialerWithRetries(gw.Hostname, gw.Port, newClientConfig(gw.Username, gw.AuthMethods), sshRetryInterval, sshRetryDuration)
		if err != nil {
			return nil, err
		}

		conn, err := gatewayClient.Dial("tcp", targetHost)
		if err != nil {
			_ = gatewayClient.Close()
			return nil, fmt.Errorf("failed to dial %s through gateway %s: %w", targetHost, gw.Hostname, err)
		}

		ncc, chans, reqs, err := ssh.NewClientConn(conn, targetHost, newClientConfig(user, authMethods))
		if err != nil {
			_ = conn.Close()
			_ = gatewayClient.Close()
			return nil, fmt.Errorf("failed to create SSH connection to %s through gateway %s: %w", targetHost, gw.Hostname, err)
		}

		return &sshConn{client: ssh.NewClient(ncc, chans, reqs), gatewayClient: gatewayClient}, nil
	})
}

// current returns the live connection, dialing one if there is none. The lock
// is held while dialing so that concurrent callers share one new connection
// instead of each dialing their own.
func (s *sshCommandRunnerImpl) current() (*sshConn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil, errors.New("SSH command runner is closed")
	}
	if s.conn != nil {
		return s.conn, nil
	}

	conn, err := s.dial()
	if err != nil {
		return nil, err
	}
	s.conn = conn

	return conn, nil
}

// invalidate closes conn and forgets it, so that the next call to current
// dials a new one. It does nothing if conn has already been replaced, so a
// caller that lost a race cannot close its replacement.
func (s *sshCommandRunnerImpl) invalidate(conn *sshConn) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.conn == conn {
		s.conn = nil
		_ = conn.close()
	}
}

// newSession opens a session on the connection. If that fails because the
// connection is dead, no command has been sent yet, so it is always safe to
// dial a new connection and try once more.
func (s *sshCommandRunnerImpl) newSession() (*ssh.Session, *sshConn, error) {
	conn, err := s.current()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to connect to %s: %w", s.target, err)
	}

	session, err := conn.client.NewSession()
	if err == nil {
		return session, conn, nil
	}

	// The server refused the channel; the connection itself is fine.
	if _, ok := errors.AsType[*ssh.OpenChannelError](err); ok {
		return nil, nil, fmt.Errorf("failed to create SSH session on %s: %w", s.target, err)
	}

	e2eframework.Logf("SSH connection to %s is dead (%v), reconnecting", s.target, err)
	s.invalidate(conn)

	conn, redialErr := s.current()
	if redialErr != nil {
		return nil, nil, fmt.Errorf("failed to create SSH session on %s: %w; failed to reconnect: %w", s.target, err, redialErr)
	}

	session, err = conn.client.NewSession()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create SSH session on %s after reconnecting: %w", s.target, err)
	}

	return session, conn, nil
}

func (s *sshCommandRunnerImpl) RunCommand(cmd string) ([]byte, error) {
	// Ignore python warnings if the env var is not specified in the command.
	// This avoids parsing errors when the command output contains warnings.
	if !strings.Contains(cmd, "PYTHONWARNINGS") {
		cmd = fmt.Sprintf("PYTHONWARNINGS=ignore %s", cmd)
	}

	session, conn, err := s.newSession()
	if err != nil {
		return nil, err
	}
	defer func() { _ = session.Close() }()

	e2eframework.Logf("Running command via SSH on %s (via %s): %s", s.target, conn.client.RemoteAddr(), redact.RedactSensitiveFlags(cmd))

	out, err := session.CombinedOutput(cmd)

	e2eframework.Logf("Ran command via SSH on %s, output: %s, error: %v", s.target, redact.RedactSensitiveOutput(string(out)), err)

	// The connection dropped while the command ran, so it is not known whether
	// the command finished and it is not retried here, but the next command
	// must not reuse the dead connection.
	if _, ok := errors.AsType[*ssh.ExitMissingError](err); ok || errors.Is(err, io.EOF) {
		e2eframework.Logf("SSH connection to %s dropped during the command, the next command will reconnect", s.target)
		s.invalidate(conn)
	}

	return out, err
}

func (s *sshCommandRunnerImpl) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.closed = true
	if s.conn == nil {
		return nil
	}

	conn := s.conn
	s.conn = nil

	return conn.close()
}

// GetGatewayHost returns the host of the SSH gateway VM (the external gateway
// that fronts guest VMs). GATEWAY_IP is authoritative. For backwards
// compatibility it falls back to the host of HTTP_PROXY, which on a normal
// testbed is the same gateway running Squid. HTTP_PROXY is never used when it
// is a URL with a scheme (e.g. socks5h://127.0.0.1:1080 in an isolated
// testbed), since that is a proxy address, not the gateway.
func GetGatewayHost() (string, error) {
	if ip := strings.TrimSpace(os.Getenv(consts.GatewayIPEnv)); ip != "" {
		return ip, nil
	}

	httpProxy := os.Getenv(consts.HTTPProxyEnv)
	if httpProxy == "" {
		return "", fmt.Errorf("%s or %s environment variable should be set",
			consts.GatewayIPEnv, consts.HTTPProxyEnv)
	}

	if strings.Contains(httpProxy, "://") {
		return "", fmt.Errorf("%s=%q is a proxy URL, not a gateway address; set %s",
			consts.HTTPProxyEnv, httpProxy, consts.GatewayIPEnv)
	}

	parsedURL, err := url.Parse("http://" + httpProxy)
	if err != nil {
		return "", err
	}

	return parsedURL.Hostname(), nil
}

// GetGateway returns the SSH gateway VM identity. See GetGatewayHost.
func GetGateway() (*Gateway, error) {
	host, err := GetGatewayHost()
	if err != nil {
		return nil, err
	}

	return &Gateway{
		Hostname:    host,
		Username:    testbed.GatewayUsername,
		Port:        consts.SshPort,
		AuthMethods: []ssh.AuthMethod{ssh.Password(testbed.GatewayPassword)},
	}, nil
}
