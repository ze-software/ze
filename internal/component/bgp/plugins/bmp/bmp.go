// RFC: standards/rfc/short/rfc9069.md
// Design: docs/architecture/core-design.md -- BMP plugin lifecycle
//
// Related: header.go -- wire format encode/decode
// Related: tlv.go -- TLV encode/decode
// Related: msg.go -- message type encode/decode
// Detail: bmp_events.go -- reactor events turned into BMP sender messages
// Detail: sender_config.go -- the sender configuration the callbacks below install

package bmp

import (
	"context"
	"errors"
	"fmt"
	"hash"
	"hash/fnv"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var errPluginNotInitialized = errors.New("plugin not initialized")

// Route-monitoring policy values (the YANG leaf's enum). Named constants rather
// than repeated literals so a typo in one arm of the dispatch cannot silently
// disable a direction.
// enumeration: gated by TestRouteMonitoringPolicyNamesMatchTheYANGModel
const (
	policyPrePolicy  = "pre-policy"  // Route Monitoring for received UPDATEs only
	policyPostPolicy = "post-policy" // Route Monitoring for sent UPDATEs only
	policyAll        = "all"         // both directions
)

// maxBMPMsgSize bounds retained frames while allowing a maximum-size Extended
// BGP PDU, including the per-peer header and Route Mirroring TLV.
const maxBMPMsgSize = CommonHeaderSize + PeerHeaderSize + TLVHeaderSize + message.ExtMsgLen

// sessionReadDeadline is the read deadline for receiver sessions.
// Ensures sessions are interruptible on shutdown.
const sessionReadDeadline = 30 * time.Second

// yangTrue is the string form the YANG config tree delivers for a boolean
// leaf set to true (all config values arrive as strings).
const yangTrue = "true"

// loggerPtr is the package-level logger, disabled by default.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// receiverConfig holds parsed receiver configuration from environment { bmp { ... } }.
// YANG config tree delivers all values as strings (including booleans and numbers).
// YANG list with key is delivered as a map keyed by the key value.
//
// route-action is not read: its one value, monitor, is what the receiver
// always does (processRouteMonitoring), and the schema refuses any other.
type receiverConfig struct {
	Enabled     string                    `json:"enabled"`
	Servers     map[string]listenerConfig `json:"server"`
	MaxSessions string                    `json:"max-sessions"`
	allowRaw    []string
	denyRaw     []string
	access      *sourceaccess.Policy
}

type listenerConfig struct {
	IP   string `json:"ip"`
	Port string `json:"port"`
}

// The configuration roots BMP reads, and the protocol name it injects
// routes and withdrawals under.
const (
	configRootBGP         = "bgp"
	configRootEnvironment = "environment"
	configRootSystem      = "system"
	protocolBMP           = "bmp"

	// configPathSender is the one bgp container BMP owns. Auto-load matches it,
	// not the bare bgp root, so a bgp config without a bmp block does not start
	// BMP.
	configPathSender = configRootBGP + "/" + protocolBMP

	// configPathReceiver is the one environment container BMP owns. Auto-load
	// matches it, not the environment root, because every other environment
	// block (api-server, log) belongs to another owner.
	configPathReceiver = configRootEnvironment + "/" + protocolBMP
)

// environmentSection wraps the full environment config section.
// ExtractConfigSubtree returns {"environment": {"bmp": {...}}}, so we need
// two levels of wrapping.
type environmentSection struct {
	Environment *struct {
		BMP *receiverConfig `json:"bmp"`
	} `json:"environment"`
}

// bgpSenderSection wraps the full bgp config section.
// ExtractConfigSubtree returns {"bgp": {"bmp": {"sender": {...}}}}.
//
// The two leaves outside the BMP subtree are the router's own BGP identity, and
// RFC 9069 Section 5.1 requires the Loc-RIB emulated peer to describe itself
// with them: "Peer Autonomous System (AS): Set to the primary router BGP
// autonomous system number (ASN)", and "Peer BGP ID: Set the ID to the
// router-id of the VRF instance if VRF is used; otherwise, set to the global
// instance router-id." Both are `mandatory true` under `container bgp`
// (internal/component/bgp/yang/ze-bgp-conf.yang), and the plugin is handed that
// whole container already (configRootBGP), so they arrive with the sender
// subtree rather than needing a second config source.
//
// Every scalar the config tree delivers is a JSON string, numbers included,
// which is why the ASN is a string here beside the dotted-quad router-id.
type bgpSenderSection struct {
	BGP *struct {
		RouterID string `json:"router-id"`
		Session  *struct {
			ASN *struct {
				Local string `json:"local"`
			} `json:"asn"`
		} `json:"session"`
		BMP *struct {
			Sender *senderConfig `json:"sender"`
		} `json:"bmp"`
	} `json:"bgp"`
}

// openPair caches the actual BGP OPEN PDU bytes for a peer.
// Populated by OPEN message events, consumed by Peer Up on state change.
// RFC 7854 Section 4.10: Peer Up MUST include sent and received OPEN PDUs.
type openPair struct {
	sent     []byte // complete BGP OPEN (marker + length + type + body)
	received []byte // complete BGP OPEN (marker + length + type + body)
}

// notifyPDU caches the BGP NOTIFICATION PDU that ended a session, and the
// direction it traveled in. Populated by notification message events, consumed
// by the Peer Down on state change.
//
// RFC 7854 Section 4.9 makes the pair decide the Peer Down outright: sent is
// reason 1 ("The local system closed the session.  Following the Reason is a
// BGP PDU containing a BGP NOTIFICATION message that would have been sent to
// the peer"), received is reason 3.
type notifyPDU struct {
	pdu  []byte // complete BGP NOTIFICATION (marker + length + type + body)
	sent bool   // true when ze sent it, false when the peer did
}

// locRIBDumpTarget pairs a collector session with the exact TCP connection
// that requested a Loc-RIB dump. Every route and End-of-RIB marker of that
// dump is checked against conn under session.writeMu so a late replay for an
// ended connection can never land on a successor connection.
type locRIBDumpTarget struct {
	session *senderSession
	conn    net.Conn
}

// locRIBDumpScope tracks one in-flight Loc-RIB dump requested by this plugin
// until bgp-rib emits ReplayComplete for its token or deadline expires without
// any claimed batch arriving.
type locRIBDumpScope struct {
	targets  []locRIBDumpTarget
	deadline time.Time
}

// peerUpState is everything the Peer Up message for one established BGP peer
// needs. It is recorded when the peer comes up and dropped when it goes down,
// so a collector that connects (or reconnects) later can be told about every
// peer that is up right now -- a BMP session carries no state across TCP
// connections, and RFC 7854 Section 4.10 Route Monitoring only makes sense to a
// collector that has seen the peer's Peer Up first.
//
// Wire-message events carry receipt time. A state-only Peer Up has no such
// timestamp, so its header records zero as RFC 7854 Section 4.2 specifies.
type peerUpState struct {
	peer       PeerHeader
	localAddr  [16]byte
	localPort  uint16
	remotePort uint16
	sentOpen   []byte
	recvOpen   []byte
	routes     map[adjRouteKey]*adjRoute
	replayErr  error
}

// bmpPlugin implements the bgp-bmp plugin.
// It manages both receiver (TCP listener for inbound BMP) and
// sender (outbound TCP to collectors) functionality.
//
// Caller MUST close stopCh and call stopListeners when done.
type bmpPlugin struct {
	plugin            *sdk.Plugin
	issues            *issuequeue.Queue
	runtimeIssues     atomic.Pointer[issuequeue.Queue]
	awaitingHandshake atomic.Bool
	mu                sync.RWMutex
	state             *bmpState
	systemName        *systemNameConfig // Immutable after publication, guarded by mu.

	// eventMu orders the snapshot with live peer state and UPDATE delivery.
	// Lock order: eventMu, sender writeMu, mu. No socket write holds eventMu.
	eventMu         sync.Mutex
	adjReplayBytes  int
	adjReplayRoutes int

	// Receiver state. listeners is keyed by the CONFIGURED listen address
	// (net.JoinHostPort of the `ip` and `port` leaves), not by what the socket
	// reports back: the key has to match the configuration a reload is compared
	// against, and a wildcard bind answers `[::]:11019` for `0.0.0.0:11019`.
	// listenerErrors tracks bind and unexpected accept-loop failures per
	// configured address (AC-25); receiverRefused holds, per listen address, the
	// load of an accept loop that refused a connection at max-sessions (AC-26).
	// All three maps are protected by mu.
	listeners       map[string]net.Listener
	listenerErrors  map[string]listenerHealthError
	receiverRefused map[string]*receiverLoad
	accessCounters  sourceaccess.Counters
	sessions        sync.WaitGroup

	// maxSessions is the `max-sessions` leaf, read by acceptLoop on each
	// accept so a reload changes the cap without rebinding a socket. Atomic
	// rather than under mu because the accept path must not wait on a config
	// apply that is closing another listener.
	maxSessions atomic.Uint32

	// Sender state. All four are protected by mu: the sender set and the three
	// config leaves are written on the configure path and read on the plugin's
	// event-delivery goroutine, which snapshots them together (see
	// handleStructuredEvent).
	senders             []*senderSession
	routeMonitorPolicy  string // one of policyPrePolicy, policyPostPolicy, policyAll
	adjRIBOutPrePolicy  bool
	routeMirroring      bool
	prePolicyOutDropped atomic.Uint64

	// Loc-RIB monitoring state (RFC 9069, PeerType=3). locRIBUnsub and
	// locRIBCompleteUnsub are the EventBus unsubscribes for best-change and
	// replay-complete (nil when not subscribed). locRIBStopped records that
	// stopLocRIB ran, so a best-change or replay-complete callback already in
	// flight when unsubscribe returned skips sending after sendLocRIBPeerDown;
	// startLocRIB clears it when monitoring is enabled again. locRIBUp records
	// that Loc-RIB monitoring has been announced to at least one collector,
	// which is what gates the Loc-RIB Peer Down on shutdown; the once-per-session
	// guard for the Peer Up itself lives on the session (senderSession.locRIBUpSent),
	// because each BMP session needs its own. Protected by mu.
	locRIBUnsub         func()
	locRIBCompleteUnsub func()
	locRIBStopped       bool
	locRIBUp            bool
	// locRIBInertReason records why Loc-RIB monitoring is inert (no event bus or
	// Loc-RIB OPEN could not be built). Cleared when startLocRIB or OPEN build
	// succeeds or when Loc-RIB monitoring stops (AC-32). Protected by mu.
	locRIBInertReason string

	// identity is the router's own ASN and router-id, read from the `bgp`
	// config section (parseSenderConfig, installed by applySenderConfig). It is
	// what RFC 9069 Section 5.1 requires the Loc-RIB emulated peer's per-peer
	// header to carry, and what the fabricated OPEN of its Peer Up describes
	// itself with. Protected by mu.
	//
	// A POINTER, and nil until a `bgp` section has been parsed: RFC 9069
	// Section 1.1 names the case a router monitors a Loc-RIB with no BGP peer
	// up at all ("VRF tables with no peers"), so "ze does not know its own
	// identity yet" has to be distinguishable from an identity whose fields
	// read zero. A zero PeerAS and a zero Peer BGP ID are what a collector
	// would take for the router's real answer (ai/rules/principles.md), and
	// RFC 6286 Section 2.1 makes a zero BGP Identifier invalid outright.
	identity *localIdentity

	// openCache stores real OPEN PDUs per peer for Peer Up messages.
	// Key is peer address string. Populated by OPEN message events,
	// consumed by state events. Protected by mu.
	openCache map[string]*openPair

	// notifyCache stores the last BGP NOTIFICATION PDU each peer exchanged and
	// the direction it traveled in. Key is peer address string. Populated by
	// notification message events, consumed and removed by the peer-down state
	// event that follows (clearPeerState). It is what makes the Data field RFC
	// 7854 Section 4.9 requires on a reason 1 or reason 3 Peer Down reachable.
	// Protected by mu.
	notifyCache map[string]*notifyPDU

	// Loc-RIB dump scope table and single idle-deadline worker lifecycle.
	//
	// dumpMu guards dumpScopes, dumpIdleTimeout, dumpWakeCh, dumpStopCh, and
	// dumpDoneCh. Lock order: dumpMu is a leaf lock with respect to bp.mu and
	// sender writeMu — never hold dumpMu across EventBus Emit, sender write*,
	// or resetSession.
	//
	// Worker lifecycle: startLocRIB creates dumpStopCh, dumpDoneCh, and
	// dumpWakeCh (buffered depth 1) and starts one long-lived
	// runDumpDeadlineWorker goroutine. emitReplayRequest and handleBestChange
	// signal dumpWakeCh non-blockingly whenever deadlines change. stopLocRIB
	// closes dumpStopCh, clears dumpScopes, and waits on dumpDoneCh.
	dumpMu          sync.Mutex
	dumpScopes      map[uint64]*locRIBDumpScope
	dumpIdleTimeout time.Duration
	dumpWakeCh      chan struct{}
	dumpStopCh      chan struct{}
	dumpDoneCh      chan struct{}

	// peerUps holds the Peer Up state of every currently established BGP peer,
	// keyed by peer address. Written on peer up/down, read when a collector
	// connects so the new BMP session is told about the peers that came up
	// before it. unreportedPeers holds established BGP peers missing from
	// peerUps because Peer Up could not be built (AC-33); snapshotAborted holds
	// per-collector aborted Adj-RIB snapshot peers (AC-30). Protected by mu.
	peerUps         map[string]*peerUpState
	unreportedPeers map[string]string
	snapshotAborted map[string]map[string]string

	// dedupState holds, per peer address, the dedupKey of the previous body of
	// each Route Monitoring stream the peer feeds, so a body that repeats the
	// one before it is not sent again (duplicateUpdate). repeatsPrevious keeps
	// at most one key per stream, so a peer's set never exceeds three keys.
	// Cleared per peer on peer down and on a configuration bounce. Nil turns
	// dedup off. Protected by mu.
	dedupState map[string]map[uint64]struct{}

	// dedupCount counts, per peer, the RECEIVED UPDATE bodies that repeated
	// the body received before them: RFC 7854 Section 4.8 Stat Type 13, "Number of
	// duplicate update messages received". Keyed and cleared exactly like
	// dedupState, and read by sendStatisticsReports. Protected by mu.
	//
	// A uint32 because Section 4.8 defines that stat type as a "32-bit Counter:
	// A non-negative integer that monotonically increases until it reaches a
	// maximum value, when it wraps around and starts increasing again from 0."
	// Go wraps an unsigned integer that way already.
	dedupCount map[string]uint32

	// dedupHasher is pre-allocated FNV-64a hasher, reused via Reset().
	// Safe without locking because it is touched only from bodySum,
	// and structured events reach a plugin on ONE delivery goroutine
	// (internal/component/plugin/process/delivery.go startDeliveryLocked starts
	// a single deliveryLoop per process). Nothing else may use it.
	dedupHasher hash.Hash64

	// statisticsInterval is the `statistics-timeout` leaf as a duration. Zero
	// means the operator asked for no periodic Statistics Report, which RFC 7854
	// Section 4.8 permits: "SR messages are optional." Protected by mu.
	statisticsInterval time.Duration

	// statisticsStop stops the ticker goroutine that statisticsInterval started,
	// and is nil when no ticker runs. A reload that moves the interval closes
	// this channel and starts a ticker of its own, so exactly one ticker is
	// live per configuration. Protected by mu.
	statisticsStop chan struct{}

	// stopCh signals all background goroutines to stop.
	stopCh chan struct{}

	// warnMu guards the bounded per-key rate-limit maps for receiver route
	// inject failures, malformed messages, and sender delivery failures. Leaf
	// lock: never nested with mu, eventMu, or sender writeMu.
	warnMu               sync.Mutex
	receiverInjectWarned map[string]time.Time
	malformedWarned      map[malformedWarnKey]time.Time
	senderDeliveryWarned map[senderWarnKey]time.Time

	// VRF device follower state for named-instance sender collectors.
	vrfMu           sync.Mutex
	vrfTellMu       sync.Mutex
	vrfFollower     *vrffollow.Follower
	vrfStopFollower func()
	vrfEntries      map[string]*bmpVRFFollowEntry
	links           func() (map[string]int, error)
	clock           clock.Clock
	vrfDialFn       func(context.Context, *network.RealDialer, string) (net.Conn, error)
}

// dedupStream names the Route Monitoring stream an UPDATE body traveled in. A
// peer feeds three, and each is compared with itself alone (duplicateUpdate):
// a body ze received from a peer and then advertised back to it is not a
// repeat of itself.
type dedupStream uint64

const (
	// dedupStreamUnspecified is no stream; no dedup call passes it.
	dedupStreamUnspecified dedupStream = iota
	// dedupStreamReceived is the Adj-RIB-In stream.
	dedupStreamReceived
	// dedupStreamSent is the post-policy Adj-RIB-Out stream.
	dedupStreamSent
	// dedupStreamPrePolicyOut is the RFC 8671 Section 5.2 pre-policy
	// Adj-RIB-Out stream.
	dedupStreamPrePolicyOut
)

// dedupStreamShift puts a key's stream in its top two bits, which leaves the
// low 62 bits for the body's FNV-64a hash: a 2^-62 risk of reading a different
// body as a repeat of the one before it.
const dedupStreamShift = 62

// dedupKey is the value the previous body of one stream occupies in a peer's
// set: the stream in the top two bits and the body's hash below them.
func dedupKey(sum uint64, stream dedupStream) uint64 {
	return uint64(stream)<<dedupStreamShift | sum&(1<<dedupStreamShift-1)
}

// repeatsPrevious reports whether key is the previous body of its stream in
// seen, and makes it that body when it is not: the key the stream held before
// leaves the set. seen therefore holds at most one key per stream, and the
// loop visits at most three. Caller MUST hold bmpPlugin.mu for writing.
func repeatsPrevious(seen map[uint64]struct{}, key uint64) bool {
	if _, previous := seen[key]; previous {
		return true
	}
	forgetStream(seen, dedupStream(key>>dedupStreamShift))
	seen[key] = struct{}{}
	return false
}

// forgetStream removes the previous body of one stream from a peer's set, so
// the next body of that stream is never read as a repeat. seen holds at most
// one key per stream, so the loop visits at most three. Caller MUST hold
// bmpPlugin.mu for writing.
func forgetStream(seen map[uint64]struct{}, stream dedupStream) {
	for old := range seen {
		if dedupStream(old>>dedupStreamShift) == stream {
			delete(seen, old)
		}
	}
}

// runBMPPlugin is the in-process entry point for the bgp-bmp plugin.
func runBMPPlugin(conn net.Conn) int {
	logger().Debug("bgp-bmp plugin starting")

	p := sdk.NewWithConn(bmpPluginName, conn)
	defer closeLog(p, "plugin")

	bp := &bmpPlugin{
		plugin:         p,
		state:          newBMPState(),
		accessCounters: sourceaccess.Counters{Report: incSourceRefusedMetric},
		openCache:      make(map[string]*openPair),
		notifyCache:    make(map[string]*notifyPDU),
		peerUps:        make(map[string]*peerUpState),
		dedupState:     make(map[string]map[uint64]struct{}),
		dedupCount:     make(map[string]uint32),
		dedupHasher:    fnv.New64a(),
		stopCh:         make(chan struct{}),
	}

	defer func() {
		close(bp.stopCh)
		bp.stopLocRIB()         // unsubscribe from best-change
		bp.sendLocRIBPeerDown() // RFC 9069 Peer Down, before senders close
		bp.stopSenders()
		bp.stopListeners()
		bp.sessions.Wait()
		if q := bp.runtimeIssues.Swap(nil); q != nil {
			q.Stop()
		}
	}()

	bp.registerCallbacks()
	// Hold report-issue RPCs until Stage 5 Ready completes: OnConfigure starts
	// sender loops and Loc-RIB feeds during Stage 2, and the engine refuses
	// any non-stage RPC on the plugin wire before Ready (pkg/plugin/sdk/report.go).
	// Starting the queue inside OnStarted also keeps Stage 1 aborts inert.
	var issuesOnce sync.Once
	bp.awaitingHandshake.Store(true)
	p.OnStarted(func(_ context.Context) error {
		issuesOnce.Do(func() {
			bp.runtimeIssues.Store(issuequeue.Start(p))
		})
		bp.awaitingHandshake.Store(false)
		return nil
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		Commands:     commandDecls(),
		Pipes:        pipeDecls(),
		Sends:        bmpBusSends(),
		Receives:     bmpBusReceives(),
		WantsConfig:  []string{configRootBGP, configRootEnvironment, configRootSystem},
		DoctorChecks: bmpDoctorDeclarations(),
	})
	if err != nil {
		logger().Error("bgp-bmp plugin failed", "error", err)
		return 1
	}

	return 0
}

// registerCallbacks wires every engine callback the BMP plugin serves onto its
// SDK plugin, and declares the startup subscriptions the sender feeds on.
// Called once, before Run enters the startup handshake.
//
// Separated from runBMPPlugin so a test can register the callbacks on a
// bmpPlugin it built itself and then drive one of them through the SDK the way
// the engine does. bp.plugin MUST be set before this is called.
func (bp *bmpPlugin) registerCallbacks() {
	p := bp.plugin

	// Reload state, carried between the config callbacks. Stage-2 configure and
	// all three reload callbacks are served on one goroutine (Plugin.Run, then
	// eventLoop or bridgeEventLoop), so these are captured locals rather than
	// plugin state, as they are for every other plugin that reloads
	// (internal/plugins/ddos/detect/register.go).
	//
	// currentSender is the configuration in force. It starts at the default
	// configuration, which is what the plugin boots with: no collector, no Route
	// Mirroring, no Loc-RIB monitoring, so a rollback always has one to restore.
	// It is also the configuration the first arriving one is COMPARED against,
	// which is why it carries the YANG defaults rather than empty strings.
	//
	// pendingSender is what verify parsed and apply installs. replacedSender is
	// what apply displaced, for a rollback to put back. Verify clears both, and
	// verify runs for every participant before any apply runs for one, so
	// replacedSender is non-nil only when THIS transaction's apply ran.
	currentSender := defaultSenderConfig()
	var pendingSender, replacedSender *senderConfig

	// The same three for the RECEIVER, which reloads on the `environment` root
	// and resolves `@address-group` references against the delivered `policy` root.
	// currentReceiver starts empty because the plugin boots with no listener
	// bound, so a rollback to it closes whatever the rolled-back apply opened.
	currentReceiver := &receiverConfig{}
	var pendingReceiver, replacedReceiver *receiverConfig
	currentGroups := policygroup.Lookup{}
	var pendingGroups, replacedGroups *policygroup.Lookup
	currentSystem := &systemNameConfig{}
	var pendingSystem, replacedSystem *systemNameConfig

	p.OnExecuteCommand(func(_, command string, args []string, _ string, pipes []sdk.PipeOperation) (string, any, error) {
		return bp.handleCommand(command, args, pipes)
	})

	// Structured event handler: receives peer state changes and UPDATE messages
	// from the reactor via DirectBridge. Used by the sender to stream BMP to collectors.
	p.OnStructuredEvent(func(events []any) error {
		for _, event := range events {
			se, ok := event.(*rpc.StructuredEvent)
			if !ok || se.PeerAddress == "" {
				continue
			}
			bp.handleStructuredEvent(se)
		}
		return nil
	})

	// Event subscriptions come from Stage 1 Receives (bmpBusReceives in
	// register.go): peer state (up/down), received/sent updates, pre-policy
	// outbound updates, OPEN PDUs for Peer Up (RFC 7854 S4.10), and
	// notification/keepalive/refresh for Route Mirroring (RFC 7854 S4.7).
	// Request format=full for raw PDU hex bytes.
	p.SetEventFormat("full")

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		// RFC 9069 Section 5.4: refuse an unavailable feed before any session starts.
		if err := validateLocRIBRuntimeConfig(sections); err != nil {
			return err
		}
		// Policy address-groups and system identity must be parsed before
		// receiver listeners or collectors start, regardless of root order.
		for _, section := range sections {
			switch section.Root {
			case policy.RootName:
				groups, err := parsePolicyLookup(section.Data)
				if err != nil {
					logger().Error("bmp: policy config parse failed", "code", diagnostic.CodeConfigPluginVerify, "error", err)
					return err
				}
				currentGroups = groups
			case configRootSystem:
				config, err := parseSystemNameConfig(section.Data)
				if err != nil {
					return err
				}
				currentSystem = config
				bp.setSystemName(config)
			}
		}
		for _, section := range sections {
			switch section.Root {
			case configRootEnvironment:
				rcv, err := parseReceiverConfig(section.Data, currentGroups)
				if err != nil {
					logger().Error("bmp: receiver config parse failed", "code", diagnostic.CodeConfigPluginVerify, "error", err)
					return err
				}
				if err := bp.applyReceiverConfig(rcv); err != nil {
					return err
				}
				currentReceiver = rcv
			case configRootBGP:
				snd, err := parseSenderConfig(section.Data)
				if err != nil {
					logger().Error("bmp: sender config parse failed", "code", diagnostic.CodeConfigPluginVerify, "error", err)
					return err
				}
				bp.applySenderConfig(currentSender, snd)
				currentSender = snd
			}
		}
		return nil
	})

	// A reload never re-delivers Stage-2 configure: OnConfigure is served once,
	// by serveOne in Plugin.Run, and its handler is never filed in the SDK's
	// dispatch map (OnConfigure, pkg/plugin/sdk/sdk_callbacks.go). The reload
	// rail is config-verify, config-apply and config-rollback, so all three are
	// wired below, and each one ends in the same two functions the Stage-2
	// handler above ends in: applySenderConfig for the `bgp` root, and
	// applyReceiverConfig for the `environment` root. Both roots, because the
	// plugin asks for both (WantsConfig), and a root it is handed and does not
	// re-apply is a reload that reports success and changes nothing.
	//
	// Registering them is what makes a reload reach the sender at all: the SDK
	// answers each of the three with an accept-and-do-nothing default when no
	// handler is filed (initCallbackDefaults, pkg/plugin/sdk/sdk_callbacks.go),
	// so an unregistered plugin reports every reload applied and applies none.
	//
	// Verify carries the whole candidate `bgp` subtree and apply carries only
	// the diff, so the parsed configuration is stashed here for apply to
	// install. Rejecting a subtree that does not parse is what verify is for:
	// the transaction aborts before any BMP session is bounced.
	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		pendingSender = nil
		replacedSender = nil
		pendingReceiver = nil
		replacedReceiver = nil
		pendingGroups = nil
		replacedGroups = nil
		pendingSystem = nil
		replacedSystem = nil
		// RFC 9069 Section 5.4: reject before publishing any pending candidate.
		if err := validateLocRIBRuntimeConfig(sections); err != nil {
			return err
		}
		// Resolve any delivered policy section first so receiver source-access
		// lists compile against the candidate address-groups regardless of section order.
		effectiveGroups := currentGroups
		for _, section := range sections {
			if section.Root != policy.RootName {
				continue
			}
			groups, err := parsePolicyLookup(section.Data)
			if err != nil {
				logger().Error("bmp: policy config parse failed", "code", diagnostic.CodeConfigPluginVerify, "error", err)
				return err
			}
			pendingGroups = &groups
			effectiveGroups = groups
		}
		for _, section := range sections {
			switch section.Root {
			case configRootSystem:
				config, err := parseSystemNameConfig(section.Data)
				if err != nil {
					return err
				}
				pendingSystem = config
			case configRootBGP:
				snd, err := parseSenderConfig(section.Data)
				if err != nil {
					logger().Error("bmp: sender config parse failed", "code", diagnostic.CodeConfigPluginVerify, "error", err)
					return err
				}
				pendingSender = snd
			case configRootEnvironment:
				rcv, err := parseReceiverConfig(section.Data, effectiveGroups)
				if err != nil {
					logger().Error("bmp: receiver config parse failed", "code", diagnostic.CodeConfigPluginVerify, "error", err)
					return err
				}
				pendingReceiver = rcv
			}
		}
		if pendingReceiver == nil && pendingGroups != nil {
			rcv, err := rebuildReceiverAccess(currentReceiver, effectiveGroups)
			if err != nil {
				logger().Error("bmp: receiver source access rebuild failed", "code", diagnostic.CodeConfigPluginVerify, "error", err)
				return err
			}
			pendingReceiver = rcv
		}
		return nil
	})

	// A reload that changed no `bgp` section leaves nothing pending, so the
	// collector sessions are left alone. Anything else MIGHT have changed the
	// configuration those sessions run under: the `bgp` root carries every
	// neighbor and policy the operator edits, so the candidate is handed to
	// applySenderConfig beside the one in force and the two are compared
	// there. RFC 8671 Section 7.2 owes a bounce to a change in behavior, and
	// most of what arrives here is not one.
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		// A rejected own apply gets no SDK rollback callback. Bind first so
		// a receiver failure cannot publish another root's candidate state.
		if pendingReceiver != nil {
			if err := bp.applyReceiverConfig(pendingReceiver); err != nil {
				return err
			}
			replacedReceiver = currentReceiver
			currentReceiver = pendingReceiver
			pendingReceiver = nil
		}
		if pendingGroups != nil {
			prev := currentGroups
			replacedGroups = &prev
			currentGroups = *pendingGroups
			pendingGroups = nil
		}
		if pendingSystem != nil {
			replacedSystem = currentSystem
			currentSystem = pendingSystem
			pendingSystem = nil
			bp.setSystemName(currentSystem)
		}
		if pendingSender == nil {
			return nil
		}
		replacedSender = currentSender
		applied := pendingSender
		pendingSender = nil
		bp.applySenderConfig(currentSender, applied)
		currentSender = applied
		return nil
	})

	// A rolled-back reload leaves the router on the configuration it already
	// had, so the collectors are put back onto that one. Without this the BMP
	// feed would describe a configuration the operator's commit never took, and
	// nothing would correct it until the next reload. A rollback of a
	// transaction whose apply changed nothing restores the same configuration,
	// which applySenderConfig reads as no change and acts on as one.
	p.OnConfigRollback(func(_ string) error {
		// Restore the fallible listener set before publishing other roots.
		// Keep its undo target when binding fails, and report that failure.
		if replacedReceiver != nil {
			if err := bp.applyReceiverConfig(replacedReceiver); err != nil {
				return err
			}
			currentReceiver = replacedReceiver
			replacedReceiver = nil
		}
		if replacedGroups != nil {
			currentGroups = *replacedGroups
			replacedGroups = nil
		}
		if replacedSystem != nil {
			currentSystem = replacedSystem
			replacedSystem = nil
			bp.setSystemName(currentSystem)
		}
		if replacedSender == nil {
			return nil
		}
		restored := replacedSender
		replacedSender = nil
		bp.applySenderConfig(currentSender, restored)
		currentSender = restored
		return nil
	})
	p.OnDoctorCheck(bp.doctorCheck)
}

// closeLog closes c and logs any error. Used in deferred cleanup.
func closeLog(c interface{ Close() error }, what string) {
	// refuse-by-default: guards bmpPlugin.handleSession -- teardown close on an ending socket, listener, or plugin connection has no caller recovery
	if err := c.Close(); err != nil {
		logger().Debug("bmp: close failed", "what", what, "error", err)
	}
}

// isStopping returns true if the stop channel has been closed.
func (bp *bmpPlugin) isStopping() bool {
	select {
	case <-bp.stopCh:
		return true
	default: // active
		return false
	}
}

// handleSession processes a single BMP session from a remote router.
// RFC 7854: unidirectional, router -> receiver.
//
// It is the receiver's network-input task, so its panic boundary sits here, once
// per session and never per message: a Ze defect a router's message reaches is
// logged, counted and crash-recorded by bmpPanics().receive, and the session ends
// through the deferred teardown below, which runs before the boundary returns.
// No message goes back first: RFC 7854 Section 3.2, "No BMP message is ever sent
// from the monitoring station to the monitored router."
func (bp *bmpPlugin) handleSession(conn net.Conn) {
	remote := conn.RemoteAddr().String()
	var inFlight msgInFlight
	defer bmpPanics().receive.Contain(func() taskguard.Context { return describeReceive(remote, inFlight) }, nil)
	defer closeLog(conn, "session")

	logger().Info("bmp: session started", "remote", remote)
	terminated := false
	bp.state.addRouter(remote)
	defer func() {
		bp.state.removeRouter(remote)
		bp.pruneReceiverInjectWarnRouter(remote)
		bp.pruneMalformedWarnRouter(remote)
	}()
	defer func() {
		if bp.plugin == nil || terminated {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _, err := bp.plugin.DispatchCommandArgs(ctx, "request bgp rib withdraw router", []string{protocolBMP, remote}, "")
		if err != nil {
			if !bp.isStopping() {
				bp.reportReceiverRIBSyncFailure(remote, "withdraw router", "session end", err)
			}
		}
	}()
	defer logger().Info("bmp: session ended", "remote", remote)

	headerBuf := make([]byte, CommonHeaderSize)
	for {
		// Set read deadline so the loop is interruptible on shutdown.
		if err := conn.SetReadDeadline(time.Now().Add(sessionReadDeadline)); err != nil {
			return
		}

		// Read 6-byte common header.
		if _, err := io.ReadFull(conn, headerBuf); err != nil {
			if bp.isStopping() {
				return
			}
			logger().Debug("bmp: read header failed", "remote", remote, "error", err)
			return
		}

		ch, _, err := decodeCommonHeader(headerBuf, 0)
		if err != nil {
			bp.reportMalformedMessage(remote, "common-header", "bad BMP common header: "+err.Error())
			return
		}
		inFlight = msgInFlight{msgType: ch.Type, decoded: true}

		msgLen := int(ch.Length)
		if msgLen < CommonHeaderSize {
			var detail textbuf.Buffer
			detail.Str("invalid BMP message length ").Int(int64(msgLen))
			bp.reportMalformedMessage(remote, "invalid-length", detail.String())
			return
		}
		if msgLen > maxBMPMsgSize {
			var detail textbuf.Buffer
			detail.Str("BMP message length ").Int(int64(msgLen)).Str(" exceeds maximum ").Int(maxBMPMsgSize)
			bp.reportMalformedMessage(remote, "message-too-large", detail.String())
			return
		}

		msgBuf := make([]byte, msgLen)
		copy(msgBuf, headerBuf)
		remaining := msgLen - CommonHeaderSize
		if remaining > 0 {
			if _, err := io.ReadFull(conn, msgBuf[CommonHeaderSize:]); err != nil {
				if !bp.isStopping() {
					bp.reportReceiverSessionError(remote, ch.Type, err)
				}
				return
			}
		}

		msg, err := DecodeMsg(msgBuf)
		if err != nil {
			// RFC 7854 Section 4.1: "A BMP implementation MUST ignore
			// unrecognized message types upon receipt." The whole message was
			// read above, so skipping it keeps the stream aligned on the next
			// common header. Only the TYPE is forgiven: a known type whose
			// body does not decode still ends the session.
			if errors.Is(err, errBadMsgType) {
				logger().Debug("bmp: ignoring unrecognized message type", "remote", remote, "type", ch.Type)
				continue
			}
			bp.reportMalformedMessage(remote, "decode-failed", "BMP message decode failed: "+err.Error())
			return
		}

		if _, ok := msg.(*Termination); ok {
			terminated = true
		}
		bp.processMessage(remote, msg)

		// RFC 7854 Section 4.5: "Likewise, the monitoring station MUST close the
		// TCP session after receiving a termination message." The message is
		// processed first, so its reason TLVs are recorded, and the deferred
		// close then runs. Waiting for the router to close instead lets a router
		// that sends a termination and then holds the connection open keep a
		// session slot for as long as it likes.
		if terminated {
			return
		}
	}
}

// processMessage dispatches a decoded BMP message to the appropriate handler.
func (bp *bmpPlugin) processMessage(remote string, msg any) {
	switch m := msg.(type) {
	case *Initiation:
		bp.processInitiation(remote, m)
	case *Termination:
		bp.processTermination(remote, m)
	case *PeerUp:
		bp.processPeerUp(remote, m)
	case *PeerDown:
		bp.processPeerDown(remote, m)
	case *RouteMonitoring:
		bp.processRouteMonitoring(remote, m)
	case *statisticsReport:
		bp.processStatisticsReport(remote, m)
	case *routeMirroring:
		bp.processRouteMirroring(remote, m)
	}
}

func (bp *bmpPlugin) processInitiation(remote string, m *Initiation) {
	var sysName, sysDescr string
	var messages []string
	for _, tlv := range m.TLVs {
		switch tlv.Type {
		case InitTLVSysName:
			sysName = string(tlv.Value)
			logger().Info("bmp: initiation", "remote", remote, "sysName", sysName)
		case InitTLVSysDescr:
			sysDescr = string(tlv.Value)
			logger().Info("bmp: initiation", "remote", remote, "sysDescr", sysDescr)
		case InitTLVString:
			// RFC 7854 Section 4.4: "If multiple strings are included, their
			// ordering MUST be preserved when they are reported."
			messages = append(messages, string(tlv.Value))
			logger().Info("bmp: initiation", "remote", remote, "message", string(tlv.Value))
		}
	}
	bp.state.setRouterInfo(remote, sysName, sysDescr, messages)
}

func (bp *bmpPlugin) processTermination(remote string, _ *Termination) {
	logger().Info("bmp: termination received", "remote", remote)

	if bp.plugin != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _, err := bp.plugin.DispatchCommandArgs(ctx, "request bgp rib withdraw router", []string{protocolBMP, remote}, "")
		if err != nil {
			if !bp.isStopping() {
				bp.reportReceiverRIBSyncFailure(remote, "withdraw router", "termination", err)
			}
		}
	}
}

// bmpCompositeKey answers the RIB key a Route Monitoring message's routes are
// stored under in ribInPool[bmpProtocolID]: the monitored peer's key
// (bmpPeerKey) followed by the stream the message belongs to (bmpFeedKey).
func bmpCompositeKey(router string, ph PeerHeader) string {
	var b textbuf.Buffer
	writePeerKey(&b, router, ph)
	writeFeedSuffix(&b, ph.ribFeed())
	return b.String()
}

// bmpPeerKey builds the composite identity of one monitored peer, which is the
// RIB key of its pre-policy Adj-RIB-In stream and the stem of its other ones.
//
// For a Global Instance Peer with a zero distinguisher the identity is
// "<router>:<peer-address>". A Loc-RIB Instance Peer has no peer address to be
// identified by -- RFC 9069 Section 5.1 says "Peer Address: Zero-filled. The
// remote peer address is not applicable" -- so every Peer Type 3 peer of one
// router produced the same key "<router>:0.0.0.0", and two Loc-RIB instances
// shared one pool: a Peer Down for either withdrew the routes of both.
//
// RFC 9069 Section 6.1.1 names the fields that DO identify one: "The BMP
// receiver identifies the Loc-RIB by the peer header distinguisher and BGP ID."
// So a Loc-RIB peer keys on those two.
//
// An RD Instance Peer and a Local Instance Peer (types 1 and 2) are not told
// apart by their address alone: two VRFs of one router may each peer with
// 10.0.0.1. Keyed by "<router>:<peer-address>", their routes merged in one
// RIB-In pool and a Peer Down for either withdrew both. Every peer that is not
// a Global Instance Peer with a zero distinguisher is therefore keyed
// "<router>:instance:<peer-type>:<distinguisher>:<peer-address>". The Global
// Instance form stays "<router>:<peer-address>". Two keys do move: a type-0
// peer that sends a non-zero distinguisher takes the instance form, and a
// V-flagged IPv4-mapped peer prints "::ffff:a.b.c.d" instead of sharing the
// plain IPv4 peer's key.
//
// The L and O flags are not read: they name a stream of the peer, not the
// peer, and RFC 8671 Section 6.3 says "BMP receiver implementations SHOULD
// ignore the O flag in Peer Up and Down Notifications."
//
// The key is unique for each peerStateKey, so `show bmp | peers` (which reports
// it as rib-peer) never lists two peers under one RIB key. Every key starts
// with "<router>:", which is the prefix withdraw router matches.
func bmpPeerKey(router string, ph PeerHeader) string {
	var b textbuf.Buffer
	writePeerKey(&b, router, ph)
	return b.String()
}

// writePeerKey writes bmpPeerKey's answer into b.
func writePeerKey(b *textbuf.Buffer, router string, ph PeerHeader) {
	b.Str(router).Byte(':')
	if ph.PeerType == PeerTypeLocRIB {
		b.Str("loc-rib:").Uint(ph.Distinguisher).Byte(':').Uint(uint64(ph.PeerBGPID))
		return
	}
	// RFC 7854 Section 4.2: "In all cases, the effect is that the combination
	// of the Peer Type and Peer Distinguisher is sufficient to disambiguate
	// peers for which other identifying information might overlap."
	if ph.PeerType != PeerTypeGlobal || ph.Distinguisher != 0 {
		b.Str("instance:").Uint8(ph.PeerType).Byte(':').Uint(ph.Distinguisher).Byte(':')
	}
	b.Str(peerAddressString(ph))
}

// bmpFeedKey answers the RIB key of one stream of the peer peerKey names.
//
// RFC 7854 Section 5: "When an implementation chooses to send both pre- and
// post-policy routes, it is effectively multiplexing two update streams onto
// the BMP session.  The streams are distinguished by their L flags." RFC 8671
// adds the O flag, which tells the Adj-RIB-Out streams from the Adj-RIB-In
// ones. Each stream therefore has a RIB key of its own: under one key, the
// post-policy or Adj-RIB-Out copy of a prefix replaced the pre-policy one.
// The pre-policy Adj-RIB-In stream keeps the peer's own key, and every other
// stream appends ":<feed>" (":adj-rib-in-post-policy",
// ":adj-rib-out-pre-policy", ":adj-rib-out-post-policy").
func bmpFeedKey(peerKey string, feed ribFeed) string {
	var b textbuf.Buffer
	b.Str(peerKey)
	writeFeedSuffix(&b, feed)
	return b.String()
}

// writeFeedSuffix writes the part of bmpFeedKey's answer that names the feed.
func writeFeedSuffix(b *textbuf.Buffer, feed ribFeed) {
	switch feed {
	case ribFeedAdjRIBInPrePolicy, ribFeedLocRIB:
		return
	case ribFeedAdjRIBInPostPolicy, ribFeedAdjRIBOutPrePolicy, ribFeedAdjRIBOutPostPolicy:
		b.Byte(':').Str(feed.String())
	case ribFeedUnspecified:
		// PeerHeader.ribFeed never answers it, and no caller builds one.
		panic("BUG: bmp: RIB key asked for an unspecified feed")
	}
}

// peerRIBFeeds answers every stream a peer's routes can be stored under, which
// is what a Peer Down withdraws.
func peerRIBFeeds(ph PeerHeader) []ribFeed {
	if ph.PeerType == PeerTypeLocRIB {
		return locRIBFeeds[:]
	}
	return adjRIBFeeds[:]
}

// locRIBFeeds is the one stream of a Loc-RIB Instance Peer.
var locRIBFeeds = [...]ribFeed{ribFeedLocRIB}

// peerAddressString formats the PeerHeader address as a string.
//
// An IPv6 address is formatted as IPv6 even when it is IPv4-mapped
// (::ffff:10.0.0.1), so a V-flagged peer never shares a key with an IPv4 peer
// of the same address: peerStateKey holds them apart by the V flag.
func peerAddressString(ph PeerHeader) string {
	if ph.IsIPv6() {
		return netip.AddrFrom16(ph.Address).String()
	}
	// RFC 7854 Section 4.2: "It is 4 bytes long if an IPv4 address is carried
	// in this field (with the 12 most significant bytes zero-filled)".
	return netip.AddrFrom4([4]byte(ph.Address[12:16])).String()
}

// processPeerUp records a peer a monitored router reports as up, and the
// address families that peer carries.
//
// RFC 9069 Section 6.1.1: "Each emulated peer instance MUST send a Peer Up with
// the OPEN message indicating the address family capabilities. A BMP receiver
// MUST process these capabilities to know which peer belongs to which address
// family." The families are read from the sent OPEN, which RFC 9069 Section 5.2
// makes the authoritative one for a Loc-RIB instance peer ("Received OPEN
// Message: Repeat of the same sent OPEN message"), and from the received OPEN
// for a monitored BGP peer, whose sent OPEN says what the MONITORED router
// offered rather than what the peer announces.
//
// An OPEN that does not parse, or that advertises no Multiprotocol capability,
// leaves the set EMPTY. It is never defaulted to IPv4 unicast: a guessed family
// is indistinguishable from an advertised one at every reader
// (ai/rules/principles.md), and the association this requirement exists to
// record would then be an invention.
const (
	tooManyPeersKind   = "too-many-peers"
	tooManyPeersDetail = "the monitored routers together report more than 50000 peers, which is the most Ze keeps"
)

func (bp *bmpPlugin) processPeerUp(remote string, m *PeerUp) {
	open := m.SentOpenMsg
	if m.Peer.PeerType != PeerTypeLocRIB {
		open = m.ReceivedOpenMsg
	}
	families := openMultiprotocolFamilies(open)
	var messages []string
	for _, tlv := range m.InfoTLVs {
		if tlv.Type == InitTLVString {
			// RFC 7854 Section 4.4: "If multiple strings are included, their
			// ordering MUST be preserved when they are reported."
			messages = append(messages, string(tlv.Value))
		}
	}
	if !bp.state.peerUp(remote, m.Peer, families, messages) {
		bp.reportMalformedMessage(remote, tooManyPeersKind, tooManyPeersDetail)
		return
	}
	logger().Info("bmp: peer up",
		"remote", remote,
		"peer-as", m.Peer.PeerAS,
		"peer-bgp-id", fmt.Sprintf("%08x", m.Peer.PeerBGPID),
		"local-port", m.LocalPort,
		"remote-port", m.RemotePort,
		"families", families,
	)
}

// openMultiprotocolFamilies answers the address families a BGP OPEN PDU
// advertises, in the order the capabilities appear.
//
// RFC 4760 Section 8 defines the Multiprotocol Extensions capability as the
// declaration of an <AFI, SAFI> pair, so those capabilities ARE the peer's
// family list. A PDU that does not parse as an OPEN, and one carrying no such
// capability, both answer an empty list rather than a default.
func openMultiprotocolFamilies(open []byte) []family.Family {
	if len(open) < message.HeaderLen {
		return nil
	}
	parsed, err := message.UnpackOpen(open[message.HeaderLen:])
	// refuse-by-default: guards processPeerUp -- RFC 4760 Section 8: an unparseable OPEN payload yields an empty family list rather than a default
	if err != nil {
		return nil
	}
	caps, err := capability.ParseFromOptionalParams(parsed.OptionalParams, parsed.ExtendedParams)
	// refuse-by-default: guards processPeerUp -- RFC 4760 Section 8: an unparseable OPEN capability payload yields an empty family list rather than a default
	if err != nil {
		return nil
	}
	var out []family.Family
	for _, capa := range caps {
		multi, ok := capa.(*capability.Multiprotocol)
		if !ok {
			continue
		}
		out = append(out, family.Family{AFI: multi.AFI, SAFI: multi.SAFI})
	}
	return out
}

func (bp *bmpPlugin) processPeerDown(remote string, m *PeerDown) {
	bp.state.peerDown(remote, m.Peer, m.Reason)
	logger().Info("bmp: peer down",
		"remote", remote,
		"peer-as", m.Peer.PeerAS,
		"reason", m.Reason,
	)

	// The session is down, so every stream of the peer is gone: its
	// pre-policy and post-policy Adj-RIB-In and both Adj-RIB-Out streams
	// (bmpFeedKey). The O and L flags of the Peer Down itself are not read
	// (RFC 8671 Section 6.3).
	peerKey := bmpPeerKey(remote, m.Peer)
	for _, feed := range peerRIBFeeds(m.Peer) {
		bp.withdrawPeerFeed(bmpFeedKey(peerKey, feed))
	}
}

// withdrawPeerFeed removes every route the RIB holds under one stream's key.
func (bp *bmpPlugin) withdrawPeerFeed(feedKey string) {
	bp.pruneReceiverInjectWarnPeer(feedKey)
	if bp.plugin == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, err := bp.plugin.DispatchCommandArgs(ctx, "request bgp rib withdraw protocol", []string{protocolBMP, feedKey}, "")
	if err != nil {
		if !bp.isStopping() {
			bp.reportReceiverRIBSyncFailure(feedKey, "withdraw protocol", "peer down", err)
		}
	}
}

func (bp *bmpPlugin) processRouteMonitoring(remote string, m *RouteMonitoring) {
	if len(m.BGPUpdate) < bgpHeaderSize {
		var detail textbuf.Buffer
		detail.Str("route monitoring BGP UPDATE too short (").Int(int64(len(m.BGPUpdate))).
			Str(" bytes, minimum ").Int(bgpHeaderSize).Byte(')')
		bp.reportMalformedMessage(remote, "short-update", detail.String())
		return
	}
	if bp.plugin == nil {
		return
	}

	// RFC 7854 Section 4.2: the A flag says which AS number width the UPDATE
	// was written in.
	updateBody, ok := bp.fourOctetUpdate(remote, m.Peer, m.BGPUpdate[bgpHeaderSize:])
	if !ok {
		return
	}
	if bp.state != nil {
		if !bp.state.recordFeed(remote, m.Peer) {
			bp.reportMalformedMessage(remote, tooManyPeersKind, tooManyPeersDetail)
			return
		}
	}
	peerKey := bmpCompositeKey(remote, m.Peer)

	if err := bp.plugin.InjectWireRoute(rpc.DefaultRouteTableID, protocolBMP, peerKey, updateBody); err != nil {
		if !bp.isStopping() {
			incRouteInjectErrorMetric(peerKey)
			if bp.allowReceiverInjectWarn(peerKey) {
				bp.reportReceiverRIBSyncFailure(peerKey, "inject-wire-route", "route monitoring", err)
			}
		}
	}
}

// fourOctetUpdate answers the UPDATE body with its AS_PATH and AGGREGATOR in
// four-octet form, the only form the RIB stores and reads: rib_inject.go
// validates and decodes every injected body as four-octet.
//
// RFC 7854 Section 4.2: "The A flag, if set to 1, indicates that the message
// is formatted using the legacy 2-byte AS_PATH format." Such an UPDATE is what
// an OLD BGP speaker sent, so it takes the RFC 6793 receive reconciliation the
// BGP session ingest runs on one (wireu.CollapseAS4Family with a two-octet
// source): AS_PATH is widened, an AS4_PATH is merged into it, and AGGREGATOR
// takes the four-octet aggregating node. Read as four-octet instead, a
// two-octet AS_PATH either fails the RFC 7606 check, so the route is dropped,
// or decodes to AS numbers nobody sent.
//
// A body with A clear is already four-octet and is answered as it is, with no
// copy. The reconciled body is a fresh buffer handed to the RIB, which is the
// result-copy case the performance rule permits, and is taken only for a
// router that monitors a two-octet peer. An UPDATE whose AS path family cannot
// be reconciled is reported as malformed and dropped, answering false. An AS4
// attribute the reconciliation discards is reported under the same doctor code,
// and the route is kept without it.
func (bp *bmpPlugin) fourOctetUpdate(remote string, ph PeerHeader, body []byte) ([]byte, bool) {
	if ph.asPathASN4() {
		return body, true
	}
	// RFC 6793 Section 4.2.3
	dst := make([]byte, wireu.CollapseAS4FamilySize(body))
	n, discards, err := wireu.CollapseAS4Family(dst, body, false)
	if err != nil {
		var detail textbuf.Buffer
		detail.Str("route monitoring UPDATE from a two-octet AS peer carries an AS path that cannot be read: ").
			Str(err.Error())
		bp.reportMalformedMessage(remote, "as-path-two-octet", detail.String())
		return nil, false
	}
	for _, discard := range discards {
		// RFC 6793 Section 6: "The error SHOULD be logged locally for analysis"
		var detail textbuf.Buffer
		detail.Str("route monitoring UPDATE from two-octet AS peer ").Uint(uint64(ph.PeerAS)).
			Str(" carries a ").Str(discard.Code.String()).Str(" attribute RFC 6793 discards: ").
			Str(discard.Reason.Error())
		bp.reportDiscardedAttribute(remote, "as4-attribute-discarded", detail.String())
	}
	if n == 0 {
		return body, true
	}
	// Capped at n so nothing appends into the headroom CollapseAS4FamilySize
	// reserved for the widest reconciliation.
	return dst[:n:n], true
}

func (bp *bmpPlugin) processStatisticsReport(remote string, m *statisticsReport) {
	logger().Debug("bmp: statistics report",
		"remote", remote,
		"peer-as", m.Peer.PeerAS,
		"stats-count", len(m.Stats),
	)
}

func (bp *bmpPlugin) processRouteMirroring(remote string, m *routeMirroring) {
	logger().Debug("bmp: route mirroring",
		"remote", remote,
		"peer-as", m.Peer.PeerAS,
		"tlv-count", len(m.TLVs),
	)
}

// parseUint16 parses a string to uint16, returning def on error or empty input.
func parseUint16(s string, def uint16) uint16 {
	if s == "" {
		return def
	}
	v, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		return def
	}
	return uint16(v)
}
