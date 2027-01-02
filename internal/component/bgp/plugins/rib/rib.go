// Design: docs/architecture/plugin/rib-storage-design.md — RIB plugin
// RFC: standards/rfc/short/rfc4271.md — BGP-4 (Adj-RIB-In / Adj-RIB-Out)
// RFC: standards/rfc/short/rfc7911.md — ADD-PATH (path-id in route keys)
// RFC: standards/rfc/short/rfc4724.md — Graceful Restart (route retention)
// RFC: standards/rfc/short/rfc7313.md — Enhanced Route Refresh (BoRR/EoRR)
// Detail: rib_nlri.go — NLRI wire format conversion helpers
// Detail: rib_commands.go — command handling and JSON responses
// Detail: rib_attr_format.go — attribute formatting for show enrichment
// Detail: bestpath.go — best-path selection algorithm (RFC 4271 §9.1.2)
// Detail: compaction.go — the worker of the attribute tables, and the report of a long read
// Detail: rib_pipeline.go — iterator pipeline for show commands (scope, filters, terminals)
// Detail: rib_pipeline_best.go — best-path pipeline for rib show best commands
// Detail: rib_bestchange.go — best-path change tracking and Bus publishing
//
// Package rib implements a RIB (Routing Information Base) plugin for ze.
// It tracks routes received from peers (Adj-RIB-In) and sent to peers (Adj-RIB-Out).
//
// RFC 7911: the ADD-PATH path-id names a path of a route, never a second route.
// Multiple paths to the same prefix with different path-ids are stored separately
// in the value layer, and one election covers every path of the route.
package rib

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/drainverdict"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/yang"
	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	statusDone  = "done"
	statusError = "error"
)

// Prometheus label NAMES for the RIB metrics. A label name is part of a
// metric's identity, so a misspelling creates a second time series instead of
// an error. They are not the JSON field names of the same concepts
// (rowKeyPeer, rowKeyFamily in rib_pipeline.go): one is read by PromQL, the
// other by a consumer of a command's output.
const (
	metricLabelPeer            = "peer"
	metricLabelFamily          = "family"
	metricLabelPool            = "pool"
	metricLabelNetworkInstance = "network_instance"
)

// Envelope fields of the JSON payloads the rib commands return. A route
// property is a row key instead (rib_pipeline.go).
const (
	jsonKeyCount     = "count"
	jsonKeyInjected  = "injected"
	jsonKeyWithdrawn = "withdrawn"
	jsonKeyExisted   = "existed"
	jsonKeyWarning   = "warning"
	jsonKeyPeers     = "peers"
	jsonKeyPeerOwner = "peer-owner"
	jsonKeyRunning   = "running"
	// The route counts of the `show rib bgp | status` and `| summary` answers.
	jsonKeyRoutesIn    = "routes-in"
	jsonKeyRoutesOut   = "routes-out"
	jsonKeyStaleRoutes = "stale-routes"
)

const (
	// configRootBGP is the config subtree this plugin is delivered, and the
	// dependency it declares. A misspelling leaves the plugin configured with
	// nothing rather than refused.
	configRootBGP = "bgp"
	// configRootRIB is the rib config subtree this plugin reads for origin distances.
	configRootRIB = "rib"
	// protocolNameBGP is the protocol a redistribute route carries. It is the
	// name an operator writes, not the config root, even where they agree.
	protocolNameBGP = "bgp"
	// metaKeyReplay marks re-advertisements and their sent-event feedback.
	metaKeyReplay = "replay"
	// metaKeyStale carries the stale level of a route (RFC 9494), on a request to
	// the engine and on the events of the routes the engine sends and receives.
	metaKeyStale = "stale"
	// metaReplayDrain is the replay meta value sent by request bgp rib drain-replay.
	metaReplayDrain = "drain"
	// cmdDrainReplay is the hidden internal command triggered by BGP stop drain.
	cmdDrainReplay = "request bgp rib drain-replay"
)

// loggerPtr is the package-level logger, disabled by default.
// Use SetLogger() to enable logging from CLI --log-level flag.
// Stored as atomic.Pointer to avoid data races when tests start
// multiple in-process plugin instances concurrently.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

// SetLogger sets the package-level logger.
// Called by cmd/ze/bgp/plugin_rib.go with slogutil.PluginLogger().
func SetLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// eventBusPtr stores the EventBus this RIB emits on: best-change, FlowSpec
// change and validation-change. Set by the ConfigureEventBus callback before
// RunEngine in the daemon, and by runRIBPlugin to an sdkEventBus when the RIB
// runs forked. Replay requests arrive through the startup subscriptions on
// either transport (dispatchText), never through a bus subscription.
var eventBusPtr atomic.Pointer[ze.EventBus]

// SetEventBus sets the package-level EventBus instance.
// Called via ConfigureEventBus callback before RunEngine.
func SetEventBus(eb ze.EventBus) {
	if eb != nil {
		eventBusPtr.Store(&eb)
	}
}

// getEventBus returns the stored EventBus, or nil if not configured.
func getEventBus() ze.EventBus {
	p := eventBusPtr.Load()
	if p == nil {
		return nil
	}
	return *p
}

// ribMetrics holds Prometheus gauges for RIB route counts and churn.
type ribMetrics struct {
	routesIn     metrics.GaugeVec // labels: network_instance
	routesOut    metrics.GaugeVec // labels: network_instance
	routesInVec  metrics.GaugeVec // labels: peer, network_instance
	routesOutVec metrics.GaugeVec // labels: peer, network_instance

	// Route churn counters
	routeInserts                  metrics.CounterVec // labels: peer, family, network_instance
	routeWithdrawals              metrics.CounterVec // labels: peer, family, network_instance
	srv6SIDUnresolvableExclusions metrics.CounterVec // labels: family
	selectedCurrent               metrics.GaugeVec   // labels: network_instance
	selectedDestinations          metrics.GaugeVec   // labels: network_instance
	selectedPending               metrics.GaugeVec   // labels: network_instance
	selectedInFlight              metrics.GaugeVec   // labels: network_instance
	selectedFailures              metrics.GaugeVec   // labels: network_instance
	selectedBatches               metrics.CounterVec // labels: outcome, network_instance

	// Attribute pool metrics (polled from pool.AllNamedPools, whose names are the
	// label values)
	poolInternTotal metrics.GaugeVec // labels: pool -- monotonic, use rate()
	poolDedupHits   metrics.GaugeVec // labels: pool -- monotonic, use rate()
	poolSlotsUsed   metrics.GaugeVec // labels: pool

	// Best-path interner reverse-table occupancy per type (peers, nextHops,
	// metrics). Operators can alert on approach to the uint16 cap (65536);
	// realistic deployments sit in the tens to low hundreds per table.
	bestpathInternerSize metrics.GaugeVec // labels: table, network_instance

	// Per-shard depth of the bestPrev sharded store. One series per
	// (family, shard, network_instance); useful for confirming hash
	// distribution and for alerting on a hot shard that does not balance.
	bestprevShardDepth metrics.GaugeVec // labels: family, shard, network_instance
}

// metricsPtr stores RIB metrics gauges, set by SetMetricsRegistry.
// Atomic pointer for concurrent access from metrics loop + tests.
var metricsPtr atomic.Pointer[ribMetrics]

// SetMetricsRegistry creates RIB route gauges from the given registry.
// Called via ConfigureMetrics callback before RunEngine.
func SetMetricsRegistry(reg metrics.Registry) {
	m := &ribMetrics{
		routesIn:     reg.GaugeVec("ze_rib_routes_in_total", "Total Adj-RIB-In route count.", []string{metricLabelNetworkInstance}),
		routesOut:    reg.GaugeVec("ze_rib_routes_out_total", "Total Adj-RIB-Out route count.", []string{metricLabelNetworkInstance}),
		routesInVec:  reg.GaugeVec("ze_rib_routes_in", "Adj-RIB-In route count per peer.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		routesOutVec: reg.GaugeVec("ze_rib_routes_out", "Adj-RIB-Out route count per peer.", []string{metricLabelPeer, metricLabelNetworkInstance}),

		routeInserts:                  reg.CounterVec("ze_rib_route_inserts_total", "Routes inserted into Adj-RIB-In.", []string{metricLabelPeer, metricLabelFamily, metricLabelNetworkInstance}),
		routeWithdrawals:              reg.CounterVec("ze_rib_route_withdrawals_total", "Routes withdrawn from Adj-RIB-In.", []string{metricLabelPeer, metricLabelFamily, metricLabelNetworkInstance}),
		srv6SIDUnresolvableExclusions: reg.CounterVec("ze_rib_srv6_sid_unresolvable_exclusions_total", "BGP candidate paths excluded before best-path selection due to an unresolvable SRv6 Service SID.", []string{metricLabelFamily}),
		selectedCurrent:               reg.GaugeVec("ze_rib_selected_current_keys", "Current selected native route keys.", []string{metricLabelNetworkInstance}),
		selectedDestinations:          reg.GaugeVec("ze_rib_selected_destinations", "Admitted selected-output destination Sessions.", []string{metricLabelNetworkInstance}),
		selectedPending:               reg.GaugeVec("ze_rib_selected_pending_keys", "Current selected-output reconciliation obligations across destinations.", []string{metricLabelNetworkInstance}),
		selectedInFlight:              reg.GaugeVec("ze_rib_selected_inflight_keys", "Selected keys in final-writer batches currently in flight.", []string{metricLabelNetworkInstance}),
		selectedFailures:              reg.GaugeVec("ze_rib_selected_failed_destinations", "Current destinations with unresolved selected-output failures.", []string{metricLabelNetworkInstance}),
		selectedBatches:               reg.CounterVec("ze_rib_selected_batches_total", "Selected final-writer batches by completed or failed outcome.", []string{"outcome", metricLabelNetworkInstance}),

		poolInternTotal: reg.GaugeVec("ze_attr_pool_intern_total", "Total Intern() calls per pool.", []string{metricLabelPool}),
		poolDedupHits:   reg.GaugeVec("ze_attr_pool_dedup_hits_total", "Intern() dedup hits per pool.", []string{metricLabelPool}),
		poolSlotsUsed:   reg.GaugeVec("ze_attr_pool_slots_used", "Active slots per pool.", []string{metricLabelPool}),

		bestpathInternerSize: reg.GaugeVec("ze_rib_bestpath_interner_size",
			"Best-path interner reverse-table entry count (cap 65536 per table).",
			[]string{"table", metricLabelNetworkInstance}),

		bestprevShardDepth: reg.GaugeVec("ze_rib_bestprev_shard_depth",
			"Number of stored bestPathRecords per (family, shard).",
			[]string{metricLabelFamily, "shard", metricLabelNetworkInstance}),
	}
	metricsPtr.Store(m)
}

// bestprevShardLabel formats a bestPrev shard index for the metric label.
func bestprevShardLabel(idx int) string { return strconv.Itoa(idx) }

// metricsUpdateInterval is how often RIB metrics gauges are refreshed.
const metricsUpdateInterval = 10 * time.Second

// peerMetadata stores per-peer metadata for best-path comparison and capability lookup.
// Extracted from received UPDATE events (nested peer format) and structured events.
type peerMetadata struct {
	processedMsgID   uint64 // Whole original UPDATE effects committed on this physical actor.
	processingFailed bool   // A current unapplied gap cannot be hidden by a larger later message.
	ConnectionID     uint64 // captured current-event provenance; retained routes use their SourceReference
	// Address and Session are observations of this exact configured Peer owner.
	// Address never supplies authority; Session fences delayed physical DOWN.
	Address  netip.Addr
	Session  uint64
	PeerASN  uint32 // peer's AS number
	LocalASN uint32 // local AS number (for eBGP/iBGP detection)
	IsIBGP   bool   // authoritative session classification from the reactor
	// RemoteRouterID is the peer's BGP Identifier from its OPEN. It is the
	// ORIGINATOR_ID fallback of RFC 4271 Section 9.1.2.2 step f)
	// (extractCandidate) and the per-peer BGP ID of a TABLE_DUMP_V2 dump
	// (rib_mrt.go). Zero when the event states none.
	RemoteRouterID uint32
	ContextID      bgpctx.ContextID // encoding context from last received event (0 = unknown)
	// GroupName is the peer-group this session belongs to, empty for a
	// standalone peer. It is the only identity a session created from a dynamic
	// group shares with the operator's config document: such a session's address
	// is written nowhere, so a per-peer rule stated on the group is keyed by the
	// group (configjson.GroupKey) and reached from here.
	// Read by blackholeRouteTypeForBest.
	GroupName string
	// LocalAddress is THIS speaker's end of the session: the address the peer
	// dialed or was dialed from. It arrives on the same peer event the fields
	// above do (PeerInfoJSON.Local.Address, bgp/event.go; StructuredEvent.
	// LocalAddress), and it is the address ze itself advertises as NEXT_HOP
	// under `next-hop self` (precomputeNextHop, reactor/peer_forward_facts.go).
	// Read by selfNextHops, which also holds the interface addresses.
	LocalAddress    netip.Addr
	refreshOwner    uint64
	refreshSession  uint64
	refreshOrdinary bool
	ribFromDisable  bool
	// attachedObserver says the RIB was attached to this session while it was
	// up and only observes it, so it has no authority to send to the peer.
	// Read by takesAggregates (aggregate_peers.go).
	attachedObserver bool
	// sessionASN and sessionInternal are what the last up stated about this
	// peer's session, and zero before one did. PeerASN and IsIBGP above belong to
	// the routes: they are written with the first UPDATE and cleared when the
	// routes leave. Read by remoteAS (aggregate_peers.go).
	sessionASN      uint32
	sessionInternal bool
}

// peerGRState holds per-peer Graceful Restart metadata in the RIB plugin.
// Stored when "request bgp rib mark-stale" is received so that "show rib bgp | status"
// can display absolute times (when routes went stale, when they expire).
// RFC 4724 Section 4.2: Receiving Speaker route retention.
type peerGRState struct {
	// source narrows this active cycle to its immutable original connection.
	// A nil source belongs only to the explicit peer-wide operator commands.
	source *ribPhysicalSource
	// earlier lists the connections of earlier retained cycles of this peer
	// that still owned routes when source was retained (a consecutive restart
	// during the LLGR period). Their routes stay retained, and the GR plugin
	// addresses each one by its own connection, so each stays a known source
	// until it is released. Bounded by the previous cycle's connections that
	// still owned a route (earlierRetainedLocked); nil for a first restart.
	earlier     []uint64
	StaleAt     time.Time   // when routes were marked stale (disconnect time)
	marked      bool        // a source mark-stale set StaleAt; a later mark of the cycle keeps it
	RestartTime uint16      // peer's negotiated restart time in seconds
	ExpiresAt   time.Time   // last deadline of this cycle
	expiryTimer *time.Timer // safety-net timer — auto-purges stale if no command arrives
	expiryOwned bool        // a scheduled callback owns one manager timer count
	// familyExpiry holds each LLGR deadline and the safety expiry of any
	// family still in conventional GR. The earliest one runs first.
	familyExpiry map[family.Family]time.Time
}

type peerReplayHandle struct {
	gen    uint64
	cancel context.CancelFunc
}

// RIBManager implements a BGP RIB plugin instance for one network instance.
// It tracks routes received from and sent to peers.
type RIBManager struct {
	// networkInstance is canonical "" for the default instance (table 254), or
	// the VRF name for a named network instance (table 1000..1999). Immutable
	// after construction.
	networkInstance string
	tableID         uint32

	// stopping closes intake, timer and background-reader admission under
	// peerMu. SDK Run drains delivery before shutdown joins and releases them.
	stopping         bool
	shutdownOnce     sync.Once
	backgroundCtx    context.Context //nolint:containedctx // lifecycle parent for background peer-up replay workers, canceled on shutdown
	backgroundCancel context.CancelFunc
	backgroundWG     sync.WaitGroup
	grTimers         sync.WaitGroup
	// peerReplay tracks the active async peer-up replay per peerOwner so a peer
	// disconnect, reconnect, or RIB shutdown cancels any superseded replay.
	// Protected by peerMu.
	peerReplay    map[uint64]peerReplayHandle
	peerReplayGen uint64
	// plugin is the SDK plugin handle for engine RPCs (update-route, subscribe-events).
	plugin           *sdk.Plugin
	issues           *issuequeue.Queue
	sourceLeases     *ribSourceLeases
	selectedDispatch *selectedDispatch

	// unstorableFamilies records each peer and family reportUnstorableFamily
	// has warned about, so the warning is said once per session
	// (rib_unstorable.go).
	unstorableFamilies sync.Map

	// dispatchHook, when non-nil, intercepts dispatchPeerAction and bound
	// PeerMarker update-route requests for test inspection instead of issuing
	// the engine RPC. Production leaves it nil.
	dispatchHook func(command string)

	// updateHook, when non-nil, intercepts updateRoute and updateRouteWithMeta
	// for test inspection instead of issuing the update-route RPC. Production
	// leaves it nil.
	//
	// It is the second half of dispatchHook: the markers of a route refresh
	// travel the dispatch rail and the routes between them travel this one, so
	// a test holding only the first sees BoRR and EoRR with nothing in between
	// and cannot tell that from a refresh that re-advertised nothing. The meta
	// is passed because it decides whether the route reaches the wire at all
	// (meta["replay"], sendRoutes).
	updateHook func(command string, meta map[string]any)

	// updateRefuseHook, when non-nil, answers each update-route request first,
	// the way the engine answers a write it refuses (a destination whose attach
	// block grants this process no `send [ update ]`). A non-nil answer is the
	// refusal and the request goes no further. Production leaves it nil.
	updateRefuseHook func(input rpc.UpdateRouteInput) error

	// updateAnswerHook, when non-nil, gives the engine's whole answer to an
	// update-route request that updateRefuseHook let through, so a test can
	// answer a warning or a failure cause. Production leaves it nil.
	updateAnswerHook func(input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error)

	// purgeRemoveHook, when non-nil, runs in emitPurgedWithdraws at the instant
	// a route the purge left with no candidate leaves the Loc-RIB, so a test
	// can land a concurrent election there. Production leaves it nil.
	purgeRemoveHook func(fam family.Family, pfx netip.Prefix)

	// removals is the recovery-removal dispatcher, nil until the run function
	// starts it and after it stops it. recoveryPending holds the removals it
	// has not sent yet (rib_sent_lifecycle.go, R-12). Both under peerMu.
	removals        *recoveryRemovals
	recoveryPending []sentLifecycleWrite

	// sourceApplied is how far each source's received UPDATEs are applied,
	// and how far they were when a lifecycle removal of its sent copies last
	// ran (rib_sent_lifecycle.go, R-12 for forwarded writes). Under peerMu.
	sourceApplied map[uint64]sourceApplied

	// sourcePolicy holds each source's source-policy transaction and its undo
	// pins (source_policy.go). Under peerMu; dropped when the session ends.
	sourcePolicy map[uint64]*sourcePolicyTxn

	// selectionDefer holds the RFC 4724 Section 4.1 per-family route selection
	// deferral state, armed by bgp:deferral-bound. expectedPeers is the peers of
	// the configuration in force: the next hold waits for them, and a running one
	// stops waiting for a peer they lack (settleHolds).
	selectionDefer selectionDeferral
	expectedPeers  atomic.Pointer[[]netip.Addr]
	deferClk       clock.Clock

	// completion says when this instance is complete, together with the
	// instances that feed it (selection_completion.go). Set once by
	// createInstanceManager; nil for a RIBManager that runs alone, which
	// announces its own release.
	completion *selectionCompletion

	// ribInPool stores routes received FROM non-BGP protocols (e.g. BMP),
	// keyed by source protocol then protocol-defined peer key. BMP keys are
	// composite "router:peerIP" strings (see bmpCompositeKey and
	// withdrawAllForRouter's prefix match), so this inner map stays
	// string-keyed by design. BGP peers live in bgpPeers, keyed by their
	// authenticated configured Peer owner.
	ribInPool map[redistevents.ProtocolID]map[string]*storage.PeerRIB

	// bgpPeers holds BGP Adj-RIB-In state by original configured Peer owner.
	// Same-address sessions remain independent. peerMeta holds the observed
	// address and current Session; neither is an alternative authority index.
	bgpPeers map[uint64]*storage.PeerRIB

	// ribOut stores routes sent TO peers (Adj-RIB-Out), keyed per-family in a
	// compact pointer-free CIDR store with an opaque fallback (ribout_store.go).
	// Equal wire attribute blocks are stored once, in the table pool.RibOut.
	ribOut ribOutStore // original destination owner -> family -> sent path
	// Per owner and family, record whether a nonzero advertised path ID was
	// ever stored. Missing entries require the same walk as ADD-PATH.
	ribOutMultipleIDs map[uint64]map[family.Family]bool

	// replayPending holds policy-withdrawn routes whose source still desires
	// export, excluded from ribOut/show/counts/held maintenance. Guarded by peerMu.
	replayPending replayPendingStore
	// replaySessions holds per-(destinationOwner, destinationSession)
	// transactional replay workers and in-flight stages. Guarded by peerMu.
	replaySessions map[replayDestSession]*replaySessionTracker
	// postponed holds the refreshes a live session is still owed, one for each
	// family (rib_refresh_postponed.go). Guarded by peerMu.
	postponed postponedRefreshes
	// Atomic fast-path counters so received UPDATEs pay zero lock overhead
	// when no pending desired entry or in-flight replay stage exists.
	replayPendingCount  atomic.Int64
	replayInFlightCount atomic.Int64
	// Test-only hooks for transactional replay unit tests. Production leaves both nil.
	// replaySendHook also answers a bound marker or route that no hook above takes.
	replayTxSupportOverride *bool
	replaySendHook          replaySendFunc

	// peerUp tracks which peers are currently up
	peerUp map[uint64]bool

	// peerNames holds the configured name of each session, as its last state
	// event stated it. Like peerUp it outlives the session, so a name still
	// selects a down session's retained and sent routes (rib_peer_name.go).
	peerNames map[uint64]string

	// peerMeta tracks per-peer metadata for best-path comparison.
	peerMeta map[uint64]*peerMetadata // original Peer owner -> observed facts

	// selfNextHops names every address this speaker answers to as a next hop in
	// this network instance: routerAddresses and the local end of each session in
	// peerMeta, sorted and with no address twice. RFC 4271 Section 6.3 calls it
	// "the IP address of the receiving speaker", and Section 5.1.3 forbids
	// installing a route that names one.
	//
	// DERIVED, never authored. Rebuilt under peerMu by refreshSelfNextHopsLocked
	// when one of its two inputs changes, and published atomically, so
	// gatherCandidatesLocked reads it once per call with no lock of its own. A
	// router can hold thousands of addresses, so it is searched by halves, which
	// allocates nothing.
	selfNextHops atomic.Pointer[[]netip.Addr]
	// routerAddresses is the interface addresses of this instance, as the reactor
	// last stated them. Nil before the first report. Guarded by peerMu.
	routerAddresses []netip.Addr
	// selfNextHopsMoved holds one pending wake of runAIGPSelection, for stored
	// routes that were elected with the addresses before the last report.
	selfNextHopsMoved chan struct{}

	// retainedPeers tracks peers whose Adj-RIB-In is retained during GR.
	// RFC 4724: When a GR-capable peer goes down, routes are retained until
	// the restart timer expires or the peer re-establishes and sends EOR.
	// Set by "request bgp rib retain-routes <peer>" command from bgp-gr plugin.
	// Cleared by "request bgp rib release-routes <peer>" or when the peer comes back up.
	retainedPeers map[uint64]bool

	// grState tracks per-peer Graceful Restart metadata.
	// Set by "request bgp rib mark-stale" command, cleared by "request bgp rib release-routes" or timer expiry.
	// RFC 4724 Section 4.2: Receiving Speaker route retention state.
	grState map[uint64]*peerGRState

	// borrActive tracks per-peer, per-family active Enhanced Route Refresh
	// (BoRR received, awaiting EoRR) state. Protected by peerMu.
	// RFC 7313 Section 4.
	borrActive map[uint64]map[family.Family]bool

	// drainSnapshotTaken and drainSnapshotEpoch record the latest drain scope
	// epoch for which request bgp rib drain-replay snapshotted ribOut.
	// Protected by peerMu (written under peerMu.Lock). A drain-replay carrying
	// an epoch older than drainSnapshotEpoch is refused.
	drainSnapshotTaken bool
	drainSnapshotEpoch drainverdict.Epoch

	// bestPrev tracks the previous best-path per (family, prefix) for change
	// detection. Sharded by prefix: each family is split across N shards
	// (default GOMAXPROCS, ze.bgp.rib.bestprev.shards override), each with
	// its own bestPrevStore and write lock. checkBestPathChange takes only
	// the owning shard's lock. NOT protected by r.peerMu.
	bestPrev *bestPrevShards

	// advertise owns immutable current learned selections for ordinary output.
	// It captures retained winners; it never runs another candidate election.
	advertise advertiseState

	// unresolvedNextHops records routes currently excluded from Phase 2 by an
	// unresolvable next hop so runtime doctor checks read bounded live state
	// without taking peerMu or issuing engine RPCs (rib_next_hop_doctor.go).
	unresolvedNextHops unresolvedNextHopTracker

	// receivedDrops counts received UPDATEs the structured intake could not
	// store, for their rate-limited WARN and the runtime doctor check
	// (rib_received_drop.go).
	receivedDrops receivedDrops

	// injectMalformed rate-limits the WARN and the report-bus event of a
	// malformed injected UPDATE, per monitored peer and RFC 7606 verdict
	// (rib_inject_report.go).
	injectMalformed injectMalformedLimiter

	// unresolvedSRv6SIDs records routes currently excluded from Phase 2 by an
	// unresolvable SRv6 Service SID (RFC 9252 Sections 5 and 6) with the same
	// 4096-entry bound and lock discipline (rib_next_hop_doctor.go).
	unresolvedSRv6SIDs unresolvedNextHopTracker

	// selfExcludedNextHops records routes excluded from Phase 2 because their
	// NEXT_HOP is this speaker's own address (RFC 4271 Section 5.1.3 / 6.3),
	// with the same 4096-entry bound and lock discipline (doctor_runtime.go).
	selfExcludedNextHops unresolvedNextHopTracker

	// nlriSplitFailures records per-peer active received NLRI split failures
	// until the peer resets or disconnects (doctor_runtime.go).
	nlriSplitFailures nlriSplitTracker

	// refusedRoutes counts the routes of each peer that the attribute tables had
	// no room for, until the peer resets or disconnects (rib_refused_routes.go).
	refusedRoutes refusedRoutes

	// refusedInjected is refusedRoutes for the peers that another protocol reports,
	// BMP for one. Their key names a router and a peer, and they have no session
	// that Ze could reset. It ends with the routes of the peer.
	refusedInjected refusedRoutes

	// refusedSent counts, for each peer, the UPDATE messages sent to it whose
	// attributes the tables had no room for (rib_sent_refused.go). It ends with
	// the session, as refusedRoutes does.
	refusedSent refusedRoutes

	// tableWorker shortens the queues of the attribute tables for a manager that
	// a test runs alone. In the plugin, ribPlugin has the one worker. Under peerMu.
	tableWorker *attrtable.Worker

	// gateState records active FlowSpec gate announcement and validation
	// gate-query failures until a later attempt succeeds (doctor_runtime.go).
	gateState gateAnnounceState

	// sessionReadyFailures records peers whose session-ready report is still
	// owed until delivered or the peer resets (doctor_runtime.go).
	sessionReadyFailures sessionReadyTracker

	// flowSpec is the immutable authorization and winning-action snapshot.
	// flowSpecMu serializes recomputation; events run after it is released.
	flowSpec              atomic.Pointer[flowSpecState]
	flowSpecMu            sync.Mutex
	flowSpecEmitting      bool
	flowSpecReplayPending bool
	flowSpecPending       *flowSpecState
	flowSpecPublished     *flowSpecState

	// bestPathInterner dedupes peer address, next-hop, and MED values across
	// every family's bestPrevStore into uint16 reverse-table indices that are
	// packed into the stored bestPathRecord. Shared, not per-family, because
	// realistic deployments use <10^4 unique values per attribute type and
	// sharing amortizes the dedup maps across hundreds of peers/families.
	// Owns its own per-table sync.RWMutex; safe for concurrent use without
	// any outer lock.
	bestPathInterner *bestPrevInterner

	// locRIB holds a reference to the cross-protocol unified Loc-RIB
	// (internal/core/rib/locrib). Every BGP best-path change is mirrored
	// here so sysrib / FIB / other non-BGP consumers see a consistent view
	// across BGP, static, kernel, OSPF, etc. The BGP-internal bestPrev
	// state above remains authoritative for BGP replay, show commands, and
	// BGP-only consumers.
	//
	// Atomic publication is independent of peerMu and bestPrev shard locks.
	// Readers MUST load once and use that snapshot for the whole operation.
	// The shared RIB outlives the manager; shutdown drains accepted SDK event
	// deliveries before detaching the mirror and its tracker.
	locRIB  atomic.Pointer[locrib.RIB]
	forkRIB *remoteRIB
	// forkBatches holds back what forkRIB sends while an event elects its
	// routes. All instances of one plugin share it. Set before the RIB is used.
	forkBatches *forkedBatches
	// feedFailure holds the first cause that ended the plugin: a failed metric feed
	// (failMetricFeed) or a route request that the engine did not take (routeClient).
	// All instances of one plugin share it. Set before the RIB is used.
	feedFailure *atomic.Pointer[error]

	// unsubForwardObs releases the forward-handle observability
	// subscription registered by SetLocRIB. Nil when no locRIB is wired
	// or when a previous SetLocRIB cleared it. Called from SetLocRIB
	// before rewiring to a different locRIB.
	unsubForwardObs func()

	// forwardTracker is the production Change.Forward consumer (rib-arch-6):
	// it AddRefs and reads the zero-copy UPDATE bytes to maintain fast-path
	// forwarding state. Created by SetLocRIB alongside the debug observer;
	// inert until `request bgp rib fastpath enable`. Stopped before rewiring.
	forwardTracker *forwardStateTracker

	// maximumPaths is the configured N for multipath/ECMP selection.
	// Populated from bgp/multipath/maximum-paths in the Stage 2 configure callback.
	// Default 1 = single best-path behavior (RFC 4271 §9.1.2, no ECMP).
	// Read-only after configure; no lock needed for atomic load.
	maximumPaths atomic.Uint32

	// routeClock stamps each stored route with the reading of the message
	// that last changed it, and each answered row with the reading it was read
	// at (rib_route_age.go). Set once by newRIBManager and never written after.
	routeClock routeClock

	// relaxASPath enables the "as-path-relax" multipath semantic.
	// When true, paths with the same AS-path length but different content are
	// considered equal-cost. When false (default), AS-path content must match.
	// Populated from bgp/multipath/relax-as-path in the Stage 2 configure callback.
	relaxASPath atomic.Bool

	// acceptOwn enables RFC 7611 ACCEPT_OWN handling (default false per Section 2.3).
	// Populated from bgp/accept-own in the Stage 2 configure callback.
	acceptOwn atomic.Bool

	// blackholeCfg holds the RFC 7999 honoring configuration, keyed by peer
	// remote IP and resolved across the bgp, group and peer levels in the Stage
	// 2 configure callback. A nil pointer or a missing key means the peer never
	// agreed to honor BLACKHOLE, which is the RFC 7999 Section 4 default, so an
	// unconfigured deployment pays one empty-map check per best-path change and
	// no wire scan. Stored whole so the read side needs no lock.
	//
	// The key is configjson.PeerConfigKey because a dynamic group's template is
	// keyed by the GROUP: its members have no address in the config document.
	// blackholeRouteTypeForBest resolves a member through peerMetadata.GroupName,
	// after the winner's own address misses.
	blackholeCfg atomic.Pointer[map[configjson.PeerConfigKey]blackholeConfig]

	// flowSpecRedirectCfg is the per-session switch of the
	// draft-simpson-idr-flowspec-redirect-02 Section 3 EBGP check, resolved
	// across the bgp, group and peer levels. nil, before any config, runs the
	// check everywhere, the draft's default.
	flowSpecRedirectCfg atomic.Pointer[flowSpecRedirectConfig]
	// inspectionPolicy is the immutable config of the named read-only
	// route inspection filters. Reload swaps it after applying the config.
	inspectionPolicy atomic.Pointer[policy.Registry]

	// srv6ResolvabilityCfg holds the RFC 9252 Section 5/6 local-policy bypass
	// rules for SRv6 Service SID resolvability across bgp, group, and peer
	// scopes. nil, before any config, enforces strict resolvability everywhere.
	srv6ResolvabilityCfg atomic.Pointer[srv6ResolvabilityConfig]

	// aggregateCfg holds the configured RFC 4271 Section 9.2.2.2 / RFC 9774
	// Section 5.2 route aggregation rules and local speaker identity. nil when
	// no aggregates are configured, keeping the hot path zero-alloc.
	aggregateCfg atomic.Pointer[aggregateConfig]
	// aggregatePublishMu serializes aggregate recomputation and publication
	// (Loc-RIB, BestChange, and peer UPDATE dispatch) so concurrent shard
	// updates cannot publish or withdraw out of order. The rule and the speaker
	// are read from aggregateCfg under it, because a reload can replace them
	// while a recomputation waits for it.
	aggregatePublishMu sync.Mutex
	// aggregateMarks holds the aggregates a running purge makes wait.
	aggregateMarks aggregateMarks
	// aggregateMu guards activeAggregates and aggregateHolders for concurrent
	// snapshot reads. Taken before peerMu where both are held.
	aggregateMu      sync.Mutex
	activeAggregates map[netip.Prefix]*synthesizedAggregate
	// aggregateHolders names, for each aggregate prefix, the peers that were
	// sent the aggregate and not yet withdrawn from. It outlives a session and
	// the aggregate itself, as the engine's copy of the announcement does.
	aggregateHolders map[netip.Prefix]map[uint64]aggregateDelivery
	// aggregateRetryWake wakes runAggregateRetries after a delivery failed or an
	// export policy changed. The worker makes it, so it is nil while no worker
	// runs. It holds one wake, which is enough: the worker reads every holder.
	// Guarded by aggregateMu.
	aggregateRetryWake chan struct{}
	// aggregateReasons holds the reason last logged for each aggregate that
	// could not be formed, so a recomputation with the same outcome logs
	// nothing. Guarded by aggregateMu.
	aggregateReasons map[netip.Prefix]string
	// aggregateReportWake wakes runAggregateReports after aggregateReasons
	// changed. The worker makes it, so it is nil while no worker runs. It holds
	// one wake, which is enough: the worker reads the whole map. Guarded by
	// aggregateMu.
	aggregateReportWake chan struct{}
	// localAddrsFn supplies the speaker's local interface addresses for
	// RFC 4271 Section 9.2.2.2 NEXT_HOP resolution. Nil defaults to
	// systemLocalInterfaceAddrs.
	localAddrsFn func() []netip.Addr

	// peerMu protects the peer-keyed maps ONLY: ribInPool (and bgpPeers), ribOut, peerUp,
	// peerMeta, retainedPeers, grState. bestPrev is sharded (see
	// bestprev_shard.go) and has its own per-shard locks. bestPathInterner
	// has its own per-table mutexes. Readers take peerMu.RLock for brief
	// map-level reads, then work on PeerRIB content under PeerRIB's own
	// lock. Elections take bestPrev shard.mu before peerMu.RLock. A writer MUST
	// release peerMu before taking any bestPrev shard or interner lock.
	peerMu sync.RWMutex

	// lastMetricsInPeers / lastMetricsOutPeers track peer labels emitted in the
	// previous updateMetrics cycle. Peers that disappear from ribInPool/ribOut
	// get their GaugeVec label deleted, preventing stale Prometheus series.
	lastMetricsInPeers  map[string]bool
	lastMetricsOutPeers map[string]bool

	// lastMetricsBestprev tracks (family, shard) label pairs emitted in
	// the previous cycle so ze_rib_bestprev_shard_depth series for
	// vanished combos are actively deleted rather than left stale. Keyed
	// on a struct so family strings containing separator characters
	// cannot confuse the split on delete.
	lastMetricsBestprev map[bestprevLabelKey]bool

	// vrfLeaks holds BGP routes leaked into this RIBManager from other active
	// network instances (Option B2), protected by peerMu.
	vrfLeaks *vrfLeakStore
	// hasImporters reports whether at least one target VRF imports from r.
	hasImporters atomic.Bool
	// onLeakChange projects captured native best changes after releasing sh.mu.
	onLeakChange func(leakSnapshot)
	// resolveSourceTableDistance resolves next-hop reachability in a source
	// instance's routing table when gathering leaked candidates.
	resolveSourceTableDistance func(tableID uint32, nextHop netip.Addr) igpcost.Distance
}

// runMetricsLoop periodically updates RIB route count gauges.
// Runs until ctx is canceled.
func (r *RIBManager) runMetricsLoop(ctx context.Context) {
	ticker := time.NewTicker(metricsUpdateInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.updateMetrics()
		}
	}
}

// updateMetrics refreshes RIB route count gauges from current state and polls
// shared attribute table counters. Used by standalone managers and unit tests;
// the multi-VRF ribPlugin calls updateInstanceMetrics per instance and
// updatePoolMetrics once per cycle.
func (r *RIBManager) updateMetrics() {
	m := metricsPtr.Load()
	if m == nil {
		return
	}
	r.updateInstanceMetrics(m)
	updatePoolMetrics(m)
}

// updateInstanceMetrics refreshes all network_instance-scoped RIB gauges for r.
// Deletes Prometheus labels for peers and shards that disappeared since the
// previous cycle so long-running daemons accumulate no stale series.
func (r *RIBManager) updateInstanceMetrics(m *ribMetrics) {
	inst := r.metricInstance()

	r.peerMu.RLock()

	// Prometheus labels are strings (external boundary), so the tracking
	// maps stay string-keyed; netip.Addr keys convert once per cycle here.
	currentIn := make(map[string]bool)
	inCounts := make(map[string]int)
	totalIn := 0
	for _, peerRIB := range r.bgpPeers {
		count := peerRIB.Len()
		label := peerRIB.PeerAddr()
		inCounts[label] += count
		currentIn[label] = true
		totalIn += count
	}
	for _, protoPeers := range r.ribInPool {
		for peer, peerRIB := range protoPeers {
			count := peerRIB.Len()
			inCounts[peer] += count
			currentIn[peer] = true
			totalIn += count
		}
	}

	for peer, count := range inCounts {
		m.routesInVec.With(peer, inst).Set(float64(count))
	}
	currentOut := make(map[string]bool, r.ribOut.PeerCount())
	totalOut := 0
	outCounts := make(map[string]int)
	r.ribOut.RangePeers(func(peer uint64) bool {
		count := r.ribOut.PeerLen(peer)
		address, known := r.peerAddressLocked(peer)
		if !known {
			return true
		}
		label := address.String()
		outCounts[label] += count
		currentOut[label] = true
		totalOut += count
		return true
	})

	r.peerMu.RUnlock()

	for label, count := range outCounts {
		m.routesOutVec.With(label, inst).Set(float64(count))
	}

	r.updateSelectedMetrics(m)

	// Best-path interner occupancy. Read outside r.peerMu via the interner's
	// own per-table locks; the snapshot is point-in-time but stable because
	// reverse tables are append-only (indices never shrink).
	var internerPeers, internerNextHops, internerMetrics int
	if r.bestPathInterner != nil {
		internerPeers, internerNextHops, internerMetrics = r.bestPathInterner.internerSize()
	}

	// Delete stale peer labels (peers removed since last cycle)
	for peer := range r.lastMetricsInPeers {
		if !currentIn[peer] {
			m.routesInVec.Delete(peer, inst)
		}
	}
	for peer := range r.lastMetricsOutPeers {
		if !currentOut[peer] {
			m.routesOutVec.Delete(peer, inst)
		}
	}
	r.lastMetricsInPeers = currentIn
	r.lastMetricsOutPeers = currentOut

	m.routesIn.With(inst).Set(float64(totalIn))
	m.routesOut.With(inst).Set(float64(totalOut))

	m.bestpathInternerSize.With("peers", inst).Set(float64(internerPeers))
	m.bestpathInternerSize.With("nexthops", inst).Set(float64(internerNextHops))
	m.bestpathInternerSize.With("metrics", inst).Set(float64(internerMetrics))

	// Per-shard depth of the bestPrev sharded store. Walks every family
	// and every shard under per-shard read locks. Track emitted label
	// combos so (family, shard) series for a vanished family are deleted
	// rather than left stale at their last value. Single-goroutine
	// invariant: updateInstanceMetrics is only called from the metrics loop,
	// so r.lastMetricsBestprev needs no mutex.
	currentBestprev := make(map[bestprevLabelKey]bool)
	if r.bestPrev != nil {
		for _, fam := range r.bestPrev.familyList() {
			depths := r.bestPrev.shardDepth(fam)
			famStr := fam.String()
			for shardIdx, depth := range depths {
				shardStr := bestprevShardLabel(shardIdx)
				m.bestprevShardDepth.With(famStr, shardStr, inst).Set(float64(depth))
				currentBestprev[bestprevLabelKey{family: famStr, shard: shardStr}] = true
			}
		}
	}
	for key := range r.lastMetricsBestprev {
		if !currentBestprev[key] {
			m.bestprevShardDepth.Delete(key.family, key.shard, inst)
		}
	}
	r.lastMetricsBestprev = currentBestprev
}

// updatePoolMetrics reads the counts of the attribute tables, which all network
// instances share, once per metrics cycle.
func updatePoolMetrics(m *ribMetrics) {
	for _, table := range pool.AllNamedPools() {
		figures := table.Figures()
		m.poolInternTotal.With(table.Name()).Set(float64(figures.Stored))
		m.poolDedupHits.With(table.Name()).Set(float64(figures.Hits))
		m.poolSlotsUsed.With(table.Name()).Set(float64(figures.Live))
	}
}

// bgpProtocolID is the canonical ProtocolID for BGP under the shared
// redistevents registry. Registered at package init so every RIBManager
// shares the same numeric identity when it publishes into Loc-RIB.
var bgpProtocolID = redistevents.RegisterProtocol(protocolNameBGP, redistevents.DrainedBy("bgp"))

var bmpProtocolID = redistevents.RegisterProtocol("bmp", redistevents.NoDrain("monitoring collector; installs no forwarding routes"))

// SetLocRIB wires the shared cross-protocol Loc-RIB into the RIBManager.
// Every BGP best-path change will be mirrored into loc so non-BGP
// consumers (sysrib, FIB, observability) can see one consistent view.
// Also registers the forward-handle observability subscriber so
// operators can see (at debug level) when a Change carries a non-nil
// Forward (i.e., the BGP producer attached a wire-byte handle).
// Safe for concurrent access. Nil disables future mirror operations; an operation
// that already loaded loc may finish on that shared RIB. Plugin shutdown MUST
// drain SDK delivery before calling SetLocRIB(nil), so accepted withdrawals finish.
func (r *RIBManager) SetLocRIB(loc *locrib.RIB) {
	r.peerMu.Lock()
	if r.locRIB.Load() == loc {
		r.peerMu.Unlock()
		return
	}
	unsubscribe := r.unsubForwardObs
	tracker := r.forwardTracker
	r.unsubForwardObs = nil
	r.forwardTracker = nil
	r.locRIB.Store(loc)
	if loc != nil {
		r.unsubForwardObs = observeForwardHandles(loc)
		r.forwardTracker = newForwardStateTracker(loc)
	}
	r.peerMu.Unlock()
	if loc != nil {
		r.removeLeftAggregates(loc)
	}

	// Never join a consumer under peerMu: its callbacks can re-enter the RIB.
	if unsubscribe != nil {
		unsubscribe()
	}
	if tracker != nil {
		tracker.Stop()
	}
}

// newRIBManager returns a fully-initialized RIBManager bound to the given SDK
// plugin handle. Every map and the shared bestPathInterner are allocated, and
// maximumPaths is pre-set to the RFC 4271 single best-path default so that
// any consumer reading it before Stage 2 configure delivery sees 1, not the
// atomic zero value (no "ECMP disabled" race at boot).
//
// Tests pass a plugin handle wired to a closed net.Pipe (see newTestRIBManager).
// This is the only constructor; bypassing it with a zero-value struct literal
// panics on the first intern call against the nil map.
func newRIBManager(plugin *sdk.Plugin) *RIBManager {
	r := &RIBManager{
		tableID: rpc.DefaultRouteTableID,
		plugin:  plugin,
		ribInPool: map[redistevents.ProtocolID]map[string]*storage.PeerRIB{
			bmpProtocolID: make(map[string]*storage.PeerRIB),
		},
		bgpPeers:         make(map[uint64]*storage.PeerRIB),
		replaySessions:   make(map[replayDestSession]*replaySessionTracker),
		peerUp:           make(map[uint64]bool),
		peerNames:        make(map[uint64]string),
		peerMeta:         make(map[uint64]*peerMetadata),
		sourceApplied:    make(map[uint64]sourceApplied),
		retainedPeers:    make(map[uint64]bool),
		grState:          make(map[uint64]*peerGRState),
		borrActive:       make(map[uint64]map[family.Family]bool),
		bestPrev:         newBestPrevShards(),
		bestPathInterner: newBestPrevInterner(),
		routeClock:       newRouteClock(clock.RealClock{}),
		vrfLeaks:         newVRFLeakStore(),
		forkBatches:      &forkedBatches{},
		feedFailure:      new(atomic.Pointer[error]),

		selfNextHopsMoved: make(chan struct{}, 1),
	}
	r.maximumPaths.Store(1)
	r.selectionDefer.onSettled = r.selectionFamilyReleased
	return r
}

// ribApplyBudgetSecs is the apply budget the rib declares, in seconds
// (sdk.Registration.ApplyBudget in runRIBPlugin).
const ribApplyBudgetSecs = 60

// runRIBPlugin runs the single-process multi-VRF RIB plugin using the SDK RPC protocol.
// This is the in-process entry point called via InternalPluginRunner.
func runRIBPlugin(conn net.Conn) int {
	logger().Debug("bgp rib plugin starting (RPC)")

	p := sdk.NewWithConn("bgp-rib", conn)
	defer func() { _ = p.Close() }()

	// Populate the command table before creating the runtime. init() has
	// already built it, through commandDecls(), and sync.Once makes this the
	// cheap restatement of the requirement rather than a second build.
	registerBuiltinCommands()

	ctx, cancel := sdk.SignalContext()
	rp := newRIBPlugin(ctx, p, !p.IsInternal())
	defer rp.shutdown()
	defer cancel()

	// Register Stage 1 callback declarations before Run so declare-registration
	// derives CurrentSelection and OriginIntake; each routes by NetworkInstance
	// to the matching RIBManager initialized in Stage 2 OnConfigure.
	p.OnCurrentSelection(rp.handleCurrentSelection)
	p.OnOriginIntake(rp.handleOriginIntake)

	// RFC 8212 Section 3: the source-policy lifecycle (source_policy.go).
	p.OnSourcePolicy(rp.handleSourcePolicy)
	p.OnDoctorCheck(rp.doctorCheck)

	// Structured event handler for DirectBridge delivery.
	// Eliminates JSON round-trip: routes by NetworkInstance to ribs[instance].
	p.OnStructuredEvent(func(events []any) error {
		for _, event := range events {
			se, ok := event.(*rpc.StructuredEvent)
			if !ok || se.PeerAddress == "" {
				continue
			}
			rp.dispatchStructured(se)
		}
		return nil
	})

	// Fallback: JSON event handler for non-DirectBridge delivery (external plugins).
	p.OnEvent(func(jsonStr string) error {
		rp.dispatchText(jsonStr)
		return nil
	})

	// Register instance-aware command handler for bgp-rib plugin commands.
	p.OnExecuteInstanceCommand(rp.handleExecuteCommand)

	// Config: maximum-paths, relax-as-path, RFC 7999 honoring rules, SRv6
	// resolvability bypass, aggregates, and AS notation across default and
	// every configured named network instance (config_tx.go).
	configTx := rp.newConfigTx()
	configTx.Register(p)
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		if err := rp.initRuntime(); err != nil {
			return err
		}
		return configTx.Configure(sections)
	})
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		return rp.applyConfigTx(configTx)
	})
	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*rpc.ConfigOperationApplyOutput, error) {
		return rp.handleConfigOperationApply(&input)
	})
	p.OnConfigOperationRollback(rp.handleConfigOperationRollback)
	p.OnConfigOperationCommit(rp.handleConfigOperationCommit)
	p.OnConfigComplete(rp.handleConfigComplete)

	// Event subscriptions come from Stage 1 Receives (ribBusReceives in
	// register.go), activated atomically at Stage 5 before SignalAPIReady.
	p.SetEventFormat("full")
	p.SetEnvelope(true)

	// Start ONE worker of the attribute tables, ONE shared metrics loop, and
	// per-instance workers after 5-stage startup completes.
	p.OnStarted(func(ctx context.Context) error {
		if defaultMgr, ok := rp.ribForInstance(""); ok {
			if err := defaultMgr.announceFlowSpecGate(); err != nil {
				logger().Error("bgp-rib: flowspec-gate not announced: a process without this RIB's lookup forwards and replays no FlowSpec rule",
					"code", codeDoctorBGPRIBGateUnannounced, "fix", defaultMgr.advertiseRepair(), "error", err)
			}
			if err := defaultMgr.askGateOwners(); err != nil {
				logger().Error("bgp-rib: gate-query not sent: a validation gate enabled before this RIB subscribed stays unknown here",
					"code", codeDoctorBGPRIBGateUnannounced, "fix", defaultMgr.advertiseRepair(), "error", err)
			}
			if defaultMgr.forkRIB != nil {
				if _, err := p.RouteMetrics(ctx, rpc.DefaultRouteTableID, nil); err != nil {
					return fmt.Errorf("bgp-rib requires engine next-hop metrics: %w", err)
				}
			}
		}
		if err := rp.startWorkers(ctx); err != nil {
			return err
		}
		rp.startL3VPN(ctx)
		rp.settleMetricPeers()
		return nil
	})

	p.OnEventSettlement(rp.settleEvents)
	err := p.Run(ctx, &sdk.Registration{
		// Receive BGP policy (default and named instances), system distances,
		// network cross-instance imports, and global policy definitions at Stage 2
		// and on reload.
		WantsConfig: []string{configRootBGP, instanceRootBGP, configRootRIB, policy.RootName, ni.ConfigRoot},
		ConfigOperations: []rpc.ConfigOperationDecl{
			{
				Root:       instanceRootBGP,
				Decompose:  false,
				Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
			},
		},
		Commands:            commandDecls(),
		Dissemination:       disseminationDecls(),
		Sends:               ribBusSends(),
		Receives:            ribBusReceives(),
		SignalsSessionReady: true,
		FencesLiveForwards:  true,
		DoctorChecks:        ribDoctorDeclarations(),
		ApplyBudget:         ribApplyBudgetSecs,
	})
	// Run reads the connection that a failed metric feed or routeClient closed as a
	// clean stop.
	if cause := rp.feedFailure.Load(); cause != nil {
		err = errors.Join(err, *cause)
	}
	if err != nil {
		logger().Error("bgp rib plugin failed", "error", err)
		return 1
	}

	return 0
}

// updateRoute clears the route-update cursor for matching peers via the engine.
func (r *RIBManager) updateRoute(peerSelector string) {
	r.updateRouteContext(context.Background(), peerSelector)
}

func (r *RIBManager) updateRouteContext(parent context.Context, peerSelector string) {
	const command = "update cursor done"
	if r.updateHook != nil {
		r.updateHook(command, nil)
		return
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	_, _, err := r.plugin.UpdateRouteRequest(ctx, rpc.UpdateRouteInput{
		NetworkInstance: r.networkInstance,
		PeerSelector:    peerSelector,
		Command:         command,
	})
	if err != nil {
		r.reportForwardRefused(forwardOpUpdateRoute, peerSelector, "", err)
	}
}

// updateRouteWithMeta sends a route update command with metadata to matching peers.
// Lifecycle withdrawals use this path without received announcement provenance.
func (r *RIBManager) updateRouteWithMeta(peerSelector, command string, meta map[string]any) error {
	return r.updateRouteWithProvenance(peerSelector, command, meta, 0)
}

// updateRouteWithProvenance sends retained bytes with their original source
// policy epoch. The caller MUST supply the epoch stored with those bytes.
func (r *RIBManager) updateRouteWithProvenance(peerSelector, command string, meta map[string]any, sourcePolicyEpoch uint64) error {
	return r.updateRouteWithProvenanceContext(context.Background(), peerSelector, command, meta, sourcePolicyEpoch)
}

func (r *RIBManager) updateRouteWithProvenanceContext(parent context.Context, peerSelector, command string, meta map[string]any, sourcePolicyEpoch uint64) error {
	return r.updateRouteRequest(parent, rpc.UpdateRouteInput{
		PeerSelector: peerSelector, Command: command, Meta: meta, SourcePolicyEpoch: sourcePolicyEpoch,
	})
}

// updateRouteWithMetaContext is updateRouteWithMeta under a caller's context,
// so a caller that owns a lifecycle can cancel the RPC in flight.
func (r *RIBManager) updateRouteWithMetaContext(parent context.Context, peerSelector, command string, meta map[string]any) error {
	return r.updateRouteRequest(parent, rpc.UpdateRouteInput{PeerSelector: peerSelector, Command: command, Meta: meta})
}

// updateRouteRequest bounds a command RPC by the caller's lifecycle context.
func (r *RIBManager) updateRouteRequest(parent context.Context, input rpc.UpdateRouteInput) error {
	_, err := r.updateRouteRequestResult(parent, input)
	if err != nil {
		if reportsForwardRefusal(input, err) {
			r.reportForwardRefused(forwardOpUpdateRoute, input.PeerSelector, "", err)
		}
	}
	return err
}

// updateRouteRequestResult is updateRouteRequest with the engine's whole answer,
// and it reports nothing: its caller decides whether a refusal is a failure.
func (r *RIBManager) updateRouteRequestResult(parent context.Context, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
	if r.updateRefuseHook != nil {
		if err := r.updateRefuseHook(input); err != nil {
			return nil, err
		}
	}
	if input.PeerMarker != "" {
		if r.dispatchHook != nil {
			var tb textbuf.Buffer
			r.dispatchHook(tb.Str("request peer ").Str(input.PeerSelector).Byte(' ').Str(input.PeerMarker).Byte(' ').Str(input.MarkerFamily).String())
			return &rpc.UpdateRouteOutput{}, nil
		}
	}
	if r.updateAnswerHook != nil {
		return r.updateAnswerHook(input)
	}
	if r.updateHook != nil {
		r.updateHook(input.Command, input.Meta)
		return &rpc.UpdateRouteOutput{}, nil
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if input.DestinationSession != 0 {
		// A bound marker reaches the same engine as the replay transactions that
		// follow it (defaultReplaySend). Production has one sender for both.
		if r.replaySendHook != nil {
			return r.replaySendHook(ctx, input)
		}
	}
	return r.sendUpdateRouteRequestResult(ctx, input)
}

// dispatchPeerAction sends a peer lifecycle or route-refresh command through the
// engine command dispatcher. These commands (plugin session ready, borr, eorr)
// live under the "request peer <sel>" YANG path (ze-peer-cmd, ze-refresh-cmd),
// NOT the route-injection "peer <sel>" path that updateRoute targets, so they
// must go through dispatch-command rather than the update-route RPC.
func (r *RIBManager) dispatchPeerAction(peerSelector, action string) {
	command := "request peer " + peerSelector + " " + action
	if r.dispatchHook != nil {
		r.dispatchHook(command)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	status, _, err := r.plugin.DispatchCommandInInstance(ctx, r.networkInstance, command)
	if err != nil {
		r.reportForwardRefused(forwardOpDispatchPeerAction, peerSelector, action, err)
		return
	}
	if status == statusError {
		r.reportForwardRefused(forwardOpDispatchPeerAction, peerSelector, action, errors.New("engine returned status error"))
	}
}

// dispatch routes an event to the appropriate handler.
func (r *RIBManager) dispatch(event *Event) {
	eventType := event.GetEventType()
	logger().Debug("dispatch event", "eventType", eventType, "peer", event.GetPeerAddress())

	switch eventType {
	case rpc.EventKindSent:
		r.handleSent(event)
	case rpc.EventKindUpdate:
		// Received UPDATE from peer
		r.handleReceived(event)
	case rpc.EventKindState:
		r.handleState(event)
	case rpc.EventKindRefresh:
		// RFC 7313: Normal route refresh request - resend Adj-RIB-Out with markers
		r.handleRefresh(event)
	case rpc.EventKindBoRR:
		// RFC 7313 Section 4: Beginning of Route Refresh from peer - mark family stale
		r.handleBoRR(event)
	case rpc.EventKindEoRR:
		// RFC 7313 Section 4: End of Route Refresh from peer - purge remaining stale routes
		r.handleEoRR(event)
	case rpc.EventKindNegotiated:
		r.noteRouteRefresh(event.PeerOwner, event.RouteRefresh)
	case rpc.EventKindUnspecified, rpc.EventKindOpen, rpc.EventKindNotification,
		rpc.EventKindKeepalive, rpc.EventKindEOR,
		rpc.EventKindUpdateFiltered, rpc.EventKindUpdatePrePolicyOut, rpc.EventKindCount:
		// These events do not change the RIB.
	default:
		// The plugin event set is open; unknown events do not change the RIB.
	}
}

// handleSent processes sent UPDATE events.
// Stores routes in ribOut for replay on reconnect.
func (r *RIBManager) handleSent(event *Event) {
	r.noteEndOfRIBBody(event.PeerOwner, event.DestinationSession, event.GetRawUpdateBytes())
	defer r.noteSentApplied(event.PeerOwner, event.DestinationSession, event.GetMsgID())
	if _, lifecycle := event.RouteMeta["rib-lifecycle"]; lifecycle {
		return
	}
	transition := event.ReplayTransition
	isTransition := transition == bgptypes.ReplayTransitionPolicyWithdrawn ||
		transition == bgptypes.ReplayTransitionPolicyRestored
	if _, replay := event.RouteMeta[metaKeyReplay]; replay {
		if !isTransition {
			return
		}
	}
	msgID := event.GetMsgID()
	logger().Debug("handleSent", "peer", event.GetPeerAddress(), "msgID", msgID, "familyOps", len(event.FamilyOps))

	if event.GetPeerAddress() == "" {
		logger().Debug("handleSent: empty peer address, skipping")
		return
	}
	address, err := parsePeerAddr(event.GetPeerAddress())
	if err != nil {
		logger().Warn("sent event dropped", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		r.reportInternalDefect("sent-event/"+event.GetPeerAddress(), "sent event dropped due to invalid peer address", err)
		return
	}
	destinationOwner := event.PeerOwner
	if destinationOwner == 0 {
		return
	}
	if isTransition {
		r.handleSentReplayTransition(event, destinationOwner, msgID, transition)
		return
	}
	sourcePaths, sourceErr := sentPathSources(event.RouteMeta)
	if sourceErr != nil {
		logger().Warn("sent source provenance dropped", "code", diagnostic.CodeDoctorInternalDefect, "error", sourceErr)
		r.reportInternalDefect("sent-provenance/"+address.String(), "sent source provenance dropped", sourceErr)
		return
	}
	sourceID, _ := sentUint32(event.RouteMeta["source-id"])
	sourceOwner := sentSourceOwner(event.RouteMeta)
	localOrigin, _ := event.RouteMeta[bgptypes.SourceLocalMeta].(bool)

	// Full events carry native bytes even when the family has no text projection.
	// Store wire bytes BEFORE acquiring peerMu, so that no block is stored under
	// that lock. When the stop-drain rewrite modified the wire body, the sent event
	// carries the undrained egress attribute block U in undrained-attributes; ribOut
	// stores U so replays always start from U while BMP/MRT keep the wire bytes.
	rawHex := event.GetRawAttributesHex()
	var sentBlock []byte
	undrainedBytes, undrainedErr := event.GetUndrainedAttributesBytes()
	if undrainedErr == nil {
		sentBlock = undrainedBytes
	}
	if len(sentBlock) == 0 && rawHex != "" {
		if rawBytes, err := hex.DecodeString(rawHex); err == nil {
			sentBlock = rawBytes
		}
	}
	if len(sentBlock) == 0 {
		sentBlock = packEventAttrs(event, firstAddNextHop(event))
	}
	sentRef, sentStored := r.storeSentBlock(address.String(), sentBlock)
	// Every entry stored below takes a reference of its own.
	defer pool.ReleaseSent(sentRef)
	// The export input beside the sent view, stored before peerMu too. An
	// absent raw.attributes (and undrained-attributes) is an empty sent block,
	// so an input that shares it is empty: packEventAttrs above is a display
	// reconstruction, never input.
	if event.PrePolicyErr != nil {
		logger().Warn(sentInputUnrecorded+": the event's pre-policy members do not decode",
			"code", codeDoctorBGPSelectedOutput, "network-instance", r.networkInstance, "peer", event.GetPeerAddress(),
			"error", event.PrePolicyErr, "fix", r.sentInputFix(address.String()))
	}
	sentAttrsEmpty := rawHex == "" && len(undrainedBytes) == 0
	var input sentInput // None beside a sent view that is not stored (ribOutEntry.forgetBlocks).
	if sentStored {
		input = r.newSentInput(address.String(), event.PrePolicy, sentAttrsEmpty, event.RouteMeta)
	}
	defer input.release()

	var sourcePeer string
	if event.RouteMeta != nil {
		sourcePeer, _ = event.RouteMeta["source-peer"].(string)
	}
	sourceMessageID := parseLosslessSourceMessageID(event)
	configStatic, _ := event.RouteMeta[bgptypes.ConfigStaticMeta].(bool)
	nextHopSelf, _ := event.RouteMeta[bgptypes.NextHopSelfMeta].(bool)
	selected, _ := event.RouteMeta[bgptypes.SelectedMeta].(bool)
	directOrigin, _ := event.RouteMeta[bgptypes.DirectOriginMeta].(bool)
	_, replay := event.RouteMeta[metaKeyReplay]
	_, recovery := event.RouteMeta[bgptypes.RecoveryWriteMeta]
	var staleLevel uint8 // Zero for every other write: mark-stale raises those copies.
	if recovery {
		staleLevel = recoveryWriteLevel(event.RouteMeta)
	}

	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	r.recordSentDestinationLocked(destinationOwner, address)

	for _, fam := range event.RawWithdrawnFamilies() {
		withdrawn, err := event.GetRawWithdrawnBytes(fam)
		if err != nil {
			warnSentRawUndecodable(address, fam, err)
			continue
		}
		r.removeSentNLRIs(destinationOwner, fam, withdrawn, event.AddPath[fam])
	}
	for _, fam := range event.RawNLRIFamilies() {
		nlri, err := event.GetRawNLRIBytes(fam)
		if err != nil {
			warnSentRawUndecodable(address, fam, err)
			continue
		}
		template := ribOutEntry{MsgID: msgID, DestinationSession: event.DestinationSession, AttrHandle: sentRef, refused: !sentStored, ConfigStatic: configStatic, NextHopSelf: nextHopSelf, Selected: selected, DirectOrigin: directOrigin, SourceMessageID: sourceMessageID,
			SourcePolicyEpoch: event.SourcePolicyEpoch,
			NextHop:           sentFamilyNextHop(event, fam), SourceID: sourceID, SourceOwner: sourceOwner, SourceConnectionID: sentSourceConnection(event.RouteMeta),
			LocalOrigin: localOrigin, StaleLevel: staleLevel}
		input.stamp(&template, fam)
		r.storeSentEntries(destinationOwner, fam, nlri, event.AddPath[fam],
			template, sourcePeer, replay, recovery, sourcePaths, 0)
	}

	followed := !recovery && r.lifecycleFollowedLocked(sourceOwner, sourceMessageID)
	for fam, ops := range event.FamilyOps {
		var ordinal uint32
		sourceIndex := 0
		for _, op := range ops {
			switch op.Action {
			case routeaction.Add:
				if rawStored(event.GetRawNLRIBytes, fam) {
					continue
				}
				for _, nlriVal := range op.NLRIs {
					prefix, pathID := parseNLRIValue(nlriVal)
					if prefix == "" {
						logger().Warn("sent: invalid nlri value", "code", diagnostic.CodeDoctorInternalDefect, "peer", destinationOwner, "family", fam)
						r.reportInternalDefect("sent-nlri/"+fam.String(), "sent event carried empty NLRI value", nil)
						continue
					}
					pfx, err := netip.ParsePrefix(prefix)
					if err != nil {
						logger().Warn("sent: invalid prefix", "code", diagnostic.CodeDoctorInternalDefect, "peer", destinationOwner, "prefix", prefix)
						r.reportInternalDefect("sent-prefix/"+prefix, "sent event carried invalid prefix", err)
						continue
					}
					key := ribOutKey{Prefix: pfx.Masked(), PathID: pathID}
					stored := ribOutEntry{
						MsgID:              msgID,
						DestinationSession: event.DestinationSession,
						AttrHandle:         sentRef,
						refused:            !sentStored,
						ConfigStatic:       configStatic,
						NextHopSelf:        nextHopSelf,
						Selected:           selected,
						DirectOrigin:       directOrigin,
						AddPath:            event.AddPath[fam] || sentNLRIHasPathID(nlriVal),
						NextHop:            op.NextHop,
						SourcePeer:         sourcePeer,
						SourceMessageID:    sourceMessageID,
						SourcePolicyEpoch:  event.SourcePolicyEpoch,
						SourceID:           sourceID,
						SourceOwner:        sourceOwner,
						SourceConnectionID: sentSourceConnection(event.RouteMeta),
						LocalOrigin:        localOrigin,
						StaleLevel:         staleLevel,
					}
					input.stamp(&stored, fam)
					setSentPathSource(&stored, fam, ordinal, sourcePaths, &sourceIndex)
					ordinal++
					stored.addRefs()
					old, existed := r.ribOut.Set(destinationOwner, fam, key, stored)
					if existed {
						old.release()
					}
					r.supersedePendingForSentLocked(destinationOwner, event.DestinationSession, fam, key, stored.AddPath)
					r.noteSentPathIDLocked(destinationOwner, fam, key.PathID)
					if recovery {
						r.projectRecoveryWriteLocked(destinationOwner, fam, key)
					}
					if followed {
						r.projectForwardedWriteLocked(destinationOwner, fam, key)
					}
				}
				r.ribOut.PruneEmpty(destinationOwner, fam)
			case routeaction.Del:
				if rawStored(event.GetRawWithdrawnBytes, fam) {
					continue
				}
				if !r.ribOut.HasFamily(destinationOwner, fam) {
					continue
				}
				for _, nlriVal := range op.NLRIs {
					prefix, pathID := parseNLRIValue(nlriVal)
					if prefix == "" {
						continue
					}
					pfx, err := netip.ParsePrefix(prefix)
					if err != nil {
						continue
					}
					key := ribOutKey{Prefix: pfx.Masked(), PathID: pathID}
					addPath := event.AddPath[fam] || sentNLRIHasPathID(nlriVal)
					if old, exists := r.ribOut.Delete(destinationOwner, fam, key); exists {
						addPath = old.AddPath
						old.release()
					}
					r.supersedePendingForSentLocked(destinationOwner, event.DestinationSession, fam, key, addPath)
				}
			case routeaction.Unspecified, routeaction.Update, routeaction.Withdraw:
				// Only Add and Del change this sent-route inventory.
			default:
				// The plugin action set is open; unknown actions leave routes unchanged.
			}
		}
	}
}

// handleSentReplayTransition applies writer-owned policy-withdrawn or
// policy-restored feedback from a format=full JSON sent event.
func (r *RIBManager) handleSentReplayTransition(event *Event, destinationOwner, msgID uint64, transition string) {
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	if transition == bgptypes.ReplayTransitionPolicyWithdrawn {
		for _, fam := range event.RawWithdrawnFamilies() {
			withdrawn, err := event.GetRawWithdrawnBytes(fam)
			if err != nil {
				continue
			}
			addPath := event.AddPath[fam]
			for _, key := range sentTransitionNLRIKeys(fam, withdrawn, addPath, true) {
				r.handleReplayTransitionSentLocked(destinationOwner, event.DestinationSession, msgID, event.ReplayPriorReceipt, transition, fam, key, addPath)
			}
		}
		for fam, ops := range event.FamilyOps {
			if rawStored(event.GetRawWithdrawnBytes, fam) {
				continue
			}
			for _, op := range ops {
				if op.Action != routeaction.Del {
					continue
				}
				for _, nlriVal := range op.NLRIs {
					prefix, pathID := parseNLRIValue(nlriVal)
					pfx, err := netip.ParsePrefix(prefix)
					if err != nil {
						continue
					}
					key := ribOutKey{Prefix: pfx.Masked(), PathID: pathID}
					addPath := event.AddPath[fam] || sentNLRIHasPathID(nlriVal)
					r.handleReplayTransitionSentLocked(destinationOwner, event.DestinationSession, msgID, event.ReplayPriorReceipt, transition, fam, key, addPath)
				}
			}
		}
		return
	}
	for _, fam := range event.RawNLRIFamilies() {
		nlriBytes, err := event.GetRawNLRIBytes(fam)
		if err != nil {
			continue
		}
		addPath := event.AddPath[fam]
		for _, key := range sentTransitionNLRIKeys(fam, nlriBytes, addPath, false) {
			r.handleReplayTransitionSentLocked(destinationOwner, event.DestinationSession, msgID, event.ReplayPriorReceipt, transition, fam, key, addPath)
		}
	}
	for fam, ops := range event.FamilyOps {
		if rawStored(event.GetRawNLRIBytes, fam) {
			continue
		}
		for _, op := range ops {
			if op.Action != routeaction.Add {
				continue
			}
			for _, nlriVal := range op.NLRIs {
				prefix, pathID := parseNLRIValue(nlriVal)
				pfx, err := netip.ParsePrefix(prefix)
				if err != nil {
					continue
				}
				key := ribOutKey{Prefix: pfx.Masked(), PathID: pathID}
				addPath := event.AddPath[fam] || sentNLRIHasPathID(nlriVal)
				r.handleReplayTransitionSentLocked(destinationOwner, event.DestinationSession, msgID, event.ReplayPriorReceipt, transition, fam, key, addPath)
			}
		}
	}
}

// sentNLRIHasPathID preserves an explicitly encoded identifier zero.
func sentNLRIHasPathID(value any) bool {
	fields, ok := value.(map[string]any)
	if !ok {
		return false
	}
	_, present := fields["path-id"]
	return present
}

// sentFamilyNextHop restores the MP next hop omitted from raw.attributes by JSON.
func sentFamilyNextHop(event *Event, fam family.Family) string {
	for _, op := range event.FamilyOps[fam] {
		if op.Action == routeaction.Add {
			return op.NextHop
		}
	}
	return ""
}

// handleReceived processes received UPDATE events from peers.
// Stores routes in pool storage (Adj-RIB-In).
// Requires format=full (raw-attributes, raw-nlri fields).
func (r *RIBManager) handleReceived(event *Event) {
	if event.GetPeerAddress() == "" {
		r.noteReceivedDrop(receivedDropBadPeerAddress, "", nil)
		return
	}
	peerAddr, err := parsePeerAddr(event.GetPeerAddress())
	if err != nil {
		r.noteReceivedDrop(receivedDropBadPeerAddress, event.GetPeerAddress(), err)
		return
	}
	committed := false
	storeApplied := false
	defer func() {
		if !committed {
			r.failSourceProcessed(peerAddr, event.PeerOwner, event.ConnectionID)
		}
	}()
	// An UPDATE arrives only in Established, where the peer's AS is always
	// negotiated. One without it is a Ze defect, and iBGP or eBGP cannot be
	// decided for its routes, so it is refused rather than stored under AS 0.
	// handleReceivedStructured (rib_structured.go) refuses the same event.
	remoteAS, err := event.GetPeerASN()
	if err != nil {
		r.noteReceivedDrop(receivedDropNoPeerAS, event.GetPeerAddress(), err)
		return
	}
	peerAS, peerASKnown := remoteAS.ASN()
	if !peerASKnown {
		r.noteReceivedDrop(receivedDropNoPeerAS, event.GetPeerAddress(), nil)
		return
	}

	if len(event.FamilyOps) == 0 {
		if !r.validEmptyReceived(event) {
			return
		}
		committed = true
		r.noteSourceProcessed(peerAddr, event.PeerOwner, event.ConnectionID, event.GetMsgID())
		return
	}

	// Require raw fields (format=full or structured byte path)
	hasRawFields := event.RawAttributes != "" || len(event.RawNLRI) > 0 || len(event.RawWithdrawn) > 0 ||
		len(event.RawAttributeBytes) > 0 || len(event.RawNLRIBytes) > 0 || len(event.RawWithdrawnBytes) > 0
	if !hasRawFields {
		r.noteReceivedDrop(receivedDropMissingRawFields, event.GetPeerAddress(), nil)
		return
	}
	source, err := r.sourceLeases.acquire(context.Background(), peerAddr, event.PeerOwner, event.SourceReceipt, event.ConnectionID)
	if err != nil {
		r.sourceLeases.reportFailures(context.Background())
		return
	}
	defer source.Release()
	if event.PeerOwner == 0 {
		return // A passive unrecorded event cannot select a source store.
	}

	r.peerMu.Lock()
	if r.stopping {
		r.peerMu.Unlock()
		return
	}
	if !r.sourceUpdateCurrentLocked(event.PeerOwner, peerAddr, event.ConnectionID) {
		r.peerMu.Unlock()
		return
	}
	var retiredStages []retiredStageHandle
	defer func() {
		r.peerMu.Unlock()
		if len(retiredStages) > 0 {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			r.cancelAndJoinRetiredStages(ctx, retiredStages, nil)
		}
		r.reconcileReceived(event)
		if storeApplied {
			committed = true
			r.noteSourceProcessed(peerAddr, event.PeerOwner, event.ConnectionID, event.GetMsgID())
		}
	}()

	// Track peer metadata for best-path comparison (eBGP/iBGP detection).
	r.updatePeerMetadata(event, peerAddr, peerAS)

	storeApplied = r.handleReceivedPool(event, peerAddr, source)
	r.noteReceivedLocked(event.PeerOwner, event.GetMsgID())
	if r.replayPendingCount.Load() > 0 || r.replayInFlightCount.Load() > 0 {
		affected := r.collectEventAffectedPrefixes(event)
		if len(affected) > 0 {
			r.retirePendingSourceAffectedLocked(event.PeerOwner, affected)
			retiredStages = r.markRetiredStagesForAffectedLocked(event.PeerOwner, affected)
		}
	}
}

// collectEventAffectedPrefixes extracts affected prefixes from a JSON received
// UPDATE event when pending desired entries or in-flight replay stages exist.
func (r *RIBManager) collectEventAffectedPrefixes(event *Event) []affectedPrefix {
	var affected []affectedPrefix
	for _, fam := range event.RawWithdrawnFamilies() {
		wdBytes, err := event.GetRawWithdrawnBytes(fam)
		if err != nil {
			continue
		}
		if len(wdBytes) == 0 {
			continue
		}
		addPath := event.AddPath[fam]
		if split := nlrisplit.GetWithdraw(fam); split != nil {
			_, _ = split(wdBytes, addPath, func(raw []byte) bool {
				affected = append(affected, affectedPrefix{fam: fam, nlriBytes: bytes.Clone(raw), addPath: addPath, withdraw: true})
				return true
			})
		}
	}
	for _, fam := range event.RawNLRIFamilies() {
		nlriBytes, err := event.GetRawNLRIBytes(fam)
		if err != nil {
			continue
		}
		if len(nlriBytes) == 0 {
			continue
		}
		addPath := event.AddPath[fam]
		if split := nlrisplit.Get(fam); split != nil {
			_, _ = split(nlriBytes, addPath, func(raw []byte) bool {
				affected = append(affected, affectedPrefix{fam: fam, nlriBytes: bytes.Clone(raw), addPath: addPath})
				return true
			})
		}
	}
	return affected
}

// handleReceivedPool stores routes in pool storage.
// Caller must hold write lock. PeerRIB caches the canonical address string
// for metric labels and log lines (PeerRIB.PeerAddr).
func (r *RIBManager) handleReceivedPool(event *Event, peerAddr netip.Addr, source *storage.SourceReference) bool {
	applied := true
	hadAnnounce := false
	peerOwner := event.PeerOwner
	if r.bgpPeers[peerOwner] == nil {
		// Canonical string: PeerRIB.PeerAddr() feeds the best-path interner
		// and metric labels, which must match netip.Addr.String() everywhere.
		created, err := storage.NewAddressPeerRIB(peerAddr)
		if err != nil {
			r.failAdvertise(err)
			return false
		}
		created.NameInMetrics(metricPeerName(event.GetPeerName(), event.GetPeerGroup()))
		r.bgpPeers[peerOwner] = created
	}
	peerRIB := r.bgpPeers[peerOwner]

	attrBytes, err := event.GetRawAttributesBytes()
	// refuse-by-default: guards noteSourceProcessed -- false leaves the source unprocessed, so the UPDATE counts as not stored
	if err != nil {
		warnReceivedRawUndecodable(peerAddr, err)
		return false
	}

	// Withdrawals first, for the reason handleReceivedStructured spells out:
	// RFC 4271 Section 4.3 says an UPDATE naming the same prefix in WITHDRAWN
	// ROUTES and NLRI is treated as though WITHDRAWN did not name it, so the
	// announce has to land last (RFC4271-4.3-5, RFC4271-4.3-7). This is the
	// JSON/pool sibling of that path and had the same ordering.
	for _, fam := range event.RawWithdrawnFamilies() {
		wdBytes, wdErr := event.GetRawWithdrawnBytes(fam)
		if wdErr != nil {
			warnReceivedRawUndecodable(peerAddr, wdErr)
			applied = false
		}
		if len(wdBytes) > 0 {
			if !r.removePoolNLRIs(peerRIB, fam, wdBytes, event.AddPath[fam]) {
				applied = false
			}
		}
	}

	// RFC 9494 Section 4.3: the GR ingress step's verdict, from the event's
	// route-meta, as handleReceivedStructured reads it from the structured event.
	receivedStale := receivedLLGRStaleFromMeta(event.RouteMeta)
	for _, fam := range event.RawNLRIFamilies() {
		nlriBytes, nlriErr := event.GetRawNLRIBytes(fam)
		if nlriErr != nil {
			warnReceivedRawUndecodable(peerAddr, nlriErr)
			applied = false
		}
		if len(nlriBytes) > 0 {
			hadAnnounce = true
			familyAttrs, err := receivedFamilyAttrs(event, fam, attrBytes)
			if err != nil {
				applied = false
				r.noteReceivedDrop(receivedDropInvalidNextHop, peerAddr.String(), err)
				continue
			}
			if !r.insertPoolNLRIs(peerRIB, fam, nlriBytes, familyAttrs, event.AddPath[fam], event.GetMsgID(), event.SourcePolicyEpoch, event.SourceReceipt, receivedStale, source) {
				applied = false
			}
		}
	}
	if !hadAnnounce {
		// The parse only judges the attributes, so a full table is no answer to it.
		entry, _, _, err := storage.ParseRouteEntry(attrBytes)
		switch {
		case err == nil:
			entry.Release()
		case !storage.RefusedForRoom(err):
			applied = false
		}
	}
	return applied
}

// insertPoolNLRIs inserts split NLRIs into the peer's RIB. Metric labels and
// log lines use PeerRIB's cached canonical address string (no per-call
// conversion). receivedStale is the RFC 9494 Section 4.3 verdict written on
// every stored route.
func (r *RIBManager) insertPoolNLRIs(peerRIB *storage.PeerRIB, fam family.Family, nlriBytes, attrBytes []byte, addPath bool, msgID, sourcePolicyEpoch, sourceReceipt uint64, receivedStale bool, source *storage.SourceReference) bool {
	famStr := fam.String()
	if !nlrisplit.Supported(fam) {
		r.reportUnstorableFamily(peerRIB.PeerAddr(), fam)
		return true // Unsupported families intentionally have no receive-store effect.
	}
	if addPath {
		peerRIB.SetAddPath(fam, true)
	}
	parsed, fp, attrLen, parseErr := storage.ParseRouteEntry(attrBytes)
	if parseErr != nil {
		if storage.RefusedForRoom(parseErr) {
			return r.refuseSection(peerRIB, fam, nlriBytes, addPath, parseErr)
		}
		r.noteReceivedDrop(receivedDropAttributes, peerRIB.PeerAddr(), parseErr)
		return false
	}
	defer parsed.Release()
	parsed.MsgID = msgID
	parsed.SourcePolicyEpoch = sourcePolicyEpoch
	parsed.SourceReceipt = sourceReceipt
	parsed.SetSourceReference(source)
	parsed.ReceivedLLGRStale = receivedStale
	// One reading for every route of this NLRI section, stored with a route
	// the section adds or changes and kept by an equal re-announcement
	// (storage.FamilyRIB.InsertEntry).
	parsed.ChangedAt = r.routeClock.now()
	prefixes, err := nlrisplit.Split(fam, nlriBytes, addPath)
	if err != nil {
		r.noteNLRISplitFailure(peerRIB.PeerAddr(), fam, nlriOpAnnounce, err, len(prefixes))
	}
	cidr := nlrisplit.KeysByCIDR(fam)
	refused := 0
	for _, wirePrefix := range prefixes {
		if cidr {
			var affected [1]affectedPrefix
			prefixes := affected[:0]
			// RFC 8277 Section 2.2: keep labels beside the normalized CIDR,
			// exactly as on the structured receive path.
			if r.insertLabeledEntry(peerRIB, fam, parsed, fp, attrLen, wirePrefix, addPath, receivedStale, &prefixes) {
				refused++
			}
			continue
		}
		if r.refusedForRoom(peerRIB, fam, peerRIB.InsertEntry(fam, parsed, fp, attrLen, wirePrefix)) {
			refused++
			continue
		}
		peerRIB.ModifyFamilyEntry(fam, wirePrefix, func(entry *storage.RouteEntry) {
			entry.MsgID = msgID
			entry.SourcePolicyEpoch = sourcePolicyEpoch
			entry.SourceReceipt = sourceReceipt
			entry.SetSourceReference(source)
			entry.ReceivedLLGRStale = receivedStale
		})
	}
	if m := metricsPtr.Load(); m != nil {
		m.routeInserts.With(peerRIB.PeerAddr(), famStr, r.metricInstance()).Add(float64(len(prefixes) - refused))
	}
	logger().Debug("pool: inserted routes", "peer", peerRIB.PeerAddr(), "family", famStr, "count", len(prefixes)-refused)
	// An UPDATE with a refused route is applied: that route and the older one it
	// replaces are out of service, and nothing of the UPDATE is still to come. The
	// gap of sourceProgress would refuse every FlowSpec route of this source to
	// bgp-rs, bgp-rr and the relay until its session resets.
	return err == nil
}

func (r *RIBManager) removePoolNLRIs(peerRIB *storage.PeerRIB, fam family.Family, wdBytes []byte, addPath bool) bool {
	famStr := fam.String()
	if !nlrisplit.Supported(fam) {
		return true
	}
	withdrawns, err := nlrisplit.SplitWithdrawn(fam, wdBytes, addPath)
	if err != nil {
		r.noteNLRISplitFailure(peerRIB.PeerAddr(), fam, nlriOpWithdrawal, err, len(withdrawns))
	}
	for _, wd := range withdrawns {
		peerRIB.Withdraw(fam, wd)
	}
	if m := metricsPtr.Load(); m != nil {
		m.routeWithdrawals.With(peerRIB.PeerAddr(), famStr, r.metricInstance()).Add(float64(len(withdrawns)))
	}
	logger().Debug("pool: withdrew routes", "peer", peerRIB.PeerAddr(), "family", famStr, "count", len(withdrawns))
	return err == nil
}

// handleRefresh queues the answer to a normal route refresh request from a
// peer. The reactor itself answers a peer with `rib from disable`.
//
// RFC 7313 Section 4: "Before the speaker starts a route refresh that is either
// initiated locally, or in response to a "normal route refresh request" from the
// peer, the speaker MUST send a BoRR message.  After the speaker completes the
// re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR
// message."
func (r *RIBManager) handleRefresh(event *Event) {
	if event.RIBFromDisable {
		return
	}
	if r.peerRIBFromDisabled(event.PeerOwner) {
		return
	}
	fam := family.Family{AFI: event.AFI, SAFI: event.SAFI}
	r.queueSelectedRefresh(event.GetPeerAddress(), event.PeerOwner,
		event.DestinationSession, event.SelectedDestination, fam)
}

// handleStructuredState processes a structured state event from DirectBridge.
// Eliminates JSON parsing for state events (no ParseEvent/GetPeerAddress needed).
func (r *RIBManager) handleStructuredState(se *rpc.StructuredEvent) {
	peerAddr, err := parsePeerAddr(se.PeerAddress)
	if err != nil {
		logger().Warn("state structured event dropped", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		r.reportInternalDefect("state-structured/"+se.PeerAddress, "state structured event dropped due to invalid peer address", err)
		return
	}
	state := se.State
	if r.consumeExportPolicy(peerAddr, state == rpc.SessionStateUp, se.SelectedDestination, se.DestinationSession, se.Reason) {
		return
	}
	r.rememberRefreshSession(peerAddr, se.PeerOwner, se.DestinationSession, state == rpc.SessionStateUp, se.SelectedDestination, se.RIBFromDisable)
	ordinaryDestination := r.updateSelectedDestination(peerAddr, state == rpc.SessionStateUp, se.SelectedDestination, se.RIBFromDisable, se.PeerOwner, se.DestinationSession)
	peerOwner := se.PeerOwner
	if peerOwner == 0 {
		return // Zero is unrecorded, never a wildcard source owner.
	}
	if state == rpc.SessionStateDown {
		// Deferred first, so it runs last, on the early return below too. It can
		// release a family and elect in it, and the routes of this session must be
		// removed or retained by then, and its source hold settled.
		defer r.selectionDefer.onPeerDown(peerOwner, peerAddr)
		if se.Reason != rpc.ReasonPeerRemoved {
			r.peerMu.RLock()
			current := r.sourceSessionCurrentLocked(peerOwner, se.DestinationSession)
			r.peerMu.RUnlock()
			if !current {
				return
			}
			r.retainSourceOnDown(peerAddr, peerOwner)
		}
	}
	defer r.settleSourceLeases(peerOwner)
	if state == rpc.SessionStateDown {
		// RFC 4271 Section 6: keep the departed source lease alive until
		// ordinary selected output flushes the withdrawal or replacement.
		releaseDownHold := r.beginDownSourceHold(peerOwner)
		defer func() { r.finishDownSourceHold(peerOwner, releaseDownHold) }()
	}

	r.peerMu.Lock()
	// seenBefore must be read BEFORE the assignment below, which creates the key:
	// it is what tells a peer's first session (empty Adj-RIB-Out by definition)
	// from a re-established one. See collectPeerUpReplay.
	wasUp, seenBefore := r.peerUp[peerOwner]
	isUp := state == rpc.SessionStateUp
	r.peerUp[peerOwner] = isUp
	r.recordPeerStateLocked(peerOwner, peerAddr, se.DestinationSession, se.ConnectionID, isUp)
	r.setPeerRIBFromDisableLocked(peerOwner, peerAddr, isUp && se.RIBFromDisable)
	if isUp {
		r.recordPeerSessionASLocked(peerOwner, se.PeerAS, se.IsIBGP)
	}
	r.recordPeerName(peerOwner, se.PeerName)

	transition := peerTransition{
		owner:               peerOwner,
		addr:                peerAddr,
		destinationSession:  se.DestinationSession,
		reason:              se.Reason,
		wasUp:               wasUp,
		isUp:                isUp,
		seenBefore:          seenBefore,
		ordinaryDestination: ordinaryDestination,
		ribFromDisable:      se.RIBFromDisable,
		initialReplay:       se.InitialReplay,
	}
	effects := r.applyPeerTransitionLocked(transition)
	r.peerMu.Unlock()
	r.settlePeerTransition(transition, effects)

	// Call on every peer-up, including with zero groups: runPeerUpReplay
	// is what signals "plugin session ready", and an empty Adj-RIB-Out still has
	// to say "nothing to replay, proceed".
	r.launchPeerUpReplay(transition.replay(se.PeerAddress, &effects))
}

// peerTransition is the session change one state event reports for a peer,
// as both state rails (handleStructuredState and handleState) read it, so the
// two apply one transition rather than two copies of it.
type peerTransition struct {
	owner               uint64
	addr                netip.Addr
	destinationSession  uint64
	reason              string
	wasUp               bool
	isUp                bool
	seenBefore          bool
	ordinaryDestination bool
	ribFromDisable      bool
	initialReplay       uint64
}

// becameUp reports the down->up transition of the session.
func (t peerTransition) becameUp() bool { return t.isUp && !t.wasUp }

// replay is the peer-up replay this transition owes, with nothing to do when the
// peer did not come up. settlePeerTransition sends the aggregates of a peer that was
// up before this RIB attached. address is the peer as the state event wrote it.
func (t peerTransition) replay(address string, effects *peerTransitionEffects) *peerUpReplay {
	return &peerUpReplay{owner: t.owner, peer: t.addr, address: address, session: t.destinationSession,
		cameUp: effects.cameUp, groups: effects.replayGroups, initialReplay: t.initialReplay,
		aggregates: t.becameUp() && t.reason != rpc.ReasonAttached && !t.ribFromDisable}
}

// peerTransitionEffects is the work applyPeerTransitionLocked leaves for its
// caller to do after it releases peerMu.
type peerTransitionEffects struct {
	// cameUp records the down->up TRANSITION explicitly. It must not be inferred
	// from replayGroups != nil: collectGroupedRibOutRoutes returns nil both when
	// the peer did not come up and when it came up with nothing to replay, and a
	// fresh session is always the latter. Conflating the two made
	// the ready signal of a replay with no groups (runPeerUpReplay)
	// unreachable and delayed every fresh session's EOR by 2.5s.
	// See ai/rules/evidence.md (the zero-value trap).
	cameUp       bool
	replayGroups []replayGroup
	// purgePeer asks for the purge of the departed peer's best-path state,
	// which runs only after peerMu is released: an election may hold a shard
	// while a synchronous Loc-RIB subscriber reads peer state.
	purgePeer     bool
	sourceKeys    []affectedPrefix
	retiredStages []retiredStageHandle
	unmarked      []sentLifecycleWrite
	source        ribPhysicalSource
	// aggregates is the purge of a departed peer's routes, nil when the peer did
	// not depart. settlePeerTransition ends it, so the effects MUST reach it.
	aggregates *aggregatePurge
}

// applyPeerTransitionLocked applies a peer's session change to the RIB state
// peerMu guards. RFC 4724: when retainedPeers[peer] is set (by bgp-gr through
// "request bgp rib retain-routes"), Adj-RIB-In is preserved on peer-down
// instead of being deleted.
// Caller MUST hold peerMu for writing, and MUST do the returned effects'
// work after releasing it.
func (r *RIBManager) applyPeerTransitionLocked(t peerTransition) peerTransitionEffects {
	var effects peerTransitionEffects
	departed := !t.isUp
	if !t.wasUp {
		departed = t.reason == rpc.ReasonPeerRemoved
	}
	if t.reason == rpc.ReasonPeerRemoved {
		delete(r.retainedPeers, t.owner)
	}

	if t.becameUp() {
		// A fresh session replaces stale state: clear the retain flag.
		delete(r.retainedPeers, t.owner)
		r.retireReplayDestinationExceptSessionLocked(t.owner, t.destinationSession)
		if meta := r.peerMeta[t.owner]; meta != nil {
			meta.attachedObserver = t.reason == rpc.ReasonAttached && !t.ordinaryDestination
		}
		// Ordinary destinations replay current selection through their captured
		// worker, including on attach. Legacy attached observers have no replay
		// receipt or send authority. A peer with `rib from disable` receives no
		// routes from the RIB, though it still signals session ready when an
		// initial-replay fence is armed so End-of-RIB / live forwards are not held.
		if !t.ordinaryDestination && t.reason != rpc.ReasonAttached {
			if t.ribFromDisable {
				effects.cameUp = t.initialReplay != 0
			} else {
				effects.cameUp = true
				effects.replayGroups = r.collectPeerUpReplay(t.owner, t.seenBefore)
			}
		}
	} else if departed {
		// RFC 4271 Section 9.2.2.2: the routes leave below and their prefixes are
		// elected in settlePeerTransition, so no aggregate is computed between.
		effects.aggregates = r.beginAggregatePurge()
		r.cancelPeerReplayLocked(t.owner)
		r.retireReplaySessionLocked(t.owner, t.destinationSession)
		delete(r.borrActive, t.owner)
		r.dropSourcePolicyLocked(t.owner)
		// A first retain-routes without a single mark or inherited timer
		// is an interrupted handoff. Ordinary DOWN clears the empty cycle
		// and every unmarked route, including routes awaiting a refresh.
		if state := r.grState[t.owner]; state != nil && state.source != nil && state.StaleAt.IsZero() {
			delete(r.retainedPeers, t.owner)
		}
		// The peer went down: clear its Adj-RIB-In unless retained for GR.
		if r.retainedPeers[t.owner] {
			if state := r.grState[t.owner]; state != nil && state.source != nil {
				r.finishRetentionOnDownLocked(state, &effects)
			}
			logger().Debug("retaining Adj-RIB-In for GR", "peer", t.addr)
		} else {
			r.stopGRExpiryLocked(r.grState[t.owner])
			delete(r.grState, t.owner)
			r.retirePendingSourceLocked(t.owner)
			effects.retiredStages = r.markRetiredStagesForSourceLocked(t.owner)
			if peerRIB := r.bgpPeers[t.owner]; peerRIB != nil {
				effects.sourceKeys = r.captureScopedSourceKeysLocked(peerRIB)
				peerRIB.Release()
				delete(r.bgpPeers, t.owner)
			}
			r.clearPeerRouteMetadataLocked(t.owner)
			r.refreshSelfNextHopsLocked()
			effects.purgePeer = true
		}
	}
	if t.reason == rpc.ReasonPeerRemoved {
		r.forgetPeerSourceLocked(t.owner)
	}
	return effects
}

// finishRetentionOnDownLocked runs after the GR plugin has had its turn.
// RFC 4724 Section 4.2: "When the Receiving Speaker detects termination of the
// TCP session for a BGP session with a peer that has advertised the Graceful
// Restart Capability, it MUST retain the routes received from the peer for all
// the address families that were previously received in the Graceful Restart
// Capability and MUST mark them as stale routing information."
// An interrupted handoff has no authority to keep a route fresh after DOWN.
// The caller holds peerMu and a DOWN output hold for this source.
func (r *RIBManager) finishRetentionOnDownLocked(state *peerGRState, effects *peerTransitionEffects) {
	if state.expiryTimer == nil && !r.stopping {
		r.armPhysicalExpiryLocked(state)
	}
	source := *state.source
	removed := r.removePhysicalEntriesLocked(source, func(family.Family) bool { return true }, func(entry *storage.RouteEntry) bool {
		return entry.StaleLevel == storage.StaleLevelFresh
	})
	if removed.count == 0 {
		return
	}
	effects.source = source
	effects.sourceKeys = removed.keys
	effects.unmarked = r.withdrawPhysicalRemovedSentLocked(source, removed.removed)
	effects.retiredStages = r.markRetiredStagesForPhysicalRemovedLocked(source, removed.removed)
}

// settlePeerTransition does the work applyPeerTransitionLocked left for after
// peerMu is released: it joins the retired replay stages, clears the per-peer
// failure records of a peer that is not up, purges a departed peer, and queues the
// refreshes that a session asked for before this UP event.
// Caller MUST NOT hold peerMu.
func (r *RIBManager) settlePeerTransition(t peerTransition, effects peerTransitionEffects) {
	defer effects.aggregates.end()
	if len(effects.retiredStages) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r.cancelAndJoinRetiredStages(ctx, effects.retiredStages, nil)
	}

	if !t.isUp {
		peerStr := t.addr.String()
		r.nlriSplitFailures.clearPeer(peerStr)
		r.refusedRoutes.clearPeer(peerStr)
		r.refusedSent.clearPeer(peerStr)
		r.forgetUnstorableFamilies(peerStr)
		r.clearSessionReadyFailure(peerStr)
	}
	if len(effects.unmarked) > 0 {
		receipts := r.sourceLeases.receiptsForPhysical(effects.source)
		output := r.sourceLeases.holdPhysicalSentOutput(effects.source, receipts, effects.unmarked)
		if err := r.joinPhysicalSourceOutput(output); err != nil {
			logger().Warn("withdrawal of unmarked routes at peer DOWN failed", "error", err,
				"code", diagnostic.CodeDoctorRecentEvents, "fix", "ze request reload")
		}
	}
	if effects.purgePeer {
		if t.reason == rpc.ReasonPeerRemoved {
			r.sourceLeases.forgetAdmission(t.owner)
		}
		r.emitPurgedWithdraws(r.purgeBestPrevForOwner(bestPeer{owner: t.owner, address: t.addr.String()}))
	}
	r.reconcileSourceKeys(effects.sourceKeys)

	if t.reason == rpc.ReasonPeerRemoved {
		r.forgetAggregateHolder(t.owner)
	}
	if t.isUp {
		if t.attachedDestination() {
			r.selectedDispatch.noteAttached(t.addr, t.destinationSession)
		}
		r.answerEarlyRefreshes(t)
	}
	// RFC 9774 Section 6.2: a peer that was up before this RIB attached to it
	// is owed the aggregates too, and no peer-up replay follows for it.
	if t.attachedDestination() {
		r.launchPeerUpReplay(&peerUpReplay{owner: t.owner, peer: t.addr, address: t.addr.String(),
			session: t.destinationSession, aggregates: true})
	}
	if t.becameUp() || t.attachedDestination() {
		r.notifyL3VPNPeerUp(t.addr)
	}
}

// attachedDestination reports whether the event tells a RIB that has just
// attached about a peer that was already up and takes its routes from this RIB.
// An attached observer has no send authority, and a peer with `rib from
// disable` takes nothing from the RIB. A peer this RIB already knew to be up
// had its replay then, and launching another would cancel one still running.
func (t peerTransition) attachedDestination() bool {
	if !t.becameUp() {
		return false
	}
	if t.reason != rpc.ReasonAttached {
		return false
	}
	return t.ordinaryDestination && !t.ribFromDisable
}

// handleState processes peer state changes.
// Handles state transitions atomically to avoid races between up/down events.
// RFC 4724: When retainedPeers[peer] is set (by bgp-gr via "request bgp rib retain-routes"),
// Adj-RIB-In is preserved on peer-down instead of being deleted.
func (r *RIBManager) handleState(event *Event) {
	peerAddr, err := parsePeerAddr(event.GetPeerAddress())
	if err != nil {
		logger().Warn("state event dropped", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		r.reportInternalDefect("state-event/"+event.GetPeerAddress(), "state event dropped due to invalid peer address", err)
		return
	}
	state := event.GetPeerState()
	if r.consumeExportPolicy(peerAddr, state == "up", event.SelectedDestination, event.DestinationSession, event.Reason) {
		return
	}
	r.rememberRefreshSession(peerAddr, event.PeerOwner, event.DestinationSession, state == "up", event.SelectedDestination, event.RIBFromDisable)
	ordinaryDestination := r.updateSelectedDestination(peerAddr, state == "up", event.SelectedDestination, event.RIBFromDisable, event.PeerOwner, event.DestinationSession)
	peerOwner := event.PeerOwner
	if peerOwner == 0 {
		return // Zero is unrecorded, never a wildcard source owner.
	}
	peerAS, err := event.GetPeerASN()
	if err != nil {
		// The state still applies: only the AS is missing, and a peer whose AS
		// is not known is sent no aggregate (aggregateWithheldFrom).
		logger().Warn("state event states no readable peer AS", "code", diagnostic.CodeDoctorInternalDefect, "peer", peerAddr, "error", err)
		r.reportInternalDefect("state-peer-as/"+peerAddr.String(), "state event states no readable peer AS, so the peer is sent no aggregate", err)
	}
	if state == "down" {
		// Deferred first, so it runs last, on the early return below too. It can
		// release a family and elect in it, and the routes of this session must be
		// removed or retained by then, and its source hold settled.
		defer r.selectionDefer.onPeerDown(peerOwner, peerAddr)
		if event.Reason != rpc.ReasonPeerRemoved {
			r.peerMu.RLock()
			current := r.sourceSessionCurrentLocked(peerOwner, event.DestinationSession)
			r.peerMu.RUnlock()
			if !current {
				return
			}
			r.retainSourceOnDown(peerAddr, peerOwner)
		}
	}
	defer r.settleSourceLeases(peerOwner)
	if state == "down" {
		// RFC 4271 Section 6: keep the departed source lease alive until
		// ordinary selected output flushes the withdrawal or replacement.
		releaseDownHold := r.beginDownSourceHold(peerOwner)
		defer func() { r.finishDownSourceHold(peerOwner, releaseDownHold) }()
	}

	r.peerMu.Lock()
	// seenBefore must be read BEFORE the assignment below, which creates the key:
	// it is what tells a peer's first session (empty Adj-RIB-Out by definition)
	// from a re-established one. See collectPeerUpReplay.
	wasUp, seenBefore := r.peerUp[peerOwner]
	isUp := state == "up"
	r.peerUp[peerOwner] = isUp
	r.recordPeerStateLocked(peerOwner, peerAddr, event.DestinationSession, event.ConnectionID, isUp)
	r.setPeerRIBFromDisableLocked(peerOwner, peerAddr, isUp && event.RIBFromDisable)
	if isUp {
		r.recordPeerSessionASLocked(peerOwner, peerAS, event.IsIBGP)
	}
	r.recordPeerName(peerOwner, event.GetPeerName())

	transition := peerTransition{
		owner:               peerOwner,
		addr:                peerAddr,
		destinationSession:  event.DestinationSession,
		reason:              event.Reason,
		wasUp:               wasUp,
		isUp:                isUp,
		seenBefore:          seenBefore,
		ordinaryDestination: ordinaryDestination,
		ribFromDisable:      event.RIBFromDisable,
		initialReplay:       event.InitialReplay,
	}
	effects := r.applyPeerTransitionLocked(transition)
	r.peerMu.Unlock()
	r.settlePeerTransition(transition, effects)

	// I/O operations after releasing lock. Called on every peer-up, including
	// with zero groups (see handleStructuredState).
	r.launchPeerUpReplay(transition.replay(event.GetPeerAddress(), &effects))
}

// updatePeerMetadata extracts and stores peer metadata from received events.
// Uses the nested peer format which includes the local ASN and the group the
// session belongs to. peerAS is the peer's negotiated AS: handleReceived
// refuses an UPDATE whose AS is not known before it calls this, so the record
// written here always names the peer's AS and replaces what an earlier event
// recorded.
// Caller must hold write lock.
//
// The group is kept for the same reason the ASNs are: a decision made later in
// this plugin needs it and the event is where it arrives.
//
// This is the JSON rail. handleReceivedStructured (rib_structured.go) builds
// the same struct from a StructuredEvent, and the two MUST carry the same
// fields: a fact one rail reads and the other drops is a peer whose best-path
// selection depends on how its events were delivered.
func (r *RIBManager) updatePeerMetadata(event *Event, peerAddr netip.Addr, peerAS uint32) {
	localASN := getLocalASN(event)
	group := event.GetPeerGroup()
	localAddr := getLocalAddress(event)
	// The PEER's BGP Identifier, which RFC 4271 Section 9.1.2.2 step f)
	// compares (extractCandidate, rib_commands.go) and which every peer of a
	// TABLE_DUMP_V2 dump is keyed by (rib_mrt.go).
	remoteRouterID := event.GetPeerRouterID()
	var session uint64
	connectionID := event.ConnectionID
	previous := r.peerMeta[event.PeerOwner]
	if previous != nil {
		session = previous.Session
		if previous.ConnectionID != 0 {
			connectionID = previous.ConnectionID
		}
	}
	metadata := &peerMetadata{
		ConnectionID:     connectionID,
		Address:          peerAddr,
		Session:          session,
		processedMsgID:   r.peerProcessedLocked(event.PeerOwner, peerAddr, connectionID),
		processingFailed: r.peerProcessingFailedLocked(event.PeerOwner, peerAddr, connectionID),
		PeerASN:          peerAS,
		LocalASN:         localASN,
		IsIBGP:           event.IsIBGP,
		RemoteRouterID:   remoteRouterID,
		GroupName:        group,
		LocalAddress:     localAddr,
	}
	r.copyRefreshSessionLocked(event.PeerOwner, metadata)
	r.peerMeta[event.PeerOwner] = metadata
	// This runs for every UPDATE, and the set holds every address of the router.
	if previous == nil || previous.LocalAddress != localAddr {
		r.refreshSelfNextHopsLocked()
	}
}

// getLocalAddress extracts this speaker's end of the session from an event's
// peer format (YANG: local.address). Zero Addr when the event states none or
// states one that does not parse.
//
// It is one of the two inputs to what "itself" means (RFC 4271 Section 5.1.3,
// isSelfNextHop). The other is the interface addresses (setRouterAddresses).
func getLocalAddress(event *Event) netip.Addr {
	if len(event.Peer) == 0 {
		return netip.Addr{}
	}
	var info PeerInfoJSON
	if err := json.Unmarshal(event.Peer, &info); err != nil || info.Local == nil {
		return netip.Addr{}
	}
	return parseLocalAddr(info.Local.Address)
}

// getLocalASN extracts the local ASN from an event's peer format.
// Events with local info use PeerInfoJSON with Local.AS (YANG: local.as).
func getLocalASN(event *Event) uint32 {
	if len(event.Peer) == 0 {
		return 0
	}
	var info PeerInfoJSON
	if err := json.Unmarshal(event.Peer, &info); err == nil && info.Local != nil && info.Local.AS > 0 {
		return info.Local.AS
	}
	return 0
}

// GetYANG returns the embedded YANG for the RIB plugin.
func GetYANG() string {
	return yang.ZeRib.SourceText()
}

// shapeDoc, shapeMap and shapeTab are the wire spellings of what an answer holds
// (pkg/plugin/rpc/types.go, CommandDecl.Shape): one document, rows that carry
// their own keys, and rows read against a declared column order.
const (
	shapeDoc = "doc"
	shapeMap = "map"
	shapeTab = "tab"
)

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
//
// A command's summary, explanation and hidden flag are not declared here: its
// node in the bgp-rib command modules (ze-rib-cmd.yang, ze-bgp-replay-cmd.yang)
// carries them as ze:help, description and ze:hidden, and every surface reads
// the node. The dispatch table is built first, so every declared command is in
// it when the declaration is read; TestEveryDeclaredCommandIsInTheDispatchTable
// holds the two to one set of names. registerBuiltinCommands is idempotent, so
// calling it here costs one sync.Once check.
func commandDecls() []sdk.CommandDecl {
	registerBuiltinCommands()

	return slices.Concat([]sdk.CommandDecl{
		// BGP's table for show rib bgp and show rib bmp: the hidden plumbing
		// command the providers forward to, answered from the declared pipe
		// operations. It carries no operator rendering (address fields,
		// examples): a provider line renders by its provider's hidden RPC.
		{Name: cmdShowRIB, Shape: shapeTab, Instance: true},
		{Name: "clear bgp rib in", Instance: true},
		{Name: "clear bgp rib out", Instance: true},
		{Name: ownerExcludedResendCommand, Shape: shapeMap, Instance: true, Failures: ownerExcludedResendFailureDecls()},
		// The plumbing commands below are hidden by the ze:hidden of their
		// nodes, never by this list.
		{Name: boundReplayCommand, Shape: shapeMap, Instance: true},
		// GR support: route retention and stale tracking (RFC 4724)
		{Name: "request bgp rib retain-routes", Instance: true},
		{Name: "request bgp rib release-routes", Instance: true},
		{Name: "request bgp rib mark-stale", Instance: true},
		{Name: "request bgp rib purge-stale", Instance: true},
		// Source-owned DOWN selection; the engine provides causal sent ordering.
		{Name: "request bgp rib recovery", Shape: shapeMap, Instance: true},
		// BGP stop-drain Adj-RIB-Out replay; the BGP plugin orders it with DrainEventsApplied.
		{Name: cmdDrainReplay, Shape: shapeMap, Instance: true},
		// Committed export-policy reconciliation of non-selected local Adj-RIB-Out entries.
		{Name: ribevents.ReconcileExportLocalCommand, Shape: shapeMap, Instance: true},
		// Condition-flip local direct-row rebuild (unbracketed) and settled ordinary family refresh.
		{Name: ribevents.RefeedLocalCommand, Shape: shapeMap, Instance: true, Failures: refeedLocalFailureDecls()},
		{Name: ribevents.RefreshSelectedCommand, Shape: shapeMap, Instance: true, Failures: refreshSelectedFailureDecls()},
		// Plugin-to-plugin plumbing: a process that cannot read this RIB's
		// FlowSpec lookup in memory asks it here (flowSpecGateCommand).
		{Name: flowSpecGateCommand, Shape: shapeMap},
		// Plugin-to-plugin plumbing: bgp-adj-rib-in queries BGP's recorded
		// selection (winner and multipath siblings) for its rows in batches.
		{Name: ribinspect.CommandQuerySelected, Shape: shapeMap, Instance: true},
		// Engine plumbing: the reactor asks what Graceful Restart retains of an
		// idle dynamic member before it removes the member.
		{Name: ribevents.QueryRetainedCommand, Shape: shapeMap, Instance: true},
		// Engine plumbing: the reactor purges the paths of a retention it ended.
		{Name: ribevents.PurgeRetainedCommand, Instance: true},
		// Device-local read-only source for managed fleet metric sampling.
		{Name: cmdFleetSourceBGPRIB, Shape: shapeDoc},
		// LLGR uses these through the engine dispatcher, not private handlers.
		{Name: "request bgp rib attach-community", Instance: true},
		{Name: "request bgp rib delete-with-community", Instance: true},
		// Route injection (manual RIB manipulation)
		{Name: "request bgp rib inject", Instance: true},
		{Name: "request bgp rib withdraw peer", Instance: true},
		// Protocol-scoped route management (BMP integration)
		{Name: "request bgp rib withdraw protocol"},
		{Name: "request bgp rib withdraw router"},
		{Name: cmdInjectWireRoute, Shape: shapeMap, Instance: true},
		// Zero-copy forward-handle fast path (rib-arch-6)
		{Name: "request bgp rib fastpath", Instance: true},
	}, sourceCommandDecls())
}
