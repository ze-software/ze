// Design: docs/functional-tests.md -- what an MRT dump holds after the daemon that wrote it ended
// Related: mrt_peer_filter_dump_fixture.go -- the body of this check

package fixture

func init() {
	Register("plugin/mrt-peer-filter-dump", mrtPeerFilterDump)
}
