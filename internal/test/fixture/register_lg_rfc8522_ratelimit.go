// Design: docs/guide/looking-glass.md -- RFC 8522 request-rate limit returns HTTP 400
// Related: lg_rfc8522_ratelimit_fixture.go -- the scenario body

package fixture

func init() {
	Register("plugin/lg-rfc8522-rate-limit-status", lgRFC8522RateLimitStatus)
}
