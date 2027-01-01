// Design: docs/architecture/cli/README.md -- the client's end of the heartbeat of commit monitored
// Related: heartbeat_client.go -- HeartbeatResponder, announceClient
// Related: heartbeat_server_test.go -- the SSH server these tests run against

package sshclient

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestClientAnnouncesItself opens each kind of session against a real SSH server
// and reads what the server received, in order.
//
// VALIDATES: AC-5. Both ways to open an operator's terminal announce the client
// before the session opens, a one-shot command announces nothing, and a daemon
// that does not know the request still gets a session.
// PREVENTS: a session that opens before the router knows its client, which the
// router would refuse a monitored commit, and a client that an older router
// keeps out.
func TestClientAnnouncesItself(t *testing.T) {
	announced := []string{eventAnnounce, eventSession}
	for _, oldDaemon := range []bool{false, true} {
		name := map[bool]string{false: "", true: " of an older daemon"}[oldDaemon]
		t.Run("ze cli"+name, func(t *testing.T) {
			heartbeatTestEnvironment(t)
			server := &heartbeatTestServer{oldDaemon: oldDaemon}
			server.start(t)
			channel, _, conn := server.openSession(t)
			events, announcement := conn.seen()
			assert.Equal(t, announced, events)
			heartbeat, err := ParseOperatorHeartbeat(announcement)
			require.NoError(t, err)
			assert.Equal(t, OperatorHeartbeat{}, heartbeat)
			assert.Empty(t, channel.SettingsWarnings())
		})
		t.Run("ze ssh"+name, func(t *testing.T) {
			heartbeatTestEnvironment(t)
			server := &heartbeatTestServer{oldDaemon: oldDaemon}
			server.start(t)
			// The server gives no terminal, so the session ends with an error
			// whether or not the test runs in one.
			require.Error(t, RunInteractive(server.creds, "", true))
			events, _ := server.next(t).seen()
			assert.Equal(t, announced, events)
		})
	}
	t.Run("one-shot command", func(t *testing.T) {
		heartbeatTestEnvironment(t)
		server := &heartbeatTestServer{}
		server.start(t)
		output, err := ExecCommandRaw(server.creds, "show version")
		require.NoError(t, err)
		assert.Equal(t, "done", output)
		events, _ := server.next(t).seen()
		assert.Equal(t, []string{eventSession}, events)
	})
	t.Run("no reply", func(t *testing.T) {
		heartbeatTestEnvironment(t)
		t.Setenv("ZE_SSH_HANDSHAKE_TIMEOUT", "2s")
		env.ResetCache()
		server := &heartbeatTestServer{silent: true}
		server.start(t)
		_, _, err := OpenCLISubsystem(t.Context(), server.creds)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		_, ok := errors.AsType[*opererr.Error](err)
		assert.True(t, ok, "the operator gets no fix: %v", err)
		events, _ := server.next(t).seen()
		assert.Equal(t, []string{eventAnnounce}, events)
	})
}

// TestClientAnswersHeartbeatOnly sends global requests to the client over a real
// SSH connection.
//
// VALIDATES: A-1. A heartbeat gets a success that names its apply, and every
// other name gets the failure of the library, a malformed heartbeat included.
// PREVENTS: a client that claims to know a request it does not serve, and one
// that stops answering after an unknown request.
func TestClientAnswersHeartbeatOnly(t *testing.T) {
	heartbeatTestEnvironment(t)
	server := &heartbeatTestServer{}
	server.start(t)
	_, _, conn := server.openSession(t)

	message := heartbeatTestMessage(t, 1, 3, 9)
	assert.Equal(t, HeartbeatAnswer{Apply: 9}, conn.beat(t, message))
	for name, payload := range map[string][]byte{
		"keepalive@openssh.com": nil,
		ClientRequestName:       OperatorHeartbeat{}.Payload(),
		HeartbeatRequestName:    {0, 0, 0},
	} {
		ok, answer, err := conn.server.SendRequest(name, true, payload)
		require.NoError(t, err)
		assert.False(t, ok, "%s got a success", name)
		assert.Empty(t, answer, name)
	}
	conn.beat(t, message)
}

// TestClientLogsInAgain proves the new login that an apply asks for.
//
// VALIDATES: AC-28, A-5. The login uses what the client holds, opens no session
// and announces nothing, goes to the address of the open session although the
// name resolves no more, is checked against a trust file that holds the name
// alone, is closed once it worked, and happens once for each apply. It stops
// with the heartbeats, and with the connection.
// PREVENTS: a second lookup of the name, a new login that accepts a key the
// operator never trusted, a login that holds a session of the router, and a
// login that outlives its window.
func TestClientLogsInAgain(t *testing.T) {
	const host = "router1.example.net"
	// trustName starts server under a name that the DNS client stops to resolve
	// when the test sets gone, with a trust file that holds key for that name.
	trustName := func(t *testing.T, server *heartbeatTestServer, key ssh.PublicKey, gone *atomic.Bool) {
		t.Helper()
		home, _ := heartbeatTestEnvironment(t)
		server.start(t)
		server.creds.Host = host
		writeHostKeyTestFile(t, filepath.Join(home, ".ssh", "known_hosts"),
			knownhosts.Line([]string{host + ":" + server.creds.Port}, key)+"\n")
		t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(
			func(_ context.Context, _ string, qtype uint16) ([]string, uint32, string, error) {
				if gone.Load() {
					return nil, 0, "NXDOMAIN", nil
				}
				if qtype != network.DNSTypeA {
					return nil, 0, "NOERROR", nil
				}
				return []string{"127.0.0.1"}, 0, "NOERROR", nil
			})))
	}

	t.Run("once, then closed", func(t *testing.T) {
		key := hostKeyTestSigner(t)
		server := &heartbeatTestServer{signer: func(int) ssh.Signer { return key }}
		var gone atomic.Bool
		trustName(t, server, key.PublicKey(), &gone)
		channel, _, conn := server.openSession(t)
		gone.Store(true)
		assert.Equal(t, HeartbeatLinkSilent, channel.Heartbeat().State().Link)

		message := heartbeatTestMessage(t, 1, 3, 7)
		assert.False(t, conn.beat(t, message).LoginWorked, "the first answer claims a login that was not made")
		conn.beatUntil(t, message, loginWorked)
		again := server.next(t)
		heartbeatTestEnded(t, again.closed, "the new connection stayed open after the login worked")
		events, _ := again.seen()
		assert.Empty(t, events, "the new connection did more than log in")

		for range 10 {
			assert.True(t, conn.beat(t, message).LoginWorked)
		}
		connections, logins := server.counts()
		assert.Equal(t, 2, connections)
		assert.Equal(t, 2, logins)
		state := channel.Heartbeat().State()
		assert.Equal(t, HeartbeatLinkAnswering, state.Link)
		assert.Equal(t, uint64(7), state.Apply)
		assert.True(t, state.LoginWorked)
	})

	t.Run("wrong host key", func(t *testing.T) {
		key, other := hostKeyTestSigner(t), hostKeyTestSigner(t)
		server := &heartbeatTestServer{signer: func(connection int) ssh.Signer {
			if connection == 1 {
				return key
			}
			return other
		}}
		var gone atomic.Bool
		trustName(t, server, key.PublicKey(), &gone)
		channel, _, conn := server.openSession(t)

		answer := conn.beatUntil(t, heartbeatTestMessage(t, 1, 3, 1), func(HeartbeatAnswer) bool {
			connections, _ := server.counts()
			return connections >= 3 && channel.Heartbeat().State().LoginFailure != nil
		})
		assert.False(t, answer.LoginWorked)
		_, logins := server.counts()
		assert.Equal(t, 1, logins, "the client sent the password to a host it does not trust")
		require.ErrorContains(t, channel.Heartbeat().State().LoginFailure, "host key changed for "+host)
	})

	// stalled starts a server whose second login never ends by itself.
	stalled := func(t *testing.T) *heartbeatTestServer {
		t.Helper()
		heartbeatTestEnvironment(t)
		release := make(chan struct{})
		server := &heartbeatTestServer{password: func(login int) error {
			if login > 1 {
				<-release
			}
			return nil
		}}
		server.start(t)
		t.Cleanup(func() { close(release) }) // Runs before the server waits for its logins.
		return server
	}
	runningLogin := func(server *heartbeatTestServer) func() bool {
		return func() bool { _, logins := server.counts(); return logins == 2 }
	}

	t.Run("stopped with the heartbeats", func(t *testing.T) {
		server := stalled(t)
		channel, _, conn := server.openSession(t)
		conn.beat(t, heartbeatTestMessage(t, 1, 1, 1))
		heartbeatTestPoll(t, runningLogin(server))
		heartbeatTestPoll(t, func() bool { return channel.Heartbeat().State().LoginFailure != nil })
		state := channel.Heartbeat().State()
		require.ErrorIs(t, state.LoginFailure, context.Canceled)
		connections, _ := server.counts()
		assert.Equal(t, 2, connections, "the client tried again with no heartbeat")
	})

	t.Run("stopped with the connection", func(t *testing.T) {
		server := stalled(t)
		channel, client, conn := server.openSession(t)
		conn.beat(t, heartbeatTestMessage(t, 60, 60, 1))
		heartbeatTestPoll(t, runningLogin(server))
		require.NoError(t, client.Close())
		heartbeatTestEnded(t, channel.Heartbeat().done, "the login went on after the connection closed")
	})
}

// TestClientStopsAfterRefusedLogins counts the logins that reach the server.
//
// VALIDATES: AC-30. Three refused logins for one apply and no fourth, three more
// for the next apply, and a connection that fails before the login is tried
// again past that count.
// PREVENTS: a client that uses up the router's limit of refused logins, which
// keeps the operator out after the rollback, and a client that gives up while
// the change still settles.
func TestClientStopsAfterRefusedLogins(t *testing.T) {
	t.Run("refused", func(t *testing.T) {
		heartbeatTestEnvironment(t)
		server := &heartbeatTestServer{password: func(login int) error {
			if login == 1 {
				return nil
			}
			return errors.New("refused")
		}}
		server.start(t)
		channel, _, conn := server.openSession(t)
		want := 1
		for apply := range uint64(2) {
			want += refusedLoginsMax
			message := heartbeatTestMessage(t, 1, 20, apply+1)
			conn.beatUntil(t, message, func(HeartbeatAnswer) bool {
				_, logins := server.counts()
				return logins == want
			})
			for range 50 {
				assert.False(t, conn.beat(t, message).LoginWorked)
			}
			connections, logins := server.counts()
			assert.Equal(t, want, logins)
			assert.Equal(t, want, connections)
		}
		heartbeatTestPoll(t, func() bool {
			_, refused := errors.AsType[*LoginRefused](channel.Heartbeat().State().LoginFailure)
			return refused
		})
	})
	t.Run("not reached", func(t *testing.T) {
		heartbeatTestEnvironment(t)
		const dropped = refusedLoginsMax + 2
		server := &heartbeatTestServer{drop: func(connection int) bool {
			return connection > 1 && connection <= 1+dropped
		}}
		server.start(t)
		_, _, conn := server.openSession(t)
		conn.beatUntil(t, heartbeatTestMessage(t, 1, 20, 1), loginWorked)
		connections, logins := server.counts()
		assert.Equal(t, 1+dropped+1, connections)
		assert.Equal(t, 2, logins)
	})
}

// TestForcedCommitNeedsItsOwnLogin covers a second apply inside the window.
//
// VALIDATES: AC-29, the client's half. A new apply number forgets a login that
// worked, and a login still running for the earlier apply never counts for the
// new one, even when it ends well after the new number arrived.
// PREVENTS: a second change kept on the word of a login made before it.
func TestForcedCommitNeedsItsOwnLogin(t *testing.T) {
	t.Run("earlier login worked", func(t *testing.T) {
		heartbeatTestEnvironment(t)
		server := &heartbeatTestServer{}
		server.start(t)
		_, _, conn := server.openSession(t)
		conn.beatUntil(t, heartbeatTestMessage(t, 1, 3, 1), loginWorked)

		second := heartbeatTestMessage(t, 1, 3, 2)
		assert.False(t, conn.beat(t, second).LoginWorked, "the login of the first apply counts for the second")
		conn.beatUntil(t, second, loginWorked)
		connections, _ := server.counts()
		assert.Equal(t, 3, connections)
	})
	t.Run("earlier login still running", func(t *testing.T) {
		started, release := make(chan struct{}), make(chan struct{})
		var calls atomic.Int32
		responder := newHeartbeatResponder(func(context.Context) error {
			if calls.Add(1) == 1 {
				close(started)
				<-release
				return nil
			}
			return errors.New("the login of the second apply failed")
		})
		requests := make(chan *ssh.Request)
		go responder.serve(requests)
		// A request that wants no reply needs no connection to answer on.
		beat := func(apply uint64) {
			requests <- &ssh.Request{Type: HeartbeatRequestName, Payload: heartbeatTestMessage(t, 60, 60, apply).Payload()}
		}

		beat(1)
		heartbeatTestEnded(t, started, "the first login did not start")
		beat(2)
		heartbeatTestPoll(t, func() bool { return responder.State().Apply == 2 })
		close(release)
		heartbeatTestPoll(t, func() bool { return responder.State().LoginFailure != nil })
		assert.False(t, responder.State().LoginWorked, "a login made for the first apply counts for the second")

		close(requests)
		heartbeatTestEnded(t, responder.done, "the login worker outlived the connection")
	})
}

// TestHeartbeatStateCountsLosses reads the state as time passes with nothing
// received.
//
// VALIDATES: AC-9, the client's half. The client counts the losses itself: the
// first at two intervals of silence, one for each interval after it, and no more
// than the loss limit. A heartbeat that arrives sets the count back to zero.
// PREVENTS: a screen that says "ok" while the operator is cut off, and one that
// reports a loss between two heartbeats that are on time.
func TestHeartbeatStateCountsLosses(t *testing.T) {
	start := time.Now()
	now := start
	responder := newHeartbeatResponder(nil)
	responder.now = func() time.Time { return now }
	assert.Equal(t, HeartbeatState{Link: HeartbeatLinkSilent}, responder.State())

	message := heartbeatTestMessage(t, 2, 3, 1)
	responder.hear(message)
	for _, tc := range []struct {
		silence time.Duration
		link    HeartbeatLink
		losses  uint8
	}{
		{0, HeartbeatLinkAnswering, 0},
		{4*time.Second - 1, HeartbeatLinkAnswering, 0},
		{4 * time.Second, HeartbeatLinkLosing, 1},
		{6 * time.Second, HeartbeatLinkLosing, 2},
		{8 * time.Second, HeartbeatLinkLosing, 3},
		{time.Hour, HeartbeatLinkLosing, 3},
	} {
		now = start.Add(tc.silence)
		state := responder.State()
		assert.Equal(t, tc.link, state.Link, tc.silence)
		assert.Equal(t, tc.losses, state.Losses, tc.silence)
		assert.Equal(t, message.Timing(), state.Timing)
	}
	responder.hear(message)
	assert.Equal(t, HeartbeatLinkAnswering, responder.State().Link)
}
