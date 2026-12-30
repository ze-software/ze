package flowexport

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/plugins/flowexport/enrich"
	flowexportyang "github.com/ze-software/ze/internal/plugins/flowexport/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	configRootFlowExport    = "flow-export"
	configBoolTrue          = "true"
	flowExportKeyEnrichment = "enrichment"
	flowExportKeyBGP        = "bgp"
)

// bgpRIBPlugin is the registration name of the plugin that publishes the best
// paths BGP enrichment consumes.
const bgpRIBPlugin = "bgp-rib"

var loggerPtr atomic.Pointer[slog.Logger]

var activeExporter atomic.Pointer[exporter]

var eventBusPtr atomic.Pointer[ze.EventBus]

func setEventBus(eb ze.EventBus) {
	if eb != nil {
		eventBusPtr.Store(&eb)
	}
}

func getEventBus() ze.EventBus {
	if p := eventBusPtr.Load(); p != nil {
		return *p
	}
	return nil
}

// getExporter returns the active exporter, or nil if not configured.
func getExporter() *exporter {
	return activeExporter.Load()
}

// exporterRun owns a prepared configuration until the SDK admits runtime
// requests. After OnStarted, configuration replacements take effect inline.
// The SDK serializes configure and apply with the startup callback.
type exporterRun struct {
	started bool
	next    *exporter
	config  *Config
	active  *exporter
}

func (r *exporterRun) stage(next *exporter, cfg *Config) {
	if r.next != nil {
		r.next.stop()
	}
	r.next = next
	r.config = cfg
}

// activate replaces the running exporter by the staged one.
//
// The old workers MUST stop before the new ones start. Linux knows a sampling
// filter by its interface and priority, not by the worker that installed it, so
// an old worker that stops last deletes the filter of the new one. A
// configuration that cannot start never comes here: newExporter refuses it first,
// and the running exporter keeps running.
func (r *exporterRun) activate(issues *issuequeue.Queue) {
	if r.next == nil {
		return
	}
	if old := activeExporter.Swap(r.next); old != nil {
		old.stop()
	}
	startFlowSubsystems(r.next, r.config, issues)
	r.active = r.next
	r.next = nil
	r.config = nil
}

func (r *exporterRun) stop() {
	r.stage(nil, nil)
	if r.active != nil {
		activeExporter.CompareAndSwap(r.active, nil)
		r.active.stop()
		r.active = nil
	}
}

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

func init() {
	loggerPtr.Store(slogutil.DiscardLogger())

	reg := registry.Registration{
		Name:        configRootFlowExport,
		Description: "sFlow, NetFlow v9, and IPFIX counter export",
		Features:    "yang",
		YANG:        flowexportyang.ZeFlowExportConf,
		ConfigRoots: []string{configRootFlowExport},
		// Counter export is driven by the interface rate tracker's per-second
		// snapshot callback (RegisterCollectNotify -> notifyFromRateTracker).
		// That tracker only runs inside the interface plugin's engine, which
		// is otherwise auto-loaded only when an `interface {}` section is
		// present. Declaring the dependency makes configuring flow-export
		// alone enough to start the tracker, so counter datagrams flow without
		// the operator having to also add an interface section.
		Dependencies: []string{"interface"},
		// BGP enrichment reads the best paths bgp-rib publishes as
		// ribevents.BestChange (bgpEnrichBuilder). The edge is optional: a
		// build without ze_bgp still runs flow export, and the config need
		// refuses only `enrichment bgp true` there, naming the tag. The need
		// also decides the pull, so the RIB starts on flow export's account
		// only when enrichment is on.
		OptionalDependencies: []string{bgpRIBPlugin},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{configRootFlowExport, flowExportKeyEnrichment, flowExportKeyBGP},
			Value:     configBoolTrue,
			Providers: []string{bgpRIBPlugin},
		}},
		DataPlaneFeatures: []registry.DataPlaneFeature{
			{
				ConfigPath:   "flow-export sampling",
				Why:          "flow export sampling installs a kernel traffic-control filter",
				Planes:       []string{"kernel"},
				InUseKind:    registry.DataPlaneInUsePredicate,
				InUse:        samplingDataPlaneInUse,
				DisablePaths: []string{"flow-export/sampling"},
			},
			{
				ConfigPath:   "flow-export conntrack",
				Why:          "the kernel conntrack table sees none of the flows VPP forwards",
				Planes:       []string{"kernel"},
				InUseKind:    registry.DataPlaneInUsePredicate,
				InUse:        conntrackDataPlaneInUse,
				DisablePaths: []string{"flow-export/conntrack"},
			},
		},
		RunEngine: runEngine,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			BindMetrics(reg)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
		},
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         "flow-export-conntrack-tracking",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        761,
			Dependencies: []string{"config-loaded"},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorFlowexportConntrackUnavailable},
			Check:        checkConntrackTracking,
		}, bootClockDoctorCheck},
		// The exporter runs off iface.SubscribeCollectNotify, a subscriber list
		// the daemon holds.
		RunsInProcessOnly: true,
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: flow-export: registration failed: " + err.Error())
	}
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:    "flow-export-collector-source-address",
		Path:    "flow-export/collector[*]",
		Service: "flow export collector",
		Feature: "the export to a flow collector",
		Effect:  "collector stays in the configuration and receives no datagrams",
		Target:  func(node *config.Tree, _ string) string { addr, _ := node.Get("address"); return addr },
	}); err != nil {
		panic("BUG: flow-export: source-address registration: " + err.Error())
	}

	RegisterHealthCheck()
}

// samplingDataPlaneInUse reports whether tree configures the flow-export
// sampling container, which installs a kernel traffic-control sample filter.
func samplingDataPlaneInUse(tree map[string]any) registry.DataPlaneFeatureUse {
	if configvalue.Section("flow-export/sampling", tree) == nil {
		return registry.DataPlaneFeatureUse{}
	}
	return registry.DataPlaneFeatureUse{InUse: true}
}

// conntrackDataPlaneInUse reports whether tree enables conntrack flow records
// (`flow-export conntrack enabled true`), which read only the Linux kernel
// conntrack table. An absent `enabled` leaf keeps its YANG default (`false`).
func conntrackDataPlaneInUse(tree map[string]any) registry.DataPlaneFeatureUse {
	ct := configvalue.Section("flow-export/conntrack", tree)
	if ct == nil {
		return registry.DataPlaneFeatureUse{}
	}
	if enabled, ok := configvalue.Bool(ct["enabled"]); ok {
		if enabled {
			return registry.DataPlaneFeatureUse{
				InUse:     true,
				SecondFix: "set flow-export conntrack enabled false",
			}
		}
	}
	return registry.DataPlaneFeatureUse{}
}

func runEngine(conn net.Conn) int {
	var run exporterRun
	return run.serve(conn)
}

func (r *exporterRun) serve(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("flow-export plugin starting")

	p := sdk.NewWithConn("flow-export", conn)
	defer func() { _ = p.Close() }()

	// iface.SubscribeCollectNotify below registers a callback into iface's
	// package-level subscriber list as a plain Go function call, not through
	// DirectBridge/DispatchCommand -- that only reaches the engine's real
	// rate tracker (internal/component/iface's own background collect loop)
	// when this plugin shares process memory with it. It is flow-export's
	// only counter data source, unconditional, no fallback, so an external
	// flow-export would silently never export a single datagram, with no
	// error anywhere. Refuse to start rather than degrade silently.
	if !p.IsInternal() {
		log.Error("flow-export: refusing to start as an external plugin process -- the interface rate-tracker subscription (iface.SubscribeCollectNotify) is a same-process call and would silently no-op across a process boundary; configure flow-export to run internal")
		return 1
	}

	var (
		initialized  bool
		issues       *issuequeue.Queue
		collectSubID int
	)

	// Report-bus queue over the SDK connection. Deferred before collectSubID's
	// teardown so LIFO runs r.stop() (conntrack/sampling workers) first, then
	// issues.Stop() drains final clears/errors, then p.Close() closes the conn.
	defer func() {
		if !initialized {
			return
		}
		if issues != nil {
			issues.Stop()
		}
	}()

	defer func() {
		if !initialized {
			return
		}
		if collectSubID != 0 {
			iface.UnsubscribeCollectNotify(collectSubID)
		}
		r.stop()
	}()

	ensureInit := func() {
		if initialized {
			return
		}
		initialized = true
		issues = issuequeue.Start(p)
		collectSubID = iface.SubscribeCollectNotify(notifyFromRateTracker)
	}

	// configure builds (or tears down) the exporter from a parsed config. The
	// config transaction calls it at boot, for a reload, and for the rollback of
	// a reload that another plugin refused. An empty cfg tears the exporter down
	// (a reload that removed the section). A cfg that fails changes nothing.
	configure := func(cfg *Config) error {
		ensureInit()
		if cfg.IsEmpty() {
			wasActive := r.active != nil
			r.stop()
			if wasActive {
				log.Info("flow-export stopped (configuration removed)")
			} else {
				log.Debug("flow-export: no configuration, plugin idle")
			}
			return nil
		}

		exp, err := newExporter(cfg)
		if err != nil {
			return fmt.Errorf("flow-export exporter: %w", err)
		}

		// Each warning is a SHOULD the configuration misses: reported on
		// every applied config, never refused.
		for _, warning := range adviseProtocolCollectors(cfg.Collectors) {
			log.Warn("flow-export: " + warning)
		}

		wireEncoders(exp, cfg)
		if cfg.Enrichment.BGP {
			enricher := enrich.NewEnricher()
			exp.setEnricher(enricher)
			builder := newBGPEnrichBuilder(enricher)
			builder.Start(getEventBus())
			exp.addStopper(builder.Stop)
		}
		r.stage(exp, cfg)
		if r.started {
			r.activate(issues)
		}

		log.Info("flow-export configured",
			"collectors", len(cfg.Collectors),
			"sampling", len(cfg.Sampling),
			"conntrack", cfg.Conntrack.Enabled,
			"bgp-enrichment", cfg.Enrichment.BGP)
		return nil
	}

	// parseSections extracts and validates the flow-export config from the
	// delivered sections. A reload that removed the section delivers it as "{}",
	// which is an empty Config. A delivery without the section is an empty Config
	// too, and so always present: the plugin reads no other root, so nothing else
	// can cause one.
	parseSections := func(sections []sdk.ConfigSection) (cfg *Config, present bool, err error) {
		for _, s := range sections {
			if s.Root != configRootFlowExport {
				continue
			}
			cfg, err = ParseConfig(s.Data)
			if err != nil {
				return nil, false, err
			}
			if err = cfg.Validate(); err != nil {
				return nil, false, fmt.Errorf("flow-export config: %w", err)
			}
			return cfg, true, nil
		}
		return &Config{}, true, nil
	}

	// tx keeps the configuration an apply replaced, so a commit that another
	// plugin refuses puts it back.
	tx := sdk.NewConfigTx(&Config{}, parseSections, configure)

	p.OnConfigure(tx.Configure)

	p.OnStarted(func(context.Context) error {
		ensureInit()
		r.started = true
		r.activate(issues)
		return nil
	})

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		if err := tx.Verify(sections); err != nil {
			return opererr.Wrap(err, "flow-export config verify failed",
				"the proposed flow-export settings could not be read or validated",
				"correct the reported flow-export setting and run commit verify again")
		}
		return nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error { return tx.Apply() })

	p.OnConfigRollback(func(_ string) error { return tx.Rollback() })

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRootFlowExport},
		VerifyBudget: 2,
		ApplyBudget:  10,
	}); err != nil {
		log.Error("flow-export plugin failed", "error", err)
		return 1
	}

	log.Info("flow-export plugin stopped")
	return 0
}

// wireEncoders creates and assigns protocol encoders to each collector
// using the registered encoder factories. Each collector gets a counter
// encoder and, where the protocol supports it, a flow-sample (sFlow) or
// flow-record (NetFlow v9, IPFIX) encoder for spec-2 per-flow export.
func wireEncoders(exp *exporter, cfg *Config) {
	log := loggerPtr.Load()
	for _, cc := range cfg.Collectors {
		factory := lookupEncoderFactory(cc.Protocol)
		if factory == nil {
			log.Warn("flow-export: no encoder for protocol", "protocol", cc.Protocol)
			continue
		}
		exp.setEncoder(cc.Name, factory(cc, exp.startTime))

		if fsf := lookupFlowSampleFactory(cc.Protocol); fsf != nil {
			exp.setFlowSampleEncoder(cc.Name, fsf(cc, exp.startTime))
		}
		if frf := lookupFlowRecordFactory(cc.Protocol); frf != nil {
			exp.setFlowRecordEncoder(cc.Name, frf(cc, exp.startTime))
		}
	}
}

// startFlowSubsystems starts packet sampling and conntrack flow records once
// their workers may raise or clear SDK issues. Each is gated on config;
// all teardown is registered as an exporter stopper so a config reload (which
// stops the previous exporter) releases them cleanly.
func startFlowSubsystems(exp *exporter, cfg *Config, issues *issuequeue.Queue) {
	if len(cfg.Sampling) > 0 {
		sw := newSamplingWorker(exp, cfg.Sampling)
		sw.setIssueQueue(issues)
		sw.Start()
		exp.addStopper(sw.Stop)
	}

	if cfg.Conntrack.Enabled {
		cw := newConntrackWorker(exp, cfg.Conntrack)
		cw.setIssueQueue(issues)
		cw.Start()
		exp.conntrack = cw
		exp.addStopper(cw.Stop)

		// Force a fresh conntrack dump the moment an attack is detected, so the
		// recent-flow ring reflects the in-progress attack when the DDoS
		// characterizer reads it. The periodic dump cadence is the operator's
		// active-timeout (default 60s, up to an hour), far too coarse to catch an
		// attack that confirms within seconds -- without this the characterizer
		// reads a pre-attack ring and always falls back to generic-flood. flow-export
		// already consumes the shared event bus (BGP RIB enrichment); ddosevent is a
		// core event type, so this stays a plugin->core dependency.
		if eb := getEventBus(); eb != nil {
			unsub := ddosevent.Detected.Subscribe(eb, func(_ *ddosevent.AttackDetected) {
				exp.refreshConntrack()
			})
			exp.addStopper(unsub)
		}
	}
}

// notifyFromRateTracker is the callback registered with iface.SubscribeCollectNotify.
// It converts raw []iface.InterfaceInfo into a CounterSnapshot and dispatches
// to the active exporter. Called from the iface rate tracker goroutine.
func notifyFromRateTracker(ifs []iface.InterfaceInfo) {
	exp := activeExporter.Load()
	if exp == nil {
		return
	}

	snap := CounterSnapshot{
		Time:       time.Now(),
		Interfaces: make([]InterfaceCounters, 0, len(ifs)),
	}
	for i := range ifs {
		info := &ifs[i]
		if info.Stats == nil || info.Index < 0 {
			continue
		}
		// Speed/duplex come from a sysfs read kept OFF the generic ListInterfaces
		// path (which the 1Hz rate tracker and every show/web/health caller hit);
		// only the flow-export snapshot needs them, so only it pays the read, and
		// only for the interfaces it actually exports.
		speedMbps, duplex := iface.LinkSpeedDuplex(info.Name)
		snap.Interfaces = append(snap.Interfaces, interfaceCountersFrom(info, speedMbps, duplex))
	}

	exp.notifySnapshot(snap)
}

// interfaceCountersFrom converts one iface.InterfaceInfo into the sFlow
// if_counters value type. Caller has already checked Stats != nil and Index >= 0
// and supplies the sysfs speed (Mbit/s) and duplex separately (they are not on
// InterfaceInfo to keep them off the generic ListInterfaces path).
// sFlow if_counters fields 7-18 are XDR unsigned int (32-bit); truncation from
// the kernel's uint64 counters is per spec. ifSpeed is the Mbit/s value scaled
// to bit/s (0 stays 0 when the kernel reports it unknown). Counters that
// rtnl_link_stats64 does not expose carry CounterUnavailable.
func interfaceCountersFrom(info *iface.InterfaceInfo, speedMbps int, duplex string) InterfaceCounters {
	ic := InterfaceCounters{
		Name:              info.Name,
		CounterGeneration: info.CounterGeneration,
		InPackets:         info.Stats.RxPackets,
		OutPackets:        info.Stats.TxPackets,
		IfIndex:           uint32(info.Index),
		IfType:            ifTypeFor(info.Type),
		IfSpeed:           uint64(speedMbps) * 1_000_000, // Mbit/s -> bit/s; 0 stays 0
		IfDirection:       ifDirectionFor(duplex),
		IfInOctets:        info.Stats.RxBytes,
		IfInUcastPkts:     uint32(info.Stats.RxPackets),
		IfInMulticastPkts: uint32(info.Stats.RxMulticast),
		IfInDiscards:      uint32(info.Stats.RxDropped),
		IfInErrors:        uint32(info.Stats.RxErrors),
		IfOutOctets:       info.Stats.TxBytes,
		IfOutUcastPkts:    uint32(info.Stats.TxPackets),
		IfOutDiscards:     uint32(info.Stats.TxDropped),
		IfOutErrors:       uint32(info.Stats.TxErrors),
		// rtnl_link_stats64 carries no broadcast counters, no transmit
		// multicast counter and no unknown-protocol counter, so these four
		// are unavailable on every Linux interface, on every poll. sFlow v5,
		// "Unknown counter": "Use the maximum counter value to indicate that
		// the counter is not available. Within any given sFlow session a
		// particular counter must be always available, or always
		// unavailable."
		IfInBroadcastPkts:  CounterUnavailable,
		IfInUnknownProtos:  CounterUnavailable,
		IfOutMulticastPkts: CounterUnavailable,
		IfOutBroadcastPkts: CounterUnavailable,
	}
	if info.Promisc {
		ic.IfPromiscuousMode = 1
	}
	switch info.State {
	case "up":
		ic.IfStatus = IfStatusAdminUp | IfStatusOperUp
	case "down":
		ic.IfStatus = IfStatusAdminUp
	}
	return ic
}

// ifDirectionFor maps the sysfs duplex string to the sFlow if_counters
// ifDirection field. Empty / unknown duplex (virtual or down links) maps to
// IfDirectionUnknown, leaving the field zero per the sFlow spec.
func ifDirectionFor(duplex string) uint32 {
	switch duplex {
	case "full":
		return IfDirectionFullDuplex
	case "half":
		return IfDirectionHalfDuplex
	default:
		return IfDirectionUnknown
	}
}

// ifTypeFor maps a kernel link type (link.Type()) to an IANA ifType value for
// the sFlow if_counters ifType field. Unknown kinds map to 1 (other). The
// kernel reports loopback as a plain device, so "lo" is not specially
// distinguished here; collectors key on ethernet vs tunnel, which this covers.
func ifTypeFor(linkType string) uint32 {
	switch linkType {
	case "device":
		return 6 // ethernetCsmacd
	case "bridge":
		return 209 // bridge
	case "vlan":
		return 135 // l2vlan
	case "veth", "dummy", "tuntap":
		return 53 // propVirtual
	case "gre", "gretap", "ip6gre", "ip6gretap", "ipip", "sit", "ip6tnl", "vti", "vti6", "wireguard":
		return 131 // tunnel
	default:
		return 1 // other
	}
}
