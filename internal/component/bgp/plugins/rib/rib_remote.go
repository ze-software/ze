// Design: docs/architecture/route-selection.md -- forked RIB metric selection
package rib

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/gaissmai/bart"

	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/internal/core/textbuf"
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
	retryOwed           bool // A next-hop lookup failed, or an address of this router changed, since the last answered poll. A later lookup does not clear it.
	metricIssueRevision uint64
	metricIssueSent     uint64
	metricIssueLogged   uint64 // The last revision whose report failed and was logged.
	metricIssueRaised   bool   // A warning was sent, answered or not, and no clear was answered since.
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
		remote.retryOwed = true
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
		ctx:    ctx,
		client: r.plugin,
		sink: routeinstall.NewForTable(ctx, &routeClient{
			ctx: ctx, plugin: r.plugin, networkInstance: r.networkInstance, table: tableID, failure: r.feedFailure,
		}, tableID),
		networkInstance: r.networkInstance,
		tableID:         tableID,
		costs:           make(map[netip.Addr]igpcost.Distance),
		installed:       make(map[remoteRoute]locrib.Path),
	}
}

// runRemoteMetrics polls the routing revision of the engine once per second until ctx
// ends. A late answer, and a poll that was never sent because other messages held the
// connection, are an outage that the next answered poll ends. A refusal, a poll whose
// write failed, a closed connection and an engine that answers no poll in time for
// metricSilenceMax end the feed, and with it the plugin: the engine withdraws its routes
// at the disconnect. During an outage one round sends at most one report and one poll.
// Each has nextHopMetricTimeout, and learns that it is over only once it gets the
// connection.
func (r *RIBManager) runRemoteMetrics(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	// The start, then the end of the last round whose poll was answered. A long
	// selection in that round is not a silence of the engine.
	heard := time.Now()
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
				if metricAnswerLate(err) || requestNotSent(err) {
					silence := time.Since(heard)
					if silence < metricSilenceMax {
						// The engine or the connection is busy, and the connection
						// still works. The cached distances stay in use until a poll
						// answers.
						r.forkRIB.mu.Lock()
						began := r.forkRIB.noteMetricFailure(true)
						r.forkRIB.mu.Unlock()
						if began {
							logger().Error(remoteMetricProblem, "code", codeRemoteMetricFailure, "error", err)
						}
						continue
					}
					err = fmt.Errorf("the engine answered no poll in time for %s: %w", silence.Round(time.Second), err)
				}
				if metricConnectionClosed(err) {
					// A daemon stop closes the connection with no other sign, so this
					// is no fault and asks for no restart.
					logger().Info(metricFeedClosed, "network-instance", r.metricInstance(), "error", err)
				} else {
					logger().Error(endedMessage(metricFeedProblem, r.plugin), "code", codeRemoteMetricFailure, "error", err)
					// A refused, broken or silent feed is fatal. Keep the cause for the
					// exit status, and an error event, before Close removes this
					// process's active warnings.
					r.failMetricFeed(err)
					r.reportRemoteMetricFailure(ctx)
				}
				_ = r.plugin.Close()
				return
			}
			r.forkRIB.mu.Lock()
			// A failed admission was deliberately not cached, and a changed address
			// of this router judges a path again. Retry retained paths
			// even when the routing table itself has not changed. The answers in the
			// cache are then still good: asking a loaded engine for them again could
			// withdraw a route that still forwards.
			reselect := r.forkRIB.retryOwed
			r.forkRIB.retryOwed = false
			r.forkRIB.noteMetricFailure(false)
			if out.Revision != r.forkRIB.revision {
				reselect = true
				r.forkRIB.revision = out.Revision
				r.forkRIB.clearCostsLocked()
				clear(r.forkRIB.prospective)
			}
			r.forkRIB.mu.Unlock()
			if reselect {
				r.reselectAIGPRoutes()
			}
			heard = time.Now()
			r.reportRemoteMetricIssue(ctx)
		}
	}
}

// metricSilenceMax is how long the engine may answer no poll of one instance in time
// before the metric feed fails. It also bounds one route request (routeClient).
const metricSilenceMax = 60 * time.Second

// failMetricFeed keeps why the metric feed ended, for the exit status of
// runRIBPlugin. The feeds of all network instances share it, and the first cause
// stands. A connection that the engine closed is no failure of the feed: a daemon
// stop closes it with no other sign (sdk.Plugin.Run). Safe for concurrent use.
func (r *RIBManager) failMetricFeed(err error) {
	if metricConnectionClosed(err) {
		return
	}
	cause := fmt.Errorf("next-hop metric feed of network instance %s: %w", r.metricInstance(), err)
	r.feedFailure.CompareAndSwap(nil, &cause)
}

// metricConnectionClosed reports whether an engine call failed because the
// connection ended. A refusal by a live engine is an rpc.RPCCallError, which wraps
// none of these.
func metricConnectionClosed(err error) bool {
	if errors.Is(err, io.EOF) {
		return true
	}
	if errors.Is(err, io.ErrClosedPipe) {
		return true
	}
	if errors.Is(err, net.ErrClosed) {
		return true
	}
	// The kernel gives these when the engine closed with a request unread.
	if errors.Is(err, syscall.ECONNRESET) {
		return true
	}
	if errors.Is(err, syscall.EPIPE) {
		return true
	}
	return errors.Is(err, rpc.ErrMuxConnClosed)
}

const codeRemoteMetricFailure = "doctor-bgp-next-hop-metrics"

const remoteMetricProblem = "The BGP RIB could not read next-hop reachability from the engine; affected paths cannot be selected. Inspect the plugin connection with ze show doctor."

const remoteMetricFix = "ze show doctor"

// metricFeedProblem is for a failed feed, which ends the plugin. endedMessage adds the
// command that starts it again. remoteMetricProblem is for a plugin that goes on.
const metricFeedProblem = "The BGP RIB got no usable answer from the engine about routing changes, so it stops and the engine withdraws its routes."

const metricFeedClosed = "The connection to the engine ended, so the BGP RIB stops reading routing changes."

// restartCommand is the command that starts plugin again. It names the plugin as the
// operator configured it. A plugin that the engine gave no name has the registered one.
func restartCommand(plugin *sdk.Plugin) string {
	if name := plugin.InstanceName(); name != "" {
		return process.RestartCommand(name)
	}
	return process.RestartCommand(pluginName)
}

// endedMessage is problem, which ends plugin, with the command that starts it again.
func endedMessage(problem string, plugin *sdk.Plugin) string {
	var message textbuf.Buffer
	return message.Str(problem).Str(" Start it again with ").Str(restartCommand(plugin)).Byte('.').String()
}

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
	if !pending {
		remote.mu.Unlock()
		return
	}
	if failed {
		remote.metricIssueRaised = true
	}
	remote.mu.Unlock()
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
		if ctx.Err() != nil {
			// The plugin stops, and its warnings end with it. Or its instance is
			// removed (clearRemovedMetricWarning).
			return
		}
		// An engine that answers no poll can answer no report either. The next
		// tick sends it again, and the log names it once.
		remote.mu.Lock()
		logged := remote.metricIssueLogged == revision
		remote.metricIssueLogged = revision
		remote.mu.Unlock()
		if !logged {
			logger().Error("The BGP RIB could not report its next-hop lookup problem; inspect the plugin connection with ze show doctor.",
				"code", codeRemoteMetricFailure, "error", err)
		}
		return
	}
	remote.mu.Lock()
	remote.metricIssueSent = revision
	if !failed {
		remote.metricIssueRaised = false
	}
	remote.mu.Unlock()
}

// clearRemovedMetricWarning clears the lookup warning of an instance that the running
// plugin removes. The next RIB of the instance does not know of it. One bounded request
// is sent, under the run context of the plugin, because the context of the metric worker
// has ended. Caller MUST have joined that worker.
func (r *RIBManager) clearRemovedMetricWarning() {
	remote := r.forkRIB
	if remote == nil {
		return
	}
	remote.mu.Lock()
	raised := remote.metricIssueRaised
	remote.mu.Unlock()
	if !raised {
		return
	}
	ctx, cancel := context.WithTimeout(remote.ctx, nextHopMetricTimeout)
	defer cancel()
	err := r.plugin.ClearIssueInInstance(ctx, r.networkInstance, codeRemoteMetricFailure, remoteIssueSubject)
	if err == nil {
		return
	}
	// The warnings of a plugin that stops end with it.
	if remote.ctx.Err() != nil {
		return
	}
	if metricConnectionClosed(err) {
		return
	}
	logger().Error("The BGP RIB could not clear the next-hop lookup warning of a removed network instance, so the warning stays until the plugin stops. It is out of date and needs no action.",
		"code", codeRemoteMetricFailure, "network-instance", r.metricInstance(), "error", err)
}

func (r *RIBManager) reportRemoteMetricFailure(ctx context.Context) {
	raiseEngineFailure(ctx, r.plugin, r.networkInstance, metricFeedProblem)
}

// raiseEngineFailure sends the error report of problem, which ends the plugin. The
// caller MUST close the connection after it, not before.
func raiseEngineFailure(ctx context.Context, plugin *sdk.Plugin, networkInstance, problem string) {
	reportCtx, cancel := context.WithTimeout(ctx, nextHopMetricTimeout)
	defer cancel()
	message := endedMessage(problem, plugin)
	if err := plugin.RaiseIssue(reportCtx, sdk.Issue{NetworkInstance: networkInstance, Severity: rpc.ReportError,
		Code: codeRemoteMetricFailure, Subject: remoteIssueSubject, Message: message, Fix: restartCommand(plugin)}); err != nil {
		logger().Error("The BGP RIB could not report the failure that stops it; inspect the plugin connection with ze show doctor.",
			"code", codeRemoteMetricFailure, "error", err)
	}
}

// metricAnswerLate reports whether the request that returned err was sent whole and
// only its answer did not come in time. The connection is then good for the next
// request. MuxConn.CallRPC returns that deadline bare. It wraps the one that ends the
// write ("send request: "), which closes the connection, and the one of a request that
// was never sent (requestNotSent).
func metricAnswerLate(err error) bool {
	return err == context.DeadlineExceeded //nolint:errorlint // identity: a wrapped deadline is not one of the answer
}

// requestNotSent reports whether the request that returned err was never written,
// because its time ran out while other messages held the connection. The engine knows
// nothing of it, so it can be sent again, and the connection is good for that.
func requestNotSent(err error) bool {
	_, unsent := errors.AsType[*rpc.NotSentError](err)
	return unsent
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
