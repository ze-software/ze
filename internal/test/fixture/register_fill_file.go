// Design: docs/functional-tests.md -- process orchestration, a file of a chosen size
// Related: fill_file_fixture.go -- the body of this writer

package fixture

// The step that writes a file past a size limit, too large to write out as a
// tmpfs= block.
func init() {
	Register("runner/fill-file", fillFile)
}
