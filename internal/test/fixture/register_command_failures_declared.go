// Design: docs/architecture/api/commands.md — per-command failure declarations
// Related: plugin_fixture_command_failures.go — the body of this provider

package fixture

// The provider test/plugin/command-failure-declarations.ci forks: an external
// plugin that declares visible, hidden, and undeclared-child commands at Stage 1.
func init() {
	Register("plugin/command-failures-declared", commandFailuresProvider)
}
