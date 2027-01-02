// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- The holds: the traffic of a tunnel that is down
// Related: child.go -- appendChildDeliveryPolicy, the entry that every hold stands before
// Related: tunnel_hold_commit.go -- what a commit and `ze doctor` say about holds
// Related: tunnel_hold_session.go -- the check of a commit that cuts its own session
// Related: final_entry_retry.go -- the timed retry of a hold the dataplane refused
// Related: ../dataplane/policy_final.go -- which entry of one selector is in the kernel, and which waits
// RFC: standards/rfc/short/rfc4301.md -- Section 4.4.1, the order of the SPD entries

package engine

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"net"
	"slices"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/opererr"
)

// A hold is the entry that drops the traffic of one policy-based tunnel. Each outbound
// selector the configuration gives the peer has one for as long as the peer is configured,
// whether its tunnel is up or down. It stands behind every tunnel and every operator entry
// (dataplane.PriorityTunnelHold), so it decides a packet only when neither does: the tunnel
// is down, or its far end narrowed the packet away. Without it the packet would meet the
// delivery entry of another tunnel, or the final entry of `unmatched bypass`, and leave in
// the clear.
//
// A forwarded packet meets FWD and then OUT, so one entry in OUT stops it.
//
// The holds are a function of the configuration alone (tunnelHolds). They name no peer
// state and no other peer, so a commit that adds a peer touches no running tunnel.

// peerTraffic is one selector of a policy-based tunnel in this node's orientation.
type peerTraffic struct {
	policyPair
	// named says that the selector tells which hosts are behind the tunnel. One that is the
	// same on both sides does not, and a hold on it would cut the router off from its own
	// network.
	named bool
}

// policyBased reports whether the tunnel of peer is chosen by SPD entries at if_id 0. A
// peer with `vti bind` is chosen by a route, and transport mode forwards nothing and
// protects this node's own traffic to one address.
func policyBased(peer *ipsec.SiteToSitePeer) bool {
	if peer.VTIBind != "" {
		return false
	}
	return peer.Mode != dataplane.ModeTransport
}

// trafficOf answers what the configuration sends through the tunnel of peer: its
// traffic selectors, or the ranges of its virtual-ip-pool from any address, or, for a peer
// with neither, every address of each family. It is empty for a peer that is not
// policy-based.
func trafficOf(cfg *ipsec.IPsecConfig, peer *ipsec.SiteToSitePeer) []peerTraffic {
	if !policyBased(peer) {
		return nil
	}
	var out []peerTraffic
	add := func(pair policyPair) {
		out = append(out, peerTraffic{policyPair: pair, named: !samePrefix(pair.local, pair.remote)})
	}
	pairs := configuredPairs(*peer)
	for i := range pairs {
		ts := ipsec.TrafficSelectorPolicy{LocalPrefix: pairs[i].local, RemotePrefix: pairs[i].remote}
		for _, family := range spdSelectorFamilies(&ts) {
			pair := pairs[i]
			pair.local, pair.remote = peerSelectorSide(pair.local, family), peerSelectorSide(pair.remote, family)
			add(pair)
		}
	}
	if len(pairs) > 0 {
		return out
	}
	for _, prefix := range poolRanges(cfg, peer) {
		family := net.IPv6zero
		if prefix.IP.To4() != nil {
			family = net.IPv4zero
		}
		add(policyPair{local: anyNetFor(family), remote: prefix})
	}
	if len(out) > 0 {
		return out
	}
	for _, family := range spdFamilies {
		add(policyPair{local: anyNetFor(family), remote: anyNetFor(family)})
	}
	return out
}

// poolRanges answers the ranges of the virtual-ip-pool of peer, IPv4 first. It is empty for
// a peer with no pool.
func poolRanges(cfg *ipsec.IPsecConfig, peer *ipsec.SiteToSitePeer) []*net.IPNet {
	if cfg.RemoteAccess == nil {
		return nil
	}
	// An unbound peer names no pool, and no pool has an empty name.
	pool := cfg.RemoteAccess.Pools[peer.VirtualIPPoolName()]
	var out []*net.IPNet
	for _, text := range []string{pool.Range, pool.Range6} {
		if text == "" {
			continue
		}
		// A range that does not parse is refused at the commit (validateVirtualIPPool), and a
		// start that reads one leases no address from it, so no client has traffic to hold.
		if _, prefix, err := net.ParseCIDR(text); err == nil {
			out = append(out, prefix)
		}
	}
	return out
}

// outbound answers the OUT selector of t, the one the tunnel's own OUT PROTECT policy has
// when its far end narrows nothing (childPairPolicy).
func (t *peerTraffic) outbound() dataplane.SPParams {
	return childPairPolicy(&ChildSA{}, dataplane.SADirOut, t.policyPair)
}

// delivered answers the OUT selector of the packets that the tunnel of t brings and this
// router hands on (appendChildDeliveryPolicy).
func (t *peerTraffic) delivered() dataplane.SPParams {
	sp := childPairPolicy(&ChildSA{}, dataplane.SADirFwd, t.policyPair)
	sp.Dir = dataplane.SADirOut
	return sp
}

// peerHolds answers the holds of the peer name: one for each outbound selector that tells
// which hosts are behind its tunnel.
//
// RFC 4301 Section 4.4.1: "Thus, a user or administrator MUST be able to order the entries
// to express a desired access control policy." Each hold has the one rank behind all
// entries of the operator, so any entry of his that names the packet decides it.
func peerHolds(cfg *ipsec.IPsecConfig, name string, peer *ipsec.SiteToSitePeer) []dataplane.SPParams {
	traffic := trafficOf(cfg, peer)
	holds := make([]dataplane.SPParams, 0, len(traffic))
	seen := make(map[spdSelector]bool, len(traffic))
	for i := range traffic {
		if !traffic[i].named {
			continue
		}
		out := traffic[i].outbound()
		key := selectorOf(&out)
		if seen[key] {
			continue
		}
		seen[key] = true
		holds = append(holds, dataplane.SPParams{
			Src: out.Src, Dst: out.Dst, Dir: dataplane.SADirOut,
			Action: dataplane.SPActionDiscard, Role: dataplane.PolicyRoleTunnelHold,
			Owner: name, Priority: dataplane.PriorityTunnelHold,
			UpperProto: out.UpperProto, SrcPort: out.SrcPort, DstPort: out.DstPort,
		})
	}
	return holds
}

// tunnelHolds answers every hold of cfg, by peer name. VPP gets none: it has no delivery
// entry, and its takeover makes holds of its own (takeover.go).
func tunnelHolds(cfg *ipsec.IPsecConfig) []dataplane.SPParams {
	if cfg.Backend == backendVPP {
		return nil
	}
	var holds []dataplane.SPParams
	for _, name := range slices.Sorted(maps.Keys(cfg.Peers)) {
		peer := cfg.Peers[name]
		holds = append(holds, peerHolds(cfg, name, &peer)...)
	}
	return holds
}

// holdKey is one hold the engine keeps: the peer it is for, and its selector. Two peers can
// want one selector, and each has its hold in the dataplane's ledger.
type holdKey struct {
	peer     string
	selector spdSelector
}

func holdKeyOf(hold *dataplane.SPParams) holdKey {
	return holdKey{peer: hold.Owner, selector: selectorOf(hold)}
}

// installedHold is a hold in the dataplane. leftBehind is why the dataplane did not take it
// out when its peer left the configuration, and empty while the configuration wants it.
type installedHold struct {
	params     dataplane.SPParams
	leftBehind string
}

// wantedHolds answers the holds cfg needs on dp. A dataplane with no forward lookup (VPP)
// gets none, and a nil cfg wants none.
func wantedHolds(dp dataplane.Dataplane, cfg *ipsec.IPsecConfig) []dataplane.SPParams {
	if dp == nil {
		return nil
	}
	if cfg == nil {
		return nil
	}
	if !dp.RequiresForwardPolicy() {
		return nil
	}
	return tunnelHolds(cfg)
}

// installHolds installs each hold of cfg that the engine does not have yet. It answers
// those it put in, and each one that the dataplane refused, with its answer. The caller holds applyMu.
func (s *ikeEngineState) installHolds(dp dataplane.Dataplane, cfg *ipsec.IPsecConfig) (added []holdKey, refused map[holdKey]error) {
	wanted := wantedHolds(dp, cfg)
	for i := range wanted {
		key := holdKeyOf(&wanted[i])
		if held, ok := s.holds[key]; ok {
			held.leftBehind = ""
			continue
		}
		if err := dp.InstallPolicy(wanted[i]); err != nil {
			if refused == nil {
				refused = make(map[holdKey]error)
			}
			refused[key] = err
			continue
		}
		if s.holds == nil {
			s.holds = make(map[holdKey]*installedHold)
		}
		s.holds[key] = &installedHold{params: wanted[i]}
		added = append(added, key)
	}
	return added, refused
}

// installHoldsForReload is installHolds for a commit: one refused hold refuses it, and so does
// an old entry that stays and lets packets pass (removeOldPasses). The
// caller MUST call undoHolds when the apply is refused, by this call or a later step. The
// caller holds applyMu.
func (s *ikeEngineState) installHoldsForReload(dp dataplane.Dataplane, cfg *ipsec.IPsecConfig) error {
	// A configuration without IPsec starts no tunnel that could meet such an entry, so an operator
	// can always delete `vpn ipsec`. The settlement then tries the entry again.
	if !isEmptyIPsecConfig(cfg) {
		if err := removeOldPasses(dp); err != nil {
			return err
		}
	}
	_, refused := s.installHolds(dp, cfg)
	if len(refused) == 0 {
		s.holdRefused = nil
		return nil
	}
	first := sortedHolds(refused)[0]
	return holdRefusal(first, refused[first], "commit again")
}

// undoHolds gives the holds back to the running configuration after a refused apply, whose
// holds can be in already (installHoldsForReload). Each hold that the running configuration
// does not want goes, also one that an earlier commit could not take out and this one had
// wanted back. One that it wants stays, also when the refused apply put it in: the start can
// have failed to. refusedBefore is holdRefused as it was before the apply. What is still
// missing from the dataplane, or still in it, is work for the timer, so the worker wakes.
// The caller holds applyMu.
func (s *ikeEngineState) undoHolds(dp dataplane.Dataplane, refusedBefore map[holdKey]*opererr.Error) {
	s.pruneHolds(dp, s.applied)
	s.holdRefused = refusedBefore
	maps.DeleteFunc(s.holdRefused, func(key holdKey, _ *opererr.Error) bool {
		_, in := s.holds[key]
		return in
	})
	if s.holdRetryDue() {
		s.kickAddressWorker()
	}
}

// installHoldsAtStart is installHolds for the start, which nothing refuses, and for each
// timed retry after it: a refused hold is recorded for `ze doctor` and the next retry. Its
// Error line is written when the refusal is new or its cause changed.
//
// A hold that waits for the takeover is no refusal: the old tunnel entry drops its traffic, and
// recordTakeoverRefusal says why it waits. The pass that ends the wait installs it. The caller
// holds applyMu.
func (s *ikeEngineState) installHoldsAtStart(dp dataplane.Dataplane, cfg *ipsec.IPsecConfig) {
	added, refused := s.installHolds(dp, cfg)
	before := s.holdRefused
	s.holdRefused = nil
	for _, key := range sortedHolds(refused) {
		if takeoverWaits(refused[key]) {
			continue
		}
		refusal := holdRefusal(key, refused[key], "")
		if !sameSPDRefusalCause(before[key], refusal) {
			s.log.LogAttrs(context.Background(), slog.LevelError, "ike: "+refusal.Problem(),
				refusal.LogAttrs(slog.String("code", codeDoctorIPsecSPDInstallRefused))...)
		}
		if s.holdRefused == nil {
			s.holdRefused = make(map[holdKey]*opererr.Error)
		}
		s.holdRefused[key] = refusal
	}
	for _, key := range added {
		if _, recovered := before[key]; recovered {
			s.log.Info("ike: the entry that drops the traffic of peer "+key.peer+" while its tunnel is down is now installed",
				"peer", key.peer, "src", key.selector.source, "dst", key.selector.target)
		}
	}
}

// sortedHolds answers the keys of holds by peer, then by selector.
func sortedHolds[V any](holds map[holdKey]V) []holdKey {
	return slices.SortedFunc(maps.Keys(holds), func(a, b holdKey) int {
		return cmp.Or(
			cmp.Compare(a.peer, b.peer),
			cmp.Compare(a.selector.source, b.selector.source),
			cmp.Compare(a.selector.target, b.selector.target),
			cmp.Compare(a.selector.upperProto, b.selector.upperProto),
			cmp.Compare(a.selector.srcPort.Port, b.selector.srcPort.Port),
			cmp.Compare(a.selector.dstPort.Port, b.selector.dstPort.Port),
		)
	})
}

// holdRefusal is the operator error for a hold the dataplane refused. again is the step
// that applies it once the cause is gone, and empty for the start, where Ze tries again by
// itself.
func holdRefusal(key holdKey, cause error, again string) *opererr.Error {
	why := "While the tunnel of " + key.peer + " is down, its traffic can then leave this router in the clear. The cause: " +
		xfrmRequest.cause(cause)
	if again == "" {
		why += ". " + triesAgainEveryRetry() + ", and installs the entry once the cause is gone"
	}
	return opererr.Wrap(cause,
		"Ze could not install the entry that drops the traffic of site-to-site peer "+key.peer+" ("+
			key.selector.source+" to "+key.selector.target+") while its tunnel is down",
		why, xfrmRequest.fix(cause, again))
}

// removeHolds takes the holds of keys out. One that the dataplane does not release stays
// recorded with the cause, drops its traffic on, and is tried again by the timer. Its Warn
// line is written when the cause is new. The caller holds applyMu.
func (s *ikeEngineState) removeHolds(dp dataplane.Dataplane, keys []holdKey) {
	for _, key := range keys {
		held, ok := s.holds[key]
		if !ok {
			continue
		}
		if dp == nil {
			delete(s.holds, key)
			continue
		}
		err := removeZePolicy(dp, held.params)
		if policyGone(err) {
			delete(s.holds, key)
			continue
		}
		if held.leftBehind != err.Error() {
			s.log.Warn("ike: could not remove the entry that drops the traffic of a peer that left the configuration; "+
				"it keeps dropping that traffic, and "+triesAgainEveryRetry(),
				"peer", key.peer, "src", key.selector.source, "dst", key.selector.target, "error", err,
				"fix", spdInstallFixRestart(), "code", codeDoctorIPsecSPDUndoIncomplete)
		}
		held.leftBehind = err.Error()
	}
}

// pruneHolds takes out every hold that cfg does not want, and all of them when cfg is nil.
// The caller MUST have stopped the peers that left, so that no packet of theirs finds
// neither the tunnel nor the hold. The caller holds applyMu.
func (s *ikeEngineState) pruneHolds(dp dataplane.Dataplane, cfg *ipsec.IPsecConfig) {
	if len(s.holds) == 0 {
		return
	}
	wanted := make(map[holdKey]bool)
	holds := wantedHolds(dp, cfg)
	for i := range holds {
		wanted[holdKeyOf(&holds[i])] = true
	}
	s.removeHolds(dp, slices.DeleteFunc(sortedHolds(s.holds), func(key holdKey) bool { return wanted[key] }))
}

// holdRetryDue reports whether the timer has a hold to install or to take out. The caller
// holds applyMu.
func (s *ikeEngineState) holdRetryDue() bool {
	if len(s.holdRefused) > 0 {
		return true
	}
	for _, held := range s.holds {
		if held.leftBehind != "" {
			return true
		}
	}
	return false
}

// retryHolds is the step of the timed pass for the holds (retryRefusedFinalEntries). The
// caller holds applyMu, after the first apply.
func (s *ikeEngineState) retryHolds(dp dataplane.Dataplane) {
	if !s.holdRetryDue() {
		return
	}
	s.installHoldsAtStart(dp, s.applied)
	s.pruneHolds(dp, s.applied)
}
