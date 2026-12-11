// Design: docs/architecture/wire/attributes.md -- AS_PATH, the received leftmost-AS check and session enforce-first-as
// Related: plugin_fixture_13.go -- routeServerReplay13, the route-server observer both tests share
// RFC: standards/rfc/short/rfc7947.md

package fixture

// The two enforce-first-as tests run a route server whose source peer sends a
// route with a leftmost AS that is not the source's AS, then a clean fence
// route 10.0.0.0/24. The observer stops the daemon once both peers were sent an
// End-of-RIB and the fence was forwarded, so each test's receiver has seen every
// UPDATE the route server would ever send it about the earlier route.
func init() {
	Register("plugin/enforce-first-as-default-withdraws", routeServerReplay13("shutdown-after-up", "10.0.0.0/24", false), StopsDaemon)
	Register("plugin/enforce-first-as-disabled-accepts", routeServerReplay13("shutdown-after-up", "10.0.0.0/24", false), StopsDaemon)
}
