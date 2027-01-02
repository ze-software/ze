// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- Policy ownership, one selector and several entries
// RFC: standards/rfc/short/rfc4301.md -- Section 4.4.1, the final entry of an SPD; Section 5, an unmatched packet
// Related: policy_owner.go -- the ledger these methods extend (policyOwners, claim, deleteThenRelease)
// Related: xfrm_linux.go -- InstallPolicy and RemovePolicyParams, the two callers

package dataplane

import (
	"errors"
	"fmt"
	"slices"
	"syscall"
)

// The kernel holds one policy per selector, direction and if_id, whatever the priority
// (xfrm_policy_insert_list), and Ze can want several there. The ledger keeps them in one
// list for each such identity, ordered by policyPlace: the first is in the kernel, and
// the others wait (yield). When the first goes, the next is upserted over it, in one
// kernel request (takeOver), so at no instant does the identity hold neither.
//
// Three cases fill such a list.
//
// A hub with one traffic selector for each pair of spokes. Its tunnel to spoke A has
// 10.2.0.0/16 to 10.1.0.0/16, and its tunnel to spoke B the reverse. The entry that
// hands on what B's tunnel brings (engine/child.go appendChildDeliveryPolicy) then has
// the selector of A's OUT PROTECT policy, and B's outbound forward entry that of A's FWD
// PROTECT policy. The PROTECT policy is the one a packet must meet: what B sends to A
// then goes through A's tunnel. So B's entry waits, whichever tunnel came up first.
//
// A tunnel that is down. Each tunnel that names its networks has a hold, an entry that
// drops its traffic (engine/tunnel_hold.go), on the selector of its own OUT PROTECT
// policy. The hold waits while the tunnel is up, and takes its place in the request that
// takes the tunnel out. In the hub above it comes before the entry of B that waited too.
//
// A peer that negotiates the wildcard of a family (0.0.0.0/0 to 0.0.0.0/0, any protocol,
// any port). Its PROTECT policies have the selector, direction and if_id of the final
// entry of the SPD they sit in: the node-wide catch-all at if_id 0, or the catch-all of
// the XFRM interface the peer is bound to.
//
// RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final entry that matches
// anything that is otherwise unmatched, and discards it."
// RFC 4301 Section 5: "If no policy is found in the SPD that matches a packet (for
// either inbound or outbound traffic), the packet MUST be discarded."
//
// While the PROTECT policy is live it is that lookup's final entry: it matches every
// packet the catch-all would, so no packet of that direction and family is unmatched,
// and none passes in clear, because a packet it matches leaves through the SA or
// arrives through it, or is dropped. That holds whether the catch-all discards or
// bypasses: under `unmatched bypass` the catch-all would pass only what no other entry
// matched, and the PROTECT policy leaves nothing for it. A reload that asks for the
// final entry again therefore neither replaces the PROTECT policy nor fails, and the
// PROTECT policy's row says that it stands in for the final entry
// (PolicyInfo.Displaced), so the missing catch-all row is explained.
//
// strongSwan reaches the same kernel state by another route: its kernel-netlink plugin
// keeps every policy requested for one selector and direction in a list sorted by
// priority and installs the first, and installs the next one when the first is deleted
// (src/libcharon/plugins/kernel_netlink/kernel_netlink_ipsec.c, add_policy and
// del_policy over policy_entry_t.used_by).

// policyPlace is where an entry stands among the entries of ONE selector: the lowest is
// in the kernel and the others wait. It is not the priority, which orders entries of
// different selectors: a tunnel's PROTECT policy comes before the delivery entry of
// another peer on its selector, whatever `policy-priority` the two peers have.
type policyPlace uint8

const (
	policyPlaceUnspecified policyPlace = iota
	// policyPlaceTunnel is a policy that protects: a Child SA's, or an OSPFv3 one.
	policyPlaceTunnel
	// policyPlaceOperator is an operator `vpn ipsec policy` entry, without its gates.
	policyPlaceOperator
	// policyPlaceNodeWide is any other node-wide entry, such as an interface exemption
	// (PriorityUnmatchedXFRMInterface). It yields behind tunnels and operator entries,
	// and wins over holds, delivery/forward entries, gates, and the final entry.
	policyPlaceNodeWide
	// policyPlaceHold is the entry that drops the traffic of a tunnel that is not up.
	policyPlaceHold
	// policyPlacePassOn is an entry of a Child SA that asks for no SA: its delivery entry and
	// its outbound forward entry, which hand a packet on.
	policyPlacePassOn
	// policyPlaceGate is the transit gate of an operator bypass (PriorityTransitGate).
	policyPlaceGate
	// policyPlaceFinal is the final entry of an SPD (finalEntry).
	policyPlaceFinal
)

// placeOf answers p's place. Every entry has one.
func placeOf(p *SPParams) policyPlace {
	if !p.Action.isTemplateFree() {
		return policyPlaceTunnel
	}
	if p.Role == PolicyRoleTunnelHold {
		return policyPlaceHold
	}
	if ownedEntry(*p) {
		return policyPlacePassOn
	}
	if p.Role == PolicyRoleOperator {
		// An order ends at 2147483647, so only a gate has this rank.
		if p.Priority == PriorityTransitGate {
			return policyPlaceGate
		}
		return policyPlaceOperator
	}
	if finalEntry(*p) {
		return policyPlaceFinal
	}
	return policyPlaceNodeWide
}

// sharesSelector reports whether wanted may have the selector that held has, one of the
// two in the kernel and the other waiting. What it refuses, claim answers with
// PolicyOwnedError.
func sharesSelector(held, wanted *SPParams) bool {
	heldPlace := placeOf(held)
	if heldPlace == policyPlaceUnspecified {
		return false
	}
	switch placeOf(wanted) {
	case policyPlaceTunnel:
		// RFC 4301 Section 4.4.1: "Thus, a user or administrator MUST be able to order
		// the entries to express a desired access control policy."
		//
		// Another peer's tunnel, or an operator entry, would be one kernel policy with
		// this one, so no order between them could be kept.
		return heldPlace > policyPlaceOperator
	case policyPlacePassOn:
		// RFC 4301 Section 5: "If no policy is found in the SPD that matches a packet
		// (for either inbound or outbound traffic), the packet MUST be discarded."
		//
		// An allow of a peer may wait behind a tunnel or a hold, and never share with the
		// final entry: it would be a bypass of everything in the place of that entry. No
		// Child SA builds one on the wildcard (engine/child.go
		// appendChildDeliveryPolicy, appendChildOutboundForwardPolicy), so this refuses
		// only a Ze defect.
		if heldPlace == policyPlaceOperator {
			return wanted.Dir == SADirOut
		}
		return heldPlace != policyPlaceFinal && heldPlace != policyPlacePassOn
	case policyPlaceOperator:
		// RFC 4301 Section 4.4.1: "An SPD must discriminate among traffic that is afforded
		// IPsec protection and traffic that is allowed to bypass IPsec."
		//
		// An operator entry shares with no tunnel, hold or forward entry of a peer: in its
		// place it would replace the peer's PROTECT policy, and behind it the disposition
		// that was asked for would not count. The delivery entry only hands on what no
		// other entry decides, so an operator entry on its selector comes before it.
		if heldPlace == policyPlacePassOn {
			return held.Dir == SADirOut
		}
		return !ownedEntry(*held)
	case policyPlaceHold:
		// RFC 4301 Section 4.4.1, as for a tunnel: the operator's entry decides its traffic.
		return heldPlace != policyPlaceOperator
	case policyPlaceGate:
		// A gate passes only what no other entry decides, so it waits behind any of them.
		return true
	case policyPlaceNodeWide:
		// policyPlace orders policyPlaceNodeWide (such as an interface exemption at
		// PriorityUnmatchedXFRMInterface) after tunnels and operator entries and before
		// holds, delivery/forward entries, gates, and the final entry (waitsBehind and
		// putLocked via placeOf), so it yields behind tunnels and operators and wins over
		// holds, delivery/forward entries, gates, and the final entry.
		return true
	case policyPlaceFinal:
		return heldPlace != policyPlacePassOn
	case policyPlaceUnspecified:
		return false
	}
	return false
}

// DisplacedFinalEntry names the final entry of an SPD that a peer's PROTECT policy or an
// operator's wildcard entry stands in for, or the hold that a tunnel stands in for: the entry Ze was asked to hold on the policy's
// own selector, which the kernel cannot hold beside it. Role is PolicyRoleUnspecified
// when the policy stands in for none, and Action is then meaningless.
type DisplacedFinalEntry struct {
	Role   PolicyRole
	Action SPAction
}

// Held reports whether the policy stands in for a final entry or a hold.
func (d DisplacedFinalEntry) Held() bool {
	return d.Role != PolicyRoleUnspecified
}

// errAnotherEntryHolds answers a delete at a selector where the kernel holds another
// entry of Ze and the one to delete is not recorded. It wraps ENOENT, which is the fact
// the kernel would report for a policy that is already gone, so a caller reads it as it
// reads a kernel delete of a missing policy.
var errAnotherEntryHolds = fmt.Errorf("another entry of Ze holds this selector and the one to remove is not there: %w", syscall.ENOENT)

// finalEntry reports whether p is the final entry of an SPD: the node-wide catch-all,
// an XFRM interface's catch-all, or OSPFv3 RFC 4552's per-interface protocol-89
// catch-all. The role decides, as it does for the ICMP yield
// (catchAllYieldsToICMPErrorCheck): an operator may write a wildcard entry of their
// own, and that entry is an order of theirs, never the nominal final entry.
func finalEntry(p SPParams) bool {
	if ownedEntry(p) {
		return false
	}
	return p.Role == PolicyRoleCatchAll || p.Role == PolicyRoleInterfaceCatchAll || p.Role == PolicyRoleOSPFCatchAll
}

// yield reports whether p must NOT be written to the kernel because an entry that comes
// before it holds p's selector, and records p as waiting there. The caller makes no
// kernel call and answers success: p is in force once the entries before it are gone
// (takeOver).
//
// It answers false for every other case, and the caller MUST then ask claim: no entry
// comes before p, or p may not have this selector (sharesSelector), which claim refuses.
//
// The record replaces an earlier one of the same installer, so a reload that changes
// `unmatched`, or a rekey, changes the entry that is put in later.
func (o *policyOwners) yield(p SPParams) bool {
	key := policyKey(p)

	o.mu.Lock()
	defer o.mu.Unlock()
	if o.refusalLocked(key, &p) != nil {
		return false
	}
	if !waitsBehind(o.lists[key], &p) {
		return false
	}
	o.putLocked(key, p)
	return true
}

// waitsBehind reports whether an entry of list comes before p. The list is ordered, so
// its first entry answers. Two peers can want the same hold: the second one waits, and the
// selector keeps a hold until the last of them goes.
func waitsBehind(list []SPParams, p *SPParams) bool {
	if len(list) == 0 {
		return false
	}
	first := &list[0]
	if placeOf(first) < placeOf(p) {
		return true
	}
	if placeOf(first) != policyPlaceHold {
		return false
	}
	return placeOf(p) == policyPlaceHold && !sameEntry(first, p)
}

// takeOver handles the delete of p when p is in the kernel and another entry waits for
// its selector. handled is false when it does not apply, and the caller MUST then run
// deleteThenRelease: nothing waits behind p, p itself waits, Ze records nothing on the
// selector, or another installer holds it, which deleteThenRelease refuses.
//
// install is called with the next entry of the list, and MUST upsert it: the kernel
// replaces p with it in one request, so the lookup always holds one of the two. p's
// record goes only once install succeeded. On a failure the kernel still holds p and
// the list is as it was, and the error is returned: the caller keeps the policy as not
// removed and tries again. A PROTECT policy never waits, so no entry put in here names a
// tunnel endpoint that a MOBIKE move could have changed since it was recorded.
//
// When p is not recorded and the entry in the kernel is one it may share the selector
// with (missingEntry), a kernel delete would remove that entry. install is not called,
// and errAnotherEntryHolds (ENOENT) is returned.
//
// The lock spans install for the reason deleteThenRelease gives for del: check, kernel
// request and record are one step.
func (o *policyOwners) takeOver(p SPParams, install func(next SPParams) error) (handled bool, err error) {
	key := policyKey(p)

	o.mu.Lock()
	defer o.mu.Unlock()
	list := o.lists[key]
	at := entryIndex(list, &p)
	if at < 0 {
		missing := missingEntry(key, list, &p)
		if errors.Is(missing, errAnotherEntryHolds) {
			return true, missing
		}
		return false, nil
	}
	if at > 0 {
		return false, nil
	}
	if len(list) == 1 {
		return false, nil
	}
	if installErr := install(list[1]); installErr != nil {
		return true, installErr
	}
	o.dropLocked(key, 0)
	return true, nil
}

// missingEntry answers the delete of p where list does not record p: nil when Ze records
// nothing on the selector, so the kernel may be asked; errAnotherEntryHolds when the entry
// in the kernel is one that p may share the selector with, which is ordinary: p left
// before it, and is removed again; and PolicyOwnedError for one that p may not share it
// with, which is an installer reaching for what another one has.
func missingEntry(key policySelectorKey, list []SPParams, p *SPParams) error {
	if len(list) == 0 {
		return nil
	}
	held := &list[0]
	if sharesSelector(held, p) {
		return errAnotherEntryHolds
	}
	return policyOwnedError(key, held, p)
}

// sameEntry reports whether a and b are one entry of a selector's list: the same place,
// and for an entry a peer installed the same owner. One peer can want both a PROTECT
// policy and a delivery entry on a selector, when two of its own traffic selectors are
// the reverse of each other, and those are two entries.
func sameEntry(a, b *SPParams) bool {
	if placeOf(a) != placeOf(b) {
		return false
	}
	if !ownedEntry(*a) {
		return true
	}
	return a.Owner == b.Owner
}

// entryIndex answers where list records p, or -1.
func entryIndex(list []SPParams, p *SPParams) int {
	for i := range list {
		if sameEntry(&list[i], p) {
			return i
		}
	}
	return -1
}

// refusalLocked answers the refusal of p at key, or nil when p may have the selector
// beside every entry recorded there. The caller holds o.mu.
func (o *policyOwners) refusalLocked(key policySelectorKey, p *SPParams) *PolicyOwnedError {
	list := o.lists[key]
	for i := range list {
		if sameEntry(&list[i], p) {
			continue
		}
		if sharesSelector(&list[i], p) {
			continue
		}
		return policyOwnedError(key, &list[i], p)
	}
	return nil
}

// putLocked records p in the list of key: in place of the entry it replaces, or at the
// index its place gives it. The caller holds o.mu.
func (o *policyOwners) putLocked(key policySelectorKey, p SPParams) {
	list := o.lists[key]
	if at := entryIndex(list, &p); at >= 0 {
		list[at] = p
		return
	}
	at := 0
	for at < len(list) && placeOf(&list[at]) <= placeOf(&p) {
		at++
	}
	if o.lists == nil {
		o.lists = make(map[policySelectorKey][]SPParams)
	}
	o.lists[key] = slices.Insert(list, at, p)
}

// dropLocked forgets the entry at index at of key's list. The caller holds o.mu.
func (o *policyOwners) dropLocked(key policySelectorKey, at int) {
	list := slices.Delete(o.lists[key], at, at+1)
	if len(list) == 0 {
		delete(o.lists, key)
		return
	}
	o.lists[key] = list
}
