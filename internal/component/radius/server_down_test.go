// Design: docs/architecture/aaa-tacacs.md -- RADIUS servers that do not answer
// Related: silent_server.go -- route, noteResult, sendLogin, checkServer
// Related: client.go -- SendToServers, the path of a subscriber login
// Related: authenticator_eap.go -- authenticateEAPWith, which keeps to one server

package radius

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/eap"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/test/sim"
)

const (
	downTestTimeout = 100 * time.Millisecond
	downTestWait    = 5 * time.Second
)

var downTestSecret = []byte("down-secret")

// downPair is a client of two servers on a fake clock. The first answers
// nothing until firstAnswers is given a reply code, and the second accepts.
type downPair struct {
	client        *Client
	clock         *sim.FakeClock
	first, second *scriptedServer
	firstAnswers  chan uint8 // holds the code of every later reply
}

func answerWith(code uint8, secret []byte) func(req []byte) [][]byte {
	return func(req []byte) [][]byte {
		return [][]byte{buildReplyResponse(code, req, secret, nil)}
	}
}

func noAnswer([]byte) [][]byte { return nil }

// userOf answers the User-Name of a request, empty for one with none.
func userOf(req []byte) string {
	pkt, err := Decode(req)
	if err != nil {
		return ""
	}
	return string(pkt.FindAttr(AttrUserName))
}

// loginsOnly answers a login with an Access-Accept and a check with nothing, so
// a server the test marks down stays down.
func loginsOnly(req []byte) [][]byte {
	if userOf(req) == aaa.ServerCheckUser {
		return nil
	}
	return answerWith(CodeAccessAccept, downTestSecret)(req)
}

// logins answers the requests server received, without the checks.
func logins(server *scriptedServer) [][]byte {
	var found [][]byte
	for _, req := range server.received() {
		if userOf(req) != aaa.ServerCheckUser {
			found = append(found, req)
		}
	}
	return found
}

func newDownPair(t *testing.T) *downPair {
	t.Helper()
	p := &downPair{firstAnswers: make(chan uint8, 1)}
	p.first = newScriptedServer(t, func(req []byte) [][]byte {
		select {
		case code := <-p.firstAnswers:
			p.firstAnswers <- code
			return answerWith(code, downTestSecret)(req)
		default:
			return nil
		}
	})
	p.second = newScriptedServer(t, answerWith(CodeAccessAccept, downTestSecret))
	p.client, p.clock = downTestClient(t, 1, p.first.addr, p.second.addr)
	return p
}

func downTestClient(t *testing.T, retries int, addresses ...string) (*Client, *sim.FakeClock) {
	t.Helper()
	clock := sim.NewFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	servers := make([]Server, len(addresses))
	for i, address := range addresses {
		servers[i] = Server{Address: address, SharedKey: downTestSecret}
	}
	client, err := NewClient(ClientConfig{
		Servers: servers, Timeout: downTestTimeout, Retries: retries, Clock: clock,
		Purpose: aaa.PurposeLogin, NASIdentifier: "ze-test",
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	return client, clock
}

func markDown(client *Client, server *scriptedServer) {
	client.servers.NoteUnanswered(server.addr, client.servers.Now(), aaa.CauseNoAnswer)
}

func loginWith(t *testing.T, client *Client, choice aaa.ServerChoice) (string, error) {
	t.Helper()
	_, server, err := client.sendLogin(t.Context(), accessRequest(t, 0), choice, "")
	return server, err
}

// addressesOf answers the servers an Access-Request would ask.
func addressesOf(t *testing.T, client *Client, choice aaa.ServerChoice) []string {
	t.Helper()
	order, _ := client.route(accessRequest(t, 0), choice, "")
	addresses := make([]string, len(order))
	for i, srv := range order {
		addresses[i] = srv.Address
	}
	return addresses
}

// VALIDATES: one login that a server does not answer marks it down, and the
// next login does not ask it.
// PREVENTS: every login waiting for the whole retransmission schedule of a dead
// server, which holds the login slots of its client.
func TestUnansweredServerIsMarkedDownAndSkipped(t *testing.T) {
	p := newDownPair(t)
	server, err := loginWith(t, p.client, aaa.UpServers)
	require.NoError(t, err)
	require.Equal(t, p.second.addr, server)
	require.Len(t, logins(p.first), 1)

	for _, choice := range []aaa.ServerChoice{aaa.UpServers, aaa.AnyServer} {
		server, err = loginWith(t, p.client, choice)
		require.NoError(t, err)
		assert.Equal(t, p.second.addr, server)
	}
	assert.Len(t, logins(p.first), 1, "a server that is down is not asked before one that answers")
}

// VALIDATES: a login that got no answer does not mark a server down that
// answered another login after the first one began.
// PREVENTS: one old request taking a server that answers from every login.
func TestUnansweredLoginOlderThanAnAnswerMarksNothing(t *testing.T) {
	server := newScriptedServer(t, func(req []byte) [][]byte {
		if userOf(req) == "slow" {
			return nil
		}
		return answerWith(CodeAccessAccept, downTestSecret)(req)
	})
	client, clock := downTestClient(t, 1, server.addr)
	slow := accessRequest(t, 0)
	slow.Attrs = []Attr{{Type: AttrUserName, Value: []byte("slow")}}
	ended := make(chan error, 1)
	go func() {
		_, _, err := client.sendLogin(t.Context(), slow, aaa.UpServers, "")
		ended <- err
	}()
	require.Eventually(t, func() bool { return len(server.received()) == 1 }, downTestWait, time.Millisecond)
	clock.Add(time.Second)
	client.servers.NoteAnswered(server.addr) // what another login's reply records

	require.ErrorIs(t, <-ended, errServerSilent)
	assert.Len(t, addressesOf(t, client, aaa.UpServers), 1)
	assert.Len(t, server.received(), 1, "a server that is up is not checked")
}

// VALIDATES: a server that answers everybody but one name is back in use after
// one check, with no step of the clock.
// PREVENTS: one login for a proxied realm nobody answers taking the server from
// everybody for 30 seconds.
func TestHealthyServerIsBackAtOnce(t *testing.T) {
	server := newScriptedServer(t, func(req []byte) [][]byte {
		if userOf(req) == "alice" {
			return nil
		}
		return answerWith(CodeAccessReject, downTestSecret)(req)
	})
	client, _ := downTestClient(t, 1, server.addr)
	_, err := loginWith(t, client, aaa.UpServers)
	require.ErrorIs(t, err, errServerSilent)
	require.Eventually(t, func() bool {
		return len(addressesOf(t, client, aaa.UpServers)) == 1
	}, downTestWait, time.Millisecond)
	assert.Len(t, logins(server), 1)
	assert.Len(t, server.received(), 2, "one check brought the server back")
}

// VALIDATES: SendToServers, which subscriber logins use, does not ask a server
// that is down while another one answers.
// PREVENTS: every subscriber session waiting for a dead server.
func TestSendToServersSkipsServerThatIsDown(t *testing.T) {
	p := newDownPair(t)
	for answered := 1; answered <= 2; answered++ {
		reply, err := p.client.SendToServers(t.Context(), accessRequest(t, 0))
		require.NoError(t, err)
		require.Equal(t, uint8(CodeAccessAccept), reply.Code)
		assert.Len(t, p.second.received(), answered)
		assert.Len(t, logins(p.first), 1, "only the first request asks the silent server")
	}
}

// VALIDATES: SendToServers still asks the only server while that server is down.
// PREVENTS: a subscriber refused with no server asked. A subscriber login has no
// other method to fall back to.
func TestSendToServersAsksOnlyServerWhileDown(t *testing.T) {
	only := newScriptedServer(t, noAnswer)
	client, _ := downTestClient(t, 1, only.addr)
	for asked := 1; asked <= 2; asked++ {
		_, err := client.SendToServers(t.Context(), accessRequest(t, 0))
		require.ErrorIs(t, err, errServerSilent)
		require.Len(t, logins(only), asked)
		require.Empty(t, addressesOf(t, client, aaa.UpServers), "the server is down")
	}
}

// VALIDATES: with every server down, a login that has another method gets
// aaa.ErrServerDown with no request sent, and one that has none still asks the
// servers in the configured order.
// PREVENTS: a login that waits before the local password is tried, and a login
// refused with no server asked.
func TestAllServersDown(t *testing.T) {
	first := newScriptedServer(t, noAnswer)
	second := newScriptedServer(t, noAnswer)
	client, _ := downTestClient(t, 1, first.addr, second.addr)
	_, err := loginWith(t, client, aaa.UpServers)
	require.ErrorIs(t, err, errServerSilent)
	require.NotErrorIs(t, err, aaa.ErrServerDown, "both servers were asked")

	_, err = loginWith(t, client, aaa.UpServers)
	require.ErrorIs(t, err, aaa.ErrServerDown)
	assert.ErrorContains(t, err, first.addr)
	assert.ErrorContains(t, err, second.addr)
	assert.Len(t, logins(first), 1)
	assert.Len(t, logins(second), 1)

	assert.Equal(t, []string{first.addr, second.addr}, addressesOf(t, client, aaa.AnyServer))
	_, err = loginWith(t, client, aaa.AnyServer)
	require.ErrorIs(t, err, errServerSilent)
	assert.Len(t, logins(first), 2)
	assert.Len(t, logins(second), 2)
}

// VALIDATES: when the second round of a login asks the servers the first round
// left out, it does not ask again the one that was silent in the first. The
// login here is a CHAP login.
// PREVENTS: a login that waits twice for one dead server, and a second round
// that loses the credential.
func TestSecondRoundAsksOnlyServersLeftOut(t *testing.T) {
	silent := newScriptedServer(t, noAnswer)
	left := newScriptedServer(t, loginsOnly)
	client, _ := downTestClient(t, 1, silent.addr, left.addr)
	markDown(client, left)
	login := newRadiusAuthenticator(client, ExtractedConfig{
		AuthMethod: AuthMethodCHAP, DefaultProfiles: []string{"admin"},
	}, "ze-test", nil)
	chain := &aaa.ChainAuthenticator{Backends: []aaa.Authenticator{login}}

	result, err := chain.Authenticate(aaa.AuthRequest{Username: "alice", Password: "Hello"})
	require.NoError(t, err)
	assert.True(t, result.Authenticated)
	assert.Len(t, logins(silent), 1, "the first round already waited for this server")
	asked := logins(left)
	require.Len(t, asked, 1)
	request, err := Decode(asked[0])
	require.NoError(t, err)
	assert.NotEmpty(t, request.FindAttr(AttrCHAPPassword))
	assert.Empty(t, request.FindAttr(AttrUserPassword))
}

// VALIDATES: the time the first round spent is taken from the second round, and
// a login with no time left sends nothing.
// PREVENTS: one login that holds its slot for two whole budgets.
func TestLoginRoundsShareOneBudget(t *testing.T) {
	server := newScriptedServer(t, noAnswer)
	client, _ := downTestClient(t, 1, server.addr)
	login := newRadiusAuthenticator(client, ExtractedConfig{AuthMethod: AuthMethodPAP}, "ze-test", nil)
	request := aaa.AuthRequest{Username: "alice", Password: "Hello"}

	first, second := aaa.LoginRounds()
	_, err := login.AuthenticateWith(request, first)
	require.ErrorIs(t, err, errServerSilent)
	assert.LessOrEqual(t, second.Remaining(login.budget), login.budget-downTestTimeout)

	spent, _ := aaa.LoginRounds()
	client.servers.NoteAnswered(server.addr)
	asked := len(logins(server))
	spent.NoteSpent(login.budget)
	_, err = login.AuthenticateWith(request, spent)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Len(t, logins(server), asked)
	assert.Len(t, addressesOf(t, client, aaa.UpServers), 1, "a login with no time left says nothing about the server")
}

// VALIDATES: the check asks a server that is down as the user no operator has,
// with a new password each time, and an Access-Accept and an Access-Reject alike
// return it to its place: it is first again, and the next login reaches it.
// PREVENTS: a server that stays out of use after it is back, a rejection read as
// an outage, and a password an observer could learn.
func TestServerCheckReturnsServerToUse(t *testing.T) {
	for _, code := range []uint8{CodeAccessAccept, CodeAccessReject} {
		p := newDownPair(t)
		_, err := loginWith(t, p.client, aaa.UpServers)
		require.NoError(t, err)
		require.True(t, p.clock.AwaitTimers(1, downTestWait), "the first check failed and the next one waits")
		require.Equal(t, []string{p.second.addr}, addressesOf(t, p.client, aaa.UpServers))

		p.firstAnswers <- code
		p.clock.Add(aaa.ServerCheckInterval)
		require.Eventually(t, func() bool {
			return len(addressesOf(t, p.client, aaa.UpServers)) == 2
		}, downTestWait, time.Millisecond)

		requests := p.first.received()
		require.Len(t, requests, 3, "the login and two checks")
		var passwords []string
		for _, request := range requests[1:] {
			check, err := Decode(request)
			require.NoError(t, err)
			assert.Equal(t, uint8(CodeAccessRequest), check.Code)
			assert.Equal(t, aaa.ServerCheckUser, string(check.FindAttr(AttrUserName)))
			assert.Equal(t, "ze-test", string(check.FindAttr(AttrNASIdentifier)))
			passwords = append(passwords, passwordStart(t, check))
		}
		assert.NotEqual(t, passwords[0], passwords[1])

		assert.Equal(t, []string{p.first.addr, p.second.addr}, addressesOf(t, p.client, aaa.UpServers))
		server, err := loginWith(t, p.client, aaa.UpServers)
		require.NoError(t, err)
		assert.Equal(t, p.first.addr, server)
		assert.Len(t, logins(p.first), 2)
		assert.Len(t, p.second.received(), 1, "only the login during the outage reached the second server")
	}
}

// passwordStart reveals the first 16 octets of a request's User-Password. RFC
// 2865 Section 5.2 hides them by XOR with a block that depends on the secret and
// the Request Authenticator, and hiding 16 zero octets gives that block.
func passwordStart(t *testing.T, request *Packet) string {
	t.Helper()
	hidden := request.FindAttr(AttrUserPassword)
	block, err := EncodeUserPassword(make([]byte, AuthenticatorLen), downTestSecret, request.Authenticator)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(hidden), AuthenticatorLen)
	require.GreaterOrEqual(t, len(block), AuthenticatorLen)
	start := make([]byte, AuthenticatorLen)
	for i := range start {
		start[i] = hidden[i] ^ block[i]
	}
	return string(start)
}

// VALIDATES: a reply under another shared secret and an unsigned one are no
// answer: each marks the server down for a login, a check does not take it
// either, and the state names what to check. No secret is in it.
// PREVENTS: a forged reply that returns a dead server to use, and an operator
// who looks for a dead server when the secret is wrong.
func TestUnusableReplyIsNoAnswer(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer func(req []byte) [][]byte
		cause  string
	}{
		{"wrong secret", answerWith(CodeAccessAccept, []byte("another-secret")), "do not pass verification"},
		{"unsigned", func(req []byte) [][]byte {
			return [][]byte{unsignedAnswer(CodeAccessAccept, req, downTestSecret)}
		}, "carry no Message-Authenticator"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newScriptedServer(t, tc.answer)
			client, clock := downTestClient(t, 1, server.addr)
			_, err := loginWith(t, client, aaa.UpServers)
			require.Error(t, err)
			for checks := 1; checks <= 2; checks++ {
				require.True(t, clock.AwaitTimers(1, downTestWait), "the failed check arms the next one")
				assert.Len(t, server.received(), 1+checks)
				assert.Empty(t, addressesOf(t, client, aaa.UpServers))
				states := aaa.ServerStates()
				require.Len(t, states, 1)
				assert.Contains(t, states[0].Cause, tc.cause)
				assert.Contains(t, states[0].Cause, "shared secret")
				assert.Contains(t, states[0].Cause, "require-message-authenticator")
				assert.NotContains(t, states[0].Cause, string(downTestSecret))
				if checks == 1 {
					clock.Add(aaa.ServerCheckInterval)
					require.Eventually(t, func() bool { return len(server.received()) == 3 }, downTestWait, time.Millisecond)
				}
			}
		})
	}
}

// VALIDATES: a server given as a host name whose lookup hangs is marked down
// when the login's time ends, with that cause.
// PREVENTS: a DNS outage that costs every subscriber login its whole time.
func TestHungLookupMarksServerDown(t *testing.T) {
	restoreDNS := network.RegisterDNSClient(network.DNSClientFunc(func(ctx context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		<-ctx.Done()
		return nil, 0, "", ctx.Err()
	}))
	// Registered before the client's cleanup, so it runs after the workers ended.
	t.Cleanup(restoreDNS)
	client, _ := downTestClient(t, 1, "radius.invalid:1812")

	ctx, cancel := context.WithTimeout(t.Context(), 2*downTestTimeout)
	defer cancel()
	_, _, err := client.sendLogin(ctx, accessRequest(t, 0), aaa.UpServers, "")
	require.ErrorIs(t, err, errServerSilent)
	assert.Empty(t, addressesOf(t, client, aaa.UpServers))
	states := aaa.ServerStates()
	require.Len(t, states, 1)
	assert.Equal(t, "its host name did not resolve in time", states[0].Cause)
}

// VALIDATES: a login whose caller gives up, and one whose time ends inside the
// first wait, mark nothing. One whose time ends after a whole wait marks the
// server down.
// PREVENTS: an operator who closes the terminal taking a server out of use, and
// a schedule longer than the login's time that never marks a dead server.
func TestEndedLoginMarksOnlyAfterAWholeWait(t *testing.T) {
	server := newScriptedServer(t, noAnswer)
	client, _ := downTestClient(t, 3, server.addr)

	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, err := client.sendLogin(canceled, accessRequest(t, 0), aaa.UpServers, "")
	require.ErrorIs(t, err, context.Canceled)
	require.Len(t, addressesOf(t, client, aaa.UpServers), 1)

	short, cancelShort := context.WithTimeout(t.Context(), downTestTimeout/4)
	defer cancelShort()
	_, _, err = client.sendLogin(short, accessRequest(t, 0), aaa.UpServers, "")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Len(t, addressesOf(t, client, aaa.UpServers), 1)

	long, cancelLong := context.WithTimeout(t.Context(), 2*downTestTimeout)
	defer cancelLong()
	_, _, err = client.sendLogin(long, accessRequest(t, 0), aaa.UpServers, "")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Empty(t, addressesOf(t, client, aaa.UpServers))
}

// VALIDATES: a request that continues a conversation goes to the server that
// sent the State attribute and to no other, even while that server is down. Its
// answer returns the server to its place, and the next login reaches it.
// PREVENTS: a State attribute sent to a server that did not issue it.
func TestStateGoesToTheServerThatSentIt(t *testing.T) {
	p := newDownPair(t)
	markDown(p.client, p.first)
	require.True(t, p.clock.AwaitTimers(1, downTestWait), "the first check failed")
	p.firstAnswers <- CodeAccessAccept
	request := accessRequest(t, 0)
	request.Attrs = append(request.Attrs, Attr{Type: AttrState, Value: []byte("s")})
	_, server, err := p.client.sendLogin(t.Context(), request, aaa.UpServers, p.first.addr)
	require.NoError(t, err)
	assert.Equal(t, p.first.addr, server)
	assert.Empty(t, p.second.received())
	assert.Equal(t, []string{p.first.addr, p.second.addr}, addressesOf(t, p.client, aaa.UpServers),
		"a login's answer returns the server to its place at once")

	server, err = loginWith(t, p.client, aaa.UpServers)
	require.NoError(t, err)
	assert.Equal(t, p.first.addr, server)
	assert.Len(t, logins(p.first), 2)
	assert.Empty(t, p.second.received())
}

// VALIDATES: an EAP login stays with the server that sent the challenge when the
// server configured before it returns to use between two rounds. RFC 2865
// Section 5.24 says State "MUST be sent unmodified from the client to the server
// in the new Access-Request reply to that challenge".
// PREVENTS: a State attribute sent to a server that did not issue it.
func TestEAPLoginKeepsToServerThatSentChallenge(t *testing.T) {
	first := newScriptedServer(t, noAnswer)
	session, err := eap.NewSession(eap.TypeMSCHAPv2, eap.MethodConfig{Password: "Hello"})
	require.NoError(t, err)
	conversation := &eapMockServer{acceptWith: CodeAccessAccept}
	profile := []Attr{{Type: AttrFilterID, Value: []byte("admin")}}

	// The second server returns the first one to use before it sends its first
	// challenge, so the next round already finds both servers up.
	recovering := make(chan *Client, 1)
	second := newScriptedServer(t, func(req []byte) [][]byte {
		select {
		case client := <-recovering:
			client.servers.NoteAnswered(first.addr)
		default: // a later round: the first server is up already
		}
		return [][]byte{conversation.answer(t, req, downTestSecret, session, profile)}
	})

	client, _ := downTestClient(t, 1, first.addr, second.addr)
	markDown(client, first)
	recovering <- client
	login := newRadiusAuthenticator(client, ExtractedConfig{AuthMethod: AuthMethodEAPMSCHAPv2}, "ze-test", nil)
	result, err := login.AuthenticateWith(aaa.AuthRequest{Username: "alice", Password: "Hello"}, aaa.UpServers)
	require.NoError(t, err)
	assert.True(t, result.Authenticated)

	assert.Empty(t, logins(first), "the first server did not send the challenge")
	assert.Len(t, second.received(), 3, "the identity and the answers to two challenges")
	assert.Equal(t, [][]byte{{'z', 'e', 0, 0xa5}, {'z', 'e', 1, 0xa5}}, conversation.states())
	assert.Equal(t, []string{first.addr, second.addr}, addressesOf(t, client, aaa.UpServers),
		"the first server is up, so only the challenge kept the login away from it")
}

// VALIDATES: an Accounting-Request follows the configured order while the first
// server is down.
// PREVENTS: the state of the authentication service moving accounting records to
// another server.
func TestAccountingIgnoresServersDown(t *testing.T) {
	p := newDownPair(t)
	markDown(p.client, p.first)
	order, skipped := p.client.route(&Packet{Code: CodeAccountingReq}, aaa.AnyServer, "")
	require.Len(t, order, 2)
	assert.Equal(t, p.first.addr, order[0].Address)
	assert.Empty(t, skipped)
}

// VALIDATES: Close ends a check that waits for a server, and returns.
// PREVENTS: a reload that waits for a dead server's whole schedule.
func TestCloseEndsServerCheck(t *testing.T) {
	server := newScriptedServer(t, noAnswer)
	client, _ := downTestClient(t, 12, server.addr)
	markDown(client, server)
	require.Eventually(t, func() bool { return len(server.received()) > 0 }, downTestWait, time.Millisecond)

	closed := make(chan error, 1)
	go func() { closed <- client.Close() }()
	select {
	case err := <-closed:
		require.NoError(t, err)
	case <-time.After(downTestWait):
		require.FailNow(t, "Close waits for the check")
	}
}
