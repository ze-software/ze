package reactor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/core/bgp/capability"
)

func fqdnCapabilityTLV(hostname, domain string) []byte {
	f := &capability.FQDN{Hostname: hostname, DomainName: domain}
	tlv := make([]byte, f.Len())
	f.WriteTo(tlv, 0)
	return tlv
}

// RFC requirement: DRAFT-WALTON-BGP-HOSTNAME-CAPABILITY-4-1 positive -- a peer
// OPEN carrying FQDN capability (code 73) propagates through session negotiation,
// format.NegotiatedToDecoded, and the NegotiationComplete, PeerHostname and
// PeerDomainName fields of Reactor.API().Peers(), even when Ze itself did not
// advertise code 73, and clears when the session tears down. The capability is
// used for nothing else there: a session that gets the same OPEN without code 73
// is in the same FSM state, has written the same octets, and has negotiated the
// same identity, encoding, families, message sizes and session values.
func TestReactorSessionPropagatesAndClearsPeerFQDN(t *testing.T) {
	t.Parallel()

	s, conn, sent := newCapabilityOpenSession(t, []capability.Capability{capIPv4()}, nil)

	openCaps := append([]byte{1, 4, 0, 1, 0, 1}, fqdnCapabilityTLV("spine-01", "dc1.example")...)
	require.NoError(t, s.handleOpen(openBodyWithParameters(openCaps)))
	require.Equal(t, fsm.StateOpenConfirm, s.State())
	requireOnlyKeepalive(t, conn.written()[sent:])

	neg := s.Negotiated()
	require.NotNil(t, neg)
	require.NotNil(t, neg.PeerFQDN)
	assert.Equal(t, "spine-01", neg.PeerFQDN.Hostname)
	assert.Equal(t, "dc1.example", neg.PeerFQDN.DomainName)

	// The twin differs from s in one thing: its peer's OPEN has no code 73.
	twin, twinConn, _ := newCapabilityOpenSession(t, []capability.Capability{capIPv4()}, nil)
	require.NoError(t, twin.handleOpen(openBodyWithParameters([]byte{1, 4, 0, 1, 0, 1})))
	assert.Equal(t, twin.State(), s.State(), "code 73 must not move the FSM")
	assert.Equal(t, twinConn.written(), conn.written(), "code 73 must not change what Ze sends")
	twinNeg := twin.Negotiated()
	require.NotNil(t, twinNeg)
	require.Nil(t, twinNeg.PeerFQDN)
	assert.Equal(t, twinNeg.Identity, neg.Identity)
	assert.Equal(t, twinNeg.Encoding, neg.Encoding)
	assert.Equal(t, twinNeg.Families(), neg.Families())
	assert.Equal(t, twinNeg.ExtendedMessageRecv, neg.ExtendedMessageRecv)
	assert.Equal(t, twinNeg.ExtendedMessageSend, neg.ExtendedMessageSend)
	sessionValues := *neg.Session
	require.NotNil(t, sessionValues.PeerFQDN)
	sessionValues.PeerFQDN = nil
	assert.Equal(t, *twinNeg.Session, sessionValues, "code 73 must change no session value but the name itself")

	decoded := format.NegotiatedToDecoded(neg)
	require.NotNil(t, decoded.FQDN)
	assert.Equal(t, "spine-01", decoded.FQDN.Hostname)
	assert.Equal(t, "dc1.example", decoded.FQDN.DomainName)

	// Wire the negotiated capabilities into a real Reactor peer and read its Peers() row.
	r := New(&Config{})
	p := NewPeer(s.settings)
	p.negotiated.Store(NewNegotiatedCapabilities(neg))
	r.mu.Lock()
	r.peers[s.settings.PeerKey()] = p
	r.mu.Unlock()

	api := &reactorAPIAdapter{r: r}
	peers := api.Peers()
	require.Len(t, peers, 1)
	assert.True(t, peers[0].NegotiationComplete)
	assert.Equal(t, "spine-01", peers[0].PeerHostname)
	assert.Equal(t, "dc1.example", peers[0].PeerDomainName)

	// Session teardown clears p.negotiated so stale FQDN metadata never survives disconnect.
	p.negotiated.Store(nil)
	peersAfter := api.Peers()
	require.Len(t, peersAfter, 1)
	assert.False(t, peersAfter[0].NegotiationComplete)
	assert.Empty(t, peersAfter[0].PeerHostname)
	assert.Empty(t, peersAfter[0].PeerDomainName)
}

// TestReactorSessionSanitizesHostilePeerFQDN proves that an OPEN carrying terminal
// escape sequences in code 73 still establishes the BGP session without error while
// withholding the unsafe string from operator status surfaces.
func TestReactorSessionSanitizesHostilePeerFQDN(t *testing.T) {
	t.Parallel()

	s, conn, sent := newCapabilityOpenSession(t, []capability.Capability{capIPv4()}, nil)

	openCaps := append([]byte{1, 4, 0, 1, 0, 1}, fqdnCapabilityTLV("\x1b[2Jevil", "safe.example")...)
	require.NoError(t, s.handleOpen(openBodyWithParameters(openCaps)))
	require.Equal(t, fsm.StateOpenConfirm, s.State())
	requireOnlyKeepalive(t, conn.written()[sent:])

	neg := s.Negotiated()
	require.NotNil(t, neg)
	require.NotNil(t, neg.PeerFQDN)
	assert.Empty(t, neg.PeerFQDN.Hostname, "control-char hostname must be withheld")
	assert.Equal(t, "safe.example", neg.PeerFQDN.DomainName, "valid domain half must be preserved")
}
