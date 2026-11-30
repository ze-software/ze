// Design: docs/architecture/testing/interop.md -- a route refresh through an export prepend, judged by FRR.
// Related: check_route_refresh_prepend.go -- the checker this file registers.
package bgp

func init() {
	specialCheckers[routeRefreshPrependScenario] = checkRouteRefreshPrependFRR
}
