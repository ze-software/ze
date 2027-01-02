// Design: docs/architecture/plugin/rib-storage-design.md -- best-path candidate eligibility
// RFC: standards/rfc/short/rfc4271.md -- a route with this speaker as its next hop is not installed (Section 5.1.3)
// RFC: standards/rfc/short/rfc7611.md -- an own route does not enter its source VRF (Section 2.1)
// Related: rib.go -- peerMetadata.LocalAddress, where the address of a session arrives
// Related: ../../reactor/local_addresses.go -- announceLocalAddresses, where the interface addresses come from
// Related: rib_aigp.go -- runAIGPSelection, which elects again when the addresses changed
// Related: rib_commands.go -- gatherCandidatesLocked, the one caller of the test below
// Related: rib_bestchange.go -- entryNextHopAddr, which reads the address a route names
package rib

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// parseLocalAddr turns the local address an event states into a typed address.
// An empty or unparseable value yields the zero Addr, which names no address
// rather than a wrong one: isSelfNextHop then matches nothing for that session,
// which is what "this event did not say" must mean.
func parseLocalAddr(s string) netip.Addr {
	if s == "" {
		return netip.Addr{}
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}

// refreshSelfNextHopsLocked rebuilds the set of addresses this speaker answers
// to as a next hop, from the interface addresses of this instance and the local
// end of every session peerMeta holds.
//
// Both inputs are needed. The reactor reports the interface addresses, and a
// session can have a local address that is on no interface of its instance. Before
// the first report the sessions are all that is known.
//
// Caller MUST hold r.peerMu for writing. Called from every site that writes or
// deletes a peerMeta entry, and when the reactor reports the addresses, because
// those are exactly the moments the answer can change.
//
// The slice is published whole rather than mutated in place, so a reader holding
// the previous pointer keeps a consistent set for the duration of its scan.
// Cold path: once per session state or address change, never per route.
func (r *RIBManager) refreshSelfNextHopsLocked() {
	self := slices.Clone(r.routerAddresses)
	for _, meta := range r.peerMeta {
		if meta == nil || !meta.LocalAddress.IsValid() {
			continue
		}
		self = append(self, meta.LocalAddress.Unmap())
	}
	slices.SortFunc(self, netip.Addr.Compare) // isSelfNextHop searches it by halves.
	self = slices.Compact(self)
	r.selfNextHops.Store(&self)
}

// logSelfNextHops writes one warning for each path that became excluded because its
// next hop is an address of this router. excluded is what
// unresolvedNextHopTracker.reconcileRoute returned, so a path that stays excluded is
// not logged again: one changed address elects every stored route.
//
// RFC 4271 Section 6.3: "the error SHOULD be logged, and the route SHOULD be ignored"
// A guard that drops a route in silence is how "routes vanish sometimes" gets
// reported instead of the cause.
func logSelfNextHops(fam family.Family, excluded []unresolvedCandidate) {
	for i := range excluded {
		logger().Warn("route excluded from best-path: its next hop is this speaker's own address",
			"code", codeDoctorBGPNextHopSelfExcluded,
			"peer", excluded[i].peerAddr,
			"prefix", excluded[i].displayPrefix,
			"family", fam.String(),
			"next-hop", excluded[i].nextHop,
			"rfc", "RFC 4271 Section 5.1.3",
			"action", "route not installed; another path to this prefix is used if one exists",
			"fix", fixShowBGPRIB)
	}
}

// isSelfNextHop reports whether addr is one of this speaker's own addresses.
//
// RFC 4271 Section 6.3 defines the address this asks about: "It MUST NOT be the
// IP address of the receiving speaker." A route naming one tells this speaker to
// forward through itself. Any address of this router is meant, on an interface no
// session uses too.
//
// It is also how an own route without an ORIGINATOR_ID of ours stays out of its
// VRF. The Route Distinguisher alone does not show that a route is ours, because
// another PE can use the same one.
// RFC 7611 Section 2.1: "A route MUST NOT ever be accepted back into its source VRF, even if it carries one or more RTs that match that VRF."
//
// An empty set answers false, and that is deliberate rather than a fail-open: the
// set is empty only while no session has reported its local end and the reactor
// has not reported the interface addresses. It reports them before the first peer
// starts, so no peer has sent a route then. A later report elects the stored
// routes again (setRouterAddresses).
//
// Allocation-free: a binary search over a sorted slice that holds one entry per
// distinct address.
// It takes the set the caller has already loaded rather than loading it, so a
// scan over many candidates judges them all against the same set
// (gatherCandidatesLocked, rib_commands.go).
func isSelfNextHop(self *[]netip.Addr, addr netip.Addr) bool {
	if self == nil || len(*self) == 0 || !addr.IsValid() {
		return false
	}
	_, found := slices.BinarySearchFunc(*self, addr.Unmap(), netip.Addr.Compare)
	return found
}

// setRouterAddresses takes the interface addresses of this instance, and owes an
// election to the stored routes when the set of own next hops changed: an address
// that arrived excludes the routes that name it, and one that left gives them back.
//
// The election runs on the worker that a routing change wakes too, and not here. It
// covers every stored route, and the daemon gives each delivery to a forked RIB a
// limited time. A route received from now on is judged with the new set at once.
//
// Only the routes that the peers of this instance sent are judged with this set. A
// candidate that came from another instance was elected there with the set of that
// one (gatherLeakedCandidatesLocked, gatherVPNImportedCandidatesLocked).
func (r *RIBManager) setRouterAddresses(addrs []netip.Addr) {
	r.peerMu.Lock()
	var before []netip.Addr
	if held := r.selfNextHops.Load(); held != nil {
		before = *held
	}
	r.routerAddresses = addrs
	r.refreshSelfNextHopsLocked()
	changed := !slices.Equal(before, *r.selfNextHops.Load())
	r.peerMu.Unlock()
	if !changed {
		return
	}
	if remote := r.forkRIB; remote != nil {
		remote.mu.Lock()
		remote.retryOwed = true
		remote.mu.Unlock()
		return
	}
	select {
	case r.selfNextHopsMoved <- struct{}{}:
	default: // A wake is pending, and its election reads the set stored above.
	}
}

// handleLocalAddresses reads one bgp:local-addresses event, in which the reactor
// states every interface address of each network instance. handled is false for any
// other event. A refused event changes nothing.
//
// An instance with no row keeps its last list: the reactor could not read its
// addresses, or a reload has the instance removed for a moment. A refused reload
// puts it back and sends nothing. So the map holds each instance that ever ran BGP
// in the life of this process.
func (rp *ribPlugin) handleLocalAddresses(jsonStr string) (handled bool, err error) {
	if !strings.Contains(jsonStr, bgpevents.EventLocalAddresses) {
		return false, nil
	}
	envelope, err := rpc.ParseEventEnvelope(jsonStr)
	if err != nil {
		return false, nil //nolint:nilerr // an event with no envelope is not this one, and the caller parses it
	}
	if envelope.Namespace != bgpevents.Namespace {
		return false, nil
	}
	if envelope.Event != bgpevents.EventLocalAddresses {
		return false, nil
	}
	var event bgpevents.LocalAddresses
	if err := json.Unmarshal(envelope.Payload, &event); err != nil {
		return true, fmt.Errorf("decode local-addresses: %w", err)
	}
	rp.localAddressMu.Lock()
	if rp.localAddresses == nil {
		rp.localAddresses = make(map[string][]netip.Addr, len(event.Instances))
	}
	for _, row := range event.Instances {
		for i := range row.Addresses {
			row.Addresses[i] = row.Addresses[i].Unmap()
		}
		rp.localAddresses[normalizeInstanceName(row.NetworkInstance)] = row.Addresses
	}
	rp.localAddressMu.Unlock()
	for _, mgr := range rp.allRIBs() {
		rp.applyLocalAddresses(mgr)
	}
	return true, nil
}

// applyLocalAddresses gives mgr the addresses last stated for its instance. A RIB
// that a reload creates MUST be in rp.ribs before this is called for it: an event
// that arrives meanwhile then reaches it here or through handleLocalAddresses.
func (rp *ribPlugin) applyLocalAddresses(mgr *RIBManager) {
	rp.localAddressMu.Lock()
	defer rp.localAddressMu.Unlock()
	mgr.setRouterAddresses(rp.localAddresses[mgr.networkInstance])
}
