// Design: docs/architecture/api/process-protocol.md — the 5-stage handshake a restart re-runs
// Overview: startup.go — runPluginPhase, the same handshake under a tier barrier
// Related: ../process/manager.go — ProcessManager.Restart, which spawns the replacement process
// Related: reload_tx.go — restartPluginReplacementMode, which a broken-plugin rollback reaches
// Related: peer_ready.go — filterDeclarationRecord, which outlives the process
// Related: failure_policy.go — superviseProcess, which decides what a plugin's exit means

package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/instancekey"
)

// lateCleanupProcs holds, by the key of the plugin, the stopped processes that
// still owe their runtime cleanup.
type lateCleanupProcs map[instancekey.Key][]*process.Process

// restartCleanupGrace bounds how long a restart waits for the runtime cleanup
// of the process it stopped. That cleanup runs once the process's in-flight
// calls into the engine have returned (handleSingleProcessCommandsRPC defers
// it behind them), and nothing else bounds such a call: a call stuck in the
// engine, or the plugin's own request to restart itself, would hold the
// restart, and the config transaction lock with it, for good.
//
// It is the daemon's 3-second shutdown budget, which txShutdownGrace already
// names, and which process.pluginStopGrace gives every plugin goroutine to
// finish once the connections are closed: this wait is that same wait, for
// the server-side goroutine that serves the plugin's calls into the engine.
// Process.StopJoinBound is not this bound. It is how long the stopped plugin
// itself gets to exit (its exit grace plus a margin), which Restart has
// already waited out before this wait starts; a call into the engine is not
// ended by the plugin's exit, so a bound sized for that exit would fail a
// restart whose engine call the daemon's own stop would still wait for.
const restartCleanupGrace = txShutdownGrace

// errReplacedCleanupLate says the process a restart stopped has not run its
// runtime cleanup. That cleanup removes what is keyed by the plugin's NAME
// (its routes, its cleanup hooks' state), so a replacement registered before
// it runs would lose those to it. It says only what is known: the cleanup
// waits behind the process's in-flight calls into the engine, and a cleanup
// that has started but is slow expires the wait too.
var errReplacedCleanupLate = errors.New("a stopped process of the plugin has not finished its cleanup: " +
	"it may be waiting for a call that process made into ze, or still be running")

// awaitReplacedCleanup waits, at most restartCleanupGrace, for the runtime
// cleanup of old, a process the restart has stopped. A process that never
// reached running has no runtime handler, so releasePluginRegistrations runs
// its cleanup itself and there is nothing to wait for.
//
// An expired wait is a failed restart, never a continue: the caller MUST NOT
// register a replacement under the plugin's name. old is then kept in
// lateCleanups until its cleanup runs, so a later restart of the name is
// refused instead of starting a generation that cleanup would strip.
func (s *Server) awaitReplacedCleanup(old *process.Process) error {
	if old.Stage() < plugin.StageRunning {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), restartCleanupGrace)
	defer cancel()
	if err := old.WaitRuntimeCleanupContext(ctx); err == nil {
		return nil
	}
	s.lateCleanups.owe(old)
	logger().Error("plugin restart failed: the stopped process did not finish its cleanup",
		"plugin", old.Name(), "waited", restartCleanupGrace, "code", diagnostic.CodeDoctorPluginStopped)
	return fmt.Errorf("%w (waited %s)", errReplacedCleanupLate, restartCleanupGrace)
}

// handshakeScope answers the context a restart runs its replacement's
// startup handshake under, and the cancel that releases it. The restart owner
// MUST retain it through immediate declaration admission and runtime restoration.
// A transaction that defers admission owns a fresh bounded restoration context.
type handshakeScope func(proc *process.Process, budget restartStartupBudget) (context.Context, context.CancelFunc)

// restartHandshakeStages is the number of stages a replacement's handshake
// runs, Registration through Ready: each is what the tiered startup bounds
// with a stage timeout.
const restartHandshakeStages = time.Duration(plugin.StageRunning - plugin.StageRegistration)

// errRestartHandshakeLate says a restart's replacement did not reach running
// within restartHandshakeBound.
var errRestartHandshakeLate = errors.New("the new process did not finish its startup handshake in time")

// restartHandshakeBound is how long a restart that holds the config
// transaction lock lets its replacement's handshake run: one stage timeout
// for each of its five stages. The stage timeout is the one the tiered
// startup uses for a stage that does not answer (stageTransition): the
// plugin's own `stage-timeout`, else ze.plugin.stage.timeout, else
// defaultStageTimeout, so 25s by default. The unbarriered handshake has no
// stall timeout of its own (runUnbarrieredStartupHandshake), so without this
// a replacement that connects and never sends Stage 1, or never answers its
// Configure, would hold the lock for as long as the daemon runs.
func restartHandshakeBound(proc *process.Process) time.Duration {
	stage := proc.Config().StageTimeout
	if stage == 0 {
		stage = stageTimeoutFromEnv()
	}
	return restartHandshakeStages * stage
}

// boundedRestartHandshake is the handshakeScope of every plugin restart (the
// operator's command, a reload rollback, and a failure-policy restart):
// restartStartupHandshakeBound, inside the daemon's lifetime.
func (s *Server) boundedRestartHandshake(proc *process.Process, budget restartStartupBudget) (context.Context, context.CancelFunc) {
	return context.WithTimeout(s.ctx, restartStartupHandshakeBound(proc, budget))
}

// rollbackReplacement stops and releases a generation that leaves its plugin
// name with no running successor: a replacement a restart could not bring into
// the engine (handshake failed, predecessor still owed cleanup, or changed
// declarations could not be reconciled), a failed startup rollback, or an ended
// generation retired by failure policy (retireEndedGeneration). A process that
// reached Running already has a runtime cleanup supervisor; an earlier failure
// is cleaned by releasePluginRegistrations itself.
//
// The wait for its end is bounded by its own stop bound (StopJoinBound), as
// Restart's join of the process it replaces is, because the operator's
// restart and the reload rollback call this with the config transaction lock
// held. A wait that expires is logged and the rollback goes on to release
// the registrations: nothing that follows needs the process to have ended.
// The stop was ordered either way. For a forked plugin superviseExit kills
// its process group once pluginExitGrace has passed (on Linux; elsewhere the
// stop kills it at once), and what can still run
// at this bound is its reaper, its stderr relay (held open by a process the
// plugin started) or its event delivery. A plugin that runs in the daemon has
// no group to kill: an engine that does not return on its closed connection
// keeps running until it returns, because nothing ends a goroutine from
// outside, and only a restart of the ze daemon ends it then.
//
// The failure policy's restart and ended-generation retire take the same bound.
// For a restart rollback whose process never ends, it is released and recorded
// stopped at the bound rather than waiting until the daemon stops; for an
// ended generation, its runtime cleanup has already finished before
// retireEndedGeneration calls here, and the caller records the stop afterward
// because takeAndStopProcess removes the slot and clears stop records.
func (s *Server) rollbackReplacement(proc *process.Process) {
	s.takeAndStopProcess(proc)
	bound := proc.StopJoinBound()
	ctx, cancel := context.WithTimeout(s.Context(), bound)
	err := proc.Wait(ctx)
	cancel()
	if err != nil {
		logger().Warn("plugin stop: the process ze stopped did not end within its stop bound, so ze releases it without waiting",
			"plugin", proc.Name(), "bound", bound, "error", err, "code", diagnostic.CodeDoctorPluginStopped)
	}
	s.releaseStoppedProcess(proc)
}

// lateCleanupRecord holds, by the key of the plugin, every stopped process whose
// runtime cleanup outlived the restart that stopped it. Its zero value is
// empty and ready. Safe for concurrent use.
type lateCleanupRecord struct {
	mu    sync.Mutex
	procs lateCleanupProcs
}

// owe records proc as a process whose runtime cleanup has not run yet.
// Multiple stopped processes for one key are kept so a later process
// finishing early cannot clear an earlier predecessor that still owes cleanup.
// A process whose key states no instance is not recorded, and the log says so.
func (r *lateCleanupRecord) owe(proc *process.Process) {
	if proc == nil {
		return
	}
	key := proc.Key()
	if err := key.Validate(); err != nil {
		logger().Warn("the late cleanup of a stopped plugin process is not recorded", "code", diagnostic.CodeDoctorPluginStopped, "error", err)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.procs == nil {
		r.procs = make(lateCleanupProcs)
	}
	if slices.Contains(r.procs[key], proc) {
		return
	}
	r.procs[key] = append(r.procs[key], proc)
}

// owedWithTransition reports whether any stopped process of key still owes
// its runtime cleanup and whether this call observed the owed set transition
// from non-empty to empty. Processes whose cleanup has run since are dropped;
// the key clears only once every recorded process has finished.
func (r *lateCleanupRecord) owedWithTransition(key instancekey.Key) (stillOwed, cleared bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.procs[key]
	// refuse-by-default: guards restartPluginProcess -- a key with no late cleanup recorded owes none, and the restart refuses a key with no instance itself
	if len(list) == 0 {
		return false, false
	}
	// A probe, not a wait: an ended context answers at once, and the wait
	// answers nil whenever the cleanup has run, even with ctx already ended.
	probe, cancel := context.WithCancel(context.Background())
	cancel()
	kept := list[:0]
	for _, proc := range list {
		if proc.WaitRuntimeCleanupContext(probe) != nil {
			kept = append(kept, proc)
		}
	}
	if len(kept) > 0 {
		clear(list[len(kept):])
		r.procs[key] = kept
		return true, false
	}
	delete(r.procs, key)
	return false, true
}

// cleanupOwed reports whether any stopped process of key still owes its
// runtime cleanup. When the owed set transitions from non-empty to empty, it
// clears CleanupOwed on the process manager's stop record so the
// doctor-plugin-stopped report-bus warning refreshes immediately without
// waiting for a restart or doctor read.
func (s *Server) cleanupOwed(key instancekey.Key) bool {
	stillOwed, cleared := s.lateCleanups.owedWithTransition(key)
	if !cleared {
		return stillOwed
	}
	pm := s.procManager.Load()
	if pm == nil {
		return stillOwed
	}
	if err := pm.ClearCleanupOwed(key); err != nil {
		logger().Warn("the stop record of a plugin still says that it owes a cleanup", "code", diagnostic.CodeDoctorPluginStopped, "plugin", key.Name(), "error", err)
	}
	return stillOwed
}

// openPolicyOwedRecord holds the configured plugins whose per-peer OPEN-policy
// capability declarations remain injected while no running generation serves
// them (for example after an ignore exit, a failed restart, or during a restart
// window). Its zero value is empty and ready. Safe for concurrent use.
type openPolicyOwedRecord struct {
	mu    sync.RWMutex
	names map[string]struct{}
}

// owe records name as owing per-peer OPEN-policy validation while down or
// restarting.
func (r *openPolicyOwedRecord) owe(name string) {
	if name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.names == nil {
		r.names = make(map[string]struct{})
	}
	r.names[name] = struct{}{}
}

// clear removes name from the owed set and reports whether it was present.
func (r *openPolicyOwedRecord) clear(name string) bool {
	if name == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.names[name]; !ok {
		return false
	}
	delete(r.names, name)
	return true
}

// owed reports whether name currently owes per-peer OPEN-policy validation.
func (r *openPolicyOwedRecord) owed(name string) bool {
	if name == "" {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.names[name]
	return ok
}

// addTo inserts every currently owed plugin name into dst.
func (r *openPolicyOwedRecord) addTo(dst map[string]bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for name := range r.names {
		dst[name] = true
	}
}

// pluginHasPerPeerCapabilities reports whether capInjector currently holds at
// least one per-peer (non-global) capability declaration owned by name.
func (s *Server) pluginHasPerPeerCapabilities(name string) bool {
	if s.capInjector == nil {
		return false
	}
	for _, cap := range s.capInjector.AllCapabilities() {
		if cap.Plugin == name && cap.PeerAddr != "" {
			return true
		}
	}
	return false
}

// keepsPerPeerOpenPolicy reports whether proc's plugin must keep its per-peer
// OPEN-policy capability declarations injected when this generation ends while
// the plugin stays configured.
//
// RFC 9234 Section 4.1: "If the BGP Role is locally configured, the eBGP
// speaker MUST advertise the BGP Role Capability in the BGP OPEN message."
//
// Derived solely from what the plugin declared (Stage 1 WantsValidateOpen and
// Stage 3 per-peer capabilities in capInjector), never from a plugin name. If
// an earlier generation already placed name in openPolicyOwed (for example a
// failed restart whose replacement never reached Stage 1), its kept
// declarations stay protected too.
func (s *Server) keepsPerPeerOpenPolicy(proc *process.Process) bool {
	if proc == nil {
		return false
	}
	name := proc.Name()
	if !s.pluginHasPerPeerCapabilities(name) {
		return false
	}
	if s.openPolicyOwed.owed(name) {
		return true
	}
	reg := proc.Registration()
	return reg != nil && reg.WantsValidateOpen
}

// releaseOrKeepOpenPolicyCapabilities keeps a configured OPEN-policy
// validator's per-peer capability declarations injected and records it in
// openPolicyOwed, or removes a non-validator's capabilities from capInjector.
//
// RFC 9234 Section 4.1: "If the BGP Role is locally configured, the eBGP
// speaker MUST advertise the BGP Role Capability in the BGP OPEN message."
//
// An accepted reload removal or non-provisional final stop clears both the
// owed record and the kept declarations via clearOpenPolicyOwed.
func (s *Server) releaseOrKeepOpenPolicyCapabilities(proc *process.Process) {
	if s.capInjector == nil {
		return
	}
	name := proc.Name()
	if s.keepsPerPeerOpenPolicy(proc) {
		s.openPolicyOwed.owe(name)
		return
	}
	s.capInjector.RemovePluginCapabilities(name)
	s.publishCapabilities([]string{name})
}

// clearOpenPolicyOwedForRunning clears proc's name from openPolicyOwed once
// proc has reached StageRunning and still holds its live manager slot.
// Checking the slot prevents a late-starting supervisor from erasing an owed
// record written after this generation was already replaced or stopped.
func (s *Server) clearOpenPolicyOwedForRunning(proc *process.Process) {
	if proc == nil {
		return
	}
	pm := s.procManager.Load()
	if pm == nil {
		return
	}
	if pm.Get(proc.Key()) != proc {
		return
	}
	if proc.Stage() < plugin.StageRunning {
		return
	}
	s.openPolicyOwed.clear(proc.Name())
}

// clearOpenPolicyOwed drops name from openPolicyOwed and removes any kept
// capability declarations from capInjector. Callers invoke this only when name
// leaves the configured set (an accepted reload removal or a non-provisional
// final stop of a rolled-back candidate start). It MUST NOT be called on a
// rejected reload or while the plugin stays configured.
func (s *Server) clearOpenPolicyOwed(name string) {
	if !s.openPolicyOwed.clear(name) {
		return
	}
	if s.capInjector != nil {
		s.capInjector.RemovePluginCapabilities(name)
		s.publishCapabilities([]string{name})
	}
}

// releaseOpenPolicyCapabilitiesImmediately clears any owed OPEN-policy record
// for name and removes its capability declarations directly without inserting
// name into openPolicyOwed. Used when an ad-hoc session ends: it has no
// successor, so it must never create a transient fail-closed OPEN-policy window.
func (s *Server) releaseOpenPolicyCapabilitiesImmediately(name string) {
	s.openPolicyOwed.clear(name)
	if s.capInjector != nil {
		s.capInjector.RemovePluginCapabilities(name)
		s.publishCapabilities([]string{name})
	}
}

// releasePluginRegistrations removes every engine-side registration a stopped
// process made, and nothing else. The caller MUST have stopped proc first: the
// runtime wait below is what orders the removal against the plugin's own exit
// path, and it cannot complete while the process still runs.
//
// It is separate from rollbackStartupProcess because a RESTART needs exactly
// this half. A restart keeps the plugin's ProcessManager slot, because the
// respawn has already put the replacement process there, and keeps the plugin
// marked loaded, because it never stopped being part of this daemon.
//
// When proc belongs to a configured OPEN-policy validator (WantsValidateOpen
// with per-peer capabilities in capInjector), its per-peer capability
// declarations stay injected and its name enters openPolicyOwed so ze keeps
// advertising the capability (RFC 9234 Section 4.1) and refusing peer OPENs
// fail-closed (RFC 9234 Section 4.2) until a running replacement takes over or
// an accepted reload removes the plugin via clearOpenPolicyOwed. An ad-hoc
// session has no replacement, so releaseAdHocRegistrations calls
// releasePluginRegistrationsWithOpenPolicy with keepOpenPolicy=false to remove
// its capabilities directly without inserting it into openPolicyOwed.
// Non-validator plugins release their capabilities here as before.
//
// Everything else removed here is keyed by the plugin NAME, so it MUST run
// before the replacement declares the same names: PluginRegistry.Register
// refuses a name it already holds, with no exemption for the same plugin
// registering again. Runtime cleanup also removes name-owned routes, reports
// and hook state. A replacement MUST wait for that cleanup before registering
// its state. RunRuntimeCleanupOnce prevents the old exit path from repeating
// that cleanup after the replacement starts.
func (s *Server) releasePluginRegistrations(proc *process.Process) {
	s.releasePluginRegistrationsWithOpenPolicy(proc, true)
}

// releasePluginRegistrationsWithOpenPolicy removes every engine-side
// registration a stopped process made. When keepOpenPolicy is true, a
// configured OPEN-policy validator keeps its per-peer capabilities injected and
// enters openPolicyOwed; when false, its capabilities are removed directly
// without touching openPolicyOwed.
func (s *Server) releasePluginRegistrationsWithOpenPolicy(proc *process.Process, keepOpenPolicy bool) {
	if proc.Stage() >= plugin.StageRunning {
		proc.WaitRuntimeCleanup()
	} else {
		s.cleanupProcess(proc)
	}

	s.withdrawPluginCommands(proc.Name())
	s.withdrawDeclarationStopHook(proc)
	s.unregisterDeclaredBusSends(proc.Name())
	s.unregisterPluginDriftSubsystems(proc)
	if keepOpenPolicy {
		s.releaseOrKeepOpenPolicyCapabilities(proc)
	} else {
		s.releaseOpenPolicyCapabilitiesImmediately(proc.Name())
		s.filterDeclarations.forget(filterReferencePrefix(proc))
	}
	s.removePluginFamilies(proc.Name())
}

// withdrawDeclarationStopHook withdraws the Stop hook proc's Stage 1 registered
// to take its command declarations back when the daemon stops. The release has
// taken them back already, and a hook kept for every process that ended would
// grow with each restart and each ad-hoc session.
func (s *Server) withdrawDeclarationStopHook(proc *process.Process) {
	held, ok := s.declarationStopHooks.LoadAndDelete(proc)
	if !ok {
		return
	}
	withdraw, ok := held.(func())
	if !ok {
		panic("BUG: declarationStopHooks holds a value that is no withdraw function")
	}
	withdraw()
}

// withdrawPluginCommands takes back the registry row of the plugin name and
// everything its commands declared, as one step against another plugin's Stage
// 1: both run under startupRegistrationMu. The row is what refuses a second
// plugin the same command name, so a Stage 1 that ran between the row leaving
// and the declarations leaving would register that command beside the
// declarations of the plugin that is going.
//
// The caller MUST NOT hold startupRegistrationMu. Nothing here waits while
// holding it: the plugin registry and the command registries each take their
// own lock for the length of one map update, and none of them calls back into
// this package.
func (s *Server) withdrawPluginCommands(name string) {
	startupRegistrationMu.Lock()
	defer startupRegistrationMu.Unlock()

	owner := s.declarationOwner(name)

	if s.registry != nil {
		s.registry.Unregister(name)
	}
	// The pipe aliases leave with the plugin on every path that reaches here:
	// a startup that failed at any stage, a running plugin the operator
	// removed from the config, a plugin being restarted, an ended generation
	// retired with no successor, and an ad-hoc session that ended. A name that
	// outlived its plugin answers a command nobody serves, and it refuses that
	// plugin its own name when it starts again.
	command.UnregisterPluginAliases(owner)
	// The declared pipe operations leave on the same paths, and a command
	// path keeps what every other owner declared on it.
	command.UnregisterPluginPipeFilters(owner)
	// The protocol providers leave on the same paths, so a line selecting
	// the protocol runs as for a protocol with no provider rather than being
	// forwarded to a command nobody serves, and the plugin declares the same
	// providers again when it starts again.
	command.UnregisterPluginProtocolProviders(owner)
	// The answer shapes leave on the same paths. A shape that outlived
	// its plugin publishes operators for an answer nobody produces, and it
	// refuses that plugin its own declaration when it starts again.
	command.UnregisterPluginShapes(owner)
	command.UnregisterPluginCommandDeclarations(owner)
	// The declared command failures and canonical examples leave on the same
	// paths, so a replacement declares its own without conflict.
	command.UnregisterPluginFailures(owner)
	command.UnregisterPluginExamples(owner)
}

// runUnbarrieredStartupHandshake drives the 5-stage handshake for a process that
// belongs to no tier: an ad-hoc session, or a replacement process a respawn
// produced. It passes a nil StartupCoordinator explicitly so every stage
// barrier is an immediate success without reading or mutating any concurrent
// tier coordinator on the server.
//
// A tier barrier counts the processes of ONE phase and releases when they have
// all reached a stage. A process that joined outside a phase is not in that
// count, so waiting on the barrier would either hang or release a phase early.
//
// With no barrier, no stall timeout applies either: ctx is the handshake's
// only bound, reaching every read, send and Configure wait. An ad-hoc session
// passes the daemon's lifetime; a restart passes its handshakeScope's answer.
func (s *Server) runUnbarrieredStartupHandshake(ctx context.Context, proc *process.Process) {
	s.handleProcessStartupRPCWithin(ctx, proc, nil)
}

// restartHandshake brings a respawned process into the engine: it runs the
// 5-stage handshake, clears any prior stop record and owed OPEN-policy record,
// restores the plugin's loaded mark (which a prior retire or rollback cleared),
// and starts the runtime handler that serves the plugin's engine-bound RPCs.
//
// Without it a respawn produces a process the engine never speaks to. Stage 1
// is what records the plugin's registration, Stage 2 is what delivers its config
// AND the exclusive-role claims other plugins hold (startup_claims.go), and
// Stage 5 is what registers its commands and its event subscriptions. A process
// that ran none of them holds a live pipe nobody reads: it stores nothing,
// answers no command, and has been told nothing about the roles it must stand
// its own default behavior down for.
//
// The runtime handler runs one goroutine per process lifecycle, which is the
// same shape runPluginPhase step (d) uses (ai/rules/goroutine-lifecycle.md).
//
// The caller MUST retain ctx through immediate admission and restoration. A
// handshake whose context expires fails like any other: rollbackReplacement
// stops and releases the replacement, and the error names the expired bound.
func (s *Server) restartHandshake(ctx context.Context, proc *process.Process, budget restartStartupBudget) error {
	s.runUnbarrieredStartupHandshake(ctx, proc)
	expired := errors.Is(ctx.Err(), context.DeadlineExceeded)

	if proc.Stage() < plugin.StageRunning {
		err := startupFailureError(proc)
		if expired {
			err = fmt.Errorf("%w (bound %s): %w", errRestartHandshakeLate, restartStartupHandshakeBound(proc, budget), err)
		}
		logger().Error("plugin restart failed during handshake",
			"plugin", proc.Name(), "stage", proc.Stage(), "error", err, "code", diagnostic.CodeDoctorPluginStopped)
		s.rollbackReplacement(proc)
		return err
	}

	// Clear the prior stop record synchronously before returning so callers
	// observing the completed restart cannot race with superviseProcess startup.
	if pm := s.procManager.Load(); pm != nil {
		pm.ClearStoppedForRunning(proc)
	}
	s.clearOpenPolicyOwedForRunning(proc)
	s.markPluginConfigLoaded(proc.Config())
	// The runtime handler MUST be serving before admission runs: restoration
	// and OnRoutingActivate both call into the engine.
	s.wg.Go(func() { s.superviseProcess(proc) })
	return nil
}

// activateReplacementRouting delivers routing-activate to an admitted
// replacement, immediately and with no stagger, once boot routing activation
// has begun. Before that the boot pass delivers it (activateRoutingProcesses).
//
// The caller MUST have admitted the replacement's peer declarations first: an
// OnRoutingActivate handler installs routes, and every output call is refused
// while the admission is held (Process.RequirePeerDeclarations).
func (s *Server) activateReplacementRouting(ctx context.Context, proc *process.Process) error {
	reg := proc.Registration()
	// refuse-by-default: guards admitPeerDeclarationReplacement -- a process with no registration declared no deferred activation
	if reg == nil {
		return nil
	}
	if !reg.DeferRoutingActivate {
		return nil
	}
	if !s.startupComplete() {
		if !s.routingActivationStarted.Load() {
			return nil
		}
	}
	if !proc.BeginRoutingActivation() {
		return nil
	}
	conn := proc.Conn()
	if conn == nil {
		return fmt.Errorf("plugin %q: connection closed before routing activation", proc.Name())
	}
	if err := conn.SendRoutingActivate(ctx); err != nil {
		return fmt.Errorf("routing activation: %w", err)
	}
	return nil
}

// admitPeerDeclarationReplacement MUST run with this name's restart controller
// reserved. A deferred transaction owns pending replacements until its final
// rebuild; only its current exact process may resume output, activate its
// routing and receive post-startup, in that order.
func (s *Server) admitPeerDeclarationReplacement(ctx context.Context, proc *process.Process) error {
	s.txLock.mu.Lock()
	_, pending := s.txLock.peerDeclarationReplacements[proc.Name()]
	s.txLock.mu.Unlock()
	if pending {
		return nil
	}
	pm := s.procManager.Load()
	if pm == nil {
		return nil
	}
	if pm.Get(proc.Key()) != proc {
		return nil
	}
	if !proc.AdmitPeerDeclarations() {
		return nil
	}
	// Output admission requires the reconciled graph. The restoration hold
	// separately keeps racing global fan-outs from delivering post-startup
	// while the joined hook still owns this exact replacement.
	err := s.runProcessGenerationReady(ctx, proc)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		proc.SetStartupError(err)
		s.rollbackReplacement(proc)
		return fmt.Errorf("plugin runtime restoration failed: %w", err)
	}
	// The activation hold ends before activateReplacementRouting reads whether
	// boot activation has begun, so a boot pass that skipped this replacement
	// is always followed by the activation below. The restoration hold stays
	// until activation has answered, so a racing global fan-out cannot deliver
	// post-startup to a routing plugin that has not activated. Boot keeps the
	// same order.
	proc.AdmitRoutingActivation()
	if err := s.activateReplacementRouting(ctx, proc); err != nil {
		proc.SetStartupError(err)
		logger().Error("plugin restart failed during routing activation",
			"plugin", proc.Name(), "error", err, "code", diagnostic.CodeDoctorPluginStopped)
		s.rollbackReplacement(proc)
		return err
	}
	proc.CompleteRuntimeRestoration()
	// A replacement that joins after signalStartupComplete has run reaches no
	// other delivery, because sendPostStartupToAll fans out once and no later
	// phase calls it. Without this line its OnAllPluginsReady handler never
	// runs, which is the handler where a plugin takes an exclusive role over
	// from the plugin that holds it (bgp-rs claimReplayOwnership,
	// bgp/plugins/rs/server_handlers.go). A restarted plugin would come back
	// registered, configured and subscribed, and still not do the one piece of
	// work that needs every other plugin present.
	//
	// It is the same delivery a config reload makes for a plugin it starts
	// mid-life (autoLoadForNewConfigPaths, startup_autoload.go), for the same
	// reason and by the same call.
	//
	// A restart DURING startup takes neither branch's work twice: the
	// replacement sits in the process manager under the plugin's name, so the
	// coming sendPostStartupToAll reaches it, and it reaches it at the point the
	// callback's contract names, with the registries frozen and every phase's
	// commands registered. Delivering here as well would run that plugin's
	// OnAllPluginsReady twice, and those handlers are written for a single call
	// (poststartup.go). A plugin's own exit reaches this path from
	// applyFailurePolicy, whose supervisors start at the end of each
	// runPluginPhase, so the window is real rather than theoretical.
	//
	// In the daemon the fan-out is held until the engine's subsystems started
	// (HoldPostStartup), so startup can be complete with the fan-out still
	// ahead. sendPostStartupTo makes no delivery in that window: the release
	// reaches the replacement with every other plugin, as during startup.
	if s.startupComplete() {
		s.sendPostStartupTo(proc)
		return nil
	}
	if s.postStartupStarted.Load() {
		s.sendPostStartupTo(proc)
	}
	return nil
}
