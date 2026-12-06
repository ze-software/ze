// Design: docs/architecture/plugin/rib-storage-design.md — Adj-RIB-In raw hex storage
// RFC: standards/rfc/short/rfc4271.md -- Adj-RIBs-In stores unprocessed routing information
// Detail: rib_commands.go — command handlers (status, show, replay, validation)
// Detail: rib_validation.go — RPKI validation gate (pending routes, timeout, state constants)
//
// Package bgp_adj_rib_in implements an Adj-RIB-In plugin for ze.
// It stores all received routes per source peer as raw hex wire bytes
// (from format=full events) and replays them, with the source peer attached,
// through the engine's relay-stored-route call so a replayed route takes the
// same egress rail a forwarded one does.
//
// RFC 4271 Section 3.2: Adj-RIBs-In stores unprocessed routing information
// advertised to the local BGP speaker by its peers.
package adj_rib_in

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/seqmap"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	statusDone  = "done"
	statusError = "error"
	stateUp     = "up"
	stateDown   = "down"
)

// sessionReadyTimeout bounds the readiness report's own IPC round trip, so a
// report that cannot get through fails and logs a WARN rather than blocking
// its caller.
//
// No engine timer races it: the End-of-RIB waits for no session-ready report
// (owner ruling, 2026-09-18), and this plugin declares no replay fence
// (Registration.FencesLiveForwards), so its report is credited to the peer's
// expectation set and lowers nothing.
const sessionReadyTimeout = time.Second

// loggerPtr is the package-level logger, disabled by default.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

// setLogger sets the package-level logger.
// Called from register.go closures.
func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// RawRoute stores a route as raw hex wire bytes for efficient replay.
//
// AttrHex is the WHOLE path-attribute section as received, MP_REACH_NLRI and
// MP_UNREACH_NLRI INCLUDED -- it comes from RawMessage.AttrsWire, which
// reactor_notify.go sets to WireUpdate.Attrs() over the entire attribute block.
// For an MP family it therefore carries every NLRI of the originating UPDATE,
// not just this route's, so any consumer rebuilding a single-route UPDATE must
// strip types 14/15 and re-synthesize MP_REACH (see the reactor's relay_payload.go).
// This comment previously claimed the opposite. The correction came from
// assumption A-1 of spec-fixit-bgp-egress-rail-divergence, closed 2026-08-14.
//
// NHopHex is the WHOLE next-hop field as the source framed it, not a decoded
// address. A family whose next hop arrives in MP_REACH_NLRI stores the Network
// Address of Next Hop field verbatim (mpReachNextHopHexFromUpdate and
// mpReachNextHopHex, nlri_hex.go).
// RFC 2545 Section 3 form 2 therefore stores 32 octets. Those are a global
// address followed by a link-local one.
//
// A VPN family stores the Route Distinguisher with the address. Only a family
// that carries its next hop in the legacy NEXT_HOP attribute stores one 4- or
// 16-octet address. A consumer that decodes this field as a single IP is wrong
// for every other case.
//
// NLRIHex is the individual NLRI wire bytes in hex.
// Sequence numbers are tracked by the seqmap, not stored in RawRoute.
type RawRoute struct {
	Family  family.Family // Address family (e.g. family.IPv4Unicast)
	AttrHex string        // Raw path attributes hex from format=full
	NHopHex string        // Whole next-hop field as wire hex, 4 to 32 octets -- see above
	NLRIHex string        // Individual NLRI wire bytes hex

	// PathID is the RFC 7911 Path Identifier the source session used, and
	// NLRIFraming says how NLRIHex is framed. Both travel to the engine on
	// rpc.StoredRoute, which is where their contract lives.
	//
	// The pair exists because NLRIHex alone cannot say whether a path identifier
	// is present: RFC 7911 Section 3 makes the framing a property of the session.
	// A zero PathID is a legal identifier, so the marker carries presence and the
	// value carries the identifier.
	PathID      uint32
	NLRIFraming rpc.NLRIFraming
	// HasPathID records that the source session negotiated ADD-PATH for this
	// family, so PathID is an identifier the route carries, zero included.
	// NLRIFramingPrefixOnly cannot say it: a session without ADD-PATH also
	// stores PathID 0 that way.
	HasPathID bool

	ValidationState       uint8  // RPKI validation state (0=NotValidated, 1=Valid, 2=NotFound, 3=Invalid)
	retainedForValidation bool   // Original GR lifetime, never acceptance.
	Ineligible            bool   // Retained by validation, excluded from selection and replay.
	ImportFiltered        bool   // RFC 7947 Section 2.1: denied on ingress, retained pre-policy, never selected or replayed.
	FilterStep            string // Denying ingress step name when ImportFiltered is true.

	// MsgID is the reactor's MessageID of the UPDATE this route arrived in
	// (reactor.nextMsgID, a process-global monotonic counter stamped on every
	// RawMessage). It is NOT this plugin's own seqCounter: seqCounter orders
	// this plugin's stores, whereas MsgID is the ONE quantity bgp-rs and
	// bgp-adj-rib-in both observe for the same route, which is what lets the
	// peer-up cut be expressed identically on both sides. See buildReplayRoutes'
	// maxMsgID bound and rs PeerState.ForwardFrom.
	//
	// Zero means the producer supplied no generation. Validation decisions with
	// MsgID zero apply only to a pending or installed route currently stored;
	// when no route is stored they are dropped without buffering.
	MsgID uint64
	// SourcePolicyEpoch remains the epoch captured when these bytes arrived.
	// Zero is unrecorded, not permission to load the source's current epoch.
	SourcePolicyEpoch uint64
	// SourceOwner is the original authenticated Peer, independent of its
	// address and a replacement Session. Zero is unrecorded provenance.
	SourceOwner uint64
	// SourceReceipt is the unchanged receipt carried by the original UPDATE.
	// Keeping it acquires no engine lease and grants no output permission.
	SourceReceipt uint64
	// ConnectionID stays with these original bytes through pending and installed state.
	ConnectionID uint64
}

// AdjRIBInManager implements the Adj-RIB-In plugin.
// Stores received routes as raw hex for fast replay via relay-stored-route.
type AdjRIBInManager struct {
	plugin *sdk.Plugin
	issues *issuequeue.Queue

	// ribIn stores routes received FROM peers.
	// (original owner, diagnostic address) → native compactRouteKey → RawRoute.
	// Address selectors aggregate these stores deliberately; they convey no
	// authority over another owner at the same address.
	ribIn map[receivedPeer]*seqmap.Map[compactRouteKey, *RawRoute]

	// filteredByPeer tracks the current import-filtered route count per peer
	// address for the ze_adjribin_routes_filtered gauge. Protected by mu.
	filteredByPeer map[netip.Addr]int

	// peerUp tracks which peers are currently up.
	peerUp map[netip.Addr]bool

	// peerRIBFromDisable and peerRIBToDisable track address-level bus rib facts
	// derived from active sessions (and observational owner-0 sessions).
	// Protected by mu.
	peerRIBFromDisable map[netip.Addr]bool
	peerRIBToDisable   map[netip.Addr]bool

	// seqCounter is the monotonic sequence counter for incremental replay.
	seqCounter uint64

	// pending stores routes awaiting RPKI validation.
	pending map[compactPendingKey]*pendingRoute

	// earlyDecisions buffers versioned RPKI decisions (non-zero MsgID) that
	// arrived before the route.
	earlyDecisions map[compactPendingKey]*earlyDecision

	// droppedValidationDecisions counts unversioned (MsgID == 0) validation
	// decisions dropped because no pending or installed route existed for their
	// key. Guarded by mu.
	droppedValidationDecisions uint64

	// validationEnabled is set by "request bgp adj-rib-in enable-validation".
	// When true, received routes are stored as pending instead of installed.
	validationEnabled bool
	validationPeers   map[validationPeerKey]validationPeer

	// validationTimeout is the fail-open timeout for pending routes.
	// Zero means use defaultValidationTimeout (30s).
	validationTimeout time.Duration

	// validationChanges is drained outside mu so selection can query the store.
	// After a failed hand-off validationOwed coalesces pending keys; no retry
	// worker exists. An explicit command MUST flush them before success.
	validationChanges []ribevents.ValidationRoute
	validationOwed    map[ribevents.ValidationRoute]struct{}
	// validationEmitMu orders complete emissions without holding mu across the
	// event bus. validationEmitErr pauses background hand-offs after a failure;
	// only an explicit command may attempt the retained obligations again.
	validationEmitMu  sync.Mutex
	validationEmitErr error
	// mutationMu serializes store mutations through publication and live removal.
	// Queries take only mu, so subscribers can query during publication.
	mutationMu sync.Mutex
	// replayGuard joins self-owned replay snapshots through their actual relay.
	// It never protects engine I/O with the received-store mutation lock.
	replayGuard sync.RWMutex
	// terminal is protected by mu; nil leaves debt settlement to admission,
	// errReceiveStoreRemoved records successful removal, and every other error
	// records terminal failure.
	terminal error
	// emitValidation hands a drained batch to the subscribers: the SDK
	// emit-event in a running plugin (emitValidationEvent). Nil emits nothing,
	// so a test manager with no engine notes no change.
	emitValidation func([]ribevents.ValidationRoute) error
	// announceGate tells every process that reads ribevents.RouteEligible
	// the gate's state (emitValidationGateEvent in a running plugin), so a
	// process this store's lookup cannot reach fails closed rather than
	// answering every route eligible. Nil announces nothing: a test manager
	// with no engine has no other process to tell.
	announceGate func(ribevents.ValidationGateState) error
	// validationGate is set, under mu, once validation is enabled and this
	// store's eligibility lookup is reachable: registered with ribevents in the
	// daemon, or served through eligibilityCommand to every other process
	// (announcedGateCommand names it). Only then does the forward path and
	// selection consult this store, so only then can a store change alter a
	// verdict anyone read. It stays set after disable-validation: the lookup
	// does too.
	validationGate bool

	// sourcePolicy holds each source's source-policy transaction and its undo
	// pins, and policyDenied the epoch at or below which an applied denial makes
	// the source's routes ineligible (source_policy.go). Both under mu; both
	// dropped with the source's routes when its session ends.
	sourcePolicy map[uint64]*sourcePolicyTxn
	policyDenied map[uint64]uint64
	// sourceLive holds captured physical facts for established original owners.
	// It contains current owners only; DOWN removes a row, with no history.
	sourceLive map[uint64]sourceLive

	// retentionVerdicts records only attached original UP-to-DOWN lifetimes.
	retentionVerdicts retention.Ledger
	mu                sync.RWMutex

	// keyScratch is where routeKeyFromNLRI decodes a route identity, guarded by
	// mu. A local array escapes through the family's key function, per NLRI.
	keyScratch [nlrisplit.PrefixKeyScratchSize]byte

	// nlriKeyWarned rate-limits complex NLRI key derivation warnings per
	// (peer, family, operation), bounded to nlriKeyWarnMax entries and pruned
	// on peer down and peer removal. Guarded by mu.
	nlriKeyWarned map[nlriKeyWarnKey]time.Time

	// Runtime doctor health records, all guarded by mu.
	nlriSplitFailures  map[receivedPeer]*nlriSplitFailure
	validationTimeouts map[receivedPeer]*validationTimeoutRecord
	gateFailures       [gateFailureCount]gateFailure
	replayFailures     map[receivedPeer]replayFailureRecord
	sessionReadyOwed   map[receivedPeer]sessionReadyFailure

	// nowFn overrides time.Now in unit tests for deterministic window checks.
	nowFn func() time.Time
	// dispatchSessionReady overrides plugin.DispatchCommand in unit tests.
	dispatchSessionReady func(ctx context.Context, command string) error

	// routeRelayer, if set, overrides the engine relay call for replay delivery.
	// Used in tests to verify peer-up triggers replay without an engine.
	//
	// It returns what the engine call returns, so a test can drive replayCommand's
	// statusError path. Returning nothing left that path undrivable: the only way
	// to a relay failure was the closed connection newTestManager's SDK plugin
	// already carries, which every test using this seam exists to avoid.
	routeRelayer func(destination string, routes []rpc.StoredRoute) error

	// replayOwned is set when another plugin owns peer-up replay (bgp-rs or bgp-rr). While
	// set, this plugin does NOT self-replay on peer-up -- except for a peer the
	// owner takes no delivery of, which the engine states on the state event
	// itself and replayDrivenElsewhere (rib_claims.go) reads. The flag is
	// daemon-wide because a claim is; the exception is per-peer because delivery
	// is.
	//
	// Both used to fire. bgp-rs does NOT withhold a replaying peer from its
	// forward targets (rs/server_forward.go selectForwardTargets keys on peer.Up
	// alone -- deliberate: a duplicate UPDATE is idempotent at the receiver,
	// while excluding a replaying peer loses routes when peers connect together),
	// so with both running, a route learned just before a peer established went
	// out twice: once from this plugin's self-replay and once from bgp-rs.
	// Standing down leaves exactly one replay owner.
	//
	// It is set from TWO places, and only the first is ordered:
	//
	//  1. applyStartupClaims, from the Stage-2 configure callback. The engine
	//     delivers the set of exclusive roles claimed by the plugins in the
	//     startup set, and Stage 2 completes before this plugin sends Stage 5
	//     ready -- so before the engine starts peers. This is the path that
	//     makes the FIRST peer-up safe; it has no timing window.
	//  2. claimReplayCommand, dispatched by a bgp-rs that joined after this
	//     plugin was configured (mid-life auto-load or respawn). A late-join
	//     corrective only.
	//
	// With no replay role claimant the flag stays false, and
	// self-replay remains the only path. That is also the fail-closed answer
	// when ownership cannot be determined at all: a duplicate BGP UPDATE is
	// idempotent at the receiver, whereas standing down for an owner that never
	// replays loses routes outright (ai/rules/evidence.md).
	replayOwned atomic.Bool

	// ingestedMsgID is the INGEST POSITION: the newest reactor MessageID taken
	// delivery of, the counterpart of bgp-rs's seenMsgID over the same stream.
	// A peer-up cut promises the replay carries everything at or below it, and
	// this is what lets the caller CHECK that instead of assuming it -- bgp-rs
	// runs on its own delivery goroutine (plugin/process/delivery.go, one
	// eventChan per Process) and routinely gets there first.
	//
	// CAS max, published after the store mutex is released
	// (handleReceivedStructured), so observing N means every route through N is
	// visible to a subsequent replay.
	ingestedMsgID atomic.Uint64

	// ingestTracked carries PRESENCE separately from ingestedMsgID's VALUE, for
	// the reason replayCut does (replay_cut.go): position 0 is the real answer
	// "nothing ingested yet", and it is exactly the losing case, so it must not
	// double as "no signal".
	//
	// True only on the structured (in-process) path, the only one that notes
	// its ingest position (noteIngested). Forked ingest stores each route's
	// message ID from the JSON event (handleReceived, event.GetMsgID), so the
	// eligibility query's msgID match holds there too; it notes no position,
	// so its replay is unbounded. Set before any event.
	ingestTracked bool
}

// newSeqMap creates a new seqmap for route storage.
func newSeqMap() *seqmap.Map[compactRouteKey, *RawRoute] {
	return seqmap.New[compactRouteKey, *RawRoute]()
}

// commandDecls names the commands this plugin serves and states what each
// answer holds, so the engine publishes the operators a command supports and
// refuses the ones it cannot before the command is dispatched
// (pkg/plugin/rpc/types.go, CommandDecl).
//
// The `request bgp adj-rib-in` verbs declare no shape. Each answers a report of
// what it did rather than a data set, and they are outside the population this
// spec measured, so they keep the derived-at-apply-time behavior every
// undeclared command has.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:        prePolicyCommand,
			ShortHelp:   "Show original received routes and the state of their capture.",
			Description: "Displays paths retained before import policies accept, edit or reject them. Configure bgp pre-policy-rib to retain a peer and family. A partial capture shows the paths held and names the missing coverage.",
			Shape:       "tab",
		},
		{
			Name:      "show bgp adj-rib-in status",
			ShortHelp: "Show whether the Adj-RIB-In runs, its total route count, and the count for each peer.",
			// status (rib_commands.go) writes "running", "total-routes",
			// "filtered-routes", "validation-decisions-dropped", and "peers".
			// "peers" maps a peer address to a route COUNT, and rowSet
			// (internal/component/command/answer_shape.go) reads a map as rows
			// only when every value is an object, so a scalar leaves this answer
			// one document.
			Shape: "doc",
		},
		{
			Name:      "show bgp adj-rib-in",
			ShortHelp: "Show the routes held for each peer, with the wire bytes and validation state of each.",
			// show (rib_commands.go) writes {"adj-rib-in": {<peer>: [route,
			// ...]}}. That inner map is rows keyed by peer address, and each
			// row is that peer's routes. rowSet
			// (internal/component/command/answer_shape.go) reads an identity
			// map whose values share one shape, so a row is a list here and an
			// object under `show bgp peer list`. `| first 1` therefore answers
			// one peer's routes, under the peer address the answer already
			// carries, and `| count` answers the number of peers.
			//
			// No column order goes with it. A column name orders the keys of a
			// ROW, and a row here is a list whose keys sit one level below it.
			Shape: "map",
		},
		{
			Name:      "request bgp adj-rib-in replay",
			ShortHelp: "Replay the stored routes of every other peer to one target peer.",
		},
		// Plugin-to-plugin plumbing: the replay owner (bgp-rr, bgp-rs) or the
		// reactor reads the routes a replay owes, page by page, and relays them
		// under the caller's send grant (ribevents.ReplayRoutesCommand).
		{
			Name:        ribevents.ReplayRoutesCommand,
			ShortHelp:   "Answer one page of stored routes for one target peer, optionally scoped to one address family.",
			Description: "Returns one bounded ReplayPage for a target peer: legacy sequence pages (<peer> <from-index> [<max-msg-id>]), the source-progress projection (<peer> 0 source-progress <json>), or family-scoped tuple pages (<peer> 0|<msg-id>:<store-sequence> [<max-msg-id>] family <afi/safi>).",
			Args:        []string{"<peer>", "<cursor>", "[<max-msg-id>]", "[family <afi/safi>]"},
			Hidden:      true,
			Failures:    replayRoutesFailureDecls(),
		},
		// Plugin-to-plugin plumbing: bgp-rr and bgp-rs read one source path's
		// state after its validation changed and relay it under their own send
		// grant (ribevents.ReplayPathCommand).
		{
			Name:      ribevents.ReplayPathCommand,
			ShortHelp: "Answer one source path's current state for one target after validation changes.",
			Hidden:    true,
		},
		// Plugin-to-plugin plumbing: a process that cannot read this
		// store's eligibility lookup in memory (the daemon's forward path and
		// a RIB, while this store runs forked) asks it here, the command the
		// validation-gate announcement names (ribevents.EligibilityRequest).
		{
			Name:      eligibilityCommand,
			ShortHelp: "Answer whether each named received path is eligible for selection and advertisement.",
			Hidden:    true,
		},
		// Plugin-to-plugin plumbing, not an operator verb: bgp-rs claims
		// peer-up replay ownership with this at startup.
		{
			Name:      "request bgp adj-rib-in claim-replay",
			ShortHelp: "Take peer-up replay ownership, which stands the Adj-RIB-In's own replay down.",
			Hidden:    true,
		},
		{
			Name:      "request bgp adj-rib-in enable-validation",
			ShortHelp: "Turn the validation gate on, so each new route waits in the pending state.",
		},
		{
			Name:      "request bgp adj-rib-in disable-validation",
			ShortHelp: "Remove RPKI gating without changing independent route authorization.",
		},
		{
			Name:      "request bgp adj-rib-in accept-routes",
			ShortHelp: "Install one pending route under the validation state given.",
		},
		{
			Name:      "request bgp adj-rib-in reject-routes",
			ShortHelp: "Discard one pending route and do not install it.",
		},
		{
			Name:      rpc.BatchValidateCommand,
			ShortHelp: "Apply up to 256 validation decisions in one call.",
		},
		{
			Name:      "request bgp adj-rib-in revalidate",
			ShortHelp: "Answer the installed routes of one prefix, so a validator can validate them again.",
		},
	}
}

// runAdjRIBInPlugin runs the Adj-RIB-In plugin using the SDK RPC protocol.
func runAdjRIBInPlugin(conn net.Conn) int {
	logger().Debug("adj-rib-in plugin starting")

	p := sdk.NewWithConn("bgp-adj-rib-in", conn)
	defer func() { _ = p.Close() }()

	r := &AdjRIBInManager{
		plugin:         p,
		ribIn:          make(map[receivedPeer]*seqmap.Map[compactRouteKey, *RawRoute]),
		peerUp:         make(map[netip.Addr]bool),
		pending:        make(map[compactPendingKey]*pendingRoute),
		earlyDecisions: make(map[compactPendingKey]*earlyDecision),
		// Only the in-process path carries a reactor MessageID, so only there is
		// an ingest position meaningful. Resolved here, before Stage 2, so no
		// event can observe it unset.
		ingestTracked: p.IsInternal(),
	}
	r.emitValidation = r.emitValidationEvent
	r.announceGate = r.emitValidationGateEvent
	p.OnBye(r.removeValidationOwner)

	inputs := &prePolicyRuntime{bus: registry.GetEventBus()}
	var (
		initialized              bool
		issues                   *issuequeue.Queue
		releaseGateDispatch      func()
		stopScanner              func()
		registeredBatchValidator bool
	)
	defer func() {
		if !initialized {
			return
		}
		if stopScanner != nil {
			stopScanner()
		}
		if registeredBatchValidator {
			rpc.RegisterBatchValidator(nil)
		}
		_ = inputs.install(prePolicyConfig{})
		if releaseGateDispatch != nil {
			releaseGateDispatch()
		}
		r.releaseValidationOwner()
		if issues != nil {
			issues.Stop()
		}
	}()

	ensureStarted := func() {
		if initialized {
			return
		}
		initialized = true
		issues = issuequeue.Start(p)
		r.issues = issues
		// A store that does not share the selecting RIB's process reads its
		// FlowSpec lookup through the command the flowspec-gate announcement
		// names (ribevents.NoteFlowSpecGate asks it through this dispatch).
		releaseGateDispatch = ribevents.RegisterGateDispatch(func(ctx context.Context, command string, args ...string) (string, json.RawMessage, error) {
			return p.DispatchCommandArgs(ctx, command, args, "")
		})
		// Start the timeout scanner for pending validation routes (fail-open).
		stopCh := make(chan struct{})
		scannerDone := r.startTimeoutScanner(stopCh)
		stopScanner = sync.OnceFunc(func() {
			close(stopCh)
			<-scannerDone
		})
		// Register typed batch-validate handler for DirectBridge fast path.
		rpc.RegisterBatchValidator(r.handleBatchValidateTyped)
		registeredBatchValidator = true
	}

	// Structured event handler for DirectBridge delivery.
	// State events use metadata fields directly. UPDATE events are dispatched
	// to the appropriate handler based on EventType.
	// RFC 8212 Section 3: the source-policy lifecycle (source_policy.go).
	p.OnSourcePolicy(r.handleSourcePolicy)

	p.OnStructuredEvent(func(events []any) error {
		for _, event := range events {
			se, ok := event.(*rpc.StructuredEvent)
			if !ok || se.PeerAddress == "" {
				continue
			}
			switch se.EventType {
			case rpc.EventKindState:
				r.handleStructuredState(se)
			case rpc.EventKindUpdate, rpc.EventKindUpdateFiltered:
				r.handleReceivedStructured(se)
			case rpc.EventKindUnspecified, rpc.EventKindOpen, rpc.EventKindNotification,
				rpc.EventKindKeepalive, rpc.EventKindRefresh, rpc.EventKindEOR,
				rpc.EventKindBoRR, rpc.EventKindEoRR, rpc.EventKindSent,
				rpc.EventKindNegotiated, rpc.EventKindUpdatePrePolicyOut, rpc.EventKindCount:
				// These events do not change Adj-RIB-In.
			default:
				// The plugin event set is open; unknown events do not change Adj-RIB-In.
			}
		}
		return nil
	})

	// Fallback: JSON event handler for non-DirectBridge delivery.
	p.OnEvent(func(jsonStr string) error {
		if matched, err := r.handleRetainedValidationEvent(jsonStr); matched {
			return err
		}
		if r.handleGateEvent(jsonStr) {
			return nil
		}
		event, err := bgp.ParseEvent([]byte(jsonStr))
		if err != nil {
			logger().Warn("parse error", "code", diagnostic.CodeDoctorInternalDefect, "error", err, "line", jsonStr[:min(100, len(jsonStr))])
			r.reportInternalDefect("event-parse", "failed to parse BGP event JSON", err)
			return nil
		}
		r.dispatch(event)
		return nil
	})

	inputConfig := sdk.NewConfigTx(prePolicyConfig{}, parsePrePolicyConfig, inputs.install)
	inputConfig.Register(p)
	p.OnExecuteCommand(func(serial, command string, args []string, peer string, pipes []sdk.PipeOperation) (string, any, error) {
		if command == prePolicyCommand {
			if len(args) != 0 {
				return statusError, nil, opererr.New(
					"show bgp adj-rib-in pre-policy does not take positional arguments",
					"peer, family, and exact filters belong after a pipe",
					"ze show bgp adj-rib-in pre-policy | peer <peer> | family <afi/safi>",
				)
			}
			result, err := inputs.store.show(peer, pipes)
			if err != nil {
				return statusError, nil, err
			}
			return statusDone, result, nil
		}
		return r.handleCommand(command, args, peer)
	})

	// Stage 2. Resolve peer-up replay ownership here -- strictly before the
	// engine starts peers -- rather than from a runtime callback that races
	// session establishment. See applyStartupClaims.
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		ensureStarted()
		if err := inputConfig.Configure(sections); err != nil {
			return err
		}
		r.applyStartupClaims(p.ClaimActive)
		return nil
	})

	// Event subscriptions come from Stage 1 Receives (adjRIBInBusReceives in
	// register.go), including received update, received update-filtered
	// (RFC 7947 Section 2.1), state, ribevents, and retention. Request
	// format=full (raw hex bytes) and enveloped delivery so handleGateEvent
	// distinguishes non-BGP events from BGP events.
	p.SetEventFormat("full")
	p.SetEnvelope(true)
	// Once the subscriptions are live, ask the RIB to announce its
	// flowspec-gate again, in case it announced before this store subscribed.
	p.OnStarted(r.askGateOwners)
	p.OnDoctorCheck(r.doctorCheck)

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:         []string{prePolicyConfigRoot},
		SignalsSessionReady: true,
		Commands:            commandDecls(),
		Sends:               adjRIBInBusSends(),
		Receives:            adjRIBInBusReceives(),
		DoctorChecks:        adjRIBInDoctorDeclarations(),
		FailurePolicy:       rpc.FailureFatal,
	})
	// Run drains SDK callbacks, but the scanner owns its own publication. Join
	// it without a store lock before reading its cause or releasing the lookup.
	if stopScanner != nil {
		stopScanner()
	}
	err = errors.Join(err, r.validationFailure())
	if err != nil {
		logger().Error("adj-rib-in plugin failed", "error", err)
		return 1
	}

	return 0
}

// parsePeerAddress converts a peer address string to netip.Addr at the
// event / command boundary. The engine produces canonical netip.Addr.String()
// values, so a failure means a malformed producer or operator input; the
// caller must log or return the error and stop (fail closed, never a
// zero-Addr map key).
func parsePeerAddress(peerAddr string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(peerAddr)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("adj-rib-in: invalid peer address %q: %w (expected an IP address)", peerAddr, err)
	}
	return addr, nil
}

// handleReceivedStructured processes received UPDATE events from StructuredEvent wire types.
// Walks wire bytes directly, skipping the bgp.Event intermediary: NLRIIterator for
// the plain prefix families, the family's registered splitter and route key for
// every other (rib_complex.go). The legacy handleReceived path is preserved for
// external text/JSON plugins.
func (r *AdjRIBInManager) handleReceivedStructured(se *rpc.StructuredEvent) {
	if err := r.admitMutation(false); err != nil {
		return
	}
	defer r.mutationMu.Unlock()
	msg, ok := se.RawMessage.(*bgptypes.RawMessage)
	if !ok || msg == nil {
		return
	}

	// Unconditional, because bgp-rs advances its cut on exactly this event and is
	// equally unconditional (rs/server.go dispatchStructured). An UPDATE skipped
	// below for an empty WireUpdate or an unparseable peer still moved that cut,
	// so recording the position only where a route is stored would leave the
	// caller waiting for a position that never arrives. Deferred, so it publishes
	// after this UPDATE's routes are visible.
	defer r.noteIngested(msg.MessageID)

	if msg.WireUpdate == nil {
		return
	}

	if se.PeerAddress == "" {
		return
	}
	peerAddr, err := parsePeerAddress(se.PeerAddress)
	if err != nil {
		logger().Warn("received structured event dropped", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		r.reportInternalDefect("received-structured/"+se.PeerAddress, "received structured event dropped due to invalid peer address", err)
		return
	}

	defer r.noteSourceProcessed(peerAddr, se.PeerOwner, se.ConnectionID, msg.MessageID)
	wu := msg.WireUpdate
	ctx := bgpctx.Registry.Get(wu.SourceCtxID())

	// Hex-encode attributes once per UPDATE (shared across all NLRIs).
	var attrHex string
	if msg.AttrsWire != nil {
		if packed := msg.AttrsWire.Packed(); len(packed) > 0 {
			attrHex = hex.EncodeToString(packed)
		}
	}

	source := receivedPeerOf(peerAddr, se.PeerOwner, se.ConnectionID)
	r.mu.Lock()
	defer r.unlockValidation()
	if r.sourceRIBToDisabledLocked(source, se.ConnectionID) {
		return
	}
	defer r.rememberValidationPeer(source, se.ConnectionID, validationPeer{
		Name: se.PeerName, Group: se.PeerGroup, ASN: se.PeerAS, LocalAS: se.LocalAS,
	})

	// WITHDRAWALS RUN FIRST, AND THE ORDER IS LOAD-BEARING.
	//
	// RFC 4271 Section 4.3: a speaker MUST be able to process an UPDATE naming the same
	// prefix in WITHDRAWN ROUTES and NLRI, and SHOULD treat it as though WITHDRAWN did
	// not name the prefix (RFC4271-4.3-5, RFC4271-4.3-7). Removing before inserting is
	// what makes the announce win; inserting first left the prefix absent.
	//
	// This view backs `show bgp peer ... rib` and BMP. It must not disagree with the RIB
	// plugin about the same event, which is what the old ordering caused once
	// internal/component/bgp/plugins/rib was fixed and this was not.

	// IPv4 unicast withdrawals (body Withdrawn section).
	if wdData, err := wu.Withdrawn(); err == nil && len(wdData) > 0 {
		fam := family.IPv4Unicast
		addPath := ctx != nil && ctx.AddPath(fam)
		r.removeStructuredNLRIs(source, fam, wdData, addPath, se.ConnectionID, msg.MessageID)
	}

	// MP_UNREACH_NLRI withdrawals.
	if mpUnreach, err := wu.MPUnreach(); err == nil && mpUnreach != nil {
		fam := mpUnreach.Family()
		wdBytes := mpUnreach.WithdrawnBytes()
		if len(wdBytes) > 0 {
			addPath := ctx != nil && ctx.AddPath(fam)
			if isSimplePrefixFamily(fam) {
				r.removeStructuredNLRIs(source, fam, wdBytes, addPath, se.ConnectionID, msg.MessageID)
			} else {
				r.removeComplexNLRIs(source, fam, wdBytes, addPath, se.ConnectionID, msg.MessageID)
			}
		}
	}

	importFiltered := se.EventType == rpc.EventKindUpdateFiltered
	filterStep := ""
	if importFiltered {
		filterStep = msg.FilterStep
	}

	// IPv4 unicast announces (body NLRI section).
	if nlriData, err := wu.NLRI(); err == nil && len(nlriData) > 0 {
		fam := family.IPv4Unicast
		addPath := ctx != nil && ctx.AddPath(fam)
		nhopHex := nhopHexFromWireAttr(msg.AttrsWire)
		r.installStructuredNLRIsWithFilter(source, fam, nlriData, addPath, attrHex, nhopHex, msg.MessageID, msg.SourcePolicyEpoch, se.PeerOwner, se.ConnectionID, msg.SourceReceipt, importFiltered, filterStep)
	}

	// MP_REACH_NLRI announces.
	if mpReach, err := wu.MPReach(); err == nil && mpReach != nil {
		fam := mpReach.Family()
		nlriBytes := mpReach.NLRIBytes()
		if len(nlriBytes) > 0 {
			addPath := ctx != nil && ctx.AddPath(fam)
			// The WHOLE next-hop field, not a decoded address. RFC 2545 Section 3
			// lets an IPv6 next hop be a global address followed by a link-local
			// one, and MPReachWire.NextHop keeps only the global half.
			//
			// The relay re-advertises a stored route, and the live forward rail
			// relays the source's own bytes. So 16 stored octets for a 32-octet
			// field put the two rails on different wire, and cost an on-link peer
			// the link-local next hop it needs (RFC2545-3-1, RFC2545-3-2).
			nhopHex := hex.EncodeToString(mpReach.NextHopBytes())
			if isSimplePrefixFamily(fam) {
				r.installStructuredNLRIsWithFilter(source, fam, nlriBytes, addPath, attrHex, nhopHex, msg.MessageID, msg.SourcePolicyEpoch, se.PeerOwner, se.ConnectionID, msg.SourceReceipt, importFiltered, filterStep)
			} else {
				// Every other family: split and key each NLRI with the family's
				// registered codec (rib_complex.go).
				r.installComplexNLRIsWithFilter(source, fam, nlriBytes, addPath, attrHex, nhopHex, msg.MessageID, msg.SourcePolicyEpoch, se.PeerOwner, se.ConnectionID, msg.SourceReceipt, importFiltered, filterStep)
			}
		}
	}
}

// installStructuredNLRIs walks simple-prefix wire bytes and installs accepted routes.
// Caller must hold r.mu.
func (r *AdjRIBInManager) installStructuredNLRIs(peerAddr receivedPeer, fam family.Family, data []byte, addPath bool, attrHex, nhopHex string, msgID, sourcePolicyEpoch, sourceOwner, connectionID, sourceReceipt uint64) {
	r.installStructuredNLRIsWithFilter(peerAddr, fam, data, addPath, attrHex, nhopHex, msgID, sourcePolicyEpoch, sourceOwner, connectionID, sourceReceipt, false, "")
}

// installStructuredNLRIsWithFilter walks simple-prefix wire bytes and installs routes,
// marking them import-filtered when received over the filtered-update rail.
// Caller must hold r.mu.
func (r *AdjRIBInManager) installStructuredNLRIsWithFilter(peerAddr receivedPeer, fam family.Family, data []byte, addPath bool, attrHex, nhopHex string, msgID, sourcePolicyEpoch, sourceOwner, connectionID, sourceReceipt uint64, importFiltered bool, filterStep string) {
	if attrHex == "" || nhopHex == "" {
		return
	}
	iter := nlri.NewNLRIIterator(data, addPath)
	for {
		wirePrefix, pathID, ok := iter.Next()
		if !ok {
			break
		}
		pfx, valid := nlri.WirePrefixToKey(wirePrefix, fam)
		if !valid {
			continue
		}
		rk := routeKeyFromWire(fam, pfx, pathID)
		if !r.receiveCurrentLocked(peerAddr, rk, connectionID, msgID) {
			continue
		}
		// wirePrefix starts AFTER the path identifier: nlri.NLRIIterator.Next
		// consumes those four octets, so the stored bytes are prefix-only and the
		// identifier survives in PathID (RFC 7911 Section 3).
		nlriHex := hex.EncodeToString(wirePrefix)

		route := &RawRoute{
			Family:            fam,
			AttrHex:           attrHex,
			NHopHex:           nhopHex,
			NLRIHex:           nlriHex,
			PathID:            pathID,
			NLRIFraming:       rpc.NLRIFramingPrefixOnly,
			HasPathID:         addPath,
			ImportFiltered:    importFiltered,
			FilterStep:        filterStep,
			MsgID:             msgID,
			SourcePolicyEpoch: sourcePolicyEpoch,
			SourceOwner:       sourceOwner,
			SourceReceipt:     sourceReceipt,
			ConnectionID:      connectionID,
		}

		if !importFiltered && r.validationEnabled && isSimplePrefixFamily(fam) {
			r.removeInstalled(peerAddr, rk)
			pr := &pendingRoute{
				peerAddr:   peerAddr,
				family:     fam,
				prefix:     pfx.String(),
				routeKey:   rk,
				route:      route,
				receivedAt: r.now(),
				state:      ValidationPending,
			}
			if !r.applyEarlyDecision(peerAddr, rk, pr) {
				pKey := pendingKey(peerAddr, rk)
				r.pending[pKey] = pr
				// Pending membership is visible before it becomes eligible.
				r.noteValidationChange(peerAddr, rk)
			}
		} else {
			if importFiltered {
				r.removePending(peerAddr, rk)
			}
			r.putInstalledRouteLocked(peerAddr, rk, route)
			// The registered lookup still fences received generations when
			// RPKI is disabled. Wake selection if it saw this UPDATE first.
			r.noteValidationChange(peerAddr, rk)
		}
	}
}

// removeStructuredNLRIs walks simple-prefix wire bytes and removes routes.
// Caller must hold r.mu.
func (r *AdjRIBInManager) removeStructuredNLRIs(peerAddr receivedPeer, fam family.Family, data []byte, addPath bool, connectionID, msgID uint64) {
	iter := nlri.NewNLRIIterator(data, addPath)
	for {
		wirePrefix, pathID, ok := iter.Next()
		if !ok {
			break
		}
		pfx, valid := nlri.WirePrefixToKey(wirePrefix, fam)
		if !valid {
			continue
		}
		rk := routeKeyFromWire(fam, pfx, pathID)
		r.removeReceivedLocked(peerAddr, rk, connectionID, msgID)
	}
}

// handleStructuredState processes a structured state event from DirectBridge.
func (r *AdjRIBInManager) handleStructuredState(se *rpc.StructuredEvent) {
	if se.PeerAddress == "" {
		return
	}
	peerAddr, err := parsePeerAddress(se.PeerAddress)
	if err != nil {
		logger().Warn("state structured event dropped", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		r.reportInternalDefect("state-structured/"+se.PeerAddress, "state structured event dropped due to invalid peer address", err)
		return
	}

	state := se.State
	if state != rpc.SessionStateUp && state != rpc.SessionStateDown {
		logger().Debug("ignoring unknown peer state", "peer", peerAddr, "state", state)
		return
	}

	if state == rpc.SessionStateDown {
		if se.Reason == rpc.ReasonPeerRemoved {
			r.endSourceOwner(se.PeerOwner)
			return
		}
	}
	r.replayGuard.RLock()
	defer r.replayGuard.RUnlock()

	isUp := state == rpc.SessionStateUp
	initialReplay := se.InitialReplay

	if !r.recordPeerStateWithFacts(peerAddr, isUp, se.PeerOwner, se.ConnectionID, peerBusFacts{
		ribFromDisable: se.RIBFromDisable,
		ribToDisable:   se.RIBToDisable,
	}) {
		return
	}

	if !isUp {
		return
	}
	if se.Reason == rpc.ReasonAttached {
		// handleState's reason: no replay on an attached up.
		return
	}
	peer := receivedPeerOf(peerAddr, se.PeerOwner, se.ConnectionID)
	// RFC 4271 Section 9.1.3: "A route SHALL NOT be installed in the Adj-Rib-Out
	// unless the destination, and NEXT_HOP described by this route, may be
	// forwarded appropriately by the Routing Table."
	if se.OrdinaryReplayOwned {
		// The ordinary owner replays current selection, including FlowSpec.
		// Received input retained here can be ineligible for local forwarding.
		r.signalSessionReady(peer, se.PeerAddress, initialReplay)
		return
	}
	if se.RIBFromDisable {
		// The peer's compiled bus rib block says `from disable`: replay neither
		// stored routes nor FlowSpec rules, and still report session ready so
		// End-of-RIB is not held.
		r.signalSessionReady(peer, se.PeerAddress, initialReplay)
		return
	}
	if !r.replayDrivenElsewhere(se.UnheldRoles) {
		r.runPeerUpReplay(peer, se.PeerAddress, se.PeerOwner, initialReplay)
	}
	r.signalSessionReady(peer, se.PeerAddress, initialReplay)
}

// runPeerUpReplay replays stored routes and FlowSpec rules to a newly-up peer
// when no other plugin owns peer-up replay for that peer. Runs outside mu and
// mutationMu because relay I/O waits on the engine.
func (r *AdjRIBInManager) runPeerUpReplay(peer receivedPeer, peerAddress string, owner, initialReplay uint64) {
	r.clearReplayFailure(peer)
	// No other plugin drives peer-up replay for THIS peer, so nothing else
	// tracks a cut and nothing else forwards these routes: replay all of them.
	// buildReplayRoutes takes RLock internally; relayRoutesTo does I/O and
	// waits on the engine.
	routes, _ := r.buildReplayRoutes(peer.address, 0, unboundedReplay())
	if err := r.relayRoutesTo(rpc.RelayStoredRouteInput{Destination: peerAddress, DestinationOwner: owner, DestinationSession: initialReplay, Routes: routes}); err != nil {
		r.reportPeerUpReplayFailure(peer, peerAddress, "route replay", len(routes), err)
	}
	if err := r.replayFlowSpecsTo(peer.address, rpc.RelayStoredRouteInput{Destination: peerAddress, DestinationOwner: owner, DestinationSession: initialReplay}); err != nil {
		r.reportPeerUpReplayFailure(peer, peerAddress, "FlowSpec replay", -1, err)
	}
}

// reportPeerUpReplayFailure records a per-peer replay failure for runtime
// doctor checks, raises a transient event through issuequeue, and logs at Error
// under codeDoctorBGPPeerUpReplayIncomplete. Caller MUST NOT hold r.mu.
func (r *AdjRIBInManager) reportPeerUpReplayFailure(peer receivedPeer, peerAddress, kind string, routeCount int, err error) {
	var reasonBuf textbuf.Buffer
	reason := reasonBuf.Reset().Str(kind).Str(" failed: ").Err(err).String()
	r.recordReplayFailure(peer, reason)

	fix := fixClearBGPPeer(peerAddress)
	var msgBuf textbuf.Buffer
	msg := fitReportText(
		msgBuf.Reset().Str("adj-rib-in: peer-up ").Str(reason).
			Str(" for peer ").Str(peerAddress).
			Str("; the peer may be missing routes learned before it came up").String(),
		rpc.ReportMessageMax,
	)
	subject := fitReportText(peerAddress, rpc.ReportSubjectMax)
	reportErr := r.issues.RaiseError(codeDoctorBGPPeerUpReplayIncomplete, subject, msg, fix, func(cbErr error) {
		logger().Warn("adj-rib-in: failed to report peer-up replay failure to daemon",
			"code", codeDoctorBGPPeerUpReplayIncomplete,
			"fix", fix,
			"peer", peerAddress,
			"error", cbErr)
	})
	if routeCount >= 0 {
		logger().Error("peer-up replay failed",
			"code", codeDoctorBGPPeerUpReplayIncomplete,
			"fix", fix,
			"peer", peerAddress,
			"routes", routeCount,
			"error", err,
			issuequeue.Outcome(reportErr))
		return
	}
	logger().Error("FlowSpec peer-up replay failed",
		"code", codeDoctorBGPPeerUpReplayIncomplete,
		"fix", fix,
		"peer", peerAddress,
		"error", err,
		issuequeue.Outcome(reportErr))
}

// signalSessionReady reports completion of this plugin's initial routing update.
// Every peer-up with a token reports, even when replay belongs to another plugin
// or there are no routes. The engine credits only the captured session; readiness
// from a reporter that owns a replay fence releases that fence, not End-of-RIB.
// Callers MUST pass the token captured from the peer-up event, never a current-session lookup.
func (r *AdjRIBInManager) signalSessionReady(peer receivedPeer, peerAddress string, initialReplay uint64) {
	// runAdjRIBInPlugin always builds the manager with its SDK handle, so a nil
	// one means a unit test constructed the manager directly. The sibling replay
	// path needs no such guard: relayRoutes returns before it dereferences the
	// handle when the peer holds no route, which is every such test.
	if r.plugin == nil {
		if r.dispatchSessionReady == nil {
			return
		}
	}
	if initialReplay == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), sessionReadyTimeout)
	defer cancel()
	var tb textbuf.Buffer
	command := tb.Reset().Str("request peer ").Str(peerAddress).Str(" plugin session ready session ").Uint(initialReplay).String()
	if err := r.sendSessionReady(ctx, command); err != nil {
		r.recordSessionReadyFailure(peer, initialReplay, err)
		fix := fixClearBGPPeer(peerAddress)
		var msgBuf textbuf.Buffer
		msg := fitReportText(
			msgBuf.Reset().Str("adj-rib-in: session-ready report for peer ").Str(peerAddress).
				Str(" failed: ").Err(err).
				Str("; the peer's live forwards stay fenced and delayed behind replay").String(),
			rpc.ReportMessageMax,
		)
		subject := fitReportText(peerAddress, rpc.ReportSubjectMax)
		reportErr := r.issues.RaiseError(codeDoctorBGPSessionReadyFailed, subject, msg, fix, func(cbErr error) {
			logger().Warn("adj-rib-in: failed to report session-ready failure to daemon",
				"code", codeDoctorBGPSessionReadyFailed,
				"fix", fix,
				"peer", peerAddress,
				"error", cbErr)
		})
		logger().Warn("plugin session ready failed",
			"code", codeDoctorBGPSessionReadyFailed,
			"fix", fix,
			"peer", peerAddress,
			"session", initialReplay,
			"error", err,
			issuequeue.Outcome(reportErr))
		return
	}
	r.clearSessionReadyFailure(peer)
}

func (r *AdjRIBInManager) sendSessionReady(ctx context.Context, command string) error {
	if r.dispatchSessionReady != nil {
		return r.dispatchSessionReady(ctx, command)
	}
	_, _, err := r.plugin.DispatchCommand(ctx, command)
	return err
}

// dispatch routes an event to the appropriate handler.
func (r *AdjRIBInManager) dispatch(event *bgp.Event) {
	eventType := event.GetEventType()

	switch eventType {
	case rpc.EventKindUpdate, rpc.EventKindUpdateFiltered:
		r.handleReceived(event)
	case rpc.EventKindState:
		r.handleState(event)
	case rpc.EventKindUnspecified, rpc.EventKindOpen, rpc.EventKindNotification,
		rpc.EventKindKeepalive, rpc.EventKindRefresh, rpc.EventKindEOR,
		rpc.EventKindBoRR, rpc.EventKindEoRR, rpc.EventKindSent,
		rpc.EventKindNegotiated, rpc.EventKindUpdatePrePolicyOut, rpc.EventKindCount:
		// These events do not change Adj-RIB-In.
	default:
		// The plugin event set is open; unknown events do not change Adj-RIB-In.
	}
}

// handleReceived processes received UPDATE events from peers.
// Stores routes as raw hex from format=full events.
func (r *AdjRIBInManager) handleReceived(event *bgp.Event) {
	if err := r.admitMutation(false); err != nil {
		return
	}
	defer r.mutationMu.Unlock()
	if event.GetPeerAddress() == "" {
		return
	}
	peerAddr, err := parsePeerAddress(event.GetPeerAddress())
	if err != nil {
		logger().Warn("received event dropped", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		r.reportInternalDefect("received-event/"+event.GetPeerAddress(), "received event dropped due to invalid peer address", err)
		return
	}

	defer r.noteSourceProcessed(peerAddr, event.PeerOwner, event.ConnectionID, event.GetMsgID())
	if len(event.FamilyOps) == 0 {
		return
	}
	peer, err := validationPeerFromEvent(event)
	if err != nil {
		logger().Warn("received event dropped", "code", diagnostic.CodeDoctorInternalDefect, "peer", event.GetPeerAddress(), "error", err)
		r.reportInternalDefect("received-event/"+event.GetPeerAddress(), "received event dropped due to invalid validation peer", err)
		return
	}

	source := receivedPeerOf(peerAddr, event.PeerOwner, event.ConnectionID)
	r.mu.Lock()
	defer r.unlockValidation()
	if r.sourceRIBToDisabledLocked(source, event.ConnectionID) {
		return
	}
	defer r.rememberValidationPeer(source, event.ConnectionID, peer)

	// The event's own next-hop is an address STRING, so it cannot express the
	// two-address form RFC 2545 Section 3 defines for an IPv6 next hop or the
	// RD-framed next hops of VPN families. On real format=full JSON events,
	// raw.attributes strips MP_REACH_NLRI (14), while raw.update carries the
	// headerless BGP UPDATE body with MP_REACH_NLRI verbatim. Read raw.update
	// first, falling back to raw.attributes when an event supplies MP_REACH_NLRI
	// inline there (RFC2545-3-1, RFC2545-3-2).
	importFiltered := event.GetEventType() == rpc.EventKindUpdateFiltered
	filterStep := ""
	if importFiltered {
		filterStep = event.FilterStep
	}
	mpNhopHex, mpFam := mpReachNextHopHexFromUpdate(event.GetRawUpdateBytes())
	if mpNhopHex == "" {
		mpNhopHex, mpFam = mpReachNextHopHex(event.GetRawAttributesHex())
	}

	for fam, ops := range event.FamilyOps {
		// Split raw NLRI hex into individual prefixes for simple families.
		// Native families below use their raw registered splitter instead of
		// these prefix-only entries.
		rawNLRIHex := event.GetRawNLRIHex(fam)
		// RFC 7911 Section 3 prepends four octets to every NLRI when the session
		// negotiated ADD-PATH for this family, so the split cannot find the prefix
		// length without knowing that. The producer sends the flag on the event
		// (format=full, raw.add-path).
		addPath := event.AddPath[fam]
		var splitHexEntries []string
		if rawNLRIHex != "" {
			splitHexEntries = splitRawNLRIHex(rawNLRIHex, fam, addPath)
		}

		if !isSimplePrefixFamily(fam) {
			for _, pass := range [...]routeaction.Action{routeaction.Del, routeaction.Add} {
				for _, op := range ops {
					if op.Action != pass {
						continue
					}
					if op.Action == routeaction.Del {
						withdrawn, err := event.GetRawWithdrawnBytes(fam)
						if err != nil {
							r.warnComplexRawUndecodableLocked(source, fam, err)
							continue
						}
						r.removeComplexNLRIs(source, fam, withdrawn, addPath, event.ConnectionID, event.GetMsgID())
						continue
					}
					nlri, err := event.GetRawNLRIBytes(fam)
					if err != nil {
						r.warnComplexRawUndecodableLocked(source, fam, err)
						continue
					}
					nextHop := nhopToHex(op.NextHop)
					if mpNhopHex != "" {
						if mpFam == fam {
							nextHop = mpNhopHex
						}
					}
					r.installComplexNLRIsWithFilter(source, fam, nlri, addPath, event.GetRawAttributesHex(), nextHop, event.GetMsgID(), event.SourcePolicyEpoch, event.PeerOwner, event.ConnectionID, event.SourceReceipt, importFiltered, filterStep)
				}
			}
			continue
		}

		// Del before Add, and the order is load-bearing. RFC 4271 Section 4.3 says an
		// UPDATE naming one prefix in both WITHDRAWN ROUTES and NLRI is treated as though
		// WITHDRAWN did not name it, so the Add has to land last (RFC4271-4.3-5,
		// RFC4271-4.3-7). These ops arrive in producer order, so a Del queued after an Add
		// for one prefix used to win and the route vanished from this view.
		for _, pass := range [...]routeaction.Action{routeaction.Del, routeaction.Add} {
			for _, op := range ops {
				if op.Action != pass {
					continue
				}
				switch op.Action {
				case routeaction.Add:
					// Skip adds without essential fields -- routes missing attributes
					// or next-hop cannot be reconstructed for relay.
					if event.GetRawAttributesHex() == "" {
						continue
					}
					// The MP_REACH field wins for the family that attribute
					// carries, because it is the only source here that holds a
					// 32-octet RFC 2545 pair whole. Every other family, IPv4
					// unicast through the legacy NEXT_HOP attribute among them,
					// still takes the event's address string.
					nhopHex := nhopToHex(op.NextHop)
					if mpNhopHex != "" && mpFam == fam {
						nhopHex = mpNhopHex
					}
					if nhopHex == "" {
						continue
					}

					for i, nlriVal := range op.NLRIs {
						prefix, pathID := bgp.ParseNLRIValue(nlriVal)
						if prefix == "" {
							continue
						}
						rk := routeKeyFromStrings(fam, prefix, pathID)

						if !r.receiveCurrentLocked(source, rk, event.ConnectionID, event.GetMsgID()) {
							continue
						}

						// Each simple route stores bare RFC4271 NLRI bytes. ADD-PATH
						// presence and its identifier remain in their separate fields.
						var nlriHex string
						framing := rpc.NLRIFramingPrefixOnly
						switch {
						case i < len(splitHexEntries):
							nlriHex = splitHexEntries[i]
						default:
							nlriHex = prefixToWireHex(fam, prefix)
						}

						route := &RawRoute{
							Family:            fam,
							AttrHex:           event.GetRawAttributesHex(),
							NHopHex:           nhopHex,
							NLRIHex:           nlriHex,
							PathID:            pathID,
							NLRIFraming:       framing,
							HasPathID:         addPath,
							ImportFiltered:    importFiltered,
							FilterStep:        filterStep,
							MsgID:             event.GetMsgID(),
							SourcePolicyEpoch: event.SourcePolicyEpoch,
							SourceOwner:       event.PeerOwner,
							SourceReceipt:     event.SourceReceipt,
							ConnectionID:      event.ConnectionID,
						}

						if !importFiltered && r.validationEnabled && isSimplePrefixFamily(fam) {
							r.removeInstalled(source, rk)
							pr := &pendingRoute{
								peerAddr:   source,
								family:     fam,
								prefix:     prefix,
								routeKey:   rk,
								route:      route,
								receivedAt: r.now(),
								state:      ValidationPending,
							}
							if !r.applyEarlyDecision(source, rk, pr) {
								pKey := pendingKey(source, rk)
								r.pending[pKey] = pr
								// Pending membership is visible before it becomes eligible.
								r.noteValidationChange(source, rk)
							}
						} else {
							if importFiltered {
								r.removePending(source, rk)
							}
							r.putInstalledRouteLocked(source, rk, route)
							if isSimplePrefixFamily(fam) {
								r.noteValidationChange(source, rk)
							}
						}
					}

				case routeaction.Del:
					for _, nlriVal := range op.NLRIs {
						prefix, pathID := bgp.ParseNLRIValue(nlriVal)
						if prefix == "" {
							continue
						}
						rk := routeKeyFromStrings(fam, prefix, pathID)
						r.removeReceivedLocked(source, rk, event.ConnectionID, event.GetMsgID())
					}
				case routeaction.Unspecified, routeaction.Update, routeaction.Withdraw:
					// The pass guard excludes actions that do not add or delete routes.
				default:
					panic("BUG: invalid guarded Adj-RIB-In action")
				}
			}
		}
	}
}

// handleState processes peer state changes.
// On peer-up: marks peer as up, then replays all known routes from other
// source peers. Replay runs after recordPeerState released mutationMu and the
// RIB locks, because relayRoutes waits on the engine and a mutation must not
// wait behind it.
// Only processes "up" and "down" states; unknown/intermediate FSM states are ignored.
func (r *AdjRIBInManager) handleState(event *bgp.Event) {
	if event.GetPeerAddress() == "" {
		return
	}
	peerAddr, err := parsePeerAddress(event.GetPeerAddress())
	if err != nil {
		logger().Warn("state event dropped", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		r.reportInternalDefect("state-event/"+event.GetPeerAddress(), "state event dropped due to invalid peer address", err)
		return
	}

	state := event.GetPeerState()

	// Only process known states. Ignore unknown/intermediate FSM states
	// to avoid accidentally clearing routes on transient transitions.
	if state != stateUp && state != stateDown {
		logger().Debug("ignoring unknown peer state", "peer", peerAddr, "state", state)
		return
	}

	if state == stateDown {
		if event.Reason == rpc.ReasonPeerRemoved {
			r.endSourceOwner(event.PeerOwner)
			return
		}
	}
	r.replayGuard.RLock()
	defer r.replayGuard.RUnlock()

	isUp := state == stateUp
	initialReplay := event.InitialReplay

	if !r.recordPeerStateWithFacts(peerAddr, isUp, event.PeerOwner, event.ConnectionID, peerBusFacts{
		ribFromDisable: event.RIBFromDisable,
		ribToDisable:   event.RIBToDisable,
	}) {
		return
	}

	if !isUp {
		return
	}
	if event.Reason == rpc.ReasonAttached {
		// A reload attached this plugin to a session already up: the peer's
		// initial routing update went out without it, so there is nothing of
		// this plugin's to replay toward the peer.
		return
	}
	peer := receivedPeerOf(peerAddr, event.PeerOwner, event.ConnectionID)
	// RFC 4271 Section 9.1.3: apply the quoted forwarding constraint above on
	// JSON delivery too; retained input must not bypass ordinary selection.
	if event.OrdinaryReplayOwned {
		// Match typed delivery without changing explicit replay commands.
		r.signalSessionReady(peer, event.GetPeerAddress(), initialReplay)
		return
	}
	if event.RIBFromDisable {
		// Match typed delivery: skip stored-route and FlowSpec replay while
		// still signaling session ready so End-of-RIB is not held.
		r.signalSessionReady(peer, event.GetPeerAddress(), initialReplay)
		return
	}
	if !r.replayDrivenElsewhere(event.UnheldRoles) {
		r.runPeerUpReplay(peer, event.GetPeerAddress(), event.PeerOwner, initialReplay)
	}
	r.signalSessionReady(peer, event.GetPeerAddress(), initialReplay)
}

// recordPeerState applies one peer's up or down under the mutation owner and
// releases it, and answers whether it was admitted. A peer going down loses its
// installed and pending routes. The caller's replay MUST run after this returns.
func (r *AdjRIBInManager) recordPeerState(peerAddr netip.Addr, isUp bool, owner, connectionID uint64) bool {
	return r.recordPeerStateWithFacts(peerAddr, isUp, owner, connectionID, peerBusFacts{})
}

// recordPeerStateWithFacts applies one peer's up or down together with the
// session's bus rib-direction facts under the mutation owner.
func (r *AdjRIBInManager) recordPeerStateWithFacts(peerAddr netip.Addr, isUp bool, owner, connectionID uint64, facts peerBusFacts) bool {
	if err := r.admitMutation(false); err != nil {
		return false
	}
	defer r.mutationMu.Unlock()

	r.mu.Lock()
	admitted := r.recordSourceStateWithFactsLocked(peerAddr, isUp, owner, connectionID, facts)
	r.unlockValidation()
	return admitted
}

// noteIngested advances the ingest position to msgID if it is newer.
//
// A CAS max, not a store: MessageIDs are allocated per receive across all peers,
// so they arrive out of numeric order and a late low one must not pull the
// position back past a cut a peer is waiting on.
func (r *AdjRIBInManager) noteIngested(msgID uint64) {
	for {
		cur := r.ingestedMsgID.Load()
		if msgID <= cur || r.ingestedMsgID.CompareAndSwap(cur, msgID) {
			return
		}
	}
}

// ingestPosition reports how far this plugin has consumed the UPDATE stream,
// and whether that number means anything at all (see the ingestTracked field).
func (r *AdjRIBInManager) ingestPosition() (msgID uint64, tracked bool) {
	return r.ingestedMsgID.Load(), r.ingestTracked
}

// buildReplayRoutes collects the stored routes to replay to a target peer.
// Returns the routes and the maximum sequence index among them.
// Uses seqmap.Since for O(log N + K) delta replay instead of O(N) full scan.
//
// fromIndex is a RESUME CURSOR, not a first-wanted index: it is the last-index
// this caller was handed by its previous call, i.e. the highest sequence it has
// ALREADY received, so this call must resume strictly after it. seqmap.Since is
// inclusive (`seq >= fromSeq`, internal/core/seqmap/seqmap.go), so relying on it
// alone re-relays the boundary route on every delta iteration -- and because
// `replayed` is then never 0, bgp-rs's convergence loop
// (rs/server_handlers.go, replayConvergenceMax) never exits early and re-sends
// that one route on all of its attempts. That is the duplicate a route-server
// client saw as the same UPDATE arriving twice back to back.
//
// fromIndex == 0 (the full replay) is unaffected: seqCounter is pre-incremented
// before Put, so live entries start at sequence 1 and nothing is ever skipped.
//
// Each route carries the peer it was LEARNED from. That is the whole point of
// this shape: the engine reproduces the egress transform that source implies
// (AS_PATH prepend decision, RFC 4456 reflection, RFC 9234 role/OTC, export
// policy). The previous form built "update hex ... add" command strings, which
// dropped the source and sent the route down the ANNOUNCE rail -- prepending the
// local AS first and then running only the session's export filters, so a
// replayed route and a forwarded one diverged on the wire. That divergence was
// spec-fixit-bgp-egress-rail-divergence, closed 2026-08-14.
func (r *AdjRIBInManager) buildReplayRoutes(targetPeer netip.Addr, fromIndex uint64, cut replayCut) ([]rpc.StoredRoute, uint64) {
	var out []rpc.StoredRoute
	var maxSeq uint64
	r.walkReplayRoutes(targetPeer, fromIndex, cut, func(seq uint64, source string, rt *RawRoute) bool {
		out = append(out, replayStoredRoute(source, rt))
		if seq > maxSeq {
			maxSeq = seq
		}
		return true
	})
	return out, maxSeq
}

// walkReplayRoutes calls visit for every stored route a replay to targetPeer
// owes after fromIndex and inside cut, with the sequence it is stored at and
// the source it was learned from. It walks one source at a time, in no
// particular source order, and each source's routes in ascending sequence.
// visit returns false to end the current source's walk; the walk then moves to
// the next source.
//
// It holds the store's read lock for the whole walk, so visit MUST NOT call
// back into the store. rt is the store's own route: visit MUST NOT modify it
// or keep it past the call. visit gets the stored route rather than a built
// rpc.StoredRoute so that the caller builds the value where it keeps it: a
// pointer to a value built here escapes, one heap allocation per route.
func (r *AdjRIBInManager) walkReplayRoutes(targetPeer netip.Addr, fromIndex uint64, cut replayCut, visit func(seq uint64, source string, rt *RawRoute) bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for sourcePeer, routes := range r.ribIn {
		if sourcePeer.address == targetPeer {
			continue // Don't replay a peer's own routes back to it.
		}
		sourceStr := sourcePeer.address.String()
		routes.Since(fromIndex, func(_ compactRouteKey, seq uint64, rt *RawRoute) bool {
			// FlowSpec snapshots come only from the mandatory selecting RIB.
			// Its authorization and stored attributes are authoritative even
			// when this optional store retains a copy with a nonempty next hop.
			if ribevents.IsFlowSpec(rt.Family) {
				return true
			}
			if rt.Ineligible {
				return true
			}
			// RFC 7947 Section 2.1: "These UPDATE messages MAY be omitted from
			// the route server's Loc-RIB or Loc-RIBs, due to filters configured
			// for the purpose of implementing routing policy."
			if rt.ImportFiltered {
				return true
			}
			// RFC 8212 Section 3: an applied import denial excludes the route.
			if r.sourcePolicyDeniedLocked(rt.SourceOwner, rt.SourcePolicyEpoch) {
				return true
			}
			if seq <= fromIndex {
				// Already delivered in the batch that produced this cursor.
				return true
			}
			// The peer-up cut: the reactor MessageID that was the newest bgp-rs
			// had seen at the instant it made this peer a live forward target, so
			// anything NEWER is the live rail's to deliver and must not also be
			// replayed. A cut of 0 is a real cut and excludes every route with a
			// known MessageID -- see replay_cut.go for why presence and value are
			// carried separately. Routes with an unknown MsgID (legacy ingest,
			// zero) stay eligible: replaying one twice is idempotent, dropping it
			// is not.
			if cut.excludes(rt.MsgID) {
				return true
			}
			return visit(seq, sourceStr, rt)
		})
	}
}

// replayStoredRoute is the rpc.StoredRoute a replay sends for rt, learned from
// source.
func replayStoredRoute(source string, rt *RawRoute) rpc.StoredRoute {
	return rpc.StoredRoute{
		SourcePeer:  source,
		SourceOwner: rt.SourceOwner, SourceReceipt: rt.SourceReceipt, SourceConnectionID: rt.ConnectionID,
		Family:      rt.Family.String(),
		AttrHex:     rt.AttrHex,
		NextHopHex:  rt.NHopHex,
		NLRIHex:     rt.NLRIHex,
		PathID:      rt.PathID,
		NLRIFraming: rt.NLRIFraming,
		// A replay is the destination's initial update: it passes the
		// fence that holds the peer's live forwards behind it.
		InitialUpdate:     true,
		MsgID:             rt.MsgID,
		SourcePolicyEpoch: rt.SourcePolicyEpoch,
	}
}

// relayRoutes hands stored routes to the engine for relay through the forward
// rail, in chunks that stay under the IPC frame ceiling.
//
// A forked adj-rib-in reaches the engine over the plugin IPC framing, which
// rejects a frame above rpc.MaxMessageSize (16 MB) and does NOT split
// plugin->engine RPC payloads -- only the event path is chunked. So an unchunked
// replay of a large Adj-RIB-In fails as one oversized frame, losing every route
// at once. relay_chunk.go states the budget and why the bound is bytes.
//
// Returns an error when ANY chunk fails. The caller MUST propagate it. bgp-rs
// sends End-of-RIB on its failure path too (rs/server_handlers.go, "Always send
// EOR when replay terminates"), so propagating does not by itself stop a peer
// being told its table is complete -- what it does is make the failure visible
// at ERROR instead of WARN-and-continue, and skip the delta-convergence loop
// that would otherwise run against a replay that never happened.
func (r *AdjRIBInManager) relayRoutes(destination string, routes []rpc.StoredRoute) error {
	return r.relayRoutesTo(rpc.RelayStoredRouteInput{Destination: destination, Routes: routes})
}

// relayRoutesTo shares chunking with explicit unbound operator replay while
// automatic peer-up replay carries the exact original target from its UP.
func (r *AdjRIBInManager) relayRoutesTo(input rpc.RelayStoredRouteInput) error {
	destination, routes := input.Destination, input.Routes
	if len(routes) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for start := 0; start < len(routes); {
		end := relayChunkEnd(routes, start, relayChunkBudget)
		chunk := input
		chunk.Routes = routes[start:end]
		if err := r.relayChunk(ctx, chunk); err != nil {
			logger().Warn("relay-stored-route failed",
				"code", codeDoctorBGPPeerUpReplayIncomplete,
				"fix", fixClearBGPPeer(destination),
				"peer", destination, "routes", len(routes),
				"chunk-start", start, "chunk-routes", end-start, "error", err)
			return err
		}
		start = end
	}
	return nil
}

// relayChunk sends one chunk to the engine, or to the test seam when one is
// installed. The seam sits here rather than around the whole walk so a test sees
// the chunks the engine sees.
func (r *AdjRIBInManager) relayChunk(ctx context.Context, input rpc.RelayStoredRouteInput) error {
	if r.routeRelayer != nil {
		return r.routeRelayer(input.Destination, input.Routes)
	}
	return r.plugin.RelayStoredRoute(ctx, input)
}
