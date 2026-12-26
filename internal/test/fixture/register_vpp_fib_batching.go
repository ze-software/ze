// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- VPP FIB batching and MPLS label-ownership fixture registration
// Related: vpp_fib_batching_fixture.go -- driver implementations for AC-2 and AC-7 VPP stub tests

package fixture

func init() {
	Register(vppMPLSKeepDriverName, vppMPLSPushKeepsSelectedRouteDriver)
	Register(vppMPLSSenderDriverName, vppMPLSLabelBindingSenderDriver)
	Register(vppFIBBatchingDriverName, vppFIBBatchingDriver)
}
