// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.3
package fixture

func init() {
	Register("plugin/refused-replacement-withdraws", refusedReplacementWithdraws, StopsDaemon)
}
