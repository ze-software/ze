// Design: docs/guide/redistribution.md -- BGP config read boundary for cross-instance leaking

//go:build ze_bgp

package redistribute

func bgpConfigReadRoots() []string {
	return []string{bgpDestination}
}
