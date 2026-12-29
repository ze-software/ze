// Design: docs/architecture/config/transaction-protocol.md -- transaction orchestrator
// Related: gateway.go -- EventGateway interface this orchestrator depends on
// Related: topics.go -- event type constants used in gateway calls
// Related: types.go -- event payload types

package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var logger = slogutil.LazyLoggerWithDesc("config.transaction", "Configuration transaction verify, apply, and rollback coordinator")

// tierFn computes dependency tiers for a set of plugin names. Rollback ack
// collection drains them in reverse tier order, and it is the only caller: the
// deadline is a sum over participants and reads no tier
// (orchestrator_budget.go). Package-level so tests can override it without
// mutating the global plugin registry.
// A transaction's participants are RUNNING processes, and nothing here carries
// the config block that started each one, so no name can be marked as declared
// by an `external` block. The cost is an ordering constraint too many when an
// external plugin shares a name with a compiled-in one: rollback acks are
// collected in a stricter order than needed, never a wrong one.
var tierFn = func(names []string) ([][]string, error) { return registry.TopologicalTiers(names, nil) }

// Report bus source and codes for config transaction error events.
// The bus is the operator-visible feed behind `ze show errors`.
const (
	reportSourceConfig       = "config"
	reportCodeCommitAborted  = "commit-aborted"  // a phase before apply failed; publishAbort names which
	reportCodeCommitRollback = "commit-rollback" // apply phase failed, rollback initiated

	// reportKeyPhase names the transaction phase in the detail map of every
	// error this file raises, so an operator can group them by phase.
	reportKeyPhase = "phase"
)

// ReportSource is the report-bus source of the events a transaction raises, for the
// layer above that tells the same failure (report.CoverErrors).
const ReportSource = reportSourceConfig

// reasonFix answers the command reason ends with, for the event that carries it, and
// none when reason has no fix or the bus cannot carry it whole.
func reasonFix(reason string) string {
	fix, found := opererr.LastFix(reason)
	// refuse-by-default: guards publishRollback -- an event with no fix says so, and its reader names show errors
	if !found {
		return ""
	}
	if len(fix) > report.FixMax {
		return ""
	}
	return fix
}

// Transaction states.
const (
	StateIdle        = "idle"
	StateVerifying   = "verifying"
	StateApplying    = "applying"
	StateCommitted   = "committed"
	StateAborted     = "aborted"
	StateRolledBack  = "rolled-back"
	StateRollingBack = "rolling-back"
)

// ErrShutdown is the cancellation CAUSE a caller sets, through
// context.WithCancelCause, when it stops a transaction because the process is
// going down. It is not an ordinary cancellation and it is not a plugin
// failure. Execute unwinds, and it emits no abort and no rollback:
//
//   - there is no running system left to restore, and every participant is
//     about to be killed, so the rollback fan-out and the broken-plugin
//     RESTART it can trigger are work started on processes that are exiting;
//   - the same events tell operators a plugin crashed when nothing crashed.
//
// An ordinary cancellation still rolls back. A reload whose own deadline
// expires mid-apply leaves participants half-applied inside a daemon that
// keeps running, and that daemon must be told to undo it.
//
// A shutdown that arrives while a rollback already runs ends that rollback:
// the wait for its acknowledgements stops, no further inverse is sent, and no
// CodeBroken plugin is restarted (RollbackContext, rollback_context.go). The
// rollback event is already out by then, so "no rollback" holds only for a
// shutdown that arrives before one started.
var ErrShutdown = errors.New("config transaction canceled by shutdown")

// Participant describes a plugin participating in a config transaction.
type Participant struct {
	// Projected holds, by section, the replacement JSON of each affected owned
	// root in Resolved. Nil for ordinary participants.
	Projected        map[rpc.SectionKey]DiffSection
	Name             string
	ConfigRoots      []string // Roots this plugin owns.
	WantsConfig      []string // Roots this plugin reads (not owner).
	ConfigOperations []ConfigOperationDecl
	VerifyBudget     int  // Estimated verify seconds.
	ApplyBudget      int  // Estimated apply seconds.
	RoutingPriority  int  // Configured RIB administrative distance for Phase 5b ordering.
	IsRouting        bool // True when participant is a routing protocol ordered in Phase 5b.
	// InstanceRoutingPriorities maps canonical network instance name ("" for
	// default, or a named VRF) to its configured RIB administrative distance
	// when a single multi-VRF routing owner serves instances with independent
	// distances (e.g., eBGP VRFs at 20 and iBGP VRFs at 200). When empty,
	// RoutingPriority applies to all of the participant's operations.
	InstanceRoutingPriorities map[string]int
	// ActivateOnly marks a routing protocol this reload started. It took the
	// candidate at Stage 2, so it owes no operation, and an activation hook is
	// all it receives (SetRoutingActivateHooks or SetRoutingActivateInstanceHooks).
	ActivateOnly bool
}

// maxStepErrorBytes caps per-plugin error strings stored in PluginStepResult.
const maxStepErrorBytes = 512

// PluginStepResult records per-plugin timing and outcome for one config transaction.
type PluginStepResult struct {
	Plugin     string `json:"plugin"`
	VerifyMS   int64  `json:"verify-ms,omitempty"`
	ApplyMS    int64  `json:"apply-ms,omitempty"`
	RollbackMS int64  `json:"rollback-ms,omitempty"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
}

// TxResult is the outcome of a transaction execution.
type TxResult struct {
	State string // Final state (StateCommitted, StateAborted, StateRolledBack).
	Err   error  // Nil when the transaction committed.
	// Operations retains actual applied order until the outer reload settles.
	// The caller MUST undo these in reverse order on outer rejection.
	Operations []ConfigOperation
	// ManagementUndo is the undo closure returned by ManagementApplyHook when
	// management applied and the transaction committed. Nil when no management
	// hook ran, when it returned nil, or when rollback already invoked it.
	ManagementUndo func(context.Context) error
	// PreTeardownUndo is the undo closure returned by PreTeardownHook when
	// pre-teardown ran and the transaction committed. Nil when no hook ran,
	// when it returned nil, or when rollback already invoked it.
	PreTeardownUndo func(context.Context) error
	// PluginSteps records per-plugin verify/apply/rollback timings and outcomes,
	// sorted deterministically by plugin name.
	PluginSteps []PluginStepResult
	// Warnings holds all structured verify warnings collected during Phase 1
	// (section verify and operation verify), sorted deterministically by
	// plugin, code, subject, and message.
	Warnings []rpc.VerifyWarning
}

// RestartFunc restarts a broken plugin via the 5-stage protocol. An error
// that wraps ErrRestartRefused says the restart was refused before the old
// process was stopped; any other error says the old process was stopped and
// no replacement runs.
type RestartFunc func(pluginName string) error

// ErrRestartRefused marks a RestartFunc error returned before the restart
// stopped the old process: the respawn limit, a disabled plugin, a daemon
// that is stopping, or no such plugin. It says nothing about whether the old
// process still runs: the process may have exited before the restart attempt.
var ErrRestartRefused = errors.New("ze refused to restart the plugin")

// OperationPlanRequest is the input to operation planning after full verify.
type OperationPlanRequest struct {
	TransactionID string
	Diffs         map[string][]DiffSection
}

// OperationPlanner returns ordering-sensitive operations for a transaction.
type OperationPlanner func(context.Context, OperationPlanRequest) ([]ConfigOperation, error)

// RoutingActivateInstanceHook activates one (owner, distance) routing bucket
// for a newly auto-loaded multi-VRF routing owner. networkInstances is nil when
// the owner activates in one bucket (default/single-bucket routers keep exact
// "{}" on routing-activate), or the sorted instance labels (using "default" for
// the default instance) when one owner spans multiple distance buckets.
type RoutingActivateInstanceHook func(ctx context.Context, networkInstances []string) error

// PreTeardownHook runs after Zone 1 verification succeeds and before any
// Phase 2 pre-teardown retire or Zone 2 interface/VRF teardown runs. It returns
// an optional undo closure invoked after rollback restores removed VRF devices.
type PreTeardownHook func(ctx context.Context) (undo func(context.Context) error, err error)

// TxCoordinator coordinates a single config transaction across participants.
// One TxCoordinator instance per transaction. Not reusable.
type TxCoordinator struct {
	gateway                      EventGateway
	participants                 []Participant
	restartFn                    RestartFunc
	operationPlanner             OperationPlanner
	operationCutover             func(context.Context) (context.Context, error)
	preTeardownHook              PreTeardownHook
	managementApplyHook          ManagementApplyHook
	routingActivateHooks         map[string]func(context.Context) error
	routingActivateInstanceHooks map[string]RoutingActivateInstanceHook
	clk                          clock.Clock
	routingStagger               time.Duration
	txID                         string

	// Deadline overrides for testing.
	verifyDeadlineOverride time.Duration
	applyDeadlineOverride  time.Duration

	// Computed apply deadlines (orchestrator_budget.go): applyBaseDeadline is
	// the unstaggered sum of participant budgets used for rollback, while
	// applyDeadline adds RoutingStaggerAllowance for Phase 5b apply.
	applyBaseDeadline time.Duration
	applyDeadline     time.Duration

	// Ack collection.
	mu           sync.Mutex
	verifyOrigin *rpc.VerifyOrigin
	warnings     []recordedWarning
	verifyAcks   map[string]VerifyAck
	applyAcks    map[string]ApplyAck
	rollbackAcks map[string]RollbackAck
	// rollbackRestarts holds, for each plugin restarted after a CodeBroken
	// rollback ack, the restart's error (nil when it succeeded). A plugin
	// absent from it was not restarted.
	rollbackRestarts map[string]error

	// Per-plugin step timing and status tracking (protected by mu).
	pluginSteps   map[string]*PluginStepResult
	verifyStarts  map[string]time.Time
	applyStarts   map[string]time.Time
	rollbackStart time.Time

	// Channels for ack notification.
	verifyOKCh     chan VerifyAck
	verifyFailedCh chan VerifyAck
	applyOKCh      chan ApplyAck
	applyFailedCh  chan ApplyAck
	rollbackOKCh   chan RollbackAck

	// Stored unsubscribe functions for cleanup.
	unsubs []func()
}

// NewTxCoordinator creates a transaction coordinator.
//
// gateway is the orchestrator's view of the stream event system; the Server
// in internal/component/plugin/server provides a ConfigEventGateway adapter
// that satisfies it. gateway MUST NOT be nil.
//
// All participant names MUST satisfy ValidatePluginName: a participant whose
// name is reserved (ok, failed, abort) would cause the per-plugin event types
// produced by EventVerifyFor/EventApplyFor to collide with broadcast or ack
// event types, silently breaking the transaction. The constructor rejects
// such participants with an error. See topics.go ReservedPluginNames for
// the reserved set.
//
// restartFn may be nil if broken-plugin recovery is not needed.
func NewTxCoordinator(gateway EventGateway, participants []Participant, restartFn RestartFunc) (*TxCoordinator, error) {
	if gateway == nil {
		return nil, errors.New("NewTxCoordinator: gateway must not be nil")
	}
	for _, p := range participants {
		if err := ValidatePluginName(p.Name); err != nil {
			return nil, fmt.Errorf("NewTxCoordinator: participant %q: %w", p.Name, err)
		}
	}
	return &TxCoordinator{
		gateway:          gateway,
		participants:     participants,
		restartFn:        restartFn,
		clk:              clock.RealClock{},
		routingStagger:   DefaultRoutingStagger,
		txID:             textbuf.StrInt("tx-", time.Now().UnixNano()),
		verifyAcks:       make(map[string]VerifyAck),
		applyAcks:        make(map[string]ApplyAck),
		rollbackAcks:     make(map[string]RollbackAck),
		rollbackRestarts: make(map[string]error),
		pluginSteps:      make(map[string]*PluginStepResult, len(participants)),
		verifyStarts:     make(map[string]time.Time, len(participants)),
		applyStarts:      make(map[string]time.Time, len(participants)),
		verifyOKCh:       make(chan VerifyAck, len(participants)),
		verifyFailedCh:   make(chan VerifyAck, len(participants)),
		applyOKCh:        make(chan ApplyAck, len(participants)),
		applyFailedCh:    make(chan ApplyAck, len(participants)),
		rollbackOKCh:     make(chan RollbackAck, len(participants)),
	}, nil
}

// TransactionID returns the unique ID for this transaction.
func (o *TxCoordinator) TransactionID() string { return o.txID }

// ApplyDeadline returns the computed apply deadline duration.
func (o *TxCoordinator) ApplyDeadline() time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.applyDeadline
}

// SetVerifyDeadline overrides the verify deadline (for testing).
func (o *TxCoordinator) SetVerifyDeadline(d time.Duration) { o.verifyDeadlineOverride = d }

// SetApplyDeadlineOverride overrides the apply deadline (for testing).
func (o *TxCoordinator) SetApplyDeadlineOverride(d time.Duration) { o.applyDeadlineOverride = d }

// SetOperationPlanner sets the operation planner used after full-config verify.
func (o *TxCoordinator) SetOperationPlanner(fn OperationPlanner) { o.operationPlanner = fn }

// SetOperationCutover joins a staged publication after the operation journal
// has acknowledged every Apply and before owners Commit a prepared snapshot.
func (o *TxCoordinator) SetOperationCutover(fn func(context.Context) (context.Context, error)) {
	o.operationCutover = fn
}

// SetPreTeardownHook installs the hook invoked strictly after Zone 1
// verification succeeds and before any Phase 2 retire or Zone 2 teardown runs.
func (o *TxCoordinator) SetPreTeardownHook(fn PreTeardownHook) {
	o.preTeardownHook = fn
}

// SetManagementApplyHook installs the hook invoked at the Zone 2 -> Zone 3
// boundary (after addressing settles, before routing protocols apply).
func (o *TxCoordinator) SetManagementApplyHook(fn ManagementApplyHook) {
	o.managementApplyHook = fn
}

// SetRoutingActivateHooks installs per-owner activation hooks for newly
// auto-loaded routing protocol participants whose Stage 2 configuration already
// ran and whose Phase 5b activation must interleave in unified ascending
// (RoutingPriority, Owner) order with running routing protocols. Hooked
// participants skip verify/rollback events and run their hook inside
// OperationExecutor.Execute under the same continuous Phase 5b stagger.
func (o *TxCoordinator) SetRoutingActivateHooks(hooks map[string]func(context.Context) error) {
	o.routingActivateHooks = hooks
}

// SetRoutingActivateInstanceHooks installs per-owner activation hooks that
// receive the bucket's network-instances list (nil for single-bucket/default
// routers so routing-activate stays exact "{}").
func (o *TxCoordinator) SetRoutingActivateInstanceHooks(hooks map[string]RoutingActivateInstanceHook) {
	o.routingActivateInstanceHooks = hooks
}

func (o *TxCoordinator) hasRoutingActivateHook(name string) bool {
	if len(o.routingActivateHooks) > 0 && o.routingActivateHooks[name] != nil {
		return true
	}
	return len(o.routingActivateInstanceHooks) > 0 && o.routingActivateInstanceHooks[name] != nil
}

func (o *TxCoordinator) participantByName(name string) (Participant, bool) {
	for _, p := range o.participants {
		if p.Name == name {
			return p, true
		}
	}
	return Participant{}, false
}

// SetClock injects the clock used for Phase 5b inter-protocol routing stagger.
// A nil clock resets to clock.RealClock{}.
func (o *TxCoordinator) SetClock(clk clock.Clock) {
	if clk == nil {
		clk = clock.RealClock{}
	}
	o.clk = clk
}

// SetRoutingStagger configures the start-to-start interval between distinct
// Phase 5b routing protocol owners. A non-positive duration disables stagger.
func (o *TxCoordinator) SetRoutingStagger(d time.Duration) {
	if d < 0 {
		d = 0
	}
	o.routingStagger = d
}

// ParticipantBudgets returns the current budgets for a participant.
func (o *TxCoordinator) ParticipantBudgets(name string) Participant {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, p := range o.participants {
		if p.Name == name {
			return p
		}
	}
	return Participant{}
}

// Execute runs the full transaction: verify -> apply -> commit (or rollback).
// Blocks until the transaction completes or the context is canceled.
func (o *TxCoordinator) Execute(ctx context.Context, diffs map[string][]DiffSection) *TxResult {
	o.subscribeAcks()
	defer o.unsubscribeAcks()

	// Phase 1: Verify.
	if err := o.runVerify(ctx, diffs); err != nil {
		if canceledByShutdown(ctx) {
			return o.abortForShutdown("verify", err)
		}
		o.publishAbort(ctx, "verify", err.Error())
		return &TxResult{State: StateAborted, Err: err, Warnings: o.snapshotWarnings(), PluginSteps: o.snapshotPluginSteps(StateAborted)}
	}

	// Phase 2, ordered: every participant with a diff is a node in the
	// operation graph, so the ordered path runs whenever a planner is
	// installed. A participant the planner produced no operation for is
	// carried by a coarse section-apply node (operationNodes), which is what
	// makes the coverage unconditional: the path used to be abandoned for the
	// whole transaction as soon as one participant could not be decomposed,
	// and the operations that WERE ordered lost their order with it.
	if o.operationPlanner != nil {
		sorted, phase, err := o.verifyOperationPlan(ctx, diffs)
		if err != nil {
			if canceledByShutdown(ctx) {
				return o.abortForShutdown(phase, err)
			}
			o.publishAbort(ctx, phase, err.Error())
			return &TxResult{State: StateAborted, Err: err, Warnings: o.snapshotWarnings(), PluginSteps: o.snapshotPluginSteps(StateAborted)}
		}
		if riskErr := o.checkRiskGate(); riskErr != nil {
			o.emitVerifyAbort(riskErr.Error())
			return &TxResult{State: StateAborted, Err: riskErr, Warnings: o.snapshotWarnings(), PluginSteps: o.snapshotPluginSteps(StateAborted)}
		}
		return o.runOperationPath(ctx, sorted, diffs)
	}

	// Phase 1 -> Phase 2 risk warning gate (unordered path).
	if riskErr := o.checkRiskGate(); riskErr != nil {
		o.emitVerifyAbort(riskErr.Error())
		return &TxResult{State: StateAborted, Err: riskErr, Warnings: o.snapshotWarnings(), PluginSteps: o.snapshotPluginSteps(StateAborted)}
	}

	var preTeardownUndo func(context.Context) error
	if o.preTeardownHook != nil {
		undo, err := o.preTeardownHook(ctx)
		if err != nil {
			if canceledByShutdown(ctx) {
				return o.abortForShutdown("pre-teardown", err)
			}
			if errors.Is(err, ErrShutdown) {
				return o.abortForShutdown("pre-teardown", err)
			}
			o.publishAbort(ctx, "pre-teardown", err.Error())
			return &TxResult{State: StateAborted, Err: err, Warnings: o.snapshotWarnings(), PluginSteps: o.snapshotPluginSteps(StateAborted)}
		}
		preTeardownUndo = undo
	}

	// Phase 2, unordered: the section apply, which is the path when no
	// operation planner is installed.
	var mgmtUndo func(context.Context) error
	if o.managementApplyHook != nil {
		undo, err := o.managementApplyHook(ctx)
		if err != nil {
			if canceledByShutdown(ctx) {
				return o.abortForShutdown("apply", err)
			}
			res := o.rollBackWithHooks(ctx, fmt.Errorf("management apply failed: %w", err), nil, preTeardownUndo)
			res.Warnings = o.snapshotWarnings()
			return res
		}
		mgmtUndo = undo
	}
	if err := o.runApply(ctx, diffs); err != nil {
		if canceledByShutdown(ctx) {
			return o.abortForShutdown("apply", err)
		}
		res := o.rollBackWithHooks(ctx, err, mgmtUndo, preTeardownUndo)
		res.Warnings = o.snapshotWarnings()
		return res
	}

	// Phase 3: Commit.
	o.publishCommitted()
	o.publishApplied()

	return &TxResult{
		State:           StateCommitted,
		ManagementUndo:  mgmtUndo,
		PreTeardownUndo: preTeardownUndo,
		Warnings:        o.snapshotWarnings(),
		PluginSteps:     o.snapshotPluginSteps(StateCommitted),
	}
}

// subscribeAcks registers engine handlers for all config ack event types.
// Handlers parse the payload, filter by transaction ID, and push the ack
// onto the appropriate channel for the orchestrator's main loop.
//
// Channel sends are NON-BLOCKING (see trySendVerifyAck/Apply/Rollback).
// Engine handlers run synchronously inside the publisher's goroutine
// (see Server.dispatchEngineEvent), so a blocked send would block whoever
// emitted the event. Each ack channel is sized for one ack per active
// participant; if a plugin sends more acks than expected (duplicate, retry,
// malicious) the excess is dropped with a warning log instead of stalling
// the emitter.
//
// applyOKCh is read by runApply alone, so on the ordered path a coarse node's
// section ack lands in it and stays there. That is the design and not a leak.
// The executor subscribes to the same event for the node it is waiting on
// (OperationExecutor.Execute), so the ack is consumed where the wait is; and
// the buffer holds one per participant, which is the most that can arrive,
// because a participant gets at most one coarse node. What the undrained copy
// carries is a budget refresh nothing would read: the bridge fills both budget
// fields of an ack from the plugin's registration (registrationVerifyBudget,
// config_tx_bridge.go), which is where buildTxInputs read them, and this
// coordinator is discarded with its transaction. The verify ack is the one
// that has a reader, and runVerify drains it on both paths.
func (o *TxCoordinator) subscribeAcks() {
	// Snapshot participant names once before any callback runs: updateParticipantApplyBudget
	// mutates Participant.ApplyBudget under o.mu while subscriber callbacks are active.
	knownParticipants := make(map[string]struct{}, len(o.participants))
	for i := range o.participants {
		knownParticipants[o.participants[i].Name] = struct{}{}
	}
	// Give each subscription its own set. A verify ack must never consume
	// the same participant's apply or rollback slot.
	ackFilter := func(eventType, unknownMessage, duplicateMessage string) func(string, string) bool {
		var seenMu sync.Mutex
		seen := make(map[string]struct{}, len(knownParticipants))
		return func(txID, name string) bool {
			if txID != o.txID {
				return false
			}
			if _, known := knownParticipants[name]; !known {
				logger().Warn(unknownMessage,
					"tx", o.txID, "plugin", name, "event-type", eventType,
					"code", diagnostic.CodeDoctorPluginRequestRefused)
				return false
			}
			seenMu.Lock()
			if _, duplicate := seen[name]; duplicate {
				seenMu.Unlock()
				logger().Warn(duplicateMessage,
					"tx", o.txID, "plugin", name, "event-type", eventType,
					"code", diagnostic.CodeDoctorPluginRequestRefused)
				return false
			}
			seen[name] = struct{}{}
			seenMu.Unlock()
			return true
		}
	}

	subscribeVerifyAck := func(eventType string, ch chan<- VerifyAck) {
		accept := ackFilter(eventType, "ignoring verify ack from unknown plugin", "ignoring duplicate verify ack")
		unsub := o.gateway.SubscribeConfigEvent(eventType, func(payload []byte) {
			var ack VerifyAck
			if err := json.Unmarshal(payload, &ack); err != nil {
				return
			}
			if accept(ack.TransactionID, ack.Plugin) {
				trySendVerifyAck(ch, ack, o.txID, eventType)
			}
		})
		o.unsubs = append(o.unsubs, unsub)
	}

	subscribeApplyAck := func(eventType string, ch chan<- ApplyAck) {
		accept := ackFilter(eventType, "ignoring apply ack from unknown plugin", "ignoring duplicate apply ack")
		unsub := o.gateway.SubscribeConfigEvent(eventType, func(payload []byte) {
			var ack ApplyAck
			if err := json.Unmarshal(payload, &ack); err != nil {
				return
			}
			if accept(ack.TransactionID, ack.Plugin) {
				trySendApplyAck(ch, ack, o.txID, eventType)
			}
		})
		o.unsubs = append(o.unsubs, unsub)
	}

	subscribeVerifyAck(EventVerifyOK, o.verifyOKCh)
	subscribeVerifyAck(EventVerifyFailed, o.verifyFailedCh)
	subscribeApplyAck(EventApplyOK, o.applyOKCh)
	subscribeApplyAck(EventApplyFailed, o.applyFailedCh)

	acceptRollback := ackFilter(EventRollbackOK, "ignoring rollback ack from unknown plugin", "ignoring duplicate rollback ack")
	o.unsubs = append(o.unsubs, o.gateway.SubscribeConfigEvent(EventRollbackOK, func(payload []byte) {
		var ack RollbackAck
		if err := json.Unmarshal(payload, &ack); err != nil {
			return
		}
		if acceptRollback(ack.TransactionID, ack.Plugin) {
			trySendRollbackAck(o.rollbackOKCh, ack, o.txID)
		}
	}))
}

func trySendVerifyAck(ch chan<- VerifyAck, ack VerifyAck, txID, eventType string) {
	select {
	case ch <- ack:
	default:
		logger().Warn("ack channel full, dropping verify ack",
			"tx", txID, "plugin", ack.Plugin, "event-type", eventType)
	}
}

func trySendApplyAck(ch chan<- ApplyAck, ack ApplyAck, txID, eventType string) {
	select {
	case ch <- ack:
	default:
		logger().Warn("ack channel full, dropping apply ack",
			"tx", txID, "plugin", ack.Plugin, "event-type", eventType)
	}
}

func trySendRollbackAck(ch chan<- RollbackAck, ack RollbackAck, txID string) {
	select {
	case ch <- ack:
	default:
		logger().Warn("ack channel full, dropping rollback ack",
			"tx", txID, "plugin", ack.Plugin, "event-type", EventRollbackOK)
	}
}

// runVerify publishes verify events and collects acks.
func (o *TxCoordinator) runVerify(ctx context.Context, diffs map[string][]DiffSection) error {
	deadline := o.computeVerifyDeadline()
	deadlineMS := time.Now().Add(deadline).UnixMilli()

	for _, p := range o.participants {
		if o.hasRoutingActivateHook(p.Name) {
			continue
		}
		pluginDiffs := p.FilterDiffs(diffs)
		if len(pluginDiffs) == 0 {
			continue
		}
		o.recordVerifyStart(p.Name, time.Now())
		ev := VerifyEvent{
			TransactionID: o.txID,
			Diffs:         pluginDiffs,
			DeadlineMS:    deadlineMS,
			Origin:        o.getVerifyOrigin(),
		}
		payload, err := json.Marshal(ev)
		if err != nil {
			o.recordVerifyResult(p.Name, true, err.Error())
			return fmt.Errorf("marshal verify event for %s: %w", p.Name, err)
		}
		if _, err := o.gateway.EmitConfigEvent(EventVerifyFor(p.Name), payload); err != nil {
			o.recordVerifyResult(p.Name, true, err.Error())
			return fmt.Errorf("emit verify event for %s: %w", p.Name, err)
		}
	}

	timer := time.NewTimer(deadline)
	defer timer.Stop()

	expected := o.expectedParticipants(diffs)
	for len(expected) > 0 {
		select {
		case ack := <-o.verifyOKCh:
			if _, ok := expected[ack.Plugin]; !ok {
				logger().Warn("ignoring unexpected or duplicate verify ack",
					"tx", o.txID, "plugin", ack.Plugin,
					"code", diagnostic.CodeDoctorPluginRequestRefused)
				continue
			}
			delete(expected, ack.Plugin)
			o.mu.Lock()
			o.verifyAcks[ack.Plugin] = ack
			if ack.ApplyBudgetSecs > 0 {
				o.updateParticipantApplyBudget(ack.Plugin, ack.ApplyBudgetSecs)
			}
			o.mu.Unlock()
			o.recordWarnings(ack.Plugin, ack.Warnings)
			o.recordVerifyResult(ack.Plugin, false, "")
		case ack := <-o.verifyFailedCh:
			if _, ok := expected[ack.Plugin]; !ok {
				logger().Warn("ignoring unexpected verify-failed ack",
					"tx", o.txID, "plugin", ack.Plugin,
					"code", diagnostic.CodeDoctorPluginRequestRefused)
				continue
			}
			o.mu.Lock()
			o.verifyAcks[ack.Plugin] = ack
			o.mu.Unlock()
			o.recordWarnings(ack.Plugin, ack.Warnings)
			o.recordVerifyResult(ack.Plugin, true, ack.Error)
			return fmt.Errorf("plugin %s verify failed: %s", ack.Plugin, ack.Error)
		case <-timer.C:
			for name := range expected {
				o.recordVerifyResult(name, true, "verify timeout")
			}
			return fmt.Errorf("verify timeout after %v", deadline)
		case <-ctx.Done():
			for name := range expected {
				o.recordVerifyResult(name, true, ctx.Err().Error())
			}
			return ctx.Err()
		}
	}

	return nil
}

// runApply publishes apply events and collects acks.
func (o *TxCoordinator) runApply(ctx context.Context, diffs map[string][]DiffSection) error {
	o.mu.Lock()
	o.applyBaseDeadline = o.computeBaseApplyDeadline()
	o.applyDeadline = o.computeApplyDeadline()
	deadline := o.applyDeadline
	o.mu.Unlock()

	deadlineMS := time.Now().Add(deadline).UnixMilli()

	for _, p := range o.participants {
		if o.hasRoutingActivateHook(p.Name) {
			o.recordApplyStart(p.Name, time.Now())
			if err := o.invokeRoutingActivateHook(ctx, p); err != nil {
				o.recordApplyResult(p.Name, true, err.Error())
				return err
			}
			o.recordApplyResult(p.Name, false, "")
			continue
		}
		pluginDiffs := p.FilterDiffs(diffs)
		if len(pluginDiffs) == 0 {
			continue
		}
		o.recordApplyStart(p.Name, time.Now())
		if err := emitSectionApply(o.gateway, o.txID, p.Name, pluginDiffs, deadlineMS); err != nil {
			o.recordApplyResult(p.Name, true, err.Error())
			return err
		}
	}

	timer := time.NewTimer(deadline)
	defer timer.Stop()

	expected := o.expectedParticipants(diffs)
	for len(expected) > 0 {
		select {
		case ack := <-o.applyOKCh:
			if _, ok := expected[ack.Plugin]; !ok {
				logger().Warn("ignoring unexpected or duplicate apply ack",
					"tx", o.txID, "plugin", ack.Plugin,
					"code", diagnostic.CodeDoctorPluginRequestRefused)
				continue
			}
			delete(expected, ack.Plugin)
			o.mu.Lock()
			o.applyAcks[ack.Plugin] = ack
			if ack.VerifyBudgetSecs > 0 {
				o.updateParticipantVerifyBudget(ack.Plugin, ack.VerifyBudgetSecs)
			}
			if ack.ApplyBudgetSecs > 0 {
				o.updateParticipantApplyBudget(ack.Plugin, ack.ApplyBudgetSecs)
			}
			o.mu.Unlock()
			o.recordApplyResult(ack.Plugin, false, "")
		case ack := <-o.applyFailedCh:
			if _, ok := expected[ack.Plugin]; !ok {
				logger().Warn("ignoring unexpected apply-failed ack",
					"tx", o.txID, "plugin", ack.Plugin,
					"code", diagnostic.CodeDoctorPluginRequestRefused)
				continue
			}
			o.mu.Lock()
			o.applyAcks[ack.Plugin] = ack
			o.mu.Unlock()
			o.recordApplyResult(ack.Plugin, true, ack.Error)
			return fmt.Errorf("plugin %s apply failed: %s", ack.Plugin, ack.Error)
		case <-timer.C:
			for name := range expected {
				o.recordApplyResult(name, true, "apply timeout")
			}
			return fmt.Errorf("apply timeout after %v", deadline)
		case <-ctx.Done():
			for name := range expected {
				o.recordApplyResult(name, true, ctx.Err().Error())
			}
			return ctx.Err()
		}
	}

	return nil
}

func (o *TxCoordinator) invokeRoutingActivateHook(ctx context.Context, p Participant) error {
	if hook := o.routingActivateInstanceHooks[p.Name]; hook != nil {
		buckets := participantRoutingBuckets(p)
		if len(buckets) > 1 {
			for _, bucket := range buckets {
				if err := hook(ctx, bucket.NetworkInstances); err != nil {
					return err
				}
			}
			return nil
		}
		return hook(ctx, nil)
	}
	if hook := o.routingActivateHooks[p.Name]; hook != nil {
		return hook(ctx)
	}
	return nil
}

// emitSectionApply publishes one participant's section apply event. The
// orchestrator's own apply phase and the executor's coarse node both call it,
// so a coarse node carries the payload the section apply carries: same
// participant, same diffs, same deadline.
func emitSectionApply(gateway EventGateway, txID, name string, diffs []DiffSection, deadlineMS int64) error {
	payload, err := json.Marshal(ApplyEvent{TransactionID: txID, Diffs: diffs, DeadlineMS: deadlineMS})
	if err != nil {
		return fmt.Errorf("marshal apply event for %s: %w", name, err)
	}
	if _, err := gateway.EmitConfigEvent(EventApplyFor(name), payload); err != nil {
		return fmt.Errorf("emit apply event for %s: %w", name, err)
	}
	return nil
}

// operationNodes returns every node the operation graph carries: the
// operations the planner produced, plus one coarse section-apply node for each
// participant that has diffs and owns none of them.
//
// Coverage is what makes the ordering unconditional. A participant with no
// node is reached by no phase of the operation path, so it would be verified
// and never applied, and its config change would be discarded while the
// transaction reported success.
//
// A coarse node carries no Root and no Target on purpose. It stands for one
// PARTICIPANT, which receives one section apply carrying every root it
// declared, so no single root names it; and it has no resource identity to
// order by, so no constraint rule matches it and the graph gives it no edge.
// One coarse node does name resources, and the planner supplies it rather than
// this function: the activation of a routing protocol the reload started, which
// declares what the operations dropped for it would have produced.
//
// Its position is therefore not decided here. The solver places it between the
// addresses this commit adds and the starts that bind them, because the core
// cannot tell whether a root with no operations binds one and the fail-safe
// default says it does (placeZone3Nodes in solver.go). The order this
// function appends them in decides only the order of two non-routing coarse
// nodes against each other; routing coarse nodes are ordered by ascending
// (RoutingPriority, ownerName) in Phase 5b.
func (o *TxCoordinator) operationNodes(ops []ConfigOperation, diffs map[string][]DiffSection) []ConfigOperation {
	uncovered := o.participantsWithoutOperations(ops, diffs)
	nodes := make([]ConfigOperation, 0, len(ops)+len(uncovered))
	nodes = append(nodes, ops...)
	for _, name := range uncovered {
		if o.hasRoutingActivateHook(name) {
			if p, found := o.participantByName(name); found {
				if buckets := participantRoutingBuckets(p); len(buckets) > 1 {
					for _, bucket := range buckets {
						nodes = append(nodes, SectionApplyBucketNode(name, bucket.Distance, bucket.NetworkInstances, nil))
					}
					continue
				}
			}
		}
		nodes = append(nodes, SectionApplyNode(name, nil))
	}
	return nodes
}

// sectionDiffsFor returns the diff sections one participant receives through
// the section apply, and reports whether that participant has any. The
// executor installs it for the coarse nodes, so Participant.FilterDiffs stays the single
// predicate deciding what a participant is sent, whichever path sends it.
func (o *TxCoordinator) sectionDiffsFor(diffs map[string][]DiffSection) SectionDiffs {
	return func(name string) ([]DiffSection, bool) {
		for _, p := range o.participants {
			if p.Name != name {
				continue
			}
			sections := p.FilterDiffs(diffs)
			return sections, len(sections) > 0
		}
		return nil, false
	}
}

func (o *TxCoordinator) runOperationPath(ctx context.Context, sorted []ConfigOperation, diffs map[string][]DiffSection) *TxResult {
	var preTeardownUndo func(context.Context) error
	if o.preTeardownHook != nil {
		undo, err := o.preTeardownHook(ctx)
		if err != nil {
			if canceledByShutdown(ctx) {
				return o.abortForShutdown("pre-teardown", err)
			}
			if errors.Is(err, ErrShutdown) {
				return o.abortForShutdown("pre-teardown", err)
			}
			o.publishAbort(ctx, "pre-teardown", err.Error())
			return &TxResult{State: StateAborted, Err: err, Warnings: o.snapshotWarnings(), PluginSteps: o.snapshotPluginSteps(StateAborted)}
		}
		preTeardownUndo = undo
	}

	priorities := RoutingPrioritiesFromParticipants(o.participants)
	instancePriorities := InstanceRoutingPrioritiesFromParticipants(o.participants)
	executor := NewOperationExecutor(o.gateway, o.txID)
	executor.SetSectionDiffs(o.sectionDiffsFor(diffs))
	executor.SetRoutingPriorities(priorities)
	executor.SetInstanceRoutingPriorities(instancePriorities)
	executor.SetClock(o.clk)
	executor.SetRoutingStagger(o.routingStagger)
	executor.SetManagementApplyHook(o.managementApplyHook)
	executor.SetRoutingActivateHooks(o.routingActivateHooks)
	executor.SetRoutingActivateInstanceHooks(o.routingActivateInstanceHooks)
	o.mu.Lock()
	o.applyBaseDeadline = o.computeBaseApplyDeadline()
	o.applyDeadline = o.computeApplyDeadline()
	deadline := o.applyDeadline
	o.mu.Unlock()
	executor.SetRollbackBudget(o.computeRollbackDeadline())
	executor.afterRollback = o.restoreSectionsAfterOperationUndo

	applyStart := time.Now()
	for i := range sorted {
		if sorted[i].Owner != "" {
			o.recordApplyStart(sorted[i].Owner, applyStart)
		}
	}
	applyCtx, applyCancel := context.WithTimeout(ctx, deadline)
	applyDeadlineAt, _ := applyCtx.Deadline()
	executor.SetDeadlineMS(applyDeadlineAt.UnixMilli())
	applyErr := executor.Execute(applyCtx, sorted)
	applyCancel()
	for i := range sorted {
		owner := sorted[i].Owner
		if owner == "" {
			continue
		}
		if applyErr != nil {
			if owner == executor.failedOwner {
				errMsg := executor.failedErr
				if errMsg == "" {
					errMsg = applyErr.Error()
				}
				o.recordApplyResult(owner, true, errMsg)
				continue
			}
		}
		o.recordApplyResult(owner, false, "")
	}
	if applyErr != nil {
		if canceledByShutdown(ctx) {
			return o.abortForShutdown("operation apply", applyErr)
		}
		applyErr = o.runPreTeardownUndo(ctx, applyErr, preTeardownUndo)
		return &TxResult{State: StateRolledBack, Err: applyErr, Warnings: o.snapshotWarnings(), PluginSteps: o.snapshotPluginSteps(StateRolledBack)}
	}

	// The commit phase gets an interval of its own, as long as the apply
	// deadline, starting when the last apply was acknowledged. Under the apply
	// context it had only what apply left over, so an apply that finished just
	// inside its budget timed out its commit acks and a fully applied
	// transaction was rolled back. No plugin declares a commit budget; the
	// apply budget is each owner's own estimate of its heaviest step, and a
	// commit reaches the same owners one at a time, so the same sum bounds it.
	commitBase := ctx
	if o.operationCutover != nil {
		var err error
		commitBase, err = o.operationCutover(ctx)
		if err != nil {
			rollbackErr := executor.Rollback(ctx, sorted, err)
			if canceledByShutdown(ctx) {
				return o.abortForShutdown("operation cutover", rollbackErr)
			}
			rollbackErr = o.runPreTeardownUndo(ctx, rollbackErr, preTeardownUndo)
			return &TxResult{State: StateRolledBack, Err: rollbackErr, Warnings: o.snapshotWarnings(), PluginSteps: o.snapshotPluginSteps(StateRolledBack)}
		}
	}
	commitCtx, commitCancel := context.WithTimeout(commitBase, deadline)
	defer commitCancel()
	commitDeadlineAt, _ := commitCtx.Deadline()
	executor.SetDeadlineMS(commitDeadlineAt.UnixMilli())
	if err := executor.Commit(commitCtx, sorted); err != nil {
		if canceledByShutdown(ctx) {
			return o.abortForShutdown("operation commit", err)
		}
		rollbackErr := executor.Rollback(ctx, sorted, err)
		if canceledByShutdown(ctx) {
			return o.abortForShutdown("operation rollback", rollbackErr)
		}
		rollbackErr = o.runPreTeardownUndo(ctx, rollbackErr, preTeardownUndo)
		return &TxResult{State: StateRolledBack, Err: rollbackErr, Warnings: o.snapshotWarnings(), PluginSteps: o.snapshotPluginSteps(StateRolledBack)}
	}
	o.publishCommitted()
	o.publishApplied()
	return &TxResult{
		State:           StateCommitted,
		Operations:      sorted,
		ManagementUndo:  executor.ManagementUndo(),
		PreTeardownUndo: preTeardownUndo,
		Warnings:        o.snapshotWarnings(),
		PluginSteps:     o.snapshotPluginSteps(StateCommitted),
	}
}

// HasRoutingPriority reports whether p is a routing protocol participant
// ordered in Phase 5b. Setting IsRouting allows administrative distance 0 to
// be distinguished from a zero-value non-routing Participant{}, while a
// positive RoutingPriority or non-empty InstanceRoutingPriorities also marks p
// as routing.
func (p Participant) HasRoutingPriority() bool {
	return p.IsRouting || p.RoutingPriority > 0 || len(p.InstanceRoutingPriorities) > 0
}

// OwnedDiffs returns the effective sections for one of this participant's
// ConfigRoots. Callers MUST check ownership before asking for the root.
// A projected change alone creates a section only for this participant.
func (p Participant) OwnedDiffs(root string, allDiffs map[string][]DiffSection) []DiffSection {
	sections := allDiffs[root]
	var answers []DiffSection
	for key, answer := range p.Projected {
		if key.Root == root {
			answers = append(answers, answer)
		}
	}
	if len(answers) == 0 {
		return sections
	}
	slices.SortFunc(answers, func(a, b DiffSection) int { return strings.Compare(a.NetworkInstance, b.NetworkInstance) })
	// The shared diff has at most one section for each root and instance. It
	// belongs to every participant, so the answers go on a copy.
	owned := slices.Clone(sections)
	for _, answer := range answers {
		at := slices.IndexFunc(owned, func(section DiffSection) bool { return section.Key() == answer.Key() })
		if at < 0 {
			owned = append(owned, answer)
			continue
		}
		owned[at].Resolved = answer.Resolved
	}
	return owned
}

// FilterDiffs returns the diff sections this participant receives, deduplicating
// roots in ConfigRoots and WantsConfig. A nonempty result defines section verify
// participation, for both the coordinator and bridges staging verify answers.
func (p Participant) FilterDiffs(allDiffs map[string][]DiffSection) []DiffSection {
	seen := make(map[string]bool, len(p.ConfigRoots)+len(p.WantsConfig))
	var result []DiffSection
	for _, root := range p.ConfigRoots {
		if seen[root] {
			continue
		}
		seen[root] = true
		result = append(result, p.OwnedDiffs(root, allDiffs)...)
	}
	for _, root := range p.WantsConfig {
		if sections, ok := allDiffs[root]; ok && !seen[root] {
			seen[root] = true
			result = append(result, sections...)
		}
	}
	return result
}

// participantsWithoutOperations returns the names of participants that have
// diffs to apply but own none of ops, sorted so the synthesized nodes are the
// same on every run.
//
// The sort is what makes the coarse order a decision. The participant order it
// is given comes from a walk of the process manager's map
// (ProcessManager.AllProcesses, read by the reload's affected loop), so two
// runs of one commit applied two coarse sections in two different orders, and
// the test that fences the placement failed 2 runs in 20. Nothing orders one
// uncovered participant against another -- each stands for a whole section on
// a root the core knows nothing about -- so any stable order is correct and an
// unstable one is not.
//
// It is the input to coarse-node synthesis (operationNodes). runVerify,
// runApply and this function all decide "does this participant take part" with
// the same Participant.FilterDiffs predicate, so a participant can never be verified by
// one and skipped by another.
//
// The check is per-PARTICIPANT rather than per-root because that is the
// granularity the apply events use: one participant receives one section apply
// carrying every root it declared. So a decomposer MUST be all-or-nothing for
// a root it claims. `interface` covers its whole root: an address and an
// interface become one operation each, and every key it has no primitive for
// rides the configure operation it closes with (decomposeIfaceOperations in
// internal/component/iface/operation.go). `bgp` returns none unless the diff
// touches a peer (bgpDiffTouchesPeer). A decomposer that instead emitted
// operations covering only PART of its root's diff would make its participant
// look covered, and the remainder would reach nothing: that is a defect in the
// decomposer, and this is the contract it must meet.
//
// `interface` used to answer nothing at all when any key in its diff was one
// it had no primitive for, which met this contract and lost the address
// ordering with it: a commit that edited an MTU and moved an address emitted
// no address operation, so the core read no disturbance and every binder bound
// to that address stayed up while the section apply moved it.
//
// The order decides only how two non-routing coarse nodes sit against each
// other: where they sit against the decomposed operations and Phase 5b routing
// nodes is placeZone3Nodes (solver.go), which puts non-routing coarse sections
// after the addresses this commit adds and before routing protocols.
func (o *TxCoordinator) participantsWithoutOperations(ops []ConfigOperation, diffs map[string][]DiffSection) []string {
	owners := make(map[string]struct{}, len(ops))
	for i := range ops {
		if IsSectionRetire(&ops[i]) {
			continue
		}
		if ops[i].Owner != "" {
			owners[ops[i].Owner] = struct{}{}
		}
	}
	var uncovered []string
	for _, p := range o.participants {
		if !o.hasRoutingActivateHook(p.Name) && len(p.FilterDiffs(diffs)) == 0 {
			continue
		}
		if _, ok := owners[p.Name]; !ok {
			uncovered = append(uncovered, p.Name)
		}
	}
	slices.Sort(uncovered)
	return uncovered
}

// ErrParticipantRootUncovered reports a participant that owns operations for
// one of the roots it has diffs on and none for another.
var ErrParticipantRootUncovered = errors.New("participant decomposes one of its roots and leaves another unapplied")

// checkOperationRootCoverage refuses a transaction in which a participant owns
// an operation for one root it has diffs on and no operation for another.
//
// It is a GUARD, and it fails closed. Coarse-node synthesis asks whether a
// participant owns ANY operation (participantsWithoutOperations), because one
// participant receives one section apply carrying every root it declared. A
// participant that decomposes root A therefore reads as covered, and its diff
// on root B reaches no phase: no operation carries it, no coarse node stands
// for it, and the transaction commits over a change nothing applied. One root
// has a section for each network instance, so the check is made for each root
// and instance: an operation for one instance covers no other.
//
// It counts only the roots a participant OWNS (ConfigRoots). A root it reads
// (WantsConfig) reaches its verify through FilterDiffs and is applied by the
// root's owner: bgp owns root bgp and reads root bfd, to refuse a peer that
// names an undefined profile, and a commit that edits a peer and a profile
// together decomposes bgp's root and leaves bfd's to the bfd participant. A
// reader that owns operations therefore receives no apply for a read root;
// one that owns none still takes its coarse node (participantsWithoutOperations
// reads FilterDiffs), which is how bgp-rpki re-applies a changed pki section.
//
// No first-party participant can reach it today. The two that decompose
// own one root each (internal/component/iface/register.go,
// internal/component/bgp/plugin/register.go), and neither declares the `*`
// wildcard expandWildcardRoots reads. A silently discarded root is not a thing
// to wait for a caller to reach (ai/rules/principles.md), so the second root
// aborts the transaction here, before anything is applied, and names the
// plugin and the root rather than the config values the operation carries.
//
// The remedy for a plugin that hits it is to decompose every root it declares,
// or none of them: the all-or-nothing contract on participantsWithoutOperations
// stated for one root, stated across them.
func (o *TxCoordinator) checkOperationRootCoverage(ops []ConfigOperation, diffs map[string][]DiffSection) error {
	rootsByOwner := make(map[string]map[rpc.SectionKey]struct{}, len(ops))
	for i := range ops {
		if IsSectionRetire(&ops[i]) {
			continue
		}
		owner := ops[i].Owner
		if owner == "" {
			continue
		}
		if rootsByOwner[owner] == nil {
			rootsByOwner[owner] = make(map[rpc.SectionKey]struct{}, 1)
		}
		rootsByOwner[owner][rpc.SectionKey{Root: ops[i].Root, NetworkInstance: ops[i].NetworkInstance}] = struct{}{}
	}

	for _, p := range o.participants {
		owned := rootsByOwner[p.Name]
		if len(owned) == 0 {
			continue
		}
		// Only the roots the participant owns (ConfigRoots) are its to cover.
		// A root it reads (WantsConfig) is another plugin's: it reaches the
		// reader's verify through FilterDiffs, and the owner applies it.
		for _, root := range p.ConfigRoots {
			for _, section := range p.OwnedDiffs(root, diffs) {
				if _, ok := owned[section.Key()]; ok {
					continue
				}
				if section.NetworkInstance != "" {
					return fmt.Errorf("%w: plugin %s, root %s, network instance %s", ErrParticipantRootUncovered, p.Name, section.Root, section.NetworkInstance)
				}
				return fmt.Errorf("%w: plugin %s, root %s", ErrParticipantRootUncovered, p.Name, section.Root)
			}
		}
	}
	return nil
}

// expectedParticipants returns the set of participants that have diffs to process.
func (o *TxCoordinator) expectedParticipants(diffs map[string][]DiffSection) map[string]struct{} {
	expected := make(map[string]struct{}, len(o.participants))
	for _, p := range o.participants {
		if o.hasRoutingActivateHook(p.Name) {
			continue
		}
		if len(p.FilterDiffs(diffs)) > 0 {
			expected[p.Name] = struct{}{}
		}
	}
	return expected
}

// publishAbort ends the transaction with nothing applied and tells the
// operator which phase refused. Every caller names its own phase, in the words
// abortForShutdown uses for the same steps: an abort raised under the phase
// that passed sends an operator reading `ze show errors` to the wrong place.
//
// The stream event stays EventVerifyAbort for every phase. It is the event
// name a plugin subscribes to for "this transaction ended before apply", which
// is what every caller here means, and the phase is carried by the report.
func (o *TxCoordinator) publishAbort(ctx context.Context, phase, reason string) {
	o.emitVerifyAbort(reason)
	// Surface the abort on the operational report bus so `ze show errors`
	// reflects commit failures alongside BGP events. The bus is a separate
	// concern from the transaction event stream; this call is additive.
	report.RaiseErrorContext(
		ctx,
		reportSourceConfig,
		reportCodeCommitAborted,
		o.txID,
		"config commit aborted during "+phase+": "+reason,
		reasonFix(reason),
		map[string]any{"reason": reason, reportKeyPhase: phase},
	)
}

// abortForShutdown ends the transaction and emits no event. The returned
// error wraps ErrShutdown, so the reload caller can tell a canceled
// transaction from a failed one and report it as such.
func (o *TxCoordinator) abortForShutdown(phase string, err error) *TxResult {
	logger().Info("config transaction canceled by shutdown",
		"tx", o.txID, "phase", phase, "error", err)
	return &TxResult{
		State:       StateAborted,
		Err:         fmt.Errorf("%w during %s: %w", ErrShutdown, phase, err),
		Warnings:    o.snapshotWarnings(),
		PluginSteps: o.snapshotPluginSteps(StateAborted),
	}
}

// rollBack ends a transaction whose apply failed with err, under a rollback
// context of its own bounded by computeRollbackDeadline (RollbackContext): an
// apply timeout or an ordinary caller cancellation still completes the
// rollback and restarts CodeBroken plugins, and a shutdown ends it.
func (o *TxCoordinator) rollBack(ctx context.Context, err error) *TxResult {
	return o.rollBackWithManagementUndo(ctx, err, nil)
}

func (o *TxCoordinator) rollBackWithManagementUndo(ctx context.Context, err error, mgmtUndo func(context.Context) error) *TxResult {
	rollbackCtx, cancel := RollbackContext(ctx, o.computeRollbackDeadline())
	defer cancel()
	if mgmtUndo != nil && !canceledByShutdown(rollbackCtx) {
		if undoErr := mgmtUndo(rollbackCtx); undoErr != nil {
			err = withIncompleteRollback(err, fmt.Errorf("management rollback failed: %w", undoErr))
		}
	}
	return o.rollBackWithin(rollbackCtx, err)
}

func (o *TxCoordinator) rollBackWithHooks(ctx context.Context, err error, mgmtUndo, preTeardownUndo func(context.Context) error) *TxResult {
	res := o.rollBackWithManagementUndo(ctx, err, mgmtUndo)
	res.Err = o.runPreTeardownUndo(ctx, res.Err, preTeardownUndo)
	return res
}

func (o *TxCoordinator) runPreTeardownUndo(ctx context.Context, cause error, undo func(context.Context) error) error {
	if undo == nil {
		return cause
	}
	if canceledByShutdown(ctx) {
		return cause
	}
	rollbackCtx, cancel := RollbackContext(ctx, o.computeRollbackDeadline())
	defer cancel()
	if undoErr := undo(rollbackCtx); undoErr != nil {
		return withIncompleteRollback(cause, fmt.Errorf("pre-teardown rollback failed: %w", undoErr))
	}
	return cause
}

// rollBackWithin emits the rollback, waits for every participant's answer
// until ctx ends, and returns a result whose error carries err and, above its fix,
// what the rollback left running. The operator reads that second part to know
// whether each plugin put its running config back, was restarted, or still
// needs them. ctx MUST be a rollback context (RollbackContext): its deadline
// is the whole bound, and this function adds none.
//
// A shutdown that ended ctx leaves no running system to describe, so the
// result is the shutdown abort and names no rollback outcome.
func (o *TxCoordinator) rollBackWithin(ctx context.Context, err error) *TxResult {
	o.recordRollbackStart(time.Now())
	o.publishRollback(ctx, err.Error())
	o.collectRollbackAcks(ctx)
	if canceledByShutdown(ctx) {
		return o.abortForShutdown("rollback", err)
	}
	outcome, restored := o.rollbackOutcome()
	err = opererr.Join(err, errors.New(outcome))
	if !restored {
		err = &IncompleteRollbackError{Cause: err}
	}
	return &TxResult{
		State:       StateRolledBack,
		Err:         err,
		PluginSteps: o.snapshotPluginSteps(StateRolledBack),
	}
}

// The executor MUST finish original operation undo before restoring sections,
// whose installers may require infrastructure recreated by those inverses.
// Source eligibility is a separate lifecycle obligation: its owner MUST keep
// visibility fenced until old filters have been restored and acknowledged.
//
// ctx is the executor's rollback context, and the section restore runs under
// it as it is: the operation undo and the section restore share ONE rollback
// bound, so the restore gets what the undo left and never a fresh interval.
func (o *TxCoordinator) restoreSectionsAfterOperationUndo(ctx context.Context, cause error) error {
	return o.rollBackWithin(ctx, cause).Err
}

// rollbackOutcome says, in the participants' order, what the rollback did
// for each participant that did not simply put its running config back:
// a plugin that answered CodeBroken, with whether ze restarted it, and a
// plugin that never answered. With none of those, it says every plugin put
// the running config back. Each participant gets one line, and every line
// starts with "Rollback: ", so the operator finds each one by that word.
// MUST be called after collectRollbackAcks.
func (o *TxCoordinator) rollbackOutcome() (string, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()

	var lines []string
	restored := true
	for _, p := range o.participants {
		if o.hasRoutingActivateHook(p.Name) {
			continue
		}
		ack, answered := o.rollbackAcks[p.Name]
		if !answered {
			restored = false
			lines = append(lines, p.Name+" did not answer the rollback in time, so what it runs is unknown; "+
				"its log lines say what it did")
			continue
		}
		if ack.Code != CodeBroken {
			continue
		}
		if restartErr, restarted := o.rollbackRestarts[p.Name]; !restarted || restartErr != nil {
			restored = false
		}
		lines = append(lines, brokenRollbackLine(p.Name, ack.Error, o.rollbackRestarts))
	}
	if len(lines) == 0 {
		return rollbackLinePrefix + "every plugin put its running config back", true
	}
	return rollbackLinePrefix + strings.Join(lines, "\n"+rollbackLinePrefix), restored
}

// rollbackLinePrefix opens every line rollbackOutcome writes.
const rollbackLinePrefix = "Rollback: "

// brokenRollbackLine says what happened to a plugin whose rollback answered
// CodeBroken with reason, from restarts: ze restarted it; ze refused the
// restart before stopping it (ErrRestartRefused), with no liveness verdict; the
// restart failed after stopping it, so it does not run; or ze did not try,
// in which case only the plugin's own log says what it runs.
func brokenRollbackLine(plugin, reason string, restarts map[string]error) string {
	line := plugin + " could not put its running config back"
	if reason != "" {
		line += " (" + reason + ")"
	}
	restartErr, restarted := restarts[plugin]
	if !restarted {
		return line + ", and ze did not restart it; its log lines say what it runs"
	}
	if errors.Is(restartErr, ErrRestartRefused) {
		return line + ", and ze refused to restart it (" + restartErr.Error() + "), " +
			"check its status and log lines before retrying the reload: ze show system subsystem list"
	}
	if restartErr != nil {
		return line + ", and ze could not restart it (" + restartErr.Error() + "), so it is not running"
	}
	return line + ", so ze restarted it with the running config; " +
		"a listener whose address or port is still in use stays down until the plugin starts again"
}

// publishRollback emits the rollback event with the instant the rollback
// context ends, so whoever turns the event into plugin calls bounds them by
// the same deadline the acknowledgement wait uses.
func (o *TxCoordinator) publishRollback(ctx context.Context, reason string) {
	ev := RollbackEvent{TransactionID: o.txID, Reason: reason}
	if deadline, bounded := ctx.Deadline(); bounded {
		ev.DeadlineMS = deadline.UnixMilli()
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		logger().Error("marshal rollback event", "error", err)
		return
	}
	if _, err := o.gateway.EmitConfigEvent(EventRollback, payload); err != nil {
		logger().Error("emit rollback event", "error", err)
	}
	report.RaiseErrorContext(
		ctx,
		reportSourceConfig,
		reportCodeCommitRollback,
		o.txID,
		"config commit rolled back during apply: "+reason,
		reasonFix(reason),
		map[string]any{"reason": reason, reportKeyPhase: "apply"},
	)
}

func (o *TxCoordinator) publishCommitted() {
	ev := CommittedEvent{TransactionID: o.txID}
	payload, err := json.Marshal(ev)
	if err != nil {
		logger().Error("marshal committed event", "error", err)
		return
	}
	if _, err := o.gateway.EmitConfigEvent(EventCommitted, payload); err != nil {
		logger().Error("emit committed event", "error", err)
	}
}

// publishApplied tells observers the transaction committed. It says nothing
// about the config being saved: the coordinator writes no file. The reload
// that ran it publishes the candidate after the whole reload is accepted
// (promoteReloadCandidate, cmd/ze/hub/main_reload.go), and a publication that
// fails there rolls the runtime back and refuses the commit.
func (o *TxCoordinator) publishApplied() {
	ev := AppliedEvent{TransactionID: o.txID}
	payload, err := json.Marshal(ev)
	if err != nil {
		logger().Error("marshal applied event", "error", err)
		return
	}
	if _, err := o.gateway.EmitConfigEvent(EventApplied, payload); err != nil {
		logger().Error("emit applied event", "error", err)
	}
}

// collectRollbackAcks drains rollback acks in reverse dependency-tier order.
// Plugins that depend on others must complete rollback before their
// dependencies, so the orchestrator processes ack buckets from the deepest
// tier (dependents) back to the lowest tier (roots). A plugin reporting
// CodeBroken is restarted before the next tier is drained, so tier k-1
// never starts draining while tier k still has a plugin mid-restart.
//
// Acks that arrive from a tier not yet being drained are buffered in
// `pending` and consumed when that tier's turn comes.
//
// When plugins are unregistered (as in most unit tests), tierFn returns a
// single tier containing all participants; the loop degenerates to a single
// drain equivalent to the pre-tier behavior.
//
// ctx MUST be a rollback context (RollbackContext). Its deadline is the only
// bound on the wait: a second timer here would restart the budget for a
// caller that already spent part of it on the operation undo. A shutdown ends
// the wait at once and restarts nothing.
func (o *TxCoordinator) collectRollbackAcks(ctx context.Context) {
	participantNames := make([]string, 0, len(o.participants))
	nameToIndex := make(map[string]int, len(o.participants))
	for i, p := range o.participants {
		if o.hasRoutingActivateHook(p.Name) {
			continue
		}
		participantNames = append(participantNames, p.Name)
		nameToIndex[p.Name] = i
	}

	tiers, err := tierFn(participantNames)
	if err != nil {
		logger().Warn("tier computation failed, draining rollback acks in single tier",
			"error", err)
		tiers = [][]string{participantNames}
	}

	pending := make(map[string]RollbackAck)

	for i, tier := range slices.Backward(tiers) {
		expected := make(map[string]struct{})
		for _, name := range tier {
			if _, ok := nameToIndex[name]; ok {
				expected[name] = struct{}{}
			}
		}
		if len(expected) == 0 {
			continue
		}

		for name, ack := range pending {
			if _, ok := expected[name]; ok {
				o.handleRollbackAck(ctx, ack)
				delete(pending, name)
				delete(expected, name)
			}
		}

		for len(expected) > 0 {
			select {
			case ack := <-o.rollbackOKCh:
				if _, ok := expected[ack.Plugin]; ok {
					o.handleRollbackAck(ctx, ack)
					delete(expected, ack.Plugin)
				} else {
					pending[ack.Plugin] = ack
				}
			case <-ctx.Done():
				if canceledByShutdown(ctx) {
					logger().Info("rollback ack wait ended by shutdown",
						"tx", o.txID, "tier", i, "remaining", len(expected))
					return
				}
				o.drainArrivedRollbackAcks(ctx)
				logger().Warn("rollback ack timeout",
					"tier", i, "remaining", len(expected))
				return
			}
		}
	}
}

// drainArrivedRollbackAcks handles every rollback ack already delivered when
// the rollback deadline ended the wait, whatever its tier. The rollback RPCs
// end at that same deadline, so the ack of a plugin that never answered
// (CodeBroken, from the bridge) is delivered at the instant the wait ends, and
// a select between the two picks either: without this drain a plugin that
// exceeded the deadline was restarted on one run and left broken on the next.
// MUST NOT be called for a wait a shutdown ended.
func (o *TxCoordinator) drainArrivedRollbackAcks(ctx context.Context) {
	for {
		select {
		case ack := <-o.rollbackOKCh:
			o.handleRollbackAck(ctx, ack)
		default:
			return
		}
	}
}

// handleRollbackAck records a single rollback ack and restarts the plugin
// if the ack reports CodeBroken. Extracted from the tiered drain loop so
// the loop stays readable.
//
// It restarts nothing once a shutdown stood the rollback down: the select in
// collectRollbackAcks can take a buffered ack over the ended context, and a
// plugin whose connection the shutdown is closing answers CodeBroken, so
// without this guard the stopping daemon forks the plugin it is about to
// stop. The ack is still recorded.
func (o *TxCoordinator) handleRollbackAck(ctx context.Context, ack RollbackAck) {
	o.mu.Lock()
	o.rollbackAcks[ack.Plugin] = ack
	o.mu.Unlock()
	o.recordRollbackResult(ack.Plugin, ack.Code == CodeBroken, ack.Error)
	if ack.Code != CodeBroken {
		return
	}
	if o.restartFn == nil {
		return
	}
	if canceledByShutdown(ctx) {
		logger().Info("plugin broken during rollback, not restarted: the daemon is stopping",
			"tx", o.txID, "plugin", ack.Plugin)
		return
	}
	logger().Warn("plugin broken during rollback, restarting", "plugin", ack.Plugin)
	err := o.restartFn(ack.Plugin)
	if err != nil {
		logger().Error("failed to restart broken plugin", "plugin", ack.Plugin, "error", err)
	}
	o.mu.Lock()
	o.rollbackRestarts[ack.Plugin] = err
	o.mu.Unlock()
}

// unsubscribeAcks calls each unsubscribe function recorded by subscribeAcks.
func (o *TxCoordinator) unsubscribeAcks() {
	for _, unsub := range o.unsubs {
		unsub()
	}
	o.unsubs = nil
}

func (o *TxCoordinator) ensureStepLocked(plugin string) *PluginStepResult {
	step, ok := o.pluginSteps[plugin]
	if ok {
		return step
	}
	step = &PluginStepResult{Plugin: plugin}
	o.pluginSteps[plugin] = step
	return step
}

func (o *TxCoordinator) recordVerifyStart(plugin string, at time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureStepLocked(plugin)
	o.verifyStarts[plugin] = at
}

func (o *TxCoordinator) recordVerifyResult(plugin string, failed bool, errMsg string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	step := o.ensureStepLocked(plugin)
	step.VerifyMS = elapsedStepMS(o.verifyStarts[plugin])
	if failed {
		step.Status = "verify-failed"
		step.Error = truncateStepError(errMsg)
	}
}

func (o *TxCoordinator) recordApplyStart(plugin string, at time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureStepLocked(plugin)
	if o.applyStarts[plugin].IsZero() {
		o.applyStarts[plugin] = at
	}
}

func (o *TxCoordinator) recordApplyResult(plugin string, failed bool, errMsg string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	step := o.ensureStepLocked(plugin)
	step.ApplyMS = elapsedStepMS(o.applyStarts[plugin])
	if failed {
		step.Status = "apply-failed"
		step.Error = truncateStepError(errMsg)
	}
}

func (o *TxCoordinator) recordRollbackStart(at time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.rollbackStart = at
}

func (o *TxCoordinator) recordRollbackResult(plugin string, broken bool, errMsg string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	step := o.ensureStepLocked(plugin)
	step.RollbackMS = elapsedStepMS(o.rollbackStart)
	if step.Status != "apply-failed" {
		step.Status = "rolled-back"
	}
	if broken {
		if step.Error == "" {
			step.Error = truncateStepError(errMsg)
		}
	}
}

func (o *TxCoordinator) snapshotPluginSteps(finalState string) []PluginStepResult {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.pluginSteps) == 0 {
		return nil
	}
	defaultStatus := "aborted"
	switch finalState {
	case StateCommitted:
		defaultStatus = "committed"
	case StateRolledBack:
		defaultStatus = "rolled-back"
	case StateAborted:
		defaultStatus = "aborted"
	}
	steps := make([]PluginStepResult, 0, len(o.pluginSteps))
	for _, step := range o.pluginSteps {
		copied := *step
		if copied.Status == "" {
			copied.Status = defaultStatus
		}
		steps = append(steps, copied)
	}
	slices.SortFunc(steps, func(a, b PluginStepResult) int {
		return strings.Compare(a.Plugin, b.Plugin)
	})
	return steps
}

func elapsedStepMS(start time.Time) int64 {
	if start.IsZero() {
		return 0
	}
	d := time.Since(start).Milliseconds()
	if d < 0 {
		return 0
	}
	return d
}

func truncateStepError(msg string) string {
	if len(msg) <= maxStepErrorBytes {
		return msg
	}
	const ellipsis = "..."
	cut := maxStepErrorBytes - len(ellipsis)
	for cut > 0 && !utf8.RuneStart(msg[cut]) {
		cut--
	}
	return msg[:cut] + ellipsis
}
