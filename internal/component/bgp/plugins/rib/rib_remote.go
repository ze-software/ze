// Design: docs/architecture/route-selection.md -- forked RIB metric selection
package rib

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/gaissmai/bart"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// remoteRIB keeps metric reads and selected-route writes on the registered SDK
// transport. The bounded cache is cleared on every engine routing revision,
// including recursive-hop changes.
//
// installed holds the last path sent for each route, so a re-mirror of an
// unchanged best path costs no engine round trip. The in-process Loc-RIB drops
// that no-op through Path.Equal, and the forked mirror MUST drop it the same
// way. Its size is bounded by the selected routes installed in the engine.
//
// Lock order: publishMu, sendMu, mu. No install or remove request runs under mu,
// so a reader of the cached distances does not wait for one.
type remoteRIB struct {
	publishMu           sync.Mutex // Orders the best changes of sendForked.
	sendMu              sync.Mutex // Held while the sink sends (sendRoutes).
	mu                  sync.Mutex
	ctx                 context.Context
	client              *sdk.Plugin
	sink                *routeinstall.Sink
	networkInstance     string
	tableID             uint32
	revision            uint64
	costs               map[netip.Addr]igpcost.Distance
	costHosts           *bart.Lite // The unmapped next hops of costs and of the shared answers, found by a prefix that covers them.
	prospective         map[prospectiveMetricKey]igpcost.Distance
	installed           map[remoteRoute]locrib.Path
	unsent              []netip.Prefix  // Changed here, not yet acknowledged by the engine.
	changes             []forkedChanges // Best changes that wait for unsent.
	metricFailed        bool
	metricIssueRevision uint64
	metricIssueSent     uint64
}

func (remote *remoteRIB) tableNumber() uint32 {
	if remote.tableID == 0 {
		return rpc.DefaultRouteTableID
	}
	return remote.tableID
}

// remoteUnchanged reports a re-mirror the engine would treat as a no-op. It
// is locrib's own test, Path.Equal plus the equal-cost set, and it adds the
// eBGP class that Equal leaves out: sysrib keys its distance override on that
// class, and a new best from the other class can carry the same distance.
func remoteUnchanged(sent, path *locrib.Path) bool {
	return sent.Equal(*path) && sent.IsEBGP == path.IsEBGP && slices.Equal(sent.ECMP, path.ECMP)
}

// remoteRoute names one engine Loc-RIB entry this plugin owns: the source is
// always bgpProtocolID, so the family, the prefix and the instance identify it.
type remoteRoute struct {
	fam      family.Family
	prefix   netip.Prefix
	instance uint32
}

func (r *RIBManager) igpDistance(addr netip.Addr) igpcost.Distance {
	remote := r.forkRIB
	if remote == nil {
		if r.networkInstance != "" {
			return igpcost.Resolve(r.locRIB.Load(), addr)
		}
		return igpcost.Lookup(addr)
	}
	remote.mu.Lock()
	defer remote.mu.Unlock()
	if d, ok := remote.costs[addr]; ok {
		return d
	}
	cost, answered := remote.askDistanceLocked(addr)
	// refuse-by-default: guards candidateNextHopResolved -- Resolved=false excludes a non-CIDR candidate; the failed lookup is recorded, reported and not cached.
	if !answered {
		return igpcost.Distance{}
	}
	if remote.unsentMattersLocked(cost, addr) {
		remote.mu.Unlock()
		remote.sendRoutes()
		remote.mu.Lock()
		cost, answered = remote.askDistanceLocked(addr)
		// refuse-by-default: guards candidateNextHopResolved -- the second question failed like the first can.
		if !answered {
			return igpcost.Distance{}
		}
	}
	// Another goroutine can have elected a route while the first ones were sent.
	if !remote.unsentMattersLocked(cost, addr) {
		remote.keepCostLocked(addr, cost)
	}
	return cost
}

// askDistanceLocked asks the engine for the distance to addr. answered is false
// when the engine did not answer. Caller MUST hold remote.mu.
func (remote *remoteRIB) askDistanceLocked(addr netip.Addr) (distance igpcost.Distance, answered bool) {
	ctx, cancel := context.WithTimeout(remote.ctx, nextHopMetricTimeout)
	defer cancel()
	out, err := remote.client.RouteMetricsInInstance(ctx, remote.networkInstance, remote.tableNumber(), []string{addr.String()})
	if err != nil {
		if remote.noteMetricFailure(true) {
			logger().Error(remoteMetricProblem, "code", codeRemoteMetricFailure, "next-hop", addr, "error", err)
		}
		return igpcost.Distance{}, false
	}
	remote.noteMetricFailure(false)
	return remoteDistance(out.Distances[0]), true
}

// keepCostLocked caches one answer until the next routing revision.
// Caller MUST hold remote.mu.
func (remote *remoteRIB) keepCostLocked(addr netip.Addr, cost igpcost.Distance) {
	if len(remote.costs) >= 4096 {
		// Non-best candidates can churn next hops without changing the engine
		// revision. Bound their cache independently of retained route count.
		remote.clearCostsLocked()
	}
	remote.costs[addr] = cost
	remote.indexHostLocked(addr)
}

// indexHostLocked lets noteUnsentLocked find the answers kept for addr.
// Caller MUST hold remote.mu.
func (remote *remoteRIB) indexHostLocked(addr netip.Addr) {
	if remote.costHosts == nil {
		remote.costHosts = new(bart.Lite)
	}
	host := addr.Unmap()
	remote.costHosts.Insert(netip.PrefixFrom(host, host.BitLen()))
}

// clearCostsLocked forgets every cached answer. Caller MUST hold remote.mu.
func (remote *remoteRIB) clearCostsLocked() {
	clear(remote.costs)
	remote.costHosts = nil
}

// igpDistanceCached reads the last cached IGP distance for addr without issuing
// an engine RPC. A cache miss returns the zero unresolved Distance (fail-closed)
// so show commands never stall on a failing route-metrics RPC.
func (remote *remoteRIB) igpDistanceCached(addr netip.Addr) igpcost.Distance {
	remote.mu.Lock()
	distance := remote.costs[addr]
	remote.mu.Unlock()
	return distance
}

// setupRemoteRIB binds the forked route-install Sink and remote metric lookups
// to the plugin run context so stopping bgp-rib unblocks pending engine RPCs.
func (r *RIBManager) setupRemoteRIB(ctx context.Context) {
	if ctx == nil {
		panic("BUG: bgp-rib: setupRemoteRIB called with nil context")
	}
	tableID := r.tableNumber()
	r.forkRIB = &remoteRIB{
		ctx:             ctx,
		client:          r.plugin,
		sink:            routeinstall.NewForTable(ctx, r.plugin, tableID),
		networkInstance: r.networkInstance,
		tableID:         tableID,
		costs:           make(map[netip.Addr]igpcost.Distance),
		installed:       make(map[remoteRoute]locrib.Path),
	}
}

func (r *RIBManager) runRemoteMetrics(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.reportRemoteMetricIssue(ctx)
			poll, cancel := context.WithTimeout(ctx, nextHopMetricTimeout)
			out, err := r.plugin.RouteMetricsInInstance(poll, r.networkInstance, r.tableNumber(), nil)
			cancel()
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				logger().Error(remoteMetricProblem, "code", codeRemoteMetricFailure, "error", err)
				// Preserve the mandatory feed's fatal lifecycle, but retain an error
				// event before Close removes this process's active warnings.
				r.reportRemoteMetricFailure(ctx)
				_ = r.plugin.Close()
				return
			}
			r.forkRIB.mu.Lock()
			changed := out.Revision != r.forkRIB.revision
			if r.forkRIB.metricFailed {
				// A failed admission was deliberately not cached. Retry retained
				// paths even when the routing table itself has not changed.
				changed = true
			}
			r.forkRIB.noteMetricFailure(false)
			if changed {
				r.forkRIB.revision = out.Revision
				r.forkRIB.clearCostsLocked()
				clear(r.forkRIB.prospective)
			}
			r.forkRIB.mu.Unlock()
			if changed {
				r.reselectAIGPRoutes()
			}
			r.reportRemoteMetricIssue(ctx)
		}
	}
}

const codeRemoteMetricFailure = "doctor-bgp-next-hop-metrics"

const remoteMetricProblem = "The BGP RIB could not read next-hop reachability from the engine; affected paths cannot be selected. Inspect the plugin connection with ze show doctor."

const remoteMetricFix = "ze show doctor"

const remoteIssueSubject = string(sourcePolicyOwner)

// noteMetricFailure coalesces failures into one bounded warning and reports
// whether the failure state transitioned. The caller MUST hold remote.mu; only
// the existing metric worker sends report RPCs.
func (remote *remoteRIB) noteMetricFailure(failed bool) bool {
	if remote.metricFailed == failed {
		return false
	}
	remote.metricFailed = failed
	remote.metricIssueRevision++
	return true
}

// metricFailureActive reports whether the most recent remote route-metrics
// lookup failed and has not yet recovered. Safe for concurrent use; reads
// remote.metricFailed under remote.mu without calling the engine.
func (remote *remoteRIB) metricFailureActive() bool {
	if remote == nil {
		return false
	}
	remote.mu.Lock()
	active := remote.metricFailed
	remote.mu.Unlock()
	return active
}

// reportRemoteMetricIssue sends a snapshot outside peerMu and remote.mu. A
// concurrent transition remains pending for the worker's next tick.
func (r *RIBManager) reportRemoteMetricIssue(ctx context.Context) {
	remote := r.forkRIB
	remote.mu.Lock()
	revision := remote.metricIssueRevision
	failed := remote.metricFailed
	pending := revision != remote.metricIssueSent
	remote.mu.Unlock()
	if !pending {
		return
	}
	reportCtx, cancel := context.WithTimeout(ctx, nextHopMetricTimeout)
	defer cancel()
	var err error
	if failed {
		err = r.plugin.RaiseIssue(reportCtx, sdk.Issue{NetworkInstance: r.networkInstance, Severity: rpc.ReportWarning,
			Code: codeRemoteMetricFailure, Subject: remoteIssueSubject, Message: remoteMetricProblem, Fix: remoteMetricFix})
	} else {
		err = r.plugin.ClearIssueInInstance(reportCtx, r.networkInstance, codeRemoteMetricFailure, remoteIssueSubject)
	}
	if err != nil {
		logger().Error("The BGP RIB could not report its next-hop lookup problem; inspect the plugin connection with ze show doctor.",
			"code", codeRemoteMetricFailure, "error", err)
		return
	}
	remote.mu.Lock()
	remote.metricIssueSent = revision
	remote.mu.Unlock()
}

func (r *RIBManager) reportRemoteMetricFailure(ctx context.Context) {
	reportCtx, cancel := context.WithTimeout(ctx, nextHopMetricTimeout)
	defer cancel()
	if err := r.plugin.RaiseIssue(reportCtx, sdk.Issue{NetworkInstance: r.networkInstance, Severity: rpc.ReportError,
		Code: codeRemoteMetricFailure, Subject: remoteIssueSubject, Message: remoteMetricProblem, Fix: remoteMetricFix}); err != nil {
		logger().Error("The BGP RIB could not report its failed metric feed; inspect the plugin connection with ze show doctor.",
			"code", codeRemoteMetricFailure, "error", err)
	}
}

// bgpLocRIBInstanceLabeled is the Loc-RIB Instance BGP labeled-unicast
// (SAFI 4, RFC 8277) best paths are mirrored under in the matching unicast
// family (SAFI 1), so BGP-LU arbitrates against OSPF, IS-IS, static, connected
// and BGP unicast in one PathGroup without overwriting BGP unicast
// (bgpLocRIBInstance) or aggregates (bgpLocRIBInstance + 1).
const bgpLocRIBInstanceLabeled = ribevents.LocRIBInstanceLabeled

// bgpLocRIBTarget returns the Loc-RIB family and instance a BGP family mirrors
// into. Labeled unicast (SAFI 4) shares the forwarding table with SAFI 1
// unicast routes under bgpLocRIBInstanceLabeled so cross-protocol distance
// arbitration and prospective next-hop checks see one table; every other
// mirrored family keeps its own family and bgpLocRIBInstance.
func bgpLocRIBTarget(fam family.Family) (family.Family, uint32) {
	return ribevents.LocRIBTarget(fam)
}

func (r *RIBManager) removeLocRIB(fam family.Family, prefix netip.Prefix) {
	locFam, locInst := bgpLocRIBTarget(fam)
	r.removeLocRIBInstance(locFam, prefix, locInst)
}

// removeLocRIBInstance removes one BGP path from the Loc-RIB, the one in this
// process or the engine's when bgp-rib is forked. fam is the Loc-RIB family.
// A forked removal inside a batch leaves with it (forkedBatches).
func (r *RIBManager) removeLocRIBInstance(fam family.Family, prefix netip.Prefix, instance uint32) {
	if loc := r.locRIB.Load(); loc != nil {
		loc.Remove(fam, prefix, bgpProtocolID, instance)
	} else if remote := r.forkRIB; remote != nil {
		remote.mu.Lock()
		delete(remote.installed, remoteRoute{fam: fam, prefix: prefix, instance: instance})
		remote.sink.Remove(fam, prefix, bgpProtocolID, instance)
		remote.noteUnsentLocked(prefix)
		remote.mu.Unlock()
		r.holdForkedRoute()
	}
}

func (r *RIBManager) insertLocRIB(fam family.Family, prefix netip.Prefix, path locrib.Path, forward locrib.ForwardHandle) {
	locFam, locInst := bgpLocRIBTarget(fam)
	path.Instance = locInst
	r.insertLocRIBInstance(locFam, prefix, path, forward)
}

// insertLocRIBInstance installs path under the instance it names, in the
// Loc-RIB of this process or, when bgp-rib is forked, in the engine's. Every
// BGP route enters the Loc-RIB here. fam is the Loc-RIB family. A forked install
// inside a batch leaves with it (forkedBatches).
func (r *RIBManager) insertLocRIBInstance(fam family.Family, prefix netip.Prefix, path locrib.Path, forward locrib.ForwardHandle) {
	if loc := r.locRIB.Load(); loc != nil {
		loc.InsertForward(fam, prefix, path, forward)
	} else if remote := r.forkRIB; remote != nil {
		remote.mu.Lock()
		key := remoteRoute{fam: fam, prefix: prefix, instance: path.Instance}
		if sent, ok := remote.installed[key]; ok && remoteUnchanged(&sent, &path) {
			remote.mu.Unlock()
			return
		}
		// A failed flush closes the client and the engine withdraws every
		// route this plugin owns, so recording before the flush cannot leave a
		// route the engine lacks marked as sent. That also holds for a flush
		// that fails after some of its requests.
		remote.installed[key] = path
		remote.sink.InsertForward(fam, prefix, path)
		remote.noteUnsentLocked(prefix)
		remote.mu.Unlock()
		r.holdForkedRoute()
	}
}
