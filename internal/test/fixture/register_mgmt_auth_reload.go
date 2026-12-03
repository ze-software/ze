// Design: docs/architecture/hub-architecture.md -- Phase 6 gNMI and looking-glass auth-reload refusal fixtures.
// Related: mgmt_auth_reload_fixtures.go -- live SIGHUP refusal and open-mode migration drivers.

package fixture

func init() {
	Register("reload/gnmi-auth-reload-refused", marFixtureGNMIAuthReloadRefused)
	Register("reload/lg-auth-reload-refused", marFixtureLGAuthReloadRefused)
}
