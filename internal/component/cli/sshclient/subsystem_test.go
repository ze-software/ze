// Design: docs/architecture/api/ipc_protocol.md -- ze-cli SSH subsystem client opener.

package sshclient

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"strings"
	"testing"

	charmssh "charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/version"
)

// VALIDATES: OpenCLISubsystem fails closed with ErrCLISubsystemUnsupported
// wrapped in a 3-part opererr naming ze ssh when the server lacks "ze-cli".
// PREVENTS: silent fallback or opaque SSH channel failure when connecting to an
// older router that only supports server PTY shells.
func TestOpenCLISubsystemUnsupportedReturnsFix(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := gossh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}

	server := &charmssh.Server{
		HostSigners: []charmssh.Signer{signer},
		PasswordHandler: func(ctx charmssh.Context, password string) bool {
			return ctx.User() == "operator" && password == "sub-pass"
		},
	}
	var listenCfg net.ListenConfig
	listener, err := listenCfg.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
		if serveErr := <-done; !errors.Is(serveErr, charmssh.ErrServerClosed) {
			t.Errorf("SSH listener: %v", serveErr)
		}
	})

	host, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	creds := Credentials{Host: host, Port: port, Username: "operator", Auth: "sub-pass"}
	ch, client, err := OpenCLISubsystem(t.Context(), creds)
	if err == nil {
		_ = ch.Close()
		_ = client.Close()
		t.Fatal("OpenCLISubsystem unexpectedly succeeded on server without ze-cli")
	}
	if ch != nil || client != nil {
		t.Fatalf("OpenCLISubsystem returned non-nil resources on failure: ch=%v client=%v", ch, client)
	}
	if !errors.Is(err, ErrCLISubsystemUnsupported) {
		t.Fatalf("error = %v, want wrapping ErrCLISubsystemUnsupported", err)
	}
	var opErr *opererr.Error
	if !errors.As(err, &opErr) {
		t.Fatalf("error %T is not *opererr.Error", err)
	}
	if !strings.Contains(opErr.Why(), version.Release()) {
		t.Fatalf("opererr why = %q, want version %q", opErr.Why(), version.Release())
	}
	if !strings.Contains(opErr.Why(), "show version") {
		t.Fatalf("opererr why = %q, want %q", opErr.Why(), "show version")
	}
	if !strings.Contains(opErr.Fix(), "ze ssh") {
		t.Fatalf("opererr fix = %q, want ze ssh", opErr.Fix())
	}
}
