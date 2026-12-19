// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: source_access_client_fixture.go -- the bodies of these clients

package fixture

// The clients a .ci runs from one source address each, so a test asserts which
// sources a listener admits, which it closes before it answers, and which port
// holds no listener at all.
func init() {
	Register("client/source-admitted", sourceAdmitted)
	Register("client/source-refused", sourceRefused)
	Register("client/port-closed", portClosed)
}
