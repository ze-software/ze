// Design: docs/architecture/route-selection.md -- received NEXT_HOP validation
// RFC: standards/rfc/short/rfc4271.md -- Section 6.3 next-hop semantic checks
// RFC: standards/rfc/short/draft-ietf-idr-linklocal-capability.md -- Section 4, link-local-only next hop over a multihop session
package reactor

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/network"
)

// receiveNextHopScope is immutable. Interface events replace the snapshot;
// the UPDATE path never reads the kernel's interface table.
type receiveNextHopScope struct {
	addresses []netip.Prefix
	local     netip.Addr
	remote    netip.Addr
	// direct says the sender is known to be one IP hop away.
	direct bool
	// near says the addresses, the TTL settings or the sender's own address show
	// it to be at most one IP hop away. False shows nothing: the route to the
	// sender then decides (readSenderDistance).
	near bool
}

// readPeerAttachment is the route lookup readSenderDistance makes. It is
// network.ReadAttachment; a test replaces it and restores it in t.Cleanup.
var readPeerAttachment = network.ReadAttachment

// nextHopLogInterval is the shortest time between two records about one peer that
// say the same thing about the next hops it sends (nextHopLog).
const nextHopLogInterval = time.Minute

// offLinkNextHopsMax bounds how many distinct refused next hops of one family Ze
// remembers for a peer (oweOffLinkRefresh).
const offLinkNextHopsMax = 64

// nextHopLog bounds what Ze logs about the next hops one peer sends, and about the
// prefixes it ignores from that peer. The Peer holds it, so a flapping session does
// not log the same thing again. The zero value is ready. Safe for concurrent use.
type nextHopLog struct {
	// attachmentUnread says the last lookup of the route to the peer failed and
	// was logged (lookupAttachment).
	attachmentUnread atomic.Bool
	// ignored and refused are the windows of logIgnoredNextHopRoute and
	// logOffLinkNextHopRoute.
	ignored, refused logWindow
	// ignoredPrefix is the window of logIgnoredPrefix (session_multicast_prefix.go).
	ignoredPrefix logWindow
}

func newReceiveNextHopScope(addresses []netip.Prefix, conn net.Conn, settings *PeerSettings) *receiveNextHopScope {
	local, remote := settings.LocalAddress, settings.Address
	if addr, ok := conn.LocalAddr().(*net.TCPAddr); ok {
		local = addr.AddrPort().Addr().Unmap()
	}
	if addr, ok := conn.RemoteAddr().(*net.TCPAddr); ok {
		remote = addr.AddrPort().Addr().Unmap()
	}
	// RFC 4271 Section 6.3 applies the common-subnet condition only "where the
	// sender and receiver are one IP hop away from each other". A sender at a
	// loopback address, or at an address this host holds, runs on the receiving
	// host: it is zero hops away, and no link exists for a next hop to share.
	sameHost := remote.IsLoopback() || holdsAddress(addresses, remote)
	oneHop := network.SharesSubnet(addresses, remote) || settings.OutTTL == 1 || settings.MinTTL == 255
	return &receiveNextHopScope{
		addresses: addresses,
		local:     local,
		remote:    remote,
		direct:    !sameHost && oneHop,
		near:      sameHost || oneHop || remote.IsLinkLocalUnicast(),
	}
}

// readSenderDistance settles what the link to the sender is, from the current
// interface view and, when that shows nothing, from the route to the sender.
// Being in no connected subnet does not show a distance: the peer of a
// point-to-point link with /32 addresses, and a peer behind an on-link route to
// an unnumbered interface, are in no subnet and one hop away.
//
// The new answer can refuse a Link-Local next hop the last one kept. The routes
// accepted before are then owed a second judgement. When the last answer judged
// them, Ze knows the families in which it kept one, and owes those alone
// (linkLocalKept). unjudged says that it did not: no next hop was looked at, so
// the caller owes every family that can carry one (sendOwedRouteRefresh).
//
// A lookup that gives no answer changes nothing. The route to a multihop peer can
// be missing for a moment while its session stays up, and reading that as "one
// hop" would accept the routes Ze refused. Until a first lookup answers, nothing
// shows the sender to be off-link, so its routes are kept. routeLookupOwed then
// says that the lookup is to be repeated.
//
// It asks the kernel, so it MUST NOT run on the UPDATE path, nor under
// nextHopScopeMu or the mutex of the watch fan-out. A view published during the
// lookup has its own publisher, which settles the distance for it, so the answer
// for the older view is dropped. Safe for concurrent use.
func (s *Session) readSenderDistance() (unjudged bool) {
	scope := s.nextHopScope.Load()
	if scope == nil {
		return false // The addresses could not be read: the last answer stands.
	}
	route := network.RemoteRoute{Attachment: network.AttachmentOnLink}
	if !scope.near {
		answer, known := s.lookupAttachment(scope)
		if !known {
			return false
		}
		route = answer
	}
	s.nextHopScopeMu.Lock()
	defer s.nextHopScopeMu.Unlock()
	if s.nextHopScope.Load() != scope {
		return false
	}
	s.routeLookupOwed.Store(false)
	before := s.senderRoute.Swap(&route)
	if !refusesMore(before, &route) {
		return false
	}
	if !judgesLinkLocal(before) {
		return true
	}
	s.oweKeptLinkLocalFamilies()
	return false
}

// lookupAttachment reads the route from scope.local to scope.remote. known is
// false when the lookup gave no answer. A failure is logged once for the peer
// until a lookup succeeds, because the lookup repeats until then.
func (s *Session) lookupAttachment(scope *receiveNextHopScope) (route network.RemoteRoute, known bool) {
	route, err := readPeerAttachment(scope.local, scope.remote)
	if errors.Is(err, network.ErrAttachmentNotRegistered) {
		return network.RemoteRoute{}, false // This platform never answers.
	}
	if err != nil {
		s.routeLookupOwed.Store(true)
		if !s.nextHopLog.attachmentUnread.Swap(true) {
			sessionLogger().Warn("the route to this BGP peer could not be read, so Ze keeps what it last knew about the peer's distance and tries again",
				"code", codeDoctorBGPAddressReadFailed, "fix", "ze show route lookup "+scope.remote.String(), "peer", scope.remote, "error", err,
				"off-link", s.judgesLinkLocalNextHops(),
				"effect", "a route from this peer whose only next hop is link-local is judged by the last route Ze read when off-link is true, and accepted when it is false")
		}
		return network.RemoteRoute{}, false
	}
	s.nextHopLog.attachmentUnread.Store(false)
	return route, true
}

// refusesMore reports whether now refuses a Link-Local next hop that before kept
// (linkLocalUsable). before is nil when no route was read yet. A neighbor that
// appears or goes away is not its subject.
func refusesMore(before, now *network.RemoteRoute) bool {
	if !judgesLinkLocal(now) {
		return false
	}
	if !judgesLinkLocal(before) {
		return true
	}
	for _, gateway := range before.Gateways {
		if !slices.Contains(now.Gateways, gateway) {
			return true
		}
	}
	return false
}

// judgesLinkLocal reports whether linkLocalUsable can refuse an address on route.
func judgesLinkLocal(route *network.RemoteRoute) bool {
	if route == nil {
		return false
	}
	return route.Attachment == network.AttachmentGateway || route.Attachment == network.AttachmentLinkLocalGateway
}

// judgesLinkLocalNextHops reports whether the last route read to this session's
// peer can refuse a Link-Local next hop. False also covers a peer whose distance
// nothing has shown yet. It reads one atomic, so it is safe on the UPDATE path.
func (s *Session) judgesLinkLocalNextHops() bool {
	return judgesLinkLocal(s.senderRoute.Load())
}

// linkLocalUsable reports whether hop, a Link-Local next hop this peer sent, can
// name a host on the link to the peer. It reads two snapshots and asks the kernel
// nothing, so it is safe on the UPDATE path.
//
// An attached peer reached through a Link-Local gateway is that gateway, so its
// own address compares equal. Any other address must be a neighbor on the same
// device. draft-ietf-idr-linklocal-capability Section 6: "If the Next Hop field is
// properly formed, but the IPv6 Link-Local next hop is not reachable (as
// determined by an examination of the IPv6 neighbor table), the route SHOULD be
// considered unusable for forwarding purposes, in accordance with the next hop
// resolvability conditions described in [RFC4271]."
//
// Two limits are known. A peer further away that sends the address of the gateway,
// or of a neighbor on that link, is believed. A route Ze accepted is not judged
// again when its neighbor entry goes away, because the kernel drops idle entries.
func (s *Session) linkLocalUsable(hop netip.Addr) bool {
	route := s.senderRoute.Load()
	if route == nil {
		return true // No route was read yet (readSenderDistance).
	}
	switch route.Attachment {
	case network.AttachmentGateway:
		return false
	case network.AttachmentLinkLocalGateway:
		neighbors := s.nextHopNeighbors.Load()
		for _, gateway := range route.Gateways {
			if gateway.Address == hop {
				return true
			}
			if neighbors.Binds(hop, gateway.Device) {
				return true
			}
		}
		return false
	case network.AttachmentUnspecified, network.AttachmentOnLink, network.AttachmentAmbiguous:
		return true
	}
	panic("BUG: invalid attachment in the route to a BGP peer")
}

// holdsAddress reports whether addr is one of this host's interface addresses.
func holdsAddress(addresses []netip.Prefix, addr netip.Addr) bool {
	addr = addr.Unmap()
	for _, address := range addresses {
		if addr == address.Addr().Unmap() {
			return true
		}
	}
	return false
}

func (s *Session) invalidReceiveNextHop(wu *wireu.WireUpdate) bool {
	nlri, err := wu.NLRI()
	if err != nil || len(nlri) == 0 {
		return false // MP_REACH carries its own next hop, not NEXT_HOP.
	}
	attrs, err := wu.Attrs()
	if err != nil || attrs == nil {
		return true
	}
	value, err := attrs.GetRaw(attribute.AttrNextHop)
	if err != nil || len(value) != 4 {
		return true
	}
	nextHop := netip.AddrFrom4([4]byte{value[0], value[1], value[2], value[3]})
	scope := s.nextHopScope.Load()
	if scope == nil {
		return true // No current interface view can establish semantic validity.
	}
	// RFC 4271 Section 6.3: "It MUST NOT be the IP address of the
	// receiving speaker." This includes addresses on other interfaces.
	if nextHop == scope.local || nextHop == s.settings.LocalAddress || holdsAddress(scope.addresses, nextHop) {
		return true
	}
	peerAS := s.settings.PeerAS
	if neg := s.Negotiated(); peerAS == 0 && neg != nil {
		peerAS = neg.PeerASN
	}
	if s.settings.isIBGPWith(peerAS) || !scope.direct || nextHop == scope.remote {
		return false
	}
	// RFC 4271 Section 6.3: on a one-hop eBGP connection, the next-hop
	// interface must share a common subnet with the receiving speaker.
	return !network.SharesSubnet(scope.addresses, nextHop)
}

// logIgnoredNextHopRoute writes the operator's record of a route ignored for a
// semantically incorrect NEXT_HOP. It logs at Warn because ze.log defaults to
// WARN: the RFC 7606 diagnostics line beside it is written at Debug only, so an
// operator who configured nothing would otherwise see the route vanish with no
// trace. The peer decides how often it sends such routes, so it gets one record in
// each nextHopLogInterval, and the next one carries the number of UPDATEs the
// window swallowed. The hex dump stays in the Debug diagnostics.
//
// RFC 4271 Section 6.3: "If the NEXT_HOP attribute is semantically incorrect,
// the error SHOULD be logged, and the route SHOULD be ignored." This function
// performs the logging; the caller ignores the route.
func (s *Session) logIgnoredNextHopRoute(wu *wireu.WireUpdate) {
	const message = "route ignored: semantically incorrect NEXT_HOP"
	emit, suppressed := s.nextHopLog.ignored.allow(s.nowUnixNano(), nextHopLogInterval)
	if !emit {
		return
	}
	lg := sessionLogger().With("suppressed", suppressed)
	attrs, err := wu.Attrs()
	if err != nil || attrs == nil {
		lg.Warn(message, "code", codeDoctorBGPMalformedFromPeer, "fix", peerShowFix(s.settings.Address.String()), "peer", s.settings.Address, "next-hop", "unreadable")
		return
	}
	value, err := attrs.GetRaw(attribute.AttrNextHop)
	if err != nil || len(value) != 4 {
		lg.Warn(message, "code", codeDoctorBGPMalformedFromPeer, "fix", peerShowFix(s.settings.Address.String()), "peer", s.settings.Address, "next-hop-octets", len(value))
		return
	}
	nextHop := netip.AddrFrom4([4]byte{value[0], value[1], value[2], value[3]})
	lg.Warn(message, "code", codeDoctorBGPMalformedFromPeer, "fix", peerShowFix(s.settings.Address.String()), "peer", s.settings.Address, "next-hop", nextHop)
}

// withdrawLegacyAnnouncements leaves explicit withdrawals and MP routes intact.
// A semantically invalid NEXT_HOP belongs only to the legacy IPv4 announcements,
// so it must not discard unrelated MP_REACH routes in the same UPDATE.
func (s *Session) withdrawLegacyAnnouncements(wu *wireu.WireUpdate) *wireu.WireUpdate {
	body := wu.Payload()
	withdrawnLen := int(binary.BigEndian.Uint16(body[:2]))
	attrOffset := 2 + withdrawnLen
	attrLen := int(binary.BigEndian.Uint16(body[attrOffset : attrOffset+2]))
	nlriOffset := attrOffset + 2 + attrLen
	nlri := body[nlriOffset:]
	out := make([]byte, len(body))
	binary.BigEndian.PutUint16(out[:2], uint16(withdrawnLen+len(nlri)))
	copy(out[2:], body[2:attrOffset])
	copy(out[attrOffset:], nlri)
	copy(out[attrOffset+len(nlri):], body[attrOffset:nlriOffset])
	rewritten := wireu.NewWireUpdate(out, wu.SourceCtxID())
	rewritten.SetSourceID(wu.SourceID())
	return rewritten
}

// offLinkNextHopStep names the check below as the ingress step that refused a
// route, on the update-filtered rail and in the diagnostics of a denial.
const offLinkNextHopStep = "link-local-next-hop"

// offLinkLinkLocalNextHop answers the Link-Local next hop of an MP_REACH_NLRI
// announcement that offers no other address to forward to, and whether that
// address is on no link Ze shares with the sender (linkLocalUsable). The address is
// invalid when wu holds no such announcement, or when nothing judges this sender.
//
// draft-ietf-idr-linklocal-capability Section 4, of a multihop external peer:
// "If a BGP speaker receives a route with a link-local-only next hop, the route
// SHOULD be considered unusable for forwarding, consistent with the next-hop
// resolvability requirements described in [RFC4271]."
// RFC 4271 Section 9.1.2: "If the NEXT_HOP attribute of a BGP route depicts an
// address that is not resolvable, or if it would become unresolvable if the
// route was installed in the routing table, the BGP route MUST be excluded from
// the Phase 2 decision function."
//
// A Link-Local address names a host on one link. A sender more than one hop away
// shares no link with this speaker, so nothing here can resolve the address. That
// holds for an internal sender too, and with or without capability 77, so the
// test reads neither. The quoted text is the reason for the check, not another
// implementation: FRR (bgp_mp_reach_parse) withdraws such a route only when it
// knows no interface for the peer, and it finds that interface from the session's
// local address, so on an ordinary multihop session it keeps the route.
//
// The 32-octet fields that hold no Global, :: or a Link-Local followed by a
// Link-Local (Section 6), forward to a Link-Local alone and get the same answer.
// A Global beside the Link-Local is a next hop the RIB can resolve, so such a
// route passes. RFC 8955 Section 4 gives a FlowSpec route no next hop to judge.
//
// An unreadable interface table, neighbor table or route changes no answer
// (takeLinkTablesLocked, readSenderDistance).
func (s *Session) offLinkLinkLocalNextHop(wu *wireu.WireUpdate) (netip.Addr, bool) {
	if !s.judgesLinkLocalNextHops() {
		return netip.Addr{}, false
	}
	reach, err := wu.MPReach()
	// refuse-by-default: guards refuseOffLinkRoutes -- the RFC 7606 walk has already judged a malformed MP_REACH_NLRI
	if err != nil {
		return netip.Addr{}, false
	}
	if len(reach.NLRIBytes()) == 0 {
		return netip.Addr{}, false // No MP announcement, so no route to judge.
	}
	if ribevents.IsFlowSpec(reach.Family()) {
		return netip.Addr{}, false
	}
	afi := attribute.AFI(reach.AFI())
	hops, err := attribute.MPNextHopProfile(afi, attribute.SAFI(reach.SAFI())).DecodeNextHopField(afi, reach.NextHopBytes())
	// refuse-by-default: guards refuseOffLinkRoutes -- a field of unknown layout holds no address this check can call Link-Local
	if err != nil {
		return netip.Addr{}, false
	}
	var linkLocal netip.Addr
	for _, hop := range hops.Slice() {
		if hop.IsUnspecified() {
			continue
		}
		if hop.Unmap().Is4() {
			return netip.Addr{}, false
		}
		if !hop.IsLinkLocalUnicast() {
			return netip.Addr{}, false
		}
		linkLocal = hop
	}
	if !linkLocal.IsValid() {
		return netip.Addr{}, false
	}
	return linkLocal, !s.linkLocalUsable(linkLocal)
}

// refuseOffLinkRoutes takes the routes of wu that offLinkLinkLocalNextHop finds
// out of it. wu is an UPDATE the import policy accepted: an import filter can
// give the route an address Ze resolves, so the received next hop decides
// nothing before the filters ran. received is the body the peer sent.
//
// kept is the body without those routes, nil when it would name no route at all.
// refused is the UPDATE of those routes alone, with the attributes the peer sent.
// The caller MUST withdraw refused (enqueueFilteredIngress), count it on the peer
// and wake the peer's route recheck (recordOffLinkRefusal). found is false when
// wu holds no such route; kept and refused are then nil and wu stands.
func (s *Session) refuseOffLinkRoutes(received []byte, wu *wireu.WireUpdate) (kept, refused []byte, found bool) {
	nextHop, offLink := s.offLinkLinkLocalNextHop(wu)
	if !nextHop.IsValid() {
		return nil, nil, false
	}
	reach, err := wu.MPReach()
	if err != nil {
		panic("BUG: refuseOffLinkRoutes: offLinkLinkLocalNextHop judged an unreadable MP_REACH_NLRI")
	}
	if !offLink {
		if s.keepLinkLocalRoute(reach.Family(), nextHop) {
			return nil, nil, false
		}
	}
	s.oweOffLinkRefresh(reach.Family(), nextHop)
	// The address is judged again after it is recorded: a route or a neighbor that
	// made it usable in between may have found nothing to ask for.
	if s.linkLocalUsable(nextHop) {
		return nil, nil, false
	}
	s.logOffLinkNextHopRoute(reach.Family(), nextHop)
	kept, refused = splitOffLinkRoutes(received, wu.Payload())
	return kept, refused, true
}

// logOffLinkNextHopRoute writes the operator's record of the routes
// refuseOffLinkRoutes refused. Like logIgnoredNextHopRoute it logs at Warn, one
// record per peer in each nextHopLogInterval. The peer's refusal record counts
// every route; this one adds a next hop. The UPDATE is well formed, so the record
// does not carry the malformed-UPDATE code.
func (s *Session) logOffLinkNextHopRoute(fam family.Family, nextHop netip.Addr) {
	emit, suppressed := s.nextHopLog.refused.allow(s.nowUnixNano(), nextHopLogInterval)
	if !emit {
		return
	}
	reason := "the route to this peer goes through another router"
	if route := s.senderRoute.Load(); route != nil && route.Attachment == network.AttachmentLinkLocalGateway {
		reason = "the address is neither the link-local gateway of the route to this peer nor a resolved neighbor on that link"
	}
	sessionLogger().Warn("route ignored: its only next hop is link-local, on no link Ze shares with this peer",
		"code", codeDoctorBGPReceivedRouteRefused, "fix", peerShowFix(s.settings.Address.String()),
		"peer", s.settings.Address, "next-hop", nextHop, "family", fam, "reason", reason,
		"rfc", draftLinkLocalSection4, "suppressed", suppressed,
		"action", "the routes are treated as withdrawn; make the peer send a global IPv6 next hop, set one in an import filter, or peer over the shared link")
}

// mpUnreachHeaderLen is the AFI and SAFI an MP_UNREACH_NLRI value opens with (RFC
// 4760 Section 4). A value that stops there withdraws nothing.
const mpUnreachHeaderLen = 3

// splitOffLinkRoutes splits body, which MUST hold an MP_REACH_NLRI, into the
// UPDATE without that attribute and the UPDATE of its routes alone
// (refuseOffLinkRoutes). Both answers own their bytes.
//
//	[withdrawn-len: 2][withdrawn][attr-len: 2][attributes][NLRI]
//
// kept is nil when no IPv4 route, no IPv4 withdrawal and no MP withdrawal is
// left. An MP_UNREACH_NLRI naming only its family is not one of those: alone in
// an UPDATE it is the End-of-RIB marker of that family (RFC 4724 Section 2),
// which the peer did not send.
func splitOffLinkRoutes(received, body []byte) (kept, refused []byte) {
	attrs, nlri := updateAttributesAndNLRI(body)
	rest := withoutAttribute(attrs, attribute.AttrMPReachNLRI)
	_, _, unreach, _ := attribute.AttrFind(rest, attribute.AttrMPUnreachNLRI)
	switch {
	case len(nlri) > 0, len(unreach) > mpUnreachHeaderLen:
		kept = message.RebuildUpdateBody(body, rest)
	case binary.BigEndian.Uint16(body[:2]) > 0:
		// IPv4 withdrawals alone: no route is left for an attribute to describe.
		kept = message.RebuildUpdateBody(body, nil)
	}

	receivedAttrs, _ := updateAttributesAndNLRI(received)
	routes := withoutAttribute(withoutAttribute(receivedAttrs, attribute.AttrMPReachNLRI), attribute.AttrMPUnreachNLRI)
	routes = append(routes, mpAttributeAsReceived(attrs, attribute.AttrMPReachNLRI)...)
	// An empty UPDATE body (both length fields zero) that carries the attributes.
	return kept, message.RebuildUpdateBody([]byte{0, 0, 0, 0}, routes)
}

// updateAttributesAndNLRI answers two sections of a validated UPDATE body.
func updateAttributesAndNLRI(body []byte) (attrs, nlri []byte) {
	start := 2 + int(binary.BigEndian.Uint16(body[:2])) + 2
	end := start + int(binary.BigEndian.Uint16(body[start-2:start]))
	return body[start:end], body[end:]
}

// withoutAttribute answers a copy of attrs without the attribute of code.
func withoutAttribute(attrs []byte, code attribute.AttributeCode) []byte {
	rest := make([]byte, 0, len(attrs))
	start, _, _, found := attribute.AttrFind(attrs, code)
	if !found {
		return append(rest, attrs...)
	}
	rest = append(rest, attrs[:start]...)
	return append(rest, attrs[start+len(mpAttributeAsReceived(attrs, code)):]...)
}

// takeLinkTablesLocked records that tables is the read this session's views come
// from and stores its neighbor table. It answers false, and stores nothing, when a
// later read was published already: the watch fan-out and a connecting session
// read the tables outside nextHopScopeMu, so the older read can arrive second. A
// read with no number comes from a session with no reactor (tests) and is always
// taken. A neighbor table that could not be read leaves the last one in place.
// The caller MUST hold s.nextHopScopeMu.
func (s *Session) takeLinkTablesLocked(tables linkTableRead) bool {
	if tables.seq != 0 && tables.seq < s.linkTableSeq {
		return false
	}
	s.linkTableSeq = tables.seq
	if tables.neighbors.links != nil {
		s.nextHopNeighbors.Store(tables.neighbors.links)
	}
	return true
}

// refreshNextHopScope publishes the views of tables for conn after a watch
// signal, and reports whether the caller owes the peer a route recheck
// (Peer.wakeSenderRecheck). It asks the kernel nothing: the fan-out runs it for
// every peer on every address and neighbor event, under one mutex. A recheck is
// owed when the addresses changed and do not settle the distance, or when routes
// of this peer are refused. An interface table that could not be read leaves the
// session with no address view. Safe for concurrent use.
func (s *Session) refreshNextHopScope(tables linkTableRead, conn net.Conn) (recheck bool) {
	s.nextHopScopeMu.Lock()
	defer s.nextHopScopeMu.Unlock()
	if !s.takeLinkTablesLocked(tables) {
		return s.owesOffLinkRefresh()
	}
	if tables.addrErr != nil {
		s.nextHopScope.Store(nil)
		return s.owesOffLinkRefresh()
	}
	if held := s.nextHopScope.Load(); held != nil && slices.Equal(held.addresses, tables.addresses) {
		return s.owesOffLinkRefresh()
	}
	scope := newReceiveNextHopScope(tables.addresses, conn, s.settings)
	s.nextHopScope.Store(scope)
	if scope.near {
		s.senderRoute.Store(&network.RemoteRoute{Attachment: network.AttachmentOnLink})
		s.routeLookupOwed.Store(false)
		return s.owesOffLinkRefresh()
	}
	return true
}

// rereadNextHopScope reads the interface and neighbor tables for conn, publishes
// the views and settles the sender's distance. Both places that publish a
// connected session MUST call it after they did: an address event that ran before
// found no session or no connection to refresh, and no later event repeats it. A
// route lookup that fails here is repeated by the peer's worker.
//
// On an error the caller MUST end the connection, and the peer retries. A session
// that has just connected has no address view, and one adopted after a collision
// has the view of before the change it may have missed. Nothing would read the
// table again until an address changes.
func (s *Session) rereadNextHopScope(conn net.Conn) error {
	tables := s.readLinkTables()
	if tables.addrErr != nil {
		return fmt.Errorf("read local addresses for NEXT_HOP validation: %w", tables.addrErr)
	}
	s.nextHopScopeMu.Lock()
	if s.takeLinkTablesLocked(tables) {
		s.nextHopScope.Store(newReceiveNextHopScope(tables.addresses, conn, s.settings))
	}
	s.nextHopScopeMu.Unlock()
	// No route was accepted on this connection yet, so a stricter answer owes
	// nothing.
	s.readSenderDistance()
	if s.routeLookupOwed.Load() {
		s.wakeSenderRecheck()
	}
	return nil
}

// oweOffLinkRefresh records that a route of fam was refused because nextHop is
// off-link. The negotiated families bound the families, and offLinkNextHopsMax the
// next hops of each: the peer chooses them, so it must not decide how much Ze
// holds. A next hop past that bound is not recorded, so it alone never makes Ze ask
// for the family again. Safe for concurrent use.
func (s *Session) oweOffLinkRefresh(fam family.Family, nextHop netip.Addr) {
	s.offLinkMu.Lock()
	defer s.offLinkMu.Unlock()
	if s.offLinkFamilies == nil {
		s.offLinkFamilies = make(map[family.Family]map[netip.Addr]struct{})
	}
	nextHops := s.offLinkFamilies[fam]
	if nextHops == nil {
		nextHops = make(map[netip.Addr]struct{}, 1)
		s.offLinkFamilies[fam] = nextHops
	}
	if len(nextHops) < offLinkNextHopsMax {
		nextHops[nextHop] = struct{}{}
	}
}

// keepLinkLocalRoute records that a route of fam whose only next hop is hop was
// judged usable, then judges hop again and reports whether it still is. The worker
// replaces the route to the sender before it reads the record
// (oweKeptLinkLocalFamilies), so a route judged on the old one is either in the
// record it reads or refused here. A family stays recorded when its route goes
// away, which costs one needless request at most. Safe for concurrent use.
func (s *Session) keepLinkLocalRoute(fam family.Family, hop netip.Addr) bool {
	s.offLinkMu.Lock()
	if s.linkLocalKept == nil {
		s.linkLocalKept = make(map[family.Family]struct{})
	}
	s.linkLocalKept[fam] = struct{}{}
	s.offLinkMu.Unlock()
	return s.linkLocalUsable(hop)
}

// oweKeptLinkLocalFamilies moves the families keepLinkLocalRoute recorded to the
// ones whose routes the peer is to send again. The caller MUST have stored the
// stricter route in senderRoute. Safe for concurrent use.
func (s *Session) oweKeptLinkLocalFamilies() {
	s.offLinkMu.Lock()
	defer s.offLinkMu.Unlock()
	if s.refreshOwed == nil {
		s.refreshOwed = make(map[family.Family]struct{}, len(s.linkLocalKept))
	}
	maps.Copy(s.refreshOwed, s.linkLocalKept)
	clear(s.linkLocalKept)
}

// owesOffLinkRefresh reports whether routes of this peer are refused as off-link.
// Safe for concurrent use.
func (s *Session) owesOffLinkRefresh() bool {
	s.offLinkMu.Lock()
	defer s.offLinkMu.Unlock()
	return len(s.offLinkFamilies) > 0
}

// takeOffLinkRefresh answers the families whose routes the peer is to send again,
// in (AFI, SAFI) order: rejudge, the families a stricter route owes
// (oweKeptLinkLocalFamilies), and each family with a refused next hop that is
// usable now. It forgets the refused and the kept next hops of every family it
// answers, because the peer sends all its routes of it again. Safe for concurrent
// use.
func (s *Session) takeOffLinkRefresh(rejudge []family.Family) []family.Family {
	asked := make(map[family.Family]struct{}, len(rejudge))
	for _, fam := range rejudge {
		asked[fam] = struct{}{}
	}
	s.offLinkMu.Lock()
	maps.Copy(asked, s.refreshOwed)
	clear(s.refreshOwed)
	for fam, nextHops := range s.offLinkFamilies {
		for nextHop := range nextHops {
			if s.linkLocalUsable(nextHop) {
				asked[fam] = struct{}{}
				break
			}
		}
	}
	for fam := range asked {
		delete(s.offLinkFamilies, fam)
		delete(s.linkLocalKept, fam)
	}
	s.offLinkMu.Unlock()
	return slices.SortedFunc(maps.Keys(asked), func(a, b family.Family) int {
		return cmp.Or(cmp.Compare(a.AFI, b.AFI), cmp.Compare(a.SAFI, b.SAFI))
	})
}
