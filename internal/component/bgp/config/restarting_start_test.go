// Design: docs/architecture/storage-backends.md -- a start after any end of BGP is a restarting one
// Related: register.go -- prepareGRMarker, reserveGRMarker
// Related: loader.go -- readGRMarker
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the Restart State bit

package bgpconfig

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	restartStateFile  = "database.gr-state"
	restartStageFile  = "database.gr-stage"
	restartRoutesFile = "database.gr-routes"

	// The mode byte of the record, and its value for a planned restart
	// (docs/architecture/storage-backends.md, the ZGR3 layout).
	restartModeOffset  = 4
	restartModePlanned = 1
)

// moveTo makes a new database the one the scene runs on: another router, or the
// same one before its first start.
func (s *retainedScene) moveTo(t *testing.T) {
	t.Helper()
	require.NoError(t, s.store.Close())
	s.dir = t.TempDir()
	store, err := storage.Create(s.dir)
	require.NoError(t, err)
	s.store = store
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-14 (a) to (i): the start
// after any end of a BGP that ran with graceful restart owes the Restart State
// bit, and has no window for the Forwarding State bit. A first start, another
// router and a run whose record could not be created do not owe it. The bytes of
// the OPEN are TestRestartStateBitEndsAtFirstEstablished (bgp/reactor).
// PREVENTS: a crash or SIGTERM that the next OPEN hides, and a first start that
// claims a restart.
func TestCutOffRunMakesARestartingStart(t *testing.T) {
	const prefix = "198.51.100.0/24"
	for _, tc := range []struct {
		name       string
		between    func(t *testing.T, scene *retainedScene)
		restarting bool
		reports    int
	}{
		// No end but a planned restart writes to the store, so these five leave the
		// same record: kill -9, a crash, a stop cut off, SIGTERM, request shutdown.
		{name: "a to e: the run ends with no word to the store", restarting: true, between: func(*testing.T, *retainedScene) {}},
		{name: "a after a planned restart was used", restarting: true, between: func(t *testing.T, s *retainedScene) {
			t.Helper()
			require.NoError(t, prepareGRMarker(retainedCaps(120), s.store, ""))
			r, cfg := s.restart(t, retainedTree("60", false))
			require.True(t, r.RestartingStart())
			require.False(t, cfg.RestartUntil.IsZero())
			reserveGRMarker(retainedCaps(120), s.store)
		}},
		{name: "f: the first start ever", between: func(t *testing.T, s *retainedScene) {
			t.Helper()
			s.moveTo(t)
		}},
		{name: "g: the files copied to another router", reports: 1, between: func(t *testing.T, s *retainedScene) {
			t.Helper()
			from := s.dir
			s.moveTo(t)
			for _, name := range []string{restartStateFile, restartStageFile} {
				raw, err := os.ReadFile(filepath.Join(from, name))
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(filepath.Join(s.dir, name), raw, 0o600))
			}
		}},
		{name: "h: the pair could not be created", between: func(t *testing.T, s *retainedScene) {
			t.Helper()
			s.moveTo(t)
			inTheWay := filepath.Join(s.dir, restartStateFile)
			require.NoError(t, os.MkdirAll(filepath.Join(inTheWay, "child"), 0o700))
			reserveGRMarker(retainedCaps(120), s.store)
			fixes := 0
			for _, issue := range report.Warnings() {
				if issue.Code == reactor.CodeDoctorBGPGRMarker {
					fixes++
					assert.Equal(t, "ze request plugin restart bgp-gr", issue.Fix)
				}
			}
			assert.Equal(t, 1, fixes, "the failed reservation is reported")
			require.NoError(t, os.RemoveAll(inTheWay))
		}},
		{name: "i: the consumption cannot be saved", restarting: true, reports: 1, between: func(t *testing.T, s *retainedScene) {
			t.Helper()
			require.NoError(t, prepareGRMarker(retainedCaps(120), s.store, ""))
			require.FileExists(t, filepath.Join(s.dir, restartRoutesFile))
			require.NoError(t, os.Remove(filepath.Join(s.dir, restartStageFile)))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scene := newRetainedScene(t)
			scene.insert(t, networkinstance.DefaultTableID, prefix, retainedGateway)
			scene.runs(retainedTree("60", false))
			tc.between(t, scene)

			r, cfg := scene.restart(t, retainedTree("60", false))
			assert.Equal(t, tc.restarting, r.RestartingStart())
			assert.True(t, cfg.RestartUntil.IsZero(), "only a planned restart has a window")
			assert.False(t, cfg.ForwardingPreserved)
			assert.False(t, r.RestartStart().RecordValid())
			assert.Empty(t, scene.stale(t, networkinstance.DefaultTableID))
			assert.Equal(t, tc.reports, retainedReports())
			assert.NoFileExists(t, filepath.Join(scene.dir, restartRoutesFile))
		})
	}
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-13: a planned restart is
// recorded whenever a peer declares graceful restart, whatever its Restart Time,
// and the next start is a restarting one. The window is the longest
// sum of the Restart Time and the Long-Lived Stale Time of one family of one peer.
// With no such peer nothing is written and the restart is accepted.
// PREVENTS: `request restart` that closes every session in silence and then opens
// them with the Restart State bit clear, because no peer has a Restart Time.
func TestRestartStateBitOwedWithoutRestartTime(t *testing.T) {
	gr := func(seconds byte) plugin.InjectedCapability {
		return plugin.InjectedCapability{Code: 64, Value: []byte{0, seconds}, Plugin: "bgp-gr"}
	}
	longLived := plugin.InjectedCapability{Code: 71, Value: []byte{0, 1, 1, 0x00, 0, 14, 16}, Plugin: "bgp-gr"}
	for _, tc := range []struct {
		name   string
		caps   []plugin.InjectedCapability
		window bool
	}{
		{"long-lived alone", []plugin.InjectedCapability{gr(0), longLived}, true},
		{"an empty graceful-restart block", []plugin.InjectedCapability{gr(0)}, false},
		{"one peer with a Restart Time and one without", []plugin.InjectedCapability{gr(0), gr(30)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scene := newRetainedScene(t)
			scene.runs(retainedTree("60", false))
			require.NoError(t, prepareGRMarker(tc.caps, scene.store, ""))
			raw, err := os.ReadFile(filepath.Join(scene.dir, restartStateFile))
			require.NoError(t, err)
			assert.Equal(t, byte(restartModePlanned), raw[restartModeOffset], "the restart is recorded as a planned one")
			if tc.window {
				assert.FileExists(t, filepath.Join(scene.dir, restartRoutesFile))
			} else {
				assert.NoFileExists(t, filepath.Join(scene.dir, restartRoutesFile))
			}

			r, cfg := scene.restart(t, retainedTree("60", false))
			assert.True(t, r.RestartingStart())
			assert.Equal(t, tc.window, !cfg.RestartUntil.IsZero())
			assert.Empty(t, scene.stale(t, networkinstance.DefaultTableID))
		})
	}

	t.Run("no peer declares graceful restart", func(t *testing.T) {
		scene := newRetainedScene(t)
		scene.moveTo(t)
		scene.runs(retainedTree("60", false))
		require.NoError(t, prepareGRMarker([]plugin.InjectedCapability{{Code: 65, Value: []byte{0, 0, 0, 1}, Plugin: "other"}}, scene.store, ""))
		assert.NoFileExists(t, filepath.Join(scene.dir, restartStateFile))
	})
}

// Goal: the log denies preserved forwarding for all peers only when that is true in
// every network instance, and else for the default instance alone.
// Method: start after a planned restart whose windows cover no instance, the named one
// alone, or the default one, and read what graceful restart logs.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, what the log says of the
// Forwarding State bit.
// PREVENTS: a router with graceful restart only in a VRF whose log denies the
// preserved forwarding that the peers in the VRF are told of.
func TestRestartLineSpeaksForTheInstancesWithNoWindow(t *testing.T) {
	const (
		all         = "until its session is back, and that no forwarding state was preserved"
		defaultOnly = "Those in the default network instance are also told that no forwarding state was preserved there"
		found       = "GR restart marker found"
	)
	for _, tc := range []struct {
		name    string
		windows map[uint32]uint32
		want    string
	}{
		{name: "no window", want: all},
		{name: "a window in a named instance alone", windows: map[uint32]uint32{1001: 60}, want: defaultOnly},
		{name: "a window in the default instance", windows: map[uint32]uint32{networkinstance.DefaultTableID: 60}, want: found},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scene := newRetainedScene(t)
			owner, err := storage.RestartMarkerFor(scene.store)
			require.NoError(t, err)
			failure, err := owner.PrepareRestartMarkerTables(time.Now(), tc.windows, nil, "")
			require.NoError(t, errors.Join(err, failure))
			var sink bytes.Buffer
			previous := restartLogger
			restartLogger = func() *slog.Logger { return slog.New(slog.NewTextHandler(&sink, nil)) }
			t.Cleanup(func() { restartLogger = previous })

			r, _ := scene.restart(t, retainedTree("60", false))
			require.True(t, r.RestartingStart())
			require.Len(t, r.RestartStart().Deadlines(), len(tc.windows))
			for _, line := range []string{all, defaultOnly, found} {
				assert.Equal(t, line == tc.want, strings.Contains(sink.String(), line), "%q in %s", line, sink.String())
			}
		})
	}
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-15 (e): BGP removed and
// added again in one run of the daemon is a restarting start with no grant, and
// puts nothing back. The first BGP of the run keeps what the start hook found.
// PREVENTS: a second BGP that tells its peers nothing restarted, or that uses the
// permission of the first one again.
func TestSecondBGPStartAsksTheStorageOwner(t *testing.T) {
	second := func(scene *retainedScene) (*reactor.Reactor, *reactor.Config) {
		cfg := new(reactor.Config)
		r := reactor.New(cfg)
		readGRMarker(r, scene.store)
		return r, cfg
	}
	t.Run("after a planned restart", func(t *testing.T) {
		scene := newRetainedScene(t)
		scene.insert(t, networkinstance.DefaultTableID, "198.51.100.0/24", retainedGateway)
		scene.runs(retainedTree("60", false))
		require.NoError(t, prepareGRMarker(retainedCaps(120), scene.store, ""))
		first, cfg := scene.restart(t, retainedTree("60", false))
		require.True(t, first.RestartingStart())
		require.False(t, cfg.RestartUntil.IsZero())
		require.Len(t, scene.stale(t, networkinstance.DefaultTableID), 1)
		scene.clearRoutes()

		later, cfg := second(scene)
		assert.True(t, later.RestartingStart())
		assert.True(t, cfg.RestartUntil.IsZero())
		assert.False(t, cfg.ForwardingPreserved)
		assert.False(t, later.RestartStart().RecordValid())
		assert.Empty(t, scene.stale(t, networkinstance.DefaultTableID))
	})
	t.Run("in the first run ever", func(t *testing.T) {
		scene := newRetainedScene(t)
		scene.moveTo(t)
		first, _ := scene.restart(t, retainedTree("60", false))
		require.False(t, first.RestartingStart())
		reserveGRMarker(retainedCaps(120), scene.store)
		assert.False(t, first.RestartingStart(), "the reservation of this run says nothing about the last one")

		later, _ := second(scene)
		assert.True(t, later.RestartingStart())
	})
}
