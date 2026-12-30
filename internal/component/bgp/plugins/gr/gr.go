// Design: docs/architecture/core-design.md — graceful restart plugin
// RFC: standards/rfc/short/rfc4724.md
// RFC: standards/rfc/short/rfc9494.md
// Detail: gr_state.go — GR state machine (per-peer timers, stale family tracking)
// Detail: gr_llgr.go — LLGR capability decode, config extraction, CLI decode (RFC 9494)
// Detail: gr_consecutive.go — consecutive restarts during the LLGR period (RFC 9494 Section 4.2)
// Detail: gr_stale_time_limit.go — the local limit on a received Long-Lived Stale Time (RFC 9494 Section 4.2)
// Detail: gr_end_of_rib_wait.go -- how long a returned peer's stale routes wait for its End-of-RIB (RFC 4724 Section 4.2)
// Detail: retention_ended.go — the engine ends a peer's retention before its timers do
// Detail: owed_removals.go -- asks again for a removal whose cleanup a plugin refused
//
// Package gr implements a Graceful Restart plugin for ze (RFC 4724, RFC 9494).
// It receives per-peer GR config (short-lived, long-lived) during Stage 2,
// registers GR (code 64) and LLGR (code 71) capabilities per-peer during Stage 3,
// and implements Receiving Speaker procedures during the event loop.
//
// Event subscriptions: open (received and sent), state, eor, retention-ended.
// Inter-plugin coordination: DispatchCommand → bgp-rib retain-routes/release-routes/mark-stale/purge-stale.
package gr

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/plugins/gr/yang"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const metricLabelNetworkInstance = "network_instance"

func metricInstanceLabel(instance string) string {
	if instance == "" {
		return ni.DefaultName
	}
	if instance == ni.DefaultName {
		return ni.DefaultName
	}
	return instance
}

// grMetrics holds Prometheus metrics for GR state.
type grMetrics struct {
	activePeers  metrics.GaugeVec   // Peers currently in GR (network_instance)
	staleRoutes  metrics.GaugeVec   // Stale routes pending refresh (peer, network_instance)
	timerExpired metrics.CounterVec // GR restart timer expirations (peer, network_instance)
}

// grMetricsPtr stores GR metrics, set by SetMetricsRegistry.
var grMetricsPtr atomic.Pointer[grMetrics]

// SetMetricsRegistry creates GR metrics from the given registry.
func SetMetricsRegistry(reg metrics.Registry) {
	m := &grMetrics{
		activePeers:  reg.GaugeVec("ze_gr_active_peers", "Peers currently in GR.", []string{metricLabelNetworkInstance}),
		staleRoutes:  reg.GaugeVec("ze_gr_stale_routes", "Stale routes pending refresh.", []string{"peer", metricLabelNetworkInstance}),
		timerExpired: reg.CounterVec("ze_gr_timer_expired_total", "GR restart timer expirations.", []string{"peer", metricLabelNetworkInstance}),
	}
	grMetricsPtr.Store(m)
}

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

// loggerConfigured records whether SetLogger has ever installed a real logger.
//
// It matters because every caller of SetLogger is on the ENGINE path:
// ConfigureEngineLogger and the CLI ConfigLogger, both in register.go. Any code
// that runs when the GR plugin engine does NOT start therefore sees loggerPtr
// still holding the discard logger from init(), and anything it logs is dropped
// with no signal. egressWarnLogger (gr_egress.go) reads this to tell "the engine
// chose this level" apart from "no engine ever ran".
var loggerConfigured atomic.Bool

// SetLogger sets the package-level logger.
// Called by cmd/ze/bgp/plugin_gr.go with slogutil.PluginLogger().
func SetLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
		loggerConfigured.Store(true)
	}
}

const (
	grEventState = "state"

	openDecodeWarnWindow = time.Minute
	openDecodeWarnMax    = 1024

	openDecodeKindReceivedOpenUnpack = "received-open-unpack"
	openDecodeKindReceivedOpenParams = "received-open-params"
	openDecodeKindGRCap64            = "gr-capability-64"
	openDecodeKindGRCap64Hex         = "gr-capability-64-hex"
	openDecodeKindLLGRCap71          = "llgr-capability-71"
	openDecodeKindLLGRCap71Hex       = "llgr-capability-71-hex"
	openDecodeKindSentOpenUnpack     = "sent-open-unpack"
	openDecodeKindSentLLGRCap71      = "sent-llgr-capability-71"
	openDecodeKindSentLLGRCap71Hex   = "sent-llgr-capability-71-hex"
)

// openDecodeWarnKey scopes GR/LLGR OPEN decode rate-limiting to one peer owner
// and failure kind.
type openDecodeWarnKey struct {
	owner uint64
	kind  string
}

// grState holds the per-network-instance GR/LLGR runtime state. The default
// instance ("") is embedded directly on grPlugin so existing single-instance
// tests continue accessing its fields without extra indirection, while named
// network instances live in grPlugin.instances with complete isolation.
type grState struct {
	peerCaps     map[uint64]*grPeerCap   // original owner -> last seen GR capability from OPEN
	peerLLGRCaps map[uint64]*llgrPeerCap // original owner -> last seen LLGR capability from OPEN
	// sentLLGRFamilies holds, per peer, the AFI/SAFI Ze declared in the LLGR Capability
	// of the OPEN it last sent. A received LLGR family is honored only when it is here
	// (exchangedLLGRLocked, gr_llgr_exchange.go). A nil map reads as "nothing declared".
	sentLLGRFamilies map[uint64]grSentLLGR
	state            *grStateManager // RFC 4724 Receiving Speaker state machine
	// earlierRetained holds, per peer owner, the earlier connections whose
	// stale routes the current retained cycle still holds after a consecutive
	// restart during the LLGR period (gr_consecutive.go). Guarded by mu; a nil
	// map and a missing owner both read as "no earlier connection".
	earlierRetained map[uint64]grEarlierRetained
	// endedRetention holds, per peer owner, the connections whose retention the
	// engine ended and whose cleanup is not applied yet (retention_ended.go).
	// An owner leaves it when its cleanups are applied or the peer is removed.
	// It gains a connection only when a retained cycle ends, so it grows past
	// one cycle only while a subscriber refuses the cleanup. Guarded by mu.
	endedRetention map[uint64]grEndedRetention
	// owedRemovals holds, per peer owner, the removals whose cleanup a plugin
	// refused, oldest first (owed_removals.go). An owner leaves it when they are
	// complete, when the engine ends its retention, or when the peer is removed.
	// No entry is empty. Guarded by mu.
	owedRemovals map[uint64][]grOwedRemoval
	// openDecodeWarned rate-limits OPEN capability decode warnings per
	// (owner, kind), capped at openDecodeWarnMax and pruned in onPeerRemoved.
	// Guarded by mu.
	openDecodeWarned map[openDecodeWarnKey]time.Time
	// openDecodeFailures holds, per peer owner, the last unreadable GR/LLGR
	// OPEN capability failure for the runtime doctor check (AC-50).
	// Cleared on readable reconnect, disconnect, or peer removal. Guarded by mu.
	openDecodeFailures map[uint64]openDecodeFailureRecord
	// configuredPeers holds, per peer owner, the configuration name and group of
	// the peer's last state event, by which its max-stale-time limits and its
	// end-of-rib-wait are found (gr_stale_time_limit.go). onPeerRemoved drops it.
	// Guarded by mu; a missing owner gets the defaults.
	configuredPeers map[uint64]grConfiguredPeer
}

// grPlugin holds runtime state for the GR plugin during the event loop.
// Created in runGRPlugin after the 5-stage handshake completes.
type grPlugin struct {
	sdk    *sdk.Plugin
	issues *issuequeue.Queue

	mu sync.Mutex
	grState
	instances map[string]*grState // canonical non-empty VRF name -> isolated GR state
	// capabilityOmissions holds configured GR/LLGR families omitted when this
	// running process built its capability declaration (AC-48). Replaced on
	// Stage 2 configure, reload apply, and rollback; pruned on peer removal.
	// Guarded by mu.
	capabilityOmissions []grCapabilityOmission
	// staleAdvertising is the advertise-llgr-stale setting of each peer and what
	// the egress step logged for it. It has its own lock, never held with mu.
	staleAdvertising staleAdvertising
	// staleLimits is the max-stale-time of each peer's long-lived families and its
	// end-of-rib-wait, nil before the first install. A session loss reads the first
	// once and a return the second, so a reload leaves a running timer alone.
	staleLimits atomic.Pointer[staleLimitSettings]
	// removalOwed wakes the worker that repeats the owed removals. It has depth 1,
	// and a full channel already says all there is to say. Nil in a unit test that
	// runs no worker.
	removalOwed chan struct{}

	// answerHook, when non-nil and dispatchHook is nil, answers a dispatched
	// command in tests with the registered RIB's own answer, in place of the
	// dispatch-command RPC. Production leaves it nil. It exists because the
	// retain-routes answer is read (recordEarlierRetained), which a hook that
	// returns nothing cannot supply.
	answerHook func(command string, args ...string) json.RawMessage

	// dispatchHook, when non-nil, intercepts dispatchCommand for test
	// inspection instead of issuing the dispatch-command RPC. Production
	// leaves it nil. It is what lets a test read the RIB commands the RFC 4724
	// and RFC 9494 procedures owe: retaining and marking routes stale on a
	// session drop, and deleting them when the Long-Lived Stale Time expires.
	// The sibling RIB plugin carries the same field for the same reason
	// (RIBManager.dispatchHook, rib.go).
	dispatchHook func(command string, args ...string)

	// emitHook, when non-nil, intercepts emitRetention's event for test
	// inspection instead of emitting it. Production leaves it nil, as it does
	// dispatchHook.
	emitHook func(payload string)
	// cleanupHook observes the existing source command completion in tests.
	cleanupHook func(string)
}

// runGRPlugin runs the GR plugin using the SDK RPC protocol.
// This is the in-process entry point called via InternalPluginRunner.
// It receives per-peer GR config during Stage 2, registers per-peer
// GR capabilities (code 64) during Stage 3, and runs RFC 4724
// Receiving Speaker procedures during the event loop.
func runGRPlugin(conn net.Conn) int {
	p := sdk.NewWithConn("bgp-gr", conn)
	defer func() { _ = p.Close() }()

	var issues *issuequeue.Queue
	var issuesOnce sync.Once

	// The LLGR procedures run in this process (evaluateGRFilter), beside
	// the capability state they read, on both transports, and the retention
	// verdict travels as the bgp-gr/retention event, so bgp-gr runs internal
	// or forked alike.

	gp := &grPlugin{
		sdk:          p,
		peerCaps:     make(map[uint64]*grPeerCap),
		peerLLGRCaps: make(map[uint64]*llgrPeerCap),
		instances:    make(map[string]*grState),
		removalOwed:  make(chan struct{}, 1),
	}

	gp.wireStateCallbacks()
	var stopOwedRemovals func()
	defer func() {
		gp.stopAllInstances()
		if stopOwedRemovals != nil {
			stopOwedRemovals()
		}
		if issues != nil {
			issues.Stop()
		}
	}()

	// The same refusal at the two points a configuration arrives, because
	// only one of them is in front of the operator.
	//
	// config-verify runs inside the commit transaction, so a refusal here is
	// reported at the prompt and the commit does not land. Stage 2 runs at
	// startup, where a refusal is fatal (FatalOnConfigError, register.go).
	// The transaction also keeps the active runtime capability omission snapshot
	// (AC-48) and the advertise-llgr-stale settings synchronized across Stage 2
	// configure, reload apply, and rollback, and its commit tells the reactor
	// whose settings changed.
	cfgTx := gp.newRuntimeConfigTx(p)
	cfgTx.Register(p)

	// The per-peer short-lived and long-lived declaration runs after OnConfigure.
	// A reload's config-verify answer carries the candidate's declaration, a
	// session family edit on a peer with no short-lived family list included,
	// and the engine installs it when the reload applies
	// (sdk.Plugin.DeclareCapabilitiesFrom).
	p.DeclareCapabilitiesFrom(gp.capabilityExtractor())

	// OnConfigure callback, in place of the one Register bound: refuse a
	// graceful-restart family the session does not carry and advertise-llgr-stale
	// on an external peer, install the runtime configuration, then install the
	// LLGR egress filter state.
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		issuesOnce.Do(func() {
			issues = issuequeue.Start(p)
			gp.issues = issues
			stopOwedRemovals = gp.startOwedRemovals()
		})
		if err := cfgTx.Configure(sections); err != nil {
			return err
		}

		// Initialize LLGR egress filter state with peerLLGRCaps. The map is shared
		// by reference so the filter sees peers as they are learned and released,
		// which is why gp.mu travels with it: the filter reads the map under the
		// same lock every writer below takes. The state lives in this process,
		// where evaluateGRFilter runs on both transports. The local AS for iBGP
		// detection is NOT captured here: the filter reads the effective per-peer
		// local AS as the destination's local-as fact.
		setEgressState(&egressFilterState{
			mu:           &gp.mu,
			peerLLGRCaps: gp.peerLLGRCaps,
			state:        gp.state,
			instances:    &gp.instances,
			issues:       gp.issues,

			staleAdvertising: &gp.staleAdvertising,
		})

		return nil
	})

	// Event subscriptions come from Stage 1 Receives (grBusReceives in
	// register.go): open (received/sent), state, and eor. Request format=full
	// so OPEN and EOR carry raw bytes for Receiving Speaker procedures.
	p.SetEventFormat("full")
	// The envelope names the event of a payload another emitter sent
	// (retention-ended). OPEN, state and EOR events carry none.
	p.SetEnvelope(true)

	// Structured event handler: dispatch via DirectBridge without JSON parsing.
	// State events use metadata fields directly; OPEN/EOR decode from RawMessage.
	p.OnStructuredEvent(func(events []any) error {
		for _, event := range events {
			se, ok := event.(*rpc.StructuredEvent)
			if !ok || se.PeerAddress == "" {
				continue
			}
			if err := gp.handleStructuredEvent(se); err != nil {
				return err
			}
		}
		return nil
	})

	// JSON events: every event of a forked plugin, and on both transports the
	// EOR and retention-ended ones.
	p.OnEvent(func(event string) error {
		return gp.handleEvent(event)
	})
	p.OnEventSettlement(gp.settleRetentionEnded)

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	// The LLGR procedures run here, in this process, on both transports:
	// the typed slot internal, the batched filter-update forked.
	p.OnFilter(evaluateGRFilter)
	p.OnDoctorCheck(gp.doctorCheck)

	err := p.Run(ctx, &sdk.Registration{
		WantsConfig: []string{configRootBGP, instanceRootBGP},
		// The same declarations register.go makes (grFilterDecls,
		// grInsertions, grBusSends, grBusReceives), so Stage 1 and the
		// compiled registry agree.
		Filters:          grFilterDecls(),
		FilterInsertions: grInsertions(),
		Sends:            grBusSends(),
		Receives:         grBusReceives(),
		DoctorChecks:     grRuntimeDoctorDeclarations(),
		// The plugin ordering edges register.go declares. The config root
		// dependency is not one: the BGP subsystem delivers the state events
		// this plugin is ordered among, and takes none of them.
		Dependencies:         grDependencies,
		OptionalDependencies: grOptionalDependencies,
		StartAfter:           grStartAfter,
	})
	if err != nil {
		logger().Error("gr plugin failed", "error", err)
		return 1
	}

	return 0
}

// wireStateCallbacks builds the state manager and attaches every GR and LLGR
// lifecycle callback. Each callback is the only thing that turns a state machine
// transition into the RIB command the RFC requires, so a missing assignment is a
// silent protocol violation rather than a compile error: RFC 9494 Section 4.2
// says the helper "MUST delete all stale routes of that AFI/SAFI from the
// neighbor" when the Long-Lived Stale Time expires, and onLLGRFamilyExpired is
// what performs that deletion.
//
// It is a method rather than inline setup in runGRPlugin so a test can install
// the production callbacks without a plugin connection.
// stateForInstanceLocked returns the GR state for canonical network instance
// inst, or nil when inst is a named instance with no state yet. Never falls
// back to the default instance for a named instance. Caller MUST hold gp.mu.
func (gp *grPlugin) stateForInstanceLocked(inst string) *grState {
	inst = normalizeGRInstance(inst)
	if inst == "" {
		return &gp.grState
	}
	return gp.instances[inst]
}

// ensureStateForInstanceLocked returns the GR state for canonical network
// instance inst, creating it (with wired GR/LLGR callbacks) if absent. Caller
// MUST hold gp.mu.
func (gp *grPlugin) ensureStateForInstanceLocked(inst string) *grState {
	inst = normalizeGRInstance(inst)
	if inst == "" {
		if gp.peerCaps == nil {
			gp.peerCaps = make(map[uint64]*grPeerCap)
		}
		if gp.peerLLGRCaps == nil {
			gp.peerLLGRCaps = make(map[uint64]*llgrPeerCap)
		}
		if gp.state == nil {
			gp.state = gp.newWiredStateManager()
		}
		return &gp.grState
	}
	if gp.instances == nil {
		gp.instances = make(map[string]*grState)
	}
	st, ok := gp.instances[inst]
	if !ok {
		st = &grState{
			peerCaps:     make(map[uint64]*grPeerCap),
			peerLLGRCaps: make(map[uint64]*llgrPeerCap),
			state:        gp.newWiredStateManager(),
		}
		gp.instances[inst] = st
	}
	return st
}

// stateManagerFor returns the grStateManager for canonical network instance
// inst, creating the instance lazily if needed. Safe for concurrent use.
func (gp *grPlugin) stateManagerFor(inst string) *grStateManager {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	return gp.ensureStateForInstanceLocked(inst).state
}

// stopAllInstances stops every GR/LLGR timer across the default and all named
// network instances.
func (gp *grPlugin) stopAllInstances() {
	gp.mu.Lock()
	managers := make([]*grStateManager, 0, 1+len(gp.instances))
	if gp.state != nil {
		managers = append(managers, gp.state)
	}
	for _, st := range gp.instances {
		if st != nil && st.state != nil {
			managers = append(managers, st.state)
		}
	}
	gp.mu.Unlock()
	for _, mgr := range managers {
		mgr.stopAll()
	}
}

func (gp *grPlugin) wireStateCallbacks() {
	gp.state = gp.newWiredStateManager()
}

func (gp *grPlugin) newWiredStateManager() *grStateManager {
	mgr := newGRStateManager(func(source grSource) {
		gp.onTimerExpired(source)
	})
	// RFC 9494: LLGR callbacks compose generic RIB commands.
	// LLGR_STALE = 0xFFFF0006, NO_LLGR = 0xFFFF0007 (wire hex).
	mgr.onLLGREnter = func(source grSource, fam family.Family, llst uint32) {
		if !mgr.llgrFamilyActive(source, fam) {
			return
		}
		famStr := fam.String()
		// 1. Delete routes with NO_LLGR community
		gp.removeNoLLGR(source, famStr)
		if !mgr.llgrFamilyActive(source, fam) {
			return
		}
		// 2. Attach LLGR_STALE community to remaining stale routes
		gp.attachLLGRStale(source, famStr)
		if !mgr.llgrFamilyActive(source, fam) {
			return
		}
		// 3. Raise stale level to 2 (depreference threshold) via mark-stale
		// with this family's original expiry, so the RIB can enforce it too.
		gp.markLLGRStale(source, fam)
	}
	mgr.onLLGREntryDone = func(source grSource, families []family.Family) {
		gp.readvertiseLLGR(source, families)
	}
	// RFC 9494 Section 4.2: the expiry and the release reach every connection
	// the cycle retains, not only the one that ended last.
	mgr.onLLGRFamilyExpired = func(source grSource, fam family.Family) {
		gp.dispatchRetained(source, "request bgp rib source purge-stale", "family", fam.String())
	}
	mgr.onLLGRComplete = func(source grSource) {
		gp.dispatchRetained(source, "request bgp rib source release-routes")
		gp.forgetEarlierRetained(source)
	}
	mgr.onEndOfRIBWaitEnded = gp.removeUnansweredFamilies
	return mgr
}

// handleStructuredEvent dispatches a StructuredEvent to the appropriate GR handler.
// State events use metadata fields directly (no JSON parsing needed).
// OPEN events decode raw wire bytes via message.UnpackOpen (no format import needed).
// EOR events are delivered as text via OnEvent (onEORReceived uses text-only delivery).
func (gp *grPlugin) handleStructuredEvent(se *rpc.StructuredEvent) error {
	// A terminal Peer removal is owner-scoped, including retained earlier
	// connections. A never-connected peer truthfully has no ConnectionID.
	if se.EventType == rpc.EventKindState {
		if se.State == rpc.SessionStateDown {
			if se.Reason == rpc.ReasonPeerRemoved {
				peer, err := newGRPeerInInstance(se.NetworkInstance, se.PeerAddress, se.PeerOwner)
				if err != nil {
					return err
				}
				gp.onPeerRemoved(peer)
				return nil
			}
		}
	}
	switch se.EventType {
	case rpc.EventKindState, rpc.EventKindOpen:
		source, err := newGRSourceInInstance(se.NetworkInstance, se.PeerAddress, se.PeerOwner, se.ConnectionID)
		if err != nil {
			return err
		}
		if se.EventType == rpc.EventKindState {
			if se.NegotiatedOnly {
				gp.handleNegotiatedOnlyDown(source)
				return nil
			}
			gp.recordConfiguredPeer(source, se.PeerName, se.PeerGroup)
			gp.handleStructuredState(source, se.State, se.Reason)
			return nil
		}
		if msg, ok := se.RawMessage.(*bgptypes.RawMessage); ok {
			if se.Direction == rpc.DirectionSent {
				gp.handleStructuredSentOpen(source, msg)
				return nil
			}
			gp.handleStructuredOpen(source, msg)
		} else if se.RawMessage != nil {
			var subjBuf textbuf.Buffer
			subject := subjBuf.Str(source.peer()).Str("/open-raw-message-type").String()
			var detailBuf textbuf.Buffer
			detail := detailBuf.Str("unexpected RawMessage type ").Str(reflect.TypeOf(se.RawMessage).String()).Str(" for open event of peer ").Str(source.peer()).String()
			gp.reportInternalDefect(subject, detail, nil)
		}
	case rpc.EventKindUnspecified, rpc.EventKindUpdate, rpc.EventKindNotification,
		rpc.EventKindKeepalive, rpc.EventKindRefresh, rpc.EventKindEOR, rpc.EventKindBoRR,
		rpc.EventKindEoRR, rpc.EventKindSent, rpc.EventKindNegotiated,
		rpc.EventKindUpdateFiltered, rpc.EventKindUpdatePrePolicyOut, rpc.EventKindCount:
		// These events do not change this subscriber's GR state; EOR uses JSON.
	default:
		// The event kind is open; unrelated kinds leave GR state unchanged.
	}
	return nil
}

// handleStructuredOpen extracts GR (code 64) and LLGR (code 71) capabilities
// from a received OPEN message's raw wire bytes. Same logic as handleOpenEvent
// but reads wire bytes directly instead of JSON.
func (gp *grPlugin) handleStructuredOpen(source grSource, msg *bgptypes.RawMessage) {
	if msg.RawBytes == nil {
		logger().Debug("gr: open event with nil raw bytes, skipping", "peer", source)
		return
	}
	open, err := message.UnpackOpen(msg.RawBytes)
	if err != nil {
		gp.reportOpenDecodeFailure(source, openDecodeKindReceivedOpenUnpack, "failed to unpack received BGP OPEN message", err)
		return
	}

	var foundGR bool
	var decodeFailed bool
	// RFC 9072 Section 2: the OPEN's own framing decides the Parameter Length
	// width, so an extended OPEN's GR capability is read, not misframed.
	err = capability.WalkOptionalParams(open.OptionalParams, open.ExtendedParams, func(paramType uint8, value []byte) error {
		if paramType == 2 {
			var capErr bool
			foundGR, capErr = gp.extractGRCapsWithStatus(source, value, foundGR)
			if capErr {
				decodeFailed = true
			}
		}
		return nil
	})
	if err != nil {
		// The reactor refuses the same OPEN (rejectOpenCapabilityError), so no
		// session follows it and the earlier capability is left as it was.
		gp.reportOpenDecodeFailure(source, openDecodeKindReceivedOpenParams, "failed to read received BGP OPEN optional parameters", err)
		return
	}
	if !decodeFailed {
		gp.clearOpenDecodeFailureInInstance(source.networkInstance, source.owner)
	}

	// RFC 4724 Section 4.2, RFC 9494 Section 4.5.
	if !foundGR {
		gp.forgetGRCapability(source)
	}
}

// forgetGRCapability drops what an earlier OPEN from source advertised, for an OPEN that
// carries no Graceful Restart Capability. The session-up handler then reads no capability
// and purges every retained family, and a later session drop retains nothing. Safe for
// concurrent use: it takes gp.mu.
func (gp *grPlugin) forgetGRCapability(source grSource) {
	gp.mu.Lock()
	defer gp.mu.Unlock()

	st := gp.stateForInstanceLocked(source.networkInstance)
	if st == nil {
		return
	}
	// RFC 4724 Section 4.2: "if the Graceful Restart Capability is not received in the
	// re-established session at all, then the Receiving Speaker MUST immediately remove all
	// the stale routes from the peer that it is retaining for that address family."
	delete(st.peerCaps, source.owner)
	// RFC 9494 Section 4.5: "If the LLGR Capability is received without an accompanying GR
	// Capability, the LLGR Capability MUST be ignored, that is, the implementation MUST
	// behave as though no LLGR Capability has been received."
	delete(st.peerLLGRCaps, source.owner)
}

// extractGRCaps walks raw capability bytes looking for codes 64 (GR) and 71 (LLGR).
// Returns whether GR (code 64) was found (including prior calls via foundGR).
func (gp *grPlugin) extractGRCaps(source grSource, data []byte, foundGR bool) bool {
	found, _ := gp.extractGRCapsWithStatus(source, data, foundGR)
	return found
}

// extractGRCapsWithStatus walks raw capability bytes looking for codes 64 (GR) and 71 (LLGR).
// Returns whether GR (code 64) was found (including prior calls via foundGR) and
// whether any code 64 or 71 capability failed to decode.
func (gp *grPlugin) extractGRCapsWithStatus(source grSource, data []byte, foundGR bool) (bool, bool) {
	off := 0
	decodeFailed := false
	for off < len(data) {
		if off+2 > len(data) {
			break
		}
		code := data[off]
		capLen := int(data[off+1])
		off += 2
		if off+capLen > len(data) {
			switch code {
			case grCapCode:
				gp.reportOpenDecodeFailure(source, openDecodeKindGRCap64, "truncated received Graceful Restart capability (code 64)",
					fmt.Errorf("GR capability length %d exceeds remaining %d bytes", capLen, len(data)-off))
				decodeFailed = true
			case llgrCapCode:
				gp.reportOpenDecodeFailure(source, openDecodeKindLLGRCap71, "truncated received Long-Lived Graceful Restart capability (code 71)",
					fmt.Errorf("LLGR capability length %d exceeds remaining %d bytes", capLen, len(data)-off))
				decodeFailed = true
			}
			break
		}
		capValue := data[off : off+capLen]
		off += capLen

		switch code {
		case 64: // GR capability
			result, err := decodeGR(capValue)
			if err != nil {
				gp.reportOpenDecodeFailure(source, openDecodeKindGRCap64, "failed to decode received Graceful Restart capability (code 64)", err)
				decodeFailed = true
				continue
			}
			peerCap := grResultToPeerCap(result)
			peerCap.connectionID = source.connectionID
			gp.mu.Lock()
			st := gp.ensureStateForInstanceLocked(source.networkInstance)
			st.peerCaps[source.owner] = peerCap
			gp.mu.Unlock()
			foundGR = true
			logger().Debug("gr: stored peer GR capability",
				"network-instance", source.networkInstance,
				"peer", source,
				"restart-time", peerCap.RestartTime,
				"families", len(peerCap.Families))

		case 71: // LLGR capability
			result, err := decodeLLGR(capValue)
			if err != nil {
				gp.reportOpenDecodeFailure(source, openDecodeKindLLGRCap71, "failed to decode received Long-Lived Graceful Restart capability (code 71)", err)
				decodeFailed = true
				continue
			}
			peerCap := llgrResultToPeerCap(result)
			peerCap.connectionID = source.connectionID
			gp.mu.Lock()
			st := gp.ensureStateForInstanceLocked(source.networkInstance)
			st.peerLLGRCaps[source.owner] = peerCap
			gp.mu.Unlock()
			logger().Debug("gr: stored peer LLGR capability",
				"network-instance", source.networkInstance,
				"peer", source,
				"families", len(peerCap.Families))
		}
	}
	return foundGR, decodeFailed
}

// retainPeerFamilies supplies the prepared GR/LLGR family boundary to the RIB.
// The explicit on-down argument leaves nonretained-family withdrawals to the
// forwarding DOWN owner while the RIB prunes its existing sent inventory.
// RFC 9494 Section 4.2: "After the session goes down, and before the session is
// re-established, the stale routes for an AFI/SAFI MUST be retained."
// Retention starts before the forwarding owner handles peer-down.
//
// previous is every connection the cycle this DOWN continues already retained
// (nil for a DOWN that continues none). The RIB's answer says which of them
// still own routes, and that answer becomes the record of the earlier
// connections this cycle addresses (recordEarlierRetained).
//
// It answers false when the RIB did not apply the retention.
func (gp *grPlugin) retainPeerFamilies(source grSource, previous []grSource) bool {
	families := gp.stateManagerFor(source.networkInstance).retainedFamilies(source)
	if len(families) == 0 {
		gp.dropEarlierRetainedInInstance(source.networkInstance, source.owner)
		return true
	}
	args := make([]string, 2, 2+len(families))
	args[0] = "on-down"
	args[1] = "families"
	for _, fam := range families {
		args = append(args, fam.String())
	}
	answer, applied := gp.dispatchSourceAnswer(source, "request bgp rib source retain-routes", args...)
	gp.recordEarlierRetained(source, previous, answer, applied)
	if !gp.dispatches() {
		return true // unit test without a hook -- no RIB was asked, so none refused
	}
	return applied
}

// dropRefusedRetention ends the cycle that this DOWN of source began, because the
// RIB did not apply its retention. bgp-rr and bgp-rs would otherwise keep routes at
// their clients that no timer and no End-of-RIB removes. With the cycle gone the
// verdict of the DOWN names no family, and the DOWN is an ordinary departure.
//
// previous is every connection that the cycle continued. bgp-adj-rib-in keeps their
// rows until their cleanup event, which no timer of this plugin sends any more.
func (gp *grPlugin) dropRefusedRetention(source grSource, previous []grSource) {
	gp.stateManagerFor(source.networkInstance).endCycle(source.grPeer)
	for _, earlier := range previous {
		var subject textbuf.Buffer
		subject.Str("refused retention owner ").Uint(earlier.owner).Str(" connection ").Uint(earlier.connectionID)
		if err := gp.emitCleanup(context.Background(), earlier, nil, false, subject.String()); err != nil {
			// emitCleanup reported it, and the other connections still owe theirs.
			if !errors.Is(err, errCleanupInvalid) {
				gp.oweRemoval(grOwedRemoval{scope: grCleanupScope{source: earlier}, cleanupOnly: true})
			}
		}
	}
}

// handleStructuredState processes a structured state event.
func (gp *grPlugin) handleStructuredState(source grSource, state rpc.SessionState, reason string) {
	switch state {
	case rpc.SessionStateDown:
		// Every DOWN this handler takes ends with its verdict on the bus, an
		// empty one included, so the askers never read an earlier DOWN's.
		defer gp.emitRetention(source)
		// Peer deconfigured: release GR state + per-peer metrics, do not retain.
		if reason == rpc.ReasonPeerRemoved {
			gp.onPeerRemoved(source.grPeer)
			return
		}
		// Clear any OPEN decode failure recorded for this disconnecting connection.
		gp.clearOpenDecodeFailureForConnectionInInstance(source.networkInstance, source.owner, source.connectionID)
		normalProcedures := rpc.ReasonForbidsRetention(reason)

		gp.mu.Lock()
		if !gp.connectionCurrentLocked(source) {
			gp.mu.Unlock()
			return
		}
		st := gp.ensureStateForInstanceLocked(source.networkInstance)
		cap := st.peerCaps[source.owner]
		if cap != nil {
			if cap.connectionID != source.connectionID {
				cap = nil
			}
		}
		// RFC 9494 Section 5: "They MUST require affirmative configuration per AFI/SAFI
		// in order to enable them." Only the families both OPENs declared take part.
		llgrCap := gp.exchangedLLGRLocked(source)
		mgr := st.state
		configured := st.configuredPeers[source.owner]
		gp.mu.Unlock()

		// RFC 9494 Section 4.2: "The timers received in the Long-Lived Graceful
		// Restart Capability SHOULD be modifiable by local configuration, which may
		// impose an upper bound, a lower bound, or both on their respective values."
		// Lowered here once, so the timer, the immediate entry and the
		// long-lived-remaining bgp-rib gets all read the lowered time.
		llgrCap, lowered := llgrCap.limitedTo(gp.staleLimitsOf(source.networkInstance, configured))

		plan := mgr.onSessionDownPlan(source, cap, llgrCap, normalProcedures)
		if cap != nil && !normalProcedures {
			logLoweredStaleTimes(source, configured, lowered, &plan, mgr.retainedFamilies(source))
		}
		var previous []grSource
		if plan.preservedLLGRActive {
			previous = gp.retainedConnections(plan.prevSource)
		}
		if plan.purgeAllPrevious {
			gp.dispatchRetained(plan.prevSource, "request bgp rib source purge-stale")
		} else {
			for _, fam := range plan.purgePreviousFams {
				gp.dispatchRetained(plan.prevSource, "request bgp rib source purge-stale", "family", fam.String())
			}
		}
		if plan.activated {
			if !gp.retainPeerFamilies(source, previous) {
				gp.dropRefusedRetention(source, previous)
				return
			}
			perFamily := plan.preservedLLGRActive || (len(plan.immediateLLGRFams) > 0 && cap.RestartTime > 0)
			if perFamily {
				for _, fam := range plan.markStaleFams {
					gp.dispatchSource(source, cmdRIBSourceMarkStale, grRestartTimeLeaf, textbuf.StringUint16(cap.RestartTime), "family", fam.String())
				}
				for _, fam := range plan.immediateLLGRFams {
					gp.dispatchSource(source, cmdRIBSourceMarkStale, grRestartTimeLeaf, "0", "family", fam.String())
				}
				if plan.preservedLLGRActive {
					gp.restalePreservedLLGR(source, plan.preservedLLGRFams)
				}
			} else {
				gp.dispatchSource(source, cmdRIBSourceMarkStale, grRestartTimeLeaf, textbuf.StringUint16(cap.RestartTime))
			}
		} else {
			gp.dropEarlierRetainedInInstance(source.networkInstance, source.owner)
		}
		if plan.completeDown != nil {
			plan.completeDown()
		}

	case rpc.SessionStateUp:
		returnedAt := time.Now()
		gp.mu.Lock()
		if !gp.connectionCurrentLocked(source) {
			gp.mu.Unlock()
			return
		}
		st := gp.ensureStateForInstanceLocked(source.networkInstance)
		newCap := st.peerCaps[source.owner]
		if newCap != nil {
			if newCap.connectionID != source.connectionID {
				newCap = nil
			}
		}
		newLLGRCap := gp.exchangedLLGRLocked(source)
		mgr := st.state
		configured := st.configuredPeers[source.owner]
		gp.mu.Unlock()

		retainedSource, purged, _, completed := mgr.onSessionReestablishedComplete(source, newCap, newLLGRCap)
		gp.endStaleFamilies(retainedSource, purged, completed)
		gp.awaitEndOfRIB(mgr, source, configured, returnedAt)
	case rpc.SessionStateUnspecified, rpc.SessionStateCount:
		// These states do not change graceful-restart state.
	default:
		// The plugin state set is open; unknown states leave GR state unchanged.
	}
}

// handleEvent parses a JSON event and dispatches to the appropriate handler.
// BGP events arrive as ze-bgp JSON: {"type":"bgp","bgp":{...}}. The engine's
// retention-ended event arrives in an envelope.
func (gp *grPlugin) handleEvent(event string) error {
	if envelope, matched := retention.AcceptsEnded(event); matched {
		return gp.onRetentionEnded(envelope)
	}
	var envelope map[string]any
	decoder := json.NewDecoder(strings.NewReader(event))
	decoder.UseNumber()
	if err := decoder.Decode(&envelope); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err != nil {
			return err
		}
		return grExtraJSONValue()
	}
	payload, ok := envelope["bgp"].(map[string]any)
	if !ok {
		return nil
	}
	message, _ := payload["message"].(map[string]any)
	kind, _ := message["type"].(string)
	if kind != "open" {
		if kind != grEventState {
			if kind != "eor" {
				return nil
			}
		}
	}
	if kind == grEventState {
		if state, _ := payload["state"].(string); state == "down" {
			if reason, _ := payload["reason"].(string); reason == rpc.ReasonPeerRemoved {
				peer, err := grJSONPeer(payload)
				if err != nil {
					return err
				}
				gp.onPeerRemoved(peer)
				return nil
			}
		}
	}
	source, err := grJSONSource(payload)
	if err != nil {
		return err
	}
	switch kind {
	case "open":
		if direction, _ := message["direction"].(string); direction == rpc.DirectionSent.String() {
			gp.handleSentOpenEvent(source, payload)
			return nil
		}
		gp.handleOpenEvent(source, payload)
	case grEventState:
		named, _ := payload["peer"].(map[string]any) // grJSONSource read this object
		name, _ := named["name"].(string)
		group, _ := named["group"].(string) // absent for a peer outside a group
		gp.recordConfiguredPeer(source, name, group)
		gp.handleStateEvent(source, payload)
	case "eor":
		gp.handleEOREvent(source, payload)
	}
	return nil
}

// handleOpenEvent extracts GR (code 64) and LLGR (code 71) capabilities from
// a received OPEN message. Stores both for use when the peer's session drops or comes
// back up. An OPEN without code 64 forgets both (forgetGRCapability), so a session that
// re-establishes without the capability purges what it retained.
func (gp *grPlugin) handleOpenEvent(source grSource, payload map[string]any) {
	openObj, ok := payload["open"].(map[string]any)
	if !ok {
		return
	}

	// An OPEN with no capabilities array carries no Graceful Restart Capability: it still
	// reaches forgetGRCapability below, so the previous session's capability is not kept.
	caps, _ := openObj["capabilities"].([]any)

	var foundGR bool
	var decodeFailed bool
	// Scan all capabilities for code 64 (GR) and code 71 (LLGR)
	for _, capRaw := range caps {
		capObj, ok := capRaw.(map[string]any)
		if !ok {
			continue
		}
		code, ok := grCapabilityCode(capObj["code"])
		if !ok {
			// A capability whose code is not an octet names no capability this
			// plugin reads; it is skipped, and said so, rather than read as code 0.
			logger().Warn("bgp-gr: OPEN capability has an unreadable code, skipped",
				"code", codeDoctorBGPGRCapabilityDecode, "cap-code", capObj["code"])
			continue
		}
		hexValue, _ := capObj["value"].(string)
		if hexValue == "" {
			continue
		}

		switch int(code) {
		case 64:
			data, err := hex.DecodeString(hexValue)
			if err != nil {
				gp.reportOpenDecodeFailure(source, openDecodeKindGRCap64Hex, "invalid hex in received Graceful Restart capability (code 64)", err)
				decodeFailed = true
				continue
			}
			result, err := decodeGR(data)
			if err != nil {
				gp.reportOpenDecodeFailure(source, openDecodeKindGRCap64, "failed to decode received Graceful Restart capability (code 64)", err)
				decodeFailed = true
				continue
			}
			peerCap := grResultToPeerCap(result)
			peerCap.connectionID = source.connectionID
			gp.mu.Lock()
			st := gp.ensureStateForInstanceLocked(source.networkInstance)
			st.peerCaps[source.owner] = peerCap
			gp.mu.Unlock()
			foundGR = true
			logger().Debug("gr: stored peer GR capability",
				"network-instance", source.networkInstance,
				"peer", source,
				"restart-time", peerCap.RestartTime,
				"families", len(peerCap.Families))

		case 71:
			data, err := hex.DecodeString(hexValue)
			if err != nil {
				gp.reportOpenDecodeFailure(source, openDecodeKindLLGRCap71Hex, "invalid hex in received Long-Lived Graceful Restart capability (code 71)", err)
				decodeFailed = true
				continue
			}
			result, err := decodeLLGR(data)
			if err != nil {
				gp.reportOpenDecodeFailure(source, openDecodeKindLLGRCap71, "failed to decode received Long-Lived Graceful Restart capability (code 71)", err)
				decodeFailed = true
				continue
			}
			peerCap := llgrResultToPeerCap(result)
			peerCap.connectionID = source.connectionID
			gp.mu.Lock()
			st := gp.ensureStateForInstanceLocked(source.networkInstance)
			st.peerLLGRCaps[source.owner] = peerCap
			gp.mu.Unlock()
			logger().Debug("gr: stored peer LLGR capability",
				"network-instance", source.networkInstance,
				"peer", source,
				"families", len(peerCap.Families))
		}
	}

	if !decodeFailed {
		gp.clearOpenDecodeFailureInInstance(source.networkInstance, source.owner)
	}

	// RFC 4724 Section 4.2, RFC 9494 Section 4.5.
	if !foundGR {
		gp.forgetGRCapability(source)
	}
}

// handleNegotiatedOnlyDown takes the down of a connection whose session never came
// up. Only a session that came up has routes to retain, so this one gets no cycle.
// The cycle an earlier connection left goes on with its timers, because the
// session is not re-established. The engine states the fact. This plugin cannot tell it from the
// up it did not hear: update-delay also holds back the up of a session that
// delivers routes.
//
// RFC 4724 Section 4.2: "When the Receiving Speaker detects termination of the TCP
// session for a BGP session with a peer that has advertised the Graceful Restart
// Capability, it MUST retain the routes received from the peer for all the address
// families that were previously received in the Graceful Restart Capability and
// MUST mark them as stale routing information."
// RFC 9494 Section 4.2: "After the session goes down, and before the session is
// re-established, the stale routes for an AFI/SAFI MUST be retained."
func (gp *grPlugin) handleNegotiatedOnlyDown(source grSource) {
	gp.clearOpenDecodeFailureForConnectionInInstance(source.networkInstance, source.owner, source.connectionID)
	gp.emitRetention(source)
}

// handleStateEvent processes peer up/down state changes.
// RFC 4724 Section 4.2:
//   - Any close rpc.ReasonForbidsRetention allows, for a GR-capable peer →
//     retain → mark-stale, preceded by purge-stale only for a previous retained cycle
//   - A close it forbids (rpc.ReasonNotification, rpc.ReasonAdjRIBInInvalid)
//     → standard BGP (no retention)
//   - The session never came up (negotiated-only) → handleNegotiatedOnlyDown
//   - Peer reconnects → validate new GR cap, purge non-forwarding families, and wait
//     end-of-rib-wait at most for the End-of-RIB of the others (awaitEndOfRIB)
func (gp *grPlugin) handleStateEvent(source grSource, payload map[string]any) {
	state, _ := payload["state"].(string)
	reason, _ := payload["reason"].(string)
	switch state {
	case "up":
		gp.handleStructuredState(source, rpc.SessionStateUp, reason)
	case "down":
		if negotiatedOnly, _ := payload["negotiated-only"].(bool); negotiatedOnly {
			gp.handleNegotiatedOnlyDown(source)
			return
		}
		gp.handleStructuredState(source, rpc.SessionStateDown, reason)
	}
}

// handleEOREvent processes End-of-RIB markers.
// RFC 4724 Section 4.2: On EOR receipt, remove stale routes for that family.
func (gp *grPlugin) handleEOREvent(source grSource, payload map[string]any) {
	eorObj, ok := payload["eor"].(map[string]any)
	if !ok {
		return
	}

	famStr, _ := eorObj["family"].(string)
	if famStr == "" {
		return
	}
	fam, ok := family.LookupFamily(famStr)
	if !ok {
		logger().Debug("gr: EOR for unregistered family", "peer", source, "family", famStr)
		return
	}

	retainedSource, shouldPurge, completed := gp.stateManagerFor(source.networkInstance).onEORReceivedComplete(source, fam)
	// RFC 4724: purge only stale routes for this family (selective, not
	// nuclear), from every connection the retained cycle holds.
	var purged []family.Family
	if shouldPurge {
		purged = append(purged, fam)
		logger().Debug("gr: EOR received, purging stale routes", "peer", source, "family", famStr)
	}
	// RFC 4724 Section 4.2: once every retained family has completed End-of-RIB,
	// the retained original cycle is released so bgp-rib clears its gr-state,
	// safety timer, and retainedPeers entry.
	gp.endStaleFamilies(retainedSource, purged, completed)
}

// onTimerExpired is called when a peer's restart timer fires.
// RFC 4724 Section 4.2: delete all stale routes from the peer.
func (gp *grPlugin) onTimerExpired(source grSource) {
	if m := grMetricsPtr.Load(); m != nil {
		m.timerExpired.With(source.peer(), metricInstanceLabel(source.networkInstance)).Inc()
	}
	gp.releaseRoutes(source)
}

// releaseRoutes tells bgp-rib to release (delete) retained routes for a peer.
// Also prunes the cached peer capabilities since GR/LLGR is fully complete.
func (gp *grPlugin) releaseRoutes(source grSource) {
	gp.dispatchRetained(source, "request bgp rib source release-routes")
	gp.forgetEarlierRetained(source)
	gp.forgetConnectionCapabilities(source)
}

// forgetConnectionCapabilities prunes what the OPENs of source's own connection
// stored. A successor's OPEN can already be stored under the same owner, and
// ending the original connection's cycle MUST NOT erase it. Safe for concurrent
// use.
func (gp *grPlugin) forgetConnectionCapabilities(source grSource) {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	st := gp.stateForInstanceLocked(source.networkInstance)
	if st == nil {
		return
	}
	if cap := st.peerCaps[source.owner]; cap != nil {
		if cap.connectionID == source.connectionID {
			delete(st.peerCaps, source.owner)
		}
	}
	if cap := st.peerLLGRCaps[source.owner]; cap != nil {
		if cap.connectionID == source.connectionID {
			delete(st.peerLLGRCaps, source.owner)
		}
	}
	if sent, ok := st.sentLLGRFamilies[source.owner]; ok {
		if sent.source.connectionID == source.connectionID {
			delete(st.sentLLGRFamilies, source.owner)
		}
	}
}

// emitRetention emits the bgp-gr/retention verdict for the DOWN of source
// that the caller has just handled: the families whose routes this DOWN
// retains, read after every transition the DOWN made (GR entry, immediate LLGR
// entry). The engine delivers the DOWN to bgp-rr and bgp-rs only after this
// handler returns, and each process's deliveries are FIFO, so the verdict
// reaches them first; they decide the DOWN from it (retention.Ledger.Take).
// Emission stays global: peer receive grants belong to bgp/state, not this
// namespace. Each recipient's ledger admits only its own UP-to-DOWN lifetimes,
// so unrelated peers and late verdicts cannot create records.
//
// RFC 4724 Section 4.2: "the Receiving Speaker MUST retain the routes
// received from the peer for all the address families that were previously
// received in the Graceful Restart Capability and MUST mark them as stale
// routing information." The forwarding owners hold copies of those routes,
// so they are told which families to keep rather than send a departure for.
func (gp *grPlugin) emitRetention(source grSource) {
	payload, err := retention.Encode(source.owner, source.connectionID, source.peer(), gp.stateManagerFor(source.networkInstance).retainedFamilies(source))
	if err != nil {
		gp.reportRetentionNotSent(source, "not encoded", err)
		return
	}
	if gp.emitHook != nil {
		gp.emitHook(payload)
		return
	}
	if gp.sdk == nil {
		return // unit test without a hook -- no SDK available
	}
	if _, err := gp.sdk.EmitEventInInstance(context.Background(), source.networkInstance, retention.Namespace, retention.EventType, "", "", payload); err != nil {
		gp.reportRetentionNotSent(source, "not emitted", err)
	}
}

// dispatchSource sends one command for the connection of source. A removal that a
// plugin refused, at the cleanup or bgp-rib at the command, is recorded and repeated
// until it is done (owed_removals.go).
func (gp *grPlugin) dispatchSource(source grSource, command string, tail ...string) {
	if !gp.dispatches() {
		return
	}
	scope, removes, err := gp.prepareValidationCleanup(source, command, tail)
	if err != nil {
		if !errors.Is(err, errCleanupInvalid) {
			gp.oweRemoval(grOwedRemoval{scope: scope})
		}
		return
	}
	_, err = gp.reportedSourceCommand(source, command, tail)
	if !removes {
		return
	}
	if removalUndone(err) {
		gp.oweRemoval(grOwedRemoval{scope: scope})
		return
	}
	gp.forgetRemovals(scope)
}

// dispatchSourceAnswer is dispatchSource for a caller that needs the answer. It answers
// false when a plugin refused the cleanup or bgp-rib the command. The caller owns what
// follows: nothing is repeated.
func (gp *grPlugin) dispatchSourceAnswer(source grSource, command string, tail ...string) (json.RawMessage, bool) {
	if !gp.dispatches() {
		return nil, false
	}
	if _, _, err := gp.prepareValidationCleanup(source, command, tail); err != nil {
		return nil, false
	}
	answer, err := gp.reportedSourceCommand(source, command, tail)
	// refuse-by-default: guards retainPeerFamilies -- false drops the retention that bgp-rib refused, and the refusal was reported
	if err != nil {
		return nil, false
	}
	return answer, true
}

// reportedSourceCommand is sendSourceCommand, and reports a failure to the operator.
func (gp *grPlugin) reportedSourceCommand(source grSource, command string, tail []string) (json.RawMessage, error) {
	answer, err := gp.sendSourceCommand(context.Background(), source, command, tail)
	if err != nil {
		gp.reportRIBCommandFailed(source.peer(), command, sourceCommandArgs(source, tail), err)
	}
	return answer, err
}

// sendSourceCommand sends one command for the connection of source to bgp-rib. The
// cleanup of a removal MUST be complete first. The caller MUST report the error, or log
// it when it was reported before.
func (gp *grPlugin) sendSourceCommand(ctx context.Context, source grSource, command string, tail []string) (json.RawMessage, error) {
	return gp.runCommandInInstance(ctx, source.networkInstance, command, sourceCommandArgs(source, tail))
}

func sourceCommandArgs(source grSource, tail []string) []string {
	args := make([]string, 0, 4+len(tail))
	args = append(args, "owner", textbuf.StringUint(source.owner), "connection", textbuf.StringUint(source.connectionID))
	return append(args, tail...)
}

func (gp *grPlugin) dispatches() bool {
	if gp.sdk != nil {
		return true
	}
	if gp.dispatchHook != nil {
		return true
	}
	return gp.answerHook != nil
}

func (gp *grPlugin) dispatchCommandInInstance(networkInstance, peer, command string, args ...string) bool {
	if !gp.dispatches() {
		return false // No production command was applied without an SDK.
	}
	// refuse-by-default: guards readvertiseLLGR -- false says that the command was not applied, and the refusal is reported here
	if _, err := gp.runCommandInInstance(context.Background(), networkInstance, command, args); err != nil {
		gp.reportRIBCommandFailed(peer, command, args, err)
		return false
	}
	return true
}

// runCommandInInstance runs one command and answers why it was not applied. The plugin
// MUST have an SDK or a test hook (dispatches), and the caller MUST report the error.
func (gp *grPlugin) runCommandInInstance(ctx context.Context, networkInstance, command string, args []string) (json.RawMessage, error) {
	if gp.dispatchHook != nil {
		gp.dispatchHook(command, args...)
		return nil, nil
	}
	if gp.answerHook != nil {
		return gp.answerHook(command, args...), nil
	}
	status, answer, err := gp.sdk.DispatchCommandArgsInInstance(ctx, networkInstance, command, args, "")
	if err != nil {
		return nil, err
	}
	if status != "done" {
		return nil, fmt.Errorf("%w (status=%s)", errGRSourceCommandRefused, status)
	}
	logger().Debug("gr: dispatch ok", "network-instance", networkInstance, "command", command, "args", args, "status", status)
	return answer, nil
}

// grResultToPeerCap converts a decoded GR wire result to the state machine's
// capability representation, packing AFI/SAFI numbers into family.Family.
func grResultToPeerCap(r *grResult) *grPeerCap {
	cap := &grPeerCap{
		RestartTime: r.RestartTime,
		Families:    make([]grCapFamily, 0, len(r.Families)),
	}
	for _, f := range r.Families {
		cap.Families = append(cap.Families, grCapFamily{
			Family:       family.Family{AFI: family.AFI(f.AFI), SAFI: family.SAFI(f.SAFI)},
			ForwardState: f.ForwardState,
		})
	}
	return cap
}

// RunCLIDecode decodes hex capability data directly from CLI arguments.
// This is for human use: `ze plugin gr --capa <hex>` or with `--text`.
// Auto-detects GR (code 64) vs LLGR (code 71) based on wire format structure:
//   - GR: 2-byte header + 4-byte tuples -> (len-2) % 4 == 0 and len >= 2
//   - LLGR: 7-byte tuples only -> len % 7 == 0 and len >= 7
//
// Returns exit code (0 = success, 1 = error).
func RunCLIDecode(hexData string, textOutput bool, stdout, stderr io.Writer) int {
	data, err := hex.DecodeString(hexData)
	if err != nil {
		_ = writeOut(stderr, textbuf.New().Str("error: invalid hex: ").Err(err).Byte('\n').String())
		return 1
	}

	n := len(data)
	looksLikeGR := n >= 2 && (n-2)%4 == 0
	looksLikeLLGR := n >= 7 && n%7 == 0

	// If only LLGR structure matches, decode as LLGR directly
	if looksLikeLLGR && !looksLikeGR {
		return runCLIDecodeLLGR(hexData, textOutput, stdout, stderr)
	}

	// If only GR or both structures match, try GR; fall back to LLGR on failure
	exitCode := runCLIDecodeGR(hexData, textOutput, stdout, stderr)
	if exitCode == 0 {
		return 0
	}
	return runCLIDecodeLLGR(hexData, textOutput, stdout, stderr)
}

// runCLIDecodeCap decodes a capability payload from CLI hex arguments and
// writes text or JSON output to stdout, returning exit code 1 on any error.
func runCLIDecodeCap[T any](hexData string, textOutput bool, decode func([]byte) (T, error), formatText func(T) string, stdout, stderr io.Writer) int {
	data, err := hex.DecodeString(hexData)
	if err != nil {
		_ = writeOut(stderr, textbuf.New().Str("error: invalid hex: ").Err(err).Byte('\n').String())
		return 1
	}

	result, err := decode(data)
	if err != nil {
		_ = writeOut(stderr, textbuf.New().Str("error: ").Err(err).Byte('\n').String())
		return 1
	}

	var out string
	if textOutput {
		out = formatText(result) + "\n"
	} else {
		jsonBytes, jsonErr := json.Marshal(result)
		if jsonErr != nil {
			_ = writeOut(stderr, textbuf.New().Str("error: JSON encoding: ").Err(jsonErr).Byte('\n').String())
			return 1
		}
		out = string(jsonBytes) + "\n"
	}
	if err := writeOut(stdout, out); err != nil {
		_ = writeOut(stderr, textbuf.New().Str("error: write output: ").Err(err).Byte('\n').String())
		return 1
	}
	return 0
}

// runCLIDecodeGR decodes GR capability (code 64) hex from CLI arguments.
func runCLIDecodeGR(hexData string, textOutput bool, stdout, stderr io.Writer) int {
	return runCLIDecodeCap(hexData, textOutput, decodeGR, formatGRText, stdout, stderr)
}

// grFamily represents an AFI/SAFI entry in GR capability.
type grFamily struct {
	AFI          uint16 `json:"afi"`
	SAFI         uint8  `json:"safi"`
	ForwardState bool   `json:"forward-state"`
}

// grResult represents decoded GR capability.
type grResult struct {
	Name         string     `json:"name"`
	RestartFlags uint8      `json:"restart-flags"`
	RestartTime  uint16     `json:"restart-time"`
	Restarting   bool       `json:"restarting"`
	Notification bool       `json:"notification"`
	Families     []grFamily `json:"families,omitempty"`
}

// decodeGR decodes GR capability wire bytes.
// RFC 4724 Section 3: Wire format is:
//   - Restart Flags (4 bits) + Restart Time (12 bits) = 2 bytes
//   - Per-family: AFI (2 bytes) + SAFI (1 byte) + Flags (1 byte)
func decodeGR(data []byte) (*grResult, error) {
	if len(data) < 2 {
		return nil, fmt.Errorf("GR capability too short: need 2 bytes, got %d", len(data))
	}

	// First 2 bytes: flags (4 bits) + restart-time (12 bits)
	flags := (data[0] >> 4) & 0x0F
	restartTime := (uint16(data[0]&0x0F) << 8) | uint16(data[1])

	result := &grResult{
		Name:         grConfigName,
		RestartFlags: flags,
		RestartTime:  restartTime,
		Restarting:   (flags & 0x08) != 0, // R-bit (RFC 4724)
		Notification: (flags & 0x04) != 0, // N-bit (RFC 8538)
	}

	// Parse AFI/SAFI tuples (4 bytes each)
	remaining := data[2:]
	for len(remaining) >= 4 {
		afi := (uint16(remaining[0]) << 8) | uint16(remaining[1])
		safi := remaining[2]
		famFlags := remaining[3]

		result.Families = append(result.Families, grFamily{
			AFI:          afi,
			SAFI:         safi,
			ForwardState: (famFlags & 0x80) != 0, // F-bit
		})
		remaining = remaining[4:]
	}

	return result, nil
}

// formatGRText formats GR capability as human-readable text.
func formatGRText(r *grResult) string {
	var sb textbuf.Buffer
	fmt.Fprintf(&sb, "%-20s restart-time=%d", grConfigName, r.RestartTime) //nolint:errcheck // buffer output
	if r.Restarting {
		sb.Str(" restarting")
	}
	if r.Notification {
		sb.Str(" notification")
	}
	for _, f := range r.Families {
		fmt.Fprintf(&sb, " afi=%d/safi=%d", f.AFI, f.SAFI) //nolint:errcheck // buffer output
		if f.ForwardState {
			sb.Str("(F)")
		}
	}
	return sb.String()
}

// GetYANG returns the embedded YANG for the GR plugin.
func GetYANG() string {
	return yang.ZeGracefulRestart.SourceText()
}

// reportOpenDecodeFailure records the last unreadable GR/LLGR OPEN capability
// for runtime doctor checks (AC-50) and emits a rate-limited WARN and
// report-bus error event under codeDoctorBGPGRCapabilityDecode.
// Callers MUST NOT hold gp.mu.
func (gp *grPlugin) reportOpenDecodeFailure(source grSource, kind, detail string, err error) {
	gp.recordOpenDecodeFailure(source, kind, detail, err)
	if !gp.shouldWarnOpenDecodeInInstance(source.networkInstance, source.owner, kind, time.Now()) {
		return
	}
	peer := source.peer()
	fix := fixShowBGPPeerDetailInInstance(source.networkInstance, peer)
	var msgBuf textbuf.Buffer
	msgBuf.Str("gr: ")
	if source.networkInstance != "" {
		msgBuf.Str("network instance ").Str(source.networkInstance).Byte(' ')
	}
	msg := fitReportText(
		msgBuf.Str(detail).Str(" for peer ").Str(peer).Str(": ").Err(err).Str("; undecodable capability ignored for this OPEN").String(),
		rpc.ReportMessageMax,
	)
	var subjBuf textbuf.Buffer
	if source.networkInstance != "" {
		subjBuf.Str(source.networkInstance).Byte('/')
	}
	subject := fitReportText(subjBuf.Str(peer).Byte('/').Str(kind).String(), rpc.ReportSubjectMax)
	reportErr := gp.issues.RaiseError(codeDoctorBGPGRCapabilityDecode, subject, msg, fix, func(cbErr error) {
		logger().Warn("gr: failed to report OPEN capability decode error to daemon",
			"code", codeDoctorBGPGRCapabilityDecode,
			"fix", fix,
			"network-instance", source.networkInstance,
			"peer", peer,
			"peer-owner", source.owner,
			"kind", kind,
			"error", cbErr)
	})
	logger().Warn(msg,
		"code", codeDoctorBGPGRCapabilityDecode,
		"fix", fix,
		"network-instance", source.networkInstance,
		"peer", peer,
		"peer-owner", source.owner,
		"kind", kind,
		"error", err,
		issuequeue.Outcome(reportErr))
}

func fitReportText(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	const suffix = "..."
	if maxBytes <= len(suffix) {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	cut := maxBytes - len(suffix)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + suffix
}

// shouldWarnOpenDecodeInInstance enforces a 1-minute per-(owner, kind) warn window
// for network instance inst, inside a bounded openDecodeWarnMax-entry map. Callers
// MUST NOT hold gp.mu.
func (gp *grPlugin) shouldWarnOpenDecodeInInstance(inst string, owner uint64, kind string, now time.Time) bool {
	key := openDecodeWarnKey{owner: owner, kind: kind}
	gp.mu.Lock()
	defer gp.mu.Unlock()
	st := gp.ensureStateForInstanceLocked(inst)
	if st.openDecodeWarned == nil {
		st.openDecodeWarned = make(map[openDecodeWarnKey]time.Time)
	}
	if last, ok := st.openDecodeWarned[key]; ok {
		if now.Sub(last) < openDecodeWarnWindow {
			return false
		}
	}
	if _, exists := st.openDecodeWarned[key]; !exists {
		if len(st.openDecodeWarned) >= openDecodeWarnMax {
			for k, t := range st.openDecodeWarned {
				if now.Sub(t) >= openDecodeWarnWindow {
					delete(st.openDecodeWarned, k)
				}
			}
		}
		if len(st.openDecodeWarned) >= openDecodeWarnMax {
			var oldestKey openDecodeWarnKey
			var oldestTime time.Time
			first := true
			for k, t := range st.openDecodeWarned {
				if first {
					oldestKey, oldestTime, first = k, t, false
				} else if t.Before(oldestTime) {
					oldestKey, oldestTime = k, t
				}
			}
			delete(st.openDecodeWarned, oldestKey)
		}
	}
	st.openDecodeWarned[key] = now
	return true
}

// writeOut writes a string to the output writer and returns any write error.
func writeOut(w io.Writer, s string) error {
	_, err := io.WriteString(w, s)
	return err
}

// Decode format constants used by RunDecodeMode and helpers.
const (
	decodeFormatJSON = "json"
	decodeFormatText = "text"
)

// RunDecodeMode runs the plugin in decode mode for ze bgp decode.
// Handles capability code 64 (GR, RFC 4724) and code 71 (LLGR, RFC 9494).
func RunDecodeMode(input io.Reader, output io.Writer) int {
	writeUnknown := func() error { return writeOut(output, "decoded unknown\n") }
	writeJSON := func(j []byte) error { return writeOut(output, "decoded json "+string(j)+"\n") }
	writeText := func(t string) error { return writeOut(output, "decoded text "+t+"\n") }

	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}

		parts := strings.Fields(line)
		if len(parts) < 4 || parts[0] != "decode" {
			if err := writeUnknown(); err != nil {
				return 1
			}
			continue
		}

		format := decodeFormatJSON
		capIdx := 1
		if parts[1] == decodeFormatJSON || parts[1] == decodeFormatText {
			format = parts[1]
			capIdx = 2
			if len(parts) < 5 {
				if err := writeUnknown(); err != nil {
					return 1
				}
				continue
			}
		}

		if parts[capIdx] != "capability" {
			if err := writeUnknown(); err != nil {
				return 1
			}
			continue
		}

		capCode := parts[capIdx+1]
		if capCode != "64" && capCode != "71" {
			if err := writeUnknown(); err != nil {
				return 1
			}
			continue
		}

		hexData := parts[capIdx+2]
		if capCode == "64" {
			if err := decodeGRMode(format, hexData, writeJSON, writeText, writeUnknown); err != nil {
				return 1
			}
		} else {
			if err := decodeLLGRMode(format, hexData, writeJSON, writeText, writeUnknown); err != nil {
				return 1
			}
		}
	}
	// bufio.Scanner reports a read failure and an over-long line through Err(),
	// never through Scan(). Without this the caller sees a clean, complete decode.
	if err := scanner.Err(); err != nil {
		var eb textbuf.Buffer
		_ = writeOut(output, eb.Str("decoded error ").Err(err).Byte('\n').String())
		return 1
	}
	return 0
}

// decodeGRMode handles "decode capability 64 <hex>" in decode mode.
func decodeGRMode(format, hexData string, writeJSON func([]byte) error, writeText func(string) error, writeUnknown func() error) error {
	data, err := hex.DecodeString(hexData)
	if err != nil {
		return writeUnknown()
	}

	result, decErr := decodeGR(data)
	if decErr != nil {
		return writeUnknown()
	}

	if format == decodeFormatText {
		return writeText(formatGRText(result))
	}
	jsonBytes, jsonErr := json.Marshal(result)
	if jsonErr != nil {
		return writeUnknown()
	}
	return writeJSON(jsonBytes)
}
