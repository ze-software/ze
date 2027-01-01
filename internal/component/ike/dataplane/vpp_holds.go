// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions: the hold of a tunnel that is away
// Overview: vpp_takeover.go -- the takeover that makes the holds from the old rules
// Related: vpp_policy.go -- supersededSPDEntries, which leaves every hold alone
// RFC: standards/rfc/short/rfc4301.md -- Section 4.4.1, the SPD judges all traffic

//go:build ze_vpp

package dataplane

import (
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"slices"

	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec_types"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// vppOldOrigin is what one old entry covered that a tunnel can have carried. entry is that
// old entry, and covers its selector and direction alone. farEnd is the far end of its SA,
// and invalid when no SA tells it.
type vppOldOrigin struct {
	entry  ipsec_types.IpsecSpdEntryV2
	covers SPParams
	farEnd netip.Addr
}

// vppHold is one hold, and the entry that VPP has for it. Two holds can have one entry.
type vppHold struct {
	params SPParams
	entry  ipsec_types.IpsecSpdEntryV2
}

// vppHoldClaim says that one peer can be the one whose tunnel an old entry carried. Its holds
// stay until the tunnel of that peer is in force, or a commit leaves the peer nothing of what
// the entry covered.
type vppHoldClaim struct {
	peer   string
	covers SPParams
	// owners are all the peers that the entry can belong to. With more than one, Ze does
	// not know which, and the tunnel of each of them ends the holds that it replaces
	// (vppTunnelReplaces).
	owners []string
	// covered are the tunnel entries of the other owners since.
	covered []SPParams
	holds   []vppHold
}

// vppClaimsOf gives each old entry to every configured peer that it can belong to. An entry
// that no peer overlaps gives none: no configured tunnel will carry that traffic.
func vppClaimsOf(origins []vppOldOrigin, peers []HeldPeer) []vppHoldClaim {
	var claims []vppHoldClaim
	for i := range origins {
		owners := vppPossibleOwners(&origins[i], peers)
		for _, peer := range owners {
			claims = append(claims, vppHoldClaim{peer: peer, covers: origins[i].covers, owners: owners})
		}
	}
	return claims
}

// vppPossibleOwners answers the peers whose tunnel origin can have carried. VPP keeps no
// name, so each of them gets a hold when Ze cannot tell: that can drop more than needed, and
// lets nothing out.
//
// The far end of the SA rules a peer out only when it is the address of another one. A peer
// behind a NAT, or with a new address, has a far end that no configured peer has.
//
// The rank of an old entry that drops is no proof either. It can be the hold of an earlier
// takeover, and the ranks can have been swapped since.
func vppPossibleOwners(origin *vppOldOrigin, peers []HeldPeer) []string {
	var overlapping, reachable []string
	named := false
	for i := range peers {
		peer := &peers[i]
		if !slices.ContainsFunc(peer.Policies, func(p SPParams) bool { return PolicySelectorsOverlap(origin.covers, p) }) {
			continue
		}
		overlapping = append(overlapping, peer.Name)
		switch {
		case !origin.farEnd.IsValid():
		case !peer.Remote.IsValid():
			reachable = append(reachable, peer.Name)
		case peer.Remote == origin.farEnd:
			reachable = append(reachable, peer.Name)
			named = true
		}
	}
	if named {
		return reachable
	}
	return overlapping
}

// vppHoldsOf answers the holds of claim under the configured selectors policies: what the old
// entry and each selector have in common, at the rank of the selector. The new tunnel entry
// will have that rank, so the traffic meets the same operator entries before and after the
// tunnel is back.
func vppHoldsOf(claim *vppHoldClaim, policies []SPParams) []SPParams {
	var holds []SPParams
	for i := range policies {
		common, ok := vppSelectorInCommon(&claim.covers, &policies[i])
		if !ok {
			continue
		}
		common.Action = SPActionDiscard
		common.Role = PolicyRoleTunnelHold
		common.Owner = claim.peer
		common.Priority = policies[i].Priority
		if slices.ContainsFunc(claim.covered, func(tunnel SPParams) bool { return vppTunnelReplaces(&tunnel, &common) }) {
			continue
		}
		holds = append(holds, common)
	}
	return holds
}

// vppTunnelReplaces reports whether the traffic of hold goes through tunnel once the hold is
// gone. A tunnel entry that ranks behind the hold does not count, whatever it covers: an
// operator entry with `bypass` can stand between the two, and would let that traffic out.
func vppTunnelReplaces(tunnel, hold *SPParams) bool {
	if tunnel.Priority > hold.Priority {
		return false
	}
	return vppSelectorCovers(tunnel, hold)
}

// vppSelectorInCommon answers the selector of the packets that match both, and false when no
// packet does. Two prefixes have either nothing in common, or the longer one.
//
// VPP compares no port for a protocol other than TCP, UDP and SCTP, so the answer then covers
// the whole protocol: an ICMP type cannot be told apart (vppICMPSelectorError).
func vppSelectorInCommon(a, b *SPParams) (SPParams, bool) {
	if !PolicySelectorsOverlap(*a, *b) {
		return SPParams{}, false
	}
	common := SPParams{Dir: a.Dir, Src: vppLongerPrefix(a.Src, b.Src), Dst: vppLongerPrefix(a.Dst, b.Dst), UpperProto: a.UpperProto}
	if common.UpperProto == 0 {
		common.UpperProto = b.UpperProto
	}
	if !vppComparesPorts(common.UpperProto) {
		return common, true
	}
	common.SrcPort, common.DstPort = a.SrcPort, a.DstPort
	if common.SrcPort.IsAny() {
		common.SrcPort = b.SrcPort
	}
	if common.DstPort.IsAny() {
		common.DstPort = b.DstPort
	}
	return common, true
}

func vppLongerPrefix(a, b *net.IPNet) *net.IPNet {
	lengthA, _ := a.Mask.Size()
	lengthB, _ := b.Mask.Size()
	if lengthB > lengthA {
		return b
	}
	return a
}

// vppComparesPorts reports whether the SPD of VPP reads the ports of a packet of proto.
func vppComparesPorts(proto uint8) bool {
	switch proto {
	case 6, 17, 132:
		return true
	}
	return false
}

// vppSelectorCovers reports whether each packet that matches inner matches outer too.
func vppSelectorCovers(outer, inner *SPParams) bool {
	if !PolicySelectorsOverlap(*outer, *inner) {
		return false
	}
	if outer.UpperProto != 0 && outer.UpperProto != inner.UpperProto {
		return false
	}
	if !outer.SrcPort.IsAny() && outer.SrcPort != inner.SrcPort {
		return false
	}
	if !outer.DstPort.IsAny() && outer.DstPort != inner.DstPort {
		return false
	}
	return vppPrefixCovers(outer.Src, inner.Src) && vppPrefixCovers(outer.Dst, inner.Dst)
}

func vppPrefixCovers(outer, inner *net.IPNet) bool {
	lengthOuter, _ := outer.Mask.Size()
	lengthInner, _ := inner.Mask.Size()
	return lengthOuter <= lengthInner && outer.Contains(inner.IP)
}

// vppOriginCovers answers the selector of one old entry, in the form of a policy. A range
// that is no prefix, which only a person can have made, becomes the smallest prefix around
// it, and a range of ports every port: a hold then drops more than the entry covered, and
// never less.
func vppOriginCovers(entry *ipsec_types.IpsecSpdEntryV2) SPParams {
	local := vppEnclosingPrefix(entry.LocalAddressStart, entry.LocalAddressStop)
	remote := vppEnclosingPrefix(entry.RemoteAddressStart, entry.RemoteAddressStop)
	localPort := vppEnclosingPort(entry.LocalPortStart, entry.LocalPortStop)
	remotePort := vppEnclosingPort(entry.RemotePortStart, entry.RemotePortStop)
	covers := SPParams{Dir: SADirIn, Src: remote, Dst: local, SrcPort: remotePort, DstPort: localPort, UpperProto: entry.Protocol}
	if entry.IsOutbound {
		covers.Dir = SADirOut
		covers.Src, covers.Dst = local, remote
		covers.SrcPort, covers.DstPort = localPort, remotePort
	}
	if entry.Protocol == vppAnyProtocol {
		covers.UpperProto = 0
	}
	if !vppComparesPorts(covers.UpperProto) {
		covers.SrcPort, covers.DstPort = AnyPortMatch(), AnyPortMatch()
	}
	return covers
}

func vppEnclosingPort(start, stop uint16) PortMatch {
	if start == stop {
		return ExactPortMatch(start)
	}
	return AnyPortMatch()
}

// vppEnclosingPrefix answers the smallest prefix that holds both addresses, which MUST be of
// one family.
func vppEnclosingPrefix(start, stop ip_types.Address) *net.IPNet {
	first, last := vppAddressBytes(start), vppAddressBytes(stop)
	size := len(first) * 8
	length := 0
	for length < size {
		octet, bit := length/8, 7-length%8
		if (first[octet]^last[octet])>>bit&1 != 0 {
			break
		}
		length++
	}
	mask := net.CIDRMask(length, size)
	return &net.IPNet{IP: first.Mask(mask), Mask: mask}
}

func vppAddressBytes(addr ip_types.Address) net.IP {
	if addr.Af == ip_types.ADDRESS_IP4 {
		v4 := addr.Un.GetIP4()
		return v4[:]
	}
	v6 := addr.Un.GetIP6()
	return v6[:]
}

// HoldTunnels implements TunnelTakeover. It keeps the new claims beside the ones in force
// until SettleOldRules, so a refused commit can go back.
//
// It asks VPP once which entries are there, and decides each hold by that answer. The record
// of this backend can be wrong: when VPP gives no answer in time, it can carry the request
// out all the same. This relies on VPP serving one client in the order of its requests, so
// that the list shows each earlier one.
func (b *vppBackend) HoldTunnels(peers []HeldPeer, operator []SPParams) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	// With no WAN interface configured any more there is nothing to take the rules over for.
	// SettleOldRules and Close then remove them.
	configured := b.policyIface != ""
	if configured && b.spdID == 0 && errors.Is(b.oldErr, ErrTakeoverWaits) {
		return false, b.oldErr
	}
	// Until an apply is accepted the old rules decide, and not the claims of a try before: a
	// commit that was refused can have left a peer out. No peer runs yet, so none of them has
	// a tunnel that ended its claim.
	claims := b.claims
	first := b.old != nil && b.old.took && !b.old.settled && !b.old.replay
	refuse := func(err error) (bool, error) {
		if !first {
			return false, err
		}
		// An earlier try can have put its holds in, for a commit that was then refused. The
		// takeover waits again, and so do the operator entries (installWaitsLocked).
		b.old.held = false
		return false, vppTakeoverWaitsError(b.policyIface, err)
	}
	if first {
		if configured && !b.old.bound {
			return refuse(errors.New("the IPsec rules of this ze are not in force on the interface yet"))
		}
		claims = vppClaimsOf(b.originsBesideLocked(operator), peers)
	}
	inVPP := map[ipsec_types.IpsecSpdEntryV2]int{}
	if len(claims) > 0 {
		counted, err := b.countSPDEntriesLocked()
		if err != nil {
			return refuse(err)
		}
		inVPP = counted
	}

	policiesOf := make(map[string][]SPParams, len(peers))
	for i := range peers {
		policiesOf[peers[i].Name] = peers[i].Policies
	}
	var live []vppHoldClaim
	var added []ipsec_types.IpsecSpdEntryV2
	for i := range claims {
		claim := claims[i]
		claim.holds = nil
		holds := vppHoldsOf(&claim, policiesOf[claim.peer])
		for j := range holds {
			entry, made, err := b.installHoldLocked(&holds[j], inVPP)
			if made {
				added = append(added, entry)
			}
			if err != nil {
				return refuse(errors.Join(err, b.rollbackPreBindFinalsLocked(added)))
			}
			claim.holds = append(claim.holds, vppHold{params: holds[j], entry: entry})
		}
		if len(claim.holds) > 0 {
			live = append(live, claim)
		}
	}
	b.claimsNext, b.claimsMoved = live, true
	if !first {
		return false, nil
	}
	if b.old.held {
		return false, nil
	}
	b.old.held = true
	return true, nil
}

// originsBesideLocked answers the origins of the old rules without the entries that drop and
// that operator still asks for. Such an entry stays in force as what it is. A hold made from
// it would drop the traffic of a peer that had no tunnel, at the rank of that peer, which can
// be before the entry that lets a person in. b.mu is held.
func (b *vppBackend) originsBesideLocked(operator []SPParams) []vppOldOrigin {
	configured := make(map[ipsec_types.IpsecSpdEntryV2]bool)
	for i := range operator {
		if operator[i].Action != SPActionDiscard {
			continue
		}
		entry, _, err := b.spdEntry(operator[i])
		if err != nil {
			continue // VPP cannot hold this entry. Its install comes next and reports the error.
		}
		entry.SpdID = b.spdID
		configured[entry] = true
	}
	return slices.DeleteFunc(slices.Clone(b.old.origins), func(origin vppOldOrigin) bool { return configured[origin.entry] })
}

// installHoldLocked puts one hold in VPP when inVPP, the entries that VPP lists, does not have
// it. It answers the entry, and whether this call made it, so that an undo takes it back. An
// entry of that content that is there already serves both. b.mu is held.
func (b *vppBackend) installHoldLocked(p *SPParams, inVPP map[ipsec_types.IpsecSpdEntryV2]int) (entry ipsec_types.IpsecSpdEntryV2, made bool, err error) {
	entry, _, err = b.spdEntry(*p)
	if err != nil {
		return entry, false, fmt.Errorf("the entry that drops the traffic of peer %s until its tunnel is back: %w", p.Owner, err)
	}
	entry.SpdID = b.spdID
	if !slices.Contains(b.spdEntries, entry) {
		// It is recorded before VPP answers. VPP can carry out an add whose answer is lost, and
		// only a recorded entry is taken out again.
		made = !b.keepOldEntryLocked(entry)
		b.spdEntries = append(b.spdEntries, entry)
		if b.spdMeta == nil {
			b.spdMeta = make(map[ipsec_types.IpsecSpdEntryV2]vppSPDEntryMeta)
		}
		b.spdMeta[entry] = vppSPDEntryMetaFor(*p)
		b.recordDesiredPolicyLocked(entry, p)
	}
	listed := vppSPDEntryAsDumped(entry)
	if inVPP[listed] > 0 {
		return entry, made, nil
	}
	if err := b.sendSPDEntry(true, entry); err != nil {
		return entry, made, fmt.Errorf("the entry that drops the traffic of peer %s until its tunnel is back: %w", p.Owner, err)
	}
	inVPP[listed]++
	return entry, made, nil
}

// TunnelInForce implements TunnelTakeover.
func (b *vppBackend) TunnelInForce(peer string, policies []SPParams) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.claims) == 0 && len(b.claimsNext) == 0 {
		return nil
	}
	b.claims = vppClaimsAfterTunnel(b.claims, peer, policies)
	b.claimsNext = vppClaimsAfterTunnel(b.claimsNext, peer, policies)
	left := b.removeUnwantedHoldsLocked()
	errs := make([]error, 0, len(left))
	for _, rule := range left {
		errs = append(errs, errors.New(rule.String()))
	}
	return errors.Join(errs...)
}

// Holds implements TunnelTakeover.
func (b *vppBackend) Holds() (waiting []TunnelHold, left []LeftRule) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, claims := range [][]vppHoldClaim{b.claims, b.claimsNext} {
		for i := range claims {
			for j := range claims[i].holds {
				waiting = append(waiting, TunnelHold{Peer: claims[i].peer, Policy: cloneSPParams(&claims[i].holds[j].params)})
			}
		}
	}
	if b.old != nil && !b.old.held {
		return waiting, nil // No claim names a hold yet, and each one in VPP still protects traffic.
	}
	for _, entry := range b.unwantedHoldsLocked() {
		left = append(left, vppLeftHold(b.spdMeta[entry].owner, &entry, errors.New("VPP did not remove it")))
	}
	return waiting, left
}

// vppClaimsAfterTunnel answers what is left of claims once the tunnel of peer is in force.
// Every claim of that peer ends, whatever networks and address it came back with. One of
// another peer ends only where that peer and this one could both be the owner of the old
// entry, and where the new tunnel replaces the hold (vppTunnelReplaces).
func vppClaimsAfterTunnel(claims []vppHoldClaim, peer string, policies []SPParams) []vppHoldClaim {
	var left []vppHoldClaim
	for i := range claims {
		claim := claims[i]
		if claim.peer == peer {
			continue
		}
		if slices.Contains(claim.owners, peer) {
			claim.covered = slices.Concat(claim.covered, cloneSPParamsSlice(policies))
			claim.holds = slices.DeleteFunc(slices.Clone(claim.holds), func(hold vppHold) bool {
				return slices.ContainsFunc(policies, func(tunnel SPParams) bool { return vppTunnelReplaces(&tunnel, &hold.params) })
			})
		}
		if len(claim.holds) > 0 {
			left = append(left, claim)
		}
	}
	return left
}

// removeUnwantedHoldsLocked removes each hold that no claim asks for, and answers those that
// VPP refuses to remove. They stay recorded, and the next call tries them again. b.mu is held.
func (b *vppBackend) removeUnwantedHoldsLocked() []LeftRule {
	var left []LeftRule
	for _, entry := range b.unwantedHoldsLocked() {
		peer := b.spdMeta[entry].owner
		if _, err := b.removeRecordedSPDEntry(entry); err != nil {
			left = append(left, vppLeftHold(peer, &entry, err))
		}
	}
	return left
}

func vppLeftHold(peer string, entry *ipsec_types.IpsecSpdEntryV2, cause error) LeftRule {
	var tb textbuf.Buffer
	return LeftRule{
		Problem: tb.Str("an IPsec entry in VPP still drops traffic of peer ").Str(peer).
			Str(", and nothing waits for its tunnel any more: ").Str(cause.Error()).String(),
		Fix: vppPolicyDelCommand(entry),
	}
}

// unwantedHoldsLocked lists the recorded holds that no claim asks for. b.mu is held.
func (b *vppBackend) unwantedHoldsLocked() []ipsec_types.IpsecSpdEntryV2 {
	wanted := make(map[ipsec_types.IpsecSpdEntryV2]bool)
	for _, claims := range [][]vppHoldClaim{b.claims, b.claimsNext} {
		for i := range claims {
			for j := range claims[i].holds {
				wanted[claims[i].holds[j].entry] = true
			}
		}
	}
	return slices.DeleteFunc(b.holdEntriesLocked(), func(entry ipsec_types.IpsecSpdEntryV2) bool { return wanted[entry] })
}

// holdEntriesLocked lists the holds that this backend has in VPP. b.mu is held.
func (b *vppBackend) holdEntriesLocked() []ipsec_types.IpsecSpdEntryV2 {
	var holds []ipsec_types.IpsecSpdEntryV2
	for _, entry := range b.spdEntries {
		if b.spdMeta[entry].role == PolicyRoleTunnelHold {
			holds = append(holds, entry)
		}
	}
	return holds
}

// isVPPFinalEntry reports whether entry has the rank of a final entry, which no other entry
// of Ze can have (vppPriority).
func isVPPFinalEntry(entry *ipsec_types.IpsecSpdEntryV2) bool { return entry.Priority == math.MinInt32 }
