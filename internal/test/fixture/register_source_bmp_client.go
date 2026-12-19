// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: source_bmp_client_fixture.go -- the body of this client

package fixture

// A monitored router that opens and ends one BMP session from one source
// address, so a test asserts that the collector admits it.
func init() {
	Register("client/source-bmp", sourceBMP)
}
