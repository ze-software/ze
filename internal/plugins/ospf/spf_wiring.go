// Design: docs/architecture/ospf/ospf-8-spf-rib.md -- engine to SPF wiring.
// This mirrors the IS-IS SPF wiring shape: LSDB changes trigger a debounced SPF
// run, SPF reads the LSDB through a narrow Source interface, and route install is
// owned by the SPF package via Loc-RIB insertion.

package ospf

import (
	"context"
	"net/netip"
	"strings"
	"time"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

func (e *engine) initSPF() error {
	tables := locrib.DefaultTables()
	if tables == nil {
		e.initSPFWithLocRIB(nil)
		return nil
	}
	table := e.routingTable()
	if table == ni.DefaultTableID {
		e.initSPFWithLocRIB(tables.Main())
		return nil
	}
	loc, err := tables.Table(table)
	if err != nil {
		return err
	}
	e.initSPFWithLocRIB(loc)
	return nil
}

func (e *engine) initSPFWithLocRIB(loc *locrib.RIB) {
	if e.lsdb == nil {
		return
	}
	e.mu.Lock()
	prevSinkCancel := e.remoteSinkCancel
	e.remoteSinkCancel = nil
	e.loc = loc
	e.mu.Unlock()
	if prevSinkCancel != nil {
		prevSinkCancel()
	}
	// OSPFv2: the neighbor table resolves the next hop across an unnumbered
	// point-to-point link, whose Router-LSA Link Data is an ifIndex, and across a
	// numbered link whose far end the Router-LSAs do not name.
	strategy := ospfspf.NewV4Strategy(engineAdjacency{eng: e})
	if e.dispatch != nil && e.dispatch.codec.IsV6() {
		// OSPFv3 family: decode the address-free v6 topology LSAs + the v6 prefix model
		// (Intra-Area-Prefix LSAs) and resolve next-hops from the adjacency table,
		// through the v6 strategy instead of the OSPFv2 default.
		strategy = v6Strategy{eng: e}
	}
	// RFC 5838: each address family installs into its own Loc-RIB family; the family is
	// derived from the engine's AF (Instance-ID range). This also corrects the IPv6-base
	// hardcode where the IPv6-unicast engine installed under family.IPv4Unicast.
	inst := ospfspf.NewInstallerFamily(loc, e.installFamily())
	if loc == nil {
		// Forked subprocess: no local Loc-RIB (default.go returns nil under
		// ze.plugin.hub.token). Ship SPF routes to the engine over RPC via the
		// route-install client and plugin run context set at engine start,
		// targeting this engine's routing table (254 for default, 1000..1999 for
		// named instances). (spec-forked-route-install, spec-vrf-4f)
		if runCtx, client := routeInstallClient(); client != nil {
			sinkCtx, sinkCancel := context.WithCancel(runCtx)
			e.mu.Lock()
			e.remoteSinkCancel = sinkCancel
			e.mu.Unlock()
			inst.SetRemoteSink(routeinstall.NewForTable(sinkCtx, client, e.routingTable()))
		}
	}
	e.spf = ospfspf.NewComputer(ospfspf.Config{
		Source:      e.lsdb,
		Resolver:    (*ospfNextHopResolver)(e),
		Installer:   inst,
		SummarySink: e.lsdb,
		Strategy:    strategy,
	})
	e.spf.SetNetworkInstance(e.metricInstance())
	// Graceful Restart (spec-ospf-ext-9): suppress FIB install/removal while the restarter is
	// in-restart or performing a graceful stop, so SPF still computes but the pre-restart FIB
	// is retained (RFC 3623 sec 2/2.1).
	e.spf.SetInstallSuppress(e.gr.suppressInstall)
	e.lsdb.SetOnChange(func(area types.AreaID) {
		if !e.isNamedInstance() {
			e.requestBGPLS()
		}
		e.triggerSPF(area)
	})
	if !e.isNamedInstance() {
		// Segment Routing (spec-ospf-ext-5, spec-fib-kernel-label-ownership): primary
		// Prefix-SID pushes are attached onto RouteEntry.Labels before Installer.Apply
		// (SetPrimaryLabeler), so they reach locrib / routeinstall.Sink atomically with
		// OSPF's IP routes in both in-process and forked modes. The post-SPF hook
		// programs only AF_MPLS entries on mpls-fib: transit swaps and pops, and the pop
		// of each own Prefix-SID whose label neighbors keep. The mpls-fib
		// Source tag and the Explicit NULL label are address-family specific; both
		// OSPFv2 and OSPFv3 share the install decision. Named instances stay outside SR
		// and BGP-LS (spec-vrf-4f P-11).
		srFib := newSRFIB(getEventBus(), e.srSourceTag())
		// A label writer that opens after SPF installed SR transit labels (fib-vpp once
		// VPP connects, or after VPP restarted with an empty FIB) asks for every entry
		// SR wants installed; subscribe before the first SPF run so none is missed.
		// The ospf-sr-label-entries doctor check answers from every srFIB the
		// process holds, until shutdown forgets this one.
		unsubscribeReplay := srFib.subscribeReplay()
		forgetLabels := srLabelSources.add(srFib)
		e.srReplayUnsub = func() {
			unsubscribeReplay()
			forgetLabels()
		}
		e.srInstaller = newSRInstaller(srFib, e.srAF(), e.srExplicitNull())
		e.spf.SetPrimaryLabeler(e.srAttachPrimaryLabels)
		e.spf.SetPostRun(func() {
			e.srInstallFromRoutes()
			e.requestBGPLS()
		})
		// Adj-SID lifecycle (spec-ospf-ext-5 AC-12/AC-13): allocate from the SRLB on Full,
		// withdraw below. The allocator is seeded lazily from the resolved SRLB config.
		e.srAdj = &srAdjManager{fib: srFib, store: srWire, self: e.cfg.RouterID, labels: map[srAdjKey]srAdjRecord{}}
	}
	// spec-ospf-ext-7: the SPF computer resolves each configured virtual link against its
	// transit area's intra-area result every run and calls back with the resolved set,
	// which drives the synthetic virtual interface up/down (RFC 2328 sec 16.1).
	e.spf.SetOnVirtualLinks(e.onVirtualLinksResolved)
	// spec-ospf-ext-6 TI-LFA: the IPv4 family resolves repair-list SR labels from ext-5's
	// Prefix-SID / Adj-SID maps in the default instance only. OSPFv3 SR label carriage
	// (RFC 8666) and named-instance SR/TI-LFA are out of scope, so those engines get
	// base-LFA next-hop selection only (a nil resolver disables TI-LFA there).
	if !e.isNamedInstance() && (e.dispatch == nil || !e.dispatch.codec.IsV6()) {
		e.spf.SetSRResolver(srTILFAResolver{e: e})
	}
}

func (e *engine) configureSPF(cfg ospfConfig) {
	if e.spf == nil {
		return
	}
	e.spf.SetRoot(cfg.RouterID)
	areas := make([]types.AreaID, 0, len(cfg.Areas))
	areaConfigs := make([]ospfspf.AreaConfig, 0, len(cfg.Areas))
	for _, area := range cfg.Areas {
		areas = append(areas, area.AreaID)
		areaConfigs = append(areaConfigs, ospfspf.AreaConfig{
			AreaID:      area.AreaID,
			Options:     ospfOptionsForAreaType(string(area.AreaType)),
			Ranges:      spfRanges(area.Ranges),
			AreaType:    string(area.AreaType),
			NoSummary:   area.NoSummary,
			DefaultCost: area.DefaultCost,
		})
	}
	e.spf.SetAreas(areas)
	e.spf.SetAreaConfigs(areaConfigs)
	e.spf.SetMaxPaths(int(cfg.MaximumPaths))
	// spec-ospf-ext-6: thread the RFC 5286 / TI-LFA fast-reroute policy into the SPF
	// computer. Disabled leaves the route set + install byte-for-byte as today.
	mode := ospfspf.FastRerouteLFA
	if cfg.FastReroute.TILFA {
		mode = ospfspf.FastRerouteTILFA
	}
	e.spf.SetFastReroute(ospfspf.FastRerouteConfig{
		Enabled:        cfg.FastReroute.Enabled,
		Mode:           mode,
		NodeProtection: cfg.FastReroute.NodeProtection,
	})
	e.configureVirtualLinks(cfg)
	e.spf.SetTimers(
		time.Duration(cfg.Timers.SPFDelayMS)*time.Millisecond,
		time.Duration(cfg.Timers.SPFHoldMS)*time.Millisecond,
		time.Duration(cfg.Timers.SPFMaxHoldMS)*time.Millisecond,
	)
	e.spf.Trigger()
}

// holdSPF keeps SPF from running on an engine that is configured and not started.
// Every run programs forwarding entries, and the plugin that writes them can still
// be starting then. instanceManager.setConfig and v6EngineSet.configure call it, and
// releaseSPF ends it. Safe to repeat.
func (e *engine) holdSPF() {
	if e.spf == nil {
		return
	}
	e.spf.Hold()
}

// releaseSPF lets SPF run, and arms the run that the configuration and the LSDB
// asked for while it was held. openInterfaces and reconcile MUST call it, because
// each can be the step that starts an engine. It does nothing when SPF is not held.
func (e *engine) releaseSPF() {
	if e.spf == nil {
		return
	}
	e.spf.Release()
}

func (e *engine) triggerSPF(area types.AreaID) {
	if e.spf == nil {
		return
	}
	e.spf.TriggerArea(area)
}

// triggerAllSPF recomputes SPF for every configured area. Used on graceful-restart exit:
// once route install is no longer suppressed, SPF re-runs and the Installer re-programs the
// FIB, refreshing the retained RTPROT_ZE kernel routes (see gr_restarter.go exitRestart).
func (e *engine) triggerAllSPF() {
	if e.spf == nil {
		return
	}
	e.mu.Lock()
	areas := make([]types.AreaID, 0, len(e.areas))
	for id := range e.areas {
		areas = append(areas, id)
	}
	e.mu.Unlock()
	e.spf.Trigger() // backbone
	for _, id := range areas {
		e.spf.TriggerArea(id)
	}
}

func spfRanges(in []rangeConfig) []ospfspf.AreaRange {
	if len(in) == 0 {
		return nil
	}
	out := make([]ospfspf.AreaRange, 0, len(in))
	for _, r := range in {
		out = append(out, ospfspf.AreaRange{Prefix: r.Prefix, Advertise: r.Advertise, Cost: r.Cost, HasCost: r.HasCost})
	}
	return out
}

// engineAdjacency is the OSPFv2 LinkAdjacency. It reads the engine's neighbor table at each
// lookup, because setMetrics replaces that table after newEngine built the SPF computer.
type engineAdjacency struct {
	eng *engine
}

func (a engineAdjacency) NextHopOnLink(area types.AreaID, root types.RouterID, localID uint32, id types.RouterID) (netip.Addr, string, bool) {
	if a.eng.neighbors == nil {
		return netip.Addr{}, "", false
	}
	return a.eng.neighbors.NextHopOnLink(area, root, localID, id)
}

func (a engineAdjacency) NextHopFromAddress(area types.AreaID, root types.RouterID, local [4]byte, id types.RouterID) (netip.Addr, string, bool) {
	if a.eng.neighbors == nil {
		return netip.Addr{}, "", false
	}
	return a.eng.neighbors.NextHopFromAddress(area, root, local, id)
}

type ospfNextHopResolver engine

// ResolveInterface names the interface of the Full neighbor at addr, or of the one Ze helps
// restart there: its routes stay although it is not Full (RFC 3623 Section 3).
func (r *ospfNextHopResolver) ResolveInterface(addr netip.Addr) (string, bool) {
	if !addr.Is4() {
		return "", false
	}
	e := (*engine)(r)
	if e.neighbors == nil {
		return "", false
	}
	want := addr.String()
	rows := e.neighbors.Snapshot()
	for i := range rows {
		if rows[i].Address == want && rows[i].State == neighborStateFull && !strings.HasPrefix(rows[i].Interface, virtualLinkNamePrefix) {
			return rows[i].Interface, true
		}
	}
	for _, name := range e.gr.helpedInterfaces(addr) {
		if e.neighbors.HasInterface(name) {
			return name, true
		}
	}
	return "", false
}
