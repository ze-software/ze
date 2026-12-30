// Design: docs/architecture/ospf/ospf-4-component-config.md -- OSPFv2 engine skeleton + dispatcher
// Related: transport/transport.go -- raw IPv4 transport consumed here
// RFC: standards/rfc/short/rfc2328.md -- OSPFv2; standards/rfc/short/rfc3101.md -- NSSA translator stability
package ospf

import (
	"context"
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
	ospfiface "github.com/ze-software/ze/internal/plugins/ospf/iface"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/ze"
)

type engine struct {
	transport Transport
	dispatch  *dispatcher
	log       *slog.Logger
	// networkInstance is the network instance this engine serves: "" or
	// ni.DefaultName for the default instance, or the named VRF.
	networkInstance string
	// table is the kernel routing table ID this engine installs SPF routes into
	// and watches for conditional default-information originate (254 for default,
	// 1000..1999 for named instances).
	table uint32
	// ipsec installs RFC 4552 kernel IPsec for the IPv6 (OSPFv3) family; nil for the
	// IPv4 family, for named network instances, and when no interface configures IPsec.
	// Set via installIPsecHooks.
	ipsec *ipsecInstaller

	// af is this engine's OSPFv3 address family (RFC 5838), derived once from its
	// Instance ID at spawn. It selects the Loc-RIB install family, the prefix address
	// width, and the AF-bit rule. For the OSPFv2 (v4Codec) engine the field is unused;
	// installFamily returns family.IPv4Unicast unconditionally there.
	af addressFamily
	// multiAF is true when the router runs more than one OSPFv3 address family, so the
	// default IPv6-unicast instance emits the AF-bit too (RFC 5838 §2.5); a lone
	// IPv6-unicast instance keeps the IPv6-base wire bytes (no AF-bit). Atomic because the
	// config-apply path writes it while the interface send goroutine reads it.
	multiAF atomic.Bool
	// draining is true once the OSPF stop drain has activated for this engine. Every
	// Router-LSA, OSPFv3 Router-referencing Intra-Area-Prefix-LSA, and injected external
	// origination reads it so re-originations during the drain wait keep MaxLinkMetric and
	// raised injected-prefix metrics. Atomic because the drain handler writes it while
	// origination, external reconciliation, and `show ospf` read it.
	draining atomic.Bool
	// mAFBitMismatch counts neighbors not brought to Full for a missing AF-bit on a
	// non-default AF (RFC 5838 §2.5), by AF. No-op until setMetrics wires a registry.
	mAFBitMismatch metrics.CounterVec

	mu         sync.Mutex
	cfg        ospfConfig
	areas      map[types.AreaID]*area
	running    map[string]interfaceConfig
	interfaces map[string]*ospfiface.Interface
	// helloHold is set while openInterfaces opens and registers the configured interfaces:
	// startInterfaceLocked then builds each runtime but records its name in helloHeld
	// instead of starting it, so no Hello leaves before the unplanned-restart Grace-LSAs
	// (RFC 3623 Section 5). releaseHelloHold starts the held runtimes. Guarded by mu.
	// helloHeld also names, at any time, an interface that cannot sign its packets yet
	// (authStore.holdsInterface); startHeldInterfaces starts that one once it can.
	helloHold bool
	helloHeld []string
	// graceHold keeps helloHold set after openInterfaces returned, because an interface
	// cannot sign the unplanned-restart Grace-LSAs yet. The boot count or the end of the
	// grace period ends it (startHeldInterfaces). Guarded by mu.
	graceHold bool
	neighbors *ospfneighbor.Table
	lsdb      *ospflsdb.LSDB
	spf       *ospfspf.Computer
	// loc is the Loc-RIB table this engine's SPF installer and default-route
	// watcher operate on; nil in a forked subprocess. Guarded by mu.
	loc *locrib.RIB
	// remoteSinkCancel cancels the child context of this engine's forked
	// routeinstall.Sink after e.spf.Stop() flushes final withdrawals. Guarded by mu.
	remoteSinkCancel context.CancelFunc
	// srInstaller attaches primary Segment Routing Prefix-SID labels onto SPF
	// routes for Loc-RIB installation and programs transit AF_MPLS swap/pop
	// entries on the shared mpls-fib bus from the post-SPF hook; nil until
	// initSPF wires it.
	srInstaller *srInstaller
	// srReplayUnsub ends the SR producer's answer to (mpls-fib, replay-request)
	// and drops it from the ospf-sr-label-entries doctor check; nil until
	// initSPF subscribes it, called by shutdown.
	srReplayUnsub func()
	// srAdj drives the Adj-SID lifecycle off the neighbor Full<->non-Full transition
	// (SRLB allocation + pop/forward install + withdraw); nil until initSPF wires it.
	srAdj *srAdjManager
	// virtualMu serializes synthetic interface start/stop across SPF and config reload.
	virtualMu sync.Mutex
	// virtualLinks is the engine-side runtime of each configured OSPF virtual link
	// (spec-ospf-ext-7), keyed by (transit area, neighbor). configureVirtualLinks builds it
	// from config; onVirtualLinksResolved (the SPF callback) drives each link up/down from
	// its transit area's SPF result; virtualLinkTopology surfaces a reachable link as a
	// synthetic backbone interface for origination. Guarded by mu.
	virtualLinks      map[virtualLinkKey]*virtualLinkRuntime
	mVirtualLinks     metrics.GaugeVec
	mVirtualCost      metrics.GaugeVec
	mVirtualAdjChgs   metrics.CounterVec
	ifaceMetric       ospfiface.Metrics
	neighborMetric    ospfneighbor.Metrics
	mASBR             metrics.GaugeVec
	mExternalLSAs     metrics.GaugeVec
	mNSSATranslations metrics.CounterVec
	mAuthFailures     metrics.CounterVec
	mInstanceMismatch metrics.CounterVec
	// opaque holds the RFC 5250 opaque-carrier metric series (spec-ospf-ext-1).
	opaque opaqueMetrics
	// ted is the RFC 3630 / RFC 5392 Traffic Engineering Database (spec-ospf-ext-2): a
	// passive, link-keyed store fed by the TE opaque consumer's OnReceive. te holds its
	// metric series. Both are owned by the TE consumer (te.go); nil-safe when TE is inert.
	ted    *ted
	te     teMetrics
	teOrig *teOriginator
	// ri is the RFC 7770 Router Information LSA metric series and riOrig the OSPFv2 opaque
	// origination state (spec-ospf-ext-3); both are AF-neutral and owned by the RI consumer
	// (ri.go). riGRState is the graceful-restart capability seam (ext-9 sets it; nil = not
	// GR-capable) feeding the RFC 7770 sec 2.5 informational bits 0/1; guarded by mu, because
	// a reload rewrites it while the retransmit loop originates the RI LSA. riSeen tracks OSPFv3
	// peer RI LSA identities already counted into ze_ospf_ri_received_total (guarded by riMu).
	ri             riMetrics
	riOrig         *riOriginator
	riGRState      func() (capable, helper bool)
	riLSAsGauge    *gaugeVecTracker
	riCapBitsGauge *gaugeVecTracker
	riMu           sync.Mutex
	riSeen         map[riOrigKey]struct{}
	// ext is the RFC 7684 Extended Prefix/Link metric series (spec-ospf-ext-4); extOrig the
	// Opaque Type 7/8 origination state (stable Opaque IDs + withdraw diffing); extRecv the
	// received-attribute resolver (lowest-Opaque-ID dedup + Type-11 reachability). All are
	// owned by the Extended Prefix/Link consumers (ext_prefix.go / ext_link.go).
	ext                extMetrics
	extOrig            *extOriginator
	extRecv            *extReceiver
	extPrefixLSAsGauge *gaugeVecTracker
	// gauge trackers zero a labeled gauge series whose label set drains between refreshes
	// (metrics.GaugeVec has no Reset): the opaque population + opaque-capable-neighbor gauges
	// (opaque.go) and the TE LSA + TE database-link gauges (te.go).
	opaqueLSAsGauge  *gaugeVecTracker
	capableNbrsGauge *gaugeVecTracker
	teLSAsGauge      *gaugeVecTracker
	teDBLinksGauge   *gaugeVecTracker
	// opaqueReachableFn is the RFC 5250 §5 originator-reachability seam for Type-11
	// opaque LSAs; set to spfASBRReachable in newEngine, overridable in tests.
	opaqueReachableFn func(types.RouterID) bool
	// nssaReachabilityFn is the RFC 3101 §3.1 translator-list reachability seam; set to
	// spfReachability in newEngine, overridable in tests.
	nssaReachabilityFn func() routerReachability
	bgpls              bgplsSource
	auth               *authStore
	// state is attached before configuration; I/O starts only when interfaces
	// start after the SDK handshake. Detached engines have no persistent state.
	state stateClient
	// bootCounter gets the durable boot counts that cryptographic signing needs.
	bootCounter *bootCounter
	// addressIssues coalesces warning transitions. Removed interfaces retain
	// only a pending clear; no address inventory or LSA snapshot is cached.
	addressIssueMu sync.Mutex
	addressIssues  map[interfaceAddressIdentity]interfaceAddressWarning
	// Nonzero IPv4 instances share the base engine's notification lifetime.
	addressIssueOwner *engine
	// translations records the network -> source-NSSA of each Type 7 this router has
	// translated to a Type 5 (RFC 3101 §3.6), so a translation can be withdrawn when its
	// source Type 7 disappears or this router loses the translator role. Guarded by mu.
	translations map[[4]byte]types.AreaID
	// redistExternals records the networks this router originates as a Type 5 by its OWN
	// redistribution. RFC 3101 §3.6: the translator must NOT translate (nor purge) a
	// network it already advertises as a redistributed Type 5 -- both paths share the one
	// (Type5, network, self) LSA key. Guarded by mu.
	redistExternals map[[4]byte]bool
	// redistV6 maps each IPv6 prefix this router redistributes to the OSPFv3 AS-External-LSA
	// (0x4005) Link State ID assigned for it -- the OSPFv3 LSID is an arbitrary index (the
	// 128-bit prefix does not fit), so it is tracked here for re-origination and withdrawal.
	// redistV6Next is the monotonic LSID allocator. Guarded by mu (v6 engine only).
	redistV6     map[netip.Prefix]types.LinkStateID
	redistV6Next uint32
	// translatorState carries the per-NSSA translator-stability grace (RFC 3101 §3.5): a
	// router that loses the election keeps translating until the stability interval
	// elapses, so a transient flap of the elected translator does not open a Type 5 gap.
	// Guarded by mu.
	translatorState map[types.AreaID]translatorGrace
	// nssaMu serializes the NSSA reconciliation (applyNSSADefaults + translateNSSA),
	// which runs from both the reconcile (config-apply) goroutine and the retransmit
	// tick: without it two passes could interleave their read-compute-write of the
	// translations / translator-grace maps and double-originate or lose a withdraw.
	// When combined with default-route coordination, lock order is
	// defaultInfoMu -> nssaMu -> mu; NSSA replay releases nssaMu before defaults.
	nssaMu sync.Mutex
	// nssaDefaultAreas tracks the areas where applyNSSADefaults owns a
	// self-originated default. It lets reconciliation withdraw defaults from
	// areas removed from config. Guarded by nssaMu.
	nssaDefaultAreas map[types.AreaID]struct{}
	// externalImports retains redistribution intent for forwarding-address and
	// P-bit changes. The NSSA reconciler owns it under nssaMu.
	externalImports map[netip.Prefix]externalImport
	// forwardingAddress is the interface forwarding-address lookup, one seam for both
	// address families. A nil value reads the live interface through interfaceIPv4Address
	// or interfaceIPv6ForwardingAddress. A test sets it to a deterministic lookup, which
	// is the only way a unit test can give a router a usable forwarding address: RFC 3101
	// Section 2.4 makes one a precondition for a P-set Type-7 LSA, so every rule that
	// applies after that precondition is unreachable without it.
	forwardingAddress func(string) (netip.Addr, bool)
	sink              *eventSink
	receiveOnce       sync.Once
	retransmitOnce    sync.Once
	// originationNotify holds at most one pending topology re-evaluation. A full
	// channel coalesces requests because the maintenance worker reads current state.
	originationNotify chan struct{}
	// defaultInfoOriginated records whether this engine currently originates the
	// Type 5 default via `default-information originate`. redistDefaultInjected records
	// whether a `redistribute` rule currently injects 0.0.0.0/0. Both intents share the
	// one Type 5 default LSA key, so each path purges it only when the OTHER intent is
	// also gone (a withdraw never drops a default the other still wants). Guarded by mu.
	defaultInfoOriginated bool
	redistDefaultInjected bool
	// defaultInfoMu serializes applyDefaultInformation so the reconcile (config-apply)
	// caller and the Loc-RIB watcher worker cannot interleave: without it a stale worker
	// run could re-originate a default that a concurrent config-disable just withdrew.
	defaultInfoMu    sync.Mutex
	defaultWatchOnce sync.Once
	// ldpSync holds the per-interface RFC 5443 / RFC 6138 LDP-IGP synchronization
	// machines; nil-safe methods make it inert when no interface enables ldp-sync.
	// ldpSyncUnsub removes the LDP event subscription on shutdown (R-7).
	ldpSync      *ldpSyncManager
	ldpSyncUnsub func()
	ctx          context.Context
	cancel       context.CancelFunc
	wg           sync.WaitGroup
	// spawnMu orders lazy maintenance registration against shutdown cancellation.
	// Nested locking MUST take mu before spawnMu. shutdown MUST release spawnMu
	// before taking mu or waiting for workers.
	spawnMu sync.Mutex
	// BFD (RFC 5880 / RFC 5881) client state. bfdClients maps a Full neighbor to its
	// single-hop BFD session; guarded by bfdMu (a dedicated lock, never nested inside mu, so
	// the subscriber can drive NeighborDown without lock-order inversion). bfdMetrics is the
	// shared ze_ospf_bfd_* series; bfdWarnOnce fires the plugin-absent warning once. Each
	// engine instance owns its own map, so a v6 down never touches a v4 neighbor (R-4).
	bfdMu       sync.Mutex
	bfdClients  map[bfdClientKey]*bfdClient
	bfdMetrics  ospfBFDMetrics
	bfdWarnOnce sync.Once
	// gr is the RFC 3623 / RFC 5187 Graceful Restart control plane (spec-ospf-ext-9): the
	// shared restarter + helper state machines. Nil-safe/inert until the operator enables
	// graceful-restart; both address families drive the same manager.
	gr *grManager
}

func newEngine(t Transport) *engine { return newEngineWithCodecAF(t, v4Codec{}, afIPv4Unicast) }

// newEngineWithCodecAF builds a default-instance engine driven by a specific wire codec
// and OSPFv3 address family (RFC 5838). newEngine is the OSPFv2 convenience wrapper
// (v4Codec, family fixed to IPv4-unicast); the IPv6 family supplies v6Codec together with
// an ospfv3 transport and the AF derived from its Instance ID, so one engine
// implementation drives every address family.
func newEngineWithCodecAF(t Transport, codec Codec, af addressFamily) *engine {
	e, err := newEngineForInstance(t, codec, af, ni.DefaultName, ni.DefaultTableID)
	if err != nil {
		panic("BUG: ospf: default instance engine init: " + err.Error())
	}
	return e
}

// newEngineForInstance builds an OSPF engine bound to a network instance and its kernel
// routing table ID. For the default instance ("" or ni.DefaultName) table defaults to
// ni.DefaultTableID (254). For a named instance table MUST pass ni.ValidateTableID
// (1000..1999). Named-instance engines isolate their Loc-RIB / forked sink to table and
// disable default-only features (Segment Routing, TI-LFA, BGP-LS).
func newEngineForInstance(t Transport, codec Codec, af addressFamily, instance string, table uint32) (*engine, error) {
	if !isNamedInstanceName(instance) {
		instance = ni.DefaultName
		table = ni.DefaultTableID
	} else if err := ni.ValidateTableID(instance, table); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	instLabel := metricInstanceLabel(instance)
	neighborMetric := ospfneighbor.NopMetrics()
	neighborMetric.NetworkInstance = instLabel
	ifaceMetric := ospfiface.NopMetrics()
	ifaceMetric.NetworkInstance = instLabel
	db := ospflsdb.New(time.Now)
	db.SetNetworkInstance(instLabel)
	if t != nil {
		t.SetNetworkInstance(instLabel)
	}
	e := &engine{
		transport:         t,
		dispatch:          newDispatcher(codec),
		log:               logger(),
		networkInstance:   instance,
		table:             table,
		af:                af,
		mAFBitMismatch:    metrics.NopRegistry{}.CounterVec("", "", nil),
		areas:             make(map[types.AreaID]*area),
		running:           make(map[string]interfaceConfig),
		interfaces:        make(map[string]*ospfiface.Interface),
		neighbors:         ospfneighbor.NewTable(neighborMetric),
		lsdb:              db,
		ifaceMetric:       ifaceMetric,
		neighborMetric:    neighborMetric,
		mASBR:             metrics.NopRegistry{}.GaugeVec("", "", nil),
		mExternalLSAs:     metrics.NopRegistry{}.GaugeVec("", "", nil),
		mNSSATranslations: metrics.NopRegistry{}.CounterVec("", "", nil),
		mAuthFailures:     metrics.NopRegistry{}.CounterVec("", "", nil),
		mInstanceMismatch: metrics.NopRegistry{}.CounterVec("", "", nil),
		opaque:            nopOpaqueMetrics(),
		auth:              newAuthStore(),
		translatorState:   make(map[types.AreaID]translatorGrace),
		translations:      make(map[[4]byte]types.AreaID),
		redistExternals:   make(map[[4]byte]bool),
		redistV6:          make(map[netip.Prefix]types.LinkStateID),
		bfdClients:        make(map[bfdClientKey]*bfdClient),
		bfdMetrics:        nopBFDMetrics(),
		ctx:               ctx,
		cancel:            cancel,
		originationNotify: make(chan struct{}, 1),
	}
	// RFC 5443 / RFC 6138 LDP-IGP sync: per-interface machines that re-originate this
	// engine's self-LSAs on every sync-state change. Nil-safe, so an engine with no
	// ldp-sync interface pays nothing. Shared by the OSPFv2 and each OSPFv3 AF engine.
	e.ldpSync = newLDPSyncManager(e.originateSelfLSAs, e.log)
	// RFC 3623 / RFC 5187 Graceful Restart control plane (spec-ospf-ext-9), shared by both
	// address families. Inert until the operator enables graceful-restart.
	e.gr = newGRManager(e)
	e.bootCounter = newBootCounter()
	db.SetTopology(e.lsdbTopology)
	e.addressIssueOwner = e
	// Graceful Restart LSDB seams (spec-ospf-ext-9): suppress the fight-back flush of the
	// restarter's own self-LSAs while in-restart (RFC 3623 sec 2), and observe content
	// changes for the helper's sec 3.2 strict-LSA-checking exit.
	db.SetSelfFlushSuppress(e.gr.suppressSelfFlush)
	db.SetContentChangeObserver(e.gr.onContentChange)
	db.SetInjectedObserver(e.countInjectedLSA)
	if err := e.initSPF(); err != nil {
		cancel()
		return nil, err
	}
	e.dispatch.areaOK = e.acceptsArea
	e.dispatch.onInstanceMismatch = e.recordInstanceMismatch
	e.installStubHandlers()
	e.installAuthHooks()
	e.opaqueReachableFn = e.spfASBRReachable
	e.nssaReachabilityFn = e.spfReachability
	e.ted = newTED()
	// RFC 5250 sec 5: the TED consults live SPF reachability so a Type-11 inter-AS entry
	// flips usable/unusable as its originator becomes reachable or not.
	e.ted.setReachable(e.routerReachable)
	e.te = nopTEMetrics()
	// Gauge trackers (zero a drained label set; see gaugeVecTracker). Initialized here for the
	// nop-metrics path; setOpaqueMetrics/setTEMetrics rebind fresh trackers with the real gauges.
	e.opaqueLSAsGauge = newGaugeVecTracker()
	e.capableNbrsGauge = newGaugeVecTracker()
	e.teLSAsGauge = newGaugeVecTracker()
	e.teDBLinksGauge = newGaugeVecTracker()
	e.teOrig = newTEOriginator(e.lsdbTopology)
	// RFC 7770 Router Information (spec-ospf-ext-3): nop metrics + trackers until setRIMetrics
	// binds the real ze_ospf_ri_* series (called via setMetrics for both the IPv4 engine and
	// each OSPFv3 AF engine, spec-ospf-ext-15); the series are deduped by name and labeled by
	// address family. The OSPFv2 opaque origination state and the OSPFv3 received-diff set are
	// per-engine.
	e.ri = nopRIMetrics()
	e.riOrig = newRIOriginator()
	e.riSeen = make(map[riOrigKey]struct{})
	e.riLSAsGauge = newGaugeVecTracker()
	e.riCapBitsGauge = newGaugeVecTracker()
	// RFC 7684 Extended Prefix/Link (spec-ospf-ext-4): nop metrics + tracker until
	// setExtMetrics binds the real ze_ospf_ext_* series; the origination and receive state
	// is per-engine.
	e.ext = nopExtMetrics()
	e.extOrig = newExtOriginator()
	e.extRecv = newExtReceiver()
	e.extPrefixLSAsGauge = newGaugeVecTracker()
	e.wireOpaqueDelivery()
	e.neighbors.SetLSDB(db)
	e.neighbors.SetHelped(e.gr.helpedNeighbor)
	e.neighbors.SetEventSink(e.neighborEventSinkValue())
	if t != nil {
		// Floods, retransmissions, acknowledgments and database exchange all use
		// the routed sender for virtual interfaces (RFC 2328 Section 15).
		db.SetTx(e.virtualSender().SendPacket)
		e.neighbors.SetSender(e.virtualSender())
		t.OnInterfaceDown(e.onInterfaceDown)
		t.OnInterfaceUp(e.onInterfaceUp)
		if mover, ok := t.(interface {
			OnInterfaceRebinding(fn func(name string, oldIfIndex int))
			OnInterfaceMoved(fn func(name string, oldIfIndex, newIfIndex int))
		}); ok {
			mover.OnInterfaceRebinding(e.onInterfaceRebinding)
			mover.OnInterfaceMoved(e.onInterfaceMoved)
		}
	}
	return e, nil
}

// isNamedInstance reports whether this engine belongs to a named network
// instance rather than the default instance.
func (e *engine) isNamedInstance() bool {
	return isNamedInstanceName(e.networkInstance)
}

// routingTable returns the kernel routing table ID this engine owns (254 for
// default, 1000..1999 for named instances).
func (e *engine) routingTable() uint32 {
	if e.table == 0 {
		return ni.DefaultTableID
	}
	return e.table
}

func (e *engine) installStubHandlers() {
	e.dispatch.register(PacketTypeHello, e.handleHello)
	e.dispatch.register(PacketTypeDBDesc, e.handleDBDesc)
	e.dispatch.register(PacketTypeLSReq, e.handleLSReq)
	e.dispatch.register(PacketTypeLSUpdate, e.handleLSUpdate)
	e.dispatch.register(PacketTypeLSAck, e.handleLSAck)
}

// receiveTarget is receiveTargetLocked under mu. The receive worker runs it on peer-derived
// input (the ifindex and the header's Area and Router ID), so the lock is released by defer:
// a panic in the lookup unwinds to the worker's boundary without leaving mu held, which
// would wedge every later packet, timer and show command of this engine.
func (e *engine) receiveTarget(ifindex int, h Header) (string, *ospfiface.Interface, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.receiveTargetLocked(ifindex, h)
}

func (e *engine) handleHello(rp transport.RawPacket, h Header) {
	name, ifc, ok := e.receiveTarget(rp.IfIndex, h)
	if !ok || ifc == nil {
		return
	}
	// The Hello body is decoded through the codec (version-specific) so a v6 instance decodes
	// via ospfv3/packet; the interface FSM consumes the AF-neutral types.Hello.
	hello, err := e.dispatch.codec.DecodeHello(rp.Payload)
	if err != nil {
		if e.transport != nil {
			e.transport.RecordDrop(name, dropReasonDecode)
		}
		return
	}
	// RFC 5838 §2.5/§2.6: a non-default AF requires the AF-bit to form an adjacency; a
	// Hello without it is dropped here so the neighbor is never brought to Full. The
	// default IPv6-unicast AF accepts a missing AF-bit (§2.6).
	if !e.afHelloAccepted(hello) {
		if e.transport != nil {
			e.transport.RecordDrop(name, dropReasonAFBit)
		}
		return
	}
	if reason := ifc.ReceiveDecodedHello(h.RouterID, rp.Src, hello, time.Now()); reason != "" && e.transport != nil {
		e.transport.RecordDrop(name, reason)
	}
}

func (e *engine) handleDBDesc(rp transport.RawPacket, h Header) {
	e.handleNeighborPacket(rp, h, PacketTypeDBDesc)
}

func (e *engine) handleLSReq(rp transport.RawPacket, h Header) {
	e.handleNeighborPacket(rp, h, PacketTypeLSReq)
}

func (e *engine) handleLSUpdate(rp transport.RawPacket, h Header) {
	name, _, ok := e.receiveTarget(rp.IfIndex, h)
	if !ok {
		return
	}
	up, err := e.dispatch.codec.DecodeLSUpdate(rp.Payload)
	if err != nil {
		if e.transport != nil {
			e.transport.RecordDrop(name, dropReasonDecode)
		}
		return
	}
	if reason := e.neighbors.AcceptsFlooding(name, h.RouterID); reason != "" {
		if e.transport != nil {
			e.transport.RecordDrop(name, reason)
		}
		return
	}
	if e.lsdb != nil {
		if reason := e.lsdb.ReceiveUpdate(ospflsdb.ReceiveInput{Interface: name, AreaID: h.AreaID, RouterID: h.RouterID, Src: rp.Src, Update: up}); reason != "" {
			if e.transport != nil {
				e.transport.RecordDrop(name, reason)
			}
			return
		}
	}
	if reason := e.neighbors.HandleLSUpdate(name, h.RouterID, up); reason != "" && e.transport != nil {
		e.transport.RecordDrop(name, reason)
	}
	// OSPFv3 Graceful Restart (RFC 5187): the native link-scope Grace-LSA (LS Type 0x000B)
	// has no opaque carrier, so the engine inspects the just-installed update for Grace-LSAs
	// and dispatches them to the shared helper. The IPv4 family instead delivers via the
	// ext-1 opaque OnReceive (graceOnReceive), so this scan is IPv6-only.
	if e.dispatch != nil && e.dispatch.codec.IsV6() {
		e.grInspectV6Update(name, up)
	}
}

func (e *engine) handleLSAck(rp transport.RawPacket, h Header) {
	name, _, ok := e.receiveTarget(rp.IfIndex, h)
	if !ok {
		return
	}
	ack, err := e.dispatch.codec.DecodeLSAck(rp.Payload)
	if err != nil {
		if e.transport != nil {
			e.transport.RecordDrop(name, dropReasonDecode)
		}
		return
	}
	if reason := e.neighbors.AcceptsFlooding(name, h.RouterID); reason != "" {
		if e.transport != nil {
			e.transport.RecordDrop(name, reason)
		}
		return
	}
	if e.lsdb != nil {
		if reason := e.lsdb.ReceiveAck(ospflsdb.AckInput{Interface: name, AreaID: h.AreaID, RouterID: h.RouterID, Ack: ack}); reason != "" && e.transport != nil {
			e.transport.RecordDrop(name, reason)
		}
	}
}

func (e *engine) handleNeighborPacket(rp transport.RawPacket, h Header, typ PacketType) {
	name, _, ok := e.receiveTarget(rp.IfIndex, h)
	if !ok {
		return
	}
	// Decode the framing body through the codec (version-specific) so the v6 instance decodes
	// via ospfv3/packet. Only DBDesc/LSReq reach here (handleDBDesc/handleLSReq); LSUpdate has
	// its own handler (its typed LSA bodies stay version-specific until the AFPrefixStrategy).
	var reason string
	// This helper serves only DD and LS Request; other packets have separate handlers.
	//exhaustive:ignore
	switch typ {
	case PacketTypeDBDesc:
		dd, err := e.dispatch.codec.DecodeDBDesc(rp.Payload)
		switch {
		case err != nil:
			reason = dropReasonDecode
		case !e.afDBDescAccepted(dd):
			// RFC 5838 §2.5/§2.6: a non-default AF drops a DBDesc without the AF-bit so the
			// neighbor is never brought to Full, mirroring the Hello-path gate.
			reason = dropReasonAFBit
		default:
			reason = e.neighbors.HandleDBDesc(name, h.RouterID, dd)
		}
	case PacketTypeLSReq:
		lsr, err := e.dispatch.codec.DecodeLSReq(rp.Payload)
		if err != nil {
			reason = dropReasonDecode
		} else {
			reason = e.neighbors.HandleLSReq(name, h.RouterID, lsr)
		}
	default:
		return
	}
	if reason != "" && e.transport != nil {
		e.transport.RecordDrop(name, reason)
	}
}

// enrolledInterfaceName names the enrolled interface a packet arrived on, under mu released
// by defer: the receive worker calls it with a peer-supplied ifindex (see receiveTarget).
func (e *engine) enrolledInterfaceName(ifindex int) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, name, ok := e.interfaceByIfIndexLocked(ifindex)
	return name, ok
}

func (e *engine) interfaceByIfIndexLocked(ifindex int) (*ospfiface.Interface, string, bool) {
	ic, ok := e.runningByIfIndexLocked(ifindex)
	if !ok {
		return nil, "", false
	}
	ifc, ok := e.interfaces[ic.Name]
	return ifc, ic.Name, ok
}

func (e *engine) runningByIfIndexLocked(ifindex int) (interfaceConfig, bool) {
	if e.transport == nil {
		return interfaceConfig{}, false
	}
	name, ok := e.transport.InterfaceNameByIfIndex(ifindex)
	if !ok {
		return interfaceConfig{}, false
	}
	ic, ok := e.running[name]
	return ic, ok
}

func (e *engine) setConfig(cfg ospfConfig) {
	e.mu.Lock()
	e.cfg = cfg
	e.areas = newAreas(cfg)
	if e.lsdb != nil {
		e.lsdb.SetSelfRouterID(cfg.RouterID)
		e.lsdb.SetTimers(ospflsdb.TimerConfig{
			MinLSArrival:  time.Duration(cfg.Timers.MinLSArrivalMS) * time.Millisecond,
			MinLSInterval: time.Duration(cfg.Timers.MinLSIntervalMS) * time.Millisecond,
		})
		areaTypes := make(map[types.AreaID]string, len(cfg.Areas))
		ntAreas := make(map[types.AreaID]bool, len(cfg.Areas))
		for _, area := range cfg.Areas {
			areaTypes[area.AreaID] = string(area.AreaType)
			// RFC 3101 Section 3.1: only a border router whose NSSATranslatorState is
			// enabled (the Always role) sets the Nt-bit; the LSDB adds the ABR check.
			if nssaTranslatorEnabled(area) {
				ntAreas[area.AreaID] = true
			}
		}
		e.lsdb.SetAreaTypes(areaTypes)
		e.lsdb.SetNSSATranslatorAreas(ntAreas)
	}
	e.mu.Unlock()
	// The engine adopts its configured Instance ID for the per-instance demux: OSPFv3 (RFC
	// 5340 sec 2.5) and OSPFv2 Multi-Instance (RFC 6549 sec 2/3.1) share the discard rule in
	// dispatcher.go. The transmit encoders must also stamp the Instance ID: setMetrics wires
	// the neighbor encoder too, but it is not called for the v6 engine, so wire both here
	// where the config (and Instance ID) is known.
	if e.dispatch != nil {
		e.dispatch.setInstanceID(cfg.InstanceID)
		e.installInstanceEncoders(cfg.InstanceID)
	}
	e.auth.configure(cfg)
	e.configureSPF(cfg)
	// RFC 3623 / RFC 5187: resolve the Graceful Restart policy onto the shared control plane
	// (restarter support/interval, helper support/strict-checking). Family-neutral.
	e.gr.configure(cfg.GracefulRestart)
	// RFC 4552 (IPv6 family only): push the desired per-interface IPsec so the
	// installer can protect an interface before it opens. An interface that does not open
	// needs none, and a warning about it goes away.
	if e.ipsec != nil {
		e.ipsec.setConfig(cfg.activeInterfaces())
	}
	e.publishBGPLS()
}

func (e *engine) acceptsArea(rp transport.RawPacket, h Header) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if ic, ok := e.runningByIfIndexLocked(rp.IfIndex); ok && ic.AreaID == h.AreaID {
		// RFC 2328 Section 8.2 case (1): a single-hop packet, whose source must be on
		// the receiving interface's network.
		return e.sourceOnInterfaceNetworkLocked(ic, rp.Src)
	}
	// RFC 2328 section 15: a routed virtual-link packet carries the backbone Area but
	// arrives on the transit interface; accept it when it matches a reachable configured
	// virtual link. Every other area mismatch remains a drop, so real-interface area
	// enforcement is unchanged.
	return e.virtualLinkTargetLocked(rp.IfIndex, h) != nil
}

// metricInstanceLabel returns the Prometheus network_instance label value for
// instance: "default" for the default instance, or the VRF name verbatim.
func metricInstanceLabel(instance string) string {
	if !isNamedInstanceName(instance) {
		return ni.DefaultName
	}
	return instance
}

// metricInstance returns the Prometheus network_instance label value for e.
func (e *engine) metricInstance() string {
	return metricInstanceLabel(e.networkInstance)
}

// deleteInstanceGauges removes every gauge label cell owned by e for its
// network_instance label when a named VRF is retired on reload/removal, so
// removed VRFs leave no stale gauges behind.
func (e *engine) deleteInstanceGauges() {
	if e == nil {
		return
	}
	inst := e.metricInstance()
	e.mu.Lock()
	mASBR := e.mASBR
	mExt := e.mExternalLSAs
	ifaces := make([]*ospfiface.Interface, 0, len(e.interfaces))
	for _, ifc := range e.interfaces {
		if ifc != nil {
			ifaces = append(ifaces, ifc)
		}
	}
	nbrs := e.neighbors
	db := e.lsdb
	computer := e.spf
	tr := e.transport
	gr := e.gr
	ldp := e.ldpSync
	opLSAs, opLSAsT := e.opaque.lsas, e.opaqueLSAsGauge
	opCap, opCapT := e.opaque.capableNbrs, e.capableNbrsGauge
	teLSAs, teLSAsT := e.te.lsas, e.teLSAsGauge
	teDB, teDBT := e.te.databaseLnks, e.teDBLinksGauge
	teUnreach := e.te.unreachable
	riLSAs, riLSAsT := e.ri.lsas, e.riLSAsGauge
	riCap, riCapT := e.ri.capabilityBit, e.riCapBitsGauge
	extPref, extPrefT := e.ext.prefixLSAs, e.extPrefixLSAsGauge
	extLink := e.ext.linkLSAs
	e.mu.Unlock()

	mASBR.Delete(inst)
	mExt.Delete(inst)
	for _, ifc := range ifaces {
		ifc.DeleteInstanceGauges()
	}
	if nbrs != nil {
		nbrs.DeleteInstanceGauges()
	}
	if db != nil {
		db.DeleteInstanceGauges()
	}
	if computer != nil {
		computer.DeleteInstanceGauges()
	}
	if tr != nil {
		tr.DeleteInstanceGauges()
	}
	if gr != nil {
		gr.deleteInstanceGauges()
	}
	e.deleteBFDInstanceGauges()
	e.deleteVirtualLinkGauges()
	if ldp != nil {
		ldp.deleteInstanceGauges()
	}
	opLSAsT.deleteAll(opLSAs)
	opCapT.deleteAll(opCap)
	teLSAsT.deleteAll(teLSAs)
	teDBT.deleteAll(teDB)
	teUnreach.Delete(inst)
	riLSAsT.deleteAll(riLSAs)
	riCapT.deleteAll(riCap)
	extPrefT.deleteAll(extPref)
	extLink.Delete(inst)
}

func (e *engine) setMetrics(reg metrics.Registry) {
	if reg == nil {
		return
	}
	inst := e.metricInstance()
	e.mu.Lock()
	e.ifaceMetric = ospfiface.Metrics{
		InterfaceUp: reg.GaugeVec(
			"ze_ospf_interface_up",
			"Current OSPF interface operational state by area, interface, and network instance.",
			[]string{labelArea, labelInterface, labelNetworkInstance},
		),
		DRElections: reg.CounterVec(
			"ze_ospf_dr_elections_total",
			"Total OSPF DR/BDR elections that changed the elected role, by interface and network instance.",
			[]string{labelInterface, labelNetworkInstance},
		),
		NBMANeighbors: reg.GaugeVec(
			"ze_ospf_nbma_neighbors",
			"Configured NBMA neighbor count by interface, address family, poll state (attempt/heard), and network instance.",
			[]string{labelInterface, "af", labelState, labelNetworkInstance},
		),
		NBMAPolls: reg.CounterVec(
			"ze_ospf_nbma_polls_total",
			"Total poll-rate Hellos sent to silent NBMA neighbors by interface, address family, and network instance.",
			[]string{labelInterface, "af", labelNetworkInstance},
		),
		PTMPHostRoutes: reg.GaugeVec(
			"ze_ospf_ptmp_host_routes",
			"Point-to-multipoint host routes contributed by interface, address family, and network instance.",
			[]string{labelInterface, "af", labelNetworkInstance},
		),
		NetworkInstance: inst,
	}
	e.neighborMetric = ospfneighbor.Metrics{
		Neighbors: reg.GaugeVec(
			"ze_ospf_neighbors",
			"Current OSPF neighbor count by area, interface, state, and network instance.",
			[]string{labelArea, labelInterface, labelState, labelNetworkInstance},
		),
		AdjacenciesFull: reg.GaugeVec(
			"ze_ospf_adjacencies_full",
			"Current number of full OSPF adjacencies by area and network instance.",
			[]string{labelArea, labelNetworkInstance},
		),
		NSMEvents: reg.CounterVec(
			"ze_ospf_nsm_events_total",
			"Total OSPF neighbor state machine events by event and network instance.",
			[]string{"event", labelNetworkInstance},
		),
		NetworkInstance: inst,
	}
	e.mASBR = reg.GaugeVec(
		"ze_ospf_asbr",
		"Whether this OSPF router is currently an AS Boundary Router, by network instance.",
		[]string{labelNetworkInstance},
	)
	e.mExternalLSAs = reg.GaugeVec(
		"ze_ospf_external_lsas",
		"Current number of self-originated OSPF Type 5 AS-External-LSAs, by network instance.",
		[]string{labelNetworkInstance},
	)
	e.mNSSATranslations = reg.CounterVec(
		"ze_ospf_nssa_translations_total",
		"Total NSSA Type 7 to Type 5 LSA translations performed by the elected translator, by area and network instance.",
		[]string{labelArea, labelNetworkInstance},
	)
	e.mAuthFailures = reg.CounterVec(
		"ze_ospf_auth_failures_total",
		"Total OSPF packets dropped for failing authentication, by interface, reason, and network instance.",
		[]string{labelInterface, labelReason, labelNetworkInstance},
	)
	e.mInstanceMismatch = reg.CounterVec(
		"ze_ospf_instance_mismatch_drops_total",
		"Total OSPF packets dropped because their Instance ID did not match the receiving engine's configured Instance ID (RFC 6549), by interface and network instance.",
		[]string{labelInterface, labelNetworkInstance},
	)
	// RFC 5838 §2.5: neighbors refused Full on a non-default AF for a missing AF-bit.
	e.mAFBitMismatch = reg.CounterVec(
		"ze_ospf_af_bit_mismatch_total",
		"Total OSPF neighbors not brought to Full for a missing RFC 5838 AF-bit on a non-default address family, by address family and network instance.",
		[]string{"af", labelNetworkInstance},
	)
	e.setOpaqueMetrics(reg)
	e.setTEMetrics(reg)
	e.setRIMetrics(reg)
	e.setExtMetrics(reg)
	e.registerVirtualLinkMetrics(reg)
	e.neighbors = ospfneighbor.NewTable(e.neighborMetric)
	e.neighbors.SetHelped(e.gr.helpedNeighbor)
	if e.lsdb != nil {
		e.lsdb.SetNetworkInstance(inst)
		e.lsdb.SetMetrics(reg)
		e.neighbors.SetLSDB(e.lsdb)
	} else {
		e.neighbors.SetLSDB(nil)
	}
	if e.transport != nil {
		e.neighbors.SetSender(e.virtualSender())
	}
	if e.dispatch != nil {
		// NewTable reset the encoder to the base v4 default; re-stamp the Instance ID so the
		// neighbor FSM (and the LSDB) keep encoding for this engine's instance (RFC 6549 /
		// RFC 5340). Idempotent for the base instance (identical output).
		e.installInstanceEncoders(e.cfg.InstanceID)
	}
	e.neighbors.SetEventSink(e.neighborEventSinkValue())
	e.mu.Unlock()
	if e.spf != nil {
		e.spf.SetNetworkInstance(inst)
		e.spf.SetMetrics(reg)
	}
	if e.ldpSync != nil {
		e.ldpSync.setNetworkInstance(inst)
		e.ldpSync.setMetrics(reg)
	}
	// RFC 3623 / RFC 5187 Graceful Restart series (spec-ospf-ext-9): ze_ospf_gr_* with a
	// family and network_instance label, registered for both the IPv4 engine and each OSPFv3 AF engine.
	e.gr.setGRMetrics(reg)
}

func (e *engine) setEventSink(s *eventSink) {
	e.mu.Lock()
	e.sink = s
	e.auth.setSink(s)
	if e.neighbors != nil {
		e.neighbors.SetEventSink(e.neighborEventSinkValue())
	}
	e.mu.Unlock()
}

func (e *engine) openInterfaces() error {
	e.mu.Lock()
	cfg := e.cfg
	e.mu.Unlock()
	if err := e.initializeState(cfg); err != nil {
		return err
	}
	e.releaseSPF()
	e.mu.Lock()
	enrolled := e.cfg.enrolledInterfaces()
	activeCount := len(e.cfg.activeInterfaces())
	// Start is two steps: open and register every configured interface with its Hellos
	// held, then originate any unplanned-restart Grace-LSAs over the open interfaces,
	// then start the Hellos. The Grace-LSA pass walks e.running, which the open fills.
	e.helloHold = true
	e.mu.Unlock()
	if activeCount > 0 && e.transport != nil {
		e.startReceiveLoop()
	}
	if len(enrolled) > 0 {
		e.startNeighborRetransmitLoop()
	}
	for i := range enrolled {
		ic := enrolled[i]
		if err := e.openConfiguredInterface(ic); err != nil {
			// A per-interface open failure is retryable, never fatal to the engine.
			// The transport leaves the interface enabled-but-not-open and its
			// RescanInterfaces re-attempts it (v3 transport.go "HandleLinkUp" doc,
			// v2 the same), and the reconcile path in this file already logs and
			// continues on the very same call. Returning the error here made this
			// the lone escalating call site, and the escalation was total: one
			// interface that cannot open (a loopback, an IPv6-disabled link, or
			// IPv6 DAD not finished) propagated through v6EngineSet.start /
			// instanceManager.start to the plugin's post-startup callback, which
			// exits the WHOLE ospf plugin -- every instance and every address
			// family -- over one link. Log the subject and keep the others.
			e.log.Warn("ospf: interface open failed", "interface", ic.Name, "err", err)
			continue
		}
	}
	// RFC 3623 Section 5: "The grace-LSAs must be originated and be sent *before* the
	// restarted router sends any OSPF Hello Packets." With unplanned-outage support
	// enabled (opt-in) and no planned fact, the Grace-LSAs flood here, while every
	// interface is open and its Hellos are still held. An interface that cannot sign yet
	// keeps both back until startHeldInterfaces. No-op by default.
	if e.gr.maybeUnplannedRestart() {
		e.releaseHelloHold()
	}
	// Create the LDP-sync machines for any enabled ldp-sync interface now open, so a
	// link that comes up before LDP originates at LSInfinity (RFC 5443 §2, AC-1).
	e.updateLDPSyncMachines()
	return nil
}

func (e *engine) openConfiguredInterface(ic interfaceConfig) error {
	e.startNeighborRetransmitLoop()
	if ic.Passive || ic.NetworkType == types.NetworkLoopback {
		e.mu.Lock()
		e.running[ic.Name] = ic
		e.startInterfaceLocked(ic)
		e.mu.Unlock()
		return nil
	}
	return e.openInterface(ic)
}

func (e *engine) openInterface(ic interfaceConfig) error {
	e.startNeighborRetransmitLoop()
	if e.transport == nil {
		e.mu.Lock()
		e.running[ic.Name] = ic
		e.startInterfaceLocked(ic)
		e.mu.Unlock()
		return nil
	}
	e.startReceiveLoop()
	// RFC 5340 Section 4.2.1: the transport discards a packet whose Instance ID is
	// not the one configured for the interface, so it is told this engine's.
	e.mu.Lock()
	instanceID := e.cfg.InstanceID
	e.mu.Unlock()
	e.transport.EnableInterface(ic.Name, instanceID)
	return e.transport.HandleLinkUp(ic.Name)
}

// startReceiveLoop starts the engine's receive worker once. The worker runs until
// the engine is canceled or the transport closes its delivery channel; a
// contained panic ends only the current pass of receivePackets (panic_guard.go),
// and the worker starts the next pass.
func (e *engine) startReceiveLoop() {
	e.receiveOnce.Do(func() {
		recv := e.transport.Receive()
		e.wg.Go(func() {
			resume := true
			for resume {
				resume = e.receivePackets(recv)
			}
		})
	})
}

// startNeighborRetransmitLoop starts the engine-owned maintenance worker once.
// Callers that enroll an interface MUST start it even without active neighbors,
// because RFC 2328 Section 12.4 MinLSInterval needs a later origination attempt.
// shutdown MUST cancel and join this worker before releasing the engine.
func (e *engine) startNeighborRetransmitLoop() {
	e.spawnMu.Lock()
	defer e.spawnMu.Unlock()
	if e.ctx.Err() != nil {
		return
	}
	if e.neighbors == nil {
		return
	}
	e.retransmitOnce.Do(func() {
		ticker := time.NewTicker(time.Second)
		e.wg.Go(func() {
			defer ticker.Stop()
			// The worker runs until engine cancellation. Requests use one pending
			// slot, and the ticker retries changes deferred by MinLSInterval.
			for {
				select {
				case <-e.ctx.Done():
					return
				case <-e.originationNotify:
					if e.ctx.Err() != nil {
						return
					}
					e.originateSelfLSAs()
				case now := <-ticker.C:
					if e.ctx.Err() != nil {
						return
					}
					e.neighbors.Retransmit(now)
					e.publishInterfaceAddressWarnings()
					// RFC 7474 Section 4
					e.startInterfacesWithOpenKey()
					if e.lsdb != nil {
						e.lsdb.RetransmitTick(now)
						e.lsdb.Tick(now)
						if e.ctx.Err() != nil {
							return
						}
						e.lsdb.RefreshSelf(now)
						e.originateSelfLSAs()
						if e.ctx.Err() != nil {
							return
						}
						// Re-evaluate the per-NSSA Type 7 default: reconcile runs this once, but a
						// transport interface joins the NSSA asynchronously (link-up after reconcile),
						// so an ABR that became attached later would otherwise never originate the
						// default. Idempotent (OriginateNSSA short-circuits an unchanged body).
						e.reconcileExternalImports()
						e.translateNSSA(now)
						topology := e.lsdbTopology()
						for idx := range topology {
							e.lsdb.FlushDelayedAcks(topology[idx].Name)
						}
						if e.ldpSync != nil {
							e.ldpSync.refreshGauges(now)
						}
					}
				}
			}
		})
	})
}

func (e *engine) subscribeIfaceEvents(eb ze.EventBus) {
	if !e.isNamedInstance() {
		e.startBGPLS(eb)
	}
	if eb == nil || e.transport == nil {
		return
	}
	_ = e.transport.SubscribeIfaceEventsForTable(eb, e.routingTable())
}

type reconcileResult struct {
	opened  []string
	closed  []string
	changed map[string]bool
}

func (e *engine) reconcile(newCfg ospfConfig) reconcileResult {
	res := reconcileResult{changed: make(map[string]bool)}
	e.mu.Lock()
	oldRouter := e.cfg.RouterID
	e.mu.Unlock()
	// An engine that had no Router ID yet has nothing to give up, and can be in a restart that it
	// resumed for the configuration it gets now.
	renamed := oldRouter != (types.RouterID{}) && oldRouter != newCfg.RouterID
	if !newCfg.Present() || renamed {
		// The reload removed OSPF, and the base engine outlives its configuration. Or it changed
		// the Router ID: the neighbors help the old one restart, and none of them can end the
		// restart of a router they do not know.
		e.gr.discardRestart()
	}
	if renamed && e.lsdb != nil {
		// RFC 2328 Appendix C.1, RFC 5340 Appendix C.1. The flush leaves under the old Router
		// ID, so it comes before e.cfg changes, and outside mu because it reads the topology. It
		// comes after the end of a restart, during which this router flushes nothing.
		e.lsdb.RetireRouterID(oldRouter)
	}
	e.mu.Lock()
	oldCfg := e.cfg
	e.cfg = newCfg
	e.areas = newAreas(newCfg)
	desiredList := newCfg.enrolledInterfaces()
	current := make(map[string]interfaceConfig, len(e.running))
	maps.Copy(current, e.running)
	e.mu.Unlock()
	// Before setConfig, or a rescan could open an interface that leaves OSPF without the
	// ipsec block it had.
	e.disableUnused(oldCfg, newCfg, current)
	e.setConfig(newCfg)
	// The base engine of a plugin that started without OSPF configuration opens its
	// interfaces here, not in openInterfaces. The release comes after setConfig, because the
	// run it arms takes the SPF delay that is set at that moment.
	e.releaseSPF()

	desired := make(map[string]interfaceConfig, len(desiredList))
	for i := range desiredList {
		desired[desiredList[i].Name] = desiredList[i]
	}
	for name := range current {
		if _, keep := desired[name]; !keep {
			e.closeInterface(name)
			res.closed = append(res.closed, name)
		}
	}
	// RFC 4552 Section 3. An interface whose IPsec changed closes here and opens again
	// below. No clear packet gets in between, because no socket is there to receive it. All
	// of them close first, so an interface can take the SPI another one gives up.
	for name := range desired {
		want := desired[name]
		have, exists := current[name]
		if !exists {
			continue
		}
		if !e.ipsecChanged(have, want) {
			continue
		}
		e.closeInterface(name)
		delete(current, name)
		res.changed[name] = true
	}
	for name := range desired {
		want := desired[name]
		have, exists := current[name]
		switch {
		case !exists:
			if err := e.openConfiguredInterface(want); err != nil {
				e.log.Warn("ospf: reconcile open failed", "interface", name, "err", err)
				continue
			}
			if !want.Passive && want.NetworkType != types.NetworkLoopback {
				res.opened = append(res.opened, name)
			}
		// A running interface whose new chain has no key that may sign yet stops here, and
		// startInterfaceLocked holds its new runtime until one may.
		case !interfaceParamsEqual(have, want) || interfaceGlobalParamsChanged(oldCfg, newCfg, want) || e.auth.lacksSendKey(name):
			if !have.Passive && have.NetworkType != types.NetworkLoopback && (want.Passive || want.NetworkType == types.NetworkLoopback) && e.transport != nil {
				e.transport.DisableInterface(name)
			}
			if (have.Passive || have.NetworkType == types.NetworkLoopback) && !want.Passive && want.NetworkType != types.NetworkLoopback {
				e.mu.Lock()
				e.stopInterfaceLocked(name)
				e.mu.Unlock()
				if err := e.openInterface(want); err != nil {
					e.log.Warn("ospf: reconcile open failed", "interface", name, "err", err)
					continue
				}
				res.opened = append(res.opened, name)
			} else {
				e.mu.Lock()
				e.running[name] = want
				e.startInterfaceLocked(want)
				e.mu.Unlock()
			}
			res.changed[name] = true
		default:
			// Cost-only changes preserve the state machine, neighbors and DR.
			// Refresh both the origination topology and the CLI runtime cost.
			e.mu.Lock()
			e.repriceInterfaceLocked(want)
			e.mu.Unlock()
		}
	}
	e.reopenOutdated(desired, res.changed)
	// Replay imports and reconcile both default-information and mandatory NSSA
	// defaults against the new configuration. Live RIB changes use watchDefaultRoute.
	e.reconcileExternalImports()
	// Re-run translator election + Type 7 -> Type 5 translation (role/attachment change).
	e.translateNSSA(time.Now())
	// An interface that waited for the boot count or for a key starts now when the new
	// config lets it send: it has a key that may sign, or it signs nothing any more.
	e.startHeldInterfaces()
	e.bootCounter.reconfigured(e)
	// Converge BFD sessions with the reloaded per-interface config: open for already-Full
	// neighbors on newly-enabled interfaces (AC-11), release on disabled/removed ones (AC-10),
	// without bouncing the adjacency.
	e.reconcileBFD(desired)
	// Bring the Adj-SIDs of already-Full neighbors in line with the reloaded Segment Routing
	// config, before the self-origination below reads them.
	e.reconcileSRAdjacencies()
	// Reconcile the per-interface LDP-sync machines to the new config (create/remove/
	// update); re-originates if the managed set changed.
	e.updateLDPSyncMachines()
	// RFC 2328 Section 12.4: "When whatever is being described by an LSA changes,
	// a new LSA is originated." Attempt publication now. MinLSInterval can defer
	// it, so the maintenance ticker retries even for passive-only enrollment.
	// The LSDB skips unchanged bodies.
	e.originateSelfLSAs()
	return res
}

// disableUnused stops the transport from opening an interface that oldCfg used and newCfg
// does not: it is gone, disabled, passive or a loopback now. An interface that never opened
// is not in running, and nothing else disables it.
func (e *engine) disableUnused(oldCfg, newCfg ospfConfig, running map[string]interfaceConfig) {
	if e.transport == nil {
		return
	}
	used := make(map[string]bool)
	activeNew := newCfg.activeInterfaces()
	for i := range activeNew {
		used[activeNew[i].Name] = true
	}
	activeOld := oldCfg.activeInterfaces()
	for i := range activeOld {
		name := activeOld[i].Name
		if used[name] {
			continue
		}
		if _, open := running[name]; open && e.ipsec == nil {
			continue // reconcile closes it below
		}
		e.transport.DisableInterface(name)
	}
}

// reopenOutdated opens each interface again that is secured for another ipsec block than
// the configured one. The transport opens interfaces from tasks of its own, so one can have
// read the old configuration while reconcile stored the new one, and running does not show
// it. All of them close before the first one opens.
//
// RFC 4552 Section 3: "OSPFv3 packets that are not protected with AH or ESP MUST be
// silently discarded."
func (e *engine) reopenOutdated(desired map[string]interfaceConfig, changed map[string]bool) {
	if e.ipsec == nil {
		return
	}
	outdated := e.ipsec.outdated()
	for _, name := range outdated {
		e.closeInterface(name)
	}
	for _, name := range outdated {
		want, ok := desired[name]
		if !ok {
			continue
		}
		changed[name] = true
		if err := e.openConfiguredInterface(want); err != nil {
			e.log.Warn("ospf: reconcile open failed", "code", codeOSPFv3IPsecInterfaceDown, "interface", name, "err", err)
		}
	}
}

// ipsecChanged reports whether a running interface has another ipsec block now. The
// transport itself opens an interface again when its link-local changes.
func (e *engine) ipsecChanged(have, want interfaceConfig) bool {
	return e.ipsec != nil && !ipsecEqual(have.IPsec, want.IPsec)
}

func (e *engine) closeInterface(name string) {
	if e.transport != nil {
		e.transport.DisableInterface(name)
	}
	e.mu.Lock()
	e.stopInterfaceLocked(name)
	delete(e.running, name)
	instance := e.cfg.InstanceID
	warningChanged := e.addressIssueOwner.queueInterfaceAddressWarning(interfaceAddressIdentity{name: name, instance: instance}, nil)
	e.mu.Unlock()
	if warningChanged {
		e.addressIssueOwner.startNeighborRetransmitLoop()
	}
	// The interface's neighbors are deleted without an NSM emit, so release their BFD sessions
	// here (outside e.mu; stopBFDSession joins the subscriber, which never needs e.mu).
	e.bfdReleaseInterface(name)
}

// forgetHeldLocked drops name from helloHeld. A runtime that stops or is replaced MUST
// leave the list: what started it later would start a stopped runtime, or start a running
// one a second time. Callers MUST hold e.mu.
func (e *engine) forgetHeldLocked(name string) {
	e.helloHeld = slices.DeleteFunc(e.helloHeld, func(held string) bool { return held == name })
}

func (e *engine) startInterfaceLocked(ic interfaceConfig) {
	e.startInterfaceWithFallbackIDLocked(ic, 0)
}

func (e *engine) startInterfaceWithFallbackIDLocked(ic interfaceConfig, fallbackID uint32) {
	e.forgetHeldLocked(ic.Name)
	if old := e.interfaces[ic.Name]; old != nil {
		old.Stop()
	}
	var sender ospfiface.Sender
	if !ic.Passive && ic.NetworkType != types.NetworkLoopback {
		sender = e.transport
	}
	cfg := e.interfaceRuntimeConfigLocked(ic)
	if cfg.InterfaceID == 0 && fallbackID != 0 {
		cfg.InterfaceID = fallbackID
	}
	if e.neighbors != nil {
		e.neighbors.ConfigureInterface(neighborInterfaceConfig(cfg, e.cfg.Opaque))
	}
	rt := ospfiface.New(cfg, sender, e.ifaceMetric)
	if e.dispatch != nil && e.dispatch.codec.IsV6() {
		rt.SetEncoder(v6Encoder{instanceID: e.cfg.InstanceID, emitAF: e.emitAFBit()})
	}
	if e.sink != nil {
		rt.SetEventSink(e.sink)
	}
	if e.neighbors != nil {
		rt.SetNeighborSink(nsmAdapter{table: e.neighbors, ipsec: e.ipsec, onChange: e.originateSelfLSAsDeferred, auth: e.auth})
	}
	e.interfaces[ic.Name] = rt
	if ic.Passive || ic.NetworkType == types.NetworkLoopback || e.transport == nil || e.transport.InterfaceOpen(ic.Name) {
		hold := e.helloHold || e.auth.holdsInterface(ic.Name)
		if hold {
			e.helloHeld = append(e.helloHeld, ic.Name)
			return
		}
		rt.Start()
	}
}

// releaseHelloHold ends the openInterfaces hold and starts the runtimes it deferred.
// Callers MUST call it only once the Grace-LSA pass of an unplanned restart is over
// (originateUnplannedGraceLSAs answered true), and MUST NOT hold e.mu. An interface that
// could not sign during that pass and can sign now gets its Grace-LSA here first
// (startReadyInterfaces). For the others the LSDB refuses a second one inside MinLSInterval.
func (e *engine) releaseHelloHold() {
	e.mu.Lock()
	e.helloHold = false
	e.graceHold = false
	e.mu.Unlock()
	// RFC 3623 Section 5
	e.startReadyInterfaces()
}

// graceLSAsMustWait reports whether the unplanned-restart Grace-LSAs must wait, because an
// opened interface cannot sign them yet. It then keeps the hold on every Hello until
// startHeldInterfaces sends them or the grace period ends. Callers MUST NOT hold e.mu.
func (e *engine) graceLSAsMustWait() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.helloHold {
		return false
	}
	e.graceHold = slices.ContainsFunc(e.helloHeld, e.auth.awaitsBootCount)
	return e.graceHold
}

// startHeldInterfaces starts the interfaces that waited for the boot count or for a key
// (authStore.holdsInterface) and can send now, after the Grace-LSAs when those waited too. bootCounter calls it when the count
// arrives, reconcile after a config change, and endRestart when the grace period is over:
// the interfaces that need no count then stop waiting for the ones that do. It does
// nothing while openInterfaces runs, because openInterfaces ends the hold itself and
// looks at the count then. Callers MUST NOT hold e.mu.
func (e *engine) startHeldInterfaces() {
	e.mu.Lock()
	if !e.helloHold {
		e.mu.Unlock()
		e.startReadyInterfaces()
		return
	}
	graceDue := e.graceHold
	e.graceHold = false
	e.mu.Unlock()
	if !graceDue {
		return
	}
	// RFC 3623 Section 5
	if e.gr.originateUnplannedGraceLSAs() {
		e.releaseHelloHold()
	}
}

// startInterfacesWithOpenKey starts the interfaces that waited for the send-lifetime of a
// key and can sign now (authStore.lacksSendKey), and stops the ones whose key may not sign
// any more (stopInterfacesWithNoOpenKey). The maintenance ticker calls it each second. A
// timer set for the start of the lifetime would miss a wall clock that NTP sets after the
// boot. While the Grace-LSAs hold every Hello back it does nothing, because the end of that
// hold starts the interfaces. Callers MUST NOT hold e.mu.
//
// RFC 7474 Section 4: "For packet transmission, the key validity interval as defined by
// SendLifetimeStart and SendLifetimeEnd must include the current time."
func (e *engine) startInterfacesWithOpenKey() {
	e.stopInterfacesWithNoOpenKey()
	e.startReadyInterfaces()
}

// stopInterfacesWithNoOpenKey stops each running interface that has no key that may sign now
// and puts it on the waiting list. The clock went back before the send-lifetime of its key,
// for example. The signer would refuse every packet while the state machine ran on. The list
// keeps the interface, so the log line comes once. Callers MUST NOT hold e.mu.
func (e *engine) stopInterfacesWithNoOpenKey() {
	for _, name := range e.holdInterfacesWithNoOpenKey() {
		log := e.log
		// The clock can move again after the interface stopped, and then no start lies ahead.
		if starts, waits := e.auth.nextStart(name); waits {
			log = log.With("starts", starts.Format(time.RFC3339))
		}
		log.Warn("ospf: the interface stops, because no key of its key chain may sign at this time",
			"code", codeOSPFAuthKeyNotStarted, "interface", name,
			"why", "every send-lifetime of its key chain starts later. The clock of the router may have gone back",
			"fix", "ze show doctor")
	}
}

// holdInterfacesWithNoOpenKey does the work of stopInterfacesWithNoOpenKey and names, in
// order, the interfaces it stopped.
func (e *engine) holdInterfacesWithNoOpenKey() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.helloHold {
		return nil
	}
	var stopped []string
	for name := range e.running {
		// An interface whose link is down has no runtime to stop, or no open socket.
		if e.interfaces[name] == nil {
			continue
		}
		if e.transport != nil && !e.transport.InterfaceOpen(name) {
			continue
		}
		if slices.Contains(e.helloHeld, name) {
			continue
		}
		// RFC 7474 Section 4
		if !e.auth.lacksSendKey(name) {
			continue
		}
		e.startInterfaceLocked(e.running[name])
		stopped = append(stopped, name)
	}
	slices.Sort(stopped)
	return stopped
}

// startReadyInterfaces starts each held interface that can sign now, after its Grace-LSA
// when the router is in an unplanned restart. While the Grace-LSAs hold every Hello back it
// does nothing. Callers MUST NOT hold e.mu.
//
// RFC 3623 Section 5: "The grace-LSAs must be originated and be sent *before* the
// restarted router sends any OSPF Hello Packets."
func (e *engine) startReadyInterfaces() {
	ready := e.readyInterfaces()
	if len(ready) == 0 {
		return
	}
	e.gr.announceLateInterfaces(ready)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.helloHold {
		return
	}
	// The lock was free during the send, so each name is judged again. An interface that
	// became ready meanwhile is not in ready, and waits for the next tick and its Grace-LSA.
	for _, name := range ready {
		if !slices.Contains(e.helloHeld, name) {
			continue
		}
		if e.auth.holdsInterface(name) {
			continue
		}
		e.forgetHeldLocked(name)
		if rt := e.interfaces[name]; rt != nil {
			rt.Start()
		}
	}
}

// readyInterfaces names the held interfaces that can sign now. It names none while the
// Grace-LSAs hold every Hello back.
func (e *engine) readyInterfaces() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.helloHold {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(e.helloHeld), e.auth.holdsInterface)
}

// silentInterfaces names, in order, the interfaces that send nothing until the next boot
// count arrives. graceHold is true when the Grace-LSAs wait for it, which silences the
// interfaces that sign nothing too. A held interface that never sends (passive or
// loopback) is not named. Callers MUST NOT hold e.mu.
func (e *engine) silentInterfaces() (names []string, graceHold bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.graceHold {
		return e.auth.heldBackInterfaces(), false
	}
	active := e.cfg.activeInterfaces()
	for i := range active {
		if slices.Contains(e.helloHeld, active[i].Name) {
			names = append(names, active[i].Name)
		}
	}
	slices.Sort(names)
	return names, true
}

// repriceInterfaceLocked updates the enrolled config that lsdbTopology reads and
// the runtime cost shown by the CLI. Explicit cost changes and auto-cost changes
// preserve the interface state machine. Callers MUST hold e.mu.
func (e *engine) repriceInterfaceLocked(ic interfaceConfig) {
	e.running[ic.Name] = ic
	rt := e.interfaces[ic.Name]
	if rt == nil {
		return
	}
	rt.SetCost(interfaceCost(ic, e.cfg.ReferenceBandwidth))
}

func (e *engine) stopInterfaceLocked(name string) {
	e.forgetHeldLocked(name)
	if rt := e.interfaces[name]; rt != nil {
		rt.Stop()
		delete(e.interfaces, name)
	}
	if e.neighbors != nil {
		e.neighbors.DeleteInterface(name)
	}
	if e.lsdb != nil {
		e.lsdb.ReleaseLink(name)
	}
}

func (e *engine) interfaceRuntimeConfigLocked(ic interfaceConfig) ospfiface.Config {
	areaKind := types.AreaTypeNormal
	for _, a := range e.cfg.Areas {
		if a.AreaID == ic.AreaID {
			areaKind = string(a.AreaType)
			break
		}
	}
	return ospfiface.Config{
		Name:               ic.Name,
		RouterID:           e.cfg.RouterID,
		AreaID:             ic.AreaID,
		AreaType:           areaKind,
		NetworkType:        string(ic.NetworkType),
		NetworkMask:        helloNetworkMask(ic.NetworkType, interfaceNetworkMask(ic.Name)),
		InterfaceAddress:   interfaceIPv4Address(ic.Name),
		Cost:               interfaceCost(ic, e.cfg.ReferenceBandwidth),
		HelloInterval:      ic.HelloInterval,
		DeadInterval:       ic.DeadInterval,
		Priority:           ic.Priority,
		Passive:            ic.Passive,
		InterfaceMTU:       interfaceMTU(ic.Name),
		MTUIgnore:          ic.MTUIgnore,
		RetransmitInterval: ic.RetransmitInterval,
		IsV6:               e.dispatch.codec.IsV6(),
		InterfaceID:        e.grInterfaceID(ic.Name),
		// RFC 6549: the OSPFv2 interface stamps this engine's Instance ID into every Hello.
		// The OSPFv3 family threads its Instance ID through the v6 encoder instead, so this
		// stays 0 for the v6 engine (its Hello encoder is swapped in startInterfaceLocked).
		InstanceID:    instanceIDForV4(e.dispatch, e.cfg.InstanceID),
		PollInterval:  ic.pollInterval(),
		NBMANeighbors: nbmaNeighbors(ic.nbmaNeighborList()),
		BFDEnabled:    ic.BFD.Enabled,
	}
}

// nbmaNeighbors maps the resolved config neighbor list to the iface runtime form.
func nbmaNeighbors(in []nbmaNeighborConfig) []ospfiface.NBMANeighbor {
	if len(in) == 0 {
		return nil
	}
	out := make([]ospfiface.NBMANeighbor, 0, len(in))
	for _, n := range in {
		out = append(out, ospfiface.NBMANeighbor{
			Address:   n.Address,
			RouterID:  n.RouterID,
			LinkLocal: n.LinkLocal,
			Priority:  n.Priority,
		})
	}
	return out
}

func neighborInterfaceConfig(cfg ospfiface.Config, opaque bool) ospfneighbor.InterfaceConfig {
	opts := ospfOptionsForAreaType(cfg.AreaType)
	// RFC 5250 §3.1 / App A.1: advertise opaque capability by setting the O-bit in
	// Database Description packets when opaque is enabled. The O-bit is a DD-only signal:
	// it is NOT set in Hellos (expectedOptionsLocked) nor part of the Hello E/N match, so
	// enabling it does not break adjacency with a non-opaque peer (A-6).
	if opaque {
		opts = opts.Set(types.OptionO)
	}
	return ospfneighbor.InterfaceConfig{
		Name:               cfg.Name,
		AreaID:             cfg.AreaID,
		RouterID:           cfg.RouterID,
		NetworkType:        cfg.NetworkType,
		InterfaceAddress:   cfg.InterfaceAddress,
		InterfaceID:        cfg.InterfaceID,
		Options:            opts,
		InterfaceMTU:       cfg.InterfaceMTU,
		MTUIgnore:          cfg.MTUIgnore,
		DeadInterval:       cfg.DeadInterval,
		RetransmitInterval: cfg.RetransmitInterval,
		BFDEnabled:         cfg.BFDEnabled,
	}
}

func ospfOptionsForAreaType(areaKind string) types.Options {
	var o types.Options
	switch areaKind {
	case types.AreaTypeStub:
		return o.Clear(types.OptionE)
	case types.AreaTypeNSSA:
		return o.Clear(types.OptionE).Set(types.OptionNP)
	default:
		return o.Set(types.OptionE)
	}
}

type neighborEventSink struct {
	sink ospfneighbor.EventSink
	// onFull/onLost bridge the AF-neutral Full<->non-Full transition to the BFD lifecycle
	// (open a session on Full, release it on leaving Full). BFD-for-OSPF layers ON TOP of the
	// existing sink + self-LSA re-origination, never in place of them.
	onFull   func(ospfneighbor.Snapshot)
	onLost   func(ospfneighbor.Snapshot)
	onChange func()
}

func (s neighborEventSink) NeighborUp(snap ospfneighbor.Snapshot) {
	if s.sink != nil {
		s.sink.NeighborUp(snap)
	}
	if s.onFull != nil {
		s.onFull(snap)
	}
	if s.onChange != nil {
		s.onChange()
	}
}

func (s neighborEventSink) NeighborDown(snap ospfneighbor.Snapshot) {
	if s.sink != nil {
		s.sink.NeighborDown(snap)
	}
	if s.onLost != nil {
		s.onLost(snap)
	}
	if s.onChange != nil {
		s.onChange()
	}
}

type nsmAdapter struct {
	table *ospfneighbor.Table
	// ipsec is the RFC 4552 installer of the IPv6-family engine, nil on the IPv4 family
	// and on a virtual link. It is told each neighbor's link-local by the Hello and each
	// drop by the state machine, and installs and removes that neighbor's outbound SA.
	ipsec *ipsecInstaller
	// onChange queues a topology re-evaluation on the engine's maintenance worker.
	// It MUST NOT originate inline: receive callbacks must return without waiting
	// for topology queries, and InterfaceDown can arrive under the engine's mu.
	onChange func()
	auth     *authStore
}

var _ ospfiface.NeighborSink = nsmAdapter{}

func (a nsmAdapter) NeighborHello(ev ospfiface.NeighborEvent) {
	if a.table == nil {
		return
	}
	// RFC 4552 §9: "the routing module must install the corresponding SPD/SAD entries
	// before starting these exchanges". ev.Address is the Hello's IPv6 source, the
	// neighbor's link-local, and table.Hello below sends the first Database Description
	// to it inline, so the neighbor's outbound SA goes in first: the kernel drops a packet
	// whose policy resolves no state.
	if a.ipsec != nil {
		a.ipsec.onNeighborSeen(ev.InterfaceName, ev.NeighborID, ev.Address)
	}
	_ = a.table.Hello(ospfneighbor.HelloInput{
		InterfaceName: ev.InterfaceName,
		AreaID:        ev.AreaID,
		LocalRouterID: ev.LocalRouterID,
		LocalDR:       ev.LocalDR,
		LocalBDR:      ev.LocalBDR,
		NeighborID:    ev.NeighborID,
		Address:       ev.Address,
		Priority:      ev.Priority,
		TwoWay:        ev.TwoWay,
		DeclaredDR:    ev.DeclaredDR,
		DeclaredBDR:   ev.DeclaredBDR,
		NetworkType:   ev.NetworkType,
		DeadInterval:  ev.DeadInterval,
		InterfaceMTU:  ev.InterfaceMTU,
		MTUIgnore:     ev.MTUIgnore,
		InterfaceID:   ev.InterfaceID,
		Now:           time.Now(),
	})
	if a.onChange != nil {
		a.onChange()
	}
}

func (a nsmAdapter) NeighborDown(interfaceName string, id types.RouterID) {
	if a.table != nil {
		a.table.NeighborDown(interfaceName, id)
	}
	if a.ipsec != nil {
		a.ipsec.onNeighborLost(interfaceName, id)
	}
	if a.auth != nil {
		// RFC 2328 App D: forget this neighbor's cryptographic receive sequence so it can
		// re-establish with any sequence after its own restart without a false replay drop.
		a.auth.resetNeighbor(interfaceName, id)
	}
	if a.onChange != nil {
		a.onChange()
	}
}

func (a nsmAdapter) AdjOK(interfaceName string, dr, bdr types.RouterID) {
	if a.table != nil {
		a.table.AdjOK(interfaceName, dr, bdr)
	}
	if a.onChange != nil {
		a.onChange()
	}
}

func (a nsmAdapter) InterfaceDown(interfaceName string) {
	if a.table != nil {
		a.table.InterfaceDown(interfaceName)
	}
	if a.ipsec != nil {
		a.ipsec.clearNeighbors(interfaceName)
	}
	if a.auth != nil {
		a.auth.resetInterface(interfaceName)
	}
	if a.onChange != nil {
		a.onChange()
	}
}

func (e *engine) markInterfaceDownLocked(name string) {
	e.forgetHeldLocked(name)
	if rt := e.interfaces[name]; rt != nil {
		rt.Stop()
	}
}

func (e *engine) onInterfaceDown(ifindex int, name string) {
	// RFC 4552: tear down the kernel IPsec for this interface before dropping adjacencies.
	if e.ipsec != nil {
		e.ipsec.onInterfaceDown(ifindex, name)
	}
	e.mu.Lock()
	e.markInterfaceDownLocked(name)
	e.mu.Unlock()
	e.reconcileExternalImports()
	// RFC 5443 §2 / A-8: interface down resets the LDP-sync machine so the next
	// bring-up starts not-synchronized (costed out). Called outside e.mu because the
	// reset re-originates (re-enters e.mu).
	if e.ldpSync != nil {
		e.ldpSync.reset(name)
	}
}

// onInterfaceUp starts an interface the transport opened. Its RFC 4552 IPsec, if it has
// any, is already in the kernel (ipsecInstaller.secure), so the first Hello is protected.
func (e *engine) onInterfaceUp(ifindex int, name string) {
	if e.startInterfaceUpLocked(name, ifindex) {
		// Bring the LDP-sync machine up in not-synchronized for a returning link.
		e.updateLDPSyncMachines()
		e.reconcileExternalImports()
	}
}

// onInterfaceRebinding preserves the interface's active OSPFv3 Interface ID
// before the transport swaps in a socket on a recreated control device.
func (e *engine) onInterfaceRebinding(name string, oldIfIndex int) {
	if oldIfIndex > 0 {
		e.grPreserveInterfaceID(name, uint32(oldIfIndex))
		return
	}
	e.grPreserveInterfaceID(name, 0)
}

// onInterfaceMoved runs after the transport has registered the rebound socket
// and closed the old socket. It ensures the Interface ID stayed preserved and
// removes the prior ifindex's IPsec policies and refcounts.
func (e *engine) onInterfaceMoved(name string, oldIfIndex, _ int) {
	if oldIfIndex > 0 {
		e.grPreserveInterfaceID(name, uint32(oldIfIndex))
	} else {
		e.grPreserveInterfaceID(name, 0)
	}
	if e.ipsec != nil {
		e.ipsec.retireMoved(name, oldIfIndex)
	}
}

// startInterfaceUpLocked (re)starts a configured, area-bound interface after a link-up
// and reports whether it did, so the caller can reconcile the LDP-sync machines outside
// e.mu (updateLDPSyncMachines re-originates, which re-enters e.mu).
func (e *engine) startInterfaceUpLocked(name string, ifindex int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.cfg.Interfaces {
		ic := &e.cfg.Interfaces[i]
		if ic.Name != name || !ic.Enabled || ic.Passive || ic.NetworkType == types.NetworkLoopback {
			continue
		}
		bound := false
		for _, a := range e.cfg.Areas {
			if a.AreaID == ic.AreaID {
				bound = true
				break
			}
		}
		if !bound {
			return false
		}
		e.running[name] = *ic
		var fallbackID uint32
		if ifindex > 0 {
			fallbackID = uint32(ifindex)
		}
		e.startInterfaceWithFallbackIDLocked(*ic, fallbackID)
		return true
	}
	return false
}

// interfaceParamsEqual compares interface restart boundaries. Cost is applied
// in place by repriceInterfaceLocked, including addition and removal of the leaf.
func interfaceParamsEqual(a, b interfaceConfig) bool {
	return a.Enabled == b.Enabled &&
		a.Passive == b.Passive &&
		a.AreaID == b.AreaID &&
		a.NetworkType == b.NetworkType &&
		a.HelloInterval == b.HelloInterval &&
		a.DeadInterval == b.DeadInterval &&
		a.Priority == b.Priority &&
		a.MTUIgnore == b.MTUIgnore &&
		a.RetransmitInterval == b.RetransmitInterval &&
		a.TransmitDelay == b.TransmitDelay &&
		a.Authentication == b.Authentication &&
		ipsecEqual(a.IPsec, b.IPsec) &&
		a.LDPSyncEnabled == b.LDPSyncEnabled &&
		a.LDPSyncHoldDown == b.LDPSyncHoldDown
}

// interfaceGlobalParamsChanged reports whether a config change outside an interface's own
// block changes what that interface STAMPS into the packets it sends, so reconcile has to
// recreate its runtime. The Router ID goes into every Hello and the area type decides the
// E-bit and the N-bit, so both do. The auto-cost numerator does NOT: the Router-LSA link
// metric is derived in lsdbTopology from e.cfg on every origination pass, and reconcile
// replaces e.cfg before it reaches an interface, so the new cost is advertised whether or
// not the interface restarts. Recreating a runtime empties its neighbor map and clears its
// DR, which on a router with forty auto-costed links is forty adjacencies dropped for a
// metric the wire was going to carry anyway (owner decision, 2026-09-09). reconcile
// re-prices such an interface in place instead, through repriceInterfaceLocked.
func interfaceGlobalParamsChanged(oldCfg, newCfg ospfConfig, ic interfaceConfig) bool {
	if oldCfg.RouterID != newCfg.RouterID {
		return true
	}
	return areaTypeFor(oldCfg, ic.AreaID) != areaTypeFor(newCfg, ic.AreaID)
}

func areaTypeFor(cfg ospfConfig, areaID types.AreaID) areaType {
	for _, a := range cfg.Areas {
		if a.AreaID == areaID {
			return a.AreaType
		}
	}
	return types.AreaTypeNormal
}

// shutdown MUST cancel and join the maintenance worker started by
// startNeighborRetransmitLoop. Callers MUST NOT hold mu or spawnMu.
//
// shutdown is safe to run more than once on the same engine: no step closes,
// joins or releases twice, because each one guards what it tears down (an
// unsubscribe or worker swapped out under its lock, a stopped flag, a
// closed-channel check, a map emptied on the first pass, an idempotent context
// cancel, a WaitGroup with nothing left to join). A later pass may still
// repeat harmless work, such as the SPF installer publishing its emptied
// counts again. A step added here MUST stay safe to repeat. The engine is
// never restarted after shutdown: its context is canceled for good.
func (e *engine) shutdown() {
	// The graceful-restart manager stops before any part of the engine does. It waits for a
	// preparation in progress, which lifts the suppression for a moment and needs the links, the
	// SPF and the state store. After it no preparation begins and no restarter or helper timer
	// acts. A graceful-restart stop retains the FIB (suppressInstall); a normal shutdown lets
	// the SPF Computer.Stop run RemoveAll.
	e.gr.stop()
	// A boot count that arrives from here on starts no interface.
	e.bootCounter.detach(e)
	e.stopBGPLS()
	// RFC 5443 R-7: drop the LDP event subscription and stop every per-interface timer
	// so no stale handler reads freed engine state during teardown.
	if e.ldpSyncUnsub != nil {
		e.ldpSyncUnsub()
		e.ldpSyncUnsub = nil
	}
	if e.ldpSync != nil {
		e.ldpSync.stop()
	}
	// spec-ospf-ext-7: stop every synthetic virtual interface (spawned goroutines) before
	// releasing the rest of the engine.
	e.stopVirtualInterfaces()
	// Release BFD sessions (and join their subscribers) before canceling the engine context.
	e.bfdStopAll()
	// Stop answering label replay requests before SPF stops, so a writer that
	// opens now is not handed SR entries the engine is tearing down.
	if e.srReplayUnsub != nil {
		e.srReplayUnsub()
		e.srReplayUnsub = nil
	}
	if e.spf != nil {
		e.spf.Stop()
	}
	e.mu.Lock()
	sinkCancel := e.remoteSinkCancel
	e.remoteSinkCancel = nil
	e.mu.Unlock()
	if sinkCancel != nil {
		sinkCancel()
	}
	// Registration holds spawnMu through wg.Go. Cancel under the same lock so
	// maintenance cannot register after the Wait below starts. Release spawnMu
	// before transport callbacks take mu or Wait joins active origination.
	e.spawnMu.Lock()
	e.cancel()
	e.spawnMu.Unlock()
	if e.transport != nil {
		e.transport.Close()
	}
	// After the transport, whose rescan could report an interface again.
	if e.ipsec != nil {
		e.ipsec.Close()
	}
	e.wg.Wait()
	if e.lsdb != nil {
		e.lsdb.EndInjections()
	}
	e.releaseSRLabels()
	e.clearInterfaceAddressWarnings()
}

// retire stops an engine that a reload removed from the configuration. A graceful restart the
// engine prepared, or is still in, ends first, so shutdown withdraws its routes and labels. The
// manager stops before that, so no operator command prepares another restart in between.
// Callers MUST NOT hold mu or spawnMu.
func (e *engine) retire() {
	e.gr.stop()
	e.gr.discardRestart()
	e.shutdown()
}

// originateSelfLSAsDeferred queues a coalesced topology re-evaluation. Its caller
// can hold mu, so it MUST NOT originate inline. The maintenance worker runs the
// request outside mu, and shutdown MUST cancel and join that worker.
func (e *engine) originateSelfLSAsDeferred() {
	e.startNeighborRetransmitLoop()
	if e.ctx.Err() != nil {
		return
	}
	select {
	case e.originationNotify <- struct{}{}:
	default: // A topology re-evaluation is already pending.
	}
}

func (e *engine) originateSelfLSAs() {
	if e.ctx.Err() != nil {
		return
	}
	// RFC 3623 sec 2: while in graceful restart the restarting router MUST NOT originate its
	// self-LSAs; it relies on its pre-restart LSAs. This is the shared chokepoint, so gating
	// it here suppresses every self-LSA type for BOTH address families (A-7).
	if e.gr.suppressOrigination() {
		return
	}
	e.mu.Lock()
	// A queued worker can wait for mu while shutdown cancels the engine.
	if e.ctx.Err() != nil {
		e.mu.Unlock()
		return
	}
	cfg := e.cfg
	e.mu.Unlock()
	if e.lsdb == nil || cfg.RouterID == (types.RouterID{}) {
		return
	}
	draining := e.draining.Load()
	// RFC 6987 Section 2: "router X announces its router-LSA to the neighbors with the cost of all non-stub links (links of the types other than 3) being set to MaxLinkMetric (defined in Section 3)."
	maxMetric := cfg.MaxMetric.RouterLSAAlways || draining
	if e.dispatch != nil && e.dispatch.codec.IsV6() {
		// OSPFv3 self-LSAs are address-free and split prefixes into a separate
		// Intra-Area-Prefix-LSA, so the IPv6 family originates through the OSPFv3
		// builder instead of the OSPFv2 lsdb.OriginateFromTopology path.
		e.v6OriginateSelf(cfg.RouterID, maxMetric, draining)
		return
	}
	e.lsdb.OriginateFromTopology(cfg.RouterID, maxMetric, draining)
	// RFC 5250 §3: when opaque capability is enabled, drive each registered consumer's
	// opaque LSA origination on the same self-LSA pass. Skipped when disabled so a router
	// without the `opaque` leaf neither advertises the O-bit nor originates opaque LSAs.
	if cfg.Opaque {
		e.originateOpaqueLSAs(cfg.RouterID)
	}
}

func (e *engine) lsdbTopology() []ospflsdb.InterfaceInfo {
	e.mu.Lock()
	cfg := e.cfg
	running := make([]interfaceConfig, 0, len(e.running))
	for name := range e.running {
		running = append(running, e.running[name])
	}
	ifaces := make(map[string]*ospfiface.Interface, len(e.interfaces))
	maps.Copy(ifaces, e.interfaces)
	e.mu.Unlock()

	out := make([]ospflsdb.InterfaceInfo, 0, len(running))
	for i := range running {
		ic := &running[i]
		areaKind := string(areaTypeFor(cfg, ic.AreaID))
		state := ""
		var dr, bdr types.RouterID
		if ifc := ifaces[ic.Name]; ifc != nil {
			state = ifc.State().String()
			dr = ifc.DR()
			bdr = ifc.BDR()
		}
		floodNeighbors := e.neighbors.FloodNeighbors(ic.Name)
		neighbors := make([]ospflsdb.NeighborInfo, 0, len(floodNeighbors))
		for _, n := range floodNeighbors {
			neighbors = append(neighbors, ospflsdb.NeighborInfo{RouterID: n.RouterID, Address: n.Address, State: n.State, InterfaceID: n.InterfaceID, OpaqueCapable: n.OpaqueCapable})
		}
		// RFC 3623 sec 3: while helping a restarting neighbor X, keep advertising the
		// adjacency to X (as Full) regardless of the live NSM state, and keep X as DR if X
		// was DR. Merge the helper sessions into the topology view (both families).
		neighbors = e.gr.mergeHelpingNeighbors(ic.Name, neighbors)
		if x, ok := e.gr.helperDR(ic.Name); ok {
			dr = x
		}
		// RFC 3623 sec 2: while this router is itself restarting, re-assert its DR role on a
		// segment where a Waiting-state Hello still lists it as DR (it was DR before restart).
		if e.gr.shouldReElectSelfDR(state == ospfiface.StateWaiting.String(), dr == cfg.RouterID) {
			dr = cfg.RouterID
		}
		isV6 := e.dispatch.codec.IsV6()
		var ipv4 interfaceIPv4Inventory
		var inventoryErr error
		if isV6 {
			ipv4.address = interfaceIPv4Address(ic.Name)
			ipv4.mask = interfaceNetworkMask(ic.Name)
		} else {
			ipv4, inventoryErr = readInterfaceIPv4Inventory(ic.Name)
		}
		ifaceID := e.grInterfaceID(ic.Name)
		if ifaceID == 0 {
			if ifc := ifaces[ic.Name]; ifc != nil {
				ifaceID = ifc.DetailSnapshot().InterfaceID
			}
		}
		info := ospflsdb.InterfaceInfo{
			Name:               ic.Name,
			AreaID:             ic.AreaID,
			AreaType:           areaKind,
			NetworkType:        string(ic.NetworkType),
			State:              state,
			Priority:           ic.Priority,
			Passive:            ic.Passive,
			Address:            ipv4.address,
			NetworkMask:        ipv4.mask,
			InterfaceID:        ifaceID,
			Cost:               interfaceCost(*ic, cfg.ReferenceBandwidth),
			RouterID:           cfg.RouterID,
			Options:            ospfOptionsForAreaType(areaKind),
			DR:                 dr,
			BDR:                bdr,
			RetransmitInterval: ic.RetransmitInterval,
			TransmitDelay:      ic.TransmitDelay,
			Neighbors:          neighbors,
			IsV6:               isV6,
			IPv6LinkLocal:      interfaceIPv6LinkLocal(ic.Name),
			IPv6Prefixes:       interfaceIPv6Prefixes(ic.Name),
			IPv6Addresses:      interfaceIPv6Addresses(ic.Name),
		}
		if !info.IsV6 {
			// RFC 2328 Section 12.4.1: attached prefixes and the primary address
			// MUST come from the same inventory outcome as the paired mask.
			info.IPv4InventoryUnavailable = inventoryErr != nil
			info.IPv4SecondaryPrefixes = ipv4.secondaryPrefixes
			e.recordInterfaceAddressRead(ic.Name, cfg.InstanceID, ifaces[ic.Name], inventoryErr)
		}
		// RFC 2328 Section 12.4.1.1: an unnumbered point-to-point link carries the
		// interface's MIB-II ifIndex as its Link Data and no stub link.
		if !info.IsV6 && interfaceUnnumbered(ic.NetworkType, info.NetworkMask) {
			info.Unnumbered = true
			info.IfIndex = interfaceIndex(ic.Name)
		}
		// RFC 5443 / RFC 6138 LDP-IGP sync: while an ldp-sync interface is not yet
		// synchronized, force the P2P link metric to LSInfinity, or (broadcast, non-
		// cut-edge) withhold the transit link. Computed at origination only, so the
		// configured cost survives for restoration.
		e.applyLDPSyncOverride(&info, *ic)
		out = append(out, info)
	}
	// spec-ospf-ext-7: append each reachable virtual link as a synthetic backbone
	// point-to-point interface so origination emits its Type-4 / RouterLinkTypeVirtual
	// record. Backbone-only by construction (the synthetic InterfaceInfo is always Area 0).
	return append(out, e.virtualLinkTopology()...)
}

// The engine's `show ospf ...` snapshot accessors live in instance_snapshots.go.
