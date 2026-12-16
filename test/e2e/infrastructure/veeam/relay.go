// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package veeam

import (
	"bytes"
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

	// relayKeepAlive is how often the keep-alive runs: it pings the SSH
	// connection and refreshes the relay lease (see acquireLock).
	relayKeepAlive = 30 * time.Second

	// relayLeaseTTL is how long a lease stays valid without a refresh: a few
	// keep-alive periods, so a missed refresh or two is tolerated before
	// another run may reclaim it.
	relayLeaseTTL = 3 * relayKeepAlive
)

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

	// LockTimeout is how long to wait for a relay another run holds.
	LockTimeout  time.Duration
	LockInterval time.Duration

	// Dial opens a connection to a testbed address from the E2E runner,
	// typically through the jumphost tunnel.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)

	// Logf, when set, receives progress messages.
	Logf func(format string, args ...any)
}

// Relay lets VBR reach an isolated testbed. See StartRelay.
type Relay struct {
	cfg       RelayConfig
	client    *ssh.Client
	runID     string
	held      atomic.Bool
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
	Addresses       []string         `json:"addresses,omitempty"`
	Hosts           []relayHostEntry `json:"hosts,omitempty"`
	Forwards        []relayForward   `json:"forwards,omitempty"`
}

// StartRelay makes the testbed addresses in cfg reachable from the VBR host,
// so VBR can read the vCenter inventory and move disk data to and from the
// ESXi hosts of an isolated testbed, which only the E2E runner can reach
// through the jumphost.
//
// It logs in to the VBR host over SSH and, as an administrator there:
//
//   - adds each target address to the dedicated loopback adapter, so VBR's
//     connections to the addresses vCenter reports stay on the host;
//   - adds hosts-file entries for cfg.HostNames, such as the vCenter PNID,
//     which only resolves inside the testbed;
//   - forwards each target address and port with Windows port proxy to an
//     SSH remote forward, which the runner connects to the real address
//     with cfg.Dial.
//
// Isolated testbeds reuse addresses and PNIDs, so only one relay can be up
// on a VBR host at a time. The relay holds a lease to serialize runs: a lock
// file on the VBR host that names the holding run and carries a timestamp the
// keep-alive refreshes. A run takes the lease by creating the file when it is
// absent, or by reclaiming it when its timestamp has gone stale, so a run
// that died frees the lease with no cleanup of its own. A relay waits up to
// cfg.LockTimeout for the lease, then removes whatever a dead run left behind
// before it adds its own. Setting up and cleaning up each act only while the
// lock file still names this run, so a run that lost the lease while paused
// changes nothing.
//
// Close removes everything again and releases the lease. A dropped SSH
// connection takes the relay down; it is not re-established.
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

	r := &Relay{cfg: cfg, client: client, runID: runID, done: make(chan struct{})}

	r.wg.Add(1)

	go r.keepAlive()

	if err := r.start(ctx); err != nil {
		if closeErr := r.Close(ctx); closeErr != nil {
			err = errors.Join(err, closeErr)
		}

		return nil, err
	}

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
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("veeam relay: failed to generate a lease token: %w", err)
	}

	return hex.EncodeToString(b[:]), nil
}

func (r *Relay) start(ctx context.Context) error {
	// Windows only checks that its side of each forward listens, so check
	// the runner's side here: every target must be reachable from the
	// runner. Check before waiting for the lock, to fail fast.
	if err := r.checkTargets(ctx); err != nil {
		return err
	}

	if err := r.acquireLock(ctx); err != nil {
		return err
	}

	params := relayParams{
		Mode:    "apply",
		Adapter: r.cfg.LoopbackAdapter,
		Marker:  relayMarker,
		Owner:   r.cfg.Owner,
		RunID:   r.runID,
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

			l, err := r.client.Listen("tcp", "127.0.0.1:0")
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

	if _, err := r.runScript(ctx, params); err != nil {
		return fmt.Errorf("veeam relay: failed to set up the VBR host: %w", err)
	}

	for i, f := range params.Forwards {
		r.cfg.Logf("Veeam relay: %s:%d on the VBR host -> %s:%d in the testbed", f.ListenAddress, f.ListenPort, f.ListenAddress, targets[i])
	}

	return nil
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

// acquireLock takes the relay lease, waiting for one that another run holds.
// The acquire script reports "acquired" when it takes or reclaims the lease,
// or "held" and the holder's owner when another run's lease is still valid.
func (r *Relay) acquireLock(ctx context.Context) error {
	deadline := time.Now().Add(r.cfg.LockTimeout)
	logged := false
	holder := "its owner is unknown"

	for {
		out, err := r.runScript(ctx, relayParams{
			Mode:            "acquire",
			Adapter:         r.cfg.LoopbackAdapter,
			Marker:          relayMarker,
			Owner:           r.cfg.Owner,
			RunID:           r.runID,
			LeaseTTLSeconds: int(relayLeaseTTL / time.Second),
		})
		if err != nil {
			return fmt.Errorf("veeam relay: failed to take the relay lease on the VBR host: %w", err)
		}

		line := strings.TrimSpace(string(out))
		if line == "acquired" {
			r.held.Store(true)
			return nil
		}

		if owner := strings.TrimSpace(strings.TrimPrefix(line, "held")); owner != "" {
			holder = "it is held by " + owner
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("veeam relay: another run held the relay on the VBR host for over %s; %s",
				r.cfg.LockTimeout, holder)
		}

		if !logged {
			r.cfg.Logf("Veeam relay: waiting up to %s for another run's relay on the VBR host to go away; %s", r.cfg.LockTimeout, holder)
			logged = true
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.cfg.LockInterval):
		}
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

func (r *Relay) keepAlive() {
	defer r.wg.Done()

	t := time.NewTicker(relayKeepAlive)
	defer t.Stop()

	for {
		select {
		case <-r.done:
			return
		case <-t.C:
			if !r.keepAlivePing() {
				return
			}

			if r.held.Load() {
				r.refreshLease()
			}
		}
	}
}

// keepAlivePing sends one SSH keepalive, bounded by relayKeepAlive so a
// wedged connection cannot stall the lease refresh, and reports whether
// the connection is still usable.
func (r *Relay) keepAlivePing() bool {
	done := make(chan error, 1)
	go func() {
		_, _, err := r.client.SendRequest("keepalive@openssh.com", true, nil)
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			r.cfg.Logf("Veeam relay: lost the SSH connection to the VBR host: %v", err)
			return false
		}

		return true
	case <-time.After(relayKeepAlive):
		r.cfg.Logf("Veeam relay: SSH keepalive to the VBR host timed out; treating the connection as lost")
		return false
	}
}

// refreshLease bumps the lease timestamp so another run does not reclaim it.
// A failure is logged, not fatal: a few missed refreshes are tolerated.
func (r *Relay) refreshLease() {
	ctx, cancel := context.WithTimeout(context.Background(), relayKeepAlive)
	defer cancel()

	if _, err := r.runScript(ctx, relayParams{
		Mode:    "refresh",
		Adapter: r.cfg.LoopbackAdapter,
		Marker:  relayMarker,
		RunID:   r.runID,
	}); err != nil {
		r.cfg.Logf("Veeam relay: failed to refresh the relay lease on the VBR host: %v", err)
	}
}

// Close removes what the relay added to the VBR host and releases the lease,
// then disconnects. It is safe to call more than once.
func (r *Relay) Close(ctx context.Context) error {
	r.closeOnce.Do(func() {
		// Stop refreshing, then clean up and release the lease. Only a run that
		// still holds it cleans up; cleanup re-checks ownership on the VBR host.
		held := r.held.Swap(false)
		close(r.done)

		if held {
			if _, err := r.runScript(ctx, relayParams{
				Mode:    "cleanup",
				Adapter: r.cfg.LoopbackAdapter,
				Marker:  relayMarker,
				RunID:   r.runID,
			}); err != nil {
				r.closeErr = fmt.Errorf("veeam relay: failed to clean up the VBR host: %w", err)
			}
		}

		for _, l := range r.listeners {
			_ = l.Close()
		}

		_ = r.client.Close()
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
	cmd, stdin, err := relayCommand(p)
	if err != nil {
		return nil, err
	}

	s, err := r.client.NewSession()
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.Close() }()

	var stdout, stderr bytes.Buffer

	s.Stdin = strings.NewReader(stdin)
	s.Stdout = &stdout
	s.Stderr = &stderr

	errc := make(chan error, 1)
	go func() { errc <- s.Run(cmd) }()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err = <-errc:
	}

	if err != nil {
		return stdout.Bytes(), fmt.Errorf("%s relay script failed: %w: %s", p.Mode, err, strings.TrimSpace(stdout.String()+" "+stripCLIXML(stderr.String())))
	}

	return stdout.Bytes(), nil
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

// relayCommand returns the command line to run on the VBR host and the script
// to send on its standard input. The script is too long for a cmd.exe command
// line, the default OpenSSH shell on Windows, so only a short bootstrap that
// reads the script from standard input goes on the command line, encoded so
// that neither cmd.exe nor PowerShell, if it is the default shell, alters it.
func relayCommand(p relayParams) (string, string, error) {
	params, err := json.Marshal(p)
	if err != nil {
		return "", "", err
	}

	script := "$relayParams = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" +
		base64.StdEncoding.EncodeToString(params) + "')) | ConvertFrom-Json\n" + relayScript

	// Errors are caught and printed as plain text: with redirected output,
	// PowerShell writes them (and progress records) as CLIXML on stderr,
	// which hides the message.
	const bootstrap = "$global:ProgressPreference = 'SilentlyContinue'; " +
		"try { $s = [Console]::In.ReadToEnd(); & ([scriptblock]::Create($s)) } " +
		"catch { [Console]::Out.WriteLine('ERROR: ' + $_.Exception.Message + ' ' + $_.InvocationInfo.PositionMessage); exit 1 }"

	return "powershell.exe -NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand " +
		encodePowerShell(bootstrap), script, nil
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

// relayScript serves four modes on the VBR host. "acquire" and "refresh"
// manage the relay lease, a lock file that is also the mutex guarding it:
// acquire takes the lease by creating the file or reclaiming a stale one,
// refresh bumps its timestamp. "apply" sets the relay up and "cleanup" removes
// it, each only while the lock file still names this run, and cleanup also
// releases the lease. Apply records what it adds in a state file before
// adding it, so a later run can remove what a run that died left behind,
// removes any earlier relay first, and before it returns checks that every
// forwarded endpoint accepts connections on the VBR host. (Port proxy accepts
// a connection before it connects onward, so this does not prove the runner's
// side; StartRelay checks that separately.)
const relayScript = `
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
# run token, its owner, and a UTC timestamp in Unix seconds that the holder
# refreshes. An empty token, or a timestamp older than the TTL, means free.
function Open-Lock([System.IO.FileMode] $fileMode, [int] $maxTries) {
    for ($i = 0; ; $i++) {
        try {
            return [System.IO.File]::Open($lockFile, $fileMode, [System.IO.FileAccess]::ReadWrite, [System.IO.FileShare]::None)
        } catch [System.IO.FileNotFoundException] {
            return $null
        } catch [System.IO.IOException] {
            if ($i -ge $maxTries) { throw }
            Start-Sleep -Milliseconds 100
        }
    }
}

function Read-Lease($fs) {
    $fs.Position = 0
    $reader = New-Object System.IO.StreamReader($fs, [Text.Encoding]::ASCII, $false, 1024, $true)
    $text = $reader.ReadToEnd()
    $reader.Dispose()
    if ([string]::IsNullOrWhiteSpace($text)) { return $null }
    try { return ($text | ConvertFrom-Json) } catch { return $null }
}

function Write-Lease($fs, [string] $runID, [string] $owner, [int64] $heartbeat) {
    $json = [Text.Encoding]::ASCII.GetBytes(([ordered]@{ runID = $runID; owner = $owner; heartbeat = $heartbeat } | ConvertTo-Json -Compress))
    $fs.SetLength(0)
    $fs.Position = 0
    $fs.Write($json, 0, $json.Length)
    $fs.Flush()
}

function Get-NowUnix { [DateTimeOffset]::UtcNow.ToUnixTimeSeconds() }

if ($p.mode -eq 'acquire') {
    New-Item -ItemType Directory -Force -Path $stateDir | Out-Null
    try { $fs = Open-Lock ([System.IO.FileMode]::OpenOrCreate) 1200 }
    catch [System.IO.IOException] { Write-Output ('held' + [char]9); exit 0 }
    try {
        $lease = Read-Lease $fs
        $mine = $lease -and ($lease.runID -eq $p.runID)
        $free = (-not $lease) -or (-not $lease.runID) -or
            (((Get-NowUnix) - [int64]$lease.heartbeat) -ge [int64]$p.leaseTTLSeconds)
        if ($mine -or $free) {
            Write-Lease $fs $p.runID $p.owner (Get-NowUnix)
            Write-Output 'acquired'
        } else {
            Write-Output ('held' + [char]9 + [string]$lease.owner)
        }
    } finally { $fs.Dispose() }
    exit 0
}

if ($p.mode -eq 'refresh') {
    try { $fs = Open-Lock ([System.IO.FileMode]::Open) 20 }
    catch [System.IO.IOException] { exit 0 }
    if ($null -eq $fs) { exit 0 }
    try {
        $lease = Read-Lease $fs
        if ($lease -and ($lease.runID -eq $p.runID)) {
            Write-Lease $fs $lease.runID $lease.owner (Get-NowUnix)
        }
    } finally { $fs.Dispose() }
    exit 0
}

$principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw "the SSH user must be an administrator of the VBR host"
}
if ($p.mode -eq 'apply' -and -not (Get-NetAdapter -Name $p.adapter -ErrorAction SilentlyContinue)) {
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
        New-NetIPAddress -InterfaceAlias $p.adapter -IPAddress $ip -PrefixLength 32 -PolicyStore ActiveStore | Out-Null
    }
    foreach ($ip in $p.addresses) {
        for ($i = 0; (Get-NetIPAddress -InterfaceAlias $p.adapter -IPAddress $ip).AddressState -ne 'Preferred'; $i++) {
            if ($i -ge 30) { throw ("address " + $ip + " did not become usable on adapter " + $p.adapter) }
            Start-Sleep -Seconds 1
        }
    }

    foreach ($f in $p.forwards) {
        $out = netsh interface portproxy add v4tov4 listenaddress=$($f.listenAddress) listenport=$($f.listenPort) connectaddress=127.0.0.1 connectport=$($f.connectPort)
        if ($LASTEXITCODE -ne 0) { throw ("netsh portproxy add " + $f.listenAddress + ":" + $f.listenPort + " failed: " + $out) }
    }

    $lines = @()
    if (Test-Path $hostsFile) { $lines = @(Get-Content $hostsFile) }
    $tab = [char]9
    foreach ($h in $p.hosts) { $lines += ($h.ip + $tab + $h.name + $tab + "# " + $p.marker) }
    Write-Hosts $lines
    Clear-DnsClientCache
}

function Test-Forwards {
    foreach ($f in $p.forwards) {
        $ok = $false
        for ($i = 0; $i -lt 5 -and -not $ok; $i++) {
            $c = New-Object Net.Sockets.TcpClient
            try { $ok = $c.ConnectAsync($f.listenAddress, [int]$f.listenPort).Wait(5000) -and $c.Connected } catch { $ok = $false }
            finally { $c.Dispose() }
            if (-not $ok) { Start-Sleep -Seconds 2 }
        }
        if (-not $ok) { throw ("cannot connect to " + $f.listenAddress + ":" + $f.listenPort + " through the relay") }
    }
}

# Hold the lease mutex, re-check this run still holds the lease, then change
# the host. A run that lost the lease while paused finds another run's token
# and changes nothing. cleanup also releases the lease, clearing its token so
# a waiting run takes it at once.
$fs = Open-Lock ([System.IO.FileMode]::Open) 1200
if ($null -eq $fs) {
    if ($p.mode -eq 'cleanup') { exit 0 }
    throw "the relay lease is gone; another run may hold it"
}
$owned = $false
try {
    $lease = Read-Lease $fs
    $owned = $lease -and ($lease.runID -eq $p.runID)
    if ($owned) {
        Write-Lease $fs $lease.runID $lease.owner (Get-NowUnix)
        Remove-Relay
        if ($p.mode -eq 'cleanup') {
            Write-Lease $fs '' '' 0
        } else {
            Apply-Relay
            # Refresh again: apply can run for a while, and the lease must be
            # fresh when the mutex is released, so no run reclaims it next.
            Write-Lease $fs $lease.runID $lease.owner (Get-NowUnix)
        }
    }
} finally { $fs.Dispose() }

if (-not $owned) {
    if ($p.mode -eq 'cleanup') { exit 0 }
    throw "the relay lease is no longer held by this run"
}

if ($p.mode -eq 'apply') { Test-Forwards }
`
