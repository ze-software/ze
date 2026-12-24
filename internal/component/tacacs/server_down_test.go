// Design: docs/architecture/aaa-tacacs.md -- TACACS+ servers that do not answer
// Related: server_down.go -- orderServers, noteExchange, checkServer
// Related: authenticator.go -- AuthenticateWith
// Related: authorizer.go -- serverChoice

package tacacs

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/test/sim"
)

const (
	downTestTimeout = 300 * time.Millisecond
	downTestWait    = 5 * time.Second
	// downTestWorkers bounds the connections one downServer holds at a time. A
	// request that gets no answer holds one until the test ends.
	downTestWorkers = 16
	// statusUnknown is a status RFC 8907 does not define, so a reply with it is
	// no valid answer.
	statusUnknown = 0
)

var downTestKey = []byte("down-test-secret")

type replyFunc func(PacketHeader, []byte) []byte

// downServer is a TACACS+ server whose answers a test can change. It records
// the body of each request. With no reply function it reads a request and
// answers nothing.
type downServer struct {
	*testTacacsServer
	stopped chan struct{}

	mu       sync.Mutex
	reply    replyFunc
	requests [][]byte // the logins and commands
	checks   [][]byte // the requests of the server check
}

// newDownServer starts the server's workers. Cleanup stops and joins them.
func newDownServer(t *testing.T, key []byte, reply replyFunc) *downServer {
	t.Helper()
	s := &downServer{stopped: make(chan struct{}), reply: reply}
	s.testTacacsServer = &testTacacsServer{listener: listenTCP(t), key: key, replyFn: s.answer}
	var workers sync.WaitGroup
	for range downTestWorkers {
		workers.Go(func() {
			for {
				select {
				case <-s.stopped:
					return
				default:
					s.serve()
				}
			}
		})
	}
	t.Cleanup(func() {
		close(s.stopped)
		s.close()
		workers.Wait()
	})
	return s
}

func (s *downServer) answer(header PacketHeader, body []byte) []byte {
	s.mu.Lock()
	if isCheck(header, body) {
		s.checks = append(s.checks, body)
	} else {
		s.requests = append(s.requests, body)
	}
	reply := s.reply
	s.mu.Unlock()
	if reply == nil {
		<-s.stopped
		return nil
	}
	return reply(header, body)
}

// isCheck reports whether a request is a server check. RFC 8907 Section 5.1:
// user_len is octet 4 of a START body and the user starts at octet 8.
func isCheck(header PacketHeader, body []byte) bool {
	if header.Type != typeAuthentication {
		return false
	}
	if len(body) < 8 {
		return false
	}
	end := 8 + int(body[4])
	if len(body) < end {
		return false
	}
	return string(body[8:end]) == aaa.ServerCheckUser
}

func (s *downServer) setReply(reply replyFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reply = reply
}

func (s *downServer) received() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.requests...)
}

func (s *downServer) checked() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.checks...)
}

// statusReply answers every request with a body of six octets: the status, and
// zeroes, which both the authentication and the authorization reply read as
// empty fields.
func statusReply(status uint8) replyFunc {
	return func(PacketHeader, []byte) []byte { return []byte{status, 0, 0, 0, 0, 0} }
}

// loginsOnly gives a check no valid answer and every other request reply, so a
// server the test marks down stays down.
func loginsOnly(reply replyFunc) replyFunc {
	return func(header PacketHeader, body []byte) []byte {
		if isCheck(header, body) {
			return statusReply(statusUnknown)(header, body)
		}
		return reply(header, body)
	}
}

func downTestClient(t *testing.T, servers ...*downServer) (*TacacsClient, *sim.FakeClock) {
	t.Helper()
	clock := sim.NewFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	config := TacacsClientConfig{Timeout: downTestTimeout, Clock: clock}
	for _, server := range servers {
		config.Servers = append(config.Servers, TacacsServer{Address: server.addr(), Key: downTestKey, SourceAddress: "auto"})
	}
	client := NewTacacsClient(config)
	t.Cleanup(client.Close)
	return client, clock
}

func markDown(client *TacacsClient, server *downServer) {
	client.servers.NoteUnanswered(server.addr(), client.servers.Now(), aaa.CauseNoAnswer)
}

func downTestAuthenticator(client *TacacsClient) *tacacsAuthenticator {
	return newTacacsAuthenticator(client, map[int][]string{15: {"admin"}}, nil, nil)
}

var downTestLogin = aaa.AuthRequest{Username: "alice", Password: "secret"}

func upAddresses(client *TacacsClient) []string {
	order, _ := client.orderServers(aaa.UpServers)
	addresses := []string{}
	for _, server := range order {
		addresses = append(addresses, server.Address)
	}
	return addresses
}

// localUsers is the login method after TACACS+ in a chain.
type localUsers struct{ calls int }

func (l *localUsers) Authenticate(aaa.AuthRequest) (aaa.AuthResult, error) {
	l.calls++
	return aaa.AuthResult{Authenticated: true, Source: aaa.SourceLocal}, nil
}

// VALIDATES: one login that a server does not answer marks it down, and neither
// the session authorization of that login nor the next login asks it.
// PREVENTS: every login waiting the whole timeout of a dead server.
func TestTacacsSilentServerIsMarkedDownAndSkipped(t *testing.T) {
	silent := newDownServer(t, downTestKey, nil)
	answering := newDownServer(t, downTestKey, profileReplies(15))
	client, _ := downTestClient(t, silent, answering)
	auth := downTestAuthenticator(client)

	for _, choice := range []aaa.ServerChoice{aaa.UpServers, aaa.UpServers, aaa.AnyServer} {
		result, err := auth.AuthenticateWith(downTestLogin, choice)
		require.NoError(t, err)
		assert.True(t, result.Authenticated)
		assert.Equal(t, []string{"admin"}, result.Profiles)
	}
	assert.Len(t, silent.received(), 1, "a server that is down is not asked before one that answers")
	assert.Len(t, answering.received(), 6, "each login has two exchanges")
}

// VALIDATES: a server that answers "no" ends the login while another server is
// down, and stays in use.
// PREVENTS: a rejection read as an outage, or passed on to the next method.
func TestTacacsRejectionEndsLoginWhileAnotherServerIsDown(t *testing.T) {
	silent := newDownServer(t, downTestKey, nil)
	rejecting := newDownServer(t, downTestKey, statusReply(AuthenStatusFail))
	client, _ := downTestClient(t, silent, rejecting)
	markDown(client, silent)
	local := &localUsers{}
	chain := &aaa.ChainAuthenticator{Backends: []aaa.Authenticator{downTestAuthenticator(client), local}}

	result, err := chain.Authenticate(downTestLogin)
	require.ErrorIs(t, err, aaa.ErrAuthRejected)
	assert.Equal(t, backendName, result.Source)
	assert.Zero(t, local.calls)
	assert.Empty(t, silent.received())
	assert.Equal(t, []string{rejecting.addr()}, upAddresses(client))
}

// VALIDATES: with every server down, a login goes to the next method and sends
// no request. With no other method the servers are asked in the configured
// order.
// PREVENTS: a login that waits before the local password is tried, and a login
// refused with no server asked.
func TestTacacsAllServersDown(t *testing.T) {
	first := newDownServer(t, downTestKey, nil)
	second := newDownServer(t, downTestKey, nil)
	client, _ := downTestClient(t, first, second)
	auth := downTestAuthenticator(client)

	_, err := auth.AuthenticateWith(downTestLogin, aaa.UpServers)
	require.Error(t, err)
	require.NotErrorIs(t, err, aaa.ErrServerDown, "both servers were asked")
	require.Empty(t, upAddresses(client))

	_, err = auth.AuthenticateWith(downTestLogin, aaa.UpServers)
	require.ErrorIs(t, err, aaa.ErrServerDown)
	assert.ErrorContains(t, err, first.addr()+" is down")
	assert.ErrorContains(t, err, second.addr()+" is down")
	assert.ErrorContains(t, err, "fix: show aaa servers")

	local := &localUsers{}
	chain := &aaa.ChainAuthenticator{Backends: []aaa.Authenticator{auth, local}}
	result, err := chain.Authenticate(downTestLogin)
	require.NoError(t, err)
	assert.Equal(t, aaa.SourceLocal, result.Source)
	assert.Len(t, first.received(), 1)
	assert.Len(t, second.received(), 1)

	alone := &aaa.ChainAuthenticator{Backends: []aaa.Authenticator{auth}}
	_, err = alone.Authenticate(downTestLogin)
	require.Error(t, err)
	assert.Len(t, first.received(), 2)
	assert.Len(t, second.received(), 2)
}

// VALIDATES: the second round of a login asks the server the first round left
// out and not the one that was silent in it. Both exchanges of the login then go
// to the server that answers.
// PREVENTS: a login that waits twice for one dead server.
func TestTacacsSecondRoundAsksOnlyServersLeftOut(t *testing.T) {
	silent := newDownServer(t, downTestKey, nil)
	left := newDownServer(t, downTestKey, loginsOnly(profileReplies(15)))
	client, _ := downTestClient(t, silent, left)
	markDown(client, left)
	chain := &aaa.ChainAuthenticator{Backends: []aaa.Authenticator{downTestAuthenticator(client)}}

	result, err := chain.Authenticate(downTestLogin)
	require.NoError(t, err)
	assert.True(t, result.Authenticated)
	assert.Equal(t, []string{"admin"}, result.Profiles)
	assert.Len(t, silent.received(), 1, "the first round already waited for this server")
	assert.Len(t, left.received(), 2)
}

// VALIDATES: with every server down and a local backend that has no user, the
// servers are asked and one of them can grant the login.
// PREVENTS: an empty local user list that locks everybody out for as long as Ze
// holds the servers down.
func TestTacacsServersDecideWithoutLocalUsers(t *testing.T) {
	server := newDownServer(t, downTestKey, loginsOnly(profileReplies(15)))
	client, _ := downTestClient(t, server)
	markDown(client, server)
	chain := &aaa.ChainAuthenticator{Backends: []aaa.Authenticator{
		downTestAuthenticator(client), &authz.LocalAuthenticator{},
	}}

	result, err := chain.Authenticate(downTestLogin)
	require.NoError(t, err)
	assert.True(t, result.Authenticated)
	assert.Equal(t, backendName, result.Source)
	assert.Len(t, server.received(), 2)
}

// VALIDATES: logins that overlap on a server that does not answer cost one
// request between them: the ones that waited their turn do not ask it again.
// PREVENTS: ten logins that wait one timeout each, one after the other.
func TestTacacsOverlappingLoginsDoNotQueue(t *testing.T) {
	const logins = 10
	silent := newDownServer(t, downTestKey, nil)
	client, _ := downTestClient(t, silent)
	auth := downTestAuthenticator(client)

	start := make(chan struct{})
	errs := make([]error, logins)
	var running sync.WaitGroup
	for i := range logins {
		running.Go(func() {
			<-start
			_, errs[i] = auth.AuthenticateWith(downTestLogin, aaa.UpServers)
		})
	}
	close(start)
	running.Wait()

	skipped := 0
	for _, err := range errs {
		require.Error(t, err)
		require.NotErrorIs(t, err, aaa.ErrAuthRejected)
		if errors.Is(err, aaa.ErrServerDown) {
			skipped++
		}
	}
	assert.Equal(t, logins-1, skipped, "one login learned that the server is down for all of them")
	assert.Len(t, silent.received(), 1)
}

// VALIDATES: the check asks a server that is down as the user no operator has,
// with a new password each time, and PASS, FAIL and ERROR alike return it to its
// place.
// PREVENTS: a server that stays out of use after it is back, an ERROR or a
// rejection read as an outage, and a password a server could learn.
func TestTacacsCheckReturnsServerToUse(t *testing.T) {
	for _, status := range []uint8{AuthenStatusPass, AuthenStatusFail, AuthenStatusError} {
		first := newDownServer(t, downTestKey, nil)
		second := newDownServer(t, downTestKey, profileReplies(15))
		client, clock := downTestClient(t, first, second)
		_, err := downTestAuthenticator(client).AuthenticateWith(downTestLogin, aaa.UpServers)
		require.NoError(t, err)
		require.True(t, clock.AwaitTimers(1, downTestWait), "the first check failed and the next one waits")
		require.Equal(t, []string{second.addr()}, upAddresses(client))

		first.setReply(statusReply(status))
		clock.Add(aaa.ServerCheckInterval)
		require.Eventually(t, func() bool { return len(upAddresses(client)) == 2 }, downTestWait, time.Millisecond)
		assert.Equal(t, []string{first.addr(), second.addr()}, upAddresses(client))
		assert.Len(t, first.received(), 1, "a check is no login")

		checks := first.checked()
		require.Len(t, checks, 2)
		// RFC 8907 Section 5.1: data_len is octet 7, and the data, which holds the
		// password of a PAP login, ends the body.
		passwords := make([]string, len(checks))
		for i, check := range checks {
			passwords[i] = string(check[len(check)-int(check[7]):])
			assert.NotEmpty(t, passwords[i])
		}
		assert.NotEqual(t, passwords[0], passwords[1])
	}
}

// VALIDATES: a server that answers everybody but one login is back in use after
// one check, with no step of the clock.
// PREVENTS: one login a healthy server leaves unanswered taking it from
// everybody for 30 seconds.
func TestTacacsHealthyServerIsBackAtOnce(t *testing.T) {
	server := newDownServer(t, downTestKey, statusReply(AuthenStatusFail))
	client, _ := downTestClient(t, server)
	markDown(client, server)
	require.Eventually(t, func() bool { return len(upAddresses(client)) == 1 }, downTestWait, time.Millisecond)
	assert.Len(t, server.checked(), 1)
}

// VALIDATES: a reply that does not decode with the configured key leaves a
// server that is up in use, because it costs a login no wait, and does not
// return a server that is down. The state then says to check the shared secret,
// and does not hold it.
// PREVENTS: a server no login could use that the check puts back in use.
func TestTacacsReplyUnderWrongSecretChangesNothing(t *testing.T) {
	server := newDownServer(t, []byte("another-secret"), statusReply(AuthenStatusPass))
	client, clock := downTestClient(t, server)
	auth := downTestAuthenticator(client)

	_, err := auth.AuthenticateWith(downTestLogin, aaa.UpServers)
	require.ErrorIs(t, err, ErrBadSecret)
	require.Len(t, upAddresses(client), 1)

	markDown(client, server)
	require.True(t, clock.AwaitTimers(1, downTestWait), "the failed check arms the next one")
	assert.Empty(t, upAddresses(client))
	states := aaa.ServerStates()
	require.Len(t, states, 1)
	assert.Contains(t, states[0].Cause, "check the shared secret")
	assert.NotContains(t, states[0].Cause, string(downTestKey))
}

// VALIDATES: a server whose port nothing listens on is down because it refused
// the connection.
// PREVENTS: "it did not answer" for a stopped service on a host that is up.
func TestTacacsRefusedConnectionIsItsCause(t *testing.T) {
	listener := listenTCP(t)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	client := NewTacacsClient(TacacsClientConfig{
		Servers: []TacacsServer{{Address: address, Key: downTestKey, SourceAddress: "auto"}},
		Timeout: downTestTimeout,
		Clock:   sim.NewFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)),
	})
	t.Cleanup(client.Close)

	_, err := downTestAuthenticator(client).AuthenticateWith(downTestLogin, aaa.UpServers)
	require.Error(t, err)
	states := aaa.ServerStates()
	require.Len(t, states, 1)
	assert.True(t, states[0].Down)
	assert.Equal(t, aaa.CauseRefused, states[0].Cause)
}

// VALIDATES: while the server is down, a command is judged by the local profiles
// with no request sent. With strict fallback, and with no local authorizer, the
// server is asked and its answer decides and returns it to use.
// PREVENTS: a command that waits for a dead server, and strict fallback that
// denies every command without asking.
func TestTacacsAuthorizerWhileServerIsDown(t *testing.T) {
	server := newDownServer(t, downTestKey, loginsOnly(statusReply(AuthorStatusPassAdd)))
	client, _ := downTestClient(t, server)
	authorize := func(authorizer *tacacsAuthorizer) bool {
		markDown(client, server)
		return authorizer.Authorize("alice", "192.0.2.1:22", "show version", true)
	}

	local := &fakeLocalAuthz{allow: false}
	assert.False(t, authorize(newTacacsAuthorizer(client, local)), "the local profiles decide")
	assert.Equal(t, 1, local.calls)
	assert.Empty(t, server.received())

	assert.True(t, authorize(newTacacsAuthorizerWithFallback(client, local, nil, true)), "the server decides")
	assert.Len(t, server.received(), 1)
	assert.Len(t, upAddresses(client), 1)

	assert.True(t, authorize(newTacacsAuthorizer(client, nil)), "the server decides")
	assert.Len(t, server.received(), 2)
	assert.Equal(t, 1, local.calls)
}

// VALIDATES: Close ends a check that waits for a server, and returns.
// PREVENTS: a reload that waits for a dead server.
func TestTacacsCloseEndsServerCheck(t *testing.T) {
	server := newDownServer(t, downTestKey, nil)
	// The timeout is longer than the wait below, so only Close can end the check.
	client := NewTacacsClient(TacacsClientConfig{
		Servers: []TacacsServer{{Address: server.addr(), Key: downTestKey, SourceAddress: "auto"}},
		Timeout: 4 * downTestWait,
		Clock:   sim.NewFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)),
	})
	t.Cleanup(client.Close)
	markDown(client, server)
	require.Eventually(t, func() bool { return len(server.checked()) == 1 }, downTestWait, time.Millisecond)

	closed := make(chan struct{})
	go func() {
		client.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(downTestWait):
		require.FailNow(t, "Close waits for the check")
	}
}
