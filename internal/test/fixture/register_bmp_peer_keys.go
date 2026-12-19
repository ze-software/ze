// Design: docs/functional-tests.md -- the show rib checks, the key of each monitored peer and feed
// Related: bmp_peer_keys_fixture.go -- the body of this check

package fixture

func init() {
	Register("plugin/bmp-peer-keys", bmpPeerKeys)
}
