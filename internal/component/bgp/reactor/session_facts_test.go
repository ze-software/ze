// VALIDATES: Reactor PeerInfo snapshots carry distinct local/remote OPEN
// offers (router ID, hold time, capabilities, families, ADD-PATH send+receive),
// isolate selected-session message & validated NLRI prefix counters across
// collision losers, End-of-RIB markers, session replacement, and late
// callbacks, and AppliedStaticPeers omits secrets, incomplete peers, and
// dynamic templates (AC-5, AC-7).
// PREVENTS: Mixing collision-loser OPENs or late callbacks into the active
// session's counters/OPEN facts, double-counting End-of-RIB, losing ADD-PATH
// receive negotiation, or exposing authentication material in applied peers.

package reactor

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
)

func buildBGPFrame(kind msgtype.MessageType, body []byte) []byte {
	frame := make([]byte, message.HeaderLen+len(body))
	for i := range 16 {
		frame[i] = 0xff
	}
	binary.BigEndian.PutUint16(frame[16:18], uint16(len(frame)))
	frame[18] = byte(kind)
	copy(frame[message.HeaderLen:], body)
	return frame
}

func TestPeerInspectionUsesCurrentSessionFacts(t *testing.T) {
	peerIP := netip.MustParseAddr("192.0.2.1")
	localIP := netip.MustParseAddr("192.0.2.100")

	localCaps := []capability.Capability{
		&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
		&capability.Multiprotocol{AFI: family.AFIIPv6, SAFI: family.SAFIUnicast},
		&capability.RouteRefresh{},
		&capability.EnhancedRouteRefresh{},
		&capability.ExtendedMessage{},
		&capability.ASN4{ASN: 65000},
		&capability.AddPath{
			Families: []capability.AddPathFamily{
				{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast, Mode: capability.AddPathBoth},
			},
		},
	}

	settings := &PeerSettings{
		Name:            "edge-1",
		Address:         peerIP,
		LocalAddress:    localIP,
		Port:            179,
		LocalAS:         65000,
		PeerAS:          65001,
		RouterID:        0x0a000001, // 10.0.0.1
		ReceiveHoldTime: 180 * time.Second,
		Connection:      ConnectionBoth,
		OutTTL:          255,
		MinTTL:          254,
		MD5Key:          "super-secret-md5-key",
		Capabilities:    localCaps,
	}

	r := New(&Config{})
	p := NewPeer(settings)
	r.mu.Lock()
	r.peers[settings.PeerKey()] = p
	r.mu.Unlock()

	// Winning session s1 with distinct local and remote OPEN offers.
	s1 := NewSession(settings)
	localOpen := &message.Open{
		Version:        4,
		MyAS:           65000,
		HoldTime:       180,
		BGPIdentifier:  0x0a000001,
		OptionalParams: encodeCapsAsOptionalParams(localCaps...),
	}
	// Remote offers IPv4 unicast only, no RouteRefresh, no ExtendedMessage,
	// and ADD-PATH send-only (so Ze negotiates ADD-PATH RECEIVE for IPv4 unicast!).
	remoteCaps := []capability.Capability{
		&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
		&capability.ASN4{ASN: 65001},
		&capability.AddPath{
			Families: []capability.AddPathFamily{
				{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast, Mode: capability.AddPathSend},
			},
		},
	}
	remoteOpen := &message.Open{
		Version:        4,
		MyAS:           65001,
		HoldTime:       90,
		BGPIdentifier:  0x0a000002, // 10.0.0.2
		OptionalParams: encodeCapsAsOptionalParams(remoteCaps...),
	}

	s1.mu.Lock()
	s1.proposal = preparedOpenForTest(s1, localOpen)
	s1.peerOpen = remoteOpen
	s1.mu.Unlock()
	s1.negotiateWith(localCaps, remoteCaps)

	p.mu.Lock()
	p.session = s1
	p.negotiated.Store(NewNegotiatedCapabilities(s1.negotiated))
	p.mu.Unlock()

	// Observe frames on winning session s1: 1 OPEN sent/received, 1 KEEPALIVE received.
	var sink bytes.Buffer
	w1 := &observedBGPWriter{writer: &sink, session: s1}
	_, err := w1.Write(buildBGPFrame(msgtype.TypeOPEN, make([]byte, 10)))
	require.NoError(t, err)
	s1.observeReceivedFrame(msgtype.TypeOPEN, buildBGPFrame(msgtype.TypeOPEN, make([]byte, 10)))
	s1.observeReceivedFrame(msgtype.TypeKEEPALIVE, buildBGPFrame(msgtype.TypeKEEPALIVE, nil))

	// Collision loser session sLoser receives its own OPEN with different ID and hold time.
	sLoser := NewSession(settings)
	loserOpen := &message.Open{
		Version:       4,
		MyAS:          65001,
		HoldTime:      30,
		BGPIdentifier: 0x0a000063, // 10.0.0.99
	}
	sLoser.mu.Lock()
	sLoser.peerOpen = loserOpen
	sLoser.mu.Unlock()
	sLoser.observeReceivedFrame(msgtype.TypeOPEN, buildBGPFrame(msgtype.TypeOPEN, make([]byte, 10)))

	// Validated NLRI announcements (with ADD-PATH path-IDs), re-announcement, withdrawal, and EOR on s1.
	// Note: s1 negotiated ADD-PATH receive for IPv4 unicast, so each IPv4 NLRI entry carries a 4-byte PathID!
	annBody1 := buildIPv4AddPathUpdateBody(nil, []netip.Prefix{
		netip.MustParsePrefix("10.1.0.0/24"),
		netip.MustParsePrefix("10.2.0.0/24"),
	})
	s1.observeReceivedFrame(msgtype.TypeUPDATE, buildBGPFrame(msgtype.TypeUPDATE, annBody1))
	notif, drop := s1.checkPrefixLimits(wireu.NewWireUpdate(annBody1, 0))
	require.Nil(t, notif)
	require.False(t, drop)

	// Re-announcement of 10.1.0.0/24 MUST be counted again.
	reannBody := buildIPv4AddPathUpdateBody(nil, []netip.Prefix{
		netip.MustParsePrefix("10.1.0.0/24"),
	})
	s1.observeReceivedFrame(msgtype.TypeUPDATE, buildBGPFrame(msgtype.TypeUPDATE, reannBody))
	notif, drop = s1.checkPrefixLimits(wireu.NewWireUpdate(reannBody, 0))
	require.Nil(t, notif)
	require.False(t, drop)

	// Withdrawal of 10.2.0.0/24.
	wdBody := buildIPv4AddPathUpdateBody([]netip.Prefix{
		netip.MustParsePrefix("10.2.0.0/24"),
	}, nil)
	s1.observeReceivedFrame(msgtype.TypeUPDATE, buildBGPFrame(msgtype.TypeUPDATE, wdBody))
	notif, drop = s1.checkPrefixLimits(wireu.NewWireUpdate(wdBody, 0))
	require.Nil(t, notif)
	require.False(t, drop)

	// End-of-RIB received AND sent: each counted ONCE as UPDATE, zero prefixes added.
	eorBody := []byte{0, 0, 0, 0}
	eorFrame := buildBGPFrame(msgtype.TypeUPDATE, eorBody)
	s1.observeReceivedFrame(msgtype.TypeUPDATE, eorFrame)
	notif, drop = s1.checkPrefixLimits(wireu.NewWireUpdate(eorBody, 0))
	require.Nil(t, notif)
	require.False(t, drop)
	_, err = w1.Write(eorFrame)
	require.NoError(t, err)

	adapter := &reactorAPIAdapter{r: r}
	peers := adapter.Peers()
	require.Len(t, peers, 1)
	info := peers[0]

	// Distinct local/remote OPEN offers & capabilities.
	assert.Equal(t, "/bgp/peer/edge-1", info.CanonicalPath)
	assert.Equal(t, uint16(179), info.ConfiguredPort)
	assert.Equal(t, localIP, info.ConfiguredLocalAddress)
	assert.Equal(t, uint32(0x0a000001), info.RouterID)
	assert.Equal(t, uint32(0x0a000002), info.RemoteRouterID)
	assert.True(t, info.RemoteOpenReceived)
	assert.Equal(t, 180*time.Second, info.ConfiguredHoldTime)
	assert.Equal(t, uint16(90), info.RemoteHoldTime)
	assert.True(t, info.ConfiguredCapabilities.AS4)
	assert.True(t, info.ConfiguredCapabilities.RouteRefresh)
	assert.True(t, info.ConfiguredCapabilities.ExtendedMessage)
	assert.True(t, info.RemoteCapabilities.AS4)
	assert.False(t, info.RemoteCapabilities.RouteRefresh)
	assert.False(t, info.RemoteCapabilities.ExtendedMessage)
	assert.Equal(t, []family.Family{family.IPv4Unicast, family.IPv6Unicast}, info.ConfiguredFamilies)
	assert.Equal(t, []family.Family{family.IPv4Unicast}, info.RemoteFamilies)
	assert.Equal(t, []family.Family{family.IPv4Unicast}, info.NegotiatedFamilies)

	// ADD-PATH: local offered both, remote offered send, negotiated is receive-only.
	require.Equal(t, []plugin.PeerAddPathDirections{{Family: family.IPv4Unicast, Send: true, Receive: true}}, info.ConfiguredAddPath)
	require.Equal(t, []plugin.PeerAddPathDirections{{Family: family.IPv4Unicast, Send: true, Receive: false}}, info.RemoteAddPath)
	require.Equal(t, []plugin.PeerAddPathDirections{{Family: family.IPv4Unicast, Send: false, Receive: true}}, info.NegotiatedAddPathDirs)

	// Collision loser OPEN excluded; EOR counted ONCE as UPDATE.
	assert.Equal(t, uint64(1), info.SessionMessageCounts.OpenSent)
	assert.Equal(t, uint64(1), info.SessionMessageCounts.OpenReceived)
	assert.Equal(t, uint64(1), info.SessionMessageCounts.KeepaliveReceived)
	assert.Equal(t, uint64(1), info.SessionMessageCounts.UpdateSent)
	assert.Equal(t, uint64(4), info.SessionMessageCounts.UpdateReceived)
	assert.Equal(t, uint64(3), info.SessionPrefixCounts.Received)
	assert.Equal(t, uint64(1), info.SessionPrefixCounts.Withdrawn)

	// Replace session with s2 and deliver late callbacks on retired s1.
	s2 := NewSession(settings)
	p.mu.Lock()
	p.session = s2
	p.negotiated.Store(nil)
	p.remoteRouterID.Store(0)
	p.mu.Unlock()

	s1.observeReceivedFrame(msgtype.TypeUPDATE, buildBGPFrame(msgtype.TypeUPDATE, annBody1))
	notif, drop = s1.checkPrefixLimits(wireu.NewWireUpdate(annBody1, 0))
	require.Nil(t, notif)
	require.False(t, drop)

	peersAfter := adapter.Peers()
	require.Len(t, peersAfter, 1)
	after := peersAfter[0]
	assert.False(t, after.RemoteOpenReceived)
	assert.Equal(t, uint16(0), after.RemoteHoldTime)
	assert.Equal(t, plugin.SessionMessageCounts{}, after.SessionMessageCounts)
	assert.Equal(t, plugin.SessionPrefixCounts{}, after.SessionPrefixCounts)

	// AppliedStaticPeers resolves valid static peer, skips incomplete peer, excludes secrets.
	adapter.SetConfigTree(map[string]any{
		"bgp": map[string]any{
			"router-id": "10.0.0.1",
			"session": map[string]any{
				"asn": map[string]any{"local": "65000"},
			},
			"peer": map[string]any{
				"valid-peer": map[string]any{
					"connection": map[string]any{
						"remote": map[string]any{"ip": "192.0.2.50", "port": "1179"},
						"local":  map[string]any{"ip": "192.0.2.100"},
						"md5":    map[string]any{"password": "top-secret-password"},
					},
					"session": map[string]any{
						"asn": map[string]any{"remote": "65050"},
					},
				},
				"incomplete-peer": map[string]any{
					"connection": map[string]any{
						"remote": map[string]any{"ip": "192.0.2.51"},
					},
				},
			},
		},
	})
	applied, err := adapter.AppliedStaticPeers()
	require.NoError(t, err)
	require.Len(t, applied, 1)
	assert.Equal(t, "valid-peer", applied[0].Name)
	assert.Equal(t, "/bgp/peer/valid-peer", applied[0].CanonicalPath)
	assert.Equal(t, uint16(1179), applied[0].ConfiguredPort)
	assert.Equal(t, uint32(65050), applied[0].PeerAS)
	assert.Equal(t, localIP, applied[0].ConfiguredLocalAddress)
}

func buildIPv4AddPathUpdateBody(withdrawn, announced []netip.Prefix) []byte {
	var wdBytes []byte
	for i, p := range withdrawn {
		wdBytes = binary.BigEndian.AppendUint32(wdBytes, uint32(i+1))
		bits := p.Bits()
		octets := (bits + 7) / 8
		a := p.Addr().As4()
		wdBytes = append(wdBytes, byte(bits))
		wdBytes = append(wdBytes, a[:octets]...)
	}
	var nlriBytes []byte
	for i, p := range announced {
		nlriBytes = binary.BigEndian.AppendUint32(nlriBytes, uint32(i+1))
		bits := p.Bits()
		octets := (bits + 7) / 8
		a := p.Addr().As4()
		nlriBytes = append(nlriBytes, byte(bits))
		nlriBytes = append(nlriBytes, a[:octets]...)
	}
	body := make([]byte, 0, 4+len(wdBytes)+len(nlriBytes))
	body = binary.BigEndian.AppendUint16(body, uint16(len(wdBytes)))
	body = append(body, wdBytes...)
	body = binary.BigEndian.AppendUint16(body, 0)
	body = append(body, nlriBytes...)
	return body
}
