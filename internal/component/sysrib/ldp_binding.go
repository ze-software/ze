// Design: docs/architecture/rib/unified-locrib.md -- LDP label-binding decoration in sysrib.
// Related: fibimport.go -- fibChange evaluates per-path decoration on the single rendering path.
// Related: route_view_worker.go -- HandleEvent enqueues bindings and worker drains them.
// RFC: standards/rfc/short/rfc5036.md -- Section 3.5.7 (FEC-to-label binding next-hop match).
// RFC: standards/rfc/short/rfc3032.md -- Section 2.1 (Implicit NULL label 3 never on wire).

package sysrib

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// mplsImplicitNullLabel is the reserved Implicit NULL label value (3).
//
// RFC 3032 Section 2.1: "A value of 3 represents the \"Implicit NULL Label\".
// This is a label that an LSR may assign and distribute, but which never
// actually appears in the encapsulation."
const mplsImplicitNullLabel uint32 = 3

// imposedLabels answers the labels a path puts on a packet: the stack its
// protocol received, without Implicit NULL. A stack that is Implicit NULL alone
// answers nil, so the FIB forwards the packet as plain IP over the same next
// hop. Explicit NULL (0 for IPv4, 2 for IPv6) stays, because it does travel.
//
// RFC 3032 Section 2.1: "A value of 3 represents the \"Implicit NULL Label\".
// This is a label that an LSR may assign and distribute, but which never
// actually appears in the encapsulation."
//
// labels is the route's own storage, which `show rib` reads and the members of
// a group can share, so it is never written.
func imposedLabels(labels []uint32) []uint32 {
	if !slices.Contains(labels, mplsImplicitNullLabel) {
		return labels
	}
	var imposed []uint32
	for _, label := range labels {
		if label != mplsImplicitNullLabel {
			imposed = append(imposed, label)
		}
	}
	return imposed
}

const ldpBindingReloadFix = "ze request reload"

// ldpBinding holds one remote peer's label advertisement for a FEC prefix.
type ldpBinding struct {
	nextHops []netip.Addr
	label    uint32
}

// protocolLDPDecoratable reports whether unlabeled ordinary unicast paths from
// protocol may be decorated with a matching LDP label binding.
//
// Unknown protocols fail closed (false) so an unregistered protocol is never
// silently decorated with an MPLS label.
func protocolLDPDecoratable(protocol string) bool {
	id, ok := redistevents.ProtocolIDOf(protocol)
	if !ok {
		return false
	}
	decoratable, known := redistevents.LDPDecoratable(id)
	if !known {
		return false
	}
	return decoratable
}

// isOrdinaryUnicastRouteType reports whether rt represents an ordinary unicast
// forwarding route eligible for LDP label decoration (unset 0 or explicit
// Unicast), excluding discard actions.
func isOrdinaryUnicastRouteType(rt routetype.Type) bool {
	switch rt {
	case 0, routetype.Unicast:
		return true
	case routetype.Blackhole, routetype.Unreachable, routetype.Prohibit:
		return false
	default:
		// Route type is open at the forwarding boundary; unknown values are never decorated.
		return false
	}
}

// ldpBindingApplies reports whether an LDP binding can label the route key
// names. LDP runs in the default instance, so its bindings belong to the main
// table: a route of another table to the same prefix is another route.
func ldpBindingApplies(key prefixKey) bool {
	if key.table != networkinstance.DefaultTableID {
		return false
	}
	return key.family.SAFI == family.SAFIUnicast
}

// decorateLDPPath returns the single-label stack from a matching LDP peer
// binding for path and true when LDP decoration applies, or (nil, false) when
// path is already labeled, carries an SRv6 SID, has an invalid next hop, uses a
// non-LDP-decoratable protocol, names another table for its next hop, where a
// peer's address is not that peer, or has no matching binding.
//
// REQUIRES: the caller holds s.mu (read or write).
func (s *sysRIB) decorateLDPPath(prefix netip.Prefix, path forwardingPath) ([]uint32, bool) {
	if len(path.Labels) != 0 {
		return nil, false
	}
	if path.srv6SID.IsValid() {
		return nil, false
	}
	if !path.NextHop.IsValid() {
		return nil, false
	}
	if !protocolLDPDecoratable(path.protocol) {
		return nil, false
	}
	if path.NextHopTableID != 0 {
		return nil, false
	}
	label, ok := s.ldpLabelForNextHop(prefix, path.NextHop)
	if !ok {
		return nil, false
	}
	return []uint32{label}, true
}

// ldpLabelForNextHop returns the non-Implicit-NULL LDP label advertised for
// prefix by a peer whose nextHops contains nextHop. Multiple matching peers
// tie-break deterministically by lowest PeerID.
//
// RFC 5036 Section 3.5.7.1: "An LSR receiving a Label Mapping message from a
// downstream LSR for a Prefix SHOULD NOT use the label for forwarding unless
// its routing table contains an entry that exactly matches the FEC Element."
// RFC 5036 Section 3.5.7.1.4: apply a peer's binding only "when Rd is its next
// hop for the FEC".
// RFC 3032 Section 2.1: "A value of 3 represents the \"Implicit NULL Label\".
// This is a label that an LSR may assign and distribute, but which never
// actually appears in the encapsulation."
//
// REQUIRES: the caller holds s.mu (read or write).
func (s *sysRIB) ldpLabelForNextHop(prefix netip.Prefix, nextHop netip.Addr) (uint32, bool) {
	nextHop = unmapNextHop(nextHop)
	peers := s.ldpBindings[prefix]
	if len(peers) == 0 {
		return 0, false
	}
	var bestPeer string
	var bestLabel uint32
	found := false
	for peerID, binding := range peers {
		// RFC 3032 Section 2.1: Implicit NULL (3) never appears in the encapsulation.
		if binding.label == mplsImplicitNullLabel {
			continue
		}
		if binding.label > mplsfib.MaxLabel {
			continue
		}
		// RFC 5036 Section 3.5.7: use the binding only when the peer matches the route's next hop.
		if !slices.Contains(binding.nextHops, nextHop) {
			continue
		}
		if !found {
			bestPeer, bestLabel, found = peerID, binding.label, true
			continue
		}
		if peerID < bestPeer {
			bestPeer, bestLabel = peerID, binding.label
		}
	}
	return bestLabel, found
}

// applyLabelBindings mutates s.ldpBindings for every batch in batches, then
// re-evaluates each affected programmed prefix present in s.best (and any
// transitively dependent routes, such as VRF L3VPN routes resolving via table
// 254) through fibStateChange / cascadeRecompute, returning the resulting
// forwarding changes grouped by family.
//
// Safe for concurrent use. Caller MUST NOT hold s.mu.
func (s *sysRIB) applyLabelBindings(batches []mplsfib.LabelBindingBatch) map[family.Family][]outgoingChange {
	s.mu.Lock()
	defer s.mu.Unlock()

	affected := make(map[netip.Prefix]struct{})
	for i := range batches {
		for j := range batches[i].Bindings {
			s.applyOneLabelBindingLocked(&batches[i].Bindings[j], affected)
		}
	}
	if len(affected) == 0 {
		return nil
	}

	changesByFamily := make(map[family.Family][]outgoingChange)
	seen := make(map[prefixKey]bool, len(affected))
	for fec := range affected {
		key := prefixKey{table: networkinstance.DefaultTableID, family: familyForPrefix(fec), prefix: fec}
		seen[key] = true
		route := s.best[key]
		if route == nil {
			continue
		}
		if route.osInstalled {
			continue
		}
		if !s.fibPermitted(route.protocol) {
			continue
		}
		// An LDP binding only decorates a route Ze already programs; it never
		// resurrects a route withdrawn by a next-hop cascade or missing target.
		if !s.programmedByZe(key) {
			continue
		}
		if change := s.fibStateChange(key, route); change != nil {
			changesByFamily[key.family] = append(changesByFamily[key.family], *change)
		}
	}

	if r := s.resolvers.Load(); r != nil {
		var workList []prefixKey
		addDependents := func(hop trackedHop) {
			for _, dep := range r.dependents(hop) {
				depKey := prefixKey{table: dep.table, family: familyForPrefix(dep.prefix), prefix: dep.prefix}
				if !seen[depKey] {
					seen[depKey] = true
					workList = append(workList, depKey)
				}
			}
		}
		for fec := range affected {
			for _, hop := range r.covered(networkinstance.DefaultTableID, fec, nil) {
				addDependents(hop)
			}
		}
		for len(workList) > 0 {
			depKey := workList[0]
			workList = workList[1:]
			if change := s.cascadeRecompute(depKey); change != nil {
				changesByFamily[depKey.family] = append(changesByFamily[depKey.family], *change)
			}
			for _, hop := range r.covered(depKey.table, depKey.prefix, nil) {
				addDependents(hop)
			}
		}
	}

	return changesByFamily
}

// applyOneLabelBindingLocked updates s.ldpBindings for a single binding record
// and records every affected FEC prefix in affected.
//
// REQUIRES: the caller holds s.mu for writing.
func (s *sysRIB) applyOneLabelBindingLocked(b *mplsfib.LabelBinding, affected map[netip.Prefix]struct{}) {
	switch b.Action {
	case mplsfib.LabelBindingAdd:
		// RFC 3032 Section 2.1: Implicit NULL (3) never appears in the
		// encapsulation; treat an Implicit NULL add as withdrawing any prior
		// label binding from this peer for the FEC.
		if b.Label == mplsImplicitNullLabel {
			s.removePeerBindingLocked(b.FEC, b.PeerID, affected)
			return
		}
		if len(b.NextHops) == 0 {
			s.removePeerBindingLocked(b.FEC, b.PeerID, affected)
			return
		}
		peers := s.ldpBindings[b.FEC]
		if peers == nil {
			peers = make(map[string]ldpBinding)
			s.ldpBindings[b.FEC] = peers
		}
		peers[b.PeerID] = ldpBinding{
			nextHops: slices.Clone(b.NextHops),
			label:    b.Label,
		}
		affected[b.FEC] = struct{}{}
	case mplsfib.LabelBindingWithdraw:
		s.removePeerBindingLocked(b.FEC, b.PeerID, affected)
	case mplsfib.LabelBindingWithdrawPeer:
		for fec, peers := range s.ldpBindings {
			if _, exists := peers[b.PeerID]; !exists {
				continue
			}
			delete(peers, b.PeerID)
			if len(peers) == 0 {
				delete(s.ldpBindings, fec)
			}
			affected[fec] = struct{}{}
		}
	default:
		// Open boundary: validated on admission; ignore unknown actions defensively.
	}
}

func (s *sysRIB) removePeerBindingLocked(fec netip.Prefix, peerID string, affected map[netip.Prefix]struct{}) {
	peers := s.ldpBindings[fec]
	if _, exists := peers[peerID]; !exists {
		return
	}
	delete(peers, peerID)
	if len(peers) == 0 {
		delete(s.ldpBindings, fec)
	}
	affected[fec] = struct{}{}
}

func validateLabelBindingBatch(batch *mplsfib.LabelBindingBatch) error {
	for i := range batch.Bindings {
		b := &batch.Bindings[i]
		if !b.Action.Valid() {
			return routeViewRefusal("The MPLS label binding has an unknown action", "Only add, withdraw and withdraw-peer are accepted", ldpBindingReloadFix)
		}
		if b.PeerID == "" {
			return routeViewRefusal("The MPLS label binding has no peer identity", "Every label binding must identify the advertising peer", ldpBindingReloadFix)
		}
		switch b.Action {
		case mplsfib.LabelBindingAdd:
			if !b.FEC.IsValid() {
				return routeViewRefusal("The MPLS label binding has an invalid FEC prefix", "Every add binding requires a valid prefix", ldpBindingReloadFix)
			}
			if b.FEC != b.FEC.Masked() {
				return routeViewRefusal("The MPLS label binding FEC contains host bits", "A label binding FEC must be a masked prefix", ldpBindingReloadFix)
			}
			if b.Label > mplsfib.MaxLabel {
				return routeViewRefusal("The MPLS label binding label exceeds 20 bits", "MPLS labels must fit within 20 bits", ldpBindingReloadFix)
			}
		case mplsfib.LabelBindingWithdraw:
			if !b.FEC.IsValid() {
				return routeViewRefusal("The MPLS label binding withdrawal has an invalid FEC prefix", "Every withdraw binding requires a valid prefix", ldpBindingReloadFix)
			}
			if b.FEC != b.FEC.Masked() {
				return routeViewRefusal("The MPLS label binding withdrawal FEC contains host bits", "A label binding FEC must be a masked prefix", ldpBindingReloadFix)
			}
		case mplsfib.LabelBindingWithdrawPeer:
		default:
			// Action was validated by b.Action.Valid() above.
		}
	}
	return nil
}

func (client *routeViewClient) handleMPLSFIBEvent(envelope rpc.EventEnvelope) error {
	if envelope.Event != mplsfib.EventLabelBinding {
		return routeViewRefusal("The system RIB received an unknown MPLS FIB event", "Only MPLS label-binding events are subscribed", ldpBindingReloadFix)
	}
	var batch mplsfib.LabelBindingBatch
	if err := json.Unmarshal(envelope.Payload, &batch); err != nil {
		return err
	}
	if err := validateLabelBindingBatch(&batch); err != nil {
		return err
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.failure != nil {
		return client.failure
	}
	// Enqueue losslessly: subscribed label-binding events are never dropped on
	// queue overflow (docs/architecture/api/process-protocol.md, 2026-11-25).
	client.labelBindings = append(client.labelBindings, batch)
	select {
	case client.wake <- struct{}{}:
	default:
	}
	return nil
}

func (worker *routeViewWorker) applyLabelBindings(ctx context.Context) error {
	if worker.projection != nil {
		if !worker.projection.projection.Synchronized() {
			return nil
		}
	}
	worker.client.mu.Lock()
	hasBindings := len(worker.client.labelBindings) > 0
	worker.client.mu.Unlock()
	if !hasBindings {
		return nil
	}
	if worker.local != nil {
		if err := worker.applyLocal(ctx, worker.local.takeKeys(nil)); err != nil {
			return err
		}
	}
	worker.client.mu.Lock()
	pending := worker.client.labelBindings
	worker.client.labelBindings = nil
	worker.client.mu.Unlock()
	if len(pending) == 0 {
		return nil
	}
	batches := worker.client.rib.applyLabelBindings(pending)
	if len(batches) == 0 {
		return nil
	}
	if worker.pending != nil {
		for fam, entries := range batches {
			worker.collect(fam, entries)
		}
		return nil
	}
	return worker.publish(ctx, batches, 0)
}

func (worker *routeViewWorker) emitBindingReplayRequest(ctx context.Context) {
	payload, err := json.Marshal(mplsfib.BindingReplayRequest{ReplayID: replay.Broadcast})
	if err != nil {
		logger().Warn("sysrib: marshal mpls-fib binding-replay-request failed", "code", routeViewDoctorCode, "error", err)
		return
	}
	operation, cancel := worker.operation(ctx)
	defer cancel()
	if _, err := worker.client.plugin.EmitEvent(operation, mplsfib.Namespace, mplsfib.EventBindingReplayRequest, "", "", string(payload)); err != nil {
		if ctx.Err() != nil {
			return
		}
		if routeViewTransportStopped(err) {
			return
		}
		logger().Warn("sysrib: mpls-fib binding-replay-request emit failed", "code", routeViewDoctorCode, "error", err)
	}
}
