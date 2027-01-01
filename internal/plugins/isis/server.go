// Design: docs/architecture/isis/isis-4-component-config.md -- IS-IS engine orchestration
// Related: config.go -- typed Config the engine reconciles to
// Related: events.go -- lifecycle events the engine emits
//
// server.go owns the top-level IS-IS engine: it opens a circuit per enabled
// interface over the spec-isis-3 L2 transport, launches per-circuit goroutine
// stubs (later specs fill RX/TX/timers/adjacency), and runs the PDU-type receive
// dispatcher. The transport delivers (ifindex, pdu) after stripping 802.3+LLC
// and holds NO protocol switch; the dispatcher here routes by the 5-bit PDU type
// (Shared Contracts "PDU receive dispatcher", owner isis-4):
//   - IIH (0x0f L1 LAN, 0x10 L2 LAN, 0x11 P2P) -> adjacency (isis-5)
//   - LSP (0x12 L1, 0x14 L2) + CSNP/PSNP (0x18/0x19/0x1a/0x1b) -> lsdb/flooding
//     (isis-6/isis-7)
// Handlers register at startup; this spec installs the dispatcher with stub
// handlers. Reload reconciles circuits incrementally via a journal (AC-8), not
// restart-everything.

package isis

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/circuit"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/spf"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/pkg/ze"
)

// sweepInterval is how often the engine runs the per-circuit hold-timer sweep
// (ISO/IEC 10589 section 8.2.3). It is short relative to the minimum hold time
// (1s) so an expired adjacency is detected promptly without busy-waiting.
const sweepInterval = 1 * time.Second

// offPDUType is the byte offset of the PDU type octet in the IS-IS common header
// (ISO/IEC 10589 clause 9.5). The low 5 bits are the PDU type code.
const offPDUType = 4

// pduTypeMask isolates the 5-bit PDU type from the type octet (the upper 3 bits
// are reserved). Matches packet.pduTypeMask, kept local so the dispatcher can
// extract the type from a raw, possibly-malformed PDU without round-tripping
// through the full header decoder (which rejects unknown types).
const pduTypeMask = 0x1f

// pduHandler handles one received PDU on a circuit. It is given the full
// received frame (source ifindex, source/destination MAC, and the LLC-stripped
// PDU bytes). The adjacency IIH handler needs the source MAC (SNPA) for the LAN
// three-way check, so the dispatcher passes the whole RawFrame rather than only
// (ifindex, pdu).
type pduHandler func(rf transport.RawFrame)

// dispatcher routes received PDUs to handlers keyed by the 5-bit PDU type. The
// transport feeds it a RawFrame; the dispatcher never inspects anything but the
// type octet. Handlers register at startup. Unknown or short PDUs are dropped
// (counted), never panicked.
type dispatcher struct {
	mu         sync.RWMutex
	handlers   map[packet.PDUType]pduHandler
	ish        pduHandler
	droppedCnt uint64

	// verify, when set, authenticates a received frame before it is routed to a
	// handler (spec-isis-10). It returns true to accept (proceed to the handler)
	// and false to reject (drop the frame; the verify hook itself increments
	// ze_isis_auth_failures_total). nil means no authentication is configured, so
	// every frame proceeds (unauthenticated operation, the default).
	verify    func(rf transport.RawFrame) bool
	verifyISH func(rf transport.RawFrame) bool
}

// newDispatcher constructs an empty dispatcher.
func newDispatcher() *dispatcher {
	return &dispatcher{handlers: make(map[packet.PDUType]pduHandler)}
}

// register binds a handler to a PDU type. Called at startup by the engine
// (isis-4 stubs, isis-5 adjacency) and, in later specs, by the LSDB subsystems.
func (d *dispatcher) register(pt packet.PDUType, h pduHandler) {
	d.mu.Lock()
	d.handlers[pt] = h
	d.mu.Unlock()
}

// dispatch routes one received frame by its PDU's 5-bit type. A PDU too short to
// carry a type octet, or one whose type has no registered handler, is dropped
// and counted (security review: the receive path bound-checks before indexing
// and never panics on attacker-controlled bytes).
func (d *dispatcher) dispatch(rf transport.RawFrame) {
	if len(rf.PDU) <= offPDUType {
		d.drop()
		return
	}
	// ISO 9542 ISHs share the LLC SAP with IS-IS but not its header or
	// authentication layout. The circuit validates the complete ISH.
	if rf.PDU[0] == packet.ESISProtocolDiscriminator {
		d.mu.RLock()
		h := d.ish
		verify := d.verifyISH
		d.mu.RUnlock()
		if verify != nil && !verify(rf) {
			return
		}
		if h != nil {
			h(rf)
		} else {
			d.drop()
		}
		return
	}
	if rf.PDU[0] != packet.ProtocolDiscriminator {
		d.drop()
		return
	}
	pt := packet.PDUType(rf.PDU[offPDUType] & pduTypeMask)
	d.mu.RLock()
	h := d.handlers[pt]
	verify := d.verify
	d.mu.RUnlock()
	if h == nil {
		d.drop()
		return
	}
	// Authenticate before routing (spec-isis-10): a PDU that fails verification is
	// dropped before any adjacency/LSDB/SNP processing (it must not form or sustain
	// an adjacency, be stored, or satisfy synchronization). The verify hook itself
	// increments ze_isis_auth_failures_total on rejection.
	if verify != nil && !verify(rf) {
		return
	}
	h(rf)
}

// setVerify installs the authentication verify hook (spec-isis-10). nil disables
// verification (unauthenticated operation).
func (d *dispatcher) setVerify(verify func(rf transport.RawFrame) bool) {
	d.mu.Lock()
	d.verify = verify
	d.mu.Unlock()
}

// setVerifyISH installs the ISO 9542 per-link password verifier separately from
// the IS-IS authentication header path.
func (d *dispatcher) setVerifyISH(verify func(transport.RawFrame) bool) {
	d.mu.Lock()
	d.verifyISH = verify
	d.mu.Unlock()
}

func (d *dispatcher) drop() {
	d.mu.Lock()
	d.droppedCnt++
	d.mu.Unlock()
}

// dropped returns the count of PDUs dropped (unknown type or too short).
func (d *dispatcher) dropped() uint64 {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.droppedCnt
}

// engine is the running IS-IS instance: config, transport, dispatcher, the
// adjacency circuits, and the per-circuit goroutine lifecycle.
type engine struct {
	// exportWake wakes the export worker, and is nil while there is none.
	exportWake      atomic.Pointer[chan struct{}]
	networkInstance string // "" for default instance; VRF name for named network instances
	table           uint32 // 254 for default instance; 1000..1999 for named network instances

	transport     *transport.Transport
	dispatch      *dispatcher
	log           *slog.Logger
	bgpls         bgplsSource
	locatorOrigin locatorOriginSource

	// lifecycleMu serializes whole-engine circuit transitions (openCircuits,
	// reconcile, reopenCircuits, closeRunningCircuits) with shutdown's closed
	// flag so a vrffollow device event cannot race a ConfigTx reconcile or
	// reopen sockets after shutdown begins.
	lifecycleMu sync.Mutex
	closed      atomic.Bool

	mu      sync.Mutex
	cfg     Config
	running map[string]InterfaceConfig // circuits the engine has opened, by name

	// circuitLifecycleMu serializes engine publication with complete retirement,
	// including the worker join and name-scoped flooding/DIS cleanup. Publishers
	// and onCircuitDown MUST acquire it before circuitsMu and retain it through
	// their lifecycle operation. Construction and closeCircuit's call to
	// DisableInterface MUST run outside it to avoid lock inversion. closeCircuit
	// MUST join it afterwards before a replacement raw circuit can open.
	circuitLifecycleMu sync.Mutex

	// circuitsMu guards the adjacency-circuit maps. Circuits are added on open
	// and removed on close; the receive fan and the CLI snapshot read them under
	// this lock. Keyed by ifindex (RX dispatch) and by name (close/snapshot).
	circuitsMu    sync.RWMutex
	circuits      map[int]circuitBinding
	circuitByName map[string]*circuit.Circuit
	// circuitStop holds the per-circuit goroutine stop channel keyed by interface
	// name. launchCircuitGoroutine creates one when it starts the hello+sweep loop;
	// onCircuitDown/closeCircuit close it so the goroutine exits on circuit removal
	// (link-down/disable/reconcile-remove) instead of leaking until engine shutdown.
	// Keyed by name so a reopen of the same interface (a fresh ifindex) reuses the
	// slot and can never run two goroutines for one circuit.
	circuitStop map[string]chan struct{}
	// circuitDone closes after the Hello worker exits. Removal drains it before
	// a replacement transport can send an old worker's identity on the new link.
	circuitDone map[string]chan struct{}
	// circuitReload holds the per-circuit parameter-change wake channel, keyed by
	// interface name and created beside circuitStop. reconcile signals it when a
	// commit changes a parameter the running circuit can absorb, so the hello+sweep
	// loop restarts its tickers at the new period and sends an IIH at once
	// (applyCircuitParams). Removed with the stop channel on circuit removal.
	circuitReload map[string]chan struct{}

	// Adjacency metrics (isis-5 owns these umbrella-canonical series). A gauge
	// vector by (level, interface, network_instance) for up adjacencies, and a
	// per-(level, network_instance) total. publishedAdjUp tracks published
	// (level, interface) keys so drop-to-zero and shutdown zero/delete them.
	adjUp          metrics.GaugeVec       // ze_isis_adjacencies_up{level,interface,network_instance}
	adjTotal       metrics.GaugeVec       // ze_isis_adjacencies_total{level,network_instance}
	publishedAdjUp map[[2]string]struct{} // guarded by mu

	// LSDB subsystem (isis-6): the two-level link-state database, the own-LSP
	// originator, the per-circuit flag-index assignment, and the
	// connected/redistributed prefixes origination advertises (fed by isis-11).
	lsdb          *lsdb.LSDB
	originator    *lsdb.Originator
	circuitIDs    map[string]lsdb.CircuitID
	nextCircuitID lsdb.CircuitID
	// prefixes holds the node's own connected-interface prefixes per level (TLV
	// 135 internal reachability, enumerated at circuit-up by isis-11's
	// connected-prefix advertisement). setPrefixes replaces a level's set.
	prefixes map[lsdb.Level][]lsdb.PrefixInfo
	// redistPrefixes holds routes IMPORTED into IS-IS by the redistribution
	// consumer (connected/static/BGP -> TLV 135), keyed per level by prefix so a
	// withdraw removes exactly one. Merged with prefixes in levelState. Distinct
	// from prefixes so connected advertisement and redistribution import do not
	// clobber each other (isis-11).
	redistPrefixes map[lsdb.Level]map[netip.Prefix]lsdb.PrefixInfo
	// prefixesV6 / redistPrefixesV6 are the IPv6 (TLV 236) equivalents of
	// prefixes / redistPrefixes (isis-12): connected IPv6 prefixes and redistributed
	// IPv6 routes, merged into the IPv6 LevelState on origination. Kept separate
	// from the IPv4 maps so IPv6 origination is gated independently and never
	// clobbers the IPv4 set.
	prefixesV6       map[lsdb.Level][]lsdb.PrefixInfoV6
	redistPrefixesV6 map[lsdb.Level]map[netip.Prefix]lsdb.PrefixInfoV6
	// leakedPrefixes / leakedPrefixesV6 hold the RFC 2966 inter-level leak set the
	// SPF Computer hands back after each run (applyLeak): on an L1L2 router the
	// OTHER level's reachable IS-IS prefixes, re-originated into this level's own
	// LSP with the up/down bit set for an L2->L1 down leak. Kept separate from
	// prefixes/redistPrefixes (which carry the up/down bit clear) so a leaked entry
	// never clobbers a connected/redistributed one and levelState can merge all
	// three. Guarded by e.mu. AC-4/AC-5; loop prevention lives in spf.LeakPrefixes.
	leakedPrefixes   map[lsdb.Level][]lsdb.PrefixInfo
	leakedPrefixesV6 map[lsdb.Level][]lsdb.PrefixInfoV6
	// lspReorigs is ze_isis_lsp_reoriginations_total{level,network_instance},
	// OWNED and registered by isis-11: incremented per level when a redistribution
	// inject/withdraw drives a re-origination of the own LSP set. no-op until
	// setMetrics wires it.
	lspReorigs metrics.CounterVec
	// lspChangesRefused is ze_isis_lsp_change_events_refused_total{network_instance},
	// the lsp-change events the bus refused to publish (noteLSPChangeRefused,
	// events.go). no-op until setMetrics wires it; setMetrics rebinds it, so it
	// is read under e.mu.
	lspChangesRefused metrics.CounterVec
	// lspChangeRefusalLogged is set by the first refused lsp-change event, the
	// one noteLSPChangeRefused logs; every later refusal is only counted.
	lspChangeRefusalLogged atomic.Bool
	// draining is set while a stop or restart drain is active (drain.go).
	// Read by originate() so LSP 0 carries the overload bit (RFC 3787 Section 4)
	// and levelState raises advertised IP reachability metrics (owner Q-8) on
	// drain entry and on every later regeneration during the wait.
	draining atomic.Bool

	// flooder (isis-7): the reliable-flooding + CSNP/PSNP synchronization engine.
	// It drives the LSDB SRM/SSN flags over the wire and owns the per-circuit
	// pending-request set. Constructed in initFlooding (after initLSDB) so it
	// shares the engine's LSDB; the LSP/CSNP/PSNP dispatcher handlers route here.
	flooder *lsdb.Flooder

	// spf (isis-9): the SPF computer that builds the per-level graph from the
	// LSDB, runs Dijkstra, and INSERTS the resulting routes into the shared
	// Loc-RIB (sysrib + fibkernel program the kernel). It is debounce-triggered on
	// every LSDB change (triggerSPF) and reads the LSDB via the spf.Source adapter.
	spf *spf.Computer

	// DIS subsystem (isis-8): the per-(circuit,level) elected pseudo-node identity
	// the own-LSP star encoding points at, plus the DIS-election Prometheus series
	// this spec OWNS. disMu guards disPseudonode. A broadcast circuit on which the
	// local node is DIS originates a pseudo-node LSP and sources the LAN CSNP; every
	// router (DIS or not) records the elected pseudo-node so its own LSP advertises
	// the LAN as a single TLV 22 entry (the star, AC-7) rather than per-peer.
	disMu         sync.Mutex
	disPseudonode map[disKey]types.SourceID // (circuit name, level) -> elected pseudo-node Source ID
	disElections  metrics.CounterVec        // ze_isis_dis_elections_total{level}
	pseudonodeG   metrics.GaugeVec          // ze_isis_pseudonode_lsps{level}
	// pnLastInput records, per (circuit,level) where the local node is DIS, the
	// INPUT of the last pseudo-node LSP origination (the member set plus the LSP
	// attributes). originatePseudonode is a pure function of this input, so an
	// identical input means an identical pseudo-node LSP: the DIS skips the
	// regenerate/store/flood when the input is unchanged AND no refresh is yet due.
	// This collapses the per-second re-election tick (reelectTick -> runElection ->
	// originatePseudonode on every IsLocalDIS pass) from one re-flood / sequence bump
	// per second to one per real change (the pseudo-node twin of lastOrigInput; the
	// flooding-amplification fix for the DIS, Bundle E deferred item 2). Guarded by
	// disMu.
	pnLastInput map[disKey]pnInput
	// pnLastOrigAt records, per (circuit,level) where the local node is DIS, the
	// wall-clock time of the last pseudo-node LSP origination. The aging loop forces
	// a refresh (re-originates even on an unchanged input) once lsp-refresh-interval
	// has elapsed, so a DIS's pseudo-node LSP is re-stamped well before MaxAge and
	// never ages out of peers' LSDBs (ISO/IEC 10589 clause 7.3.16.1, the pseudo-node
	// twin of lastOrigAt). Guarded by disMu.
	pnLastOrigAt map[disKey]time.Time
	// pnPurgeOwed holds the (circuit,level) pairs whose pseudo-node LSP this node
	// gave up while the level key chain had no key to sign the purge with. The
	// aging tick sends the purge once a key is active (retryPseudonodePurges).
	// Guarded by disMu.
	pnPurgeOwed map[disKey]struct{}

	sink *eventSink

	// keystore (isis-10): the resolved authentication key chains, rebuilt on every
	// config apply. Guarded by ksMu; read on the hot path (sign on TX, verify on
	// RX). nil/unconfigured means unauthenticated operation (the default). A
	// configured chain with no usable key drops its PDUs in both directions.
	ksMu     sync.RWMutex
	keystore *keyStore
	// ownAuth remembers which stored own LSPs holdOwnLSP found signed as the level
	// signs now. It has its own locks.
	ownAuth ownAuthMemory
	// authNow is the clock every key selection reads, time.Now outside a test. Set
	// it before the engine opens a circuit.
	authNow func() time.Time
	// authFailures (isis-10) OWNS and registers ze_isis_auth_failures_total
	// {level,interface}; incremented at the verify-reject site. isis-13 only
	// scrapes it.
	authFailures metrics.CounterVec
	// authWarn rate-limits the auth-failure Warn line verifyFrame logs (RFC 5310
	// sec 3.5 error event) to one per circuit and level per authFailWarnInterval.
	authWarn *authWarnLimiter
	// authSendWarn rate-limits the Warn line for a PDU that was not sent because
	// its chain could not sign it, apart from authWarn.
	authSendWarn *authWarnLimiter

	// origMu serializes the engine's own-LSP origination reaction (lsdb_wiring.go
	// originate()). originate() is called from many goroutines (every adjacency
	// transition hook, the DIS re-elect tick, circuit close, redistribution, the
	// SPF leak callback). Serializing it makes the "did anything change?"
	// compare-and-originate atomic so a burst of identical re-origination requests
	// under an adjacency flap collapses to ONE re-flood / ONE sequence bump instead
	// of N (the flooding-amplification fix). origMu is acquired FIRST in
	// originate(); the body then takes e.mu / e.circuitsMu / the Originator/LSDB
	// locks, so there is no lock inversion (nothing acquires those THEN origMu).
	origMu sync.Mutex
	// lastOrigInput records, per level, the origination INPUT (node identity, live
	// level state and signing key) of the last own-LSP origination. origination is a pure
	// function of this input, so an identical input means an identical own LSP:
	// originate() skips the regenerate/store/flood when the input is unchanged AND
	// no refresh is yet due (so an own LSP never ages out, ISO/IEC 10589 clause
	// 7.3.16.1). Guarded by e.mu (written under origMu in originate()).
	lastOrigInput map[lsdb.Level]origInput
	// lastOrigAt records, per level, the wall-clock time of the last own-LSP
	// origination. originate() forces a refresh (re-originates even on an unchanged
	// input) once lsp-refresh-interval has elapsed since lastOrigAt, so a stable
	// node's own LSP is re-stamped well before MaxAge. Measuring elapsed time here
	// (rather than the stored entry's Remaining Lifetime) keeps the freshness probe
	// race-free: the LSDB aging goroutine mutates the entry's lifetime under the
	// LSDB lock, and originate() holds no LSDB lock at the decision point. Guarded
	// by e.mu.
	lastOrigAt map[lsdb.Level]time.Time

	// electMu serializes the DIS-election REACTION for the engine (dis_wiring.go
	// runElection): the election commit (atomic under the circuit mutex) PLUS the
	// follow-on pseudo-node allocate/originate/record + own-LSP re-origination
	// decision, which run OUTSIDE the circuit mutex. runElection is invoked
	// concurrently for the same circuit from the receive, hold-timer-sweep, and
	// DIS-loop goroutines; without this lock two reactions could interleave to a
	// stale pseudo-node/own-LSP outcome. Holding electMu across the whole reaction
	// makes each election+reaction atomic and ordered (the last to commit wins, and
	// its reaction is the one that lands). electMu is acquired FIRST in runElection;
	// the body then takes the circuit mutex / e.mu / e.disMu, so no inversion.
	electMu sync.Mutex

	ctx         context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	runtimeOnce sync.Once
}

// newEngine constructs a default-instance engine over the given transport. The
// transport's backend is the only platform dependency (a fake in tests,
// AF_PACKET in production).
func newEngine(t *transport.Transport) *engine {
	e, err := newEngineForTableSet(t, "", ni.DefaultTableID, locrib.DefaultTables())
	if err != nil {
		panic("BUG: isis: constructing default-instance engine: " + err.Error())
	}
	return e
}

// newEngineForInstance constructs an IS-IS engine for the given network
// instance and routing table ID, binding its SPF installers to that table's
// Loc-RIB (in-process) or routeinstall.NewForTable (forked). Empty or "default"
// instance selects the default instance on table 254; a named instance requires
// a valid instance table ID (1000..1999).
func newEngineForInstance(t *transport.Transport, instance string, table uint32) (*engine, error) {
	return newEngineForTableSet(t, instance, table, locrib.DefaultTables())
}

// newEngineForTableSet is newEngineForInstance against an explicit Loc-RIB
// TableSet (nil in a forked subprocess, where SPF binds routeinstall.NewForTable).
func newEngineForTableSet(t *transport.Transport, instance string, table uint32, tables *locrib.TableSet) (*engine, error) {
	if isNamedInstanceName(instance) {
		if err := ni.ValidateTableID(instance, table); err != nil {
			return nil, err
		}
	} else {
		instance = ""
		table = ni.DefaultTableID
	}

	var loc *locrib.RIB
	if tables != nil {
		if table == ni.DefaultTableID {
			loc = tables.Main()
		} else {
			var err error
			loc, err = tables.Table(table)
			if err != nil {
				return nil, err
			}
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	e := &engine{
		networkInstance:   instance,
		table:             table,
		transport:         t,
		dispatch:          newDispatcher(),
		log:               logger(),
		running:           make(map[string]InterfaceConfig),
		circuits:          make(map[int]circuitBinding),
		circuitByName:     make(map[string]*circuit.Circuit),
		circuitStop:       make(map[string]chan struct{}),
		circuitDone:       make(map[string]chan struct{}),
		circuitReload:     make(map[string]chan struct{}),
		adjUp:             metrics.NopRegistry{}.GaugeVec("", "", nil),
		adjTotal:          metrics.NopRegistry{}.GaugeVec("", "", nil),
		publishedAdjUp:    make(map[[2]string]struct{}),
		disPseudonode:     make(map[disKey]types.SourceID),
		disElections:      metrics.NopRegistry{}.CounterVec("", "", nil),
		pseudonodeG:       metrics.NopRegistry{}.GaugeVec("", "", nil),
		authFailures:      metrics.NopRegistry{}.CounterVec("", "", nil),
		authNow:           time.Now,
		authWarn:          newAuthWarnLimiter(time.Now),
		authSendWarn:      newAuthWarnLimiter(time.Now),
		lspReorigs:        metrics.NopRegistry{}.CounterVec("", "", nil),
		lspChangesRefused: metrics.NopRegistry{}.CounterVec("", "", nil),
		ctx:               ctx,
		cancel:            cancel,
	}
	instLabel := e.metricInstance()
	t.SetNetworkInstance(instLabel)
	e.initLSDB()
	e.lsdb.SetNetworkInstance(instLabel)
	e.initFlooding()
	e.flooder.SetNetworkInstance(instLabel)
	e.initSPFWithLocRIB(loc)
	e.spf.SetNetworkInstance(instLabel)
	e.installStubHandlers()
	e.installFloodHandlers()
	t.OnCircuitDown(e.onCircuitDown)
	t.OnCircuitUp(e.onCircuitUp)
	t.OnCircuitMoved(e.onCircuitMoved)
	return e, nil
}

// metricInstance returns the normalized Prometheus network_instance label value
// for e ("default" for the default instance, else the VRF name).
func (e *engine) metricInstance() string {
	return metricInstanceLabel(e.networkInstance)
}

// isNamedInstance reports whether e runs inside a named network instance rather
// than the default instance.
func (e *engine) isNamedInstance() bool {
	return isNamedInstanceName(e.networkInstance)
}

// routeTable returns the routing table ID e installs SPF routes into (254 for
// default, 1000..1999 for named network instances).
func (e *engine) routeTable() uint32 {
	if e.table != 0 {
		return e.table
	}
	return ni.DefaultTableID
}

// setMetrics registers the adjacency-owned Prometheus series on reg. This spec
// OWNS and registers ze_isis_adjacencies_up{level,interface} and
// ze_isis_adjacencies_total{level} (umbrella Metrics table, owner isis-5), and the
// event sink's ze_isis_lsp_change_events_refused_total. Other ze_isis_* series are
// registered by their owning layers.
func (e *engine) setMetrics(reg metrics.Registry) {
	if reg == nil {
		return
	}
	e.mu.Lock()
	e.adjUp = reg.GaugeVec(
		"ze_isis_adjacencies_up",
		"Current number of IS-IS adjacencies in the Up state, by level, interface, and network instance.",
		[]string{labelLevel, labelInterface, labelNetworkInstance},
	)
	e.adjTotal = reg.GaugeVec(
		"ze_isis_adjacencies_total",
		"Current number of IS-IS adjacencies (any state) by level and network instance.",
		[]string{labelLevel, labelNetworkInstance},
	)
	// The event sink's lsp-change refusal counter (events.go,
	// noteLSPChangeRefused): only a defect in Ze makes the bus refuse the event.
	e.lspChangesRefused = reg.CounterVec(
		"ze_isis_lsp_change_events_refused_total",
		"Total IS-IS lsp-change events the event bus refused to publish, by network instance; only a defect in Ze causes one.",
		[]string{labelNetworkInstance},
	)
	// Redistribution re-origination counter (isis-11 OWNS this row):
	// ze_isis_lsp_reoriginations_total{level,network_instance}, incremented when
	// a redistribution inject/withdraw drives a re-origination.
	e.lspReorigs = reg.CounterVec(
		"ze_isis_lsp_reoriginations_total",
		"Total IS-IS own-LSP re-originations driven by redistribution inject/withdraw, by level and network instance.",
		[]string{labelLevel, labelNetworkInstance},
	)
	e.mu.Unlock()
	// The DIS subsystem (isis-8) OWNS and registers exactly these umbrella-canonical
	// series: the DIS-election counter and the pseudo-node-LSP gauge, by level and
	// network instance.
	e.disMu.Lock()
	e.disElections = reg.CounterVec(
		"ze_isis_dis_elections_total",
		"Total IS-IS Designated IS elections that changed the elected DIS, by level and network instance.",
		[]string{labelLevel, labelNetworkInstance},
	)
	e.pseudonodeG = reg.GaugeVec(
		"ze_isis_pseudonode_lsps",
		"Current number of pseudo-node LSPs this node originates as the elected DIS, by level and network instance.",
		[]string{labelLevel, labelNetworkInstance},
	)
	e.disMu.Unlock()
	// The authentication subsystem (isis-10) OWNS and registers exactly this
	// umbrella-canonical series; isis-13 only scrapes it.
	e.ksMu.Lock()
	e.authFailures = reg.CounterVec(
		"ze_isis_auth_failures_total",
		"Total IS-IS PDUs rejected because authentication verification failed, by level, interface, and network instance.",
		[]string{labelLevel, labelInterface, labelNetworkInstance},
	)
	e.ksMu.Unlock()
	e.publishPseudonodeMetric()
	// The LSDB subsystem (isis-6) OWNS and registers its own umbrella-canonical
	// series (ze_isis_lsps / lsp_fragments / lsp_originations_total /
	// sequence_wraps_total / purges_total).
	if e.lsdb != nil {
		e.lsdb.SetMetrics(reg)
	}
	// The flooding subsystem (isis-7) OWNS and registers the flooding/SNP series
	// (ze_isis_lsps_received_total / lsps_transmitted_total / csnp_sent_total /
	// csnp_received_total / psnp_sent_total / psnp_received_total /
	// srm_resends_total / lsps_dropped_total).
	if e.flooder != nil {
		e.flooder.SetMetrics(reg)
	}
	// The SPF subsystem (isis-9) OWNS and registers the SPF series
	// (ze_isis_spf_runs_total / spf_duration_seconds / spf_nodes) and, via its
	// Installer, ze_isis_routes_installed.
	if e.spf != nil {
		e.spf.SetMetrics(reg)
	}
}

// setEventSink wires the session up/down event bus so circuits emit on the
// IS-IS events namespace (isis-4 events.go). nil leaves a discard sink.
func (e *engine) setEventSink(s *eventSink) { e.sink = s }

// installStubHandlers registers handlers for every PDU type so the dispatcher is
// wired end-to-end. The IIH types (0x0f/0x10/0x11) route to the adjacency
// handler (isis-5); the LSP/CSNP/PSNP types are stubbed until isis-6/isis-7.
func (e *engine) installStubHandlers() {
	e.dispatch.mu.Lock()
	e.dispatch.ish = e.handleIIH
	e.dispatch.mu.Unlock()
	for _, pt := range []packet.PDUType{
		packet.PDUTypeL1LANHello, packet.PDUTypeL2LANHello, packet.PDUTypeP2PHello,
	} {
		e.dispatch.register(pt, e.handleIIH)
	}
	stub := func(transport.RawFrame) {} // no-op: lsdb/flooding land in isis-6/7
	for _, pt := range []packet.PDUType{
		packet.PDUTypeL1LSP, packet.PDUTypeL2LSP,
		packet.PDUTypeL1CSNP, packet.PDUTypeL2CSNP,
		packet.PDUTypeL1PSNP, packet.PDUTypeL2PSNP,
	} {
		e.dispatch.register(pt, stub)
	}
}

// handleIIH routes a received IIH to the circuit that owns its source ifindex.
// The transport delivers frames keyed by ifindex; the engine maps ifindex ->
// circuit and feeds the circuit the source SNPA (for the LAN three-way check)
// and the PDU. A frame whose ifindex has no live circuit is dropped. A Hello
// the circuit rejects is counted in ze_isis_frames_dropped_total under the
// transition's RejectReason.
func (e *engine) handleIIH(rf transport.RawFrame) {
	e.circuitsMu.RLock()
	c := e.circuits[rf.IfIndex].circuit
	e.circuitsMu.RUnlock()
	if c == nil {
		return
	}
	tr := c.Receive(adjacency.SNPA(rf.SrcMAC), rf.PDU)
	if tr.Rejected {
		// A discarded Hello is counted under its reason, among them RFC 5303
		// Section 3.2's invalid Adjacency Three-Way State.
		e.transport.CountDrop(c.Name(), tr.RejectReason)
	}
}

// setConfig stores the active config (used by openCircuits and reconcile). It
// also records the node's own System ID on the flooder so a received copy of our
// own LSP is recognized (isis-7 ReceiveLSP own flag).
func (e *engine) setConfig(cfg Config) {
	// Keep ordinary and pseudonode fragmentation on the same key store as their
	// level signer. Elections already acquire electMu before origMu.
	e.electMu.Lock()
	defer e.electMu.Unlock()
	e.origMu.Lock()
	defer e.origMu.Unlock()
	e.mu.Lock()
	styleChanged := e.cfg.MetricStyle != cfg.MetricStyle
	e.cfg = cfg
	e.mu.Unlock()
	if styleChanged {
		e.applyMetricStyle(cfg.MetricStyle)
	}
	if e.flooder != nil {
		e.flooder.SetSystemID(cfg.SystemID)
	}
	// Rebuild the authentication key store and (re)install the sign/verify hooks
	// from the resolved key chains (isis-10). A key-chain change on reload takes
	// effect here without a restart (hitless rotation, AC-4). A chain on a level
	// that is never formed is left out, so it has no effect.
	e.setKeyStore(cfg.withFormedChains())
	// Root SPF at the node's own System ID so Dijkstra runs from this node, and
	// scope it to the configured levels (isis-9).
	if e.spf != nil {
		e.spf.SetRoot(cfg.SystemID)
		e.spf.SetLevels(spfLevelsFor(cfg.Level))
	}
}

// applyMetricStyle hands the configured metric style to the Originator and
// drops the own and pseudo-node coalescing records, because a style change
// re-encodes every LSP this node originates while leaving each origination input
// equal. Without the drop the next originate() would skip the change as
// unchanged until the refresh interval elapsed. The caller holds electMu and
// origMu.
//
// RFC 3787 Section 5.
func (e *engine) applyMetricStyle(style lsdb.MetricStyle) {
	if e.originator == nil {
		return
	}
	if err := e.originator.SetMetricStyle(style); err != nil {
		// Only a Config built in Go without parseISISConfig carries no style; the
		// Originator then keeps the style it holds.
		e.log.Error("isis: metric style not applied, the originated LSPs keep their previous style", "err", err)
		return
	}
	e.mu.Lock()
	clear(e.lastOrigInput)
	e.mu.Unlock()
	e.disMu.Lock()
	clear(e.pnLastInput)
	clear(e.pnLastOrigAt)
	e.disMu.Unlock()
}

// spfLevelsFor maps the node's configured level to the SPF levels it computes.
func spfLevelsFor(l Level) []spf.Level {
	switch l {
	case LevelL1:
		return []spf.Level{spf.Level1}
	case LevelL2:
		return []spf.Level{spf.Level2}
	case LevelL1L2:
		return []spf.Level{spf.Level1, spf.Level2}
	default:
		panic("BUG: invalid configured IS-IS level")
	}
}

// startRuntime activates the receive, timer and link-event paths once, whether
// the first NET arrives at startup or in a later configuration commit.
func (e *engine) startRuntime() {
	e.runtimeOnce.Do(func() {
		e.subscribeIfaceEvents(getEventBus())
		e.startReceiveLoop()
		e.startAgingLoop()
		e.startFloodLoops()
		e.startDISLoop()
	})
}

// openCircuits opens a circuit per enabled, non-passive interface via the
// transport, marking each interface enabled so a later link-up event reopens it.
// It launches the receive-fan goroutine that feeds the dispatcher.
func (e *engine) openCircuits() error {
	e.lifecycleMu.Lock()
	defer e.lifecycleMu.Unlock()
	if e.closed.Load() {
		return nil
	}
	return e.openCircuitsLocked()
}

func (e *engine) openCircuitsLocked() error {
	e.mu.Lock()
	circuits := e.cfg.EnabledCircuits()
	e.mu.Unlock()

	e.startRuntime()

	for _, ic := range circuits {
		if err := e.openCircuit(ic); err != nil {
			return err
		}
	}
	// Enumerate the node's own enabled/passive interface prefixes as internal TLV
	// 135 reachability (isis-11 connected-prefix advertisement, AC-8) before the
	// first origination, so a passive interface's prefix appears in the own LSP
	// without an adjacency.
	e.refreshConnectedPrefixes()
	// Originate the node's own LSP set now that the circuits exist (an idle
	// adjacency set still produces fragment 0 advertising the node, its areas,
	// protocols, interface addresses, hostname, and overload bit). Adjacency
	// transitions re-originate as neighbors come up (the Wiring Test).
	e.originate()
	return nil
}

// hasAllEnabledCircuitsOpen reports whether every enabled non-passive circuit
// configured on e currently has an open raw socket in e.transport. Acquires
// lifecycleMu so vrffollow never observes a half-completed openCircuits or
// reconcile pass (where e.cfg already lists a circuit before openCircuit opens
// it).
func (e *engine) hasAllEnabledCircuitsOpen() bool {
	e.lifecycleMu.Lock()
	defer e.lifecycleMu.Unlock()
	if e.closed.Load() {
		return true
	}
	e.mu.Lock()
	cfg := e.cfg
	e.mu.Unlock()
	if !cfg.Present() {
		return true
	}
	for _, ic := range cfg.EnabledCircuits() {
		if !e.transport.CircuitOpen(ic.Name) {
			return false
		}
	}
	return true
}

// closeRunningCircuits closes every currently open circuit on e without
// clearing e.cfg. Called by vrffollow when a named instance's VRF device is
// deleted externally so IS-IS tears down adjacencies over the un-enslaved links
// until the VRF device returns (spec-vrf-4g AC-4 / AC-10).
func (e *engine) closeRunningCircuits() {
	e.lifecycleMu.Lock()
	defer e.lifecycleMu.Unlock()
	if e.closed.Load() {
		return
	}
	e.mu.Lock()
	names := make([]string, 0, len(e.running))
	for name := range e.running {
		names = append(names, name)
	}
	e.mu.Unlock()
	if len(names) == 0 {
		return
	}
	for _, name := range names {
		e.closeCircuit(name)
	}
	e.originate()
	e.triggerSPF()
}

// reopenCircuits closes every currently running circuit on e and reopens all
// enabled non-passive circuits from e.cfg, then refreshes connected prefixes,
// re-originates, and triggers SPF. Called by vrffollow when a named instance's
// VRF device is recreated under a new ifindex (spec-vrf-4g AC-4 / AC-10).
// Returns any joined open error so vrffollow retries with backoff.
func (e *engine) reopenCircuits() error {
	e.lifecycleMu.Lock()
	defer e.lifecycleMu.Unlock()
	if e.closed.Load() {
		return nil
	}
	e.mu.Lock()
	cfg := e.cfg
	names := make([]string, 0, len(e.running))
	for name := range e.running {
		names = append(names, name)
	}
	e.mu.Unlock()

	for _, name := range names {
		e.closeCircuit(name)
	}
	if !cfg.Present() {
		return nil
	}

	e.startRuntime()
	var openErr error
	for _, ic := range cfg.EnabledCircuits() {
		if err := e.openCircuit(ic); err != nil {
			openErr = errors.Join(openErr, circuitOpenError(ic.Name, err))
		}
	}
	e.refreshConnectedPrefixes()
	e.originate()
	e.triggerSPF()
	return openErr
}

// openCircuit enables the interface at its level and opens the raw circuit. The
// transport's EnableInterface + HandleLinkUp split lets a link that is down at
// startup open later on `interface/up`.
func (e *engine) openCircuit(ic InterfaceConfig) error {
	e.transport.EnableInterface(ic.Name, ic.Level.TransportLevel())
	if err := e.transport.HandleLinkUp(ic.Name); err != nil {
		// A refused addition is absent from running, so reconcile cannot find
		// its transport reservation when restoring the prior config. Remove it
		// now; a later link event MUST NOT open a rejected candidate circuit.
		e.transport.DisableInterface(ic.Name)
		return err
	}
	e.mu.Lock()
	e.running[ic.Name] = ic
	e.mu.Unlock()
	e.launchCircuitGoroutine(ic)
	return nil
}

// startReceiveLoop runs one goroutine that drains the transport's merged receive
// channel and routes each PDU through the dispatcher. The transport never
// switches on PDU type; this loop is the single delivery point into the
// dispatcher (Shared Contracts "Transport <-> PDU dispatcher").
func (e *engine) startReceiveLoop() {
	recv := e.transport.Receive()
	e.wg.Go(func() { e.receiveWorker(recv) })
}

// receiveWorker is the receive goroutine's body. It runs until the engine is
// canceled or recv closes; a contained panic ends only the current pass of
// receivePDUs (panic_guard.go), and the worker starts the next pass.
func (e *engine) receiveWorker(recv <-chan transport.RawFrame) {
	resume := true
	for resume {
		resume = e.receivePDUs(recv)
	}
}

// subscribeIfaceEvents wires the iface EventBus through the transport so a
// configured interface that comes up after start opens its circuit and a down
// link closes it. The transport owns the EventBus handler (non-blocking enqueue
// + worker); the engine only passes the bus through. The unsubscribe runs on
// transport.Close during shutdown.
func (e *engine) subscribeIfaceEvents(eb ze.EventBus) {
	if eb == nil {
		return
	}
	_ = e.transport.SubscribeIfaceEvents(eb)
}

// reconcileResult is the journal of a reload reconcile: which circuits were
// opened, closed, or changed-in-place. A metric-only change marks the circuit
// changed but opens/closes nothing (AC-8).
type reconcileResult struct {
	opened  []string
	closed  []string
	changed map[string]bool
	// rebuilt lists the circuits whose change could only be applied by closing and
	// reopening them (circuitNeedsRebuild). Each name is also marked changed.
	rebuilt []string
	// err retains every circuit-open failure. A runtime installer MUST restore
	// its prior config before returning a refusal to the transaction owner.
	err error
}

// reconcile diffs newCfg against the running circuits and applies the minimal
// set of changes: open added circuits, close removed ones, write a changed
// parameter into the circuit that is already up (applyCircuitParams), and close
// and reopen only the circuit whose change cannot be written in place
// (circuitNeedsRebuild). This is the journal-based incremental reload (AC-8,
// R-2), not restart-everything, and the journal it returns says which circuit
// took which of those four paths.
func (e *engine) reconcile(newCfg Config) reconcileResult {
	e.lifecycleMu.Lock()
	defer e.lifecycleMu.Unlock()
	if e.closed.Load() {
		return reconcileResult{changed: make(map[string]bool)}
	}
	res := reconcileResult{changed: make(map[string]bool)}
	e.mu.Lock()
	oldCfg := e.cfg
	e.mu.Unlock()
	identityChanged := oldCfg.SystemID != newCfg.SystemID ||
		oldCfg.Level != newCfg.Level || !slices.EqualFunc(oldCfg.NETs, newCfg.NETs, types.NET.Equal)

	// setConfig, not a bare store of e.cfg: it also rebuilds the authentication
	// key store, re-roots SPF and records the node's own System ID on the flooder.
	// A commit can change all three, the interface diff below covers none of them,
	// and setKeyStore names this call as the reload path that makes a key-chain
	// change hitless (isis-10, AC-4).
	e.setConfig(newCfg)
	if newCfg.Present() {
		e.startRuntime()
	}
	e.refreshCircuitProtocols()

	desired := make(map[string]InterfaceConfig)
	// A partial config without a NET stays idle, just as at startup. An empty
	// desired set also closes existing circuits when the last NET is removed.
	if newCfg.Present() {
		for _, ic := range newCfg.EnabledCircuits() {
			desired[ic.Name] = ic
		}
	}

	e.mu.Lock()
	current := make(map[string]InterfaceConfig, len(e.running))
	maps.Copy(current, e.running)
	e.mu.Unlock()

	// Remove circuits no longer desired.
	for name := range current {
		if _, keep := desired[name]; !keep {
			e.closeCircuit(name)
			res.closed = append(res.closed, name)
		}
	}

	// Add new circuits and reconcile changed parameters in place.
	for name, want := range desired {
		have, exists := current[name]
		switch {
		case !exists:
			if err := e.openCircuit(want); err != nil {
				res.err = errors.Join(res.err, circuitOpenError(name, err))
				continue
			}
			res.opened = append(res.opened, name)
		case identityChanged || circuitNeedsRebuild(have, want):
			// The change cannot be written into the running circuit, so the circuit
			// is closed and opened again. This flaps every adjacency on the link,
			// which is why circuitNeedsRebuild keeps the set as small as it is.
			e.closeCircuit(name)
			if err := e.openCircuit(want); err != nil {
				res.err = errors.Join(res.err, circuitOpenError(name, err))
				continue
			}
			res.changed[name] = true
			res.rebuilt = append(res.rebuilt, name)
		case !circuitParamsEqual(have, want):
			// In-place parameter change: the live socket stays open (no flap) and
			// the new values are written into the running circuit. The stored config
			// is updated FIRST, because applyCircuitParams runs the DIS election and
			// the election reads the priority back out of e.running.
			e.mu.Lock()
			e.running[name] = want
			e.mu.Unlock()
			e.applyCircuitParams(want)
			res.changed[name] = true
		}
	}

	e.refreshConnectedPrefixes()
	// Node-wide capabilities and passive-interface prefixes also affect the LSP
	// when no running circuit changes. Originate compares its complete input and
	// skips an unchanged advertisement.
	e.originate()
	// A removed level may leave the remaining LSP unchanged, but its installed
	// routes still need to be withdrawn.
	e.triggerSPF()
	e.publishBGPLS()
	e.publishLocatorOrigin()
	// The installer answers a failed reconcile with one that restores the previous
	// config, so an earlier System ID is in use again a moment later, and a purge of its
	// LSPs now would withdraw this router from its peers for that moment. The restoring
	// reconcile gets here with no error and purges what the failed one originated.
	if res.err == nil {
		e.finishWithdrawals()
	}
	return res
}

// closeCircuit disables the interface and closes its circuit. DisableInterface
// routes through HandleLinkDown -> onCircuitDown, which closes the per-circuit
// stop channel so the hello+sweep goroutine exits and clears the maps. The
// fallback retirement covers a raw down still waiting in backend Close. It MUST
// retire that captured binding before a replacement can reuse its name, even
// when the replacement has a different ifindex.
func (e *engine) closeCircuit(name string) {
	e.circuitsMu.RLock()
	var binding circuitBinding
	if c := e.circuitByName[name]; c != nil {
		binding = e.circuits[c.IfIndex()]
	}
	e.circuitsMu.RUnlock()
	e.transport.DisableInterface(name)
	if binding.circuit != nil {
		e.onCircuitDown(binding.circuit.IfIndex(), name, binding.raw)
	}
	// A concurrent down may have removed the binding before waiting for its
	// Hello worker. MUST join its complete retirement before the caller opens
	// replacement transport; DisableInterface above cannot hold this mutex
	// because its synchronous onCircuitDown callback acquires it itself.
	// onCircuitDown takes the mutex before it removes a binding and keeps it
	// until the retirement is complete, so once a binding is gone from the
	// maps, acquiring the mutex returns only after that retirement finished.
	// The mutex guards nothing here: it is released as soon as it is held.
	e.circuitLifecycleMu.Lock()
	e.circuitLifecycleMu.Unlock() //nolint:gocritic,staticcheck // badLock, SA2001: the empty critical section joins the retirement onCircuitDown holds
	e.mu.Lock()
	delete(e.running, name)
	e.mu.Unlock()
}

// circuitParamsEqual reports whether two interface configs are identical for the
// fields that affect a running circuit. Name equality is implied by the caller.
func circuitParamsEqual(a, b InterfaceConfig) bool {
	return a.Enabled == b.Enabled &&
		a.Passive == b.Passive &&
		a.CircuitType == b.CircuitType &&
		a.Level == b.Level &&
		a.Metric == b.Metric &&
		a.HelloInterval == b.HelloInterval &&
		a.HoldMult == b.HoldMult &&
		a.Priority == b.Priority &&
		// The per-level containers are compared whole: their hello-interval and
		// hold-multiplier are resolved into the circuit's Hello timers at build
		// time (levelHelloTimers, circuits.go), and their metric, priority and
		// key-chain select what the circuit advertises and signs at one level.
		a.Level1 == b.Level1 &&
		a.Level2 == b.Level2 &&
		// The address families select what the circuit advertises: the IIH's TLV
		// 232 and the IPv6 half of origination and SPF (advertisesIPv6). A circuit
		// built without them keeps answering for the old set, so the diff has to
		// see the change even though applying it needs a rebuild.
		slices.Equal(a.AddressFamily, b.AddressFamily)
}

// circuitNeedsRebuild reports whether a parameter change can only be applied by
// closing the circuit and opening it again. Three parameters decide what the
// circuit IS rather than what it advertises, and all three are read once at
// construction: the kind (broadcast or point-to-point) selects the IIH PDU type
// and whether the circuit holds DIS state at all, the level set fixes the
// adjacency levels and the Hello schedules, and the address families fix the
// IPv6 link-local address the IIH carries. Everything else applyCircuitParams
// writes into the running circuit, which is the case worth keeping cheap: a
// rebuild tears down the adjacency table and flaps every neighbor on the link.
func circuitNeedsRebuild(have, want InterfaceConfig) bool {
	if have.CircuitType != want.CircuitType {
		return true
	}
	if have.Level != want.Level {
		return true
	}
	return !slices.Equal(have.AddressFamily, want.AddressFamily)
}

// shutdown stops all circuit goroutines, the receive loop, and the transport,
// then waits for the goroutines to exit (no leak on reload or stop).
func (e *engine) shutdown() {
	e.lifecycleMu.Lock()
	e.closed.Store(true)
	e.lifecycleMu.Unlock()

	e.stopLocatorOrigin()
	e.stopBGPLS()
	e.cancel()
	// Forward-remove every IS-IS route from the Loc-RIB so a stopped engine
	// leaves no stale FIB entries (isis-9; mirrors withdrawing on neighbor loss).
	if e.spf != nil {
		e.spf.Stop()
	}
	e.transport.Close()
	e.wg.Wait()
	e.zeroGauges()
}

// zeroGauges resets every engine-owned and LSDB gauge to 0 after shutdown so
// no stale non-zero gauge value survives a stopped or removed engine (R-5).
func (e *engine) zeroGauges() {
	inst := e.metricInstance()
	e.mu.Lock()
	adjUp := e.adjUp
	adjTotal := e.adjTotal
	keys := make([][2]string, 0, len(e.publishedAdjUp))
	for k := range e.publishedAdjUp {
		keys = append(keys, k)
	}
	e.mu.Unlock()
	for _, k := range keys {
		adjUp.With(k[0], k[1], inst).Set(0)
	}
	adjTotal.With(tokenLevel1, inst).Set(0)
	adjTotal.With(tokenLevel2, inst).Set(0)

	e.disMu.Lock()
	pn := e.pseudonodeG
	e.disMu.Unlock()
	pn.With(lsdb.Level1.String(), inst).Set(0)
	pn.With(lsdb.Level2.String(), inst).Set(0)

	if e.lsdb != nil {
		e.lsdb.ResetGauges()
	}
}

// deleteInstanceGauges removes every gauge label cell for e's network instance
// after a named VRF is removed (R-5), leaving neither non-zero gauges nor
// leaked series cardinality for the deleted VRF.
func (e *engine) deleteInstanceGauges() {
	inst := e.metricInstance()
	e.mu.Lock()
	adjUp := e.adjUp
	adjTotal := e.adjTotal
	keys := make([][2]string, 0, len(e.publishedAdjUp))
	for k := range e.publishedAdjUp {
		keys = append(keys, k)
	}
	clear(e.publishedAdjUp)
	e.mu.Unlock()
	for _, k := range keys {
		adjUp.Delete(k[0], k[1], inst)
	}
	adjTotal.Delete(tokenLevel1, inst)
	adjTotal.Delete(tokenLevel2, inst)

	e.disMu.Lock()
	pn := e.pseudonodeG
	e.disMu.Unlock()
	pn.Delete(lsdb.Level1.String(), inst)
	pn.Delete(lsdb.Level2.String(), inst)

	if e.lsdb != nil {
		e.lsdb.DeleteInstanceGauges()
	}
	if e.spf != nil {
		e.spf.DeleteInstanceGauges()
	}
	if e.transport != nil {
		e.transport.DeleteInstanceGauges()
	}
}
