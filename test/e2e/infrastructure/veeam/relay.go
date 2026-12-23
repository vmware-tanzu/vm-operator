// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package veeam

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"golang.org/x/crypto/ssh"
)

const (
	// DefaultRelaySSHPort is the SSH port of the Windows host that runs VBR.
	DefaultRelaySSHPort = "22"

	// DefaultLoopbackAdapter is the name of the network adapter on the VBR
	// host that the relay adds the testbed addresses to. It must be a
	// dedicated loopback adapter: the relay removes every /32 address it
	// finds on it.
	DefaultLoopbackAdapter = "vmop-e2e-loopback"

	// relayMarker tags the hosts-file lines the relay adds.
	relayMarker = "vmop-e2e-veeam-relay"

	// relayKeepAlive is how often the relay pings the SSH connection
	// (keepAlive) and refreshes its lease (keepLease).
	relayKeepAlive = 30 * time.Second

	// relayKeepAliveMisses is how many keep-alive periods a keepalive may go
	// unanswered, with no lease confirmed meanwhile, before the connection
	// counts as lost.
	relayKeepAliveMisses = 3

	// relayLeaseTTL is how long a lease stays valid without a refresh: many
	// keep-alive periods, so a live run on a slow VBR host keeps its lease
	// through refreshes that time out, and a run that died blocks other runs
	// for at most this long.
	relayLeaseTTL = 10 * relayKeepAlive

	// relayLeaseMargin is how long before the lease could go stale a run
	// stops trusting a lease that the VBR host has not confirmed.
	relayLeaseMargin = relayKeepAlive

	// relayGuardChecks is how many times Guard asks the VBR host to confirm
	// the lease before it stops a request that changes VBR.
	relayGuardChecks = 3

	// relayGuardBudget bounds the lease checks for one request, leaving the
	// request itself at least half of the VBR client's timeout.
	relayGuardBudget = requestTimeout / 2

	// relayLockWait is how long apply and cleanup wait for the lock file on
	// the VBR host.
	relayLockWait = time.Minute

	// runIDBytes is the size of a run's lease token: 128 random bits, so two
	// runs never draw the same token.
	runIDBytes = 16

	// relayCleanupBudget bounds Close's cleanup: the lock file wait and a
	// keep-alive period for the rest of the script.
	relayCleanupBudget = relayLockWait + relayKeepAlive

	// relaySetupTimeout is the default RelayConfig.SetupTimeout: the lock
	// file wait in apply and a keep-alive period for the rest of the setup.
	relaySetupTimeout = relayLockWait + relayKeepAlive
)

// ErrLeaseLost is returned once this run no longer holds the relay lease,
// after which the relay does not work and must not change VBR.
var ErrLeaseLost = errors.New("veeam relay: this run no longer holds the relay lease")

// RelayTarget is a testbed address VBR must reach, with the TCP ports to
// relay to it.
type RelayTarget struct {
	IP    string
	Ports []int
	// ListenPorts maps a port in Ports to the port VBR connects to on the
	// VBR host instead. VBR's own gateway holds 443 on every address of the
	// VBR host, so a vCenter is relayed on another port and registered
	// with it.
	ListenPorts map[int]int
}

// RelayConfig configures a relay from the VBR host into an isolated testbed.
type RelayConfig struct {
	// Address is "host" or "host:port" of the SSH server on the VBR host.
	// The port defaults to DefaultRelaySSHPort.
	Address string
	// Username and Password log in to the VBR host as an administrator.
	Username string
	Password string

	// LoopbackAdapter defaults to DefaultLoopbackAdapter.
	LoopbackAdapter string

	// Targets are the testbed addresses and ports VBR must reach.
	Targets []RelayTarget
	// HostNames maps the names VBR resolves (the vCenter PNID, and ESXi
	// hosts that vCenter knows by name) to addresses in Targets.
	HostNames map[string]string

	// Owner identifies the run. It is recorded in the relay lease and named
	// in the message another run logs while it waits for the lease.
	Owner string

	// LockTimeout is how long to wait for a relay another run holds, and
	// LockInterval how long to wait between attempts (default 30s).
	LockTimeout  time.Duration
	LockInterval time.Duration

	// SetupTimeout bounds the setup once this run holds the lease: opening
	// the remote forwards and applying the relay on the VBR host (default
	// 90s).
	SetupTimeout time.Duration

	// Dial opens a connection to a testbed address from the E2E runner,
	// typically through the jumphost tunnel.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)

	// Logf, when set, receives progress messages.
	Logf func(format string, args ...any)

	// Now, when set, replaces time.Now for the lease timing, so tests can
	// move time forward.
	Now func() time.Time
}

// Relay represents the path by which VBR reaches an isolated testbed (see
// StartRelay).
type Relay struct {
	cfg       RelayConfig
	client    *ssh.Client
	runID     string
	acquired  atomic.Bool
	held      atomic.Bool
	confirmed atomic.Pointer[time.Time]
	leaseLock chan struct{}
	failure   atomic.Pointer[error]
	listeners []net.Listener
	done      chan struct{}
	wg        sync.WaitGroup
	closeOnce sync.Once
	closeErr  error
}

// relayForward is one VBR-side endpoint: VBR connects to
// ListenAddress:ListenPort, Windows port proxy sends it to the SSH remote
// forward on 127.0.0.1:ConnectPort, and the runner dials the same address and
// port in the testbed.
type relayForward struct {
	ListenAddress string `json:"listenAddress"`
	ListenPort    int    `json:"listenPort"`
	ConnectPort   int    `json:"connectPort"`
}

type relayHostEntry struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
}

// relayParams is what the PowerShell script on the VBR host receives.
type relayParams struct {
	Mode            string           `json:"mode"`
	Adapter         string           `json:"adapter"`
	Marker          string           `json:"marker"`
	Owner           string           `json:"owner,omitempty"`
	RunID           string           `json:"runID,omitempty"`
	LeaseTTLSeconds int              `json:"leaseTTLSeconds,omitempty"`
	LockWaitSeconds int              `json:"lockWaitSeconds,omitempty"`
	Addresses       []string         `json:"addresses,omitempty"`
	Hosts           []relayHostEntry `json:"hosts,omitempty"`
	Forwards        []relayForward   `json:"forwards,omitempty"`
}

// StartRelay makes the testbed addresses in cfg reachable from the VBR host
// over SSH, so VBR can reach the vCenter and ESXi hosts of an isolated
// testbed, and holds the relay lease on the VBR host until Close.
func StartRelay(ctx context.Context, cfg RelayConfig) (*Relay, error) {
	if cfg.Dial == nil {
		return nil, errors.New("veeam relay: no dialer for the testbed")
	}

	if len(cfg.Targets) == 0 {
		return nil, errors.New("veeam relay: no testbed addresses to relay")
	}

	if cfg.LoopbackAdapter == "" {
		cfg.LoopbackAdapter = DefaultLoopbackAdapter
	}

	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}

	if cfg.LockInterval <= 0 {
		cfg.LockInterval = relayKeepAlive
	}

	if cfg.SetupTimeout <= 0 {
		cfg.SetupTimeout = relaySetupTimeout
	}

	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	runID, err := newRunID()
	if err != nil {
		return nil, err
	}

	addr := cfg.Address
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, DefaultRelaySSHPort)
	}

	client, err := dialRelaySSH(ctx, addr, cfg.Username, cfg.Password)
	if err != nil {
		return nil, err
	}

	r := &Relay{
		cfg:       cfg,
		client:    client,
		runID:     runID,
		leaseLock: make(chan struct{}, 1),
		done:      make(chan struct{}),
	}

	r.wg.Add(1)

	go r.keepAlive()

	if err := r.start(ctx); err != nil {
		// Clean up even when ctx is what ended the setup, so the lease and a
		// half-applied relay do not stay on the VBR host; Close bounds the
		// cleanup itself.
		if closeErr := r.Close(context.WithoutCancel(ctx)); closeErr != nil {
			err = errors.Join(err, closeErr)
		}

		return nil, err
	}

	// Lease checks start once the relay is set up: apply refreshes the lease
	// itself and holds the lock file, which a check would find busy.
	r.wg.Add(1)

	go r.keepLease()

	return r, nil
}

func dialRelaySSH(ctx context.Context, addr, user, password string) (*ssh.Client, error) {
	// The VBR host is reached directly, never through ALL_PROXY: in an
	// isolated testbed that points at the jumphost, which cannot reach it.
	d := net.Dialer{Timeout: 30 * time.Second}

	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("veeam relay: failed to connect to the VBR host %s over SSH: %w", addr, err)
	}

	config := &ssh.ClientConfig{
		User: user,
		Auth: []ssh.AuthMethod{
			ssh.Password(password),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range answers {
					answers[i] = password
				}

				return answers, nil
			}),
		},
		// A test appliance; the REST client skips certificate checks too.
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         30 * time.Second,
	}

	_ = conn.SetDeadline(time.Now().Add(config.Timeout))

	c, chans, reqs, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("veeam relay: failed to log in to the VBR host %s over SSH as %s: %w", addr, user, err)
	}

	_ = conn.SetDeadline(time.Time{})

	return ssh.NewClient(c, chans, reqs), nil
}

// newRunID returns a random token that identifies this relay's lease holder.
func newRunID() (string, error) {
	var b [runIDBytes]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("veeam relay: failed to generate a lease token: %w", err)
	}

	return hex.EncodeToString(b[:]), nil
}

// start takes the relay lease and sets the relay up on the VBR host.
func (r *Relay) start(ctx context.Context) error {
	// Windows only checks that its side of each forward listens, so check
	// the runner's side here: every target must be reachable from the
	// runner. Check before waiting for the lock, to fail fast.
	if err := r.checkTargets(ctx); err != nil {
		return err
	}

	// Isolated testbeds reuse addresses and PNIDs, so only one relay can be
	// up on a VBR host at a time. A lease serializes runs: a lock file on the
	// VBR host that names the holding run and carries a timestamp that
	// keepLease refreshes. A run that died frees it once the timestamp goes
	// stale, with no cleanup of its own.
	if err := r.acquireLock(ctx); err != nil {
		return err
	}

	// A keep-alive may have failed while this run waited for the lease.
	if err := r.Err(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, r.cfg.SetupTimeout)
	defer cancel()

	// As an administrator on the VBR host, apply removes what an earlier
	// relay left, adds each target address to the dedicated loopback
	// adapter, adds hosts-file entries for cfg.HostNames, and points Windows
	// port proxy at an SSH remote forward per target port, which the runner
	// connects to the real address with cfg.Dial.

	params := relayParams{
		Mode:            "apply",
		Adapter:         r.cfg.LoopbackAdapter,
		Marker:          relayMarker,
		Owner:           r.cfg.Owner,
		RunID:           r.runID,
		LeaseTTLSeconds: int(relayLeaseTTL / time.Second),
		LockWaitSeconds: int(relayLockWait / time.Second),
	}

	seen := map[string]bool{}

	// targets[i] is the testbed port of params.Forwards[i].
	var targets []int

	for _, t := range r.cfg.Targets {

		if !seen[t.IP] {
			seen[t.IP] = true
			params.Addresses = append(params.Addresses, t.IP)
		}

		for _, port := range t.Ports {
			listenPort := port
			if lp, ok := t.ListenPorts[port]; ok {
				listenPort = lp
			}

			l, err := r.listenRemote(ctx)
			if err != nil {
				return fmt.Errorf("veeam relay: failed to open a remote forward on the VBR host for %s:%d: %w", t.IP, port, err)
			}

			r.listeners = append(r.listeners, l)

			connectPort, err := listenerPort(l)
			if err != nil {
				return err
			}

			params.Forwards = append(params.Forwards, relayForward{
				ListenAddress: t.IP,
				ListenPort:    listenPort,
				ConnectPort:   connectPort,
			})
			targets = append(targets, port)

			r.wg.Add(1)

			go r.serve(l, net.JoinHostPort(t.IP, strconv.Itoa(port)))
		}
	}

	for name, ip := range r.cfg.HostNames {
		if !seen[ip] {
			return fmt.Errorf("veeam relay: host name %s maps to %s, which is not relayed", name, ip)
		}

		params.Hosts = append(params.Hosts, relayHostEntry{Name: name, IP: ip})
	}

	// Apply refreshes the lease while it holds the lock file, so the lease
	// is at least as fresh as the moment apply was sent.
	sent := r.cfg.Now()

	if _, err := r.runScript(ctx, params); err != nil {
		return fmt.Errorf("veeam relay: failed to set up the VBR host: %w", err)
	}

	r.confirmed.Store(&sent)

	if err := r.Err(); err != nil {
		return err
	}

	for i, f := range params.Forwards {
		r.cfg.Logf("Veeam relay: %s:%d on the VBR host -> %s:%d in the testbed", f.ListenAddress, f.ListenPort, f.ListenAddress, targets[i])
	}

	return nil
}

// listenRemote opens an SSH remote forward on the VBR host, or gives up when
// ctx ends.
func (r *Relay) listenRemote(ctx context.Context) (net.Listener, error) {
	type result struct {
		l   net.Listener
		err error
	}

	// A forward that opens after ctx ended closes with the connection.
	done := make(chan result, 1)

	go func() {
		l, err := r.client.Listen("tcp", "127.0.0.1:0")
		done <- result{l, err}
	}()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-done:
		return res.l, res.err
	}
}

func (r *Relay) checkTargets(ctx context.Context) error {
	for _, t := range r.cfg.Targets {
		if net.ParseIP(t.IP).To4() == nil {
			return fmt.Errorf("veeam relay: %q is not an IPv4 address", t.IP)
		}

		for _, port := range t.Ports {
			addr := net.JoinHostPort(t.IP, strconv.Itoa(port))

			dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			c, err := r.cfg.Dial(dctx, "tcp", addr)

			cancel()

			if err != nil {
				return fmt.Errorf("veeam relay: the E2E runner cannot reach %s in the testbed: %w", addr, err)
			}

			_ = c.Close()
		}
	}

	return nil
}

// acquireLock takes the relay lease, waiting up to cfg.LockTimeout for a lease
// that another run holds.
func (r *Relay) acquireLock(ctx context.Context) (err error) {
	deadline := time.Now().Add(r.cfg.LockTimeout)
	holder := "its owner is unknown"

	// An attempt replies "acquired" when it takes or reclaims the lease, or
	// takes over one that already names this run, "held" and the holder's
	// owner while another run's lease is valid, or "busy" while the lock file
	// is open, by another run or by an earlier attempt of this run that got
	// no reply; "" means it got no reply in time.
	var (
		logged, loggedSlow bool
		answered           bool
		unanswered         int
	)

	timedOut := func() error {
		if !answered {
			return fmt.Errorf(
				"veeam relay: the VBR host did not answer any of %d relay lease requests in time",
				unanswered)
		}

		return fmt.Errorf(
			"veeam relay: another run held the relay on the VBR host for over %s; "+
				"%s",
			r.cfg.LockTimeout, holder)
	}

	// An attempt that got no reply may still take the lease on the VBR host
	// later. Give it back only once this run stops waiting: a release sent
	// between attempts could run after a later attempt took the lease, and
	// free it. A later attempt takes over such a lease, since it names this
	// run.
	defer func() {
		if err != nil && unanswered > 0 {
			r.releaseLease()
		}
	}()

	for attempt := 0; ; attempt++ {
		sent := r.cfg.Now()

		line, err := r.tryAcquire(ctx, deadline, attempt == 0)
		if line == "" {
			unanswered++
		}

		if err != nil {
			return err
		}

		switch {
		case line == "acquired":
			r.confirmed.Store(&sent)
			r.acquired.Store(true)
			r.held.Store(true)

			return nil
		case line == "":
		case line == "busy":
			answered = true
		case strings.HasPrefix(line, "held"):
			answered = true

			owner := strings.TrimSpace(strings.TrimPrefix(line, "held"))
			if owner != "" {
				holder = "it is held by " + owner
			}
		default:
			// The attempt may have taken the lease, so give it back.
			unanswered++

			return fmt.Errorf("veeam relay: unexpected reply to a lease request: %q", line)
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			return timedOut()
		}

		switch {
		case line == "" && !loggedSlow:
			r.cfg.Logf(
				"Veeam relay: the VBR host did not answer a relay lease request in time; "+
					"asking again for up to %s",
				remaining.Round(time.Second))
			loggedSlow = true
		case line != "" && !logged:
			r.cfg.Logf(
				"Veeam relay: waiting up to %s for another run's relay on the VBR host to go away; "+
					"%s",
				remaining.Round(time.Second), holder)
			logged = true
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("veeam relay: stopped waiting for the relay lease: %w", ctx.Err())
		case <-time.After(min(r.cfg.LockInterval, remaining)):
		}

		// A wait that reached the deadline leaves no time for another attempt.
		if !time.Now().Before(deadline) {
			return timedOut()
		}
	}
}

// tryAcquire makes one attempt to take the lease and returns the VBR host's
// reply, or "" when it got none in time.
func (r *Relay) tryAcquire(
	ctx context.Context, deadline time.Time, first bool,
) (string, error) {
	// The first attempt gets a full keep-alive period, so a short timeout
	// still allows one try; later attempts end at the deadline.
	limit := time.Now().Add(relayKeepAlive)
	if !first && deadline.Before(limit) {
		limit = deadline
	}

	actx, cancel := context.WithDeadline(ctx, limit)
	defer cancel()

	out, err := r.runScript(actx, relayParams{
		Mode:            "acquire",
		Adapter:         r.cfg.LoopbackAdapter,
		Marker:          relayMarker,
		Owner:           r.cfg.Owner,
		RunID:           r.runID,
		LeaseTTLSeconds: int(relayLeaseTTL / time.Second),
	})

	switch line := strings.TrimSpace(string(out)); {
	case err == nil && line == "":
		// The script ran but its reply was lost, so it may have taken the
		// lease (see acquireLock).
		return "", errors.New("veeam relay: the VBR host sent no reply to a relay lease request")
	case err == nil:
		return line, nil
	case actx.Err() == nil:
		return "", fmt.Errorf("veeam relay: failed to take the relay lease on the VBR host: %w", err)
	}

	// The attempt ended before the VBR host replied, and the host may take
	// the lease for this run anyway (see acquireLock).
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("veeam relay: stopped waiting for the relay lease: %w", err)
	}

	return "", nil
}

// releaseLease gives the lease back when the VBR host shows this run holds it.
func (r *Relay) releaseLease() {
	ctx, cancel := context.WithTimeout(context.Background(), relayKeepAlive)
	defer cancel()

	if _, err := r.runScript(ctx, relayParams{
		Mode:    "release",
		Adapter: r.cfg.LoopbackAdapter,
		Marker:  relayMarker,
		RunID:   r.runID,
	}); err != nil {
		r.cfg.Logf(
			"Veeam relay: failed to release a relay lease this run may hold; "+
				"it expires within %s: %v",
			relayLeaseTTL, err)
	}
}

func (r *Relay) serve(l net.Listener, target string) {
	defer r.wg.Done()

	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}

		r.wg.Add(1)

		go func() {
			defer r.wg.Done()
			r.pipe(conn, target)
		}()
	}
}

func (r *Relay) pipe(in net.Conn, target string) {
	defer func() { _ = in.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	out, err := r.cfg.Dial(ctx, "tcp", target)

	cancel()

	if err != nil {
		r.cfg.Logf("Veeam relay: failed to connect to %s: %v", target, err)
		return
	}
	defer func() { _ = out.Close() }()

	finished := make(chan struct{})
	defer close(finished)

	// Stop copying when the relay closes, so Close does not wait on a VBR
	// connection that stays open.
	go func() {
		select {
		case <-r.done:
			_ = in.Close()
			_ = out.Close()
		case <-finished:
		}
	}()

	copied := make(chan struct{}, 2)

	go func() {
		_, _ = io.Copy(out, in)
		closeWrite(out)
		copied <- struct{}{}
	}()

	go func() {
		_, _ = io.Copy(in, out)
		closeWrite(in)
		copied <- struct{}{}
	}()

	<-copied
	<-copied
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

// keepAlive pings the SSH connection every relayKeepAlive until the relay
// closes, and stops the relay when the connection fails or stops answering.
func (r *Relay) keepAlive() {
	defer r.wg.Done()

	t := time.NewTicker(relayKeepAlive)
	defer t.Stop()

	var (
		// pending receives the reply to a ping still waiting for one.
		pending chan error
		misses  int
	)

	for {
		select {
		case <-r.done:
			return
		case <-t.C:
		}

		// Start a ping only when the last one has its reply, so a wedged
		// connection does not collect a goroutine per period.
		if pending == nil {
			pending = make(chan error, 1)

			go func(reply chan<- error) {
				_, _, err := r.client.SendRequest(
					"keepalive@openssh.com", true, nil)
				reply <- err
			}(pending)
		}

		select {
		case <-r.done:
			return
		case err := <-pending:
			pending = nil

			if err != nil {
				// A dropped connection takes the relay down for good; it is
				// not re-established.
				r.cfg.Logf("Veeam relay: lost the SSH connection to the VBR host: %v", err)
				r.fail(fmt.Errorf("veeam relay: lost the SSH connection to the VBR host: %w", err))

				return
			}

			misses = 0
		case <-time.After(relayKeepAlive):
			misses++

			// The reply can queue behind relayed disk data on a slow link,
			// and a lease check that succeeds shows the connection works. A
			// connection that answered neither for the last few periods
			// counts as lost: closing it frees every call that waits on it.
			window := relayKeepAliveMisses * relayKeepAlive
			if misses >= relayKeepAliveMisses && r.sinceConfirmed() >= window {
				r.cfg.Logf(
					"Veeam relay: the SSH connection to the VBR host stopped answering; " +
						"closing it")
				r.fail(errors.New("veeam relay: the SSH connection to the VBR host stopped answering"))
				_ = r.client.Close()

				return
			}

			r.cfg.Logf("Veeam relay: the SSH keepalive to the VBR host got no reply in time")
		}
	}
}

// keepLease refreshes the lease every relayKeepAlive while this run holds it.
func (r *Relay) keepLease() {
	defer r.wg.Done()

	// A schedule of its own, apart from keepAlive, so that a slow keepalive
	// does not delay a refresh.
	t := time.NewTicker(relayKeepAlive)
	defer t.Stop()

	for {
		select {
		case <-r.done:
			return
		case <-t.C:
			if r.Err() != nil {
				return
			}

			if !r.held.Load() {
				continue
			}

			switch err := r.refreshLease(context.Background()); {
			case err == nil:
			case errors.Is(err, ErrLeaseLost), r.Err() != nil:
				// The relay stopped, and Err reports why.
				return
			default:
				// A refresh may time out on a slow VBR host; the lease
				// outlives many keep-alive periods.
				r.cfg.Logf("Veeam relay: %v", err)
			}
		}
	}
}

// Err returns why the relay stopped working, such as ErrLeaseLost once
// another run holds the lease or the VBR host has not confirmed it for nearly
// the lease's lifetime, or nil while it works and after a Close that nothing
// failed before.
func (r *Relay) Err() error {
	if p := r.failure.Load(); p != nil {
		return *p
	}

	// Another run may reclaim a lease that has not been refreshed for
	// relayLeaseTTL, so stop trusting an unconfirmed lease shortly before.
	if r.held.Load() {
		if err := r.leaseExpired(); err != nil {
			r.fail(err)

			if p := r.failure.Load(); p != nil {
				return *p
			}
		}
	}

	return nil
}

// leaseTrusted reports whether a request for this run's own objects, sent
// with no new lease check, still reaches VBR before another run could
// reclaim the lease.
func (r *Relay) leaseTrusted() bool {
	if p := r.failure.Load(); p != nil && errors.Is(*p, ErrLeaseLost) {
		return false
	}

	// A request let through now may take up to the VBR client's timeout to
	// reach VBR, so it must arrive before another run could reclaim the
	// lease.
	return r.acquired.Load() &&
		r.sinceConfirmed() < relayLeaseTTL-relayLeaseMargin-requestTimeout
}

// leaseExpired returns ErrLeaseLost when the VBR host has not confirmed the
// lease for nearly its lifetime, and nil otherwise.
func (r *Relay) leaseExpired() error {
	since := r.sinceConfirmed()
	if since < relayLeaseTTL-relayLeaseMargin {
		return nil
	}

	return fmt.Errorf("%w: the VBR host has not confirmed it for %s",
		ErrLeaseLost, since.Round(time.Second))
}

// sinceConfirmed returns how long ago the last lease confirmation was sent.
func (r *Relay) sinceConfirmed() time.Duration {
	c := r.confirmed.Load()
	if c == nil {
		return relayLeaseTTL
	}

	// The monotonic clock stops while the runner sleeps, and the wall clock
	// can step, so count the longer of the two: an old confirmation must
	// never look recent.
	now := r.cfg.Now()

	return max(now.Sub(*c), now.Round(0).Sub(c.Round(0)))
}

// fail records the first reason the relay stopped working, after which it no
// longer acts on the lease.
func (r *Relay) fail(err error) {
	if r.failure.CompareAndSwap(nil, &err) {
		r.held.Store(false)
	}
}

// CheckLease confirms on the VBR host that this run still holds the relay
// lease and refreshes it, and returns ErrLeaseLost once another run holds it.
func (r *Relay) CheckLease(ctx context.Context) error {
	err := r.refreshLease(ctx)
	if err == nil || errors.Is(err, ErrLeaseLost) {
		return err
	}

	// A relay that stopped reports why it stopped.
	if stopped := r.Err(); stopped != nil {
		return stopped
	}

	return fmt.Errorf("veeam relay: cannot confirm that this run holds the relay lease: %w", err)
}

// Guard decides whether the VBR client may send a request; pass it to
// Client.SetRequestGuard.
func (r *Relay) Guard(ctx context.Context, mutating bool) error {
	own := ownObjects(ctx)

	switch {
	case own && !mutating:
		// A read for this run's own objects, such as a poll that waits for
		// a delete, changes nothing, so it goes ahead even after a loss.
		return nil
	case !mutating:
		// A read needs only a relay that still works.
		return r.Err()
	case own:
		// Deleting this run's own objects by their IDs is safe while no
		// other run can hold the lease, so within the trusted window it
		// needs no check and works after the SSH connection failed. Past
		// the window, it needs the lease checked as for any change. Once
		// the lease is lost, the run that holds it removes them if its
		// vCenter has the same PNID.
		if r.leaseTrusted() {
			return nil
		}
	}

	// A change needs the lease confirmed on the VBR host. A check can fail
	// without the lease being lost, for example when a PowerShell start on
	// the VBR host stalls, so ask up to relayGuardChecks times within
	// relayGuardBudget, which leaves the request at least half of the VBR
	// client's timeout.
	ctx, cancel := context.WithTimeout(ctx, relayGuardBudget)
	defer cancel()

	var err error

	for range relayGuardChecks {
		err = r.CheckLease(ctx)
		if err == nil || errors.Is(err, ErrLeaseLost) || ctx.Err() != nil {
			return err
		}
	}

	return err
}

// refreshLease bumps the lease timestamp on the VBR host while this run holds
// the lease, and marks the relay failed with ErrLeaseLost when it does not.
func (r *Relay) refreshLease(ctx context.Context) error {
	// Checks run one at a time, so a late reply cannot undo a recorded loss.
	// A relay that stopped working does not wait for the lock.
	if err := r.Err(); err != nil {
		return err
	}

	select {
	case r.leaseLock <- struct{}{}:
	case <-r.done:
		return ErrLeaseLost
	case <-ctx.Done():
		return fmt.Errorf("waiting for another lease check: %w", ctx.Err())
	}
	defer func() { <-r.leaseLock }()

	if err := r.Err(); err != nil {
		return err
	}

	if !r.held.Load() {
		return ErrLeaseLost
	}

	ctx, cancel := context.WithTimeout(ctx, relayKeepAlive)
	defer cancel()

	sent := r.cfg.Now()

	out, err := r.runScript(ctx, relayParams{
		Mode:            "refresh",
		Adapter:         r.cfg.LoopbackAdapter,
		Marker:          relayMarker,
		RunID:           r.runID,
		LeaseTTLSeconds: int(relayLeaseTTL / time.Second),
	})
	if err != nil {
		// The lease may have expired while the refresh failed.
		if lost := r.Err(); lost != nil {
			return lost
		}

		return fmt.Errorf("failed to refresh the relay lease on the VBR host: %w", err)
	}

	switch line := strings.TrimSpace(string(out)); line {
	case "owned":
		r.confirmed.Store(&sent)

		// A relay that stopped while the check ran stays stopped, and one that
		// began to close no longer holds the lease.
		if err := r.Err(); err != nil {
			return err
		}

		if !r.held.Load() {
			return ErrLeaseLost
		}

		return nil
	case "lost":
		r.cfg.Logf(
			"Veeam relay: another run now holds the relay lease; " +
				"this run's relay no longer works")
		r.fail(ErrLeaseLost)

		return ErrLeaseLost
	default:
		return fmt.Errorf("unexpected reply to a lease refresh: %q", line)
	}
}

// Close removes what the relay added to the VBR host, releases the lease, and
// disconnects, and is safe to call more than once.
func (r *Relay) Close(ctx context.Context) error {
	r.closeOnce.Do(func() {
		// Stop lease checks: wait up to a keep-alive period for one in
		// flight, and hold the lock only while the state changes, so that a
		// check waiting behind it can end.
		lctx, lcancel := context.WithTimeout(ctx, relayKeepAlive)

		var locked bool

		select {
		case r.leaseLock <- struct{}{}:
			locked = true
		case <-lctx.Done():
		}

		// Record an expiry before the lease stops counting as held.
		_ = r.Err()
		r.held.Store(false)

		if locked {
			<-r.leaseLock
		}

		lcancel()

		acquired := r.acquired.Swap(false)
		close(r.done)

		// Clean up and release the lease. Cleanup runs whenever this run took
		// the lease, even after the relay stopped working: on the VBR host it
		// changes nothing unless the lock file still names this run.
		ctx, cancel := context.WithTimeout(ctx, relayCleanupBudget)
		defer cancel()

		if acquired {
			if _, err := r.runScript(ctx, relayParams{
				Mode:            "cleanup",
				Adapter:         r.cfg.LoopbackAdapter,
				Marker:          relayMarker,
				RunID:           r.runID,
				LeaseTTLSeconds: int(relayLeaseTTL / time.Second),
				LockWaitSeconds: int(relayLockWait / time.Second),
			}); err != nil {
				r.closeErr = fmt.Errorf("veeam relay: failed to clean up the VBR host: %w", err)
			}
		}

		// Close the connection before the listeners: closing a listener
		// waits for a reply that a wedged connection never sends, and the
		// remote forwards end with the connection anyway.
		_ = r.client.Close()

		for _, l := range r.listeners {
			_ = l.Close()
		}

		r.wg.Wait()
	})

	return r.closeErr
}

func listenerPort(l net.Listener) (int, error) {
	a, ok := l.Addr().(*net.TCPAddr)
	if !ok || a.Port == 0 {
		return 0, fmt.Errorf("veeam relay: the VBR host allocated no port for a remote forward (%v)", l.Addr())
	}

	return a.Port, nil
}

// runScript runs relayScript on the VBR host with the given parameters and
// returns its standard output.
func (r *Relay) runScript(ctx context.Context, p relayParams) ([]byte, error) {
	// ctx bounds the whole session, opening and closing included, so a
	// wedged connection cannot block the caller.
	cmd, err := relayCommand(p)
	if err != nil {
		return nil, err
	}

	type result struct {
		out []byte
		err error
	}

	// A wedged connection can leave this goroutine blocked until Close
	// closes the client.
	done := make(chan result, 1)

	go func() {
		s, err := r.client.NewSession()
		if err != nil {
			err = fmt.Errorf("%s relay script: failed to open an SSH session: %w",
				p.Mode, err)
			done <- result{nil, err}

			return
		}
		defer func() { _ = s.Close() }()

		// Close the session once ctx ends, so an abandoned script does not
		// keep a session open on the VBR host.
		stop := context.AfterFunc(ctx, func() { _ = s.Close() })
		defer stop()

		// A session that opened after the caller gave up runs nothing: a
		// late script could race the caller's next attempt on the host.
		if err := ctx.Err(); err != nil {
			done <- result{nil, err}

			return
		}

		var stdout, stderr bytes.Buffer

		s.Stdout = &stdout
		s.Stderr = &stderr

		if err := s.Run(cmd); err != nil {
			output := stdout.String() + " " + stripCLIXML(stderr.String())
			err = fmt.Errorf("%s relay script failed: %w: %s",
				p.Mode, err, strings.TrimSpace(output))
			done <- result{stdout.Bytes(), err}

			return
		}

		done <- result{stdout.Bytes(), nil}
	}()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-done:
		return res.out, res.err
	}
}

// stripCLIXML drops the CLIXML records PowerShell writes to a redirected
// stderr, keeping any plain text.
func stripCLIXML(s string) string {
	var kept []string

	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "#< CLIXML") && !strings.HasPrefix(t, "<Objs") {
			kept = append(kept, t)
		}
	}

	return strings.Join(kept, " ")
}

// relayCommand returns the command line that runs relayScript with p on the
// VBR host, for cmd.exe, the default shell of OpenSSH on Windows.
func relayCommand(p relayParams) (string, error) {
	params, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf(
			"%s relay script: failed to encode its parameters: %w",
			p.Mode, err)
	}

	script := "$relayParams = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" +
		base64.StdEncoding.EncodeToString(params) + "')) | ConvertFrom-Json\n" +
		compactPowerShell(relayScript)

	// Windows PowerShell 5.1 can wait forever for a script of over 4 KB on
	// standard input from Windows OpenSSH. So the script goes in an
	// environment variable on the command line instead: compressed to fit
	// in the 8191 characters cmd.exe accepts, and base64-encoded so that
	// cmd.exe does not alter it.
	const scriptVar = "VMOP_RELAY"

	payload, err := gzipBase64(script)
	if err != nil {
		return "", fmt.Errorf(
			"%s relay script: failed to compress it: %w",
			p.Mode, err)
	}

	// Errors are caught and printed as plain text: with redirected output,
	// PowerShell writes them (and progress records) as CLIXML on stderr,
	// which hides the message. GZipStream gets the enum value, since
	// PowerShell 5.1 finds its constructors ambiguous for 'Decompress'.
	const bootstrap = "$global:ProgressPreference = 'SilentlyContinue'; " +
		"try { $z = New-Object IO.Compression.GZipStream(" +
		"(New-Object IO.MemoryStream(, " +
		"[Convert]::FromBase64String($env:" + scriptVar + "))), " +
		"([IO.Compression.CompressionMode]::Decompress)); " +
		"$s = (New-Object IO.StreamReader($z)).ReadToEnd(); " +
		"& ([scriptblock]::Create($s)) } " +
		"catch { [Console]::Out.WriteLine('ERROR: ' + $_.Exception.Message + ' ' + $_.InvocationInfo.PositionMessage); exit 1 }"

	return "set " + scriptVar + "=" + payload + "&& powershell.exe -NoLogo " +
		"-NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand " +
		encodePowerShell(bootstrap), nil
}

// compactPowerShell drops the comment lines, blank lines, and indentation of
// a script in which no string or comment spans lines.
func compactPowerShell(script string) string {
	var lines []string

	for line := range strings.SplitSeq(script, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			lines = append(lines, line)
		}
	}

	return strings.Join(lines, "\n")
}

// gzipBase64 returns s gzip-compressed and base64-encoded.
func gzipBase64(s string) (string, error) {
	var b bytes.Buffer

	w := gzip.NewWriter(&b)

	if _, err := io.WriteString(w, s); err != nil {
		return "", err
	}

	if err := w.Close(); err != nil {
		return "", err
	}

	return base64.StdEncoding.EncodeToString(b.Bytes()), nil
}

// encodePowerShell encodes a script for powershell.exe -EncodedCommand:
// base64 of its UTF-16LE bytes.
func encodePowerShell(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))

	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}

	return base64.StdEncoding.EncodeToString(b)
}

// relayScript is the PowerShell that manages the relay lease and sets the
// relay up or removes it on the VBR host.
const relayScript = `
# Five modes. "acquire", "refresh", and "release" manage the relay lease, a
# lock file that is also the mutex guarding it: acquire takes the lease when
# it is free, already names this run, or is stale, refresh bumps its
# timestamp and reports whether this run still holds it, and release gives
# back a lease this run holds. "apply" sets the relay up and "cleanup"
# removes it, each only while the lock file still names this run, and
# cleanup also releases the lease.
# Apply records what it adds in a state file before adding it, so a later run
# can remove what a run that died left behind, removes any earlier relay
# first, and before it returns checks that every forwarded endpoint accepts
# connections on the VBR host. Port proxy accepts a connection before it
# connects onward, so this does not prove the runner's side; StartRelay
# checks that separately.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$p = $relayParams
$stateDir = Join-Path $env:ProgramData 'vmop-e2e'
$stateFile = Join-Path $stateDir 'veeam-relay.json'
$lockFile = Join-Path $stateDir 'veeam-relay.lock'
$hostsFile = Join-Path $env:SystemRoot 'System32\drivers\etc\hosts'
$markerPattern = '#\s*' + [regex]::Escape($p.marker) + '\s*$'

# The lock file is both the relay lease and the mutex that guards it. Opening
# it with no sharing is a cross-run critical section, so only one run reads,
# decides, and writes the lease at a time. The lease is the file's contents: a
# run token, its owner, a UTC timestamp in Unix seconds that the holder
# refreshes, and the holder's lease lifetime in seconds. An empty token, or a
# timestamp older than the longer of the holder's and the reader's lifetime,
# means free, so a reader with a shorter lifetime never reclaims early. A
# file that does not parse, from a write cut short, is held by an unknown run
# until it goes stale.
# Open-Lock retries only while another run has the file open, and throws on
# any other I/O error.
function Open-Lock([System.IO.FileMode] $fileMode, [int] $maxTries) {
    $access = [System.IO.FileAccess]::ReadWrite
    $share = [System.IO.FileShare]::None
    for ($i = 0; ; $i++) {
        try {
            return [System.IO.File]::Open($lockFile, $fileMode, $access, $share)
        } catch [System.IO.FileNotFoundException] {
            return $null
        } catch [System.IO.IOException] {
            if (-not (Test-Busy $_.Exception) -or $i -ge $maxTries) { throw }
            Start-Sleep -Milliseconds 100
        }
    }
}

# Test-Busy reports whether an error is a sharing or lock violation, which
# means another run has the lock file open. PowerShell may wrap the .NET
# exception, so the inner exceptions are checked too.
function Test-Busy([System.Exception] $e) {
    for (; $e; $e = $e.InnerException) {
        $code = $e.HResult -band 0xFFFF
        $busy = $code -eq 32 -or $code -eq 33
        if ($e -is [System.IO.IOException] -and $busy) { return $true }
    }
    return $false
}

function Read-Lease($fs) {
    $fs.Position = 0
    $enc = [Text.Encoding]::ASCII
    $reader = New-Object System.IO.StreamReader($fs, $enc, $false, 1024, $true)
    $text = $reader.ReadToEnd()
    $reader.Dispose()
    if ([string]::IsNullOrWhiteSpace($text)) { return $null }
    try { return ($text | ConvertFrom-Json) } catch {
        # A write that was cut short: the lease is held by an unknown run
        # until it goes stale, timed from the file's last write.
        $at = [DateTimeOffset]([System.IO.File]::GetLastWriteTimeUtc($lockFile))
        return [pscustomobject]@{
            runID     = '?'
            owner     = 'an unknown run'
            heartbeat = $at.ToUnixTimeSeconds()
        }
    }
}

function Write-Lease {
    param($fs, [string] $runID, [string] $owner, [int64] $heartbeat,
        [int64] $ttl = 0)
    $data = [ordered]@{
        runID = $runID; owner = $owner; heartbeat = $heartbeat; ttl = $ttl
    }
    $json = [Text.Encoding]::ASCII.GetBytes(($data | ConvertTo-Json -Compress))
    # Write before truncating, so a run killed midway leaves a file that
    # Read-Lease takes as held until it goes stale, never an empty one that
    # reads as free.
    $fs.Position = 0
    $fs.Write($json, 0, $json.Length)
    $fs.SetLength($json.Length)
    $fs.Flush()
}

function Get-NowUnix { [DateTimeOffset]::UtcNow.ToUnixTimeSeconds() }

# Every mode needs an administrator: a run that could take the lease but not
# release it would block other runs until it goes stale.
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = New-Object Security.Principal.WindowsPrincipal($identity)
$admin = [Security.Principal.WindowsBuiltInRole]::Administrator
if (-not $principal.IsInRole($admin)) {
    throw "the SSH user must be an administrator of the VBR host"
}

if ($p.mode -notin 'acquire', 'refresh', 'release', 'apply', 'cleanup') {
    throw ("unknown relay mode '" + $p.mode + "'")
}

if ($p.mode -eq 'acquire') {
    New-Item -ItemType Directory -Force -Path $stateDir | Out-Null
    # One try: the caller waits between attempts, so an attempt never runs
    # past the caller's timeout here.
    try { $fs = Open-Lock ([System.IO.FileMode]::OpenOrCreate) 0 }
    catch [System.IO.IOException] {
        if (Test-Busy $_.Exception) { Write-Output 'busy'; exit 0 }
        throw
    }
    try {
        $lease = Read-Lease $fs
        $mine = $lease -and ($lease.runID -eq $p.runID)
        $ttl = [int64]$p.leaseTTLSeconds
        if ($lease -and [int64]$lease.ttl -gt $ttl) { $ttl = [int64]$lease.ttl }
        # A heartbeat in the future, after the host clock stepped back, keeps
        # the lease held: a live run's lease must never go early, so a dead
        # run's lease is held for the step longer instead.
        $age = (Get-NowUnix) - [int64]$lease.heartbeat
        $free = (-not $lease) -or (-not $lease.runID) -or ($age -ge $ttl)
        if ($mine -or $free) {
            Write-Lease $fs $p.runID $p.owner (Get-NowUnix) $p.leaseTTLSeconds
            Write-Output 'acquired'
        } else {
            Write-Output ('held' + [char]9 + [string]$lease.owner)
        }
    } finally { $fs.Dispose() }
    exit 0
}

# refresh reports whether this run still holds the lease. An I/O error, such
# as the lock file staying busy, fails the script: ownership is then unknown,
# not lost.
if ($p.mode -eq 'refresh') {
    $fs = Open-Lock ([System.IO.FileMode]::Open) 20
    if ($null -eq $fs) { Write-Output 'lost'; exit 0 }
    try {
        $lease = Read-Lease $fs
        if ($lease -and ($lease.runID -eq $p.runID)) {
            $now = Get-NowUnix
            Write-Lease $fs $lease.runID $lease.owner $now $p.leaseTTLSeconds
            Write-Output 'owned'
        } else {
            Write-Output 'lost'
        }
    } finally { $fs.Dispose() }
    exit 0
}

if ($p.mode -eq 'release') {
    $fs = Open-Lock ([System.IO.FileMode]::Open) 20
    if ($null -eq $fs) { exit 0 }
    try {
        $lease = Read-Lease $fs
        if ($lease -and ($lease.runID -eq $p.runID)) { Write-Lease $fs '' '' 0 }
    } finally { $fs.Dispose() }
    exit 0
}

if ($p.mode -eq 'apply' -and
    -not (Get-NetAdapter -Name $p.adapter -ErrorAction SilentlyContinue)) {
    throw ("network adapter '" + $p.adapter + "' does not exist; create a dedicated loopback adapter with that name (see test/e2e/README.md)")
}

function Write-Hosts([string[]] $lines) {
    for ($i = 0; ; $i++) {
        try { Set-Content -Path $hostsFile -Value $lines -Encoding ASCII; return }
        catch { if ($i -ge 10) { throw }; Start-Sleep -Milliseconds 500 }
    }
}

function Remove-Relay {
    $addresses = @(Get-NetIPAddress -InterfaceAlias $p.adapter -AddressFamily IPv4 -ErrorAction SilentlyContinue |
        Where-Object { $_.PrefixLength -eq 32 })
    $listen = @($addresses | ForEach-Object { $_.IPAddress })
    if (Test-Path $stateFile) {
        $old = Get-Content -Raw $stateFile | ConvertFrom-Json
        $listen += @($old.forwards | ForEach-Object { $_.listenAddress })
    }
    foreach ($line in (netsh interface portproxy show v4tov4)) {
        if ($line -match '^\s*(\d+\.\d+\.\d+\.\d+)\s+(\d+)\s+\S+\s+\d+\s*$' -and $listen -contains $Matches[1]) {
            netsh interface portproxy delete v4tov4 listenaddress=$($Matches[1]) listenport=$($Matches[2]) | Out-Null
        }
    }
    $addresses | ForEach-Object { Remove-NetIPAddress -InputObject $_ -Confirm:$false }
    if (Test-Path $hostsFile) {
        $lines = @(Get-Content $hostsFile)
        $kept = @($lines | Where-Object { $_ -notmatch $markerPattern })
        if ($kept.Count -ne $lines.Count) { Write-Hosts $kept }
    }
    Remove-Item -Force -ErrorAction SilentlyContinue $stateFile
    Clear-DnsClientCache
}

function Apply-Relay {
    if ((Get-Service iphlpsvc).Status -ne 'Running') {
        throw "the IP Helper service (iphlpsvc), which Windows port proxy needs, is not running"
    }

    New-Item -ItemType Directory -Force -Path $stateDir | Out-Null
    $p | ConvertTo-Json -Depth 5 | Set-Content -Path $stateFile -Encoding ASCII

    # Not SkipAsSource: a local connection to an address that may not be a
    # source has no source address, and fails as "unreachable host". Other
    # traffic still leaves from the real NIC, as only these /32s route here.
    foreach ($ip in $p.addresses) {
        $address = @{
            InterfaceAlias = $p.adapter
            IPAddress      = $ip
            PrefixLength   = 32
            PolicyStore    = 'ActiveStore'
        }
        New-NetIPAddress @address | Out-Null
    }
    foreach ($ip in $p.addresses) {
        for ($i = 0; ; $i++) {
            $a = Get-NetIPAddress -InterfaceAlias $p.adapter -IPAddress $ip
            if ($a.AddressState -eq 'Preferred') { break }
            if ($i -ge 30) {
                throw ("address " + $ip + " did not become usable on adapter " + $p.adapter)
            }
            Start-Sleep -Seconds 1
        }
    }

    foreach ($f in $p.forwards) {
        $proxy = @('interface', 'portproxy', 'add', 'v4tov4',
            "listenaddress=$($f.listenAddress)", "listenport=$($f.listenPort)",
            'connectaddress=127.0.0.1', "connectport=$($f.connectPort)")
        $out = netsh @proxy
        if ($LASTEXITCODE -ne 0) {
            throw ("netsh portproxy add " + $f.listenAddress + ":" + $f.listenPort + " failed: " + $out)
        }
    }

    $lines = @()
    if (Test-Path $hostsFile) { $lines = @(Get-Content $hostsFile) }
    $tab = [char]9
    foreach ($h in $p.hosts) {
        $lines += ($h.ip + $tab + $h.name + $tab + "# " + $p.marker)
    }
    Write-Hosts $lines
    Clear-DnsClientCache
}

function Test-Forwards {
    foreach ($f in $p.forwards) {
        $ok = $false
        for ($i = 0; $i -lt 5 -and -not $ok; $i++) {
            $c = New-Object Net.Sockets.TcpClient
            try {
                $task = $c.ConnectAsync($f.listenAddress, [int]$f.listenPort)
                $ok = $task.Wait(5000) -and $c.Connected
            } catch { $ok = $false }
            finally { $c.Dispose() }
            if (-not $ok) { Start-Sleep -Seconds 2 }
        }
        if (-not $ok) {
            throw ("cannot connect to " + $f.listenAddress + ":" + $f.listenPort + " through the relay")
        }
    }
}

# Hold the lease mutex, re-check this run still holds the lease, then change
# the host. A run that lost the lease while paused finds another run's token
# and changes nothing. cleanup also releases the lease, clearing its token so
# a waiting run takes it at once.
# Wait for the lock file as long as the runner allows (lockWaitSeconds): apply
# and cleanup are the holder's own steps, and another run only opens it
# briefly.
$fs = Open-Lock ([System.IO.FileMode]::Open) (10 * [int]$p.lockWaitSeconds)
if ($null -eq $fs) {
    if ($p.mode -eq 'cleanup') { exit 0 }
    throw "the relay lease is gone; another run may hold it"
}
$owned = $false
try {
    $lease = Read-Lease $fs
    $owned = $lease -and ($lease.runID -eq $p.runID)
    if ($owned) {
        $now = Get-NowUnix
        Write-Lease $fs $lease.runID $lease.owner $now $p.leaseTTLSeconds
        if ($p.mode -eq 'cleanup') {
            # Release the lease even when removing the relay fails: the next
            # run's apply removes what is left.
            try { Remove-Relay } finally { Write-Lease $fs '' '' 0 }
        } else {
            Remove-Relay
            Apply-Relay
            # Refresh again: apply can run for a while, and the lease must be
            # fresh when the mutex is released, so no run reclaims it next.
            $now = Get-NowUnix
            Write-Lease $fs $lease.runID $lease.owner $now $p.leaseTTLSeconds
        }
    }
} finally { $fs.Dispose() }

if (-not $owned) {
    if ($p.mode -eq 'cleanup') { exit 0 }
    throw "the relay lease is no longer held by this run"
}

if ($p.mode -eq 'apply') { Test-Forwards }
`
