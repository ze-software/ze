// Design: docs/architecture/bgp/interface-event-reactions.md -- profile-aware IPv6 next-hop re-advertisement and AIGP coexistence
// RFC: standards/rfc/short/rfc2545.md -- Section 3 link-local next-hop inclusion condition
// RFC: standards/rfc/short/rfc4659.md -- Section 3.2.1.1 VPN-IPv6 peer-only link-local condition
// RFC: standards/rfc/short/rfc7311.md -- Section 3.4.3 AIGP metric re-advertisement
// RFC: standards/rfc/short/rfc8950.md -- Section 4 Extended Next Hop IPv4-with-IPv6 eligibility
// Related: reactor_readvertise.go -- candidateReadvertiseFamilies, runReadvertisePass
// Related: aigp_readvertise.go -- noteAIGPWrite, replayAIGP
// Related: stale_readvertise_chain.go -- noteLinkScopeWrite
package reactor

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/ls"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/test/sim"
)

const (
	profileFlipLoopbackIP = "2001:db8:ffff::1"
	profileFlipV4NextHop  = "198.51.100.9"
	profileFlipV4Subnet   = "198.51.100.1/24"
)

// profileFlipListenerFactory binds modeled non-local IPv6 addresses (including
// the split-prefix loopback address) to loopback so Reactor.StartWithContext
// never fails trying to bind a synthetic IPv6 address on the test host.
type profileFlipListenerFactory struct{}

func (profileFlipListenerFactory) Listen(ctx context.Context, transport, address string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if host == selectedFlipLocalIP {
		return (network.RealListenerFactory{}).Listen(ctx, "tcp", "127.0.0.1:0")
	}
	if host == profileFlipLoopbackIP {
		return (network.RealListenerFactory{}).Listen(ctx, "tcp", "127.0.0.1:0")
	}
	return (network.RealListenerFactory{}).Listen(ctx, transport, address)
}

// readvertiseCooldownClock wraps readvertiseTestClock and signals armed every
// time Peer.waitReadvertiseCooldown arms its 1 s cooldown timer, and for no
// other timer. senderRecheck.run arms the same duration through the same
// Peer.newReadvertiseTimer, so the clock tells the two apart by caller. Starts
// ahead of real wall clock so net.Pipe SetWriteDeadline never spuriously expires.
type readvertiseCooldownClock struct {
	*readvertiseTestClock
	armed chan struct{}
}

func newReadvertiseCooldownClock() *readvertiseCooldownClock {
	return &readvertiseCooldownClock{
		readvertiseTestClock: &readvertiseTestClock{
			FakeClock: sim.NewFakeClock(time.Now().Add(time.Minute)),
		},
		armed: make(chan struct{}, 16),
	}
}

func (c *readvertiseCooldownClock) NewTimer(d time.Duration) clock.Timer {
	timer := c.readvertiseTestClock.NewTimer(d)
	if d == defaultReadvertiseCooldown && passCooldownArming() {
		select {
		case c.armed <- struct{}{}:
		default:
		}
	}
	return timer
}

// passCooldownArming reports whether the timer being armed on this stack is the
// cooldown of a re-advertisement pass: Peer.newReadvertiseTimer called directly
// by Peer.waitReadvertiseCooldown. The direct caller is what counts, because
// waitReadvertiseCooldown also runs senderRecheck.run, whose own cooldown goes
// through newReadvertiseTimer too. Inlined frames are included
// (runtime.CallersFrames). A renamed function answers false for every timer, so
// waitArmed then fails by name rather than letting the test advance early.
func passCooldownArming() bool {
	var pcs [16]uintptr
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs[:])])
	for {
		frame, more := frames.Next()
		if !more {
			return false
		}
		if strings.HasSuffix(frame.Function, ".(*Peer).newReadvertiseTimer") {
			caller, _ := frames.Next()
			return strings.HasSuffix(caller.Function, ".(*Peer).waitReadvertiseCooldown")
		}
	}
}

func (c *readvertiseCooldownClock) waitArmed(t *testing.T) {
	t.Helper()
	select {
	case <-c.armed:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for readvertise cooldown timer to arm")
	}
}

func (c *readvertiseCooldownClock) drainArmed() {
	for {
		select {
		case <-c.armed:
		default:
			return
		}
	}
}

type profileFlipOpts struct {
	families       []family.Family
	extNextHopV4V6 bool
	destLocalIP    string
	destExport     filterapi.Policy
	locV4Hosts     []string
	extraPrefixes  []netip.Prefix
	useEventBus    bool
}

type profileFlipFixture struct {
	r         *Reactor
	addresses *fakeAddressTable
	neighbors *lateNeighborTable
	source    *lowLivePeer
	dest      *lowLivePeer
}

func startProfileFlipLive(t *testing.T, opts profileFlipOpts) *profileFlipFixture {
	t.Helper()

	initPrefixes := make([]netip.Prefix, 0, 1+len(opts.extraPrefixes))
	initPrefixes = append(initPrefixes, netip.MustParsePrefix(selectedFlipSubnet))
	initPrefixes = append(initPrefixes, opts.extraPrefixes...)
	HaveEveryLocalAddress(t)
	addresses := &fakeAddressTable{prefixes: initPrefixes}
	addresses.install(t)
	neighbors := &lateNeighborTable{entries: lateNeighborEntries(thirdPartyLinkLocal)}
	neighbors.install(t)

	loc := locrib.Default()
	require.NotNil(t, loc)
	connected := netip.MustParsePrefix(selectedFlipSubnet)
	protocol := redistevents.RegisterProtocol("rfc2545-profile-flip-test")
	loc.Insert(family.IPv6Unicast, connected, locrib.Path{Source: protocol})
	t.Cleanup(func() { loc.Remove(family.IPv6Unicast, connected, protocol, 0) })
	for _, host := range opts.locV4Hosts {
		pfx := netip.PrefixFrom(netip.MustParseAddr(host), 32)
		loc.Insert(family.IPv4Unicast, pfx, locrib.Path{Source: protocol, Metric: 5})
		t.Cleanup(func() { loc.Remove(family.IPv4Unicast, pfx, protocol, 0) })
	}

	destLocal := opts.destLocalIP
	if destLocal == "" {
		destLocal = selectedFlipLocalIP
	}

	sourceSettings := lowLiveSettings(selectedFlipSourceIP, 65000, 65001)
	destSettings := lowLiveSettings(selectedFlipDestIP, 65000, 65002)
	for _, setting := range []*PeerSettings{sourceSettings, destSettings} {
		setting.LocalAddress = netip.MustParseAddr(selectedFlipLocalIP)
		setting.LinkLocal = netip.MustParseAddr(selectedFlipLocalLL)
		setting.RSClient = true
		setting.RSFastPath = false
		caps := []capability.Capability{&capability.ASN4{ASN: 65000}}
		for _, fam := range opts.families {
			caps = append(caps, &capability.Multiprotocol{AFI: fam.AFI, SAFI: fam.SAFI})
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
		setting.Capabilities = caps
	}
	destSettings.LocalAddress = netip.MustParseAddr(destLocal)

	settings := acceptingPolicies(t, sourceSettings, destSettings)
	if opts.destExport.Configured() {
		settings[1].ExportPolicy = opts.destExport
	}

	var peers []*Peer
	if opts.useEventBus {
		r := New(&Config{ListenAddr: "127.0.0.1:0"})
		r.SetListenerFactory(profileFlipListenerFactory{})
		for _, s := range settings {
			lowLiveAttachProcess(t, s, selectedFlipRIBProcess, selectedFlipRIBReceive)
			lowLiveAttachProcess(t, s, "bgp-rs", "update-received state open-received")
			lowLiveAttachProcess(t, s, selectedFlipAdjRIBIn, selectedFlipAdjRIBReceive)
			require.NoError(t, r.AddPeer(s))
		}
		for _, peer := range r.peers {
			peer.readvertiseCooldown = 15 * time.Millisecond
		}
		srv := flowForwardPluginServer(t, r)
		r.SetPluginServer(srv)
		require.NoError(t, r.StartWithContext(context.Background()))
		t.Cleanup(func() { stopAndWait(t, r) })
		startBorrowedPeers(t, r, srv)
		for _, s := range settings {
			peers = append(peers, r.peers[s.PeerKey()])
		}
	} else {
		options := lowLiveOptions{api: func(adapter *reactorAPIAdapter) plugin.ReactorLifecycle {
			adapter.r.SetListenerFactory(profileFlipListenerFactory{})
			for _, peer := range adapter.r.peers {
				peer.readvertiseCooldown = 15 * time.Millisecond
			}
			return adapter
		}}
		peers = lowLiveStart(t, options, settings...)
	}
	require.Same(t, loc, locrib.Default())
	require.True(t, igpcost.Resolve(loc, netip.MustParseAddr(thirdPartyGlobal)).Resolved,
		"locrib must resolve third-party IPv6 next hop before ingress")

	source := profileFlipConnect(t, peers[0], 0x0a000003, selectedFlipLocalIP, opts.families, opts.extNextHopV4V6)
	dest := profileFlipConnect(t, peers[1], 0x0a000002, destLocal, opts.families, opts.extNextHopV4V6)

	r := source.peer.reactor
	lowEventually(t, func() bool { return r.neighborWatchState().status == neighborWatchRunning }, "neighbor watch running")
	lowEventually(t, func() bool {
		addresses.mu.Lock()
		defer addresses.mu.Unlock()
		return len(addresses.watches) != 0
	}, "address watch running")

	// Publish initial modeled /64 topology (and any extra IPv4 subnet) through the real watch callback.
	neighbors.latest().changes <- struct{}{}
	lowEventually(t, func() bool {
		dstScope := dest.peer.llScope.Load()
		if dstScope == nil {
			return false
		}
		srcScope := source.peer.llScope.Load()
		if srcScope == nil {
			return false
		}
		if !dstScope.peerOnLink {
			return false
		}
		if !slices.Contains(dstScope.connected, connected) {
			return false
		}
		if !slices.Contains(srcScope.connected, connected) {
			return false
		}
		return thirdPartyAnswer(dest.peer) == netip.MustParseAddr(thirdPartyLinkLocal)
	}, "initial /64 subnet and third-party neighbor published")

	return &profileFlipFixture{
		r:         r,
		addresses: addresses,
		neighbors: neighbors,
		source:    source,
		dest:      dest,
	}
}

func profileFlipConnect(t *testing.T, peer *Peer, identifier uint32, localIP string, families []family.Family, extNextHopV4V6 bool) *lowLivePeer {
	t.Helper()
	lowEventually(t, func() bool { return peer.SessionState() == fsm.StateActive }, "profile peer Active")

	serverRaw, remote := net.Pipe()
	server := &tcpAddrPipeConn{
		Conn:   serverRaw,
		local:  &net.TCPAddr{IP: net.ParseIP(localIP), Port: 179},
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
	for _, fam := range families {
		caps = append(caps, &capability.Multiprotocol{AFI: fam.AFI, SAFI: fam.SAFI})
	}
	if extNextHopV4V6 {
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
	lowEventually(t, func() bool { return peer.SessionState() == fsm.StateOpenConfirm }, "profile OPEN accepted")
	live.send(t, message.PackTo(message.NewKeepalive(), nil))
	lowEventually(t, func() bool { return peer.State() == PeerStateEstablished && !peer.pendingSync() }, "profile initial sync complete")
	return live
}

func buildMPReachAttr(fam family.Family, nh, nlriBytes []byte) []byte {
	v := make([]byte, 0, 5+len(nh)+len(nlriBytes))
	v = append(v, byte(fam.AFI>>8), byte(fam.AFI), byte(fam.SAFI), byte(len(nh)))
	v = append(v, nh...)
	v = append(v, 0) // Reserved.
	v = append(v, nlriBytes...)
	return mixedAttr(byte(attribute.AttrMPReachNLRI), v)
}

func mpNextHopsSince(t *testing.T, peer *lowLivePeer, from int, fam family.Family, wantNLRI []byte) [][]byte {
	t.Helper()
	var fields [][]byte
	for _, frame := range liveFramesSince(peer, from) {
		require.GreaterOrEqual(t, len(frame), message.HeaderLen)
		require.NotEqual(t, byte(msgtype.TypeNOTIFICATION), frame[18], "profile condition flip must never reset peer")
		if frame[18] != byte(msgtype.TypeUPDATE) {
			continue
		}
		upd, err := message.UnpackUpdate(frame[message.HeaderLen:])
		require.NoError(t, err)
		_, _, reach, found := attribute.AttrFind(upd.PathAttributes, attribute.AttrMPReachNLRI)
		if !found {
			continue
		}
		require.GreaterOrEqual(t, len(reach), 5)
		gotFam := family.Family{
			AFI:  family.AFI(binary.BigEndian.Uint16(reach[0:2])),
			SAFI: family.SAFI(reach[2]),
		}
		if gotFam != fam {
			continue
		}
		nhLen := int(reach[3])
		require.GreaterOrEqual(t, len(reach), 5+nhLen)
		if !bytes.Equal(reach[5+nhLen:], wantNLRI) {
			continue
		}
		require.Zero(t, reach[4+nhLen])
		fields = append(fields, bytes.Clone(reach[4:4+nhLen]))
	}
	return fields
}

func legacyV4NextHopsSince(t *testing.T, peer *lowLivePeer, from int, wantNLRI []byte) [][]byte {
	t.Helper()
	var hops [][]byte
	for _, frame := range liveFramesSince(peer, from) {
		require.GreaterOrEqual(t, len(frame), message.HeaderLen)
		require.NotEqual(t, byte(msgtype.TypeNOTIFICATION), frame[18], "profile condition flip must never reset peer")
		if frame[18] != byte(msgtype.TypeUPDATE) {
			continue
		}
		upd, err := message.UnpackUpdate(frame[message.HeaderLen:])
		require.NoError(t, err)
		if !bytes.Equal(upd.NLRI, wantNLRI) {
			continue
		}
		_, _, nh, found := attribute.AttrFind(upd.PathAttributes, attribute.AttrNextHop)
		require.True(t, found)
		hops = append(hops, bytes.Clone(nh))
	}
	return hops
}

func waitAdjRIBInApplied(t *testing.T, source *Peer) {
	t.Helper()
	proc := source.reactor.api.ProcessManager().Get(keytest.Default(selectedFlipAdjRIBIn))
	require.NotNil(t, proc)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	require.NoError(t, source.receiveCut().wait(ctx))
	require.NoError(t, proc.DrainEventsApplied(ctx))
}

// TestRFC2545ConditionFlipNextHopProfiles verifies candidateReadvertiseFamilies
// and real watch-driven gain/loss across all IPv6 next-hop profiles:
//   - Plain IPv6 unicast, multicast, and labeled (32 <-> 16 octets).
//   - RFC 8950 IPv4 unicast with IPv6 next hop (32 <-> 16) plus native IPv4
//     route control in the same candidate family (unchanged 4-byte IPv4 NH).
//   - Eligible IPv6 SR Policy (32 <-> 16).
//   - BGP-LS (SAFI 71, 32 <-> 16) and BGP-LS-VPN (SAFI 72, 48 <-> 24 with zero
//     RD per address) under RFC 2545 joint-subnet condition.
//   - VPN-IPv6 (SAFI 128, 48 <-> 24) under RFC 4659 Section 3.2.1.1 peer-only
//     condition versus joint-subnet controls (BGP-LS-VPN and IPv6 unicast) on
//     a loopback global next hop.
//   - Eligible received-pair trimming on MCAST-VPN (32 -> 16 on subnet loss).
//   - Negative controls: native IPv4 unicast without RFC 8950 and FlowSpec
//     (!NeedsNextHop()) emit zero messages on flip, with zero peer resets.
//
// VALIDATES: AC-1, AC-2, RFC 2545 Section 3, RFC 4659 Section 3.2.1.1,
// RFC 8950 Section 4, and S-1 candidate family selection across all profiles.
// PREVENTS: Wrong profile framing, leaked VPN peer-only logic into LS-VPN,
// missed received-pair trimming, or spurious re-advertisement of non-candidate
// families.
func TestRFC2545ConditionFlipNextHopProfiles(t *testing.T) {
	v6Global := netip.MustParseAddr(thirdPartyGlobal).AsSlice()
	v6LL := netip.MustParseAddr(thirdPartyLinkLocal).AsSlice()
	v6Pair := append(bytes.Clone(v6Global), v6LL...)

	famV6Unicast := family.IPv6Unicast
	famV6Multicast := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIMulticast}
	famV6Labeled := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIMPLSLabel}
	famV6VPN := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIVPN}
	famV6SRPolicy := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFISRPolicy}
	famV6MVPN := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIMVPN}
	famV4Flow := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	famV6Flow := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIFlowSpec}

	t.Run("candidate-family-matrix", func(t *testing.T) {
		allFams := []family.Family{
			family.IPv4Unicast,
			famV6Unicast,
			famV6Multicast,
			famV6Labeled,
			famV6MVPN,
			ls.BGPLSFamily,
			ls.BGPLSVPNFamily,
			famV6SRPolicy,
			famV6VPN,
			famV4Flow,
			famV6Flow,
		}

		// Without RFC 8950 Extended Next Hop: IPv4 unicast and FlowSpec are excluded.
		peerNoExt, _ := newEstablishedIPv6TestPeer(t, selectedFlipDestIP, allFams...)
		gotNoExt := peerNoExt.candidateReadvertiseFamilies(peerNoExt.currentSession())
		assert.NotContains(t, gotNoExt, family.IPv4Unicast, "native IPv4 without RFC 8950 must not be a candidate")
		assert.NotContains(t, gotNoExt, famV4Flow, "IPv4 FlowSpec (!NeedsNextHop) must not be a candidate")
		assert.NotContains(t, gotNoExt, famV6Flow, "IPv6 FlowSpec (!NeedsNextHop) must not be a candidate")
		for _, want := range []family.Family{
			famV6Unicast, famV6Multicast, famV6Labeled, famV6MVPN,
			ls.BGPLSFamily, ls.BGPLSVPNFamily, famV6SRPolicy, famV6VPN,
		} {
			assert.Contains(t, gotNoExt, want, "family %s must be a candidate", want)
		}

		// With RFC 8950 Extended Next Hop for IPv4 unicast -> IPv6 next hop: IPv4 unicast IS included.
		peerExt, _ := newEstablishedIPv6TestPeer(t, selectedFlipDestIP, allFams...)
		caps := []capability.Capability{
			&capability.ASN4{ASN: 65000},
			&capability.ExtendedNextHop{
				Families: []capability.ExtendedNextHopFamily{{
					NLRIAFI:    family.AFIIPv4,
					NLRISAFI:   family.SAFIUnicast,
					NextHopAFI: family.AFIIPv6,
				}},
			},
		}
		for _, fam := range allFams {
			caps = append(caps, &capability.Multiprotocol{AFI: fam.AFI, SAFI: fam.SAFI})
		}
		neg := capability.Negotiate(caps, caps, capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001})
		peerExt.currentSession().negotiated = neg
		peerExt.negotiated.Store(NewNegotiatedCapabilities(neg))
		gotExt := peerExt.candidateReadvertiseFamilies(peerExt.currentSession())
		assert.Contains(t, gotExt, family.IPv4Unicast, "RFC 8950 IPv4 unicast with IPv6 extended next hop must be a candidate")
		assert.NotContains(t, gotExt, famV4Flow)
		assert.NotContains(t, gotExt, famV6Flow)
	})

	t.Run("plain-ipv6-unicast-multicast-labeled", func(t *testing.T) {
		f := startProfileFlipLive(t, profileFlipOpts{
			families: []family.Family{famV6Unicast, famV6Multicast, famV6Labeled},
		})
		initialSess := f.dest.peer.currentSession()

		nlriUnicast := mustHex(t, "4020010db857010000")
		nlriMulticast := mustHex(t, "4020010db857020000")
		nlriLabeled := mustHex(t, "5800010120010db857040000") // 24-bit label (BoS=1) + /64 prefix

		cases := []struct {
			fam  family.Family
			nlri []byte
		}{
			{famV6Unicast, nlriUnicast},
			{famV6Multicast, nlriMulticast},
			{famV6Labeled, nlriLabeled},
		}
		for _, c := range cases {
			f.source.send(t, message.PackTo(&message.Update{
				PathAttributes: mixedAttrs(buildMPReachAttr(c.fam, v6Global, c.nlri)),
			}, nil))
		}
		for _, c := range cases {
			lowEventually(t, func() bool {
				hops := mpNextHopsSince(t, f.dest, 0, c.fam, c.nlri)
				return len(hops) == 1 && bytes.Equal(hops[0], v6Pair)
			}, "initial 32-octet pair for "+c.fam.String())
		}
		waitAdjRIBInApplied(t, f.source.peer)

		// Loss: /64 -> /128 flips all three to 16-octet global.
		beforeLoss := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink)})
		f.addresses.signal()
		for _, c := range cases {
			lowEventually(t, func() bool {
				hops := mpNextHopsSince(t, f.dest, beforeLoss, c.fam, c.nlri)
				return len(hops) >= 1 && bytes.Equal(hops[len(hops)-1], v6Global)
			}, "loss 16-octet global for "+c.fam.String())
		}

		// Gain: /128 -> /64 flips all three back to 32-octet pair.
		beforeGain := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipSubnet)})
		f.addresses.signal()
		for _, c := range cases {
			lowEventually(t, func() bool {
				hops := mpNextHopsSince(t, f.dest, beforeGain, c.fam, c.nlri)
				return len(hops) >= 1 && bytes.Equal(hops[len(hops)-1], v6Pair)
			}, "gain 32-octet pair for "+c.fam.String())
		}
		require.Same(t, initialSess, f.dest.peer.currentSession(), "flips must never reset destination session")
		ownershipLiveEstablished(t, []*lowLivePeer{f.source, f.dest})
	})

	t.Run("rfc8950-ipv4-with-native-control", func(t *testing.T) {
		v4Sub := netip.MustParsePrefix(profileFlipV4Subnet)
		f := startProfileFlipLive(t, profileFlipOpts{
			families:       []family.Family{family.IPv4Unicast},
			extNextHopV4V6: true,
			locV4Hosts:     []string{profileFlipV4NextHop},
			extraPrefixes:  []netip.Prefix{v4Sub},
		})
		initialSess := f.dest.peer.currentSession()

		extNLRI := []byte{24, 198, 51, 100}    // 198.51.100.0/24 via IPv6 NH
		nativeNLRI := []byte{24, 198, 51, 101} // 198.51.101.0/24 via native IPv4 NH
		v4HopBytes := netip.MustParseAddr(profileFlipV4NextHop).AsSlice()

		// Send RFC 8950 route (IPv4 NLRI + IPv6 NH) and native IPv4 control route in same family.
		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(buildMPReachAttr(family.IPv4Unicast, v6Global, extNLRI)),
		}, nil))
		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(makeAttr(0x40, byte(attribute.AttrNextHop), v4HopBytes)),
			NLRI:           nativeNLRI,
		}, nil))

		lowEventually(t, func() bool {
			hops := mpNextHopsSince(t, f.dest, 0, family.IPv4Unicast, extNLRI)
			return len(hops) == 1 && bytes.Equal(hops[0], v6Pair)
		}, "initial RFC 8950 32-octet IPv6 next hop")
		lowEventually(t, func() bool {
			hops := legacyV4NextHopsSince(t, f.dest, 0, nativeNLRI)
			return len(hops) == 1 && bytes.Equal(hops[0], v4HopBytes)
		}, "initial native IPv4 control route")
		waitAdjRIBInApplied(t, f.source.peer)

		// Loss: /64 -> /128 flips RFC 8950 route to 16-octet IPv6 NH and re-sends native control with unchanged 4-byte IPv4 NH.
		beforeLoss := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink), v4Sub})
		f.addresses.signal()
		lowEventually(t, func() bool {
			hops := mpNextHopsSince(t, f.dest, beforeLoss, family.IPv4Unicast, extNLRI)
			return len(hops) >= 1 && bytes.Equal(hops[len(hops)-1], v6Global)
		}, "RFC 8950 loss to 16-octet IPv6 next hop")
		lowEventually(t, func() bool {
			hops := legacyV4NextHopsSince(t, f.dest, beforeLoss, nativeNLRI)
			return len(hops) >= 1 && bytes.Equal(hops[len(hops)-1], v4HopBytes)
		}, "S-1 native IPv4 control re-advertised with unchanged 4-byte IPv4 next hop")

		// Gain: /128 -> /64 flips RFC 8950 route back to 32-octet pair.
		beforeGain := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipSubnet), v4Sub})
		f.addresses.signal()
		lowEventually(t, func() bool {
			hops := mpNextHopsSince(t, f.dest, beforeGain, family.IPv4Unicast, extNLRI)
			return len(hops) >= 1 && bytes.Equal(hops[len(hops)-1], v6Pair)
		}, "RFC 8950 gain back to 32-octet IPv6 next hop")
		require.Same(t, initialSess, f.dest.peer.currentSession())
		ownershipLiveEstablished(t, []*lowLivePeer{f.source, f.dest})
	})

	t.Run("ipv6-sr-policy", func(t *testing.T) {
		f := startProfileFlipLive(t, profileFlipOpts{
			families: []family.Family{famV6SRPolicy},
		})
		initialSess := f.dest.peer.currentSession()

		// RFC 9830 Sections 2.1 and 4.2.1: 192-bit policy key, Route Target,
		// and Tunnel Encapsulation Attribute (code 23, SR Policy Tunnel Type 15).
		srNLRI := mustHex(t, "c0000000070000002a20010db8000000000000000000000001")
		tunnel := teSRPolicyValue(0, false)
		tunnelAttr := append([]byte{0xd0, byte(attribute.AttrTunnelEncap), byte(len(tunnel) >> 8), byte(len(tunnel))}, tunnel...)
		rt := []byte{0xc0, byte(attribute.AttrExtCommunity), 8, 1, 2, 192, 0, 2, 2, 0, 0}
		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(buildMPReachAttr(famV6SRPolicy, v6Global, srNLRI), rt, tunnelAttr),
		}, nil))

		lowEventually(t, func() bool {
			hops := mpNextHopsSince(t, f.dest, 0, famV6SRPolicy, srNLRI)
			return len(hops) == 1 && bytes.Equal(hops[0], v6Pair)
		}, "initial IPv6 SR Policy 32-octet pair")
		waitAdjRIBInApplied(t, f.source.peer)

		beforeLoss := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink)})
		f.addresses.signal()
		lowEventually(t, func() bool {
			hops := mpNextHopsSince(t, f.dest, beforeLoss, famV6SRPolicy, srNLRI)
			return len(hops) >= 1 && bytes.Equal(hops[len(hops)-1], v6Global)
		}, "IPv6 SR Policy loss to 16-octet global")

		beforeGain := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipSubnet)})
		f.addresses.signal()
		lowEventually(t, func() bool {
			hops := mpNextHopsSince(t, f.dest, beforeGain, famV6SRPolicy, srNLRI)
			return len(hops) >= 1 && bytes.Equal(hops[len(hops)-1], v6Pair)
		}, "IPv6 SR Policy gain back to 32-octet pair")
		require.Same(t, initialSess, f.dest.peer.currentSession())
		ownershipLiveEstablished(t, []*lowLivePeer{f.source, f.dest})
	})

	t.Run("bgpls-71-and-72-joint-subnet", func(t *testing.T) {
		f := startProfileFlipLive(t, profileFlipOpts{
			families: []family.Family{ls.BGPLSFamily, ls.BGPLSVPNFamily},
		})
		initialSess := f.dest.peer.currentSession()

		nlri71 := ls71PairNLRI(t)
		nlri72 := ls72NLRI(t)
		nh72Single := ls72Framed(v6Global, nil)
		nh72Pair := ls72Framed(v6Global, v6LL)

		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(buildMPReachAttr(ls.BGPLSFamily, v6Global, nlri71)),
		}, nil))
		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(buildMPReachAttr(ls.BGPLSVPNFamily, nh72Single, nlri72)),
		}, nil))

		lowEventually(t, func() bool {
			h71 := mpNextHopsSince(t, f.dest, 0, ls.BGPLSFamily, nlri71)
			h72 := mpNextHopsSince(t, f.dest, 0, ls.BGPLSVPNFamily, nlri72)
			return len(h71) == 1 && bytes.Equal(h71[0], v6Pair) &&
				len(h72) == 1 && bytes.Equal(h72[0], nh72Pair)
		}, "initial LS 71 (32B) and LS-VPN 72 (48B with zero RDs)")
		waitAdjRIBInApplied(t, f.source.peer)

		// Loss: /64 -> /128 flips LS 71 to 16B and LS-VPN 72 to 24B.
		beforeLoss := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink)})
		f.addresses.signal()
		lowEventually(t, func() bool {
			h71 := mpNextHopsSince(t, f.dest, beforeLoss, ls.BGPLSFamily, nlri71)
			h72 := mpNextHopsSince(t, f.dest, beforeLoss, ls.BGPLSVPNFamily, nlri72)
			return len(h71) >= 1 && bytes.Equal(h71[len(h71)-1], v6Global) &&
				len(h72) >= 1 && bytes.Equal(h72[len(h72)-1], nh72Single)
		}, "loss flips LS 71 (16B) and LS-VPN 72 (24B)")

		// Gain: /128 -> /64 flips LS 71 back to 32B and LS-VPN 72 back to 48B.
		beforeGain := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipSubnet)})
		f.addresses.signal()
		lowEventually(t, func() bool {
			h71 := mpNextHopsSince(t, f.dest, beforeGain, ls.BGPLSFamily, nlri71)
			h72 := mpNextHopsSince(t, f.dest, beforeGain, ls.BGPLSVPNFamily, nlri72)
			return len(h71) >= 1 && bytes.Equal(h71[len(h71)-1], v6Pair) &&
				len(h72) >= 1 && bytes.Equal(h72[len(h72)-1], nh72Pair)
		}, "gain flips LS 71 (32B) and LS-VPN 72 (48B)")
		require.Same(t, initialSess, f.dest.peer.currentSession())
		ownershipLiveEstablished(t, []*lowLivePeer{f.source, f.dest})
	})

	t.Run("vpn-ipv6-peer-only-vs-joint-subnet", func(t *testing.T) {
		// Speaker global is a loopback (2001:db8:ffff::1) NOT on the peer's /64 subnet.
		// RFC 4659 Section 3.2.1.1 (VPN-IPv6) checks peer-only common subnet -> 48B pair.
		// RFC 2545 Section 3 (BGP-LS-VPN & IPv6 unicast) checks joint subnet -> 24B / 16B single.
		f := startProfileFlipLive(t, profileFlipOpts{
			families:    []family.Family{famV6VPN, ls.BGPLSVPNFamily, famV6Unicast},
			destLocalIP: profileFlipLoopbackIP,
			destExport:  setExportNextHopSelf(mustPolicy(t, nil, routepolicy.FinalAccept)),
		})
		initialSess := f.dest.peer.currentSession()

		loopGlobal := netip.MustParseAddr(profileFlipLoopbackIP).AsSlice()
		speakerLL := netip.MustParseAddr(selectedFlipLocalLL).AsSlice()
		vpnSingle := ls72Framed(loopGlobal, nil)
		vpnPair := ls72Framed(loopGlobal, speakerLL)

		nlriVPN := mustHex(t, "980001010000ffff0001000020010db800070000")
		nlriLS72 := ls72NLRI(t)
		nlriV6 := mustHex(t, "4020010db857080000")

		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(buildMPReachAttr(famV6VPN, ls72Framed(v6Global, nil), nlriVPN)),
		}, nil))
		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(buildMPReachAttr(ls.BGPLSVPNFamily, ls72Framed(v6Global, nil), nlriLS72)),
		}, nil))
		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(buildMPReachAttr(famV6Unicast, v6Global, nlriV6)),
		}, nil))

		// On /64 with loopback global: VPN-IPv6 gets 48B pair while LS-VPN (24B) and IPv6 unicast (16B) stay single!
		lowEventually(t, func() bool {
			hVPN := mpNextHopsSince(t, f.dest, 0, famV6VPN, nlriVPN)
			hLS := mpNextHopsSince(t, f.dest, 0, ls.BGPLSVPNFamily, nlriLS72)
			hV6 := mpNextHopsSince(t, f.dest, 0, famV6Unicast, nlriV6)
			return len(hVPN) == 1 && bytes.Equal(hVPN[0], vpnPair) &&
				len(hLS) == 1 && bytes.Equal(hLS[0], vpnSingle) &&
				len(hV6) == 1 && bytes.Equal(hV6[0], loopGlobal)
		}, "VPN-IPv6 peer-only 48B pair beside joint-subnet single controls")
		waitAdjRIBInApplied(t, f.source.peer)

		// Loss: peer loses common subnet (/64 -> /128) -> VPN-IPv6 flips 48B -> 24B.
		beforeLoss := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink)})
		f.addresses.signal()
		lowEventually(t, func() bool {
			hVPN := mpNextHopsSince(t, f.dest, beforeLoss, famV6VPN, nlriVPN)
			return len(hVPN) >= 1 && bytes.Equal(hVPN[len(hVPN)-1], vpnSingle)
		}, "VPN-IPv6 flips 48B -> 24B when peer loses common subnet")

		// Gain: peer regains /64 -> VPN-IPv6 flips 24B -> 48B while joint-subnet controls remain single.
		beforeGain := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipSubnet)})
		f.addresses.signal()
		lowEventually(t, func() bool {
			hVPN := mpNextHopsSince(t, f.dest, beforeGain, famV6VPN, nlriVPN)
			hLS := mpNextHopsSince(t, f.dest, beforeGain, ls.BGPLSVPNFamily, nlriLS72)
			hV6 := mpNextHopsSince(t, f.dest, beforeGain, famV6Unicast, nlriV6)
			return len(hVPN) >= 1 && bytes.Equal(hVPN[len(hVPN)-1], vpnPair) &&
				len(hLS) >= 1 && bytes.Equal(hLS[len(hLS)-1], vpnSingle) &&
				len(hV6) >= 1 && bytes.Equal(hV6[len(hV6)-1], loopGlobal)
		}, "VPN-IPv6 flips 24B -> 48B on peer subnet regain while joint-subnet controls remain single")
		require.Same(t, initialSess, f.dest.peer.currentSession())
		ownershipLiveEstablished(t, []*lowLivePeer{f.source, f.dest})
	})

	t.Run("received-pair-trimming-mvpn", func(t *testing.T) {
		f := startProfileFlipLive(t, profileFlipOpts{
			families: []family.Family{famV6MVPN},
		})
		initialSess := f.dest.peer.currentSession()

		mvpnNLRI := atomicPolicyNativeFamilies(9)[famV6MVPN]
		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(buildMPReachAttr(famV6MVPN, v6Pair, mvpnNLRI)),
		}, nil))

		lowEventually(t, func() bool {
			hops := mpNextHopsSince(t, f.dest, 0, famV6MVPN, mvpnNLRI)
			return len(hops) == 1 && bytes.Equal(hops[0], v6Pair)
		}, "MCAST-VPN preserves received 32-octet pair on shared subnet")
		waitAdjRIBInApplied(t, f.source.peer)

		beforeLoss := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink)})
		f.addresses.signal()
		lowEventually(t, func() bool {
			hops := mpNextHopsSince(t, f.dest, beforeLoss, famV6MVPN, mvpnNLRI)
			return len(hops) >= 1 && bytes.Equal(hops[len(hops)-1], v6Global)
		}, "MCAST-VPN trims received 32-octet pair to 16-octet global on subnet loss")
		require.Same(t, initialSess, f.dest.peer.currentSession())
		ownershipLiveEstablished(t, []*lowLivePeer{f.source, f.dest})
	})

	t.Run("negative-controls-non-candidate-families", func(t *testing.T) {
		// Native IPv4 unicast WITHOUT RFC 8950 and FlowSpec (!NeedsNextHop) alongside IPv6 unicast fence.
		v4Sub := netip.MustParsePrefix(profileFlipV4Subnet)
		f := startProfileFlipLive(t, profileFlipOpts{
			families:       []family.Family{famV6Unicast, family.IPv4Unicast, famV4Flow},
			extNextHopV4V6: false,
			locV4Hosts:     []string{profileFlipV4NextHop},
			extraPrefixes:  []netip.Prefix{v4Sub},
			useEventBus:    true,
		})
		initialSess := f.dest.peer.currentSession()

		fenceV6 := mustHex(t, "4020010db857090000")
		v4Cover := netip.MustParsePrefix("198.51.102.0/24")
		v4NLRI := []byte{24, 198, 51, 102}
		v4HopBytes := netip.MustParseAddr(profileFlipV4NextHop).AsSlice()
		flowNLRI := []byte{5, 1, 24, 198, 51, 102}
		flowAction := mustHex(t, "c010088006000046160000")

		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(buildMPReachAttr(famV6Unicast, v6Global, fenceV6)),
		}, nil))
		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(makeAttr(0x40, byte(attribute.AttrNextHop), v4HopBytes)),
			NLRI:           v4NLRI,
		}, nil))

		// RFC 8955 Section 6: wait for the covering IPv4 unicast route from the
		// same source peer to be elected before announcing the FlowSpec rule.
		lowEventually(t, func() bool {
			_, best := locrib.Default().Best(family.IPv4Unicast, v4Cover)
			if !best {
				return false
			}
			hV6 := mpNextHopsSince(t, f.dest, 0, famV6Unicast, fenceV6)
			hV4 := legacyV4NextHopsSince(t, f.dest, 0, v4NLRI)
			return len(hV6) == 1 && bytes.Equal(hV6[0], v6Pair) &&
				len(hV4) == 1 && bytes.Equal(hV4[0], v4HopBytes)
		}, "initial fence IPv6 and covering native IPv4 routes elected and delivered")

		f.source.send(t, message.PackTo(&message.Update{
			PathAttributes: mixedAttrs(flowAction, buildMPReachAttr(famV4Flow, nil, flowNLRI)),
		}, nil))

		lowEventually(t, func() bool {
			hFlow := mpNextHopsSince(t, f.dest, 0, famV4Flow, flowNLRI)
			return len(hFlow) == 1 && len(hFlow[0]) == 0
		}, "initial authorized FlowSpec route delivered")
		waitAdjRIBInApplied(t, f.source.peer)
		ordinaryBoundaryCapture(t, f.dest)

		beforeFlip := liveFrameCount(f.dest)
		f.addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink), v4Sub})
		f.addresses.signal()
		lowEventually(t, func() bool {
			hV6 := mpNextHopsSince(t, f.dest, beforeFlip, famV6Unicast, fenceV6)
			return len(hV6) >= 1 && bytes.Equal(hV6[len(hV6)-1], v6Global)
		}, "IPv6 fence flipped to 16-octet global")
		ordinaryBoundaryCapture(t, f.dest)

		assert.Empty(t, legacyV4NextHopsSince(t, f.dest, beforeFlip, v4NLRI), "native IPv4 without RFC 8950 must emit zero messages on flip")
		assert.Empty(t, mpNextHopsSince(t, f.dest, beforeFlip, famV4Flow, flowNLRI), "FlowSpec (!NeedsNextHop) must emit zero messages on flip")
		require.Same(t, initialSess, f.dest.peer.currentSession())
		ownershipLiveEstablished(t, []*lowLivePeer{f.source, f.dest})
	})
}

type aigpObservedUpdate struct {
	nextHop   []byte
	metric    uint64
	hasMetric bool
}

func aigpV6UpdateAttrs(nh, nlriBytes []byte, metric uint64) []byte {
	var tlv [11]byte
	attribute.WriteAIGPMetric(tlv[:], 0, metric)
	return mixedAttrs(
		mixedReach(byte(family.SAFIUnicast), nh, nlriBytes),
		mixedAttr(byte(attribute.AttrAIGP), tlv[:]),
	)
}

func aigpV6UpdatesSince(t *testing.T, peer *lowLivePeer, from int, wantNLRI []byte) []aigpObservedUpdate {
	t.Helper()
	var out []aigpObservedUpdate
	for _, frame := range liveFramesSince(peer, from) {
		require.GreaterOrEqual(t, len(frame), message.HeaderLen)
		require.NotEqual(t, byte(msgtype.TypeNOTIFICATION), frame[18], "AIGP coexistence test must never reset peer")
		if frame[18] != byte(msgtype.TypeUPDATE) {
			continue
		}
		body := frame[message.HeaderLen:]
		upd, err := message.UnpackUpdate(body)
		require.NoError(t, err)
		_, _, reach, found := attribute.AttrFind(upd.PathAttributes, attribute.AttrMPReachNLRI)
		if !found {
			continue
		}
		require.GreaterOrEqual(t, len(reach), 5)
		gotFam := family.Family{
			AFI:  family.AFI(binary.BigEndian.Uint16(reach[0:2])),
			SAFI: family.SAFI(reach[2]),
		}
		if gotFam != family.IPv6Unicast {
			continue
		}
		nhLen := int(reach[3])
		require.GreaterOrEqual(t, len(reach), 5+nhLen)
		if !bytes.Equal(reach[5+nhLen:], wantNLRI) {
			continue
		}
		metric, hasMetric := aigpReceivedMetric(t, body)
		out = append(out, aigpObservedUpdate{
			nextHop:   bytes.Clone(reach[4 : 4+nhLen]),
			metric:    metric,
			hasMetric: hasMetric,
		})
	}
	return out
}

// lookupAIGPAd reads the AIGP record of the last UPDATE for pfx written to
// dest. A session flushes an UPDATE and then commits its record in one hold of
// its write path (Session.flushWrites), so a test can read the frame off the
// wire before the record is stored. The lookup takes the write path first: the
// write whose frame the test holds has then committed.
func lookupAIGPAd(t *testing.T, r *Reactor, dest *Peer, pfx netip.Prefix) (metric uint64, hasMetric, found bool) {
	t.Helper()
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	keyBytes, err := nlrisplit.GetPrefixKey(family.IPv6Unicast)(encodeV6PrefixNLRI(pfx), scratch[:], false)
	require.NoError(t, err)
	session := dest.currentSession()
	require.NotNil(t, session, "the destination has a session")
	session.writeMu.Lock()
	defer session.writeMu.Unlock()
	r.aigp.mu.Lock()
	defer r.aigp.mu.Unlock()
	ad := r.aigp.advertised[aigpRecipientKey{
		peer: dest,
		nlri: aigpNLRI{family: family.IPv6Unicast, key: string(keyBytes)},
	}]
	if ad == nil {
		return 0, false, false
	}
	return ad.metric, ad.hasMetric, true
}

// TestRFC2545AIGPCoexistenceControl proves Risk R-9 across both explicit-role
// RS destinations and ordinary bgp-rib destinations:
//   - Control B (Link-Local-only flip): flipping only the Link-Local answer
//     updates the advertised next-hop form while preserving r.aigp.advertised
//     so a later Loc-RIB distance change still triggers AIGP re-advertisement.
//   - Control A (simultaneous Loc-RIB + Link-Local change):
//   - On an explicit-role destination, policyReplayHolds parks an AIGP
//     replay queued during the pass until after flushPolicyReplay.
//   - On both destination kinds (including both refresh-after-AIGP and
//     refresh-before-AIGP orders on an ordinary destination), an AIGP
//     replay built before the link-scope publication that reaches the
//     writer after publication triggers Session.noteLinkScopeWrite's stale
//     scopeGeneration detection; advancing the fake clock past the 1 s
//     cooldown executes the trailing pass so the FINAL UPDATE carries BOTH
//     the current AIGP metric AND the current next-hop form together,
//     r.aigp.advertised matches that body, and a subsequent Loc-RIB change
//     still re-advertises the route.
//
// VALIDATES: AC-9, Risk R-9 — AIGP metric replay and RFC 2545 condition-flip
// coexistence without losing AIGP tracking or stranding stale next-hop forms.
// PREVENTS: Condition flips erasing r.aigp.advertised, or a stale-built AIGP
// replay overwriting a link-scope flip with no trailing pass to repair it.
func TestRFC2545AIGPCoexistenceControl(t *testing.T) {
	subjectPfx := netip.MustParsePrefix("2001:db8:a160::/48")
	subjectNLRI := encodeV6PrefixNLRI(subjectPfx)
	sourceHost := netip.PrefixFrom(netip.MustParseAddr(selectedFlipSourceIP), 128)
	nhGlobal := netip.MustParseAddr(selectedFlipLocalIP).AsSlice()
	nhPair := append(bytes.Clone(nhGlobal), netip.MustParseAddr(selectedFlipLocalLL).AsSlice()...)

	for _, ordinary := range []bool{false, true} {
		name := "explicit-role"
		if ordinary {
			name = "ordinary"
		}
		t.Run(name, func(t *testing.T) {
			HaveEveryLocalAddress(t)
			addresses := &fakeAddressTable{prefixes: []netip.Prefix{netip.MustParsePrefix(selectedFlipSubnet)}}
			addresses.install(t)
			neighbors := &lateNeighborTable{}
			neighbors.install(t)

			loc := locrib.Default()
			require.NotNil(t, loc)
			connected := netip.MustParsePrefix(selectedFlipSubnet)
			protocol := redistevents.RegisterProtocol("rfc2545-aigp-coexist-" + name)
			loc.Insert(family.IPv6Unicast, connected, locrib.Path{Source: protocol, Metric: 10})
			loc.Insert(family.IPv6Unicast, sourceHost, locrib.Path{Source: protocol, Metric: 10})
			t.Cleanup(func() {
				loc.Remove(family.IPv6Unicast, sourceHost, protocol, 0)
				loc.Remove(family.IPv6Unicast, connected, protocol, 0)
			})
			setDistance := func(cost uint32) {
				loc.Insert(family.IPv6Unicast, sourceHost, locrib.Path{Source: protocol, Metric: cost})
			}

			sourceSettings := acceptingLiveSettings(t, selectedFlipSourceIP, 65000, 65001)
			destSettings := acceptingLiveSettings(t, selectedFlipDestIP, 65000, 65002)
			for _, s := range []*PeerSettings{sourceSettings, destSettings} {
				s.LocalAddress = netip.MustParseAddr(selectedFlipLocalIP)
				s.LinkLocal = netip.MustParseAddr(selectedFlipLocalLL)
				s.AIGPSession = new(true)
				s.Capabilities = []capability.Capability{
					&capability.ASN4{ASN: 65000},
					&capability.Multiprotocol{AFI: family.AFIIPv6, SAFI: family.SAFIUnicast},
					&capability.RouteRefresh{},
					&capability.EnhancedRouteRefresh{},
				}
			}
			destSettings.ExportPolicy = setExportNextHopSelf(mustPolicy(t, nil, routepolicy.FinalAccept))
			if ordinary {
				lowLiveAttachProcess(t, sourceSettings, selectedFlipRIBProcess, selectedFlipRIBReceive)
				lowLiveAttachProcess(t, destSettings, selectedFlipRIBProcess, selectedFlipRIBReceive)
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
				destSettings.DisseminationOwner = owner
			} else {
				sourceSettings.RSClient = true
				destSettings.RSClient = true
			}

			clk := newReadvertiseCooldownClock()

			// Synchronized hooks on fwdPool.handler to hold an AIGP replay or
			// an explicit-role replay pass item deterministically.
			var holdAIGP atomic.Bool
			var holdReplay atomic.Bool
			var hookMu sync.Mutex
			var aigpEntered chan struct{}
			var aigpRelease chan struct{}
			var replayEntered chan struct{}
			var replayRelease chan struct{}
			var orderMu sync.Mutex
			var writeEvents []string
			var destPeerKey atomic.Value

			armAIGPHold := func() (<-chan struct{}, func()) {
				entered := make(chan struct{})
				release := make(chan struct{})
				hookMu.Lock()
				aigpEntered = entered
				aigpRelease = release
				hookMu.Unlock()
				holdAIGP.Store(true)
				var once sync.Once
				unlock := func() { once.Do(func() { close(release) }) }
				t.Cleanup(unlock)
				return entered, unlock
			}
			armReplayHold := func() (<-chan struct{}, func()) {
				entered := make(chan struct{})
				release := make(chan struct{})
				hookMu.Lock()
				replayEntered = entered
				replayRelease = release
				hookMu.Unlock()
				holdReplay.Store(true)
				var once sync.Once
				unlock := func() { once.Do(func() { close(release) }) }
				t.Cleanup(unlock)
				return entered, unlock
			}

			opts := lowLiveOptions{
				withoutRS: ordinary,
				api: func(adapter *reactorAPIAdapter) plugin.ReactorLifecycle {
					adapter.r.SetListenerFactory(lateNeighborListenerFactory{})
					destKey := destSettings.PeerKey()
					destPeerKey.Store(destKey)
					if dp := adapter.r.peers[destKey]; dp != nil {
						dp.SetClock(clk)
					}
					origHandler := adapter.r.fwdPool.handler
					adapter.r.fwdPool.handler = func(key fwdKey, items []fwdItem) {
						if wantKey, ok := destPeerKey.Load().(netip.AddrPort); ok && key.peerAddr == wantKey {
							hasAIGP := false
							hasInitial := false
							for i := range items {
								if items[i].aigpReplay != nil {
									hasAIGP = true
								}
								if items[i].initialUpdate && (len(items[i].rawBodies) > 0 || len(items[i].updates) > 0) {
									hasInitial = true
								}
							}
							if hasInitial {
								orderMu.Lock()
								writeEvents = append(writeEvents, "replay-pass")
								orderMu.Unlock()
								if holdReplay.Swap(false) {
									hookMu.Lock()
									ent, rel := replayEntered, replayRelease
									hookMu.Unlock()
									close(ent)
									<-rel
								}
							}
							if hasAIGP {
								orderMu.Lock()
								writeEvents = append(writeEvents, "aigp-replay")
								orderMu.Unlock()
								if holdAIGP.Swap(false) {
									hookMu.Lock()
									ent, rel := aigpEntered, aigpRelease
									hookMu.Unlock()
									close(ent)
									<-rel
								}
							}
						}
						origHandler(key, items)
					}
					return adapter
				},
			}

			peers := lowLiveStart(t, opts, sourceSettings, destSettings)
			source := selectedFlipConnect(t, peers[0], 0x0a000003, selectedFlipConnectOpts{
				families: []family.Family{family.IPv6Unicast},
			})
			dest := selectedFlipConnect(t, peers[1], 0x0a000002, selectedFlipConnectOpts{
				families:     []family.Family{family.IPv6Unicast},
				routeRefresh: true,
				enhancedRR:   true,
			})
			r := dest.peer.reactor
			if ordinary {
				require.True(t, dest.peer.ordinarySelectedExport())
			} else {
				require.False(t, dest.peer.ordinarySelectedExport())
			}

			lowEventually(t, func() bool {
				addresses.mu.Lock()
				defer addresses.mu.Unlock()
				return len(addresses.watches) != 0
			}, "address watch running")
			require.True(t, igpcost.Resolve(loc, sourceHost.Addr()).Resolved,
				"locrib must resolve source host for AIGP distance")
			initScope := dest.peer.llScope.Load()
			require.NotNil(t, initScope)
			require.True(t, initScope.peerOnLink, "establishment must read modeled /64 subnet via fakeAddressTable")
			require.Equal(t, []netip.Prefix{connected}, initScope.connected)
			clk.drainArmed()

			// Source advertises AIGP-bearing IPv6 route (received AIGP=100, Loc-RIB cost=10 -> 110).
			source.send(t, message.PackTo(&message.Update{
				PathAttributes: aigpV6UpdateAttrs(netip.MustParseAddr(selectedFlipSourceIP).AsSlice(), subjectNLRI, 100),
			}, nil))

			lowEventually(t, func() bool {
				ups := aigpV6UpdatesSince(t, dest, 0, subjectNLRI)
				if len(ups) == 0 {
					return false
				}
				last := ups[len(ups)-1]
				return last.hasMetric && last.metric == 110 && bytes.Equal(last.nextHop, nhPair)
			}, "initial AIGP=110 with 32-octet next hop")

			adMetric, adHas, adFound := lookupAIGPAd(t, r, dest.peer, subjectPfx)
			require.True(t, adFound, "r.aigp.advertised must record initial AIGP advertisement")
			assert.True(t, adHas)
			assert.Equal(t, uint64(110), adMetric)
			waitAdjRIBInApplied(t, source.peer)
			if ordinary {
				drainRIBEvents(t, r.api)
			}

			// =========================================================================
			// Control B: Link-Local-only flip preserves aigpAdvertisement so a later
			// Loc-RIB distance change still triggers AIGP re-advertisement.
			// =========================================================================
			beforeCtrlB := liveFrameCount(dest)
			addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink)})
			addresses.signal()

			lowEventually(t, func() bool {
				ups := aigpV6UpdatesSince(t, dest, beforeCtrlB, subjectNLRI)
				if len(ups) == 0 {
					return false
				}
				last := ups[len(ups)-1]
				return last.hasMetric && last.metric == 110 && bytes.Equal(last.nextHop, nhGlobal)
			}, "Control B: Link-Local-only flip updates next hop to 16-octet while keeping AIGP=110")
			clk.waitArmed(t)

			adMetric, adHas, adFound = lookupAIGPAd(t, r, dest.peer, subjectPfx)
			require.True(t, adFound, "Control B: flip pass must keep aigpAdvertisement intact")
			assert.True(t, adHas)
			assert.Equal(t, uint64(110), adMetric)

			// Subsequent Loc-RIB change (10 -> 18) while on /128 must still trigger AIGP replay (118).
			beforeCtrlBAIGP := liveFrameCount(dest)
			setDistance(18)
			lowEventually(t, func() bool {
				ups := aigpV6UpdatesSince(t, dest, beforeCtrlBAIGP, subjectNLRI)
				if len(ups) == 0 {
					return false
				}
				last := ups[len(ups)-1]
				return last.hasMetric && last.metric == 118 && bytes.Equal(last.nextHop, nhGlobal)
			}, "Control B: later Loc-RIB distance change re-advertises AIGP=118 with 16-octet next hop")

			adMetric, adHas, adFound = lookupAIGPAd(t, r, dest.peer, subjectPfx)
			require.True(t, adFound)
			assert.True(t, adHas)
			assert.Equal(t, uint64(118), adMetric)

			// =========================================================================
			// Control A: Simultaneous Loc-RIB + Link-Local change with stale-built AIGP
			// replay reaching the writer after publication -> noteLinkScopeWrite ->
			// advance fake clock past 1 s cooldown -> trailing pass repairs wire + record.
			// =========================================================================
			if ordinary {
				// Ordinary destination: test BOTH orders (AIGP replay before refresh,
				// and refresh before stale-built AIGP replay).
				//
				// Order 1 (AIGP replay writes first with stale scopeGeneration while
				// worker is parked in 1 s cooldown at /128, then advancing clock runs
				// trailing refresh-selected to repair next hop to 32-octet + AIGP=130).
				genOld := dest.peer.scopeGeneration.Load()
				enteredAIGP1, releaseAIGP1 := armAIGPHold()
				setDistance(30)
				select {
				case <-enteredAIGP1:
				case <-time.After(5 * time.Second):
					t.Fatal("ordinary Order 1: stale-built AIGP replay did not reach worker")
				}

				// Flip /128 -> /64 while worker is still parked in Control B's 1 s cooldown.
				addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipSubnet)})
				addresses.signal()
				lowEventually(t, func() bool {
					return dest.peer.scopeGeneration.Load() > genOld
				}, "ordinary Order 1: /64 link-scope publication raised scopeGeneration")

				// Release stale-built AIGP replay -> writes (AIGP=130, 16-octet [OLD NH])
				// with stale scopeGeneration=genOld < genNew -> noteLinkScopeWrite signals.
				beforeStale1 := liveFrameCount(dest)
				releaseAIGP1()
				lowEventually(t, func() bool {
					ups := aigpV6UpdatesSince(t, dest, beforeStale1, subjectNLRI)
					if len(ups) == 0 {
						return false
					}
					last := ups[len(ups)-1]
					return last.hasMetric && last.metric == 130 && bytes.Equal(last.nextHop, nhGlobal)
				}, "ordinary Order 1: stale-built AIGP replay wrote old 16-octet form with AIGP=130")

				// Advance fake clock past 1 s cooldown -> trailing refresh-selected runs and
				// lands FINAL UPDATE with BOTH AIGP=130 AND 32-octet pair.
				beforeTrailing1 := liveFrameCount(dest)
				clk.Add(defaultReadvertiseCooldown + 100*time.Millisecond)
				waitV6EoRRSince(t, dest, beforeTrailing1)
				ordinaryBoundaryCapture(t, dest)

				ups1 := aigpV6UpdatesSince(t, dest, beforeTrailing1, subjectNLRI)
				require.NotEmpty(t, ups1)
				last1 := ups1[len(ups1)-1]
				assert.True(t, last1.hasMetric)
				assert.Equal(t, uint64(130), last1.metric)
				assert.Equal(t, nhPair, last1.nextHop)

				// Wait for trailing pass cooldown to arm, then expire it so worker is idle at /64.
				clk.waitArmed(t)
				clk.Add(defaultReadvertiseCooldown + 100*time.Millisecond)
				clk.drainArmed()
				drainRIBEvents(t, r.api)

				// Order 2 (refresh-selected writes FIRST at /64 -> /128 while stale-built
				// AIGP replay from /64 is held, then stale AIGP replay is released after
				// refresh settles).
				genBefore2 := dest.peer.scopeGeneration.Load()
				enteredAIGP2, releaseAIGP2 := armAIGPHold()
				setDistance(45)
				select {
				case <-enteredAIGP2:
				case <-time.After(5 * time.Second):
					t.Fatal("ordinary Order 2: stale-built AIGP replay did not reach worker")
				}

				beforeOrder2 := liveFrameCount(dest)
				addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink)})
				addresses.signal()
				lowEventually(t, func() bool {
					return dest.peer.scopeGeneration.Load() > genBefore2
				}, "ordinary Order 2: /128 publication raised scopeGeneration")
				waitV6EoRRSince(t, dest, beforeOrder2)
				clk.waitArmed(t)

				// Release the stale-built AIGP replay after refresh-selected already settled.
				releaseAIGP2()
				forwardSocketBarrier(t, r)
				// Advance clock past 1 s cooldown so any trailing pass triggered by stale write also settles.
				clk.Add(defaultReadvertiseCooldown + 100*time.Millisecond)
				ordinaryBoundaryCapture(t, dest)

				ups2 := aigpV6UpdatesSince(t, dest, beforeOrder2, subjectNLRI)
				require.NotEmpty(t, ups2)
				last2 := ups2[len(ups2)-1]
				assert.True(t, last2.hasMetric)
				assert.Equal(t, uint64(145), last2.metric, "ordinary Order 2: final UPDATE must carry current AIGP=145")
				assert.Equal(t, nhGlobal, last2.nextHop, "ordinary Order 2: final UPDATE must carry current 16-octet next hop")

				adMetric, adHas, adFound = lookupAIGPAd(t, r, dest.peer, subjectPfx)
				require.True(t, adFound)
				assert.True(t, adHas)
				assert.Equal(t, uint64(145), adMetric)

				// Subsequent Loc-RIB change 45 -> 60 still re-advertises cleanly.
				beforeFinal := liveFrameCount(dest)
				setDistance(60)
				lowEventually(t, func() bool {
					ups := aigpV6UpdatesSince(t, dest, beforeFinal, subjectNLRI)
					if len(ups) == 0 {
						return false
					}
					last := ups[len(ups)-1]
					return last.hasMetric && last.metric == 160 && bytes.Equal(last.nextHop, nhGlobal)
				}, "ordinary: subsequent Loc-RIB change still re-advertises AIGP=160 with 16-octet next hop")
			} else {
				// First return worker to idle after Control B's cooldown.
				clk.Add(defaultReadvertiseCooldown + 100*time.Millisecond)
				clk.drainArmed()

				// Part A1 (explicit-role policyReplayHolds): hold the flip pass inside
				// fwdPool while policyReplayHolds > 0, trigger Loc-RIB change 18 -> 24,
				// and verify the AIGP replay executes AFTER the pass's flush.
				orderMu.Lock()
				writeEvents = nil
				orderMu.Unlock()

				enteredReplay, releaseReplay := armReplayHold()
				beforeA1 := liveFrameCount(dest)
				addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipSubnet)})
				addresses.signal()

				select {
				case <-enteredReplay:
				case <-time.After(5 * time.Second):
					t.Fatal("explicit-role flip pass did not reach forward worker")
				}
				require.GreaterOrEqual(t, dest.peer.policyReplayHolds.Load(), int32(1),
					"explicit-role pass must hold policyReplayHolds while relaying")

				// Trigger AIGP replay while policyReplayHolds is held.
				setDistance(24)
				releaseReplay()

				lowEventually(t, func() bool {
					ups := aigpV6UpdatesSince(t, dest, beforeA1, subjectNLRI)
					if len(ups) == 0 {
						return false
					}
					last := ups[len(ups)-1]
					return last.hasMetric && last.metric == 124 && bytes.Equal(last.nextHop, nhPair)
				}, "explicit-role A1: final UPDATE after hold release carries AIGP=124 and 32-octet pair")
				clk.waitArmed(t)

				orderMu.Lock()
				eventsCopy := append([]string(nil), writeEvents...)
				orderMu.Unlock()
				replayIdx := -1
				aigpIdx := -1
				for i, ev := range eventsCopy {
					if ev == "replay-pass" && replayIdx == -1 {
						replayIdx = i
					}
					if ev == "aigp-replay" {
						aigpIdx = i
					}
				}
				require.NotEqual(t, -1, replayIdx, "replay pass must have executed")
				if aigpIdx != -1 {
					assert.Greater(t, aigpIdx, replayIdx, "AIGP replay queued under policyReplayHolds must write after pass flush")
				}

				// Part A2 (explicit-role stale-built AIGP replay during cooldown ->
				// noteLinkScopeWrite -> advance fake clock past 1 s -> trailing pass).
				// Worker is parked in 1 s cooldown at /64 (32-octet, metric=124).
				genOld := dest.peer.scopeGeneration.Load()
				enteredAIGP, releaseAIGP := armAIGPHold()
				setDistance(35)
				select {
				case <-enteredAIGP:
				case <-time.After(5 * time.Second):
					t.Fatal("explicit-role A2: stale-built AIGP replay did not reach worker")
				}

				// Flip /64 -> /128 while worker is in cooldown (genNew > genOld);
				// the trailing pass cannot run until clk advances past 1 s.
				addresses.set([]netip.Prefix{netip.MustParsePrefix(selectedFlipOffLink)})
				addresses.signal()
				lowEventually(t, func() bool {
					return dest.peer.scopeGeneration.Load() > genOld
				}, "explicit-role A2: /128 link-scope publication raised scopeGeneration")

				// Release stale-built AIGP replay: it writes (metric=135, 32-octet [OLD NH])
				// with stale scopeGeneration=genOld < genNew, triggering noteLinkScopeWrite.
				beforeStaleWrite := liveFrameCount(dest)
				releaseAIGP()
				lowEventually(t, func() bool {
					ups := aigpV6UpdatesSince(t, dest, beforeStaleWrite, subjectNLRI)
					if len(ups) == 0 {
						return false
					}
					last := ups[len(ups)-1]
					return last.hasMetric && last.metric == 135 && bytes.Equal(last.nextHop, nhPair)
				}, "explicit-role A2: stale-built AIGP replay wrote old 32-octet form with AIGP=135")

				// Advance fake clock past 1 s cooldown -> trailing pass runs and repairs to 16-octet + AIGP=135.
				beforeTrailing := liveFrameCount(dest)
				clk.Add(defaultReadvertiseCooldown + 100*time.Millisecond)
				lowEventually(t, func() bool {
					ups := aigpV6UpdatesSince(t, dest, beforeTrailing, subjectNLRI)
					if len(ups) == 0 {
						return false
					}
					last := ups[len(ups)-1]
					return last.hasMetric && last.metric == 135 && bytes.Equal(last.nextHop, nhGlobal)
				}, "explicit-role A2: trailing pass after 1s cooldown writes AIGP=135 and 16-octet next hop")

				adMetric, adHas, adFound = lookupAIGPAd(t, r, dest.peer, subjectPfx)
				require.True(t, adFound)
				assert.True(t, adHas)
				assert.Equal(t, uint64(135), adMetric)

				// Subsequent Loc-RIB change 35 -> 50 still re-advertises cleanly.
				beforeFinal := liveFrameCount(dest)
				setDistance(50)
				lowEventually(t, func() bool {
					ups := aigpV6UpdatesSince(t, dest, beforeFinal, subjectNLRI)
					if len(ups) == 0 {
						return false
					}
					last := ups[len(ups)-1]
					return last.hasMetric && last.metric == 150 && bytes.Equal(last.nextHop, nhGlobal)
				}, "explicit-role: subsequent Loc-RIB change still re-advertises AIGP=150 with 16-octet next hop")
			}

			ownershipLiveEstablished(t, []*lowLivePeer{source, dest})
		})
	}
}
