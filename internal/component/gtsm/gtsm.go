// Design: docs/architecture/gtsm.md -- GTSM kernel state and ze_gtsm nftables rules
// Design: standards/rfc/short/rfc5082.md -- GTSM, the TTL 255 rule for related ICMP messages
// Overview: route_linux.go -- the RTAX_HOPLIMIT host route this package installs
// Related: internal/core/network/ttl_linux.go -- the socket options that carry GTSM for the main protocol packets
//
// RFC 5082 Section 3: "The TTL field in all IP packets used for transmission
// of messages associated with GTSM-enabled protocol sessions MUST be set to
// 255. This also applies to the related ICMP error handling messages."
// Section 6.1: "This specification mandates setting and verifying TTL=255 of
// those as well as the main protocol packets."
//
// The socket options ze sets on a peer connection do not reach a related ICMP
// message in either direction, so this package installs the two pieces of
// kernel state that do.
//
// Transmit, both families: a locally generated ICMP error takes its TTL from
// the route to its destination, not from the protocol socket. A host route to
// the peer carrying the RTAX_HOPLIMIT metric is what makes the error leave
// with 255 (route_linux.go).
//
// Receive, IPv4: the kernel compares IP_MINTTL against the TTL QUOTED inside
// the ICMP payload, which the sender of the error chooses, so the socket
// option cannot gate the error's own TTL. An nftables input rule does, and
// this package builds it.
//
// Receive, IPv6 related messages: nothing here. The kernel compares the
// ICMPv6 error's own hop limit against IPV6_MINHOPCOUNT, which
// network.SetIPMinTTL already installs.
//
// Receive, the main protocol packets before accept, both families: the socket
// floor sits on the accepted connection, so a SYN from a GTSM peer's address
// below the peer's floor would still cost a request socket and a SYN-ACK. A
// listener-wide floor cannot replace it, because one listener serves GTSM
// peers, multihop peers and unconfigured sources alike, and RFC 5082 Section 3
// forbids dropping the last two. So each GTSM peer, and each GTSM dynamic
// group's range, gets an input rule that names its source and its listen
// port. The rule of a range also names the local address of its group, when the
// group has one. A session source inside a wider GTSM range is claimed ahead of the
// range's rule, so the range never judges a SYN that belongs to another
// session. The per-connection floor stays as the second check.
//
// Safe for concurrent use: SetPeers serializes on a package mutex.
package gtsm

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// wellKnownPort is the well-known port of BGP, which the name of a rule leaves out.
const wellKnownPort = 179

const (
	// filterTableName carries the "ze_" ownership prefix the firewall backend
	// uses to recognize a ze-managed kernel table. RegisterTables refuses a
	// name without it.
	filterTableName = "ze_gtsm"
	// filterChainName is the base chain at the input hook, where a packet
	// addressed to this router's control plane arrives.
	filterChainName = "input"
	// preroutingChainName is the base chain at the prerouting hook, where
	// link-local peers inside a named VRF are judged on their enslaved port
	// before vrf_ip6_rcv rewrites iifname to the VRF device.
	preroutingChainName = "prerouting"
	// filterOwner is this package's identity in the firewall table registry.
	filterOwner = "gtsm"
	// defaultTableID is the Linux main routing table used by the default instance.
	defaultTableID = networkinstance.DefaultTableID
	// vrfDeviceKind is the Linux link kind carried by every VRF device.
	vrfDeviceKind = "vrf"
	// vrfAcceptTermName ends ze_gtsm's input chain for packets arriving on any
	// VRF device so default-instance rules below never judge named-instance traffic.
	vrfAcceptTermName = "vrf-accept"
)

// The ICMPv4 types that carry a quoted datagram and are related messages of
// the session the quoted datagram belongs to (RFC 792). The first four are the
// types the TCP stack acts on; a redirect is included because acting on a
// spoofed one diverts the session's packets, which is the same attack the TTL
// check exists to stop.
var relatedICMPTypes = [...]uint8{
	3,  // Destination Unreachable
	4,  // Source Quench
	5,  // Redirect
	11, // Time Exceeded
	12, // Parameter Problem
}

// The two sides of the quoted TCP header. Ze dials out with an ephemeral
// source port and the peer's port as the destination, and answers an inbound
// connection with the two reversed, so a quoted header of either session
// carries the peer's BGP port on one side or the other.
var quotedPortSides = [...]firewall.QuotedPortSide{
	firewall.QuotedPortSource,
	firewall.QuotedPortDestination,
}

// Peer is one GTSM-enabled protocol session's kernel state, as the caller's
// configuration defines it.
//
// HopLimit is the TTL the session transmits with, which RFC 5082 Section 3
// fixes at 255. Floor is the lowest TTL the session accepts on receive, which
// is 255 for a single-hop session and 255-N+1 for a session configured N hops
// away. Both are zero when the caller's configuration enables no GTSM for the
// peer, and a zero in either field means "install nothing for this half"
// rather than "install the default".
type Peer struct {
	Addr     netip.Addr
	Port     uint16
	HopLimit uint8
	Floor    uint8
}

// Range is one GTSM-enabled dynamic group's address range, as the caller's
// configuration defines it. A member of the group exists only once it has
// connected, and the SYN that creates it arrives before then, so the
// listen-port rule names the range rather than a member.
//
// Port is the listen port the group's sessions use and Floor the lowest TTL
// or hop limit they accept. A zero Port means the range carries no rule.
//
// A zero Floor names a session source that asked for no GTSM: a dynamic group
// without a `ttl` block, or a static peer's host prefix. It carries no drop.
// It is published because a wider GTSM range on the same port would otherwise
// judge its SYNs, and those SYNs belong to a session that is not GTSM-enabled
// (claimTerm).
//
// Link is the interface of a source that is on one link only: a link-local peer,
// or a group that listens on a link-local address. Empty means every interface. A
// netip.Prefix holds no zone, so it is a field.
//
// Local is the address that the sessions of a dynamic group come to, an IPv4 or an
// IPv6 address without a zone. The zero value means every local address. A static
// peer has the zero value: the listener looks for it by the neighbor's address
// alone, so no other session gets a packet from that address.
type Range struct {
	Prefix netip.Prefix
	Local  netip.Addr
	Link   string
	Port   uint16
	Floor  uint8
}

var (
	mu sync.Mutex
	// current is the peer half of the set SetPeers was last asked for, whether
	// or not the kernel took it. filterFailure, routesMissing and routesLeft
	// say what the kernel did not take.
	current []Peer
	// currentRanges is the dynamic-group half of the set current holds.
	currentRanges []Range
	// filterFailure is the error of the last filter publication, or nil when
	// the kernel took it. It makes the next publication reach the kernel
	// whatever set it carries: the kernel then holds the rules of an older set,
	// and the firewall registry can hold rules the kernel never got.
	filterFailure error
	// routesLeft names the host routes the kernel can hold and no peer asks
	// for: one an earlier process left, or one whose withdrawal failed. The
	// next publication withdraws them.
	routesLeft []Peer
	// earlierRoutesRead says the routes an earlier process left were read.
	// They are read once, at the first publication of the routes.
	earlierRoutesRead bool
	// earlierRoutesFailure is the error of that read, nil once it answered.
	earlierRoutesFailure error
	// earlierFilterGone says that no ze_gtsm table of an earlier process is
	// left: this process wrote its own, or looked and found or left none. Until
	// then each publication that owes no table looks again.
	earlierFilterGone bool
	// earlierFilterFailure is why the last look, or the removal, did not end.
	earlierFilterFailure error
	// routesMissing names the peers of current that can be without their host
	// route: SetFilter left the routes owed, or the last route step could not
	// install one, most often because the peer's interface was not up yet. The
	// next publication resolves them, even when it names the same peers, which is
	// what the daemon's warning and the doctor check promise (doctor.go).
	routesMissing []Peer
	// routeErrors is why the last route step could not install the route of a
	// peer, by the peer's address. It is nil while the routes are owed.
	routeErrors map[netip.Addr]error
	// earlierClaimQueued says the name of the earlier table was claimed while the
	// firewall queued changes (a filter restore or VPP not connected). The firewall
	// empties the table once it applies, and the next publication removes it.
	earlierClaimQueued bool
	// published says SetPeers has run in this process, so current is the
	// set this daemon asked the kernel for. It stays false in a process that
	// only reads the kernel, such as `ze doctor`, and the doctor check reads
	// it to choose which question it can answer (doctor.go).
	published bool
	// instances holds per-instance GTSM state for named network instances.
	// The default instance ("") stays in the package variables above.
	instances map[string]*instanceEntry
)

// SetPeers reconciles the kernel to the GTSM peer set and the GTSM dynamic
// group ranges it is given. The caller passes the WHOLE set on every call: a
// peer or a range absent from it has its host route and its filter terms
// withdrawn, and two empty sets withdraw everything. A range carries no host
// route, only its listen-port term.
//
// It is synchronous. The caller's config apply is what waits, and that is
// deliberate: a filter published after the session it protects is the window
// the rule exists to close.
//
// The error names each link-local peer that no rule protects, because it names no
// interface or an index that no interface has.
//
// It also names every peer whose route the kernel refused, and the filter
// is published whatever the routes answered: a peer short of its route is
// protected in one direction rather than neither. The reconcile that follows
// retries the route, even when it names the same peers, because nothing in
// the configuration changes when the peer's interface comes up. It retries a
// filter the kernel refused and a route it did not give up in the same way.
//
// A reconcile asks for the next hop of a peer that is new, changed, failed the
// last time, or whose route the kernel lost or does not send to the interface of
// the peer's subnet. The routes of the other peers stay as they are, because each
// write takes a route away for a moment.
//
// The first call also withdraws the GTSM host routes of an earlier process
// that this set does not ask for. A stop of Ze leaves its routes in place. It
// removes the ze_gtsm table of an earlier process too, when this set owes none.
func SetPeers(peers []Peer, ranges []Range) error {
	mu.Lock()
	defer mu.Unlock()

	set := nextSet(peers, ranges)
	// current is replaced after the route step reads the routes it stands for,
	// and whatever the kernel answers: a route this call writes is then known to
	// the next one. The routes go first, so the order is fixed and a failure
	// leaves a state a later reconcile can still reach.
	routeErr := reconcileRoutes(set.peers, set.changed)
	current, currentRanges = set.peers, set.ranges
	return errors.Join(routeErr, set.linkErr, reconcileFilter(set.changed))
}

// SetFilter reconciles the filter to the set, as SetPeers does, and leaves the
// host routes owed: the caller MUST call SetPeers once the routes of the start
// are in the kernel, and that call writes them even for the same set.
//
// A host route is a copy of the next hop the kernel resolves. Ze's static routes
// come after the BGP listeners open, so before them a peer resolves over a less
// specific route, such as the default route of a management network.
func SetFilter(peers []Peer, ranges []Range) error {
	mu.Lock()
	defer mu.Unlock()

	set := nextSet(peers, ranges)
	for _, p := range current {
		if p.HopLimit == 0 {
			continue // no route was installed for it
		}
		if !wantsRoute(set.peers, p.Addr) {
			routesLeft = append(routesLeft, p)
		}
	}
	routesMissing, routeErrors = set.peers, nil
	current, currentRanges = set.peers, set.ranges
	return errors.Join(set.linkErr, reconcileFilter(set.changed))
}

// publishedSet is the set of one publication, normalized. changed says that it
// is not the set last asked for. linkErr names each source that no rule covers,
// because its interface has no name to match (unnamedLinks).
type publishedSet struct {
	peers   []Peer
	ranges  []Range
	changed bool
	linkErr error
}

// nextSet normalizes the set of a publication and compares it with the one
// before. An interface given by its index gets its name, so a set that names an
// index changes, and is published, once the interface is there. The caller MUST
// hold mu.
func nextSet(peers []Peer, ranges []Range) publishedSet {
	return nextSetFor(current, currentRanges, peers, ranges)
}

// nextSetFor normalizes peers and ranges against the previous slice of one
// instance. The caller MUST hold mu.
func nextSetFor(prevPeers []Peer, prevRanges []Range, peers []Peer, ranges []Range) publishedSet {
	published = true
	// An error leaves the source as it was given, and unnamedLinks reports it when
	// the source owes a rule.
	peers, ranges = slices.Clone(peers), slices.Clone(ranges)
	for i := range peers {
		peers[i].Addr, _ = peerOnLink(peers[i].Addr)
	}
	for i := range ranges {
		if ranges[i].Link == "" {
			continue
		}
		named, _ := peerOnLink(onInterface(ranges[i].Link))
		ranges[i].Link = named.Zone()
	}
	set := publishedSet{peers: sortedPeers(peers), ranges: owedRanges(sortedRanges(ranges))}
	set.changed = !slices.Equal(set.peers, prevPeers) || !slices.Equal(set.ranges, prevRanges)
	set.linkErr = unnamedLinks(set.peers, set.ranges)
	return set
}

// routeTarget is addr as its host route tells it from another peer. A link-local
// address is another neighbor on each link, and each one has a route of its own,
// so it keeps its zone. Every other address has one route, whatever its zone.
func routeTarget(addr netip.Addr) netip.Addr {
	if addr.IsLinkLocalUnicast() {
		return addr
	}
	return addr.WithZone("")
}

// wantsRoute reports whether peers asks for the host route to addr.
func wantsRoute(peers []Peer, addr netip.Addr) bool {
	return slices.ContainsFunc(peers, func(w Peer) bool {
		return w.HopLimit != 0 && routeTarget(w.Addr) == routeTarget(addr)
	})
}

// previousRoutes answers the peers whose host route the kernel can hold. A peer
// that is still wanted and is in routesMissing is left out, so the route step
// resolves it and does not take it for one that has its route. A route of
// routesLeft whose address is wanted again is left out for the same reason: it
// was kept because its delete failed, and its next hop can be an old one. The
// step replaces it, as it does any GTSM route to a peer it resolves. The caller
// MUST hold mu.
func previousRoutes(wanted []Peer) []Peer {
	previous := make([]Peer, 0, len(current)+len(routesLeft))
	for _, p := range current {
		if slices.Contains(routesMissing, p) && wantsRoute(wanted, p.Addr) {
			continue
		}
		previous = append(previous, p)
	}
	for _, p := range routesLeft {
		if wantsRoute(wanted, p.Addr) {
			continue
		}
		previous = append(previous, p)
	}
	return previous
}

// reconcileRoutes installs the host route of each peer in wanted that changed
// or has none, and withdraws every other one this package can have in the
// kernel: those of current, and those of routesLeft. The caller MUST hold mu,
// and MUST NOT have replaced current yet.
func reconcileRoutes(wanted []Peer, changed bool) error {
	if !earlierRoutesRead {
		held, err := listRoutes()
		earlierRoutesFailure = err
		if err == nil {
			earlierRoutesRead = true
			routesLeft = append(routesLeft, held...)
		}
	}
	var routeErr error
	if changed || len(routesMissing) != 0 || len(routesLeft) != 0 {
		routeErr = applyRoutes(wanted, previousRoutes(wanted))
		routesLeft, routesMissing, routeErrors = nil, nil, nil
		left, kept := errors.AsType[*routesLeftError](routeErr)
		if kept {
			routesLeft = left.peers
		}
		missing, named := errors.AsType[*routesMissingError](routeErr)
		switch {
		case named:
			routesMissing, routeErrors = missing.peers, missing.byAddr
		case routeErr != nil && !kept:
			// The error names no peer, so each one can be without its route.
			routesMissing = wanted
		}
	}
	return errors.Join(earlierRoutesFailure, routeErr)
}

// reconcileFilter publishes the filter of the current set when the kernel can
// hold another one. The caller MUST hold mu.
func reconcileFilter(changed bool) error {
	tables := FilterTablesForInstances(currentSlicesLocked())
	if changed || filterFailure != nil {
		filterFailure = publishFilter(tables)
		if filterFailure != nil {
			return fmt.Errorf("gtsm filter: %w", filterFailure)
		}
	}
	if tables != nil {
		// The kernel took a table of this name, so the earlier one is gone.
		earlierFilterGone = true
		earlierFilterFailure = nil
	}
	if !earlierFilterGone {
		unseen := errors.Is(earlierFilterFailure, errFilterUnseen)
		earlierFilterFailure = clearEarlierFilter()
		earlierFilterGone = earlierFilterFailure == nil
		// A process without the right to look never gets it. One report is
		// enough, where each publication would repeat it.
		if unseen && errors.Is(earlierFilterFailure, errFilterUnseen) {
			return nil
		}
	}
	return earlierFilterFailure
}

// unsettledState answers what the last publication could not do: the host
// routes that no peer asks for and the kernel still holds, and the error of
// the filter, nil when the kernel took it. The slice is a copy, so a caller
// reads it outside the lock.
//
// A filter that the firewall queued (during a filter restore or while VPP is
// not connected) is settled once the firewall applied it, which no publication
// reports.
func unsettledState() ([]Peer, error) {
	mu.Lock()
	defer mu.Unlock()
	if errors.Is(filterFailure, errFilterQueued) && filterInForce() {
		filterFailure = nil
	}
	return slices.Clone(routesLeft), filterFailure
}

// earlierRunFailures answers why the host routes and the table of an earlier
// process could not be read or removed, each nil when nothing of it is left.
//
// A removal that the firewall queued is settled once the firewall applied it,
// as unsettledState does for the filter. A claim leaves an empty table then,
// which drops nothing, and the next publication removes it.
//
// A table that the backend does not remove is settled once the operator removed
// it by hand, which no publication sees, so the kernel is asked again.
func earlierRunFailures() (routes, filter error) {
	mu.Lock()
	defer mu.Unlock()
	if errors.Is(earlierFilterFailure, errFilterQueued) && earlierRulesGone() {
		earlierFilterFailure = nil
	}
	if _, stays := errors.AsType[*filterStaysError](earlierFilterFailure); stays {
		if held, err := filterHeld(); err == nil && !held {
			earlierFilterGone, earlierFilterFailure = true, nil
		}
	}
	return earlierRoutesFailure, earlierFilterFailure
}

// routeInstallError answers why the last route step could not install the host
// route of the peer at addr, or nil when it named no such failure.
func routeInstallError(addr netip.Addr) error {
	mu.Lock()
	defer mu.Unlock()
	return routeErrors[addr]
}

// publishedPeers answers the peers and ranges this process last asked the
// kernel for, and whether it ever asked. The slices are copies, so a caller
// reads them outside the lock.
func publishedPeers() ([]Peer, []Range, bool) {
	mu.Lock()
	defer mu.Unlock()
	return slices.Clone(current), slices.Clone(currentRanges), published
}

// sortedRanges copies the caller's ranges, drops an invalid prefix, masks each
// prefix to its network, and sorts them, for the reason sortedPeers gives.
//
// It keeps the first range of each source, which is a prefix, an interface, a local
// address and a port. The caller lists the groups in the order the listener tries them,
// so the first one has every connection of that source. The caller can write one
// interface by its name and by its index, and only nextSet finds that the two are one:
// the floor of the second range would then judge the connections of the first.
func sortedRanges(ranges []Range) []Range {
	wanted := make([]Range, 0, len(ranges))
	for _, r := range ranges {
		if !r.Prefix.IsValid() {
			continue
		}
		r.Prefix = r.Prefix.Masked()
		sameSource := func(earlier Range) bool {
			earlier.Floor = r.Floor
			return earlier == r
		}
		if slices.ContainsFunc(wanted, sameSource) {
			continue
		}
		wanted = append(wanted, r)
	}
	slices.SortFunc(wanted, func(a, b Range) int {
		if c := a.Prefix.Addr().WithZone(a.Link).Compare(b.Prefix.Addr().WithZone(b.Link)); c != 0 {
			return c
		}
		if c := a.Local.Compare(b.Local); c != 0 {
			return c
		}
		if c := a.Prefix.Bits() - b.Prefix.Bits(); c != 0 {
			return c
		}
		return cmp.Compare(a.Port, b.Port)
	})
	return wanted
}

// sortedPeers copies the caller's slice and sorts it, so the kernel rule order is stable
// across config applies and two equal sets compare equal. Two peers can share an address
// and a listen port, when `create bgp peer` adds the second with another remote port, so
// the order also reads their TTL values.
func sortedPeers(peers []Peer) []Peer {
	wanted := make([]Peer, 0, len(peers))
	for _, p := range peers {
		if !p.Addr.IsValid() {
			continue
		}
		wanted = append(wanted, p)
	}
	slices.SortFunc(wanted, func(a, b Peer) int {
		return cmp.Or(a.Addr.Compare(b.Addr), cmp.Compare(a.Port, b.Port),
			cmp.Compare(a.Floor, b.Floor), cmp.Compare(a.HopLimit, b.HopLimit))
	})
	return slices.Compact(wanted)
}

// routesLeftError is the error applyRoutes answers when the kernel kept a host
// route that no peer asks for. peers names each one, so the next publication
// withdraws it again. cause holds every failure of the run, the routes that
// could not be installed included.
type routesLeftError struct {
	peers []Peer
	cause error
}

func (e *routesLeftError) Error() string { return e.cause.Error() }

func (e *routesLeftError) Unwrap() error { return e.cause }

// routesMissingError is the error applyRoutes answers when a peer that asks for
// a host route did not get one. peers names each one, so the next publication
// resolves those and leaves the routes of the others alone. byAddr is the error of
// each one, by the peer's address, for the doctor check.
type routesMissingError struct {
	peers  []Peer
	byAddr map[netip.Addr]error
	cause  error
}

func (e *routesMissingError) Error() string { return e.cause.Error() }

func (e *routesMissingError) Unwrap() error { return e.cause }

// unresolvedRouteError says that the kernel gave no path to a peer. It is apart
// from a refused write because the kernel can have the path by the time an
// operator looks, and Ze then installs the route at its next try.
type unresolvedRouteError struct {
	addr  netip.Addr
	cause error
}

func (e *unresolvedRouteError) Error() string {
	var tb textbuf.Buffer
	tb.Str("resolve route to ").Addr(e.addr).Str(": ").Err(e.cause)
	return tb.String()
}

func (e *unresolvedRouteError) Unwrap() error { return e.cause }

// applyRoutes and publishFilter are the two kernel writers this package has,
// listRoutes reads the host routes an earlier process left, and filterHeld
// looks for the table it left.
//
// They are vars so a test can read what this package asks the kernel for
// without a kernel to ask, which is the seam vrrp's accept filter already uses.
// The tagged Linux proofs drive the real ones.
var (
	applyRoutes        = applyHopLimitRoutes
	listRoutes         = listHopLimitRoutes
	applyRoutesInTable = applyHopLimitRoutesInTable
	listRoutesInTable  = listHopLimitRoutesInTable
	filterHeld         = kernelFilterHeld
)

// filterQueuedNotConnectedError is errFilterQueued when the rules wait because
// VPP is not connected.
type filterQueuedNotConnectedError struct{}

func (filterQueuedNotConnectedError) Error() string {
	return "VPP is not connected, so the rules take effect when VPP connects"
}

func (filterQueuedNotConnectedError) Unwrap() error { return errFilterQueued }

var (
	// errFilterQueued says the firewall has the rules and the dataplane does not yet,
	// because a filter restore is in progress. The firewall applies them when it ends
	// (filterInForce).
	errFilterQueued = errors.New("a filter restore is in progress, so the rules take effect when it ends")
	// errFilterQueuedNotConnected wraps errFilterQueued when VPP is not connected.
	errFilterQueuedNotConnected error = filterQueuedNotConnectedError{}
	// errFilterUnseen says this process has no right to look for the table.
	errFilterUnseen = errors.New("cannot tell whether an earlier ze left the nftables table " + filterTableName +
		", because reading nftables needs CAP_NET_ADMIN; look with: nft list table inet " + filterTableName)
)

// queuedFilterError answers the queued error matching the reason the firewall
// registry gave for ReconcileQueued.
func queuedFilterError(reason firewall.QueuedReason) error {
	switch reason {
	case firewall.QueuedNotConnected:
		return errFilterQueuedNotConnected
	case firewall.QueuedRestore, firewall.QueuedNone:
		return errFilterQueued
	}
	return errFilterQueued
}

// publishFilter hands the desired tables to the firewall component, which owns
// the kernel. Nil says that the kernel holds them. Tables that the firewall refuses
// are not kept, so they do not block the other owners.
var publishFilter = func(tables []firewall.Table) error {
	result, err := firewall.ApplyTables(filterOwner, tables)
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		return errors.Join(err, firewall.ApplyAll())
	}
	if err != nil {
		return err
	}
	if result == firewall.ReconcileQueued {
		return queuedFilterError(firewall.LastQueuedReason())
	}
	return nil
}

// filterInForce reports whether the last ruleset the firewall applied has the
// GTSM rules of the set last asked for, and no others. The caller MUST hold mu.
func filterInForce() bool {
	var applied []firewall.Table
	for _, table := range firewall.LastApplied() {
		if table.Name == filterTableName {
			applied = append(applied, table)
		}
	}
	return reflect.DeepEqual(applied, FilterTablesForInstances(currentSlicesLocked()))
}

// clearEarlierFilter removes the ze_gtsm table an earlier process left, for a
// set that owes no table. Its rules would keep dropping the packets of a
// neighbor that has no GTSM now.
//
// RFC 5082 Section 3: "MUST NOT drop (as part of GTSM processing) packets
// classified as Trusted or Unknown."
//
// It looks first, so a router with no GTSM session and no such table loads no
// firewall backend. A backend deletes only a table it knows, so the name is
// claimed with an empty table and then withdrawn, as ddos-local does for its
// own (clearStaleDropRule, internal/plugins/ddos/local/register.go).
func clearEarlierFilter() error {
	held, err := filterHeld()
	if err != nil {
		return err
	}
	if !held {
		return nil
	}
	earlierClaimQueued = false
	claim := firewall.Table{Name: filterTableName, Family: firewall.FamilyInet}
	if err := publishFilter([]firewall.Table{claim}); err != nil {
		if errors.Is(err, errFilterQueued) {
			// The claim stays, so the end of the restore empties the table.
			earlierClaimQueued = true
		} else {
			// Leave no claim behind, or the next apply of another owner installs
			// an empty table. A withdrawal registers no name, so it cannot be
			// refused.
			_ = firewall.RegisterTables(filterOwner, nil)
		}
		return fmt.Errorf("remove the %s table an earlier ze left: %w", filterTableName, err)
	}
	if err := publishFilter(nil); err != nil {
		return fmt.Errorf("remove the empty %s table: %w", filterTableName, err)
	}
	// The firewall answers for its own backend. VPP takes the claim and the
	// withdrawal and touches no nftables table, so only the kernel can say that
	// the rules are gone.
	held, err = filterHeld()
	if err != nil {
		return err
	}
	if held {
		return &filterStaysError{backend: firewall.ActiveBackendName()}
	}
	return nil
}

// filterStaysError says that the firewall backend took the removal of the
// ze_gtsm table and the kernel still holds it. The backend answers the same at
// every try, after a restart included, so only the operator can remove the table.
type filterStaysError struct{ backend string }

func (e *filterStaysError) Error() string {
	var tb textbuf.Buffer
	tb.Str(`the firewall backend "`).Str(e.backend).Str(`" did not remove the nftables table `).Str(filterTableName).
		Str(" an earlier ze left; remove it with: ").Str(removeFilterCommand)
	return tb.String()
}

// removeFilterCommand removes the table by hand.
const removeFilterCommand = "nft delete table inet " + filterTableName

// earlierRulesGone reports whether the firewall has applied what it queued for
// the table of an earlier process. A queued claim, or the rules that replaced
// it, show as a table of this name: this process applied none before. A queued
// withdrawal shows as no table. The caller MUST hold mu.
func earlierRulesGone() bool {
	applied := slices.ContainsFunc(firewall.LastApplied(), func(table firewall.Table) bool {
		return table.Name == filterTableName
	})
	return applied == earlierClaimQueued
}

// FilterTables builds the nftables table that drops a Dangerous packet of a
// GTSM-enabled session, which RFC 5082 Section 3 permits: "MAY drop packets
// classified as Dangerous." Two kinds of packet are named: a related ICMP
// message (peerTerms), and a TCP segment to the session's listen port that
// arrives below the floor before any accepted socket carries one
// (listenPortTerm), for each peer and for each dynamic group range. A session
// source inside a wider GTSM range on the same port gets a claim ahead of that
// range's drop (claimTerm), because its SYNs belong to its own session.
//
// It returns no table when no peer and no range owes terms, so the last one to
// lose its GTSM configuration withdraws the kernel table rather than leaving
// an empty one behind. A deployment with no GTSM session never loads the
// firewall backend.
//
// It is exported so a publisher of the set (the BGP reactor) can prove,
// without a kernel, which tables the set it publishes yields; SetPeers is the
// only caller that installs them.
func FilterTables(peers []Peer, ranges []Range) []firewall.Table {
	terms := defaultInputTerms(peers, ranges)
	if len(terms) == 0 {
		return nil
	}

	return []firewall.Table{{
		Name:   filterTableName,
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{{
			Name:   filterChainName,
			IsBase: true,
			Type:   firewall.ChainFilter,
			Hook:   firewall.HookInput,
			// Ordinary filter priority. A base chain that accepts a packet
			// does not stop another base chain at the same hook from running,
			// so this chain's drop stands wherever it sits relative to the
			// operator's own rules.
			Priority: 0,
			// Accept, so this table decides only what it names. A drop policy
			// would refuse every packet these terms do not mention.
			Policy: firewall.PolicyAccept,
			Terms:  terms,
		}},
	}}
}

// defaultInputTerms builds the input-chain terms for the default instance.
func defaultInputTerms(peers []Peer, ranges []Range) []firewall.Term {
	terms := make([]firewall.Term, 0, len(peers)*(len(relatedICMPTypes)*len(quotedPortSides)+1)+len(ranges))
	for _, p := range peers {
		if withoutLink(p.Addr) {
			continue // it owns no packet, so it has nothing to claim either
		}
		terms = append(terms, peerTerms(p)...)
		source := Range{Prefix: netip.PrefixFrom(p.Addr, p.Addr.BitLen()), Link: linkOf(p.Addr), Port: p.Port}
		if claim, ok := claimTerm(source, ranges); ok {
			terms = append(terms, claim)
		}
	}
	// The narrowest source first: a range inside a wider one owns its
	// addresses, so its drop and its claim go before the wider range's drop.
	for _, r := range narrowestFirst(ranges) {
		if term, ok := rangeTerm(r); ok {
			terms = append(terms, term)
		}
		if claim, ok := claimTerm(r, ranges); ok {
			terms = append(terms, claim)
		}
	}
	return terms
}

// peerTerms builds one peer's drop terms: its listen-port term, then, for an
// IPv4 peer, one related-ICMP term for each related ICMP type, for each side
// of the quoted TCP header.
//
// Every ICMP term requires the error to QUOTE an IPv4 header whose destination is
// this peer and a TCP header carrying this peer's BGP port. The quoted header
// is what associates the message with the GTSM-enabled session. An ICMP error
// is generated by whichever router met the problem, and the kernel delivers
// it by the header it quotes (tcp_v4_err), so no term reads the outer source.
// RFC 5082 Section 3 requires the association. An error about any other
// destination or any other flow belongs to no GTSM session, so it is Unknown,
// and implementations "MUST NOT drop (as part of GTSM processing) packets
// classified as Trusted or Unknown".
//
// The term count is 11 for each IPv4 peer that enables GTSM and 1 for each
// IPv6 one, bounded by the peer count the operator configured and never by
// anything a peer sends.
//
// The ICMP terms are IPv4 only. The IPv6 half of the related-message rule is
// performed by the kernel against the IPV6_MINHOPCOUNT that
// network.SetIPMinTTL installs, so a rule here would be a second answer to a
// question already answered.
//
// A link-local peer has its terms on its own interface (fromLink), and none while
// it names no interface: SetPeers reports it.
func peerTerms(p Peer) []firewall.Term {
	// refuse-by-default: guards FilterTables -- a link-local peer with no interface has no session, and a rule for it would judge the packets of a peer on any link
	if withoutLink(p.Addr) {
		return nil
	}
	listen, ok := listenPortTerm(netip.PrefixFrom(p.Addr, p.Addr.BitLen()), p.Port, p.Floor)
	// refuse-by-default: guards FilterTables -- a peer with no floor or port asked for no GTSM (A-5), so it owes no term, and a set of such peers withdraws ze_gtsm
	if !ok {
		return nil
	}
	// RFC 5082 Section 3
	listen = fromLink(listen, linkOf(p.Addr))
	if !p.Addr.Is4() {
		return []firewall.Term{listen}
	}

	terms := make([]firewall.Term, 0, 1+len(relatedICMPTypes)*len(quotedPortSides))
	terms = append(terms, listen)
	for _, icmpType := range relatedICMPTypes {
		for _, side := range quotedPortSides {
			terms = append(terms, firewall.Term{
				Name: nameOnPort(termName(p.Addr, icmpType, side), p.Port),
				Matches: []firewall.Match{
					firewall.MatchICMPType{Type: icmpType},
					firewall.MatchICMPErrorQuotedDestination{Addr: p.Addr},
					firewall.MatchICMPErrorQuotedTCPPort{Port: p.Port, Side: side},
					firewall.MatchIPv4TTLBelow{Floor: p.Floor},
				},
				Actions: []firewall.Action{firewall.Drop{}},
			})
		}
	}
	return terms
}

// listenPortTerm builds the term that drops a TCP segment from source to the
// session's Ze listen port whose TTL (IPv4) or hop limit (IPv6) is below
// floor. It answers false for a zero port or floor, which is a session that
// asked for no GTSM (A-5): a term built from either would match nothing.
//
// RFC 5082 Section 3: "MAY drop packets classified as Dangerous."
//
// The source, the protocol and the destination port are what classify the
// segment. RFC 5082 Section 3 calls Dangerous "packets that have been
// identified as belonging to one of the GTSM-enabled sessions, but their TTL
// values are NOT within the expected range, and hence GTSM believes there is
// a risk that these packets have been spoofed." A segment from any other
// source, or to any other port, belongs to no GTSM-enabled session, and
// implementations "MUST NOT drop (as part of GTSM processing) packets
// classified as Trusted or Unknown." So the term never matches on the TTL
// alone, and a below-floor segment from a non-GTSM peer or an unconfigured
// source still reaches the TCP stack.
//
// The rule sits at the input hook because RFC 5082 Section 2.2 says: "For
// maximal protection, ingress filtering should be applied before the packet
// goes through the scarce resource." The accepted socket's own floor
// (network.SetIPMinTTL) comes after the handshake has already cost a request
// socket and a SYN-ACK.
//
// The protocol is the first match, ahead of the source, though the order
// changes no packet the term selects. The IKE engine's ESP form fast path
// rewrites bare ESP before netfilter runs, so it stays on only while no
// input-path rule can drop ESP, and its analyzer reads a rule as unable to
// match ESP only from the rule's own first two expressions, a protocol load
// and its compare against a protocol other than ESP (espFormExcludesESP,
// internal/component/ike/dataplane/espform_firewall_linux.go). In this inet
// table a source address first lowers to `meta nfproto ipv4`, which every
// IPv4 ESP packet matches, so an IPv4 peer's drop would keep that fast path
// shut. Opening with `meta l4proto tcp` excludes the rule, and the source
// match still carries its own nfproto guard directly ahead of its address
// load (lowerAddrMatch, internal/plugins/firewall/nft/lower_linux.go).
func listenPortTerm(source netip.Prefix, port uint16, floor uint8) (firewall.Term, bool) {
	if !source.IsValid() {
		return firewall.Term{}, false
	}
	if port == 0 {
		return firewall.Term{}, false
	}
	if floor == 0 {
		return firewall.Term{}, false
	}

	var belowFloor firewall.Match = firewall.MatchIPv4TTLBelow{Floor: floor}
	if source.Addr().Is6() {
		belowFloor = firewall.MatchIPv6HopLimitBelow{Floor: floor}
	}
	return firewall.Term{
		Name: nameOnPort(listenTermName(source), port),
		Matches: []firewall.Match{
			firewall.MatchProtocol{Protocol: "tcp"},
			firewall.MatchSourceAddress{Prefixes: []netip.Prefix{source}},
			firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: port, Hi: port}}},
			belowFloor,
		},
		Actions: []firewall.Action{firewall.Drop{}},
	}, true
}

// claimTerm builds the term that accepts, within this chain, a TCP segment
// from source to port, so that a wider GTSM range on the same port never
// judges it. It answers false when no GTSM range strictly wider than source
// covers it on that port, which is the common case and owes no term.
//
// The BGP listener gives a connection to the static peer at its address, or
// else to the dynamic group whose range matches it longest among those that listen
// on its destination address (Reactor.tryCreateDynamicPeerAt), so the segment
// belongs to that session and its floor, never to the wider range's. A session without GTSM is Unknown to
// GTSM, and one with a lower floor is Trusted at that floor.
//
// RFC 5082 Section 3: "MUST NOT drop (as part of GTSM processing) packets
// classified as Trusted or Unknown."
//
// An accept here ends only this chain. A base chain that accepts does not
// stop another table's base chain at the same hook, so the claim exempts the
// segment from GTSM and from nothing else.
func claimTerm(source Range, ranges []Range) (firewall.Term, bool) {
	port := source.Port
	if port == 0 {
		return firewall.Term{}, false
	}
	if !coveredByWiderGTSMRange(source, ranges) {
		return firewall.Term{}, false
	}
	claim := firewall.Term{
		Name: nameOnPort(claimTermName(source.Prefix), port),
		Matches: []firewall.Match{
			firewall.MatchSourceAddress{Prefixes: []netip.Prefix{source.Prefix}},
			firewall.MatchProtocol{Protocol: "tcp"},
			firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: port, Hi: port}}},
		},
		Actions: []firewall.Action{firewall.Accept{}},
	}
	return fromLink(toLocal(claim, source.Local), source.Link), true
}

// owedRanges keeps the ranges that yield a term: each GTSM range, and each
// source with no GTSM that a wider GTSM range covers. The caller publishes
// every session source with no GTSM, so without this a deployment with no GTSM
// session would see its set change, publish an empty table and load the
// firewall backend; FilterTables answers the same tables either way.
func owedRanges(ranges []Range) []Range {
	owed := make([]Range, 0, len(ranges))
	for _, r := range ranges {
		if r.Floor > 0 {
			owed = append(owed, r)
			continue
		}
		if coveredByWiderGTSMRange(r, ranges) {
			owed = append(owed, r)
		}
	}
	return owed
}

// coveredByWiderGTSMRange reports whether a GTSM range on the port of source, wider
// than source (byNarrowness), contains it. Ranges on two links, or to two local
// addresses, have no packet in common.
func coveredByWiderGTSMRange(source Range, ranges []Range) bool {
	for _, r := range ranges {
		if r.Floor == 0 {
			continue
		}
		if r.Port != source.Port {
			continue
		}
		if r.Link != "" && source.Link != "" && r.Link != source.Link {
			continue
		}
		if r.Local.IsValid() && source.Local.IsValid() && r.Local != source.Local {
			continue
		}
		if byNarrowness(source, r) < 0 && r.Prefix.Contains(source.Prefix.Addr()) {
			return true
		}
	}
	return false
}

// byNarrowness orders the ranges that can hold one packet as the listener chooses
// between them. It is negative when a goes first: the longer prefix, then a range
// on one link before one on every link, then a range to one local address before one
// to every local address. The link comes first because a static peer has a link and
// no local address, and the listener gives it a packet before any group.
func byNarrowness(a, b Range) int {
	if a.Prefix.Bits() != b.Prefix.Bits() {
		return b.Prefix.Bits() - a.Prefix.Bits()
	}
	if (a.Link == "") != (b.Link == "") {
		if a.Link != "" {
			return -1
		}
		return 1
	}
	if a.Local.IsValid() == b.Local.IsValid() {
		return 0
	}
	if a.Local.IsValid() {
		return -1
	}
	return 1
}

// narrowestFirst copies ranges sorted IPv4 before IPv6, then by byNarrowness, then
// in the order sortedRanges gives, so the rule order is stable. Only a prefix of
// the same family can contain another.
func narrowestFirst(ranges []Range) []Range {
	ordered := slices.Clone(ranges)
	slices.SortStableFunc(ordered, func(a, b Range) int {
		if a.Prefix.Addr().Is4() != b.Prefix.Addr().Is4() {
			if a.Prefix.Addr().Is4() {
				return -1
			}
			return 1
		}
		return byNarrowness(a, b)
	})
	return ordered
}

// fromLink narrows a term to the packets that arrive on link. An empty link
// leaves the term as it is, for a source that every interface can carry.
//
// RFC 5082 Section 3: "MUST NOT drop (as part of GTSM processing) packets
// classified as Trusted or Unknown." A link-local address is another neighbor on
// each link, so without the interface the term judges the packets of them all.
//
// The match compares the name of the interface at each packet. A rule that names
// an interface that does not exist therefore loads, matches nothing, and applies
// as soon as an interface of that name is there, also when one comes back. The
// protocol stays the first match (listenPortTerm).
//
// The link ends the name of the term after an underscore, which no address holds,
// so the names of two links differ from each other and from any other name. It comes
// after the local address, when the term has one (toLocal). A byte that a name
// refuses, and an underscore, become an underscore and two hexadecimal digits, so two
// links never share a name.
func fromLink(term firewall.Term, link string) firewall.Term {
	if link == "" {
		return term
	}
	const hexDigits = "0123456789abcdef"
	var tb textbuf.Buffer
	tb.Str(term.Name).Byte('_')
	for i := range len(link) {
		c := link[i]
		plain := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.'
		if plain {
			tb.Byte(c)
			continue
		}
		tb.Byte('_').Byte(hexDigits[c>>4]).Byte(hexDigits[c&0x0f])
	}
	term.Name = tb.String()
	term.Matches = slices.Insert(term.Matches, 1, firewall.Match(firewall.MatchInputInterface{Name: link}))
	return term
}

// toLocal narrows a term to the packets for one local address. The zero address
// leaves the term as it is, for a source whose sessions come to every one.
//
// RFC 5082 Section 3: "MUST NOT drop (as part of GTSM processing) packets
// classified as Trusted or Unknown." Two groups can have one range and one port on
// two local addresses, so without the destination the term judges the packets of
// both.
//
// The match goes behind the first one, so the protocol stays first (listenPortTerm).
//
// The address ends the name of the term after "__to-". The suffix of fromLink has
// two underscores in a row only ahead of two hexadecimal digits, and "to" is not
// that, so no link gives the same name.
func toLocal(term firewall.Term, local netip.Addr) firewall.Term {
	if !local.IsValid() {
		return term
	}
	var tb textbuf.Buffer
	tb.Str(term.Name).Str("__to-")
	writeNameSafe(&tb, textbuf.StringAddr(local))
	term.Name = tb.String()
	host := []netip.Prefix{netip.PrefixFrom(local, local.BitLen())}
	term.Matches = slices.Insert(term.Matches, 1, firewall.Match(firewall.MatchDestinationAddress{Prefixes: host}))
	return term
}

// rangeTerm builds the listen-port term of a range to its local address and on its
// link, or false when the range asks for no GTSM.
func rangeTerm(r Range) (firewall.Term, bool) {
	term, ok := listenPortTerm(r.Prefix, r.Port, r.Floor)
	if !ok {
		return firewall.Term{}, false
	}
	return fromLink(toLocal(term, r.Local), r.Link), true
}

// rangeText names a range for an operator, with the local address, the port and the
// interface that tell it from another range of the same prefix.
func rangeText(r Range) string {
	var tb textbuf.Buffer
	tb.Str(r.Prefix.String())
	if r.Local.IsValid() {
		tb.Str(" to ").Addr(r.Local)
	}
	if r.Port != wellKnownPort {
		tb.Str(" on port ").Uint(uint64(r.Port))
	}
	if r.Link != "" {
		tb.Str(" on interface ").Str(r.Link)
	}
	return tb.String()
}

// onInterface answers a link-local address on link, to ask peerOnLink or unnamedLink
// about the interface of a range. The prefix of the range cannot ask: a group that
// listens on a link-local address can have any IPv6 range.
func onInterface(link string) netip.Addr {
	return netip.AddrFrom16([16]byte{0: 0xfe, 1: 0x80}).WithZone(link)
}

// linkOf answers the zone of a link-local address, which is the interface the
// address is on, or "" for any other address: it has the same rules on each link.
func linkOf(addr netip.Addr) string { return routeTarget(addr).Zone() }

// withoutLink reports whether addr is an IPv6 link-local address that names no
// interface. No session runs with such a peer, because the kernel opens none
// without the interface, so a packet from that address belongs to another session
// or to none.
func withoutLink(addr netip.Addr) bool {
	if !addr.Is6() {
		return false
	}
	if addr.Is4In6() {
		return false
	}
	return addr.IsLinkLocalUnicast() && addr.Zone() == ""
}

// unnamedLink answers why no rule protects the link-local peer at addr, or nil
// when a rule can. It asks about the address as Ze published it: an index that
// named no interface then is still an index in it. No other address has an error.
func unnamedLink(addr netip.Addr) error {
	named, err := peerOnLink(addr)
	if err != nil {
		return err
	}
	if named != addr {
		var tb textbuf.Buffer
		tb.Str("interface ").Str(named.Zone()).Str(", which has the index ").Str(addr.Zone()).
			Str(", was not there when Ze last published the rules")
		return errors.New(tb.String())
	}
	return nil
}

// unnamedLinks answers one error for each peer and range that owes a rule and has
// no interface to put in it (unnamedLink), or nil.
func unnamedLinks(peers []Peer, ranges []Range) error {
	var failures []error
	for _, p := range peers {
		if p.Floor == 0 {
			continue
		}
		if err := unnamedLink(p.Addr); err != nil {
			failures = append(failures, fmt.Errorf("gtsm filter: no rule protects %s: %w", p.Addr, err))
		}
	}
	for _, r := range ranges {
		if r.Link == "" {
			continue
		}
		if err := unnamedLink(onInterface(r.Link)); err != nil {
			failures = append(failures, fmt.Errorf("gtsm filter: no rule applies to %s: %w", rangeText(r), err))
		}
	}
	return errors.Join(failures...)
}

// nameOnPort ends the name of a rule with its port after a hyphen, so two sessions
// with one source on two ports have two names. The well-known port adds nothing. No
// two rules share a name: what comes before is one of the fixed endings of
// listenTermName, claimTermName and termName, and toLocal and fromLink continue
// with an underscore.
func nameOnPort(name string, port uint16) string {
	if port == wellKnownPort {
		return name
	}
	var tb textbuf.Buffer
	tb.Str(name).Byte('-').Uint(uint64(port))
	return tb.String()
}

// claimTermName names a claim rule after its source, as listenTermName does.
func claimTermName(source netip.Prefix) string {
	var tb textbuf.Buffer
	tb.Str("claimed-")
	writeNameSafe(&tb, textbuf.StringAddr(source.Addr()))
	if !source.IsSingleIP() {
		tb.Byte('-').Uint(uint64(source.Bits()))
	}
	tb.Str("-listen")
	return tb.String()
}

// listenTermName names a listen-port drop rule after its source: a host
// prefix by its address, a range by its address and its length. The name is
// stable across reloads, so the doctor check can name the rule it misses.
func listenTermName(source netip.Prefix) string {
	var tb textbuf.Buffer
	tb.Str("dangerous-")
	writeNameSafe(&tb, textbuf.StringAddr(source.Addr()))
	if !source.IsSingleIP() {
		tb.Byte('-').Uint(uint64(source.Bits()))
	}
	tb.Str("-listen")
	return tb.String()
}

// writeNameSafe writes an address's text with its dots and colons turned into
// hyphens, the characters a firewall name refuses (firewall.ValidateName).
func writeNameSafe(tb *textbuf.Buffer, text string) {
	for i := range len(text) {
		c := text[i]
		if c == '.' || c == ':' {
			c = '-'
		}
		tb.Byte(c)
	}
}

// termName names one drop rule. A firewall name accepts letters, digits, '-',
// '_' and '.', and refuses a leading '-' or '.' (firewall.ValidateName), so
// the dots of an address become hyphens and the name opens with a letter.
func termName(addr netip.Addr, icmpType uint8, side firewall.QuotedPortSide) string {
	text := textbuf.StringAddr(addr)

	var tb textbuf.Buffer
	tb.Str("dangerous-")
	writeNameSafe(&tb, text)
	tb.Str("-type").Uint(uint64(icmpType))
	if side == firewall.QuotedPortSource {
		tb.Str("-quoted-source")
		return tb.String()
	}
	tb.Str("-quoted-destination")
	return tb.String()
}
