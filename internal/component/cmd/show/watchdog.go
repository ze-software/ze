// Design: docs/architecture/diagnostics/production-diagnostics.md -- show system watchdog handler
// Related: show.go -- ze-cmd:show-system-watchdog registration
// Related: diagnostics.go -- watchdog summary counts in show system diagnostics

package show

import (
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/watchdog"
)

// handleShowSystemWatchdog returns the live daemon liveness watchdog snapshot
// alongside active/recent hung command handlers under leaf locks only.
func handleShowSystemWatchdog(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	st := watchdog.Status()

	hung := []plugindispatch.HungHandlerRecord{}
	if ctx != nil {
		if srv, ok := ctx.Server.(*pluginserver.Server); ok && srv != nil {
			if records := srv.HungHandlers(); records != nil {
				hung = records
			}
		}
	}

	probes := st.Probes
	if probes == nil {
		probes = []watchdog.ProbeState{}
	}
	stalls := st.RecentStalls
	if stalls == nil {
		stalls = []watchdog.StallRecord{}
	}

	data := plugin.Map{
		diagnosticsKeyRunning: st.Running,
		"interval-ms":         st.IntervalMS,
		"stall-threshold-ms":  st.StallThresholdMS,
		"ticks":               st.Ticks,
		keyStallCount:         st.StallCount,
		"probes":              probes,
		"hung-handlers":       hung,
		"recent-stalls":       stalls,
	}
	if !st.LastTickAt.IsZero() {
		data["last-tick-at"] = st.LastTickAt.UTC().Format(time.RFC3339)
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   data,
	}, nil
}
