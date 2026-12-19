// Design: docs/functional-tests.md -- process orchestration, a program that starts after a file appears
// Related: after_files_fixture.go -- the body of this program

package fixture

// The step that holds a program back until other processes wrote their files,
// and then becomes that program.
func init() {
	Register("runner/after-files", afterFilesDriver)
}
