// Design: docs/architecture/plugin/rib-storage-design.md — iterator pipeline for RIB show commands
// Design: docs/architecture/api/commands.md — the stages come from the declared pipe operations
// RFC: standards/rfc/short/rfc4271.md -- route attributes surfaced by show pipelines
// Overview: rib.go — RIB plugin core types and event handlers
// Related: rib_pipeline_best.go — best-path pipeline (bestSource, bestPipeline, bestPathRows)
// Related: rib_pipeline_covering.go — the covering and exact walks (receivedWalk) and their refusals
// Related: rib_topology.go — graph terminal for AS path topology rendering
// Related: rib_commands.go — command handling and JSON responses
// Related: rib_attr_format.go — attribute formatting for show enrichment
// Related: rib_nlri.go — NLRI wire format helpers
package rib

import (
	"encoding/binary"
	"encoding/json"
	"iter"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// RouteItem is a single route yielded by the pipeline iterator.
// Carries enough to filter and serialize without re-reading the RIB.
type RouteItem struct {
	Peer      string
	Family    family.Family
	Prefix    string
	Direction rpc.MessageDirection // DirectionReceived / DirectionSent

	// Exactly one of these is set, depending on Direction.
	HasInEntry  bool               // true when InEntry is populated
	InEntry     storage.RouteEntry // pool-based entry for adj-rib-in
	OutRoute    *Route             // parsed route for adj-rib-out
	Origin      *originView        // present only for a local origination contribution
	originBuild *rpc.OriginBuild

	// MultipathPeers lists the peer addresses of additional equal-cost
	// paths that share the multipath set with Peer (the primary best).
	// Populated only by the best-path source when bgp/multipath/maximum-paths
	// is > 1 and more than one candidate ties through RFC 4271 §9.1.2
	// steps 1-5. nil when multipath is disabled or no siblings exist.
	// Consumers that don't care about ECMP can ignore this field.
	MultipathPeers []string

	// Best says whether this received path is the one the election recorded
	// as the prefix's winner. A source sets it after its walk, with no lock
	// held (markBestFacts); a row it is unknown for carries no `best` member.
	Best bestFact

	// nextHopUnresolvable marks a non-best received row whose address next hop
	// currently fails forwarding admission (RFC 4271 Section 9.1.2). Set by
	// markNextHopFacts; false omits the exclusion keys so valid rows stay
	// unchanged.
	nextHopUnresolvable bool

	// srv6SIDUnresolvable marks a received row whose reconstructed SRv6 Service
	// SID currently fails forwarding admission (RFC 9252 Sections 5 and 6). Set
	// by markNextHopFacts; false omits the exclusion keys so resolvable,
	// bypassed, and non-SRv6 rows stay unchanged.
	srv6SIDUnresolvable bool

	// route, rawNLRI, pathID and addPath name a received path for markBestFacts
	// and markNextHopFacts: the prefix for CIDR families, or cloned raw wire
	// NLRI bytes for non-CIDR entries carrying OtherAttrs (such as transposed
	// VPN SRv6 Service SIDs).
	route             netip.Prefix
	rawNLRI           []byte
	pathID            uint32
	addPath           bool
	storeOwner        uint64 // containing observation only, never source authority
	nativeDestination string // canonical non-CIDR destination for prefix counts

	// readAt is the route clock reading taken when the source read InEntry.
	// The row's age is the time from InEntry.ChangedAt to it (writeRouteAge).
	// A source sets it after its walk (markReadAt); unset, the row carries no
	// `age` member. bestSource leaves it unset on purpose: a best row has no
	// age (bestSource.Next).
	readAt storage.RouteTime
}

// PipelineMeta holds pipeline result metadata.
type PipelineMeta struct {
	Count int
	JSON  string // set by json, histogram, and graph terminals
	// Refusal is set by a terminal that cannot build its document (the graph
	// terminal past graph.MaxNodes); JSON is then empty and the command
	// answers this error.
	Refusal error
}

// pipelineIterator is the pull-based iterator interface for pipeline stages.
type pipelineIterator interface {
	Next() (RouteItem, bool)
	Meta() PipelineMeta
}

// --- Source iterators ---

// inboundPeerRef is a snapshot of a peer name and its PeerRIB pointer,
// captured under peerMu so iteration can proceed without holding peerMu.
type inboundPeerRef struct {
	owner   uint64
	peer    string
	peerRIB *storage.PeerRIB
}

// inboundSource iterates over the adj-rib-in routes its walk selects (every
// route, the ones covering an address, or the ones of one prefix:
// receivedWalk) of the peers matching
// the peer selector.
// Caller (showPipeline) holds r.peerMu.RLock across construction and the full
// drain, and PeerRIB iteration uses PeerRIB's own lock.
//
// WHAT THAT LOCK DOES NOT DO. The downstream filters and terminals dereference
// the captured InEntry pool handles, and peerMu does NOT keep those handles
// live. peerMu protects the peer-keyed maps only (RIBManager.peerMu, rib.go):
// handleReceivedStructured gives it back before its phase 2 removes anything
// (rib_structured.go), and PeerRIB.Remove releases an entry's handles under
// PeerRIB's own lock alone (FamilyRIB.Remove, storage/familyrib.go). So a route
// withdrawn under this walk can leave a row reading a released slot, which a
// release build may already have re-interned with other bytes.
//
// The cover this needs is a REFERENCE, which is what PeerRIB.LookupRetained
// takes for the converted best-path walk (bestSource.Next,
// rib_pipeline_best.go). This walk is not converted, so it does not have one.
// The measurement and the reason it is recorded rather than repaired here are in
// plan/journal/false-synchronization-claim.md.
// releaseBufferedItems gives back the pool references a source's buffer holds.
//
// A source that BUFFERS a peer's routes and then yields them one at a time is
// holding pool handles across the yield, and PeerRIB.Remove releases an entry's
// handles under the PeerRIB lock alone. A released slot goes on its shard's free
// list and a release build re-interns it, so a buffered row read afterwards
// carries another route's attributes rather than an error
// (storage.PeerRIB.LookupRetained states the same rule from the read side).
//
// So the buffer takes a reference when it fills and gives it back when it is
// discarded. The cost is one peer's table of references at a time, which is
// what makes it affordable where retaining a whole walk would not be.
func releaseBufferedItems(items []RouteItem) {
	for i := range items {
		if items[i].HasInEntry {
			items[i].InEntry.Release()
		}
	}
}

// retainEntry takes a reference to a route entry for a buffer that will outlive
// the lock the entry was read under. It answers false when the entry is already
// dead, and the caller then drops the row rather than buffering a handle
// nothing holds.
func retainEntry(entry *storage.RouteEntry) bool {
	return entry.AddRef() == nil
}

type inboundSource struct {
	r                 *RIBManager
	walk              receivedWalk
	peers             []inboundPeerRef
	peerIdx           int
	items             []RouteItem
	itemIdx           int
	count             int
	countDestinations bool

	// walked counts the entries the walk handed this source, kept or not. It
	// is the cost a covering walk promises to bound by the address length,
	// and an exact walk by one entry per family, rather than the table size;
	// TestCoveringReadsOnlyThePath and TestExactReadsOneEntry read it.
	walked int
}

func newInboundSource(r *RIBManager, selectorStr string, walk receivedWalk) *inboundSource {
	sel := selector.ParseDefault(selectorStr)
	// Caller holds r.peerMu.RLock (see type doc); read r.bgpPeers under it.
	// RouteItem.Peer is the JSON output string; PeerRIB caches the
	// canonical form so no conversion happens here.
	var peers []inboundPeerRef
	for peer, peerRIB := range r.bgpPeers {
		if r.selectsPeer(sel, peer) {
			peers = append(peers, inboundPeerRef{owner: peer, peer: peerRIB.PeerAddr(), peerRIB: peerRIB})
		}
	}
	for address, peerRIB := range r.ribInPool[bgpProtocolID] {
		if sel.Matches(peerRIB.PeerAddress()) {
			peers = append(peers, inboundPeerRef{peer: address, peerRIB: peerRIB})
		}
	}
	// Sorted so the WALK is deterministic. r.bgpPeers is a map, so the order it
	// yields peers in differs between runs, and a streaming answer cannot sort
	// its rows afterwards without holding them all, which is the thing
	// streaming exists to avoid. Ordering the peer list costs one sort of a
	// small slice and makes the whole answer reproducible: peers in address
	// order, and each peer's routes in the order the walk yields them.
	sort.Slice(peers, func(i, j int) bool {
		if peers[i].peer != peers[j].peer {
			return peers[i].peer < peers[j].peer
		}
		return peers[i].owner < peers[j].owner
	})
	return &inboundSource{r: r, walk: walk, peers: peers}
}

func (s *inboundSource) Next() (RouteItem, bool) {
	for {
		if s.itemIdx < len(s.items) {
			item := s.items[s.itemIdx]
			s.itemIdx++
			s.count++
			return item, true
		}

		if s.peerIdx >= len(s.peers) {
			return RouteItem{}, false
		}

		ref := s.peers[s.peerIdx]
		s.peerIdx++
		releaseBufferedItems(s.items)
		s.items = s.items[:0]
		s.itemIdx = 0

		// The ADD-PATH flags are read BEFORE the iteration. IterateSorted runs
		// its callback under the PeerRIB read lock and IsAddPath takes that same
		// lock, so asking inside the callback deadlocks against any writer that
		// arrives between the two (PeerRIB.IsAddPath).
		addPath := ref.peerRIB.AddPathFamilies()
		s.walk.read(ref.peerRIB, func(fam family.Family, nlriBytes []byte, entry storage.RouteEntry) bool {
			s.walked++
			// Retained INSIDE the iteration, which runs under the same PeerRIB
			// lock Remove releases handles under. Taking the reference here is
			// what makes the buffer safe to read after the walk gives that lock
			// back and yields.
			if !retainEntry(&entry) {
				return true
			}
			prefixStr := formatNLRIAsPrefix(fam, nlriBytes, addPath[fam])
			// The identity is read here, under the walk, and the best fact
			// after it: see markBestFacts for the lock order.
			route, pathID, identified := receivedRouteIdentity(fam, nlriBytes, addPath[fam])
			if !identified {
				// An invalid prefix is what markBestFacts skips: no best fact.
				route = netip.Prefix{}
				if addPath[fam] && len(nlriBytes) >= 4 {
					pathID = binary.BigEndian.Uint32(nlriBytes)
				}
			}
			var rawNLRI []byte
			if !identified {
				if entry.GetBundle().HasOtherAttrs() {
					rawNLRI = slices.Clone(nlriBytes)
				}
			}
			var nativeDestination string
			if s.countDestinations && !storage.IsCIDRFamily(fam) {
				var scratch [nlrisplit.PrefixKeyScratchSize]byte
				if key, valid := routeIdentity(fam, nlriBytes, addPath[fam], false, scratch[:]); valid {
					nativeDestination = string(key)
				}
			}
			s.items = append(s.items, RouteItem{
				Peer:              ref.peer,
				Family:            fam,
				Prefix:            prefixStr,
				Direction:         rpc.DirectionReceived,
				HasInEntry:        true,
				InEntry:           entry,
				route:             route,
				rawNLRI:           rawNLRI,
				pathID:            pathID,
				addPath:           addPath[fam],
				storeOwner:        ref.owner,
				nativeDestination: nativeDestination,
			})
			return true
		})
		s.r.markBestFacts(s.items)
		s.r.markNextHopFacts(ref.owner, s.items)
		s.r.markReadAt(s.items)
	}
}

func (s *inboundSource) Meta() PipelineMeta {
	return PipelineMeta{Count: s.count}
}

// release gives back the references the last buffered peer still holds. A
// caller that drains to exhaustion has already released every earlier peer's
// buffer; this covers the tail and every early exit.
func (s *inboundSource) release() {
	releaseBufferedItems(s.items)
	s.items = s.items[:0]
}

// protocolInboundSource iterates over adj-rib-in routes for a single protocol's peers.
// Caller must hold at least RLock on RIBManager.
type protocolInboundSource struct {
	r        *RIBManager
	protoID  redistevents.ProtocolID
	selector string
	walk     receivedWalk
	peers    []string
	peerIdx  int
	items    []RouteItem
	itemIdx  int
	count    int
}

func newProtocolInboundSource(r *RIBManager, protoID redistevents.ProtocolID, selectorStr string, walk receivedWalk) *protocolInboundSource {
	sel := selector.ParseDefault(selectorStr)
	protoPeers := r.ribInPool[protoID]
	var peers []string
	for peer := range protoPeers {
		if sel.MatchesPeerKey(peer) {
			peers = append(peers, peer)
		}
	}
	// Sorted for the reason newInboundSource states: a streamed answer cannot
	// order its rows after the fact.
	slices.Sort(peers)
	return &protocolInboundSource{r: r, protoID: protoID, selector: selectorStr, walk: walk, peers: peers}
}

func (s *protocolInboundSource) Next() (RouteItem, bool) {
	for {
		if s.itemIdx < len(s.items) {
			item := s.items[s.itemIdx]
			s.itemIdx++
			s.count++
			return item, true
		}

		if s.peerIdx >= len(s.peers) {
			return RouteItem{}, false
		}

		peer := s.peers[s.peerIdx]
		s.peerIdx++
		releaseBufferedItems(s.items)
		s.items = s.items[:0]
		s.itemIdx = 0

		// r.ribInPool is one of the peer-keyed maps peerMu protects, and a
		// streaming walk gives that lock back between rows. The lookup takes it
		// for itself rather than relying on a caller holding it across the whole
		// drain, which is what a walk that yields cannot do.
		s.r.peerMu.RLock()
		peerRIB := s.r.ribInPool[s.protoID][peer]
		s.r.peerMu.RUnlock()
		if peerRIB == nil {
			continue
		}

		// Read the ADD-PATH flags before the iteration, for the reason
		// PeerRIB.IsAddPath states: asking inside the callback takes the read
		// lock the iteration already holds.
		addPath := peerRIB.AddPathFamilies()
		s.walk.read(peerRIB, func(fam family.Family, nlriBytes []byte, entry storage.RouteEntry) bool {
			// Retained under the iteration's own lock: see inboundSource.Next.
			if !retainEntry(&entry) {
				return true
			}
			prefixStr := formatNLRIAsPrefix(fam, nlriBytes, addPath[fam])
			s.items = append(s.items, RouteItem{
				Peer:       peer,
				Family:     fam,
				Prefix:     prefixStr,
				Direction:  rpc.DirectionReceived,
				HasInEntry: true,
				InEntry:    entry,
				// A protocol RIB's routes never enter the BGP election
				// (gatherPrefixCandidatesLocked walks bgpPeers alone).
				Best: bestFactNotBest,
			})
			return true
		})
		s.r.markReadAt(s.items)
	}
}

func (s *protocolInboundSource) Meta() PipelineMeta {
	return PipelineMeta{Count: s.count}
}

// release gives back the references the last buffered peer still holds.
func (s *protocolInboundSource) release() {
	releaseBufferedItems(s.items)
	s.items = s.items[:0]
}

// outboundSource iterates over all adj-rib-out routes matching the peer selector.
// Lazy per-peer buffering: materializes one peer's routes at a time.
// Caller (showPipeline) holds r.peerMu.RLock across construction and the full
// drain, so reconstructRoute's pool-handle deref stays mutually exclusive with
// handleSent, which writes r.ribOut under peerMu.Lock (rib.go).
//
// That is a claim about the ADJ-RIB-OUT half alone. The adj-rib-in half of the
// same pipeline does NOT have it: peerMu never covered a PeerRIB entry's handles
// (inboundSource, above, and plan/journal/false-synchronization-claim.md).
type outboundSource struct {
	r       *RIBManager
	peers   []uint64
	peerIdx int
	items   []RouteItem
	itemIdx int
	count   int
}

func newOutboundSource(r *RIBManager, selectorStr string) *outboundSource {
	sel := selector.ParseDefault(selectorStr)
	var peers []uint64
	r.ribOut.RangePeers(func(peer uint64) bool {
		if r.selectsDestination(sel, peer) {
			peers = append(peers, peer)
		}
		return true
	})
	// Sorted for the reason newInboundSource states.
	slices.Sort(peers)
	return &outboundSource{r: r, peers: peers}
}

func (s *outboundSource) Next() (RouteItem, bool) {
	for {
		if s.itemIdx < len(s.items) {
			item := s.items[s.itemIdx]
			s.itemIdx++
			s.count++
			return item, true
		}

		if s.peerIdx >= len(s.peers) {
			return RouteItem{}, false
		}

		peer := s.peers[s.peerIdx]
		s.peerIdx++
		s.items = s.items[:0]
		s.itemIdx = 0

		// RouteItem.Peer is the JSON output string: one conversion per peer
		// (not per route), on this cold show-command path.
		s.r.peerMu.RLock()
		address, known := s.r.peerAddressLocked(peer)
		s.r.peerMu.RUnlock()
		if !known {
			continue
		}
		peerStr := address.String()

		// r.ribOut is written by handleSent under peerMu.Lock, so the read
		// takes peerMu for itself: a streaming walk gives the lock back between
		// rows and cannot rely on a caller holding it across the drain.
		//
		// The lock covers the MAP READ and the reconstruction, and nothing
		// else. reconstructRoute copies every wire byte into an owned *Route,
		// so the materialized items carry no pool handle and stay valid once
		// the lock is gone. That is why this half needs no reference where the
		// inbound halves do.
		s.r.peerMu.RLock()
		s.r.ribOut.RangePeer(peer, func(fam family.Family, key ribOutKey, entry ribOutEntry) bool {
			rt := reconstructRoute(entry, fam, key)
			destination, native := key.Prefix, key.Native
			if fam.SAFI == family.SAFIMPLSLabel {
				if _, prefix, valid := parsePrevKey(fam, []byte(native), false); valid {
					destination, native = prefix, ""
				}
			} else if ribevents.IsFlowSpec(fam) {
				// Received FlowSpec storage uses a canonical wire NLRI. The
				// sent table key omits its length octets.
				native = ribevents.FlowSpecKey([]byte(entry.NativeNLRI))
			}
			s.items = append(s.items, RouteItem{
				Peer:      peerStr,
				Family:    fam,
				Prefix:    rt.Prefix,
				Direction: rpc.DirectionSent,
				OutRoute:  rt,
				route:     destination, nativeDestination: native,
			})
			return true
		})
		s.r.peerMu.RUnlock()

		// The source has already materialized this peer's bounded route
		// population, so order it here before yielding. Sorting the complete
		// answer at a terminal would make streamed and buffered paths disagree
		// and would require retaining every peer's routes.
		sort.Slice(s.items, func(i, j int) bool {
			left := &s.items[i]
			right := &s.items[j]
			if left.Family != right.Family {
				return family.FamilyLess(left.Family, right.Family)
			}
			if left.Prefix != right.Prefix {
				return left.Prefix < right.Prefix
			}
			return left.OutRoute.PathID < right.OutRoute.PathID
		})
	}
}

func (s *outboundSource) Meta() PipelineMeta {
	return PipelineMeta{Count: s.count}
}

// combinedSource chains inbound then outbound sources.
type combinedSource struct {
	inbound  *inboundSource
	outbound *outboundSource
	inDone   bool
	count    int
}

// newCombinedSource reads both directions in full. A covering or exact walk
// never reaches it: showPipeline refuses both on any scope that holds sent
// routes (refuseCoveringScope, refuseExactScope).
func newCombinedSource(r *RIBManager, selector string) *combinedSource {
	return &combinedSource{
		inbound:  newInboundSource(r, selector, wholeTableRead{}),
		outbound: newOutboundSource(r, selector),
	}
}

// release gives back what either half still holds.
func (s *combinedSource) release() {
	s.inbound.release()
}

func (s *combinedSource) Next() (RouteItem, bool) {
	if !s.inDone {
		item, ok := s.inbound.Next()
		if ok {
			s.count++
			return item, true
		}
		s.inDone = true
	}
	item, ok := s.outbound.Next()
	if ok {
		s.count++
	}
	return item, ok
}

func (s *combinedSource) Meta() PipelineMeta {
	return PipelineMeta{Count: s.count}
}

// --- AS path matching ---

// pathPattern is a parsed `path` filter value: the run of AS numbers to find,
// and the ends of the AS path the run is tied to. Only parsePathPattern builds
// one, so a pathPattern that exists was accepted.
type pathPattern struct {
	run     []uint32
	atStart bool // the pattern opened with ^
	atEnd   bool // the pattern closed with $
}

// parsePathPattern reads a `path` filter value. It returns the pattern and an
// empty problem, or the problem as text and no pattern.
//
// The grammar is `[^] <asn>[,<asn>...] [$]`:
//   - "64501": the AS is anywhere in the path
//   - "64501,64502": the two ASes follow each other, anywhere in the path
//   - "^64501,64502": the path starts with that run
//   - "64502$": the path ends with that run, so 64502 is the origin AS
//   - "^64501,64502$": the path is exactly that run
//   - "": no filter, every path matches
//
// An AS number is read by asn.Parse, in any RFC 5396 spelling. The $ is read
// only once, directly after the last AS number: anywhere else, or with no AS
// number before it, the pattern is refused. A pattern with no $ keeps the
// reading it had before the end anchor existed: spaces around a number and
// empty elements are skipped, and a pattern holding no number matches every
// path.
//
// validatePathPattern and matchASPath both go through this one reader, so a
// pattern the first accepts is a pattern the second matches with. Two readers
// would let a pattern validate and then match nothing, which reads as "no
// route has that path".
func parsePathPattern(pattern string) (pathPattern, string) {
	var parsed pathPattern
	text := pattern
	if strings.HasPrefix(text, "^") {
		parsed.atStart = true
		text = text[1:]
	}
	if strings.HasSuffix(text, "$") {
		parsed.atEnd = true
		text = text[:len(text)-1]
	}
	if strings.Contains(text, "$") {
		return pathPattern{}, pathEndAnchorProblem(pattern)
	}

	parsed.run = make([]uint32, 0, strings.Count(text, ",")+1)
	elementLast := ""
	for element := range strings.SplitSeq(text, ",") {
		elementLast = element
		element = strings.TrimSpace(element)
		if element == "" {
			continue
		}
		number, err := asn.Parse(element)
		if err != nil {
			var problem textbuf.Buffer
			return pathPattern{}, problem.Str("invalid ASN in path pattern: ").Str(element).String()
		}
		parsed.run = append(parsed.run, number)
	}

	if !parsed.atEnd {
		return parsed, ""
	}
	// Every element above parsed, so the $ follows an AS number unless the
	// last element is empty or a space separates the two.
	if strings.TrimSpace(elementLast) == "" {
		return pathPattern{}, pathEndAnchorProblem(pattern)
	}
	if strings.TrimRightFunc(elementLast, unicode.IsSpace) != elementLast {
		return pathPattern{}, pathEndAnchorProblem(pattern)
	}
	return parsed, ""
}

// pathEndAnchorProblem is the refusal of a path pattern whose $ is not
// directly after its last AS number. refusePipeline adds why it matters
// and the command to start from.
func pathEndAnchorProblem(pattern string) string {
	var problem textbuf.Buffer
	return problem.Str("invalid end anchor in path pattern: ").Str(pattern).
		Str(" ($ is read only directly after the last AS number, as in 64501,64502$)").String()
}

// matches reports whether asPath holds the pattern's run where the anchors
// tie it. asPath is the flat list formatASPath answers: every AS number of
// every segment in wire order, AS_SET and confederation members included. The
// end anchor therefore reads the last AS number of that list. A path that
// ends with an AS_SET ends, for this filter, with the last member of the set.
//
// The comparison is literal, with prepending left as received. "64502$"
// matches a path ending 64502 64502 64502, because its last AS is 64502.
// "^64501,64502$" does not match 64501 64502 64502: it names two ASes and
// the path holds three.
func (p pathPattern) matches(asPath []uint32) bool {
	if len(p.run) == 0 {
		return true
	}
	if len(p.run) > len(asPath) {
		return false
	}
	if p.atStart {
		if p.atEnd {
			return slices.Equal(asPath, p.run)
		}
		return slices.Equal(asPath[:len(p.run)], p.run)
	}
	if p.atEnd {
		return slices.Equal(asPath[len(asPath)-len(p.run):], p.run)
	}
	for first := 0; first <= len(asPath)-len(p.run); first++ {
		if slices.Equal(asPath[first:first+len(p.run)], p.run) {
			return true
		}
	}
	return false
}

// matchASPath tests whether asPath matches the given `path` filter value, in
// the grammar parsePathPattern states. A value parsePathPattern refuses
// matches no path: the pipeline parser refuses it before a filter is built,
// and a caller that skipped that check is answered nothing, never everything.
func matchASPath(asPath []uint32, pattern string) bool {
	parsed, problem := parsePathPattern(pattern)
	if problem != "" {
		return false
	}
	return parsed.matches(asPath)
}

// validatePathPattern checks a `path` filter value against the grammar
// parsePathPattern states. Returns the problem as text if the value is
// refused, empty string if it is accepted.
func validatePathPattern(pattern string) string {
	_, problem := parsePathPattern(pattern)
	return problem
}

// --- Filter stages ---

// pathFilter filters routes by AS path pattern.
type pathFilter struct {
	upstream pipelineIterator
	pattern  string
	count    int
}

func newPathFilter(upstream pipelineIterator, pattern string) *pathFilter {
	return &pathFilter{upstream: upstream, pattern: pattern}
}

func (f *pathFilter) Next() (RouteItem, bool) {
	for {
		item, ok := f.upstream.Next()
		if !ok {
			return RouteItem{}, false
		}
		asPath := f.getASPath(item)
		if matchASPath(asPath, f.pattern) {
			f.count++
			return item, true
		}
	}
}

func (f *pathFilter) getASPath(item RouteItem) []uint32 {
	return extractASPathFromItem(item)
}

// extractASPathFromItem extracts the AS path from a RouteItem as []uint32.
// For InEntry (adj-rib-in): reads from pool storage via formatASPath.
// For OutRoute (adj-rib-out): reads the ASPath field directly.
func extractASPathFromItem(item RouteItem) []uint32 {
	if item.OutRoute != nil {
		return item.OutRoute.ASPath
	}
	if item.HasInEntry && item.InEntry.HasASPath() {
		if data, err := pool.ASPath.Get(item.InEntry.ASPath); err == nil {
			return formatASPath(data)
		}
	}
	return nil
}

func (f *pathFilter) Meta() PipelineMeta {
	return PipelineMeta{Count: f.count}
}

// familyFilter filters routes by address family.
type familyFilter struct {
	upstream pipelineIterator
	family   family.Family
	match    string // original pattern for unregistered/fallback matching
	count    int
}

func newFamilyFilter(upstream pipelineIterator, familyPattern string) *familyFilter {
	f, _ := family.LookupFamily(familyPattern)
	return &familyFilter{upstream: upstream, family: f, match: familyPattern}
}

func (f *familyFilter) Next() (RouteItem, bool) {
	for {
		item, ok := f.upstream.Next()
		if !ok {
			return RouteItem{}, false
		}
		if item.Family == f.family || item.Family.String() == f.match {
			f.count++
			return item, true
		}
	}
}

func (f *familyFilter) Meta() PipelineMeta {
	return PipelineMeta{Count: f.count}
}

// prefixFilter filters routes by prefix string match.
type prefixFilter struct {
	upstream pipelineIterator
	pattern  string
	count    int
}

func newPrefixFilter(upstream pipelineIterator, pattern string) *prefixFilter {
	return &prefixFilter{upstream: upstream, pattern: pattern}
}

func (f *prefixFilter) Next() (RouteItem, bool) {
	for {
		item, ok := f.upstream.Next()
		if !ok {
			return RouteItem{}, false
		}
		if strings.HasPrefix(item.Prefix, f.pattern) {
			f.count++
			return item, true
		}
	}
}

func (f *prefixFilter) Meta() PipelineMeta {
	return PipelineMeta{Count: f.count}
}

// communityFilter filters routes containing a specific community.
type communityFilter struct {
	upstream  pipelineIterator
	community attribute.Community
	count     int
}

func newCommunityFilter(upstream pipelineIterator, community attribute.Community) *communityFilter {
	return &communityFilter{upstream: upstream, community: community}
}

func (f *communityFilter) Next() (RouteItem, bool) {
	for {
		item, ok := f.upstream.Next()
		if !ok {
			return RouteItem{}, false
		}
		if f.hasCommunity(item) {
			f.count++
			return item, true
		}
	}
}

func (f *communityFilter) hasCommunity(item RouteItem) bool {
	if item.OutRoute != nil {
		return slices.Contains(item.OutRoute.Communities, f.community)
	}
	if item.HasInEntry {
		ib := item.InEntry.GetBundle()
		if ib.HasCommunities() {
			if data, err := pool.Communities.Get(ib.Communities); err == nil {
				return poolContainsCommunity(data, f.community)
			}
		}
	}
	return false
}

func poolContainsCommunity(data []byte, target attribute.Community) bool {
	t := uint32(target)
	for i := 0; i+4 <= len(data); i += 4 {
		v := uint32(data[i])<<24 | uint32(data[i+1])<<16 | uint32(data[i+2])<<8 | uint32(data[i+3])
		if v == t {
			return true
		}
	}
	return false
}

func (f *communityFilter) Meta() PipelineMeta {
	return PipelineMeta{Count: f.count}
}

// rowEncoder writes the row a reader answers for one item, in the JSON the
// answer carries it in: showRowJSON for `show bgp rib` and `show bgp rib
// protocol`, bestRowJSON for `show bgp rib best`. It reads the item's pool
// entry, so it MUST run while that entry is retained, which holds inside the
// pull that produced the item (inboundSource, bestSource.Next).
type rowEncoder func(item RouteItem) ([]byte, error)

// matchFilter keeps the routes whose row holds a text.
//
// It overrides the generic `| match`, and an override keeps the generic's
// meaning (docs/architecture/api/commands.md, "Design decisions"). The
// generic keeps a row when the values that row shows hold the text, so this
// filter asks the generic's own predicate (command.RowHoldsText) about the
// row its reader answers for the route. It reads no route attribute of its
// own: a second list of the fields to search is a second definition of
// match, and it drifted from the row three times (the direction, the flags
// and facts beside an attribute, a text spanning two values).
// TestRIBOverridesKeepGenericMeaning and TestRIBBestOverridesKeepGenericMeaning
// compare it with the generic over the same rows.
//
// COST. Every route the walk reaches is written as its row and that row is
// decoded once, where the fields used to be compared in place. That is the
// per-row cost the same command pays to answer the route with no match at
// all (showRows, bestPathRows) plus one decode, so a match never costs more
// than a small multiple of the unfiltered answer it narrows. A kept route is
// written a second time by the reader. The walk stays lazy: `| match x |
// first 10` still stops at the tenth kept route.
type matchFilter struct {
	upstream pipelineIterator
	pattern  string
	row      rowEncoder
	count    int
}

// newMatchFilter builds the match stage over the rows row writes. row MUST be
// the encoder of the reader the stage runs for: a stage that searched another
// reader's row would keep routes by values its answer never shows.
func newMatchFilter(upstream pipelineIterator, pattern string, row rowEncoder) *matchFilter {
	if row == nil {
		panic("BUG: match stage built with no row to search")
	}
	return &matchFilter{upstream: upstream, pattern: strings.ToLower(pattern), row: row}
}

func (f *matchFilter) Next() (RouteItem, bool) {
	for {
		item, ok := f.upstream.Next()
		if !ok {
			return RouteItem{}, false
		}
		if f.matches(item) {
			f.count++
			return item, true
		}
	}
}

// matches reports whether the row the reader answers for item holds the text.
//
// A row that cannot be written has no answer to that question, and the route
// is KEPT, never dropped as if its row did not hold the text: the reader
// downstream writes the same row, fails the same way, and reports the route
// as a rejected row the operator sees (showRows, bestRowWriter.record).
// Reporting it here as well would report one fault twice.
// A terminal that writes no row counts it.
//
// A row that was written and does not read back is a Ze defect alone: the
// encoder writes valid JSON whatever bytes a peer sent, so no input reaches
// that branch.
func (f *matchFilter) matches(item RouteItem) bool {
	row, err := f.row(item)
	if err != nil {
		return true
	}
	holds, err := command.RowHoldsText(row, f.pattern)
	if err != nil {
		panic("BUG: a route row the RIB encoded is not one JSON document: " + err.Error())
	}
	return holds
}

func (f *matchFilter) Meta() PipelineMeta {
	return PipelineMeta{Count: f.count}
}

type firstFilter struct {
	upstream pipelineIterator
	limit    int
	seen     int
}

func newFirstFilter(upstream pipelineIterator, arg string) *firstFilter {
	n, _ := strconv.Atoi(arg)
	if n <= 0 {
		n = 1
	}
	return &firstFilter{upstream: upstream, limit: n}
}

func (f *firstFilter) Next() (RouteItem, bool) {
	if f.seen >= f.limit {
		return RouteItem{}, false
	}
	item, ok := f.upstream.Next()
	if !ok {
		return RouteItem{}, false
	}
	f.seen++
	return item, true
}

func (f *firstFilter) Meta() PipelineMeta {
	return PipelineMeta{Count: f.seen}
}

// lastFilterInitialCap bounds the initial buffer allocation for `last N` so a
// huge user-supplied N does not preallocate gigabytes up front. The buffer
// grows lazily via append (capped by the actual item count), so peak memory is
// min(N, items received), never N alone. See I3 / spec-rib-show-bounded-dump.
const lastFilterInitialCap = 1024

type lastFilter struct {
	upstream pipelineIterator
	limit    int
	buf      []RouteItem // ring buffer; len grows lazily to at most limit
	head     int         // index of the oldest element once the ring is full
	full     bool        // true once buf reached limit and started overwriting
	drained  bool
	idx      int // emission cursor over the drained items
}

func newLastFilter(upstream pipelineIterator, arg string) *lastFilter {
	// parsePipelineOperations validates N (positive integer) before construction; the
	// clamp is a defensive fallback for any direct caller.
	n, _ := strconv.Atoi(arg)
	if n <= 0 {
		n = 1
	}
	return &lastFilter{upstream: upstream, limit: n}
}

func (f *lastFilter) Next() (RouteItem, bool) {
	if !f.drained {
		f.drain()
	}
	if f.idx >= len(f.buf) {
		return RouteItem{}, false
	}
	// Emit oldest-first. When the ring wrapped, the oldest item is at head.
	pos := f.idx
	if f.full {
		pos = (f.head + f.idx) % f.limit
	}
	f.idx++
	return f.buf[pos], true
}

func (f *lastFilter) drain() {
	f.drained = true
	initCap := min(f.limit, lastFilterInitialCap)
	f.buf = make([]RouteItem, 0, initCap)
	for {
		item, ok := f.upstream.Next()
		if !ok {
			break
		}
		item = f.keep(item)
		if len(f.buf) < f.limit {
			// Still filling: append grows the buffer lazily, bounded by limit.
			f.buf = append(f.buf, item)
		} else {
			// Full: the oldest element leaves the ring, so its reference goes
			// back before it is overwritten.
			f.drop(f.buf[f.head])
			f.buf[f.head] = item
			f.head = (f.head + 1) % f.limit
			f.full = true
		}
	}
}

// keep takes this filter's own reference to item's pool entry, so the entry
// survives the next pull from the source. An entry the RIB has already released
// cannot be referenced, and the item then carries the prefix and its peer with
// no attributes, which is the same answer a route withdrawn mid-walk produces
// (bestSource.Next).
func (f *lastFilter) keep(item RouteItem) RouteItem {
	if !item.HasInEntry {
		return item
	}
	if err := item.InEntry.AddRef(); err != nil {
		item.HasInEntry = false
		item.InEntry = storage.RouteEntry{}
	}
	return item
}

// drop gives back the reference keep took, for an item leaving the ring.
func (f *lastFilter) drop(item RouteItem) {
	if !item.HasInEntry {
		return
	}
	item.InEntry.Release()
}

// release gives back every reference this filter still holds. It MUST be called
// by the stage owner on every way out of the walk, and it is safe to
// call more than once and safe to call before anything was pulled.
func (f *lastFilter) release() {
	for i := range f.buf {
		f.drop(f.buf[i])
	}
	f.buf = nil
}

func (f *lastFilter) Meta() PipelineMeta {
	if !f.drained {
		f.drain()
	}
	return PipelineMeta{Count: len(f.buf)}
}

// --- Terminal stages ---

// countTerminal drains the upstream and records count in metadata.
// It never yields items.
type countTerminal struct {
	upstream pipelineIterator
	meta     PipelineMeta
	drained  bool
}

func newCountTerminal(upstream pipelineIterator) *countTerminal {
	return &countTerminal{upstream: upstream}
}

func (ct *countTerminal) Next() (RouteItem, bool) {
	if !ct.drained {
		ct.drain()
	}
	return RouteItem{}, false
}

func (ct *countTerminal) drain() {
	ct.drained = true
	count := 0
	for {
		if _, ok := ct.upstream.Next(); !ok {
			break
		}
		count++
	}
	ct.meta.Count = count
}

func (ct *countTerminal) Meta() PipelineMeta {
	if !ct.drained {
		ct.drain()
	}
	return ct.meta
}

// histogramTerminal drains the upstream and counts routes by family and prefix length.
type histogramTerminal struct {
	upstream pipelineIterator
	meta     PipelineMeta
	drained  bool
}

func newHistogramTerminal(upstream pipelineIterator) *histogramTerminal {
	return &histogramTerminal{upstream: upstream}
}

func (h *histogramTerminal) Next() (RouteItem, bool) {
	if !h.drained {
		h.drain()
	}
	return RouteItem{}, false
}

func (h *histogramTerminal) drain() {
	h.drained = true

	// family -> prefix-length -> count
	histogram := make(map[string]map[string]int)
	count := 0

	for {
		item, ok := h.upstream.Next()
		if !ok {
			break
		}
		count++

		prefixLen := extractPrefixLength(item.Prefix)
		fam := item.Family.String()
		if item.Family == (family.Family{}) {
			fam = "unknown"
		}

		byLen, exists := histogram[fam]
		if !exists {
			byLen = make(map[string]int)
			histogram[fam] = byLen
		}
		byLen[prefixLen]++
	}

	h.meta.Count = count
	data, _ := json.Marshal(map[string]any{"histogram": histogram, jsonKeyCount: count})
	h.meta.JSON = string(data)
}

func (h *histogramTerminal) Meta() PipelineMeta {
	if !h.drained {
		h.drain()
	}
	return h.meta
}

// extractPrefixLength returns the "/N" suffix from a prefix string like "10.0.0.0/24".
func extractPrefixLength(prefix string) string {
	_, length, found := strings.CutLast(prefix, "/")
	if !found {
		return "unknown"
	}
	return length
}

// routesDocument drains the upstream into one document, the rows under
// "routes", and records the count beside it. It is not a stage: no operation
// names it. `show bgp rib protocol` answers it for the whole selection, and it
// holds the rows `show bgp rib` streams, in the same order.
type routesDocument struct {
	upstream pipelineIterator
	meta     PipelineMeta
	drained  bool
}

func newRoutesDocument(upstream pipelineIterator) *routesDocument {
	return &routesDocument{upstream: upstream}
}

func (jt *routesDocument) Next() (RouteItem, bool) {
	if !jt.drained {
		jt.drain()
	}
	return RouteItem{}, false
}

func (jt *routesDocument) drain() {
	jt.drained = true

	rows := make([]map[string]any, 0)
	count := 0
	for {
		item, ok := jt.upstream.Next()
		if !ok {
			break
		}
		count++

		rows = append(rows, showRow(item))
	}

	jt.meta.Count = count

	// The rows are NOT re-sorted here. They arrive in the sources' own order,
	// which is deterministic because each source sorts its PEER LIST at
	// construction, and that is the same order the streaming path yields. A
	// sort here would give the two route answers two orderings, and the
	// streaming path cannot match it: sorting a stream means holding every
	// row, which is the thing streaming avoids.

	data, _ := json.Marshal(map[string]any{"routes": rows})
	jt.meta.JSON = string(data)
}

// Row fields that say which peer a route belongs to and which way it went.
// They are FIELDS rather than levels of an envelope, which is what lets a
// filter select on them: `show bgp rib | peer 10.0.0.1 | direction in` cannot
// be expressed against an object keyed by direction and then by peer.
const (
	rowKeyPeer      = "peer"
	rowKeyDirection = "direction"
	rowKeyFamily    = "family"
	rowKeyPrefix    = "prefix"
)

func (jt *routesDocument) Meta() PipelineMeta {
	if !jt.drained {
		jt.drain()
	}
	return jt.meta
}

// showRow is the row `show bgp rib` and `show bgp rib protocol` answer for
// item: the route's own fields (serializeRouteItem) with its peer and its
// direction. The streamed walk (showRows), the whole document (routesDocument)
// and the match stage (showRowJSON) all read it, so what `| match` searches
// is what the answer shows.
func showRow(item RouteItem) map[string]any {
	row := serializeRouteItem(item)
	row[rowKeyPeer] = item.Peer
	if item.Origin != nil {
		row[rowKeyDirection] = "local"
		row["origin-peer-owner"] = item.Origin.PeerOwner
		row["origin-receipt"] = item.Origin.Receipt
		row["origin-source"] = item.Origin.Source
	} else {
		row[rowKeyDirection] = item.Direction.String()
	}
	return row
}

// showRowJSON is the rowEncoder of `show bgp rib` and `show bgp rib protocol`.
func showRowJSON(item RouteItem) ([]byte, error) {
	return json.Marshal(showRow(item))
}

// serializeRouteItem converts a RouteItem to a JSON-serializable map.
func serializeRouteItem(item RouteItem) map[string]any {
	routeMap := map[string]any{
		rowKeyFamily: item.Family,
		rowKeyPrefix: item.Prefix,
	}

	if item.HasInEntry {
		enrichRouteMapFromEntry(routeMap, item.InEntry)
		if item.addPath {
			routeMap["path-id"] = item.pathID
			routeMap["add-path"] = true
		}
		writeBestFact(routeMap, item.Best)
		writeNextHopIneligible(routeMap, item.nextHopUnresolvable)
		writeSRv6SIDIneligible(routeMap, item.srv6SIDUnresolvable)
		writeRouteAge(routeMap, item.InEntry.ChangedAt, item.readAt)
	} else if item.OutRoute != nil {
		if item.OutRoute.NextHop != "" {
			routeMap["next-hop"] = item.OutRoute.NextHop
		}
		if item.OutRoute.AddPath {
			routeMap["path-id"] = item.OutRoute.PathID
		}
		if item.OutRoute.AddPath {
			routeMap["add-path"] = true
		}
		if item.OutRoute.RawNLRI != "" {
			routeMap["raw-nlri"] = item.OutRoute.RawNLRI
		}
		enrichRouteMapFromRoute(routeMap, item.OutRoute)
	}

	return routeMap
}

// --- Pipeline builder ---

// Scope keywords for rib show.
const (
	scopeSent         = "sent"
	scopeReceived     = "received"
	scopeSentReceived = "sent-received"
	scopeCandidates   = "candidates"
)

// Pipeline stage keywords: the vocabulary an operator types after a pipe.
// apply(), filterKeywords and terminalKeywords each transcribe this set, and
// parseBestPipelineOperations (rib_pipeline_best.go) reads the same two maps, so the
// spelling lives here once and the tables cannot drift apart. A keyword that
// names a route field uses that field's row key above, because the filter
// selects on the field the output is keyed by.
const (
	// filterLimit is the keyed narrowing operation (`| limit peer <selector>`).
	filterLimit = "limit"
	// filterPath is the pipeline keyword for AS-path filtering.
	filterPath          = "path"
	filterASPath        = "aspath"
	filterRegexp        = "regexp"
	filterCIDROnly      = "cidr-only"
	filterCommunity     = "community"
	filterCommunityList = "community-list"
	filterASPathList    = "as-path-list"
	filterMatch         = "match"
	filterFirst         = "first"
	filterLast          = "last"

	// filterCovering selects the received routes whose prefix contains one
	// address. It is a source selector like `peer`, not a stage: the walk reads
	// it (receivedWalk, rib_pipeline_covering.go), so apply() and filterKeywords
	// do not carry it.
	filterCovering = "covering"

	// filterExact selects the received routes of one prefix, read from the
	// trie by the prefix itself. It is a source selector for the reason
	// filterCovering states. `prefix` stays the text filter: it keeps any row
	// whose prefix text starts with its value, longer prefixes included.
	filterExact = "exact"

	terminalCount     = "count"
	terminalHistogram = "histogram"
	terminalGraph     = "graph"
	terminalDetail    = "detail"
	terminalTotals    = "totals"
)

// showPipeline builds and executes a pipeline from the operations the engine
// declared for the line: an optional scope, filter stages and a terminal
// (parsePipelineOperations). Called by handleCommand for "show bgp rib".
// Holds r.peerMu.RLock for source construction alone (newShowSource); each
// source takes it again per peer inside Next, so no lock is held while a row
// is serialized, which is what lets markBestFacts take a bestPrev shard lock.
// The whole answer is built and returned, so nothing is written to a transport
// while a lock is held (AC-5 of spec-record-answers-3-zero-alloc).
//
// The read lock covers the peer-keyed maps and the adj-rib-out entries
// handleSent writes under peerMu.Lock. It does NOT cover an adj-rib-in entry's
// pool handles, which PeerRIB.Remove releases under PeerRIB's own lock alone:
// see inboundSource and plan/journal/false-synchronization-claim.md. A converted
// walk covers those with a reference instead (bestSource.Next,
// rib_pipeline_best.go), and this one is not converted.
func (r *RIBManager) showPipeline(selector string, operations []sdk.PipeOperation) any {
	scope, pipeSelector, walk, stages, errMsg := parsePipelineOperations(operations)
	if errMsg != "" {
		return refusePipeline(errMsg, "show bgp rib | count")
	}
	// A covering or exact walk reads the received routes' tries, so a scope
	// that holds sent routes refuses it rather than answering half the scope.
	switch held := walk.(type) {
	case coveringRead:
		if scope != scopeReceived && scope != scopeCandidates {
			return refuseCoveringScope(held.address)
		}
	case exactRead:
		if scope != scopeReceived && scope != scopeCandidates {
			return refuseExactScope(held.prefix)
		}
	case wholeTableRead:
	}
	if pipeSelector != "" {
		selector = pipeSelector
	}
	if err := r.bindInspectionPolicies(scope, stages); err != nil {
		return pipelineRefusal{reason: err}
	}

	// A walk with no terminal STREAMS: it answers a row generator and the
	// daemon never holds the whole table as one document
	// (spec-record-answers-3-zero-alloc AC-4).
	if !hasTerminal(stages) {
		return sdk.Records{Key: showRowsEnvelopeKey, Rows: r.showRows(selector, scope, walk, stages)}
	}

	// A terminal builds its whole answer here, so nothing is written to a
	// transport while this runs and the sources may be drained in one go.
	source, release := r.newShowSource(selector, scope, walk, stages[len(stages)-1].kind == terminalTotals)
	defer release()

	// Apply filter stages
	current := source
	var inspection inspectionRun
	defer inspection.release()
	for _, stage := range stages {
		var answer any
		switch stage.kind {
		case terminalTotals:
			answer = countRouteDestinations(current)
		case terminalDetail:
			answer = r.routeDetail(current, scope, stage.arg, walk)
		default:
			current = inspection.apply(stage, current)
			continue
		}
		if inspection.err != nil {
			return pipelineRefusal{reason: inspection.err}
		}
		return answer
	}

	// Execute terminal — drain it and return metadata
	meta := current.Meta()
	if inspection.err != nil {
		return pipelineRefusal{reason: inspection.err}
	}
	if meta.Refusal != nil {
		return pipelineRefusal{reason: meta.Refusal}
	}
	if meta.JSON != "" {
		return json.RawMessage(meta.JSON)
	}

	// count terminal
	return map[string]any{jsonKeyCount: meta.Count}
}

// showRowsEnvelopeKey names the list `show bgp rib` answers with. One envelope,
// one row per route: the rows carry `peer` and `direction` as fields.
const showRowsEnvelopeKey = "routes"

// newShowSource builds the source for a scope and reports the release it owes.
//
// peerMu is held for CONSTRUCTION alone. Every source reads the peer-keyed maps
// to build its peer list, and each one takes peerMu again for itself when it
// materializes a peer inside Next. Holding it across the drain as well would
// nest a reader inside a reader, which deadlocks the moment a writer queues
// between them: Go's RWMutex makes a later RLock wait behind a waiting writer.
//
// walk selects which received routes the received scope reads. showPipeline
// refuses a covering or exact walk on the other two scopes before it gets here, which
// is why only the received case passes it on.
func (r *RIBManager) newShowSource(selector, scope string, walk receivedWalk, countDestinations bool) (pipelineIterator, func()) {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()

	switch scope {
	case scopeCandidates:
		src := newCandidateTableSource(r, selector, walk)
		src.inbound.countDestinations = countDestinations
		return src, src.inbound.release
	case scopeReceived:
		src := newInboundSource(r, selector, walk)
		src.countDestinations = countDestinations
		return src, src.release
	case scopeSent:
		return newOutboundSource(r, selector), func() {}
	default:
		src := newCombinedSource(r, selector)
		src.inbound.countDestinations = countDestinations
		return src, src.release
	}
}

// showRows answers the rows of `show bgp rib` one at a time.
//
// No lock is held across a yield. peerMu covers source construction and each
// per-peer materialization inside Next, and the inbound halves hold a pool
// REFERENCE for the rows they have buffered, because PeerRIB.Remove releases an
// entry's handles under the PeerRIB lock alone and a released slot is
// re-interned in a release build.
func (r *RIBManager) showRows(selector, scope string, walk receivedWalk, stages []pipelineStage) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		source, release := r.newShowSource(selector, scope, walk, false)
		defer release()

		current := source
		var inspection inspectionRun
		defer inspection.release()
		for _, stage := range stages {
			current = inspection.apply(stage, current)
		}

		for {
			item, ok := current.Next()
			if !ok {
				if inspection.err != nil {
					var fault textbuf.Buffer
					fault.Str(`{"message":`).Quoted(inspection.err.Error()).Byte('}')
					yield(rpc.RowRecord{Fault: rpc.RawRow(fault.String())})
				}
				return
			}
			encoded, err := showRowJSON(item)
			if err != nil {
				// The walk continues: one row that cannot be encoded is a fault
				// about that row, not a reason to stop answering the rest.
				var tb textbuf.Buffer
				tb.Str(`{"message":"route row could not be encoded","peer":`).
					Quoted(item.Peer).
					Str(`,"prefix":`).
					Quoted(item.Prefix).
					Byte('}')
				if !yield(rpc.RowRecord{Fault: rpc.RawRow(tb.String())}) {
					return
				}
				continue
			}
			if !yield(rpc.RowRecord{Item: rpc.RawRow(string(encoded))}) {
				return
			}
		}
	}
}

// pipelineStage represents a parsed pipeline stage (filter or terminal).
type pipelineStage struct {
	kind        string
	arg         string
	terminal    bool
	pattern     *regexp.Regexp
	community   attribute.Community
	policyMatch *policy.Match[policychain.MatchRoute]
	// row writes the row the stage's reader answers for a route, which is
	// what a match stage searches (matchFilter). Each parser sets it on the
	// filter stages it builds: parsePipelineOperations to showRowJSON,
	// parseBestPipelineOperations to bestRowJSON. No other stage reads it.
	row rowEncoder
}

func (s pipelineStage) apply(upstream pipelineIterator) pipelineIterator {
	switch s.kind {
	case filterPath, filterASPath:
		return newPathFilter(upstream, s.arg)
	case filterRegexp:
		return &routePredicateFilter{upstream: upstream, matches: asPathRegexpMatch(s.pattern)}
	case filterCIDROnly:
		return &routePredicateFilter{upstream: upstream, matches: hasNonClassfulMask}
	case rowKeyPrefix:
		return newPrefixFilter(upstream, s.arg)
	case filterCommunity:
		return newCommunityFilter(upstream, s.community)
	case rowKeyFamily:
		return newFamilyFilter(upstream, s.arg)
	case filterMatch:
		return newMatchFilter(upstream, s.arg, s.row)
	case filterFirst:
		return newFirstFilter(upstream, s.arg)
	case filterLast:
		return newLastFilter(upstream, s.arg)
	case terminalCount:
		return newCountTerminal(upstream)
	case terminalHistogram:
		return newHistogramTerminal(upstream)
	case terminalGraph:
		return newGraphTerminal(upstream)
	}
	// parsePipelineOperations validates all keywords before reaching here,
	// so this is unreachable in normal operation.
	return upstream
}

// isPathStage reports whether keyword builds a pathFilter, under either of
// its two spellings. apply() builds the filter for both, so the parsers
// validate the value of both: a spelling left unvalidated would accept a
// pattern the matcher refuses, and answer no route.
func isPathStage(keyword string) bool {
	return keyword == filterPath || keyword == filterASPath
}

// filterKeywords are pipeline stage keywords that require a value argument.
var filterKeywords = map[string]bool{
	filterPath:      true,
	filterASPath:    true,
	filterRegexp:    true,
	rowKeyPrefix:    true,
	filterCommunity: true,
	rowKeyFamily:    true,
	filterMatch:     true,
	filterFirst:     true,
	filterLast:      true,
}

// terminalKeywords are pipeline terminal keywords that take no value. The
// `json` word the RIB once took here is gone: `| json` is the engine's format,
// applied to the bare answer, which holds the same routes (D-7).
var terminalKeywords = map[string]bool{
	terminalCount:     true,
	terminalHistogram: true,
	terminalGraph:     true,
}

// scopeKeywords are the scope operations: at most one per line, taken at any
// position before the terminal (parsePipelineOperations).
// TestRIBScopeKeywordsMatchTheDeclaredOperations compares these keys with the
// pipe filters registered for the RIB commands.
var scopeKeywords = map[string]string{
	"advertised":    scopeSent,
	"sent":          scopeSent,
	"received":      scopeReceived,
	"sent-received": scopeSentReceived,
	"candidates":    scopeCandidates,
}

// parsePipelineOperations reads the operations the engine declared for the
// line into scope, selector, received walk and ordered stage list.
// Returns (scope, peerSelector, walk, stages, errorMessage).
//
// The engine hands the declared list in chain order, each operation's name
// and its decoded argument words (sdk.PipeOperation, from the partition in
// internal/component/command). Nothing here reads a command argument: a
// selection word typed on the path is refused by the engine's argument
// validator before the command reaches this plugin
// (command.RefusePipeOperationWords).
//
// A scope (received, advertised, sent, sent-received) is taken at any
// position before the terminal, and a second scope is refused naming both.
// Filters must precede the terminal, and at most one terminal is allowed.
//
// `covering <address>` and `exact <prefix>` are read into the walk, the way
// `peer` is read into the selector, and the value is parsed here once rather
// than per row. The walk answers every received route unless one of them was
// given; both in one command is refused (walkConflictRefusal). Whether the
// scope can take such a walk is the caller's to judge: `show bgp rib` refuses
// it on sent routes, and `show bgp rib protocol` has received routes only.
func parsePipelineOperations(operations []sdk.PipeOperation) (string, string, receivedWalk, []pipelineStage, string) {
	scope := scopeSentReceived
	selector := ""
	var walk receivedWalk = wholeTableRead{}
	var stages []pipelineStage
	inspection := false

	sawTerminal := false
	scopeName := ""

	for _, operation := range operations {
		keyword := operation.Name
		if named, isScope := scopeKeywords[keyword]; isScope {
			if problem := operationTakesNoValue(operation); problem != "" {
				return "", "", nil, nil, problem
			}
			if sawTerminal {
				var tb textbuf.Buffer
				return "", "", nil, nil, tb.Str("filter after terminal: ").Str(keyword).String()
			}
			if scopeName != "" {
				var tb textbuf.Buffer
				return "", "", nil, nil, tb.Str("multiple route direction filters: ").Str(scopeName).Str(" and ").Str(keyword).String()
			}
			scope = named
			scopeName = keyword
			continue
		}

		if isShowTerminal(keyword) {
			if problem := operationTakesNoValue(operation); problem != "" {
				return "", "", nil, nil, problem
			}
			if sawTerminal {
				return "", "", nil, nil, "multiple terminals not allowed"
			}
			sawTerminal = true
			stages = append(stages, pipelineStage{kind: keyword, terminal: true})
			continue
		}

		if !isShowFilter(keyword) && keyword != filterCIDROnly {
			var tb textbuf.Buffer
			return "", "", nil, nil, tb.Str("unknown keyword: ").Str(keyword).String()
		}
		if sawTerminal {
			var tb textbuf.Buffer
			return "", "", nil, nil, tb.Str("filter after terminal: ").Str(keyword).String()
		}

		switch keyword {
		case filterCommunityList, filterASPathList:
			value, problem := operationValue(operation, keyword+" requires a list name")
			if problem != "" {
				return "", "", nil, nil, problem
			}
			inspection = true
			stages = append(stages, pipelineStage{kind: keyword, arg: value})
		case terminalDetail:
			if _, whole := walk.(wholeTableRead); !whole {
				return "", "", nil, nil, "detail takes its own prefix or address; remove exact or covering"
			}
			value, problem := operationValue(operation, "detail requires a prefix or IP address")
			if problem != "" {
				return "", "", nil, nil, problem
			}
			walk, problem = parseDetailWalk(value)
			if problem != "" {
				return "", "", nil, nil, problem
			}
			if scopeName == "" {
				scope = scopeCandidates
			}
			stages = append(stages, pipelineStage{kind: keyword, arg: value, terminal: true})
			sawTerminal = true
		case filterLimit:
			if selector != "" {
				return "", "", nil, nil, "duplicate peer filter"
			}
			value, problem := parseLimitPeerOperation(operation)
			if problem != "" {
				return "", "", nil, nil, problem
			}
			selector = value
		case filterCovering:
			if _, held := walk.(coveringRead); held {
				return "", "", nil, nil, "duplicate covering filter: one address per lookup"
			}
			value, problem := operationValue(operation, "covering requires a value: an IP address such as 192.0.2.1")
			if problem != "" {
				return "", "", nil, nil, problem
			}
			addr, errMsg := parseCoveringAddress(value)
			if errMsg != "" {
				return "", "", nil, nil, errMsg
			}
			if held, isExact := walk.(exactRead); isExact {
				return "", "", nil, nil, walkConflictRefusal(addr, held.prefix)
			}
			walk = coveringRead{address: addr}
		case filterExact:
			if _, held := walk.(exactRead); held {
				return "", "", nil, nil, "duplicate exact filter: one prefix per lookup"
			}
			value, problem := operationValue(operation, "exact requires a value: a prefix with its mask such as 10.0.0.0/8")
			if problem != "" {
				return "", "", nil, nil, problem
			}
			pfx, errMsg := parseExactPrefix(value)
			if errMsg != "" {
				return "", "", nil, nil, errMsg
			}
			if held, isCovering := walk.(coveringRead); isCovering {
				return "", "", nil, nil, walkConflictRefusal(held.address, pfx)
			}
			walk = exactRead{prefix: pfx}
		default:
			stage, problem := filterStage(operation)
			if problem != "" {
				return "", "", nil, nil, problem
			}
			// `show bgp rib` and `show bgp rib protocol` answer the rows
			// showRow writes (showRows, routesDocument).
			stage.row = showRowJSON
			stages = append(stages, stage)
		}
	}

	if inspection && scopeName == "" {
		scope = scopeCandidates
	}
	return scope, selector, walk, stages, ""
}

// isShowTerminal reports whether keyword is a value-free terminal operation of
// `show bgp rib`.
func isShowTerminal(keyword string) bool {
	if keyword == terminalTotals {
		return true
	}
	return terminalKeywords[keyword]
}

// isShowFilter reports whether keyword is a filter or a source selector of
// `show bgp rib`: a word that takes a value and precedes the terminal.
func isShowFilter(keyword string) bool {
	switch keyword {
	case filterLimit, filterCovering, filterExact, terminalDetail:
		return true
	}
	if isInspectionPolicy(keyword) {
		return true
	}
	return filterKeywords[keyword]
}

// parseLimitPeerOperation reads a keyed `limit peer <selector>` pipe operation.
// Both parsePipelineOperations and parseBestPipelineOperations call it so
// `show bgp rib`, `show bgp peer rib`, `show bgp rib protocol`, and
// `show bgp rib best` enforce one contract for `| limit`.
func parseLimitPeerOperation(operation sdk.PipeOperation) (string, string) {
	if len(operation.Args) < 2 {
		return "", "limit requires a key and value, as in | limit peer <selector>"
	}
	if len(operation.Args) > 2 {
		var tb textbuf.Buffer
		return "", tb.Str(`limit takes a key and one value: quote a value that holds a space, as in | limit peer "`).
			Str(strings.Join(operation.Args[1:], " ")).Str(`"`).String()
	}
	if !strings.EqualFold(operation.Args[0], rowKeyPeer) {
		var tb textbuf.Buffer
		return "", tb.Str("limit accepts only key peer, not ").Str(operation.Args[0]).String()
	}
	if operation.Args[1] == "" {
		return "", "limit peer requires a value"
	}
	return operation.Args[1], ""
}

// filterStage builds the stage of one value-taking filter operation, after
// validating its value. Both parsers call it, so `show bgp rib` and
// `show bgp rib best` refuse the same values the same way.
//
// first and last take a positive count. The engine validated the count kind
// when it took the operation (command.ArgCount), and this check holds the
// same contract for a caller that reaches the plugin by another route: a
// non-numeric or non-positive N is refused rather than clamped, and N is
// never preallocated.
func filterStage(operation sdk.PipeOperation) (pipelineStage, string) {
	keyword := operation.Name
	if keyword == filterCIDROnly {
		return pipelineStage{kind: keyword}, operationTakesNoValue(operation)
	}
	var missing textbuf.Buffer
	value, problem := operationValue(operation, missing.Str(keyword).Str(" requires a value").String())
	if problem != "" {
		return pipelineStage{}, problem
	}
	if isPathStage(keyword) {
		if errMsg := validatePathPattern(value); errMsg != "" {
			return pipelineStage{}, errMsg
		}
	}
	if keyword == filterFirst || keyword == filterLast {
		if n, err := strconv.Atoi(value); err != nil || n <= 0 {
			var tb textbuf.Buffer
			return pipelineStage{}, tb.Str(keyword).Str(" requires a positive number").String()
		}
	}
	stage := pipelineStage{kind: keyword, arg: value}
	switch keyword {
	case filterRegexp:
		pattern, err := compileASPathRegexp(value)
		if err != nil {
			return pipelineStage{}, err.Error()
		}
		stage.pattern = pattern
	case filterCommunity:
		community, err := attribute.ParseCommunity(value)
		if err != nil {
			return pipelineStage{}, err.Error()
		}
		stage.community = attribute.Community(community)
	}
	return stage, ""
}

// operationValue answers the one value a filter operation carries, or the
// refusal: missing when the operation holds no argument word, and a
// one-value refusal when it holds more than one.
//
// `match` is the exception. It overrides the generic `| match`, which reads
// every word after its name as one text, so its words are joined with one
// space and the override keeps the generic's meaning.
func operationValue(operation sdk.PipeOperation, missing string) (string, string) {
	if len(operation.Args) == 0 {
		return "", missing
	}
	if operation.Name == filterMatch {
		return strings.Join(operation.Args, " "), ""
	}
	if len(operation.Args) == 1 {
		return operation.Args[0], ""
	}
	var tb textbuf.Buffer
	return "", tb.Str(operation.Name).Str(" takes one value: quote a value that holds a space, as in | ").
		Str(operation.Name).Str(` "`).Str(strings.Join(operation.Args, " ")).Str(`"`).String()
}

// operationTakesNoValue refuses an argument word on an operation that takes
// none: a scope or a terminal.
func operationTakesNoValue(operation sdk.PipeOperation) string {
	if len(operation.Args) == 0 {
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str(operation.Name).Str(" takes no value, and was given ").Str(operation.Args[0]).String()
}

// hasTerminal returns true if any stage is a terminal.
func hasTerminal(stages []pipelineStage) bool {
	for _, s := range stages {
		if s.terminal {
			return true
		}
	}
	return false
}
