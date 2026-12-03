// Design: docs/architecture/api/architecture.md -- register gNMI and looking-glass login identity fixtures.
// Related: login_identity_fixtures.go -- gNMI and looking-glass per-user auth functional fixtures.

package fixture

func init() {
	Register("plugin/gnmi-user-login", liFixtureGNMIUserLogin)
	Register("plugin/gnmi-user-set-denied", liFixtureGNMIUserSetDenied)
	Register("plugin/gnmi-user-commit-audited", liFixtureGNMIUserCommitAudited)
	Register("plugin/lg-open-mode-with-authorization-profiles", liFixtureLGOpenWithProfiles)
	Register("plugin/lg-user-login", liFixtureLGUserLogin)
}
