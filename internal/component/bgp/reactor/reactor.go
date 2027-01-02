// Design: docs/architecture/core-design.md — BGP reactor event loop and peer management
// Detail: reactor_api.go — reactorAPIAdapter for plugin integration
// Detail: reactor_wire.go — zero-allocation wire UPDATE builders
// Detail: reactor_connection.go — TCP accept, collision detection (RFC 4271 §6.8)
// Detail: reactor_notify.go — peer lifecycle events and message receiver dispatch
// Detail: reactor_peers.go — peer add/remove/lookup
// Detail: config.go — config tree parsing (PeersFromTree)
// Detail: listener.go — TCP listener management
// Detail: signal.go — OS signal handling
// Detail: update_group.go — cross-peer UPDATE grouping index
// Detail: reactor_iface.go — BGP reactions to interface events
// Detail: forward_pool.go — per-peer forward worker pool
// Detail: recent_cache.go — recent UPDATE cache
// Detail: reactor_metrics.go — Prometheus metrics initialization and update loop
// Detail: api_sync.go — API process synchronization
//
// Package reactor implements the BGP reactor - the main orchestrator
// that manages peer sessions, connections, and signal handling.
package reactor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"

	"github.com/ze-software/ze/internal/component/bgp/drainverdict"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/reactor/loopdetect"
	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/ze"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/capture"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/syncutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
)

var errServerNotReady = errors.New("server not ready")

// errBorrowModeNoServer is returned when a borrow-mode (production) reactor is
// started without a plugin server injected via SetPluginServer. Borrow mode never
// self-hosts; a missing server is a wiring error, not a silent fallback. Standalone
// mode (Config.Standalone) self-hosts instead.
var errBorrowModeNoServer = errors.New("bgp reactor: borrow mode requires an injected plugin server (use Config.Standalone to self-host)")

type pluginServerFactory func(*pluginserver.ServerConfig, plugin.ReactorLifecycle) (*pluginserver.Server, error)

// Reactor env var registrations (ze.fwd.*, ze.buf.*, ze.cache.safety.valve,
// ze.metrics.interval) are centralized in
// internal/component/config/environment.go.

const reactorLogComponent = "bgp"
const reactorLogInspection = "ze show log recent | limit component " + reactorLogComponent

// reactorLogger is the BGP engine subsystem logger (lazy initialization).
// Controlled by ze.log.bgp environment variable.
var reactorLogger = slogutil.LazyLoggerWithDesc(reactorLogComponent, "BGP protocol event loop and peer management")

// routesLogger is the routes subsystem logger (lazy initialization).
// Controlled by ze.log.bgp.routes environment variable.
var routesLogger = slogutil.LazyLoggerWithDesc("bgp.routes", "BGP route processing and announcements")

// Reactor errors.
var (
	ErrAlreadyRunning = errors.New("reactor already running")
	ErrNotRunning     = errors.New("reactor not running")
	ErrPeerExists     = errors.New("peer already exists")
	ErrPeerNotFound   = errors.New("peer not found")
	ErrNoConfigPath   = errors.New("config path not set")
	ErrNoReloadFunc   = errors.New("reload function not set")
	// errReactorStopping refuses a new listening socket to a reactor whose stop
	// has sealed. It is an error rather than a quiet nil because a caller that
	// gets nil back reads it as "the socket is up": handleAddressAdded
	// publishes (bgp, listener-ready) on that answer (reactor_iface.go). It is
	// unexported because nothing outside this package needs to tell this refusal
	// from any other listen failure; the wrapped text is what a reader gets.
	errReactorStopping = errors.New("reactor is stopping")
)

// Config holds reactor configuration.
type Config struct {
	// ListenAddr is the address to listen on (e.g., "0.0.0.0:179").
	//
	// Deprecated: Use Port with per-peer LocalAddress instead.
	ListenAddr string

	// Port is the BGP port to listen on (default 179).
	// Used with per-peer LocalAddress to create listeners.
	Port int

	// RouterID is the local BGP router identifier.
	RouterID uint32

	// LocalAS is the local AS number.
	LocalAS uint32

	// SharedRouterID says what Ze does with a peer whose BGP Identifier another
	// peer of the same AS already uses (config `bgp/session/allow-shared-router-id`).
	// The zero value accepts the peer and warns. New reads this field once: a
	// reload changes the reactor's own copy (setGlobals). It does NOT relax
	// RFC 6286 Section 2.2 (a zero identifier, or this speaker's own identifier
	// from an internal peer), which Session.validateOpenIdentifier enforces
	// unconditionally. See routerid_unique.go / validateOpen.
	SharedRouterID SharedRouterIDPolicy

	// Plugins defines external plugin processes for API communication.
	Plugins []PluginConfig

	// ConfigDir is the directory containing the config file.
	// Used as working directory for process execution.
	ConfigDir string

	// ConfigPath is the path to the config file.
	// Required for Reload() to work.
	ConfigPath string

	// ConfigTree is the internal running map, including inactive member intent.
	// Public plugin sections MUST project it to active data before JSON delivery.
	ConfigTree map[string]any

	// RecentUpdateMax is the maximum number of cached updates (soft limit).
	// Default: 1000000. Zero means no limit (not recommended).
	RecentUpdateMax int

	// ConfiguredFamilies lists all address families configured on peers.
	// Used for deferred auto-loading of family plugins after explicit plugins register.
	ConfiguredFamilies []string

	// ConfiguredPaths lists top-level config sections present in the user's config.
	// Used for config-driven auto-loading of plugins (e.g., "fib" triggers fib-kernel).
	ConfiguredPaths []string

	// Hub holds TLS transport config for external plugins (nil = no TLS listener).
	Hub *plugin.HubConfig

	// UpdateDelay is the startup convergence hold (`bgp update-delay`) of the
	// default instance. The zero value is an absent container: a restarting
	// start then holds for the default bound, and a cold one does not hold. See
	// the UpdateDelay type (update_delay.go).
	UpdateDelay UpdateDelay

	// DrainOnShutdownSec is the configured graceful-shutdown drain wait in
	// seconds (`bgp drain-on-shutdown`, default 0 = disabled).
	// RFC 8326 Section 4.3: "BGP Implementers SHOULD provide configuration knobs that utilize the GRACEFUL_SHUTDOWN community to inform BGP neighbors in preparation for an impending neighbor shutdown."
	DrainOnShutdownSec uint32

	// RestartUntil is the end of the window a planned restart was granted. The
	// Forwarding State bit is sent only before it. The Restart State bit does not
	// depend on it (Reactor.RestartingStart). Zero value means no grant.
	RestartUntil time.Time

	// ForwardingPreserved reports whether the FIB writers that run keep the routes
	// of any family over a restart (retainedroutes.Start). It is one of the conditions of the per-family
	// Forwarding State bit (forwardingStateKept), and it is read only while
	// RestartUntil is in the future.
	ForwardingPreserved bool

	// Standalone selects self-hosting mode: the reactor creates and owns its own
	// plugin server, runs its own signal handler, and starts peers inline. Used by
	// the le chaos run in-process simulation and the integration harness.
	// When false (the default, production), the reactor is borrow-only:
	// the hub injects its server via SetPluginServer before start, and starting
	// without an injected server is an error rather than a silent self-host.
	Standalone bool
}

// PluginConfig is an alias for plugin.PluginConfig. Kept as an alias so reactor
// callers (bgp/config) can reference it without importing the plugin package directly.
type PluginConfig = plugin.PluginConfig

// ReloadFunc is called by Reload() to get the list of peers from config file.
// The function MUST re-parse the config file and return full PeerSettings, so
// reloaded peers have identical configuration to initially loaded peers. It
// also returns the global defaults the file declares, which the reload applies
// to the reactor itself (applyGlobalsJournaled, reactor_api.go), and the
// dynamic groups, which the reload's journaled dynamic step reconciles the
// dynamic population against (reconcileDynamicGroupsJournaled,
// reactor_dynamic.go).
//
// It MUST apply nothing. A verify, a budget estimate and an operation's
// candidate lookup all call it over a candidate nobody has accepted yet, so
// a ReloadFunc that installed what it read would change the running daemon
// before the commit is decided.
type ReloadFunc func(configPath string) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error)

// Stats holds reactor statistics.
type Stats struct {
	StartTime time.Time
	Uptime    time.Duration
	PeerCount int
	RouterID  uint32
	LocalAS   uint32
}

// connectionCallback is called when a connection is matched to a peer.
type connectionCallback func(conn net.Conn, settings *PeerSettings)

// MessageReceiver receives raw BGP messages from peers.
type MessageReceiver interface {
	// OnMessageReceived is called when a BGP message is received from a peer.
	// Returns the count of cache-consumer plugins that successfully received the event.
	OnMessageReceived(peer *plugin.PeerInfo, msg bgptypes.RawMessage) int

	// OnMessageBatchReceived handles a batch of received BGP messages from the same peer.
	// Returns per-message cache-consumer counts for Activate calls.
	OnMessageBatchReceived(peer *plugin.PeerInfo, msgs []bgptypes.RawMessage) []int

	// OnMessageSent is called when a BGP message is sent to a peer.
	// Only UPDATE messages trigger sent events.
	OnMessageSent(peer *plugin.PeerInfo, msg bgptypes.RawMessage)
}

// peerLifecycleObserver receives peer state change notifications.
// Observers are called synchronously in registration order.
// Implementations MUST NOT block; use goroutine for slow processing.
type peerLifecycleObserver interface {
	OnPeerEstablished(peer *Peer)
	OnPeerClosed(peer *Peer, closed sessionClose)
}

// MessageObserver receives complete original BGP messages at the wire boundary.
// Called synchronously before semantic receive handling or after transport write.
// Implementations MUST NOT block, retain bytes, or reenter session writes.
// Direction: false = received, true = sent; rawBytes includes the original header.
type MessageObserver interface {
	OnBGPMessage(peer *plugin.PeerInfo, msgType msgtype.MessageType, sent bool, rawBytes []byte)
}

// Reactor is the main BGP orchestrator.
//
// It manages:
//   - Peer connections (outgoing)
//   - Listener for incoming connections
//   - Signal handling
//   - Graceful shutdown
//   - API server for external communication
//   - RIB (Routing Information Base) for route storage
type Reactor struct {
	// originReceipts is the owned current-origin domain. Its lifecycle owner
	// constructs it before enabling origin intake and joins revocation at stop.
	// Nil grants no origin receipt and refuses an opted-in provider.
	originReceipts *originReceiptStore
	// directOrigins tracks process-originated routes written directly to peers
	// without bgp-rib OriginIntake (origin_direct.go). Zero value is ready.
	directOrigins directOriginTable
	config        *Config

	// restartStart and routeTables are written before StartWithContext and read
	// afterwards (restart_start.go).
	restartStart *retainedroutes.Start
	routeTables  *locrib.TableSet
	// restartState holds the peers whose session was Established in this run, so
	// that Ze stops telling them that it restarted (restart_start.go).
	restartState restartStateEnds

	// Injectable abstractions for simulation.
	clock             clock.Clock
	dialer            network.Dialer
	listenerFactory   network.ListenerFactory
	pluginServerMaker pluginServerFactory
	metricsRegistry   metrics.Registry // injected by caller; nil when metrics not enabled
	rmetrics          *reactorMetrics  // cached metric references (nil when registry not set)

	// Set before handlers run; nil keeps the kernel reader for partial reactors.
	readInterfaces func() ([]net.Interface, error)

	// instances holds per-instance BGP configuration and (for named VRFs)
	// isolated runtime maps, keyed by canonical "" for default and "<vrf>" for
	// named network instances. Guarded by mu.
	instances map[string]*instanceBGPConfig
	// vrfFollower watches Linux VRF device create/delete transitions for all
	// named-instance listeners. Guarded by mu.
	vrfFollower     *vrffollow.Follower
	vrfFollowerStop func()
	vrfLinkIndexes  func() (map[string]int, error)
	// vrfWaitMu is a leaf mutex guarding vrfListenerWaits (NEVER nested around
	// r.mu, because vrffollow.Listener invokes Waiting inside ListenNowOrLater
	// and Close while callers hold r.mu).
	vrfWaitMu        sync.Mutex
	vrfListenerWaits map[listenerKey]vrfDeviceWaitState

	peers map[netip.AddrPort]*Peer // keyed by netip.AddrPort (zero-alloc lookup)
	// peerList is the peers of r.peers as one immutable slice, for a reader
	// that MUST NOT wait on r.mu (publishedPeers). r.peers is its source:
	// putPeerLocked and dropPeerLocked replace it under r.mu held for writing,
	// New stores the empty one, and TestPublishedPeerListEqualsPeerMap
	// compares the two.
	peerList atomic.Pointer[[]*Peer]
	// replacements holds the peers a reconcile or a modify-peer operation has
	// removed, or is about to remove, and adds again (peer_replacement.go).
	// Guarded by mu. A connection from such a peer waits for the new Peer.
	replacements map[netip.AddrPort]*peerReplacement
	// inboundArrivals numbers the accepted connections. Each accept loop takes
	// the number before it hands the connection on, so the numbers follow the
	// order the connections were accepted in (joinPeerReplacement,
	// acceptedUnderAnotherPassword).
	inboundArrivals atomic.Uint64
	// passwordChanges holds, for each address whose peer came with another
	// TCP-MD5 password than the listening sockets had for it, the number of the
	// last connection accepted before that (peer_replacement_password.go).
	// Guarded by mu. It holds at most one entry for each configured address.
	passwordChanges map[netip.Addr]uint64
	// unknownInbound bounds the lines about connections no peer answers
	// (reportUnknownInbound).
	unknownInbound logWindow
	// peerGeneration moves when addPeerLocked adds a peer and when
	// doRemovePeer removes one. routeInbound reads it to see that a peer was
	// added while it looked for one, and tests read it to tell a settings
	// swap, which keeps the Peer, from a restart.
	peerGeneration atomic.Uint64
	// sharedRouterID is the SharedRouterIDPolicy in force. OPEN validation reads
	// it on session goroutines, so it is atomic and needs no reactor lock.
	sharedRouterID  atomic.Uint32
	routerIDs       routerIDClaims       // RFC 6286 Section 2.1 AS-wide BGP Identifier claims (own leaf mutex)
	listener        *Listener            // deprecated: single listener for backward compat
	listeners       map[string]*Listener // keyed by "addr:port" (local endpoint)
	signals         *SignalHandler
	api             *pluginserver.Server       // API server for CLI and external processes
	eventDispatcher *bgpserver.EventDispatcher // BGP event dispatch to plugins
	// bindEvents is eventDispatcher seen through the bind events alone
	// (peerBindEvents, peer_derived_bindings.go). Set beside it.
	bindEvents peerBindEvents
	// removalEvents is eventDispatcher seen through the removal down alone
	// (peerRemovalEvents, peer_removal.go). Set beside it.
	removalEvents peerRemovalEvents
	// readiness is eventDispatcher seen through the peer-ready question alone
	// (peerReadinessSource, peer_readiness.go). Set beside it.
	readiness peerReadinessSource

	// modifyFailLog bounds the modify-failure warning to one line per reason
	// per second. The failure is peer-influenceable and fires once per
	// destination, so a fan-out of N would otherwise turn one bad UPDATE into N
	// warnings at the peer's send rate. Zero value is ready; see
	// forward_modify_failure.go.
	modifyFailLog modifyFailureLog

	// wellKnownScanLog bounds the RFC 1997 scan-failure warning to one line per
	// second, for the same reason modifyFailLog is bounded: the payload comes
	// from a peer, so the line fires at the peer's send rate. Zero value is
	// ready; see forward_wellknown.go.
	wellKnownScanLog wellKnownScanLog

	// congestionEventLog, updateNotifyEventLog, and cacheAckLog bound repeating
	// operator warnings for failed EventBus emissions and expired cache batch
	// acknowledgements to one line per second each. Zero values are ready.
	congestionEventLog   wellKnownScanLog
	updateNotifyEventLog wellKnownScanLog
	cacheAckLog          wellKnownScanLog

	// pluginCapabilitySeam replaces api as the source of the capabilities plugins
	// declared for a peer. It is nil in production and set only by a test, exactly
	// as pluginServerMaker below. api's injector is filled only by a plugin's
	// startup declaration, so without it no test reaches the Restart State bit
	// gate that getPluginCapabilities (peer.go) applies to the OPEN.
	pluginCapabilitySeam func(selectors ...string) []plugin.InjectedCapability

	// filterTransportSeam replaces what a library chain's external member TALKS
	// TO. Nil in production. See filterTransport (filter_chain.go) for which
	// branches need it.
	filterTransportSeam filterTransport
	// exportOfferOwnerSeam replaces plugin-server lookup for CurrentExportOffer
	// renewal in unit tests. Nil in production.
	exportOfferOwnerSeam func(peer *Peer, excludedOwner string) (plugin.SelectedOwner, error)

	// Recent UPDATE cache for efficient forwarding via update-id
	recentUpdates *RecentUpdateCache

	// Per-destination-peer forward pool for async UPDATE forwarding.
	// ForwardUpdate dispatches pre-computed send ops here instead of
	// doing synchronous TCP writes, eliminating head-of-line blocking.
	fwdPool *fwdPool

	// sourcePolicy holds the in-place import invalidations a config
	// transaction owns until it is accepted or rejected (source_policy_reload.go).
	sourcePolicy sourcePolicyCoordinator
	// restoreImports also covers new session incarnations until a complete
	// restore policy can be selected (restore_admission.go).
	restoreImports atomic.Pointer[restoreImportHold]
	configIssues   bgpConfigIssues
	// operationCandidate is the current reload transaction's resolved
	// candidate config, shared by its operations (operation_candidate.go).
	operationCandidate operationCandidateSlot

	// fwdWeights tracks per-peer buffer demand and recalculates pool
	// budget when peers are added, removed, or complete EOR.
	fwdWeights *weightTracker

	// fwdOverflowMux is the shared mixed-size overflow pool for forward dispatch.
	// Provides byte-budgeted 4K and 64K buffer handles for overflow items.
	fwdOverflowMux *MixedBufMux

	// updateGroups indexes established peers by encoding context for
	// group-aware UPDATE building and forwarding. nil when disabled.
	updateGroups *UpdateGroupIndex

	// forwardDedupOff turns off sharing one UPDATE rebuild between forward
	// destinations whose edit sets are equal (forward_dedup.go).
	//
	// Negative, against ai/rules/config.md's positive-assertion rule,
	// because the ZERO VALUE has to mean "on". Every Reactor a test builds is a
	// struct literal, so a positive field would leave the feature silently off
	// in exactly the places that must exercise it. The env var operators see is
	// positive (ze.bgp.reactor.forward-dedup, default true) and this is its
	// inverse, set once at construction.
	//
	// It exists as an escape hatch rather than a tuning knob: the failure this
	// feature could have is one peer receiving another peer's UPDATE, and a
	// feature with that blast radius should be switchable off without also
	// giving up update groups.
	forwardDedupOff bool

	aigp            aigpState
	exportReconcile exportReconcileState

	// Immutable running authority, including private inactive member intent.
	configTree map[string]any
	// Lock-free mirror of configTree updated alongside every configTree write
	// under mu, so GetConfigTree can answer without taking mu (including when
	// called back from publishDeliveryGraphLocked while mu is held).
	configTreeSnap atomic.Pointer[map[string]any]

	// createdPeers names the peers `create bgp peer` built that no candidate
	// configuration has declared yet, by address, each with the name its entry
	// in configTree carries. A reload's candidate is read from the
	// configuration file, which such a peer is not in until `update bgp config`
	// writes it, so a reload keeps these peers rather than reading their
	// absence as a removal (ReloadRunning, SetConfigTree and
	// reconcilePeersJournaled, reactor_api.go). Guarded by mu.
	createdPeers map[netip.Addr]string

	// createdPeerMeta holds runtime bus authority (creator, granted endpoints,
	// and inherited RIB lines) recorded when `create bgp peer` builds a peer.
	// Entries survive temporary reload takeover so RestoreCreatedPeers keeps
	// them, and are removed when the peer leaves via RemovePeer. Guarded by mu.
	createdPeerMeta map[netip.Addr]createdPeerMeta

	// configReturns counts the reloads now running that bring an earlier
	// configuration back (BeginConfigReturn, created_peer_in_range.go). Above
	// zero, a range over a created peer removes the peer instead of being
	// refused.
	configReturns atomic.Int32

	// runningLoads counts the loads now running of the configuration ze starts with or
	// runs (BeginRunningLoad, reload_tree.go).
	runningLoads atomic.Int32

	connCallback    connectionCallback
	messageReceiver MessageReceiver       // Receives raw BGP messages
	eventBus        ze.EventBus           // Namespaced pub/sub for cross-component notifications (nil until SetEventBus)
	eventBusUnsubs  []func()              // Active EventBus unsubscribe funcs (populated by subscribeDaemonSignals and subscribeValidationGate)
	processSpawner  plugin.ProcessSpawner // PluginManager for process lifecycle (nil = Server self-manages)

	// neighborWatch is the state of the kernel neighbor table watch
	// neighborWatchWorker runs (reactor_iface.go). Nil until the worker
	// publishes its first state, which neighborWatchState reports as
	// not started rather than as running.
	neighborWatch          atomic.Pointer[neighborWatchState]
	addressWatch           atomic.Pointer[neighborWatchState]
	addressTableFailure    atomic.Pointer[watchRefreshFailure]
	linkScopeFailure       atomic.Pointer[watchRefreshFailure]
	neighborRefreshFailure atomic.Pointer[watchRefreshFailure]
	// addressTableReadMu is a leaf mutex held ONLY across reading every active
	// network instance's interface address table and recording the pass-level
	// addressTableFailure so neither a later successful instance nor an older
	// concurrent pass overwrites a newer pass's failure state. Lock order:
	// localAddressMu -> mu -> addressTableReadMu (never takes another lock).
	addressTableReadMu sync.Mutex
	// readLinkTablesMu is a leaf mutex held ONLY across the two kernel table
	// reads in readLinkTables so every link-scope publisher (watch fan-out,
	// reload, establishment) receives a monotonic sequence number in read order.
	readLinkTablesMu sync.Mutex
	linkTableSeq     uint64
	// localAddressMu orders the announcements of the interface addresses
	// (announceLocalAddresses): it is held from the read of the table until the
	// event is sent, so an older table never follows a newer one. It is taken
	// before mu: a goroutine that holds mu MUST NOT take it.
	localAddressMu sync.Mutex
	// localAddresses is what the last announcement said of each network instance.
	// All access holds localAddressMu.
	localAddresses map[string][]netip.Addr
	// localAddressesOwed says that the last announcement was not delivered, so the
	// next one is sent even when it says the same. All access holds localAddressMu.
	localAddressesOwed bool
	// localAddressesReadFailed says that the last announcement pass could not read
	// every instance's address table, so the next addressSync.apply retries reading
	// even when its own prefix snapshot did not change, without re-sending identical
	// fallback addresses while reads keep failing. All access holds localAddressMu.
	localAddressesReadFailed bool
	// gtsmPublishMu orders the GTSM publications (publishGTSMKernelState). It is
	// held from the read of the peer set until the gtsm component has reconciled
	// the kernel to it, so an older set never replaces a newer one. It is taken
	// before mu: a goroutine that holds mu MUST NOT take it.
	gtsmPublishMu sync.Mutex
	// gtsmRoutesHeld says that the listeners opened and the peers have not
	// started: a publication then writes the filter and leaves the host routes
	// owed (publishGTSMFilter). All access holds gtsmPublishMu.
	gtsmRoutesHeld bool
	// gtsmWithdrawn says that the publications of this run are closed
	// (closeGTSMLocked): the reactor withdrew its state, the daemon stopped, or
	// another reactor replaced this one. A goroutine that outlived that publishes
	// nothing. The next start clears it. All access holds gtsmPublishMu.
	gtsmWithdrawn bool
	// gtsmOffKernel says that the network of this reactor is simulated, so it
	// publishes no kernel state (KeepGTSMFromKernel). All access holds
	// gtsmPublishMu.
	gtsmOffKernel bool
	// gtsmJoining is the peers that a command or an undo is about to add
	// (publishGTSMWithJoining). All access holds gtsmPublishMu.
	gtsmJoining []*PeerSettings
	// gtsmPublishedInstances tracks named network instances whose GTSM slices
	// this reactor has published so removal and shutdown withdraw every one.
	// All access holds gtsmPublishMu.
	gtsmPublishedInstances map[string]struct{}
	// bindFailures retains the last refusal only while the endpoint is configured.
	// It is also the record of the listeners that wait for their address
	// (listenerFailure.waits). All access holds r.mu.
	bindFailures map[listenerSpec]listenerFailure
	// addressAwaited wakes addressWatchWorker when a listener starts to wait
	// (awaitAddressLocked). It holds one pending wake.
	addressAwaited chan struct{}

	// orderedIngressSteps is the unified, stage-ordered ingress pipeline: the
	// engine's loop-detection step plus the reactor-bound per-peer policy
	// chain (FilterStagePeerChain), sorted so the cross-system order is a
	// declared property. Built once in startAPIServer; the per-UPDATE pass in
	// notifyMessageReceiver iterates it (see filter_ordered.go).
	orderedIngressSteps []orderedIngressStep
	// orderedEgressSteps is the egress twin, used by forwardUpdateCore only:
	// the export policy chain, every plugin filter a member of it.
	orderedEgressSteps []orderedEgressStep
	// Attr mod handlers: per-attribute-code handlers for progressive build.
	// Keyed by attribute type code (uint8). Collected from registry at startup.
	attrModHandlers map[uint8]filterapi.AttrModHandler

	// rsForwardingEnabled caches whether the rs plugin has activated the
	// reactor's route-server fast-path forwarding capability (filterapi seam).
	// Read once at construction; the per-UPDATE fast-path gate checks this bool
	// so that, with the rs plugin absent, no native RS forwarding happens.
	rsForwardingEnabled bool

	// dynamicGroups holds group configs with `ip dynamic` + `range`.
	// Checked by findDynamicGroup when findPeerByAddr returns false.
	dynamicGroups []*DynamicGroupConfig

	// Peer lifecycle observers (called on state transitions)
	peerObservers []peerLifecycleObserver
	msgObservers  []MessageObserver
	observersMu   sync.RWMutex

	capture    *bGPCaptureRing
	rawCapture atomic.Pointer[BGPRawCaptureRing]

	// sessionCaptures tracks configured input registrations and exclusive
	// file-owner receipts (capture_replay.go). A config operation is recorded
	// into every one of them: the operation is peer-scoped, but its effect on
	// the reactor is global, so a replay of any captured session needs it.
	sessionCapturesMu sync.Mutex
	sessionCaptures   map[protocolCapture]captureRegistration

	// running is true from the end of StartWithContext until stop (from the
	// barrier on the standalone path). It opens listeners for groups added at
	// runtime (installDynamicGroupsLocked); a peer's listener follows
	// listenersStarted instead. It does NOT mean peers may start: in borrow
	// mode it is set before plugin startup has finished.
	running bool
	// listenersStarted is true, under r.mu, once startMultiListeners has
	// opened the listener for every configured pair, and false again once
	// stopAllListeners has closed them, which both the stop (cleanup) and an
	// aborted start (abortStartup) do. These are its only two writers.
	// addPeerLocked opens a listener for a peer it adds only while this holds:
	// before it, the start's own pass covers the peer. The standalone start
	// sets running only after its plugin waits, so a listener gated on running
	// left a passive peer added during those waits accepting nothing. Opening
	// one early is safe: a connection for a peer that is not started waits in
	// the peer's inbound slot until the barrier starts it (peersStarted).
	listenersStarted bool
	// peersStarted is the plugin startup barrier as the peer start paths read
	// it, under r.mu. StartPeers (borrow mode, after every plugin finished its
	// 5-stage startup) or the standalone StartWithContext (after its plugin
	// waits) sets it in the same critical section that copies r.peers for
	// starting, so a peer added by AddPeer or a dynamic-group accept is either
	// in that copy or started by its own path, never neither. Before it, such a
	// peer stays inert and a passive one's inbound socket waits in its
	// inbound slot (acceptOrReject). Without it a dynamic member accepted
	// during plugin startup reached Established before the filter plugins its
	// import chain names were connected, and its first UPDATE was rejected
	// ("plugin not connected").
	peersStarted bool
	// peerStartRefusal is why StartPeers refused to lift the barrier, under
	// r.mu. While the refused barrier is closed, the daemon keeps running
	// and names each held peer in the log and bgp-runtime. Publishing a
	// correction starts repaired peers and eventually opens the barrier.
	peerStartRefusal *undecodedFamilyRefusal
	// peerStartMu serializes plugin startup and published-config recovery.
	// It is always acquired before mu. Admission and doctor read the fields
	// below under mu; no server transaction lock is acquired from either.
	peerStartMu           sync.Mutex
	peerStartPublication  *peerStartPublication
	peerStartAccepted     uint64
	releasedDynamicGroups map[string]bool
	// doctorConfigFindings reads the saved tree judged by the config phase.
	// Installed by bgp/config before the reactor starts.
	doctorConfigFindings func(diagnostic.DoctorCheckContext) []ConfigFinding
	// deliveryPublished is set by the first publishDeliveryGraphLocked and read
	// under r.mu by every later peer change. Before it, the startup load's
	// AddPeer calls skip the publish so one build covers the whole configured
	// set; after it, every add and every remove republishes. It is NOT running:
	// StartWithContext publishes before the peers start and sets running after
	// they do, and a peer added in between would otherwise leave the index
	// stale with nothing to say so.
	deliveryPublished bool
	// deliveryGraph caches the compiled DeliveryGraph when running without a
	// pluginserver.Server (standalone tests). When r.api != nil,
	// r.api.DeliveryGraph() is authoritative.
	deliveryGraph atomic.Pointer[busgraph.DeliveryGraph]
	// busConfig and testBusEndpoints supply bus config and endpoint inputs
	// when publishDeliveryGraphLocked compiles a standalone graph without r.api.
	busConfig        plugin.BusConfig
	testBusEndpoints []busgraph.BusParticipantInput
	// stopping is set by stop() and by cleanup() (for a run its caller's context
	// ended) and cleared by Reactor.StartWithContext, each under r.mu. Each of
	// the three writes Peer.stopping of every peer under the same hold, and
	// StartWithContext is the one place Peer.stopping is cleared. It is
	// the reactor-tier twin of Peer.stopping (peer.go): between the
	// two, no peer either dials or is BORN once a stop has begun. running
	// cannot carry this -- StartWithContext refuses a second run on it, so
	// clearing it early would let a Start land inside a Stop and be torn down
	// by the cleanup of the run it replaced.
	stopping  bool
	startTime time.Time

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// updateDelay holds the initial routing update of every peer of the default
	// instance that reaches Established during startup convergence, and
	// instanceHolds has the hold of each named instance that defers. Inert until
	// deferAtStart arms them, which happens once: deferralStart holds when it did,
	// nil before (deferral_bound.go). It publishes the map then, and
	// nothing writes it afterwards: the hold of an instance that a reload
	// removes stays, for the case that it comes back. Read a hold through
	// updateDelayOf.
	updateDelay   updateDelayHold
	instanceHolds atomic.Pointer[map[string]*updateDelayHold]
	deferralStart atomic.Pointer[time.Time]

	// forwardingClearLogged has each cause of a clear Forwarding State bit that
	// was logged (logForwardingStateClear).
	forwardingClearLogged forwardingClearLog

	// drainMu serializes drain scope transitions and RunStopDrain / RunInstanceDrain runs.
	// drainScope and instanceDrainScopes hold immutable scopes read lock-free
	// by Session.writeUpdateBody.
	drainMu             sync.Mutex
	drainScope          atomic.Pointer[drainverdict.Scope]
	instanceDrainScopes atomic.Pointer[map[string]drainverdict.Scope]
	drainEpochCounter   uint64

	mu sync.RWMutex

	// API process synchronization state.
	// Embedded to access fields directly (e.g., r.apiStarted).
	aPISyncState

	// reloadFunc is called by Reload() to get the list of peers from config.
	// Set via SetReloadFunc. If nil, Reload() returns an error.
	reloadFunc ReloadFunc

	// treeReloadFunc builds the peers of a configuration tree the caller
	// hands over, through the same pipeline as reloadFunc. Set via
	// SetTreeReloadFunc (reload_tree.go).
	treeReloadFunc TreeReloadFunc

	// instanceTreeReloadFunc builds the peers, global defaults, and dynamic
	// groups of a named network instance's BGP subtree, carrying shared
	// top-level policy/bus/bfd definitions from fullTree. Set via
	// SetInstanceTreeReloadFunc (instance_reconcile.go).
	instanceTreeReloadFunc InstanceTreeReloadFunc

	// instanceFileReloadFunc builds the peers, global defaults, and dynamic
	// groups of a named network instance from a candidate config file on disk.
	// Set via SetInstanceFileReloadFunc (instance_reconcile.go).
	instanceFileReloadFunc InstanceFileReloadFunc

	// staticPeersFromTreeFunc resolves concrete static peers from an applied
	// config tree, skipping incomplete peers and excluding dynamic templates,
	// for read-only inspection (AppliedStaticPeers). Set via
	// SetStaticPeersFromTreeFunc (reload_tree.go).
	staticPeersFromTreeFunc StaticPeersFromTreeFunc

	// postStartFunc is called after the API server starts.
	// Used by config loader to wire deferred components (SSH executor, authz).
	postStartFunc func()

	// externalServer is true when the reactor borrows a hub-owned plugin server
	// (production, Config.Standalone == false) rather than self-hosting one. It is
	// derived from the construction mode (!Config.Standalone) in New, NOT inferred
	// at runtime from r.api. In borrow mode StartWithContext arms no startup
	// barrier (SetAPIProcessCount) and skips the plugin-startup waits, its own
	// signal handler, and inline peer start, to avoid deadlock, a race with the
	// running server's signals, and duplicate ownership when the reactor runs as
	// a config-driven plugin.
	externalServer bool
}

// SetPostStartFunc sets a function called after the API server starts.
// Used to wire components that depend on the Dispatcher (e.g., SSH executor, authz).
func (r *Reactor) SetPostStartFunc(f func()) {
	r.postStartFunc = f
}

// Dispatcher returns the command dispatcher, or nil if the API server hasn't started.
func (r *Reactor) Dispatcher() *plugindispatch.Dispatcher {
	if r.api == nil {
		return nil
	}
	return r.api.Dispatcher()
}

// APIServer returns the plugin server, or nil if not started.
func (r *Reactor) APIServer() *pluginserver.Server {
	return r.api
}

// New creates a new reactor with the given configuration.
func New(config *Config) *Reactor {
	maxEntries := config.RecentUpdateMax
	if maxEntries == 0 {
		maxEntries = 1000000 // Default: 1M entries
	}
	// Built here rather than only in startAPIServer, which is where it used to be
	// established. A nil map makes planAttr refuse every attribute edit and
	// suppress the route, so a Reactor that forwards before the API server has
	// started would drop routes for a reason that has nothing to do with them.
	// Plugins register their handlers at init(), which is complete before New
	// runs, so the map is fully populated here; startAPIServer rebuilding it
	// later is harmless.
	defaultAttrModHandlers := attrModHandlersWithDefaults()

	// ze.fwd.chan.size overrides the per-destination forward pool channel capacity.
	// Default: 64. Invalid/zero/negative values use default.
	fwdChanSize := env.GetInt("ze.fwd.chan.size", 0)
	// ze.fwd.pool.size overrides the overflow MixedBufMux byte budget.
	// Default: 0 (auto-sized from peer prefix maximums). Positive values
	// set an explicit byte budget. Negative values treated as 0.
	fwdPoolSize := max(env.GetInt("ze.fwd.pool.size", 0), 0)
	// ze.fwd.batch.limit caps items per drain-batch, bounding writeMu hold time (AC-24).
	// Default: 1024. 0 = unlimited. Negative values treated as 0.
	fwdBatchLimit := max(env.GetInt("ze.fwd.batch.limit", 1024), 0)

	// ze.fwd.pool.maxbytes caps combined memory across 4K+64K buffer pools (AC-27).
	// 0 = unlimited (default). Positive values enforce a shared byte budget.
	// When explicitly set, operator override takes precedence over auto-sizing.
	explicitMaxBytes := env.GetInt64("ze.fwd.pool.maxbytes", 0)
	initBufMuxBudget(explicitMaxBytes)
	initFwdWriteDeadline()

	originLifetime, originCancel := context.WithCancel(context.Background())
	origins, err := newOriginReceiptStore(originLifetime)
	if err != nil {
		originCancel()
		panic("BUG: new origin issuer: " + err.Error())
	}
	origins.cancel = originCancel
	if config.LocalAS != 0 {
		ribpolicy.PublishLocalOriginAS(networkinstance.DefaultTableID, config.LocalAS)
	}
	r := &Reactor{
		originReceipts:    origins,
		attrModHandlers:   defaultAttrModHandlers,
		config:            config,
		clock:             clock.RealClock{},
		dialer:            &network.RealDialer{},
		listenerFactory:   network.RealListenerFactory{},
		pluginServerMaker: pluginserver.NewServer,
		readInterfaces:    net.Interfaces,
		instances: map[string]*instanceBGPConfig{
			"": {
				Name:                "",
				TableID:             networkinstance.DefaultTableID,
				Port:                config.Port,
				RouterID:            config.RouterID,
				LocalAS:             config.LocalAS,
				SharedRouterID:      config.SharedRouterID,
				UpdateDelay:         config.UpdateDelay,
				DrainOnShutdownSec:  config.DrainOnShutdownSec,
				RestartUntil:        config.RestartUntil,
				ForwardingPreserved: config.ForwardingPreserved,
			},
		},
		peers:          make(map[netip.AddrPort]*Peer),
		listeners:      make(map[string]*Listener),
		addressAwaited: make(chan struct{}, 1),
		recentUpdates:  newRecentUpdateCache(maxEntries),
		fwdPool: newFwdPool(fwdBatchHandler, fwdPoolConfig{
			chanSize:   fwdChanSize,
			batchLimit: fwdBatchLimit,
		}),
		configTree:   config.ConfigTree,
		updateGroups: NewUpdateGroupIndexFromEnv(),
		// See the field's own comment for why the flag is stored inverted.
		forwardDedupOff: !env.GetBool("ze.bgp.reactor.forward-dedup", true),
		// Cache the RS fast-path forwarding capability at construction. Plugins
		// activate it from init() (which runs before any reactor is built), so a
		// binary without the rs plugin leaves this false and the fast path inert.
		rsForwardingEnabled: filterapi.RSForwardingEnabled(),
		// Ownership mode is explicit at construction: borrow (production) unless
		// Config.Standalone selects self-hosting. Derived once here rather than
		// inferred from r.api at startup.
		externalServer: !config.Standalone,
	}
	r.sharedRouterID.Store(uint32(config.SharedRouterID))
	// The published peer list starts empty, as r.peers does.
	r.peerList.Store(&[]*Peer{})
	// The initial drain scope is undrained (epoch 0, replaced equals active).
	r.drainScope.Store(&drainverdict.Scope{})
	emptyInstScopes := make(map[string]drainverdict.Scope)
	r.instanceDrainScopes.Store(&emptyInstScopes)

	if config.ConfigTree != nil {
		t := config.ConfigTree
		r.configTreeSnap.Store(&t)
	}

	// Create shared overflow MixedBufMux for forward dispatch.
	// Byte budget is auto-sized from peer prefix maximums, or overridden
	// by ze.fwd.pool.size (interpreted as byte budget when > 0).
	r.fwdOverflowMux = newMixedBufMux()
	if fwdPoolSize > 0 {
		// Operator override: ze.fwd.pool.size as byte budget.
		r.fwdOverflowMux.setByteBudget(int64(fwdPoolSize))
	}
	r.fwdPool.setOverflowMux(r.fwdOverflowMux)

	// Weight tracker: recalculates pool budget when peers change.
	// When ze.fwd.pool.maxbytes is not explicitly set (0), auto-size the
	// bufmux budget from peer prefix maximums. When explicitly set, the
	// operator's value is used and the callback only logs.
	// ze.fwd.pool.headroom adds extra bytes beyond the auto-sized baseline.
	// Ignored when ze.fwd.pool.maxbytes is explicitly set.
	headroom := env.GetInt64("ze.fwd.pool.headroom", 0)
	// minPoolBudget ensures at least one block of each buffer size can be
	// allocated even when peers have very low prefix maximums or no limit.
	// Without a floor, the auto-sized budget can be smaller than a single
	// block allocation, so Get() answers no buffer: a session's read loop
	// then waits for one (awaitReadBuffer), and a session whose hold timer
	// runs out first ends with Hold Timer Expired. Both pools share one
	// budget: the 4K pool serves pre-OPEN reads, and the 64K pool serves
	// post-negotiation reads when Extended Message (RFC 8654) is agreed. The floor must cover one block of each.
	minPoolBudget := int64(bufMuxBlockSize) * (int64(message.MaxMsgLen) + int64(message.ExtMsgLen))
	overflowMux := r.fwdOverflowMux // capture for closure
	if explicitMaxBytes <= 0 {
		r.fwdWeights = newWeightTracker(func(guaranteed, overflow int, ob overflowBudgetResult) {
			total := max(int64(guaranteed+overflow)*int64(message.MaxMsgLen)+headroom, minPoolBudget)
			updateBufMuxBudget(total)
			// Auto-size the shared overflow pool byte budget from per-peer
			// prefix maximums and negotiated message sizes.
			if fwdPoolSize <= 0 {
				overflowBytes := max(ob.bytes, minPoolBudget)
				overflowMux.setByteBudget(overflowBytes)
			}
		})
	} else {
		r.fwdWeights = newWeightTracker(nil)
	}

	// Congestion controller: two-threshold enforcement (Phase 5, AC-2/AC-4).
	teardownGrace := env.GetDuration("ze.fwd.teardown.grace", congestionGraceDefault)
	r.fwdPool.congestion = newCongestionController(congestionConfig{
		gracePeriod:    teardownGrace,
		poolUsedRatio:  r.fwdPool.poolUsedRatio,
		overflowDepths: r.fwdPool.overflowDepths,
		weights:        r.fwdWeights,
		onTeardown: congestionTeardownPeer(func(addr netip.AddrPort) *Peer {
			r.mu.RLock()
			p := r.peers[addr]
			r.mu.RUnlock()
			return p
		}),
		peerGRCapable: func(peerAddr string) bool {
			r.mu.RLock()
			defer r.mu.RUnlock()
			for _, p := range r.peers {
				if p.Settings().Address.String() != peerAddr {
					continue
				}
				p.mu.Lock()
				s := p.session
				p.mu.Unlock()
				if s == nil {
					return false
				}
				neg := s.Negotiated()
				return neg != nil && neg.GracefulRestart != nil
			}
			return false
		},
		onDenied: func() {
			if r.rmetrics != nil {
				r.rmetrics.fwdBufferDeniedTotal.Inc()
			}
		},
		onTeardownFired: func() {
			if r.rmetrics != nil {
				r.rmetrics.fwdTeardownTotal.Inc()
			}
		},
	})

	// Wire congestion callbacks to log peer congestion state transitions
	// and emit events to subscribed plugins.
	// These fire from ForwardUpdate caller goroutines (onCongested) and worker
	// goroutines (onResumed). Both take r.mu.RLock (emitCongestionEvent looks
	// the peer up), so no code may wait on a forward worker while holding r.mu:
	// cleanup stops the pool before it takes r.mu for that reason.
	// .String() allocates here but these are rare transitions, not per-UPDATE.
	r.fwdPool.onCongested = func(peerAddr netip.AddrPort) {
		reactorLogger().Warn("forward peer congested", "code", codeDoctorBGPPeerCongested, "fix", peerShowFix(peerAddr.Addr().String()), "peer", peerAddr)
		r.emitCongestionEvent(peerAddr.Addr(), bgpevents.EventCongested)
		if r.rmetrics != nil {
			r.rmetrics.fwdCongestionEvents.With(peerAddr.Addr().String(), networkinstance.DefaultName).Inc()
		}
	}
	r.fwdPool.onResumed = func(peerAddr netip.AddrPort) {
		reactorLogger().Info("forward peer resumed", "peer", peerAddr)
		r.emitCongestionEvent(peerAddr.Addr(), bgpevents.EventResumed)
		if r.rmetrics != nil {
			r.rmetrics.fwdCongestionResume.With(peerAddr.Addr().String(), networkinstance.DefaultName).Inc()
		}
	}

	// ze.cache.safety.valve overrides the safety valve duration for gap-based eviction.
	// Default: 5 minutes. Invalid values use default.
	if d := env.GetDuration("ze.cache.safety.valve", 0); d != 0 {
		r.recentUpdates.setSafetyValveDuration(d)
	}

	// ze.cache.pressure.* enables load-aware reclamation of passed-over cache entries.
	// When read-buffer pool utilization reaches the high-water percent, gap-evictable
	// entries are reclaimed on the shorter pressure valve instead of the 5-minute
	// safety valve, bounding how long a stuck consumer can pin pool buffers. High-water
	// 0 (default) leaves the feature disabled, preserving legacy behavior.
	if hw := env.GetInt("ze.cache.pressure.highwater", 0); hw > 0 {
		r.recentUpdates.setPressureHighWater(float64(hw) / 100.0)
		if d := env.GetDuration("ze.cache.pressure.valve", 30*time.Second); d > 0 {
			r.recentUpdates.setPressureValve(d)
		}
	}

	return r
}

// SetClock sets the clock used by the reactor and all child components.
// Must be called before StartWithContext. Propagates to all existing peers
// so that reconnect timers and session polling use the correct clock.
func (r *Reactor) SetClock(c clock.Clock) {
	r.clock = c
	r.recentUpdates.SetClock(c)
	r.fwdPool.SetClock(c)
	r.forEachPeerLocked(func(_ peerKey, p *Peer) {
		p.SetClock(c)
	})
}

// SetDialer sets the dialer used for outbound connections.
// Must be called before StartWithContext.
func (r *Reactor) SetDialer(d network.Dialer) {
	r.dialer = d
}

// SetListenerFactory sets the factory used to create listeners.
// Must be called before StartWithContext.
func (r *Reactor) SetListenerFactory(f network.ListenerFactory) {
	r.listenerFactory = f
}

// SetProcessSpawner sets the PluginManager as the process spawner.
// Must be called before StartWithContext. When set, the reactor passes
// it to Server so process creation is delegated to PluginManager.
func (r *Reactor) SetProcessSpawner(sp plugin.ProcessSpawner) {
	r.processSpawner = sp
}

// SetPluginServer sets an externally-created plugin server.
// When set, startAPIServer wires BGP handlers to this server instead
// of creating a new one. Used when the hub owns the plugin server lifecycle.
// Must be called before StartWithContext.
func (r *Reactor) SetPluginServer(s *pluginserver.Server) {
	r.api = s
}

// SetPluginServerAny is like SetPluginServer but accepts any, type-asserting
// to *pluginserver.Server. Used by bgp/plugin to avoid importing plugin/server.
func (r *Reactor) SetPluginServerAny(s any) {
	srv, ok := s.(*pluginserver.Server)
	if !ok {
		reportEngineDefect("plugin server wiring",
			"Ze was given the wrong plugin server type, so the BGP reactor has no plugin API.")
		slog.Error("SetPluginServerAny: expected *pluginserver.Server, got a different type; api left unset",
			"code", diagnostic.CodeDoctorInternalDefect,
			"type", reflect.TypeOf(s))
		return
	}
	r.api = srv
}

// SetEventBus sets the namespaced EventBus for cross-component notifications.
// Must be called before StartWithContext.
func (r *Reactor) SetEventBus(eb ze.EventBus) {
	r.eventBus = eb
	if r.eventDispatcher != nil {
		r.eventDispatcher.SetEventBus(eb)
	}
}

// SetEventBusAny is like SetEventBus but accepts any, type-asserting to
// ze.EventBus. Used by bgp/plugin to avoid importing ze in the plugin package.
func (r *Reactor) SetEventBusAny(eb any) {
	if e, ok := eb.(ze.EventBus); ok {
		r.SetEventBus(e)
	}
}

// StartPeers validates peer families and starts all configured peers.
// Called after all plugin tiers complete when using external server mode.
// MUST be called after StartWithContext.
func (r *Reactor) StartPeers() error {
	r.peerStartMu.Lock()
	defer r.peerStartMu.Unlock()
	r.mu.RLock()
	if r.peerStartRefusal != nil {
		// The plugin callback can also run during a tentative auto-load.
		// A previously refused start belongs to the publication decision.
		r.mu.RUnlock()
		return nil
	}
	configured := make(map[peerKey]*Peer, r.totalPeerCountLocked())
	r.forEachPeerLocked(func(k peerKey, peer *Peer) {
		configured[k] = peer
	})
	r.mu.RUnlock()

	if err := r.validatePeerFamiliesByKey(configured); err != nil {
		r.refusePeerStart(err)
		return err
	}

	r.preparePeerStartupByKey(configured)

	// Lift the barrier and take the start set in one critical section: a peer
	// AddPeer or a dynamic-group accept adds after this is started by that
	// path, and one added before it is in this copy (Reactor.peersStarted).
	peersToStart := r.openPeerStartBarrierByKey()
	for _, peer := range peersToStart {
		r.startPeerOrHoldOpenTooLarge(peer)
	}
	reactorLogger().Info("bgp peers started")
	return nil
}

// preparePeerStartupByKey establishes the common preconditions before the first
// ordinary or repaired peer starts. configured MUST hold the peers of every
// network instance: their bounds are decided together (deferAtStart).
func (r *Reactor) preparePeerStartupByKey(configured map[peerKey]*Peer) {
	// Arm the startup convergence holds BEFORE the first peer starts, so no peer
	// can reach Established through the unheld path while its hold is being set
	// up. The holds wait for these peers BY NAME: a dynamic-group member is
	// held like any other peer and never counted toward convergence, even one
	// accepted during plugin startup and so already in r.peers, and a neighbor
	// a later config reload adds is not part of this startup's convergence
	// either (updateDelayHold.atStart).
	r.deferAtStart(configured)

	// RFC 4271 Section 5.1.3: bgp-rib knows every address of this router before
	// a peer can send it a route (local_addresses.go).
	r.announceLocalAddresses()

	// Before the first peer dials, and after Ze's static routes: this call
	// writes the host routes. StartWithContext published the filter before the
	// listeners opened, so the filter changes here only for a peer added or
	// changed since, or for what the kernel refused then (gtsm.SetPeers).
	r.publishGTSMAtPeerStart()
	// Ask any already-running internal or forked IGP source to replay its SRv6
	// locator-originator snapshot before peers open (register_locator_origin.go).
	r.requestLocatorOriginReplay()
}

func (r *Reactor) openPeerStartBarrierByKey() map[peerKey]*Peer {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.openPeerStartBarrierByKeyLocked()
}

// openPeerStartBarrierByKeyLocked is openPeerStartBarrierByKey for a caller that
// already holds r.mu for writing. The caller MUST start every peer it answers,
// those of the named network instances included: nothing else starts them.
func (r *Reactor) openPeerStartBarrierByKeyLocked() map[peerKey]*Peer {
	r.peersStarted = true
	r.peerStartRefusal = nil
	peers := make(map[peerKey]*Peer, r.totalPeerCountLocked())
	r.forEachPeerLocked(func(k peerKey, peer *Peer) {
		if !peer.releasedAfterRefusal {
			peers[k] = peer
		}
		peer.releasedAfterRefusal = false
	})
	r.releasedDynamicGroups = nil
	return peers
}

// refusePeerStart records that StartPeers refused to lift the peer start
// barrier, and names in an error log every peer it holds. A reload can rerun
// StartPeers after the barrier opened; its failure holds no peer.
// Safe for concurrent use; MUST NOT be called with r.mu held.
func (r *Reactor) refusePeerStart(refusal *undecodedFamilyRefusal) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.peersStarted {
		return
	}
	r.peerStartRefusal = refusal
	r.forEachPeerLocked(func(_ peerKey, peer *Peer) {
		if !peer.releasedAfterRefusal {
			logPeerHeldAfterRefusal(peer, refusal)
		}
	})
}

// logPeerHeldByRefusalLocked names a peer added behind a refused barrier.
// Its configuration may have changed since the refusal. Caller MUST hold r.mu.
func (r *Reactor) logPeerHeldByRefusalLocked(peer *Peer) {
	if r.peerStartRefusal == nil {
		return
	}
	all := make(map[peerKey]*Peer, r.totalPeerCountLocked())
	r.forEachPeerLocked(func(k peerKey, p *Peer) {
		all[k] = p
	})
	logPeerHeldAfterRefusal(peer, r.validatePeerFamiliesByKey(all))
}

// logPeerHeldAfterRefusal reports the remedy that applies to the held peer.
// A nil current refusal means the configured families are now decodable.
func logPeerHeldAfterRefusal(peer *Peer, current *undecodedFamilyRefusal) {
	if current == nil {
		reactorLogger().Error("peer is waiting for its corrected configuration to be committed",
			"peer", peer.Settings().Address, "code", codeDoctorBGPPeersNotStarted, "fix", peerStartCommitFix)
		return
	}
	reactorLogger().Error("peer will not start: the BGP peer start was refused",
		"peer", peer.Settings().Address,
		"reason", current,
		"code", codeDoctorBGPPeersNotStarted,
		"fix", current.fix(),
	)
}

// ConfiguredAutoLoad returns the BGP-specific auto-load families extracted
// from peer settings. Used by the hub to update the plugin server so the
// family auto-load phase has the data it needs.
func (r *Reactor) ConfiguredAutoLoad() []string {
	return r.config.ConfiguredFamilies
}

// ReactorLifecycleAdapter returns a ReactorLifecycle implementation that
// delegates to this reactor. Used to register the reactor with the
// PluginCoordinator when BGP loads as a config-driven plugin.
// Returns any to satisfy registry.BGPReactorHandle interface.
func (r *Reactor) ReactorLifecycleAdapter() any {
	return &reactorAPIAdapter{r: r}
}

// PeerDiffCount returns the number of peer changes (adds + removes) between
// the current reactor state and a candidate BGP config tree.
// Used by the BGP plugin to compute a proportional budget estimate.
func (r *Reactor) PeerDiffCount(bgpTree map[string]any) (int, error) {
	a := &reactorAPIAdapter{r: r}
	return a.peerDiffCount(bgpTree)
}

// ReconcilePeersWithJournal applies peer changes from a BGP config tree,
// wrapping each operation in the provided journal for rollback support.
// The caller is responsible for calling journal.Rollback() on failure
// or journal.Discard() on success.
func (r *Reactor) ReconcilePeersWithJournal(bgpTree map[string]any, j registry.ConfigJournal) (result error) {
	defer func() { r.configIssues.recordReconcileResult(result, false) }()
	// Record the reconcile into every open protocol event capture before it is
	// applied, so a replayed session shows the config the reactor was moving
	// to at the moment its peer behavior changed (capture_replay.go).
	//
	// Guarded on CapturesOpen because the ARGUMENT is the expensive part:
	// mapToJSON marshals the whole BGP tree and copies the result into a byte
	// slice. A daemon with no capture open must not pay that on every reload.
	if r.CapturesOpen() {
		r.CaptureConfigEvent(capture.OpReconcile, "", []byte(mapToJSON(bgpTree)))
	}

	a := &reactorAPIAdapter{r: r}
	loaded, err := a.loadPeersFullOrTree(bgpTree)
	if err != nil {
		return fmt.Errorf("load peers: %w", err)
	}
	return a.reconcilePeersJournaled(loaded.peers, loaded.globals, loaded.groups, "apply config diff", j)
}

// eventKeyPeer is the JSON key that carries the peer address in the payload of
// the (bgp, congested), (bgp, resumed) and (bgp, update-notification) events.
// It is not configListNamePeer: that names a config tree level, this a payload field.
const eventKeyPeer = "peer"

// emitCongestionEventBus emits a (bgp, congested) or (bgp, resumed) event
// depending on eventType. eventType MUST be bgpevents.EventCongested or
// bgpevents.EventResumed. No-op if no EventBus.
func (r *Reactor) emitCongestionEventBus(peerAddr, eventType string) {
	if r.eventBus == nil {
		return
	}
	data, err := json.Marshal(map[string]string{eventKeyPeer: peerAddr})
	if err != nil {
		return
	}
	if _, err := r.eventBus.Emit(bgpevents.Namespace, eventType, string(data)); err != nil {
		subject := peerAddr
		if subject == "" {
			subject = "reactor"
		}
		if emit, suppressed := r.congestionEventLog.allow(r.nowUnixNano()); emit {
			reactorLogger().Warn("bgp congestion event not delivered on event bus",
				"code", bgpserver.CodeDoctorBGPPluginEventsUndelivered,
				"peer", subject,
				"event", eventType,
				"why", "plugins or components watching BGP peer congestion state may miss this transition",
				"fix", bgpserver.PluginEventsUndeliveredFix,
				"suppressed-since-last", suppressed,
				"error", err)
		}
		report.RaiseErrorFixOnce(reportSourceBGP, bgpserver.CodeDoctorBGPPluginEventsUndelivered, subject,
			report.FitMessage("BGP "+eventType+" event for peer "+subject+" was not delivered on the event bus: "+err.Error()),
			bgpserver.PluginEventsUndeliveredFix, wellKnownScanLogInterval)
	}
}

// eventSubscriberChecker is an optional fast-path interface implemented by
// *pluginserver.Server so hot-path emitters can skip payload construction when
// nothing listens for an event.
type eventSubscriberChecker interface {
	HasEventSubscribers(namespace, eventType string) bool
}

// appendJSONString appends s as a JSON-encoded string to tb without allocating
// or using reflection.
func appendJSONString(tb *textbuf.Buffer, s string) {
	const hexDigits = "0123456789abcdef"
	tb.Byte('"')
	for i := range len(s) {
		c := s[i]
		switch c {
		case '"':
			tb.Str(`\"`)
		case '\\':
			tb.Str(`\\`)
		case '\b':
			tb.Str(`\b`)
		case '\f':
			tb.Str(`\f`)
		case '\n':
			tb.Str(`\n`)
		case '\r':
			tb.Str(`\r`)
		case '\t':
			tb.Str(`\t`)
		default:
			if c < 0x20 {
				tb.Str(`\u00`).Byte(hexDigits[c>>4]).Byte(hexDigits[c&0x0f])
			} else {
				tb.Byte(c)
			}
		}
	}
	tb.Byte('"')
}

// emitUpdateNotificationEvent emits a lightweight (bgp, update-notification)
// event with the peer address and direction. This is observability-only --
// the full UPDATE wire payload is delivered through the EventDispatcher.
// No-op if no EventBus is configured or if the EventBus reports zero
// subscribers for (bgp, update-notification).
func (r *Reactor) emitUpdateNotificationEvent(peerAddr, direction string) {
	if r.eventBus == nil {
		return
	}
	if checker, ok := r.eventBus.(eventSubscriberChecker); ok {
		if !checker.HasEventSubscribers(bgpevents.Namespace, bgpevents.EventUpdateNotification) {
			return
		}
	}
	var payload textbuf.Buffer
	payload.Reset()
	payload.Str(`{"direction":`)
	appendJSONString(&payload, direction)
	payload.Str(`,"peer":`)
	appendJSONString(&payload, peerAddr)
	payload.Byte('}')
	if _, err := r.eventBus.Emit(bgpevents.Namespace, bgpevents.EventUpdateNotification, payload.String()); err != nil {
		subject := peerAddr
		if subject == "" {
			subject = "reactor"
		}
		if emit, suppressed := r.updateNotifyEventLog.allow(r.nowUnixNano()); emit {
			reactorLogger().Warn("bgp update-notification event not delivered on event bus",
				"code", bgpserver.CodeDoctorBGPPluginEventsUndelivered,
				"peer", subject,
				"direction", direction,
				"event", bgpevents.EventUpdateNotification,
				"why", "plugins or observers watching lightweight BGP update notifications may miss activity for this peer",
				"fix", bgpserver.PluginEventsUndeliveredFix,
				"suppressed-since-last", suppressed,
				"error", err)
		}
		report.RaiseErrorFixOnce(reportSourceBGP, bgpserver.CodeDoctorBGPPluginEventsUndelivered, subject,
			report.FitMessage("BGP update-notification ("+direction+") event for peer "+subject+" was not delivered on the event bus: "+err.Error()),
			bgpserver.PluginEventsUndeliveredFix, wellKnownScanLogInterval)
	}
}

// SetMetricsRegistry sets the metrics registry for Prometheus instrumentation.
// Must be called before StartWithContext. The caller owns the registry and
// HTTP server; the reactor only registers and increments metrics.
func (r *Reactor) SetMetricsRegistry(reg metrics.Registry) {
	r.metricsRegistry = reg
}

// SetReloadFunc sets the function that will be called to reload config.
// This must be set before Start() for SIGHUP reload to work.
func (r *Reactor) SetReloadFunc(fn ReloadFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadFunc = fn
}

// SetConfigPath sets the config file path for reload.
func (r *Reactor) SetConfigPath(path string) {
	r.config.ConfigPath = path
}

// SetRestartUntil sets the end of the window a planned restart was granted. The
// Forwarding State bit is sent only before it (RFC 4724 Section 4.1). Whether the
// Restart State bit is sent comes from SetRestartStart, and no time limits it.
// MUST be called before StartWithContext -- not safe for concurrent use.
func (r *Reactor) SetRestartUntil(t time.Time) {
	r.config.RestartUntil = t
}

// SetForwardingPreserved records whether the FIB writers that run keep the routes
// of any family over a restart, one of the conditions of the per-family Forwarding State
// bit (forwardingStateKept).
// MUST be called before StartWithContext -- not safe for concurrent use.
func (r *Reactor) SetForwardingPreserved(preserved bool) {
	r.config.ForwardingPreserved = preserved
}

// ExecuteCommand dispatches a text command through the API server's dispatcher.
// Returns the response data or an error. Safe to call before Start() — returns
// an error if the API server is not yet initialized.
func (r *Reactor) ExecuteCommand(input string) (string, error) {
	if r.api == nil {
		return "", errServerNotReady
	}
	// Sender stays unset: this entry point takes a command string and no caller,
	// so it cannot say whether a process or an operator produced it. A command
	// that would put a message on a peer's wire is refused here by name rather
	// than granted the operator's authority (send_permission.go). A caller that
	// needs one must reach the dispatcher through a surface that states its
	// sender (cmd/ze/hub/main_servers.go).
	ctx := &plugindispatch.CommandContext{Server: r.api}
	resp, err := r.api.Dispatcher().Dispatch(ctx, input)
	if err != nil {
		return "", err
	}
	if resp == nil {
		return "", nil
	}
	if resp.Error != "" {
		return "", errors.New(resp.Error)
	}
	if resp.Data == nil {
		return "", nil
	}
	b, err := json.Marshal(resp.Data)
	if err != nil {
		return "", fmt.Errorf("marshal response: %w", err)
	}
	return string(b), nil
}

// ConfigTree returns the immutable internal running map.
// Public consumers MUST project its private member intent to active data.
func (r *Reactor) ConfigTree() map[string]any {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.configTree
}

// Running returns true if the reactor is running.
func (r *Reactor) Running() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.running
}

// Peers returns all configured peers across all instances.
func (r *Reactor) Peers() []*Peer {
	r.mu.RLock()
	defer r.mu.RUnlock()

	peers := make([]*Peer, 0, r.totalPeerCountLocked())
	r.forEachPeerLocked(func(_ peerKey, p *Peer) {
		peers = append(peers, p)
	})
	return peers
}

// EnableCapture allocates the BGP capture ring.
func (r *Reactor) EnableCapture() {
	if r.capture == nil {
		r.capture = newBGPCaptureRing(r.clock)
	}
}

// CaptureSnapshot returns captured BGP messages. Nil-safe.
func (r *Reactor) CaptureSnapshot(limit int, peer netip.Addr) []BGPCaptureEntry {
	if r.capture == nil {
		return nil
	}
	return r.capture.Snapshot(limit, peer)
}

// EnableRawCapture allocates the raw byte capture ring for pcap export.
func (r *Reactor) EnableRawCapture() {
	r.rawCapture.CompareAndSwap(nil, newBGPRawCaptureRing(r.clock))
}

// DisableRawCapture releases the raw capture ring.
func (r *Reactor) DisableRawCapture() {
	r.rawCapture.Store(nil)
}

// RawCaptureSnapshot returns raw captured bytes. Nil-safe.
func (r *Reactor) RawCaptureSnapshot(limit int) []BGPRawCaptureEntry {
	rc := r.rawCapture.Load()
	if rc == nil {
		return nil
	}
	return rc.Snapshot(limit)
}

// BGPRawCaptureSnapshot satisfies plugin.BGPRawCaptureProvider.
func (r *Reactor) BGPRawCaptureSnapshot(limit int) []plugin.BGPRawCaptureEntry {
	rc := r.rawCapture.Load()
	if rc == nil {
		return nil
	}
	internal := rc.Snapshot(limit)
	out := make([]plugin.BGPRawCaptureEntry, len(internal))
	for i, e := range internal {
		dir := capDirIn
		if e.Direction == 1 {
			dir = capDirOut
		}
		out[i] = plugin.BGPRawCaptureEntry{
			Timestamp:   e.Timestamp.UTC().Format(time.RFC3339Nano),
			Direction:   dir,
			PeerAddr:    e.PeerAddr.String(),
			LocalAddr:   e.LocalAddr.String(),
			Data:        e.Data,
			OriginalLen: e.OriginalLen,
		}
	}
	return out
}

// BGPCaptureSnapshot satisfies plugin.BGPCaptureProvider.
func (r *Reactor) BGPCaptureSnapshot(limit int, peer string) []plugin.BGPCaptureRecord {
	if r.capture == nil {
		return nil
	}
	var peerAddr netip.Addr
	if peer != "" {
		peerAddr, _ = netip.ParseAddr(peer)
	}
	internal := r.capture.Snapshot(limit, peerAddr)
	out := make([]plugin.BGPCaptureRecord, len(internal))
	for i, e := range internal {
		out[i] = plugin.BGPCaptureRecord{
			Timestamp: e.Timestamp,
			Direction: e.Direction,
			PeerAddr:  e.PeerAddr,
			MsgType:   e.MsgType,
			ByteCount: e.ByteCount,
			ErrorCode: e.ErrorCode,
			ErrorSub:  e.ErrorSub,
		}
	}
	return out
}

// PeerFSMHistory returns the FSM transition history of the peer whose identity
// is key: its address and port, the key r.peers holds it under
// (PeerSettings.PeerKey). Two sessions configured on one address with
// different ports are two peers, and each answers its own history; a lookup
// by the address alone would answer whichever of them a walk met first. The
// bool is false when no peer holds key. One map read, so a caller asking for
// every selected peer costs one read per peer. Satisfies
// plugin.FSMHistoryProvider.
func (r *Reactor) PeerFSMHistory(key netip.AddrPort) ([]plugin.FSMTransitionRecord, bool) {
	r.mu.RLock()
	p, ok := r.peers[key]
	r.mu.RUnlock()
	if !ok {
		return nil, false
	}
	// The ring has its own lock (fsmHistory), so the snapshot needs no r.mu.
	internal := p.fSMHistory()
	out := make([]plugin.FSMTransitionRecord, len(internal))
	for i, t := range internal {
		out[i] = plugin.FSMTransitionRecord{
			Timestamp: t.Timestamp,
			From:      t.From,
			To:        t.To,
			Reason:    t.Reason,
		}
	}
	return out, true
}

// PluginNames returns the names of all configured plugins.
func (r *Reactor) PluginNamesForTest() []string {
	names := make([]string, len(r.config.Plugins))
	for i := range r.config.Plugins {
		names[i] = r.config.Plugins[i].Name
	}
	return names
}

// ListenAddr returns the listener's bound address.
//
// Deprecated: Use ListenAddrs() for multi-listener support.
func (r *Reactor) ListenAddr() net.Addr {
	r.mu.RLock()
	defer r.mu.RUnlock()

	// Return legacy listener if set
	if r.listener != nil {
		return r.listener.Addr()
	}
	// Return first listener from multi-listener map (for backward compat)
	for _, l := range r.listeners {
		if addr := l.Addr(); addr != nil {
			return addr
		}
	}
	return nil
}

// ListenAddrs returns all addresses the reactor is listening on across all instances.
func (r *Reactor) ListenAddrs() []net.Addr {
	r.mu.RLock()
	defer r.mu.RUnlock()

	addrs := make([]net.Addr, 0, len(r.listeners)+1)

	// Include legacy listener if set
	if r.listener != nil {
		if addr := r.listener.Addr(); addr != nil {
			addrs = append(addrs, addr)
		}
	}

	// Include all multi-listeners across default and named instances
	r.forEachListenerLocked(func(_ listenerKey, l *Listener) {
		if addr := l.Addr(); addr != nil {
			addrs = append(addrs, addr)
		}
	})
	return addrs
}

// Stats returns current reactor statistics.
func (r *Reactor) Stats() *Stats {
	r.mu.RLock()
	defer r.mu.RUnlock()

	stats := &Stats{
		StartTime: r.startTime,
		PeerCount: r.totalPeerCountLocked(),
		RouterID:  r.config.RouterID,
		LocalAS:   r.config.LocalAS,
	}
	if r.running {
		stats.Uptime = r.clock.Now().Sub(r.startTime)
	}
	return stats
}

// StatsInInstance returns reactor statistics scoped to one network instance
// ("" or "default" = default instance). A named instance never echoes the
// default instance's RouterID or LocalAS.
func (r *Reactor) StatsInInstance(networkInstance string) *Stats {
	inst := canonicalInstance(networkInstance)
	r.mu.RLock()
	defer r.mu.RUnlock()

	stats := &Stats{
		StartTime: r.startTime,
		PeerCount: len(r.peerMapLocked(inst)),
	}
	if inst == "" {
		if r.config != nil {
			stats.RouterID = r.config.RouterID
			stats.LocalAS = r.config.LocalAS
		}
	} else if ic := r.instances[inst]; ic != nil {
		stats.RouterID = ic.RouterID
		stats.LocalAS = ic.LocalAS
	}
	if r.running {
		stats.Uptime = r.clock.Now().Sub(r.startTime)
	}
	return stats
}

// setConnectionCallback sets the callback for matched incoming connections.
func (r *Reactor) setConnectionCallback(cb connectionCallback) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.connCallback = cb
}

// setMessageReceiver sets the receiver for raw BGP messages.
// When set, OnMessageReceived is called with raw wire bytes for all message types.
// This allows the receiver to control parsing based on format configuration.
func (r *Reactor) setMessageReceiver(receiver MessageReceiver) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messageReceiver = receiver
}

// Start begins the reactor with a background context.
func (r *Reactor) Start() error {
	return r.StartWithContext(context.Background())
}

// StartWithContext begins the reactor with the given context.
func (r *Reactor) StartWithContext(ctx context.Context) error {
	// Before a listener opens, so no connection below a GTSM peer's floor
	// completes its handshake while the plugins start. The configuration has
	// already filled the peers and the groups. The selected firewall plugin has
	// loaded its backend by then (StartAfter, ../plugin/register.go). It is
	// before the lock because the publication takes it. A failure is logged and
	// does not stop the start: preparePeerStartupByKey publishes again, with the
	// host routes.
	//
	// RFC 5082 Section 2.2: "For maximal protection, ingress filtering should be applied before the packet goes through the scarce resource."
	r.publishGTSMFilter()

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.running {
		return ErrAlreadyRunning
	}
	// The daemon orders a selected provider's startup handshake before this
	// boundary; deferred VPP work may remain owed. Keep this validation under
	// r.mu until startMultiListeners publishes listenersStarted, so an AddPeer
	// cannot slip between the startup check and live admission checks.
	if err := r.validatePeerTransportsLocked(nil); err != nil {
		return err
	}

	// A fresh run is not stopped by the previous one's seal, and lifting the
	// seal is one act rather than two: this is the only place either half of it
	// is cleared, and it happens under the same r.mu that stop() sets both
	// halves under. Peer.StartWithContext used to clear Peer.stopping itself,
	// which let a peer start under a stop that had already marked and notified
	// it (StartPeers holds no lock while it starts them).
	r.stopping = false
	// A fresh run closes the peer start barrier again: its peers wait for this
	// run's plugin startup, not the previous run's (Reactor.peersStarted).
	r.peersStarted = false
	r.peerStartRefusal = nil
	r.peerStartPublication = nil
	r.releasedDynamicGroups = nil
	r.forEachPeerLocked(func(_ peerKey, peer *Peer) {
		peer.releasedAfterRefusal = false
		peer.stopping.Store(false)
	})

	r.ctx, r.cancel = context.WithCancel(ctx)
	if r.originReceipts == nil {
		panic("BUG: reactor has no origin issuer")
	}
	if err := r.originReceipts.bindLifetime(r.ctx); err != nil {
		r.cancel()
		return err
	}
	r.startTime = r.clock.Now()
	// From here the run is live for `show doctor`: abortStartup and cleanup
	// withdraw it, so the bgp-runtime check never judges a reactor that ended.
	doctorReactors.publish(r)

	// Register BGP metrics into the injected registry (if set by caller).
	if r.metricsRegistry != nil {
		version, _ := plugindispatch.GetVersion()
		var ridBuf textbuf.Buffer
		routerID := ridBuf.Reset().Uint(uint64(r.config.RouterID >> 24 & 0xFF)).Byte('.').Uint(uint64(r.config.RouterID >> 16 & 0xFF)).Byte('.').Uint(uint64(r.config.RouterID >> 8 & 0xFF)).Byte('.').Uint(uint64(r.config.RouterID & 0xFF)).String()
		r.rmetrics = initReactorMetrics(r.metricsRegistry, version,
			routerID, textbuf.StringUint(uint64(r.config.LocalAS)))
		for _, inst := range r.activeInstancesLocked() {
			r.rmetrics.peersConfigured.With(metricInstanceLabel(inst)).Set(float64(len(r.peerMapLocked(inst))))
			if inst != "" {
				if ic := r.instances[inst]; ic != nil {
					r.rmetrics.setInfoForInstance(inst, localRouterIDString(ic.RouterID), textbuf.StringUint(uint64(ic.LocalAS)))
				}
			}
		}
		r.forEachPeerLocked(func(k peerKey, peer *Peer) {
			r.rmetrics.bindPeerGauges(k.addr, peer)
		})
		// ze_task_panics_total{component="bgp"}: the BGP panic boundary's count.
		bgpPanics().guard.SetMetricsRegistry(r.metricsRegistry)
		// The attribute-modification contract counters. The AttrMod handlers
		// register at init() via filterapi.RegisterAttrModHandler and run during
		// the progressive build whether or not the plugin that supplied them is
		// running, so a plugin's ConfigureMetrics hook would leave these
		// counters dead.
		filterapi.SetAttrModMetricsRegistry(r.metricsRegistry)
		// Loop detection's counters, for the same reason: it is the engine's
		// own protocol step (buildOrderedIngressSteps), not a run plugin.
		loopdetect.SetMetricsRegistry(r.metricsRegistry)
		// The library chains' refused-set counter, for the same reason: a chain
		// is compiled from config, not run as a plugin (policychain/metrics.go).
		policychain.SetMetricsRegistry(r.metricsRegistry)
		// The announce size guard's counter, for the same reason: both drop sites
		// are free functions with no Reactor to read rmetrics off
		// (announce_metrics.go).
		setAnnounceMetricsRegistry(r.metricsRegistry)
		go r.metricsUpdateLoop()
	}

	// Start background gap scan goroutine for the recent update cache.
	r.recentUpdates.Start()

	// The address table watch needs no event bus and no interface config,
	// like the neighbor watch below. It opens before the listeners start, so
	// an address that moves while they start is a change it applies.
	r.startAddressWatch()
	r.subscribeDaemonSignals()
	r.subscribeValidationGate()
	// Before the listeners and peers start, so every active export policy is
	// covered by a filter plugin's definition notice.
	r.subscribeFilterDefinitions()
	// Before the peers start, so no notice about a waiting peer is missed.
	r.subscribePeerReadiness()
	r.subscribeLocatorOrigins()
	// Before the peers start, so no report of a selection is missed.
	r.subscribeSelectionComplete()
	// The neighbor table watch needs no event bus and no interface config:
	// RFC 2545 Section 3's third-party Link-Local must follow the table in a
	// BGP-only config, where no interface monitor runs.
	r.startNeighborWatch()

	// Start global listener if ListenAddr is configured.
	if r.config.ListenAddr != "" {
		r.listener = NewListener(r.config.ListenAddr)
		r.listener.SetClock(r.clock)
		// Apply MD5 peers and GTSM listen-socket TTL to the global listener.
		r.listener.SetListenerFactory(r.newListenerFactory(r.config.Port))
		r.listener.SetHandlerSource(func() connectionHandler {
			arrival := r.inboundArrivals.Add(1)
			return func(conn net.Conn) { r.serveConnection(conn, arrival) }
		})
		if err := r.listener.StartWithContext(r.ctx); err != nil {
			r.abortStartup()
			return err
		}
	}

	if err := r.startMultiListeners(); err != nil {
		r.abortStartup()
		return err
	}

	if err := r.startAPIServer(); err != nil {
		r.abortStartup()
		return err
	}
	// Subscribe to plugin participant exits after r.api is initialized so any
	// replay fence owner that exits lowers its hold instead of wedging forwarding.
	r.subscribeReplayFenceExit()

	// Run post-start hook after API server is ready.
	// This wires deferred components that depend on the Dispatcher.
	if r.postStartFunc != nil {
		r.postStartFunc()
	}

	// When running under an external plugin server (the hub), the hub owns
	// all OS signal handling (SIGINT/SIGTERM shutdown, SIGHUP reload). A
	// duplicate SIGHUP handler here would race the hub for the server's
	// txLock -- after commit 559b3e9b the loser errors out with
	// ErrReloadInProgress instead of blocking. Standalone reactor paths
	// keep the legacy behavior via externalServer == false.
	if !r.externalServer {
		r.startSignalHandler()
	}

	// Publish the peer-to-process index once for the whole configured set
	// (delivery_graph.go). The startup load calls AddPeer once per peer and
	// AddPeer skips the publish until the index is live, so this is the one
	// build the config load pays for. Every later change republishes from
	// AddPeer or RemovePeer, which is every path a changed attach block can
	// take: a peer whose operator block changed is torn down and re-added. A
	// derived feed-only binding is delivered in place, and that delivery
	// republishes too (peer_derived_bindings.go).
	//
	// BEFORE the peers start, and that ordering is the whole point. Delivery
	// reads this index and an empty one feeds nobody, so a peer that reached
	// its first state change ahead of the publish would have that event
	// dropped -- a fail-closed guard reading as a dead daemon. In external
	// server mode the peers start later still, from StartPeers (bgp/plugin/
	// register.go, OnRoutingActivate).
	r.publishDeliveryGraphLocked()

	// Copy peer map before releasing lock — map alias would race with
	// concurrent AddDynamicPeer (concurrent map read+write panics in Go).
	peersToStart := make(map[peerKey]*Peer, r.totalPeerCountLocked())
	r.forEachPeerLocked(func(k peerKey, p *Peer) {
		peersToStart[k] = p
	})

	// Release the lock before waiting for the API: plugins take r.mu.RLock through
	// the reactor adapter during their startup protocol, so holding the write lock
	// here deadlocks.
	r.mu.Unlock()

	// When using an external plugin server (BGP running as a config-driven plugin),
	// skip plugin startup waits. The plugin server coordinates startup independently.
	// Waiting here would deadlock: BGP is itself a plugin that hasn't completed its
	// stage, so waiting for all plugins to complete waits for self.
	if !r.externalServer {
		// Wait for plugin startup to complete (Phase 1 + Phase 2) before validating.
		// This ensures auto-loaded plugins have registered their families.
		pluginWaitStart := r.clock.Now()
		r.WaitForPluginStartupComplete()
		pluginElapsed := r.clock.Now().Sub(pluginWaitStart)
		reactorLogger().Debug("timing: WaitForPluginStartupComplete done", "elapsed", pluginElapsed)
		if r.rmetrics != nil {
			r.rmetrics.pluginStartupSeconds.Observe(pluginElapsed.Seconds())
		}

		// Also wait for individual plugins to signal ready (backwards compat).
		apiWaitStart := r.clock.Now()
		r.WaitForAPIReady()
		apiElapsed := r.clock.Now().Sub(apiWaitStart)
		reactorLogger().Debug("timing: WaitForAPIReady done", "elapsed", apiElapsed)
		if r.rmetrics != nil {
			r.rmetrics.apiReadySeconds.Observe(apiElapsed.Seconds())
		}
	}

	if !r.externalServer {
		// Validate peer families against available plugin decoders.
		if err := r.validatePeerFamiliesByKey(peersToStart); err != nil {
			r.mu.Lock()
			r.abortStartup()
			return err
		}

		// Staged announcement gate: block peer startup for
		// ze.bgp.announce.delay (default 0s) after the reactor is otherwise
		// Ready. Useful for staggering route emission across restarts.
		if delay := env.GetDuration("ze.bgp.announce.delay", 0); delay > 0 {
			reactorLogger().Info("announce-delay: holding peer start", "delay", delay)
			select {
			case <-r.clock.After(delay):
			case <-r.ctx.Done():
				r.mu.Lock()
				r.abortStartup()
				return r.ctx.Err()
			}
		}

		// The preconditions of the first peer start hold here too. This is the
		// SELF-HOSTING start (le chaos run, the integration harness), which
		// never reaches StartPeers, so arming the startup convergence hold only
		// there left `bgp update-delay` accepted by the config and silently
		// doing nothing on this path. arm is idempotent and refuses a second
		// call, so the two sites cannot both arm one reactor (update_delay.go).
		r.preparePeerStartupByKey(peersToStart)

		// Start all peers (passive peers wait for incoming connections). The
		// start set is taken again as the barrier lifts: a dynamic member
		// accepted during the plugin waits is in r.peers but not in the copy
		// above (Reactor.peersStarted). running is set in the same critical
		// section: AddPeer starts a peer only when both are true, so with
		// running still false a peer added after the copy and before the
		// running write below would be in neither (Reactor.running).
		r.mu.Lock()
		r.running = true
		barrierPeers := r.openPeerStartBarrierByKeyLocked()
		r.mu.Unlock()
		for _, peer := range barrierPeers {
			r.startPeerOrHoldOpenTooLarge(peer)
		}
	}
	// When externalServer: peers deferred to StartPeers() call after all
	// plugin tiers complete. Otherwise validate-open callbacks arrive
	// before tier 1+ plugins finish their 5-stage handshake. Until then
	// peersStarted stays false, so neither AddPeer nor a dynamic-group accept
	// starts a peer either.

	// Re-acquire lock only to set running state. The standalone path above
	// already set it with the barrier; this write is for borrow mode.
	r.mu.Lock()
	r.running = true
	r.wg.Go(func() { r.runAIGPAdvertisements(r.ctx) })
	r.wg.Go(func() { r.runExportReconcileWorker(r.ctx) })

	// Monitor context for shutdown
	r.wg.Add(1)
	go r.monitor()

	return nil
}

// startMultiListeners starts one listener per unique (local address, port) pair
// the configuration accepts connections on (listenerSpecs), then records that
// the listeners have started (Reactor.listenersStarted). A failure records
// nothing: the start aborts, and abortStartup closes what was opened. A listener
// that waits for its address is no failure (startListenerForAddressPort).
// Caller MUST hold r.mu.
func (r *Reactor) startMultiListeners() error {
	for _, spec := range r.allListenerSpecsLocked() {
		if err := r.startListenerForAddressPortInInstance(spec.instance, spec.addr, spec.port); err != nil {
			return err
		}
	}
	r.listenersStarted = true
	return nil
}

// listenerSpec is one (local address, port) pair the configuration accepts
// connections on.
type listenerSpec struct {
	addr netip.Addr
	port int
}

// listenerSpecs returns one listenerSpec per unique (local address, port) pair
// the default instance's configuration accepts connections on.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) listenerSpecs() []listenerSpec {
	return r.listenerSpecsInInstance("")
}

// startAPIServer creates or wires the plugin server, event dispatcher,
// and wires filters and observers. Caller MUST hold r.mu.
//
// When r.api is already set (via SetPluginServer), skips server creation,
// the startup barrier (SetAPIProcessCount) and startup -- the hub owns the
// server lifecycle. Only wires BGP-specific handlers (EventDispatcher,
// filters, observers).
func (r *Reactor) startAPIServer() error {
	// Ownership mode is fixed at construction (externalServer = !Config.Standalone).
	// Borrow mode (production) requires the hub to have injected its server before
	// start; a missing server is a wiring error, never a silent self-host.
	if r.externalServer && r.api == nil {
		return errBorrowModeNoServer
	}

	if !r.externalServer {
		// Create and own the plugin server (legacy path).
		// ConfiguredPaths is deliberately empty: the reactor already owns BGP,
		// so the plugin server must not auto-load it again via ConfigRoots.
		apiConfig := &pluginserver.ServerConfig{
			ConfigPath:         r.config.ConfigPath,
			ConfiguredFamilies: r.config.ConfiguredFamilies,
			// The families auto-load with their optional providers judged
			// against this reactor's own config tree.
			ConfigNeedHolds: config.ConfigNeedHolds(r.config.ConfigTree),
			Hub:             r.config.Hub,
			MetricsRegistry: r.metricsRegistry,
		}
		// Clone plugins so WorkDir mutation below does not modify r.config.Plugins.
		apiConfig.Plugins = slices.Clone(r.config.Plugins)
		for i := range apiConfig.Plugins {
			if apiConfig.Plugins[i].WorkDir == "" {
				apiConfig.Plugins[i].WorkDir = r.config.ConfigDir
			}
		}
		maker := r.pluginServerMaker
		if maker == nil {
			maker = pluginserver.NewServer
		}
		var serverErr error
		r.api, serverErr = maker(apiConfig, &reactorAPIAdapter{r: r})
		if serverErr != nil {
			return fmt.Errorf("create plugin server: %w", serverErr)
		}
		if r.processSpawner != nil {
			r.api.SetProcessSpawner(r.processSpawner)
		}
	}

	// Wire BGP-specific handlers regardless of server origin.
	r.eventDispatcher = bgpserver.NewEventDispatcher(r.api)
	r.bindEvents = r.eventDispatcher
	r.removalEvents = r.eventDispatcher
	r.readiness = r.eventDispatcher
	if r.eventBus != nil {
		r.eventDispatcher.SetEventBus(r.eventBus)
	}
	r.messageReceiver = r.eventDispatcher
	r.attrModHandlers = attrModHandlersWithDefaults()
	// Unified, stage-ordered filter pipelines: the engine's own steps sorted
	// with the reactor-bound per-peer policy chain (FilterStagePeerChain).
	// Built once here (r.api is set by now); the per-UPDATE passes only iterate them.
	r.orderedIngressSteps = buildOrderedIngressSteps()
	r.orderedEgressSteps = buildOrderedEgressSteps()
	r.addPeerObserver(&apiStateObserver{dispatcher: r.eventDispatcher, reactor: r})

	// Arm the startup barrier only where StartWithContext waits on it, and
	// before the server whose goroutines signal it exists. A borrowed server is
	// already running and signaling, and borrow mode never waits, so arming it
	// there would rewrite the barrier under the server's goroutine for no reader.
	if !r.externalServer {
		r.SetAPIProcessCount(len(r.config.Plugins))
		if err := r.api.StartWithContext(r.ctx); err != nil {
			return err
		}
	}
	return nil
}

// startSignalHandler creates and starts the signal handler for SIGHUP/SIGTERM/SIGUSR1.
// Caller MUST hold r.mu.
func (r *Reactor) startSignalHandler() {
	r.signals = newSignalHandler()
	r.signals.OnShutdown(func() {
		r.Stop()
	})
	r.signals.OnReload(func() {
		if r.api != nil && r.api.HasConfigLoader() {
			err := r.api.ReloadFromDisk(r.ctx)
			r.configIssues.recordReconcileResult(err, false)
			if err != nil {
				reactorLogger().Error("config reload failed", "code", codeDoctorBGPConfigNotInEffect, "fix", configEffectFix, "error", err)
			} else {
				reactorLogger().Info("config reloaded via coordinator")
			}
		} else {
			adapter := &reactorAPIAdapter{r: r}
			if err := adapter.Reload(); err != nil {
				reactorLogger().Error("config reload failed", "code", codeDoctorBGPConfigNotInEffect, "fix", configEffectFix, "error", err)
			} else {
				reactorLogger().Info("config reloaded")
			}
		}
	})
	r.signals.OnStatus(func() {
		stats := r.Stats()
		reactorLogger().Info("status dump",
			"uptime", stats.Uptime,
			"peers", stats.PeerCount,
			"router-id", stats.RouterID,
			"local-as", stats.LocalAS,
			"start-time", stats.StartTime,
		)
	})
	r.signals.StartWithContext(r.ctx)
}

// subscribeReplayFenceExit watches bus:participant-exit on the plugin server so
// a replay-fence owner that exits before calling `plugin session ready` lowers
// its hold instead of wedging live forwards for the session.
func (r *Reactor) subscribeReplayFenceExit() {
	if r.api == nil {
		return
	}
	unsub := events.BusParticipantExit.Subscribe(r.api, func(ev events.ParticipantExitEvent) {
		r.releaseReplayFenceOwner(ev.Endpoint)
	})
	r.eventBusUnsubs = append(r.eventBusUnsubs, unsub)
}

// releaseReplayFenceOwner releases any replay-fence hold owned by owner across
// every published peer without taking r.mu.
func (r *Reactor) releaseReplayFenceOwner(owner string) {
	if owner == "" {
		return
	}
	if r.peerList.Load() == nil {
		return
	}
	for _, peer := range r.publishedPeers() {
		peer.releaseReplayFenceOwner(owner, "owner-exited")
	}
}

// releaseEventSubscriptions unsubscribes every EventBus handler registered by
// subscribeDaemonSignals and subscribeValidationGate and clears the slice. The bus unregister func only
// deletes the handler from the subscriber map under the bus's own lock and
// never waits for an in-flight handler (dispatch copies handlers and releases
// the bus lock before invoking them), so this is safe to call whether or not
// r.mu is held and idempotent across repeated calls. cleanup() calls it before
// acquiring r.mu; abortStartup() calls it while holding r.mu.
func (r *Reactor) releaseEventSubscriptions() {
	for _, unsub := range r.eventBusUnsubs {
		unsub()
	}
	r.eventBusUnsubs = nil
}

// abortStartup tears down provisional resources on startup failure.
// Caller MUST hold r.mu.
func (r *Reactor) abortStartup() {
	doctorReactors.withdraw(r)
	// Drop EventBus subscriptions first so no event handler is dispatched
	// against the half-torn-down reactor. subscribeDaemonSignals runs before
	// any abort-guarded failure, so a failed startup that does not release
	// these would leak the (daemon, signal) handler on the bus.
	r.releaseEventSubscriptions()
	if r.api != nil && !r.externalServer {
		r.api.Stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = r.api.Wait(waitCtx)
		cancel()
		r.api = nil
	}
	if r.signals != nil {
		r.signals.Stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = r.signals.Wait(waitCtx)
		cancel()
		r.signals = nil
	}
	r.stopAllListeners()
	if r.listener != nil {
		listener := r.listener
		listener.Stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = listener.Wait(waitCtx)
		cancel()
		r.listener = nil
	}
	// The listeners opened before the failure, so a peer may hold a connection
	// one of them accepted (acceptOrReject). No peer started, and this start
	// will not start one, so each such connection is closed here: nothing
	// else would ever close it. A plain close, as on the stop (Peer.Stop).
	// Such a connection from a dynamic group's range built a member, and its
	// idle timer was armed on the clock (createDynamicPeer). No cleanup runs
	// after a failed start, so no signalStop ends that timer: it is ended
	// here, or it fires one connect-retry later on this torn-down reactor and
	// removes the member.
	r.forEachPeerLocked(func(_ peerKey, peer *Peer) {
		discardInbound(peer.takeUnstartedInbound())
		peer.stopIdleTimerLocked()
	})
	if r.rmetrics != nil {
		r.forEachPeerLocked(func(k peerKey, peer *Peer) {
			r.rmetrics.deletePeerGauges(k.addr, peer)
		})
	}
	r.recentUpdates.Stop()
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	r.running = false
}

// shutdownNotifyBudget bounds the graceful NOTIFICATION step in Stop.
//
// The hub gives the whole engine 3s to stop (cmd/ze/hub/main.go) and
// cleanup's Phase 2 spends up to 2s of it waiting for peers, so this step owns
// the 1s in between. A healthy peer costs microseconds; the budget exists for
// the peer whose socket is black-holed, where the write blocks until the
// control-message deadline (10s minimum, session_write.go) and would otherwise
// turn a fast exit into a hang.
const shutdownNotifyBudget = time.Second

// Stop signals the reactor to stop, and tells every live peer why first.
//
// RFC 4271 Section 8.2.2, ManualStop (Event 2): OpenSent, OpenConfirm and
// Established each list "sends the NOTIFICATION message with a Cease" before
// the connection is dropped, and RFC 4486 subcode 2 is the Administrative
// Shutdown reason. RFC 4271 Section 6.7 is the keyword that governs the act,
// and it is a MAY; the operator reason it carries is why Ze takes it.
//
// IT HAS TO HAPPEN BEFORE THE CANCEL, and nothing downstream of the cancel can
// do it. r.ctx is the parent of every peer context, so canceling it wakes each
// session's cancel goroutine, which calls closeConn and nils s.conn
// (session.go, session_connection.go). By the time monitor() observes
// <-r.ctx.Done() and runs cleanup(), the sockets are already closing, and by
// the time a peer reaches Peer.cleanup, runOnce's own defer has nil'd
// p.session. Both guards downstream are false by construction, not by race.
//
// A stop this speaker means to come back from takes StopForRestart instead. A
// stop that meets another one under way, of either kind, notifies nobody.
func (r *Reactor) Stop() {
	r.stop(true)
}

// StopForRestart is Stop for a daemon restart or reboot: it drops the sessions
// in SILENCE, with no Cease NOTIFICATION on any of them.
//
// The silence is the whole point, and RFC 4724 Section 5, "Changes to BGP
// Finite State Machine", is why. That section REPLACES the FSM text of RFC 4271
// Section 8.2.2, and in the replacement a received NOTIFICATION (Event 24 or
// Event 25) still has the peer "delete all routes associated with this
// connection" (standards/rfc/full/rfc4724.txt, lines 569-585). Nothing qualifies that
// clause: a NOTIFICATION deletes the routes whatever was negotiated.
//
// The retain branch is the conditional one. It needs a TcpConnectionFails
// (Event 18) AND "the Graceful Restart Capability with one or more AFIs/SAFIs
// has been received for the session" (lines 587-604). Ze advertises the
// capability with an EMPTY tuple list today, so a peer does not take that
// branch for a Ze session and does not retain: FRR reports `Remote GR Mode:
// NotApplicable` and withdraws in 0.1s (the spec's Known Limitations). So the
// claim here is not that a bare FIN preserves the peer's forwarding state.
// It is that a bare FIN is the ONLY end a peer can ever retain across, and a
// Cease forecloses it for every peer and every configuration. Fixing the tuple
// list makes silence start working; it can never make a Cease work.
//
// The caller writes the RFC 4724 restarting-speaker marker on this path
// (cmd/ze/hub/infra_setup.go, infra.PrepareGRMarker) so the next start sets R=1. A
// Cease sent one line later would tell every peer to drop exactly the routes
// that marker asks them to keep. RFC 8538 is the extension that lets a
// NOTIFICATION coexist with graceful restart, and Ze does not implement it
// (docs/features/rfc-status.md), so there is no third option here.
//
// The routes BGP selected stay in the forwarding plane while Ze is down, so BGP
// is closed out of the Loc-RIB before the first session closes.
func (r *Reactor) StopForRestart() {
	r.keepRoutesForRestart()
	r.stop(false)
}

// stop cancels the reactor context, after telling the peers when notify is set.
//
// Seal first, notify second, cancel third, and the order is what makes the stop
// final. The cancel has to come last, because it closes the sockets the
// NOTIFICATION goes out on. That leaves r.ctx and every peer context LIVE for
// the whole notify budget, so this seal is the only thing standing between the
// stop and a session that comes up inside it -- one the notify's own snapshot
// predates, which the cancel then closes with nothing on the wire to say why
// (RFC 4271 Section 8.2.2, ManualStop).
//
// The property that has to hold is NOT "no new socket opens". It is "no conn
// becomes a session after the seal", and the two differ on exactly the case that
// broke this twice: a conn that ALREADY EXISTED when the seal was taken. Gating
// each rail that can carry such a conn is what left another rail open each time,
// because the rails are found by inspection and the list is never finished.
//
// So the seal is read at the two places a conn BECOMES a session, and that set
// is closed by construction rather than by inspection. There are two writes,
// one each, and grep finds them:
//
//   - p.session, published in Peer.runOnce (peer_run.go). The Peer.stopping read
//     shares the p.mu hold that publishes it, and sealSession reads p.session
//     under that same lock after the mark: either the publish got in first and
//     the session is sealed, or no session is ever published.
//   - s.conn, published in Session.connectionEstablished (session_connection.go).
//     The s.tearingDown read shares the s.mu hold that publishes it, and the
//     seal is one-way -- Session.seal is its only writer and only ever writes
//     true.
//
// Every route a stopping daemon still has to the wire ends at one of those two:
// an outbound dial (Session.Connect), an inbound conn for a CONFIGURED peer
// (acceptOrReject -> Peer.acceptConnection -> Session.Accept), a conn a Listener
// had already accepted, and a collision accept (Session.acceptWithOpen). None of
// them needs its own gate.
//
// The listener shutdown and the r.stopping reads below are not part of that
// argument and do not carry it. They stop new SOCKETS and new PEERS -- an
// address the kernel reports added reaching startListenerForAddressPort on
// addressWatchWorker, which applies changes until the cancel
// (reactor_address_watch.go), and tryCreateDynamicPeer under this same lock. Doing less
// work on the way out is worth having; it is not what makes the stop final.
//
// Peer.stopping's read at the top of Peer.run is likewise the cheap early exit
// on the outbound rail; shutdownNotify's teardown raises ErrTeardown, the one
// error that loop answers by resetting the delay and continuing with no wait.
//
// Stopping a listener cannot disturb a session: Listener.Stop and
// Listener.cleanup close l.listener, the LISTENING socket, and the Listener
// keeps no reference to a connection it has handed to the handler (listener.go).
// That is why the listeners can be shut here while the cancel must wait.
//
// The marks happen under r.mu, in one hold, and that is load-bearing rather than
// tidy: tryCreateDynamicPeer, AddPeer and startListenerForAddressPort all take
// the same lock, so each either runs before the seal or is refused by it. Only
// Reactor.StartWithContext lifts them, for the reactor and for every peer at
// once (Peer.StartWithContext must not, and no longer does).
//
// The sessions are sealed after that hold is released, and NOT because r.mu must
// never nest p.mu. It does nest it, and that IS this package's lock order:
// reactor_api.go reads peer.settingsSnapshot and peer.currentSession (p.mu.RLock
// both) under r.mu.RLock at two sites and calls peer.Stop (p.mu.Lock) under
// r.mu.Lock at two more, and peerGRCapable takes p.mu under r.mu.RLock in this
// file. The order is r.mu before p.mu everywhere, and nothing takes r.mu under
// p.mu: a Peer method that needs the reactor copies p.reactor out and releases
// p.mu first (peer.go, peer_run.go). Reading it the other way round -- believing
// p.mu then r.mu is free -- is what would deadlock against those five sites.
// Sealing outside the hold therefore adds no nesting in either direction, and
// the ordering the seal depends on is against the MARK, which precedes both.
//
// Sealing runs on BOTH stops, notify or not. A restart sends no NOTIFICATION, so
// nothing on that path would otherwise seal a session, and "no conn becomes a
// session after the seal" would hold for one stop and not the other.
func (r *Reactor) stop(notify bool) {
	r.mu.Lock()

	// A reactor that is not running has no session to say goodbye on.
	cancel := r.cancel
	if cancel == nil {
		r.mu.Unlock()
		r.completeOriginClose()
		return
	}
	// One that is already stopping has had its goodbye decided. cleanup waits
	// with r.mu free, so a second stop can arrive while sessions still close, and
	// telling them now would send the Cease that StopForRestart withheld. The
	// first stop cancels, and Wait still waits for its cleanup.
	if r.stopping {
		r.mu.Unlock()
		r.completeOriginClose()
		return
	}

	peers := make([]*Peer, 0, r.totalPeerCountLocked())
	r.forEachPeerLocked(func(_ peerKey, peer *Peer) {
		peers = append(peers, peer)
		peer.stopping.Store(true)
	})

	r.stopping = true
	if r.listener != nil {
		r.listener.Stop()
	}
	r.forEachListenerLocked(func(_ listenerKey, listener *Listener) {
		listener.Stop()
	})

	r.mu.Unlock()

	for _, peer := range peers {
		peer.sealSession()
	}

	if notify {
		r.notifyPeersShutdown(peers)
	}

	cancel()
	// Keep the existing Cease and cancellation ordering, then join revoked
	// source guards before this stop can be reported as completed.
	completeSourceLeaseRemoval(peers...)
	r.completeOriginClose()
}

// notifyPeersShutdown sends Cease / Administrative Shutdown to every peer that
// still has a live session, and returns once they are all done or the budget
// runs out.
//
// One goroutine per peer, because the sends are independent and a serial loop
// would charge the budget once per peer. A send that outlives the budget is
// abandoned rather than awaited: the peer that cannot be told is exactly the
// peer that must not delay the exit (R-1), and the write carries its own
// deadline so the goroutine cannot outlive the process it is stopping.
func (r *Reactor) notifyPeersShutdown(peers []*Peer) {
	if len(peers) == 0 {
		return
	}

	var wg sync.WaitGroup
	for _, peer := range peers {
		wg.Go(peer.shutdownNotify)
	}

	waitCtx, waitCancel := context.WithTimeout(context.Background(), shutdownNotifyBudget)
	defer waitCancel()
	if err := syncutil.WaitGroupWait(waitCtx, &wg); err != nil {
		reactorLogger().Warn("shutdown notification did not finish within its budget",
			"code", codeDoctorBGPSessionDropped,
			"budget", shutdownNotifyBudget, "error", err)
	}
}

// listenSettingsLocked returns the settings that a listening socket on
// listenPort is opened for: those of each peer on that port, and those of each
// configured peer that left it and is being replaced (peer_replacement.go).
//
// The neighbor of a peer being replaced stays configured, and it can connect
// before the new Peer is added. A commit that replaces several peers opens the
// socket again for each of them that has a password, and a socket opened
// without the others would accept their neighbors unsigned. Once a peer at the
// address listens on this port, its settings count and the old ones do not. A
// dynamic member that leaves counts for nothing (leftPasswordLocked).
//
// The old settings can stay on a socket after the replacement ends, so
// endPeerReplacement MUST settle the sockets (settleListenersLocked). The
// caller MUST hold r.mu.
//
//nolint:unused // default-instance wrapper cited by docs/architecture/behavior/peer-lifecycle.md source anchor
func (r *Reactor) listenSettingsLocked(listenPort int) []*PeerSettings {
	return r.listenSettingsInInstanceLocked("", listenPort)
}

func (r *Reactor) listenSettingsInInstanceLocked(instance string, listenPort int) []*PeerSettings {
	inst := canonicalInstance(instance)
	pm := r.peerMapLocked(inst)
	repl := r.replacementsLocked(inst)
	onPort := make([]*PeerSettings, 0, len(pm)+len(repl))
	for _, peer := range pm {
		settings := peer.Settings()
		if r.peerListenPort(settings) == listenPort {
			onPort = append(onPort, settings)
		}
	}
	if len(repl) == 0 {
		return onPort
	}
	current := onPort
	held := make(map[netip.Addr]bool, len(current))
	for _, settings := range current {
		held[settings.Address] = true
	}
	for _, replacement := range repl {
		if replacement.leaving == nil {
			continue
		}
		settings := replacement.leaving.Settings()
		if settings.IsDynamic {
			continue
		}
		if r.peerListenPort(settings) != listenPort {
			continue
		}
		if held[settings.Address] {
			continue
		}
		// Two spellings of one interface zone name the same neighbor.
		if settings.Address.Zone() != "" {
			if slices.ContainsFunc(current, func(other *PeerSettings) bool {
				return sameTransportAddress(other.Address, settings.Address)
			}) {
				continue
			}
		}
		onPort = append(onPort, settings)
	}
	return onPort
}

// md5PeersForListener collects the TCP-MD5 entries for a listener on the given
// port in the default instance. Must be called with r.mu held.
func (r *Reactor) md5PeersForListener(listenPort int) []network.MD5Peer {
	return r.md5PeersForListenerInInstance("", listenPort)
}

func (r *Reactor) md5PeersForListenerInInstance(instance string, listenPort int) []network.MD5Peer {
	var md5Peers []network.MD5Peer
	for _, s := range r.listenSettingsInInstanceLocked(instance, listenPort) {
		if s.MD5Key == "" {
			continue
		}
		md5Peers = append(md5Peers, network.MD5Peer{
			Addr: s.Address.AsSlice(),
			Key:  s.MD5Key,
		})
	}
	return md5Peers
}

// listenTTLForListener returns the outgoing TTL to apply to a listener on the
// given port in the default instance. Must be called with r.mu held.
//
// RFC 5082 Section 3: "The TTL field in all IP packets used for transmission of messages associated with GTSM-enabled protocol sessions MUST be set to 255."
func (r *Reactor) listenTTLForListener(listenPort int) uint8 {
	return r.listenTTLForListenerInInstance("", listenPort)
}

func (r *Reactor) listenTTLForListenerInInstance(instance string, listenPort int) uint8 {
	for _, s := range r.listenSettingsInInstanceLocked(instance, listenPort) {
		if s.OutTTL == 255 {
			return s.OutTTL
		}
	}
	return 0
}

// newListenerFactory builds the listener factory for a port in the default
// instance, applying MD5 peers and the GTSM listen-socket TTL.
// Must be called with r.mu held.
func (r *Reactor) newListenerFactory(port int) network.ListenerFactory {
	return r.newListenerFactoryInInstance("", "", port)
}

func (r *Reactor) newListenerFactoryInInstance(instance, lkey string, port int) network.ListenerFactory {
	inst := canonicalInstance(instance)
	md5Peers := r.md5PeersForListenerInInstance(inst, port)
	listenTTL := r.listenTTLForListenerInInstance(inst, port)
	if inst == "" {
		if len(md5Peers) > 0 || listenTTL != 0 {
			return network.RealListenerFactory{MD5Peers: md5Peers, ListenTTL: listenTTL}
		}
		return r.listenerFactory
	}

	vrfDevice := r.instanceVRFDeviceLocked(inst)
	_, isReal := r.listenerFactory.(network.RealListenerFactory)
	if r.vrfFollower == nil && !isReal {
		// Injected mock ListenerFactory with no vrffollow.Follower: use mock directly.
		return r.listenerFactory
	}

	follower := r.ensureVRFFollowerLocked()
	opts := new(atomic.Pointer[vrfSocketOpts])
	opts.Store(&vrfSocketOpts{
		md5Peers:  md5Peers,
		listenTTL: listenTTL,
		device:    vrfDevice,
	})
	var openBase func(ctx context.Context, factory network.RealListenerFactory, nw, address string) (net.Listener, error)
	if !isReal {
		injected := r.listenerFactory
		openBase = func(openCtx context.Context, _ network.RealListenerFactory, nw, address string) (net.Listener, error) {
			return injected.Listen(openCtx, nw, address)
		}
	}
	return &vrfListenerFactory{
		r:        r,
		follower: follower,
		instance: inst,
		lkey:     lkey,
		opts:     opts,
		openBase: openBase,
	}
}

func (r *Reactor) startListenerForAddressPort(addr netip.Addr, port int) error {
	return r.startListenerForAddressPortInInstance("", addr, port)
}

func (r *Reactor) startListenerForAddressPortInInstance(instance string, addr netip.Addr, port int) error {
	inst := canonicalInstance(instance)
	if r.stopping {
		return fmt.Errorf("listen on %s: %w", net.JoinHostPort(addr.String(), strconv.Itoa(port)), errReactorStopping)
	}

	lkey := net.JoinHostPort(addr.String(), strconv.Itoa(port))

	if _, _, exists := r.listenerForAddressPortInInstance(inst, addr, port); exists {
		return nil // Already listening
	}

	listener := NewListener(lkey)
	listener.SetClock(r.clock)
	// Build listener factory with MD5 peers, GTSM listen-socket TTL, and (for
	// named VRFs) vrffollow device binding.
	listener.SetListenerFactory(r.newListenerFactoryInInstance(inst, lkey, port))

	localAddr := addr
	listenPort := port
	listener.SetHandlerSource(func() connectionHandler {
		arrival := r.inboundArrivals.Add(1)
		return func(conn net.Conn) {
			r.serveListenerConnectionInInstance(inst, conn, arrival, localAddr, listenPort)
		}
	})

	err := listener.StartWithContext(r.ctx)
	wait := listenerWaitNone
	if errors.Is(err, syscall.EADDRNOTAVAIL) {
		wait = listenerWaitForInInstance(inst, addr)
		if wait == listenerWaitNone {
			// The address can have become usable between the refusal and the
			// questions, which then both answer no.
			err = listener.StartWithContext(r.ctx)
		}
	}
	if err != nil {
		// Every route that opens a listener (the start, AddPeer on a reload or
		// an API call, a dynamic group a reload added, an address the kernel
		// added) reports this one refusal, so the operator reads the same
		// address, port, owner, cause and fix whichever route met it.
		if wait != listenerWaitNone {
			r.awaitAddressInInstanceLocked(inst, addr, port, r.listenWaitRefusalInInstance(inst, addr, port, err), wait)
			return nil
		}
		refusal := r.listenRefusalInInstance(inst, addr, port, err)
		if !r.waitGoesOnInInstanceLocked(inst, addr, port, err) {
			r.recordBindFailureInInstanceLocked(inst, addr, port, listenerDoctorFailure(refusal))
		}
		return refusal
	}

	lmap := r.listenerMapLocked(inst)
	lmap[lkey] = listener
	bf := r.bindFailuresLocked(inst)
	for spec := range bf {
		if spec.port == port && sameTransportAddress(spec.addr, addr) {
			delete(bf, spec)
		}
	}
	return nil
}

func (r *Reactor) reopenListenerInInstanceLocked(instance, key string, listener *Listener, addr netip.Addr, port int) (uint64, error) {
	inst := canonicalInstance(instance)
	listener.Stop()
	waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = listener.Wait(waitCtx)
	cancel()
	delete(r.listenerMapLocked(inst), key)
	lastAccepted := r.inboundArrivals.Load()
	return lastAccepted, r.startListenerForAddressPortInInstance(inst, addr, port)
}

// stopAllListeners stops all multi-listeners across all instances and waits
// for them to finish, and records that the listeners are no longer started.
// Must be called with r.mu held.
func (r *Reactor) stopAllListeners() {
	r.listenersStarted = false
	for _, inst := range r.activeInstancesLocked() {
		clear(r.bindFailuresLocked(inst))
		lmap := r.listenerMapLocked(inst)
		for key, listener := range lmap {
			listener.Stop()
			waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = listener.Wait(waitCtx)
			cancel()
			delete(lmap, key)
		}
	}
}

// nativeFamilies are the families decoded natively by the engine without
// plugins. Only INET-format families (the same prefix encoding as ipv4/unicast)
// are native, and every other family is handled by its plugin through the
// registry. Which four they are is a decision of this engine, so the list is
// written here; what each one is CALLED is not, so each name is read back from
// the family registry that composed it.
//
// RFC 4271 gives the first (BGP-4, IPv4 unicast). RFC 4760 gives the other
// three, which share its prefix format.
var nativeFamilies = map[string]bool{
	family.IPv4Unicast.String():   true,
	family.IPv6Unicast.String():   true,
	family.IPv4Multicast.String(): true,
	family.IPv6Multicast.String(): true,
}

// validatePeerFamiliesByKey checks that all explicitly configured peer families have decoders.
// If a peer has a family block, every family must have a plugin OR be a native family.
// If no family block, validation passes (sendOpen will use all plugin decode families).
//
// Returns error if any configured family lacks a decoder, preventing startup.
func (r *Reactor) validatePeerFamiliesByKey(peers map[peerKey]*Peer) *undecodedFamilyRefusal {
	decoders := r.peerFamilyDecoders()
	for _, peer := range peers {
		if refused := decoders.refusal(peer); refused != nil {
			return refused
		}
	}
	return nil
}

type peerFamilyDecoders struct {
	available map[string]bool
	plugins   []string
}

func (r *Reactor) peerFamilyDecoders() peerFamilyDecoders {
	// Get available decode families from plugins (runtime registry)
	var decodeFamilies []string
	if r.api != nil {
		decodeFamilies = r.api.GetDecodeFamilies()
	}

	// Build lookup set for O(1) checks - include native families
	available := make(map[string]bool)
	for f := range nativeFamilies {
		available[f] = true
	}
	for _, f := range decodeFamilies {
		available[f] = true
	}
	// Also include families from the static registry (init-time registrations).
	// Runtime plugins may not have completed registration yet, but in-process
	// decoders registered via init() are always available.
	for fam := range registry.FamilyMap() {
		available[fam] = true
	}

	return peerFamilyDecoders{available: available, plugins: decodeFamilies}
}

func (d peerFamilyDecoders) refusal(peer *Peer) *undecodedFamilyRefusal {
	if fam := d.missingFamily(peer.configuredCapabilities()); fam != "" {
		settings := peer.Settings()
		return &undecodedFamilyRefusal{
			address: settings.Address, owner: peerListenOwner(settings),
			family: fam, available: d.plugins,
		}
	}
	return nil
}

func (d peerFamilyDecoders) missingFamily(caps []capability.Capability) string {
	for _, cap := range caps {
		mp, ok := cap.(*capability.Multiprotocol)
		if !ok {
			continue
		}
		fam := family.Family{AFI: mp.AFI, SAFI: mp.SAFI}.String()
		if !d.available[fam] {
			return fam
		}
	}
	return ""
}

// Wait waits for the reactor to stop.
func (r *Reactor) Wait(ctx context.Context) error {
	return syncutil.WaitGroupWait(ctx, &r.wg)
}

// monitor watches for shutdown and cleans up.
func (r *Reactor) monitor() {
	defer r.wg.Done()
	defer func() {
		if rec := recover(); rec != nil {
			buf := make([]byte, 4096)
			n := runtime.Stack(buf, false)
			reportEngineDefect("reactor monitor",
				"The BGP reactor monitor recovered from an internal panic.")
			reactorLogger().Error("monitor panic recovered",
				"code", diagnostic.CodeDoctorInternalDefect,
				"panic", rec,
				"stack", string(buf[:n]),
			)
		}
	}()

	<-r.ctx.Done()

	r.cleanup()
}

// cleanup stops all components.
// Signals all components to stop first, then waits for everything concurrently
// under a single shared deadline. This prevents sequential timeouts from
// compounding (e.g., api(1s) + listener(2s) + peers(N×2s) = unbounded).
func (r *Reactor) cleanup() {
	// Unsubscribe from the EventBus BEFORE acquiring r.mu. EventBus handlers
	// run synchronously inside the publisher's goroutine and may acquire
	// r.mu.RLock() (e.g., onDaemonSignal). Unsubscribing first prevents any
	// new dispatch from racing with the cleanup write lock.
	r.releaseEventSubscriptions()
	// The run is over for `show doctor` (doctor_snapshot.go).
	doctorReactors.withdraw(r)

	// Stop the forward pool first, and BEFORE taking r.mu: it drains in-flight
	// dispatches and waits for every worker to exit, before peers are stopped,
	// avoiding log noise from ErrInvalidState. A worker reads the peer table
	// under r.mu.RLock (its onCongested and onResumed callbacks,
	// emitCongestionEvent, and the sent-message notification), and Stop empties
	// the overflow, so a congested worker always fires onResumed on its way
	// out. Waiting for it while holding r.mu would never return.
	if r.fwdPool != nil {
		r.fwdPool.Stop()
	}

	// A run ended by the caller's canceled context had no stop() to seal it, and
	// cleanup lets go of r.mu below while r.running is still true: sealed, the
	// reactor opens no listener and starts no added peer meanwhile, and no peer
	// keeps a connection its listener accepted just before (setInboundConnection
	// reads Peer.stopping alone).
	r.mu.Lock()
	r.stopping = true
	r.forEachPeerLocked(func(_ peerKey, peer *Peer) {
		peer.stopping.Store(true)
	})
	api := r.api
	r.mu.Unlock()

	// The plugin server is stopped only when this reactor OWNS it, which is the
	// guard abortStartup already applies. In borrow mode (production) the hub
	// constructs the server, hosts this reactor's own bgp engine inside it, and
	// stops it itself (cmd/ze/hub/main.go, runHub). Stopping it from here is a
	// component stopping its host, and it costs twice:
	//   - at daemon shutdown it closes a cycle. Server.Stop calls ProcessManager.Stop,
	//     which waits for the bgp engine to return; that engine is blocked in
	//     Reactor.Wait on the monitor goroutine running this cleanup. Only
	//     pluginStopGrace (3s) plus the group wait break it (500ms for an internal
	//     plugin such as this engine, pluginExitGrace (1s) more for an external
	//     one, process.stopExitGrace), and the daemon then warns that resources
	//     may have been left behind.
	//   - at reload it is worse. runBGPEngine (internal/component/bgp/plugin/register.go)
	//     also returns when bgp is REMOVED at reload, and its tail calls Reactor.Stop,
	//     so an unguarded stop here takes the hub's whole plugin server down while
	//     the daemon keeps running.
	// A standalone reactor builds its own server (startAPIServer) and this cleanup
	// is its only stop, so the guard is on ownership, never on the call site.
	//
	// Stop waits for the plugins, and a plugin that calls the reactor on its way
	// out takes r.mu, so it runs with the lock free.
	ownsServer := api != nil && !r.externalServer
	if ownsServer {
		api.Stop()
	}

	// Phase 1: Signal everything else to stop.
	waits := r.signalStop()

	// Phase 2: Wait for everything concurrently under a single deadline.
	// Components should exit quickly since their contexts are already canceled.
	//
	// r.mu MUST be free here: what ends below takes it. A session's delivery
	// worker reads messageReceiver under it, and a lifecycle callback or a
	// signal handler may read the peer table. Held, the lock would keep the
	// peer running until the deadline gave up on it.
	waitCtx, waitCancel := context.WithTimeout(context.Background(), 2*time.Second)
	var wg sync.WaitGroup

	// Same ownership guard as the stop above: a borrowed server was never
	// signaled, so waiting for it here would only spend the whole 2s deadline on
	// a server the hub is still running.
	if ownsServer {
		wg.Go(func() {
			_ = api.Wait(waitCtx)
		})
	}
	if waits.listener != nil {
		wg.Go(func() {
			_ = waits.listener.Wait(waitCtx)
		})
	}
	if waits.signals != nil {
		wg.Go(func() {
			_ = waits.signals.Wait(waitCtx)
		})
	}
	for _, peer := range waits.peers {
		wg.Go(func() {
			err := peer.Wait(waitCtx)
			if err == nil {
				return
			}
			// A session behind a held write path waits the control budget, ten
			// seconds at least (Session.closeWait), so it can outlive this wait.
			addr := peer.peerAddrLabel()
			reactorLogger().Warn("BGP stopped while the session of a peer was still ending; that peer can keep the routes it has from this router until the connection closes",
				"code", codeDoctorBGPSessionDropped, "peer", addr,
				"fix", "ze show diagnostic "+codeDoctorBGPSessionDropped, "error", err)
		})
	}

	wg.Wait()
	waitCancel()

	r.finishStop()
}

// stopWaits is what cleanup waits for once signalStop told it to stop. It is a
// copy, so the wait reads nothing that r.mu guards.
type stopWaits struct {
	listener *Listener      // nil without a ListenAddr listener.
	signals  *SignalHandler // nil in borrow mode: the hub handles the signals.
	peers    []*Peer
}

// signalStop is cleanup's first phase: it tells the listeners, the signal
// handler and every peer to stop, and answers what cleanup MUST wait for. The
// per-address listeners are waited for here, under the lock: their accept loop
// never takes it (Listener.SetHandlerSource). The caller MUST NOT hold r.mu.
func (r *Reactor) signalStop() stopWaits {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.listener != nil {
		r.listener.Stop()
	}
	r.stopAllListeners()
	if r.signals != nil {
		r.signals.Stop()
	}
	waits := stopWaits{listener: r.listener, signals: r.signals, peers: make([]*Peer, 0, r.totalPeerCountLocked())}
	r.forEachPeerLocked(func(k peerKey, peer *Peer) {
		waits.peers = append(waits.peers, peer)
		peer.stopIdleTimerLocked()
		peer.Stop()
		peer.clearReadvertiseWarning()
		r.closeCapturesForPeerInInstance(k.instance, peer.settings.Address)
	})
	return waits
}

// finishStop is cleanup's last phase: it releases the remaining resources and
// marks the reactor as no longer running. It reads r.peers again, since a peer
// can leave or be added while cleanup waits with r.mu free. The caller MUST NOT
// hold r.mu.
func (r *Reactor) finishStop() {
	r.stopVRFFollower()
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.rmetrics != nil {
		r.forEachPeerLocked(func(k peerKey, peer *Peer) {
			r.rmetrics.deletePeerGauges(k.addr, peer)
		})
	}
	r.recentUpdates.Stop()

	r.running = false
	r.cancel = nil
}
