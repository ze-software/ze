// Design: docs/architecture/storage-backends.md -- the routes BGP retains across a planned restart
// Related: register.go -- prepareGRMarker, recordRunningRoutes
// Related: loader.go -- readGRMarker

package bgpconfig

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// retainedScene is one router over a planned restart: a store, a forwarding
// plane and the Loc-RIBs of the process, which it empties at the end.
type retainedScene struct {
	dir      string
	store    storage.Storage
	boot     string
	bootErr  error
	lost     []string // what the plane does not hold
	planeErr error
	loaded   []string // the plugins that run
}

func retainedTree(maxDelay string, flush bool) map[string]any {
	return map[string]any{
		"plane": map[string]any{"flush": flush},
		"bgp":   map[string]any{"update-delay": map[string]any{"max-delay": maxDelay}},
		"network": map[string]any{"instance": map[string]any{
			"blue":  map[string]any{"table": "1001"},
			"green": map[string]any{"table": "1002"},
		}},
	}
}

func newRetainedScene(t *testing.T) *retainedScene {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	scene := &retainedScene{dir: t.TempDir(), boot: "one-boot", loaded: []string{"bgp-rib", "test-plane"}}
	t.Cleanup(retainedroutes.ReplaceBootIdentityForTest(func() (string, error) { return scene.boot, scene.bootErr }))
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })
	require.NoError(t, registry.Register(registry.Registration{
		Name: "test-plane", Description: "a forwarding plane that keeps its routes unless it flushes them",
		ConfigRoots: []string{"plane"}, ProgramsFIB: true,
		RunEngine:               func(net.Conn) int { return 0 },
		CLIHandler:              func([]string) int { return 0 },
		ForwardingStateFamilies: []family.Family{family.IPv4Unicast, family.IPv6Unicast},
		PreservesForwardingState: func(tree map[string]any) bool {
			plane, written := tree["plane"].(map[string]any)
			return written && plane["flush"] == false
		},
		HoldsForwardingState: func(routes []registry.ForwardingRoute) ([]bool, error) {
			held := make([]bool, len(routes))
			for i := range routes {
				held[i] = !slices.Contains(scene.lost, routes[i].Prefix.String())
			}
			return held, scene.planeErr
		},
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name: "test-lossy-plane", Description: "a forwarding plane that loses its routes with ze",
		ConfigRoots: []string{"lossy-plane"}, ProgramsFIB: true,
		RunEngine:               func(net.Conn) int { return 0 },
		CLIHandler:              func([]string) int { return 0 },
		ForwardingStateFamilies: []family.Family{family.IPv4Unicast, family.IPv6Unicast},
	}))
	t.Cleanup(registry.SetRuntimeLoadedPlugins(func() []string { return scene.loaded }))
	var err error
	scene.store, err = storage.Create(scene.dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, scene.store.Close()) })
	t.Cleanup(func() {
		runningReactor.Store(nil)
		scene.clearRoutes()
	})
	reserveGRMarker(retainedCaps(120), scene.store)
	return scene
}

func retainedCaps(seconds byte) []plugin.InjectedCapability {
	return []plugin.InjectedCapability{{Code: 64, Value: []byte{0, seconds}, Plugin: "bgp-gr"}}
}

// runs makes tree the configuration the daemon runs.
func (*retainedScene) runs(tree map[string]any) *reactor.Reactor {
	r := reactor.New(&reactor.Config{ConfigTree: tree})
	runningReactor.Store(r)
	return r
}

func (*retainedScene) insert(t *testing.T, table uint32, prefix string, path locrib.Path) { //nolint:gocritic // hugeParam: a test builds each path once
	t.Helper()
	rib, err := locrib.DefaultTables().Table(table)
	require.NoError(t, err)
	path.Source, path.IsBGP = retainedroutes.Source, true
	rib.Insert(family.IPv4Unicast, netip.MustParsePrefix(prefix), path)
}

func (*retainedScene) clearRoutes() {
	for _, rib := range locrib.DefaultTables().Tables() {
		var keys []locrib.RemoveKey
		rib.Iterate(family.IPv4Unicast, func(prefix netip.Prefix, group locrib.PathGroup) bool {
			for i := range group.Paths {
				keys = append(keys, locrib.RemoveKey{Family: family.IPv4Unicast, Prefix: prefix, Source: group.Paths[i].Source, Instance: group.Paths[i].Instance})
			}
			return true
		})
		rib.RemoveBatch(keys)
	}
}

// restart forgets the routes of the process, as its end does, and runs the start
// hook and the first reactor of the next one over tree.
func (s *retainedScene) restart(t *testing.T, tree map[string]any) (*reactor.Reactor, *reactor.Config) {
	t.Helper()
	s.clearRoutes()
	stop := retainedroutes.BeforeStart(registry.BeforeStartInput{Config: tree, Store: s.store})
	t.Cleanup(stop)
	cfg := new(reactor.Config)
	r := reactor.New(cfg)
	readGRMarker(r, s.store)
	require.NotNil(t, r.RestartStart())
	return r, cfg
}

func (*retainedScene) stale(t *testing.T, table uint32) map[string]locrib.Path {
	t.Helper()
	rib, err := locrib.DefaultTables().Table(table)
	require.NoError(t, err)
	found := make(map[string]locrib.Path)
	rib.Iterate(family.IPv4Unicast, func(prefix netip.Prefix, group locrib.PathGroup) bool {
		for i := range group.Paths {
			if group.Paths[i].Stale {
				found[prefix.String()] = group.Paths[i]
			}
		}
		return true
	})
	return found
}

func retainedReports() int {
	count := 0
	errs := report.Errors(0)
	for i := range errs {
		if errs[i].Code == reactor.CodeDoctorBGPGRMarker {
			count++
		}
	}
	return count
}

var retainedGateway = locrib.Path{NextHop: netip.MustParseAddr("192.0.2.1"), IsEBGP: true, Metric: 7}

// VALIDATES: AC-5, AC-8 (c), AC-16 (a), (e): a planned stop records the BGP
// winners the forwarding plane holds, under the configuration that runs at the
// stop. A failure to record is reported and the restart goes on.
// PREVENTS: a record for a stop that flushes the kernel, a record of a route the
// kernel never had, and a restart refused for the routes.
func TestPrepareWritesRetainedRoutes(t *testing.T) {
	const kept, unprogrammed = "198.51.100.0/24", "203.0.113.0/24"
	flushed := func(scene *retainedScene) {
		adapter, ok := scene.runs(retainedTree("60", false)).ReactorLifecycleAdapter().(interface{ SetConfigTree(map[string]any) })
		if !ok {
			panic("BUG: the reactor adapter takes no configuration")
		}
		adapter.SetConfigTree(retainedTree("60", true))
	}
	for _, tc := range []struct {
		name    string
		arrange func(t *testing.T, scene *retainedScene)
		routes  bool
		reports int
	}{
		{name: "the plane keeps its routes", arrange: func(*testing.T, *retainedScene) {}, routes: true},
		{name: "the plane flushes", arrange: func(_ *testing.T, s *retainedScene) { s.runs(retainedTree("60", true)) }},
		{name: "a reload made it flush", arrange: func(_ *testing.T, s *retainedScene) { flushed(s) }},
		{name: "the plane cannot answer", arrange: func(_ *testing.T, s *retainedScene) { s.planeErr = errors.New("listing refused") }, reports: 1},
		{name: "the boot cannot be read", arrange: func(_ *testing.T, s *retainedScene) { s.bootErr = errors.New("no boot identity") }, reports: 1},
		{name: "the file cannot be written", arrange: func(t *testing.T, s *retainedScene) {
			t.Helper()
			require.NoError(t, os.MkdirAll(filepath.Join(s.dir, "database.gr-routes", "in-the-way"), 0o700))
		}, reports: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scene := newRetainedScene(t)
			scene.insert(t, networkinstance.DefaultTableID, kept, retainedGateway)
			scene.insert(t, networkinstance.DefaultTableID, unprogrammed, retainedGateway)
			scene.lost = []string{unprogrammed}
			scene.runs(retainedTree("60", false))
			tc.arrange(t, scene)

			require.NoError(t, prepareGRMarker(retainedCaps(120), scene.store, ""))
			assert.Equal(t, tc.reports, retainedReports())

			scene.lost, scene.planeErr, scene.bootErr = nil, nil, nil
			r, cfg := scene.restart(t, retainedTree("60", false))
			assert.False(t, cfg.RestartUntil.IsZero(), "the restart keeps its window without the routes")
			assert.Equal(t, tc.routes, r.RestartStart().RecordValid())
			assert.Empty(t, r.RestartStart().Missing(), "a route the kernel did not hold at the stop is not recorded")
			stale := scene.stale(t, networkinstance.DefaultTableID)
			if !tc.routes {
				assert.Empty(t, stale)
				return
			}
			require.Len(t, stale, 1)
			assert.Equal(t, uint32(7), stale[kept].Metric)
			assert.True(t, stale[kept].IsEBGP)
		})
	}

	t.Run("every restart time is zero", func(t *testing.T) {
		scene := newRetainedScene(t)
		scene.insert(t, networkinstance.DefaultTableID, kept, retainedGateway)
		scene.runs(retainedTree("60", false))
		require.NoError(t, prepareGRMarker(retainedCaps(0), scene.store, ""))
		require.NoFileExists(t, filepath.Join(scene.dir, "database.gr-routes"))
	})
}

// Goal: the stop records what the FIB writers that run hold, also when a start on the
// same configuration loads another writer.
// Method: stop a router whose configuration names the plane that keeps its routes, with
// another set of plugins running, or with nobody who can say which ones run.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D11, D16. RFC 4724 Section 4.1:
// "can be set only if the forwarding state has indeed been preserved".
// PREVENTS: a valid record of no route after a reload kept fib-vpp over a change to
// `interface { backend kernel; }`, or when a foreign program runs under the name of a
// FIB plugin. The next start then told the neighbors that nothing was lost.
func TestStopRecordsWhatTheRunningWritersHold(t *testing.T) {
	const prefix = "198.51.100.0/24"
	for _, tc := range []struct {
		name    string
		loaded  []string
		unknown bool // no plugin server says what runs
		routes  bool
		reports int
	}{
		{name: "the plane of the configuration runs", loaded: []string{"bgp-rib", "test-plane"}, routes: true},
		{name: "a reload kept another writer", loaded: []string{"bgp-rib", "test-lossy-plane"}},
		{name: "no writer of ze runs", loaded: []string{"bgp-rib"}},
		{name: "nobody says what runs", unknown: true, reports: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scene := newRetainedScene(t)
			scene.insert(t, networkinstance.DefaultTableID, prefix, retainedGateway)
			tree := retainedTree("60", false)
			scene.runs(tree)
			scene.loaded = tc.loaded
			if tc.unknown {
				registry.SetRuntimeLoadedPlugins(nil)
			}

			require.NoError(t, prepareGRMarker(retainedCaps(120), scene.store, ""), "the restart goes on")
			assert.Equal(t, tc.reports, retainedReports())
			r, cfg := scene.restart(t, tree)
			assert.False(t, cfg.RestartUntil.IsZero(), "the window stays")
			assert.True(t, r.RestartStart().RanBefore(), "the Restart State bit stays")
			assert.Equal(t, tc.routes, r.RestartStart().RecordValid())
			if tc.routes {
				assert.Contains(t, scene.stale(t, networkinstance.DefaultTableID), prefix)
			} else {
				assert.Empty(t, scene.stale(t, networkinstance.DefaultTableID))
			}
		})
	}
}

// Goal: a second planned restart hides nothing that the first one left undone.
// Method: restart a router with two routes, let BGP learn one of them again, and
// restart it once more before its route selection ends. In the second case the
// kernel lost the other route at the first restart.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D11: the record of a stop is all
// or nothing. The window and the restart itself are still recorded.
// PREVENTS: a valid record without the missing route, after which the peers are
// told that ze kept forwarding it.
func TestSecondRestartDuringSelectionWritesNoRecord(t *testing.T) {
	const learned, waiting = "198.51.100.0/24", "203.0.113.0/24"
	for _, tc := range []struct {
		name string
		lost []string
	}{
		{name: "the route is still stale"},
		{name: "the first restart lost the route", lost: []string{waiting}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scene := newRetainedScene(t)
			tree := retainedTree("60", false)
			scene.insert(t, networkinstance.DefaultTableID, learned, retainedGateway)
			scene.insert(t, networkinstance.DefaultTableID, waiting, retainedGateway)
			scene.runs(tree)
			require.NoError(t, prepareGRMarker(retainedCaps(120), scene.store, ""))

			scene.lost = tc.lost
			r, _ := scene.restart(t, tree)
			require.True(t, r.RestartStart().RecordValid(), "the first restart left a record")
			require.Len(t, r.RestartStart().Missing(), len(tc.lost))
			adapter, ok := r.ReactorLifecycleAdapter().(interface{ SetConfigTree(map[string]any) })
			require.True(t, ok)
			adapter.SetConfigTree(tree)
			runningReactor.Store(r)
			scene.insert(t, networkinstance.DefaultTableID, learned, retainedGateway)
			require.NoError(t, prepareGRMarker(retainedCaps(120), scene.store, ""))

			r, cfg := scene.restart(t, tree)
			assert.False(t, r.RestartStart().RecordValid())
			assert.False(t, cfg.RestartUntil.IsZero(), "the window stays")
			assert.True(t, r.RestartStart().RanBefore(), "the Restart State bit stays")
			assert.Zero(t, retainedReports(), "nothing failed")
		})
	}
}

// VALIDATES: AC-10: a stop whose Loc-RIB holds no BGP winner still writes a
// record. The next start on the same boot learns that it is valid, and puts
// nothing back.
// PREVENTS: a start that cannot tell "BGP had no route" from "the kernel lost
// them".
func TestPrepareWritesRecordWithNoRoutes(t *testing.T) {
	scene := newRetainedScene(t)
	scene.runs(retainedTree("60", false))
	require.NoError(t, prepareGRMarker(retainedCaps(120), scene.store, ""))
	require.FileExists(t, filepath.Join(scene.dir, "database.gr-routes"))
	r, _ := scene.restart(t, retainedTree("60", false))
	assert.True(t, r.RestartStart().RecordValid())
	assert.Empty(t, r.RestartStart().Missing())
	assert.Empty(t, scene.stale(t, networkinstance.DefaultTableID))
	assert.NoFileExists(t, filepath.Join(scene.dir, "database.gr-routes"))
}

// VALIDATES: AC-9: the reactor holds the grant, whether the record is valid, and
// the recorded prefixes the forwarding plane lost. max-delay and flush-on-stop
// of this start change neither of the first two. Only a valid record on a start
// that defers puts routes back.
// PREVENTS: a Forwarding State bit decided on a fact that a setting of the wait
// hid.
func TestStartHookHandsRecordValidFact(t *testing.T) {
	const held, gone = "198.51.100.0/24", "203.0.113.0/24"
	routesFile := func(s *retainedScene) string { return filepath.Join(s.dir, "database.gr-routes") }
	for _, tc := range []struct {
		name    string
		tree    map[string]any
		between func(t *testing.T, scene *retainedScene)
		valid   bool
		grant   bool
		missing []string
		stale   int
		reports int
	}{
		{name: "a: valid", tree: retainedTree("60", false), valid: true, grant: true, missing: []string{gone}, stale: 1},
		{name: "b: max-delay 0", tree: retainedTree("0", false), valid: true, grant: true, missing: []string{gone}},
		{name: "c: this start flushes", tree: retainedTree("60", true), valid: true, grant: true, missing: []string{held, gone}},
		{name: "d: another boot", tree: retainedTree("60", false), grant: true, between: func(_ *testing.T, s *retainedScene) { s.boot = "another-boot" }},
		{name: "e: truncated", tree: retainedTree("60", false), grant: true, reports: 1, between: func(t *testing.T, s *retainedScene) {
			t.Helper()
			require.NoError(t, os.Truncate(routesFile(s), 9))
		}},
		{name: "f: no record", tree: retainedTree("60", false), grant: true, between: func(t *testing.T, s *retainedScene) {
			t.Helper()
			s.runs(retainedTree("60", true))
			require.NoError(t, prepareGRMarker(retainedCaps(120), s.store, ""))
		}},
		{name: "h: no marker", tree: retainedTree("60", false), between: func(t *testing.T, s *retainedScene) {
			t.Helper()
			owner, err := storage.RestartMarkerFor(s.store)
			require.NoError(t, err)
			_, err = owner.ConsumeRestartMarkerTables(time.Now())
			require.NoError(t, err)
		}},
		{name: "g: expired", tree: retainedTree("60", false), between: func(t *testing.T, s *retainedScene) {
			t.Helper()
			owner, err := storage.RestartMarkerFor(s.store)
			require.NoError(t, err)
			failure, err := owner.PrepareRestartMarkerTables(time.Now().Add(-time.Hour), map[uint32]uint32{networkinstance.DefaultTableID: 1}, []byte("routes of an old restart"), "")
			require.NoError(t, errors.Join(err, failure))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scene := newRetainedScene(t)
			scene.insert(t, networkinstance.DefaultTableID, held, retainedGateway)
			scene.insert(t, networkinstance.DefaultTableID, gone, retainedGateway)
			scene.runs(retainedTree("60", false))
			require.NoError(t, prepareGRMarker(retainedCaps(120), scene.store, ""))
			scene.lost = []string{gone}
			if tc.between != nil {
				tc.between(t, scene)
			}

			r, cfg := scene.restart(t, tc.tree)
			start := r.RestartStart()
			assert.Equal(t, tc.valid, start.RecordValid())
			assert.Equal(t, tc.grant, !cfg.RestartUntil.IsZero())
			assert.Equal(t, tc.grant && registry.ForwardingStatePreserved(tc.tree, []string{"test-plane"}), cfg.ForwardingPreserved)
			var missing []string
			for _, prefix := range start.Missing() {
				assert.Equal(t, networkinstance.DefaultTableID, prefix.Table)
				assert.Equal(t, family.IPv4Unicast, prefix.Family)
				missing = append(missing, prefix.Prefix.String())
			}
			slices.Sort(missing)
			assert.Equal(t, tc.missing, missing)
			assert.Len(t, scene.stale(t, networkinstance.DefaultTableID), tc.stale)
			assert.Equal(t, tc.reports, retainedReports())
			assert.NoFileExists(t, routesFile(scene))
		})
	}
}

// VALIDATES: AC-14 (f), AC-17, AC-15 (e): the record is used up once for the
// router. The first reactor takes the window of every route table from the start
// hook, and a later one finds nothing left.
// PREVENTS: a second reader that uses the record up before the one that needs
// it, which left the default instance of a router with a VRF without its window.
func TestStartConsumesTheRecordOnce(t *testing.T) {
	scene := newRetainedScene(t)
	owner, err := storage.RestartMarkerFor(scene.store)
	require.NoError(t, err)
	failure, err := owner.PrepareRestartMarkerTables(time.Now(), map[uint32]uint32{networkinstance.DefaultTableID: 120, 1001: 60}, nil, "")
	require.NoError(t, errors.Join(err, failure))

	r, cfg := scene.restart(t, retainedTree("60", false))
	assert.False(t, cfg.RestartUntil.IsZero())
	deadlines := r.RestartStart().Deadlines()
	assert.Len(t, deadlines, 2)
	assert.True(t, deadlines[1001].Before(deadlines[networkinstance.DefaultTableID]))

	cfg = new(reactor.Config)
	later := reactor.New(cfg)
	readGRMarker(later, scene.store)
	assert.True(t, cfg.RestartUntil.IsZero())
	assert.Empty(t, later.RestartStart().Deadlines())
	assert.False(t, later.RestartStart().RecordValid())
}

// VALIDATES: AC-17 (a), (d), AC-23: the record holds the routes of every route
// table with the instance, the path instance and the table a redirect names, so
// a fresh import takes the place of the stale one.
// PREVENTS: a stale import that stays beside the fresh one because it was put
// back under the number of a BGP best path.
func TestRetainedRoutesNameTheirInstance(t *testing.T) {
	const connected, imported = "192.0.2.0/24", "198.51.100.0/24"
	scene := newRetainedScene(t)
	scene.insert(t, 1001, imported, retainedGateway)
	redirect := locrib.Path{Instance: 3, NextHopTableID: 1001}
	scene.insert(t, 1002, connected, redirect)
	scene.runs(retainedTree("60", false))
	require.NoError(t, prepareGRMarker(retainedCaps(120), scene.store, ""))

	r, _ := scene.restart(t, retainedTree("60", false))
	assert.Empty(t, scene.stale(t, 1001), "a named instance waits for BGP's configuration")
	r.RestartStart().JudgeNamedInstances(func(string) bool { return true })
	require.Contains(t, scene.stale(t, 1001), imported)
	put := scene.stale(t, 1002)[connected]
	assert.Equal(t, uint32(3), put.Instance)
	assert.Equal(t, uint32(1001), put.NextHopTableID)

	scene.insert(t, 1002, connected, redirect)
	assert.Empty(t, scene.stale(t, 1002))
}
