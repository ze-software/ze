// Design: docs/architecture/bfd.md -- the sessions gauge is pushed at each change
// Related: metrics.go -- sessionCounts
// Related: engine/engine.go -- MetricsHook, OnSessionAdded and OnSessionRemoved

package bfd

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/metrics"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// gaugeInstance is a network instance that no other test uses. The counts are
// those of the whole process.
const gaugeInstance = "gauge"

// gaugeSeries answers the value of each series of ze_bfd_sessions in
// gaugeInstance, by state, as a scrape of the endpoint shows it.
func gaugeSeries(t *testing.T, reg *metrics.PrometheusRegistry) map[string]int {
	t.Helper()
	recorder := httptest.NewRecorder()
	reg.Handler().ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	series := make(map[string]int)
	for line := range strings.Lines(recorder.Body.String()) {
		rest, ours := strings.CutPrefix(line, `ze_bfd_sessions{mode="multi-hop",network_instance="`+gaugeInstance+`",state="`)
		if !ours {
			continue
		}
		state, value, _ := strings.Cut(strings.TrimSpace(rest), `"} `)
		count, err := strconv.Atoi(value)
		if err != nil {
			count = -1 // No step wants it, so the failure shows the series.
		}
		series[state] = count
	}
	return series
}

// VALIDATES: spec-vrf-4d AC-4 and R-8 -- a scrape shows the sessions of an
// instance by state after each change: a session made before the registry was
// bound, Up, Down, a second session made and released, the stop of the loop, and
// a release after it. Nothing takes a snapshot before the gauge has its value.
// The snapshot is then compared with it, and a state that no session has any more
// shows 0.
// PREVENTS: a gauge that is right only after somebody entered `show bfd`, and a
// count that drifts from it.
//
// MUTATION: each line below, taken out, turns one step red. publishAll in
// bindMetricsRegistry: "made before the registry". The call of OnSessionAdded in
// createSessionLocked: the same step. The two calls of liveSessions.change in
// OnStateChange: "up". The call of sessionRemovedLocked in removeEntryLocked:
// "released". The one in Loop.Stop: "stopped". The l.metricsHook.Store(nil) of
// Loop.Stop: "released after the stop".
func TestSessionsGaugeFollowsEachChange(t *testing.T) {
	resetMetrics(t)
	nearAddr, farAddr := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.7")
	near, far := transport.Pair(api.MultiHop, nearAddr, farAddr)

	state := newRuntimeState()
	state.linkIndexes = func() (map[string]int, error) { return map[string]int{gaugeInstance: 7}, nil }
	state.newLoop = func(loopKey, string, bool) *engine.Loop { return engine.NewLoop(near, clock.RealClock{}) }
	stop := func() {
		runtimeStateGuard.Lock()
		defer runtimeStateGuard.Unlock()
		state.stopAll()
	}
	t.Cleanup(stop)
	cfg, err := parseSections([]sdk.ConfigSection{{Root: configRoot, Data: `{"bfd":{"enabled":"true","multi-hop-session":{"192.0.2.7":{` +
		`"local":"192.0.2.1","network-instance":"` + gaugeInstance + `"}}}}`}})
	require.NoError(t, err)
	runtimeStateGuard.Lock()
	err = state.applyConfig(cfg)
	loop := state.loops[loopKey{vrf: gaugeInstance, mode: api.MultiHop}]
	runtimeStateGuard.Unlock()
	require.NoError(t, err)
	require.NotNil(t, loop)

	reg := metrics.NewPrometheusRegistry()
	bindMetricsRegistry(reg)

	up, down := packet.StateUp.String(), packet.StateDown.String()
	shows := func(step string, want map[string]int) {
		t.Helper()
		require.Eventually(t, func() bool {
			series := gaugeSeries(t, reg)
			maps.DeleteFunc(series, func(_ string, count int) bool { return count == 0 })
			return maps.Equal(series, want)
		}, 20*time.Second, 10*time.Millisecond, "%s: the gauge never showed %v", step, want)
		listed := make(map[string]int)
		sessions := (&pluginService{state: state}).Snapshot()
		for i := range sessions {
			listed[sessions[i].State]++
		}
		require.Equal(t, want, listed, "%s: show bfd and the gauge disagree", step)
	}

	shows("made before the registry", map[string]int{down: 1})

	// The far end starts to answer.
	farLoop := engine.NewLoop(far, clock.RealClock{})
	require.NoError(t, farLoop.Start())
	t.Cleanup(func() { require.NoError(t, farLoop.Stop()) })
	farEnd, err := farLoop.EnsureSession(api.SessionRequest{
		Peer: nearAddr, Local: farAddr, VRF: gaugeInstance, Mode: api.MultiHop,
		DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000, DetectMult: 3,
	})
	require.NoError(t, err)
	shows("up", map[string]int{up: 1})

	// The far end says that it is administratively down.
	require.NoError(t, farEnd.Shutdown())
	shows("down", map[string]int{down: 1})
	require.Contains(t, gaugeSeries(t, reg), up, "a state that no session has any more shows 0")

	client := func(peer string) api.SessionHandle {
		t.Helper()
		handle, err := loop.EnsureSession(api.SessionRequest{
			Peer: netip.MustParseAddr(peer), Local: nearAddr, VRF: gaugeInstance, Mode: api.MultiHop,
			DesiredMinTxInterval: 50_000, RequiredMinRxInterval: 50_000, DetectMult: 3,
		})
		require.NoError(t, err)
		return handle
	}
	released, kept := client("192.0.2.8"), client("192.0.2.9")
	shows("two more sessions made", map[string]int{down: 3})
	require.NoError(t, loop.ReleaseSession(released))
	shows("released", map[string]int{down: 2})

	stop()
	shows("stopped", map[string]int{})
	require.NoError(t, loop.ReleaseSession(kept))
	shows("released after the stop", map[string]int{})
}
