// Design: docs/architecture/plugin/rib-storage-design.md — selected route destinations and paths.
// Related: rib_pipeline.go — route selection before counting.

package rib

import "github.com/ze-software/ze/internal/core/opererr"

func countRouteDestinations(source pipelineIterator) any {
	destinations := make(map[advertiseKey]struct{})
	paths := 0
	for {
		item, more := source.Next()
		if !more {
			break
		}
		if !item.route.IsValid() && item.nativeDestination == "" {
			return pipelineRefusal{reason: opererr.New("cannot count distinct BGP destinations",
				"A matching path has no stored destination identity.", "show bgp rib | count")}
		}
		key := advertiseKey{family: item.Family, prefix: item.route, native: item.nativeDestination}
		destinations[key] = struct{}{}
		paths++
	}
	return map[string]any{"prefix-count": len(destinations), "path-count": paths}
}
