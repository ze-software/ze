// Design: docs/architecture/ssh/README.md -- long-lived SSH session subsystems.

package ssh

import (
	"bufio"
	"context"
	"io"
	"net/netip"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/plugin"
)

// VALIDATES: RegisterSessionSubsystem enforces pre-start, non-empty, non-nil,
// and cross-map uniqueness rules, passes full SessionSubsystemContext
// metadata to the handler, and drains active session subsystems on Server.Stop.
// PREVENTS: post-start or duplicate subsystem registration, missing
// CommitOrigin metadata, or Stop closing storage before session cleanup ends.
func TestRegisterSessionSubsystemLifecycle(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("sub-pass"), bcrypt.MinCost)
	require.NoError(t, err)

	dir := t.TempDir()
	srv, err := NewServer(Config{
		Listen:      "127.0.0.1:0",
		HostKeyPath: filepath.Join(dir, "host_key"),
		Users: []authz.UserConfig{
			{Name: "operator", Hash: string(hash)},
		},
	})
	require.NoError(t, err)

	noopSession := func(SessionSubsystemContext) error { return nil }
	noopRPC := func(context.Context, io.ReadWriteCloser, plugin.CallerIdentity) error { return nil }

	require.Error(t, srv.RegisterSessionSubsystem("", noopSession))
	require.Error(t, srv.RegisterSessionSubsystem("bad-nil", nil))
	require.NoError(t, srv.RegisterSubsystem("rpc-only", noopRPC))
	require.Error(t, srv.RegisterSessionSubsystem("rpc-only", noopSession))

	var (
		mu       sync.Mutex
		gotCtx   SessionSubsystemContext
		entered  = make(chan struct{})
		release  = make(chan struct{})
		finished = make(chan struct{})
	)
	require.NoError(t, srv.RegisterSessionSubsystem("ze-cli-test", func(sctx SessionSubsystemContext) error {
		mu.Lock()
		gotCtx = sctx
		mu.Unlock()
		close(entered)
		if _, writeErr := io.WriteString(sctx.Channel, "ready\n"); writeErr != nil {
			return writeErr
		}
		<-sctx.Context.Done()
		<-release
		close(finished)
		return nil
	}))
	require.Error(t, srv.RegisterSessionSubsystem("ze-cli-test", noopSession))
	require.Error(t, srv.RegisterSubsystem("ze-cli-test", noopRPC))

	require.NoError(t, srv.Start(t.Context(), nil, nil))
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Stop(stopCtx)
	})
	require.Error(t, srv.RegisterSessionSubsystem("after-start", noopSession))

	client, err := gossh.Dial("tcp", srv.Address(), &gossh.ClientConfig{
		User:            "operator",
		Auth:            []gossh.AuthMethod{gossh.Password("sub-pass")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // ephemeral test server host key
		Timeout:         5 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })

	channel, requests, err := client.OpenChannel("session", nil)
	require.NoError(t, err)
	reqDone := make(chan struct{})
	go func() {
		defer close(reqDone)
		gossh.DiscardRequests(requests)
	}()
	t.Cleanup(func() {
		_ = channel.Close()
		<-reqDone
	})

	accepted, err := channel.SendRequest("subsystem", true, gossh.Marshal(struct{ Name string }{"ze-cli-test"}))
	require.NoError(t, err)
	require.True(t, accepted)

	<-entered
	buf := make([]byte, len("ready\n"))
	_, err = io.ReadFull(channel, buf)
	require.NoError(t, err)
	require.Equal(t, "ready\n", string(buf))

	mu.Lock()
	captured := gotCtx
	mu.Unlock()
	require.Equal(t, "operator", captured.User)
	require.NotEmpty(t, captured.RemoteAddr)
	require.True(t, captured.LocalAddr.IsValid())
	require.Equal(t, netip.MustParseAddr("127.0.0.1"), captured.LocalAddr)
	require.True(t, captured.SupportsConfirm)
	require.Same(t, srv, captured.Server)
	require.NotNil(t, captured.Context)

	stopDone := make(chan error, 1)
	go func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		stopDone <- srv.Stop(stopCtx)
	}()

	select {
	case err := <-stopDone:
		t.Fatalf("Server.Stop returned early (%v) before session subsystem finished", err)
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	<-finished
	require.NoError(t, <-stopDone)
}

func newSubsystemTestServer(t *testing.T) *Server {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("sub-pass"), bcrypt.MinCost)
	require.NoError(t, err)

	srv, err := NewServer(Config{
		Listen:      "127.0.0.1:0",
		HostKeyPath: filepath.Join(t.TempDir(), "host_key"),
		Users: []authz.UserConfig{
			{Name: "operator", Hash: string(hash)},
		},
	})
	require.NoError(t, err)
	return srv
}

func dialSubsystemTestClient(t *testing.T, addr string) *gossh.Client {
	t.Helper()
	client, err := gossh.Dial("tcp", addr, &gossh.ClientConfig{
		User:            "operator",
		Auth:            []gossh.AuthMethod{gossh.Password("sub-pass")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // ephemeral test server host key
		Timeout:         5 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func openTestSubsystemChannel(t *testing.T, client *gossh.Client, name string) (gossh.Channel, <-chan *gossh.Request) {
	t.Helper()
	channel, requests, err := client.OpenChannel("session", nil)
	require.NoError(t, err)
	accepted, err := channel.SendRequest("subsystem", true, gossh.Marshal(struct{ Name string }{name}))
	require.NoError(t, err)
	require.True(t, accepted)
	return channel, requests
}

// VALIDATES: Assumption A-2 -- RegisterSubsystem enforces subsystemTimeout
// while RegisterSessionSubsystem stays open and interactive well past multiple
// subsystemTimeout windows.
// PREVENTS: long-lived ze-cli sessions inheriting the 45-second upload timeout
// or silently dropping idle interactive sessions.
func TestSessionSubsystemSurvivesPastSubsystemTimeout(t *testing.T) {
	srv := newSubsystemTestServer(t)
	srv.subsystemTimeout = 50 * time.Millisecond

	rpcTimedOut := make(chan error, 4)
	require.NoError(t, srv.RegisterSubsystem("short-rpc", func(ctx context.Context, _ io.ReadWriteCloser, _ plugin.CallerIdentity) error {
		<-ctx.Done()
		rpcTimedOut <- ctx.Err()
		return ctx.Err()
	}))

	require.NoError(t, srv.RegisterSessionSubsystem("long-session", func(sctx SessionSubsystemContext) error {
		if _, err := io.WriteString(sctx.Channel, "ready\n"); err != nil {
			return err
		}
		scanner := bufio.NewScanner(sctx.Channel)
		for scanner.Scan() {
			if scanner.Text() == "ping" {
				if _, err := io.WriteString(sctx.Channel, "pong\n"); err != nil {
					return err
				}
			}
		}
		if sctx.Context.Err() == nil {
			return scanner.Err()
		}
		return nil
	}))

	require.NoError(t, srv.Start(t.Context(), nil, nil))
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Stop(stopCtx)
	})

	longClient := dialSubsystemTestClient(t, srv.Address())
	longCh, longReqs := openTestSubsystemChannel(t, longClient, "long-session")
	longReqDone := make(chan struct{})
	go func() {
		defer close(longReqDone)
		gossh.DiscardRequests(longReqs)
	}()
	t.Cleanup(func() {
		_ = longCh.Close()
		<-longReqDone
	})

	readyBuf := make([]byte, len("ready\n"))
	_, err := io.ReadFull(longCh, readyBuf)
	require.NoError(t, err)
	require.Equal(t, "ready\n", string(readyBuf))

	// Run two consecutive RegisterSubsystem calls that each expire at
	// subsystemTimeout, proving >= 2x subsystemTimeout elapsed cleanly.
	for attempt := range 2 {
		rpcClient := dialSubsystemTestClient(t, srv.Address())
		rpcCh, rpcReqs := openTestSubsystemChannel(t, rpcClient, "short-rpc")
		rpcReqDone := make(chan struct{})
		go func() {
			defer close(rpcReqDone)
			gossh.DiscardRequests(rpcReqs)
		}()
		select {
		case gotErr := <-rpcTimedOut:
			require.ErrorIs(t, gotErr, context.DeadlineExceeded, "attempt %d should time out", attempt)
		case <-time.After(2 * time.Second):
			t.Fatalf("RegisterSubsystem attempt %d did not time out within 2s", attempt)
		}
		_ = rpcCh.Close()
		<-rpcReqDone
		_ = rpcClient.Close()
	}

	_, err = io.WriteString(longCh, "ping\n")
	require.NoError(t, err)
	pongBuf := make([]byte, len("pong\n"))
	_, err = io.ReadFull(longCh, pongBuf)
	require.NoError(t, err)
	require.Equal(t, "pong\n", string(pongBuf))
}

// VALIDATES: AC-2 -- Server.Stop with a 2s network shutdown grace cancels
// SessionSubsystemContext and closes the active subsystem channel immediately
// so an active session blocked on Channel.Read drains promptly without stalling
// for the full network shutdown timeout.
// PREVENTS: Server.Stop hanging for the entire network shutdown deadline when a
// ze-cli session is idle and blocked on Channel.Read.
func TestSessionSubsystemDrainsPromptlyOnServerStop(t *testing.T) {
	srv := newSubsystemTestServer(t)

	entered := make(chan struct{})
	exited := make(chan error, 1)
	require.NoError(t, srv.RegisterSessionSubsystem("ze-cli-drain", func(sctx SessionSubsystemContext) error {
		close(entered)
		if _, err := io.WriteString(sctx.Channel, "ready\n"); err != nil {
			exited <- err
			return err
		}
		buf := make([]byte, 64)
		_, readErr := sctx.Channel.Read(buf)
		if sctx.Context.Err() == nil {
			exited <- readErr
			return readErr
		}
		exited <- nil
		return nil
	}))

	require.NoError(t, srv.Start(t.Context(), nil, nil))
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Stop(stopCtx)
	})

	client := dialSubsystemTestClient(t, srv.Address())
	ch, reqs := openTestSubsystemChannel(t, client, "ze-cli-drain")
	reqDone := make(chan struct{})
	go func() {
		defer close(reqDone)
		gossh.DiscardRequests(reqs)
	}()
	defer func() {
		_ = ch.Close()
		<-reqDone
	}()

	<-entered
	readyBuf := make([]byte, len("ready\n"))
	_, err := io.ReadFull(ch, readyBuf)
	require.NoError(t, err)
	require.Equal(t, "ready\n", string(readyBuf))

	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	started := time.Now()
	stopErr := srv.Stop(stopCtx)
	elapsed := time.Since(started)

	require.NoError(t, stopErr)
	require.Less(t, elapsed, time.Second, "Server.Stop stalled (%v) waiting for active long-lived subsystem session", elapsed)
	select {
	case handlerErr := <-exited:
		require.NoError(t, handlerErr)
	case <-time.After(time.Second):
		t.Fatal("session subsystem handler did not exit after Server.Stop")
	}
}
