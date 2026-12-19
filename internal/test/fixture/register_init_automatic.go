// Design: docs/guide/ze-install.md -- the automatic bootstrap a package runs
// Related: init_automatic_fixture.go -- the bodies of these steps

package fixture

// The steps around `ze init --automatic`: what it wrote, a snapshot to compare a
// second run with, and the unsafe directories it must refuse.
func init() {
	Register("install/init-automatic-bootstrap", initAutomaticBootstrap)
	Register("install/init-automatic-snapshot", initAutomaticSnapshot)
	Register("install/init-automatic-safety", initAutomaticSafety)
}
