// Design: docs/architecture/api/architecture.md -- Phase 5 looking-glass auth functional fixture registrations.
// Related: lg_auth_fixtures.go -- looking-glass auth, RBAC, SSE revocation, Birdwatcher, and rate-limit drivers.

package fixture

func init() {
	Register("plugin/lg-open-mode-stays-public", lgaFixtureOpenModeStaysPublic)
	Register("reload/lg-events-ends-on-user-removal", lgaFixtureEventsEndsOnUserRemoval)
	Register("plugin/lg-user-query-authorization", lgaFixtureUserQueryAuthorization)
	Register("plugin/lg-user-mode-birdwatcher", lgaFixtureUserModeBirdwatcher)
	Register("plugin/lg-refused-login-limit", lgaFixtureRefusedLoginLimit)
}
