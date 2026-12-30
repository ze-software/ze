// Design: docs/architecture/bgp/healthcheck-plugin.md -- healthcheck plugin design
// Detail: config.go -- config parsing and validation
// Detail: fsm.go -- 8-state FSM with trigger shortcuts
// Detail: hooks.go -- async hook execution with timeout
// Detail: ip.go -- VIP management via iface
// Detail: probe.go -- shell command execution with process group kill
//
// Package healthcheck implements a service healthcheck plugin for Ze.
// It monitors service availability by running shell commands periodically
// and controls BGP route announcement/withdrawal via watchdog groups.
package healthcheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const configRootBGP = "bgp"

// The bgp-watchdog commands a probe sends, and the argument keywords of them.
// bgp-watchdog owns them (ze-watchdog-cmd.yang), so a misspelling here is
// refused there and reported by reportWatchdogDispatchFailed.
const (
	cmdWatchdogAnnounce = "request bgp watchdog announce"
	cmdWatchdogWithdraw = "request bgp watchdog withdraw"

	watchdogMetricMED   = "med"
	watchdogArgName     = "name"
	watchdogArgIfExists = "if-exists"
)

// errMissingProbeName refuses a reset that names no probe. It resets nothing,
// because a reset withdraws the probe's route, so the message names the form
// that picks one probe and the command that lists the probe names.
var errMissingProbeName = errors.New("clear bgp healthcheck names no probe, so no probe was reset; " +
	"name the one to reset with: clear bgp healthcheck <probe> (show bgp healthcheck lists the probes)")

const (
	statusDone  = "done"
	statusError = "error"

	cmdShowHealthcheck  = "show bgp healthcheck"
	cmdClearHealthcheck = "clear bgp healthcheck"

	pipeOpLimit   = "limit"
	pipeOpStatus  = "status"
	pipeOpSummary = "summary"
	limitKeyName  = "name"
	// valueKindName is the value kind of the name key, as
	// internal/component/command registers it (command.ValueKindName).
	valueKindName = "name"
)

// loggerPtr is the package-level logger, disabled by default.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

// SetLogger sets the package-level logger.
func SetLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// commandDecls names the commands this plugin serves and states what each
// answer holds, so the engine publishes the operators a command supports and
// refuses the ones it cannot before the command is dispatched
// (pkg/plugin/rpc/types.go, CommandDecl).
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:            cmdShowHealthcheck,
			Shape:           "tab",
			DefaultSelector: limitKeyName,
			Columns: []string{
				"name", hcKeyGroup, "state", hcKeyCommand,
				hcKeyInterval, hcKeyRise, hcKeyFall,
				hcKeyUpMetric, hcKeyDownMetric, hcKeyDisabledMetric,
			},
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowHealthcheck, Summary: "Show all healthcheck probes and their FSM state"},
				{Command: cmdShowHealthcheck + " | limit name web", Summary: "Show one healthcheck probe by name"},
				{Command: cmdShowHealthcheck + " | status", Summary: "Show healthcheck probe health rollups"},
				{Command: cmdShowHealthcheck + " | summary", Summary: "Show compact healthcheck probe counts"},
			},
		},
		{
			Name: cmdClearHealthcheck,
			// handleReset answers a report of what it did rather than a data
			// set, so it keeps the derived-at-apply-time behavior every
			// undeclared action command has.
		},
	}
}

// pipeDecls declares the pipe operations bgp-healthcheck owns on
// `show bgp healthcheck`. Both registry.Registration (register.go) and
// sdk.Registration (runHealthcheckPlugin) call this single helper so Stage 1
// and the compiled registry agree.
func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{
		{
			Command:     cmdShowHealthcheck,
			Name:        pipeOpLimit,
			Description: "Narrow healthcheck probes by probe name",
			Argument:    "text",
			Keys:        []string{limitKeyName},
			KeyValues:   []rpc.KeyValueDecl{{Key: limitKeyName, Kind: valueKindName}},
		},
		{
			Command:     cmdShowHealthcheck,
			Name:        pipeOpStatus,
			Description: "Show healthcheck probe health rollups by state",
			Argument:    "none",
		},
		{
			Command:     cmdShowHealthcheck,
			Name:        pipeOpSummary,
			Description: "Show compact healthcheck probe counts",
			Argument:    "none",
		},
	}
}

// runHealthcheckPlugin is the in-process entry point for the healthcheck plugin.
func runHealthcheckPlugin(conn net.Conn) int {
	p := sdk.NewWithConn("bgp-healthcheck", conn)
	defer func() { _ = p.Close() }()

	var issues *issuequeue.Queue
	var issuesOnce sync.Once
	defer func() {
		if issues != nil {
			issues.Stop()
		}
	}()

	mgr := newProbeManager(p, true)
	defer mgr.stopAllAndWait()

	// Stage 2 configure and the reload verify, apply and rollback: one parsed
	// probe set, installed by applyConfig (config_tx.go).
	cfgTx := newHealthcheckConfigTx(mgr)
	cfgTx.Register(p)
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		issuesOnce.Do(func() {
			issues = issuequeue.Start(p)
			mgr.issues = issues
		})
		return cfgTx.Configure(sections)
	})

	p.OnExecuteCommand(func(serial, command string, args []string, peer string, pipes []sdk.PipeOperation) (string, any, error) {
		return mgr.handleCommandWithPipes(command, args, pipes)
	})

	// Probes dispatch "request bgp watchdog announce/withdraw" -- a command owned
	// by the bgp-watchdog plugin -- so they may only run once the engine has
	// finished every startup phase and frozen the dispatcher command registry
	// (ai/rules/plugins.md, OnStarted vs OnAllPluginsReady). applyConfig
	// still starts the goroutines at stage 2; markReady is what lets them act.
	p.OnAllPluginsReady(func() error {
		mgr.markReady()
		return nil
	})
	p.OnDoctorCheck(mgr.doctorCheck)

	logger().Info("healthcheck plugin starting")
	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRootBGP},
		Commands:     commandDecls(),
		Pipes:        pipeDecls(),
		Sends:        healthcheckBusSends(),
		DoctorChecks: healthcheckDoctorDeclarations(),
	})
	if err != nil {
		logger().Error("healthcheck plugin failed", "error", err)
		return 1
	}
	return 0
}

// probeManager manages the lifecycle of healthcheck probes.
type probeManager struct {
	plugin     *sdk.Plugin
	issues     *issuequeue.Queue
	probes     map[string]*runningProbe // name -> running probe
	mu         sync.Mutex
	internal   bool                                                                                                   // true = goroutine mode (ip-setup allowed)
	dispatchFn func(ctx context.Context, command string, args []string, peer string) (string, json.RawMessage, error) // injectable for tests
	ipMgr      ipManager                                                                                              // injectable for tests

	// ready is closed once the plugin's 5-stage startup handshake has completed
	// (OnAllPluginsReady). Probe loops block on it before their first dispatch so
	// they cannot write a command frame into the stage-5 stream -- see waitReady.
	ready     chan struct{}
	readyOnce sync.Once

	// exiting holds the probes an apply or a reset canceled whose done has
	// not closed yet, so a probe started later that shares one's name or group
	// waits for its exit (startProbe). Guarded by mu. Bounded by the probes
	// canceled within one exit bound (runProbe): retire drops every entry
	// whose done has closed.
	exiting []*runningProbe
}

// runningProbe tracks a running probe goroutine.
type runningProbe struct {
	config   ProbeConfig
	cancel   context.CancelFunc
	done     chan struct{}
	fsmState atomic.Int32 // current FSM state, updated by probe goroutine

	// decided is the state an interval 0 probe left for END, which is the state
	// its route is in. It means nothing before END: read it with decidedState.
	// A probe reaches END once, and a reset or a reload starts a new probe.
	decided atomic.Int32

	// statusMu guards lastFailure, lastTimedOut, ipTracker, watchdogFailure
	// and watchdogReported for runtime doctor checks.
	statusMu     sync.Mutex
	lastFailure  string
	lastTimedOut bool
	ipTracker    *ipTracker

	// watchdogFailure says why the last watchdog command did not reach the
	// route, and is empty once one has. watchdogReported is true when that
	// failure was logged and raised since the last state change, so a command
	// repeated at every interval reports once per state change.
	watchdogFailure  string
	watchdogReported bool

	// predecessors are the done channels of the canceled probes sharing this
	// probe's name or group when it started. runProbe waits on every one
	// before its first dispatch, so their exit withdraw and IP removal never
	// land after this probe's announce.
	predecessors []<-chan struct{}
}

// recordProbeResult updates the last failure and timeout state of the probe.
func (rp *runningProbe) recordProbeResult(res probeResult) {
	rp.statusMu.Lock()
	if res.ok {
		rp.lastFailure = ""
		rp.lastTimedOut = false
	} else {
		rp.lastFailure = res.failure
		rp.lastTimedOut = res.timedOut
	}
	rp.statusMu.Unlock()
}

// enterState publishes the probe's new FSM state. A watchdog failure met in it
// is reported again, once.
func (rp *runningProbe) enterState(state State) {
	rp.fsmState.Store(int32(state))
	rp.statusMu.Lock()
	rp.watchdogReported = false
	rp.statusMu.Unlock()
}

// enterEnd publishes END, and keeps beside it the state the probe decided.
func (rp *runningProbe) enterEnd(decided State) {
	// Stored first, so a reader that sees END finds the decided state.
	rp.decided.Store(int32(decided))
	rp.enterState(StateEnd)
}

// decidedState answers the state the probe's health is judged by, for a probe
// that shows state: the one it decided before END, and state itself otherwise.
func (rp *runningProbe) decidedState(state State) State {
	if state == StateEnd {
		return State(rp.decided.Load())
	}
	return state
}

// recordWatchdogFailure keeps why the last watchdog command failed, and
// answers whether that failure is still to be reported in the current state.
func (rp *runningProbe) recordWatchdogFailure(failure string) (report bool) {
	rp.statusMu.Lock()
	defer rp.statusMu.Unlock()
	report = !rp.watchdogReported
	rp.watchdogFailure = failure
	rp.watchdogReported = true
	return report
}

// clearWatchdogFailure records that a watchdog command was carried out.
func (rp *runningProbe) clearWatchdogFailure() {
	rp.statusMu.Lock()
	rp.watchdogFailure = ""
	rp.watchdogReported = false
	rp.statusMu.Unlock()
}

// standingWatchdogFailure answers why the last watchdog command failed, empty
// when it was carried out or none was sent.
func (rp *runningProbe) standingWatchdogFailure() string {
	rp.statusMu.Lock()
	defer rp.statusMu.Unlock()
	return rp.watchdogFailure
}

// setIPTracker attaches the probe's IP tracker for runtime doctor inspection.
func (rp *runningProbe) setIPTracker(ipt *ipTracker) {
	rp.statusMu.Lock()
	rp.ipTracker = ipt
	rp.statusMu.Unlock()
}

// doctorSnapshot returns a consistent view of the probe's runtime health state.
func (rp *runningProbe) doctorSnapshot() (state State, lastFailure string, lastTimedOut bool, ipt *ipTracker) {
	rp.statusMu.Lock()
	lastFailure = rp.lastFailure
	lastTimedOut = rp.lastTimedOut
	ipt = rp.ipTracker
	rp.statusMu.Unlock()
	return State(rp.fsmState.Load()), lastFailure, lastTimedOut, ipt
}

// exited reports whether the probe goroutine has returned.
func (rp *runningProbe) exited() bool {
	select {
	case <-rp.done:
		return true
	default:
		return false
	}
}

func newProbeManager(p *sdk.Plugin, internal bool) *probeManager {
	mgr := &probeManager{
		plugin:   p,
		probes:   make(map[string]*runningProbe),
		internal: internal,
		ipMgr:    realIPManager{},
		ready:    make(chan struct{}),
	}
	mgr.dispatchFn = func(ctx context.Context, command string, args []string, peer string) (string, json.RawMessage, error) {
		return p.DispatchCommandArgs(ctx, command, args, peer)
	}
	return mgr
}

// markReady releases the probe loops. Idempotent: the engine sends the
// post-startup callback once per process, but a defensive second call (or a
// test calling it directly) must not panic on a double close.
func (m *probeManager) markReady() {
	m.readyOnce.Do(func() { close(m.ready) })
}

// waitReady blocks until the plugin's startup handshake has completed, or the
// probe is canceled. It reports false when the probe should stop.
//
// A probe MUST NOT dispatch before this returns true. applyConfig runs from
// OnConfigure -- stage 2 of the 5-stage startup protocol -- so a probe goroutine
// started there is live while stages 3, 4 and 5 are still on the wire. With
// interval 1 and rise 1 a probe reaches UP and dispatches inside that window,
// and the engine refuses a dispatch made before it accepted the plugin's
// `ready` (dispatch-command-args is not configure-safe), so that announcement
// is lost. Before the startup driver answered such calls, the dispatch frame
// was read where the engine expected `ready` and failed startup outright. Only
// load makes the window wide enough to hit, which is why it surfaced under
// internal/le/test/stressrepro/actions.go and not in a quiet run.
// ai/rules/plugins.md states the rule this restores:
// a DispatchCommand aimed at another plugin's command (here bgp-watchdog's
// "request bgp watchdog announce") belongs after the dispatcher command
// registry is frozen, which is what OnAllPluginsReady signals.
func (m *probeManager) waitReady(ctx context.Context) bool {
	select {
	case <-m.ready:
		return true
	case <-ctx.Done():
		return false
	}
}

// validateConfig checks that the configuration is valid for the current plugin mode.
func (m *probeManager) validateConfig(configs []ProbeConfig) error {
	if m.internal {
		return nil
	}
	for i := range configs {
		if len(configs[i].IPs) > 0 || configs[i].IPInterface != "" {
			return fmt.Errorf("probe %q: ip-setup requires internal plugin mode (ip management needs in-process netlink socket access)", configs[i].Name)
		}
	}
	return nil
}

// applyConfig makes configs the running probe set. A probe whose config is
// unchanged keeps running; a removed or changed probe is canceled and a new
// or changed one is started.
//
// It does not wait for a canceled probe to exit. The exit dispatches
// "request bgp watchdog withdraw" to bgp-watchdog, which during a reload is
// another participant of the same config transaction, so waiting would hold
// this plugin's apply reply on a cross-plugin round trip of up to 5 s per
// probe. The withdraw lands on its own; the probe that replaces a canceled
// one waits for that exit instead (startProbe). Safe for concurrent use.
func (m *probeManager) applyConfig(configs []ProbeConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()

	newConfigs := make(map[string]*ProbeConfig, len(configs))
	for i := range configs {
		newConfigs[configs[i].Name] = &configs[i]
	}

	var stopped []*runningProbe
	for name, rp := range m.probes {
		newCfg, exists := newConfigs[name]
		if exists && newCfg.equal(rp.config) {
			continue
		}
		stopped = append(stopped, rp)
		delete(m.probes, name)
	}
	m.retire(stopped)

	for name, cfg := range newConfigs {
		if _, running := m.probes[name]; running {
			continue
		}
		m.startProbe(*cfg)
	}

	logger().Info("healthcheck config applied", "probes", len(m.probes))
}

// retire cancels the stopped probes and records them as exiting, after
// dropping the exiting probes whose goroutine has returned. MUST be called
// with m.mu held, and before the startProbe calls that replace them.
func (m *probeManager) retire(stopped []*runningProbe) {
	m.exiting = slices.DeleteFunc(m.exiting, (*runningProbe).exited)
	for _, rp := range stopped {
		rp.cancel()
		m.exiting = append(m.exiting, rp)
	}
}

// stopAllAndWait cancels all active probes and waits for every active or
// exiting probe goroutine to exit before returning.
func (m *probeManager) stopAllAndWait() {
	m.mu.Lock()
	stopped := make([]*runningProbe, 0, len(m.probes))
	for name, rp := range m.probes {
		stopped = append(stopped, rp)
		delete(m.probes, name)
	}
	m.retire(stopped)
	waiting := slices.Clone(m.exiting)
	m.mu.Unlock()
	for _, rp := range waiting {
		<-rp.done
	}
}

// startProbe runs cfg in a new probe goroutine that first waits for every
// exiting probe sharing its name or its group. MUST be called with m.mu held.
func (m *probeManager) startProbe(cfg ProbeConfig) {
	var predecessors []<-chan struct{}
	for _, old := range m.exiting {
		if old.config.Name == cfg.Name {
			predecessors = append(predecessors, old.done)
			continue
		}
		if old.config.Group == cfg.Group {
			predecessors = append(predecessors, old.done)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	rp := &runningProbe{config: cfg, cancel: cancel, done: make(chan struct{}), predecessors: predecessors}
	m.probes[cfg.Name] = rp
	go m.runProbe(ctx, rp)
}

// runProbe runs a single healthcheck probe loop.
// The runningProbe pointer is used to update the shared fsmState atomic.
func (m *probeManager) runProbe(ctx context.Context, rp *runningProbe) {
	defer close(rp.done)
	cfg := rp.config

	// Wait, outside m.mu, for the canceled probes this one replaces: their
	// exit withdraw and IP removal must land before this probe's first
	// announce, or a late withdraw leaves the route down. The wait does not
	// select on ctx, so a probe canceled while it waits still closes done
	// only after its predecessors closed theirs, which keeps a reload and its
	// rollback in order. Its bound is a sum: one predecessor can take its
	// in-flight check (cfg.Timeout), its in-flight hooks (hookTimeout each)
	// and handleExit's 5 s dispatch, and a chain of generations adds one such
	// term per generation.
	for _, predecessor := range rp.predecessors {
		<-predecessor
	}
	// A probe canceled while it waited does nothing more. Without this check
	// waitReady could still pass it: once m.ready is closed its select picks
	// at random between m.ready and ctx.Done().
	if ctx.Err() != nil {
		return
	}

	// Hold every probe until the startup handshake is done: this goroutine was
	// started from OnConfigure (stage 2) and must not put a command frame on the
	// wire while stages 3-5 are still using it. See waitReady.
	if !m.waitReady(ctx) {
		return
	}

	f := newFSM(cfg.Rise, cfg.Fall)

	updateState := func() { rp.enterState(f.state) }
	updateState()

	// IP management: add all IPs at startup (before first check),
	// but skip if probe starts disabled (#12).
	var ipt *ipTracker
	if len(cfg.IPs) > 0 && cfg.IPInterface != "" {
		ipt = newIPTracker(m.ipMgr, cfg.IPInterface, cfg.IPs)
		rp.setIPTracker(ipt)
		if !cfg.Disable {
			ipt.addAll()
		}
	}

	// If disabled at startup, enter DISABLED directly.
	if cfg.Disable {
		f.state = StateDisabled
		updateState()
		m.dispatchStateAction(ctx, rp, f.state)
		logger().Info("probe started disabled", "name", cfg.Name)
	}

	for {
		interval := time.Duration(cfg.Interval) * time.Second
		undecided := f.state == StateInit || f.state == StateRising || f.state == StateFalling
		if f.state == StateRising || f.state == StateFalling {
			interval = time.Duration(cfg.FastInterval) * time.Second
		}

		// interval=0 means dormant once the state is decided, as ExaBGP exits
		// after its first announcement. RISING and FALLING decide nothing and
		// send nothing, so the checks that rise and fall count still run.
		if cfg.Interval == 0 && !undecided {
			if !m.resendRefusedCommand(ctx, rp, f.state) {
				m.handleExit(rp, ipt)
				return
			}
			rp.enterEnd(f.state)
			logger().Info("probe dormant (interval=0)", "name", cfg.Name)
			<-ctx.Done()
			m.handleExit(rp, ipt)
			return
		}

		// DISABLED: sleep on interval, don't execute check (#2: check before general sleep).
		if f.state == StateDisabled {
			select {
			case <-ctx.Done():
				m.handleExit(rp, ipt)
				return
			case <-time.After(interval):
			}
			// A reload can add the pool the last command found missing.
			if rp.standingWatchdogFailure() != "" {
				m.dispatchStateAction(ctx, rp, f.state)
			}
			continue
		}

		// Wait for interval or shutdown (skip on first iteration).
		if f.state != StateInit {
			select {
			case <-ctx.Done():
				m.handleExit(rp, ipt)
				return
			case <-time.After(interval):
			}
		}

		// Run check.
		res := runProbeCommandDetail(ctx, cfg.Command, cfg.Timeout)
		if ctx.Err() != nil {
			m.handleExit(rp, ipt)
			return
		}
		rp.recordProbeResult(res)
		success := res.ok

		// FSM transition.
		prevState := f.state
		f.step(success)
		stateChanged := f.state != prevState
		if stateChanged {
			updateState()
		}

		// Dispatch watchdog action on state change (or always if debounce=false),
		// and again after a failed one: a reload can add the pool it found missing.
		if stateChanged || !cfg.Debounce || rp.standingWatchdogFailure() != "" {
			m.dispatchStateAction(ctx, rp, f.state)
		}

		// IP management on state change.
		if stateChanged && ipt != nil {
			m.handleIPTransition(ipt, cfg, f.state)
		}

		// Hooks on state change (not on count increments like RISING->RISING).
		if stateChanged {
			runHooksWithIssues(&cfg, f.state, m.issues)
		}

		if cfg.Interval == 0 {
			continue
		}
	}
}

// resendRefusedCommand sends the watchdog command state owes again, every
// fast-interval, while the last one failed. It serves an interval 0
// probe, which runs no later check that would send it. It has no
// attempt limit, because a reload can add the missing pool at any time: it ends
// when a command is carried out (true) or when the probe is stopped (false).
func (m *probeManager) resendRefusedCommand(ctx context.Context, rp *runningProbe, state State) (carriedOut bool) {
	wait := time.Duration(rp.config.FastInterval) * time.Second
	for rp.standingWatchdogFailure() != "" {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(wait):
		}
		m.dispatchStateAction(ctx, rp, state)
	}
	return true
}

// dispatchStateAction dispatches the watchdog command rp's probe owes state.
//
// The exit withdraw alone says if-exists: the reload that stops a probe can
// remove its pool too, and withdraws the routes itself. In every other state a
// missing group is a fault the operator must see, so bgp-watchdog refuses it.
func (m *probeManager) dispatchStateAction(ctx context.Context, rp *runningProbe, state State) {
	cfg := &rp.config
	switch state {
	case StateUp:
		m.dispatchCommand(ctx, rp, cmdWatchdogAnnounce, announceArgs(cfg.Group, cfg.UpMetric))
	case StateDown:
		if cfg.WithdrawOnDown {
			m.dispatchCommand(ctx, rp, cmdWatchdogWithdraw, []string{watchdogArgName, cfg.Group})
		} else {
			m.dispatchCommand(ctx, rp, cmdWatchdogAnnounce, announceArgs(cfg.Group, cfg.DownMetric))
		}
	case StateDisabled:
		if cfg.WithdrawOnDown {
			m.dispatchCommand(ctx, rp, cmdWatchdogWithdraw, []string{watchdogArgName, cfg.Group})
		} else {
			m.dispatchCommand(ctx, rp, cmdWatchdogAnnounce, announceArgs(cfg.Group, cfg.DisabledMetric))
		}
	case StateExit:
		m.dispatchCommand(ctx, rp, cmdWatchdogWithdraw, []string{watchdogArgIfExists, watchdogArgName, cfg.Group})
	case StateInit, StateRising, StateFalling, StateEnd:
		// No watchdog action for intermediate or terminal states.
	default:
		panic("BUG: invalid healthcheck state")
	}
}

// announceArgs is the arguments that announce group with med. The group is
// last, after its keyword: bgp-watchdog binds words by keyword, and only there
// is every name read as a name, `name` and `peer` included.
func announceArgs(group string, med uint32) []string {
	return []string{watchdogMetricMED, textbuf.StringInt(int64(med)), watchdogArgName, group}
}

// handleExit handles probe shutdown: withdraw routes, remove all IPs.
func (m *probeManager) handleExit(rp *runningProbe, ipt *ipTracker) {
	exitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rp.enterState(StateExit)
	m.dispatchStateAction(exitCtx, rp, StateExit)
	if ipt != nil {
		ipt.removeAll()
	}
	logger().Info("probe exited", "name", rp.config.Name)
}

// handleIPTransition manages IP addresses on state changes.
func (m *probeManager) handleIPTransition(ipt *ipTracker, cfg ProbeConfig, state State) {
	switch state {
	case StateUp:
		if cfg.IPDynamic {
			ipt.addAll()
		}
	case StateDown, StateDisabled:
		if cfg.IPDynamic {
			ipt.removeAll()
		}
	case StateInit, StateRising, StateFalling, StateExit, StateEnd:
		// No IP action for these states (EXIT handled in handleExit).
	default:
		panic("BUG: invalid healthcheck IP transition state")
	}
}

// probeRow is one row in the `{"probes": [...]}` envelope of `show bgp healthcheck`.
type probeRow struct {
	Name           string `json:"name"`
	Group          string `json:"group"`
	State          string `json:"state"`
	Command        string `json:"command"`
	Interval       uint32 `json:"interval"`
	Rise           uint32 `json:"rise"`
	Fall           uint32 `json:"fall"`
	UpMetric       uint32 `json:"up-metric"`
	DownMetric     uint32 `json:"down-metric"`
	DisabledMetric uint32 `json:"disabled-metric"`
}

// handleCommand dispatches healthcheck CLI commands without declared pipe operations.
func (m *probeManager) handleCommand(command string, args []string) (string, any, error) {
	return m.handleCommandWithPipes(command, args, nil)
}

// handleCommandWithPipes dispatches healthcheck CLI commands with declared pipe operations.
func (m *probeManager) handleCommandWithPipes(command string, args []string, pipes []sdk.PipeOperation) (string, any, error) {
	switch command {
	case cmdShowHealthcheck:
		return m.handleShowWithPipes(args, pipes)
	case cmdClearHealthcheck:
		return m.handleReset(args)
	default:
		return statusError, "", opererr.New(
			"unknown healthcheck command: "+command,
			"bgp-healthcheck serves show bgp healthcheck and clear bgp healthcheck",
			cmdShowHealthcheck,
		)
	}
}

// handleShowWithPipes returns probe status wrapped in a named `{"probes": [...]}`
// envelope (or `| status` / `| summary` rollups), narrowed server-side by
// `| limit name <name>`. The command declares no leaf and `name` as its
// default selector (commandDecls), so the dispatcher rewrites one word typed
// after it into `| limit name <word>` and refuses any other; the handler reads
// only the pipes. A name no configured probe holds is refused, listing the
// probes, so an unknown name never answers no rows.
func (m *probeManager) handleShowWithPipes(_ []string, pipes []sdk.PipeOperation) (string, any, error) {
	limitNames, err := parseHealthcheckLimitNames(pipes)
	if err != nil {
		return statusError, "", err
	}

	wantStatus := hcHasPipeOp(pipes, pipeOpStatus)
	wantSummary := hcHasPipeOp(pipes, pipeOpSummary)
	// Each view replaces the answer, so the dispatcher's partition hands the
	// command one of them at most and runs one typed after the other as the
	// catalog's generic over the first one's answer. Both handed anyway are a
	// fault between the dispatcher and this plugin, answered as one rather
	// than with one view dropped.
	if wantStatus {
		if wantSummary {
			return statusError, "", command.TwoViewsFault(cmdShowHealthcheck, pipeOpStatus, pipeOpSummary)
		}
	}

	m.mu.Lock()
	names := slices.Sorted(maps.Keys(m.probes))
	for _, wanted := range limitNames {
		if _, held := m.probes[wanted]; !held {
			m.mu.Unlock()
			return statusError, "", unknownProbeRefusal(wanted, names)
		}
	}
	probes := make([]probeRow, 0, len(names))
	var upCount, downCount, disabledCount int
	for _, name := range names {
		if len(limitNames) > 0 && !slices.Contains(limitNames, name) {
			continue
		}
		rp := m.probes[name]
		st := State(rp.fsmState.Load())
		// A dormant probe shows END and counts as the state it decided.
		switch rp.decidedState(st) {
		case StateUp:
			upCount++
		case StateDown:
			downCount++
		case StateDisabled:
			disabledCount++
		case StateInit, StateRising, StateFalling, StateExit, StateEnd:
			// Intermediate or terminal states are counted in probes-total only.
		default:
			panic("BUG: invalid healthcheck state")
		}
		probes = append(probes, probeRow{
			Name:           rp.config.Name,
			Group:          rp.config.Group,
			State:          stateName(st),
			Command:        rp.config.Command,
			Interval:       rp.config.Interval,
			Rise:           rp.config.Rise,
			Fall:           rp.config.Fall,
			UpMetric:       rp.config.UpMetric,
			DownMetric:     rp.config.DownMetric,
			DisabledMetric: rp.config.DisabledMetric,
		})
	}
	m.mu.Unlock()

	if wantStatus {
		return statusDone, map[string]any{
			"probes-total":    len(probes),
			"probes-up":       upCount,
			"probes-down":     downCount,
			"probes-disabled": disabledCount,
			"healthy":         downCount == 0,
			"probes":          probes,
		}, nil
	}
	if wantSummary {
		return statusDone, map[string]any{
			"probes-total":    len(probes),
			"probes-up":       upCount,
			"probes-down":     downCount,
			"probes-disabled": disabledCount,
		}, nil
	}

	return statusDone, map[string]any{"probes": probes}, nil
}

func hcHasPipeOp(pipes []sdk.PipeOperation, name string) bool {
	for _, op := range pipes {
		if strings.EqualFold(op.Name, name) {
			return true
		}
	}
	return false
}

func parseHealthcheckLimitNames(pipes []sdk.PipeOperation) ([]string, error) {
	var names []string
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return nil, opererr.New(
				"show bgp healthcheck | limit requires <key> <value>",
				"valid limit key for show bgp healthcheck is name",
				cmdShowHealthcheck+" | limit name <name>",
			)
		}
		if !strings.EqualFold(op.Args[0], limitKeyName) {
			return nil, opererr.New(
				"unknown | limit key for show bgp healthcheck: "+op.Args[0],
				"valid limit key for show bgp healthcheck is name",
				cmdShowHealthcheck+" | limit name <name>",
			)
		}
		names = append(names, op.Args[1])
	}
	return names, nil
}

// probeNamesListedMax bounds how many probe names a refusal lists.
const probeNamesListedMax = 16

// probeNameEchoMax bounds the refused name a refusal quotes.
const probeNameEchoMax = 64

// unknownProbeRefusal refuses a `| limit name` value no configured probe
// holds, listing the probes it holds (at most probeNamesListedMax) and naming
// the first as the fix, so the operator can retype it. held is sorted.
func unknownProbeRefusal(wanted string, held []string) error {
	if len(wanted) > probeNameEchoMax {
		wanted = wanted[:probeNameEchoMax]
	}
	var problem, why textbuf.Buffer
	problem.Str("no healthcheck probe named ").Quoted(wanted)
	fix := cmdShowHealthcheck
	if len(held) == 0 {
		why.Str("No healthcheck probe is configured.")
		return opererr.New(problem.String(), why.String(), fix)
	}
	why.Str("Configured probes are ").Str(strings.Join(held[:min(len(held), probeNamesListedMax)], ", "))
	if len(held) > probeNamesListedMax {
		why.Str(", and ").Int(int64(len(held) - probeNamesListedMax)).Str(" more")
	}
	why.Byte('.')
	return opererr.New(problem.String(), why.String(), fix+" | limit name "+held[0])
}

// handleReset withdraws the current route and restarts the probe from INIT.
// Under m.mu it cancels the probe and starts its replacement, which waits for
// the old probe's exit before its first dispatch (startProbe). It does not
// wait for that exit itself: the replacement may still be waiting on older
// predecessors, and holding m.mu across that wait would stall applyConfig.
// So the reply can return before the old probe's withdraw has run.
func (m *probeManager) handleReset(args []string) (string, any, error) {
	if len(args) < 1 {
		return statusError, "", errMissingProbeName
	}
	name := args[0]

	m.mu.Lock()
	defer m.mu.Unlock()

	rp, exists := m.probes[name]
	if !exists {
		return statusError, "", fmt.Errorf("probe %q not found", name)
	}

	if rp.config.Disable {
		return statusError, "", fmt.Errorf("probe %q is DISABLED (use 'ze config set ... disable false' to re-enable)", name)
	}

	m.retire([]*runningProbe{rp})
	m.startProbe(rp.config)

	return statusDone, map[string]string{hcKeyProbe: name, "action": "reset"}, nil
}

// dispatchCommand sends rp's command to the watchdog plugin via dispatchFn. A
// failure stands on rp, where the runtime doctor check reads it, until a later
// command is carried out.
func (m *probeManager) dispatchCommand(ctx context.Context, rp *runningProbe, command string, args []string) {
	status, _, err := m.dispatchFn(ctx, command, args, "")
	if err != nil {
		m.reportWatchdogDispatchFailed(rp, command, args, "", err)
		return
	}
	if status != statusDone {
		m.reportWatchdogDispatchFailed(rp, command, args, status, nil)
		return
	}
	rp.clearWatchdogFailure()
}
