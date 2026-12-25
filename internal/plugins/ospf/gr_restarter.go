// Design: docs/architecture/ospf/ospf-ext-9-graceful-restart.md -- GR restarting-router state machine.
// Related: gr.go (grManager), gr_nvs.go (restart fact), origination_v6.go (v6 self-LSA gate).
// RFC: standards/rfc/short/rfc3623.md sec 2 (in-restart suppression), sec 2.1 (originate Grace-LSAs,
//
//	keep FIB, store NVS), sec 2.2 (three exit triggers), sec 2.3 (exit actions);
//	standards/rfc/short/rfc5187.md sec 3.1/3.2 (OSPFv3 LSA-ID + Interface-ID preservation).
package ospf

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/opererr"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	ospfpacket "github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospftypes "github.com/ze-software/ze/internal/plugins/ospf/types"
)

// codeOSPFGracefulRestartLapsed is the event a prepared restart raises when its grace period
// ended and no restart took place. Registered in registerOSPFDiagnosticCodes.
const codeOSPFGracefulRestartLapsed = "doctor-ospf-graceful-restart-lapsed"

// errGRRestarterDisabled is returned by prepareRestart when the restarter is not configured.
var errGRRestarterDisabled = errors.New("ospf: graceful-restart restarter is disabled")

// errGREngineStopped is returned by prepareRestart on an engine that has begun to stop.
var errGREngineStopped = errors.New("ospf: this OSPF engine is stopping, so no graceful restart was prepared on it; run `" + cmdGRPrepare + "` again once OSPF is running")

// errGRInRestart is returned by prepareRestart on an engine still in a graceful restart.
var errGRInRestart = errors.New("ospf: this OSPF engine is still in a graceful restart, so no other one was prepared on it: until it ends the forwarding table cannot be brought up to date; run `" + cmdShowGracefulRestart + "` to see when it ends, then run `" + cmdGRPrepare + "` again")

// errGRTooSoon is returned by prepareRestart while OSPF may not send a new Grace-LSA and no
// preparation is in force whose Grace-LSAs could serve.
var errGRTooSoon = errors.New("ospf: no graceful restart was prepared on this OSPF engine: the Grace-LSAs of the previous one were sent less than `min-ls-interval` ago, so OSPF may not send new ones yet, and without them the neighbors stop forwarding through this router during the restart")

// graceOriginationResult is the per-interface outcome of one Grace-LSA origination pass
// (grOriginateGraceLSAs). Every non-passive named interface walked produces one entry,
// refused ones included; Installed is true only when a new instance was installed and
// flooded, in which case Header carries that instance's key, sequence, checksum, and length.
// Held is true when a second preparation kept the instance the first one sent, which Header
// then carries (prepareRestart). FullNeighbors snapshots the neighbors Full on Interface at
// origination time so the drain wait set still sees a pair whose interface tore down between the flood and the set build.
type graceOriginationResult struct {
	Interface     string
	Header        ospfpacket.LSAHeader
	Installed     bool
	Held          bool
	FullNeighbors []ospftypes.RouterID
}

// inForce reports whether the interface has a Grace-LSA of the preparation in force.
func (r *graceOriginationResult) inForce() bool { return r.Installed || r.Held }

// countInstalledGraceLSAs returns the number of interfaces that have a Grace-LSA of the
// preparation in force: a new instance, or the one an earlier preparation sent.
func countInstalledGraceLSAs(results []graceOriginationResult) int {
	n := 0
	for i := range results {
		if results[i].inForce() {
			n++
		}
	}
	return n
}

// prepareRestart begins a planned graceful restart (RFC 3623 sec 2.1): it runs SPF so the FIB is
// up to date, leaves it in place (the engine stop skips RemoveAll via gracefulStop), records the
// pre-restart Full adjacencies + the OSPFv3 preservation maps, persists the NVS restart fact,
// and originates one Grace-LSA per interface (LS age 0). It returns the per-interface
// origination result so the restart-kind drain can build its acknowledgement wait set from
// the exact instances installed. It refuses when the restarter is disabled (AC-25), when the
// engine is stopping, while it is still in a restart, and when a restart ended so recently that
// no new Grace-LSA may be sent. The grace timer ends a preparation the engine outlives
// (endRestart).
//
// A second preparation replaces the one in force: routes and labels follow OSPF up to now, and
// the grace period starts again, for this router and for its helpers (nextGrace has the one
// exception). One that fails leaves the earlier one in force, as its Grace-LSAs and fact are.
func (m *grManager) prepareRestart(reason uint8) ([]graceOriginationResult, error) {
	m.transition.Lock()
	defer m.transition.Unlock()
	cfg, again, err := m.openPreparation()
	if err != nil {
		return nil, err
	}
	if again {
		m.e.grSettleAdjacencies()
	}
	// RFC 3623 Section 2.1
	m.e.grRefreshFIB()
	grace := m.nextGrace(cfg.RestartInterval, reason)
	expected := m.e.currentFullNeighbors()

	fact := restartFact{
		Restarting:   true,
		GraceEndUnix: grace.end.Unix(),
		Reason:       grace.reason,
		Expected:     routerIDsToStrings(expected),
		InterfaceIDs: m.e.captureInterfaceIDs(),
		PrefixLSIDs:  m.e.capturePrefixLSIDs(),
	}
	if err = m.persistFact(fact); err != nil {
		m.mu.Lock()
		m.gracefulStop = again
		m.mu.Unlock()
		return nil, fmt.Errorf("persist graceful restart: %w", err)
	}

	// Retain the FIB across the ensuing stop, suppress route churn from now on,
	// and record the restart reason and grace deadline so `show ospf graceful-restart`
	// reports the planned restart during the stop drain (AC-25 (a)).
	m.mu.Lock()
	m.gracefulStop = true
	m.graceEnd = grace.end
	m.reason = grace.reason
	// The operator may never restart. The helpers give up at the grace end, so the engine
	// keeps nothing for the restart beyond it.
	m.armGraceLocked()
	m.mu.Unlock()

	// Originate one Grace-LSA per interface (LS age 0). The LSDB reliably retransmits the
	// same instance, so LS age is not reset (RFC 3623 sec A, R-5). Only a second preparation
	// that moves the grace end sends another instance.
	results := m.e.grOriginateGraceLSAs(cfg.RestartInterval, grace.reason, false)
	switch {
	case grace.held:
		holdGraceLSAs(results)
	case again:
		m.e.grRenewGraceLSAs(results)
	}
	m.recordGraceLSAs(results)
	return results, nil
}

// recordGraceLSAs keeps the time and the number of the Grace-LSAs an origination pass sent.
func (m *grManager) recordGraceLSAs(results []graceOriginationResult) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.ContainsFunc(results, func(r graceOriginationResult) bool { return r.Installed }) {
		m.graceSent = m.now()
	}
	m.metrics.graceLSAs.With(m.e.grFamilyLabel(), "originated", m.e.metricInstance()).Set(float64(countInstalledGraceLSAs(results)))
}

// graceLSAWait answers how long it takes until OSPF may send another Grace-LSA, 0 when it may
// now. The caller MUST NOT hold m.mu.
func (m *grManager) graceLSAWait() time.Duration {
	m.mu.Lock()
	sent := m.graceSent
	m.mu.Unlock()
	if sent.IsZero() {
		return 0
	}
	// RFC 2328 Section 12.4: "However, two instances of the same LSA may not be
	// originated within the time period MinLSInterval."
	return max(m.e.lsdb.MinLSInterval()-m.now().Sub(sent), 0)
}

// openPreparation answers the configuration a preparation uses and whether another one is in
// force. It lifts that one's suppression, so the routes and labels it froze can change until
// prepareRestart raises it again. It changes nothing when it refuses. Caller holds m.transition.
func (m *grManager) openPreparation() (gracefulRestartConfig, bool, error) {
	wait := m.graceLSAWait()
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.cfg.restarterEnabled() {
		return gracefulRestartConfig{}, false, errGRRestarterDisabled
	}
	if m.stopped {
		return gracefulRestartConfig{}, false, errGREngineStopped
	}
	// Section 2.1 asks for an up-to-date forwarding table, and a router still in a restart
	// installs nothing.
	//
	// RFC 3623 Section 2: "the restarting router does *not* install OSPF routes into the
	// system's forwarding table(s) and relies on the forwarding entries that it installed
	// prior to the restart."
	if m.restarting {
		return gracefulRestartConfig{}, false, errGRInRestart
	}
	again := m.gracefulStop
	// A preparation in force has Grace-LSAs that serve this one too (nextGrace). Those of a
	// restart that ended are flushed, so a preparation that cannot send its own has none.
	//
	// RFC 3623 Section 2.1: "A grace-LSA is originated for each of the router's OSPF interfaces."
	if !again {
		if wait > 0 {
			seconds := (wait + time.Second - 1) / time.Second
			return gracefulRestartConfig{}, false, fmt.Errorf("%w; wait %d s, then run `"+cmdGRPrepare+"` again", errGRTooSoon, seconds)
		}
	}
	m.gracefulStop = false
	return m.cfg, again, nil
}

// preparedGrace is the grace period a preparation announces.
type preparedGrace struct {
	end    time.Time
	reason uint8
	// held is set when the Grace-LSAs of the preparation in force stay the ones in use.
	held bool
}

// nextGrace answers the grace period of a preparation that begins now. The helpers count from
// the Grace-LSA they hold, so while the LSDB may not send them a new instance this router keeps
// the end and the reason the one in force gave them: an end of its own would outlive their help.
func (m *grManager) nextGrace(interval uint16, reason uint8) preparedGrace {
	if m.graceLSAWait() > 0 {
		m.mu.Lock()
		defer m.mu.Unlock()
		return preparedGrace{end: m.graceEnd, reason: m.reason, held: true}
	}
	return preparedGrace{end: m.now().Add(time.Duration(interval) * time.Second), reason: reason}
}

// holdGraceLSAs marks each interface whose Grace-LSA is the one an earlier preparation sent.
func holdGraceLSAs(results []graceOriginationResult) {
	for i := range results {
		res := &results[i]
		if res.Installed {
			continue
		}
		res.Held = res.Header != (ospfpacket.LSAHeader{})
	}
}

// grRenewGraceLSAs sends a new instance of each Grace-LSA whose contents did not change, which
// the origination left as it was. Its LS age starts at 0, so the helpers count the grace period
// from now.
//
// RFC 3623 Section 3.1: "If Y was already helping X on the associated network segment, the new
// grace-LSA should be accepted and the grace period should be updated accordingly."
func (e *engine) grRenewGraceLSAs(results []graceOriginationResult) {
	for i := range results {
		res := &results[i]
		if res.Installed {
			continue
		}
		if res.Header == (ospfpacket.LSAHeader{}) {
			continue
		}
		if hdr, renewed := e.lsdb.RenewLinkSelf(res.Interface, res.Header.Key()); renewed {
			res.Header, res.Installed = hdr, true
		}
	}
}

// grSettleAdjacencies brings the Adj-SIDs and self-LSAs up to date once the graceful state that
// froze them is lifted: the Adj-SIDs of the neighbors lost since the preparation are withdrawn,
// and every Full neighbor gets the one srAllocateAdjSID withheld during a restart, before the
// origination reads them. The origination also flushes stale self-LSAs (RFC 3623 sec 2.3).
func (e *engine) grSettleAdjacencies() {
	e.srWithdrawKeptAdjSIDs()
	e.reconcileSRAdjacencies()
	e.originateSelfLSAs()
}

// grRefreshFIB brings the forwarding table up to date before prepareRestart raises the graceful
// stop. An LSDB change arms the SPF back-off timer, so a result can still be pending when the
// operator prepares the restart. Once gracefulStop is raised, that run would compute the route
// and its install would be suppressed, leaving the retained FIB stale, so SPF runs now, while
// install still applies. A run already in flight carries an older run number, so the result
// of this one is the one kept. An engine with no SPF computer (no LSDB) has no FIB to refresh.
func (e *engine) grRefreshFIB() {
	if e.spf == nil {
		return
	}
	// RFC 3623 Section 2.1: "Router X must ensure that its forwarding table(s) is/are up-
	// to-date and will remain in place across the restart."
	e.spf.Run()
}

// grPrepareResult is the JSON payload the operator `request ospf graceful-restart` command
// returns: the address family it ran on and whether the planned restart (RFC 3623 sec 2.1) was
// prepared, or a refusal message when graceful-restart is not configured (AC-25).
type grPrepareResult struct {
	Action   string `json:"action"`
	Family   string `json:"family"`
	Prepared bool   `json:"prepared"`
	Error    string `json:"error,omitempty"`
}

// grPrepare runs the operator-triggered planned graceful restart (RFC 3623 sec 2.1, reason =
// reload) invoked by the `request ospf graceful-restart` command: prepareRestart originates one
// Grace-LSA per interface, persists the NVS restart fact, and enters the graceful-stop
// suppression state so the ensuing engine stop retains the FIB. A disabled restarter is reported
// (not errored) so the CLI prints a clean refusal rather than a transport-level error.
func (e *engine) grPrepare() grPrepareResult {
	res := grPrepareResult{Action: cmdGRPrepare, Family: e.grFamilyLabel()}
	if _, err := e.gr.prepareRestart(grReasonReload); err != nil {
		res.Error = err.Error()
		return res
	}
	res.Prepared = true
	return res
}

// grUnplannedReason is the RFC 3623 sec 5 restart reason for an unplanned (cold) restart: it
// MUST be 0 (unknown) or 3 (switch to redundant control processor). Ze uses 3.
func grUnplannedReason() uint8 { return grReasonRedundantCP }

// maybeUnplannedRestart handles the RFC 3623 sec 5 unplanned-outage path: when the operator
// opted into planned-and-unplanned support and the engine came up WITHOUT a planned restart
// fact, it enters in-restart mode and originates Grace-LSAs (before any Hello) so neighbors
// keep advertising this router across the unexpected restart. Disabled by default (AC-22): a
// crashed router cannot guarantee FIB sanity, so unplanned support is opt-in only. It
// reports whether the caller MUST now release the Hellos (originateUnplannedGraceLSAs).
func (m *grManager) maybeUnplannedRestart() bool {
	m.mu.Lock()
	cfg := m.cfg
	already := m.restarting
	m.mu.Unlock()
	if already || !cfg.unplannedEnabled() {
		return true
	}
	graceEnd := m.now().Add(time.Duration(cfg.RestartInterval) * time.Second)
	// Enter in-restart FIRST so origination is suppressed, then flood the Grace-LSAs before
	// interfaces start emitting Hellos (RFC 3623 sec 5).
	m.enterRestart(graceEnd, grUnplannedReason(), m.e.currentFullNeighbors())
	return m.originateUnplannedGraceLSAs()
}

// originateUnplannedGraceLSAs floods the Grace-LSAs of the unplanned restart that
// maybeUnplannedRestart entered, and reports whether the caller MUST now release the
// Hellos. While an interface cannot sign the Grace-LSAs it sends nothing, answers false and
// keeps every Hello held (graceLSAsMustWait), and startHeldInterfaces calls it again. A
// restart that ended during that wait leaves nothing to announce, so it answers true.
//
// RFC 3623 Section 5: "The grace-LSAs must be originated and be sent *before* the
// restarted router sends any OSPF Hello Packets."
func (m *grManager) originateUnplannedGraceLSAs() bool {
	// The hold is set before the restart is looked at. endRestart clears the restart first and
	// looks for the hold after it, so one of the two always releases the Hellos.
	wait := m.e.graceLSAsMustWait()
	m.mu.Lock()
	restarting := m.restarting
	left := graceSecondsLeft(m.graceEnd.Sub(m.now()))
	reason := m.reason
	m.mu.Unlock()
	if !restarting {
		return true
	}
	if wait {
		return false
	}
	results := m.e.grOriginateGraceLSAs(left, reason, false)
	m.recordGraceLSAs(results)
	if !m.suppressInstall() {
		// The restart ended during the send, so endRestart can have flushed before the last
		// Grace-LSA was installed. It clears the restart before it flushes, and this side
		// installs before it looks, so one of the two flushes comes last.
		//
		// RFC 3623 Section 2.3: "Any grace-LSAs that the router originated should be flushed."
		m.e.grOriginateGraceLSAs(left, reason, true)
		m.recordGraceLSAs(nil)
	}
	return true
}

// graceSecondsLeft answers the grace period to announce when left remains of it. A Grace-LSA
// that waited for the boot count announces what is left, so the helpers stop when this router
// leaves its restart. A part of a second counts as a whole one, and the answer is at least 1.
//
// RFC 3623 Appendix A: "The number of seconds that the router's neighbors should continue to
// advertise the router as fully adjacent"
func graceSecondsLeft(left time.Duration) uint16 {
	return uint16(max((left+time.Second-1)/time.Second, 1))
}

// resumeFromNVS reads the restart fact on engine start; if it represents an in-flight restart
// whose grace window is still open, it restores the OSPFv3 preservation maps and enters
// in-restart mode. A stale (expired) or cleared fact is ignored and the engine boots normally
// (AC-6, R-10). Called once from the engine start path.
func (m *grManager) resumeFromNVS() error {
	if m == nil {
		return nil
	}
	if m.e.state == nil {
		return nil
	}
	m.resumeOnce.Do(func() { m.resumeErr = m.resumeFromNVSLocked() })
	return m.resumeErr
}

func (m *grManager) resumeFromNVSLocked() error {
	ctx, cancel := context.WithTimeout(m.e.ctx, 5*time.Second)
	defer cancel()
	fact, found, err := readRestartFact(ctx, m.e.state, m.e.grFactKey())
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if !fact.active(m.now()) {
		return nil
	}
	// RFC 5187 sec 3.1/3.2: restore the preserved LSA-ID -> prefix map and Interface IDs so
	// re-originated LSAs match neighbor adjacency state and do not churn.
	m.e.restorePrefixLSIDs(fact.PrefixLSIDs)
	m.e.restoreInterfaceIDs(fact.InterfaceIDs)
	expected := stringsToRouterIDs(fact.Expected)
	m.enterRestart(time.Unix(fact.GraceEndUnix, 0), fact.Reason, expected)
	return nil
}

// enterRestart puts the engine into RFC 3623 sec 2 in-restart mode: origination and route
// install are suppressed, the pre-restart FIB is retained, and the grace timer arms the
// grace-expiry exit trigger.
func (m *grManager) enterRestart(graceEnd time.Time, reason uint8, expected []ospftypes.RouterID) {
	m.mu.Lock()
	m.restarting = true
	m.graceEnd = graceEnd
	m.reason = reason
	m.expected = make(map[ospftypes.RouterID]bool, len(expected))
	for _, r := range expected {
		m.expected[r] = false
	}
	m.armGraceLocked()
	m.metrics.restarterActive.With(m.e.grFamilyLabel(), m.e.metricInstance()).Set(1)
	m.mu.Unlock()
}

// armGraceLocked arms the timer that ends the graceful state at m.graceEnd, in place of the
// one armed before. A grace end already passed fires at once, because no other trigger is
// certain to come. Caller holds m.mu.
//
// RFC 3623 Section 2.2: "A Router X exits graceful restart when any of the following occurs:"
// and "3) The grace period expires."
func (m *grManager) armGraceLocked() {
	m.disarmGraceLocked()
	// A stopped manager arms no timer: nothing would stop it, and it would outlive the engine.
	if m.stopped {
		return
	}
	m.timerGen++
	armed := m.timerGen
	m.restartArmed = armed
	m.restartTimer = m.afterFunc(max(m.graceEnd.Sub(m.now()), 0), func() { m.graceExpired(armed) })
}

// disarmGraceLocked stops the grace timer. Its callback may already have begun, and clearing
// restartArmed makes that callback end nothing. Caller holds m.mu.
func (m *grManager) disarmGraceLocked() {
	if m.restartTimer != nil {
		m.restartTimer.Stop()
		m.restartTimer = nil
	}
	m.restartArmed = 0
}

// noteAdjacencyFull records a pre-restart neighbor re-reaching Full. Once every expected
// adjacency is back, the restarter exits (RFC 3623 sec 2.2 trigger 1). A restart with no
// recorded expected adjacencies ends when its grace period does.
func (m *grManager) noteAdjacencyFull(router ospftypes.RouterID) {
	m.mu.Lock()
	if !m.restarting {
		m.mu.Unlock()
		return
	}
	if _, tracked := m.expected[router]; tracked {
		m.expected[router] = true
	}
	all := len(m.expected) > 0
	for _, reached := range m.expected {
		if !reached {
			all = false
			break
		}
	}
	m.mu.Unlock()
	if all {
		m.exitRestart(grExitAdjacencies)
	}
}

// grNeighborFull bridges the engine's neighbor-reached-Full event (the AF-neutral onFull sink,
// bfd_client.go neighborEventSinkValue) into the restarter's RFC 3623 sec 2.2 trigger-1 exit:
// once every pre-restart adjacency is Full again the restarter exits early instead of waiting
// for the grace timer. Inert unless this engine is itself restarting (noteAdjacencyFull returns
// early). Nil-safe so a pre-config engine costs nothing.
func (e *engine) grNeighborFull(snap ospfneighbor.Snapshot) {
	if e.gr == nil {
		return
	}
	id, err := ospftypes.ParseRouterID(snap.RouterID)
	if err != nil {
		return
	}
	e.gr.noteAdjacencyFull(id)
}

// noteInconsistentLSA triggers the RFC 3623 sec 2.2 exit trigger 2: an LSA inconsistent with
// the pre-restart Router-LSA was received (e.g. a neighbor no longer lists the link to us).
//
// DEFERRED wiring (intentional): this trigger has no production caller. Reliably detecting a
// TRULY inconsistent received LSA means comparing each neighbor's re-originated Router-LSA
// against this router's pre-restart topology (did it drop the link back to us?). The generic
// LSDB content-change observer (onContentChange) fires on ANY change and cannot distinguish a
// benign unrelated update from a real inconsistency, so wiring it here would cause FALSE early
// exits during a healthy restart -- exactly the outcome RFC 3623 sec 2.2 warns against. Until a
// topology-diff heuristic is validated end-to-end (QEMU interop), the trigger stays a decision
// method: the adjacency-re-Full trigger (trigger 1, wired via grNeighborFull) and the
// grace-expiry timer (trigger 3) are the production backstops.
func (m *grManager) noteInconsistentLSA() {
	if m.inRestart() {
		m.exitRestart(grExitInconsistent)
	}
}

// graceExpired is the RFC 3623 sec 2.2 exit trigger 3: the grace period elapsed before all
// adjacencies were re-established, or before the restart it was prepared for took place. Fired
// by the grace timer armed as generation armed, and acts only while that timer is still the
// one in force.
func (m *grManager) graceExpired(armed uint64) { m.endRestart(grExitGraceExpiry, armed) }

// exitRestart runs the RFC 3623 sec 2.3 exit actions: clear the in-restart flag, re-originate
// self-LSAs (all areas; the OSPFv3 path reuses the preserved Interface-IDs / LSA-IDs), resume
// route install so SPF re-programs the FIB (the fib-kernel sweep refreshes the RTPROT_ZE
// routes instead of deleting them), flush the router's own Grace-LSAs, and clear the NVS fact.
func (m *grManager) exitRestart(reason string) { m.endRestart(reason, 0) }

// restartExit is what the actions that follow the end of a graceful state read of it.
type restartExit struct {
	interval uint16
	reason   uint8
	// prepared is set when the restart was only prepared: the engine that prepared it is
	// still the one running.
	prepared bool
}

// endRestart is exitRestart with the timer generation a grace expiry carries; 0 is the exit of
// a restart in force. A grace expiry also ends a restart that was prepared and did not take
// place: the same actions bring up to date the routes and labels the preparation froze.
//
// It waits for a preparation that is in progress. That one arms a new timer, so the expiry that
// waited for it then ends nothing.
func (m *grManager) endRestart(reason string, armed uint64) {
	m.transition.Lock()
	defer m.transition.Unlock()
	left, exited := m.leaveRestart(reason, armed)
	if !exited {
		return
	}
	if left.prepared {
		m.e.warnPreparedRestartLapsed(left.interval)
	}

	// Re-originate self-LSAs now that suppression is cleared (RFC 3623 sec 2.3).
	m.e.grSettleAdjacencies()
	// Flush the router's own Grace-LSAs at MaxAge (RFC 3623 sec 2.3).
	m.e.grOriginateGraceLSAs(left.interval, left.reason, true)
	// Resume route install: recompute SPF for every area so Apply (no longer suppressed)
	// re-programs the FIB and the fib-kernel sweep refreshes the retained routes.
	m.e.triggerAllSPF()
	// The Hellos of an unplanned restart that could not be announced wait no longer. RFC 3623
	// Section 5 orders the Grace-LSAs before them, and an ended restart sends none. They do not
	// wait for the write below, which can wait for the same disk as the boot count.
	m.e.startHeldInterfaces()
	// Clear the NVS fact so a later unrelated restart does not re-enter in-restart (R-10).
	m.clearFact()
}

// warnPreparedRestartLapsed logs at WARN that a prepared restart ended with its grace period of
// interval seconds, and queues the error event under the same code for the daemon's report bus
// (issueQueue). The raise only enqueues, because the caller holds transition.
func (e *engine) warnPreparedRestartLapsed(interval uint16) {
	family, show := e.grFamilyLabel(), "ze "+cmdShowGracefulRestart
	if family == interfaceFamilyIPv6 {
		show = "ze " + cmdShowIPv6GracefulRestart
	}
	issue := opererr.New("ospf: the graceful restart prepared on this router is canceled, because its grace period ended and no restart took place",
		"OSPF updates its routes and labels again, and its neighbors no longer wait for a restart; a daemon restart prepares a new graceful restart itself",
		show)
	reportErr := issueQueue.Load().RaiseError(codeOSPFGracefulRestartLapsed, family,
		issue.Problem(), issue.Fix(), preparedRestartLapsedRaiseFailed(e.log, family, issue.Fix()))
	e.log.LogAttrs(context.Background(), slog.LevelWarn, issue.Problem(),
		issue.LogAttrs(slog.String("code", codeOSPFGracefulRestartLapsed), slog.String("family", family),
			slog.Int("grace-seconds", int(interval)), issuequeue.Outcome(reportErr))...)
}

// leaveRestart clears the graceful state under m.mu and answers what endRestart's
// later actions read of it, and whether this call ended it. It snapshots those
// fields WHILE the lock is held: a concurrent configure() can rewrite m.cfg and
// enterRestart() can rewrite m.reason, so reading them after the unlock would be
// a data race. It releases m.mu by defer because it calls the metrics under it,
// and a neighbor reaching Full on the receive worker reaches it: a panic the
// ospf/receive boundary contains must not leave m.mu held.
func (m *grManager) leaveRestart(reason string, armed uint64) (restartExit, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// A stopped manager belongs to a torn-down engine: a grace timer whose callback began
	// before stop must not re-originate, flush or clear the restart fact for it.
	if m.stopped {
		return restartExit{}, false
	}
	// The grace timer in force ends a restart and a preparation alike, and every other
	// trigger is one of a restart in force.
	ends := m.restarting
	if armed != 0 {
		ends = armed == m.restartArmed
	}
	if !ends {
		return restartExit{}, false
	}
	left := m.clearRestartLocked()
	if !left.prepared {
		m.metrics.restarterExits.With(m.e.grFamilyLabel(), reason, m.e.metricInstance()).Inc()
	}
	return left, true
}

// clearRestartLocked ends the graceful state, in force or prepared, and answers what was in
// it. It keeps graceSent, because MinLSInterval runs on after the restart ended. Caller holds
// m.mu.
func (m *grManager) clearRestartLocked() restartExit {
	left := restartExit{interval: m.cfg.RestartInterval, reason: m.reason, prepared: !m.restarting}
	m.restarting = false
	m.gracefulStop = false
	m.disarmGraceLocked()
	inst := m.e.metricInstance()
	m.metrics.restarterActive.With(m.e.grFamilyLabel(), inst).Set(0)
	m.metrics.graceLSAs.With(m.e.grFamilyLabel(), "originated", inst).Set(0)
	return left
}

// discardRestart ends the graceful state, in force or prepared, of an engine whose
// configuration a reload removes, or whose Router ID it changes. The forwarding table is kept for
// a restart, and a removal is none: the teardown that follows then withdraws the routes and
// labels, the neighbors stop helping, and the same engine configured again later starts cold.
// Under another Router ID the engine starts over the same way, and the SPF run that its new LSAs
// arm brings the forwarding table up to date. It MUST run while the engine still has its
// interfaces, its Router ID and its context. A stopped manager discards too.
func (m *grManager) discardRestart() {
	if m == nil {
		return
	}
	m.transition.Lock()
	defer m.transition.Unlock()
	m.mu.Lock()
	if !m.restarting && !m.gracefulStop {
		m.mu.Unlock()
		return
	}
	left := m.clearRestartLocked()
	m.mu.Unlock()
	// RFC 3623 Section 2.3: "Any grace-LSAs that the router originated should be flushed."
	m.e.grOriginateGraceLSAs(left.interval, left.reason, true)
	m.clearFact()
}

// persistFact refuses a planned restart unless its fact is durably acknowledged.
func (m *grManager) persistFact(fact restartFact) error {
	if m.e.state == nil {
		return errors.New("ospf: persistent state client is unavailable")
	}
	ctx, cancel := context.WithTimeout(m.e.ctx, 5*time.Second)
	defer cancel()
	return writeRestartFact(ctx, m.e.state, m.e.grFactKey(), fact)
}

// clearFact reports a failure because the old restart fact may remain durable.
func (m *grManager) clearFact() {
	if m.e.state == nil {
		return
	}
	ctx, cancel := context.WithTimeout(m.e.ctx, 5*time.Second)
	defer cancel()
	if err := clearRestartFact(ctx, m.e.state, m.e.grFactKey()); err != nil {
		m.e.log.Error("ospf: clear graceful restart state failed", "error", err)
	}
}

// grOriginateGraceLSAs originates (or, when withdraw, MaxAge-flushes) one Grace-LSA per
// active non-passive named OSPF interface and returns one result per walked interface,
// including refused originations. IPv4 rides the ext-1 opaque link-store origination
// (Opaque Type 3 / ID 0); IPv6 rides the native link-scope origination (LS Type 0x000B,
// LS ID = Interface ID). This is the ONLY per-family fork in the restarter.
func (e *engine) grOriginateGraceLSAs(period uint16, reason uint8, withdraw bool) []graceOriginationResult {
	return e.grOriginateGraceLSAsOn(nil, period, reason, withdraw)
}

// announceLateInterfaces sends the Grace-LSA of an unplanned restart on the interfaces
// names, which could not sign one when the others sent theirs. It does nothing outside an
// unplanned restart. The caller starts the interfaces after it, and MUST NOT hold e.mu. It
// does not take m.transition, because endRestart reaches it with that lock held.
//
// RFC 3623 Section 5: "The grace-LSAs must be originated and be sent *before* the
// restarted router sends any OSPF Hello Packets."
func (m *grManager) announceLateInterfaces(names []string) {
	m.mu.Lock()
	restarting := m.restarting
	reason := m.reason
	left := graceSecondsLeft(m.graceEnd.Sub(m.now()))
	m.mu.Unlock()
	if !restarting {
		return
	}
	if reason != grUnplannedReason() {
		return
	}
	results := m.e.grOriginateGraceLSAsOn(names, left, reason, false)
	if countInstalledGraceLSAs(results) > 0 {
		m.mu.Lock()
		m.graceSent = m.now()
		m.mu.Unlock()
	}
	if !m.suppressInstall() {
		// The restart ended during the send, as in originateUnplannedGraceLSAs.
		//
		// RFC 3623 Section 2.3: "Any grace-LSAs that the router originated should be flushed."
		m.e.grOriginateGraceLSAsOn(names, left, reason, true)
	}
}

// grOriginateGraceLSAsOn is grOriginateGraceLSAs for the interfaces only, or for every
// interface when only is nil.
func (e *engine) grOriginateGraceLSAsOn(only []string, period uint16, reason uint8, withdraw bool) []graceOriginationResult {
	router := e.currentRouterID()
	if router == (ospftypes.RouterID{}) {
		return nil
	}
	var results []graceOriginationResult
	v6 := e.dispatch != nil && e.dispatch.codec.IsV6()
	topo := e.lsdbTopology()
	for i := range topo {
		info := &topo[i]
		if info.Passive || info.Name == "" {
			continue
		}
		if only != nil && !slices.Contains(only, info.Name) {
			continue
		}
		// Nothing can leave on an interface with no key that may sign. An LSA stored for it now
		// would hold back the one that announceLateInterfaces sends, for MinLSInterval.
		if !withdraw && e.auth.lacksSendKey(info.Name) {
			continue
		}
		var fullNeighbors []ospftypes.RouterID
		for _, nbr := range info.Neighbors {
			if nbr.State == ospflsdb.NeighborStateFull {
				fullNeighbors = append(fullNeighbors, nbr.RouterID)
			}
		}
		var (
			hdr ospfpacket.LSAHeader
			ok  bool
		)
		if v6 {
			hdr, ok = e.v6OriginateGraceLSA(router, info, uint32(period), reason, withdraw)
		} else {
			body := grV4Body(uint32(period), reason, info.Address, grSharedMedia(info.NetworkType))
			hdr, ok = e.lsdb.OriginateOpaque(ospflsdb.OpaqueOriginateInput{
				Router:     router,
				OpaqueType: ospfpacket.GraceOpaqueType,
				OpaqueID:   0,
				Scope:      ospftypes.LSTypeOpaqueLink,
				Area:       info.AreaID,
				Interface:  info.Name,
				Options:    ospftypes.OptionO,
				Body:       body,
				Withdraw:   withdraw,
			})
		}
		results = append(results, graceOriginationResult{
			Interface:     info.Name,
			Header:        hdr,
			Installed:     ok,
			FullNeighbors: fullNeighbors,
		})
	}
	return results
}

// currentRouterID returns the engine's configured Router ID under the engine lock.
func (e *engine) currentRouterID() ospftypes.RouterID {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.RouterID
}

// routerIDsToStrings / stringsToRouterIDs convert the expected-adjacency set to/from the NVS
// dotted-string form.
func routerIDsToStrings(ids []ospftypes.RouterID) []string {
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}

func stringsToRouterIDs(ss []string) []ospftypes.RouterID {
	out := make([]ospftypes.RouterID, 0, len(ss))
	for _, s := range ss {
		if id, err := ospftypes.ParseRouterID(s); err == nil {
			out = append(out, id)
		}
	}
	return out
}
