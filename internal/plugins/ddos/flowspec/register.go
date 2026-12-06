// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- ddos-flowspec plugin registration and lifecycle
// Related: responder.go -- FlowSpec responder and state persistence
// Related: doctor.go -- orphan announcement doctor checks

package flowspec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/core/textbuf"
	flowspecyang "github.com/ze-software/ze/internal/plugins/ddos/flowspec/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
	"github.com/ze-software/ze/pkg/zefs"
)

// bgpPlugin is the registration name of the BGP subsystem, the engine an
// enforcing responder announces its FlowSpec rules through.
const bgpPlugin = "bgp"

// activeResponder publishes the live responder to the in-process show handler
// (show.go). Nil when the plugin is not configured/running.
var activeResponder atomic.Pointer[responder]

// announcementKey is the runtime state key that records the FlowSpec rule the
// plugin has announced and not yet withdrawn (encodeAnnouncementRecord). A
// daemon stop or a kill ends the plugin with the rule still at the peers and no
// connection left to withdraw it through, so the record is what lets the next
// start withdraw it and `ze doctor` report it until then. The name is a
// contract: an operator reads it in `ze data registered`.
var announcementKey = zefs.MustRegister(zefs.KeyEntry{
	Pattern:     "meta/ddos-flowspec/announcement",
	Description: "DDoS FlowSpec rule announced to the BGP peers and not yet withdrawn (JSON)",
})

// localEventBus is the plugin's own dispatch of the detector's events, inside
// its process, whichever way it runs. The daemon delivers each event it
// receives for this plugin over the plugin protocol (ddosFlowspecReceives,
// OnEvent, deliverDDoSEvent), on DirectBridge in the daemon and over the
// connection when forked, and deliverDDoSEvent re-emits it here. The responder
// subscribes here, so OnStarted, OnConfigure, OnConfigApply and the exit keep
// one subscription lifecycle: an event that arrives while no responder is
// subscribed reaches nobody.
//
// A plugin-local bus fed by nothing was the defect this replaced: run forked,
// ddos-flowspec started cleanly and never responded to an attack, because the
// daemon's bus is a Go value only a plugin in the daemon's own process can hold.
//
// Safe for concurrent use.
type localEventBus struct {
	mu   sync.Mutex
	next uint64
	subs map[string]map[uint64]func(any)
}

var _ ze.EventBus = (*localEventBus)(nil)

func newLocalEventBus() *localEventBus {
	return &localEventBus{subs: make(map[string]map[uint64]func(any))}
}

func localBusKey(namespace, eventType string) string {
	var tb textbuf.Buffer
	return tb.Str(namespace).Byte('/').Str(eventType).String()
}

// Emit delivers payload synchronously to local subscribers of (namespace,
// eventType) in subscription order. Returns 0 because a process-local bus has
// no external plugin-process subscribers.
func (b *localEventBus) Emit(namespace, eventType string, payload any) (int, error) {
	key := localBusKey(namespace, eventType)
	b.mu.Lock()
	bucket := b.subs[key]
	if len(bucket) == 0 {
		b.mu.Unlock()
		return 0, nil
	}
	ids := slices.Sorted(maps.Keys(bucket))
	handlers := make([]func(any), 0, len(ids))
	for _, id := range ids {
		handlers = append(handlers, bucket[id])
	}
	b.mu.Unlock()
	for _, h := range handlers {
		h(payload)
	}
	return 0, nil
}

// Subscribe registers handler for (namespace, eventType) and returns an
// idempotent unsubscribe function. A nil handler registers nothing.
func (b *localEventBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	if handler == nil {
		return func() {}
	}
	key := localBusKey(namespace, eventType)
	b.mu.Lock()
	b.next++
	id := b.next
	bucket := b.subs[key]
	if bucket == nil {
		bucket = make(map[uint64]func(any))
		b.subs[key] = bucket
	}
	bucket[id] = handler
	b.mu.Unlock()

	return func() {
		b.mu.Lock()
		if cur := b.subs[key]; cur != nil {
			delete(cur, id)
			if len(cur) == 0 {
				delete(b.subs, key)
			}
		}
		b.mu.Unlock()
	}
}

// newEventDispatch builds the dispatch runEngine subscribes its responder on.
// Production always uses a localEventBus. A test replaces it to count the
// subscriptions, or to drive the responder without the plugin protocol, and
// restores it in its cleanup.
var newEventDispatch = func() ze.EventBus { return newLocalEventBus() }

// ddosFlowspecReceives declares the detector's four events, the only input the
// responder acts on. The daemon activates a declared reception at Stage 5 for
// an in-daemon and a forked run alike, so the responder hears the detector
// however either of them runs. The registration and the Stage 1 declaration
// runEngine sends both carry this list, so the delivery graph and `| implied`
// show the same wiring for both runs.
func ddosFlowspecReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: ddosevent.Namespace + ":" + ddosevent.Detected.EventType()},
		{Message: ddosevent.Namespace + ":" + ddosevent.Characterized.EventType()},
		{Message: ddosevent.Namespace + ":" + ddosevent.Ongoing.EventType()},
		{Message: ddosevent.Namespace + ":" + ddosevent.Cleared.EventType()},
	}
}

// deliverDDoSEvent decodes one event the daemon delivered (an rpc.EventEnvelope,
// SetEnvelope) into its registered ddosevent type and emits it on dispatch, where
// the subscribed responder handles it before this returns. An event this plugin
// did not declare, or a payload that does not decode, is refused with an error
// the SDK answers the daemon with, never dropped in silence.
func deliverDDoSEvent(dispatch ze.EventBus, text string) error {
	envelope, err := rpc.ParseEventEnvelope(text)
	if err != nil {
		return fmt.Errorf("ddos-flowspec: decode the delivered event envelope: %w", err)
	}
	if envelope.Namespace != ddosevent.Namespace {
		return fmt.Errorf("ddos-flowspec: delivered event %s/%s was not declared in its receives",
			envelope.Namespace, envelope.Event)
	}
	switch envelope.Event {
	case ddosevent.Detected.EventType():
		return emitDelivered(dispatch, ddosevent.Detected, envelope.Payload)
	case ddosevent.Characterized.EventType():
		return emitDelivered(dispatch, ddosevent.Characterized, envelope.Payload)
	case ddosevent.Ongoing.EventType():
		return emitDelivered(dispatch, ddosevent.Ongoing, envelope.Payload)
	case ddosevent.Cleared.EventType():
		return emitDelivered(dispatch, ddosevent.Cleared, envelope.Payload)
	}
	return fmt.Errorf("ddos-flowspec: delivered event %s/%s was not declared in its receives",
		envelope.Namespace, envelope.Event)
}

// emitDelivered decodes payload as the event's registered type and emits it on
// dispatch.
func emitDelivered[T any](dispatch ze.EventBus, event *events.Event[*T], payload json.RawMessage) error {
	var value T
	if err := json.Unmarshal(payload, &value); err != nil {
		return fmt.Errorf("ddos-flowspec: decode delivered %s/%s: %w", event.Namespace(), event.EventType(), err)
	}
	_, err := event.Emit(dispatch, &value)
	return err
}

func ddosFlowspecSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: bgpevents.Namespace + ":" + bgpevents.SendUpdate},
	}
}

func init() {
	// The plugin reads and writes its record through the SDK state calls, which
	// the daemon answers only for a key the owning plugin was granted here.
	statestore.RegisterPluginKeys(Name, announcementKey)
	for _, check := range []diagnostic.DoctorCheck{orphanRecordCheck, stoppedRecordCheck} {
		if err := diagnostic.RegisterDoctorCheck(check); err != nil {
			panic("BUG: ddos-flowspec: doctor check registration failed: " + err.Error())
		}
	}

	reg := registry.Registration{
		Name:        Name,
		Description: "DDoS FlowSpec/RTBH responder: upstream mitigation with leak-probe clear",
		Features:    "yang",
		YANG:        flowspecyang.ZeDdosFlowspecConf,
		ConfigRoots: []string{configRoot},
		// `response-level enforce` announces FlowSpec rules through the BGP
		// engine (sdkDispatcher), so a build without the BGP subsystem refuses
		// it. `alert` announces nothing (responder.onCharacterized), so it
		// needs no BGP and is accepted in every build.
		OptionalDependencies: []string{bgpPlugin},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{"ddos", "flowspec", "response-level"},
			Value:     responseEnforce,
			Providers: []string{bgpPlugin},
		}},
		Sends:     ddosFlowspecSends(),
		Receives:  ddosFlowspecReceives(),
		RunEngine: runEngine,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = reg.YANG.SourceText
		cfg.ConfigLogger = func(level string) {
			setLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: ddos-flowspec: registration failed: " + err.Error())
	}
}

// errApplyWithoutVerify rejects a config-apply that arrives without the
// config-verify that stages its candidate. Returning nil accepted the
// transaction while silently keeping the PREVIOUS responder, so the daemon
// would print "sighup reload complete" over config it never installed.
var errApplyWithoutVerify = errors.New("ddos-flowspec config apply: no verified config staged (config-apply arrived without config-verify); refusing to report success over the previous config")

// pendingConfig is what OnConfigVerify stages for OnConfigApply: the parsed
// config, and whether the delivered section carried a `ddos flowspec` body at
// all.
//
// The two are one type because the apply cannot recover the second from the
// first. A removal delivers an empty body, which parses to the same values as a
// block naming no leaf, so the answer has to travel; and a path that cleared one
// while leaving the other would arm the next apply with a mismatched pair.
//
// NOT safe for concurrent use, and it does not need to be: the plugin SDK drives
// verify, apply and rollback for one transaction on one goroutine.
type pendingConfig struct {
	cfg        *Config
	configured bool
}

// stage records the candidate a config-verify accepted.
func (p *pendingConfig) stage(cfg *Config, configured bool) {
	p.cfg = cfg
	p.configured = configured
}

// take returns the staged candidate and unstages it, so a second apply behind
// one verify gets a nil config and the caller's fail-closed branch.
func (p *pendingConfig) take() (cfg *Config, configured bool) {
	cfg, configured = p.cfg, p.configured
	p.clear()
	return cfg, configured
}

// clear unstages the candidate without applying it. The rollback path calls it:
// a transaction that verified here and then failed elsewhere never reaches this
// plugin's apply, and a candidate left staged is applied by the NEXT transaction
// that reaches an apply without a verify. That is the state the apply's nil
// check exists to refuse, and a stale candidate defeats it -- the pair a
// rolled-back removal leaves behind is (DefaultConfig, false), so the next apply
// would withdraw a live announcement nobody asked it to withdraw.
func (p *pendingConfig) clear() {
	p.cfg = nil
	p.configured = false
}

// rollback is the plugin's config-rollback handler, and unstaging the candidate
// is the whole of its job.
func (p *pendingConfig) rollback(_ string) error {
	p.clear()
	return nil
}

// replaceResponder builds the responder for cfg, decides what becomes of an
// announcement the responder it replaces made, and publishes it to the cap
// worker and to the show handler.
//
// configured says the delivered config still carries a `ddos flowspec` section.
//
// The default is to CARRY the announcement, and carrying is what stops an
// ordinary commit orphaning it (adoptAnnouncement states what crosses and why).
// Two commits say the opposite, that the box must stop announcing, and each
// withdraws instead. Both go through the OUTGOING responder, because the
// incoming one has announced nothing and its own removal paths return on
// !active:
//
//   - The section is gone. The plugin is STOPPED as soon as this reload
//     transaction commits (Server.collectProcessesForRemovedConfigPaths,
//     internal/component/plugin/server/startup_autoload.go), while the FlowSpec
//     NLRI sits in the BGP engine's RIB and in every peer's. A carried
//     announcement would have no responder left to withdraw it and no cap worker
//     left to time it out, so the peer would discard the victim's traffic for the
//     life of the daemon. The withdrawal is on `configured` and not on the parsed
//     response-level, which a removed section leaves at the DefaultConfig value
//     of alert: reading the removal off that default would make the guard vanish
//     the day the default changes, with no line deleted and no test red
//     (docs/contributing/ze-go-style.md -- a zero value is never an answer).
//     Deleting the PARENT `ddos` block reaches here the same way: its one
//     removed key "ddos" matches as an ancestor of "ddos/flowspec" in
//     rootHasChanges (plugin/server/reload.go) since 2026-10-10.
//   - response-level left enforce. `alert` is "detect and report, do not act"
//     (onCharacterized logs "would announce" and returns), and lifting an
//     upstream discard is what an operator commits it for. Neither
//     enforceMaxDuration nor probeTick reads response-level, so a carried
//     announcement would outlive the instruction by up to
//     max-mitigation-duration, 3600 seconds by default, with show ddos flowspec
//     naming a rule the operator has just asked to end.
//
// prev MAY be nil, which is the first configure.
//
// Whatever became of the announcement, prev is RETIRED here, inside the same
// critical section: it is unreachable from this point (not in activeResponder,
// unsubscribed), so anything still holding a pointer to it must not be able to
// announce through it. An event dispatched before the unsubscribe is exactly
// such a holder (responder.retire, responder.go).
func replaceResponder(cfg *Config, dispatcher routeDispatcher, prev *responder, configured bool) *responder {
	r := newResponder(cfg, dispatcher)

	if prev != nil {
		// One critical section covers the whole handover: what becomes of the
		// outgoing responder's rule, the carry into the new one, and the publish.
		// A cap tick or a probe tick that raced the swap then finds prev either
		// before the handover or after it, never halfway through.
		prev.mu.Lock()
		defer prev.mu.Unlock()

		switch {
		case !configured:
			prev.withdrawForConfig(withdrawSectionRemoved)
		case cfg.ResponseLevel != responseEnforce:
			prev.withdrawForConfig(withdrawNotEnforcing)
		}
		prev.retire()
	}

	r.adoptAnnouncement(prev)
	activeResponder.Store(r)
	return r
}

// exitWithdrawBudget bounds the withdrawal stopResponder sends, and the record
// removal that follows it. It sits below pluginRemovalGrace, the 500 ms the
// engine waits for this plugin's `bye` answer before it stops the process
// anyway (internal/component/plugin/server/startup_removal.go), so a slow
// engine costs the withdrawal, which leaves the record for the next start and
// for `ze doctor`, and never the removal itself.
const exitWithdrawBudget = 400 * time.Millisecond

// closedTransportMessage is the line stopResponder logs when its withdrawal
// meets a closed connection to the engine and the live rule is recorded. It
// holds whether or not the daemon is stopping, because the plugin cannot tell
// which.
const closedTransportMessage = "ddos-flowspec: the FlowSpec rule was not withdrawn on the way out, because the plugin's connection to the engine is closed; the rule stays recorded. If the daemon is stopping, the BGP sessions end with it. Otherwise the next start of the plugin withdraws the rule, and the command under fix starts it"

// unrecordedExitMessage is the line stopResponder logs when it cannot withdraw
// a live rule whose record write failed when it was announced (announce). The
// plugin does not know whether the store holds a record of the rule: a write
// can time out after the store wrote it, and the read before the announcement
// can answer unreadable for a record that names this rule. So the line says a
// start may not withdraw it and ze doctor may not report it, which holds either
// way, and the withdrawal by hand is the fix, on every end. It opens with the
// phrase test/reload/ddos-flowspec-parent-removed-withdraws.ci rejects.
const unrecordedExitMessage = "ddos-flowspec: the FlowSpec rule could not be withdrawn on the way out, and the plugin could not confirm a record of it, because its record write failed when it was announced; a start of the plugin may not withdraw it and ze doctor may not report it, so it may stay at the BGP peers. If the daemon is stopping, the BGP sessions end with it. Otherwise withdraw the rule by hand with the command in fix"

// removedExitMessage is the line stopResponder logs when the `bye` of a removal
// cannot withdraw a recorded rule. The section is gone, so no plugin starts to
// withdraw it, and the post-config check (orphanRecordCheck) reports the
// record. It opens with the phrase the removal .ci rejects, as above.
const removedExitMessage = "ddos-flowspec: the FlowSpec rule could not be withdrawn on the way out, when the plugin was removed, so it may still be at the BGP peers; it stays recorded, and no running plugin withdraws it while ddos flowspec is not configured. ze doctor reports the recorded rule, and the command in fix withdraws it by hand"

// exitKind is how the plugin's run ended, which decides what stopResponder
// tells the operator about a rule it could not withdraw. The zero value is no
// end: stopResponder refuses it as a defect at its entry, before any return,
// so an unset kind panics on every path and not only when a withdrawal fails.
type exitKind uint8

const (
	exitUnspecified exitKind = iota
	// exitRemoved is the engine's `bye`: the plugin is removed from a running
	// daemon, and no start follows while its section stays removed.
	exitRemoved
	// exitStopped is a Run that returned nil: the engine ended the plugin (a
	// daemon stop, a restart) or its signal context ended.
	exitStopped
	// exitFailed is a Run that returned an error, or a panic that unwound
	// runEngine before Run returned: the plugin stopped on its own.
	exitFailed
)

// stopResponder takes r out of service on the plugin's way out and withdraws
// the FlowSpec rule it still announces. A nil r is the engine that never
// configured, and an r with nothing live sends nothing.
//
// It is named for the whole act rather than for the flag it ends with, because
// it does two things: (*responder).retire only sets that flag
// (docs/contributing/ze-go-style.md -- do not overload a name).
//
// The rule has to go out with the plugin because nothing else knows it is
// there: the FlowSpec NLRI lives in the BGP engine's RIB and in every peer's,
// and the engine keeps no record of what a plugin announced through
// update-route (withdrawPluginRoutes covers route-install only).
//
// It has two callers, and the second finds nothing live when the first ran:
//
//   - the `bye` handler, the one moment the engine waits for this plugin with
//     the connection open (notifyPluginRemoval sends `bye` and waits for the
//     answer before Process.Stop refuses the plugin's calls);
//   - the deferred call in runEngine, for every other end. It reaches the
//     engine only when the plugin runs as its own process and its connection
//     is still open: Run returning on a signal from outside, or a panic
//     unwinding the engine function. In process (the default
//     placement) it never does, on any end: sdk.Plugin.Run closes the bridge
//     on its way out (its deferred bridge.CloseCallbacks runs
//     bridge.StopDispatch), so by the time this deferred call runs,
//     DirectBridge.DispatchRPC refuses every call with rpc.ErrBridgeClosed
//     (bridge.go beginDispatch). The rule then stays recorded, when its record
//     write succeeded, and the next start of the plugin withdraws it from
//     OnStarted (withdrawRecordedAnnouncement).
//
// The withdrawal runs under a context of its own, bounded by
// exitWithdrawBudget and NOT derived from the signal context: on the way out
// that context is already canceled, and a withdrawal sent under it would be
// refused before it left.
//
// At a daemon stop the engine sends no `bye`, and the withdrawal cannot leave.
// In process, Process.Stop runs bridge.StopDispatch first, then
// bridge.CloseCallbacks, then closeConns (process.go Stop). A forked plugin's
// Run ends on closeConns, so its withdrawal meets a closed connection. The one
// exception is a forked plugin that receives SIGINT or SIGTERM from outside
// before the daemon's stop reaches it (a signal to its process group, for
// example): its Run returns while the engine still answers, and the
// withdrawal leaves (TestRunEndingWithoutByeWithdrawsTheLiveAnnouncement).
//
// A withdrawal that did not leave is one log line, chosen in this order:
//
//   - The live rule is not known to be recorded (its record write failed in
//     announce): a start may not withdraw it and no doctor check may report
//     it, on any end, so the line is a WARN whose fix is the withdrawal by hand
//     (unrecordedExitMessage).
//   - The end is the `bye` of a removal: the section is gone, so no start
//     follows, and the fix is the withdrawal by hand (removedExitMessage).
//   - The connection is closed. The line cannot know whether the daemon is
//     stopping, so it says what holds in both cases, and the end sets its
//     level. After exitStopped it is INFO: at a daemon stop the BGP sessions end
//     with the daemon, the peers drop the rule with the session (or hold it as
//     stale under graceful restart), and a restart withdraws the rule when it
//     starts. After exitFailed the plugin stopped on its own while the daemon
//     may keep running with the rule at the peers, and nothing withdraws it
//     until the plugin starts again: the plugin declares no failure policy, so
//     the engine does not restart it (failure_policy.go applyFailurePolicy,
//     FailureUnspecified), and the line is a WARN that the operator sees.
//   - Any other error is a WARN that names it.
//
// exitFailed does not always mean the daemon keeps running. A forked plugin's
// Run also fails when the engine closes the connection while the plugin is
// writing a callback answer: the SDK's event loop returns that send error
// (pkg/plugin/sdk/sdk_dispatch.go eventLoop), so a daemon stop that lands
// mid-answer logs the WARN. Run's error is not read as a clean end through
// transportClosed, because the error a write to a closed connection gives is
// not one sentinel: io.ErrClosedPipe on a pipe, EPIPE or ECONNRESET on a
// socket, a TLS error over TLS. The WARN's text holds in both cases.
func stopResponder(r *responder, end exitKind) {
	// Both callers always pass a kind, a failed start's nil responder included,
	// so an unset kind is a Ze defect whatever r holds.
	if end == exitUnspecified {
		panic("BUG: ddos-flowspec: stopResponder called with no exit kind")
	}
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	defer r.retire()

	if !r.active {
		return
	}
	// withdrawThrough ends the announcement, which clears recorded, so it is
	// read first.
	recorded := r.recorded
	ctx, cancel := context.WithTimeout(context.Background(), exitWithdrawBudget)
	defer cancel()

	err := r.withdrawThrough(r.dispatcher.WithContext(ctx))
	if err == nil {
		return
	}
	if !recorded {
		logger().Warn(unrecordedExitMessage,
			"target", r.target.DstPrefix, "error", err, "fix", withdrawalCommand(r.match),
			"code", codeDoctorDDoSFlowspecOrphanAnnouncement)
		return
	}
	switch end {
	case exitRemoved:
		logger().Warn(removedExitMessage,
			"target", r.target.DstPrefix, "error", err, "fix", withdrawalCommand(r.match),
			"code", codeDoctorDDoSFlowspecOrphanAnnouncement)
		return
	case exitFailed:
		if transportClosed(err) {
			logger().Warn(closedTransportMessage,
				"target", r.target.DstPrefix, "fix", process.RestartCommand(Name),
				"code", codeDoctorDDoSFlowspecOrphanAnnouncement)
			return
		}
	case exitStopped:
		if transportClosed(err) {
			// Logged below WARN on purpose, which ai/rules/go-standards.md does
			// not allow as written ("An error that is caught and not returned
			// MUST be logged at WARN or above"). That rule's reason is that the
			// log line is the only record of the failure, and here it is not: the
			// rule stays recorded in the store, the next start reads that record
			// and withdraws the rule, and at a daemon stop the BGP sessions end
			// with the daemon. Nothing is owed to the operator, and a line that
			// reports nothing wrong is INFO (ai/rules/user-facing-errors.md).
			logger().Info(closedTransportMessage,
				"target", r.target.DstPrefix, "fix", process.RestartCommand(Name))
			return
		}
	case exitUnspecified:
		panic("BUG: ddos-flowspec: stopResponder reached its exit-kind switch with no exit kind, past the entry check that refuses one")
	}
	// The plugin is on its way out, so its own runtime check no longer answers.
	// While ddos flowspec stays configured, the daemon's doctor reports the
	// stopped plugin (doctor-plugin-stopped, process.RecordStopped) and the
	// recorded rule (stoppedRecordCheck), or, after a restart, the restarted
	// plugin withdraws the rule at start; once the section is removed,
	// orphanRecordCheck reports the record with the withdrawal by hand.
	logger().Warn("ddos-flowspec: the FlowSpec rule could not be withdrawn on the way out; it stays recorded and may still be at the BGP peers. The next start of the plugin withdraws it. While ddos flowspec is configured and the plugin is not running, ze doctor reports the plugin as stopped and the command under fix starts it; once the section is removed, ze doctor reports the recorded rule and prints the withdrawal to send by hand",
		"target", r.target.DstPrefix, "error", err, "fix", process.RestartCommand(Name),
		"code", codeDoctorDDoSFlowspecOrphanAnnouncement)
}

// transportClosed reports whether err says the connection to the engine is
// gone, on either transport: the RPC connection or the in-process bridge
// (rpc.ErrBridgeClosed). On the RPC connection a call answers
// rpc.ErrMuxConnClosed when this side closed it, and the reader's terminal
// error when the engine closed its end first (rpc.MuxConn closedErr wraps it
// as "mux conn read error: %w"): io.EOF for an orderly close, which is what a
// forked plugin meets at a daemon stop, io.ErrClosedPipe or net.ErrClosed when
// the stream itself was closed. A call whose request meets the closed end
// first answers io.ErrClosedPipe from the write path: "send request: set write
// deadline: %w" on a net.Pipe, whose SetWriteDeadline fails once the remote
// end is closed, and "send request: write frame: %w" on an io.Pipe. A socket
// whose peer closed fails the write with EPIPE or ECONNRESET, which this does
// not read as closed (see stopResponder). A timeout is not a closed
// connection, so context.DeadlineExceeded answers false.
func transportClosed(err error) bool {
	if errors.Is(err, rpc.ErrMuxConnClosed) {
		return true
	}
	if errors.Is(err, rpc.ErrBridgeClosed) {
		return true
	}
	if errors.Is(err, io.EOF) {
		return true
	}
	if errors.Is(err, io.ErrClosedPipe) {
		return true
	}
	return errors.Is(err, net.ErrClosed)
}

// maxDurationCheckInterval is how often the plugin re-checks whether a live
// announce has outlived max-mitigation-duration. One second is finer than any
// cap the YANG admits (the minimum meaningful value is 1) and costs one wakeup
// per second holding no lock unless an announce is live.
const maxDurationCheckInterval = time.Second

// startMaxDurationWorker starts the plugin's one cap worker and returns a
// channel closed when it has exited. The worker stops when ctx is canceled;
// the caller MUST cancel ctx and then wait on the channel, so a tick in flight
// (enforceMaxDuration, a dispatcher round trip) finishes before the caller
// goes on.
//
// One long-lived worker for the whole plugin, not one per announce: it reads
// whichever responder is live through activeResponder, so a config apply that
// replaces the responder needs no restart here, and there is no goroutine per
// event (ai/rules/goroutine-lifecycle.md). enforceMaxDuration is a no-op unless
// an announce is live and the operator set a cap, so it ticks cheaply through
// the common idle case.
func startMaxDurationWorker(ctx context.Context, every time.Duration) (exited <-chan struct{}) {
	done := make(chan struct{})
	go runMaxDurationWorker(ctx, every, done)
	return done
}

// runMaxDurationWorker is the cap worker's loop. It closes done when it returns.
func runMaxDurationWorker(ctx context.Context, every time.Duration, done chan<- struct{}) {
	defer close(done)
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	// Bounded by ctx: the loop ends when the plugin's signal context ends.
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if r := activeResponder.Load(); r != nil {
				r.enforceMaxDuration()
			}
		}
	}
}

// stateCallTimeout bounds one runtime state call, as the SDK's StateKeys
// adapter bounds each of its calls.
const stateCallTimeout = 5 * time.Second

// sdkDispatcher is the production routeDispatcher. It sends rendered
// update-text commands to the BGP engine through the plugin SDK's UpdateRoute,
// and keeps the announcement record through the SDK state calls, which reach
// the daemon's store on both transports.
type sdkDispatcher struct {
	p   *sdk.Plugin
	ctx context.Context
}

func (d sdkDispatcher) Dispatch(command string) error {
	_, _, err := d.p.UpdateRoute(d.ctx, flowspecSelector, command)
	return err
}

// WithContext returns the same dispatcher under ctx.
func (d sdkDispatcher) WithContext(ctx context.Context) routeDispatcher {
	return sdkDispatcher{p: d.p, ctx: ctx}
}

// Record writes m as the live announcement. Only an acknowledged write returns nil.
func (d sdkDispatcher) Record(m flowspecMatch) error {
	data, err := encodeAnnouncementRecord(m)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(d.ctx, stateCallTimeout)
	defer cancel()
	return d.p.StatePut(ctx, announcementKey.Pattern, data)
}

// Forget removes the announcement record.
func (d sdkDispatcher) Forget() error {
	ctx, cancel := context.WithTimeout(d.ctx, stateCallTimeout)
	defer cancel()
	return d.p.StateRemove(ctx, announcementKey.Pattern)
}

// Recorded reads the announcement record. found is false when none is stored.
func (d sdkDispatcher) Recorded() (data []byte, found bool, err error) {
	ctx, cancel := context.WithTimeout(d.ctx, stateCallTimeout)
	defer cancel()
	return d.p.StateGet(ctx, announcementKey.Pattern)
}

func runEngine(conn net.Conn) int {
	log := logger()
	log.Debug("ddos-flowspec plugin starting")

	p := sdk.NewWithConn(Name, conn)
	defer func() { _ = p.Close() }()

	ctx, cancel := sdk.SignalContext()
	dispatcher := sdkDispatcher{p: p, ctx: ctx}

	var resp *responder
	// end stays exitFailed until Run returns nil, so a Run that failed and a
	// panic that unwinds runEngine before Run returned both read as the plugin
	// stopping on its own (stopResponder, the level of its closed-transport line).
	end := exitFailed

	// Registered BEFORE the cap worker's own defer, so LIFO runs it AFTER the
	// worker has been canceled and waited for, and before p.Close: the
	// withdrawal is then the last thing this plugin sends the engine.
	// stopResponder says why the rule cannot be left behind, why a `bye` that
	// already withdrew leaves this call nothing to do, and why in process this
	// call never reaches the engine.
	defer func() {
		if resp != nil {
			activeResponder.CompareAndSwap(resp, nil)
			stopResponder(resp, end)
		}
	}()

	// The cap worker starts in OnStarted (after Stage 1 succeeds) and stops when
	// the signal context is canceled, which is the plugin's own shutdown. The
	// wait after the cancel lets a tick in flight finish before stopResponder
	// runs (startMaxDurationWorker).
	var workerExited <-chan struct{}
	defer func() {
		cancel()
		if workerExited != nil {
			<-workerExited
		}
	}()

	// parseSections validates only a section the config holds. An absent one (a
	// removed `ddos flowspec` block, or a `ddos` block without it) parses to
	// DefaultConfig, whose Action is empty by design, and Validate refuses an
	// empty action: validating it refused every reload that removed the section,
	// so the section-removed withdrawal in replaceResponder never ran. The default
	// is alert, and both announce paths (onDetected, onCharacterized) return
	// unless response-level is enforce, so an unvalidated default announces
	// nothing.
	parseSections := func(sections []sdk.ConfigSection) (*Config, bool, error) {
		for _, s := range sections {
			if s.Root != configRoot {
				continue
			}
			cfg, configured, err := ParseConfig(s.Data)
			if err != nil {
				return nil, false, fmt.Errorf("ddos-flowspec config: %w", err)
			}
			if !configured {
				return cfg, false, nil
			}
			if err := cfg.Validate(); err != nil {
				return nil, false, fmt.Errorf("ddos-flowspec config: %w", err)
			}
			return cfg, configured, nil
		}
		return DefaultConfig(), false, nil
	}

	var (
		pending pendingConfig
		// bus is the dispatch the delivered detector events are re-emitted on
		// (deliverDDoSEvent), for OnStarted to subscribe the responder on. It is
		// set once, here, and never replaced. started says OnStarted has run, so
		// a configure delivered after it (a runtime redelivery) subscribes its
		// responder itself. started and the unsubscribe functions are touched
		// only on the goroutine the SDK runs callbacks on.
		bus                = newEventDispatch()
		started            bool
		unsubDetect        func()
		unsubCharacterized func()
		unsubCleared       func()
		unsubOngoing       func()
	)

	subscribe := func(bus ze.EventBus, r *responder) {
		unsubDetect = ddosevent.Detected.Subscribe(bus, r.onDetected)
		unsubCharacterized = ddosevent.Characterized.Subscribe(bus, r.onCharacterized)
		unsubCleared = ddosevent.Cleared.Subscribe(bus, r.onCleared)
		// The leak probe's only driver. Without it probe.Tick never runs outside
		// tests, and onCleared ignores the detector's clear while mitigating, so
		// nothing withdraws an announce at all.
		unsubOngoing = ddosevent.Ongoing.Subscribe(bus, r.onOngoing)
	}

	unsubscribe := func() {
		if unsubDetect != nil {
			unsubDetect()
		}
		if unsubCharacterized != nil {
			unsubCharacterized()
		}
		if unsubCleared != nil {
			unsubCleared()
		}
		if unsubOngoing != nil {
			unsubOngoing()
		}
	}

	// The startup configure (stage 2) builds the responder and does NOT subscribe
	// it: OnStarted does, after the start-time withdrawal. A configure the engine
	// redelivers after the start subscribes its responder here, as an apply does.
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, configured, err := parseSections(sections)
		if err != nil {
			return err
		}
		if started {
			unsubscribe()
		}
		resp = replaceResponder(cfg, dispatcher, resp, configured)
		if started {
			subscribe(bus, resp)
		}
		log.Info("ddos-flowspec: configured", "response-level", cfg.ResponseLevel, "action", cfg.Action)
		return nil
	})

	// The first engine call this plugin makes is here: the state calls are
	// refused until the startup handshake ends. A rule a previous run left
	// announced is withdrawn first, and nothing is adopted: protection after a
	// restart comes from fresh detection, as it does for ddos local.
	//
	// Only then is the responder subscribed to the detector, so no detection is
	// acted on before the start-time withdrawal. Subscribed at configure, a
	// detection inside the handshake reached announce while the state calls were
	// still refused: the record read as unreadable and the announcement went
	// ahead, and either the update was refused and the mitigation lost, or it
	// went out with its record write refused, and the withdrawal here then took
	// the previous run's rule away, which is the live one when both name the same
	// rule, while show ddos flowspec still reported it.
	//
	// The cost: a detection the detector emits during the handshake reaches no
	// responder and is not seen. The daemon activates this plugin's declared
	// receptions only at Stage 5 (ddosFlowspecReceives), and an event that
	// reaches the dispatch before this subscribes reaches nobody. The detector emits one AttackDetected per attack
	// (ddos/detect emitDetected, once per attack generation) and at most one
	// AttackCharacterized after it, and AttackOngoing carries no severity and
	// only feeds the leak probe (onOngoing). So an attack detected during the
	// handshake loses its blackhole-fallback announcement, is announced only when
	// its characterized event arrives after this point, and when that event fell
	// in the handshake too, this plugin does not mitigate the attack until it
	// clears and triggers again.
	//
	// The config transaction callbacks (verify, apply) arrive only on the SDK's
	// event loop, which starts after this returns, so no apply subscribes earlier.
	p.OnStarted(func(startCtx context.Context) error {
		if resp == nil {
			return errors.New("ddos-flowspec: started without a configured responder; the SDK delivers configure (stage 2) before the start, so this is a defect in the plugin or the SDK")
		}
		withdrawRecordedAnnouncement(dispatcher.WithContext(startCtx))
		subscribe(bus, resp)
		if workerExited == nil {
			workerExited = startMaxDurationWorker(ctx, maxDurationCheckInterval)
		}
		started = true
		return nil
	})

	// The engine sends `bye` when it removes this plugin from a running daemon
	// (notifyPluginRemoval, reason "removed", once the plugin's section is gone),
	// and waits for the answer with the connection open. The only other sender,
	// SubsystemHandler.Stop, stops a subsystem process, which this plugin is
	// not, so the reason is not read: a `bye` here is a removal, and no start
	// follows it. The answer is always success: a withdrawal that did not reach
	// the engine leaves the record, which `ze doctor` reports with the
	// withdrawal by hand while the section stays removed, while an error answer
	// would only keep a plugin the engine is removing alive.
	p.OnBye(func(_ string) error {
		stopResponder(resp, exitRemoved)
		return nil
	})

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, configured, err := parseSections(sections)
		if err != nil {
			return err
		}
		pending.stage(cfg, configured)
		return nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		cfg, configured := pending.take()
		if cfg == nil {
			// Fail closed. The reload transaction drives verify and apply over the
			// SAME participant set -- runTxCoordinator builds both from `affected`
			// (plugin/server/reload_tx.go) -- so reaching apply without the config
			// OnConfigVerify stages here is a protocol violation, not a normal
			// state. Returning nil accepted the transaction while silently keeping
			// the PREVIOUS responder, with nothing logged at any level to say so.
			return errApplyWithoutVerify
		}
		unsubscribe()
		resp = replaceResponder(cfg, dispatcher, resp, configured)
		subscribe(bus, resp)
		// Mirrors the "configured" line OnConfigure emits, so a reload that reached
		// the responder and one that never did do not look identical in the log
		// (ai/rules/cli.md -- one stable phrase per outcome). `announced` is read
		// through status(), which takes no lock, because the responder's mu is held
		// across a dispatcher round trip to the BGP engine.
		announced, _, _ := resp.status()
		log.Info("ddos-flowspec: reconfigured", "response-level", cfg.ResponseLevel,
			"action", cfg.Action, "announced", announced)
		return nil
	})

	// A rollback is the end of the transaction, so the candidate this plugin
	// verified is unstaged rather than left for an apply that will never ask for
	// it (pendingConfig.clear).
	p.OnConfigRollback(pending.rollback)

	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		live, isLive := liveMatch()
		return answerOrphanRuntimeCheck(name, dispatcher, live, isLive)
	})

	// The detector's events arrive over the plugin protocol on both transports,
	// enveloped so the four events can be told apart (deliverDDoSEvent).
	p.SetEnvelope(true)
	p.OnEvent(func(text string) error {
		return deliverDDoSEvent(bus, text)
	})

	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRoot},
		Sends:        ddosFlowspecSends(),
		Receives:     ddosFlowspecReceives(),
		VerifyBudget: 2,
		ApplyBudget:  10,
		DoctorChecks: []rpc.DoctorCheckDecl{orphanRuntimeCheckDecl},
	}); err != nil {
		log.Error("ddos-flowspec plugin failed", "error", err)
		unsubscribe()
		return 1
	}
	end = exitStopped

	unsubscribe()
	log.Info("ddos-flowspec plugin stopped")
	return 0
}
