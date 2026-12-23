// Design: docs/architecture/aaa-tacacs.md -- RADIUS servers that do not answer
// Related: silent_server.go -- responseWaiter.silence and downCause, which word the cause
// Related: server_down_test.go -- the client on a fake clock

package radius

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/test/sim"
)

// malformedTestTimeout is how long the client waits for a usable answer. Ze
// discards a malformed one and waits on, so the login and the check each last
// this long. The answer must arrive before then on a busy machine.
const malformedTestTimeout = time.Second

// VALIDATES: a request that got both a malformed answer and an unsigned one
// names the malformed one, and an unsigned one alone is still named.
// PREVENTS: a host without the shared secret hiding the fault of the server
// behind an unsigned answer, which Ze discards before it checks who sent it.
func TestMalformedAnswerIsNamedBeforeAnUnsignedOne(t *testing.T) {
	server := Server{Address: "192.0.2.7:1812", ConfigPath: "system authentication radius server 192.0.2.7"}
	waiter := &responseWaiter{}
	waiter.unsignedDiscarded.Store(true)
	require.ErrorIs(t, waiter.silence(server), ErrUnsignedResponse)
	waiter.malformed.Store(true)
	require.ErrorIs(t, waiter.silence(server), errReplyMalformed)
}

// malformedAnswer answers req with an Access-Accept whose Response Authenticator
// is right and whose one attribute gives a Length of 1, which is no attribute.
func malformedAnswer(req []byte) [][]byte {
	attrs := []byte{AttrFramedIPAddress, 1}
	answer := make([]byte, HeaderLen+len(attrs))
	answer[0], answer[1] = CodeAccessAccept, req[1]
	binary.BigEndian.PutUint16(answer[2:4], uint16(len(answer)))
	copy(answer[HeaderLen:], attrs)
	var requestAuth [AuthenticatorLen]byte
	copy(requestAuth[:], req[4:4+AuthenticatorLen])
	auth := ResponseAuthenticator(answer[0], answer[1], uint16(len(answer)), requestAuth, attrs, downTestSecret)
	copy(answer[4:4+AuthenticatorLen], auth[:])
	return [][]byte{answer}
}

// VALIDATES: a server whose answers do not decode is marked down, and its state
// and the login's error say the answers are malformed.
// PREVENTS: a cause that sends the operator to the network or to the shared
// secret, which are both in order.
func TestMalformedAnswerNamesItsCause(t *testing.T) {
	server := newScriptedServer(t, malformedAnswer)
	clock := sim.NewFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	client, err := NewClient(ClientConfig{
		Servers: []Server{{Address: server.addr, SharedKey: downTestSecret}}, Timeout: malformedTestTimeout, Retries: 1,
		Clock: clock, Purpose: aaa.PurposeLogin, NASIdentifier: "ze-test",
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	_, err = loginWith(t, client, aaa.UpServers)
	require.ErrorIs(t, err, errServerSilent)
	assert.Contains(t, err.Error(), "malformed")
	require.True(t, clock.AwaitTimers(1, downTestWait), "the failed check arms the next one")
	assert.Empty(t, addressesOf(t, client, aaa.UpServers), "the server is still in use")
	states := aaa.ServerStates()
	require.Len(t, states, 1)
	assert.Contains(t, states[0].Cause, "malformed")
	assert.NotContains(t, states[0].Cause, "shared secret")
	assert.NotEqual(t, aaa.CauseNoAnswer, states[0].Cause)
}
