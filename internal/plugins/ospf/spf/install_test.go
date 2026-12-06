package spf

import (
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

func lookupPaths(t *testing.T, loc *locrib.RIB, pfx netip.Prefix) []locrib.Path {
	t.Helper()
	g, ok := loc.Lookup(family.IPv4Unicast, pfx)
	if !ok {
		return nil
	}
	return g.Paths
}

func TestOSPFInstallPath(t *testing.T) {
	loc := locrib.NewRIB()
	in := NewInstaller(loc)
	pfx := netip.MustParsePrefix("10.20.0.0/24")

	in.Apply([]RouteEntry{{
		AreaID: testArea(), Prefix: pfx, Metric: 42, Type: RouteIntraArea,
		Origin:   testRID(t, "2.2.2.2"),
		NextHops: []NextHop{{Addr: netip.MustParseAddr("10.0.0.2")}, {Addr: netip.MustParseAddr("10.0.0.3")}},
	}})
	paths := lookupPaths(t, loc, pfx)
	if len(paths) != 2 {
		t.Fatalf("inserted %d paths, want 2", len(paths))
	}
	for i, p := range paths {
		if p.Source != ProtocolID() || p.AdminDistance != 110 || p.Metric != 42 {
			t.Fatalf("path[%d] = %+v", i, p)
		}
	}

	in.Apply([]RouteEntry{{
		AreaID: testArea(), Prefix: pfx, Metric: 42, Type: RouteIntraArea,
		Origin: testRID(t, "2.2.2.2"), NextHops: []NextHop{{Addr: netip.MustParseAddr("10.0.0.2")}},
	}})
	if paths = lookupPaths(t, loc, pfx); len(paths) != 1 || paths[0].NextHop != netip.MustParseAddr("10.0.0.2") {
		t.Fatalf("after shrink paths = %+v, want only 10.0.0.2", paths)
	}

	in.Apply(nil)
	if paths = lookupPaths(t, loc, pfx); len(paths) != 0 {
		t.Fatalf("after withdraw paths = %+v, want none", paths)
	}
}

// TestInstallerFamilyPerAF pins the RFC 5838 per-AF install family: an installer built
// with NewInstallerFamily(fam) inserts into fam's Loc-RIB, one AF per RFC 5838 §2.1.
func TestInstallerFamilyPerAF(t *testing.T) {
	cases := []struct {
		fam family.Family
		pfx netip.Prefix
		nh  netip.Addr
	}{
		{family.IPv6Unicast, netip.MustParsePrefix("2001:db8::/64"), netip.MustParseAddr("fe80::2")},
		{family.IPv4Unicast, netip.MustParsePrefix("10.20.0.0/24"), netip.MustParseAddr("fe80::2")},
		{family.IPv6Multicast, netip.MustParsePrefix("2001:db8:1::/64"), netip.MustParseAddr("fe80::2")},
		{family.IPv4Multicast, netip.MustParsePrefix("10.30.0.0/24"), netip.MustParseAddr("fe80::2")},
	}
	for _, c := range cases {
		loc := locrib.NewRIB()
		in := NewInstallerFamily(loc, c.fam)
		in.Apply([]RouteEntry{{
			AreaID: testArea(), Prefix: c.pfx, Metric: 10, Type: RouteIntraArea,
			Origin: testRID(t, "2.2.2.2"), NextHops: []NextHop{{Addr: c.nh}},
		}})
		g, ok := loc.Lookup(c.fam, c.pfx)
		if !ok || len(g.Paths) != 1 || g.Paths[0].Source != ProtocolID() {
			t.Fatalf("%s: route %s not installed into %s (got %+v, ok=%v)", c.fam, c.pfx, c.fam, g, ok)
		}
	}
}

// TestV6UnicastInstallsIPv6Family pins the IPv6-base fix (RFC 5838): the IPv6-unicast
// instance installs into family.IPv6Unicast, NOT the old family.IPv4Unicast hardcode.
func TestV6UnicastInstallsIPv6Family(t *testing.T) {
	loc := locrib.NewRIB()
	in := NewInstallerFamily(loc, family.IPv6Unicast)
	pfx := netip.MustParsePrefix("2001:db8:abcd::/48")
	in.Apply([]RouteEntry{{
		AreaID: testArea(), Prefix: pfx, Metric: 10, Type: RouteIntraArea,
		Origin: testRID(t, "2.2.2.2"), NextHops: []NextHop{{Addr: netip.MustParseAddr("fe80::2")}},
	}})
	if g, ok := loc.Lookup(family.IPv6Unicast, pfx); !ok || len(g.Paths) != 1 {
		t.Fatalf("route not in IPv6Unicast: got %+v ok=%v", g, ok)
	}
	if g, ok := loc.Lookup(family.IPv4Unicast, pfx); ok && len(g.Paths) > 0 {
		t.Fatalf("route wrongly present in IPv4Unicast: %+v", g)
	}
}

func TestOSPFSPFRoute(t *testing.T) {
	area := testArea()
	loc := locrib.NewRIB()
	db := baseP2PSource(t, area)
	c := NewComputer(Config{Source: db, Root: testRID(t, "1.1.1.1"), Areas: []types.AreaID{area}, Installer: NewInstaller(loc)})
	delta := c.Run()
	pfx := netip.MustParsePrefix("192.0.2.0/24")
	if len(delta.Added) != 1 || delta.Added[0].Prefix != pfx {
		t.Fatalf("delta = %+v, want added %s", delta, pfx)
	}
	paths := lookupPaths(t, loc, pfx)
	if len(paths) != 1 || paths[0].Source != ProtocolID() || paths[0].NextHop != netip.MustParseAddr("10.0.0.2") {
		t.Fatalf("Loc-RIB paths = %+v", paths)
	}
	snap := c.Snapshot()
	if len(snap) != 1 || snap[0].Prefix != pfx.String() || snap[0].Type != RouteIntraArea.String() {
		t.Fatalf("snapshot = %+v", snap)
	}
	c.Stop()
	if paths := lookupPaths(t, loc, pfx); len(paths) != 0 {
		t.Fatalf("after Stop paths = %+v, want none", paths)
	}
}

func TestOSPFInterAreaInstallsViaLocRIB(t *testing.T) {
	area := types.BackboneArea
	loc := locrib.NewRIB()
	root := testRID(t, "1.1.1.1")
	abr := testRID(t, "2.2.2.2")
	db := testSource(t, area,
		routerLSA(t, "1.1.1.1", p2pLink(t, "2.2.2.2", "10.0.0.1", 10)),
		packet.LSA{
			Header: packet.LSAHeader{
				Options:           types.OptionE,
				Type:              types.LSTypeRouter,
				LinkStateID:       types.LinkStateID(abr),
				AdvertisingRouter: abr,
				Sequence:          types.InitialSequenceNumber,
			},
			Router: &packet.RouterLSA{
				Flags: packet.RouterFlagB,
				Links: []packet.RouterLink{p2pLink(t, "1.1.1.1", "10.0.0.2", 10)},
			},
		},
		summaryNetworkLSA(t, "10.70.0.0", "2.2.2.2", 5),
	)
	c := NewComputer(Config{Source: db, Root: root, Areas: []types.AreaID{area}, Installer: NewInstaller(loc)})

	delta := c.Run()
	pfx := netip.MustParsePrefix("10.70.0.0/24")
	if len(delta.Added) != 1 || delta.Added[0].Prefix != pfx || delta.Added[0].Type != RouteInterArea {
		t.Fatalf("delta = %+v, want one inter-area add for %s", delta, pfx)
	}
	paths := lookupPaths(t, loc, pfx)
	if len(paths) != 1 || paths[0].Source != ProtocolID() || paths[0].NextHop != netip.MustParseAddr("10.0.0.2") || paths[0].Metric != 15 {
		t.Fatalf("Loc-RIB paths = %+v", paths)
	}
	snap := c.Snapshot()
	if len(snap) != 1 || snap[0].Prefix != pfx.String() || snap[0].Type != RouteInterArea.String() {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func TestOSPFSPFThrottle(t *testing.T) {
	area := testArea()
	c := NewComputer(Config{Root: testRID(t, "1.1.1.1"), Areas: []types.AreaID{area}, SPFDelay: time.Millisecond, SPFHold: 2 * time.Millisecond, SPFMaxHold: 8 * time.Millisecond})
	now := time.Unix(0, 0)
	c.now = func() time.Time { return now }
	var delays []time.Duration
	var timers []*manualTimer
	c.afterFunc = func(d time.Duration, f func()) timerHandle {
		delays = append(delays, d)
		mt := &manualTimer{fn: f}
		timers = append(timers, mt)
		return mt
	}

	c.TriggerArea(area)
	now = now.Add(500 * time.Microsecond)
	c.TriggerArea(area)
	now = now.Add(500 * time.Microsecond)
	c.TriggerArea(area)
	if len(delays) != 1 || delays[0] != time.Millisecond {
		t.Fatalf("armed delays = %v, want one initial delay", delays)
	}
	if c.currentDelay != 4*time.Millisecond {
		t.Fatalf("currentDelay = %s, want 4ms after burst backoff", c.currentDelay)
	}
	timers[0].fire()
	now = now.Add(20 * time.Millisecond)
	c.TriggerArea(area)
	if len(delays) != 2 || delays[1] != time.Millisecond {
		t.Fatalf("after quiet delays = %v, want reset initial delay", delays)
	}
}

type manualTimer struct {
	fn      func()
	stopped bool
}

func TestOSPFRedistArbitrationFunctional(t *testing.T) {
	loc := locrib.NewRIB()
	in := NewInstaller(loc)
	pfx := netip.MustParsePrefix("10.40.0.0/24")
	staticID := redistevents.RegisterProtocol("static")
	staticPath := locrib.Path{Source: staticID, Instance: 0, NextHop: netip.MustParseAddr("10.0.0.1"), DistanceOverride: 1, HasDistanceOverride: true, Metric: 1}
	loc.InsertForward(family.IPv4Unicast, pfx, staticPath, nil)
	in.Apply([]RouteEntry{{
		AreaID: testArea(), Prefix: pfx, Metric: 10, Type: RouteIntraArea,
		Origin: testRID(t, "2.2.2.2"), NextHops: []NextHop{{Addr: netip.MustParseAddr("10.0.0.2")}},
	}})
	best, ok := loc.Best(family.IPv4Unicast, pfx)
	if !ok || best.Source != staticID {
		t.Fatalf("best with static distance 1 = %+v, want static", best)
	}
	staticPath.DistanceOverride = 200
	loc.InsertForward(family.IPv4Unicast, pfx, staticPath, nil)
	best, ok = loc.Best(family.IPv4Unicast, pfx)
	if !ok || best.Source != ProtocolID() {
		t.Fatalf("best with static distance 200 = %+v, want OSPF", best)
	}
}
func (t *manualTimer) Stop() bool {
	if t.stopped {
		return false
	}
	t.stopped = true
	return true
}

func (t *manualTimer) fire() {
	if t.stopped || t.fn == nil {
		return
	}
	t.stopped = true
	t.fn()
}

// TestOSPFSRLabelsAttachedToLocRIBPath validates spec-fib-kernel-label-ownership
// AC-6 at the SPF/Installer seam: OSPF declares LDP-decoration eligibility,
// DiffRoutes detects label-only changes (Keep, Explicit NULL, PHP), Installer
// copies per-next-hop Labels onto locrib.Path (in-process and forked RouteSink)
// while preserving GR suppression, and Computer.SetPrimaryLabeler populates
// RouteEntry.Labels right before Installer.Apply.
func TestOSPFSRLabelsAttachedToLocRIBPath(t *testing.T) {
	// Declared LDP-decoration eligibility in init().
	decoratable, known := redistevents.LDPDecoratable(ProtocolID())
	if !known || !decoratable {
		t.Fatalf("LDPDecoratable(ospf) = (%v, %v), want (true, true)", decoratable, known)
	}

	pfx := netip.MustParsePrefix("10.50.0.0/24")
	nh1 := netip.MustParseAddr("10.0.0.2")
	nh2 := netip.MustParseAddr("10.0.0.3")
	base := RouteEntry{
		AreaID:   testArea(),
		Prefix:   pfx,
		Metric:   20,
		Type:     RouteIntraArea,
		Origin:   testRID(t, "2.2.2.2"),
		NextHops: []NextHop{{Addr: nh1}, {Addr: nh2}},
	}

	// DiffRoutes detects label-only transitions (plain -> Keep -> relabel -> Explicit NULL -> PHP).
	withKeep := base
	withKeep.Labels = [][]uint32{{16009}, nil}
	if d := DiffRoutes(IndexByPrefix([]RouteEntry{base}), IndexByPrefix([]RouteEntry{withKeep})); len(d.Changed) != 1 {
		t.Fatalf("plain -> Keep diff Changed = %d, want 1", len(d.Changed))
	}
	withRelabel := base
	withRelabel.Labels = [][]uint32{{17009}, nil}
	if d := DiffRoutes(IndexByPrefix([]RouteEntry{withKeep}), IndexByPrefix([]RouteEntry{withRelabel})); len(d.Changed) != 1 {
		t.Fatalf("Keep -> relabel diff Changed = %d, want 1", len(d.Changed))
	}
	withExpNull := base
	withExpNull.Labels = [][]uint32{{0}, nil}
	if d := DiffRoutes(IndexByPrefix([]RouteEntry{withRelabel}), IndexByPrefix([]RouteEntry{withExpNull})); len(d.Changed) != 1 {
		t.Fatalf("relabel -> Explicit NULL diff Changed = %d, want 1", len(d.Changed))
	}
	// RFC 3032 Section 2.1: PHP leaves label stack nil (no Implicit NULL label 3).
	withPHP := base
	withPHP.Labels = [][]uint32{nil, nil}
	if d := DiffRoutes(IndexByPrefix([]RouteEntry{withExpNull}), IndexByPrefix([]RouteEntry{withPHP})); len(d.Changed) != 1 {
		t.Fatalf("Explicit NULL -> PHP diff Changed = %d, want 1", len(d.Changed))
	}
	if d := DiffRoutes(IndexByPrefix([]RouteEntry{base}), IndexByPrefix([]RouteEntry{withPHP})); !d.Empty() {
		t.Fatalf("nil Labels vs all-nil Labels must be equal, got %+v", d)
	}

	// In-process Installer copies per-next-hop Labels onto locrib.Path and honors GR suppression.
	loc := locrib.NewRIB()
	in := NewInstaller(loc)
	suppressed := false
	in.setSuppress(func() bool { return suppressed })

	in.Apply([]RouteEntry{withKeep})
	paths := lookupPaths(t, loc, pfx)
	if len(paths) != 2 {
		t.Fatalf("ECMP paths = %d, want 2", len(paths))
	}
	gotByNH := map[netip.Addr][]uint32{}
	for _, p := range paths {
		gotByNH[p.NextHop] = p.Labels
	}
	if !slices.Equal(gotByNH[nh1], []uint32{16009}) {
		t.Fatalf("nh1 Labels = %v, want [16009]", gotByNH[nh1])
	}
	if len(gotByNH[nh2]) != 0 {
		t.Fatalf("nh2 Labels = %v, want nil (PHP / unlabeled)", gotByNH[nh2])
	}

	// While GR install suppression is active, a label update must not churn Loc-RIB.
	suppressed = true
	in.Apply([]RouteEntry{withExpNull})
	paths = lookupPaths(t, loc, pfx)
	if len(paths) != 2 || !slices.Equal(paths[0].Labels, []uint32{16009}) {
		t.Fatalf("suppressed Apply must keep [16009], got %+v", paths)
	}

	// Once unsuppressed, Explicit NULL (label 0) replaces [16009], then PHP clears Labels to nil.
	suppressed = false
	in.Apply([]RouteEntry{withExpNull})
	gotByNH = map[netip.Addr][]uint32{}
	for _, p := range lookupPaths(t, loc, pfx) {
		gotByNH[p.NextHop] = p.Labels
	}
	if !slices.Equal(gotByNH[nh1], []uint32{0}) {
		t.Fatalf("Explicit NULL nh1 Labels = %v, want [0]", gotByNH[nh1])
	}
	in.Apply([]RouteEntry{withPHP})
	for _, p := range lookupPaths(t, loc, pfx) {
		if len(p.Labels) != 0 {
			t.Fatalf("PHP path %s Labels = %v, want nil", p.NextHop, p.Labels)
		}
	}

	// Forked Installer (RouteSink) ships Labels across InsertForward.
	spy := &spySink{}
	forked := NewInstaller(nil)
	forked.SetRemoteSink(spy)
	forked.Apply([]RouteEntry{withKeep})
	if len(spy.inserts) != 2 {
		t.Fatalf("forked inserts = %d, want 2", len(spy.inserts))
	}
	if !slices.Equal(spy.inserts[0].Labels, []uint32{16009}) || len(spy.inserts[1].Labels) != 0 {
		t.Fatalf("forked labels = %v / %v, want [16009] / nil", spy.inserts[0].Labels, spy.inserts[1].Labels)
	}

	// Computer.SetPrimaryLabeler populates RouteEntry.Labels before Installer.Apply
	// and triggers a Changed delta when only the label changes on a subsequent Run.
	area := testArea()
	compLoc := locrib.NewRIB()
	db := baseP2PSource(t, area)
	c := NewComputer(Config{
		Source:    db,
		Root:      testRID(t, "1.1.1.1"),
		Areas:     []types.AreaID{area},
		Installer: NewInstaller(compLoc),
	})
	currentLabel := []uint32{16009}
	c.SetPrimaryLabeler(func(routes []RouteEntry) {
		for i := range routes {
			if len(currentLabel) == 0 {
				routes[i].Labels = nil
				continue
			}
			routes[i].Labels = [][]uint32{slices.Clone(currentLabel)}
		}
	})
	stubPfx := netip.MustParsePrefix("192.0.2.0/24")
	delta := c.Run()
	if len(delta.Added) != 1 || !slices.Equal(delta.Added[0].Labels[0], []uint32{16009}) {
		t.Fatalf("first Run delta = %+v, want Added with label [16009]", delta)
	}
	if got := lookupPaths(t, compLoc, stubPfx); len(got) != 1 || !slices.Equal(got[0].Labels, []uint32{16009}) {
		t.Fatalf("Loc-RIB after first Run = %+v, want [16009]", got)
	}
	currentLabel = []uint32{17009}
	delta = c.Run()
	if len(delta.Changed) != 1 {
		t.Fatalf("label-only Run delta Changed = %d, want 1", len(delta.Changed))
	}
	if got := lookupPaths(t, compLoc, stubPfx); len(got) != 1 || !slices.Equal(got[0].Labels, []uint32{17009}) {
		t.Fatalf("Loc-RIB after relabel Run = %+v, want [17009]", got)
	}
	currentLabel = nil
	delta = c.Run()
	if len(delta.Changed) != 1 {
		t.Fatalf("relabel->PHP Run delta Changed = %d, want 1", len(delta.Changed))
	}
	if got := lookupPaths(t, compLoc, stubPfx); len(got) != 1 || len(got[0].Labels) != 0 {
		t.Fatalf("Loc-RIB after PHP Run = %+v, want nil Labels", got)
	}
}
