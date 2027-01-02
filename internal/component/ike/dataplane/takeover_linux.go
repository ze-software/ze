// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions: the rules that outlive ze
// Overview: takeover.go -- TunnelTakeover, the contract that this file implements
// Related: kernel_rules_linux.go -- findKernelRules and sasOfTunnels, which find the old rules
// Related: policy_index_linux.go -- the index that says "Ze's", and never "old"
// Related: xfrm_linux.go -- InstallPolicy, which asks installWaitsLocked
// Related: xfrm_forward_default_linux.go -- ApplyForwardDefault, which asks for what was found here
// RFC: standards/rfc/short/rfc4301.md -- Section 4.4.1, the order of the SPD entries

//go:build linux

package dataplane

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var _ TunnelTakeover = (*xfrmBackend)(nil)

// kernelOldRules is what an earlier engine left in the kernel, and how far the takeover is. Its
// zero value is a backend whose takeover nobody asked for yet, such as one that OSPFv3 loaded.
//
// The kernel gives a policy that replaces another one the index of that one. So an index says
// that a policy is Ze's, and the ledger (xfrmBackend.policies) says which is new: an old policy
// has a successor when the ledger has an entry on its selector.
type kernelOldRules struct {
	// listed says that the kernel answered, and waits is why it did not. At most one is set.
	listed bool
	waits  error
	// found says that there were rules, also after they went.
	found bool
	// before has each of them as it was found, also after it went (LeaveOldRules).
	before kernelRules
	// rules and sas are what is left of them. A settlement makes new lists, and never changes
	// those that before shares.
	rules kernelRules
	sas   []netlink.XfrmState
	// entriesGone and sasGone count what went since the last settlement.
	entriesGone, sasGone int
	// passRefused is why an old entry that lets packets pass is still there.
	passRefused error
	// wanted are the selectors of the operator entries of the configuration. An old entry on one
	// of them stays until its successor is in.
	wanted map[policySelectorKey]struct{}
}

// HoldTunnels implements TunnelTakeover. The holds of this backend are entries of the engine, so
// this call makes none. It looks for the rules of an earlier engine and deletes its SAs, before
// the first new rule can replace the one policy that names an SA.
//
// The rules of another Ze that runs are not old. The takeover then waits until that one ends.
func (b *xfrmBackend) HoldTunnels(_ []HeldPeer, operator []SPParams) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.old.wanted = make(map[policySelectorKey]struct{}, len(operator))
	for i := range operator {
		b.old.wanted[policyKey(operator[i])] = struct{}{}
	}
	if b.old.listed {
		return false, nil
	}
	if b.old.waits = b.rulesInUseLocked(); b.old.waits != nil {
		return false, b.old.waits
	}
	if err := b.listOldRulesLocked(); err != nil {
		b.old.waits = kernelNotListedError(err)
		return false, b.old.waits
	}
	b.old.listed = true
	// The settlement tries an SA that is refused here again, and reports it.
	b.removeOldSAsLocked(&OldRules{})
	return b.old.found, nil
}

// takeoverRulesHolder is findRulesHolder. A test replaces it.
var takeoverRulesHolder = findRulesHolder

// rulesSignLooks is how often a takeover tries for the name while nobody answers on it.
const rulesSignLooks = 2

// rulesInUseLocked takes the sign, and answers the refusal to take the rules over while another Ze
// has it. The name comes before the list of the rules: an engine that comes back in between would
// find the name free, and its new rules would count as old ones.
//
// A holder that is neither root nor the user of Ze stops nothing, so that no other user of the
// host can block IPsec with the name. b.mu is held.
func (b *xfrmBackend) rulesInUseLocked() error {
	for range rulesSignLooks {
		// refuse-by-default: guards HoldTunnels -- this Ze has the name, so what is there is old
		if b.sign.take() {
			return nil
		}
		holder, held := takeoverRulesHolder()
		if !held {
			if b.sign != nil {
				// Another engine gave the name back just now, or does not listen on it yet.
				time.Sleep(rulesSignPause)
			}
			continue
		}
		// refuse-by-default: guards HoldTunnels -- anybody can take the name, and AwaitRulesSign logged who has it
		if !holder.Trusted {
			return nil
		}
		// Asked again, because the goroutine of the sign can have taken the name just now.
		// refuse-by-default: guards HoldTunnels -- the holder is this Ze itself
		if b.sign.taken() {
			return nil
		}
		return kernelInUseError(holder)
	}
	return nil
}

// listOldRulesLocked records the old rules. It changes nothing in the kernel. b.mu is held.
func (b *xfrmBackend) listOldRulesLocked() error {
	rules, err := findKernelRules()
	if errors.Is(err, unix.EPROTONOSUPPORT) {
		// A kernel without XFRM holds no policy.
		return nil
	}
	if err != nil {
		return err
	}
	sas, err := sasOfTunnels(rules.tunnels)
	if err != nil {
		return err
	}
	b.old.rules, b.old.before, b.old.sas, b.old.found = rules, rules, sas, rules.count() > 0
	return nil
}

// installWaitsLocked refuses the entry p while it has to wait for the takeover: every entry of
// IPsec until the kernel listed the old rules, and then the hold that would replace an old tunnel
// entry, until the last old entry that lets packets pass is gone. That hold ranks behind such an
// entry, and the tunnel entry may stand before it. An entry of OSPFv3 never waits. b.mu is held.
func (b *xfrmBackend) installWaitsLocked(p *SPParams) error {
	if !markedRole(p.Role) {
		return nil
	}
	if b.old.waits != nil {
		return b.old.waits
	}
	if b.old.passRefused == nil {
		return nil
	}
	if p.Role != PolicyRoleTunnelHold {
		return nil
	}
	key := policyKey(*p)
	for i := range b.old.rules.tunnels {
		if b.oldPolicyKey(&b.old.rules.tunnels[i]) == key {
			return b.old.passRefused
		}
	}
	return nil
}

// removalWaitsLocked reports whether an entry of role is not Ze's to remove, because the takeover
// waits. Nothing of this engine is in the kernel then (installWaitsLocked), and a delete goes by
// the selector, so it would take out the rule of another engine. b.mu is held.
func (b *xfrmBackend) removalWaitsLocked(role PolicyRole) bool {
	return b.old.waits != nil && markedRole(role)
}

// RemoveOldPasses implements TunnelTakeover.
func (b *xfrmBackend) RemoveOldPasses() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.old.waits != nil {
		return b.old.waits
	}
	b.removeOldPassesLocked(&OldRules{})
	return b.old.passRefused
}

func (b *xfrmBackend) removeOldPassesLocked(outcome *OldRules) {
	b.removeOldPoliciesLocked(&b.old.rules.passes, outcome)
	b.old.passRefused = nil
	if len(outcome.Refused) > 0 {
		b.old.passRefused = kernelPassStaysError(outcome.Refused)
	}
}

// SettleOldRules implements TunnelTakeover. What lets packets pass went in RemoveOldPasses, and
// is asked for again here: while one of them is left, no tunnel entry may leave its place. What
// drops goes last, so that no packet meets the order of the old rules with a gap in it.
func (b *xfrmBackend) SettleOldRules() OldRules {
	b.mu.Lock()
	defer b.mu.Unlock()
	var outcome OldRules
	if b.old.waits != nil {
		outcome.Waiting = true
		return outcome
	}
	b.removeOldPassesLocked(&outcome)
	if b.old.passRefused == nil {
		b.removeOldPoliciesLocked(&b.old.rules.tunnels, &outcome)
		b.removeOldPoliciesLocked(&b.old.rules.drops, &outcome)
	}
	b.removeOldSAsLocked(&outcome)
	outcome.Entries, outcome.SAs = b.old.entriesGone, b.old.sasGone
	b.old.entriesGone, b.old.sasGone = 0, 0
	return outcome
}

// removeOldPoliciesLocked deletes each policy of policies that has no successor, and leaves in
// policies those that have to be tried again. One with a successor is not old any more. The
// ledger is asked right before the delete, which goes by index: once a successor is in, the old
// index names that one. b.mu is held.
func (b *xfrmBackend) removeOldPoliciesLocked(policies *[]netlink.XfrmPolicy, outcome *OldRules) {
	var left []netlink.XfrmPolicy
	for i := range *policies {
		p := &(*policies)[i]
		key := b.oldPolicyKey(p)
		if b.policies.wants(key) {
			continue
		}
		if _, wanted := b.old.wanted[key]; wanted {
			outcome.Waiting = true
			left = append(left, *p)
			continue
		}
		err := xfrmPolicyDel(p)
		if errors.Is(err, unix.ENOENT) {
			err = nil // "Not there" is what was asked for.
		}
		if err == nil {
			b.old.entriesGone++
			continue
		}
		left = append(left, *p)
		outcome.Refused = append(outcome.Refused, b.oldPolicyText(p, err))
	}
	*policies = left
}

// removeOldSAsLocked deletes the SAs of the earlier engine, and keeps those that the kernel
// refused to delete for the next call. b.mu is held.
func (b *xfrmBackend) removeOldSAsLocked(outcome *OldRules) {
	var left []netlink.XfrmState
	for i := range b.old.sas {
		s := &b.old.sas[i]
		err := deleteKernelSA(s)
		if err == nil {
			b.old.sasGone++
			continue
		}
		left = append(left, *s)
		outcome.Refused = append(outcome.Refused, oldSAText(s, err))
	}
	b.old.sas = left
}

// wants reports whether Ze has an entry on the selector key.
func (o *policyOwners) wants(key policySelectorKey) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.lists[key]) > 0
}

// oldPolicyKey is the selector of a listed policy, as the ledger has it.
func (b *xfrmBackend) oldPolicyKey(p *netlink.XfrmPolicy) policySelectorKey {
	info := b.policyInfoFromKernel(p)
	return policyKey(info.selector())
}

func (b *xfrmBackend) oldPolicyText(p *netlink.XfrmPolicy, cause error) LeftRule {
	info := b.policyInfoFromKernel(p)
	selector := info.selector()
	does := "drops"
	switch info.Action {
	case SPActionBypass:
		does = "lets pass"
	case SPActionProtect:
		does = "sends into a tunnel that is gone"
	case SPActionDiscard, SPActionResolve: // The kernel lists no resolve.
	}
	var problem textbuf.Buffer
	problem.Str("the Linux kernel still has an IPsec entry of an earlier Ze, which ").Str(does).
		Str(" what goes from ").Str(p.Src.String()).Str(" to ").Str(p.Dst.String()).
		Str(" (").Str(XFRMDirKeyword(info.Dir)).Str("): ").Str(cause.Error())
	return LeftRule{Problem: problem.String(), Fix: "sudo " + XFRMPolicyDeleteCommand(&selector)}
}

func oldSAText(s *netlink.XfrmState, cause error) LeftRule {
	var problem, fix textbuf.Buffer
	problem.Str("the Linux kernel still has an IPsec SA of an earlier Ze, with its key: ").Str(cause.Error())
	fix.Str("sudo ip xfrm state delete src ").Str(s.Src.String()).Str(" dst ").Str(s.Dst.String()).
		Str(" proto ").Str(s.Proto.String()).Str(" spi 0x").Hex(binary.BigEndian.AppendUint32(nil, uint32(s.Spi)))
	return LeftRule{Problem: problem.String(), Fix: fix.String()}
}

// kernelNotListedError says that Ze puts no rule in force because the kernel did not say what it
// holds from before. So Ze does not know either whether anything drops the traffic of the tunnels
// meanwhile, and the message says both.
func kernelNotListedError(cause error) error {
	why := "Until Ze can read them it puts no rule in, starts no tunnel and refuses a commit that changes `vpn ipsec` and does not delete it. It cannot tell which of these is true now. If the kernel holds the rules of an earlier Ze, they stay in force and drop the traffic of its tunnels. If the kernel holds none, all traffic leaves in the clear, that of the tunnels too. Ze tries again every 10 seconds"
	fix := "sudo dmesg --level=err,warn"
	if errors.Is(cause, unix.EPERM) || errors.Is(cause, unix.EACCES) {
		why = "Ze runs without the capability CAP_NET_ADMIN. The command below gives it to Ze, and a container has to get NET_ADMIN as well. " + why
		fix = privilege.CapabilityRemedy("CAP_NET_ADMIN")
	}
	return opererr.Wrap(fmt.Errorf("%w: %w", ErrTakeoverWaits, cause),
		"Ze cannot read the IPsec rules of the Linux kernel", why, fix)
}

// kernelInUseError says that another Ze uses the rules. It wraps a RulesInUseError, by which the
// engine tells rules of a running Ze from old ones.
func kernelInUseError(holder RulesHolder) error {
	return opererr.Wrap(fmt.Errorf("%w: %w", ErrTakeoverWaits, &RulesInUseError{Holder: holder}),
		"Ze starts no IPsec tunnel, because another Ze uses the IPsec rules of this Linux kernel: "+holder.String(),
		"The kernel has one set of IPsec rules for each network namespace, so only one Ze can run IPsec there. Ze leaves every rule of the other one as it is. Until that one ends, no tunnel starts here, and a commit that changes `vpn ipsec` is refused, unless it deletes it. Until then nothing protects the traffic of the tunnels in this configuration, unless a rule of the other Ze names it. Stop one of the two, or run `delete vpn ipsec` and `commit` in this one. Ze looks again every 10 seconds, and goes on by itself when the other one has ended",
		holderFix(holder))
}

// kernelPassStaysError says that the tunnels wait for an old entry that lets packets pass. It
// names the first one. The next try names the next one.
func kernelPassStaysError(refused []LeftRule) error {
	return opererr.Wrap(ErrTakeoverWaits,
		"an IPsec rule of an earlier Ze still lets packets pass, and the configuration does not ask for it",
		refused[0].Problem+". No tunnel starts until it is gone, because traffic of a tunnel could meet it and leave in the clear. The old entries of the tunnels drop that traffic until then. Ze tries again every 10 seconds",
		refused[0].Fix)
}

// TunnelInForce implements TunnelTakeover. A hold of this backend stays beside its tunnel, and the
// ledger puts the one or the other into the kernel.
func (b *xfrmBackend) TunnelInForce(_ string, _ []SPParams) error { return nil }

// Holds implements TunnelTakeover. The engine has the record of the holds itself.
func (b *xfrmBackend) Holds() ([]TunnelHold, []LeftRule) { return nil, nil }
