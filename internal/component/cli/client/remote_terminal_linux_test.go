// Design: docs/guide/config-editor.md -- remote CLI sessions use the daemon's terminal.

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
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/ssh"
	"github.com/creack/pty"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
)

// VALIDATES: the remote interactive entry point reaches command mode on an
// authenticated SSH PTY, with one login and no preliminary exec request.
// PREVENTS: verifying the router password twice before the first prompt.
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
	var logins, shells atomic.Int32
	server := &ssh.Server{
		HostSigners: []ssh.Signer{signer},
		PasswordHandler: func(ctx ssh.Context, password string) bool {
			logins.Add(1)
			return ctx.User() == "operator" && password == "terminal-proof"
		},
		Handler: func(s ssh.Session) {
			if cmd := s.RawCommand(); cmd != "" {
				t.Errorf("unexpected SSH exec %q before the terminal", cmd)
				return
			}
			if _, _, ok := s.Pty(); !ok {
				t.Error("the shell received no PTY")
			}
			if !slices.Contains(s.Environ(), sshclient.EnvCLIMode+"="+sshclient.CLIModeCommand) {
				t.Errorf("shell environment %v did not request command mode", s.Environ())
			}
			shells.Add(1)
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
	})

	// Run opens /dev/tty. Give just the child a controlling terminal so this
	// exercises the actual SSH shell even when the test runner has no tty.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRemoteInteractiveAuthenticatesOnce$")
	child.Env = append(os.Environ(), endpoint+"="+listener.Addr().String(), "ze.ssh.password=terminal-proof", "ze.config.dir="+t.TempDir())
	var diagnostic bytes.Buffer
	child.Stdout, child.Stderr = &diagnostic, &diagnostic
	terminal, err := pty.StartWithSize(child, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close() //nolint:errcheck // The child session owns the result.
	if err := child.Wait(); err != nil {
		t.Fatalf("remote terminal: %v: %s", err, diagnostic.String())
	}
	if got := logins.Load(); got != 1 {
		t.Errorf("password authentications = %d, want one", got)
	}
	if got := shells.Load(); got != 1 {
		t.Errorf("remote shells = %d, want one", got)
	}
}
