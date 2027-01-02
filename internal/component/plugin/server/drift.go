// Design: docs/architecture/diagnostics/production-diagnostics.md -- daemon drift-check RPC fan-out across internal and forked plugins.
// Related: ../stage1/stage1_checks.go -- Stage 1 drift-subsystems validation.
// Related: server.go -- StartWithContext registers remote collector/lister; Stop unregisters.

package server

import (
	"context"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// registerPluginDriftSubsystems atomically claims the Stage 1 validated
// drift-subsystems for proc, pruning retired or stopped processes first and
// refusing any subsystem already owned by another live plugin. Keying by
// *process.Process ensures stopped or restarted generations never shadow live
// plugins. Safe for concurrent use.
func (s *Server) registerPluginDriftSubsystems(proc *process.Process, subsystems []string) error {
	return s.registerPluginDriftSubsystemsWithManual(proc, subsystems, nil)
}

// registerPluginDriftSubsystemsWithManual atomically claims the Stage 1
// validated drift-subsystems and optional manual-only impact reasons for proc.
func (s *Server) registerPluginDriftSubsystemsWithManual(proc *process.Process, subsystems []string, manual map[string]string) error {
	if s == nil {
		return nil
	}
	if proc == nil {
		return nil
	}
	var liveSet map[*process.Process]struct{}
	if pm := s.procManager.Load(); pm != nil {
		procs := pm.AllProcesses()
		liveSet = make(map[*process.Process]struct{}, len(procs))
		for _, p := range procs {
			if p.Running() {
				liveSet[p] = struct{}{}
			}
		}
	}

	if err := s.drift.register(proc, subsystems, manual, liveSet); err != nil {
		return err
	}
	s.drift.remember(proc.Name(), subsystems, s.driftConfiguredPlugins())
	return nil
}

// driftConfiguredPlugins answers the names of the plugins that the configuration
// holds, whether they run or not. A reload that is refused can take a plugin that
// was down out of the configured set and put it back (restoreHeldDown), so a plugin
// in that record counts too. The record is read first: a plugin goes back into the
// configured set before it leaves the record. Safe for concurrent use.
func (s *Server) driftConfiguredPlugins() map[string]struct{} {
	configured := s.removals.heldDownNames()
	if pm := s.procManager.Load(); pm != nil {
		for _, name := range pm.ConfiguredNames() {
			configured[name] = struct{}{}
		}
	}
	return configured
}

// listConfiguredDriftSubsystems returns the sorted unique names of the dataplanes
// that exist: each one that a configured plugin declared in its last Stage 1. Its
// plugin may run, restart, or have failed for good, so this says nothing about whom
// a check can ask (listPluginDriftSubsystems). Registered with
// drift.RegisterConfiguredLister on Server.StartWithContext. Safe for concurrent use.
func (s *Server) listConfiguredDriftSubsystems() []string {
	if s == nil {
		return nil
	}
	return s.drift.declaredBy(s.driftConfiguredPlugins())
}

// registerDriftSeams gives the drift package the plugin side of the dataplane
// checks. The caller MUST call every function it returns when the server stops.
func (s *Server) registerDriftSeams() []func() {
	return []func(){
		drift.RegisterRemoteCollector(s.collectPluginDrift),
		drift.RegisterRemoteLister(s.listPluginDriftSubsystems),
		drift.RegisterConfiguredLister(s.listConfiguredDriftSubsystems),
		s.clearPluginDriftSubsystems,
	}
}

// unregisterPluginDriftSubsystems removes proc's drift-subsystem claims on
// startup rollback, plugin removal, or restart, and wakes the drift monitor. The
// dataplanes stay declared under the plugin's name for as long as it is configured
// (listConfiguredDriftSubsystems). Safe for concurrent use.
func (s *Server) unregisterPluginDriftSubsystems(proc *process.Process) {
	if s == nil {
		return
	}
	if proc == nil {
		return
	}
	s.drift.unregister(proc)
	drift.DeclarationsChanged()
}

func (s *Server) clearPluginDriftSubsystems() {
	if s == nil {
		return
	}
	s.drift.clear()
}

type driftTarget struct {
	pluginName   string
	subsystem    string
	manualReason string
	proc         *process.Process
}

// snapshotDriftTargets collects running (StageRunning) plugin processes matching
// subsystem (or all when subsystem == "") while pruning retired process keys
// against all live slots (so a handshaking plugin's Stage 1 declaration is kept
// without receiving drift probes before StageRunning). Releases drift.mu before
// returning so callers never hold locks across RPCs.
func (s *Server) snapshotDriftTargets(subsystem string) []driftTarget {
	if s == nil {
		return nil
	}
	pm := s.procManager.Load()
	if pm == nil {
		return nil
	}
	allProcs := pm.AllProcesses()
	runningProcs := pm.RunningProcesses()
	liveSet := make(map[*process.Process]struct{}, len(allProcs))
	for _, proc := range allProcs {
		liveSet[proc] = struct{}{}
	}

	return s.drift.snapshotTargets(liveSet, runningProcs, subsystem)
}

// listPluginDriftSubsystems returns sorted unique drift subsystem names
// declared by live running plugins. Registered with drift.RegisterRemoteLister
// on Server.StartWithContext. Safe for concurrent use.
func (s *Server) listPluginDriftSubsystems() []string {
	targets := s.snapshotDriftTargets("")
	if len(targets) == 0 {
		return nil
	}
	names := make([]string, 0, len(targets))
	for _, t := range targets {
		names = append(names, t.subsystem)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// collectPluginDrift fans out ze-plugin-callback:drift-check to live running
// plugins whose declared drift subsystems match subsystem (or all when empty).
// Works identically across DirectBridge (internal) and MuxConn (forked).
// Registered with drift.RegisterRemoteCollector on Server.StartWithContext.
// Safe for concurrent use.
func (s *Server) collectPluginDrift(ctx context.Context, subsystem string) []drift.Report {
	return s.collectPluginDriftWithin(ctx, subsystem, drift.CheckTimeout)
}

// collectPluginDriftWithin is collectPluginDrift with the limit of one check given,
// so that a test does not wait for the real one.
//
// A plugin that did not answer one check within limit is not asked again in this
// call. It answers one request at a time, so each further one would wait for the
// same handler and take the time of the other plugins. When ctx ends first, no
// plugin is blamed: queryPluginDrift gives each check that is left that reason.
func (s *Server) collectPluginDriftWithin(ctx context.Context, subsystem string, limit time.Duration) []drift.Report {
	if ctx == nil {
		ctx = context.Background()
	}
	targets := s.snapshotDriftTargets(subsystem)
	if len(targets) == 0 {
		return nil
	}
	reports := make([]drift.Report, 0, len(targets))
	silent := make(map[*process.Process]struct{})
	for _, target := range targets {
		if subsystem == "" {
			if target.manualReason != "" {
				reports = append(reports, manualDriftReport(target.subsystem, target.manualReason))
				continue
			}
		}
		if _, found := silent[target.proc]; found {
			reports = append(reports, driftErrorReport(target.subsystem,
				"not checked, because the plugin did not answer an earlier check in time"))
			continue
		}
		report, hung := queryPluginDrift(ctx, target, limit)
		if hung {
			silent[target.proc] = struct{}{}
		}
		reports = append(reports, report)
	}
	return reports
}

func manualDriftReport(subsystem, reason string) drift.Report {
	var tb textbuf.Buffer
	tb.Str("manual check only (").Str(reason).
		Str("); run 'ze show system drift | limit subsystem ").Str(subsystem).
		Str("' to check on demand")
	return drift.Report{
		Subsystem: subsystem,
		Status:    drift.StatusUnavailable,
		Findings:  []drift.Finding{},
		Error:     tb.String(),
	}
}

// queryPluginDrift asks one plugin for one check, for limit or what is left of ctx.
// hung is true only when the plugin had the whole limit and did not answer. It is
// false when ctx ended first: the plugin was not asked, or had less than the limit.
func queryPluginDrift(ctx context.Context, target driftTarget, limit time.Duration) (report drift.Report, hung bool) {
	// A plugin in a process of its own runs each request it is sent, so one that
	// nobody will wait for is not sent.
	if ctx.Err() != nil {
		return driftErrorReport(target.subsystem, "not checked, because the time for all the checks ran out"), false
	}
	conn := target.proc.Conn()
	if conn == nil {
		return driftErrorReport(target.subsystem, dispatch.ErrPluginConnectionClosed.Error()), false
	}
	subCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	out, err := conn.SendDriftCheck(subCtx, target.subsystem)
	// refuse-by-default: guards collectPluginDriftWithin -- each report here has StatusError, and hung false only lets it ask the plugin again
	if err != nil {
		if subCtx.Err() == nil {
			return driftErrorReport(target.subsystem, err.Error()), false
		}
		if ctx.Err() != nil {
			return driftErrorReport(target.subsystem, "the time for all the checks ran out before the plugin answered"), false
		}
		var tb textbuf.Buffer
		tb.Str("the plugin did not answer within ").Str(limit.String())
		return driftErrorReport(target.subsystem, tb.String()), true
	}
	if out == nil {
		return driftErrorReport(target.subsystem, "drift-check returned no output"), false
	}
	return driftReportFromRPC(target.subsystem, out), false
}

func driftErrorReport(subsystem, errMsg string) drift.Report {
	return drift.Report{
		Subsystem: subsystem,
		Status:    drift.StatusError,
		Findings:  []drift.Finding{},
		Error:     errMsg,
	}
}

// driftReportFromRPC answers the report of subsystem, which is the name that the
// plugin was asked for. The name in out is not read: a faulty plugin could write
// another one there, and its answer would then replace that of another dataplane.
func driftReportFromRPC(subsystem string, out *rpc.DriftCheckOutput) drift.Report {
	status := drift.Status(out.Status)
	errMsg := out.Error
	if status == "" {
		status = drift.StatusError
		if errMsg == "" {
			errMsg = "drift-check returned empty status"
		}
	}
	truncated := out.Truncated
	rawFindings := out.Findings
	if len(rawFindings) > drift.MaxFindingsPerSubsystem {
		rawFindings = rawFindings[:drift.MaxFindingsPerSubsystem]
		truncated = true
	}
	findings := make([]drift.Finding, len(rawFindings))
	for i, f := range rawFindings {
		findings[i] = drift.Finding{
			Subject:  f.Subject,
			Kind:     drift.Kind(f.Kind),
			Expected: f.Expected,
			Actual:   f.Actual,
			Detail:   f.Detail,
		}
	}
	return drift.Report{
		Subsystem: subsystem,
		Status:    status,
		Checked:   out.Checked,
		Drifted:   out.Drifted,
		Truncated: truncated,
		Findings:  findings,
		Error:     errMsg,
	}
}
