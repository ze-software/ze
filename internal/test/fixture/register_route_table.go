// Design: docs/architecture/forked-route-install.md -- the route-table fixtures' names
// Related: route_table_fixture.go -- the kernel and refusal scenarios
// Related: vpp_fixture_route_table.go -- the VPP stub driver and its producer

package fixture

func init() {
	Register("plugin/fib-vrf-table", routeTableDriver, StopsDaemon)
	Register("plugin/route-install-no-table", noTableDriver, StopsDaemon)
	Register("vpp/vpp-fib-vrf-table", vppRouteTableDriver)
	Register("vpp/vpp-fib-vrf-table-producer", vppRouteTableProducer, StopsDaemon)
}
