// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package ssh_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"sync"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/crypto/ssh"

	e2essh "github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/ssh"
)

// fakeSSHServer is an SSH server that runs every command by replying "ok", and
// can cut its connections to look like a dropped tunnel.
type fakeSSHServer struct {
	listener net.Listener

	mu    sync.Mutex
	conns []*ssh.ServerConn

	// dropOnExec closes the connection when a command arrives, without
	// sending an exit status.
	dropOnExec atomic.Bool
}

func newFakeSSHServer() *fakeSSHServer {
	GinkgoHelper()

	_, key, err := ed25519.GenerateKey(rand.Reader)
	Expect(err).ToNot(HaveOccurred(), "generate host key")
	signer, err := ssh.NewSignerFromKey(key)
	Expect(err).ToNot(HaveOccurred(), "create host key signer")

	config := &ssh.ServerConfig{NoClientAuth: true}
	config.AddHostKey(signer)

	var lc net.ListenConfig
	listener, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	Expect(err).ToNot(HaveOccurred(), "listen for the fake SSH server")

	s := &fakeSSHServer{listener: listener}
	go func() {
		for {
			nc, err := listener.Accept()
			if err != nil {
				return
			}
			go s.serve(nc, config)
		}
	}()

	return s
}

func (s *fakeSSHServer) addr() string { return s.listener.Addr().String() }

func (s *fakeSSHServer) serve(nc net.Conn, config *ssh.ServerConfig) {
	conn, chans, reqs, err := ssh.NewServerConn(nc, config)
	if err != nil {
		_ = nc.Close()
		return
	}

	s.mu.Lock()
	s.conns = append(s.conns, conn)
	s.mu.Unlock()

	go ssh.DiscardRequests(reqs)

	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "session only")
			continue
		}
		ch, chReqs, err := newChan.Accept()
		if err != nil {
			continue
		}
		go func() {
			for req := range chReqs {
				if req.Type != "exec" {
					_ = req.Reply(false, nil)
					continue
				}
				if s.dropOnExec.Load() {
					_ = conn.Close()
					return
				}
				_ = req.Reply(true, nil)
				_, _ = ch.Write([]byte("ok"))
				_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
				_ = ch.Close()
			}
		}()
	}
}

// dropConnections closes every connection the server has accepted.
func (s *fakeSSHServer) dropConnections() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, c := range s.conns {
		_ = c.Close()
	}
	s.conns = nil
}

var _ = Describe("SSH command runner reconnect", func() {
	var (
		server *fakeSSHServer
		dials  atomic.Int32
		fail   atomic.Bool
		runner e2essh.SSHCommandRunner
	)

	BeforeEach(func() {
		server = newFakeSSHServer()
		DeferCleanup(server.listener.Close)

		dials.Store(0)
		fail.Store(false)

		config := &ssh.ClientConfig{User: "root", HostKeyCallback: ssh.InsecureIgnoreHostKey()}

		var err error
		runner, err = e2essh.NewSSHCommandRunnerWithDialer(server.addr(), func() (*ssh.Client, error) {
			dials.Add(1)
			if fail.Load() {
				return nil, net.ErrClosed
			}

			return ssh.Dial("tcp", server.addr(), config)
		})
		Expect(err).ToNot(HaveOccurred(), "create runner")
		DeferCleanup(runner.Close)
	})

	It("connects once and reuses the connection", func() {
		for range 3 {
			out, err := runner.RunCommand("true")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(out)).To(Equal("ok"))
		}
		Expect(dials.Load()).To(BeEquivalentTo(1))
	})

	It("dials a new connection when the old one was closed between commands", func() {
		_, err := runner.RunCommand("true")
		Expect(err).ToNot(HaveOccurred())

		server.dropConnections()

		Eventually(func() error {
			out, err := runner.RunCommand("true")
			if err == nil {
				Expect(string(out)).To(Equal("ok"))
			}

			return err
		}).Should(Succeed())
		Expect(dials.Load()).To(BeEquivalentTo(2))

		// The new connection is reused.
		_, err = runner.RunCommand("true")
		Expect(err).ToNot(HaveOccurred())
		Expect(dials.Load()).To(BeEquivalentTo(2))
	})

	It("reports both errors when the reconnect fails, then recovers once the host is back", func() {
		_, err := runner.RunCommand("true")
		Expect(err).ToNot(HaveOccurred())

		server.dropConnections()
		fail.Store(true)

		Eventually(func() error {
			_, err := runner.RunCommand("true")
			return err
		}).Should(MatchError(ContainSubstring("failed to reconnect")))

		fail.Store(false)
		out, err := runner.RunCommand("true")
		Expect(err).ToNot(HaveOccurred())
		Expect(string(out)).To(Equal("ok"))
	})

	It("does not rerun a command that was cut off, but the next command reconnects", func() {
		_, err := runner.RunCommand("true")
		Expect(err).ToNot(HaveOccurred())

		server.dropOnExec.Store(true)
		_, err = runner.RunCommand("true")
		Expect(err).To(HaveOccurred())
		Expect(dials.Load()).To(BeEquivalentTo(1))

		server.dropOnExec.Store(false)
		out, err := runner.RunCommand("true")
		Expect(err).ToNot(HaveOccurred())
		Expect(string(out)).To(Equal("ok"))
		Expect(dials.Load()).To(BeEquivalentTo(2))
	})

	It("fails after Close instead of reconnecting", func() {
		Expect(runner.Close()).To(Succeed())

		_, err := runner.RunCommand("true")
		Expect(err).To(MatchError(ContainSubstring("closed")))
		Expect(dials.Load()).To(BeEquivalentTo(1))
	})
})
