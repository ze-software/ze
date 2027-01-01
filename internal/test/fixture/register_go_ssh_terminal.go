// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: go_ssh_terminal_fixture.go -- the fixture registered here

package fixture

func init() {
	Register(goSSHTerminalName, goSSHTerminal)
}
