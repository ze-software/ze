// Design: docs/architecture/wire/ospf.md -- OSPF Segment Routing MPLS label install.
// Related: sr_install.go -- srEndedPrefixes, the decision these tests drive.
// Related: sr_fib.go -- withdrawPrefixSID and withdrawAdjSID, which tell two label users apart.
// Related: sr_own_sid_test.go -- the engine and the peer of every topology here.
//
// VALIDATES: OSPFv2 pops the label of its own Prefix-SID only where the segment ends, and
// swaps it where this router advertises the SID of another router's prefix.
// PREVENTS: an area border router or NSSA translator that takes a packet off its label
// switched path, and a reload that removes a label under its new user.
package ospf

import (
	"net/netip"
	"slices"
	"testing"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/sr"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// requireSwapAlone fails unless f wants the swap of in to out and nothing else.
func requireSwapAlone(t *testing.T, f *srFIB, in, out uint32) {
	t.Helper()
	pops, swaps := ownSIDWanted(f)
	if len(pops) != 0 || len(swaps) != 1 {
		t.Fatalf("wanted pops %+v and swaps %+v, want the swap of %d alone", pops, swaps, in)
	}
	if got := swaps[in].OutLabels; len(got) != 1 || got[0] != out {
		t.Fatalf("swap of %d = %+v, want out-label %d", in, swaps[in], out)
	}
}

// segmentEndFar is the router of area 0.0.0.1.
var segmentEndFar = types.RouterID{10, 0, 0, 3}

// segmentEndABR attaches e to area 0.0.0.1 as well, with ranges on it. There 10.0.0.3, whose
// SRGB is 40000/1000, advertises 10.9.9.9/32 and binds index 9 to it, without PHP.
func segmentEndABR(t *testing.T, e *engine, ranges ...ospfspf.AreaRange) {
	t.Helper()
	area := types.AreaID{0, 0, 0, 1}
	toFar := packet.RouterLink{Type: packet.RouterLinkTypeP2P, LinkID: types.LinkStateID(segmentEndFar), LinkData: [4]byte{10, 0, 1, 1}, Metric: 10}
	toSelf := packet.RouterLink{Type: packet.RouterLinkTypeP2P, LinkID: types.LinkStateID(ownSIDSelf), LinkData: [4]byte{10, 0, 1, 3}, Metric: 10}
	if !e.lsdb.Install(area, bgplsReachabilityRouter(ownSIDSelf, toFar)) {
		t.Fatal("install this router's Router-LSA in area 0.0.0.1")
	}
	if !e.lsdb.Install(area, bgplsReachabilityRouter(segmentEndFar, toSelf, ownSIDHostStub([4]byte{10, 9, 9, 9}))) {
		t.Fatal("install the far router's Router-LSA")
	}
	opaque := func(opaqueType uint8, body []byte) {
		t.Helper()
		if _, ok := e.lsdb.OriginateOpaque(ospflsdb.OpaqueOriginateInput{
			Router: segmentEndFar, OpaqueType: opaqueType, Scope: types.LSTypeOpaqueArea, Area: area, Options: types.OptionO, Body: body,
		}); !ok {
			t.Fatalf("install opaque type %d of the far router", opaqueType)
		}
	}
	opaque(packet.RIOpaqueType, packet.EncodeRITLVs([]packet.RITLV{
		{Type: sr.V4TypeSRAlgorithm, Value: []byte{0}},
		{Type: sr.V4TypeSRGB, Value: sr.EncodeRangeValue(sr.LabelRange{Base: 40000, Size: 1000})},
	}))
	opaque(packet.ExtPrefixOpaqueType, packet.EncodeExtPrefixLSA(packet.ExtPrefixLSA{Prefixes: []packet.ExtPrefixTLV{{
		RouteType: packet.ExtRouteTypeIntraArea, PrefixLength: 32, AF: packet.ExtPrefixAFIPv4Unicast, AddressPrefix: [4]byte{10, 9, 9, 9},
		SubTLVs: []packet.ExtSubTLV{{Type: sr.V4TypePrefixSID, Value: sr.EncodePrefixSIDValue(
			sr.PrefixSID{Flags: sr.SIDFlags{NP: true}, Index: 9})}},
	}}}))
	e.spf.SetAreas([]types.AreaID{types.BackboneArea, area})
	e.spf.SetAreaConfigs([]ospfspf.AreaConfig{{AreaID: types.BackboneArea}, {AreaID: area, Ranges: ranges}})
}

// TestSROwnPrefixSIDAtAnABR proves an area border router swaps the label of a prefix it only
// summarizes, and pops the label of a segment that ends at it. Method: a real SPF run over
// two areas, which originates the Type 3 of each prefix into the other area before its hook
// installs the labels. The three SIDs have the same flags, so only the route differs.
func TestSROwnPrefixSIDAtAnABR(t *testing.T) {
	start := func(t *testing.T, prefix netip.Prefix, index uint32, ranges ...ospfspf.AreaRange) *srFIB {
		t.Helper()
		e := ownSIDEngineV4(t, &srCaptureBus{})
		segmentEndABR(t, e, ranges...)
		srWire.set(ownSIDSelf, ownSIDConfig(sr.PrefixSIDConfig{Prefix: prefix, Index: index, NoPHP: true}))

		e.spf.Run()

		adverts := e.selfPrefixAdverts(ownSIDSelf)
		if !slices.ContainsFunc(adverts, func(adv extPrefixAdvert) bool {
			return adv.prefix == prefix && adv.routeType == packet.ExtRouteTypeInterArea
		}) {
			t.Fatalf("precondition: this router advertises %+v, want a summary of %s", adverts, prefix)
		}
		return e.srInstaller.fib
	}
	t.Run("another router's prefix", func(t *testing.T) {
		requireSwapAlone(t, start(t, netip.MustParsePrefix("10.9.9.9/32"), 9), 16009, 40009)
	})
	t.Run("area range", func(t *testing.T) {
		block := netip.MustParsePrefix("10.9.0.0/16")
		pops, _ := ownSIDWanted(start(t, block, 10, ospfspf.AreaRange{Prefix: block, Advertise: true}))
		requireOwnPop(t, pops[16010], 16010, block)
	})
	t.Run("attached prefix", func(t *testing.T) {
		attached := netip.MustParsePrefix("10.255.255.2/32")
		pops, _ := ownSIDWanted(start(t, attached, 200))
		requireOwnPop(t, pops[16200], 16200, attached)
	})
}

// TestSROwnPrefixSIDOfATranslatedPrefix proves the Type 5 an NSSA translator originates for
// another router's prefix does not end its segment, while one this router redistributes
// does. Method: SPF holds a route to 10.8.8.8/32 through the peer in both cases, and the
// engine's translation record is the only difference.
func TestSROwnPrefixSIDOfATranslatedPrefix(t *testing.T) {
	host := [4]byte{10, 8, 8, 8}
	prefix := netip.PrefixFrom(netip.AddrFrom4(host), 32)
	start := func(t *testing.T, translated bool) *srFIB {
		t.Helper()
		e := ownSIDEngineV4(t, &srCaptureBus{}, ownSIDHostStub([4]byte{10, 8, 8, 8}))
		ownSIDPeerBinds(t, e, host, 8)
		_, stored, err := e.lsdb.OriginateExternal(ownSIDSelf, host, [4]byte{255, 255, 255, 255}, types.OptionE, true, 20, [4]byte{10, 0, 0, 2}, 0)
		if err != nil || !stored {
			t.Fatalf("originate the Type 5: stored=%v err=%v", stored, err)
		}
		if translated {
			e.mu.Lock()
			e.translations = map[[4]byte]types.AreaID{host: {0, 0, 0, 1}}
			e.mu.Unlock()
		}
		srWire.set(ownSIDSelf, ownSIDConfig(sr.PrefixSIDConfig{Prefix: prefix, Index: 8, NoPHP: true}))

		e.spf.Run()

		return e.srInstaller.fib
	}
	t.Run("translated", func(t *testing.T) {
		requireSwapAlone(t, start(t, true), 16008, 30008)
	})
	t.Run("redistributed", func(t *testing.T) {
		pops, swaps := ownSIDWanted(start(t, false))
		if len(swaps) != 0 {
			t.Fatalf("swaps = %+v, want none", swaps)
		}
		requireOwnPop(t, pops[16008], 16008, prefix)
	})
}

// TestSROwnPrefixSIDNeedsItsCarrier proves OSPFv2 pops nothing for a Prefix-SID it cannot
// advertise: without `opaque` and `extended-prefix` no Extended Prefix LSA leaves this
// router, and the label belongs to the router that does advertise the SID. Method: the peer
// advertises the same prefix, so a pop would replace the swap toward it.
func TestSROwnPrefixSIDNeedsItsCarrier(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		opaque, extendedPrefix bool
	}{
		{"opaque false", false, true},
		{"extended-prefix false", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := ownSIDEngineV4(t, &srCaptureBus{}, ownSIDHostStub([4]byte{10, 255, 255, 2}))
			ownSIDPeerBinds(t, e, [4]byte{10, 255, 255, 2}, 200)
			e.mu.Lock()
			e.cfg.Opaque, e.cfg.ExtendedPrefix = tc.opaque, tc.extendedPrefix
			e.mu.Unlock()
			srWire.set(ownSIDSelf, ownSIDConfig(sr.PrefixSIDConfig{Prefix: netip.MustParsePrefix("10.255.255.2/32"), Index: 200, NoPHP: true}))

			e.spf.Run()

			requireSwapAlone(t, e.srInstaller.fib, 16200, 30200)
		})
	}
}

// TestSRLabelPassesBetweenPrefixSIDAndAdjSID proves the previous user of a label withdraws
// nothing once a reload gave the label to another. Method: both orders a reload can produce,
// on the one srFIB an engine has: the Adj-SID takes a label of the old SRGB before the next
// SPF pass, and that pass takes a label of the old SRLB before the Adj-SID is retired.
func TestSRLabelPassesBetweenPrefixSIDAndAdjSID(t *testing.T) {
	own := srOwnPrefixSID{Prefix: netip.MustParsePrefix("10.255.255.2/32")}
	nh := netip.MustParseAddr("10.0.0.2")
	srgb := func(base uint32) sr.SRGB { return sr.NewSRGB([]sr.LabelRange{{Base: base, Size: 1000}}) }
	requireKept := func(t *testing.T, entries []mplsfibevents.Entry, label uint32) {
		t.Helper()
		for i := range entries {
			if entries[i].Action == mplsfibevents.ActionRemove && entries[i].InLabel == label {
				t.Fatalf("label %d was withdrawn under its new user: %+v", label, entries)
			}
		}
	}
	t.Run("to the Adj-SID", func(t *testing.T) {
		bus := &srCaptureBus{}
		inst := newTestInstaller(bus)
		inst.installRoutes(nil, nil, nil, nil, srgb(16000), own)
		inst.fib.installAdjSID(16000, nh)
		before := len(bus.entries)

		inst.installRoutes(nil, nil, nil, nil, srgb(17000), own)

		requireKept(t, bus.entries[before:], 16000)
		pops, _ := ownSIDWanted(inst.fib)
		if pops[16000].NextHop != nh {
			t.Fatalf("wanted pops = %+v, want 16000 still toward %s", pops, nh)
		}
		inst.fib.withdrawAdjSID(16000)
		if last := bus.last(); last.Action != mplsfibevents.ActionRemove || last.InLabel != 16000 {
			t.Fatalf("last entry = %+v, want the Adj-SID to withdraw its own label", last)
		}
	})
	t.Run("to the Prefix-SID", func(t *testing.T) {
		bus := &srCaptureBus{}
		inst := newTestInstaller(bus)
		inst.fib.installAdjSID(15000, nh)
		inst.installRoutes(nil, nil, nil, nil, srgb(15000), own)
		before := len(bus.entries)

		inst.fib.withdrawAdjSID(15000)

		requireKept(t, bus.entries[before:], 15000)
		pops, _ := ownSIDWanted(inst.fib)
		requireOwnPop(t, pops[15000], 15000, own.Prefix)
	})
}
