// Design: docs/architecture/ospf/ospf-4-component-config.md -- OSPF stop drain and Q-8 injected-prefix steering.
// Design: docs/architecture/ospf/ospf-ext-9-graceful-restart.md -- restart-kind planned GR and Grace-LSA acknowledgement wait.
// Related: register.go -- OnDrain callback registration and DrainBudget declaration.
// Related: gr_restarter.go -- prepareRestart and graceOriginationResult.
// RFC: standards/rfc/short/rfc6987.md -- Section 2 MaxLinkMetric Router-LSA.
// RFC: standards/rfc/short/rfc2328.md -- Section 16.4 step (1) and Appendix B LSInfinity.
// RFC: standards/rfc/short/rfc3623.md -- Section 2.1 reliable flooding, Section 3.1 policy (c), Appendix A reasons.
package ospf

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ospfDrainBudgetSeconds is the Stage 1 DrainBudget OSPF declares and the commit-verify
// upper bound for `ospf drain-on-shutdown`. Derived from rpc.DrainCeilingSeconds so the
// ceiling is declared once.
const ospfDrainBudgetSeconds = rpc.DrainCeilingSeconds

const (
	// ospfDrainExternalMetricType2 is LSInfinity minus one (0xfffffe): the highest
	// routable 24-bit AS-external metric. Type 2 cost excludes internal distance, so
	// 0xfffffe stays below LSInfinity at every receiver while losing to any realistic
	// alternate (owner decision Q-8).
	ospfDrainExternalMetricType2 uint32 = 0xfffffe
	// ospfDrainExternalMetricType1 is half of LSInfinity (0x7fffff): type 1 cost adds
	// the internal distance to the ASBR and caps at LSInfinity, so halving leaves room
	// for up to 128 links at 0xffff without withdrawing the route while still losing to
	// any realistic type 1 alternate (owner decision Q-8).
	ospfDrainExternalMetricType1 uint32 = 0x7fffff

	graceWaitPollInterval = 10 * time.Millisecond

	// codeOSPFDrainGraceIncomplete is the event code raised when a planned
	// graceful restart drain cannot prepare, queue, or observe acknowledgement of
	// a Grace-LSA before stopping. Registered in registerOSPFDiagnosticCodes.
	codeOSPFDrainGraceIncomplete = "doctor-ospf-drain-grace-incomplete"
	drainGraceShowFix            = "ze show ospf graceful-restart"

	//nolint:misspell // spec-daemon-drain-before-stop AC-25/Data Flow verbatim log text
	logOSPFGraceNotQueued = "ospf drain: Grace-LSA not queued for neighbour"
	logOSPFGraceAdjLost   = "ospf drain: adjacency lost before Grace-LSA acknowledgement"
	logOSPFGraceUnacked   = "ospf drain: Grace-LSA unacknowledged at deadline"
)

// drainExternalMetric returns the AS-external or NSSA metric an injected external carries.
// When not draining it returns configured unchanged. While draining (owner decision Q-8),
// it raises the metric to steer traffic away without withdrawing the prefix: 0xfffffe for
// type 2 (internal distance is not added) and 0x7fffff for type 1 (leaves room for internal
// distance so receivers capping at LSInfinity keep the route reachable).
//
// RFC 2328 Appendix B: "The metric value indicating that the destination described by an LSA is unreachable. Used in summary-LSAs and AS-external-LSAs as an alternative to premature aging (see Section 14.1). It is defined to be the 24-bit binary value of all ones: 0xffffff."
// RFC 2328 Section 16.4: "If the cost specified by the LSA is LSInfinity, or if the LSA's LS age is equal to MaxAge, then examine the next LSA."
func (e *engine) drainExternalMetric(type2 bool, configured uint32) uint32 {
	if !e.draining.Load() {
		return configured
	}
	if type2 {
		return ospfDrainExternalMetricType2
	}
	return ospfDrainExternalMetricType1
}

// restarterEnabled reports whether this GR manager has the restarter role configured.
// Safe for concurrent use.
func (m *grManager) restarterEnabled() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg.restarterEnabled()
}

// graceReasonForCause maps a protocol-neutral drain restart cause to the RFC 3623 Appendix A
// Grace-LSA restart reason code so a helper enforcing Section 3.1 policy (c) accepts a
// reload/reboot while distinguishing an in-place software restart.
//
// RFC 3623 Appendix A: "Encodes the reason for the router restart as one of the following: 0 (unknown), 1 (software restart), 2 (software reload/upgrade) or 3 (switch to redundant control processor)."
// RFC 3623 Section 3.1: "c) only help on software reloads/upgrades"
func graceReasonForCause(cause rpc.DrainRestartCause) uint8 {
	switch cause {
	case rpc.DrainRestartReboot:
		return grReasonReload
	case rpc.DrainRestartInPlace:
		return grReasonSoftwareRestart
	default:
		// Wire restart-cause set is open; default to software restart when omitted.
		return grReasonSoftwareRestart
	}
}

// graceWaitPair is one (interface, neighbor router ID) pair waiting for acknowledgement of
// the Grace-LSA instance originated on that interface.
type graceWaitPair struct {
	iface    string
	routerID types.RouterID
	key      types.LSAKey
}

type engineGraceWait struct {
	eng   *engine
	pairs []graceWaitPair
}

// activateStopDrain marks the engine draining and immediately re-originates its self-LSAs
// (Router-LSA MaxLinkMetric plus Q-8 stub links / v3 Intra-Area-Prefix metrics) and its
// remembered injected external LSAs (Type 5, Type 7, and defaults).
func (e *engine) activateStopDrain() {
	e.draining.Store(true)
	e.originateSelfLSAs()
	e.reconcileExternalImports()
}

// activeEngines collects every running OSPFv2 instance engine followed by every running
// OSPFv3 address-family engine in deterministic order.
func collectDrainEngines(instances *instanceManager, v6set *v6EngineSet) []*engine {
	var out []*engine
	if instances != nil {
		for _, id := range instances.sortedIDs() {
			if e, ok := instances.engineFor(id); ok {
				out = append(out, e)
			}
		}
	}
	if v6set != nil {
		for _, af := range v6set.runningAFs() {
			if e, ok := v6set.engineFor(af); ok {
				out = append(out, e)
			}
		}
	}
	return out
}

// vrfDrainTarget pairs one network instance's running OSPF engines with that
// instance's configured `drain-on-shutdown` wait duration.
type vrfDrainTarget struct {
	engines []*engine
	waitSec uint32
}

// drainVRFs fans out OSPF stop/restart drain concurrently across every active
// network instance so all VRFs drain in parallel within the single RPC deadline.
func drainVRFs(ctx context.Context, input rpc.DrainInput, targets []vrfDrainTarget) error {
	if len(targets) == 0 {
		return nil
	}
	if len(targets) == 1 {
		return drainOSPF(ctx, input, targets[0].engines, targets[0].waitSec)
	}
	errs := make([]error, len(targets))
	var wg sync.WaitGroup
	for i := range targets {
		target := targets[i]
		wg.Go(func() {
			errs[i] = drainOSPF(ctx, input, target.engines, target.waitSec)
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// drainOSPF executes the OSPF stop or restart drain across engines.
//
// On kind `restart`, each engine with the graceful-restart restarter role enabled prepares
// a planned restart (persisting its restart fact and originating Grace-LSAs with the reason
// derived from input.RestartCause, without MaxLinkMetric) and waits for every queued
// Grace-LSA to be acknowledged or lose its adjacency, bounded by drainCtx. Any engine
// without the restarter role drains as on kind `stop`.
//
// On kind `stop`, when waitSec is 0 OSPF replies immediately without originating anything;
// otherwise it activates stop drain on every active engine and waits min(waitSec, deadline),
// respecting context cancellation.
func drainOSPF(ctx context.Context, input rpc.DrainInput, engines []*engine, waitSec uint32) error {
	drainCtx := ctx
	var cancel context.CancelFunc
	if !input.Deadline.IsZero() {
		drainCtx, cancel = context.WithDeadline(ctx, input.Deadline)
		defer cancel()
	}

	active := make([]*engine, 0, len(engines))
	for _, e := range engines {
		if e == nil {
			continue
		}
		if e.lsdb == nil {
			continue
		}
		if e.currentRouterID() == (types.RouterID{}) {
			continue
		}
		active = append(active, e)
	}
	if len(active) == 0 {
		return nil
	}

	if input.Kind == rpc.DrainKindRestart {
		return drainOSPFRestart(drainCtx, input.RestartCause, active, waitSec)
	}
	return drainOSPFStop(drainCtx, active, waitSec)
}

func drainOSPFStop(ctx context.Context, active []*engine, waitSec uint32) error {
	if waitSec == 0 {
		return nil
	}
	for _, e := range active {
		e.activateStopDrain()
	}
	wait := time.Duration(waitSec) * time.Second
	waitForDrainDuration(ctx, wait)
	logger().Info("ospf drain: stop drain finished", "wait-seconds", waitSec)
	return nil
}

func drainOSPFRestart(ctx context.Context, cause rpc.DrainRestartCause, active []*engine, waitSec uint32) error {
	reason := graceReasonForCause(cause)
	var (
		graceWaits  []engineGraceWait
		stopEngines []*engine
		firstErr    error
	)
	for _, e := range active {
		if !e.gr.restarterEnabled() {
			stopEngines = append(stopEngines, e)
			continue
		}
		results, err := e.gr.prepareRestart(reason)
		if err != nil {
			family := e.grFamilyLabel()
			e.log.Warn("ospf drain: planned graceful restart prepare failed",
				"code", codeOSPFDrainGraceIncomplete,
				"family", family, "reason", reason, "error", err)
			raiseDrainGraceIncomplete(e.log, family, "ospf drain: planned graceful restart prepare failed: "+err.Error())
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		pairs := buildGraceWaitSet(e, results)
		graceWaits = append(graceWaits, engineGraceWait{eng: e, pairs: pairs})
	}

	var stopStart time.Time
	if len(stopEngines) > 0 && waitSec > 0 {
		stopStart = time.Now()
		for _, e := range stopEngines {
			e.activateStopDrain()
		}
	}

	if len(graceWaits) > 0 {
		acked, lost, timedOut := waitGraceAcks(ctx, graceWaits)
		logger().Info("ospf drain: graceful restart Grace-LSA wait finished",
			"reason", reason, "acked", acked, "lost", lost, "unacked", timedOut)
	}

	if !stopStart.IsZero() {
		remaining := time.Duration(waitSec)*time.Second - time.Since(stopStart)
		if remaining > 0 {
			waitForDrainDuration(ctx, remaining)
		}
	}
	return firstErr
}

// raiseDrainGraceIncomplete queues an error event on the daemon's report bus when
// OSPF's issue queue is started. In unit tests that drive an engine without
// runOSPFEngine, issueQueue holds nil and this returns without logging an extra warning.
func raiseDrainGraceIncomplete(log *slog.Logger, subject, message string) {
	q := issueQueue.Load()
	if q == nil {
		return
	}
	if err := q.RaiseError(codeOSPFDrainGraceIncomplete, subject, message, drainGraceShowFix,
		drainGraceIncompleteRaiseFailed(log, subject, drainGraceShowFix)); err != nil {
		log.Warn("ospf drain: could not queue graceful restart drain issue on report bus",
			"code", codeOSPFDrainGraceIncomplete, "subject", subject, "error", err)
	}
}

func warnOSPFGraceNotQueued(e *engine, iface string, rid types.RouterID) {
	ridText := rid.String()
	e.log.Warn(logOSPFGraceNotQueued,
		"code", codeOSPFDrainGraceIncomplete,
		"interface", iface, "router-id", ridText)
	raiseDrainGraceIncomplete(e.log, iface+" "+ridText, logOSPFGraceNotQueued)
}

// buildGraceWaitSet builds the per-engine set of (interface, neighbor router ID) pairs
// that joined the Grace-LSA acknowledgement wait for one prepareRestart pass. A Full pair
// joins only when its interface has a Grace-LSA of the preparation in force, a new instance or
// the one an earlier preparation sent (graceOriginationResult.inForce), AND LSDB.GraceQueued
// holds that exact instance for the pair (SameInstance). Every other Full pair on a walked
// interface is logged under logOSPFGraceNotQueued and never counted acknowledged.
func buildGraceWaitSet(e *engine, results []graceOriginationResult) []graceWaitPair {
	var pairs []graceWaitPair
	for i := range results {
		res := &results[i]
		fullNeighbors := collectInterfaceFullNeighbors(e, res)
		for _, rid := range fullNeighbors {
			if !res.inForce() {
				warnOSPFGraceNotQueued(e, res.Interface, rid)
				continue
			}
			key := res.Header.Key()
			queuedHdr, ok := e.lsdb.GraceQueued(ospflsdb.NeighborKey{Interface: res.Interface, RouterID: rid}, key)
			if !ok {
				warnOSPFGraceNotQueued(e, res.Interface, rid)
				continue
			}
			if !ospflsdb.SameInstance(queuedHdr, res.Header) {
				warnOSPFGraceNotQueued(e, res.Interface, rid)
				continue
			}
			pairs = append(pairs, graceWaitPair{iface: res.Interface, routerID: rid, key: key})
		}
	}
	return pairs
}

// collectInterfaceFullNeighbors unions the neighbors Full on res.Interface at origination
// time (res.FullNeighbors, preserving a pair whose interface tore down before the wait set
// was built) with neighbors currently Full in e.neighbors (catching a neighbor that reached
// Full immediately after the flood).
func collectInterfaceFullNeighbors(e *engine, res *graceOriginationResult) []types.RouterID {
	seen := make(map[types.RouterID]struct{}, len(res.FullNeighbors))
	out := make([]types.RouterID, 0, len(res.FullNeighbors))
	for _, rid := range res.FullNeighbors {
		if _, dup := seen[rid]; dup {
			continue
		}
		seen[rid] = struct{}{}
		out = append(out, rid)
	}
	if e.neighbors != nil {
		for _, n := range e.neighbors.FloodNeighbors(res.Interface) {
			if n.State != ospflsdb.NeighborStateFull {
				continue
			}
			if _, dup := seen[n.RouterID]; dup {
				continue
			}
			seen[n.RouterID] = struct{}{}
			out = append(out, n.RouterID)
		}
	}
	slices.SortFunc(out, func(a, b types.RouterID) int {
		for idx := range a {
			if a[idx] < b[idx] {
				return -1
			}
			if a[idx] > b[idx] {
				return 1
			}
		}
		return 0
	})
	return out
}

// waitGraceAcks waits until every queued Grace-LSA pair across all engines is acknowledged
// (no longer on the neighbor's retransmission list while the neighbor is still Full) or
// loses its Full adjacency (logged as adjacency lost, never counted acknowledged), or ctx
// ends (logging each unacknowledged pair by interface and router ID).
//
// RFC 3623 Section 2.1: "If Router X wants to ensure that its neighbors receive the grace-LSAs, it should retransmit the grace-LSAs until they are acknowledged (i.e., perform standard OSPF reliable flooding of the grace-LSAs). If one or more fully adjacent neighbors do not receive grace-LSAs, they will more than likely cause premature termination of the graceful restart procedure (see Section 4)."
func waitGraceAcks(ctx context.Context, waits []engineGraceWait) (acked, lost, timedOut int) {
	type pendingPair struct {
		eng  *engine
		pair graceWaitPair
	}
	var pending []pendingPair
	for i := range waits {
		for _, pair := range waits[i].pairs {
			pending = append(pending, pendingPair{eng: waits[i].eng, pair: pair})
		}
	}
	poll := func() {
		kept := pending[:0]
		for _, item := range pending {
			if !item.eng.hasFullNeighbor(item.pair.iface, item.pair.routerID) {
				ridText := item.pair.routerID.String()
				item.eng.log.Warn(logOSPFGraceAdjLost,
					"code", codeOSPFDrainGraceIncomplete,
					"interface", item.pair.iface,
					"router-id", ridText)
				raiseDrainGraceIncomplete(item.eng.log, item.pair.iface+" "+ridText, logOSPFGraceAdjLost)
				lost++
				continue
			}
			nbr := ospflsdb.NeighborKey{Interface: item.pair.iface, RouterID: item.pair.routerID}
			if !item.eng.lsdb.RetransmitPending(nbr, item.pair.key) {
				acked++
				continue
			}
			kept = append(kept, item)
		}
		pending = kept
	}

	poll()
	if len(pending) == 0 {
		return acked, lost, 0
	}

	ticker := time.NewTicker(graceWaitPollInterval)
	defer ticker.Stop()
	for len(pending) > 0 {
		select {
		case <-ctx.Done():
			for _, item := range pending {
				ridText := item.pair.routerID.String()
				item.eng.log.Warn(logOSPFGraceUnacked,
					"code", codeOSPFDrainGraceIncomplete,
					"interface", item.pair.iface,
					"router-id", ridText)
				raiseDrainGraceIncomplete(item.eng.log, item.pair.iface+" "+ridText, logOSPFGraceUnacked)
				timedOut++
			}
			return acked, lost, timedOut
		case <-ticker.C:
			poll()
		}
	}
	return acked, lost, 0
}

func waitForDrainDuration(ctx context.Context, wait time.Duration) {
	if wait <= 0 {
		return
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
