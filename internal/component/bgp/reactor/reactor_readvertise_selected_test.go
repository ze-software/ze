// Design: docs/architecture/bgp/interface-event-reactions.md -- ordinary selected refresh on RFC 2545 condition flip
// Design: docs/architecture/plugin/rib-storage-design.md -- settled selected family refresh and direct-row inclusion
// RFC: standards/rfc/short/rfc2545.md -- Section 3 link-local next-hop inclusion condition
// RFC: standards/rfc/short/rfc7313.md -- Section 4 BoRR/EoRR bracket covering the whole family
// Related: reactor_readvertise.go -- runOrdinaryReadvertisePass, runRefeedLocalIfAvailable
// Related: reactor_readvertise_test.go -- burst coalescing, attribution, stale-scope, and diagnostic tests
package reactor

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginmgr "github.com/ze-software/ze/internal/component/plugin/manager"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	selectedFlipLocalIP       = "2001:db8:1::1"
	selectedFlipLocalLL       = "fe80::1"
	selectedFlipDestIP        = "2001:db8:1::2"
	selectedFlipSourceIP      = "2001:db8:1::3"
	selectedFlipSubnet        = "2001:db8:1::/64"
	selectedFlipOffLink       = "2001:db8:1::1/128"
	selectedFlipRIBProcess    = "bgp-rib"
	selectedFlipAdjRIBIn      = "bgp-adj-rib-in"
	selectedFlipRIBReceive    = "update state refresh"
	selectedFlipAdjRIBReceive = "update-received state"
	selectedFlipSocketRunner  = "test-bgp-rib-selected-flip-socket"
)

// tcpAddrPipeConn wraps a net.Pipe endpoint with concrete TCP local/remote
// addresses so connectedTransport populates session.transport.local and
// NextHopSelf routes resolve on the established session.
type tcpAddrPipeConn struct {
	net.Conn
	local  *net.TCPAddr
	remote *net.TCPAddr
}

func (c *tcpAddrPipeConn) LocalAddr() net.Addr  { return c.local }
func (c *tcpAddrPipeConn) RemoteAddr() net.Addr { return c.remote }

type selectedFlipConnectOpts struct {
	families       []family.Family
	enhancedRR     bool
	routeRefresh   bool
	addPathV6Recv  bool
	extNextHopV4V6 bool
}

// selectedFlipLiveOpts configures a real ordinary-destination live fixture.
type selectedFlipLiveOpts struct {
	socketTransport bool
	enhancedRR      bool
	addPathV6       bool
	staticRoutes    []StaticRoute
	defaultOrigV6   bool
	pluginRoutes    []PluginRoute
}

type selectedFlipFixture struct {
	r         *Reactor
	srv       *pluginserver.Server
	api       *reactorAPIAdapter
	addresses *fakeAddressTable
	source    *lowLivePeer
	dest      *lowLivePeer
}

type capturedUpdateEntry struct {
	key        adjOutKey
	nextHop    []byte
	attrs      []byte
	nlriBytes  []byte
	rawBody    []byte
	multiprot  bool
	sectionLen int
}

type capturedBracket struct {
	borrCount  int
	eorrCount  int
	updates    []capturedUpdateEntry
	otherFams  []family.Family
	v4Messages int
}

func selectedFlipStart(t *testing.T, opts selectedFlipLiveOpts) *selectedFlipFixture {
	t.Helper()

	HaveEveryLocalAddress(t)
	addresses := &fakeAddressTable{prefixes: []netip.Prefix{netip.MustParsePrefix(selectedFlipSubnet)}}
	addresses.install(t)
	neighbors := &lateNeighborTable{}
	neighbors.install(t)

	loc := locrib.Default()
	require.NotNil(t, loc)
	connected := netip.MustParsePrefix(selectedFlipSubnet)
	protocol := redistevents.RegisterProtocol("rfc2545-selected-flip-test")
	t.Cleanup(func() { loc.Remove(family.IPv6Unicast, connected, protocol, 0) })

	sourceSettings := acceptingLiveSettings(t, selectedFlipSourceIP, 65000, 65001)
	destSettings := acceptingLiveSettings(t, selectedFlipDestIP, 65000, 65002)
	destSettings.ExportPolicy = setExportNextHopSelf(destSettings.ExportPolicy)

	sourceSettings.LocalAddress = netip.MustParseAddr(selectedFlipLocalIP)
	sourceSettings.LinkLocal = netip.MustParseAddr(selectedFlipLocalLL)
	sourceSettings.Capabilities = []capability.Capability{
		&capability.ASN4{ASN: 65000},
		&capability.Multiprotocol{AFI: family.AFIIPv6, SAFI: family.SAFIUnicast},
	}

	destSettings.LocalAddress = netip.MustParseAddr(selectedFlipLocalIP)
	destSettings.LinkLocal = netip.MustParseAddr(selectedFlipLocalLL)
	destCaps := []capability.Capability{
		&capability.ASN4{ASN: 65000},
		&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
		&capability.Multiprotocol{AFI: family.AFIIPv6, SAFI: family.SAFIUnicast},
		&capability.RouteRefresh{},
	}
	if opts.enhancedRR {
		destCaps = append(destCaps, &capability.EnhancedRouteRefresh{})
	}
	if opts.addPathV6 {
		destCaps = append(destCaps, &capability.AddPath{
			Families: []capability.AddPathFamily{{
				AFI:  family.AFIIPv6,
				SAFI: family.SAFIUnicast,
				Mode: capability.AddPathSend,
			}},
		})
	}
	destSettings.Capabilities = destCaps
	destSettings.StaticRoutes = opts.staticRoutes
	if opts.defaultOrigV6 {
		destSettings.DefaultOriginate = map[string]bool{family.IPv6Unicast.String(): true}
	}
	destSettings.PluginRoutes = opts.pluginRoutes

	lowLiveAttachProcess(t, sourceSettings, selectedFlipRIBProcess, selectedFlipRIBReceive)
	lowLiveAttachProcess(t, sourceSettings, selectedFlipAdjRIBIn, selectedFlipAdjRIBReceive)
	lowLiveAttachProcess(t, destSettings, selectedFlipRIBProcess, selectedFlipRIBReceive)
	lowLiveAttachProcess(t, destSettings, selectedFlipAdjRIBIn, selectedFlipAdjRIBReceive)

	ribReg := registry.Lookup(selectedFlipRIBProcess)
	require.NotNil(t, ribReg)

	configured := DisseminationPeersFromSettings([]*PeerSettings{sourceSettings, destSettings})
	graph := buildTestDisseminationGraph(t, configured)
	owner, err := graph.ResolveDisseminationOwner(configured[1].Addr, SelectedDisseminationRole,
		[]pluginserver.DisseminationProcess{{
			Name:         selectedFlipRIBProcess,
			Claims:       ribReg.Claims,
			Declarations: ribReg.Dissemination,
		}})
	require.NoError(t, err)
	require.Equal(t, selectedFlipRIBProcess, owner.Name())
	destSettings.DisseminationOwner = owner

	if opts.socketTransport {
		snap := registry.Snapshot()
		t.Cleanup(func() { registry.Restore(snap) })
		socketReg := *ribReg
		socketReg.Name = selectedFlipSocketRunner
		origRun := ribReg.RunEngine
		socketReg.RunEngine = func(conn net.Conn) int {
			return origRun(selectedRefreshSocketConn{conn})
		}
		require.NoError(t, registry.Register(socketReg))
	}

	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	r.SetListenerFactory(lateNeighborListenerFactory{})
	require.NoError(t, r.AddPeer(sourceSettings))
	require.NoError(t, r.AddPeer(destSettings))

	adapter := &reactorAPIAdapter{r: r}
	ribCfg := plugin.PluginConfig{
		Name:     selectedFlipRIBProcess,
		Internal: true,
		Encoder:  plugin.EncodingJSON,
	}
	if opts.socketTransport {
		ribCfg.Run = selectedFlipSocketRunner
	}
	configs := []plugin.PluginConfig{
		ribCfg,
		{Name: selectedFlipAdjRIBIn, Internal: true, Encoder: plugin.EncodingJSON},
	}
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{Plugins: configs}, adapter)
	require.NoError(t, err)
	mgr := pluginmgr.NewManager()
	require.NoError(t, mgr.StartAll(context.Background(), nil, nil))
	srv.SetProcessSpawner(mgr)
	require.NoError(t, srv.StartWithContext(context.Background()))
	t.Cleanup(srv.Stop)

	for _, name := range []string{selectedFlipRIBProcess, selectedFlipAdjRIBIn} {
		require.Eventually(t, func() bool {
			pm := srv.ProcessManager()
			return pm != nil && pm.Get(keytest.Default(name)) != nil
		}, 5*time.Second, 10*time.Millisecond, "plugin %s never spawned", name)
	}

	r.SetPluginServer(srv)
	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })

	// Use a short cooldown so consecutive watch flips in one subtest run quickly.
	destPeer := r.peers[destSettings.PeerKey()]
	sourcePeer := r.peers[sourceSettings.PeerKey()]
	destPeer.readvertiseCooldown = 15 * time.Millisecond

	startBorrowedPeers(t, r, srv)

	ribProc := srv.ProcessManager().Get(keytest.Default(selectedFlipRIBProcess))
	require.NotNil(t, ribProc)
	if opts.socketTransport {
		require.False(t, ribProc.Conn().HasBridge(), "socket transport subtest must cross public socket RPC")
	} else {
		require.True(t, ribProc.Conn().HasBridge(), "direct-bridge subtest must use DirectBridge")
	}

	require.Same(t, loc, locrib.Default())
	loc.Insert(family.IPv6Unicast, connected, locrib.Path{Source: protocol})
	require.True(t, igpcost.Resolve(loc, netip.MustParseAddr(selectedFlipSourceIP)).Resolved)

	source := selectedFlipConnect(t, sourcePeer, 0x0a000003, selectedFlipConnectOpts{
		families: []family.Family{family.IPv6Unicast},
	})
	dest := selectedFlipConnect(t, destPeer, 0x0a000002, selectedFlipConnectOpts{
		families:      []family.Family{family.IPv4Unicast, family.IPv6Unicast},
		routeRefresh:  true,
		enhancedRR:    opts.enhancedRR,
		addPathV6Recv: opts.addPathV6,
	})

	require.True(t, dest.peer.ordinarySelectedExport(), "destination must use ordinary selected output")
	require.Equal(t, selectedFlipRIBProcess, dest.peer.selectedOwnerSnapshot().owner.Name())

	lowEventually(t, func() bool {
		addresses.mu.Lock()
		defer addresses.mu.Unlock()
		return len(addresses.watches) != 0
	}, "address watch running")
	lowEventually(t, func() bool {
		return r.neighborWatchState().status == neighborWatchRunning
	}, "neighbor watch running")

	// Synchronize the initial modeled /64 subnet through the real watch callback.
	addresses.signal()
	lowEventually(t, func() bool {
		scope := dest.peer.llScope.Load()
		if scope == nil {
			return false
		}
		return scope.peerOnLink && len(scope.connected) == 1 && scope.connected[0] == connected
	}, "initial /64 subnet published to destination")

	return &selectedFlipFixture{
		r:         r,
		srv:       srv,
		api:       adapter,
		addresses: addresses,
		source:    source,
		dest:      dest,
	}
}

func selectedFlipConnect(t *testing.T, peer *Peer, identifier uint32, opts selectedFlipConnectOpts) *lowLivePeer {
	t.Helper()
	lowEventually(t, func() bool { return peer.SessionState() == fsm.StateActive }, "peer Active")

	serverRaw, remote := net.Pipe()
	server := &tcpAddrPipeConn{
		Conn:   serverRaw,
		local:  &net.TCPAddr{IP: net.ParseIP(selectedFlipLocalIP), Port: 179},
		remote: &net.TCPAddr{IP: net.ParseIP(peer.Settings().Address.String()), Port: 49152},
	}
	live := &lowLivePeer{peer: peer, remote: remote, stopped: make(chan struct{})}
	live.startCapture(t)
	t.Cleanup(func() {
		_ = remote.Close() //nolint:errcheck // test pipe cleanup may already be closed
		_ = server.Close() //nolint:errcheck // test pipe cleanup may already be closed
		<-live.stopped
	})

	require.NoError(t, peer.acceptConnection(server))

	peerAS := peer.Settings().PeerAS
	caps := []capability.Capability{&capability.ASN4{ASN: peerAS}}
	for _, fam := range opts.families {
		caps = append(caps, &capability.Multiprotocol{AFI: fam.AFI, SAFI: fam.SAFI})
	}
	if opts.routeRefresh || opts.enhancedRR {
		caps = append(caps, &capability.RouteRefresh{})
	}
	if opts.enhancedRR {
		caps = append(caps, &capability.EnhancedRouteRefresh{})
	}
	if opts.addPathV6Recv {
		caps = append(caps, &capability.AddPath{
			Families: []capability.AddPathFamily{{
				AFI:  family.AFIIPv6,
				SAFI: family.SAFIUnicast,
				Mode: capability.AddPathReceive,
			}},
		})
	}
	if opts.extNextHopV4V6 {
		caps = append(caps, &capability.ExtendedNextHop{
			Families: []capability.ExtendedNextHopFamily{{
				NLRIAFI:    family.AFIIPv4,
				NLRISAFI:   family.SAFIUnicast,
				NextHopAFI: family.AFIIPv6,
			}},
		})
	}

	optParams, extended, err := capability.PackOptionalParams([]capability.OptionalParam{
		capability.CapabilitiesParam(caps),
	})
	require.NoError(t, err)

	open := &message.Open{
		Version:        4,
		MyAS:           uint16(peerAS),
		HoldTime:       90,
		BGPIdentifier:  identifier,
		OptionalParams: optParams,
		ExtendedParams: extended,
	}
	live.send(t, message.PackTo(open, nil))
	lowEventually(t, func() bool { return peer.SessionState() == fsm.StateOpenConfirm }, "OPEN accepted")
	live.send(t, message.PackTo(message.NewKeepalive(), nil))
	lowEventually(t, func() bool { return peer.State() == PeerStateEstablished && !peer.pendingSync() }, "initial sync complete")
	return live
}

func liveFrameCount(peer *lowLivePeer) int {
	peer.mu.Lock()
	defer peer.mu.Unlock()
	return len(peer.frames)
}

func liveFramesSince(peer *lowLivePeer, from int) [][]byte {
	peer.mu.Lock()
	defer peer.mu.Unlock()
	if from >= len(peer.frames) {
		return nil
	}
	out := make([][]byte, len(peer.frames)-from)
	for i := from; i < len(peer.frames); i++ {
		out[i-from] = bytes.Clone(peer.frames[i])
	}
	return out
}

func parseV6BracketFrames(t *testing.T, frames [][]byte, addPathV6, requireBracket bool) capturedBracket {
	t.Helper()
	var res capturedBracket
	inBracket := !requireBracket
	var scratch [nlrisplit.PrefixKeyScratchSize]byte

	for _, frame := range frames {
		require.GreaterOrEqual(t, len(frame), message.HeaderLen)
		msgType := msgtype.MessageType(frame[18])
		require.NotEqual(t, msgtype.TypeNOTIFICATION, msgType, "condition flip must never emit NOTIFICATION")
		body := frame[message.HeaderLen:]

		switch msgType {
		case msgtype.TypeROUTEREFRESH:
			require.Len(t, body, 4)
			afi := family.AFI(binary.BigEndian.Uint16(body[0:2]))
			subtype := message.RouteRefreshSubtype(body[2])
			safi := family.SAFI(body[3])
			fam := family.Family{AFI: afi, SAFI: safi}
			if fam == family.IPv4Unicast {
				res.v4Messages++
			}
			if fam != family.IPv6Unicast {
				res.otherFams = append(res.otherFams, fam)
				continue
			}
			switch subtype {
			case message.RouteRefreshBoRR:
				res.borrCount++
				inBracket = true
			case message.RouteRefreshEoRR:
				res.eorrCount++
				if requireBracket {
					inBracket = false
				}
			case message.RouteRefreshNormal:
				// A plain refresh request is neither bracket marker.
			default:
			}
		case msgtype.TypeUPDATE:
			upd, err := message.UnpackUpdate(body)
			require.NoError(t, err)
			if len(upd.NLRI) > 0 || len(upd.WithdrawnRoutes) > 0 {
				res.v4Messages++
				res.otherFams = append(res.otherFams, family.IPv4Unicast)
			}
			if _, _, unreach, hasUnreach := attribute.AttrFind(upd.PathAttributes, attribute.AttrMPUnreachNLRI); hasUnreach {
				if len(unreach) >= 3 {
					fam := family.Family{
						AFI:  family.AFI(binary.BigEndian.Uint16(unreach[0:2])),
						SAFI: family.SAFI(unreach[2]),
					}
					if fam == family.IPv4Unicast {
						res.v4Messages++
					}
					if fam != family.IPv6Unicast {
						res.otherFams = append(res.otherFams, fam)
					}
				}
			}
			_, _, reach, hasReach := attribute.AttrFind(upd.PathAttributes, attribute.AttrMPReachNLRI)
			if !hasReach {
				continue
			}
			require.GreaterOrEqual(t, len(reach), 5)
			fam := family.Family{
				AFI:  family.AFI(binary.BigEndian.Uint16(reach[0:2])),
				SAFI: family.SAFI(reach[2]),
			}
			nhLen := int(reach[3])
			require.GreaterOrEqual(t, len(reach), 5+nhLen)
			nhBytes := bytes.Clone(reach[4 : 4+nhLen])
			nlriSec := reach[5+nhLen:]
			if len(nlriSec) == 0 {
				continue
			}
			if fam == family.IPv4Unicast {
				res.v4Messages++
			}
			if fam != family.IPv6Unicast {
				res.otherFams = append(res.otherFams, fam)
				continue
			}
			if !inBracket {
				continue
			}
			split := nlrisplit.Get(family.IPv6Unicast)
			require.NotNil(t, split)
			_, splitErr := split(nlriSec, addPathV6, func(raw []byte) bool {
				var pathID uint32
				native := raw
				if addPathV6 {
					pathID = binary.BigEndian.Uint32(raw[:4])
					native = raw[4:]
				}
				var key adjOutKey
				key.addPath = addPathV6
				require.NoError(t, fwdPathKeyFor(&key.path, family.IPv6Unicast, pathID, native, false, scratch[:]))
				res.updates = append(res.updates, capturedUpdateEntry{
					key:        key,
					nextHop:    nhBytes,
					attrs:      bytes.Clone(upd.PathAttributes),
					nlriBytes:  bytes.Clone(native),
					rawBody:    bytes.Clone(body),
					multiprot:  true,
					sectionLen: len(nlriSec),
				})
				return true
			})
			require.NoError(t, splitErr)
		case msgtype.TypeOPEN, msgtype.TypeNOTIFICATION, msgtype.TypeKEEPALIVE:
			// Session messages carry no refresh marker and no route to capture.
		default:
		}
	}
	return res
}

func v6AdjOutKey(t *testing.T, pfx netip.Prefix, pathID uint32, addPath bool) adjOutKey {
	t.Helper()
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	var key adjOutKey
	key.addPath = addPath
	raw := encodeV6PrefixNLRI(pfx)
	require.NoError(t, fwdPathKeyFor(&key.path, family.IPv6Unicast, pathID, raw, false, scratch[:]))
	return key
}

func encodeV6PrefixNLRI(pfx netip.Prefix) []byte {
	bits := pfx.Bits()
	addr := pfx.Addr().As16()
	octets := (bits + 7) / 8
	out := make([]byte, 1+octets)
	out[0] = byte(bits)
	copy(out[1:], addr[:octets])
	return out
}

func assertBracketMatchesAdjOut(t *testing.T, peer *Peer, bracket capturedBracket, wantNH []byte, expectedKeys ...adjOutKey) {
	t.Helper()

	byKey := make(map[adjOutKey]capturedUpdateEntry, len(bracket.updates))
	for i := range bracket.updates {
		byKey[bracket.updates[i].key] = bracket.updates[i]
	}

	// Verify every IPv6 unicast record in peer.adjOut.routes was announced inside
	// the bracket with the exact evidence adjOut holds. The evidence of a route a
	// source owns is its received digest (recordNLRI, keepReceivedDigest), and
	// that of a local route is its announceSignature bytes.
	peer.adjOut.mu.Lock()
	adjOutV6 := make(map[adjOutKey]storedAdjOutEvidence)
	for k, entry := range peer.adjOut.routes {
		if k.path.family != family.IPv6Unicast {
			continue
		}
		adjOutV6[k] = storedAdjOutEvidence{
			signature: bytes.Clone(entry.signature),
			received:  entry.owner.source != nil,
		}
	}
	peer.adjOut.mu.Unlock()

	require.GreaterOrEqual(t, len(adjOutV6), len(expectedKeys), "adjOut must retain every expected IPv6 route")
	for _, wantKey := range expectedKeys {
		_, presentInAdjOut := adjOutV6[wantKey]
		assert.True(t, presentInAdjOut, "expected key %+v missing from adjOut.routes", wantKey)
	}
	for k, stored := range adjOutV6 {
		got, announced := byKey[k]
		require.True(t, announced, "adjOut IPv6 route %+v was missing from refresh bracket", k)
		if wantNH != nil {
			assert.Equal(t, wantNH, got.nextHop, "route %+v carried unexpected next hop inside bracket", k)
		}
		if len(stored.signature) == 0 {
			continue
		}
		if stored.received {
			digest, ok := bracketReceivedDigest(got)
			require.True(t, ok, "bracket UPDATE digest must read for received %+v", k)
			assert.Equal(t, stored.signature, digest, "bracket UPDATE body for received %+v disagreed with adjOut.routes digest", k)
			continue
		}
		sig, ok := announceSignature(got.attrs, family.IPv6Unicast, got.sectionLen, got.multiprot)
		require.True(t, ok, "bracket UPDATE signature must parse for %+v", k)
		assert.True(t, sig.equal(stored.signature), "bracket UPDATE body for %+v disagreed with adjOut.routes signature", k)
	}
}

// storedAdjOutEvidence is one Adj-RIB-Out slot's duplicate evidence, copied
// under the table lock, and whether a source owns the slot. Ownership decides
// how the evidence reads: a source-owned slot's signature "is a digest and
// never local attribute bytes" (sameReceivedBytes).
type storedAdjOutEvidence struct {
	signature []byte
	received  bool
}

// bracketReceivedDigest recomputes, through the producer's own walk
// (readReceivedDigest), the digest recordNLRI keeps for a received IPv6 route
// from the final attributes a bracket UPDATE carried, its MP_REACH next hop
// included. The stale level leads the digest: every route of this fixture is
// fresh (no graceful restart), and fresh is level 0, the level the product
// reads for a selected fresh write (selectedFreshMeta) and for a write that
// carries no level.
func bracketReceivedDigest(got capturedUpdateEntry) ([]byte, bool) {
	w := &adjOutWrite{session: &Session{sentMeta: map[string]any{metaStaleKey: uint8(0)}}}
	w.walk = adjOutSectionWalk{
		family:        family.IPv6Unicast,
		multiprotocol: got.multiprot,
		attrs:         got.attrs,
		sectionOctets: got.sectionLen,
	}
	digest := w.receivedDigest()
	if digest == nil {
		return nil, false
	}
	return bytes.Clone(digest), true
}

func waitV6EoRRSince(t *testing.T, peer *lowLivePeer, from int) {
	t.Helper()
	lowEventually(t, func() bool {
		frames := liveFramesSince(peer, from)
		for _, frame := range frames {
			if len(frame) < message.HeaderLen+4 {
				continue
			}
			if msgtype.MessageType(frame[18]) != msgtype.TypeROUTEREFRESH {
				continue
			}
			body := frame[message.HeaderLen:]
			afi := family.AFI(binary.BigEndian.Uint16(body[0:2]))
			subtype := message.RouteRefreshSubtype(body[2])
			safi := family.SAFI(body[3])
			if afi == family.AFIIPv6 && safi == family.SAFIUnicast && subtype == message.RouteRefreshEoRR {
				return true
			}
		}
		return false
	}, "ipv6/unicast EoRR marker")
}

func showSentRowsForPeer(t *testing.T, srv *pluginserver.Server, peerAddr string) []map[string]any {
	t.Helper()
	raw := fixtureRIBCommand(t, srv, "show rib bgp | limit peer "+peerAddr+" | advertised")
	var envelope struct {
		Routes []map[string]any `json:"routes"`
	}
	require.NoError(t, json.Unmarshal(raw, &envelope))
	return envelope.Routes
}

func writeDirectV6SelfRow(t *testing.T, api *reactorAPIAdapter, dest *Peer, pfx netip.Prefix, pathID uint32, addPath bool) {
	t.Helper()
	ab := attribute.NewBuilder()
	ab.SetOrigin(uint8(attribute.OriginIGP))
	ab.SetASPath([]uint32{65000})
	ab.SetMED(77)
	n := nlri.NewINET(family.IPv6Unicast, pfx, pathID, addPath)
	batch := bgptypes.NLRIBatch{
		Family:  family.IPv6Unicast,
		NLRIs:   []nlri.NLRI{n},
		NextHop: bgptypes.NewNextHopSelf(),
		Attrs:   ab,
	}
	out := &rpc.UpdateRouteOutput{}
	err := api.writeDirectAnnounceNLRIBatch(
		t.Context(),
		[]*Peer{dest},
		&batch,
		plugin.OperatorSender(),
		ab.ToAttributes(),
		&attribute.ASPath{Segments: []attribute.ASPathSegment{{Type: attribute.ASSequence, ASNs: []uint32{65000}}}},
		PeerStateEstablished,
		out,
	)
	require.NoError(t, err)
	require.Equal(t, uint32(1), out.Announced)
}

func drainRIBEvents(t *testing.T, srv *pluginserver.Server) {
	t.Helper()
	proc := srv.ProcessManager().Get(keytest.Default(selectedFlipRIBProcess))
	require.NotNil(t, proc)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	require.NoError(t, proc.DrainEventsApplied(ctx))
}

// TestRFC2545SelectedRefreshOnFlip proves AC-6, AC-8, and AC-10 end-to-end on
// an authenticated ordinary selecting provider (bgp-rib):
//   - Core flip + BoRR/EoRR bracket completeness across writers W1-W7 (elected
//     learned, scoped origin intake, configured static, default-originate,
//     configured plugin-family, and direct non-selected local row) on BOTH
//     DirectBridge and socket/JSON transports, with zero messages for
//     non-candidate IPv4 unicast without RFC 8950.
//   - Direct row (W7) carries its rebuilt post-flip next hop inside the bracket
//     and preserves its resolved IP next hop in show rib bgp | advertised.
//   - Received ROUTE-REFRESH and clear bgp rib out controls include W7 inside
//     their BoRR/EoRR brackets.
//   - Without Enhanced Route Refresh negotiated, flip delivers every route of
//     the family with zero BoRR/EoRR markers.
//   - With ADD-PATH send negotiated, a dispatcher-written path and a direct
//     path of the same prefix plus a direct-only prefix all appear inside the
//     BoRR/EoRR bracket.
//   - A configured static route whose next hop stops resolving is withdrawn by
//     the flip's static pass before refresh-selected and is absent from the
//     bracket and adjOut after EoRR.
//   - Missing refresh-selected command or command held by a non-owner process
//     raises doctor-bgp-next-hop-readvertise, emits zero frames, and never
//     falls back to OnPeerExportPolicy.
//
// RFC requirement: RFC7313-4-2 positive -- on an ordinary destination with Enhanced Route Refresh, every Adj-RIB-Out writer of the refreshed IPv6 unicast family (learned W1/W2, static W4, default-originate W5, direct local W6/W7, ADD-PATH) is re-advertised inside the BoRR/EoRR bracket before EoRR closes it, across received ROUTE-REFRESH, clear bgp rib out, and condition-flip refresh-selected.
// RFC requirement: RFC2545-3-3 positive -- when the shared IPv6 subnet flips from absent to present and back on an ordinary destination, every candidate-family writer (W1-W7) re-advertises in place with the 32-octet global+link-local pair when on-link and the 16-octet global alone when off-link.
//
// VALIDATES: AC-6, AC-8, AC-10 — ordinary condition-flip orchestration, direct
// row refeed-local rebuild, full-family BoRR/EoRR completeness across all three
// refresh causes, ADD-PATH coexistence, static unresolved withdrawal ordering,
// and fail-closed owner authentication.
// PREVENTS: Missing direct rows inside BoRR/EoRR brackets, stale direct-row
// next hops, cross-family IPv4 leakage, or silent fallback to OnPeerExportPolicy.
func TestRFC2545SelectedRefreshOnFlip(t *testing.T) {
	w1Prefix := netip.MustParsePrefix("2001:db8:100::/48")
	w2Prefix := netip.MustParsePrefix("2001:db8:200::/48")
	w4Prefix := netip.MustParsePrefix("2001:db8:400::/48")
	w5Prefix := netip.MustParsePrefix("::/0")
	w6Prefix := netip.MustParsePrefix("2001:db8:600::/48")
	w7Prefix := netip.MustParsePrefix("2001:db8:700::/48")
	v4Control := netip.MustParsePrefix("198.51.100.0/24")

	nhGlobal := netip.MustParseAddr(selectedFlipLocalIP).AsSlice()
	nhPair := append(bytes.Clone(nhGlobal), netip.MustParseAddr(selectedFlipLocalLL).AsSlice()...)

	for _, tc := range []struct {
		name            string
		socketTransport bool
		runControls     bool
	}{
		{"direct-bridge", false, true},
		{"socket-json", true, false},
	} {
		t.Run("transport/"+tc.name, func(t *testing.T) {
			f := selectedFlipStart(t, selectedFlipLiveOpts{
				socketTransport: tc.socketTransport,
				enhancedRR:      true,
				staticRoutes: []StaticRoute{
					{Prefix: w4Prefix, NextHop: bgptypes.NewNextHopSelf()},
					staticRouteAt(v4Control.String(), "192.0.2.1"),
				},
				defaultOrigV6: true,
				pluginRoutes: []PluginRoute{{
					Family:  family.IPv6Unicast.String(),
					IsIPv6:  true,
					NLRI:    encodeV6PrefixNLRI(w6Prefix),
					NextHop: netip.MustParseAddr(selectedFlipLocalIP),
				}},
			})

			// W1: elected learned route from source peer.
			f.source.send(t, message.PackTo(&message.Update{
				PathAttributes: mixedAttrs(mixedReach(byte(family.SAFIUnicast), netip.MustParseAddr(selectedFlipSourceIP).AsSlice(), encodeV6PrefixNLRI(w1Prefix))),
			}, nil))

			// W2: scoped origin intake through AnnounceNLRIBatchResult.
			w2Batch := bgptypes.NLRIBatch{
				Family:  family.IPv6Unicast,
				NLRIs:   []nlri.NLRI{nlri.NewINET(family.IPv6Unicast, w2Prefix, 0, false)},
				NextHop: bgptypes.NewNextHopSelf(),
				Wire:    attribute.NewAttributesWire([]byte{0x40, 1, 1, 0, 0x40, 2, 0}, bgpctx.APIContextID),
			}
			w2Res, err := f.api.AnnounceNLRIBatchResult(t.Context(), selector.ParseDefault(f.dest.peer.addrString), w2Batch, plugin.OperatorSender())
			require.NoError(t, err)
			require.Equal(t, uint32(1), w2Res.Announced)
			require.Len(t, w2Res.Admissions, 1, "W2 must enter bgp-rib scoped origin intake")

			// W7: direct non-selected local row written straight to the destination.
			writeDirectV6SelfRow(t, f.api, f.dest.peer, w7Prefix, 0, false)

			allV6Keys := []adjOutKey{
				v6AdjOutKey(t, w1Prefix, 0, false),
				v6AdjOutKey(t, w2Prefix, 0, false),
				v6AdjOutKey(t, w4Prefix, 0, false),
				v6AdjOutKey(t, w5Prefix, 0, false),
				v6AdjOutKey(t, w6Prefix, 0, false),
				v6AdjOutKey(t, w7Prefix, 0, false),
			}

			// Wait until all 6 IPv6 writers are installed in adjOut and applied in bgp-rib.
			lowEventually(t, func() bool {
				f.dest.peer.adjOut.mu.Lock()
				defer f.dest.peer.adjOut.mu.Unlock()
				for _, k := range allV6Keys {
					if _, ok := f.dest.peer.adjOut.routes[k]; !ok {
						return false
					}
				}
				return true
			}, "all W1-W7 IPv6 routes installed in adjOut")
			drainRIBEvents(t, f.srv)
			ordinaryBoundaryCapture(t, f.dest)

			// Verify initial flip from /64 (32-octet pair) -> /128 (16-octet global).
			beforeLoss := liveFrameCount(f.dest)
			f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink)})
			f.addresses.signal()
			waitV6EoRRSince(t, f.dest, beforeLoss)
			ordinaryBoundaryCapture(t, f.dest)
			drainRIBEvents(t, f.srv)

			lossBracket := parseV6BracketFrames(t, liveFramesSince(f.dest, beforeLoss), false, true)
			assert.Equal(t, 1, lossBracket.borrCount, "flip must open exactly one IPv6 unicast BoRR")
			assert.Equal(t, 1, lossBracket.eorrCount, "flip must close exactly one IPv6 unicast EoRR")
			assert.Equal(t, 0, lossBracket.v4Messages, "non-candidate IPv4 unicast must emit zero messages on flip")
			assert.Empty(t, lossBracket.otherFams, "no non-candidate family may emit messages on flip")
			assertBracketMatchesAdjOut(t, f.dest.peer, lossBracket, nhGlobal, allV6Keys...)

			// Verify show rib bgp | advertised holds the rebuilt direct row (resolved IP, never "self").
			sentRows := showSentRowsForPeer(t, f.srv, f.dest.peer.addrString)
			foundW7Sent := false
			for _, row := range sentRows {
				if row["prefix"] == w7Prefix.String() {
					foundW7Sent = true
					assert.Equal(t, selectedFlipLocalIP, row["next-hop"], "show rib bgp | advertised must keep resolved IP next hop for W7")
				}
			}
			assert.True(t, foundW7Sent, "W7 direct row must appear in show rib bgp | advertised")

			// Flip back /128 -> /64 and verify W7 (and all writers) carry the 32-octet pair inside the bracket.
			beforeGain := liveFrameCount(f.dest)
			f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipSubnet)})
			f.addresses.signal()
			waitV6EoRRSince(t, f.dest, beforeGain)
			ordinaryBoundaryCapture(t, f.dest)
			drainRIBEvents(t, f.srv)

			gainBracket := parseV6BracketFrames(t, liveFramesSince(f.dest, beforeGain), false, true)
			assert.Equal(t, 1, gainBracket.borrCount)
			assert.Equal(t, 1, gainBracket.eorrCount)
			assert.Equal(t, 0, gainBracket.v4Messages)
			assertBracketMatchesAdjOut(t, f.dest.peer, gainBracket, nhPair, allV6Keys...)

			if tc.runControls {
				// Control 1: Received ROUTE-REFRESH includes W7 and every adjOut IPv6 route inside BoRR/EoRR.
				beforeRR := liveFrameCount(f.dest)
				f.dest.send(t, message.PackTo(&message.RouteRefresh{
					AFI:     family.AFIIPv6,
					Subtype: message.RouteRefreshNormal,
					SAFI:    family.SAFIUnicast,
				}, nil))
				waitV6EoRRSince(t, f.dest, beforeRR)
				ordinaryBoundaryCapture(t, f.dest)

				rrBracket := parseV6BracketFrames(t, liveFramesSince(f.dest, beforeRR), false, true)
				assert.Equal(t, 1, rrBracket.borrCount, "received ROUTE-REFRESH must emit BoRR")
				assert.Equal(t, 1, rrBracket.eorrCount, "received ROUTE-REFRESH must emit EoRR")
				assert.Equal(t, 0, rrBracket.v4Messages)
				assertBracketMatchesAdjOut(t, f.dest.peer, rrBracket, nhPair, allV6Keys...)

				// Control 2: clear bgp rib out includes W7 and every adjOut IPv6 route inside BoRR/EoRR.
				beforeClear := liveFrameCount(f.dest)
				fixtureRIBCommand(t, f.srv, "clear bgp rib out", f.dest.peer.addrString, "family", family.IPv6Unicast.String())
				waitV6EoRRSince(t, f.dest, beforeClear)
				ordinaryBoundaryCapture(t, f.dest)

				clearBracket := parseV6BracketFrames(t, liveFramesSince(f.dest, beforeClear), false, true)
				assert.Equal(t, 1, clearBracket.borrCount, "clear bgp rib out must emit BoRR")
				assert.Equal(t, 1, clearBracket.eorrCount, "clear bgp rib out must emit EoRR")
				assert.Equal(t, 0, clearBracket.v4Messages)
				assertBracketMatchesAdjOut(t, f.dest.peer, clearBracket, nhPair, allV6Keys...)
			}

			ownershipLiveEstablished(t, []*lowLivePeer{f.source, f.dest})
		})
	}

	t.Run("without-enhanced-route-refresh", func(t *testing.T) {
		f := selectedFlipStart(t, selectedFlipLiveOpts{
			enhancedRR: false,
			staticRoutes: []StaticRoute{
				{Prefix: w4Prefix, NextHop: bgptypes.NewNextHopSelf()},
			},
			defaultOrigV6: true,
		})
		require.False(t, f.dest.peer.negotiated.Load().EnhancedRouteRefresh)

		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(mixedReach(byte(family.SAFIUnicast), netip.MustParseAddr(selectedFlipSourceIP).AsSlice(), encodeV6PrefixNLRI(w1Prefix))),
		}, nil))
		writeDirectV6SelfRow(t, f.api, f.dest.peer, w7Prefix, 0, false)

		wantKeys := []adjOutKey{
			v6AdjOutKey(t, w1Prefix, 0, false),
			v6AdjOutKey(t, w4Prefix, 0, false),
			v6AdjOutKey(t, w5Prefix, 0, false),
			v6AdjOutKey(t, w7Prefix, 0, false),
		}
		lowEventually(t, func() bool {
			f.dest.peer.adjOut.mu.Lock()
			defer f.dest.peer.adjOut.mu.Unlock()
			for _, k := range wantKeys {
				if _, ok := f.dest.peer.adjOut.routes[k]; !ok {
					return false
				}
			}
			return true
		}, "routes installed before unbracketed flip")
		drainRIBEvents(t, f.srv)
		ordinaryBoundaryCapture(t, f.dest)

		before := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink)})
		f.addresses.signal()

		lowEventually(t, func() bool {
			got := parseV6BracketFrames(t, liveFramesSince(f.dest, before), false, false)
			seen := make(map[adjOutKey]bool, len(got.updates))
			for _, u := range got.updates {
				if bytes.Equal(u.nextHop, nhGlobal) {
					seen[u.key] = true
				}
			}
			for _, k := range wantKeys {
				if !seen[k] {
					return false
				}
			}
			return true
		}, "all routes re-advertised with 16-octet global next hop without Enhanced Route Refresh")
		ordinaryBoundaryCapture(t, f.dest)

		unbracketed := parseV6BracketFrames(t, liveFramesSince(f.dest, before), false, false)
		assert.Equal(t, 0, unbracketed.borrCount, "unnegotiated Enhanced Route Refresh must emit zero BoRR markers")
		assert.Equal(t, 0, unbracketed.eorrCount, "unnegotiated Enhanced Route Refresh must emit zero EoRR markers")
		assertBracketMatchesAdjOut(t, f.dest.peer, unbracketed, nhGlobal, wantKeys...)
		ownershipLiveEstablished(t, []*lowLivePeer{f.source, f.dest})
	})

	t.Run("add-path", func(t *testing.T) {
		f := selectedFlipStart(t, selectedFlipLiveOpts{
			enhancedRR: true,
			addPathV6:  true,
		})
		require.True(t, f.dest.peer.addPathFor(family.IPv6Unicast), "destination must negotiate ADD-PATH send for IPv6 unicast")

		sharedPrefix := netip.MustParsePrefix("2001:db8:500::/48")
		directOnlyPrefix := netip.MustParsePrefix("2001:db8:501::/48")

		// Dispatcher-written path for sharedPrefix via source peer.
		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(mixedReach(byte(family.SAFIUnicast), netip.MustParseAddr(selectedFlipSourceIP).AsSlice(), encodeV6PrefixNLRI(sharedPrefix))),
		}, nil))

		// Wait for bgp-rib to write the selected path and read its assigned PathID.
		var selectedKey adjOutKey
		lowEventually(t, func() bool {
			f.dest.peer.adjOut.mu.Lock()
			defer f.dest.peer.adjOut.mu.Unlock()
			for k := range f.dest.peer.adjOut.routes {
				if k.path.family == family.IPv6Unicast && k.addPath {
					selectedKey = k
					return true
				}
			}
			return false
		}, "selected ADD-PATH route installed for shared prefix")

		selectedPathID := selectedKey.path.received
		directSharedPathID := selectedPathID + 1
		if directSharedPathID == 0 {
			directSharedPathID = 2
		}
		directOnlyPathID := directSharedPathID + 1

		// Write direct non-selected path for the SAME prefix AND for a direct-only prefix.
		writeDirectV6SelfRow(t, f.api, f.dest.peer, sharedPrefix, directSharedPathID, true)
		writeDirectV6SelfRow(t, f.api, f.dest.peer, directOnlyPrefix, directOnlyPathID, true)

		wantKeys := []adjOutKey{
			selectedKey,
			v6AdjOutKey(t, sharedPrefix, directSharedPathID, true),
			v6AdjOutKey(t, directOnlyPrefix, directOnlyPathID, true),
		}
		lowEventually(t, func() bool {
			f.dest.peer.adjOut.mu.Lock()
			defer f.dest.peer.adjOut.mu.Unlock()
			for _, k := range wantKeys {
				if _, ok := f.dest.peer.adjOut.routes[k]; !ok {
					return false
				}
			}
			return true
		}, "all three ADD-PATH entries installed in adjOut")
		drainRIBEvents(t, f.srv)
		ordinaryBoundaryCapture(t, f.dest)

		// Flip /64 -> /128: all three ADD-PATH entries must be announced inside BoRR/EoRR.
		beforeFlip := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink)})
		f.addresses.signal()
		waitV6EoRRSince(t, f.dest, beforeFlip)
		ordinaryBoundaryCapture(t, f.dest)

		bracket := parseV6BracketFrames(t, liveFramesSince(f.dest, beforeFlip), true, true)
		assert.Equal(t, 1, bracket.borrCount)
		assert.Equal(t, 1, bracket.eorrCount)
		assertBracketMatchesAdjOut(t, f.dest.peer, bracket, nhGlobal, wantKeys...)
		ownershipLiveEstablished(t, []*lowLivePeer{f.source, f.dest})
	})

	t.Run("static-route-unresolved-withdrawal", func(t *testing.T) {
		unresolvedStatic := netip.MustParsePrefix("2001:db8:410::/48")
		survivingStatic := netip.MustParsePrefix("2001:db8:411::/48")

		f := selectedFlipStart(t, selectedFlipLiveOpts{
			enhancedRR: true,
			staticRoutes: []StaticRoute{
				{Prefix: unresolvedStatic, NextHop: bgptypes.NewNextHopSelf()},
				{Prefix: survivingStatic, NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr(selectedFlipLocalIP))},
			},
		})

		unresolvedKey := v6AdjOutKey(t, unresolvedStatic, 0, false)
		survivingKey := v6AdjOutKey(t, survivingStatic, 0, false)
		lowEventually(t, func() bool {
			f.dest.peer.adjOut.mu.Lock()
			defer f.dest.peer.adjOut.mu.Unlock()
			_, hasU := f.dest.peer.adjOut.routes[unresolvedKey]
			_, hasS := f.dest.peer.adjOut.routes[survivingKey]
			return hasU && hasS
		}, "both static routes installed before unresolved flip")
		drainRIBEvents(t, f.srv)
		ordinaryBoundaryCapture(t, f.dest)

		// Clear connected local transport so NextHopSelf stops resolving for unresolvedStatic,
		// while explicit-next-hop survivingStatic remains valid.
		f.dest.peer.currentSession().transport.Store(&sessionTransport{})

		beforeFlip := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink)})
		f.addresses.signal()
		waitV6EoRRSince(t, f.dest, beforeFlip)
		ordinaryBoundaryCapture(t, f.dest)
		drainRIBEvents(t, f.srv)

		bracket := parseV6BracketFrames(t, liveFramesSince(f.dest, beforeFlip), false, true)
		assert.Equal(t, 1, bracket.borrCount)
		assert.Equal(t, 1, bracket.eorrCount)

		for _, u := range bracket.updates {
			assert.NotEqual(t, unresolvedKey, u.key, "withdrawn unresolved static route must be absent from refresh bracket")
		}
		assertBracketMatchesAdjOut(t, f.dest.peer, bracket, nhGlobal, survivingKey)

		f.dest.peer.adjOut.mu.Lock()
		_, stillInAdjOut := f.dest.peer.adjOut.routes[unresolvedKey]
		f.dest.peer.adjOut.mu.Unlock()
		assert.False(t, stillInAdjOut, "withdrawn static route must stay absent from adjOut after EoRR")
		ownershipLiveEstablished(t, []*lowLivePeer{f.source, f.dest})
	})

	t.Run("failure-refusal", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			addNonOwner bool
			wantMsg     string
		}{
			{
				name:        "missing-refresh-selected",
				addNonOwner: false,
				wantMsg:     "ordinary selecting owner does not register " + ribevents.RefreshSelectedCommand,
			},
			{
				name:        "non-owner-holds-refresh-selected",
				addNonOwner: true,
				wantMsg:     ribevents.RefreshSelectedCommand + " is not held by this destination's authenticated ordinary owner",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				report.ResetForTest()
				t.Cleanup(report.ResetForTest)

				snap := registry.Snapshot()
				t.Cleanup(func() { registry.Restore(snap) })

				const ownerProcName = "test-ordinary-no-refresh-owner"
				const rogueProcName = "test-ordinary-rogue-refresh-holder"
				decl := []rpc.DisseminationDecl{{
					Namespace:          "bgp",
					Role:               SelectedDisseminationRole,
					SourceReceive:      []string{"update-received", "state"},
					DestinationReceive: []string{"state", "refresh", "update-sent"},
					DestinationSend:    []string{"update"},
				}}
				require.NoError(t, registry.Register(registry.Registration{
					Name:          ownerProcName,
					Description:   "Ordinary selected owner without refresh-selected",
					Dissemination: decl,
					Sends:         testAllBGPSendDecls(),
					Receives:      testAllBGPReceiveDecls(),
					RunEngine: func(conn net.Conn) int {
						p := sdk.NewWithConn(ownerProcName, conn)
						if err := p.Run(context.Background(), &sdk.Registration{
							Dissemination: decl,
							Sends:         testAllBGPSendDecls(),
							Receives:      testAllBGPReceiveDecls(),
						}); err != nil {
							return 1
						}
						return 0
					},
					CLIHandler: func([]string) int { return 0 },
				}))

				var rogueCalled atomic.Int32
				procNames := []string{ownerProcName}
				if tc.addNonOwner {
					procNames = append(procNames, rogueProcName)
					require.NoError(t, registry.Register(registry.Registration{
						Name:        rogueProcName,
						Description: "Non-owner holding refresh-selected command",
						Sends:       testAllBGPSendDecls(),
						Receives:    testAllBGPReceiveDecls(),
						RunEngine: func(conn net.Conn) int {
							p := sdk.NewWithConn(rogueProcName, conn)
							p.OnExecuteCommand(func(_, _ string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
								rogueCalled.Add(1)
								return rpc.StatusDone, map[string]any{"settled": true}, nil
							})
							if err := p.Run(context.Background(), &sdk.Registration{
								Sends:    testAllBGPSendDecls(),
								Receives: testAllBGPReceiveDecls(),
								Commands: []sdk.CommandDecl{{Name: ribevents.RefreshSelectedCommand}},
							}); err != nil {
								return 1
							}
							return 0
						},
						CLIHandler: func([]string) int { return 0 },
					}))
				}

				r := New(&Config{LocalAS: 65000})
				peer, conn := newEstablishedIPv6TestPeer(t, selectedFlipDestIP, family.IPv6Unicast)
				peer.reactor = r
				peer.settings.Bus = testBusSelectedDest(ownerProcName)
				r.mu.Lock()
				r.peers[peer.Settings().PeerKey()] = peer
				r.mu.Unlock()

				srv := policyFinalPluginServer(t, r, procNames...)
				srv.UpdateDeliveryGraph("bgp", []pluginserver.DeliveryPeer{
					testDeliveryPeer(selectedFlipSourceIP, "", testBusSourceLease(ownerProcName)),
					testDeliveryPeer(peer.addrString, "", peer.settings.Bus),
				})
				peer.refreshForwardFacts()
				require.True(t, peer.ordinarySelectedExport(), "peer must be an authenticated ordinary destination")

				bindEvents := &exportReconcileTestBindEvents{}
				r.bindEvents = bindEvents

				before := len(conn.written())
				peer.runReadvertisePass(t.Context())

				rows := readvertiseDiagnostics()
				require.Len(t, rows, 1, "refusal must raise doctor-bgp-next-hop-readvertise")
				assert.Equal(t, CodeDoctorBGPNextHopReadvertise, rows[0].Code)
				assert.Contains(t, rows[0].Message, tc.wantMsg)
				assert.Equal(t, before, len(conn.written()), "refused pass must send nothing on the wire")
				assert.Equal(t, int32(0), rogueCalled.Load(), "non-owner refresh-selected handler must never be called")

				bindEvents.mu.Lock()
				policyCalls := len(bindEvents.calls)
				bindEvents.mu.Unlock()
				assert.Equal(t, 0, policyCalls, "ordinary readvertise refusal must never fall back to OnPeerExportPolicy")
			})
		}
	})
}
