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

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/aspathmatch"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/attrmatch"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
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

	// Best says whether this received path is the one the election recorded
	// as the prefix's winner. A source sets it after its walk, with no lock
	// held (markBestFacts); a row it is unknown for carries no `best` member.
	Best bestFact

	// selected is the row's core `selected` key: the path is a member of the
	// selection BGP made (the winner and each multipath sibling) on a
	// received, candidate or best row, selectionUnknown (JSON null) when the
	// route's election could not be recorded or has no route key (C-13), and
	// the Selected fact the Adj-RIB-Out entry recorded on an advertised row.
	// An injected protocol's row is never selected: no decision process of
	// Ze's chose it.
	selected selectionState

	// ecmpPaths is the member count of BGP's equal-cost set the path belongs
	// to, written as the core `ecmp-paths` key when it is at least 2. Zero
	// (and one) mean the path is in no such set, and the row writes null.
	ecmpPaths int

	// hidden is why the decision process does not admit this stored path,
	// written as the core `hidden` and `hidden-reason` keys. The zero value
	// says the path is admitted.
	hidden hiddenReason

	// injected names the protocol that injected the row into a protocol RIB
	// (`bmp`), whose row writes that protocol and `table` null. Empty on
	// BGP's own rows.
	injected string

	// networkInstance, tableName, and tableID identify the owning network
	// instance for BGP's own rows. Zero values default to the default instance
	// (table "default", id 254).
	networkInstance string
	tableName       string
	tableID         uint32

	// route, rawNLRI, pathID and addPath name a received path for markBestFacts
	// and markHiddenFacts: the prefix for CIDR families, or cloned raw wire
	// NLRI bytes for non-CIDR entries carrying OtherAttrs (such as transposed
	// VPN SRv6 Service SIDs).
	route   netip.Prefix
	rawNLRI []byte
	pathID  uint32
	addPath bool
	// storeOwner is the owner of the peer whose table holds the row: the
	// containing observation of a received row, the destination of a sent
	// one, 0 for a protocol RIB's peer. Never source authority.
	storeOwner        uint64
	nativeDestination string // canonical non-CIDR destination for prefix counts

	// readAt is the route clock reading taken when the source read InEntry.
	// The row's age is the time from InEntry.ChangedAt to it (writeRouteAge).
	// A source sets it after its walk (markReadAt); unset, the row writes
	// `age` null. bestSource leaves it unset on purpose: a best row states no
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
// the captured InEntry attribute references, and peerMu does NOT keep those handles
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
// holding attribute references across the yield, and PeerRIB.Remove releases an entry's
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
	r       *RIBManager
	walk    receivedWalk
	peers   []inboundPeerRef
	peerIdx int
	items   []RouteItem
	itemIdx int
	count   int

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
	if _, isLongest := walk.(longestMatchRead); isLongest {
		peerRIBs := make([]*storage.PeerRIB, 0, len(peers))
		for _, ref := range peers {
			peerRIBs = append(peerRIBs, ref.peerRIB)
		}
		walk = resolveLongestMatch(walk, peerRIBs)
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
				if entry.Attributes().HasOtherAttrs() {
					rawNLRI = slices.Clone(nlriBytes)
				}
			}
			var nativeDestination string
			if !storage.IsCIDRFamily(fam) {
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
				networkInstance:   s.r.networkInstance,
				tableName:         s.r.tableName(),
				tableID:           s.r.tableNumber(),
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
		s.r.markHiddenFacts(ref.owner, ref.peerRIB, s.items)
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
	r       *RIBManager
	protoID redistevents.ProtocolID
	// protocol is the registered name of protoID, the `protocol` every row of
	// this source writes (`bmp`). Read once at construction.
	protocol  string
	selectors []string
	walk      receivedWalk
	peers     []string
	peerIdx   int
	items     []RouteItem
	itemIdx   int
	count     int
}

func newProtocolInboundSource(r *RIBManager, protoID redistevents.ProtocolID, selectors []string, walk receivedWalk) *protocolInboundSource {
	var parsed []*selector.Selector
	for _, s := range selectors {
		if s == "" {
			continue
		}
		parsed = append(parsed, selector.ParseDefault(s))
	}
	protoPeers := r.ribInPool[protoID]
	var peers []string
	for peer := range protoPeers {
		if len(parsed) == 0 || matchesAnyPeerKey(parsed, peer) {
			peers = append(peers, peer)
		}
	}
	// Sorted for the reason newInboundSource states: a streamed answer cannot
	// order its rows after the fact.
	slices.Sort(peers)
	if _, isLongest := walk.(longestMatchRead); isLongest {
		peerRIBs := make([]*storage.PeerRIB, 0, len(peers))
		for _, peer := range peers {
			peerRIBs = append(peerRIBs, protoPeers[peer])
		}
		walk = resolveLongestMatch(walk, peerRIBs)
	}
	return &protocolInboundSource{r: r, protoID: protoID, protocol: redistevents.ProtocolName(protoID),
		selectors: selectors, walk: walk, peers: peers}
}

func matchesAnyPeerKey(selectors []*selector.Selector, peerKey string) bool {
	for _, sel := range selectors {
		if sel.MatchesPeerKey(peerKey) {
			return true
		}
	}
	return false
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
			route, pathID, identified := receivedRouteIdentity(fam, nlriBytes, addPath[fam])
			if !identified {
				route = netip.Prefix{}
				if addPath[fam] && len(nlriBytes) >= 4 {
					pathID = binary.BigEndian.Uint32(nlriBytes)
				}
			}
			var nativeDestination string
			if !storage.IsCIDRFamily(fam) {
				var scratch [nlrisplit.PrefixKeyScratchSize]byte
				if key, valid := routeIdentity(fam, nlriBytes, addPath[fam], false, scratch[:]); valid {
					nativeDestination = string(key)
				}
			}
			s.items = append(s.items, RouteItem{
				Peer:              peer,
				Family:            fam,
				Prefix:            prefixStr,
				Direction:         rpc.DirectionReceived,
				HasInEntry:        true,
				InEntry:           entry,
				networkInstance:   s.r.networkInstance,
				route:             route,
				pathID:            pathID,
				addPath:           addPath[fam],
				nativeDestination: nativeDestination,
				// A protocol RIB's routes never enter the BGP election
				// (gatherPrefixCandidatesLocked walks bgpPeers alone), so
				// the row is not selected either.
				Best:     bestFactNotBest,
				selected: selectionNotSelected,
				injected: s.protocol,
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
// drain, so reconstructRoute's attribute read stays mutually exclusive with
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
		// so the materialized items carry no attribute reference and stay valid once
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
			selected := selectionNotSelected
			if entry.Selected {
				selected = selectionSelected
			}
			s.items = append(s.items, RouteItem{
				Peer:            peerStr,
				Family:          fam,
				Prefix:          rt.Prefix,
				Direction:       rpc.DirectionSent,
				OutRoute:        rt,
				networkInstance: s.r.networkInstance,
				tableName:       s.r.tableName(),
				tableID:         s.r.tableNumber(),
				route:           destination, nativeDestination: native,
				storeOwner: peer,
				// The fact the sent event recorded: false on a direct or
				// ConfigStatic row sent outside the election (C-3).
				selected: selected,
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

// --- Filter stages ---

// pathFilter filters routes by AS path pattern, in the grammar
// aspathmatch.ParsePattern states. The pattern is parsed once, where the
// pipeline operations are read (buildValueFilterStage), never per route.
type pathFilter struct {
	upstream pipelineIterator
	pattern  aspathmatch.Pattern
	count    int
}

func newPathFilter(upstream pipelineIterator, pattern aspathmatch.Pattern) *pathFilter {
	return &pathFilter{upstream: upstream, pattern: pattern}
}

func (f *pathFilter) Next() (RouteItem, bool) {
	for {
		item, ok := f.upstream.Next()
		if !ok {
			return RouteItem{}, false
		}
		asPath := f.getASPath(&item)
		if f.pattern.Matches(asPath) {
			f.count++
			return item, true
		}
	}
}

func (f *pathFilter) getASPath(item *RouteItem) []uint32 {
	return extractASPathFromItem(item)
}

// extractASPathFromItem extracts the AS path from a RouteItem as []uint32.
// For InEntry (adj-rib-in): reads the stored path via formatASPath.
// For OutRoute (adj-rib-out): reads the ASPath field directly.
func extractASPathFromItem(item *RouteItem) []uint32 {
	if item.OutRoute != nil {
		return item.OutRoute.ASPath
	}
	if item.HasInEntry && item.InEntry.HasASPath() {
		mark := pool.Mark(attrtable.ReadFilter)
		defer mark.End()
		var room [storage.ASPathRoom]byte
		if data, err := item.InEntry.AppendASPath(room[:0]); err == nil {
			return formatASPath(data)
		}
	}
	return nil
}

func (f *pathFilter) Meta() PipelineMeta {
	return PipelineMeta{Count: f.count}
}

// familyFilter filters routes by address family. The family is the one the
// pipeline parser converted from the accepted name (buildValueFilterStage),
// so no unregistered name reaches here to be matched as text.
type familyFilter struct {
	upstream pipelineIterator
	family   family.Family
	count    int
}

func newFamilyFilter(upstream pipelineIterator, fam family.Family) *familyFilter {
	return &familyFilter{upstream: upstream, family: fam}
}

func (f *familyFilter) Next() (RouteItem, bool) {
	for {
		item, ok := f.upstream.Next()
		if !ok {
			return RouteItem{}, false
		}
		if item.Family == f.family {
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
		if f.hasCommunity(&item) {
			f.count++
			return item, true
		}
	}
}

func (f *communityFilter) hasCommunity(item *RouteItem) bool {
	if item.OutRoute != nil {
		return slices.Contains(item.OutRoute.Communities, f.community)
	}
	if item.HasInEntry {
		mark := pool.Mark(attrtable.ReadFilter)
		defer mark.End()
		ib := item.InEntry.Attributes()
		if ib.HasCommunities() {
			if data, err := ib.Communities(); err == nil {
				return attrmatch.WireContainsCommunity(data, f.community)
			}
		}
	}
	return false
}

func (f *communityFilter) Meta() PipelineMeta {
	return PipelineMeta{Count: f.count}
}

// rowEncoder writes the row a reader answers for one item, in the JSON the
// answer carries it in: showRowJSON, the one BGP row of every route answer of
// request bgp rib query-routes, `| best` included. It reads the item's pool
// entry, so it MUST run while that entry is retained, which holds inside the
// pull that produced the item (inboundSource, bestSource.Next).
type rowEncoder func(item *RouteItem) ([]byte, error)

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
		if f.matches(&item) {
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
func (f *matchFilter) matches(item *RouteItem) bool {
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
		f.keep(&item)
		if len(f.buf) < f.limit {
			// Still filling: append grows the buffer lazily, bounded by limit.
			f.buf = append(f.buf, item)
		} else {
			// Full: the oldest element leaves the ring, so its reference goes
			// back before it is overwritten.
			f.drop(&f.buf[f.head])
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
func (f *lastFilter) keep(item *RouteItem) {
	if !item.HasInEntry {
		return
	}
	if err := item.InEntry.AddRef(); err != nil {
		item.HasInEntry = false
		item.InEntry = storage.RouteEntry{}
	}
}

// drop gives back the reference keep took, for an item leaving the ring.
func (f *lastFilter) drop(item *RouteItem) {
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
		f.drop(&f.buf[i])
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

// histogramTerminal drains the upstream and counts distinct prefixes into show
// rib's ribrows.Histogram format (one row per family and prefix length, with
// null prefix-length for families whose routes carry none).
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

	var counter ribrows.HistogramCounter
	var prefixBuf []byte
	count := 0

	for {
		item, ok := h.upstream.Next()
		if !ok {
			break
		}
		count++
		prefixBuf = appendItemDestination(prefixBuf[:0], &item)
		counter.Count(item.Family, prefixBuf, itemPrefixLength(&item))
	}

	h.meta.Count = count
	data, err := json.Marshal(counter.Histogram())
	if err != nil {
		h.meta.Refusal = err
		return
	}
	h.meta.JSON = string(data)
}

func (h *histogramTerminal) Meta() PipelineMeta {
	if !h.drained {
		h.drain()
	}
	return h.meta
}

// routesDocument drains the upstream into one document, the rows under
// "routes", and records the count beside it. It is not a stage: no operation
// names it. `show rib <proto>` answers it for the whole selection, and it
// holds the rows `show rib bgp` streams, in the same order.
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
	var counter ribrows.Counter
	var prefixBuf []byte
	count := 0
	for {
		item, ok := jt.upstream.Next()
		if !ok {
			break
		}
		count++

		rows = append(rows, showRow(&item))
		prefixBuf = appendItemDestination(prefixBuf[:0], &item)
		counter.Count([]byte(item.Family.String()), prefixBuf, itemSelection(item.selected))
	}

	jt.meta.Count = count

	// The rows are NOT re-sorted here. They arrive in the sources' own order,
	// which is deterministic because each source sorts its PEER LIST at
	// construction, and that is the same order the streaming path yields. A
	// sort here would give the two route answers two orderings, and the
	// streaming path cannot match it: sorting a stream means holding every
	// row, which is the thing streaming avoids.
	envelope := map[string]any{
		ribrows.EnvelopeRoutes:      rows,
		ribrows.EnvelopeRoutesTotal: counter.RoutesTotal(),
	}
	if prefixes, known := counter.PrefixesTotal(); known {
		envelope[ribrows.EnvelopePrefixesTotal] = prefixes
	} else {
		envelope[ribrows.EnvelopePrefixesTotal] = nil
	}
	if selected, known := counter.RoutesSelected(); known {
		envelope[ribrows.EnvelopeRoutesSelected] = selected
	} else {
		envelope[ribrows.EnvelopeRoutesSelected] = nil
	}
	data, err := json.Marshal(envelope)
	if err != nil {
		jt.meta.Refusal = err
		return
	}
	jt.meta.JSON = string(data)
}

// Row fields that say which peer a route belongs to and which way it went.
// They are FIELDS rather than levels of an envelope, which is what lets a
// filter select on them.
const (
	rowKeyAddress    = "address"
	rowKeyPeer       = "peer"
	rowKeyDirection  = "direction"
	rowKeyFamily     = "family"
	rowKeyPrefix     = "prefix"
	rowKeyAttributes = "attributes"
	rowKeyNextHop    = "next-hop"
	rowKeyStale      = "stale"
	rowKeyStaleLevel = "stale-level"
)

func (jt *routesDocument) Meta() PipelineMeta {
	if !jt.drained {
		jt.drain()
	}
	return jt.meta
}

// --- Pipeline builder ---

// Scope keywords for rib show.
const (
	scopeSent         = "sent"
	scopeReceived     = "received"
	scopeSentReceived = "sent-received"
	scopeCandidates   = "candidates"
)

// View and depth pipe operations on unified `show rib bgp`.
const (
	pipeOpBest      = "best"
	pipeOpHidden    = "hidden"
	pipeOpECMP      = "ecmp"
	pipeOpStatus    = "status"
	pipeOpSummary   = "summary"
	pipeOpDepth     = "depth"
	pipeOpRecursive = "recursive"

	limitKeyProtocol = "protocol"
	// limitKeyASN selects the routes learned from the peers whose remote AS
	// is the value (peerSelectorOfASN).
	limitKeyASN = "asn"

	errDepthRequiresPositiveNumber = "depth requires a positive number"
)

// Pipeline stage keywords: the vocabulary an operator types after a pipe.
const (
	// filterLimit is the keyed narrowing operation (`| limit <key> <value>`).
	filterLimit = "limit"
	// filterPath is the pipeline keyword for AS-path filtering (`| limit path`).
	filterPath          = "path"
	filterRegexp        = "regexp"
	filterCIDROnly      = "cidr-only"
	filterCommunity     = "community"
	filterCommunityList = "community-list"
	filterASPathList    = "as-path-list"
	filterOrigin        = "origin"
	filterRPKI          = "rpki"
	filterStale         = "stale"
	filterMatch         = "match"
	filterFirst         = "first"
	filterLast          = "last"

	// filterCovering selects the received routes whose prefix contains one
	// address (`| limit covering <ip>`).
	filterCovering = "covering"

	// filterLongestMatch selects the received routes of the most specific
	// prefix containing one address (`| limit longest-match <ip>`), the
	// answer `show rib bgp <address>` gives.
	filterLongestMatch = "longest-match"

	// filterExact selects the received routes of one prefix (`| limit exact <pfx>`).
	filterExact = "exact"

	// filterLonger selects the routes whose prefix equals or is more specific
	// than one prefix (`| limit longer <pfx>`).
	filterLonger = "longer"

	terminalCount     = "count"
	terminalHistogram = "histogram"
	terminalGraph     = "graph"
	terminalTotals    = "totals"
)

// toCommandPipeOps converts SDK pipe operations into command.PipeOperation so
// RIB handlers can use command.HasPipeOperation, command.PipeKeyValues, and
// command.PipeDepth directly.
func toCommandPipeOps(operations []sdk.PipeOperation) []command.PipeOperation {
	if len(operations) == 0 {
		return nil
	}
	out := make([]command.PipeOperation, len(operations))
	for i, op := range operations {
		out[i] = command.PipeOperation{Name: op.Name, Args: op.Args}
	}
	return out
}

func stripLimitKey(operations []sdk.PipeOperation, key string) []sdk.PipeOperation {
	out := make([]sdk.PipeOperation, 0, len(operations))
	for _, op := range operations {
		if strings.EqualFold(op.Name, filterLimit) && len(op.Args) == 2 && strings.EqualFold(op.Args[0], key) {
			continue
		}
		out = append(out, op)
	}
	return out
}

// showPipeline builds and executes the unified `show rib bgp` pipeline from
// the operations the engine declared for the line.
func (r *RIBManager) showPipeline(selector string, operations []sdk.PipeOperation) any {
	cmdOps := toCommandPipeOps(operations)
	hasBest := command.HasPipeOperation(cmdOps, pipeOpBest)
	hasReason := command.HasPipeOperation(cmdOps, bestTerminalReason)
	depthVal, recursive := command.PipeDepth(cmdOps)
	expandProvenance := recursive || depthVal >= 2
	protocols := command.PipeKeyValues(cmdOps, filterLimit, limitKeyProtocol)

	// `| status` and `| summary` count the routes the operations before them
	// select; the dispatcher hands the RIB nothing typed after them.
	if statusViewAt(operations) >= 0 {
		return r.statusPipeline(selector, operations)
	}
	if len(protocols) > 1 {
		return refusePipeline("duplicate protocol filter: specify one protocol", "show rib "+protocols[0])
	}
	if len(protocols) == 1 {
		_, data, err := r.showProtocolPipeline(protocols[0], stripLimitKey(operations, limitKeyProtocol))
		if err != nil {
			return pipelineRefusal{reason: err}
		}
		return data
	}
	if hasBest {
		return r.bestPipeline(selector, operations)
	}
	if hasReason {
		return refusePipeline("reason explains best-path selection and requires | best", "show rib bgp | best | reason")
	}

	scope, selector, walk, stages, refusal := r.selectRoutes(selector, operations, "show rib bgp | count")
	if refusal != nil {
		return *refusal
	}

	// Lazy provenance (AC-6, R-8): an exact, covering or longest-match lookup
	// combined with | recursive or | depth >= 2 enriches matching routes with
	// detail fields.
	if !hasTerminal(stages) && expandProvenance && isLookupWalk(walk) {
		source, release := r.newShowSource(selector, scope, walk)
		defer release()

		current := source
		var inspection inspectionRun
		defer inspection.release()
		for i := range stages {
			current = inspection.apply(stages[i], current)
		}
		answer := r.enrichRouteProvenance(current)
		if inspection.err != nil {
			return pipelineRefusal{reason: inspection.err}
		}
		return answer
	}

	// A walk with no terminal STREAMS: it answers a row generator and the
	// daemon never holds the whole table as one document
	// (spec-record-answers-3-zero-alloc AC-4). When `| limit rpki` is present,
	// collect rows before returning sdk.Records so any receive-store error
	// refuses the whole answer rather than emitting partial or empty routes
	// (C-6, AC-15).
	if !hasTerminal(stages) {
		if hasRPKIFilter(stages) {
			source, release := r.newShowSource(selector, scope, walk)
			return r.collectRPKIRows(source, release, stages, nil)
		}
		return sdk.Records{Key: showRowsEnvelopeKey, Rows: r.showRows(selector, scope, walk, stages)}
	}

	// A terminal builds its whole answer here, so nothing is written to a
	// transport while this runs and the sources may be drained in one go.
	source, release := r.newShowSource(selector, scope, walk)
	defer release()

	// Apply filter and terminal stages
	current := source
	var inspection inspectionRun
	defer inspection.release()
	for i := range stages {
		current = inspection.apply(stages[i], current)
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

// selectRoutes reads the operations of a `show rib bgp` walk into its scope,
// peer selector, received walk and stages, the selector the line typed
// replacing the one the handler was given, and binds the inspection policies
// its stages name. A line that cannot be walked answers the refusal, which
// names fix when the operations themselves are invalid.
func (r *RIBManager) selectRoutes(selector string, operations []sdk.PipeOperation, fix string) (string, string, receivedWalk, []pipelineStage, *pipelineRefusal) {
	scope, pipeSelector, walk, stages, errMsg := parsePipelineOperations(operations)
	if errMsg != "" {
		refusal := refusePipeline(errMsg, fix)
		return "", "", nil, nil, &refusal
	}
	// A covering, longest-match or exact walk reads the received routes'
	// tries, so a scope that holds sent routes refuses it rather than
	// answering half the scope.
	switch held := walk.(type) {
	case longestMatchRead:
		if scope != scopeReceived && scope != scopeCandidates {
			refusal := refuseLongestMatchScope(held.address)
			return "", "", nil, nil, &refusal
		}
	case coveringRead:
		if scope != scopeReceived && scope != scopeCandidates {
			refusal := refuseCoveringScope(held.address)
			return "", "", nil, nil, &refusal
		}
	case exactRead:
		if scope != scopeReceived && scope != scopeCandidates {
			refusal := refuseExactScope(held.prefix)
			return "", "", nil, nil, &refusal
		}
	case wholeTableRead:
	}
	if pipeSelector != "" {
		selector = pipeSelector
	}
	if err := validateRPKIStages(scope, operations, stages); err != nil {
		return "", "", nil, nil, &pipelineRefusal{reason: err}
	}
	if err := r.bindInspectionPolicies(scope, stages); err != nil {
		return "", "", nil, nil, &pipelineRefusal{reason: err}
	}
	return scope, selector, walk, stages, nil
}

// statusFamilyScope is the family `| status` and `| summary` count: one
// family, or every family. The zero value is everyFamily, the scope of a line
// with no `| limit family`; scopedTo builds the other.
type statusFamilyScope struct {
	fam    family.Family
	scoped bool
}

// everyFamily counts every family: the line names no `| limit family`.
var everyFamily = statusFamilyScope{}

// scopedTo counts the one family fam.
func scopedTo(fam family.Family) statusFamilyScope {
	return statusFamilyScope{fam: fam, scoped: true}
}

// singleStatusFamilyFilter converts the one `| limit family` of a status or
// summary line to its family, once. A second `| limit family`, or a name the
// RIB process does not hold (familyNotHeldProblem), answers the operator
// error beside a scope the caller must not read; the caller answers the error
// as a pipelineRefusal, so the line is never counted as every family's totals.
func singleStatusFamilyFilter(ops []command.PipeOperation) (statusFamilyScope, error) {
	families := command.PipeKeyValues(ops, filterLimit, rowKeyFamily)
	if len(families) == 0 {
		return everyFamily, nil
	}
	if len(families) > 1 {
		return statusFamilyScope{}, refusePipeline("specify at most one | limit family for status or summary", "show rib bgp | limit family ipv4/unicast | status").reason
	}
	fam, known := family.LookupFamily(families[0])
	if !known {
		return statusFamilyScope{}, refusePipeline(familyNotHeldProblem(families[0]), "show rib bgp | limit family ipv4/unicast | status").reason
	}
	return scopedTo(fam), nil
}

// showRowsEnvelopeKey names the list every route answer of request bgp rib
// query-routes is written under, `| best` included: the routes envelope of
// show rib, one row per path (showRow). bgp-rib writes no counter beside it;
// show rib's provider-answer finisher derives them from the rows.
const showRowsEnvelopeKey = "routes"

// newShowSource builds the source for a scope and reports the release it owes.
//
// peerMu is held for CONSTRUCTION alone. Every source reads the peer-keyed maps
// to build its peer list, and each one takes peerMu again for itself when it
// materializes a peer inside Next. Holding it across the drain as well would
// nest a reader inside a reader, which deadlocks the moment a writer queues
// between them: Go's RWMutex makes a later RLock wait behind a waiting writer.
//
// walk selects which received routes the received and candidates scopes read.
// selectRoutes refuses a covering, longest-match or exact walk on the sent
// scopes before it gets here, which is why only those two cases pass it on.
func (r *RIBManager) newShowSource(selector, scope string, walk receivedWalk) (pipelineIterator, func()) {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()

	switch scope {
	case scopeCandidates:
		src := newCandidateTableSource(r, selector, walk)
		return src, src.inbound.release
	case scopeReceived:
		src := newInboundSource(r, selector, walk)
		return src, src.release
	case scopeSent:
		return newOutboundSource(r, selector), func() {}
	default:
		src := newCombinedSource(r, selector)
		return src, src.release
	}
}

// showRows answers the rows of `show rib bgp` one at a time.
//
// No lock is held across a yield. peerMu covers source construction and each
// per-peer materialization inside Next, and the inbound halves hold a pool
// REFERENCE for the rows they have buffered, because PeerRIB.Remove releases an
// entry's handles under the PeerRIB lock alone and a released slot is
// re-interned in a release build.
func (r *RIBManager) showRows(selector, scope string, walk receivedWalk, stages []pipelineStage) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		source, release := r.newShowSource(selector, scope, walk)
		defer release()

		current := source
		var inspection inspectionRun
		defer inspection.release()
		for i := range stages {
			current = inspection.apply(stages[i], current)
		}

		streamRows(current, func() error { return inspection.err }, yield)
	}
}

// pipelineStage represents a parsed pipeline stage (filter or terminal).
type pipelineStage struct {
	kind         string
	arg          string
	terminal     bool
	pattern      *regexp.Regexp
	community    attribute.Community
	origin       attribute.Origin
	stale        staleFilterKind
	rpkiState    ribevents.RouteValidationState
	rpkiRetryFix string
	path         aspathmatch.Pattern
	family       family.Family
	prefix       netip.Prefix
	nextHop      netip.Addr
	policyMatch  *ribinspect.ListFilter
	// tableID is the number of `| limit table-id`.
	tableID uint32
	// row writes the row the stage's reader answers for a route, which is
	// what a match stage searches (matchFilter). Each parser sets it on the
	// filter stages it builds: parsePipelineOperations and
	// parseBestPipelineOperations to showRowJSON. No other stage reads it.
	row rowEncoder
}

func (s pipelineStage) apply(upstream pipelineIterator) pipelineIterator {
	switch s.kind {
	case filterPath:
		return newPathFilter(upstream, s.path)
	case filterRegexp:
		matcher := aspathmatch.NewRegexpMatcher(s.pattern)
		return &routePredicateFilter{
			upstream: upstream,
			matches:  func(item RouteItem) bool { return matcher.Matches(extractASPathFromItem(&item)) },
		}
	case filterOrigin:
		return &routePredicateFilter{upstream: upstream, matches: routeOriginMatch(s.origin)}
	case filterStale:
		return &routePredicateFilter{upstream: upstream, matches: routeStaleMatch(s.stale)}
	case filterCIDROnly:
		return &routePredicateFilter{upstream: upstream, matches: func(item RouteItem) bool { return hasNonClassfulMask(&item) }}
	case rowKeyPrefix:
		return newPrefixFilter(upstream, s.arg)
	case filterLonger:
		return &routePredicateFilter{upstream: upstream, matches: routeLongerMatch(s.prefix)}
	case rowKeyNextHop:
		return &routePredicateFilter{upstream: upstream, matches: routeNextHopMatch(s.nextHop)}
	case rowKeyTable:
		return &routePredicateFilter{upstream: upstream, matches: routeTableMatch(s.arg)}
	case rowKeyTableID:
		return &routePredicateFilter{upstream: upstream, matches: routeTableIDMatch(s.tableID)}
	case pipeOpBest:
		return &routePredicateFilter{upstream: upstream, matches: func(item RouteItem) bool { return isSelectedRoute(&item) }}
	case pipeOpHidden:
		return &routePredicateFilter{upstream: upstream, matches: func(item RouteItem) bool { return isHiddenRoute(&item) }}
	case pipeOpECMP:
		return &routePredicateFilter{upstream: upstream, matches: func(item RouteItem) bool { return isECMPRoute(&item) }}
	case filterCommunity:
		return newCommunityFilter(upstream, s.community)
	case rowKeyFamily:
		return newFamilyFilter(upstream, s.family)
	case filterMatch:
		return newMatchFilter(upstream, s.arg, s.row)
	case filterFirst:
		return newFirstFilter(upstream, s.arg)
	case filterLast:
		return newLastFilter(upstream, s.arg)
	case terminalCount:
		return newCountTerminal(upstream)
	case terminalTotals:
		return newTotalsTerminal(upstream)
	case terminalHistogram:
		return newHistogramTerminal(upstream)
	case terminalGraph:
		return newGraphTerminal(upstream)
	}
	// parsePipelineOperations validates all keywords before reaching here,
	// so this is unreachable in normal operation.
	return upstream
}

// routeLongerMatch keeps CIDR routes whose prefix equals or is more specific
// than prefix, matching ribrows.Query's `| limit longer` rule.
func routeLongerMatch(prefix netip.Prefix) func(RouteItem) bool {
	return func(item RouteItem) bool {
		if !item.route.IsValid() {
			return false
		}
		if item.route.Bits() < prefix.Bits() {
			return false
		}
		return prefix.Contains(item.route.Addr())
	}
}

// routeNextHopMatch keeps routes whose core next-hop address equals addr.
func routeNextHopMatch(addr netip.Addr) func(RouteItem) bool {
	return func(item RouteItem) bool {
		return itemNextHopAddr(&item) == addr
	}
}

// itemNextHopAddr extracts the core next-hop address of item, matching the
// value showRow lifts into core `next-hop`.
func itemNextHopAddr(item *RouteItem) netip.Addr {
	if item.HasInEntry {
		mark := pool.Mark(attrtable.ReadFilter)
		defer mark.End()
		b := item.InEntry.Attributes()
		if b.HasNextHop() {
			if data, err := b.NextHop(); err == nil {
				if addr := parseNextHopAddr(data); addr.IsValid() {
					return addr
				}
			}
		}
		if b.HasOtherAttrs() {
			return extractMPNextHopAddr(b)
		}
		return netip.Addr{}
	}
	if item.OutRoute != nil && item.OutRoute.NextHop != "" {
		addr, err := netip.ParseAddr(item.OutRoute.NextHop)
		if err == nil {
			return addr
		}
	}
	return netip.Addr{}
}

// routeTableMatch keeps routes whose core `table` equals table. BGP's own rows
// carry their owning instance's table name (`default` or the VRF name);
// injected protocol rows carry `table` null and match none.
func routeTableMatch(table string) func(RouteItem) bool {
	return func(item RouteItem) bool {
		if item.injected != "" {
			return false
		}
		itemTable := item.tableName
		if itemTable == "" {
			itemTable = rowTableDefault
		}
		return itemTable == table
	}
}

// routeTableIDMatch keeps routes whose table has the number table. BGP's own
// rows carry their owning instance's table number (254 for default, 1000..1999
// for named VRFs); injected protocol rows sit in none of Ze's.
func routeTableIDMatch(table uint32) func(RouteItem) bool {
	return func(item RouteItem) bool {
		if item.injected != "" {
			return false
		}
		itemID := item.tableID
		if itemID == 0 {
			itemID = networkinstance.DefaultTableID
		}
		return itemID == table
	}
}

func isSelectedRoute(item *RouteItem) bool {
	return item.selected == selectionSelected
}

func isHiddenRoute(item *RouteItem) bool {
	return item.hidden != hiddenReasonNone
}

func isECMPRoute(item *RouteItem) bool {
	return item.selected == selectionSelected && item.ecmpPaths >= 2
}

// filterKeywords are top-level non-keyed pipeline stage keywords that take a value.
var filterKeywords = map[string]bool{
	filterMatch: true,
	filterFirst: true,
	filterLast:  true,
}

// narrowingViewKeywords are shared show rib narrowing views that take no value.
var narrowingViewKeywords = map[string]bool{
	pipeOpBest:   true,
	pipeOpHidden: true,
	pipeOpECMP:   true,
}

// terminalKeywords are pipeline terminal keywords that take no value.
var terminalKeywords = map[string]bool{
	terminalCount:     true,
	terminalTotals:    true,
	terminalHistogram: true,
	terminalGraph:     true,
}

// scopeKeywords are the scope operations: at most one per line, taken at any
// position before the terminal (parsePipelineOperations).
var scopeKeywords = map[string]string{
	"advertised":    scopeSent,
	"received":      scopeReceived,
	"sent-received": scopeSentReceived,
	"candidates":    scopeCandidates,
}

// validLimitKeysList lists all keyed filters accepted under `| limit <key> <val>`.
// The dispatcher refuses any other key before it forwards the line, so only an
// internal caller meets this list. TestValidLimitKeysAreTheDeclaredKeys holds it
// to the keys show rib and its bgp provider declare.
const validLimitKeysList = "peer, asn, family, prefix, exact, covering, longest-match, longer, next-hop, table, table-id, path, regexp, community, community-list, as-path-list, origin, rpki, stale, protocol"

// parsePipelineOperations reads the operations the engine declared for the
// line into scope, selector, received walk and ordered stage list.
// Returns (scope, peerSelector, walk, stages, errorMessage).
//
// A terminal is the last operation the RIB is handed: each is a view that
// replaces the routes with its answer, so the dispatcher's partition hands the
// command nothing typed after it (ReplacesAnswer, bgp/plugins/cmd/rib). An
// operation after one is a fault between the two (afterTerminalProblem).
func parsePipelineOperations(operations []sdk.PipeOperation) (string, string, receivedWalk, []pipelineStage, string) {
	// A line that names no scope reads BGP's received routes, the whole table
	// included: `show rib bgp` answers what BGP learned, and `| sent-received`
	// names the received and the advertised rows together.
	scope := scopeReceived
	selector := ""
	var walk receivedWalk = wholeTableRead{}
	var stages []pipelineStage
	inspection := false
	expandProvenance := false

	terminal := "" // the terminal read so far, none yet
	scopeName := ""

	for _, operation := range operations {
		keyword := operation.Name
		if named, isScope := scopeKeywords[keyword]; isScope {
			if problem := operationTakesNoValue(operation); problem != "" {
				return "", "", nil, nil, problem
			}
			if terminal != "" {
				return "", "", nil, nil, afterTerminalProblem(terminal, keyword)
			}
			if scopeName != "" {
				var tb textbuf.Buffer
				return "", "", nil, nil, tb.Str("multiple route direction filters: ").Str(scopeName).Str(" and ").Str(keyword).String()
			}
			scope = named
			scopeName = keyword
			continue
		}

		if keyword == pipeOpRecursive {
			if problem := operationTakesNoValue(operation); problem != "" {
				return "", "", nil, nil, problem
			}
			expandProvenance = true
			continue
		}
		if keyword == pipeOpDepth {
			value, problem := operationValue(operation, errDepthRequiresPositiveNumber)
			if problem != "" {
				return "", "", nil, nil, problem
			}
			n, err := strconv.Atoi(value)
			if err != nil {
				return "", "", nil, nil, errDepthRequiresPositiveNumber
			}
			if n <= 0 {
				return "", "", nil, nil, errDepthRequiresPositiveNumber
			}
			if n >= 2 {
				expandProvenance = true
			}
			continue
		}

		if isShowTerminal(keyword) {
			if problem := operationTakesNoValue(operation); problem != "" {
				return "", "", nil, nil, problem
			}
			if terminal != "" {
				return "", "", nil, nil, afterTerminalProblem(terminal, keyword)
			}
			terminal = keyword
			stages = append(stages, pipelineStage{kind: keyword, terminal: true})
			continue
		}

		if problem := retiredFilterRefusal(keyword); problem != "" {
			return "", "", nil, nil, problem
		}

		if !isShowFilter(keyword) && keyword != filterCIDROnly {
			var tb textbuf.Buffer
			return "", "", nil, nil, tb.Str("unknown keyword: ").Str(keyword).String()
		}
		if terminal != "" {
			return "", "", nil, nil, afterTerminalProblem(terminal, keyword)
		}

		if keyword == filterLimit {
			key, value, problem := parseLimitOperation(operation)
			if problem != "" {
				return "", "", nil, nil, problem
			}
			switch key {
			case rowKeyPeer:
				if selector != "" {
					return "", "", nil, nil, "duplicate peer filter"
				}
				selector = value
			case limitKeyASN:
				peerSelector, problem := peerSelectorOfASN(value, selector)
				if problem != "" {
					return "", "", nil, nil, problem
				}
				selector = peerSelector
			case filterLongestMatch:
				if problem := longestMatchConflict(walk); problem != "" {
					return "", "", nil, nil, problem
				}
				addr, errMsg := convertLongestMatchAddress(value)
				if errMsg != "" {
					return "", "", nil, nil, errMsg
				}
				walk = longestMatchRead{address: addr}
			case filterCovering:
				if _, held := walk.(longestMatchRead); held {
					return "", "", nil, nil, longestMatchConflict(coveringRead{})
				}
				if _, held := walk.(coveringRead); held {
					return "", "", nil, nil, "duplicate covering filter: one address per lookup"
				}
				addr, errMsg := convertCoveringAddress(value)
				if errMsg != "" {
					return "", "", nil, nil, errMsg
				}
				if held, isExact := walk.(exactRead); isExact {
					return "", "", nil, nil, walkConflictRefusal(addr, held.prefix)
				}
				walk = coveringRead{address: addr}
			case filterExact:
				if _, held := walk.(longestMatchRead); held {
					return "", "", nil, nil, longestMatchConflict(exactRead{})
				}
				if _, held := walk.(exactRead); held {
					return "", "", nil, nil, "duplicate exact filter: one prefix per lookup"
				}
				pfx, errMsg := convertExactPrefix(value)
				if errMsg != "" {
					return "", "", nil, nil, errMsg
				}
				if held, isCovering := walk.(coveringRead); isCovering {
					return "", "", nil, nil, walkConflictRefusal(held.address, pfx)
				}
				walk = exactRead{prefix: pfx}
			case filterCommunityList, filterASPathList:
				inspection = true
				stages = append(stages, pipelineStage{kind: key, arg: value})
			case limitKeyProtocol:
				// Protocol selection is dispatched by showPipeline before
				// parsePipelineOperations; accept here for direct callers.
			case rowKeyFamily, rowKeyPrefix, filterLonger, rowKeyNextHop, rowKeyTable, rowKeyTableID,
				filterPath, filterRegexp, filterCommunity, filterOrigin, filterRPKI, filterStale:
				stage, stageErr := buildValueFilterStage(key, value)
				if stageErr != "" {
					return "", "", nil, nil, stageErr
				}
				stage.row = showRowJSON
				stages = append(stages, stage)
			default:
				var tb textbuf.Buffer
				return "", "", nil, nil, tb.Str("limit does not accept key ").Quoted(key).
					Str(" (valid keys: ").Str(validLimitKeysList).Byte(')').String()
			}
			continue
		}

		stage, problem := filterStage(operation)
		if problem != "" {
			return "", "", nil, nil, problem
		}
		stage.row = showRowJSON
		stages = append(stages, stage)
	}

	// With no scope typed, an inspection read and a provenance expansion over a
	// lookup walk read the candidates; every other line keeps the received
	// default set above.
	if scopeName == "" {
		switch {
		case inspection:
			scope = scopeCandidates
		case expandProvenance:
			if _, whole := walk.(wholeTableRead); !whole {
				scope = scopeCandidates
			}
		}
	}
	return scope, selector, walk, stages, ""
}

// retiredFilterRefusal returns an actionable Stage 3 hint when a legacy bare
// single-key filter name is passed directly instead of `| limit <key> <val>`.
func retiredFilterRefusal(keyword string) string {
	switch keyword {
	case "detail":
		return "detail is retired; use | limit exact <prefix> | recursive or | limit covering <address> | recursive"
	case "aspath":
		return "aspath is retired; use | limit path <pattern>"
	case rowKeyFamily, rowKeyPrefix, filterCovering, filterExact, filterPath,
		filterRegexp, filterCommunity, filterCommunityList, filterASPathList:
		var tb textbuf.Buffer
		return tb.Str(keyword).Str(" moved under | limit; use | limit ").Str(keyword).Str(" <value>").String()
	default:
		return ""
	}
}

// isShowTerminal reports whether keyword is a value-free terminal operation of
// `show rib bgp`.
func isShowTerminal(keyword string) bool {
	return terminalKeywords[keyword]
}

// isShowFilter reports whether keyword is a filter of `show rib bgp`.
func isShowFilter(keyword string) bool {
	if keyword == filterLimit {
		return true
	}
	if narrowingViewKeywords[keyword] {
		return true
	}
	return filterKeywords[keyword]
}

// parseLimitOperation reads a keyed `| limit <key> <value>` pipe operation.
func parseLimitOperation(operation sdk.PipeOperation) (key, value, problem string) {
	if len(operation.Args) < 2 {
		return "", "", "limit requires <key> <value> (valid keys: " + validLimitKeysList + ")"
	}
	if len(operation.Args) > 2 {
		var tb textbuf.Buffer
		return "", "", tb.Str(`limit takes <key> <value>: quote a value that holds a space, as in | limit `).
			Str(operation.Args[0]).Str(` "`).Str(strings.Join(operation.Args[1:], " ")).Str(`"`).String()
	}
	key = strings.ToLower(operation.Args[0])
	value = operation.Args[1]
	if value == "" {
		var tb textbuf.Buffer
		return "", "", tb.Str("limit ").Str(key).Str(" requires a value").String()
	}
	return key, value, ""
}

// buildValueFilterStage converts the value of one keyed `| limit <key> <value>`
// entry into its typed form and builds the filter stage, so the value is read
// once here and never per route. The dispatcher judged the value by the key's
// declared value kind before the line was forwarded (bgp/plugins/cmd/rib), so
// a conversion that fails is an internal fault (limitValueFault), never a
// second operator refusal of a value the kind judges.
func buildValueFilterStage(keyword, value string) (pipelineStage, string) {
	stage := pipelineStage{kind: keyword, arg: value}
	switch keyword {
	case filterPath:
		pattern, problem := aspathmatch.ParsePattern(value)
		if problem != "" {
			return pipelineStage{}, limitValueFault(keyword, value)
		}
		stage.path = pattern
	case filterRegexp:
		pattern, err := aspathmatch.CompileRegexp(value)
		if err != nil {
			return pipelineStage{}, limitValueFault(keyword, value)
		}
		stage.pattern = pattern
	case filterCommunity:
		community, err := attribute.ParseCommunity(value)
		if err != nil {
			return pipelineStage{}, limitValueFault(keyword, value)
		}
		stage.community = attribute.Community(community)
	case filterOrigin:
		origin, ok := attrmatch.ParseOrigin(value)
		if !ok {
			return pipelineStage{}, limitValueFault(keyword, value)
		}
		stage.origin = origin
	case filterStale:
		stale, ok := parseStaleFilter(value)
		if !ok {
			return pipelineStage{}, limitValueFault(keyword, value)
		}
		stage.stale = stale
	case filterRPKI:
		state, ok := parseRPKILimitState(value)
		if !ok {
			return pipelineStage{}, limitValueFault(keyword, value)
		}
		stage.rpkiState = state
	case rowKeyFamily:
		fam, known := family.LookupFamily(value)
		if !known {
			return pipelineStage{}, familyNotHeldProblem(value)
		}
		stage.family = fam
	case filterLonger:
		pfx, err := netip.ParsePrefix(value)
		if err != nil {
			return pipelineStage{}, limitValueFault(keyword, value)
		}
		stage.prefix = pfx.Masked()
	case rowKeyNextHop:
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return pipelineStage{}, limitValueFault(keyword, value)
		}
		if addr.Zone() != "" {
			return pipelineStage{}, limitValueFault(keyword, value)
		}
		stage.nextHop = addr
	case rowKeyTable:
		// Table names are compared as strings against the row's core `table`.
	case rowKeyTableID:
		id, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return pipelineStage{}, limitValueFault(keyword, value)
		}
		stage.tableID = uint32(id)
	}
	return stage, ""
}

// limitEchoMax bounds a `| limit` value a fault quotes.
const limitEchoMax = 64

// limitValueFault is the problem of a `| limit <key> <value>` whose value the
// RIB cannot convert. Every value reaching the RIB passed the dispatcher's
// check of the key's value kind, so this names an internal fault: a caller
// that skipped the dispatcher, or a kind and a conversion that disagree.
func limitValueFault(key, value string) string {
	if len(value) > limitEchoMax {
		value = value[:limitEchoMax]
	}
	var problem textbuf.Buffer
	return problem.Str("internal fault: the RIB was handed | limit ").Str(key).Byte(' ').Quoted(value).
		Str(", a value the dispatcher's check of the key refuses").String()
}

// afterTerminalProblem is the problem of an operation, keyword, handed after
// the terminal it names. A terminal (`| count`, `| totals`, `| histogram`,
// `| graph`, `| reason`) is a view that replaces the routes with its answer,
// so the dispatcher's partition hands the RIB nothing typed after it: it
// refuses an operation of the RIB's own name there with the reordered line,
// and runs a catalog one over the terminal's answer. Handed one, the RIB and
// the dispatcher disagree, which is an internal fault.
func afterTerminalProblem(terminal, keyword string) string {
	var problem textbuf.Buffer
	return problem.Str("internal fault: the RIB was handed | ").Str(keyword).
		Str(" after the terminal | ").Str(terminal).
		Str(", and the dispatcher hands nothing typed after a terminal").String()
}

// familyNotHeldProblem is the problem of a `| limit family` name the RIB
// process does not hold. The dispatcher accepted it as a family the daemon
// registers, so the RIB process runs with another family registry; it is
// refused, never answered with no rows or with every family's totals.
func familyNotHeldProblem(name string) string {
	if len(name) > limitEchoMax {
		name = name[:limitEchoMax]
	}
	var problem textbuf.Buffer
	return problem.Str("family ").Quoted(name).
		Str(" is not registered in the RIB process, though the daemon registers it").String()
}

// filterStage builds the stage of one non-keyed filter operation (`cidr-only`,
// `best`, `hidden`, `ecmp`, `match`, `first`, `last`), after validating its argument.
func filterStage(operation sdk.PipeOperation) (pipelineStage, string) {
	keyword := operation.Name
	if keyword == filterCIDROnly {
		return pipelineStage{kind: keyword}, operationTakesNoValue(operation)
	}
	if narrowingViewKeywords[keyword] {
		return pipelineStage{kind: keyword}, operationTakesNoValue(operation)
	}
	var missing textbuf.Buffer
	value, problem := operationValue(operation, missing.Str(keyword).Str(" requires a value").String())
	if problem != "" {
		return pipelineStage{}, problem
	}
	if keyword == filterFirst || keyword == filterLast {
		if n, err := strconv.Atoi(value); err != nil || n <= 0 {
			var tb textbuf.Buffer
			return pipelineStage{}, tb.Str(keyword).Str(" requires a positive number").String()
		}
	}
	return pipelineStage{kind: keyword, arg: value}, ""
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
	for i := range stages {
		if stages[i].terminal {
			return true
		}
	}
	return false
}
