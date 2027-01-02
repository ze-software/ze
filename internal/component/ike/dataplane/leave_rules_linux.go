// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions: the rules that outlive ze
// Overview: leave_rules.go -- RulesLeaver, the contract that this file implements
// Related: xfrm_linux.go -- RemovePolicyParams, which asks ruleStaysLocked
// Related: policy_index_linux.go -- markedRole, which tells an entry of IPsec from one of OSPFv3
// Related: takeover_linux.go -- kernelOldRules.before, what LeaveOldRules gives back

//go:build linux

package dataplane

import (
	"errors"
	"fmt"
	"maps"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

var _ RulesLeaver = (*xfrmBackend)(nil)

// LeaveRules implements RulesLeaver. The forwarding default of the namespace stays as well,
// because the engine releases it only after the last policy went.
func (b *xfrmBackend) LeaveRules() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rulesStay = true
}

// LeaveOldRules implements RulesLeaver. No tunnel of this engine is in, because no peer starts
// before the engine is in service. An old entry of an XFRM interface can go again, with those that
// the engine takes out itself.
func (b *xfrmBackend) LeaveOldRules() (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.old.listed && !b.old.found {
		return false, nil
	}
	b.rulesStay = true
	var errs []error
	before := b.old.before
	was := make(map[policySelectorKey]struct{}, before.count())
	for _, policies := range [...][]netlink.XfrmPolicy{before.drops, before.tunnels, before.passes} {
		for i := range policies {
			old := &policies[i]
			was[b.oldPolicyKey(old)] = struct{}{}
			// It needs the mark of IPsec and no role. Another policy can have its index by now.
			if err := b.writePolicyLocked(old, PolicyRoleUnspecified); err != nil {
				errs = append(errs, fmt.Errorf("put the entry %s -> %s of before back: %w", old.Src, old.Dst, err))
			}
		}
	}
	var passes, drops []SPParams
	for key, list := range b.policies.wanted() {
		inForce := &list[0]
		if !b.ruleStaysLocked(inForce.Role) {
			continue // The engine takes it out itself, or it is one of OSPFv3.
		}
		if _, replaced := was[key]; replaced {
			continue
		}
		if inForce.Action == SPActionDiscard {
			drops = append(drops, *inForce)
		} else {
			passes = append(passes, *inForce)
		}
	}
	if b.forwardDefault != nil {
		if err := b.restoreForwardDefaultLocked(nil, b.forwardDefault.original); err != nil {
			errs = append(errs, err)
		}
	}
	for _, entries := range [...][]SPParams{passes, drops} {
		for i := range entries {
			if err := deleteKernelEntry(&entries[i]); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return true, errors.Join(errs...)
}

// wanted answers the list of each selector. The caller MUST hold the lock of the backend, and
// change no list.
func (o *policyOwners) wanted() map[policySelectorKey][]SPParams {
	o.mu.Lock()
	defer o.mu.Unlock()
	return maps.Clone(o.lists)
}

func deleteKernelEntry(p *SPParams) error {
	policy, err := xfrmPolicyFromParams(*p)
	if err != nil {
		return err
	}
	if err := xfrmPolicyDel(policy); err != nil && !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("delete the entry %s -> %s: %w", p.Src, p.Dst, err)
	}
	return nil
}

// StopLeavesRules implements RulesLeaver. The kernel forwards on after Ze has stopped, so an
// operator who stops Ze gets the traffic back.
func (b *xfrmBackend) StopLeavesRules() bool { return false }

// ruleStaysLocked reports whether a policy of role outlives the engine. The entries of XFRM
// interfaces do not: an IPv6 one depends on a firewall table that leaves with Ze, and the
// interface itself drops a packet without an SA. The caller holds b.mu.
func (b *xfrmBackend) ruleStaysLocked(role PolicyRole) bool {
	if !b.rulesStay {
		return false
	}
	if role == PolicyRoleInterfaceCatchAll {
		return false
	}
	if role == PolicyRoleInterfaceExemption {
		return false
	}
	return markedRole(role)
}
