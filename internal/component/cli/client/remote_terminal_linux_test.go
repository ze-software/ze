// Design: docs/architecture/cli/README.md -- ze cli opens ze-cli SSH subsystem and renders locally.

package client

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/ssh"
	"github.com/creack/pty"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/cli/protocol"
)

// VALIDATES: the remote interactive entry point authenticates once, opens the
// ze-cli SSH subsystem (zero shell PTYs), renders cli.Model locally, and exits
// cleanly on exit.
// PREVENTS: verifying the router password twice or opening a server shell PTY
// for interactive ze cli.
func TestRemoteInteractiveAuthenticatesOnce(t *testing.T) {
	const endpoint = "ZE_TEST_REMOTE_INTERACTIVE_ENDPOINT"
	if address := os.Getenv(endpoint); address != "" {
		if code := Run([]string{"--remote", address, "--user", "operator"}); code != 0 {
			t.Fatalf("remote terminal exited %d", code)
		}
		return
	}

	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := gossh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}

	var logins, shells, subsystems atomic.Int32
	backend := &testCLISubsystemBackend{}
	var wg sync.WaitGroup
	server := &ssh.Server{
		HostSigners: []ssh.Signer{signer},
		PasswordHandler: func(ctx ssh.Context, password string) bool {
			logins.Add(1)
			return ctx.User() == "operator" && password == "terminal-proof"
		},
		Handler: func(s ssh.Session) {
			shells.Add(1)
			t.Errorf("unexpected server shell PTY opened for %q", s.RawCommand())
		},
		SubsystemHandlers: map[string]ssh.SubsystemHandler{
			protocol.SubsystemName: func(s ssh.Session) {
				subsystems.Add(1)
				sess, sessErr := protocol.NewServerSession(s, backend)
				if sessErr != nil {
					t.Errorf("NewServerSession: %v", sessErr)
					return
				}
				wg.Add(1)
				defer wg.Done()
				if runErr := sess.Run(s.Context()); runErr != nil {
					t.Errorf("ServerSession.Run: %v", runErr)
				}
			},
		},
	}
	var network net.ListenConfig
	listener, err := network.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
		// Close even when a failure kept Serve from registering the listener.
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Error(err)
		}
		if err := <-done; !errors.Is(err, ssh.ErrServerClosed) {
			t.Errorf("SSH listener: %v", err)
		}
		wg.Wait()
	})

	// Run opens /dev/tty. Give just the child a controlling terminal so this
	// exercises the actual local Bubble Tea loop even when the test runner has no tty.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRemoteInteractiveAuthenticatesOnce$")
	child.Env = append(os.Environ(), endpoint+"="+listener.Addr().String(), "ze.ssh.password=terminal-proof", "ze.config.dir="+t.TempDir(), "XDG_CACHE_HOME="+t.TempDir())
	var diagnostic bytes.Buffer
	child.Stdout, child.Stderr = &diagnostic, &diagnostic
	terminal, err := pty.StartWithSize(child, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close() //nolint:errcheck // The child session owns the result.

	ptyOutCh := driveLocalPTYUntilPromptAndExit(t, terminal)

	if err := child.Wait(); err != nil {
		t.Fatalf("remote terminal: %v: %s", err, diagnostic.String())
	}
	ptyOut := <-ptyOutCh
	if !bytes.Contains([]byte(ptyOut), []byte("ze>")) {
		t.Errorf("local PTY output did not render operational prompt: %q", ptyOut)
	}
	if got := logins.Load(); got != 1 {
		t.Errorf("password authentications = %d, want one", got)
	}
	if got := subsystems.Load(); got != 1 {
		t.Errorf("ze-cli subsystems = %d, want one", got)
	}
	if got := backend.helloCalls.Load(); got != 1 {
		t.Errorf("hello RPC calls = %d, want one", got)
	}
	if got := shells.Load(); got != 0 {
		t.Errorf("remote shell PTYs = %d, want zero", got)
	}
}
