// Design: docs/architecture/core-design.md -- selection, and the FIB write that follows it
// Overview: sysrib.go -- recomputeForwarding and cascadeRecompute, the two producers this gates
// Related: route_view_worker_operations.go -- configure, which installs the permission set and flushes its sweep
// Related: ../../core/redistevents/registry.go -- ProtocolNames, the vocabulary
//
// Which protocols reach the FIB. `rib { fib-withhold [ bgp isis ] }` names the
// protocols Ze does not program. Selection is untouched: a withheld protocol
// still competes for a prefix on administrative distance and still wins it, and
// the winner stays in the system RIB, on the plugin bus, and available to
// redistribution. Only the write to the kernel, to VPP or to a P4 switch is
// declined.

package sysrib

import (
	"encoding/json"
	"fmt"
	"math"
	"net/netip"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// fibWithholdLeaf is the leaf-list under `rib` that names the protocols whose
// routes are not written. The name carries the polarity: a list called
// fib-import would not say whether the names in it are the permitted set or the
// excluded one.
const fibWithholdLeaf = "fib-withhold"

// parseFIBImportConfig returns, for every REGISTERED protocol, whether its
// routes are written to the FIB.
//
// The map is COMPLETE over redistevents.ProtocolNames() whether or not the
// operator wrote the leaf, and that is the point of it. The default is then a
// named branch rather than a map miss, so a reader never decides what an absent
// key means, and a protocol nobody named is permitted because the map SAYS so.
// A config that names nothing programs everything, which is what a router
// without this setting does.
//
// A withheld name that nothing registered is not an error here. The config walk
// refuses it first (the `registered-protocol` validator,
// internal/component/config/validators.go), and a name that arrives despite
// that names no protocol, so no route can carry it.
func parseFIBImportConfig(jsonData string) (map[string]bool, error) {
	var tree map[string]any
	if err := json.Unmarshal([]byte(jsonData), &tree); err != nil {
		return nil, fmt.Errorf("unmarshal sysrib config: %w", err)
	}

	withheld := map[string]bool{}
	if section := configvalue.Section(configRootRIB, tree); section != nil {
		for _, name := range configvalue.LeafList(section[fibWithholdLeaf]) {
			withheld[name] = true
		}
	}

	names := redistevents.ProtocolNames()
	permit := make(map[string]bool, len(names))
	for _, name := range names {
		permit[name] = !withheld[name]
	}
	return permit, nil
}

// fibPermits reports whether a permission set writes this protocol's routes to
// the FIB. It is the one reading of the map, so the sweep that compares two
// sets and the read the arbitration takes cannot answer differently.
//
// A protocol the set does not hold is PERMITTED. fibPermitted, the caller that
// speaks for the running configuration, says why.
func fibPermits(permit map[string]bool, protocol string) bool {
	permitted, declared := permit[protocol]
	return !declared || permitted
}

// fibPermitted reports whether this protocol's routes are written to the FIB.
//
// A protocol the permission set does not hold is PERMITTED, and the name is
// spoken once. Two states reach that branch: a route arriving before the first
// permission set is installed, and a protocol that registered after it. Reading
// either as "do not program" would blackhole every route the protocol carries,
// which is far worse than programming a route the operator meant to withhold
// and never said so about. This is the direction redistevents.OSInstalled
// documents for the same hazard, decided at the call site rather than in the
// registry (ai/rules/principles.md).
//
// Safe for concurrent use. The caller MUST NOT hold fibMu.
func (s *sysRIB) fibPermitted(protocol string) bool {
	s.fibMu.Lock()
	defer s.fibMu.Unlock()

	if _, declared := s.fibPermit[protocol]; declared {
		return fibPermits(s.fibPermit, protocol)
	}

	if !s.fibSpoken[protocol] {
		s.fibSpoken[protocol] = true
		reason := "the protocol registered after the configuration was read"
		if len(s.fibPermit) == 0 {
			reason = "a route arrived before the FIB import configuration"
		}
		logger().Warn("sysrib: no FIB import declaration for this protocol, programming its routes",
			"protocol", protocol, "reason", reason)
	}
	return true
}

// recordWithheldWinner records a winner whose protocol the operator withholds
// from the FIB, and answers with the change that leaves the forwarding table
// holding nothing for the prefix.
//
// The winner enters the system RIB exactly as any other, because withholding
// decides what is PROGRAMMED and never what is SELECTED: `show rib` reports the
// prefix, the plugin bus carries it, and redistribution can offer it onward.
//
// When Ze HAD programmed the prefix for a previous winner, that entry is now
// stale -- the RIB says this prefix belongs to a protocol Ze does not program,
// while the kernel still forwards on the path it beat -- so it is WITHDRAWN.
// Silence would leave the router forwarding on a route it no longer selects.
//
// REQUIRES: the caller holds s.mu for writing.
func (s *sysRIB) recordWithheldWinner(key prefixKey, prev, winner *protocolRoute, protocols map[string]*protocolRoute) *outgoingChange {
	hadZeRoute := s.programmedByZe(key)
	s.best[key] = winner
	s.lastECMP[key] = ecmpPaths(finishECMP(s.ecmpCollect(protocols, winner), programmedTarget))

	// The next-hop is tracked for a route Ze programs, so the resolver can tell
	// it when the path to that next-hop changes. Nothing is programmed here, so
	// the previous winner's tracking is released and the withheld winner's is
	// never taken. recomputeForwarding takes it again when a permitted protocol wins
	// the prefix back, whether or not the next-hop changed.
	if prev != nil {
		s.untrackNextHops(key, prev)
	}

	if !hadZeRoute {
		return nil
	}
	s.forgetInstall(key)
	logger().Info("sysrib: withdrawing the route Ze programmed, the prefix is held by a withheld protocol now",
		"prefix", key.prefix, "protocol", winner.protocol)
	return withdrawal(key)
}

// trackNextHops asks the resolver to re-evaluate this prefix when the path to
// the route's next-hop changes. It is taken for a route Ze MEANS to program,
// and only those: cascadeChanges drives off the tracking table, so an entry for
// a prefix Ze declined would re-evaluate one the kernel does not hold.
//
// Meaning to program is wider than programming. A prefix whose next-hop or
// whose SRv6 SID does not resolve is tracked with nothing installed, which is
// what brings it back when the resolution returns. The paths that DECLINE the
// prefix release it instead: recordWithheldWinner, recordOSInstalledWinner, and
// recomputeForwarding for a winner the kernel retained (retainedByKernel).
//
// The pair MUST balance. Every path that takes a prefix on calls this, and
// every path that gives it up calls untrackNextHops.
func (s *sysRIB) trackNextHops(key prefixKey, route *protocolRoute) {
	r := s.resolvers.Load()
	if r == nil {
		return
	}
	dependent := nhDependent{table: key.table, prefix: key.prefix}
	if route.nextHop.IsValid() && !route.nextHopOnLink {
		r.track(trackedHop{table: gatewayTable(key.table, route.nextHopTable), addr: route.nextHop}, dependent)
	}
	for index, member := range route.ecmpNextHops {
		if !s.fibPermitted(siblingProtocol(route, index)) {
			continue
		}
		if member.Addr.IsValid() && !member.OnLink {
			r.track(trackedHop{table: gatewayTable(key.table, siblingNextHopTable(route, index)), addr: member.Addr}, dependent)
		}
		if route.ecmpMetadata != nil {
			if sid := route.ecmpMetadata[index].sid; sid.IsValid() {
				r.track(serviceSIDHop(sid), dependent)
			}
		}
	}
	if route.srv6SID.IsValid() {
		r.track(serviceSIDHop(route.srv6SID), dependent)
	}
}

// serviceSIDHop is the next hop a Service SID is tracked as. A SID is resolved
// in the main table for a route of any table (srv6SIDResolvable).
func serviceSIDHop(sid netip.Addr) trackedHop {
	return trackedHop{table: networkinstance.DefaultTableID, addr: sid}
}

// untrackNextHops releases what trackNextHops took. It MUST be called by every
// path that stops programming a prefix, or the resolver walks the prefix on
// every cascade and `show rib next-hop` reports a dependency Ze does not hold.
func (s *sysRIB) untrackNextHops(key prefixKey, route *protocolRoute) {
	r := s.resolvers.Load()
	if r == nil {
		return
	}
	dependent := nhDependent{table: key.table, prefix: key.prefix}
	if route.nextHop.IsValid() && !route.nextHopOnLink {
		r.untrack(trackedHop{table: gatewayTable(key.table, route.nextHopTable), addr: route.nextHop}, dependent)
	}
	for index, member := range route.ecmpNextHops {
		if !member.Addr.IsValid() {
			continue
		}
		if member.OnLink {
			continue
		}
		r.untrack(trackedHop{table: gatewayTable(key.table, siblingNextHopTable(route, index)), addr: member.Addr}, dependent)
	}
	for _, metadata := range route.ecmpMetadata {
		if metadata.sid.IsValid() {
			r.untrack(serviceSIDHop(metadata.sid), dependent)
		}
	}
	if route.srv6SID.IsValid() {
		r.untrack(serviceSIDHop(route.srv6SID), dependent)
	}
}

// untrackNextHopGroup releases every dependency before changing a group's
// membership. The prior winner may already have left routes during an upsert.
func (s *sysRIB) untrackNextHopGroup(key prefixKey) {
	if previous := s.best[key]; previous != nil {
		s.untrackNextHops(key, previous)
	}
	for _, route := range s.routes[key] {
		if route != s.best[key] {
			s.untrackNextHops(key, route)
		}
	}
}

// trackNextHopGroup watches every eligible member, including currently
// unreachable members, so a covering route can restore them without an UPDATE.
// It MUST follow untrackNextHopGroup after a route or permission change.
func (s *sysRIB) trackNextHopGroup(key prefixKey) {
	winner := s.best[key]
	if winner == nil {
		return
	}
	if winner.osInstalled {
		return
	}
	if !s.fibPermitted(winner.protocol) {
		return
	}
	if s.retainedByKernel(key, winner) {
		return
	}
	s.trackNextHops(key, winner)
	for _, route := range s.routes[key] {
		if route == winner {
			continue
		}
		if route.priority != winner.priority {
			continue
		}
		if route.metric != winner.metric {
			continue
		}
		if !s.fibPermitted(route.protocol) {
			continue
		}
		s.trackNextHops(key, route)
	}
}

// fibChange renders the change that programs a prefix: what the PREFIX owns,
// from the route that won it, and what the PATH owns, from the next-hop that
// carries the traffic (ecmp.go, forwardingPath). The two come from one route
// for an ordinary entry, and they part when the winner's gateway resolves to
// nothing and an equal-cost member is promoted to carry the prefix.
//
// The split is the whole point of taking a forwardingPath rather than the
// fields. A field added to BestChangeEntry is added on one side or the other
// here, so a promotion carries it without a second decision, and the two
// fields a promotion used to override by name are no longer a list anybody has
// to keep (plan/journal/helper-bypassed-by-an-open-coded-copy.md).
//
// The action is Add, because fibEntry is the one caller and it answers what the
// FIB owes rather than what Ze already holds. A caller that knows Ze holds an
// install for the prefix overwrites the action with Update, which is the one
// thing neither function can see.
//
// The order below is the contract. LDP decorates path and every member first, and
// it leaves a path whose own protocol received Implicit NULL alone, because that
// path is labeled already. Implicit NULL is dropped next (imposedLabels), here
// and not in the producer, so the Loc-RIB and `show rib` keep the label that was
// received. withoutPrimary then compares the labels the FIB is sent, and
// finishECMP bounds the group last. group MUST be sorted (sortECMP) and the
// caller's own: its storage is reused.
//
// REQUIRES: the caller holds s.mu (read or write).
func (s *sysRIB) fibChange(key prefixKey, route *protocolRoute, path forwardingPath, group []forwardingPath) outgoingChange {
	// RFC 4659 Section 3.2.1.2, Section 4: unmap ::ffff:a.b.c.d so even an
	// unresolved or un-resolved forwarding output carries an unambiguous IPv4
	// target rather than failing routeViewValidateOutputTarget.
	path.NextHop = unmapNextHop(path.NextHop)
	unmappedGroup := false
	for i := range group {
		if group[i].NextHop.Is4In6() {
			group[i].NextHop = group[i].NextHop.Unmap()
			unmappedGroup = true
		}
	}
	if unmappedGroup {
		sortECMP(group)
	}
	if ldpBindingApplies(key) {
		if isOrdinaryUnicastRouteType(route.routeType) {
			if decorated, ok := s.decorateLDPPath(key.prefix, path); ok {
				path.Labels = decorated
			}
			for i := range group {
				if decorated, ok := s.decorateLDPPath(key.prefix, group[i]); ok {
					group[i].Labels = decorated
				}
			}
		}
	}
	// RFC 3032 Section 2.1: Implicit NULL (3) never appears in the encapsulation.
	path.Labels = imposedLabels(path.Labels)
	for i := range group {
		group[i].Labels = imposedLabels(group[i].Labels)
	}
	group = finishECMP(withoutPrimary(key.family, &path, group), programmedTarget)
	return outgoingChange{
		Action:    routeaction.Add,
		Prefix:    key.prefix,
		NextHop:   path.NextHop,
		Interface: path.Interface,
		OnLink:    path.OnLink,
		Weight:    path.Weight,
		Labels:    path.Labels,
		PathMTU:   route.pathMTU,
		SRv6SID:   path.srv6SID,
		Protocol:  route.protocol,
		RouteType: route.routeType,
		Distance:  routeDistance(route.priority),
		Metric:    route.metric,
		TableID:   key.table,
		ECMPPaths: ecmpPaths(group),

		NextHopTableID: path.NextHopTableID,

		// The fast-reroute alternate is the PREFIX's: the winner's protocol
		// computed a loop-free alternate for this prefix, and it stays one
		// whichever equal-cost path carries the primary traffic.
		Backup: backupPaths(route),
	}
}

func routeDistance(priority int) uint8 {
	if priority <= 0 {
		return 0
	}
	if priority > math.MaxUint8 {
		return math.MaxUint8
	}
	return uint8(priority)
}

// applyFIBImport installs a new permission set and answers with the changes the
// switch owes, grouped by family: a withdraw for each prefix Ze programs and
// the new set withholds, an add for each prefix it newly permits, and an update
// for each programmed prefix whose multipath group lost or gained a member.
//
// The sweep is what makes the setting take effect NOW. Without it a withheld
// protocol keeps every route it had already programmed until the protocol
// happens to send an update for that prefix, so the operator's change appears
// to do nothing on a converged router, which is the state a converged router is
// usually in.
//
// What decides is the PERMISSION that CHANGED, never the FIB state on its own.
// A prefix Ze does not program is absent for four reasons and this setting is
// only one of them: the OS owns the entry, the next-hop stopped resolving, the
// kernel retained the route of the previous run, or the operator withholds the
// protocol. Acting on absence alone would program the first three here, and the
// worker's configure runs this sweep on every configuration it applies, so an
// edit elsewhere in `rib` would put an unreachable route back.
//
// The group is swept as well as the winner, because a member is programmed
// exactly as the winner is. Withholding a protocol that holds no prefix of its
// own still takes its gateway out of every group it shares.
//
// Caller MUST NOT hold s.mu.
func (s *sysRIB) applyFIBImport(permit map[string]bool) map[family.Family][]outgoingChange {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.fibMu.Lock()
	previous := s.fibPermit
	s.fibPermit = permit
	// A protocol reported as undeclared against the previous set may be
	// declared by this one, and the operator is owed the line if it is not.
	clear(s.fibSpoken)
	s.fibMu.Unlock()

	changesByFamily := make(map[family.Family][]outgoingChange)
	for key, route := range s.best {
		s.untrackNextHopGroup(key)
		s.trackNextHopGroup(key)
		if !s.fibPermitted(route.protocol) {
			// The tracking goes whether or not the prefix is programmed. It is
			// taken for a route Ze MEANS to program, and a prefix waiting on a
			// next-hop or an SRv6 SID that does not resolve holds it with
			// nothing installed (sysrib.go, recomputeForwarding).
			s.untrackNextHops(key, route)
			delete(s.lastECMP, key)
			if !s.programmedByZe(key) {
				continue
			}
			s.forgetInstall(key)
			changesByFamily[key.family] = append(changesByFamily[key.family], *withdrawal(key))
			continue
		}

		if fibPermits(previous, route.protocol) {
			// The winner kept its permission, so the prefix owes a change only
			// where a MEMBER of its group gained or lost one.
			if !s.groupPermissionChanged(key, route, previous) {
				continue
			}
		} else {
			// Newly permitted. The tracking the withhold released comes back
			// BEFORE the state is computed, so the prefix is re-evaluated when
			// the path to its next-hop changes, whether or not it is programmed
			// now. An OS-installed winner and one the kernel retained take
			// none, because Ze programs nothing for them whichever way the
			// permission goes.
			if !route.osInstalled && !s.retainedByKernel(key, route) {
				s.trackNextHops(key, route)
			}
		}

		if change := s.fibStateChange(key, route); change != nil {
			changesByFamily[key.family] = append(changesByFamily[key.family], *change)
		}
	}
	return changesByFamily
}

// groupPermissionChanged reports whether the permission switch added a member
// to the prefix's equal-cost group or took one out of it. It is what the sweep
// acts on for a prefix whose WINNER kept its permission.
//
// Both sides are collected the same way and differ only in the permission set
// they read, so the answer is the permission change and nothing else. Comparing
// against the group Ze last emitted would answer for a next-hop that stopped
// resolving as well, and that one is not this setting's to reverse: every
// unrelated `rib` apply would then rewrite the multipath of a converged router.
//
// REQUIRES: the caller holds s.mu.
func (s *sysRIB) groupPermissionChanged(key prefixKey, winner *protocolRoute, previous map[string]bool) bool {
	protocols := s.routes[key]
	before := finishECMP(s.ecmpGroup(protocols, winner, func(protocol string) bool {
		return fibPermits(previous, protocol)
	}), selectedTarget)
	after := finishECMP(s.ecmpGroup(protocols, winner, s.fibPermitted), selectedTarget)
	return ecmpChanged(ecmpPaths(before), ecmpPaths(after))
}

// fibStateChange answers with the change a prefix owes after the permission set
// changed, for a winner the new set permits: an Add for one the FIB does not
// hold, an Update where the entry under it moved, and nothing where the FIB
// already holds what the RIB says.
//
// What the FIB owes is fibEntry's answer, the one the live path emits and the
// cascade and the replay act on. It re-resolves the winner, promotes a member
// when the winner's gateway is unreachable, and filters the group by
// reachability and by permission. Collecting the group here instead would
// compare an unfiltered set against one the cascade wrote: the sweep would put
// a member the resolver dropped back into the kernel multipath, and pair a
// promoted member's address with the winner's device.
//
// A permission change is no news about a path. It is a fresh install decision,
// and the Loc-RIB is not the router's whole picture of reachability: an OSPF or
// IS-IS next-hop on a link whose connected route no plugin inserted resolves to
// nothing and is on-link all the same, which is why recomputeForwarding programs it
// (test/ospf/ospf-route-install.ci). So the sweep programs it too, and so does
// the cascade: fibInstall is the one tail all three take, and reading the
// resolver's answer a second way there lost the prefix twice over. A permit
// published NOTHING and nothing later repaired it, because an identical
// re-announcement is a no-op at recomputeForwarding and a cascade fires only when a
// covering route changes. And withholding one MEMBER of an equal-cost group
// withdrew a prefix its permitted winner still holds, which blackholes it.
//
// REQUIRES: the caller holds s.mu, and has taken the next-hop tracking for a
// prefix it newly permits.
func (s *sysRIB) fibStateChange(key prefixKey, route *protocolRoute) *outgoingChange {
	// The OS creates the forwarding entry for this prefix, so Ze installs
	// nothing whichever way the permission goes. fibEntry answers for the
	// prefix rather than for the writer, so the test is owed here.
	if route.osInstalled {
		return nil
	}
	// The kernel holds the route of the previous run, and a permission does not
	// refresh it. The source does, when it selects the route again.
	if s.retainedByKernel(key, route) {
		return nil
	}

	entry, verdict := s.fibEntry(key, route)
	return s.fibInstall(key, entry, verdict)
}
