// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- VPP next-table and leaked-route fixture names
// Related: vpp_fixture_next_table.go -- the VPP stub drivers and producers

package fixture

func init() {
	Register("vpp/vpp-ni-leak-next-table", vppNextTableDriver)
	Register("vpp/vpp-ni-leak-next-table-producer", vppNextTableProducer, StopsDaemon)
	Register("vpp/vpp-next-table-bounce-drop", vppNextTableBounceDropDriver)
	Register("vpp/vpp-next-table-bounce-drop-producer", vppNextTableBounceDropProducer, StopsDaemon)
}
