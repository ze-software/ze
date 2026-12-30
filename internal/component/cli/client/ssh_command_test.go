// Design: docs/guide/cli.md -- ze ssh opens the server-hosted interactive SSH PTY terminal.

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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/ssh"
	"github.com/creack/pty"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: ze ssh registers as a root handler with the same connection and AI
// flags as ze cli (without -c or --format), and refuses -c with a 3-part opererr
// naming ze cli -c.
// PREVENTS: ze ssh missing from root dispatch or silently ignoring/failing -c
// without guiding the operator to ze cli -c.
func TestZESSHCommandFlagsAndExecRefusal(t *testing.T) {
	if registry.LookupRoot("ssh") == nil {
		t.Fatal("root handler \"ssh\" is not registered")
	}

	sshFlags := registry.CommandFlags("ssh")
	cliFlags := registry.CommandFlags("cli")
	got := make(map[string]registry.FlagSpec, len(sshFlags))
	for _, f := range sshFlags {
		got[f.Name] = f
	}
	cliByName := make(map[string]registry.FlagSpec, len(cliFlags))
	for _, f := range cliFlags {
		cliByName[f.Name] = f
	}
	for _, want := range []string{"--user", "-u", "--remote", "--host", "--ai-profile", "--no-ai", "--ai-endpoint", "--ai-model"} {
		sshSpec, ok := got[want]
		if !ok {
			t.Errorf("ze ssh flag declaration missing %q", want)
			continue
		}
		cliSpec, ok := cliByName[want]
		if !ok {
			t.Errorf("ze cli flag declaration missing %q", want)
			continue
		}
		if sshSpec.Description != cliSpec.Description {
			t.Errorf("flag %q description mismatch: ssh=%q, cli=%q", want, sshSpec.Description, cliSpec.Description)
		}
		if sshSpec.ValueHint != cliSpec.ValueHint {
			t.Errorf("flag %q value hint mismatch: ssh=%v, cli=%v", want, sshSpec.ValueHint, cliSpec.ValueHint)
		}
	}
	if _, hasC := got["-c"]; hasC {
		t.Error("ze ssh flag declaration must not include -c")
	}
	if _, hasFmt := got["--format"]; hasFmt {
		t.Error("ze ssh flag declaration must not include --format")
	}

	var code int
	stderr := captureOutput(t, true, func() {
		code = runSSH([]string{"--remote", "127.0.0.1:2222", "-c", "show version"})
	})
	if code != 1 {
		t.Fatalf("RunSSH(-c) exit = %d, want 1", code)
	}
	parsed, parseErr := opererr.FromRendered(strings.TrimPrefix(strings.TrimSpace(stderr), "error: "))
	if parseErr != nil {
		t.Fatalf("RunSSH(-c) stderr is not a 3-part opererr (%v): %q", parseErr, stderr)
	}
	if !strings.Contains(parsed.Fix(), "ze cli -c") {
		t.Fatalf("RunSSH(-c) fix = %q, want ze cli -c", parsed.Fix())
	}
}

// VALIDATES: ze ssh supports -h, --help, and help via sshUsage and refuses
// unexpected positional arguments with a 3-part opererr.
// PREVENTS: help flags exiting non-zero or positional targets being silently
// accepted or misreported without guiding --remote.
func TestZESSHHelpAndPositionalRefusal(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}, {"help"}, {"--remote", "127.0.0.1:2222", "--help"}} {
		var code int
		stderr := captureOutput(t, true, func() {
			code = runSSH(args)
		})
		if code != 0 {
			t.Fatalf("RunSSH(%v) exit = %d, want 0", args, code)
		}
		if !strings.Contains(stderr, "ze ssh") || !strings.Contains(stderr, "--remote") || !strings.Contains(stderr, "--ai-profile") {
			t.Fatalf("RunSSH(%v) help output missing expected usage text: %q", args, stderr)
		}
	}

	var code int
	stderr := captureOutput(t, true, func() {
		code = runSSH([]string{"unexpected-host"})
	})
	if code != 1 {
		t.Fatalf("RunSSH(positional) exit = %d, want 1", code)
	}
	parsed, parseErr := opererr.FromRendered(strings.TrimPrefix(strings.TrimSpace(stderr), "error: "))
	if parseErr != nil {
		t.Fatalf("RunSSH(positional) stderr is not a 3-part opererr (%v): %q", parseErr, stderr)
	}
	if !strings.Contains(parsed.Fix(), "ze ssh --remote") {
		t.Fatalf("RunSSH(positional) fix = %q, want ze ssh --remote", parsed.Fix())
	}
}

// VALIDATES: AC-1 -- ze ssh reaches the SSH server PTY shell in command mode
// through the registered root handler.
// PREVENTS: ze ssh failing to allocate a PTY or authenticate against a server.
func TestZESSHRunsInteractivePTY(t *testing.T) {
	const endpoint = "ZE_TEST_ZE_SSH_ENDPOINT"
	if address := os.Getenv(endpoint); address != "" {
		handler := registry.LookupRoot("ssh")
		if handler == nil {
			t.Fatal("root handler \"ssh\" is not registered")
		}
		if code := handler(nil, []string{"--remote", address, "--user", "operator"}); code != 0 {
			t.Fatalf("ze ssh exited %d", code)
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
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Error(err)
		}
		if err := <-done; !errors.Is(err, ssh.ErrServerClosed) {
			t.Errorf("SSH listener: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestZESSHRunsInteractivePTY$")
	child.Env = append(os.Environ(), endpoint+"="+listener.Addr().String(), "ze.ssh.password=terminal-proof", "ze.config.dir="+t.TempDir())
	var diagnostic bytes.Buffer
	child.Stdout, child.Stderr = &diagnostic, &diagnostic
	terminal, err := pty.StartWithSize(child, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close() //nolint:errcheck // The child session owns the result.
	if err := child.Wait(); err != nil {
		t.Fatalf("ze ssh terminal: %v: %s", err, diagnostic.String())
	}
	if got := logins.Load(); got != 1 {
		t.Errorf("password authentications = %d, want one", got)
	}
	if got := shells.Load(); got != 1 {
		t.Errorf("remote shells = %d, want one", got)
	}
}
