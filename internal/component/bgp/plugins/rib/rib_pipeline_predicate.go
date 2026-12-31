// Design: docs/architecture/plugin/rib-storage-design.md — iterator pipeline for RIB show commands
// Related: rib_pipeline.go — parsePipelineOperations and stage dispatch

package rib

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/family"
)

type routePredicateFilter struct {
	upstream pipelineIterator
	matches  func(RouteItem) bool
	count    int
}

func (f *routePredicateFilter) Next() (RouteItem, bool) {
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

func (f *routePredicateFilter) Meta() PipelineMeta {
	return PipelineMeta{Count: f.count}
}

// hasNonClassfulMask reports whether the IPv4 unicast prefix differs from
// the natural mask determined by its first octet. IPv4 prefixes outside
// classes A through C have no natural unicast mask.
func hasNonClassfulMask(item *RouteItem) bool {
	if item.Family != family.IPv4Unicast {
		return false
	}
	prefix := item.route
	if !prefix.IsValid() {
		var err error
		prefix, err = netip.ParsePrefix(item.Prefix)
		if err != nil {
			return false
		}
	}
	if !prefix.Addr().Is4() {
		return false
	}
	first := prefix.Addr().As4()[0]
	switch {
	case first < 128:
		return prefix.Bits() != 8
	case first < 192:
		return prefix.Bits() != 16
	case first < 224:
		return prefix.Bits() != 24
	default:
		return true
	}
}
