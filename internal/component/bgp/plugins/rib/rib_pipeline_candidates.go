// Design: docs/architecture/plugin/rib-storage-design.md — route reads and selected local origins
// Related: rib_pipeline.go — the common route selection and rendering path
// Related: rib_origins.go — immutable, destination-scoped origin contributions

package rib

import (
	"cmp"
	"encoding/hex"
	"slices"

	"github.com/ze-software/ze/internal/core/selector"
)

type originView struct {
	PeerOwner uint64
	Receipt   uint64
	Source    string
}

type tableOrigin struct {
	key             advertiseKey
	origin          *originContribution
	networkInstance string
	tableName       string
	tableID         uint32
}

type candidateTableSource struct {
	origins []tableOrigin
	inbound *inboundSource
	count   int
}

// newCandidateTableSource snapshots the two stores that own these routes.
// Caller holds peerMu while building the peer selection and can then stream
// with no lock held. The selected dispatcher publishes immutable origin
// contributions, so copying their pointers is enough for an inspection.
func newCandidateTableSource(r *RIBManager, selectorStr string, walk receivedWalk) *candidateTableSource {
	source := &candidateTableSource{inbound: newInboundSource(r, selectorStr, walk)}
	d := r.selectedDispatch
	if d == nil {
		return source
	}
	sel := selector.ParseDefault(selectorStr)
	d.mu.Lock()
	for key, identities := range d.origins {
		if !candidateWalkMatches(walk, key) {
			continue
		}
		for _, scopes := range identities {
			for scope, origin := range scopes {
				if r.selectsDestination(sel, scope.owner) {
					source.origins = append(source.origins, tableOrigin{
						key:             key,
						origin:          origin,
						networkInstance: r.networkInstance,
						tableName:       r.tableName(),
						tableID:         r.tableNumber(),
					})
				}
			}
		}
	}
	d.mu.Unlock()
	source.narrowToLongestMatch()

	slices.SortFunc(source.origins, func(left, right tableOrigin) int {
		if familyOrder := cmp.Compare(left.origin.input.Route.Family, right.origin.input.Route.Family); familyOrder != 0 {
			return familyOrder
		}
		if addressOrder := left.key.prefix.Addr().Compare(right.key.prefix.Addr()); addressOrder != 0 {
			return addressOrder
		}
		if lengthOrder := cmp.Compare(left.key.prefix.Bits(), right.key.prefix.Bits()); lengthOrder != 0 {
			return lengthOrder
		}
		if nativeOrder := cmp.Compare(left.key.native, right.key.native); nativeOrder != 0 {
			return nativeOrder
		}
		return cmp.Compare(left.origin.input.OriginReceipt, right.origin.input.OriginReceipt)
	})
	return source
}

// narrowToLongestMatch takes the local origins into a longest-match walk: a
// locally originated route is a candidate as a received one is, so the
// longest prefix containing the address is the longest of both. The inbound
// walk was resolved over the received routes alone (newInboundSource); the
// origins candidateWalkMatches kept (every one containing the address) widen
// it, and then only the origins of the longest prefix of their family stay.
// Any other walk is left as it is.
func (s *candidateTableSource) narrowToLongestMatch() {
	lookup, isLongest := s.inbound.walk.(longestMatchRead)
	if !isLongest {
		return
	}
	for _, entry := range s.origins {
		if entry.key.prefix.IsValid() {
			lookup = lookup.note(entry.key.family, entry.key.prefix)
		}
	}
	s.inbound.walk = lookup
	s.origins = slices.DeleteFunc(s.origins, func(entry tableOrigin) bool {
		return !lookup.selects(entry.key.family, entry.key.prefix)
	})
}

func candidateWalkMatches(walk receivedWalk, key advertiseKey) bool {
	switch request := walk.(type) {
	case exactRead:
		return key.prefix == request.prefix
	case coveringRead:
		return key.prefix.Contains(request.address)
	case longestMatchRead:
		// Every origin containing the address is kept here, and
		// narrowToLongestMatch keeps the longest once all are known.
		return key.prefix.Contains(request.address)
	case wholeTableRead:
		return true
	}
	return true
}

func (s *candidateTableSource) Next() (RouteItem, bool) {
	if len(s.origins) == 0 {
		item, ok := s.inbound.Next()
		if ok {
			s.count++
		}
		return item, ok
	}
	entry := s.origins[0]
	s.origins = s.origins[1:]
	s.count++
	return entry.item(), true
}

func (s *candidateTableSource) Meta() PipelineMeta {
	return PipelineMeta{Count: s.count}
}

func (entry tableOrigin) item() RouteItem {
	input := entry.origin.input
	fam := entry.key.family
	build := input.Route
	route := &Route{
		Family:  fam,
		Prefix:  formatNLRIAsPrefix(fam, build.KeyNLRI, false),
		AddPath: build.SourceAddPath,
		PathID:  build.SourcePathID,
		NextHop: build.NextHop,
	}
	if !entry.key.prefix.IsValid() {
		route.RawNLRI = hex.EncodeToString(build.KeyNLRI)
	}
	readRouteAttributes(route, build.Attributes, !build.ASPathKnown || build.ASPathASN4)
	if build.NextHop != "" {
		route.NextHop = build.NextHop
	}
	source := input.Source.Protocol
	if source == "" {
		source = "bgp"
	}
	return RouteItem{
		Peer: input.Destination, Family: fam, Prefix: route.Prefix, OutRoute: route,
		networkInstance: entry.networkInstance, tableName: entry.tableName, tableID: entry.tableID,
		route: entry.key.prefix, nativeDestination: entry.key.native,
		Origin:      &originView{PeerOwner: input.PeerOwner, Receipt: input.OriginReceipt, Source: source},
		originBuild: &entry.origin.input.Route,
	}
}
