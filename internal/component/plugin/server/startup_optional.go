// Design: docs/architecture/api/process-protocol.md -- tier-ordered startup, and the plugin only an optional dependency loads
// Design: docs/architecture/core-design.md -- Plugin failure decisions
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

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// optionalLeftOut is a boot plugin ze left out of its start (dropOptionalStartup):
// its instance and process label, the registration it runs, the plugin whose
// edge loaded it (or words saying the record of it is gone), and why it did not
// start.
type optionalLeftOut struct {
	key          instancekey.Key
	registration string
	loadedBy     string
	cause        error
}

// registrationKey is the registration left runs, in the instance left was in.
func (left *optionalLeftOut) registrationKey() instancekey.Key {
	return plugin.KeyIn(left.key.Scope(), left.registration)
}

// leftOutRegistrations answers the registrations, each in its instance, of the
// plugins earlier boot phases left out, so a later boot phase never selects one
// of them again (resolveAutoLoadWithReasons: its loaded mark is gone, and a
// second start would add an API share the ledger already settled), and never
// starts an optional-only plugin whose hard dependency one of them was. A
// required plugin of a later phase never reaches one: requiredRoots counts
// every phase's roots, so only an optional edge does.
func (s *Server) leftOutRegistrations() map[instancekey.Key]bool {
	dropped := make(map[instancekey.Key]bool, len(s.optionalLeftOut))
	for i := range s.optionalLeftOut {
		dropped[s.optionalLeftOut[i].registrationKey()] = true
	}
	return dropped
}

// optionalOnlyStartups answers the keys of the boot phase's plugins that run
// only because an optional dependency edge pulled them, directly or as a hard
// dependency of such a plugin. Ze starts without such a plugin when it fails:
// its owner declared it can run without it
// (registry.Registration.OptionalDependencies), and the operator wrote nothing
// that names it (plan/records/ruling-optional-plugin-boot-failure.md).
//
// The rest of the phase is required, and its failure still fails the tier and
// the start (DESIGN-HISTORY.md, Plugin system, "ANY plugin failure aborts the
// whole startup tier"): every root requiredRoots answers, and what a required
// plugin reaches through a hard dependency or through a single provider need
// the config holds. An external program has no registration and is required.
// Each instance is judged alone, from the plugins that run in it. A plugin
// whose key states no instance is required.
//
// It answers nil outside the boot phases, which selected.initialBoot alone
// declares (runPluginPhase sets it; a reload's auto-load and a recovery
// leave it false): a reload whose config cannot be served stays refused as a
// whole, and a recovery restores what ran.
func (s *Server) optionalOnlyStartups(plugins []plugin.PluginConfig, selected configureConfig) map[instancekey.Key]bool {
	if !selected.initialBoot {
		return nil
	}
	if s.config == nil {
		return nil
	}

	required := make(map[instancekey.Scope]map[string]bool)
	optional := make(map[instancekey.Key]bool)
	for _, cfg := range plugins {
		if !cfg.IsCompiled() {
			continue
		}
		id := cfg.CompiledIdentity()
		if !registry.Has(id) {
			continue
		}
		key := plugin.ConfigKey(&cfg)
		if key.Validate() != nil {
			continue
		}
		inScope, computed := required[key.Scope()]
		if !computed {
			inScope = requiredClosure(s.requiredRoots(key.Scope(), plugins), s.config.ConfigNeedHolds)
			required[key.Scope()] = inScope
		}
		if inScope[id] {
			continue
		}
		optional[key] = true
	}
	return optional
}

// requiredRoots answers the registration names the boot config requires by
// itself in the network instance scope, in this phase or another, read from
// what boot recorded rather than inferred again from the config:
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
// The recorded reasons and the families hold no instance, so each instance
// gets them all. That too keeps more plugins required, never fewer.
//
// refuse-by-default: guards optionalOnlyStartups -- a plugin ze cannot say an
// optional edge alone loads is required, so its failure still fails the start.
func (s *Server) requiredRoots(scope instancekey.Scope, plugins []plugin.PluginConfig) []string {
	var roots []string
	for _, p := range s.config.Plugins {
		if p.Implied {
			continue
		}
		if plugin.ConfigKey(&p).Scope() != scope {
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
		if plugin.ConfigKey(&cfg).Scope() != scope {
			continue
		}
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
		deps, ok := registry.StartupDepsOf(name)
		if !ok {
			continue
		}
		queue = append(queue, deps.Dependencies...)
		for _, need := range deps.ConfigNeeds {
			if !need.PullsProvider() {
				continue
			}
			if needHolds != nil {
				if !needHolds(deps.Name, need) {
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
func splitOptionalStartups(procs []*process.Process, optionalOnly map[instancekey.Key]bool) (required, optional []*process.Process) {
	for _, proc := range procs {
		if optionalOnly[proc.Key()] {
			optional = append(optional, proc)
			continue
		}
		required = append(required, proc)
	}
	return required, optional
}

// droppedHardDependency answers the first hard dependency of proc that the
// phase left out in the instance of proc (dropped holds registration keys), or
// "" when none.
//
// A dependency with one shared process is in the default instance. A copy of a
// plugin in a named instance then has to ask there, which needs the registration
// to say that its plugin runs once for each instance. Nothing records that
// before Phase 9 of plan/post-release/features/
// spec-vrf-4e-1-plugin-by-instance.md, and no copy starts before it.
func droppedHardDependency(proc *process.Process, dropped map[instancekey.Key]bool) string {
	cfg := proc.Config()
	if !cfg.IsCompiled() {
		return ""
	}
	deps, ok := registry.StartupDepsOf(cfg.CompiledIdentity())
	// refuse-by-default: guards dropOrphanedOptionalStartups -- an unregistered plugin declares no compiled hard dependency
	if !ok {
		return ""
	}
	for _, dep := range deps.Dependencies {
		if dropped[plugin.KeyIn(proc.Key().Scope(), dep)] {
			return dep
		}
	}
	return ""
}

// startupRegistrationKey is startupRegistrationName in the instance of proc.
func startupRegistrationKey(proc *process.Process) instancekey.Key {
	return plugin.KeyIn(proc.Key().Scope(), startupRegistrationName(proc))
}

// startupRegistrationName is the compiled registration proc runs, the name a
// hard dependency names, or its process label for an external program.
func startupRegistrationName(proc *process.Process) string {
	return startupRegistrationNameFor(proc.Config())
}

// startupRegistrationNameFor is startupRegistrationName for a config.
func startupRegistrationNameFor(cfg plugin.PluginConfig) string {
	if cfg.IsCompiled() {
		if id := cfg.CompiledIdentity(); registry.Has(id) {
			return id
		}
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
// (reportOptionalStartupsLeftOut).
//
// It answers cause only when cause is a loaded chain the plugin refuses
// (registry.ErrLoadedChainRefused): the config cannot be applied as written,
// so the phase fails at once, as it does for a required plugin. It answers
// nil for every other failure, and a failed rollback is logged, never
// returned: an optional-only plugin never fails a boot phase.
//
// The plugin keeps its configured name, its stop record and the reason boot
// recorded for it, so `ze request plugin restart` revives it, `| implied`
// lists it, and a reload that removes the plugin that loaded it stops
// reporting it (collectOrphanedDependencies). The rollback drops its loaded
// mark (releaseStoppedProcess), so the record it leaves in optionalLeftOut is
// what keeps a later boot phase from selecting it again
// (resolveAutoLoadWithReasons). A reload whose config needs it starts it as a
// required plugin, and a rejected reload holds it down again
// (holdDownOnReject).
func (s *Server) dropOptionalStartup(ctx context.Context, pm *process.ProcessManager, proc *process.Process, cause error) error {
	loadedBy, known := s.optionalLoader(proc.Name())
	if !known {
		loadedBy = "another plugin"
	}
	// Read before the rollback, which clears it with the loaded mark.
	reason, recorded := s.AutoLoadReasonFor(proc.Name())
	logger().Error("plugin startup failed", "plugin", proc.Name(), "stage", proc.Stage(), "loaded-by", loadedBy,
		"error", cause, "code", diagnostic.CodeDoctorPluginStopped)
	candidateReload := s.unconfigureFailedReloadStart(proc)
	if proc.Stage() >= plugin.StageRunning {
		// The ready work failed after the handshake, so the process runs
		// under its supervisor, as a failed replacement does.
		s.rollbackReplacement(proc)
	} else if err := s.rollbackStartupProcess(proc); err != nil {
		var tb textbuf.Buffer
		tb.Str("plugin ").Str(proc.Name()).
			Str(" failed to start and could not be stopped completely, so part of it can still run. ").
			Str("Correct the failure the error names, then run: ze request plugin restart ").Str(proc.Name())
		logger().Warn(tb.String(), "plugin", proc.Name(), "error", err, "code", diagnostic.CodeDoctorPluginStopped)
	}
	if !candidateReload {
		recordStop(pm, proc.Key(), process.PluginStop{Cause: process.StopHandshakeFailed, Detail: cause.Error()})
	}
	if recorded {
		s.recordAutoLoadReasons([]AutoLoadedEndpoint{{Config: proc.Config(), Reason: reason}})
	}
	s.takeBackAPIShares([]instancekey.Key{proc.Key()})
	s.stopDaemonOnStartupFailure(ctx, proc, cause)
	s.optionalLeftOut = append(s.optionalLeftOut, optionalLeftOut{
		key: proc.Key(), registration: startupRegistrationName(proc), loadedBy: loadedBy, cause: cause,
	})
	if errors.Is(cause, registry.ErrLoadedChainRefused) {
		s.refuseStartupOnLoadedChain(cause)
		return cause
	}
	return nil
}

// dropOrphanedOptionalStartups leaves out every optional-only plugin of procs
// that runs while a hard dependency of it was left out after the handshakes,
// by the ready work (dropped grows as it goes). A plugin left out during the
// handshakes never let its hard dependents start, so only the ready work
// leaves a dependent running. Bounded by len(procs): each pass leaves out at
// least one plugin, or ends. It answers what dropOptionalStartup answers for
// each, which is nil: the cause it gives is never a refused chain.
func (s *Server) dropOrphanedOptionalStartups(
	ctx context.Context,
	pm *process.ProcessManager,
	procs []*process.Process,
	optionalOnly map[instancekey.Key]bool,
	dropped map[instancekey.Key]bool,
) error {
	var phaseErr error
	for range procs {
		progress := false
		for _, proc := range procs {
			if !optionalOnly[proc.Key()] {
				continue
			}
			if pm.Get(proc.Key()) != proc {
				continue
			}
			dep := droppedHardDependency(proc, dropped)
			if dep == "" {
				continue
			}
			cause := fmt.Errorf("plugin %s stopped: the plugin it depends on, %s, did not start", proc.Name(), dep)
			phaseErr = errors.Join(phaseErr, s.dropOptionalStartup(ctx, pm, proc, cause))
			dropped[startupRegistrationKey(proc)] = true
			progress = true
		}
		if !progress {
			break
		}
	}
	return phaseErr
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
// without it (rootLoader). The boot can still fail until signalStartupComplete
// has published its result, so the caller MUST call it after
// signalStartupComplete, and it writes nothing when that result is a refusal
// (startupErr) or a plugin's own failure policy stops ze (stopCauseClaimed,
// stopDaemonForPlugin), which can still be on its way when the result is
// published. A stop an operator orders once the boot has succeeded does not
// make the line untrue, so it does not hold it back. A plugin restarted since
// is running again and is not reported. Only the boot startup goroutine calls
// it.
func (s *Server) reportOptionalStartupsLeftOut() {
	if s.stopCauseClaimed.Load() {
		return
	}
	s.lifecycleMu.Lock()
	refused := s.startupErr != nil
	s.lifecycleMu.Unlock()
	if refused {
		return
	}
	pm := s.procManager.Load()
	for i := range s.optionalLeftOut {
		left := &s.optionalLeftOut[i]
		if pm != nil && pm.Get(left.key) != nil {
			continue
		}
		name := left.key.Name()
		loader := s.rootLoader(left)
		var tb textbuf.Buffer
		tb.Str("ze started without plugin ").Str(name).Str(", which did not start: only ").Str(loader).
			Str(" loads it, as an optional dependency, so ").Str(loader).Str(" runs without it. ").
			Str("Correct the failure the error names, then run: ze request plugin restart ").Str(name)
		logger().Warn(tb.String(), "plugin", name, "loaded-by", loader, "error", left.cause,
			"code", diagnostic.CodeDoctorPluginStopped)
	}
}

// rootLoader answers the plugin that runs without left: the plugin whose edge
// loaded it or, when boot left that plugin out too in the instance of left (a
// hard dependency of an optional-only plugin, as interface is of connected),
// the plugin that loaded that one, up to the first loader boot did not leave
// out. Bounded by the plugins left out: each step moves to another one, and a
// cycle ends there.
func (s *Server) rootLoader(left *optionalLeftOut) string {
	byRegistration := make(map[instancekey.Key]string, len(s.optionalLeftOut))
	for i := range s.optionalLeftOut {
		other := &s.optionalLeftOut[i]
		byRegistration[other.registrationKey()] = other.loadedBy
	}
	loader := left.loadedBy
	for range s.optionalLeftOut {
		next, leftOut := byRegistration[plugin.KeyIn(left.key.Scope(), loader)]
		if !leftOut {
			return loader
		}
		loader = next
	}
	return loader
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
		if pm.Get(plugin.ConfigKey(&p)) != nil {
			return plugin.PluginConfig{}, false
		}
		if _, down := pm.StopOf(plugin.ConfigKey(&p)); !down {
			return plugin.PluginConfig{}, false
		}
		return p, true
	}
	return plugin.PluginConfig{}, false
}

// heldDownPlugin is a plugin the running state holds configured and down when
// a reload begins: what the process manager holds for it (process.HeldDown),
// the auto-load reason recorded for it, and whether the reload started it.
type heldDownPlugin struct {
	held           process.HeldDown
	reason         AutoLoadReason
	reasonRecorded bool
	started        bool
}

// holdDownOnReject records, under the reload scope ctx carries, every plugin
// of plugins that the process manager holds configured and down with a stop
// record (one the boot left out, dropOptionalStartup, or one whose recovery
// failed), as the running state holds it. A reload treats such a plugin like
// any plugin that is not loaded: the rollback dropped its loaded mark
// (releaseStoppedProcess), so a config that needs it starts it, as a required
// plugin. When the scope is rejected, restoreHeldDown holds each one the
// reload started down again. Outside a reload scope it records nothing: a
// recovery restores what ran.
//
// The reload calls it twice. Before it records any reason (reloadConfig), over
// every configured plugin with started false: the reload records the
// candidate's reasons before it starts a plugin, so only then is the reason
// the running state's. Then before the start spawns (startAutoLoaded), over
// the plugins it starts with started true, because StartMore replaces the
// held config with the candidate's. The first record of a name is kept.
func (s *Server) holdDownOnReject(ctx context.Context, plugins []plugin.PluginConfig, started bool) {
	scope, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	if scope == nil {
		return
	}
	pm := s.procManager.Load()
	if pm == nil {
		return
	}
	held := make(map[string]*heldDownPlugin)
	for _, cfg := range plugins {
		snapshot, down := pm.HeldDownOf(plugin.ConfigKey(&cfg))
		if !down {
			continue
		}
		reason, recorded := s.AutoLoadReasonFor(cfg.Name)
		held[cfg.Name] = &heldDownPlugin{held: snapshot, reason: reason, reasonRecorded: recorded, started: started}
	}
	if len(held) == 0 {
		return
	}
	s.removalMu.Lock()
	defer s.removalMu.Unlock()
	if s.heldDownOnReject == nil {
		s.heldDownOnReject = make(map[*reloadAcceptance]map[string]*heldDownPlugin)
	}
	names := s.heldDownOnReject[scope]
	if names == nil {
		names = make(map[string]*heldDownPlugin, len(held))
		s.heldDownOnReject[scope] = names
	}
	for name, entry := range held {
		// The first record of a scope is the state the running config held.
		if first, recorded := names[name]; recorded {
			first.started = first.started || started
			continue
		}
		names[name] = entry
	}
}

// restoreHeldDown ends scope's holdDownOnReject record. An accepted scope
// keeps what the reload started, and so does a rejected scope a newer
// accepted one settles (reloadAcceptance.finishWithLock): the accepted tree
// was built on it. A rejected one holds each recorded plugin the reload
// started configured and down again, as the running state held it
// (process.ProcessManager.RestoreStopped), with the reason recorded for it:
// the rollback of a reload start drops the config, the stop record, the
// respawn state, the gauge series and the reason, so without this `ze doctor`
// stops reporting the plugin, `ze request plugin restart` no longer knows it,
// and a reload that removes the plugin that loaded it never stops it. One the
// reload started that still runs is stopped first: the stop of a refused
// reload's starts (autoStopStartedPlugins) passes over an endpoint the config
// holds, and the running state had it down. The caller MUST NOT hold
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
		if !entry.started {
			continue
		}
		if proc := pm.Get(reloadKey(name)); proc != nil {
			s.rollbackReplacement(proc)
		}
		pm.RestoreStopped(&entry.held)
		s.clearAutoLoadReason(name)
		if entry.reasonRecorded {
			s.recordAutoLoadReasons([]AutoLoadedEndpoint{{Config: plugin.PluginConfig{Name: name}, Reason: entry.reason}})
		}
	}
}
