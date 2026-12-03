// Design: docs/architecture/appliance/release-build.md -- versioned install launcher
// Related: ui_fixture_install_launcher.go -- the driver.

package fixture

func init() {
	Register("ui/install-launcher", runInstallLauncherFixture)
}
