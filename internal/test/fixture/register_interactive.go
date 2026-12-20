// Design: docs/plugin-development/protocol.md -- external plugin interactive command fixture
// Overview: plugin_fixture_interactive.go -- the driver this file names

package fixture

func init() {
	Register("plugin/interactive-echo", interactiveEchoDriver)
}
