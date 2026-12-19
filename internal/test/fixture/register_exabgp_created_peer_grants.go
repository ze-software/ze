// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_created_peer_grants_fixture.go -- the body of this check

package fixture

// The check of which bus endpoints may announce to a peer a script created.
func init() {
	Register("exabgp/created-peer-grants", exabgpCreatedPeerGrantsDriver)
}
