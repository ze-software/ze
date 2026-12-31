// Design: docs/functional-tests.md -- compiled fixtures a .ci drives.

package fixture

// The local-render CLI and config-editor driver. Its body is ui_fixture_cli_local_render.go.
func init() {
	registerFixture("ui/ze-cli-local-render", cliLocalRender)
}
