// Design: docs/architecture/storage-backends.md -- the routes BGP retains across a planned restart
// Related: register.go -- prepareGRMarker, recordRunningRoutes
// Related: retained_routes_test.go -- retainedScene, one router over a planned restart
// RFC 4724 Section 4.1 -- see standards/rfc/short/rfc4724.md

package bgpconfig

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// VALIDATES: AC-5, AC-8 (c), AC-16 (a), (e): a planned stop records the BGP
// winners the forwarding plane holds, under the configuration that runs at the
// stop. A failure to record is reported and the restart goes on.
// PREVENTS: a record for a stop that flushes the kernel, a record of a route the
// kernel never had, and a restart refused for the routes.
// RFC requirement: RFC4724-4.1-1 positive -- a planned stop records the BGP route that the forwarding plane, a test double that says it keeps its routes, holds, and the start after it has that route in the Loc-RIB as a stale candidate.
// RFC requirement: RFC4724-4.1-1 negative -- a BGP route that the forwarding plane, a test double, says at the planned stop it does not hold is not recorded, and the start after it does not have that route in the Loc-RIB as a stale candidate.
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
