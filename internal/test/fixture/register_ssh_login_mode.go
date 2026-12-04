// Design: docs/functional-tests.md -- compiled fixtures a .ci drives

package fixture

// The plain ssh login mode driver. Its body is ui_fixture_ssh_login_mode.go.
func init() {
	registerFixture("ui/ssh-login-mode", sshLoginMode)
}
