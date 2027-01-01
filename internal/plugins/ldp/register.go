// Design: docs/architecture/ldp/mpls-ldp.md -- LDP component registration
// Related: wire.go -- LDP message codec
// Related: discovery.go -- adjacency table
// Related: session.go -- TCP session FSM
// Related: lib.go -- Label Information Base
// Related: events.go -- event bus handles
//
// Package ldp implements the Label Distribution Protocol (RFC 5036).
// LDP distributes MPLS labels between label-switching routers for
// FEC-to-label bindings using downstream unsolicited mode.
package ldp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/ipv4"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/metrics"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
	ldpyang "github.com/ze-software/ze/internal/plugins/ldp/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	loggerPtr   atomic.Pointer[slog.Logger]
	eventBusPtr atomic.Pointer[ze.EventBus]
)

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

func setEventBus(eb ze.EventBus) {
	if eb != nil {
		eventBusPtr.Store(&eb)
	}
}

func getEventBus() ze.EventBus {
	p := eventBusPtr.Load()
	if p == nil {
		return nil
	}
	return *p
}

type ldpMetrics struct {
	sessionsActive metrics.Gauge
	sessionsTotal  metrics.Counter
	bindingsActive metrics.Gauge
	bindingsTotal  metrics.Counter
	// helloSendErrors and helloDiscards count the two per-packet discovery
	// problems, per interface, which problems.go logs once per condition.
	helloSendErrors metrics.CounterVec
	helloDiscards   metrics.CounterVec
}

var ldpMetricsPtr atomic.Pointer[ldpMetrics]

func setMetricsRegistry(reg metrics.Registry) {
	m := &ldpMetrics{
		sessionsActive: reg.Gauge("ze_ldp_sessions_active", "Current number of active LDP sessions."),
		sessionsTotal:  reg.Counter("ze_ldp_sessions_total", "Total LDP sessions established."),
		bindingsActive: reg.Gauge("ze_ldp_bindings_active", "Current number of label bindings in LIB."),
		bindingsTotal:  reg.Counter("ze_ldp_bindings_total", "Total label bindings received."),
		helloSendErrors: reg.CounterVec("ze_ldp_hello_send_errors_total",
			"Hello messages LDP failed to send, per interface.", []string{"interface"}),
		helloDiscards: reg.CounterVec("ze_ldp_hello_discards_total",
			"Malformed Hello datagrams LDP discarded, per interface.", []string{"interface"}),
	}
	ldpMetricsPtr.Store(m)
	ldpPanics().guard.SetMetricsRegistry(reg)
}

type ldpConfig struct {
	LSRID         netip.Addr
	HelloInterval time.Duration
	HelloHoldTime time.Duration
	KeepaliveTime time.Duration
	Interfaces    []string
	TransportAddr netip.Addr
	// HopCountMax is the configured maximum allowable hop count of RFC 5036
	// Section 3.4.4.1, the ldp/hop-count-max leaf.
	HopCountMax uint8
}

// DefaultHopCountMax is the hop-count-max leaf's default. The HC Value is one
// octet and 0 means "unknown" (RFC 5036 Section 3.4.4.1), so 254 leaves one
// value above it for the check to refuse, and it is the ceiling FRR and Cisco
// IOS configure.
const DefaultHopCountMax uint8 = 254

// configNumber coerces a config-tree scalar to a float64. Tree.ToMap renders
// every YANG leaf as a JSON string (e.g. "5"), so a numeric leaf arrives as a
// string here, not a JSON number. We accept both for robustness.
func configNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case string:
		f, err := strconv.ParseFloat(n, 64)
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func parseLDPConfig(sections []sdk.ConfigSection) (ldpConfig, error) {
	cfg := ldpConfig{
		HelloInterval: DefaultHelloInterval,
		HelloHoldTime: DefaultHelloHoldTime,
		KeepaliveTime: DefaultKeepaliveTime,
		HopCountMax:   DefaultHopCountMax,
	}
	for _, sec := range sections {
		if sec.Root != configRoot || sec.Data == "" {
			continue
		}
		// BuildPluginConfigSections wraps the subtree under its root key, so the
		// delivered JSON is {"ldp": {...}}. Unwrap before reading leaves.
		var wrapper map[string]any
		if err := json.Unmarshal([]byte(sec.Data), &wrapper); err != nil {
			return cfg, fmt.Errorf("ldp: invalid config JSON: %w", err)
		}
		tree, _ := wrapper[configRoot].(map[string]any)
		if tree == nil {
			continue
		}
		if v, ok := tree[fieldLSRID].(string); ok {
			addr, err := netip.ParseAddr(v)
			if err != nil {
				return cfg, fmt.Errorf("ldp: invalid lsr-id: %w", err)
			}
			cfg.LSRID = addr
		}
		if v, ok := tree["transport-address"].(string); ok {
			addr, err := netip.ParseAddr(v)
			if err != nil {
				return cfg, fmt.Errorf("ldp: invalid transport-address: %w", err)
			}
			cfg.TransportAddr = addr
		}
		if v, ok := configNumber(tree["hello-interval"]); ok && v > 0 {
			cfg.HelloInterval = time.Duration(v) * time.Second
		}
		if v, ok := configNumber(tree["hello-hold-time"]); ok && v > 0 {
			cfg.HelloHoldTime = time.Duration(v) * time.Second
		}
		if v, ok := configNumber(tree["keepalive-time"]); ok && v > 0 {
			cfg.KeepaliveTime = time.Duration(v) * time.Second
		}
		if v, ok := configNumber(tree["hop-count-max"]); ok && v > 0 && v <= 255 {
			cfg.HopCountMax = uint8(v)
		}
		cfg.Interfaces = append(cfg.Interfaces, configvalue.LeafList(tree["interfaces"])...)
	}
	return cfg, nil
}

// pluginName is the name this plugin registers under, and configRoot is the
// YANG container it reads. They hold the same text as the event Namespace and
// name three different things: a rename of one renames none of the others.
const (
	pluginName = "ldp"
	configRoot = "ldp"
)

const bindingEmitTimeout = 5 * time.Second

func ldpSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: Namespace + ":" + EventSessionUp},
		{Message: Namespace + ":" + EventSessionDown},
		{Message: Namespace + ":" + EventLabelBind},
		{Message: mplsfibevents.Namespace + ":" + mplsfibevents.EventEntry},
		{Message: mplsfibevents.Namespace + ":" + mplsfibevents.EventLabelBinding},
	}
}

func ldpReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: mplsfibevents.Namespace + ":" + mplsfibevents.EventBindingReplayRequest},
	}
}

func registerLDP() {
	_ = events.RegisterNamespace(Namespace, EventSessionUp, EventSessionDown, EventLabelBind)
	registerLDPDiagnosticCodes()

	reg := registry.Registration{
		Name:         pluginName,
		Description:  "Label Distribution Protocol (RFC 5036): MPLS label distribution",
		Features:     "yang",
		YANG:         ldpyang.ZeLDPConf,
		ConfigRoots:  []string{configRoot},
		Dependencies: []string{"sysctl"},
		// LDP's label entries reach forwarding only through the writer of the
		// data plane `interface { backend }` selects (fib-kernel on kernel,
		// fib-vpp on VPP), so the engine resolves and loads that writer. Naming
		// fib-kernel here would load the kernel writer on a VPP deployment.
		NeedsDataPlane: true,
		Sends:          ldpSends(),
		Receives:       ldpReceives(),
		RunEngine:      runLDPEngine,
		Commands:       commandDecls(),
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			setMetricsRegistry(reg)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
		},
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         "ldp-port",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        720,
			Dependencies: []string{pluginName},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorLDPPortUnavailable},
			Check:        checkLDPPort,
		}},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.ConfigLogger = func(level string) {
			setLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: ldp: registration failed: " + err.Error())
	}
}

func init() { registerLDP() }

func runLDPEngine(conn net.Conn) int {
	log := logger()
	log.Debug("ldp engine starting")

	p := sdk.NewWithConn(pluginName, conn)
	defer func() { _ = p.Close() }()

	lib := newLIB()
	adjTable := newAdjacencyTable()

	var activeCfg ldpConfig
	var pendingCfg ldpConfig
	var havePending bool
	var sessionsMu sync.Mutex
	sessions := make(map[string]*Session)
	// retries holds the setup backoff per adjacency key; sessionsMu guards it too.
	retries := make(map[string]*setupRetry)
	var fib *ldpFIB
	// unsubReplay ends fib's answer to label replay requests; nil until
	// OnStarted subscribes it.
	var unsubReplay func()
	var discoveryMgr *discoveryManager
	var issues *issuequeue.Queue
	var initialized bool
	var mgrMu sync.Mutex // guards activeCfg/pendingCfg/havePending, discoveryMgr, fib, unsubReplay, issues, initialized

	// ensureInitialized starts the plugin report queue once after Stage 1
	// succeeds (guarded against Stage 2 configure redelivery).
	ensureInitialized := func() {
		mgrMu.Lock()
		if !initialized {
			initialized = true
			// LDP's problems reach the daemon's report bus through p behind the
			// plugin report queue (problems.go), so no discovery or session
			// goroutine waits for the daemon.
			issues = issuequeue.Start(p)
			issueQueue.Store(issues)
		}
		mgrMu.Unlock()
	}

	// Deferred after p.Close so sessions stop, local egress pops withdraw, and
	// issues drains before p closes.
	defer func() {
		mgrMu.Lock()
		if !initialized {
			mgrMu.Unlock()
			return
		}
		q := issues
		unsub := unsubReplay
		unsubReplay = nil
		labelFIB := fib
		mgrMu.Unlock()

		sessionsMu.Lock()
		for _, sess := range sessions {
			sess.Stop()
		}
		sessionsMu.Unlock()

		// Stop answering replay requests before the withdrawals, so a writer
		// that opens now is not handed entries LDP is about to remove.
		if unsub != nil {
			unsub()
		}
		// Withdraw any remaining remote peer bindings from sysrib (idempotent
		// with OnBye) and withdraw the egress pop entries this LSR programmed
		// for its local FECs so neither sysrib nor the data plane's writer
		// retains stale label state after the engine exits.
		withdrawAllPeerBindings(labelFIB, lib)
		if labelFIB != nil {
			for _, lb := range lib.localBindings() {
				labelFIB.removePop(lb.FEC, lb.Label)
			}
		}
		if q != nil {
			issueQueue.CompareAndSwap(q, nil)
			q.Stop()
		}
	}()

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, err := parseLDPConfig(sections)
		if err != nil {
			return err
		}
		// Stash the validated config so OnConfigApply (the reload-commit step) can
		// reconcile discovery to it. OnConfigure is the startup-only delivery.
		mgrMu.Lock()
		pendingCfg = cfg
		havePending = true
		mgrMu.Unlock()
		return nil
	})

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, err := parseLDPConfig(sections)
		if err != nil {
			return err
		}
		ensureInitialized()
		mgrMu.Lock()
		activeCfg = cfg
		mgrMu.Unlock()
		return nil
	})

	// OnConfigApply is the reload-pipeline commit step (OnConfigure does not fire
	// on reload). Adopt the verified pending config and reconcile discovery so an
	// added/removed LDP interface starts/stops without restarting the engine (AC-9).
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		mgrMu.Lock()
		if havePending {
			activeCfg = pendingCfg
			havePending = false
		}
		cfg := activeCfg
		mgr := discoveryMgr
		mgrMu.Unlock()
		if mgr != nil {
			mgr.reconcile(cfg)
		}
		return nil
	})

	p.OnStarted(func(ctx context.Context) error {
		ensureInitialized()
		mgrMu.Lock()
		cfg := activeCfg
		mgrMu.Unlock()
		if !cfg.LSRID.IsValid() {
			log.Warn("ldp: no lsr-id configured, engine idle")
			return nil
		}

		var lsrID [4]byte
		if cfg.LSRID.Is4() {
			lsrID = cfg.LSRID.As4()
		}

		// State the timers the engine will use, so an operator can read back the
		// Hello pacing of each link and the KeepAlive Time each new session
		// proposes (RFC 5036 Section 3.5.3).
		log.Info("ldp: engine started", fieldLSRID, cfg.LSRID,
			"hello-interval", cfg.HelloInterval, "hello-hold-time", cfg.HelloHoldTime,
			"keepalive-time", cfg.KeepaliveTime)

		// Published under mgrMu: the doctor and event callbacks read fib from
		// their own goroutines. Binding events go through p.EmitEvent so both
		// internal and forked placements deliver (mpls-fib, label-binding) to
		// sysrib identically.
		emitBindings := func(batch *mplsfibevents.LabelBindingBatch) error {
			raw, err := json.Marshal(batch)
			if err != nil {
				return err
			}
			emitCtx, emitCancel := context.WithTimeout(context.Background(), bindingEmitTimeout)
			defer emitCancel()
			_, err = p.EmitEvent(emitCtx, mplsfibevents.Namespace, mplsfibevents.EventLabelBinding, "", "", string(raw))
			return err
		}
		mgrMu.Lock()
		fib = newLDPFIBWithBindingEmitter(getEventBus(), log, emitBindings)
		labelFIB := fib
		mgrMu.Unlock()
		// A label writer that opens after this point (VPP connects late, or
		// reconnects with an empty FIB) asks for every entry LDP wants
		// installed; subscribe before the first pop so no request is missed.
		if eb := getEventBus(); eb != nil {
			unsub := mplsfibevents.ReplayRequest.Subscribe(eb, labelFIB.replay)
			mgrMu.Lock()
			if unsubReplay != nil {
				unsubReplay()
			}
			unsubReplay = unsub
			mgrMu.Unlock()
		}

		// AC-3: originate label bindings for the FECs this LSR is egress for
		// (its LSR-ID and connected prefixes). Allocate a stable local label per
		// FEC and program its egress pop now; the bindings are advertised to each
		// session once it reaches the operational state.
		for _, fec := range localFECs(cfg.LSRID, connectedPrefixes(cfg.Interfaces, log)) {
			lb, err := lib.EnsureLocal(fec)
			if err != nil {
				log.Error("ldp: FEC not originated: no local label is free, and RFC 3031 Section 3.14 forbids sharing one; originate fewer FECs (fewer connected prefixes on LDP interfaces)",
					"fec", fec, "error", err)
				continue
			}
			labelFIB.programPop(fec, lb.Label)
		}
		lib.SetLocalAddresses(localAddresses(cfg.LSRID, cfg.TransportAddr, cfg.Interfaces, log))

		startFn := func(ifctx context.Context, ifName string, c ldpConfig) {
			discoverOnInterface(ifctx, log, c, lsrID, ifName, adjTable, func(adj *Adjacency) {
				// Read the KeepAlive Time in force now rather than the copy this
				// discovery goroutine started with. reconcile leaves a running
				// interface alone, so a reload that changes only the timer reaches
				// no session otherwise. RFC 5036 Section 3.5.3 negotiates the value
				// once per session, so it is read once, when the session opens.
				mgrMu.Lock()
				keepalive := activeCfg.KeepaliveTime
				mgrMu.Unlock()
				// c.TransportAddr, not the address the engine started with: the TCP
				// source address must be the one this interface's Hellos advertise,
				// which discoverOnInterface takes from the same c.
				startSessionForAdj(ctx, log, adj, lsrID, c.TransportAddr, keepalive, c.HopCountMax, lib, sessions, retries, &sessionsMu, labelFIB)
			})
		}
		mgr := newDiscoveryManager(ctx, log, startFn)
		mgrMu.Lock()
		discoveryMgr = mgr
		mgrMu.Unlock()
		mgr.reconcile(cfg)

		go runAdjacencyExpiry(ctx, log, adjTable, sessions, retries, &sessionsMu)

		return nil
	})

	p.OnExecuteCommand(func(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		switch command {
		case cmdShowNeighbor:
			return "done", showNeighbors(adjTable, sessions, &sessionsMu), nil
		case cmdShowBinding:
			return "done", showBindings(lib), nil
		default:
			return "error", "", fmt.Errorf("unknown command: %s", command)
		}
	})

	// The ldp-label-entries check reads the refusals LDP's own process holds,
	// so it is answered here, internal and forked alike. Before OnStarted, or
	// with no lsr-id, LDP applied no entry, so it has nothing to report.
	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		if name != labelEntriesCheckName {
			return nil, fmt.Errorf("unknown ldp doctor check %s", name)
		}
		mgrMu.Lock()
		labelFIB := fib
		mgrMu.Unlock()
		if labelFIB == nil {
			return nil, nil
		}
		return labelFIB.labelDoctorFindings(), nil
	})

	// Answer (mpls-fib, binding-replay-request) over the SDK event envelope so
	// late or restarted sysrib instances receive every active remote binding
	// identically in internal and forked modes.
	p.OnEvent(func(text string) error {
		mgrMu.Lock()
		labelFIB := fib
		mgrMu.Unlock()
		return handleBindingReplayEvent(labelFIB, lib, text)
	})

	// Withdraw every peer's remote label bindings from sysrib while the plugin
	// RPC connection is still open on graceful stop.
	p.OnBye(func(_ string) error {
		mgrMu.Lock()
		labelFIB := fib
		mgrMu.Unlock()
		withdrawAllPeerBindings(labelFIB, lib)
		return nil
	})

	p.SetEventFormat("json")
	p.SetEnvelope(true)

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, sdkRegistration())
	if err != nil {
		log.Error("ldp engine failed", "error", err)
		return 1
	}

	return 0
}

func sdkRegistration() *sdk.Registration {
	return &sdk.Registration{
		WantsConfig:  []string{configRoot},
		VerifyBudget: 1,
		ApplyBudget:  1,
		Commands:     commandDecls(),
		Sends:        ldpSends(),
		Receives:     ldpReceives(),
		DoctorChecks: []rpc.DoctorCheckDecl{labelEntriesCheckDecl},
	}
}

// connectedPrefixes collects the advertisable connected prefixes across the
// configured LDP interfaces, logging (but not failing on) interfaces it cannot read.
func connectedPrefixes(ifaces []string, log *slog.Logger) []netip.Prefix {
	var out []netip.Prefix
	for _, name := range ifaces {
		prefixes, err := interfacePrefixes(name)
		if err != nil {
			log.Warn("ldp: cannot read interface addresses, LDP advertises no label for its connected prefixes",
				"interface", name, "error", err, "fix", ifaceReadFix(err, name))
			continue
		}
		out = append(out, prefixes...)
	}
	return out
}

func emitSessionEvent(eb ze.EventBus, log *slog.Logger, handle *events.Event[*SessionEvent], evt *SessionEvent) {
	if eb == nil {
		return
	}
	if _, err := handle.Emit(eb, evt); err != nil {
		log.Warn("ldp: event emit failed", "event", handle.EventType(), "error", err)
	}
}

func emitLabelEvent(eb ze.EventBus, log *slog.Logger, evt *labelBindEvent) {
	if eb == nil {
		return
	}
	if _, err := LabelBind.Emit(eb, evt); err != nil {
		log.Warn("ldp: label-bind emit failed", "error", err)
	}
}

// ldpSessionDialer builds the TCP dialer for an outbound LDP session. When the
// local transport address is configured (valid), it is bound as the source so
// the session originates from the address advertised in this LSR's LDP Hellos
// (RFC 5036: the transport address determines the TCP session). When unset, the
// OS selects the source (unchanged behavior).
func ldpSessionDialer(localTransport netip.Addr) *network.RealDialer {
	dialer := &network.RealDialer{Timeout: 5 * time.Second}
	if localTransport.IsValid() {
		dialer.LocalAddr = &net.TCPAddr{IP: localTransport.AsSlice()}
	}
	return dialer
}

// dialSession opens the TCP connection of an outbound LDP session to address,
// from localTransport when it is valid. It is a package var so tests can
// substitute an in-memory connection and drive startSessionForAdj end to end
// without the privileged port 646, as listenDiscovery does for discovery.
var dialSession = func(ctx context.Context, localTransport netip.Addr, address string) (net.Conn, error) {
	return ldpSessionDialer(localTransport).DialContext(ctx, "tcp", address)
}

// sessionConfigForAdj builds the parameters a session with adj is created with.
// lsrID and keepalive come from the LDP config, the rest from the neighbor's
// Hello. Label space 0 is the platform-wide label space: ze runs no per-interface
// label space, so it proposes 0 in every LDP Identifier it sends.
func sessionConfigForAdj(lsrID [4]byte, keepalive time.Duration, adj *Adjacency) SessionConfig {
	return SessionConfig{
		LocalLSRID:      lsrID,
		LocalLabelSpace: 0,
		PeerLSRID:       adj.PeerLSRID,
		PeerLabelSpace:  adj.PeerLabelSpace,
		PeerAddr:        adj.TransportAddr,
		KeepaliveTime:   keepalive,
	}
}

// Session setup backoff.
//
// RFC 5036 Section 2.5.3: "An LSR MUST throttle its session setup retry
// attempts with an exponential backoff in situations where Initialization
// messages are being NAK'd."
//
// RFC 5036 Section 2.5.3: "The session establishment setup attempt following a
// NAK'd Initialization message MUST be delayed no less than 15 seconds, and
// subsequent delays MUST grow to a maximum delay of no less than 2 minutes."
//
// Ze applies the same backoff to every setup attempt that ends before the
// session is operational, a refused TCP connect included: the RFC binds the NAK
// case and permits the rest, and one rule keeps a dead peer from being dialed on
// every Hello. A session that reached operational releases it (the onDone
// closure in startSessionForAdj), and so does the adjacency expiring
// (expireAdjacencies).
const (
	setupRetryDelayMin = 15 * time.Second
	setupRetryDelayMax = 2 * time.Minute
)

// setupRetry is the backoff state of one adjacency's session setup attempts.
// The engine keeps one per adjacency key while attempts fail and drops it when
// a session that reached operational ends, or when the adjacency expires.
type setupRetry struct {
	dialing   bool          // an attempt's TCP connect is running
	delay     time.Duration // the delay the last failure imposed; 0 before the first
	notBefore time.Time     // the earliest time the next attempt is allowed
}

// failed records one failed setup attempt at now and returns the delay the next
// attempt waits: setupRetryDelayMin first, doubling to setupRetryDelayMax.
func (r *setupRetry) failed(now time.Time) time.Duration {
	if r.delay == 0 {
		r.delay = setupRetryDelayMin
	} else {
		r.delay *= 2
	}
	if r.delay > setupRetryDelayMax {
		r.delay = setupRetryDelayMax
	}
	r.notBefore = now.Add(r.delay)
	return r.delay
}

// allows reports whether a setup attempt at now is permitted. It refuses a second
// attempt while the connect of the first one runs.
func (r *setupRetry) allows(now time.Time) bool {
	if r.dialing {
		return false
	}
	return !now.Before(r.notBefore)
}

// recordSetupFailure notes that the attempt for key failed at now, creating the
// backoff entry on the first failure. The caller MUST hold sessionsMu.
func recordSetupFailure(log *slog.Logger, retries map[string]*setupRetry, key string, now time.Time) {
	r := retries[key]
	if r == nil {
		r = &setupRetry{}
		retries[key] = r
	}
	delay := r.failed(now)
	log.Info("ldp: session setup failed, next attempt delayed", "peer", key, "delay", delay)
}

// sessionUpEvent is the SessionUp a session opened for adj publishes when it
// reaches the operational state: the discovering adjacency's interface and LDP
// Identifier, so an interface-scoped consumer such as LDP-IGP synchronization
// (RFC 5443 Section 2) learns which link has its session.
func sessionUpEvent(adj *Adjacency, key string) *SessionEvent {
	return &SessionEvent{
		PeerAddress:   adj.TransportAddr.String(),
		LDPIdentifier: key,
		SessionState:  StateOperational.String(),
		Interface:     adj.Interface,
	}
}

// setupDialsMax bounds the TCP connects that run at once. Each Hello can name an
// address that never answers, and each connect then holds a socket until the
// dialer's timeout.
const setupDialsMax = 64

// dialsRunning counts the attempts whose TCP connect runs. The caller MUST hold
// sessionsMu.
func dialsRunning(retries map[string]*setupRetry) int {
	running := 0
	for _, r := range retries {
		if r.dialing {
			running++
		}
	}
	return running
}

// startSessionForAdj starts the session for adj unless one exists or the setup
// backoff for it has not elapsed. Discovery calls it on every Hello from adj, so
// the Hello cadence is the retry timer and a dead adjacency retries nothing.
//
// It returns before the TCP connect, which runs on a goroutine of its own. A
// Hello names the address, so a connect on the discovery goroutine, or with
// sessionsMu held, would let one Hello stop every other neighbor.
func startSessionForAdj(ctx context.Context, log *slog.Logger, adj *Adjacency, lsrID [4]byte, localTransport netip.Addr, keepalive time.Duration, hopCountMax uint8, lib *LIB, sessions map[string]*Session, retries map[string]*setupRetry, sessionsMu *sync.Mutex, fib *ldpFIB) {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	key := AdjacencyKey(adj.PeerLSRID, adj.PeerLabelSpace)
	if _, exists := sessions[key]; exists {
		return
	}
	attempt, pending := retries[key]
	if pending && !attempt.allows(time.Now()) {
		return
	}
	if dialsRunning(retries) >= setupDialsMax {
		log.Debug("ldp: session setup waits for the neighbor's next Hello, too many connects run", "peer", key)
		return
	}
	if !pending {
		attempt = &setupRetry{}
		retries[key] = attempt
	}
	attempt.dialing = true
	// The adjacency is copied, because discovery updates it on the next Hello.
	peer := *adj
	go openSession(ctx, log, &peer, attempt, lsrID, localTransport, keepalive, hopCountMax, lib, sessions, retries, sessionsMu, fib)
}

// openSession connects to adj and starts its session. attempt is the entry of
// retries that startSessionForAdj marked as dialing for it.
func openSession(ctx context.Context, log *slog.Logger, adj *Adjacency, attempt *setupRetry, lsrID [4]byte, localTransport netip.Addr, keepalive time.Duration, hopCountMax uint8, lib *LIB, sessions map[string]*Session, retries map[string]*setupRetry, sessionsMu *sync.Mutex, fib *ldpFIB) {
	key := AdjacencyKey(adj.PeerLSRID, adj.PeerLabelSpace)
	tcpAddr := net.TCPAddr{
		IP:   adj.TransportAddr.AsSlice(),
		Port: ldpSessionPort,
	}
	tcpConn, err := dialSession(ctx, localTransport, tcpAddr.String())

	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	attempt.dialing = false
	// The adjacency expired during the connect (expireAdjacencies), so the
	// session has no Hello adjacency to belong to.
	if retries[key] != attempt {
		if err == nil {
			_ = tcpConn.Close() //nolint:errcheck // nothing was written, and no session owns the connection
		}
		return
	}
	if err != nil {
		log.Warn("ldp: TCP connect failed", "peer", adj.TransportAddr, "error", err)
		recordSetupFailure(log, retries, key, time.Now())
		return
	}
	if attempt.delay == 0 {
		delete(retries, key)
	}

	sessCfg := sessionConfigForAdj(lsrID, keepalive, adj)
	sessCfg.HopCountMax = hopCountMax
	sess := NewSession(tcpConn, sessCfg, lib, log)
	sessions[key] = sess

	if m := ldpMetricsPtr.Load(); m != nil {
		m.sessionsTotal.Inc()
		m.sessionsActive.Set(float64(len(sessions)))
	}

	peerAddr := adj.TransportAddr
	ifName := adj.Interface
	go runSession(ctx, log, sess, lib, key, fib, sessionUpEvent(adj, key), func(operational bool) {
		sessionsMu.Lock()
		delete(sessions, key)
		switch {
		case operational:
			// RFC 5036 Section 2.5.3: "After such a configuration action, there
			// is no further need to throttle subsequent session establishment
			// attempts (until their Initialization messages are NAK'd)."
			// The session's Initialization was accepted, so the backoff its
			// failed predecessors built is released and the next Hello dials at once.
			delete(retries, key)
		case sess.endedByAdjacencyExpiry():
			// Not a failed attempt: expireAdjacencies already dropped the backoff,
			// which belongs to the adjacency, and writing it back would delay a
			// neighbor rediscovered later.
		default:
			// A session that ended before it was operational is a failed setup
			// attempt: an Initialization NAK'd by either side, or a transport that
			// closed during the exchange.
			recordSetupFailure(log, retries, key, time.Now())
		}
		if m := ldpMetricsPtr.Load(); m != nil {
			m.sessionsActive.Set(float64(len(sessions)))
		}
		sessionsMu.Unlock()

		// Remove the peer's bindings from the LIB and emit a single
		// (mpls-fib, label-binding) withdraw-peer so sysrib drops every binding
		// from this peer in one step. It runs on every end: for a session that
		// never reached operational it finds no binding and emits nothing.
		removed := reconcilePeerDown(fib, lib, key, log)
		eb := getEventBus()
		// SessionDown answers the SessionUp the session published when it became
		// operational, and nothing else: an attempt that never published one ends
		// silently, so a reader such as OSPF LDP-IGP synchronization, which keys
		// its state by interface, never loses a link for a setup that failed.
		if operational {
			emitSessionEvent(eb, log, SessionDown, &SessionEvent{
				PeerAddress:   peerAddr.String(),
				LDPIdentifier: key,
				SessionState:  StateNonExistent.String(),
				Interface:     ifName,
			})
		}
		for _, b := range removed {
			emitLabelEvent(eb, log, &labelBindEvent{
				FEC:      b.FEC.String(),
				Label:    b.Label,
				PeerAddr: b.PeerAddr.String(),
				Action:   "withdraw",
			})
		}
	})
}

// ldpInterfaceRetry is how often discovery re-checks for a configured interface
// that is not yet present.
const ldpInterfaceRetry = 5 * time.Second

// waitForInterface resolves the logical name ifName, retrying until it appears
// or ctx is canceled (returns nil on cancellation). It translates the logical
// name to its kernel device through the shared iface resolver (honoring the
// os-name / mac-match selectors), then fetches the real *net.Interface the
// stdlib multicast calls need. iface.Subscribe wakes it the moment the device
// appears, so LDP recovers promptly when a configured interface comes up after
// the engine starts; the retry timer is a bootstrap fallback in case an event
// is missed (the resolver drops events on a full channel). The "not available"
// warning is logged once, then demoted to debug, so a permanently-misconfigured
// interface name does not spam the log every retry. Both lines carry the reason
// the attempt failed, so an operator can tell a missing device from a missing
// iface backend.
func waitForInterface(ctx context.Context, log *slog.Logger, ifName string, retry time.Duration) *net.Interface {
	events, cancelSub := subscribeDiscovery(ifName)
	defer cancelSub()
	return waitForInterfaceEvents(ctx, log, ifName, retry, events)
}

func waitForInterfaceEvents(ctx context.Context, log *slog.Logger, ifName string, retry time.Duration, events <-chan iface.LinkEvent) *net.Interface {
	warned := false
	for {
		ifi, err := resolveDiscoveryInterface(ifName)
		if err == nil {
			return ifi
		}
		if warned {
			log.Debug("ldp: discovery interface still not available", "interface", ifName, "error", err)
		} else {
			log.Warn("ldp: discovery interface not available, LDP sends no Hello on it until it is; retrying",
				"interface", ifName, "retry", retry, "error", err, "fix", ifaceReadFix(err, ifName))
			warned = true
		}
		timer := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case _, ok := <-events:
			if !ok {
				events = nil
				select {
				case <-ctx.Done():
					timer.Stop()
					return nil
				case <-timer.C:
				}
				continue
			}
			timer.Stop()
		case <-timer.C:
		}
	}
}

// subscribeDiscovery subscribes to interface link events for Basic Discovery.
// It is a package var so tests can drive link events into discoverOnInterface
// without netlink or EventBus wiring.
var subscribeDiscovery = iface.Subscribe

// lookupDiscoveryInterface overrides net.InterfaceByName in unit tests so
// control-plane resolution tests can verify the resolved Linux device name
// without creating a kernel TAP interface.
var lookupDiscoveryInterface func(name string) (*net.Interface, error)

// resolveDiscoveryInterface returns the Linux control-plane device that backs
// the logical interface ifName, as the *net.Interface the stdlib multicast
// calls need. On VPP this resolves the LCP TAP's Linux device name in Ze's
// network namespace and refuses cleanly when no LCP pair exists.
func resolveDiscoveryInterface(ifName string) (*net.Interface, error) {
	// An LDP-only config has no interface{} block, and the iface component
	// loads its backend from THAT block alone. Without one,
	// iface.ResolveLinuxControl fails "iface: no backend loaded" on every retry
	// and LDP sends no Hello. See interfacePrefixes (local.go) for the full
	// reasoning.
	if err := ensureIfaceBackend(); err != nil {
		return nil, fmt.Errorf("interface %s: %w: %w", ifName, errIfaceBackendUnavailable, err)
	}
	dev, err := iface.ResolveLinuxControl(ifName)
	if err != nil {
		return nil, fmt.Errorf("resolve interface %s: %w", ifName, err)
	}
	var ifi *net.Interface
	if lookupDiscoveryInterface == nil {
		ifi, err = net.InterfaceByName(dev.Name)
	} else {
		ifi, err = lookupDiscoveryInterface(dev.Name)
	}
	if err != nil {
		return nil, fmt.Errorf("interface %s (device %s): %w", ifName, dev.Name, err)
	}
	return ifi, nil
}

// listenDiscovery opens the per-interface multicast UDP socket for Basic Discovery.
// It is a package var so tests can substitute a loopback socket and drive
// discoverOnInterface end-to-end without multicast joins or the privileged port 646.
var listenDiscovery = func(ifi *net.Interface, addr *net.UDPAddr) (*net.UDPConn, error) {
	return net.ListenMulticastUDP("udp4", ifi, addr)
}

func openDiscoverySocket(log *slog.Logger, ifi *net.Interface, multicastAddr *net.UDPAddr, ifName string) (*net.UDPConn, error) {
	udpConn, err := listenDiscovery(ifi, multicastAddr)
	if err != nil {
		return nil, err
	}
	// Pin multicast egress to this link and use TTL 1 (RFC 5036 Section 2.4.1:
	// Basic Discovery Hellos are link-scoped), so Hellos leave on the LDP
	// interface rather than the system-default multicast interface.
	if ifi != nil {
		pc := ipv4.NewPacketConn(udpConn)
		if err := pc.SetMulticastInterface(ifi); err != nil {
			log.Warn("ldp: cannot set multicast egress interface", "interface", ifName, "error", err)
		}
		// refuse-by-default: guards multicastAddr -- 224.0.0.2 is link-local and no router forwards it (RFC 5771), and the kernel's default multicast TTL is already 1, so a failed set leaves the Hellos link-scoped and gives nobody anything to act on
		if err := pc.SetMulticastTTL(1); err != nil {
			log.Debug("ldp: cannot set multicast TTL", "interface", ifName, "error", err)
		}
	}
	return udpConn, nil
}

func closeDiscoveryConn(log *slog.Logger, conn *net.UDPConn, ifName string) {
	if conn == nil {
		return
	}
	err := conn.Close()
	if err == nil {
		return
	}
	if errors.Is(err, net.ErrClosed) {
		return
	}
	// refuse-by-default: guards readDiscovery -- discovery is stopping or moving to a replacement socket, so nobody can act on a failed close, and readDiscovery's one-second read deadline still ends the reader on a canceled ctx
	log.Debug("ldp: UDP close error", "interface", ifName, "error", err)
}

// discoverOnInterface sends and receives multicast Hellos on a single interface
// (ifName ""), the system-assigned multicast interface). For a named interface
// it keeps subscribeDiscovery active for its lifetime so a recreated control
// device (such as a VPP LCP TAP after a VPP restart) rebinds to a new
// multicast socket on the new kernel ifindex before closing the old one,
// leaving adjacencies and established sessions untouched.
func discoverOnInterface(ctx context.Context, log *slog.Logger, cfg ldpConfig, lsrID [4]byte, ifName string, adjTable *AdjacencyTable, onAdjHello func(*Adjacency)) {
	// The Hellos sent below propose this hold time, so no adjacency lasts longer
	// without another Hello (negotiatedHoldTime).
	adjTable.setHoldTime(cfg.HelloHoldTime)
	multicastAddr := &net.UDPAddr{
		IP:   net.IPv4(224, 0, 0, 2),
		Port: ldpHelloPort,
	}

	var (
		ifi            *net.Interface
		events         <-chan iface.LinkEvent
		currentIfIndex int
	)
	if ifName != "" {
		var cancelSub func()
		events, cancelSub = subscribeDiscovery(ifName)
		defer cancelSub()
		// An LDP interface may not exist (or be up) yet at startup, and can flap;
		// retry until it appears rather than abandoning discovery for its lifetime.
		ifi = waitForInterfaceEvents(ctx, log, ifName, ldpInterfaceRetry, events)
		if ifi == nil {
			return // context canceled before the interface appeared
		}
		currentIfIndex = ifi.Index
	}

	udpConn, err := openDiscoverySocket(log, ifi, multicastAddr, ifName)
	if err != nil {
		log.Error("ldp: failed to listen on multicast", "interface", ifName, "error", err)
		return
	}
	defer func() { closeDiscoveryConn(log, udpConn, ifName) }()

	// helloSend is this interface's Hello send record. Its warning is cleared
	// when discovery here ends, and so is the interface's discard record, which
	// keeps both bounded by the configured interfaces.
	helloSend := newHelloSendHealth(ifName)
	defer helloSend.stop(log)
	defer adjTable.discards.forget(ifName)

	helloTicker := time.NewTicker(cfg.HelloInterval)
	defer helloTicker.Stop()

	helloSend.observe(log, sendHello(udpConn, multicastAddr, lsrID, cfg))

	// Drain inbound Hellos in a dedicated reader goroutine, decoupled from the
	// send tick. Previously ReadFromUDP was gated behind the helloTicker select,
	// so the socket was drained only once per HelloInterval (5s) and one datagram
	// at a time: on a shared segment with N neighbors, N-1 Hellos per interval
	// were dropped, hold timers expired, and adjacencies flapped. The reader now
	// loops continuously on ReadFromUDP so every neighbor's Hello is consumed.
	// Models the ISIS readLoop (internal/plugins/isis/transport/backend_linux.go:196):
	// a receiver runs its own loop, uses its own buffer, and exits on socket
	// close / ctx cancel. sendHello stays on helloTicker below (net.UDPConn is
	// safe for one concurrent Read and Write), and AdjacencyTable is RWMutex-
	// guarded so processDiscoveryPacket -> Update races safely with the expiry sweep.
	readerDone := make(chan struct{})
	go readDiscoveryLoop(ctx, udpConn, lsrID, ifName, adjTable, onAdjHello, log, readerDone)

	var rebindC <-chan time.Time
	if ifName != "" {
		rebindTicker := time.NewTicker(ldpInterfaceRetry)
		defer rebindTicker.Stop()
		rebindC = rebindTicker.C
	}

	rebindWarned := false
	rebind := func() {
		if ctx.Err() != nil {
			return
		}
		newIfi, rerr := resolveDiscoveryInterface(ifName)
		if rerr != nil {
			if rebindWarned {
				log.Debug("ldp: discovery rebind resolve still failing, keeping existing socket",
					"interface", ifName, "ifindex", currentIfIndex, "error", rerr)
			} else {
				log.Warn("ldp: discovery control device not available during rebind, keeping existing socket and retrying",
					"code", codeDoctorLDPPortUnavailable, "interface", ifName, "ifindex", currentIfIndex, "error", rerr, "fix", ifaceReadFix(rerr, ifName))
				rebindWarned = true
			}
			return
		}
		rebindWarned = false
		if newIfi.Index <= 0 {
			log.Debug("ldp: discovery rebind resolved invalid ifindex, keeping existing socket",
				"interface", ifName, "ifindex", currentIfIndex, "resolved-ifindex", newIfi.Index)
			return
		}
		if newIfi.Index == currentIfIndex {
			return
		}

		newConn, lerr := openDiscoverySocket(log, newIfi, multicastAddr, ifName)
		if lerr != nil {
			log.Warn("ldp: discovery rebind failed to open new socket, keeping existing socket",
				"code", codeDoctorLDPPortUnavailable, "interface", ifName, "old-ifindex", currentIfIndex, "new-ifindex", newIfi.Index, "error", lerr)
			return
		}

		oldConn := udpConn
		oldReaderDone := readerDone
		oldIfIndex := currentIfIndex

		newReaderDone := make(chan struct{})
		go readDiscoveryLoop(ctx, newConn, lsrID, ifName, adjTable, onAdjHello, log, newReaderDone)

		udpConn = newConn
		readerDone = newReaderDone
		currentIfIndex = newIfi.Index

		// Close the old socket only after the replacement socket and reader are
		// running, then join the old reader so neither goroutine nor fd leaks.
		closeDiscoveryConn(log, oldConn, ifName)
		<-oldReaderDone

		log.Info("ldp: discovery rebound to moved control device",
			"interface", ifName, "device", newIfi.Name, "old-ifindex", oldIfIndex, "new-ifindex", currentIfIndex)
	}

	for {
		select {
		case <-ctx.Done():
			// Close the socket to unblock a blocked ReadFromUDP immediately, then
			// wait for the reader to exit so neither the goroutine nor the socket
			// leaks across a config reload / shutdown.
			closeDiscoveryConn(log, udpConn, ifName)
			<-readerDone
			return
		case <-helloTicker.C:
			helloSend.observe(log, sendHello(udpConn, multicastAddr, lsrID, cfg))
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			switch ev.Kind {
			case iface.LinkAppeared, iface.LinkUp:
				rebind()
			case iface.LinkDown:
				// D-8: a link down changes nothing in LDP; Hello hold timers and session keepalives govern teardown.
			default:
				// Open set of link event kinds; ignore unknown kinds without disturbing discovery.
			}
		case <-rebindC:
			rebind()
		}
	}
}

// readDiscoveryLoop continuously reads inbound Basic Discovery Hellos on udpConn
// and feeds each datagram to processDiscoveryPacket, decoupled from the Hello send
// cadence. It exits when udpConn is closed or ctx is canceled, closing done on the
// way out so discoverOnInterface can join it. A 1s read deadline is a backstop so
// a missed socket close still wakes the loop to re-check ctx (spec A-3).
//
// A Ze defect a Hello reaches is contained by readDiscovery's panic guard, which
// drops that datagram; the loop then reads on, so the socket never stays open
// with nobody reading it while discoverOnInterface keeps sending Hellos.
func readDiscoveryLoop(ctx context.Context, udpConn *net.UDPConn, lsrID [4]byte, ifName string, adjTable *AdjacencyTable, onAdjHello func(*Adjacency), log *slog.Logger, done chan<- struct{}) {
	defer close(done)
	recvBuf := make([]byte, 4096)
	// Each pass that ends in a contained panic consumed one datagram, so the
	// loop is bounded by what arrives on the socket.
	for readDiscovery(ctx, udpConn, recvBuf, lsrID, ifName, adjTable, onAdjHello, log) {
	}
}

// readDiscovery reads and applies Hellos until the socket closes or ctx ends,
// then returns false. It returns true only when its guard contained a panic,
// once per readDiscoveryLoop pass rather than once per datagram (AC-9).
func readDiscovery(ctx context.Context, udpConn *net.UDPConn, recvBuf []byte, lsrID [4]byte, ifName string, adjTable *AdjacencyTable, onAdjHello func(*Adjacency), log *slog.Logger) (contained bool) {
	defer ldpPanics().discovery.Contain(describeDiscovery(ifName), func(*taskguard.Panic) { contained = true })
	for {
		if ctx.Err() != nil {
			return false
		}
		if err := udpConn.SetReadDeadline(time.Now().Add(1 * time.Second)); err != nil {
			return false // socket closed on shutdown / reload
		}

		n, _, readErr := udpConn.ReadFromUDP(recvBuf)
		if readErr != nil {
			if errors.Is(readErr, net.ErrClosed) {
				return false // socket closed on shutdown / reload
			}
			var ne net.Error
			if errors.As(readErr, &ne) && ne.Timeout() {
				continue // deadline backstop: re-check ctx and read again
			}
			log.Warn("ldp: UDP read error", "error", readErr)
			continue
		}

		processDiscoveryPacket(recvBuf[:n], lsrID, ifName, adjTable, onAdjHello, log)
	}
}

// processDiscoveryPacket decodes one received Hello and creates/refreshes the
// adjacency, tagging it with the local interface it arrived on (ifName) so the
// emitted SessionEvent carries the discovering interface for LDP-IGP sync
// consumers (RFC 5443 / RFC 6138). ifName is set inside AdjacencyTable.Update
// under the table lock, so a concurrent All()/Get() snapshot never sees a torn write.
//
// RFC 5036 Section 3.5.1.2.1: "Malformed LDP PDUs or messages that are part of
// the LDP Discovery mechanism are handled by silently discarding them." Every
// malformed datagram is discarded through noteHelloDiscard, which counts it
// and logs once per condition.
func processDiscoveryPacket(data []byte, localLSRID [4]byte, ifName string, adjTable *AdjacencyTable, onAdjHello func(*Adjacency), log *slog.Logger) {
	if len(data) < ldpHeaderLen+ldpMsgHdrLen {
		noteHelloDiscard(log, adjTable, ifName, errDiscoveryTruncated)
		return
	}

	pdu, err := decodePDUHeader(data)
	if err != nil {
		noteHelloDiscard(log, adjTable, ifName, err)
		return
	}

	if pdu.LSRID == localLSRID {
		return
	}

	bodyStart := ldpHeaderLen
	msgHdr, err := decodeMessageHeader(data[bodyStart:])
	if err != nil {
		noteHelloDiscard(log, adjTable, ifName, err)
		return
	}

	if msgHdr.Type != MsgTypeHello {
		return
	}

	msgBodyStart := bodyStart + ldpMsgHdrLen
	msgBodyEnd := bodyStart + ldpTLVHdrLen + int(msgHdr.Length)
	// RFC 5036 Section 3.5, Message Length: "Specifies the cumulative length in
	// octets of the Message ID, Mandatory Parameters, and Optional Parameters."
	// A length below the 4-octet Message ID ends the body before it starts, and
	// slicing it would panic on a datagram any host on the link can send.
	if msgBodyEnd < msgBodyStart {
		noteHelloDiscard(log, adjTable, ifName, errHelloShorterThanMessageID)
		return
	}
	if msgBodyEnd > len(data) {
		noteHelloDiscard(log, adjTable, ifName, errHelloBeyondDatagram)
		return
	}

	hello, err := DecodeHello(msgHdr.MessageID, data[msgBodyStart:msgBodyEnd])
	if err != nil {
		noteHelloDiscard(log, adjTable, ifName, err)
		return
	}

	if !adjTable.hasRoom(AdjacencyKey(pdu.LSRID, pdu.LabelSpace), ifName) {
		noteNeighborsFull(log, adjTable, ifName)
		return
	}

	// Every Hello reaches onAdjHello, not only the first: startSessionForAdj
	// is where a retry after a failed setup attempt starts, and the Hello
	// cadence is its timer (RFC 5036 Section 2.5.3).
	adj, _ := adjTable.Update(pdu, hello, ifName)
	if onAdjHello != nil {
		onAdjHello(adj)
	}
}

// sendHello sends one Basic Discovery Hello to dest and answers the write
// error. discoverOnInterface hands that answer to its helloSendHealth, which
// counts every failure and logs one per condition, since Hellos go out every
// Hello interval.
func sendHello(conn *net.UDPConn, dest *net.UDPAddr, lsrID [4]byte, cfg ldpConfig) error {
	var buf [128]byte
	bodyLen := EncodeHello(buf[ldpHeaderLen:], HelloMessage{
		MessageID:     1,
		HoldTime:      uint16(cfg.HelloHoldTime.Seconds()),
		TransportAddr: cfg.TransportAddr,
	})
	pduLen := uint16(bodyLen + 6)
	encodePDUHeader(buf[:], PDUHeader{
		Version:    ldpVersion,
		PDULength:  pduLen,
		LSRID:      lsrID,
		LabelSpace: 0,
	})
	_, err := conn.WriteToUDP(buf[:ldpHeaderLen+bodyLen], dest)
	return err
}

// runSession plays the active role on the connection ze dialed for one adjacency
// and serves the session until it ends, then calls onDone with whether the
// session reached OPERATIONAL. up is the SessionUp it publishes when, and only
// when, the session reaches OPERATIONAL.
//
// The fact comes from the on-operational callback, not from sess.State: Stop
// resets the state to non-existent, and Stop runs before onDone here and may
// already have run from expireAdjacencies or a failed KeepAlive send. The
// callback runs on this goroutine, inside ReadLoop, so the local needs no lock,
// and the deferred call reads it when it runs, not when it is registered.
//
// The session task's panic guard runs first among the defers: a Ze defect the
// peer's input reaches ends this session alone, with an Internal Error
// Notification, then Stop closes the transport and onDone runs the same
// session-end teardown as any other end.
func runSession(ctx context.Context, log *slog.Logger, sess *Session, lib *LIB, peerKey string, fib *ldpFIB, up *SessionEvent, onDone func(operational bool)) {
	operational := false
	defer func() { onDone(operational) }()
	defer sess.Stop()
	defer ldpPanics().session.Contain(sess.describeSession, sess.notifyInternalError)

	// Ze dialed this connection, so it plays the active role.
	// RFC 5036 Section 2.5.3: "After the connection is established, if LSR1 is
	// playing the active role, it initiates negotiation of session parameters by
	// sending an Initialization message to LSR2."
	if err := sess.SendInit(); err != nil {
		log.Warn("ldp: init send failed", "peer", sess.PeerAddr(), "error", err)
		return
	}

	// accepted is closed once ze has sent the KeepAlive that accepts the peer's
	// Initialization. The KeepAlive sender waits for it: a KeepAlive signals that
	// the peer's session parameters are acceptable, and ze has not read them yet.
	accepted := make(chan struct{})
	kaCtx, kaCancel := context.WithCancel(ctx)
	defer kaCancel()
	go func() {
		select {
		case <-kaCtx.Done():
			return
		case <-accepted:
		}
		// Re-read the keepalive each cycle, and re-arm the moment it changes:
		// handleInit lowers it during the Initialization exchange, so a period
		// sized from the pre-negotiation proposal could outlast the negotiated
		// KeepAlive Time and the peer's hold timer with it (RFC 5036 Sections
		// 2.5.3 and 3.5.4.1).
		for {
			period := sess.currentKeepalive() / 3
			if period <= 0 {
				period = time.Second
			}
			timer := time.NewTimer(period)
			select {
			case <-kaCtx.Done():
				timer.Stop()
				return
			case <-sess.KeepaliveChanged():
				timer.Stop()
				continue
			case <-timer.C:
				// Any send error ends the sender, including the refusal after a
				// fatal Notification (RFC 5036 Section 2.5.4), which is the
				// session's last PDU, and the timeout a Notification's write
				// deadline gives a KeepAlive blocked on a peer that stopped reading.
				if err := sess.SendKeepalive(); err != nil {
					return
				}
			}
		}
	}()

	eb := getEventBus()

	// Connected prefixes change rarely; read them once per session (not per label
	// mapping) so resolving next hops for a peer's full FEC set does not issue a
	// netlink/InterfaceAddrs syscall per binding.
	localPrefixes := allConnectedPrefixes()

	err := sess.ReadLoop(
		func(lm labelMappingMessage, _ [4]byte) {
			// Build the deduplicated candidate next-hop list (directly connected
			// next hop from pickNextHop, every peer-advertised interface address,
			// and sess.PeerAddr()) so sysrib matches both single-hop and
			// targeted/loopback sessions. Implicit NULL forwards as plain IP and
			// needs no next hop (RFC 5036 Section 3.5.7 / RFC 3032 Section 2.1).
			var nextHops []netip.Addr
			if lm.Label != ImplicitNull {
				nextHops = sess.candidateNextHops(localPrefixes)
			}
			// Record the binding and publish (mpls-fib, label-binding) atomically
			// so concurrent session updates and binding-replay requests cannot
			// interleave out of order.
			stored := false
			fib.withReconcileLock(func() {
				stored = lib.AddRemoteWithNextHops(lm.FEC.Prefix, lm.Label, peerKey, sess.PeerAddr(), nextHops)
				if stored {
					applyRemoteBinding(fib, lm.FEC.Prefix, lm.Label, peerKey, nextHops, log)
				}
			})
			if !stored {
				sess.reportLimit(errTooManyLabels)
				return
			}
			if m := ldpMetricsPtr.Load(); m != nil {
				m.bindingsTotal.Inc()
				m.bindingsActive.Set(float64(lib.Len()))
			}
			emitLabelEvent(eb, log, &labelBindEvent{
				FEC:      lm.FEC.Prefix.String(),
				Label:    lm.Label,
				PeerAddr: sess.PeerAddr().String(),
				Action:   "add",
			})
		},
		func(lw labelWithdrawMessage, _ [4]byte) {
			// Drop the LIB entry and emit a (mpls-fib, label-binding) withdrawal
			// atomically so sysrib clears this peer's binding for the FEC.
			fib.withReconcileLock(func() {
				withdrawRemoteBinding(fib, lib, lw.FEC.Prefix, peerKey, log)
			})
			if m := ldpMetricsPtr.Load(); m != nil {
				m.bindingsActive.Set(float64(lib.Len()))
			}
			emitLabelEvent(eb, log, &labelBindEvent{
				FEC:      lw.FEC.Prefix.String(),
				Label:    lw.Label,
				PeerAddr: sess.PeerAddr().String(),
				Action:   "withdraw",
			})
		},
		func() {
			// processMessages calls this only for an Initialization it accepted,
			// received after ze's own, which is the active role's step 2.b.
			// RFC 5036 Section 2.5.3: "If LSR1 receives an Initialization message,
			// it checks whether the session parameters are acceptable.  If so, it
			// replies with a KeepAlive message."
			if err := sess.SendKeepalive(); err != nil {
				log.Warn("ldp: keepalive send failed", "peer", sess.PeerAddr(), "error", err)
				sess.Stop()
				return
			}
			close(accepted)
		},
		func() {
			// RFC 5036 Section 2.5.3: "When LSR1 has received both an acceptable
			// Initialization message and a KeepAlive message, the session is
			// operational from LSR1's point of view." Only now is the session that
			// RFC 5443 Section 2 waits for established, so only now does an IGP
			// running LDP-IGP synchronization hear of it. The flag is set before
			// the publication, so a reader that panics inside it still leaves a
			// session whose end is answered with SessionDown.
			operational = true
			emitSessionEvent(eb, log, SessionUp, up)

			// Advertise local interface addresses before Label Mappings (RFC 5036
			// Section 2.7 / Section 3.5.5) so the peer can map our LDP Identifier
			// to its RIB IP next hops before or as bindings arrive.
			if addrs := filterAddressesForPeer(lib.localAddresses(), sess.PeerAddr()); len(addrs) > 0 {
				if err := sess.SendAddress(addrs); err != nil {
					log.Warn("ldp: local address list send failed",
						"code", codeLDPSessionEnded, "peer", sess.PeerAddr(), "error", err, "fix", showNeighborCommand)
					return
				}
				log.Debug("ldp: advertised local addresses", "peer", sess.PeerAddr(), "count", len(addrs))
			}

			// AC-3: session reached operational -- advertise our local FEC
			// bindings downstream-unsolicited (RFC 5036 Section 2.3).
			locals := lib.localBindings()
			for _, lb := range locals {
				if err := sess.SendLabelMapping(lb.FEC, lb.Label); err != nil {
					log.Warn("ldp: local label mapping send failed", "fec", lb.FEC, "error", err)
					return
				}
				emitLabelEvent(eb, log, &labelBindEvent{
					FEC:      lb.FEC.String(),
					Label:    lb.Label,
					PeerAddr: sess.PeerAddr().String(),
					Action:   "advertise",
				})
			}
			if len(locals) > 0 {
				log.Debug("ldp: advertised local label mappings", "peer", sess.PeerAddr(), "count", len(locals))
			}
		},
	)
	if err != nil {
		reportSessionEnd(log, sess, err)
	}
}

func runAdjacencyExpiry(ctx context.Context, log *slog.Logger, adjTable *AdjacencyTable, sessions map[string]*Session, retries map[string]*setupRetry, sessionsMu *sync.Mutex) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			expireAdjacencies(log, adjTable, sessions, retries, sessionsMu)
		}
	}
}

// expireAdjacencies sweeps timed-out adjacencies and tears the session for each.
// Stopping a session closes its TCP connection, so runSession exits and withdraws
// the peer's labels via reconcilePeerDown (F6). Without this the session would
// linger until its own keepalive timeout, leaving stale labels and FIB state after
// an interface is removed (discovery stops -> Hellos stop -> adjacency expires
// here). The adjacency-table key and the session-map key are both
// AdjacencyKey(LSR-ID, label-space).
func expireAdjacencies(log *slog.Logger, adjTable *AdjacencyTable, sessions map[string]*Session, retries map[string]*setupRetry, sessionsMu *sync.Mutex) {
	for _, key := range adjTable.ExpireSweep() {
		log.Info("ldp: adjacency expired", "peer", key)
		sessionsMu.Lock()
		sess, ok := sessions[key]
		// The backoff belongs to the adjacency: a peer rediscovered later starts
		// its first attempt undelayed.
		delete(retries, key)
		// Marked under sessionsMu before Stop, so the session's onDone, which
		// reads it under the same lock, records no setup failure that would put
		// the entry just deleted back.
		if ok {
			sess.markAdjacencyExpired()
		}
		sessionsMu.Unlock()
		if ok {
			sess.Stop()
		}
	}
}

func showNeighbors(adjTable *AdjacencyTable, sessions map[string]*Session, mu *sync.Mutex) any {
	adjs := adjTable.All()
	mu.Lock()
	defer mu.Unlock()

	type neighborInfo struct {
		LSRID         string `json:"lsr-id"`
		TransportAddr string `json:"transport-address"`
		State         string `json:"state"`
		HoldTime      int    `json:"hold-time"`
	}

	neighbors := make([]neighborInfo, 0, len(adjs))
	for key, adj := range adjs {
		state := "discovered"
		if sess, ok := sessions[key]; ok {
			state = sess.State().String()
		}
		lsrID := adj.PeerLSRID
		neighbors = append(neighbors, neighborInfo{
			LSRID:         netip.AddrFrom4(lsrID).String(),
			TransportAddr: adj.TransportAddr.String(),
			State:         state,
			HoldTime:      int(adj.HoldTime.Seconds()),
		})
	}

	return neighbors
}

func showBindings(lib *LIB) any {
	// AC-8: report both directions -- the labels this LSR originates (local) and
	// the labels learned from peers (remote). Local bindings have no peer address.
	type bindingInfo struct {
		FEC       string `json:"fec"`
		Label     uint32 `json:"label"`
		Direction string `json:"direction"`
		PeerAddr  string `json:"peer-address,omitempty"`
	}

	locals := lib.localBindings()
	remotes := lib.allBindings()
	out := make([]bindingInfo, 0, len(locals)+len(remotes))
	for _, b := range locals {
		out = append(out, bindingInfo{
			FEC:       b.FEC.String(),
			Label:     b.Label,
			Direction: "local",
		})
	}
	for _, b := range remotes {
		out = append(out, bindingInfo{
			FEC:       b.FEC.String(),
			Label:     b.Label,
			Direction: "remote",
			PeerAddr:  b.PeerAddr.String(),
		})
	}

	return out
}

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:          cmdShowNeighbor,
			Shape:         rpc.AnswerTypeTable,
			Columns:       []string{fieldLSRID, "transport-address", "state", "hold-time"},
			AddressFields: []string{"transport-address"},
		},
		{
			Name:          cmdShowBinding,
			Shape:         rpc.AnswerTypeTable,
			Columns:       []string{"fec", "label", "direction", "peer-address"},
			AddressFields: []string{"fec", "peer-address"},
		},
	}
}
