// Design: docs/architecture/web-interface.md -- register web and REST RFC 7235 challenge functional fixtures.
// Related: web_rest_challenge_fixtures.go -- live daemon drivers for web-unauthenticated-challenge and rest-unauthorized-challenge.

package fixture

func init() {
	Register("plugin/web-unauthenticated-challenge", wrcFixtureWebUnauthenticatedChallenge)
	Register("plugin/rest-unauthorized-challenge", wrcFixtureRESTUnauthorizedChallenge)
}
