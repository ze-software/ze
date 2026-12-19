// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: source_keepalive_client_fixture.go -- the body of this client

package fixture

// A client that holds one HTTP connection across a config change, so a test
// asserts that a listener kept it while it took a new access list.
func init() {
	Register("client/source-keepalive", sourceKeepalive)
}
