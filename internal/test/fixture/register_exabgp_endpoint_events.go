// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_endpoint_events_fixture.go -- the body of this program

package fixture

// The check that each of two migrated scripts read its own peer and no other.
func init() {
	Register("exabgp/endpoint-events", endpointEventsDriver)
}
