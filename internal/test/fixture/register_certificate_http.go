// Design: docs/functional-tests.md -- IPsec tests, the HTTP server a Hash and URL certificate is fetched from
// Related: certificate_http_fixture.go -- the body of this server

package fixture

// One HTTP listener and a log of every GET it received, so a test asserts which
// address Ze fetched a certificate from and which one it never asked.
func init() {
	Register("ipsec/certificate-http", certificateHTTPDriver)
}
