// Design: docs/architecture/plugin/rib-storage-design.md — covering, longest-match and exact reads for `show rib bgp | limit covering <address>`, `| limit longest-match <address>` and `| limit exact <prefix>`
// Overview: rib_pipeline.go — iterator pipeline for RIB show commands
// Related: storage/peerrib.go — PeerRIB.IterateCovering and PeerRIB.IterateExact, the trie reads this file selects
package rib

import (
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// receivedWalk names which of a peer's received routes a source reads. It is
// one of four variants, each holding only its own payload: wholeTableRead
// (every route), coveringRead (the routes whose prefix contains one address),
// longestMatchRead (the routes of the most specific prefix containing one
// address) and exactRead (the routes of one prefix). The unexported method
// seals it, so no type outside these four is one, and no value names both an
// address and a prefix.
//
// `covering <address>`, `longest-match <address>` and `exact <prefix>` select
// the routes a source reads, the way `peer <selector>` selects the peers, so
// they are parsed into the walk rather than into a filter stage. A filter stage
// sees every row the source yields, and a lookup answered by a filter would read the
// whole table to keep a handful of rows, on a looking glass endpoint anyone
// can reach.
//
// A nil receivedWalk is no walk: parsePipelineOperations answers nil only beside a
// refusal, and a source MUST be built with a non-nil one (wholeTableRead{}
// when no keyword selects).
type receivedWalk interface {
	// read hands one peer's selected routes to fn. fn runs under the PeerRIB
	// read lock, so it MUST NOT call a PeerRIB method that takes it again
	// (PeerRIB.IsAddPath states the deadlock).
	read(peerRIB *storage.PeerRIB, fn func(fam family.Family, nlriBytes []byte, entry storage.RouteEntry) bool)
}

// wholeTableRead reads every received route of a peer, in sorted prefix order
// (PeerRIB.IterateSorted). It is the walk of a command that names neither
// covering nor exact.
type wholeTableRead struct{}

func (wholeTableRead) read(peerRIB *storage.PeerRIB, fn func(fam family.Family, nlriBytes []byte, entry storage.RouteEntry) bool) {
	peerRIB.IterateSorted(fn)
}

// coveringRead reads only the trie entries on the path to address, the most
// specific prefix first across the peer's families, with every ADD-PATH path
// of each prefix (PeerRIB.IterateCovering). address is what
// convertCoveringAddress answered: an IP address with no mask and no zone.
type coveringRead struct {
	address netip.Addr
}

func (w coveringRead) read(peerRIB *storage.PeerRIB, fn func(fam family.Family, nlriBytes []byte, entry storage.RouteEntry) bool) {
	peerRIB.IterateCovering(w.address, fn)
}

// longestMatchRead reads the routes of the most specific prefix containing
// address, as `show ip bgp <address>` answers on other routers: of the routes
// the line selects, only the paths of the longest prefix that contains the
// address, one prefix per family, with every ADD-PATH path of it. A peer
// holding only a shorter covering prefix contributes no row, because the
// longest match is taken over the whole selection, never per peer.
//
// The longest prefix is known only once every selected peer has been asked, so
// the parsed value (address alone) is resolved before a source reads it:
// resolveLongestMatch notes each selected peer's covering prefixes and marks
// the walk resolved. Every source constructor resolves it (newInboundSource,
// newProtocolInboundSource, newCandidateTableSource).
type longestMatchRead struct {
	address netip.Addr
	// longest holds, in family order, the most specific prefix containing
	// address that the selection holds in each family. Empty once resolved
	// means no selected route contains the address: the answer is no row.
	longest  []familyPrefix
	resolved bool
}

// familyPrefix is one family's longest prefix of a longestMatchRead.
type familyPrefix struct {
	fam    family.Family
	prefix netip.Prefix
}

func (w longestMatchRead) read(peerRIB *storage.PeerRIB, fn func(fam family.Family, nlriBytes []byte, entry storage.RouteEntry) bool) {
	if !w.resolved {
		panic("BUG: rib: a longest-match walk was read before resolveLongestMatch ran over its selection")
	}
	for _, held := range w.longest {
		keepGoing := true
		peerRIB.IterateExact(held.prefix, func(fam family.Family, nlriBytes []byte, entry storage.RouteEntry) bool {
			if fam != held.fam {
				return true
			}
			keepGoing = fn(fam, nlriBytes, entry)
			return keepGoing
		})
		if !keepGoing {
			return
		}
	}
}

// resolveOver notes the prefixes containing the address that peerRIB holds,
// keeping in each family the most specific one seen so far. It reads only the
// trie entries on the path to the address (PeerRIB.IterateCovering).
func (w longestMatchRead) resolveOver(peerRIB *storage.PeerRIB) longestMatchRead {
	// The ADD-PATH flags are read before the iteration, for the reason
	// PeerRIB.IsAddPath states: asking inside the callback takes the read
	// lock the iteration already holds.
	addPath := peerRIB.AddPathFamilies()
	peerRIB.IterateCovering(w.address, func(fam family.Family, nlriBytes []byte, _ storage.RouteEntry) bool {
		route, _, identified := receivedRouteIdentity(fam, nlriBytes, addPath[fam])
		if identified {
			w = w.note(fam, route)
		}
		return true
	})
	return w
}

// note answers w holding prefix as the longest of fam when it is more specific
// than the one w holds for fam, or when w holds none for fam.
func (w longestMatchRead) note(fam family.Family, prefix netip.Prefix) longestMatchRead {
	for i := range w.longest {
		if w.longest[i].fam != fam {
			continue
		}
		if prefix.Bits() > w.longest[i].prefix.Bits() {
			w.longest[i].prefix = prefix
		}
		return w
	}
	w.longest = append(w.longest, familyPrefix{fam: fam, prefix: prefix})
	// family.FamilyLess is the order PeerRIB.IterateExact reads families in.
	slices.SortFunc(w.longest, func(left, right familyPrefix) int {
		if family.FamilyLess(left.fam, right.fam) {
			return -1
		}
		if family.FamilyLess(right.fam, left.fam) {
			return 1
		}
		return 0
	})
	return w
}

// selects reports whether a route of fam keyed by prefix is one the resolved
// walk reads: the longest prefix of its family.
func (w longestMatchRead) selects(fam family.Family, prefix netip.Prefix) bool {
	for _, held := range w.longest {
		if held.fam == fam {
			return held.prefix == prefix
		}
	}
	return false
}

// resolveLongestMatch answers walk resolved over peerRIBs when it is a
// longest-match walk, and walk itself otherwise. Caller holds peerMu, as the
// source constructors that call it do.
func resolveLongestMatch(walk receivedWalk, peerRIBs []*storage.PeerRIB) receivedWalk {
	lookup, isLongest := walk.(longestMatchRead)
	if !isLongest {
		return walk
	}
	for _, peerRIB := range peerRIBs {
		lookup = lookup.resolveOver(peerRIB)
	}
	lookup.resolved = true
	return lookup
}

// exactRead reads only the trie entry keyed by prefix, with every ADD-PATH
// path of it (PeerRIB.IterateExact). prefix is what convertExactPrefix answered:
// a prefix with its mask, no host bits set and no zone.
type exactRead struct {
	prefix netip.Prefix
}

func (w exactRead) read(peerRIB *storage.PeerRIB, fn func(fam family.Family, nlriBytes []byte, entry storage.RouteEntry) bool) {
	peerRIB.IterateExact(w.prefix, fn)
}

// convertCoveringAddress converts the value of `covering` to its address. The
// dispatcher judged it by the key's `ip-address-no-zone` value kind (an IP
// address with no mask and no zone, bgp/plugins/cmd/rib), so a value that does
// not convert, or carries a zone, is an internal fault (limitValueFault).
func convertCoveringAddress(value string) (netip.Addr, string) {
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return netip.Addr{}, limitValueFault(filterCovering, value)
	}
	if addr.Zone() != "" {
		return netip.Addr{}, limitValueFault(filterCovering, value)
	}
	return addr, ""
}

// convertExactPrefix converts the value of `exact` to its prefix. The
// dispatcher judged it by the key's `exact-prefix` value kind (a prefix with
// its mask, no host bits set and no zone, internal/component/bgp/plugin), so
// a value that does not convert, or sets host bits, is an internal fault
// (limitValueFault): reading it masked would answer a prefix nobody asked for.
func convertExactPrefix(value string) (netip.Prefix, string) {
	pfx, err := netip.ParsePrefix(value)
	if err != nil {
		return netip.Prefix{}, limitValueFault(filterExact, value)
	}
	if pfx != pfx.Masked() {
		return netip.Prefix{}, limitValueFault(filterExact, value)
	}
	return pfx, ""
}

// walkConflictRefusal refuses a command that names both covering and exact.
// They select different routes, the ones containing an address and the ones
// of one prefix, and a walk reads one selection, so the refusal names what
// each keyword alone would answer and lets the operator drop the other.
func walkConflictRefusal(addr netip.Addr, pfx netip.Prefix) string {
	var tb textbuf.Buffer
	return tb.Str("covering and exact select different routes, so one lookup takes one of them: drop exact to list the routes containing ").
		Str(addr.String()).Str(", or drop covering to list the routes of ").Str(pfx.String()).String()
}

// refuseCoveringScope refuses a covering walk asked of the sent routes. The
// Adj-RIB-Out is held in maps keyed by route, with no prefix trie to read the
// path to an address from, so answering would mean reading every sent route;
// the received scope answers it.
func refuseCoveringScope(addr netip.Addr) pipelineRefusal {
	var fix textbuf.Buffer
	fix.Str("show rib bgp | limit covering ").Str(addr.String()).Str(" | received")
	return refusePipeline("covering reads received routes only, not sent routes", fix.String())
}

// refuseExactScope refuses an exact walk asked of the sent routes. The sent
// sources read the Adj-RIB-Out whole and take no walk, so on a scope holding
// sent routes `exact` would either be ignored there, listing every sent route,
// or answer the received half alone; refusing names the scope that answers it.
func refuseExactScope(pfx netip.Prefix) pipelineRefusal {
	var fix textbuf.Buffer
	fix.Str("show rib bgp | limit exact ").Str(pfx.String()).Str(" | received")
	return refusePipeline("exact reads received routes only, not sent routes", fix.String())
}

// coveringOnBestRefusal is the refusal `show rib bgp | best` answers for
// `| limit covering`.
const coveringOnBestRefusal = "covering is not available with | best: " +
	"it reads received routes, so use show rib bgp | limit covering <address>"

// exactOnBestRefusal is the refusal `show rib bgp | best` answers for
// `| limit exact`.
const exactOnBestRefusal = "exact is not available with | best: " +
	"it reads received routes, so use show rib bgp | limit exact <prefix>"

// refuseLongestMatchScope refuses a longest-match walk asked of the sent
// routes, for the reason refuseCoveringScope states: the Adj-RIB-Out holds no
// prefix trie to read the path to an address from.
func refuseLongestMatchScope(addr netip.Addr) pipelineRefusal {
	var fix textbuf.Buffer
	fix.Str("show rib bgp | limit longest-match ").Str(addr.String()).Str(" | received")
	return refusePipeline("longest-match reads received routes only, not sent routes", fix.String())
}

// longestMatchOnBestRefusal is the refusal `show rib bgp | best` answers for
// `| limit longest-match`. The received rows of `show rib bgp <address>`
// already mark the winning path with `best`.
const longestMatchOnBestRefusal = "longest-match is not available with | best: " +
	"it reads received routes and marks the best path, so use show rib bgp | limit longest-match <address>"

// convertLongestMatchAddress converts the value of `longest-match` to its
// address. The dispatcher judged it by the key's `ip-address-no-zone` value
// kind (bgp/plugins/cmd/rib), so a value that does not convert, or carries a
// zone, is an internal fault (limitValueFault).
func convertLongestMatchAddress(value string) (netip.Addr, string) {
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return netip.Addr{}, limitValueFault(filterLongestMatch, value)
	}
	if addr.Zone() != "" {
		return netip.Addr{}, limitValueFault(filterLongestMatch, value)
	}
	return addr, ""
}

// longestMatchConflict answers why a longest-match lookup cannot join the walk
// a line already names, or "" when it names none. A walk reads one selection,
// and the longest match, every covering prefix and one prefix are three.
func longestMatchConflict(walk receivedWalk) string {
	switch walk.(type) {
	case longestMatchRead:
		return "duplicate longest-match filter: one address per lookup"
	case coveringRead:
		return "longest-match and covering select different routes, so one lookup takes one of them: " +
			"longest-match lists the paths of the most specific prefix containing the address, covering every prefix containing it"
	case exactRead:
		return "longest-match and exact select different routes, so one lookup takes one of them: " +
			"longest-match lists the paths of the most specific prefix containing an address, exact the paths of one prefix"
	case wholeTableRead:
		return ""
	}
	return ""
}

// isLookupWalk reports whether walk reads one address's or one prefix's routes
// rather than the whole table.
func isLookupWalk(walk receivedWalk) bool {
	switch walk.(type) {
	case exactRead, coveringRead, longestMatchRead:
		return true
	case wholeTableRead:
		return false
	}
	return false
}
