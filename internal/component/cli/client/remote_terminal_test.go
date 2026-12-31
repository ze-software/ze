// Design: docs/architecture/cli/README.md -- local-render ze cli vs ze ssh server PTY.

package client

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/ssh"
	"github.com/creack/pty"
	gossh "golang.org/x/crypto/ssh"

	unicli "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
)

type testCLISubsystemBackend struct {
	helloCalls atomic.Int32
	execFn     func(context.Context, protocol.CmdExecRequest) (protocol.CmdExecResponse, error)
}

func (b *testCLISubsystemBackend) Hello(_ context.Context, req protocol.HelloRequest) (protocol.HelloResponse, error) {
	b.helloCalls.Add(1)
	bundle := protocol.SchemaGetResponse{}
	hash, _ := unicli.ComputeSchemaBundleHash(bundle)
	return protocol.HelloResponse{
		ProtocolVersion: protocol.ProtocolVersion,
		User:            "operator",
		SchemaHash:      hash,
		SchemaMatch:     req.SchemaHash == hash,
		LoginMode:       sshclient.CLIModeCommand,
		SessionID:       "operator@ssh#1",
	}, nil
}

func (b *testCLISubsystemBackend) SchemaGet(context.Context, protocol.SchemaGetRequest) (protocol.SchemaGetResponse, error) {
	bundle := protocol.SchemaGetResponse{}
	hash, _ := unicli.ComputeSchemaBundleHash(bundle)
	bundle.SchemaHash = hash
	return bundle, nil
}

func (b *testCLISubsystemBackend) ExecCommand(ctx context.Context, req protocol.CmdExecRequest) (protocol.CmdExecResponse, error) {
	if b.execFn != nil {
		return b.execFn(ctx, req)
	}
	return protocol.CmdExecResponse{Status: "ok"}, nil
}

func (b *testCLISubsystemBackend) Complete(context.Context, protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
	return protocol.CmdCompleteResponse{}, nil
}

func (b *testCLISubsystemBackend) History(context.Context, protocol.CmdHistoryRequest) (protocol.CmdHistoryResponse, error) {
	return protocol.CmdHistoryResponse{}, nil
}

func (b *testCLISubsystemBackend) Editor() protocol.EditorController { return nil }
func (b *testCLISubsystemBackend) Streams() protocol.StreamOpener    { return nil }

func driveLocalPTYUntilPromptAndExit(t *testing.T, terminal *os.File) <-chan string {
	t.Helper()
	outputCh := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		var sentExit bool
		tmp := make([]byte, 4096)
		for {
			n, err := terminal.Read(tmp)
			if n > 0 {
				buf.Write(tmp[:n])
				if !sentExit && bytes.Contains(buf.Bytes(), []byte("ze>")) {
					sentExit = true
					_, _ = terminal.WriteString("exit\r")
				}
			}
			if err != nil {
				// PTY closes with EIO on child exit; keep captured bytes.
				outputCh <- buf.String()
				return
			}
		}
	}()
	return outputCh
}

// VALIDATES: AC-1 -- cross-platform proof that interactive ze cli --remote
// authenticates once, opens "ze-cli" (zero shell PTYs), and runs cli.Model locally.
// PREVENTS: double authentication or unexpected server shell PTY fallback.
func TestLocalRenderInteractiveAuthenticatesOnce(t *testing.T) {
	const endpoint = "ZE_TEST_LOCAL_RENDER_ENDPOINT"
	if address := os.Getenv(endpoint); address != "" {
		if code := Run([]string{"--remote", address, "--user", "operator"}); code != 0 {
			t.Fatalf("ze cli exited %d", code)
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
	var listenCfg net.ListenConfig
	listener, err := listenCfg.Listen(t.Context(), "tcp4", "127.0.0.1:0")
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
		wg.Wait()
	})

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLocalRenderInteractiveAuthenticatesOnce$")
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
		t.Fatalf("ze cli local-render terminal: %v: %s", err, diagnostic.String())
	}
	ptyOut := <-ptyOutCh
	if !strings.Contains(ptyOut, "ze>") {
		t.Errorf("local PTY output did not render operational prompt: %q", ptyOut)
	}
	if got := logins.Load(); got != 1 {
		t.Errorf("password authentications = %d, want 1", got)
	}
	if got := subsystems.Load(); got != 1 {
		t.Errorf("ze-cli subsystems = %d, want 1", got)
	}
	if got := backend.helloCalls.Load(); got != 1 {
		t.Errorf("hello calls = %d, want 1", got)
	}
	if got := shells.Load(); got != 0 {
		t.Errorf("remote shell PTYs = %d, want 0", got)
	}
}

// VALIDATES: AC-5 -- interactive ze cli against a legacy router lacking the
// ze-cli subsystem fails closed before starting Bubble Tea, printing a 3-part
// opererr naming ze ssh and opening zero shell PTYs.
// PREVENTS: silent fallback to server-rendered SSH PTY on unsupported servers.
func TestRemoteInteractiveLegacyRouterFailsClosed(t *testing.T) {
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
			shells.Add(1)
			t.Errorf("legacy router opened unexpected fallback shell PTY")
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
		if serveErr := <-done; !errors.Is(serveErr, ssh.ErrServerClosed) {
			t.Errorf("SSH listener: %v", serveErr)
		}
	})

	t.Setenv("ze.ssh.password", "terminal-proof")
	t.Setenv("ze.config.dir", t.TempDir())
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	var code int
	stderr := captureOutput(t, true, func() {
		code = Run([]string{"--remote", listener.Addr().String(), "--user", "operator"})
	})
	if code != 1 {
		t.Fatalf("ze cli against legacy router exited %d, want 1 (stderr=%q)", code, stderr)
	}
	parsed, parseErr := opererr.FromRendered(strings.TrimPrefix(strings.TrimSpace(stderr), "error: "))
	if parseErr != nil {
		t.Fatalf("stderr is not a 3-part opererr (%v): %q", parseErr, stderr)
	}
	if !strings.Contains(parsed.Fix(), "ze ssh") {
		t.Fatalf("opererr fix = %q, want ze ssh", parsed.Fix())
	}
	if got := logins.Load(); got != 1 {
		t.Errorf("password authentications = %d, want 1", got)
	}
	if got := shells.Load(); got != 0 {
		t.Errorf("shell PTYs = %d, want 0", got)
	}
}

// VALIDATES: ze ssh --remote continues to authenticate once and open a server
// PTY shell in command mode.
// PREVENTS: breaking ze ssh when switching ze cli onto ze-cli local render.
func TestZESSHInteractiveAuthenticatesOnce(t *testing.T) {
	const endpoint = "ZE_TEST_ZE_SSH_SINGLE_AUTH_ENDPOINT"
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
				t.Errorf("unexpected SSH exec %q before shell PTY", cmd)
				return
			}
			if _, _, ok := s.Pty(); !ok {
				t.Error("ze ssh shell received no PTY")
			}
			if !slices.Contains(s.Environ(), sshclient.EnvCLIMode+"="+sshclient.CLIModeCommand) {
				t.Errorf("shell env %v did not request command mode", s.Environ())
			}
			shells.Add(1)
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
		if serveErr := <-done; !errors.Is(serveErr, ssh.ErrServerClosed) {
			t.Errorf("SSH listener: %v", serveErr)
		}
	})

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestZESSHInteractiveAuthenticatesOnce$")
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
		t.Errorf("password authentications = %d, want 1", got)
	}
	if got := shells.Load(); got != 1 {
		t.Errorf("remote shell PTYs = %d, want 1", got)
	}
}

// VALIDATES: Phase 4a interactive PTY hand-off over a shared *gossh.Client:
// typing "container shell app" receives CmdExecResponse.InteractiveCommand,
// cli.Model yields via tea.Exec, ExecInteractiveCommandOnClient opens a
// secondary "exec" PTY channel on the single SSH connection (logins==1,
// execShells==1), resumes local cli.Model on completion, and exits cleanly.
// PREVENTS: Double SSH login on interactive container shells or wedged PTY
// restoration after tea.Exec.
func TestRemoteInteractiveContainerExecSharesClient(t *testing.T) {
	const endpoint = "ZE_TEST_REMOTE_CONTAINER_EXEC_ENDPOINT"
	if address := os.Getenv(endpoint); address != "" {
		if code := Run([]string{"--remote", address, "--user", "operator"}); code != 0 {
			t.Fatalf("ze cli exited %d", code)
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

	var logins, subsystems, execShells, execCmdCalls atomic.Int32
	backend := &testCLISubsystemBackend{
		execFn: func(_ context.Context, req protocol.CmdExecRequest) (protocol.CmdExecResponse, error) {
			execCmdCalls.Add(1)
			if strings.TrimSpace(req.Line) == "container shell app" {
				return protocol.CmdExecResponse{
					Status: "ok",
					InteractiveCommand: &protocol.InteractiveCommandInfo{
						CommandLine: "container shell app",
					},
				}, nil
			}
			return protocol.CmdExecResponse{Status: "ok"}, nil
		},
	}

	var wg sync.WaitGroup
	server := &ssh.Server{
		HostSigners: []ssh.Signer{signer},
		PasswordHandler: func(ctx ssh.Context, password string) bool {
			logins.Add(1)
			return ctx.User() == "operator" && password == "terminal-proof"
		},
		Handler: func(s ssh.Session) {
			if s.RawCommand() != "container shell app" {
				t.Errorf("unexpected SSH exec command %q, want %q", s.RawCommand(), "container shell app")
				_ = s.Exit(1)
				return
			}
			if _, _, ok := s.Pty(); !ok {
				t.Error("container shell exec channel requested no PTY")
			}
			execShells.Add(1)
			_, _ = io.WriteString(s, "container-shell-ready\r\n")

			// Consume input until the client sends exit\r or \n.
			var lineBuf bytes.Buffer
			buf := make([]byte, 256)
			for {
				n, readErr := s.Read(buf)
				if n > 0 {
					lineBuf.Write(buf[:n])
					if bytes.Contains(lineBuf.Bytes(), []byte("exit")) {
						_, _ = io.WriteString(s, "container-shell-done\r\n")
						break
					}
				}
				if readErr != nil {
					break
				}
			}
			_ = s.Exit(0)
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
				if runErr := sess.Run(s.Context()); runErr != nil && !errors.Is(runErr, io.EOF) {
					t.Errorf("ServerSession.Run: %v", runErr)
				}
			},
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
		if serveErr := <-done; !errors.Is(serveErr, ssh.ErrServerClosed) {
			t.Errorf("SSH listener: %v", serveErr)
		}
		wg.Wait()
	})

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRemoteInteractiveContainerExecSharesClient$")
	child.Env = append(
		os.Environ(),
		endpoint+"="+listener.Addr().String(),
		"ze.ssh.password=terminal-proof",
		"ze.config.dir="+t.TempDir(),
		"XDG_CACHE_HOME="+t.TempDir(),
	)
	var diagnostic bytes.Buffer
	child.Stdout, child.Stderr = &diagnostic, &diagnostic
	terminal, err := pty.StartWithSize(child, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close() //nolint:errcheck // The child session owns the result.

	ptyOutCh := driveContainerExecPTY(t, terminal)

	if err := child.Wait(); err != nil {
		_ = terminal.Close()
		t.Fatalf("remote terminal: %v: %s (pty=%q)", err, diagnostic.String(), <-ptyOutCh)
	}
	ptyOut := <-ptyOutCh

	if !bytes.Contains([]byte(ptyOut), []byte("container-shell-ready")) {
		t.Errorf("PTY output missing container shell marker: %q", ptyOut)
	}
	if !bytes.Contains([]byte(ptyOut), []byte("session exited with status 0")) {
		t.Errorf("PTY output missing local model restoration status: %q", ptyOut)
	}
	if got := logins.Load(); got != 1 {
		t.Errorf("password authentications = %d, want 1", got)
	}
	if got := subsystems.Load(); got != 1 {
		t.Errorf("ze-cli subsystems = %d, want 1", got)
	}
	if got := execCmdCalls.Load(); got != 1 {
		t.Errorf("cmd.exec RPC calls = %d, want 1", got)
	}
	if got := execShells.Load(); got != 1 {
		t.Errorf("secondary exec PTY channels = %d, want 1", got)
	}
}

func driveContainerExecPTY(t *testing.T, terminal *os.File) <-chan string {
	t.Helper()
	outputCh := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		phase := 0
		shellDoneOffset := 0
		tmp := make([]byte, 4096)
		for {
			n, err := terminal.Read(tmp)
			if n > 0 {
				buf.Write(tmp[:n])
				data := buf.Bytes()
				switch phase {
				case 0:
					if bytes.Contains(data, []byte("ze>")) {
						phase = 1
						_, _ = terminal.WriteString("container shell app\r")
					}
				case 1:
					if bytes.Contains(data, []byte("container-shell-ready")) {
						phase = 2
						shellDoneOffset = len(data)
						_, _ = terminal.WriteString("exit\r")
					}
				case 2:
					tail := data[shellDoneOffset:]
					if bytes.Contains(tail, []byte("container-shell-done")) &&
						bytes.Contains(tail, []byte("session exited with status 0")) {
						phase = 3
						_, _ = terminal.WriteString("exit\r")
					}
				}
			}
			if err != nil {
				outputCh <- buf.String()
				return
			}
		}
	}()
	return outputCh
}
