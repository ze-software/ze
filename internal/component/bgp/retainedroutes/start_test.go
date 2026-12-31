// Design: docs/architecture/hub-architecture.md -- BGP's work before the first plugin phase
// Related: start.go -- newStart, judge
// Related: wait.go -- the end of the wait
// Related: rfc4724_start_test.go -- the RFC-tagged test over the same scene

package retainedroutes

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/doctorcode"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/test/sim"
)

var otherSource = redistevents.RegisterProtocol("ospf")

// testBus delivers each event to its subscribers in the caller.
type testBus struct{ handlers map[string][]*func(any) }

func (b *testBus) Emit(namespace, event string, payload any) (int, error) {
	for _, handler := range slices.Clone(b.handlers[namespace+":"+event]) {
		(*handler)(payload)
	}
	return 0, nil
}

func (b *testBus) Subscribe(namespace, event string, handler func(any)) func() {
	if b.handlers == nil {
		b.handlers = make(map[string][]*func(any))
	}
	key := namespace + ":" + event
	b.handlers[key] = append(b.handlers[key], &handler)
	return func() {
		b.handlers[key] = slices.DeleteFunc(b.handlers[key], func(have *func(any)) bool { return have == &handler })
	}
}

func (b *testBus) subscribers() int {
	total := 0
	for _, handlers := range b.handlers {
		total += len(handlers)
	}
	return total
}

// scene is one start of BGP after a planned restart that recorded routes.
type scene struct {
	tree     map[string]any
	routes   []Route
	windows  map[uint32]uint32 // nil: no restart was planned
	lost     []netip.Prefix    // what the plane no longer holds
	planeErr error
	boot     string // the boot that wrote the record, testBoot when empty
	unset    time.Duration

	clock  *sim.FakeClock
	tables *locrib.TableSet
	bus    *testBus
	asked  []registry.ForwardingRoute
}

// tree answers a configuration whose default instance and VRF blue write the
// given max-delay, "" for none. VRF green has no bgp block.
func tree(defaultDelay, blueDelay string) map[string]any {
	block := func(delay string) map[string]any {
		if delay == "" {
			return map[string]any{"router-id": "192.0.2.1"}
		}
		return map[string]any{"update-delay": map[string]any{"max-delay": delay}}
	}
	return map[string]any{
		"plane": map[string]any{},
		"bgp":   block(defaultDelay),
		"network": map[string]any{"instance": map[string]any{
			"blue":  map[string]any{"table": "1001", "bgp": block(blueDelay)},
			"green": map[string]any{"table": "1002"},
		}},
	}
}

func (c *scene) start(t *testing.T) *Start {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Cleanup(ReplaceBootIdentityForTest(func() (string, error) { return testBoot, nil }))
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })
	require.NoError(t, registry.Register(registry.Registration{
		Name: "test-plane", Description: "a forwarding plane that keeps its routes",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		ConfigRoots: []string{"plane"}, ProgramsFIB: true,
		ForwardingStateFamilies: []family.Family{family.IPv4Unicast, family.IPv6Unicast},
		PreservesForwardingState: func(tree map[string]any) bool {
			_, written := tree["plane"]
			return written
		},
		HoldsForwardingState: func(routes []registry.ForwardingRoute) ([]bool, error) {
			c.asked = append(c.asked, routes...)
			held := make([]bool, len(routes))
			for i := range routes {
				held[i] = !slices.Contains(c.lost, routes[i].Prefix)
			}
			return held, c.planeErr
		},
	}))

	c.clock = sim.NewFakeClock(time.Unix(1_800_000_000, 0))
	c.tables = locrib.NewTableSet()
	c.bus = &testBus{}
	store := storage.CreateMemory()
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	if c.windows != nil {
		boot := c.boot
		if boot == "" {
			boot = testBoot
		}
		raw, err := encodeRecord(boot, c.routes)
		require.NoError(t, err)
		owner, err := storage.RestartMarkerFor(store)
		require.NoError(t, err)
		require.NoError(t, owner.ReserveRestartMarker())
		failure, err := owner.PrepareRestartMarkerTables(c.clock.Now(), c.windows, raw, "")
		require.NoError(t, errors.Join(err, failure))
	}
	start := newStart(registry.BeforeStartInput{Config: c.tree, Store: store, EventBus: c.bus},
		environment{clock: c.clock, tables: c.tables, defaultMaxDelay: c.unset})
	t.Cleanup(start.stop)
	return start
}

func route(instance string, table uint32, prefix string, path locrib.Path) Route { //nolint:gocritic // hugeParam: a test builds each route once
	path.IsBGP = true
	fam := family.IPv4Unicast
	parsed := netip.MustParsePrefix(prefix)
	if parsed.Addr().Is6() {
		fam = family.IPv6Unicast
	}
	return Route{Instance: instance, Table: table, Family: fam, Prefix: parsed, Path: path}
}

func via(address string) locrib.Path {
	return locrib.Path{NextHop: netip.MustParseAddr(address), IsEBGP: true}
}

// stale answers the prefixes of table whose BGP path is a stale candidate.
func (c *scene) stale(table uint32) []string {
	found := []string{}
	rib, known := c.tables.Lookup(table)
	if !known {
		return found
	}
	for _, fam := range recordFamilies {
		rib.Iterate(fam, func(prefix netip.Prefix, group locrib.PathGroup) bool {
			for i := range group.Paths {
				if group.Paths[i].Source == Source && group.Paths[i].Stale {
					found = append(found, prefix.String())
				}
			}
			return true
		})
	}
	slices.Sort(found)
	return found
}

func missing(start *Start) []string {
	found := []string{}
	for _, prefix := range start.Missing() {
		found = append(found, prefix.Instance+" "+prefix.Prefix.String())
	}
	slices.Sort(found)
	return found
}

func reports() int {
	count := 0
	errs := report.Errors(0)
	for i := range errs {
		if errs[i].Code == doctorcode.GRMarker {
			count++
		}
	}
	return count
}

func note(instance string) time.Duration {
	return ribevents.ActiveSelectionDeferralInInstance(instance)
}

var (
	windowBoth  = map[uint32]uint32{254: 120, 1001: 120}
	alwaysThere = func(string) bool { return true }
)

// VALIDATES: AC-4, AC-24 (a): the end of one family of one instance removes the
// stale candidates of that family there, the end of an instance removes the rest
// of its own, and the end of the last one stops the timer. A longest bound of
// zero, the timer and the stop each remove what is left.
// PREVENTS: a stale candidate that holds an IGP route back for ever, and one
// that goes while its own instance still selects.
func TestRetainedStaleSweepOnEventsAndTimer(t *testing.T) {
	build := func(t *testing.T) (*scene, *Start) {
		t.Helper()
		labeled := via("192.0.2.1")
		labeled.Instance = ribevents.LocRIBInstanceLabeled
		scene := &scene{tree: tree("60", "30"), windows: windowBoth, routes: []Route{
			route("", 254, "198.51.100.0/24", via("192.0.2.1")),
			route("", 254, "198.51.101.0/24", labeled),
			route("", 254, "2001:db8:1::/48", via("2001:db8::1")),
			route("blue", 1001, "198.51.100.0/24", via("192.0.2.1")),
		}}
		start := scene.start(t)
		start.JudgeNamedInstances(alwaysThere)
		require.Len(t, scene.stale(254), 3)
		require.Len(t, scene.stale(1001), 1)
		return scene, start
	}
	emitFamily := func(t *testing.T, scene *scene, instance string, fam family.Family) {
		t.Helper()
		_, err := ribevents.FamilySelectionComplete.Emit(scene.bus, &ribevents.FamilySelectionCompleteEvent{NetworkInstance: instance, Family: fam})
		require.NoError(t, err)
	}
	emitInstance := func(t *testing.T, scene *scene, instance string) {
		t.Helper()
		_, err := ribevents.SelectionComplete.Emit(scene.bus, &ribevents.SelectionCompleteEvent{NetworkInstance: instance})
		require.NoError(t, err)
	}

	t.Run("the start says what is still kept", func(t *testing.T) {
		scene, start := build(t)
		require.Equal(t, StaleKept, start.StaleState("", family.IPv4Unicast))
		require.Equal(t, StaleKept, start.StaleState("blue", family.IPv4Unicast))
		emitFamily(t, scene, "", family.IPv4Unicast)
		assert.Equal(t, StaleSelectionOver, start.StaleState("", family.IPv4Unicast), "the family is released")
		assert.Equal(t, StaleKept, start.StaleState("", family.IPv6Unicast))
		assert.Equal(t, StaleKept, start.StaleState("blue", family.IPv4Unicast))
		emitInstance(t, scene, "")
		assert.Equal(t, StaleSelectionOver, start.StaleState("", family.IPv6Unicast))
		assert.True(t, start.Selecting(), "blue still selects")
		scene.clock.Add(90 * time.Second)
		assert.Equal(t, StaleSelectionOver, start.StaleState("blue", family.IPv4Unicast))
		assert.False(t, start.Selecting())
	})
	t.Run("the start says where it waits for nothing", func(t *testing.T) {
		one := (&scene{tree: tree("0", "30"), windows: windowBoth}).start(t)
		assert.Equal(t, StaleNeverWaited, one.StaleState("", family.IPv4Unicast))
		assert.Equal(t, StaleKept, one.StaleState("blue", family.IPv4Unicast))
		assert.Equal(t, StaleNeverWaited, one.StaleState("green", family.IPv4Unicast), "no bgp block of its own")
		none := (&scene{tree: tree("0", "0"), windows: windowBoth}).start(t)
		assert.Equal(t, StaleNeverWaited, none.StaleState("blue", family.IPv4Unicast))
	})
	t.Run("events", func(t *testing.T) {
		scene, _ := build(t)
		emitFamily(t, scene, "", family.IPv4Unicast)
		assert.Equal(t, []string{"198.51.101.0/24", "2001:db8:1::/48"}, scene.stale(254), "labeled unicast is another family")
		assert.Len(t, scene.stale(1001), 1)
		emitFamily(t, scene, "", family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel})
		assert.Equal(t, []string{"2001:db8:1::/48"}, scene.stale(254))
		emitInstance(t, scene, "")
		assert.Empty(t, scene.stale(254))
		assert.Len(t, scene.stale(1001), 1, "blue still selects")
		assert.Zero(t, note(""))
		assert.NotZero(t, note("blue"))
		emitInstance(t, scene, "blue")
		assert.Empty(t, scene.stale(1001))
		emitInstance(t, scene, "green")
		assert.Zero(t, scene.bus.subscribers())
		_, armed := scene.clock.NextTimer()
		assert.False(t, armed)
	})
	t.Run("timer", func(t *testing.T) {
		scene, _ := build(t)
		scene.clock.Add(89 * time.Second)
		assert.Len(t, scene.stale(254), 3)
		scene.clock.Add(time.Second)
		assert.Empty(t, scene.stale(254))
		assert.Empty(t, scene.stale(1001))
		assert.Zero(t, note("blue"))
	})
	t.Run("the reactor starts the timer again", func(t *testing.T) {
		scene, start := build(t)
		scene.clock.Add(80 * time.Second)
		start.BoundsDecided(60 * time.Second)
		start.BoundsDecided(0) // a later start of peers decides nothing
		scene.clock.Add(89 * time.Second)
		assert.Len(t, scene.stale(254), 3)
		scene.clock.Add(time.Second)
		assert.Empty(t, scene.stale(254))
	})
	t.Run("every bound is zero", func(t *testing.T) {
		scene, start := build(t)
		start.BoundsDecided(0)
		assert.Empty(t, scene.stale(254))
		assert.Empty(t, scene.stale(1001))
		assert.Zero(t, note(""))
		assert.Zero(t, scene.bus.subscribers())
	})
	t.Run("stop", func(t *testing.T) {
		scene, start := build(t)
		start.stop()
		assert.Empty(t, scene.stale(254))
		assert.Zero(t, note("green"))
		assert.Zero(t, scene.bus.subscribers())
	})
	t.Run("a route BGP learned again stays", func(t *testing.T) {
		scene, _ := build(t)
		fresh := via("192.0.2.1")
		fresh.Source = Source
		fresh.IsBGP = true
		scene.tables.Main().Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), fresh)
		emitInstance(t, scene, "")
		best, found := scene.tables.Main().Best(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"))
		require.True(t, found)
		assert.False(t, best.Stale)
	})
	t.Run("the wait ended before BGP is configured", func(t *testing.T) {
		scene := &scene{tree: tree("60", "30"), windows: windowBoth, routes: []Route{route("blue", 1001, "198.51.100.0/24", via("192.0.2.1"))}}
		start := scene.start(t)
		scene.clock.Add(90 * time.Second)
		start.JudgeNamedInstances(alwaysThere)
		assert.Empty(t, scene.stale(1001), "nothing would end the wait of a route put back now")
		assert.Empty(t, missing(start))
	})
}

// VALIDATES: AC-4, AC-10: when the hook returns, fib-kernel reads for every
// network instance the longest max-delay plus 30 seconds, whether or not a route
// was put back. An unwritten max-delay takes the default at a restarting start
// and defers nothing at a cold one.
// PREVENTS: fib-kernel sweeping the kernel route of a retained prefix, because
// it starts before bgp-rib can say that it defers.
func TestStartHookNotesDeferralForKernelSweep(t *testing.T) {
	for _, tc := range []struct {
		name    string
		tree    map[string]any
		windows map[uint32]uint32
		want    time.Duration
	}{
		{name: "the longest of two", tree: tree("30", "45"), want: 75 * time.Second},
		{name: "written, restarting", tree: tree("30", "0"), windows: windowBoth, want: 60 * time.Second},
		{name: "not written, restarting", tree: tree("", ""), windows: windowBoth, want: 150 * time.Second},
		{name: "not written in blue only, restarting", tree: tree("0", ""), windows: windowBoth, want: 150 * time.Second},
		{name: "not written, cold", tree: tree("", "")},
		{name: "zero in every instance, restarting", tree: tree("0", "0"), windows: windowBoth},
		{name: "a value the schema refuses", tree: tree("3601", "0"), windows: windowBoth},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scene := &scene{tree: tc.tree, windows: tc.windows, unset: 120 * time.Second}
			start := scene.start(t)
			for _, instance := range []string{"", "blue", "green"} {
				assert.Equal(t, tc.want, note(instance), "instance %q", instance)
			}
			start.stop()
			for _, instance := range []string{"", "blue", "green"} {
				assert.Zero(t, note(instance), "instance %q after the stop", instance)
			}
		})
	}
}

// VALIDATES: an instance whose operator wrote max-delay 0 defers nothing at a
// restarting start, so nothing is put back there, while another instance defers.
// PREVENTS: a stale candidate whose wait nobody ends, because the hook reads a
// written 0 as an unwritten value and takes the default bound.
func TestStartHookPutsNothingBackWhereNothingDefers(t *testing.T) {
	scene := &scene{
		tree: tree("0", "30"), windows: windowBoth, unset: DefaultMaxDelay,
		routes: []Route{
			route("", 254, "198.51.100.0/24", via("192.0.2.1")),
			route("blue", 1001, "198.51.100.0/24", via("192.0.2.1")),
		},
	}
	start := scene.start(t)
	start.JudgeNamedInstances(alwaysThere)
	assert.Empty(t, scene.stale(254))
	assert.Equal(t, []string{"198.51.100.0/24"}, scene.stale(1001))
	assert.Empty(t, missing(start), "a route that is not put back is still held")
}

// VALIDATES: AC-23: the question to the forwarding plane names the table of each
// redirect, and only of a redirect.
// PREVENTS: a redirect judged by itself, which forwards nothing once the table
// it names lost the prefix.
func TestForwardingQuestionNamesEveryRedirect(t *testing.T) {
	for _, tc := range []struct {
		name string
		path locrib.Path
		want []uint32
	}{
		{name: "no next hop", path: locrib.Path{NextHopTableID: 1001}, want: []uint32{1001}},
		{name: "implicit null alone", path: locrib.Path{NextHopTableID: 1001, Labels: []uint32{3}}, want: []uint32{1001}},
		{name: "one member of a group", path: locrib.Path{NextHopTableID: 1001, NextHop: netip.MustParseAddr("192.0.2.1"), ECMP: []locrib.NextHop{{}}}, want: []uint32{1001}},
		{name: "next hop in another table", path: locrib.Path{NextHopTableID: 1001, NextHop: netip.MustParseAddr("192.0.2.1")}},
		{name: "device", path: locrib.Path{NextHopTableID: 1001, Interface: "eth0"}},
		{name: "label", path: locrib.Path{NextHopTableID: 1001, Labels: []uint32{16}}},
		{name: "segment identifier", path: locrib.Path{NextHopTableID: 1001, SRv6SID: netip.MustParseAddr("2001:db8::1")}},
		{name: "own table", path: locrib.Path{}},
	} {
		t.Run(tc.name, func(t *testing.T) { assert.Equal(t, tc.want, nextTables(&tc.path)) })
	}
}

// VALIDATES: AC-13, AC-14: a start is a restarting one because BGP ran before,
// with or without a window that is still open, and an instance whose max-delay is
// not written then has the default bound. A first start has neither.
// PREVENTS: a crash, or a peer with a Restart Time of zero, that makes the next
// start select its routes at once.
func TestRestartingStartNeedsNoWindow(t *testing.T) {
	for _, tc := range []struct {
		name       string
		windows    map[uint32]uint32
		restarting bool
	}{
		{"first start", nil, false},
		{"restart with no window", map[uint32]uint32{}, true},
		{"restart with a window", windowBoth, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scene := &scene{tree: tree("", ""), windows: tc.windows, unset: 120 * time.Second}
			start := scene.start(t)
			assert.Equal(t, tc.restarting, start.RanBefore())
			assert.Equal(t, tc.restarting, note("") > 0, "the sweep of the kernel waits only where a start defers")
			assert.Len(t, start.Deadlines(), len(tc.windows))
		})
	}
}

// Goal: a redirect is judged by the table it names, and not by itself.
// Method: restart a router on which green imports two prefixes of blue, each as a
// redirect into the table of blue. The plane says that it lost one of them. Read what
// the plane was asked, what was put back in green, and what is missing.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-23 (a), (d), (e): the question
// for a route of green names the table of blue. A lost one is not put back, and is
// missing for green. The other one is put back. Whether the route in the table of blue
// is gone or has only dead next hops is the finding of the plane, and one answer here.
// PREVENTS: a plane that finds the redirect itself in the table of green and says that
// it holds the route, so that Ze claims forwarding for a prefix that goes nowhere.
func TestRedirectIsJudgedByTheTablesItNames(t *testing.T) {
	const kept, lost = "198.51.100.0/24", "203.0.113.0/24"
	redirect := locrib.Path{NextHopTableID: 1001, Instance: ribevents.LocRIBInstanceVPNImport}
	scene := &scene{
		tree: tree("60", ""), windows: windowBoth,
		routes: []Route{route("green", 1002, kept, redirect), route("green", 1002, lost, redirect)},
		lost:   []netip.Prefix{netip.MustParsePrefix(lost)},
	}
	start := scene.start(t)
	require.Empty(t, scene.asked, "the routes of a named instance wait for its device")
	start.JudgeNamedInstances(alwaysThere)

	assert.Equal(t, []registry.ForwardingRoute{
		{Prefix: netip.MustParsePrefix(kept), Table: 1002, NextTables: []uint32{1001}},
		{Prefix: netip.MustParsePrefix(lost), Table: 1002, NextTables: []uint32{1001}},
	}, scene.asked)
	assert.Equal(t, []string{kept}, scene.stale(1002))
	assert.Equal(t, []string{"green " + lost}, missing(start))
}

// Goal: a route that an instance with no bgp block imported waits for the end of that
// instance, and not for the end of the one it came from.
// Method: put back a route of the default instance and its import in green, end the
// wait of the default instance, then that of green.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-17 (d): the import is put back
// in green. It stays when the default instance completes, because bgp-rib imports again
// after that and completes green last, and it goes when green completes.
// PREVENTS: a hole in green between the release of the default instance and the new
// import, and a stale import that stays until the timer.
func TestInstanceWithoutBGPKeepsItsImportUntilItsOwnRelease(t *testing.T) {
	const prefix = "198.51.100.0/24"
	imported := via("192.0.2.1")
	imported.NextHopTableID = 254
	imported.Instance = ribevents.LocRIBInstanceVPNImport
	scene := &scene{
		tree: tree("60", "30"), windows: windowBoth,
		routes: []Route{route("", 254, prefix, via("192.0.2.1")), route("green", 1002, prefix, imported)},
	}
	start := scene.start(t)
	start.JudgeNamedInstances(alwaysThere)
	require.Equal(t, []string{prefix}, scene.stale(254))
	require.Equal(t, []string{prefix}, scene.stale(1002))
	complete := func(instance string) {
		t.Helper()
		_, err := ribevents.SelectionComplete.Emit(scene.bus, &ribevents.SelectionCompleteEvent{NetworkInstance: instance})
		require.NoError(t, err)
	}

	complete("")
	assert.Empty(t, scene.stale(254))
	assert.Equal(t, []string{prefix}, scene.stale(1002), "green did not complete")
	assert.NotZero(t, note("green"), "fib-kernel still holds the sweep of green")

	complete("green")
	assert.Empty(t, scene.stale(1002))
	assert.Zero(t, note("green"))
	assert.NotZero(t, note("blue"), "the timer did not end the wait: blue still selects")
}

var (
	labeledIPv4 = family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}
	labeledIPv6 = family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIMPLSLabel}
)

// Goal: a lost route counts for each BGP family that uses the forwarding table it is
// missing from, and for no other table.
// Method: lose one route of each path instance, each in a restart of its own, and ask
// for unicast and for labeled unicast of both address families in every network instance.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, "The rule for F", condition 4:
// whichever route is lost, it counts for unicast and for labeled unicast of its address
// family, in the instance whose table held it.
// PREVENTS: a family that keeps its Forwarding State bit although a prefix is gone from
// its forwarding table, because the record names the route of the other family there.
func TestLostRouteCountsForEveryFamilyOfItsTable(t *testing.T) {
	ipv4 := []family.Family{family.IPv4Unicast, labeledIPv4}
	ipv6 := []family.Family{family.IPv6Unicast, labeledIPv6}
	const prefixIPv4, prefixIPv6 = "203.0.113.0/24", "2001:db8:113::/48"
	for _, tc := range []struct {
		name         string
		instance     string
		table        uint32
		prefix       string
		pathInstance uint32
		want         []family.Family
	}{
		{"best path", "", 254, prefixIPv4, ribevents.LocRIBInstanceBest, ipv4},
		{"aggregate", "", 254, prefixIPv4, ribevents.LocRIBInstanceAggregate, ipv4},
		{"labeled", "", 254, prefixIPv4, ribevents.LocRIBInstanceLabeled, ipv4},
		{"labeled, IPv6", "", 254, prefixIPv6, ribevents.LocRIBInstanceLabeled, ipv6},
		{"labeled in a named instance", "blue", 1001, prefixIPv4, ribevents.LocRIBInstanceLabeled, ipv4},
		{"VPN import", "green", 1002, prefixIPv4, ribevents.LocRIBInstanceVPNImport, ipv4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lost := netip.MustParsePrefix(tc.prefix)
			path := via("192.0.2.1")
			path.Instance = tc.pathInstance
			scene := &scene{
				tree: tree("60", "30"), windows: windowBoth, lost: []netip.Prefix{lost},
				routes: []Route{route(tc.instance, tc.table, tc.prefix, path)},
			}
			start := scene.start(t)
			start.JudgeNamedInstances(alwaysThere)
			for _, instance := range []string{"", "blue", "green"} {
				for _, fam := range slices.Concat(ipv4, ipv6) {
					var want LostRoutes
					if instance == tc.instance && slices.Contains(tc.want, fam) {
						want = LostRoutes{Count: 1, First: lost}
					}
					assert.Equal(t, want, start.Lost(instance, fam), "%s in %q", fam, instance)
				}
			}
		})
	}
}

// Goal: a family that still waits no longer claims its stale routes once the end of
// the other family of its forwarding table takes one out of that table, and keeps the
// claim when that end takes none.
// Method: put one route back in the default instance and in blue, and end one family of
// the default instance. A subscriber of the Loc-RIB asks for the other family at each
// change of the table, so while the route is being removed. Ask again afterwards, for
// the other address family and for blue too.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, "The rule for F", condition 5:
// both directions, unicast before labeled unicast and the reverse, an aggregate that
// goes with unicast, and each way in which the end removes nothing.
// PREVENTS: an OPEN that says the forwarding state of a family was kept, while or after
// Ze removes a route from its forwarding table, and a bit that is clear for no reason.
func TestFamilyEndCountsForTheOtherFamilyOfItsTable(t *testing.T) {
	const prefix = "198.51.100.0/24"
	for _, tc := range []struct {
		name         string
		pathInstance uint32 // of the route that was put back
		again        bool   // BGP selected that route again before the end
		ends, other  family.Family
		removed      bool
	}{
		{name: "unicast ends and removes its route", pathInstance: ribevents.LocRIBInstanceBest, ends: family.IPv4Unicast, other: labeledIPv4, removed: true},
		{name: "unicast ends and removes an aggregate", pathInstance: ribevents.LocRIBInstanceAggregate, ends: family.IPv4Unicast, other: labeledIPv4, removed: true},
		{name: "labeled unicast ends and removes its route", pathInstance: ribevents.LocRIBInstanceLabeled, ends: labeledIPv4, other: family.IPv4Unicast, removed: true},
		{name: "unicast ends with its route selected again", pathInstance: ribevents.LocRIBInstanceBest, again: true, ends: family.IPv4Unicast, other: labeledIPv4},
		{name: "labeled unicast ends with its route selected again", pathInstance: ribevents.LocRIBInstanceLabeled, again: true, ends: labeledIPv4, other: family.IPv4Unicast},
		{name: "unicast ends beside a labeled route", pathInstance: ribevents.LocRIBInstanceLabeled, ends: family.IPv4Unicast, other: labeledIPv4},
		{name: "labeled unicast ends beside a unicast route", pathInstance: ribevents.LocRIBInstanceBest, ends: labeledIPv4, other: family.IPv4Unicast},
		{name: "unicast ends beside a VPN import", pathInstance: ribevents.LocRIBInstanceVPNImport, ends: family.IPv4Unicast, other: labeledIPv4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := via("192.0.2.1")
			path.Instance = tc.pathInstance
			scene := &scene{
				tree: tree("60", "30"), windows: windowBoth,
				routes: []Route{route("", 254, prefix, path), route("blue", 1001, prefix, path)},
			}
			start := scene.start(t)
			start.JudgeNamedInstances(alwaysThere)
			require.Equal(t, []string{prefix}, scene.stale(254))
			require.Equal(t, StaleKept, start.StaleState("", tc.other))
			if tc.again {
				fresh := path
				fresh.Source = Source
				fresh.IsBGP = true
				scene.tables.Main().Insert(family.IPv4Unicast, netip.MustParsePrefix(prefix), fresh)
			}

			var during []StaleState
			defer scene.tables.OnChange(func(locrib.Change) {
				during = append(during, start.StaleState("", tc.other))
			})()
			_, err := ribevents.FamilySelectionComplete.Emit(scene.bus, &ribevents.FamilySelectionCompleteEvent{Family: tc.ends})
			require.NoError(t, err)

			assert.Equal(t, StaleSelectionOver, start.StaleState("", tc.ends))
			if tc.removed {
				assert.Empty(t, scene.stale(254))
				assert.Equal(t, []StaleState{StaleTableSwept}, during, "while the route is removed")
				assert.Equal(t, StaleTableSwept, start.StaleState("", tc.other))
			} else {
				assert.Empty(t, during, "nothing was removed")
				assert.Equal(t, StaleKept, start.StaleState("", tc.other))
			}
			assert.Equal(t, StaleKept, start.StaleState("", family.IPv6Unicast), "another table")
			assert.Equal(t, StaleKept, start.StaleState("", labeledIPv6), "another table")
			assert.Equal(t, StaleKept, start.StaleState("blue", tc.other), "another instance")
			assert.Equal(t, []string{prefix}, scene.stale(1001))
		})
	}
}
