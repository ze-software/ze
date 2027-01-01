// Design: docs/architecture/diagnostics/production-diagnostics.md -- the series of a dataplane that a plugin declares
// Related: startup.go -- engineStartupSink.onRunning, which tells the monitor that a plugin is listed
// Related: drift.go -- unregisterPluginDriftSubsystems, which tells it that one is gone

package server

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestDriftMonitorLearnsOfAPlugin starts a plugin that declares a dataplane, under
// a monitor whose first sweep is an hour away, and then withdraws its declaration.
//
// VALIDATES: the dataplane has its state as soon as the plugin runs, and the
// monitor reads the declared names again when the declaration is withdrawn.
// PREVENTS: a dataplane without metrics until the first sweep.
// Red when: onRunning does not call drift.DeclarationsChanged (the state never
// comes), or unregisterPluginDriftSubsystems does not (the last wait ends).
func TestDriftMonitorLearnsOfAPlugin(t *testing.T) {
	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.StartWithContext(t.Context()))
	t.Cleanup(s.Stop)

	saved, _ := drift.Interval()
	t.Cleanup(func() {
		drift.Stop()
		drift.SetInterval(saved)
		drift.SetMetricsRegistry(nil)
	})
	reg := metrics.NewPrometheusRegistry()
	drift.SetMetricsRegistry(reg)
	drift.SetInterval(time.Hour)
	drift.Start()

	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() {
		_ = engineSide.Close()
		_ = pluginSide.Close()
	})
	proc := process.NewProcess(plugin.PluginConfig{Name: "declared-dp-plugin", Internal: false})
	markProcessRunning(t, proc)
	proc.SetConn(muxPluginConn(t, engineSide))
	pm := process.NewProcessManager(nil)
	require.NoError(t, pm.Add(proc.Name(), proc))
	s.procManager.Store(pm)

	p := sdk.NewWithConn("declared-dp-plugin", pluginSide)
	p.OnDriftCheck(func(subsystem string) (rpc.DriftCheckOutput, error) {
		return rpc.DriftCheckOutput{Subsystem: subsystem, Status: string(drift.StatusClean)}, nil
	})
	runCtx, cancelRun := context.WithCancel(t.Context())
	defer cancelRun()
	pluginErrCh := make(chan error, 1)
	go runSDKPluginForDriftTest(runCtx, p, &sdk.Registration{DriftSubsystems: []string{"declared-dp"}}, pluginErrCh)

	handshakeCtx, cancelHandshake := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelHandshake()
	handshakeErrCh := make(chan error, 1)
	go runHandshakeForDriftTest(handshakeCtx, &engineStartupSink{s: s, proc: proc, startup: handshakeCtx}, handshakeErrCh)
	require.NoError(t, <-handshakeErrCh)

	const notChecked = `ze_dataplane_state{about="drift",dataplane="declared-dp",state="not-checked"} 1` + "\n"
	require.Eventually(t, func() bool {
		rec := httptest.NewRecorder()
		reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
		return strings.Contains(rec.Body.String(), notChecked)
	}, 10*time.Second, 10*time.Millisecond, "a running plugin's dataplane must have its state before any check")

	// This lister takes the place of the server's own, to count how often the
	// monitor reads the declared names.
	var reads atomic.Int64
	t.Cleanup(drift.RegisterRemoteLister(func() []string {
		reads.Add(1)
		return nil
	}))
	before := reads.Load()
	s.unregisterPluginDriftSubsystems(proc)
	require.Eventually(t, func() bool { return reads.Load() > before },
		10*time.Second, 10*time.Millisecond, "the monitor must read the declared names when a declaration is withdrawn")

	cancelRun()
	_ = engineSide.Close()
	_ = pluginSide.Close()
	require.NoError(t, <-pluginErrCh)
}
