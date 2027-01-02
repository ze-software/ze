// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions: the rules that outlive ze
// Overview: leave_rules.go -- RulesLeaver, the contract that this file implements
// Related: vpp.go -- RemoveSA and Close, which ask rulesStay
// Related: vpp_policy.go -- RemovePolicyParams, which asks it too
// Related: vpp_takeover.go -- how the next ze takes over what stays, and adoptOldSPDLocked, which records vppFoundRules

//go:build ze_vpp

package dataplane

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"go.fd.io/govpp/binapi/ipsec_types"

	"github.com/ze-software/ze/internal/core/textbuf"
)

var _ RulesLeaver = (*vppBackend)(nil)

// vppFoundRules is what an earlier ze had in VPP when this one started. Nothing changes it.
type vppFoundRules struct {
	entries []ipsec_types.IpsecSpdEntryV2
	// bound are the interfaces where its SPD judged packets.
	bound []uint32
}

// LeaveRules implements RulesLeaver. VPP then holds what it holds after a kill: the SPD on its
// interface, every entry, and the SAs that the tunnel entries name.
func (b *vppBackend) LeaveRules() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rulesStay = true
}

// LeaveOldRules implements RulesLeaver. VPP takes no tunnel entry without its SA, and the
// settlement deleted the old SAs. So an old tunnel entry that is gone comes back as one that
// drops, at the same rank. The entries of this ze for IKE stay, because they decide nothing else.
func (b *vppBackend) LeaveOldRules() (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.found == nil {
		// Without an old SPD either VPP gave no answer, and this ze put nothing in, or every rule
		// there is one of this ze.
		b.rulesStay = !b.ownSPD
		return b.rulesStay, nil
	}
	b.rulesStay = true
	var errs []error
	inVPP, err := b.countSPDEntriesLocked()
	if err != nil {
		return true, err
	}
	// Restore missing old entries before touching interface bindings: DISCARD (and
	// missing PROTECT turned into DISCARD) first, then BYPASS.
	was := make(map[ipsec_types.IpsecSpdEntryV2]bool, len(b.found.entries))
	for _, passes := range [...]bool{false, true} {
		for i := range b.found.entries {
			old := b.found.entries[i]
			if (old.Policy == ipsec_types.IPSEC_API_SPD_ACTION_BYPASS) != passes {
				continue
			}
			if old.Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT && inVPP[vppSPDEntryAsDumped(old)] == 0 {
				old.Policy, old.SaID = ipsec_types.IPSEC_API_SPD_ACTION_DISCARD, 0
			}
			listed := vppSPDEntryAsDumped(old)
			was[listed] = true
			if inVPP[listed] > 0 {
				continue
			}
			if err := b.sendSPDEntry(true, old); err != nil {
				errs = append(errs, fmt.Errorf("put an entry of before back: %w", err))
				continue
			}
			inVPP[listed]++
		}
	}
	// Re-bind every interface from before that is no longer bound BEFORE unbinding
	// any interface added by this startup, so VPPSPDID is never left bound to 0 interfaces.
	for _, swIfIndex := range b.found.bound {
		if b.spdBound[swIfIndex] {
			continue
		}
		var name textbuf.Buffer
		name.Str("sw_if_index ").Uint32(swIfIndex)
		if err := b.bindSPDToInterface(name.String(), swIfIndex); err != nil {
			errs = append(errs, err)
		}
	}
	for _, swIfIndex := range slices.Sorted(maps.Keys(b.spdBound)) {
		if slices.Contains(b.found.bound, swIfIndex) {
			continue
		}
		if err := b.unbindSPD(swIfIndex); err != nil {
			errs = append(errs, err)
		}
	}
	// Remove new entries not in b.found.entries: BYPASS first, then DISCARD.
	for _, action := range [...]ipsec_types.IpsecSpdAction{
		ipsec_types.IPSEC_API_SPD_ACTION_BYPASS, ipsec_types.IPSEC_API_SPD_ACTION_DISCARD,
	} {
		for i := range b.spdEntries {
			entry := b.spdEntries[i]
			if entry.Policy != action {
				continue
			}
			if was[vppSPDEntryAsDumped(entry)] {
				continue
			}
			if err := b.sendSPDEntry(false, entry); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return true, errors.Join(errs...)
}

// StopLeavesRules implements RulesLeaver. Ze ends its VPP when it stops.
func (b *vppBackend) StopLeavesRules() bool { return true }

// endRulesLocked is the part of Close that VPP sees: it takes out everything that this ze, or
// an earlier one, has in VPP, unless the rules stay. b.mu is held.
func (b *vppBackend) endRulesLocked() error {
	if b.rulesStay {
		return nil
	}
	var errs []error
	if err := b.findOldAtCloseLocked(); err != nil {
		errs = append(errs, fmt.Errorf("close: what an earlier ze left: %w", err))
	}
	if err := b.removeInstalled(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
