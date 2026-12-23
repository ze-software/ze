// Design: docs/architecture/route-selection.md -- received multicast prefix
// Related: plugin_fixture_13.go -- routeServerReplay13, the route-server observer
// RFC: standards/rfc/short/rfc4271.md

package fixture

// The multicast-prefix test runs a route server whose source peer announces
// multicast prefixes as unicast routes, then a clean fence route 10.0.0.0/24. The
// observer stops the daemon once both peers were sent an End-of-RIB and the fence
// was forwarded, so the receiver has seen every UPDATE sent before the fence.
func init() {
	Register("plugin/bgp-rs-multicast-prefix-ignored", routeServerReplay13("shutdown-after-up", "10.0.0.0/24", false), StopsDaemon)
}
