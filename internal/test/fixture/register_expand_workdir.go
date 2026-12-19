// Design: docs/functional-tests.md -- process orchestration, a config that names an absolute path of the work directory
// Related: expand_workdir_fixture.go -- the body of this writer

package fixture

// The work directory is made when the test starts, so a tmpfs= block cannot
// name it. This step writes the config that does.
func init() {
	Register("runner/expand-workdir", expandWorkdir)
}
