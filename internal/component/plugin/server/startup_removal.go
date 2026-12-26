// Design: docs/architecture/api/process-protocol.md -- acknowledged live removal
package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const pluginRemovalGrace = 500 * time.Millisecond

type removalRecoveryContextKey struct{}

// configureConfig belongs to an actual Configure lifetime, not a process name.
// A selected candidate does not acquire recovery's fatal-policy exemption.
type configureConfig struct {
	schema *yang.Resolved
	tree   map[string]any
	// running is the config before the reload that starts the process, for a startup that the
	// transaction of the reload follows, and nil for any other. tree is the candidate then,
	// and startsOnRunning says which of the two the plugin gets.
	running map[string]any
	// initialBoot declares a boot phase; only runPluginPhase sets it. It is the
	// one answer to "is this the boot start": only a boot phase shares
	// declarations held before this config was parsed, and only a boot phase
	// starts without a failed optional-only plugin (optionalOnlyStartups).
	initialBoot   bool
	recovering    bool
	dissemination *busgraph.CandidateDisseminationScope
	restore       *serverFilterRestore
}

func (s *Server) currentConfigureConfig() configureConfig {
	var selected configureConfig
	if s.reactor != nil {
		selected.tree = s.reactor.GetConfigTree()
	}
	return selected
}

// bindConfigureConfig owns one Configure scope for each process. After success,
// the caller MUST clear that exact set after Configure and failure-policy readers finish.
func (s *Server) bindConfigureConfig(procs []*process.Process, selected configureConfig) error {
	if selected.schema == nil {
		schema, err := yang.DefaultLoader()
		if err != nil {
			return err
		}
		selected.schema = schema
	}
	if selected.tree != nil {
		scope, err := busgraph.CaptureCandidateDissemination(selected.tree)
		if err != nil {
			return err
		}
		selected.dissemination = scope
	}
	s.removalMu.Lock()
	defer s.removalMu.Unlock()
	for _, proc := range procs {
		if _, exists := s.configureConfigs[proc]; exists {
			return fmt.Errorf("plugin %q already owns a Configure scope", proc.Name())
		}
	}
	if s.configureConfigs == nil {
		s.configureConfigs = make(map[*process.Process]configureConfig, len(procs))
	}
	for _, proc := range procs {
		s.configureConfigs[proc] = selected
	}
	return nil
}

// clearConfigureConfig MUST follow a successful bind for this exact process set,
// after every Configure and failure-policy reader of that scope has finished.
func (s *Server) clearConfigureConfig(procs []*process.Process) {
	s.removalMu.Lock()
	defer s.removalMu.Unlock()
	for _, proc := range procs {
		delete(s.configureConfigs, proc)
	}
}

func (s *Server) pluginConfigureConfig(proc *process.Process) (configureConfig, bool) {
	s.removalMu.Lock()
	defer s.removalMu.Unlock()
	selected, scoped := s.configureConfigs[proc]
	return selected, scoped
}

// ConfigurationFor returns only the map owned by this connection's active
// Configure scope. It MUST NOT substitute another lifetime, current map or file.
// Bridge getters are field reads; no transport/provider callback runs under
// removalMu. External Configure sections remain ordinary active-only data.
func (s *Server) ConfigurationFor(conn net.Conn) (map[string]any, error) {
	bridger, ok := conn.(rpc.Bridger)
	if !ok {
		return nil, errors.New("configure authority requires an internal connection")
	}
	bridge := bridger.Bridge()
	if bridge == nil {
		return nil, errors.New("configure authority has no connection bridge")
	}
	s.removalMu.Lock()
	defer s.removalMu.Unlock()
	for proc, selected := range s.configureConfigs {
		if proc.Bridge() != bridge {
			continue
		}
		if selected.tree == nil {
			return nil, errors.New("configure scope has no selected authority")
		}
		return selected.tree, nil
	}
	return nil, errors.New("connection owns no Configure authority scope")
}

// Failed replacement startup belongs to the recovery attempt. The shared
// rollback context bounds startup; only its explicit recovering bit bypasses
// ordinary fatal-startup policy.
func (s *Server) runPluginRecoveryPhase(ctx context.Context, plugins []plugin.PluginConfig, tree map[string]any) error {
	return s.runPluginPhaseWithin(ctx, plugins, configureConfig{tree: tree, recovering: true})
}

// done publishes the actual callback result, not the caller's waiting deadline.
// scope keeps compensation behind the outer reload's publication or rollback.
// direct marks a non-provisional stop of a rolled-back candidate auto-load that
// never belonged to the committed configuration.
// stopped, recovering and recoveryErr are protected by Server.removalMu.
type pluginRemoval struct {
	conn        *plugipc.PluginConn // Owner of the original Bye, including its recovery Configure.
	done        chan struct{}
	err         error
	scope       *reloadAcceptance
	direct      bool
	stop        sync.Once
	failure     sync.Once // Supervisor and recovery MUST classify before retirement.
	stopped     bool
	recovering  bool
	recoveryErr error
	// configure belongs to the removal under transaction exclusion. An expired
	// caller can leave that same physical Configure outstanding for a retry.
	configure *removalConfigure
}

// Closing done publishes the physical callback outcome and the release of its
// Configure authority. Only the transaction owner consumes the result.
type removalConfigure struct {
	done      chan struct{}
	err       error
	calledRPC bool
}

// currentRemovalScope returns the reload acceptance scope currently active
// under the transaction lock, or nil outside a reload transaction.
func (s *Server) currentRemovalScope() *reloadAcceptance {
	s.txLock.mu.Lock()
	scope := s.txLock.acceptance
	s.txLock.mu.Unlock()
	return scope
}

// recordUnconfigureOnAccept schedules a configured plugin holding no live
// process to leave the configured set when scope is accepted, or drops it
// immediately when scope is nil.
func (s *Server) recordUnconfigureOnAccept(scope *reloadAcceptance, name string) {
	if scope == nil {
		s.unconfigureProcessless(name)
		return
	}
	s.removalMu.Lock()
	if s.unconfigureOnAccept == nil {
		s.unconfigureOnAccept = make(map[*reloadAcceptance]map[string]struct{})
	}
	names := s.unconfigureOnAccept[scope]
	if names == nil {
		names = make(map[string]struct{})
		s.unconfigureOnAccept[scope] = names
	}
	names[name] = struct{}{}
	s.removalMu.Unlock()
}

// unconfigureProcessless drops name from the process manager's configured set,
// clears any kept OPEN-policy owed record and capabilities, and drops server
// loaded marks when no live process currently holds the slot.
func (s *Server) unconfigureProcessless(name string) {
	pm := s.procManager.Load()
	if pm == nil {
		s.clearOpenPolicyOwed(name)
		s.unmarkPluginLoaded(name)
		return
	}
	if pm.Get(name) != nil {
		return
	}
	regName := pm.RegistrationOf(name)
	unconfigurePlugin(pm, name)
	if pm.Get(name) != nil {
		return
	}
	s.clearOpenPolicyOwed(name)
	s.unmarkPluginLoaded(name)
	if regName != "" && regName != name && len(pm.Blocks(regName)) == 0 {
		s.unmarkPluginLoaded(regName)
	}
}

// rollbackStartupProcess keeps dependencies and registrations available until a
// running plugin acknowledges cleanup. A timeout rejects removal; it does not
// cancel the pending acknowledgement or pretend the plugin released its state.
// A process below StageRunning never enters s.removals, so when it belongs to
// a rolled-back reload start (or a direct stop outside a boot/recovery startup
// phase), its stop is final here and its name leaves the configured set.
func (s *Server) rollbackStartupProcess(proc *process.Process) error {
	return s.stopProcessRemoval(proc, true)
}

// stopProcessRemoval stops proc with provisional reload semantics when
// provisional is true (attaching running removals to the active reload
// acceptance scope), or directly as a final stop when provisional is false
// (stopping plugins that a failed or rolled-back candidate reload just started
// so they never enter committed-removal recovery).
func (s *Server) stopProcessRemoval(proc *process.Process, provisional bool) error {
	if proc.Stage() < plugin.StageRunning {
		s.stopRemovedProcess(proc)
		if !provisional || s.unconfigureFailedReloadStart(proc) {
			if pm := s.procManager.Load(); pm != nil {
				unconfigurePlugin(pm, proc.Name())
			}
			s.clearOpenPolicyOwed(proc.Name())
		}
		return nil
	}
	return s.notifyPluginRemoval(proc, provisional)
}

// unconfigureFailedReloadStart reports whether a process that failed startup
// belongs to a candidate reload auto-load (or a direct stop outside any startup
// Configure scope) and should leave the configured set without recording a stop.
// A boot startup failure and a recovery startup failure belong to a plugin the
// committed configuration still names, so they keep their configured name and
// stop record for doctor and `request plugin restart`.
func (s *Server) unconfigureFailedReloadStart(proc *process.Process) bool {
	selected, scoped := s.pluginConfigureConfig(proc)
	// refuse-by-default: guards rollbackStartupProcess -- a process outside any active Configure scope is a direct stop rather than a boot or recovery failure
	if !scoped {
		return true
	}
	if selected.recovering {
		return false
	}
	return s.currentRemovalScope() != nil
}

func (s *Server) stopRemovedProcess(proc *process.Process) {
	s.takeAndStopProcess(proc)
	// refuse-by-default: guards Server.Stop -- proc.Wait(s.Context()) returns an error only when server context cancels during shutdown; releaseStoppedProcess runs next
	if err := proc.Wait(s.Context()); err != nil {
		logger().Debug("wait for removed plugin", "plugin", proc.Name(), "error", err)
	}
	s.releaseStoppedProcess(proc)
}

// takeAndStopProcess takes proc out of its manager slot, when it still holds
// it, and orders it to stop. The caller MUST wait for proc and then call
// releaseStoppedProcess: stopRemovedProcess waits as long as the daemon runs,
// rollbackReplacement as long as proc's own stop bound.
func (s *Server) takeAndStopProcess(proc *process.Process) {
	if pm := s.procManager.Load(); pm != nil && pm.Get(proc.Name()) == proc {
		logRefusedChange("remove the process", proc.Name(), pm.Remove(proc.Name()))
	}
	proc.Stop()
}

// releaseStoppedProcess removes what a stopped process registered and drops
// the plugin's loaded mark. It MUST follow takeAndStopProcess and the wait.
func (s *Server) releaseStoppedProcess(proc *process.Process) {
	s.releasePluginRegistrations(proc)
	s.unmarkPluginConfigLoaded(proc.Config())
}

func (s *Server) pluginRemovalPending(proc *process.Process) bool {
	s.removalMu.Lock()
	defer s.removalMu.Unlock()
	return s.removals[proc] != nil
}

func (s *Server) notifyPluginRemoval(proc *process.Process, provisional bool) error {
	parent := s.Context()
	if err := parent.Err(); err != nil {
		return err
	}
	var scope *reloadAcceptance
	if provisional {
		scope = s.currentRemovalScope()
	}
	s.removalMu.Lock()
	attempt := s.removals[proc]
	if attempt != nil && (attempt.recovering || attempt.stopped) {
		s.removalMu.Unlock()
		return fmt.Errorf("plugin %q removal is awaiting committed-configuration recovery", proc.Name())
	}
	if attempt == nil {
		conn := proc.Conn()
		if conn == nil {
			s.removalMu.Unlock()
			if !provisional {
				s.stopRemovedProcess(proc)
				if pm := s.procManager.Load(); pm != nil {
					unconfigurePlugin(pm, proc.Name())
				}
				s.clearOpenPolicyOwed(proc.Name())
				return nil
			}
			return fmt.Errorf("plugin %q removal has no live callback connection", proc.Name())
		}
		attempt = &pluginRemoval{conn: conn, done: make(chan struct{}), scope: scope, direct: !provisional}
		if s.removals == nil {
			s.removals = make(map[*process.Process]*pluginRemoval)
		}
		s.removals[proc] = attempt
		// The callback already runs on the SDK's callback loop. This owned waiter
		// retains its acknowledgement after a config caller's grace expires, and
		// server cancellation ends it on daemon shutdown.
		s.wg.Go(func() {
			attempt.err = conn.SendBye(parent, "removed")
			close(attempt.done)
		})
	}
	s.removalMu.Unlock()

	ctx, cancel := context.WithTimeout(parent, pluginRemovalGrace)
	defer cancel()
	select {
	case <-attempt.done:
		if attempt.err != nil {
			s.recoverPluginRemoval(proc, attempt)
			return fmt.Errorf("plugin %q removal callback: %w", proc.Name(), attempt.err)
		}
		s.finishPluginRemoval(proc, attempt)
		if scope == nil {
			s.removalMu.Lock()
			delete(s.removals, proc)
			s.removalMu.Unlock()
			if pm := s.procManager.Load(); pm != nil {
				unconfigurePlugin(pm, proc.Name())
			}
			s.clearOpenPolicyOwed(proc.Name())
		}
		return nil
	case <-ctx.Done():
		s.recoverPluginRemoval(proc, attempt)
		return fmt.Errorf("plugin %q removal callback: %w", proc.Name(), ctx.Err())
	}
}

func (s *Server) finishPluginRemoval(proc *process.Process, attempt *pluginRemoval) {
	attempt.stop.Do(func() {
		s.stopRemovedProcess(proc)
		s.removalMu.Lock()
		attempt.stopped = true
		s.removalMu.Unlock()
	})
}

// finishFailedPluginRemoval MUST receive a completed Bye and a generation whose
// connection failed. It classifies that owner before retirement; a Configure
// disconnect uses this same path even when the earlier Bye was a live refusal.
func (s *Server) finishFailedPluginRemoval(proc *process.Process, attempt *pluginRemoval) error {
	fatal := s.stopDaemonOnRemovalFailure(proc, attempt)
	s.finishPluginRemoval(proc, attempt)
	if fatal {
		return fmt.Errorf("plugin %q failed before acknowledging removal and declares fatal failure; daemon shutdown was requested, so it cannot be restored", proc.Name())
	}
	return nil
}

// finishRemovalScope is called before the outer reload releases its completion
// barrier. Successful removals (with or without a live process) are final only
// if the whole reload was accepted; each finalized removal's name leaves the
// process manager's configured set and clears any OPEN-policy owed record and
// kept capability declarations. Rejected scopes discard pending process-less
// unconfigure entries so already-down plugins stay configured, reported down,
// and retain any owed OPEN-policy declarations.
func (s *Server) finishRemovalScope(scope *reloadAcceptance, accepted bool) {
	s.removalMu.Lock()
	var finalized []string
	var rejected map[*process.Process]*pluginRemoval
	for proc, attempt := range s.removals {
		if attempt.scope != scope {
			continue
		}
		if accepted && attempt.stopped {
			delete(s.removals, proc)
			finalized = append(finalized, proc.Name())
			continue
		}
		if rejected == nil {
			rejected = make(map[*process.Process]*pluginRemoval)
		}
		rejected[proc] = attempt
	}
	pendingUnconfigure := s.unconfigureOnAccept[scope]
	delete(s.unconfigureOnAccept, scope)
	s.removalMu.Unlock()
	if len(finalized) > 0 {
		if pm := s.procManager.Load(); pm != nil {
			for _, name := range finalized {
				unconfigurePlugin(pm, name)
			}
		}
		for _, name := range finalized {
			s.clearOpenPolicyOwed(name)
		}
	}
	if accepted && len(pendingUnconfigure) > 0 {
		for name := range pendingUnconfigure {
			s.unconfigureProcessless(name)
		}
	}
	// A rejected scope holds down again each plugin its reload started while
	// the running state held it down; compensation has already run.
	s.restoreHeldDown(scope, accepted)
	for proc, attempt := range rejected {
		s.recoverPluginRemoval(proc, attempt)
	}
}

func (s *Server) recoverPluginRemoval(proc *process.Process, attempt *pluginRemoval) {
	s.removalMu.Lock()
	if attempt.recovering {
		s.removalMu.Unlock()
		return
	}
	attempt.recovering = true
	s.removalMu.Unlock()
	s.wg.Go(func() {
		ctx := s.Context()
		select {
		case <-attempt.done:
		case <-ctx.Done():
			return
		}
		if attempt.scope != nil {
			select {
			case <-attempt.scope.done:
			case <-ctx.Done():
				return
			}
		}
		if err := s.txLock.acquireFor(ctx, txHolder{work: txWorkRemovalRecovery, plugin: proc.Name()}); err != nil {
			return
		}
		defer s.txLock.release()
		if err := s.completeRemovalRecovery(ctx, proc, attempt); err != nil {
			logRemovalUnrecovered(proc.Name(), err)
		}
	})
}

func (s *Server) completeRemovalRecovery(ctx context.Context, proc *process.Process, attempt *pluginRemoval) error {
	err := s.restoreRemovedPlugin(ctx, proc, attempt)
	s.removalMu.Lock()
	attempt.recovering = false
	attempt.recoveryErr = err
	if err == nil {
		delete(s.removals, proc)
	}
	s.removalMu.Unlock()
	return err
}

// retryRemovalRecovery runs under transaction exclusion before another reload.
// A failed restoration keeps its ownership until an explicit retry succeeds.
func (s *Server) retryRemovalRecovery(ctx context.Context) error {
	s.removalMu.Lock()
	var pending map[*process.Process]*pluginRemoval
	for proc, attempt := range s.removals {
		if !attempt.recovering && attempt.recoveryErr != nil {
			attempt.recovering = true
			if pending == nil {
				pending = make(map[*process.Process]*pluginRemoval)
			}
			pending[proc] = attempt
		}
	}
	s.removalMu.Unlock()
	var result error
	for proc, attempt := range pending {
		result = errors.Join(result, s.completeRemovalRecovery(ctx, proc, attempt))
	}
	return result
}

// removalConnectionFailed reports whether a callback that answered err left
// no usable connection to proc, so its generation has to be replaced. Only a
// refusal from a plugin that is still connected answers false.
//
// The transport is asked before the error is read. A plugin that closes its
// connection inside the callback can still hand its refusal over first
// (DirectBridge.SendCallback prefers a completed reply), and its process may
// not have ended yet, so neither the error nor Running names that disconnect.
func removalConnectionFailed(proc *process.Process, err error) bool {
	conn := proc.Conn()
	if !proc.Running() || conn == nil {
		return true
	}
	if conn.Err() != nil {
		return true
	}
	if conn.HasBridge() {
		return errors.Is(err, rpc.ErrBridgeFailed) || errors.Is(err, rpc.ErrBridgeClosed)
	}
	var refusal *rpc.RPCCallError
	return err != nil && !errors.As(err, &refusal)
}

// A replacement has its own startup and Configure. Recovery of an obsolete
// Bye must never stop or reconfigure the successor. A cleared connection or
// empty manager slot still belongs to the existing disconnect recovery path.
func (s *Server) removalSuperseded(proc *process.Process, attempt *pluginRemoval) bool {
	if conn := proc.Conn(); conn != nil && attempt.conn != nil && conn != attempt.conn {
		return true
	}
	if pm := s.procManager.Load(); pm != nil {
		if next := pm.Get(proc.Name()); next != nil && next != proc {
			return true
		}
	}
	return false
}

// restoreRemovedPlugin runs under the same exclusion as config reload and reads
// the current committed tree, never the rejected candidate captured by removal.
func (s *Server) restoreRemovedPlugin(ctx context.Context, proc *process.Process, attempt *pluginRemoval) error {
	if s.removalSuperseded(proc, attempt) {
		attempt.configure = nil
		return nil
	}
	if attempt.configure != nil {
		wait, cancel := context.WithTimeout(ctx, removalConfigureBudget(proc))
		defer cancel()
		return s.waitRemovalConfigure(ctx, wait, proc, attempt)
	}
	// A direct non-provisional stop (rolled-back candidate auto-load) whose Bye
	// timed out or returned an error never belonged to the committed
	// configuration: stop and unconfigure it without touching pre-existing
	// dependencies.
	if attempt.direct {
		if attempt.err != nil && removalConnectionFailed(proc, attempt.err) {
			if err := s.finishFailedPluginRemoval(proc, attempt); err != nil {
				return err
			}
		} else {
			s.finishPluginRemoval(proc, attempt)
		}
		if pm := s.procManager.Load(); pm != nil {
			unconfigurePlugin(pm, proc.Name())
		}
		s.clearOpenPolicyOwed(proc.Name())
		return nil
	}
	if attempt.err == nil {
		s.finishPluginRemoval(proc, attempt)
	} else if removalConnectionFailed(proc, attempt.err) {
		// Recovery MUST classify the failed owner before finishPluginRemoval
		// retires its manager slot, even when the supervisor has not run yet.
		if err := s.finishFailedPluginRemoval(proc, attempt); err != nil {
			return err
		}
	}
	if attempt.scope != nil {
		ctx = context.WithValue(ctx, reloadAcceptanceKey{}, attempt.scope)
	}
	var replaced, tree map[string]any
	if s.reactor != nil {
		tree = s.reactor.GetConfigTree()
	}
	for pending := s.txLock.pendingCompensation; pending != nil; {
		pending.mu.Lock()
		if pending.compensation != nil {
			ctx = context.WithValue(ctx, reloadAcceptanceKey{}, pending)
			replaced = pending.compensation.after
			tree = pending.compensation.before
		}
		previous := pending.previous
		pending.mu.Unlock()
		if previous == nil {
			break
		}
		previous.mu.Lock()
		rejected := previous.finished && !previous.accepted
		previous.mu.Unlock()
		if !rejected {
			break
		}
		pending = previous
	}
	// The roots come from the registry row of the implementation the process
	// runs (registryRow), never from its name: an external block that shares a
	// compiled-in row's name owns none of that row's roots. A root goes to the
	// restart as the plugin declared it, also one that crosses the list of
	// network instances: the declared text selects its owner, while the path of
	// one instance would select nothing.
	var roots []string
	for _, root := range registryConfigRoots(proc.Config()) {
		if len(config.DeclaredRootPaths(tree, root)) > 0 {
			roots = append(roots, root)
		}
	}
	if len(roots) == 0 && !s.hasConfiguredPlugin(proc.Name()) {
		if pm := s.procManager.Load(); attempt.stopped && pm != nil {
			if err := s.stopOrphanedDependencies(pm, map[string]bool{proc.Name(): true}); err != nil {
				return err
			}
			unconfigurePlugin(pm, proc.Name())
			s.clearOpenPolicyOwed(proc.Name())
		}
		return nil
	}
	if attempt.stopped {
		if len(roots) != 0 {
			recoveryCtx := context.WithValue(ctx, removalRecoveryContextKey{}, true)
			_, err := s.autoLoadForNewConfigPaths(recoveryCtx, tree, roots)
			return err
		}
		return s.runPluginRecoveryPhase(ctx, []plugin.PluginConfig{proc.Config()}, tree)
	}
	// Only an ordinary callback refusal leaves a usable SDK loop. Redeliver
	// committed configuration so a producer that paused its worker resumes.
	reg := proc.Registration()
	conn := attempt.conn
	if reg == nil || conn == nil {
		return fmt.Errorf("cannot restore plugin %q without its registration and connection", proc.Name())
	}
	schema, err := schemaForReload(ctx)
	if err != nil {
		return err
	}
	sections, err := config.BuildEndpointSections(schema.Projection(proc.Name()), replaced, tree, reg.WantsConfigRoots)
	if err != nil {
		return err
	}
	lifetime, err := proc.ParticipantFilterContext(conn)
	if err != nil {
		return err
	}
	scoped := []*process.Process{proc}
	if err := s.bindConfigureConfig(scoped, configureConfig{schema: schema, tree: tree, recovering: true}); err != nil {
		return err
	}
	// Only admission uses the transaction's budget. Once admitted, hold the
	// delivery slot and this committed tree until the physical RPC settles.
	admission, cancel := context.WithTimeout(ctx, removalConfigureBudget(proc))
	defer cancel()
	claims := s.advertiseClaims(proc.Name())
	catalog := s.buildBusCatalog()
	call := &removalConfigure{done: make(chan struct{})}
	attempt.configure = call
	s.wg.Go(func() {
		rpcCtx, end := context.WithCancel(lifetime)
		stop := context.AfterFunc(s.Context(), end)
		call.err = s.configureParticipantFilter(admission, rpcCtx, proc, conn, func(filter *rpc.BusParticipantFilter) error {
			call.calledRPC = true
			return conn.SendConfigure(rpcCtx, sections, claims, catalog, filter)
		})
		stop()
		end()
		s.clearConfigureConfig(scoped)
		close(call.done)

		// A timely reader consumes call under the transaction lock. If it
		// already timed out, finish recovery now, using this same response.
		if admission.Err() == nil {
			return
		}
		if err := s.txLock.acquireFor(s.Context(), txHolder{work: txWorkRemovalRecovery, plugin: proc.Name()}); err != nil {
			return
		}
		defer s.txLock.release()
		if attempt.configure != call {
			return
		}
		if err := s.completeRemovalRecovery(s.Context(), proc, attempt); err != nil {
			logRemovalUnrecovered(proc.Name(), err)
		}
	})
	return s.waitRemovalConfigure(ctx, admission, proc, attempt)
}

func removalConfigureBudget(proc *process.Process) time.Duration {
	if timeout := proc.Config().StageTimeout; timeout != 0 {
		return timeout
	}
	return stage1.StageTimeoutFromEnv()
}

// A retry joins the same Configure. Expiring the local wait releases the
// transaction lock without affecting the RPC, its bound tree or the process.
func (s *Server) waitRemovalConfigure(ctx, wait context.Context, proc *process.Process, attempt *pluginRemoval) error {
	call := attempt.configure
	select {
	case <-call.done:
	case <-wait.Done():
		select {
		case <-call.done:
		default:
			return wait.Err()
		}
	}
	attempt.configure = nil
	if s.removalSuperseded(proc, attempt) {
		return nil
	}
	if call.err == nil {
		return nil
	}
	if !proc.PluginEnded() && (!call.calledRPC || !removalConnectionFailed(proc, call.err)) {
		return call.err
	}
	// A physical disconnect after the original live Bye refusal uses the
	// existing failure policy. A caller's deadline never reaches this path.
	if err := s.finishFailedPluginRemoval(proc, attempt); err != nil {
		return err
	}
	return s.restoreRemovedPlugin(ctx, proc, attempt)
}
