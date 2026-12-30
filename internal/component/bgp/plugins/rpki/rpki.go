// Design: docs/architecture/plugin/rib-storage-design.md — RPKI origin validation plugin
// Detail: rpki_config.go — config parsing from OnConfigure JSON
// Detail: rtr_pdu.go — RTR PDU wire format types and parsing
// Detail: rtr_session.go — RTR session lifecycle management
// Detail: roa_cache.go — ROA cache VRP storage and covering-prefix lookup
// Detail: validate.go — RFC 6811 origin validation algorithm
// Detail: emit.go — RPKI validation event JSON building
package rpki

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/asn"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"

	"github.com/ze-software/ze/internal/core/textbuf"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/network"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	configRootBGP   = "bgp"
	configRootPKI   = "pki"
	commandShowRPKI = "show bgp rpki"
	pipeOpSummary   = "summary"
	pipeArgNone     = "none"
	shapeTab        = "tab"
	columnAddress   = "address"
	columnState     = "state"

	// subjectPeer names a peer to the operator, beside "group" for a template.
	subjectPeer = "peer"

	// leafTrue is how the config framework spells a YANG boolean true.
	leafTrue = "true"

	rpkiKeyRoot        = "rpki"
	rpkiKeyAction      = "action"
	rpkiActionInvalid  = "invalid"
	rpkiActionNotFound = "not-found"
	rpkiActionUnknown  = "unknown"
)

// rpkiMetrics holds Prometheus metrics for the RPKI plugin.
type rpkiMetrics struct {
	vrpsCached         metrics.Gauge      // VRPs currently in ROA cache
	sessionsActive     metrics.Gauge      // active RTR sessions
	validationOutcomes metrics.CounterVec // origin validation results (labels: result, network_instance)
	aspaOutcomes       metrics.CounterVec // ASPA path verification results (labels: result, network_instance)
	updatesRefused     metrics.CounterVec // UPDATEs refused before validation (labels: reason, network_instance)
}

// rpkiMetricsPtr stores RPKI metrics, set by SetMetricsRegistry.
var rpkiMetricsPtr atomic.Pointer[rpkiMetrics]

// SetMetricsRegistry creates RPKI metrics from the given registry.
// Called via ConfigureMetrics callback before RunEngine.
func SetMetricsRegistry(reg metrics.Registry) {
	m := &rpkiMetrics{
		vrpsCached:         reg.Gauge("ze_rpki_vrps_cached", "VRPs currently in ROA cache."),
		sessionsActive:     reg.Gauge("ze_rpki_sessions_active", "Active RTR cache sessions."),
		validationOutcomes: reg.CounterVec("ze_rpki_validation_outcomes_total", "RPKI origin validation outcomes.", []string{"result", metricLabelNetworkInstance}),
		aspaOutcomes:       reg.CounterVec("ze_rpki_aspa_outcomes_total", "ASPA path verification outcomes.", []string{"result", metricLabelNetworkInstance}),
		updatesRefused:     reg.CounterVec("ze_rpki_updates_refused_total", "RPKI UPDATEs refused before validation.", []string{"reason", metricLabelNetworkInstance}),
	}
	rpkiMetricsPtr.Store(m)
	rpkiPanics().guard.SetMetricsRegistry(reg)
}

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

const (
	statusDone                 = "done"
	statusError                = "error"
	metricLabelNetworkInstance = "network_instance"
)

// validationRequest is a pending validation decision to be processed by the worker.
type validationRequest struct {
	networkInstance string
	source          rpkiSource
	peerName        string
	peerAddr        string
	// peerGroup is the name of the group the source session belongs to, empty for a
	// standalone peer. It is carried because a session created from a listen-range
	// group has an address the config document never mentions, so the group's name
	// is the only key its stated actions can be found under.
	peerGroup  string
	family     string
	prefix     string
	pathID     uint32
	msgID      uint64
	state      uint8 // origin validation state
	aspaState  uint8 // ASPA path verification state
	originAS   uint32
	blackhole  bool   // the announcement carried the RFC 7999 BLACKHOLE community
	generation uint64 // configuration generation that produced this verdict
}

// aspaOverridesAccept returns true if ASPA policy demands rejecting a route
// that origin validation would otherwise accept.
func aspaOverridesAccept(aspaState, invalidAction, unknownAction uint8) bool {
	switch aspaState {
	case ASPAInvalid:
		return invalidAction == ASPAPolicyReject
	case ASPAUnknown:
		return unknownAction == ASPAPolicyReject
	}
	return false
}

// rPKIPlugin implements the bgp-rpki plugin.
// It manages one router-global RTR session group, one shared ROA cache, and one
// shared ASPA cache across all network instances, while isolating per-instance
// trackers, per-peer actions, delivered-update watermarks, and retention verdicts
// in instances.
type rPKIPlugin struct {
	// Embedded default-instance state ("") so default-instance lookups and
	// zero-value test structs map directly to instances[""].
	rpkiInstanceState
	instancesMu sync.RWMutex
	instances   map[string]*rpkiInstanceState

	plugin            *sdk.Plugin
	issues            *issuequeue.Queue
	cache             *ROACache
	aspaCache         *aSPACache
	dataLease         *rtrDataLease
	aspaEnabled       atomic.Bool
	aspaInvalidAction atomic.Uint32
	aspaUnknownAction atomic.Uint32
	// originInvalidAction is the RFC 6811 operator-configured action for the Invalid state
	// (ASPAPolicyReject/LogOnly/Accept); only Reject excludes the route (RFC 6811 Section 2/3).
	originInvalidAction atomic.Uint32
	// originNotFoundAction is the operator-configured action for the NotFound state.
	// Reject excludes the route; LogOnly keeps it with a warning; Accept keeps it silently.
	originNotFoundAction atomic.Uint32
	mu                   sync.RWMutex

	// Serialize route registration with cache-change callbacks: a notification
	// must not run between the initial verdict and registration of its route.
	validationMu sync.Mutex
	// dispatchMu joins in-flight decisions before policy or source cleanup.
	// Cleanup takes validationMu first; the worker never takes validationMu.
	// validationDispatchHook is immutable after worker start and nil in production.
	// Tests hold the actual copied batch before dispatch admission.
	validationDispatchHook func()
	dispatchMu             sync.Mutex
	validationGeneration   atomic.Uint64
	// sessions holds the RTR sessions of the current config generation, most preferred
	// first. startSessions is the only writer; a status snapshot reads it under mu.
	sessions []*RTRSession

	// groupStopCh stops the cache group that polls those sessions, and is nil while no
	// generation is running. A config reload calls startSessions again, and two groups
	// over one ROA cache would each replace the other's set at every poll, so
	// stopSessions closes this channel and waits before the next generation starts.
	groupStopCh   chan struct{}
	vrfFollowStop func()

	// Optional overrides for deterministic VRF device follower and dial tests.
	links     func() (map[string]int, error)
	clock     clock.Clock
	vrfDialFn func(context.Context, *network.RealDialer, string) (net.Conn, error)

	// sessionWg tracks the cache group goroutine for clean shutdown.
	sessionWg sync.WaitGroup

	// validateCh receives validation decisions for async dispatch.
	// The worker goroutine drains this channel and issues DispatchCommand calls,
	// preventing blocking the SDK event callback goroutine.
	validateCh chan validationRequest

	// stopCh signals all background goroutines to stop.
	stopCh   chan struct{}
	stopOnce sync.Once

	// active is true when at least one cache server is CONFIGURED. It says that RPKI is in
	// play, which is what the per-prefix work in handleEvent/handleStructuredUpdate and the
	// adj-rib-in validation gate need to know before any data can have arrived.
	//
	// It does NOT say that validation has usable data: no VRP need have arrived, and a cache
	// whose PDUs ze mis-decodes keeps it true forever. Whether a cache server has ever
	// completed a sync is per-session state (RTRSession.synced), reported by syncedSessions.
	active atomic.Bool

	// originValidatorInstalled tracks whether this plugin instance published an
	// origin validator to ribpolicy, so teardown clears only what this run set.
	originValidatorInstalled atomic.Bool
}

// commandDecls names the commands this plugin serves and states what each
// answer holds, so the engine publishes the operators a command supports and
// refuses the ones it cannot before the command is dispatched
// (pkg/plugin/rpc/types.go, CommandDecl).
//
// `show bgp rpki` is the single lazy structured tree for RPKI origin
// validation, ASPA, and RTR cache servers. Bare invocation omits the VRP and
// ASPA tables (`| roas`, `| aspas`, `| recursive` materialize them lazily).
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:     commandShowRPKI,
			Instance: true,
			Shape:    shapeTab,
			Columns: []string{
				columnAddress, "port", "preference", columnState, "synced", "version",
				"session-id", "serial", "refresh-interval", "retry-interval",
				"expire-interval",
			},
			AddressFields: []string{columnAddress},
			// One word after the command is a prefix: `show bgp rpki
			// 192.0.2.0/24` answers as `show bgp rpki | limit prefix 192.0.2.0/24`.
			DefaultSelector: limitKeyPrefix,
			Examples: []sdk.CommandExampleDecl{
				{Command: "show bgp rpki", Summary: "Show RPKI validation overview and RTR cache servers"},
				{Command: "show bgp rpki | status", Summary: "Show RPKI health and cache session rollups"},
				{Command: "show bgp rpki | summary", Summary: "Show concise RPKI validation counters"},
				{Command: "show bgp rpki | cache", Summary: "Show RTR cache server sessions with protocol timers"},
				{Command: "show bgp rpki | roas | limit prefix 192.0.2.0/24", Summary: "Show covering ROAs for a prefix"},
				{Command: "show bgp rpki | aspas | limit asn 65001", Summary: "Show ASPA providers for a customer ASN"},
			},
		},
		{Name: "request bgp rpki validate", Instance: true},
	}
}

// pipeDecls declares the pipe operations and aliases this plugin owns on
// `show bgp rpki` (pkg/plugin/rpc/types.go, PipeDecl).
//
// It has two readers and MUST stay one function, the same rule commandDecls
// carries. init() puts it on the registry.Registration, which anything linking
// the composition root reads without starting an engine, and the runner sends
// it in the Stage 1 registration message, which a running daemon reads.
func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{
		{
			Command:     commandShowRPKI,
			Name:        pipeOpStatus,
			Description: "Show RPKI health, cache session status, and effective actions",
			Argument:    pipeArgNone,
		},
		{
			Command:     commandShowRPKI,
			Name:        pipeOpSummary,
			Description: "The validation counters, without the cache server rows",
			Argument:    pipeArgNone,
		},
		{
			Command:     commandShowRPKI,
			Name:        pipeOpLimit,
			Description: "Narrow ROA or ASPA entries by prefix or ASN",
			Argument:    "text",
			Keys:        []string{limitKeyPrefix, limitKeyASN},
			// The dispatcher judges each value by its kind before the command
			// runs and hands the handler the canonical value (parseRPKILimits).
			KeyValues: []rpc.KeyValueDecl{
				{Key: limitKeyPrefix, Kind: valueKindIPPrefix},
				{Key: limitKeyASN, Kind: valueKindASNumber},
			},
		},
		{
			Command:     commandShowRPKI,
			Name:        pipeOpGet,
			Description: "Extract a nested branch or lazy ROA/ASPA table",
			Argument:    "text",
		},
		{
			Command:     commandShowRPKI,
			Name:        pipeOpDepth,
			Description: "Expand nested structures up to depth N",
			Argument:    "count",
		},
		{
			Command:     commandShowRPKI,
			Name:        pipeOpRecursive,
			Description: "Expand all nested structures including lazy ROA and ASPA tables",
			Argument:    pipeArgNone,
		},
		{
			Command:     commandShowRPKI,
			Name:        pipeOpCache,
			Description: "Show RTR cache server sessions with protocol details",
			Expansion:   "get " + branchCacheServers,
		},
		{
			Command:     commandShowRPKI,
			Name:        pipeOpROAs,
			Description: "Materialize ROA table entries (narrow with | limit prefix or | limit asn)",
			Expansion:   "get " + branchROAs,
		},
		{
			Command:     commandShowRPKI,
			Name:        pipeOpASPAs,
			Description: "Materialize ASPA records (narrow with | limit asn)",
			Expansion:   "get " + branchASPAs,
		},
	}
}

// closeStopCh closes stopCh once. Safe for concurrent use.
func (rp *rPKIPlugin) closeStopCh() {
	rp.stopOnce.Do(func() {
		close(rp.stopCh)
	})
}

// runRPKIPlugin runs the bgp-rpki plugin using the SDK RPC protocol.
func runRPKIPlugin(conn net.Conn) int {
	logger().Debug("bgp-rpki plugin starting")

	p := sdk.NewWithConn("bgp-rpki", conn)
	defer func() { _ = p.Close() }()

	cache := newROACache()

	rp := &rPKIPlugin{
		plugin:     p,
		cache:      cache,
		aspaCache:  newASPACache(),
		validateCh: make(chan validationRequest, 4096),
		stopCh:     make(chan struct{}),
	}
	rp.ensureInstanceState("")

	var (
		initialized bool
		issues      *issuequeue.Queue
		workerWg    sync.WaitGroup
	)
	defer func() {
		if !initialized {
			return
		}
		rp.closeStopCh()
		// The cache group runs on its own generation channel, which rp.stopCh does not
		// reach, so the group is stopped and waited for by name.
		rp.stopSessions()
		if rp.originValidatorInstalled.Swap(false) {
			ribpolicy.SetOriginValidator(nil)
		}
		rp.mu.Lock()
		lease := rp.dataLease
		rp.mu.Unlock()
		if lease != nil {
			lease.stop()
		}
		workerWg.Wait()
		if issues != nil {
			issues.Stop()
		}
	}()

	// Structured event handler for DirectBridge delivery.
	// Receives UPDATE events as StructuredEvent with RawMessage — no JSON parsing.
	p.OnStructuredEvent(func(events []any) error {
		for _, event := range events {
			se, ok := event.(*rpc.StructuredEvent)
			if !ok || se.PeerAddress == "" {
				continue
			}
			rp.handleStructuredEvent(se)
		}
		return nil
	})

	// Fallback: JSON event handler for non-DirectBridge delivery.
	p.OnEvent(func(jsonStr string) error {
		if matched, err := rp.handleRetainedValidationEvent(jsonStr); matched {
			return err
		}
		event, err := bgp.ParseEvent([]byte(jsonStr))
		if err != nil {
			reportErr := raiseRPKIInternalDefect(rp.issues, "event/parse",
				"rpki: failed to parse BGP event JSON: "+err.Error())
			logger().Warn("rpki: parse error",
				"code", diagnostic.CodeDoctorInternalDefect,
				"error", err, "line", jsonStr[:min(100, len(jsonStr))],
				issuequeue.Outcome(reportErr))
			return nil
		}
		rp.handleEventInInstance(extractJSONEventNetworkInstance(jsonStr), event)
		return nil
	})

	p.OnExecuteInstanceCommand(func(instance sdk.CommandInstance, serial, command string, args []string, peer string, pipes []sdk.PipeOperation) (string, any, error) {
		return rp.handleCommandWithPipesInInstance(instance.Name, command, args, pipes)
	})

	// Runtime verify deliveries contain changed roots only. Compose them over
	// the committed candidate; serialized SDK callbacks own these pointers.
	var current, pending, previous *rpkiConfig
	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		pending = nil
		// Rollback belongs to this transaction, not the last successful apply.
		previous = nil
		cfg, err := parseRPKISections(sections, current)
		if err != nil {
			return err
		}
		pending = cfg
		return nil
	})
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, err := parseRPKISections(sections, nil)
		if err != nil {
			return err
		}
		if !initialized {
			initialized = true
			issues = issuequeue.Start(p)
			rp.issues = issues
			cache.issues = issues
			// Start async validation worker (long-lived goroutine per Ze rules).
			workerWg.Go(rp.validationWorker)
		}
		current = cfg
		return nil
	})
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		if pending == nil {
			return errors.New("rpki: config apply requires a verified candidate")
		}
		next := pending
		pending = nil
		if err := rp.replaceConfig(current, next); err != nil {
			restoreErr := rp.restoreConfig(next, current)
			previous = nil
			return errors.Join(err, restoreErr)
		}
		previous, current = current, next
		return nil
	})
	p.OnConfigRollback(func(_ string) error {
		pending = nil
		if previous == nil {
			return nil
		}
		if err := rp.replaceConfig(current, previous); err != nil {
			return err
		}
		current, previous = previous, nil
		return nil
	})

	// Enable validation gate in adj-rib-in after the engine has finished
	// loading every plugin across every startup phase. Using OnAllPluginsReady
	// instead of OnStarted is critical here: bgp-rpki auto-loads in Phase 1
	// via ConfigRoots: ["bgp"], but bgp-adj-rib-in commonly lands in Phase 2
	// (explicit --plugin ze.bgp-adj-rib-in). Dispatching from OnStarted would
	// hit a dispatcher that has not yet registered adj-rib-in's commands.
	// OnAllPluginsReady fires via the event loop after the engine's
	// signalStartupComplete has frozen the dispatcher command registry, so
	// the cross-plugin dispatch is guaranteed to find the target command.
	p.OnAllPluginsReady(func() error {
		return rp.replaceConfig(nil, current)
	})
	p.OnDoctorCheck(rp.doctorCheck)

	p.SetEventFormat("full")
	p.SetEnvelope(true)

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		Commands: commandDecls(),
		Pipes:    pipeDecls(),
		Sends:    rpkiBusSends(),
		Receives: rpkiBusReceives(),
		// pki is not repeated here: the registry's ConfigReads declares it, and
		// the server joins it to what this plugin receives (joinConfigReads).
		WantsConfig:  []string{configRootBGP, instanceRootBGP},
		DoctorChecks: rpkiRuntimeDoctorDeclarations(),
	})
	if err != nil {
		logger().Error("bgp-rpki plugin failed", "error", err)
		return 1
	}

	return 0
}

// validateOriginForPolicy answers RFC 6811 Section 2 origin validation against
// this plugin's live ROA cache for ingress, redistribution, and egress policy
// chains (RFC 8893 Sections 1 and 3).
func (rp *rPKIPlugin) validateOriginForPolicy(prefix netip.Prefix, originAS uint32) ribpolicy.ValidationState {
	if !rp.active.Load() {
		return ribpolicy.ValidationNotValidated
	}
	if rp.cache == nil {
		return ribpolicy.ValidationNotValidated
	}
	return ribpolicy.ValidationState(rp.cache.Validate(prefix.String(), originAS))
}

// setSessionsActive records how many cache servers are feeding this router. The group loads
// from one cache at a time, so the gauge is 1 or 0, and it answers the question an alert
// asks: is a cache feeding me? How many are CONFIGURED is `sessions-total` on
// `show bgp rpki summary`, which is a different question.
func setSessionsActive(count int) {
	m := rpkiMetricsPtr.Load()
	if m == nil {
		return
	}
	m.sessionsActive.Set(float64(count))
}

// stopSessions stops the cache group of the current config generation and waits for its
// goroutine to return. Safe to call when no generation is running, and the caller MUST call
// it before starting the next one and before the plugin exits.
func (rp *rPKIPlugin) stopSessions() {
	rp.mu.Lock()
	stopCh := rp.groupStopCh
	sessions := rp.sessions
	stopFollow := rp.vrfFollowStop
	rp.groupStopCh = nil
	rp.sessions = nil
	rp.vrfFollowStop = nil
	rp.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
		for _, session := range sessions {
			session.close()
		}
		rp.sessionWg.Wait()
	}
	if stopFollow != nil {
		stopFollow()
	}
}

// startSessions creates the RTR sessions of one config generation and starts the single
// goroutine that polls them in preference order.
//
// Sets active=true only when servers exist, so handleEvent/handleStructuredUpdate
// skip per-prefix work when unconfigured. active stays a statement about the CONFIG:
// whether any of those servers ever delivers data is RTRSession.synced (syncedSessions).
func (rp *rPKIPlugin) startSessions(cfg *rpkiConfig) {
	rp.stopSessions()
	if cfg == nil {
		cfg = &rpkiConfig{
			OriginNotFoundAction: ASPAPolicyAccept,
			ASPAUnknownAction:    ASPAPolicyAccept,
		}
	}
	active := len(cfg.CacheServers) != 0
	rp.active.Store(active)
	setSessionsActive(0)
	if active {
		// RFC 8893 Section 3: publish the active ROA cache to the shared
		// policy origin-validation seam for ingress, redistribution, and egress.
		ribpolicy.SetOriginValidator(rp.validateOriginForPolicy)
		rp.originValidatorInstalled.Store(true)
	} else if rp.originValidatorInstalled.Swap(false) {
		ribpolicy.SetOriginValidator(nil)
	}

	rp.aspaEnabled.Store(cfg.ASPAValidation)
	rp.aspaInvalidAction.Store(uint32(cfg.ASPAInvalidAction))
	rp.aspaUnknownAction.Store(uint32(cfg.ASPAUnknownAction))
	rp.originInvalidAction.Store(uint32(cfg.OriginInvalidAction))
	rp.originNotFoundAction.Store(uint32(cfg.OriginNotFoundAction))
	// Publish per-peer action maps for default and every configured named instance,
	// tearing down any named instance removed from config.
	rp.applyInstancePeerActions(cfg)
	if !active {
		logger().Info("rpki: no cache servers configured")
		return
	}

	// RFC 8210 Section 10
	sortCachesByPreference(cfg.CacheServers)

	rp.mu.Lock()
	if rp.dataLease == nil {
		rp.dataLease = newRTRDataLease(rp.cache, rp.aspaCache, rp.handleROAChange, rp.handleASPAChange)
	}
	rp.mu.Unlock()
	stopCh := make(chan struct{})
	sessions := make([]*RTRSession, 0, len(cfg.CacheServers))
	for _, cs := range cfg.CacheServers {
		session := newRTRSession(cs.Address, cs.Port, cs.Preference, cs.SourceAddress, rp.cache, rp.aspaCache, stopCh)
		session.networkInstance = normalizeNetworkInstance(cs.NetworkInstance)
		session.dialFn = rp.vrfDialFn
		session.tlsSettings = cs.TLS
		session.pkiConfig = cfg.pkiConfig
		session.dataLease = rp.dataLease
		session.issues = rp.issues
		session.onASPAChange = rp.handleASPAChange
		session.onROAChange = rp.handleROAChange
		sessions = append(sessions, session)
		logger().Info("rpki: configured RTR cache server",
			"address", cs.Address, "port", cs.Port, "preference", cs.Preference,
			"network-instance", metricInstanceLabel(cs.NetworkInstance))
	}

	group := newCacheGroup(sessions, stopCh)
	stopFollow := rp.startVRFFollower(sessions, group, stopCh)

	rp.mu.Lock()
	rp.sessions = sessions
	rp.groupStopCh = stopCh
	rp.vrfFollowStop = stopFollow
	rp.mu.Unlock()

	// One goroutine for the whole list. Ze loads from one cache at a time, so a poller for
	// each server would put every server's records in the one VRP set, which is the union
	// the preference leaf exists to replace.
	rp.sessionWg.Go(group.Run)
}

// aspaModeForPeerInInstance uses the role/import leaf resolved with the peer's
// actions in networkInstance.
func (rp *rPKIPlugin) aspaModeForPeerInInstance(networkInstance, address, name, group string) aspaMode {
	if configured := rp.peerActionsForInstance(networkInstance); configured != nil {
		if peer, ok := configjson.LookupPeerConfig(configured, address, name, group); ok {
			return peer.ASPAMode
		}
	}
	return aspaModeUnspecified
}

// aspaNeighborForPeerInInstance names the neighbor-AS step a route from peerAS
// owes in networkInstance, with the RS-client exemption read from the same role
// leaf as aspaModeForPeerInInstance.
func (rp *rPKIPlugin) aspaNeighborForPeerInInstance(networkInstance, address, name, group string, peerAS uint32) aspaNeighbor {
	localRSClient := false
	if configured := rp.peerActionsForInstance(networkInstance); configured != nil {
		if peer, ok := configjson.LookupPeerConfig(configured, address, name, group); ok {
			localRSClient = peer.LocalRSClient
		}
	}
	return newASPANeighbor(peerAS, localRSClient)
}

// handleStructuredEvent is the actual typed SDK event handler's per-event
// entry point. Original actor fields are never recovered from a peer lookup.
func (rp *rPKIPlugin) handleStructuredEvent(event *rpc.StructuredEvent) {
	inst := normalizeNetworkInstance(event.NetworkInstance)
	if event.EventType == rpc.EventKindState {
		if event.State == rpc.SessionStateUp {
			rp.beginRetentionInInstance(inst, event.PeerOwner, event.ConnectionID)
		}
		if event.State == rpc.SessionStateDown {
			rp.handlePeerDownInInstance(inst, event.PeerAddress,
				rpkiSource{owner: event.PeerOwner, connection: event.ConnectionID}, event.Reason)
		}
		return
	}
	if event.EventType == rpc.EventKindUpdate {
		rp.handleStructuredUpdate(event)
	}
}

// handleStructuredUpdate processes a structured UPDATE event from DirectBridge.
// Extracts AS_PATH from AttrsWire and NLRIs from WireUpdate, then validates
// each prefix against the ROA cache. No JSON parsing needed.
func (rp *rPKIPlugin) handleStructuredUpdate(se *rpc.StructuredEvent) {
	msg, ok := se.RawMessage.(*bgptypes.RawMessage)
	if !ok || msg == nil || msg.WireUpdate == nil {
		return
	}
	inst := normalizeNetworkInstance(se.NetworkInstance)
	// active is read under validationMu and never before it. replaceConfig opens
	// Adj-RIB-In's gate and then sets active, and holds validationMu across both:
	// an UPDATE that read active in between, without the lock, was dropped here
	// while Adj-RIB-In held its routes pending for this plugin's decision.
	rp.validationMu.Lock()
	defer rp.validationMu.Unlock()
	rp.noteDeliveredInInstance(inst, se.PeerAddress, rpkiSource{owner: se.PeerOwner, connection: se.ConnectionID}, se.MessageID)
	if !rp.active.Load() {
		return
	}

	// RFC requirement: RFC6811-2-1 -- every route reaches the lookup and
	// retains its result, including a route whose origin is NONE.
	asp := rpkiASPathFromWire(msg.AttrsWire)
	originAS := rpkiOriginASFromASPath(asp, se.LocalAS)

	peerAddr := se.PeerAddress
	peerName := se.PeerName
	peerGroup := se.PeerGroup
	// An UPDATE arrives only in Established, where the peer's AS is always
	// negotiated. One without it is a Ze defect, and ASPA cannot tell
	// upstream from downstream for it, so it is not validated under AS 0.
	peerASN, peerASKnown := se.PeerAS.ASN()
	if !peerASKnown {
		reportErr := raiseRPKIInternalDefect(rp.issues, "update/peer-as/"+se.PeerAddress,
			"rpki: UPDATE from peer "+se.PeerAddress+" was not validated because the peer's AS is not negotiated")
		logger().Warn("UPDATE not validated: the peer's AS is not negotiated",
			"code", diagnostic.CodeDoctorInternalDefect,
			"network_instance", metricInstanceLabel(inst),
			"peer", se.PeerAddress,
			issuequeue.Outcome(reportErr))
		return
	}
	msgID := se.MessageID
	source := rpkiSource{owner: se.PeerOwner, connection: se.ConnectionID}
	wu := msg.WireUpdate
	ctx := bgpctx.Registry.Get(wu.SourceCtxID())

	v4, v6 := rp.cache.Count()
	cacheEmpty := v4+v6 == 0

	// RFC 7999 Section 3.3, the operator obligation. Read once per UPDATE, from
	// the same attribute bytes the AS_PATH came out of, and carried per prefix
	// so buildDecisions can apply the exemption without re-reading the wire. The
	// communities that count are the ones THIS session agreed to, which is why
	// the peer's address is an input.
	carriesBlackhole := rp.carriesAgreedBlackholeInInstance(inst, peerAddr, peerName, peerGroup, msg.AttrsWire)
	noLLGR := rpkiCarriesBlackhole(msg.AttrsWire, []attribute.Community{attribute.CommunityNoLLGR})

	// ASPA verification (once per UPDATE, not per-prefix).
	aspaState := aspaStateNone
	var normalizedPath []uint32
	neighbor := rp.aspaNeighborForPeerInInstance(inst, peerAddr, peerName, peerGroup, peerASN)
	if rp.aspaEnabled.Load() && peerASN != se.LocalAS {
		aspaState = ASPAInvalid
		if asp != nil {
			aspaState, normalizedPath = aspaStateForPath(rp.aspaCache, asp.Segments,
				rp.aspaModeForPeerInInstance(inst, peerAddr, peerName, peerGroup))
			// draft-ietf-sidrops-aspa-verification Sections 5.5 and 5.6 step 2.
			aspaState = rp.verifyASPANeighborInInstance(inst, neighbor, aspaState, normalizedPath, peerAddr)
		}
	}

	// Remove withdrawn routes from the ASPA and origin trackers FIRST. Unconditional: the
	// origin tracker is populated whenever RPKI is active, so it must be pruned on
	// withdrawal even when ASPA is disabled (the ASPA tracker is empty then, so its
	// removal is a no-op).
	//
	// The pruning runs BEFORE the announce tracking below, and the order is load-bearing.
	// RFC 4271 Section 4.3 says an UPDATE naming one prefix in both WITHDRAWN ROUTES and
	// NLRI is treated as though WITHDRAWN did not name it, so that prefix stays installed
	// and must stay tracked (RFC4271-4.3-5, RFC4271-4.3-7). Pruning last dropped it from
	// the tracker, and a route missing from the tracker is a route ASPA re-validation
	// never revisits.
	rp.removeWithdrawnFromTrackerInInstance(inst, peerAddr, msgID, wu, ctx, source)

	results := make(map[string]map[string]uint8)
	eventASPA := aspaStateNone
	// Validate IPv4 unicast NLRIs.
	nlriData, err := wu.NLRI()
	if err == nil && len(nlriData) > 0 {
		addPath := ctx != nil && ctx.AddPath(family.Family{AFI: 1, SAFI: 1})
		results["ipv4/unicast"] = rp.validateNLRIsInInstance(inst, peerAddr, peerName, peerGroup, peerASN, msgID, "ipv4/unicast",
			nlriData, addPath, false, originAS, cacheEmpty, aspaState, carriesBlackhole, source, noLLGR)
		eventASPA = aspaState
		// Track announced routes for ASPA re-validation (AC-5).
		if aspaState != aspaStateNone {
			rp.trackNLRIsInInstance(inst, peerAddr, peerName, peerGroup, peerASN, msgID, "ipv4/unicast",
				nlriData, addPath, false, normalizedPath, aspaState, source, noLLGR)
		}
	}

	// Validate MP_REACH_NLRI announces.
	mpReach, err := wu.MPReach()
	if err == nil && mpReach != nil {
		fam := mpReach.Family()
		nlriBytes := mpReach.NLRIBytes()
		if len(nlriBytes) > 0 {
			addPath := ctx != nil && ctx.AddPath(fam)
			// draft-ietf-sidrops-aspa-verification Section 6.2: only IPv4 and IPv6
			// unicast are verified; every other family carries no ASPA state
			// (aspaAppliesTo). The plain-NLRI branch above is IPv4 unicast by
			// construction, so only this MP_REACH branch needs the gate.
			mpASPAState, mpNormalizedPath := aspaState, normalizedPath
			if !aspaAppliesTo(fam) {
				mpASPAState, mpNormalizedPath = aspaStateNone, nil
			}
			prefixes := rp.validateNLRIsInInstance(inst, peerAddr, peerName, peerGroup, peerASN, msgID, fam.String(),
				nlriBytes, addPath, fam.AFI == 2, originAS, cacheEmpty, mpASPAState, carriesBlackhole, source, noLLGR)
			if existing := results[fam.String()]; existing != nil {
				maps.Copy(existing, prefixes)
			} else {
				results[fam.String()] = prefixes
			}
			if mpASPAState != aspaStateNone {
				eventASPA = mpASPAState
			}
			if mpASPAState != aspaStateNone {
				rp.trackNLRIsInInstance(inst, peerAddr, peerName, peerGroup, peerASN, msgID, fam.String(),
					nlriBytes, addPath, fam.AFI == 2, mpNormalizedPath, mpASPAState, source, noLLGR)
			}
		}
	}
	if len(results) > 0 {
		rp.emitRPKIEventInInstance(inst, peerAddr, peerName, peerASN, msgID, results, cacheEmpty, eventASPA)
	}
}

// validateNLRIs walks wire NLRI bytes for the default network instance.
func (rp *rPKIPlugin) validateNLRIs(peerAddr, peerName, peerGroup string, peerASN uint32, msgID uint64,
	family string, nlriData []byte, addPath, isIPv6 bool, originAS uint32, cacheEmpty bool, aspaState uint8,
	blackhole bool, source rpkiSource, noLLGR bool) map[string]uint8 {
	return rp.validateNLRIsInInstance("", peerAddr, peerName, peerGroup, peerASN, msgID,
		family, nlriData, addPath, isIPv6, originAS, cacheEmpty, aspaState, blackhole, source, noLLGR)
}

// validateNLRIsInInstance walks wire NLRI bytes and validates each prefix against the shared ROA cache,
// recording the tracked route and queuing its decision under networkInstance.
func (rp *rPKIPlugin) validateNLRIsInInstance(networkInstance, peerAddr, peerName, peerGroup string, peerASN uint32, msgID uint64,
	family string, nlriData []byte, addPath, isIPv6 bool, originAS uint32, cacheEmpty bool, aspaState uint8,
	blackhole bool, source rpkiSource, noLLGR bool) map[string]uint8 {

	st := rp.ensureInstanceState(networkInstance)
	inst := normalizeNetworkInstance(networkInstance)
	addrLen := 4
	if isIPv6 {
		addrLen = 16
	}

	familyResults := make(map[string]uint8)
	offset := 0
	for offset < len(nlriData) {
		var pathID uint32
		if addPath {
			if offset+4 >= len(nlriData) {
				break
			}
			pathID = uint32(nlriData[offset])<<24 | uint32(nlriData[offset+1])<<16 |
				uint32(nlriData[offset+2])<<8 | uint32(nlriData[offset+3])
			offset += 4
		}
		if offset >= len(nlriData) {
			break
		}
		prefixLen := int(nlriData[offset])
		byteCount := (prefixLen + 7) / 8
		offset++
		if offset+byteCount > len(nlriData) {
			break
		}
		var buf [16]byte // stack-allocated
		clear(buf[:])
		copy(buf[:], nlriData[offset:offset+byteCount])
		offset += byteCount

		addr, ok := netip.AddrFromSlice(buf[:addrLen])
		if !ok {
			continue
		}
		prefix := netip.PrefixFrom(addr, prefixLen).String()

		state := rp.cache.Validate(prefix, originAS)
		familyResults[prefix] = state

		select {
		case rp.validateCh <- validationRequest{
			networkInstance: inst,
			source:          source, peerName: peerName,
			peerAddr:   peerAddr,
			peerGroup:  peerGroup,
			family:     family,
			prefix:     prefix,
			pathID:     pathID,
			msgID:      msgID,
			state:      state,
			aspaState:  aspaState,
			originAS:   originAS,
			blackhole:  blackhole,
			generation: rp.validationGeneration.Load(),
		}:
		case <-rp.stopCh:
			return familyResults
		}

		// Track the route for RFC 6811 Section 4 origin re-validation when the ROA cache (VRP set)
		// changes. Independent of ASPA: origin validation runs whenever RPKI is active.
		st.originTracker.Track(routeKey{peerAddr: peerAddr, source: source, family: family, prefix: prefix, pathID: pathID},
			originRoute{peerGroup: peerGroup, peerName: peerName, peerASN: peerASN,
				originAS: originAS, state: state, aspaState: aspaState,
				blackhole: blackhole, noLLGR: noLLGR, msgID: msgID, unavailable: cacheEmpty})
	}

	return familyResults
}

// handleEvent processes BGP events in the default network instance.
func (rp *rPKIPlugin) handleEvent(event *bgp.Event) {
	rp.handleEventInInstance("", event)
}

// handleEventInInstance processes BGP events (UPDATE received) for networkInstance.
// Validates each prefix against the shared ROA cache, enqueues accept/reject decisions
// to the async worker, and emits an rpki event with per-prefix validation states.
func (rp *rPKIPlugin) handleEventInInstance(networkInstance string, event *bgp.Event) {
	inst := normalizeNetworkInstance(networkInstance)
	if event.GetEventType() == rpc.EventKindState && event.GetPeerState() == "down" {
		rp.handlePeerDownInInstance(inst, event.GetPeerAddress(),
			rpkiSource{owner: event.PeerOwner, connection: event.ConnectionID}, event.Reason)
		return
	}
	if event.GetEventType() == rpc.EventKindState {
		if event.GetPeerState() == "up" {
			rp.beginRetentionInInstance(inst, event.PeerOwner, event.ConnectionID)
			return
		}
	}
	eventType := event.GetEventType()
	if eventType != rpc.EventKindUpdate {
		return
	}
	if !rp.admitUpdateInInstance(inst, event.GetPeerAddress(),
		rpkiSource{owner: event.PeerOwner, connection: event.ConnectionID}, event.GetMsgID()) {
		return
	}

	// Established UPDATEs need a negotiated peer identity. Read the typed
	// authority before the JSON projection can turn an absent AS into AS 0.
	peerAS, err := event.GetPeerASN()
	if err != nil {
		if m := rpkiMetricsPtr.Load(); m != nil {
			m.updatesRefused.With("malformed-peer-as", metricInstanceLabel(inst)).Inc()
		}
		return
	}
	peerASN, peerASKnown := peerAS.ASN()
	if !peerASKnown {
		if m := rpkiMetricsPtr.Load(); m != nil {
			m.updatesRefused.With("unknown-peer-as", metricInstanceLabel(inst)).Inc()
		}
		return
	}

	var peer bgp.PeerInfoJSON
	if err := json.Unmarshal(event.Peer, &peer); err != nil || peer.Remote.Address == "" {
		return
	}
	rp.validationMu.Lock()
	defer rp.validationMu.Unlock()
	if !rp.active.Load() {
		return
	}
	st := rp.ensureInstanceState(inst)
	peerAddr, peerName, peerGroup := peer.Remote.Address, peer.Name, peer.Group
	source := rpkiSource{owner: event.PeerOwner, connection: event.ConnectionID}

	// Use the same segment-aware origin rule on both delivery paths, including
	// the local speaker AS for an empty or confederation-ending AS_PATH.
	originAS := originASFromParsed(event.ASPath)
	var localAS uint32
	if peer.Local != nil {
		localAS = peer.Local.AS
		if len(event.ASPath) == 0 {
			originAS = localAS
		}
	}
	var attrs *attribute.AttributesWire
	var asp *attribute.ASPath
	raw, rawErr := event.GetRawAttributesBytes()
	if rawErr != nil {
		// A malformed hex field must not fall back to the flattened path.
		originAS = OriginNone
	} else if len(raw) > 0 {
		attrs = attribute.NewAttributesWire(raw, bgpctx.APIContextID)
		asp = rpkiASPathFromWire(attrs)
		originAS = OriginNone
		if asp != nil {
			originAS = rpkiOriginASFromASPath(asp, localAS)
		}
	}

	// Check if ROA cache is empty (unavailable).
	v4, v6 := rp.cache.Count()
	cacheEmpty := v4+v6 == 0

	// RFC 7999 Section 3.3, the operator obligation. Read once per UPDATE.
	//
	// This is the JSON fallback path, which carries the attributes as raw bytes
	// rather than an indexed AttributesWire, so one is built here. When the event
	// carries no raw attributes at all the answer is false, and the exemption
	// stays closed: a route whose communities were never delivered must not be
	// treated as if it asked for a blackhole.
	blackhole := rp.carriesAgreedBlackholeInInstance(inst, peerAddr, peerName, peerGroup, attrs)
	noLLGR := rpkiCarriesBlackhole(attrs, []attribute.Community{attribute.CommunityNoLLGR})

	// Full events preserve the segment types, including AS_SET. Flattened JSON
	// AS paths are used only when the event carries no raw attributes.
	aspaState := aspaStateNone
	var normalizedPath []uint32
	if rp.aspaEnabled.Load() && (peer.Local == nil || peerASN != peer.Local.AS) {
		mode := rp.aspaModeForPeerInInstance(inst, peerAddr, peerName, peerGroup)
		neighbor := rp.aspaNeighborForPeerInInstance(inst, peerAddr, peerName, peerGroup, peerASN)
		if len(raw) > 0 || event.RawAttributes != "" {
			if asp != nil {
				aspaState, normalizedPath = aspaStateForPath(rp.aspaCache, asp.Segments, mode)
			} else {
				aspaState = ASPAInvalid
			}
		} else {
			normalizedPath = deduplicateASPath(event.ASPath)
			aspaState = verifyASPAPath(rp.aspaCache, normalizedPath, mode)
		}
		// draft-ietf-sidrops-aspa-verification Sections 5.5 and 5.6 step 2.
		aspaState = rp.verifyASPANeighborInInstance(inst, neighbor, aspaState, normalizedPath, peerAddr)
	}

	// Validate each NLRI prefix against the ROA cache.
	// A single secondary must contain all families for the decorator's UPDATE.
	results := make(map[string]map[string]uint8)
	eventASPA := aspaStateNone
	for fam, ops := range event.FamilyOps {
		famName := fam.String()
		familyResults := make(map[string]uint8)
		familyASPA := aspaState
		if !aspaAppliesTo(fam) {
			familyASPA = aspaStateNone
		}

		// RFC 4271 Section 4.3: a simultaneous announcement wins over
		// withdrawal, regardless of the order of operations in JSON.
		for _, pass := range [...]routeaction.Action{routeaction.Del, routeaction.Add} {
			for _, op := range ops {
				if op.Action != pass {
					continue
				}

				for _, nlriVal := range op.NLRIs {
					prefix, pathID := bgp.ParseNLRIValue(nlriVal)
					if prefix == "" {
						continue
					}
					key := routeKey{peerAddr: peerAddr, source: source, family: famName, prefix: prefix, pathID: pathID}
					if op.Action == routeaction.Del {
						st.aspaTracker.Remove(key, event.GetMsgID())
						st.originTracker.Remove(key, event.GetMsgID())
						continue
					}

					state := rp.cache.Validate(prefix, originAS)
					familyResults[prefix] = state

					// Blocking enqueue to async worker (backpressure if worker falls behind).
					select {
					case rp.validateCh <- validationRequest{
						networkInstance: inst,
						peerAddr:        peerAddr, source: source, peerName: peerName,
						peerGroup:  peerGroup,
						family:     famName,
						prefix:     prefix,
						pathID:     pathID,
						msgID:      event.GetMsgID(),
						state:      state,
						aspaState:  familyASPA,
						originAS:   originAS,
						blackhole:  blackhole,
						generation: rp.validationGeneration.Load(),
					}:
					case <-rp.stopCh:
						return
					}
					st.originTracker.Track(key, originRoute{
						peerGroup: peerGroup, peerName: peerName, peerASN: peerASN,
						originAS: originAS, state: state, aspaState: familyASPA,
						blackhole: blackhole, noLLGR: noLLGR, msgID: event.GetMsgID(), unavailable: cacheEmpty,
					})
					if familyASPA != aspaStateNone {
						st.aspaTracker.Track(trackedRoute{
							key: key, noLLGR: noLLGR, peerName: peerName, peerGroup: peerGroup, peerASN: peerASN,
							msgID: event.GetMsgID(), path: normalizedPath, aspaState: familyASPA,
							mode:     rp.aspaModeForPeerInInstance(inst, peerAddr, peerName, peerGroup),
							neighbor: rp.aspaNeighborForPeerInInstance(inst, peerAddr, peerName, peerGroup, peerASN),
						})
					}
				}
			}
		}

		if len(familyResults) > 0 {
			results[famName] = familyResults
			if familyASPA != aspaStateNone {
				eventASPA = familyASPA
			}
		}
	}
	if len(results) > 0 {
		rp.emitRPKIEventInInstance(inst, peerAddr, peerName, peerASN, event.GetMsgID(), results, cacheEmpty, eventASPA)
	}
}

// emitRPKIEvent emits an rpki validation event for the default network instance.
func (rp *rPKIPlugin) emitRPKIEvent(peerAddr, peerName string, peerASN uint32, msgID uint64, results map[string]map[string]uint8, cacheEmpty bool, aspaState uint8) {
	rp.emitRPKIEventInInstance("", peerAddr, peerName, peerASN, msgID, results, cacheEmpty, aspaState)
}

// emitRPKIEventInInstance emits an rpki validation event via EmitEventInInstance.
// Called after validating all prefixes and families for a single UPDATE.
// aspaState is included when != aspaStateNone.
func (rp *rPKIPlugin) emitRPKIEventInInstance(networkInstance, peerAddr, peerName string, peerASN uint32, msgID uint64, results map[string]map[string]uint8, cacheEmpty bool, aspaState uint8) {
	if rp.plugin == nil {
		return
	}
	inst := normalizeNetworkInstance(networkInstance)
	var event string
	if cacheEmpty {
		event = buildRPKIEventUnavailableInInstance(inst, peerAddr, peerName, peerASN, msgID)
	} else {
		event = buildRPKIEventInInstance(inst, peerAddr, peerName, peerASN, msgID, results, aspaState)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := rp.plugin.EmitEventInInstance(ctx, inst, configRootBGP, "rpki", "received", peerAddr, event)
	if err != nil {
		reportErr := rp.raiseVerdictUndelivered("emit/"+peerAddr,
			"rpki: failed to emit RPKI validation event for peer "+peerAddr+" ("+err.Error()+"); subscribers miss validation state")
		logger().Warn("rpki: emit event failed",
			"code", codeDoctorRPKIVerdictUndelivered,
			"network_instance", metricInstanceLabel(inst),
			"peer", peerAddr, "error", err,
			issuequeue.Outcome(reportErr))
	}
}

const (
	maxBatchSize = 128
	batchWait    = 1 * time.Millisecond
)

// validationWorker is a long-lived goroutine that coalesces validation
// decisions from validateCh into batches and dispatches them to adj-rib-in
// in a single command. Bounded batch size (maxBatchSize) and bounded wait
// (batchWait) control latency. Shutdown drains remaining decisions.
func (rp *rPKIPlugin) validationWorker() {
	batch := make([]validationRequest, 0, maxBatchSize)
	timer := time.NewTimer(batchWait)
	timer.Stop()

	for {
		select {
		case <-rp.stopCh:
			rp.drainAndDispatch(batch[:0])
			return
		case req := <-rp.validateCh:
			if req.state == ValidationNotValidated {
				continue
			}
			batch = append(batch[:0], req)
		}

		timer.Reset(batchWait)
		timerFired := false
	fill:
		for len(batch) < maxBatchSize {
			select {
			case req := <-rp.validateCh:
				if req.state == ValidationNotValidated {
					continue
				}
				batch = append(batch, req)
			case <-timer.C:
				timerFired = true
				break fill
			case <-rp.stopCh:
				if !timer.Stop() {
					<-timer.C
				}
				rp.drainAndDispatch(batch)
				return
			}
		}
		if !timerFired && !timer.Stop() {
			<-timer.C
		}

		rp.dispatchBatch(batch)
		batch = batch[:0]
	}
}

// drainAndDispatch drains remaining validateCh items and dispatches them
// in maxBatchSize chunks so the lock hold time stays bounded.
func (rp *rPKIPlugin) drainAndDispatch(batch []validationRequest) {
	for {
		select {
		case req := <-rp.validateCh:
			if req.state != ValidationNotValidated {
				batch = append(batch, req)
			}
			if len(batch) >= maxBatchSize {
				rp.dispatchBatch(batch)
				batch = batch[:0]
			}
		default:
			rp.dispatchBatch(batch)
			return
		}
	}
}

// dispatchBatch sends a batch of validation decisions to adj-rib-in
// via the typed BatchValidate path (no string serialization for internal plugins).
// The batch can mix network instances: the engine sends one command for each.
//
// The counts of the answer are not read. The store counts a verdict it ignored
// as accepted or rejected, and it cannot say why it ignored one: a source whose
// session ended is, to the store, a source it never had. Peers go down with
// verdicts in flight, so a report here would be a false alarm on normal churn. A
// new route whose verdict was lost is logged when its wait ends
// (doctor-bgp-validation-timeout).
func (rp *rPKIPlugin) dispatchBatch(batch []validationRequest) {
	if rp.validationDispatchHook != nil {
		rp.validationDispatchHook()
	}
	rp.dispatchMu.Lock()
	defer rp.dispatchMu.Unlock()
	// Enqueue is serialized by validationMu, so generations are monotonic.
	// Discard only the obsolete prefix; current requests need no copying.
	generation := rp.validationGeneration.Load()
	for len(batch) != 0 && batch[0].generation != generation {
		batch = batch[1:]
	}
	if len(batch) == 0 {
		return
	}

	current := batch[:0]
	for _, req := range batch {
		if !rp.validationSourceAdmitted(req) {
			continue
		}
		current = append(current, req)
	}
	batch = current
	if len(batch) == 0 {
		return
	}

	decisions := rp.buildDecisions(batch)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := rp.plugin.BatchValidate(ctx, decisions)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("rpki: the receive store did not confirm every verdict of a batch of ").Int(int64(len(batch))).
			Str(" route(s) (").Err(err).Str("); the BGP engine misses validation state")
		reportErr := rp.raiseVerdictUndelivered("batch-validate", tb.String())
		logger().Warn("rpki: batch validation not confirmed for every route",
			"code", codeDoctorRPKIVerdictUndelivered,
			"count", len(batch), "error", err,
			issuequeue.Outcome(reportErr))
	}
}

// buildDecisions converts validation requests into typed decisions.
// Updates metrics counters and applies ASPA override logic.
func (rp *rPKIPlugin) buildDecisions(batch []validationRequest) []rpc.ValidationDecision {
	m := rpkiMetricsPtr.Load()

	decisions := make([]rpc.ValidationDecision, len(batch))
	// Global actions -- the fallback for any peer without an override.
	// RFC 6811 Section 2/3: excluding an Invalid (or NotFound) origin-validation route is an
	// operator policy choice, not an automatic side effect. Only action == ASPAPolicyReject
	// excludes it; LogOnly and Accept keep the route (still marked with its state) in the
	// Adj-RIB-In and the decision process.
	gInvalidAction := uint8(rp.aspaInvalidAction.Load())     //nolint:gosec // stored as uint8, fits
	gUnknownAction := uint8(rp.aspaUnknownAction.Load())     //nolint:gosec // stored as uint8, fits
	gOriginInvalid := uint8(rp.originInvalidAction.Load())   //nolint:gosec // stored as uint8, fits
	gOriginNotFound := uint8(rp.originNotFoundAction.Load()) //nolint:gosec // stored as uint8, fits

	for i := range batch {
		req := &batch[i]
		inst := normalizeNetworkInstance(req.networkInstance)
		metricInst := metricInstanceLabel(inst)
		if m != nil {
			m.validationOutcomes.With(validationStateString(req.state), metricInst).Inc()
			// ASPA outcome, only when ASPA verification was active for the route.
			if req.aspaState != aspaStateNone {
				m.aspaOutcomes.With(aspaStateString(req.aspaState), metricInst).Inc()
			}
		}

		// Resolve the effective actions for this route's source peer within its
		// own network instance: a per-peer override (already merged peer > group > global
		// at config time) wins, else the group the session was created from, else the
		// global values.
		originInvalidAction, originNotFoundAction := gOriginInvalid, gOriginNotFound
		invalidAction, unknownAction := gInvalidAction, gUnknownAction
		var blackholeExempt bool
		if perPeer := rp.peerActionsForInstance(inst); perPeer != nil {
			if set, ok := configjson.LookupPeerConfig(perPeer, req.peerAddr, req.peerName, req.peerGroup); ok {
				originInvalidAction = set.OriginInvalid.Action
				originNotFoundAction = set.OriginNotFound.Action
				invalidAction = set.ASPAInvalid.Action
				unknownAction = set.ASPAUnknown.Action
				blackholeExempt = set.BlackholeExempt
			}
		}

		var reject bool
		switch req.state {
		case ValidationInvalid:
			reject = originInvalidAction == ASPAPolicyReject
			// RFC 7999 Section 3.3 (RFC7999-3.3-4): "An operator MUST ensure
			// that origin validation techniques (such as the one described in
			// [RFC6811]) do not inadvertently block legitimate announcements
			// carrying the BLACKHOLE community."
			//
			// Three conditions, and all three hold or the route is rejected as
			// any Invalid route is. The operator asked for the exemption on
			// this session, the announcement carries BLACKHOLE, and the only
			// origin-validation fault is that the prefix is longer than a
			// covering VRP whose ASN it matches. A wrong origin AS is not a
			// length problem and never reaches this branch's exemption.
			if reject && blackholeExempt && req.blackhole &&
				rp.cache.invalidByLengthOnly(req.prefix, req.originAS) {
				reject = false
				logger().Info("rpki: BLACKHOLE announcement kept despite an Invalid origin state",
					"network_instance", metricInst,
					"prefix", req.prefix, "peer", req.peerAddr, "origin-as", req.originAS,
					"reason", "invalid by prefix length only, RFC 7999 Section 3.3")
			}
			if originInvalidAction == ASPAPolicyLogOnly {
				logger().Info("rpki: Invalid origin retained under log-only policy",
					"network_instance", metricInst,
					"prefix", req.prefix, "peer", req.peerAddr)
			}
		case ValidationNotFound:
			reject = originNotFoundAction == ASPAPolicyReject
			if originNotFoundAction == ASPAPolicyLogOnly {
				logger().Info("rpki: NotFound origin retained under log-only policy",
					"network_instance", metricInst,
					"prefix", req.prefix, "peer", req.peerAddr)
			}
		}
		if !reject && req.aspaState != aspaStateNone {
			reject = aspaOverridesAccept(req.aspaState, invalidAction, unknownAction)
		}
		if (req.aspaState == ASPAInvalid && invalidAction == ASPAPolicyLogOnly) ||
			(req.aspaState == ASPAUnknown && unknownAction == ASPAPolicyLogOnly) {
			logger().Info("rpki: ASPA log-only policy",
				"network_instance", metricInst,
				"prefix", req.prefix,
				"peer", req.peerAddr, "aspa-state", aspaStateString(req.aspaState))
		}

		// Retain received bytes for cache/config revalidation and rollback.
		// ASPA Section 5.7 requires this for Invalid paths; origin policy
		// rejection likewise changes eligibility, not ownership of the UPDATE.
		decisions[i] = rpc.ValidationDecision{
			NetworkInstance: inst,
			Accept:          !reject,
			Ineligible:      reject,
			MsgID:           req.msgID,
			PeerAddr:        req.peerAddr,
			PeerOwner:       req.source.owner, ConnectionID: req.source.connection,
			Family:   req.family,
			Prefix:   req.prefix,
			PathID:   req.pathID,
			ValState: req.state,
		}
	}
	return decisions
}

// originASFromParsed extracts origin AS from a pre-parsed AS_PATH ([]uint32).
// Returns the last ASN in the slice, or OriginNone if empty.
func originASFromParsed(asPath []uint32) uint32 {
	if len(asPath) == 0 {
		return OriginNone
	}
	return asPath[len(asPath)-1]
}

// trackNLRIsInInstance walks wire NLRI bytes and tracks each route in the instance's ASPA tracker.
// Called after ASPA verification to enable re-validation when cache data changes (AC-5).
func (rp *rPKIPlugin) trackNLRIsInInstance(networkInstance, peerAddr, peerName, peerGroup string, peerASN uint32, msgID uint64,
	fam string, nlriData []byte, addPath, isIPv6 bool, normalizedPath []uint32, aspaState uint8, source rpkiSource, noLLGR bool) {

	st := rp.ensureInstanceState(networkInstance)
	inst := normalizeNetworkInstance(networkInstance)
	addrLen := 4
	if isIPv6 {
		addrLen = 16
	}

	offset := 0
	for offset < len(nlriData) {
		var pathID uint32
		if addPath {
			if offset+4 >= len(nlriData) {
				break
			}
			pathID = uint32(nlriData[offset])<<24 | uint32(nlriData[offset+1])<<16 |
				uint32(nlriData[offset+2])<<8 | uint32(nlriData[offset+3])
			offset += 4
		}
		if offset >= len(nlriData) {
			break
		}
		prefixLen := int(nlriData[offset])
		byteCount := (prefixLen + 7) / 8
		offset++
		if offset+byteCount > len(nlriData) {
			break
		}
		var buf [16]byte
		clear(buf[:])
		copy(buf[:], nlriData[offset:offset+byteCount])
		offset += byteCount

		addr, ok := netip.AddrFromSlice(buf[:addrLen])
		if !ok {
			continue
		}
		prefix := netip.PrefixFrom(addr, prefixLen).String()

		st.aspaTracker.Track(trackedRoute{
			key:       routeKey{peerAddr: peerAddr, source: source, family: fam, prefix: prefix, pathID: pathID},
			peerName:  peerName,
			peerGroup: peerGroup,
			peerASN:   peerASN,
			msgID:     msgID,
			path:      normalizedPath,
			aspaState: aspaState, noLLGR: noLLGR,
			mode:     rp.aspaModeForPeerInInstance(inst, peerAddr, peerName, peerGroup),
			neighbor: rp.aspaNeighborForPeerInInstance(inst, peerAddr, peerName, peerGroup, peerASN),
		})
	}
}

// removeWithdrawnFromTrackerInInstance removes withdrawn routes from the instance's trackers.
func (rp *rPKIPlugin) removeWithdrawnFromTrackerInInstance(networkInstance, peerAddr string, msgID uint64, wu *wireu.WireUpdate, ctx *bgpctx.EncodingContext, source rpkiSource) {
	// IPv4 withdrawn routes.
	wdData, err := wu.Withdrawn()
	if err == nil && len(wdData) > 0 {
		addPath := ctx != nil && ctx.AddPath(family.Family{AFI: 1, SAFI: 1})
		rp.removeTrackedNLRIsInInstance(networkInstance, peerAddr, msgID, "ipv4/unicast", wdData, addPath, false, source)
	}

	// MP_UNREACH_NLRI withdrawn routes.
	mpUnreach, err := wu.MPUnreach()
	if err == nil && mpUnreach != nil {
		fam := mpUnreach.Family()
		wdBytes := mpUnreach.WithdrawnBytes()
		if len(wdBytes) > 0 {
			addPath := ctx != nil && ctx.AddPath(fam)
			rp.removeTrackedNLRIsInInstance(networkInstance, peerAddr, msgID, fam.String(), wdBytes, addPath, fam.AFI == 2, source)
		}
	}
}

// removeTrackedNLRIsInInstance walks wire NLRI bytes and removes each from the instance's trackers.
func (rp *rPKIPlugin) removeTrackedNLRIsInInstance(networkInstance, peerAddr string, msgID uint64, fam string, nlriData []byte, addPath, isIPv6 bool, source rpkiSource) {
	st := rp.instanceState(networkInstance)
	if st == nil {
		return
	}
	addrLen := 4
	if isIPv6 {
		addrLen = 16
	}

	offset := 0
	for offset < len(nlriData) {
		var pathID uint32
		if addPath {
			if offset+4 >= len(nlriData) {
				break
			}
			pathID = uint32(nlriData[offset])<<24 | uint32(nlriData[offset+1])<<16 |
				uint32(nlriData[offset+2])<<8 | uint32(nlriData[offset+3])
			offset += 4
		}
		if offset >= len(nlriData) {
			break
		}
		prefixLen := int(nlriData[offset])
		byteCount := (prefixLen + 7) / 8
		offset++
		if offset+byteCount > len(nlriData) {
			break
		}
		var buf [16]byte
		clear(buf[:])
		copy(buf[:], nlriData[offset:offset+byteCount])
		offset += byteCount

		addr, ok := netip.AddrFromSlice(buf[:addrLen])
		if !ok {
			continue
		}
		prefix := netip.PrefixFrom(addr, prefixLen).String()

		key := routeKey{peerAddr: peerAddr, source: source, family: fam, prefix: prefix, pathID: pathID}
		if st.aspaTracker != nil {
			st.aspaTracker.Remove(key, msgID)
		}
		if st.originTracker != nil {
			st.originTracker.Remove(key, msgID)
		}
	}
}

// handleROAChange is called by RTR sessions when the shared ROA cache (VRP set) changes at End of Data.
// RFC 6811 Section 4: it re-validates tracked origins across every active network instance independently
// against the updated shared cache, stamping each instance's NetworkInstance on emitted decisions and events.
func (rp *rPKIPlugin) handleROAChange() {
	rp.validationMu.Lock()
	defer rp.validationMu.Unlock()
	totalChanged := 0
	for _, entry := range rp.allInstances() {
		st := entry.state
		if st.originTracker == nil {
			continue
		}
		changed := st.originTracker.revalidate(rp.cache)
		if len(changed) == 0 {
			continue
		}
		totalChanged += len(changed)
		affected := make(map[rpkiUpdateKey]struct{})
		for _, c := range changed {
			affected[rpkiUpdateKey{peerAddr: c.key.peerAddr, source: c.key.source, msgID: c.msgID}] = struct{}{}
			if !c.decisionRequired {
				continue
			}
			select {
			case rp.validateCh <- validationRequest{
				networkInstance: entry.name,
				peerAddr:        c.key.peerAddr, source: c.key.source, peerName: c.peerName,
				peerGroup:  c.peerGroup,
				family:     c.key.family,
				prefix:     c.key.prefix,
				pathID:     c.key.pathID,
				msgID:      c.msgID,
				state:      c.state,
				aspaState:  c.aspaState,
				originAS:   c.originAS,
				blackhole:  c.blackhole,
				generation: rp.validationGeneration.Load(),
			}:
			case <-rp.stopCh:
				return
			}
		}
		rp.emitRPKIUpdatesInInstance(entry.name, st.originTracker.updateResults(affected))
	}
	if totalChanged > 0 {
		logger().Info("rpki: re-validated routes after VRP change", "changed", totalChanged)
	}
}

// handleASPAChange re-evaluates affected paths across every active network instance
// against the shared ASPA cache and applies both current verdicts.
func (rp *rPKIPlugin) handleASPAChange(changedCustomers []uint32) {
	if !rp.aspaEnabled.Load() {
		return
	}
	rp.validationMu.Lock()
	defer rp.validationMu.Unlock()
	for _, entry := range rp.allInstances() {
		st := entry.state
		if st.aspaTracker == nil {
			continue
		}
		if st.originTracker == nil {
			continue
		}
		changed := st.aspaTracker.revalidate(rp.aspaCache, changedCustomers)
		affected := make(map[rpkiUpdateKey]struct{})
		for i := range changed {
			rt := &changed[i]
			current, ok := st.originTracker.updateASPA(rp.cache, rt.key, rt.msgID, rt.aspaState)
			if !ok {
				continue
			}
			affected[rpkiUpdateKey{peerAddr: current.key.peerAddr, source: current.key.source, msgID: current.msgID}] = struct{}{}
			select {
			case rp.validateCh <- validationRequest{
				networkInstance: entry.name,
				peerAddr:        current.key.peerAddr, peerGroup: current.peerGroup,
				source: current.key.source, peerName: current.peerName,
				family: current.key.family, prefix: current.key.prefix, pathID: current.key.pathID,
				state: current.state, aspaState: current.aspaState, originAS: current.originAS,
				blackhole: current.blackhole, msgID: current.msgID,
				generation: rp.validationGeneration.Load(),
			}:
			case <-rp.stopCh:
				return
			}
		}
		if len(affected) > 0 {
			rp.emitRPKIUpdatesInInstance(entry.name, st.originTracker.updateResults(affected))
		}
	}
}

// handlePeerDown prunes the default instance's original receive-store lifetime.
func (rp *rPKIPlugin) handlePeerDown(peerAddr string, source rpkiSource, reason string) {
	rp.handlePeerDownInInstance("", peerAddr, source, reason)
}

// handlePeerDownInInstance prunes exactly the original receive-store lifetime
// inside networkInstance. A terminal owner removal is distinct from an ordinary physical DOWN.
func (rp *rPKIPlugin) handlePeerDownInInstance(networkInstance, peerAddr string, source rpkiSource, reason string) {
	inst := normalizeNetworkInstance(networkInstance)
	// Before validationMu: a config transition holding it may be waiting for
	// this very source (awaitDeliveredStoredInInstance). The engine delivers one peer's
	// events in order, so a DOWN behind an UPDATE that waits for validationMu
	// gets here only after that transition, whose wait then runs to its bound
	// and reports a source that has ended.
	rp.forgetDeliveredInInstance(inst, source, reason == rpc.ReasonPeerRemoved && source.owner != 0)
	rp.validationMu.Lock()
	defer rp.validationMu.Unlock()
	rp.dispatchMu.Lock()
	defer rp.dispatchMu.Unlock()
	st := rp.instanceState(inst)
	if st == nil {
		return
	}
	if reason == rpc.ReasonPeerRemoved {
		if source.owner != 0 {
			// Peer removal has no physical Session. Its original nonzero
			// owner terminates all of that Peer's still tracked connections.
			if err := st.retentionVerdicts.End(source.owner); err != nil {
				return
			}
			if st.aspaTracker != nil {
				st.aspaTracker.removeOwner(source.owner)
			}
			if st.originTracker != nil {
				st.originTracker.removeOwner(source.owner)
			}
			return
		}
	}
	// An unowned observation matches only other unowned observations; a
	// missing original physical token is never an owner-wide DOWN wildcard.
	retained, err := st.retentionVerdicts.Take(source.owner, source.connection)
	if source.owner == 0 {
		retained = nil
		err = nil
	}
	if err != nil {
		return
	}
	rp.removeUnretainedValidationInInstance(inst, peerAddr, source, retained)
}

// rpkiASPathFromWire extracts the full *attribute.ASPath from AttrsWire.
func rpkiASPathFromWire(attrs *attribute.AttributesWire) *attribute.ASPath {
	if attrs == nil {
		return nil
	}
	attr, err := attrs.Get(attribute.AttrASPath)
	if err != nil || attr == nil {
		return nil
	}
	asp, ok := attr.(*attribute.ASPath)
	if !ok {
		return nil
	}
	return asp
}

// rpkiOriginASFromASPath derives the Route Origin ASN as RFC 6811 Section 2
// defines it. The final segment type is significant. An AS_SET is NONE, and an
// empty or confederation path uses the local speaker AS.
func rpkiOriginASFromASPath(asp *attribute.ASPath, localAS uint32) uint32 {
	if asp == nil || len(asp.Segments) == 0 {
		return localAS
	}
	last := &asp.Segments[len(asp.Segments)-1]
	if len(last.ASNs) == 0 {
		return OriginNone
	}
	switch last.Type {
	case attribute.ASSequence:
		return last.ASNs[len(last.ASNs)-1]
	case attribute.ASConfedSequence, attribute.ASConfedSet:
		return localAS
	case attribute.ASSet:
		return OriginNone
	default:
		// Segment types are open input; unknown types have no usable origin.
		return OriginNone
	}
}

func hasPipeOp(ops []sdk.PipeOperation, name string) bool {
	for _, op := range ops {
		if strings.EqualFold(op.Name, name) {
			return true
		}
	}
	return false
}

// handleCommandWithPipes processes RPKI CLI commands in the default instance.
func (rp *rPKIPlugin) handleCommandWithPipes(command string, args []string, pipes []sdk.PipeOperation) (string, any, error) {
	return rp.handleCommandWithPipesInInstance("", command, args, pipes)
}

// handleCommandWithPipesInInstance processes RPKI CLI commands scoped to
// networkInstance, honoring declared pipe operations and overrides on
// `show bgp rpki`. Shared RTR cache/ROA/ASPA views stay router-global while
// per-peer action views filter by networkInstance.
func (rp *rPKIPlugin) handleCommandWithPipesInInstance(networkInstance, command string, args []string, pipes []sdk.PipeOperation) (string, any, error) {
	switch command {
	case commandShowRPKI:
		return rp.showRPKICommandInInstance(networkInstance, pipes)
	case "request bgp rpki validate":
		return rp.validateCommand(args)
	default:
		return statusError, "", refuseUnknownRPKICommand(command)
	}
}

// snapshots returns a point-in-time copy of every configured cache server's diagnostic fields.
func (rp *rPKIPlugin) snapshots() []SessionSnapshot {
	rp.mu.RLock()
	defer rp.mu.RUnlock()

	snaps := make([]SessionSnapshot, len(rp.sessions))
	for i, sess := range rp.sessions {
		snaps[i] = sess.Snapshot()
	}
	return snaps
}

// validationEnabled reports usable data, including a retained set while a new
// transport/config generation has not synchronized yet. An authenticated empty
// set is data too; record counts cannot distinguish it from an expired cache.
func (rp *rPKIPlugin) validationEnabled() bool {
	if !rp.active.Load() {
		return false
	}
	rp.mu.RLock()
	lease := rp.dataLease
	rp.mu.RUnlock()
	if lease == nil {
		return false
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	return !lease.stopped && !lease.deadline.IsZero() && time.Now().Before(lease.deadline)
}

func syncedSessions(snaps []SessionSnapshot) int {
	synced := 0
	for _, snap := range snaps {
		if snap.Synced {
			synced++
		}
	}
	return synced
}

// statusCommand answers `show bgp rpki | status` in the default instance.
func (rp *rPKIPlugin) statusCommand(filter rpkiLimitFilter) (string, any, error) {
	return rp.statusCommandInInstance("", filter)
}

// statusCommandInInstance answers `show [network instance <name>] bgp rpki | status`.
// Shared VRP/ASPA/cache-session counts stay router-global while peer-actions
// reflect networkInstance's configured overrides.
func (rp *rPKIPlugin) statusCommandInInstance(networkInstance string, filter rpkiLimitFilter) (string, any, error) {
	snaps := rp.snapshots()

	counts := rp.countsOf(filter)
	aspaEnabled := rp.aspaEnabled.Load()
	synced := syncedSessions(snaps)

	b := textbuf.Get()
	defer b.Release()
	// "running" is read from active, the same flag the per-prefix work and the adj-rib-in
	// validation gate are held behind, so it answers what it says: the RPKI machinery is
	// in play because the config names a cache server. It was written as the literal true
	// until 2026-09-20, which answered "the plugin is loaded", a thing the operator knows
	// because they typed the command.
	b.Str(`{"running":`).Bool(rp.active.Load())
	b.Str(`,"vrp-count-ipv4":`).Int(int64(counts.vrpIPv4))
	b.Str(`,"vrp-count-ipv6":`).Int(int64(counts.vrpIPv6))
	b.Str(`,"sessions":`).Int(int64(len(snaps)))
	b.Str(`,"sessions-synced":`).Int(int64(synced))
	// Configured sessions can all be unsynced while a previous generation's
	// data remains usable until its original expiration deadline.
	b.Str(`,"synced":`).Bool(synced > 0)
	b.Str(`,"aspa-enabled":`).Bool(aspaEnabled)
	b.Str(`,"aspa-records":`).Int(int64(counts.aspaRecords))

	if len(snaps) > 0 {
		b.Byte(',')
		appendCacheServers(b, snaps)
	}

	// Effective global actions and the per-peer resolved overrides for this instance,
	// read from the same atomic sources buildDecisions enforces, so the display
	// reflects the enforced policy.
	rp.appendGlobalActions(b)
	rp.appendPeerActionsInInstance(b, networkInstance)

	b.Byte('}')
	return statusDone, json.RawMessage(b.String()), nil
}

func (rp *rPKIPlugin) cacheCommand() (string, any, error) {
	snaps := rp.snapshots()

	b := textbuf.Get()
	defer b.Release()
	b.Byte('{')
	appendFullCacheServers(b, snaps)
	b.Byte('}')
	return statusDone, json.RawMessage(b.String()), nil
}

const (
	roaDiagLimit  = 1000
	aspaDiagLimit = 1000
)

// summaryFieldNames are the keys of the RPKI aggregate half, in the order
// appendSummaryFields writes them for `show bgp rpki | summary`.
//
// Four of the seven are computed. vrp-count is the sum of the two family
// counts, sessions-established counts the sessions in one state,
// sessions-total counts configured sessions, and validation-enabled reads
// whether any cache server has delivered a set to validate against.
var summaryFieldNames = []string{
	"vrp-count",
	"validation-enabled",
	"sessions-total",
	"sessions-established",
	"sessions-synced",
	"aspa-enabled",
	"aspa-records",
}

// appendSummaryFields writes the aggregate half of the RPKI answer: how much
// data the cache holds, how many sessions carry it, and whether ASPA is on.
//
// It writes no leading or trailing brace and no leading comma, so a caller
// places it. Both bare `show bgp rpki` and `show bgp rpki | summary` write it,
// and `show bgp rpki | summary` routes directly to summaryCommand so cache
// server rows are never serialized for the summary view. counts holds the VRP
// and ASPA counts of what the `| limit` selected (countsOf), the whole cache
// when none is typed.
func (rp *rPKIPlugin) appendSummaryFields(b *textbuf.Buffer, snaps []SessionSnapshot, counts rpkiCounts) {
	established := 0
	for _, snap := range snaps {
		if snap.State == sessionEstablish {
			established++
		}
	}

	b.Str(`"vrp-count":`).Int(int64(counts.vrpIPv4 + counts.vrpIPv6))
	b.Str(`,"validation-enabled":`).Bool(rp.validationEnabled())
	b.Str(`,"sessions-total":`).Int(int64(len(snaps)))
	b.Str(`,"sessions-established":`).Int(int64(established))
	b.Str(`,"sessions-synced":`).Int(int64(syncedSessions(snaps)))
	b.Str(`,"aspa-enabled":`).Bool(rp.aspaEnabled.Load())
	b.Str(`,"aspa-records":`).Int(int64(counts.aspaRecords))
}

// appendCacheServers writes one row for each configured cache server with the
// core status fields.
func appendCacheServers(b *textbuf.Buffer, snaps []SessionSnapshot) {
	b.Str(`"cache-servers":[`)
	for i, snap := range snaps {
		if i > 0 {
			b.Byte(',')
		}
		b.Str(`{"address":"`).Str(snap.Address).Byte('"')
		b.Str(`,"port":`).Uint16(snap.Port)
		b.Str(`,"state":"`).Str(snap.State).Byte('"')
		b.Str(`,"synced":`).Bool(snap.Synced)
		b.Str(`,"version":`).Uint8(snap.Version)
		b.Byte('}')
	}
	b.Byte(']')
}

// summaryCommand answers `show bgp rpki | summary`. Its VRP and ASPA counts
// are of the data the `| limit` typed before the view selects (countsOf).
func (rp *rPKIPlugin) summaryCommand(filter rpkiLimitFilter) (string, any, error) {
	b := textbuf.Get()
	defer b.Release()
	b.Byte('{')
	rp.appendSummaryFields(b, rp.snapshots(), rp.countsOf(filter))
	b.Byte('}')
	return statusDone, json.RawMessage(b.String()), nil
}

func (rp *rPKIPlugin) validateCommand(args []string) (string, any, error) {
	if len(args) < 2 {
		return statusError, "", fmt.Errorf("usage: rpki validate <prefix> <origin-asn>")
	}

	_, ipnet, err := net.ParseCIDR(args[0])
	if err != nil {
		return statusError, "", fmt.Errorf("invalid prefix: %s", args[0])
	}
	prefix := ipnet.String()

	// asn.Parse reads all three RFC 5396 spellings, so an operator validates
	// the origin they read on a show output.
	originAS, err := asn.Parse(args[1])
	if err != nil {
		return statusError, "", fmt.Errorf("invalid ASN: %s", args[1])
	}

	state := rp.cache.Validate(prefix, originAS)
	covering := rp.cache.Lookup(prefix)

	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"prefix":"`).Str(prefix).Byte('"')
	b.Str(`,"origin-asn":`).Str(asn.JSONValue(originAS))
	b.Str(`,"state":"`).Str(validationStateString(state)).Byte('"')
	// "not-found" from a cache that never synced is not a verdict about the prefix.
	b.Str(`,"synced":`).Bool(syncedSessions(rp.snapshots()) > 0)
	b.Str(`,"covering-vrps":[`)
	for i, e := range covering {
		if i > 0 {
			b.Byte(',')
		}
		b.Str(`{"prefix":"`).Str(e.Prefix).Byte('"')
		b.Str(`,"max-length":`).Uint8(e.MaxLength)
		b.Str(`,"asn":`).Str(asn.JSONValue(e.ASN))
		b.Byte('}')
	}
	b.Str(`]}`)
	return statusDone, json.RawMessage(b.String()), nil
}
