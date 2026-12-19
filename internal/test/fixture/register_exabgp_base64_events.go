// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_base64_events_fixture.go -- the body of this program

package fixture

// The check of what three scripts read from a peer: parsed JSON, consolidated
// JSON and text.
func init() {
	Register("exabgp/base64-events", base64EventsDriver)
}
