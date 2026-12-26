// Design: docs/architecture/diagnostics/production-diagnostics.md -- live daemon health and runtime snapshot
// Related: system.go -- querySystemMap and sibling show system handlers
// Related: show.go -- ze-cmd:show-system-diagnostics registration and shared response keys

package show

import (
	"maps"
	"runtime"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/badpacket"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	zeversion "github.com/ze-software/ze/internal/core/version"
	"github.com/ze-software/ze/internal/core/watchdog"
)

// Stated bounds for each list section in a diagnostic snapshot.
const (
	diagnosticsMaxErrors   = 32
	diagnosticsMaxWarnings = 64
	diagnosticsMaxCrashes  = 16
	diagnosticsMaxLogs     = 32
)

// Repeated JSON keys shared across diagnostics sections.
const (
	diagnosticsKeyAvailable  = "available"
	diagnosticsKeyReason     = "reason"
	diagnosticsKeyTotalCount = "total-count"
	diagnosticsKeyTruncated  = "truncated"
	diagnosticsKeyStatus     = "status"
	diagnosticsKeyName       = "name"
	diagnosticsKeyError      = "error"
	diagnosticsKeyErrors     = "errors"
	diagnosticsKeyCrashes    = "crashes"
	diagnosticsKeyWarnings   = "warnings"
	diagnosticsKeyEntries    = "entries"
	diagnosticsKeyTotal      = "total"
	diagnosticsKeyRunning    = "running"
)

// handleShowSystemDiagnostics returns a bounded snapshot of the daemon
// combining build provenance, component health, daemon doctor findings,
// operational report-bus issues, recent crashes, plugin health summary, reload
// state, recent warning/error logs, and process runtime vitals.
func handleShowSystemDiagnostics(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			keyVersion:             diagnosticsVersion(),
			"health":               diagnosticsHealth(),
			"doctor":               diagnosticsDoctor(ctx),
			diagnosticsKeyErrors:   diagnosticsErrors(),
			diagnosticsKeyWarnings: diagnosticsWarnings(),
			diagnosticsKeyCrashes:  diagnosticsCrashes(),
			"plugins":              diagnosticsPlugins(),
			"reload":               diagnosticsReload(ctx),
			"recent-logs":          diagnosticsRecentLogs(),
			"runtime":              diagnosticsRuntime(ctx),
		},
	}, nil
}

// diagnosticsVersion returns structured build and appliance provenance from
// version.BuildIdentity.
func diagnosticsVersion() map[string]any {
	id := zeversion.BuildIdentity()
	out := map[string]any{
		"release":    id.Release,
		"build-date": id.BuildDate,
		"go":         id.Go,
		"os":         id.OS,
		"arch":       id.Arch,
	}
	if id.Commit != "" {
		out["commit"] = id.Commit
	}
	if id.Modified {
		out["modified"] = true
	}
	if id.VCSTime != "" {
		out["vcs-time"] = id.VCSTime
	}
	if id.CGO != "" {
		out["cgo"] = id.CGO
	}
	if id.Image != nil {
		out["image"] = id.Image
	}
	return out
}

// diagnosticsHealth returns the live component health registry snapshot.
func diagnosticsHealth() map[string]any {
	rep := health.Check()
	components := make([]map[string]any, 0, len(rep.Components))
	for i := range rep.Components {
		c := &rep.Components[i]
		entry := map[string]any{
			diagnosticsKeyName:   c.Name,
			diagnosticsKeyStatus: string(c.Status),
		}
		if c.Reason != "" {
			entry[diagnosticsKeyReason] = c.Reason
		}
		components = append(components, entry)
	}
	return map[string]any{
		diagnosticsKeyStatus: string(rep.Status),
		"checked-at":         rep.CheckedAt,
		keyCount:             len(components),
		"components":         components,
	}
}

// diagnosticsDoctor queries `show doctor` over the caller's dispatcher without
// failing the enclosing diagnostics call if the dispatcher or check is unavailable.
func diagnosticsDoctor(ctx *plugindispatch.CommandContext) map[string]any {
	doc, err := querySystemMap(ctx, "show doctor")
	if err != nil {
		return map[string]any{
			diagnosticsKeyAvailable: false,
			diagnosticsKeyError:     err.Error(),
		}
	}
	out := maps.Clone(doc)
	if out == nil {
		out = map[string]any{}
	}
	out[diagnosticsKeyAvailable] = true
	return out
}

// diagnosticsErrors returns the newest diagnosticsMaxErrors error events from the report
// bus alongside total count, truncation flag, and ring overwrite count.
func diagnosticsErrors() map[string]any {
	all := report.Errors(0)
	losses := report.Losses()
	total := len(all)
	capped := all
	if len(capped) > diagnosticsMaxErrors {
		capped = capped[:diagnosticsMaxErrors]
	}
	if capped == nil {
		capped = []report.Issue{}
	}
	return map[string]any{
		diagnosticsKeyErrors:     capped,
		keyCount:                 len(capped),
		diagnosticsKeyTotalCount: total,
		diagnosticsKeyTruncated:  total > len(capped),
		"overwritten":            losses.ErrorsOverwritten,
	}
}

// diagnosticsWarnings returns the newest diagnosticsMaxWarnings active warnings from the
// report bus alongside total count, truncation flag, and eviction count.
func diagnosticsWarnings() map[string]any {
	all := report.Warnings()
	losses := report.Losses()
	total := len(all)
	capped := all
	if len(capped) > diagnosticsMaxWarnings {
		capped = capped[:diagnosticsMaxWarnings]
	}
	if capped == nil {
		capped = []report.Issue{}
	}
	return map[string]any{
		diagnosticsKeyWarnings:   capped,
		keyCount:                 len(capped),
		diagnosticsKeyTotalCount: total,
		diagnosticsKeyTruncated:  total > len(capped),
		"evicted":                losses.WarningsEvicted,
	}
}

// diagnosticsCrashes returns up to diagnosticsMaxCrashes crash artifacts newest-first.
func diagnosticsCrashes() map[string]any {
	all := crashlog.CrashListFields()
	dir := crashlog.CrashDir()
	total := len(all)
	capped := all
	if len(capped) > diagnosticsMaxCrashes {
		capped = capped[:diagnosticsMaxCrashes]
	}
	if capped == nil {
		capped = []map[string]any{}
	}
	out := map[string]any{
		diagnosticsKeyCrashes:    capped,
		keyCount:                 len(capped),
		diagnosticsKeyTotalCount: total,
		diagnosticsKeyTruncated:  total > len(capped),
	}
	if dir != "" {
		out["dir"] = dir
	}
	return out
}

// diagnosticsPlugins summarizes published plugin lifecycle and delivery state,
// expanding only unhealthy or noteworthy plugins to keep payloads bounded.
func diagnosticsPlugins() map[string]any {
	snap, err := pluginserver.PluginDoctorSnapshot()
	if err != nil {
		return map[string]any{
			diagnosticsKeyAvailable: false,
			diagnosticsKeyReason:    err.Error(),
		}
	}

	configured := 0
	running := 0
	down := 0
	disabled := 0
	unhealthy := make([]map[string]any, 0)

	for i := range snap.Plugins {
		p := &snap.Plugins[i]
		if p.Configured {
			configured++
		}
		if p.Running {
			running++
		}
		if p.Down {
			down++
		}
		if p.Disabled {
			disabled++
		}
		if pluginIsUnhealthy(p) {
			unhealthy = append(unhealthy, diagnosticsUnhealthyPluginRow(p))
		}
	}

	out := map[string]any{
		diagnosticsKeyAvailable:    true,
		diagnosticsKeyTotal:        len(snap.Plugins),
		"configured":               configured,
		diagnosticsKeyRunning:      running,
		"down":                     down,
		"disabled":                 disabled,
		"unhealthy":                unhealthy,
		"delivery-disagreements":   len(snap.DeliveryDisagreements),
		"dormant-receptions":       len(snap.DormantReceptions),
		"unbacked-claims":          len(snap.UnbackedClaims),
		"handler-panics":           len(snap.HandlerPanics),
		"handler-panics-truncated": snap.HandlerPanicsTruncated,
	}
	if snap.LastCommittedTransaction != "" {
		out["last-committed-transaction"] = snap.LastCommittedTransaction
	}
	return out
}

// pluginIsUnhealthy reports whether p carries any lifecycle, startup, cleanup,
// enricher, registration, or delivery fault worth surfacing in diagnostics.
func pluginIsUnhealthy(p *pluginserver.PluginDoctorState) bool {
	if !p.Running {
		return true
	}
	if p.Down {
		return true
	}
	if p.Disabled {
		return true
	}
	if p.LastError != "" {
		return true
	}
	if p.CleanupOwed {
		return true
	}
	if len(p.Enrichers) > 0 {
		return true
	}
	return doctorRecordHasProblems(&p.Records)
}

// doctorRecordHasProblems reports whether r records any refusal, dropped
// subscription, failed post-startup, projection error, delivery problem, or
// failed config commit.
func doctorRecordHasProblems(r *process.DoctorRecord) bool {
	if len(r.CommandRefusals) > 0 {
		return true
	}
	if r.CommandRefusalsDropped > 0 {
		return true
	}
	if len(r.SubscriptionDrops) > 0 {
		return true
	}
	if r.SubscriptionDropsDropped > 0 {
		return true
	}
	if r.PostStartup == process.PostStartupUndelivered {
		return true
	}
	if r.PostStartupError != "" {
		return true
	}
	if r.ProjectionError != "" {
		return true
	}
	if r.Delivery.Failures > 0 {
		return true
	}
	if r.Delivery.Slow > 0 {
		return true
	}
	if r.Delivery.BackpressureWaits > 0 {
		return true
	}
	if r.Delivery.LastError != "" {
		return true
	}
	return r.ConfigCommit.Error != ""
}

// diagnosticsUnhealthyPluginRow builds one compact diagnostic entry for an unhealthy
// plugin without copying unbounded per-process lists.
func diagnosticsUnhealthyPluginRow(p *pluginserver.PluginDoctorState) map[string]any {
	row := map[string]any{
		diagnosticsKeyName:    p.Name,
		"configured":          p.Configured,
		diagnosticsKeyRunning: p.Running,
		"down":                p.Down,
		"disabled":            p.Disabled,
	}
	if p.HasProcess {
		row["stage"] = p.Stage.String()
	}
	if p.LastError != "" {
		row["last-error"] = p.LastError
	}
	if p.CleanupOwed {
		row["cleanup-owed"] = true
	}
	if len(p.Enrichers) > 0 {
		row["enricher-failures"] = len(p.Enrichers)
	}
	if p.Records.ProjectionError != "" {
		row["projection-error"] = p.Records.ProjectionError
	}
	if p.Records.Delivery.Failures > 0 {
		row["delivery-failures"] = p.Records.Delivery.Failures
	}
	if p.Records.Delivery.Slow > 0 {
		row["delivery-slow"] = p.Records.Delivery.Slow
	}
	if p.Records.Delivery.BackpressureWaits > 0 {
		row["delivery-backpressure-waits"] = p.Records.Delivery.BackpressureWaits
	}
	if p.Records.ConfigCommit.Error != "" {
		row["config-commit-error"] = p.Records.ConfigCommit.Error
	}
	if len(p.Records.CommandRefusals) > 0 {
		row["command-refusals"] = len(p.Records.CommandRefusals)
	}
	if len(p.Records.SubscriptionDrops) > 0 {
		row["subscription-drops"] = len(p.Records.SubscriptionDrops)
	}
	if p.Records.PostStartupError != "" {
		row["post-startup-error"] = p.Records.PostStartupError
	}
	return row
}

// diagnosticsReload returns the daemon's reload fence status when a server is wired,
// or an explicit unavailable marker offline.
func diagnosticsReload(ctx *plugindispatch.CommandContext) map[string]any {
	if ctx == nil {
		return map[string]any{
			diagnosticsKeyAvailable: false,
			diagnosticsKeyReason:    msgDaemonNotRunning,
		}
	}
	srv, ok := ctx.Server.(*pluginserver.Server)
	if !ok {
		return map[string]any{
			diagnosticsKeyAvailable: false,
			diagnosticsKeyReason:    msgDaemonNotRunning,
		}
	}
	if srv == nil {
		return map[string]any{
			diagnosticsKeyAvailable: false,
			diagnosticsKeyReason:    msgDaemonNotRunning,
		}
	}
	generation, outcome, at, opID := srv.ReloadStatusWithOp()
	lastReloadAt := ""
	if !at.IsZero() {
		lastReloadAt = at.UTC().Format(time.RFC3339)
	}
	out := map[string]any{
		diagnosticsKeyAvailable: true,
		"generation":            generation,
		"last-outcome":          outcome,
		"last-reload-at":        lastReloadAt,
	}
	if opID != "" {
		out["last-operation-id"] = opID
	}
	return out
}

// diagnosticsRecentLogs returns up to diagnosticsMaxLogs newest warn and error entries
// from the global log ring. Info and debug records are excluded.
func diagnosticsRecentLogs() map[string]any {
	ring := slogutil.GlobalLogRing()
	if ring == nil {
		return map[string]any{
			diagnosticsKeyAvailable:  false,
			diagnosticsKeyReason:     "log ring unavailable",
			diagnosticsKeyEntries:    []map[string]any{},
			keyCount:                 0,
			diagnosticsKeyTotalCount: 0,
			diagnosticsKeyTruncated:  false,
		}
	}

	all := ring.Recent(0)
	entries := make([]map[string]any, 0, min(len(all), diagnosticsMaxLogs))
	total := 0
	for i := range all {
		rec := &all[i]
		if !isDiagnosticsLogLevel(rec.Level) {
			continue
		}
		total++
		if len(entries) >= diagnosticsMaxLogs {
			continue
		}
		row := map[string]any{
			keyTimestamp: rec.Timestamp.UTC().Format(time.RFC3339),
			"level":      rec.Level,
			"component":  rec.Component,
			keyMessage:   rec.Message,
		}
		attrs, err := rec.Attributes()
		if err != nil {
			row["attributes-error"] = err.Error()
		} else if len(attrs) > 0 {
			row["attributes"] = attrs
		}
		entries = append(entries, row)
	}
	return map[string]any{
		diagnosticsKeyEntries:    entries,
		keyCount:                 len(entries),
		diagnosticsKeyTotalCount: total,
		diagnosticsKeyTruncated:  total > len(entries),
	}
}

// isDiagnosticsLogLevel reports whether level is warn or error.
func isDiagnosticsLogLevel(level string) bool {
	if strings.EqualFold(level, "warn") {
		return true
	}
	return strings.EqualFold(level, diagnosticsKeyError)
}

// diagnosticsRuntime returns compact Go runtime memory, CPU, goroutine, watchdog,
// and optional reactor uptime statistics.
func diagnosticsRuntime(ctx *plugindispatch.CommandContext) map[string]any {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	st := watchdog.Status()
	hungCount := 0
	if ctx != nil {
		if srv, ok := ctx.Server.(*pluginserver.Server); ok && srv != nil {
			hungCount = srv.HungHandlerCount()
		}
	}
	out := map[string]any{
		keyNumGoroutines:     runtime.NumGoroutine(),
		keyNumCPU:            runtime.NumCPU(),
		keyMaxProcs:          runtime.GOMAXPROCS(0),
		keyHeapAlloc:         m.HeapAlloc,
		keyHeapInUse:         m.HeapInuse,
		keySys:               m.Sys,
		keyNumGC:             m.NumGC,
		"watchdog-running":   st.Running,
		keyStallCount:        st.StallCount,
		"hung-handler-count": hungCount,
		"bad-packet-count":   badpacket.Count(),
	}
	if ctx == nil {
		return out
	}
	r := ctx.Reactor()
	if r == nil {
		return out
	}
	stats := r.Stats()
	out["start-time"] = stats.StartTime.Format(time.RFC3339)
	out["uptime"] = stats.Uptime.Truncate(time.Second).String()
	return out
}
