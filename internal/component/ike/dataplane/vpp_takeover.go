// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions: the rules that outlive ze
// Detail: vpp_holds.go -- the entries that drop the traffic of a tunnel until it is back
// Related: takeover.go -- TunnelTakeover, the contract that the engine calls
// Related: vpp_numbers.go -- the numbers that say which rules are Ze's
// Related: vpp_policy.go -- bindPolicyInterfaceLocked, which starts a takeover
// RFC: standards/rfc/short/rfc4301.md -- Section 4.4.2.1, the lifetime of an SA; Section 5, an unmatched packet

//go:build ze_vpp

package dataplane

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"slices"

	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// VPP runs on when ze is killed, and keeps the rules of ze in force. It takes one SPD for
// each interface, so the next ze has to take that SPD over. It never unbinds it from an
// interface whose packets VPP judges, because VPP judges no packet without an SPD.
//
//  1. findOldRulesLocked reads what is there and changes nothing.
//  2. bindPolicyInterfaceLocked adds the IKE entries and the final entries, and binds where
//     VPP does not judge yet.
//  3. HoldTunnels puts a hold in for each tunnel that is away.
//  4. The engine installs the operator entries.
//  5. SettleOldRules removes what is old and not asked for.
//  6. ReleaseOldInterfaces takes the SPD off an interface that the configuration left.
//
// Until step 3 is done, every old rule is in force and no operator entry goes in
// (installWaitsLocked).

// vppOldRules is what an earlier ze left in VPP and this one did not remove yet.
type vppOldRules struct {
	// entries are those of Ze's SPD that this ze did not ask for so far, with the address
	// family put back (vppRestoreSPDFamily).
	entries []ipsec_types.IpsecSpdEntryV2
	// unread are the entries that Ze cannot read. They stay as they are.
	unread []vppUnreadEntry
	// sas are the SAs of Ze's range, by number.
	sas map[uint32]vppSADLink
	// origins is what the old tunnel entries and the old holds covered, as it was found. It
	// stays whole while entries shrinks, because a takeover that waits starts from it again.
	origins []vppOldOrigin
	// took says that Ze's SPD was there, and not SAs alone.
	took bool
	// bound says that the last bind succeeded.
	bound bool
	// held says that every hold is in, and settled that an apply with them was accepted.
	held    bool
	settled bool
	// replay says that these are rules of this same ze, in a VPP that it lost and found
	// again. They go once the state that this ze remembers is back beside them.
	replay bool
}

type vppUnreadEntry struct {
	entry ipsec_types.IpsecSpdEntry
	cause error
}

// findOldRulesLocked looks for what an earlier ze left, while this backend has no SPD. It
// changes nothing in VPP. others are the SPDs without Ze's number.
//
// An error leaves the rules as they are, and stays in b.oldErr until the next call, so that
// no install goes on without an answer (installWaitsLocked). b.mu is held.
func (b *vppBackend) findOldRulesLocked() (others []uint32, err error) {
	if b.spdID != 0 {
		return nil, nil
	}
	name := b.wantedIfaceLocked()
	held, err := b.spdIDs()
	if err != nil {
		b.oldErr = vppTakeoverWaitsError(name, err)
		return nil, b.oldErr
	}
	for id := range held {
		if id != VPPSPDID {
			others = append(others, id)
		}
	}
	slices.Sort(others)
	switch {
	case !held[VPPSPDID]:
		b.oldErr = b.findOldSAsLocked()
	case len(others) > 0:
		// The list of bindings names an SPD by its place in the memory of VPP, so Ze cannot
		// tell which of them judges the WAN interface.
		b.oldErr = errors.Join(vppOtherSPDError(name, others), ErrTakeoverWaits)
	default:
		b.oldErr = b.adoptOldSPDLocked()
	}
	return others, b.oldErr
}

// wantedIfaceLocked names the interface that the rules are for. A replay has cleared
// b.policyIface when it looks for the old rules. b.mu is held.
func (b *vppBackend) wantedIfaceLocked() string { return cmp.Or(b.policyIface, b.desiredPolicyIface) }

// findOldSAsLocked remembers the SAs of Ze's range in a VPP without Ze's SPD, as a person
// leaves it who deleted that SPD. b.mu is held.
func (b *vppBackend) findOldSAsLocked() error {
	ids, err := b.sadIDsInVPPLocked()
	if err != nil {
		return vppTakeoverWaitsError(b.wantedIfaceLocked(), err)
	}
	sas := make(map[uint32]vppSADLink)
	for id := range ids {
		if b.isOldSADIDLocked(id) {
			sas[id] = vppSADLink{}
		}
	}
	b.old = nil
	if len(sas) > 0 {
		b.old = &vppOldRules{sas: sas, held: true}
	}
	return nil
}

// adoptOldSPDLocked makes Ze's SPD in VPP the one of this backend, and remembers what is in
// it. b.mu is held.
func (b *vppBackend) adoptOldSPDLocked() error {
	name := b.wantedIfaceLocked()
	dumped, err := b.dumpSPDEntriesLocked(VPPSPDID)
	if err != nil {
		return vppTakeoverWaitsError(name, err)
	}
	bound, err := b.boundInterfacesLocked()
	if err != nil {
		return vppTakeoverWaitsError(name, err)
	}
	links, err := b.dumpSADLinksLocked()
	if err != nil {
		return vppTakeoverWaitsError(name, err)
	}

	// Until the takeover is settled the SPD holds tunnels of an earlier ze, and no replay puts
	// a hold in for them. So a connection that is lost before that starts the takeover again.
	replay := b.ownSPD
	old := &vppOldRules{sas: make(map[uint32]vppSADLink), took: true, held: replay, replay: replay}
	for id, link := range links {
		if b.isOldSADIDLocked(id) {
			old.sas[id] = link
		}
	}
	for i := range dumped {
		entry, err := vppReadOldEntry(dumped[i])
		if err != nil {
			old.unread = append(old.unread, vppUnreadEntry{entry: dumped[i], cause: err})
			continue
		}
		old.entries = append(old.entries, entry)
		if entry.Policy == ipsec_types.IPSEC_API_SPD_ACTION_BYPASS {
			continue
		}
		if isVPPFinalEntry(&entry) {
			continue
		}
		old.origins = append(old.origins, vppOldOrigin{entry: entry, covers: vppOriginCovers(&entry), farEnd: vppFarEnd(&entry, links)})
	}

	b.spdID = VPPSPDID
	b.spdBound = make(map[uint32]bool, len(bound))
	for _, swIfIndex := range bound {
		b.spdBound[swIfIndex] = true
	}
	b.old = old
	if !replay && b.found == nil {
		b.found = &vppFoundRules{entries: slices.Clone(old.entries), bound: bound}
	}
	return nil
}

// isOldSADIDLocked reports whether id is in Ze's range and not an SA of this backend. b.mu is
// held.
func (b *vppBackend) isOldSADIDLocked(id uint32) bool {
	if id < VPPSADIDFirst {
		return false
	}
	if id > VPPSADIDLast {
		return false
	}
	return !b.isLiveSADID(id)
}

// vppReadOldEntry answers a dumped entry in the form that deletes it, and an error for one
// that Ze cannot read. Ze never guesses what such an entry says.
func vppReadOldEntry(dumped ipsec_types.IpsecSpdEntry) (ipsec_types.IpsecSpdEntryV2, error) {
	action, err := vppSPDActionFromVPP(dumped.Policy)
	if err != nil {
		return ipsec_types.IpsecSpdEntryV2{}, err
	}
	if action == SPActionResolve {
		return ipsec_types.IpsecSpdEntryV2{}, fmt.Errorf("%w: Ze makes no entry with the action resolve", ErrVPPRead)
	}
	restored, family, err := vppRestoreSPDFamily(dumped, vppSPDFamilyUnspecified)
	if err != nil {
		return ipsec_types.IpsecSpdEntryV2{}, err
	}
	if family == vppSPDFamilyEither {
		return ipsec_types.IpsecSpdEntryV2{}, fmt.Errorf("%w: nothing tells whether its addresses are IPv4 or IPv6", ErrVPPRead)
	}
	entry := ipsec_types.IpsecSpdEntryV2(restored)
	if family == vppSPDFamilyIPv4 {
		// The unused octets of an address are then zero, as in an entry that Ze builds.
		return vppSPDEntryAsDumped(entry), nil
	}
	if entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		entry.SaID = 0
	}
	return entry, nil
}

// vppFarEnd answers the address of the peer that the SA of a tunnel entry runs to, and an
// invalid one when no SA tells it.
func vppFarEnd(entry *ipsec_types.IpsecSpdEntryV2, links map[uint32]vppSADLink) netip.Addr {
	if entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		return netip.Addr{}
	}
	far := links[entry.SaID].tunnelSrc
	if entry.IsOutbound {
		far = links[entry.SaID].tunnelDst
	}
	addr, ok := netip.AddrFromSlice(far)
	// refuse-by-default: guards vppPossibleOwners -- an unknown far end rules no peer out
	if !ok {
		return netip.Addr{}
	}
	return addr.Unmap()
}

// dumpSPDEntriesLocked lists the entries of one SPD as VPP answers them. b.mu is held.
func (b *vppBackend) dumpSPDEntriesLocked(spdID uint32) ([]ipsec_types.IpsecSpdEntry, error) {
	if b.ch == nil {
		return nil, fmt.Errorf("vpp: ipsec spd %d dump: %w: %s", spdID, ErrVPPRead, vppChannelClosedMsg)
	}
	var entries []ipsec_types.IpsecSpdEntry
	req := b.ch.SendMultiRequest(&ipsec.IpsecSpdDump{SpdID: spdID, SaID: math.MaxUint32})
	for {
		details := &ipsec.IpsecSpdDetails{}
		stop, err := req.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("vpp: ipsec spd %d dump: %w", spdID, err)
		}
		if stop {
			return entries, nil
		}
		entries = append(entries, details.Entry)
	}
}

// installWaitsLocked refuses an entry of role while the old rules are not taken over. Only a
// final entry may go in before the holds, and only once the SPD is bound: it ranks last, so
// it decides no packet that an old rule decides. b.mu is held.
func (b *vppBackend) installWaitsLocked(role PolicyRole) error {
	if b.spdID == 0 {
		return b.oldErr
	}
	if b.old == nil {
		return nil
	}
	if b.old.held {
		return nil
	}
	if role == PolicyRoleCatchAll && b.old.bound {
		return nil
	}
	return vppTakeoverWaitsError(b.policyIface, errors.New("nothing stands in for the old tunnels yet"))
}

// keepOldEntryLocked makes an old entry with the content of entry one of this ze, and reports
// whether there was one. Nothing has to be sent for it then. b.mu is held.
func (b *vppBackend) keepOldEntryLocked(entry ipsec_types.IpsecSpdEntryV2) bool {
	if b.old == nil {
		return false
	}
	i := slices.Index(b.old.entries, entry)
	if i < 0 {
		return false
	}
	b.old.entries = slices.Delete(b.old.entries, i, i+1)
	return true
}

// RemoveOldPasses implements TunnelTakeover. Nothing has to go before the settlement here,
// because the holds of HoldTunnels stand where the old tunnel entries stood.
func (b *vppBackend) RemoveOldPasses() error { return nil }

// SettleOldRules implements TunnelTakeover.
//
// RFC 4301 Section 4.4.2.1: "a time interval after which an SA must be replaced with a new SA
// (and new SPI) or terminated". VPP ends no SA by time, and the IKE session of an old one was
// in the memory of the ze that is gone, so this is where it ends.
func (b *vppBackend) SettleOldRules() OldRules {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.claimsMoved {
		b.claims, b.claimsNext, b.claimsMoved = b.claimsNext, nil, false
	}
	if b.old != nil && b.old.held {
		b.old.settled = true
		if b.old.took {
			b.ownSPD = true
		}
	}
	return b.settleOldRulesLocked()
}

// settleOldRulesLocked is SettleOldRules without the end of an apply. The replay calls it
// too, and can run in the middle of one. b.mu is held.
func (b *vppBackend) settleOldRulesLocked() OldRules {
	var outcome OldRules
	outcome.Refused = b.removeUnwantedHoldsLocked()
	outcome.Holds = len(b.holdEntriesLocked())
	if b.old == nil {
		return outcome
	}
	if !b.old.held {
		outcome.Waiting = true
		return outcome
	}
	if b.old.replay {
		if _, complete := b.replayStateLocked("retry", true); !complete {
			outcome.Waiting = true
			return outcome
		}
		b.old.replay = false
	}

	// What lets packets pass goes first. A tunnel entry that went before it would open the
	// way to an old bypass behind it. What drops goes last.
	for _, action := range [...]ipsec_types.IpsecSpdAction{
		ipsec_types.IPSEC_API_SPD_ACTION_BYPASS,
		ipsec_types.IPSEC_API_SPD_ACTION_PROTECT,
		ipsec_types.IPSEC_API_SPD_ACTION_DISCARD,
	} {
		b.removeOldEntriesLocked(action, &outcome)
	}
	b.removeOldSAsLocked(&outcome)
	for i := range b.old.unread {
		outcome.Unread = append(outcome.Unread, vppUnreadText(&b.old.unread[i]))
	}
	if len(b.old.entries) == 0 && len(b.old.sas) == 0 && len(b.old.unread) == 0 {
		b.old = nil
	}
	return outcome
}

// removeOldEntriesLocked removes the old entries with action, and keeps what VPP still lists
// afterwards. Two kinds stay without a try: a final entry until this ze has one of the same
// direction and family, as long as an interface is configured, and a tunnel entry in front of
// an old bypass that VPP did not remove.
// b.mu is held.
func (b *vppBackend) removeOldEntriesLocked(action ipsec_types.IpsecSpdAction, outcome *OldRules) {
	var kept, asked []ipsec_types.IpsecSpdEntryV2
	refusals := make(map[ipsec_types.IpsecSpdEntryV2]error)
	for _, entry := range b.old.entries {
		if entry.Policy != action {
			kept = append(kept, entry)
			continue
		}
		if b.policyIface != "" && isVPPFinalEntry(&entry) && !b.holdsFinalOfLocked(&entry) {
			outcome.Waiting = true
			kept = append(kept, entry)
			continue
		}
		if action == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
			if bypass := b.oldBypassBehindLocked(&entry); bypass != nil {
				rule := vppRefusedText(&entry, errors.New("it stays, because without it the packets would meet an old entry with the action bypass that VPP did not remove"))
				// The bypass has to go first. Ze then removes this entry itself.
				rule.Fix = vppPolicyDelCommand(bypass)
				outcome.Refused = append(outcome.Refused, rule)
				kept = append(kept, entry)
				continue
			}
		}
		if err := b.sendSPDEntry(false, entry); err != nil {
			refusals[entry] = err
		}
		asked = append(asked, entry)
	}
	if len(asked) == 0 {
		return
	}

	// VPP is asked whether they are gone.
	left, err := b.entriesBesideOursLocked()
	for _, entry := range asked {
		if err != nil {
			outcome.Refused = append(outcome.Refused, vppRefusedText(&entry, err))
			kept = append(kept, entry)
			continue
		}
		key := vppSPDEntryAsDumped(entry)
		if left[key] == 0 {
			outcome.Entries++
			continue
		}
		left[key]--
		cause := refusals[entry]
		if cause == nil {
			cause = errors.New("VPP still lists it")
		}
		outcome.Refused = append(outcome.Refused, vppRefusedText(&entry, cause))
		kept = append(kept, entry)
	}
	b.old.entries = kept
}

// countSPDEntriesLocked counts the entries that VPP lists in Ze's SPD, in the form of a dump
// (vppSPDEntryAsDumped). b.mu is held.
func (b *vppBackend) countSPDEntriesLocked() (map[ipsec_types.IpsecSpdEntryV2]int, error) {
	dumped, err := b.dumpSPDEntriesLocked(b.spdID)
	if err != nil {
		return nil, err
	}
	count := make(map[ipsec_types.IpsecSpdEntryV2]int, len(dumped))
	for i := range dumped {
		count[vppSPDEntryAsDumped(ipsec_types.IpsecSpdEntryV2(dumped[i]))]++
	}
	return count, nil
}

// entriesBesideOursLocked counts the entries of Ze's SPD in VPP that this ze did not ask for,
// in the form of a dump. b.mu is held.
func (b *vppBackend) entriesBesideOursLocked() (map[ipsec_types.IpsecSpdEntryV2]int, error) {
	count, err := b.countSPDEntriesLocked()
	if err != nil {
		return nil, err
	}
	ours := slices.Collect(maps.Values(b.encapBypass))
	ours = append(ours, b.spdEntries...)
	for _, entries := range b.ikeBypass {
		ours = append(ours, entries...)
	}
	for _, entry := range ours {
		if key := vppSPDEntryAsDumped(entry); count[key] > 0 {
			count[key]--
		}
	}
	return count, nil
}

// holdsFinalOfLocked reports whether this ze has a final entry of the direction and the
// family of old. b.mu is held.
func (b *vppBackend) holdsFinalOfLocked(old *ipsec_types.IpsecSpdEntryV2) bool {
	return slices.ContainsFunc(b.spdEntries, func(entry ipsec_types.IpsecSpdEntryV2) bool {
		if !isVPPFinalEntry(&entry) {
			return false
		}
		if entry.IsOutbound != old.IsOutbound {
			return false
		}
		return entry.RemoteAddressStart.Af == old.RemoteAddressStart.Af
	})
}

// oldBypassBehindLocked answers an old bypass of an operator that is still there for
// traffic that the tunnel entry takes, or nil. Without the tunnel entry that traffic could leave in
// the clear. The entries of Ze's own IKE and ESP rank first and are hidden by nothing. b.mu
// is held.
func (b *vppBackend) oldBypassBehindLocked(tunnel *ipsec_types.IpsecSpdEntryV2) *ipsec_types.IpsecSpdEntryV2 {
	covers := vppOriginCovers(tunnel)
	for i := range b.old.entries {
		entry := &b.old.entries[i]
		if entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_BYPASS {
			continue
		}
		if isVPPFinalEntry(entry) {
			continue
		}
		if entry.Priority == vppIKEBypassPriority {
			continue
		}
		if PolicySelectorsOverlap(covers, vppOriginCovers(entry)) {
			return entry
		}
	}
	return nil
}

// removeOldSAsLocked deletes the old SAs that no entry names. A delete takes one reference of
// the SA and does not check whose, so one for an SA that an entry still names would take the
// reference of that entry. b.mu is held.
func (b *vppBackend) removeOldSAsLocked(outcome *OldRules) {
	if len(b.old.sas) == 0 {
		return
	}
	named, err := b.namedSADIDsLocked()
	if err != nil {
		var tb textbuf.Buffer
		outcome.Refused = append(outcome.Refused, LeftRule{
			Problem: tb.Int(int64(len(b.old.sas))).Str(" old IPsec SAs are still in VPP: ").Str(err.Error()).Str(vppRestartCost).String(),
			Fix:     vppcomp.RestartCommand(),
		})
		return
	}
	unread := make(map[uint32]bool)
	for i := range b.old.unread {
		unread[b.old.unread[i].entry.SaID] = true
	}
	refusals := make(map[uint32]error)
	var asked []uint32
	for _, id := range slices.Sorted(maps.Keys(b.old.sas)) {
		if named[id] {
			text := vppOldSAText(id, errors.New("an IPsec entry still names it"))
			if unread[id] {
				outcome.Unread = append(outcome.Unread, text)
				continue
			}
			outcome.Refused = append(outcome.Refused, text)
			continue
		}
		if err := b.deleteSAD(id); err != nil {
			refusals[id] = err
		}
		asked = append(asked, id)
	}
	if len(asked) == 0 {
		return
	}
	present, err := b.sadIDsInVPPLocked()
	for _, id := range asked {
		switch {
		case err != nil:
			outcome.Refused = append(outcome.Refused, vppOldSAText(id, err))
		case !present[id]:
			delete(b.old.sas, id)
			outcome.SAs++
		case refusals[id] != nil:
			outcome.Refused = append(outcome.Refused, vppOldSAText(id, refusals[id]))
		default:
			outcome.Refused = append(outcome.Refused, vppOldSAText(id, errors.New("VPP still lists it")))
		}
	}
}

// namedSADIDsLocked lists the SAs that an entry of any SPD names. b.mu is held.
func (b *vppBackend) namedSADIDsLocked() (map[uint32]bool, error) {
	held, err := b.spdIDs()
	if err != nil {
		return nil, err
	}
	named := make(map[uint32]bool)
	for spdID := range held {
		entries, err := b.dumpSPDEntriesLocked(spdID)
		if err != nil {
			return nil, err
		}
		for i := range entries {
			if entries[i].Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
				named[entries[i].SaID] = true
			}
		}
	}
	return named, nil
}

// removeOldAtCloseLocked removes the old entries when the engine ends. Nothing is bound then,
// so their order does not matter. The SPD and the old SAs follow (removeInstalled). b.mu is
// held.
func (b *vppBackend) removeOldAtCloseLocked() error {
	if b.old == nil {
		return nil
	}
	var errs []error
	for _, entry := range b.old.entries {
		if err := b.sendSPDEntry(false, entry); err != nil {
			errs = append(errs, fmt.Errorf("close: an entry of an earlier ze: %w", err))
		}
	}
	b.old.entries = nil
	return errors.Join(errs...)
}

// findOldAtCloseLocked takes over what is there for the sake of its removal, when no takeover
// could start. Ze's SPD is then not alone, or VPP gave no answer before. b.mu is held.
func (b *vppBackend) findOldAtCloseLocked() error {
	if b.spdID != 0 {
		return nil
	}
	if !errors.Is(b.oldErr, ErrTakeoverWaits) {
		return nil
	}
	held, err := b.spdIDs()
	if err != nil {
		return err
	}
	if !held[VPPSPDID] {
		return b.findOldSAsLocked()
	}
	if err := b.adoptOldSPDLocked(); err != nil {
		return err
	}
	if len(held) > 1 {
		// Ze cannot tell its own bindings from those of the other SPD. VPP takes an SPD off
		// each interface when it deletes it.
		b.spdBound = nil
	}
	return nil
}

func vppRefusedText(entry *ipsec_types.IpsecSpdEntryV2, cause error) LeftRule {
	var tb textbuf.Buffer
	tb.Str("an old IPsec entry is still in VPP, and ")
	switch entry.Policy {
	case ipsec_types.IPSEC_API_SPD_ACTION_BYPASS:
		tb.Str("lets packets pass in the clear")
	case ipsec_types.IPSEC_API_SPD_ACTION_PROTECT:
		tb.Str("sends packets into a tunnel that is gone")
	case ipsec_types.IPSEC_API_SPD_ACTION_DISCARD:
		tb.Str("drops packets")
	case ipsec_types.IPSEC_API_SPD_ACTION_RESOLVE:
		tb.Str("has an action that Ze does not use")
	default:
		// The set is open: VPP chose the number. vppReadOldEntry keeps such an entry apart.
		tb.Str("has an action that Ze does not know")
	}
	return LeftRule{Problem: tb.Str(": ").Str(cause.Error()).String(), Fix: vppPolicyDelCommand(entry)}
}

// vppUnreadText names an entry that Ze cannot read. Ze cannot write the command that removes
// it either, so the restart of VPP is what does.
func vppUnreadText(unread *vppUnreadEntry) LeftRule {
	direction := "inbound"
	if unread.entry.IsOutbound {
		direction = "outbound"
	}
	var tb textbuf.Buffer
	tb.Str("Ze cannot read one ").Str(direction).Str(" IPsec entry in SPD ").Uint32(unread.entry.SpdID).
		Str(" of VPP, with priority ").Int(int64(unread.entry.Priority)).Str(", so it stays as it is: ").
		Str(unread.cause.Error()).Str(". `vppctl show ipsec spd ").Uint32(unread.entry.SpdID).Str("` shows it")
	return LeftRule{Problem: tb.String(), Fix: vppcomp.RestartCommand()}
}

// vppRestartCost is what the restart that removes an old SA costs.
const vppRestartCost = ". Restart VPP only at a quiet time: it ends all traffic until VPP is back, and packets can pass in the clear for a moment before Ze has its rules in again"

func vppOldSAText(id uint32, cause error) LeftRule {
	var tb textbuf.Buffer
	tb.Str("the old IPsec SA ").Uint32(id).Str(" is still in VPP with its key: ").Str(cause.Error()).
		Str(". `vppctl show ipsec sa` shows it").Str(vppRestartCost)
	return LeftRule{Problem: tb.String(), Fix: vppcomp.RestartCommand()}
}

// vppTakeoverWaitsError says that Ze puts no rule in force because of cause, and that what is
// in VPP from before stays. It names no earlier ze: when VPP gave no answer, Ze does not know
// whether there was one, and in a replay the rules are those of this same ze. It keeps the
// chain of cause, so that a conflict stays one.
func vppTakeoverWaitsError(name string, cause error) error {
	var problem textbuf.Buffer
	problem.Str("vpp: Ze cannot put its IPsec rules in force yet on interface \"").Str(name).Byte('"')
	return opererr.Wrap(fmt.Errorf("%w: %w", ErrTakeoverWaits, cause), problem.String(),
		"VPP can still hold IPsec rules from before. They stay in force, and no tunnel starts until Ze can put its own beside them, so that no protected packet leaves in the clear. Ze tries again every 10 seconds. Restart VPP only when this stays: it ends all traffic until VPP is back, and packets can pass in the clear for a moment before Ze has its rules in again",
		vppcomp.RestartCommand())
}

// vppOtherSPDError says that VPP holds SPDs that Ze did not make where Ze needs its own.
func vppOtherSPDError(name string, others []uint32) error {
	var list, fix textbuf.Buffer
	for i, id := range others {
		if i > 0 {
			list.Str(", ")
			fix.Str(" && ")
		}
		list.Uint32(id)
		fix.Str("vppctl ipsec spd del ").Uint32(id)
	}
	spds := list.String()
	var problem textbuf.Buffer
	problem.Str("vpp: cannot put the IPsec rules of Ze in force on interface \"").Str(name).
		Str("\": VPP holds an IPsec SPD that Ze did not make, with the number ").Str(spds)
	return opererr.Wrap(
		fmt.Errorf("%w: vpp holds spd %s", ErrPolicyInterfaceSPDConflict, spds),
		problem.String(),
		"VPP takes one SPD for each interface, and Ze changes none that it did not make. `vppctl show ipsec spd bindings` lists the interface of each. Once the other SPD is gone, Ze goes on by itself",
		fix.String())
}
