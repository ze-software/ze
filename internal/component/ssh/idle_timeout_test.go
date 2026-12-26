// Design: docs/architecture/api/architecture.md -- monitor streaming over SSH
// Related: ssh.go -- Start applies the configured connection timeout

package ssh

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/env"
)

const (
	sshIdleTimeoutSeconds = 2
	sshIdleTimeoutPeriod  = sshIdleTimeoutSeconds * time.Second
	sshIdleTimeoutCommand = "monitor ssh-idle-timeout-test"
	sshIdleTimeoutEvents  = 12
)

type sshIdleTimeoutEvent struct {
	Sequence int `json:"sequence"`
}

// TestSSHIdleTimeoutKeepsAnActiveSession reads ordered monitor events through a
// real authenticated exec channel for longer than the configured idle timeout.
// Every event is useful output on the same session, rather than a transport-only
// keepalive. The final event and clean exit prove that output survived the bound.
// VALIDATES: spec-web-cli-config-one-off-defects AC-24.
// PREVENTS: treating idle-timeout as an absolute connection lifetime.
func TestSSHIdleTimeoutKeepsAnActiveSession(t *testing.T) {
	srv := newSSHIdleTimeoutServer(t, true)
	session, output := openSSHIdleTimeoutSession(t, srv)
	decoder := json.NewDecoder(output)
	var ready sshIdleTimeoutEvent
	require.NoError(t, decoder.Decode(&ready), "the monitor must be ready before measuring its lifetime")
	require.Equal(t, 0, ready.Sequence)
	started := time.Now()

	for sequence := 1; sequence <= sshIdleTimeoutEvents; sequence++ {
		var event sshIdleTimeoutEvent
		require.NoError(t, decoder.Decode(&event), "active monitor ended before event %d", sequence)
		require.Equal(t, sequence, event.Sequence, "every ordered event must reach the same session")
	}
	require.Greater(t, time.Since(started), sshIdleTimeoutPeriod,
		"the final event must arrive after the configured idle duration")
	require.NoError(t, session.Wait(), "the active monitor must finish normally")
}

// TestSSHIdleTimeoutClosesAnIdleSession receives the same readiness event, then
// leaves the connection silent. EOF must come from the server; the client's
// deadline only bounds a failure if idle-timeout stops being enforced.
// VALIDATES: spec-web-cli-config-one-off-defects AC-24, the idle control.
// PREVENTS: preserving active sessions by disabling the timeout altogether.
func TestSSHIdleTimeoutClosesAnIdleSession(t *testing.T) {
	srv := newSSHIdleTimeoutServer(t, false)
	_, output := openSSHIdleTimeoutSession(t, srv)
	decoder := json.NewDecoder(output)
	var ready sshIdleTimeoutEvent
	require.NoError(t, decoder.Decode(&ready), "an unreachable monitor cannot prove idle expiry")
	require.Equal(t, 0, ready.Sequence)
	var unexpected sshIdleTimeoutEvent
	require.ErrorIs(t, decoder.Decode(&unexpected), io.EOF,
		"the server must close the idle connection before the client deadline")
}

func setIdleTimeoutTestEnv(t *testing.T, key, value string) {
	t.Helper()
	// Register cache cleanup before t.Setenv so cleanup runs after env restoration.
	t.Cleanup(env.ResetCache)
	t.Setenv(IdleTimeoutEnvKey, "")
	require.NoError(t, os.Unsetenv(IdleTimeoutEnvKey))
	t.Setenv("ZE_SSH_IDLE_TIMEOUT", "")
	require.NoError(t, os.Unsetenv("ZE_SSH_IDLE_TIMEOUT"))
	if key != "" {
		t.Setenv(key, value)
	}
	env.ResetCache()
}

// TestSSHIdleTimeoutEnvOverridesConfig verifies that ZE_SSH_IDLE_TIMEOUT
// overrides a longer configured IdleTimeout on a real SSH server and closes an
// idle session once the env timeout expires.
// VALIDATES: ze.ssh.idle-timeout overrides environment/ssh/idle-timeout end-to-end.
// PREVENTS: reading the env var only in unit helpers without wiring Server.Start.
func TestSSHIdleTimeoutEnvOverridesConfig(t *testing.T) {
	setIdleTimeoutTestEnv(t, "ZE_SSH_IDLE_TIMEOUT", "2")

	srv := newSSHIdleTimeoutServerWithHandler(t, defaultIdleTimeout, func(ctx context.Context, output io.Writer, _ StreamRequest) error {
		if err := json.NewEncoder(output).Encode(sshIdleTimeoutEvent{Sequence: 0}); err != nil {
			return err
		}
		<-ctx.Done()
		return nil
	})
	require.Equal(t, sshIdleTimeoutPeriod, srv.IdleTimeout())

	_, output := openSSHIdleTimeoutSession(t, srv)
	decoder := json.NewDecoder(output)
	var ready sshIdleTimeoutEvent
	require.NoError(t, decoder.Decode(&ready), "an unreachable monitor cannot prove idle expiry")
	require.Equal(t, 0, ready.Sequence)
	var unexpected sshIdleTimeoutEvent
	require.ErrorIs(t, decoder.Decode(&unexpected), io.EOF,
		"ZE_SSH_IDLE_TIMEOUT=2 must close the idle connection despite IdleTimeout=600 in config")
}

// TestSSHIdleTimeoutEnvZeroDisablesTimeout verifies that ZE_SSH_IDLE_TIMEOUT=0
// disables the idle timeout on a real SSH server even when config sets a 1s
// timeout: a silent session stays connected past 2s and still delivers a later
// event cleanly.
// VALIDATES: ze.ssh.idle-timeout=0 disables wish.WithIdleTimeout end-to-end.
// PREVENTS: treating an explicit 0 from the env var as unset and falling back to 600s or config.
func TestSSHIdleTimeoutEnvZeroDisablesTimeout(t *testing.T) {
	setIdleTimeoutTestEnv(t, "ZE_SSH_IDLE_TIMEOUT", "0")

	release := make(chan struct{})
	srv := newSSHIdleTimeoutServerWithHandler(t, 1, func(ctx context.Context, output io.Writer, _ StreamRequest) error {
		encoder := json.NewEncoder(output)
		if err := encoder.Encode(sshIdleTimeoutEvent{Sequence: 0}); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-release:
			return encoder.Encode(sshIdleTimeoutEvent{Sequence: 1})
		}
	})
	require.Equal(t, time.Duration(0), srv.IdleTimeout())

	session, output := openSSHIdleTimeoutSession(t, srv)
	decoder := json.NewDecoder(output)
	var ready sshIdleTimeoutEvent
	require.NoError(t, decoder.Decode(&ready))
	require.Equal(t, 0, ready.Sequence)

	// Stay completely silent past twice the 1s configured timeout.
	time.Sleep(2200 * time.Millisecond)
	close(release)

	var after sshIdleTimeoutEvent
	require.NoError(t, decoder.Decode(&after), "session must remain open when ZE_SSH_IDLE_TIMEOUT=0")
	require.Equal(t, 1, after.Sequence)
	require.NoError(t, session.Wait())
}

// TestResolveIdleTimeout proves the precedence and validation of
// ze.ssh.idle-timeout through NewServer: env var over configured value over
// default 600s, explicit 0 disables, and negative, overflowing, or unparsable
// values fall back and record doctor-env-invalid-value findings.
// VALIDATES: ze.ssh.idle-timeout > environment/ssh/idle-timeout > 600s, plus 0=disabled and invalid recording.
// PREVENTS: silent misconfiguration, uint32 overflow, or losing the 0-disables override.
func TestResolveIdleTimeout(t *testing.T) {
	tests := []struct {
		name        string
		envKey      string
		envValue    string
		configured  uint32
		want        time.Duration
		wantInvalid env.InvalidKind
		wantUsed    string
	}{
		{name: "default when unset", configured: 0, want: defaultIdleTimeout * time.Second},
		{name: "configured when env unset", configured: 90, want: 90 * time.Second},
		{name: "env overrides default", envKey: IdleTimeoutEnvKey, envValue: "3600", configured: 0, want: 3600 * time.Second},
		{name: "env overrides config", envKey: IdleTimeoutEnvKey, envValue: "120", configured: 90, want: 120 * time.Second},
		{name: "shell spelling overrides config", envKey: "ZE_SSH_IDLE_TIMEOUT", envValue: "45", configured: 90, want: 45 * time.Second},
		{name: "zero disables configured timeout", envKey: IdleTimeoutEnvKey, envValue: "0", configured: 90, want: 0},
		{name: "zero disables default timeout", envKey: IdleTimeoutEnvKey, envValue: "0", configured: 0, want: 0},
		{name: "max uint32 accepted", envKey: IdleTimeoutEnvKey, envValue: "4294967295", configured: 90, want: time.Duration(math.MaxUint32) * time.Second},
		{name: "negative falls back to config", envKey: IdleTimeoutEnvKey, envValue: "-5", configured: 90, want: 90 * time.Second, wantInvalid: env.InvalidOutOfRange, wantUsed: "90"},
		{name: "overflow falls back to default", envKey: IdleTimeoutEnvKey, envValue: "4294967296", configured: 0, want: defaultIdleTimeout * time.Second, wantInvalid: env.InvalidOutOfRange, wantUsed: "600"},
		{name: "unparsable falls back to config", envKey: IdleTimeoutEnvKey, envValue: "ten", configured: 90, want: 90 * time.Second, wantInvalid: env.InvalidUnparsable, wantUsed: "90"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setIdleTimeoutTestEnv(t, tt.envKey, tt.envValue)

			srv, err := NewServer(Config{
				Listen:        "127.0.0.1:0",
				HostKeyPath:   t.TempDir() + "/test_host_key",
				Authenticator: passwordProfilesAuthenticator{},
				IdleTimeout:   tt.configured,
			})
			require.NoError(t, err)
			require.Equal(t, tt.want, srv.IdleTimeout())

			invalid := env.InvalidValues()
			if tt.wantInvalid == env.InvalidKindUnspecified {
				for _, record := range invalid {
					require.NotEqual(t, IdleTimeoutEnvKey, record.Key, "valid or unset env must not record an invalid value")
				}
				return
			}
			var found *env.InvalidValue
			for i := range invalid {
				if invalid[i].Key == IdleTimeoutEnvKey {
					found = &invalid[i]
					break
				}
			}
			require.NotNil(t, found, "expected %s in env.InvalidValues()", IdleTimeoutEnvKey)
			require.Equal(t, tt.wantInvalid, found.Kind)
			require.Equal(t, tt.wantUsed, found.Used)
		})
	}
}

// newSSHIdleTimeoutServer uses the production streaming exec path. Its stream
// runs on the server-owned session goroutine: context cancellation stops it,
// and Server.Stop joins it before the test releases the server.
func newSSHIdleTimeoutServer(t *testing.T, active bool) *Server {
	t.Helper()
	setIdleTimeoutTestEnv(t, "", "")
	plugindispatch.RegisterStreamingHandler(sshIdleTimeoutCommand, plugindispatch.OneShotSample,
		func(context.Context, plugindispatch.Runtime, io.Writer, string, command.ValidatedArgs) error {
			return nil
		})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(sshIdleTimeoutCommand) })
	srv, err := NewServer(Config{
		Listen:        "127.0.0.1:0",
		HostKeyPath:   t.TempDir() + "/test_host_key",
		Authenticator: passwordProfilesAuthenticator{},
		IdleTimeout:   sshIdleTimeoutSeconds,
	})
	require.NoError(t, err)
	srv.SetStreamingExecutorFactory(func(_, _ string, _ plugin.Authorizer) StreamingExecutor {
		return func(ctx context.Context, output io.Writer, _ StreamRequest) error {
			encoder := json.NewEncoder(output)
			if err := encoder.Encode(sshIdleTimeoutEvent{Sequence: 0}); err != nil {
				return err
			}
			if !active {
				<-ctx.Done()
				return nil
			}
			// The eight-to-one margin keeps normal scheduling jitter below the
			// idle deadline. Twelve ticks carry this session beyond that deadline.
			ticker := time.NewTicker(sshIdleTimeoutPeriod / 8)
			defer ticker.Stop()
			for sequence := 1; sequence <= sshIdleTimeoutEvents; sequence++ {
				select {
				case <-ctx.Done():
					return nil
				case <-ticker.C:
					if err := encoder.Encode(sshIdleTimeoutEvent{Sequence: sequence}); err != nil {
						return err
					}
				}
			}
			return nil
		}
	})
	require.NoError(t, srv.Start(t.Context(), nil, nil))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		require.NoError(t, srv.Stop(ctx))
	})
	return srv
}

func newSSHIdleTimeoutServerWithHandler(t *testing.T, configuredTimeout uint32, execFn StreamingExecutor) *Server {
	t.Helper()
	plugindispatch.RegisterStreamingHandler(sshIdleTimeoutCommand, plugindispatch.OneShotSample,
		func(context.Context, plugindispatch.Runtime, io.Writer, string, command.ValidatedArgs) error {
			return nil
		})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(sshIdleTimeoutCommand) })
	srv, err := NewServer(Config{
		Listen:        "127.0.0.1:0",
		HostKeyPath:   t.TempDir() + "/test_host_key",
		Authenticator: passwordProfilesAuthenticator{},
		IdleTimeout:   configuredTimeout,
	})
	require.NoError(t, err)
	srv.SetStreamingExecutorFactory(func(_, _ string, _ plugin.Authorizer) StreamingExecutor {
		return execFn
	})
	require.NoError(t, srv.Start(t.Context(), nil, nil))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		require.NoError(t, srv.Stop(ctx))
	})
	return srv
}

// openSSHIdleTimeoutSession bounds every client operation with one connection
// deadline. Closing and waiting for the client joins its transport goroutines
// before Server.Stop runs; an already-expired connection can return EOF on close.
func openSSHIdleTimeoutSession(t *testing.T, srv *Server) (*gossh.Session, io.Reader) {
	t.Helper()
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(t.Context(), "tcp", srv.Address())
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() }) //nolint:errcheck // the client may already have closed this connection
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*sshIdleTimeoutPeriod)))
	transport, channels, requests, err := gossh.NewClientConn(conn, srv.Address(), &gossh.ClientConfig{
		User:            "operator",
		Auth:            []gossh.AuthMethod{gossh.Password("read-pass")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // test server key is generated per run
	})
	require.NoError(t, err)
	client := gossh.NewClient(transport, channels, requests)
	t.Cleanup(func() {
		client.Close() //nolint:errcheck // expected when the idle timeout has already closed the connection
		client.Wait()  //nolint:errcheck // EOF is the expected transport result after closing it
	})
	session, err := client.NewSession()
	require.NoError(t, err)
	output, err := session.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, session.Start(sshIdleTimeoutCommand+" | raw"))
	return session, output
}
