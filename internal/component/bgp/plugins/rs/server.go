// Design: docs/architecture/core-design.md — route server plugin
// RFC: standards/rfc/short/rfc7313.md — BoRR/EoRR arrive on the "refresh" subscription as markers, not refresh requests
// RFC: standards/rfc/short/rfc5492.md — capability advertisement in OPEN optional parameter type 2 (supersedes RFC 3392)
// Detail: worker.go — per-source-peer worker pool with backpressure
// Detail: peer.go — PeerState tracking (families, up/down)
// Detail: server_text.go — text event parsing (Event, FamilyOperation, OpenInfo types)
// Detail: server_withdrawal.go — withdrawal map management and NLRI walking
// Detail: server_forward.go — forward target selection and batch accumulation
// Detail: server_handlers.go — peer event handlers (state, open, refresh, command)

package rs

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/bgp/textparse"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/busparticipant"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/syncutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// Env var registrations (also in internal/component/config/environment.go for centralized docs).
var (
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bgp.route-server.worker-queue-size", Type: "int", Default: "4096", Description: "Per-source-peer route server worker channel capacity (overrides YANG config)"})
)

// configRootBGP is the config root that carries bgp { route-server { ... } }.
// The plugin declares it in Registration.WantsConfig, which is what makes the
// engine deliver it to OnConfigure at Stage 2 and to the verify/apply pair on
// every reload that changes it.
const configRootBGP = "bgp"

// statusDone is the command response status for successful operations.
const statusDone = "done"

// statusError is the command response status for failed operations.
const statusError = "error"

// updateRouteTimeout is the context deadline for the legacy text-RPC
// updateRoute path. 60s (was 10s) as defense-in-depth against transient
// congestion when many concurrent workers send update-route RPCs over
// sockets. Only the text-RPC path uses this.
const updateRouteTimeout = 60 * time.Second

// forwardCachedTimeout is the context deadline for the fast-path
// ForwardCached / ReleaseCached calls (rs-fastpath-3). These go through
// DirectBridge (no socket, no tokenisation, no concurrent-text-RPC
// contention) and return synchronously per source. 10s is still plenty:
// a normal call completes in milliseconds; the timeout exists only to
// surface a deadlock, not to absorb queue pressure.
const forwardCachedTimeout = 10 * time.Second

// replayConvergenceMax is the maximum number of delta replay iterations.
// Each iteration catches routes that adj-rib-in processed since the previous
// iteration. Convergence is typically reached in 1-2 iterations.
const replayConvergenceMax = 10

// replayConvergenceDelay is the pause between delta replay iterations.
// Gives adj-rib-in's event handler time to process pending deliveries
// from the engine's DirectBridge (concurrent with replay commands).
const replayConvergenceDelay = 20 * time.Millisecond

// replayCatchUpBudget bounds how long a peer-up replay waits for bgp-adj-rib-in
// to consume the UPDATE stream up to that peer's cut (replayForPeer phase 1).
//
// It is a FAILSAFE, not the convergence criterion: the loop exits the instant
// adj-rib-in reports an ingest position at or past the cut, which normally takes
// one or two 20 ms polls. The budget only decides how long to keep trying before
// admitting the cut is suppressing UPDATEs the replay could not cover, and it is
// deliberately far larger than the expected wait -- the two outcomes are not
// symmetric. Waiting too long costs peer-up latency once per session; giving up
// too early loses routes silently, which is the defect this phase exists to
// close.
const replayCatchUpBudget = 5 * time.Second

// Event type constants matching ze-bgp message.type values.
//
// Note: The engine also sends "borr" (Beginning of Route Refresh, RFC 7313 subtype 1)
// and "eorr" (End of Route Refresh, RFC 7313 subtype 2) as message.type values.
// These are intentionally not handled — a forward-all route server does not need
// to track refresh cycle boundaries. Only standard refresh is forwarded.
const (
	eventUpdate  = "update"
	eventState   = "state"
	eventOpen    = "open"
	eventRefresh = "refresh"

	// Text format field tokens used in text event parsing.
	tokenRemote       = "remote"
	tokenAddress      = "address"
	tokenPeer         = "peer"
	tokenAS           = "as"
	tokenCap          = "cap"
	tokenRouterID     = "router-id"
	tokenOpenASN      = "asn"
	tokenHoldTime     = "hold-time"
	tokenFamily       = "family"
	tokenConnectionID = "connection-id"

	// Show command path and declared pipe operations.
	cmdShowBGPRS  = "show bgp rs"
	pipeOpLimit   = "limit"
	pipeOpStatus  = "status"
	pipeOpSummary = "summary"
	tokenNone     = "none"
	tokenPeers    = "peers"
	tokenRunning  = "running"

	// valueKindPeerSelector is the value kind of `| limit peer`, by the name
	// the BGP subsystem registers it under (internal/component/bgp/plugin):
	// one peer, by address or name, because matchesRSPeerSelector matches a
	// peer's name or address and nothing else. A glob, a list, an exclusion
	// or as<N> is refused by the dispatcher rather than answering no rows.
	valueKindPeerSelector = "peer-selector"

	// Text format tokens of a peer event's source identity and session facts,
	// which the show rows also use as their keys.
	tokenPeerOwner          = "peer-owner"
	tokenDestinationSession = "destination-session"
	tokenUpdateSendDenied   = "update-send-denied"

	// NLRI action tokens from text UPDATE parsing — shared with textparse.
	actionAdd = textparse.KWAdd
	actionDel = textparse.KWDel
)

// loggerPtr is the package-level logger, disabled by default.
// Stored as atomic.Pointer to avoid data races when tests start
// multiple in-process plugin instances concurrently.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

// SetLogger configures the package-level logger for the RR plugin.
func SetLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// withdrawalKey is a value-type map key for the withdrawal set.
// For unicast families, prefix is set and nlriStr is empty (zero-alloc).
// For a family with a text NLRI spelling, nlriStr holds that text token.
// For a family ze holds only as opaque wire bytes (BGP-LS and every other
// family with no dedicated parser), nlriStr holds the hex of ONE NLRI and
// wireForm is true: the withdrawal then goes out as "update hex", because no
// text spelling of those bytes exists. addPath records whether the hex carries
// a 4-octet path identifier (RFC 7911 Section 3), which the sizer on the
// receiving side needs to frame each NLRI.
//
// A family that names its routes by a CIDR behind fields that do not identify
// the route (nlrisplit.RouteCIDR: a label stack in an announcement, the
// Compatibility field in a withdrawal) is keyed by that prefix and its path
// identifier on both arms, so a withdrawal cancels its announcement whatever
// label or Compatibility value either carried (RFC 8277 Sections 2.4 and 2.5).
// Its peer-down withdrawal still goes out as the announcement's hex, which the
// set keeps in the entry rather than the key (withdrawalEntry).
// VPN uses its registered RD/prefix identity in nlriStr, with its Path Identifier
// and presence in the other key fields; the native hex stays in withdrawalEntry.
// A unicast route from an ADD-PATH session sets addPath with wireForm false and
// keeps its Path Identifier in pathID (RFC 7911 Section 5), so two paths of one
// prefix are two keys; its peer-down withdrawal is built from prefix and pathID.
type withdrawalKey struct {
	owner    uint64
	fam      family.Family
	prefix   netip.Prefix
	pathID   uint32
	nlriStr  string
	wireForm bool
	addPath  bool
}

// withdrawalEntry retains the native announcement when the key is a CIDR or
// registered VPN identity rather than its wire encoding. wire holds its hex;
// addPath records the framing, independently of the identifier's value.
// Other families retain their existing key-as-payload representation.
// Re-announcement replaces the bytes used for a later peer-down withdrawal.
type withdrawalEntry struct {
	msgID    uint64
	noLLGR   bool
	retained bool

	connectionID  uint64 // Original physical session of this current membership.
	owner         uint64
	sourceReceipt uint64
	wire          string
	addPath       bool
	// generation is the session-generation of the peer-down whose departure
	// carries this entry, set by handleStateDown. A merged departure keeps
	// each entry's own, so an older session's route never borrows a newer
	// bound (enqueueDeparture).
	generation uint64
	// sourcePolicyEpoch is captured at receive admission, before worker dispatch.
	sourcePolicyEpoch uint64
}

// withdrawalOwnerKey indexes per-source entry counts within an address bucket.
type withdrawalOwnerKey struct {
	address      string
	owner        uint64
	connectionID uint64
}

// routeServer implements a BGP Route Server API plugin.
// It forwards all UPDATEs to all peers except the source (forward-all model).
// UPDATEs are dispatched to per-source-peer workers for parallel processing
// while preserving FIFO ordering within each source peer.
type routeServer struct {
	// The current store commands are announced values, guarded by mu.
	receiveGate  string
	flowSpecGate string
	// leaseMu serializes actual acquire/retain/release calls, never event cleanup.
	outputMu        sync.Mutex
	outputs         replayLifetimes
	unknownOutputs  map[rpc.ForwardTarget]error
	settlementOwed  error
	outputTargets   map[chan struct{}][]rpc.ForwardTarget
	sourceLeaseHook func(context.Context, rpc.SourceLeaseInput) error

	replays replayLifetimes
	plugin  *sdk.Plugin
	// issues is immutable after construction; the SDK entry MUST stop it after
	// every RS producer joins and before closing the SDK connection.
	issues *issuequeue.Queue
	// lifecycleReportMu guards the single transient-report window, not route state.
	lifecycleReportMu sync.Mutex
	lifecycleReportAt time.Time
	// doctorMu guards runtime doctor health fields independently of peer locks.
	doctorMu             sync.Mutex
	nlriSplitFailures    map[workerKey]*nlriSplitFailure
	nlriSplitOverflow    uint64
	gateQueryErr         string
	replayClaimErr       string
	sessionReadyOwed     map[sessionReadyKey]sessionReadyFailure
	sessionReadyOverflow uint64
	// retained holds bgp-gr's retention verdict per peer, recorded from the
	// bgp-gr/retention event and taken by handleStateDown for that peer.
	retained retention.Ledger
	peers    map[workerKey]*PeerState
	mu       sync.RWMutex
	workers  *workerPool
	downCtx  context.Context // Canceled before stopDepartures; no command deadline owns DOWN.

	// departures holds the workers that send each departed source's routes
	// to the engine (sendBatchedWithdrawals), up to departureWorkers sources
	// at once, taking sources in the order they went down. enqueueDeparture
	// starts them on the first departure. SDK event delivery MUST stop and
	// downCtx MUST be canceled before stopDepartures. departureMu guards
	// both fields.
	departureMu        sync.Mutex
	departures         *syncutil.Coalescer[workerKey, departureWork]
	departuresStopped  bool
	departureRevisions map[workerKey]uint64

	// clk is the time source for peer-up replay convergence (replayForPeer).
	// Production sets clock.RealClock{}; a test injects a fake so the catch-up
	// budget can be exercised without a real 5-second wait -- writing a
	// wall-clock-dependent test to prove a fix for a wall-clock-dependent bug
	// would just move the flake. Nil is a valid zero value and means real time
	// (see now/sleep): RouteServer is also built as a struct literal.
	clk clock.Clock

	// pausedPeers tracks source peers for which we have sent a pause RPC.
	// pausedSince records when each source was paused for AC-23 duration checks.
	// Protected by mu. Nil until wireFlowControl is called.
	pausedPeers map[workerKey]bool
	pausedSince map[workerKey]time.Time

	// seenMsgID is the highest reactor MessageID this plugin has taken delivery
	// of. Protected by mu. handleStateUp snapshots it into PeerState.ForwardFrom
	// to place the peer-up cut.
	//
	// It is a MAX, not a last-write: MessageIDs are allocated at receive time by
	// the reactor across all peers, and this plugin's event loop can take them
	// out of numeric order when several peers deliver concurrently. Using the max
	// keeps the cut sound in both directions -- an UPDATE numbered below the cut
	// that arrives late is still the replay's, and never both rails'.
	seenMsgID uint64

	// batches holds per-worker batch state for accumulating forward RPCs.
	// Each worker goroutine has its own batch (keyed by workerKey).
	// No concurrent access per key — each worker is single-goroutine.
	batches sync.Map // workerKey → *forwardBatch

	// withdrawalMu protects the withdrawals store and its per-source count index.
	withdrawalMu sync.Mutex
	// withdrawals tracks announced routes per source peer for withdrawal on peer-down.
	// Populated by processForward from NLRI parsing. Cleared by handleStateDown.
	withdrawals withdrawalStore
	// withdrawalCounts and addressTracked keep releaseEmptySource O(1) without
	// scanning unrelated owners or connections sharing an address bucket.
	withdrawalCounts map[withdrawalOwnerKey]int
	addressTracked   map[string]int

	// updateRouteHook is called before each updateRoute RPC for test inspection.
	// Nil in production (zero overhead).
	updateRouteHook func(peer, cmd string)

	// dispatchCommandHook is called instead of SDK DispatchCommandArgs for test inspection.
	// Nil in production (zero overhead).
	dispatchCommandHook func(command string, args []string, peer string) (string, json.RawMessage, error)
	// relayStoredRouteHook is called instead of SDK RelayStoredRoute by the
	// peer-up replay (relayReplayRoutes), for test inspection.
	relayStoredRouteHook func(destination string, routes []rpc.StoredRoute) error

	// forwardCachedHook is called instead of Plugin.ForwardCached for tests that
	// want to observe (ids, destinations) without a real engine connection.
	// rs-fastpath-3. Nil in production.
	forwardCachedHook func(ids []uint64, destinations []string)

	// releaseCachedHook is called instead of Plugin.ReleaseCached for tests.
	// rs-fastpath-3. Nil in production.
	releaseCachedHook func(ids []uint64)

	// stopping is set when the plugin is shutting down.
	// Used to downgrade RPC errors from ERROR to DEBUG during teardown.
	stopping atomic.Bool

	// sourcePolicy holds each source's open source-policy transaction, keyed
	// by original Peer owner. Guarded by withdrawalMu (source_policy.go).
	sourcePolicy map[uint64]*sourcePolicyTxn

	// adjRibInMissingOnce gates the "bgp-adj-rib-in not loaded" WARN to at most
	// one emission per RouteServer instance. Replay is attempted on every
	// peer-up; without the gate, every new peer would produce a duplicate
	// warning. Instance-scoped (not package-level) so tests can create fresh
	// RouteServers that each get a clean Once.
	adjRibInMissingOnce sync.Once
}

// commandDecls names the commands this plugin serves and states what each
// answer holds, so the engine publishes the operators a command supports and
// refuses the ones it cannot before the command is dispatched
// (pkg/plugin/rpc/types.go, CommandDecl).
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:      cmdShowBGPRS,
			ShortHelp: "Show route server status and peer states",
			Description: "Shows route server running state, lifecycle diagnostics, and tracked " +
				"peer rows holding both configured peer name and IP address. Narrow peers with " +
				"| limit peer <sel>, or view | status or | summary.",
			Shape:         "tab",
			Columns:       []string{tokenPeer, tokenAddress, tokenRemote, "up"},
			AddressFields: []string{tokenAddress},
			// One word after the command is a peer: `show bgp rs edge1`
			// answers as `show bgp rs | limit peer edge1`. The retired
			// `peers` subcommand is refused with its fix before the word
			// could be read as a peer; `status` is a view and runs.
			DefaultSelector: tokenPeer,
			RetiredSpellings: []rpc.RetiredSpellingDecl{
				{
					Pattern:     tokenPeers,
					Why:         "route server peer listing moved onto bare show bgp rs",
					Replacement: cmdShowBGPRS,
				},
			},
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowBGPRS, Summary: "Show route server status and all tracked peers"},
				{Command: cmdShowBGPRS + " | limit peer edge1", Summary: "Show route server state narrowed to one peer"},
				{Command: cmdShowBGPRS + " | status", Summary: "Show route server lifecycle and peer count rollups"},
				{Command: cmdShowBGPRS + " | summary", Summary: "Show compact route server peer counts"},
			},
		},
	}
}

// pipeDecls declares the pipe operations bgp-rs owns on `show bgp rs`.
// Both registry.Registration (register.go) and sdk.Registration (rsRegistration)
// call this single helper so Stage 1 and the compiled registry agree.
func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{
		{
			Command:     cmdShowBGPRS,
			Name:        pipeOpLimit,
			Description: "Narrow route server peers by peer name or address",
			Argument:    "text",
			Keys:        []string{tokenPeer},
			// The dispatcher judges the value by the BGP subsystem's
			// peer-selector kind before the command runs (parseRSLimitPeers).
			KeyValues: []rpc.KeyValueDecl{{Key: tokenPeer, Kind: valueKindPeerSelector}},
		},
		{
			Command:     cmdShowBGPRS,
			Name:        pipeOpStatus,
			Description: "Show route server lifecycle status and peer counts",
			Argument:    tokenNone,
		},
		{
			Command:     cmdShowBGPRS,
			Name:        pipeOpSummary,
			Description: "Show compact route server summary counts",
			Argument:    tokenNone,
		},
	}
}

// RunRouteServer runs the Route Server plugin using the SDK RPC protocol.
// This is the in-process entry point called via InternalPluginRunner.
func RunRouteServer(conn net.Conn) int {
	p := sdk.NewWithConn(rsPluginName, conn)
	defer func() { _ = p.Close() }()

	// The transparency step runs here, in this process, on both transports:
	// the typed slot internal, the batched filter-update forked.
	p.OnFilter(evaluateRSFilter)

	downCtx, stopDown := context.WithCancel(context.Background())
	rs := &routeServer{
		plugin:  p,
		peers:   make(map[workerKey]*PeerState),
		clk:     clock.RealClock{},
		downCtx: downCtx,
	}

	// ze.bgp.route-server.worker-queue-size overrides the per-source-peer worker channel capacity.
	// Default: 4096. Invalid/zero/negative values use default (guard in newWorkerPool).
	rrChanSize := env.GetInt("ze.bgp.route-server.worker-queue-size", workerQueueSizeDefault)

	// rs-fastpath-3: former async release + forward sender goroutines are gone.
	// Workers now call p.ForwardCached / p.ReleaseCached directly; those RPCs
	// bypass the update-route tokenise path (19.4 % alloc) and are cheap
	// enough to issue synchronously from the per-source worker.

	// Create worker pool for parallel UPDATE forwarding.
	// Each source peer gets its own worker goroutine (lazy creation, idle cooldown).
	// FIFO ordering is preserved per source peer.
	rs.workers = newWorkerPool(func(key workerKey, item workItem) {
		rs.processForward(key, item)
	}, poolConfig{
		chanSize:    rrChanSize,
		idleTimeout: 5 * time.Second,
		clk:         rs.clk,
		onDrained:   rs.flushWorkerBatch,
		onIdle:      rs.releaseParkedValidations,
		onClose:     rs.dropParkedValidations,
	})

	rs.wireFlowControl()

	var (
		initialized         bool
		issues              *issuequeue.Queue
		releaseGateDispatch func()
	)
	// Stop the bounded report worker only after every RS producer has joined;
	// Stop MUST precede SDK connection close. On Stage 1 abort, nothing started.
	defer func() {
		rs.stopping.Store(true)
		if !initialized {
			stopDown()
			return
		}
		if releaseGateDispatch != nil {
			releaseGateDispatch()
		}
		rs.resumeAllPaused()
		stopDown()
		rs.replays.stop()
		rs.outputs.stop()
		rs.stopDepartures()
		rs.workers.Stop()
		if issues != nil {
			issues.Stop()
		}
	}()

	// RFC 8212 Section 3: the in-place import invalidation of a source.
	p.OnSourcePolicy(rs.handleSourcePolicy)
	p.OnEventSettlement(rs.settleRetainedEvents)
	p.OnDoctorCheck(rs.doctorCheck)
	p.OnCurrentExportOffer(rs.handleCurrentExportOffer)

	p.OnAllPluginsReady(func() error {
		// Every plugin has started, so the RIB's gate-query subscription is
		// live: ask it to announce its flowspec-gate again, in case it did so
		// before this plugin subscribed.
		rs.queryFlowSpecGate()
		rs.claimReplayOwnership()
		return nil
	})

	// Register structured event handler for DirectBridge delivery.
	// UPDATE events carry RawMessage for zero-copy wire forwarding (hot path).
	// State events use metadata fields (no text parsing).
	// OPEN/refresh events continue via text OnEvent path (infrequent, complex decode).
	p.OnStructuredEvent(func(events []any) error {
		for _, event := range events {
			se, ok := event.(*rpc.StructuredEvent)
			if !ok {
				continue
			}
			rs.handleStructuredEvent(se)
		}
		return nil
	})

	// Register text event handler for fork-mode delivery (fallback).
	// Only a lightweight parse runs here (type + msgID + peerAddr); expensive
	// parsing and withdrawal map updates are deferred to per-source-peer workers.
	p.OnEvent(func(eventStr string) error {
		if matched, err := rs.sealCleanup(eventStr); matched {
			return err
		}
		rs.dispatchText(eventStr)
		return nil
	})

	// Register command handler: responds to "show bgp rs" and its declared pipes.
	p.OnExecuteCommand(func(_, command string, _ []string, _ string, pipes []sdk.PipeOperation) (string, any, error) {
		return rs.handleCommandWithPipes(command, pipes)
	})

	// Register the config transaction for YANG-delivered worker-queue-size.
	// OnConfigure fires during Stage 2 of p.Run(), before events arrive (Stage 4+),
	// with the roots Registration.WantsConfig declares below. That declaration
	// also makes bgp-rs a participant in every bgp reload, so the verify/apply
	// pair is what lets a committed edit reach the pool: with OnConfigure alone
	// the SDK refuses the reload at config-verify (sdk_callbacks.go).
	// The env var takes precedence over the leaf at boot and on reload.
	queueSizeTx := newQueueSizeConfigTx(rs.workers, env.Get("ze.bgp.route-server.worker-queue-size") != "")
	queueSizeTx.Register(p)
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		if !initialized {
			initialized = true
			issues = issuequeue.Start(p)
			rs.issues = issues
			rs.workers.mu.Lock()
			rs.workers.cfg.issues = issues
			rs.workers.mu.Unlock()
			// A forked plugin, or one beside a forked bgp-rib, reads the RIB's
			// FlowSpec lookup through the command its flowspec-gate names.
			releaseGateDispatch = ribevents.RegisterGateDispatch(rs.dispatchCommand)
		}
		return queueSizeTx.Configure(sections)
	})

	// Event subscriptions come from Stage 1 Receives (rsBusReceives in
	// register.go), activated atomically at Stage 5 before SignalAPIReady.
	//
	// Subscribe to received-direction only for UPDATE events. Subscribing to
	// "both" (the default) creates a circular deadlock: ForwardUpdate sends
	// UPDATEs to peers → onMessageSent fires → tries to deliver sent-event
	// to RS via MuxConn → blocks on callMu → request handler blocks →
	// forward worker blocks → workCh fills → OnEvent blocks → deadlock.
	//
	// The "refresh" subscription also delivers "borr" and "eorr" events (RFC 7313)
	// because the engine maps all TypeROUTEREFRESH wire messages to the "refresh"
	// subscription type. These subtypes are silently ignored by dispatchText().
	//
	// OPEN subscription uses "direction received" to capture the remote peer's
	// capabilities only. Without direction filtering, the engine also delivers
	// the locally-sent OPEN which may contain different families — handleOpen
	// overwrites Families each time, so the last OPEN wins. If the sent OPEN
	// arrives last, the peer's families are wrong and selectForwardTargets
	// excludes it from forwarding.
	//
	// Request text encoding — strings.Fields parsing instead of json.Unmarshal.
	// Envelope wraps non-BGP events (retention, ribevents) so dispatchText tells
	// them from the BGP text events.
	p.SetEncoding("text")
	p.SetEnvelope(true)

	ctx := context.Background()
	err := p.Run(ctx, routeServerRegistration())

	if err != nil {
		logger().Error("bgp-rs plugin failed",
			"code", diagnostic.CodeDoctorPluginStopped,
			"error", err,
			"fix", lifecycleDoctorFix)
		return 1
	}

	return 0
}

// queryFlowSpecGate asks bgp-rib to announce its flowspec-gate and records any
// failure for the runtime doctor check (AC-8).
func (rs *routeServer) queryFlowSpecGate() {
	if err := rs.askFlowSpecGate(); err != nil {
		rs.recordGateQueryFailure(err)
		logger().Error("bgp-rs: gate-query not sent: FlowSpec replay reads no rule until the RIB announces",
			"code", codeDoctorBGPRIBGateUnannounced,
			"error", err,
			"fix", lifecycleDoctorFix)
		return
	}
	rs.clearGateQueryFailure()
}

// handleStructuredEvent dispatches one structured BGP event received over the
// DirectBridge fast path. EventKindUpdateFiltered is ignored without modifying
// route-server state (RFC 7947 §2.1).
func (rs *routeServer) handleStructuredEvent(se *rpc.StructuredEvent) {
	switch se.EventType {
	case rpc.EventKindUpdate:
		if msg, ok := se.RawMessage.(*bgptypes.RawMessage); ok {
			rs.dispatchStructured(se.PeerAddress, msg)
		}
	case rpc.EventKindState:
		if ev := parseStructuredState(se); ev != nil {
			rs.handleState(ev)
		}
	case rpc.EventKindOpen:
		if msg, ok := se.RawMessage.(*bgptypes.RawMessage); ok {
			if ev := parseStructuredOpen(se, msg); ev != nil {
				rs.handleOpen(ev)
			}
		}
	case rpc.EventKindRefresh:
		if msg, ok := se.RawMessage.(*bgptypes.RawMessage); ok {
			if ev := parseStructuredRefresh(se, msg); ev != nil {
				rs.handleRefresh(ev)
			}
		}
	case rpc.EventKindUnspecified, rpc.EventKindNotification, rpc.EventKindKeepalive,
		rpc.EventKindEOR, rpc.EventKindBoRR, rpc.EventKindEoRR,
		rpc.EventKindSent, rpc.EventKindNegotiated, rpc.EventKindUpdateFiltered,
		rpc.EventKindUpdatePrePolicyOut, rpc.EventKindCount:
		// These events do not change route-server state.
	default:
		// The plugin event set is open; unknown events leave route-server state unchanged.
	}
}

// releaseCache acks a cached UPDATE for this plugin (rs) via the reactor-owned
// fast path (rs-fastpath-3). Replaces the legacy async text-RPC
// ("cache N release") path; since ForwardCached / ReleaseCached bypass the
// tokenise step, the call is cheap enough to issue synchronously from the
// per-source worker without a separate sender goroutine.
func (rs *routeServer) releaseCache(msgID uint64) {
	if msgID == 0 {
		return
	}
	if rs.releaseCachedHook != nil {
		rs.releaseCachedHook([]uint64{msgID})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), forwardCachedTimeout)
	defer cancel()
	err := rs.plugin.ReleaseCached(ctx, []uint64{msgID})
	if err != nil {
		rs.logEngineCallFailure("release-cached failed", err, "msgID", msgID)
	}
}

// dispatchCommand calls DispatchCommandArgs via the SDK or the test hook.
func (rs *routeServer) dispatchCommand(ctx context.Context, command string, args ...string) (string, json.RawMessage, error) {
	if rs.dispatchCommandHook != nil {
		return rs.dispatchCommandHook(command, args, "")
	}
	return rs.plugin.DispatchCommandArgs(ctx, command, args, "")
}

// relayReplayRoutes relays one page of peer-up replay routes, or one
// revalidated path, under this plugin's own name, which is the name the
// destination's `send [ update ]` grant is checked against
// (ribevents.ReplayRoutesCommand, ribevents.ReplayPathCommand).
func (rs *routeServer) relayReplayRoutes(ctx context.Context, destination string, routes []rpc.StoredRoute) error {
	target, ok := ctx.Value(replayTargetKey{}).(rpc.ForwardTarget)
	if !ok {
		return errors.New("route-server replay has no captured destination UP")
	}
	if target.Destination != destination {
		return errors.New("route-server replay changed its captured destination")
	}
	return rs.relayToTarget(ctx, target, routes)
}

// recoverRouteSel sends a source-owned DOWN request through the normal UPDATE
// grammar. The engine MUST reconcile against the RIB before admitting output.
// recovery-generation names the session whose end the departure answers, so
// the engine owes only routes that session or an older one of the source
// wrote, never a newer session's route graceful restart retains.

// peerDestinationAction dispatches a captured output-lifetime action.
// Physical pause and resume use peerReadAction and their independent pair.
func (rs *routeServer) peerDestinationAction(ctx context.Context, target rpc.ForwardTarget, action string) error {
	work, cancel := context.WithTimeout(ctx, forwardCachedTimeout)
	defer cancel()
	output, finish, admitErr := rs.beginTargetOutput(work, []rpc.ForwardTarget{target})
	if admitErr != nil {
		return admitErr
	}
	defer finish()
	var text textbuf.Buffer
	_, _, err := rs.plugin.DispatchDestinationCommand(output, rpc.DispatchCommandInput{Command: text.Str("request peer ").Str(target.Destination).Byte(' ').Str(action).String(), DestinationOwner: target.DestinationOwner, DestinationSession: target.DestinationSession})
	rs.rememberUnknownOutput([]rpc.ForwardTarget{target}, err)
	return err
}

// peerReadAction binds the actual read-gate mutation to the original worker.
// The engine rechecks both numeric identities at its final Session read gate.
func (rs *routeServer) peerReadAction(key workerKey, action string) {
	ctx, cancel := context.WithTimeout(context.Background(), forwardCachedTimeout)
	defer cancel()
	var text textbuf.Buffer
	input := rpc.DispatchCommandInput{Command: text.Str("request peer ").Str(key.address.String()).Byte(' ').Str(action).String(), PeerOwner: key.owner, ConnectionID: key.connectionID}
	_, _, err := rs.plugin.DispatchPeerCommand(ctx, input)
	if err != nil {
		rs.logEngineCallFailure("physical peer read control failed", err, "peer-owner", key.owner, "connection-id", key.connectionID, "action", action)
	}
}

// sessionEnded reports whether a failed engine call failed because this
// plugin's session with the engine is over, so the failure is shutdown and
// not a fault. Two signals say so. Run has returned (stopping). Or the engine
// closed the connection: on daemon stop it closes a forked plugin's connection
// instead of sending `bye` (sdk OnBye), so a call in flight then fails with
// the mux reader's EOF while Run has not returned yet and stopping is still
// false. Only the forked transport meets the second signal: the in-process
// DirectBridge has no connection to close. The mux wraps the reader's error
// with %w, so errors.Is reaches it.
func (rs *routeServer) sessionEnded(err error) bool {
	if rs.stopping.Load() {
		return true
	}
	if errors.Is(err, io.EOF) {
		return true
	}
	return errors.Is(err, rpc.ErrMuxConnClosed)
}

// logEngineCallFailure records a failed engine call named by failure ("<rpc>
// failed"). A call that failed because the session ended is shutdown: debug,
// since the plugin is going down with it and nothing is left to retry. A
// closed peer connection is a WARN, anything else an ERROR. Both carry
// doctor-bgp-forward-refused, the error, the fix and the report outcome, in
// that order. attrs are the call's own key-value pairs and follow under the
// "context" group, so the key "ids" reads context.ids=<n> in the text log.
func (rs *routeServer) logEngineCallFailure(failure string, err error, attrs ...any) {
	if rs.sessionEnded(err) {
		logger().Debug(failure+" (shutting down)", "error", err, slog.Group("context", attrs...))
		return
	}
	reportErr := rs.reportForwardRefused(failure, err)
	if isConnectionError(err) {
		logger().Warn(failure+" (peer disconnected)",
			"code", codeDoctorBGPForwardRefused,
			"error", err,
			"fix", lifecycleDoctorFix,
			issuequeue.Outcome(reportErr),
			slog.Group("context", attrs...))
		return
	}
	logger().Error(failure,
		"code", codeDoctorBGPForwardRefused,
		"error", err,
		"fix", lifecycleDoctorFix,
		issuequeue.Outcome(reportErr),
		slog.Group("context", attrs...))
}

// isConnectionError reports whether err indicates the target peer's
// connection is already closed (broken pipe, reset, closed connection). RPC
// errors cross a string boundary, so errors.Is cannot unwrap them. The
// engine's own connection closing is sessionEnded, not this.
func isConnectionError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "use of closed network connection")
}

// wireFlowControl connects the worker pool's backpressure signals to
// pause/resume RPCs. Called once after worker pool creation.
//
// High-water (channel full): dispatch() checks BackpressureDetected() after each
// Dispatch and sends "peer pause <addr>" to the engine.
// Low-water (<10%): the onLowWater callback fires in the worker goroutine
// and sends "peer resume <addr>" to the engine.
func (rs *routeServer) wireFlowControl() {
	rs.pausedPeers = make(map[workerKey]bool)
	rs.pausedSince = make(map[workerKey]time.Time)

	rs.workers.onLowWater = func(key workerKey) {
		rs.mu.Lock()
		wasPaused := rs.pausedPeers[key]
		if wasPaused {
			delete(rs.pausedPeers, key)
			delete(rs.pausedSince, key)
		}
		rs.mu.Unlock()

		if wasPaused {
			logger().Info("resuming peer", "source-peer", key)
			rs.peerReadAction(key, "resume")
		}
	}
}

// resumeAllPaused sends resume RPCs for all currently paused peers.
// Called during shutdown to ensure no peers remain paused after the RR exits.
func (rs *routeServer) resumeAllPaused() {
	rs.mu.Lock()
	paused := make([]workerKey, 0, len(rs.pausedPeers))
	for addr := range rs.pausedPeers {
		paused = append(paused, addr)
	}
	rs.pausedPeers = make(map[workerKey]bool)
	rs.pausedSince = make(map[workerKey]time.Time)
	rs.mu.Unlock()

	for _, addr := range paused {
		logger().Info("shutdown: resuming peer", "source-peer", addr)
		rs.peerReadAction(addr, "resume")
	}
}

// dispatchText routes a text-format event to the appropriate handler.
//
// UPDATE events are dispatched to the per-source-peer worker pool with
// only a lightweight parse (type, msgID, peerAddr via strings.Fields).
// The full text is stored in forwardCtx for deferred family+NLRI parsing
// by the worker goroutine, keeping OnEvent latency low.
//
// Non-UPDATE events (state, open, refresh) are handled inline since
// they are infrequent and need immediate state changes.
//
// Events with unrecognized types are silently ignored. This includes "borr" and "eorr"
// (RFC 7313 enhanced route refresh markers) which the engine delivers under the "refresh"
// subscription but encodes with distinct message.type values.
func (rs *routeServer) dispatchText(text string) {
	// Guard against delivery after shutdown: the engine's deliveryLoop goroutine
	// can call bridge callbacks concurrently with bgp-rs cleanup (workers.Stop()).
	if rs.stopping.Load() {
		return
	}
	if matched, err := rs.sealCleanup(text); matched {
		if err != nil {
			rs.warnLifecycle("RS retained cleanup refused; inspect ze show bgp rs | status before retrying the original scope", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
		}
		return
	}
	if rs.noteGateCommands(text) {
		return
	}
	// bgp-gr's verdict, delivered ahead of the DOWN it decides.
	if envelope, ok := retention.Accepts(text); ok {
		if err := rs.retained.Record(envelope); err != nil {
			reportErr := rs.reportInternalDefect(rsPluginName, textbuf.New().Str("bgp-rs: retention verdict refused: ").Err(err).String())
			logger().Warn("bgp-rs: retention verdict refused",
				"code", diagnostic.CodeDoctorInternalDefect,
				"err", err,
				"fix", lifecycleDoctorFix,
				issuequeue.Outcome(reportErr))
		}
		return
	}
	// The receive store's eligibility change: the revalidation relay.
	routes, matched, err := ribevents.DecodeValidationChange(text)
	if err != nil {
		reportErr := rs.reportInternalDefect(rsPluginName, textbuf.New().Str("bgp-rs: validation-change refused: ").Err(err).String())
		logger().Warn("bgp-rs: validation-change refused",
			"code", diagnostic.CodeDoctorInternalDefect,
			"err", err,
			"fix", lifecycleDoctorFix,
			issuequeue.Outcome(reportErr))
		return
	}
	if matched {
		rs.validationChanged(routes)
		return
	}
	text, receipt, enveloped, err := bgptypes.UnwrapUpdateText(text)
	if err != nil {
		reportErr := rs.reportInternalDefect(rsPluginName, textbuf.New().Str("bgp-rs: received UPDATE envelope rejected: ").Err(err).String())
		logger().Warn("received UPDATE envelope rejected",
			"code", diagnostic.CodeDoctorInternalDefect,
			"error", err,
			"fix", lifecycleDoctorFix,
			issuequeue.Outcome(reportErr))
		return
	}

	eventType, msgID, peerAddr, payload, err := quickParseTextEvent(text)
	if err != nil {
		reportErr := rs.reportInternalDefect(rsPluginName, textbuf.New().Str("bgp-rs: text event parse error: ").Err(err).String())
		logger().Warn("parse error",
			"code", diagnostic.CodeDoctorInternalDefect,
			"error", err, "line", text[:min(100, len(text))],
			"fix", lifecycleDoctorFix,
			issuequeue.Outcome(reportErr))
		return
	}

	if eventType == eventUpdate {
		if peerAddr == "" {
			return
		}
		sourcePolicyEpoch, sourceReceipt, peerOwner, connectionID, err := textparse.SourcePhysicalProvenance(text)
		if err != nil {
			reportErr := rs.reportInternalDefect(peerAddr, textbuf.New().Str("bgp-rs: received UPDATE provenance rejected for peer ").Str(peerAddr).Str(": ").Err(err).String())
			logger().Warn("received UPDATE provenance rejected",
				"code", diagnostic.CodeDoctorInternalDefect,
				"peer", peerAddr, "error", err,
				"fix", lifecycleDoctorFix,
				issuequeue.Outcome(reportErr))
			rs.releaseCache(msgID)
			return
		}
		if enveloped {
			if err := receipt.Validate(peerAddr, peerOwner, msgID, sourcePolicyEpoch, sourceReceipt); err != nil {
				reportErr := rs.reportInternalDefect(peerAddr, textbuf.New().Str("bgp-rs: received UPDATE receipt rejected for peer ").Str(peerAddr).Str(": ").Err(err).String())
				logger().Warn("received UPDATE receipt rejected",
					"code", diagnostic.CodeDoctorInternalDefect,
					"peer", peerAddr, "message-id", msgID, "error", err,
					"fix", lifecycleDoctorFix,
					issuequeue.Outcome(reportErr))
				rs.releaseCache(msgID)
				return
			}
		}
		// Advance the cut cursor on the fork-mode rail too, for the same reason
		// dispatchStructured does: this runs on the OnEvent goroutine, the one
		// handleState captures the cut on. A text event whose msgID did not parse
		// leaves the cursor where it is, which keeps that UPDATE on the live rail
		// and the replay unbounded -- duplicate rather than loss.
		rs.mu.Lock()
		if msgID > rs.seenMsgID {
			rs.seenMsgID = msgID
		}
		rs.mu.Unlock()

		key, keyErr := newWorkerKey(peerAddr, peerOwner, connectionID)
		if keyErr != nil {
			rs.warnLifecycle("UPDATE has no physical source actor", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", keyErr)
			rs.releaseCache(msgID)
			return
		}
		rs.mu.RLock()
		nonClient := rs.peers[key].nonRSClient()
		rs.mu.RUnlock()
		if nonClient {
			rs.releaseCache(msgID)
			return
		}
		item := workItem{msgID: msgID, sourcePeer: peerAddr, textPayload: payload, sourcePolicyEpoch: sourcePolicyEpoch, sourceReceipt: sourceReceipt, sourceOwner: peerOwner}
		if enveloped {
			item.reactorForwarded = receipt.ReactorForwarded
			item.fastPathSkipped = receipt.FastPathSkipped
		}
		if err := rs.dispatchSourceUpdate(key, item, sourceReceipt); err != nil {
			rs.warnLifecycle("source lease admission refused", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
			logger().Error("dispatch dropped (pool stopped)",
				"code", diagnostic.CodeDoctorInternalDefect,
				"msgID", msgID, "source-peer", peerAddr,
				"fix", lifecycleDoctorFix)
			rs.releaseCache(msgID)
			return
		}

		// Flow control: pause source peer if worker channel crossed high-water mark.
		// BackpressureDetected is clear-on-read, so each transition fires once.
		// Guard on pausedPeers != nil: flow control is only active after wireFlowControl().
		if rs.workers.backpressureDetected(key) {
			now := rs.now()
			rs.mu.Lock()
			if rs.pausedPeers != nil && !rs.pausedPeers[key] {
				rs.pausedPeers[key] = true
				if rs.pausedSince == nil {
					rs.pausedSince = make(map[workerKey]time.Time)
				}
				rs.pausedSince[key] = now
				rs.mu.Unlock()
				logger().Debug("pausing peer", "source-peer", peerAddr)
				rs.peerReadAction(key, "pause")
			} else {
				rs.mu.Unlock()
			}
		}
		return
	}

	// Non-UPDATE: full text parse + handle inline.
	switch eventType {
	case eventState:
		if event := parseTextState(payload); event != nil {
			rs.handleState(event)
		}
	case eventRefresh:
		if event := parseTextRefresh(payload); event != nil {
			rs.handleRefresh(event)
		}
	case eventOpen:
		if event := parseTextOpen(payload); event != nil {
			rs.handleOpen(event)
		}
	}
}

// dispatchStructured routes a structured UPDATE event from DirectBridge delivery.
// Called from the OnStructuredEvent handler for UPDATE events only;
// state, open, and refresh are handled inline in the handler's switch.
func (rs *routeServer) dispatchStructured(peerAddr string, msg *bgptypes.RawMessage) {
	// Guard against delivery after shutdown: the engine's deliveryLoop goroutine
	// can call bridge callbacks concurrently with bgp-rs cleanup (workers.Stop()).
	if rs.stopping.Load() {
		return
	}

	msgID := msg.MessageID

	if peerAddr == "" {
		return
	}

	// Advance the cut cursor BEFORE the item reaches a worker. This runs on the
	// OnStructuredEvent goroutine, the same one handleState captures the cut on,
	// so an UPDATE taken delivery of before a peer-up is guaranteed to be at or
	// below that peer's ForwardFrom, and one taken after is guaranteed above it.
	rs.mu.Lock()
	if msgID > rs.seenMsgID {
		rs.seenMsgID = msgID
	}
	rs.mu.Unlock()

	key, keyErr := newWorkerKey(peerAddr, msg.SourceOwner, msg.SourceConnectionID)
	if keyErr != nil {
		rs.warnLifecycle("UPDATE has no physical source actor", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", keyErr)
		rs.releaseCache(msgID)
		return
	}
	rs.mu.RLock()
	nonClient := rs.peers[key].nonRSClient()
	rs.mu.RUnlock()
	if nonClient {
		rs.releaseCache(msgID)
		return
	}
	item := workItem{msgID: msgID, sourcePeer: peerAddr, msg: msg, sourcePolicyEpoch: msg.SourcePolicyEpoch, sourceReceipt: msg.SourceReceipt, sourceOwner: msg.SourceOwner,
		reactorForwarded: msg.ReactorForwarded, fastPathSkipped: slices.Clone(msg.FastPathSkipped)}
	if err := rs.dispatchSourceUpdate(key, item, msg.SourceReceipt); err != nil {
		rs.warnLifecycle("source lease admission refused", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
		logger().Error("dispatch dropped (pool stopped)",
			"code", diagnostic.CodeDoctorInternalDefect,
			"msgID", msgID, "source-peer", peerAddr,
			"fix", lifecycleDoctorFix)
		rs.releaseCache(msgID)
		return
	}

	// Flow control: pause source peer if worker channel crossed high-water mark.
	if rs.workers.backpressureDetected(key) {
		now := rs.now()
		rs.mu.Lock()
		if rs.pausedPeers != nil && !rs.pausedPeers[key] {
			rs.pausedPeers[key] = true
			if rs.pausedSince == nil {
				rs.pausedSince = make(map[workerKey]time.Time)
			}
			rs.pausedSince[key] = now
			rs.mu.Unlock()
			logger().Debug("pausing peer", "source-peer", peerAddr)
			rs.peerReadAction(key, "pause")
		} else {
			rs.mu.Unlock()
		}
	}
}

// parseStructuredState converts a StructuredEvent state event to an rs Event.
func parseStructuredState(se *rpc.StructuredEvent) *Event {
	if se.PeerAddress == "" {
		return nil
	}
	event := &Event{
		Type:         eventState,
		PeerAddr:     se.PeerAddress,
		PeerName:     se.PeerName,
		ConnectionID: se.ConnectionID, DestinationSession: se.DestinationSession,
		State:            se.State.String(),
		Reason:           se.Reason,
		InitialReplay:    se.InitialReplay,
		UpdateSendDenied: se.UpdateSendDenied,
		RSClient:         se.RSClient,
		// The session the down ended, which its departure names.
		SessionGeneration: se.SessionGeneration,
		PeerOwner:         se.PeerOwner,
	}
	// A state event of a dynamic peer whose OPEN is not yet negotiated names
	// no AS, and the event then carries none rather than AS 0.
	if asn, known := se.PeerAS.ASN(); known {
		event.PeerASN = asn
	}
	return event
}

// rsOpenUnreadable is the warning for a received OPEN the route server cannot
// decode. The reactor refuses the same OPEN, and at the default level this is
// the only line that says why in the operator's terms. The peer address and the
// decoder error go in the record's peer and error attributes.
const rsOpenUnreadable = "The route server cannot read this peer's OPEN message, " +
	"so it records no capabilities for this peer. " +
	"ze refuses this OPEN, so the session with this peer does not come up. " +
	"Next step: check the capabilities configured on this peer, then compare them with the error attribute."

// parseStructuredOpen converts a StructuredEvent OPEN to an rs Event.
// Decodes raw OPEN wire bytes using message.UnpackOpen and
// capability.ParseFromOptionalParams directly (avoiding bgp/format import which
// creates an import cycle).
//
// An OPEN that does not decode answers nil, so handleOpen records nothing for
// it: no capabilities and no implicit ipv4/unicast, because a default stored for
// an OPEN nobody could read is a wrong answer.
func parseStructuredOpen(se *rpc.StructuredEvent, msg *bgptypes.RawMessage) *Event {
	if se.PeerAddress == "" || msg.RawBytes == nil {
		return nil
	}
	open, err := message.UnpackOpen(msg.RawBytes)
	if err != nil {
		logger().Warn(rsOpenUnreadable,
			"code", codeDoctorBGPMalformedFromPeer,
			"peer", se.PeerAddress, "error", err,
			"fix", peerDetailFix(se.PeerAddress))
		return nil
	}
	// RFC 9072 Section 2: the OPEN's own framing decides the Parameter Length width.
	caps, err := capability.ParseFromOptionalParams(open.OptionalParams, open.ExtendedParams)
	if err != nil {
		logger().Warn(rsOpenUnreadable,
			"code", codeDoctorBGPMalformedFromPeer,
			"peer", se.PeerAddress, "error", err,
			"fix", peerDetailFix(se.PeerAddress))
		return nil
	}

	asn := uint32(open.MyAS)
	var infoCaps []CapabilityInfo
	for _, c := range caps {
		infoCaps = append(infoCaps, formatCapInfo(c)...)
		if asn4, ok := c.(*capability.ASN4); ok {
			asn = asn4.ASN
		}
	}

	return &Event{
		Type:      eventOpen,
		PeerAddr:  se.PeerAddress,
		PeerName:  se.PeerName,
		PeerOwner: se.PeerOwner, ConnectionID: se.ConnectionID, DestinationSession: se.DestinationSession,
		PeerASN: asn,
		Open: &OpenInfo{
			ASN:          asn,
			RouterID:     open.RouterID(),
			HoldTime:     open.HoldTime,
			Capabilities: infoCaps,
		},
	}
}

// formatCapInfo converts a capability.Capability to CapabilityInfo entries.
func formatCapInfo(cap capability.Capability) []CapabilityInfo {
	code := int(cap.Code())
	switch c := cap.(type) {
	case *capability.Multiprotocol:
		var tb textbuf.Buffer
		return []CapabilityInfo{{Code: code, Name: "multiprotocol", Value: tb.Str(c.AFI.String()).Byte('/').Str(c.SAFI.String()).String()}}
	case *capability.ASN4:
		return []CapabilityInfo{{Code: code, Name: "asn4", Value: strconv.Itoa(int(c.ASN))}}
	case *capability.ExtendedMessage:
		return []CapabilityInfo{{Code: code, Name: "extended-message"}}
	case *capability.AddPath:
		var results []CapabilityInfo
		for _, f := range c.Families {
			mode := f.Mode.Label()
			if mode != "" {
				var tb textbuf.Buffer
				results = append(results, CapabilityInfo{Code: code, Name: "addpath", Value: tb.Str(f.AFI.String()).Byte('/').Str(f.SAFI.String()).Byte(' ').Str(mode).String()})
			}
		}
		return results
	case *capability.GracefulRestart:
		return []CapabilityInfo{{Code: code, Name: "graceful-restart"}}
	}
	return []CapabilityInfo{{Code: code, Name: textbuf.StrInt("unknown-", int64(code))}}
}

// parseStructuredRefresh converts a StructuredEvent ROUTEREFRESH to an rs Event.
// Decodes raw ROUTEREFRESH wire bytes (4 bytes: AFI + subtype + SAFI).
// RFC 7313: subtype 1 (BoRR) and 2 (EoRR) are markers, not refresh requests.
func parseStructuredRefresh(se *rpc.StructuredEvent, msg *bgptypes.RawMessage) *Event {
	if se.PeerAddress == "" || msg.RawBytes == nil || len(msg.RawBytes) < 4 {
		return nil
	}
	subtype := msg.RawBytes[2]
	if subtype != 0 {
		return nil
	}
	return &Event{
		Type:      eventRefresh,
		PeerAddr:  se.PeerAddress,
		PeerOwner: se.PeerOwner, ConnectionID: se.ConnectionID, DestinationSession: se.DestinationSession,
		AFI:  family.AFI(uint16(msg.RawBytes[0])<<8 | uint16(msg.RawBytes[1])),
		SAFI: family.SAFI(msg.RawBytes[3]),
	}
}

// parseWorkerQueueSize extracts the worker-queue-size value from a BGP config JSON tree.
// Returns 0 if the key is absent or invalid.
func parseWorkerQueueSize(jsonData string) int {
	var tree map[string]any
	if err := json.Unmarshal([]byte(jsonData), &tree); err != nil {
		return 0
	}
	bgp, ok := tree["bgp"].(map[string]any)
	if !ok {
		return 0
	}
	rs, ok := bgp["route-server"].(map[string]any)
	if !ok {
		return 0
	}
	v, ok := rs["worker-queue-size"]
	if !ok {
		return 0
	}
	switch n := v.(type) {
	case float64:
		if n >= 1 && n <= 1000000 {
			return int(n)
		}
	case string:
		if i, err := strconv.Atoi(n); err == nil && i >= 1 && i <= 1000000 {
			return i
		}
	}
	return 0
}

// maxBatchSize is the maximum number of IDs accumulated before a batch flush.
// Sized from Phase 2 profile evidence (spec-rs-fastpath-1-profile Design
// Insights): 500 reduces per-RPC fixed overhead (tokenize / json.Unmarshal /
// context.WithDeadlineCause / CommandRegistry.All) by 10x versus the legacy
// value 50. Flush-on-drain ensures a partial batch still ships promptly when
// the worker channel empties.
const maxBatchSize = 500

// --- Event types ---

// --- Text event parsing ---
//
// Text format replaces JSON for the bgp-rs hot path.
// Uniform header: "peer <addr> remote as <n> <dir> <type> <id> ..."
// State:          "peer <addr> remote as <n> state <state>"
// Parsed with TextScanner (zero-copy token extraction from original string).

// topLevelKeywords and nlriTypeKeywords are now shared from textparse package.
// Use textparse.IsTopLevelKeyword() and textparse.NLRITypeKeywords.

// routeServerRegistration is the Stage 1 declaration bgp-rs sends from Run.
func routeServerRegistration() *sdk.Registration {
	return &sdk.Registration{
		// CacheConsumer: true is required for bgp-cache-forward to work.
		// Without it, Activate(id, 0) evicts cache entries immediately after
		// event delivery, causing the forward worker to find the entry
		// already gone (ErrUpdateExpired).
		CacheConsumer: true,
		DoctorChecks:  rsDoctorDeclarations(),
		// CacheConsumerUnordered: true switches from cumulative (TCP-like) ack
		// to per-entry ack. bgp-rs uses per-peer workers that process entries
		// out of global FIFO order — without this, acking a high ID from the
		// heavy-peer worker would cumulatively evict intermediate entries that
		// small-peer workers haven't processed yet, causing ErrUpdateExpired.
		CacheConsumerUnordered: true,
		// SourcePolicyOwner: this plugin keeps per-source state for the peers
		// whose UPDATEs it receives (queued forwards and the withdrawal map),
		// so the engine prepares, applies, aborts and finalizes it through
		// handleSourcePolicy when the source's last accepting import policy is
		// removed in place (RFC 8212 Section 3, source_policy.go).
		SourcePolicyOwner:   true,
		CurrentExportOffer:  true,
		Claims:              []string{ClaimPeerUpReplay, disseminationRole},
		Dissemination:       disseminationDecls(),
		SignalsSessionReady: true,
		FencesLiveForwards:  true,
		// WantsConfig: the engine delivers only the roots a plugin declares
		// here, so both bgp (worker-queue-size and rs-client peers) and policy
		// (modify definitions checked against rs-client import chains) are
		// listed for both internal and forked runs.
		WantsConfig: []string{configRootBGP, policy.RootName},
		Commands:    commandDecls(),
		Pipes:       pipeDecls(),
		// The same declarations register.go makes (rsFilterDecls,
		// rsInsertions, busparticipant.RouteServer, rsBusSends, rsBusReceives), so
		// Stage 1 and the compiled registry agree.
		Filters:          rsFilterDecls(),
		FilterInsertions: rsInsertions(),
		ParticipantNodes: busparticipant.RouteServer(),
		Sends:            rsBusSends(),
		Receives:         rsBusReceives(),
	}
}
