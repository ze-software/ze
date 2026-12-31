//go:build linux

// Design: docs/architecture/fib/README.md -- the stale sweep waits until the system RIB passed the selected routes on
// Related: ldp_restart_refresh_linux.go -- the scenario
// Related: register_ldp_neighbor_linux.go -- the two-namespace link driver that runs it (ldp/neighbor-link)

package fixture

func init() {
	Register("ldp/restart-deletes-no-refreshed-route", ldpRestartDeletesNoRefreshedRouteDriver)
}
