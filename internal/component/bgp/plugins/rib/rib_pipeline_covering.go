// Design: docs/architecture/plugin/rib-storage-design.md — covering and exact reads for `show bgp rib | received | covering <address>` and `| exact <prefix>`
// Overview: rib_pipeline.go — iterator pipeline for RIB show commands
// Related: storage/peerrib.go — PeerRIB.IterateCovering and PeerRIB.IterateExact, the trie reads this file selects
package rib

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// receivedWalk names which of a peer's received routes a source reads. It is
// one of three variants, each holding only its own payload: wholeTableRead
// (every route), coveringRead (the routes whose prefix contains one address)
// and exactRead (the routes of one prefix). The unexported method seals it, so
// no type outside these three is one, and no value can name both an address
// and a prefix.
//
// `covering <address>` and `exact <prefix>` select the routes a source reads,
// the way `peer <selector>` selects the peers, so they are parsed into the walk
// rather than into a filter stage. A filter stage sees every row the source
// yields, and a covering or exact question answered by a filter would read the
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
	fix.Str("show bgp rib | received | limit covering ").Str(addr.String())
	return refusePipeline("covering reads received routes only, not sent routes", fix.String())
}

// refuseExactScope refuses an exact walk asked of the sent routes. The sent
// sources read the Adj-RIB-Out whole and take no walk, so on a scope holding
// sent routes `exact` would either be ignored there, listing every sent route,
// or answer the received half alone; refusing names the scope that answers it.
func refuseExactScope(pfx netip.Prefix) pipelineRefusal {
	var fix textbuf.Buffer
	fix.Str("show bgp rib | received | limit exact ").Str(pfx.String())
	return refusePipeline("exact reads received routes only, not sent routes", fix.String())
}

// coveringOnBestRefusal is the refusal `show bgp rib | best` answers for
// `| limit covering`.
const coveringOnBestRefusal = "covering is not available with | best: " +
	"it reads received routes, so use show bgp rib | limit covering <address>"

// exactOnBestRefusal is the refusal `show bgp rib | best` answers for
// `| limit exact`.
const exactOnBestRefusal = "exact is not available with | best: " +
	"it reads received routes, so use show bgp rib | limit exact <prefix>"
