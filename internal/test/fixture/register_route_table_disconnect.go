// Design: docs/architecture/forked-route-install.md -- the disconnect fixtures' names
// Related: route_table_disconnect_fixture.go -- the two plugins these names start

package fixture

func init() {
	// The leaving plugin ends alone and the daemon runs on, so only the staying
	// one declares that it stops the daemon.
	Register(disconnectLeavesFixture, disconnectLeavesDriver)
	Register(disconnectStaysFixture, disconnectStaysDriver, StopsDaemon)
}
