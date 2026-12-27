// Design: docs/architecture/core-design.md — router-ID conflict detection
// Overview: peer.go — Peer struct and FSM state machine
// Related: session_open_validation.go — the OPEN rails that run this check
// RFC: standards/rfc/short/rfc6286.md — AS-wide unique BGP Identifier

package reactor

import (
	"encoding/binary"
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// SharedRouterIDPolicy is what bgp/session/allow-shared-router-id says about a
// BGP Identifier that two peers of one AS both present. The zero value is the
// leaf left out, which is Ze's default.
type SharedRouterIDPolicy uint8

const (
	// SharedRouterIDUnset accepts the session and warns: nobody has said
	// whether the two peers are one router.
	SharedRouterIDUnset SharedRouterIDPolicy = iota
	// SharedRouterIDAccept accepts the session with no warning: the operator
	// said that the sharing is intended.
	SharedRouterIDAccept
	// SharedRouterIDRefuse refuses the second peer with Bad BGP Identifier.
	SharedRouterIDRefuse
)

// parseSharedRouterID reads allow-shared-router-id from the global session
// container. A leaf left out is SharedRouterIDUnset.
func parseSharedRouterID(session map[string]any) (SharedRouterIDPolicy, error) {
	raw, present := session["allow-shared-router-id"]
	// refuse-by-default: guards validateOpen -- a leaf left out is a policy of its own: accept and warn
	if !present {
		return SharedRouterIDUnset, nil
	}
	switch raw {
	case valTrue:
		return SharedRouterIDAccept, nil
	case valFalse:
		return SharedRouterIDRefuse, nil
	}
	return SharedRouterIDUnset, opererr.New(
		"bgp session allow-shared-router-id must be true or false",
		"Ze cannot tell whether to accept two neighbors of one AS that use the same router-id.",
		fixSharedRouterID,
	)
}

// routerIDConflictError is returned when a peer's BGP Identifier conflicts
// with another peer in the same AS.
// Implements NotifyCodes() for session.go NOTIFICATION dispatch.
type routerIDConflictError struct {
	conflictAddr netip.Addr
	peerAS       uint32
	bgpID        uint32
}

func (e *routerIDConflictError) Error() string {
	var b textbuf.Buffer
	return b.Reset().Str("duplicate router-id ").Str(bgpIDString(e.bgpID)).Str(" in AS ").Int(int64(e.peerAS)).Str(" (conflicts with peer ").Str(e.conflictAddr.String()).Byte(')').String()
}

// NotifyCodes returns OPEN Message Error / Bad BGP Identifier.
// RFC 4271 Section 6.2: Bad BGP Identifier is the closest match for
// a router-ID that is valid syntactically but conflicts with another peer.
func (e *routerIDConflictError) NotifyCodes() (uint8, uint8) {
	return uint8(message.NotifyOpenMessage), message.NotifyOpenBadBGPID
}

// bgpIDString formats a BGP Identifier uint32 as a dotted-decimal IP string.
func bgpIDString(id uint32) string {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], id)
	return netip.AddrFrom4(b).String()
}

// routerIDKey identifies a BGP Identifier within one autonomous system.
// RFC 6286 Section 2.1 scopes uniqueness to an AS, so the same identifier in a
// different AS is not a conflict.
type routerIDKey struct {
	peerAS uint32
	bgpID  uint32
}

// routerIDHolder records which peer holds a key, plus the address to name in the
// conflict error or warning. The address is snapshotted at claim time so reporting
// never has to reach back into the holding peer (and never takes its lock).
type routerIDHolder struct {
	peer *Peer
	addr netip.Addr
}

// routerIDClaims is the reactor's AS-wide BGP Identifier registry.
//
// RFC 6286 Section 2.1: the BGP Identifier "should be unique within an AS", and it "is the
// same for every local interface and every BGP peer". One router that peers over both IPv4
// and IPv6 therefore presents one identifier twice, while two different routers present it
// only by mistake. An OPEN does not say which of the two it is, so by default Ze accepts the
// second peer and warns; bgp/session/allow-shared-router-id gives the operator's answer
// (SharedRouterIDPolicy). Two routers that share an identifier can break:
//   - ORIGINATOR_ID loop detection in route reflection (RFC 4456)
//   - BGP Identifier tie-breaking in best path selection
//
// Every peer claims its identifier whatever the policy says, so a reload that changes the
// policy finds the peers that already hold one. claim refuses a second peer; claimShared
// records it beside the first.
//
// The claim is taken when the peer's OPEN is validated -- NOT when its session reaches
// Established. That is what makes the outcome independent of scheduling: two peers of one
// AS presenting one identifier at the same moment race for a single map entry, and exactly
// one is first. The previous design scanned for an ESTABLISHED peer carrying the identifier,
// so two concurrent OPENs each saw a not-yet-established peer and neither was noticed.
//
// Ownership is a Peer and one of its Sessions, never an address/port key. A
// Peer can have its incumbent and one admitted incoming candidate at once.
// Each holds its own claim until its own cleanup; ending one connection must
// not free the other's identifier. These stable pointers also survive dynamic
// settings replacement. Peer removal releases every claim of that Peer.
// The Peer's single pending slot bounds each ownership map at two Sessions.
//
// The mutex is a LEAF: no reactor or peer lock is ever taken while it is held, so a claim or
// release is safe from any context (including a peer teardown running under RemovePeer).
type routerIDClaims struct {
	mu sync.Mutex
	// byID lists the peers holding each key, first claimant first. Only
	// claimShared puts more than one there. A peer appears once per key, so the
	// number of peers bounds each list.
	byID    map[routerIDKey][]routerIDHolder
	byOwner map[*Peer]map[*Session]routerIDKey
}

// claim records this Session's claim, rejecting only another Peer's identifier.
// p and session MUST name the factory-created connection being validated;
// neither may be nil. A zero registry is ready for use. Reclaiming on the same
// Session replaces only that Session's former key. Safe for concurrent use.
// RFC 6286 Section 2.1: "The BGP Identifier is a 4-octet, unsigned, non-zero integer that should be unique within an AS."
func (c *routerIDClaims) claim(p *Peer, session *Session, addr netip.Addr, peerAS, bgpID uint32) (netip.Addr, bool) {
	key := routerIDKey{peerAS: peerAS, bgpID: bgpID}

	c.mu.Lock()
	defer c.mu.Unlock()

	if other, shared := c.otherHolderLocked(p, key); shared {
		return other, false
	}
	c.recordLocked(p, session, addr, key)
	return netip.Addr{}, true
}

// claimShared records this Session's claim beside any other Peer's claim on the
// same identifier. It answers the address of the first other Peer holding it,
// and whether there is one. The caller obligations are those of claim.
// Safe for concurrent use.
// RFC 6286 Section 2.1: "The BGP Identifier is a 4-octet, unsigned, non-zero integer that should be unique within an AS."
func (c *routerIDClaims) claimShared(p *Peer, session *Session, addr netip.Addr, peerAS, bgpID uint32) (netip.Addr, bool) {
	key := routerIDKey{peerAS: peerAS, bgpID: bgpID}

	c.mu.Lock()
	defer c.mu.Unlock()

	other, shared := c.otherHolderLocked(p, key)
	c.recordLocked(p, session, addr, key)
	return other, shared
}

// otherHolderLocked answers the first Peer other than p that holds key. The
// caller MUST hold c.mu.
func (c *routerIDClaims) otherHolderLocked(p *Peer, key routerIDKey) (netip.Addr, bool) {
	for _, holder := range c.byID[key] {
		if holder.peer != p {
			return holder.addr, true
		}
	}
	return netip.Addr{}, false
}

// recordLocked makes key the claim of this Session, giving up the key the same
// Session held before. The caller MUST hold c.mu.
func (c *routerIDClaims) recordLocked(p *Peer, session *Session, addr netip.Addr, key routerIDKey) {
	if c.byID == nil {
		c.byID = make(map[routerIDKey][]routerIDHolder)
		c.byOwner = make(map[*Peer]map[*Session]routerIDKey)
	}

	owned := c.byOwner[p]
	if owned == nil {
		owned = make(map[*Session]routerIDKey)
		c.byOwner[p] = owned
	}
	if previous, held := owned[session]; held {
		if previous != key {
			delete(owned, session)
			c.releaseUnheldKeyLocked(p, previous, owned)
		}
	}
	owned[session] = key

	holders := c.byID[key]
	for i := range holders {
		if holders[i].peer == p {
			holders[i].addr = addr
			return
		}
	}
	c.byID[key] = append(holders, routerIDHolder{peer: p, addr: addr})
}

// releaseSession releases only the ending connection's claim, and answers
// whether that was the last claim of p. The caller MUST join that Session's
// OPEN validation before calling, so it cannot claim again.
// A sibling candidate or incumbent retaining the same key keeps it reserved.
// Safe for concurrent use; a Session holding nothing is a no-op.
// RFC 6286 Section 2.1: "The BGP Identifier is a 4-octet, unsigned, non-zero integer that should be unique within an AS."
func (c *routerIDClaims) releaseSession(p *Peer, session *Session) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	owned := c.byOwner[p]
	key, held := owned[session]
	if !held {
		return false
	}
	delete(owned, session)
	c.releaseUnheldKeyLocked(p, key, owned)
	if len(owned) != 0 {
		return false
	}
	delete(c.byOwner, p)
	return true
}

// releaseUnheldKeyLocked drops a key only after the last connection of p gave
// it up. The caller MUST hold c.mu. The owning Peer admits at most two Sessions,
// so the scan is bounded at two and needs no second reference-count ledger.
// RFC 6286 Section 2.1: "The BGP Identifier is a 4-octet, unsigned, non-zero integer that should be unique within an AS."
func (c *routerIDClaims) releaseUnheldKeyLocked(p *Peer, key routerIDKey, owned map[*Session]routerIDKey) {
	for _, retained := range owned {
		if retained == key {
			return
		}
	}
	c.removeHolderLocked(p, key)
}

// removeHolderLocked takes p out of the holders of key. The caller MUST hold
// c.mu.
func (c *routerIDClaims) removeHolderLocked(p *Peer, key routerIDKey) {
	remaining := slices.DeleteFunc(c.byID[key], func(holder routerIDHolder) bool { return holder.peer == p })
	if len(remaining) == 0 {
		delete(c.byID, key)
		return
	}
	c.byID[key] = remaining
}

// release drops all claims currently recorded for p, and answers whether there
// was one. Removal uses it for an immediate release; the lifecycle owner MUST
// release again after joining OPEN work, so a validation already in flight
// cannot leave a later claim behind.
// Safe for concurrent use and for a Peer holding nothing.
func (c *routerIDClaims) release(p *Peer) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	owned, held := c.byOwner[p]
	for _, key := range owned {
		c.removeHolderLocked(p, key)
	}
	delete(c.byOwner, p)
	return held
}

// holder returns the first peer holding (peerAS, bgpID), for tests and diagnostics.
func (c *routerIDClaims) holder(peerAS, bgpID uint32) (*Peer, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	holders := c.byID[routerIDKey{peerAS: peerAS, bgpID: bgpID}]
	if len(holders) == 0 {
		return nil, false
	}
	return holders[0].peer, true
}

// warnRouterIDShared tells the operator that Ze accepted p although other, a
// peer of the same AS, already used its BGP Identifier. The warning stands
// until p gives up its last claim, or a reload says the sharing is intended.
func (p *Peer) warnRouterIDShared(other netip.Addr, peerAS, bgpID uint32) {
	peer := p.peerAddrLabel()
	inst := p.networkInstance()
	identifier := bgpIDString(bgpID)
	fix := fixSharedRouterID
	if inst != "" {
		fix = "set network instance " + inst + " bgp session allow-shared-router-id true"
	}
	var b textbuf.Buffer
	report.RaiseWarningFixInInstance(
		inst,
		reportSourceBGP,
		codeDoctorBGPRouterIDShared,
		peer,
		b.Str("opened with router-id ").Str(identifier).Str(", which neighbor ").Str(other.String()).
			Str(" in AS ").Uint32(peerAS).
			Str(" already used. This is normal when both are one router. Two routers must not share a router-id.").String(),
		fix,
		map[string]any{"router-id": identifier, "other-peer": other.String(), "peer-as": peerAS},
	)
	routesLogger().Warn("session accepted with a router-id that another neighbor in the same AS uses",
		"code", codeDoctorBGPRouterIDShared, "fix", fix, "network-instance", metricInstanceLabel(inst),
		"peer", peer, "other-peer", other, "peer-as", peerAS, "router-id", identifier)
}

// clearRouterIDShared removes the shared router-id warning of one
// default-instance peer.
func clearRouterIDShared(peerAddr string) {
	clearRouterIDSharedInInstance("", peerAddr)
}

// clearRouterIDSharedInInstance removes the shared router-id warning of one
// peer in instance.
func clearRouterIDSharedInInstance(instance, peerAddr string) {
	report.ClearWarningInInstance(canonicalInstance(instance), reportSourceBGP, codeDoctorBGPRouterIDShared, peerAddr)
}
