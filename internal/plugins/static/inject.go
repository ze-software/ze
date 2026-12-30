// Design: docs/architecture/static-routes.md -- BFD integration and active NH tracking
// Related: instance.go -- the Loc-RIB of each network instance
// Related: doctor.go -- checkRouteSkipped reads routeManager.skipped + activeRouteManager
// Related: restored.go -- the named-table routes after a VPP restart
// Related: unanswered.go -- what a VPP that does not answer leaves open

package static

import (
	"cmp"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/textbuf"
	staticevents "github.com/ze-software/ze/internal/plugins/static/events"
)

// nhState is one next-hop's membership of its route's ECMP group. active is
// what programRouteLocked reads (activeNextHops); it is derived from the
// inputs below by refresh, and never written from one input alone.
type nhState struct {
	nh     nextHop
	active bool
	// bfdUp is BFD's verdict: true while the session is up, and while the
	// next-hop is not BFD-tracked at all.
	bfdUp bool
	// waiting is device presence: true for a next-hop the candidate declared
	// dynamic (nextHop.Dynamic) while its device is not known to be up. The
	// route manager's link watch of that name sets it (link.go): LinkUp clears
	// it, LinkDown (down or deleted) sets it. A waiting next-hop is never
	// resolved and never skipped, and stays out of the group.
	waiting        bool
	handle         bfdapi.SessionHandle
	unsub          func()
	bfdWarnSubject string
}

// newNHState builds the membership a next-hop starts with: untracked by BFD
// (setupBFDLocked may track it next), and waiting when it names a declared
// dynamic interface whose device is not up (deviceUp, the link watch's state;
// ignored for any other next-hop).
func newNHState(nh nextHop, deviceUp bool) nhState {
	s := nhState{nh: nh, bfdUp: true, waiting: nh.Dynamic && !deviceUp}
	s.refresh()
	return s
}

// refresh derives active from the inputs and reports whether it changed, so
// the caller reprograms the route only on a change. A next-hop is active only
// while BFD allows it AND it is not waiting for its device.
func (s *nhState) refresh() bool {
	want := s.bfdUp && !s.waiting
	if want == s.active {
		return false
	}
	s.active = want
	return true
}

type routeState struct {
	route    staticRoute
	nhStates []nhState
	done     chan struct{}
	emitted  bool
	// programmed is the route exactly as it was last handed to
	// applyProgrammed, with its next-hops narrowed to the active members, or
	// nil while nothing of this route is installed. A withdrawal hands back
	// this value, never route: route can name a waiting member that was never
	// installed and whose device cannot be resolved to build the removal.
	programmed *staticRoute
}

type routeKey struct {
	table  uint32
	prefix netip.Prefix
}

// skippedRoute records a route the backend could not program, together with the
// reason. Per-route isolation (spec-fixit-static-per-route-isolation) keeps a
// failing route out of the FIB and the diff baseline while surfacing it here so
// `show rib static` and the doctor check can report it. A skipped route is
// re-attempted on the next apply, and after a VPP reconnect when its table is a
// named one. It clears once it programs.
//
// A route static held before VPP stopped answering is here and in rm.routes
// (reprogramLocked): its state there keeps its BFD sessions and link watches.
type skippedRoute struct {
	route  staticRoute
	reason string
}

type routeManager struct {
	mu           sync.Mutex
	backend      routeBackend
	dataPlane    string
	backendPlane string
	openBackend  func(dataPlane string) (routeBackend, error)
	issues       *issuequeue.Queue
	routes       map[routeKey]*routeState
	skipped      map[routeKey]skippedRoute
	unanswered   unansweredRoutes
	bfd          bfdapi.Service

	// loc and remote are where a MAIN-table route is installed: the shared
	// Loc-RIB in-process, or the engine over RPC when static runs forked. The
	// backend above now serves NAMED tables only. See locrib.go.
	loc    *locrib.RIB
	remote routeSink

	// instances opens the store of a network instance, and opened keeps each one
	// by its table (instance.go).
	instances instanceStores
	opened    map[uint32]routeStore

	// links tells the manager whether the device of a declared on-demand
	// interface is up, and watches holds one subscription per such name that
	// a route in routes uses (link.go). linkWG counts the watchers, which
	// shutdown waits for once it has released mu.
	links   linkSource
	watches map[string]*linkWatch
	linkWG  sync.WaitGroup

	retiredMu   sync.Mutex
	retiredTxID string
	retired     []staticRoute
}

func newRouteManager(backend routeBackend) *routeManager {
	return &routeManager{
		backend: backend,
		routes:  make(map[routeKey]*routeState),
		skipped: make(map[routeKey]skippedRoute),
		opened:  make(map[uint32]routeStore),
		links:   ifaceLinks{},
		watches: make(map[string]*linkWatch),
		unanswered: unansweredRoutes{
			routes: make(map[routeKey]staticRoute),
		},
	}
}

// setBackendOpener configures the factory that opens named-table route
// backends for the configured data plane. MUST be called before routes are
// applied.
func (rm *routeManager) setBackendOpener(open func(dataPlane string) (routeBackend, error)) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.openBackend = open
}

// setIssueQueue configures the SDK report queue used to raise VPP channel
// errors on the daemon's report bus. MUST be called before routes are applied.
func (rm *routeManager) setIssueQueue(q *issuequeue.Queue) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.issues = q
}

// closeBackend closes the currently open named-table route backend, if any.
// MUST be called after shutdown.
func (rm *routeManager) closeBackend() error {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	if rm.backend == nil {
		return nil
	}
	err := rm.backend.close()
	rm.backend = nil
	rm.backendPlane = ""
	return err
}

// activeRouteManager points at the running static plugin's route manager, set in
// runStaticPlugin. The doctor check reads it to report routes the backend
// skipped at runtime. It is nil in the offline `ze doctor config <file>` path (no
// daemon), where there is no runtime skip state to report, and when static runs
// as an external forked plugin (the daemon process holds no route manager) --
// in those cases `show rib static` and the WARN logs remain the always-on skip
// surfaces. Set once per process; static runs at most one route manager.
var activeRouteManager atomic.Pointer[routeManager]

func (rm *routeManager) setBFD(svc bfdapi.Service) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.bfd = svc

	for _, rs := range rm.routes {
		if rs.route.Action == actionForward {
			rm.setupBFDLocked(rs)
		}
	}
}

func (rm *routeManager) applyRoutes(routes []staticRoute) error {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.beginPassLocked()
	defer rm.endPassLocked()
	return rm.applyRoutesLocked(routes)
}

// applyRoutesForDataPlane switches the named-table route backend to dataPlane
// when it changed, then applies routes. Routes of the main table and of a network
// instance go through a Loc-RIB on every data plane and stay unaffected by backend
// selection.
func (rm *routeManager) applyRoutesForDataPlane(routes []staticRoute, dataPlane string) error {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.beginPassLocked()
	defer rm.endPassLocked()
	rm.switchDataPlaneLocked(dataPlane)
	return rm.applyRoutesLocked(routes)
}

// switchDataPlaneLocked updates the configured data plane for named-table
// routes. When the plane changes after routes were already applied, named-table
// routes programmed on the previous plane are withdrawn, the old backend is
// closed, and named-table routes are cleared from the diff baseline so they
// reprogram on the new plane. The other routes remain in their Loc-RIB.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) switchDataPlaneLocked(newPlane string) {
	if rm.openBackend == nil {
		return
	}
	if newPlane == "" {
		return
	}
	if rm.dataPlane == newPlane {
		return
	}
	if rm.dataPlane != "" {
		for key, rs := range rm.routes {
			if rs.route.throughLocRIB() {
				continue
			}
			if err := rm.removeRouteLocked(rs); err != nil {
				logger().Warn("static: route withdrawal failed during data-plane switch",
					"code", doctorCodeRouteSkipped, "prefix", rs.route.Prefix, "table", rs.route.Table, "error", err)
			}
			delete(rm.routes, key)
		}
		maps.DeleteFunc(rm.skipped, func(_ routeKey, sk skippedRoute) bool {
			return !sk.route.throughLocRIB()
		})
		rm.withdrawUnansweredLocked()
		rm.abandonUnansweredLocked()
		if rm.backend != nil {
			_ = rm.backend.close() //nolint:errcheck // best-effort cleanup when switching data planes
			rm.backend = nil
			rm.backendPlane = ""
		}
	}
	rm.dataPlane = newPlane
}

// ensureBackendLocked returns the routeBackend for named-table routes, opening
// one for rm.dataPlane via rm.openBackend on demand. When a test injects a
// fixed backend (rm.openBackend == nil), that backend is returned directly.
// Under "vpp", a channel open failure logs and reports doctorCodeVPPChannel
// and returns the error without falling back to the kernel backend.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) ensureBackendLocked() (routeBackend, error) {
	if rm.openBackend == nil {
		if rm.backend == nil {
			return nil, opererr.New(
				"static named-table route has no route backend",
				"no route backend or backend opener is available for named-table routes",
				staticVPPChannelFix,
			)
		}
		return rm.backend, nil
	}
	if rm.backend != nil && rm.backendPlane == rm.dataPlane {
		return rm.backend, nil
	}
	be, err := rm.openBackend(rm.dataPlane)
	if err != nil {
		if opErr, ok := errors.AsType[*opererr.Error](err); ok && rm.dataPlane == dataPlaneVPP {
			rm.reportVPPChannelFailure(opErr)
		}
		return nil, err
	}
	rm.backend = be
	rm.backendPlane = rm.dataPlane
	return be, nil
}

// reportVPPChannelFailure logs and raises doctorCodeVPPChannel on the daemon
// report bus when a named-table route under VPP cannot open a GoVPP channel.
func (rm *routeManager) reportVPPChannelFailure(opErr *opererr.Error) {
	msg := report.FitMessage(opErr.Problem() + ": " + opErr.Why())
	failed := func(err error) {
		logger().Warn("static: daemon did not accept VPP channel failure report",
			"code", doctorCodeVPPChannel, "error", err, "fix", opErr.Fix())
	}
	queueErr := rm.issues.RaiseError(doctorCodeVPPChannel, "vpp-channel", msg, opErr.Fix(), failed)
	logger().Error(opErr.Problem(),
		"code", doctorCodeVPPChannel,
		"why", opErr.Why(),
		"fix", opErr.Fix(),
		"error", opErr.Unwrap(),
		issuequeue.Outcome(queueErr),
	)
}

func (rm *routeManager) applyRoutesLocked(routes []staticRoute) error {

	newMap := make(map[routeKey]staticRoute, len(routes))
	for i := range routes {
		newMap[routeKey{table: routes[i].Table, prefix: routes[i].Prefix}] = routes[i]
	}

	// Per-route isolation (spec-fixit-static-per-route-isolation, A-2): a route
	// the backend cannot program is logged and skipped, never section-fatal. The
	// good routes stay programmed and applyRoutes returns nil. The skip is
	// surfaced (rm.skipped) so `show rib static` and the doctor check report it, and
	// the route is re-attempted on the next apply.
	for key, rs := range rm.routes {
		if _, keep := newMap[key]; !keep {
			if err := rm.removeRouteLocked(rs); err != nil {
				logger().Warn("static: route skipped, kept rest of section",
					"prefix", rs.route.Prefix, "table", rs.route.Table, "reason", err)
			}
			delete(rm.routes, key)
		}
	}
	// A previously-skipped route that is no longer in the config is dropped. One
	// VPP did not answer for can be in VPP: withdrawUnansweredLocked removes it.
	for key := range rm.skipped {
		if _, keep := newMap[key]; !keep {
			delete(rm.skipped, key)
		}
	}

	for i := range routes {
		r := &routes[i]
		key := routeKey{table: r.Table, prefix: r.Prefix}
		existing := rm.routes[key]
		if rm.installedLocked(key, *r) {
			// A routing table, or a network instance whose route uses no BFD,
			// renamed with its ID kept changes no install, so the route is not
			// reprogrammed; only the name show rib static answers follows the
			// config. Routes with BFD return false from routesEqual so their
			// BFD session moves to the new instance name.
			existing.route.TableName = r.TableName
			existing.route.NetworkInstance = r.NetworkInstance
			continue
		}
		if rm.resentLocked(existing, *r) {
			continue
		}
		if err := rm.applyRouteLocked(*r); err != nil {
			logger().Warn("static: route skipped, kept rest of section",
				"prefix", r.Prefix, "table", r.Table, "reason", err)
		}
	}
	rm.withdrawUnansweredLocked()

	// The link watches follow the committed set: a name no held route uses
	// any more stops being watched (Data Flow step 10). A rollback re-applies
	// the previous set through here too, so it re-derives them.
	rm.pruneLinksLocked()
	return nil
}

// installedLocked reports whether r is the route static already holds for key
// and the data plane confirmed it, so an apply has nothing to send.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) installedLocked(key routeKey, r staticRoute) bool {
	existing := rm.routes[key]
	if existing == nil {
		return false
	}
	return rm.confirmedLocked(key) && routesEqual(existing.route, r)
}

// resentLocked sends r again through existing, the state static holds for it
// while VPP has not confirmed it, so each next hop keeps what BFD and its device
// say. It reports false when r needs a full apply: r is new or changed, or was
// refused.
//
// REQUIRES: the caller holds rm.mu, inside a pass.
func (rm *routeManager) resentLocked(existing *routeState, r staticRoute) bool {
	if existing == nil {
		return false
	}
	if !routesEqual(existing.route, r) {
		return false
	}
	existing.route.TableName = r.TableName
	existing.route.NetworkInstance = r.NetworkInstance
	return rm.sendAgainLocked(existing)
}

func (rm *routeManager) applyRouteLocked(r staticRoute) error {
	key := routeKey{table: r.Table, prefix: r.Prefix}
	// Capture the route being replaced (if any) before teardown, so that if the
	// replacement is then skipped we can reclaim its orphaned FIB entry and
	// announcement (the skip branch below). teardownRouteLocked does NOT touch
	// the backend, so the old kernel route survives a replace.
	var replacedRoute staticRoute
	var replacedProgrammed *staticRoute
	var hasReplaced, replacedEmitted bool
	if existing := rm.routes[key]; existing != nil {
		replacedRoute = existing.route
		replacedProgrammed = existing.programmed
		hasReplaced = true
		replacedEmitted = existing.emitted
		rm.teardownRouteLocked(existing)
	}

	// The replaced route's install survives its teardown, so the new state
	// inherits it: a replacement with no active member then withdraws it.
	rs := &routeState{
		route:      r,
		done:       make(chan struct{}),
		programmed: replacedProgrammed,
	}

	if r.Action == actionForward {
		rs.nhStates = make([]nhState, len(r.NextHops))
		for i, nh := range r.NextHops {
			deviceUp := false
			if nh.Dynamic {
				deviceUp = rm.ensureLinkLocked(nh.Interface).up
			}
			rs.nhStates[i] = newNHState(nh, deviceUp)
		}
		rm.setupBFDLocked(rs)
	}

	rm.routes[key] = rs
	if err := rm.programRouteLocked(rs); err != nil {
		// Per-route isolation: the FIB program failed. Undo the half-built state
		// so the diff baseline (rm.routes) never retains an unprogrammed route --
		// this keeps the routesEqual short-circuit honest for the good routes
		// (650 R-10 / AC-5) and lets this route be re-attempted on the next apply.
		// Record it in rm.skipped so the skip is observable (AC-3), never silent.
		rm.teardownRouteLocked(rs)
		delete(rm.routes, key)
		rm.skipped[key] = skippedRoute{route: r, reason: err.Error()}
		// If this skip REPLACED an existing route, the old kernel entry and its
		// announcement are now orphaned (teardown left the backend untouched, and
		// the replacement failed to program). Withdraw both so the FIB, the
		// redistribute announcement, and `show rib static` all agree the prefix is
		// UNROUTED and skipped (re-attempted next apply). This is not the 650
		// flap case: the route is genuinely gone, so a Remove is correct.
		if hasReplaced {
			// The failed program left the inherited install in place, so
			// rs.programmed is still the replaced route's install, or nil when
			// none of it was installed.
			if rs.programmed != nil {
				if remErr := rm.withdrawProgrammed(*rs.programmed); remErr != nil {
					logger().Warn("static: replaced route removal failed on skip",
						"prefix", replacedRoute.Prefix, "table", replacedRoute.Table, "error", remErr)
				}
			}
			// Withdraw the old announcement, but only if it was announced.
			if replacedEmitted {
				rm.emitRouteChange(redistevents.ActionRemove, replacedRoute)
			}
		}
		return err
	}
	// A route that programs clears any prior skip for its key (it resolved).
	delete(rm.skipped, key)
	return nil
}

func (rm *routeManager) removeRouteLocked(rs *routeState) error {
	rm.teardownRouteLocked(rs)
	if rs.programmed != nil {
		if err := rm.withdrawProgrammed(*rs.programmed); err != nil {
			logger().Warn("static: remove route failed", "prefix", rs.route.Prefix, "table", rs.route.Table, "error", err)
			return err
		}
		rs.programmed = nil
	}
	if rs.emitted {
		rm.emitRouteChange(redistevents.ActionRemove, rs.route)
		rs.emitted = false
	}
	return nil
}

func (rm *routeManager) teardownRouteLocked(rs *routeState) {
	rm.releaseBFDLocked(rs)
	close(rs.done)
}

func (rm *routeManager) programRouteLocked(rs *routeState) error {
	if rs.route.Action != actionForward {
		if err := rm.applyProgrammed(rs.route); err != nil {
			logger().Warn("static: apply route failed", "prefix", rs.route.Prefix, "table", rs.route.Table, "error", err)
			return err
		}
		installed := rs.route
		rs.programmed = &installed
		// A blackhole or reject route is a redistribute source, as in FRR
		// (zebra_redistribute_check tests no next-hop type) and BIRD
		// (static_announce_rte announces every r->dest).
		if !rs.emitted {
			rm.emitRouteChange(redistevents.ActionAdd, rs.route)
			rs.emitted = true
		}
		return nil
	}

	// A route with no active member is withdrawn, and stays in rm.routes: it is
	// not a skip, so `show rib static` lists it with its members inactive. A route
	// none of whose members was ever active (every member waiting, or every BFD
	// session down from the start) has nothing installed to withdraw.
	active := activeNextHops(rs)
	if len(active) == 0 {
		if rs.programmed != nil {
			if err := rm.withdrawProgrammed(*rs.programmed); err != nil {
				logger().Warn("static: withdraw route (all NHs down)", "prefix", rs.route.Prefix, "table", rs.route.Table, "error", err)
				return err
			}
			rs.programmed = nil
		}
		if rs.emitted {
			rm.emitRouteChange(redistevents.ActionRemove, rs.route)
			rs.emitted = false
		}
		return nil
	}

	programmed := rs.route
	programmed.NextHops = active
	if err := rm.applyProgrammed(programmed); err != nil {
		logger().Warn("static: apply route failed", "prefix", programmed.Prefix, "table", programmed.Table, "error", err)
		return err
	}
	rs.programmed = &programmed
	if !rs.emitted {
		rm.emitRouteChange(redistevents.ActionAdd, rs.route)
		rs.emitted = true
	}
	return nil
}

// staticBFDMode is the hop mode of every next-hop BFD session: a static
// next-hop is a directly connected neighbor. Commit (verifyStaticSections)
// checks a next-hop's profile against this same mode.
const staticBFDMode = bfdapi.SingleHop

func (rm *routeManager) setupBFDLocked(rs *routeState) {
	if rm.bfd == nil {
		return
	}
	for i := range rs.nhStates {
		nhs := &rs.nhStates[i]
		if !nhs.nh.BFDEnabled {
			continue
		}
		if nhs.handle != nil {
			continue
		}
		req := bfdapi.SessionRequest{
			Peer:    nhs.nh.Address,
			VRF:     rs.route.NetworkInstance,
			Mode:    staticBFDMode,
			Profile: nhs.nh.BFDProfile,
		}
		if nhs.nh.Interface != "" {
			req.Interface = nhs.nh.Interface
		}
		handle, err := rm.bfd.EnsureSession(req)
		if err != nil {
			rm.reportBFDRefusalLocked(rs.route, nhs, err)
			continue
		}
		rm.clearBFDRefusalLocked(nhs)
		nhs.handle = handle
		ch := handle.Subscribe()

		key := routeKey{table: rs.route.Table, prefix: rs.route.Prefix}
		idx := i
		done := rs.done
		nhs.unsub = func() {
			handle.Unsubscribe(ch)
		}

		go rm.watchBFD(key, idx, handle, ch, done)
	}
}

// staticBFDWarningSubject returns the unique report-bus warning subject for one
// (table, prefix, next-hop) pair so sibling next hops and instances never
// overwrite or clear each other's warnings.
func staticBFDWarningSubject(r staticRoute, addr netip.Addr) string {
	var tb textbuf.Buffer
	tb.Str("table-").Uint32(r.kernelTable()).Byte(' ').Str(r.Prefix.String()).Byte(' ').Str(addr.String())
	return tb.String()
}

// staticBFDInstanceLabel formats the route's network instance for operator
// warnings and logs.
func staticBFDInstanceLabel(r staticRoute) string {
	if r.NetworkInstance != "" {
		return "network instance " + r.NetworkInstance
	}
	return "default"
}

// staticBFDRefusalFix returns a concrete operator command that addresses why
// BFD refused the session for this next hop.
func staticBFDRefusalFix(addr netip.Addr, err error) string {
	if opErr, ok := errors.AsType[*opererr.Error](err); ok && opErr.Fix() != "" {
		return opErr.Fix()
	}
	if strings.Contains(err.Error(), "bind-v6") {
		return "set bfd bind-v6 true"
	}
	return "ze show bfd | limit address " + addr.String()
}

// reportBFDRefusalLocked logs and raises doctorCodeStaticBFD when BFD refuses
// to open a session for a next hop at apply time, leaving the next hop active
// without BFD monitoring.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) reportBFDRefusalLocked(r staticRoute, nhs *nhState, err error) {
	subject := staticBFDWarningSubject(r, nhs.nh.Address)
	instance := staticBFDInstanceLabel(r)
	fix := staticBFDRefusalFix(nhs.nh.Address, err)
	var tb textbuf.Buffer
	tb.Str("static route ").Str(r.Prefix.String()).Str(" in ").Str(instance).
		Str(" next hop ").Str(nhs.nh.Address.String()).
		Str(" is active without BFD because BFD refused the session: ").Str(err.Error())
	msg := report.FitMessage(tb.String())
	failed := func(reportErr error) {
		logger().Warn("static: daemon did not accept untracked-BFD warning",
			"code", doctorCodeStaticBFD, "subject", subject, "error", reportErr, "fix", fix)
	}
	queueErr := rm.issues.RaiseWarning(doctorCodeStaticBFD, subject, msg, fix, failed)
	nhs.bfdWarnSubject = subject
	logger().Warn("static: BFD session refused, next hop active without BFD",
		"code", doctorCodeStaticBFD,
		"instance", instance,
		"prefix", r.Prefix,
		"peer", nhs.nh.Address,
		"error", err,
		"fix", fix,
		issuequeue.Outcome(queueErr),
	)
}

// clearBFDRefusalLocked withdraws any active doctorCodeStaticBFD warning raised
// for nhs.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) clearBFDRefusalLocked(nhs *nhState) {
	if nhs.bfdWarnSubject == "" {
		return
	}
	subject := nhs.bfdWarnSubject
	nhs.bfdWarnSubject = ""
	failed := func(reportErr error) {
		logger().Warn("static: daemon did not clear untracked-BFD warning",
			"code", doctorCodeStaticBFD, "subject", subject, "error", reportErr)
	}
	_ = rm.issues.ClearWarning(doctorCodeStaticBFD, subject, failed) //nolint:errcheck // queue refusal is expected when no SDK queue runs (unit tests or shutdown)
}

// watchBFD follows one next-hop's BFD session until the route is torn down
// (done) or the channel closes because the BFD engine stopped
// (endVanishedBFDSession).
func (rm *routeManager) watchBFD(key routeKey, nhIdx int, handle bfdapi.SessionHandle, ch <-chan bfdapi.StateChange, done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case sc, ok := <-ch:
			if !ok {
				rm.endVanishedBFDSession(key, nhIdx, handle)
				return
			}
			rm.mu.Lock()
			rs, exists := rm.routes[key]
			if !exists || nhIdx >= len(rs.nhStates) {
				rm.mu.Unlock()
				continue
			}

			if isDone(rs.done) {
				rm.mu.Unlock()
				return
			}

			// A snapshot (sc.Initial) needs no branch here, and it is a FIX
			// rather than a hazard: this handler asks only "is the session Up",
			// records the answer as BFD's input, and programs when the
			// next-hop's activity changes. A snapshot of Down takes an
			// untracked next-hop out of the group, and a snapshot of Up keeps
			// one whose session another client had already brought up, rather
			// than waiting for a transition to learn it.
			// BFD is one input to the next-hop's activity: a next-hop still
			// waiting for its device stays inactive whatever BFD says.
			// RFC 5882 Section 5: "If it is known, or presumed, that the remote
			// system is BFD capable and the BFD session is not in Up state,
			// appropriate action SHOULD be taken (such as withdrawing a static
			// route)."
			nhs := &rs.nhStates[nhIdx]
			nhs.bfdUp = sc.State == bfdapi.StateUp

			if nhs.refresh() {
				rm.beginPassLocked()
				_ = rm.reprogramLocked(rs)
				rm.endPassLocked()
				logger().Info("static: BFD state change",
					"prefix", key.prefix,
					"table", key.table,
					"nh", rs.nhStates[nhIdx].nh.Address,
					"state", sc.State,
				)
			}
			rm.mu.Unlock()
		}
	}
}

// endVanishedBFDSession is watchBFD's answer to its channel closing while the
// next-hop still holds handle: the BFD engine stopped (engine.Loop.Stop closes
// every subscriber channel), so the session is gone. The next-hop forgets the
// handle, with nothing to release into a loop that no longer exists, and stops
// being BFD-tracked: BFD allows it again, as it does when static runs without
// BFD, so it is active unless it waits for its device, and the route is
// reprogrammed if that changed its next-hop set.
// RFC 5882 Section 4.2: "If a BFD session transitions from Up state to
// AdminDown ... clients SHOULD NOT take any control protocol action", and an
// engine stopping is BFD switched off on this system, not a path failure.
//
// The warning that the next hop is no longer BFD-tracked is logged only while
// the daemon runs (registry.DaemonStopping): at daemon stop the BFD engine can
// stop before static does.
//
// A route replaced or removed since keeps its own state: its next-hop no
// longer holds handle, or the route no longer exists.
func (rm *routeManager) endVanishedBFDSession(key routeKey, nhIdx int, handle bfdapi.SessionHandle) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rs, exists := rm.routes[key]
	if !exists {
		return
	}
	if nhIdx >= len(rs.nhStates) {
		return
	}
	nhs := &rs.nhStates[nhIdx]
	if nhs.handle != handle {
		return
	}
	nhs.handle = nil
	nhs.unsub = nil
	if registry.DaemonStopping() {
		logger().Debug("static: BFD session ended with the daemon stop",
			"prefix", key.prefix, "table", key.table, "nh", nhs.nh.Address)
	} else {
		logger().Warn("static: BFD session ended because the BFD engine stopped; next hop no longer BFD-tracked",
			"prefix", key.prefix, "table", key.table, "nh", nhs.nh.Address)
	}
	nhs.bfdUp = true
	if !nhs.refresh() {
		return
	}
	rm.beginPassLocked()
	defer rm.endPassLocked()
	if err := rm.reprogramLocked(rs); err != nil {
		logger().Warn("static: reprogramming after the BFD engine stopped failed",
			"prefix", key.prefix, "table", key.table, "error", err)
	}
}

func isDone(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default: //nolint:staticcheck // non-blocking done check, not a silent ignore
		return false
	}
}

func (rm *routeManager) releaseBFDLocked(rs *routeState) {
	for i := range rs.nhStates {
		nhs := &rs.nhStates[i]
		rm.clearBFDRefusalLocked(nhs)
		if nhs.unsub != nil {
			nhs.unsub()
			nhs.unsub = nil
		}
		if nhs.handle != nil {
			if rm.bfd != nil {
				_ = rm.bfd.ReleaseSession(nhs.handle)
			}
			nhs.handle = nil
		}
	}
}

// shutdown withdraws every route and ends every link watch, then waits for
// the watchers outside mu: a watcher that holds an event is blocked on mu,
// and exits on its done channel once it takes it.
//
// A VPP that does not answer costs the stop one reply timeout, not one for each
// route. The routes it did not confirm stay in VPP, and the log names them.
func (rm *routeManager) shutdown() {
	rm.mu.Lock()
	rm.beginPassLocked()
	for key, rs := range rm.routes {
		_ = rm.removeRouteLocked(rs)
		delete(rm.routes, key)
	}
	rm.withdrawUnansweredLocked()
	rm.endPassLocked()
	for _, w := range rm.watches {
		rm.cancelLinkLocked(w)
	}
	rm.mu.Unlock()
	rm.linkWG.Wait()
}

type retiredInstanceTarget struct {
	name  string
	table uint32
}

func matchesRetiredInstance(r staticRoute, tables map[uint32]struct{}, names map[string]struct{}) bool {
	if r.ofMainTable() {
		return false
	}
	if !r.throughLocRIB() {
		return false
	}
	if _, ok := tables[r.Table]; ok {
		return true
	}
	if _, ok := names[r.NetworkInstance]; ok {
		return true
	}
	return false
}

// retireInstancesForTx withdraws every Loc-RIB route, BFD session, link watch,
// and opened instance table store belonging to targets ahead of Zone 2 VRF
// teardown, retaining the retired routes under txID for rollbackRetired.
func (rm *routeManager) retireInstancesForTx(txID string, targets []retiredInstanceTarget) {
	tables := make(map[uint32]struct{}, len(targets))
	names := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		if t.table != 0 && t.table != ni.DefaultTableID {
			tables[t.table] = struct{}{}
		}
		if t.name != "" && t.name != ni.DefaultName {
			names[t.name] = struct{}{}
		}
	}
	if len(tables) == 0 && len(names) == 0 {
		return
	}

	rm.mu.Lock()
	rm.beginPassLocked()
	var snap []staticRoute
	for key, rs := range rm.routes {
		if !matchesRetiredInstance(rs.route, tables, names) {
			continue
		}
		snap = append(snap, rs.route)
		if err := rm.removeRouteLocked(rs); err != nil {
			logger().Warn("static: pre-teardown route withdrawal failed",
				"code", doctorCodeRouteSkipped, "prefix", rs.route.Prefix, "table", rs.route.Table, "error", err)
		}
		delete(rm.routes, key)
	}
	for key := range rm.skipped {
		if matchesRetiredInstance(rm.skipped[key].route, tables, names) {
			delete(rm.skipped, key)
		}
	}
	for table := range rm.opened {
		if _, ok := tables[table]; ok {
			delete(rm.opened, table)
		}
	}
	for i := range snap {
		delete(rm.opened, snap[i].Table)
	}
	rm.endPassLocked()
	rm.pruneLinksLocked()
	rm.mu.Unlock()

	slices.SortFunc(snap, func(a, b staticRoute) int {
		if c := cmp.Compare(a.Table, b.Table); c != 0 {
			return c
		}
		return cmp.Compare(a.Prefix.String(), b.Prefix.String())
	})

	rm.retiredMu.Lock()
	rm.retiredTxID = txID
	rm.retired = snap
	rm.retiredMu.Unlock()
}

// rollbackRetired restores any network-instance static routes withdrawn during
// txID after Zone 2 restores their VRF devices and routing tables.
func (rm *routeManager) rollbackRetired(txID string) {
	rm.retiredMu.Lock()
	if len(rm.retired) == 0 {
		rm.retiredMu.Unlock()
		return
	}
	if txID != "" && rm.retiredTxID != "" && rm.retiredTxID != txID {
		rm.retiredMu.Unlock()
		return
	}
	snap := rm.retired
	rm.retired = nil
	rm.retiredTxID = ""
	rm.retiredMu.Unlock()

	rm.mu.Lock()
	rm.beginPassLocked()
	for i := range snap {
		r := snap[i]
		key := routeKey{table: r.Table, prefix: r.Prefix}
		if rm.installedLocked(key, r) {
			existing := rm.routes[key]
			existing.route.TableName = r.TableName
			existing.route.NetworkInstance = r.NetworkInstance
			continue
		}
		if err := rm.applyRouteLocked(r); err != nil {
			logger().Warn("static: restore retired route on rollback failed",
				"code", doctorCodeRouteSkipped, "prefix", r.Prefix, "table", r.Table, "error", err)
		}
	}
	rm.endPassLocked()
	rm.pruneLinksLocked()
	rm.mu.Unlock()
}

// clearRetired drops any retained pre-teardown retire snapshot once txID commits.
func (rm *routeManager) clearRetired(txID string) {
	rm.retiredMu.Lock()
	if txID == "" || rm.retiredTxID == txID {
		rm.retired = nil
		rm.retiredTxID = ""
	}
	rm.retiredMu.Unlock()
}

func activeNextHops(rs *routeState) []nextHop {
	var active []nextHop
	for _, nhs := range rs.nhStates {
		if nhs.active {
			active = append(active, nhs.nh)
		}
	}
	return active
}

// skippedRoutes returns a deterministic snapshot of the routes the backend could
// not program. Used by the doctor check to report skipped prefixes.
func (rm *routeManager) skippedRoutes() []skippedRoute {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	out := slices.AppendSeq(make([]skippedRoute, 0, len(rm.skipped)), maps.Values(rm.skipped))
	slices.SortFunc(out, func(a, b skippedRoute) int {
		if c := cmp.Compare(a.route.Prefix.String(), b.route.Prefix.String()); c != 0 {
			return c
		}
		return cmp.Compare(a.route.Table, b.route.Table)
	})
	return out
}

func (rm *routeManager) emitRouteChange(action redistevents.RouteAction, r staticRoute) {
	rm.emitRouteChangeID(action, r, 0)
}

// emitRouteChangeID emits a single-route batch tagged with replayID (0 for the
// normal incremental path; nonzero echoes a redistribute ReplayRequest so the
// orchestrator can replay to a newly-established peer or to a destination
// consumer that registered after this producer emitted). Every route of the main
// table and of a network instance is a redistribute source, forward, blackhole and
// reject alike. The batch states the table by its number, because a route that
// states none is dropped. A route of a named routing table is not offered.
func (rm *routeManager) emitRouteChangeID(action redistevents.RouteAction, r staticRoute, replayID uint64) {
	if !r.throughLocRIB() {
		return
	}
	if r.Action == actionLocal {
		return
	}
	bus := getEventBus()
	if bus == nil {
		return
	}
	b := redistevents.AcquireBatch()
	defer redistevents.ReleaseBatch(b)
	b.Protocol = staticevents.ProtocolID
	b.ReplayID = replayID
	if r.Prefix.Addr().Is4() {
		b.AFI = 1
		b.SAFI = 1
	} else {
		b.AFI = 2
		b.SAFI = 1
	}
	b.Entries = append(b.Entries, redistevents.RouteChangeEntry{
		Action:              action,
		Prefix:              r.Prefix,
		Metric:              r.Metric,
		Table:               r.kernelTable(),
		Tag:                 r.Tag,
		SourceInstance:      pathInstance,
		DistanceOverride:    r.Distance,
		HasDistanceOverride: r.HasDistance,
	})
	if _, err := staticevents.RouteChange.Emit(bus, b); err != nil {
		logger().Warn("static: route-change emit failed", "error", err)
	}
}

// reemitAll re-emits every currently-announced static route as an add tagged
// with replayID, so the redistribute orchestrator can replay them to a peer
// that establishes after the original emit. Reflects the CURRENT live set: only
// routes with emitted==true (of a Loc-RIB; a forward route needs an active next-hop)
// are re-emitted;
// a route withdrawn before the peer joined is absent. A zero replayID is a
// no-op (the orchestrator only allocates nonzero tokens).
func (rm *routeManager) reemitAll(replayID uint64) {
	if replayID == 0 {
		return
	}
	// Emit under rm.mu, the lock every incremental emit runs under: released
	// between the snapshot and the emit, a Remove of a snapshotted route could
	// reach the orchestrator before this replay's Add of it, and the consumer
	// would keep a route no longer configured.
	rm.mu.Lock()
	defer rm.mu.Unlock()
	for _, rs := range rm.routes {
		if rs.emitted {
			rm.emitRouteChangeID(redistevents.ActionAdd, rs.route, replayID)
		}
	}
}
