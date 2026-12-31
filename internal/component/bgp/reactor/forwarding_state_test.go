// Design: docs/guide/graceful-restart.md -- the two bits Ze sets at connection time
// Related: peer_gr_flags.go -- restartFlagsFor, forwardingStateKept
// Related: ../retainedroutes/start.go -- the evidence of the last run
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the Forwarding State bit
// RFC: standards/rfc/short/rfc9494.md -- Section 3.1, the F bit

package reactor

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/grmarker"
	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	keptIPv4  = "198.51.100.0/24"
	keptIPv6  = "2001:db8:51::/48"
	blueTable = 1001
	// keptLabeled is the route of labeled unicast, in the table of keptIPv4.
	keptLabeled = "198.51.101.0/24"
	// keptLabeledIPv6 is the same for IPv6, in the table of keptIPv6.
	keptLabeledIPv6 = "2001:db8:52::/48"
)

var (
	flowIPv4 = family.Family{AFI: family.AFIIPv4, SAFI: 133}
	evpn     = family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}
	// labeledIPv4 has its routes in the forwarding table of IPv4 unicast.
	labeledIPv4 = family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}
	// labeledIPv6 has its routes in the forwarding table of IPv6 unicast.
	labeledIPv6 = family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIMPLSLabel}
)

// plannedRestart is one planned restart of a router with a test forwarding plane:
// a stop under one configuration, and a start under another. With cold, it is the
// first start of that router instead, and no run went before.
type plannedRestart struct {
	stop, start map[string]any
	running     []string        // the FIB writers that run at the stop, nil for the ones a start on stop loads
	families    []family.Family // what the plane declares
	cold        bool            // no stop: the store holds no record and no reservation
	noRoutes    bool            // BGP won no route at the stop
	labeled     bool            // BGP won keptLabeled and keptLabeledIPv6 too
	boot        string          // the kernel's boot at the start, when it is another one
	truncate    bool            // the record comes back damaged
	lost        []string        // "<table> <prefix>" that the plane lost in between
	listing     error           // what a question at the start fails with

	bus *selectionBus // run sets it: where bgp-rib reports what it selected
}

// reportFamilySelected says that the routes of one family of the default instance
// are selected, as bgp-rib does before it says so of the whole instance.
func (p *plannedRestart) reportFamilySelected(t *testing.T, fam family.Family) {
	t.Helper()
	_, err := ribevents.FamilySelectionComplete.Emit(p.bus, &ribevents.FamilySelectionCompleteEvent{Family: fam})
	require.NoError(t, err)
}

// withMaxDelay is planeTree("plane") with `update-delay max-delay` in the bgp block of
// the default instance, and in one of its own for blue. An empty delay leaves
// planeTree as it is for that instance: no max-delay, and no bgp block in blue.
func withMaxDelay(inDefault, inBlue string) map[string]any {
	tree := planeTree("plane")
	block := func(delay string) map[string]any {
		return map[string]any{"update-delay": map[string]any{"max-delay": delay}}
	}
	if inDefault != "" {
		tree["bgp"] = block(inDefault)
	}
	if inBlue != "" {
		tree["network"] = map[string]any{"instance": map[string]any{"blue": map[string]any{"table": "1001", "bgp": block(inBlue)}}}
	}
	return tree
}

// planeTree is a configuration with one network instance and the named blocks.
func planeTree(blocks ...string) map[string]any {
	tree := map[string]any{
		"bgp":     map[string]any{},
		"network": map[string]any{"instance": map[string]any{"blue": map[string]any{"table": "1001"}}},
	}
	for _, block := range blocks {
		tree[block] = map[string]any{}
	}
	return tree
}

// run records the routes at the stop and answers what the start learned.
func (p *plannedRestart) run(t *testing.T) *retainedroutes.Start {
	t.Helper()
	// The schema is read from the real plugins, before the test ones replace them.
	_, err := config.YANGSchema()
	require.NoError(t, err)
	boot := "one-boot"
	t.Cleanup(retainedroutes.ReplaceBootIdentityForTest(func() (string, error) { return boot, nil }))
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })

	starting := false
	registrations := []registry.Registration{
		{
			Name: "test-plane", ConfigRoots: []string{"plane"}, ProgramsFIB: true, DataPlane: "kernel",
			ForwardingStateFamilies: p.families,
			PreservesForwardingState: func(tree map[string]any) bool {
				_, flushes := tree["flush"]
				return !flushes
			},
			HoldsForwardingState: func(routes []registry.ForwardingRoute) ([]bool, error) {
				held := make([]bool, len(routes))
				for i := range routes {
					name := tableLabel(routes[i].Table) + " " + routes[i].Prefix.String()
					held[i] = !starting || !slices.Contains(p.lost, name)
				}
				if starting {
					return held, p.listing
				}
				return held, nil
			},
		},
		{Name: "test-other-writer", ConfigRoots: []string{"other-plane"}, ProgramsFIB: true},
		{Name: "test-lossy-writer", ConfigRoots: []string{"lossy-plane"}, ProgramsFIB: true, ForwardingStateFamilies: p.families},
		{Name: "test-producer", ConfigRoots: []string{"producer"}, NeedsDataPlane: true},
		{
			Name: "test-interface", ConfigRoots: []string{"interface"},
			DataPlaneSelector: &registry.DataPlaneSelector{
				LeafPath: "/interface/backend", Roots: []string{"interface"}, SelectsDataPlane: true,
				RegisteredBackends: func() []string { return []string{"kernel"} },
			},
		},
	}
	for i := range registrations {
		registrations[i].Description = "test plugin"
		registrations[i].RunEngine = func(net.Conn) int { return 0 }
		registrations[i].CLIHandler = func([]string) int { return 0 }
		require.NoError(t, registry.Register(registrations[i]))
	}

	running := p.running
	if running == nil {
		stopped, err := config.TreeFromPluginMap(p.stop)
		require.NoError(t, err)
		running, err = config.FIBWritersThatWillRun(stopped)
		require.NoError(t, err)
	}
	t.Cleanup(registry.SetRuntimeLoadedPlugins(func() []string { return running }))

	tables := locrib.NewTableSet()
	for _, table := range []uint32{networkinstance.DefaultTableID, blueTable} {
		rib, err := tables.Table(table)
		require.NoError(t, err)
		if p.noRoutes {
			continue
		}
		for fam, prefix := range map[family.Family]string{family.IPv4Unicast: keptIPv4, family.IPv6Unicast: keptIPv6} {
			rib.Insert(fam, netip.MustParsePrefix(prefix), locrib.Path{
				Source: retainedroutes.Source, IsBGP: true, NextHop: netip.MustParseAddr("192.0.2.1"),
			})
		}
		if !p.labeled {
			continue
		}
		for fam, prefix := range map[family.Family]string{family.IPv4Unicast: keptLabeled, family.IPv6Unicast: keptLabeledIPv6} {
			rib.Insert(fam, netip.MustParsePrefix(prefix), locrib.Path{
				Source: retainedroutes.Source, Instance: ribevents.LocRIBInstanceLabeled, IsBGP: true,
				NextHop: netip.MustParseAddr("192.0.2.1"), Labels: []uint32{500},
			})
		}
	}
	raw, err := retainedroutes.Record(p.stop, tables)
	require.NoError(t, err)
	if p.truncate {
		raw = raw[:len(raw)-1]
	}
	store := storage.CreateMemory()
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	owner, err := storage.RestartMarkerFor(store)
	require.NoError(t, err)
	if !p.cold {
		require.NoError(t, owner.ReserveRestartMarker())
		windows := map[uint32]uint32{networkinstance.DefaultTableID: 120, blueTable: 120}
		failure, err := owner.PrepareRestartMarkerTables(time.Now(), windows, raw, "")
		require.NoError(t, errors.Join(err, failure))
	}

	starting = true
	if p.boot != "" {
		boot = p.boot
	}
	p.bus = newSelectionBus(1)
	t.Cleanup(retainedroutes.BeforeStart(registry.BeforeStartInput{Config: p.start, Store: store, EventBus: p.bus}))
	start := retainedroutes.TakeStart()
	require.NotNil(t, start)
	start.JudgeNamedInstances(func(string) bool { return true })
	// iface answers the same question for each OPEN after the start.
	t.Cleanup(networkinstance.RegisterInstanceForwardingPreserved(func(string) bool { return true }))
	return start
}

// captureRestartLog answers what graceful restart logs from now on.
func captureRestartLog(t *testing.T) *syncBuffer {
	t.Helper()
	sink, previous := &syncBuffer{}, restartLogger
	logger := slog.New(slog.NewTextHandler(sink, &slog.HandlerOptions{Level: slog.LevelInfo}))
	restartLogger = func() *slog.Logger { return logger }
	t.Cleanup(func() { restartLogger = previous })
	return sink
}

func tableLabel(table uint32) string {
	if table == blueTable {
		return "blue"
	}
	return "default"
}

// reactorAfter answers a reactor that holds start and the window of each instance,
// as readGRMarker and applyStartupGRMarkers give them. A nil start is a cold one.
func reactorAfter(start *retainedroutes.Start, until time.Time, caps []plugin.InjectedCapability) *Reactor {
	r := &Reactor{
		config:               &Config{},
		instances:            map[string]*instanceBGPConfig{"blue": {Name: "blue", TableID: blueTable}},
		pluginCapabilitySeam: func(...string) []plugin.InjectedCapability { return caps },
	}
	if start != nil {
		r.SetRestartStart(start)
		r.SetInstanceRestartMarker("", until, start.ForwardingPreserved())
		r.SetInstanceRestartMarker("blue", until, start.ForwardingPreserved())
	}
	return r
}

// flagsReactor answers a reactor, and a peer of it, for the tests of the two bits:
// restarted says that the Restart State bit is owed, inWindow that a planned
// restart is open, and preserved whether the plane that runs keeps its routes.
func flagsReactor(t *testing.T, restarted, inWindow, preserved bool) (*Reactor, *PeerSettings) {
	t.Helper()
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	cold := !restarted && !inWindow
	restart := plannedRestart{cold: cold, stop: planeTree("plane"), start: planeTree("plane"), families: []family.Family{family.IPv4Unicast}}
	if !preserved {
		restart.start = planeTree("plane", "flush")
	}
	var until time.Time
	if inWindow {
		until = time.Now().Add(time.Hour)
	}
	start := restart.run(t)
	require.Equal(t, preserved, start.ForwardingPreserved(), "the plane that runs")
	require.Equal(t, cold, !start.RanBefore())
	r := reactorAfter(start, until, nil)
	if !restarted && !cold {
		r.endRestartState(settings)
	}
	return r, settings
}

// sentFlags builds what the next OPEN of a peer in instance carries and answers
// the Restart State bit, and the families whose Forwarding State bit is set in
// code 64 and in code 71.
func sentFlags(t *testing.T, r *Reactor, instance string) (restarted bool, code64, code71 []family.Family) {
	t.Helper()
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	settings.NetworkInstance = instance
	peer := NewPeer(settings)
	peer.SetReactor(r)
	for _, sent := range peer.pluginCapabilitySnapshot().capabilities {
		wire := make([]byte, sent.Len())
		sent.WriteTo(wire, 0)
		code, value, length := wire[0], wire[2:], 7
		if code == 64 {
			restarted = value[0]&0x80 != 0
			value, length = value[2:], 4
		}
		for ; len(value) >= length; value = value[length:] {
			require.Zero(t, value[3]&0x7f, "the reserved bits stay zero")
			if value[3]&0x80 == 0 {
				continue
			}
			fam := family.Family{AFI: family.AFI(uint16(value[0])<<8 | uint16(value[1])), SAFI: family.SAFI(value[2])}
			if code == 64 {
				code64 = append(code64, fam)
			} else {
				code71 = append(code71, fam)
			}
		}
	}
	return restarted, code64, code71
}

func gr64(restartTime int, families ...family.Family) plugin.InjectedCapability {
	value := []byte{byte(restartTime >> 8), byte(restartTime)}
	for _, fam := range families {
		value = append(value, byte(uint16(fam.AFI)>>8), byte(fam.AFI), byte(fam.SAFI), 0)
	}
	return plugin.InjectedCapability{Code: 64, Value: value, Plugin: "bgp-gr"}
}

// llgr71 gives each family a Long-Lived Stale Time of 3600 seconds (0x000e10).
func llgr71(families ...family.Family) plugin.InjectedCapability {
	var value []byte
	for _, fam := range families {
		value = append(value, byte(uint16(fam.AFI)>>8), byte(fam.AFI), byte(fam.SAFI), 0, 0x00, 0x0e, 0x10)
	}
	return plugin.InjectedCapability{Code: 71, Value: value, Plugin: "bgp-gr"}
}

// Goal: the Forwarding State bit is a fact about each family, in both capabilities.
// Method: restart a router whose plane declares IPv4 unicast alone, and read code 64
// and code 71 of the OPEN to a peer with IPv4 unicast, FlowSpec and EVPN.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-12 (a) to (g). RFC 4724
// Section 4.1: "can be set only if the forwarding state has indeed been preserved
// for that address family during the restart".
// PREVENTS: neighbors that keep FlowSpec rules or EVPN routes ze no longer has, a
// first start that claims a restart in code 71, and a long-lived period after which
// the neighbors drop routes the kernel still forwards.
func TestForwardingStateBitPerFamily(t *testing.T) {
	carried := []family.Family{family.IPv4Unicast, flowIPv4, evpn}
	unicast := []family.Family{family.IPv4Unicast}
	all := []plugin.InjectedCapability{gr64(120, carried...), llgr71(carried...)}
	short := []plugin.InjectedCapability{gr64(5, carried...), llgr71(carried...)}
	for _, tc := range []struct {
		name           string
		caps           []plugin.InjectedCapability
		cold, reboot   bool
		away           time.Duration
		code64, code71 []family.Family
	}{
		{name: "a: the first start", caps: all, cold: true},
		{name: "b: a planned restart", caps: all, code64: unicast, code71: unicast},
		{name: "c: a reboot", caps: all, reboot: true},
		{name: "d: long-lived alone", caps: []plugin.InjectedCapability{gr64(0), llgr71(carried...)}, code71: unicast},
		{name: "e: a Restart Time of zero", caps: []plugin.InjectedCapability{gr64(0, carried...), llgr71(carried...)}, code64: unicast, code71: unicast},
		{name: "f: back in the long-lived period", caps: short, away: time.Minute, code64: unicast, code71: unicast},
		{name: "g: back after both times", caps: short, away: 3700 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := reactorAfter(nil, time.Time{}, tc.caps)
			if !tc.cold {
				restart := plannedRestart{stop: planeTree("plane"), start: planeTree("plane"), families: unicast}
				if tc.reboot {
					restart.boot = "another-boot"
				}
				window, _ := grmarker.RestartWindow(tc.caps)
				until := time.Now().Add(time.Duration(window)*time.Second - tc.away)
				r = reactorAfter(restart.run(t), until, tc.caps)
			}
			restarted, code64, code71 := sentFlags(t, r, "")
			assert.Equal(t, !tc.cold, restarted)
			assert.Equal(t, tc.code64, code64, "code 64")
			assert.Equal(t, tc.code71, code71, "code 71")
		})
	}
}

// Goal: Ze claims preserved forwarding only on evidence of this kernel boot, for the
// network instance of the session, while route selection is deferred.
// Method: run a stop and a start for each way the evidence can be there or not,
// read the OPEN of a session with both unicast families, and read the causes that
// were logged.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-11 (a) to (o). RFC 4724
// Section 4.1: "can be set only if the forwarding state has indeed been preserved
// for that address family during the restart".
// PREVENTS: neighbors that send traffic to routes a reboot, a flush or another
// program removed, and a clear bit whose cause the operator cannot find.
func TestForwardingStateBitNeedsRecordOfThisBoot(t *testing.T) {
	both := []family.Family{family.IPv4Unicast, family.IPv6Unicast}
	ipv6 := []family.Family{family.IPv6Unicast}
	written, flushed := planeTree("plane"), planeTree("plane", "flush")
	loaded := planeTree("producer")
	other := planeTree("producer", "other-plane")
	const noRecord = "the last run left no valid record of its routes"
	const over = "route selection after the restart is over for this address family"
	const noWait = "bgp update-delay max-delay is 0 for this network instance"
	const noWriter = "no FIB writer that runs says that it keeps its routes"
	lostIPv4 := []string{"default " + keptIPv4}
	missing := "1 of the recorded routes, for example " + keptIPv4
	for _, tc := range []struct {
		name         string
		restart      plannedRestart
		selected     func(t *testing.T, restart *plannedRestart) // what bgp-rib reports before the session
		cold         bool
		main, inBlue []family.Family
		cause        string // logged for each family of main that is clear
	}{
		{name: "a: kept", restart: plannedRestart{stop: written, start: written}, main: both, inBlue: both},
		{name: "b: the kernel booted again", restart: plannedRestart{stop: written, start: written, boot: "another"}, cause: noRecord},
		{name: "c: the stop flushed", restart: plannedRestart{stop: flushed, start: written}, cause: noRecord},
		{name: "d: the record is damaged", restart: plannedRestart{stop: written, start: written, truncate: true}, cause: noRecord},
		{name: "e: the start flushes", restart: plannedRestart{stop: written, start: flushed}, cause: "no FIB writer that runs says that it keeps its routes"},
		{name: "f: cold", cold: true},
		{name: "g: one route lost", restart: plannedRestart{stop: written, start: written, lost: lostIPv4}, main: ipv6, inBlue: both, cause: missing},
		{name: "h: no route at the stop", restart: plannedRestart{stop: written, start: written, noRoutes: true}, main: both, inBlue: both},
		{name: "i: the listing fails", restart: plannedRestart{stop: written, start: written, listing: errors.New("refused")}, cause: "1 of the recorded routes"},
		{name: "j: after the deferral", restart: plannedRestart{stop: written, start: written}, selected: func(t *testing.T, restart *plannedRestart) {
			t.Helper()
			restart.bus.reportSelected(t, "")
			restart.bus.reportSelected(t, "blue")
		}, cause: over},
		{name: "j: one family is released before the others", restart: plannedRestart{stop: written, start: written}, selected: func(t *testing.T, restart *plannedRestart) {
			t.Helper()
			restart.reportFamilySelected(t, family.IPv4Unicast)
		}, main: ipv6, inBlue: both, cause: over},
		{name: "j: another family is released", restart: plannedRestart{stop: written, start: written}, selected: func(t *testing.T, restart *plannedRestart) {
			t.Helper()
			restart.reportFamilySelected(t, flowIPv4)
		}, main: both, inBlue: both},
		{name: "j: another instance is done", restart: plannedRestart{stop: written, start: written}, selected: func(t *testing.T, restart *plannedRestart) {
			t.Helper()
			restart.bus.reportSelected(t, "blue")
		}, main: both},
		// blue has no bgp block here, so it follows the default instance.
		{name: "k: max-delay 0", restart: plannedRestart{stop: written, start: withMaxDelay("0", "")}, cause: noWait},
		{name: "k: max-delay 0, and the other instance waits", restart: plannedRestart{stop: written, start: withMaxDelay("0", "60")}, inBlue: both, cause: noWait},
		{name: "k: max-delay 0 in the other instance", restart: plannedRestart{stop: written, start: withMaxDelay("", "0")}, main: both},
		{name: "l: ze loaded the writer", restart: plannedRestart{stop: loaded, start: loaded}, main: both, inBlue: both},
		{name: "m: ze loaded the writer, one route lost", restart: plannedRestart{stop: loaded, start: loaded, lost: lostIPv4}, main: ipv6, inBlue: both, cause: missing},
		{name: "n: BGP alone", restart: plannedRestart{stop: planeTree(), start: planeTree()}, cause: noWriter},
		{name: "o: a writer that keeps nothing", restart: plannedRestart{stop: other, start: other}, cause: noWriter},
		// A reload that changes the data plane keeps the writer that ze loaded, and a start does not.
		{name: "a reload kept a writer that loses its routes", restart: plannedRestart{stop: loaded, start: loaded, running: []string{"test-lossy-writer"}}, cause: noRecord},
	} {
		t.Run(tc.name, func(t *testing.T) {
			caps := []plugin.InjectedCapability{gr64(120, both...), llgr71(both...)}
			r := reactorAfter(nil, time.Time{}, caps)
			if !tc.cold {
				tc.restart.families = both
				r = reactorAfter(tc.restart.run(t), time.Now().Add(time.Hour), caps)
			}
			if tc.selected != nil {
				tc.selected(t, &tc.restart)
			}
			log := captureRestartLog(t)
			for range 2 { // the second session has the same bits, and logs no cause again
				restarted, code64, code71 := sentFlags(t, r, "")
				assert.Equal(t, !tc.cold, restarted)
				assert.Equal(t, tc.main, code64, "code 64")
				assert.Equal(t, tc.main, code71, "code 71")
			}
			logged := 0
			for cause := range r.forwardingClearLogged.seen {
				logged++
				assert.NotContains(t, tc.main, cause.family)
				assert.Contains(t, cause.why, tc.cause)
			}
			if tc.cause == "" {
				assert.Zero(t, logged, "nothing to explain")
			} else {
				assert.Equal(t, len(both)-len(tc.main), logged, "one cause for each clear family")
			}
			written := 0
			for line := range strings.Lines(log.String()) {
				written++
				assert.Contains(t, line, tc.cause)
			}
			assert.Equal(t, logged, written, "each cause is one line over both sessions:\n%s", log.String())

			_, code64, code71 := sentFlags(t, r, "blue")
			assert.Equal(t, tc.inBlue, code64, "code 64 in the network instance")
			assert.Equal(t, tc.inBlue, code71, "code 71 in the network instance")
		})
	}
}

// Goal: a router where two FIB writers program a family claims it only when both keep
// it, and still puts back the routes of the one that does.
// Method: run a planned restart with a writer that keeps its routes beside one that
// loses them, read the OPEN and the logged cause in both instances, and look at the
// record. The writer that keeps its routes alone is case a of
// TestForwardingStateBitNeedsRecordOfThisBoot.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, "The rule for F". RFC 4724
// Section 4.1: "can be set only if the forwarding state has indeed been preserved
// for that address family during the restart".
// PREVENTS: neighbors told that routes were kept in VPP, where ze did not check them,
// because the kernel kept its own routes, and a log that blames a VRF device nobody made again.
func TestForwardingStateBitNeedsEveryWriterOfTheFamily(t *testing.T) {
	unicast := []family.Family{family.IPv4Unicast, family.IPv6Unicast}
	offered := []family.Family{family.IPv4Unicast, family.IPv6Unicast, flowIPv4}
	pair := planeTree("plane", "lossy-plane")
	restart := plannedRestart{stop: pair, start: pair, families: unicast, lost: []string{"default " + keptIPv4}}
	start := restart.run(t)
	r := reactorAfter(start, time.Now().Add(time.Hour), []plugin.InjectedCapability{gr64(120, offered...), llgr71(offered...)})
	log := captureRestartLog(t)

	for _, instance := range []string{"", "blue"} {
		restarted, code64, code71 := sentFlags(t, r, instance)
		assert.True(t, restarted)
		assert.Empty(t, code64, "code 64 in %q", instance)
		assert.Empty(t, code71, "code 71 in %q", instance)
	}
	assert.Len(t, r.forwardingClearLogged.seen, 2*len(offered))
	for cause := range r.forwardingClearLogged.seen {
		if cause.family == flowIPv4 {
			assert.Contains(t, cause.why, "no FIB writer that runs says that it keeps routes of this address family", cause.instance)
		} else {
			assert.Contains(t, cause.why, "a FIB writer that runs does not say that it keeps its routes of this address family over a restart: test-lossy-writer", cause.instance)
		}
	}
	assert.Contains(t, log.String(), "test-lossy-writer")

	// The record and the stale routes follow the writer that keeps its own.
	assert.True(t, start.RecordValid())
	assert.Equal(t, 1, start.Lost("", family.IPv4Unicast).Count)
	rib, known := locrib.DefaultTables().Lookup(networkinstance.DefaultTableID)
	require.True(t, known)
	putBack := 0
	rib.Iterate(family.IPv6Unicast, func(prefix netip.Prefix, group locrib.PathGroup) bool {
		for i := range group.Paths {
			if group.Paths[i].Stale {
				putBack++
				assert.Equal(t, keptIPv6, prefix.String())
			}
		}
		return true
	})
	assert.Equal(t, 1, putBack, "the kernel route waits for BGP to select again")
}

// Goal: unicast and labeled unicast of one address family use one forwarding table, so
// what that table lost clears the bit of both, and the bits of the other table stay.
// Method: record one route of each family at the stop. Lose one, release one family
// before the others, with its route selected again or not, or run a writer that loses
// the tables or lacks one. Read code 64, code 71 and the logged causes.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, "The rule for F", for labeled
// unicast. RFC 4724 Section 4.1: "can be set only if the forwarding state has indeed
// been preserved for that address family during the restart".
// PREVENTS: neighbors that drop the labeled routes of ze at each planned restart,
// although the kernel kept them, and a bit that stays set for one family after a route
// left the table it shares with the other.
func TestForwardingStateBitOfLabeledUnicast(t *testing.T) {
	ipv4 := []family.Family{family.IPv4Unicast, labeledIPv4}
	ipv6 := []family.Family{family.IPv6Unicast, labeledIPv6}
	offers := slices.Concat(ipv4, ipv6)
	tables := []family.Family{family.IPv4Unicast, family.IPv6Unicast}
	const missing = "the forwarding table of this address family no longer holds 1 of the recorded routes, for example "
	const over = "route selection after the restart is over for this address family"
	const swept = "route selection after the restart is over for another address family that uses the same forwarding table"
	const lossy = "over a restart: test-lossy-writer"
	const noWriter = "no FIB writer that runs says that it keeps routes of this address family"
	for _, tc := range []struct {
		name     string
		beside   string          // the block of a second writer, empty for none
		declares []family.Family // what the writers declare
		lost     string          // the prefix the plane lost, empty for none
		again    string          // the prefix BGP selected again for released, empty for none
		released family.Family   // the family bgp-rib is done with, zero for none
		want     []family.Family
		causes   map[family.Family]string // logged for each clear family
	}{
		{name: "kept", declares: tables, want: offers},
		{name: "the labeled route is lost", declares: tables, lost: keptLabeled, want: ipv6, causes: map[family.Family]string{family.IPv4Unicast: missing + keptLabeled, labeledIPv4: missing + keptLabeled}},
		{name: "the unicast route is lost", declares: tables, lost: keptIPv4, want: ipv6, causes: map[family.Family]string{family.IPv4Unicast: missing + keptIPv4, labeledIPv4: missing + keptIPv4}},
		{name: "the labeled IPv6 route is lost", declares: tables, lost: keptLabeledIPv6, want: ipv4, causes: map[family.Family]string{family.IPv6Unicast: missing + keptLabeledIPv6, labeledIPv6: missing + keptLabeledIPv6}},
		{name: "labeled unicast is released", declares: tables, released: labeledIPv4, want: ipv6, causes: map[family.Family]string{family.IPv4Unicast: swept, labeledIPv4: over}},
		{name: "unicast is released", declares: tables, released: family.IPv4Unicast, want: ipv6, causes: map[family.Family]string{family.IPv4Unicast: over, labeledIPv4: swept}},
		{name: "labeled unicast is released and removes nothing", declares: tables, again: keptLabeled, released: labeledIPv4, want: []family.Family{family.IPv4Unicast, family.IPv6Unicast, labeledIPv6}, causes: map[family.Family]string{labeledIPv4: over}},
		{name: "unicast is released and removes nothing", declares: tables, again: keptIPv4, released: family.IPv4Unicast, want: []family.Family{labeledIPv4, family.IPv6Unicast, labeledIPv6}, causes: map[family.Family]string{family.IPv4Unicast: over}},
		{name: "another writer loses the tables", declares: tables, beside: "lossy-plane", causes: map[family.Family]string{family.IPv4Unicast: lossy, labeledIPv4: lossy, family.IPv6Unicast: lossy, labeledIPv6: lossy}},
		{name: "no writer has the IPv4 table", declares: tables[1:], want: ipv6, causes: map[family.Family]string{family.IPv4Unicast: noWriter, labeledIPv4: noWriter}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := planeTree("plane")
			if tc.beside != "" {
				tree = planeTree("plane", tc.beside)
			}
			restart := plannedRestart{stop: tree, start: tree, families: tc.declares, labeled: true, lost: []string{"default " + tc.lost}}
			r := reactorAfter(restart.run(t), time.Now().Add(time.Hour), []plugin.InjectedCapability{gr64(120, offers...), llgr71(offers...)})
			if tc.again != "" {
				table, pathInstance := ribevents.LocRIBTarget(tc.released)
				rib, prefix := locrib.Default(), netip.MustParsePrefix(tc.again)
				rib.Insert(table, prefix, locrib.Path{
					Source: retainedroutes.Source, Instance: pathInstance, IsBGP: true, NextHop: netip.MustParseAddr("192.0.2.1"),
				})
				t.Cleanup(func() { rib.Remove(table, prefix, retainedroutes.Source, pathInstance) })
			}
			if tc.released != (family.Family{}) {
				restart.reportFamilySelected(t, tc.released)
			}
			restarted, code64, code71 := sentFlags(t, r, "")
			assert.True(t, restarted)
			assert.Equal(t, tc.want, code64, "code 64")
			assert.Equal(t, tc.want, code71, "code 71")
			assert.Len(t, r.forwardingClearLogged.seen, len(tc.causes), "one cause for each clear family")
			for cause := range r.forwardingClearLogged.seen {
				require.Contains(t, tc.causes, cause.family)
				assert.Contains(t, cause.why, tc.causes[cause.family])
			}
		})
	}
}

// Goal: the log explains a clear bit of the restart, and of nothing that comes after.
// Method: reboot a router, so that every bit is clear, and build the OPEN of a peer
// that returns, of one whose session was back once, and of one after the window.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, the log line of a cleared bit.
// PREVENTS: an ordinary reconnect that tells the operator about a restart long ago.
func TestForwardingStateClearIsLoggedForTheRestartAlone(t *testing.T) {
	caps := []plugin.InjectedCapability{gr64(120, family.IPv4Unicast)}
	for _, tc := range []struct {
		name       string
		backBefore bool
		until      time.Duration // from now to the end of the window
		logged     int
	}{
		{name: "the peer returns", until: time.Hour, logged: 1},
		{name: "the session was back once", backBefore: true, until: time.Hour},
		{name: "the window ended", until: -time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restart := plannedRestart{stop: planeTree("plane"), start: planeTree("plane"), families: []family.Family{family.IPv4Unicast}, boot: "another"}
			r := reactorAfter(restart.run(t), time.Now().Add(tc.until), caps)
			if tc.backBefore {
				r.endRestartState(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301))
			}
			restarted, code64, _ := sentFlags(t, r, "")
			assert.Equal(t, !tc.backBefore, restarted)
			assert.Empty(t, code64)
			assert.Len(t, r.forwardingClearLogged.seen, tc.logged)
		})
	}
}

// Goal: a stop knows whether the routes BGP selected are all it has to record.
// Method: ask reactors at each point between a restarting start and the end of its
// route selection, for the first reactor of the daemon and for a later one.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D11, a second planned restart.
// PREVENTS: a record that hides the routes of the first restart BGP had not
// selected again, and a router that never records again after one restart.
func TestSelectsAfterRestartUntilEveryInstanceIsDone(t *testing.T) {
	started := func(r *Reactor) {
		now := time.Now()
		r.deferralStart.Store(&now)
	}
	t.Run("first start", func(t *testing.T) {
		restart := plannedRestart{cold: true, stop: planeTree("plane"), start: planeTree("plane")}
		assert.False(t, reactorAfter(restart.run(t), time.Time{}, nil).SelectsAfterRestart())
		assert.False(t, reactorAfter(nil, time.Time{}, nil).SelectsAfterRestart())
	})
	t.Run("the first reactor", func(t *testing.T) {
		restart := plannedRestart{stop: planeTree("plane"), start: planeTree("plane")}
		r := reactorAfter(restart.run(t), time.Now().Add(time.Hour), nil)
		started(r)
		assert.True(t, r.SelectsAfterRestart())
		restart.bus.reportSelected(t, "")
		assert.True(t, r.SelectsAfterRestart(), "blue still selects")
		restart.bus.reportSelected(t, "blue")
		assert.False(t, r.SelectsAfterRestart())
	})
	t.Run("a later reactor", func(t *testing.T) {
		r := reactorAfter(restartedStart(t), time.Time{}, nil)
		assert.True(t, r.SelectsAfterRestart(), "its peers did not start")
		started(r)
		assert.False(t, r.SelectsAfterRestart(), "no instance defers")
		blue := &updateDelayHold{armed: true}
		r.instanceHolds.Store(&map[string]*updateDelayHold{"blue": blue})
		assert.True(t, r.SelectsAfterRestart())
		blue.released = true
		assert.False(t, r.SelectsAfterRestart())
		r.updateDelay.armed = true
		assert.True(t, r.SelectsAfterRestart())
	})
}

// Goal: a restart grant stays with the route table it was given for.
// Method: move a network instance to another table by each of the two ways a reload
// takes, then undo it. A reload that keeps the table is the control.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D11, the grant of one instance.
// PREVENTS: a session that says ze kept forwarding in a table that is new.
func TestInstanceThatChangesTableLosesItsRestartGrant(t *testing.T) {
	const kept, moved = 1001, 1002
	reconcile := func(r *Reactor, table uint32, j *sdk.Journal) error {
		return r.ReconcileInstanceWithJournal("red", table, "red", []string{"eth2"}, map[string]any{}, j)
	}
	operation := func(r *Reactor, table uint32, j *sdk.Journal) error {
		spec, err := json.Marshal(operationInstancePlacement{Table: table, Interfaces: []string{"eth2"}})
		if err != nil {
			return err
		}
		settings := NewPeerSettings(netip.MustParseAddr("192.0.2.2"), 65100, 65010, 0)
		settings.NetworkInstance = "red"
		op := &rpc.ConfigOperation{NetworkInstance: "red", Params: rpc.ConfigOperationParams{Spec: spec}}
		return (&reactorAPIAdapter{r: r}).ensureInstanceForOperation(op, settings, j)
	}
	for _, tc := range []struct {
		name   string
		reload func(r *Reactor, table uint32, j *sdk.Journal) error
		table  uint32
	}{
		{"section, same table", reconcile, kept},
		{"section, another table", reconcile, moved},
		{"operation, same table", operation, kept},
		{"operation, another table", operation, moved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(&Config{LocalAS: 65000, RouterID: 0x0a000001})
			r.SetInstanceTreeReloadFunc(func(string, map[string]any, map[string]any) ([]*PeerSettings, Globals, UpdateDelay, []*DynamicGroupConfig, error) {
				return nil, Globals{LocalAS: 65100, RouterID: 0xc0000201}, UpdateDelay{}, nil, nil
			})
			require.NoError(t, r.ConfigureInstance("red", kept, "red", []string{"eth1"}, &Config{LocalAS: 65100, RouterID: 0xc0000201}))
			until := time.Now().Add(time.Hour)
			r.SetInstanceRestartMarker("red", until, true)

			j := sdk.NewJournal()
			require.NoError(t, tc.reload(r, tc.table, j))
			require.Equal(t, tc.table, r.instances["red"].TableID)
			gotUntil, gotPreserved := r.instanceRestartFlags("red")
			assert.Equal(t, tc.table == kept, gotPreserved)
			assert.Equal(t, tc.table != kept, gotUntil.IsZero())

			require.Empty(t, j.Rollback())
			gotUntil, gotPreserved = r.instanceRestartFlags("red")
			assert.True(t, gotPreserved, "a refused reload keeps the grant")
			assert.Equal(t, until, gotUntil)
		})
	}
}

// Goal: a network instance whose VRF device is made again during the restart window
// no longer claims that ze kept forwarding there.
// Method: ask before and after a reload, by each of the two ways it takes. One moves
// the instance to another table and is undone, one keeps the table. The same reload
// with the device untouched is the control.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D11 and D16, the grant of one
// instance. RFC 4724 Section 4.1: "can be set only if the forwarding state has indeed
// been preserved for that address family during the restart".
// PREVENTS: neighbors that send traffic into a VRF table that is empty, because its
// number is the one of the last run.
func TestInstanceWhoseDeviceIsMadeAgainClaimsNoForwarding(t *testing.T) {
	const moved = blueTable + 1
	section := func(r *Reactor, table uint32, j *sdk.Journal) error {
		return r.ReconcileInstanceWithJournal("blue", table, "blue", []string{"eth2"}, map[string]any{}, j)
	}
	operation := func(r *Reactor, table uint32, j *sdk.Journal) error {
		spec, err := json.Marshal(operationInstancePlacement{Table: table, Interfaces: []string{"eth2"}})
		if err != nil {
			return err
		}
		settings := NewPeerSettings(netip.MustParseAddr("192.0.2.2"), 65100, 65010, 0)
		settings.NetworkInstance = "blue"
		op := &rpc.ConfigOperation{NetworkInstance: "blue", Params: rpc.ConfigOperationParams{Spec: spec}}
		return (&reactorAPIAdapter{r: r}).ensureInstanceForOperation(op, settings, j)
	}
	for _, tc := range []struct {
		name   string
		reload func(r *Reactor, table uint32, j *sdk.Journal) error
		table  uint32
		undone bool
		remade bool // iface makes the device again before BGP gets the reload
	}{
		{"section, undone move", section, moved, true, true},
		{"section, undone move, device kept", section, moved, true, false},
		{"section, same table", section, blueTable, false, true},
		{"section, same table, device kept", section, blueTable, false, false},
		{"operation, undone move", operation, moved, true, true},
		{"operation, undone move, device kept", operation, moved, true, false},
		{"operation, same table", operation, blueTable, false, true},
		{"operation, same table, device kept", operation, blueTable, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restart := plannedRestart{stop: planeTree("plane"), start: planeTree("plane"), families: []family.Family{family.IPv4Unicast}}
			start := restart.run(t)
			kept := true
			t.Cleanup(networkinstance.RegisterInstanceForwardingPreserved(func(instance string) bool { return instance == "blue" && kept }))
			r := New(&Config{LocalAS: 65000, RouterID: 0x0a000001})
			r.SetInstanceTreeReloadFunc(func(string, map[string]any, map[string]any) ([]*PeerSettings, Globals, UpdateDelay, []*DynamicGroupConfig, error) {
				return nil, Globals{LocalAS: 65100, RouterID: 0xc0000201}, UpdateDelay{}, nil, nil
			})
			require.NoError(t, r.ConfigureInstance("blue", blueTable, "blue", []string{"eth1"}, &Config{LocalAS: 65100, RouterID: 0xc0000201}))
			r.SetRestartStart(start)
			r.SetInstanceRestartMarker("blue", time.Now().Add(time.Hour), true)
			preserved, why := r.forwardingStateKept("blue", family.IPv4Unicast, time.Now())
			require.True(t, preserved, why)

			kept = !tc.remade
			j := sdk.NewJournal()
			require.NoError(t, tc.reload(r, tc.table, j))
			if tc.undone {
				require.Empty(t, j.Rollback())
			}
			require.Equal(t, uint32(blueTable), r.instances["blue"].TableID)
			preserved, why = r.forwardingStateKept("blue", family.IPv4Unicast, time.Now())
			assert.Equal(t, !tc.remade, preserved, why)
			if tc.remade {
				assert.Equal(t, deviceMadeAgain, why)
			}
		})
	}
}

// Goal: a start whose FIB writers nobody read is not blamed on them.
// Method: take a start that no hook built, and give the reactor an open window by
// hand. No ordinary path does both: the first BGP of a run uses the grant up, so a
// later one has no window. The test holds the order of the two causes.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, the log line of a cleared bit.
// PREVENTS: a log that sends the operator to a FIB writer that keeps its routes.
func TestStartWithoutHookNamesTheRecordAndNotTheWriter(t *testing.T) {
	r := reactorAfter(restartedStart(t), time.Now().Add(time.Hour), nil)
	kept, why := r.forwardingStateKept("", family.IPv4Unicast, time.Now())
	assert.False(t, kept)
	assert.Contains(t, why, "the last run left no valid record of its routes")
}

// VALIDATES: the seam for `forwarding-state-always`: a bit that the configured
// value already sets stays, and no cause is logged for its family.
// PREVENTS: a log line that says neighbors drop routes the operator told them to keep.
func TestConfiguredForwardingStateBitStays(t *testing.T) {
	caps := []plugin.InjectedCapability{gr64(120, family.IPv4Unicast, evpn)}
	caps[0].Value[2+4+3] = 0x80
	restart := plannedRestart{stop: planeTree("plane"), start: planeTree("plane"), families: []family.Family{family.IPv4Unicast}}
	r := reactorAfter(restart.run(t), time.Now().Add(time.Hour), caps)
	_, code64, _ := sentFlags(t, r, "")
	assert.Equal(t, []family.Family{family.IPv4Unicast, evpn}, code64)
	assert.Empty(t, r.forwardingClearLogged.seen)
}

// Goal: the restart window of one network instance decides its own Forwarding State
// bits, and those of no other one.
// Method: run a planned restart that kept every route of both instances. End the
// window of blue alone, and leave every other condition of the bit true for it. Read
// the OPEN of a session in each instance, and the Loc-RIB of blue.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-17 (e): the bits of blue are
// clear and those of the default instance are set, in code 64 and in code 71. The
// routes of blue are put back all the same: the record is valid and the plane holds them.
// PREVENTS: neighbors in blue that are told of kept forwarding after the time that Ze
// gave them, because the default instance has a longer one.
func TestEndedWindowOfOneInstanceClearsItsBitsAlone(t *testing.T) {
	both := []family.Family{family.IPv4Unicast, family.IPv6Unicast}
	restart := plannedRestart{stop: planeTree("plane"), start: planeTree("plane"), families: both}
	start := restart.run(t)
	r := reactorAfter(start, time.Now().Add(time.Hour), []plugin.InjectedCapability{gr64(120, both...), llgr71(both...)})
	r.SetInstanceRestartMarker("blue", time.Now().Add(-time.Second), start.ForwardingPreserved())

	restarted, code64, code71 := sentFlags(t, r, "")
	assert.True(t, restarted)
	assert.Equal(t, both, code64, "code 64 in the default instance")
	assert.Equal(t, both, code71, "code 71 in the default instance")

	restarted, code64, code71 = sentFlags(t, r, "blue")
	assert.True(t, restarted, "no window limits the Restart State bit")
	assert.Empty(t, code64, "code 64 in blue")
	assert.Empty(t, code71, "code 71 in blue")

	rib, known := locrib.DefaultTables().Lookup(blueTable)
	require.True(t, known)
	for fam, prefix := range map[family.Family]string{family.IPv4Unicast: keptIPv4, family.IPv6Unicast: keptIPv6} {
		best, found := rib.Best(fam, netip.MustParsePrefix(prefix))
		require.True(t, found, prefix)
		assert.True(t, best.Stale, prefix)
	}
}
