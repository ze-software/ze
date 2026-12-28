// Design: docs/guide/redistribution.md -- non-BGP build stub for cross-instance leaking

//go:build !ze_bgp

package redistribute

func bgpConfigReadRoots() []string {
	return nil
}
