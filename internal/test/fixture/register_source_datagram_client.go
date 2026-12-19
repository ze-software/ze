// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: source_datagram_client_fixture.go -- the bodies of these clients

package fixture

// The clients a .ci runs from one source address each against a UDP service, so
// a test asserts which sources the service answers and which it drops.
func init() {
	Register("client/source-l2tp", sourceL2TP)
	Register("client/source-coa", sourceCoA)
	Register("client/source-tftp", sourceTFTP)
}
