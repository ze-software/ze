// Design: docs/architecture/api/architecture.md -- register Phase 4 gNMI auth functional fixtures.
// Related: gnmi_auth_fixtures.go -- gNMI login-set, secret mode, no-login refusal, read RBAC, stream revocation, and rate-limit fixtures.

package fixture

func init() {
	Register("plugin/gnmi-login-set-excludes", gaFixtureGNMILoginSetExcludes)
	Register("plugin/gnmi-token-mode", gaFixtureGNMISecretMode)
	Register("plugin/gnmi-none-mode-read-only", gaFixtureGNMINoLoginRefused)
	Register("plugin/gnmi-user-read-denied", gaFixtureGNMIUserReadDenied)
	Register("reload/gnmi-stream-ends-on-user-removal", gaFixtureGNMIStreamEndsOnUserRemoval)
	Register("reload/gnmi-deleted-user-refused", gaFixtureGNMIDeletedUserRefused)
	Register("plugin/gnmi-refused-login-limit", gaFixtureGNMIRefusedLoginLimit)
}
