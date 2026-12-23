package reactor

import (
	"context"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// rfc4271Announce encodes an announce UPDATE for 10.0.0.0/24 toward an internal or
// external peer and returns the path-attribute section.
func rfc4271Announce(t *testing.T, isIBGP bool) []byte {
	t.Helper()
	buf := make([]byte, 4096)
	route := bgptypes.RouteSpec{
		Prefix:  netip.MustParsePrefix("10.0.0.0/24"),
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1")),
	}
	n := writeAnnounceUpdate(buf, 0, route, netip.Addr{}, 65001, isIBGP, true, false)
	require.Greater(t, n, message.HeaderLen+4)

	// Header(19) + WithdrawnLen(2) + AttrLen(2) then the attribute section.
	attrLen := int(buf[message.HeaderLen+2])<<8 | int(buf[message.HeaderLen+3])
	start := message.HeaderLen + 4
	require.LessOrEqual(t, start+attrLen, n)
	return buf[start : start+attrLen]
}

// rfc4271FindAttr returns the value bytes of the first attribute with the given type code,
// and whether it was present.
func rfc4271FindAttr(attrs []byte, code attribute.AttributeCode) ([]byte, bool) {
	pos := 0
	for pos+3 <= len(attrs) {
		flags := attrs[pos]
		typeCode := attribute.AttributeCode(attrs[pos+1])
		var length, hdr int
		if flags&0x10 == 0 {
			length = int(attrs[pos+2])
			hdr = 3
		} else {
			if pos+4 > len(attrs) {
				return nil, false
			}
			length = int(attrs[pos+2])<<8 | int(attrs[pos+3])
			hdr = 4
		}
		if pos+hdr+length > len(attrs) {
			return nil, false
		}
		if typeCode == code {
			return attrs[pos+hdr : pos+hdr+length], true
		}
		pos += hdr + length
	}
	return nil, false
}

// TestRFC4271LocalPrefIncludedForInternalPeers verifies LOCAL_PREF is present in an UPDATE
// built for an internal peer and absent for an external one.
//
// VALIDATES: The iBGP announce carries LOCAL_PREF (default degree of preference 100); the
// eBGP announce carries none.
//
// PREVENTS: Leaking local preference across an AS boundary, or omitting it inside the AS.
//
// RFC requirement: RFC4271-5.1.5-1 positive -- writeAnnounceUpdate writes LOCAL_PREF into
// every announce built for an internal peer
// (internal/component/bgp/reactor/reactor_wire.go, writeAnnounceUpdate).
// RFC requirement: RFC4271-5.1.5-2 negative -- the same gate is what keeps LOCAL_PREF out
// of an external peer's UPDATE, so the attribute's presence is conditional on the session
// being internal rather than unconditional (reactor_wire.go, writeAnnounceUpdate).
// RFC requirement: RFC4271-9.1.1-2 positive -- when no explicit LOCAL_PREF is provided on
// an internal announce, writeAnnounceUpdate carries the default degree of preference 100
// (internal/component/bgp/reactor/reactor_wire.go, writeAnnounceUpdate).
func TestRFC4271LocalPrefIncludedForInternalPeers(t *testing.T) {
	attrs := rfc4271Announce(t, true)
	value, ok := rfc4271FindAttr(attrs, attribute.AttrLocalPref)
	require.True(t, ok, "iBGP announce must carry LOCAL_PREF")
	require.Len(t, value, 4)
	assert.Equal(t, []byte{0x00, 0x00, 0x00, 0x64}, value, "degree of preference 100")
}

// TestRFC4271LocalPrefOmittedForExternalPeers verifies no LOCAL_PREF reaches an external
// peer.
//
// VALIDATES: The eBGP announce has no LOCAL_PREF attribute at all.
//
// PREVENTS: Advertising an internal preference value to another AS.
//
// RFC requirement: RFC4271-5.1.5-2 positive -- an announce built for an external peer
// contains no LOCAL_PREF, because the write is gated on isIBGP
// (internal/component/bgp/reactor/reactor_wire.go, writeAnnounceUpdate).
// RFC requirement: RFC4271-5.1.5-1 negative -- the SHALL-include obligation is not applied
// blindly: the same producer omits the attribute when the peer is external, so its
// presence for internal peers is a real decision (reactor_wire.go, writeAnnounceUpdate).
func TestRFC4271LocalPrefOmittedForExternalPeers(t *testing.T) {
	attrs := rfc4271Announce(t, false)
	_, ok := rfc4271FindAttr(attrs, attribute.AttrLocalPref)
	assert.False(t, ok, "eBGP announce must not carry LOCAL_PREF")

	// The mandatory attributes are still there, so the absence is specific.
	_, hasOrigin := rfc4271FindAttr(attrs, attribute.AttrOrigin)
	_, hasNextHop := rfc4271FindAttr(attrs, attribute.AttrNextHop)
	assert.True(t, hasOrigin, "ORIGIN still present")
	assert.True(t, hasNextHop, "NEXT_HOP still present")
}

// TestRFC4271ASPathUnmodifiedTowardInternalPeer verifies the local AS is not prepended when
// advertising to an internal peer.
//
// VALIDATES: The iBGP announce carries an empty AS_PATH (no local AS added).
//
// PREVENTS: Breaking iBGP loop semantics and path length by prepending inside the AS.
//
// RFC requirement: RFC4271-5.1.2-2 positive -- writeAnnounceUpdate leaves the AS_PATH
// unmodified for an internal peer: the eBGP prepend branch is not taken and the AS number
// list stays empty (internal/component/bgp/reactor/reactor_wire.go, writeAnnounceUpdate).
func TestRFC4271ASPathUnmodifiedTowardInternalPeer(t *testing.T) {
	attrs := rfc4271Announce(t, true)
	value, ok := rfc4271FindAttr(attrs, attribute.AttrASPath)
	require.True(t, ok, "AS_PATH is well-known mandatory and must be present")
	assert.Empty(t, value, "AS_PATH toward an internal peer is not modified (stays empty)")
}

// TestRFC4271ASPathPrependedTowardExternalPeer verifies the no-modify rule for internal
// peers is a real branch, not an implementation that never prepends.
//
// VALIDATES: The eBGP announce carries an AS_SEQUENCE holding the local AS 65001.
//
// PREVENTS: Reading the empty iBGP AS_PATH as "AS_PATH is never written".
//
// RFC requirement: RFC4271-5.1.2-2 negative -- the same producer does modify the AS_PATH
// when the peer is external, prepending the local AS, so the internal-peer no-modify rule
// is a deliberate branch (internal/component/bgp/reactor/reactor_wire.go, writeAnnounceUpdate).
func TestRFC4271ASPathPrependedTowardExternalPeer(t *testing.T) {
	attrs := rfc4271Announce(t, false)
	value, ok := rfc4271FindAttr(attrs, attribute.AttrASPath)
	require.True(t, ok)
	require.NotEmpty(t, value, "eBGP AS_PATH must carry the local AS")
	// Segment: type(1) length(1) then 4-octet ASNs (asn4 negotiated).
	require.GreaterOrEqual(t, len(value), 6)
	assert.Equal(t, byte(2), value[0], "AS_SEQUENCE")
	assert.Equal(t, byte(1), value[1], "one AS number")
	assert.Equal(t, []byte{0x00, 0x00, 0xFD, 0xE9}, value[2:6], "local AS 65001")
}

// TestRFC4271NegotiatedHoldTimeDrivesTimers verifies the negotiated hold time, not the
// locally configured one, is what the session's timers run on.
//
// VALIDATES: With a local 90s and a peer 30s proposal the negotiated value is 30s and the
// hold timer is set to 30s.
//
// PREVENTS: Running the hold timer on the local proposal and tearing down a healthy peer.
//
// RFC requirement: RFC4271-6.2-2 positive -- negotiateWith stores the negotiated hold time
// and installs exactly that value into the session timers
// (internal/component/bgp/reactor/session_negotiate.go, Session.publishNegotiation).
func TestRFC4271NegotiatedHoldTimeDrivesTimers(t *testing.T) {
	s := newNegotiateSession(90*time.Second, 30*time.Second)
	s.negotiateWith(nil, nil)

	neg := s.Negotiated()
	require.NotNil(t, neg)
	assert.Equal(t, uint16(30), neg.HoldTime)
	assert.Equal(t, 30*time.Second, s.timers.HoldTime(), "timers run on the negotiated value")
}

// TestRFC4271LocalHoldTimeNotUsedWhenPeerProposesSmaller verifies the configured value is
// not what reaches the timers when the peer proposes less.
//
// VALIDATES: A local 90s configuration never appears in the negotiated value or the timer
// when the peer proposed 30s; and a sub-3s negotiation is floored at 3s rather than used.
//
// PREVENTS: Silently ignoring the peer's proposal, or accepting an illegal 1s/2s value.
//
// RFC requirement: RFC4271-6.2-2 negative -- the locally configured hold time is discarded
// when it is not the smaller of the two, and an out-of-range result is floored rather than
// installed verbatim
// (internal/component/bgp/reactor/session_negotiate.go, Session.publishNegotiation).
func TestRFC4271LocalHoldTimeNotUsedWhenPeerProposesSmaller(t *testing.T) {
	s := newNegotiateSession(90*time.Second, 30*time.Second)
	s.negotiateWith(nil, nil)
	assert.NotEqual(t, 90*time.Second, s.timers.HoldTime(), "local proposal must not win")

	floored := newNegotiateSession(1*time.Second, 2*time.Second)
	floored.negotiateWith(nil, nil)
	assert.Equal(t, 3*time.Second, floored.timers.HoldTime(),
		"an illegal sub-3s negotiation is floored, never installed as-is")
}

// TestRFC4271SeparateFSMPerPeer verifies each configured peer gets its own state machine.
//
// VALIDATES: Two sessions built from two peer settings hold distinct FSMs whose states
// move independently.
//
// PREVENTS: One peer's transition dragging another peer's session with it.
//
// RFC requirement: RFC4271-8.2.1-1 positive -- NewSession constructs a fresh fsm.FSM and
// a fresh timer set for each peer, so per-peer state is not shared
// (internal/component/bgp/reactor/session.go, NewSession).
func TestRFC4271SeparateFSMPerPeer(t *testing.T) {
	a := NewSession(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301))
	b := NewSession(NewPeerSettings(netip.MustParseAddr("192.0.2.2"), 65001, 65003, 0x01020301))

	require.NotSame(t, a.fsm, b.fsm, "each peer has its own FSM instance")
	require.Equal(t, fsm.StateIdle, a.State())
	require.Equal(t, fsm.StateIdle, b.State())

	require.NoError(t, a.fsm.Event(fsm.EventManualStart))
	assert.NotEqual(t, fsm.StateIdle, a.State(), "peer A moved out of Idle")
	assert.Equal(t, fsm.StateIdle, b.State(), "peer B is unaffected by peer A's transition")
}

// TestRFC4271PerPeerFSMDoesNotShareTimers verifies the per-peer separation covers the
// timers the FSM drives, not just the state variable.
//
// VALIDATES: Setting a different hold time on one peer leaves the other peer's hold time
// unchanged.
//
// PREVENTS: A single shared timer set collapsing two peers into one hold-timer schedule.
//
// RFC requirement: RFC4271-8.2.1-1 negative -- the FSMs are not backed by shared state:
// each session owns its own Timers, so one peer's hold time cannot be read as another's
// (internal/component/bgp/reactor/session.go, NewSession).
func TestRFC4271PerPeerFSMDoesNotShareTimers(t *testing.T) {
	sa := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	sa.ReceiveHoldTime = 30 * time.Second
	sb := NewPeerSettings(netip.MustParseAddr("192.0.2.2"), 65001, 65003, 0x01020301)
	sb.ReceiveHoldTime = 180 * time.Second

	a := NewSession(sa)
	b := NewSession(sb)

	require.NotSame(t, a.timers, b.timers)
	assert.Equal(t, 30*time.Second, a.timers.HoldTime())
	assert.Equal(t, 180*time.Second, b.timers.HoldTime())
}

// TestRFC4271HoldTimeConfigurablePerPeer verifies the hold timer is a per-peer setting.
//
// VALIDATES: Two peers configured with different hold times keep them; the default is the
// RFC's suggested 90s.
//
// PREVENTS: A single global hold time applied to every neighbor.
//
// RFC requirement: RFC4271-10-1 positive -- ReceiveHoldTime lives on PeerSettings and is
// installed into that peer's own timers, so each peer carries its own HoldTimer value
// (internal/component/bgp/reactor/peer_settings.go, PeerSettings.ReceiveHoldTime;
// session.go, NewSession).
func TestRFC4271HoldTimeConfigurablePerPeer(t *testing.T) {
	def := NewPeerSettings(netip.MustParseAddr("192.0.2.9"), 65001, 65002, 0x01020301)
	assert.Equal(t, DefaultReceiveHoldTime, def.ReceiveHoldTime, "RFC 4271 suggested default")

	sa := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	sa.ReceiveHoldTime = 3 * time.Second
	sb := NewPeerSettings(netip.MustParseAddr("192.0.2.2"), 65001, 65003, 0x01020301)
	sb.ReceiveHoldTime = 240 * time.Second

	assert.Equal(t, 3*time.Second, NewSession(sa).timers.HoldTime())
	assert.Equal(t, 240*time.Second, NewSession(sb).timers.HoldTime())
}

// TestRFC4271PerPeerHoldTimeSurvivesNegotiation verifies a per-peer hold time is the value
// actually offered and negotiated, not a global constant.
//
// VALIDATES: Two peers with different configured hold times negotiate different values
// against the same peer proposal.
//
// PREVENTS: A per-peer configuration that is accepted but then ignored at negotiation.
//
// RFC requirement: RFC4271-10-1 negative -- the per-peer value is not decorative: a peer
// configured with a smaller hold time negotiates the smaller value while another peer with
// a larger configuration does not
// (internal/component/bgp/reactor/session_negotiate.go, Session.publishNegotiation).
func TestRFC4271PerPeerHoldTimeSurvivesNegotiation(t *testing.T) {
	short := newNegotiateSession(9*time.Second, 90*time.Second)
	short.negotiateWith(nil, nil)
	long := newNegotiateSession(180*time.Second, 90*time.Second)
	long.negotiateWith(nil, nil)

	require.NotNil(t, short.Negotiated())
	require.NotNil(t, long.Negotiated())
	assert.Equal(t, uint16(9), short.Negotiated().HoldTime)
	assert.Equal(t, uint16(90), long.Negotiated().HoldTime)
}

// TestRFC4271DefaultBGPPortIs179 verifies the default TCP port a peer is keyed on.
//
// VALIDATES: DefaultBGPPort is 179 and a peer with no explicit port keys on 179.
//
// PREVENTS: Peering on a non-standard port by default.
//
// RFC requirement: RFC4271-8.2.1-2 positive -- a peer with no configured port is keyed on
// port 179. This test opens no socket
// (internal/component/bgp/reactor/peer_settings.go, DefaultBGPPort, PeerSettings.PeerKey).
func TestRFC4271DefaultBGPPortIs179(t *testing.T) {
	assert.Equal(t, 179, DefaultBGPPort)
	ps := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	assert.Equal(t, uint16(DefaultBGPPort), ps.PeerKey().Port(), "default peer key uses port 179")
}

// TestRFC4271ExplicitPortOverridesDefault verifies the 179 default is a real lookup rather
// than a hardcoded constant everywhere.
//
// VALIDATES: A peer configured on port 1179 keys on 1179, not 179.
//
// PREVENTS: Reading "always 179" as proof that the port is honored at all.
//
// RFC requirement: RFC4271-8.2.1-2 negative -- the port is read from the peer's settings,
// so an explicitly configured non-179 port is used; 179 is the default value of that
// setting, not an unconditional constant
// (internal/component/bgp/reactor/peer_settings.go, PeerSettings.PeerKey).
func TestRFC4271ExplicitPortOverridesDefault(t *testing.T) {
	ps := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	ps.Port = 1179
	assert.Equal(t, uint16(1179), ps.PeerKey().Port())
	assert.NotEqual(t, uint16(DefaultBGPPort), ps.PeerKey().Port())
}

// TestRFC4271ThirdPartyNextHopCanBeDisabled verifies the operator can force ze's own
// address as the advertised NEXT_HOP, suppressing any third-party next hop.
//
// VALIDATES: NextHopSelf with a valid local address precomputes a self next-hop rewrite;
// NextHopUnchanged leaves the received (possibly third-party) next hop alone.
//
// PREVENTS: Being unable to stop a third-party next hop reaching a peer.
//
// RFC requirement: RFC4271-5.1.3-3 positive -- NextHopSelf makes precomputeNextHop install
// a rewrite to the local address, which is what disables advertisement of a third-party
// NEXT_HOP (internal/component/bgp/reactor/peer_forward_facts.go, precomputeNextHop).
func TestRFC4271ThirdPartyNextHopCanBeDisabled(t *testing.T) {
	s := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	s.LocalAddress = netip.MustParseAddr("198.51.100.7")
	s.ExportPolicy = setExportNextHopSelf(s.ExportPolicy)

	facts := &peerForwardFacts{exportPolicy: s.ExportPolicy}
	precomputeNextHop(s, facts)
	require.Equal(t, nhModeSelf4, facts.nhMode, "self rewrite armed")
	assert.Equal(t, [4]byte{198, 51, 100, 7}, facts.nhLegacy)

	unchanged := NewPeerSettings(netip.MustParseAddr("192.0.2.2"), 65001, 65002, 0x01020301)
	unchanged.LocalAddress = netip.MustParseAddr("198.51.100.7")
	unchanged.ExportPolicy = setExportNextHopUnchanged(unchanged.ExportPolicy)
	other := &peerForwardFacts{exportPolicy: unchanged.ExportPolicy}
	precomputeNextHop(unchanged, other)
	assert.Equal(t, nhModeNone, other.nhMode, "unchanged mode performs no rewrite")
}

// TestRFC4271ThirdPartyNextHopDisableFailsClosed verifies the disable does not silently
// degrade when it cannot be honored.
//
// VALIDATES: NextHopSelf with neither a configured local address nor a connected
// endpoint arms the withhold guard the forward rails read (nhSelfWithheld) and no
// rewrite, and the per-route resolver reports ErrNextHopSelfNoLocal instead of
// producing an address. A satisfiable next-hop self arms no guard.
//
// PREVENTS: A next-hop-self that cannot be honored quietly advertising a third-party
// next hop as if the disable were in force.
//
// RFC requirement: RFC4271-5.1.3-3 negative -- a next-hop-self with no local address is refused rather than approximated: precomputeNextHop sets nhSelfWithheld with no rewrite armed, and resolveNextHop with no session returns ErrNextHopSelfNoLocal.
func TestRFC4271ThirdPartyNextHopDisableFailsClosed(t *testing.T) {
	s := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	s.ExportPolicy = setExportNextHopSelf(s.ExportPolicy) // LocalAddress deliberately unset

	facts := &peerForwardFacts{exportPolicy: s.ExportPolicy}
	precomputeNextHop(s, facts)
	assert.Equal(t, nhModeNone, facts.nhMode, "no rewrite armed without a local address")
	assert.True(t, facts.nhSelfWithheld, "the forward rails are told to withhold the route")

	satisfied := &peerForwardFacts{connectedLocal: netip.MustParseAddr("198.51.100.9"), exportPolicy: s.ExportPolicy}
	precomputeNextHop(s, satisfied)
	assert.False(t, satisfied.nhSelfWithheld, "a connected endpoint satisfies next-hop self")
	assert.Equal(t, nhModeSelf4, satisfied.nhMode)

	p := &Peer{settings: s}
	_, err := p.resolveNextHop(nil, bgptypes.NewNextHopSelf(), family.IPv4Unicast)
	assert.ErrorIs(t, err, ErrNextHopSelfNoLocal)
}

// TestRFC4271OwnASReachabilityChangeAdvertised verifies a change to a destination inside
// ze's own AS is expressed as an UPDATE.
//
// VALIDATES: A locally originated prefix encodes as an announce UPDATE carrying the
// prefix in the NLRI field.
//
// PREVENTS: A local origination that never reaches the wire.
//
// RFC requirement: RFC4271-9.2-9 positive -- a reachable destination within the speaker's
// own AS is advertised by encoding an announce UPDATE whose NLRI field carries the prefix
// (internal/component/bgp/reactor/reactor_wire.go, writeAnnounceUpdate).
func TestRFC4271OwnASReachabilityChangeAdvertised(t *testing.T) {
	buf := make([]byte, 4096)
	route := bgptypes.RouteSpec{
		Prefix:  netip.MustParsePrefix("10.0.0.0/24"),
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1")),
	}
	n := writeAnnounceUpdate(buf, 0, route, netip.Addr{}, 65001, true, true, false)
	require.Greater(t, n, message.HeaderLen)

	assert.Equal(t, byte(msgtype.TypeUPDATE), buf[message.MarkerLen+2])
	withdrawnLen := int(buf[message.HeaderLen])<<8 | int(buf[message.HeaderLen+1])
	assert.Equal(t, 0, withdrawnLen, "an announce carries no withdrawals")
	attrLen := int(buf[message.HeaderLen+2])<<8 | int(buf[message.HeaderLen+3])
	nlri := buf[message.HeaderLen+4+attrLen : n]
	assert.Equal(t, []byte{24, 10, 0, 0}, nlri, "the prefix is announced in the NLRI field")
}

// TestRFC4271OwnASUnreachabilityChangeAdvertised verifies the loss of a locally originated
// destination is also expressed as an UPDATE.
//
// VALIDATES: Removing the prefix encodes a withdraw UPDATE whose Withdrawn Routes field
// carries the prefix and whose NLRI field is empty.
//
// PREVENTS: Reading "changes are advertised" as "only additions are advertised".
//
// RFC requirement: RFC4271-9.2-9 negative -- the advertisement is a change notification,
// not an announce-only path: a destination that stops being reachable is encoded into the
// Withdrawn Routes field rather than announced
// (internal/component/bgp/reactor/reactor_wire.go, writeWithdrawUpdate).
func TestRFC4271OwnASUnreachabilityChangeAdvertised(t *testing.T) {
	buf := make([]byte, 4096)
	n := writeWithdrawUpdate(buf, 0, netip.MustParsePrefix("10.0.0.0/24"), false)
	require.Greater(t, n, message.HeaderLen)

	assert.Equal(t, byte(msgtype.TypeUPDATE), buf[message.MarkerLen+2])
	withdrawnLen := int(buf[message.HeaderLen])<<8 | int(buf[message.HeaderLen+1])
	require.Equal(t, 4, withdrawnLen, "withdrawn routes field carries the prefix")
	assert.Equal(t, []byte{24, 10, 0, 0}, buf[message.HeaderLen+2:message.HeaderLen+2+withdrawnLen])
	attrLen := int(buf[message.HeaderLen+2+withdrawnLen])<<8 | int(buf[message.HeaderLen+3+withdrawnLen])
	assert.Equal(t, 0, attrLen, "a withdraw carries no path attributes")
}

// TestRFC4271MEDAlterationHappensAtIngress verifies an alteration of a received
// MULTI_EXIT_DISC is expressible on the ingress path, which runs before the route reaches
// the decision process.
//
// VALIDATES: An ingress filter's rewritten payload is what safeIngressFilter returns, and
// the ingress loop installs that payload as the UPDATE before dispatch.
//
// PREVENTS: Altering MED after the route has already been used for best-path selection.
//
// RFC requirement: RFC4271-5.1.4-3 positive -- when an ingress filter alters a received MED,
// the raw bytes and the WireUpdate handed to the message receiver both carry the altered MED,
// so the alteration comes before the route is dispatched (Reactor.notifyOneMessage).
func TestRFC4271MEDAlterationHappensAtIngress(t *testing.T) {
	t.Run("wrapper-return", func(t *testing.T) {
		original := []byte{
			0x00, 0x00, 0x00, 0x0b,
			0x40, 0x01, 0x01, 0x00,
			0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0x64, // MED = 100
		}
		rewritten := append([]byte(nil), original...)
		rewritten[len(rewritten)-1] = 0x0a // MED = 10

		medFilter := func(_ filterapi.PeerFilterInfo, payload []byte, _ map[string]any) (bool, []byte) {
			require.Equal(t, original, payload, "the filter sees the received UPDATE")
			return true, rewritten
		}
		src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1"), PeerAS: 65001}

		accept, modified, panicked := safeIngressFilter(medFilter, src, original, map[string]any{})
		require.False(t, panicked)
		require.True(t, accept)
		require.Equal(t, rewritten, modified,
			"the altered MED is what the ingress loop installs before dispatch")
	})

	t.Run("received-route", func(t *testing.T) {
		addr := netip.MustParseAddr("203.0.113.9")
		ctx := bgpctx.EncodingContextForASN4(true)
		ctxID, err := bgpctx.Registry.Register(ctx)
		require.NoError(t, err)
		source := wkPeer(t, addr.String(), 65001, ctx, ctxID)

		attrs := []byte{
			0x40, 0x01, 0x01, 0x00, // ORIGIN igp
			0x40, 0x02, 0x06, 0x02, 0x01, 0, 0, 0xFD, 0xE9, // AS_PATH [65001]
			0x40, 0x03, 0x04, 203, 0, 113, 9, // NEXT_HOP
			0x80, 0x04, 0x04, 0, 0, 0, 100, // MED 100
		}
		received := buildUpdatePayload(attrs, []byte{24, 192, 0, 2})
		rewrittenAttrs := append([]byte(nil), attrs...)
		rewrittenAttrs[len(rewrittenAttrs)-1] = 10
		rewritten := buildUpdatePayload(rewrittenAttrs, []byte{24, 192, 0, 2})
		calls := 0
		medFilter := func(_ filterapi.PeerFilterInfo, payload []byte, _ map[string]any) (bool, []byte) {
			calls++
			require.Equal(t, received, payload, "the ingress step sees the received route")
			return true, rewritten
		}
		var dispatched []bgptypes.RawMessage
		r := &Reactor{
			clock:           source.clock,
			config:          &Config{LocalAS: 65000},
			peers:           map[netip.AddrPort]*Peer{source.Settings().PeerKey(): source},
			recentUpdates:   newRecentUpdateCache(100),
			attrModHandlers: attrModHandlersWithDefaults(),
			messageReceiver: &testDeliveryReceiver{consumerCount: 1, onReceived: func(_ plugin.PeerInfo, msg bgptypes.RawMessage) {
				dispatched = append(dispatched, msg)
			}},
			orderedIngressSteps: []orderedIngressStep{{name: "alter-med-inproc", inproc: medFilter}},
		}
		wu := wireu.NewWireUpdate(received, ctxID)
		wu.SetSourceID(source.SourceID())
		r.notifyMessageReceiver(addr, msgtype.TypeUPDATE, received, wu, ctxID, rpc.DirectionReceived,
			BufHandle{ID: noPoolBufID, Buf: received}, nil, "", 0)

		require.Equal(t, 1, calls, "the production ingress loop invokes the configured alteration")
		require.Len(t, dispatched, 1, "one useful route reaches the RIB receiver")
		msg := dispatched[0]
		raw := payloadMED(msg.RawBytes)
		require.True(t, raw.present)
		require.Equal(t, []byte{0, 0, 0, 10}, raw.raw, "the RIB receives the altered raw MED")
		require.NotNil(t, msg.WireUpdate)
		view := payloadMED(msg.WireUpdate.Payload())
		require.True(t, view.present)
		require.Equal(t, []byte{0, 0, 0, 10}, view.raw, "the RIB receives the altered wire-view MED")
		require.Equal(t, rewritten, msg.RawBytes, "the received route and its other attributes survive")
		require.Equal(t, rewritten, msg.WireUpdate.Payload())
	})
}

// rfc4271IBGPPeer builds an established iBGP RS fast-path peer.
func rfc4271IBGPPeer(t *testing.T, addr string, routerID uint32, rrClient bool, ctx *bgpctx.EncodingContext, ctxID bgpctx.ContextID) *Peer {
	t.Helper()
	s := &PeerSettings{
		Connection:           ConnectionBoth,
		Address:              netip.MustParseAddr(addr),
		LocalAS:              65000,
		PeerAS:               65000,
		RouterID:             routerID,
		RSFastPath:           true,
		RouteReflectorClient: rrClient,
		// The route server's send grant: the RS fast path reaches no
		// destination without it, as the cached rail does not.
		Bus: rsRelaySendBinding(),
	}
	p := NewPeer(s)
	p.state.Store(int32(PeerStateEstablished))
	p.negotiated.Store(&NegotiatedCapabilities{
		families: map[family.Family]bool{{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}: true},
	})
	p.sendCtx.Store(ctx)
	p.sendCtxID = ctxID
	setTestPeerBus(t, p, rsRelaySendBinding())
	p.refreshForwardFacts()
	return p
}

// TestRFC4271NoIBGPToIBGPRedistribution verifies a route learned from an internal peer is
// not passed on to another internal peer when neither side is a route reflector client.
//
// VALIDATES: With a plain iBGP source and a plain iBGP destination, nothing is dispatched
// to the destination peer.
//
// PREVENTS: An iBGP mesh loop caused by re-advertising internal routes internally.
//
// RFC requirement: RFC4271-9.2-6 positive -- reactorForwardRS skips an internal
// destination for an internally learned route unless the source or the destination is a
// route reflector client
// (internal/component/bgp/reactor/forward_rs.go, reactorForwardRSSectionResult).
func TestRFC4271NoIBGPToIBGPRedistribution(t *testing.T) {
	t.Run("empty-update", func(t *testing.T) {
		ctx := bgpctx.EncodingContextForASN4(true)
		ctxID, _ := bgpctx.Registry.Register(ctx)

		payload := []byte{0, 0, 0, 0}
		wu := wireu.NewWireUpdate(payload, ctxID)
		wu.SetMessageID(81)
		update := &ReceivedUpdate{
			WireUpdate:   wu,
			SourcePeerIP: netip.MustParseAddr("10.0.0.1"),
			ReceivedAt:   time.Now(),
		}
		cache := newRecentUpdateCache(100)
		cache.Add(update)
		cache.Activate(81, 1)

		src := rfc4271IBGPPeer(t, "10.0.0.1", 0x01020301, false, ctx, ctxID)
		src.remoteRouterID.Store(0x0A000001)
		dst := rfc4271IBGPPeer(t, "10.0.0.2", 0x01020302, false, ctx, ctxID)

		var mu sync.Mutex
		var dispatched []fwdItem
		testPool := newFwdPool(func(_ fwdKey, items []fwdItem) {
			mu.Lock()
			dispatched = append(dispatched, items...)
			mu.Unlock()
		}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
		defer testPool.Stop()

		r := &Reactor{
			recentUpdates:   cache,
			attrModHandlers: attrModHandlersWithDefaults(),
			peers: map[netip.AddrPort]*Peer{
				src.Settings().PeerKey(): src,
				dst.Settings().PeerKey(): dst,
			},
			fwdPool: testPool,
		}

		reactorForwardRS(r, update, 81, netip.MustParseAddr("10.0.0.1"), src)

		time.Sleep(50 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		assert.Empty(t, dispatched, "iBGP-learned route must not be redistributed to another iBGP peer")
	})

	t.Run("received-route", func(t *testing.T) {
		ctx := bgpctx.EncodingContextForASN4(true)
		ctxID, err := bgpctx.Registry.Register(ctx)
		require.NoError(t, err)
		src := rfc4271IBGPPeer(t, "10.0.0.1", 0x01020301, false, ctx, ctxID)
		src.remoteRouterID.Store(0x0A000001)
		dst := rfc4271IBGPPeer(t, "10.0.0.2", 0x01020302, false, ctx, ctxID)
		external := wkPeer(t, "10.0.0.3", 65003, ctx, ctxID)
		destinations := []*Peer{dst, external}
		client := rfc4271IBGPPeer(t, "10.0.0.4", 0x01020304, true, ctx, ctxID)
		destinations = append(destinations, client)

		attrs := []byte{
			0x40, 0x01, 0x01, 0x00, // ORIGIN igp
			0x40, 0x02, 0x06, 0x02, 0x01, 0, 0, 0xFD, 0xE9, // AS_PATH [65001]
			0x40, 0x03, 0x04, 10, 0, 0, 1, // received NEXT_HOP
			0x40, 0x05, 0x04, 0, 0, 0, 100, // LOCAL_PREF
		}
		prefix := []byte{24, 192, 0, 2}
		payload := buildUpdatePayload(attrs, prefix)
		cache := newRecentUpdateCache(100)
		update, id := newLeakTestUpdate(t, cache, payload, ctxID)
		update.WireUpdate.SetSourceID(src.SourceID())

		// Copy the observable fields before the pool releases each item's bytes.
		// Decode and assert only in the test goroutine after the bounded barrier.
		var mu sync.Mutex
		dispatched := make(map[netip.Addr][]fwdItem)
		testPool := newFwdPool(func(key fwdKey, items []fwdItem) {
			var copied []fwdItem
			for _, item := range items {
				if len(item.rawBodies) == 0 {
					if len(item.updates) == 0 {
						continue // Barrier sentinel, not a route.
					}
				}
				var snapshot fwdItem
				for _, body := range item.rawBodies {
					snapshot.rawBodies = append(snapshot.rawBodies, append([]byte(nil), body...))
				}
				for _, update := range item.updates {
					snapshot.updates = append(snapshot.updates, &message.Update{
						WithdrawnRoutes: append([]byte(nil), update.WithdrawnRoutes...),
						NLRI:            append([]byte(nil), update.NLRI...),
					})
				}
				copied = append(copied, snapshot)
			}
			if len(copied) == 0 {
				return
			}
			mu.Lock()
			dispatched[key.peerAddr.Addr()] = append(dispatched[key.peerAddr.Addr()], copied...)
			mu.Unlock()
		}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
		t.Cleanup(testPool.Stop)

		peers := map[netip.AddrPort]*Peer{src.Settings().PeerKey(): src}
		for _, destination := range destinations {
			peers[destination.Settings().PeerKey()] = destination
			testPool.registerOutgoingPool(fwdKey{peerAddr: destination.Settings().PeerKey()}, 4096)
		}
		r := &Reactor{
			recentUpdates:   cache,
			attrModHandlers: attrModHandlersWithDefaults(),
			peers:           peers,
			fwdPool:         testPool,
		}
		skipped, _ := reactorForwardRS(r, update, id, src.Settings().Address, src)
		require.Empty(t, skipped)
		barrierContext, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		require.NoError(t, testPool.Barrier(barrierContext), "the native fan-out drains")
		mu.Lock()
		defer mu.Unlock()
		assert.Empty(t, dispatched[dst.Settings().Address],
			"iBGP-learned route must not be redistributed to another ordinary iBGP peer")
		for _, destination := range []*Peer{external, client} {
			items := dispatched[destination.Settings().Address]
			require.NotEmpty(t, items, "%s is owed the route", destination.Settings().Address)
			parts := wkItemParts(t, items)
			require.Empty(t, parts.withdrawn)
			require.Equal(t, prefix, parts.nlri, "%s receives the exact route", destination.Settings().Address)
		}
	})
}

// TestRFC4271IBGPRedistributionAllowedForReflectorClient verifies the split-horizon drop is
// conditional on neither side being a route reflector client.
//
// VALIDATES: With the source marked as a route reflector client, the same iBGP-to-iBGP
// forward is dispatched.
//
// PREVENTS: Reading the split-horizon rule as "iBGP never forwards to iBGP", which would
// break route reflection.
//
// RFC requirement: RFC4271-9.2-6 negative -- the prohibition carries the route reflector
// exception: with a route reflector client on one side the same forward is not skipped
// (internal/component/bgp/reactor/forward_rs.go, reactorForwardRSSectionResult).
func TestRFC4271IBGPRedistributionAllowedForReflectorClient(t *testing.T) {
	t.Run("empty-update", func(t *testing.T) {
		ctx := bgpctx.EncodingContextForASN4(true)
		ctxID, _ := bgpctx.Registry.Register(ctx)

		payload := []byte{0, 0, 0, 0}
		wu := wireu.NewWireUpdate(payload, ctxID)
		wu.SetMessageID(82)
		update := &ReceivedUpdate{
			WireUpdate:   wu,
			SourcePeerIP: netip.MustParseAddr("10.0.0.1"),
			ReceivedAt:   time.Now(),
		}
		cache := newRecentUpdateCache(100)
		cache.Add(update)
		cache.Activate(82, 1)

		src := rfc4271IBGPPeer(t, "10.0.0.1", 0x01020301, true, ctx, ctxID)
		src.remoteRouterID.Store(0x0A000001)
		dst := rfc4271IBGPPeer(t, "10.0.0.2", 0x01020302, false, ctx, ctxID)

		var mu sync.Mutex
		var dispatched []fwdItem
		done := make(chan struct{})
		var once sync.Once
		testPool := newFwdPool(func(_ fwdKey, items []fwdItem) {
			mu.Lock()
			dispatched = append(dispatched, items...)
			mu.Unlock()
			once.Do(func() { close(done) })
		}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
		defer testPool.Stop()

		r := &Reactor{
			recentUpdates:   cache,
			attrModHandlers: attrModHandlersWithDefaults(),
			peers: map[netip.AddrPort]*Peer{
				src.Settings().PeerKey(): src,
				dst.Settings().PeerKey(): dst,
			},
			fwdPool: testPool,
		}

		reactorForwardRS(r, update, 82, netip.MustParseAddr("10.0.0.1"), src)

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("timeout waiting for the reflected forward")
		}
		mu.Lock()
		defer mu.Unlock()
		assert.NotEmpty(t, dispatched, "a route reflector client's route is reflected to iBGP")
	})

	t.Run("received-route", func(t *testing.T) {
		ctx := bgpctx.EncodingContextForASN4(true)
		ctxID, err := bgpctx.Registry.Register(ctx)
		require.NoError(t, err)
		src := rfc4271IBGPPeer(t, "10.0.0.1", 0x01020301, true, ctx, ctxID)
		src.remoteRouterID.Store(0x0A000001)
		dst := rfc4271IBGPPeer(t, "10.0.0.2", 0x01020302, false, ctx, ctxID)
		external := wkPeer(t, "10.0.0.3", 65003, ctx, ctxID)
		destinations := []*Peer{dst, external}

		attrs := []byte{
			0x40, 0x01, 0x01, 0x00, // ORIGIN igp
			0x40, 0x02, 0x06, 0x02, 0x01, 0, 0, 0xFD, 0xE9, // AS_PATH [65001]
			0x40, 0x03, 0x04, 10, 0, 0, 1, // received NEXT_HOP
			0x40, 0x05, 0x04, 0, 0, 0, 100, // LOCAL_PREF
		}
		prefix := []byte{24, 192, 0, 2}
		payload := buildUpdatePayload(attrs, prefix)
		cache := newRecentUpdateCache(100)
		update, id := newLeakTestUpdate(t, cache, payload, ctxID)
		update.WireUpdate.SetSourceID(src.SourceID())

		// Copy the observable fields before the pool releases each item's bytes.
		// Decode and assert only in the test goroutine after the bounded barrier.
		var mu sync.Mutex
		dispatched := make(map[netip.Addr][]fwdItem)
		testPool := newFwdPool(func(key fwdKey, items []fwdItem) {
			var copied []fwdItem
			for _, item := range items {
				if len(item.rawBodies) == 0 {
					if len(item.updates) == 0 {
						continue // Barrier sentinel, not a route.
					}
				}
				var snapshot fwdItem
				for _, body := range item.rawBodies {
					snapshot.rawBodies = append(snapshot.rawBodies, append([]byte(nil), body...))
				}
				for _, update := range item.updates {
					snapshot.updates = append(snapshot.updates, &message.Update{
						WithdrawnRoutes: append([]byte(nil), update.WithdrawnRoutes...),
						NLRI:            append([]byte(nil), update.NLRI...),
					})
				}
				copied = append(copied, snapshot)
			}
			if len(copied) == 0 {
				return
			}
			mu.Lock()
			dispatched[key.peerAddr.Addr()] = append(dispatched[key.peerAddr.Addr()], copied...)
			mu.Unlock()
		}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
		t.Cleanup(testPool.Stop)

		peers := map[netip.AddrPort]*Peer{src.Settings().PeerKey(): src}
		for _, destination := range destinations {
			peers[destination.Settings().PeerKey()] = destination
			testPool.registerOutgoingPool(fwdKey{peerAddr: destination.Settings().PeerKey()}, 4096)
		}
		r := &Reactor{
			recentUpdates:   cache,
			attrModHandlers: attrModHandlersWithDefaults(),
			peers:           peers,
			fwdPool:         testPool,
		}
		skipped, _ := reactorForwardRS(r, update, id, src.Settings().Address, src)
		require.Empty(t, skipped)
		barrierContext, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		require.NoError(t, testPool.Barrier(barrierContext), "the native fan-out drains")
		mu.Lock()
		defer mu.Unlock()
		// Check the independent external control before the reflected route.
		for _, destination := range []*Peer{external, dst} {
			items := dispatched[destination.Settings().Address]
			require.NotEmpty(t, items, "%s receives a useful route", destination.Settings().Address)
			parts := wkItemParts(t, items)
			require.Empty(t, parts.withdrawn)
			require.Equal(t, prefix, parts.nlri, "%s receives the exact route", destination.Settings().Address)
		}
	})
}

// TestRFC4271UpdateErrorReportedAsUpdateMessageError verifies an error detected in a
// received UPDATE is reported with Error Code UPDATE Message Error.
//
// VALIDATES: A duplicate MP_REACH_NLRI tears the session down with a NOTIFICATION whose
// Error Code is 3, and the code is not Cease.
//
// PREVENTS: Reporting an UPDATE error under the wrong Error Code, which a peer cannot
// classify.
//
// RFC requirement: RFC4271-6.3-1 positive -- an UPDATE error is signaled by a NOTIFICATION
// carrying Error Code UPDATE Message Error
// (internal/component/bgp/reactor/session_validation.go, Session.rfc7606ResetNotification).
// RFC requirement: RFC4271-6.7-1 negative -- Cease is not used for this error: a fatal
// protocol error exists, so the NOTIFICATION carries Error Code 3 and not Error Code 6
// (internal/component/bgp/reactor/session_validation.go, Session.rfc7606ResetNotification).
func TestRFC4271UpdateErrorReportedAsUpdateMessageError(t *testing.T) {
	session, client, _, cleanup := setupEstablishedSessionEBGP(t)
	defer cleanup()

	mpReach := []byte{
		0x00, 0x01,
		0x01,
		0x04,
		0xc0, 0x00, 0x02, 0x01,
		0x00,
		0x08, 0x0a,
	}
	pathAttrs := []byte{0x40, 0x01, 0x01, 0x00, 0x40, 0x02, 0x00, 0x80, 0x0e, byte(len(mpReach))}
	pathAttrs = append(pathAttrs, mpReach...)
	pathAttrs = append(pathAttrs, 0x80, 0x0e, byte(len(mpReach)))
	pathAttrs = append(pathAttrs, mpReach...)

	update := []byte{0x00, 0x00, byte(len(pathAttrs) >> 8), byte(len(pathAttrs))}
	update = append(update, pathAttrs...)

	var received []byte
	done := make(chan struct{})
	go func() {
		client.Write(buildUpdateMsg(update)) //nolint:errcheck // test goroutine
		buf := make([]byte, 4096)
		n, _ := client.Read(buf) //nolint:errcheck // read NOTIFICATION
		received = buf[:n]
		close(done)
	}()

	err := session.ReadAndProcess()
	require.Error(t, err)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for NOTIFICATION")
	}

	require.GreaterOrEqual(t, len(received), message.HeaderLen+2)
	hdr, hdrErr := message.ParseHeader(received[:message.HeaderLen])
	require.NoError(t, hdrErr)
	require.Equal(t, msgtype.TypeNOTIFICATION, hdr.Type)
	body := received[message.HeaderLen:]
	assert.Equal(t, byte(message.NotifyUpdateMessage), body[0], "Error Code 3, UPDATE Message Error")
	assert.NotEqual(t, byte(message.NotifyCease), body[0], "a fatal error must not be reported as Cease")
}

// TestRFC4271ConformantUpdateSendsNoUpdateError verifies a well-formed UPDATE raises no
// UPDATE Message Error.
//
// VALIDATES: A valid UPDATE is processed with no error, the session stays Established, and
// nothing is written back on the connection.
//
// PREVENTS: An implementation that satisfies the code-3 obligation by notifying on every
// UPDATE.
//
// RFC requirement: RFC4271-6.3-1 negative -- the code-3 NOTIFICATION is driven by an actual
// UPDATE error: a conformant UPDATE takes the RFC7606ActionNone path and sends nothing
// (internal/component/bgp/reactor/session_validation.go, Session.applyRFC7606).
func TestRFC4271ConformantUpdateSendsNoUpdateError(t *testing.T) {
	session, client, _, cleanup := setupEstablishedSessionEBGP(t)
	defer cleanup()

	pathAttrs := []byte{
		0x40, 0x01, 0x01, 0x00,
		0x40, 0x02, 0x00,
		0x40, 0x03, 0x04, 0xc0, 0x00, 0x02, 0x01,
	}
	update := []byte{0x00, 0x00, byte(len(pathAttrs) >> 8), byte(len(pathAttrs))}
	update = append(update, pathAttrs...)
	update = append(update, 0x08, 0x0a)

	written := make(chan struct{})
	go func() {
		client.Write(buildUpdateMsg(update)) //nolint:errcheck // test goroutine
		close(written)
	}()

	require.NoError(t, session.ReadAndProcess())
	require.Equal(t, fsm.StateEstablished, session.State())

	select {
	case <-written:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout writing UPDATE")
	}

	require.NoError(t, client.SetReadDeadline(time.Now().Add(200*time.Millisecond)))
	buf := make([]byte, 4096)
	n, readErr := client.Read(buf)
	require.Error(t, readErr, "no NOTIFICATION may be sent for a conformant UPDATE; got %d byte(s)", n)
}

// TestRFC4271ConformantOpenSendsNoOpenError verifies a well-formed OPEN raises no OPEN
// Message Error.
//
// VALIDATES: handleOpen accepts a valid OPEN body without error and writes no NOTIFICATION.
//
// PREVENTS: An implementation that satisfies the code-2 obligation by rejecting every OPEN.
//
// Untagged for RFC4271-6.2-3, which rfc4271_open_errors_all_classes_proof_test.go proves: the code-2
// NOTIFICATION is emitted only when an OPEN error is detected, and a conformant OPEN passes
// version, hold-time and capability validation with nothing sent
// (internal/component/bgp/reactor/session_handlers.go, Session.validateOpenLocked).
func TestRFC4271ConformantOpenSendsNoOpenError(t *testing.T) {
	s, client := newOpenSentSessionWithClient(t)

	// Drain whatever the session writes so handleOpen never blocks on the pipe, and keep
	// every byte so the absence of a NOTIFICATION can be asserted rather than assumed.
	var mu sync.Mutex
	var seen []byte
	go func() {
		buf := make([]byte, 65536)
		for {
			n, err := client.Read(buf)
			if n > 0 {
				mu.Lock()
				seen = append(seen, buf[:n]...)
				mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()

	require.NoError(t, s.handleOpen(validOpenBody()))
	time.Sleep(200 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	for off := 0; off+message.HeaderLen <= len(seen); {
		hdr, err := message.ParseHeader(seen[off : off+message.HeaderLen])
		require.NoError(t, err)
		assert.NotEqual(t, msgtype.TypeNOTIFICATION, hdr.Type,
			"a conformant OPEN must not draw a NOTIFICATION")
		off += int(hdr.Length)
	}
}

// rfc4271HoldExpiry arms a real Session's hold timer on a net.Pipe and advances
// the clock by `advance` through the production OnHoldTimerExpires closure that
// NewSession installs, returning what the peer saw on the wire.
//
// An advance shorter than the hold time fires no expiry, which is how the
// negative polarity below distinguishes "ze writes code 4 when the timer
// expires" from "ze writes code 4 whenever a timer is armed".
func rfc4271HoldExpiry(t *testing.T, hold, advance time.Duration) <-chan []byte {
	t.Helper()

	s, fc := newHoldExpirySession(t, hold)
	// The drain must be running before the clock advances: net.Pipe is
	// unbuffered, the callback runs synchronously inside fc.Add, and its write
	// would otherwise block the test goroutine that is driving it.
	_, wire, _ := pipeSession(t, s)

	s.timers.StartHoldTimer()
	require.True(t, s.timers.IsHoldTimerRunning(), "precondition: hold timer armed")

	fc.Add(advance)

	require.Equal(t, advance < hold, s.timers.IsHoldTimerRunning(),
		"RFC 4271 Section 8.2.2 Event 10: the timer stays armed until it expires, "+
			"and the expiry tears the session down rather than re-arming")
	return wire
}

// RFC requirement: RFC4271-8.2.2-1 positive -- Event 10 (HoldTimer_Expires) has
// the local system "send the NOTIFICATION message with the error code Hold
// Timer Expired" as the FIRST of its actions, before it "drops the TCP
// connection". The production hold-expiry callback writes it.
func TestRFC4271HoldTimerExpirySendsNotification(t *testing.T) {
	const hold = 3 * time.Second

	wire := rfc4271HoldExpiry(t, hold, hold)

	select {
	case chunk := <-wire:
		require.Len(t, chunk, message.HeaderLen+2,
			"a NOTIFICATION with no Data is 21 octets")
		hdr, err := message.ParseHeader(chunk[:message.HeaderLen])
		require.NoError(t, err)
		require.Equal(t, msgtype.TypeNOTIFICATION, hdr.Type)
		require.Equal(t, uint8(message.NotifyHoldTimerExpired), chunk[message.HeaderLen],
			"RFC 4271 Section 6: Error Code 4, Hold Timer Expired")
		// RFC 4271 Section 6: "If no Error Subcode is specified, then a zero
		// MUST be used." Hold Timer Expired specifies none.
		require.Equal(t, uint8(0), chunk[message.HeaderLen+1],
			"RFC 4271 Section 6: subcode MUST be zero when none is specified")
	case <-time.After(runExitDeadline):
		t.Fatal("the hold timer expired and the peer was told nothing: " +
			"RFC 4271 Section 8.2.2 Event 10 requires a Hold Timer Expired NOTIFICATION " +
			"before the connection is dropped, so the peer sees a bare FIN with no reason")
	}
}

// RFC requirement: RFC4271-8.2.2-1 negative -- the code-4 NOTIFICATION belongs
// to the hold timer EXPIRING, not to a hold timer merely being armed. A session
// whose peer has been quiet for less than the negotiated hold time has not
// reached Event 10, so the peer must be told nothing: it is still inside the
// time the protocol gives it, and a Hold Timer Expired sent there would end a
// session the RFC action list never reached.
func TestRFC4271HoldTimerNotYetExpiredSendsNoNotification(t *testing.T) {
	const hold = 3 * time.Second

	// One millisecond short of the hold time: the timer is armed, the peer is
	// silent, and Event 10 has NOT fired.
	wire := rfc4271HoldExpiry(t, hold, hold-time.Millisecond)

	// Any callback that ran did so synchronously inside fc.Add, so anything it
	// wrote is already queued; the window only absorbs drain-goroutine
	// scheduling.
	select {
	case chunk := <-wire:
		t.Fatalf("ze wrote %d octets to a peer whose hold timer has not expired: "+
			"the Hold Timer Expired NOTIFICATION must be bound to Event 10, not "+
			"sent while the peer is still within its negotiated hold time", len(chunk))
	case <-time.After(250 * time.Millisecond):
	}
}

// event10Established drives a real Session to Established over a net.Pipe with
// Run executing, then puts every resource RFC 4271 Section 8.2.2 Event 10 names
// into the state where its clearing is observable.
//
// The ConnectRetryTimer is armed deliberately. Ze has no production caller for
// StartConnectRetryTimer, so the timer is always already zero and an assertion
// that it is zero after Event 10 would be vacuous: it would pass with the whole
// teardown deleted. Arming it first makes the assertion measure the mechanism
// that does the zeroing (Run's exit StopAll) rather than a constant.
//
// hold is shortened AFTER the handshake because RFC 4271 Section 4.2 floors a
// negotiated hold time at three seconds, and these tests do not need to spend
// that. SetHoldTime + ResetHoldTimer is the same pair negotiateWith uses.
func event10Established(t *testing.T, hold time.Duration) (*Session, <-chan error, <-chan error, <-chan []byte) {
	t.Helper()

	session, client, wire, drainErr := establishedOpenSent(t)

	runResult := make(chan error, 1)
	go func() { runResult <- session.Run(t.Context()) }()

	// the require.NotNil on session.Conn() written a moment ago in
	// this same un-run helper is replaced, not dropped -- the client end from
	// establishedOpenSent is the correct handle for the peer side, and the
	// Established assertion below is a strictly stronger precondition.
	//
	// Run owns the socket now, so the peer's OPEN and KEEPALIVE go on the wire
	// and are consumed by the production read loop rather than by a test calling
	// ReadAndProcess. net.Pipe is synchronous, so each write needs its own
	// goroutine: it does not return until Run has read the bytes. They must also
	// be SEQUENCED -- two concurrent writers on one pipe interleave their bytes
	// and ze reads a corrupt header.
	go func() { _, _ = client.Write(peerOpenBytes()) }()
	require.Eventually(t, func() bool { return session.State() == fsm.StateOpenConfirm },
		runExitDeadline, 5*time.Millisecond,
		"precondition: ze did not reach OpenConfirm, so the peer OPEN was not accepted")

	go func() { _, _ = client.Write(message.PackTo(message.NewKeepalive(), nil)) }()
	require.Eventually(t, func() bool { return session.State() == fsm.StateEstablished },
		runExitDeadline, 5*time.Millisecond,
		"precondition: the session never reached Established, so Event 10 has nothing to tear down")

	session.timers.StartConnectRetryTimer()
	require.True(t, session.timers.IsConnectRetryTimerRunning(),
		"precondition: ConnectRetryTimer must be armed for its zeroing to be observable")
	require.True(t, session.timers.IsKeepaliveTimerRunning(),
		"precondition: the KeepaliveTimer must be running for its release to be observable")

	session.timers.SetHoldTime(hold)
	session.timers.ResetHoldTimer()

	return session, runResult, drainErr, wire
}

// TestRFC4271HoldExpiryRunsTheEvent10ActionList proves that a hold expiry runs
// the WHOLE of the Event 10 action list, not only its first clause.
//
// VALIDATES: RFC 4271 Section 8.2.2, HoldTimer_Expires (Event 10). The
// NOTIFICATION clause has its own coverage above; this covers the four that
// follow it, all of which ze satisfies through the exit Run performs once the
// callback has signaled it.
//
// PREVENTS: a teardown that tells the peer why and then leaks everything else --
// a keepalive chain still writing to a dead session, a connect-retry timer
// firing against a connection that no longer exists, a half-open socket, and an
// FSM still reading Established so the routes learned over it are never
// withdrawn.
//
// RFC requirement: RFC4271-8.2.2-2 positive -- Run's exit calls
// Timers.StopAll, whose stopConnectRetryTimerLocked zeroes the ConnectRetryTimer
// (internal/component/bgp/fsm/timer.go, StopAll).
// RFC requirement: RFC4271-8.2.2-3 positive -- the same StopAll releases the
// BGP resources the session holds, of which the KeepaliveTimer is the
// externally visible one: it stops writing KEEPALIVEs.
// RFC requirement: RFC4271-8.2.2-4 positive -- the cancel goroutine woken by
// the errChan signal closes the connection, backed by Run's own defer
// s.closeConn (internal/component/bgp/reactor/session.go, Run).
// RFC requirement: RFC4271-8.2.2-5 positive -- the callback's
// logFSMEvent(EventHoldTimerExpires) drives the FSM to Idle from every state
// that can hold an armed hold timer (internal/component/bgp/fsm/fsm.go).
func TestRFC4271HoldExpiryRunsTheEvent10ActionList(t *testing.T) {
	session, runResult, drainErr, wire := event10Established(t, 300*time.Millisecond)

	select {
	case err := <-runResult:
		require.Same(t, ErrHoldTimerExpired, err)
	case <-time.After(runExitDeadline):
		t.Fatal("RFC 4271 Section 8.2.2 Event 10: the hold timer expired and Run " +
			"never returned, so none of the action list ran")
	}

	assert.False(t, session.timers.IsConnectRetryTimerRunning(),
		"RFC4271-8.2.2-2: Event 10 sets the ConnectRetryTimer to zero; a timer left "+
			"armed here fires against a connection that no longer exists")
	assert.False(t, session.timers.IsKeepaliveTimerRunning(),
		"RFC4271-8.2.2-3: Event 10 releases all BGP resources; a KeepaliveTimer left "+
			"running keeps writing KEEPALIVEs to a session torn down for silence")
	assert.False(t, session.timers.IsHoldTimerRunning(),
		"RFC4271-8.2.2-3: the hold timer is a BGP resource too, and this expiry is final")
	assert.Equal(t, fsm.StateIdle, session.State(),
		"RFC4271-8.2.2-5: Event 10 changes the state to Idle, which is what withdraws "+
			"the routes learned over this connection")
	requireConnClosed(t, drainErr) // RFC4271-8.2.2-4: drops the TCP connection

	// The action list is ORDERED: the NOTIFICATION is its first item and the
	// connection drop its fourth, so the peer must have been told before the
	// socket went away. Reading it off the same capture that just proved the
	// close is what ties the two together.
	sent := collectWire(wire)
	var sawHoldExpired bool
	for off := 0; off+message.HeaderLen+2 <= len(sent); {
		hdr, err := message.ParseHeader(sent[off : off+message.HeaderLen])
		if err != nil || hdr.Length < message.HeaderLen {
			break
		}
		if hdr.Type == msgtype.TypeNOTIFICATION &&
			sent[off+message.HeaderLen] == uint8(message.NotifyHoldTimerExpired) {
			sawHoldExpired = true
		}
		off += int(hdr.Length)
	}
	assert.True(t, sawHoldExpired,
		"RFC 4271 Section 8.2.2 Event 10 lists the Hold Timer Expired NOTIFICATION "+
			"BEFORE it drops the TCP connection, so the peer must have read one off "+
			"this connection before it closed")
}

// TestRFC4271NoHoldExpiryLeavesTheSessionIntact is the negative polarity for
// all four clauses at once: none of the Event 10 actions may run until Event 10
// has actually fired.
//
// VALIDATES: RFC 4271 Section 8.2.2 -- the action list is bound to
// HoldTimer_Expires. An Established session inside its negotiated hold time
// keeps its timers, its socket and its state.
//
// PREVENTS: reading the positive test as satisfied by an implementation that
// tears sessions down unconditionally. Every assertion below is the exact
// inverse of one above, on a session that differs only in whether the hold
// timer has expired.
//
// RFC requirement: RFC4271-8.2.2-2 negative -- the ConnectRetryTimer is zeroed
// BY the expiry: an armed one survives while the session is up.
// RFC requirement: RFC4271-8.2.2-3 negative -- BGP resources are released BY
// the expiry: the KeepaliveTimer keeps running while the session is up, which
// is what keeps the peer's own hold timer fed.
// RFC requirement: RFC4271-8.2.2-4 negative -- the TCP connection is dropped BY
// the expiry, not by establishment.
// RFC requirement: RFC4271-8.2.2-5 negative -- the state changes to Idle BY the
// expiry; before it the session is Established.
func TestRFC4271NoHoldExpiryLeavesTheSessionIntact(t *testing.T) {
	// A hold time far longer than this test runs: the timer is armed and will
	// not fire, which is the only difference from the positive case.
	session, runResult, drainErr, _ := event10Established(t, 10*time.Minute)

	select {
	case err := <-runResult:
		t.Fatalf("Run returned (%v) with the hold timer still armed: nothing may "+
			"tear an Established session down before its hold time is up", err)
	case <-time.After(300 * time.Millisecond):
	}

	assert.True(t, session.timers.IsConnectRetryTimerRunning(),
		"RFC4271-8.2.2-2 negative: the ConnectRetryTimer is zeroed by Event 10, "+
			"so an armed one must survive a session that has not expired")
	assert.True(t, session.timers.IsKeepaliveTimerRunning(),
		"RFC4271-8.2.2-3 negative: BGP resources are released by Event 10, so the "+
			"KeepaliveTimer must still be running on a live session")
	assert.True(t, session.timers.IsHoldTimerRunning(),
		"RFC4271-8.2.2-3 negative: the hold timer is armed and has not expired")
	assert.Equal(t, fsm.StateEstablished, session.State(),
		"RFC4271-8.2.2-5 negative: the state changes to Idle on Event 10, not before")

	select {
	case err := <-drainErr:
		t.Fatalf("the connection closed (%v) with the hold timer still armed: "+
			"RFC4271-8.2.2-4 drops it on Event 10, not on establishment", err)
	default:
	}
}

// rfc4271UnknownAttrUpdate builds a well-formed announce UPDATE for 10.0.0.0/24 whose
// path attributes end with one extra attribute carrying the caller's flags and code.
func rfc4271UnknownAttrUpdate(flags, code byte) []byte {
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP, well-known transitive
		0x40, 0x02, 0x00, // AS_PATH (empty), well-known transitive
		0x40, 0x03, 0x04, 0xc0, 0x00, 0x02, 0x01, // NEXT_HOP = 192.0.2.1, well-known transitive
	}
	attrs = append(attrs, flags, code, 0x03, 0x01, 0x02, 0x03)
	return makeUpdateBody(nil, attrs, []byte{24, 10, 0, 0})
}

// rfc4271PublishedFlags returns the flags octet of one attribute in the UPDATE ze
// publishes: the bytes every downstream consumer sees and every peer is sent.
func rfc4271PublishedFlags(t *testing.T, body []byte, code byte) byte {
	t.Helper()
	sections, err := wire.ParseUpdateSections(body)
	require.NoError(t, err, "the published UPDATE body must still parse into sections")
	section := sections.Attrs(body)
	for pos := 0; pos+3 <= len(section); {
		flags := section[pos]
		hdr, valLen := 3, int(section[pos+2])
		if flags&0x10 != 0 {
			require.LessOrEqual(t, pos+4, len(section))
			hdr, valLen = 4, int(section[pos+2])<<8|int(section[pos+3])
		}
		if section[pos+1] == code {
			return flags
		}
		pos += hdr + valLen
	}
	t.Fatalf("attribute %d is not in the published UPDATE: %x", code, section)
	return 0
}

// TestRFC4271PartialSetOnUnrecognizedTransitiveOptional drives the real receive path with
// an attribute ze has no meaning for, sent as optional transitive with Partial clear.
//
// VALIDATES: the UPDATE ze retains and propagates carries that attribute with the Partial
// bit set to 1, and carries it with its value and its Optional/Transitive bits intact.
//
// PREVENTS: relaying an unrecognized transitive optional attribute as though ze understood
// it, which tells every downstream AS the information is complete when ze never read it.
//
// RFC requirement: RFC4271-5-3 positive -- enforceRFC7606 stamps the bit through
// publishBase before the UPDATE is published (internal/component/bgp/reactor/
// session_validation.go, publishBase -> attribute.SetPartialOnUnrecognizedTransitive).
func TestRFC4271PartialSetOnUnrecognizedTransitiveOptional(t *testing.T) {
	const unknownCode = 250
	require.False(t, attribute.AttributeCode(unknownCode).Recognized(),
		"the fixture only tests the requirement while ze has no meaning for this code")

	s := newValidateSession()
	wu, action, err := s.enforceRFC7606(wireu.NewWireUpdate(rfc4271UnknownAttrUpdate(0xC0, unknownCode), 0))
	require.NoError(t, err)
	require.Equal(t, message.RFC7606ActionNone, action,
		"an unrecognized transitive optional attribute is accepted, not an error")

	flags := rfc4271PublishedFlags(t, wu.Payload(), unknownCode)
	assert.Equal(t, byte(0xE0), flags,
		"RFC 4271 Section 5: an unrecognized transitive optional attribute must be passed "+
			"along with the Partial bit set to 1, and its Optional and Transitive bits kept")
}

// TestRFC4271PartialNotSetOnRecognizedOrNonTransitive drives the same producer with the
// three classes outside the unknown-transitive condition.
//
// VALIDATES: a well-known attribute, an optional non-transitive attribute and a RECOGNIZED
// optional transitive attribute all leave the receive path with the Partial bit still 0.
//
// PREVENTS: setting Partial on well-known or non-transitive attributes while
// stamping unknown attributes. Recognized COMMUNITY is a separate software control.
//
// RFC requirement: RFC4271-5-3 negative -- enforceRFC7606 via publishBase stamps Partial
// only on unrecognized optional transitive attributes: well-known ORIGIN, optional
// non-transitive MED and recognized optional transitive COMMUNITIES leave the receive
// path with Partial clear (internal/core/bgp/attribute/partial.go,
// SetPartialOnUnrecognizedTransitive).
// RFC requirement: RFC4271-4.3-2 positive -- the Partial bit stays 0 on a well-known
// attribute and on an optional non-transitive one after the receive path has run.
func TestRFC4271PartialNotSetOnRecognizedOrNonTransitive(t *testing.T) {
	s := newValidateSession()
	// MED (4) is optional NON-transitive; COMMUNITIES (8) is a RECOGNIZED optional
	// transitive attribute. Both ride the same UPDATE as the well-known ORIGIN.
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN, well-known transitive
		0x40, 0x02, 0x00, // AS_PATH, well-known transitive
		0x40, 0x03, 0x04, 0xc0, 0x00, 0x02, 0x01, // NEXT_HOP, well-known transitive
		0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0x0a, // MED, optional non-transitive
		0xC0, 0x08, 0x04, 0xff, 0xff, 0xff, 0x01, // COMMUNITIES, recognized optional transitive
	}
	body := makeUpdateBody(nil, attrs, []byte{24, 10, 0, 0})

	wu, action, err := s.enforceRFC7606(wireu.NewWireUpdate(body, 0))
	require.NoError(t, err)
	require.Equal(t, message.RFC7606ActionNone, action)

	assert.Equal(t, byte(0x40), rfc4271PublishedFlags(t, wu.Payload(), byte(attribute.AttrOrigin)),
		"RFC 4271 Section 4.3: the Partial bit must be 0 for a well-known attribute")
	assert.Equal(t, byte(0x80), rfc4271PublishedFlags(t, wu.Payload(), byte(attribute.AttrMED)),
		"RFC 4271 Section 4.3: the Partial bit must be 0 for an optional non-transitive attribute")
	assert.Equal(t, byte(0xC0), rfc4271PublishedFlags(t, wu.Payload(), byte(attribute.AttrCommunity)),
		"RFC 4271 Section 5 stamps UNRECOGNIZED attributes only: a recognized optional "+
			"transitive attribute keeps the Partial bit the sender chose")
}

// TestRFC4271PartialFromPreviousASNeverCleared drives the receive path with the bit
// already set by an upstream AS, on both a recognized and an unrecognized attribute.
//
// VALIDATES: neither the stamp nor the publish path ever writes a 0 into the Partial bit.
//
// PREVENTS: a normalizing rewrite that recomputes flags from the attribute's type and so
// downgrades partial information to complete as it crosses ze.
//
// RFC requirement: RFC4271-5-4 positive -- a Partial bit set to 1 by a previous AS survives
// the receive path on a recognized transitive optional attribute
// (internal/core/bgp/attribute/partial.go: the stamp only ORs the bit in, it never clears).
func TestRFC4271PartialFromPreviousASNeverCleared(t *testing.T) {
	const unknownCode = 251
	s := newValidateSession()
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN
		0x40, 0x02, 0x00, // AS_PATH
		0x40, 0x03, 0x04, 0xc0, 0x00, 0x02, 0x01, // NEXT_HOP
		0xE0, 0x08, 0x04, 0xff, 0xff, 0xff, 0x01, // COMMUNITIES with Partial already set
		0xE0, unknownCode, 0x02, 0x01, 0x02, // unrecognized transitive optional, Partial set
	}
	body := makeUpdateBody(nil, attrs, []byte{24, 10, 0, 0})

	wu, action, err := s.enforceRFC7606(wireu.NewWireUpdate(body, 0))
	require.NoError(t, err)
	require.Equal(t, message.RFC7606ActionNone, action)

	assert.Equal(t, byte(0xE0), rfc4271PublishedFlags(t, wu.Payload(), byte(attribute.AttrCommunity)),
		"RFC 4271 Section 5: a Partial bit set by a previous AS must not be set back to 0")
	assert.Equal(t, byte(0xE0), rfc4271PublishedFlags(t, wu.Payload(), unknownCode),
		"an unrecognized attribute that already carried the bit keeps it, unchanged")
}

// rfc4271PublishedCodes returns the attribute codes of the UPDATE ze publishes, in wire
// order. Unlike rfc4271PublishedFlags it does not fail on an absent code, because the
// requirement below is about what is NOT there.
func rfc4271PublishedCodes(t *testing.T, body []byte) []byte {
	t.Helper()
	sections, err := wire.ParseUpdateSections(body)
	require.NoError(t, err, "the published UPDATE body must still parse into sections")
	section := sections.Attrs(body)

	var codes []byte
	for pos := 0; pos+3 <= len(section); {
		flags := section[pos]
		hdr, valLen := 3, int(section[pos+2])
		if flags&0x10 != 0 {
			require.LessOrEqual(t, pos+4, len(section))
			hdr, valLen = 4, int(section[pos+2])<<8|int(section[pos+3])
		}
		codes = append(codes, section[pos+1])
		pos += hdr + valLen
	}
	return codes
}

// TestRFC4271UnrecognizedNonTransitiveIsNotPassedAlong drives the real receive path with an
// attribute ze has no meaning for, sent as optional NON-transitive.
//
// VALIDATES: the UPDATE ze retains and propagates does not carry that attribute at all, and
// still parses with its remaining attributes intact.
//
// PREVENTS: relaying a peer's private non-transitive attribute to third parties, which is
// the one thing the Transitive bit exists to stop. The attribute reaches an AS its sender
// never addressed, and ze cannot say what it means because it never read it.
//
// RFC requirement: RFC4271-5-5 positive -- publishBase drops it before the UPDATE is
// published (internal/component/bgp/reactor/session_validation.go, publishBase ->
// message.UnrecognizedNonTransitiveRanges).
func TestRFC4271UnrecognizedNonTransitiveIsNotPassedAlong(t *testing.T) {
	unknownCode := byte(0)
	for code := 255; code > 0; code-- {
		if !attribute.AttributeCode(code).Recognized() {
			unknownCode = byte(code)
			break
		}
	}
	require.NotZero(t, unknownCode, "ze recognizes every attribute code, so this "+
		"requirement has no input that can exercise it")

	s := newValidateSession()
	// 0x80 is Optional, Transitive clear.
	wu, action, err := s.enforceRFC7606(wireu.NewWireUpdate(rfc4271UnknownAttrUpdate(0x80, unknownCode), 0))
	require.NoError(t, err)
	require.Equal(t, message.RFC7606ActionNone, action,
		"an unrecognized non-transitive optional attribute is quietly ignored, not an error")

	codes := rfc4271PublishedCodes(t, wu.Payload())
	assert.NotContains(t, codes, unknownCode,
		"RFC 4271 Section 5: \"Unrecognized non-transitive optional attributes MUST be "+
			"quietly ignored and not passed along to other BGP peers\"")
	assert.Equal(t, []byte{
		byte(attribute.AttrOrigin), byte(attribute.AttrASPath), byte(attribute.AttrNextHop),
	}, codes, "the remaining attributes must survive the rewrite, in order")
}

// TestRFC4271TheNonTransitiveDropSparesEveryOtherClass is the discrimination half. A drop
// keyed on the Optional bit alone, or on the Transitive bit alone, passes the test above
// and fails this one.
//
// VALIDATES: a well-known attribute, a RECOGNIZED optional non-transitive attribute, and an
// unrecognized optional TRANSITIVE attribute all survive to the published UPDATE.
//
// PREVENTS: dropping MULTI_EXIT_DISC, which Section 5 names as the example of a
// non-transitive attribute a speaker DOES recognize, and dropping the unrecognized
// transitive attribute the very same sentence requires ze to pass along.
//
// RFC requirement: RFC4271-5-5 negative -- the drop is conditioned on the attribute being
// unrecognized AND optional AND non-transitive, so none of the three excluded classes is
// removed (internal/component/bgp/message/rfc4271_nontransitive.go,
// UnrecognizedNonTransitiveRanges).
func TestRFC4271TheNonTransitiveDropSparesEveryOtherClass(t *testing.T) {
	// Searched rather than hardcoded: which codes ze implements changes as plugins
	// register, and a fixture that names a code ze has since learned tests nothing.
	unknownTransitive := byte(0)
	for code := 255; code > 0; code-- {
		if !attribute.AttributeCode(code).Recognized() {
			unknownTransitive = byte(code)
			break
		}
	}
	require.NotZero(t, unknownTransitive, "ze recognizes every attribute code, so this "+
		"requirement has no input that can exercise it")

	s := newValidateSession()
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN, well-known
		0x40, 0x02, 0x00, // AS_PATH, well-known
		0x40, 0x03, 0x04, 0xc0, 0x00, 0x02, 0x01, // NEXT_HOP, well-known
		0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0x0a, // MED, RECOGNIZED optional non-transitive
	}
	attrs = append(attrs, 0xC0, unknownTransitive, 0x02, 0xaa, 0xbb) // unrecognized optional transitive
	body := makeUpdateBody(nil, attrs, []byte{24, 10, 0, 0})

	wu, action, err := s.enforceRFC7606(wireu.NewWireUpdate(body, 0))
	require.NoError(t, err)
	require.Equal(t, message.RFC7606ActionNone, action)

	codes := rfc4271PublishedCodes(t, wu.Payload())
	assert.Contains(t, codes, byte(attribute.AttrMED),
		"Section 5's rule is about attributes ze could not read; MULTI_EXIT_DISC is the "+
			"example it gives of a non-transitive attribute a speaker DOES recognize")
	assert.Contains(t, codes, unknownTransitive,
		"the same sentence requires an unrecognized TRANSITIVE optional attribute to be "+
			"passed along, so the drop must not reach it")
	assert.Contains(t, codes, byte(attribute.AttrOrigin),
		"a well-known attribute is never optional and is never dropped here")
}
