// Design: docs/architecture/plugin/plugin-system.md -- One table of Stage 1 checks: the protocol-providers entry
// Overview: show_rib_provider_fixture.go -- the external provider this file names

package fixture

func init() {
	Register("plugin/show-rib-provider", showRIBProvider)
}
