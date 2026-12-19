// Design: docs/functional-tests.md -- process orchestration, a file that carries the local CA's PEM
// Related: expand_local_ca_fixture.go -- the body of this writer

package fixture

// The step that puts a generated local CA into a config or a script the .ci
// shows whole, without a program that builds the text.
func init() {
	Register("runner/expand-local-ca", expandLocalCA)
}
