// Design: docs/architecture/forked-route-install.md -- the route-table fixtures' names
// Related: route_table_fixture.go -- the kernel and refusal scenarios
// Related: route_table_nexthop_fixture.go -- the table a next hop is looked up in
// Related: route_table_sweep_fixture.go -- the startup sweep of a table nobody announces
// Related: vpp_fixture_route_table.go -- the VPP stub driver and its producer
// Related: vpp_fixture_route_table_real.go -- the producer of the real VPP scenario

package fixture

func init() {
	Register("plugin/fib-vrf-table", routeTableDriver, StopsDaemon)
	Register("plugin/route-install-no-table", noTableDriver, StopsDaemon)
	Register("plugin/fib-vrf-nexthop-table", nextHopTableDriver, StopsDaemon)
	Register("plugin/fib-srv6-instance-table", srv6TableDriver, StopsDaemon)
	Register("plugin/fib-vrf-table-sweep-setup", sweepSetupDriver)
	Register("plugin/fib-vrf-table-sweep-seed", sweepSeedDriver, StopsDaemon)
	Register("plugin/fib-vrf-table-sweep-leftover", sweepLeftoverDriver)
	Register("plugin/fib-vrf-table-sweep", sweepDriver, StopsDaemon)
	Register("vpp/vpp-fib-vrf-table", vppRouteTableDriver)
	Register("vpp/vpp-fib-vrf-table-producer", vppRouteTableProducer, StopsDaemon)
	Register("vpp/real-vpp-route-tables", realVPPTableProducer, StopsDaemon)
}
