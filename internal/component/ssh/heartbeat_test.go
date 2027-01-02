// Design: docs/architecture/ssh/README.md -- the router's end of the heartbeat of commit monitored

package ssh

import (
	"context"
	"net"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/config/confirm"
)

const (
	heartbeatTestSubsystem = "ze-heartbeat-test"
	heartbeatTestWait      = 10 * time.Second
)

// heartbeatTestRouter is a real server whose session subsystem hands each
// monitored session to the test.
type heartbeatTestRouter struct {
	server   *Server
	sessions chan *monitoredSession
}

func startHeartbeatTestRouter(t *testing.T) *heartbeatTestRouter {
	t.Helper()
	config := heartbeatTestConfig(t)
	return serveHeartbeatTestRouter(t, &config)
}

// heartbeatTestConfig is the configuration of a router with the default interval and
// loss limit.
func heartbeatTestConfig(t *testing.T) Config {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("pass"), bcrypt.MinCost)
	require.NoError(t, err)
	return Config{
		Listen:      "127.0.0.1:0",
		HostKeyPath: filepath.Join(t.TempDir(), "host_key"),
		Users:       []authz.UserConfig{{Name: "operator", Hash: string(hash)}},
		RouterHeartbeat: func() (sshclient.HeartbeatTiming, error) {
			return sshclient.NewHeartbeatTiming(1, 3)
		},
	}
}

// serveHeartbeatTestRouter starts a server with config, which stops with the test.
func serveHeartbeatTestRouter(t *testing.T, config *Config) *heartbeatTestRouter {
	t.Helper()
	server, err := NewServer(*config)
	require.NoError(t, err)
	router := &heartbeatTestRouter{server: server, sessions: make(chan *monitoredSession, 4)}
	require.NoError(t, server.RegisterSessionSubsystem(heartbeatTestSubsystem, func(session SessionSubsystemContext) error {
		monitored, ok := session.Monitored.(*monitoredSession)
		if !ok {
			monitored = nil
		}
		router.sessions <- monitored
		<-session.Context.Done()
		return nil
	}))
	require.NoError(t, server.Start(t.Context(), nil, nil))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), heartbeatTestWait)
		defer cancel()
		assert.NoError(t, server.Stop(ctx))
	})
	return router
}

// dial logs in. The caller owns requests: nothing answers the router unless the
// test does.
func (r *heartbeatTestRouter) dial(t *testing.T) (client gossh.Conn, requests <-chan *gossh.Request) {
	t.Helper()
	raw, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", r.server.Address())
	require.NoError(t, err)
	client, channels, requests, err := gossh.NewClientConn(raw, r.server.Address(), &gossh.ClientConfig{
		User:            "operator",
		Auth:            []gossh.AuthMethod{gossh.Password("pass")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // ephemeral test server host key
		Timeout:         heartbeatTestWait,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	// Ends when the connection closes. The router opens no channel here.
	go func() {
		for range channels { //nolint:revive // drains until the connection closes
		}
	}()
	return client, requests
}

// openSession opens the subsystem and answers the router's monitored session,
// moved off loopback so that Admit does not refuse it for its address.
func (r *heartbeatTestRouter) openSession(t *testing.T, client gossh.Conn) *monitoredSession {
	t.Helper()
	channel, requests, err := client.OpenChannel("session", nil)
	require.NoError(t, err)
	go gossh.DiscardRequests(requests)
	accepted, err := channel.SendRequest("subsystem", true, gossh.Marshal(struct{ Name string }{heartbeatTestSubsystem}))
	require.NoError(t, err)
	require.True(t, accepted)
	select {
	case session := <-r.sessions:
		require.NotNil(t, session)
		session.peer = netip.MustParseAddr("203.0.113.2")
		session.routerAddresses = func(string) ([]net.Addr, error) { return nil, nil }
		return session
	case <-time.After(heartbeatTestWait):
		t.Fatal("the router opened no session")
		return nil
	}
}

func announceForTest(t *testing.T, client gossh.Conn, payload []byte) bool {
	t.Helper()
	kept, _, err := client.SendRequest(sshclient.ClientRequestName, true, payload)
	require.NoError(t, err)
	return kept
}

// admitForTest admits a 60-second monitored commit.
func admitForTest(t *testing.T, session *monitoredSession) confirm.Monitor {
	t.Helper()
	monitor, err := session.Admit(time.Minute)
	require.NoError(t, err)
	return monitor
}

// exchangeResult is what one Exchange answered.
type exchangeResult struct {
	answer confirm.HeartbeatAnswer
	err    error
}

// exchangeForTest runs one Exchange, and its channel has room for the result.
func exchangeForTest(ctx context.Context, heartbeat confirm.Heartbeat, apply uint64) <-chan exchangeResult {
	result := make(chan exchangeResult, 1)
	go func() {
		answer, err := heartbeat.Exchange(ctx, apply)
		result <- exchangeResult{answer, err}
	}()
	return result
}

func waitExchange(t *testing.T, result <-chan exchangeResult) exchangeResult {
	t.Helper()
	select {
	case got := <-result:
		return got
	case <-time.After(heartbeatTestWait):
		t.Fatal("the exchange did not end")
		return exchangeResult{}
	}
}

// nextHeartbeat waits for the heartbeat that the router sent.
func nextHeartbeat(t *testing.T, requests <-chan *gossh.Request) (*gossh.Request, sshclient.HeartbeatMessage) {
	t.Helper()
	select {
	case request, open := <-requests:
		require.True(t, open, "the connection closed")
		require.Equal(t, sshclient.HeartbeatRequestName, request.Type)
		message, err := sshclient.ParseHeartbeatMessage(request.Payload)
		require.NoError(t, err)
		return request, message
	case <-time.After(heartbeatTestWait):
		t.Fatal("the router sent no heartbeat")
		return nil, sshclient.HeartbeatMessage{}
	}
}

// VALIDATES: AC-23 and the announcement: the router keeps the first announcement
// of a connection alone, and sends heartbeats with the agreed values and the
// number of the apply. The answer comes back as the client wrote it.
// PREVENTS: a second announcement that changes the values of an open session, and
// traffic that Admit sends before the apply.
func TestServerKeepsFirstAnnouncementAndExchanges(t *testing.T) {
	router := startHeartbeatTestRouter(t)
	client, requests := router.dial(t)
	first, err := sshclient.OperatorHeartbeat{}.WithInterval(5)
	require.NoError(t, err)
	second, err := sshclient.OperatorHeartbeat{}.WithInterval(9)
	require.NoError(t, err)
	assert.False(t, announceForTest(t, client, []byte("no announcement")))
	assert.True(t, announceForTest(t, client, first.Payload()))
	assert.False(t, announceForTest(t, client, second.Payload()))

	monitor := admitForTest(t, router.openSession(t, client))
	assert.Equal(t, 5*time.Second, monitor.Interval)
	assert.Equal(t, uint8(3), monitor.LossLimit)

	for _, want := range []sshclient.HeartbeatAnswer{{Apply: 7}, {Apply: 7, LoginWorked: true}, {Apply: 6, LoginWorked: true}} {
		result := exchangeForTest(t.Context(), monitor.Heartbeat, 7)
		request, message := nextHeartbeat(t, requests)
		assert.Equal(t, uint64(7), message.Apply())
		assert.Equal(t, 5*time.Second, message.Timing().Interval())
		assert.Equal(t, uint8(3), message.Timing().LossLimit())
		require.NoError(t, request.Reply(true, want.Payload()))
		got := waitExchange(t, result)
		require.NoError(t, got.err)
		assert.Equal(t, confirm.HeartbeatAnswer{Apply: want.Apply, LoggedIn: want.LoginWorked}, got.answer)
	}
}

// VALIDATES: AC-26: a failure, and an answer that Ze cannot read, are errors. They
// do not say that the connection is gone, and the next heartbeat still works.
// PREVENTS: a broken client that keeps a change.
func TestHeartbeatAnswersThatAreNone(t *testing.T) {
	router := startHeartbeatTestRouter(t)
	client, requests := router.dial(t)
	require.True(t, announceForTest(t, client, sshclient.OperatorHeartbeat{}.Payload()))
	heartbeat := admitForTest(t, router.openSession(t, client)).Heartbeat

	noApply := sshclient.HeartbeatAnswer{LoginWorked: true}
	for name, reply := range map[string]struct {
		success bool
		payload []byte
	}{
		"failure":   {false, nil},
		"empty":     {true, nil},
		"too short": {true, []byte{1, 2}},
		"no apply":  {true, noApply.Payload()},
	} {
		t.Run(name, func(t *testing.T) {
			result := exchangeForTest(t.Context(), heartbeat, 1)
			request, _ := nextHeartbeat(t, requests)
			require.NoError(t, request.Reply(reply.success, reply.payload))
			got := waitExchange(t, result)
			require.Error(t, got.err)
			assert.NotErrorIs(t, got.err, net.ErrClosed)
			assert.Zero(t, got.answer)
		})
	}

	_, err := heartbeat.Exchange(t.Context(), 0)
	require.Error(t, err, "apply 0 is no apply")
}

// VALIDATES: a silent client: a canceled wait ends at once, the router puts no
// second heartbeat on the connection while the first has no answer, and the late
// answer goes to nobody.
// PREVENTS: a late answer about one apply that is read as the answer about the
// next, and heartbeats that pile up on a connection.
func TestAbandonedHeartbeatKeepsItsAnswer(t *testing.T) {
	router := startHeartbeatTestRouter(t)
	client, requests := router.dial(t)
	require.True(t, announceForTest(t, client, sshclient.OperatorHeartbeat{}.Payload()))
	heartbeat := admitForTest(t, router.openSession(t, client)).Heartbeat

	ctx, cancel := context.WithCancel(t.Context())
	abandoned := exchangeForTest(ctx, heartbeat, 1)
	late, _ := nextHeartbeat(t, requests)
	cancel()
	require.ErrorIs(t, waitExchange(t, abandoned).err, context.Canceled)

	// This one cannot be sent, so its own cancel is what ends it.
	waiting, stop := context.WithCancel(t.Context())
	blocked := exchangeForTest(waiting, heartbeat, 2)
	stop()
	require.ErrorIs(t, waitExchange(t, blocked).err, context.Canceled)

	next := exchangeForTest(t.Context(), heartbeat, 3)
	// This reply arrives after everything that the router has sent, so a heartbeat
	// sent too early would be in requests by then.
	assert.False(t, announceForTest(t, client, sshclient.OperatorHeartbeat{}.Payload()))
	select {
	case request := <-requests:
		t.Fatalf("the router sent %q while a heartbeat had no answer", request.Type)
	default:
	}

	require.NoError(t, late.Reply(true, sshclient.HeartbeatAnswer{Apply: 1, LoginWorked: true}.Payload()))
	request, message := nextHeartbeat(t, requests)
	assert.Equal(t, uint64(3), message.Apply())
	require.NoError(t, request.Reply(true, sshclient.HeartbeatAnswer{Apply: 3}.Payload()))
	got := waitExchange(t, next)
	require.NoError(t, got.err)
	assert.Equal(t, confirm.HeartbeatAnswer{Apply: 3}, got.answer)

	ended, end := context.WithCancel(t.Context())
	end()
	_, err := heartbeat.Exchange(ended, 4)
	require.ErrorIs(t, err, context.Canceled)
}

// VALIDATES: AC-11: a connection that closes ends the heartbeat that waits, and
// every later one, with an error that wraps net.ErrClosed.
// PREVENTS: a window that waits out its losses on a connection that is gone.
func TestHeartbeatOnClosedConnection(t *testing.T) {
	router := startHeartbeatTestRouter(t)
	client, requests := router.dial(t)
	require.True(t, announceForTest(t, client, sshclient.OperatorHeartbeat{}.Payload()))
	session := router.openSession(t, client)
	monitor := admitForTest(t, session)
	heartbeat := monitor.Heartbeat

	result := exchangeForTest(t.Context(), heartbeat, 1)
	nextHeartbeat(t, requests)
	require.NoError(t, client.Close())
	require.ErrorIs(t, waitExchange(t, result).err, net.ErrClosed)
	require.ErrorIs(t, waitExchange(t, exchangeForTest(t.Context(), heartbeat, 2)).err, net.ErrClosed)

	// The connection context ends the worker.
	announced, ok := session.client.(*heartbeatClient)
	require.True(t, ok)
	select {
	case <-announced.sender.closed:
	case <-time.After(heartbeatTestWait):
		t.Fatal("the context of a closed connection did not end")
	}
	// The same end reaches the window, also when no heartbeat waits.
	select {
	case <-monitor.Closed:
	case <-time.After(heartbeatTestWait):
		t.Fatal("the window is not told that the connection closed")
	}
}

// VALIDATES: AC-5: a client that announces nothing, as OpenSSH does, is refused,
// receives no heartbeat and stays connected.
// PREVENTS: a refusal that costs the operator the session.
func TestUnannouncedClientStaysConnected(t *testing.T) {
	router := startHeartbeatTestRouter(t)
	client, requests := router.dial(t)
	_, err := router.openSession(t, client).Admit(time.Minute)
	require.ErrorContains(t, err, "this session has no heartbeat")

	// OpenSSH probes a server with this name, and reads any reply as life.
	_, _, err = client.SendRequest("keepalive@openssh.com", true, nil)
	require.NoError(t, err)
	select {
	case request := <-requests:
		t.Fatalf("the router sent %q to a client that announced nothing", request.Type)
	default:
	}
}

// VALIDATES: AC-24: a value out of range that reaches the router refuses the
// commit, and the connection stays.
// PREVENTS: a commit that runs with other values than the operator asked for.
func TestAnnouncementOutOfRangeRefusesCommit(t *testing.T) {
	router := startHeartbeatTestRouter(t)
	client, _ := router.dial(t)
	require.True(t, announceForTest(t, client, []byte{1, 61, 0, 0}))
	assert.False(t, announceForTest(t, client, sshclient.OperatorHeartbeat{}.Payload()), "the first announcement stays")
	_, err := router.openSession(t, client).Admit(time.Minute)
	require.ErrorContains(t, err, "the heartbeat interval is 61, and Ze accepts 1 to 60")
	assert.ErrorContains(t, err, nothingApplied)
}
