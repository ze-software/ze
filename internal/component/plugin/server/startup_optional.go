// Design: docs/architecture/api/process-protocol.md -- tier-ordered startup, and the plugin only an optional dependency loads
// Overview: startup.go -- runPluginPhaseWithin, which runs the handshakes this file sorts
// Related: startup_failure.go -- the error a failed handshake reports
// Related: failure_policy.go -- stopDaemonOnStartupFailure, which still answers for the plugin's own declaration
// Related: startup_api_count.go -- the reactor's API readiness share a plugin left out gives back
// Related: autoload_reasons.go -- the recorded reasons the required roots are read from

package server

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// optionalLeftOut is a boot plugin ze left out of its start (dropOptionalStartup):
// its process label, the plugin whose edge loaded it (or words saying the
// record of it is gone), and why it did not start.
type optionalLeftOut struct {
	name         string
	registration string
	loadedBy     string
	cause        error
}

// leftOutRegistrations answers the registration names of the plugins earlier
// boot phases left out, so a later boot phase never selects one of them again
// (resolveAutoLoadWithReasons: its loaded mark is gone, and a second start
// would add an API share the ledger already settled), and never starts an
// optional-only plugin whose hard dependency one of them was. A required
// plugin of a later phase never reaches one: requiredRoots counts every
// phase's roots, so only an optional edge does.
func (s *Server) leftOutRegistrations() map[string]bool {
	dropped := make(map[string]bool, len(s.optionalLeftOut))
	for _, left := range s.optionalLeftOut {
		dropped[left.registration] = true
	}
	return dropped
}

// optionalOnlyStartups answers the process labels of the boot phase's plugins
// that run only because an optional dependency edge pulled them, directly or
// as a hard dependency of such a plugin. Ze starts without such a plugin when
// it fails: its owner declared it can run without it
// (registry.Registration.OptionalDependencies), and the operator wrote nothing
// that names it (plan/records/ruling-optional-plugin-boot-failure.md).
//
// The rest of the phase is required, and its failure still fails the tier and
// the start (DESIGN-HISTORY.md, Plugin system, "ANY plugin failure aborts the
// whole startup tier"): every root requiredRoots answers, and what a required
// plugin reaches through a hard dependency or through a single provider need
// the config holds. An external program has no registration and is required.
//
// It answers nil outside the boot phases: a reload whose config cannot be
// served stays refused as a whole, and a recovery restores what ran.
func (s *Server) optionalOnlyStartups(ctx context.Context, plugins []plugin.PluginConfig, selected configureConfig) map[string]bool {
	if reloadOwnsStartup(ctx) {
		return nil
	}
	if selected.recovering {
		return nil
	}
	if s.startupComplete() {
		return nil
	}
	if s.config == nil {
		return nil
	}

	required := requiredClosure(s.requiredRoots(plugins), s.config.ConfigNeedHolds)
	optional := make(map[string]bool)
	for _, cfg := range plugins {
		reg := registryRow(cfg)
		if reg == nil {
			continue
		}
		if required[reg.Name] {
			continue
		}
		optional[cfg.Name] = true
	}
	return optional
}

// requiredRoots answers the registration names the boot config requires by
// itself, in this phase or another, read from what boot recorded rather than
// inferred again from the config:
//
//   - every endpoint the operator wrote (a `bus` block or `--plugin`), the one
//     fact plugin.PluginConfig.Implied holds;
//   - every plugin recorded for a reason the config states (a config section,
//     a family, a held ConfigNeed, a data-plane writer: configReasonNames);
//   - the family plugins phase 3 will record. Phase 3 records its reasons only
//     when it runs, after the explicit plugins claimed their families, so the
//     earlier phases ask the producer of those reasons
//     (unclaimedFamilyPluginsWithReasons). Before phase 2 it answers every
//     configured family's plugin, a superset, which keeps more plugins
//     required, never fewer;
//   - every plugin of plugins whose reason boot did not record.
//
// refuse-by-default: guards optionalOnlyStartups -- a plugin ze cannot say an
// optional edge alone loads is required, so its failure still fails the start.
func (s *Server) requiredRoots(plugins []plugin.PluginConfig) []string {
	var roots []string
	for _, p := range s.config.Plugins {
		if p.Implied {
			continue
		}
		roots = append(roots, p.Name)
		if id := p.CompiledIdentity(); id != "" {
			roots = append(roots, id)
		}
	}
	roots = append(roots, s.configReasonNames()...)
	families, _ := s.unclaimedFamilyPluginsWithReasons()
	roots = append(roots, families...)
	for _, cfg := range plugins {
		if _, recorded := s.AutoLoadReasonFor(cfg.Name); recorded {
			continue
		}
		roots = append(roots, startupRegistrationNameFor(cfg))
	}
	return roots
}

// requiredClosure answers roots with every plugin they reach through a hard
// dependency, or through a single provider need that holds. An unconditional
// optional edge is never followed: it is the edge whose target the owner can
// run without. A nil needHolds cannot say a need is off, so every single
// provider need is followed, which keeps the provider required.
//
// The walk is bounded by the registry: each name is expanded once.
func requiredClosure(roots []string, needHolds registry.NeedHolds) map[string]bool {
	required := make(map[string]bool)
	queue := append([]string(nil), roots...)
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if required[name] {
			continue
		}
		required[name] = true
		reg := registry.Lookup(name)
		if reg == nil {
			continue
		}
		queue = append(queue, reg.Dependencies...)
		for _, need := range reg.ConfigNeeds {
			if !need.PullsProvider() {
				continue
			}
			if needHolds != nil {
				if !needHolds(reg.Name, need) {
					continue
				}
			}
			queue = append(queue, need.Providers[0])
		}
	}
	return required
}

// splitOptionalStartups answers the tier's required processes and its
// optional-only ones (optionalOnlyStartups), each in tier order.
func splitOptionalStartups(procs []*process.Process, optionalOnly map[string]bool) (required, optional []*process.Process) {
	for _, proc := range procs {
		if optionalOnly[proc.Name()] {
			optional = append(optional, proc)
			continue
		}
		required = append(required, proc)
	}
	return required, optional
}

// droppedHardDependency answers the first hard dependency of proc that the
// phase left out (dropped holds registration names), or "" when none.
func droppedHardDependency(proc *process.Process, dropped map[string]bool) string {
	reg := registryRow(proc.Config())
	if reg == nil {
		return ""
	}
	for _, dep := range reg.Dependencies {
		if dropped[dep] {
			return dep
		}
	}
	return ""
}

// startupRegistrationName is the compiled registration proc runs, the name a
// hard dependency names, or its process label for an external program.
func startupRegistrationName(proc *process.Process) string {
	return startupRegistrationNameFor(proc.Config())
}

// startupRegistrationNameFor is startupRegistrationName for a config.
func startupRegistrationNameFor(cfg plugin.PluginConfig) string {
	if reg := registryRow(cfg); reg != nil {
		return reg.Name
	}
	return cfg.Name
}

// dropOptionalStartup leaves out an optional-only plugin whose start failed
// (cause), during its handshake or in the ready work after it: it is rolled
// back and recorded stopped, which `ze doctor` reports under
// doctor-plugin-stopped. The plugin's own declaration still decides: one that
// declares its failure stops ze, or that disagrees with its respawn leaf,
// stops ze as before (stopDaemonOnStartupFailure), and a loaded chain it
// refuses still refuses the config (refuseStartupOnLoadedChain). The line
// that says ze started without it waits for the boot to succeed
// (reportOptionalStartupsLeftOut). It answers only a failed rollback, which
// the phase reports.
//
// The plugin keeps its configured name and its stop record, so `ze request
// plugin restart` revives it. The rollback drops its loaded mark
// (releaseStoppedProcess), so the record it leaves in optionalLeftOut is what
// keeps a later boot phase from selecting it again (resolveAutoLoadWithReasons).
// A reload whose config needs it starts it as a required plugin, and a
// rejected reload holds it down again (holdDownOnReject).
func (s *Server) dropOptionalStartup(ctx context.Context, pm *process.ProcessManager, proc *process.Process, cause error) error {
	loadedBy, known := s.optionalLoader(proc.Name())
	if !known {
		loadedBy = "another plugin"
	}
	logger().Error("plugin startup failed", "plugin", proc.Name(), "stage", proc.Stage(), "loaded-by", loadedBy,
		"error", cause, "code", diagnostic.CodeDoctorPluginStopped)
	candidateReload := s.unconfigureFailedReloadStart(proc)
	var rollbackErr error
	if proc.Stage() >= plugin.StageRunning {
		// The ready work failed after the handshake, so the process runs
		// under its supervisor, as a failed replacement does.
		s.rollbackReplacement(proc)
	} else if err := s.rollbackStartupProcess(proc); err != nil {
		rollbackErr = fmt.Errorf("plugin %s: startup rollback: %w", proc.Name(), err)
	}
	if !candidateReload {
		pm.RecordStopped(proc.Name(), process.PluginStop{Cause: process.StopHandshakeFailed, Detail: cause.Error()})
	}
	s.takeBackAPIShares([]string{proc.Name()})
	s.stopDaemonOnStartupFailure(ctx, proc, cause)
	s.refuseStartupOnLoadedChain(cause)
	s.optionalLeftOut = append(s.optionalLeftOut, optionalLeftOut{
		name: proc.Name(), registration: startupRegistrationName(proc), loadedBy: loadedBy, cause: cause,
	})
	return rollbackErr
}

// dropOrphanedOptionalStartups leaves out every optional-only plugin of procs
// that runs while a hard dependency of it was left out after the handshakes,
// by the ready work (dropped grows as it goes). A plugin left out during the
// handshakes never let its hard dependents start, so only the ready work
// leaves a dependent running. Bounded by len(procs): each pass leaves out at
// least one plugin, or ends.
func (s *Server) dropOrphanedOptionalStartups(
	ctx context.Context,
	pm *process.ProcessManager,
	procs []*process.Process,
	optionalOnly map[string]bool,
	dropped map[string]bool,
) error {
	var rollbackErr error
	for range procs {
		progress := false
		for _, proc := range procs {
			if !optionalOnly[proc.Name()] {
				continue
			}
			if pm.GetProcess(proc.Name()) != proc {
				continue
			}
			dep := droppedHardDependency(proc, dropped)
			if dep == "" {
				continue
			}
			cause := fmt.Errorf("plugin %s stopped: the plugin it depends on, %s, did not start", proc.Name(), dep)
			rollbackErr = errors.Join(rollbackErr, s.dropOptionalStartup(ctx, pm, proc, cause))
			dropped[startupRegistrationName(proc)] = true
			progress = true
		}
		if !progress {
			break
		}
	}
	return rollbackErr
}

// optionalLoader answers the plugin whose edge loaded name, as boot recorded
// it, the name `| implied` shows. An optional-only plugin always has one: a
// plugin with no recorded dependency reason is a required root
// (requiredRoots). false means the record is gone, and the log line says so
// in words instead of naming a plugin.
func (s *Server) optionalLoader(name string) (string, bool) {
	reason, recorded := s.AutoLoadReasonFor(name)
	if !recorded {
		return "", false
	}
	if reason.Kind != AutoLoadReasonDependency {
		return "", false
	}
	return reason.Source, true
}

// reportOptionalStartupsLeftOut logs, once the boot has succeeded, each
// plugin ze started without (dropOptionalStartup), and the plugin that runs
// without it. Before that point the boot can still fail, so the line is not
// written earlier. A plugin restarted since is running again and is not
// reported, and a plugin whose own failure policy stops ze leaves nothing to
// report. Only the boot startup goroutine calls it.
func (s *Server) reportOptionalStartupsLeftOut() {
	if s.stopUnderWay() {
		return
	}
	pm := s.procManager.Load()
	for _, left := range s.optionalLeftOut {
		if pm != nil && pm.GetProcess(left.name) != nil {
			continue
		}
		var tb textbuf.Buffer
		tb.Str("ze started without plugin ").Str(left.name).Str(", which did not start: only ").Str(left.loadedBy).
			Str(" loads it, as an optional dependency, so ").Str(left.loadedBy).Str(" runs without it. ").
			Str("Correct the failure the error names, then run: ze request plugin restart ").Str(left.name)
		logger().Warn(tb.String(), "plugin", left.name, "loaded-by", left.loadedBy, "error", left.cause,
			"code", diagnostic.CodeDoctorPluginStopped)
	}
}

// configuredDownEndpoint answers the config entry of name when the config
// holds it (hasConfiguredPlugin) and it is down: no process runs it and the
// process manager holds a stop record for it. Boot leaves such an endpoint
// out when only an optional edge of a written one added it
// (plugin.PluginConfig.Implied, dropOptionalStartup), and a rollback leaves
// any configured plugin so. The configured-name skip of a reload's start set
// guards against a second instance of a running endpoint; a down one has no
// instance, so a reload whose config needs it starts it from this entry, as
// it starts any plugin that is not loaded.
func (s *Server) configuredDownEndpoint(pm *process.ProcessManager, name string) (plugin.PluginConfig, bool) {
	if pm == nil {
		return plugin.PluginConfig{}, false
	}
	if s.config == nil {
		return plugin.PluginConfig{}, false
	}
	for _, p := range s.config.Plugins {
		if p.CompiledIdentity() != name && p.Name != name {
			continue
		}
		if pm.GetProcess(p.Name) != nil {
			return plugin.PluginConfig{}, false
		}
		if _, down := pm.Stopped(p.Name); !down {
			return plugin.PluginConfig{}, false
		}
		return p, true
	}
	return plugin.PluginConfig{}, false
}

// heldDownPlugin is a plugin a reload starts while the running state holds it
// configured and down: the config it is held with and its stop record.
type heldDownPlugin struct {
	config plugin.PluginConfig
	stop   process.PluginStop
}

// holdDownOnReject records, under the reload scope ctx carries, every plugin
// of plugins that the process manager holds configured and down with a stop
// record (one the boot left out, dropOptionalStartup, or one whose recovery
// failed). A reload treats such a plugin like any plugin that is not loaded:
// the rollback dropped its loaded mark (releaseStoppedProcess), so a config
// that needs it starts it, as a required plugin. When the scope is rejected,
// restoreHeldDown holds it down again. It MUST be called before the start
// spawns, because StartMore replaces the held config with the candidate's.
// Outside a reload scope it records nothing: a recovery restores what ran.
func (s *Server) holdDownOnReject(ctx context.Context, plugins []plugin.PluginConfig) {
	scope, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	if scope == nil {
		return
	}
	pm := s.procManager.Load()
	if pm == nil {
		return
	}
	configured := pm.ConfiguredConfigs()
	held := make(map[string]heldDownPlugin)
	for _, cfg := range plugins {
		if pm.GetProcess(cfg.Name) != nil {
			continue
		}
		stop, down := pm.Stopped(cfg.Name)
		if !down {
			continue
		}
		index := slices.IndexFunc(configured, func(c plugin.PluginConfig) bool { return c.Name == cfg.Name })
		if index < 0 {
			continue
		}
		held[cfg.Name] = heldDownPlugin{config: configured[index], stop: stop}
	}
	if len(held) == 0 {
		return
	}
	s.removalMu.Lock()
	defer s.removalMu.Unlock()
	if s.heldDownOnReject == nil {
		s.heldDownOnReject = make(map[*reloadAcceptance]map[string]heldDownPlugin)
	}
	names := s.heldDownOnReject[scope]
	if names == nil {
		names = make(map[string]heldDownPlugin, len(held))
		s.heldDownOnReject[scope] = names
	}
	for name := range held {
		// The first record of a scope is the state the running config held.
		if _, recorded := names[name]; recorded {
			continue
		}
		names[name] = held[name]
	}
}

// restoreHeldDown ends scope's holdDownOnReject record. An accepted scope
// keeps what the reload started. A rejected one holds each recorded plugin
// configured and down again, with the config and the stop record it had: the
// rollback of a failed reload start drops both, so without this `ze doctor`
// stops reporting the plugin and `ze request plugin restart` no longer knows
// it. One the reload started that still runs is stopped first: the stop of a
// refused reload's starts (autoStopStartedPlugins) passes over an endpoint the
// config holds, and the running state had it down. The caller MUST NOT hold
// removalMu.
func (s *Server) restoreHeldDown(scope *reloadAcceptance, accepted bool) {
	s.removalMu.Lock()
	held := s.heldDownOnReject[scope]
	delete(s.heldDownOnReject, scope)
	s.removalMu.Unlock()
	if accepted {
		return
	}
	pm := s.procManager.Load()
	if pm == nil {
		return
	}
	for name, entry := range held {
		if proc := pm.GetProcess(name); proc != nil {
			s.rollbackReplacement(proc)
		}
		pm.RestoreStopped(entry.config, entry.stop)
	}
}
