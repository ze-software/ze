// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- XFRM kernel backend
// RFC: standards/rfc/short/rfc4301.md -- SPD entries are keyed by their selector
// Related: policy_final.go -- which entry of one selector is in the kernel and which waits (yield, takeOver)
// Related: xfrm_linux.go -- the backend that claims and releases through this registry

package dataplane

import (
	"errors"
	"net"
	"sync"
	"syscall"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// policySelectorKey is everything the kernel uses to tell one policy from another.
//
// It mirrors the fields xfrmPolicyFromParams writes into the netlink attribute selector, because
// the kernel identifies a policy by its whole selector and by nothing else
// (net/xfrm/xfrm_policy.c, xfrm_policy_bysel_ctx). Two SPParams that agree on every
// field below describe ONE kernel policy, whoever installed them.
//
// The template is deliberately absent. Tunnel endpoints, reqid and priority do not
// participate in the kernel's identity, so two peers whose templates differ still
// collide, and that collision is exactly what this key exists to detect.
type policySelectorKey struct {
	src        string
	dst        string
	dir        SADir
	upperProto uint8
	srcPort    PortMatch
	dstPort    PortMatch
	ifIndex    int
	ifID       uint32
}

func policyKey(p SPParams) policySelectorKey {
	// selFromPolicy selects the destination's family, defaulting to IPv4.
	ipv6 := false
	if p.Dst != nil {
		ipv6 = len(p.Dst.IP) > net.IPv4len && p.Dst.IP.To4() == nil
	}
	return policySelectorKey{
		src:        cidrKey(p.Src, ipv6),
		dst:        cidrKey(p.Dst, ipv6),
		dir:        p.Dir,
		upperProto: p.UpperProto,
		srcPort:    p.SrcPort,
		dstPort:    p.DstPort,
		ifIndex:    p.IfIndex,
		ifID:       p.IfID,
	}
}

// cidrKey materializes a nil selector in the family the kernel writer chooses.
// Explicit /0 prefixes retain their family and compare equal to that wildcard.
func cidrKey(n *net.IPNet, ipv6 bool) string {
	if n == nil {
		if ipv6 {
			return "::/0"
		}
		return "0.0.0.0/0"
	}
	return n.String()
}

// policyOwners records every policy Ze wants in the kernel, in one ordered list for each
// kernel identity (policySelectorKey), so a backend that UPSERTS can still refuse a
// takeover and can put the next entry in when the first goes.
//
// SPParams.Owner carries the reason the refusal exists: a peer's policy has no per-peer
// identity in the kernel, so two site-to-site peers negotiating 0.0.0.0/0 install one
// policy between them. The upsert xfrmBackend.InstallPolicy needs for a Child SA rekey
// then lets the second peer to establish capture the first peer's traffic, and lets
// either peer's teardown blackhole the survivor.
//
// A node-wide template-free entry (a catch-all, an operator BYPASS or DISCARD, an
// interface exemption) belongs to no peer: two node-wide installs of one selector are one
// installer re-asserting its entry. The entries of a peer that ask for no SA are owned
// (ownedEntry): a tunnel Child SA's outbound forward allow and its delivery allow
// (engine/child.go childOutboundForwardPolicy, appendChildDeliveryPolicy), and the hold
// that drops the traffic of its tunnel while that is down (engine/tunnel_hold.go).
//
// The kernel tells policies apart by selector, direction and if_id and never by action
// or priority (xfrm_policy_insert_list), so entries of different jobs meet on one
// identity. An operator entry's transit gate can name the selector of a peer's OUT
// PROTECT policy, and its upsert would then replace the PROTECT with an allow, so the
// peer's traffic would leave in clear: the gate waits. sharesSelector (policy_final.go) says which two
// may have one selector. What may not is refused, by claim on an install and by
// deleteThenRelease on a delete:
//
//   - two tunnels of two peers;
//   - an operator entry at the selector of a peer's tunnel, hold or forward entry, and
//     the reverse. An interface exemption, a gate of an operator entry and the final
//     entry of an SPD may wait there (an interface exemption ranks ahead of a hold,
//     delivery or forward entry), and an operator entry may have the selector of a
//     delivery entry.
//
// What may is one list. Its first entry is in the kernel, and the others wait: the
// backend asks yield before claim, and takeOver before deleteThenRelease.
//
// The list keeps each entry as it was asked for, with the role and SPD name the
// installer gave it, so a read can say which job and which SPD each kernel row has. An
// entry that goes into the kernel is recorded by label once the kernel accepted it, and
// dropped once the kernel confirmed the removal. The one entry recorded before the
// kernel answered is a peer's, by claim, and InstallPolicy releases it when the kernel
// refused. So outside such an install the first entry of each list is what the kernel
// holds.
//
// Safe for concurrent use: one PeerSession goroutine per peer reaches it, and the apply
// goroutine for the node-wide entries. The backend's own lock (xfrmBackend.mu) spans
// yield, claim, the kernel call and label, so no other install runs between them.
type policyOwners struct {
	mu sync.Mutex
	// lists holds no empty list: a selector Ze wants nothing on has no key.
	lists map[policySelectorKey][]SPParams
}

// selector answers a policy with the selector of p, and nothing else of it.
func (p *PolicyInfo) selector() SPParams {
	return SPParams{
		Src:        p.Src,
		Dst:        p.Dst,
		Dir:        p.Dir,
		UpperProto: p.UpperProto,
		SrcPort:    p.SrcPort,
		DstPort:    p.DstPort,
		IfIndex:    p.IfIndex,
		IfID:       p.IfID,
	}
}

// label records that the kernel holds p on its selector. The caller MUST call it only
// after the kernel accepted p: a record written before would outlive a refused install
// and name an entry the kernel does not hold. A re-install of the same selector (a Child
// SA rekey, a re-asserted catch-all) overwrites what was recorded.
func (o *policyOwners) label(p SPParams) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.putLocked(policyKey(p), p)
}

// annotate joins one kernel row back to what Ze recorded for its selector: the owner of
// a peer's entry, the role and SPD name of any entry Ze installed, and the final entry or
// the hold that waits behind it. A row Ze holds no record for keeps OwnerKnown false and
// PolicyRoleUnspecified, which a renderer shows as "unknown" (ai/rules/evidence.md).
func (o *policyOwners) annotate(info *PolicyInfo) {
	key := policyKey(info.selector())

	o.mu.Lock()
	defer o.mu.Unlock()
	list := o.lists[key]
	if len(list) == 0 {
		return
	}
	held := &list[0]
	if ownedEntry(*held) {
		info.Owner, info.OwnerKnown = held.Owner, true
	}
	info.Role, info.SPDInterface = held.Role, held.SPD
	// The final entry comes last in the list, so it is the last of those that wait.
	last := &list[len(list)-1]
	if last == held {
		return
	}
	if !finalEntry(*last) {
		// A hold never meets a final entry: no tunnel that names its networks has the
		// wildcard (engine/tunnel_hold.go). It comes directly behind the tunnel.
		next := &list[1]
		if next.Role == PolicyRoleTunnelHold && held.Role != PolicyRoleTunnelHold {
			info.Displaced = DisplacedFinalEntry{Role: next.Role, Action: next.Action}
		}
		return
	}
	info.Displaced = DisplacedFinalEntry{Role: last.Role, Action: last.Action}
	if info.SPDInterface == "" {
		info.SPDInterface = last.SPD
	}
}

// ownedEntry reports whether the ledger records p's owner and refuses another owner's
// install or delete of p's selector: every policy that protects, an entry a Child SA
// installs that asks for no SA (PolicyRoleChildSA, its outbound forward and delivery
// allows), and the hold of a tunnel, which belong to one peer as its PROTECT policies do.
// Every other entry that asks for no SA is node-wide: it has no owner, and claim and
// deleteThenRelease refuse it at a selector an owner holds.
func ownedEntry(p SPParams) bool {
	if !p.Action.isTemplateFree() {
		return true
	}
	return p.Role == PolicyRoleChildSA || p.Role == PolicyRoleTunnelHold
}

// claim asks to WRITE p to the kernel, and records p when it is a peer's. It REFUSES
// when an entry that may not share p's selector is recorded there (sharesSelector), when
// p would have to wait, or, for a transport-mode policy, when a different owner holds a
// transport-mode selector that overlaps it.
//
// The caller MUST ask yield first. An entry that may wait is recorded there and is not
// written. What reaches claim is written, so claim never lets an entry be written over
// one that comes before it.
//
// The same owner re-claiming its own selector succeeds and is what a Child SA rekey
// does: newRekeyedChild (engine/rekey.go) inherits every selector field from the
// retired pair, so the replacement's install is an upsert of the same policy. The record
// stays as it was until label, so a refused upsert leaves what the kernel still holds.
//
// An entry that comes before those recorded, such as a tunnel's PROTECT policy on the
// selector of another peer's delivery entry, is accepted: the upsert puts it in their
// place and they wait.
//
// A node-wide entry (ownedEntry false) is not recorded here: label does it once the
// kernel holds the entry.
//
// The first result reports whether this call CREATED the record. A caller that must
// undo a failed install may release only what it created: releasing a record that
// already existed would forget a policy the kernel still holds, and the next foreign
// peer would then be allowed to take that live selector over. Answered under the same
// lock as the write, so it cannot disagree with it.
func (o *policyOwners) claim(p SPParams) (created bool, err error) {
	key := policyKey(p)

	o.mu.Lock()
	defer o.mu.Unlock()
	if refusal := o.refusalLocked(key, &p); refusal != nil {
		return false, refusal
	}
	list := o.lists[key]
	if waitsBehind(list, &p) {
		return false, policyOwnedError(key, &list[0], &p)
	}
	if !ownedEntry(p) {
		return false, nil
	}
	if p.Mode == ModeTransport {
		// RFC 3948 Section 5.2: "If the <traffic desc1> overlaps <traffic desc2>, then
		// simple filter lookups may not be sufficient to determine which SA has to be
		// used to send traffic. Implementations MUST handle this situation, either by
		// disallowing conflicting connections, or by other means."
		//
		// Ze disallows the connection. Two clients behind one NAT reach this node from
		// one address, so their transport selectors differ only in the protocol and
		// ports, and an overlap would leave the kernel's ordered search to hand one
		// client's traffic to the other client's SA. Tunnel mode is not compared here:
		// an overlap between operator-configured prefixes ordered by priority is a
		// deliberate configuration, and the overlap a PEER chose, between two tunnels or
		// between a tunnel and a transport-mode connection, is refused by the IKE engine
		// before any backend is called (RFC 3948 Section 5.1,
		// ike/engine/inner_selectors.go), which reaches every backend rather than this
		// one.
		for other, entries := range o.lists {
			holder := transportHolder(entries)
			if holder == nil {
				continue
			}
			if holder.Owner == p.Owner {
				continue
			}
			if selectorsOverlap(key, other) {
				return false, &TransportSelectorConflictError{
					Selector: key, Overlaps: other, HeldBy: holder.Owner, Wanted: p.Owner,
				}
			}
		}
	}
	if entryIndex(list, &p) >= 0 {
		return false, nil
	}
	o.putLocked(key, p)
	return true, nil
}

// transportHolder answers the transport-mode policy of a peer in one selector's list, or
// nil when it has none. Such a policy protects, so it is the first entry or is not there.
func transportHolder(list []SPParams) *SPParams {
	// refuse-by-default: guards claim -- a selector with no entry has no transport-mode policy to overlap
	if len(list) == 0 {
		return nil
	}
	held := &list[0]
	// refuse-by-default: guards claim -- a tunnel-mode or template-free entry is not compared for overlap
	if held.Mode != ModeTransport {
		return nil
	}
	// refuse-by-default: guards claim -- a node-wide entry belongs to no peer, so it is no conflicting connection
	if !ownedEntry(*held) {
		return nil
	}
	return held
}

// policyOwnedError builds the refusal of wanted at a selector held has: each side by its
// owner, or by its role when it is node-wide.
func policyOwnedError(key policySelectorKey, held, wanted *SPParams) *PolicyOwnedError {
	refusal := &PolicyOwnedError{Selector: key}
	if ownedEntry(*held) {
		refusal.HeldBy = held.Owner
	} else {
		refusal.HeldRole = held.Role
	}
	if ownedEntry(*wanted) {
		refusal.Wanted = wanted.Owner
	} else {
		refusal.WantedRole = wanted.Role
	}
	return refusal
}

// selectorsOverlap reports whether one packet can match both selectors: the same
// direction and if_id, overlapping address prefixes on both sides, a protocol either
// side leaves open or both name, and port matches that agree on every bit both masks
// test. An interface index of zero matches every interface.
func selectorsOverlap(a, b policySelectorKey) bool {
	if a.dir != b.dir {
		return false
	}
	if a.ifID != b.ifID {
		return false
	}
	if a.ifIndex != 0 && b.ifIndex != 0 && a.ifIndex != b.ifIndex {
		return false
	}
	if a.upperProto != 0 && b.upperProto != 0 && a.upperProto != b.upperProto {
		return false
	}
	if !portsOverlap(a.srcPort, b.srcPort) {
		return false
	}
	if !portsOverlap(a.dstPort, b.dstPort) {
		return false
	}
	if !prefixesOverlap(a.src, b.src) {
		return false
	}
	return prefixesOverlap(a.dst, b.dst)
}

// PolicySelectorsEqual reports whether the two policies are ONE policy to the kernel:
// the same selector, direction and if_id (policyKey), whatever their action, priority,
// template and owner. The second of two such policies to be installed replaces the
// first. It is the key claim refuses on, exported so the IKE engine's commit check
// (engine/spd_order.go) and this backend cannot disagree on what one policy is. Pure,
// and safe for concurrent use.
func PolicySelectorsEqual(a, b SPParams) bool {
	return policyKey(a) == policyKey(b)
}

// PoliciesMayShareSelector reports whether the ledger lets wanted have the selector that
// held has: one of the two is then in the kernel and the other waits (sharesSelector). It
// reads the action, the role, the direction and the priority of each. It is exported for the
// reason PolicySelectorsEqual is: the commit check refuses the pairs the backend refuses.
// Pure, and safe for concurrent use.
func PoliciesMayShareSelector(held, wanted *SPParams) bool {
	return sharesSelector(held, wanted)
}

// PolicySelectorsOverlap reports whether one packet can match the selectors of both
// policies, judged on what the kernel identifies a policy by (policyKey) and with the
// predicate the transport-mode refusal uses (selectorsOverlap). Endpoints, owner and
// priority do not take part. It is the IKE engine's cross-peer tunnel check
// (RFC 3948 Section 5.1), exported so the engine and this backend cannot disagree on
// what an overlap is. Pure, and safe for concurrent use.
func PolicySelectorsOverlap(a, b SPParams) bool {
	return selectorsOverlap(policyKey(a), policyKey(b))
}

// portsOverlap reports whether some port satisfies both masked matches. The kernel
// matches (port ^ selector.port) & mask == 0, so two matches share a port exactly
// when they agree on every bit both masks test.
func portsOverlap(a, b PortMatch) bool {
	return (a.Port^b.Port)&a.Mask&b.Mask == 0
}

// prefixesOverlap reports whether two CIDR keys share an address. Two prefixes
// overlap exactly when one contains the other's network address. A key that does not
// parse is a Ze defect, since cidrKey wrote it, and is treated as overlapping so the
// refusal fails closed.
func prefixesOverlap(a, b string) bool {
	_, an, errA := net.ParseCIDR(a)
	if errA != nil {
		return true
	}
	_, bn, errB := net.ParseCIDR(b)
	if errB != nil {
		return true
	}
	return an.Contains(bn.IP) || bn.Contains(an.IP)
}

// release drops the record of p, a peer's entry that claim recorded and the kernel then
// refused. The entries that were there before it are first again, which is what the
// kernel still holds.
//
// It refuses when p is not recorded and the entry in the kernel is one that p may not
// share the selector with (missingEntry).
func (o *policyOwners) release(p SPParams) error {
	if !ownedEntry(p) {
		return nil
	}
	key := policyKey(p)

	o.mu.Lock()
	defer o.mu.Unlock()
	list := o.lists[key]
	at := entryIndex(list, &p)
	if at >= 0 {
		o.dropLocked(key, at)
		return nil
	}
	missing := missingEntry(key, list, &p)
	if errors.Is(missing, errAnotherEntryHolds) {
		return nil
	}
	return missing
}

// deleteThenRelease runs one owner-checked policy delete, and drops the record only once
// the kernel has confirmed the policy is gone. The caller MUST have asked takeOver
// first: with an entry waiting behind p, a delete would leave the selector empty.
//
// THE ORDER IS THE GUARD. A caller that released first and then asked the kernel would
// hold no record over a policy that is still installed whenever the kernel refuses. That
// is a guard failing OPEN: the next foreign peer's claim finds no owner, succeeds, and
// upserts over a LIVE tunnel's policy -- the takeover SPParams.Owner exists to refuse
// (ai/rules/evidence.md).
//
// Checking without releasing closes that window rather than compensating for it. The
// record outlives the kernel policy, never the other way round, so there is no instant at
// which the selector looks free while it is not.
//
// ENOENT is the one refusal that says the kernel holds no such policy. The record is then
// dropped, because keeping it would refuse a later, legitimate install of that selector.
//
// del is not called for an entry that waits: the kernel holds another one, so p is
// forgotten and the answer is success. Nor is it called for an entry that is not
// recorded while Ze records another on the selector, because the delete would remove
// that one (missingEntry): a peer's delete of another peer's policy, a node-wide delete
// at a selector a peer holds (an operator entry that leaves the configuration would take
// a peer's PROTECT policy with it), and a peer's delete at a selector an operator entry
// holds (the teardown of a Child SA whose install claim refused).
func (o *policyOwners) deleteThenRelease(p SPParams, del func() error) error {
	key := policyKey(p)

	// The lock spans del, so check, delete and drop are one atomic step.
	//
	// An unlocked delete leaves the selector unowned for the duration of the syscall
	// whenever no record is held. A second peer's claim then succeeds inside that
	// window, this delete removes the newcomer's fresh policy, and the newcomer keeps a
	// record for a policy the kernel no longer has: states installed, outbound policy
	// gone, traffic in the clear.
	//
	// The cost is one netlink round trip under the lock. Contention is one PeerSession
	// goroutine per peer, so the wait is bounded by the kernel call.
	o.mu.Lock()
	defer o.mu.Unlock()

	list := o.lists[key]
	at := entryIndex(list, &p)
	if at > 0 {
		o.dropLocked(key, at)
		return nil
	}
	if at < 0 {
		// A refused delete must not reach the kernel.
		if missing := missingEntry(key, list, &p); missing != nil {
			return missing
		}
	}
	delErr := del()
	if delErr != nil && !errors.Is(delErr, syscall.ENOENT) {
		// The kernel still holds the policy, so the record has to as well.
		return delErr
	}
	if at == 0 {
		o.dropLocked(key, at)
	}
	// The ENOENT still reaches the caller. It is a fact about the kernel -- ze asked it
	// to remove a policy it did not have -- and swallowing it would make that
	// indistinguishable from a routine removal. Only the RECORD's fate turns on it.
	return delErr
}

// releaseBySelector forgets every record whose source, destination and direction match,
// whatever the rest of the selector holds.
//
// It backs the three-argument RemovePolicy, which carries no owner and no upper-layer
// selector and so cannot name one record. Forgetting the matching ones keeps the
// registry from outliving the kernel policies: a record left behind would refuse a
// later, legitimate install of the same selector.
func (o *policyOwners) releaseBySelector(src, dst *net.IPNet, dir SADir) {
	selector := policyKey(SPParams{Src: src, Dst: dst, Dir: dir})

	o.mu.Lock()
	defer o.mu.Unlock()
	for key := range o.lists {
		if key.src == selector.src && key.dst == selector.dst && key.dir == selector.dir {
			delete(o.lists, key)
		}
	}
}

// ownerOf reports the owner of the entry Ze has in the kernel at p's selector, and
// whether that entry has one.
func (o *policyOwners) ownerOf(p SPParams) (string, bool) {
	key := policyKey(p)

	o.mu.Lock()
	defer o.mu.Unlock()
	list := o.lists[key]
	if len(list) == 0 {
		return "", false
	}
	if !ownedEntry(list[0]) {
		return "", false
	}
	return list[0].Owner, true
}

// PolicyOwnedError reports that a policy selector belongs to a different installer.
//
// It is a named type rather than a formatted string so a caller can tell this refusal
// from a netlink failure: this one means the selector already carries somebody else's
// entry, a peer's tunnel or an operator's disposition, and retrying will never help.
//
// Each side is an owner or a node-wide entry. HeldBy and Wanted name an owner. HeldRole
// and WantedRole name a node-wide entry by its role, and stay PolicyRoleUnspecified for
// a side that is an owner's. Two node-wide entries never refuse each other, so a refusal
// the backend returns has at most one of the two roles set.
type PolicyOwnedError struct {
	Selector   policySelectorKey
	HeldBy     string
	Wanted     string
	HeldRole   PolicyRole
	WantedRole PolicyRole
}

func (e *PolicyOwnedError) Error() string {
	var b textbuf.Buffer
	b.Str("xfrm: policy selector ").Str(e.Selector.String())
	b.Str(" is installed for ").Str(installerLabel(e.HeldBy, e.HeldRole))
	b.Str(", so it cannot also be installed for ").Str(installerLabel(e.Wanted, e.WantedRole))
	if e.HeldRole == PolicyRoleUnspecified && e.WantedRole == PolicyRoleUnspecified {
		b.Str("; the kernel identifies a policy by its selector alone, so one selector carries one tunnel")
		return b.String()
	}
	b.Str("; the kernel identifies a policy by its selector, direction and if_id, whatever its priority, " +
		"so the second entry would replace the first")
	if e.HeldRole == PolicyRoleOperator || e.WantedRole == PolicyRoleOperator {
		b.Str("; delete or narrow the `vpn ipsec policy` entry that names this selector")
	}
	return b.String()
}

// installerLabel names one side of a PolicyOwnedError: a node-wide entry by its role,
// or an owner.
func installerLabel(owner string, role PolicyRole) string {
	if role == PolicyRoleOperator {
		return "an operator `vpn ipsec policy` entry"
	}
	if role != PolicyRoleUnspecified {
		return "Ze's node-wide " + role.String() + " entry"
	}
	return ownerLabel(owner)
}

// TransportSelectorConflictError reports a transport-mode policy whose selector
// overlaps a transport-mode policy a DIFFERENT installer holds.
//
// It is the RFC 3948 Section 5.2 conflict: two clients behind one NAT reach the server
// from one address, so their transport SAs differ only in the protocol and port
// description, and an overlap leaves the kernel's ordered search to pick one client's
// SA for the other client's traffic. Ze disallows the second connection.
type TransportSelectorConflictError struct {
	Selector policySelectorKey
	Overlaps policySelectorKey
	HeldBy   string
	Wanted   string
}

func (e *TransportSelectorConflictError) Error() string {
	var b textbuf.Buffer
	b.Str("xfrm: transport-mode policy selector ").Str(e.Selector.String())
	b.Str(" for ").Str(ownerLabel(e.Wanted))
	b.Str(" overlaps ").Str(e.Overlaps.String())
	b.Str(" installed for ").Str(ownerLabel(e.HeldBy))
	b.Str("; two transport SAs to one address with overlapping traffic descriptions cannot be told apart (RFC 3948 Section 5.2)")
	return b.String()
}

// String renders every field the kernel compares, so a refusal names the selector a
// reader can look for with `ip xfrm policy`. Printing a subset would report two
// genuinely different policies as the same one.
func (k policySelectorKey) String() string {
	var b textbuf.Buffer
	b.Str(selectorSide(k.src)).Str(" -> ").Str(selectorSide(k.dst))
	b.Str(" dir=").Uint8(uint8(k.dir))
	b.Str(" proto=").Uint8(k.upperProto)
	b.Str(" sport=").Uint16(k.srcPort.Port).Byte('/').Uint16(k.srcPort.Mask)
	b.Str(" dport=").Uint16(k.dstPort.Port).Byte('/').Uint16(k.dstPort.Mask)
	b.Str(" ifindex=").Int(int64(k.ifIndex))
	b.Str(" if_id=").Uint32(k.ifID)
	return b.String()
}

// selectorSide names the wildcard rather than printing an empty span, so a 0.0.0.0/0
// site-to-site selector is legible in the refusal it causes.
func selectorSide(side string) string {
	if side == "" {
		return "any"
	}
	return side
}

// ownerLabel renders an owner for an error message, naming the empty one rather than
// printing nothing where a reader expects a name.
func ownerLabel(owner string) string {
	if owner == "" {
		return "an unnamed installer"
	}
	var b textbuf.Buffer
	return b.Str("peer ").Quoted(owner).String()
}
