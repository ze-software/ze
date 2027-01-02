// Design: docs/architecture/hub-architecture.md -- SIGHUP config reload orchestration
// Related: main.go -- runYANGConfig starts reload goroutine
// Related: source_access.go -- compiles and composes source access policies for reload

package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/engine"
	"github.com/ze-software/ze/internal/component/kernelcap"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	zepki "github.com/ze-software/ze/internal/component/pki"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/runningconfig"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/opid"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// reloadSelection is the candidate plugin selection LoadConfig judged and
// diskConfigLoaders passes beside the parsed tree to Server.ReloadConfigWithSelection.
type reloadSelection = []zePlugin.PluginConfig

// diskConfigLoaders builds the two config loaders the SIGHUP path runs on:
// the map-plus-selection one the plugin server takes as its ConfigLoader (diff
// + plugin reload) and the map-plus-tree-plus-selection one doReloadContext
// passes to runReloadContext.
//
// Both go through zeconfig.LoadConfig, which is where the config transforms
// live: the ze:validate custom validators, data-plane verdict, and ze:bcrypt
// password hashing. LoadConfig keeps the exact candidate plugin selection its
// verdict judged (LoadConfigResult.CandidateSelection), and both loaders carry
// that selection unchanged beside the tree to pluginserver.Server so reload's
// writer judgement reads the verdict's own selection and never boot-time
// s.config.Plugins.
//
// Candidate reads precede the explicitly selected source. Read errors are fatal,
// never a reason to choose another authority.
//
// started holds the external plugins the daemon booted with, as the first pass
// answered them (zeconfig.FirstPass, External). Every reload reads the config
// through this loader, so it is where a reload whose config declares other
// external plugins is refused, whole, before the full parse. The same
// boundary rejects changes to the boot CA selection before applying the
// environment. plugins is the
// command line's list, the same for boot and for every reload, so a
// command-line plugin never differs.
//
// This is a named function rather than a closure inside runYANGConfig so a test
// can drive the loader the daemon actually uses. A test that builds its own
// closure proves only that the test can call LoadConfig.
func diskConfigLoaders(store storage.Storage, configPath string, plugins []string, started []zePlugin.PluginConfig, running func() map[string]any, bootCA zepki.LocalCASource) (
	loadMap pluginserver.ConfigLoader,
	loadBoth func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error),
) {
	readAndParse := func() (*zeconfig.LoadConfigResult, error) {
		reloadData, readErr := storage.ReadReloadConfig(store, configPath)
		if readErr != nil {
			return nil, fmt.Errorf("read config: %w", readErr)
		}
		var accepted map[string]any
		if running != nil {
			accepted = running()
		}
		return parseReloadConfigText(string(reloadData), configPath, plugins, started, accepted, bootCA)
	}
	loadBoth = func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error) {
		result, err := readAndParse()
		if err != nil {
			return nil, nil, nil, err
		}
		// The running authority retains inactive intent as well as list order.
		// Plugin sections project the same map back to active-only data.
		return result.Tree.ToRunningMap(), result.Tree, result.CandidateSelection, nil
	}
	loadMap = func() (map[string]any, []zePlugin.PluginConfig, error) {
		m, _, selection, err := loadBoth()
		return m, selection, err
	}
	return loadMap, loadBoth
}

func parseReloadConfigText(text, configPath string, plugins []string, started []zePlugin.PluginConfig, accepted map[string]any, bootCA zepki.LocalCASource) (*zeconfig.LoadConfigResult, error) {
	// The declarations precede full parsing, so a newly declared external
	// section receives the existing restart refusal even without its schema.
	firstPass, firstPassErr := zeconfig.FirstPass(text, configPath, plugins)
	if firstPassErr == nil {
		if refusal := pluginserver.RefuseChangedDeclarations(started, firstPass.External); refusal != nil {
			return nil, refusal
		}
	}
	if refusal := refuseLocalCAReload(bootCA, text, firstPass); refusal != nil {
		return nil, refusal
	}
	result, err := zeconfig.LoadReloadConfig(text, configPath, plugins, accepted)
	if err != nil {
		return nil, err
	}
	if firstPassErr != nil {
		return nil, unreadDeclarationsRefusal(firstPassErr)
	}
	if !result.HasCandidateSelection {
		return nil, errors.New("loaded config carries no judged plugin selection")
	}
	return result, nil
}

// unreadDeclarationsRefusal refuses a reload whose config the full parse
// accepted and the first pass refused. The two parse the `plugin` block with
// the same schema nodes, so this is a Ze defect; the reload cannot say whether
// the plugin declarations changed, and a reload that cannot say refuses.
func unreadDeclarationsRefusal(firstPassErr error) error {
	slog.Error("the first pass refused a reload's config the full parse accepted, so the reload cannot compare "+
		"its plugin declarations with the ones ze started with. This is a Ze defect: report it",
		"error", firstPassErr, "code", diagnostic.CodeDoctorInternalDefect)
	return opererr.Wrap(firstPassErr,
		"the reload was refused: ze could not read the plugin declarations of the new config",
		"ze refuses a reload that changes the external plugins it runs, and it could not compare them. "+
			"This is a Ze defect, to report with the config; ze keeps the config it was running. What refused the declarations",
		"restart ze")
}

// handleSIGHUPReload is the SIGHUP reload worker. Reads signals from reloadCh
// and runs signalReload for each: stage the config source, reload the plugins
// and the shared ConfigProvider from it, fan Reload out to every registered
// subsystem (engine.Reload) so diff-able knobs hot-apply, then record it.
// Lifecycle goroutine (one-time, runs for daemon lifetime).
//
// A SIGHUP that finds another config transaction holding the lock (a commit,
// an API reload) is queued: the worker waits for that transaction to end, with
// success or failure, and then runs the reload once (awaitConfigTransaction).
// The holder's end is the only event that can start the queued reload. Waiting
// for the next SIGHUP instead left an operator's edit unapplied, with nothing
// reported, until an unrelated signal came.
//
// reloads is the daemon's signal-reload mutex, shared with request reload
// (newRequestReloadFunc).
//
// It closes done when reloadCh is closed or ctx is canceled and the reload it
// was running has reported. Shutdown waits on that (awaitReloadWorker), so a
// SIGTERM racing a SIGHUP does not take the verdict with it.
func handleSIGHUPReload(ctx context.Context, reloadCh <-chan os.Signal, done chan<- struct{}, reloads *sync.Mutex, s *pluginserver.Server, eng *engine.Engine, cp *zeconfig.Provider, store storage.Storage, configPath string, load func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error), lm *listenerMigrator, recorder audit.Recorder) {
	defer close(done)

	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-reloadCh:
			if !ok {
				return
			}
		}
		if ctx.Err() != nil {
			return
		}
		fmt.Fprintf(os.Stderr, "received SIGHUP, reloading config...\n")
		trigger := "SIGHUP"
		// Each pass follows the end of another config transaction, so the loop
		// ends when one attempt finds the lock free or shutdown begins.
		for {
			err := sighupReload(ctx, reloads, s, eng, cp, store, configPath, load, lm, recorder, trigger)
			if !errors.Is(err, pluginserver.ErrReloadInProgress) {
				break
			}
			fmt.Fprintf(os.Stderr, "transaction in progress, queuing SIGHUP...\n")
			if !awaitConfigTransaction(ctx, s, reloadCh) {
				return
			}
			fmt.Fprintf(os.Stderr, "replaying queued SIGHUP...\n")
			trigger = "queued SIGHUP"
		}
	}
}

// sighupReload runs signalReload for the SIGHUP worker under reloads, waiting
// for a request reload that holds it, so a SIGHUP queues rather than drops. It
// audits the reload, prints every error except ErrReloadInProgress, which it
// returns unprinted so the caller can queue the reload, and announces success
// with reloadComplete. trigger names the reload in the audit log.
func sighupHistoryTrigger(trigger string) string {
	if trigger == "queued SIGHUP" {
		return "queued-sighup"
	}
	return "sighup"
}

func sighupReload(ctx context.Context, reloads *sync.Mutex, s *pluginserver.Server, eng *engine.Engine, cp *zeconfig.Provider, store storage.Storage, configPath string, load func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error), lm *listenerMigrator, recorder audit.Recorder, trigger string) error {
	ctx, opID := opid.Ensure(ctx)
	if _, ok := sourceaccess.CommitOriginFromContext(ctx); !ok {
		ctx = sourceaccess.WithCommitOrigin(ctx, sourceaccess.LocalCommitOrigin())
	}
	reloads.Lock()
	err := signalReload(withReloadTrigger(ctx, sighupHistoryTrigger(trigger)), s, eng, cp, store, configPath, load, lm)
	reloads.Unlock()
	if errors.Is(err, pluginserver.ErrReloadInProgress) {
		return err
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "reload error: %v\n", err)
		return err
	}
	recordDaemonReloadAuditWithOp(recorder, "system", "signal", audit.System, trigger, opID)
	if gnmiReloadNotify != nil {
		gnmiReloadNotify()
	}
	reloadComplete()
	return nil
}

// newCommitReloadFunc builds the reload of a change the daemon wrote itself
// (an SSH, web or API commit, an upload, a confirmed-commit revert), which the
// hub binds to the configuration mutation owner. ready is the plugin startup
// wait: SSH serves before the last plugin has started, so a commit can arrive
// during the startup, and it then waits for it (waitStartedForChange). The
// owner admits the reload through the shutdown gate, so ctx ends with the
// daemon's stop.
func newCommitReloadFunc(ready func(context.Context) error, s *pluginserver.Server, eng *engine.Engine, cp *zeconfig.Provider, store storage.Storage, configPath string, load func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error), lm *listenerMigrator) func(context.Context) error {
	return func(ctx context.Context) error {
		if err := waitStartedForChange(ctx, ready); err != nil {
			return err
		}
		if err := doReloadContext(ctx, reloadSourceCommit, s, eng, cp, store, configPath, load, lm); err != nil {
			return err
		}
		if gnmiReloadNotify != nil {
			gnmiReloadNotify()
		}
		return nil
	}
}

// newRequestReloadFunc builds the `request reload` handler the hub wires as the
// plugin server's FullReloadFunc (ze-plugin:system-daemon-reload, sent by
// `ze config edit --reload`). That RPC announces an edit the operator made to
// the file, as SIGHUP does, so it runs signalReload under the same per-daemon
// reloads mutex. It takes the mutex with TryLock and answers
// ErrReloadInProgress when another signal reload holds it, as the RPC always
// has: waiting would deadlock a plugin that sends it from inside its own
// apply. It does not audit: the dispatcher already records the RPC with the
// real caller. gate and ready are the commit reloads' shutdown gate and plugin
// startup wait; notify, when set, runs after a successful reload. The reload
// runs under the gate's shutdown scope (reloadGate.admit), so the daemon's stop
// stands it down and its caller is answered with stoodDownAnswer.
func newRequestReloadFunc(gate *reloadGate, reloads *sync.Mutex, ready func(context.Context) error, notify func(), s *pluginserver.Server, eng *engine.Engine, cp *zeconfig.Provider, store storage.Storage, configPath string, load func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error), lm *listenerMigrator) pluginserver.FullReloadFunc {
	return func(ctx context.Context) error {
		ctx, leave, admitted := gate.admit(ctx)
		if !admitted {
			return errDaemonStopping
		}
		defer leave()
		if err := waitStartedForChange(ctx, ready); err != nil {
			return stoodDownAnswer(ctx, err)
		}
		if !reloads.TryLock() {
			return pluginserver.ErrReloadInProgress
		}
		err := signalReload(withReloadTrigger(ctx, "request-reload"), s, eng, cp, store, configPath, load, lm)
		reloads.Unlock()
		if err != nil {
			return stoodDownAnswer(ctx, err)
		}
		if notify != nil {
			notify()
		}
		return nil
	}
}

// signalReload reloads the config source the operator wrote. It is the one
// implementation behind both triggers that announce such an edit: SIGHUP
// (sighupReload) and `request reload` (newRequestReloadFunc). It stages the
// source as the candidate and reloads it as reloadSourceSignal, so promotion
// records it without writing the file. The caller MUST hold the daemon's
// reloads mutex, so the staging of one reload and the reload itself never
// interleave with another's: a request reload could otherwise load the
// candidate a SIGHUP had staged but not yet applied, or refuse on it with
// ErrCandidateExists. ErrReloadInProgress is returned as is.
func signalReload(ctx context.Context, s *pluginserver.Server, eng *engine.Engine, cp *zeconfig.Provider, store storage.Storage, configPath string, load func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error), lm *listenerMigrator) error {
	if err := stageSIGHUPCandidate(store, configPath); err != nil {
		return err
	}
	err := doReloadContext(ctx, reloadSourceSignal, s, eng, cp, store, configPath, load, lm)
	if err != nil {
		updateRescueMarkOnRefusal(configPath, err)
	}
	return err
}

// awaitConfigTransaction waits for the config transaction holding the lock to
// end. It returns true when the queued reload can run, and false when shutdown
// began first: ctx is canceled or reloadCh is closed. A SIGHUP read meanwhile
// is coalesced into the queued reload, which reads the config source when it
// runs, so it applies every edit the coalesced signal announced.
func awaitConfigTransaction(ctx context.Context, s *pluginserver.Server, reloadCh <-chan os.Signal) bool {
	held := s.ConfigTransactionDone()
	for held != nil {
		select {
		case <-held:
			held = nil
		case _, open := <-reloadCh:
			if !open {
				return false
			}
		case <-ctx.Done():
			return false
		}
	}
	// The transaction can end at the instant shutdown begins, and select picks
	// either ready case, so shutdown is asked once more before the reload runs.
	select {
	case _, open := <-reloadCh:
		if !open {
			return false
		}
	default:
	}
	return ctx.Err() == nil
}

// reloadGate owns every configuration operation that runs on a request
// goroutine (SSH upload, web source commit, commit reload, API full reload,
// managed commit and the confirmed-commit revert), from its admission to its
// return. The shared mutation owner admits before source reads or writes.
//
// It is also the one owner of their cancel at daemon stop. admit opens a
// shutdown scope for the operation (transaction.WithShutdownScope) and keeps
// its cancel function until the operation leaves. standDown ends every scope
// held with transaction.ErrShutdown, so a reload the stop interrupts emits no
// rollback, and one already rolling back stops waiting for a silent plugin
// and restarts none. An ordinary end of the caller's context ends no scope,
// so a rollback it started still runs to its own bound.
//
// The stop order is fenceCommitReloads: close admission and join, and stand
// down what is still running when the grace ends. Safe for concurrent use.
type reloadGate struct {
	mu     sync.Mutex
	closed bool
	wg     sync.WaitGroup
	// standDowns holds the scope cancel of each operation admit let in, keyed
	// by its admission number. An entry leaves with its operation, so the map
	// is bounded by the operations in flight.
	standDowns map[uint64]context.CancelCauseFunc
	// admissions numbers the operations admit let in.
	admissions uint64
}

// errDaemonStopping is the refusal a commit reload gets once shutdown began.
var errDaemonStopping = errors.New("daemon is shutting down; config reload refused")

// enter admits one operation that runs no reload; its caller MUST call leave
// when it returns. It returns false once close or standDown has run. An
// operation that reloads enters through admit, which also gives the stop its
// cancel.
func (g *reloadGate) enter() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return false
	}
	g.wg.Add(1)
	return true
}

// leave releases one operation enter admitted.
func (g *reloadGate) leave() { g.wg.Done() }

// admit admits one operation and returns the context it MUST run under: ctx
// inside a shutdown scope whose cancel the gate holds until the operation
// leaves. The caller MUST call the returned leave function when the operation
// returns. admitted is false once close or standDown has run, and the other
// two results are then nil.
func (g *reloadGate) admit(ctx context.Context) (scoped context.Context, leave func(), admitted bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil, nil, false
	}
	g.wg.Add(1)
	scoped, endScope := transaction.WithShutdownScope(ctx)
	g.admissions++
	admission := g.admissions
	if g.standDowns == nil {
		g.standDowns = make(map[uint64]context.CancelCauseFunc)
	}
	g.standDowns[admission] = endScope
	return scoped, func() {
		g.mu.Lock()
		delete(g.standDowns, admission)
		g.mu.Unlock()
		// The operation is over: release the scope. After standDown this is
		// a second cancel, which changes nothing.
		endScope(nil)
		g.wg.Done()
	}, true
}

// standDown refuses later operations and cancels every operation admit let in
// that is still running, with transaction.ErrShutdown as the cause. It does
// not wait for them: close does. Only a daemon stop calls it. It is
// idempotent.
func (g *reloadGate) standDown() {
	g.mu.Lock()
	g.closed = true
	running := make([]context.CancelCauseFunc, 0, len(g.standDowns))
	for _, endScope := range g.standDowns {
		running = append(running, endScope)
	}
	g.mu.Unlock()
	// Canceled outside the lock: an operation that unwinds calls leave, which
	// takes it.
	for _, endScope := range running {
		endScope(transaction.ErrShutdown)
	}
}

// close refuses later operations and waits for admitted ones. It is idempotent.
func (g *reloadGate) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	g.wg.Wait()
}

// stoodDown reports whether the daemon's stop ended the operation that ran
// under ctx, a context admit returned, and failed with err. The error names
// the shutdown when the config transaction was the step it interrupted. The
// context's cause names it when another step was: the wait for plugin
// startup, a subsystem reload. A context keeps its first cause, so a caller
// that went away before the stop reads as an ordinary cancellation there, and
// only the transaction's error can still name the shutdown.
func stoodDown(ctx context.Context, err error) bool {
	if errors.Is(err, transaction.ErrShutdown) {
		return true
	}
	return errors.Is(context.Cause(ctx), transaction.ErrShutdown)
}

// The operator's answer for a configuration change the daemon's stop ended.
// The change may be saved or not: the stop can arrive before the plugins
// applied it, or after, while the hub published it. So the answer claims
// neither and names the check. Every surface shares these parts.
const (
	stoodDownProblem = "the configuration change was interrupted because ze is stopping"
	stoodDownWhy     = "ze ended the change before it was complete, so it may not be saved. " +
		"After ze starts again, check the configuration it runs and commit the change again if it is missing"
	stoodDownFix = "show config running"
)

// stoodDownAnswer turns the failure of an operation the daemon's stop ended
// into the operator's answer, and returns every other result as it is: nil
// when the operation finished before the stop reached it, err when it failed
// for a reason of its own. The answer keeps err as its evidence, so
// errors.Is still finds transaction.ErrShutdown.
func stoodDownAnswer(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if !stoodDown(ctx, err) {
		return err
	}
	return opererr.Wrap(err, stoodDownProblem, stoodDownWhy+". What ended it", stoodDownFix)
}

// reloadShutdownGrace gives the running reload time to finish before shutdown
// cancels it. Cancellation still requires a join before closing its resources.
const reloadShutdownGrace = 3 * time.Second

// awaitReloadWorker cancels an overdue worker and waits for its cleanup to finish.
// Plugin callbacks and candidate publication borrow the daemon's resources until
// done closes. A second termination signal remains available for a forced exit.
func awaitReloadWorker(done <-chan struct{}, grace time.Duration, cancel context.CancelFunc) {
	select {
	case <-done:
	case <-time.After(grace):
		fmt.Fprintf(os.Stderr, "shutdown: canceling config reload after %s; waiting for cleanup\n", grace)
		cancel()
		<-done
	}
}

// fenceCommitReloads is the daemon stop's wait for the configuration changes
// that run on request goroutines. It stops window, the confirmed-commit
// window, and then closes gate, in that order: the window's worker runs the
// commits and the revert, and each of them reloads through gate, so a gate
// closed first would refuse a revert already decided.
//
// The wait is bounded as the SIGHUP worker's is (awaitReloadWorker): a change
// still running after grace is stood down with transaction.ErrShutdown
// (reloadGate.standDown), which also closes admission, and the join that
// follows is short because a transaction stood down that way waits for no
// plugin. Without the stand-down a stop waited the whole apply or rollback
// deadline of a commit on one silent plugin, and a broken-plugin answer
// arriving meanwhile restarted a plugin the stop was about to end.
//
// closeCommitReloads runs on the one-time join goroutine of this stop, not a
// worker: it ends when the window's worker and every admitted operation have
// returned, which awaitReloadWorker waits for before it returns.
func fenceCommitReloads(window *confirm.Window, gate *reloadGate, grace time.Duration) {
	fenced := make(chan struct{})
	go closeCommitReloads(window, gate, fenced)
	awaitReloadWorker(fenced, grace, gate.standDown)
}

// closeCommitReloads stops window, closes gate and waits for both, then closes
// fenced. It is the join of fenceCommitReloads, which starts it once per
// daemon stop and waits on fenced; reloadGate.standDown is what ends an
// operation it would otherwise wait on.
func closeCommitReloads(window *confirm.Window, gate *reloadGate, fenced chan<- struct{}) {
	defer close(fenced)
	stopConfirmWindow(window)
	gate.close()
}

// reloadCompleteLine is the stable line a finished SIGHUP reload prints on
// stderr. Until it existed a successful reload printed NOTHING, so "received
// SIGHUP, reloading config..." was the daemon's last word whether the reload
// took a millisecond or never finished.
//
// Two consequences, both real:
//   - an operator could not tell a completed reload from a wedged one;
//   - no functional test could fence on completion, so every reload .ci raced
//     its own teardown. Under load the daemon was killed mid-reload, leaving a
//     partial atomic write (a stray `.ze-storage-*` frame in the folder that
//     holds the store, which the next owner open now removes) and no
//     meta/config/rollback pointer, which is what made `commit-transactional`
//     and its neighbors look like flaky "load-sensitive" tests rather than a
//     missing signal.
//
// The phrase is "sighup reload complete" and NOT the obvious "reload complete"
// because the latter is a SUBSTRING of an existing log line,
// `logger().Info("config reload completed")` (plugin/server/reload.go). That
// line is emitted INSIDE ReloadConfig -- before applyLoadedTreeToProvider,
// the subsystem reload, and critically before storage.PromoteCandidate writes
// meta/config/active and meta/config/rollback. It is suppressed at the default
// WARN level, so a `contains=reload complete` fence would work today purely by
// accident; the first .ci raising the level to info would fence on the EARLIER
// line, tear the daemon down mid-promotion, and reintroduce exactly the race
// this marker exists to kill -- while reporting green.
//
// Keep it stable and keep it non-colliding: .ci tests fence with
// `await=stderr:contains=sighup reload complete` (ai/rules/cli.md --
// one stable phrase per outcome, and no phrase a prefix of another).
const reloadCompleteLine = "sighup reload complete\n"

// reloadComplete announces that a SIGHUP reload finished successfully. BOTH
// SIGHUP reload loops in this binary call it: handleSIGHUPReload (YANG/BGP
// config) and the orchestrator loop in main.go (hub config), which Run selects
// between on zeconfig.ProbeConfigType. A reload path that does not call it is
// invisible to operators and un-fenceable by tests.
func reloadComplete() {
	if _, err := os.Stderr.WriteString(reloadCompleteLine); err != nil {
		return // stderr is gone; there is nowhere left to report it
	}
}

func recordDaemonReloadAudit(recorder audit.Recorder, actor, remoteAddr, surface, detail string) { //nolint:unparam // surface is always System today but callers should state intent
	recordDaemonReloadAuditWithOp(recorder, actor, remoteAddr, surface, detail, "")
}

func recordDaemonReloadAuditWithOp(recorder audit.Recorder, actor, remoteAddr, surface, detail, opID string) {
	if recorder == nil {
		return
	}
	if err := recorder.Record(audit.Entry{
		Actor:      actor,
		RemoteAddr: remoteAddr,
		Surface:    surface,
		Action:     audit.ActionDaemonReload,
		Detail:     detail,
		Outcome:    audit.OutcomeSuccess,
		OpID:       opID,
	}); err != nil {
		slogutil.Logger("audit").Warn("audit record failed", "code", "doctor-audit-record-failed", "action", audit.ActionDaemonReload, "error", err)
	}
}

type reloadTriggerContextKey struct{}

func withReloadTrigger(ctx context.Context, trigger string) context.Context {
	if trigger == "" {
		return ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, reloadTriggerContextKey{}, trigger)
}

func reloadTriggerFrom(ctx context.Context, source reloadSource) string {
	if ctx != nil {
		if trigger, ok := ctx.Value(reloadTriggerContextKey{}).(string); ok && trigger != "" {
			return trigger
		}
	}
	switch source {
	case reloadSourceCommit:
		return "commit"
	case reloadSourceSignal:
		return "sighup"
	case reloadSourceUnspecified:
		return reloadSourceUnknown
	default:
		return reloadSourceUnknown
	}
}

// reloadSourceUnknown names a reload whose source is not set.
const reloadSourceUnknown = "unknown"

// reloadSource names who authored the candidate a reload promotes, which
// decides whether promotion may write the explicit config file. The caller
// states it: the bytes cannot, because a file the operator wrote back to the
// accepted bytes looks exactly like a file nobody touched.
type reloadSource uint8

const (
	reloadSourceUnspecified reloadSource = iota
	// reloadSourceCommit: the daemon wrote the candidate (SSH, web, API or
	// managed commit), so promotion publishes it to the file.
	reloadSourceCommit
	// reloadSourceSignal: SIGHUP staged the candidate from the file the
	// operator wrote, so promotion records it and leaves the file alone.
	reloadSourceSignal
)

// promoteReloadCandidate promotes the candidate a successful reload applied,
// by the rule its source owns.
func promoteReloadCandidate(source reloadSource, store storage.Storage, configPath string) error {
	var err error
	switch source {
	case reloadSourceCommit:
		err = promoteConfigCandidate(store, configPath)
	case reloadSourceSignal:
		err = promoteSignalCandidate(store, configPath)
	case reloadSourceUnspecified:
		panic("BUG: reload promotion with an unspecified source")
	default:
		panic("BUG: reload promotion with an unknown source")
	}
	if err != nil {
		return err
	}
	endEarlierConfiguration(store, configPath)
	return nil
}

// endEarlierConfiguration ends the state of a daemon that runs an earlier
// configuration, after a start that refused the text or after the recovery of
// a downgrade, and records the accepted version as the recovery one. In an
// ordinary run it only records.
//
// The caller MUST call it after the accepted version is the active one on
// disk, and never for a refused change: recordRecoveryIfSettled reads the
// active pointer. It records nothing while activeRescue is set, so endRescue
// comes first.
func endEarlierConfiguration(store storage.Storage, configPath string) {
	window := daemonConfirmWindow.Load()
	if activeRescue.Load() != nil {
		endRescue(store, window)
	}
	clearDowngradeRecovery()
	if recErr := recordRecoveryIfSettled(store, configPath, window); recErr != nil {
		slogutil.Logger("daemon.reload").Warn("could not record recovery config pointer after reload", "source", configPath, "error", recErr, "code", diagnostic.CodeDoctorInternalDefect)
	}
}

// promotionRefusal answers a reload whose runtime applied and whose candidate
// promoteReloadCandidate could not publish. This is where a commit whose
// config cannot be saved is reported: the transaction coordinator writes no
// file, and the caller puts the previous runtime back rather than run a config
// that a restart would not load. A restore that fails is added to the answer by
// withUnwind, on its own line before the fix.
func promotionRefusal(cause error) error {
	return opererr.Wrap(cause,
		"reload: promote candidate: the change could not be saved, so ze refused it",
		"ze puts back the config it ran before because the save failed",
		"run ze doctor, fix what it reports (disk space, store integrity), then apply the change again")
}

// doReload is a test entry point: doReloadContext under a background context,
// promoting as a commit (reloadSourceCommit). No production path calls it.
func doReload(s *pluginserver.Server, cp *zeconfig.Provider, store storage.Storage, configPath string, load func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error), lm *listenerMigrator) error {
	return doReloadContext(context.Background(), reloadSourceCommit, s, nil, cp, store, configPath, load, lm)
}

// doReloadContext performs a single config reload and records the "reload
// processed" fence that `show system reload | status` surfaces. source states who
// authored the candidate: reloadSourceSignal from signalReload (SIGHUP and
// `request reload`), reloadSourceCommit from every daemon-authored commit.
//
// The fence is marked HERE, around the whole of runReloadContext, rather than inside
// pluginserver.Server.reloadConfig, because a reload's rejections are decided
// by the subsystems engine.Reload fans out to (e.g. l2tp refusing a listener
// rebind), which runs after ReloadConfig. Marking at the plugin-server layer
// would advance the fence before those rejections had happened, and an observer
// polling it could read state the reload had not finished touching.
//
// ErrReloadInProgress is deliberately NOT marked: that reload never ran: it is
// queued, handleSIGHUPReload runs it when the holder's transaction ends, and
// that run marks it. Marking
// it here would fence an observer on a reload that had not been processed.
func doReloadContext(ctx context.Context, source reloadSource, s *pluginserver.Server, eng *engine.Engine, cp *zeconfig.Provider, store storage.Storage, configPath string, load func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error), lm *listenerMigrator) error {
	startedAt := time.Now().UTC()
	ctx, opID := opid.Ensure(ctx)
	trigger := reloadTriggerFrom(ctx, source)
	trace := &pluginserver.ReloadTrace{}
	ctx = pluginserver.WithReloadTrace(ctx, trace)

	err := runReloadContext(ctx, source, s, eng, cp, store, configPath, load, lm)
	if s != nil {
		if !errors.Is(err, pluginserver.ErrReloadInProgress) {
			finishedAt := time.Now().UTC()
			outcome := pluginserver.ReloadOutcomeApplied
			errStr := ""
			if err != nil {
				outcome = pluginserver.ReloadOutcomeFailed
				errStr = err.Error()
			}
			roots, txState, plugins := trace.Snapshot()
			durationMS := max(finishedAt.Sub(startedAt).Milliseconds(), 0)
			s.MarkReloadProcessedWithRecord(pluginserver.ReloadRecord{
				OpID:         opID,
				Trigger:      trigger,
				Outcome:      outcome,
				StartedAt:    startedAt,
				FinishedAt:   finishedAt,
				DurationMS:   durationMS,
				ChangedRoots: roots,
				TxState:      txState,
				Plugins:      plugins,
				Error:        errStr,
			})
			if err != nil {
				slogutil.Logger("daemon.reload").WarnContext(ctx, "config reload failed",
					"code", pluginserver.CodeDoctorConfigReloadRefused,
					"trigger", trigger, "operation-id", opID, "error", err)
			} else {
				slogutil.Logger("daemon.reload").InfoContext(ctx, "config reload applied",
					"trigger", trigger, "operation-id", opID)
			}
		}
	}
	return err
}

// runReload is a test entry point: runReloadContext with no store, so no
// candidate and no fence. No production path calls it.
func runReload(s *pluginserver.Server, cp *zeconfig.Provider, load func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error), lm *listenerMigrator) error {
	return runReloadContext(context.Background(), reloadSourceCommit, s, nil, cp, nil, "", load, lm)
}

// runReloadContext performs a single config reload with a 30-second timeout.
//
// The load/plugin-apply/provider-refresh/subsystem-reload sequence runs in
// lock-step from a SINGLE tree snapshot:
//
//  1. load() reads and parses the config file once.
//  2. ReloadConfig(ctx, newTree) drives the plugin-server diff + plugin
//     verify/apply path with that tree (public API that accepts a
//     pre-parsed tree, so we don't re-read the file).
//  3. The shared ConfigProvider is refreshed root-by-root from the same
//     tree: new/changed roots are SetRoot'd, orphan roots (present in
//     cp but absent from newTree) get an empty map so watchers see the
//     removal.
//  4. engine.Reload(ctx) fans the refreshed provider out to every
//     registered subsystem so they hot-apply diff-able knobs (e.g.,
//     l2tp shared-secret / hello-interval).
//
// Keeping the tree single-sourced eliminates the race where the file
// changes between the plugin-server read and the subsystem read, and
// avoids redundant I/O + YANG parse on every SIGHUP.
//
// Production callers go through doReloadContext, which wraps this to record
// the reload fence.
func runReloadContext(ctx context.Context, source reloadSource, s *pluginserver.Server, eng *engine.Engine, cp *zeconfig.Provider, store storage.Storage, configPath string, load func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error), lm *listenerMigrator) (result error) {
	ctx = withOpenWindow(ctx)
	filterRestore := liveFilterRestoreFrom(ctx)
	ordinaryCandidate := filterRestore == nil && store != nil && configPath != "" && configPath != "-"
	if filterRestore != nil {
		if err := filterRestore.stage.CheckCandidate(); err != nil {
			return err
		}
		load = func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error) {
			cfg := filterRestore.config
			return cfg.Tree.ToRunningMap(), cfg.Tree, cfg.CandidateSelection, nil
		}
	} else if ordinaryCandidate {
		if err := storage.RefusePendingFilterRestore(store, configPath); err != nil {
			return err
		}
	}
	candidateSet := false
	if ordinaryCandidate {
		_, _, ok, err := storage.ReadCandidateConfig(store, configPath)
		if err != nil {
			return fmt.Errorf("reload: read candidate: %w", err)
		}
		candidateSet = ok
	}
	clearCandidate := func() error {
		if !candidateSet {
			return nil
		}
		return clearUncommittedCandidate(store, configPath)
	}

	if load == nil {
		reloadCtx, reloadCancel := context.WithTimeout(ctx, 30*time.Second)
		defer reloadCancel()
		reloadCtx, acceptReload := s.DeferReloadAcceptance(reloadCtx)
		// stdin-config daemons have no reload source. Fall back to the
		// plugin server's own ReloadFromDisk (which also errors if no
		// loader is configured) so the error message stays familiar.
		err := s.ReloadFromDisk(reloadCtx)
		return opererr.Join(err, acceptReload(err == nil))
	}

	// The loader names the stage that refused (parse config, a validation
	// walk, a missing plugin), so the reload adds only that it was a reload.
	newTree, parsedTree, selection, loadErr := load()
	if loadErr != nil {
		return withUnwind(fmt.Errorf("reload: %w", loadErr), unwindStep{unwindCandidateCleanup, clearCandidate()})
	}
	// Refuse listener address conflicts including empty-list default endpoints
	// (AC-25) before any plugin apply, covering routers without BGP too.
	if parsedTree != nil {
		if schema, schemaErr := zeconfig.YANGSchema(); schemaErr == nil {
			if conflict := zeconfig.FindListenerConflict(zeconfig.CollectListenersWithDefaults(parsedTree, schema)); conflict != nil {
				return withUnwind(fmt.Errorf("reload: %w", &zeconfig.CodedError{
					Code: zeconfig.CodeConfigListenerConflict,
					Err:  conflict.Err,
				}), unwindStep{unwindCandidateCleanup, clearCandidate()})
			}
		}
	}
	// Extend the outer reload timeout by the inter-protocol routing stagger
	// allowance and any removed-instance drain timers so staggered or draining
	// commits never falsely hit the base 30s reload timeout.
	staggerAllowance := s.ReloadRoutingStaggerAllowance(newTree)
	runningBudgetTree := runningNetworkConfigForReload(cp, s)
	budgetRemoved, _ := networkinstance.RemovedOrTableChangedInstances(
		zeconfig.ActiveConfigMap(runningBudgetTree),
		zeconfig.ActiveConfigMap(newTree),
	)
	drainAllowance := removedInstanceDrainBudget(runningBudgetTree, budgetRemoved)
	reloadCtx, reloadCancel := context.WithTimeout(ctx, 30*time.Second+staggerAllowance+drainAllowance)
	defer reloadCancel()
	// The plugin transaction commits before listener migration and publication.
	// Only this whole-reload boundary may release irreversible plugin cleanup.
	reloadCtx, acceptReload := s.DeferReloadAcceptance(reloadCtx)
	acceptedDecision := false
	defer func() {
		if !acceptedDecision {
			if acceptErr := acceptReload(false); acceptErr != nil {
				result = opererr.Join(result, wrapIncompleteRollback(acceptErr))
			}
		}
	}()
	if ordinaryCandidate {
		if err := storage.RefusePendingFilterRestore(store, configPath); err != nil {
			return err
		}
	}
	// The same kernel capability gate the daemon start applies (main.go,
	// runYANGConfig), using RefuseForReload because the running daemon does not
	// hold CAP_SYS_MODULE to load missing modules on a vendor kernel (AC-13). It
	// runs BEFORE ReloadConfig, before the provider refresh and before
	// engine.Reload, so a reload into a configuration this kernel cannot carry is
	// refused with the running configuration still serving. The operator sees the
	// refusal through `ze config commit`.
	if capErr := kernelcap.RefuseForReload(parsedTree); capErr != nil {
		return withUnwind(fmt.Errorf("reload: kernel capability: %w", capErr), unwindStep{unwindCandidateCleanup, clearCandidate()})
	}
	// Refuse changes to any running endpoint's compiled `rib to` BEFORE PKI,
	// auth, and ReloadConfigWithSelection side effects (C-6, AC-15): routes
	// already sent by a running endpoint sit on one rail while later withdrawals
	// would take the other, so flipping `rib to` requires restarting ze.
	candidateBusCfg, candidateBusErr := zePlugin.ExtractBusConfigFromMap(newTree)
	if candidateBusErr != nil {
		return withUnwind(fmt.Errorf("reload: %w", candidateBusErr), unwindStep{unwindCandidateCleanup, clearCandidate()})
	}
	if err := s.RefuseChangedEndpointRIBTo(candidateBusCfg); err != nil {
		return withUnwind(fmt.Errorf("reload: %w", err), unwindStep{unwindCandidateCleanup, clearCandidate()})
	}
	// Refuse changes to immutable boot authentication/TLS settings on a running
	// looking glass or gNMI server BEFORE candidate PKI installation and BEFORE
	// ReloadConfigWithSelection so zero plugin callbacks run and accepted PKI,
	// listeners, and credentials remain untouched (AC-12).
	if lm != nil {
		if err := lm.checkLGAuthReload(parsedTree); err != nil {
			return withUnwind(fmt.Errorf("reload: %w", err), unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
		if err := lm.checkGNMIAuthReload(parsedTree); err != nil {
			return withUnwind(fmt.Errorf("reload: %w", err), unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
	}

	// Number this configuration the moment it is read. The acceptance tail uses
	// the number to refuse a chain built from a configuration a later reload has
	// already replaced (aaa_lifecycle.go, nextAAAConfigReadOrder).
	configOrder := nextAAAConfigReadOrder()

	pkiConfig, pkiErr := preparePKIConfig(parsedTree)
	if pkiErr != nil {
		return withUnwind(fmt.Errorf("reload: pki config: %w", pkiErr), unwindStep{unwindCandidateCleanup, clearCandidate()})
	}

	var priorProvider map[string]map[string]any
	if cp != nil {
		var snapErr error
		priorProvider, snapErr = snapshotProvider(cp)
		if snapErr != nil {
			return withUnwind(fmt.Errorf("reload: snapshot config provider: %w", snapErr), unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
	}

	// The certificate each hub TLS listener serves under the running config,
	// read before this reload changes anything. A reload that installs the
	// reloaded config's certificate on a listener and then fails puts these
	// back, once rollbackReload has put the running store back (R-3).
	var priorCertificates *listenerCertificateNames
	if priorProvider != nil {
		names, namesErr := runningListenerCertificates(priorProvider)
		if namesErr != nil {
			return withUnwind(fmt.Errorf("reload: read the running listener certificates: %w", namesErr), unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
		priorCertificates = names
	}

	// Capture the PKI config the store currently holds, so any failure after the
	// install below can put it back. Without this, a rejected reload would leave
	// the daemon serving the NEW certificates under the OLD config (R-3).
	var priorPKI *zepki.PKIConfig
	if priorProvider != nil {
		// Ask the STORE what it is serving rather than re-deriving it from the
		// provider snapshot. The snapshot holds plugin-facing maps, which carry
		// no leaf-list faithfully, so a config rebuilt from one comes back
		// without its intermediates and the restore would install a shorter
		// chain than the one it replaced. Snapshot shares the installed maps, so
		// handing it straight back to Load reinstalls exactly what was running.
		priorPKI = zepki.Snapshot()
	}

	// Preflight looking-glass listener addresses, candidate certificate
	// material (against the parsed candidate PKI config without touching the
	// installed store), per-endpoint transport verdict, and every surface's
	// source-access policy BEFORE zepki.Load or ReloadConfigWithSelection so a
	// refused reload preserves accepted PKI, addresses, policies, and
	// protocols intact (AC-17, AC-21).
	var candidateSourceAccess *hubSourceAccessPolicies
	if lm != nil && parsedTree != nil {
		var saErr error
		candidateSourceAccess, saErr = buildHubSourceAccessPolicies(parsedTree, lm.pluginHubListenHost())
		if saErr != nil {
			return withUnwind(fmt.Errorf("reload: %w", saErr), unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
	}
	lgConfig, lgConfigErr := lgListenerConfigFrom(parsedTree)
	if lgConfigErr != nil {
		return withUnwind(fmt.Errorf("reload: %w", lgConfigErr), unwindStep{unwindCandidateCleanup, clearCandidate()})
	}
	if len(lgConfig.listeners) > 0 && lgAsksForTLS(lgConfig.listeners) {
		if lgCertErr := lgCandidateCertificateProblem(pkiConfig, lgConfig.certName); lgCertErr != nil {
			return withUnwind(fmt.Errorf("reload: environment.looking-glass.certificate: %w", lgCertErr), unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
	}
	if lm != nil {
		if err := lm.checkLGTransport(lgConfig); err != nil {
			return withUnwind(fmt.Errorf("reload: %w", err), unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
	}

	// Install the new store BEFORE any consumer applies the new config. A
	// reference-style leaf (`certificate <name>` -> store entry) only resolves
	// within its own commit if the store is already the new one when the plugin
	// or subsystem asks (AC-10). Installing it last, as this used to, meant a
	// single commit that added a certificate AND referenced it resolved against
	// the PREVIOUS store and failed.
	if err := zepki.Load(pkiConfig); err != nil {
		return withUnwind(fmt.Errorf("reload: pki config: %w", err), unwindStep{unwindCandidateCleanup, clearCandidate()})
	}

	// Reject the commit when the web listener's certificate reference does not
	// resolve against the just-installed store (R-5). Checked here, before any
	// consumer applies, so the reload fails as a whole rather than leaving the
	// listener on a certificate the config no longer describes.
	webCertName := reloadWebCertificate(parsedTree)
	if webCertName != "" {
		if _, _, certErr := zepki.ServerTLSMaterial(webCertName); certErr != nil {
			return restorePKIAfter(priorPKI, clearCandidate,
				fmt.Errorf("reload: environment.web.certificate: %w", certErr))
		}
	}

	// Prepare the managed listener's certificate and serving declarations
	// against the just-installed PKI store before any consumer applies (AC-39).
	// Unresolved names, unparseable pairs, or an authority unable to replace a
	// serving named chain refuse the reload whole and restore the prior PKI.
	var managedPlan *managedhub.ManagedListenerPlan
	if lm != nil {
		if srv := lm.managedServer(); srv != nil {
			plan, planErr := prepareManagedReload(parsedTree, srv)
			if planErr != nil {
				return restorePKIAfter(priorPKI, clearCandidate, fmt.Errorf("reload: %w", planErr))
			}
			managedPlan = plan
		}
	}

	// The named next-hop ranges of the looking glass, read by the reader the
	// startup path uses, whatever the `enabled` leaf says. A list the reader
	// refuses stops the reload here, before anything is applied.
	lgNextHopRanges, lgNextHopRangesErr := zeconfig.ExtractLGNextHopRanges(parsedTree)
	if lgNextHopRangesErr != nil {
		return restorePKIAfter(priorPKI, clearCandidate, fmt.Errorf("reload: %w", lgNextHopRangesErr))
	}

	// When SSH listeners, SSH source access, or AAA config changed between
	// active and candidate trees, pass a ManagementApplyHook into the plugin
	// transaction so AAA + SSH apply at the Zone 2 -> 3 boundary (after
	// addressing settles, before routing protocols apply) and roll back
	// atomically if Zone 3 routing or outer publication fails. When unchanged,
	// pass no hook so SSH and AAA are never touched.
	sshListenerChanged := lm != nil && parsedTree != nil && lm.hasSSHChange(parsedTree)
	sshSourceAccessChanged := lm != nil && candidateSourceAccess != nil && lm.sshSourceAccessChanged(candidateSourceAccess.ssh)
	aaaAuthChanged := aaaBundle.Load() != nil && parsedTree != nil && aaaAuthenticationChanged(priorProvider, newTree)
	aaaLocalChanged := parsedTree != nil && localAAAConfigChanged(priorProvider, s, newTree)
	mgmtChanged := sshListenerChanged || sshSourceAccessChanged || aaaAuthChanged || aaaLocalChanged

	var mgmtAppliedInTx bool
	var txCandidateBundle *aaa.Bundle
	var txRetiredBundle *aaa.Bundle
	var txBundleInstalled bool
	defer func() {
		if txBundleInstalled {
			return
		}
		if txCandidateBundle == nil {
			return
		}
		if closeErr := txCandidateBundle.Close(); closeErr != nil {
			slogutil.Logger("aaa").Warn("aaa: abandoned zone-2 reload bundle close error", "error", closeErr, "code", pluginserver.CodeDoctorConfigReloadRefused)
		}
	}()

	txCtx := reloadCtx
	if mgmtChanged {
		mgmtHook := func(hookCtx context.Context) (func(context.Context) error, error) {
			aaaLog := slogutil.Logger("aaa")
			var priorIdentity *acceptedLocalIdentityState
			var priorBundle *aaa.Bundle
			var stagedBundle *aaa.Bundle
			var priorSSHPolicy *sourceaccess.Policy
			var sshPolicyChanged bool
			var undoSSHListener func(context.Context) error

			var undoOnce sync.Once
			var undoErr error
			runUndo := func(rbCtx context.Context) error {
				undoOnce.Do(func() {
					var errs []error
					if undoSSHListener != nil {
						if err := undoSSHListener(rbCtx); err != nil {
							errs = append(errs, err)
						}
					}
					if sshPolicyChanged && lm != nil {
						applySourceAccessPolicy(lm.sshHandle(), priorSSHPolicy)
					}
					if stagedBundle != nil {
						restoreStagedAAA(stagedBundle, priorBundle, aaaLog)
						stagedBundle = nil
						txCandidateBundle = nil
						txRetiredBundle = nil
					}
					if priorIdentity != nil {
						restoreManagementLocalIdentity(priorIdentity)
					}
					undoErr = errors.Join(errs...)
				})
				return undoErr
			}

			if aaaLocalChanged || aaaAuthChanged {
				if accepted := acceptedLocalIdentity.Load(); accepted != nil {
					if users, ok := accepted.resolveUsersFromTree(newTree); ok {
						candidateStore, authzErr := infra.ExtractAuthzStore(parsedTree)
						if authzErr != nil {
							return nil, fmt.Errorf("reload: candidate authorization config: %w", authzErr)
						}
						active := zeconfig.ActiveConfigMap(newTree)
						sysMap, _ := active["system"].(map[string]any)
						stagedIdentity := newAcceptedLocalIdentity(
							users,
							candidateStore,
							accepted.resolveCandidateUsers,
							accepted.apiToken,
						).withLoginSets(infra.ExtractLoginServices(sysMap)).withZefsUsers(accepted.zefsUsers)
						priorIdentity = stageManagementLocalIdentity(stagedIdentity)
					}
				}
			}

			if aaaAuthChanged {
				built, buildErr := buildAAABundle(parsedTree, nil, liveAcceptedLocalUsers, aaaLog)
				txCandidateBundle = built
				if buildErr != nil {
					_ = runUndo(hookCtx)
					return nil, fmt.Errorf("reload: rebuild aaa bundle: %w", buildErr)
				}
				prior, ok := stageReloadedAAA(built)
				if !ok {
					_ = runUndo(hookCtx)
					return nil, errDaemonStopping
				}
				stagedBundle = built
				priorBundle = prior
				txRetiredBundle = prior
				txBundleInstalled = true
			}

			if lm != nil && (sshSourceAccessChanged || sshListenerChanged) {
				priorSSHPolicy = lm.activeSSHSourceAccess()
				if candidateSourceAccess != nil && candidateSourceAccess.ssh != nil {
					composedSSH := sourceaccess.Compose(priorSSHPolicy, candidateSourceAccess.ssh)
					applySourceAccessPolicy(lm.sshHandle(), composedSSH)
					sshPolicyChanged = true
				}
				if sshListenerChanged {
					undo, err := lm.reloadSSHListener(hookCtx, parsedTree)
					if err != nil {
						_ = runUndo(hookCtx)
						return nil, fmt.Errorf("reload: ssh listener migration: %w", err)
					}
					undoSSHListener = undo
				}
				if candidateSourceAccess != nil && candidateSourceAccess.ssh != nil {
					applySourceAccessPolicy(lm.sshHandle(), candidateSourceAccess.ssh)
					sshPolicyChanged = true
				}
			}

			mgmtAppliedInTx = true
			return runUndo, nil
		}
		txCtx = pluginserver.WithManagementApplyHook(txCtx, mgmtHook)
	}

	runningMap := runningConfigMapForReload(priorProvider, s)
	removedInstances, removedErr := networkinstance.RemovedOrTableChangedInstances(
		zeconfig.ActiveConfigMap(runningMap),
		zeconfig.ActiveConfigMap(newTree),
	)
	if removedErr != nil {
		return restorePKIAfter(priorPKI, clearCandidate, fmt.Errorf("reload: %w", removedErr))
	}
	removedNames := networkinstance.InstanceNames(removedInstances)
	var restorePreTeardownListeners func(context.Context) error
	if len(removedNames) > 0 {
		preHook := func(hookCtx context.Context) (func(context.Context) error, error) {
			if s != nil {
				if s.IsStopping() {
					return nil, fmt.Errorf("instance drain preempted by daemon stop: %w", transaction.ErrShutdown)
				}
				round := s.BeginInstanceDrain(hookCtx, removedNames)
				if round.Plugins() > 0 {
					budgetMax := max(round.BudgetMax(), drainAllowance)
					if budgetMax <= 0 {
						budgetMax = 5 * time.Second
					}
					if budgetMax > drainCeiling {
						budgetMax = drainCeiling
					}
					drainStart := time.Now()
					deadline := drainStart.Add(budgetMax)
					drainCtx, drainCancel := context.WithDeadline(hookCtx, deadline)
					res := round.Run(drainCtx, rpc.DrainInput{
						Kind:             rpc.DrainKindStop,
						Deadline:         deadline,
						NetworkInstances: removedNames,
					})
					drainCancel()
					if res.Aborted {
						return nil, fmt.Errorf("instance drain preempted by daemon stop: %w", transaction.ErrShutdown)
					}
					if s.IsStopping() {
						return nil, fmt.Errorf("instance drain preempted by daemon stop: %w", transaction.ErrShutdown)
					}
				}
			}
			if lm != nil {
				undo, closeErr := lm.closeRemovedInstanceListeners(hookCtx, removedNames)
				if closeErr != nil {
					return nil, fmt.Errorf("reload: close removed instance listeners: %w", closeErr)
				}
				restorePreTeardownListeners = undo
				return undo, nil
			}
			return func(context.Context) error { return nil }, nil
		}
		txCtx = pluginserver.WithPreTeardownHook(txCtx, preHook)
	}

	txCtx = attachVerifyOrigin(txCtx)
	var pluginReloadErr error
	if filterRestore != nil {
		pluginReloadErr = s.ReloadConfigWithFilterRestore(txCtx, newTree, selection, pluginserver.FilterRestorePlan{
			OwnerRoots: filterRestore.owners, BGPFilterOwners: filterRestore.bgpOwners,
			StatePublishers: filterRestore.statePublishers,
			Lookup:          filterRestore.stage.Lookup, KeysPage: filterRestore.stage.KeysPage,
			Prepare: filterRestore.prepare, Cutover: filterRestore.cutover,
		})
	} else {
		pluginReloadErr = s.ReloadConfigWithSelection(txCtx, newTree, selection)
	}
	if pluginReloadErr != nil {
		return withUnwind(pluginReloadErr,
			unwindStep{unwindPKIRestore, restorePKI(priorPKI)}, unwindStep{unwindCandidateCleanup, clearCandidate()})
	}

	if cp != nil {
		applyLoadedTreeToProvider(cp, newTree)
	}

	// Stage credentials and policy from the candidate provider roots, but keep
	// the accepted generation published while every remaining reload step can
	// still fail. The resolver belongs to the accepted state and carries the
	// fixed zefs boot snapshot, so config-over-zefs precedence is identical to
	// boot without authentication reading ConfigProvider directly.
	var candidateIdentity *acceptedLocalIdentityState
	// One attempt for the whole reload. Every rollback below gets it, also the
	// ones that run before Apply, where it has nothing to undo.
	var subsystems *engine.ReloadAttempt
	if eng != nil {
		origin := transaction.ReloadOriginFrom(ctx)
		subsystems = eng.BeginTrialReload(origin.Trial, origin.Cause == transaction.ReloadReverts)
	}
	if accepted := acceptedLocalIdentity.Load(); accepted != nil {
		if accepted.resolveCandidateUsers == nil {
			err := fmt.Errorf("reload: resolve candidate local identity: %w", errNoLiveConfigProvider)
			rollbackErr := rollbackReload(reloadCtx, s, subsystems, cp, priorProvider, priorPKI)
			return withUnwind(err,
				unwindStep{unwindRollback, rollbackErr}, unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
		candidateUsers, candidateErr := accepted.resolveCandidateUsers()
		if candidateErr != nil {
			err := fmt.Errorf("reload: resolve candidate local identity: %w", candidateErr)
			rollbackErr := rollbackReload(reloadCtx, s, subsystems, cp, priorProvider, priorPKI)
			return withUnwind(err,
				unwindStep{unwindRollback, rollbackErr}, unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
		var candidateStore *authz.Store
		if parsedTree != nil {
			var authzErr error
			candidateStore, authzErr = infra.ExtractAuthzStore(parsedTree)
			if authzErr != nil {
				err := fmt.Errorf("reload: candidate authorization config: %w", authzErr)
				rollbackErr := rollbackReload(reloadCtx, s, subsystems, cp, priorProvider, priorPKI)
				return withUnwind(err,
					unwindStep{unwindRollback, rollbackErr}, unwindStep{unwindCandidateCleanup, clearCandidate()})
			}
		}
		// An absent API block leaves an environment- or flag-started listener
		// running, so retain its accepted token. A present block re-resolves
		// config-over-environment precedence for the candidate generation. The
		// exposure classifier uses candidateAPIToken too, so it guards exactly
		// the credentials this identity will publish.
		candidateAPITokenValue := accepted.apiToken
		if parsedTree != nil {
			candidateAPI, _, apiErr := resolveAPIListeners(parsedTree)
			if apiErr != nil {
				err := fmt.Errorf("reload: resolve candidate API identity: %w", apiErr)
				rollbackErr := rollbackReload(reloadCtx, s, subsystems, cp, priorProvider, priorPKI)
				return withUnwind(err,
					unwindStep{unwindRollback, rollbackErr}, unwindStep{unwindCandidateCleanup, clearCandidate()})
			}
			_, apiBlockPresent := zeconfig.ExtractAPISettings(parsedTree)
			candidateAPITokenValue = candidateAPIToken(
				candidateAPI.Token, apiBlockPresent, accepted.apiToken, env.Get("ze.api-server.token"))
		}
		candidateLoginSets := infra.ExtractLoginServices(systemMapForLoginSets(cp, newTree))
		candidateIdentity = newAcceptedLocalIdentity(
			candidateUsers,
			candidateStore,
			accepted.resolveCandidateUsers,
			candidateAPITokenValue,
		).withLoginSets(candidateLoginSets)
		if accepted.zefsUsers != nil {
			candidateIdentity = candidateIdentity.withZefsUsers(accepted.zefsUsers)
		}
	}

	// Rebuild the AAA chain from the reloaded tree. The local backend already
	// follows the accepted generation on every login, but a RADIUS or TACACS+
	// client holds the address, the shared secret and the timeout it was
	// CONSTRUCTED with and can re-read none of them, so rotating a secret was
	// accepted into the configuration and reached nothing until the daemon
	// restarted.
	//
	// The result is a CANDIDATE. Build has already opened the new client's
	// socket and started its accounting worker, so a reload that fails after
	// this point closes it instead of leaking it, and the swap that retires the
	// running chain waits for the acceptance point beside the identity
	// publication. A daemon with no bundle installed gets none here: boot owns
	// the single construction attempt (aaa_lifecycle.go, claimAAABundleBoot).
	//
	// A reload that changes nothing the chain is built from rebuilds nothing.
	// The rebuild is not free: it closes the live RADIUS socket and drains the
	// TACACS+ accounting worker, so an unrelated `ze config commit` would
	// otherwise bounce a working chain (aaaAuthenticationChanged).
	var candidateBundle *aaa.Bundle
	bundleInstalled := false
	defer func() {
		if bundleInstalled || candidateBundle == nil {
			return
		}
		if closeErr := candidateBundle.Close(); closeErr != nil {
			slogutil.Logger("aaa").Warn("aaa: abandoned reload bundle close error", "code", diagnostic.CodeDoctorInternalDefect, "error", closeErr)
		}
	}()
	if !txBundleInstalled && aaaBundle.Load() != nil && parsedTree != nil && aaaAuthenticationChanged(priorProvider, newTree) {
		// No snapshot users: the local backend prefers LocalUsersFunc, and the
		// generation this reload publishes is accepted before the swap below.
		built, buildErr := buildAAABundle(parsedTree, nil, liveAcceptedLocalUsers, slogutil.Logger("aaa"))
		if buildErr != nil {
			// Fail closed. An AAA chain the reloaded config describes and the
			// daemon cannot build is not a chain to shrug at: refusing the
			// reload keeps the running one, and reports the refusal through
			// `ze config commit` rather than through a log line nobody reads.
			err := fmt.Errorf("reload: rebuild aaa bundle: %w", buildErr)
			rollbackErr := rollbackReload(reloadCtx, s, subsystems, cp, priorProvider, priorPKI)
			return withUnwind(err,
				unwindStep{unwindRollback, rollbackErr}, unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
		candidateBundle = built
	}

	if subsystems != nil {
		if err := subsystems.Apply(reloadCtx); err != nil {
			rollbackErr := rollbackReload(reloadCtx, s, subsystems, cp, priorProvider, priorPKI)
			return withUnwind(fmt.Errorf("subsystem reload: %w", err),
				unwindStep{unwindRollback, rollbackErr}, unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
	}

	// API requests fail closed while listeners migrate. The staging generation
	// contains no candidate credentials. A failed reload restores the accepted
	// API generation only after its listener addresses are restored. If listener
	// rollback fails, the affected API listeners stay fail closed.
	restoreIdentity := func() {}
	if lm != nil && (lm.rest != nil || lm.grpc != nil) {
		restoreIdentity = stageAPIAuthentication()
	}
	restoreListeners := noListenerRestore
	// restoreLGNextHopRanges puts back the names the looking glass showed
	// before this reload replaced them. It does nothing until the list is
	// replaced, and it runs for every reload that does not end applied: a
	// candidate whose promotion fails is rolled back after the names changed,
	// and the page must not keep the names of a config that is not in force.
	restoreLGNextHopRanges := func() {}
	// restoreCertificates puts back the certificate each listener served before
	// this reload installed the reloaded config's, and the protocol of each
	// looking-glass listener. It runs before restoreListeners, so an address the
	// looking glass binds again has its running protocol recorded. It does
	// nothing until an install succeeds. Every return that leaves the reload
	// unapplied after an install calls rollbackReload first, so the running
	// store is back when it runs and the names resolve to the running config's
	// material.
	restoreCertificates := func() error { return nil }
	restoreSourceAccess := func() {}
	reloadApplied := false
	defer func() {
		if reloadApplied {
			return
		}
		restoreLGNextHopRanges()
		if restoreErr := restoreCertificates(); restoreErr != nil {
			wrapped := wrapIncompleteRollback(restoreErr)
			if result == nil {
				result = wrapped
			} else {
				result = withUnwind(result, unwindStep{unwindCertificateRestore, wrapped})
			}
		}
		if restoreErr := restoreListeners(); restoreErr != nil {
			slogutil.Logger("daemon.reload").Error("listener rollback failed", "code", diagnostic.CodeDoctorInternalDefect, "error", restoreErr)
			wrapped := wrapIncompleteRollback(restoreErr)
			if result == nil {
				result = wrapped
			} else {
				result = withUnwind(result, unwindStep{unwindListenerRollback, wrapped})
			}
			return
		}
		if restorePreTeardownListeners != nil {
			if restoreErr := restorePreTeardownListeners(context.WithoutCancel(reloadCtx)); restoreErr != nil {
				slogutil.Logger("daemon.reload").Error("removed instance listener rollback failed", "code", diagnostic.CodeDoctorInternalDefect, "error", restoreErr)
				wrapped := wrapIncompleteRollback(restoreErr)
				if result == nil {
					result = wrapped
				} else {
					result = withUnwind(result, unwindStep{unwindListenerRollback, wrapped})
				}
				return
			}
		}
		restoreSourceAccess()
		restoreIdentity()
	}()
	// The store is already installed (above). Push the certificate the reloaded
	// config describes onto each running TLS listener: the named chain, possibly
	// rotated, or the self-signed pair when the config names none, and hand the
	// looking glass the protocol of each of its listeners. A listener serves the
	// certificate from the next handshake with no rebind, so open SSE streams
	// survive the rotation (AC-9).
	//
	// This runs BEFORE the listeners move. The looking glass binds an address a
	// reload adds with the protocol named here, so a `tls false` entry the
	// reload adds answers plain HTTP from its first connection, and a TLS one
	// presents the reloaded config's certificate from its first handshake. Moved
	// first, a new listener had no protocol yet and served TLS until this ran.
	if lm != nil && parsedTree != nil {
		// Each listener takes its OWN name onto its OWN handle, so rotating one
		// can never install the other's identity (R-1). A viewer holding an
		// open looking-glass connection keeps it across the swap (AC-6).
		//
		// Only for a reload that parsed a tree, as for the listener move and the
		// next-hop ranges below: a reload with no tree says nothing about either
		// leaf, and an empty name now installs the self-signed pair, so pushing
		// it would replace a named chain the config still describes.
		//
		// A listener whose install succeeded gets its running certificate and
		// protocol back when a later step fails, the listener move included:
		// the deferred rollback above calls restoreCertificates before it moves
		// the listeners back. A failed install leaves that listener on what it
		// was serving, so only the installs before it are undone.
		webEndpoints, _ := resolveServiceListeners(svcWeb, parsedTree, lm.resolveInputsForReload())
		if len(webEndpoints) == 0 && lm.web != nil {
			webEndpoints = lm.web.Addresses()
		}
		err := lm.updateWebCertificateForEndpoints(webCertName, webEndpoints)
		if err == nil {
			restoreCertificates = priorCertificates.restoreOn(lm, false)
			err = lm.updateLGTransport(lgConfig)
		}
		if err == nil {
			restoreCertificates = priorCertificates.restoreOn(lm, true)
		}
		if err != nil {
			rollbackErr := rollbackReload(reloadCtx, s, subsystems, cp, priorProvider, priorPKI)
			return withUnwind(fmt.Errorf("reload: %w", err),
				unwindStep{unwindRollback, rollbackErr}, unwindStep{unwindCandidateCleanup, clearCandidate()})
		}

		if mgmtAppliedInTx {
			restoreSourceAccess = lm.stageSourceAccessForMigrationExcludingSSH(candidateSourceAccess)
			undo, err := lm.reloadListenersExcludingSSH(reloadCtx, parsedTree)
			restoreListeners = undo
			if err != nil {
				rollbackErr := rollbackReload(reloadCtx, s, subsystems, cp, priorProvider, priorPKI)
				return withUnwind(fmt.Errorf("reload: listener migration: %w", err),
					unwindStep{unwindRollback, rollbackErr}, unwindStep{unwindCandidateCleanup, clearCandidate()})
			}
		} else {
			restoreSourceAccess = lm.stageSourceAccessForMigration(candidateSourceAccess)
			undo, err := lm.reloadListeners(reloadCtx, parsedTree)
			restoreListeners = undo
			if err != nil {
				rollbackErr := rollbackReload(reloadCtx, s, subsystems, cp, priorProvider, priorPKI)
				return withUnwind(fmt.Errorf("reload: listener migration: %w", err),
					unwindStep{unwindRollback, rollbackErr}, unwindStep{unwindCandidateCleanup, clearCandidate()})
			}
		}

		// Last, and only for a reload that parsed a tree: a reload with no tree
		// says nothing about the list, and handing the looking glass an empty
		// one would erase the names it shows. The names it replaced go back
		// when a later step fails: the deferred rollback above calls
		// restoreLGNextHopRanges.
		restore, err := lm.updateLGNextHopRanges(lgNextHopRanges)
		if err != nil {
			rollbackErr := rollbackReload(reloadCtx, s, subsystems, cp, priorProvider, priorPKI)
			return withUnwind(fmt.Errorf("reload: %w", err),
				unwindStep{unwindRollback, rollbackErr}, unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
		restoreLGNextHopRanges = restore
	}

	acceptPublished := func() error {
		// Host state and the complete identity generation become visible only
		// after the accepted active version has been selected durably.
		if filterRestore != nil {
			// The restore published its own version, now or in the worker of
			// recoverSelection. promoteReloadCandidate did this for an ordinary
			// candidate. The archive reader below must not read the overlay.
			endEarlierConfiguration(store, configPath)
		}
		applyHostTuningFromMap(newTree)
		applyConsoleFromMap(newTree)
		applyKernelHostnameFromMap(newTree)
		applyConntrackFromMap(newTree, s)
		applyUpdateCheckerFromMap(newTree)
		startArchiveGeneration(parsedTree, configPath, store, s, nil, nil)
		applyResolvConf(parsedTree)
		reloadResolvers(parsedTree)
		reloadSmartManager(parsedTree)
		publishNameServers(parsedTree)
		applyDriftInterval(parsedTree)
		if bngReloadAccepted != nil {
			bngReloadAccepted()
		}
		if s != nil {
			if parsedTree != nil {
				s.SetAcceptedExternalPlugins(zeconfig.ExtractAcceptedExternalPlugins(parsedTree, configPath))
			}
		}
		if lm != nil {
			if candidateSourceAccess != nil {
				lm.applySourceAccess(candidateSourceAccess)
			}
			if srv := lm.managedServer(); srv != nil {
				srv.ApplyManagedListeners(managedPlan)
			}
		}
		if txBundleInstalled {
			_ = finalizeReloadedAAAOrder(candidateIdentity, configOrder)
			closeRetiredAAABundle(txRetiredBundle, slogutil.Logger("aaa"))
		} else {
			retired, installed := acceptReloadedAAA(candidateIdentity, candidateBundle, configOrder)
			closeRetiredAAABundle(retired, slogutil.Logger("aaa"))
			if !installed && candidateBundle != nil {
				closeRetiredAAABundle(candidateBundle, slogutil.Logger("aaa"))
			}
		}
		clearKeptServicesNotStarted(slogutil.Logger("config"))
		if parsedTree != nil {
			reconcileDaemonUser(parsedTree)
		}
		runningconfig.ClearStartOmission()
		if parsedTree != nil {
			zeconfig.PublishLogLevels(parsedTree)
		}
		reconcileLogSyslogRestartFromTree(parsedTree, slogutil.Logger("daemon.reload"))
		storeAcceptedConfigTree(parsedTree)
		if owner := activeClientOwner.Load(); owner != nil {
			owner.publishGrant(parsedTree, configOrder)
		}
		return acceptReload(true)
	}
	if filterRestore != nil {
		if err := filterRestore.publish(reloadCtx); err != nil {
			if filterRestore.durable != storage.RestoreDurablePrevious {
				acceptedDecision, reloadApplied, bundleInstalled = true, true, true
				// Preserve the original acceptance owner after this invocation's
				// reloadCancel. rollbackReload builds its own bounded rollback.
				recoveryReloadCtx := context.WithoutCancel(reloadCtx)
				return filterRestore.recoverSelection(filterRestore.recovery, err, func() error {
					if err := acceptPublished(); err != nil {
						return filterRestore.retain(err)
					}
					return filterRestore.settleBackground()
				}, func() error {
					if candidateBundle != nil {
						closeRetiredAAABundle(candidateBundle, slogutil.Logger("aaa"))
					}
					rollbackErr := rollbackReload(recoveryReloadCtx, s, subsystems, cp, priorProvider, priorPKI)
					restoreLGNextHopRanges()
					certificateErr, listenerErr := restoreCertificates(), restoreListeners()
					if listenerErr == nil {
						restoreSourceAccess()
						restoreIdentity()
					}
					failure := errors.Join(rollbackErr, certificateErr, listenerErr, acceptReload(false))
					if failure != nil {
						return filterRestore.retain(failure)
					}
					return filterRestore.abortBackground(filterRestore.recovery, nil)
				})
			}
			rollbackErr := rollbackReload(reloadCtx, s, subsystems, cp, priorProvider, priorPKI)
			return withUnwind(err, unwindStep{unwindRollback, rollbackErr})
		}
	} else if candidateSet {
		if err := promoteReloadCandidate(source, store, configPath); err != nil {
			refusal := promotionRefusal(err)
			if rollbackErr := rollbackReload(reloadCtx, s, subsystems, cp, priorProvider, priorPKI); rollbackErr != nil {
				return withUnwind(refusal, unwindStep{unwindRollback, rollbackErr})
			}
			return withUnwind(refusal, unwindStep{unwindCandidateCleanup, clearCandidate()})
		}
	}

	acceptedDecision, reloadApplied, bundleInstalled = true, true, true
	if filterRestore == nil {
		return acceptPublished()
	}
	return filterRestore.complete(reloadCtx, filterRestore.recovery, acceptPublished)
}

// aaaAuthenticationChanged reports whether the reloaded configuration changes
// anything the AAA chain is BUILT from. That is the `system authentication`
// subtree and nothing else: it is what both remote backends read
// (radiusBackend.Build and tacacsBackend.Build, each through their package's
// ExtractConfig), while the local backend reads no tree at all and answers from
// the accepted identity generation on every login.
//
// prior is the snapshot of the RUNNING configuration, taken before this reload
// applied anything. A reload with no snapshot cannot prove the chain is
// unchanged, so it rebuilds.
//
// The two sides are lowered by different callers, and both lower with
// ToPluginMap: boot at main.go Phase 2 and a reload at loadTreeForReload. So
// the comparison is exact from the first reload after boot, including for a
// multi-entry list under `system authentication`, whose entry order is part of
// what the two sides compare.
func aaaAuthenticationChanged(prior map[string]map[string]any, next map[string]any) bool {
	if prior == nil {
		return true
	}
	return !reflect.DeepEqual(prior["system"]["authentication"], aaaAuthenticationSubtree(next))
}

// aaaAuthenticationSubtree returns the `system authentication` subtree of a
// lowered config map, and nil when the configuration declares none.
func aaaAuthenticationSubtree(root map[string]any) any {
	system, _ := root["system"].(map[string]any)
	return system["authentication"]
}

// localAAAConfigChanged reports whether system/authorization or system/login
// changed between the running configuration and next.
func localAAAConfigChanged(prior map[string]map[string]any, s *pluginserver.Server, next map[string]any) bool {
	var priorSystem map[string]any
	if prior != nil {
		priorSystem = prior["system"]
	} else if s != nil && s.Reactor() != nil {
		if running := s.Reactor().GetConfigTree(); running != nil {
			priorSystem, _ = running["system"].(map[string]any)
		}
	}
	nextSystem, _ := zeconfig.ActiveConfigMap(next)["system"].(map[string]any)
	if !reflect.DeepEqual(priorSystem["authorization"], nextSystem["authorization"]) {
		return true
	}
	return !reflect.DeepEqual(priorSystem["login"], nextSystem["login"])
}

// systemMapForLoginSets returns the active `system` subtree map used to extract
// login-service sets, reading from the ConfigProvider when available and
// falling back to the active view of the lowered config tree otherwise.
func systemMapForLoginSets(cp *zeconfig.Provider, loadedTree map[string]any) map[string]any {
	if cp != nil {
		sysMap, _ := cp.Root("system")
		return sysMap
	}
	active := zeconfig.ActiveConfigMap(loadedTree)
	sysMap, _ := active["system"].(map[string]any)
	return sysMap
}

func stageSIGHUPCandidate(store storage.Storage, configPath string) error {
	if store == nil || configPath == "" || configPath == "-" {
		return nil
	}
	// One lock hold for the read and the write: a commit landing between them
	// would be undone by this reload applying the source it replaced.
	if _, err := storage.StageSourceCandidate(store, configPath, time.Now()); err != nil {
		if errors.Is(err, storage.ErrCandidateExists) {
			return err
		}
		return fmt.Errorf("stage SIGHUP candidate: %w", err)
	}
	return nil
}

// lowerForPlugins lowers the boot authority with member intent and list order.
// The coordinator keeps that running projection. ConfigProvider MUST receive
// only active data, before roots are enumerated, and a clone of each root:
// it serves public/subsystem consumers and stores references handed to SetRoot.
// applyLoadedTreeToProvider keeps the same projection and ownership on reload.
func lowerForPlugins(tree *zeconfig.Tree, cp *zeconfig.Provider) map[string]any {
	configTree := tree.ToRunningMap()
	for root, subtree := range zeconfig.ActiveConfigMap(configTree) {
		if sub, ok := subtree.(map[string]any); ok {
			cp.SetRoot(root, cloneStringAnyMap(sub))
		}
	}
	return configTree
}

func snapshotProvider(cp *zeconfig.Provider) (map[string]map[string]any, error) {
	snapshot := make(map[string]map[string]any)
	for _, root := range cp.Roots() {
		tree, err := cp.Get(root)
		if err != nil {
			return nil, fmt.Errorf("root %s: %w", root, err)
		}
		snapshot[root] = cloneStringAnyMap(tree)
	}
	return snapshot, nil
}

func applyLoadedTreeToProvider(cp *zeconfig.Provider, tree map[string]any) {
	existing := rootsSet(cp.Roots())
	for root, subtree := range zeconfig.ActiveConfigMap(tree) {
		sub, ok := subtree.(map[string]any)
		if !ok {
			continue
		}
		cp.SetRoot(root, cloneStringAnyMap(sub))
		delete(existing, root)
	}
	// Any root left in `existing` disappeared from the new tree. DeleteRoot
	// removes the entry entirely so the next reload does not re-run the orphan
	// path for the same root and re-fire watcher notifications.
	for orphan := range existing {
		cp.DeleteRoot(orphan)
	}
}

func runningConfigMapForReload(prior map[string]map[string]any, s *pluginserver.Server) map[string]any {
	if len(prior) > 0 {
		out := make(map[string]any, len(prior))
		for root, sub := range prior {
			if sub != nil {
				out[root] = sub
			}
		}
		return out
	}
	if s != nil && s.Reactor() != nil {
		return s.Reactor().GetConfigTree()
	}
	return nil
}

func runningNetworkConfigForReload(cp *zeconfig.Provider, s *pluginserver.Server) map[string]any {
	if cp != nil {
		out := make(map[string]any)
		for _, root := range []string{networkinstance.ConfigRoot, "bgp"} {
			sub, err := cp.Get(root)
			if err == nil && len(sub) > 0 {
				out[root] = sub
			}
		}
		return out
	}
	if s != nil && s.Reactor() != nil {
		return s.Reactor().GetConfigTree()
	}
	return nil
}

func removedInstanceDrainBudget(running map[string]any, removed []networkinstance.Instance) time.Duration {
	if len(removed) == 0 {
		return 0
	}
	if len(running) == 0 {
		return 0
	}
	active := zeconfig.ActiveConfigMap(running)
	var maxSecs int64
	if bgpCfg, ok := active["bgp"].(map[string]any); ok {
		if secs, ok := configvalue.Int(bgpCfg["drain-on-shutdown"]); ok && secs > maxSecs {
			maxSecs = secs
		}
	}
	netCfg, _ := active[networkinstance.ConfigRoot].(map[string]any)
	instMap, _ := netCfg[networkinstance.InstanceListKey].(map[string]any)
	for _, inst := range removed {
		entry, _ := instMap[inst.Name].(map[string]any)
		for _, val := range entry {
			sub, ok := val.(map[string]any)
			if !ok {
				continue
			}
			if secs, ok := configvalue.Int(sub["drain-on-shutdown"]); ok && secs > maxSecs {
				maxSecs = secs
			}
		}
	}
	if maxSecs <= 0 {
		return 0
	}
	if maxSecs > int64(rpc.DrainCeilingSeconds) {
		maxSecs = int64(rpc.DrainCeilingSeconds)
	}
	return time.Duration(maxSecs) * time.Second
}

func restoreProviderSnapshot(cp *zeconfig.Provider, snapshot map[string]map[string]any) {
	existing := rootsSet(cp.Roots())
	for root, subtree := range snapshot {
		cp.SetRoot(root, cloneStringAnyMap(subtree))
		delete(existing, root)
	}
	for orphan := range existing {
		cp.DeleteRoot(orphan)
	}
}

// rollbackReload puts back what a reload that was given up changed: the PKI
// store, the plugins, the management plane, the provider and the subsystems.
// subsystems is that reload's own attempt. It undoes only what it applied, so a
// reload that failed before the subsystems leaves them untouched. Nil means that
// the daemon has no engine.
func rollbackReload(ctx context.Context, s *pluginserver.Server, subsystems *engine.ReloadAttempt, cp *zeconfig.Provider, prior map[string]map[string]any, priorPKI *zepki.PKIConfig) error {
	if prior == nil {
		if s != nil {
			return wrapIncompleteRollback(errors.Join(s.RunPendingManagementUndo(ctx), s.RunPendingPreTeardownUndo(ctx)))
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 90*time.Second)
	defer cancel()
	var rollbackErrs []error
	// Reinstall the prior store FIRST: the plugin and subsystem rollbacks below
	// re-apply the old config, and a consumer resolving a certificate reference
	// during that apply must see the old material, not the rejected commit's
	// (R-3). This mirrors the install-before-apply ordering of the forward path.
	if err := restorePKI(priorPKI); err != nil {
		rollbackErrs = append(rollbackErrs, err)
	}
	if s != nil {
		if err := s.AbortReload(ctx); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("plugin rollback: %w", err))
		}
		if err := s.RunPendingManagementUndo(ctx); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("management rollback: %w", err))
		}
	}
	if cp != nil {
		restoreProviderSnapshot(cp, prior)
	}
	if subsystems != nil && cp != nil {
		if err := subsystems.Rollback(ctx); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("subsystem rollback: %w", err))
		}
	}
	return wrapIncompleteRollback(errors.Join(rollbackErrs...))
}

func wrapIncompleteRollback(err error) error {
	if err == nil {
		return nil
	}
	if _, incomplete := errors.AsType[*transaction.IncompleteRollbackError](err); incomplete {
		return err
	}
	return &transaction.IncompleteRollbackError{Cause: err}
}

// restorePKI reinstalls a previously captured PKI config. A nil config means
// nothing was captured (no provider snapshot), so there is nothing to undo.
func restorePKI(priorPKI *zepki.PKIConfig) error {
	if priorPKI == nil {
		return nil
	}
	if err := zepki.Load(priorPKI); err != nil {
		return fmt.Errorf("pki restore: %w", err)
	}
	return nil
}

// restorePKIAfter undoes the store install for a failure that happened before
// any consumer applied, so no plugin or subsystem rollback is owed: only the
// store and the candidate need unwinding.
func restorePKIAfter(priorPKI *zepki.PKIConfig, clearCandidate func() error, cause error) error {
	return withUnwind(cause,
		unwindStep{unwindPKIRestore, restorePKI(priorPKI)}, unwindStep{unwindCandidateCleanup, clearCandidate()})
}

// listenerCertificateNames is what one config gives each hub TLS listener: the
// web listener's certificate name, and the looking glass's listeners with the
// name their TLS entries present. An empty name is the listener's self-signed
// pair, as it is for listenerTLSMaterial.
type listenerCertificateNames struct {
	web          string
	webEndpoints []vrfnet.Endpoint
	lg           lgListenerConfig
}

// runningListenerCertificates answers the certificate names of the running
// config, read from the provider snapshot runReloadContext takes before it
// applies anything. It reads them through the readers the reload uses for the
// reloaded config (reloadWebCertificate, lgListenerConfigFrom), so a rollback
// returns each listener to the certificate, and each looking-glass listener to
// the protocol, a restart with the running config would serve.
func runningListenerCertificates(prior map[string]map[string]any) (*listenerCertificateNames, error) {
	roots := make(map[string]any, 1)
	if environment, ok := prior["environment"]; ok {
		roots["environment"] = environment
	}
	tree, err := zeconfig.TreeFromPluginMap(roots)
	if err != nil {
		return nil, err
	}
	lgConfig, err := lgListenerConfigFrom(tree)
	if err != nil {
		return nil, err
	}
	var webEndpoints []vrfnet.Endpoint
	if webCfg, ok := zeconfig.ExtractWebSettings(tree); ok {
		for _, srv := range webCfg.Servers {
			if ep, epErr := srv.Endpoint(); epErr == nil {
				webEndpoints = append(webEndpoints, ep)
			}
		}
	}
	return &listenerCertificateNames{web: reloadWebCertificate(tree), webEndpoints: webEndpoints, lg: lgConfig}, nil
}

// restoreOn answers the undo of the certificate installs a reload made on lm:
// it reinstalls these names on the web listener, and on the looking glass too
// when lookingGlass is set. The reload installs the web listener's certificate
// first and stops at the first install that fails, so those are the two sets
// of installs it can have made. The caller MUST run the undo after the running
// store is back, or the names resolve to the refused commit's material.
func (names *listenerCertificateNames) restoreOn(lm *listenerMigrator, lookingGlass bool) func() error {
	// refuse-by-default: guards runReloadContext -- no names means no provider snapshot, so rollbackReload restores no store either and there is no running certificate to return to
	if names == nil {
		return func() error { return nil }
	}
	return func() error {
		webEndpoints := names.webEndpoints
		if len(webEndpoints) == 0 && lm.web != nil {
			webEndpoints = lm.web.Addresses()
		}
		err := lm.updateWebCertificateForEndpoints(names.web, webEndpoints)
		if !lookingGlass {
			return err
		}
		return errors.Join(err, lm.restoreLGTransport(names.lg))
	}
}

// reloadWebCertificate returns the environment.web.certificate name the reloaded
// config asks for. The env var wins, exactly as it does at startup, so a
// deployment that pins the certificate through ze.web.certificate is not
// silently re-pointed by a config edit.
func reloadWebCertificate(parsedTree *zeconfig.Tree) string {
	if name := env.Get("ze.web.certificate"); name != "" {
		return name
	}
	if parsedTree == nil {
		return ""
	}
	// Settings, not addresses: the certificate applies to a listener started by
	// a flag or env var too (learned 1327).
	cfg, ok := zeconfig.ExtractWebSettings(parsedTree)
	// refuse-by-default: guards runReloadContext -- an absent web settings block names no certificate override
	if !ok {
		return ""
	}
	return cfg.Certificate
}

func rootsSet(roots []string) map[string]struct{} {
	set := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		set[root] = struct{}{}
	}
	return set
}

func snapshotToLoadedTree(snapshot map[string]map[string]any) map[string]any {
	out := make(map[string]any, len(snapshot))
	for root, subtree := range snapshot {
		out[root] = cloneStringAnyMap(subtree)
	}
	return out
}

func cloneStringAnyMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = cloneAny(v)
	}
	return out
}

func cloneAny(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		return cloneStringAnyMap(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneAny(item)
		}
		return out
	case []string:
		out := make([]string, len(typed))
		copy(out, typed)
		return out
	default:
		return typed
	}
}
