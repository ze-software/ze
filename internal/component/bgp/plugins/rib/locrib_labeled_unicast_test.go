// Design: docs/architecture/plugin/rib-storage-design.md -- BGP-LU Loc-RIB mirroring
// Related: rib_bestchange.go -- bgpLocRIBTarget and mirrorToLocRIB
// Related: rib_remote.go -- insertLocRIB and removeLocRIB for in-process and forked transports
// Related: rib_next_hop.go -- prospective next-hop admission using bgpLocRIBTarget
package rib

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var labeledFamilyV6 = family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIMPLSLabel}

// labeledUpdateBodyV6 builds an UPDATE body announcing one IPv6 labeled unicast
// NLRI via MP_REACH_NLRI (AFI 2 / SAFI 4) with ORIGIN, an empty AS_PATH and a MED.
func labeledUpdateBodyV6(nextHop [16]byte, med uint32, nlriBytes []byte) []byte {
	mpValue := make([]byte, 0, 21+len(nlriBytes))
	mpValue = append(mpValue, 0x00, 0x02, 0x04, 0x10)
	mpValue = append(mpValue, nextHop[:]...)
	mpValue = append(mpValue, 0x00)
	mpValue = append(mpValue, nlriBytes...)

	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP
		0x40, 0x02, 0x00, // AS_PATH = empty
		0x80, 0x04, 0x04, byte(med >> 24), byte(med >> 16), byte(med >> 8), byte(med), // MED
	}
	attrs = append(attrs, 0x80, 0x0e, byte(len(mpValue))) //nolint:gosec // test NLRI is short
	attrs = append(attrs, mpValue...)

	body := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))} //nolint:gosec // test attrs are short
	return append(body, attrs...)
}

// labeledWithdrawBodyV6 builds an UPDATE body withdrawing one IPv6 labeled
// unicast NLRI via MP_UNREACH_NLRI (AFI 2 / SAFI 4).
func labeledWithdrawBodyV6(nlriBytes []byte) []byte {
	mpValue := make([]byte, 0, 3+len(nlriBytes))
	mpValue = append(mpValue, 0x00, 0x02, 0x04)
	mpValue = append(mpValue, nlriBytes...)

	attrs := []byte{0x80, 0x0f, byte(len(mpValue))} //nolint:gosec // test NLRI is short
	attrs = append(attrs, mpValue...)

	body := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))} //nolint:gosec // test attrs are short
	return append(body, attrs...)
}

// ipv4UnicastUpdateBody builds a legacy IPv4 unicast UPDATE announcing prefix
// with ORIGIN, an empty AS_PATH, NEXT_HOP and MED.
func ipv4UnicastUpdateBody(nextHop [4]byte, med uint32, prefix netip.Prefix) []byte {
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP
		0x40, 0x02, 0x00, // AS_PATH = empty
		0x40, 0x03, 0x04, nextHop[0], nextHop[1], nextHop[2], nextHop[3], // NEXT_HOP
		0x80, 0x04, 0x04, byte(med >> 24), byte(med >> 16), byte(med >> 8), byte(med), // MED
	}
	prefixBits := prefix.Bits()
	prefixBytes := (prefixBits + 7) / 8
	body := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))} //nolint:gosec // test attrs are short
	body = append(body, attrs...)
	body = append(body, byte(prefixBits)) //nolint:gosec // IPv4 prefix length <= 32
	return append(body, prefix.Addr().AsSlice()[:prefixBytes]...)
}

// ipv4UnicastWithdrawBody builds a legacy IPv4 unicast withdrawal for prefix.
func ipv4UnicastWithdrawBody(prefix netip.Prefix) []byte {
	prefixBits := prefix.Bits()
	prefixBytes := (prefixBits + 7) / 8
	withdrawn := make([]byte, 0, 1+prefixBytes)
	withdrawn = append(withdrawn, byte(prefixBits)) //nolint:gosec // IPv4 prefix length <= 32
	withdrawn = append(withdrawn, prefix.Addr().AsSlice()[:prefixBytes]...)
	body := []byte{byte(len(withdrawn) >> 8), byte(len(withdrawn))} //nolint:gosec // test withdrawal is short
	body = append(body, withdrawn...)
	return append(body, 0x00, 0x00)
}

// VALIDATES: IPv4 and IPv6 BGP-LU (SAFI 4) routes mirror into IPv4Unicast and
// IPv6Unicast in Loc-RIB under bgpLocRIBInstanceLabeled while bgp-rib retains
// its own per-family best-path records under SAFIMPLSLabel.
// PREVENTS: BGP-LU routes landing in a separate SAFI 4 Loc-RIB table where
// they cannot arbitrate against IGP, static or connected routes in Linux table 0.
func TestBGPLabeledUnicastMirrorsIntoUnicastLocRIB(t *testing.T) {
	r := newTestRIBManager(t)
	nhV4 := netip.MustParseAddr("192.0.2.1")
	nhV6 := netip.MustParseAddr("2001:db8:1::1")
	loc := electionFixtureLocRIB(t, r, nhV4, nhV6)
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	pfxV4 := netip.MustParsePrefix("10.10.10.0/24")
	pfxV6 := netip.MustParsePrefix("2001:db8:10::/48")
	peerV4 := netip.MustParseAddr("198.51.100.1")
	peerV6 := netip.MustParseAddr("2001:db8:99::1")

	feedReceived(r, 1, peerV4, ctxID, labeledUpdateBody(nhV4.As4(), 10,
		labeledNLRI(0, false, pfxV4, []uint32{500})))
	feedReceived(r, 2, peerV6, ctxID, labeledUpdateBodyV6(nhV6.As16(), 10,
		labeledNLRI(0, false, pfxV6, []uint32{600})))

	bestV4, okV4 := loc.Best(family.IPv4Unicast, pfxV4)
	require.True(t, okV4, "IPv4 BGP-LU must mirror into IPv4Unicast Loc-RIB")
	assert.Equal(t, bgpProtocolID, bestV4.Source)
	assert.Equal(t, bgpLocRIBInstanceLabeled, bestV4.Instance)
	assert.Equal(t, uint8(20), bestV4.AdminDistance)
	assert.Equal(t, nhV4, bestV4.NextHop)
	assert.Equal(t, []uint32{500}, bestV4.Labels)
	_, leakedV4 := loc.Lookup(labeledFamily, pfxV4)
	assert.False(t, leakedV4, "IPv4 BGP-LU must not create a separate SAFI 4 Loc-RIB entry")
	assert.Equal(t, 1, bestRecordCount(r, labeledFamily), "bgp-rib keeps IPv4 BGP-LU best record under SAFI 4")
	assert.Equal(t, 0, bestRecordCount(r, family.IPv4Unicast))

	bestV6, okV6 := loc.Best(family.IPv6Unicast, pfxV6)
	require.True(t, okV6, "IPv6 BGP-LU must mirror into IPv6Unicast Loc-RIB")
	assert.Equal(t, bgpProtocolID, bestV6.Source)
	assert.Equal(t, bgpLocRIBInstanceLabeled, bestV6.Instance)
	assert.Equal(t, uint8(20), bestV6.AdminDistance)
	assert.Equal(t, nhV6, bestV6.NextHop)
	assert.Equal(t, []uint32{600}, bestV6.Labels)
	_, leakedV6 := loc.Lookup(labeledFamilyV6, pfxV6)
	assert.False(t, leakedV6, "IPv6 BGP-LU must not create a separate SAFI 4 Loc-RIB entry")
	assert.Equal(t, 1, bestRecordCount(r, labeledFamilyV6), "bgp-rib keeps IPv6 BGP-LU best record under SAFI 4")
	assert.Equal(t, 0, bestRecordCount(r, family.IPv6Unicast))

	// Withdrawing each BGP-LU route removes its unicast Loc-RIB entry.
	feedReceived(r, 1, peerV4, ctxID, labeledWithdrawBody(labeledNLRI(0, false, pfxV4, []uint32{500})))
	feedReceived(r, 2, peerV6, ctxID, labeledWithdrawBodyV6(labeledNLRI(0, false, pfxV6, []uint32{600})))
	_, stillV4 := loc.Lookup(family.IPv4Unicast, pfxV4)
	assert.False(t, stillV4, "withdrawing IPv4 BGP-LU must remove its IPv4Unicast Loc-RIB entry")
	_, stillV6 := loc.Lookup(family.IPv6Unicast, pfxV6)
	assert.False(t, stillV6, "withdrawing IPv6 BGP-LU must remove its IPv6Unicast Loc-RIB entry")
}

// VALIDATES: eBGP BGP-LU (distance 20, label 500) arbitrates against OSPF
// (distance 110) in the same IPv4Unicast Loc-RIB PathGroup and wins; withdrawing
// BGP-LU immediately promotes OSPF.
// PREVENTS: OSPF+LDP (SAFI 1) and BGP-LU (SAFI 4) living in separate Loc-RIB
// PathGroups and letting OSPF clobber BGP-LU in Linux kernel table 0.
func TestBGPLabeledUnicastArbitratesAgainstOSPFInLocRIB(t *testing.T) {
	r := newTestRIBManager(t)
	nhBGP := netip.MustParseAddr("192.0.2.1")
	nhOSPF := netip.MustParseAddr("192.0.2.2")
	loc := electionFixtureLocRIB(t, r, nhBGP, nhOSPF)
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	pfx := netip.MustParsePrefix("10.20.30.0/24")
	ospfID := redistevents.RegisterProtocol("ospf")
	loc.Insert(family.IPv4Unicast, pfx, locrib.Path{
		Source:  ospfID,
		NextHop: nhOSPF,
		Metric:  10,
	})

	initialBest, ok := loc.Best(family.IPv4Unicast, pfx)
	require.True(t, ok)
	require.Equal(t, ospfID, initialBest.Source)
	require.Equal(t, uint8(110), initialBest.AdminDistance)

	peer := netip.MustParseAddr("198.51.100.10")
	feedReceived(r, 1, peer, ctxID, labeledUpdateBody(nhBGP.As4(), 0,
		labeledNLRI(0, false, pfx, []uint32{500})))

	group, found := loc.Lookup(family.IPv4Unicast, pfx)
	require.True(t, found)
	require.Len(t, group.Paths, 2, "BGP-LU and OSPF must arbitrate in one PathGroup")
	_, separate := loc.Lookup(labeledFamily, pfx)
	assert.False(t, separate, "BGP-LU must not sit in a separate SAFI 4 PathGroup")

	best, ok := loc.Best(family.IPv4Unicast, pfx)
	require.True(t, ok)
	assert.Equal(t, bgpProtocolID, best.Source)
	assert.Equal(t, bgpLocRIBInstanceLabeled, best.Instance)
	assert.Equal(t, uint8(20), best.AdminDistance)
	assert.Equal(t, nhBGP, best.NextHop)
	assert.Equal(t, []uint32{500}, best.Labels)

	// Withdrawing BGP-LU promotes OSPF in the same PathGroup.
	feedReceived(r, 1, peer, ctxID, labeledWithdrawBody(labeledNLRI(0, false, pfx, []uint32{500})))
	promoted, ok := loc.Best(family.IPv4Unicast, pfx)
	require.True(t, ok, "withdrawing BGP-LU must promote OSPF")
	assert.Equal(t, ospfID, promoted.Source)
	assert.Equal(t, uint8(110), promoted.AdminDistance)
	assert.Equal(t, nhOSPF, promoted.NextHop)
	assert.Empty(t, promoted.Labels)
}

// VALIDATES: BGP-LU and BGP unicast for the same prefix coexist in IPv4Unicast
// Loc-RIB under distinct instances (bgpLocRIBInstanceLabeled=2 vs
// bgpLocRIBInstance=0) without overwriting each other, and withdrawing either
// leaves the other intact.
// PREVENTS: BGP-LU and BGP unicast colliding on (bgp, Instance=0) when both
// mirror into IPv4Unicast.
func TestBGPLabeledUnicastCoexistsWithBGPUnicastInLocRIB(t *testing.T) {
	r := newTestRIBManager(t)
	nhUnicast := netip.MustParseAddr("192.0.2.1")
	nhLabeled := netip.MustParseAddr("192.0.2.2")
	loc := electionFixtureLocRIB(t, r, nhUnicast, nhLabeled)
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	pfx := netip.MustParsePrefix("10.30.0.0/24")
	peerUnicast := netip.MustParseAddr("198.51.100.11")
	peerLabeled := netip.MustParseAddr("198.51.100.12")

	feedReceived(r, 1, peerUnicast, ctxID, ipv4UnicastUpdateBody(nhUnicast.As4(), 10, pfx))
	feedReceived(r, 2, peerLabeled, ctxID, labeledUpdateBody(nhLabeled.As4(), 5,
		labeledNLRI(0, false, pfx, []uint32{700})))

	group, found := loc.Lookup(family.IPv4Unicast, pfx)
	require.True(t, found)
	require.Len(t, group.Paths, 2, "BGP unicast and BGP-LU must coexist under distinct instances")

	byInstance := make(map[uint32]locrib.Path, len(group.Paths))
	for _, p := range group.Paths {
		assert.Equal(t, bgpProtocolID, p.Source)
		byInstance[p.Instance] = p
	}
	uniPath, hasUni := byInstance[bgpLocRIBInstance]
	require.True(t, hasUni, "unicast path must be stored under bgpLocRIBInstance")
	assert.Equal(t, nhUnicast, uniPath.NextHop)
	assert.Empty(t, uniPath.Labels)

	luPath, hasLU := byInstance[bgpLocRIBInstanceLabeled]
	require.True(t, hasLU, "BGP-LU path must be stored under bgpLocRIBInstanceLabeled")
	assert.Equal(t, nhLabeled, luPath.NextHop)
	assert.Equal(t, []uint32{700}, luPath.Labels)

	// Withdraw BGP-LU: BGP unicast remains intact as best.
	feedReceived(r, 2, peerLabeled, ctxID, labeledWithdrawBody(labeledNLRI(0, false, pfx, []uint32{700})))
	bestAfterLUWithdraw, ok := loc.Best(family.IPv4Unicast, pfx)
	require.True(t, ok)
	assert.Equal(t, bgpLocRIBInstance, bestAfterLUWithdraw.Instance)
	assert.Equal(t, nhUnicast, bestAfterLUWithdraw.NextHop)
	assert.Empty(t, bestAfterLUWithdraw.Labels)

	// Re-announce BGP-LU, then withdraw BGP unicast: BGP-LU remains intact as best.
	feedReceived(r, 2, peerLabeled, ctxID, labeledUpdateBody(nhLabeled.As4(), 5,
		labeledNLRI(0, false, pfx, []uint32{700})))
	feedReceived(r, 1, peerUnicast, ctxID, ipv4UnicastWithdrawBody(pfx))

	bestAfterUniWithdraw, ok := loc.Best(family.IPv4Unicast, pfx)
	require.True(t, ok)
	assert.Equal(t, bgpLocRIBInstanceLabeled, bestAfterUniWithdraw.Instance)
	assert.Equal(t, nhLabeled, bestAfterUniWithdraw.NextHop)
	assert.Equal(t, []uint32{700}, bestAfterUniWithdraw.Labels)
}

// VALIDATES: nextHopResolved evaluates BGP-LU prospective self-recursion
// against the IPv4Unicast Loc-RIB table under bgpLocRIBInstanceLabeled so a
// BGP-LU route that would capture its own next hop is excluded per RFC 4271
// Section 9.1.2.
// PREVENTS: prospective next-hop admission checking SAFI 4 instead of SAFI 1
// and admitting a self-recursive BGP-LU route.
func TestBGPLabeledUnicastProspectiveSelfRecursionExcluded(t *testing.T) {
	r := newTestRIBManager(t)
	loc := locrib.NewRIB()
	r.SetLocRIB(loc)
	igpcost.Set(func(addr netip.Addr) igpcost.Distance { return igpcost.Resolve(loc, addr) })
	t.Cleanup(func() {
		r.SetLocRIB(nil)
		igpcost.Set(nil)
	})

	ospfID := redistevents.RegisterProtocol("ospf")
	coverPfx := netip.MustParsePrefix("10.40.0.0/16")
	loc.Insert(family.IPv4Unicast, coverPfx, locrib.Path{
		Source:    ospfID,
		Interface: "eth0",
		Metric:    10,
	})

	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	peer := netip.MustParseAddr("198.51.100.20")
	nhInsidePrefix := netip.MustParseAddr("10.40.0.1")

	// Self-recursive: 10.40.0.0/24 (distance 20) would override 10.40.0.0/16
	// (distance 110) for its own next hop 10.40.0.1.
	selfPfx := netip.MustParsePrefix("10.40.0.0/24")
	feedReceived(r, 1, peer, ctxID, labeledUpdateBody(nhInsidePrefix.As4(), 0,
		labeledNLRI(0, false, selfPfx, []uint32{800})))
	_, installedSelf := loc.Lookup(family.IPv4Unicast, selfPfx)
	assert.False(t, installedSelf, "self-recursive BGP-LU route must be excluded before Loc-RIB install")

	// Control: a distinct prefix using the same reachable next hop is admitted.
	okPfx := netip.MustParsePrefix("10.41.0.0/24")
	feedReceived(r, 1, peer, ctxID, labeledUpdateBody(nhInsidePrefix.As4(), 0,
		labeledNLRI(0, false, okPfx, []uint32{801})))
	best, ok := loc.Best(family.IPv4Unicast, okPfx)
	require.True(t, ok, "non-self-recursive BGP-LU route must be admitted")
	assert.Equal(t, bgpLocRIBInstanceLabeled, best.Instance)
	assert.Equal(t, []uint32{801}, best.Labels)
}

// VALIDATES: forked bgp-rib sends (IPv4Unicast, bgpLocRIBInstanceLabeled) on
// prospective route-metrics, route-install and route-remove RPCs for a BGP-LU
// route.
// PREVENTS: forked bgp-rib diverging from in-process mirroring and sending
// SAFI 4 or Instance 0 over route-install / route-remove RPCs.
func TestBGPLabeledUnicastForkedSinkUsesUnicastAndLabeledInstance(t *testing.T) {
	clientSide, engineSide := net.Pipe()
	client := sdk.NewWithConn("bgp-rib", clientSide)
	engine := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	nh := netip.MustParseAddr("192.0.2.50")
	engineRIB := locrib.NewRIB()
	connected := redistevents.RegisterProtocol("connected")
	engineRIB.Insert(family.IPv4Unicast, netip.PrefixFrom(nh, 32), locrib.Path{
		Source:    connected,
		Interface: "fork-lu0",
	})

	prospectiveSeen := make(chan rpc.RouteInstallEntry, 8)
	installedSeen := make(chan rpc.RouteInstallEntry, 8)
	removedSeen := make(chan rpc.RouteRemoveEntry, 8)
	serverErrors := make(chan error, 1)
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		for req := range engine.Requests() {
			var result any
			var err error
			switch req.Method {
			case rpc.MethodRouteMetrics:
				var input rpc.RouteMetricsInput
				err = json.Unmarshal(req.Params, &input)
				out := &rpc.RouteMetricsOutput{Revision: engineRIB.Revision()}
				for i, text := range input.Addresses {
					addr, parseErr := netip.ParseAddr(text)
					if parseErr != nil {
						err = parseErr
						break
					}
					var distance igpcost.Distance
					if i < len(input.ProspectiveRoutes) {
						entry := input.ProspectiveRoutes[i]
						prospectiveSeen <- entry
						fam := family.Family{AFI: family.AFI(entry.AFI), SAFI: family.SAFI(entry.SAFI)}
						pfx, pfxErr := netip.ParsePrefix(entry.Prefix)
						if pfxErr != nil {
							err = pfxErr
							break
						}
						offered := locrib.Path{
							Source: bgpProtocolID, Instance: entry.Instance,
							NextHop: addr, IsBGP: entry.IsBGP, IsEBGP: entry.IsEBGP,
							Metric: entry.Metric, AIGP: entry.AIGP, AIGPPresent: entry.AIGPPresent,
						}
						distance = igpcost.ResolveProspective(engineRIB, addr, fam, pfx, offered)
					} else {
						distance = igpcost.Resolve(engineRIB, addr)
					}
					out.Distances = append(out.Distances, rpc.RouteMetric{
						Cost: distance.Cost, Resolved: distance.Resolved,
						Recursive: distance.Recursive, MissingAIGP: distance.MissingAIGP,
					})
				}
				result = out
			case rpc.MethodRouteInstall:
				var input rpc.RouteInstallInput
				err = json.Unmarshal(req.Params, &input)
				for _, entry := range input.Routes {
					installedSeen <- entry
				}
				result = &rpc.RouteInstallOutput{Installed: uint32(len(input.Routes))}
			case rpc.MethodRouteRemove:
				var input rpc.RouteRemoveInput
				err = json.Unmarshal(req.Params, &input)
				for _, entry := range input.Routes {
					removedSeen <- entry
				}
				result = &rpc.RouteRemoveOutput{Removed: uint32(len(input.Routes))}
			default:
				err = fmt.Errorf("unexpected engine call %s", req.Method)
			}
			if err == nil {
				err = engine.SendResult(ctx, req.ID, result)
			}
			if err != nil {
				select {
				case serverErrors <- err:
				default:
				}
				_ = engine.SendError(ctx, req.ID, err.Error())
				return
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		_ = client.Close()
		_ = engine.Close()
		<-serverDone
	})

	r := newRIBManager(client)
	r.setupRemoteRIB(ctx)
	t.Cleanup(func() {
		for _, routes := range r.bgpPeers {
			routes.Release()
		}
	})

	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	peer := netip.MustParseAddr("198.51.100.50")
	pfx := netip.MustParsePrefix("10.50.0.0/24")

	feedReceived(r, 1, peer, ctxID, labeledUpdateBody(nh.As4(), 0,
		labeledNLRI(0, false, pfx, []uint32{500})))

	select {
	case entry := <-prospectiveSeen:
		assert.Equal(t, uint16(family.AFIIPv4), entry.AFI)
		assert.Equal(t, uint8(family.SAFIUnicast), entry.SAFI)
		assert.Equal(t, bgpLocRIBInstanceLabeled, entry.Instance)
		assert.Equal(t, pfx.String(), entry.Prefix)
	case err := <-serverErrors:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("forked bgp-rib did not send prospective route-metrics RPC")
	}

	select {
	case entry := <-installedSeen:
		assert.Equal(t, uint16(family.AFIIPv4), entry.AFI)
		assert.Equal(t, uint8(family.SAFIUnicast), entry.SAFI)
		assert.Equal(t, bgpLocRIBInstanceLabeled, entry.Instance)
		assert.Equal(t, pfx.String(), entry.Prefix)
		assert.Equal(t, nh.String(), entry.NextHop)
		assert.Equal(t, []uint32{500}, entry.Labels)
	case err := <-serverErrors:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("forked bgp-rib did not send route-install RPC")
	}

	feedReceived(r, 1, peer, ctxID, labeledWithdrawBody(labeledNLRI(0, false, pfx, []uint32{500})))

	select {
	case entry := <-removedSeen:
		assert.Equal(t, uint16(family.AFIIPv4), entry.AFI)
		assert.Equal(t, uint8(family.SAFIUnicast), entry.SAFI)
		assert.Equal(t, bgpLocRIBInstanceLabeled, entry.Instance)
		assert.Equal(t, pfx.String(), entry.Prefix)
	case err := <-serverErrors:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("forked bgp-rib did not send route-remove RPC")
	}
}
