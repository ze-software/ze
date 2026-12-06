// Design: docs/architecture/testing/interop.md -- reactor-answered ROUTE-REFRESH for a peer with rib from disable, judged by FRR.
// Related: check_refresh_rib_from_disable.go -- the checker and direct-origin helper process this file registers.
package bgp

func init() {
	registerProcessHelper(refreshRIBFromDisableScenario, runRefreshRIBFromDisableProcess)
	specialCheckers[refreshRIBFromDisableScenario] = checkRefreshRIBFromDisableFRR
}
