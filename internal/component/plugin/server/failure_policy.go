// Design: docs/architecture/api/process-protocol.md — the Stage-1 declaration a plugin makes about its own failure
// Design: docs/architecture/core-design.md -- Plugin failure decisions
// Overview: restart.go — restartPluginReplacementMode, which this file calls to start a plugin again
// Related: ../process/manager.go — ProcessManager.Restart, and the bounds a restart runs under
// Related: system.go — handleDaemonShutdown, the daemon-stop route a fatal plugin reuses

package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// errRespawnDisagreement marks a Stage-1 refusal the daemon must not run
// through. It is a sentinel because the refusal travels as an ordinary startup
// error: runStartupHandshake returns a sink error unwrapped and
// startupFailureError wraps it with %w, so runPluginPhase can still tell this
// failure from every other one.
var errRespawnDisagreement = errors.New("the configuration and the plugin disagree about respawn")

// superviseProcess serves one plugin generation's runtime RPCs and, when that
// generation ends, does what the plugin asked ze to do about its own failure.
// It is the whole life of one plugin process.
//
// One goroutine runs one generation. A restart starts the NEXT generation's
// goroutine and this one then returns, so a crash loop costs one goroutine at a
// time rather than a growing chain, and ProcessManager.Restart bounds how many
// generations there can be.
func (s *Server) superviseProcess(proc *process.Process) {
	// The generation's drain caller and doctor worker live exactly as long as
	// the generation: both are out of their sets and have returned before the
	// failure policy can respawn the plugin, so a respawn never meets an old
	// worker.
	stopDrainCaller := s.startDrainCaller(proc)
	stopDoctorWorker := s.startDoctorWorker(proc)
	// This generation reached running, so the plugin is no longer down: a
	// stop record from the generation before it (a failed handshake, the
	// respawn that started this one) is cleared with its bus warning. The
	// manager clears only while this exact process still holds its live slot
	// and the respawn limit has not disabled the plugin, judged and cleared
	// under one lock (ClearStoppedForRunning): this goroutine starts after
	// the restart that admitted the generation returned, so the next restart
	// can be refused at the respawn limit while it runs, and neither that
	// record nor a newer failure's may be erased by a supervisor that is late.
	if pm := s.procManager.Load(); pm != nil {
		pm.ClearStoppedForRunning(proc)
	}
	s.clearOpenPolicyOwedForRunning(proc)
	s.handleSingleProcessCommandsRPC(proc)
	stopDoctorWorker()
	stopDrainCaller()
	// The drift monitor learns now that the plugin ended, because its policy can wait
	// for a reload that holds the transaction. It is told again after the policy: a
	// restart that could not start a process released nothing, so nothing else did.
	drift.DeclarationsChanged()
	s.applyFailurePolicy(proc)
	drift.DeclarationsChanged()
}

// pluginFailurePolicy reports what ze does when this plugin fails. It maps an
// unspecified declaration to rpc.FailureIgnore; other typed declarations pass
// through, so callers must also handle unknown plugin policies.
//
// A plugin that declared nothing, and a plugin that failed before it could
// declare, are both read as rpc.FailureIgnore. That is what ze did before a
// plugin could declare anything, so no plugin's behavior changes without its
// author asking for it, and silence is never read as consent to a restart.
//
// The `respawn` leaf can only ask for LESS than the declaration permits. A block
// that declined the respawn of a plugin willing to be restarted leaves it
// stopped. A block that ASKED for one the declaration refuses never reaches
// here, because refuseRespawnDisagreement stopped the daemon at startup.
//
// A process carries a registration from the moment NewProcess builds it, and
// SetRegistration fills it at Stage 1. So a plugin that failed earlier than that
// reads here as an EMPTY registration, whose FailurePolicy is the unspecified
// sentinel, rather than as a missing one.
func pluginFailurePolicy(proc *process.Process) rpc.FailurePolicy {
	declared := proc.Registration().FailurePolicy

	if declared == rpc.FailureUnspecified {
		return rpc.FailureIgnore
	}
	if declared.AllowsRestart() {
		if proc.Config().Respawn == plugin.RespawnDeclined {
			return rpc.FailureIgnore
		}
	}
	return declared
}

// refuseRespawnDisagreement rejects a plugin whose declaration cannot meet the
// respawn its configuration block asked for. The owner settled what happens
// then: "if a plugin declare that it can not restart then we can not start"
// (2026-09-06).
//
// The two sides come from different places and only meet here, at Stage 1: the
// leaf is the operator's, read by ExtractPluginsFromTree, and the policy is the
// plugin's, declared in the message being handled. So this cannot be a config
// validator, and the message has to name both sides or an operator is left with
// a daemon that will not start and no way to tell which half to change.
func refuseRespawnDisagreement(name string, asked plugin.RespawnRequest, declared rpc.FailurePolicy) error {
	if asked != plugin.RespawnAsked {
		return nil
	}
	if declared.AllowsRestart() {
		return nil
	}
	return fmt.Errorf("%w: plugin %q declares failure-policy %q, so it must not be started again, "+
		"and its configuration block asks for respawn: %s",
		errRespawnDisagreement, name, declaredPolicyName(declared), respawnDisagreementFix())
}

// respawnDisagreementFix is the config change that resolves a respawn
// disagreement. The startup refusal (refuseRespawnDisagreement) and the stop
// error ze prints at exit (pluginStopFailure) both use it, so the operator
// reads one fix in both places.
func respawnDisagreementFix() string {
	return fmt.Sprintf("remove the respawn leaf, or run a plugin that declares %q", rpc.FailureRestart)
}

// declaredPolicyName is how a declaration is named in a message to an operator.
// A plugin that declared nothing has no policy to quote, so the message says
// that rather than printing the sentinel's own spelling.
func declaredPolicyName(declared rpc.FailurePolicy) string {
	if declared == rpc.FailureUnspecified {
		return "none (the plugin declared no failure policy)"
	}
	return declared.String()
}

// applyFailurePolicy acts on a plugin generation that has ended.
//
// It MUST be called after handleSingleProcessCommandsRPC has RETURNED, never
// from inside it: releasePluginRegistrations waits on the runtime cleanup that
// function defers, so calling it earlier waits for a cleanup that cannot run.
//
// Once daemon shutdown has been requested (stopUnderWay, from
// SignalShutdownRequested through the config fence, drain, and teardown), an
// unexpected exit still raises its crash report and logs its policy line, and
// skips retirement so closing sessions keep their families and capabilities
// until the process exits.
//
// When shutdown is not under way, every ended generation that leaves the name
// with no successor (policy ignore, unspecified, unknown, or policy restart
// whose restart was refused before Restart stopped anything) is retired through
// the shared retire path (retireEndedGeneration -> rollbackReplacement): slot
// removed by pointer comparison, process stopped and joined within its stop
// bound, name-keyed registrations released via releasePluginRegistrations, and
// loaded mark cleared, followed by RecordStop after slot removal.
//
// An acknowledged removal and these states are not failures:
//
//   - Full teardown has begun (stopping or ended server context). Every plugin
//     exits then, and none of them failed.
//   - The manager no longer holds this process under this name. A config reload
//     that removed the plugin, and a startup rollback, both take the slot away
//     (rollbackStartupProcess, startup.go).
//   - Another path already replaced it. The name then holds a different process,
//     which is the live one.
func (s *Server) applyFailurePolicy(proc *process.Process) {
	// Full teardown closes generations in dependency order while the server
	// context still serves their dependencies. The config fence and drain are
	// distinct: genuine exits during them retain their crash report and policy
	// log line, while stopUnderWay suppresses retirement and fatal stops.
	if s.TearingDown() {
		return
	}
	if s.applyRemovalFailurePolicy(proc) {
		return
	}
	pm := s.procManager.Load()
	if pm == nil {
		return
	}
	name := proc.Name()
	if pm.Get(name) != proc {
		return
	}

	// Reported before the policy is acted on, because a plugin that asked not
	// to be started again still crashed, and `ze doctor` owes an operator that
	// row whatever ze does next.
	policy := pluginFailurePolicy(proc)
	exitStatus := proc.ExitStatus()
	logRefusedChange("report the crash", name, pm.RecordCrash(name, exitStatus, policy.String()))

	switch policy {
	case rpc.FailureRestart:
		logger().Warn("plugin exited, starting it again", "plugin", name, "code", diagnostic.CodeDoctorPluginCrashed)
		// The restart records the stop itself when it fails after spawn. It
		// acquires txLock before the per-name restart controller and bounds the
		// replacement's handshake with boundedRestartHandshake
		// (restartPluginAfterExitWithStatus). When a pre-spawn refusal leaves
		// this ended generation in its slot and shutdown is not under way, that
		// call retires it under those reservations and preserves its stop
		// record.
		if err := s.restartPluginAfterExitWithStatus(proc, exitStatus); err != nil {
			logger().Error("plugin exited and could not be started again, so it stays down",
				"plugin", name, "error", err, "code", diagnostic.CodeDoctorPluginStopped)
		}
	case rpc.FailureFatal:
		s.stopDaemonForPlugin(name, pluginStopFatalPolicy, "the plugin declares that its failure stops ze")
	case rpc.FailureIgnore, rpc.FailureUnspecified:
		s.retirePolicyExit(proc, policy, exitStatus)
	default:
		// Typed plugin registrations are open; unknown policies do not authorize a restart.
		s.retirePolicyExit(proc, policy, exitStatus)
	}
}

// retirePolicyExit retires an ended generation whose policy does not restart
// it (ignore, unspecified, or unknown) and records StopPolicyExit after its
// slot is removed. Once shutdown is under way (stopUnderWay), it logs the
// policy line and leaves the slot, registrations, and loaded mark untouched
// until teardown.
//
// It takes the same reservations as the failure-policy restart
// (restartPluginAfterExitWithStatus), in the global lock order txLock ->
// restartControllers: txLock first, so a config reload, removal, or restart
// holding the transaction never sees the slot and registrations change under
// it, then the per-name restart controller. Under both it rechecks pending
// removal, and retireEndedGeneration rechecks the exact slot, because the
// transaction it waited for may have removed or replaced this generation.
func (s *Server) retirePolicyExit(proc *process.Process, policy rpc.FailurePolicy, exitStatus process.ProcessExit) {
	name := proc.Name()
	if s.stopUnderWay() {
		logger().Info("plugin exited while ze was already stopping, leaving its registrations intact until teardown",
			"plugin", name, "policy", policy.String())
		return
	}
	// acquireFor refuses only with transaction.ErrShutdown or the ended server
	// context: teardown then owns the slot and its registrations.
	if err := s.reload.acquireFor(s.ctx, txHolder{work: txWorkExitRetire, plugin: name}); err != nil {
		logger().Warn("plugin exited while ze was stopping, so teardown releases its registrations instead",
			"plugin", name, "policy", policy.String(), "error", err, "code", diagnostic.CodeDoctorPluginCrashed)
		return
	}
	defer s.reload.release()
	controller, err := s.restartControllers.waitFor(s.ctx, name)
	if err != nil {
		logger().Warn("plugin exited while ze was stopping, so teardown releases its registrations instead",
			"plugin", name, "policy", policy.String(), "error", err, "code", diagnostic.CodeDoctorPluginCrashed)
		return
	}
	defer controller.release()
	// refuse-by-default: guards applyFailurePolicy -- a pending reload removal owns this plugin until its recovery or acceptance settles
	if s.removalPendingOf(name) {
		return
	}
	s.retireEndedGeneration(proc, process.PluginStop{
		Cause:      process.StopPolicyExit,
		Policy:     policy.String(),
		ExitStatus: exitStatus,
	})
}

// retireRefusedExit retires an ended generation whose failure-policy restart
// was refused before Restart stopped anything (for example, respawn limit or
// disabled). It MUST be called while holding txLock and name's restart
// controller (restartPluginAfterExitWithStatus). A refusal caused by daemon
// shutdown leaves the slot and registrations intact until teardown.
func (s *Server) retireRefusedExit(outgoing *process.Process, pm *process.ProcessManager, err error, exitStatus process.ProcessExit) {
	if err == nil {
		return
	}
	if !errors.Is(err, transaction.ErrRestartRefused) {
		return
	}
	if errors.Is(err, process.ErrDaemonStopping) {
		return
	}
	if s.stopUnderWay() {
		return
	}
	name := outgoing.Name()
	if pm.Get(name) != outgoing {
		return
	}
	// Snapshot any stop record Restart or an earlier refusal already wrote
	// (such as StopRespawnLimit) before Remove clears the record of name.
	stop, hadStop := pm.StopOf(name)
	if !hadStop {
		stop = refusedExitStop(err, exitStatus, s.cleanupOwed(name))
	} else if stop.ExitStatus == (process.ProcessExit{}) {
		stop.ExitStatus = exitStatus
	}
	s.retireEndedGeneration(outgoing, stop)
	if stop.CleanupOwed {
		if !s.cleanupOwed(name) {
			logRefusedChange("clear the cleanup that the plugin owes", name, pm.ClearCleanupOwed(name))
		}
	}
}

// refusedExitStop builds the stop record for an ended generation whose
// post-exit restart was refused without an existing stop record in pm.
func refusedExitStop(err error, exitStatus process.ProcessExit, cleanupOwed bool) process.PluginStop {
	if errors.Is(err, process.ErrProcessDisabled) {
		return process.PluginStop{
			Cause:      process.StopRespawnLimit,
			Detail:     err.Error(),
			ExitStatus: exitStatus,
		}
	}
	if errors.Is(err, process.ErrRespawnLimitExceeded) {
		return process.PluginStop{
			Cause:      process.StopRespawnLimit,
			Detail:     err.Error(),
			ExitStatus: exitStatus,
		}
	}
	return process.PluginStop{
		Cause:       process.StopRestartFailed,
		Detail:      err.Error(),
		ExitStatus:  exitStatus,
		CleanupOwed: cleanupOwed,
	}
}

// retireEndedGeneration retires an ended plugin generation that leaves its
// name with no successor, then records why the plugin is down.
//
// Order:
//  1. Skip everything once stopUnderWay() is true.
//  2. Compare pointers against the live slot so a successor already in the
//     slot keeps its slot, registrations, loaded mark, and stop state.
//  3. Run rollbackReplacement(proc): remove the slot by pointer comparison,
//     stop and join proc within its StopJoinBound, release its name-keyed
//     registrations via releasePluginRegistrations (keeping OPEN-policy
//     declarations when owed), and clear its loaded mark.
//  4. Record the stop via recordStop AFTER slot removal, because
//     ProcessManager.Remove clears the stop record and its bus warning.
func (s *Server) retireEndedGeneration(proc *process.Process, stop process.PluginStop) {
	if s.stopUnderWay() {
		return
	}
	pm := s.procManager.Load()
	if pm == nil {
		return
	}
	if pm.Get(proc.Name()) != proc {
		return
	}
	s.rollbackReplacement(proc)
	recordStop(pm, proc.Name(), stop)
}

// applyRemovalFailurePolicy settles a pending removal against its actual Bye
// result. The supervisor MUST call it after runtime cleanup; waiting for Bye
// inside the RPC handler would keep that callback from settling on disconnect.
func (s *Server) applyRemovalFailurePolicy(proc *process.Process) bool {
	attempt := s.removals.lookup(proc)
	if attempt == nil {
		return false
	}
	select {
	case <-attempt.done:
		// Nonfatal removal recovery remains owned by its existing waiter.
		s.stopDaemonOnRemovalFailure(proc, attempt)
	case <-s.ctx.Done():
	}
	return true
}

// stopDaemonOnRemovalFailure classifies a failed fatal owner once, before its
// manager slot can be retired. Callers MUST observe attempt.done first and
// establish that the generation ended or its connection failed. A successful
// Bye excludes later faults. The result forbids recovery even while daemon
// shutdown is still being delivered asynchronously.
func (s *Server) stopDaemonOnRemovalFailure(proc *process.Process, attempt *pluginRemoval) bool {
	if attempt.err == nil {
		return false
	}
	if pluginFailurePolicy(proc) != rpc.FailureFatal {
		return false
	}
	attempt.failure.Do(func() {
		if s.ctx.Err() != nil {
			return
		}
		pm := s.procManager.Load()
		if pm == nil {
			return
		}
		if pm.Get(proc.Name()) != proc {
			return
		}
		logRefusedChange("report the crash", proc.Name(),
			pm.RecordCrash(proc.Name(), proc.ExitStatus(), pluginFailurePolicy(proc).String()))
		s.stopDaemonForPlugin(proc.Name(), pluginStopFatalPolicy, "the fatal plugin failed before acknowledging removal")
	})
	return true
}

// stopDaemonOnStartupFailure stops the daemon when a plugin's startup failure is
// one ze must not carry on through. It is called for a process that did not
// reach StageRunning, after the phase has rolled it back.
//
// The two reasons are read in this order because a disagreement is refused
// BEFORE the registration is stored, so the process carries no declared policy
// to read at that point.
//
// ctx is the phase's own context. Under a reload's scope, a handshake that ctx
// ended, or one a sibling's failure ended at the barrier, says nothing about the
// plugin: the reload is refused and the running daemon carries on with the state
// it had (startupEndedOutsidePlugin). Boot has no prior state to keep, so a fatal
// plugin that did not reach running stops ze however its handshake ended: running
// without it is what the plugin declared must not happen.
func (s *Server) stopDaemonOnStartupFailure(ctx context.Context, proc *process.Process, cause error) {
	if errors.Is(cause, errRespawnDisagreement) {
		s.stopDaemonForPlugin(proc.Name(), pluginStopRespawnDisagreement, errRespawnDisagreement.Error())
		return
	}
	if scope, scoped := s.pluginConfigureConfig(proc); scoped && scope.recovering {
		return
	}
	if pluginFailurePolicy(proc) != rpc.FailureFatal {
		return
	}
	if reloadOwnsStartup(ctx) && startupEndedOutsidePlugin(ctx, cause) {
		// The plugin is left not running, which the phase recorded through
		// RecordStop before calling here (startup.go), raising
		// doctor-plugin-stopped on the bus. The refused reload itself is the
		// caller's to record (startAutoLoaded).
		logger().Warn("plugin startup was ended by its tier or its caller, not by the plugin, so ze keeps running without the plugin; correct the failure the log names and reload",
			"plugin", proc.Name(), "error", cause, "code", diagnostic.CodeDoctorPluginStopped)
		return
	}
	s.stopDaemonForPlugin(proc.Name(), pluginStopFatalPolicy, "the plugin declares that its failure stops ze, and its startup ended: "+
		cause.Error()+"; correct that failure and start ze again")
}

// reloadOwnsStartup reports whether a startup phase runs inside a reload's
// transaction. reloadConfig puts its acceptance scope on the context of everything
// it starts, and boot's phases run under the server's own context, which never
// carries one.
func reloadOwnsStartup(ctx context.Context) bool {
	pending, _ := ctx.Value(reloadAcceptanceKey{}).(*reloadAcceptance)
	return pending != nil
}

// startupEndedOutsidePlugin reports whether cause says nothing about the plugin.
// It MUST be asked only under a reload's scope (reloadOwnsStartup).
//
// A barrier abort never does, under either state of ctx: the plugin finished its
// stage and was waiting for its tier, so a sibling's failure or the caller ended
// the wait. A sibling's failure can also reach the plugin one step before the
// wait, when its registration's configure allowance meets the failed tier, and
// stageTransition answers that the same way and records nothing of the sibling's.
// On both routes stageTransition has already recorded errStartupPluginEnded as
// the cause of a plugin whose connection had ended, and the first recorded cause
// stands, so an abort that reaches here belongs to a plugin that was still
// connected.
//
// A context error counts only once ctx has really ended. The two halves are both
// needed: ctx alone would forgive a plugin that crashed while a sibling held the
// tier until ctx ended, and the cause alone would forgive a plugin that outlasted a
// timeout of its own under a live ctx.
func startupEndedOutsidePlugin(ctx context.Context, cause error) bool {
	if errors.Is(cause, errStartupBarrierAborted) {
		return true
	}
	if ctx.Err() == nil {
		return false
	}
	if errors.Is(cause, context.Canceled) {
		return true
	}
	return errors.Is(cause, context.DeadlineExceeded)
}

// stopDaemonForPlugin asks the daemon to stop, and says which plugin asked for
// it. It takes the route `request shutdown` takes for a daemon with no BGP
// reactor (handleDaemonShutdown, system.go): shutdownFunc injects the SIGTERM
// the daemon's own teardown reads, and SignalShutdownRequested releases
// Server.Wait, which is what waitForServerDone (cmd/ze/hub/main.go) blocks on.
//
// Both are called because they end different waits, and a daemon wires both. A
// Server with no shutdownFunc, which is an embedded or ad-hoc one, is still
// stopped by the second: nothing here can succeed silently.
//
// The reason is written to the last-stop record first (last_stop.go), because
// nothing else survives the stop and the next `ze doctor` names it from there.
// The same stop sets the server's stop failure (StopFailure), so the daemon
// prints it and exits 1 once its stop completes: a fatal stop is never read
// as a clean shutdown by a service manager or a script.
//
// Only the first plugin failure is the cause. A plugin that fails once the
// stop is under way (stopUnderWay: an accepted `request shutdown`, a signal,
// the drain), or while another plugin's failure is already stopping ze
// (stopCauseClaimed), is an effect of that stop: it is logged and nothing is
// recorded. So an operator's clean stop exits 0, and when two plugins fail at
// once the stderr error and the record `ze doctor` reads name the same one.
func (s *Server) stopDaemonForPlugin(name string, cause pluginStopCause, reason string) {
	if s.stopUnderWay() {
		logger().Info("a plugin failed while ze was already stopping, so it is not the cause of the stop",
			"plugin", name, "reason", reason)
		return
	}
	if !s.stopCauseClaimed.CompareAndSwap(false, true) {
		logger().Info("a plugin failed while another plugin's failure was already stopping ze, so it is not the cause of the stop",
			"plugin", name, "reason", reason)
		return
	}
	recorded := s.recordStop(LastStopEntry{Reason: LastStopFatalPolicy, Plugin: name, Detail: reason})
	s.recordStopFailure(pluginStopFailure(name, cause, reason, recorded))
	logger().Error("stopping ze because a plugin failed; run ze doctor after the restart for the recorded cause",
		"plugin", name, "reason", reason, "code", CodeDoctorPluginFatalStop)
	if s.shutdownFunc != nil {
		s.shutdownFunc()
	}
	s.SignalShutdownRequested()
}

// pluginStopCause is which rule made a plugin stop ze. It picks the why and
// the fix of the error ze prints at exit (pluginStopFailure). Only Ze code
// produces it, so a switch over it lists every value.
type pluginStopCause uint8

const (
	pluginStopUnspecified pluginStopCause = iota
	// pluginStopFatalPolicy: the plugin declares failure-policy fatal and
	// failed, at startup, at runtime or during its removal.
	pluginStopFatalPolicy
	// pluginStopRespawnDisagreement: the plugin's block asks for respawn true,
	// and the plugin declares it must not be started again
	// (refuseRespawnDisagreement).
	pluginStopRespawnDisagreement
)

// pluginStopFailure is the operator error ze prints when plugin name stopped
// it. reason is the error's evidence, because its startup form carries the
// plugin's own failure text, which opererr.New must not be given.
//
// For a fatal policy the fix is `ze doctor` when the last-stop record was
// written, because doctor reads the plugin, the reason and the time from it.
// When the store refused the record, doctor cannot answer, so the error says
// that and points at the log lines instead. For a respawn disagreement the fix
// is the config change, the same one the startup refusal names, whether or not
// the record was written.
func pluginStopFailure(name string, cause pluginStopCause, reason string, recorded bool) *opererr.Error {
	evidence := errors.New(reason)
	switch cause {
	case pluginStopFatalPolicy:
		problem := "ze stopped because plugin " + name + " failed"
		if recorded {
			return opererr.Wrap(evidence, problem,
				"the plugin's failure policy says ze must not keep running without it, so ze exits 1",
				"ze doctor")
		}
		return opererr.Wrap(evidence, problem,
			"the plugin's failure policy says ze must not keep running without it, so ze exits 1; "+
				"the store refused the record of this stop, so ze doctor cannot name it",
			"read the ze log lines that name "+name)
	case pluginStopRespawnDisagreement:
		return opererr.Wrap(evidence, "ze stopped because plugin "+name+" cannot be restarted as its configuration asks",
			"the configuration asks to restart a plugin that declares it cannot be restarted, so ze exits 1",
			respawnDisagreementFix())
	case pluginStopUnspecified:
		panic("BUG: pluginStopFailure called with an unspecified cause for plugin " + name)
	}
	panic("BUG: pluginStopFailure called with an unknown cause for plugin " + name)
}
