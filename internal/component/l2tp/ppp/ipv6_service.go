// Design: docs/research/l2tpv2-ze-integration.md -- IPv6 service lifecycle for PPP sessions
// RFC: standards/rfc/short/rfc5072.md -- RFC 5072 Section 5 (link-local address of a PPP interface)
// RFC: standards/rfc/short/rfc9915.md -- RFC 9915 delegating-router server role for IA_PD
// Related: ra.go -- RA message building
// Related: dhcpv6.go -- DHCPv6 codec
// Related: dhcpv6_carrier.go -- DHCPv6 carrier worker
// Related: session_run.go -- afterLCPOpen starts this, teardownNCPResources stops it

package ppp

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"sync"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// DHCPv6Lifetimes holds the lease timing parameters for DHCPv6-PD replies.
// Zero values are replaced with defaults.
type DHCPv6Lifetimes struct {
	T1            uint32
	T2            uint32
	PrefLifetime  uint32
	ValidLifetime uint32
}

func dhcpv6LifetimeDefaults(l DHCPv6Lifetimes) DHCPv6Lifetimes {
	if l.T1 == 0 {
		l.T1 = 302400
	}
	if l.T2 == 0 {
		l.T2 = 483840
	}
	if l.PrefLifetime == 0 {
		l.PrefLifetime = 604800
	}
	if l.ValidLifetime == 0 {
		l.ValidLifetime = 2592000
	}
	return l
}

// iPv6ServiceConfig holds the parameters needed to start RA and DHCPv6
// services on a PPP session's interface.
type iPv6ServiceConfig struct {
	TunnelID         uint16
	SessionID        uint16
	LocalInterfaceID [8]byte
	PeerInterfaceID  [8]byte
	Dataplane        SessionHandle
	Lifetimes        DHCPv6Lifetimes
	// ReleasePrefix returns the delegated prefix to the pool that allocated
	// it. It runs once per allocation: on a DHCPv6 Release that names the
	// lease, or on Stop when no Release came first. Nil releases nothing.
	ReleasePrefix func(netip.Prefix)
	// FramedRoutes are the accepted profile's Framed-IPv6-Route entries,
	// installed at service start through the session interface, via the
	// peer's link-local address or as a device route (framed_route.go,
	// installFramedRoutes).
	FramedRoutes []l2tpevents.FramedRoute
}

// IPv6Service manages the RA sender and DHCPv6-PD server for a single
// PPP session. Created by startIPv6Service; stopped
// by Stop(). The session goroutine owns the lifecycle.
type IPv6Service struct {
	cfg       iPv6ServiceConfig
	lifetimes DHCPv6Lifetimes
	stop      func() error
	stopOnce  sync.Once
	stopErr   error       // original one-time stop result, never rewritten by reconciliation
	carrier   IPv6Carrier // exact immutable carrier, including acquisition error pairs
	stopped   bool        // protected by mu; workers/final RA already completed

	mu sync.Mutex
	// delegatedPrefix is the prefix this session's pool allocated, offered by
	// a Solicit or bound by a Request, and invalid while the session holds none.
	delegatedPrefix netip.Prefix
	// binding is the RFC 9915 binding of delegatedPrefix, set by the Request
	// that assigned it, and nil while the prefix is only offered or none is
	// held. A non-nil binding implies a valid delegatedPrefix: every path that
	// clears the prefix clears the binding with it.
	binding            *pdBinding
	routeInstalled     bool
	linkLocalInstalled bool
	// framedRoutes holds a receipt for each Framed-IPv6-Route the service
	// asked its data plane to install, recorded before the call so an
	// uncertain add is still withdrawn. Only confirmed withdrawal removes one.
	framedRoutes []framedRouteReceipt
}

func newIPv6Service(cfg iPv6ServiceConfig) *IPv6Service {
	return &IPv6Service{
		cfg:       cfg,
		lifetimes: dhcpv6LifetimeDefaults(cfg.Lifetimes),
	}
}

// Stop terminates the RA and DHCPv6 goroutines, removes any installed
// route, and releases the delegated prefix back to the pool.
// Safe for concurrent use: worker shutdown completes once, and resource
// withdrawals serialize under mu. A failed withdrawal retains its state for a
// later retry. The caller MUST NOT begin another network lifetime after an
// error; final transport teardown still closes the session handle.
func (s *IPv6Service) Stop() error {
	if s == nil {
		return nil
	}
	return errors.Join(s.stopWriters(), s.cleanupPrefix(), s.withdrawLinkAddressing())
}

// stopWriters joins the actual RA/DHCPv6 workers, including the final
// advertisement, without withdrawing addresses/routes. The owner can then
// seal forwarding and sample traffic before resource cleanup changes the unit.
func (s *IPv6Service) stopWriters() error {
	if s == nil {
		return nil
	}
	s.stopOnce.Do(func() {
		var cause error
		if s.stop != nil {
			cause = s.stop()
		}
		s.mu.Lock()
		s.stopErr, s.stopped = cause, true
		s.mu.Unlock()
	})
	s.mu.Lock()
	cause := s.stopErr
	s.mu.Unlock()
	return cause
}

// linkLocalPrefixBits is the length of the link-local prefix FE80::/64 that
// RFC 5072 Section 5 forms a PPP link-local address in.
const linkLocalPrefixBits = 64

// installLinkLocal puts the negotiated link-local pair on pppN. Linux
// autoconfigures a link-local address only on the device types
// addrconf_dev_config lists (net/ipv6/addrconf.c), and ARPHRD_PPP is not one,
// so without this pppN has no link-local address. Every Router Advertisement
// sent there would then break RFC 4861 Section 4.2, and DHCPv6 replies would
// leave from no link-local source either.
//
// RFC 5072 Section 5: "The negotiated interface identifier is used by the
// local end of the PPP link to autoconfigure an IPv6 link-local unicast
// address for the PPP interface."
// RFC 4861 Section 4.2: the Router Advertisement Source Address "MUST be the
// link-local address assigned to the interface from which this message is
// sent." This installs that address.
func (s *IPv6Service) installLinkLocal() error {
	local := netip.PrefixFrom(linkLocalFromInterfaceID(s.cfg.LocalInterfaceID), linkLocalPrefixBits)
	peer := netip.PrefixFrom(linkLocalFromInterfaceID(s.cfg.PeerInterfaceID), linkLocalPrefixBits)
	s.mu.Lock()
	defer s.mu.Unlock()
	// An add error can follow a partial native install. Stop MUST retain and
	// withdraw this attempted pair, even when installation was not confirmed.
	s.linkLocalInstalled = true
	if err := s.cfg.Dataplane.AddAddressP2P(local, peer); err != nil {
		return err
	}
	return nil
}

// withdrawLinkAddressing withdraws the framed routes, then the link-local
// pair they resolve through. A failed route removal keeps the pair for the
// retry, as the IPv4 family keeps its address (ncp.go, withdrawNCPFamilyLocked).
func (s *IPv6Service) withdrawLinkAddressing() error {
	if err := s.removeFramedRoutes(); err != nil {
		return err
	}
	return s.removeLinkLocal()
}

// removeLinkLocal withdraws the pair installLinkLocal put on pppN, so an
// IPv6CP renegotiation inside one session installs its new pair cleanly.
func (s *IPv6Service) removeLinkLocal() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.linkLocalInstalled {
		return nil
	}
	local := netip.PrefixFrom(linkLocalFromInterfaceID(s.cfg.LocalInterfaceID), linkLocalPrefixBits)
	if err := s.cfg.Dataplane.RemoveAddress(local); err != nil {
		return err
	}
	s.linkLocalInstalled = false
	return nil
}

func (s *IPv6Service) cleanupPrefix() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.routeInstalled {
		peerLL := linkLocalFromInterfaceID(s.cfg.PeerInterfaceID)
		if err := s.cfg.Dataplane.RemoveRoute(s.delegatedPrefix, peerLL, 0, rtproto.Iface); err != nil {
			return err
		}
		s.routeInstalled = false
	}
	if s.delegatedPrefix.IsValid() {
		if s.cfg.ReleasePrefix != nil {
			s.cfg.ReleasePrefix(s.delegatedPrefix)
		}
		s.delegatedPrefix = netip.Prefix{}
		s.binding = nil
	}
	return nil
}

func (s *IPv6Service) installRoute(prefix netip.Prefix) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	peerLL := linkLocalFromInterfaceID(s.cfg.PeerInterfaceID)
	// Stop MUST withdraw an attempted route before releasing its prefix,
	// including when the add's reply cannot confirm whether it took effect.
	s.delegatedPrefix = prefix
	s.routeInstalled = true
	if err := s.cfg.Dataplane.AddRoute(prefix, peerLL, 0, rtproto.Iface); err != nil {
		return err
	}
	return nil
}

// pdBinding is the RFC 9915 binding of the delegated prefix: the client and
// the IA_PD of that client the prefix is assigned to. A Request creates it; a
// Solicit only offers the prefix and creates none.
//
// RFC 9915 Section 4.2: "A binding containing information about an IA is
// indexed by the tuple <DUID, IA-type, IAID> (where IA-type is the type of
// lease in the IA -- for example, address or delegated prefix)." Ze serves
// only IA_PD, so the client's DUID and the IAID identify a binding.
type pdBinding struct {
	// client is the Client Identifier of the Request that created the
	// binding. parseDUID copies it out of the received buffer.
	client *DHCPv6DUID
	iaid   uint32
}

// holds reports whether b binds the IA_PD iaid of client. A nil binding
// holds none.
func (b *pdBinding) holds(client *DHCPv6DUID, iaid uint32) bool {
	if b == nil {
		return false
	}
	if b.iaid != iaid {
		return false
	}
	return duidEqual(b.client, client)
}

// The status messages for a user that the Status Codes of this server carry.
const (
	noBindingStatusMessage     = "no binding for this IA_PD"
	noPoolStatusMessage        = "no pool configured"
	poolExhaustedStatusMessage = "pool exhausted"
	prefixTakenStatusMessage   = "this session's prefix is delegated to another IA_PD"
	releasedStatusMessage      = "released"
)

// handleDHCPv6 processes a parsed DHCPv6 message and returns response
// bytes (or nil if no response needed). allocPrefix takes a prefix from the
// session's pool, for a Solicit or a Request, when the session holds none.
func (s *IPv6Service) handleDHCPv6(msg *dHCPv6Message, serverID DHCPv6DUID, allocPrefix func() (netip.Prefix, bool)) ([]byte, error) {
	switch msg.Type {
	case DHCPv6Solicit:
		return s.handleSolicit(msg, serverID, allocPrefix)
	case DHCPv6Request:
		return s.handleRequest(msg, serverID, allocPrefix)
	case DHCPv6Renew:
		return s.handleRenew(msg, serverID)
	case DHCPv6Rebind:
		return s.handleRebind(msg, serverID)
	case DHCPv6Release:
		return s.handleRelease(msg, serverID)
	}
	return nil, nil
}

// handleSolicit answers a Solicit with an Advertise. One IA_PD of the message
// is offered the session's prefix, allocated from the pool when the session
// holds none; every other IA_PD gets NoPrefixAvail. The offer creates no
// binding, so a Renew or Rebind before the Request is answered NoBinding.
func (s *IPv6Service) handleSolicit(msg *dHCPv6Message, serverID DHCPv6DUID, allocPrefix func() (netip.Prefix, bool)) ([]byte, error) {
	// RFC 9915 Section 16.2: "Servers MUST discard any Solicit messages that
	// do not include a Client Identifier option or that do include a Server
	// Identifier option."
	if msg.ClientID == nil {
		return nil, nil
	}
	if msg.ServerID != nil {
		return nil, nil
	}
	// Ze serves only IA_PD, so a Solicit that names none asks for nothing Ze
	// assigns.
	if msg.iaPDEntries == 0 {
		return nil, nil
	}
	offer := s.offerIAPD(msg, allocPrefix)
	// RFC 9915 Section 18.3.1: "If (1) the server is permitted to respond to
	// the client, (2) the client has not included a Rapid Commit option (see
	// Section 21.14) in the Solicit message, or (3) the server has not been
	// configured to respond with committed assignments of leases and other
	// resources, the server sends an Advertise message to the client as
	// described in Section 18.3.9." Ze commits no assignment on a Solicit.
	return s.offerReply(msg, serverID, DHCPv6Advertise, offer)
}

// handleRequest answers a Request with a Reply. The IA_PD offerIAPD picks gets
// the session's prefix: its route is installed and the client's binding of
// that IA_PD recorded. Every other IA_PD gets NoPrefixAvail.
func (s *IPv6Service) handleRequest(msg *dHCPv6Message, serverID DHCPv6DUID, allocPrefix func() (netip.Prefix, bool)) ([]byte, error) {
	// RFC 9915 Section 16.4: "Servers MUST discard any received Request
	// message that meets any of the following conditions:" the message has no
	// Server Identifier option, one that does not match the server's DUID, or
	// no Client Identifier option. duidEqual refuses an absent Server
	// Identifier.
	if msg.ClientID == nil {
		return nil, nil
	}
	if !duidEqual(msg.ServerID, &serverID) {
		return nil, nil
	}
	// Ze serves only IA_PD, so a Request that names none asks for nothing Ze
	// assigns.
	if msg.iaPDEntries == 0 {
		return nil, nil
	}
	offer := s.offerIAPD(msg, allocPrefix)
	if offer.offered {
		if err := s.installRoute(offer.prefix); err != nil {
			return nil, err
		}
		// RFC 9915 Section 18.3.2: "When the server receives a valid Request
		// message, the server creates the bindings for that client according to
		// the server's policy and configuration information and records the IAs
		// and other information requested by the client."
		s.bind(msg.ClientID, offer.iaid)
	}
	return s.offerReply(msg, serverID, DHCPv6Reply, offer)
}

// pdOffer is what a Solicit or a Request is answered with: the IA_PD that is
// assigned the session's prefix, or, when none is, the status message of the
// NoPrefixAvail every IA_PD gets.
type pdOffer struct {
	offered bool
	// iaid and prefix are the IA_PD and its prefix while offered is true.
	iaid   uint32
	prefix netip.Prefix
	// refusal is the NoPrefixAvail status message while offered is false.
	refusal string
}

// offerIAPD picks the IA_PD of a Solicit or Request that the session's one
// prefix goes to. A binding keeps the prefix for the IA_PD it binds, so only
// that client's IA_PD of that IAID is offered it. With no binding, the first
// IA_PD naming the prefix the session holds is preferred, else the first
// IA_PD, and a session holding no prefix allocates one from its pool. The
// caller has checked that msg names at least one IA_PD.
func (s *IPv6Service) offerIAPD(msg *dHCPv6Message, allocPrefix func() (netip.Prefix, bool)) pdOffer {
	s.mu.Lock()
	held, binding := s.delegatedPrefix, s.binding
	s.mu.Unlock()
	if binding != nil {
		for pd := range msg.iaPDs() {
			if binding.holds(msg.ClientID, pd.IAID()) {
				return pdOffer{offered: true, iaid: pd.IAID(), prefix: held}
			}
		}
		return pdOffer{refusal: prefixTakenStatusMessage}
	}
	iaid := chooseIAPD(msg, held)
	// One service owns one prefix. A retransmission MUST NOT replace the
	// cleanup key of a possibly installed route or leak another lease.
	if held.IsValid() {
		return pdOffer{offered: true, iaid: iaid, prefix: held}
	}
	if allocPrefix == nil {
		return pdOffer{refusal: noPoolStatusMessage}
	}
	prefix, ok := allocPrefix()
	if !ok {
		return pdOffer{refusal: poolExhaustedStatusMessage}
	}
	s.mu.Lock()
	s.delegatedPrefix = prefix
	s.mu.Unlock()
	return pdOffer{offered: true, iaid: iaid, prefix: prefix}
}

// chooseIAPD returns the IAID of the first IA_PD of msg that names held, or of
// its first IA_PD when none does. The caller has checked that msg names at
// least one IA_PD, so the first IAID is always set.
func chooseIAPD(msg *dHCPv6Message, held netip.Prefix) uint32 {
	var first uint32
	seen := false
	for pd := range msg.iaPDs() {
		if namesPrefix(pd, held) {
			return pd.IAID()
		}
		if !seen {
			first, seen = pd.IAID(), true
		}
	}
	return first
}

// namesPrefix reports whether one of the IA_PD's IA Prefix options names
// prefix. An invalid prefix is named by none.
func namesPrefix(pd dhcpv6IAPD, prefix netip.Prefix) bool {
	if !prefix.IsValid() {
		return false
	}
	for named := range pd.Prefixes() {
		if named.Prefix == prefix {
			return true
		}
	}
	return false
}

// offerReply writes the Advertise or Reply that answers a Solicit or Request
// with offer: the offered IA_PD gets the prefix with the configured lifetimes,
// and every other IA_PD of msg gets NoPrefixAvail. Only the first IA_PD with
// the offered IAID gets the prefix, so a message naming one IAID twice is not
// told it holds two leases. No prefix the client named and Ze does not assign
// is echoed back.
func (s *IPv6Service) offerReply(msg *dHCPv6Message, serverID DHCPv6DUID, msgType uint8, offer pdOffer) ([]byte, error) {
	var buf [dhcpv6ReplyOctetsMax]byte
	w := dhcpv6Reply{buf: buf[:]}
	// RFC 9915 Section 18.3.2: "The server constructs a Reply message by
	// setting the "msg-type" field to REPLY and copying the transaction ID
	// from the Request message into the "transaction-id" field."
	w.header(msgType, msg.TransactionID, &serverID, msg.ClientID)
	pending, refusal := offer.offered, offer.refusal
	if offer.offered {
		refusal = prefixTakenStatusMessage
	}
	for pd := range msg.iaPDs() {
		if pending {
			if pd.IAID() == offer.iaid {
				// RFC 9915 Section 18.3.2: "The server MUST NOT include any
				// addresses or delegated prefixes in the IA that the server
				// does not assign to the client."
				w.closeIAPD(s.openLeaseIAPD(&w, pd.IAID(), offer.prefix))
				pending = false
				continue
			}
		}
		// RFC 9915 Section 18.3.2: "For any IA_PD option (see Section 21.21)
		// in the Request message to which the server cannot assign any
		// delegated prefixes, the server MUST return the IA_PD option in the
		// Reply message with no prefixes in the IA_PD and with a Status Code
		// option containing status code NoPrefixAvail in the IA_PD."
		// Section 18.3.9 says the same of the Advertise (statusIAPD).
		w.statusIAPD(pd.IAID(), D6StatusNoPrefixAvail, refusal)
	}
	return w.bytes()
}

// openLeaseIAPD opens the IA_PD iaid and writes lease into it with the
// configured lifetimes, and returns the IA_PD's start for closeIAPD. Every
// lease-carrying IA_PD of one reply gets the same configured T1 and T2.
//
// RFC 9915 Section 18.3.2: "The T1/T2 times set in each applicable IA option
// for a Reply MUST be the same values across all IAs."
func (s *IPv6Service) openLeaseIAPD(w *dhcpv6Reply, iaid uint32, lease netip.Prefix) int {
	start := w.openIAPD(iaid, s.lifetimes.T1, s.lifetimes.T2)
	w.iaPrefix(lease, s.lifetimes.PrefLifetime, s.lifetimes.ValidLifetime)
	return start
}

// handleRenew answers a Renew, IA_PD by IA_PD. The IA_PD the client's binding
// holds gets its prefix back with fresh lifetimes, plus every other prefix it
// names with lifetimes of 0; any other IA_PD, of this client or another, gets
// NoBinding, and the bound lease is left as it was. Ze creates no binding on a
// Renew: only a Request does.
func (s *IPv6Service) handleRenew(msg *dHCPv6Message, serverID DHCPv6DUID) ([]byte, error) {
	// RFC 9915 Section 16.6: "Servers MUST discard any received Renew message
	// that meets any of the following conditions:" the message has no Server
	// Identifier option, one that does not match this server's, or no Client
	// Identifier option. duidEqual refuses an absent Server Identifier.
	if msg.ClientID == nil {
		return nil, nil
	}
	if !duidEqual(msg.ServerID, &serverID) {
		return nil, nil
	}
	// Ze serves only IA_PD, so a Renew that names none has nothing to renew.
	if msg.iaPDEntries == 0 {
		return nil, nil
	}
	var buf [dhcpv6ReplyOctetsMax]byte
	w := dhcpv6Reply{buf: buf[:]}
	// RFC 9915 Section 18.3.4: "The server constructs a Reply message by
	// setting the "msg-type" field to REPLY and copying the transaction ID
	// from the Renew message into the "transaction-id" field."
	w.header(DHCPv6Reply, msg.TransactionID, &serverID, msg.ClientID)
	for pd := range msg.iaPDs() {
		// RFC 9915 Section 18.3.4: "For each IA in the Renew message from a
		// client, the server locates the client's binding and verifies that
		// the information in the IA from the client matches the information
		// stored for that client."
		if lease, bound := s.boundPrefix(msg.ClientID, pd.IAID()); bound {
			// RFC 9915 Section 18.3.4: "If the server finds the client entry
			// for the IA, the server sends the IA back to the client with new
			// lifetimes and, if applicable, T1/T2 times."
			start := s.openLeaseIAPD(&w, pd.IAID(), lease)
			// RFC 9915 Section 18.3.4: "If the server finds that any of the
			// delegated prefixes in the IA are not appropriate for the link to
			// which the client is attached, the server returns the delegated
			// prefix to the client with lifetimes of 0."
			writeStalePrefixes(&w, pd, lease)
			w.closeIAPD(start)
			continue
		}
		// RFC 9915 Section 18.3.4: "If the server does not support creation of
		// new bindings for the client sending a Renew message or if this
		// behavior is disabled according to the server's policy or
		// configuration information, the server returns the IA option
		// containing a Status Code option with the NoBinding status code and a
		// status message for a user."
		w.statusIAPD(pd.IAID(), D6StatusNoBinding, noBindingStatusMessage)
	}
	return w.bytes()
}

// handleRebind answers a Rebind, IA_PD by IA_PD. The IA_PD the client's
// binding holds gets its prefix back with fresh lifetimes, plus every other
// prefix it names with lifetimes of 0. An unbound IA_PD that names prefixes
// this session does not hold gets those prefixes back with lifetimes of 0,
// and any other unbound IA_PD gets NoBinding. Ze creates no binding on a
// Rebind.
func (s *IPv6Service) handleRebind(msg *dHCPv6Message, serverID DHCPv6DUID) ([]byte, error) {
	// RFC 9915 Section 16.7: "Servers MUST discard any received Rebind
	// messages that do not include a Client Identifier option (see Section
	// 21.2) or that do include a Server Identifier option (see Section 21.3)."
	if msg.ClientID == nil {
		return nil, nil
	}
	if msg.ServerID != nil {
		return nil, nil
	}
	// Ze serves only IA_PD, so a Rebind that names none has nothing to rebind.
	if msg.iaPDEntries == 0 {
		return nil, nil
	}
	var buf [dhcpv6ReplyOctetsMax]byte
	w := dhcpv6Reply{buf: buf[:]}
	// RFC 9915 Section 18.3.5: "The server constructs a Reply message by
	// setting the "msg-type" field to REPLY and copying the transaction ID
	// from the Rebind message into the "transaction-id" field."
	w.header(DHCPv6Reply, msg.TransactionID, &serverID, msg.ClientID)
	for pd := range msg.iaPDs() {
		// RFC 9915 Section 18.3.5: "If the server finds the client entry for
		// the IA and the server determines that the addresses or delegated
		// prefixes in the IA are appropriate for the link to which the
		// client's interface is attached according to the server's explicit
		// configuration information, the server SHOULD send the IA back to the
		// client with new lifetimes and, if applicable, T1/T2 values."
		if lease, bound := s.boundPrefix(msg.ClientID, pd.IAID()); bound {
			start := s.openLeaseIAPD(&w, pd.IAID(), lease)
			// RFC 9915 Section 18.3.5: "If the server finds that the client
			// entry for the IA and any of the addresses or delegated prefixes
			// are no longer appropriate for the link to which the client's
			// interface is attached according to the server's explicit
			// configuration information, the server returns those addresses
			// or delegated prefixes to the client with lifetimes of 0."
			writeStalePrefixes(&w, pd, lease)
			w.closeIAPD(start)
			continue
		}
		held := s.heldPrefix()
		if namesStalePrefix(pd, held) {
			// RFC 9915 Section 18.3.5: "For any delegated prefix that is not
			// appropriate for the link to which the client's interface is
			// attached, the server MAY include the IA Prefix option with
			// lifetimes of 0.  The Reply with lifetimes of 0 constitutes an
			// explicit notification to the client that the specific addresses
			// and delegated prefixes are no longer valid and MUST NOT be used
			// by the client."
			start := w.openIAPD(pd.IAID(), 0, 0)
			writeStalePrefixes(&w, pd, held)
			w.closeIAPD(start)
			continue
		}
		// RFC 9915 Section 18.3.5: "If the server does not support creation of
		// new bindings for the client sending a Rebind message or if this
		// behavior is disabled according to the server's policy or
		// configuration information, the server returns the IA option
		// containing a Status Code option with the NoBinding status code and a
		// status message for a user."
		w.statusIAPD(pd.IAID(), D6StatusNoBinding, noBindingStatusMessage)
	}
	return w.bytes()
}

// staleNamedPrefix reports whether a prefix a client named is not appropriate
// for this link. A prefix is appropriate for a PPP link only while it is the
// prefix delegated to that link's session, held. A prefix of all zeros names
// no lease: it is a prefix-length hint (RFC 9915 Section 18.3.4), so it is not
// stale, nor is a prefix whose length exceeds 128, which names nothing.
func staleNamedPrefix(named, held netip.Prefix) bool {
	if !named.IsValid() {
		return false
	}
	if named.Addr().IsUnspecified() {
		return false
	}
	return named != held
}

// namesStalePrefix reports whether the IA_PD names a prefix that is not
// appropriate for this link (staleNamedPrefix).
func namesStalePrefix(pd dhcpv6IAPD, held netip.Prefix) bool {
	for named := range pd.Prefixes() {
		if staleNamedPrefix(named.Prefix, held) {
			return true
		}
	}
	return false
}

// writeStalePrefixes writes, inside the IA_PD w has open, every prefix the
// IA_PD names that is not appropriate for this link, with lifetimes of 0.
func writeStalePrefixes(w *dhcpv6Reply, pd dhcpv6IAPD, held netip.Prefix) {
	for named := range pd.Prefixes() {
		if staleNamedPrefix(named.Prefix, held) {
			w.iaPrefix(named.Prefix, 0, 0)
		}
	}
}

// boundPrefix returns the delegated prefix when the client's binding holds the
// IA_PD iaid, and false when this service holds no binding or holds it for
// another client or another IA_PD.
func (s *IPv6Service) boundPrefix(client *DHCPv6DUID, iaid uint32) (netip.Prefix, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.binding.holds(client, iaid) {
		return netip.Prefix{}, false
	}
	return s.delegatedPrefix, true
}

// heldPrefix returns the prefix this session holds, offered or bound; it is
// invalid when the session holds none.
func (s *IPv6Service) heldPrefix() netip.Prefix {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.delegatedPrefix
}

// bind records the binding of the delegated prefix to the IA_PD iaid of
// client.
func (s *IPv6Service) bind(client *DHCPv6DUID, iaid uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.binding = &pdBinding{client: client, iaid: iaid}
}

// handleRelease answers a Release, IA_PD by IA_PD. The lease the client's
// binding holds leaves pppN and goes back to its pool at once when the IA_PD
// names it, while the session and this service stay up: a later Solicit
// allocates afresh. Stop then finds no prefix, so teardown does not release
// the same lease a second time. An IA_PD the client holds no binding for gets
// NoBinding.
func (s *IPv6Service) handleRelease(msg *dHCPv6Message, serverID DHCPv6DUID) ([]byte, error) {
	// RFC 9915 Section 16.9: "Servers MUST discard any received Release
	// message that meets any of the following conditions:" the message has no
	// Server Identifier option, one that does not match the server's
	// identifier, or no Client Identifier option. duidEqual refuses an absent
	// Server Identifier.
	if msg.ClientID == nil {
		return nil, nil
	}
	if !duidEqual(msg.ServerID, &serverID) {
		return nil, nil
	}
	var buf [dhcpv6ReplyOctetsMax]byte
	w := dhcpv6Reply{buf: buf[:]}
	// RFC 9915 Section 18.3.7: "After all the leases have been processed, the
	// server generates a Reply message and includes a Status Code option (see
	// Section 21.13) with the value Success, a Server Identifier option (see
	// Section 21.3) with the server's DUID, and a Client Identifier option (see
	// Section 21.2) with the client's DUID." A lease is processed before the
	// reply is returned, and a failed one returns no reply.
	w.header(DHCPv6Reply, msg.TransactionID, &serverID, msg.ClientID)
	w.statusCode(D6StatusSuccess, releasedStatusMessage)
	for pd := range msg.iaPDs() {
		bound, err := s.releaseLease(msg.ClientID, pd)
		if err != nil {
			return nil, err
		}
		if !bound {
			// RFC 9915 Section 18.3.7: "For each IA in the Release message for
			// which the server has no binding information, the server adds an
			// IA option using the IAID from the Release message and includes a
			// Status Code option with the value NoBinding in the IA option."
			w.statusIAPD(pd.IAID(), D6StatusNoBinding, "")
		}
	}
	return w.bytes()
}

// releaseLease withdraws the delegated prefix the IA_PD names and returns it
// to the pool. It reports whether the client's binding holds the IA_PD. A
// failed route withdrawal keeps the lease and the binding and returns the
// error, so the Release is not acknowledged while the route remains.
func (s *IPv6Service) releaseLease(client *DHCPv6DUID, pd dhcpv6IAPD) (bool, error) {
	s.mu.Lock()
	prefix, binding := s.delegatedPrefix, s.binding
	s.mu.Unlock()
	if !binding.holds(client, pd.IAID()) {
		return false, nil
	}
	// RFC 9915 Section 18.2.7: "The leases to be released MUST be included in
	// the IAs."
	// RFC 9915 Section 18.3.7: "The server ignores leases not assigned to the
	// IAs, although it may choose to log an error."
	if !namesPrefix(pd, prefix) {
		return true, nil
	}
	// RFC 9915 Section 18.3.7: "If the IAs in the message are in a binding for
	// the client and the leases in the IAs have been assigned by the server to
	// those IAs, the server deletes the leases from the IAs and makes the
	// leases available for assignment to other clients."
	return true, s.cleanupPrefix()
}

// linkLocalFromInterfaceID forms the PPP link-local address of one end.
// RFC 5072 Section 5: "The most significant 10 bits of the address is the
// Link-Local prefix FE80::.  54 zero bits pad out the address between the
// Link-Local prefix and the interface-identifier fields." Both ends use it.
func linkLocalFromInterfaceID(id [8]byte) netip.Addr {
	var addr [16]byte
	addr[0] = 0xfe
	addr[1] = 0x80
	copy(addr[8:], id[:])
	return netip.AddrFrom16(addr)
}

func duidEqual(a, b *DHCPv6DUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Type == b.Type &&
		a.HWType == b.HWType &&
		a.Time == b.Time &&
		a.EnterpriseNum == b.EnterpriseNum &&
		bytes.Equal(a.ID, b.ID)
}

// retryStoppedCleanup is reserved for the exact retired owner's existing
// sweep. It never repeats worker joins/final RA or native session Close. A
// confirmed physical deletion retires ONLY this service's unit-scoped receipt
// flags; the same captured prefix callback and carrier still need completion.
func (s *IPv6Service) retryStoppedCleanup(ctx context.Context, unitReleased bool) error {
	if ctx == nil {
		return errors.New("IPv6 child cleanup requires a context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.mu.TryLock() {
		return ErrCleanupInProgress
	}
	locked := true
	defer func() {
		if locked {
			s.mu.Unlock()
		}
	}()
	if !s.stopped {
		return ErrCleanupInProgress
	}
	firstCarrierErr, carrier := s.stopErr, s.carrier
	if unitReleased {
		s.routeInstalled = false
		s.linkLocalInstalled = false
		s.framedRoutes = nil
		if s.delegatedPrefix.IsValid() {
			if s.cfg.ReleasePrefix != nil {
				s.cfg.ReleasePrefix(s.delegatedPrefix)
			}
			s.delegatedPrefix = netip.Prefix{}
			s.binding = nil
		}
	}
	s.mu.Unlock()
	locked = false
	var carrierErr error
	if firstCarrierErr != nil {
		carrierErr = firstCarrierErr
		if retry, ok := carrier.(interface{ RetryIPv6CarrierCleanup(context.Context) error }); ok {
			carrierErr = retry.RetryIPv6CarrierCleanup(ctx)
		}
	}
	if unitReleased {
		return carrierErr
	}
	return errors.Join(carrierErr, s.cleanupPrefix(), s.withdrawLinkAddressing())
}
