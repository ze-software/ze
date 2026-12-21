// Design: docs/architecture/wire/ospf.md -- OSPF Segment Routing MPLS label install.
// Related: sr_install.go -- srOwnPrefixSIDs and installRoutes, the code these tests drive.
// Related: sr_fib.go -- programOwnPop, the entry they read.
// Related: config_transaction.go -- installSegmentRouting, the reload path.
//
// VALIDATES: the label this router asked its neighbors to keep (NP-Flag set, E-Flag clear)
// has a pop in this router's own label table, in OSPFv2 and OSPFv3, and the entry follows
// the configuration.
// PREVENTS: a compliant neighbor's labeled packets dropped here because the kernel has no
// entry for the label this router advertised.
package ospf

import (
	"maps"
	"net/netip"
	"testing"
	"time"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/sr"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// ownSIDSelf and ownSIDPeer are the two routers of every topology here.
var (
	ownSIDSelf = types.RouterID{10, 0, 0, 1}
	ownSIDPeer = types.RouterID{10, 0, 0, 2}
)

// ownSIDWanted copies the pops and swaps f wants installed.
func ownSIDWanted(f *srFIB) (pops, swaps map[uint32]mplsfibevents.Entry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.pops), maps.Clone(f.swaps)
}

// requireOwnPop fails unless entry is the local pop of label for fec: no next hop and no
// out-label, so the writer hands the packet to this router's own forwarding.
func requireOwnPop(t *testing.T, entry mplsfibevents.Entry, label uint32, fec netip.Prefix) {
	t.Helper()
	if entry.Action != mplsfibevents.ActionAdd || entry.Op != mplsfibevents.OpPop || entry.InLabel != label {
		t.Fatalf("entry = %+v, want an added pop of in-label %d", entry, label)
	}
	if entry.FEC != fec {
		t.Fatalf("pop of %d names FEC %s, want %s", label, entry.FEC, fec)
	}
	if entry.NextHop.IsValid() || len(entry.OutLabels) != 0 {
		t.Fatalf("pop of %d has next hop %s and out-labels %v, want neither", label, entry.NextHop, entry.OutLabels)
	}
}

// ownSIDEngineV4 builds OSPFv2 router 10.0.0.1 with a real SPF computer and LSDB. It
// advertises 10.255.255.2/32 and reaches 10.0.0.2, whose SRGB is 30000/1000 and which
// advertises peerStubs. SPF runs only when a test calls it.
func ownSIDEngineV4(t *testing.T, bus *srCaptureBus, peerStubs ...packet.RouterLink) *engine {
	t.Helper()
	srTestReset(t)
	e := newEngine(nil)
	if e.srReplayUnsub != nil {
		e.srReplayUnsub()
		e.srReplayUnsub = nil
	}
	e.spf.Stop()
	e.cfg.RouterID = ownSIDSelf
	e.cfg.Opaque, e.cfg.ExtendedPrefix = true, true // without both, OSPFv2 advertises no SID
	e.initSPFWithLocRIB(locrib.NewRIB())
	e.srInstaller = newTestInstaller(bus)
	t.Cleanup(e.shutdown)
	e.spf.SetTimers(time.Hour, time.Hour, time.Hour)
	e.spf.SetRoot(ownSIDSelf)
	e.spf.SetAreas([]types.AreaID{types.BackboneArea})

	toPeer := packet.RouterLink{Type: packet.RouterLinkTypeP2P, LinkID: types.LinkStateID(ownSIDPeer), LinkData: [4]byte{10, 0, 0, 1}, Metric: 10}
	toSelf := packet.RouterLink{Type: packet.RouterLinkTypeP2P, LinkID: types.LinkStateID(ownSIDSelf), LinkData: [4]byte{10, 0, 0, 2}, Metric: 10}
	if !e.lsdb.Install(types.BackboneArea, bgplsReachabilityRouter(ownSIDSelf, toPeer, ownSIDHostStub([4]byte{10, 255, 255, 2}))) {
		t.Fatal("install this router's Router-LSA")
	}
	if !e.lsdb.Install(types.BackboneArea, bgplsReachabilityRouter(ownSIDPeer, append([]packet.RouterLink{toSelf}, peerStubs...)...)) {
		t.Fatal("install the peer's Router-LSA")
	}
	rfc8665SPFOriginate(t, e, ownSIDPeer, packet.RIOpaqueType, 0, packet.EncodeRITLVs([]packet.RITLV{
		{Type: sr.V4TypeSRAlgorithm, Value: []byte{0}},
		{Type: sr.V4TypeSRGB, Value: sr.EncodeRangeValue(sr.LabelRange{Base: 30000, Size: 1000})},
	}))
	return e
}

func ownSIDHostStub(host [4]byte) packet.RouterLink {
	return packet.RouterLink{Type: packet.RouterLinkTypeStub, LinkID: types.LinkStateID(host), LinkData: [4]byte{255, 255, 255, 255}}
}

// ownSIDPeerBinds makes the peer advertise a no-PHP Prefix-SID for one host prefix.
func ownSIDPeerBinds(t *testing.T, e *engine, host [4]byte, index uint32) {
	t.Helper()
	rfc8665SPFOriginate(t, e, ownSIDPeer, packet.ExtPrefixOpaqueType, 1, packet.EncodeExtPrefixLSA(packet.ExtPrefixLSA{
		Prefixes: []packet.ExtPrefixTLV{{
			RouteType: packet.ExtRouteTypeIntraArea, PrefixLength: 32, AF: packet.ExtPrefixAFIPv4Unicast, AddressPrefix: host,
			SubTLVs: []packet.ExtSubTLV{{Type: sr.V4TypePrefixSID, Value: sr.EncodePrefixSIDValue(
				sr.PrefixSID{Flags: sr.SIDFlags{NP: true}, Index: index})}},
		}},
	}))
}

// ownSIDConfig is an enabled SR config with SRGB 16000/1000 and the given Prefix-SIDs.
func ownSIDConfig(prefixes ...sr.PrefixSIDConfig) sr.SRConfig {
	return sr.SRConfig{Enabled: true, SRGB: []sr.LabelRange{{Base: 16000, Size: 1000}}, Prefixes: prefixes}
}

// TestSROwnPrefixSIDPopFollowsFlags runs the post-SPF hook of one engine per address family
// for each NP/E combination. Goal: the pop exists exactly when RFC 8665 Section 5 and RFC
// 8666 Section 6 make the neighbor keep the label. Method: configure one own Prefix-SID of
// index 200, run the hook, read every entry it emitted.
func TestSROwnPrefixSIDPopFollowsFlags(t *testing.T) {
	families := []struct {
		name   string
		fec    netip.Prefix
		source uint16
		build  func(t *testing.T, bus *srCaptureBus) *engine
	}{
		{"ospfv2", netip.MustParsePrefix("10.255.255.2/32"), mplsSourceOSPFSR, func(t *testing.T, bus *srCaptureBus) *engine {
			return ownSIDEngineV4(t, bus)
		}},
		{"ospfv3", netip.MustParsePrefix("2001:db8:cafe::2/128"), mplsSourceOSPFv3SR, ownSIDEngineV6},
	}
	flags := []struct {
		name                string
		noPHP, explicitNull bool
		wantPop             bool
	}{
		{"no-php", true, false, true},
		{"php", false, false, false},
		{"explicit-null", true, true, false},
		{"explicit-null without no-php", false, true, false},
	}
	for _, family := range families {
		for _, flag := range flags {
			t.Run(family.name+"/"+flag.name, func(t *testing.T) {
				bus := &srCaptureBus{}
				e := family.build(t, bus)
				srWire.set(ownSIDSelf, ownSIDConfig(sr.PrefixSIDConfig{
					Prefix: family.fec, Index: 200, NoPHP: flag.noPHP, ExplicitNull: flag.explicitNull}))

				e.srInstallFromRoutes()

				if !flag.wantPop {
					if len(bus.entries) != 0 {
						t.Fatalf("no neighbor sends this label, yet the hook emitted %+v", bus.entries)
					}
					return
				}
				if len(bus.entries) != 1 {
					t.Fatalf("the hook emitted %+v, want one pop", bus.entries)
				}
				requireOwnPop(t, bus.entries[0], 16200, family.fec)
				if bus.entries[0].Source != family.source {
					t.Fatalf("pop source = %d, want %d", bus.entries[0].Source, family.source)
				}
			})
		}
	}
}

// ownSIDEngineV6 builds OSPFv3 router 10.0.0.1 with an empty LSDB.
func ownSIDEngineV6(t *testing.T, bus *srCaptureBus) *engine {
	t.Helper()
	srTestReset(t)
	e := newV6RIEngine(t)
	t.Cleanup(e.shutdown)
	e.cfg.RouterID = ownSIDSelf
	e.srInstaller = newTestInstallerV6(bus)
	return e
}

// TestSROwnPrefixSIDDualStack proves each family pops its own prefixes when both configure
// SR. Method: distinct indexes per family; the shared config srWire.get answers is the IPv4
// block, so an IPv6 engine that read it would pop 16001 and leave 16200 out.
func TestSROwnPrefixSIDDualStack(t *testing.T) {
	v4 := sr.PrefixSIDConfig{Prefix: netip.MustParsePrefix("10.255.255.2/32"), Index: 1, NoPHP: true}
	v6 := sr.PrefixSIDConfig{Prefix: netip.MustParsePrefix("2001:db8:cafe::2/128"), Index: 200, NoPHP: true}
	for _, tc := range []struct {
		name  string
		build func(t *testing.T, bus *srCaptureBus) *engine
		label uint32
		fec   netip.Prefix
	}{
		{"ospfv2", func(t *testing.T, bus *srCaptureBus) *engine { return ownSIDEngineV4(t, bus) }, 16001, v4.Prefix},
		{"ospfv3", ownSIDEngineV6, 16200, v6.Prefix},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := &srCaptureBus{}
			e := tc.build(t, bus)
			srWire.set(ownSIDSelf, ownSIDConfig(v4))
			srWire.setV6(ownSIDSelf, ownSIDConfig(v6))

			e.srInstallFromRoutes()

			if len(bus.entries) != 1 {
				t.Fatalf("the hook emitted %+v, want the one pop of this family", bus.entries)
			}
			requireOwnPop(t, bus.entries[0], tc.label, tc.fec)
		})
	}
}

// TestSROwnPrefixSIDWithdrawn proves the pop leaves with the SID and with Segment Routing.
// Method: install it, take the SID or the whole SR config away, run the hook again, and
// require the removal on the bus and nothing left wanted.
func TestSROwnPrefixSIDWithdrawn(t *testing.T) {
	fec := netip.MustParsePrefix("2001:db8:cafe::2/128")
	for _, tc := range []struct {
		name string
		next sr.SRConfig
	}{
		{"the SID is removed", ownSIDConfig()},
		{"the SID asks for PHP", ownSIDConfig(sr.PrefixSIDConfig{Prefix: fec, Index: 200})},
		{"segment routing is removed", sr.SRConfig{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := &srCaptureBus{}
			e := ownSIDEngineV6(t, bus)
			srWire.set(ownSIDSelf, ownSIDConfig(sr.PrefixSIDConfig{Prefix: fec, Index: 200, NoPHP: true}))
			e.srInstallFromRoutes()
			if pops, _ := ownSIDWanted(e.srInstaller.fib); len(pops) != 1 {
				t.Fatalf("precondition: wanted pops = %+v, want the own pop", pops)
			}
			before := len(bus.entries)

			srWire.set(ownSIDSelf, tc.next)
			e.srInstallFromRoutes()

			removed := bus.entries[before:]
			if len(removed) != 1 || removed[0].Action != mplsfibevents.ActionRemove || removed[0].Op != mplsfibevents.OpPop || removed[0].InLabel != 16200 {
				t.Fatalf("the hook emitted %+v, want the removal of pop 16200", removed)
			}
			if pops, _ := ownSIDWanted(e.srInstaller.fib); len(pops) != 0 {
				t.Fatalf("pops still wanted after the withdrawal: %+v", pops)
			}
		})
	}
}

// TestSROwnPrefixSIDAnycast proves the own pop wins over the transit entry of a prefix the
// peer advertises too, and that the transit entry is back once this router stops
// advertising the SID. Method: a real SPF run, whose route for the shared prefix leads to
// the peer, so a build without the rule swaps 16200 to the peer's 30200.
func TestSROwnPrefixSIDAnycast(t *testing.T) {
	fec := netip.MustParsePrefix("10.255.255.2/32")
	bus := &srCaptureBus{}
	e := ownSIDEngineV4(t, bus, ownSIDHostStub([4]byte{10, 255, 255, 2}))
	ownSIDPeerBinds(t, e, [4]byte{10, 255, 255, 2}, 200)
	srWire.set(ownSIDSelf, ownSIDConfig(sr.PrefixSIDConfig{Prefix: fec, Index: 200, NoPHP: true}))

	e.spf.Run()

	if routes := e.srRoutes(); len(routes) != 1 || routes[0].Prefix != fec {
		t.Fatalf("precondition: SR routes = %+v, want the one toward the peer's copy of %s", routes, fec)
	}
	pops, swaps := ownSIDWanted(e.srInstaller.fib)
	if len(pops) != 1 || len(swaps) != 0 {
		t.Fatalf("wanted pops %+v and swaps %+v, want the own pop alone", pops, swaps)
	}
	requireOwnPop(t, pops[16200], 16200, fec)

	srWire.set(ownSIDSelf, ownSIDConfig())
	e.spf.Run()

	pops, swaps = ownSIDWanted(e.srInstaller.fib)
	if len(pops) != 0 {
		t.Fatalf("pops %+v still wanted after the SID was removed", pops)
	}
	if out := swaps[16200].OutLabels; len(out) != 1 || out[0] != 30200 {
		t.Fatalf("swap of 16200 = %+v, want it toward the peer's 30200", swaps[16200])
	}
}

// TestSROwnPrefixSIDOnlyForAdvertisedPrefix proves OSPFv2 pops nothing for a configured
// Prefix-SID of a prefix this router does not advertise: srBuildPrefixSID never sends it,
// and the label belongs to the router that does. Method: the peer advertises 10.9.9.9/32
// and its SID; this router's config names the same prefix and index.
func TestSROwnPrefixSIDOnlyForAdvertisedPrefix(t *testing.T) {
	bus := &srCaptureBus{}
	e := ownSIDEngineV4(t, bus, ownSIDHostStub([4]byte{10, 9, 9, 9}))
	ownSIDPeerBinds(t, e, [4]byte{10, 9, 9, 9}, 9)
	srWire.set(ownSIDSelf, ownSIDConfig(sr.PrefixSIDConfig{Prefix: netip.MustParsePrefix("10.9.9.9/32"), Index: 9, NoPHP: true}))

	e.spf.Run()

	pops, swaps := ownSIDWanted(e.srInstaller.fib)
	if len(pops) != 0 {
		t.Fatalf("pops = %+v, want none for another router's prefix", pops)
	}
	if out := swaps[16009].OutLabels; len(out) != 1 || out[0] != 30009 {
		t.Fatalf("swap of 16009 = %+v, want it toward the peer's 30009", swaps[16009])
	}
}

// TestSRLabelMovedToAnotherFECIsNotWithdrawn proves a label that passes from one FEC to
// another in one run stays installed for its new owner. Method: label 16200 is a transit
// swap for the peer's prefix, then this router's own pop for another prefix.
func TestSRLabelMovedToAnotherFECIsNotWithdrawn(t *testing.T) {
	bus := &srCaptureBus{}
	inst := newTestInstaller(bus)
	theirs := netip.MustParsePrefix("10.9.9.9/32")
	mine := netip.MustParsePrefix("10.255.255.2/32")
	routes := []srRoute{{Prefix: theirs, Origin: ownSIDPeer, NextHops: []srNextHop{{Addr: netip.MustParseAddr("10.0.0.2"), Router: ownSIDPeer}}}}
	sids := map[netip.Prefix]srRemotePrefixSID{theirs: {Originator: ownSIDPeer, SID: sr.PrefixSID{Flags: sr.SIDFlags{NP: true}, Index: 200}}}
	caps := map[types.RouterID]sr.SRGB{ownSIDPeer: sr.NewSRGB([]sr.LabelRange{{Base: 30000, Size: 1000}})}
	algos := map[types.RouterID][]uint8{ownSIDPeer: {0}}
	srgb := sr.NewSRGB([]sr.LabelRange{{Base: 16000, Size: 1000}})
	inst.installRoutes(routes, sids, caps, algos, srgb)
	if _, swaps := ownSIDWanted(inst.fib); len(swaps) != 1 {
		t.Fatalf("precondition: swaps = %+v, want the transit swap", swaps)
	}

	inst.installRoutes(nil, nil, caps, algos, srgb, srOwnPrefixSID{Prefix: mine, Index: 200})

	requireOwnPop(t, bus.last(), 16200, mine)
	pops, swaps := ownSIDWanted(inst.fib)
	if len(pops) != 1 || len(swaps) != 0 {
		t.Fatalf("wanted pops %+v and swaps %+v, want the own pop alone", pops, swaps)
	}
}

// TestSROwnPrefixSIDReplayed proves a label writer that opens late gets the own pop, FEC
// included. Method: the production bus, a writer holding a replay token, one request.
func TestSROwnPrefixSIDReplayed(t *testing.T) {
	writer := &srLabelWriter{held: mplsfibevents.NewReplayToken()}
	bus := newSRLabelBus(t, writer)
	f := newSRFIB(bus, mplsSourceOSPFv3SR)
	t.Cleanup(f.subscribeReplay())
	fec := netip.MustParsePrefix("2001:db8:cafe::2/128")
	f.programOwnPop(fec, 16200)
	before := len(writer.batches)

	if _, err := mplsfibevents.ReplayRequest.Emit(bus, &replay.Request{ReplayID: writer.held}); err != nil {
		t.Fatalf("emit replay request: %v", err)
	}

	if len(writer.batches) != before+1 {
		t.Fatalf("the writer got %d batches, want one replay", len(writer.batches)-before)
	}
	answer := writer.batches[len(writer.batches)-1]
	if len(answer.Entries) != 1 {
		t.Fatalf("replayed %+v, want the own pop", answer.Entries)
	}
	requireOwnPop(t, answer.Entries[0], 16200, fec)
}

// TestSROwnPrefixSIDRetiresTransitLabelOfSamePrefix proves the transit label of a prefix
// leaves after this router binds its own SID, with another index, to that prefix. Method:
// one run where the peer's SID 5 is still usable beside the own SID 200, so both labels are
// installed, then one where the two SIDs conflict and no transit entry is wanted.
func TestSROwnPrefixSIDRetiresTransitLabelOfSamePrefix(t *testing.T) {
	inst := newTestInstaller(&srCaptureBus{})
	fec := netip.MustParsePrefix("10.255.255.2/32")
	routes := []srRoute{{Prefix: fec, Origin: ownSIDPeer, NextHops: []srNextHop{{Addr: netip.MustParseAddr("10.0.0.2"), Router: ownSIDPeer}}}}
	theirs := srRemotePrefixSID{Originator: ownSIDPeer, SID: sr.PrefixSID{Flags: sr.SIDFlags{NP: true}, Index: 5}}
	caps := map[types.RouterID]sr.SRGB{ownSIDPeer: sr.NewSRGB([]sr.LabelRange{{Base: 30000, Size: 1000}})}
	algos := map[types.RouterID][]uint8{ownSIDPeer: {0}}
	srgb := sr.NewSRGB([]sr.LabelRange{{Base: 16000, Size: 1000}})
	mine := srOwnPrefixSID{Prefix: fec, Index: 200}

	inst.installRoutes(routes, map[netip.Prefix]srRemotePrefixSID{fec: theirs}, caps, algos, srgb, mine)
	if pops, swaps := ownSIDWanted(inst.fib); len(pops) != 1 || len(swaps) != 1 {
		t.Fatalf("precondition: pops %+v and swaps %+v, want the own pop and the transit swap", pops, swaps)
	}

	theirs.Duplicate = true
	inst.installRoutes(routes, map[netip.Prefix]srRemotePrefixSID{fec: theirs}, caps, algos, srgb, mine)

	pops, swaps := ownSIDWanted(inst.fib)
	if len(swaps) != 0 {
		t.Fatalf("swaps %+v still wanted for a prefix with no usable remote SID", swaps)
	}
	requireOwnPop(t, pops[16200], 16200, fec)
}

// ownSIDReloadSections is a config delivery whose eth0 is 192.0.2.1/24 (the fixture of
// installOSPFAddressBackend), with segmentRouting as its segment-routing block.
func ownSIDReloadSections(segmentRouting string) []sdk.ConfigSection {
	return []sdk.ConfigSection{{Root: Namespace, Data: `{"ospf":{"router-id":"10.0.0.1","opaque":true,"extended-prefix":true,` + segmentRouting +
		`"areas":{"area":{"0":{"area-id":"0"}}},` +
		`"interfaces":{"interface":{"eth0":{"area":"0","network-type":"point-to-point"}}}}}`}}
}

// parseOwnSIDReload parses ownSIDReloadSections as the OSPF transaction does. SPF waits
// spfDelay milliseconds after a trigger, and a changed self LSA is originated at once.
func parseOwnSIDReload(t *testing.T, segmentRouting string, spfDelay uint32) ospfTransactionConfig {
	t.Helper()
	cfg, present, err := parseOSPFTransactionSections(ownSIDReloadSections(segmentRouting))
	if err != nil || !present {
		t.Fatalf("parse: present=%v err=%v", present, err)
	}
	cfg.cfg.Timers.SPFDelayMS = spfDelay
	cfg.cfg.Timers.SPFHoldMS = spfDelay
	cfg.cfg.Timers.SPFMaxHoldMS = spfDelay
	cfg.cfg.Timers.MinLSIntervalMS = 1
	return cfg
}

// TestSRConfigReloadReachesOwnPop proves a reload that changes nothing but Segment Routing
// installs the pop, and the next one removes it. Method: installSegmentRouting then
// reconcile on a running engine, with no LSA received in between, so only the reload can
// cause the SPF run whose hook installs the entry. That runOSPFEngine makes the first call
// is proven by TestOSPFConfigRollbackRestoresRuntime.
func TestSRConfigReloadReachesOwnPop(t *testing.T) {
	srTestReset(t)
	resetOpaqueConsumers()
	t.Cleanup(resetOpaqueConsumers)
	installOSPFAddressBackend(t)
	parse := func(segmentRouting string) ospfTransactionConfig {
		t.Helper()
		return parseOwnSIDReload(t, segmentRouting, 1)
	}
	without := parse("")
	with := parse(`"segment-routing":{"enabled":true,"srgb":{"lower-bound":16000,"upper-bound":16999},` +
		`"prefix-sid":{"192.0.2.0/24":{"index":200,"no-php":true}}},`)

	e := newEngine(transport.New(&fakeBackend{}))
	installSegmentRouting(&ospfTransactionConfig{}, &without)
	e.setConfig(without.cfg)
	if err := e.openInterfaces(); err != nil {
		t.Fatalf("openInterfaces: %v", err)
	}
	defer e.shutdown()

	installSegmentRouting(&without, &with)
	e.reconcile(with.cfg)
	waitFor(t, func() bool {
		pops, _ := ownSIDWanted(e.srInstaller.fib)
		_, wanted := pops[16200]
		return wanted
	})
	pops, _ := ownSIDWanted(e.srInstaller.fib)
	requireOwnPop(t, pops[16200], 16200, netip.MustParsePrefix("192.0.2.0/24"))

	installSegmentRouting(&with, &without)
	e.reconcile(without.cfg)
	waitFor(t, func() bool {
		pops, _ := ownSIDWanted(e.srInstaller.fib)
		return len(pops) == 0
	})
}

// requireSRGBBase fails unless router's Segment Routing config has one SRGB, at base.
func requireSRGBBase(t *testing.T, when string, router types.RouterID, base uint32) {
	t.Helper()
	cfg, ok := srWire.get(router)
	if !ok || len(cfg.SRGB) != 1 || cfg.SRGB[0].Base != base {
		t.Fatalf("%s: SR config of %s = %+v (present %v), want SRGB base %d", when, router, cfg, ok, base)
	}
}

// TestSRConfigTransactionReplacesStore proves the Segment Routing config travels with the
// OSPF transaction: an apply replaces it, a rollback restores it, and a new Router ID
// leaves nothing under the old one. Method: real deliveries through sdk.ConfigTx into an
// installer that calls installSegmentRouting alone, reading srWire after each. That the
// plugin's own installer calls it is proven by TestOSPFConfigRollbackRestoresRuntime.
func TestSRConfigTransactionReplacesStore(t *testing.T) {
	srTestReset(t)
	var active ospfTransactionConfig
	tx := sdk.NewConfigTx(ospfTransactionConfig{}, parseOSPFTransactionSections, func(next ospfTransactionConfig) error {
		previous := active
		active = next
		installSegmentRouting(&previous, &next)
		return nil
	})
	delivery := func(router, base string) []sdk.ConfigSection {
		return []sdk.ConfigSection{{Root: Namespace, Data: `{"ospf":{"router-id":"` + router +
			`","segment-routing":{"enabled":true,"srgb":{"lower-bound":` + base + `,"upper-bound":29999}}}}`}}
	}
	requireBase := func(when string, router types.RouterID, base uint32) {
		t.Helper()
		requireSRGBBase(t, when, router, base)
	}
	if err := tx.Configure(delivery("10.0.0.1", "16000")); err != nil {
		t.Fatal(err)
	}
	requireBase("startup", ownSIDSelf, 16000)

	if err := tx.Verify(delivery("10.0.0.2", "20000")); err != nil {
		t.Fatal(err)
	}
	requireBase("verify changes nothing", ownSIDSelf, 16000)
	if err := tx.Apply(); err != nil {
		t.Fatal(err)
	}
	requireBase("apply", ownSIDPeer, 20000)
	if cfg, ok := srWire.get(ownSIDSelf); ok {
		t.Fatalf("the old Router ID still answers %+v after the apply", cfg)
	}

	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	requireBase("rollback", ownSIDSelf, 16000)
	if cfg, ok := srWire.get(ownSIDPeer); ok {
		t.Fatalf("the refused Router ID still answers %+v after the rollback", cfg)
	}
}
