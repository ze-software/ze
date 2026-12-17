// Design: docs/architecture/rib/unified-locrib.md -- show rib rpf and show rib nexthop read the consumer's own reader
// Related: register.go -- routeViewCommandHandler dispatches both children
// Related: cmd_show.go -- the proxies that forward both children
// Related: nhresolver.go -- the resolver whose Loc-RIB reader answers both

package sysrib

import (
	"cmp"
	"maps"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// The leaves show rib rpf declares (yang/ze-sysrib-cmd.yang), each typed
// keyword before value, in the order its proxy forwards them.
const (
	rpfLeafFamily  = "family"
	rpfLeafAddress = "address"
)

// rpfExampleLine is the whole show rib rpf line a refusal fixes a line with
// when no typed value can be kept.
const rpfExampleLine = "ze show rib rpf family ipv4/unicast address 192.0.2.1"

// routeViewReadiness is the reader of a placement whose table can be
// unavailable after it was built: the forked placement's selected projection,
// which a reset leaves incomplete until the replacement snapshot completes. The
// local Loc-RIB is always readable and does not implement it.
type routeViewReadiness interface {
	Synchronized() bool
}

// consumerResolver answers the next-hop resolver of the running consumer. Its
// reader is the consumer's own view of the daemon Loc-RIB in the placement it
// runs in: the Loc-RIB itself internal, the selected projection forked. Both
// children of show rib read it, so neither crosses into another component.
//
// A consumer that cannot answer is refused, never read as an empty table: one
// that never started or holds no reader yet, one that failed, and a forked one
// whose projection a reset left incomplete.
func consumerResolver(s *sysRIB, client *routeViewClient) (*nhResolver, error) {
	if client == nil {
		return nil, routeViewNotStarted()
	}
	if err := client.Failure(); err != nil {
		return nil, err
	}
	resolver := s.nextHopResolver()
	if resolver == nil {
		return nil, routeViewNotStarted()
	}
	view, mayLapse := resolver.rib.(routeViewReadiness)
	// refuse-by-default: guards routeViewCommandHandler -- the internal placement's Loc-RIB has no unavailable state, so its resolver answers as it is.
	if !mayLapse {
		return resolver, nil
	}
	if !view.Synchronized() {
		return nil, routeViewRefusal("The system routing view is rebuilding its selected table",
			"A reset discarded the table this command reads, and the replacement snapshot has not completed",
			"Retry the command after the system RIB completes its snapshot")
	}
	return resolver, nil
}

// rpfAnswer is show rib rpf's answer: the selected Loc-RIB path a reverse-path
// forwarding check of source would use. Every key is present; a key the lookup
// holds no value for is JSON null, so a miss writes null where a hit writes
// the matched prefix, its next hop, distance and metric, and a connected path,
// which has no gateway, writes a null next hop.
type rpfAnswer struct {
	Source        netip.Addr       `json:"source"`
	Family        string           `json:"family"`
	Found         bool             `json:"found"`
	MatchedPrefix *netip.Prefix    `json:"matched-prefix"`
	NextHop       ribrows.Address  `json:"next-hop"`
	Distance      ribrows.Distance `json:"distance"`
	Metric        *uint32          `json:"metric"`
}

// showRIBRPF answers show rib rpf from reader, the consumer's own LPM view of
// the Loc-RIB (consumerResolver): the most specific prefix with a selectable
// path covering the address, as the Loc-RIB's LPM answers it.
func showRIBRPF(reader igpcost.Reader, args []string) (*rpfAnswer, error) {
	familyName, addressText, err := rpfArgs(args)
	if err != nil {
		return nil, err
	}
	address, err := netip.ParseAddr(addressText)
	// refuse-by-default: guards showRIBRPF -- the address leaf's YANG type refuses a value that does not parse, so one here reached the plugin unjudged.
	if err != nil {
		return nil, rpfUnjudged("the address " + addressText + " does not parse")
	}
	fam, registered := family.LookupFamily(familyName)
	// refuse-by-default: guards showRIBRPF -- the family leaf is judged against the daemon's registry, which a system RIB built from the same commit holds too.
	if !registered {
		return nil, rpfUnjudged("the family " + familyName + " is not registered")
	}
	if err := rpfLooksUp(fam, address); err != nil {
		return nil, err
	}
	answer := &rpfAnswer{Source: address, Family: fam.String()}
	path, prefix, found := reader.LPM(fam, address)
	// refuse-by-default: guards routeViewCommandHandler -- a miss of a reader consumerResolver proved readable is the lookup's own answer, found false with every lookup field null.
	if !found {
		return answer, nil
	}
	metric := path.Metric
	answer.Found = true
	answer.MatchedPrefix = &prefix
	answer.NextHop = ribrows.Address(path.NextHop)
	answer.Distance = ribrows.DistanceOf(path.AdminDistance)
	answer.Metric = &metric
	return answer, nil
}

// rpfArgs reads the words the show rib rpf proxy forwards: family, then
// address, each keyword before its value (forwardShowRIBRPF).
func rpfArgs(args []string) (familyName, address string, err error) {
	// refuse-by-default: guards showRIBRPF -- the proxy forwards exactly the two keyword leaves, so any other shape reached the plugin unjudged.
	if len(args) != 4 {
		return "", "", rpfUnjudged("the words after it are not family <family> address <address>")
	}
	// refuse-by-default: guards showRIBRPF -- the proxy forwards the family keyword first.
	if args[0] != rpfLeafFamily {
		return "", "", rpfUnjudged("the words after it are not family <family> address <address>")
	}
	// refuse-by-default: guards showRIBRPF -- the proxy forwards the address keyword second.
	if args[2] != rpfLeafAddress {
		return "", "", rpfUnjudged("the words after it are not family <family> address <address>")
	}
	return args[1], args[3], nil
}

// rpfLooksUp refuses a family or an address a reverse-path lookup cannot
// answer: a family whose routes are not IP prefixes, and an address of the
// other IP version than the family's.
func rpfLooksUp(fam family.Family, address netip.Addr) error {
	fix := "ze show rib rpf family " + addressFamilyOf(address) + " address " + address.String()
	if !isCIDRFamily(fam) {
		return opererr.New("show rib rpf cannot look up family "+fam.String(),
			"A reverse-path lookup is a longest-prefix match, which only the IPv4 and IPv6 unicast and multicast families hold",
			fix)
	}
	if address.Is4() != (fam.AFI == family.AFIIPv4) {
		return opererr.New("show rib rpf cannot look up "+address.String()+" in family "+fam.String(),
			"The address and the family name different IP versions, so no prefix of the family can cover the address",
			fix)
	}
	return nil
}

// isCIDRFamily reports whether fam's routes are IP prefixes: IPv4 or IPv6,
// unicast or multicast.
func isCIDRFamily(fam family.Family) bool {
	if fam.SAFI != family.SAFIUnicast {
		if fam.SAFI != family.SAFIMulticast {
			return false
		}
	}
	if fam.AFI == family.AFIIPv4 {
		return true
	}
	return fam.AFI == family.AFIIPv6
}

// addressFamilyOf is the unicast family of address's IP version, the family a
// fix offers for the address the operator typed.
func addressFamilyOf(address netip.Addr) string {
	return familyForAddr(address).String()
}

// rpfUnjudged refuses a show rib rpf line the dispatcher should have judged
// before the plugin was asked: a guard of a defect in Ze, never an answer to
// the operator's line.
func rpfUnjudged(what string) *opererr.Error {
	return opererr.New("show rib rpf reached the system RIB unjudged: "+what,
		"The dispatcher judges the family and address leaves of show rib rpf before the system RIB reads them, so this is a defect in Ze",
		rpfExampleLine)
}

// nextHopRow is one row of show rib nexthop: a next hop the resolver tracks,
// whether it resolves, the directly connected next hop it resolves to and the
// IGP metric of the way there, and the prefixes that depend on it.
type nextHopRow struct {
	NextHop    netip.Addr     `json:"next-hop"`
	Resolved   bool           `json:"resolved"`
	DirectNH   netip.Addr     `json:"direct-nh,omitzero"`
	IGPMetric  uint32         `json:"igp-metric,omitempty"`
	Dependents []netip.Prefix `json:"dependents"`
}

// nextHopAnswer is show rib nexthop's answer: its rows under next-hops, the
// plural of the row's own next-hop field, as routes holds show rib's rows.
type nextHopAnswer struct {
	NextHops []nextHopRow `json:"next-hops"`
}

// showRIBNexthop answers show rib nexthop: every next hop the resolver tracks,
// resolved through the reader the resolver holds, in address order with each
// row's dependents in prefix order, so both placements answer alike.
func (r *nhResolver) showRIBNexthop() nextHopAnswer {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rows := make([]nextHopRow, 0, len(r.tracking))
	for nextHop, dependents := range r.tracking {
		resolved := r.Resolve(nextHop)
		rows = append(rows, nextHopRow{
			NextHop:    nextHop,
			Resolved:   resolved.Resolved,
			DirectNH:   resolved.DirectNH,
			IGPMetric:  resolved.Metric,
			Dependents: slices.SortedFunc(maps.Keys(dependents), comparePrefixes),
		})
	}
	slices.SortFunc(rows, func(a, b nextHopRow) int { return a.NextHop.Compare(b.NextHop) })
	return nextHopAnswer{NextHops: rows}
}

// comparePrefixes orders prefixes by address, then by length.
func comparePrefixes(a, b netip.Prefix) int {
	if order := a.Addr().Compare(b.Addr()); order != 0 {
		return order
	}
	return cmp.Compare(a.Bits(), b.Bits())
}
