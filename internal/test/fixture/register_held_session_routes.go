// Design: docs/architecture/testing/runner-architecture.md -- compiled fixtures that a .ci drives
// Related: plugin_fixture_held_session_routes.go -- the driver this file registers

package fixture

func init() {
	Register("plugin/held-session-leaves-no-route", heldSessionLeavesNoRoute)
}
