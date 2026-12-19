// Design: docs/functional-tests.md -- process orchestration, a step whose output goes to a file
// Related: run_to_file_fixture.go -- the body of this runner

package fixture

// The step that keeps what one program wrote, for a later step or an
// expect=file: line to read, without a shell redirection.
func init() {
	Register("runner/run-to-file", runToFileDriver)
}
