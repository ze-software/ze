// Design: docs/architecture/doctor-and-health-checks.md -- received routes the attribute tables have no room for
// RFC: standards/rfc/short/rfc4271.md -- Section 9, a refused replacement still withdraws the older route
// Overview: rib.go -- RIBManager, whose received routes these are
// Related: storage/familyrib.go -- RefusedForRoom, and the removal of the older route
// Related: doctor_runtime.go -- runtimeHealthDoctorCheck, which shows the findings

package rib

import (
	"cmp"
	"errors"
	"slices"
	"sync"
	"time"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refusedRouteInterval bounds the log and the report to one a minute for each
// peer, because a full table refuses route after route.
const refusedRouteInterval = time.Minute

// refusedRoute counts the routes of one peer that the tables refused, until the
// peer resets or leaves, because its routes are then received again.
type refusedRoute struct {
	peer       string
	routes     uint64
	reason     string // of the last one
	reportedAt time.Time
}

// refusedRoutes counts refused routes for each peer. It holds at most one entry
// for each peer that has routes in the RIB.
//
// Concurrency: safe for concurrent use. mu is a leaf mutex.
type refusedRoutes struct {
	mu    sync.Mutex
	peers map[string]*refusedRoute
}

// note counts one refused route. report is true when it is time to say so again.
func (t *refusedRoutes) note(peer string, err error, now time.Time) (counted refusedRoute, report bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.peers == nil {
		t.peers = make(map[string]*refusedRoute)
	}
	entry := t.peers[peer]
	if entry == nil {
		entry = &refusedRoute{peer: peer}
		t.peers[peer] = entry
		report = true
	}
	entry.routes++
	entry.reason = err.Error()
	if now.Sub(entry.reportedAt) >= refusedRouteInterval {
		report = true
	}
	if report {
		entry.reportedAt = now
	}
	return *entry, report
}

func (t *refusedRoutes) clearPeer(peer string) {
	t.mu.Lock()
	delete(t.peers, peer)
	t.mu.Unlock()
}

// snapshot answers with the counts, in the order of the peers.
func (t *refusedRoutes) snapshot() []refusedRoute {
	t.mu.Lock()
	out := make([]refusedRoute, 0, len(t.peers))
	for _, entry := range t.peers {
		out = append(out, *entry)
	}
	t.mu.Unlock()
	slices.SortFunc(out, func(a, b refusedRoute) int { return cmp.Compare(a.peer, b.peer) })
	return out
}

// refusedForRoom reports whether err says that the tables had no room for a route
// of peerRIB, and then counts and reports it. The older route is gone by then
// (storage.FamilyRIB.InsertAt), so the caller MUST NOT write the new message on
// what the store has, and MUST elect again as for a withdrawal. Any other error is
// a route that the UPDATE does not name rightly, and removes nothing.
func (r *RIBManager) refusedForRoom(peerRIB *storage.PeerRIB, fam family.Family, err error) bool {
	if !storage.RefusedForRoom(err) {
		return false
	}
	r.countRefusedRoute(peerRIB.MetricName())
	peer := peerRIB.PeerAddr()
	if !peerRIB.PeerAddress().IsValid() { // a peer of another protocol (storage.NewPeerRIB)
		r.noteInjectedRefused(peer, err)
		return true
	}
	entry, report := r.refusedRoutes.note(peer, err, time.Now())
	if report {
		r.reportRefusedRoutes(&entry, fam)
	}
	return true
}

// reportRefusedRoutes logs and reports what note counted.
func (r *RIBManager) reportRefusedRoutes(entry *refusedRoute, fam family.Family) {
	peer := entry.peer
	message := r.refusedRouteMessage(entry)
	fix := bgp.ResetPeerCommand(r.networkInstance, peer)
	reportErr := raiseTransientIssue(r.issues, codeDoctorBGPRIBTableFull, peer, message, fix)
	logger().Error(message, "code", codeDoctorBGPRIBTableFull, "fix", fix, "peer", peer, "family", fam.String(),
		issuequeue.Outcome(reportErr))
}

// noteInjectedRefused counts one refused route of a peer that another protocol
// reports, and reports it once a minute. peer is the key of that peer.
func (r *RIBManager) noteInjectedRefused(peer string, err error) {
	entry, report := r.refusedInjected.note(peer, err, time.Now())
	if !report {
		return
	}
	message := r.refusedInjectedMessage(&entry)
	reportErr := raiseTransientIssue(r.issues, codeDoctorBGPRIBTableFull, peer, message, fixShowMetricsPool)
	logger().Error(message, "code", codeDoctorBGPRIBTableFull, "fix", fixShowMetricsPool, "peer", peer,
		issuequeue.Outcome(reportErr))
}

// refusedInjectedMessage is refusedRouteMessage for a peer that Ze only monitors.
func (r *RIBManager) refusedInjectedMessage(entry *refusedRoute) string {
	var text textbuf.Buffer
	return text.Str("The BGP RIB is full and did not store ").Uint(entry.routes).
		Str(" of the routes that are reported for the monitored peer ").Str(bgp.PeerInInstance(r.networkInstance, entry.peer)).
		Str(" (").Str(entry.reason).Str("). `show rib` does not show them, nor the older ones that they replace. ").
		Str("See which table is full, and reduce the routes that Ze holds. The routes come back when the monitored router ").
		Str("sends them again, which it does on a new session with Ze.").String()
}

// refusedInjectedDiagnostics returns one doctor finding for each monitored peer
// whose routes the tables refused.
func (r *RIBManager) refusedInjectedDiagnostics() []rpc.DoctorCheckDiagnostic {
	entries := r.refusedInjected.snapshot()
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(entries))
	for i := range entries {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPRIBTableFull,
			Severity: doctorSeverityError,
			Message:  r.refusedInjectedMessage(&entries[i]),
			Fix:      fixShowMetricsPool,
		})
	}
	return findings
}

// refuseRoute removes the older route of one that the tables have no room for
// before it reached the store, and counts it. key is the NLRI the store has it
// under.
//
// RFC 4271 Section 9: "the new route SHALL replace the older route in the
// Adj-RIB-In, thus implicitly withdrawing the older route from service."
func (r *RIBManager) refuseRoute(peerRIB *storage.PeerRIB, fam family.Family, key []byte, err error) {
	peerRIB.Remove(fam, key)
	r.refusedForRoom(peerRIB, fam, err)
}

// refuseSection is refuseRoute for every route of one NLRI section, whose shared
// attributes the tables have no room for. whole is false when the section does not
// split into routes to its end, so that a route can be missing from it.
func (r *RIBManager) refuseSection(peerRIB *storage.PeerRIB, fam family.Family, nlriBytes []byte, addPath bool, refused error) (whole bool) {
	routes, err := nlrisplit.Split(fam, nlriBytes, addPath)
	whole = err == nil
	if err != nil {
		r.noteNLRISplitFailure(peerRIB.PeerAddr(), fam, nlriOpAnnounce, err, len(routes))
	}
	for _, route := range routes {
		key := route
		if fam.SAFI == family.SAFIMPLSLabel {
			_, prefix, err := nlrisplit.ExtractLabels(route, addPath)
			if err != nil {
				continue // it names no route, so it replaces none
			}
			key = prefix
		}
		r.refuseRoute(peerRIB, fam, key, refused)
	}
	return whole
}

// derivedRefusals bounds the log of reportDerivedRefused to one line a minute for
// each network instance and kind of route.
var derivedRefusals refusedRoutes

// The routes that bgp-rib makes from another one, as reportDerivedRefused names them.
const (
	derivedLeak       = "leaked into network instance"
	derivedVPN        = "exported as a VPN route from network instance"
	derivedToCustomer = "sent to the customer peers of network instance"
)

// reportDerivedRefused is reportDerivedRefused for a route of the VRF vrfName.
func (ctrl *l3vpnPEController) reportDerivedRefused(derived, vrfName string, fam family.Family, prefix string, err error) {
	var issues *issuequeue.Queue
	if ctrl.rp != nil {
		issues = ctrl.rp.issues
	}
	reportDerivedRefused(issues, vrfName, derived, fam, prefix, err)
}

// errDerivedReference stands for the reason of a route that could not be copied,
// because storage.RouteEntry.Clone does not say it.
var errDerivedReference = errors.New("the attributes of the route it is made from have no room for one more reference")

// reportDerivedRefused counts one route that bgp-rib makes from another one and has
// no room for, and reports it once a minute. derived says what the route is for the
// network instance. The caller MUST have withdrawn the older route by then: it
// names attributes that the route it was made from no longer has.
func reportDerivedRefused(issues *issuequeue.Queue, instance, derived string, fam family.Family, prefix string, err error) {
	var subject textbuf.Buffer
	entry, report := derivedRefusals.note(subject.Str(derived).Byte(' ').Str(instance).String(), err, time.Now())
	if !report {
		return
	}
	var text textbuf.Buffer
	message := text.Str("The BGP RIB is full and could not make the route ").Str(prefix).Str(" (").Str(fam.String()).
		Str(") that is ").Str(entry.peer).Str(" (").Str(entry.reason).Str("). The older route is withdrawn. Routes of this kind that were not made: ").
		Uint(entry.routes).Str(". Ze makes the route when the one that it comes from changes. ").
		Str("See which table is full, and reduce the routes that Ze holds.").String()
	reportErr := raiseTransientIssue(issues, codeDoctorBGPRIBTableFull, entry.peer, message, fixShowMetricsPool)
	logger().Error(message, "code", codeDoctorBGPRIBTableFull, "fix", fixShowMetricsPool, "network-instance", instance,
		"family", fam.String(), "prefix", prefix, issuequeue.Outcome(reportErr))
}

// errInjectedRouteNotStored answers `request bgp rib inject` for a route that the
// RIB did not store.
func errInjectedRouteNotStored(prefix string, err error) error {
	var problem textbuf.Buffer
	problem.Str("the route ").Str(prefix).Str(" was not injected: ").Err(err)
	if storage.RefusedForRoom(err) {
		return opererr.New(problem.String(),
			"The BGP RIB has no room for its attributes, and an older route that it replaces was removed",
			fixShowMetricsPool)
	}
	return opererr.New(problem.String(), "The BGP RIB stores no route that it cannot read", fixShowErrors)
}

// fixShowMetricsPool is what an operator runs to see which table is full.
const fixShowMetricsPool = "ze show metrics pool"

// refusedRouteMessage says what was refused, and what it costs.
func (r *RIBManager) refusedRouteMessage(entry *refusedRoute) string {
	var text textbuf.Buffer
	text.Str("The BGP RIB is full and did not store ").Uint(entry.routes)
	if entry.routes == 1 {
		text.Str(" route")
	} else {
		text.Str(" routes")
	}
	return text.Str(" of peer ").Str(bgp.PeerInInstance(r.networkInstance, entry.peer)).
		Str(" (").Str(entry.reason).Str("). Ze does not use these routes, and removed the older ones that they replace. ").
		Str("Make the peer send fewer routes, then reset its session so that it sends them again.").String()
}

// refusedRouteDiagnostics returns one doctor finding for each peer whose routes
// the tables refused.
func (r *RIBManager) refusedRouteDiagnostics() []rpc.DoctorCheckDiagnostic {
	entries := r.refusedRoutes.snapshot()
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(entries))
	for i := range entries {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPRIBTableFull,
			Severity: doctorSeverityError,
			Message:  r.refusedRouteMessage(&entries[i]),
			Fix:      bgp.ResetPeerCommand(r.networkInstance, entries[i].peer),
		})
	}
	return findings
}
