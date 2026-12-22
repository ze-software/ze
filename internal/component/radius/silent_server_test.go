// Design: docs/architecture/aaa-tacacs.md -- RADIUS server order while a server does not answer
// Related: silent_server.go -- serverOrder, noteAnswer

package radius

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const silentTestTimeout = 100 * time.Millisecond

// silentPair answers a client of two servers. The first answers nothing until
// answers is set, and the second always accepts.
func silentPair(t *testing.T) (client *Client, first, second *scriptedServer, answers chan struct{}) {
	t.Helper()
	secret := []byte("silent-secret")
	accept := func(req []byte) [][]byte {
		return [][]byte{buildReplyResponse(CodeAccessAccept, req, secret, nil)}
	}
	answers = make(chan struct{})
	first = newScriptedServer(t, func(req []byte) [][]byte {
		select {
		case <-answers:
			return accept(req)
		default:
			return nil
		}
	})
	second = newScriptedServer(t, accept)
	client, _ = blastClient(t, []Server{
		{Address: first.addr, SharedKey: secret},
		{Address: second.addr, SharedKey: secret},
	}, silentTestTimeout, 1)
	return client, first, second, answers
}

func sendLogin(t *testing.T, client *Client) {
	t.Helper()
	resp, err := client.SendToServers(t.Context(), accessRequest(t, 0))
	require.NoError(t, err)
	require.Equal(t, uint8(CodeAccessAccept), resp.Code)
}

// expireSilence ends the time every silent server is tried last.
func expireSilence(client *Client) {
	client.mu.Lock()
	defer client.mu.Unlock()
	for server := range client.silentUntil {
		client.silentUntil[server] = time.Now().Add(-time.Second)
	}
}

// TestSilentServerIsTriedLast logs in again after the first server answered
// nothing.
//
// VALIDATES: the second login goes to the server that answers and does not ask
// the silent one, and the silent one is asked again once its time ended.
// PREVENTS: every login waiting for the whole retransmission schedule of a dead
// server, which holds the login slots of its client.
func TestSilentServerIsTriedLast(t *testing.T) {
	client, first, second, answers := silentPair(t)
	sendLogin(t, client)
	require.Len(t, first.received(), 1)
	require.Len(t, second.received(), 1)

	sendLogin(t, client)
	assert.Len(t, first.received(), 1, "a silent server is not asked before one that answers")
	assert.Len(t, second.received(), 2)

	close(answers)
	expireSilence(client)
	sendLogin(t, client)
	assert.Len(t, first.received(), 2, "the server is asked again once its time ended")
	assert.Len(t, second.received(), 2)

	sendLogin(t, client)
	assert.Len(t, first.received(), 3, "a server that answered is back in its place")
}

// TestExpiredSilenceIsProbedByOneLogin orders the servers for two logins once
// the time of the silent server ended.
//
// VALIDATES: one login asks the server again and the next keeps it last. A
// request that carries a State attribute never makes that probe.
// PREVENTS: all the logins of a moment waiting for a server that is still dead,
// and a State attribute sent to a server that did not issue it.
func TestExpiredSilenceIsProbedByOneLogin(t *testing.T) {
	client, first, second, _ := silentPair(t)
	sendLogin(t, client)
	expireSilence(client)

	continued := accessRequest(t, 0)
	continued.Attrs = append(continued.Attrs, Attr{Type: AttrState, Value: []byte("s")})
	assert.Equal(t, second.addr, client.serverOrder(continued)[0].Address)
	assert.Equal(t, first.addr, client.serverOrder(accessRequest(t, 0))[0].Address)
	assert.Equal(t, second.addr, client.serverOrder(accessRequest(t, 0))[0].Address)
}

// TestSilentServersAreNeverSkipped asks a client whose only server answered
// nothing, and one whose servers are all silent.
//
// VALIDATES: the only server is asked by every login, and servers that are all
// silent keep the configured order.
// PREVENTS: a login refused, or handed to the local user list, with no server
// asked.
func TestSilentServersAreNeverSkipped(t *testing.T) {
	secret := []byte("silent-secret")
	only := newScriptedServer(t, func([]byte) [][]byte { return nil })
	client, _ := blastClient(t, []Server{{Address: only.addr, SharedKey: secret}}, silentTestTimeout, 1)
	for asked := 1; asked <= 2; asked++ {
		_, err := client.SendToServers(t.Context(), accessRequest(t, 0))
		require.ErrorIs(t, err, errServerSilent)
		require.Len(t, only.received(), asked)
	}

	pair, first, second, _ := silentPair(t)
	pair.noteAnswer(first.addr, errServerSilent)
	pair.noteAnswer(second.addr, errServerSilent)
	order := pair.serverOrder(accessRequest(t, 0))
	require.Len(t, order, 2)
	assert.Equal(t, first.addr, order[0].Address)
	assert.Equal(t, second.addr, order[1].Address)
}

// TestAccountingKeepsTheConfiguredOrder orders an Accounting-Request while the
// first server is marked silent.
//
// VALIDATES: only an Access-Request is reordered.
// PREVENTS: a silent authentication server moving accounting records to another
// server.
func TestAccountingKeepsTheConfiguredOrder(t *testing.T) {
	client, first, _, _ := silentPair(t)
	client.noteAnswer(first.addr, errServerSilent)
	order := client.serverOrder(&Packet{Code: CodeAccountingReq})
	require.Len(t, order, 2)
	assert.Equal(t, first.addr, order[0].Address)
}
