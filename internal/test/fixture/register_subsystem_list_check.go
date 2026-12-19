// Design: docs/guide/command-reference.md -- show system
// Related: subsystem_list_check_fixture.go -- the body of this step

package fixture

// The step that reads the process mode and pid of each plugin the daemon lists.
func init() {
	Register("plugin/subsystem-list-check", subsystemListCheck)
}
