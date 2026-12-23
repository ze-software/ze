// Design: docs/architecture/aaa-tacacs.md -- RADIUS server order while a server does not answer
// Related: silent_server.go -- route, noteResult, checkServer
// Related: server_down_test.go -- the fixtures, and the rest of the server state
//
// These tests follow one outage through SendToServers, with every request on
// the wire. server_down_test.go covers these neighbors of them:
//   - the only server is asked by every request while it is down:
//     TestSendToServersAsksOnlyServerWhileDown
//   - two servers that are down and stay silent are both asked, in the
//     configured order: TestAllServersDown
//   - a State attribute stays with its server when an earlier one is up again:
//     TestEAPLoginKeepsToServerThatSentChallenge

package radius

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
)

// sendAccepted sends one Access-Request the way a subscriber login does, and
// requires that a server accepts it.
func sendAccepted(t *testing.T, client *Client) {
	t.Helper()
	resp, err := client.SendToServers(t.Context(), accessRequest(t, 0))
	require.NoError(t, err)
	require.Equal(t, uint8(CodeAccessAccept), resp.Code)
}

// TestSilentServerIsTriedLast follows a server from its first silence until it
// is back in its place.
//
// VALIDATES: the server that did not answer moves behind the one that does, no
// login asks it while its checks fail, and it is first again once a check is
// answered.
// PREVENTS: every login waiting for the whole retransmission schedule of a dead
// server, which holds the login slots of its client.
func TestSilentServerIsTriedLast(t *testing.T) {
	p := newDownPair(t)
	sendAccepted(t, p.client)
	require.Len(t, logins(p.first), 1)
	require.Len(t, p.second.received(), 1)

	sendAccepted(t, p.client)
	assert.Len(t, logins(p.first), 1, "a silent server is not asked before one that answers")
	assert.Len(t, p.second.received(), 2)
	assert.Equal(t, []string{p.second.addr, p.first.addr}, addressesOf(t, p.client, aaa.AnyServer),
		"the silent server is tried last, and is not left out")

	require.True(t, p.clock.AwaitTimers(1, downTestWait), "the first check failed and the next one waits")
	p.firstAnswers <- CodeAccessAccept
	p.clock.Add(aaa.ServerCheckInterval)
	require.Eventually(t, func() bool {
		return len(addressesOf(t, p.client, aaa.UpServers)) == 2
	}, downTestWait, time.Millisecond)
	assert.Len(t, logins(p.first), 1, "the check found the server, and no login waited for it")

	for asked := 2; asked <= 3; asked++ {
		sendAccepted(t, p.client)
		assert.Len(t, logins(p.first), asked, "a server that answered is back in its place")
		assert.Len(t, p.second.received(), 2)
	}
}

// TestOnlyTheCheckAsksServerThatIsDown sends several logins in each of two
// check intervals of a server that stays dead.
//
// VALIDATES: the end of an interval sends the server one check and no login.
// PREVENTS: a login that waits for a server that is still dead because some
// time passed, and checks that grow with the number of logins.
func TestOnlyTheCheckAsksServerThatIsDown(t *testing.T) {
	p := newDownPair(t)
	markDown(p.client, p.first)
	answered := 0
	for checks := 1; checks <= 2; checks++ {
		require.True(t, p.clock.AwaitTimers(1, downTestWait), "the check failed and the next one waits")
		for range 3 {
			sendAccepted(t, p.client)
			answered++
		}
		assert.Empty(t, logins(p.first))
		assert.Len(t, p.first.received(), checks, "one check for each interval")
		assert.Len(t, p.second.received(), answered)

		p.clock.Add(aaa.ServerCheckInterval)
		require.Eventually(t, func() bool {
			return len(p.first.received()) == checks+1
		}, downTestWait, time.Millisecond)
	}
}

// TestContinuedLoginIsNotSentToAnotherServer sends a request that carries a
// State attribute, and the server that issued it no longer answers.
//
// VALIDATES: the request fails. The other server is up and does not get it.
// PREVENTS: a State attribute sent to a server that did not issue it.
func TestContinuedLoginIsNotSentToAnotherServer(t *testing.T) {
	p := newDownPair(t)
	continued := accessRequest(t, 0)
	continued.Attrs = append(continued.Attrs, Attr{Type: AttrState, Value: []byte("s")})
	_, _, err := p.client.sendLogin(t.Context(), continued, aaa.AnyServer, p.first.addr)
	require.ErrorIs(t, err, errServerSilent)
	assert.Len(t, logins(p.first), 1)
	assert.Empty(t, p.second.received())
}

// TestSilentServersAreNeverSkipped sends a request while both servers are
// marked down, and the second one answers again.
//
// VALIDATES: the servers are asked in the configured order, and the answer of a
// server that was marked down is used.
// PREVENTS: a login refused, or handed to the local user list, with no server
// asked.
func TestSilentServersAreNeverSkipped(t *testing.T) {
	first := newScriptedServer(t, noAnswer)
	second := newScriptedServer(t, loginsOnly)
	client, _ := downTestClient(t, 1, first.addr, second.addr)
	markDown(client, first)
	markDown(client, second)
	require.Empty(t, addressesOf(t, client, aaa.UpServers), "both servers are down")

	sendAccepted(t, client)
	assert.Len(t, logins(first), 1, "the first server is asked before the second one answers")
	assert.Len(t, logins(second), 1)
}

// TestAccountingKeepsTheConfiguredOrder sends an Accounting-Request to a server
// that does not answer it, then another one while that server is marked down.
//
// VALIDATES: an unanswered Accounting-Request marks no server down, and only an
// Access-Request is reordered.
// PREVENTS: a silent authentication server moving accounting records to another
// server, and a lost accounting record taking a server from the logins.
func TestAccountingKeepsTheConfiguredOrder(t *testing.T) {
	first := newScriptedServer(t, noAnswer)
	second := newScriptedServer(t, func(req []byte) [][]byte {
		return [][]byte{buildResponse(CodeAccountingResp, req, downTestSecret)}
	})
	client, _ := downTestClient(t, 1, first.addr, second.addr)
	record := func() {
		t.Helper()
		resp, err := client.SendToServers(t.Context(), &Packet{
			Code:  CodeAccountingReq,
			Attrs: []Attr{{Type: AttrAcctStatusType, Value: AttrUint32(AcctStatusStart)}},
		})
		require.NoError(t, err)
		require.Equal(t, uint8(CodeAccountingResp), resp.Code)
	}

	record()
	require.Len(t, first.received(), 1)
	require.Len(t, second.received(), 1)
	assert.Equal(t, []string{first.addr, second.addr}, addressesOf(t, client, aaa.UpServers),
		"an unanswered record says nothing about logins")

	markDown(client, first)
	record()
	assert.Len(t, logins(first), 2, "the record goes to the first server although it is down")
	assert.Len(t, second.received(), 2)
}
